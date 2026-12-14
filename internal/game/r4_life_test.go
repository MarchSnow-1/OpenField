// 本文件对生活技能图鉴成就执行协议级回归测试，覆盖成就计数来源、奖励池展开、重复领取、配置缺失与职业隔离
// 全部回包按真实 descriptor 以 DiscardUnknown:false 严格解码，测试使用临时 SQLite 库与 example 通用占位账号
//
// This file runs protocol-level regression tests for life pictorial-book achievements, covering count source, reward expansion, replay, missing config, and profession isolation
// Every reply is decoded strictly with DiscardUnknown false against the real descriptor, using a temporary SQLite store and generic example fixtures
package game

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
)

// r4LifeHarness 聚合生活技能测试所需的引擎、会话、静态表与 example 玩家
//
// r4LifeHarness groups the engine, session, static tables, and example player used by life tests
type r4LifeHarness struct {
	h      *worldTestHarness
	peer   *worldTestPeer
	tables *gamedata.Tables
	pid    uint32
}

// r4LifeSetup 构造加载了真实静态表与 example 玩家的生活技能测试环境
//
// r4LifeSetup builds a life test environment with real static tables and an example player
func r4LifeSetup(t *testing.T) *r4LifeHarness {
	t.Helper()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	const pid uint32 = 10541
	r2WorldSavePlayer(t, h, pid)
	peer := newWorldTestPeer(t, h, 541, pid, 9999, 1)
	// 登记在线会话索引，模拟登录后的在线状态，使发放道具与延迟发货走真实在线分支
	//
	// Register the online session index to mimic a logged-in player so grants and deferred delivery take the real online branch
	h.engine.BindMPSession(pid, peer.sess)
	return &r4LifeHarness{h: h, peer: peer, tables: tables, pid: pid}
}

// r4LifeStrictFrame 读取指定消息帧并用 DiscardUnknown:false 严格解码二进制与字段名
//
// r4LifeStrictFrame reads the wanted frame and strictly decodes both binary and field names with DiscardUnknown false
func r4LifeStrictFrame(t *testing.T, env *r4LifeHarness, want uint32) map[string]any {
	t.Helper()
	_ = env.peer.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var prefix [2]byte
		if _, err := io.ReadFull(env.peer.reader, prefix[:]); err != nil {
			t.Fatalf("read frame prefix waiting for %d: %v", want, err)
		}
		headBytes := make([]byte, binary.BigEndian.Uint16(prefix[:]))
		if _, err := io.ReadFull(env.peer.reader, headBytes); err != nil {
			t.Fatalf("read frame head: %v", err)
		}
		head, err := env.h.reg.DecodePacketHead(headBytes)
		if err != nil {
			t.Fatalf("decode frame head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(env.peer.reader, body); err != nil {
			t.Fatalf("read frame body: %v", err)
		}
		if head.Flag&1 != 0 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("decompress frame body: %v", err)
			}
		}
		if head.MsgID != want {
			continue
		}
		md, ok := env.h.reg.ByMsgID[want]
		if !ok {
			t.Fatalf("missing descriptor for msg %d", want)
		}
		msg := dynamicpb.NewMessage(md)
		if err := (proto.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(body, msg); err != nil {
			t.Fatalf("strict binary decode msg %d: %v", want, err)
		}
		raw, err := protojson.Marshal(msg)
		if err != nil {
			t.Fatalf("marshal strict msg %d: %v", want, err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal strict msg %d: %v", want, err)
		}
		fieldBytes, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal strict fields: %v", err)
		}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(fieldBytes, dynamicpb.NewMessage(md)); err != nil {
			t.Fatalf("strict field decode msg %d: %v", want, err)
		}
		return out
	}
}

// r4LifeUint 把严格解码后的数字字段读成 uint32，兼容 protojson 的字符串编码
//
// r4LifeUint reads a strictly decoded numeric field as uint32, accepting protojson string encoding
func r4LifeUint(v any) uint32 {
	switch x := v.(type) {
	case uint32:
		return x
	case uint64:
		return uint32(x)
	case int:
		return uint32(x)
	case int64:
		return uint32(x)
	case float64:
		return uint32(x)
	case string:
		var n uint64
		_, _ = fmt.Sscan(x, &n)
		return uint32(n)
	default:
		return 0
	}
}

// r4LifeMap 读取严格解码后的嵌套对象，缺失时返回 nil
//
// r4LifeMap reads a nested object after strict decoding and returns nil when absent
func r4LifeMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// r4LifeSlice 读取严格解码后的数组，缺失时返回 nil
//
// r4LifeSlice reads an array after strict decoding and returns nil when absent
func r4LifeSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
		return nil
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out
}

// r4LifeField 兼容 protojson 的小驼峰输出与协议字段原名读取严格解码后的字段
//
// r4LifeField reads a strictly decoded field through both protojson camelCase and the original proto name
func r4LifeField(m map[string]any, camel, protoName string) any {
	if v, ok := m[camel]; ok {
		return v
	}
	return m[protoName]
}

// r4LifeFindAchieve 在严格解码的 LifeAchieve 中按成就 ID 查找计数条目
//
// r4LifeFindAchieve finds a count entry by achievement ID in a strictly decoded LifeAchieve
func r4LifeFindAchieve(t *testing.T, body map[string]any, achieveID uint32) (map[string]any, bool) {
	t.Helper()
	for _, raw := range r4LifeSlice(body["lifeAchieve"]) {
		entry := r4LifeMap(raw)
		if r4LifeUint(entry["achieveId"]) == achieveID {
			return entry, true
		}
	}
	return nil, false
}

// r4LifeSeedCounts 直接写入图鉴累计次数作为测试前置状态
//
// r4LifeSeedCounts writes cumulative book counts directly as test setup
func r4LifeSeedCounts(t *testing.T, env *r4LifeHarness, counts map[string]uint32) {
	t.Helper()
	st := env.h.engine.loadLifeState(env.pid)
	for key, count := range counts {
		st.BookCounts[key] = count
	}
	if err := env.h.engine.saveLifeState(env.pid, st); err != nil {
		t.Fatalf("seed life state: %v", err)
	}
}

// r4LifeClaim 发送 1387 成就领奖请求并严格解码 1388 回包
//
// r4LifeClaim sends a 1387 achievement claim and strictly decodes the 1388 reply
func r4LifeClaim(t *testing.T, env *r4LifeHarness, achieveID uint32, lifeType string) map[string]any {
	t.Helper()
	env.h.engine.HandleLifeAchievementReward(env.peer.sess, requestPacket(t, env.h, 1387, 1, map[string]any{
		"achieve_id": achieveID, "life_type": lifeType,
	}))
	return r4LifeStrictFrame(t, env, 1388)
}

// r4LifeItemIDs 从严格解码的 ItemDetail 列表读取全部道具 ID
//
// r4LifeItemIDs reads all item IDs from a strictly decoded ItemDetail list
func r4LifeItemIDs(t *testing.T, items []any) map[uint32]bool {
	t.Helper()
	out := make(map[uint32]bool, len(items))
	for _, raw := range items {
		main := r4LifeMap(r4LifeMap(raw)["mainItem"])
		id := r4LifeUint(main["itemId"])
		if id == 0 {
			t.Fatalf("item detail without itemId: %+v", raw)
		}
		out[id] = true
	}
	return out
}

// r4LifePoolLink 从烹饪成就索引中找到奖励池 10210 对应的配方成就
//
// r4LifePoolLink finds the cooking achievement whose reward pool is 10210
func r4LifePoolLink(t *testing.T, env *r4LifeHarness) lifeAchieveLink {
	t.Helper()
	for _, link := range env.h.engine.lifeAchieveLinks(gamedata.LifeTypeCooking) {
		if link.rewardID == 10210 {
			return link
		}
	}
	t.Skip("no cooking achievement linked to reward pool 10210")
	return lifeAchieveLink{}
}

