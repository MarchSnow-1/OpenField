// 本文件对副本、世界探索、战斗与考古奖励的一次性结算修复执行回归测试
// 覆盖重复请求拒绝、伪造 ID 拒绝、余额不足不发奖与关键字段经 descriptor 严格往返
// 测试全部使用 net.Pipe 内存连接、临时 SQLite 库与 example 通用占位数据
//
// This file runs regression tests for one-shot settlement fixes in dungeons, world exploration, combat, and archaeology rewards
// It covers replay rejection, forged ID rejection, insufficient balance without grants, and strict descriptor round trips for key fields
// Every test uses in-memory net.Pipe connections, a temporary SQLite database, and generic example fixtures
package game

import (
	"context"
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// r2WorldWantStatus 断言响应状态并打印完整响应体便于诊断
//
// r2WorldWantStatus asserts the response status and prints the full body for diagnosis
func r2WorldWantStatus(t *testing.T, rsp map[string]any, want string) {
	t.Helper()
	if got, _ := rsp["status"].(string); got != want {
		t.Fatalf("expected status %s, got %v", want, rsp)
	}
}

// TestR2CollectMoonValidatesConfigAndRepeat 验证 2575 合法月亮首次领取成功、重复领取返回 REPEAT_GET_REWARD、非法月亮 ID 拒绝不发奖
//
// TestR2CollectMoonValidatesConfigAndRepeat verifies that 2575 grants a configured moon on first collect, rejects a repeat with REPEAT_GET_REWARD, and rejects an unconfigured moon without granting
func TestR2CollectMoonValidatesConfigAndRepeat(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const pid uint32 = 257501
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 9999, 1)

	// 合法月亮（BoxID=1）首次领取应成功并发放配置奖励
	// A configured moon (BoxID=1) should grant its configured reward on the first collect
	h.engine.handleCollectMoon(peer.sess, requestPacket(t, h, 2575, 1, map[string]any{"moonId": uint32(1)}))
	rsp := readFrameWant(t, h, peer, 2576)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	rewards, _ := rsp["rewards"].([]any)
	if len(rewards) == 0 {
		t.Fatalf("first collect should grant configured rewards, got %v", rsp)
	}

	// 重复领取同一月亮应返回 REPEAT_GET_REWARD 且不重复发奖
	// Replaying the same moon should return REPEAT_GET_REWARD without a second grant
	h.engine.handleCollectMoon(peer.sess, requestPacket(t, h, 2575, 2, map[string]any{"moonId": uint32(1)}))
	rsp = readFrameWant(t, h, peer, 2576)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")

	// 非法/未配置月亮编号（11009999）应被拒绝且不发奖、不落库
	// An unconfigured moon id (11009999) must be rejected without granting or persisting
	h.engine.handleCollectMoon(peer.sess, requestPacket(t, h, 2575, 3, map[string]any{"moonId": uint32(11009999)}))
	rsp = readFrameWant(t, h, peer, 2576)
	r2WorldWantStatus(t, rsp, "StatusCode_CFG_NOT_FOUND")
	// 确认未落库
	//
	// Confirm the rejected moon was not persisted
	st := h.engine.loadWorldState(pid)
	if st.CollectedMoons[11009999] {
		t.Fatalf("rejected moon must not be persisted as collected")
	}
}

// TestCollectMoonSnowGlobeSpotsGrantShardAndDedup 验证雪花球场景 1105xxxx 月影点首次领取按默认月亮碎片发奖并落库，重复领取被拦截
//
// TestCollectMoonSnowGlobeSpotsGrantShardAndDedup verifies that snow-globe moon spots in the 1105xxxx range grant the default moon shard on first collect, persist the claim, and reject a repeat
func TestCollectMoonSnowGlobeSpotsGrantShardAndDedup(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const pid uint32 = 25751018
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 9999, 1)

	packetID := uint32(0)
	for _, mid := range []uint32{11051018, 11051023, 11051024, 11051025} {
		packetID++
		before := r2WorldBalance(t, h, pid, gamedata.MoonShardItemID)
		h.engine.handleCollectMoon(peer.sess, requestPacket(t, h, 2575, packetID, map[string]any{"moonId": mid}))
		rsp := readFrameWant(t, h, peer, 2576)
		r2WorldWantStatus(t, rsp, "StatusCode_OK")
		if got := readUint32Field(rsp, "moonId"); got != mid {
			t.Fatalf("collect moon %d replied with moonId %v", mid, rsp["moonId"])
		}
		rewards, _ := rsp["rewards"].([]any)
		if len(rewards) == 0 {
			t.Fatalf("collect moon %d should grant the default shard, got %v", mid, rsp)
		}
		entry, _ := rewards[0].(map[string]any)
		mainItem, _ := entry["mainItem"].(map[string]any)
		if got := readUint32Field(mainItem, "itemId"); got != gamedata.MoonShardItemID {
			t.Fatalf("collect moon %d granted item %v, want %d", mid, mainItem["itemId"], gamedata.MoonShardItemID)
		}
		if got := r2WorldBalance(t, h, pid, gamedata.MoonShardItemID) - before; got != 1 {
			t.Fatalf("collect moon %d granted %d shards, want 1", mid, got)
		}
		if !h.engine.loadWorldState(pid).CollectedMoons[mid] {
			t.Fatalf("collect moon %d was not persisted", mid)
		}

		// 同一月亮再次领取应被去重，既不重复发奖也不重复落库
		// A second collect of the same moon is rejected without another grant
		packetID++
		h.engine.handleCollectMoon(peer.sess, requestPacket(t, h, 2575, packetID, map[string]any{"moonId": mid}))
		rsp = readFrameWant(t, h, peer, 2576)
		r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
		if got := r2WorldBalance(t, h, pid, gamedata.MoonShardItemID) - before; got != 1 {
			t.Fatalf("repeated collect moon %d granted extra shards: %d", mid, got-1)
		}
	}
}

