// 本文件实现基于静态配置表 Gacha.bytes 的抽卡系统（卡池列表、单抽/十连、保底计数、自选 UP 与抽卡历史分页）
// 各卡池保底进度与历史记录以 JSON 持久化到 player_kv（namespace="gacha"）
//
// This file implements the gacha system backed by Gacha.bytes (banner list, single/ten draws, pity counter, optional UP selection, and paginated records)
// Per-banner pity progress and draw history are persisted as JSON in player_kv (namespace="gacha")
package game

import (
	"context"
	"encoding/json"
	"log"
	"math/rand"
	"strconv"
	"time"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	gachaNamespace  = "gacha"
	gachaStateKey   = "state_v2_json"
	gachaHistoryKey = "history_json"
	gachaPityLimit  = 60
	gachaPageSize   = 5
)

// 抽卡附加奖励在 GlobalConfig 中的键前缀，按品质拼出 Gacha_*_Quality{0..4}_Reward
// Gacha bonus key prefixes in GlobalConfig; appending the quality forms Gacha_*_Quality{0..4}_Reward
const (
	gachaPosterRewardKeyPrefix            = "Gacha_Poster_Quality"
	gachaCharacterRewardKeyPrefix         = "Gacha_Character_Quality"
	gachaFullStarCharacterRewardKeyPrefix = "Gacha_Character_FullStarQuality"
)

// 抽卡与商店共用的状态码字面量，取自 net_full_descriptor_set.bytes 的 StatusCode 枚举名
//
// Status literals shared by gacha and shop flows, using the StatusCode enum names from net_full_descriptor_set.bytes
const (
	gachaStatusOK             = "StatusCode_OK"
	statusItemNotEnough       = "StatusCode_ITEM_NOT_ENOUGH"
	gachaStatusTypeNotExist   = "StatusCode_GACHA_TYPE_NOT_EXIST"
	gachaStatusAlreadyPick    = "StatusCode_GACHA_ALREADY_FULL_PICK"
	gachaStatusFullPickAbsent = "StatusCode_GACHA_FULL_PICK_NOT_EXIST"
	gachaStatusItemNotExist   = "StatusCode_GACHA_ITEM_NOT_EXIST"
	shopStatusBuyLimit        = "StatusCode_SHOP_GRID_BUY_NUM_LIMIT"
)

// GachaBannerState 记录玩家在单个卡池上的累计抽数、保底计数与自选目标
//
// GachaBannerState tracks a player's total draws, pity counter, and optional UP selection for one gacha banner
type GachaBannerState struct {
	GachaID       uint32 `json:"gacha_id"`
	GachaTimes    uint32 `json:"gacha_times"`
	Guarantee     uint32 `json:"guarantee"`
	HasFullPick   bool   `json:"has_full_pick"`
	OptionalUp    uint32 `json:"optional_up"`
	OptionalValue uint32 `json:"optional_value"`
	ChoosePoolID  uint32 `json:"choose_pool_id"`
}

// GachaRecordEntry 记录单次抽卡结果供 1450 GachaRecordRsp 分页查询
//
// GachaRecordEntry stores one gacha draw result for paginated 1450 GachaRecordRsp queries
type GachaRecordEntry struct {
	GachaID   uint32 `json:"gacha_id"`
	ItemID    uint32 `json:"item_id"`
	GachaTime int64  `json:"gacha_time"`
}

func (s GachaBannerState) toProtoMap(def gamedata.GachaDef) map[string]any {
	m := map[string]any{
		"gachaId":    s.GachaID,
		"gachaTimes": s.GachaTimes,
	}
	if def.BigGuaranteePoolID != 0 {
		m["guarantee"] = s.Guarantee
	} else {
		m["optionalValue"] = s.OptionalValue
	}
	if s.HasFullPick {
		m["hasFullPick"] = true
	}
	if def.IsFree {
		m["isFree"] = true
	}
	if s.OptionalUp != 0 {
		m["optionalUpItem"] = s.OptionalUp
	}
	if s.OptionalValue != 0 {
		m["optionalValue"] = s.OptionalValue
	}
	if s.ChoosePoolID != 0 {
		m["choose_pool_id"] = s.ChoosePoolID
	}
	return m
}