// TestR4LifeAchieveCountUsesBookCounts 验证 1378 与 1392 的成就计数来自 BookCounts 而非旧进度账本
//
// TestR4LifeAchieveCountUsesBookCounts verifies that 1378 and 1392 counts come from BookCounts instead of the legacy ledger
func TestR4LifeAchieveCountUsesBookCounts(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	link := r4LifePoolLink(t, env)
	const count uint32 = 3
	key := lifeBookKey(gamedata.LifeTypeCooking, link.recipeID)
	r4LifeSeedCounts(t, env, map[string]uint32{key: count})

	st := env.h.engine.loadLifeState(env.pid)
	st.AchieveProgress[link.condition.ID] = count + 1
	// 1378 改为增量推送，这里显式给出本次变化条目，计数仍必须取自 BookCounts 而不是旧账本
	//
	// 1378 now pushes incrementally, so the changed entry is passed explicitly while the count must still come from BookCounts instead of the legacy ledger
	env.h.engine.pushLifeAchieves(env.peer.sess, st, gamedata.LifeTypeCooking, []lifeAchieveDelta{
		{AchieveID: link.condition.ID, Count: st.BookCounts[key]},
	})
	notice := r4LifeStrictFrame(t, env, 1378)
	entry, ok := r4LifeFindAchieve(t, r4LifeMap(r4LifeSlice(notice["lifeAchieves"])[0]), link.condition.ID)
	if !ok || r4LifeUint(entry["count"]) != count {
		t.Fatalf("1378 count = %+v want %d, body=%+v", entry, count, notice)
	}
	if got := len(r4LifeSlice(r4LifeMap(r4LifeSlice(notice["lifeAchieves"])[0])["rewardedLifeAchieveIdLst"])); got != 0 {
		t.Fatalf("1378 rewarded list must stay empty before claim, got %d", got)
	}

	env.h.engine.HandleGetLifeAchieve(env.peer.sess, requestPacket(t, env.h, 1391, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	rsp := r4LifeStrictFrame(t, env, 1392)
	entry, ok = r4LifeFindAchieve(t, r4LifeMap(rsp["lifeAchieve"]), link.condition.ID)
	if !ok || r4LifeUint(entry["count"]) != count {
		t.Fatalf("1392 count = %+v want %d, body=%+v", entry, count, rsp)
	}
}

// TestR4LifeRewardPoolExpansionAndClaim 验证奖励池展开与 1388 回包物品和配置一致
//
// TestR4LifeRewardPoolExpansionAndClaim verifies that reward expansion and 1388 items match the configuration
func TestR4LifeRewardPoolExpansionAndClaim(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	link := r4LifePoolLink(t, env)
	rewards, ok := env.h.engine.lifeAchievementRewards(10210)
	if !ok || len(rewards) != 2 || rewards[0] != (gamedata.RewardItem{ItemID: 102, Count: 5}) || rewards[1] != (gamedata.RewardItem{ItemID: 130100301, Count: 1}) {
		t.Fatalf("pool 10210 expansion = %+v ok=%v", rewards, ok)
	}

	r4LifeSeedCounts(t, env, map[string]uint32{lifeBookKey(gamedata.LifeTypeCooking, link.recipeID): link.condition.CountParam})
	before := make(map[uint32]int64, len(rewards))
	for _, reward := range rewards {
		before[reward.ItemID] = r2WorldBalance(t, env.h, env.pid, reward.ItemID)
	}
	rsp := r4LifeClaim(t, env, link.condition.ID, "LIFE_TYPE_Cooking")
	if status, _ := rsp["status"].(string); status != lifeOK {
		t.Fatalf("1388 status = %v body=%+v", status, rsp)
	}
	gotIDs := r4LifeItemIDs(t, r4LifeSlice(rsp["items"]))
	for _, reward := range rewards {
		if !gotIDs[reward.ItemID] {
			t.Fatalf("1388 items missing %d: %+v", reward.ItemID, rsp)
		}
		if got := r2WorldBalance(t, env.h, env.pid, reward.ItemID); got != before[reward.ItemID]+int64(reward.Count) {
			t.Fatalf("item %d balance = %d want %d", reward.ItemID, got, before[reward.ItemID]+int64(reward.Count))
		}
	}
	rewarded := r4LifeField(rsp, "rewardedAchieveIds", "rewarded_achieve_ids")
	if got := r4LifeUint(r4LifeSlice(rewarded)[0]); got != link.condition.ID {
		t.Fatalf("rewarded_achieve_ids = %v want %d", rewarded, link.condition.ID)
	}
}

// TestR4LifeAchievementNeedAndReplayRejected 验证进度不足与重复领取均被拒绝且背包不变
//
// TestR4LifeAchievementNeedAndReplayRejected verifies that short progress and replay are rejected without inventory changes
func TestR4LifeAchievementNeedAndReplayRejected(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	link := r4LifePoolLink(t, env)
	rewards, ok := env.h.engine.lifeAchievementRewards(link.rewardID)
	if !ok || len(rewards) == 0 {
		t.Fatalf("reward pool %d unavailable", link.rewardID)
	}
	before := make(map[uint32]int64, len(rewards))
	for _, reward := range rewards {
		before[reward.ItemID] = r2WorldBalance(t, env.h, env.pid, reward.ItemID)
	}

	r4LifeSeedCounts(t, env, map[string]uint32{lifeBookKey(gamedata.LifeTypeCooking, link.recipeID): link.condition.CountParam - 1})
	rsp := r4LifeClaim(t, env, link.condition.ID, "LIFE_TYPE_Cooking")
	if status, _ := rsp["status"].(string); status == lifeOK {
		t.Fatalf("short progress must be rejected: %+v", rsp)
	}
	if len(r4LifeSlice(rsp["items"])) != 0 {
		t.Fatalf("short progress must not grant items: %+v", rsp)
	}
	for _, reward := range rewards {
		if got := r2WorldBalance(t, env.h, env.pid, reward.ItemID); got != before[reward.ItemID] {
			t.Fatalf("item %d changed on rejection: %d want %d", reward.ItemID, got, before[reward.ItemID])
		}
	}

	r4LifeSeedCounts(t, env, map[string]uint32{lifeBookKey(gamedata.LifeTypeCooking, link.recipeID): link.condition.CountParam})
	first := r4LifeClaim(t, env, link.condition.ID, "LIFE_TYPE_Cooking")
	if status, _ := first["status"].(string); status != lifeOK {
		t.Fatalf("first claim status = %v body=%+v", status, first)
	}
	afterClaim := make(map[uint32]int64, len(rewards))
	for _, reward := range rewards {
		afterClaim[reward.ItemID] = r2WorldBalance(t, env.h, env.pid, reward.ItemID)
	}
	replay := r4LifeClaim(t, env, link.condition.ID, "LIFE_TYPE_Cooking")
	if status, _ := replay["status"].(string); status != lifeAlreadyGot {
		t.Fatalf("replay status = %v body=%+v", status, replay)
	}
	if len(r4LifeSlice(replay["items"])) != 0 {
		t.Fatalf("replay must not grant items: %+v", replay)
	}
	for _, reward := range rewards {
		if got := r2WorldBalance(t, env.h, env.pid, reward.ItemID); got != afterClaim[reward.ItemID] {
			t.Fatalf("item %d changed on replay: %d want %d", reward.ItemID, got, afterClaim[reward.ItemID])
		}
	}
}

// TestR4LifeMissingConfigRejectsWithoutRewards 验证成就或奖励池配置缺失时拒绝且不发假数据
//
// TestR4LifeMissingConfigRejectsWithoutRewards verifies that missing achievement or reward-pool config rejects without fake grants
func TestR4LifeMissingConfigRejectsWithoutRewards(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	before := r2WorldBalance(t, env.h, env.pid, 102)
	rsp := r4LifeClaim(t, env, 999999, "LIFE_TYPE_Cooking")
	if status, _ := rsp["status"].(string); status == lifeOK {
		t.Fatalf("unknown achievement must be rejected: %+v", rsp)
	}
	if len(r4LifeSlice(rsp["items"])) != 0 || r2WorldBalance(t, env.h, env.pid, 102) != before {
		t.Fatalf("unknown achievement must not grant items: %+v", rsp)
	}

	const recipeID uint32 = 5013023
	const achieveID uint32 = 150130231
	empty := gamedata.Empty()
	empty.LifeRecipes[gamedata.LifeTypeCooking] = map[uint32]*gamedata.LifeRecipeDef{
		recipeID: {
			ID: recipeID, LifeType: gamedata.LifeTypeCooking,
			QuestRewards: []gamedata.LifeRecipeQuestReward{{AchieveConditionID: achieveID, RewardID: 99999999}},
		},
	}
	empty.Achieves[achieveID] = gamedata.AchieveCond{ID: achieveID, CondType: 20, Params: []uint32{recipeID}, CountParam: 3}
	env.h.engine.SetTables(empty)
	r4LifeSeedCounts(t, env, map[string]uint32{lifeBookKey(gamedata.LifeTypeCooking, recipeID): 3})
	rsp = r4LifeClaim(t, env, achieveID, "LIFE_TYPE_Cooking")
	if status, _ := rsp["status"].(string); status != lifeCfgNotFound {
		t.Fatalf("missing reward pool status = %v body=%+v", status, rsp)
	}
	if len(r4LifeSlice(rsp["items"])) != 0 || r2WorldBalance(t, env.h, env.pid, 102) != before {
		t.Fatalf("missing reward pool must not grant items: %+v", rsp)
	}
	if env.h.engine.loadLifeState(env.pid).RewardedAchieves[achieveID] {
		t.Fatal("missing reward pool must not mark achievement as claimed")
	}
}

// TestR4LifeAchievementsAreScopedByLifeType 验证不同生活职业的成就索引与通知互不串台
//
// TestR4LifeAchievementsAreScopedByLifeType verifies that achievement indexes and notices stay scoped to one life profession
func TestR4LifeAchievementsAreScopedByLifeType(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	cooking := r4LifePoolLink(t, env)
	var fishing lifeAchieveLink
	for _, link := range env.h.engine.lifeAchieveLinks(gamedata.LifeTypeFishing) {
		fishing = link
		break
	}
	if fishing.condition.ID == 0 {
		t.Skip("no fishing achievement in loaded tables")
	}
	if _, leaked := env.h.engine.lifeAchieveLinks(gamedata.LifeTypeCooking)[fishing.condition.ID]; leaked {
		t.Fatalf("cooking index leaked fishing achievement %d", fishing.condition.ID)
	}

	r4LifeSeedCounts(t, env, map[string]uint32{
		lifeBookKey(gamedata.LifeTypeCooking, cooking.recipeID): 3,
		lifeBookKey(gamedata.LifeTypeFishing, fishing.recipeID): 7,
	})
	st := env.h.engine.loadLifeState(env.pid)
	env.h.engine.pushLifeAchieves(env.peer.sess, st, gamedata.LifeTypeCooking, []lifeAchieveDelta{
		{AchieveID: cooking.condition.ID, Count: 3},
	})
	cookingNotice := r4LifeMap(r4LifeSlice(r4LifeStrictFrame(t, env, 1378)["lifeAchieves"])[0])
	if entry, ok := r4LifeFindAchieve(t, cookingNotice, cooking.condition.ID); !ok || r4LifeUint(entry["count"]) != 3 {
		t.Fatalf("cooking notice missing count 3: %+v", cookingNotice)
	}
	if _, ok := r4LifeFindAchieve(t, cookingNotice, fishing.condition.ID); ok {
		t.Fatalf("cooking notice leaked fishing achievement: %+v", cookingNotice)
	}

	env.h.engine.pushLifeAchieves(env.peer.sess, st, gamedata.LifeTypeFishing, []lifeAchieveDelta{
		{AchieveID: fishing.condition.ID, Count: 7},
	})
	fishingNotice := r4LifeMap(r4LifeSlice(r4LifeStrictFrame(t, env, 1378)["lifeAchieves"])[0])
	if entry, ok := r4LifeFindAchieve(t, fishingNotice, fishing.condition.ID); !ok || r4LifeUint(entry["count"]) != 7 {
		t.Fatalf("fishing notice missing count 7: %+v", fishingNotice)
	}
	if _, ok := r4LifeFindAchieve(t, fishingNotice, cooking.condition.ID); ok {
		t.Fatalf("fishing notice leaked cooking achievement: %+v", fishingNotice)
	}

	before := r2WorldBalance(t, env.h, env.pid, 102)
	rsp := r4LifeClaim(t, env, fishing.condition.ID, "LIFE_TYPE_Cooking")
	if status, _ := rsp["status"].(string); status == lifeOK {
		t.Fatalf("cross-profession claim must be rejected: %+v", rsp)
	}
	if len(r4LifeSlice(rsp["items"])) != 0 || r2WorldBalance(t, env.h, env.pid, 102) != before {
		t.Fatalf("cross-profession claim must not grant items: %+v", rsp)
	}
}

// TestR4LifeRewardedListIndependentOfAchieveEntries 验证已领奖列表来自独立账本而非成就条目列表
//
// TestR4LifeRewardedListIndependentOfAchieveEntries verifies that the rewarded list comes from the separate ledger rather than achievement entries
func TestR4LifeRewardedListIndependentOfAchieveEntries(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	link := r4LifePoolLink(t, env)
	st := env.h.engine.loadLifeState(env.pid)
	st.RewardedAchieves[link.condition.ID] = true
	if err := env.h.engine.saveLifeState(env.pid, st); err != nil {
		t.Fatalf("save claimed state: %v", err)
	}
	proto := env.h.engine.lifeAchieveProto(st, gamedata.LifeTypeCooking)
	entry, ok := r4LifeFindAchieve(t, proto, link.condition.ID)
	if !ok {
		t.Fatalf("claimed achievement must still appear: %+v", proto)
	}
	if r4LifeUint(entry["count"]) != 0 {
		t.Fatalf("claimed achievement count = %+v want zero", entry)
	}
	if got := r4LifeUint(r4LifeSlice(proto["rewardedLifeAchieveIdLst"])[0]); got != link.condition.ID {
		t.Fatalf("rewarded list = %v want %d", proto["rewardedLifeAchieveIdLst"], link.condition.ID)
	}
}

// r4LifeDeltaCount 在增量列表中找到指定成就的计数
//
// r4LifeDeltaCount finds one achievement count inside a delta list
func r4LifeDeltaCount(deltas []lifeAchieveDelta, achieveID uint32) (uint32, bool) {
	for _, d := range deltas {
		if d.AchieveID == achieveID {
			return d.Count, true
		}
	}
	return 0, false
}

// r4LifeLevelQuestByCond 在指定等级的条件列表中按条件类型找到第一条条件
//
// r4LifeLevelQuestByCond finds the first condition of one condition type on a level row
func r4LifeLevelQuestByCond(t *testing.T, tables *gamedata.Tables, lifeType int32, level uint32, condType uint32) (gamedata.LifeLevelQuestDef, bool) {
	t.Helper()
	def, ok := tables.LifeLevelDef(lifeType, level)
	if !ok || def == nil {
		return gamedata.LifeLevelQuestDef{}, false
	}
	for _, quest := range def.Quests {
		if cond, ok := tables.Achieves[quest.AchieveConditionID]; ok && cond.CondType == condType {
			return quest, true
		}
	}
	return gamedata.LifeLevelQuestDef{}, false
}

// r4LifeSeedLevelCounts 直接写入等级成就进度，用于模拟登录前累积的次数
//
// r4LifeSeedLevelCounts writes level-achievement progress directly to simulate counts accumulated before this login
func r4LifeSeedLevelCounts(t *testing.T, env *r4LifeHarness, counts map[uint32]uint32) {
	t.Helper()
	st := env.h.engine.loadLifeState(env.pid)
	for id, count := range counts {
		st.LevelAchieveCounts[id] = count
	}
	if err := env.h.engine.saveLifeState(env.pid, st); err != nil {
		t.Fatalf("seed level counts: %v", err)
	}
}

// r4LifeFindQuest 在严格解码的 1718 通知中按条件 ID 找到任务条件条目
//
// r4LifeFindQuest finds the quest entry carrying one condition ID inside a strictly decoded 1718 notice
func r4LifeFindQuest(t *testing.T, body map[string]any, conditionID uint32) (map[string]any, bool) {
	t.Helper()
	for _, raw := range r4LifeSlice(body["quests"]) {
		quest := r4LifeMap(raw)
		for _, condRaw := range r4LifeSlice(quest["conditions"]) {
			if r4LifeUint(r4LifeMap(condRaw)["conditionId"]) == conditionID {
				return quest, true
			}
		}
	}
	return nil, false
}

// TestR4LifeLevelTaskQuestNoticeCarriesProgress 验证 1718 任务条件携带生活等级任务的当前次数
// 客户端生活面板的任务详情读的是任务条件的 completeCount，因此制作成功后必须下发 1718
//
// TestR4LifeLevelTaskQuestNoticeCarriesProgress verifies that the 1718 quest condition carries the current count of a life level task
// The client life panel reads the quest condition completeCount, so a successful craft has to ship a 1718 notice
func TestR4LifeLevelTaskQuestNoticeCarriesProgress(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	quest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeCooking, 1, lifeCondCookingSuccess)
	if !ok {
		t.Skip("no cooking success level condition in loaded tables")
	}
	var recipe *gamedata.LifeRecipeDef
	for _, r := range env.tables.LifeRecipesByType(gamedata.LifeTypeCooking) {
		if len(r.Materials) > 0 {
			recipe = r
			break
		}
	}
	if recipe == nil {
		t.Skip("no cooking recipe with materials in loaded tables")
	}
	// 按客户端真实流程先打开生活面板，之后制作才会同步该职业的任务条件进度
	//
	// Open the life panel first as the client does, after which crafting syncs that profession's task conditions
	env.h.engine.HandleGetLifeInfo(env.peer.sess, requestPacket(t, env.h, 1369, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	r4LifeStrictFrame(t, env, 1370)
	r4LifeStrictFrame(t, env, 1718)
	for _, mat := range recipe.Materials {
		if _, _, err := env.h.engine.GrantItem(env.pid, mat.ItemID, int64(mat.Count)); err != nil {
			t.Fatalf("grant material %d: %v", mat.ItemID, err)
		}
	}
	env.h.engine.HandleLifeCraft(env.peer.sess, requestPacket(t, env.h, 1379, 1, map[string]any{
		"food_id": recipe.ID,
	}), 1380, gamedata.LifeTypeCooking, "food_id")
	if status, _ := r4LifeStrictFrame(t, env, 1380)["status"].(string); status != lifeOK {
		t.Fatalf("1380 status = %v", status)
	}
	notice := r4LifeStrictFrame(t, env, 1718)
	entry, ok := r4LifeFindQuest(t, notice, quest.AchieveConditionID)
	if !ok {
		t.Fatalf("1718 missing level task %d: %+v", quest.AchieveConditionID, notice)
	}
	if got := r4LifeUint(entry["completeCount"]); got != 1 {
		t.Fatalf("1718 completeCount = %d want 1, entry=%+v", got, entry)
	}
	cond := r4LifeMap(r4LifeSlice(entry["conditions"])[0])
	if got := r4LifeUint(cond["progress"]); got != 1 {
		t.Fatalf("1718 condition progress = %d want 1, entry=%+v", got, entry)
	}
	if status, _ := cond["status"].(string); status != "QuestStatus_InProgress" {
		t.Fatalf("1718 condition status = %v want QuestStatus_InProgress", status)
	}
}

// TestR4LifeLevelTaskSnapshotOnInfoQuery 验证 1370 之后补发 1718 快照，重开面板能看到登录前累积的次数
//
// TestR4LifeLevelTaskSnapshotOnInfoQuery verifies that a 1718 snapshot follows the 1370 reply so a reopened panel shows counts accumulated before this login
func TestR4LifeLevelTaskSnapshotOnInfoQuery(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	quest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeCooking, 1, lifeCondCookingSuccess)
	if !ok || quest.CompleteLimit < 2 {
		t.Skip("no cooking success level condition with a usable target in loaded tables")
	}
	count := quest.CompleteLimit - 1
	r4LifeSeedLevelCounts(t, env, map[uint32]uint32{quest.AchieveConditionID: count})

	env.h.engine.HandleGetLifeInfo(env.peer.sess, requestPacket(t, env.h, 1369, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	r4LifeStrictFrame(t, env, 1370)
	notice := r4LifeStrictFrame(t, env, 1718)
	entry, ok := r4LifeFindQuest(t, notice, quest.AchieveConditionID)
	if !ok {
		t.Fatalf("1718 snapshot missing level task %d: %+v", quest.AchieveConditionID, notice)
	}
	if got := r4LifeUint(entry["completeCount"]); got != count {
		t.Fatalf("1718 snapshot completeCount = %d want %d, entry=%+v", got, count, entry)
	}
	if status, _ := entry["status"].(string); status != "QuestStatus_InProgress" {
		t.Fatalf("1718 snapshot status = %v want QuestStatus_InProgress", status)
	}

	// 达到 CompleteLimit 时条件状态置为已完成，面板据此显示达标
	//
	// At CompleteLimit the condition flips to Completed so the panel can show the target as reached
	r4LifeSeedLevelCounts(t, env, map[uint32]uint32{quest.AchieveConditionID: quest.CompleteLimit})
	env.h.engine.HandleGetLifeAchieve(env.peer.sess, requestPacket(t, env.h, 1391, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	r4LifeStrictFrame(t, env, 1392)
	notice = r4LifeStrictFrame(t, env, 1718)
	entry, ok = r4LifeFindQuest(t, notice, quest.AchieveConditionID)
	if !ok {
		t.Fatalf("1718 capped snapshot missing level task %d: %+v", quest.AchieveConditionID, notice)
	}
	if got := r4LifeUint(entry["completeCount"]); got != quest.CompleteLimit {
		t.Fatalf("1718 capped completeCount = %d want %d", got, quest.CompleteLimit)
	}
	if status, _ := entry["status"].(string); status != "QuestStatus_Completed" {
		t.Fatalf("1718 capped status = %v want QuestStatus_Completed", status)
	}
}

// TestR4LifeLevelTaskNoNoticeWithoutChange 验证没有等级任务变化时不发 1718
//
// TestR4LifeLevelTaskNoNoticeWithoutChange verifies that no 1718 is sent when no level task changed
func TestR4LifeLevelTaskNoNoticeWithoutChange(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	st := env.h.engine.loadLifeState(env.pid)
	env.h.engine.pushLifeLevelTaskConditions(env.peer.sess, st, gamedata.LifeTypeCooking, nil)
	_ = env.peer.client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var prefix [2]byte
	if _, err := io.ReadFull(env.peer.reader, prefix[:]); err == nil {
		t.Fatal("1718 must not be pushed when no level task changed")
	}
	_ = env.peer.client.SetReadDeadline(time.Time{})
}

// TestR4LifeSewingTaskProgressMatchesPanel 验证加工材料进度随制作次数增加并与面板一致
// 纺升级 1 级的加工类条件目标为 50 次，两次制作后 1718 必须依次带 1 与 2，1378 同步携带同一进度
//
// TestR4LifeSewingTaskProgressMatchesPanel verifies process-material progress advances with each craft and matches the panel
// The sewing level-1 process condition targets 50, so two crafts must push 1 then 2 through 1718 while 1378 carries the same progress
func TestR4LifeSewingTaskProgressMatchesPanel(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	quest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeSewing, 1, lifeCondSpinTry)
	if !ok || quest.CompleteLimit < 2 {
		t.Skip("no sewing process level condition with a usable target in loaded tables")
	}
	var recipe *gamedata.LifeRecipeDef
	for _, r := range env.tables.LifeRecipesByType(gamedata.LifeTypeSewing) {
		if len(r.Materials) > 0 {
			recipe = r
			break
		}
	}
	if recipe == nil {
		t.Skip("no sewing recipe with materials in loaded tables")
	}
	craft := func(want uint32) {
		t.Helper()
		for _, mat := range recipe.Materials {
			if _, _, err := env.h.engine.GrantItem(env.pid, mat.ItemID, int64(mat.Count)); err != nil {
				t.Fatalf("grant material %d: %v", mat.ItemID, err)
			}
		}
		env.h.engine.HandleLifeCraft(env.peer.sess, requestPacket(t, env.h, 1385, 1, map[string]any{
			"Sewing_id": recipe.ID,
		}), 1386, gamedata.LifeTypeSewing, "Sewing_id")
		if status, _ := r4LifeStrictFrame(t, env, 1386)["status"].(string); status != lifeOK {
			t.Fatalf("1386 status = %v", status)
		}
		notice := r4LifeStrictFrame(t, env, 1718)
		entry, ok := r4LifeFindQuest(t, notice, quest.AchieveConditionID)
		if !ok {
			t.Fatalf("1718 missing sewing task %d after %d crafts: %+v", quest.AchieveConditionID, want, notice)
		}
		if got := r4LifeUint(entry["completeCount"]); got != want {
			t.Fatalf("sewing task completeCount = %d want %d, entry=%+v", got, want, entry)
		}
		cond := r4LifeMap(r4LifeSlice(entry["conditions"])[0])
		if got := r4LifeUint(cond["progress"]); got != want {
			t.Fatalf("sewing task condition progress = %d want %d, entry=%+v", got, want, entry)
		}
		// 成就通道同步携带同一条进度，两条通道的计数口径一致
		//
		// The achievement channel carries the same progress so both channels share one counting rule
		achieve := r4LifeMap(r4LifeSlice(r4LifeStrictFrame(t, env, 1378)["lifeAchieves"])[0])
		achieveEntry, ok := r4LifeFindAchieve(t, achieve, quest.AchieveConditionID)
		if !ok || r4LifeUint(achieveEntry["count"]) != want {
			t.Fatalf("1378 sewing entry = %+v ok=%v want %d", achieveEntry, ok, want)
		}
	}
	craft(1)
	craft(2)
}

// r4LifeDishRecipe 找到等级表中按菜品或配方配置的条件所对应的配方
//
// r4LifeDishRecipe finds the recipe referenced by a dish or recipe style level condition
func r4LifeDishRecipe(tables *gamedata.Tables, lifeType int32, level uint32) (*gamedata.LifeRecipeDef, gamedata.LifeLevelQuestDef, bool) {
	def, ok := tables.LifeLevelDef(lifeType, level)
	if !ok || def == nil {
		return nil, gamedata.LifeLevelQuestDef{}, false
	}
	for _, quest := range def.Quests {
		cond, ok := tables.Achieves[quest.AchieveConditionID]
		if !ok {
			continue
		}
		switch cond.CondType {
		case lifeCondCookingDish, lifeCondFishingDish, lifeCondMakeDish, lifeCondHandicraftDish, lifeCondSpinDish:
		default:
			continue
		}
		recipe, ok := tables.LifeRecipe(lifeType, lifeParam(cond, 0))
		if ok && recipe != nil && len(recipe.Materials) > 0 {
			return recipe, quest, true
		}
	}
	return nil, gamedata.LifeLevelQuestDef{}, false
}

// r4LifeCraftOnce 直接驱动一次生活制作并返回本次的增量条目，避免协议帧抖动影响断言
//
// r4LifeCraftOnce drives one life craft directly and returns this call's deltas so frame jitter cannot affect the assertions
func r4LifeCraftOnce(t *testing.T, env *r4LifeHarness, recipe *gamedata.LifeRecipeDef) []lifeAchieveDelta {
	t.Helper()
	for _, mat := range recipe.Materials {
		if _, _, err := env.h.engine.GrantItem(env.pid, mat.ItemID, int64(mat.Count)); err != nil {
			t.Fatalf("grant material %d: %v", mat.ItemID, err)
		}
	}
	st := env.h.engine.loadLifeState(env.pid)
	res := env.h.engine.craftLifeRecipe(env.pid, &st, recipe.LifeType, recipe.ID)
	if !res.OK {
		t.Fatalf("craft recipe %d failed: %s", recipe.ID, res.Status)
	}
	return res.Deltas
}

// r4LifePlainCookingRecipe 选一条只消耗一种材料且没有图鉴奖励的烹饪配方，使增量只来自等级条件
//
// r4LifePlainCookingRecipe picks a cooking recipe with one material and no book reward so deltas come only from level conditions
func r4LifePlainCookingRecipe(tables *gamedata.Tables) *gamedata.LifeRecipeDef {
	for _, r := range tables.LifeRecipesByType(gamedata.LifeTypeCooking) {
		if len(r.QuestRewards) == 0 && len(r.Materials) == 1 && r.Materials[0].Count > 0 {
			return r
		}
	}
	return nil
}

// TestR4LifeBookAchieveDeltaStopsAtTarget 验证图鉴成就达到 CountParam 后不再进入增量推送
// 未达标时每次累加都要推送，跨过 CountParam 的那一次只推一次，之后无论次数继续上涨都不再推送
//
// TestR4LifeBookAchieveDeltaStopsAtTarget verifies that a pictorial-book achievement stops entering the incremental push once it reaches CountParam
// While below the target every step is pushed, the step that crosses CountParam is pushed once, and later steps never push even though the raw count keeps rising
func TestR4LifeBookAchieveDeltaStopsAtTarget(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	link := r4LifePoolLink(t, env)
	target := link.condition.CountParam
	if target == 0 {
		t.Skip("linked achievement has no count target")
	}
	st := env.h.engine.loadLifeState(env.pid)
	for old := uint32(0); old < target; old++ {
		deltas := env.h.engine.lifeBookAchieveDelta(st, gamedata.LifeTypeCooking, link.recipeID, old, old+1)
		if count, ok := r4LifeDeltaCount(deltas, link.condition.ID); !ok || count != old+1 {
			t.Fatalf("old=%d delta = %+v want achieve %d count %d", old, deltas, link.condition.ID, old+1)
		}
	}
	for old := target; old < target+3; old++ {
		deltas := env.h.engine.lifeBookAchieveDelta(st, gamedata.LifeTypeCooking, link.recipeID, old, old+1)
		if count, ok := r4LifeDeltaCount(deltas, link.condition.ID); ok {
			t.Fatalf("target %d already reached, entry re-appeared with count %d", target, count)
		}
	}
}

// TestR4LifePushAchievesOnlyChangedEntries 验证 1378 只携带本次变化的条目，不重发整份成就表
//
// TestR4LifePushAchievesOnlyChangedEntries verifies that 1378 carries only the entries changed this time instead of resending the whole table
func TestR4LifePushAchievesOnlyChangedEntries(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	link := r4LifePoolLink(t, env)
	quest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeCooking, 1, lifeCondCookingSuccess)
	if !ok {
		t.Skip("no cooking success level condition in loaded tables")
	}
	st := env.h.engine.loadLifeState(env.pid)
	// 图鉴已有进度但本次没有变化，推送里不应出现它
	//
	// The book achievement already has progress but did not change, so it must not appear in the push
	st.BookCounts[lifeBookKey(gamedata.LifeTypeCooking, link.recipeID)] = 1
	env.h.engine.pushLifeAchieves(env.peer.sess, st, gamedata.LifeTypeCooking, []lifeAchieveDelta{
		{AchieveID: quest.AchieveConditionID, Count: 4},
	})
	notice := r4LifeMap(r4LifeSlice(r4LifeStrictFrame(t, env, 1378)["lifeAchieves"])[0])
	entries := r4LifeSlice(notice["lifeAchieve"])
	if len(entries) != 1 {
		t.Fatalf("1378 must carry exactly one changed entry, got %+v", entries)
	}
	entry := r4LifeMap(entries[0])
	if r4LifeUint(entry["achieveId"]) != quest.AchieveConditionID || r4LifeUint(entry["count"]) != 4 {
		t.Fatalf("1378 entry = %+v want %d count 4", entry, quest.AchieveConditionID)
	}
	if _, ok := r4LifeFindAchieve(t, notice, link.condition.ID); ok {
		t.Fatalf("unchanged book achievement leaked into 1378: %+v", notice)
	}
}

// TestR4LifePushAchievesSkipsEmptyDelta 验证没有任何变化时不发 1378
//
// TestR4LifePushAchievesSkipsEmptyDelta verifies that no 1378 is sent when nothing changed
func TestR4LifePushAchievesSkipsEmptyDelta(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	st := env.h.engine.loadLifeState(env.pid)
	env.h.engine.pushLifeAchieves(env.peer.sess, st, gamedata.LifeTypeCooking, nil)
	_ = env.peer.client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var prefix [2]byte
	if _, err := io.ReadFull(env.peer.reader, prefix[:]); err == nil {
		t.Fatal("1378 must not be pushed when no entry changed")
	}
	_ = env.peer.client.SetReadDeadline(time.Time{})
}

// TestR4LifeLevelAchieveCappedAfterLimit 验证等级成就达到 CompleteLimit 后不再累加、不再重推，且快照保持封顶值
//
// TestR4LifeLevelAchieveCappedAfterLimit verifies that a level achievement stops accumulating and re-pushing at CompleteLimit while the snapshot keeps the capped value
func TestR4LifeLevelAchieveCappedAfterLimit(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	quest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeCooking, 1, lifeCondCookingSuccess)
	if !ok || quest.CompleteLimit == 0 {
		t.Skip("no cooking success level condition with a target in loaded tables")
	}
	recipe := r4LifePlainCookingRecipe(env.tables)
	if recipe == nil {
		t.Skip("no plain cooking recipe in loaded tables")
	}
	for i := uint32(1); i <= quest.CompleteLimit; i++ {
		deltas := r4LifeCraftOnce(t, env, recipe)
		if count, ok := r4LifeDeltaCount(deltas, quest.AchieveConditionID); !ok || count != i {
			t.Fatalf("craft %d delta = %d ok=%v want %d, deltas=%+v", i, count, ok, i, deltas)
		}
	}
	deltas := r4LifeCraftOnce(t, env, recipe)
	if count, ok := r4LifeDeltaCount(deltas, quest.AchieveConditionID); ok {
		t.Fatalf("capped condition re-entered the delta list with count %d", count)
	}
	st := env.h.engine.loadLifeState(env.pid)
	if got := st.LevelAchieveCounts[quest.AchieveConditionID]; got != quest.CompleteLimit {
		t.Fatalf("progress = %d want capped %d", got, quest.CompleteLimit)
	}
	env.h.engine.HandleGetLifeAchieve(env.peer.sess, requestPacket(t, env.h, 1391, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	rsp := r4LifeStrictFrame(t, env, 1392)
	if entry, ok := r4LifeFindAchieve(t, r4LifeMap(rsp["lifeAchieve"]), quest.AchieveConditionID); !ok || r4LifeUint(entry["count"]) != quest.CompleteLimit {
		t.Fatalf("1392 entry = %+v want %d, body=%+v", entry, quest.CompleteLimit, rsp)
	}
}

// TestR4LifeLevelAchieveCookingProgress 验证烹饪成功与指定菜品在 1378、1370、1392 三处看到同一份进度
//
// TestR4LifeLevelAchieveCookingProgress verifies that a cooking success and a specific dish report the same progress in 1378, 1370, and 1392
func TestR4LifeLevelAchieveCookingProgress(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	successQuest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeCooking, 1, lifeCondCookingSuccess)
	if !ok {
		t.Skip("no cooking success level condition in loaded tables")
	}
	recipe, dishQuest, ok := r4LifeDishRecipe(env.tables, gamedata.LifeTypeCooking, 1)
	if !ok {
		t.Skip("no cooking dish level condition in loaded tables")
	}
	deltas := r4LifeCraftOnce(t, env, recipe)
	if count, ok := r4LifeDeltaCount(deltas, dishQuest.AchieveConditionID); !ok || count != 1 {
		t.Fatalf("dish delta = %d ok=%v deltas=%+v", count, ok, deltas)
	}
	if count, ok := r4LifeDeltaCount(deltas, successQuest.AchieveConditionID); !ok || count != 1 {
		t.Fatalf("success delta = %d ok=%v deltas=%+v", count, ok, deltas)
	}
	r4LifeCraftOnce(t, env, recipe)

	env.h.engine.HandleGetLifeInfo(env.peer.sess, requestPacket(t, env.h, 1369, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	info := r4LifeStrictFrame(t, env, 1370)
	env.h.engine.HandleGetLifeAchieve(env.peer.sess, requestPacket(t, env.h, 1391, 1, map[string]any{
		"life_type": "LIFE_TYPE_Cooking",
	}))
	achieve := r4LifeStrictFrame(t, env, 1392)
	for _, body := range []map[string]any{r4LifeMap(info["lifeAchieve"]), r4LifeMap(achieve["lifeAchieve"])} {
		for _, wantID := range []uint32{successQuest.AchieveConditionID, dishQuest.AchieveConditionID} {
			entry, ok := r4LifeFindAchieve(t, body, wantID)
			if !ok || r4LifeUint(entry["count"]) != 2 {
				t.Fatalf("snapshot entry %d = %+v ok=%v want count 2, body=%+v", wantID, entry, ok, body)
			}
		}
	}
}

// TestR4LifeLevelAchieveFishingProgress 验证钓鱼成功与指定鱼类推进对应等级成就并出现在 1378 中
//
// TestR4LifeLevelAchieveFishingProgress verifies that a fishing success and a specific fish advance their level achievements and appear in 1378
func TestR4LifeLevelAchieveFishingProgress(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	successQuest, ok := r4LifeLevelQuestByCond(t, env.tables, gamedata.LifeTypeFishing, 1, lifeCondFishingSuccess)
	if !ok {
		t.Skip("no fishing success level condition in loaded tables")
	}
	fish, fishQuest, ok := r4LifeDishRecipe(env.tables, gamedata.LifeTypeFishing, 1)
	if !ok {
		t.Skip("no fishing dish level condition in loaded tables")
	}
	// 单测把 1374 的延迟压到 0，成就通知随后异步到达
	//
	// The test shrinks the 1374 delay to zero, after which the achievement notice arrives asynchronously
	env.h.engine.SetFishingResultDelay(0)
	// 钓点同时决定产出鱼类，用条件配置的鱼 ID 作为 pond 让指定鱼类条件命中
	//
	// The pond also selects the produced fish, so using the configured fish ID as the pond makes the specific-fish condition match
	env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, 1, map[string]any{
		"is_cancel": false, "fishing_pond_id": fish.ID,
	}))
	notice := r4LifeMap(r4LifeSlice(r4LifeStrictFrame(t, env, 1378)["lifeAchieves"])[0])
	for _, wantID := range []uint32{successQuest.AchieveConditionID, fishQuest.AchieveConditionID} {
		entry, ok := r4LifeFindAchieve(t, notice, wantID)
		if !ok || r4LifeUint(entry["count"]) != 1 {
			t.Fatalf("fishing notice entry %d = %+v ok=%v want count 1, body=%+v", wantID, entry, ok, notice)
		}
	}
	env.h.engine.HandleGetLifeAchieve(env.peer.sess, requestPacket(t, env.h, 1391, 1, map[string]any{
		"life_type": "LIFE_TYPE_Fishing",
	}))
	achieve := r4LifeStrictFrame(t, env, 1392)
	entry, ok := r4LifeFindAchieve(t, r4LifeMap(achieve["lifeAchieve"]), fishQuest.AchieveConditionID)
	if !ok || r4LifeUint(entry["count"]) != 1 {
		t.Fatalf("1392 fishing entry = %+v ok=%v, body=%+v", entry, ok, achieve)
	}
}

// TestR4LifeLevelAchieveGatherProgress 验证采集按产出道具推进采集等级成就，封顶后不再推送
// 内置采集表当前没有等级条件，这里用空表加一条配置条件验证挂钩逻辑，成就 ID 与上限仍全部来自表数据
//
// TestR4LifeLevelAchieveGatherProgress verifies that gathering advances level achievements by output item and stops pushing at the cap
// The bundled gathering table currently has no level conditions, so an empty table plus one configured condition exercises the hook while the achievement ID and target still come from table data
func TestR4LifeLevelAchieveGatherProgress(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	const (
		gatherRewardID  uint32 = 9061001
		gatherItemID    uint32 = 2600001
		gatherAchieveID uint32 = 9061002
		gatherLimit     uint32 = 2
	)
	tables := gamedata.Empty()
	tables.GatherRewards[gatherRewardID] = gamedata.RewardItem{ItemID: gatherItemID, Count: 1}
	tables.Achieves[gatherAchieveID] = gamedata.AchieveCond{
		ID: gatherAchieveID, CondType: lifeCondGatherGainLast, Params: []uint32{gatherItemID}, CountParam: 3,
	}
	tables.LifeLevels[gamedata.LifeTypeGathering] = map[uint32]*gamedata.LifeLevelDef{
		1: {
			ID: 1, LifeType: gamedata.LifeTypeGathering, Level: 1,
			Quests: []gamedata.LifeLevelQuestDef{{
				AchieveConditionID: gatherAchieveID, Proficiency: 100, CompleteLimit: gatherLimit,
			}},
		},
	}
	env.h.engine.SetTables(tables)

	gather := func(index uint32) {
		t.Helper()
		env.h.engine.handleGather(env.peer.sess, requestPacket(t, env.h, 1751, index, map[string]any{
			"gatherItem": map[string]any{"Index": index, "Reward": gatherRewardID},
		}))
	}
	for i := uint32(1); i <= gatherLimit; i++ {
		gather(i)
		if status, _ := r4LifeStrictFrame(t, env, 1752)["status"].(string); status != "StatusCode_OK" {
			t.Fatalf("gather %d status = %v", i, status)
		}
		notice := r4LifeMap(r4LifeSlice(r4LifeStrictFrame(t, env, 1378)["lifeAchieves"])[0])
		entry, ok := r4LifeFindAchieve(t, notice, gatherAchieveID)
		if !ok || r4LifeUint(entry["count"]) != i {
			t.Fatalf("gather %d notice = %+v want count %d", i, entry, i)
		}
	}
	// 封顶后进度不再变化，因此本次采集只回 1752 而不推 1378
	//
	// Once the condition is capped nothing changes, so this gather replies 1752 without a 1378
	gather(gatherLimit + 1)
	r4LifeStrictFrame(t, env, 1752)
	_ = env.peer.client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var prefix [2]byte
	if _, err := io.ReadFull(env.peer.reader, prefix[:]); err == nil {
		t.Fatal("capped gather condition must not push 1378 again")
	}
	_ = env.peer.client.SetReadDeadline(time.Time{})

	env.h.engine.HandleGetLifeAchieve(env.peer.sess, requestPacket(t, env.h, 1391, 1, map[string]any{
		"life_type": "LIFE_TYPE_Gathering",
	}))
	rsp := r4LifeStrictFrame(t, env, 1392)
	if entry, ok := r4LifeFindAchieve(t, r4LifeMap(rsp["lifeAchieve"]), gatherAchieveID); !ok || r4LifeUint(entry["count"]) != gatherLimit {
		t.Fatalf("1392 gather entry = %+v want %d, body=%+v", entry, gatherLimit, rsp)
	}
}

// r4LifeEventForCond 为一条配置条件构造本应命中的事件，未实现的条件类型返回 false
//
// r4LifeEventForCond builds one event that must match the condition, returning false for an unimplemented condition type
func r4LifeEventForCond(cond gamedata.AchieveCond) (lifeAchieveEvent, bool) {
	param := lifeParam(cond, 0)
	switch cond.CondType {
	case lifeCondCookingDish:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeCooking, recipeID: param, outputID: param}, true
	case lifeCondCookingTool:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeCooking, cookTool: param}, true
	case lifeCondCookingSuccess:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeCooking, success: true}, true
	case lifeCondCookingFail:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeCooking}, true
	case lifeCondCookingSkill:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeCooking, usedSkill: true}, true
	case lifeCondFishingSuccess:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeFishing, success: true}, true
	case lifeCondFishingFail:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeFishing}, true
	case lifeCondFishingDish:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeFishing, recipeID: param, outputID: param}, true
	case lifeCondFishingSkill:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeFishing, usedSkill: true}, true
	case lifeCondFishingWhere:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeFishing, pondID: param}, true
	case lifeCondFishingSize:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeFishing, fishSize: param}, true
	case lifeCondHandicraftOK:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeHandicraft, success: true}, true
	case lifeCondMakeOK:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeMaking, success: true}, true
	case lifeCondSpinOK:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeSewing, success: true}, true
	case lifeCondHandicraftTry:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeHandicraft}, true
	case lifeCondMakeTry:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeMaking}, true
	case lifeCondSpinTry:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeSewing}, true
	case lifeCondHandicraftSkill:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeHandicraft, usedSkill: true}, true
	case lifeCondMakeSkill:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeMaking, usedSkill: true}, true
	case lifeCondSpinSkill:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeSewing, usedSkill: true}, true
	case lifeCondHandicraftDish:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeHandicraft, recipeID: param, outputID: param}, true
	case lifeCondMakeDish:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeMaking, recipeID: param, outputID: param}, true
	case lifeCondSpinDish:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeSewing, recipeID: param, outputID: param}, true
	case lifeCondGatherGainFirst, lifeCondGatherGainFirst + 1, lifeCondGatherGainFirst + 2,
		lifeCondGatherGainFirst + 3, lifeCondGatherGainFirst + 4, lifeCondGatherGainLast:
		return lifeAchieveEvent{lifeType: gamedata.LifeTypeGathering, gainItems: []uint32{param}}, true
	}
	return lifeAchieveEvent{}, false
}

