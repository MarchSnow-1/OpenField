// 本文件实现任务、日常祈愿兑换、成就分组领奖、探索手册旗标、补给箱领取、角色成就与签到/战令奖励协议
// 全部进度与已领记录以 JSON 持久化到统一存储接口的 player_kv（namespace="progression"）
//
// This file implements quests, daily task exchange, achievement rewards, manual flags, supply box, character achievements, and sign-in/battle-pass reward handlers
// Progression states and claimed reward IDs are persisted as JSON in player_kv (namespace="progression") via store.Store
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

	"google.golang.org/protobuf/reflect/protoreflect"
	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/store"
)

const (
	progNamespace = "progression"
	progStoreKey  = "state_json"

	// dailyExchangeMax 是每日免费兑换的次数上限，与客户端每日兑换次数保持一致
	// dailyExchangeMax is the daily free exchange limit matching the client-side daily allowance
	dailyExchangeMax uint32 = 10

	// activitySignInMaxDay 是签到位掩码可表示的最大天数，bit0 保留不用
	// activitySignInMaxDay is the highest day representable by the sign-in mask, with bit0 reserved
	activitySignInMaxDay uint32 = 31

	// dailyBonusSlotCount 是兼职页签的三个奖励档位数量，对应 bonus1Left/bonus2Left/bonus3Left
	// dailyBonusSlotCount is the three part-time quest reward tiers mapped to bonus1Left/bonus2Left/bonus3Left
	dailyBonusSlotCount = 3

	// battlePassFallbackRewardItemID 是战令等级配置缺失时保留的兼容奖励编号
	// battlePassFallbackRewardItemID keeps the legacy reward item when the battle-pass level config is missing
	battlePassFallbackRewardItemID uint32 = 102

	// battlePassFallbackRewardNum 是战令等级配置缺失时保留的兼容奖励数量
	// battlePassFallbackRewardNum keeps the legacy reward count when the battle-pass level config is missing
	battlePassFallbackRewardNum uint32 = 100

	// battlePassFallbackQuestExp 是战令任务配置缺失时保留的兼容经验值
	// battlePassFallbackQuestExp keeps the legacy experience when the battle-pass quest config is missing
	battlePassFallbackQuestExp uint32 = 500
)

// dailyBonusConfigKeys 按档位顺序保存三倍率配置键，配置首项是倍率，次项是可用额度
// dailyBonusConfigKeys holds the three multiplier config keys in tier order where the second value is the allowance
var dailyBonusConfigKeys = [dailyBonusSlotCount]string{"DayFiveQuestBonus1", "DayFiveQuestBonus2", "DayFiveQuestBonus3"}

// 进度领奖失败时使用的协议状态值，均来自权威 StatusCode 枚举
// Protocol status values used by progression claim failures, all from the authoritative StatusCode enum
const (
	progStatusOK           = "StatusCode_OK"
	progStatusRepeated     = "StatusCode_REPEAT_GET_REWARD"
	progStatusNotFound     = "StatusCode_CFG_NOT_FOUND"
	progStatusBadReq       = "StatusCode_BAD_REQ"
	progStatusNotEnough    = "StatusCode_ITEM_NOT_ENOUGH"
	progStatusQuestUndone  = "StatusCode_Quest_Not_Finish"
	progStatusLvShort      = "StatusCode_Lv_Not_Enough"
	progStatusManualLocked = "StatusCode_MANUAL_NOT_UNLOCK"
	progStatusPosterLocked = "StatusCode_POSTER_ILLUSTRATION_NOT_ACTIVE"
	progStatusCharMissing  = "StatusCode_CharNotExist"
	progStatusActivityDone = "StatusCode_Activity_Close"
	progStatusBPLimit      = "StatusCode_BattlePass_LevelLimit"
	progStatusSysErr       = "StatusCode_SYS_ERR"
	progStatusDailyLimit   = "StatusCode_DAILY_WISH_TIMES_NOT_ENOUGH"
)

// ProgressionState 聚合玩家任务、日常、成就、手册、补给箱与活动领奖状态
//
// ProgressionState holds persisted quest, daily task, achievement, manual, supply box, and activity reward state
type ProgressionState struct {
	AcceptedQuests         map[uint32]string   `json:"accepted_quests"`
	QuestProgress          map[uint32]uint32   `json:"quest_progress"`
	QuestRewarded          map[uint32]bool     `json:"quest_rewarded"`
	DailyConverted         uint32              `json:"daily_converted"`
	DailyExchangeLeft      uint32              `json:"daily_exchange_left"`
	RewardedGroups         map[uint32]bool     `json:"rewarded_groups"`
	RewardedAchieves       map[uint32]bool     `json:"rewarded_achieves"`
	AchieveFinishTimes     map[uint32]int64    `json:"achieve_finish_times"`
	ManualFlags            map[uint32]uint32   `json:"manual_flags"`
	SupplyNextTime         int64               `json:"supply_next_time"`
	CharAchieveAwards      map[uint32][]uint32 `json:"char_achieve_awards"`
	CharAchievePaid        map[uint32]bool     `json:"char_achieve_paid"`
	PosterIllustClaim      map[uint32]bool     `json:"poster_illust_claim"`
	ActivitySignRewards    map[uint32]uint32   `json:"activity_sign_rewards"`
	ActivityQuestClaimed   map[string]bool     `json:"activity_quest_claimed"`
	ActivityLoginDayKey    map[uint32]string   `json:"activity_login_day_key"`
	ActivityLoginDays      map[uint32]uint32   `json:"activity_login_days"`
	BattlePassLevelClaimed map[string]bool     `json:"battle_pass_level_claimed"`
	BattlePassQuestClaimed map[string]bool     `json:"battle_pass_quest_claimed"`
	BattlePassLv           uint32              `json:"battle_pass_lv"`
	BattlePassExp          uint32              `json:"battle_pass_exp"`
	DailyExchangeDay       string              `json:"daily_exchange_day"`
	DailyBonusUsed         []uint32            `json:"daily_bonus_used"`
	WeeklyBonusUsed        []uint32            `json:"weekly_bonus_used"`
	DailyBonusDayKey       string              `json:"daily_bonus_day_key"`
	WeeklyBonusKey         string              `json:"weekly_bonus_key"`
}

func (e *Engine) loadProgression(pid uint32) ProgressionState {
	st := ProgressionState{
		AcceptedQuests:         make(map[uint32]string),
		QuestProgress:          make(map[uint32]uint32),
		QuestRewarded:          make(map[uint32]bool),
		DailyExchangeLeft:      10,
		RewardedGroups:         make(map[uint32]bool),
		RewardedAchieves:       make(map[uint32]bool),
		AchieveFinishTimes:     make(map[uint32]int64),
		ManualFlags:            make(map[uint32]uint32),
		CharAchieveAwards:      make(map[uint32][]uint32),
		CharAchievePaid:        make(map[uint32]bool),
		PosterIllustClaim:      make(map[uint32]bool),
		ActivitySignRewards:    make(map[uint32]uint32),
		ActivityQuestClaimed:   make(map[string]bool),
		ActivityLoginDayKey:    make(map[uint32]string),
		ActivityLoginDays:      make(map[uint32]uint32),
		BattlePassLevelClaimed: make(map[string]bool),
		BattlePassQuestClaimed: make(map[string]bool),
		BattlePassLv:           1,
		DailyExchangeDay:       time.Now().Format("2006-01-02"),
		DailyBonusUsed:         make([]uint32, dailyBonusSlotCount),
		WeeklyBonusUsed:        make([]uint32, dailyBonusSlotCount),
		DailyBonusDayKey:       time.Now().Format("2006-01-02"),
		WeeklyBonusKey:         progressionWeekKey(time.Now()),
	}
	if e.store != nil && pid != 0 {
		if raw, err := e.store.GetArchiveKV(context.Background(), pid, progNamespace, progStoreKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				if st.AcceptedQuests == nil {
					st.AcceptedQuests = make(map[uint32]string)
				}
				if st.QuestProgress == nil {
					st.QuestProgress = make(map[uint32]uint32)
				}
				if st.RewardedGroups == nil {
					st.RewardedGroups = make(map[uint32]bool)
				}
				if st.RewardedAchieves == nil {
					st.RewardedAchieves = make(map[uint32]bool)
				}
				if st.AchieveFinishTimes == nil {
					st.AchieveFinishTimes = make(map[uint32]int64)
				}
				if st.ManualFlags == nil {
					st.ManualFlags = make(map[uint32]uint32)
				}
				if st.CharAchieveAwards == nil {
					st.CharAchieveAwards = make(map[uint32][]uint32)
				}
				if st.CharAchievePaid == nil {
					st.CharAchievePaid = make(map[uint32]bool)
				}
				if st.PosterIllustClaim == nil {
					st.PosterIllustClaim = make(map[uint32]bool)
				}
				if st.QuestRewarded == nil {
					st.QuestRewarded = make(map[uint32]bool)
				}
				if st.ActivitySignRewards == nil {
					st.ActivitySignRewards = make(map[uint32]uint32)
				}
				if st.ActivityQuestClaimed == nil {
					st.ActivityQuestClaimed = make(map[string]bool)
				}
				if st.ActivityLoginDayKey == nil {
					st.ActivityLoginDayKey = make(map[uint32]string)
				}
				if st.ActivityLoginDays == nil {
					st.ActivityLoginDays = make(map[uint32]uint32)
				}
				if st.BattlePassLevelClaimed == nil {
					st.BattlePassLevelClaimed = make(map[string]bool)
				}
				if st.BattlePassQuestClaimed == nil {
					st.BattlePassQuestClaimed = make(map[string]bool)
				}
				if st.BattlePassLv == 0 {
					st.BattlePassLv = 1
				}
				if len(st.DailyBonusUsed) != dailyBonusSlotCount {
					st.DailyBonusUsed = make([]uint32, dailyBonusSlotCount)
				}
				if len(st.WeeklyBonusUsed) != dailyBonusSlotCount {
					st.WeeklyBonusUsed = make([]uint32, dailyBonusSlotCount)
				}
			}
		}
	}
	if len(st.DailyBonusUsed) != dailyBonusSlotCount {
		st.DailyBonusUsed = make([]uint32, dailyBonusSlotCount)
	}
	if len(st.WeeklyBonusUsed) != dailyBonusSlotCount {
		st.WeeklyBonusUsed = make([]uint32, dailyBonusSlotCount)
	}
	if st.DailyExchangeDay == "" {
		st.DailyExchangeDay = time.Now().Format("2006-01-02")
	}
	// 跨日时重置每日兑换次数，使用服务端日期避免客户端篡改日期绕过限制
	// Reset the daily exchange allowance across calendar days using the server date so client-supplied dates cannot bypass the limit
	if st.DailyExchangeDay != time.Now().Format("2006-01-02") {
		st.DailyExchangeDay = time.Now().Format("2006-01-02")
		st.DailyExchangeLeft = dailyExchangeMax
		st.DailyConverted = 0
	}
	dayKey := time.Now().Format("2006-01-02")
	if st.DailyBonusDayKey != dayKey {
		st.DailyBonusDayKey = dayKey
		for i := range st.DailyBonusUsed {
			st.DailyBonusUsed[i] = 0
		}
	}
	weekKey := progressionWeekKey(time.Now())
	if st.WeeklyBonusKey != weekKey {
		st.WeeklyBonusKey = weekKey
		for i := range st.WeeklyBonusUsed {
			st.WeeklyBonusUsed[i] = 0
		}
	}
	return st
}