// gachaErrorResponse 构造抽卡失败回包，重复型字段用空数组、结构体字段用零值对象占位
// gachaErrorResponse builds a failed draw response, filling repeated fields with empty arrays and message fields with zero-value objects
func gachaErrorResponse(status string) map[string]any {
	return map[string]any{
		"status": status,
		"items":  []map[string]any{},
		"info":   map[string]any{"gachaId": uint32(0), "gachaTimes": uint32(0)},
	}
}

func (e *Engine) loadGachaStates(pid uint32) map[uint32]GachaBannerState {
	states := make(map[uint32]GachaBannerState)
	if e.store == nil || pid == 0 {
		return states
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, gachaNamespace, gachaStateKey)
	if err != nil || raw == "" {
		return states
	}
	var list []GachaBannerState
	if err := json.Unmarshal([]byte(raw), &list); err == nil {
		for _, s := range list {
			if s.GachaID != 0 {
				states[s.GachaID] = s
			}
		}
	}
	return states
}

func (e *Engine) saveGachaStates(pid uint32, states map[uint32]GachaBannerState) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	list := make([]GachaBannerState, 0, len(states))
	for _, s := range states {
		list = append(list, s)
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, gachaNamespace, gachaStateKey, string(raw))
}

func (e *Engine) loadGachaHistory(pid uint32) []GachaRecordEntry {
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, gachaNamespace, gachaHistoryKey)
	if err != nil || raw == "" {
		return nil
	}
	var records []GachaRecordEntry
	_ = json.Unmarshal([]byte(raw), &records)
	return records
}

func (e *Engine) saveGachaHistory(pid uint32, records []GachaRecordEntry) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	if len(records) > 500 {
		records = records[len(records)-500:]
	}
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, gachaNamespace, gachaHistoryKey, string(raw))
}

// gachaCap 返回卡池的保底上限：优先取 Gacha 表 MaxTimes，缺省为 gachaPityLimit
//
// gachaCap returns the pity cap of a banner, preferring the Gacha table MaxTimes and defaulting to gachaPityLimit
func gachaCap(def gamedata.GachaDef) uint32 {
	if def.MaxTimes > 0 {
		return def.MaxTimes
	}
	return gachaPityLimit
}

// gachaStateFor 取出玩家在某卡池的进度；从未抽过时 Guarantee 初始为保底上限
//
// gachaStateFor returns a player's progress on a banner; a fresh banner starts with Guarantee at the cap
func (e *Engine) gachaStateFor(states map[uint32]GachaBannerState, id uint32) GachaBannerState {
	if st, ok := states[id]; ok {
		return st
	}
	var def gamedata.GachaDef
	if e.tables != nil {
		def = e.tables.Gachas[id]
	}
	return GachaBannerState{GachaID: id, Guarantee: gachaCap(def)}
}

// isBannerActive 判断卡池在当前服务端时间是否处于开放状态
// 无时间限制的常驻池/新手池始终开放（新手池抽满 MaxTimes 后关闭）；配置了起止时间的限定 UP 池按时间窗口判断
//
// isBannerActive reports whether a gacha banner is currently open at now
// Permanent/starter banners stay open (until MaxTimes is reached), while timed UP banners are checked against their OpeningTime/ClosingTime window
func isBannerActive(def gamedata.GachaDef, st GachaBannerState, now time.Time) bool {
	if def.MaxTimes > 0 && st.GachaTimes >= def.MaxTimes {
		return false
	}
	if def.OpeningTime == "" && def.ClosingTime == "" {
		return true
	}
	const layout = "2006-01-02 15:04:05"
	if def.OpeningTime != "" {
		if t, err := time.ParseInLocation(layout, def.OpeningTime, now.Location()); err == nil && now.Before(t) {
			return false
		}
	}
	if def.ClosingTime != "" {
		if t, err := time.ParseInLocation(layout, def.ClosingTime, now.Location()); err == nil && now.After(t) {
			return false
		}
	}
	return true
}

