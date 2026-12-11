// 本文件对经济与奖励域的零成本刷奖缺陷做回归测试，覆盖扫荡铸造、任务与活动领奖完成态、等级奖励、邮件重复领取和每日兑换扣费
// 使用真实静态表、临时 SQLite 存储与 net.Pipe 会话，所有测试数据仅采用 example 通用占位值
//
// This file runs regression tests for zero-cost reward farming defects across sweep, quest and activity claim eligibility, level rewards, mail replay, and daily exchange deduction
// It uses real static tables, a temporary SQLite store, and net.Pipe sessions with generic example fixtures only
package game

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// econTestEnv 聚合经济回归测试所需的注册表、静态表、存储与引擎
//
// econTestEnv groups the registry, static tables, store, and engine needed by economy regression tests
type econTestEnv struct {
	reg    *protocol.Registry
	tables *gamedata.Tables
	st     store.Store
	e      *Engine
}

// newEconTestEnv 构造载入真实静态表与临时 SQLite 的隔离测试环境
//
// newEconTestEnv builds an isolated environment with real static tables and a temporary SQLite store
func newEconTestEnv(t *testing.T) *econTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	// r3_mail_test.go 会改写 env.tables.Items，因此保留独立加载避免污染共享表
	// r3_mail_test.go rewrites env.tables.Items, so this keeps a private copy to avoid polluting shared tables
	tables := freshClientTables(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	e := NewTestEngine(t, testConfig(t), reg, nil, st)
	e.SetTables(tables)
	return &econTestEnv{reg: reg, tables: tables, st: st, e: e}
}

// econSavePlayer 创建指定等级的 example 玩家
//
// econSavePlayer creates an example player with the requested level
func (env *econTestEnv) econSavePlayer(t *testing.T, pid, level uint32) {
	t.Helper()
	if err := env.st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: level,
	}); err != nil {
		t.Fatalf("save player %d: %v", pid, err)
	}
}

// econPacket 按 descriptor 严格编码请求报文，未知字段直接失败
//
// econPacket encodes a request through the descriptor and fails on unknown fields
func (env *econTestEnv) econPacket(t *testing.T, msgID uint32, fields map[string]any) netx.Packet {
	t.Helper()
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal request %d: %v", msgID, err)
	}
	payload, err := env.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode request %d: %v", msgID, err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: msgID}, Payload: payload}
}

// econPeer 表示一条绑定玩家的测试会话与客户端管道
//
// econPeer represents one test session bound to a player with its client pipe
type econPeer struct {
	sess   *netx.Session
	client net.Conn
	reader *bufio.Reader
}

// newEconPeer 创建并绑定玩家会话，启动读写协程
//
// newEconPeer creates a session bound to a player and starts its run loops
func (env *econTestEnv) newEconPeer(t *testing.T, id uint64, pid uint32) *econPeer {
	t.Helper()
	srv, cli := net.Pipe()
	sess := netx.NewSession(id, srv, env.reg, 1024, 5*time.Second)
	sess.BindPlayer(pid, "example")
	go sess.Run(&discardHandler{})
	t.Cleanup(func() {
		sess.Close()
		_ = cli.Close()
	})
	return &econPeer{sess: sess, client: cli, reader: bufio.NewReader(cli)}
}

// econReadUntil 跳过无关通知，读取指定 MsgID 的响应并严格解码
//
// econReadUntil skips unrelated notices and strictly decodes the response for a given MsgID
func (env *econTestEnv) econReadUntil(t *testing.T, p *econPeer, msgID uint32) map[string]any {
	t.Helper()
	_ = p.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(p.reader, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(p.reader, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(p.reader, body); err != nil {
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
		_, msg, _, err := env.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("decode body %d: %v", head.MsgID, err)
		}
		jb, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal response %d: %v", head.MsgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("unmarshal response %d: %v", head.MsgID, err)
		}
		return out
	}
}