// progressionWeekKey 生成服务端所在的自然周键，用于周档位额度重置
// 周键由 ISO 周历生成，客户端无法用本地日期改写重置时机
//
// progressionWeekKey builds a natural week key from the server clock for weekly tier resets
// The ISO week key prevents the client from changing reset timing with a local date
func progressionWeekKey(now time.Time) string {
	year, week := now.ISOWeek()
	return strconv.Itoa(year) + "-W" + fmt.Sprintf("%02d", week)
}

func (e *Engine) saveProgression(pid uint32, st ProgressionState) error {
	if e.store == nil || pid == 0 {
		return nil
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return e.store.SetArchiveKV(context.Background(), pid, progNamespace, progStoreKey, string(raw))
}

// claimProgressionDone 在玩家锁内完成一次领奖，先发货成功后写账本并持久化
// 账本写入失败时返回错误由调用方回 SYS_ERR，避免写盘失败引发重复发放
//
// claimProgressionDone finalizes one claim under the player lock by granting rewards before recording and persisting the ledger
// A persistence failure is returned to the caller as SYS_ERR so a failed write cannot silently allow repeated grants
func (e *Engine) claimProgressionDone(pid uint32, st *ProgressionState, mark func(), grant func() error) error {
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	return e.claimProgressionGrantLocked(pid, st, mark, grant)
}

// claimProgressionGrantLocked 在已持有玩家锁的前提下发货、写账本并落盘
// 调用方负责加锁与解锁，函数只保证发货成功才记账且写盘失败时返回错误
//
// claimProgressionGrantLocked grants rewards, records the ledger, and persists it while the caller holds the player lock
// The caller owns lock/unlock, and this function only guarantees that the ledger is written after a successful grant and that write failures are returned
func (e *Engine) claimProgressionGrantLocked(pid uint32, st *ProgressionState, mark func(), grant func() error) error {
	if err := grant(); err != nil {
		return err
	}
	mark()
	return e.saveProgression(pid, *st)
}

// questClaimEligible 校验任务 ID 在静态表中存在且处于完成态与条件达标
// 未提供静态表时拒绝任务领奖，避免无表环境下任意 questId 直接发奖
//
// questClaimEligible checks that a quest exists in the static table and is in a completed state with conditions met
// Claims are rejected when no static table is loaded so arbitrary questIds cannot grant rewards without data
func (e *Engine) questClaimEligible(qid uint32, st *ProgressionState) bool {
	if e.tables == nil || qid == 0 {
		return false
	}
	if _, ok := e.tables.Quests[qid]; !ok {
		return false
	}
	status := st.AcceptedQuests[qid]
	if status != "QuestStatus_Completed" && status != "QuestStatus_Finish" {
		return false
	}
	for _, cid := range e.tables.QuestConditions[qid] {
		need := uint32(1)
		if ac, ok := e.tables.Achieves[cid]; ok && ac.CountParam > 0 {
			need = ac.CountParam
		}
		if st.QuestProgress[cid] < need {
			return false
		}
	}
	return true
}

// flagIDKnown 判断手册旗标 ID 是否存在于静态 Flag 表
//
// flagIDKnown reports whether a manual flag ID exists in the static Flag table
func (e *Engine) flagIDKnown(fid uint32) bool {
	if e.tables == nil || fid == 0 {
		return false
	}
	for _, id := range e.tables.FlagIDs {
		if id == fid {
			return true
		}
	}
	return false
}

// posterIDKnown 判断海报图鉴 ID 是否存在于静态 Poster 表
//
// posterIDKnown reports whether a poster illustration ID exists in the static Poster table
func (e *Engine) posterIDKnown(id uint32) bool {
	if e.tables == nil || id == 0 {
		return false
	}
	_, ok := e.tables.Posters[id]
	return ok
}

// achievementIDKnown 判断成就 ID 是否存在于静态 Achieve 表
//
// achievementIDKnown reports whether an achievement ID exists in the static Achieve table
func (e *Engine) achievementIDKnown(aid uint32) bool {
	if e.tables == nil || aid == 0 {
		return false
	}
	_, ok := e.tables.Achieves[aid]
	return ok
}

// characterKnown 判断角色 ID 是否存在于静态 Character 表
//
// characterKnown reports whether a character ID exists in the static Character table
func (e *Engine) characterKnown(cid uint32) bool {
	if e.tables == nil || cid == 0 {
		return false
	}
	_, ok := e.tables.Characters[cid]
	return ok
}

// battlePassClaimLevel 校验战令 ID、真实战令等级与客户端请求等级
// 战令定义缺失、等级未在配置中出现或真实等级不足时返回 ok=false
//
// battlePassClaimLevel validates the battle pass ID, the persisted real level, and the requested level
// It returns ok=false when the definition is missing, the level is absent from config, or the real level is insufficient
func (e *Engine) battlePassClaimLevel(bpID, level uint32, st *ProgressionState) (*gamedata.BattlePassDef, bool) {
	if e.tables == nil || bpID == 0 || level == 0 {
		return nil, false
	}
	def, ok := e.tables.BattlePasses[bpID]
	if !ok {
		return nil, false
	}
	validLevel := false
	for _, lv := range def.Levels {
		if lv.Level == level {
			validLevel = true
			break
		}
	}
	if !validLevel {
		return nil, false
	}
	if st.BattlePassLv < level {
		return nil, false
	}
	return def, true
}

// battlePassTierReward 按战令等级配置返回对应档位的真实奖励，缺少该档位时返回 false
// 配置中 BattlePassReward 的第一项是免费档位，第二项是付费档位，与客户端战令双轨领奖保持一致
//
// battlePassTierReward returns the configured reward for a battle-pass level tier, or false when that tier is absent
// The first BattlePassReward entry is the free tier and the second is the paid tier, matching the client's dual-track claims
func battlePassTierReward(def *gamedata.BattlePassDef, level uint32, isFree bool) (gamedata.ItemAmount, bool) {
	if def == nil || level == 0 {
		return gamedata.ItemAmount{}, false
	}
	for _, lv := range def.Levels {
		if lv.Level != level {
			continue
		}
		index := 1
		if isFree {
			index = 0
		}
		if index >= len(lv.Rewards) {
			return gamedata.ItemAmount{}, false
		}
		reward := lv.Rewards[index]
		if reward.ItemID == 0 || reward.Count == 0 {
			return gamedata.ItemAmount{}, false
		}
		return reward, true
	}
	return gamedata.ItemAmount{}, false
}

// battlePassQuestExp 按战令关联的任务集与成就编号从 BattlePassQueset 配置读取真实经验值
// 依次检查日、周、季任务集，任一命中即返回经验值，配置缺失或未命中时返回 false
//
// battlePassQuestExp reads the configured experience from BattlePassQueset by quest-set IDs and the achievement ID
// It checks day, week, and season quest sets in order and returns false when the config or a matching entry is absent
func battlePassQuestExp(tables *gamedata.Tables, def *gamedata.BattlePassDef, achieveID uint32) (uint32, bool) {
	if tables == nil || def == nil || achieveID == 0 {
		return 0, false
	}
	rows, err := tables.LoadSheet("BattlePass", "BattlePassQueset")
	if err != nil {
		return 0, false
	}
	for _, questSetID := range []uint32{def.DayQuestID, def.WeekQuestID, def.SeasonQuestID} {
		if questSetID == 0 {
			continue
		}
		row := rows[int32(questSetID)]
		if row == nil {
			continue
		}
		msg := row.ProtoReflect()
		itemsField := msg.Descriptor().Fields().ByName("BattlePassQuesetItem")
		if itemsField == nil || !itemsField.IsList() || itemsField.Kind() != protoreflect.MessageKind {
			continue
		}
		items := msg.Get(itemsField).List()
		for i := 0; i < items.Len(); i++ {
			item := items.Get(i).Message()
			desc := item.Descriptor()
			achieveField := desc.Fields().ByName("AchieveID")
			expField := desc.Fields().ByName("Exp")
			if achieveField == nil || expField == nil {
				continue
			}
			if achieveField.Kind() != protoreflect.Int32Kind || expField.Kind() != protoreflect.Int32Kind {
				continue
			}
			if uint32(item.Get(achieveField).Int()) != achieveID {
				continue
			}
			if exp := uint32(item.Get(expField).Int()); exp > 0 {
				return exp, true
			}
		}
	}
	return 0, false
}

// claimProgressionKey 生成进度领奖账本键，把多个数值字段拼为可持久化的字符串
//
// claimProgressionKey builds a persisted ledger key from several numeric fields
func claimProgressionKey(fields ...uint32) string {
	parts := make([]string, 0, len(fields))
	for _, v := range fields {
		parts = append(parts, strconv.FormatUint(uint64(v), 10))
	}
	return strings.Join(parts, ":")
}

func (e *Engine) buildQuestProto(qid uint32, status string, progress map[uint32]uint32) map[string]any {
	if status == "QuestStatus_IN_PROGRESS" {
		status = "QuestStatus_InProgress"
	} else if status == "QuestStatus_CLAIMED" {
		status = "QuestStatus_Finish"
	}
	var conds []map[string]any
	if e.tables != nil {
		for _, cid := range e.tables.QuestConditions[qid] {
			need := uint32(1)
			if ac, ok := e.tables.Achieves[cid]; ok && ac.CountParam > 0 {
				need = ac.CountParam
			}
			cur := progress[cid]
			cstatus := status
			if status == "QuestStatus_InProgress" && cur >= need {
				cstatus = "QuestStatus_Completed"
			} else if status == "QuestStatus_Finish" && cur < need {
				cur = need
			}
			conds = append(conds, map[string]any{
				"conditionId": cid,
				"status":      cstatus,
				"progress":    cur,
			})
		}
	}
	m := map[string]any{
		"questId":    qid,
		"status":     status,
		"bonusTimes": uint32(1),
	}
	if status == "QuestStatus_Finish" {
		m["completeCount"] = uint32(1)
	}
	if len(conds) > 0 {
		m["conditions"] = conds
	}
	return m
}

// dailyQuestBonusQuotas 读取三档兼职奖励额度，配置首项是展示倍率，次项是可下发剩余次数
// 缺项或非法值只记录日志并保留零值，调用方因此不会用臆造额度填充面板
//
// dailyQuestBonusQuotas reads the three part-time quest allowances where the first config value is the display multiplier and the second is the remaining count
// Missing or invalid values only emit a log and keep zero so callers never invent an allowance
func (e *Engine) dailyQuestBonusQuotas() [dailyBonusSlotCount]uint32 {
	var quotas [dailyBonusSlotCount]uint32
	if e.tables == nil {
		return quotas
	}
	for i, key := range dailyBonusConfigKeys {
		raw := e.tables.GlobalConfig[key]
		parts := strings.Split(raw, ",")
		if len(parts) < 2 {
			log.Printf("[game] warn: skip daily bonus %s because config is incomplete", key)
			continue
		}
		value, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 32)
		if err != nil {
			log.Printf("[game] warn: skip daily bonus %s because config %q is invalid", key, raw)
			continue
		}
		quotas[i] = uint32(value)
	}
	return quotas
}

