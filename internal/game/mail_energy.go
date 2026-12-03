// 本文件实现玩家邮件收发、增量通知与领取（1121/1122/1125/1126/1128）及能量/体力查询与购买（1051/1053/1621/1623）
// 默认按分类分封为玩家下发全量可堆叠物品（每项 10000 个），领取时批量落库并分片推送 1400 PackNotice，避免邮件界面卡顿
//
// This file implements player mail listing, incremental notices, and claiming (1121/1122/1125/1126/1128) plus energy/vitality queries and purchases (1051/1053/1621/1623)
// Default mails grant 10,000 of all stackable items grouped into categorized batches and persist claims atomically with chunked 1400 PackNotice pushes
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"openfield/internal/netx"
)

const (
	mailNamespace    = "mail"
	mailStoreKey     = "mails_v2_json"
	mailDefaultCount = int64(10000)
	mailMaxPerBatch  = 150

	buyNamespace      = "energy_vitality"
	buyStateKey       = "buy_state_json"
	energyBuyItemID   = uint32(11)
	vitalityBuyItemID = uint32(10)

	// 两个配置键各含多档“币种ID:价格:产出数量”，档位数即每日限购数
	//
	// Each config key holds tiers encoded as "currency_id:price:grant_count", and the tier count is the daily purchase limit
	buyDefaultCurrencyID = uint32(102)
	buyDefaultCost       = int64(60)
	buyDefaultGain       = int64(60)
	buyDefaultTierCount  = uint32(10)
	energyBuyConfigKey   = "Player_Energy_Buy_Times"
	vitalityBuyConfigKey = "Player_Vitality_Buy_Times"
)

// MailRewardItem 描述邮件附件中的单个道具奖励
//
// MailRewardItem describes one attached item reward inside a player mail
type MailRewardItem struct {
	ItemID uint32 `json:"item_id"`
	Count  int64  `json:"count"`
}

// PlayerMail 记录玩家单封邮件的标题、正文、状态与附件列表
//
// PlayerMail stores one player mail record with title, content, state, and attachments
type PlayerMail struct {
	MailID     uint32           `json:"mail_id"`
	State      string           `json:"state"`
	Sender     string           `json:"sender"`
	SendTime   int64            `json:"send_time"`
	Title      string           `json:"title"`
	Content    string           `json:"content"`
	OverdueDay uint32           `json:"overdue_day"`
	Rewards    []MailRewardItem `json:"rewards"`
}

func (m PlayerMail) toProtoMap(e *Engine) map[string]any {
	rewards := make([]map[string]any, 0, len(m.Rewards))
	for _, r := range m.Rewards {
		if !e.validMailReward(r) {
			continue
		}
		rewards = append(rewards, e.buildSinglePackItem(r.ItemID, r.Count))
	}
	return map[string]any{
		"mail_id":          m.MailID,
		"model_id":         uint32(0),
		"mail_state":       m.State,
		"sender":           m.Sender,
		"send_time":        strconv.FormatInt(m.SendTime, 10),
		"title":            m.Title,
		"content":          m.Content,
		"overdueDay":       m.OverdueDay,
		"reward":           rewards,
		"is_questionnaire": false,
		"collect_status":   false,
	}
}

// validMailReward 在邮件展示与发货前校验道具表及六类实例配置，避免无效 ItemDetail 触发客户端空引用
// 未知道具与缺失实例配置的条目会被跳过，角色配置同时接受 CharacterID 与 CharacterDef.ItemID 两种映射
//
// validMailReward validates the item table and six instance categories before a mail reward is shown or granted
// Unknown items and entries without instance configuration are skipped, accepting both CharacterID and CharacterDef.ItemID mappings
func (e *Engine) validMailReward(reward MailRewardItem) bool {
	if reward.ItemID == 0 || reward.Count <= 0 {
		return false
	}
	if e.tables == nil {
		log.Printf("[game] skip mail reward item %d: Item table is unavailable", reward.ItemID)
		return false
	}
	if _, ok := e.tables.Items[reward.ItemID]; !ok {
		log.Printf("[game] skip mail reward item %d: item is not in Item table", reward.ItemID)
		return false
	}
	tag := e.tables.ItemTagForID(reward.ItemID)
	if tag == "EBagItemTag_Card" || tag == "EBagItemTag_Character" {
		charID, ok := e.mailCharacterID(reward.ItemID)
		if !ok || charID == 0 {
			log.Printf("[game] skip character item %d: characterId=%d is not in Character table", reward.ItemID, charID)
			return false
		}
		return true
	}
	if !e.mailInstanceConfigured(tag, reward.ItemID) {
		log.Printf("[game] skip mail reward item %d: %s configuration is missing", reward.ItemID, tag)
		return false
	}
	return true
}

