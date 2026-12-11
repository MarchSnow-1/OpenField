// 本文件对进度领奖域进行单元测试，覆盖签到按活动与天数位掩码防重、战令与成就领奖幂等、补给箱冷却、海报图鉴严格 descriptor 编码
// 还覆盖祈愿树 2602 按 DailyTaskRewardConfigure 档位扣费及 1480 兼容旧存档付费标记
// 使用 net.Pipe 构造会话、临时 SQLite 库与客户端 descriptor，全部测试数据仅采用 example 通用占位值
//
// This file unit-tests progression reward handlers covering sign-in dedup by activity and day mask, battle-pass and achievement claim idempotency, supply box cooldown, strict poster illustration descriptor encoding, tiered 2602 exchange costs from DailyTaskRewardConfigure, and 1480 compatibility with the legacy paid flag
// It uses net.Pipe sessions, a temporary SQLite database, and the client descriptor with generic example fixtures only
package game

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
	"openfield/protocoldata"
)

type progTestEnv struct {
	engine  *Engine
	client  net.Conn
	readBuf *bufio.Reader
	sess    *netx.Session
}

func newProgTestEnv(t *testing.T, pid uint32) *progTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
	}); err != nil {
		t.Fatalf("save example player: %v", err)
	}

	engine := NewTestEngine(t, testConfig(t), reg, nil, st)
	tables := sharedClientTables(t)
	engine.SetTables(tables)
	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = cli.Close() })
	sess := netx.NewSession(1, srv, reg, 0, 5*time.Second)
	go sess.Run(nil)
	t.Cleanup(func() { sess.Close() })
	sess.BindPlayer(pid, "example")
	return &progTestEnv{
		engine:  engine,
		client:  cli,
		readBuf: bufio.NewReader(cli),
		sess:    sess,
	}
}

// progPacket 用 descriptor 严格编码请求，字段错误时立即失败
//
// progPacket encodes a request through the descriptor and fails immediately on unknown fields
func (env *progTestEnv) progPacket(t *testing.T, msgID uint32, fields map[string]any) netx.Packet {
	t.Helper()
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal request %d: %v", msgID, err)
	}
	payload, err := env.engine.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode request %d: %v", msgID, err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: msgID}, Payload: payload}
}

// progReadUntil 跳过无关的背包通知，读取指定 MsgID 的响应并严格解码为 JSON
//
// progReadUntil skips unrelated inventory notices and strictly decodes the response for a given MsgID
func (env *progTestEnv) progReadUntil(t *testing.T, msgID uint32) map[string]any {
	t.Helper()
	_ = env.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(env.readBuf, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(env.readBuf, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.engine.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(env.readBuf, body); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if head.Flag == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("snappy decode: %v", err)
			}
		}
		if head.MsgID != msgID {
			continue
		}
		_, msg, _, err := env.engine.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("decode body %d: %v", head.MsgID, err)
		}
		encoded, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal response %d: %v", head.MsgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(encoded, &out); err != nil {
			t.Fatalf("unmarshal response %d: %v", head.MsgID, err)
		}
		return out
	}
}

func progStatus(t *testing.T, rsp map[string]any) string {
	t.Helper()
	status, ok := rsp["status"].(string)
	if !ok {
		t.Fatalf("response missing status: %+v", rsp)
	}
	return status
}

// progNumberField 从回包中读取数值字段并转成 uint32
//
// progNumberField reads a numeric response field as uint32
func progNumberField(t *testing.T, rsp map[string]any, name string) uint32 {
	t.Helper()
	got, ok := rsp[name].(float64)
	if !ok {
		t.Fatalf("%s = %v, want number", name, rsp[name])
	}
	return uint32(got)
}

// progRewardItemID 读取领奖回包中唯一奖励的道具编号
//
// progRewardItemID reads the item ID of the single reward in a claim response
func progRewardItemID(t *testing.T, rsp map[string]any) uint32 {
	t.Helper()
	items, ok := rsp["rewards"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("rewards = %+v, want one item", rsp["rewards"])
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("reward is not an object: %+v", items[0])
	}
	mainItem, ok := item["mainItem"].(map[string]any)
	if !ok {
		t.Fatalf("mainItem missing: %+v", item)
	}
	got, ok := mainItem["itemId"].(float64)
	if !ok {
		t.Fatalf("itemId missing: %+v", mainItem)
	}
	return uint32(got)
}