func (e *Engine) handleGachaList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	states := e.loadGachaStates(pid)
	now := time.Now()

	var gachas []map[string]any
	if e.tables != nil {
		gachas = make([]map[string]any, 0, len(e.tables.GachaOrder))
		for _, id := range e.tables.GachaOrder {
			def := e.tables.Gachas[id]
			st := e.gachaStateFor(states, id)
			if !isBannerActive(def, st, now) {
				continue
			}
			gachas = append(gachas, st.toProtoMap(def))
		}
	}

	log.Printf("[game] GachaList pid=%d count=%d ids=%v", pid, len(gachas), func() []uint32 {
		ids := make([]uint32, 0, len(gachas))
		for _, g := range gachas {
			if id, ok := g["gachaId"].(uint32); ok {
				ids = append(ids, id)
			}
		}
		return ids
	}())
	_ = sess.SendJSON(1444, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"gachas": gachas,
	})
}

const gachaTopQuality = 4

// gachaRewardKey 按品质拼出抽卡附加奖励的 GlobalConfig 键，品质超出 0-4 时按边界取值
// The quality suffix is clamped to 0-4 so a draw never builds a key absent from the client table
func gachaRewardKey(prefix string, quality uint32) string {
	if quality > 4 {
		quality = 4
	}
	return prefix + strconv.FormatUint(uint64(quality), 10) + "_Reward"
}

// gachaConfiguredReward 读取「物品编号:数量」形式的附加奖励，键缺失或数值非法时返回 false
// gachaConfiguredReward reads a bonus stored as "item_id:count", returning false when the key is missing or malformed
func gachaConfiguredReward(tables *gamedata.Tables, key string) (uint32, uint32, bool) {
	if tables == nil {
		return 0, 0, false
	}
	values := tables.GlobalInts(key)
	if len(values) != 2 || values[0] <= 0 || values[0] > int64(^uint32(0)) || values[1] <= 0 || values[1] > int64(^uint32(0)) {
		return 0, 0, false
	}
	return uint32(values[0]), uint32(values[1]), true
}

// gachaCurrencyExtra 发放一份附加货币并构造 1446 extras 条目
// gachaCurrencyExtra grants one bonus currency and builds its 1446 extras entry
func (e *Engine) gachaCurrencyExtra(pid, itemID, count uint32) map[string]any {
	_, _, _ = e.GrantItem(pid, itemID, int64(count))
	return map[string]any{
		"itemId":   itemID,
		"itemTag":  "EBagItemTag_Currency",
		"baseItem": map[string]any{"itemId": itemID, "num": strconv.FormatUint(uint64(count), 10)},
	}
}

// gachaCharacterIsFullStar 判断抽到的角色在发放前是否已达到星级上限
// 角色未拥有或星级表不可用时返回 false，因此首抽仍按普通品质奖励发放
//
// gachaCharacterIsFullStar reports whether the drawn character has already reached the star cap before the grant
// An unowned character or an unavailable star table returns false, so the first draw still uses the normal quality reward
func (e *Engine) gachaCharacterIsFullStar(pid, itemID uint32) bool {
	if e.tables == nil {
		return false
	}
	var charID uint32
	for id, def := range e.tables.Characters {
		if def.ItemID == itemID || id == itemID {
			charID = id
			break
		}
	}
	if charID == 0 {
		return false
	}
	ch, owned := e.loadCharacters(pid)[charID]
	if !owned {
		return false
	}
	_, maxStar := e.charStarCost(charID, ch.Star)
	return maxStar > 0 && ch.Star >= maxStar
}

// gachaLegalItems 汇总一个卡池允许自选的道具 ID 集合
// 满额自选取 OptionalPoolID 白名单，未配置时退化为 BigGuaranteePoolID 与 CharacterID1/2/3 对应的道具
// UP 选择取 BigGuaranteePoolID 与 CharacterID1/2/3 对应的道具
//
// gachaLegalItems collects the item IDs that a banner allows as optional picks
// A full pick uses the OptionalPoolID whitelist and falls back to BigGuaranteePoolID plus the item IDs of CharacterID1/2/3 when unconfigured
// An UP selection uses BigGuaranteePoolID plus the item IDs of CharacterID1/2/3
func (e *Engine) gachaLegalItems(def gamedata.GachaDef, includeOptionalPool bool) map[uint32]bool {
	legal := make(map[uint32]bool)
	if e.tables == nil {
		return legal
	}
	addPool := func(poolID uint32) {
		for _, entry := range e.tables.GachaRewardPools[poolID] {
			if entry.ItemID != 0 {
				legal[entry.ItemID] = true
			}
		}
	}
	if includeOptionalPool && def.OptionalPoolID != 0 {
		addPool(def.OptionalPoolID)
	}
	if def.BigGuaranteePoolID != 0 {
		addPool(def.BigGuaranteePoolID)
	}
	for _, charID := range []uint32{def.CharacterID1, def.CharacterID2, def.CharacterID3} {
		if charID == 0 {
			continue
		}
		if ch, ok := e.tables.Characters[charID]; ok {
			if ch.ItemID != 0 {
				legal[ch.ItemID] = true
			}
		} else {
			legal[charID] = true
		}
	}
	return legal
}

