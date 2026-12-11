// 本文件对深渊与副本进入闭环执行协议级回归测试，覆盖 2111/2112、2115/2116、2117/2118 与 1331/1335 的响应结构
// 全部使用 net.Pipe 内存连接与 example 通用占位数据，不依赖真实账号、域名或本机绝对路径
//
// This file runs protocol-level regression tests for the abyss and dungeon entry flow, covering 2111/2112, 2115/2116, 2117/2118, and 1331/1335 response layouts
// It uses in-memory net.Pipe connections and generic example fixtures without real accounts, domains, or machine-specific absolute paths
package game

import (
	"strconv"
	"testing"
	"time"
)

// TestCurrentAbyssSeasonID 验证当前日期落在已核实的第 19 赛季区间
//
// TestCurrentAbyssSeasonID verifies the current date falls in the verified season 19 interval
func TestCurrentAbyssSeasonID(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	if got := currentAbyssSeasonID(now); got != 19 {
		t.Fatalf("expected season 19 for 2026-11-29, got %d", got)
	}
	if got := currentAbyssSeasonID(time.Date(2025, 12, 1, 12, 0, 0, 0, time.Local)); got == 19 {
		t.Fatalf("expired season must not resolve to 19")
	}
}

// assertDungeonRspShape 校验副本响应携带完整 team 与 dungeon_data
//
// assertDungeonRspShape checks that a dungeon response carries a full team and dungeon data
func assertDungeonRspShape(t *testing.T, body map[string]any, wantDungeonID uint32) {
	t.Helper()
	team, ok := body["team"].(map[string]any)
	if !ok {
		t.Fatalf("missing team in dungeon response: %v", body)
	}
	char1, ok := team["char1"].(map[string]any)
	if !ok || char1["char_id"] == nil {
		t.Fatalf("missing team.char1 in dungeon response: %v", team)
	}
	data, ok := body["dungeon_data"].(map[string]any)
	if !ok {
		t.Fatalf("missing dungeon_data in dungeon response: %v", body)
	}
	if id, _ := data["dungeonId"].(float64); uint32(id) != wantDungeonID {
		t.Fatalf("unexpected dungeonId: %v", data)
	}
	if data["char1"] == nil || data["enterTimes"] == nil || data["lastEnterTime"] == nil {
		t.Fatalf("dungeon_data missing verified fields: %v", data)
	}
	if boxes, ok := body["treasureBoxes"].([]any); ok && len(boxes) != 0 {
		t.Fatalf("unexpected treasureBoxes: %v", body["treasureBoxes"])
	}
	if limits, ok := body["gatherLimits"].([]any); !ok || len(limits) == 0 {
		t.Fatalf("gatherLimits must be present: %v", body["gatherLimits"])
	}
}

// TestDungeonEnterAndRepeatEnterResponse 验证 1336/1332 的响应字段完整且可协议往返
//
// TestDungeonEnterAndRepeatEnterResponse verifies 1336/1332 responses carry complete fields and survive protocol round trips
func TestDungeonEnterAndRepeatEnterResponse(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	const dungeonID uint32 = 99030001

	enter := requestPacket(t, h, 1335, 1, map[string]any{
		"char1":      uint32(101001),
		"char2":      uint32(302002),
		"char3":      uint32(302003),
		"dungeon_id": dungeonID,
		"Pos":        map[string]any{"x": -3140, "y": 151, "z": -904},
		"Rot":        map[string]any{"y": 11068},
	})
	h.engine.handleDungeonEnter(peer.sess, enter)
	assertDungeonRspShape(t, readFrameWant(t, h, peer, 1336), dungeonID)

	repeat := requestPacket(t, h, 1331, 2, map[string]any{
		"char1":      uint32(101001),
		"char2":      uint32(302002),
		"char3":      uint32(302003),
		"dungeon_id": dungeonID,
	})
	h.engine.handleDungeonRepeatEnter(peer.sess, repeat)
	assertDungeonRspShape(t, readFrameWant(t, h, peer, 1332), dungeonID)
}

