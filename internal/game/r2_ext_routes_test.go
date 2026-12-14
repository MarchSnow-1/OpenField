// 本文件对 ext_routes.go 的餐厅、转盘、SP 与活动奖励回包做真实 descriptor 严格往返测试
// 测试经真实 Engine.OnPacket 路由收发帧，并用 DiscardUnknown:false 逐字段校验响应无丢弃
//
// This file strictly validates restaurant, turntable, SP, and activity reply handlers against the real descriptor
// Tests drive frames through the real Engine.OnPacket route and reject any dropped response field with DiscardUnknown false
package game_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/protocoldata"
)

// r2ExtHarness 建立带临时 SQLite 存储的扩展路由测试环境，测试数据仅使用 example 占位值
//
// r2ExtHarness builds an extended-route test environment with a temporary SQLite store using example fixtures only
type r2ExtHarness struct {
	h *commerceStoreHarness
	c *mpTestClient
}

func newR2ExtHarness(t *testing.T, pid uint32) *r2ExtHarness {
	t.Helper()
	h := newCommerceStoreHarness(t, pid)
	c := newMPTestClient(t, h.reg, h.e, 71000+uint64(pid), pid, "example")
	return &r2ExtHarness{h: h, c: c}
}

// seedR2Items 通过存储层直接预置道具库存，避免依赖其它发货协议
//
// seedR2Items seeds inventory through the store directly instead of depending on another grant opcode
func seedR2Items(t *testing.T, h *commerceStoreHarness, itemID uint32, count int64) {
	t.Helper()
	key := strconv.FormatUint(uint64(itemID), 10)
	raw, err := json.Marshal(map[string]int64{key: count})
	if err != nil {
		t.Fatalf("marshal r2 inventory: %v", err)
	}
	if err := h.store.SetArchiveKV(context.Background(), h.pid, "inventory", "items_json", string(raw)); err != nil {
		t.Fatalf("seed r2 items: %v", err)
	}
}