// TestR4LifeLevelCondTypesCovered 验证六张等级表引用的条件类型都有对应的匹配实现，且跨职业事件不会误命中
//
// TestR4LifeLevelCondTypesCovered verifies that every condition type referenced by the six level tables has a matching implementation and cross-profession events never match
func TestR4LifeLevelCondTypesCovered(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	// 生活域没有进食请求，EatFood 属于当前无事件来源的条件类型，这里显式登记
	// 配置里一旦出现新的条件类型，用例仍会失败并提示补实现
	//
	// The life domain has no eating request, so EatFood is a condition type without an event source here and is listed explicitly
	// A new condition type in config still fails this case and asks for an implementation
	noEventSource := map[uint32]bool{lifeCondEatFood: true}
	seen := make(map[uint32]uint32)
	for _, lifeType := range []int32{
		gamedata.LifeTypeCooking, gamedata.LifeTypeFishing, gamedata.LifeTypeMaking,
		gamedata.LifeTypeHandicraft, gamedata.LifeTypeSewing, gamedata.LifeTypeGathering,
	} {
		for _, def := range env.tables.LifeLevelDefs(lifeType) {
			for _, quest := range def.Quests {
				cond, ok := env.tables.Achieves[quest.AchieveConditionID]
				if !ok {
					t.Fatalf("level condition %d has no Achieve row", quest.AchieveConditionID)
				}
				if _, done := seen[cond.CondType]; done {
					continue
				}
				seen[cond.CondType] = quest.AchieveConditionID
				if noEventSource[cond.CondType] {
					continue
				}
				evt, ok := r4LifeEventForCond(cond)
				if !ok {
					t.Fatalf("condition type %d used by achievement %d has no matching implementation", cond.CondType, quest.AchieveConditionID)
				}
				if !lifeCondMatch(cond, evt) {
					t.Fatalf("condition type %d did not match its expected event", cond.CondType)
				}
			}
		}
	}
	if len(seen) == 0 {
		t.Skip("no level-achievement condition in loaded tables")
	}
	// 生活域没有进食请求，EatFood 条件必须保持不命中，避免把烹饪计成进食
	//
	// The life domain has no eating request, so EatFood must stay unmatched instead of counting a craft as eating
	if lifeCondMatch(gamedata.AchieveCond{CondType: lifeCondEatFood}, lifeAchieveEvent{
		lifeType: gamedata.LifeTypeCooking, success: true,
	}) {
		t.Fatal("EatFood condition must not match a life event")
	}
	// 跨职业事件不得命中，保证制作次数不会推进烹饪条件
	//
	// A cross-profession event must not match, so a craft never advances a cooking condition
	if lifeCondMatch(gamedata.AchieveCond{CondType: lifeCondCookingSuccess}, lifeAchieveEvent{
		lifeType: gamedata.LifeTypeMaking, success: true,
	}) {
		t.Fatal("cooking success condition matched a making event")
	}
}