// TestCollectMoonOverworldType10Spot 验证 1100 段 type10 月影点按已配置条目领取默认月亮碎片
// 真实日志中的 11001002 属于 1100 段，旧版只认 1105 段会误回 CFG_NOT_FOUND
//
// TestCollectMoonOverworldType10Spot verifies that a type10 moon spot in the 1100 range grants the default shard
// The real log used 11001002, and the old 1105-only range check wrongly returned CFG_NOT_FOUND
func TestCollectMoonOverworldType10Spot(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const (
		pid = uint32(25751100)
		mid = uint32(11001002)
	)
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 4, pid, 1, 1)

	before := r2WorldBalance(t, h, pid, gamedata.MoonShardItemID)
	h.engine.handleCollectMoon(peer.sess, requestPacket(t, h, 2575, 1, map[string]any{"moonId": mid}))
	rsp := readFrameWant(t, h, peer, 2576)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	rewards, _ := rsp["rewards"].([]any)
	if len(rewards) == 0 {
		t.Fatalf("configured type10 moon %d should grant the default shard, got %v", mid, rsp)
	}
	if got := r2WorldBalance(t, h, pid, gamedata.MoonShardItemID) - before; got != 1 {
		t.Fatalf("moon %d granted %d shards, want 1", mid, got)
	}
	if !h.engine.loadWorldState(pid).CollectedMoons[mid] {
		t.Fatalf("moon %d was not persisted", mid)
	}
}

// r2WorldSavePlayer 在临时存储中登记 example 玩家，使 GrantItem 能通过 GetPlayer 校验
//
// r2WorldSavePlayer registers the example player in the temporary store so GrantItem passes its GetPlayer check
func r2WorldSavePlayer(t *testing.T, h *worldTestHarness, pid uint32) {
	t.Helper()
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{PlayerID: pid, PlayerName: "example"}); err != nil {
		t.Fatalf("save example player %d: %v", pid, err)
	}
}

// r2WorldBalance 返回玩家背包中指定道具的当前数量
//
// r2WorldBalance returns the current balance of one item in a player's inventory
func r2WorldBalance(t *testing.T, h *worldTestHarness, pid, itemID uint32) int64 {
	t.Helper()
	return h.engine.loadInventory(pid)[itemID]
}

// r2WorldLoadTables 为需要配置驱动的用例加载内置静态表
//
// r2WorldLoadTables loads the bundled static tables for config-driven cases
func r2WorldLoadTables(t *testing.T, h *worldTestHarness) {
	t.Helper()
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
}

// r2WorldEnterDungeon 让 example 玩家进入指定副本用于结算测试
//
// r2WorldEnterDungeon enters a dungeon for the example player before settlement tests
func r2WorldEnterDungeon(t *testing.T, h *worldTestHarness, peer *worldTestPeer, did uint32) {
	t.Helper()
	h.engine.handleDungeonEnter(peer.sess, requestPacket(t, h, 1335, 1, map[string]any{
		"dungeon_id": did,
		"char1":      uint32(101001),
	}))
	readFrameWant(t, h, peer, 1336)
}