func TestActivitySignInRejectsReplay(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1001)
	tables := gamedata.Empty()
	days := make([]gamedata.ActivitySignDayDef, 7)
	for i := range days {
		days[i] = gamedata.ActivitySignDayDef{Day: uint32(i + 1), Rewards: []gamedata.RewardItem{{ItemID: 10, Count: 1}}}
	}
	tables.Activities[10] = gamedata.ActivityDef{ID: 10, ActivityID: 20, NewActivityType: 1}
	tables.ActivitySigns[20] = gamedata.ActivitySignDef{ID: 20, Items: days}
	tables.Activities[11] = gamedata.ActivityDef{ID: 11, ActivityID: 21, NewActivityType: 1}
	tables.ActivitySigns[21] = gamedata.ActivitySignDef{ID: 21, Items: days}
	env.engine.SetTables(tables)

	signIn := func(activityID, day uint32) map[string]any {
		pkt := env.progPacket(t, 1985, map[string]any{
			"activityId": activityID,
			"day":        day,
		})
		env.engine.handleActivitySignIn(env.sess, pkt)
		return env.progReadUntil(t, 1986)
	}

	// 第 1 天按 bit1 记账，重复请求返回相同掩码且不再次发货
	// Day one is recorded by bit1, and a replay returns the same mask without another grant
	rsp := signIn(10, 1)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("first sign-in status = %q, want OK", progStatus(t, rsp))
	}
	if got := readUint32Field(rsp, "rewardId"); got != 2 {
		t.Fatalf("first sign-in rewardId = %d, want 2", got)
	}
	rsp = signIn(10, 1)
	if progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed sign-in status = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}
	if got := readUint32Field(rsp, "rewardId"); got != 2 {
		t.Fatalf("replayed sign-in rewardId = %d, want 2", got)
	}
	if rsp := signIn(11, 1); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("different activity status = %q, want OK", progStatus(t, rsp))
	}
	if rsp := signIn(99, 1); progStatus(t, rsp) != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("unknown activity status = %q, want CFG_NOT_FOUND", progStatus(t, rsp))
	}
	if rsp := signIn(10, 8); progStatus(t, rsp) != "StatusCode_Activity_Close" {
		t.Fatalf("out-of-range sign-in day status = %q, want Activity_Close", progStatus(t, rsp))
	}

	st := env.engine.loadProgression(1001)
	if st.ActivitySignRewards[20] != 2 || st.ActivitySignRewards[21] != 2 {
		t.Fatalf("sign-in reward masks not persisted: %+v", st.ActivitySignRewards)
	}
}

func TestBattlePassAndAchievementRejectReplay(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1002)
	const bpID, bpAchieveID, achieveID = uint32(10000), uint32(10111), uint32(10112)

	level := env.progPacket(t, 2133, map[string]any{
		"activityBattlePassId": bpID,
		"level":                1,
		"isGetFreeReward":      true,
	})
	env.engine.handleBattlePassLevelReward(env.sess, level)
	if rsp := env.progReadUntil(t, 2134); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("first battle-pass level claim = %q, want OK", progStatus(t, rsp))
	}
	env.engine.handleBattlePassLevelReward(env.sess, level)
	if rsp := env.progReadUntil(t, 2134); progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed battle-pass level claim = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}

	quest := env.progPacket(t, 2135, map[string]any{
		"activityBattlePassId": bpID,
		"achieveId":            bpAchieveID,
	})
	env.engine.handleBattlePassQuestReward(env.sess, quest)
	if rsp := env.progReadUntil(t, 2136); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("first battle-pass quest claim = %q, want OK", progStatus(t, rsp))
	}
	env.engine.handleBattlePassQuestReward(env.sess, quest)
	if rsp := env.progReadUntil(t, 2136); progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed battle-pass quest claim = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}

	achieve := env.progPacket(t, 1759, map[string]any{"achieveId": achieveID})
	env.engine.handleGetOneAchieveAward(env.sess, achieve)
	if rsp := env.progReadUntil(t, 1760); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("first achievement claim = %q, want OK", progStatus(t, rsp))
	}
	env.engine.handleGetOneAchieveAward(env.sess, achieve)
	if rsp := env.progReadUntil(t, 1760); progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed achievement claim = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}

	st := env.engine.loadProgression(1002)
	if !st.BattlePassLevelClaimed[claimProgressionKey(bpID, 1, 1)] {
		t.Fatalf("battle-pass level ledger missing: %+v", st.BattlePassLevelClaimed)
	}
	if !st.BattlePassQuestClaimed[claimProgressionKey(bpID, bpAchieveID)] {
		t.Fatalf("battle-pass quest ledger missing: %+v", st.BattlePassQuestClaimed)
	}
	if !st.RewardedAchieves[achieveID] {
		t.Fatalf("achievement ledger missing: %+v", st.RewardedAchieves)
	}
}