// TestR4LifeLevelAchieveSmallCapPushOnce 验证小上限条件在跨过阈值那一次只推送一次，之后继续操作不再重复推送
// 用例用空表加一条上限为 3 的等级条件，模拟连续 6 次烹饪：前 3 次推送 1/2/3，后 3 次没有任何增量
//
// TestR4LifeLevelAchieveSmallCapPushOnce verifies that a small-cap condition is pushed once when it crosses its target and never again afterwards
// An empty table plus one level condition capped at 3 simulates six cooking rounds: the first three push 1/2/3 and the last three produce no delta at all
func TestR4LifeLevelAchieveSmallCapPushOnce(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	const (
		achieveID uint32 = 9071001
		limit     uint32 = 3
		reward    uint32 = 200
	)
	tables := gamedata.Empty()
	tables.Achieves[achieveID] = gamedata.AchieveCond{
		ID: achieveID, CondType: lifeCondCookingSuccess, CountParam: 1,
	}
	tables.LifeLevels[gamedata.LifeTypeCooking] = map[uint32]*gamedata.LifeLevelDef{
		1: {
			ID: 1, LifeType: gamedata.LifeTypeCooking, Level: 1,
			Quests: []gamedata.LifeLevelQuestDef{{
				AchieveConditionID: achieveID, Proficiency: reward, CompleteLimit: limit,
			}},
		},
	}
	env.h.engine.SetTables(tables)

	st := newLifePlayerState()
	event := lifeAchieveEvent{lifeType: gamedata.LifeTypeCooking, success: true}
	for i := uint32(1); i <= limit; i++ {
		deltas := env.h.engine.advanceLifeLevelAchieves(&st, event)
		if count, ok := r4LifeDeltaCount(deltas, achieveID); !ok || count != i {
			t.Fatalf("round %d delta = %d ok=%v want %d, deltas=%+v", i, count, ok, i, deltas)
		}
	}
	for i := limit + 1; i <= limit+3; i++ {
		if count, ok := r4LifeDeltaCount(env.h.engine.advanceLifeLevelAchieves(&st, event), achieveID); ok {
			t.Fatalf("round %d pushed the capped condition again with count %d", i, count)
		}
	}
	if got := st.LevelAchieveCounts[achieveID]; got != limit {
		t.Fatalf("progress = %d want capped %d", got, limit)
	}
	// 达标瞬间只加一次配置熟练度，后续操作不再重复累加
	//
	// The configured proficiency is granted once at the target and later rounds do not add it again
	if got := st.Proficiencies[lifeKey(gamedata.LifeTypeCooking)]; got != reward {
		t.Fatalf("proficiency = %d want %d granted once", got, reward)
	}
}

