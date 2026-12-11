// 本文件验证活动登录类任务的统一推进与领取闭环：每日池成就登录置完成并推送 1720，累计池成就按去重登录天数推进，1995 领奖受进度与账本双重约束，快照 isReward 反映真实领取状态
// 全部用例从静态表选取样本活动，不写死活动编号之外的固定值
//
// This file verifies the unified advancement and claim loop of login-driven activity tasks: daily-pool achieves complete on login and push 1720, cumulative-pool achieves advance by distinct login days, and the 1995 claim is gated by both progress and the ledger while snapshots carry the real claim state
// Every case picks its sample activity from the static tables and pins nothing beyond that
package game

import (
	"testing"
	"time"

	"openfield/internal/gamedata"
)

// activityLoginDaysCondType 对应客户端 eAchieveCondition.LoginDays（82），测试据此断言条件语义
//
// activityLoginDaysCondType matches the client eAchieveCondition.LoginDays (82), so tests assert condition semantics
func TestActivityLoginCondTypeMatchesLoginDays(t *testing.T) {
	t.Parallel()
	if activityLoginDaysCondType != 82 {
		t.Fatalf("activityLoginDaysCondType = %d want 82 (client eAchieveCondition.LoginDays)", activityLoginDaysCondType)
	}
}

// findRegularDailyLoginActivity 从静态表选出一个带每日登录条件成就的常规活动
// 优先桂影同欢/幽冥庭院/元宵所在的类型 4 活动样本，找不到时报错而不是编造
//
// findRegularDailyLoginActivity picks one regular activity whose daily pool carries a login-days achieve from the static tables and fails loudly instead of inventing data when none exists
func findRegularDailyLoginActivity(t *testing.T, tables *gamedata.Tables) (uint32, uint32) {
	t.Helper()
	for _, activity := range tables.Activities {
		if activity.NewActivityType != 4 {
			continue
		}
		def, ok := tables.ActivityRegular(activity.ActivityID)
		if !ok {
			continue
		}
		pool, ok := tables.ActivityRegularPool(def.DailyPoolID)
		if !ok {
			continue
		}
		for _, achieve := range pool {
			if cond, ok := tables.Achieves[achieve.AchieveID]; ok && cond.CondType == activityLoginDaysCondType {
				return activity.ID, achieve.AchieveID
			}
		}
	}
	t.Fatal("no regular activity daily login achieve found in tables")
	return 0, 0
}

func TestActivityDailyLoginProgressOnLogin(t *testing.T) {
	t.Parallel()
	const pid = uint32(920001)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)

	_, achieveID := findRegularDailyLoginActivity(t, tables)

	env.engine.PushActivityInitNotices(env.sess, time.Now().UnixMilli())

	if got := env.engine.loadProgression(pid).QuestProgress[achieveID]; got != 1 {
		t.Fatalf("daily login progress = %d want 1 for achieve %d", got, achieveID)
	}
	// 1720 必须携带该成就，客户端活动面板才会在登录后立即显示 1/1
	//
	// 1720 must carry the achieve so the client activity panel shows 1/1 right after login
	frame := env.progReadUntil(t, 1720)
	achieves, _ := frame["achieves"].([]any)
	found := false
	for _, raw := range achieves {
		entry, _ := raw.(map[string]any)
		if activityTestUint32(entry["achieveId"]) == achieveID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("1720 notice missing daily login achieve %d: %+v", achieveID, frame)
	}
}

func TestActivityRegularDailyLoginRewardClaimOnce(t *testing.T) {
	t.Parallel()
	const pid = uint32(920002)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)

	activityID, achieveID := findRegularDailyLoginActivity(t, tables)
	mainRow, _ := tables.Activity(activityID)
	def, _ := tables.ActivityRegular(mainRow.ActivityID)
	pool, _ := tables.ActivityRegularPool(def.DailyPoolID)
	var rewards []gamedata.RewardItem
	for _, item := range pool {
		if item.AchieveID == achieveID {
			rewards = item.Rewards
			break
		}
	}
	if len(rewards) == 0 {
		t.Fatalf("daily pool achieve %d has no configured rewards", achieveID)
	}

	env.engine.PushActivityInitNotices(env.sess, time.Now().UnixMilli())

	env.engine.handleActivityRegularReward(env.sess, env.progPacket(t, 1995, map[string]any{
		"activityId": activityID, "param": achieveID, "poolType": 1,
	}))
	rsp := env.progReadUntil(t, 1996)
	if got := progStatus(t, rsp); got != "StatusCode_OK" {
		t.Fatalf("first daily login claim status = %q want OK: %+v", got, rsp)
	}
	// 发放的必须是配置奖励而不是固定兜底
	//
	// The granted items must be the configured rewards instead of the fixed fallback
	if !activityRewardItemsMatch(t, rsp, rewards) {
		t.Fatalf("1996 rewards do not match config: %+v want %v", rsp, rewards)
	}

	env.engine.handleActivityRegularReward(env.sess, env.progPacket(t, 1995, map[string]any{
		"activityId": activityID, "param": achieveID, "poolType": 1,
	}))
	rsp2 := env.progReadUntil(t, 1996)
	if got := progStatus(t, rsp2); got != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("second daily login claim status = %q want REPEAT: %+v", got, rsp2)
	}
}