// mailInstanceConfigured 校验武器、护甲、映象、宝藏、宠物与角色卡对应的客户端配置
// BaseItem 与时装不走这里的实例配置查询，道具表有效性由 validMailReward 单独校验
//
// mailInstanceConfigured checks client configuration for weapon, armor, poster, treasure, pet, and character-card instances
// BaseItem and outfit entries bypass these instance lookups, while validMailReward separately checks the Item table
func (e *Engine) mailInstanceConfigured(tag string, itemID uint32) bool {
	if e.tables == nil || itemID == 0 {
		return false
	}
	switch tag {
	case "EBagItemTag_Weapon":
		if _, ok := e.tables.Weapons[itemID]; ok {
			return true
		}
		_, ok := e.tables.WeaponByItemID[itemID]
		return ok
	case "EBagItemTag_Armor":
		if _, ok := e.tables.Armors[itemID]; ok {
			return true
		}
		_, ok := e.tables.ArmorByItemID[itemID]
		return ok
	case "EBagItemTag_Poster":
		return e.tables.Posters[itemID]
	case "EBagItemTag_TreasureMap":
		return e.treasureIDConfigured(itemID)
	case "EBagItemTag_Pet":
		rows, err := e.tables.LoadSheet("Pet", "Pet")
		if err != nil {
			return false
		}
		_, ok := rows[int32(itemID)]
		return ok
	default:
		return true
	}
}

// mailCharacterID 解析角色卡道具对应的角色 ID，并确认角色配置实际存在
//
// mailCharacterID resolves a character-card item to an existing character configuration ID
func (e *Engine) mailCharacterID(itemID uint32) (uint32, bool) {
	if e.tables == nil {
		return 0, false
	}
	if _, ok := e.tables.Characters[itemID]; ok {
		return itemID, true
	}
	for charID, def := range e.tables.Characters {
		if def.ItemID == itemID {
			return charID, true
		}
	}
	return 0, false
}

// sendMailNotice 推送单封新增邮件，删除通知不携带 mail 字段以匹配客户端 OnMailNotice 的读取路径
//
// sendMailNotice pushes one added mail, while deletion notices omit mail to match the client OnMailNotice path
func (e *Engine) sendMailNotice(sess *netx.Session, mail *PlayerMail, deletedMailID uint32) {
	if sess == nil {
		return
	}
	payload := map[string]any{"status": "StatusCode_OK"}
	if mail != nil {
		payload["mail"] = mail.toProtoMap(e)
	}
	if deletedMailID != 0 {
		payload["deleted_mail_id"] = deletedMailID
	}
	_ = sess.SendJSON(1128, 0, payload)
}

// filterExpiredMails 按 Unix 秒发送时间与 overdueDay 划分有效邮件和到期邮件
//
// filterExpiredMails partitions mails by their Unix-second send time and overdueDay duration
func filterExpiredMails(mails []PlayerMail, now int64) ([]PlayerMail, []uint32) {
	kept := make([]PlayerMail, 0, len(mails))
	var expired []uint32
	for _, mail := range mails {
		if mail.OverdueDay > 0 && mail.SendTime > 0 && now >= mail.SendTime+int64(mail.OverdueDay)*86400 {
			expired = append(expired, mail.MailID)
			continue
		}
		kept = append(kept, mail)
	}
	return kept, expired
}