// strictR2RoundTrip 用真实 descriptor 严格校验字段集合能无丢弃编解码往返
//
// strictR2RoundTrip strictly checks a field set round-trips through the real descriptor without drops
func (o *r2ExtHarness) strictR2RoundTrip(t *testing.T, msgID uint32, fields map[string]any) {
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

// r2ItemDetail 构造一个合法的 ItemDetail 字段集合，测试所有奖励字段沿用同一结构
//
// r2ItemDetail builds a legal ItemDetail field set shared by all reward field assertions
func r2ItemDetail() map[string]any {
	return map[string]any{
		"mainItem": map[string]any{
			"itemId":   102,
			"baseItem": map[string]any{"itemId": 102, "num": "10"},
		},
	}
}

// TestR2ExtRestaurantGridAndEat 验证 2732 格子字段、2733 repeated grid 与 enum、2734/2736 grid 为数组
//
// TestR2ExtRestaurantGridAndEat verifies 2732 grid fields, 2733 repeated grid and enum, and array grids in 2734/2736
func TestR2ExtRestaurantGridAndEat(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71301)
	seedR2Items(t, o.h, 102, 1000)

	gameDispatch(o.h.e, o.c, 2731, map[string]any{"activity_id": 9})
	info := o.c.readUntil(2732)
	assertFrameStatus(t, "2731", info, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2732, info.body)
	grids, ok := info.body["grid_list"].([]any)
	if !ok || len(grids) != 8 {
		t.Fatalf("2732 grid_list = %+v want 8 entries", info.body["grid_list"])
	}
	for i, raw := range grids {
		grid, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("2732 grid[%d] = %T want map", i, raw)
		}
		if asUint(grid["index"]) != uint32(i+1) {
			t.Fatalf("2732 grid[%d].index = %v want %d", i, grid["index"], i+1)
		}
		// 原型 proto3 零值不落线，用 descriptor 严格解码后断言字段语义正确
		// Proto3 omits zero scalars on the wire, so assert field semantics after strict descriptor decoding
		gridBytes, err := json.Marshal(grid)
		if err != nil {
			t.Fatalf("marshal 2732 grid[%d]: %v", i, err)
		}
		md := o.h.reg.ByMsgID[2732]
		gridField := md.Fields().ByName("grid_list")
		gridMsg := dynamicpb.NewMessage(gridField.Message())
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(gridBytes, gridMsg); err != nil {
			t.Fatalf("strict decode 2732 grid[%d]: %v", i, err)
		}
		unlockField := gridField.Message().Fields().ByName("isUnLock")
		if gridMsg.Has(unlockField) && gridMsg.Get(unlockField).Bool() {
			t.Fatalf("2732 grid[%d].isUnLock = true want false", i)
		}
		foodField := gridField.Message().Fields().ByName("food")
		if gridMsg.Has(foodField) && gridMsg.Get(foodField).Uint() != 0 {
			t.Fatalf("2732 grid[%d].food = %v want 0", i, gridMsg.Get(foodField).Uint())
		}
	}

	// 2733 请求侧 grid 为 repeated，type 为 enum，使用枚举名与数组才能命中真实 handler
	// The 2733 request grid is repeated and type is an enum, so the enum name and an array are needed to reach the real handler
	gameDispatch(o.h.e, o.c, 2733, map[string]any{
		"activity_id": 9, "type": "RestaurantGameOperateType_Buy",
		"buy_pool_id": 7, "grid": []any{3},
	})
	operate := o.c.readUntil(2734)
	assertFrameStatus(t, "2733", operate, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2734, operate.body)
	opGrids, ok := operate.body["grid"].([]any)
	if !ok || len(opGrids) != 1 {
		t.Fatalf("2734 grid = %+v want one entry", operate.body["grid"])
	}
	if grid, ok := opGrids[0].(map[string]any); !ok || asUint(grid["food"]) != 7 {
		t.Fatalf("2734 grid[0] = %+v want food 7", opGrids[0])
	}

	// 2735 请求侧 grid 是标量 uint32，响应侧 grid 是 repeated
	// The 2735 request grid is a scalar uint32 while the response grid is repeated
	gameDispatch(o.h.e, o.c, 2735, map[string]any{
		"activity_id": 9, "customer_index": 2, "grid": 3,
	})
	eat := o.c.readUntil(2736)
	assertFrameStatus(t, "2735", eat, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2736, eat.body)
	eatGrids, ok := eat.body["grid"].([]any)
	if !ok || len(eatGrids) != 1 {
		t.Fatalf("2736 grid = %+v want one entry", eat.body["grid"])
	}
	if grid, ok := eatGrids[0].(map[string]any); !ok || asUint(grid["food"]) != 0 {
		t.Fatalf("2736 grid[0] = %+v want food 0", eatGrids[0])
	}
	if asUint(eat.body["customer_index"]) != 2 || asUint(eat.body["activity_id"]) != 9 {
		t.Fatalf("2736 echo fields = %+v", eat.body)
	}
}

// TestR2ExtTurntableRejectsMissingConfig 验证未配置活动不会进入假抽奖路径，记录查询仍返回空数组
//
// TestR2ExtTurntableRejectsMissingConfig verifies an unconfigured activity cannot enter the fake draw path and record queries stay empty
func TestR2ExtTurntableRejectsMissingConfig(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71302)

	gameDispatch(o.h.e, o.c, 2635, map[string]any{"activity_id": 11, "draw_times": 2})
	draw := o.c.readUntil(2636)
	assertFrameStatus(t, "2635", draw, "StatusCode_MODULE_CLOSE")
	o.strictR2RoundTrip(t, 2636, draw.body)
	if _, ok := draw.body["rewardIndexes"]; ok {
		t.Fatalf("rejected 2636 must not return reward indexes: %+v", draw.body)
	}

	gameDispatch(o.h.e, o.c, 2637, map[string]any{"activity_id": 11, "page": 1})
	record := o.c.readUntil(2638)
	assertFrameStatus(t, "2637", record, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2638, record.body)
	if records, ok := record.body["records"].([]any); ok && len(records) != 0 {
		t.Fatalf("2638 records = %+v want no entries", record.body["records"])
	}
}

