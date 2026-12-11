// 本文件验证成就进度的登录存量回填与家具摆放事件推送，覆盖 1720 AchieveNotice 的载荷与持久化结果
// 测试数据仅使用 example 占位值，成就编号与目标次数全部从内置 Achieve 表按条件类型查找，不在用例里硬编码
//
// This file verifies login backfill and furniture placement events of achievement progress, covering the 1720 AchieveNotice payload and persisted result
// Fixtures use generic example placeholders only, while achievement IDs and targets are looked up by condition type from the bundled Achieve table instead of being hardcoded
package game

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"openfield/internal/gamedata"
	"openfield/internal/store"
)

// achievementNoticeCounts 把 1720 AchieveNotice 的成就列表转成编号到进度的映射，重复编号以最后一次为准
//
// achievementNoticeCounts converts the achievement list of one 1720 AchieveNotice into an ID-to-count map, with a repeated ID keeping its last value
func achievementNoticeCounts(t *testing.T, notice map[string]any) map[uint32]uint64 {
	t.Helper()
	list, ok := notice["achieves"].([]any)
	if !ok {
		t.Fatalf("1720 achieves field missing or not a list: %+v", notice)
	}
	out := make(map[uint32]uint64, len(list))
	for _, entry := range list {
		m, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("1720 achievement entry is not an object: %+v", entry)
		}
		id := readUint32Field(m, "achieveId")
		if id == 0 {
			t.Fatalf("1720 achievement entry has no achieveId: %+v", m)
		}
		out[id] = readUint64Field(m, "count")
	}
	return out
}

// TestLoginBackfillPushesPlayerLevelAchievements 验证 50 级玩家登录后 1720 回填全部队长等级成就
// 每个 PlayerLv 条件的进度都应为 min(50, CountParam)，其中 10 级档位即「探索新人」达到 10/10 并写入存档
//
// TestLoginBackfillPushesPlayerLevelAchievements verifies that a level-50 player receives every captain-level achievement in the login 1720 backfill
// Each PlayerLv condition must reach min(50, CountParam), and the level-10 tier, namely the newcomer explorer achievement, must reach 10/10 and be persisted
func TestLoginBackfillPushesPlayerLevelAchievements(t *testing.T) {
	t.Parallel()
	const (
		pid         = uint32(105001)
		playerLevel = uint32(50)
	)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)
	// 关闭纪念模式，让存档里的 50 级不被登录流程抬到满级
	//
	// Memorial mode is turned off so the persisted level 50 is not raised to the cap during login
	env.engine.cfg.Server.MemorialMode = false
	if err := env.engine.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: playerLevel,
		SceneID: DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save level-%d example player: %v", playerLevel, err)
	}
	// 家园里同时放一件本人摆放与一件访客摆放的家具，回填只能把本人那件算作进度下界
	//
	// One owner-placed and one visitor-placed furniture are seeded, so only the owner-placed instance may lower-bound the progress
	const visitorPID = uint32(105099)
	gardenRaw, err := json.Marshal(GardenState{
		Furniture: []GardenFurnitureItem{
			{FurnitureID: 1001, FurnitureItemID: 2001, PlacerPID: pid},
			{FurnitureID: 1002, FurnitureItemID: 2001, PlacerPID: visitorPID},
		},
	})
	if err != nil {
		t.Fatalf("marshal example garden: %v", err)
	}
	if err := env.engine.store.SetArchiveKV(context.Background(), pid, gardenNamespace, gardenStoreKey, string(gardenRaw)); err != nil {
		t.Fatalf("seed example garden: %v", err)
	}

	env.engine.handlePlayerMainData(env.sess, env.progPacket(t, 1005, map[string]any{}))
	counts := achievementNoticeCounts(t, env.progReadUntil(t, 1720))

	checked := 0
	for id, cond := range tables.Achieves {
		if cond.CondType != achieveCondPlayerLv {
			continue
		}
		want := cond.CountParam
		if want > playerLevel {
			want = playerLevel
		}
		got, ok := counts[id]
		if !ok {
			t.Fatalf("1720 missing player-level achievement %d with expected progress %d/%d", id, want, cond.CountParam)
		}
		if got != uint64(want) {
			t.Fatalf("player-level achievement %d progress = %d want %d/%d", id, got, want, cond.CountParam)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("bundled Achieve table has no PlayerLv condition to verify")
	}

	// 10 级档位对应「探索新人」，50 级玩家必须拿到满进度 10/10
	//
	// The level-10 tier is the newcomer explorer achievement, and a level-50 player must reach the full 10/10
	tier10 := uint32(0)
	for id, cond := range tables.Achieves {
		if cond.CondType == achieveCondPlayerLv && cond.CountParam == 10 {
			tier10 = id
			break
		}
	}
	if tier10 == 0 {
		t.Fatal("bundled Achieve table has no level-10 PlayerLv achievement")
	}
	if got := counts[tier10]; got != 10 {
		t.Fatalf("level-10 player achievement %d progress = %d want 10", tier10, got)
	}
	if got := env.engine.loadProgression(pid).QuestProgress[tier10]; got != 10 {
		t.Fatalf("persisted level-10 player achievement %d progress = %d want 10", tier10, got)
	}

	// 目标 5 次的家具成就只能拿到 1（本人那件），访客摆放的家具不得计入
	//
	// The five-placement furniture achievement may only reach 1 from the owner-placed item, and visitor furniture must not count
	tier5 := uint32(0)
	for id, cond := range tables.Achieves {
		if cond.CondType == achieveCondPlacingFurniture0 && cond.CountParam == 5 {
			tier5 = id
			break
		}
	}
	if tier5 == 0 {
		t.Fatal("bundled Achieve table has no five-placement PlacingFurniture0 achievement")
	}
	if got := counts[tier5]; got != 1 {
		t.Fatalf("furniture achievement %d progress = %d want 1 with visitor furniture excluded", tier5, got)
	}

	// 背包为空时 ItemNum 条件的计算值为 0，按「仅推非 0 进度项」的约定不应出现在回填包里
	//
	// With an empty pack every ItemNum condition derives 0, so the nonzero-only rule keeps them out of the backfill packet
	for id, cond := range tables.Achieves {
		if cond.CondType != achieveCondItemNum {
			continue
		}
		if _, pushed := counts[id]; pushed {
			t.Fatalf("zero-progress item achievement %d should not be pushed", id)
		}
	}
}

