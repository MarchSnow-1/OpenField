// 本文件对补给邮件开关与体力活力购买扣费做端到端回归测试
// 使用临时 SQLite 存储、真实协议注册表与 net.Pipe 会话，验证常规服不发全物品邮件、购买真实扣费与每日限购
//
// This file runs end-to-end regression tests for the supply mail switch and energy/vitality purchase deduction
// It uses a temporary SQLite store, the real protocol registry, and net.Pipe sessions to verify that regular servers send no all-items mail and that purchases really charge currency and enforce the daily limit
package game_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// mailEnergySetup 建立带临时 SQLite 存储、静态表与自定义 Gameplay 开关的测试环境
//
// mailEnergySetup builds a test environment with a temporary SQLite store, static tables, and a custom Gameplay switch
func mailEnergySetup(t *testing.T, memorialSupplyMail bool) (*protocol.Registry, *game.Engine, store.Store) {
	return mailEnergySetupWithTables(t, memorialSupplyMail, sharedClientTables(t))
}

// mailEnergySetupWithTables 允许用例注入自定义表，用于验证 GlobalConfig 配置驱动与缺失回退
// tables 为 nil 时不注入表，模拟客户端表不可用的场景
//
// mailEnergySetupWithTables lets a case inject custom tables to verify GlobalConfig-driven behavior and missing-config fallback
// A nil tables leaves the engine without client tables, simulating an unavailable table set
func mailEnergySetupWithTables(t *testing.T, memorialSupplyMail bool, tables *gamedata.Tables) (*protocol.Registry, *game.Engine, store.Store) {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := testConfig(t)
	cfg.Gameplay.MemorialSupplyMail = memorialSupplyMail
	e := game.NewTestEngine(t, cfg, reg, nil, st)
	if tables != nil {
		e.SetTables(tables)
	}
	return reg, e, st
}

// mailEnergyPlayer 创建 example 档案并返回已绑定玩家的测试客户端
//
// mailEnergyPlayer creates an example profile and returns a test client bound to that player
func mailEnergyPlayer(t *testing.T, reg *protocol.Registry, e *game.Engine, st store.Store, pid uint32) *mpTestClient {
	t.Helper()
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	return newMPTestClient(t, reg, e, uint64(pid), pid, "example")
}

// mailEnergyItemCount 读取持久化背包中指定道具数量，用于断言扣费与发货真实发生
//
// mailEnergyItemCount reads a persisted item balance to assert deduction and grants really happened
func mailEnergyItemCount(t *testing.T, st store.Store, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := st.GetArchiveKV(context.Background(), pid, "inventory", "items_json")
	if err != nil || raw == "" {
		return 0
	}
	var counts map[string]int64
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	return counts[strconv.FormatUint(uint64(itemID), 10)]
}

// mailEnergySeedBalance 预置购买货币余额，构造余额充足场景
//
// mailEnergySeedBalance seeds the purchase currency balance to build a sufficient-balance scenario
func mailEnergySeedBalance(t *testing.T, e *game.Engine, pid, itemID uint32, count int64) {
	t.Helper()
	if _, _, err := e.GrantItem(pid, itemID, count); err != nil {
		t.Fatalf("seed balance item %d x%d: %v", itemID, count, err)
	}
}

func TestMemorialSupplyMailDisabledSendsNoAllItemsMail(t *testing.T) {
	t.Parallel()
	reg, e, st := mailEnergySetup(t, false)
	pid := uint32(3101)
	c := mailEnergyPlayer(t, reg, e, st, pid)

	e.OnPacket(c.sess, c.packet(1121, map[string]any{}))
	rsp := c.readUntil(1122)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1122 status = %q want StatusCode_OK", statusOf(rsp))
	}
	mails, _ := rsp.body["mails"].([]any)
	if len(mails) != 1 {
		t.Fatalf("regular server should receive one welcome mail, got %d mails", len(mails))
	}
	mail, _ := mails[0].(map[string]any)
	if rewards, _ := mail["reward"].([]any); len(rewards) != 0 {
		t.Fatalf("regular server welcome mail must not carry x10000 rewards, got %d rewards", len(rewards))
	}
}

func TestMemorialSupplyMailEnabledKeepsAllItemsMail(t *testing.T) {
	t.Parallel()
	reg, e, st := mailEnergySetup(t, true)
	pid := uint32(3102)
	c := mailEnergyPlayer(t, reg, e, st, pid)

	e.OnPacket(c.sess, c.packet(1121, map[string]any{}))
	rsp := c.readUntil(1122)
	mails, _ := rsp.body["mails"].([]any)
	if len(mails) < 1 {
		t.Fatalf("memorial server should receive supply mails, got %d", len(mails))
	}
	foundSupply := false
	for _, raw := range mails {
		mail, _ := raw.(map[string]any)
		if rewards, _ := mail["reward"].([]any); len(rewards) > 0 {
			foundSupply = true
			break
		}
	}
	if !foundSupply {
		t.Fatal("memorial server supply mail must carry item rewards")
	}
}

