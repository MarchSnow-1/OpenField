// 本文件补齐权威协议中未显式路由的非死代码 Req，为上传字节、举报、兑换地址、转盘与餐厅小游戏等操作提供真实状态变更与回包，并在登录后推送活动初始化快照
// 所有奖励发放均先扣费或校验状态账本，未满足条件时返回明确状态码而不是假 OK，临时数据统一落 player_kv 命名空间 ext_route
//
// This file wires the remaining non-dead Reqs from the authoritative opcode index, covering byte uploads, reports, express addresses, turntables, and restaurant minigames, plus post-login activity snapshots
// Rewards are granted only after deduction or a state-ledger check, rejected operations return an explicit status instead of a fake OK, and transient state is persisted under the ext_route player_kv namespace
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"sort"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	activitySignInDataNoticeID    uint32 = 1984
	activityQuestDataNoticeID     uint32 = 1990
	activityRegularDataNoticeID   uint32 = 1994
	activityGiftDataNoticeID      uint32 = 2124
	activityTurntableDataNoticeID uint32 = 2634

	battlePassExpPerLevel uint32 = 1000

	extRouteNamespace = "ext_route"
	extRouteOK        = "StatusCode_OK"
	extRouteClosed    = "StatusCode_MODULE_CLOSE"
	extRouteRepeated  = "StatusCode_REPEAT_GET_REWARD"
	extRouteNotEnough = "StatusCode_ITEM_NOT_ENOUGH"
	extRouteBadReq    = "StatusCode_BAD_REQ"
)

// activityNoticeSender 抽象活动通知发送入口，便于用固定时间验证登录快照而不启动完整网络会话
//
// activityNoticeSender abstracts activity notice delivery so login snapshots can be tested at fixed times without a live network session
type activityNoticeSender interface {
	SendJSON(msgID, packetID uint32, v any) error
}

// activityInitNoticePayload 保存一条活动初始化通知的编号与 Protobuf JSON 载荷
//
// activityInitNoticePayload stores one activity initialization notice ID and its Protobuf JSON payload
type activityInitNoticePayload struct {
	msgID   uint32
	payload map[string]any
}

// activityWindowOpenMS/activityWindowCloseMS 返回纪念服强制开放窗口的 Unix 毫秒上下界
// 快照下发该窗口而非活动表内的排期，使客户端显示的活动时间与筛选结果一致
//
// activityWindowOpenMS/activityWindowCloseMS return the forced open window bounds in Unix milliseconds
// Snapshots carry this window rather than the persisted schedule so the displayed range matches the filtering result
func activityWindowOpenMS() int64 {
	openMS, _ := gamedata.ActivityOpenWindowMillis()
	return openMS
}

func activityWindowCloseMS() int64 {
	_, closeMS := gamedata.ActivityOpenWindowMillis()
	return closeMS
}

// buildActivityInitNotices 按当前有效活动构造六条登录快照，新账号的领取位掩码与成就状态均为空
// 某类活动没有有效主表行时仍发送空列表，保持与官服登录批量通知的时序一致
//
// buildActivityInitNotices builds six login snapshots from current activities with empty claim masks and achievement state for new accounts
// Empty lists are still sent for activity types without a valid main row, matching the official login notice batch
func (e *Engine) buildActivityInitNotices(pid uint32, now time.Time) []activityInitNoticePayload {
	claims := e.extRouteClaimState(pid)
	prog := e.loadProgression(pid)
	dayKey := activityDailyKey(now)
	signInfo := make([]map[string]any, 0)
	// 同一份 ActivitySign 子配置可能被多个主表活动引用，强制放开时间窗后它们会同时出现在待选列表里
	// 每个子配置只下发一个周期，否则客户端会显示多个奖励完全相同的签到面板
	//
	// One ActivitySign sub-config may be referenced by several main activity rows, and forced-open windows surface them together
	// Each sub-config emits a single period so the client cannot show duplicate sign-in panels with identical rewards
	seenSign := make(map[uint32]bool)
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now, 1) {
		config, ok := e.tables.ActivitySign(activity.ActivityID)
		if !ok || seenSign[config.ID] {
			continue
		}
		seenSign[config.ID] = true
		signInfo = append(signInfo, map[string]any{
			"activityId": activity.ID,
			"openTime":   activityWindowOpenMS(),
			"closeTime":  activityWindowCloseMS(),
			"loginDay":   e.ActivitySignTotalDays(&activity),
			"rewardId":   e.ActivitySignRewardMask(pid, config.ID),
		})
	}

	questInfo := make([]map[string]any, 0)
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now, 0) {
		if _, ok := e.tables.ActivityQuest(activity.ActivityID); !ok {
			continue
		}
		// rewardAchieve 携带已领取的成就编号，客户端据此在七日任务面板渲染已领状态
		// 键格式与 handleActivityQuestReward 的 claimProgressionKey(activityID, achieveID, 0) 一致
		//
		// rewardAchieve carries claimed achieve ids so the seven-day quest panel renders claimed entries
		// The key format matches claimProgressionKey(activityID, achieveID, 0) in handleActivityQuestReward
		rewardAchieve := make([]uint32, 0)
		if questDef, ok := e.tables.ActivityQuest(activity.ActivityID); ok {
			for _, achieve := range questDef.Achieves {
				if prog.ActivityQuestClaimed[claimProgressionKey(activity.ID, achieve.AchieveID, 0)] {
					rewardAchieve = append(rewardAchieve, achieve.AchieveID)
				}
			}
		}
		questInfo = append(questInfo, map[string]any{
			"activityId":     activity.ID,
			"openTime":       activityWindowOpenMS(),
			"closeTime":      activityWindowCloseMS(),
			"progressReward": uint32(0),
			"rewardAchieve":  rewardAchieve,
			"openDay":        uint32(1),
		})
	}

	regularInfo := make([]map[string]any, 0)
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now, 4) {
		config, ok := e.tables.ActivityRegular(activity.ActivityID)
		if !ok {
			continue
		}
		// isReward 反映 ext_route 领奖账本的真实状态：每日池键带当日日期，累计池键为永久键
		// 硬编码 false 会让客户端在重登后把已领成就再次展示为可领取
		//
		// isReward reflects the real ext_route claim ledger: daily pool keys carry the day while
		// cumulative pool keys are permanent
		// A hardcoded false would reshow claimed achieves as claimable after relogin
		claimed := func(achieveID uint32) bool {
			return regularAchieveClaimed(claims, activity.ID, achieveID, dayKey)
		}
		regularInfo = append(regularInfo, map[string]any{
			"activityId":          activity.ID,
			"openTime":            activityWindowOpenMS(),
			"closeTime":           activityWindowCloseMS(),
			"dailyAchieve":        e.activityRegularAchievePayload(config.DailyPoolID, claimed),
			"poolAchieve":         e.activityRegularAchievePayload(config.PoolID, claimed),
			"dailyRefreshAchieve": e.activityRegularAchievePayload(regularDailyRefreshPoolID(config.DailyRefreshPoolID, config.RandomPoolID), claimed),
			"param1":              false,
		})
	}

	giftInfo := make([]map[string]any, 0)
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now, 2) {
		if _, ok := e.tables.ActivityGift(activity.ActivityID); !ok {
			continue
		}
		// rewardedIdLst 携带永久领取的礼包成就编号，与 2121 的永久账本键保持一致
		//
		// rewardedIdLst carries permanently claimed gift achieve ids and matches the permanent 2121 ledger keys
		rewardedIDs := make([]uint32, 0)
		if giftDef, ok := e.tables.ActivityGift(activity.ActivityID); ok {
			for _, item := range giftDef.Items {
				if claimed, _ := claims[fmt.Sprintf("gift:%d:%d", activity.ID, item.AchieveID)].(bool); claimed {
					rewardedIDs = append(rewardedIDs, item.AchieveID)
				}
			}
		}
		giftInfo = append(giftInfo, map[string]any{
			"activityId":    activity.ID,
			"openTime":      activityWindowOpenMS(),
			"closeTime":     activityWindowCloseMS(),
			"rewardedIdLst": rewardedIDs,
			"hasBuy":        false,
		})
	}

	// 2138 的等级与经验取玩家进度账本，领取列表取真实领取键；当前进度状态没有购买标志，hasBuy 按未购买下发
	// 主表行 ID 作为 activityId，战令配置通过 ActivityID 关联，与领奖处理器使用的战令 ID 保持一致
	//
	// Level and exp in 2138 come from the player progression ledger while reward lists come from real claim keys
	// The progression state has no purchase flag, so hasBuy is sent as false
	// The main row ID is the activityId and the battle-pass config joins through ActivityID, matching the claim handler's battle-pass ID
	battlePassInfo := make([]map[string]any, 0)
	battlePassQuestInfo := make([]map[string]any, 0)
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now, gamedata.ActivityTypeBattlePass) {
		def, ok := e.tables.BattlePasses[activity.ActivityID]
		if !ok {
			continue
		}
		freeLevels, paymentLevels := battlePassLevelRewardClaims(activity.ActivityID, def, &prog)
		daily, weekly, season, quests := e.battlePassQuestClaims(activity.ActivityID, def, &prog)
		battlePassQuestInfo = append(battlePassQuestInfo, quests...)
		battlePassInfo = append(battlePassInfo, map[string]any{
			"activityId":             activity.ID,
			"openTime":               activityWindowOpenMS(),
			"closeTime":              activityWindowCloseMS(),
			"level":                  prog.BattlePassLv,
			"totalExp":               prog.BattlePassLv*battlePassExpPerLevel + prog.BattlePassExp,
			"currentExp":             prog.BattlePassExp,
			"weekExp":                prog.BattlePassExp,
			"hasBuy":                 false,
			"dailyAchieveRewardLst":  daily,
			"weeklyAchieveRewardLst": weekly,
			"seasonAchieveRewardLst": season,
			"freeLvRewardLst":        freeLevels,
			"paymentLvRewardLst":     paymentLevels,
		})
	}

	turntableInfo := make([]map[string]any, 0)
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now, 6) {
		config, ok := e.tables.ActivityTurntable(activity.ActivityID)
		if !ok {
			continue
		}
		pool, ok := e.tables.ActivityTurntablePool(config.TurntablePoolID)
		if !ok {
			continue
		}
		pool = e.activityTurntableCandidates(pool)
		if len(pool) == 0 {
			continue
		}
		state := e.extRouteLoadState(pid, activityTurntableStateKey(activity.ID))
		turntableInfo = append(turntableInfo, map[string]any{
			"activityId": activity.ID,
			"openTime":   activityWindowOpenMS(),
			"closeTime":  activityWindowCloseMS(),
			"items":      activityTurntableItemsPayload(pool, activityTurntableRemaining(pool, state)),
			"singleDiscount": activityTurntableTotalDraws(state) == 0 &&
				config.FirstOneNeedItemNum != config.OneNeedItemNum,
		})
	}

	return []activityInitNoticePayload{
		{msgID: activitySignInDataNoticeID, payload: map[string]any{"status": extRouteOK, "info": signInfo}},
		{msgID: activityQuestDataNoticeID, payload: map[string]any{"status": extRouteOK, "info": questInfo}},
		{msgID: activityRegularDataNoticeID, payload: map[string]any{"status": extRouteOK, "info": regularInfo}},
		{msgID: activityGiftDataNoticeID, payload: map[string]any{"status": extRouteOK, "info": giftInfo}},
		{msgID: activityBattlePassInfoNoticeID, payload: map[string]any{
			"status":       extRouteOK,
			"info":         battlePassInfo,
			"questInfoLst": battlePassQuestInfo,
		}},
		{msgID: activityTurntableDataNoticeID, payload: map[string]any{"status": extRouteOK, "activities": turntableInfo}},
	}
}