// TestPlacingFurnitureAdvancesAchievement 验证每次成功新增摆放都推进 129 条件并推送 1720
// 以目标 5 次的家具成就为断言对象，第五次摆放后进度达到 5/5，同时家园已摆放数量与存档进度保持一致
//
// TestPlacingFurnitureAdvancesAchievement verifies that every successful new placement advances type-129 conditions and pushes 1720
// It targets the five-placement furniture achievement, whose progress reaches 5/5 after the fifth placement while the garden count and persisted progress stay consistent
func TestPlacingFurnitureAdvancesAchievement(t *testing.T) {
	t.Parallel()
	const pid = uint32(105002)
	const placements = 5
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)
	env.sess.SetLocation(DefaultHubSceneID, 1)

	// 选编号最小的 5 次档位，作为「广场的建设者」一类的断言目标
	//
	// The lowest ID among the five-placement tiers serves as the target, matching the plaza builder style achievement
	targetID := uint32(0)
	for id, cond := range tables.Achieves {
		if cond.CondType != achieveCondPlacingFurniture0 || cond.CountParam != placements {
			continue
		}
		if targetID == 0 || id < targetID {
			targetID = id
		}
	}
	if targetID == 0 {
		t.Fatalf("bundled Achieve table has no PlacingFurniture0 achievement with target %d", placements)
	}

	for i := 1; i <= placements; i++ {
		env.engine.handlePlaceFurniture(env.sess, env.progPacket(t, 1681, map[string]any{
			"furnitureItemId": uint32(2001),
		}))
		if rsp := env.progReadUntil(t, 1682); progStatus(t, rsp) != "StatusCode_OK" {
			t.Fatalf("placement %d status = %q want OK: %+v", i, progStatus(t, rsp), rsp)
		}
		counts := achievementNoticeCounts(t, env.progReadUntil(t, 1720))
		got, ok := counts[targetID]
		if !ok {
			t.Fatalf("1720 missing furniture achievement %d after placement %d", targetID, i)
		}
		if got != uint64(i) {
			t.Fatalf("furniture achievement %d progress = %d want %d after placement %d", targetID, got, i, i)
		}
	}

	if got := env.engine.loadProgression(pid).QuestProgress[targetID]; got != placements {
		t.Fatalf("persisted furniture achievement %d progress = %d want %d", targetID, got, placements)
	}
	if got := len(env.engine.loadGarden(pid).Furniture); got != placements {
		t.Fatalf("placed furniture count = %d want %d", got, placements)
	}
}

