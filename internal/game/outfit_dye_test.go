// 本文件对时装染色解锁、保存与随机染色做单元测试
// 采用 net.Pipe 会话经真实 Engine 路由收发帧，并以 DiscardUnknown:false 严格 descriptor 校验全部回包字段
//
// This file unit-tests outfit dye slot unlocking, scheme saving, and random coloring
// It drives frames through the real Engine over net.Pipe sessions and strictly validates all reply fields with DiscardUnknown false against the real descriptor
package game_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
)

// outfitDyeHarness 建立带临时 SQLite 存储的染色测试环境，测试数据仅使用 example 占位值
//
// outfitDyeHarness builds a dye test environment with a temporary SQLite store using example fixtures only
type outfitDyeHarness struct {
	h *commerceStoreHarness
	c *mpTestClient
}

func newOutfitDyeHarness(t *testing.T, pid uint32) *outfitDyeHarness {
	t.Helper()
	h := newCommerceStoreHarness(t, pid)
	c := newMPTestClient(t, h.reg, h.e, 60100+uint64(pid), pid, "example")
	return &outfitDyeHarness{h: h, c: c}
}

// dyeKV 读取染色存档状态，直接断言解锁与方案真实落库
//
// dyeKV reads the dye archive state to assert unlocks and schemes were really persisted
func (o *outfitDyeHarness) dyeKV(t *testing.T) game.OutfitDyeState {
	t.Helper()
	raw, err := o.h.store.GetArchiveKV(context.Background(), o.h.pid, "outfit_dye", "state_json")
	if err != nil || raw == "" {
		return game.OutfitDyeState{}
	}
	var st game.OutfitDyeState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("unmarshal dye state: %v", err)
	}
	return st
}

// strictDyeRoundTrip 严格验证字段集合能无丢弃地编码进指定 MsgID 的消息并往返解码
//
// strictDyeRoundTrip strictly verifies a field set encodes into the given MsgID message without drops and decodes back
func (o *outfitDyeHarness) strictDyeRoundTrip(t *testing.T, msgID uint32, fields map[string]any) {
	t.Helper()
	md, ok := o.h.reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("missing descriptor for msg %d", msgID)
	}
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal fields for %d: %v", msgID, err)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, msg); err != nil {
		t.Fatalf("strict encode fields for %d rejected (unknown field dropped): %v\nfields=%s", msgID, err, jb)
	}
	body, err := o.h.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode fields for %d: %v", msgID, err)
	}
	_, decoded, _, err := o.h.reg.DecodeBody(msgID, 0, body)
	if err != nil {
		t.Fatalf("decode fields for %d: %v", msgID, err)
	}
	back, err := protocol.MarshalJSON(decoded)
	if err != nil {
		t.Fatalf("marshal decoded %d: %v", msgID, err)
	}
	check := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(back, check); err != nil {
		t.Fatalf("strict round-trip fields for %d: %v", msgID, err)
	}
}

// grantDyeItems 通过存储层直接预置染色剂库存，避免依赖具体发货协议
//
// grantDyeItems seeds dye items through the store directly instead of depending on a specific grant opcode
func grantDyeItems(t *testing.T, h *commerceStoreHarness, itemID uint32, count int64) {
	t.Helper()
	key := strconv.FormatUint(uint64(itemID), 10)
	raw, err := json.Marshal(map[string]int64{key: count})
	if err != nil {
		t.Fatalf("marshal dye inventory: %v", err)
	}
	if err := h.store.SetArchiveKV(context.Background(), h.pid, "inventory", "items_json", string(raw)); err != nil {
		t.Fatalf("seed dye items: %v", err)
	}
}

// TestOutfitDyeUnlockPersists 验证 1645 解锁索引真实落库、重复解锁返回已解锁、染色剂不足不落库
//
// TestOutfitDyeUnlockPersists verifies 1645 unlocks persist, duplicate unlock replies already-unlocked, and insufficient dye leaves state untouched
func TestOutfitDyeUnlockPersists(t *testing.T) {
	o := newOutfitDyeHarness(t, 70201)

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 2})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("unlock without dye status = %q", got)
	}
	if st := o.dyeKV(t); st.UnlockedSchemes[5001][2] {
		t.Fatal("unlock without dye must not persist")
	}

	o.strictDyeRoundTrip(t, 1645, map[string]any{"outfitId": 5001, "index": 2})
	o.strictDyeRoundTrip(t, 1646, map[string]any{"status": "StatusCode_OK"})

	grantDyeItems(t, o.h, 401, 10)
	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 2})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("unlock with dye status = %q", got)
	}
	st := o.dyeKV(t)
	if !st.UnlockedSchemes[5001][2] {
		t.Fatalf("unlock not persisted: %+v", st.UnlockedSchemes)
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 2})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OUTFIT_SCHEME_INDEX_HAS_UNLOCKED" {
		t.Fatalf("duplicate unlock status = %q", got)
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 14})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK" {
		t.Fatalf("out-of-range unlock status = %q", got)
	}
}