// gachaDrawCost 返回一次抽卡请求的抽取次数、消耗道具 ID 与实付数量
// 单抽按 Method1Count 计次并使用 ConsumeItem1ID/Num，十连按 Method2Count 计次并使用 ConsumeItem2ID/Num
// 表中的 ConsumeItemXNum 已是一次请求的实付总量，例如新手池十连 8 张券，因此不再按抽取次数相乘
// 消耗道具 ID 为 0 表示该次抽取免费
//
// gachaDrawCost returns the draw count, currency item ID, and total price for one gacha request
// A single draw uses Method1Count and ConsumeItem1ID/Num while a ten-pull uses Method2Count and ConsumeItem2ID/Num
// ConsumeItemXNum in the table is the total price of the request, for example eight tickets for a starter ten-pull, so it is not multiplied by the draw count
// A zero currency item ID means the draw is free
func gachaDrawCost(def gamedata.GachaDef, isSingle bool) (drawCount uint32, costItemID uint32, costNum int64) {
	if isSingle {
		drawCount = def.Method1Count
		costItemID = def.ConsumeItem1ID
		costNum = int64(def.ConsumeItem1Num)
	} else {
		drawCount = def.Method2Count
		costItemID = def.ConsumeItem2ID
		costNum = int64(def.ConsumeItem2Num)
	}
	if drawCount == 0 {
		drawCount = 1
	}
	return drawCount, costItemID, costNum
}

func (e *Engine) pickGachaItem(def gamedata.GachaDef, st *GachaBannerState) (uint32, uint32) {
	st.GachaTimes++
	if st.Guarantee > 0 {
		st.Guarantee--
	}

	isSSR := st.Guarantee == 0 || rand.Intn(100) < 3
	if isSSR {
		st.Guarantee = gachaCap(def)
		if st.OptionalUp != 0 {
			return st.OptionalUp, gachaTopQuality
		}
		if e.tables != nil && def.BigGuaranteePoolID != 0 {
			if entries := e.tables.GachaRewardPools[def.BigGuaranteePoolID]; len(entries) > 0 {
				return entries[rand.Intn(len(entries))].ItemID, gachaTopQuality
			}
		}
		if def.CharacterID1 != 0 {
			if e.tables != nil {
				if ch, ok := e.tables.Characters[def.CharacterID1]; ok && ch.ItemID != 0 {
					return ch.ItemID, gachaTopQuality
				}
			}
		}
	}

	if e.tables != nil {
		poolIDs := e.tables.GachaPoolLinks[def.Method1ID]
		var candidates []uint32
		for _, pid := range poolIDs {
			for _, entry := range e.tables.GachaRewardPools[pid] {
				candidates = append(candidates, entry.ItemID)
			}
		}
		if len(candidates) > 0 {
			itemID := candidates[rand.Intn(len(candidates))]
			quality := uint32(3)
			if itemDef, ok := e.tables.Items[itemID]; ok && itemDef.Quality > 0 {
				quality = itemDef.Quality
			}
			return itemID, quality
		}
	}
	return 107, 3
}