// TestR2ExtTurntableRecordPageSize 验证 2637 历史记录每页最多五条，翻页偏移与总页数按五条计算
// 测试预置四十条记录，覆盖首页、末页、越界页与缺省页码
//
// TestR2ExtTurntableRecordPageSize verifies 2637 returns at most five records per page with offsets and total pages based on five
// The test seeds forty records and covers the first page, last page, out-of-range page, and omitted page
func TestR2ExtTurntableRecordPageSize(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71307)
	const activityID uint32 = 260815011
	const totalRecords = 40
	records := make([]any, 0, totalRecords)
	for i := 0; i < totalRecords; i++ {
		records = append(records, map[string]any{
			"index": i + 1, "itemId": 102, "itemNum": 1, "drawTime": 1796209187 + i,
		})
	}
	state, err := json.Marshal(map[string]any{"records": records})
	if err != nil {
		t.Fatalf("marshal turntable records: %v", err)
	}
	if err := o.h.store.SetArchiveKV(context.Background(), o.h.pid, "ext_route", fmt.Sprintf("turntable:%d", activityID), string(state)); err != nil {
		t.Fatalf("seed turntable records: %v", err)
	}

	assertPage := func(page uint32, wantCount int) {
		t.Helper()
		gameDispatch(o.h.e, o.c, 2637, map[string]any{"activity_id": activityID, "page": page})
		rsp := o.c.readUntil(2638)
		assertFrameStatus(t, fmt.Sprintf("2637 page %d", page), rsp, "StatusCode_OK")
		o.strictR2RoundTrip(t, 2638, rsp.body)
		if got := asUint(rsp.body["page"]); got != page {
			t.Fatalf("2638 page = %d want %d", got, page)
		}
		if got := asUint(rsp.body["totalPage"]); got != 8 {
			t.Fatalf("2638 totalPage = %d want 8", got)
		}
		entries, _ := rsp.body["records"].([]any)
		if len(entries) != wantCount {
			t.Fatalf("2638 page %d records = %d want %d", page, len(entries), wantCount)
		}
		for i, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				t.Fatalf("2638 page %d record[%d] = %T want map", page, i, raw)
			}
			wantIndex := uint32((int(page)-1)*5 + i + 1)
			if got := asUint(entry["index"]); got != wantIndex {
				t.Fatalf("2638 page %d record[%d].index = %d want %d", page, i, got, wantIndex)
			}
		}
	}

	for page := uint32(1); page <= 8; page++ {
		assertPage(page, 5)
	}
	assertPage(9, 0)

	gameDispatch(o.h.e, o.c, 2637, map[string]any{"activity_id": activityID})
	omitted := o.c.readUntil(2638)
	if got := asUint(omitted.body["page"]); got != 1 {
		t.Fatalf("2638 omitted page = %d want 1", got)
	}
}

// TestR2ExtSPOperateEnum 验证 2695 用枚举名请求返回 OK 并回显合法 enum
//
// TestR2ExtSPOperateEnum verifies 2695 accepts an enum-name request and echoes a legal enum
func TestR2ExtSPOperateEnum(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71303)

	gameDispatch(o.h.e, o.c, 2695, map[string]any{
		"operateType": "SPOperateType_Open", "password": "example",
	})
	rsp := o.c.readUntil(2696)
	assertFrameStatus(t, "2695", rsp, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2696, rsp.body)
	if got := rsp.body["operateType"]; got != "SPOperateType_Open" {
		t.Fatalf("2696 operateType = %v want SPOperateType_Open", got)
	}
}