// TestBattlePassLevelRewardUsesConfiguredTier 验证战令等级领奖按配置档位发放真实奖励
// 配置中 BattlePassReward 的第一项是免费档位，第二项是付费档位
//
// TestBattlePassLevelRewardUsesConfiguredTier verifies battle-pass level claims grant real configured rewards
// The first configured BattlePassReward entry is the free tier and the second is the paid tier
func TestBattlePassLevelRewardUsesConfiguredTier(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1004)
	const bpID, freeItemID, paidItemID = uint32(10000), uint32(101), uint32(4200452)

	freePkt := env.progPacket(t, 2133, map[string]any{
		"activityBattlePassId": bpID,
		"level":                uint32(1),
		"isGetFreeReward":      true,
	})
	env.engine.handleBattlePassLevelReward(env.sess, freePkt)
	rsp := env.progReadUntil(t, 2134)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("free level claim status = %q, want OK", progStatus(t, rsp))
	}
	if got := progRewardItemID(t, rsp); got != freeItemID {
		t.Fatalf("free level reward item = %d, want %d", got, freeItemID)
	}
	if got := env.engine.loadInventory(1004)[freeItemID]; got != 500 {
		t.Fatalf("free level reward balance = %d, want 500", got)
	}

	paidPkt := env.progPacket(t, 2133, map[string]any{
		"activityBattlePassId": bpID,
		"level":                uint32(1),
		"isGetFreeReward":      false,
	})
	env.engine.handleBattlePassLevelReward(env.sess, paidPkt)
	rsp = env.progReadUntil(t, 2134)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("paid level claim status = %q, want OK", progStatus(t, rsp))
	}
	if got := progRewardItemID(t, rsp); got != paidItemID {
		t.Fatalf("paid level reward item = %d, want %d", got, paidItemID)
	}
	if got := env.engine.loadInventory(1004)[paidItemID]; got != 1 {
		t.Fatalf("paid level reward balance = %d, want 1", got)
	}
}

// TestBattlePassLevelRewardFallsBackWithoutTier 验证战令等级档位配置缺失时回退到兼容奖励
//
// TestBattlePassLevelRewardFallsBackWithoutTier verifies the legacy reward when the configured tier is missing
func TestBattlePassLevelRewardFallsBackWithoutTier(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1005)
	const bpID = uint32(10000)

	tables := freshClientTables(t)
	def := tables.BattlePasses[bpID]
	if def == nil {
		t.Fatalf("battle pass %d missing from config", bpID)
	}
	cloned := *def
	cloned.Levels = append([]gamedata.BattlePassLevelDef(nil), def.Levels...)
	for i := range cloned.Levels {
		if cloned.Levels[i].Level == 1 {
			cloned.Levels[i].Rewards = nil
			break
		}
	}
	tables.BattlePasses[bpID] = &cloned
	env.engine.SetTables(tables)

	pkt := env.progPacket(t, 2133, map[string]any{
		"activityBattlePassId": bpID,
		"level":                uint32(1),
		"isGetFreeReward":      true,
	})
	env.engine.handleBattlePassLevelReward(env.sess, pkt)
	rsp := env.progReadUntil(t, 2134)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("level claim status = %q, want OK", progStatus(t, rsp))
	}
	if got := progRewardItemID(t, rsp); got != battlePassFallbackRewardItemID {
		t.Fatalf("fallback reward item = %d, want %d", got, battlePassFallbackRewardItemID)
	}
	if got := env.engine.loadInventory(1005)[battlePassFallbackRewardItemID]; got != int64(battlePassFallbackRewardNum) {
		t.Fatalf("fallback reward balance = %d, want %d", got, battlePassFallbackRewardNum)
	}
}

// TestBattlePassQuestExpUsesConfig 验证战令任务经验取自 BattlePassQuesetItem.Exp 并写入回包与升级进位
//
// TestBattlePassQuestExpUsesConfig verifies that battle-pass quest experience comes from BattlePassQuesetItem.Exp and feeds the reply and level-up carry
func TestBattlePassQuestExpUsesConfig(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1006)
	const bpID, dayAchieve, seasonAchieve = uint32(10000), uint32(80200100), uint32(80200300)
	claim := func(achieveID uint32) map[string]any {
		t.Helper()
		pkt := env.progPacket(t, 2135, map[string]any{
			"activityBattlePassId": bpID,
			"achieveId":            achieveID,
		})
		env.engine.handleBattlePassQuestReward(env.sess, pkt)
		return env.progReadUntil(t, 2136)
	}

	rsp := claim(dayAchieve)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("day quest claim status = %q, want OK", progStatus(t, rsp))
	}
	if got := progNumberField(t, rsp, "addExp"); got != 200 {
		t.Fatalf("day quest addExp = %d, want 200", got)
	}
	if got := progNumberField(t, rsp, "currentLv"); got != 1 {
		t.Fatalf("day quest currentLv = %d, want 1", got)
	}
	if got := progNumberField(t, rsp, "currentExp"); got != 200 {
		t.Fatalf("day quest currentExp = %d, want 200", got)
	}
	if got := progNumberField(t, rsp, "currentTotalExp"); got != 1200 {
		t.Fatalf("day quest currentTotalExp = %d, want 1200", got)
	}

	rsp = claim(seasonAchieve)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("season quest claim status = %q, want OK", progStatus(t, rsp))
	}
	if got := progNumberField(t, rsp, "addExp"); got != 1400 {
		t.Fatalf("season quest addExp = %d, want 1400", got)
	}
	if got := progNumberField(t, rsp, "currentLv"); got != 2 {
		t.Fatalf("season quest currentLv = %d, want 2", got)
	}
	if got := progNumberField(t, rsp, "currentExp"); got != 600 {
		t.Fatalf("season quest currentExp = %d, want 600", got)
	}
	if got := progNumberField(t, rsp, "currentTotalExp"); got != 2600 {
		t.Fatalf("season quest currentTotalExp = %d, want 2600", got)
	}

	st := env.engine.loadProgression(1006)
	if st.BattlePassLv != 2 || st.BattlePassExp != 600 {
		t.Fatalf("battle-pass progression = lv%d exp%d, want lv2 exp600", st.BattlePassLv, st.BattlePassExp)
	}
}