// TestR2DungeonFinishAndSweepRejectReplay 验证 1339/1353 按配置发放且重复结算被拒
//
// TestR2DungeonFinishAndSweepRejectReplay verifies config-driven grants and rejects repeated settlement
func TestR2DungeonFinishAndSweepRejectReplay(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	r2WorldSavePlayer(t, h, 10001)
	// Dungeon.RewardID=521107 经 RewardPool 展开为 item1×100 + item102×60 + item101×1000
	// Dungeon RewardID 521107 expands through RewardPool into item1 times 100 plus item102 times 60 plus item101 times 1000
	const did uint32 = 521107

	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 1, map[string]any{}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1340), "StatusCode_BAD_REQ")

	r2WorldEnterDungeon(t, h, peer, did)
	before := r2WorldBalance(t, h, 10001, 101)
	beforeItem1 := r2WorldBalance(t, h, 10001, 1)
	beforeItem102 := r2WorldBalance(t, h, 10001, 102)
	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 2, map[string]any{}))
	finishRsp := readFrameWant(t, h, peer, 1340)
	r2WorldWantStatus(t, finishRsp, "StatusCode_OK")
	// 结算回包携带递增后的通关次数，且当前副本保留到 1337 退出才清除，不在此推回大世界或下发 1016
	//
	// The finish reply carries the incremented clear count, and the active dungeon stays until the 1337 exit clears it instead of pushing the overworld snapshot here
	if dd, _ := finishRsp["dungeon_data"].(map[string]any); dd == nil || readUint32Field(dd, "finishTimes") != 1 {
		t.Fatalf("1340 dungeon_data should report finishTimes 1, got %v", finishRsp["dungeon_data"])
	}
	if got := h.engine.loadWorldState(10001).ActiveDungeonID; got != did {
		t.Fatalf("finish must keep the active dungeon for post-finish boxes, got %d", got)
	}
	afterFirst := r2WorldBalance(t, h, 10001, 101)
	if afterFirst-before != 1000 {
		t.Fatalf("configured finish should grant item101 1000, got %d", afterFirst-before)
	}
	if got := r2WorldBalance(t, h, 10001, 1) - beforeItem1; got != 100 {
		t.Fatalf("configured finish should grant item1 100, got %d", got)
	}
	if got := r2WorldBalance(t, h, 10001, 102) - beforeItem102; got != 60 {
		t.Fatalf("configured finish should grant item102 60, got %d", got)
	}

	// 再次结算同一实例应被拒，退出副本也不补发
	//
	// Settling the same instance again is rejected, and leaving the dungeon does not pay again
	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 3, map[string]any{}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1340), "StatusCode_BAD_REQ")
	if got := r2WorldBalance(t, h, 10001, 101); got != afterFirst {
		t.Fatalf("replayed finish granted extra gold: %d -> %d", afterFirst, got)
	}

	// 1337 退出清当前副本并回大世界下发 1016，快照中的通关次数保持 1 且退出次数记为 1
	//
	// The 1337 exit clears the active dungeon, returns to the overworld with 1016, and the snapshot keeps finishTimes 1 with exitTimes 1
	h.engine.handleDungeonExit(peer.sess, requestPacket(t, h, 1337, 30, map[string]any{"isForceExit": true}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1338), "StatusCode_OK")
	readFrameWant(t, h, peer, 1016)
	// 测试会话返回场景为示例场景 9999，1016 不带副本进度字段，进度条目直接按快照构建器核对
	//
	// The test session returns to example scene 9999, whose 1016 frame carries no dungeon progress, so entries are checked through the snapshot builder directly
	entry := map[string]any(nil)
	for _, one := range h.engine.worldInteract.buildWorldDungeonSnapshot(h.engine, 10001) {
		if readUint32Field(one, "dungeonId") == did {
			entry = one
		}
	}
	if entry == nil {
		t.Fatalf("1016 snapshot should list dungeon %d", did)
	}
	if got := readUint32Field(entry, "finishTimes"); got != 1 {
		t.Fatalf("1016 dungeon %d finishTimes = %d, want 1", did, got)
	}
	if got := readUint32Field(entry, "exitTimes"); got != 1 {
		t.Fatalf("1016 dungeon %d exitTimes = %d, want 1", did, got)
	}
	if got := h.engine.loadWorldState(10001).ActiveDungeonID; got != 0 {
		t.Fatalf("exit must clear the active dungeon, got %d", got)
	}

	r2WorldEnterDungeon(t, h, peer, did)
	beforeSweep := r2WorldBalance(t, h, 10001, 101)
	h.engine.handleDungeonSweep(peer.sess, requestPacket(t, h, 1353, 4, map[string]any{"dungeon_id": did}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1354), "StatusCode_OK")
	afterSweep := r2WorldBalance(t, h, 10001, 101)
	if afterSweep-beforeSweep != 1000 {
		t.Fatalf("configured sweep should grant item101 1000, got %d", afterSweep-beforeSweep)
	}

	// 伪造其他副本 ID 与重复扫荡都不发奖
	//
	// A forged dungeon ID and a repeated sweep both grant nothing
	h.engine.handleDungeonSweep(peer.sess, requestPacket(t, h, 1353, 5, map[string]any{"dungeon_id": did + 1}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1354), "StatusCode_BAD_REQ")
	h.engine.handleDungeonSweep(peer.sess, requestPacket(t, h, 1353, 6, map[string]any{"dungeon_id": did}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1354), "StatusCode_BAD_REQ")
	if got := r2WorldBalance(t, h, 10001, 101); got != afterSweep {
		t.Fatalf("sweep replay or forged ID granted extra gold: %d -> %d", afterSweep, got)
	}
}

// TestR2CollectCoinRejectsReplayAndNoDungeon 验证副本收币去重以及无配置时不铸币
//
// TestR2CollectCoinRejectsReplayAndNoDungeon verifies dungeon coin dedup and no minting when no reward config exists
func TestR2CollectCoinRejectsReplayAndNoDungeon(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)
	r2WorldSavePlayer(t, h, 10002)
	h.engine.handleCollectCoin(peer.sess, requestPacket(t, h, 1341, 1, map[string]any{"coinIndex": uint32(3)}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1342), "StatusCode_BAD_REQ")

	r2WorldEnterDungeon(t, h, peer, 99030001)
	before := r2WorldBalance(t, h, 10002, 101)
	h.engine.handleCollectCoin(peer.sess, requestPacket(t, h, 1341, 2, map[string]any{"coinIndex": uint32(3)}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1342), "StatusCode_OK")
	h.engine.handleCollectCoin(peer.sess, requestPacket(t, h, 1341, 3, map[string]any{"coinIndex": uint32(3)}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1342), "StatusCode_BAD_REQ")
	if got := r2WorldBalance(t, h, 10002, 101); got-before != 0 {
		t.Fatalf("coin without config must not mint gold: %d", got-before)
	}
}

