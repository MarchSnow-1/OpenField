// 本文件对 B-05 抽卡与 B-06 商店的扣费绕过修复做端到端二进制协议回归测试
// 使用真实静态表、临时 SQLite 库与 net.Pipe 会话，验证余额不足不发货、限购与满额自选防重
//
// This file runs end-to-end binary protocol regression tests for the B-05 gacha and B-06 shop deduction fixes
// It uses loaded static tables, a temporary SQLite database, and net.Pipe sessions to verify that insufficient balance grants nothing and that purchase limits and full-pick replay guards hold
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

// gachaShopSetup 载入静态表并建立临时 SQLite 引擎，返回协议注册表、静态表、引擎与存储
//
// gachaShopSetup loads static tables and builds an engine on a temporary SQLite database, returning the registry, tables, engine, and store
func gachaShopSetup(t *testing.T) (*protocol.Registry, *gamedata.Tables, *game.Engine, store.Store) {
	t.Helper()
	reg := sharedClientRegistry(t)
	// 本文件与 r4_shop_test.go 会写入 tables 的商店和抽卡条目，因此改用独立实例避免污染共享表
	// This file and r4_shop_test.go write shop and gacha entries into tables, so this uses a private copy to avoid polluting shared tables
	tables := freshClientTables(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := game.NewTestEngine(t, testConfig(t), reg, nil, st)
	e.SetTables(tables)
	return reg, tables, e, st
}

// seedGachaShopPlayer 创建 example 档案并返回已绑定玩家的测试客户端
//
// seedGachaShopPlayer creates an example profile and returns a test client bound to that player
func seedGachaShopPlayer(t *testing.T, reg *protocol.Registry, e *game.Engine, st store.Store, pid uint32) *mpTestClient {
	t.Helper()
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1, SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	return newMPTestClient(t, reg, e, uint64(pid), pid, "example")
}

// seedGachaShopBalance 预置背包余额用于构造余额充足与不足两种场景
//
// seedGachaShopBalance seeds an inventory balance to build sufficient and insufficient balance scenarios
func seedGachaShopBalance(t *testing.T, e *game.Engine, pid, itemID uint32, count int64) {
	t.Helper()
	_, _, err := e.GrantItem(pid, itemID, count)
	if err != nil {
		t.Fatalf("seed balance item %d x%d: %v", itemID, count, err)
	}
}

// gachaShopBalance 读取当前背包余额，用于确认失败请求未扣费也未发货
//
// gachaShopBalance reads the current inventory balance to confirm a rejected request neither charged nor granted items
func gachaShopBalance(t *testing.T, st store.Store, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := st.GetArchiveKV(context.Background(), pid, "inventory", "items_json")
	if err != nil || raw == "" {
		return 0
	}
	var m map[string]int64
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	return m[strconv.FormatUint(uint64(itemID), 10)]
}

// findLimitedGrid 找到第一个带 BuyMaxCount 限制的商店格与对应池
//
// findLimitedGrid locates the first shop grid with a BuyMaxCount limit and its pool entries
func findLimitedGrid(t *testing.T, tables *gamedata.Tables) (shopID, gridID uint32, entries []gamedata.ShopPoolItemDef) {
	t.Helper()
	for _, id := range tables.ShopOrder {
		shop, ok := tables.Shops[id]
		if !ok {
			continue
		}
		for _, g := range tables.ShopGrids[shop.GridID] {
			if g.BuyMaxCount == 1 {
				return id, g.GridID, tables.ShopPools[g.ShopPoolID]
			}
		}
	}
	t.Skip("no limited shop grid in loaded tables")
	return 0, 0, nil
}

// seedGachaDrawCount 预置一次抽卡进度，使满额自选的抽卡前置条件成立
//
// seedGachaDrawCount seeds one draw of progress so the pre-draw condition of a full pick holds
func seedGachaDrawCount(t *testing.T, st store.Store, pid, gachaID uint32) {
	t.Helper()
	state := []map[string]any{{
		"gacha_id": gachaID, "gacha_times": 1, "guarantee": 0,
		"has_full_pick": false, "optional_up": 0, "optional_value": 0, "choose_pool_id": 0,
	}}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal gacha state: %v", err)
	}
	if err := st.SetArchiveKV(context.Background(), pid, "gacha", "state_v2_json", string(raw)); err != nil {
		t.Fatalf("seed gacha state: %v", err)
	}
}

