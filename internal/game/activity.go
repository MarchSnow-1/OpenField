// 本文件承载活动登录初始化与登录驱动类活动任务（每日登录/登录 N 天）的统一进度推进
// 客户端活动面板从条件存储读取进度，这里在登录时把成就进度写入 QuestProgress 并通过 1720 推送
// 领取状态由 ext_route 账本维护，登录快照的 isReward 与 1995 领奖共同构成领取闭环
//
// This file owns activity login initialization and the unified advancement of login-driven activity tasks
// (daily login and login-day milestones)
// The client activity panel reads progress from its condition store, so this file writes achieve progress
// into QuestProgress on login and pushes it through 1720
// Claim state lives in the ext_route ledger, and the snapshot isReward flags together with the 1995
// claim handler form the claim loop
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
	activityKindQuest   int32 = 0 // 七日任务 / Seven-day quest
	activityKindGift    int32 = 2 // 活动礼包 / Activity gift
	activityKindRegular int32 = 4 // 常规活动 / Regular activity
)

// activityBattlePassInfoNoticeID 是 2138 通行证信息通知，登录 burst 与买经验推送共用该消息编号
//
// activityBattlePassInfoNoticeID is the 2138 battle-pass info notice shared by the login burst and the exp purchase push
const activityBattlePassInfoNoticeID uint32 = 2138

// activityLoginDaysCondType 对应客户端 eAchieveCondition.LoginDays（82），即「每日登录/登录 N 天」类条件
//
// activityLoginDaysCondType matches the client eAchieveCondition.LoginDays (82) used by daily login and
// login-day tasks
const activityLoginDaysCondType uint32 = 82

// activityLoginKind 区分每日重置与活动期内累计两种登录条件语义
//
// activityLoginKind distinguishes daily-reset and activity-cumulative login condition semantics
type activityLoginKind uint8

const (
	// activityLoginKindDaily 每日重置：每日池与每日刷新池里的登录条件，每天登录即完成
	//
	// activityLoginKindDaily is the daily-reset semantic for login conditions inside daily and daily refresh pools
	activityLoginKindDaily activityLoginKind = iota
	// activityLoginKindCumulative 活动期内累计：礼包成就与累计池里的登录条件按去重登录天数推进
	//
	// activityLoginKindCumulative is the activity-cumulative semantic advanced by distinct login days
	activityLoginKindCumulative
)

// activityLoginTarget 描述一条由登录驱动的活动成就
// ActivityID 用于领奖账本键，ConfigID 用于去重与累计登录天数
//
// activityLoginTarget describes one login-driven activity achieve
// ActivityID feeds the claim ledger key while ConfigID dedupes rows and carries the login-day counter
type activityLoginTarget struct {
	ActivityID uint32
	ConfigID   uint32
	Kind       activityLoginKind
	AchieveID  uint32
}

// PushActivityInitNotices 在 1006 之后向当前玩家推送签到、活动任务、常规活动、礼包、通行证与转盘初始化快照
// 登录时先统一推进活动登录类任务进度，再构造并发送六条快照，避免客户端显示 0/1 未完成
//
// PushActivityInitNotices sends sign-in, activity-quest, regular-activity, gift, battle-pass, and turntable
// initialization snapshots after 1006
// It advances the login-driven activity tasks before building the six snapshots so the client does not
// show 0/1 incomplete
func (e *Engine) PushActivityInitNotices(sess *netx.Session, now int64) {
	if sess == nil {
		return
	}
	pid, _ := sess.PlayerInfo()
	e.advanceActivityDailyLogin(sess, pid, time.UnixMilli(now))
	e.pushActivityInitNotices(sess, pid, now)
}

// pushActivityInitNotices 构造并顺序发送活动初始化通知，发送失败时保留当前连接状态由既有会话层处理
//
// pushActivityInitNotices builds and sends activity initialization notices in order, leaving send
// failures to the existing session layer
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

// activityDailyKey 返回活动登录计数的日期键，与服务端其他每日账本保持同一天粒度
//
// activityDailyKey returns the date key for activity login counting, sharing the day granularity of the
// other server-side daily ledgers
func activityDailyKey(now time.Time) string {
	return now.Format("2006-01-02")
}

// advanceActivityDailyLogin 在登录时统一推进活动登录类成就并推送 1720
// 每日池成就置为当日完成且每次登录都推送，覆盖客户端跨日清零后的显示
// 累计池成就按活动内去重登录天数推进，仅在进度变化时推送
//
// advanceActivityDailyLogin advances all login-driven activity achieves on login and pushes 1720
// Daily-pool achieves are set to today's completion and pushed on every login so a client midnight reset
// still shows 1/1 after relogin
// Cumulative-pool achieves advance by distinct login days inside the activity and are pushed only when
// progress changes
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
	// Each cumulative config gains at most one day per calendar day: the counter only grows when the
	// stored day key differs, so repeated logins on one day never double count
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

// collectActivityLoginTargets 从活动各玩法配置收集登录条件成就，全部按静态表驱动，不写死活动编号
// 覆盖七日任务、活动礼包与常规活动的每日池、每日刷新池与累计池
//
// collectActivityLoginTargets gathers login-condition achieves from every activity gameplay config,
// fully table driven without hardcoded activity ids
// It covers seven-day quests, activity gifts, and the daily, daily refresh, and cumulative pools of
// regular activities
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

// regularDailyRefreshPoolID 解析常规活动的每日刷新奖池：数据表真实列是 RandomPoolID，两者取非零者
//
// regularDailyRefreshPoolID resolves the daily refresh pool of a regular activity
// The sheet's real column is RandomPoolID, so the non-zero value wins
func regularDailyRefreshPoolID(legacy, random uint32) uint32 {
	if legacy != 0 {
		return legacy
	}
	return random
}
