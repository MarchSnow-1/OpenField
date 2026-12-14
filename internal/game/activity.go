// 本文件统一处理活动登录初始化与登录驱动类活动任务的进度推进
// 客户端活动面板从条件存储读取进度，登录时把成就进度写入 QuestProgress 并通过 1720 推送
// 领取状态由 ext_route 账本维护，登录快照的 isReward 与 1995 领奖共同构成领取闭环
//
// This file owns activity login initialization and unified advancement of login-driven activity tasks
// The client activity panel reads progress from its condition store, so login writes achieve progress into QuestProgress and pushes it through 1720
// Claim state lives in the ext_route ledger, and snapshot isReward flags with the 1995 claim handler form the claim loop
package game

import (
	"fmt"
	"log"
	"time"

	"openfield/internal/netx"
)

// 活动主表 NewActivityType 取值，按客户端 EActivityType 枚举数值表示
// Activity main sheet NewActivityType values matching the client EActivityType enum
const (
	activityKindQuest   int32 = 0
	activityKindGift    int32 = 2
	activityKindRegular int32 = 4
)

// 登录 burst 与买经验推送共用 2138 通行证信息通知编号
//
// The login burst and the exp purchase push share the 2138 battle-pass info notice ID
const activityBattlePassInfoNoticeID uint32 = 2138

// 对应客户端 eAchieveCondition.LoginDays（82），即每日登录与登录 N 天类条件
//
// Matches the client eAchieveCondition.LoginDays (82) used by daily login and login-day tasks
const activityLoginDaysCondType uint32 = 82

// 区分每日重置与活动期内累计两种登录条件语义
//
// Distinguishes daily-reset and activity-cumulative login condition semantics
type activityLoginKind uint8

const (
	// 每日重置语义：每日池与每日刷新池的登录条件每天登录即完成
	//
	// Daily-reset semantic for login conditions inside daily and daily refresh pools
	activityLoginKindDaily activityLoginKind = iota
	// 活动期内累计语义：礼包成就与累计池的登录条件按去重登录天数推进
	//
	// Activity-cumulative semantic advanced by distinct login days
	activityLoginKindCumulative
)

// ActivityID 用于领奖账本键，ConfigID 用于去重与累计登录天数
//
// ActivityID feeds the claim ledger key while ConfigID dedupes rows and carries the login-day counter
type activityLoginTarget struct {
	ActivityID uint32
	ConfigID   uint32
	Kind       activityLoginKind
	AchieveID  uint32
}

// 先推进登录类任务进度再构造初始化快照，避免客户端在活动面板显示未完成状态
//
// Login-driven task progress advances before the initialization snapshots are built so the client activity panel does not show an incomplete state
func (e *Engine) PushActivityInitNotices(sess *netx.Session, now int64) {
	if sess == nil {
		return
	}
	pid, _ := sess.PlayerInfo()
	e.advanceActivityDailyLogin(sess, pid, time.UnixMilli(now))
	e.pushActivityInitNotices(sess, pid, now)
}

// 发送失败时保留当前连接状态，由既有会话层处理
//
// Send failures keep the current connection state and are left to the existing session layer
func (e *Engine) pushActivityInitNotices(sender activityNoticeSender, pid uint32, now int64) {
	if e == nil || e.tables == nil || sender == nil {
		return
	}
	if now <= 0 {
		now = time.Now().UnixMilli()
	}
	for _, notice := range e.buildActivityInitNotices(pid, time.UnixMilli(now)) {
		_ = sender.SendJSON(notice.msgID, 0, notice.payload)
	}
}

func activityDailyKey(now time.Time) string {
	return now.Format("2006-01-02")
}

