// 本文件实现 Generic 二维通道分派、GM 指令与商业化状态流
// 请求按响应 opcode 与 generic_msg_id 二维分派，商业化状态写入统一存储接口的 player_kv
//
// This file implements the Generic two-dimensional channel dispatcher, GM commands, and commerce state flows
// Requests are dispatched by response opcode and generic_msg_id, while commerce state is persisted in player_kv through the unified store
package game

import (
	"context"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"openfield/internal/config"
	"openfield/internal/netx"
)

// Generic 通道响应编号，客户端按通道号关联回调
// Generic response opcodes are selected by channel number so the client correlates callbacks correctly
const (
	genericRspGameA  uint32 = 2302
	genericRspGameB  uint32 = 2304
	genericRspSceneA uint32 = 2306
	genericRspSceneB uint32 = 2308
)

// GenericMsgId 数值取自协议描述集，按 (通道, gid) 二维分派避免同名 id 串台
// GenericMsgId numbers come from the descriptor set and dispatch uses the (channel, gid) pair to avoid collisions
const (
	genericMsgDuration     uint32 = 1
	genericMsgDungeonMulti uint32 = 2
	genericMsgBeaconReady  uint32 = 3
	// genericMsgWeatherForecast 是 2308 的天气预报子类型，客户端按每条 param 的 int_value 小时与 string_value 天气名读取
	//
	// genericMsgWeatherForecast is the 2308 weather forecast subtype whose client reads the hour from int_value and the weather name from string_value
	genericMsgWeatherForecast uint32 = 4
	genericMsgDyeScheme       uint32 = 5
	genericMsgEmotionMoon     uint32 = 6
	genericMsgResetDye        uint32 = 7
	genericMsgGetPrefer       uint32 = 8
	genericMsgSetPrefer       uint32 = 9
)

// genericRoomDurationSeconds 是 2304 时长查询在缺少房间开始时间时使用的默认对局时长
// 房间存在真实开始时间时应由房间状态计算剩余秒数，这里的常量只作为无房间时的兜底值
//
// genericRoomDurationSeconds is the fallback match duration used by the 2304 duration query when no room start time is available
// A live room should derive the remaining seconds from its own start time, so this constant only covers the roofless case
const genericRoomDurationSeconds int64 = 600

// 商业化状态码与默认奖励值取自 11_commerce.md 与协议描述集
// Commerce status codes and default reward values follow 11_commerce.md and the protocol descriptor set
const (
	commerceAlreadyGot = "StatusCode_AlreadyGotReward"
	commerceMonthLimit = "StatusCode_MOON_CARD_DAYS_LIMIT"
	commerceRedeemNo   = "StatusCode_REDEMPTION_CODE_NOT_EXIST"
	commerceRedeemUsed = "StatusCode_REDEMPTION_CODE_USED"
	commerceRedeemMax  = "StatusCode_REDEMPTION_CODE_NUM_IS_MAX"
	commerceInheritNo  = "StatusCode_INHERITCODE_NOT_EXIST"
)

// 战令兜底上限只在 BattlePass 表缺少对应条目或字段时使用
// 正式上限由 battlePassLimits 从 BattlePassConfigure.MaxExp 与 BattlePassLevelUps 推导
//
// Battle-pass fallback caps apply only when the BattlePass table has no matching entry or field
// Live caps come from BattlePassConfigure.MaxExp and BattlePassLevelUps through battlePassLimits
const (
	battlePassExpPerBuy       uint32 = 1000
	battlePassDefaultMaxExp   uint32 = 15000
	battlePassDefaultMaxLevel uint32 = 15
	redemptionExampleCode            = "EXAMPLE2026"
	redemptionMemorialCode           = "MEMORIAL2026"
	redemptionInheritCode            = "EXAMPLEINHERIT"
	redemptionRecallCode             = "EXAMPLERECALL"
)

// monthCardCurrencyConfigKey 是 GlobalConfig 中月卡每日奖励的键，值按“物品编号:数量”解析
// 奖励物品由该键的配置值决定
//
// monthCardCurrencyConfigKey is the GlobalConfig key of the month card daily reward, parsed as "item_id:count"
// The granted item is decided by the configured value of this key
const monthCardCurrencyConfigKey = "MoonCard_Rveryday_Currency"

