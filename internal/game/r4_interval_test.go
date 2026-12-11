// 本文件覆盖间隙探索（INTERVAL）从调查发现、开始、立即完成、领奖到再次探索的完整闭环
// 断言依据真实 1832/1834/1836/1838/1840/1842/1844 描述符与 Explore.ExploreInterval 配置，测试数据仅用 example 通用占位
//
// This file covers the gap exploration (INTERVAL) loop from investigation discovery through start, quick finish, claim, and another round
// Assertions rely on the real 1832/1834/1836/1838/1840/1842/1844 descriptors and the Explore.ExploreInterval config, with generic example fixtures only
package game

import (
	"fmt"
	"sort"
	"strconv"
	"testing"
	"time"

	"openfield/internal/netx"
)

// intervalUint32 把严格解码后的 JSON 数字转成 uint32，缺失或类型不符时返回 0
//
// intervalUint32 converts a strictly decoded JSON number to uint32 and returns 0 when it is absent or mistyped
func intervalUint32(v any) uint32 {
	switch n := v.(type) {
	case float64:
		if n > 0 {
			return uint32(n)
		}
	case uint32:
		return n
	case int:
		if n > 0 {
			return uint32(n)
		}
	}
	return 0
}

// intervalInt64 把严格解码后的 JSON 数值或字符串转成 int64，缺省与非法值返回 0
// protojson 默认把 int64 输出成字符串，所以两种形式都要接受
//
// intervalInt64 converts a strictly decoded JSON number or string to int64 and returns 0 for absent or invalid values
// protojson emits int64 as a string by default, so both forms are accepted
func intervalInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case string:
		if parsed, err := strconv.ParseInt(n, 10, 64); err == nil {
			return parsed
		}
	case int64:
		return n
	}
	return 0
}

// intervalTestAreaIDs 返回配置里的调查点编号，升序排列后供先调查再发现间隙的用例使用
//
// intervalTestAreaIDs returns the configured investigation IDs in ascending order for the investigate-then-discover cases
func intervalTestAreaIDs(t *testing.T, e *Engine) []uint32 {
	t.Helper()
	rows, err := e.tables.LoadSheet("Explore", "ExploreArea")
	if err != nil || len(rows) == 0 {
		t.Skipf("Explore.ExploreArea config unavailable: %v", err)
	}
	ids := make([]int, 0, len(rows))
	for id := range rows {
		if id > 0 {
			ids = append(ids, int(id))
		}
	}
	sort.Ints(ids)
	out := make([]uint32, 0, len(ids))
	for _, id := range ids {
		out = append(out, uint32(id))
	}
	return out
}

// intervalTestItems 读取背包里指定道具的数量
//
// intervalTestItems reads the owned count of one item from the inventory
func intervalTestItems(e *Engine, pid, itemID uint32) int64 {
	e.invMu.Lock()
	defer e.invMu.Unlock()
	return e.loadInventory(pid)[itemID]
}

// intervalTestInvestigate 走完一次调查派遣的开始、立即完成与领奖，返回 1826 响应
//
// intervalTestInvestigate runs one investigation through start, quick finish, and reward and returns the 1826 response
func intervalTestInvestigate(t *testing.T, env *socialPetEnv, c *gomokuClient, eid uint32) map[string]any {
	t.Helper()
	req := map[string]any{"exploreId": eid, "isActivity": false}
	start := captureFrame(t, env, c, 1822, 1821, req, func(pkt netx.Packet) {
		env.engine.handleExploreStart(c.sess, pkt)
	})
	expectStatus(t, start, "StatusCode_OK")
	quick := captureFrame(t, env, c, 1824, 1823, req, func(pkt netx.Packet) {
		env.engine.handleExploreQuickFinish(c.sess, pkt)
	})
	expectStatus(t, quick, "StatusCode_OK")
	return captureFrame(t, env, c, 1826, 1825, req, func(pkt netx.Packet) {
		env.engine.handleExploreReward(c.sess, pkt)
	})
}

