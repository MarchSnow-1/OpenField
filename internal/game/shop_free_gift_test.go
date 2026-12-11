// 本文件回归验证每日免费礼包的免费购买、周期限购、跨日重置、礼包内容发放与旧存档迁移
// 用例使用真实 1.2.0 配置表、临时 SQLite 库、二进制协议会话与可控服务端时钟
//
// This file regression-tests free purchase, per-cycle limits, cross-day reset, gift contents, and legacy archive migration for the daily free gift
// Cases use the real 1.2.0 configuration tables, a temporary SQLite database, binary protocol sessions, and a controllable server clock
package game_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"openfield/internal/game"
	"openfield/internal/gamedata"
)

const (
	dailyFreeGiftShopID = uint32(400)
	dailyFreeGiftGridID = uint32(1)
	dailyFreeGiftItemID = uint32(6020010)
)

// dailyFreeGiftConfig 从真实配置表取出每日免费礼包货架并校验其免费与每日刷新标记
//
// dailyFreeGiftConfig reads the daily free gift grid from the real tables and verifies its free and daily-refresh markers
func dailyFreeGiftConfig(t *testing.T, tables *gamedata.Tables) gamedata.ShopGridDef {
	t.Helper()
	shop, ok := tables.Shops[dailyFreeGiftShopID]
	if !ok {
		t.Fatalf("shop %d missing from loaded tables", dailyFreeGiftShopID)
	}
	var grid gamedata.ShopGridDef
	found := false
	for _, candidate := range tables.ShopGrids[shop.GridID] {
		if candidate.GridID == dailyFreeGiftGridID {
			grid = candidate
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("shop %d grid %d missing from loaded tables", dailyFreeGiftShopID, dailyFreeGiftGridID)
	}
	if grid.RefreshType != 2 || grid.BuyMaxCount != 1 {
		t.Fatalf("daily free gift grid has refreshType=%d buyMaxCount=%d, want 2 and 1", grid.RefreshType, grid.BuyMaxCount)
	}
	entry, ok := tables.FindShopPoolItem(grid.ShopPoolID, 1)
	if !ok {
		t.Fatalf("daily free gift pool %d index 1 missing", grid.ShopPoolID)
	}
	if entry.ItemID != dailyFreeGiftItemID || entry.CurrencyID != 0 || entry.Price != 0 {
		t.Fatalf("daily free gift entry = %+v, want item %d with zero price and no currency", entry, dailyFreeGiftItemID)
	}
	return grid
}

// shopInfoBuyTimes 发送 1675 并返回指定货架在当前服务端周期内的已购次数
//
// shopInfoBuyTimes sends 1675 and returns the purchased count of one grid in the current server cycle
func shopInfoBuyTimes(t *testing.T, c *mpTestClient, e *game.Engine, shopID, gridID uint32) uint64 {
	t.Helper()
	e.OnPacket(c.sess, c.packet(1675, map[string]any{"shopId": shopID}))
	rsp := c.readUntil(1676)
	grids, ok := rsp.body["grids"].([]any)
	if !ok {
		t.Fatalf("1676 grids missing: %+v", rsp.body)
	}
	for _, raw := range grids {
		grid, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		rawGridID, hasGridID := grid["gridId"]
		if !hasGridID {
			t.Fatalf("1676 grid missing gridId: body=%+v grid=%+v", rsp.body, grid)
		}
		if uint32(shopReplyUint(t, rawGridID)) == gridID {
			// protojson 省略零值字段，缺失 buyTimes 按 0 解释
			// protojson omits zero-valued fields, so a missing buyTimes means zero
			if rawBuyTimes, hasBuyTimes := grid["buyTimes"]; hasBuyTimes {
				return shopReplyUint(t, rawBuyTimes)
			}
			return 0
		}
	}
	t.Fatalf("1676 missing shop=%d grid=%d: %+v", shopID, gridID, rsp.body)
	return 0
}

// TestDailyFreeGiftPurchaseAndCrossDayReset 验证免费礼包首次购买发奖、同周期限购与跨日重置
//
// TestDailyFreeGiftPurchaseAndCrossDayReset verifies first-purchase grants, a same-cycle limit, and a cross-day reset for the free gift
func TestDailyFreeGiftPurchaseAndCrossDayReset(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2901)
	c := seedGachaShopPlayer(t, reg, e, st, pid)
	dailyFreeGiftConfig(t, tables)

	dayOne := time.Date(2026, time.December, 7, 12, 0, 0, 0, time.Local)
	e.SetShopClockForTest(dayOne)

	buy := func() mpFrame {
		t.Helper()
		e.OnPacket(c.sess, c.packet(1677, map[string]any{
			"shopId": dailyFreeGiftShopID, "gridId": dailyFreeGiftGridID, "buyTimes": 1,
		}))
		return c.readUntil(1678)
	}

	first := buy()
	if statusOf(first) != "StatusCode_OK" {
		t.Fatalf("first free purchase status = %q, want StatusCode_OK (%+v)", statusOf(first), first.body)
	}
	if got := gachaShopBalance(t, st, pid, dailyFreeGiftItemID); got != 1 {
		t.Fatalf("gift bag balance after first purchase = %d, want 1", got)
	}
	if got := shopReplyUint(t, first.body["grids"].(map[string]any)["buyTimes"]); got != 1 {
		t.Fatalf("first purchase buyTimes = %d, want 1", got)
	}

	second := buy()
	if statusOf(second) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
		t.Fatalf("second free purchase status = %q, want StatusCode_SHOP_GRID_BUY_NUM_LIMIT", statusOf(second))
	}
	if got := gachaShopBalance(t, st, pid, dailyFreeGiftItemID); got != 1 {
		t.Fatalf("gift bag balance after rejected purchase = %d, want 1", got)
	}
	if got := shopInfoBuyTimes(t, c, e, dailyFreeGiftShopID, dailyFreeGiftGridID); got != 1 {
		t.Fatalf("same-day 1676 buyTimes = %d, want 1", got)
	}

	e.SetShopClockForTest(dayOne.AddDate(0, 0, 1))
	if got := shopInfoBuyTimes(t, c, e, dailyFreeGiftShopID, dailyFreeGiftGridID); got != 0 {
		t.Fatalf("next-day 1676 buyTimes = %d, want 0", got)
	}
	third := buy()
	if statusOf(third) != "StatusCode_OK" {
		t.Fatalf("next-day free purchase status = %q, want StatusCode_OK", statusOf(third))
	}
	if got := gachaShopBalance(t, st, pid, dailyFreeGiftItemID); got != 2 {
		t.Fatalf("gift bag balance after next-day purchase = %d, want 2", got)
	}

	rewards, ok := tables.GiftBagRewards(dailyFreeGiftItemID)
	if !ok || len(rewards) == 0 {
		t.Fatalf("gift bag %d has no configured rewards", dailyFreeGiftItemID)
	}
	e.OnPacket(c.sess, c.packet(1959, map[string]any{"itemId": dailyFreeGiftItemID, "num": 1}))
	open := c.readUntil(1960)
	if statusOf(open) != "StatusCode_OK" {
		t.Fatalf("open free gift status = %q, want StatusCode_OK", statusOf(open))
	}
	for _, reward := range rewards {
		if got := gachaShopBalance(t, st, pid, reward.ItemID); got < int64(reward.Count) {
			t.Fatalf("gift reward item %d balance = %d, want at least %d", reward.ItemID, got, reward.Count)
		}
	}
}