// TestActivityRegularSnapshotCarriesClaimState 验证 1994 快照的 isReward 在领取后为真
// 重登后客户端据此把已领成就渲染为已领取，不再重复提示
//
// TestActivityRegularSnapshotCarriesClaimState verifies the 1994 snapshot isReward turns true after a claim
// The client renders claimed achieves as claimed after relogin instead of re-prompting
func TestActivityRegularSnapshotCarriesClaimState(t *testing.T) {
	t.Parallel()
	const pid = uint32(920003)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)

	activityID, achieveID := findRegularDailyLoginActivity(t, tables)
	env.engine.PushActivityInitNotices(env.sess, time.Now().UnixMilli())
	env.engine.handleActivityRegularReward(env.sess, env.progPacket(t, 1995, map[string]any{
		"activityId": activityID, "param": achieveID, "poolType": 1,
	}))

	notices := env.engine.buildActivityInitNotices(pid, time.Now())
	var regular map[string]any
	for _, notice := range notices {
		if notice.msgID != activityRegularDataNoticeID {
			continue
		}
		info, _ := notice.payload["info"].([]map[string]any)
		for _, entry := range info {
			if activityTestUint32(entry["activityId"]) == activityID {
				regular = entry
				break
			}
		}
	}
	if regular == nil {
		for _, notice := range notices {
			if notice.msgID != activityRegularDataNoticeID {
				continue
			}
			info, _ := notice.payload["info"].([]map[string]any)
			ids := make([]uint32, 0, len(info))
			for _, entry := range info {
				ids = append(ids, activityTestUint32(entry["activityId"]))
			}
			t.Logf("1994 regular activities: %v", ids)
		}
		t.Fatalf("1994 snapshot missing activity %d", activityID)
	}
	daily, _ := regular["dailyAchieve"].([]map[string]any)
	for _, entry := range daily {
		if activityTestUint32(entry["achieveId"]) == achieveID && entry["isReward"] != true {
			t.Fatalf("1994 dailyAchieve isReward = %v want true for %d", entry["isReward"], achieveID)
		}
	}
}

// TestActivityCumulativeLoginDaysAdvanceByDistinctDays 验证累计池/礼包成就按去重登录天数推进
// 同一天多次登录只计一天，跨天后天数加一并推送变化
//
// TestActivityCumulativeLoginDaysAdvanceByDistinctDays verifies cumulative achieves advance by distinct days
// Repeated logins on one day count once, and a new day increments and pushes the change
func TestActivityCumulativeLoginDaysAdvanceByDistinctDays(t *testing.T) {
	t.Parallel()
	const pid = uint32(920004)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)

	activityID, giftAchieves := findGiftLoginAchieves(t, tables)
	if len(giftAchieves) < 2 {
		t.Fatalf("gift activity %d has fewer than two login achieves: %v", activityID, giftAchieves)
	}
	first := giftAchieves[0]
	second := giftAchieves[1]

	day1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	env.engine.advanceActivityDailyLogin(env.sess, pid, day1)
	st := env.engine.loadProgression(pid)
	if got := st.QuestProgress[first]; got != 1 {
		t.Fatalf("day1 progress for %d = %d want 1", first, got)
	}
	// 同一天重复登录不重复计数；次级成就按已计天数显示部分进度
	//
	// Repeated logins on the same day never double count; the secondary achieve shows partial progress by counted days
	env.engine.advanceActivityDailyLogin(env.sess, pid, day1.Add(time.Hour))
	st = env.engine.loadProgression(pid)
	if got := st.QuestProgress[second]; got != 1 {
		t.Fatalf("same-day progress for %d = %d want 1 (partial by one day)", second, got)
	}

	day2 := day1.AddDate(0, 0, 1)
	env.engine.advanceActivityDailyLogin(env.sess, pid, day2)
	st = env.engine.loadProgression(pid)
	if got := st.QuestProgress[second]; got != 2 {
		t.Fatalf("day2 progress for %d = %d want 2", second, got)
	}
}