// TestDungeonExitPushesSceneDataToOriginalChannel 验证退出副本后回原频道推 1016
//
// TestDungeonExitPushesSceneDataToOriginalChannel verifies dungeon exit pushes 1016 on the original channel
func TestDungeonExitPushesSceneDataToOriginalChannel(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const returnChannel uint32 = 2333
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, returnChannel)

	enter := requestPacket(t, h, 1335, 1, map[string]any{
		"char1":      uint32(101001),
		"dungeon_id": uint32(99030001),
	})
	h.engine.handleDungeonEnter(peer.sess, enter)
	readFrameWant(t, h, peer, 1336)

	exit := requestPacket(t, h, 1337, 2, map[string]any{"isForceExit": true})
	h.engine.handleDungeonExit(peer.sess, exit)
	exitRsp := readFrameWant(t, h, peer, 1338)
	if sceneID, _ := exitRsp["scene_id"].(float64); uint32(sceneID) != 9999 {
		t.Fatalf("expected return scene 9999, got %v", exitRsp)
	}

	body := readFrameWant(t, h, peer, 1016)
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 missing data: %v", body)
	}
	if channel, _ := data["channelId"].(float64); uint32(channel) != returnChannel {
		t.Fatalf("expected 1016 channel %d, got %v", returnChannel, data["channelId"])
	}
}

// TestAbyssInfoAndTeamSwitch 验证 2112 的赛季与编队结构、2118 的完整 SceneTeam
//
// TestAbyssInfoAndTeamSwitch verifies 2112 season/team layout and 2118 full SceneTeam
func TestAbyssInfoAndTeamSwitch(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	h.engine.handleAbyssInfo(peer.sess, requestPacket(t, h, 2111, 1, map[string]any{}))
	info := readFrameWant(t, h, peer, 2112)
	if got, _ := info["inProgressSeasonId"].(float64); uint32(got) == 1 {
		t.Fatalf("expired season 1 must not be returned: %v", info)
	}
	abyss, ok := info["abyssInfo"].(map[string]any)
	if !ok || abyss["playerId"] == nil {
		t.Fatalf("missing abyssInfo.playerId: %v", info)
	}
	seasons, ok := abyss["seasonInfo"].(map[string]any)
	if !ok || len(seasons) == 0 {
		t.Fatalf("seasonInfo must not be empty: %v", abyss)
	}
	// 当前赛季随运行日期变化，按引擎对同一时刻的解析结果定位条目，避免固定赛季号过期
	//
	// The active season moves with the run date, so locate the entry by the engine's own resolution for the same instant instead of a fixed season ID
	activeSeasonKey := strconv.FormatUint(uint64(h.engine.currentAbyssSeasonID(time.Now())), 10)
	season, ok := seasons[activeSeasonKey].(map[string]any)
	if !ok {
		t.Fatalf("missing active season info: %v", seasons)
	}

	update := requestPacket(t, h, 2115, 2, map[string]any{
		"abyssTeam": map[string]any{
			"char1": uint32(101001),
			"char2": uint32(302002),
			"char3": uint32(302003),
		},
		"dungeonId": uint32(99030001),
		"teamIndex": uint32(0),
	})
	h.engine.handleAbyssTeamUpdate(peer.sess, update)
	readFrameWant(t, h, peer, 2116)

	h.engine.handleAbyssTeamSwitch(peer.sess, requestPacket(t, h, 2117, 3, map[string]any{}))
	switchRsp := readFrameWant(t, h, peer, 2118)
	team, ok := switchRsp["team"].(map[string]any)
	if !ok || team["char1"] == nil {
		t.Fatalf("missing team in 2118: %v", switchRsp)
	}

	// 再次 2111 应回显已保存的编队
	//
	// A second 2111 should echo the persisted team
	h.engine.handleAbyssInfo(peer.sess, requestPacket(t, h, 2111, 4, map[string]any{}))
	info = readFrameWant(t, h, peer, 2112)
	abyss = info["abyssInfo"].(map[string]any)
	seasons = abyss["seasonInfo"].(map[string]any)
	season, ok = seasons[activeSeasonKey].(map[string]any)
	if !ok {
		t.Fatalf("missing active season info on second 2111: %v", seasons)
	}
	infoMap := season["dungeonInfo"].(map[string]any)
	entry, ok := infoMap["99030001"].(map[string]any)
	if !ok || len(entry["abyssTeams"].([]any)) == 0 {
		t.Fatalf("persisted abyss team not echoed: %v", infoMap)
	}
}

// newB2TestHarnessWithTables 构造加载内置静态表的测试环境
//
// newB2TestHarnessWithTables builds a test harness with the bundled static tables
func newB2TestHarnessWithTables(t *testing.T) *worldTestHarness {
	t.Helper()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	return h
}

