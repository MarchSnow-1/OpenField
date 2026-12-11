// 本文件对商店货架序列化、商品池序号解析与无商品配置的购买拒绝做回归测试
// 使用真实静态表与二进制协议会话，核对服务端输出能否逐项映射回 Shop.Pool
//
// This file regression-tests shop shelf serialization, pool index resolution, and rejection of purchases without configured goods
// It uses real static tables and binary protocol sessions to verify that every server output maps back to Shop.Pool
package game_test

import (
	"testing"

	"openfield/internal/gamedata"
)

// TestR4ShopInfoUsesConfiguredPoolEntries 验证 1676 返回全部有效货架且每个池序号都能在权威表中命中
//
// TestR4ShopInfoUsesConfiguredPoolEntries verifies that 1676 returns every valid shelf and that each pool index exists in the authoritative table
func TestR4ShopInfoUsesConfiguredPoolEntries(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2401)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	for _, shopID := range []uint32{10004, 10005, 100, 400} {
		e.OnPacket(c.sess, c.packet(1675, map[string]any{"shopId": shopID}))
		rsp := c.readUntil(1676)
		if statusOf(rsp) != "StatusCode_OK" {
			t.Fatalf("shop=%d status=%q", shopID, statusOf(rsp))
		}
		rawGrids, ok := rsp.body["grids"].([]any)
		if !ok {
			t.Fatalf("shop=%d grids missing: %+v", shopID, rsp.body)
		}
		want := 0
		for _, grid := range tables.ShopGrids[tables.Shops[shopID].GridID] {
			poolID := grid.ShopPoolID
			if grid.FirstBuyShopPool != 0 {
				poolID = grid.FirstBuyShopPool
			}
			if len(tables.ShopPools[poolID]) > 0 {
				want++
			}
		}
		if len(rawGrids) != want {
			t.Fatalf("shop=%d returned %d grids, want %d", shopID, len(rawGrids), want)
		}
		for _, raw := range rawGrids {
			grid := raw.(map[string]any)
			poolID := uint32(grid["poolId"].(float64))
			poolIndex := uint32(grid["poolIndex"].(float64))
			if _, ok := tables.FindShopPoolItem(poolID, poolIndex); !ok {
				t.Fatalf("shop=%d returned missing pool entry pool=%d index=%d", shopID, poolID, poolIndex)
			}
		}
	}
}

// TestR4ShopInfoFallsBackToRealPoolIndex 验证货架序号与池内序号不同时使用池内真实序号而非硬编码一
//
// TestR4ShopInfoFallsBackToRealPoolIndex verifies that a mismatched shelf index uses the real pool index instead of a hard-coded one
func TestR4ShopInfoFallsBackToRealPoolIndex(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2402)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	const exampleShopID = uint32(990004)
	const examplePoolID = uint32(990005)
	shop := tables.Shops[400]
	shop.ID = exampleShopID
	shop.GridID = exampleShopID
	tables.Shops[exampleShopID] = shop
	tables.ShopGrids[exampleShopID] = []gamedata.ShopGridDef{{
		GridID: 7, Index: 7, ShopPoolID: examplePoolID, BuyMaxCount: -1,
	}}
	tables.ShopPools[examplePoolID] = []gamedata.ShopPoolItemDef{{
		ItemID: 108, ItemNum: 1, Index: 3, CurrencyID: 102, Price: 1,
	}}

	e.OnPacket(c.sess, c.packet(1675, map[string]any{"shopId": exampleShopID}))
	rsp := c.readUntil(1676)
	grids := rsp.body["grids"].([]any)
	if len(grids) != 1 {
		t.Fatalf("example shop returned %d grids, want 1", len(grids))
	}
	grid := grids[0].(map[string]any)
	if grid["poolId"].(float64) != float64(examplePoolID) || grid["poolIndex"].(float64) != 3 {
		t.Fatalf("example grid has wrong pool mapping: %+v", grid)
	}
}

// TestR4ShopInfoSkipsMissingPool 验证缺失商品池的货架被跳过而不是输出无效池号
//
// TestR4ShopInfoSkipsMissingPool verifies that a shelf with no pool is skipped instead of exposing an invalid pool ID
func TestR4ShopInfoSkipsMissingPool(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2403)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	const exampleShopID = uint32(990006)
	const examplePoolID = uint32(990007)
	shop := tables.Shops[400]
	shop.ID = exampleShopID
	shop.GridID = exampleShopID
	tables.Shops[exampleShopID] = shop
	tables.ShopGrids[exampleShopID] = []gamedata.ShopGridDef{{
		GridID: 1, Index: 1, ShopPoolID: examplePoolID, BuyMaxCount: -1,
	}}

	e.OnPacket(c.sess, c.packet(1675, map[string]any{"shopId": exampleShopID}))
	rsp := c.readUntil(1676)
	if grids, ok := rsp.body["grids"].([]any); ok && len(grids) != 0 {
		t.Fatalf("missing pool returned %d grids: %+v", len(grids), grids)
	}
}