// 码奖励类型用于从服务端运营配置中选取对应清单
// Code reward kinds select the matching list from server operation config
const (
	codeRewardKindRedemption = "redemption code"
	codeRewardKindInherit    = "inherit code"
	codeRewardKindRecall     = "recall code"
)

// commerceNamespaces 集中定义各商业化模块在 player_kv 中的命名空间
// commerceNamespaces centralizes player_kv namespaces used by commerce modules
const (
	preferChannelNamespace = "prefer_channel"
	dyeSchemeNamespace     = "dye_scheme"
	monthCardNamespace     = "month_card"
	battlePassNamespace    = "battle_pass"
	redemptionNamespace    = "redemption"
	inheritNamespace       = "inherit_code"
	recallNamespace        = "recall_code"
)

// commerceMemoryState 在 store 不可用时保存进程内的键值兜底状态
// commerceMemoryState holds process-local key-value fallback state when the store is unavailable
type commerceMemoryState struct {
	mu sync.Mutex
	kv map[string]string
}

// commerceFallbackState 返回当前引擎惰性创建的进程内兜底状态
// 引擎为空时返回 nil，调用方据此跳过兜底读写
//
// commerceFallbackState returns the calling engine's lazily created process-local fallback state
// A nil engine returns nil, and callers skip the fallback read or write in that case
func (e *Engine) commerceFallbackState() *commerceMemoryState {
	if e == nil {
		return nil
	}
	e.commerceMemOnce.Do(func() {
		e.commerceMem = &commerceMemoryState{kv: make(map[string]string)}
	})
	return e.commerceMem
}

func commerceKey(namespace string, pid uint32, key string) string {
	return namespace + ":" + strconv.FormatUint(uint64(pid), 10) + ":" + key
}

func commerceLoad(e *Engine, pid uint32, namespace, key string) string {
	if pid == 0 {
		return ""
	}
	if e != nil && e.store != nil {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, namespace, key); err == nil {
			return raw
		}
	}
	fallback := e.commerceFallbackState()
	if fallback == nil {
		return ""
	}
	fallback.mu.Lock()
	defer fallback.mu.Unlock()
	return fallback.kv[commerceKey(namespace, pid, key)]
}

func commerceSave(e *Engine, pid uint32, namespace, key, value string) {
	if pid == 0 {
		return
	}
	if fallback := e.commerceFallbackState(); fallback != nil {
		fallback.mu.Lock()
		fallback.kv[commerceKey(namespace, pid, key)] = value
		fallback.mu.Unlock()
	}
	if e != nil && e.store != nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, namespace, key, value)
	}
}

func pInt(v int64) map[string]any {
	return map[string]any{
		"param_type": "COMMON_PARAM_TYPE_INT",
		"int_value":  v,
	}
}

func commonParamInt(params []any, index int) int64 {
	if index < 0 || index >= len(params) {
		return 0
	}
	param, ok := params[index].(map[string]any)
	if !ok {
		return 0
	}
	return readInt64Field(param, "int_value")
}

func replyGeneric(sess *netx.Session, packetID, rspID, gid uint32, status string, params []map[string]any) {
	if params == nil {
		params = []map[string]any{}
	}
	_ = sess.SendJSON(rspID, packetID, map[string]any{
		"status":         status,
		"generic_msg_id": gid,
		"params":         params,
	})
}