// TestOutfitDyeSchemeSave 验证解锁后可保存染色方案并在重登后从持久化状态构造 1006 字段
//
// TestOutfitDyeSchemeSave verifies unlocked schemes can be saved and rebuilt for opcode 1006 after reload
func TestOutfitDyeSchemeSave(t *testing.T) {
	o := newOutfitDyeHarness(t, 70202)
	grantDyeItems(t, o.h, 401, 10)

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 1})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("unlock status = %q", got)
	}

	o.strictDyeRoundTrip(t, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 3, "schemeIndex": 1,
		"addRateColorIndex": 2, "specifyColor": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
	})
	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 3, "schemeIndex": 1,
		"addRateColorIndex": 2, "specifyColor": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
	})
	rsp := o.c.readUntil(1648)
	if got := statusOf(rsp); got != "StatusCode_OK" {
		t.Fatalf("dye status = %q", got)
	}
	if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != 1 {
		t.Fatalf("guarantee count = %d want 1", got)
	}
	o.strictDyeRoundTrip(t, 1648, map[string]any{
		"status": "StatusCode_OK", "outfitId": 5001,
		"posColor":             map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
		"totalGuaranteeDyeNum": 1,
	})

	o.strictDyeRoundTrip(t, 1655, map[string]any{
		"outfitId": 5001, "schemeIndex": 1, "pos": 3, "isSaveDyeResult": true,
	})
	o.strictDyeRoundTrip(t, 1656, map[string]any{
		"status": "StatusCode_OK", "schemeIndex": 1,
		"posColor": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
		"items":    []map[string]any{}, "isSaveDyeResult": true,
	})

	gameDispatch(o.h.e, o.c, 1655, map[string]any{
		"outfitId": 5001, "schemeIndex": 1, "pos": 3, "isSaveDyeResult": true,
	})
	if got := statusOf(o.c.readUntil(1656)); got != "StatusCode_OK" {
		t.Fatalf("save status = %q", got)
	}
	st := o.dyeKV(t)
	colors := st.Schemes[5001][1]
	if len(colors) != 1 || colors[0].Red != 12 || colors[0].Green != 34 || colors[0].Blue != 56 {
		t.Fatalf("saved scheme colors = %+v", colors)
	}
	if got := o.h.e.DyePityFor1006(o.h.pid); got != 1 {
		t.Fatalf("pity for 1006 = %d want 1", got)
	}
	if pending := o.h.e.DyePendingSchemeFor1006(o.h.pid); len(pending) != 0 {
		t.Fatalf("saved scheme must be removed from pending: %+v", pending)
	}
}

// TestOutfitDyeDescriptorRoundTrip 校验 1645-1656 全部收发包名与 descriptor 字段名一致，无 DiscardUnknown 丢弃
//
// TestOutfitDyeDescriptorRoundTrip validates every 1645-1656 request and reply name against the descriptor without DiscardUnknown drops
func TestOutfitDyeDescriptorRoundTrip(t *testing.T) {
	o := newOutfitDyeHarness(t, 70203)

	o.strictDyeRoundTrip(t, 1645, map[string]any{"outfitId": 5001, "index": 1})
	o.strictDyeRoundTrip(t, 1646, map[string]any{"status": "StatusCode_OK"})
	o.strictDyeRoundTrip(t, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 3, "schemeIndex": 1,
		"addRateColorIndex": 2, "specifyColor": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
	})
	o.strictDyeRoundTrip(t, 1648, map[string]any{
		"status": "StatusCode_OK", "outfitId": 5001,
		"posColor":             map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
		"totalGuaranteeDyeNum": 1,
	})
	o.strictDyeRoundTrip(t, 1651, map[string]any{"outfitId": 5001, "colorantItemId": 401})
	o.strictDyeRoundTrip(t, 1652, map[string]any{
		"status": "StatusCode_OK",
		"param":  map[string]any{"pictureId": 1, "params": []float64{0.1, 0.2}, "uvy": 0.5, "isDye": false},
	})
	o.strictDyeRoundTrip(t, 1653, map[string]any{"outfitId": 5001, "uvy": 0.5})
	o.strictDyeRoundTrip(t, 1654, map[string]any{
		"status": "StatusCode_OK", "outfitId": 5001,
		"posColor": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
	})
	o.strictDyeRoundTrip(t, 1655, map[string]any{
		"outfitId": 5001, "schemeIndex": 1, "pos": 3, "isSaveDyeResult": true,
	})
	o.strictDyeRoundTrip(t, 1656, map[string]any{
		"status": "StatusCode_OK", "schemeIndex": 1,
		"posColor": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
		"items":    []map[string]any{}, "isSaveDyeResult": true,
	})
	o.strictDyeRoundTrip(t, 1006, map[string]any{
		"status": "StatusCode_OK",
		"unSaveOutfitDyeScheme": map[string]any{
			"outfitId": 5001, "color": map[string]any{"pos": 3, "red": 12, "green": 34, "blue": 56},
			"schemeIndex": 1, "pos": 3, "dyeItemId": 401,
		},
		"totalGuaranteeDyeNum": 1,
	})
}