// econStatus 返回响应的 status 字符串
//
// econStatus returns the status string from a response
func econStatus(t *testing.T, rsp map[string]any) string {
	t.Helper()
	s, ok := rsp["status"].(string)
	if !ok {
		t.Fatalf("response missing status: %+v", rsp)
	}
	return s
}

// econBalance 读取持久化背包中指定道具的余额
//
// econBalance reads the persisted balance of one inventory item
func (env *econTestEnv) econBalance(t *testing.T, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := env.st.GetArchiveKV(context.Background(), pid, inventoryNamespace, inventoryKey)
	if err != nil || raw == "" {
		return 0
	}
	var counts map[string]int64
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	return counts[strconv.FormatUint(uint64(itemID), 10)]
}

// TestItemSweepRejectsUnknownItemAndOversizedCount 验证 1355 拒绝未配置道具与超大 count，不产出货币
//
// TestItemSweepRejectsUnknownItemAndOversizedCount verifies that 1355 rejects unconfigured items and oversized counts without minting currency
func TestItemSweepRejectsUnknownItemAndOversizedCount(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21001)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 1, pid)

	env.e.handleItemSweep(peer.sess, env.econPacket(t, 1355, map[string]any{
		"item_id": uint32(99999999), "count": uint32(100),
	}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1356)); got != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("unknown item sweep status = %q, want CFG_NOT_FOUND", got)
	}
	if got := env.econBalance(t, pid, 99999999); got != 0 {
		t.Fatalf("unknown item balance = %d, want 0", got)
	}

	env.e.handleItemSweep(peer.sess, env.econPacket(t, 1355, map[string]any{
		"item_id": uint32(101), "count": uint32(4294967295),
	}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1356)); got != "StatusCode_BAD_REQ" {
		t.Fatalf("oversized sweep status = %q, want BAD_REQ", got)
	}
	if got := env.econBalance(t, pid, 101); got != 0 {
		t.Fatalf("currency minted on oversized sweep = %d, want 0", got)
	}
}

// TestItemSweepRequiresVitalityBalance 验证体力不足时不发放扫荡奖励
//
// TestItemSweepRequiresVitalityBalance verifies that sweep rewards are withheld when vitality is insufficient
func TestItemSweepRequiresVitalityBalance(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21002)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 2, pid)

	env.e.handleItemSweep(peer.sess, env.econPacket(t, 1355, map[string]any{
		"item_id": uint32(101), "count": uint32(3),
	}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1356)); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("sweep without vitality status = %q, want ITEM_NOT_ENOUGH", got)
	}
	if got := env.econBalance(t, pid, 101); got != 0 {
		t.Fatalf("currency granted without vitality = %d, want 0", got)
	}

	// 注入足够体力后同一请求应成功，确认拒绝不是误判配置
	// After seeding enough vitality the same request succeeds, confirming the rejection was not a config mistake
	if _, _, err := env.e.GrantItem(pid, 10, 100); err != nil {
		t.Fatalf("seed vitality: %v", err)
	}
	env.e.handleItemSweep(peer.sess, env.econPacket(t, 1355, map[string]any{
		"item_id": uint32(101), "count": uint32(3),
	}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1356)); got != "StatusCode_OK" {
		t.Fatalf("sweep with vitality status = %q, want OK", got)
	}
	if got := env.econBalance(t, pid, 101); got != 1080 {
		t.Fatalf("currency after sweep = %d, want 1080", got)
	}
}

