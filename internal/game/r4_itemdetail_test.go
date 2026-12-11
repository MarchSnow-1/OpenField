// 本文件对 1400 ItemDetail 的 oneof 分支构造做协议级回归测试，使用真实静态表与描述符严格校验字段名
// 测试覆盖专属分支的配置来源、实例号省略规则、Collection 的 baseItem 回退以及已知玩家实例读取路径
//
// This file runs protocol-level regression tests for 1400 ItemDetail oneof construction using real static tables and strict descriptor validation
// It covers specialized branch configuration sources, omitted instance IDs, the Collection baseItem fallback, and the player-aware instance lookup path
package game

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// itemDetailTestEnv 聚合 ItemDetail 测试所需的静态表、协议注册表与引擎
//
// itemDetailTestEnv groups the tables, protocol registry, and engine used by ItemDetail tests
type itemDetailTestEnv struct {
	tables *gamedata.Tables
	reg    *protocol.Registry
	e      *Engine
}

// newItemDetailTestEnv 载入内置真实静态表与网络描述符，构造仅用于构造校验的引擎
//
// newItemDetailTestEnv loads the bundled real tables and network descriptors, building an engine for construction checks only
func newItemDetailTestEnv(t *testing.T) *itemDetailTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	// r4_turntable_test.go 会改写 env.tables.ActivityTurntablePools，因此保留独立加载避免污染共享表
	// r4_turntable_test.go rewrites env.tables.ActivityTurntablePools, so this keeps a private copy to avoid polluting shared tables
	tables := freshClientTables(t)
	return &itemDetailTestEnv{
		tables: tables,
		reg:    reg,
		e:      &Engine{tables: tables},
	}
}

// itemDetailFindItemID 返回指定 EBagItemTag 数值的最小道具编号，缺表时跳过测试
//
// itemDetailFindItemID returns the smallest item ID for a numeric EBagItemTag, skipping the test when no row exists
func itemDetailFindItemID(t *testing.T, tables *gamedata.Tables, tag int32) uint32 {
	t.Helper()
	var found uint32
	for id, def := range tables.Items {
		if def.BagItemTag != tag || id == 0 {
			continue
		}
		if found == 0 || id < found {
			found = id
		}
	}
	if found == 0 {
		t.Skipf("no item row for tag %s", gamedata.BagItemTagName(tag))
	}
	return found
}

// assertItemDetailStrict 用真实 ItemDetail 描述符严格解析构造结果，未知字段名或错误分支会在此失败
//
// assertItemDetailStrict parses the constructed detail against the real ItemDetail descriptor so unknown names or bad branches fail
func assertItemDetailStrict(t *testing.T, env *itemDetailTestEnv, detail map[string]any) {
	t.Helper()
	d, err := env.reg.Files.FindDescriptorByName(protoreflect.FullName("pb.ItemDetail"))
	if err != nil {
		t.Fatalf("find ItemDetail descriptor: %v", err)
	}
	md, ok := d.(protoreflect.MessageDescriptor)
	if !ok {
		t.Fatal("ItemDetail descriptor is not a message")
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("marshal detail: %v", err)
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, dynamicpb.NewMessage(md)); err != nil {
		t.Fatalf("strict ItemDetail decode failed for %s: %v", string(raw), err)
	}
}

// itemDetailMainItem 取出构造结果的 mainItem 并校验 itemTag 与道具编号
//
// itemDetailMainItem extracts mainItem from a detail and verifies its itemTag and item ID
func itemDetailMainItem(t *testing.T, detail map[string]any, itemID uint32, wantTag string) map[string]any {
	t.Helper()
	mainItem, ok := detail["mainItem"].(map[string]any)
	if !ok {
		t.Fatalf("mainItem missing: %v", detail)
	}
	if got, _ := mainItem["itemId"].(uint32); got != itemID {
		t.Fatalf("mainItem itemId=%v, want %d", mainItem["itemId"], itemID)
	}
	if got, _ := mainItem["itemTag"].(string); got != wantTag {
		t.Fatalf("mainItem itemTag=%v, want %s", mainItem["itemTag"], wantTag)
	}
	return mainItem
}

// itemDetailBranchField 断言指定 oneof 分支存在并返回其子消息
//
// itemDetailBranchField asserts that a given oneof branch exists and returns its child message
func itemDetailBranchField(t *testing.T, mainItem map[string]any, branch string) map[string]any {
	t.Helper()
	child, ok := mainItem[branch].(map[string]any)
	if !ok {
		t.Fatalf("branch %s missing from %v", branch, mainItem)
	}
	return child
}

// itemDetailAssertNoInstance 断言分支没有填写实例编号，避免无玩家上下文时伪造实例
//
// itemDetailAssertNoInstance asserts that a branch omits instance IDs so no fake instance is emitted without player context
func itemDetailAssertNoInstance(t *testing.T, child map[string]any) {
	t.Helper()
	for _, key := range []string{"instanceId", "instance_id"} {
		if _, ok := child[key]; ok {
			t.Fatalf("instance id %s must be omitted without player context: %v", key, child)
		}
	}
}

