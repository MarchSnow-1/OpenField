// 本文件回归两条真机时序问题：1339 结算后玩家仍在副本内开终局箱，以及通关 130601 后解锁 130602
// 完整时序为 1335 进本、1347 计时、1339 结算、1745/1747 开终局箱（模式2 扣体力）、1337 退出
// 解锁判据来自客户端配置与协议：DungeonConfigure.DungeonID 指向前置关，DungeonData.finishTimes 大于零表示已通关
// 测试只使用 example 通用占位账号，副本与宝箱编号取自客户端配置表中的真实条目
//
// This file covers two device-observed sequences: opening the final box inside the dungeon after the 1339 settlement, and unlocking 130602 after clearing 130601
// The full sequence is 1335 entry, 1347 timing, 1339 settlement, 1745/1747 final-box opening with the mode-2 stamina deduction, then the 1337 exit
// The unlock rule comes from client config and protocol: DungeonConfigure.DungeonID names the predecessor dungeon and DungeonData.finishTimes above zero marks a clear
// Tests only use generic example accounts, while dungeon and box IDs come from real rows in the client config tables
package game

import (
	"testing"
)

// dungeonFinishEntryFromSnapshot 从 1016 快照中按副本编号查找 DungeonData 条目
//
// dungeonFinishEntryFromSnapshot finds one DungeonData entry by dungeon ID in a 1016 snapshot
func dungeonFinishEntryFromSnapshot(t *testing.T, snap map[string]any, dungeonID uint32) map[string]any {
	t.Helper()
	data, _ := snap["data"].(map[string]any)
	if data == nil {
		t.Fatalf("1016 snapshot has no data object: %v", snap)
	}
	dungeons, _ := data["dungeons"].([]any)
	for _, raw := range dungeons {
		if one, _ := raw.(map[string]any); one != nil && readUint32Field(one, "dungeonId") == dungeonID {
			return one
		}
	}
	t.Fatalf("1016 snapshot has no entry for dungeon %d: %v", dungeonID, data["dungeons"])
	return nil
}