// TestR2ExtActivityReplies 验证 4512 与 4520 响应字段由 handler 真实回填
//
// TestR2ExtActivityReplies verifies 4512 and 4520 responses carry handler-filled fields
func TestR2ExtActivityReplies(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71304)
	seedR2Items(t, o.h, 101, 10)

	gameDispatch(o.h.e, o.c, 4511, map[string]any{"activity_id": 5, "condition_id": 6})
	rsp := o.c.readUntil(4512)
	assertFrameStatus(t, "4511", rsp, "StatusCode_OK")
	o.strictR2RoundTrip(t, 4512, rsp.body)
	if asUint(rsp.body["activity_id"]) != 5 || asUint(rsp.body["condition_id"]) != 6 {
		t.Fatalf("4512 echo fields = %+v", rsp.body)
	}
	if rewards, ok := rsp.body["rewards"].([]any); !ok || len(rewards) == 0 {
		t.Fatalf("4512 rewards = %+v want non-empty", rsp.body["rewards"])
	}

	gameDispatch(o.h.e, o.c, 4519, map[string]any{"num": 2, "activity_id": 7})
	koi := o.c.readUntil(4520)
	assertFrameStatus(t, "4519", koi, "StatusCode_OK")
	o.strictR2RoundTrip(t, 4520, koi.body)
	if asUint(koi.body["num"]) != 2 || asUint(koi.body["activity_id"]) != 7 {
		t.Fatalf("4520 echo fields = %+v", koi.body)
	}
	codes, ok := koi.body["codes"].([]any)
	if !ok || len(codes) != 2 {
		t.Fatalf("4520 codes = %+v want 2 entries", koi.body["codes"])
	}
}

// TestR2ExtAllReplySchemas 覆盖本文件全部响应 op 的代表字段集合严格往返
//
// TestR2ExtAllReplySchemas strictly round-trips representative field sets for every reply opcode in this file
func TestR2ExtAllReplySchemas(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71305)
	reward := r2ItemDetail()
	cases := []struct {
		msgID  uint32
		fields map[string]any
	}{
		{2522, map[string]any{"status": "StatusCode_OK"}},
		{2122, map[string]any{"status": "StatusCode_OK", "rewards": []any{reward}}},
		{2171, map[string]any{"status": "StatusCode_OK"}},
		{2532, map[string]any{"status": "StatusCode_OK", "itemDetails": []any{reward}}},
		{2574, map[string]any{"status": "StatusCode_OK", "items": []any{}, "orderNo": "example"}},
		{2572, map[string]any{"status": "StatusCode_OK", "name": "example", "phone": "example", "address": "example", "items": []any{}, "orderNo": "example"}},
		{2636, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "rewardIndexes": []any{1}, "rewards": []any{reward}}},
		{2638, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "page": 1, "totalPage": 1, "records": []any{map[string]any{"index": 1, "itemId": 102, "itemNum": 20, "drawTime": 1}}}},
		{2732, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "grid_list": []any{map[string]any{"index": 1, "food": 0, "isUnLock": false}}, "dungeon_info": map[string]any{}}},
		{2734, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "grid": []any{map[string]any{"index": 1, "food": 7, "isUnLock": false}}, "itemDetails": []any{reward}}},
		{2736, map[string]any{"status": "StatusCode_OK", "customer_index": 1, "grid": []any{map[string]any{"index": 1, "food": 0, "isUnLock": false}}, "dungeon_info": map[string]any{}, "activity_id": 1}},
		{2740, map[string]any{"status": "StatusCode_OK", "quest": map[string]any{"quest_id": 1}, "itemDetails": []any{reward}, "activity_id": 1}},
		{1486, map[string]any{"status": "StatusCode_OK", "updateItems": []any{reward}, "rewardedAchievementIdLst": []any{1}}},
		{1996, map[string]any{"status": "StatusCode_OK", "param": 1, "poolType": 2, "rewards": []any{reward}}},
		{2253, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "condition_id": 2, "rewards": []any{reward}}},
		{4512, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "condition_id": 2, "rewards": []any{reward}}},
		{2255, map[string]any{"status": "StatusCode_OK", "rewards": []any{reward}}},
		{2264, map[string]any{"status": "StatusCode_OK", "playerId": 1}},
		{2536, map[string]any{"status": "StatusCode_OK"}},
		{2696, map[string]any{"status": "StatusCode_OK", "operateType": "SPOperateType_Open", "sp_open_status": true, "sp_check_status": false}},
		{4504, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "npc_id": 2, "hit_count": 3}},
		{4502, map[string]any{"status": "StatusCode_OK", "activity_id": 1, "seq_list": []any{1}, "rewards": []any{reward}}},
		{4516, map[string]any{"status": "StatusCode_OK", "txt": "example", "activity_id": 1}},
		{4520, map[string]any{"status": "StatusCode_OK", "num": 1, "codes": []any{"example"}, "activity_id": 1}},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("msg_%d", tc.msgID), func(t *testing.T) {
			o.strictR2RoundTrip(t, tc.msgID, tc.fields)
		})
	}
}