// r4LifeBaitItemID 返回静态表中编号最小的鱼饵道具 ID，测试数据只取自真实配置
//
// r4LifeBaitItemID returns the lowest bait item ID in the static tables, taking every fixture from real configuration
func r4LifeBaitItemID(tables *gamedata.Tables) (uint32, bool) {
	var best uint32
	for id := range tables.Items {
		if tables.ItemTagForID(id) != lifeBaitItemTag {
			continue
		}
		if best == 0 || id < best {
			best = id
		}
	}
	return best, best != 0
}

// r4LifeFishingRecipe 返回第一条钓鱼配方，缺少配置时让用例跳过
//
// r4LifeFishingRecipe returns the first fishing recipe and lets the case skip when config is missing
func r4LifeFishingRecipe(t *testing.T, tables *gamedata.Tables) *gamedata.LifeRecipeDef {
	t.Helper()
	recipes := tables.LifeRecipesByType(gamedata.LifeTypeFishing)
	if len(recipes) == 0 {
		t.Skip("no fishing recipes in loaded tables")
	}
	return recipes[0]
}

// r4LifeExpectNoFrame 在给定窗口内断言没有收到任何帧，用于验证延迟与取消
//
// r4LifeExpectNoFrame asserts that no frame arrives inside the window, which proves deferral and cancellation
func r4LifeExpectNoFrame(t *testing.T, env *r4LifeHarness, window time.Duration, message string) {
	t.Helper()
	_ = env.peer.client.SetReadDeadline(time.Now().Add(window))
	var prefix [2]byte
	if _, err := io.ReadFull(env.peer.reader, prefix[:]); err == nil {
		t.Fatal(message)
	}
	_ = env.peer.client.SetReadDeadline(time.Time{})
}