// TestAchievementGroupPanelReturnsPersistedProgress 验证打开成就分组时 1762 回包携带该分组全部成就的持久化进度，而不是空列表导致面板显示 0%
// 50 级玩家登录回填后，分组 60010000 中的 Rookie Adventurer 必须返回 10/10
//
// TestAchievementGroupPanelReturnsPersistedProgress verifies that opening an achievement group returns every achievement in that group with persisted progress in 1762 instead of an empty list that leaves the panel at 0%
// After login backfill for a level-50 player, the Rookie Adventurer entry in group 60010000 must report 10/10
func TestAchievementGroupPanelReturnsPersistedProgress(t *testing.T) {
	t.Parallel()
	const (
		pid         = uint32(105101)
		playerLevel = uint32(50)
		groupID     = uint32(60010000)
	)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)
	env.engine.cfg.Server.MemorialMode = false
	if err := env.engine.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: playerLevel,
		SceneID: DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save level-%d example player: %v", playerLevel, err)
	}

	env.engine.handlePlayerMainData(env.sess, env.progPacket(t, 1005, map[string]any{}))
	_ = env.progReadUntil(t, 1720)

	pkt := env.progPacket(t, 1761, map[string]any{"groupId": groupID})
	env.engine.handleGetAchieveOneGroup(env.sess, pkt)
	rsp := env.progReadUntil(t, 1762)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("group panel status = %q, want OK", progStatus(t, rsp))
	}
	info, ok := rsp["currentGroupAchieveInfo"].(map[string]any)
	if !ok {
		t.Fatalf("currentGroupAchieveInfo missing: %+v", rsp)
	}
	if got := info["groupId"]; got != float64(groupID) {
		t.Fatalf("groupId = %v, want %d", got, groupID)
	}
	items, ok := info["achieveLst"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("achieveLst = %+v, want non-empty", info["achieveLst"])
	}

	rookieID := uint32(0)
	for id, cond := range tables.Achieves {
		if cond.CondType == achieveCondPlayerLv && cond.CountParam == 10 && id/10000 == groupID/10000 {
			rookieID = id
			break
		}
	}
	if rookieID == 0 {
		t.Fatal("bundled Achieve table has no level-10 PlayerLv achievement in target group")
	}
	found := false
	for _, entry := range items {
		m, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("achieve entry is not an object: %+v", entry)
		}
		if readUint32Field(m, "achieveId") != rookieID {
			continue
		}
		found = true
		if got := readUint64Field(m, "count"); got != 10 {
			t.Fatalf("Rookie Adventurer progress = %d, want 10", got)
		}
	}
	if !found {
		t.Fatalf("Rookie Adventurer %d missing from group achieveLst", rookieID)
	}

	// 完成时间列表必须带上同一条成就的 10 位 Unix 秒时间戳
	//
	// The finish-time list must carry the 10-digit Unix second timestamp for the same achievement
	finishItems, ok := info["finishAchieveLst"].([]any)
	if !ok || len(finishItems) == 0 {
		t.Fatalf("finishAchieveLst = %+v, want non-empty", info["finishAchieveLst"])
	}
	foundFinish := false
	for _, entry := range finishItems {
		m, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("finish achievement entry is not an object: %+v", entry)
		}
		if readUint32Field(m, "achieveId") != rookieID {
			continue
		}
		foundFinish = true
		finishTime := readUint64Field(m, "finishTime")
		if finishTime < 1_000_000_000 || finishTime > 9_999_999_999 {
			t.Fatalf("Rookie Adventurer finishTime = %d, want 10-digit Unix seconds", finishTime)
		}
	}
	if !foundFinish {
		t.Fatalf("Rookie Adventurer %d missing from group finishAchieveLst", rookieID)
	}
}