// TestBattlePassQuestExpFallsBackWithoutConfig 验证成就不在战令任务集配置中时保留兼容经验
//
// TestBattlePassQuestExpFallsBackWithoutConfig verifies the legacy experience when the achievement is absent from the configured quest sets
func TestBattlePassQuestExpFallsBackWithoutConfig(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1007)
	const bpID, achieveID = uint32(10000), uint32(10111)

	pkt := env.progPacket(t, 2135, map[string]any{
		"activityBattlePassId": bpID,
		"achieveId":            achieveID,
	})
	env.engine.handleBattlePassQuestReward(env.sess, pkt)
	rsp := env.progReadUntil(t, 2136)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("quest claim status = %q, want OK", progStatus(t, rsp))
	}
	if got := progNumberField(t, rsp, "addExp"); got != battlePassFallbackQuestExp {
		t.Fatalf("fallback addExp = %d, want %d", got, battlePassFallbackQuestExp)
	}
}

func TestSupplyBoxRejectsCooldownReplay(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1003)
	req := env.progPacket(t, 1893, map[string]any{})
	env.engine.handleSupplyBoxReward(env.sess, req)
	if rsp := env.progReadUntil(t, 1894); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("first supply box claim = %q, want OK", progStatus(t, rsp))
	}
	env.engine.handleSupplyBoxReward(env.sess, req)
	if rsp := env.progReadUntil(t, 1894); progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed supply box claim = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}
}

// TestPosterIllustrationStrictDescriptorEncoding 验证海报图鉴回包字段与 descriptor 精确一致，DiscardUnknown 不会吞掉任何必读字段
//
// TestPosterIllustrationStrictDescriptorEncoding verifies that poster illustration fields match the descriptor exactly so DiscardUnknown cannot drop required fields
func TestPosterIllustrationStrictDescriptorEncoding(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1004)
	const posterID = uint32(10010)

	reward := env.progPacket(t, 1425, map[string]any{"posterIllustrationId": posterID})
	env.engine.handlePosterIllustrationReward(env.sess, reward)
	rsp := env.progReadUntil(t, 1426)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("poster illustration claim = %q, want OK", progStatus(t, rsp))
	}
	poster, ok := rsp["posterIllustration"].(map[string]any)
	if !ok {
		t.Fatalf("posterIllustration missing from response: %+v", rsp)
	}
	if got := poster["posterIllustrationId"]; got != float64(posterID) {
		t.Fatalf("posterIllustrationId = %v, want %d", got, posterID)
	}
	if got := poster["status"]; got != "Reward" {
		t.Fatalf("poster status = %v, want Reward", got)
	}
	if _, stale := poster["id"]; stale {
		t.Fatalf("stale field id must not be encoded: %+v", poster)
	}
	if _, stale := poster["isReward"]; stale {
		t.Fatalf("stale field isReward must not be encoded: %+v", poster)
	}

	env.engine.handlePosterIllustrationReward(env.sess, reward)
	if rsp := env.progReadUntil(t, 1426); progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed poster claim = %q, want REPEAT_GET_REWARD", progStatus(t, rsp))
	}

	list := env.progPacket(t, 1423, map[string]any{})
	env.engine.handlePosterIllustrationList(env.sess, list)
	listRsp := env.progReadUntil(t, 1424)
	if progStatus(t, listRsp) != "StatusCode_OK" {
		t.Fatalf("poster list status = %q, want OK", progStatus(t, listRsp))
	}
	items, ok := listRsp["posterIllustrations"].([]any)
	wantCount := 0
	if env.engine.tables != nil {
		wantCount = len(env.engine.tables.Posters)
	}
	if !ok || len(items) != wantCount {
		t.Fatalf("posterIllustrations count = %d, want full table count %d", len(items), wantCount)
	}
	foundClaimed := false
	claimedCount := 0
	prev := uint32(0)
	for _, entry := range items {
		item, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("poster item is not an object: %+v", entry)
		}
		id := readUint32Field(item, "posterIllustrationId")
		if prev != 0 && id <= prev {
			t.Fatalf("poster list not ascending: %d after %d", id, prev)
		}
		prev = id
		// 枚举零值 NotReward 在 protojson 里会被省略，缺省即未领取
		//
		// The zero enum NotReward is omitted by protojson, so a missing status means not claimed
		status, _ := item["status"].(string)
		if status == "" {
			status = "NotReward"
		}
		if id == posterID {
			foundClaimed = true
			if status != "Reward" {
				t.Fatalf("claimed poster %d status = %q, want Reward", id, status)
			}
			claimedCount++
		} else if status != "NotReward" {
			t.Fatalf("unclaimed poster %d status = %q, want NotReward", id, status)
		}
	}
	if !foundClaimed || claimedCount != 1 {
		t.Fatalf("claimed poster %d not unique in full list: found=%v count=%d", posterID, foundClaimed, claimedCount)
	}
}