// TestR4LifeFishingBaitDeducted 验证请求带真实鱼饵道具时扣除 1 个鱼饵，并在延迟后发放渔获
//
// TestR4LifeFishingBaitDeducted verifies that a real bait item is deducted once and the catch is granted after the delay
func TestR4LifeFishingBaitDeducted(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	baitID, ok := r4LifeBaitItemID(env.tables)
	if !ok {
		t.Skip("no baitbox item in loaded tables")
	}
	chosen := r4LifeFishingRecipe(t, env.tables)
	env.h.engine.SetFishingResultDelay(0)
	if _, _, err := env.h.engine.GrantItem(env.pid, baitID, 2); err != nil {
		t.Fatalf("grant bait %d: %v", baitID, err)
	}
	beforeFish := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID)

	env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, 1, map[string]any{
		"is_cancel": false, "fishing_box_id": baitID, "fishing_pond_id": chosen.ID,
	}))
	if status, _ := r4LifeStrictFrame(t, env, 1398)["status"].(string); status != lifeOK {
		t.Fatalf("1398 status = %v want OK", status)
	}
	if got := r2WorldBalance(t, env.h, env.pid, baitID); got != 1 {
		t.Fatalf("bait balance = %d want 1 after one round", got)
	}
	result := r4LifeStrictFrame(t, env, 1374)
	if len(r4LifeSlice(result["items"])) == 0 {
		t.Fatalf("1374 items empty: %+v", result)
	}
	if got := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID); got != beforeFish+1 {
		t.Fatalf("fish balance = %d want %d", got, beforeFish+1)
	}
}