// TestBlessTreeUnlockRejectsInsufficientBalance 验证祈愿树余额不足时拒绝解锁且不发奖
// 2587 成本按 BlessingTreeInfo 表扣除，余额不足返回 StatusCode_ITEM_NOT_ENOUGH 且不写入节点
//
// TestBlessTreeUnlockRejectsInsufficientBalance verifies bless tree unlock rejects insufficient balance without rewards
// 2587 deducts the cost configured in BlessingTreeInfo, returning StatusCode_ITEM_NOT_ENOUGH without writing the node when short
func TestBlessTreeUnlockRejectsInsufficientBalance(t *testing.T) {
	t.Parallel()
	h := newB2TestHarnessWithTables(t)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)
	const defID, treeID uint32 = 101, 21

	rt := requestPacket(t, h, 2585, 1, map[string]any{"defId": uint32(101)})
	h.engine.handleBlessTree(peer.sess, rt)
	rsp := readFrameWant(t, h, peer, 2586)
	tress, ok := rsp["tress"].(map[string]any)
	if !ok || len(tress["treeIds"].([]any)) == 0 {
		t.Fatalf("bless tree must seed real configured nodes: %v", rsp)
	}

	unlock := requestPacket(t, h, 2587, 2, map[string]any{"defId": defID, "treeId": treeID})
	h.engine.handleBlessTreeUnlock(peer.sess, unlock)
	unlockRsp := readFrameWant(t, h, peer, 2588)
	if unlockRsp["status"] != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("expected ITEM_NOT_ENOUGH for 2587, got %v", unlockRsp)
	}
	if rewards, ok := unlockRsp["rewards"].([]any); ok && len(rewards) > 0 {
		t.Fatalf("failed unlock must not grant rewards: %v", unlockRsp)
	}
	st := h.engine.loadWorldState(10002)
	for _, id := range st.BlessTreeNodes[defID] {
		if id == treeID {
			t.Fatalf("failed unlock must not persist the node: %v", st.BlessTreeNodes)
		}
	}
}

// TestExploreStartTimeSurvivesProtocolRoundTrip 验证 PlayerExploreInfo 的 startTime 与派遣字段经 descriptor 往返仍存在
// 1822/1824 不得再写不存在的 finishTime，startTime/times/isQuickFinish/collectItemId/collectReward 均按真实字段下发
//
// TestExploreStartTimeSurvivesProtocolRoundTrip verifies PlayerExploreInfo startTime and expedition fields survive descriptor round trips
// 1822/1824 must not write the absent finishTime; startTime/times/isQuickFinish/collectItemId/collectReward use real fields
func TestExploreStartTimeSurvivesProtocolRoundTrip(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 3, 10003, 9999, 1)

	start := requestPacket(t, h, 1821, 1, map[string]any{"exploreId": uint32(7), "isActivity": false})
	h.engine.handleExploreStart(peer.sess, start)
	rsp := readFrameWant(t, h, peer, 1822)
	ex, ok := rsp["explore"].(map[string]any)
	if !ok {
		t.Fatalf("missing explore in 1822: %v", rsp)
	}
	if _, ok := ex["finishTime"]; ok {
		t.Fatalf("finishTime is not a PlayerExploreInfo field: %v", ex)
	}
	if ex["startTime"] == nil || ex["times"] == nil {
		t.Fatalf("1822 explore missing startTime/times: %v", ex)
	}
	startSec := readInt64Field(ex, "startTime")
	if startSec <= 0 {
		t.Fatalf("1822 startTime must be positive: %v", ex)
	}

	quick := requestPacket(t, h, 1823, 2, map[string]any{"exploreId": uint32(7), "isActivity": false})
	h.engine.handleExploreQuickFinish(peer.sess, quick)
	quickRsp := readFrameWant(t, h, peer, 1824)
	quickEx, ok := quickRsp["explore"].(map[string]any)
	if !ok || quickEx["isQuickFinish"] != true {
		t.Fatalf("1824 must report isQuickFinish=true: %v", quickRsp)
	}
	st := h.engine.loadWorldState(10003)
	entry := st.Explores[7]
	entry.CollectReward = true
	entry.CollectItemIDs = []uint32{101}
	st.Explores[7] = entry
	h.engine.saveWorldState(10003, st)

	initRspFrame := requestPacket(t, h, 1819, 3, map[string]any{})
	h.engine.handleExploreInit(peer.sess, initRspFrame)
	initRsp := readFrameWant(t, h, peer, 1820)
	list, ok := initRsp["explore"].([]any)
	if !ok || len(list) == 0 {
		t.Fatalf("1820 must include the active expedition: %v", initRsp)
	}
	if first, ok := list[0].(map[string]any); !ok || first["startTime"] == nil || first["collectReward"] != true || len(first["collectItemId"].([]any)) != 1 {
		t.Fatalf("1820 expedition missing verified fields: %v", list)
	}
}

