// 本文件对深渊与 BossRush 任务领奖执行协议级回归测试，覆盖 2113/2114 与 2717/2718 的配置奖励展开与缺失回退
// 测试全部使用内置静态表、net.Pipe 内存连接与 example 通用占位数据，不依赖真实账号或本机绝对路径
//
// This file runs protocol-level regression tests for Abyss and BossRush quest rewards, covering 2113/2114 and 2717/2718 config reward expansion and missing-config fallback
// Tests use bundled static tables, in-memory net.Pipe connections, and generic example fixtures without real accounts or machine-specific paths
package game

import (
	"testing"
	"time"

	"openfield/internal/gamedata"
)

// questRewardItemID 从回包奖励条目读取道具编号，兼容 baseItem 与 mainItem 两种编码
//
// questRewardItemID reads the item ID from a reward entry, tolerating both baseItem and mainItem encodings
func questRewardItemID(t *testing.T, entry map[string]any) uint32 {
	t.Helper()
	main, _ := entry["mainItem"].(map[string]any)
	if base, ok := main["baseItem"].(map[string]any); ok {
		if id, ok := base["itemId"].(float64); ok {
			return uint32(id)
		}
	}
	if id, ok := main["itemId"].(float64); ok {
		return uint32(id)
	}
	t.Fatalf("reward entry missing item id: %v", entry)
	return 0
}

// assertConfigRewards 核对回包奖励与配置展开结果逐项一致
//
// assertConfigRewards checks that response rewards match the configured expansion item by item
func assertConfigRewards(t *testing.T, rewards []any, want []gamedata.RewardItem) {
	t.Helper()
	if len(rewards) != len(want) {
		t.Fatalf("reward count = %d, want %d: %v", len(rewards), len(want), rewards)
	}
	for i, rw := range want {
		entry, ok := rewards[i].(map[string]any)
		if !ok {
			t.Fatalf("reward %d is not an object: %v", i, rewards[i])
		}
		if got := questRewardItemID(t, entry); got != rw.ItemID {
			t.Fatalf("reward %d item = %d, want %d: %v", i, got, rw.ItemID, entry)
		}
	}
}

// assertLegacyReward 核对回包只有旧的固定 102×100 奖励
//
// assertLegacyReward checks that the response carries only the legacy fixed 102x100 reward
func assertLegacyReward(t *testing.T, body map[string]any) {
	t.Helper()
	rewards, ok := body["rewards"].([]any)
	if !ok || len(rewards) != 1 {
		t.Fatalf("fallback rewards must hold one item: %v", body)
	}
	entry, ok := rewards[0].(map[string]any)
	if !ok {
		t.Fatalf("fallback reward is not an object: %v", rewards[0])
	}
	if got := questRewardItemID(t, entry); got != 102 {
		t.Fatalf("fallback item = %d, want 102: %v", got, entry)
	}
	main, _ := entry["mainItem"].(map[string]any)
	base, _ := main["baseItem"].(map[string]any)
	if got, _ := base["num"].(string); got != "100" {
		t.Fatalf("fallback count = %q, want 100: %v", got, entry)
	}
}

// abyssQuestConfigFixture 从内置表解析当前深渊赛季的一条已配置成就及其奖励池
//
// abyssQuestConfigFixture resolves one configured achieve and its reward pool for the active Abyss season from bundled tables
func abyssQuestConfigFixture(t *testing.T, h *worldTestHarness) (seasonID, conditionID uint32, want []gamedata.RewardItem) {
	t.Helper()
	seasonID = h.engine.currentAbyssSeasonID(time.Now())
	seasonRows, err := h.engine.tables.LoadSheet("Abyss", "AbyssSeason")
	if err != nil {
		t.Fatalf("load AbyssSeason: %v", err)
	}
	seasonRow := seasonRows[int32(seasonID)]
	if seasonRow == nil {
		t.Fatalf("missing active season row %d", seasonID)
	}
	groupID := abyssTableInt32(seasonRow, "SeasonAchieve")
	groupRows, err := h.engine.tables.LoadSheet("Abyss", "SeasonAchieve")
	if err != nil {
		t.Fatalf("load Abyss.SeasonAchieve: %v", err)
	}
	// 当前赛季随运行日期变化，固定条件 ID 只对个别赛季成立，因此从分组子表中取第一条带奖励池的成就
	//
	// The active season moves with the run date and a fixed condition ID only holds for particular seasons, so pick the first achieve with a reward pool from the group rows
	var poolID uint32
	for _, sub := range abyssTableRowsOfMessage(groupRows[groupID], "SeasonAchieveGroupInfo") {
		if rid := uint32(abyssTableInt32(sub, "RewardID")); rid != 0 {
			conditionID = uint32(abyssTableInt32(sub, "AchieveID"))
			poolID = rid
			break
		}
	}
	if poolID == 0 {
		t.Fatalf("season %d group %d has no achieve with a reward pool", seasonID, groupID)
	}
	want = h.engine.tables.PoolRewards(poolID)
	if len(want) == 0 {
		t.Fatalf("reward pool %d is empty", poolID)
	}
	return seasonID, conditionID, want
}

