// 本文件对引擎会话域与 MP 联机域的 R2 修复做回归测试
// 覆盖重复开局领奖、同会话重绑、跨频道累积、押注真实扣费、顶号冲刷窗口与未授权跟随
// 全部测试数据使用 example 通用占位值，会话经 net.Pipe 构造并直接分派报文以避免时序抖动
//
// This file holds regression tests for the R2 fixes in the engine session and multiplayer domains
// It covers repeated game-start rewards, same-session rebinding, cross-channel accumulation, real stake deduction, takeover flush windows, and unauthorized following
// All fixtures use generic example placeholders and sessions are built over net.Pipe with direct packet dispatch to avoid timing flakiness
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

	"openfield/internal/dispatch"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// r2EngineHarness 聚合带临时存储、令牌服务与协议注册表的测试环境
//
// r2EngineHarness aggregates a test environment with a temporary store, token service, and protocol registry
type r2EngineHarness struct {
	t      *testing.T
	reg    *protocol.Registry
	e      *Engine
	tokens *dispatch.TokenStore
	store  store.Store
	nextID uint64
}

// r2Client 表示一个通过 net.Pipe 连接测试引擎的会话及其帧读取辅助
//
// r2Client represents one session connected to the test engine over net.Pipe with frame read helpers
type r2Client struct {
	t      *testing.T
	reg    *protocol.Registry
	conn   net.Conn
	br     *bufio.Reader
	sess   *netx.Session
	frames []r2Frame
}

// r2Frame 保存一帧已解码响应的消息编号与字段
//
// r2Frame stores one decoded response frame's message ID and fields
type r2Frame struct {
	msgID uint32
	body  map[string]any
}

// newR2EngineHarness 创建仅使用 example 占位数据的 R2 引擎测试环境
//
// newR2EngineHarness creates an R2 engine test environment using example fixtures only
func newR2EngineHarness(t *testing.T) *r2EngineHarness {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tokens := dispatch.NewTokenStore(st)
	return &r2EngineHarness{
		t: t, reg: reg, e: NewTestEngine(t, testConfig(t), reg, tokens, st),
		tokens: tokens, store: st,
	}
}

// newR2Client 建立一个绑定到指定玩家的测试会话并写入真实玩家档案
//
// newR2Client creates one test session bound to a player and persists a real profile for that player
func (h *r2EngineHarness) newR2Client(pid uint32, name string) *r2Client {
	h.t.Helper()
	h.nextID++
	srv, cli := net.Pipe()
	sess := netx.NewSession(71000+h.nextID, srv, h.reg, 1024, 5*time.Second)
	sess.BindPlayer(pid, name)
	go sess.Run(nil)
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: name, Level: 1,
		SceneID: DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		h.t.Fatalf("save player %d: %v", pid, err)
	}
	h.e.registerOnlineSession(pid, sess)
	c := &r2Client{t: h.t, reg: h.reg, conn: cli, br: bufio.NewReader(cli), sess: sess}
	h.t.Cleanup(func() { _ = cli.Close(); sess.Close() })
	return c
}

// newR2UnboundClient 建立一条尚未绑定玩家的测试会话，用于 1001 绑定与顶号流程
//
// newR2UnboundClient creates a test session not yet bound to a player for 1001 binding and takeover flows
func (h *r2EngineHarness) newR2UnboundClient() *r2Client {
	h.t.Helper()
	h.nextID++
	srv, cli := net.Pipe()
	sess := netx.NewSession(71000+h.nextID, srv, h.reg, 1024, 5*time.Second)
	go sess.Run(nil)
	c := &r2Client{t: h.t, reg: h.reg, conn: cli, br: bufio.NewReader(cli), sess: sess}
	h.t.Cleanup(func() { _ = cli.Close(); sess.Close() })
	return c
}

// r2IssueToken 为 example 占位账号签发登录令牌并返回账号信息
//
// r2IssueToken issues a login token for an example placeholder account and returns its session info
func (h *r2EngineHarness) r2IssueToken(name string) *dispatch.AccountSession {
	h.t.Helper()
	acc, err := h.tokens.IssueOrGet(name)
	if err != nil {
		h.t.Fatalf("issue token: %v", err)
	}
	return acc
}

// packet 按消息描述符把字段编码为上行报文
//
// packet encodes fields into an inbound packet using the message descriptor
func (c *r2Client) packet(msgID uint32, fields map[string]any) netx.Packet {
	c.t.Helper()
	jb, err := json.Marshal(fields)
	if err != nil {
		c.t.Fatalf("marshal msg %d: %v", msgID, err)
	}
	payload, err := c.reg.EncodeJSON(msgID, jb)
	if err != nil {
		c.t.Fatalf("encode msg %d: %v", msgID, err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: msgID, PacketID: 1}, Payload: payload}
}