// TestDungeonFinishKeepsActiveForPostFinishBox 验证 1339 后保留当前副本，终局箱按本副本奖励池开箱并扣模式2 体力
// 模式2 副本没有 RewardID，结算回包不发奖，奖励全部归终局箱拾取，避免同一奖励池在结算与开箱各发一次
//
// TestDungeonFinishKeepsActiveForPostFinishBox verifies that 1339 keeps the active dungeon so the final box resolves this dungeon pool and deducts the mode-2 cost
// Mode-2 dungeons carry no RewardID, so the settlement reply grants nothing and the final-box pickup owns the whole reward instead of paying the same pool twice
func TestDungeonFinishKeepsActiveForPostFinishBox(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	issue51SeedDungeonBoxes(t, 130601, []sceneTreasureBoxSeed{{BoxID: 3130601, Index: 0}})
	const pid uint32 = 51061
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	// 模式2 进本只校验体力余额（ItemID=10、ItemNum=30），首次开箱才整轮扣一次
	//
	// Mode-2 entry only checks the stamina balance (ItemID 10, ItemNum 30), and the first box open deducts the whole run once
	issue51GrantBalance(t, h, pid, 10, 30)
	h.engine.registerOnlineSession(pid, peer.sess)
	rsp := issue51EnterDungeon(t, h, peer, 1, 130601)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1336, rsp)
	if box0 := issue51WireBoxes(t, rsp, 0); box0 == nil || readUint32Field(box0, "boxId") != 3130601 {
		t.Fatalf("1336 should list final box 3130601 at index 0: %v", rsp["treasureBoxes"])
	}
	if dd, _ := rsp["dungeon_data"].(map[string]any); dd == nil || readUint32Field(dd, "finishTimes") != 0 {
		t.Fatalf("fresh entry should report finishTimes 0, got %v", rsp["dungeon_data"])
	}
	if got := r2WorldBalance(t, h, pid, 10); got != 30 {
		t.Fatalf("mode-2 entry must not deduct stamina, balance = %d, want 30", got)
	}

	// 1347 START/END 只结算计时与星级，随后 1339 结算通关
	//
	// 1347 START/END only settle timing and stars, then 1339 settles the clear
	h.engine.handleDungeonOperate(peer.sess, requestPacket(t, h, 1347, 2, map[string]any{"operateType": uint32(0)}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1348), "StatusCode_OK")
	h.engine.handleDungeonOperate(peer.sess, requestPacket(t, h, 1347, 3, map[string]any{"operateType": uint32(1)}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1348), "StatusCode_OK")

	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 4, map[string]any{}))
	finishRsp := readFrameWant(t, h, peer, 1340)
	r2WorldWantStatus(t, finishRsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1340, finishRsp)
	if rewards, _ := finishRsp["rewards"].([]any); len(rewards) != 0 {
		t.Fatalf("mode-2 settlement must leave rewards to the final box, got %v", finishRsp["rewards"])
	}
	dd, _ := finishRsp["dungeon_data"].(map[string]any)
	if dd == nil || readUint32Field(dd, "finishTimes") != 1 {
		t.Fatalf("1340 dungeon_data should report finishTimes 1, got %v", finishRsp["dungeon_data"])
	}
	if got := readInt64Field(dd, "lastFinishTime"); got <= 0 {
		t.Fatalf("1340 dungeon_data should carry a positive lastFinishTime, got %d", got)
	}
	st := h.engine.loadWorldState(pid)
	if st.ActiveDungeonID != 130601 {
		t.Fatalf("finish must keep the active dungeon until exit, got %d", st.ActiveDungeonID)
	}
	if st.DungeonFinishCounts[130601] != 1 || st.DungeonLastFinishTimes[130601] <= 0 {
		t.Fatalf("clear progress should persist after finish: counts=%v last=%v", st.DungeonFinishCounts, st.DungeonLastFinishTimes)
	}
	if got := r2WorldBalance(t, h, pid, 10); got != 30 {
		t.Fatalf("settlement must not deduct mode-2 stamina before the box open, balance = %d", got)
	}

	// 结算后在副本内开终局箱：命中本副本池 staging 且首次开箱扣满 30 点体力
	//
	// Opening the final box inside the dungeon after settlement stages this dungeon pool and deducts the full 30 stamina on the first open
	moneyBefore := r2WorldBalance(t, h, pid, 1)
	// 首次开箱扣体力的 1400 通知排在 1746 之前，读帧时跳过通知只取回包
	//
	// The 1400 notice for the first-open stamina deduction precedes 1746, so reply reads skip notices
	h.engine.handleTreasureBoxOpen(peer.sess, requestPacket(t, h, 1745, 5, map[string]any{
		"boxType":          "TREASURE_BOX_TYPE_STATIC",
		"treasureBoxIndex": uint32(0),
		"loc_type":         "TreasureBoxLocType_DUNGEON",
	}))
	rsp, _ = issue51ReadUntil(t, h, peer, 1746)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1746, rsp)
	if items, _ := rsp["items"].([]any); len(items) == 0 {
		t.Fatalf("post-finish final box should stage dungeon rewards, got %v", rsp)
	}
	if got := r2WorldBalance(t, h, pid, 10); got != 0 {
		t.Fatalf("first post-finish box open should deduct 30 stamina, balance = %d", got)
	}

	rsp, notices := issue51PickupDungeonBox(t, h, peer, 6, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1748, rsp)
	if delta := r2WorldBalance(t, h, pid, 1) - moneyBefore; delta <= 0 {
		t.Fatalf("final box pickup should credit the dungeon pool currency row, delta item1 = %d", delta)
	}
	if len(notices) == 0 {
		t.Fatalf("final box pickup should push a 1400 pack notice")
	}

	// 同轮重复开箱走防重不重复扣费，重复结算也被拒且通关次数不重复累加
	//
	// A replayed open in the same run hits dedup without a second deduction, and a replayed finish is rejected without inflating the clear count
	rsp = issue51OpenDungeonBox(t, h, peer, 7, 0)
	r2WorldWantStatus(t, rsp, "StatusCode_REPEAT_GET_REWARD")
	if got := r2WorldBalance(t, h, pid, 10); got != 0 {
		t.Fatalf("replayed open changed stamina balance to %d", got)
	}
	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 8, map[string]any{}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1340), "StatusCode_BAD_REQ")
	if got := h.engine.loadWorldState(pid).DungeonFinishCounts[130601]; got != 1 {
		t.Fatalf("replayed finish inflated clear count to %d", got)
	}

	// 1337 退出才清当前副本并回大世界，1016 快照携带通关与退出次数
	//
	// Only the 1337 exit clears the active dungeon and returns to the overworld, with the 1016 snapshot carrying clear and exit counts
	h.engine.handleDungeonExit(peer.sess, requestPacket(t, h, 1337, 9, map[string]any{"isForceExit": true}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1338), "StatusCode_OK")
	snap := readFrameWant(t, h, peer, 1016)
	r2StrictEncodeRoundTrip(t, h, 1016, snap)
	entry := dungeonFinishEntryFromSnapshot(t, snap, 130601)
	if got := readUint32Field(entry, "finishTimes"); got != 1 {
		t.Fatalf("1016 dungeon 130601 finishTimes = %d, want 1", got)
	}
	if got := readUint32Field(entry, "exitTimes"); got != 1 {
		t.Fatalf("1016 dungeon 130601 exitTimes = %d, want 1", got)
	}
	if got := readInt64Field(entry, "lastFinishTime"); got <= 0 {
		t.Fatalf("1016 dungeon 130601 lastFinishTime = %d, want positive", got)
	}
	if got := h.engine.loadWorldState(pid).ActiveDungeonID; got != 0 {
		t.Fatalf("exit must clear the active dungeon, got %d", got)
	}
}