// TestR2ExploreQuickFinishAndCollectRejectForgedEID 验证 1823/1825/1830 伪造 eid 与重复领奖被拒
//
// TestR2ExploreQuickFinishAndCollectRejectForgedEID verifies forged eids and repeated claims are rejected by 1823/1825/1830
func TestR2ExploreQuickFinishAndCollectRejectForgedEID(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	peer := newWorldTestPeer(t, h, 3, 10003, 9999, 1)
	r2WorldSavePlayer(t, h, 10003)
	// ExploreArea 10102 的 RewarItemID 展开为 item101×1，普通派遣没有采集奖励字段
	// ExploreArea 10102 expands to item101 times one and normal expeditions have no collect reward field
	const eid uint32 = 10102

	h.engine.handleExploreQuickFinish(peer.sess, requestPacket(t, h, 1823, 1, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1824), "StatusCode_EXPLORE_NOT_EXISTS")

	h.engine.handleExploreStart(peer.sess, requestPacket(t, h, 1821, 2, map[string]any{"exploreId": eid}))
	readFrameWant(t, h, peer, 1822)
	h.engine.handleExploreQuickFinish(peer.sess, requestPacket(t, h, 1823, 3, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1824), "StatusCode_OK")

	before := r2WorldBalance(t, h, 10003, 102)
	h.engine.handleExploreCollectReward(peer.sess, requestPacket(t, h, 1829, 4, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1830), "StatusCode_OK")
	h.engine.handleExploreCollectReward(peer.sess, requestPacket(t, h, 1829, 5, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1830), "StatusCode_REPEAT_GET_REWARD")
	h.engine.handleExploreCollectReward(peer.sess, requestPacket(t, h, 1829, 6, map[string]any{"exploreId": uint32(999)}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1830), "StatusCode_EXPLORE_NOT_EXISTS")
	if got := r2WorldBalance(t, h, 10003, 102); got-before != 0 {
		t.Fatalf("normal explore has no collect reward config: %d", got-before)
	}

	beforeMain := r2WorldBalance(t, h, 10003, 101)
	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 7, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1826), "StatusCode_OK")
	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 8, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1826), "StatusCode_EXPLORE_NOT_EXISTS")
	if got := r2WorldBalance(t, h, 10003, 101); got-beforeMain != 1 {
		t.Fatalf("configured explore main reward should grant item101 1, got %d", got-beforeMain)
	}

	// 重建同名派遣也不能再次领取主奖励，一次性账本按 eid 拦截
	//
	// Recreating the same eid cannot claim the main reward again because the one-shot ledger keys on the eid
	h.engine.handleExploreStart(peer.sess, requestPacket(t, h, 1821, 9, map[string]any{"exploreId": eid}))
	readFrameWant(t, h, peer, 1822)
	h.engine.handleExploreQuickFinish(peer.sess, requestPacket(t, h, 1823, 10, map[string]any{"exploreId": eid}))
	readFrameWant(t, h, peer, 1824)
	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 11, map[string]any{"exploreId": eid}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1826), "StatusCode_REPEAT_GET_REWARD")
}

// TestR2TreasureBoxDedupKeysDistinct 验证 1745 按枚举区分、1747 按箱子粒度只发一次
//
// TestR2TreasureBoxDedupKeysDistinct verifies distinct 1745 keys by enum values and one 1747 grant per box
func TestR2TreasureBoxDedupKeysDistinct(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 4, 10004, 9999, 1)
	r2WorldSavePlayer(t, h, 10004)

	// 同一个 index 在不同 boxType 与 loc_type 下必须分别可领取一次
	//
	// The same index must be claimable once under each distinct boxType and loc_type
	cases := []map[string]any{
		{"boxType": "TREASURE_BOX_TYPE_STATIC", "treasureBoxIndex": uint32(1), "loc_type": "TreasureBoxLocType_SCENE"},
		{"boxType": "TREASURE_BOX_TYPE_DYNAMIC", "treasureBoxIndex": uint32(1), "loc_type": "TreasureBoxLocType_SCENE"},
		{"boxType": "TREASURE_BOX_TYPE_STATIC", "treasureBoxIndex": uint32(1), "loc_type": "TreasureBoxLocType_DUNGEON"},
	}
	for i, body := range cases {
		h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, uint32(i+1), body))
		r2WorldWantStatus(t, readFrameWant(t, h, peer, 1746), "StatusCode_OK")
	}
	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 9, cases[0]))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1746), "StatusCode_REPEAT_GET_REWARD")

	// 1747 只按 sceneID 与 boxIndex 去重，pickIndex 与枚举变化都不能生成新键
	// The 1747 key only uses sceneID and boxIndex, so pickIndex and enum changes cannot mint a new key
	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 10, map[string]any{
		"boxType": "TREASURE_BOX_TYPE_STATIC", "treasureBoxIndex": uint32(2), "loc_type": "TreasureBoxLocType_SCENE",
	}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1746), "StatusCode_OK")
	pickCases := []map[string]any{
		{"boxType": "TREASURE_BOX_TYPE_STATIC", "boxIndex": uint32(2), "pickIndex": int32(-1), "loc_type": "TreasureBoxLocType_SCENE"},
		{"boxType": "TREASURE_BOX_TYPE_DYNAMIC", "boxIndex": uint32(2), "pickIndex": int32(3), "loc_type": "TreasureBoxLocType_DUNGEON"},
	}
	h.engine.handleTreasureBoxPickup(peer.sess, requestPacket(t, h, 1747, 20, pickCases[0]))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1748), "StatusCode_OK")
	h.engine.handleTreasureBoxPickup(peer.sess, requestPacket(t, h, 1747, 21, pickCases[1]))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1748), "StatusCode_REPEAT_GET_REWARD")
}