// TestQuestRewardRequiresCompletion 验证未接取或未完成的任务不能领奖
//
// TestQuestRewardRequiresCompletion verifies that quests which were not accepted or completed cannot be claimed
func TestQuestRewardRequiresCompletion(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21003)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 3, pid)
	const qid = uint32(100011)

	env.e.handleClaimQuestReward(peer.sess, env.econPacket(t, 1725, map[string]any{"questId": qid}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1726)); got != "StatusCode_Quest_Not_Finish" {
		t.Fatalf("unaccepted quest claim status = %q, want Quest_Not_Finish", got)
	}
	if got := env.econBalance(t, pid, 101); got != 0 {
		t.Fatalf("quest reward granted before completion = %d, want 0", got)
	}

	env.e.handleAcceptQuest(peer.sess, env.econPacket(t, 1723, map[string]any{"questId": qid}))
	env.econReadUntil(t, peer, 1724)
	env.e.handleClaimQuestReward(peer.sess, env.econPacket(t, 1725, map[string]any{"questId": qid}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1726)); got != "StatusCode_Quest_Not_Finish" {
		t.Fatalf("in-progress quest claim status = %q, want Quest_Not_Finish", got)
	}
	if got := env.econBalance(t, pid, 101); got != 0 {
		t.Fatalf("quest reward granted while in progress = %d, want 0", got)
	}
}

// TestManualFlagRewardRequiresUnlock 验证客户端不能直接置位旗标后领奖
//
// TestManualFlagRewardRequiresUnlock verifies that a client cannot set a flag and claim its reward in one request
func TestManualFlagRewardRequiresUnlock(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21004)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 4, pid)
	const fid = uint32(10001)

	// 先领奖必然因旗标未解锁被拒，且余额不变
	// Claiming first must fail with the flag still locked and the balance unchanged
	env.e.handleManualFlagReward(peer.sess, env.econPacket(t, 1865, map[string]any{"flagId": fid}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1866)); got != "StatusCode_MANUAL_NOT_UNLOCK" {
		t.Fatalf("locked flag claim status = %q, want MANUAL_NOT_UNLOCK", got)
	}
	if got := env.econBalance(t, pid, 102); got != 0 {
		t.Fatalf("reward granted for locked flag = %d, want 0", got)
	}

	env.e.handleManualFlagUnlock(peer.sess, env.econPacket(t, 1863, map[string]any{"flagId": fid}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1864)); got != "StatusCode_OK" {
		t.Fatalf("flag unlock status = %q, want OK", got)
	}
	env.e.handleManualFlagReward(peer.sess, env.econPacket(t, 1865, map[string]any{"flagId": fid}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1866)); got != "StatusCode_OK" {
		t.Fatalf("unlocked flag claim status = %q, want OK", got)
	}
	env.e.handleManualFlagReward(peer.sess, env.econPacket(t, 1865, map[string]any{"flagId": fid}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1866)); got != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed flag claim status = %q, want REPEAT_GET_REWARD", got)
	}
	if got := env.econBalance(t, pid, 102); got != 50 {
		t.Fatalf("flag reward balance = %d, want 50", got)
	}
}

// TestBattlePassLevelRewardRequiresRealLevel 验证战令等级不足时不能领高等级奖励
//
// TestBattlePassLevelRewardRequiresRealLevel verifies that battle-pass rewards above the real level cannot be claimed
func TestBattlePassLevelRewardRequiresRealLevel(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21005)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 5, pid)
	const bpID = uint32(10000)

	st := env.e.loadProgression(pid)
	st.BattlePassLv = 1
	if err := env.e.saveProgression(pid, st); err != nil {
		t.Fatalf("seed battle-pass level: %v", err)
	}
	env.e.handleBattlePassLevelReward(peer.sess, env.econPacket(t, 2133, map[string]any{
		"activityBattlePassId": bpID, "level": uint32(30), "isGetFreeReward": true,
	}))
	if got := econStatus(t, env.econReadUntil(t, peer, 2134)); got != "StatusCode_BattlePass_LevelLimit" {
		t.Fatalf("above-level battle-pass claim status = %q, want BattlePass_LevelLimit", got)
	}
	if got := env.econBalance(t, pid, 102); got != 0 {
		t.Fatalf("battle-pass reward granted above real level = %d, want 0", got)
	}
}