// HandleGeneric 按 (rspID, gid) 二维分派 Generic 请求，未覆盖的 gid 按通道回显
// HandleGeneric dispatches Generic requests by the (rspID, gid) pair and echoes uncovered ids per channel
func HandleGeneric(e *Engine, mp *MPManager, sess *netx.Session, pkt netx.Packet, rspID uint32) {
	req := e.decodeReqMap(pkt)
	gid := readUint32Field(req, "generic_msg_id")
	pid, _ := sess.PlayerInfo()
	params, _ := req["params"].([]any)

	switch rspID {
	case genericRspGameA:
		switch gid {
		case genericMsgDungeonMulti:
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK,
				[]map[string]any{pInt(commonParamInt(params, 0))})
		case genericMsgDyeScheme:
			schemeID := commonParamInt(params, 0)
			key := strconv.FormatInt(schemeID, 10)
			unlocked := commerceLoad(e, pid, dyeSchemeNamespace, key) == "1"
			if !unlocked {
				prior := commerceLoad(e, pid, dyeSchemeNamespace, "list")
				if prior != "" {
					prior += ","
				}
				commerceSave(e, pid, dyeSchemeNamespace, "list", prior+key)
				commerceSave(e, pid, dyeSchemeNamespace, key, "1")
			}
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK,
				[]map[string]any{pInt(schemeID)})
		case genericMsgResetDye:
			commerceSave(e, pid, dyeSchemeNamespace, "reset", "1")
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, nil)
		case genericMsgGetPrefer:
			channel := int64(0)
			if v := commerceLoad(e, pid, preferChannelNamespace, "channel"); v != "" {
				channel, _ = strconv.ParseInt(v, 10, 64)
			}
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK,
				[]map[string]any{pInt(channel)})
		case genericMsgSetPrefer:
			channel := commonParamInt(params, 0)
			if channel < 0 {
				replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpBadReq, nil)
				return
			}
			commerceSave(e, pid, preferChannelNamespace, "channel", strconv.FormatInt(channel, 10))
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK,
				[]map[string]any{pInt(channel)})
		default:
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, nil)
		}
	case genericRspGameB:
		if gid == genericMsgEmotionMoon {
			_ = sess.SendJSON(rspID, pkt.Head.PacketID, map[string]any{
				"status":         mpOK,
				"generic_msg_id": gid,
				"params":         []map[string]any{pInt(2), pInt(5)},
			})
			return
		}
		// 2304 gid=1 是时长查询，客户端 OnSetDuration 强读 Params[0].IntValue，空 params 会让它读不到时长
		//
		// Opcode 2304 gid 1 is a duration query whose client handler requires Params[0].IntValue, so empty params would leave it unset
		if gid == genericMsgDuration {
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, GenericDurationParams(genericRoomDurationSeconds))
			return
		}
		replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, nil)
	case genericRspSceneA:
		if gid == genericMsgBeaconReady {
			if mp == nil || !mp.SetMemberReady(e, pid, commonParamInt(params, 0) != 0) {
				replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpNotInTeam, nil)
				return
			}
			// 客户端 UpdateReadyStateRsp 在 Status==OK 后读 Params[0].BoolValue，因此必须下发 BOOL 类型参数
			//
			// The client UpdateReadyStateRsp reads Params[0].BoolValue after Status is OK, so the reply must carry a BOOL typed param
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK,
				GenericReadyParams(commonParamInt(params, 0) != 0))
			return
		}
		replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, nil)
	case genericRspSceneB:
		// 2308 gid=4 是天气预报，客户端逐条读取 param 的小时与天气名，其余 gid 仍按请求回显
		//
		// Opcode 2308 gid 4 is the weather forecast whose client reads the hour and weather name per param, other gids still echo the request
		if gid == genericMsgWeatherForecast {
			replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, GenericWeatherForecastParams(time.Now()))
			return
		}
		replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, copyGenericParams(req))
	default:
		replyGeneric(sess, pkt.Head.PacketID, rspID, gid, mpOK, nil)
	}
}

func copyGenericParams(req map[string]any) []map[string]any {
	items, _ := req["params"].([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if param, ok := item.(map[string]any); ok {
			out = append(out, param)
		}
	}
	return out
}

// HandleGmCode 处理 1013 GM 指令，按分号拆分并回 1014
// HandleGmCode handles the 1013 GM command request, splits commands by semicolon, and replies with 1014
func HandleGmCode(e *Engine, sess *netx.Session, pkt netx.Packet) {
	if e == nil || e.cfg == nil || !e.cfg.Server.OpenGM {
		_ = sess.SendJSON(1014, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "result": "", "online_players": []uint32{}, "reward_infos": []any{},
		})
		return
	}
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	results := make([]string, 0)
	for _, raw := range strings.Split(readStringField(req, "param"), ";") {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "add_item":
			if len(fields) < 3 {
				results = append(results, "bad add_item")
				continue
			}
			itemID, err1 := strconv.ParseUint(fields[1], 10, 32)
			num, err2 := strconv.ParseInt(fields[2], 10, 64)
			if err1 != nil || err2 != nil || itemID == 0 || num <= 0 {
				results = append(results, "bad add_item")
				continue
			}
			e.GrantItem(pid, uint32(itemID), num)
			results = append(results, "added "+fields[1]+" x"+fields[2])
		case "goto_scene":
			if len(fields) < 2 {
				results = append(results, "bad goto_scene")
				continue
			}
			sceneID, err := strconv.ParseUint(fields[1], 10, 32)
			if err != nil {
				results = append(results, "bad goto_scene")
				continue
			}
			channel := uint32(1)
			if len(fields) >= 3 {
				if ch, err := strconv.ParseUint(fields[2], 10, 32); err == nil && ch > 0 {
					channel = uint32(ch)
				}
			}
			e.enterSceneAndBroadcast(sess, uint32(sceneID), channel)
			results = append(results, "goto "+fields[1]+" ch "+strconv.FormatUint(uint64(channel), 10))
		case "unlock_all":
			unlocked := 0
			if e.tables != nil {
				for charID := range e.tables.Characters {
					if e.EnsureCharacter(pid, charID) {
						unlocked++
					}
				}
			}
			results = append(results, "unlocked "+strconv.Itoa(unlocked))
		case "reconnectTest":
			results = append(results, "reconnectTest")
		default:
			results = append(results, "unknown:"+fields[0])
		}
	}
	_ = sess.SendJSON(1014, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "result": strings.Join(results, ";"),
		"online_players": e.OnlinePlayerIDs(), "reward_infos": []any{},
	})
}