// TestManualListMemorialModeFillsFlagsWithoutPersisting 验证纪念服 1862 全量补已发现旗标且不写回存档
// 非纪念服只返回真实存档条目，响应按 flagId 升序且使用 RewardStatus 名称
//
// TestManualListMemorialModeFillsFlagsWithoutPersisting verifies that memorial-mode 1862 fills all discovered flags without writing back to the archive
// Non-memorial mode returns only stored entries, and responses are sorted by flagId using RewardStatus names
func TestManualListMemorialModeFillsFlagsWithoutPersisting(t *testing.T) {
	t.Parallel()
	const pid = uint32(1006)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	if len(tables.FlagIDs) < 2 {
		t.Fatal("bundled Flag table needs at least two entries to verify discovery fill")
	}
	seedID := tables.FlagIDs[0]
	st := env.engine.loadProgression(pid)
	st.ManualFlags[seedID] = 1
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed manual flag: %v", err)
	}

	list := func() []any {
		env.engine.handleManualList(env.sess, env.progPacket(t, 1861, map[string]any{}))
		rsp := env.progReadUntil(t, 1862)
		if progStatus(t, rsp) != "StatusCode_OK" {
			t.Fatalf("manual list status = %q, want OK", progStatus(t, rsp))
		}
		flags, ok := rsp["flags"].([]any)
		if !ok {
			t.Fatalf("manual flags missing: %+v", rsp)
		}
		return flags
	}
	statusOf := func(entry any) string {
		m, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("manual flag entry is not an object: %+v", entry)
		}
		status, _ := m["status"].(string)
		if status == "" {
			status = "NotReward"
		}
		return status
	}

	flags := list()
	want := make(map[uint32]bool, len(tables.FlagIDs))
	for _, fid := range tables.FlagIDs {
		want[fid] = true
	}
	if len(flags) != len(want) {
		t.Fatalf("memorial manual flag count = %d, want %d", len(flags), len(want))
	}
	seen := make(map[uint32]bool, len(flags))
	prev := uint32(0)
	for _, entry := range flags {
		m := entry.(map[string]any)
		fid := readUint32Field(m, "flagId")
		if prev != 0 && fid <= prev {
			t.Fatalf("manual flags not ascending: %d after %d", fid, prev)
		}
		prev = fid
		seen[fid] = true
		if statusOf(entry) != "Reward" {
			t.Fatalf("memorial flag %d status = %q, want Reward", fid, statusOf(entry))
		}
	}
	for fid := range want {
		if !seen[fid] {
			t.Fatalf("memorial list missing flag %d", fid)
		}
	}
	if after := env.engine.loadProgression(pid); len(after.ManualFlags) != 1 || after.ManualFlags[seedID] != 1 {
		t.Fatalf("memorial list wrote back manual flags: %+v", after.ManualFlags)
	}

	// 非纪念服不伪造未存档旗标
	//
	// Non-memorial mode must not forge flags absent from the archive
	env.engine.cfg.Server.MemorialMode = false
	flags = list()
	if len(flags) != 1 || readUint32Field(flags[0].(map[string]any), "flagId") != seedID {
		t.Fatalf("non-memorial manual flags = %+v, want only stored flag %d", flags, seedID)
	}
	if statusOf(flags[0]) != "Reward" {
		t.Fatalf("stored flag status = %q, want Reward", statusOf(flags[0]))
	}
}

// TestManualFlagUnlockAndRewardUseRewardStatus 验证 1864/1866 的嵌套 flag.status 使用协议 RewardStatus 名称
//
// TestManualFlagUnlockAndRewardUseRewardStatus verifies that nested flag.status in 1864/1866 uses the protocol RewardStatus name
func TestManualFlagUnlockAndRewardUseRewardStatus(t *testing.T) {
	t.Parallel()
	const pid = uint32(1007)
	env := newProgTestEnv(t, pid)
	tables := sharedClientTables(t)
	if len(tables.FlagIDs) == 0 {
		t.Fatal("bundled Flag table has no entry to verify")
	}
	fid := tables.FlagIDs[0]

	flagStatus := func(rsp map[string]any) string {
		flag, ok := rsp["flag"].(map[string]any)
		if !ok {
			t.Fatalf("flag missing from response: %+v", rsp)
		}
		status, _ := flag["status"].(string)
		return status
	}
	env.engine.handleManualFlagUnlock(env.sess, env.progPacket(t, 1863, map[string]any{"flagId": fid}))
	if rsp := env.progReadUntil(t, 1864); progStatus(t, rsp) != "StatusCode_OK" || flagStatus(rsp) != "Reward" {
		t.Fatalf("unlock response = %+v, want OK with Reward status", rsp)
	}
	env.engine.handleManualFlagReward(env.sess, env.progPacket(t, 1865, map[string]any{"flagId": fid}))
	if rsp := env.progReadUntil(t, 1866); progStatus(t, rsp) != "StatusCode_OK" || flagStatus(rsp) != "Reward" {
		t.Fatalf("reward response = %+v, want OK with Reward status", rsp)
	}
}

