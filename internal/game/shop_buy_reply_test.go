// 本文件对购买成功回包做客户端合约回归测试，覆盖 1678 道具详情完整性、回包与刷新通知顺序以及首购商品池回填
// 测试使用真实静态表中的武器条目与内存构造的 example 商店，通过二进制协议会话检查客户端实际收到的帧顺序
//
// This file regression-tests the purchase reply against the client contract, covering 1678 item detail completeness, reply/notice order, and first-buy pool mapping
// It uses a real weapon entry from the loaded tables with in-memory example shops and checks the actual frame order over a binary protocol session
package game_test

import (
	"strconv"
	"testing"

	"openfield/internal/gamedata"
)

// shopReplyUint 把协议 JSON 中的数值字段统一转为 uint64，兼容 protojson 对 int64 的字符串编码
//
// shopReplyUint normalizes numeric fields in protocol JSON to uint64, accepting both JSON numbers and protojson int64 strings
func shopReplyUint(t *testing.T, v any) uint64 {
	t.Helper()
	switch n := v.(type) {
	case float64:
		return uint64(n)
	case string:
		u, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			t.Fatalf("parse uint %q: %v", n, err)
		}
		return u
	default:
		t.Fatalf("unexpected numeric value %T: %v", v, v)
		return 0
	}
}

// exampleWeaponShop 在内存中构造使用最小武器道具编号的 example 商店，返回商店编号与武器道具编号
//
// exampleWeaponShop builds an in-memory example shop around the smallest weapon item ID and returns the shop ID and weapon item ID
func exampleWeaponShop(t *testing.T, tables *gamedata.Tables) (uint32, uint32) {
	t.Helper()
	weaponItemID := uint32(0)
	for id, def := range tables.WeaponByItemID {
		if id != 0 && def.ID != 0 && tables.ItemTagForID(id) == "EBagItemTag_Weapon" && (weaponItemID == 0 || id < weaponItemID) {
			weaponItemID = id
		}
	}
	if weaponItemID == 0 {
		t.Skip("no weapon entry tagged in the loaded tables")
	}

	const exampleShopID = uint32(990101)
	const examplePoolID = uint32(990102)
	shop := tables.Shops[400]
	shop.ID = exampleShopID
	shop.GridID = exampleShopID
	tables.Shops[exampleShopID] = shop
	tables.ShopGrids[exampleShopID] = []gamedata.ShopGridDef{{
		GridID: 1, Index: 1, ShopPoolID: examplePoolID, BuyMaxCount: -1,
	}}
	tables.ShopPools[examplePoolID] = []gamedata.ShopPoolItemDef{{
		ItemID: weaponItemID, ItemNum: 1, Index: 1, CurrencyID: 102, Price: 1,
	}}
	return exampleShopID, weaponItemID
}

// TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh 验证购买武器后 1678 道具详情带真实实例号且响应先于刷新通知
//
// TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh verifies that a weapon purchase reply carries a real instance ID and that the response precedes the refresh notice
func TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	shopID, weaponItemID := exampleWeaponShop(t, tables)
	pid := uint32(3001)
	c := seedGachaShopPlayer(t, reg, e, st, pid)
	seedGachaShopBalance(t, e, pid, 102, 10)
	c.drain()

	e.OnPacket(c.sess, c.packet(1677, map[string]any{
		"shopId": shopID, "gridId": uint32(1), "buyTimes": 1,
	}))

	var buyFrame, refreshFrame mpFrame
	buyIndex, refreshIndex := -1, -1
	for i := 0; i < 8; i++ {
		frame := c.readFrame()
		switch frame.msgID {
		case 1678:
			buyFrame, buyIndex = frame, i
		case 1680:
			refreshFrame, refreshIndex = frame, i
		}
		if buyIndex >= 0 && refreshIndex >= 0 {
			break
		}
	}
	if buyIndex < 0 || refreshIndex < 0 {
		t.Fatalf("missing purchase frames: buy=%d refresh=%d", buyIndex, refreshIndex)
	}
	if buyIndex > refreshIndex {
		t.Fatalf("refresh notice arrived before the purchase reply: buy=%d refresh=%d", buyIndex, refreshIndex)
	}
	if statusOf(buyFrame) != "StatusCode_OK" {
		t.Fatalf("1678 status = %q, want StatusCode_OK", statusOf(buyFrame))
	}
	if refreshFrame.body["shopId"].([]any)[0] != float64(shopID) {
		t.Fatalf("1680 shopId = %v, want %d", refreshFrame.body["shopId"], shopID)
	}

	items, ok := buyFrame.body["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("1678 items missing: %+v", buyFrame.body)
	}
	mainItem, ok := items[0].(map[string]any)["mainItem"].(map[string]any)
	if !ok {
		t.Fatalf("1678 mainItem missing: %+v", items[0])
	}
	weapon, ok := mainItem["weapon"].(map[string]any)
	if !ok {
		t.Fatalf("1678 weapon detail missing for item %d: %+v", weaponItemID, mainItem)
	}
	if instanceID := shopReplyUint(t, weapon["instanceId"]); instanceID == 0 {
		t.Fatalf("1678 weapon instanceId is zero, client cannot build the reward item: %+v", weapon)
	}
}

// TestShopBuyReplyUsesFirstBuyPool 验证首购回包使用真正发货的首购商品池，避免客户端按错误池号处理购买结果
//
// TestShopBuyReplyUsesFirstBuyPool verifies that the first purchase reply reports the pool actually granted, so the client does not match the result to the wrong pool
func TestShopBuyReplyUsesFirstBuyPool(t *testing.T) {
	t.Parallel()
	reg, tables, e, st := gachaShopSetup(t)
	shopID, weaponItemID := exampleWeaponShop(t, tables)
	const exampleFirstBuyPoolID = uint32(990103)
	tables.ShopPools[exampleFirstBuyPoolID] = []gamedata.ShopPoolItemDef{{
		ItemID: weaponItemID, ItemNum: 1, Index: 1, CurrencyID: 102, Price: 1,
	}}
	tables.ShopGrids[shopID] = []gamedata.ShopGridDef{{
		GridID: 1, Index: 1, ShopPoolID: 990102, FirstBuyShopPool: exampleFirstBuyPoolID, BuyMaxCount: -1,
	}}

	pid := uint32(3002)
	c := seedGachaShopPlayer(t, reg, e, st, pid)
	seedGachaShopBalance(t, e, pid, 102, 10)
	c.drain()

	e.OnPacket(c.sess, c.packet(1677, map[string]any{
		"shopId": shopID, "gridId": uint32(1), "buyTimes": 1,
	}))
	rsp := c.readUntil(1678)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("first purchase status = %q, want StatusCode_OK", statusOf(rsp))
	}
	grids, ok := rsp.body["grids"].(map[string]any)
	if !ok {
		t.Fatalf("1678 grids missing: %+v", rsp.body)
	}
	if poolID := shopReplyUint(t, grids["poolId"]); poolID != uint64(exampleFirstBuyPoolID) {
		t.Fatalf("1678 poolId = %d, want first-buy pool %d", poolID, exampleFirstBuyPoolID)
	}
	if buyTimes := shopReplyUint(t, grids["buyTimes"]); buyTimes != 1 {
		t.Fatalf("1678 buyTimes = %d, want 1", buyTimes)
	}
}