// TestPlayerLevelRewardRequiresRealLevel 验证 1531 按客户端虚报等级领奖被拒
//
// TestPlayerLevelRewardRequiresRealLevel verifies that 1531 rejects forged level claims
func TestPlayerLevelRewardRequiresRealLevel(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21006)
	env.econSavePlayer(t, pid, 3)
	peer := env.newEconPeer(t, 6, pid)

	env.e.handlePlayerLevelReward(peer.sess, env.econPacket(t, 1531, map[string]any{"level": uint32(99)}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1532)); got != "StatusCode_Lv_Not_Enough" {
		t.Fatalf("forged level reward status = %q, want Lv_Not_Enough", got)
	}
	if got := env.econBalance(t, pid, 102); got != 0 {
		t.Fatalf("reward granted for forged level = %d, want 0", got)
	}

	env.e.handlePlayerLevelReward(peer.sess, env.econPacket(t, 1531, map[string]any{"level": uint32(0)}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1532)); got != "StatusCode_Lv_Not_Enough" {
		t.Fatalf("zero level reward status = %q, want Lv_Not_Enough", got)
	}

	env.e.handlePlayerLevelReward(peer.sess, env.econPacket(t, 1531, map[string]any{"level": uint32(3)}))
	if got := econStatus(t, env.econReadUntil(t, peer, 1532)); got != "StatusCode_OK" {
		t.Fatalf("real level reward status = %q, want OK", got)
	}
	if got := env.econBalance(t, pid, 102); got != 100 {
		t.Fatalf("real level reward balance = %d, want 100", got)
	}
}

// TestMailClaimAllRejectsReplay 验证 1125 一键领取重复请求不再发奖
//
// TestMailClaimAllRejectsReplay verifies that repeated 1125 claim-all requests grant no additional rewards
func TestMailClaimAllRejectsReplay(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21007)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 7, pid)

	mail := PlayerMail{
		MailID: 1, State: "MailState_UNCLAIM", Sender: "example",
		Title: "example", Content: "example", OverdueDay: 30,
		Rewards: []MailRewardItem{{ItemID: 102, Count: 50}},
	}
	if err := env.e.saveMails(pid, []PlayerMail{mail}); err != nil {
		t.Fatalf("seed mail: %v", err)
	}

	req := env.econPacket(t, 1125, map[string]any{
		"operate_type": "MailOperateType_CLAIM_ALL", "mail_id": uint32(0),
	})
	env.e.handleOperateMails(peer.sess, req)
	if got := econStatus(t, env.econReadUntil(t, peer, 1126)); got != "StatusCode_OK" {
		t.Fatalf("first mail claim status = %q, want OK", got)
	}
	if got := env.econBalance(t, pid, 102); got != 50 {
		t.Fatalf("mail reward balance = %d, want 50", got)
	}

	env.e.handleOperateMails(peer.sess, req)
	if got := econStatus(t, env.econReadUntil(t, peer, 1126)); got != "StatusCode_OK" {
		t.Fatalf("replayed mail claim status = %q, want OK", got)
	}
	if got := env.econBalance(t, pid, 102); got != 50 {
		t.Fatalf("replayed mail claim minted extra currency = %d, want 50", got)
	}
}

// dailyExchangeFullCost 按当前档位表计算兑满每日次数所需的碎片总数，缺表时逐次按 20 计
//
// dailyExchangeFullCost totals the fragments needed to exhaust the daily allowance at the current tiers, counting 20 per exchange when the sheet is missing
func dailyExchangeFullCost(e *Engine) int64 {
	var total int64
	for _, cost := range e.dailyTaskExchangeCosts(0, uint32(dailyExchangeMax)) {
		total += cost
	}
	return total
}