// TestDailyExchangePushesDailyTaskUpdateNotice 验证 2602 成功后在 2603 之外补推一包 2601
// 通知的兑换次数与当日进度来自服务端账本，客户端据此同步祈愿树模型
//
// TestDailyExchangePushesDailyTaskUpdateNotice verifies that a successful 2602 pushes a 2601 notice in addition to 2603
// The notice carries server-ledger exchange counters and daily progress so the client refreshes its blessing-tree model
func TestDailyExchangePushesDailyTaskUpdateNotice(t *testing.T) {
	t.Parallel()
	const pid = uint32(1008)
	env := newProgTestEnv(t, pid)
	if _, _, err := env.engine.GrantItem(pid, 124, 60); err != nil {
		t.Fatalf("seed exchange fragments: %v", err)
	}
	env.engine.handleDailyTaskExchange(env.sess, env.progPacket(t, 2602, map[string]any{"exchange_all": false}))
	if rsp := env.progReadUntil(t, 2603); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("daily exchange status = %q, want OK", progStatus(t, rsp))
	}
	notice := env.progReadUntil(t, 2601)
	if progStatus(t, notice) != "StatusCode_OK" {
		t.Fatalf("2601 notice status = %q, want OK", progStatus(t, notice))
	}
	if got := readUint32Field(notice, "today_converted"); got != 1 {
		t.Fatalf("2601 today_converted = %d, want 1", got)
	}
	if got := readUint32Field(notice, "exchange_times_left"); got != dailyExchangeMax-1 {
		t.Fatalf("2601 exchange_times_left = %d, want %d", got, dailyExchangeMax-1)
	}
	if _, ok := notice["tasks"]; !ok {
		t.Fatalf("2601 tasks missing: %+v", notice)
	}
}

// TestCharacterAchievementAwardConfigDriven 验证角色纪念章领奖按配置发放真实道具
//
// TestCharacterAchievementAwardConfigDriven verifies character badge claims grant configured items
func TestCharacterAchievementAwardConfigDriven(t *testing.T) {
	t.Parallel()
	env := newProgTestEnv(t, 1015)
	charID := uint32(101001)

	claim := func(rewardIndex uint32) map[string]any {
		pkt := env.progPacket(t, 1481, map[string]any{
			"characterId": charID,
			"rewardIndex": rewardIndex,
		})
		env.engine.handleGetCharacterAchievementAward(env.sess, pkt)
		return env.progReadUntil(t, 1482)
	}

	itemIDOf := func(rsp map[string]any) uint32 {
		items, ok := rsp["items"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("items = %+v, want one item", rsp["items"])
		}
		item, ok := items[0].(map[string]any)
		if !ok {
			t.Fatalf("item is not an object: %+v", items[0])
		}
		mainItem, ok := item["mainItem"].(map[string]any)
		if !ok {
			t.Fatalf("mainItem missing: %+v", item)
		}
		got, ok := mainItem["itemId"].(float64)
		if !ok {
			t.Fatalf("itemId missing: %+v", mainItem)
		}
		return uint32(got)
	}

	rsp := claim(7)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("rewardIndex=7 status = %q, want OK", progStatus(t, rsp))
	}
	if got := itemIDOf(rsp); got != 31101 {
		t.Fatalf("rewardIndex=7 itemId = %d, want 31101", got)
	}

	rsp = claim(8)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("rewardIndex=8 status = %q, want OK", progStatus(t, rsp))
	}
	if got := itemIDOf(rsp); got != 611014 {
		t.Fatalf("rewardIndex=8 itemId = %d, want 611014", got)
	}

	// 重复领取返回重复状态，且不重复发放
	//
	// A replay returns the repeat status without granting the reward again
	rsp = claim(7)
	if progStatus(t, rsp) != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed rewardIndex=7 status = %q, want REPEAT", progStatus(t, rsp))
	}

	// 不存在的 rewardIndex 返回未找到
	//
	// An unknown rewardIndex returns the not-found status
	rsp = claim(999)
	if progStatus(t, rsp) != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("unknown rewardIndex status = %q, want CFG_NOT_FOUND", progStatus(t, rsp))
	}
}

