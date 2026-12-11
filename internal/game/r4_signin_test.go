// 本文件验证签到奖励格数、真实奖励发货、位掩码幂等与第 31 天符号位
// 测试使用 example 玩家与合成静态表，并通过真实 descriptor 往返验证 1985/1986/1984
//
// This file verifies sign-in reward-slot counts, configured grants, mask idempotency, and the day-31 sign bit
// It uses an example player with synthetic static tables and real descriptor round trips for 1985/1986/1984
package game

import (
	"strconv"
	"testing"
	"time"

	"openfield/internal/gamedata"
)

// r4SignInTables 构造三天签到与独立第 31 天配置，道具编号均为通用示例值
//
// r4SignInTables builds three-day and separate day-31 sign-in configs with generic example item IDs
func r4SignInTables() *gamedata.Tables {
	tables := gamedata.Empty()
	tables.Activities[1] = gamedata.ActivityDef{ID: 1, ActivityID: 2, NewActivityType: 1}
	tables.ActivitySigns[2] = gamedata.ActivitySignDef{ID: 2, Items: []gamedata.ActivitySignDayDef{
		{Day: 1, Rewards: []gamedata.RewardItem{{ItemID: 10, Count: 2}, {ItemID: 11, Count: 3}}},
		{Day: 2, Rewards: []gamedata.RewardItem{{ItemID: 12, Count: 4}}},
		{Day: 3, Rewards: []gamedata.RewardItem{{ItemID: 13, Count: 5}}},
	}}
	tables.Activities[3] = gamedata.ActivityDef{ID: 3, ActivityID: 4, NewActivityType: 1}
	items := make([]gamedata.ActivitySignDayDef, 31)
	for i := range items {
		items[i] = gamedata.ActivitySignDayDef{Day: uint32(i + 1), Rewards: []gamedata.RewardItem{{ItemID: 14, Count: 1}}}
	}
	tables.ActivitySigns[4] = gamedata.ActivitySignDef{ID: 4, Items: items}
	tables.Activities[5] = gamedata.ActivityDef{ID: 5, ActivityID: 2, NewActivityType: 0}
	tables.Activities[6] = gamedata.ActivityDef{ID: 6, ActivityID: 2, NewActivityType: 1}
	return tables
}

// r4SignInClaim 发送一次严格编码的签到请求并读取 1986 响应
//
// r4SignInClaim sends one strictly encoded sign-in request and reads its 1986 response
func r4SignInClaim(t *testing.T, env *progTestEnv, activityID, day uint32) map[string]any {
	t.Helper()
	pkt := env.progPacket(t, 1985, map[string]any{"activityId": activityID, "day": day})
	env.engine.handleActivitySignIn(env.sess, pkt)
	return env.progReadUntil(t, 1986)
}

// r4Uint32Field 将 descriptor JSON 中的数字或字符串统一转换为 uint32
//
// r4Uint32Field normalizes numeric or string descriptor JSON values to uint32
func r4Uint32Field(t *testing.T, fields map[string]any, key string) uint32 {
	t.Helper()
	if value, ok := fields[key].(string); ok {
		parsed, err := strconv.ParseUint(value, 10, 32)
		if err == nil {
			return uint32(parsed)
		}
	}
	return readUint32Field(fields, key)
}

// r4RewardDetail 读取奖励列表中的单个 ItemDetail 并返回道具编号与数量
//
// r4RewardDetail reads one ItemDetail from the reward list and returns its item ID and count
func r4RewardDetail(t *testing.T, rewards []any, index int) (uint32, int64) {
	t.Helper()
	detail, ok := rewards[index].(map[string]any)
	if !ok {
		t.Fatalf("reward %d is not an object: %+v", index, rewards)
	}
	main, ok := detail["mainItem"].(map[string]any)
	if !ok {
		t.Fatalf("reward %d has no mainItem: %+v", index, detail)
	}
	base, ok := main["baseItem"].(map[string]any)
	if !ok {
		t.Fatalf("reward %d has no baseItem: %+v", index, main)
	}
	return r4Uint32Field(t, base, "itemId"), int64(r4Uint32Field(t, base, "num"))
}