// TestR4LifeFishingBaitRejected 验证鱼饵不足时回失败状态，既不发货也不推 1374
//
// TestR4LifeFishingBaitRejected verifies that a missing bait replies with a failure status and neither grants a fish nor pushes 1374
func TestR4LifeFishingBaitRejected(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	baitID, ok := r4LifeBaitItemID(env.tables)
	if !ok {
		t.Skip("no baitbox item in loaded tables")
	}
	chosen := r4LifeFishingRecipe(t, env.tables)
	env.h.engine.SetFishingResultDelay(0)
	beforeFish := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID)

	env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, 1, map[string]any{
		"is_cancel": false, "fishing_box_id": baitID, "fishing_pond_id": chosen.ID,
	}))
	rsp := r4LifeStrictFrame(t, env, 1398)
	if status, _ := rsp["status"].(string); status != lifeItemNotEnough {
		t.Fatalf("1398 status = %v want %v", status, lifeItemNotEnough)
	}
	r4LifeExpectNoFrame(t, env, 100*time.Millisecond, "rejected fishing must not push 1374")
	if got := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID); got != beforeFish {
		t.Fatalf("fish balance = %d want unchanged %d", got, beforeFish)
	}
}

// TestR4LifeFishingResultDeferred 验证 1398 先到、1374 在配置耗时之后才到达
//
// TestR4LifeFishingResultDeferred verifies that 1398 arrives first while 1374 only lands after the configured duration
func TestR4LifeFishingResultDeferred(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	chosen := r4LifeFishingRecipe(t, env.tables)
	env.h.engine.SetFishingResultDelay(60 * time.Millisecond)

	env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, 1, map[string]any{
		"is_cancel": false, "fishing_pond_id": chosen.ID,
	}))
	rsp := r4LifeStrictFrame(t, env, 1398)
	event := r4LifeMap(rsp["fishingEventResult"])
	if got := r4LifeUint(event["costTime"]); got < 3 {
		t.Fatalf("1398 costTime = %d want at least 3 seconds", got)
	}
	r4LifeExpectNoFrame(t, env, 30*time.Millisecond, "1374 must not arrive before the fishing duration elapses")
	result := r4LifeStrictFrame(t, env, 1374)
	if len(r4LifeSlice(result["items"])) == 0 {
		t.Fatalf("1374 items empty: %+v", result)
	}
}