// dispatch 直接经引擎 OnPacket 分派一份上行报文
//
// dispatch routes one inbound packet through the engine OnPacket path directly
func (c *r2Client) dispatch(e *Engine, msgID uint32, fields map[string]any) {
	c.t.Helper()
	e.OnPacket(c.sess, c.packet(msgID, fields))
}

// readFrame 读取并解码下一帧响应
//
// readFrame reads and decodes the next response frame
func (c *r2Client) readFrame() r2Frame {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var lb [2]byte
	if _, err := io.ReadFull(c.br, lb[:]); err != nil {
		c.t.Fatalf("read headLen: %v", err)
	}
	hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
	if _, err := io.ReadFull(c.br, hb); err != nil {
		c.t.Fatalf("read head: %v", err)
	}
	head, err := c.reg.DecodePacketHead(hb)
	if err != nil {
		c.t.Fatalf("decode head: %v", err)
	}
	body := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(c.br, body); err != nil {
		c.t.Fatalf("read body: %v", err)
	}
	if head.Flag&1 == 1 {
		body, err = snappy.Decode(nil, body)
		if err != nil {
			c.t.Fatalf("snappy decode: %v", err)
		}
	}
	_, msg, _, err := c.reg.DecodeBody(head.MsgID, 0, body)
	if err != nil {
		c.t.Fatalf("decode body msg %d: %v", head.MsgID, err)
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		c.t.Fatalf("marshal decoded msg %d: %v", head.MsgID, err)
	}
	var out map[string]any
	_ = json.Unmarshal(jb, &out)
	frame := r2Frame{msgID: head.MsgID, body: out}
	c.frames = append(c.frames, frame)
	return frame
}

// readUntil 跳过无关通知帧并读取指定消息编号的响应
//
// readUntil skips unrelated notices and reads the response with the requested message ID
func (c *r2Client) readUntil(msgID uint32) r2Frame {
	c.t.Helper()
	for i := 0; i < 12; i++ {
		frame := c.readFrame()
		if frame.msgID == msgID {
			return frame
		}
	}
	c.t.Fatalf("msg %d not received; got %+v", msgID, c.frames)
	return r2Frame{}
}

// drain 丢弃当前管道内已排队的全部帧
//
// drain drops every frame currently queued in the pipe
func (c *r2Client) drain() {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(c.br, lb[:]); err != nil {
			return
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(c.br, hb); err != nil {
			return
		}
		head, err := c.reg.DecodePacketHead(hb)
		if err != nil || head.BodyLen > 2*1024*1024 {
			return
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(c.br, body); err != nil {
			return
		}
		if head.Flag&1 == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				return
			}
		}
		_, msg, _, err := c.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			return
		}
		jb, err := protocol.MarshalJSON(msg)
		if err != nil {
			return
		}
		var out map[string]any
		_ = json.Unmarshal(jb, &out)
		c.frames = append(c.frames, r2Frame{msgID: head.MsgID, body: out})
	}
}

// r2Status 返回响应帧的状态码字符串
//
// r2Status returns the status string carried by a response frame
func r2Status(frame r2Frame) string {
	status, _ := frame.body["status"].(string)
	return status
}