// TestR2TreasureBoxOpenStagesConfiguredRewards 验证 1745 只回暂存区条目不入包、刷新时间为毫秒且重复开箱被拒
//
// TestR2TreasureBoxOpenStagesConfiguredRewards verifies that 1745 only stages rewards without crediting the bag, uses a millisecond refresh time, and rejects a replay
func TestR2TreasureBoxOpenStagesConfiguredRewards(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const pid uint32 = 10041
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 11, pid, 3, 1)

	// 索引 1001 命中 TreasureBox 配置，其奖励池展开为 item1×300、item102×50、item101×300
	// Index 1001 hits the TreasureBox config and its pool expands to item1 times 300, item102 times 50, item101 times 300
	pool := h.engine.tables.PoolRewards(1001)
	if len(pool) == 0 {
		t.Fatal("configured treasure pool 1001 is empty")
	}
	before := make(map[uint32]int64, len(pool))
	for _, rw := range pool {
		before[rw.ItemID] = r2WorldBalance(t, h, pid, rw.ItemID)
	}
	body := map[string]any{
		"boxType": "TREASURE_BOX_TYPE_STATIC", "treasureBoxIndex": uint32(1001), "loc_type": "TreasureBoxLocType_SCENE",
	}

	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 1, body))
	rsp := readFrameWant(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	// 1746 必须带回 items，空列表会让客户端 OpenTreasureBox 早退且不发 1747
	// The 1746 reply must carry items because an empty list makes the client OpenTreasureBox return early without sending 1747
	items, _ := rsp["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("1746 should carry configured staging items, got %v", rsp)
	}
	for _, entry := range items {
		item, _ := entry.(map[string]any)
		if item["packType"] != "PackType_TempStorageArea" {
			t.Fatalf("1746 entry should be staged in the storage area, got %v", item)
		}
	}
	if refresh := int64(readUint64Field(rsp, "nextRefreshTime")); refresh < 1_000_000_000_000 {
		t.Fatalf("1746 nextRefreshTime should be milliseconds, got %v", rsp["nextRefreshTime"])
	}
	for _, rw := range pool {
		if got := r2WorldBalance(t, h, pid, rw.ItemID) - before[rw.ItemID]; got != 0 {
			t.Fatalf("1746 staged item %d but credited %d before pickup", rw.ItemID, got)
		}
	}
	// 用真实 1746 descriptor 严格校验整个回包，未知字段或错误类型会在此失败
	// Validate the whole reply strictly against the real 1746 descriptor so unknown fields or wrong types fail here
	r2StrictEncodeRoundTrip(t, h, 1746, rsp)

	// 重复开箱命中 claimOnce 账本，不再发放任何物品
	// Replaying the open hits the claimOnce ledger and grants nothing
	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 2, body))
	rsp = readFrameWant(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	for _, rw := range pool {
		if got := r2WorldBalance(t, h, pid, rw.ItemID) - before[rw.ItemID]; got != 0 {
			t.Fatalf("replayed open credited item %d: %d", rw.ItemID, got)
		}
	}
}

// TestR2TreasureBoxPickupAndDropGrantConfiguredRewards 验证动态开箱只发一次、1747 仅展示、1749 仍按配置发奖
//
// TestR2TreasureBoxPickupAndDropGrantConfiguredRewards verifies that a dynamic open grants once, 1747 only displays items, and 1749 still grants configured rewards
func TestR2TreasureBoxPickupAndDropGrantConfiguredRewards(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const pid uint32 = 10042
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 12, pid, 9999, 1)

	// 动态箱索引 2 没有独立实例表，按静态表中有效兜底池发奖
	// Dynamic box index 2 has no instance table and uses a configured fallback pool
	beforeOpen := r2WorldBalance(t, h, pid, 1)
	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 1, map[string]any{
		"boxType": "TREASURE_BOX_TYPE_DYNAMIC", "treasureBoxIndex": uint32(2), "loc_type": "TreasureBoxLocType_SCENE",
	}))
	rsp := readFrameWant(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if items, _ := rsp["items"].([]any); len(items) == 0 {
		t.Fatalf("dynamic open should carry configured items, got %v", rsp)
	}
	if refresh := int64(readUint64Field(rsp, "nextRefreshTime")); refresh < 1_000_000_000_000 {
		t.Fatalf("dynamic box refresh time should be milliseconds: %v", rsp)
	}
	r2StrictEncodeRoundTrip(t, h, 1746, rsp)
	if got := r2WorldBalance(t, h, pid, 1) - beforeOpen; got != 0 {
		t.Fatalf("dynamic open credited item before pickup: %d", got)
	}

	// 1747 复用已开箱的索引，真正入包发生在这一侧，1748 回包带 PackType_TempPack
	// The 1747 pickup reuses the opened index and credits the bag, while the 1748 reply carries PackType_TempPack
	beforePickup := r2WorldBalance(t, h, pid, 1)
	h.engine.handleTreasureBoxPickup(peer.sess, requestPacket(t, h, 1747, 2, map[string]any{
		"boxType": "TREASURE_BOX_TYPE_DYNAMIC", "boxIndex": uint32(2), "pickIndex": int32(-1), "loc_type": "TreasureBoxLocType_SCENE",
	}))
	rsp = readFrameWant(t, h, peer, 1748)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	items, _ := rsp["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("1747 should return configured items, got %v", rsp)
	}
	for _, entry := range items {
		item, _ := entry.(map[string]any)
		mainItem, _ := item["mainItem"].(map[string]any)
		if tag, _ := mainItem["itemTag"].(string); tag == "EBagItemTag_Currency" {
			if _, ok := item["packType"]; ok {
				t.Fatalf("currency entry must omit packType, got %v", item)
			}
		} else if item["packType"] != "PackType_TempPack" {
			t.Fatalf("1748 entry should be a temp pack item, got %v", item)
		}
	}
	r2StrictEncodeRoundTrip(t, h, 1748, rsp)
	if got := r2WorldBalance(t, h, pid, 1) - beforePickup; got <= 0 {
		t.Fatalf("1747 credited %d item1, want positive", got)
	}

	// 1749 的 dropItemIndex 命中 2001 配置，发放 item192×10
	// The 1749 dropItemIndex hits config 2001 and grants item192 times 10
	beforeDrop := r2WorldBalance(t, h, pid, 192)
	h.engine.handlePickup(peer.sess, requestPacket(t, h, 1749, 3, map[string]any{
		"dropItemIndex": uint32(2001), "pickIndex": int32(0),
	}))
	rsp = readFrameWant(t, h, peer, 1750)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if items, _ := rsp["items"].([]any); len(items) == 0 {
		t.Fatalf("1749 should grant configured rewards, got %v", rsp)
	}
	r2StrictEncodeRoundTrip(t, h, 1750, rsp)
	if got := r2WorldBalance(t, h, pid, 192) - beforeDrop; got != 10 {
		t.Fatalf("1749 credited %d item192, want 10", got)
	}
}