func TestGachaInsufficientBalanceRejectsDraw(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	if len(tables.GachaOrder) == 0 {
		t.Skip("no gacha banners in loaded tables")
	}
	pid := uint32(2001)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	gachaID := tables.GachaOrder[0]
	def := tables.Gachas[gachaID]
	costItemID := def.ConsumeItem2ID
	if costItemID == 0 {
		t.Skip("first banner is free, no currency to withhold")
	}

	before := gachaShopBalance(t, st, pid, costItemID)
	e.OnPacket(c.sess, c.packet(1445, map[string]any{"gachaId": gachaID, "isSingle": false}))
	rsp := c.readUntil(1446)
	if statusOf(rsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("1446 status = %q, want StatusCode_ITEM_NOT_ENOUGH (%v)", statusOf(rsp), rsp.body)
	}
	if items, _ := rsp.body["items"].([]any); len(items) != 0 {
		t.Fatalf("insufficient draw returned %d items", len(items))
	}
	if got := gachaShopBalance(t, st, pid, costItemID); got != before {
		t.Fatalf("currency balance changed from %d to %d on rejected draw", before, got)
	}
	// 保底与历史均未推进，失败请求不写历史
	// The pity counter and history stay untouched, so a rejected request writes no history
	historyRaw, err := st.GetArchiveKV(context.Background(), pid, "gacha", "history_json")
	if err != nil && err.Error() != "store: record not found" {
		t.Fatalf("read draw history: %v", err)
	}
	if historyRaw != "" {
		t.Fatalf("rejected draw wrote history=%q", historyRaw)
	}
}

func TestGachaSingleDrawFreeBannerAndInsufficientPaidBanner(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2002)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	var freeID uint32
	var paidID uint32
	for _, id := range tables.GachaOrder {
		d := tables.Gachas[id]
		if freeID == 0 && d.Method1Count > 0 && d.ConsumeItem1ID == 0 {
			freeID = id
		}
		if paidID == 0 && d.ConsumeItem1ID != 0 && d.ConsumeItem1Num > 0 {
			paidID = id
		}
	}
	if paidID == 0 {
		t.Skip("need a paid single-draw banner")
	}
	if freeID == 0 {
		// 当前表未配置免费单抽池，用 example 配置在内存中构造一个免费单抽池验证零 ID 不扣费分支
		// The loaded tables have no free single-draw banner, so build an example free banner in memory to cover the zero-ID branch
		freeID = uint32(990001)
		def := tables.Gachas[paidID]
		def.ID = freeID
		def.ConsumeItem1ID = 0
		def.ConsumeItem1Num = 0
		def.MaxTimes = 0
		def.ConsumeItem2ID = 0
		def.ConsumeItem2Num = 0
		tables.Gachas[freeID] = def
	}

	e.OnPacket(c.sess, c.packet(1445, map[string]any{"gachaId": paidID, "isSingle": true}))
	paidRsp := c.readUntil(1446)
	if statusOf(paidRsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("paid single draw status = %q, want StatusCode_ITEM_NOT_ENOUGH", statusOf(paidRsp))
	}

	e.OnPacket(c.sess, c.packet(1445, map[string]any{"gachaId": freeID, "isSingle": true}))
	freeOK := c.readUntil(1446)
	if statusOf(freeOK) != "StatusCode_OK" {
		t.Fatalf("free single draw status = %q, want StatusCode_OK", statusOf(freeOK))
	}
	if items, _ := freeOK.body["items"].([]any); len(items) == 0 {
		t.Fatal("free single draw returned no items")
	}
}

func TestShopInsufficientBalanceRejectsPurchase(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2003)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	var shopID, gridID, currencyID uint32
	var price int64
	for _, id := range tables.ShopOrder {
		shop, ok := tables.Shops[id]
		if !ok {
			continue
		}
		for _, g := range tables.ShopGrids[shop.GridID] {
			poolID := g.ShopPoolID
			if g.FirstBuyShopPool != 0 {
				poolID = g.FirstBuyShopPool
			}
			currencyID = 0
			for _, entry := range tables.ShopPools[poolID] {
				if entry.CurrencyID == 0 {
					infoRows, err := tables.LoadSheet("Shop", "Info")
					if err != nil {
						t.Fatalf("load Shop.Info: %v", err)
					}
					info := infoRows[int32(id)]
					field := info.Descriptor().Fields().ByName("ItemIDs")
					if field == nil || !field.IsList() || info.Get(field).List().Len() == 0 {
						continue
					}
					currencyID = uint32(info.Get(field).List().Get(0).Int())
				} else {
					currencyID = entry.CurrencyID
				}
				if entry.ItemID != 0 && entry.Price > 0 {
					shopID, gridID, price = id, g.GridID, int64(entry.Price)
					break
				}
			}
			if shopID != 0 {
				break
			}
		}
		if shopID != 0 {
			break
		}
	}
	if shopID == 0 {
		t.Skip("no paid shop grid in loaded tables")
	}
	// 预置刚好少 1 个货币，确保扣费失败
	// Seed one unit short of the price so the deduction must fail
	seedGachaShopBalance(t, e, pid, currencyID, price-1)
	before := gachaShopBalance(t, st, pid, currencyID)

	e.OnPacket(c.sess, c.packet(1677, map[string]any{
		"shopId": shopID, "gridId": gridID, "buyTimes": 1,
	}))
	rsp := c.readUntil(1678)
	if statusOf(rsp) != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("1678 status = %q, want StatusCode_ITEM_NOT_ENOUGH (%v)", statusOf(rsp), rsp.body)
	}
	if items, _ := rsp.body["items"].([]any); len(items) != 0 {
		t.Fatalf("rejected purchase returned %d items", len(items))
	}
	if got := gachaShopBalance(t, st, pid, currencyID); got != before {
		t.Fatalf("currency balance changed from %d to %d on rejected purchase", before, got)
	}
	countRaw, err := st.GetArchiveKV(context.Background(), pid, "shop", "buy_counts_json")
	if err != nil && err.Error() != "store: record not found" {
		t.Fatalf("read buy counts: %v", err)
	}
	if countRaw != "" {
		t.Fatalf("rejected purchase wrote buy counts=%q", countRaw)
	}
}