// dailyQuestBonusPayload 把额度和已用次数换算成客户端读取的三个剩余档位
// 已用次数超过额度时结果保持零，不产生下溢造成的巨大剩余数
//
// dailyQuestBonusPayload converts allowances and used counts into the three remaining tiers read by the client
// Used counts above the allowance clamp to zero so an unsigned underflow cannot show a huge remaining count
func dailyQuestBonusPayload(used []uint32, quotas [dailyBonusSlotCount]uint32) map[string]any {
	left := make([]uint32, dailyBonusSlotCount)
	for i := range left {
		var usedCount uint32
		if i < len(used) {
			usedCount = used[i]
		}
		if quotas[i] > usedCount {
			left[i] = quotas[i] - usedCount
		}
	}
	return map[string]any{
		"bonus1Left": left[0],
		"bonus2Left": left[1],
		"bonus3Left": left[2],
	}
}

// consumeDailyQuestBonus 在每日任务领奖成功后按倍率从高到低占用一个可用档位
// 日额度与周额度分别记账，客户端展示的本周剩余因此来自真实领奖次数
//
// consumeDailyQuestBonus consumes one available tier from highest to lowest after a daily quest reward claim
// Daily and weekly allowances are recorded separately so the client weekly remaining count comes from real claims
func (e *Engine) consumeDailyQuestBonus(st *ProgressionState) {
	quotas := e.dailyQuestBonusQuotas()
	for i := range quotas {
		if st.DailyBonusUsed[i] < quotas[i] {
			st.DailyBonusUsed[i]++
			break
		}
	}
	for i := range quotas {
		if st.WeeklyBonusUsed[i] < quotas[i] {
			st.WeeklyBonusUsed[i]++
			break
		}
	}
}

// eventQuestPanelLimit 是随机事件面板同时下发的任务条数上限
// 配置表里 45 条事件任务分属五个活动档期，客户端按条目逐行渲染，条数由服务端决定
// 官服同一时刻只让四个档期任务处于激活状态，这里按最小编号取四条与该口径对齐
//
// eventQuestPanelLimit caps how many random event quests ship together with the panel
// The sheet holds 45 event quests across five activity periods, the client renders one row per entry, and the server decides the count
// The official server keeps only four period quests active at a time, so the lowest four ids match that behaviour
const eventQuestPanelLimit = 4

// dailyTaskQuestIDs 返回脚本事件任务在静态表中的真实 ID，按 ID 升序保证下发稳定
// 只取 NewType=7 的配置，避免把主线或新手任务混入随机事件列表
//
// dailyTaskQuestIDs returns real scripted event quest IDs from the static table in ascending order
// Only NewType=7 rows are selected so main story and tutorial quests cannot enter the random event list
func (e *Engine) dailyTaskQuestIDs() []uint32 {
	ids := make([]uint32, 0)
	if e.tables == nil {
		return ids
	}
	for qid, meta := range e.tables.Quests {
		if meta.NewType == 7 {
			ids = append(ids, qid)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	// 事件任务共 45 条分属五个活动档期，客户端按列表条目逐行渲染，全部下发会把整张事件表铺成数十条并列任务
	// 这里按编号取前 eventQuestPanelLimit 条，让面板保持在单屏可读范围内
	//
	// The 45 event quests belong to five activity periods and the client renders one row per entry, so sending them all lists dozens of parallel tasks
	// Only the lowest eventQuestPanelLimit ids ship so the panel stays within a readable single screen
	if len(ids) > eventQuestPanelLimit {
		ids = ids[:eventQuestPanelLimit]
	}
	return ids
}

// dailyTaskEntries 按槽位到任务 ID 的映射构造 PlayerDailyTask.tasks
// 客户端 1006 构造函数与 2601 通知都读取 map 的 value 作为任务编号，键只表示槽位
// 这份 value 集合就是祈愿树面板的显示名单，任务还须同时出现在 quest_detail.quests 里才会渲染
//
// dailyTaskEntries builds PlayerDailyTask.tasks as a slot to quest ID map
// Both the 1006 constructor and the 2601 notice read map values as quest ids while keys only mean slot numbers
// These values are the blessing tree panel roster, and a quest also has to appear in quest_detail.quests to render
func (e *Engine) dailyTaskEntries() map[string]uint32 {
	entries := make(map[string]uint32)
	for i, qid := range e.dailyTaskQuestIDs() {
		entries[strconv.FormatUint(uint64(i+1), 10)] = qid
	}
	return entries
}

// buildPlayerDailyTaskProto 构造 1006 PlayerMainDataRsp.daily_task 的持久化快照
// 兑换次数取玩家账本，槽位任务 ID 取真实静态表
//
// buildPlayerDailyTaskProto builds the persisted snapshot for 1006 PlayerMainDataRsp.daily_task
// Exchange counts come from the player ledger and slot quest IDs come from the real static table
func (e *Engine) buildPlayerDailyTaskProto(pid uint32) map[string]any {
	st := e.loadProgression(pid)
	return map[string]any{
		"tasks":               e.dailyTaskEntries(),
		"today_converted":     st.DailyConverted,
		"exchange_times_left": st.DailyExchangeLeft,
	}
}

// buildDailyTaskUpdateNotice 构造 2601 DailyTaskUpdateNotice 的全量字段
// progress 取已领奖的每日任务条数，所有数值均来自服务端账本或静态表
//
// buildDailyTaskUpdateNotice builds every field of the 2601 DailyTaskUpdateNotice
// Progress counts claimed daily quests, and every number comes from the server ledger or static table
func (e *Engine) buildDailyTaskUpdateNotice(pid uint32) map[string]any {
	st := e.loadProgression(pid)
	var progress uint32
	if e.tables != nil {
		for qid, done := range st.QuestRewarded {
			if !done {
				continue
			}
			if meta, ok := e.tables.Quests[qid]; ok && (meta.NewType == 4 || meta.NewType == 7) {
				progress++
			}
		}
	}
	return map[string]any{
		"status":              progStatusOK,
		"tasks":               e.dailyTaskEntries(),
		"today_converted":     st.DailyConverted,
		"exchange_times_left": st.DailyExchangeLeft,
		"progress":            progress,
	}
}

// dailyTaskExchangeCosts 计算从 converted 次起连续 count 次兑换的每次碎片花费
// 第 i 次的档位 ID 取 min(converted+i+1, maxID)，表缺失、行缺失或 CostItemNum 非法时该次按 20 计
// 返回切片长度与 count 一致，使调用方既能判断余额是否足够也能按档位累计扣费
//
// dailyTaskExchangeCosts returns the per-exchange fragment cost for count exchanges starting at converted
// Exchange i reads tier min(converted+i+1, maxID), and a missing table, row, or invalid CostItemNum counts 20 for that exchange
// The returned slice always has length count so callers can check affordability and accumulate the tiered total
func (e *Engine) dailyTaskExchangeCosts(converted, count uint32) []int64 {
	costs := make([]int64, count)
	const fallback = int64(20)
	if count == 0 {
		return costs
	}
	if e.tables == nil {
		for i := range costs {
			costs[i] = fallback
		}
		return costs
	}
	rows, err := e.tables.LoadSheet("DailyTask", "DailyTaskReward")
	if err != nil || len(rows) == 0 {
		for i := range costs {
			costs[i] = fallback
		}
		return costs
	}
	maxID := int32(0)
	for id := range rows {
		if id > maxID {
			maxID = id
		}
	}
	if maxID <= 0 {
		for i := range costs {
			costs[i] = fallback
		}
		return costs
	}
	for i := range costs {
		costs[i] = fallback
		tierID := int64(converted) + int64(i) + 1
		if tierID > int64(maxID) {
			tierID = int64(maxID)
		}
		row := rows[int32(tierID)]
		if row == nil {
			continue
		}
		fd := row.Descriptor().Fields().ByName(protoreflect.Name("CostItemNum"))
		if fd == nil || (fd.Kind() != protoreflect.Int32Kind && fd.Kind() != protoreflect.Uint32Kind) {
			continue
		}
		if cost := int64(row.Get(fd).Int()); cost > 0 {
			costs[i] = cost
		}
	}
	return costs
}

func (e *Engine) buildQuestDetailProto(pid uint32) map[string]any {
	st := e.loadProgression(pid)
	merged := make(map[uint32]string, len(st.AcceptedQuests)+256)
	for qid, status := range st.AcceptedQuests {
		merged[qid] = status
	}
	var chapters []map[string]any
	if e.tables != nil {
		// 将全部主线任务（NewType=1）与新手引导任务（>=900000）默认标记为已完成
		//
		// Mark all main story quests (NewType=1) and tutorial quests (>=900000) as finished by default
		// 外传任务（STORY，NewType=9）同样默认标记完成
		//
		// Outer-story (STORY, NewType=9) quests are also marked finished by default
		for qid, meta := range e.tables.Quests {
			if meta.NewType == 1 || meta.NewType == 9 || qid >= 900000 {
				merged[qid] = "QuestStatus_Finish"
			}
		}
		// 事件（7）任务只补齐 dailyTaskQuestIDs 选出的前 eventQuestPanelLimit 条，未接取时标记为进行中
		// 进行中会让客户端渲染成带奖励图标的正式任务行，因此条数必须由服务端压住
		//
		// Event (7) quests only fill the first eventQuestPanelLimit ids picked by dailyTaskQuestIDs and stay in progress until accepted
		// The in-progress state makes the client render full task rows with reward icons, so the server keeps the count bounded
		for _, qid := range e.dailyTaskQuestIDs() {
			if _, exists := merged[qid]; !exists {
				merged[qid] = "QuestStatus_InProgress"
			}
		}
		// 兼职（4）任务仍按整表补齐初始条目，未接取时标记为进行中
		//
		// Part-time (4) quests still fill initial entries from the whole sheet and stay in progress until accepted
		for qid, meta := range e.tables.Quests {
			if meta.NewType != 4 {
				continue
			}
			if _, exists := merged[qid]; !exists {
				merged[qid] = "QuestStatus_InProgress"
			}
		}
		// 事件页签 SIDE QUEST（NewType=2）任务只补齐前 eventQuestPanelLimit 条，未接取时标记为进行中
		// 进行中会让客户端渲染成带奖励图标的正式任务行，因此条数必须由服务端压住
		//
		// Event-tab SIDE QUEST (NewType=2) quests only fill the first eventQuestPanelLimit ids and stay in progress until accepted
		// The in-progress state makes the client render full task rows with reward icons, so the server keeps the count bounded
		sideQuestIDs := make([]uint32, 0)
		for qid, meta := range e.tables.Quests {
			if meta.NewType == 2 {
				sideQuestIDs = append(sideQuestIDs, qid)
			}
		}
		sort.Slice(sideQuestIDs, func(i, j int) bool { return sideQuestIDs[i] < sideQuestIDs[j] })
		if len(sideQuestIDs) > eventQuestPanelLimit {
			sideQuestIDs = sideQuestIDs[:eventQuestPanelLimit]
		}
		for _, qid := range sideQuestIDs {
			if _, exists := merged[qid]; !exists {
				merged[qid] = "QuestStatus_InProgress"
			}
		}
		chapters = make([]map[string]any, 0, len(e.tables.StoryChapters))
		for _, ch := range e.tables.StoryChapters {
			chapters = append(chapters, map[string]any{
				"chapterId":        ch.ChapterID,
				"rewardedStoryIds": ch.StoryIDs,
			})
		}
	}
	ids := make([]uint32, 0, len(merged))
	for qid := range merged {
		ids = append(ids, qid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	quests := make([]map[string]any, 0, len(ids))
	for _, qid := range ids {
		quests = append(quests, e.buildQuestProto(qid, merged[qid], st.QuestProgress))
	}
	quotas := e.dailyQuestBonusQuotas()
	out := map[string]any{
		"quests":                  quests,
		"dailyQuestBonusDayLeft":  dailyQuestBonusPayload(st.DailyBonusUsed, quotas),
		"dailyQuestBonusWeekLeft": dailyQuestBonusPayload(st.WeeklyBonusUsed, quotas),
		"randomQuestBonusLeft":    map[string]any{},
	}
	if len(chapters) > 0 {
		out["chapters"] = chapters
	}
	return out
}

func (e *Engine) handleAcceptQuest(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	qid := readUint32Field(req, "questId")
	qtype, _ := req["questType"].(string)

	// 主线任务请求传入 Story ID，需通过 Story.bytes 映射为实际 QuestID
	//
	// Main quest requests pass a Story ID, which maps to the actual QuestID via Story.bytes
	if qtype == "EQuestType_MainQuest" && e.tables != nil {
		if mapped, ok := e.tables.StoryQuestIDs[qid]; ok && mapped != 0 {
			qid = mapped
		}
	}

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	st.AcceptedQuests[qid] = "QuestStatus_InProgress"
	_ = e.saveProgression(pid, st)
	e.unlockPlayer(pid)

	questObj := e.buildQuestProto(qid, "QuestStatus_InProgress", st.QuestProgress)
	_ = sess.SendJSON(1724, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"quest":  questObj,
	})
	_ = sess.SendJSON(1718, 0, map[string]any{
		"status": "StatusCode_OK",
		"quests": []map[string]any{questObj},
	})
}

func (e *Engine) handleClaimQuestReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	qid := readUint32Field(req, "questId")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1726, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if st.QuestRewarded[qid] {
		deny(progStatusRepeated)
		return
	}
	if !e.questClaimEligible(qid, &st) {
		deny(progStatusQuestUndone)
		return
	}
	// Quest.Reward 保存的是奖励池 ID，必须展开池内全部条目，不能按数值范围当成道具 ID
	// Quest.Reward stores a reward pool id, so the whole pool must be expanded instead of treating the number as an item id
	if e.tables == nil {
		deny(progStatusNotFound)
		return
	}
	questDef, ok := e.tables.Quests[qid]
	if !ok || questDef.RewardID == 0 {
		log.Printf("[game] warn: reject quest %d because Quest.Reward is absent", qid)
		deny(progStatusNotFound)
		return
	}
	poolRewards := e.tables.PoolRewards(questDef.RewardID)
	if len(poolRewards) == 0 {
		log.Printf("[game] warn: reject quest %d because reward pool %d has no configured items", qid, questDef.RewardID)
		deny(progStatusNotFound)
		return
	}
	rewardItems := make([]map[string]any, 0, len(poolRewards))
	grant := func() error {
		for _, reward := range poolRewards {
			if reward.ItemID == 0 || reward.Count == 0 {
				continue
			}
			if _, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count)); err != nil {
				return err
			}
			rewardItems = append(rewardItems, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
		}
		return nil
	}
	mark := func() {
		st.QuestRewarded[qid] = true
		st.AcceptedQuests[qid] = "QuestStatus_Finish"
		if questDef.NewType == 4 {
			e.consumeDailyQuestBonus(&st)
		}
	}
	if err := e.claimProgressionGrantLocked(pid, &st, mark, grant); err != nil {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1726, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1726, pkt.Head.PacketID, map[string]any{
		"status": progStatusOK,
		"quest":  e.buildQuestProto(qid, "QuestStatus_Finish", st.QuestProgress),
		"items":  rewardItems,
	})
}

// handleNpcTalk 处理 1803 NpcTalkReq，推进匹配当前对话/交互节点 ID 的进行中任务条件，并在整条任务完成时自动接取同 QuestGroup 的下一环
//
// handleNpcTalk handles 1803 NpcTalkReq, advancing matching active quest conditions and automatically chaining to the next quest in the same QuestGroup on completion
func (e *Engine) handleNpcTalk(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	talkID := readUint32Field(req, "id")

	var updatedQuests []map[string]any
	var updatedAchieves []map[string]any

	if talkID != 0 && e.tables != nil {
		e.invMu.Lock()
		st := e.loadProgression(pid)
		changed := false

		// 收集所有进行中任务，按 ID 升序稳定处理
		//
		// Collect all active quests in deterministic ascending ID order
		var activeIDs []uint32
		for qid, status := range st.AcceptedQuests {
			if status == "QuestStatus_InProgress" || status == "QuestStatus_IN_PROGRESS" {
				activeIDs = append(activeIDs, qid)
			}
		}
		sort.Slice(activeIDs, func(i, j int) bool { return activeIDs[i] < activeIDs[j] })

		for _, qid := range activeIDs {
			conds := e.tables.QuestConditions[qid]
			if len(conds) == 0 {
				continue
			}
			hit := false
			for _, cid := range conds {
				matched := cid == talkID
				need := uint32(1)
				if ac, ok := e.tables.Achieves[cid]; ok {
					if ac.CountParam > 0 {
						need = ac.CountParam
					}
					if !matched {
						for _, p := range ac.Params {
							if p == talkID {
								matched = true
								break
							}
						}
					}
				}
				if matched && st.QuestProgress[cid] < need {
					cond := e.tables.Achieves[cid]
					cond.ID = cid
					e.setAchievementProgress(&st, cond, need)
					hit = true
					changed = true
					updatedAchieves = append(updatedAchieves, map[string]any{
						"achieveId": cid,
						"count":     need,
					})
				}
			}
			if !hit {
				continue
			}
			allDone := true
			for _, cid := range conds {
				need := uint32(1)
				if ac, ok := e.tables.Achieves[cid]; ok && ac.CountParam > 0 {
					need = ac.CountParam
				}
				if st.QuestProgress[cid] < need {
					allDone = false
					break
				}
			}
			if allDone {
				meta := e.tables.Quests[qid]
				newStatus := "QuestStatus_Completed"
				if meta.IsImmedReward {
					newStatus = "QuestStatus_Finish"
				}
				st.AcceptedQuests[qid] = newStatus
				updatedQuests = append(updatedQuests, e.buildQuestProto(qid, newStatus, st.QuestProgress))
				if meta.NextQuestID != 0 {
					if _, exists := st.AcceptedQuests[meta.NextQuestID]; !exists {
						st.AcceptedQuests[meta.NextQuestID] = "QuestStatus_InProgress"
						updatedQuests = append(updatedQuests, e.buildQuestProto(meta.NextQuestID, "QuestStatus_InProgress", st.QuestProgress))
					}
				}
			} else {
				updatedQuests = append(updatedQuests, e.buildQuestProto(qid, "QuestStatus_InProgress", st.QuestProgress))
			}
		}

		if changed {
			e.saveProgression(pid, st)
		}
		e.invMu.Unlock()
	}

	_ = sess.SendJSON(1804, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
	})
	if len(updatedAchieves) > 0 {
		_ = sess.SendJSON(1720, 0, map[string]any{
			"status":   "StatusCode_OK",
			"achieves": updatedAchieves,
		})
	}
	if len(updatedQuests) > 0 {
		_ = sess.SendJSON(1718, 0, map[string]any{
			"status": "StatusCode_OK",
			"quests": updatedQuests,
		})
	}
}