// TestShopLegacyBuyCountsMigrateAndSelfHeal 验证旧版周期计数迁移、合法同周期记录保留与损坏 JSON 自愈
//
// TestShopLegacyBuyCountsMigrateAndSelfHeal verifies legacy periodic count migration, preservation of a legitimate same-cycle record, and corrupt JSON self-healing
func TestShopLegacyBuyCountsMigrateAndSelfHeal(t *testing.T) {
	t.Parallel()
	t.Run("legacy-periodic-count", func(t *testing.T) {
		reg, tables, e, st := gachaShopSetup(t)
		pid := uint32(2902)
		c := seedGachaShopPlayer(t, reg, e, st, pid)
		dailyFreeGiftConfig(t, tables)
		dayOne := time.Date(2026, time.December, 7, 12, 0, 0, 0, time.Local)
		e.SetShopClockForTest(dayOne)
		if err := st.SetArchiveKV(context.Background(), pid, "shop", "buy_counts_json", `{"400:1":1,"300:1":1}`); err != nil {
			t.Fatalf("seed legacy shop counts: %v", err)
		}

		if got := shopInfoBuyTimes(t, c, e, dailyFreeGiftShopID, dailyFreeGiftGridID); got != 1 {
			t.Fatalf("legacy same-cycle 1676 buyTimes = %d, want preserved 1", got)
		}
		raw, err := st.GetArchiveKV(context.Background(), pid, "shop", "buy_counts_json")
		if err != nil {
			t.Fatalf("read migrated shop counts: %v", err)
		}
		var migrated map[string]uint32
		if err := json.Unmarshal([]byte(raw), &migrated); err != nil {
			t.Fatalf("decode migrated shop counts: %v raw=%q", err, raw)
		}
		currentKey := fmt.Sprintf("%d:%d:d%s", dailyFreeGiftShopID, dailyFreeGiftGridID, dayOne.Format("2006-01-02"))
		if migrated[currentKey] != 1 {
			t.Fatalf("migrated counts = %+v, want %s=1", migrated, currentKey)
		}
		if _, exists := migrated["400:1"]; exists {
			t.Fatalf("legacy key survived migration: %+v", migrated)
		}
		if migrated["300:1"] != 1 {
			t.Fatalf("permanent legacy count was changed: %+v", migrated)
		}

		e.OnPacket(c.sess, c.packet(1677, map[string]any{
			"shopId": dailyFreeGiftShopID, "gridId": dailyFreeGiftGridID, "buyTimes": 1,
		}))
		if rsp := c.readUntil(1678); statusOf(rsp) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
			t.Fatalf("same-cycle purchase after migration status = %q, want limit", statusOf(rsp))
		}

		e.SetShopClockForTest(dayOne.AddDate(0, 0, 1))
		if got := shopInfoBuyTimes(t, c, e, dailyFreeGiftShopID, dailyFreeGiftGridID); got != 0 {
			t.Fatalf("next-cycle 1676 buyTimes = %d, want 0", got)
		}
		e.OnPacket(c.sess, c.packet(1677, map[string]any{
			"shopId": dailyFreeGiftShopID, "gridId": dailyFreeGiftGridID, "buyTimes": 1,
		}))
		if rsp := c.readUntil(1678); statusOf(rsp) != "StatusCode_OK" {
			t.Fatalf("next-cycle purchase after reset status = %q, want OK", statusOf(rsp))
		}
		if got := shopInfoBuyTimes(t, c, e, 300, 1); got != 1 {
			t.Fatalf("permanent grid buyTimes after cycle migration = %d, want 1", got)
		}
	})

	t.Run("corrupt-json", func(t *testing.T) {
		reg, tables, e, st := gachaShopSetup(t)
		pid := uint32(2903)
		c := seedGachaShopPlayer(t, reg, e, st, pid)
		dailyFreeGiftConfig(t, tables)
		e.SetShopClockForTest(time.Date(2026, time.December, 7, 12, 0, 0, 0, time.Local))
		if err := st.SetArchiveKV(context.Background(), pid, "shop", "buy_counts_json", `{"400:1":`); err != nil {
			t.Fatalf("seed corrupt shop counts: %v", err)
		}

		e.OnPacket(c.sess, c.packet(1677, map[string]any{
			"shopId": dailyFreeGiftShopID, "gridId": dailyFreeGiftGridID, "buyTimes": 1,
		}))
		if rsp := c.readUntil(1678); statusOf(rsp) != "StatusCode_OK" {
			t.Fatalf("purchase after corrupt archive status = %q, want OK", statusOf(rsp))
		}
		if got := gachaShopBalance(t, st, pid, dailyFreeGiftItemID); got != 1 {
			t.Fatalf("gift bag balance after corrupt-archive purchase = %d, want 1", got)
		}
		raw, err := st.GetArchiveKV(context.Background(), pid, "shop", "buy_counts_json")
		if err != nil {
			t.Fatalf("read repaired shop counts: %v", err)
		}
		var repaired map[string]uint32
		if err := json.Unmarshal([]byte(raw), &repaired); err != nil {
			t.Fatalf("corrupt archive was not rewritten as valid JSON: %q", raw)
		}
		if len(repaired) == 0 {
			t.Fatalf("repaired archive is empty: %+v", repaired)
		}
	})
}