// OnlinePlayerIDs 返回当前在线玩家编号列表供 GM 回包使用
// OnlinePlayerIDs returns currently online player IDs for the GM response
func (e *Engine) OnlinePlayerIDs() []uint32 {
	e.sessionsMu.RLock()
	ids := make([]uint32, 0, len(e.onlineByPID))
	for pid := range e.onlineByPID {
		ids = append(ids, pid)
	}
	e.sessionsMu.RUnlock()
	return ids
}

// HandleCreatePayOrder 处理 2101 直购下单请求，纪念模式模拟免费发货，否则回不可用状态
// HandleCreatePayOrder handles the 2101 pay order request, granting free goods in memorial mode and rejecting otherwise
func HandleCreatePayOrder(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	if e == nil || e.cfg == nil || !e.cfg.Server.MemorialMode {
		_ = sess.SendJSON(2102, pkt.Head.PacketID, map[string]any{
			"status":    mpFail,
			"orderId":   "",
			"resultStr": "Payment is not available on this server",
		})
		return
	}
	req := e.decodeReqMap(pkt)
	shopID := readUint32Field(req, "shopId")
	orderID := "example-" + strconv.FormatUint(uint64(pid), 10) + "-" +
		strconv.FormatInt(time.Now().UnixNano(), 10)
	_ = sess.SendJSON(2102, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "orderId": orderID, "resultStr": "",
	})
	_ = sess.SendJSON(2104, 0, map[string]any{
		"status": mpOK, "shopId": shopID, "grids": map[string]any{},
		"orderId": orderID, "items": []any{}, "toPlayerId": pid,
	})
}

// monthCardDailyReward 从 GlobalConfig 读取月卡每日奖励的直接物品与数量
// 配置键缺失、数值非法或数量非正时返回 false，调用方据此拒绝领取而不发放臆造奖励
//
// monthCardDailyReward reads the direct item and count of the month card daily reward from GlobalConfig
// A missing key, invalid number, or non-positive count returns false so callers reject the claim instead of inventing a reward
func (e *Engine) monthCardDailyReward() (config.RewardGrant, bool) {
	if e == nil || e.tables == nil {
		log.Printf("[commerce] warn: reject month card reward because client tables are unavailable")
		return config.RewardGrant{}, false
	}
	values := e.tables.GlobalInts(monthCardCurrencyConfigKey)
	if len(values) < 2 || values[0] <= 0 || values[0] > int64(^uint32(0)) || values[1] <= 0 {
		log.Printf("[commerce] warn: reject month card reward because %s is missing or invalid", monthCardCurrencyConfigKey)
		return config.RewardGrant{}, false
	}
	return config.RewardGrant{ItemID: uint32(values[0]), Count: values[1]}, true
}