func (e *Engine) handleGacha(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gachaID := readUint32Field(req, "gachaId")
	isSingle, _ := req["isSingle"].(bool)

	// 同一玩家的扣道具、保底计数和抽卡历史写入置于同一把锁下，避免并发连抽相互覆盖
	// Item consumption, pity counters, and draw-history writes share one lock so concurrent draws on a player do not overwrite each other
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	// 未配置或已关闭的卡池按零值配置抽卡会绕过扣费，先在锁内确认卡池有效且当前开放
	// Drawing against an unconfigured or closed banner would use a zero-value cost, so confirm the banner exists and is open inside the lock
	if e.tables == nil {
		_ = sess.SendJSON(1446, pkt.Head.PacketID, gachaErrorResponse(gachaStatusTypeNotExist))
		return
	}
	def, exists := e.tables.Gachas[gachaID]
	if !exists {
		_ = sess.SendJSON(1446, pkt.Head.PacketID, gachaErrorResponse(gachaStatusTypeNotExist))
		return
	}
	states := e.loadGachaStates(pid)
	st := e.gachaStateFor(states, gachaID)
	if !isBannerActive(def, st, time.Now()) {
		_ = sess.SendJSON(1446, pkt.Head.PacketID, gachaErrorResponse(gachaStatusTypeNotExist))
		return
	}

	drawCount, costItemID, costNum := gachaDrawCost(def, isSingle)
	if costItemID != 0 && costNum > 0 {
		ok, err := e.ConsumeItem(pid, costItemID, costNum)
		if !ok || err != nil {
			// 扣道具失败时立即终止，不推进保底、不写抽卡历史也不发放任何物品
			// Stop immediately on a failed deduction so the pity counter, draw history, and grants stay untouched
			_ = sess.SendJSON(1446, pkt.Head.PacketID, gachaErrorResponse(statusItemNotEnough))
			return
		}
	}

	history := e.loadGachaHistory(pid)
	nowSec := time.Now().Unix()

	results := make([]map[string]any, 0, drawCount)
	for i := uint32(0); i < drawCount; i++ {
		itemID, quality := e.pickGachaItem(def, &st)
		history = append(history, GachaRecordEntry{
			GachaID:   gachaID,
			ItemID:    itemID,
			GachaTime: nowSec,
		})
		results = append(results, e.grantAndBuildGachaResult(pid, gachaID, itemID, quality, i+1))
	}

	states[gachaID] = st
	_ = e.saveGachaStates(pid, states)
	_ = e.saveGachaHistory(pid, history)

	_ = sess.SendJSON(1446, pkt.Head.PacketID, map[string]any{
		"status": gachaStatusOK,
		"items":  results,
		"info":   st.toProtoMap(def),
	})
}

