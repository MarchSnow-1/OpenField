// 本文件验证旧存档的宝箱时间戳与拾取账本迁移，避免历史箱子二次发奖
// 测试数据使用 example 通用占位值，时间戳按官服毫秒与旧版秒级两种形态注入
//
// This file verifies migration of treasure timestamps and pickup keys from older archives so historical boxes cannot grant twice
// Fixtures use generic example values and inject both official millisecond and legacy second-level timestamps
package game

import (
	"testing"
)

// issue8SeedLegacyBox 写入一份旧格式存档：场景账本、刷新时间以及可选的旧拾取键
//
// issue8SeedLegacyBox writes one legacy archive with a scene ledger, a refresh time, and an optional old pickup key
func issue8SeedLegacyBox(t *testing.T, h *worldTestHarness, pid uint32, refreshTime int64, oldPickKey string) {
	t.Helper()
	r2WorldSavePlayer(t, h, pid)

	ext := h.engine.loadWorldExt(pid)
	ext.SceneOpenedBoxes["1003:1"] = true
	ext.SceneBoxRefreshTimes["1003:1"] = refreshTime
	h.engine.saveWorldExt(pid, ext)

	ws := h.engine.loadWorldState(pid)
	if oldPickKey != "" {
		ws.ClaimedBoxes[oldPickKey] = true
	}
	h.engine.saveWorldState(pid, ws)
}

// issue8LegacyPickupStatus 发送一次 1747 并返回状态与货币余额变化
// 无真实池的种子箱改走预览推导场景池（货币 101），故以 101 计量代替旧最小池的道具 1
//
// issue8LegacyPickupStatus sends one 1747 pickup and returns its status and currency balance delta
// Seed boxes without a real pool now grant through the preview-derived scene pool (currency 101), so delta is measured on 101 instead of the old smallest-pool item 1
func issue8LegacyPickupStatus(t *testing.T, h *worldTestHarness, p *worldTestPeer, pid uint32) (string, int64) {
	t.Helper()
	before := r2WorldBalance(t, h, pid, uint32(101))
	h.engine.handleTreasureBoxPickup(p.sess, requestPacket(t, h, 1747, 1, map[string]any{
		"boxType": "TREASURE_BOX_TYPE_STATIC", "boxIndex": uint32(1), "pickIndex": int32(-1), "loc_type": "TreasureBoxLocType_SCENE",
	}))
	rsp := readFrameWant(t, h, p, 1748)
	status, _ := rsp["status"].(string)
	return status, r2WorldBalance(t, h, pid, uint32(101)) - before
}

// TestIssue8LegacySecondsBoxMigrated 验证秒级旧箱在读取时归一并补登记拾取账本，不会二次发货
//
// TestIssue8LegacySecondsBoxMigrated verifies that a second-level legacy box is normalized on read and gets a pickup key without another grant
func TestIssue8LegacySecondsBoxMigrated(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10551
	issue8SeedLegacyBox(t, h, pid, 1796472460, "")

	// 第一次读取触发归一，第二次读取验证幂等
	// The first read triggers migration and the second verifies idempotence
	h.engine.loadWorldExt(pid)
	h.engine.loadWorldExt(pid)
	ext := h.engine.loadWorldExt(pid)
	if got := ext.SceneBoxRefreshTimes["1003:1"]; got < 1_000_000_000_000 {
		t.Fatalf("legacy refresh time = %d, want milliseconds", got)
	}
	ws := h.engine.loadWorldState(pid)
	if !ws.ClaimedBoxes["pick:1003:1"] {
		t.Fatalf("legacy box missing box-scoped pickup key: %+v", ws.ClaimedBoxes)
	}

	peer := newWorldTestPeer(t, h, 6, pid, 1003, 1)
	status, delta := issue8LegacyPickupStatus(t, h, peer, pid)
	if status != "StatusCode_REPEAT_GET_REWARD" || delta != 0 {
		t.Fatalf("legacy pickup status = %s, delta = %d, want REPEAT_GET_REWARD and 0", status, delta)
	}
}

// TestIssue8LegacyPickKeyMigrated 验证带旧六段拾取键的箱子同样补登记且不二次发货
//
// TestIssue8LegacyPickKeyMigrated verifies that a box with a legacy six-part pickup key is also migrated without another grant
func TestIssue8LegacyPickKeyMigrated(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10552
	issue8SeedLegacyBox(t, h, pid, 1796472492, "pick:1003::1::-1")

	h.engine.loadWorldExt(pid)
	ws := h.engine.loadWorldState(pid)
	if !ws.ClaimedBoxes["pick:1003:1"] {
		t.Fatalf("legacy six-part key was not migrated: %+v", ws.ClaimedBoxes)
	}

	peer := newWorldTestPeer(t, h, 7, pid, 1003, 1)
	status, delta := issue8LegacyPickupStatus(t, h, peer, pid)
	if status != "StatusCode_REPEAT_GET_REWARD" || delta != 0 {
		t.Fatalf("legacy pickup status = %s, delta = %d, want REPEAT_GET_REWARD and 0", status, delta)
	}
}

// TestIssue8MillisecondBoxNotMigrated 验证毫秒级新箱不会被迁移逻辑占掉拾取账本
//
// TestIssue8MillisecondBoxNotMigrated verifies that a millisecond-era box is not blocked by legacy migration
func TestIssue8MillisecondBoxNotMigrated(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10553
	issue8SeedLegacyBox(t, h, pid, 1796472492000, "")

	h.engine.loadWorldExt(pid)
	ws := h.engine.loadWorldState(pid)
	if ws.ClaimedBoxes["pick:1003:1"] {
		t.Fatalf("millisecond box pickup key was wrongly migrated: %+v", ws.ClaimedBoxes)
	}

	peer := newWorldTestPeer(t, h, 8, pid, 1003, 1)
	status, delta := issue8LegacyPickupStatus(t, h, peer, pid)
	if status != "StatusCode_OK" {
		t.Fatalf("new box pickup status = %s, want OK", status)
	}
	if delta <= 0 {
		t.Fatalf("new box pickup credited %d, want positive", delta)
	}
}
