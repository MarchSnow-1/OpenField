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
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	shopNamespace = "shop"
	shopCountsKey = "buy_counts_json"
)

// shopCountKey 生成商店货架已购次数键，周期货架把周期标识写入键中，跨周期自然从不读取旧计数
// 永久货架沿用商店号与货架号组成的稳定键，使既有存档在升级后继续生效
//
// shopCountKey builds the purchase-count key for a shop grid, embedding the cycle for periodic grids so a new cycle never reads the old count
// Permanent grids keep the stable shop-and-grid key so existing saves continue to apply after an upgrade
func shopCountKey(shopID, gridID uint32, period string) string {
	if period == "" {
		return fmt.Sprintf("%d:%d", shopID, gridID)
	}
	return fmt.Sprintf("%d:%d:%s", shopID, gridID, period)
}

// shopPeriodKey 按货架刷新类型生成服务端周期键，2 为每日、3 为每周、4 为每月，其他值表示不按周期重置
// 周期边界使用服务端本地日历，客户端无法通过修改本地日期提前重置或绕过限购
//
// shopPeriodKey builds the server-side cycle key from the grid refresh type, where 2 is daily, 3 weekly, and 4 monthly; other values do not reset by cycle
// Boundaries follow the server local calendar so a client cannot reset early or bypass a limit by changing its local date
func shopPeriodKey(refreshType int32, now time.Time) string {
	switch refreshType {
	case 2:
		return "d" + now.Format("2006-01-02")
	case 3:
		return "w" + progressionWeekKey(now)
	case 4:
		return "m" + now.Format("2006-01")
	default:
		return ""
	}
}

// shopTime 返回引擎当前使用的服务端时间，测试可注入固定时钟以覆盖周期边界
//
// shopTime returns the server time used by the engine, and tests may inject a fixed clock to cover cycle boundaries
func (e *Engine) shopTime() time.Time {
	if e != nil && e.shopNow != nil {
		return e.shopNow()
	}
	return time.Now()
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
	// 旧存档损坏时按空计数自愈，避免一条坏 JSON 让玩家无法购买
	// A corrupt legacy archive falls back to empty counts so one bad JSON value cannot block purchases
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		return make(map[string]uint32)
	}
	if e.tables == nil {
		return counts
	}
	// 旧版周期货架只有 shop:grid 键，这里迁入当前周期并立即落库，使下一次周期读取自然从零开始
	// Legacy periodic grids only have a shop:grid key, so migrate it into the current cycle and persist now, letting the next cycle start from zero
	now := e.shopTime()
	dirty := false
	for _, shopID := range e.tables.ShopOrder {
		shop, ok := e.tables.Shops[shopID]
		if !ok {
			continue
		}
		for _, grid := range e.tables.ShopGrids[shop.GridID] {
			period := shopPeriodKey(grid.RefreshType, now)
			if period == "" {
				continue
			}
			currentKey := shopCountKey(shopID, grid.GridID, period)
			if _, exists := counts[currentKey]; exists {
				continue
			}
			legacyKey := shopCountKey(shopID, grid.GridID, "")
			bought, exists := counts[legacyKey]
			if !exists {
				continue
			}
			counts[currentKey] = bought
			delete(counts, legacyKey)
			dirty = true
		}
	}
	if dirty {
		_ = e.saveShopBuyCounts(pid, counts)
	}
	return counts
}

// shopBuyState 返回货架在当前周期的计数键与已购次数
// 旧版只有 shop:grid 键，周期货架发现该键时把它迁入当前周期，保留同周期合法购买，跨周期后自然从零开始
//
// shopBuyState returns the current-cycle count key and purchased count for a grid
// Legacy archives only have the shop:grid key; for periodic grids this migrates it into the current cycle, preserving a legitimate same-cycle purchase while a later cycle starts from zero
func shopBuyState(counts map[string]uint32, shopID uint32, grid gamedata.ShopGridDef, now time.Time) (string, uint32) {
	period := shopPeriodKey(grid.RefreshType, now)
	currentKey := shopCountKey(shopID, grid.GridID, period)
	if period == "" {
		return currentKey, counts[currentKey]
	}
	if bought, ok := counts[currentKey]; ok {
		return currentKey, bought
	}
	legacyKey := shopCountKey(shopID, grid.GridID, "")
	bought, ok := counts[legacyKey]
	if !ok {
		return currentKey, 0
	}
	counts[currentKey] = bought
	delete(counts, legacyKey)
	return currentKey, bought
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
	now := e.shopTime()
	gridDefs := append([]gamedata.ShopGridDef(nil), e.tables.ShopGrids[shop.GridID]...)
	sort.SliceStable(gridDefs, func(i, j int) bool { return gridDefs[i].Index < gridDefs[j].Index })
	out := make([]map[string]any, 0, len(gridDefs))
	for _, g := range gridDefs {
		_, bought := shopBuyState(counts, shopID, g, now)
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
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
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
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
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
	counts := e.loadShopBuyCounts(pid)
	key, prevBought := shopBuyState(counts, shopID, gridDef, e.shopTime())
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
	if entry.Price > 0 && entry.CurrencyID == 0 {
		// 付费商品省略专属货币时使用 Info.ItemIDs 的首选货币，免费商品的 Price 为 0 时不进入扣费分支
		//
		// A paid item without a dedicated currency uses the first Info.ItemIDs entry, while a free item has Price 0 and skips deduction
		currencyID := entry.CurrencyID
		if currencyID == 0 {
			currencyID = e.shopCurrencyID(shopID)
		}
		if currencyID == 0 {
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
