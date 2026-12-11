// 本文件验证祈愿树主表时间窗、根节点种子与 2587 配置校验的服务端行为
// 时间窗只决定服务端下发与兑换校验；客户端历史树不可见属于其本地配置过滤，不由服务端伪造
// 测试使用外部配置表与 example 通用占位玩家
//
// This file verifies the server-side blessing tree time window, root node seeding, and 2587 config validation
// The time window only governs server notices and unlock checks; hidden historical trees come from client-side config filtering and are not forged here
// Tests use the bundled real tables and generic example players
package game

import (
	"testing"
	"time"

	"openfield/internal/gamedata"
)

// r4WishTreeTables 加载外部祈愿树配置
//
// r4WishTreeTables loads the bundled blessing tree configuration
func r4WishTreeTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	tables := sharedClientTables(t)
	return tables
}

// TestR4BlessTreeConfigUsesMainSheetAndTimeWindow 验证主表 38 行、时间窗筛选与真实根节点价格
//
// TestR4BlessTreeConfigUsesMainSheetAndTimeWindow verifies 38 main sheet rows, time window filtering, and real root costs
func TestR4BlessTreeConfigUsesMainSheetAndTimeWindow(t *testing.T) {
	t.Parallel()
	tables := r4WishTreeTables(t)
	if len(tables.BlessTrees) != 38 || len(tables.BlessTreeIDs) != 38 {
		t.Fatalf("expected 38 main sheet trees, got trees=%d ids=%d", len(tables.BlessTrees), len(tables.BlessTreeIDs))
	}
	now := time.Date(2026, 11, 29, 22, 14, 0, 0, time.Local)
	openIDs := make([]uint32, 0, 1)
	for _, id := range tables.BlessTreeIDs {
		if blessTreeOpen(tables.BlessTrees[id], now) {
			openIDs = append(openIDs, id)
		}
	}
	if len(openIDs) != 1 || openIDs[0] != 118 {
		t.Fatalf("expected only tree 118 open at %s, got %v", now, openIDs)
	}
	def := tables.BlessTrees[118]
	if len(def.RootBoxIDs) != 1 || def.RootBoxIDs[0] != 11 {
		t.Fatalf("tree 118 root nodes should be [11], got %v", def.RootBoxIDs)
	}
	node := tables.BlessTreeNodes[def.InfoID][11]
	if node.CostItemID != 125 || node.CostCount != 10 || node.RewardItemID != 102 || node.RewardItemCount != 100 {
		t.Fatalf("tree 118 root uses real config, got %+v", node)
	}
}

// TestR4BlessTreeNoticeSeedsOnlyOpenRoots 验证 2584 快照仅为开放树补根节点，关闭后不再下发
//
// TestR4BlessTreeNoticeSeedsOnlyOpenRoots verifies the 2584 notice seeds roots only for open trees and drops them after closing
func TestR4BlessTreeNoticeSeedsOnlyOpenRoots(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4WishTreeTables(t))
	const pid uint32 = 10118
	now := time.Date(2026, 11, 29, 22, 14, 0, 0, time.Local)

	first := h.engine.blessTreeNoticeState(pid, now)
	if len(first) != 1 {
		t.Fatalf("expected one open tree in notice, got %v", first)
	}
	entry, ok := first["118"].(map[string]any)
	if !ok {
		t.Fatalf("notice missing tree 118 entry: %v", first)
	}
	ids, ok := entry["treeIds"].([]uint32)
	if !ok || len(ids) != 1 || ids[0] != 11 {
		t.Fatalf("tree 118 should seed root 11 once, got %v", entry)
	}

	second := h.engine.blessTreeNoticeState(pid, now)
	if len(second["118"].(map[string]any)["treeIds"].([]uint32)) != 1 {
		t.Fatalf("repeated snapshot duplicated the root: %v", second)
	}
	closed := h.engine.blessTreeNoticeState(pid, time.Date(2030, 1, 1, 0, 0, 0, 0, time.Local))
	if len(closed) != 0 {
		t.Fatalf("closed trees must not be sent after the time window: %v", closed)
	}
}

// TestR4BlessTreeUnlockRejectsMissingOrClosedConfig 验证 2587 对查不到配置、过期时间窗与伪造节点一律拒绝
//
// TestR4BlessTreeUnlockRejectsMissingOrClosedConfig verifies 2587 rejects missing configs, closed windows, and forged nodes
func TestR4BlessTreeUnlockRejectsMissingOrClosedConfig(t *testing.T) {
	t.Parallel()
	tables := r4WishTreeTables(t)
	now := time.Date(2026, 11, 29, 22, 14, 0, 0, time.Local)
	_, node, ok := blessTreeUnlockNode(tables, 118, 11)
	if !ok || node.CostItemID != 125 || node.CostCount != 10 {
		t.Fatalf("configured root should resolve to real cost, got %+v ok=%t", node, ok)
	}
	for _, tc := range []struct{ defID, treeID uint32 }{
		{999999, 11},
		{118, 999999},
	} {
		if _, _, ok := blessTreeUnlockNode(tables, tc.defID, tc.treeID); ok {
			t.Fatalf("unlock(%d,%d) should be rejected for missing config", tc.defID, tc.treeID)
		}
	}
	if blessTreeOpen(tables.BlessTrees[101], now) {
		t.Fatalf("closed tree 101 must fail the time window check")
	}
}