// GrantMail 在玩家锁内去重并持久化新增邮件，在线时推送 1128 ReceiveMailNotice
// 同一 mailId 已存在时拒绝重复写入和推送
//
// GrantMail deduplicates and persists a new mail under the player lock, then pushes 1128 ReceiveMailNotice when online
// An existing mailId rejects both the write and the push
func (e *Engine) GrantMail(playerID uint32, mail PlayerMail) error {
	if playerID == 0 || mail.MailID == 0 {
		return fmt.Errorf("invalid player_id or mail_id")
	}
	e.lockPlayer(playerID)
	defer e.unlockPlayer(playerID)

	mails := e.loadMails(playerID)
	for _, existing := range mails {
		if existing.MailID == mail.MailID {
			return fmt.Errorf("mail %d already exists", mail.MailID)
		}
	}
	now := time.Now().Unix()
	if mail.SendTime <= 0 {
		mail.SendTime = now
	}
	rewards := make([]MailRewardItem, 0, len(mail.Rewards))
	for _, reward := range mail.Rewards {
		if e.validMailReward(reward) {
			rewards = append(rewards, reward)
		}
	}
	mail.Rewards = rewards
	kept, expired := filterExpiredMails(mails, now)
	kept = append(kept, mail)
	if err := e.saveMails(playerID, kept); err != nil {
		return err
	}
	if sess, online := e.getOnlineSession(playerID); online {
		for _, mailID := range expired {
			e.sendMailNotice(sess, nil, mailID)
		}
		e.sendMailNotice(sess, &mail, 0)
	}
	return nil
}

func isStackableSupplyTag(tag int32) bool {
	switch tag {
	case 1, 4, 8, 9, 10, 12, 13, 14, 15, 18, 19, 23, 25, 26, 29, 30, 32, 34, 35, 38, 45, 46, 51, 53, 55, 58:
		return true
	default:
		return false
	}
}

// buildWelcomeMail 构造不含全物品补给的常规欢迎邮件
// 常规服新号只收到这封邮件，避免一键领取全物品×10000 击穿经济系统
//
// buildWelcomeMail builds the regular welcome mail without all-items supplies
// New accounts on regular servers only receive this mail so claiming all items x10000 cannot bypass the economy
func (e *Engine) buildWelcomeMail() []PlayerMail {
	return []PlayerMail{
		{
			MailID:     1,
			State:      "MailState_UNREAD",
			Sender:     "OpenField",
			SendTime:   time.Now().Unix(),
			Title:      "Welcome to OpenField",
			Content:    "Welcome to OpenField",
			OverdueDay: 30,
		},
	}
}

func (e *Engine) buildDefaultSupplyMails() []PlayerMail {
	// 全物品补给仅在纪念服开关开启时注入，常规服回退到常规欢迎邮件
	// All-items supply mails are injected only when the memorial server switch is enabled, otherwise the regular welcome mail is used
	if e.cfg != nil && !e.cfg.Gameplay.MemorialSupplyMail {
		return e.buildWelcomeMail()
	}
	now := time.Now().Unix()
	if e.tables == nil || len(e.tables.Items) == 0 {
		return e.buildWelcomeMail()
	}

	type category struct {
		title string
		tags  map[int32]bool
	}
	categories := []category{
		{title: "全货币与抽卡补给 x10000", tags: map[int32]bool{9: true, 32: true, 35: true}},
		{title: "全角色养成与碎片 x10000", tags: map[int32]bool{4: true, 18: true, 19: true, 23: true, 25: true}},
		{title: "全染料食物与生活物资 x10000", tags: map[int32]bool{10: true, 13: true, 15: true, 26: true, 29: true, 30: true, 45: true, 46: true, 55: true, 58: true}},
		{title: "全基础材料补给 x10000", tags: map[int32]bool{8: true}},
		{title: "全家园家具补给 x10000", tags: map[int32]bool{34: true}},
		{title: "全礼包配方与道具 x10000", tags: map[int32]bool{1: true, 12: true, 14: true, 38: true, 51: true, 53: true}},
	}

	var mails []PlayerMail
	nextID := uint32(1)
	for _, cat := range categories {
		var ids []uint32
		for id, def := range e.tables.Items {
			if isStackableSupplyTag(def.BagItemTag) && cat.tags[def.BagItemTag] {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		totalChunks := (len(ids) + mailMaxPerBatch - 1) / mailMaxPerBatch
		for c := 0; c < totalChunks; c++ {
			start := c * mailMaxPerBatch
			end := start + mailMaxPerBatch
			if end > len(ids) {
				end = len(ids)
			}
			rewards := make([]MailRewardItem, 0, end-start)
			for _, id := range ids[start:end] {
				rewards = append(rewards, MailRewardItem{ItemID: id, Count: mailDefaultCount})
			}
			title := cat.title
			if totalChunks > 1 {
				title = fmt.Sprintf("%s (%d/%d)", cat.title, c+1, totalChunks)
			}
			mails = append(mails, PlayerMail{
				MailID:     nextID,
				State:      "MailState_UNREAD",
				Sender:     "OpenField",
				SendTime:   now,
				Title:      title,
				Content:    "OpenField 全物品调试补给，每项 10000 个，可直接一键领取。",
				OverdueDay: 30,
				Rewards:    rewards,
			})
			nextID++
		}
	}
	return mails
}

func (e *Engine) loadMails(pid uint32) []PlayerMail {
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, mailNamespace, mailStoreKey); err == nil && raw != "" {
			var mails []PlayerMail
			if err := json.Unmarshal([]byte(raw), &mails); err == nil {
				for i := range mails {
					if mails[i].State == "MailState_READ" {
						mails[i].State = "MailState_READED"
					}
				}
				return mails
			}
		}
	}
	mails := e.buildDefaultSupplyMails()
	e.saveMails(pid, mails)
	return mails
}

