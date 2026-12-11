// 本文件验证星云树无奖励节点的激活路径，确认空索引不影响回包且不发道具
//
// This file verifies the activation path for an Astral Key node without rewards, confirming an empty index changes neither the reply nor item grants
package game_test

import (
	"testing"

	"openfield/internal/gamedata"
)

func TestLaplaceTreeNodeWithoutRewardGrantsNothing(t *testing.T) {
	t.Parallel()
	h := newCommerceStoreHarness(t, 507)
	tables := gamedata.Empty()
	tables.BadgeNodes[2] = map[uint32]gamedata.BadgeNodeDef{
		2: {BoxID: 2, CostItemID: 9001, CostCount: 1},
		3: {BoxID: 3, CostItemID: 9001, CostCount: 1},
	}
	tables.LaplaceTreeNodes[gamedata.LaplaceTreeNode{Page: 2, Box: 3}] = []gamedata.RewardItem{{ItemID: 9002, Count: 1}}
	h.e.SetTables(tables)
	c := newMPTestClient(t, h.reg, h.e, 50107, h.pid, "example")

	if _, ok, err := h.e.GrantItem(h.pid, 9001, 3); err != nil || !ok {
		t.Fatalf("grant cost item: ok=%v err=%v", ok, err)
	}
	before := h.itemCount(t, 9001)

	gameDispatch(h.e, c, 1633, map[string]any{"page": 2, "boxId": 2})
	rsp := c.readUntil(1634)
	assertFrameStatus(t, "no-reward badge activation", rsp, "StatusCode_OK")
	items, _ := rsp.body["items"].([]any)
	if len(items) != 0 {
		t.Fatalf("no-reward node must grant no items, got %+v", items)
	}
	if got := h.itemCount(t, 9001); got != before-1 {
		t.Fatalf("cost item count = %d want %d", got, before-1)
	}
	if got := h.itemCount(t, 9002); got != 0 {
		t.Fatalf("no-reward node granted reward item, count = %d", got)
	}
	c.drain()

	gameDispatch(h.e, c, 1633, map[string]any{"page": 2, "boxId": 3})
	rsp = c.readUntil(1634)
	assertFrameStatus(t, "reward badge activation", rsp, "StatusCode_OK")
	items, _ = rsp.body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("reward node expected one item, got %+v", items)
	}
	if got := h.itemCount(t, 9002); got != 1 {
		t.Fatalf("reward item count = %d want 1", got)
	}
}