// commerceCodeRewards 读取并校验指定码类型的服务端运营奖励清单
// 空清单或条目物品编号与数量非法时返回 false，调用方据此拒绝兑换而不发货
//
// commerceCodeRewards reads and validates the server operation reward list for one code kind
// An empty list or an entry with an invalid item ID or count returns false so callers reject the redemption instead of granting rewards
func (e *Engine) commerceCodeRewards(kind string) ([]config.RewardGrant, bool) {
	var configured []config.RewardGrant
	if e != nil && e.cfg != nil {
		switch kind {
		case codeRewardKindRedemption:
			configured = e.cfg.Commerce.RedemptionCodeReward
		case codeRewardKindInherit:
			configured = e.cfg.Commerce.InheritCodeReward
		case codeRewardKindRecall:
			configured = e.cfg.Commerce.RecallCodeReward
		}
	}
	grants := make([]config.RewardGrant, 0, len(configured))
	for _, grant := range configured {
		if grant.ItemID == 0 || grant.Count <= 0 {
			log.Printf("[commerce] warn: skip %s reward entry with item=%d count=%d", kind, grant.ItemID, grant.Count)
			continue
		}
		grants = append(grants, grant)
	}
	if len(grants) == 0 {
		log.Printf("[commerce] warn: reject %s because no valid reward is configured", kind)
		return nil, false
	}
	return grants, true
}

// grantConfiguredRewards 按配置逐项发放并构造回包用的奖励条目
// 任一项发放失败时返回错误，调用方据此不写入已使用标记
//
// grantConfiguredRewards grants each configured entry and builds the response reward entries
// It returns an error when any grant fails so callers leave the used marker unset
func (e *Engine) grantConfiguredRewards(pid uint32, grants []config.RewardGrant) ([]any, error) {
	rewards := make([]any, 0, len(grants))
	for _, grant := range grants {
		if _, _, err := e.GrantItem(pid, grant.ItemID, grant.Count); err != nil {
			return nil, err
		}
		rewards = append(rewards, e.buildSinglePackItem(grant.ItemID, grant.Count))
	}
	return rewards, nil
}

// HandleMonthCardReward 处理 2309 月卡领奖请求，按日期防重领并回 2310 推 2126
// 奖励物品与数量来自 GlobalConfig 的月卡键，配置无效时拒绝领取
//
// HandleMonthCardReward handles the 2309 month card reward request, guards one claim per day, and replies with 2310 and 2126
// The item and count come from the month card key in GlobalConfig, and an invalid config rejects the claim
func HandleMonthCardReward(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	today := time.Now().Format("2006-01-02")
	claimed := commerceLoad(e, pid, monthCardNamespace, "claimed_day")
	if claimed == today {
		_ = sess.SendJSON(2310, pkt.Head.PacketID, map[string]any{
			"status": commerceAlreadyGot, "monthCardRewardDays": uint32(0),
		})
		return
	}
	reward, ok := e.monthCardDailyReward()
	if !ok {
		_ = sess.SendJSON(2310, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "monthCardRewardDays": uint32(0),
		})
		return
	}
	if _, _, err := e.GrantItem(pid, reward.ItemID, reward.Count); err != nil {
		log.Printf("[commerce] warn: reject month card reward for pid=%d because the grant failed: %v", pid, err)
		_ = sess.SendJSON(2310, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "monthCardRewardDays": uint32(0),
		})
		return
	}
	days := 0
	if raw := commerceLoad(e, pid, monthCardNamespace, "reward_days"); raw != "" {
		days, _ = strconv.Atoi(raw)
	}
	days++
	commerceSave(e, pid, monthCardNamespace, "claimed_day", today)
	commerceSave(e, pid, monthCardNamespace, "reward_days", strconv.Itoa(days))

	_ = sess.SendJSON(2310, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "monthCardRewardDays": uint32(days),
	})
	_ = sess.SendJSON(2126, 0, map[string]any{
		"status": mpOK, "over_due_time": int64(0), "isRewardToday": true,
	})
}

// battlePassLimits 从 BattlePass 配置表读取指定战令的买经验上限与等级上限
// 表、条目或字段缺失时回退到默认值，避免配置缺失时买经验请求全部被拒绝
//
// battlePassLimits reads the exp purchase cap and the level cap of one battle pass from the BattlePass table
// It falls back to defaults when the tables, the entry, or a field is missing, so a missing configuration does not reject every purchase
func (e *Engine) battlePassLimits(activityID uint32) (uint32, uint32) {
	maxExp, maxLevel := battlePassDefaultMaxExp, battlePassDefaultMaxLevel
	if e == nil || e.tables == nil || activityID == 0 {
		return maxExp, maxLevel
	}
	def, ok := e.tables.BattlePasses[activityID]
	if !ok || def == nil {
		return maxExp, maxLevel
	}
	if def.MaxExp > 0 {
		maxExp = def.MaxExp
	}
	configuredMaxLevel := uint32(0)
	for _, level := range def.Levels {
		if level.Level > configuredMaxLevel {
			configuredMaxLevel = level.Level
		}
	}
	if configuredMaxLevel > 0 {
		maxLevel = configuredMaxLevel
	}
	return maxExp, maxLevel
}