// TestIntervalDiscoverStartQuickClaimLoop 验证调查发现间隙、开始、立即完成、领奖与再次探索的完整闭环
// 首测断言无间隙时 1844 回 0，发现后回真实配置编号，领奖后回到无间隙并可在下一次调查发现新间隙
//
// TestIntervalDiscoverStartQuickClaimLoop verifies the full loop of discovering, starting, quick finishing, claiming, and investigating again
// The first checks require a zero intervalId with no gap, a real configured ID after discovery, and a fresh discoverable gap after the claim
func TestIntervalDiscoverStartQuickClaimLoop(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine

	areas := intervalTestAreaIDs(t, e)
	if len(areas) < 2 {
		t.Skip("ExploreArea config needs at least two rows for the repeat loop")
	}

	// 尚未发现间隙时 1844 回 intervalId 0 且不带 interval，客户端据此收起面板而不是渲染预制体默认文案
	//
	// With no discovered gap the 1844 snapshot reports intervalId 0 without an interval, so the client hides the panel instead of rendering prefab defaults
	snap := captureFrame(t, env, me, 1844, 1843, map[string]any{}, func(pkt netx.Packet) {
		e.handleSelfIntervalInit(me.sess, pkt)
	})
	expectStatus(t, snap, "StatusCode_OK")
	if got := intervalUint32(snap["intervalId"]); got != 0 {
		t.Fatalf("1844 without a gap must report intervalId 0: %v", snap)
	}
	if _, present := snap["interval"]; present {
		t.Fatalf("1844 without a gap must omit interval: %v", snap)
	}
	if isStart, _ := snap["isStart"].(bool); isStart {
		t.Fatalf("1844 without a gap must report isStart false: %v", snap)
	}

	// 调查结算按配置发现间隙，1826 的 intervalId 必须是配置表里真实存在的编号
	//
	// A settled investigation discovers a configured gap, and 1826 must report an ID that really exists in the config
	rsp := intervalTestInvestigate(t, env, me, areas[0])
	expectStatus(t, rsp, "StatusCode_OK")
	discovered := intervalUint32(rsp["intervalId"])
	cfg, ok := e.intervalConfigByID(discovered)
	if !ok {
		t.Fatalf("1826 must report a configured interval id, got %v", rsp)
	}

	// 发现态的 1844 用 endTime 承载发现时间，interval 带真实成员数组
	//
	// The discovery snapshot carries the discovery time in endTime and a real member array in interval
	snap = captureFrame(t, env, me, 1844, 1843, map[string]any{}, func(pkt netx.Packet) {
		e.handleSelfIntervalInit(me.sess, pkt)
	})
	expectStatus(t, snap, "StatusCode_OK")
	if got := intervalUint32(snap["intervalId"]); got != cfg.ID {
		t.Fatalf("1844 must report the discovered interval %d: %v", cfg.ID, snap)
	}
	if isStart, _ := snap["isStart"].(bool); isStart {
		t.Fatalf("a discovered gap must not report isStart true: %v", snap)
	}
	info, ok := snap["interval"].(map[string]any)
	if !ok {
		t.Fatalf("1844 must carry the interval snapshot: %v", snap)
	}
	createTime := intervalInt64(info["createTime"])
	if createTime <= 0 {
		t.Fatalf("interval createTime must be a real discovery time: %v", info)
	}
	if endTime := intervalInt64(snap["endTime"]); endTime != createTime {
		t.Fatalf("discovery endTime must equal the discovery time %d, got %d", createTime, endTime)
	}
	// protojson 在 EmitUnpopulated 关闭时省略空 repeated 字段，未加入时 member 缺失或为空数组都视为正确
	//
	// protojson omits empty repeated fields when EmitUnpopulated is off, so a missing or empty member array is both correct
	if members, present := info["member"]; present {
		list, ok := members.([]any)
		if !ok || len(list) != 0 {
			t.Fatalf("an unjoined gap must not carry members: %v", info)
		}
	}

	// 开始间隙按配置扣一件体力，结束时间由服务端按配置时长计算
	//
	// Starting the gap charges one configured vitality item and the server derives the deadline from the configured duration
	_, _, _ = e.GrantItem(me.pid, cfg.NeedItemID, 3)
	beforeStart := intervalTestItems(e, me.pid, cfg.NeedItemID)
	start := captureFrame(t, env, me, 1834, 1833, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalStart(me.sess, pkt)
	})
	expectStatus(t, start, "StatusCode_OK")
	if got := intervalUint32(start["exploreId"]); got != cfg.ID {
		t.Fatalf("1834 must echo the started interval %d: %v", cfg.ID, start)
	}
	if after := intervalTestItems(e, me.pid, cfg.NeedItemID); after != beforeStart-1 {
		t.Fatalf("starting must charge one item %d, before=%d after=%d", cfg.NeedItemID, beforeStart, after)
	}
	deadline := intervalInt64(start["finishTime"])
	wantDeadline := time.Now().UnixMilli() + cfg.TimeSec*1000
	if deadline < wantDeadline-60000 || deadline > wantDeadline+60000 {
		t.Fatalf("1834 deadline %d must follow the configured %ds duration", deadline, cfg.TimeSec)
	}

	// 未到结束时间时领奖按未完成拒绝
	//
	// Claiming before the deadline is rejected as unfinished
	claim := captureFrame(t, env, me, 1840, 1839, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalReward(me.sess, pkt)
	})
	expectStatus(t, claim, "StatusCode_INTERVAL_NOT_FINISH")

	// 星石不足时立即完成按材料不足拒绝，且不改动结束时间
	//
	// Quick finish with too few star stones is rejected as insufficient material and leaves the deadline untouched
	if cfg.QuickNeedItem != 0 && cfg.QuickNeedItemCount > 0 {
		e.invMu.Lock()
		inv := e.loadInventory(me.pid)
		if inv[cfg.QuickNeedItem] > 0 {
			delete(inv, cfg.QuickNeedItem)
			_ = e.saveInventory(me.pid, inv)
		}
		e.invMu.Unlock()
		short := captureFrame(t, env, me, 1838, 1837, map[string]any{}, func(pkt netx.Packet) {
			e.handleIntervalQuick(me.sess, pkt)
		})
		expectStatus(t, short, "StatusCode_ITEM_NOT_ENOUGH")
	}

	// 扣够星石后立即完成把结束时间压到当前时刻
	//
	// With enough star stones the quick finish pulls the deadline to now
	_, _, _ = e.GrantItem(me.pid, cfg.QuickNeedItem, cfg.QuickNeedItemCount*2)
	beforeQuick := intervalTestItems(e, me.pid, cfg.QuickNeedItem)
	quick := captureFrame(t, env, me, 1838, 1837, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalQuick(me.sess, pkt)
	})
	expectStatus(t, quick, "StatusCode_OK")
	if got := intervalInt64(quick["finishTime"]); got > time.Now().UnixMilli() {
		t.Fatalf("quick finish must pull the deadline to now, got %d", got)
	}
	if after := intervalTestItems(e, me.pid, cfg.QuickNeedItem); after != beforeQuick-cfg.QuickNeedItemCount {
		t.Fatalf("quick finish must charge %d star stones, before=%d after=%d", cfg.QuickNeedItemCount, beforeQuick, after)
	}

	// 已到期的间隙再次立即完成不再扣费，只回当前结束时间
	//
	// A finished gap answers another quick finish with the same deadline and charges nothing
	againQuick := captureFrame(t, env, me, 1838, 1837, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalQuick(me.sess, pkt)
	})
	expectStatus(t, againQuick, "StatusCode_OK")
	if after := intervalTestItems(e, me.pid, cfg.QuickNeedItem); after != beforeQuick-cfg.QuickNeedItemCount {
		t.Fatalf("a finished gap must not charge again, got %d", after)
	}

	// 首次领奖成功并按源调查点配置发奖，重复领奖回探索不存在而不是重复领奖
	//
	// The first claim succeeds and pays the source investigation config reward, while a replay reports a missing gap instead of a repeat claim
	claim = captureFrame(t, env, me, 1840, 1839, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalReward(me.sess, pkt)
	})
	expectStatus(t, claim, "StatusCode_OK")
	if got := intervalUint32(claim["exploreId"]); got != cfg.ID {
		t.Fatalf("1840 must echo the claimed interval %d: %v", cfg.ID, claim)
	}
	rewards, ok := claim["rewards"].([]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("1840 must carry the configured rewards of the source investigation: %v", claim)
	}
	st := captureFrame(t, env, me, 1844, 1843, map[string]any{}, func(pkt netx.Packet) {
		e.handleSelfIntervalInit(me.sess, pkt)
	})
	if got := intervalUint32(st["intervalId"]); got != 0 {
		t.Fatalf("a claimed gap must return to the no-gap state: %v", st)
	}
	replay := captureFrame(t, env, me, 1840, 1839, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalReward(me.sess, pkt)
	})
	expectStatus(t, replay, "StatusCode_INTERVAL_NOT_EXISTS")

	// 再次调查发现下一档配置间隙，证明同一玩法可以反复探索
	//
	// Another investigation discovers the next configured gap, proving the gameplay repeats
	next := intervalTestInvestigate(t, env, me, areas[1])
	expectStatus(t, next, "StatusCode_OK")
	nextID := intervalUint32(next["intervalId"])
	nextCfg, ok := e.intervalConfigByID(nextID)
	if !ok {
		t.Fatalf("the repeat discovery must report a configured interval id, got %v", next)
	}
	startAgain := captureFrame(t, env, me, 1834, 1833, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalStart(me.sess, pkt)
	})
	expectStatus(t, startAgain, "StatusCode_OK")
	if got := intervalUint32(startAgain["exploreId"]); got != nextCfg.ID {
		t.Fatalf("the repeat round must start the newly discovered interval %d: %v", nextCfg.ID, startAgain)
	}
}