// TestR4RechargePlaceholderRejected 验证缺少真实商品与货币的占位商品不会零扣费零发货并累计限购
//
// TestR4RechargePlaceholderRejected verifies that a placeholder without goods or currency cannot consume its limit through an empty purchase
func TestR4RechargePlaceholderRejected(t *testing.T) {
	t.Parallel()
	reg, _, e, st := gachaShopSetup(t)
	pid := uint32(2404)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	for _, shopID := range []uint32{10004, 10005} {
		e.OnPacket(c.sess, c.packet(1677, map[string]any{"shopId": shopID, "gridId": 1, "buyTimes": 1}))
		rsp := c.readUntil(1678)
		if statusOf(rsp) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
			t.Fatalf("shop=%d placeholder status=%q, want rejection", shopID, statusOf(rsp))
		}
		raw, err := st.GetArchiveKV(t.Context(), pid, "shop", "buy_counts_json")
		if err != nil && err.Error() != "store: record not found" {
			t.Fatalf("read shop counts: %v", err)
		}
		if raw != "" {
			t.Fatalf("shop=%d rejected purchase wrote counts=%q", shopID, raw)
		}
	}
}

// TestR4ShopPoolLookupUsesConfiguredIndex 验证商品池查找按 Items.Index 匹配且缺失序号返回 false
//
// TestR4ShopPoolLookupUsesConfiguredIndex verifies pool lookup matches Items.Index and reports false for a missing index
func TestR4ShopPoolLookupUsesConfiguredIndex(t *testing.T) {
	t.Parallel()
	tables := gamedata.Empty()
	tables.ShopPools[1] = []gamedata.ShopPoolItemDef{{ItemID: 108, Index: 1}, {ItemID: 109, Index: 9}}
	entry, ok := tables.FindShopPoolItem(1, 9)
	if !ok || entry.ItemID != 109 {
		t.Fatalf("lookup index 9 = %+v, %v", entry, ok)
	}
	if _, ok := tables.FindShopPoolItem(1, 2); ok {
		t.Fatal("missing pool index was accepted")
	}
	if _, ok := tables.FindShopPoolItem(2, 1); ok {
		t.Fatal("missing pool was accepted")
	}
}

// TestR4BlessingTreeRowsAreSeparateFromTargetShops 验证祈愿树表与目标限时商店是两套独立配置
//
// TestR4BlessingTreeRowsAreSeparateFromTargetShops verifies that blessing tree rows and the target limited shops are separate configurations
func TestR4BlessingTreeRowsAreSeparateFromTargetShops(t *testing.T) {
	t.Parallel()
	tables := sharedClientTables(t)
	rows, err := tables.LoadSheet("BlessingTree", "BlessingTree")
	if err != nil {
		t.Fatalf("load BlessingTree.BlessingTree: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("blessing tree table is empty")
	}
	for _, id := range []int32{101, 104, 105, 117} {
		if rows[id] == nil {
			t.Fatalf("blessing tree row %d missing", id)
		}
	}
	if tables.Shops[10004].ShopType == 0 && tables.Shops[10005].ShopType == 0 {
		t.Fatal("target limited shops were not loaded")
	}
}

// TestR4ShopUsesConfiguredDefaultCurrency 验证商品池省略货币时使用 Shop.Info.ItemIDs 的首选货币
//
// TestR4ShopUsesConfiguredDefaultCurrency verifies that a pool without an explicit currency uses the first Shop.Info.ItemIDs currency
func TestR4ShopUsesConfiguredDefaultCurrency(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2405)
	c := seedGachaShopPlayer(t, reg, e, st, pid)
	shopID := uint32(100)
	grid := tables.ShopGrids[tables.Shops[shopID].GridID][0]
	pool := tables.ShopPools[grid.FirstBuyShopPool][0]
	if pool.CurrencyID != 0 {
		t.Fatal("example pool unexpectedly has an explicit currency")
	}
	seedGachaShopBalance(t, e, pid, 108, int64(pool.Price)*2)
	before := gachaShopBalance(t, st, pid, 108)

	e.OnPacket(c.sess, c.packet(1677, map[string]any{"shopId": shopID, "gridId": grid.GridID, "buyTimes": 1}))
	first := c.readUntil(1678)
	if statusOf(first) != "StatusCode_OK" {
		t.Fatalf("default-currency purchase status=%q, want OK", statusOf(first))
	}
	if got := gachaShopBalance(t, st, pid, 108); got != before-int64(pool.Price)+int64(pool.ItemNum) {
		t.Fatalf("default currency balance=%d, want %d", got, before-int64(pool.Price)+int64(pool.ItemNum))
	}
}
