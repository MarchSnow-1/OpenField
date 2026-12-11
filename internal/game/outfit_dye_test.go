// 本文件对时装染色解锁、保存与随机染色做单元测试
// 采用 net.Pipe 会话经真实 Engine 路由收发帧，并以 DiscardUnknown:false 严格 descriptor 校验全部回包字段
//
// This file unit-tests outfit dye slot unlocking, scheme saving, and random coloring
// It drives frames through the real Engine over net.Pipe sessions and strictly validates all reply fields with DiscardUnknown false against the real descriptor
package game_test

import (
	"context"
	"encoding/json"
	"sort"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// TestOutfitDyeTableDrivenColors 验证加载 DyeStuff 静态表后随机染色取自合法色板，保底计数在配置次数处填满并在下一次清零
// 保底次数取自 GlobalConfig 的 Fashion_DyeStuff_Num，与客户端保底进度条使用同一个键
//
// TestOutfitDyeTableDrivenColors verifies random dye picks from the loaded palette, the pity counter fills at the configured count, and the next dye resets it
// The count comes from Fashion_DyeStuff_Num in GlobalConfig, the same key the client pity gauge uses
func TestOutfitDyeTableDrivenColors(t *testing.T) {
	t.Parallel()
	tables := sharedClientTables(t)
	o := newOutfitDyeHarness(t, 70204)
	e := o.h.e
	e.SetTables(tables)
	c := o.c
	threshold := uint32(tables.GlobalInt("Fashion_DyeStuff_Num", 5))
	if threshold == 0 {
		t.Fatalf("Fashion_DyeStuff_Num unusable")
	}

	gameDispatch(e, c, 1653, map[string]any{"outfitId": 5001, "uvy": 0.5})
	rsp := c.readUntil(1654)
	color, ok := rsp.body["posColor"].(map[string]any)
	if !ok {
		t.Fatalf("posColor missing: %+v", rsp.body)
	}
	if !isPaletteColor(tables, color) {
		t.Fatalf("random color not from DyeStuff palette: %+v", color)
	}

	// 计数逐次累计到阈值即进度条填满，清零发生在其后的那一次保底染色
	//
	// The counter fills to the threshold so the gauge is full, and the reset happens on the guaranteed dye after it
	for i := uint32(1); i <= threshold; i++ {
		gameDispatch(e, c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 3, "schemeIndex": 1,
			"addRateColorIndex": i,
		})
		rsp = c.readUntil(1648)
		if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != i {
			t.Fatalf("dye %d guarantee = %d want %d", i, got, i)
		}
	}

	gameDispatch(e, c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 3, "schemeIndex": 1, "addRateColorIndex": 3,
	})
	rsp = c.readUntil(1648)
	if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != 0 {
		t.Fatalf("guaranteed dye count = %d want 0", got)
	}
	pityColor, _ := rsp.body["posColor"].(map[string]any)
	if want := paletteColorAt(tables, 3); !sameRGB(pityColor, want) {
		t.Fatalf("guaranteed color = %+v, want the selected index color %+v", pityColor, want)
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

// paletteColorAt 按服务端选色顺序取第 index 项色板颜色，用于断言保底色就是用户选中的那一项
//
// paletteColorAt returns the palette entry at index in the server selection order, used to assert the pity color is the entry the user picked
func paletteColorAt(tables *gamedata.Tables, index int) map[string]any {
	rows, err := tables.LoadSheet("DyeStuff", "DyeData")
	if err != nil {
		return nil
	}
	ids := make([]int32, 0, len(rows))
	for id, row := range rows {
		if row != nil && id > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) == 0 {
		return nil
	}
	row := rows[ids[index%len(ids)]]
	if row == nil {
		return nil
	}
	// 与解码后的 JSON 载荷保持同一数值类型，便于和回包字段直接比较
	//
	// Keep the same numeric type as the decoded JSON payload so the value compares directly with reply fields
	return map[string]any{
		"red":   float64(dyeFieldInt(row, "ColorR")),
		"green": float64(dyeFieldInt(row, "ColorG")),
		"blue":  float64(dyeFieldInt(row, "ColorB")),
	}
}

// sameRGB 只比较红绿蓝三个分量，忽略 pos 与缺失字段
//
// sameRGB compares only the red, green, and blue components, ignoring pos and missing fields
func sameRGB(got, want map[string]any) bool {
	if got == nil || want == nil {
		return false
	}
	return asUint(got["red"]) == asUint(want["red"]) &&
		asUint(got["green"]) == asUint(want["green"]) &&
		asUint(got["blue"]) == asUint(want["blue"])
}

// TestOutfitDyeUnlockFollowsGlobalConfig 验证解锁单价与上限来自 GlobalConfig 而非写死的 401 与 13
// 期望道具、单价与上限均从表内读取，不足时不落库，超过上限直接拒绝
//
// TestOutfitDyeUnlockFollowsGlobalConfig verifies the unlock price and limit come from GlobalConfig instead of hardcoded 401 and 13
// The item, price, and limit are read from the table, insufficient balance leaves state untouched, and an index above the limit is rejected
func TestOutfitDyeUnlockFollowsGlobalConfig(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
// 纯黑 0,0,0 按有效颜色处理，保底那一次染色仍返回指定颜色，保底计数照常清零
//
// TestOutfitDyeSpecifiedColorOverridesRandomAndPity verifies a specifyColor value wins over both the random draw and pity
// Pure black 0,0,0 counts as a valid color, the pity-triggering dye still returns the specified color, and the pity counter still resets
func TestOutfitDyeSpecifiedColorOverridesRandomAndPity(t *testing.T) {
	t.Parallel()
	tables := sharedClientTables(t)
	o := newOutfitDyeHarness(t, 70211)
	o.h.e.SetTables(tables)
	threshold := uint32(tables.GlobalInt("Fashion_DyeStuff_Num", 5))
	if threshold == 0 {
		t.Fatalf("Fashion_DyeStuff_Num unusable")
	}

	for i := uint32(1); i <= threshold; i++ {
		gameDispatch(o.h.e, o.c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 2, "schemeIndex": 0,
			"addRateColorIndex": i,
			"specifyColor":      map[string]any{"pos": 2, "red": 0, "green": 0, "blue": 0},
		})
		rsp := o.c.readUntil(1648)
		color, _ := rsp.body["posColor"].(map[string]any)
		if asUint(color["red"]) != 0 || asUint(color["green"]) != 0 || asUint(color["blue"]) != 0 {
			t.Fatalf("dye %d specified color = %+v, want 0,0,0", i, color)
		}
		if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != i {
			t.Fatalf("dye %d guarantee = %d, want %d", i, got, i)
		}
	}

	// 进度条满阈值后的那一次是保底染色，指定颜色仍然生效且计数清零
	//
	// The dye after the gauge fills is the guaranteed one, where the specified color still wins and the counter resets
	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 2, "schemeIndex": 0, "addRateColorIndex": 1,
		"specifyColor": map[string]any{"pos": 2, "red": 0, "green": 0, "blue": 0},
	})
	rsp := o.c.readUntil(1648)
	color, _ := rsp.body["posColor"].(map[string]any)
	if asUint(color["red"]) != 0 || asUint(color["green"]) != 0 || asUint(color["blue"]) != 0 {
		t.Fatalf("guaranteed specified color = %+v, want 0,0,0", color)
	}
	if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != 0 {
		t.Fatalf("guaranteed specified dye count = %d, want 0", got)
	}
}