// TestR2ExtQuestRewardNoNestedActivity 验证 2740 的 quest 内层不含 activity_id 且顶层仍带回活动编号
//
// TestR2ExtQuestRewardNoNestedActivity verifies 2740 quest has no nested activity_id while the top level still echoes it
func TestR2ExtQuestRewardNoNestedActivity(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71306)

	gameDispatch(o.h.e, o.c, 2739, map[string]any{"quest_id": 4, "activity_id": 9})
	rsp := o.c.readUntil(2740)
	assertFrameStatus(t, "2739", rsp, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2740, rsp.body)
	quest, ok := rsp.body["quest"].(map[string]any)
	if !ok || asUint(quest["quest_id"]) != 4 {
		t.Fatalf("2740 quest = %+v want quest_id 4", rsp.body["quest"])
	}
	if _, ok := quest["activity_id"]; ok {
		t.Fatalf("2740 quest must not carry nested activity_id: %+v", quest)
	}
	if asUint(rsp.body["activity_id"]) != 9 {
		t.Fatalf("2740 activity_id = %v want 9", rsp.body["activity_id"])
	}
}

// TestActivityGiftRewardUsesConfiguredItems 验证 2121 按 ActivityGift 配置发放真实奖励
// 期望物品与数量从同一份配置快照读取
//
// TestActivityGiftRewardUsesConfiguredItems verifies that 2121 grants the configured ActivityGift rewards
// Expected items and counts come from the same config snapshot so the test does not pin an old fixed reward
func TestActivityGiftRewardUsesConfiguredItems(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71401)
	tables := commerceClientTables(t)
	o.h.e.SetTables(tables)
	const activityID = uint32(3001)
	const achieveID = uint32(80300101)
	def, ok := tables.ActivityGift(activityID)
	if !ok {
		t.Fatalf("example activity gift %d missing", activityID)
	}
	var wantItemID uint32
	var wantCount int64
	found := false
	for _, entry := range def.Items {
		if entry.AchieveID != achieveID {
			continue
		}
		if len(entry.Rewards) == 0 {
			t.Fatalf("activity %d achieve %d has empty rewards", activityID, achieveID)
		}
		wantItemID, wantCount, found = entry.Rewards[0].ItemID, int64(entry.Rewards[0].Count), true
		break
	}
	if !found {
		t.Fatalf("activity %d achieve %d missing", activityID, achieveID)
	}

	// 登录天数条件成就（82）的领奖受进度约束，先跑统一登录推进使进度达到目标
	//
	// Login-days achieves (82) claim only after the progress gate, so run the unified login advancement first
	o.h.e.PushActivityInitNotices(o.c.sess, time.Now().UnixMilli())

	gameDispatch(o.h.e, o.c, 2121, map[string]any{"activityId": activityID, "achieveId": achieveID})
	rsp := o.c.readUntil(2122)
	assertFrameStatus(t, "configured activity gift", rsp, "StatusCode_OK")
	if got := o.h.itemCount(t, wantItemID); got != wantCount {
		t.Fatalf("activity gift granted item %d count = %d want %d", wantItemID, got, wantCount)
	}
}