// TestOutfitDyeTableDrivenColors 验证加载 DyeStuff 静态表后随机染色取自合法色板且保底第 10 次清零
//
// TestOutfitDyeTableDrivenColors verifies random dye picks from the loaded palette and the tenth dye resets pity
func TestOutfitDyeTableDrivenColors(t *testing.T) {
	tables := sharedClientTables(t)
	o := newOutfitDyeHarness(t, 70204)
	e := o.h.e
	e.SetTables(tables)
	c := o.c

	gameDispatch(e, c, 1653, map[string]any{"outfitId": 5001, "uvy": 0.5})
	rsp := c.readUntil(1654)
	color, ok := rsp.body["posColor"].(map[string]any)
	if !ok {
		t.Fatalf("posColor missing: %+v", rsp.body)
	}
	if !isPaletteColor(tables, color) {
		t.Fatalf("random color not from DyeStuff palette: %+v", color)
	}

	for i := 1; i <= 10; i++ {
		gameDispatch(e, c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 3, "schemeIndex": 1,
			"addRateColorIndex": uint32(i),
		})
		rsp = c.readUntil(1648)
		want := uint32(i)
		if i == 10 {
			want = 0
		}
		if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != want {
			t.Fatalf("dye %d guarantee = %d want %d", i, got, want)
		}
	}
}

// dyeFieldInt 读取动态表行的整数字段，字段缺失时返回 0
//
// dyeFieldInt reads an integer field from a dynamic table row, returning zero when absent
func dyeFieldInt(row *dynamicpb.Message, name protoreflect.Name) int32 {
	fd := row.Descriptor().Fields().ByName(name)
	if fd == nil {
		return 0
	}
	return int32(row.Get(fd).Int())
}

// isPaletteColor 判断 RGB 三元组是否出现在 DyeStuff.DyeData 表内
//
// isPaletteColor checks whether an RGB triple appears in the DyeStuff.DyeData table
func isPaletteColor(tables *gamedata.Tables, color map[string]any) bool {
	rows, err := tables.LoadSheet("DyeStuff", "DyeData")
	if err != nil {
		return false
	}
	r := asUint(color["red"])
	g := asUint(color["green"])
	b := asUint(color["blue"])
	for _, row := range rows {
		if row == nil {
			continue
		}
		if dyeFieldInt(row, "ColorR") == int32(r) && dyeFieldInt(row, "ColorG") == int32(g) && dyeFieldInt(row, "ColorB") == int32(b) {
			return true
		}
	}
	return false
}