// TestActivitySignInUsesConfiguredRewardsAndMask 验证真实奖励、掩码持久化、状态通知与越界拒绝
//
// TestActivitySignInUsesConfiguredRewardsAndMask verifies configured grants, persisted masks, state notices, and range rejection
func TestActivitySignInUsesConfiguredRewardsAndMask(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1001)
	env.engine.SetTables(r4SignInTables())

	rsp := r4SignInClaim(t, env, 1, 1)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("day-one status = %q, want OK", progStatus(t, rsp))
	}
	if got := r4Uint32Field(t, rsp, "rewardId"); got != 2 {
		t.Fatalf("day-one rewardId = %d, want 2", got)
	}
	rewards, ok := rsp["rewards"].([]any)
	if !ok || len(rewards) != 2 {
		t.Fatalf("day-one rewards = %+v, want two configured items", rsp["rewards"])
	}
	if itemID, count := r4RewardDetail(t, rewards, 0); itemID != 10 || count != 2 {
		t.Fatalf("first reward = item %d count %d, want item 10 count 2", itemID, count)
	}
	if itemID, count := r4RewardDetail(t, rewards, 1); itemID != 11 || count != 3 {
		t.Fatalf("second reward = item %d count %d, want item 11 count 3", itemID, count)
	}
	inv := env.engine.loadInventory(1001)
	if inv[10] != 2 || inv[11] != 3 {
		t.Fatalf("inventory after day one = %+v, want items 10 and 11 granted", inv)
	}

	notice := env.progReadUntil(t, 1984)
	if progStatus(t, notice) != "StatusCode_OK" {
		t.Fatalf("1984 status = %q, want OK", progStatus(t, notice))
	}
	info, ok := notice["info"].([]any)
	if !ok || len(info) != 1 {
		t.Fatalf("1984 info = %+v, want one activity", notice["info"])
	}
	entry := info[0].(map[string]any)
	if got := r4Uint32Field(t, entry, "activityId"); got != 1 {
		t.Fatalf("1984 activityId = %d, want 1", got)
	}
	if got := r4Uint32Field(t, entry, "loginDay"); got != 3 {
		t.Fatalf("1984 loginDay = %d, want total day count 3", got)
	}
	if got := r4Uint32Field(t, entry, "rewardId"); got != 2 {
		t.Fatalf("1984 rewardId = %d, want 2", got)
	}

	replay := r4SignInClaim(t, env, 1, 1)
	if progStatus(t, replay) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replay status = %q, want REPEAT_GET_REWARD", progStatus(t, replay))
	}
	if got := r4Uint32Field(t, replay, "rewardId"); got != 2 {
		t.Fatalf("replay rewardId = %d, want 2", got)
	}

	second := r4SignInClaim(t, env, 1, 2)
	if progStatus(t, second) != "StatusCode_OK" {
		t.Fatalf("day-two status = %q, want OK", progStatus(t, second))
	}
	if got := r4Uint32Field(t, second, "rewardId"); got != 6 {
		t.Fatalf("day-two rewardId = %d, want 6", got)
	}
	if got := env.engine.loadInventory(1001)[12]; got != 4 {
		t.Fatalf("day-two inventory item 12 = %d, want 4", got)
	}
	if got := env.engine.ActivitySignRewardMask(1001, 2); got != 6 {
		t.Fatalf("ActivitySignRewardMask = %d, want 6", got)
	}
	if got := env.engine.ActivitySignRewardMask(0, 1); got != 0 {
		t.Fatalf("ActivitySignRewardMask for zero player = %d, want 0", got)
	}
	_ = env.progReadUntil(t, 1984)

	for _, tc := range []struct {
		name       string
		activityID uint32
		day        uint32
		want       string
	}{
		{name: "zero day", activityID: 1, day: 0, want: "StatusCode_BAD_REQ"},
		{name: "mask overflow", activityID: 1, day: 32, want: "StatusCode_BAD_REQ"},
		{name: "past total days", activityID: 1, day: 4, want: "StatusCode_Activity_Close"},
		{name: "unknown activity", activityID: 99, day: 1, want: "StatusCode_CFG_NOT_FOUND"},
		{name: "wrong activity type", activityID: 5, day: 1, want: "StatusCode_CFG_NOT_FOUND"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := progStatus(t, r4SignInClaim(t, env, tc.activityID, tc.day)); got != tc.want {
				t.Fatalf("status = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestActivitySignInDay31UsesHighMaskBit 验证第 31 天使用 uint32 符号位且回包保持正数
//
// TestActivitySignInDay31UsesHighMaskBit verifies that day 31 uses the uint32 sign bit and round-trips as an unsigned value
func TestActivitySignInDay31UsesHighMaskBit(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1002)
	env.engine.SetTables(r4SignInTables())

	rsp := r4SignInClaim(t, env, 3, 31)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("day-31 status = %q, want OK", progStatus(t, rsp))
	}
	if got := r4Uint32Field(t, rsp, "rewardId"); got != uint32(1)<<31 {
		t.Fatalf("day-31 rewardId = %d, want %d", got, uint32(1)<<31)
	}
	if got := env.engine.loadProgression(1002).ActivitySignRewards[4]; got != uint32(1)<<31 {
		t.Fatalf("persisted day-31 mask = %d, want %d", got, uint32(1)<<31)
	}
	if got := env.engine.loadInventory(1002)[14]; got != 1 {
		t.Fatalf("day-31 inventory item 14 = %d, want 1", got)
	}
	_ = env.progReadUntil(t, 1984)
}

// TestActivitySignTotalDaysUsesRenderedItemCount 验证总天数取客户端渲染的列表长度而非最大天序号
//
// TestActivitySignTotalDaysUsesRenderedItemCount verifies that total days use the rendered list length rather than the maximum day value
func TestActivitySignTotalDaysUsesRenderedItemCount(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1003)
	tables := gamedata.Empty()
	activity := gamedata.ActivityDef{ID: 1, ActivityID: 2, NewActivityType: 1}
	tables.Activities[activity.ID] = activity
	tables.ActivitySigns[2] = gamedata.ActivitySignDef{ID: 2, Items: []gamedata.ActivitySignDayDef{
		{Day: 1, Rewards: []gamedata.RewardItem{{ItemID: 10, Count: 1}}},
		{Day: 2, Rewards: []gamedata.RewardItem{{ItemID: 10, Count: 1}}},
		{Day: 4, Rewards: []gamedata.RewardItem{{ItemID: 10, Count: 1}}},
	}}
	env.engine.SetTables(tables)
	if got := env.engine.ActivitySignTotalDays(&activity); got != 3 {
		t.Fatalf("ActivitySignTotalDays = %d, want rendered item count 3", got)
	}
	if got := env.engine.ActivitySignTotalDays(nil); got != 0 {
		t.Fatalf("ActivitySignTotalDays(nil) = %d, want 0", got)
	}
}

// TestActivitySignInUsesServerIndependentTotalDays 验证总天数不依赖当前时间或活动开放窗口
//
// TestActivitySignInUsesServerIndependentTotalDays verifies that total days do not depend on the current time or activity window
func TestActivitySignInUsesServerIndependentTotalDays(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1004)
	tables := r4SignInTables()
	activity := tables.Activities[1]
	activity.OpeningTime = "2000-01-01 00:00:00"
	activity.ClosingTime = "2000-01-02 00:00:00"
	tables.Activities[1] = activity
	env.engine.SetTables(tables)
	if got := env.engine.ActivitySignTotalDays(&activity); got != 3 {
		t.Fatalf("ActivitySignTotalDays at %s = %d, want 3", time.Now().Format(time.RFC3339), got)
	}
}