func TestShopBuyMaxCountLimit(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2004)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	shopID, gridID, entries := findLimitedGrid(t, tables)
	var currencyID uint32
	var price int64
	for _, entry := range entries {
		if entry.CurrencyID != 0 && entry.Price > 0 {
			currencyID, price = entry.CurrencyID, int64(entry.Price)
			break
		}
	}
	if currencyID != 0 {
		seedGachaShopBalance(t, e, pid, currencyID, price*4)
	}
	e.OnPacket(c.sess, c.packet(1677, map[string]any{"shopId": shopID, "gridId": gridID, "buyTimes": 1}))
	first := c.readUntil(1678)
	if statusOf(first) != "StatusCode_OK" {
		t.Fatalf("first purchase status = %q, want StatusCode_OK", statusOf(first))
	}
	e.OnPacket(c.sess, c.packet(1677, map[string]any{"shopId": shopID, "gridId": gridID, "buyTimes": 1}))
	second := c.readUntil(1678)
	if statusOf(second) != "StatusCode_SHOP_GRID_BUY_NUM_LIMIT" {
		t.Fatalf("second purchase status = %q, want StatusCode_SHOP_GRID_BUY_NUM_LIMIT", statusOf(second))
	}
}

func TestGachaFullPickRejectsDuplicateAndInvalidItem(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2005)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	var gachaID uint32
	var legalItem uint32
	for _, id := range tables.GachaOrder {
		def := tables.Gachas[id]
		if def.OptionalPoolID != 0 && len(tables.GachaRewardPools[def.OptionalPoolID]) > 0 {
			gachaID = id
			legalItem = tables.GachaRewardPools[def.OptionalPoolID][0].ItemID
			break
		}
	}
	if gachaID == 0 {
		t.Skip("no optional full-pick banner in loaded tables")
	}
	// 满额自选要求先有抽卡次数，用 example 状态直接预置一次抽卡
	// A full pick requires a prior draw, so seed one draw through an example state record
	seedGachaDrawCount(t, st, pid, gachaID)

	e.OnPacket(c.sess, c.packet(1447, map[string]any{"gachaId": gachaID, "itemId": uint32(99999999)}))
	invalid := c.readUntil(1448)
	if statusOf(invalid) == "StatusCode_OK" {
		t.Fatal("invalid full-pick item was accepted")
	}
	e.OnPacket(c.sess, c.packet(1447, map[string]any{"gachaId": gachaID, "itemId": legalItem}))
	first := c.readUntil(1448)
	if statusOf(first) != "StatusCode_OK" {
		t.Fatalf("first full pick status = %q, want StatusCode_OK", statusOf(first))
	}
	e.OnPacket(c.sess, c.packet(1447, map[string]any{"gachaId": gachaID, "itemId": legalItem}))
	second := c.readUntil(1448)
	if statusOf(second) != "StatusCode_GACHA_ALREADY_FULL_PICK" {
		t.Fatalf("duplicate full pick status = %q, want StatusCode_GACHA_ALREADY_FULL_PICK", statusOf(second))
	}
}

func TestOptionalUpRejectsInvalidItem(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	pid := uint32(2006)
	c := seedGachaShopPlayer(t, reg, e, st, pid)

	var gachaID, legalItem uint32
	for _, id := range tables.GachaOrder {
		def := tables.Gachas[id]
		if def.BigGuaranteePoolID != 0 && len(tables.GachaRewardPools[def.BigGuaranteePoolID]) > 0 {
			gachaID = id
			legalItem = tables.GachaRewardPools[def.BigGuaranteePoolID][0].ItemID
			break
		}
	}
	if gachaID == 0 {
		t.Skip("no UP banner in loaded tables")
	}

	e.OnPacket(c.sess, c.packet(2207, map[string]any{
		"gacha_id": gachaID, "item_id": uint32(99999999), "poo_id": uint32(0),
	}))
	invalid := c.readUntil(2208)
	if statusOf(invalid) == "StatusCode_OK" {
		t.Fatal("invalid UP item was accepted")
	}
	e.OnPacket(c.sess, c.packet(2207, map[string]any{
		"gacha_id": gachaID, "item_id": legalItem, "poo_id": uint32(0),
	}))
	valid := c.readUntil(2208)
	if statusOf(valid) != "StatusCode_OK" {
		t.Fatalf("valid UP item status = %q, want StatusCode_OK", statusOf(valid))
	}
}