// TestSetAchievementProgressRecordsFinishTime 验证进度首次达标时写入秒级完成时间，重复调用不覆盖
// CountParam 为 0 的条目按 1 次达标，同样记录完成时间
//
// TestSetAchievementProgressRecordsFinishTime verifies that reaching a target records a second-level finish time and later calls do not overwrite it
// Entries with a zero CountParam complete at one and also receive a finish time
func TestSetAchievementProgressRecordsFinishTime(t *testing.T) {
	t.Parallel()
	const pid = uint32(105102)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)
	st := env.engine.loadProgression(pid)

	target := gamedata.AchieveCond{}
	for id, cond := range tables.Achieves {
		if cond.CountParam > 1 {
			target = cond
			target.ID = id
			break
		}
	}
	if target.ID == 0 {
		t.Fatal("bundled Achieve table has no multi-step condition to verify")
	}
	before := time.Now().Unix()
	next, changed := env.engine.setAchievementProgress(&st, target, target.CountParam)
	if !changed || next != target.CountParam {
		t.Fatalf("setAchievementProgress = (%d, %v), want (%d, true)", next, changed, target.CountParam)
	}
	recorded := st.AchieveFinishTimes[target.ID]
	if recorded < before || recorded > time.Now().Unix() {
		t.Fatalf("achievement %d finishTime = %d, want between %d and now", target.ID, recorded, before)
	}

	fixed := recorded - 3600
	st.AchieveFinishTimes[target.ID] = fixed
	if _, changed := env.engine.setAchievementProgress(&st, target, target.CountParam); changed {
		t.Fatalf("repeated target progress reported as changed")
	}
	if got := st.AchieveFinishTimes[target.ID]; got != fixed {
		t.Fatalf("repeated call overwrote finishTime: got %d want %d", got, fixed)
	}

	zeroCond := gamedata.AchieveCond{ID: uint32(990001), CountParam: 0}
	if _, changed := env.engine.setAchievementProgress(&st, zeroCond, 1); !changed {
		t.Fatal("zero CountParam condition did not reach its one-step target")
	}
	if got := st.AchieveFinishTimes[zeroCond.ID]; got < before || got > time.Now().Unix() {
		t.Fatalf("zero CountParam finishTime = %d, want between %d and now", got, before)
	}
}

// TestAchievementGroupFinishTimesFallBackForOldSaves 验证 1762 对已达标但缺时间记录的老存档用当前秒兜底
// 有记录时回包使用存档原值，未达标条目不进入完成时间列表，1762 回包的 achieveLst 保留该分组全部条目
//
// TestAchievementGroupFinishTimesFallBackForOldSaves verifies that 1762 falls back to the current second for old saves that reached a target without a recorded time
// Recorded times are echoed from the archive, unfinished entries stay out of the finish list, and the achieveLst in the 1762 response keeps all entries of that group
func TestAchievementGroupFinishTimesFallBackForOldSaves(t *testing.T) {
	t.Parallel()
	const (
		pid     = uint32(105103)
		groupID = uint32(60010000)
	)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)

	achieveID := uint32(0)
	need := uint32(1)
	for id := range tables.Achieves {
		if id/10000 != groupID/10000 {
			continue
		}
		achieveID = id
		if cond := tables.Achieves[id]; cond.CountParam > 0 {
			need = cond.CountParam
		}
		break
	}
	if achieveID == 0 {
		t.Fatal("bundled Achieve table has no achievement in target group")
	}
	st := env.engine.loadProgression(pid)
	st.QuestProgress[achieveID] = need
	st.AchieveFinishTimes = make(map[uint32]int64)
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed old-save achievement progress: %v", err)
	}

	panel := func() map[string]any {
		env.engine.handleGetAchieveOneGroup(env.sess, env.progPacket(t, 1761, map[string]any{"groupId": groupID}))
		rsp := env.progReadUntil(t, 1762)
		info, ok := rsp["currentGroupAchieveInfo"].(map[string]any)
		if !ok {
			t.Fatalf("currentGroupAchieveInfo missing: %+v", rsp)
		}
		return info
	}
	finishOf := func(info map[string]any, id uint32) (uint64, bool) {
		items, ok := info["finishAchieveLst"].([]any)
		if !ok {
			t.Fatalf("finishAchieveLst missing: %+v", info)
		}
		for _, entry := range items {
			m, ok := entry.(map[string]any)
			if !ok {
				t.Fatalf("finish entry is not an object: %+v", entry)
			}
			if readUint32Field(m, "achieveId") == id {
				return readUint64Field(m, "finishTime"), true
			}
		}
		return 0, false
	}

	before := time.Now().Unix()
	info := panel()
	fallback, ok := finishOf(info, achieveID)
	if !ok || fallback < uint64(before) || fallback > uint64(time.Now().Unix()) {
		t.Fatalf("old-save finishTime = %d, present=%v, want current second", fallback, ok)
	}
	// achieveLst 不能因为新增完成时间列表而丢失分组条目
	//
	// achieveLst must keep the group entries when the finish-time list is populated
	achieveItems, ok := info["achieveLst"].([]any)
	if !ok || len(achieveItems) == 0 {
		t.Fatalf("achieveLst = %+v, want non-empty", info["achieveLst"])
	}

	recorded := int64(1_700_000_000)
	st = env.engine.loadProgression(pid)
	st.AchieveFinishTimes[achieveID] = recorded
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed recorded finish time: %v", err)
	}
	info = panel()
	if got, ok := finishOf(info, achieveID); !ok || got != uint64(recorded) {
		t.Fatalf("recorded finishTime = %d, present=%v, want %d", got, ok, recorded)
	}

	// 未达标条目不应被记入完成时间列表
	//
	// An unfinished entry must not appear in the finish-time list
	for id := range tables.Achieves {
		if id/10000 != groupID/10000 || id == achieveID {
			continue
		}
		if _, ok := finishOf(info, id); ok {
			t.Fatalf("unfinished achievement %d appeared in finishAchieveLst", id)
		}
		break
	}
}

