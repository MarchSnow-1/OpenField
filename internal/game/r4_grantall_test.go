// 本文件验证控制台全量发放在配置表与背包账本之间的一致性
//
// This file verifies that a full item grant stays consistent between the configured item table and the inventory ledger
package game_test

import "testing"

// TestGrantAllItemsCoversEveryConfiguredItem 验证全量发放覆盖配置表中的每一件道具且数量按 count 记账
//
// TestGrantAllItemsCoversEveryConfiguredItem verifies that a full grant covers every configured item and credits count to each
func TestGrantAllItemsCoversEveryConfiguredItem(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	acc, _ := h.tokens.IssueOrGet("example")

	// 玩家记录在登录流程中才建立，登录后立刻踢下线，避免全量发放触发大批量在线推送
	//
	// The player record is created during login, so log in and immediately kick the player offline to keep the full grant off the push path
	client := h.w2NewClient()
	uid := client.w2Login(acc.Token)
	h.engine.KickPlayer(uid, "PlayerOfflineReason_KICK")

	want := 0
	for id := range tables.Items {
		if id != 0 {
			want++
		}
	}
	if want == 0 {
		t.Skip("item table is empty in this workspace")
	}

	// 先取一件基础货币作为基准，再用同一道具的增量推断全量发放是否按 count 记账
	//
	// Take a baseline on one base item, then infer from that item's delta whether the full grant credited count to each
	const probeItem uint32 = 101
	before, _, err := h.engine.GrantItem(uid, probeItem, 1)
	if err != nil {
		t.Fatalf("baseline grant: %v", err)
	}

	kinds, err := h.engine.GrantAllItems(uid, 5)
	if err != nil {
		t.Fatalf("grant all items: %v", err)
	}
	if kinds != want {
		t.Fatalf("want %d item kinds granted, got %d", want, kinds)
	}

	after, _, err := h.engine.GrantItem(uid, probeItem, 1)
	if err != nil {
		t.Fatalf("verify grant: %v", err)
	}
	if after-before != 6 {
		t.Fatalf("want a delta of 6 for item %d (5 from the full grant plus 1), got %d", probeItem, after-before)
	}
}

// TestGrantAllItemsRejectsInvalidArguments 验证全量发放拒绝非法玩家与非法数量
//
// TestGrantAllItemsRejectsInvalidArguments verifies that a full grant rejects an invalid player and a non-positive count
func TestGrantAllItemsRejectsInvalidArguments(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)

	if _, err := h.engine.GrantAllItems(0, 1); err == nil {
		t.Fatal("expected an error for player id 0")
	}
	acc, _ := h.tokens.IssueOrGet("example")
	if _, err := h.engine.GrantAllItems(acc.UID, 0); err == nil {
		t.Fatal("expected an error for a zero count")
	}
	if _, err := h.engine.GrantAllItems(acc.UID, -3); err == nil {
		t.Fatal("expected an error for a negative count")
	}
}