// dailyCostTestTables 构造带 DailyTask.DailyTaskReward 档位表的独立静态表
// 档位费用按祈愿树配置填写：ID 1-4=60、5-9=80、10-14=120、15-20 递增、21=5000
// 测试用独立的 example 容器固定档位值，避免断言依赖内置表的内容调整
//
// dailyCostTestTables builds independent tables carrying a DailyTask.DailyTaskReward tier sheet
// Tiers follow the blessing-tree configuration: IDs 1-4=60, 5-9=80, 10-14=120, 15-20 increasing, and 21=5000
// The test supplies an example container with fixed tiers so its assertions do not depend on changes to the bundled data
func dailyCostTestTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	costs := map[int]int{
		1: 60, 2: 60, 3: 60, 4: 60,
		5: 80, 6: 80, 7: 80, 8: 80, 9: 80,
		10: 120, 11: 120, 12: 120, 13: 120, 14: 120,
		15: 220, 16: 260, 17: 300, 18: 340, 19: 380, 20: 420,
		21: 5000,
	}
	rows := make([]map[string]any, 0, len(costs))
	for id := 1; id <= 21; id++ {
		rows = append(rows, map[string]any{
			"ID":          id,
			"Step":        id,
			"CostItemID":  124,
			"CostItemNum": costs[id],
		})
	}
	tablePayload, err := json.Marshal(map[string][]map[string]any{
		"DailyTask.DailyTaskReward": rows,
	})
	if err != nil {
		t.Fatalf("marshal daily task rows: %v", err)
	}
	encoded, err := protocoldata.Encode("example", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: bundledProtocolData(t).CfgDescriptors()},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: tablePayload},
	})
	if err != nil {
		t.Fatalf("encode example protocol data: %v", err)
	}
	data, err := protocoldata.Decode(encoded)
	if err != nil {
		t.Fatalf("decode example protocol data: %v", err)
	}
	tables, err := gamedata.LoadProtocolData(data)
	if err != nil {
		t.Fatalf("load example tables: %v", err)
	}
	return tables
}

// tablesWithoutDailyTask 构造不含 DailyTask 档位表的独立静态表，用于验证缺表回退分支
//
// tablesWithoutDailyTask builds an independent table set without the DailyTask tier sheet to exercise the missing-sheet fallback
func tablesWithoutDailyTask(t *testing.T) *gamedata.Tables {
	t.Helper()
	tablePayload, err := json.Marshal(map[string][]map[string]any{"Item.Item": {}})
	if err != nil {
		t.Fatalf("marshal placeholder rows: %v", err)
	}
	encoded, err := protocoldata.Encode("example", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: bundledProtocolData(t).CfgDescriptors()},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: tablePayload},
	})
	if err != nil {
		t.Fatalf("encode example protocol data: %v", err)
	}
	data, err := protocoldata.Decode(encoded)
	if err != nil {
		t.Fatalf("decode example protocol data: %v", err)
	}
	tables, err := gamedata.LoadProtocolData(data)
	if err != nil {
		t.Fatalf("load example tables: %v", err)
	}
	return tables
}

// TestDailyExchangeUsesTieredCost 验证单次 2602 按当前档位扣费并推进兑换次数
//
// TestDailyExchangeUsesTieredCost verifies that one 2602 charges the current tier and advances the exchange counter
func TestDailyExchangeUsesTieredCost(t *testing.T) {
	t.Parallel()
	const pid = uint32(1016)
	env := newProgTestEnv(t, pid)
	env.engine.SetTables(dailyCostTestTables(t))
	if _, _, err := env.engine.GrantItem(pid, 124, 60); err != nil {
		t.Fatalf("seed fragments: %v", err)
	}

	env.engine.handleDailyTaskExchange(env.sess, env.progPacket(t, 2602, map[string]any{"exchange_all": false}))
	if rsp := env.progReadUntil(t, 2603); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("daily exchange status = %q, want OK", progStatus(t, rsp))
	}
	if got := env.engine.loadInventory(pid)[124]; got != 0 {
		t.Fatalf("fragment balance = %d, want 0 after first-tier cost 60", got)
	}
	st := env.engine.loadProgression(pid)
	if st.DailyConverted != 1 || st.DailyExchangeLeft != dailyExchangeMax-1 {
		t.Fatalf("progression after tiered exchange = converted %d left %d, want 1 and %d", st.DailyConverted, st.DailyExchangeLeft, dailyExchangeMax-1)
	}
}