// TestDungeonFinishUnlocksSuccessorByFinishTimes 验证通关 130601 后按前置链解锁 130602 且重登快照保持解锁
// 130602 的 DungeonID 指向 130601，客户端以 130601 的 DungeonData.finishTimes 大于零判定后继副本已解锁
// 1334 查询、1016 快照与持久化存档三处都必须带上同一通关进度
//
// TestDungeonFinishUnlocksSuccessorByFinishTimes verifies that clearing 130601 unlocks 130602 through the predecessor chain and relogin snapshots keep it unlocked
// Dungeon 130602 names 130601 in its DungeonID field, and the client treats the successor as unlocked when the 130601 DungeonData finishTimes is above zero
// The 1334 query, the 1016 snapshot, and the persisted archive must all carry the same clear progress
func TestDungeonFinishUnlocksSuccessorByFinishTimes(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 51062
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	// 配置前置链：130602 的 DungeonID 即前置关 130601，130603 同理指向 130602
	//
	// Config predecessor chain: the DungeonID of 130602 is its predecessor 130601, and 130603 likewise names 130602
	if def, ok := h.engine.tables.Dungeons[130602]; !ok || def.DungeonID != 130601 {
		t.Fatalf("130602 should name predecessor 130601, got %+v ok=%v", def, ok)
	}
	if def, ok := h.engine.tables.Dungeons[130601]; !ok || def.DungeonID != 0 {
		t.Fatalf("130601 should have no predecessor, got %+v ok=%v", def, ok)
	}

	issue51GrantBalance(t, h, pid, 10, 30)
	h.engine.registerOnlineSession(pid, peer.sess)
	rsp := issue51EnterDungeon(t, h, peer, 1, 130601)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")

	// 通关前 1334 查询 130601 的 finishTimes 为零，后继副本仍锁定
	//
	// Before the clear, a 1334 query reports finishTimes 0 for 130601 and the successor stays locked
	h.engine.handleDungeonView(peer.sess, requestPacket(t, h, 1333, 2, map[string]any{"dungeon_id": uint32(130601)}))
	viewRsp := readFrameWant(t, h, peer, 1334)
	r2WorldWantStatus(t, viewRsp, "StatusCode_OK")
	if dd, _ := viewRsp["dungeon_data"].(map[string]any); dd == nil || readUint32Field(dd, "finishTimes") != 0 {
		t.Fatalf("pre-clear 1334 should report finishTimes 0, got %v", viewRsp["dungeon_data"])
	}

	h.engine.handleDungeonFinish(peer.sess, requestPacket(t, h, 1339, 3, map[string]any{}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1340), "StatusCode_OK")

	// 1340 结算后 1334 查询同一副本应带通关次数与最近通关时间，130602 本身仍未通关
	//
	// After the 1340 settlement, a 1334 query on the same dungeon carries the clear count and last-clear time, while 130602 itself remains uncleared
	h.engine.handleDungeonView(peer.sess, requestPacket(t, h, 1333, 4, map[string]any{"dungeon_id": uint32(130601)}))
	viewRsp = readFrameWant(t, h, peer, 1334)
	r2WorldWantStatus(t, viewRsp, "StatusCode_OK")
	r2StrictEncodeRoundTrip(t, h, 1334, viewRsp)
	dd, _ := viewRsp["dungeon_data"].(map[string]any)
	if dd == nil || readUint32Field(dd, "finishTimes") != 1 || readInt64Field(dd, "lastFinishTime") <= 0 {
		t.Fatalf("post-clear 1334 should report finishTimes 1 with lastFinishTime, got %v", viewRsp["dungeon_data"])
	}
	h.engine.handleDungeonView(peer.sess, requestPacket(t, h, 1333, 5, map[string]any{"dungeon_id": uint32(130602)}))
	viewRsp = readFrameWant(t, h, peer, 1334)
	if dd, _ := viewRsp["dungeon_data"].(map[string]any); dd == nil || readUint32Field(dd, "finishTimes") != 0 {
		t.Fatalf("130602 itself should stay at finishTimes 0, got %v", viewRsp["dungeon_data"])
	}

	// 退出后 1016 快照仍带 130601 通关进度，客户端重登时据此保持 130602 解锁
	//
	// After exiting, the 1016 snapshot still carries the 130601 clear progress so the client keeps 130602 unlocked across relogins
	h.engine.handleDungeonExit(peer.sess, requestPacket(t, h, 1337, 6, map[string]any{"isForceExit": true}))
	r2WorldWantStatus(t, readFrameWant(t, h, peer, 1338), "StatusCode_OK")
	snap := readFrameWant(t, h, peer, 1016)
	entry := dungeonFinishEntryFromSnapshot(t, snap, 130601)
	if got := readUint32Field(entry, "finishTimes"); got != 1 {
		t.Fatalf("relogin snapshot dungeon 130601 finishTimes = %d, want 1", got)
	}
	st := h.engine.loadWorldState(pid)
	if st.DungeonFinishCounts[130601] != 1 || st.DungeonFinishCounts[130602] != 0 {
		t.Fatalf("persisted clear counts should be 130601=1 and 130602=0, got %v", st.DungeonFinishCounts)
	}
}

