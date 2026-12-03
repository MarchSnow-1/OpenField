// 本文件实现基于静态配置表 Shop.bytes 的商店初始化通知、货架查询与购买扣费发奖逻辑
// 玩家各商店货架的已购次数以 JSON 持久化到 player_kv（namespace="shop"）
//
// This file implements shop initialization notices, shop grid queries, and purchase handling backed by Shop.bytes
// Per-grid purchase counts are persisted as JSON in player_kv (namespace="shop")
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"
	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	shopNamespace = "shop"
	shopCountsKey = "buy_counts_json"
)

func shopCountKey(shopID, gridID uint32) string {
	return fmt.Sprintf("%d:%d", shopID, gridID)
}

func (e *Engine) loadShopBuyCounts(pid uint32) map[string]uint32 {
	counts := make(map[string]uint32)
	if e.store == nil || pid == 0 {
		return counts
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, shopNamespace, shopCountsKey)
	if err != nil || raw == "" {
		return counts
	}
	_ = json.Unmarshal([]byte(raw), &counts)
	return counts
}

func (e *Engine) saveShopBuyCounts(pid uint32, counts map[string]uint32) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, shopNamespace, shopCountsKey, string(raw))
}

func (e *Engine) buildShopGridsProto(shopID uint32, counts map[string]uint32) []map[string]any {
	if e.tables == nil {
		return nil
	}
	shop, ok := e.tables.Shops[shopID]
	if !ok {
		return nil
	}
	gridDefs := append([]gamedata.ShopGridDef(nil), e.tables.ShopGrids[shop.GridID]...)
	sort.SliceStable(gridDefs, func(i, j int) bool { return gridDefs[i].Index < gridDefs[j].Index })
	out := make([]map[string]any, 0, len(gridDefs))
	for _, g := range gridDefs {
		bought := counts[shopCountKey(shopID, g.GridID)]
		poolID := g.ShopPoolID
		if bought == 0 && g.FirstBuyShopPool != 0 {
			poolID = g.FirstBuyShopPool
		}
		poolIndex, ok := e.shopPoolIndex(poolID, g)
		if !ok {
			log.Printf("[shop] warn: skip shop=%d grid=%d pool=%d because Shop.Pool has no matching entry", shopID, g.GridID, poolID)
			continue
		}
		out = append(out, map[string]any{
			"id":        shopID,
			"gridId":    g.GridID,
			"poolId":    poolID,
			"poolIndex": poolIndex,
			"buyTimes":  bought,
		})
	}
	return out
}

// shopPoolIndex 优先使用货架序号，其次是商品池内第一条有效序号，都不匹配时跳过该货架
//
// shopPoolIndex prefers the grid index, then the first valid in-pool index, and skips the grid when neither matches
func (e *Engine) shopPoolIndex(poolID uint32, grid gamedata.ShopGridDef) (uint32, bool) {
	entries := e.tables.ShopPools[poolID]
	if len(entries) == 0 {
		return 0, false
	}
	for _, entry := range entries {
		if entry.Index == grid.Index {
			return entry.Index, true
		}
	}
	for _, entry := range entries {
		if entry.Index != 0 {
			return entry.Index, true
		}
	}
	return 0, false
}

func (e *Engine) buildShopInitNoticePayload(pid uint32) map[string]any {
	payload := map[string]any{"status": "StatusCode_OK"}
	if e.tables == nil || len(e.tables.ShopOrder) == 0 {
		return payload
	}
	counts := e.loadShopBuyCounts(pid)
	shops := make([]map[string]any, 0, len(e.tables.ShopOrder))
	for _, shopID := range e.tables.ShopOrder {
		grids := e.buildShopGridsProto(shopID, counts)
		if len(grids) == 0 {
			continue
		}
		shops = append(shops, map[string]any{
			"shopId": shopID,
			"grids":  grids,
		})
	}
	if len(shops) > 0 {
		payload["playerShop"] = shops
	}
	return payload
}

func (e *Engine) handleShopInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	shopID := readUint32Field(req, "shopId")
	counts := e.loadShopBuyCounts(pid)
	grids := e.buildShopGridsProto(shopID, counts)

	_ = sess.SendJSON(1676, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"shopId": shopID,
		"grids":  grids,
	})
}