// TestOutfitDyeUnlockFollowsGlobalConfig 验证解锁单价与上限来自 GlobalConfig 而非写死的 401 与 13
// 期望道具、单价与上限均从表内读取，不足时不落库，超过上限直接拒绝
//
// TestOutfitDyeUnlockFollowsGlobalConfig verifies the unlock price and limit come from GlobalConfig instead of hardcoded 401 and 13
// The item, price, and limit are read from the table, insufficient balance leaves state untouched, and an index above the limit is rejected
func TestOutfitDyeUnlockFollowsGlobalConfig(t *testing.T) {
	tables := freshClientTables(t)
	price := tables.GlobalInts("Fashion_ColoringPlan_Price")
	maxIndex := tables.GlobalInt("Fashion_ColoringPlan_Count", 0)
	if len(price) < 2 || price[0] <= 0 || price[1] <= 0 || maxIndex <= 0 {
		t.Fatalf("GlobalConfig coloring values unusable: price=%v count=%d", price, maxIndex)
	}
	itemID, cost := uint32(price[0]), price[1]

	o := newOutfitDyeHarness(t, 70205)
	o.h.e.SetTables(tables)

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 1})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("unlock without configured item status = %q", got)
	}
	if o.dyeKV(t).UnlockedSchemes[5001][1] {
		t.Fatal("unlock without configured item must not persist")
	}

	grantDyeItems(t, o.h, itemID, cost*2)
	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 1})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("configured-price unlock status = %q", got)
	}
	if got := o.h.itemCount(t, itemID); got != cost {
		t.Fatalf("item %d after first unlock = %d want %d", itemID, got, cost)
	}
	if got := o.h.itemCount(t, 401); got != 0 {
		t.Fatalf("legacy dye item 401 consumed: %d", got)
	}
	if !o.dyeKV(t).UnlockedSchemes[5001][1] {
		t.Fatal("configured-price unlock not persisted")
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 2})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("second configured-price unlock status = %q", got)
	}
	if got := o.h.itemCount(t, itemID); got != 0 {
		t.Fatalf("item %d after two unlocks = %d want 0", itemID, got)
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 3})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("insufficient configured-price unlock status = %q", got)
	}
	if o.dyeKV(t).UnlockedSchemes[5001][3] {
		t.Fatal("insufficient configured-price unlock must not persist")
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": uint32(maxIndex + 1)})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK" {
		t.Fatalf("index above configured limit status = %q", got)
	}
}

// TestOutfitDyeUnlockDefaultSchemeFree 验证配置生效时 0 号默认方案仍不扣费
//
// TestOutfitDyeUnlockDefaultSchemeFree verifies the default scheme at index zero stays free when config is present
func TestOutfitDyeUnlockDefaultSchemeFree(t *testing.T) {
	o := newOutfitDyeHarness(t, 70206)
	o.h.e.SetTables(freshClientTables(t))

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 0})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("default scheme unlock status = %q", got)
	}
	if got := o.h.itemCount(t, 102); got != 0 {
		t.Fatalf("default scheme must be free, item 102 = %d", got)
	}
	if !o.dyeKV(t).UnlockedSchemes[5001][0] {
		t.Fatal("default scheme unlock not persisted")
	}
}

// TestOutfitDyeUnlockFallbackWithoutTables 验证无表时按默认值回退：401 按索引扣费且上限 13
//
// TestOutfitDyeUnlockFallbackWithoutTables verifies that without tables the default values apply: item 401 charged by index and limit 13
func TestOutfitDyeUnlockFallbackWithoutTables(t *testing.T) {
	o := newOutfitDyeHarness(t, 70207)
	grantDyeItems(t, o.h, 401, 20)

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 3})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("fallback unlock status = %q", got)
	}
	if got := o.h.itemCount(t, 401); got != 17 {
		t.Fatalf("fallback unlock left item 401 = %d want 17", got)
	}
	if got := o.h.itemCount(t, 102); got != 0 {
		t.Fatalf("configured item consumed without tables: %d", got)
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 14})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK" {
		t.Fatalf("fallback out-of-range status = %q", got)
	}
}

// TestOutfitDyeUnlockFallbackOnMissingKeys 验证表存在但配置键缺失时同样回退旧默认值
//
// TestOutfitDyeUnlockFallbackOnMissingKeys verifies that a loaded table with missing keys also falls back to the legacy defaults
func TestOutfitDyeUnlockFallbackOnMissingKeys(t *testing.T) {
	tables := freshClientTables(t)
	delete(tables.GlobalConfig, "Fashion_ColoringPlan_Price")
	delete(tables.GlobalConfig, "Fashion_ColoringPlan_Count")

	o := newOutfitDyeHarness(t, 70208)
	o.h.e.SetTables(tables)
	grantDyeItems(t, o.h, 401, 10)

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 2})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OK" {
		t.Fatalf("fallback-with-table unlock status = %q", got)
	}
	if got := o.h.itemCount(t, 401); got != 8 {
		t.Fatalf("fallback-with-table item 401 = %d want 8", got)
	}
	if got := o.h.itemCount(t, 102); got != 0 {
		t.Fatalf("configured item consumed with missing keys: %d", got)
	}

	gameDispatch(o.h.e, o.c, 1645, map[string]any{"outfitId": 5001, "index": 14})
	if got := statusOf(o.c.readUntil(1646)); got != "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK" {
		t.Fatalf("fallback-with-table out-of-range status = %q", got)
	}
}