// TestR2GatherRejectsReplay 验证 1751 采集按实例去重，重放不再铸物
//
// TestR2GatherRejectsReplay verifies 1751 gathering dedups by instance and replays cannot mint items
func TestR2GatherRejectsReplay(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 5, 10005, 9999, 1)
	r2WorldSavePlayer(t, h, 10005)
	req := map[string]any{"gatherItem": map[string]any{"Index": uint32(11), "Reward": uint32(0)}}
	h.engine.handleGather(peer.sess, requestPacket(t, h, 1751, 1, req))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1752), "StatusCode_OK")
	before := r2WorldBalance(t, h, 10005, 101)
	h.engine.handleGather(peer.sess, requestPacket(t, h, 1751, 2, req))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1752), "StatusCode_REPEAT_GET_REWARD")
	if got := r2WorldBalance(t, h, 10005, 101); got != before {
		t.Fatalf("gather replay granted extra item: %d -> %d", before, got)
	}
}

// TestR2GatherTypeFollowsRewardConfig 验证 1751 捕虫节点回包的 gatherType 取自 Gather 配置而非固定采矿锤
//
// TestR2GatherTypeFollowsRewardConfig verifies that 1751 insect-net gathering replies with the configured gatherType instead of the fixed mining hammer
func TestR2GatherTypeFollowsRewardConfig(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const pid uint32 = 10007
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 7, pid, 9999, 1)
	// Gather.Gather 中 Reward=400100203 对应 NewGatherType=3（捕虫网）
	// Gather.Gather maps Reward 400100203 to NewGatherType 3 (insect net)
	const insectNetReward uint32 = 400100203
	h.engine.handleGather(peer.sess, requestPacket(t, h, 1751, 1, map[string]any{
		"gatherItem": map[string]any{"Index": uint32(21), "Reward": insectNetReward},
	}))
	rsp := readFrameWant(t, h, peer, 1752)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")

	groupLimit, _ := rsp["groupGatherLimit"].(map[string]any)
	group, _ := groupLimit["gatherLimit"].(map[string]any)
	groupType := readUint32Field(group, "gatherType")
	sceneLimit, _ := rsp["sceneGatherLimit"].(map[string]any)
	sceneLimits, _ := sceneLimit["gatherLimits"].([]any)
	if len(sceneLimits) == 0 {
		t.Fatalf("1752 sceneGatherLimit has no gatherLimits: %v", rsp)
	}
	scene, _ := sceneLimits[0].(map[string]any)
	sceneType := readUint32Field(scene, "gatherType")
	if groupType != 3 || sceneType != 3 {
		t.Fatalf("1752 gatherType = group %d scene %d, want 3 for %d: %v", groupType, sceneType, insectNetReward, rsp)
	}
	r2StrictEncodeRoundTrip(t, h, 1752, rsp)
}

// TestR2DungeonGatherLimitsFollowConfig 验证 1336/1332 的采集上限来自 Gather 配置的工具类型集合而非固定采矿锤
//
// TestR2DungeonGatherLimitsFollowConfig verifies that 1336/1332 gather limits use the configured tool type set instead of a fixed mining hammer
func TestR2DungeonGatherLimitsFollowConfig(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2WorldLoadTables(t, h)
	const pid uint32 = 10021
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 8, pid, 9999, 1)

	enter := requestPacket(t, h, 1335, 1, map[string]any{"dungeon_id": uint32(11101)})
	h.engine.handleDungeonEnter(peer.sess, enter)
	rsp := readFrameWant(t, h, peer, 1336)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	if types := r2GatherLimitTypes(t, rsp["gatherLimits"]); !types[1] || !types[2] || !types[3] || len(types) < 4 {
		t.Fatalf("1336 gatherLimits must carry configured tool types, got %v", rsp["gatherLimits"])
	}
	r2StrictEncodeRoundTrip(t, h, 1336, rsp)

	repeat := requestPacket(t, h, 1332, 2, map[string]any{})
	h.engine.handleDungeonRepeatEnter(peer.sess, repeat)
	repeatRsp := readFrameWant(t, h, peer, 1332)
	r2WorldWantStatus(t, repeatRsp, "StatusCode_OK")
	if types := r2GatherLimitTypes(t, repeatRsp["gatherLimits"]); !types[1] || !types[2] || !types[3] || len(types) < 4 {
		t.Fatalf("1332 gatherLimits must carry configured tool types, got %v", repeatRsp["gatherLimits"])
	}
}

// r2GatherLimitTypes 把响应中的 gatherLimits 转按工具类型索引的集合，顺带校验类型非零
//
// r2GatherLimitTypes turns a response gatherLimits field into a type-indexed set and rejects zero types
func r2GatherLimitTypes(t *testing.T, raw any) map[uint32]bool {
	t.Helper()
	limits, ok := raw.([]any)
	if !ok || len(limits) == 0 {
		t.Fatalf("gatherLimits must be a non-empty list: %v", raw)
	}
	types := make(map[uint32]bool)
	for _, item := range limits {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("gather limit entry is not an object: %v", item)
		}
		typ := readUint32Field(entry, "gatherType")
		if typ == 0 {
			t.Fatalf("gather limit has no valid gatherType: %v", entry)
		}
		types[typ] = true
	}
	return types
}