func (e *Engine) handleShopBuy(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	shopID := readUint32Field(req, "shopId")
	gridID := readUint32Field(req, "gridId")
	buyTimes := readUint32Field(req, "buyTimes")
	if buyTimes == 0 {
		buyTimes = 1
	}

	// 已购次数读改写、限购校验、扣费和发货放在同一把玩家锁内，避免并发购买相互覆盖
	// Purchase counts read-modify-write, limit checks, deduction, and grants share one player lock so concurrent buys do not overwrite each other
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	counts := e.loadShopBuyCounts(pid)
	key := shopCountKey(shopID, gridID)
	prevBought := counts[key]

	var gridDef gamedata.ShopGridDef
	var foundGrid bool
	if e.tables != nil {
		if shop, ok := e.tables.Shops[shopID]; ok {
			for _, g := range e.tables.ShopGrids[shop.GridID] {
				if g.GridID == gridID {
					gridDef = g
					foundGrid = true
					break
				}
			}
		}
	}
	if !foundGrid {
		_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
		return
	}
	if gridDef.BuyMaxCount >= 0 && int64(prevBought)+int64(buyTimes) > int64(gridDef.BuyMaxCount) {
		// BuyMaxCount 为负数表示不限购，非负时已购加本次不得超过上限
		// A negative BuyMaxCount means unlimited; a non-negative value caps the total of previous and current purchases
		_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
		return
	}

	poolID := gridDef.ShopPoolID
	if prevBought == 0 && gridDef.FirstBuyShopPool != 0 {
		poolID = gridDef.FirstBuyShopPool
	}
	poolIndex, ok := e.shopPoolIndex(poolID, gridDef)
	if !ok {
		log.Printf("[shop] warn: reject shop=%d grid=%d pool=%d because Shop.Pool has no matching entry", shopID, gridID, poolID)
		_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
		return
	}

	// 纪念章 MASTER 付费解锁商店（NewShopType==7）的商品条目 ItemID 为 0，表示不发货而是标记角色解锁
	// 扣费成功后同时写角色状态与 progression 账本，使 1480 与 2128 读取同一份付费结果
	// 该分支单独处理扣费、限购与角色解锁，避免落入普通商品的 BUY_LIMIT 与发货逻辑
	//
	// Memorial MASTER unlock shops (NewShopType==7) carry ItemID 0, meaning no item grant but a character unlock flag instead
	// A successful deduction writes both the character state and the progression ledger so 1480 and 2128 read the same paid result
	// This branch handles deduction, limits, and character unlock separately so it does not fall into the normal BUY_LIMIT and grant path
	shopDef, _ := e.tables.Shops[shopID]
	if shopDef.ShopType == 7 {
		if gridDef.BuyMaxCount >= 0 && prevBought >= uint32(gridDef.BuyMaxCount) {
			_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
			return
		}
		entry, ok := e.tables.FindShopPoolItem(poolID, poolIndex)
		if !ok {
			_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
			return
		}
		currencyID := entry.CurrencyID
		if currencyID == 0 {
			currencyID = e.shopCurrencyID(shopID)
		}
		if currencyID == 0 || entry.Price == 0 {
			_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
			return
		}
		totalCost := int64(entry.Price) * int64(buyTimes)
		paid, err := e.ConsumeItem(pid, currencyID, totalCost)
		if !paid || err != nil {
			_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, statusItemNotEnough))
			return
		}
		newBought := prevBought + buyTimes
		counts[key] = newBought
		_ = e.saveShopBuyCounts(pid, counts)

		charID := shopID - 1000000
		_ = e.MarkCharacterUnlockPaymentByCharID(pid, charID)
		_ = e.MarkCharacterAchievePaid(pid, charID)

		_ = sess.SendJSON(1678, pkt.Head.PacketID, map[string]any{
			"status": gachaStatusOK,
			"shopId": shopID,
			"grids": map[string]any{
				"id":        shopID,
				"gridId":    gridID,
				"poolId":    poolID,
				"poolIndex": poolIndex,
				"buyTimes":  newBought,
			},
			"items": []map[string]any{},
		})
		e.notifyCharacterUnlockPayment(sess, charID)
		_ = sess.SendJSON(1680, 0, map[string]any{"status": "StatusCode_OK", "shopId": []uint32{shopID}})
		return
	}

	var rewardItems []map[string]any
	entry, ok := e.tables.FindShopPoolItem(poolID, poolIndex)
	if !ok || entry.ItemID == 0 {
		// 缺少真实商品或商品序号无法匹配时拒绝购买，避免零扣费零发货却累计限购
		// Reject purchases without a configured item or matching entry so an empty grant cannot consume the purchase limit
		_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
		return
	}
	if entry.CurrencyID == 0 || entry.Price == 0 {
		// 商店未配置专属货币时使用 Info.ItemIDs 的首选货币，两种货币都缺失才拒绝购买
		//
		// A shop without a dedicated currency uses the first Info.ItemIDs entry, and purchases reject only when both are missing
		currencyID := entry.CurrencyID
		if currencyID == 0 {
			currencyID = e.shopCurrencyID(shopID)
		}
		if currencyID == 0 || entry.Price == 0 {
			log.Printf("[shop] warn: reject shop=%d grid=%d pool=%d index=%d because the price is incomplete", shopID, gridID, poolID, poolIndex)
			_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, shopStatusBuyLimit))
			return
		}
		totalCost := int64(entry.Price) * int64(buyTimes)
		paid, err := e.ConsumeItem(pid, currencyID, totalCost)
		if !paid || err != nil {
			// 扣费失败时立即终止，不发货也不更新已购次数
			// Stop immediately on a failed deduction so no item is granted and the purchase count stays unchanged
			_ = sess.SendJSON(1678, pkt.Head.PacketID, shopBuyErrorResponse(shopID, gridID, statusItemNotEnough))
			return
		}
	}
	qty := int64(entry.ItemNum)
	if qty <= 0 {
		qty = 1
	}
	qty *= int64(buyTimes)
	_, _, _ = e.GrantItem(pid, entry.ItemID, qty)
	// 回包道具在发货后按玩家实例构造，武器等专属道具因此带真实 instanceId，与 1400 PackNotice 的详情一致
	// Build reply items after granting so specialized items such as weapons carry a real instanceId, matching the 1400 PackNotice detail
	rewardItems = append(rewardItems, e.buildPackItemForPlayer(pid, entry.ItemID, qty))
	if entry.AddItemID != 0 && entry.AddItemNum > 0 {
		addQty := int64(entry.AddItemNum) * int64(buyTimes)
		_, _, _ = e.GrantItem(pid, entry.AddItemID, addQty)
		rewardItems = append(rewardItems, e.buildPackItemForPlayer(pid, entry.AddItemID, addQty))
	}

	newBought := prevBought + buyTimes
	counts[key] = newBought
	_ = e.saveShopBuyCounts(pid, counts)

	// 先回购买响应，使客户端购买回调先关闭确认弹窗并弹出奖励，再推送刷新通知更新货架显示
	// Send the purchase response first so the client callback closes the confirm popup and shows rewards before the refresh notice updates the shelf
	_ = sess.SendJSON(1678, pkt.Head.PacketID, map[string]any{
		"status": gachaStatusOK,
		"shopId": shopID,
		"grids": map[string]any{
			"id":        shopID,
			"gridId":    gridID,
			"poolId":    poolID,
			"poolIndex": poolIndex,
			"buyTimes":  newBought,
		},
		"items": rewardItems,
	})

	// 购买成功后向本人推送货架刷新通知，使客户端按服务端已购次数更新限购显示
	// A successful purchase pushes a shop refresh notice to the buyer so the client updates limit display from server-side counts
	_ = sess.SendJSON(1680, 0, map[string]any{"status": "StatusCode_OK", "shopId": []uint32{shopID}})
}

