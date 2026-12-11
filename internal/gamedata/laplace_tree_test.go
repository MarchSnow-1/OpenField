// 本文件验证星云树节点奖励的复合键查表与扁平行构建结果
//
// This file verifies composite-key lookups and the flat-row build result for Astral Key node rewards
package gamedata

import "testing"

func TestLaplaceTreeNodesLookup(t *testing.T) {
	t.Parallel()
	tables := Empty()
	tables.LaplaceTreeNodes = map[LaplaceTreeNode][]RewardItem{
		{Page: 1, Box: 1}: {{ItemID: 1002001, Count: 1}},
		{Page: 1, Box: 2}: {{ItemID: 100000016, Count: 1}, {ItemID: 100000017, Count: 2}},
	}

	cases := []struct {
		name string
		key  LaplaceTreeNode
		want []RewardItem
	}{
		{"single_entry", LaplaceTreeNode{Page: 1, Box: 1}, []RewardItem{{ItemID: 1002001, Count: 1}}},
		{"multiple_entries", LaplaceTreeNode{Page: 1, Box: 2}, []RewardItem{{ItemID: 100000016, Count: 1}, {ItemID: 100000017, Count: 2}}},
		{"missing_key", LaplaceTreeNode{Page: 1, Box: 3}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tables.LaplaceTreeNodes[tc.key]
			if len(got) != len(tc.want) {
				t.Fatalf("key %+v: expected %d rewards, got %d", tc.key, len(tc.want), len(got))
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("key %+v: reward %d expected %+v, got %+v", tc.key, i, tc.want[i], got[i])
				}
			}
		})
	}
}

func TestBuildLaplaceTreeNodes(t *testing.T) {
	t.Parallel()
	tables := Empty()
	tables.buildLaplaceTreeNodes()
	if len(tables.LaplaceTreeNodes) == 0 {
		t.Fatal("expected the flat reward rows to fill the index")
	}
	if len(laplaceTreeRewardRows) != 204 {
		t.Fatalf("expected 204 final reward rows, got %d", len(laplaceTreeRewardRows))
	}
	if len(tables.LaplaceTreeNodes) != 195 {
		t.Fatalf("expected 195 nodes with rewards, got %d", len(tables.LaplaceTreeNodes))
	}

	total := 0
	for key, items := range tables.LaplaceTreeNodes {
		if key.Page == 0 || key.Box == 0 {
			t.Fatalf("unexpected zero key component: %+v", key)
		}
		for i, item := range items {
			if item.ItemID == 0 || item.Count == 0 {
				t.Fatalf("key %+v: invalid reward %+v", key, item)
			}
			if i > 0 && items[i-1].ItemID >= item.ItemID {
				t.Fatalf("key %+v: rewards are not sorted by ItemID", key)
			}
			total++
		}
	}
	if total != len(laplaceTreeRewardRows) {
		t.Fatalf("expected %d rewards in the index, got %d", len(laplaceTreeRewardRows), total)
	}

	tables.buildLaplaceTreeNodes()
	rebuilt := 0
	for _, items := range tables.LaplaceTreeNodes {
		rebuilt += len(items)
	}
	if rebuilt != total {
		t.Fatalf("repeated build expected %d rewards, got %d", total, rebuilt)
	}
}

func TestLaplaceTreeNodesWithoutRewards(t *testing.T) {
	t.Parallel()
	tables := Empty()
	tables.buildLaplaceTreeNodes()
	missing := []LaplaceTreeNode{
		{Page: 2, Box: 2},
		{Page: 4, Box: 38},
		{Page: 4, Box: 39},
		{Page: 4, Box: 40},
	}
	for _, key := range missing {
		if got := tables.LaplaceTreeNodes[key]; len(got) != 0 {
			t.Fatalf("key %+v expected no rewards, got %+v", key, got)
		}
	}
}