// TestIntervalFriendJoinAndMemberClaim 验证好友加入间隙缩短房主结束时间、1842 列出好友与已加入间隙、成员领奖各领一次
//
// TestIntervalFriendJoinAndMemberClaim verifies a friend join shortens the owner deadline, 1842 lists friend and joined gaps, and each member claims once
func TestIntervalFriendJoinAndMemberClaim(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	owner := env.addPetClient(t, 1001)
	friend := env.addPetClient(t, 2002)
	e := env.engine

	// 直接写入双向好友关系，好友接口本身由社交用例覆盖
	//
	// The friendship is written directly because the friend routes have their own coverage
	e.invMu.Lock()
	ownerSt := e.loadSocialExt(owner.pid)
	ownerSt.Friends[friend.pid] = true
	e.saveSocialExt(owner.pid, ownerSt)
	friendSt := e.loadSocialExt(friend.pid)
	friendSt.Friends[owner.pid] = true
	e.saveSocialExt(friend.pid, friendSt)
	e.invMu.Unlock()

	areas := intervalTestAreaIDs(t, e)
	rsp := intervalTestInvestigate(t, env, owner, areas[0])
	expectStatus(t, rsp, "StatusCode_OK")
	cfg, ok := e.intervalConfigByID(intervalUint32(rsp["intervalId"]))
	if !ok {
		t.Fatalf("owner discovery must report a configured interval id: %v", rsp)
	}
	_, _, _ = e.GrantItem(owner.pid, cfg.NeedItemID, 2)
	_, _, _ = e.GrantItem(owner.pid, cfg.QuickNeedItem, cfg.QuickNeedItemCount*2)
	start := captureFrame(t, env, owner, 1834, 1833, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalStart(owner.sess, pkt)
	})
	expectStatus(t, start, "StatusCode_OK")
	ownerDeadline := intervalInt64(start["finishTime"])

	// 好友按「编号:发现时间」加入，结束时间按全局配置缩短
	//
	// The friend joins with the ID:discovery-time parameter and the deadline shortens by the global config
	e.invMu.Lock()
	createTime := e.loadWorldState(owner.pid).Interval.CreateTime
	e.invMu.Unlock()
	join := captureFrame(t, env, friend, 1836, 1835, map[string]any{
		"friendId":      owner.pid,
		"intervalParam": fmt.Sprintf("%d:%d", cfg.ID, createTime),
	}, func(pkt netx.Packet) {
		e.handleIntervalJoin(friend.sess, pkt)
	})
	expectStatus(t, join, "StatusCode_OK")
	if got := intervalUint32(join["exploreId"]); got != cfg.ID {
		t.Fatalf("1836 must echo the joined interval %d: %v", cfg.ID, join)
	}
	joinedDeadline := intervalInt64(join["finishTime"])
	if joinedDeadline >= ownerDeadline {
		t.Fatalf("a friend join must shorten the deadline: owner=%d joined=%d", ownerDeadline, joinedDeadline)
	}
	e.invMu.Lock()
	afterJoin := e.loadWorldState(owner.pid).Interval
	e.invMu.Unlock()
	if afterJoin.intervalMemberIndex(friend.pid) < 0 {
		t.Fatalf("the joiner must be recorded in the owner member list: %+v", afterJoin)
	}

	// 1842 同时列出进行中的好友间隙与本人已加入且未领奖的间隙
	//
	// The 1842 snapshot lists both the running friend gap and the joined gap still owed to the player
	friendView := captureFrame(t, env, friend, 1842, 1841, map[string]any{}, func(pkt netx.Packet) {
		e.handleFriendIntervalInit(friend.sess, pkt)
	})
	expectStatus(t, friendView, "StatusCode_OK")
	friendInfos, ok := friendView["friendInfos"].([]any)
	if !ok || len(friendInfos) != 1 {
		t.Fatalf("1842 must list the running friend gap: %v", friendView)
	}
	joinInfos, ok := friendView["joinInfos"].([]any)
	if !ok || len(joinInfos) != 1 {
		t.Fatalf("1842 must list the joined gap: %v", friendView)
	}
	joinedInfo := joinInfos[0].(map[string]any)
	if got := intervalUint32(joinedInfo["playerId"]); got != owner.pid {
		t.Fatalf("joinInfos must point at the owner %d: %v", owner.pid, joinedInfo)
	}

	// 房主立即完成并领奖，记录转入最近完成槽位供成员领取
	//
	// The owner quick finishes and claims, and the record moves to the last-completed slot for the members
	quick := captureFrame(t, env, owner, 1838, 1837, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalQuick(owner.sess, pkt)
	})
	expectStatus(t, quick, "StatusCode_OK")
	ownerClaim := captureFrame(t, env, owner, 1840, 1839, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalReward(owner.sess, pkt)
	})
	expectStatus(t, ownerClaim, "StatusCode_OK")

	// 成员按 friendId 指向房主领自己那份奖励，第二次领取被成员标记拒绝
	//
	// The member claims their own share with friendId pointing at the owner, and a second claim is rejected by the member flag
	memberClaim := captureFrame(t, env, friend, 1840, 1839, map[string]any{"friendId": owner.pid}, func(pkt netx.Packet) {
		e.handleIntervalReward(friend.sess, pkt)
	})
	expectStatus(t, memberClaim, "StatusCode_OK")
	memberRewards, ok := memberClaim["rewards"].([]any)
	if !ok || len(memberRewards) == 0 {
		t.Fatalf("a member claim must carry the configured rewards: %v", memberClaim)
	}
	memberReplay := captureFrame(t, env, friend, 1840, 1839, map[string]any{"friendId": owner.pid}, func(pkt netx.Packet) {
		e.handleIntervalReward(friend.sess, pkt)
	})
	expectStatus(t, memberReplay, "StatusCode_Interval_Reward_Is_Get")

	// 成员领完后 joinInfos 清空，好友间隙记录不再出现
	//
	// Once the member claimed, joinInfos becomes empty and the friend gap no longer appears
	friendView = captureFrame(t, env, friend, 1842, 1841, map[string]any{}, func(pkt netx.Packet) {
		e.handleFriendIntervalInit(friend.sess, pkt)
	})
	// 空 repeated 字段在 protojson 里会被省略，缺失与空数组都表示已无待领记录
	//
	// Empty repeated fields are omitted by protojson, so an absent field and an empty array both mean nothing is owed
	if infos, present := friendView["joinInfos"]; present {
		list, ok := infos.([]any)
		if !ok || len(list) != 0 {
			t.Fatalf("a claimed member gap must leave joinInfos empty: %v", friendView)
		}
	}
}