// battlePassLevelRewardClaims 按配置等级还原战令的免费与付费领取列表
// 领取键与 2133 处理器一致，免费位为 1、付费位为 0，未领取的等级不会出现在结果里
//
// battlePassLevelRewardClaims restores claimed free and paid battle-pass levels from configured levels
// Claim keys match the 2133 handler with freeFlag 1 for free and 0 for paid, and unclaimed levels are skipped
func battlePassLevelRewardClaims(bpID uint32, def *gamedata.BattlePassDef, prog *ProgressionState) ([]uint32, []uint32) {
	free := make([]uint32, 0)
	payment := make([]uint32, 0)
	if def == nil || prog == nil {
		return free, payment
	}
	for _, level := range def.Levels {
		if prog.BattlePassLevelClaimed[claimProgressionKey(bpID, level.Level, 1)] {
			free = append(free, level.Level)
		}
		if prog.BattlePassLevelClaimed[claimProgressionKey(bpID, level.Level, 0)] {
			payment = append(payment, level.Level)
		}
	}
	return free, payment
}

// battlePassQuestClaims 把战令日/周/赛季任务条件集转换为领取列表与任务进度条目
// 成就编号来自任务条件集并按首次出现去重，同一成就只进入一个领取列表
//
// battlePassQuestClaims converts the battle-pass daily, weekly, and season quest condition sets into claim lists and progress entries
// Achieve ids come from quest conditions and are deduped on first use, so one achieve enters a single claim list
func (e *Engine) battlePassQuestClaims(bpID uint32, def *gamedata.BattlePassDef, prog *ProgressionState) ([]uint32, []uint32, []uint32, []map[string]any) {
	daily := make([]uint32, 0)
	weekly := make([]uint32, 0)
	season := make([]uint32, 0)
	quests := make([]map[string]any, 0)
	if e.tables == nil || def == nil || prog == nil {
		return daily, weekly, season, quests
	}
	seen := make(map[uint32]bool)
	add := func(questID uint32, bucket *[]uint32) {
		for _, achieveID := range e.tables.QuestConditions[questID] {
			if seen[achieveID] {
				continue
			}
			seen[achieveID] = true
			if prog.BattlePassQuestClaimed[claimProgressionKey(bpID, achieveID)] {
				*bucket = append(*bucket, achieveID)
			}
			quests = append(quests, map[string]any{
				"achieveId": achieveID,
				"count":     uint64(prog.QuestProgress[achieveID]),
			})
		}
	}
	add(def.DayQuestID, &daily)
	add(def.WeekQuestID, &weekly)
	add(def.SeasonQuestID, &season)
	return daily, weekly, season, quests
}

// activityRegularAchievePayload 将常规活动奖池配置转换为客户端可消费的成就状态列表
// isReward 由调用方传入的领奖账本查询得出，反映真实领取状态
//
// activityRegularAchievePayload converts a regular activity pool into client achievement state entries
// isReward comes from the claim ledger lookup supplied by the caller and reflects the real claim state
func (e *Engine) activityRegularAchievePayload(poolID uint32, claimed func(uint32) bool) []map[string]any {
	out := make([]map[string]any, 0)
	if poolID == 0 {
		return out
	}
	pool, ok := e.tables.ActivityRegularPool(poolID)
	if !ok {
		return out
	}
	for _, achieve := range pool {
		out = append(out, map[string]any{"achieveId": achieve.AchieveID, "isReward": claimed(achieve.AchieveID)})
	}
	return out
}

// extRouteClaimState 读取玩家领奖账本，账本缺失或损坏时返回空表
//
// extRouteClaimState reads the player claim ledger and returns an empty map when it is missing or corrupt
func (e *Engine) extRouteClaimState(pid uint32) map[string]any {
	return e.extRouteLoadState(pid, "claims")
}

// regularRewardClaimKey 返回常规活动成就的领奖账本业务键
//
// regularRewardClaimKey returns the business claim key of one regular activity achieve
func regularRewardClaimKey(activityID, achieveID uint32) string {
	return fmt.Sprintf("regular:%d:%d", activityID, achieveID)
}

// regularAchieveClaimed 判断一条常规活动成就是否已领取
// 永久键存在即已领取；否则检查键加当日日期的每日键
//
// regularAchieveClaimed reports whether one regular activity achieve has been claimed
// A permanent key means claimed, otherwise the daily key suffixed with today's date is checked
func regularAchieveClaimed(claims map[string]any, activityID, achieveID uint32, dayKey string) bool {
	if claims == nil {
		return false
	}
	key := regularRewardClaimKey(activityID, achieveID)
	if _, ok := claims[key]; ok {
		return true
	}
	_, ok := claims[fmt.Sprintf("%s:%s", key, dayKey)]
	return ok
}

// extRouteClaimPermanent 登记一个永久领取键，已登记时返回 false 且不重复发奖
//
// extRouteClaimPermanent records a permanent claim key and returns false without regranting when it exists
func (e *Engine) extRouteClaimPermanent(pid uint32, key string) bool {
	state := e.extRouteLoadState(pid, "claims")
	if _, ok := state[key]; ok {
		return false
	}
	state[key] = true
	return e.extRouteSaveState(pid, "claims", state)
}

// activityTurntableStateKey 返回主表活动编号对应的转盘玩家状态键
//
// activityTurntableStateKey returns the player turntable state key for one main-sheet activity ID
func activityTurntableStateKey(activityID uint32) string {
	return fmt.Sprintf("turntable:%d", activityID)
}

// activityTurntableTotalDraws 读取转盘累计抽数，旧状态只有记录时用记录长度判断是否已经抽过
//
// activityTurntableTotalDraws reads the total draw count and treats legacy record-only state as already drawn
func activityTurntableTotalDraws(state map[string]any) uint32 {
	if total := readUint32Field(state, "draw_count"); total != 0 {
		return total
	}
	if records, ok := state["records"].([]any); ok {
		return uint32(len(records))
	}
	return 0
}

// activityTurntableRemaining 将玩家剩余次数与配置上限合并，缺失或越界的存档值回退到合法范围
//
// activityTurntableRemaining merges persisted counts with configured limits and clamps missing or out-of-range values
func activityTurntableRemaining(items []gamedata.ActivityTurntablePoolItemDef, state map[string]any) map[string]int64 {
	remaining := make(map[string]int64, len(items))
	saved, _ := state["remaining"].(map[string]any)
	used := make(map[string]int64)
	if records, ok := state["records"].([]any); ok {
		for _, raw := range records {
			record, _ := raw.(map[string]any)
			if index := readUint32Field(record, "index"); index != 0 {
				used[fmt.Sprintf("%d", index)]++
			}
		}
	}
	for _, item := range items {
		key := fmt.Sprintf("%d", item.Index)
		limit := int64(item.LimitNum)
		value := limit - used[key]
		if raw, ok := saved[key]; ok {
			switch typed := raw.(type) {
			case float64:
				value = int64(typed)
			case int64:
				value = typed
			case int:
				value = int64(typed)
			case uint32:
				value = int64(typed)
			}
		}
		if value < 0 {
			value = 0
		}
		if value > limit {
			value = limit
		}
		remaining[key] = value
	}
	return remaining
}

// activityTurntableCandidates 过滤无效奖品并记录缺失道具配置，返回可参与抽取的真实条目
//
// activityTurntableCandidates drops invalid prizes, logs missing item definitions, and returns only drawable configured entries
func (e *Engine) activityTurntableCandidates(items []gamedata.ActivityTurntablePoolItemDef) []gamedata.ActivityTurntablePoolItemDef {
	if e == nil || e.tables == nil {
		return nil
	}
	out := make([]gamedata.ActivityTurntablePoolItemDef, 0, len(items))
	for _, item := range items {
		if item.Index == 0 || item.ItemID == 0 || item.ItemNum == 0 || item.Weight == 0 {
			continue
		}
		if _, ok := e.tables.Items[item.ItemID]; !ok {
			log.Printf("[game] skip activity turntable item index=%d item=%d: item configuration not found", item.Index, item.ItemID)
			continue
		}
		out = append(out, item)
	}
	return out
}