// TestOutfitDyeDefaultSchemeZeroSavesWithoutUnlock 验证默认 0 号方案无需先发 1645 即可直接保存染色，同时未解锁的非 0 号方案仍会被拒绝
//
// TestOutfitDyeDefaultSchemeZeroSavesWithoutUnlock verifies default scheme 0 saves dye results without a prior 1645 unlock while locked non-zero schemes are still rejected
func TestOutfitDyeDefaultSchemeZeroSavesWithoutUnlock(t *testing.T) {
	o := newOutfitDyeHarness(t, 70209)

	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0,
		"addRateColorIndex": 0, "specifyColor": map[string]any{"pos": 0, "red": 105, "green": 59, "blue": 43},
	})
	if got := statusOf(o.c.readUntil(1648)); got != "StatusCode_OK" {
		t.Fatalf("scheme 0 dye status = %q", got)
	}

	gameDispatch(o.h.e, o.c, 1655, map[string]any{
		"outfitId": 5001, "schemeIndex": 0, "pos": 0, "isSaveDyeResult": true,
	})
	if got := statusOf(o.c.readUntil(1656)); got != "StatusCode_OK" {
		t.Fatalf("scheme 0 save status = %q, want StatusCode_OK", got)
	}
	st := o.dyeKV(t)
	colors := st.Schemes[5001][0]
	if len(colors) != 1 || colors[0].Pos != 0 || colors[0].Red != 105 || colors[0].Green != 59 || colors[0].Blue != 43 {
		t.Fatalf("saved scheme 0 colors = %+v", colors)
	}

	gameDispatch(o.h.e, o.c, 1655, map[string]any{
		"outfitId": 5001, "schemeIndex": 1, "pos": 0, "isSaveDyeResult": true,
	})
	if got := statusOf(o.c.readUntil(1656)); got != "StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK" {
		t.Fatalf("locked scheme 1 save status = %q, want StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK", got)
	}
}

// TestOutfitDyeFixedColorantDeterministic 验证固定染色剂按 DyeStuff.DyeData 的行色产出结果
// 402 纯白返回 255,255,255，403 纯黑返回 0,0,0，404 返回表中的粉色，1653 与不带 specifyColor 的 1647 都不再走随机色
//
// TestOutfitDyeFixedColorantDeterministic verifies a fixed colorant yields its DyeStuff.DyeData row color
// Colorant 402 returns 255,255,255, 403 returns 0,0,0, and 404 returns the table pink, and neither 1653 nor 1647 without specifyColor falls back to a random color
func TestOutfitDyeFixedColorantDeterministic(t *testing.T) {
	tables := sharedClientTables(t)
	o := newOutfitDyeHarness(t, 70210)
	o.h.e.SetTables(tables)

	cases := []struct {
		colorant                     uint32
		wantRed, wantGreen, wantBlue uint32
	}{
		{402, 255, 255, 255},
		{403, 0, 0, 0},
		{404, 255, 135, 182},
	}
	for _, tc := range cases {
		gameDispatch(o.h.e, o.c, 1651, map[string]any{"outfitId": 5001, "colorantItemId": tc.colorant})
		_ = o.c.readUntil(1652)

		gameDispatch(o.h.e, o.c, 1653, map[string]any{"outfitId": 5001, "uvy": 0.5})
		rsp := o.c.readUntil(1654)
		color, _ := rsp.body["posColor"].(map[string]any)
		if asUint(color["red"]) != tc.wantRed || asUint(color["green"]) != tc.wantGreen || asUint(color["blue"]) != tc.wantBlue {
			t.Fatalf("1653 colorant %d color = %+v, want %d,%d,%d", tc.colorant, color, tc.wantRed, tc.wantGreen, tc.wantBlue)
		}

		gameDispatch(o.h.e, o.c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 1, "schemeIndex": 0, "addRateColorIndex": 0,
		})
		rsp = o.c.readUntil(1648)
		color, _ = rsp.body["posColor"].(map[string]any)
		if asUint(color["red"]) != tc.wantRed || asUint(color["green"]) != tc.wantGreen || asUint(color["blue"]) != tc.wantBlue {
			t.Fatalf("1647 colorant %d color = %+v, want %d,%d,%d", tc.colorant, color, tc.wantRed, tc.wantGreen, tc.wantBlue)
		}
	}
}

