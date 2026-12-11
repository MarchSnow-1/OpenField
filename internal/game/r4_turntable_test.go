// 本文件验证活动皮肤扭蛋的主子表映射、真实权重、首抽消耗、outfit 奖励分支与剩余次数持久化
// 测试使用真实静态表与临时 SQLite 库，并通过固定奖池夹具避免随机结果影响断言
//
// This file verifies activity skin gacha joins, configured weights, first-draw cost, outfit rewards, and persisted remaining counts
// Tests use real static tables with a temporary SQLite store and a fixed pool fixture to keep random outcomes out of assertions
package game

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"openfield/internal/gamedata"
	"openfield/internal/store"
)

// turntableTestEnv 聚合活动转盘测试所需的引擎、静态表、协议注册表与存储
//
// turntableTestEnv groups the engine, tables, protocol registry, and store used by turntable tests
type turntableTestEnv struct {
	env   *itemDetailTestEnv
	e     *Engine
	store store.Store
	pid   uint32
}

// newTurntableTestEnv 载入真实客户端数据并建立临时玩家档案
//
// newTurntableTestEnv loads real client data and creates a temporary player profile
func newTurntableTestEnv(t *testing.T) *turntableTestEnv {
	t.Helper()
	env := newItemDetailTestEnv(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pid := uint32(26001)
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	e := NewTestEngine(t, testConfig(t), env.reg, nil, st)
	e.SetTables(env.tables)
	return &turntableTestEnv{env: env, e: e, store: st, pid: pid}
}

// turntableItemCount 读取测试玩家背包中的道具数量
//
// turntableItemCount reads an item count from the test player's inventory
func turntableItemCount(t *testing.T, st store.Store, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := st.GetArchiveKV(context.Background(), pid, "inventory", "items_json")
	if err != nil || raw == "" {
		return 0
	}
	var counts map[string]int64
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	return counts[strconv.FormatUint(uint64(itemID), 10)]
}

// turntableUint32 将协议 JSON 中的数字转换为 uint32
//
// turntableUint32 converts numeric protocol JSON values to uint32
func turntableUint32(value any) uint32 {
	switch typed := value.(type) {
	case float64:
		return uint32(typed)
	case uint32:
		return typed
	case int:
		return uint32(typed)
	case int64:
		return uint32(typed)
	}
	return 0
}

// TestActivityTurntableConfigAndCost 验证皮肤扭蛋活动映射与首抽折扣
//
// TestActivityTurntableConfigAndCost verifies the skin gacha activity join and first-draw discount
func TestActivityTurntableConfigAndCost(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	config, pool, ok := env.e.activityTurntableConfig(260815018, time.Now())
	if !ok {
		t.Fatal("activity 260815018 did not resolve to a turntable config")
	}
	if config.ID != 7008 || config.CostItemID != 126 || config.FirstOneNeedItemNum != 6 || config.OneNeedItemNum != 1 {
		t.Fatalf("unexpected turntable config: %+v", config)
	}
	fashionCount := 0
	for _, item := range pool {
		if env.tables.ItemTagForID(item.ItemID) == "EBagItemTag_Fashion" {
			fashionCount++
		}
	}
	if fashionCount != 5 {
		t.Fatalf("fashion entries = %d, want 5", fashionCount)
	}
	if got := activityTurntableDrawCost(config, 0, 1); got != 6 {
		t.Fatalf("first draw cost = %d, want 6", got)
	}
	if got := activityTurntableDrawCost(config, 0, 10); got != 15 {
		t.Fatalf("first ten-pull cost = %d, want 15", got)
	}
	if got := activityTurntableDrawCost(config, 1, 10); got != 10 {
		t.Fatalf("regular ten-pull cost = %d, want 10", got)
	}
}

// TestActivityTurntableWeightedSelectionAndRemaining 验证权重边界与剩余次数映射
//
// TestActivityTurntableWeightedSelectionAndRemaining verifies weight boundaries and remaining-count payloads
func TestActivityTurntableWeightedSelectionAndRemaining(t *testing.T) {
	t.Parallel()
	env := newItemDetailTestEnv(t)
	pool, ok := env.tables.ActivityTurntablePool(70081)
	if !ok {
		t.Fatal("turntable pool 70081 missing")
	}
	remaining := activityTurntableRemaining(pool, map[string]any{})
	total := activityTurntableWeightTotal(pool, remaining)
	first, ok := pickActivityTurntableItem(pool, remaining, 0)
	if !ok || first.Index != 1 {
		t.Fatalf("roll 0 selected index %d, want 1", first.Index)
	}
	last, ok := pickActivityTurntableItem(pool, remaining, total-1)
	if !ok || last.Index != 13 {
		t.Fatalf("last roll selected index %d, want 13", last.Index)
	}
	remaining["1"] = 0
	next, ok := pickActivityTurntableItem(pool, remaining, 0)
	if !ok || next.Index != 2 {
		t.Fatalf("depleted index 1 was selectable, got index %d", next.Index)
	}
	payload := activityTurntableItemsPayload(pool, remaining)
	firstItem := payload["1"].(map[string]any)
	if got, _ := firstItem["remainCount"].(int32); got != 0 {
		t.Fatalf("index 1 remainCount = %d, want 0", got)
	}
}

// TestActivityTurntableDrawGrantsOutfitAndPersists 验证真实扣费、时装 outfit 分支与 2634 剩余次数回显
//
// TestActivityTurntableDrawGrantsOutfitAndPersists verifies configured charging, the outfit branch, and 2634 remaining counts
func TestActivityTurntableDrawGrantsOutfitAndPersists(t *testing.T) {
	t.Parallel()
	testEnv := newTurntableTestEnv(t)
	const fashionItemID uint32 = 4200031
	testEnv.e.tables.ActivityTurntablePools[70081] = []gamedata.ActivityTurntablePoolItemDef{{
		Index: 1, ItemID: fashionItemID, ItemNum: 1, LimitNum: 1, Weight: 30, IsSpecial: true,
	}}
	if _, _, err := testEnv.e.GrantItem(testEnv.pid, 126, 6); err != nil {
		t.Fatalf("seed turntable currency: %v", err)
	}

	indexes, rewards, status := testEnv.e.drawActivityTurntable(testEnv.pid, 260815018, 1, time.Now())
	if status != extRouteOK {
		t.Fatalf("draw status = %s, want OK", status)
	}
	if len(indexes) != 1 || indexes[0] != 1 || len(rewards) != 1 {
		t.Fatalf("unexpected draw result indexes=%v rewards=%v", indexes, rewards)
	}
	assertItemDetailStrict(t, testEnv.env, rewards[0])
	mainItem := itemDetailMainItem(t, rewards[0], fashionItemID, "EBagItemTag_Fashion")
	outfit := itemDetailBranchField(t, mainItem, "outfit")
	if got, _ := outfit["outfitId"].(uint32); got != fashionItemID {
		t.Fatalf("outfitId = %d, want %d", got, fashionItemID)
	}
	if got := turntableItemCount(t, testEnv.store, testEnv.pid, fashionItemID); got != 1 {
		t.Fatalf("fashion inventory = %d, want 1", got)
	}
	if got := turntableItemCount(t, testEnv.store, testEnv.pid, 126); got != 0 {
		t.Fatalf("currency inventory = %d, want 0", got)
	}

	raw, err := testEnv.store.GetArchiveKV(context.Background(), testEnv.pid, extRouteNamespace, activityTurntableStateKey(260815018))
	if err != nil {
		t.Fatalf("read turntable state: %v", err)
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatalf("decode turntable state: %v", err)
	}
	if got := activityTurntableTotalDraws(state); got != 1 {
		t.Fatalf("draw_count = %d, want 1", got)
	}
	remaining := activityTurntableRemaining(testEnv.e.tables.ActivityTurntablePools[70081], state)
	if got := remaining["1"]; got != 0 {
		t.Fatalf("persisted remaining index 1 = %d, want 0", got)
	}

	var turntableNotice map[string]any
	for _, notice := range testEnv.e.buildActivityInitNotices(testEnv.pid, time.Now()) {
		if notice.msgID == activityTurntableDataNoticeID {
			turntableNotice = notice.payload
			break
		}
	}
	if turntableNotice == nil {
		t.Fatal("2634 notice missing")
	}
	activities, _ := turntableNotice["activities"].([]map[string]any)
	found := false
	for _, rawActivity := range activities {
		activity := rawActivity
		if turntableUint32(activity["activityId"]) != 260815018 {
			continue
		}
		items, _ := activity["items"].(map[string]any)
		firstItem, _ := items["1"].(map[string]any)
		if got := turntableUint32(firstItem["remainCount"]); got != 0 {
			t.Fatalf("2634 remainCount = %d, want 0", got)
		}
		if activity["singleDiscount"] == true {
			t.Fatal("2634 singleDiscount stayed true after the first draw")
		}
		found = true
		break
	}
	if !found {
		t.Fatal("2634 notice missing activity 260815018")
	}
}

// TestActivityTurntableRejectsUnknownActivity 验证未知活动不会扣费或发货
//
// TestActivityTurntableRejectsUnknownActivity verifies an unknown activity cannot charge or grant items
func TestActivityTurntableRejectsUnknownActivity(t *testing.T) {
	t.Parallel()
	testEnv := newTurntableTestEnv(t)
	indexes, rewards, status := testEnv.e.drawActivityTurntable(testEnv.pid, 11, 1, time.Now())
	if status != extRouteClosed || len(indexes) != 0 || len(rewards) != 0 {
		t.Fatalf("unknown activity result indexes=%v rewards=%v status=%s", indexes, rewards, status)
	}
}