// TestNpcTalkRecordsAchievementFinishTime 验证 1803 对话推进条件时走统一进度入口并记录完成时间
//
// TestNpcTalkRecordsAchievementFinishTime verifies that 1803 condition advancement goes through the shared progress entry and records a finish time
func TestNpcTalkRecordsAchievementFinishTime(t *testing.T) {
	t.Parallel()
	const (
		pid       = uint32(105104)
		questID   = uint32(880001)
		achieveID = uint32(880101)
		talkID    = uint32(880201)
	)
	env := newProgTestEnv(t, pid)
	tables := gamedata.Empty()
	tables.Achieves[achieveID] = gamedata.AchieveCond{
		ID: achieveID, Params: []uint32{talkID}, CountParam: 1,
	}
	tables.QuestConditions[questID] = []uint32{achieveID}
	tables.Quests[questID] = gamedata.QuestMeta{ID: questID, Conditions: []uint32{achieveID}, NewType: 7}
	env.engine.SetTables(tables)

	st := env.engine.loadProgression(pid)
	st.AcceptedQuests[questID] = "QuestStatus_InProgress"
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed in-progress quest: %v", err)
	}

	before := time.Now().Unix()
	env.engine.handleNpcTalk(env.sess, env.progPacket(t, 1803, map[string]any{"id": talkID}))
	_ = env.progReadUntil(t, 1804)
	st = env.engine.loadProgression(pid)
	if got := st.QuestProgress[achieveID]; got != 1 {
		t.Fatalf("npc talk achievement progress = %d, want 1", got)
	}
	if got := st.AchieveFinishTimes[achieveID]; got < before || got > time.Now().Unix() {
		t.Fatalf("npc talk achievement finishTime = %d, want between %d and now", got, before)
	}
}