// grantAndBuildGachaResult 发放一次抽卡物品并构造 ItemDetail（含海报、角色、武器、时装与附赠货币）
//
// grantAndBuildGachaResult grants one gacha pull item and builds its ItemDetail (poster, character, weapon, fashion, and bonus currencies)
func (e *Engine) grantAndBuildGachaResult(pid, gachaID, itemID, quality, seq uint32) map[string]any {
	tag := ""
	if e.tables != nil {
		tag = e.tables.ItemTagForID(itemID)
	}
	var mainItem map[string]any
	var extras []map[string]any

	switch tag {
	case "EBagItemTag_Poster":
		_, _, _ = e.GrantItem(pid, itemID, 1)
		instID := uint32(time.Now().Unix()%100000)*10 + seq
		mainItem = map[string]any{
			"itemId":  itemID,
			"itemTag": tag,
			"poster": map[string]any{
				"instanceId": instID,
				"posterId":   itemID,
				"star":       uint32(1),
			},
		}
		bonusID, bonusCount := uint32(111), uint32(20)
		secondaryCount := uint32(50)
		if quality >= gachaTopQuality {
			secondaryCount = 500
		} else {
			bonusID, bonusCount = 112, 15
		}
		if id, count, ok := gachaConfiguredReward(e.tables, gachaRewardKey(gachaPosterRewardKeyPrefix, quality)); ok {
			bonusID, bonusCount = id, count
		}
		extras = []map[string]any{
			e.gachaCurrencyExtra(pid, bonusID, bonusCount),
			e.gachaCurrencyExtra(pid, 107, secondaryCount),
		}
	case "EBagItemTag_Card":
		bonusID, bonusCount := uint32(111), uint32(3)
		keyPrefix := gachaCharacterRewardKeyPrefix
		// 已达星级上限的重复角色按 FullStar 档位发奖，其余角色按品质档位发奖
		// A repeat draw on a maxed character uses the FullStar tier, while other draws use the quality tier
		if e.gachaCharacterIsFullStar(pid, itemID) {
			keyPrefix = gachaFullStarCharacterRewardKeyPrefix
		}
		if id, count, ok := gachaConfiguredReward(e.tables, gachaRewardKey(keyPrefix, quality)); ok {
			bonusID, bonusCount = id, count
		}
		_, _, _ = e.GrantItem(pid, itemID, 1)
		mainItem = map[string]any{
			"itemId":  itemID,
			"itemTag": tag,
			"character": map[string]any{
				"characterId": itemID,
				"level":       uint32(1),
				"breakLv":     uint32(1),
				"star":        uint32(1),
			},
		}
		extras = []map[string]any{
			e.gachaCurrencyExtra(pid, bonusID, bonusCount),
			e.gachaCurrencyExtra(pid, 107, 500),
		}
	case "EBagItemTag_Weapon":
		_, _, _ = e.GrantItem(pid, itemID, 1)
		instID := uint32(time.Now().Unix()%100000)*10 + seq
		mainItem = map[string]any{
			"itemId":  itemID,
			"itemTag": tag,
			"weapon": map[string]any{
				"instanceId": instID,
				"weaponId":   itemID,
				"level":      uint32(1),
				"star":       uint32(1),
			},
		}
	default:
		_, _, _ = e.GrantItem(pid, itemID, 1)
		detail := e.buildSinglePackItem(itemID, 1)
		detail["extraQuality"] = quality
		return detail
	}

	out := map[string]any{
		"mainItem":     mainItem,
		"extraQuality": quality,
	}
	if len(extras) > 0 && gachaID != 4000 {
		out["extras"] = extras
	}
	return out
}

func (e *Engine) handleGachaFullPick(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gachaID := readUint32Field(req, "gachaId")
	itemID := readUint32Field(req, "itemId")

	// 自选发放与已选标记写入加玩家锁，避免并发请求重复发放或丢失标记
	// The optional pick grant and its flag write share the player lock to avoid duplicate grants or a lost flag under concurrent requests
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	if e.tables == nil {
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusTypeNotExist, "item": []map[string]any{}})
		return
	}
	def, exists := e.tables.Gachas[gachaID]
	if !exists {
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusTypeNotExist, "item": []map[string]any{}})
		return
	}
	states := e.loadGachaStates(pid)
	st := e.gachaStateFor(states, gachaID)
	if st.HasFullPick {
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusAlreadyPick, "item": []map[string]any{}})
		return
	}
	if st.GachaTimes == 0 {
		// 满额自选是首次抽卡后的奖励，未抽过卡的玩家不能凭空领取
		// A full pick is the reward after the first draw, so a player without draws cannot claim it
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusFullPickAbsent, "item": []map[string]any{}})
		return
	}
	if !e.gachaLegalItems(def, true)[itemID] {
		// itemID 不在该池自选白名单时拒绝发放，避免客户端指定任意道具
		// Reject item IDs outside the banner's optional whitelist so clients cannot name arbitrary items
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusItemNotExist, "item": []map[string]any{}})
		return
	}
	if def.OptionalNum > 0 && st.OptionalValue >= def.OptionalNum {
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusAlreadyPick, "item": []map[string]any{}})
		return
	}

	_, _, err := e.GrantItem(pid, itemID, 1)
	if err != nil {
		_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{"status": gachaStatusFullPickAbsent, "item": []map[string]any{}})
		return
	}
	st.GachaID = gachaID
	st.HasFullPick = true
	st.OptionalValue++
	states[gachaID] = st
	_ = e.saveGachaStates(pid, states)

	_ = sess.SendJSON(1448, pkt.Head.PacketID, map[string]any{
		"status": gachaStatusOK,
		"item":   []map[string]any{e.buildSinglePackItem(itemID, 1)},
	})
}