// TestR4BlessTreeReqSeedsConfiguredRoot 验证 2585 按真实配置种下开放树的根节点
//
// TestR4BlessTreeReqSeedsConfiguredRoot verifies 2585 seeds the configured root of an open tree
func TestR4BlessTreeReqSeedsConfiguredRoot(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4WishTreeTables(t))
	peer := newWorldTestPeer(t, h, 4, 10119, 9999, 1)

	h.engine.handleBlessTree(peer.sess, requestPacket(t, h, 2585, 1, map[string]any{"defId": uint32(118)}))
	rsp := readFrameWant(t, h, peer, 2586)
	tress, ok := rsp["tress"].(map[string]any)
	if !ok {
		t.Fatalf("2586 missing tress: %v", rsp)
	}
	ids, ok := tress["treeIds"].([]any)
	if !ok || len(ids) != 1 || ids[0] != float64(11) {
		t.Fatalf("2585 should seed exactly root 11, got %v", tress)
	}
}

// TestR4BlessTreeUnlockMissingConfigGrantsNothing 验证 2587 查不到配置时拒绝且不发硬编码奖励
//
// TestR4BlessTreeUnlockMissingConfigGrantsNothing verifies 2587 rejects missing configs and grants no hardcoded fallback reward
func TestR4BlessTreeUnlockMissingConfigGrantsNothing(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(r4WishTreeTables(t))
	const pid uint32 = 10120
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 5, pid, 9999, 1)

	h.engine.handleBlessTreeUnlock(peer.sess, requestPacket(t, h, 2587, 1, map[string]any{
		"defId": uint32(999999), "treeId": uint32(11),
	}))
	rsp := readFrameWant(t, h, peer, 2588)
	r4WishTreeWantStatus(t, rsp, "StatusCode_BAD_REQ")
	if rewards, ok := rsp["rewards"].([]any); ok && len(rewards) > 0 {
		t.Fatalf("missing config must not grant rewards: %v", rsp)
	}
	if got := r2WorldBalance(t, h, pid, 102); got != 0 {
		t.Fatalf("missing config minted fallback item 102: %d", got)
	}
}

// TestR4BlessTreeUnlockChecksWindowBeforeSpending 验证过期树的 2587 不扣祈愿石也不发奖
//
// TestR4BlessTreeUnlockChecksWindowBeforeSpending verifies a closed tree 2587 spends no blessing stones and grants nothing
func TestR4BlessTreeUnlockChecksWindowBeforeSpending(t *testing.T) {
	t.Parallel()
	tables := r4WishTreeTables(t)
	h := newWorldTestHarness(t)
	h.engine.SetTables(tables)
	const pid uint32 = 10121
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 6, pid, 9999, 1)
	node := tables.BlessTreeNodes[101][21]
	if _, _, err := h.engine.GrantItem(pid, node.CostItemID, int64(node.CostCount)); err != nil {
		t.Fatalf("fund cost item: %v", err)
	}

	h.engine.handleBlessTreeUnlock(peer.sess, requestPacket(t, h, 2587, 1, map[string]any{
		"defId": uint32(101), "treeId": uint32(21),
	}))
	rsp := readFrameWant(t, h, peer, 2588)
	r4WishTreeWantStatus(t, rsp, "StatusCode_BAD_REQ")
	if got := r2WorldBalance(t, h, pid, node.CostItemID); got != int64(node.CostCount) {
		t.Fatalf("closed tree spent cost item: remaining %d", got)
	}
	if rewards, ok := rsp["rewards"].([]any); ok && len(rewards) > 0 {
		t.Fatalf("closed tree must not grant rewards: %v", rsp)
	}
}

// TestR4BlessTreeUnlockSpendsConfiguredCurrency 验证开放树 2587 按配置扣 125 并发真实奖励
//
// TestR4BlessTreeUnlockSpendsConfiguredCurrency verifies an open tree 2587 spends configured item 125 and grants the real reward
func TestR4BlessTreeUnlockSpendsConfiguredCurrency(t *testing.T) {
	t.Parallel()
	tables := r4WishTreeTables(t)
	h := newWorldTestHarness(t)
	h.engine.SetTables(tables)
	const pid uint32 = 10122
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 7, pid, 9999, 1)
	node := tables.BlessTreeNodes[118][20]
	if _, _, err := h.engine.GrantItem(pid, node.CostItemID, int64(node.CostCount)); err != nil {
		t.Fatalf("fund cost item: %v", err)
	}

	h.engine.handleBlessTreeUnlock(peer.sess, requestPacket(t, h, 2587, 1, map[string]any{
		"defId": uint32(118), "treeId": uint32(20),
	}))
	rsp := readFrameWant(t, h, peer, 2588)
	r4WishTreeWantStatus(t, rsp, "StatusCode_OK")
	if node.CostItemID != 125 {
		t.Fatalf("tree 118 node 20 should cost blessing stones, got %d", node.CostItemID)
	}
	if got := r2WorldBalance(t, h, pid, 125); got != 0 {
		t.Fatalf("blessing stones were not deducted: remaining %d", got)
	}
	if got := r2WorldBalance(t, h, pid, node.RewardItemID); got != int64(node.RewardItemCount) {
		t.Fatalf("configured reward not granted: item %d balance %d", node.RewardItemID, got)
	}
}

// r4WishTreeWantStatus 断言祈愿树响应状态并打印完整响应体
//
// r4WishTreeWantStatus asserts the blessing tree response status and prints the full body
func r4WishTreeWantStatus(t *testing.T, rsp map[string]any, want string) {
	t.Helper()
	if got, _ := rsp["status"].(string); got != want {
		t.Fatalf("expected status %s, got %v", want, rsp)
	}
}