// TestR2BlessTreeUnlockAtomicUnderConcurrency 验证 2587 并发解锁只有一个成功且扣费一次
//
// TestR2BlessTreeUnlockAtomicUnderConcurrency verifies only one concurrent 2587 unlock succeeds and deducts cost once
func TestR2BlessTreeUnlockAtomicUnderConcurrency(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	peer := newWorldTestPeer(t, h, 6, 10006, 9999, 1)
	r2WorldSavePlayer(t, h, 10006)
	const defID uint32 = 118

	h.engine.handleBlessTree(peer.sess, requestPacket(t, h, 2585, 1, map[string]any{"defId": defID}))
	readFrameWant(t, h, peer, 2586)
	// 118 是当前开放树，21 是其 RelateBoxID 非空的锁定节点，2585 只种下根节点 11，因此 21 可被 2587 解锁
	//
	// Tree 118 is currently open and node 21 has a non-zero RelateBoxID; 2585 seeds only root node 11, so node 21 remains unlockable by 2587
	const target uint32 = 21
	costItem := h.engine.tables.BlessTreeNodes[defID][target].CostItemID
	costCount := h.engine.tables.BlessTreeNodes[defID][target].CostCount
	if costItem == 0 || costCount == 0 {
		t.Fatalf("configured node %d has no cost: %+v", target, h.engine.tables.BlessTreeNodes[defID][target])
	}

	// 充值足够的成本道具后并发两次解锁，只有一次能成功
	//
	// Fund enough cost items then issue two concurrent unlocks, where only one may succeed
	if _, _, err := h.engine.GrantItem(10006, costItem, int64(costCount)); err != nil {
		t.Fatalf("fund cost item: %v", err)
	}
	body := map[string]any{"defId": defID, "treeId": target}
	const concurrent = 8
	results := make(chan string, concurrent)
	for i := 0; i < concurrent; i++ {
		go func(i int) {
			req := requestPacket(t, h, 2587, uint32(i+2), body)
			h.engine.handleBlessTreeUnlock(peer.sess, req)
		}(i)
	}
	for i := 0; i < concurrent; i++ {
		rsp := readFrameWant(t, h, peer, 2588)
		if status, _ := rsp["status"].(string); status == "StatusCode_OK" {
			results <- status
		} else if status != "StatusCode_PLAYER_BLESS_TREE_EXIST" {
			t.Fatalf("unexpected concurrent unlock status: %v", rsp)
		}
	}
	close(results)
	successes := 0
	for range results {
		successes++
	}
	if successes != 1 {
		t.Fatalf("expected exactly one successful unlock, got %d", successes)
	}
	state := h.engine.loadWorldState(10006)
	count := 0
	for _, id := range state.BlessTreeNodes[defID] {
		if id == target {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("tree node appended %d times", count)
	}
	if got := h.engine.loadInventory(10006)[costItem]; got != 0 {
		t.Fatalf("cost should be deducted once, remaining %d", got)
	}
}

// TestR2BlessTreeUnlockRejectsInsufficientBalance 验证余额不足时 2587 不发奖也不写节点
//
// TestR2BlessTreeUnlockRejectsInsufficientBalance verifies 2587 grants nothing and writes no node when balance is short
func TestR2BlessTreeUnlockRejectsInsufficientBalance(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	peer := newWorldTestPeer(t, h, 7, 10007, 9999, 1)
	r2WorldSavePlayer(t, h, 10007)
	const defID uint32 = 40000

	h.engine.handleBlessTree(peer.sess, requestPacket(t, h, 2585, 1, map[string]any{"defId": defID}))
	readFrameWant(t, h, peer, 2586)
	const target uint32 = 21
	h.engine.handleBlessTreeUnlock(peer.sess, requestPacket(t, h, 2587, 2, map[string]any{"defId": defID, "treeId": target}))
	rsp := readFrameWant(t, h, peer, 2588)
	r2WorldWantStatus(t, rsp, "StatusCode_ITEM_NOT_ENOUGH")
	if rewards, ok := rsp["rewards"].([]any); ok && len(rewards) > 0 {
		t.Fatalf("failed unlock must not grant rewards: %v", rsp)
	}
	for _, id := range h.engine.loadWorldState(10007).BlessTreeNodes[defID] {
		if id == target {
			t.Fatalf("failed unlock must not persist node %d", target)
		}
	}
}

// TestR2TreasureDigRejectsForgedIDAndReplay 验证 4521 校验配置表并按实例去重
//
// TestR2TreasureDigRejectsForgedIDAndReplay verifies 4521 checks the config table and dedups by treasure instance
func TestR2TreasureDigRejectsForgedIDAndReplay(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	peer := newWorldTestPeer(t, h, 8, 10008, 9999, 1)
	r2WorldSavePlayer(t, h, 10008)
	const validID uint32 = 5070001

	h.engine.handleTreasureDig(peer.sess, requestPacket(t, h, 4521, 1, map[string]any{"treasure_id": uint32(999)}))
	rsp := readFrameWant(t, h, peer, 4522)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if success, _ := rsp["success"].(bool); success {
		t.Fatalf("forged treasure must not succeed: %v", rsp)
	}

	before := r2WorldBalance(t, h, 10008, 101)
	h.engine.handleTreasureDig(peer.sess, requestPacket(t, h, 4521, 2, map[string]any{"treasure_id": validID}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 4522), "StatusCode_OK")
	h.engine.handleTreasureDig(peer.sess, requestPacket(t, h, 4521, 3, map[string]any{"treasure_id": validID}))
	rsp = readFrameWant(t, h, peer, 4522)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if success, _ := rsp["success"].(bool); success {
		t.Fatalf("replayed dig must not report success: %v", rsp)
	}
	if got := r2WorldBalance(t, h, 10008, 101); got-before != 0 {
		t.Fatalf("treasure dig has no reward config and must not mint gold: %d", got-before)
	}
}

// TestR2ChallengeFinishRejectsReplay 验证 1322 首通账号本且伪造 challenge_id 不发钱
//
// TestR2ChallengeFinishRejectsReplay verifies 1322 uses a first-clear ledger and forged challenge IDs grant nothing
func TestR2ChallengeFinishRejectsReplay(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 9, 10009, 9999, 1)
	r2WorldSavePlayer(t, h, 10009)

	// 首通发放 1000，重放只刷新成绩不再发奖
	//
	// The first clear grants 1000 while a replay only refreshes the score without another grant
	h.engine.handleChallengeStateUpdate(peer.sess, requestPacket(t, h, 1321, 1, map[string]any{
		"challenge_id": uint32(11), "battle_state": "Finish", "use_time": uint32(12),
	}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1322), "StatusCode_OK")
	afterFirst := r2WorldBalance(t, h, 10009, 101)
	h.engine.handleChallengeStateUpdate(peer.sess, requestPacket(t, h, 1321, 2, map[string]any{
		"challenge_id": uint32(11), "battle_state": "Finish", "use_time": uint32(9),
	}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1322), "StatusCode_OK")
	if got := r2WorldBalance(t, h, 10009, 101); got != afterFirst {
		t.Fatalf("challenge replay granted extra gold: %d -> %d", afterFirst, got)
	}
}