func (e *Engine) handleGachaRecord(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gachaID := readUint32Field(req, "gachaId")
	page := readUint32Field(req, "page")
	if page == 0 {
		page = 1
	}

	history := e.loadGachaHistory(pid)
	filtered := make([]GachaRecordEntry, 0, len(history))
	for i := len(history) - 1; i >= 0; i-- {
		if gachaID == 0 || history[i].GachaID == gachaID {
			filtered = append(filtered, history[i])
		}
	}

	totalPage := uint32((len(filtered) + gachaPageSize - 1) / gachaPageSize)
	start := int(page-1) * gachaPageSize
	var pageRecords []map[string]any
	if start < len(filtered) {
		end := start + gachaPageSize
		if end > len(filtered) {
			end = len(filtered)
		}
		pageRecords = make([]map[string]any, 0, end-start)
		for _, rec := range filtered[start:end] {
			pageRecords = append(pageRecords, map[string]any{
				"gachaId":   rec.GachaID,
				"itemId":    rec.ItemID,
				"gachaTime": strconv.FormatInt(rec.GachaTime, 10),
			})
		}
	}

	_ = sess.SendJSON(1450, pkt.Head.PacketID, map[string]any{
		"status":    "StatusCode_OK",
		"gachaId":   gachaID,
		"page":      page,
		"totalPage": totalPage,
		"records":   pageRecords,
	})
}

func (e *Engine) handleOptionalUpPoolItem(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gachaID := readUint32Field(req, "gacha_id")
	itemID := readUint32Field(req, "item_id")
	poolID := readUint32Field(req, "poo_id")

	// 自选 UP 与卡池选择的写入加玩家锁，避免并发修改互相覆盖
	// Optional UP and banner selection writes take the player lock so concurrent updates do not overwrite each other
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	if e.tables == nil {
		_ = sess.SendJSON(2208, pkt.Head.PacketID, map[string]any{"status": gachaStatusTypeNotExist, "info": map[string]any{"gachaId": uint32(0), "gachaTimes": uint32(0)}})
		return
	}
	def, exists := e.tables.Gachas[gachaID]
	if !exists || !e.gachaLegalItems(def, false)[itemID] {
		// 卡池不存在或 itemID 不在该池 UP 候选集合内时拒绝，SSR 不会因非法自选必出指定道具
		// Reject unknown banners and item IDs outside the banner's UP candidates so an illegal selection cannot force a specific SSR
		_ = sess.SendJSON(2208, pkt.Head.PacketID, map[string]any{"status": gachaStatusItemNotExist, "info": map[string]any{"gachaId": gachaID, "gachaTimes": uint32(0)}})
		return
	}
	if poolID != 0 {
		validPool := false
		for _, linked := range e.tables.GachaPoolLinks[def.Method1ID] {
			if linked == poolID {
				validPool = true
				break
			}
		}
		if !validPool {
			_ = sess.SendJSON(2208, pkt.Head.PacketID, map[string]any{"status": gachaStatusTypeNotExist, "info": map[string]any{"gachaId": gachaID, "gachaTimes": uint32(0)}})
			return
		}
	}

	states := e.loadGachaStates(pid)
	st := e.gachaStateFor(states, gachaID)
	st.GachaID = gachaID
	st.OptionalUp = itemID
	st.OptionalValue++
	if poolID != 0 {
		st.ChoosePoolID = poolID
	}
	states[gachaID] = st
	_ = e.saveGachaStates(pid, states)

	_ = sess.SendJSON(2208, pkt.Head.PacketID, map[string]any{
		"status": gachaStatusOK,
		"info":   st.toProtoMap(def),
	})
}

func (e *Engine) handleChooseGacha(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gachaID := readUint32Field(req, "gacha_id")
	choosePool := readUint32Field(req, "choose_gacha_pool")

	// 自选卡池写入加玩家锁，避免与同玩家的其他抽卡写入交错
	// Banner selection writes take the player lock so they do not interleave with other gacha writes on the same player
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	states := e.loadGachaStates(pid)
	st := e.gachaStateFor(states, gachaID)
	st.GachaID = gachaID
	st.ChoosePoolID = choosePool
	states[gachaID] = st
	_ = e.saveGachaStates(pid, states)

	_ = sess.SendJSON(4544, pkt.Head.PacketID, map[string]any{
		"status":            "StatusCode_OK",
		"gacha_id":          gachaID,
		"choose_gacha_pool": choosePool,
	})
}
