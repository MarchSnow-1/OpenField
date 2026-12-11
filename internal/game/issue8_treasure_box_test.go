// 本文件回归 issue #8：场景宝箱开箱后必须在 1016 快照回显 Open，且相同场景内索引不能跨场景串状态
// 测试只使用 example 通用占位账号，场景与索引取自当前工作树的客户端种子
//
// This file covers issue #8: an opened scene box must be reported as Open in the 1016 snapshot and the same scene-local index must not leak across scenes
// Tests only use generic example accounts, while scene IDs and indices come from the client seeds in the working tree
package game

import "testing"

// issue8OpenBox 发送一条 1745 开箱请求并读取 1746 回包
//
// issue8OpenBox sends one 1745 open request and reads the 1746 response
func issue8OpenBox(t *testing.T, h *worldTestHarness, p *worldTestPeer, packetID, index uint32) map[string]any {
	t.Helper()
	body := map[string]any{
		"boxType":          "TREASURE_BOX_TYPE_STATIC",
		"treasureBoxIndex": index,
		"loc_type":         "TreasureBoxLocType_SCENE",
	}
	h.engine.handleTreasureBoxOpen(p.sess, requestPacket(t, h, 1745, packetID, body))
	return readFrameWant(t, h, p, 1746)
}

// issue8BoxEntry 从 1016 快照里按场景内索引读取宝箱条目，未找到时返回 nil
//
// issue8BoxEntry reads one box entry from a 1016 snapshot by scene-local index, returning nil when absent
func issue8BoxEntry(t *testing.T, snapshot map[string]any, index uint32) map[string]any {
	t.Helper()
	boxes, ok := snapshot["treasureBoxes"].([]map[string]any)
	if !ok {
		t.Fatalf("1016 treasureBoxes missing: %v", snapshot["treasureBoxes"])
	}
	for _, box := range boxes {
		if readUint32Field(box, "index") == index {
			return box
		}
	}
	return nil
}

// issue8BoxState 从宝箱条目里读取状态，未找到条目时返回空串
//
// issue8BoxState reads the state from one box entry, returning an empty string when the entry is absent
func issue8BoxState(t *testing.T, snapshot map[string]any, index uint32) string {
	t.Helper()
	entry := issue8BoxEntry(t, snapshot, index)
	if entry == nil {
		return ""
	}
	state, _ := entry["state"].(string)
	return state
}

// TestIssue8OpenedBoxStateRoundTripAndSceneIsolation 验证开箱回显、重复拒绝与跨场景隔离
// 场景 1003 的 index 1 开过后回显 Open，再次开箱仍回 REPEAT_GET_REWARD
// 场景 1 的 index 1 起初未开，随后在同一玩家另一场景开箱成功且只影响本场景
//
// TestIssue8OpenedBoxStateRoundTripAndSceneIsolation verifies open state round trip, replay rejection, and cross-scene isolation
// Scene 1003 index 1 reports Open after opening while a replay still returns REPEAT_GET_REWARD
// Scene 1 index 1 starts closed and a later open in another scene succeeds without changing the first scene
func TestIssue8OpenedBoxStateRoundTripAndSceneIsolation(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10081

	peerA := newWorldTestPeer(t, h, 1, pid, 1003, 1)
	if rsp := issue8OpenBox(t, h, peerA, 1, 1); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("first open status = %v, want OK: %+v", rsp["status"], rsp)
	}
	snapshotA := h.manager.BuildSceneDataSnapshot(h.engine, peerA.sess, 1003, 1, nil, nil)
	if state := issue8BoxState(t, snapshotA, 1); state != "TreasureBoxState_Open" {
		t.Fatalf("1016 box state after open = %q, want Open", state)
	}
	openedEntry := issue8BoxEntry(t, snapshotA, 1)
	if _, ok := openedEntry["rewards"]; ok {
		t.Fatalf("opened box must not carry rewards in 1016: %+v", openedEntry)
	}
	if refresh, ok := openedEntry["nextRefreshTime"].(int64); !ok || refresh < 1_000_000_000_000 {
		t.Fatalf("opened box nextRefreshTime = %v, want millisecond int64", openedEntry["nextRefreshTime"])
	}

	if rsp := issue8OpenBox(t, h, peerA, 2, 1); rsp["status"] != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replay status = %v, want REPEAT_GET_REWARD: %+v", rsp["status"], rsp)
	}

	peerB := newWorldTestPeer(t, h, 2, pid, 1, 1)
	snapshotB := h.manager.BuildSceneDataSnapshot(h.engine, peerB.sess, 1, 1, nil, nil)
	if state := issue8BoxState(t, snapshotB, 1); state != "" {
		t.Fatalf("scene 1 box state before open = %q, want empty", state)
	}
	closedEntry := issue8BoxEntry(t, snapshotB, 1)
	for _, key := range []string{"state", "rewards", "nextRefreshTime"} {
		if _, ok := closedEntry[key]; ok {
			t.Fatalf("unopened box must omit %s in 1016: %+v", key, closedEntry)
		}
	}
	if rsp := issue8OpenBox(t, h, peerB, 3, 1); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("scene 1 open status = %v, want OK: %+v", rsp["status"], rsp)
	}

	snapshotB = h.manager.BuildSceneDataSnapshot(h.engine, peerB.sess, 1, 1, nil, nil)
	if state := issue8BoxState(t, snapshotB, 1); state != "TreasureBoxState_Open" {
		t.Fatalf("scene 1 box state after open = %q, want Open", state)
	}
	snapshotA = h.manager.BuildSceneDataSnapshot(h.engine, peerA.sess, 1003, 1, nil, nil)
	if state := issue8BoxState(t, snapshotA, 1); state != "TreasureBoxState_Open" {
		t.Fatalf("scene 1003 box state after scene switch = %q, want Open", state)
	}

	ext := h.engine.loadWorldExt(pid)
	if !ext.SceneOpenedBoxes["1003:1"] || !ext.SceneOpenedBoxes["1:1"] {
		t.Fatalf("scene box ledger missing composite keys: %+v", ext.SceneOpenedBoxes)
	}
	if len(ext.TreasureRewards) != 0 {
		t.Fatalf("scene boxes must not be written into the illustration ledger: %+v", ext.TreasureRewards)
	}
}