// TestR4LifeFishingCancelStopsResult 验证延迟期间取消后不再推 1374 也不发鱼
//
// TestR4LifeFishingCancelStopsResult verifies that cancelling during the delay stops both the 1374 push and the grant
func TestR4LifeFishingCancelStopsResult(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	chosen := r4LifeFishingRecipe(t, env.tables)
	env.h.engine.SetFishingResultDelay(60 * time.Millisecond)
	beforeFish := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID)

	env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, 1, map[string]any{
		"is_cancel": false, "fishing_pond_id": chosen.ID,
	}))
	r4LifeStrictFrame(t, env, 1398)
	env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, 2, map[string]any{
		"is_cancel": true,
	}))
	cancelRsp := r4LifeStrictFrame(t, env, 1398)
	if isCancel, _ := cancelRsp["isCancel"].(bool); !isCancel {
		t.Fatalf("cancel 1398 = %+v want isCancel true", cancelRsp)
	}
	r4LifeExpectNoFrame(t, env, 180*time.Millisecond, "cancelled fishing must not push 1374 nor grant a fish")
	if got := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID); got != beforeFish {
		t.Fatalf("fish balance = %d want unchanged %d", got, beforeFish)
	}
}

// TestR4LifeFishingSecondRequestCancelsFirst 验证重复发起 1397 会撤销上一次待下发结果，只发一份渔获
//
// TestR4LifeFishingSecondRequestCancelsFirst verifies that a repeated 1397 revokes the previous pending result so only one catch ships
func TestR4LifeFishingSecondRequestCancelsFirst(t *testing.T) {
	t.Parallel()
	env := r4LifeSetup(t)
	chosen := r4LifeFishingRecipe(t, env.tables)
	env.h.engine.SetFishingResultDelay(50 * time.Millisecond)
	beforeFish := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID)

	for packetID := uint32(1); packetID <= 2; packetID++ {
		env.h.engine.HandleFishing(env.peer.sess, requestPacket(t, env.h, 1397, packetID, map[string]any{
			"is_cancel": false, "fishing_pond_id": chosen.ID,
		}))
		r4LifeStrictFrame(t, env, 1398)
	}
	r4LifeStrictFrame(t, env, 1374)
	// 在超过第一次登记到期时间的窗口内轮询余额，确认被撤销的那次没有补发第二份渔获
	// 1374 之后的 1368 与 1718 是同一次发货的合法尾随推送，不按帧判定
	//
	// Poll the balance through a window past the first registration's deadline to confirm the revoked round granted no second catch
	// The 1368 and 1718 after 1374 are legitimate trailing pushes of the same delivery, so the check is balance-based rather than frame-based
	pollDeadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(pollDeadline) {
		if got := r2WorldBalance(t, env.h, env.pid, chosen.OutputItemID); got != beforeFish+1 {
			t.Fatalf("fish balance = %d want exactly one catch %d", got, beforeFish+1)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