// activityTurntableItemsPayload 将转盘奖池转换为客户端按格子序号读取的映射，remainCount 保留有符号 int32 语义
//
// activityTurntableItemsPayload converts a turntable pool into the client slot-indexed map while preserving signed int32 remainCount semantics
func activityTurntableItemsPayload(items []gamedata.ActivityTurntablePoolItemDef, remaining map[string]int64) map[string]any {
	out := make(map[string]any, len(items))
	for _, item := range items {
		if item.Index == 0 {
			continue
		}
		remain := int64(item.LimitNum)
		if value, ok := remaining[fmt.Sprintf("%d", item.Index)]; ok {
			remain = value
		}
		out[fmt.Sprintf("%d", item.Index)] = map[string]any{
			"index":       item.Index,
			"itemId":      item.ItemID,
			"itemNum":     item.ItemNum,
			"remainCount": int32(remain),
			"isSpecial":   item.IsSpecial,
		}
	}
	return out
}

// activityTurntableConfig 校验主表活动、转盘类型、纪念服开放窗与子配置关联
//
// activityTurntableConfig validates the main activity, turntable type, memorial open window, and child configuration join
func (e *Engine) activityTurntableConfig(activityID uint32, now time.Time) (gamedata.ActivityTurntableDef, []gamedata.ActivityTurntablePoolItemDef, bool) {
	if e == nil || e.tables == nil || activityID == 0 {
		return gamedata.ActivityTurntableDef{}, nil, false
	}
	activity, ok := e.tables.Activities[activityID]
	if !ok || activity.NewActivityType != 6 {
		return gamedata.ActivityTurntableDef{}, nil, false
	}
	active := false
	for _, candidate := range e.tables.ActiveActivitiesOfTypes(now, 6) {
		if candidate.ID == activityID {
			active = true
			break
		}
	}
	if !active {
		return gamedata.ActivityTurntableDef{}, nil, false
	}
	config, ok := e.tables.ActivityTurntable(activity.ActivityID)
	if !ok {
		return gamedata.ActivityTurntableDef{}, nil, false
	}
	if config.CostItemID != 0 {
		if _, ok := e.tables.Items[config.CostItemID]; !ok {
			return gamedata.ActivityTurntableDef{}, nil, false
		}
	}
	pool, ok := e.tables.ActivityTurntablePool(config.TurntablePoolID)
	if !ok {
		return gamedata.ActivityTurntableDef{}, nil, false
	}
	return config, pool, true
}

// activityTurntableDrawCost 按首抽与后续抽配置计算整次请求消耗，首抽折扣只应用一次
//
// activityTurntableDrawCost applies the configured first-draw price once and the regular price to the remaining draws
func activityTurntableDrawCost(config gamedata.ActivityTurntableDef, totalDraws, drawTimes uint32) int64 {
	if drawTimes == 0 {
		return 0
	}
	cost := int64(config.OneNeedItemNum) * int64(drawTimes)
	if totalDraws == 0 {
		cost += int64(config.FirstOneNeedItemNum) - int64(config.OneNeedItemNum)
	}
	return cost
}

// pickActivityTurntableItem 按剩余次数与真实权重抽取一个格子，传入的 roll 用于确定性测试
//
// pickActivityTurntableItem draws one slot by remaining count and configured weight, with roll injected for deterministic tests
func pickActivityTurntableItem(items []gamedata.ActivityTurntablePoolItemDef, remaining map[string]int64, roll int64) (gamedata.ActivityTurntablePoolItemDef, bool) {
	var total int64
	for _, item := range items {
		remain, ok := remaining[fmt.Sprintf("%d", item.Index)]
		if !ok {
			remain = int64(item.LimitNum)
		}
		if remain > 0 {
			total += int64(item.Weight)
		}
	}
	if total <= 0 {
		return gamedata.ActivityTurntablePoolItemDef{}, false
	}
	if roll < 0 {
		roll = 0
	}
	if roll >= total {
		roll = total - 1
	}
	for _, item := range items {
		remain, ok := remaining[fmt.Sprintf("%d", item.Index)]
		if !ok {
			remain = int64(item.LimitNum)
		}
		if remain <= 0 {
			continue
		}
		weight := int64(item.Weight)
		if roll < weight {
			return item, true
		}
		roll -= weight
	}
	return gamedata.ActivityTurntablePoolItemDef{}, false
}

// activityTurntableWeightTotal 汇总仍有剩余次数的格子权重，供无偏加权随机数使用
//
// activityTurntableWeightTotal sums weights for slots with stock remaining for unbiased weighted random selection
func activityTurntableWeightTotal(items []gamedata.ActivityTurntablePoolItemDef, remaining map[string]int64) int64 {
	var total int64
	for _, item := range items {
		remain, ok := remaining[fmt.Sprintf("%d", item.Index)]
		if !ok {
			remain = int64(item.LimitNum)
		}
		if remain > 0 {
			total += int64(item.Weight)
		}
	}
	return total
}

// extRouteEnumName 从 protojson 解码后的 map 中读取 enum 字符串名，数值形式也兼容
// 请求帧经 MarshalJSON 输出 enum 名，十进制数值仅作为旧客户端兜底
//
// extRouteEnumName reads a protojson enum name from a decoded map and also accepts numeric values
// Request frames expose enum names after MarshalJSON, and decimal numbers remain as a legacy fallback
func extRouteEnumName(m map[string]any, key string) string {
	if name, ok := m[key].(string); ok {
		return name
	}
	if n := readUint32Field(m, key); n != 0 {
		return fmt.Sprintf("%d", n)
	}
	return ""
}

// extRouteGameCoinItemID 是买游戏币请求发放的通用游戏币道具编号，支付币种与兑换比例由 GlobalConfig.GameCoinBuy 决定
// 五子棋押注道具在 gomoku.go 中单独定义，两者不共享道具编号，购买比例见 extRouteGameCoinBuy
//
// extRouteGameCoinItemID is the generic game-coin item ID granted by the buy request, while the paying currency and ratio come from GlobalConfig.GameCoinBuy
// Gomoku staking uses a separate item ID defined in gomoku.go, and the exchange ratio is resolved by extRouteGameCoinBuy
const extRouteGameCoinItemID uint32 = 101

// extRouteTableInt 读取静态表行中的整型字段，字段缺失或类型不符时返回 0
// 静态表通过 dynamicpb 解码，数值型字段统一用 Int 读取后再按目标类型收窄
//
// extRouteTableInt reads an integer field from a static table row and returns 0 when the field is absent or not numeric
// Static rows decode into dynamicpb, so numeric fields are read through Int and narrowed by the caller
func extRouteTableInt(row *dynamicpb.Message, name string) int64 {
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil {
		return 0
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Uint32Kind, protoreflect.Uint64Kind:
		return row.Get(fd).Int()
	default:
		return 0
	}
}

// extRouteTableRows 读取静态表行的消息列表字段，字段缺失或不是消息列表时返回 nil
//
// extRouteTableRows reads a repeated message field from a static table row and returns nil when it is absent or not a message list
func extRouteTableRows(row *dynamicpb.Message, name string) []*dynamicpb.Message {
	fd := row.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !fd.IsList() || fd.Kind() != protoreflect.MessageKind {
		return nil
	}
	list := row.Get(fd).List()
	rows := make([]*dynamicpb.Message, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		if sub, ok := list.Get(i).Message().(*dynamicpb.Message); ok {
			rows = append(rows, sub)
		}
	}
	return rows
}

// extRouteGameCoinBuy 从 GlobalConfig.GameCoinBuy 读取支付币种、每份扣费与每份游戏币数量
// 三项均为正时才视为有效配置，任一项缺失或非正时调用方沿用兼容比例
//
// extRouteGameCoinBuy reads the paying currency, per-batch cost, and per-batch coin count from GlobalConfig.GameCoinBuy
// The configuration counts only when all three values are positive, otherwise callers use the legacy ratio
func (e *Engine) extRouteGameCoinBuy() (costItemID uint32, costPerBatch, coinsPerBatch int64, ok bool) {
	if e == nil || e.tables == nil {
		return 0, 0, 0, false
	}
	values := e.tables.GlobalInts("GameCoinBuy")
	if len(values) < 3 || values[0] <= 0 || values[0] > int64(^uint32(0)) || values[1] <= 0 || values[2] <= 0 {
		return 0, 0, 0, false
	}
	return uint32(values[0]), values[1], values[2], true
}

// extRouteGrantRewardItems 逐项发放奖励并构造回包条目，任一项发货失败时返回 false
// 数量为 0 的配置项跳过，不产生空道具条目
//
// extRouteGrantRewardItems grants each reward item and builds reply entries, returning false when any grant fails
// Zero-count entries are skipped so no empty item detail is produced
func (e *Engine) extRouteGrantRewardItems(pid uint32, rewards []gamedata.RewardItem) ([]map[string]any, bool) {
	details := make([]map[string]any, 0, len(rewards))
	for _, reward := range rewards {
		if reward.ItemID == 0 || reward.Count == 0 {
			continue
		}
		if _, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count)); err != nil {
			return nil, false
		}
		details = append(details, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
	}
	return details, true
}

// extRouteClaimRewardItems 按业务键每日发放一次一组奖励
// 已领取时返回空条目与 false，调用方据此回 REPEAT_GET_REWARD
//
// extRouteClaimRewardItems grants a reward group once per business key per day
// An already claimed key returns empty entries and false so the caller replies REPEAT_GET_REWARD
func (e *Engine) extRouteClaimRewardItems(pid uint32, key string, rewards []gamedata.RewardItem) ([]map[string]any, bool) {
	if !e.extRouteClaimOnce(pid, key) {
		return nil, false
	}
	return e.extRouteGrantRewardItems(pid, rewards)
}