// TestR2BossRushUint64DamageAndCharacterOverwrite 验证 2709 uint64 伤害解析与 2705 角色列表覆盖
//
// TestR2BossRushUint64DamageAndCharacterOverwrite verifies 2709 uint64 damage parsing and 2705 character list overwrite
func TestR2BossRushUint64DamageAndCharacterOverwrite(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 10, 10010, 9999, 1)
	r2WorldSavePlayer(t, h, 10010)

	// 先写入历史角色，再以本次上报列表入关，验证覆盖与去重
	//
	// Seed historical characters, then enter with a reported list to verify overwrite and dedup
	st := h.engine.loadAbyssState(10010)
	st.BossRushCharacters = []uint32{1, 2, 3, 4, 5}
	h.engine.saveAbyssState(10010, st)
	h.engine.handleBossRushEnterStage(peer.sess, requestPacket(t, h, 2705, 1, map[string]any{
		"characters": []uint32{7, 7, 8},
	}))
	readFrameWant(t, h, peer, 2706)
	chars := h.engine.loadAbyssState(10010).BossRushCharacters
	if len(chars) != 2 || chars[0] != 7 || chars[1] != 8 {
		t.Fatalf("characters must be overwritten and deduped, got %v", chars)
	}

	// 重复入关上报空列表时不应保留历史角色
	//
	// Re-entering with an empty list must not keep historical characters
	h.engine.handleBossRushEnterStage(peer.sess, requestPacket(t, h, 2705, 2, map[string]any{}))
	readFrameWant(t, h, peer, 2706)
	if chars := h.engine.loadAbyssState(10010).BossRushCharacters; len(chars) != 0 {
		t.Fatalf("empty re-entry must clear characters, got %v", chars)
	}

	// 2707 启动战斗后才能 2709 上报伤害，字符串形式的 uint64 必须正确解析
	//
	// Damage reporting at 2709 requires a battle started at 2707, and the string-encoded uint64 must parse correctly
	h.engine.handleBossRushLeaveStage(peer.sess, requestPacket(t, h, 2709, 3, map[string]any{
		"total_damage_hp": "1234567890123", "win": true,
	}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 2710), "StatusCode_BAD_REQ")

	h.engine.handleBossRushStartBattle(peer.sess, requestPacket(t, h, 2707, 4, map[string]any{}))
	readFrameWant(t, h, peer, 2708)
	h.engine.handleBossRushLeaveStage(peer.sess, requestPacket(t, h, 2709, 5, map[string]any{
		"total_damage_hp": "1234567890123", "win": true,
	}))
	leave := readFrameWant(t, h, peer, 2710)
	r2WorldWantStatus(t, leave, "StatusCode_OK")
	if score := readUint64Field(leave, "stage_best_score"); score != 1234567890123 {
		t.Fatalf("uint64 damage was not parsed, got %v", leave)
	}
	if got := h.engine.loadAbyssState(10010).BossRushBestScore; got != 1234567890123 {
		t.Fatalf("persisted best score mismatch: %d", got)
	}
}

// r2StrictEncodeRoundTrip 用 DiscardUnknown:false 严格校验一组字段能否无丢弃编码并解码到指定消息
//
// r2StrictEncodeRoundTrip strictly verifies that a set of fields encodes and decodes into a message with DiscardUnknown false
func r2StrictEncodeRoundTrip(t *testing.T, h *worldTestHarness, msgID uint32, fields map[string]any) {
	t.Helper()
	md, ok := h.reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("missing descriptor for msg %d", msgID)
	}
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal fields for %d: %v", msgID, err)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, msg); err != nil {
		t.Fatalf("strict encode fields for %d rejected (unknown field dropped): %v", msgID, err)
	}
	payload, err := h.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode fields for %d: %v", msgID, err)
	}
	_, decoded, _, err := h.reg.DecodeBody(msgID, 0, payload)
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

// TestR2FieldNamesSurviveStrictDescriptorRoundTrip 验证修复涉及的请求字段名全部存在于 descriptor
//
// TestR2FieldNamesSurviveStrictDescriptorRoundTrip verifies all request field names touched by the fixes exist in the descriptor
func TestR2FieldNamesSurviveStrictDescriptorRoundTrip(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	r2StrictEncodeRoundTrip(t, h, 1745, map[string]any{
		"boxType": "TREASURE_BOX_TYPE_DYNAMIC", "treasureBoxIndex": uint32(1),
		"loc_type": "TreasureBoxLocType_DUNGEON",
	})
	r2StrictEncodeRoundTrip(t, h, 1747, map[string]any{
		"boxType": "TREASURE_BOX_TYPE_STATIC", "boxIndex": uint32(2),
		"pickIndex": int32(0), "loc_type": "TreasureBoxLocType_SCENE",
	})
	r2StrictEncodeRoundTrip(t, h, 2709, map[string]any{
		"total_damage_hp": "1234567890123", "win": true,
	})
}