func (e *Engine) handleDailyTaskExchange(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	exchangeAll := readBoolField(req, "exchange_all")

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	st := e.loadProgression(pid)
	if st.DailyExchangeLeft == 0 {
		_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{
			"status":              progStatusDailyLimit,
			"today_converted":     st.DailyConverted,
			"exchange_times_left": uint32(0),
		})
		return
	}
	// 每次兑换按当日已兑换次数取独立档位，exchange_all 连兑时逐次累加真实花费
	// Each exchange reads its own tier from the converted count, and exchange_all sums the real cost step by step
	costs := e.dailyTaskExchangeCosts(st.DailyConverted, st.DailyExchangeLeft)
	// 读取 exchange_all 标志，决定本次是一次兑换还是按余额与剩余次数一次性兑完
	// Read the exchange_all flag to decide whether this request exchanges once or exhausts the available allowance in one shot
	var n uint32
	var totalCost int64
	if exchangeAll {
		inv := e.loadInventory(pid)
		fragments := inv[124]
		for i, cost := range costs {
			if int64(fragments) < totalCost+cost {
				break
			}
			totalCost += cost
			n = uint32(i + 1)
		}
		if n == 0 {
			_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{
				"status":              progStatusNotEnough,
				"today_converted":     st.DailyConverted,
				"exchange_times_left": st.DailyExchangeLeft,
			})
			return
		}
	} else {
		n = 1
		inv := e.loadInventory(pid)
		if int64(inv[124]) < costs[0] {
			_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{
				"status":              progStatusNotEnough,
				"today_converted":     st.DailyConverted,
				"exchange_times_left": st.DailyExchangeLeft,
			})
			return
		}
		totalCost = costs[0]
	}
	// 先真实扣费再发货，扣费失败时不递增次数也不发放物品
	// Deduct the fee before granting, and leave counts and grants untouched when deduction fails
	if ok, err := e.ConsumeItem(pid, 124, totalCost); !ok || err != nil {
		if err != nil {
			_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		} else {
			_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{
				"status":              progStatusNotEnough,
				"today_converted":     st.DailyConverted,
				"exchange_times_left": st.DailyExchangeLeft,
			})
		}
		return
	}
	// 先持久化兑换次数与累计值，写盘失败时拒绝发奖并回滚碎片，避免写盘失败导致无限重复领取
	// Persist exchange counts before granting so a write failure rejects the grant and refunds fragments instead of allowing infinite repeats
	oldLeft := st.DailyExchangeLeft
	oldConv := st.DailyConverted
	st.DailyExchangeLeft -= n
	st.DailyConverted += n
	if err := e.saveProgression(pid, st); err != nil {
		_, _, _ = e.GrantItem(pid, 124, totalCost)
		_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		return
	}
	// 发放祈愿石，失败时回滚计数与碎片，使玩家可重试而不会丢失奖励
	// Grant wish stones and roll back counts and fragments on failure so the player can retry without losing rewards
	if _, _, err := e.GrantItem(pid, 125, int64(n)); err != nil {
		st.DailyExchangeLeft = oldLeft
		st.DailyConverted = oldConv
		if saveErr := e.saveProgression(pid, st); saveErr != nil {
			log.Printf("[game] daily exchange rollback save failed: pid=%d err=%v", pid, saveErr)
		}
		_, _, _ = e.GrantItem(pid, 124, totalCost)
		_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		return
	}
	conv, left := st.DailyConverted, st.DailyExchangeLeft
	_ = sess.SendJSON(2603, pkt.Head.PacketID, map[string]any{
		"status":              progStatusOK,
		"rewards":             []map[string]any{e.buildSinglePackItem(125, int64(n))},
		"today_converted":     conv,
		"exchange_times_left": left,
	})
	// 兑换成功后补发一包 2601，让客户端的每日任务模型与 2603 的兑换次数同步刷新
	// Push 2601 after a successful exchange so the client daily-task model refreshes together with the 2603 counters
	_ = sess.SendJSON(2601, 0, e.buildDailyTaskUpdateNotice(pid))
}