// 每日池成就置为当日完成且每次登录都推送，覆盖客户端跨日清零后的显示
// 累计池成就按活动内去重登录天数推进，仅在进度变化时推送
//
// Daily-pool achieves are set to today's completion and pushed on every login so a client midnight reset still shows completion after relogin
// Cumulative-pool achieves advance by distinct login days inside the activity and are pushed only when progress changes
func (e *Engine) advanceActivityDailyLogin(sess *netx.Session, pid uint32, now time.Time) {
	if e == nil || e.tables == nil || pid == 0 {
		return
	}
	targets := e.collectActivityLoginTargets(now)
	if len(targets) == 0 {
		return
	}
	dayKey := activityDailyKey(now)

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	if st.ActivityLoginDayKey == nil {
		st.ActivityLoginDayKey = make(map[uint32]string)
	}
	if st.ActivityLoginDays == nil {
		st.ActivityLoginDays = make(map[uint32]uint32)
	}
	// 每个累计配置当日只计一天：日期键不同才累加，同一天多次登录不会重复计数
	//
	// Each cumulative config gains at most one day per calendar day because the counter only grows when the stored day key differs, so repeated logins on one day do not double count
	counted := make(map[uint32]uint32, len(targets))
	for _, target := range targets {
		if target.Kind != activityLoginKindCumulative {
			continue
		}
		if _, done := counted[target.ConfigID]; done {
			continue
		}
		count := st.ActivityLoginDays[target.ConfigID]
		if st.ActivityLoginDayKey[target.ConfigID] != dayKey {
			count++
			st.ActivityLoginDayKey[target.ConfigID] = dayKey
			st.ActivityLoginDays[target.ConfigID] = count
		}
		counted[target.ConfigID] = count
	}
	pushes := make([]map[string]any, 0, len(targets))
	for _, target := range targets {
		cond := e.tables.Achieves[target.AchieveID]
		cond.ID = target.AchieveID
		switch target.Kind {
		case activityLoginKindDaily:
			// 目标为配置次数，无配置行时按 1 处理，进度封顶后每次登录都回推一次
			//
			// The target is the configured count or 1 without a row, and the capped progress is re-pushed on every login
			next, _ := e.setAchievementProgress(&st, cond, 1)
			pushes = append(pushes, map[string]any{"achieveId": target.AchieveID, "count": uint64(next)})
		case activityLoginKindCumulative:
			count := counted[target.ConfigID]
			if count == 0 {
				continue
			}
			next, changedNow := e.setAchievementProgress(&st, cond, count)
			if changedNow && next > 0 {
				pushes = append(pushes, map[string]any{"achieveId": target.AchieveID, "count": uint64(next)})
			}
		}
	}
	if err := e.saveProgression(pid, st); err != nil {
		log.Printf("[game] activity daily login progress save failed: pid=%d err=%v", pid, err)
		pushes = nil
	}
	e.unlockPlayer(pid)
	if len(pushes) > 0 {
		pushAchievementNotice(sess, pushes)
	}
}

// 活动登录条件全部按静态表收集，不写死活动编号
//
// Login-condition achieves are gathered from static tables without hardcoded activity ids
func (e *Engine) collectActivityLoginTargets(now time.Time) []activityLoginTarget {
	targets := make([]activityLoginTarget, 0, 16)
	seen := make(map[string]bool)
	add := func(activityID, configID uint32, kind activityLoginKind, achieveID uint32) {
		cond, ok := e.tables.Achieves[achieveID]
		if !ok || cond.CondType != activityLoginDaysCondType {
			return
		}
		key := fmt.Sprintf("%d:%d:%d:%d", kind, activityID, configID, achieveID)
		if seen[key] {
			return
		}
		seen[key] = true
		targets = append(targets, activityLoginTarget{
			ActivityID: activityID,
			ConfigID:   configID,
			Kind:       kind,
			AchieveID:  achieveID,
		})
	}
	for _, activity := range e.tables.ActiveActivitiesOfTypes(now) {
		switch activity.NewActivityType {
		case activityKindQuest:
			questDef, ok := e.tables.ActivityQuest(activity.ActivityID)
			if !ok {
				continue
			}
			for _, achieve := range questDef.Achieves {
				add(activity.ID, activity.ActivityID, activityLoginKindCumulative, achieve.AchieveID)
			}
		case activityKindGift:
			giftDef, ok := e.tables.ActivityGift(activity.ActivityID)
			if !ok {
				continue
			}
			for _, item := range giftDef.Items {
				add(activity.ID, activity.ActivityID, activityLoginKindCumulative, item.AchieveID)
			}
		case activityKindRegular:
			regularDef, ok := e.tables.ActivityRegular(activity.ActivityID)
			if !ok {
				continue
			}
			if pool, ok := e.tables.ActivityRegularPool(regularDef.DailyPoolID); ok {
				for _, achieve := range pool {
					add(activity.ID, activity.ActivityID, activityLoginKindDaily, achieve.AchieveID)
				}
			}
			if pool, ok := e.tables.ActivityRegularPool(regularDailyRefreshPoolID(regularDef.DailyRefreshPoolID, regularDef.RandomPoolID)); ok {
				for _, achieve := range pool {
					add(activity.ID, activity.ActivityID, activityLoginKindDaily, achieve.AchieveID)
				}
			}
			if pool, ok := e.tables.ActivityRegularPool(regularDef.PoolID); ok {
				for _, achieve := range pool {
					add(activity.ID, activity.ActivityID, activityLoginKindCumulative, achieve.AchieveID)
				}
			}
		}
	}
	return targets
}

// 数据表真实列是 RandomPoolID，两者取非零者作为每日刷新奖池
//
// The sheet's real column is RandomPoolID, so the non-zero value wins as the daily refresh pool
func regularDailyRefreshPoolID(legacy, random uint32) uint32 {
	if legacy != 0 {
		return legacy
	}
	return random
}