// TestActivitySignInSharesMaskAcrossMainActivities 验证同一子配置的多个主活动共享领取掩码
//
// TestActivitySignInSharesMaskAcrossMainActivities verifies that main activities sharing one sub-config share the claim mask
func TestActivitySignInSharesMaskAcrossMainActivities(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1005)
	env.engine.SetTables(r4SignInTables())

	first := r4SignInClaim(t, env, 1, 1)
	if progStatus(t, first) != "StatusCode_OK" {
		t.Fatalf("first activity status = %q, want OK", progStatus(t, first))
	}
	_ = env.progReadUntil(t, 1984)
	before := env.engine.loadInventory(1005)

	duplicate := r4SignInClaim(t, env, 6, 1)
	if progStatus(t, duplicate) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("shared-config replay status = %q, want REPEAT_GET_REWARD", progStatus(t, duplicate))
	}
	if got := r4Uint32Field(t, duplicate, "rewardId"); got != 2 {
		t.Fatalf("shared-config replay rewardId = %d, want 2", got)
	}
	after := env.engine.loadInventory(1005)
	if after[10] != before[10] || after[11] != before[11] {
		t.Fatalf("shared-config replay changed inventory: before=%+v after=%+v", before, after)
	}
	if got := env.engine.ActivitySignRewardMask(1005, 2); got != 2 {
		t.Fatalf("shared sub-config mask = %d, want 2", got)
	}
}