// TestAbyssQuestRewardUsesConfiguredPool 验证 2114 按 SeasonAchieveGroupInfo.RewardID 发放配置奖励而非固定 102×100
//
// TestAbyssQuestRewardUsesConfiguredPool verifies 2114 grants rewards from SeasonAchieveGroupInfo.RewardID instead of fixed 102x100
func TestAbyssQuestRewardUsesConfiguredPool(t *testing.T) {
	t.Parallel()
	h := newB2TestHarnessWithTables(t)
	const pid uint32 = 10021
	h.engine.loadOrCreateProfile(pid, "example")
	peer := newWorldTestPeer(t, h, 21, pid, 9999, 1)
	seasonID, conditionID, want := abyssQuestConfigFixture(t, h)
	before := h.engine.loadInventory(pid)

	request := requestPacket(t, h, 2113, 1, map[string]any{
		"seasonId":    seasonID,
		"conditionId": conditionID,
	})
	h.engine.handleAbyssQuestReward(peer.sess, request)
	rsp := readFrameWant(t, h, peer, 2114)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected status: %v", rsp)
	}
	rewards, ok := rsp["rewards"].([]any)
	if !ok {
		t.Fatalf("2114 rewards missing: %v", rsp)
	}
	assertConfigRewards(t, rewards, want)
	after := h.engine.loadInventory(pid)
	for _, rw := range want {
		if got := after[rw.ItemID] - before[rw.ItemID]; got != int64(rw.Count) {
			t.Fatalf("item %d granted %d, want %d", rw.ItemID, got, rw.Count)
		}
	}

	// 重复领取不再次发奖，回包 rewards 为空
	//
	// A repeated claim grants nothing and returns an empty reward list
	h.engine.handleAbyssQuestReward(peer.sess, requestPacket(t, h, 2113, 2, map[string]any{
		"seasonId":    seasonID,
		"conditionId": conditionID,
	}))
	again := readFrameWant(t, h, peer, 2114)
	if rewards, ok := again["rewards"].([]any); ok && len(rewards) != 0 {
		t.Fatalf("repeated claim must not grant rewards: %v", again)
	}
	if got := h.engine.loadInventory(pid); got[102] != before[102] {
		t.Fatalf("repeated claim changed inventory: %v", got)
	}
}