func (e *Engine) handleGetAchieveGroupList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadProgression(pid)
	ids := make([]uint32, 0, len(st.RewardedGroups))
	for id := range st.RewardedGroups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	_ = sess.SendJSON(1758, pkt.Head.PacketID, map[string]any{
		"status":             "StatusCode_OK",
		"rewardedGroupIdLst": ids,
	})
}

func (e *Engine) handleGetAchieveOneGroup(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gid := readUint32Field(req, "groupId")
	st := e.loadProgression(pid)
	achieveIDs := make([]uint32, 0)
	if e.tables != nil {
		for id := range e.tables.Achieves {
			if id/10000 == gid/10000 {
				achieveIDs = append(achieveIDs, id)
			}
		}
	}
	sort.Slice(achieveIDs, func(i, j int) bool { return achieveIDs[i] < achieveIDs[j] })
	achieveLst := make([]map[string]any, 0, len(achieveIDs))
	for _, id := range achieveIDs {
		achieveLst = append(achieveLst, map[string]any{
			"achieveId": id,
			"count":     uint64(st.QuestProgress[id]),
		})
	}
	rewardedIDs := make([]uint32, 0)
	for id := range st.RewardedAchieves {
		if id/10000 == gid/10000 {
			rewardedIDs = append(rewardedIDs, id)
		}
	}
	sort.Slice(rewardedIDs, func(i, j int) bool { return rewardedIDs[i] < rewardedIDs[j] })
	// 按分组内已达标条目生成完成时间列表，老存档缺记录时用当前秒兜底，避免客户端显示 0001/01/01
	// Build completion times for entries that reached their target in this group, falling back to the current second for old saves so the client cannot show 0001/01/01
	finishAchieveLst := make([]map[string]any, 0, len(achieveIDs))
	nowSec := time.Now().Unix()
	for _, id := range achieveIDs {
		need := uint32(1)
		if cond, ok := e.tables.Achieves[id]; ok && cond.CountParam > 0 {
			need = cond.CountParam
		}
		if st.QuestProgress[id] < need {
			continue
		}
		finishTime := st.AchieveFinishTimes[id]
		if finishTime == 0 {
			finishTime = nowSec
		}
		finishAchieveLst = append(finishAchieveLst, map[string]any{
			"achieveId":  id,
			"finishTime": strconv.FormatInt(finishTime, 10),
		})
	}
	_ = sess.SendJSON(1762, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"isReward": st.RewardedGroups[gid],
		"currentGroupAchieveInfo": map[string]any{
			"groupId":              gid,
			"rewardedAchieveIdLst": rewardedIDs,
			"achieveLst":           achieveLst,
			"finishAchieveLst":     finishAchieveLst,
		},
	})
}

// achievementConfigRewards 按奖励池 ID 展开成就配置奖励，并在缺表或空池时记录日志
// 返回空列表表示这次无法按配置发奖，调用方据此决定是否走兜底
//
// achievementConfigRewards expands configured achievement rewards by pool ID and logs missing or empty pools
// An empty result means the configured grant is unavailable and the caller may choose a fallback
func (e *Engine) achievementConfigRewards(poolID uint32, source string) []gamedata.RewardItem {
	if e.tables == nil || poolID == 0 {
		log.Printf("[game] achievement reward config unavailable for %s pool %d", source, poolID)
		return nil
	}
	rewards := e.tables.PoolRewards(poolID)
	if len(rewards) == 0 {
		log.Printf("[game] achievement reward config empty for %s pool %d", source, poolID)
		return nil
	}
	return rewards
}

// grantAchievementRewards 逐项发放成就奖励并把回包条目追加到 out
// 空道具或零数量条目跳过，GrantItem 失败时立即返回错误避免写出不完整账本
//
// grantAchievementRewards grants each achievement reward and appends response entries to out
// Empty item IDs or zero counts are skipped, and a failed GrantItem returns early so no incomplete ledger is written
func (e *Engine) grantAchievementRewards(pid uint32, rewards []gamedata.RewardItem, out *[]map[string]any) error {
	for _, reward := range rewards {
		if reward.ItemID == 0 || reward.Count == 0 {
			continue
		}
		if _, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count)); err != nil {
			return err
		}
		*out = append(*out, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
	}
	return nil
}

func (e *Engine) handleGetAchieveGroupAward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	gid := readUint32Field(req, "groupId")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1756, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if st.RewardedGroups[gid] {
		deny(progStatusRepeated)
		return
	}
	// 分组编号不在 Achieve 表的条件编号列里，按面板同一分组口径校验前缀，未知分组不发奖
	// A group ID does not appear among the condition IDs in the Achieve table, so validate its prefix with the panel grouping rule and grant nothing for unknown groups
	if !e.achievementGroupKnown(gid) {
		deny(progStatusNotFound)
		return
	}
	rewards := []gamedata.RewardItem(nil)
	if poolID, ok := e.tables.AchieveGroupRewardPool(gid); ok {
		rewards = e.achievementConfigRewards(poolID, "achieve group")
	} else {
		log.Printf("[game] achieve group %d has no reward pool config", gid)
	}
	if len(rewards) == 0 {
		log.Printf("[game] achieve group %d falls back to item 102 x100", gid)
		rewards = []gamedata.RewardItem{{ItemID: 102, Count: 100}}
	}
	rewardItems := make([]map[string]any, 0, len(rewards))
	grant := func() error { return e.grantAchievementRewards(pid, rewards, &rewardItems) }
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.RewardedGroups[gid] = true }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1756, pkt.Head.PacketID, map[string]any{
		"status":  progStatusOK,
		"rewards": rewardItems,
	})
}

func (e *Engine) handleGetOneAchieveAward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	aid := readUint32Field(req, "achieveId")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1760, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if st.RewardedAchieves[aid] {
		deny(progStatusRepeated)
		return
	}
	if !e.achievementIDKnown(aid) {
		deny(progStatusNotFound)
		return
	}
	// 成就 ID 有效性已由 achievementIDKnown 校验，进度由任务条件侧独立维护
	// Achievement ID validity is covered by achievementIDKnown, while condition progress is maintained on the quest side
	rewards := []gamedata.RewardItem(nil)
	if poolID, ok := e.tables.AchieveRewardPool(aid); ok {
		rewards = e.achievementConfigRewards(poolID, "achieve")
	} else {
		log.Printf("[game] achieve %d has no reward pool config", aid)
	}
	if len(rewards) == 0 {
		log.Printf("[game] achieve %d falls back to item 102 x20", aid)
		rewards = []gamedata.RewardItem{{ItemID: 102, Count: 20}}
	}
	rewardItems := make([]map[string]any, 0, len(rewards))
	grant := func() error { return e.grantAchievementRewards(pid, rewards, &rewardItems) }
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.RewardedAchieves[aid] = true }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1760, pkt.Head.PacketID, map[string]any{
		"status":  progStatusOK,
		"rewards": rewardItems,
	})
}

// 成就条件类型按 eAchieveCondition 枚举分派，成就 ID 与目标次数按 Achieve 表取值
//
// Achievement condition types dispatch by eAchieveCondition enum, while IDs and targets are read from the Achieve table
const (
	achieveCondCharacterLv         uint32 = 35
	achieveCondPlayerLv            uint32 = 36
	achieveCondAreaUnlockNum       uint32 = 43
	achieveCondItemNum             uint32 = 44
	achieveCondMultipleCharacterLv uint32 = 79
	achieveCondCharacterStar       uint32 = 87
	achieveCondPlacingFurniture0   uint32 = 129
	achieveCondGardenLike          uint32 = 176
)

// isAchievementBackfillCond 判断条件类型是否参与登录存量回填，只有数据源明确的类型才在登录时按存档重算
//
// isAchievementBackfillCond reports whether one condition type takes part in the login backfill, and only types with an explicit stored source are recomputed at login
func isAchievementBackfillCond(condType uint32) bool {
	switch condType {
	case achieveCondCharacterLv, achieveCondPlayerLv, achieveCondAreaUnlockNum, achieveCondItemNum,
		achieveCondMultipleCharacterLv, achieveCondCharacterStar, achieveCondPlacingFurniture0, achieveCondGardenLike:
		return true
	}
	return false
}

// achievementBackfillSources 聚合登录回填使用的一次性存档快照，使每条条件都从同一份快照取值
//
// achievementBackfillSources bundles the one-shot save snapshots used by the login backfill so every condition reads the same snapshot
type achievementBackfillSources struct {
	pid       uint32
	profile   *store.PlayerProfile
	roster    map[uint32]CharacterState
	inventory map[uint32]int64
	garden    GardenState
	areas     map[uint32]AreaProgress
}

// characterLevelForAchieve 返回参数指定角色的等级，参数为空时取名册最高等级，未拥有的角色返回 0
//
// characterLevelForAchieve returns the level of the character named by the params and falls back to the highest roster level when params are empty, while an unowned character returns 0
func characterLevelForAchieve(roster map[uint32]CharacterState, params []uint32) uint32 {
	if len(params) > 0 {
		return roster[params[0]].Level
	}
	top := uint32(0)
	for _, ch := range roster {
		if ch.Level > top {
			top = ch.Level
		}
	}
	return top
}

// characterStarForAchieve 返回参数指定角色的星级，参数为空时取名册最高星级，未拥有的角色返回 0
//
// characterStarForAchieve returns the star of the character named by the params and falls back to the highest roster star when params are empty, while an unowned character returns 0
func characterStarForAchieve(roster map[uint32]CharacterState, params []uint32) uint32 {
	if len(params) > 0 {
		return roster[params[0]].Star
	}
	top := uint32(0)
	for _, ch := range roster {
		if ch.Star > top {
			top = ch.Star
		}
	}
	return top
}

// archiveCountToUint32 把持久化的有符号计数裁剪到 uint32 范围，负数按 0 处理
//
// archiveCountToUint32 clamps a persisted signed count to the uint32 range and maps negatives to 0
func archiveCountToUint32(v int64) uint32 {
	if v <= 0 {
		return 0
	}
	if v > int64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(v)
}