func TestEnergyBuyChargesCurrencyAndCountsDaily(t *testing.T) {
	t.Parallel()
	reg, e, st := mailEnergySetup(t, true)
	pid := uint32(3201)
	c := mailEnergyPlayer(t, reg, e, st, pid)
	mailEnergySeedBalance(t, e, pid, 102, 60)

	beforeCurrency := mailEnergyItemCount(t, st, pid, 102)
	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp := c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1053 status = %q want StatusCode_OK", statusOf(rsp))
	}
	if got := asUint(rsp.body["energyBuyNum"]); got != 1 {
		t.Fatalf("energyBuyNum = %d want 1", got)
	}
	// 内置 GlobalConfig 的首档为 102:30:200，按配置扣 30 星石并发 200 体力
	// The bundled GlobalConfig first tier is 102:30:200, so one purchase charges 30 currency and grants 200 energy
	if got := mailEnergyItemCount(t, st, pid, 102); got != beforeCurrency-30 {
		t.Fatalf("currency balance = %d want %d after one purchase", got, beforeCurrency-30)
	}
	if got := mailEnergyItemCount(t, st, pid, 11); got != 200 {
		t.Fatalf("energy balance = %d want 200", got)
	}

	e.OnPacket(c.sess, c.packet(1051, map[string]any{}))
	info := c.readUntil(1052)
	if got := asUint(info.body["energyBuyNum"]); got != 1 {
		t.Fatalf("1052 energyBuyNum = %d want 1", got)
	}
}

func TestEnergyBuyInsufficientBalanceRejects(t *testing.T) {
	t.Parallel()
	reg, e, st := mailEnergySetup(t, true)
	pid := uint32(3202)
	c := mailEnergyPlayer(t, reg, e, st, pid)

	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp := c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("1053 status = %q want StatusCode_ITEM_NOT_ENOUGH", statusOf(rsp))
	}
	if got := mailEnergyItemCount(t, st, pid, 11); got != 0 {
		t.Fatalf("energy balance = %d want 0 on rejected purchase", got)
	}
	e.OnPacket(c.sess, c.packet(1051, map[string]any{}))
	info := c.readUntil(1052)
	if got := asUint(info.body["energyBuyNum"]); got != 0 {
		t.Fatalf("1052 energyBuyNum = %d want 0 after rejected purchase", got)
	}
}

func TestEnergyBuyDailyLimitEnforced(t *testing.T) {
	t.Parallel()
	reg, e, st := mailEnergySetup(t, true)
	pid := uint32(3203)
	c := mailEnergyPlayer(t, reg, e, st, pid)
	mailEnergySeedBalance(t, e, pid, 102, 600)

	// 内置 Player_Energy_Buy_Times 为 6 档，价格逐档变化而产出恒为 200
	// The bundled Player_Energy_Buy_Times has six tiers with varying prices and a constant grant of 200
	energyCosts := []int64{30, 40, 40, 50, 200, 200}
	for i, cost := range energyCosts {
		beforeCurrency := mailEnergyItemCount(t, st, pid, 102)
		beforeEnergy := mailEnergyItemCount(t, st, pid, 11)
		e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
		rsp := c.readUntil(1054)
		if statusOf(rsp) != "StatusCode_OK" {
			t.Fatalf("purchase %d status = %q want StatusCode_OK", i+1, statusOf(rsp))
		}
		if got := asUint(rsp.body["energyBuyNum"]); got != uint32(i+1) {
			t.Fatalf("purchase %d energyBuyNum = %d want %d", i+1, got, i+1)
		}
		if got := mailEnergyItemCount(t, st, pid, 102); got != beforeCurrency-cost {
			t.Fatalf("purchase %d currency = %d want %d", i+1, got, beforeCurrency-cost)
		}
		if got := mailEnergyItemCount(t, st, pid, 11); got != beforeEnergy+200 {
			t.Fatalf("purchase %d energy = %d want %d", i+1, got, beforeEnergy+200)
		}
	}

	beforeCurrency := mailEnergyItemCount(t, st, pid, 102)
	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp := c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
		t.Fatalf("over-limit status = %q want StatusCode_SHOP_GRID_BUY_NUM_LIMIT", statusOf(rsp))
	}
	if got := asUint(rsp.body["energyBuyNum"]); got != 6 {
		t.Fatalf("over-limit energyBuyNum = %d want 6", got)
	}
	if got := mailEnergyItemCount(t, st, pid, 102); got != beforeCurrency {
		t.Fatalf("currency changed from %d to %d on over-limit purchase", beforeCurrency, got)
	}
}