// TestIntervalExpiredDiscoveryIsCleared 验证过期的发现态间隙会被清理，后续调查仍能发现新的间隙
//
// TestIntervalExpiredDiscoveryIsCleared verifies an expired discovered gap is cleared so later investigations still discover a new one
func TestIntervalExpiredDiscoveryIsCleared(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine

	areas := intervalTestAreaIDs(t, e)
	if len(areas) < 2 {
		t.Skip("ExploreArea config needs at least two rows for the expired discovery case")
	}
	first := intervalTestInvestigate(t, env, me, areas[0])
	expectStatus(t, first, "StatusCode_OK")
	if _, ok := e.intervalConfigByID(intervalUint32(first["intervalId"])); !ok {
		t.Fatalf("the first investigation must discover a configured gap: %v", first)
	}

	// 把发现出来的间隙改成已过期，模拟玩家放了很久没有开始
	//
	// The discovered gap is moved past its retention deadline to simulate a player who never started it
	e.invMu.Lock()
	ws := e.loadWorldState(me.pid)
	ws.Interval.ExpireTime = time.Now().Add(-time.Minute).UnixMilli()
	e.saveWorldState(me.pid, ws)
	e.invMu.Unlock()

	// 过期后发现态不再出现在 1844 里，面板回到无间隙状态
	//
	// After expiry the snapshot no longer reports the discovery and the panel returns to the no-gap state
	snap := captureFrame(t, env, me, 1844, 1843, map[string]any{}, func(pkt netx.Packet) {
		e.handleSelfIntervalInit(me.sess, pkt)
	})
	expectStatus(t, snap, "StatusCode_OK")
	if got := intervalUint32(snap["intervalId"]); got != 0 {
		t.Fatalf("an expired discovery must be cleared from 1844: %v", snap)
	}

	// 再调查一次仍能发现配置间隙，说明过期记录没有卡住发现流程
	//
	// Another investigation still discovers a configured gap, so the expired record does not block the discovery flow
	second := intervalTestInvestigate(t, env, me, areas[1])
	expectStatus(t, second, "StatusCode_OK")
	if _, ok := e.intervalConfigByID(intervalUint32(second["intervalId"])); !ok {
		t.Fatalf("a later investigation must still discover a configured gap: %v", second)
	}
}