func TestItemDetailSpecializedBranchesUseConfiguredIDs(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	cases := []struct {
		name       string
		tag        int32
		tagName    string
		branch     string
		idField    string
		wantItemID bool
	}{
		{name: "poster", tag: 5, tagName: "EBagItemTag_Poster", branch: "poster", idField: "posterId"},
		{name: "weapon", tag: 2, tagName: "EBagItemTag_Weapon", branch: "weapon", idField: "weaponId"},
		{name: "armor", tag: 3, tagName: "EBagItemTag_Armor", branch: "armor", idField: "armorId"},
		{name: "character", tag: 7, tagName: "EBagItemTag_Card", branch: "character", idField: "characterId"},
		{name: "inscription", tag: 17, tagName: "EBagItemTag_Inscription", branch: "inscription", idField: "inscriptionId"},
		{name: "treasure", tag: 53, tagName: "EBagItemTag_TreasureMap", branch: "treasure", idField: "itemId", wantItemID: true},
		{name: "pet", tag: 56, tagName: "EBagItemTag_Pet", branch: "pet", idField: "itemId", wantItemID: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			itemID := itemDetailFindItemID(t, env.tables, tc.tag)
			detail := env.e.buildSinglePackItem(itemID, 1)
			assertItemDetailStrict(t, env, detail)
			mainItem := itemDetailMainItem(t, detail, itemID, tc.tagName)
			child := itemDetailBranchField(t, mainItem, tc.branch)
			if _, ok := mainItem["baseItem"]; ok {
				t.Fatalf("specialized branch %s must not emit baseItem: %v", tc.branch, mainItem)
			}
			gotID, _ := child[tc.idField].(uint32)
			if gotID == 0 {
				t.Fatalf("branch %s field %s is zero: %v", tc.branch, tc.idField, child)
			}
			if tc.wantItemID && gotID != itemID {
				t.Fatalf("branch %s itemId=%d, want %d", tc.branch, gotID, itemID)
			}
			if tc.branch != "character" {
				itemDetailAssertNoInstance(t, child)
			}
		})
	}
}

func TestItemDetailCollectionKeepsBaseItem(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	itemID := itemDetailFindItemID(t, env.tables, 6)
	detail := env.e.buildSinglePackItem(itemID, 7)
	assertItemDetailStrict(t, env, detail)
	mainItem := itemDetailMainItem(t, detail, itemID, "EBagItemTag_Collection")
	if _, ok := mainItem["baseItem"]; !ok {
		t.Fatalf("Collection must keep baseItem: %v", mainItem)
	}
	for _, branch := range []string{"weapon", "armor", "poster", "character", "outfit", "inscription", "treasure", "pet"} {
		if _, ok := mainItem[branch]; ok {
			t.Fatalf("Collection emitted unexpected branch %s: %v", branch, mainItem)
		}
	}
}

func TestItemDetailFashionBehaviorUnchanged(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	itemID := itemDetailFindItemID(t, env.tables, 21)
	detail := env.e.buildSinglePackItemWithDye(itemID, 1, nil)
	assertItemDetailStrict(t, env, detail)
	mainItem := itemDetailMainItem(t, detail, itemID, "EBagItemTag_Fashion")
	outfit := itemDetailBranchField(t, mainItem, "outfit")
	if got, _ := outfit["outfitId"].(uint32); got != itemID {
		t.Fatalf("outfit outfitId=%v, want %d", outfit["outfitId"], itemID)
	}
	if _, ok := outfit["dyeSchemes"]; !ok {
		t.Fatalf("Fashion branch must keep dyeSchemes: %v", outfit)
	}
}

func TestItemDetailMissingConfigurationFallsBackWithoutBranch(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	missing := &Engine{tables: gamedata.Empty()}
	detail := missing.buildSinglePackItem(990001, 1)
	assertItemDetailStrict(t, env, detail)
	mainItem := detail["mainItem"].(map[string]any)
	if _, ok := mainItem["baseItem"]; !ok {
		t.Fatalf("unconfigured specialized item must fall back to baseItem: %v", mainItem)
	}
	for _, branch := range []string{"weapon", "armor", "poster", "character", "inscription", "treasure", "pet"} {
		if _, ok := mainItem[branch]; ok {
			t.Fatalf("unconfigured item emitted branch %s: %v", branch, mainItem)
		}
	}
}

func TestBuildPackItemForPlayerUsesPersistedInstance(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	itemID := itemDetailFindItemID(t, env.tables, 5)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := NewTestEngine(t, testConfig(t), env.reg, nil, st)
	e.SetTables(env.tables)
	details, ok := e.grantEquipmentInstancesIfApplicable(20001, itemID, 1)
	if !ok || len(details) != 1 {
		t.Fatalf("seed poster instance: ok=%v details=%v", ok, details)
	}
	detail := e.buildPackItemForPlayer(20001, itemID, 1)
	assertItemDetailStrict(t, env, detail)
	mainItem := itemDetailMainItem(t, detail, itemID, "EBagItemTag_Poster")
	poster := itemDetailBranchField(t, mainItem, "poster")
	instanceID, _ := poster["instanceId"].(uint32)
	if instanceID == 0 {
		t.Fatalf("player-aware builder must use persisted instance id: %v", poster)
	}
}