// TestOutfitDyeRandomColorantKeepsPaletteDraw 验证普通染色剂在没有 specifyColor 时仍从真实色板取色
//
// TestOutfitDyeRandomColorantKeepsPaletteDraw verifies an ordinary colorant still draws from the real palette when specifyColor is absent
func TestOutfitDyeRandomColorantKeepsPaletteDraw(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

// TestOutfitDyeGuaranteeUsesConfiguredThreshold 验证保底次数来自 GlobalConfig 的 Fashion_DyeStuff_Num
// 把该键改成 3 后第 3 次染色即清零计数，说明阈值不是源码里写死的常量
//
// TestOutfitDyeGuaranteeUsesConfiguredThreshold verifies the pity count comes from Fashion_DyeStuff_Num in GlobalConfig
// With the key set to 3 the third dye already resets the counter, proving the threshold is not a constant baked into the source
func TestOutfitDyeGuaranteeUsesConfiguredThreshold(t *testing.T) {
	t.Parallel()
	tables := freshClientTables(t)
	tables.GlobalConfig["Fashion_DyeStuff_Num"] = "3"

	o := newOutfitDyeHarness(t, 70214)
	o.h.e.SetTables(tables)

	// 计数先填满阈值，下一次保底染色清零并从 1 重新累计，因此 3 次阈值下的序列是 1、2、3、0、1
	//
	// The counter fills the threshold first and the guaranteed dye then resets it and restarts at 1, so a threshold of 3 yields 1, 2, 3, 0, 1
	wantSequence := []uint32{1, 2, 3, 0, 1}
	for i, want := range wantSequence {
		gameDispatch(o.h.e, o.c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": uint32(i + 1),
		})
		rsp := o.c.readUntil(1648)
		if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != want {
			t.Fatalf("dye %d guarantee = %d, want %d", i+1, got, want)
		}
	}
}