// battlePassLevel 按每级经验把累计经验换算为战令等级，并按配置等级上限截断
// 上限由调用方从 BattlePass 配置表推导，配置缺失时调用方传入默认值
//
// battlePassLevel converts accumulated exp into a battle-pass level by exp per level and clamps it to the configured cap
// The caller derives the cap from the BattlePass table and passes the default when the configuration is missing
func battlePassLevel(exp, maxLevel uint32) uint32 {
	lv := exp / battlePassExpPerBuy
	if lv > maxLevel {
		lv = maxLevel
	}
	return lv + 1
}

// HandleBattlePassBuyExp 处理 2131 战令买经验请求，回 2132 并推 2138
// HandleBattlePassBuyExp handles the 2131 battle pass exp purchase request and replies with 2132 while pushing 2138
func HandleBattlePassBuyExp(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	activityID := readUint32Field(req, "activityBattlePassId")
	expKey := strconv.FormatUint(uint64(activityID), 10)
	maxExp, maxLevel := e.battlePassLimits(activityID)
	exp := 0
	if raw := commerceLoad(e, pid, battlePassNamespace, expKey); raw != "" {
		exp, _ = strconv.Atoi(raw)
	}
	if uint32(exp) >= maxExp {
		_ = sess.SendJSON(2132, pkt.Head.PacketID, map[string]any{
			"status":               commerceAlreadyGot,
			"activityBattlePassId": activityID,
			"battlePassLv":         battlePassLevel(uint32(exp), maxLevel),
			"totalExp":             uint32(exp),
			"currentExp":           uint32(exp),
		})
		return
	}
	exp += int(battlePassExpPerBuy)
	if uint32(exp) > maxExp {
		exp = int(maxExp)
	}
	commerceSave(e, pid, battlePassNamespace, expKey, strconv.Itoa(exp))
	lv := battlePassLevel(uint32(exp), maxLevel)

	_ = sess.SendJSON(2132, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "activityBattlePassId": activityID,
		"battlePassLv": lv, "totalExp": uint32(exp), "currentExp": uint32(exp),
	})
	// 战令经验购买成功后向本人推送购买通知，字段与 2132 一致
	// A successful battle pass exp purchase pushes a buy notice to the buyer with fields matching 2132
	_ = sess.SendJSON(2130, 0, map[string]any{
		"status": mpOK, "activityBattlePassId": activityID,
		"battlePassLv": lv, "totalExp": uint32(exp), "currentExp": uint32(exp),
	})
	_ = sess.SendJSON(2138, 0, map[string]any{
		"status": mpOK,
		"info": []map[string]any{
			{
				"activityId": activityID, "level": lv,
				"currentExp": uint32(exp), "totalExp": uint32(exp),
				"freeLvRewardLst": []uint32{}, "weeklyAchieveRewardLst": []uint32{},
				"seasonAchieveRewardLst": []uint32{}, "weekExp": uint32(0),
			},
		},
		"questInfoLst": []any{},
	})
}

func commerceRedeemKey(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// HandleUseRedemptionCode 处理 2151 兑换码请求并回 2152
// 奖励清单来自服务端运营配置，配置无效时拒绝兑换
// HandleUseRedemptionCode handles the 2151 redemption code request and replies with 2152
// The reward list comes from server operation config, and an invalid config rejects the redemption
func HandleUseRedemptionCode(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	code := commerceRedeemKey(readStringField(req, "code"))
	if code != redemptionExampleCode && code != redemptionMemorialCode {
		_ = sess.SendJSON(2152, pkt.Head.PacketID, map[string]any{
			"status": commerceRedeemNo, "code": code, "rewards": []any{},
		})
		return
	}
	key := redemptionNamespace + ":" + code
	if commerceLoad(e, pid, key, "used") == "1" {
		_ = sess.SendJSON(2152, pkt.Head.PacketID, map[string]any{
			"status": commerceRedeemUsed, "code": code, "rewards": []any{},
		})
		return
	}
	grants, ok := e.commerceCodeRewards(codeRewardKindRedemption)
	if !ok {
		_ = sess.SendJSON(2152, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "code": code, "rewards": []any{},
		})
		return
	}
	rewards, err := e.grantConfiguredRewards(pid, grants)
	if err != nil {
		log.Printf("[commerce] warn: reject redemption %s because the grant failed: %v", code, err)
		_ = sess.SendJSON(2152, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "code": code, "rewards": []any{},
		})
		return
	}
	commerceSave(e, pid, key, "used", "1")
	_ = sess.SendJSON(2152, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "code": code, "rewards": rewards,
	})
}