// TestOutfitDyeSpecifiedColorOverridesRandomAndPity 验证 specifyColor 指定的颜色优先于随机与保底
// 纯黑 0,0,0 按有效颜色处理，第 10 次染色仍返回指定颜色，保底计数照常清零
//
// TestOutfitDyeSpecifiedColorOverridesRandomAndPity verifies a specifyColor value wins over both the random draw and pity
// Pure black 0,0,0 counts as a valid color, the tenth dye still returns the specified color, and the pity counter still resets
func TestOutfitDyeSpecifiedColorOverridesRandomAndPity(t *testing.T) {
	tables := sharedClientTables(t)
	o := newOutfitDyeHarness(t, 70211)
	o.h.e.SetTables(tables)

	for i := 1; i <= 10; i++ {
		gameDispatch(o.h.e, o.c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 2, "schemeIndex": 0,
			"addRateColorIndex": uint32(i),
			"specifyColor":      map[string]any{"pos": 2, "red": 0, "green": 0, "blue": 0},
		})
		rsp := o.c.readUntil(1648)
		color, _ := rsp.body["posColor"].(map[string]any)
		if asUint(color["red"]) != 0 || asUint(color["green"]) != 0 || asUint(color["blue"]) != 0 {
			t.Fatalf("dye %d specified color = %+v, want 0,0,0", i, color)
		}
		want := uint32(i)
		if i == 10 {
			want = 0
		}
		if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != want {
			t.Fatalf("dye %d guarantee = %d, want %d", i, got, want)
		}
	}
}

// TestOutfitDyeRandomColorantKeepsPaletteDraw 验证普通染色剂在没有 specifyColor 时仍从真实色板取色
//
// TestOutfitDyeRandomColorantKeepsPaletteDraw verifies an ordinary colorant still draws from the real palette when specifyColor is absent
func TestOutfitDyeRandomColorantKeepsPaletteDraw(t *testing.T) {
	tables := sharedClientTables(t)
	o := newOutfitDyeHarness(t, 70212)
	o.h.e.SetTables(tables)

	gameDispatch(o.h.e, o.c, 1651, map[string]any{"outfitId": 5001, "colorantItemId": 401})
	_ = o.c.readUntil(1652)
	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 4, "schemeIndex": 0, "addRateColorIndex": 3,
	})
	rsp := o.c.readUntil(1648)
	color, _ := rsp.body["posColor"].(map[string]any)
	if !isPaletteColor(tables, color) {
		t.Fatalf("ordinary colorant color not from DyeStuff palette: %+v", color)
	}
	if got := asUint(color["pos"]); got != 4 {
		t.Fatalf("random dye pos = %d, want 4", got)
	}
}

// TestOutfitDyeBoundaryInputs 验证越界颜色分量收敛到 255，空 specifyColor 按纯黑处理，未知染剂无表时回退到确定性色值
//
// TestOutfitDyeBoundaryInputs verifies out-of-range components clamp to 255, an empty specifyColor means pure black, and an unknown colorant without tables falls back to a deterministic value
func TestOutfitDyeBoundaryInputs(t *testing.T) {
	o := newOutfitDyeHarness(t, 70213)

	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": 0,
		"specifyColor": map[string]any{"red": 300, "green": 260, "blue": 999},
	})
	rsp := o.c.readUntil(1648)
	color, _ := rsp.body["posColor"].(map[string]any)
	if asUint(color["red"]) != 255 || asUint(color["green"]) != 255 || asUint(color["blue"]) != 255 {
		t.Fatalf("clamped color = %+v, want 255,255,255", color)
	}

	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": 0,
		"specifyColor": map[string]any{},
	})
	rsp = o.c.readUntil(1648)
	color, _ = rsp.body["posColor"].(map[string]any)
	if asUint(color["red"]) != 0 || asUint(color["green"]) != 0 || asUint(color["blue"]) != 0 {
		t.Fatalf("empty specifyColor color = %+v, want 0,0,0", color)
	}

	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": 0,
	})
	rsp = o.c.readUntil(1648)
	if got := statusOf(rsp); got != "StatusCode_OK" {
		t.Fatalf("unknown colorant dye status = %q", got)
	}
	if _, ok := rsp.body["posColor"].(map[string]any); !ok {
		t.Fatalf("unknown colorant dye must still return a color: %+v", rsp.body)
	}
}