// TestIssue8PickupRequiresOpenAndIgnoresPickIndex 验证未开箱不能拾取、同一箱换 pickIndex 也只发一次
// 客户端可能跳过 1745 或用不同 pickIndex 重放 1747，服务端必须按箱子粒度守注入包
//
// TestIssue8PickupRequiresOpenAndIgnoresPickIndex verifies that an unopened box cannot be picked and one box grants once regardless of pickIndex
// A modified client may skip 1745 or replay 1747 with different indices, so the server must guard the grant at box granularity
func TestIssue8PickupRequiresOpenAndIgnoresPickIndex(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10083
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 5, pid, 1003, 1)

	sendPickup := func(packetID uint32, pickIndex int32) map[string]any {
		h.engine.handleTreasureBoxPickup(peer.sess, requestPacket(t, h, 1747, packetID, map[string]any{
			"boxType": "TREASURE_BOX_TYPE_STATIC", "boxIndex": uint32(1), "pickIndex": pickIndex, "loc_type": "TreasureBoxLocType_SCENE",
		}))
		return readFrameWant(t, h, peer, 1748)
	}

	// 场景 1003 的种子箱 153002 无真实可达奖励池，拾取改走预览推导场景池（货币 101），故以 101 计量到账
	//
	// The scene 1003 seed box 153002 has no reachable real pool, so pickup grants through the preview-derived scene pool (currency 101) and deltas are measured on 101
	before := r2WorldBalance(t, h, pid, 101)
	if rsp := sendPickup(1, -1); rsp["status"] != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("unopened pickup status = %v, want REPEAT_GET_REWARD: %+v", rsp["status"], rsp)
	}
	if got := r2WorldBalance(t, h, pid, 101) - before; got != 0 {
		t.Fatalf("unopened pickup credited %d of item 101", got)
	}

	if rsp := issue8OpenBox(t, h, peer, 2, 1); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("open status = %v, want OK: %+v", rsp["status"], rsp)
	}
	if rsp := sendPickup(3, -1); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("first pickup status = %v, want OK: %+v", rsp["status"], rsp)
	}
	afterFirst := r2WorldBalance(t, h, pid, 101) - before
	if afterFirst <= 0 {
		t.Fatalf("first pickup credited %d of item 101, want positive", afterFirst)
	}
	if rsp := sendPickup(4, 0); rsp["status"] != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed pickup status = %v, want REPEAT_GET_REWARD: %+v", rsp["status"], rsp)
	}
	if got := r2WorldBalance(t, h, pid, 101) - before - afterFirst; got != 0 {
		t.Fatalf("replayed pickup credited %d extra of item 101", got)
	}
}

// TestIssue8LegacyTreasureRewardsIgnored 验证旧 TreasureRewards[BoxID] 不再参与场景宝箱回显
// 图鉴账本保留自身用途，但跨场景串状态风险要求快照只认场景账本
//
// TestIssue8LegacyTreasureRewardsIgnored verifies that legacy TreasureRewards[BoxID] no longer feeds the scene box snapshot
// The illustration ledger keeps its own purpose, while the snapshot only trusts the scene ledger to avoid cross-scene leakage
func TestIssue8LegacyTreasureRewardsIgnored(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10082
	peer := newWorldTestPeer(t, h, 3, pid, 1003, 1)

	ext := h.engine.loadWorldExt(pid)
	ext.TreasureRewards[153001] = true
	h.engine.saveWorldExt(pid, ext)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 1003, 1, nil, nil)
	if state := issue8BoxState(t, snapshot, 0); state != "" {
		t.Fatalf("legacy box state = %q, want empty", state)
	}
}