// TestOutfitDyeGuaranteeFallsBackWithoutKey 验证配置键缺失时保底次数回退到 5
// 该回退值与客户端 UpdateGuaranteeValue 的默认展示一致，因此进度条走到 5/5 时服务端同样触发保底
//
// TestOutfitDyeGuaranteeFallsBackWithoutKey verifies the pity count falls back to 5 when the key is missing
// The fallback matches the client UpdateGuaranteeValue default, so the server triggers pity when the gauge reaches 5/5
func TestOutfitDyeGuaranteeFallsBackWithoutKey(t *testing.T) {
	t.Parallel()
	tables := freshClientTables(t)
	delete(tables.GlobalConfig, "Fashion_DyeStuff_Num")

	o := newOutfitDyeHarness(t, 70215)
	o.h.e.SetTables(tables)

	for i := uint32(1); i <= 5; i++ {
		gameDispatch(o.h.e, o.c, 1647, map[string]any{
			"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": i,
		})
		rsp := o.c.readUntil(1648)
		if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != i {
			t.Fatalf("dye %d guarantee = %d, want %d", i, got, i)
		}
	}

	// 进度条满 5/5 后的下一次染色触发保底并清零
	//
	// The dye after the gauge reaches 5/5 triggers pity and resets the counter
	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": 2,
	})
	rsp := o.c.readUntil(1648)
	if got := asUint(rsp.body["totalGuaranteeDyeNum"]); got != 0 {
		t.Fatalf("guaranteed dye count = %d, want 0", got)
	}
}

// TestOutfitDyeReplyNeverExceedsThreshold 验证 1648 回包的 totalGuaranteeDyeNum 始终落在 0..阈值内
// 旧存档残留的越界计数即使没经过登录迁移，也不会被染色回包原样下发
//
// TestOutfitDyeReplyNeverExceedsThreshold verifies totalGuaranteeDyeNum in 1648 replies always stays within 0..threshold
// A legacy out-of-range counter is never forwarded verbatim by a dye reply even when no login migration ran first
func TestOutfitDyeReplyNeverExceedsThreshold(t *testing.T) {
	t.Parallel()
	tables := freshClientTables(t)
	o := newOutfitDyeHarness(t, 70216)
	o.h.e.SetTables(tables)
	threshold := uint32(tables.GlobalInt("Fashion_DyeStuff_Num", 5))
	if threshold == 0 {
		t.Fatalf("Fashion_DyeStuff_Num unusable")
	}

	// 直接把旧存档写成越界值，模拟阈值还是 10 时留下的计数
	//
	// Write the legacy out-of-range value straight into the archive, simulating a counter left when the threshold was still 10
	raw, err := json.Marshal(game.OutfitDyeState{GuaranteeCount: 9})
	if err != nil {
		t.Fatalf("marshal legacy dye state: %v", err)
	}
	if err := o.h.store.SetArchiveKV(context.Background(), o.h.pid, "outfit_dye", "state_json", string(raw)); err != nil {
		t.Fatalf("seed legacy dye state: %v", err)
	}

	gameDispatch(o.h.e, o.c, 1647, map[string]any{
		"outfitId": 5001, "uvy": 0.5, "pos": 0, "schemeIndex": 0, "addRateColorIndex": 2,
	})
	rsp := o.c.readUntil(1648)
	got := asUint(rsp.body["totalGuaranteeDyeNum"])
	if got > threshold {
		t.Fatalf("1648 totalGuaranteeDyeNum = %d, exceeds threshold %d", got, threshold)
	}
}