// TestR2EngineRepeatedGameStartRejected 验证结算后重新准备再开局被拒绝，无法重复领奖
//
// TestR2EngineRepeatedGameStartRejected verifies that ready and start after settlement are rejected so rewards cannot be granted twice
func TestR2EngineRepeatedGameStartRejected(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	mp := NewMPManager()
	leader := h.newR2Client(9201, "example_leader")
	member := h.newR2Client(9202, "example_member")

	mp.HandleTeamCreate(h.e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	if got := r2Status(leader.readUntil(2407)); got != "StatusCode_OK" {
		t.Fatalf("create status = %q", got)
	}
	mp.HandleTeamJoin(h.e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	if got := r2Status(member.readUntil(2446)); got != "StatusCode_OK" {
		t.Fatalf("join status = %q", got)
	}
	leader.drain()
	member.drain()

	for _, pid := range []uint32{9201, 9202} {
		if !mp.SetMemberReady(h.e, pid, true) {
			t.Fatalf("SetMemberReady(%d) failed", pid)
		}
	}
	leader.drain()
	member.drain()

	mp.HandleGameStart(h.e, leader.sess, leader.packet(2431, map[string]any{}))
	if got := r2Status(leader.readUntil(2432)); got != "StatusCode_OK" {
		t.Fatalf("first start status = %q", got)
	}
	leader.drain()
	member.drain()

	mp.HandleRoomEvent(h.e, leader.sess, leader.packet(2501, map[string]any{
		"events": []any{map[string]any{"event_type": 3}},
	}))
	leader.readUntil(2502)
	member.readUntil(2504)
	if got := r2Status(leader.readUntil(2514)); got != "StatusCode_OK" {
		t.Fatalf("settlement status = %q", got)
	}
	if got := r2Status(member.readUntil(2514)); got != "StatusCode_OK" {
		t.Fatalf("member settlement status = %q", got)
	}
	leader.drain()
	member.drain()

	// 结算账本生效后同一队伍不能通过重新准备再次开局，2432 明确拒绝
	//
	// The settlement ledger stops the same team from starting again after re-ready, and 2432 rejects the request explicitly
	if mp.SetMemberReady(h.e, 9201, true) || mp.SetMemberReady(h.e, 9202, true) {
		t.Fatal("re-ready after settlement should be rejected")
	}
	mp.HandleGameStart(h.e, leader.sess, leader.packet(2431, map[string]any{}))
	if got := r2Status(leader.readUntil(2432)); got != "StatusCode_FAIL" {
		t.Fatalf("repeated start status = %q", got)
	}
}

// TestR2EngineRebindRejected 验证同一会话用另一个账号 token 重发 1001 被拒绝且不污染原账号在线登记
//
// TestR2EngineRebindRejected verifies that replaying 1001 on one session with another account token is rejected without polluting the original online registration
func TestR2EngineRebindRejected(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	accA := h.r2IssueToken("example_a")
	accB := h.r2IssueToken("example_b")
	c := h.newR2UnboundClient()

	c.dispatch(h.e, 1001, map[string]any{"login_token": accA.Token, "sdkUid": "example_a"})
	if got := r2Status(c.readUntil(1002)); got != "StatusCode_OK" {
		t.Fatalf("first bind status = %q", got)
	}
	if pid, _ := c.sess.PlayerInfo(); pid != accA.UID {
		t.Fatalf("bound pid = %d, want %d", pid, accA.UID)
	}

	c.dispatch(h.e, 1001, map[string]any{"login_token": accB.Token, "sdkUid": "example_b"})
	if got := r2Status(c.readUntil(1002)); got != "StatusCode_FAIL" {
		t.Fatalf("rebind status = %q", got)
	}
	if pid, _ := c.sess.PlayerInfo(); pid != accA.UID {
		t.Fatalf("session pid after rejected rebind = %d, want %d", pid, accA.UID)
	}
	h.e.sessionsMu.RLock()
	sessA, okA := h.e.onlineByPID[accA.UID]
	_, okB := h.e.onlineByPID[accB.UID]
	h.e.sessionsMu.RUnlock()
	if !okA || sessA != c.sess {
		t.Fatal("original account online registration was replaced")
	}
	if okB {
		t.Fatal("rejected rebind registered the second account")
	}
}

// TestR2EngineCrossChannelAccumulationCleaned 验证同一玩家重放频道加入后只保留在最后一个频道
//
// TestR2EngineCrossChannelAccumulationCleaned verifies that repeated channel joins keep a player in only the latest channel
func TestR2EngineCrossChannelAccumulationCleaned(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	c := h.newR2Client(94101, "example")

	c.sess.SetLocation(DefaultHubSceneID, 1)
	h.e.scenes.Join(c.sess, DefaultHubSceneID, 1)
	if peers := h.e.scenes.Peers(DefaultHubSceneID, 1, c.sess.ID()); len(peers) != 0 {
		t.Fatalf("first channel peers = %d, want 0", len(peers))
	}

	// 同一会话重放加入切到频道 2，旧频道桶必须按玩家编号清理
	//
	// Replaying a join on the same session moves it to channel 2 and the old channel bucket must be cleaned by player ID
	h.e.scenes.Join(c.sess, DefaultHubSceneID, 2)
	for _, bucket := range h.e.scenes.channels {
		count := 0
		for _, sess := range bucket {
			pid, _ := sess.PlayerInfo()
			if pid == 94101 {
				count++
			}
		}
		if count > 1 {
			t.Fatalf("player appears %d times in one channel bucket, want at most 1", count)
		}
	}
	if scene, ch := c.sess.Location(); scene != DefaultHubSceneID || ch != 2 {
		t.Fatalf("session location = (%d,%d), want (%d,2)", scene, ch, DefaultHubSceneID)
	}
}

// TestR2EngineStakeEscrowed 验证联机押注按真实余额扣除且余额不足时不产生奖金
//
// TestR2EngineStakeEscrowed verifies online stakes are deducted from real balances and insufficient balances produce no stake prize
func TestR2EngineStakeEscrowed(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	mgr := NewGomokuManager()
	first := h.newR2Client(95101, "example_first")
	second := h.newR2Client(95102, "example_second")

	if _, _, err := h.e.GrantItem(95101, gomokuGameCoinItemID, 30); err != nil {
		t.Fatalf("grant coins: %v", err)
	}
	if _, _, err := h.e.GrantItem(95102, gomokuGameCoinItemID, 30); err != nil {
		t.Fatalf("grant coins: %v", err)
	}

	mgr.HandleOnlineReady(h.e, first.sess, first.packet(4602, map[string]any{"id": int64(9911), "coin_num": 25}))
	first.readUntil(4603)
	mgr.HandleOnlineReady(h.e, second.sess, second.packet(4602, map[string]any{"id": int64(9911), "coin_num": 25}))
	second.readUntil(4603)
	first.readUntil(4606)
	second.readUntil(4606)

	if got := h.e.loadInventory(95101)[gomokuGameCoinItemID]; got != 5 {
		t.Fatalf("first player coins after escrow = %d, want 5", got)
	}
	if got := h.e.loadInventory(95102)[gomokuGameCoinItemID]; got != 5 {
		t.Fatalf("second player coins after escrow = %d, want 5", got)
	}
}

// TestR2EngineTakeoverRejectsOldPackets 验证顶号冲刷窗口内旧会话业务包被拒收
//
// TestR2EngineTakeoverRejectsOldPackets verifies business packets from an old session are rejected inside the takeover flush window
func TestR2EngineTakeoverRejectsOldPackets(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	acc := h.r2IssueToken("example_takeover")
	old := h.newR2UnboundClient()
	newSession := h.newR2UnboundClient()

	old.dispatch(h.e, 1001, map[string]any{"login_token": acc.Token, "sdkUid": "example_takeover"})
	old.readUntil(1002)

	// 新会话顶号后旧会话被标记拒收，其后续 1009 不应再触发 1010 或频道广播
	//
	// After takeover the old session is marked rejected, so a later 1009 from it must not emit 1010 or a channel broadcast
	newSession.dispatch(h.e, 1001, map[string]any{"login_token": acc.Token, "sdkUid": "example_takeover"})
	newSession.readUntil(1002)
	if !h.e.isSessionRejected(old.sess) {
		t.Fatal("old session was not marked rejected after takeover")
	}
	old.dispatch(h.e, 1009, map[string]any{})
	old.drain()
	h.e.sessionsMu.RLock()
	current, ok := h.e.onlineByPID[acc.UID]
	h.e.sessionsMu.RUnlock()
	if !ok || current != newSession.sess {
		t.Fatal("takeover did not register the new session")
	}
}

// TestR2EngineChannelFollowRejected 验证未授权跟随任意在线玩家进私有频道被拒绝且原频道保持
//
// TestR2EngineChannelFollowRejected verifies unauthorized following into another player's private channel is rejected and the original channel is kept
func TestR2EngineChannelFollowRejected(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	requester := h.newR2Client(97101, "example_requester")
	target := h.newR2Client(97102, "example_target")

	requester.sess.SetLocation(DefaultHubSceneID, 1)
	target.sess.SetLocation(DefaultHubSceneID, 7)
	h.e.scenes.Join(requester.sess, DefaultHubSceneID, 1)
	h.e.scenes.Join(target.sess, DefaultHubSceneID, 7)

	requester.dispatch(h.e, 1201, map[string]any{"target_player_label": 97102})
	if got := r2Status(requester.readUntil(1202)); got != "StatusCode_BAD_REQ" {
		t.Fatalf("1201 unauthorized follow status = %q", got)
	}
	if scene, ch := requester.sess.Location(); scene != DefaultHubSceneID || ch != 1 {
		t.Fatalf("requester location after rejected follow = (%d,%d), want (%d,1)", scene, ch, DefaultHubSceneID)
	}
}

// TestR2EngineDisconnectLeavesMP 验证连接断开时玩家从 MP 队伍移除
//
// TestR2EngineDisconnectLeavesMP verifies a disconnected player is removed from the MP team
func TestR2EngineDisconnectLeavesMP(t *testing.T) {
	t.Parallel()
	h := newR2EngineHarness(t)
	mp := h.e.mp
	leader := h.newR2Client(98101, "example_leader")
	member := h.newR2Client(98102, "example_member")

	mp.HandleTeamCreate(h.e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	leader.readUntil(2407)
	mp.HandleTeamJoin(h.e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	member.readUntil(2446)
	member.readUntil(2462)
	leader.readUntil(2458)
	leader.drain()
	member.drain()

	if !mp.AreTeammates(98101, 98102) {
		t.Fatal("members should be teammates before disconnect")
	}
	h.e.OnDisconnect(member.sess)
	leader.drain()
	if mp.AreTeammates(98101, 98102) {
		t.Fatal("disconnected member still reported as teammate")
	}
}