// HandleInheritCodeUse 处理 3001 传承码请求并回 3002
// 奖励清单来自服务端运营配置，配置无效时拒绝兑换
// HandleInheritCodeUse handles the 3001 inherit code request and replies with 3002
// The reward list comes from server operation config, and an invalid config rejects the redemption
func HandleInheritCodeUse(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	code := commerceRedeemKey(readStringField(req, "code"))
	if code != redemptionInheritCode {
		_ = sess.SendJSON(3002, pkt.Head.PacketID, map[string]any{
			"status": commerceInheritNo, "codeStr": code, "rewards": []any{},
		})
		return
	}
	if commerceLoad(e, pid, inheritNamespace, "used") == "1" {
		_ = sess.SendJSON(3002, pkt.Head.PacketID, map[string]any{
			"status": commerceInheritNo, "codeStr": code, "rewards": []any{},
		})
		return
	}
	grants, ok := e.commerceCodeRewards(codeRewardKindInherit)
	if !ok {
		_ = sess.SendJSON(3002, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "codeStr": code, "rewards": []any{},
		})
		return
	}
	rewards, err := e.grantConfiguredRewards(pid, grants)
	if err != nil {
		log.Printf("[commerce] warn: reject inherit code because the grant failed: %v", err)
		_ = sess.SendJSON(3002, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "codeStr": code, "rewards": []any{},
		})
		return
	}
	commerceSave(e, pid, inheritNamespace, "used", "1")
	_ = sess.SendJSON(3002, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "codeStr": code,
		"rewards": rewards,
	})
}

// HandleRecallCodeUse 处理 4513 回归码请求并回 4514
// 奖励清单来自服务端运营配置，配置无效时拒绝兑换
// HandleRecallCodeUse handles the 4513 recall code request and replies with 4514
// The reward list comes from server operation config, and an invalid config rejects the redemption
func HandleRecallCodeUse(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	code := commerceRedeemKey(readStringField(req, "code"))
	if code != redemptionRecallCode {
		_ = sess.SendJSON(4514, pkt.Head.PacketID, map[string]any{
			"status": commerceRedeemNo, "rewards": []any{},
		})
		return
	}
	if commerceLoad(e, pid, recallNamespace, "used") == "1" {
		_ = sess.SendJSON(4514, pkt.Head.PacketID, map[string]any{
			"status": commerceRedeemUsed, "rewards": []any{},
		})
		return
	}
	grants, ok := e.commerceCodeRewards(codeRewardKindRecall)
	if !ok {
		_ = sess.SendJSON(4514, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "rewards": []any{},
		})
		return
	}
	rewards, err := e.grantConfiguredRewards(pid, grants)
	if err != nil {
		log.Printf("[commerce] warn: reject recall code because the grant failed: %v", err)
		_ = sess.SendJSON(4514, pkt.Head.PacketID, map[string]any{
			"status": mpFail, "rewards": []any{},
		})
		return
	}
	commerceSave(e, pid, recallNamespace, "used", "1")
	_ = sess.SendJSON(4514, pkt.Head.PacketID, map[string]any{
		"status": mpOK, "rewards": rewards,
	})
}

// genericDurationNotice 向房间成员推送 2304 的 Generic 时长通知
// genericDurationNotice pushes a 2304 Generic duration notice to room members
func (mp *MPManager) genericDurationNotice(e *Engine, team *MPTeam, remainSeconds int64) {
	if team == nil {
		return
	}
	mp.mu.RLock()
	pids := mp.teamMemberPIDs(team)
	mp.mu.RUnlock()
	for _, pid := range pids {
		sendMPNotice(e, pid, genericRspGameB, map[string]any{
			"status": mpOK, "generic_msg_id": genericMsgDuration,
			"params": []map[string]any{pInt(remainSeconds)},
		})
	}
}