// achievementBackfillValue 从存档快照计算一条条件的存量进度，未覆盖的条件类型返回 0
//
// achievementBackfillValue derives the stored progress of one condition from the save snapshot and returns 0 for unsupported condition types
func (e *Engine) achievementBackfillValue(cond gamedata.AchieveCond, src achievementBackfillSources) uint32 {
	switch cond.CondType {
	case achieveCondPlayerLv:
		if src.profile == nil {
			return 0
		}
		return src.profile.Level
	case achieveCondCharacterLv:
		return characterLevelForAchieve(src.roster, cond.Params)
	case achieveCondCharacterStar:
		return characterStarForAchieve(src.roster, cond.Params)
	case achieveCondMultipleCharacterLv:
		// 参数为角色等级门槛，进度是名册中达到该门槛的角色数量
		//
		// The param is a character level threshold and the progress is the number of roster characters reaching it
		if len(cond.Params) == 0 || cond.Params[0] == 0 {
			return 0
		}
		count := uint32(0)
		for _, ch := range src.roster {
			if ch.Level >= cond.Params[0] {
				count++
			}
		}
		return count
	case achieveCondItemNum:
		// 参数为道具编号，进度是背包中的持有数量
		//
		// The param is an item ID and the progress is the quantity held in the pack
		if len(cond.Params) == 0 {
			return 0
		}
		return archiveCountToUint32(src.inventory[cond.Params[0]])
	case achieveCondPlacingFurniture0:
		// 只统计玩家本人在自己花园摆放的家具，访客临时摆放的实例不计入本人进度
		//
		// Only furniture placed by the player in their own garden counts, while instances placed by visitors are excluded
		placed := uint32(0)
		for _, item := range src.garden.Furniture {
			if gardenPlacerPID(item, src.pid) == src.pid {
				placed++
			}
		}
		return placed
	case achieveCondGardenLike:
		return archiveCountToUint32(src.garden.LikeNums)
	case achieveCondAreaUnlockNum:
		count := uint32(0)
		for _, area := range src.areas {
			if area.Unlocked {
				count++
			}
		}
		return count
	}
	return 0
}

// setAchievementProgress 把单条成就进度提升到给定值并封顶到配置目标，只在新值高于已有进度时返回 true
// 调用方必须在持有 progression 写锁的上下文里调用，函数本身不负责加锁
//
// setAchievementProgress raises one achievement to the given value capped at its configured target and returns true only when the new value beats the stored one
// The caller must already hold the progression write lock, as the function performs no locking of its own
func (e *Engine) setAchievementProgress(st *ProgressionState, cond gamedata.AchieveCond, value uint32) (uint32, bool) {
	if st == nil || cond.ID == 0 {
		return 0, false
	}
	limit := cond.CountParam
	if limit == 0 {
		limit = 1
	}
	if value > limit {
		value = limit
	}
	if st.QuestProgress == nil {
		st.QuestProgress = make(map[uint32]uint32)
	}
	current := st.QuestProgress[cond.ID]
	if value <= current {
		return current, false
	}
	st.QuestProgress[cond.ID] = value
	// 首次达到配置目标时记录完成时间，CountParam 为零时按 1 条计为达标
	// Record the completion time on first reaching the configured target, treating a zero CountParam as one
	if value >= limit {
		if st.AchieveFinishTimes == nil {
			st.AchieveFinishTimes = make(map[uint32]int64)
		}
		if st.AchieveFinishTimes[cond.ID] == 0 {
			st.AchieveFinishTimes[cond.ID] = time.Now().Unix()
		}
	}
	return value, true
}

// achievementCondParamsSatisfied 判断本次事件参数是否满足一条配置条件
// 事件参数为空时只匹配同样没有参数的条件，否则每个事件参数都必须出现在条件参数里
//
// achievementCondParamsSatisfied reports whether the event params satisfy one configured condition
// An empty event param list only matches conditions that also carry no param, otherwise every event param must appear in the condition params
func achievementCondParamsSatisfied(cond gamedata.AchieveCond, params []uint32) bool {
	if len(params) == 0 {
		return len(cond.Params) == 0
	}
	for _, want := range params {
		found := false
		for _, have := range cond.Params {
			if have == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// pushAchievementNotice 批量下发 1720 AchieveNotice，成就列表为空时不发包
// 该入口只负责通知编码，进度计算与持久化由调用方完成
//
// pushAchievementNotice sends one batched 1720 AchieveNotice and skips the packet when no achievement is listed
// This entry only encodes the notice, while progress computation and persistence stay with the caller
func pushAchievementNotice(sess *netx.Session, achieves []map[string]any) {
	if sess == nil || len(achieves) == 0 {
		return
	}
	_ = sess.SendJSON(1720, 0, map[string]any{
		"status":   progStatusOK,
		"achieves": achieves,
	})
}

// advanceAchievements 按条件类型与参数匹配静态成就条件并累加进度，保存后只推送发生变化的条目
// 调用方不得持有 e.invMu，函数内部会串行化进度读写，delta 为零时直接返回
//
// advanceAchievements matches static achievement conditions by type and params, adds delta to their progress, and pushes only the entries that changed after saving
// The caller must not hold e.invMu because the function serializes progress reads and writes itself, and a zero delta returns immediately
func (e *Engine) advanceAchievements(sess *netx.Session, pid, condType uint32, params []uint32, delta uint32) {
	if e == nil || e.tables == nil || pid == 0 || condType == 0 || delta == 0 {
		return
	}
	e.invMu.Lock()
	st := e.loadProgression(pid)
	ids := make([]uint32, 0, len(e.tables.Achieves))
	for id, cond := range e.tables.Achieves {
		if cond.CondType == condType && achievementCondParamsSatisfied(cond, params) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	achieves := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		cond := e.tables.Achieves[id]
		cond.ID = id
		current := st.QuestProgress[id]
		target := current + delta
		// 累加回绕时直接按上限处理，后续由 setAchievementProgress 封顶到配置目标
		//
		// An overflowing addition saturates first, then setAchievementProgress caps it at the configured target
		if target < current {
			target = ^uint32(0)
		}
		next, changed := e.setAchievementProgress(&st, cond, target)
		if !changed {
			continue
		}
		achieves = append(achieves, map[string]any{"achieveId": id, "count": uint64(next)})
	}
	if len(achieves) > 0 {
		if err := e.saveProgression(pid, st); err != nil {
			log.Printf("[game] achievement progress save failed: pid=%d condType=%d err=%v", pid, condType, err)
			achieves = nil
		}
	}
	e.invMu.Unlock()
	pushAchievementNotice(sess, achieves)
}

// pushAchievementBackfill 按登录时的存档存量回填成就进度并批量推送 1720
// 仅覆盖数据源明确的条件类型，取已有进度与计算值的较大者并封顶到 CountParam，只推送实际变化的非零项
//
// pushAchievementBackfill backfills achievement progress from stored state at login and pushes it in one 1720 batch
// It covers only condition types with an explicit stored source, keeps the larger of existing and derived progress capped at CountParam, and pushes only changed nonzero entries
func (e *Engine) pushAchievementBackfill(sess *netx.Session, pid uint32) {
	if e == nil || e.tables == nil || pid == 0 {
		return
	}
	src := achievementBackfillSources{
		pid:       pid,
		roster:    e.loadCharacters(pid),
		inventory: e.loadInventory(pid),
		garden:    e.loadGarden(pid),
		areas:     e.loadAreas(pid),
	}
	if e.store != nil {
		if p, err := e.store.GetPlayer(context.Background(), pid); err == nil {
			src.profile = p
		} else {
			log.Printf("[game] achievement backfill read profile failed: pid=%d err=%v", pid, err)
		}
	}
	// 读取档案失败时退回登录同款的补建路径，避免队长等级条件被整批静默清零
	//
	// A failed profile read falls back to the same create-on-login path so captain-level conditions are not silently dropped
	if src.profile == nil {
		name := ""
		if sess != nil {
			_, name = sess.PlayerInfo()
		}
		src.profile = e.loadOrCreateProfile(pid, name)
	}
	e.invMu.Lock()
	st := e.loadProgression(pid)
	ids := make([]uint32, 0, len(e.tables.Achieves))
	for id, cond := range e.tables.Achieves {
		if isAchievementBackfillCond(cond.CondType) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	achieves := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		cond := e.tables.Achieves[id]
		cond.ID = id
		value := e.achievementBackfillValue(cond, src)
		if value == 0 {
			continue
		}
		next, changed := e.setAchievementProgress(&st, cond, value)
		if !changed || next == 0 {
			continue
		}
		achieves = append(achieves, map[string]any{"achieveId": id, "count": uint64(next)})
	}
	if len(achieves) > 0 {
		if err := e.saveProgression(pid, st); err != nil {
			log.Printf("[game] achievement backfill save failed: pid=%d err=%v", pid, err)
			achieves = nil
		}
	}
	e.invMu.Unlock()
	pushAchievementNotice(sess, achieves)
}

// manualRewardStatus 把内部的解锁/领奖状态映射为协议 RewardStatus 名称
// 内部状态 1 表示已解锁、2 表示已领奖，在协议里同属 Reward
//
// manualRewardStatus maps the internal unlock/claim state to a protocol RewardStatus name
// Internal state 1 means unlocked and 2 means claimed, and both map to Reward on the wire
func manualRewardStatus(status uint32) string {
	if status == 0 {
		return "NotReward"
	}
	return "Reward"
}

func (e *Engine) handleManualList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadProgression(pid)
	// 只拷贝存档状态，纪念服的已发现补全仅作用于本次响应，不写回账本也不触发保存
	// Copy the persisted state so memorial-mode discovery only affects this response and never writes back to the ledger
	statuses := make(map[uint32]uint32, len(st.ManualFlags))
	for fid, status := range st.ManualFlags {
		statuses[fid] = status
	}
	if e.cfg == nil || e.cfg.Server.MemorialMode {
		if e.tables != nil {
			for _, fid := range e.tables.FlagIDs {
				if fid == 0 {
					continue
				}
				if _, exists := statuses[fid]; !exists {
					statuses[fid] = 1
				}
			}
		}
	}
	ids := make([]uint32, 0, len(statuses))
	for fid := range statuses {
		ids = append(ids, fid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	flags := make([]map[string]any, 0, len(ids))
	for _, fid := range ids {
		flags = append(flags, map[string]any{
			"flagId": fid,
			"status": manualRewardStatus(statuses[fid]),
		})
	}
	_ = sess.SendJSON(1862, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"flags":  flags,
	})
}

func (e *Engine) handleManualFlagUnlock(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	fid := readUint32Field(req, "flagId")

	if !e.flagIDKnown(fid) {
		_ = sess.SendJSON(1864, pkt.Head.PacketID, map[string]any{
			"status": progStatusNotFound,
		})
		return
	}
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	st := e.loadProgression(pid)
	if st.ManualFlags[fid] == 1 || st.ManualFlags[fid] == 2 {
		_ = sess.SendJSON(1864, pkt.Head.PacketID, map[string]any{
			"status": progStatusRepeated,
		})
		return
	}
	st.ManualFlags[fid] = 1
	if err := e.saveProgression(pid, st); err != nil {
		_ = sess.SendJSON(1864, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		return
	}

	_ = sess.SendJSON(1864, pkt.Head.PacketID, map[string]any{
		"status": progStatusOK,
		"flag": map[string]any{
			"flagId": fid,
			"status": manualRewardStatus(1),
		},
	})
}

func (e *Engine) handleManualFlagReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	fid := readUint32Field(req, "flagId")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1866, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if !e.flagIDKnown(fid) {
		deny(progStatusNotFound)
		return
	}
	if st.ManualFlags[fid] == 2 {
		deny(progStatusRepeated)
		return
	}
	// 旗标必须先经解锁入口置 1 才能领奖，客户端无法直接把状态置 1 后发奖
	// Flags must be unlocked to status 1 first, so a client cannot set the state to 1 and claim in the same request
	if st.ManualFlags[fid] != 1 {
		deny(progStatusManualLocked)
		return
	}
	grant := func() error { _, _, err := e.GrantItem(pid, 102, 50); return err }
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.ManualFlags[fid] = 2 }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1866, pkt.Head.PacketID, map[string]any{
		"status": progStatusOK,
		"flag": map[string]any{
			"flagId": fid,
			"status": manualRewardStatus(2),
		},
		"items": []map[string]any{e.buildSinglePackItem(102, 50)},
	})
}

func (e *Engine) handleSupplyBoxInfo(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadProgression(pid)
	_ = sess.SendJSON(1892, pkt.Head.PacketID, map[string]any{
		"status":         "StatusCode_OK",
		"nextRewardTime": strconv.FormatInt(st.SupplyNextTime, 10),
	})
}

func (e *Engine) handleSupplyBoxReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	now := time.Now()
	nextTime := now.Add(4 * time.Hour).Unix()

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1894, pkt.Head.PacketID, map[string]any{
			"status":         status,
			"nextRewardTime": strconv.FormatInt(st.SupplyNextTime, 10),
		})
	}
	if now.Unix() < st.SupplyNextTime {
		deny(progStatusRepeated)
		return
	}
	grant := func() error {
		if _, _, err := e.GrantItem(pid, 101, 2000); err != nil {
			return err
		}
		_, _, err := e.GrantItem(pid, 10, 60)
		return err
	}
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.SupplyNextTime = nextTime }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1894, pkt.Head.PacketID, map[string]any{
		"status":         progStatusOK,
		"nextRewardTime": strconv.FormatInt(nextTime, 10),
		"items": []map[string]any{
			e.buildSinglePackItem(101, 2000),
			e.buildSinglePackItem(10, 60),
		},
	})
}