// TestDungeonSweepRecordsFinishProgress 验证扫荡同样登记通关进度，使快照中的 finishTimes 解锁后继副本
//
// TestDungeonSweepRecordsFinishProgress verifies that sweeping records the same clear progress so finishTimes in snapshots unlocks the successor dungeon
func TestDungeonSweepRecordsFinishProgress(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 51063
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	issue51GrantBalance(t, h, pid, 10, 30)
	h.engine.registerOnlineSession(pid, peer.sess)
	rsp := issue51EnterDungeon(t, h, peer, 1, 130601)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")

	h.engine.handleDungeonSweep(peer.sess, requestPacket(t, h, 1353, 2, map[string]any{"dungeon_id": uint32(130601)}))
	// 扫荡扣体力的 1400 通知排在 1354 之前，读帧时跳过通知只取回包
	//
	// The 1400 notice for the sweep stamina deduction precedes 1354, so reply reads skip notices
	sweepRsp, _ := issue51ReadUntil(t, h, peer, 1354)
	r2WorldWantStatus(t, sweepRsp, "StatusCode_OK")
	st := h.engine.loadWorldState(pid)
	if st.DungeonFinishCounts[130601] != 1 || st.DungeonLastFinishTimes[130601] <= 0 {
		t.Fatalf("sweep should persist one clear for 130601, got counts=%v last=%v", st.DungeonFinishCounts, st.DungeonLastFinishTimes)
	}
	if st.ActiveDungeonID != 0 {
		t.Fatalf("sweep should clear the active dungeon, got %d", st.ActiveDungeonID)
	}
	entry := map[string]any(nil)
	for _, one := range h.engine.worldInteract.buildWorldDungeonSnapshot(h.engine, pid) {
		if readUint32Field(one, "dungeonId") == 130601 {
			entry = one
		}
	}
	if entry == nil || readUint32Field(entry, "finishTimes") != 1 {
		t.Fatalf("snapshot after sweep should report 130601 finishTimes 1, got %v", entry)
	}
}