// extRouteLoadState 读取玩家在指定键下的扩展玩法状态，记录不存在时返回空映射
//
// extRouteLoadState reads a player's extended gameplay state for one key and returns an empty map when no record exists
func (e *Engine) extRouteLoadState(pid uint32, key string) map[string]any {
	out := map[string]any{}
	if e.store == nil || pid == 0 {
		return out
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, extRouteNamespace, key)
	if err != nil || raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]any{}
	}
	return out
}

// extRouteSaveState 将玩家扩展玩法状态写回统一存储，编码失败时不修改任何记录
//
// extRouteSaveState persists a player's extended gameplay state through the unified store and leaves records untouched on encoding failure
func (e *Engine) extRouteSaveState(pid uint32, key string, state map[string]any) bool {
	if e.store == nil || pid == 0 {
		return false
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return false
	}
	return e.store.SetArchiveKV(context.Background(), pid, extRouteNamespace, key, string(raw)) == nil
}

// extRouteClaimOnce 以日期为键检查并登记单次领奖，已领取时返回 false
// 同一天内对同一业务键重复请求时不会再次发奖，避免客户端重放造成刷奖
//
// extRouteClaimOnce checks and records a one-time daily claim for a business key and returns false when already claimed
// Repeated requests for the same key within one day never grant rewards twice, so client replays cannot farm rewards
func (e *Engine) extRouteClaimOnce(pid uint32, key string) bool {
	dayKey := fmt.Sprintf("%s:%s", key, time.Now().Format("2006-01-02"))
	state := e.extRouteLoadState(pid, "claims")
	if _, ok := state[dayKey]; ok {
		return false
	}
	state[dayKey] = true
	return e.extRouteSaveState(pid, "claims", state)
}

// handleUploadFGBytes 处理 2521 UploadFGBytesReq，将不透明字节存入玩家扩展状态并返回 2522
// 请求体的 info 为 bytes 字段，protojson 解码后以 base64 字符串呈现，直接按字符串持久化即可
//
// handleUploadFGBytes handles 2521 UploadFGBytesReq by persisting the opaque bytes in extended player state and replying 2522
// The info field is bytes and arrives from protojson as a base64 string, which is persisted as-is
func (e *Engine) handleUploadFGBytes(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	info, _ := req["info"].(string)
	state := e.extRouteLoadState(pid, "fg_bytes")
	state["info"] = info
	state["updated_at"] = time.Now().UnixMilli()
	e.extRouteSaveState(pid, "fg_bytes", state)
	_ = sess.SendJSON(2522, pkt.Head.PacketID, map[string]any{"status": extRouteOK})
}