// TestDailyExchangeAllSumsTieredCosts 验证 exchange_all 逐次按档位扣费，碎片不足时停在最后一次可支付的兑换
//
// TestDailyExchangeAllSumsTieredCosts verifies that exchange_all charges each tier in order and stops at the last affordable exchange
func TestDailyExchangeAllSumsTieredCosts(t *testing.T) {
	t.Parallel()
	const pid = uint32(1017)
	env := newProgTestEnv(t, pid)
	env.engine.SetTables(dailyCostTestTables(t))
	// ID 1-4 各 60，第 5 次起 80，预置 320 碎片应恰好兑五次（60*4+80）
	// IDs 1-4 cost 60 each and the fifth costs 80, so 320 fragments cover exactly five exchanges
	if _, _, err := env.engine.GrantItem(pid, 124, 320); err != nil {
		t.Fatalf("seed fragments: %v", err)
	}

	env.engine.handleDailyTaskExchange(env.sess, env.progPacket(t, 2602, map[string]any{"exchange_all": true}))
	rsp := env.progReadUntil(t, 2603)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("exchange_all status = %q, want OK", progStatus(t, rsp))
	}
	if got := env.engine.loadInventory(pid)[124]; got != 0 {
		t.Fatalf("fragment balance = %d, want 0 after 60*4+80 tiered cost", got)
	}
	st := env.engine.loadProgression(pid)
	if st.DailyConverted != 5 || st.DailyExchangeLeft != dailyExchangeMax-5 {
		t.Fatalf("progression after exchange_all = converted %d left %d, want 5 and %d", st.DailyConverted, st.DailyExchangeLeft, dailyExchangeMax-5)
	}
	if got := readUint32Field(rsp, "today_converted"); got != 5 {
		t.Fatalf("2603 today_converted = %d, want 5", got)
	}
}

// TestDailyExchangeTierCapsAtMaxID 验证累计次数超过配置最大 ID 后沿用最后一档费用
//
// TestDailyExchangeTierCapsAtMaxID verifies that exchange counts beyond the last configured tier reuse that tier's cost
func TestDailyExchangeTierCapsAtMaxID(t *testing.T) {
	t.Parallel()
	const pid = uint32(1018)
	env := newProgTestEnv(t, pid)
	env.engine.SetTables(dailyCostTestTables(t))
	st := env.engine.loadProgression(pid)
	st.DailyConverted = 25
	st.DailyExchangeLeft = dailyExchangeMax
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("seed converted count: %v", err)
	}
	if _, _, err := env.engine.GrantItem(pid, 124, 5000); err != nil {
		t.Fatalf("seed fragments: %v", err)
	}

	env.engine.handleDailyTaskExchange(env.sess, env.progPacket(t, 2602, map[string]any{"exchange_all": false}))
	if rsp := env.progReadUntil(t, 2603); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("capped tier exchange status = %q, want OK", progStatus(t, rsp))
	}
	if got := env.engine.loadInventory(pid)[124]; got != 0 {
		t.Fatalf("fragment balance = %d, want 0 after max tier cost 5000", got)
	}
	if got := env.engine.loadProgression(pid).DailyConverted; got != 26 {
		t.Fatalf("DailyConverted = %d, want 26", got)
	}
}

// TestDailyExchangeFlatCostWithoutDailyTaskSheet 验证显式提供不含 DailyTask 表的容器时回退到固定 20 碎片
//
// TestDailyExchangeFlatCostWithoutDailyTaskSheet verifies that 2602 falls back to a flat 20-fragment cost when the supplied container has no DailyTask sheet
func TestDailyExchangeFlatCostWithoutDailyTaskSheet(t *testing.T) {
	t.Parallel()
	const pid = uint32(1019)
	env := newProgTestEnv(t, pid)
	env.engine.SetTables(tablesWithoutDailyTask(t))
	if _, _, err := env.engine.GrantItem(pid, 124, 20); err != nil {
		t.Fatalf("seed fragments: %v", err)
	}

	env.engine.handleDailyTaskExchange(env.sess, env.progPacket(t, 2602, map[string]any{"exchange_all": false}))
	if rsp := env.progReadUntil(t, 2603); progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("fallback exchange status = %q, want OK", progStatus(t, rsp))
	}
	if got := env.engine.loadInventory(pid)[124]; got != 0 {
		t.Fatalf("fragment balance = %d, want 0 after fallback cost 20", got)
	}
}

// TestCharacterAchievementListReadsLegacyUnlockFlag 验证旧存档只写角色付费标记时 1480 仍返回已解锁
//
// TestCharacterAchievementListReadsLegacyUnlockFlag verifies that 1480 still reports unlocked when only the legacy character flag is set
func TestCharacterAchievementListReadsLegacyUnlockFlag(t *testing.T) {
	t.Parallel()
	const pid, charID = uint32(1020), uint32(101001)
	env := newProgTestEnv(t, pid)
	roster := env.engine.loadCharacters(pid)
	ch := roster[charID]
	ch.IsUnlockPayment = true
	roster[charID] = ch
	if err := env.engine.saveCharacters(pid, roster); err != nil {
		t.Fatalf("seed legacy unlock flag: %v", err)
	}

	env.engine.handleGetCharacterAchievementList(env.sess, env.progPacket(t, 1479, map[string]any{"characterId": charID}))
	rsp := env.progReadUntil(t, 1480)
	if progStatus(t, rsp) != "StatusCode_OK" {
		t.Fatalf("1480 status = %q, want OK", progStatus(t, rsp))
	}
	if unlocked, _ := rsp["isUnlockedPayment"].(bool); !unlocked {
		t.Fatalf("1480 isUnlockedPayment = %v, want true for legacy save", rsp["isUnlockedPayment"])
	}
}