// TestActivityGiftMissingAchieveDoesNotConsumeClaim 验证配置查不到时回 CFG_NOT_FOUND 且不占用当日领取记录
// 连续两次请求都应因配置缺失被拒，而不是第二次变成重复领取
//
// TestActivityGiftMissingAchieveDoesNotConsumeClaim verifies that a missing config returns CFG_NOT_FOUND without consuming the daily claim
// Two consecutive requests must both be rejected for missing config rather than the second becoming a repeated claim
func TestActivityGiftMissingAchieveDoesNotConsumeClaim(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71402)
	o.h.e.SetTables(commerceClientTables(t))
	const activityID = uint32(3001)
	const missingAchieveID = uint32(89999999)
	for i := 0; i < 2; i++ {
		gameDispatch(o.h.e, o.c, 2121, map[string]any{"activityId": activityID, "achieveId": missingAchieveID})
		assertFrameStatus(t, "missing activity gift", o.c.readUntil(2122), "StatusCode_CFG_NOT_FOUND")
	}
	if got := o.h.itemCount(t, 102); got != 0 {
		t.Fatalf("missing activity gift granted item 102 count = %d", got)
	}
}

// r2TablesWithRestaurantQuest 构造一份补充餐厅任务子表的静态表
// 测试复用真实 cfg 描述符并以手工行集覆盖配置命中分支
//
// r2TablesWithRestaurantQuest builds a table set with the restaurant quest sheet added
// Tests reuse the real cfg descriptors with a hand-written row set to cover the config-hit branch
func r2TablesWithRestaurantQuest(t *testing.T) *gamedata.Tables {
	t.Helper()
	base, err := protocoldata.LoadFromEnv()
	if err != nil {
		t.Skipf("protocol data container not available, set OPENFIELD_TABLES to run this test: %v", err)
	}
	rows := map[string][]map[string]any{
		"RestaurantGame.RestaurantGameQuest": {
			{
				"ID": 12000,
				"RestaurantGameQuestGroupInfo": []any{
					map[string]any{
						"GameQuestID": 1, "GameCoin": 100, "GameCoinID": 1601,
						"GameIntegralItem": 1600, "GameIntegral": 1,
					},
					map[string]any{
						"GameQuestID": 2, "GameCoin": 150, "GameCoinID": 1601,
						"GameIntegralItem": 1600, "GameIntegral": 2,
					},
				},
			},
		},
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("marshal restaurant quest rows: %v", err)
	}
	container, err := protocoldata.Encode("example", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: base.CfgDescriptors()},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: payload},
	})
	if err != nil {
		t.Fatalf("encode restaurant quest container: %v", err)
	}
	data, err := protocoldata.Decode(container)
	if err != nil {
		t.Fatalf("decode restaurant quest container: %v", err)
	}
	tables, err := gamedata.LoadProtocolData(data)
	if err != nil {
		t.Fatalf("load restaurant quest tables: %v", err)
	}
	return tables
}