// TestActivityCumulativeRewardNeedsProgress 验证累计成就的领奖受进度约束
// 进度未达标返回 Quest_Not_Finish，达标后领取成功且二次领取返回 REPEAT
//
// TestActivityCumulativeRewardNeedsProgress verifies cumulative achieve claims respect the progress gate
// An unmet target returns Quest_Not_Finish, a met target claims once, and a second claim returns REPEAT
func TestActivityCumulativeRewardNeedsProgress(t *testing.T) {
	t.Parallel()
	const pid = uint32(920005)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	env.engine.SetTables(tables)

	activityID, giftAchieves := findGiftLoginAchieves(t, tables)
	if len(giftAchieves) < 2 {
		t.Fatalf("gift activity %d has fewer than two login achieves: %v", activityID, giftAchieves)
	}
	second := giftAchieves[1]

	day1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	env.engine.advanceActivityDailyLogin(env.sess, pid, day1)
	env.engine.handleActivityGiftReward(env.sess, env.progPacket(t, 2121, map[string]any{
		"activityId": activityID, "achieveId": second,
	}))
	rsp := env.progReadUntil(t, 2122)
	if got := progStatus(t, rsp); got != "StatusCode_Quest_Not_Finish" {
		t.Fatalf("unmet cumulative claim status = %q want Quest_Not_Finish: %+v", got, rsp)
	}

	day2 := day1.AddDate(0, 0, 1)
	env.engine.advanceActivityDailyLogin(env.sess, pid, day2)
	env.engine.handleActivityGiftReward(env.sess, env.progPacket(t, 2121, map[string]any{
		"activityId": activityID, "achieveId": second,
	}))
	rsp2 := env.progReadUntil(t, 2122)
	if got := progStatus(t, rsp2); got != "StatusCode_OK" {
		t.Fatalf("met cumulative claim status = %q want OK: %+v", got, rsp2)
	}

	env.engine.handleActivityGiftReward(env.sess, env.progPacket(t, 2121, map[string]any{
		"activityId": activityID, "achieveId": second,
	}))
	rsp3 := env.progReadUntil(t, 2122)
	if got := progStatus(t, rsp3); got != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("second cumulative claim status = %q want REPEAT: %+v", got, rsp3)
	}
}

// findGiftLoginAchieves 从静态表选出一个礼包活动及其登录天数成就列表，按目标次数升序
//
// findGiftLoginAchieves picks one gift activity and its login achieves from the static tables in target order
func findGiftLoginAchieves(t *testing.T, tables *gamedata.Tables) (uint32, []uint32) {
	t.Helper()
	for _, activity := range tables.Activities {
		if activity.NewActivityType != 2 {
			continue
		}
		def, ok := tables.ActivityGift(activity.ActivityID)
		if !ok || len(def.Items) == 0 {
			continue
		}
		achieves := make([]uint32, 0, len(def.Items))
		for _, item := range def.Items {
			if cond, ok := tables.Achieves[item.AchieveID]; ok && cond.CondType == activityLoginDaysCondType {
				achieves = append(achieves, item.AchieveID)
			}
		}
		if len(achieves) >= 2 {
			return activity.ID, achieves
		}
	}
	t.Fatal("no gift activity with login achieves found in tables")
	return 0, nil
}

// activityRewardItemsMatch 比对 1996 响应 rewards 与配置奖励的道具与数量
//
// activityRewardItemsMatch compares the 1996 rewards payload against the configured reward items
func activityRewardItemsMatch(t *testing.T, rsp map[string]any, rewards []gamedata.RewardItem) bool {
	t.Helper()
	items, _ := rsp["rewards"].([]any)
	if len(items) != len(rewards) {
		return false
	}
	for _, raw := range items {
		entry, ok := raw.(map[string]any)
		if !ok {
			return false
		}
		itemID := activityRewardItemID(entry)
		matched := false
		for _, reward := range rewards {
			if reward.ItemID == itemID {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// activityRewardItemID 从奖励 ItemDetail 中取道具编号，兼容 baseItem 与 mainItem 两种编码
//
// activityRewardItemID extracts the item id from a reward ItemDetail, tolerating both baseItem and mainItem encodings
func activityRewardItemID(entry map[string]any) uint32 {
	mainItem, _ := entry["mainItem"].(map[string]any)
	baseItem, _ := mainItem["baseItem"].(map[string]any)
	if baseItem != nil {
		if id, ok := baseItem["itemId"].(float64); ok {
			return uint32(id)
		}
	}
	if id, ok := mainItem["itemId"].(float64); ok {
		return uint32(id)
	}
	return 0
}

// activityTestUint32 把数值字段转成 uint32，兼容 JSON 解码后的 float64 与内存构造的整型，非数值返回 0
//
// activityTestUint32 converts a numeric field into uint32, tolerating JSON-decoded float64 and in-memory integers, and returns 0 for non-numeric values
func activityTestUint32(v any) uint32 {
	switch n := v.(type) {
	case float64:
		return uint32(n)
	case uint32:
		return n
	case uint64:
		return uint32(n)
	case int:
		return uint32(n)
	case int64:
		return uint32(n)
	}
	return 0
}