func (e *Engine) saveMails(pid uint32, mails []PlayerMail) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := json.Marshal(mails)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, mailNamespace, mailStoreKey, string(raw))
}

func (e *Engine) handleGetMails(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	mails := e.loadMails(pid)
	mails, expiredIDs := filterExpiredMails(mails, time.Now().Unix())
	if len(expiredIDs) > 0 {
		if err := e.saveMails(pid, mails); err != nil {
			_ = sess.SendJSON(1122, pkt.Head.PacketID, map[string]any{"status": "StatusCode_SYS_ERR"})
			return
		}
	}
	out := make([]map[string]any, 0, len(mails))
	for _, m := range mails {
		out = append(out, m.toProtoMap(e))
	}
	_ = sess.SendJSON(1122, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"mails":  out,
	})
	for _, mailID := range expiredIDs {
		e.sendMailNotice(sess, nil, mailID)
	}
}

func (e *Engine) handleOperateMails(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	opType, _ := req["operate_type"].(string)
	mailID := readUint32Field(req, "mail_id")

	// 邮件领取全链路在玩家锁内完成，避免并发请求同时读到 UNCLAIM 状态而重复发货
	// The whole mail operation runs under the player lock so concurrent requests cannot both read an UNCLAIM state and grant twice
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	mails, expiredIDs := filterExpiredMails(e.loadMails(pid), time.Now().Unix())
	var batchGrants []MailRewardItem
	var claimed []map[string]any
	var deletedIDs []uint32
	var changedMails []PlayerMail
	kept := make([]PlayerMail, 0, len(mails))

	for _, m := range mails {
		target := mailID == 0 || m.MailID == mailID
		if !target {
			kept = append(kept, m)
			continue
		}
		switch opType {
		case "MailOperateType_READ":
			if m.State == "MailState_UNREAD" {
				if len(m.Rewards) > 0 {
					m.State = "MailState_UNCLAIM"
				} else {
					m.State = "MailState_READED"
				}
			}
			changedMails = append(changedMails, m)
			kept = append(kept, m)
		case "MailOperateType_CLAIM", "MailOperateType_CLAIM_ALL":
			if m.State != "MailState_CLAIMED" {
				for _, r := range m.Rewards {
					if !e.validMailReward(r) {
						continue
					}
					batchGrants = append(batchGrants, r)
					if len(claimed) < 120 {
						claimed = append(claimed, e.buildSinglePackItem(r.ItemID, r.Count))
					}
				}
				m.State = "MailState_CLAIMED"
				changedMails = append(changedMails, m)
			}
			kept = append(kept, m)
		case "MailOperateType_DELETE_ALL_READED":
			if m.State == "MailState_READED" || m.State == "MailState_CLAIMED" {
				deletedIDs = append(deletedIDs, m.MailID)
			} else {
				kept = append(kept, m)
			}
		default:
			kept = append(kept, m)
		}
	}
	// 先持久化状态变更再发货：写盘失败时不发货，避免状态未落盘却已发奖造成重复领取
	// Persist the state change before granting: a failed write grants nothing, avoiding rewards issued without a persisted claim
	if len(changedMails) > 0 || len(deletedIDs) > 0 || len(expiredIDs) > 0 {
		if err := e.saveMails(pid, kept); err != nil {
			_ = sess.SendJSON(1126, pkt.Head.PacketID, map[string]any{"status": "StatusCode_SYS_ERR"})
			return
		}
	}
	if len(batchGrants) > 0 {
		if err := e.GrantItemsBatch(pid, batchGrants); err != nil {
			_ = sess.SendJSON(1126, pkt.Head.PacketID, map[string]any{"status": "StatusCode_SYS_ERR"})
			return
		}
	}

	out := make([]map[string]any, 0, len(changedMails))
	for _, m := range changedMails {
		out = append(out, m.toProtoMap(e))
	}
	_ = sess.SendJSON(1126, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"mails":            out,
		"claim_result":     claimed,
		"deleted_mail_ids": deletedIDs,
		"operate_type":     opType,
	})
	for _, mailID := range deletedIDs {
		e.sendMailNotice(sess, nil, mailID)
	}
	for _, mailID := range expiredIDs {
		e.sendMailNotice(sess, nil, mailID)
	}
}