// addSyntheticPeriodicFreeShop 注册一个使用真实免费礼包道具的周期商店，用于覆盖周与月重置分支
//
// addSyntheticPeriodicFreeShop registers a periodic shop using the real free gift item so the weekly and monthly reset branches are covered
func addSyntheticPeriodicFreeShop(tables *gamedata.Tables, shopID, poolID uint32, refreshType int32) {
	tables.Shops[shopID] = gamedata.ShopDef{ID: shopID, GridID: shopID}
	tables.ShopGrids[shopID] = []gamedata.ShopGridDef{{
		GridID: 1, Index: 1, ShopPoolID: poolID, BuyMaxCount: 1, RefreshType: refreshType,
	}}
	tables.ShopPools[poolID] = []gamedata.ShopPoolItemDef{{
		ItemID: dailyFreeGiftItemID, ItemNum: 1, Index: 1,
	}}
}

// TestShopWeeklyAndMonthlyLimitsReset 验证每周与每月限购按各自周期拦截并重置，不误伤其他周期类型
//
// TestShopWeeklyAndMonthlyLimitsReset verifies that weekly and monthly limits block and reset on their own cycles without affecting other cycle types
func TestShopWeeklyAndMonthlyLimitsReset(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		refreshType int32
		resetAt     time.Time
	}{
		{name: "weekly", refreshType: 3, resetAt: time.Date(2026, time.December, 14, 12, 0, 0, 0, time.Local)},
		{name: "monthly", refreshType: 4, resetAt: time.Date(2027, time.January, 1, 12, 0, 0, 0, time.Local)},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg, tables, e, st := gachaShopSetup(t)
			pid := uint32(2910 + i)
			c := seedGachaShopPlayer(t, reg, e, st, pid)
			shopID := uint32(990100 + i)
			poolID := uint32(990200 + i)
			addSyntheticPeriodicFreeShop(tables, shopID, poolID, tc.refreshType)
			e.SetShopClockForTest(time.Date(2026, time.December, 7, 12, 0, 0, 0, time.Local))

			buy := func() mpFrame {
				t.Helper()
				e.OnPacket(c.sess, c.packet(1677, map[string]any{
					"shopId": shopID, "gridId": 1, "buyTimes": 1,
				}))
				return c.readUntil(1678)
			}
			if rsp := buy(); statusOf(rsp) != "StatusCode_OK" {
				t.Fatalf("first %s purchase status = %q, want OK", tc.name, statusOf(rsp))
			}
			if rsp := buy(); statusOf(rsp) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
				t.Fatalf("second %s purchase status = %q, want limit", tc.name, statusOf(rsp))
			}
			if got := shopInfoBuyTimes(t, c, e, shopID, 1); got != 1 {
				t.Fatalf("same-%s 1676 buyTimes = %d, want 1", tc.name, got)
			}

			e.SetShopClockForTest(tc.resetAt)
			if got := shopInfoBuyTimes(t, c, e, shopID, 1); got != 0 {
				t.Fatalf("next-%s 1676 buyTimes = %d, want 0", tc.name, got)
			}
			if rsp := buy(); statusOf(rsp) != "StatusCode_OK" {
				t.Fatalf("next-%s purchase status = %q, want OK", tc.name, statusOf(rsp))
			}
		})
	}
}