// TestR2ExtBuyGameCoinUsesConfiguredRatio 验证买游戏币按 GameCoinBuy 的币种与比例扣费并发放
// 期望值直接从同一份配置快照推导，不固化客户端资源的固定数值
//
// TestR2ExtBuyGameCoinUsesConfiguredRatio verifies the buy request charges and grants by the GameCoinBuy currency and ratio
// Expected values come from the same config snapshot so the case does not pin client resource numbers
func TestR2ExtBuyGameCoinUsesConfiguredRatio(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71410)
	tables := commerceClientTables(t)
	o.h.e.SetTables(tables)
	cfg := tables.GlobalInts("GameCoinBuy")
	if len(cfg) < 3 {
		t.Fatalf("GameCoinBuy = %v want at least 3 values", cfg)
	}
	currency, costPerBatch, coinsPerBatch := uint32(cfg[0]), cfg[1], cfg[2]
	seedR2Items(t, o.h, currency, 1000)

	gameDispatch(o.h.e, o.c, 2531, map[string]any{"buy_count": 2})
	rsp := o.c.readUntil(2532)
	assertFrameStatus(t, "2531 configured", rsp, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2532, rsp.body)
	if got := o.h.itemCount(t, currency); got != 1000-costPerBatch*2 {
		t.Fatalf("2531 charged currency %d balance = %d want %d", currency, got, 1000-costPerBatch*2)
	}
	if got := o.h.itemCount(t, 101); got != coinsPerBatch*2 {
		t.Fatalf("2531 granted game coins = %d want %d", got, coinsPerBatch*2)
	}
	details, ok := rsp.body["itemDetails"].([]any)
	if !ok || len(details) != 1 {
		t.Fatalf("2531 itemDetails = %+v want one entry", rsp.body["itemDetails"])
	}
}

// TestR2ExtBuyGameCoinFallsBackWithoutConfig 验证缺少静态表时买游戏币沿用兼容比例
//
// TestR2ExtBuyGameCoinFallsBackWithoutConfig verifies the buy request keeps the legacy ratio when no tables are loaded
func TestR2ExtBuyGameCoinFallsBackWithoutConfig(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71411)
	seedR2Items(t, o.h, 102, 1000)

	gameDispatch(o.h.e, o.c, 2531, map[string]any{"buy_count": 1})
	rsp := o.c.readUntil(2532)
	assertFrameStatus(t, "2531 fallback", rsp, "StatusCode_OK")
	if got := o.h.itemCount(t, 102); got != 900 {
		t.Fatalf("2531 fallback currency balance = %d want 900", got)
	}
	if got := o.h.itemCount(t, 101); got != 100 {
		t.Fatalf("2531 fallback game coins = %d want 100", got)
	}
}

// TestR2ExtRestaurantQuestRewardUsesConfiguredTable 验证餐厅任务按 GameQuestID 发放真实代币与积分奖励
// 同一任务当天重放返回 REPEAT_GET_REWARD 且库存不再变化
//
// TestR2ExtRestaurantQuestRewardUsesConfiguredTable verifies restaurant quest rewards use the configured coin and integral items
// A same-day replay returns REPEAT_GET_REWARD and leaves the inventory unchanged
func TestR2ExtRestaurantQuestRewardUsesConfiguredTable(t *testing.T) {
	o := newR2ExtHarness(t, 71412)
	o.h.e.SetTables(r2TablesWithRestaurantQuest(t))

	gameDispatch(o.h.e, o.c, 2739, map[string]any{"quest_id": 1, "activity_id": 9})
	rsp := o.c.readUntil(2740)
	assertFrameStatus(t, "2739 configured", rsp, "StatusCode_OK")
	o.strictR2RoundTrip(t, 2740, rsp.body)
	if got := o.h.itemCount(t, 1601); got != 100 {
		t.Fatalf("2739 game coin item 1601 = %d want 100", got)
	}
	if got := o.h.itemCount(t, 1600); got != 1 {
		t.Fatalf("2739 integral item 1600 = %d want 1", got)
	}
	if got := o.h.itemCount(t, 102); got != 0 {
		t.Fatalf("2739 must not grant legacy item 102, got %d", got)
	}
	if details, ok := rsp.body["itemDetails"].([]any); !ok || len(details) != 2 {
		t.Fatalf("2739 itemDetails = %+v want two entries", rsp.body["itemDetails"])
	}

	gameDispatch(o.h.e, o.c, 2739, map[string]any{"quest_id": 1, "activity_id": 9})
	assertFrameStatus(t, "2739 replay", o.c.readUntil(2740), "StatusCode_REPEAT_GET_REWARD")
	if got := o.h.itemCount(t, 1601); got != 100 {
		t.Fatalf("2739 replay changed game coins to %d", got)
	}
}