// TestBossRushQuestRewardUsesConfiguredPool 验证 2718 按 BossRushAchieveGroupInfo.RewardID 发放配置奖励而非固定 102×100
//
// TestBossRushQuestRewardUsesConfiguredPool verifies 2718 grants rewards from BossRushAchieveGroupInfo.RewardID instead of fixed 102x100
func TestBossRushQuestRewardUsesConfiguredPool(t *testing.T) {
	t.Parallel()
	h := newB2TestHarnessWithTables(t)
	const pid uint32 = 10022
	const seasonID, achieveID uint32 = 1001, 18100101
	h.engine.loadOrCreateProfile(pid, "example")
	peer := newWorldTestPeer(t, h, 22, pid, 9999, 1)

	rows, err := h.engine.tables.LoadSheet("BossRush", "BossRushAchieve")
	if err != nil {
		t.Fatalf("load BossRushAchieve: %v", err)
	}
	poolID := achieveGroupRewardPoolID(rows[int32(seasonID)], "BossRushAchieveGroupInfo", achieveID)
	if poolID == 0 {
		t.Fatalf("season %d has no reward for achieve %d", seasonID, achieveID)
	}
	want := h.engine.tables.PoolRewards(poolID)
	if len(want) == 0 {
		t.Fatalf("reward pool %d is empty", poolID)
	}
	before := h.engine.loadInventory(pid)

	request := requestPacket(t, h, 2717, 1, map[string]any{
		"season_id":  seasonID,
		"achieve_id": achieveID,
	})
	h.engine.handleBossRushQuestReward(peer.sess, request)
	rsp := readFrameWant(t, h, peer, 2718)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected status: %v", rsp)
	}
	rewards, ok := rsp["rewards"].([]any)
	if !ok {
		t.Fatalf("2718 rewards missing: %v", rsp)
	}
	assertConfigRewards(t, rewards, want)
	after := h.engine.loadInventory(pid)
	for _, rw := range want {
		if got := after[rw.ItemID] - before[rw.ItemID]; got != int64(rw.Count) {
			t.Fatalf("item %d granted %d, want %d", rw.ItemID, got, rw.Count)
		}
	}

	h.engine.handleBossRushQuestReward(peer.sess, requestPacket(t, h, 2717, 2, map[string]any{
		"season_id":  seasonID,
		"achieve_id": achieveID,
	}))
	again := readFrameWant(t, h, peer, 2718)
	if rewards, ok := again["rewards"].([]any); ok && len(rewards) != 0 {
		t.Fatalf("repeated claim must not grant rewards: %v", again)
	}
}

// TestQuestRewardFallbackWhenConfigMissing 验证表或行缺失时仍回退旧固定 102×100 奖励
//
// TestQuestRewardFallbackWhenConfigMissing verifies the legacy fixed 102x100 reward is kept when the table or row is missing
func TestQuestRewardFallbackWhenConfigMissing(t *testing.T) {
	t.Parallel()
	t.Run("abyss without tables", func(t *testing.T) {
		h := newWorldTestHarness(t)
		const pid uint32 = 10023
		h.engine.loadOrCreateProfile(pid, "example")
		peer := newWorldTestPeer(t, h, 23, pid, 9999, 1)
		h.engine.handleAbyssQuestReward(peer.sess, requestPacket(t, h, 2113, 1, map[string]any{
			"seasonId": uint32(19), "conditionId": uint32(17100101),
		}))
		assertLegacyReward(t, readFrameWant(t, h, peer, 2114))
		if got := h.engine.loadInventory(pid)[102]; got != 100 {
			t.Fatalf("fallback must grant 100 of item 102, got %d", got)
		}
	})

	t.Run("boss rush without tables", func(t *testing.T) {
		h := newWorldTestHarness(t)
		const pid uint32 = 10024
		h.engine.loadOrCreateProfile(pid, "example")
		peer := newWorldTestPeer(t, h, 24, pid, 9999, 1)
		h.engine.handleBossRushQuestReward(peer.sess, requestPacket(t, h, 2717, 1, map[string]any{
			"season_id": uint32(1001), "achieve_id": uint32(18100101),
		}))
		assertLegacyReward(t, readFrameWant(t, h, peer, 2718))
		if got := h.engine.loadInventory(pid)[102]; got != 100 {
			t.Fatalf("fallback must grant 100 of item 102, got %d", got)
		}
	})

	t.Run("abyss unknown condition", func(t *testing.T) {
		h := newB2TestHarnessWithTables(t)
		const pid uint32 = 10025
		h.engine.loadOrCreateProfile(pid, "example")
		peer := newWorldTestPeer(t, h, 25, pid, 9999, 1)
		h.engine.handleAbyssQuestReward(peer.sess, requestPacket(t, h, 2113, 1, map[string]any{
			"seasonId": uint32(19), "conditionId": uint32(99999999),
		}))
		assertLegacyReward(t, readFrameWant(t, h, peer, 2114))
	})

	t.Run("boss rush unknown season", func(t *testing.T) {
		h := newB2TestHarnessWithTables(t)
		const pid uint32 = 10026
		h.engine.loadOrCreateProfile(pid, "example")
		peer := newWorldTestPeer(t, h, 26, pid, 9999, 1)
		h.engine.handleBossRushQuestReward(peer.sess, requestPacket(t, h, 2717, 1, map[string]any{
			"season_id": uint32(99999999), "achieve_id": uint32(18100101),
		}))
		assertLegacyReward(t, readFrameWant(t, h, peer, 2718))
	})
}