func (e *Engine) handlePosterIllustrationList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	st := e.loadProgression(pid)
	// 按静态表升序下发全量海报图鉴，未领取条目也要出现，客户端才能正确渲染图鉴面板
	// Ship the full poster roster in table order so unclaimed entries render on the client illustration panel
	ids := make([]uint32, 0)
	if e.tables != nil {
		for id := range e.tables.Posters {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
	list := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		status := "NotReward"
		if st.PosterIllustClaim[id] {
			status = "Reward"
		}
		list = append(list, map[string]any{
			"posterIllustrationId": id,
			"status":               status,
		})
	}
	_ = sess.SendJSON(1424, pkt.Head.PacketID, map[string]any{
		"status":              "StatusCode_OK",
		"posterIllustrations": list,
	})
}

func (e *Engine) handlePosterIllustrationReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	id := readUint32Field(req, "posterIllustrationId")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1426, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if !e.posterIDKnown(id) {
		deny(progStatusNotFound)
		return
	}
	if st.PosterIllustClaim[id] {
		deny(progStatusRepeated)
		return
	}
	grant := func() error { _, _, err := e.GrantItem(pid, 102, 50); return err }
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.PosterIllustClaim[id] = true }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1426, pkt.Head.PacketID, map[string]any{
		"status": progStatusOK,
		"posterIllustration": map[string]any{
			"posterIllustrationId": id,
			"status":               "Reward",
		},
		"items": []map[string]any{e.buildSinglePackItem(102, 50)},
	})
}

// MarkCharacterAchievePaid 在纪念章付费解锁成功后同步 progression 账本的 CharAchievePaid
// 调用方须持有玩家锁，使 1480 读取的付费标记与角色状态同一次扣费后一起落盘
// 已标记的账号直接返回，避免重复购买写盘覆盖并发进度
//
// MarkCharacterAchievePaid syncs CharAchievePaid in the progression ledger after a paid badge unlock
// The caller must hold the player lock so the flag read by 1480 is persisted together with the character state after one payment
// An already-marked account returns early so a repeated purchase cannot overwrite concurrent progress
func (e *Engine) MarkCharacterAchievePaid(pid, charID uint32) error {
	if pid == 0 || charID == 0 {
		return nil
	}
	st := e.loadProgression(pid)
	if st.CharAchievePaid == nil {
		st.CharAchievePaid = make(map[uint32]bool)
	}
	if st.CharAchievePaid[charID] {
		return nil
	}
	st.CharAchievePaid[charID] = true
	return e.saveProgression(pid, st)
}

func (e *Engine) handleGetCharacterAchievementList(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	cid := readUint32Field(req, "characterId")
	st := e.loadProgression(pid)
	// 旧存档可能只有角色状态里的付费标记，progression 账本补记前按两者任一为真返回已解锁
	// Older saves may carry the paid flag only on the character, so either source being true reports the badge as unlocked
	paid := st.CharAchievePaid[cid]
	if !paid {
		paid = e.loadCharacters(pid)[cid].IsUnlockPayment
	}
	_ = sess.SendJSON(1480, pkt.Head.PacketID, map[string]any{
		"status":            "StatusCode_OK",
		"characterId":       cid,
		"hasRewardedIds":    st.CharAchieveAwards[cid],
		"isUnlockedPayment": paid,
	})
}

func (e *Engine) handleGetCharacterAchievementAward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	cid := readUint32Field(req, "characterId")
	idx := readUint32Field(req, "rewardIndex")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1482, pkt.Head.PacketID, map[string]any{
			"status":           status,
			"characterId":      cid,
			"rewardedIndexLst": st.CharAchieveAwards[cid],
		})
	}
	if !e.characterKnown(cid) {
		deny(progStatusCharMissing)
		return
	}
	for _, claimed := range st.CharAchieveAwards[cid] {
		if claimed == idx {
			deny(progStatusRepeated)
			return
		}
	}
	// 角色纪念章奖励取自配置：通过 Characters.AchieveRewardID（缺失时回退 cid）查询 CharacterAchieveRewards，按 Num == rewardIndex 取条目
	// Character badge rewards come from config: look up CharacterAchieveRewards via Characters.AchieveRewardID (falling back to cid) and take the entry whose Num equals rewardIndex
	charDef := e.tables.Characters[cid]
	rewardTableID := charDef.AchieveRewardID
	if rewardTableID == 0 {
		rewardTableID = cid
	}
	rewardDef, ok := e.tables.FindCharacterAchieveReward(rewardTableID)
	if !ok {
		deny(progStatusNotFound)
		return
	}
	entry, ok := rewardDef.FindByNum(idx)
	if !ok || entry.RewardItemID == 0 || entry.RewardItemCount == 0 {
		deny(progStatusNotFound)
		return
	}
	rewardItemID := entry.RewardItemID
	rewardItemCount := entry.RewardItemCount
	grant := func() error { _, _, err := e.GrantItem(pid, rewardItemID, int64(rewardItemCount)); return err }
	mark := func() { st.CharAchieveAwards[cid] = append(st.CharAchieveAwards[cid], idx) }
	if err := e.claimProgressionGrantLocked(pid, &st, mark, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	list := st.CharAchieveAwards[cid]
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1482, pkt.Head.PacketID, map[string]any{
		"status":           progStatusOK,
		"characterId":      cid,
		"rewardedIndexLst": list,
		"items":            []map[string]any{e.buildSinglePackItem(rewardItemID, int64(rewardItemCount))},
	})
}