// TestAchievementGroupAwardUsesGroupPrefix 验证 1755 分组领奖按 Achieve 表的分组前缀校验并按配置发奖
// 6001 分组只有 60010011 一类条件编号而没有 60010000 行，满进度后领取应成功且只发一次
// 分组奖励池 106 配置的是招募券 104 一个，未知分组回 CFG_NOT_FOUND 且不写账本
//
// TestAchievementGroupAwardUsesGroupPrefix verifies that the 1755 group claim validates the group prefix in the Achieve table
// Group 6001 has condition IDs such as 60010011 but no 60010000 row, so a completed group claim succeeds and grants only once
// The group reward pool 106 configures one recruitment ticket 104, while an unknown group returns CFG_NOT_FOUND without writing the ledger
func TestAchievementGroupAwardUsesGroupPrefix(t *testing.T) {
	t.Parallel()
	const (
		pid     = uint32(105105)
		groupID = uint32(60010000)
		itemID  = uint32(104)
		grant   = int64(1)
	)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)
	if env.engine.achievementIDKnown(groupID) {
		t.Fatalf("group ID %d must not be an exact Achieve condition ID", groupID)
	}

	st := env.engine.loadProgression(pid)
	members := 0
	for id, cond := range tables.Achieves {
		if id/10000 != groupID/10000 {
			continue
		}
		need := cond.CountParam
		if need == 0 {
			need = 1
		}
		st.QuestProgress[id] = need
		members++
	}
	if members == 0 {
		t.Fatalf("bundled Achieve table has no member in group %d", groupID)
	}
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed completed achievement group: %v", err)
	}

	claim := func(gid uint32) map[string]any {
		pkt := env.progPacket(t, 1755, map[string]any{"groupId": gid})
		env.engine.handleGetAchieveGroupAward(env.sess, pkt)
		return env.progReadUntil(t, 1756)
	}

	rsp := claim(groupID)
	if progStatus(t, rsp) != progStatusOK {
		t.Fatalf("group claim status = %q, want OK: %+v", progStatus(t, rsp), rsp)
	}
	if got := progRewardItemID(t, rsp); got != itemID {
		t.Fatalf("group reward item = %d, want %d", got, itemID)
	}
	if got := env.engine.loadInventory(pid)[itemID]; got != grant {
		t.Fatalf("group reward balance = %d, want %d", got, grant)
	}
	if !env.engine.loadProgression(pid).RewardedGroups[groupID] {
		t.Fatalf("group ledger missing %d", groupID)
	}

	rsp = claim(groupID)
	if progStatus(t, rsp) != progStatusRepeated {
		t.Fatalf("replayed group claim status = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}
	if got := env.engine.loadInventory(pid)[itemID]; got != grant {
		t.Fatalf("replayed group claim balance = %d, want %d", got, grant)
	}

	rsp = claim(99990000)
	if progStatus(t, rsp) != progStatusNotFound {
		t.Fatalf("unknown group status = %q, want CFG_NOT_FOUND", progStatus(t, rsp))
	}
	if env.engine.loadProgression(pid).RewardedGroups[99990000] {
		t.Fatal("unknown group was written into the ledger")
	}
	if got := env.engine.loadInventory(pid)[itemID]; got != grant {
		t.Fatalf("unknown group claim balance = %d, want %d", got, grant)
	}
}

// achieveRewardItem 读取 1756 或 1760 回包中唯一奖励的道具编号与数量
//
// achieveRewardItem reads the item ID and count of the single reward in a 1756 or 1760 response
func achieveRewardItem(t *testing.T, rsp map[string]any) (uint32, int64) {
	t.Helper()
	items, ok := rsp["rewards"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("rewards = %+v, want one item", rsp["rewards"])
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("reward is not an object: %+v", items[0])
	}
	mainItem, ok := item["mainItem"].(map[string]any)
	if !ok {
		t.Fatalf("mainItem missing: %+v", item)
	}
	baseItem, ok := mainItem["baseItem"].(map[string]any)
	if !ok {
		t.Fatalf("baseItem missing: %+v", mainItem)
	}
	num, ok := baseItem["num"].(string)
	if !ok {
		t.Fatalf("baseItem num = %v, want string", baseItem["num"])
	}
	count, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		t.Fatalf("parse reward num %q: %v", num, err)
	}
	return readUint32Field(mainItem, "itemId"), count
}