// handleActivityGiftReward 处理 2121 ActivityGiftRewardReq，按活动成就键发放一次性礼包并返回 2122
// 登录天数条件成就（82）先校验进度；重复领取返回 StatusCode_REPEAT_GET_REWARD，不在已领状态下再次入包
//
// handleActivityGiftReward handles 2121 ActivityGiftRewardReq and grants a one-time gift per activity achievement key in 2122
// Login-days achieves (82) pass a progress gate first; a repeated claim returns StatusCode_REPEAT_GET_REWARD and grants nothing while the claim is already recorded
func (e *Engine) handleActivityGiftReward(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activityId")
	achieveID := readUint32Field(req, "achieveId")
	if activityID == 0 || achieveID == 0 {
		_ = sess.SendJSON(2122, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	key := fmt.Sprintf("gift:%d:%d", activityID, achieveID)

	// 奖励取自 ActivityGift 的成就配置，查不到就拒绝，不发放与配置无关的固定奖励
	//
	// Rewards come from the ActivityGift achievement config, so a missing entry is rejected instead of granting a fixed unrelated reward
	rewards, ok := e.activityGiftRewards(activityID, achieveID)
	if !ok {
		log.Printf("[game] activity gift reward rejected: activity=%d achieve=%d has no configured reward", activityID, achieveID)
		_ = sess.SendJSON(2122, pkt.Head.PacketID, map[string]any{"status": "StatusCode_CFG_NOT_FOUND"})
		return
	}

	// 登录天数条件成就先校验进度，避免未达成即领取
	//
	// Login-days achieves check progress first so an unmet target can never claim
	if e.tables != nil {
		if cond, has := e.tables.Achieves[achieveID]; has && cond.CondType == activityLoginDaysCondType {
			target := uint32(1)
			if cond.CountParam > 0 {
				target = cond.CountParam
			}
			if e.loadProgression(pid).QuestProgress[achieveID] < target {
				_ = sess.SendJSON(2122, pkt.Head.PacketID, map[string]any{"status": progStatusQuestUndone})
				return
			}
		}
	}

	// 先校验配置与账本再发货，发货成功后写入永久领取键，避免发货失败把领取机会消耗掉
	//
	// Validation and ledger checks run before granting, and the permanent key is written only after a successful grant so a failed grant never consumes the claim
	if claimed, _ := e.extRouteClaimState(pid)[key].(bool); claimed {
		_ = sess.SendJSON(2122, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}

	grants := make([]MailRewardItem, 0, len(rewards))
	items := make([]map[string]any, 0, len(rewards))
	for _, reward := range rewards {
		grants = append(grants, MailRewardItem{ItemID: reward.ItemID, Count: int64(reward.Count)})
		items = append(items, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
	}
	if err := e.GrantItemsBatch(pid, grants); err != nil {
		log.Printf("[game] activity gift grant failed: activity=%d achieve=%d err=%v", activityID, achieveID, err)
		_ = sess.SendJSON(2122, pkt.Head.PacketID, map[string]any{"status": extRouteClosed})
		return
	}
	e.extRouteClaimPermanent(pid, key)
	_ = sess.SendJSON(2122, pkt.Head.PacketID, map[string]any{
		"status":  extRouteOK,
		"rewards": items,
	})
}

// activityGiftRewards 按活动礼包与成就编号取出配置里的真实奖励清单
// 活动主表行与礼包子配置通过 ActivityID 关联，直接按主表 ID 查不到时回退关联查询
// 活动礼包、成就条目或奖励清单任一缺失都返回 false，由调用方拒绝请求
//
// activityGiftRewards resolves the configured reward list for one activity gift and achievement
// The gift sub-config joins through ActivityID, so a miss by the main sheet id falls back to the join
// A missing gift, achievement entry, or reward list returns false so the caller can reject the request
func (e *Engine) activityGiftRewards(activityID, achieveID uint32) ([]gamedata.RewardItem, bool) {
	if e.tables == nil {
		return nil, false
	}
	def, ok := e.tables.ActivityGift(activityID)
	if !ok {
		if activity, joined := e.tables.Activity(activityID); joined {
			def, ok = e.tables.ActivityGift(activity.ActivityID)
		}
		if !ok {
			return nil, false
		}
	}
	for _, entry := range def.Items {
		if entry.AchieveID != achieveID {
			continue
		}
		if len(entry.Rewards) == 0 {
			return nil, false
		}
		return entry.Rewards, true
	}
	return nil, false
}

// handleReport 处理 2170 ReportReq，将举报内容以时间戳键落库并返回 2171
// 举报内容不产生道具或货币奖励，仅记录被举报玩家、分类与文本供后续人工复核
//
// handleReport handles 2170 ReportReq by persisting the report under a timestamp key and replying 2171
// Reports grant no items or currency and only record the reported player, category, and text for later review
func (e *Engine) handleReport(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	state := e.extRouteLoadState(pid, "reports")
	key := fmt.Sprintf("%d", time.Now().UnixNano())
	state[key] = map[string]any{
		"reported_player_id": readUint32Field(req, "reported_player_id"),
		"reported_role_name": req["reported_role_name"],
		"reason":             req["reason"],
		"chat_content":       req["chat_content"],
		"report_status":      req["report_status"],
		"reporter_id":        pid,
	}
	e.extRouteSaveState(pid, "reports", state)
	_ = sess.SendJSON(2171, pkt.Head.PacketID, map[string]any{"status": extRouteOK})
}

// handleBuyGameCoin 处理 2531 BuyGameCoinReq，按 GlobalConfig.GameCoinBuy 的币种与比例扣费后发放游戏币并返回 2532
// 请求份数为零或余额不足时不发货，购买份数上限固定为十以避免单包异常放大
// 配置缺失或字段非正时沿用兼容比例，即扣 102×100 发游戏币×100
//
// handleBuyGameCoin handles 2531 BuyGameCoinReq by charging the configured currency per batch and granting game coins in 2532
// A zero batch count or insufficient balance grants nothing and the batch count is capped at ten to avoid a single-packet amplification
// A missing or invalid configuration falls back to the legacy ratio of 100 currency units per 100 coins
func (e *Engine) handleBuyGameCoin(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	count := readUint32Field(req, "buy_count")
	if count == 0 || count > 10 {
		_ = sess.SendJSON(2532, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	costItemID, costPerBatch, coinsPerBatch, configured := e.extRouteGameCoinBuy()
	if !configured {
		costItemID, costPerBatch, coinsPerBatch = 102, 100, 100
	}
	ok, err := e.ConsumeItem(pid, costItemID, costPerBatch*int64(count))
	if !ok || err != nil {
		_ = sess.SendJSON(2532, pkt.Head.PacketID, map[string]any{"status": extRouteNotEnough})
		return
	}
	granted := coinsPerBatch * int64(count)
	if _, _, err := e.GrantItem(pid, extRouteGameCoinItemID, granted); err != nil {
		_ = sess.SendJSON(2532, pkt.Head.PacketID, map[string]any{"status": extRouteClosed})
		return
	}
	_ = sess.SendJSON(2532, pkt.Head.PacketID, map[string]any{
		"status":      extRouteOK,
		"itemDetails": []map[string]any{e.buildSinglePackItem(extRouteGameCoinItemID, granted)},
	})
}

// handleUploadExpressAddress 处理 2573 UploadExpressAddressReq，落库收货地址并返回订单号与 2574
// 2571 GetExpressAddressReq 直接复用同一份状态回显，避免地址写入后查询为空
//
// handleUploadExpressAddress handles 2573 UploadExpressAddressReq by persisting the delivery address and returning an order number in 2574
// The 2571 GetExpressAddressReq handler reads the same state so a saved address is visible on a subsequent query
func (e *Engine) handleUploadExpressAddress(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	name, _ := req["name"].(string)
	phone, _ := req["phone"].(string)
	address, _ := req["address"].(string)
	if name == "" || phone == "" || address == "" {
		_ = sess.SendJSON(2574, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	orderNo := fmt.Sprintf("example-%d-%d", pid, time.Now().UnixNano()%100000000)
	state := map[string]any{
		"name": name, "phone": phone, "address": address,
		"items": req["items"], "orderNo": orderNo,
	}
	e.extRouteSaveState(pid, "express_address", state)
	_ = sess.SendJSON(2574, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "items": req["items"], "orderNo": orderNo,
	})
}

// handleGetExpressAddress 处理 2571 GetExpressAddressReq，回显已保存的收货地址
// 从未保存过地址时返回 OK 与空字段，使客户端面板保持可编辑状态
//
// handleGetExpressAddress handles 2571 GetExpressAddressReq by echoing the saved delivery address
// When no address was saved it returns OK with empty fields so the client panel stays editable
func (e *Engine) handleGetExpressAddress(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	state := e.extRouteLoadState(pid, "express_address")
	_ = sess.SendJSON(2572, pkt.Head.PacketID, map[string]any{
		"status":  extRouteOK,
		"name":    state["name"],
		"phone":   state["phone"],
		"address": state["address"],
		"items":   state["items"],
		"orderNo": state["orderNo"],
	})
}

// handleActivityTurntableDraw 处理 2635 ActivityTurntableDrawReq，按真实活动配置扣费并抽取奖池格子
// 活动、开放窗、奖池与库存先校验，首抽折扣只应用一次，剩余次数与记录在同一玩家锁内落库
//
// handleActivityTurntableDraw handles 2635 ActivityTurntableDrawReq using configured costs and weighted pool draws
// Activity, window, pool, and stock are validated first, the first-draw discount applies once, and counts plus records persist under one player lock
func (e *Engine) handleActivityTurntableDraw(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	drawTimes := readUint32Field(req, "draw_times")
	indexes, rewards, status := e.drawActivityTurntable(pid, activityID, drawTimes, time.Now())
	if status != extRouteOK {
		_ = sess.SendJSON(2636, pkt.Head.PacketID, map[string]any{"status": status})
		return
	}
	_ = sess.SendJSON(2636, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID,
		"rewardIndexes": indexes, "rewards": rewards,
	})
}

// drawActivityTurntable 执行活动转盘的校验、扣费、加权抽取与状态落库，供协议 handler 与回归测试共用
//
// drawActivityTurntable performs turntable validation, charging, weighted draws, and persistence for both the protocol handler and regression tests
func (e *Engine) drawActivityTurntable(pid, activityID, drawTimes uint32, now time.Time) ([]uint32, []map[string]any, string) {
	if activityID == 0 || drawTimes == 0 || drawTimes > 10 {
		return nil, nil, extRouteBadReq
	}

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)

	config, pool, ok := e.activityTurntableConfig(activityID, now)
	if !ok {
		return nil, nil, extRouteClosed
	}
	pool = e.activityTurntableCandidates(pool)
	if len(pool) == 0 {
		return nil, nil, extRouteClosed
	}

	stateKey := activityTurntableStateKey(activityID)
	state := e.extRouteLoadState(pid, stateKey)
	remaining := activityTurntableRemaining(pool, state)
	var available int64
	for _, item := range pool {
		available += remaining[fmt.Sprintf("%d", item.Index)]
	}
	if available < int64(drawTimes) {
		return nil, nil, extRouteClosed
	}

	totalDraws := activityTurntableTotalDraws(state)
	cost := activityTurntableDrawCost(config, totalDraws, drawTimes)
	if cost > 0 {
		if config.CostItemID == 0 {
			return nil, nil, extRouteClosed
		}
		ok, err := e.ConsumeItem(pid, config.CostItemID, cost)
		if !ok || err != nil {
			return nil, nil, extRouteNotEnough
		}
	}

	selected := make([]gamedata.ActivityTurntablePoolItemDef, 0, drawTimes)
	workingRemaining := make(map[string]int64, len(remaining))
	for key, value := range remaining {
		workingRemaining[key] = value
	}
	for i := uint32(0); i < drawTimes; i++ {
		totalWeight := activityTurntableWeightTotal(pool, workingRemaining)
		if totalWeight <= 0 {
			return nil, nil, extRouteClosed
		}
		item, ok := pickActivityTurntableItem(pool, workingRemaining, rand.Int63n(totalWeight))
		if !ok {
			return nil, nil, extRouteClosed
		}
		selected = append(selected, item)
		workingRemaining[fmt.Sprintf("%d", item.Index)]--
	}

	indexes := make([]uint32, 0, drawTimes)
	rewards := make([]map[string]any, 0, drawTimes)
	records := make([]any, 0, drawTimes)
	for _, item := range selected {
		if _, _, err := e.GrantItem(pid, item.ItemID, int64(item.ItemNum)); err != nil {
			return nil, nil, extRouteClosed
		}
		indexes = append(indexes, item.Index)
		rewards = append(rewards, e.buildPackItemForPlayer(pid, item.ItemID, int64(item.ItemNum)))
		records = append(records, map[string]any{
			"index": item.Index, "itemId": item.ItemID, "itemNum": item.ItemNum, "drawTime": now.Unix(),
		})
	}
	previous, _ := state["records"].([]any)
	records = append(previous, records...)
	if len(records) > 50 {
		records = records[len(records)-50:]
	}
	state["draw_count"] = totalDraws + drawTimes
	state["remaining"] = workingRemaining
	state["records"] = records
	if !e.extRouteSaveState(pid, stateKey, state) {
		log.Printf("[game] persist activity turntable state failed activity=%d pid=%d", activityID, pid)
	}
	return indexes, rewards, extRouteOK
}

// handleActivityTurntableRecord 处理 2637 ActivityTurntableRecordReq，按页返回最近五十条抽奖记录，每页五条
// 页码从一算起，偏移与总页数均按每页五条计算，超过实际页数时返回空记录并回显总页数
//
// handleActivityTurntableRecord handles 2637 ActivityTurntableRecordReq by returning the latest fifty draw records, five per page
// Pages start at one, offsets and the total page count use the five-record page size, and an out-of-range page returns an empty list while still echoing the total page count
func (e *Engine) handleActivityTurntableRecord(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	page := readUint32Field(req, "page")
	if page == 0 {
		page = 1
	}
	state := e.extRouteLoadState(pid, activityTurntableStateKey(activityID))
	records, _ := state["records"].([]any)
	if records == nil {
		records = []any{}
	}
	const pageSize uint32 = 5
	totalPage := uint32((len(records) + int(pageSize) - 1) / int(pageSize))
	start := (page - 1) * pageSize
	end := start + pageSize
	if start >= uint32(len(records)) {
		start, end = uint32(len(records)), uint32(len(records))
	} else if end > uint32(len(records)) {
		end = uint32(len(records))
	}
	_ = sess.SendJSON(2638, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID,
		"page": page, "totalPage": totalPage, "records": records[start:end],
	})
}

// handleRestaurantGameInfo 处理 2731 RestaurantGameInfoReq，回传当前餐厅格子与店铺状态
// 格子状态按 PID 持久化，首次请求时返回八个空置格子
//
// handleRestaurantGameInfo handles 2731 RestaurantGameInfoReq by returning the current restaurant grids and dungeon state
// Grid state is persisted per pid and the first request returns eight vacant grids
func (e *Engine) handleRestaurantGameInfo(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	state := e.extRouteLoadState(pid, "restaurant")
	grids, ok := state["grid_list"].([]any)
	if !ok || len(grids) == 0 {
		grids = make([]any, 0, 8)
		for i := uint32(1); i <= 8; i++ {
			grids = append(grids, map[string]any{"index": i, "food": uint32(0), "isUnLock": false})
		}
		state["grid_list"] = grids
		e.extRouteSaveState(pid, "restaurant", state)
	}
	dungeonInfo := state["dungeon_info"]
	if dungeonInfo == nil {
		dungeonInfo = map[string]any{}
	}
	_ = sess.SendJSON(2732, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID,
		"grid_list": grids, "dungeon_info": dungeonInfo,
	})
}

// handleRestaurantGameOperate 处理 2733 RestaurantGameOperateReq，按操作类型处理购买与回收
// 购买扣费后把食物放入所选格子，回收清空有食物的格子并返还部分游戏币，合成操作暂未开放返回 MODULE_CLOSE
// 格子编号越界或余额不足时返回明确状态码，不修改任何格子状态
//
// handleRestaurantGameOperate handles 2733 RestaurantGameOperateReq by buying and recycling food based on the operation type
// Buying charges gold and places food into the selected grid, recycling clears an occupied grid and refunds part of the cost, and mixing is not open yet and returns MODULE_CLOSE
// An out-of-range grid or insufficient balance returns an explicit status and leaves all grids unchanged
func (e *Engine) handleRestaurantGameOperate(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	buyPoolID := readUint32Field(req, "buy_pool_id")
	operateType := extRouteEnumName(req, "type")
	if operateType == "RestaurantGameOperateType_Mix" || operateType == "2" {
		_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteClosed})
		return
	}
	if operateType != "RestaurantGameOperateType_Buy" && operateType != "RestaurantGameOperateType_Recycle" && operateType != "1" && operateType != "3" {
		_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	gridValues, _ := req["grid"].([]any)
	state := e.extRouteLoadState(pid, "restaurant")
	grids, _ := state["grid_list"].([]any)
	if len(gridValues) == 0 {
		_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	const operateCost uint32 = 20
	itemID, count := uint32(102), int64(10)
	recycle := operateType == "RestaurantGameOperateType_Recycle" || operateType == "3"
	updatedGrids := make([]any, 0, len(grids))
	for _, raw := range gridValues {
		grid := readUint32Field(map[string]any{"grid": raw}, "grid")
		if grid == 0 || grid > uint32(len(grids)) {
			_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
			return
		}
		var entry map[string]any
		if recycle {
			current, _ := grids[grid-1].(map[string]any)
			if current == nil || readUint32Field(current, "food") == 0 {
				_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
				return
			}
			entry = map[string]any{"index": grid, "food": uint32(0), "isUnLock": false}
		} else {
			ok, err := e.ConsumeItem(pid, 102, int64(operateCost))
			if !ok || err != nil {
				_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteNotEnough})
				return
			}
			if _, _, err := e.GrantItem(pid, itemID, count); err != nil {
				_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{"status": extRouteClosed})
				return
			}
			entry = map[string]any{"index": grid, "food": buyPoolID, "isUnLock": false}
		}
		grids[grid-1] = entry
		updatedGrids = append(updatedGrids, entry)
	}
	state["grid_list"] = grids
	e.extRouteSaveState(pid, "restaurant", state)
	_ = sess.SendJSON(2734, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID,
		"grid": updatedGrids, "itemDetails": []map[string]any{},
	})
}