// dailyBuyState 记录玩家当日体力与活力的已购买次数，日期变化时计数自动归零
//
// dailyBuyState tracks the player's daily energy and vitality purchase counts, which reset when the calendar day changes
type dailyBuyState struct {
	Day            string `json:"day"`
	EnergyBuyNum   uint32 `json:"energy_buy_num"`
	VitalityBuyNum uint32 `json:"vitality_buy_num"`
}

// buyDayKey 返回当前日期的本地日历日键，用于每日次数重置
//
// buyDayKey returns the local calendar day key used for daily count resets
func buyDayKey(now time.Time) string {
	return now.Format("2006-01-02")
}

// loadDailyBuyState 读取并校验持久化购买状态，日期与今日不一致时返回全新的计数
//
// loadDailyBuyState reads persisted state and returns fresh counts when the stored day differs from today
func (e *Engine) loadDailyBuyState(pid uint32) dailyBuyState {
	var state dailyBuyState
	if e.store == nil || pid == 0 {
		return state
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, buyNamespace, buyStateKey)
	if err != nil || raw == "" {
		return state
	}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return dailyBuyState{}
	}
	if state.Day != buyDayKey(time.Now()) {
		return dailyBuyState{}
	}
	return state
}

// saveDailyBuyState 将当日购买次数写入存档，供后续请求与每日重置使用
//
// saveDailyBuyState persists the daily purchase counts for later requests and the daily reset
func (e *Engine) saveDailyBuyState(pid uint32, state dailyBuyState) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(state); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, buyNamespace, buyStateKey, string(raw))
	}
}

// buyTier 描述单次购买使用的币种、单价与产出数量
//
// buyTier holds the currency, unit price, and grant count of one purchase tier
type buyTier struct {
	currency uint32
	cost     int64
	gain     int64
}

// buyTiers 从 GlobalConfig 解析指定键的购买档位，单档格式为“币种ID:价格:产出数量”
//
// buyTiers parses the purchase tiers of one GlobalConfig key, with each tier encoded as "currency_id:price:grant_count"
func (e *Engine) buyTiers(key string) []buyTier {
	fallback := buyTier{currency: buyDefaultCurrencyID, cost: buyDefaultCost, gain: buyDefaultGain}
	tiers := make([]buyTier, buyDefaultTierCount)
	for i := range tiers {
		tiers[i] = fallback
	}
	if e == nil || e.tables == nil {
		return tiers
	}
	raw := e.tables.GlobalConfig[key]
	if raw == "" {
		return tiers
	}
	parsed := make([]buyTier, 0, strings.Count(raw, ",")+1)
	for _, field := range strings.Split(raw, ",") {
		parts := strings.Split(strings.TrimSpace(field), ":")
		if len(parts) != 3 {
			parsed = append(parsed, fallback)
			continue
		}
		currency, currErr := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 32)
		cost, costErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		gain, gainErr := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		if currErr != nil || costErr != nil || gainErr != nil || currency == 0 || cost <= 0 || gain <= 0 {
			parsed = append(parsed, fallback)
			continue
		}
		parsed = append(parsed, buyTier{currency: uint32(currency), cost: cost, gain: gain})
	}
	if len(parsed) == 0 {
		return tiers
	}
	return parsed
}