// TestAchieveRewardsFollowClientConfig 验证 1755 与 1760 按 AchieveQuest 配置的奖励池发货
// 示例编号 7001xxxx 只作为占位，奖励池取自内置客户端表：106 为招募券 104 一个，103 为星石 102 五个
// 60070001 为星石 60 个，60080172 为星石 100 个
//
// TestAchieveRewardsFollowClientConfig verifies that 1755 and 1760 grant rewards from AchieveQuest configured pools
// Example IDs 7001xxxx are placeholders, while pools come from the bundled client table: 106 is one ticket 104 and 103 is five stones 102
// Pool 60070001 grants 60 stones 102 and pool 60080172 grants 100 stones 102
func TestAchieveRewardsFollowClientConfig(t *testing.T) {
	t.Parallel()
	const (
		pid     = uint32(105106)
		groupID = uint32(70010000)
	)
	env := newProgTestEnv(t, pid)
	tables := freshClientTables(t)
	for _, id := range []uint32{70010011, 70010012, 70010013} {
		tables.Achieves[id] = gamedata.AchieveCond{ID: id, CountParam: 1}
	}
	tables.AchieveQuests[groupID] = gamedata.AchieveQuestDef{ID: 70010000, AchieveGroupID: groupID, RewardID: 106}
	tables.AchieveRewardPools[70010011] = 103
	tables.AchieveRewardPools[70010012] = 60070001
	tables.AchieveRewardPools[70010013] = 60080172
	env.engine.SetTables(tables)
	st := env.engine.loadProgression(pid)
	st.QuestProgress[70010011] = 1
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed example group progress: %v", err)
	}

	env.engine.handleGetAchieveGroupAward(env.sess, env.progPacket(t, 1755, map[string]any{"groupId": groupID}))
	groupRsp := env.progReadUntil(t, 1756)
	if progStatus(t, groupRsp) != progStatusOK {
		t.Fatalf("group claim status = %q, want OK: %+v", progStatus(t, groupRsp), groupRsp)
	}
	if itemID, count := achieveRewardItem(t, groupRsp); itemID != 104 || count != 1 {
		t.Fatalf("group reward = %d x%d, want 104 x1", itemID, count)
	}
	if got := env.engine.loadInventory(pid)[104]; got != 1 {
		t.Fatalf("group reward balance = %d, want 1", got)
	}

	balance := int64(0)
	for _, tc := range []struct {
		achieveID uint32
		poolID    uint32
		count     int64
	}{
		{70010011, 103, 5},
		{70010012, 60070001, 60},
		{70010013, 60080172, 100},
	} {
		env.engine.handleGetOneAchieveAward(env.sess, env.progPacket(t, 1759, map[string]any{"achieveId": tc.achieveID}))
		rsp := env.progReadUntil(t, 1760)
		if progStatus(t, rsp) != progStatusOK {
			t.Fatalf("achieve %d status = %q, want OK: %+v", tc.achieveID, progStatus(t, rsp), rsp)
		}
		if itemID, count := achieveRewardItem(t, rsp); itemID != 102 || count != tc.count {
			t.Fatalf("achieve %d reward = %d x%d, want 102 x%d", tc.achieveID, itemID, count, tc.count)
		}
		balance += tc.count
		if got := int64(env.engine.loadInventory(pid)[102]); got != balance {
			t.Fatalf("achieve %d balance = %d, want %d", tc.achieveID, got, balance)
		}
	}
}

// TestAchieveRewardsFallBackWithoutConfig 验证 AchieveQuest 缺行或奖励池为空时仍按内置兜底发货并写账本
// 示例编号 7001xxxx 只在 Achieve 表登记，不写入 AchieveQuests 与 AchieveRewardPools
//
// TestAchieveRewardsFallBackWithoutConfig verifies that missing AchieveQuest rows or empty pools still grant the built-in fallback and write the ledger
// Example IDs 7001xxxx are registered only in the Achieve table, with no AchieveQuests or AchieveRewardPools entries
func TestAchieveRewardsFallBackWithoutConfig(t *testing.T) {
	t.Parallel()
	const (
		pid     = uint32(105107)
		groupID = uint32(70010000)
		aid     = uint32(70010011)
	)
	env := newProgTestEnv(t, pid)
	tables := freshClientTables(t)
	tables.Achieves[aid] = gamedata.AchieveCond{ID: aid, CountParam: 1}
	env.engine.SetTables(tables)
	st := env.engine.loadProgression(pid)
	st.QuestProgress[aid] = 1
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed example progress: %v", err)
	}

	env.engine.handleGetAchieveGroupAward(env.sess, env.progPacket(t, 1755, map[string]any{"groupId": groupID}))
	groupRsp := env.progReadUntil(t, 1756)
	if progStatus(t, groupRsp) != progStatusOK {
		t.Fatalf("group fallback status = %q, want OK: %+v", progStatus(t, groupRsp), groupRsp)
	}
	if itemID, count := achieveRewardItem(t, groupRsp); itemID != 102 || count != 100 {
		t.Fatalf("group fallback reward = %d x%d, want 102 x100", itemID, count)
	}
	if !env.engine.loadProgression(pid).RewardedGroups[groupID] {
		t.Fatal("group fallback did not write the ledger")
	}

	env.engine.handleGetOneAchieveAward(env.sess, env.progPacket(t, 1759, map[string]any{"achieveId": aid}))
	oneRsp := env.progReadUntil(t, 1760)
	if progStatus(t, oneRsp) != progStatusOK {
		t.Fatalf("achieve fallback status = %q, want OK: %+v", progStatus(t, oneRsp), oneRsp)
	}
	if itemID, count := achieveRewardItem(t, oneRsp); itemID != 102 || count != 20 {
		t.Fatalf("achieve fallback reward = %d x%d, want 102 x20", itemID, count)
	}
	if !env.engine.loadProgression(pid).RewardedAchieves[aid] {
		t.Fatal("achieve fallback did not write the ledger")
	}
}