// TestBossRushResponsesCarryFullDescriptorFields 验证 2702/2704/2706 的响应字段经 descriptor 往返未被丢弃
// 2702 十字段、2704 stage_info 七字段与 2706 battle_info 三字段均按真实 descriptor 名称下发
//
// TestBossRushResponsesCarryFullDescriptorFields verifies 2702/2704/2706 responses survive descriptor round trips
// All ten 2702 fields, seven 2704 stage_info fields and three 2706 battle_info fields use real descriptor names
func TestBossRushResponsesCarryFullDescriptorFields(t *testing.T) {
	t.Parallel()
	h := newB2TestHarnessWithTables(t)
	peer := newWorldTestPeer(t, h, 4, 10004, 9999, 1)
	st := h.engine.loadAbyssState(10004)
	st.BossRushBestScore = 12345
	st.BossRushStage = 1
	st.BossRushCharacters = []uint32{101001}
	h.engine.saveAbyssState(10004, st)

	info := requestPacket(t, h, 2701, 1, map[string]any{"season_id": uint32(1001)})
	h.engine.handleBossRushInfo(peer.sess, info)
	infoRsp := readFrameWant(t, h, peer, 2702)
	bossInfo, ok := infoRsp["info"].(map[string]any)
	if !ok {
		t.Fatalf("missing info in 2702: %v", infoRsp)
	}
	for _, key := range []string{
		"season_id", "best_total_score", "total_rank_ratio",
		"stage_infos", "used_characters",
	} {
		if _, ok := bossInfo[key]; !ok {
			t.Fatalf("2702 info missing %s: %v", key, bossInfo)
		}
	}
	for _, key := range []string{"start_time", "end_time", "show_rank_time", "challenge_end_time", "current_stage_index"} {
		if _, ok := bossInfo[key]; !ok {
			t.Fatalf("2702 info missing descriptor field %s: %v", key, bossInfo)
		}
	}
	if stages, ok := bossInfo["stage_infos"].([]any); !ok || len(stages) == 0 {
		t.Fatalf("2702 must contain configured stage infos: %v", bossInfo)
	}

	start := requestPacket(t, h, 2703, 2, map[string]any{"season_id": uint32(1001), "stage_index": int32(1)})
	st.BossRushStageStats[1] = BossRushStageStat{
		BestScore: 88, IsPassed: true, TotalScore: 99, TotalDamageHP: 77, TotalConsumeTime: 12,
	}
	h.engine.saveAbyssState(10004, st)
	h.engine.handleBossRushStartChallenge(peer.sess, start)
	startRsp := readFrameWant(t, h, peer, 2704)
	stage, ok := startRsp["stage_info"].(map[string]any)
	if !ok {
		t.Fatalf("missing stage_info in 2704: %v", startRsp)
	}
	for _, key := range []string{
		"stage_index", "best_score", "is_passed", "total_score",
		"total_damage_hp", "total_consume_time", "teams",
	} {
		if _, ok := stage[key]; !ok {
			t.Fatalf("2704 stage_info missing %s: %v", key, stage)
		}
	}

	enter := requestPacket(t, h, 2705, 3, map[string]any{
		"season_id":  uint32(1001),
		"characters": []uint32{101001, 302002},
	})
	h.engine.handleBossRushEnterStage(peer.sess, enter)
	enterRsp := readFrameWant(t, h, peer, 2706)
	battle, ok := enterRsp["battle_info"].(map[string]any)
	if !ok {
		t.Fatalf("missing battle_info in 2706: %v", enterRsp)
	}
	for _, key := range []string{"stage_index", "trigger_id", "monsters"} {
		if _, ok := battle[key]; !ok {
			t.Fatalf("2706 battle_info missing %s: %v", key, battle)
		}
	}
	if monsters, ok := battle["monsters"].([]any); !ok || len(monsters) == 0 {
		t.Fatalf("2706 must include configured monsters: %v", battle)
	}
}