// TestIntervalRejectsNonFriendParticipation 验证陌生人既不能加入我的间隙，也不能以我的编号领奖
//
// TestIntervalRejectsNonFriendParticipation verifies a stranger can neither join my gap nor claim with my ID
func TestIntervalRejectsNonFriendParticipation(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	stranger := env.addPetClient(t, 2002)
	e := env.engine

	areas := intervalTestAreaIDs(t, e)
	rsp := intervalTestInvestigate(t, env, me, areas[0])
	expectStatus(t, rsp, "StatusCode_OK")
	cfg, ok := e.intervalConfigByID(intervalUint32(rsp["intervalId"]))
	if !ok {
		t.Fatalf("the owner must discover a configured gap: %v", rsp)
	}
	_, _, _ = e.GrantItem(me.pid, cfg.NeedItemID, 2)
	start := captureFrame(t, env, me, 1834, 1833, map[string]any{}, func(pkt netx.Packet) {
		e.handleIntervalStart(me.sess, pkt)
	})
	expectStatus(t, start, "StatusCode_OK")

	// 陌生人加入按非法请求拒绝，间隙成员表保持为空
	//
	// A stranger join is rejected as a bad request and the member list stays empty
	join := captureFrame(t, env, stranger, 1836, 1835, map[string]any{"friendId": me.pid}, func(pkt netx.Packet) {
		e.handleIntervalJoin(stranger.sess, pkt)
	})
	expectStatus(t, join, "StatusCode_BAD_REQ")
	e.invMu.Lock()
	members := len(e.loadWorldState(me.pid).Interval.Members)
	e.invMu.Unlock()
	if members != 0 {
		t.Fatalf("a rejected stranger join must not append members, got %d", members)
	}

	// 陌生人按我的编号领奖同样按不存在拒绝
	//
	// A stranger claim with my ID is rejected as a missing gap
	claim := captureFrame(t, env, stranger, 1840, 1839, map[string]any{"friendId": me.pid}, func(pkt netx.Packet) {
		e.handleIntervalReward(stranger.sess, pkt)
	})
	expectStatus(t, claim, "StatusCode_INTERVAL_NOT_EXISTS")
}