func TestVitalityBuyChargesCurrencyAndCountsDaily(t *testing.T) {
	t.Parallel()
	reg, e, st := mailEnergySetup(t, true)
	pid := uint32(3301)
	c := mailEnergyPlayer(t, reg, e, st, pid)
	mailEnergySeedBalance(t, e, pid, 102, 150)

	beforeCurrency := mailEnergyItemCount(t, st, pid, 102)
	e.OnPacket(c.sess, c.packet(1623, map[string]any{}))
	rsp := c.readUntil(1624)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1623 status = %q want StatusCode_OK", statusOf(rsp))
	}
	if got := asUint(rsp.body["vitalityBuyNum"]); got != 1 {
		t.Fatalf("vitalityBuyNum = %d want 1", got)
	}
	// 内置 Player_Vitality_Buy_Times 首两档为 102:50:60 与 102:100:60
	// The bundled Player_Vitality_Buy_Times starts with tiers 102:50:60 and 102:100:60
	if got := mailEnergyItemCount(t, st, pid, 102); got != beforeCurrency-50 {
		t.Fatalf("currency balance = %d want %d after one purchase", got, beforeCurrency-50)
	}
	if got := mailEnergyItemCount(t, st, pid, 10); got != 60 {
		t.Fatalf("vitality balance = %d want 60", got)
	}

	e.OnPacket(c.sess, c.packet(1621, map[string]any{}))
	info := c.readUntil(1622)
	if got := asUint(info.body["vitalityBuyNum"]); got != 1 {
		t.Fatalf("1622 vitalityBuyNum = %d want 1", got)
	}

	// 第二次购买按第二档扣 100 并扣完剩余货币，之后余额不足不得继续发货
	// The second purchase follows tier two and spends the remaining currency, so a third request must not grant anything
	e.OnPacket(c.sess, c.packet(1623, map[string]any{}))
	rsp = c.readUntil(1624)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["vitalityBuyNum"]) != 2 {
		t.Fatalf("second vitality purchase = %+v", rsp.body)
	}
	if got := mailEnergyItemCount(t, st, pid, 10); got != 120 {
		t.Fatalf("vitality balance = %d want 120 after two purchases", got)
	}
	e.OnPacket(c.sess, c.packet(1623, map[string]any{}))
	rsp = c.readUntil(1624)
	if statusOf(rsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("third vitality purchase status = %q want StatusCode_ITEM_NOT_ENOUGH", statusOf(rsp))
	}
}

// TestEnergyBuyUsesConfiguredTiersOverHardcoded 验证购买币种、价格、产出与每日上限都来自 GlobalConfig
//
// TestEnergyBuyUsesConfiguredTiersOverHardcoded verifies that currency, price, grant, and daily limit all come from GlobalConfig
func TestEnergyBuyUsesConfiguredTiersOverHardcoded(t *testing.T) {
	t.Parallel()
	tables := game.FreshClientTables(t)
	tables.GlobalConfig["Player_Energy_Buy_Times"] = "777:11:33,777:22:44"
	reg, e, st := mailEnergySetupWithTables(t, true, tables)
	pid := uint32(3204)
	c := mailEnergyPlayer(t, reg, e, st, pid)
	mailEnergySeedBalance(t, e, pid, 777, 100)

	beforeCurrency := mailEnergyItemCount(t, st, pid, 777)
	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp := c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("first purchase status = %q want StatusCode_OK", statusOf(rsp))
	}
	if got := mailEnergyItemCount(t, st, pid, 777); got != beforeCurrency-11 {
		t.Fatalf("first purchase currency = %d want %d", got, beforeCurrency-11)
	}
	if got := mailEnergyItemCount(t, st, pid, 11); got != 33 {
		t.Fatalf("first purchase energy = %d want 33", got)
	}

	beforeCurrency = mailEnergyItemCount(t, st, pid, 777)
	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp = c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["energyBuyNum"]) != 2 {
		t.Fatalf("second purchase = %+v", rsp.body)
	}
	if got := mailEnergyItemCount(t, st, pid, 777); got != beforeCurrency-22 {
		t.Fatalf("second purchase currency = %d want %d", got, beforeCurrency-22)
	}
	if got := mailEnergyItemCount(t, st, pid, 11); got != 77 {
		t.Fatalf("second purchase energy = %d want 77", got)
	}

	beforeCurrency = mailEnergyItemCount(t, st, pid, 777)
	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp = c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
		t.Fatalf("third purchase status = %q want StatusCode_SHOP_GRID_BUY_NUM_LIMIT", statusOf(rsp))
	}
	if got := mailEnergyItemCount(t, st, pid, 777); got != beforeCurrency {
		t.Fatalf("currency changed on limited purchase: %d -> %d", beforeCurrency, got)
	}
}

// TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig 验证缺键与缺表时按默认参数回退
// 两种情况都完成十次购买，并在第十一次收到限购状态
//
// TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig verifies the default fallback when the key or tables are missing
// Both cases complete ten purchases and receive the limit status on the eleventh attempt
func TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig(t *testing.T) {
	t.Parallel()
	missingKeyTables := game.FreshClientTables(t)
	delete(missingKeyTables.GlobalConfig, "Player_Energy_Buy_Times")
	for _, tc := range []struct {
		name   string
		tables *gamedata.Tables
	}{
		{name: "missing config key", tables: missingKeyTables},
		{name: "no client tables", tables: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, e, st := mailEnergySetupWithTables(t, true, tc.tables)
			pid := uint32(3205)
			c := mailEnergyPlayer(t, reg, e, st, pid)
			mailEnergySeedBalance(t, e, pid, 102, 600)

			for i := 1; i <= 10; i++ {
				beforeCurrency := mailEnergyItemCount(t, st, pid, 102)
				e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
				rsp := c.readUntil(1054)
				if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["energyBuyNum"]) != uint32(i) {
					t.Fatalf("purchase %d = %+v", i, rsp.body)
				}
				if got := mailEnergyItemCount(t, st, pid, 102); got != beforeCurrency-60 {
					t.Fatalf("purchase %d currency = %d want %d", i, got, beforeCurrency-60)
				}
			}
			if got := mailEnergyItemCount(t, st, pid, 11); got != 600 {
				t.Fatalf("energy balance = %d want 600 after ten default purchases", got)
			}

			beforeCurrency := mailEnergyItemCount(t, st, pid, 102)
			e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
			rsp := c.readUntil(1054)
			if statusOf(rsp) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" || asUint(rsp.body["energyBuyNum"]) != 10 {
				t.Fatalf("over-limit purchase = %+v", rsp.body)
			}
			if got := mailEnergyItemCount(t, st, pid, 102); got != beforeCurrency {
				t.Fatalf("currency changed on limited purchase: %d -> %d", beforeCurrency, got)
			}
		})
	}
}

// TestEnergyBuyInvalidTierKeepsFollowingTiers 验证非法档位用默认值占位，不挤掉后续合法档位的下标
// 首档价格非法时按默认 60 星石与 60 产出处理，第二档仍按配置的 22 与 44 处理
//
// TestEnergyBuyInvalidTierKeepsFollowingTiers verifies that an invalid tier uses defaults without shifting later valid tiers
// An invalid first price falls back to 60 currency and 60 grant, while the second tier still uses its configured 22 and 44
func TestEnergyBuyInvalidTierKeepsFollowingTiers(t *testing.T) {
	t.Parallel()
	tables := game.FreshClientTables(t)
	tables.GlobalConfig["Player_Energy_Buy_Times"] = "102:oops:99,102:22:44"
	reg, e, st := mailEnergySetupWithTables(t, true, tables)
	pid := uint32(3206)
	c := mailEnergyPlayer(t, reg, e, st, pid)
	mailEnergySeedBalance(t, e, pid, 102, 100)

	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp := c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["energyBuyNum"]) != 1 {
		t.Fatalf("first purchase = %+v", rsp.body)
	}
	if got := mailEnergyItemCount(t, st, pid, 102); got != 40 {
		t.Fatalf("currency after invalid first tier = %d want 40", got)
	}
	if got := mailEnergyItemCount(t, st, pid, 11); got != 60 {
		t.Fatalf("energy after invalid first tier = %d want 60", got)
	}

	e.OnPacket(c.sess, c.packet(1053, map[string]any{}))
	rsp = c.readUntil(1054)
	if statusOf(rsp) != "StatusCode_OK" || asUint(rsp.body["energyBuyNum"]) != 2 {
		t.Fatalf("second purchase = %+v", rsp.body)
	}
	if got := mailEnergyItemCount(t, st, pid, 102); got != 18 {
		t.Fatalf("currency after second tier = %d want 18", got)
	}
	if got := mailEnergyItemCount(t, st, pid, 11); got != 104 {
		t.Fatalf("energy after second tier = %d want 104", got)
	}
}