func (e *Engine) handleGetCharacterAchievementUnlockPayment(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	cid := readUint32Field(req, "characterId")

	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	st := e.loadProgression(pid)
	// 付费解锁标记只写入真实角色 ID，避免客户端用任意角色 ID 伪造解锁状态
	// The paid unlock flag is written only for real character IDs so clients cannot fabricate unlock state with arbitrary IDs
	if !e.characterKnown(cid) {
		_ = sess.SendJSON(1484, pkt.Head.PacketID, map[string]any{
			"status":      progStatusCharMissing,
			"characterId": cid,
		})
		return
	}
	if st.CharAchievePaid[cid] {
		_ = sess.SendJSON(1484, pkt.Head.PacketID, map[string]any{
			"status":      progStatusRepeated,
			"characterId": cid,
			"isUnlock":    true,
		})
		return
	}
	st.CharAchievePaid[cid] = true
	if err := e.saveProgression(pid, st); err != nil {
		_ = sess.SendJSON(1484, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		return
	}

	_ = sess.SendJSON(1484, pkt.Head.PacketID, map[string]any{
		"status":      progStatusOK,
		"characterId": cid,
		"isUnlock":    true,
	})
}

// activitySignInDefinition 校验主活动类型并通过 ActivityID 关联签到子配置
// 主表 ID 用于协议标识，子配置 ID 用于玩家账本与奖励查询，两者不能混用
//
// activitySignInDefinition validates the main activity type and resolves its sign-in config through ActivityID
// The main sheet ID identifies protocol messages, while the sub-config ID keys player ledgers and reward lookup
func (e *Engine) activitySignInDefinition(activityID uint32) (gamedata.ActivityDef, gamedata.ActivitySignDef, bool) {
	if e == nil || e.tables == nil || activityID == 0 {
		return gamedata.ActivityDef{}, gamedata.ActivitySignDef{}, false
	}
	activity, ok := e.tables.Activity(activityID)
	if !ok || activity.NewActivityType != 1 {
		return gamedata.ActivityDef{}, gamedata.ActivitySignDef{}, false
	}
	config, ok := e.tables.ActivitySign(activity.ActivityID)
	if !ok {
		return gamedata.ActivityDef{}, gamedata.ActivitySignDef{}, false
	}
	return activity, config, true
}

// ActivitySignTotalDays 返回客户端签到界面渲染的奖励格数
// 格数取自 ActivitySignItem 列表长度，真实配置中的天序号连续时也与最大天数一致
//
// ActivitySignTotalDays returns the reward-slot count rendered by the client sign-in UI
// The count comes from the ActivitySignItem list length and matches the maximum day when real configs use consecutive days
func (e *Engine) ActivitySignTotalDays(activity *gamedata.ActivityDef) uint32 {
	if e == nil || e.tables == nil || activity == nil || activity.NewActivityType != 1 {
		return 0
	}
	config, ok := e.tables.ActivitySign(activity.ActivityID)
	if !ok {
		return 0
	}
	return uint32(len(config.Items))
}

// ActivitySignRewardMask 返回玩家在指定签到子配置上的已领取位掩码
// 该函数只读取进度账本，不按活动配置或当前时间改变领取状态
//
// ActivitySignRewardMask returns a player's claimed bit mask for one sign-in sub-config
// It only reads the progression ledger and does not alter claim state based on config or current time
func (e *Engine) ActivitySignRewardMask(pid, signID uint32) uint32 {
	if e == nil || pid == 0 || signID == 0 {
		return 0
	}
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	return e.loadProgression(pid).ActivitySignRewards[signID]
}

// activitySignInDayConfig 查找指定天数的静态奖励配置
// 天数不存在或奖励列表为空时返回 false，避免按空配置发放奖励
//
// activitySignInDayConfig looks up the static reward config for one day
// It returns false when the day is absent or has no rewards so empty configs cannot grant output
func activitySignInDayConfig(config gamedata.ActivitySignDef, day uint32) (gamedata.ActivitySignDayDef, bool) {
	for _, item := range config.Items {
		if item.Day == day && len(item.Rewards) > 0 {
			return item, true
		}
	}
	return gamedata.ActivitySignDayDef{}, false
}

// handleActivitySignIn 按客户端天数校验活动配置与领取掩码，发放真实奖励后回包并推送最新签到状态
// 位掩码使用 1<<day，day 为 1 到 31，bit0 不参与任何一天的领取状态
//
// handleActivitySignIn validates the client day, activity config, and claim mask before granting configured rewards and pushing updated state
// The mask uses 1<<day for days 1 through 31, and bit0 does not participate in any day's claim state
func (e *Engine) handleActivitySignIn(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	activityID := readUint32Field(req, "activityId")
	day := readUint32Field(req, "day")
	if pid == 0 || activityID == 0 || day == 0 || day > activitySignInMaxDay {
		_ = sess.SendJSON(1986, pkt.Head.PacketID, map[string]any{"status": progStatusBadReq})
		return
	}
	activity, config, ok := e.activitySignInDefinition(activityID)
	if !ok {
		_ = sess.SendJSON(1986, pkt.Head.PacketID, map[string]any{"status": progStatusNotFound})
		return
	}
	totalDays := e.ActivitySignTotalDays(&activity)

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	rewardID := st.ActivitySignRewards[config.ID]
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1986, pkt.Head.PacketID, map[string]any{"status": status, "day": day, "rewardId": rewardID})
	}
	if day > totalDays {
		deny(progStatusActivityDone)
		return
	}
	dayConfig, ok := activitySignInDayConfig(config, day)
	if !ok {
		deny(progStatusNotFound)
		return
	}
	if rewardID&(uint32(1)<<day) != 0 {
		deny(progStatusRepeated)
		return
	}
	rewards := make([]map[string]any, 0, len(dayConfig.Rewards))
	grant := func() error {
		for _, reward := range dayConfig.Rewards {
			if _, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count)); err != nil {
				return err
			}
			rewards = append(rewards, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
		}
		return nil
	}
	mark := func() {
		st.ActivitySignRewards[config.ID] = rewardID | (uint32(1) << day)
	}
	if err := e.claimProgressionGrantLocked(pid, &st, mark, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	rewardID = st.ActivitySignRewards[config.ID]
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1986, pkt.Head.PacketID, map[string]any{
		"status":   progStatusOK,
		"day":      day,
		"rewardId": rewardID,
		"rewards":  rewards,
	})
	_ = sess.SendJSON(1984, 0, map[string]any{
		"status": progStatusOK,
		"info": []map[string]any{{
			"activityId": activityID,
			"openTime":   activityWindowOpenMS(),
			"closeTime":  activityWindowCloseMS(),
			"loginDay":   totalDays,
			"rewardId":   rewardID,
		}},
	})
}

func (e *Engine) handleActivityQuestReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	activityID := readUint32Field(req, "activityId")
	param := readUint32Field(req, "param")
	isProg, _ := req["isProgress"].(bool)
	if activityID == 0 || param == 0 {
		_ = sess.SendJSON(1992, pkt.Head.PacketID, map[string]any{"status": progStatusBadReq})
		return
	}
	progressFlag := uint32(0)
	if isProg {
		progressFlag = 1
	}
	key := claimProgressionKey(activityID, param, progressFlag)

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1992, pkt.Head.PacketID, map[string]any{"status": status, "param": param, "rewardId": activityID, "isProgress": isProg})
	}
	if st.ActivityQuestClaimed[key] {
		deny(progStatusRepeated)
		return
	}
	// 活动主表 ID 经 ActivityID 关联活动任务配置，param 在成就奖励与进度奖励两种请求中分别表示成就 ID 与进度档位
	// The activity main ID joins the quest config through ActivityID, and param means an achieve ID or a progress tier depending on isProgress
	if e.tables == nil {
		deny(progStatusNotFound)
		return
	}
	activity, ok := e.tables.Activity(activityID)
	if !ok {
		deny(progStatusNotFound)
		return
	}
	questDef, ok := e.tables.ActivityQuest(activity.ActivityID)
	if !ok {
		log.Printf("[game] warn: reject activity quest reward %d because ActivityQuest %d is absent", activityID, activity.ActivityID)
		deny(progStatusNotFound)
		return
	}
	var rewards []gamedata.RewardItem
	if isProg {
		progressRewards, ok := e.tables.ActivityQuestProgressRewards(questDef.ProgressRewardID)
		if !ok {
			log.Printf("[game] warn: reject activity quest %d progress reward because sheet %d is absent", activityID, questDef.ProgressRewardID)
			deny(progStatusNotFound)
			return
		}
		for _, entry := range progressRewards {
			if entry.Index != param || entry.RewardItemID == 0 || entry.RewardItemNum == 0 {
				continue
			}
			if entry.ConditionItemID != 0 && st.QuestProgress[entry.ConditionItemID] < entry.ConditionItemNum {
				deny(progStatusQuestUndone)
				return
			}
			rewards = append(rewards, gamedata.RewardItem{ItemID: entry.RewardItemID, Count: entry.RewardItemNum})
			break
		}
	} else {
		for _, achieve := range questDef.Achieves {
			if achieve.AchieveID != param {
				continue
			}
			need := uint32(1)
			if cond, ok := e.tables.Achieves[param]; ok && cond.CountParam > 0 {
				need = cond.CountParam
			}
			if st.QuestProgress[param] < need {
				deny(progStatusQuestUndone)
				return
			}
			rewards = achieve.Rewards
			break
		}
	}
	if len(rewards) == 0 {
		log.Printf("[game] warn: reject activity quest %d param=%d progress=%v because no configured reward matches", activityID, param, isProg)
		deny(progStatusNotFound)
		return
	}
	rewardItems := make([]map[string]any, 0, len(rewards))
	grant := func() error {
		for _, reward := range rewards {
			if reward.ItemID == 0 || reward.Count == 0 {
				continue
			}
			if _, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count)); err != nil {
				return err
			}
			rewardItems = append(rewardItems, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
		}
		return nil
	}
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.ActivityQuestClaimed[key] = true }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(1992, pkt.Head.PacketID, map[string]any{
		"status":     progStatusOK,
		"param":      param,
		"rewardId":   activityID,
		"isProgress": isProg,
		"rewards":    rewardItems,
	})
}

func (e *Engine) handleBattlePassLevelReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	bpID := readUint32Field(req, "activityBattlePassId")
	level := readUint32Field(req, "level")
	isFree, _ := req["isGetFreeReward"].(bool)
	freeFlag := uint32(0)
	if isFree {
		freeFlag = 1
	}
	key := claimProgressionKey(bpID, level, freeFlag)

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(2134, pkt.Head.PacketID, map[string]any{"status": status})
	}
	def, ok := e.battlePassClaimLevel(bpID, level, &st)
	if !ok {
		deny(progStatusBPLimit)
		return
	}
	if st.BattlePassLevelClaimed[key] {
		deny(progStatusRepeated)
		return
	}
	reward, ok := battlePassTierReward(def, level, isFree)
	if !ok {
		reward = gamedata.ItemAmount{ItemID: battlePassFallbackRewardItemID, Count: battlePassFallbackRewardNum}
	}
	grant := func() error {
		_, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count))
		return err
	}
	if err := e.claimProgressionGrantLocked(pid, &st, func() { st.BattlePassLevelClaimed[key] = true }, grant); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)
	_ = sess.SendJSON(2134, pkt.Head.PacketID, map[string]any{
		"status":  progStatusOK,
		"rewards": []map[string]any{e.buildSinglePackItem(reward.ItemID, int64(reward.Count))},
	})
}

func (e *Engine) handleBattlePassQuestReward(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	bpID := readUint32Field(req, "activityBattlePassId")
	achieveID := readUint32Field(req, "achieveId")
	if e.tables == nil || bpID == 0 || achieveID == 0 {
		_ = sess.SendJSON(2136, pkt.Head.PacketID, map[string]any{"status": progStatusBadReq})
		return
	}
	def, ok := e.tables.BattlePasses[bpID]
	if !ok || def.ID == 0 {
		_ = sess.SendJSON(2136, pkt.Head.PacketID, map[string]any{"status": progStatusNotFound})
		return
	}
	if !e.achievementIDKnown(achieveID) {
		_ = sess.SendJSON(2136, pkt.Head.PacketID, map[string]any{"status": progStatusNotFound})
		return
	}
	key := claimProgressionKey(bpID, achieveID)

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(2136, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if st.BattlePassQuestClaimed[key] {
		deny(progStatusRepeated)
		return
	}
	addExp, ok := battlePassQuestExp(e.tables, def, achieveID)
	if !ok {
		addExp = battlePassFallbackQuestExp
	}
	st.BattlePassQuestClaimed[key] = true
	st.BattlePassExp += addExp
	if st.BattlePassExp >= battlePassExpPerLevel {
		st.BattlePassLv += st.BattlePassExp / battlePassExpPerLevel
		st.BattlePassExp %= battlePassExpPerLevel
	}
	lv, exp := st.BattlePassLv, st.BattlePassExp
	if err := e.saveProgression(pid, st); err != nil {
		deny(progStatusSysErr)
		return
	}
	e.unlockPlayer(pid)

	_ = sess.SendJSON(2136, pkt.Head.PacketID, map[string]any{
		"status":          progStatusOK,
		"addExp":          addExp,
		"currentLv":       lv,
		"currentWeekExp":  exp,
		"currentTotalExp": lv*battlePassExpPerLevel + exp,
		"currentExp":      exp,
	})
}

// achievementGroupKnown 判断分组 ID 在静态 Achieve 表中是否有关联条件
// Achieve 表只存条件编号，分组编号取条件编号除以一万后的前缀，与成就面板的分组口径一致
// 分组领奖按前缀查表，单条成就领奖仍由 achievementIDKnown 精确校验条件编号
//
// achievementGroupKnown reports whether a group ID has related conditions in the static Achieve table
// The Achieve table stores condition IDs only, and a group ID is the prefix of a condition ID divided by ten thousand, matching the panel grouping rule
// Group rewards look up by that prefix, while single achievement rewards keep the exact condition check in achievementIDKnown
func (e *Engine) achievementGroupKnown(gid uint32) bool {
	if e.tables == nil || gid == 0 {
		return false
	}
	for id := range e.tables.Achieves {
		if id/10000 == gid/10000 {
			return true
		}
	}
	return false
}