// shopCurrencyID 返回商店配置的首选货币，未配置货币时返回零值
//
// shopCurrencyID returns the first configured shop currency, or zero when the shop has no currency list
func (e *Engine) shopCurrencyID(shopID uint32) uint32 {
	if _, ok := e.tables.Shops[shopID]; !ok {
		return 0
	}
	rows, err := e.tables.LoadSheet("Shop", "Info")
	if err != nil {
		return 0
	}
	row := rows[int32(shopID)]
	if row == nil {
		return 0
	}
	field := row.Descriptor().Fields().ByName(protoreflect.Name("ItemIDs"))
	if field == nil || !field.IsList() {
		return 0
	}
	items := row.Get(field).List()
	if items.Len() == 0 {
		return 0
	}
	return uint32(items.Get(0).Int())
}

// shopBuyErrorResponse 构造购买失败回包，shopId 与 grids 按权威描述符回填以便客户端刷新货架
// shopBuyErrorResponse builds a failed purchase response with shopId and grids filled per the authoritative descriptor so the client can refresh the shelf
func shopBuyErrorResponse(shopID, gridID uint32, status string) map[string]any {
	return map[string]any{
		"status": status,
		"shopId": shopID,
		"grids": map[string]any{
			"id":        shopID,
			"gridId":    gridID,
			"poolId":    uint32(0),
			"poolIndex": uint32(0),
			"buyTimes":  uint32(0),
		},
		"items": []map[string]any{},
	}
}