// TestR2ExtRestaurantQuestRewardFallsBackWithoutTable 验证餐厅任务表缺失时沿用兼容奖励 102×50
//
// TestR2ExtRestaurantQuestRewardFallsBackWithoutTable verifies the legacy 102×50 reward when the restaurant sheet is missing
func TestR2ExtRestaurantQuestRewardFallsBackWithoutTable(t *testing.T) {
	t.Parallel()
	o := newR2ExtHarness(t, 71413)

	gameDispatch(o.h.e, o.c, 2739, map[string]any{"quest_id": 1, "activity_id": 9})
	rsp := o.c.readUntil(2740)
	assertFrameStatus(t, "2739 fallback", rsp, "StatusCode_OK")
	if got := o.h.itemCount(t, 102); got != 50 {
		t.Fatalf("2739 fallback item 102 = %d want 50", got)
	}
}

// TestR2ExtInviteRewardUsesConfiguredPool 验证邀请与召回领奖按 ActivityInviteQuestPoolItem 发放真实奖励
// 期望奖励从同一份配置快照读取，两个协议共用同一条任务链配置
//
// TestR2ExtInviteRewardUsesConfiguredPool verifies invite and recall claims grant the configured ActivityInviteQuestPoolItem rewards
// Expected rewards come from the same config snapshot, and both opcodes share one quest chain
func TestR2ExtInviteRewardUsesConfiguredPool(t *testing.T) {
	t.Parallel()
	tables := commerceClientTables(t)
	invite, ok := tables.ActivityInvite(6001)
	if !ok {
		t.Fatalf("example invite activity 6001 missing")
	}
	quests, ok := tables.ActivityInviteQuestPool(invite.InvitorQuestGroup)
	if !ok || len(quests) == 0 || len(quests[0].Rewards) == 0 {
		t.Fatalf("example invite quest pool %d missing rewards", invite.InvitorQuestGroup)
	}
	quest, want := quests[0], quests[0].Rewards[0]

	for _, tc := range []struct {
		name string
		pid  uint32
		req  uint32
		rsp  uint32
	}{
		{"invite", 71414, 2252, 2253},
		{"recall", 71415, 4511, 4512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newR2ExtHarness(t, tc.pid)
			o.h.e.SetTables(tables)
			gameDispatch(o.h.e, o.c, tc.req, map[string]any{"activity_id": 6001, "condition_id": quest.AchieveID})
			rsp := o.c.readUntil(tc.rsp)
			assertFrameStatus(t, tc.name, rsp, "StatusCode_OK")
			o.strictR2RoundTrip(t, tc.rsp, rsp.body)
			if got := o.h.itemCount(t, want.ItemID); got != int64(want.Count) {
				t.Fatalf("%s granted item %d = %d want %d", tc.name, want.ItemID, got, want.Count)
			}
			if got := o.h.itemCount(t, 102); got != 0 {
				t.Fatalf("%s must not grant legacy item 102, got %d", tc.name, got)
			}
		})
	}
}

// TestR2ExtInviteRewardFallsBackWithoutTable 验证邀请与召回在配置缺失时沿用兼容奖励 102×80
//
// TestR2ExtInviteRewardFallsBackWithoutTable verifies invite and recall keep the legacy 102×80 reward without tables
func TestR2ExtInviteRewardFallsBackWithoutTable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		pid  uint32
		req  uint32
		rsp  uint32
	}{
		{"invite", 71416, 2252, 2253},
		{"recall", 71417, 4511, 4512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newR2ExtHarness(t, tc.pid)
			gameDispatch(o.h.e, o.c, tc.req, map[string]any{"activity_id": 9, "condition_id": 6})
			rsp := o.c.readUntil(tc.rsp)
			assertFrameStatus(t, tc.name, rsp, "StatusCode_OK")
			if got := o.h.itemCount(t, 102); got != 80 {
				t.Fatalf("%s fallback item 102 = %d want 80", tc.name, got)
			}
		})
	}
}