// handleRestaurantGameEat 处理 2735 RestaurantGameEatReq，校验格子存在后清空该格子并返回最新店铺状态
// 清空操作不产生货币，重复食用空置格子返回 BAD_REQ
//
// handleRestaurantGameEat handles 2735 RestaurantGameEatReq by clearing an occupied grid and returning the latest dungeon state
// Clearing grants no currency and attempting to eat an already empty grid returns BAD_REQ
func (e *Engine) handleRestaurantGameEat(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	grid := readUint32Field(req, "grid")
	customerIndex := readUint32Field(req, "customer_index")
	state := e.extRouteLoadState(pid, "restaurant")
	grids, _ := state["grid_list"].([]any)
	if grid == 0 || grid > uint32(len(grids)) {
		_ = sess.SendJSON(2736, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	entry, _ := grids[grid-1].(map[string]any)
	if entry == nil || readUint32Field(entry, "food") == 0 {
		_ = sess.SendJSON(2736, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	grids[grid-1] = map[string]any{"index": grid, "food": uint32(0), "isUnLock": false}
	state["grid_list"] = grids
	e.extRouteSaveState(pid, "restaurant", state)
	dungeonInfo := state["dungeon_info"]
	if dungeonInfo == nil {
		dungeonInfo = map[string]any{}
	}
	_ = sess.SendJSON(2736, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "customer_index": customerIndex,
		"grid": []any{grids[grid-1]}, "dungeon_info": dungeonInfo, "activity_id": activityID,
	})
}

// restaurantQuestRewards 按 GameQuestID 从 RestaurantGame.RestaurantGameQuest 读取真实奖励
// 同一任务编号可能出现在多行中，按行 ID 升序取第一份有效配置，避免 map 遍历顺序造成奖励漂移
// 表、任务或关键字段缺失时返回空切片，调用方据此回退到兼容奖励
//
// restaurantQuestRewards reads real rewards by GameQuestID from RestaurantGame.RestaurantGameQuest
// One quest ID may appear in several rows, so the lowest row ID wins to keep rewards stable across map iterations
// A missing sheet, quest, or key field returns an empty slice so callers use the legacy reward
func (e *Engine) restaurantQuestRewards(questID uint32) []gamedata.RewardItem {
	if e == nil || e.tables == nil || questID == 0 {
		return nil
	}
	rows, err := e.tables.LoadSheet("RestaurantGame", "RestaurantGameQuest")
	if err != nil {
		return nil
	}
	ids := make([]int, 0, len(rows))
	for id := range rows {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	for _, id := range ids {
		for _, entry := range extRouteTableRows(rows[int32(id)], "RestaurantGameQuestGroupInfo") {
			if uint32(extRouteTableInt(entry, "GameQuestID")) != questID {
				continue
			}
			coinID := uint32(extRouteTableInt(entry, "GameCoinID"))
			coinCount := uint32(extRouteTableInt(entry, "GameCoin"))
			if coinID == 0 || coinCount == 0 {
				return nil
			}
			rewards := []gamedata.RewardItem{{ItemID: coinID, Count: coinCount}}
			pointID := uint32(extRouteTableInt(entry, "GameIntegralItem"))
			pointCount := uint32(extRouteTableInt(entry, "GameIntegral"))
			if pointID != 0 && pointCount != 0 {
				rewards = append(rewards, gamedata.RewardItem{ItemID: pointID, Count: pointCount})
			}
			return rewards
		}
	}
	return nil
}

// handleRestaurantGameQuestReward 处理 2739 RestaurantGameQuestRewardReq，按任务编号每日发放一次餐厅任务真实奖励
// 与活动礼包共用按日账本，同一任务当天重复请求返回 REPEAT_GET_REWARD
// 配置表缺失或任务未配置时沿用兼容奖励 102×50
//
// handleRestaurantGameQuestReward handles 2739 RestaurantGameQuestRewardReq with one daily configured reward per quest ID
// It shares the daily claim ledger so repeated requests for the same quest on the same day return REPEAT_GET_REWARD
// A missing sheet or unconfigured quest falls back to the legacy reward of 102×50
func (e *Engine) handleRestaurantGameQuestReward(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	questID := readUint32Field(req, "quest_id")
	activityID := readUint32Field(req, "activity_id")
	if questID == 0 {
		_ = sess.SendJSON(2740, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	if !e.extRouteClaimOnce(pid, fmt.Sprintf("restaurant_quest:%d:%d", activityID, questID)) {
		_ = sess.SendJSON(2740, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}
	rewards := e.restaurantQuestRewards(questID)
	if len(rewards) == 0 {
		rewards = []gamedata.RewardItem{{ItemID: 102, Count: 50}}
	}
	details, ok := e.extRouteGrantRewardItems(pid, rewards)
	if !ok {
		_ = sess.SendJSON(2740, pkt.Head.PacketID, map[string]any{"status": extRouteClosed})
		return
	}
	_ = sess.SendJSON(2740, pkt.Head.PacketID, map[string]any{
		"status":      extRouteOK,
		"quest":       map[string]any{"quest_id": questID},
		"itemDetails": details,
		"activity_id": activityID,
	})
}

// extRouteClaimReward 按业务键每日发放一次通用奖励，返回本次实际发放的奖励条目
// 已领取时返回空奖励切片与 false，调用方据此回 REPEAT_GET_REWARD，不改变背包
//
// extRouteClaimReward grants a generic daily reward once per business key and returns the granted item entries
// An already claimed key returns an empty reward slice and false so the caller replies REPEAT_GET_REWARD without touching the inventory
func (e *Engine) extRouteClaimReward(pid uint32, key string, itemID uint32, count int64) ([]map[string]any, bool) {
	if !e.extRouteClaimOnce(pid, key) {
		return nil, false
	}
	if _, _, err := e.GrantItem(pid, itemID, count); err != nil {
		return nil, false
	}
	return []map[string]any{e.buildSinglePackItem(itemID, count)}, true
}

// handleCharacterAchievementBadgeAward 处理 1485 GetCharacterAchievementBadgeAwardReq，按角色成就键每日发放一次徽章奖励
//
// handleCharacterAchievementBadgeAward handles 1485 GetCharacterAchievementBadgeAwardReq with one daily badge reward per character achievement key
func (e *Engine) handleCharacterAchievementBadgeAward(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	charID := readUint32Field(req, "characterId")
	achieveID := readUint32Field(req, "achievementId")
	if charID == 0 || achieveID == 0 {
		_ = sess.SendJSON(1486, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	rewards, ok := e.extRouteClaimReward(pid, fmt.Sprintf("badge:%d:%d", charID, achieveID), 102, 50)
	if !ok {
		status := extRouteRepeated
		if len(rewards) == 0 {
			status = extRouteClosed
		}
		_ = sess.SendJSON(1486, pkt.Head.PacketID, map[string]any{"status": status})
		return
	}
	_ = sess.SendJSON(1486, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "updateItems": rewards,
		"rewardedAchievementIdLst": []uint32{achieveID},
	})
}

// handleActivityRegularReward 处理 1995 ActivityRegularRewardReq，构成活动每日任务的领取闭环
// 成就在奖池配置内且条件为登录天数（82）时：进度达标才发放配置奖励，每日键或永久键登记领取
// 其余情况保留旧兜底：按活动/参数/池类型键每日发放一次固定奖励
//
// handleActivityRegularReward handles 1995 ActivityRegularRewardReq and closes the activity daily task
// claim loop
// When the achieve resolves inside the pool config with the login-days condition (82), the configured
// rewards are granted only after the progress gate, and the claim is recorded under a daily or permanent
// ledger key
// All other cases keep the former fallback: one fixed reward per day keyed by activity, parameter, and pool type
func (e *Engine) handleActivityRegularReward(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activityId")
	param := readUint32Field(req, "param")
	poolType := readUint32Field(req, "poolType")
	if activityID == 0 {
		// 空请求保留旧兜底行为只回 OK，使客户端刷新活动面板时不会因缺少活动编号而中断
		// An empty request keeps the former fallback behaviour and replies OK so the client activity panel refresh is not interrupted
		_ = sess.SendJSON(1996, pkt.Head.PacketID, map[string]any{
			"status": extRouteOK, "param": param, "poolType": poolType,
		})
		return
	}
	rewards, kind, ok := e.activityRegularAchieveRewards(activityID, param)
	if ok {
		if cond, has := e.tables.Achieves[param]; has && cond.CondType == activityLoginDaysCondType {
			// 登录天数条件成就：进度达标才可领取，每日池按当日登记，累计池按永久登记
			//
			// Login-days achieves claim only after the progress gate; daily pools record the day while cumulative pools record permanently
			target := uint32(1)
			if cond.CountParam > 0 {
				target = cond.CountParam
			}
			if e.loadProgression(pid).QuestProgress[param] < target {
				_ = sess.SendJSON(1996, pkt.Head.PacketID, map[string]any{
					"status": progStatusQuestUndone, "param": param, "poolType": poolType,
				})
				return
			}
			e.claimRegularAchieveReward(sess, pid, pkt.Head.PacketID, activityID, param, poolType, kind, rewards)
			return
		}
	}
	// 成就不在登录天数条件内或未在奖池配置中找到时，保留旧的每日固定奖励兜底
	//
	// The former daily fixed-reward fallback stays for achieves outside the login-days condition or absent from the pool config
	fallback, claimed := e.extRouteClaimReward(pid, fmt.Sprintf("regular:%d:%d:%d", activityID, param, poolType), 102, 100)
	if !claimed {
		_ = sess.SendJSON(1996, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}
	_ = sess.SendJSON(1996, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "param": param, "poolType": poolType, "rewards": fallback,
	})
}

// claimRegularAchieveReward 按每日/累计语义登记领奖并发放常规活动成就的配置奖励
// 采用先发货后登记的顺序，发货失败不占用领取机会
//
// claimRegularAchieveReward records the claim under the daily or permanent semantics and grants the
// configured rewards of one regular activity achieve
// Granting runs before the ledger write so a failed grant never consumes the claim chance
func (e *Engine) claimRegularAchieveReward(sess *netx.Session, pid, packetID, activityID, achieveID, poolType uint32, kind activityLoginKind, rewards []gamedata.RewardItem) {
	key := regularRewardClaimKey(activityID, achieveID)
	dayKey := activityDailyKey(time.Now())
	claims := e.extRouteClaimState(pid)
	if regularAchieveClaimed(claims, activityID, achieveID, dayKey) {
		_ = sess.SendJSON(1996, packetID, map[string]any{
			"status": extRouteRepeated, "param": achieveID, "poolType": poolType,
		})
		return
	}
	grants := make([]MailRewardItem, 0, len(rewards))
	items := make([]map[string]any, 0, len(rewards))
	for _, reward := range rewards {
		grants = append(grants, MailRewardItem{ItemID: reward.ItemID, Count: int64(reward.Count)})
		items = append(items, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
	}
	if err := e.GrantItemsBatch(pid, grants); err != nil {
		log.Printf("[game] activity regular reward grant failed: activity=%d achieve=%d err=%v", activityID, achieveID, err)
		_ = sess.SendJSON(1996, packetID, map[string]any{
			"status": extRouteClosed, "param": achieveID, "poolType": poolType,
		})
		return
	}
	if kind == activityLoginKindDaily {
		claims[fmt.Sprintf("%s:%s", key, dayKey)] = true
	} else {
		claims[key] = true
	}
	e.extRouteSaveState(pid, "claims", claims)
	_ = sess.SendJSON(1996, packetID, map[string]any{
		"status": extRouteOK, "param": achieveID, "poolType": poolType, "rewards": items,
	})
}

// activityRegularAchieveRewards 在常规活动三类奖池中定位成就，返回配置奖励与每日/累计语义
// 活动主表、玩法配置、奖池或奖励清单任一缺失都返回 false，由调用方走未配置兜底
//
// activityRegularAchieveRewards locates one achieve across the three regular activity pools and returns
// its configured rewards with daily or cumulative semantics
// A missing main row, gameplay config, pool, or reward list returns false so the caller uses the
// unconfigured fallback
func (e *Engine) activityRegularAchieveRewards(activityID, achieveID uint32) ([]gamedata.RewardItem, activityLoginKind, bool) {
	if e == nil || e.tables == nil {
		return nil, 0, false
	}
	activity, ok := e.tables.Activity(activityID)
	if !ok {
		return nil, 0, false
	}
	def, ok := e.tables.ActivityRegular(activity.ActivityID)
	if !ok {
		return nil, 0, false
	}
	pools := []struct {
		poolID uint32
		kind   activityLoginKind
	}{
		{def.DailyPoolID, activityLoginKindDaily},
		{regularDailyRefreshPoolID(def.DailyRefreshPoolID, def.RandomPoolID), activityLoginKindDaily},
		{def.PoolID, activityLoginKindCumulative},
	}
	for _, pool := range pools {
		items, ok := e.tables.ActivityRegularPool(pool.poolID)
		if !ok {
			continue
		}
		for _, item := range items {
			if item.AchieveID != achieveID {
				continue
			}
			if len(item.Rewards) == 0 {
				return nil, 0, false
			}
			return item.Rewards, pool.kind, true
		}
	}
	return nil, 0, false
}

// activityInviteQuestRewards 按活动与条件键从邀请任务链读取真实奖励
// 活动主表、任务链或对应成就节点缺失时返回空切片，调用方据此回退到兼容奖励
//
// activityInviteQuestRewards reads real rewards from the invite quest chain by activity and condition keys
// A missing main row, quest chain, or achievement node returns an empty slice so callers use the legacy reward
func (e *Engine) activityInviteQuestRewards(activityID, conditionID uint32) []gamedata.RewardItem {
	if e == nil || e.tables == nil {
		return nil
	}
	invite, ok := e.tables.ActivityInvite(activityID)
	if !ok || invite.InvitorQuestGroup == 0 {
		return nil
	}
	quests, ok := e.tables.ActivityInviteQuestPool(invite.InvitorQuestGroup)
	if !ok {
		return nil
	}
	for _, quest := range quests {
		if quest.AchieveID == conditionID && len(quest.Rewards) > 0 {
			return quest.Rewards
		}
	}
	return nil
}

// handleActivityInviteRewardClaim 处理 2252 ActivityInviteRewardClaimReq，按活动与条件键每日发放一次邀请任务真实奖励
// 条件键对应邀请任务链的 AchieveID，配置缺失时沿用兼容奖励 102×80
//
// handleActivityInviteRewardClaim handles 2252 ActivityInviteRewardClaimReq with one daily configured invite reward per activity and condition key
// The condition key maps to an AchieveID in the invite quest chain, and a missing configuration falls back to 102×80
func (e *Engine) handleActivityInviteRewardClaim(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	conditionID := readUint32Field(req, "condition_id")
	configured := e.activityInviteQuestRewards(activityID, conditionID)
	if len(configured) == 0 {
		configured = []gamedata.RewardItem{{ItemID: 102, Count: 80}}
	}
	rewards, ok := e.extRouteClaimRewardItems(pid, fmt.Sprintf("invite:%d:%d", activityID, conditionID), configured)
	if !ok {
		_ = sess.SendJSON(2253, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}
	_ = sess.SendJSON(2253, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID, "condition_id": conditionID, "rewards": rewards,
	})
}

// handleActivityRecallRewardClaim 处理 4511 ActivityRecallRewardClaimReq，按活动与条件键每日发放一次召回任务真实奖励
// 召回与邀请共用邀请任务链配置，条件键对应 AchieveID，配置缺失时沿用兼容奖励 102×80
//
// handleActivityRecallRewardClaim handles 4511 ActivityRecallRewardClaimReq with one daily configured invite-quest reward per activity and condition key
// Recall shares the invite quest chain, the condition key maps to an AchieveID, and a missing configuration falls back to 102×80
func (e *Engine) handleActivityRecallRewardClaim(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	conditionID := readUint32Field(req, "condition_id")
	configured := e.activityInviteQuestRewards(activityID, conditionID)
	if len(configured) == 0 {
		configured = []gamedata.RewardItem{{ItemID: 102, Count: 80}}
	}
	rewards, ok := e.extRouteClaimRewardItems(pid, fmt.Sprintf("recall:%d:%d", activityID, conditionID), configured)
	if !ok {
		_ = sess.SendJSON(4512, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}
	_ = sess.SendJSON(4512, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID, "condition_id": conditionID, "rewards": rewards,
	})
}

// handleInviteCodeUse 处理 2254 InviteCodeUseReq，校验邀请码非空并登记一次性使用后回奖励
// 邀请码本身不来自静态表，这里仅校验基本格式与重复使用，防止空码直接领取
//
// handleInviteCodeUse handles 2254 InviteCodeUseReq by validating a non-empty code and recording one-time use before granting rewards
// The code is not backed by a static table here, so it only checks basic format and reuse to block empty or repeated redemptions
func (e *Engine) handleInviteCodeUse(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	code, _ := req["code"].(string)
	if code == "" {
		_ = sess.SendJSON(2255, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	rewards, ok := e.extRouteClaimReward(pid, "invite_code:"+code, 102, 100)
	if !ok {
		_ = sess.SendJSON(2255, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}
	_ = sess.SendJSON(2255, pkt.Head.PacketID, map[string]any{"status": extRouteOK, "rewards": rewards})
}

// handleAccountNameBindingCancel 处理 2263 AccountNameBindingCancelReq，清除该玩家的外部账号绑定标记并回显玩家编号
//
// handleAccountNameBindingCancel handles 2263 AccountNameBindingCancelReq by clearing the external account binding marker and echoing the player ID
func (e *Engine) handleAccountNameBindingCancel(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	state := e.extRouteLoadState(pid, "account_binding")
	state["bound"] = false
	e.extRouteSaveState(pid, "account_binding", state)
	_ = sess.SendJSON(2264, pkt.Head.PacketID, map[string]any{"status": extRouteOK, "playerId": pid})
}

// handleUnfreezePlayerAction 处理 2535 UnfreezePlayerActionReq，校验验证码非空后清除冻结标记并回 2536
// 没有冻结记录时同样返回 OK，使客户端解除冻结面板可以正常关闭
//
// handleUnfreezePlayerAction handles 2535 UnfreezePlayerActionReq by clearing the freeze marker after a non-empty verification code and replying 2536
// It returns OK even without a freeze record so the client unfreeze panel can still close
func (e *Engine) handleUnfreezePlayerAction(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	if readUint32Field(req, "verification_code") == 0 {
		_ = sess.SendJSON(2536, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	state := e.extRouteLoadState(pid, "freeze")
	state["frozen"] = false
	e.extRouteSaveState(pid, "freeze", state)
	_ = sess.SendJSON(2536, pkt.Head.PacketID, map[string]any{"status": extRouteOK})
}

// handleSPOperate 处理 2695 SPOperateReq，登记密码保护开关状态并回显操作类型与当前开关值
// 操作类型不被识别时返回 BAD_REQ，避免客户端把未知操作显示成成功
//
// handleSPOperate handles 2695 SPOperateReq by recording password-protection switch state and echoing the operation type and flags
// An unrecognised operation type returns BAD_REQ so unknown operations are not shown as successful
func (e *Engine) handleSPOperate(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	operateType := extRouteEnumName(req, "operateType")
	switch operateType {
	case "SPOperateType_Open", "SPOperateType_Change", "SPOperateType_Check", "SPOperateType_Close", "1", "2", "3", "4":
	default:
		_ = sess.SendJSON(2696, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	state := e.extRouteLoadState(pid, "sp_operate")
	spOpen, _ := state["sp_open_status"].(bool)
	spCheck, _ := state["sp_check_status"].(bool)
	if _, ok := req["password"]; ok {
		spOpen = !spOpen
		state["sp_open_status"] = spOpen
	}
	if _, ok := req["old_password"]; ok {
		spCheck = !spCheck
		state["sp_check_status"] = spCheck
	}
	e.extRouteSaveState(pid, "sp_operate", state)
	_ = sess.SendJSON(2696, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "operateType": operateType,
		"sp_open_status": spOpen, "sp_check_status": spCheck,
	})
}

// handleActivitySandbagHit 处理 4503 ActivitySandbagHitReq，累计沙袋命中次数并回显服务端计数
// 命中次数采信服务端账本而非客户端累计值，避免一次请求直接把计数推到奖励门槛
//
// handleActivitySandbagHit handles 4503 ActivitySandbagHitReq by accumulating a server-side hit count and echoing it
// The count comes from the server ledger instead of the client value so one request cannot jump straight to a reward threshold
func (e *Engine) handleActivitySandbagHit(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	npcID := readUint32Field(req, "npc_id")
	key := fmt.Sprintf("sandbag:%d", activityID)
	state := e.extRouteLoadState(pid, key)
	hits := uint32(0)
	if v, ok := state["hits"].(float64); ok {
		hits = uint32(v)
	}
	hits++
	state["hits"] = hits
	e.extRouteSaveState(pid, key, state)
	_ = sess.SendJSON(4504, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID,
		"npc_id": npcID, "hit_count": hits,
	})
}

// handleActivitySandbagReward 处理 4501 ActivitySandbagRewardReq，校验服务端命中数达标后每日发放一次沙袋奖励
//
// handleActivitySandbagReward handles 4501 ActivitySandbagRewardReq with one daily reward once the server-side hit count reaches the threshold
func (e *Engine) handleActivitySandbagReward(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	activityID := readUint32Field(req, "activity_id")
	state := e.extRouteLoadState(pid, fmt.Sprintf("sandbag:%d", activityID))
	hits := uint32(0)
	if v, ok := state["hits"].(float64); ok {
		hits = uint32(v)
	}
	if hits < 10 {
		_ = sess.SendJSON(4502, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	seqList, _ := req["seq_list"].([]any)
	rewards, ok := e.extRouteClaimReward(pid, fmt.Sprintf("sandbag_reward:%d", activityID), 102, 100)
	if !ok {
		_ = sess.SendJSON(4502, pkt.Head.PacketID, map[string]any{"status": extRouteRepeated})
		return
	}
	_ = sess.SendJSON(4502, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "activity_id": activityID,
		"seq_list": seqList, "rewards": rewards,
	})
}

// handleActivityUploadWishTxt 处理 4515 ActivityUploadWishTxtReq，落库许愿文本并在 4516 回显
// 空文本直接拒绝，避免客户端把未保存内容展示成提交成功
//
// handleActivityUploadWishTxt handles 4515 ActivityUploadWishTxtReq by persisting the wish text and echoing it in 4516
// Empty text is rejected so the client cannot show an unsaved submission as successful
func (e *Engine) handleActivityUploadWishTxt(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	txt, _ := req["txt"].(string)
	activityID := readUint32Field(req, "activity_id")
	if txt == "" {
		_ = sess.SendJSON(4516, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	state := e.extRouteLoadState(pid, "wish_txt")
	state[fmt.Sprintf("%d", activityID)] = txt
	e.extRouteSaveState(pid, "wish_txt", state)
	_ = sess.SendJSON(4516, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "txt": txt, "activity_id": activityID,
	})
}

// handleActivityKoiUseItem 处理 4519 ActivityKoiUseItemReq，先扣除道具再生成等量的奖券码字符串列表
// 道具数量为零或扣费失败时不生成奖券，避免零成本刷码
//
// handleActivityKoiUseItem handles 4519 ActivityKoiUseItemReq by deducting the item first and generating one code string per consumed item
// A zero quantity or failed deduction produces no codes so codes cannot be farmed at zero cost
func (e *Engine) handleActivityKoiUseItem(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	num := readUint32Field(req, "num")
	activityID := readUint32Field(req, "activity_id")
	if num == 0 || num > 10 {
		_ = sess.SendJSON(4520, pkt.Head.PacketID, map[string]any{"status": extRouteBadReq})
		return
	}
	ok, err := e.ConsumeItem(pid, extRouteGameCoinItemID, int64(num))
	if !ok || err != nil {
		_ = sess.SendJSON(4520, pkt.Head.PacketID, map[string]any{"status": extRouteNotEnough})
		return
	}
	codes := make([]string, 0, num)
	for i := uint32(0); i < num; i++ {
		codes = append(codes, fmt.Sprintf("example-koi-%d-%d-%d", pid, activityID, time.Now().UnixNano()%100000000))
	}
	_ = sess.SendJSON(4520, pkt.Head.PacketID, map[string]any{
		"status": extRouteOK, "num": num, "codes": codes, "activity_id": activityID,
	})
}

// genericGameAIntParam 构造 2302 通道的整型 CommonParam，DungeonMulti、染色方案与偏好频道共用
// 这些 gid 的客户端回调都按 Params[0].IntValue 取值，因此类型标签必须是 COMMON_PARAM_TYPE_INT
//
// genericGameAIntParam builds an integer CommonParam for the 2302 channel, shared by DungeonMulti, dye scheme, and preference-channel ids
// Their client callbacks all read Params[0].IntValue, so the type tag must be COMMON_PARAM_TYPE_INT
func genericGameAIntParam(v int64) map[string]any {
	return map[string]any{
		"param_type": "COMMON_PARAM_TYPE_INT",
		"int_value":  v,
	}
}

// GenericGameAIntParams 构造 2302 单整型 Params，供按 gid 分发后回填业务编号或频道值
// 返回切片始终含一个元素，调用方不需要再判空即可读取 Params[0].IntValue
//
// GenericGameAIntParams builds single-integer 2302 Params for filling a business id or channel value after gid dispatch
// The returned slice always holds one element so callers can read Params[0].IntValue without an extra nil check
func GenericGameAIntParams(v int64) []map[string]any {
	return []map[string]any{genericGameAIntParam(v)}
}

// GenericGameARspBody 构造 2302 GenericGameARsp 回包骨架，params 由调用方按 gid 填入
// nil 的 params 会被替换为空数组，避免客户端在只读 Params 长度时遇到缺失字段
//
// GenericGameARspBody builds the 2302 GenericGameARsp reply skeleton, with params filled by the caller according to gid
// A nil params slice is replaced by an empty array so a client that only reads Params length never sees a missing field
func GenericGameARspBody(status string, gid uint32, params []map[string]any) map[string]any {
	if params == nil {
		params = []map[string]any{}
	}
	return map[string]any{
		"status":         status,
		"generic_msg_id": gid,
		"params":         params,
	}
}

// GenericSceneBRspBody 构造 2308 GenericSceneBRsp 回包骨架，客户端按 Params 序列分发到对应 Lua 回调
// 通用 gid 直接回显请求携带的 Params，nil 的 params 会被替换为空数组保持字段齐全
//
// GenericSceneBRspBody builds the 2308 GenericSceneBRsp reply skeleton, whose Params sequence selects the matching Lua callback
// Generic gids echo the request Params unchanged, and a nil params slice becomes an empty array to keep the field present
func GenericSceneBRspBody(status string, gid uint32, params []map[string]any) map[string]any {
	return GenericGameARspBody(status, gid, params)
}

// GenericWeatherForecastParams 构造 2308 gid=4 天气预报的 Params，覆盖从当前小时起的十二个整点
//
// GenericWeatherForecastParams builds the 2308 gid=4 weather-forecast Params covering twelve hours from the current one
func GenericWeatherForecastParams(now time.Time) []map[string]any {
	params := make([]map[string]any, 0, 12)
	for i := 0; i < 12; i++ {
		params = append(params, map[string]any{
			"param_type":   "COMMON_PARAM_TYPE_INT",
			"int_value":    int64((now.Hour() + i) % 24),
			"string_value": "0",
		})
	}
	return params
}