// TestDailyExchangeRejectsInsufficientBalanceAndLimit 验证 2603 扣费失败与次数耗尽均不发奖
//
// TestDailyExchangeRejectsInsufficientBalanceAndLimit verifies that 2603 grants nothing when deduction fails or the daily limit is exhausted
func TestDailyExchangeRejectsInsufficientBalanceAndLimit(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21008)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 8, pid)
	req := env.econPacket(t, 2602, map[string]any{"exchange_all": false})

	env.e.handleDailyTaskExchange(peer.sess, req)
	if got := econStatus(t, env.econReadUntil(t, peer, 2603)); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("exchange without fragments status = %q, want ITEM_NOT_ENOUGH", got)
	}
	if got := env.econBalance(t, pid, 125); got != 0 {
		t.Fatalf("wish stone granted without charge = %d, want 0", got)
	}

	if _, _, err := env.e.GrantItem(pid, 124, dailyExchangeFullCost(env.e)); err != nil {
		t.Fatalf("seed fragments: %v", err)
	}
	for i := 0; i < int(dailyExchangeMax); i++ {
		env.e.handleDailyTaskExchange(peer.sess, req)
		if got := econStatus(t, env.econReadUntil(t, peer, 2603)); got != "StatusCode_OK" {
			t.Fatalf("exchange %d status = %q, want OK", i, got)
		}
	}
	env.e.handleDailyTaskExchange(peer.sess, req)
	if got := econStatus(t, env.econReadUntil(t, peer, 2603)); got != "StatusCode_DAILY_WISH_TIMES_NOT_ENOUGH" {
		t.Fatalf("exchange over limit status = %q, want DAILY_WISH_TIMES_NOT_ENOUGH", got)
	}
	if got := env.econBalance(t, pid, 125); got != int64(dailyExchangeMax) {
		t.Fatalf("wish stone balance = %d, want %d", got, dailyExchangeMax)
	}
}

// TestDailyExchangeAllExhaustsInOneRequest 验证 exchange_all:true 一次耗尽可兑次数
//
// TestDailyExchangeAllExhaustsInOneRequest verifies that exchange_all:true exhausts all daily exchanges in a single request
func TestDailyExchangeAllExhaustsInOneRequest(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(21010)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 10, pid)
	if _, _, err := env.e.GrantItem(pid, 124, dailyExchangeFullCost(env.e)); err != nil {
		t.Fatalf("seed fragments: %v", err)
	}
	req := env.econPacket(t, 2602, map[string]any{"exchange_all": true})

	env.e.handleDailyTaskExchange(peer.sess, req)
	rsp := env.econReadUntil(t, peer, 2603)
	if got := econStatus(t, rsp); got != "StatusCode_OK" {
		t.Fatalf("exchange_all status = %q, want OK", got)
	}
	if got, _ := rsp["today_converted"].(float64); got != float64(dailyExchangeMax) {
		t.Fatalf("today_converted = %v, want %d", got, dailyExchangeMax)
	}
	if got, _ := rsp["exchange_times_left"].(float64); got != 0 {
		t.Fatalf("exchange_times_left = %v, want 0", got)
	}
	if got := env.econBalance(t, pid, 125); got != int64(dailyExchangeMax) {
		t.Fatalf("wish stone balance = %d, want %d", got, dailyExchangeMax)
	}
	if got := env.econBalance(t, pid, 124); got != 0 {
		t.Fatalf("fragment balance = %d, want 0", got)
	}

	env.e.handleDailyTaskExchange(peer.sess, req)
	rsp2 := env.econReadUntil(t, peer, 2603)
	if got := econStatus(t, rsp2); got != "StatusCode_DAILY_WISH_TIMES_NOT_ENOUGH" {
		t.Fatalf("second exchange_all status = %q, want DAILY_WISH_TIMES_NOT_ENOUGH", got)
	}
	if got, _ := rsp2["exchange_times_left"].(float64); got != 0 {
		t.Fatalf("second exchange_times_left = %v, want 0", got)
	}
}