// purchaseEnergyOrVitality 在玩家锁内完成每日限购校验、货币扣费与发货并回包真实购买次数
// 购买成功后写入买入道具的全量余额与递增后的当日次数，任一步失败则不改次数且不发货
//
// purchaseEnergyOrVitality validates the daily limit, deducts currency, grants the item, and replies with the real count under the player lock
// A successful purchase returns the full item balance and incremented daily count, while any failure leaves the count and grants untouched
func (e *Engine) purchaseEnergyOrVitality(sess *netx.Session, pkt netx.Packet, itemID uint32, rspID uint32, countField string) {
	pid, _ := sess.PlayerInfo()
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	configKey := energyBuyConfigKey
	if itemID == vitalityBuyItemID {
		configKey = vitalityBuyConfigKey
	}
	tiers := e.buyTiers(configKey)
	state := e.loadDailyBuyState(pid)
	state.Day = buyDayKey(time.Now())
	bought := state.EnergyBuyNum
	if itemID == vitalityBuyItemID {
		bought = state.VitalityBuyNum
	}
	// 按当日已购次数选档，超出档位数即达到当日限购
	// The tier index follows the daily purchase count, and a count beyond the tier list means the daily limit is reached
	if bought >= uint32(len(tiers)) {
		_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
			"status":   shopStatusBuyLimit,
			countField: bought,
		})
		return
	}
	tier := tiers[bought]
	ok, err := e.ConsumeItem(pid, tier.currency, tier.cost)
	if !ok || err != nil {
		// 余额不足或扣费失败时立即返回，不发货也不递增当日次数
		// Return immediately when balance is insufficient or deduction fails, granting nothing and leaving the count unchanged
		_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
			"status":   statusItemNotEnough,
			countField: bought,
		})
		return
	}
	total, _, _ := e.GrantItem(pid, itemID, tier.gain)
	bought++
	if itemID == vitalityBuyItemID {
		state.VitalityBuyNum = bought
	} else {
		state.EnergyBuyNum = bought
	}
	e.saveDailyBuyState(pid, state)
	_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
		"status":   gachaStatusOK,
		countField: bought,
		"items":    []map[string]any{e.buildSinglePackItem(itemID, total)},
	})
}

func (e *Engine) handlePlayerEnergyInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	inv := e.loadInventory(pid)
	cur := inv[energyBuyItemID]
	state := e.loadDailyBuyState(pid)
	_ = sess.SendJSON(1052, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"energyBuyNum": state.EnergyBuyNum,
		"energyItem":   e.buildSinglePackItem(energyBuyItemID, cur),
	})
}

func (e *Engine) handlePlayerEnergyBuy(sess *netx.Session, pkt netx.Packet) {
	e.purchaseEnergyOrVitality(sess, pkt, energyBuyItemID, 1054, "energyBuyNum")
}

func (e *Engine) handlePlayerVitality(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	inv := e.loadInventory(pid)
	cur := inv[vitalityBuyItemID]
	state := e.loadDailyBuyState(pid)
	_ = sess.SendJSON(1622, pkt.Head.PacketID, map[string]any{
		"status":         "StatusCode_OK",
		"vitalityBuyNum": state.VitalityBuyNum,
		"items":          []map[string]any{e.buildSinglePackItem(vitalityBuyItemID, cur)},
	})
}

func (e *Engine) handlePlayerVitalityBuy(sess *netx.Session, pkt netx.Packet) {
	e.purchaseEnergyOrVitality(sess, pkt, vitalityBuyItemID, 1624, "vitalityBuyNum")
}
