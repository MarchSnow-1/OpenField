// 本文件对 OpenField 执行端到端二进制协议登录进大厅集成测试，验证 1001->1002->1003->1004->1005->1006/1400/1016 与 1007->1008 全链路帧收发
// 采用标准库 net.Pipe() 构造全双工连接，避免占用本地端口或在受限沙箱与 CI 环境中产生端口竞争；测试数据全部采用 example 通用占位值
//
// This file runs an end-to-end binary protocol lobby login integration test for OpenField covering 1001->1002->1003->1004->1005->1006/1400/1016 and 1007->1008
// It uses stdlib net.Pipe() for deterministic full-duplex framing without binding OS ports in CI or sandboxed environments, using generic example fixtures
package game_test

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/config"
	"openfield/internal/dispatch"
	"openfield/internal/game"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

func TestLobbyLoginAndPingFlow(t *testing.T) {
	t.Parallel()
	reg := sharedClientRegistry(t)

	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	cfg := testConfig(t)
	tokens := dispatch.NewTokenStore(st)
	acc, _ := tokens.IssueOrGet("example")
	engine := game.NewTestEngine(t, cfg, reg, tokens, st)

	srvConn, cliConn := net.Pipe()
	defer cliConn.Close()

	sess := netx.NewSession(1, srvConn, reg, 1024, 5*time.Second)
	go sess.Run(engine)
	defer sess.Close()

	br := bufio.NewReader(cliConn)
	sendReq := func(msgID, pktID uint32, body map[string]any) {
		t.Helper()
		jb, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal json: %v", err)
		}
		pbBytes, err := reg.EncodeJSON(msgID, jb)
		if err != nil {
			t.Fatalf("encode msg %d: %v", msgID, err)
		}
		headBytes, err := reg.EncodePacketHead(protocol.PacketHead{
			MsgID:    msgID,
			BodyLen:  uint32(len(pbBytes)),
			PacketID: pktID,
		})
		if err != nil {
			t.Fatalf("encode head: %v", err)
		}
		frame := make([]byte, 2+len(headBytes)+len(pbBytes))
		binary.BigEndian.PutUint16(frame[0:2], uint16(len(headBytes)))
		copy(frame[2:], headBytes)
		copy(frame[2+len(headBytes):], pbBytes)
		if _, err := cliConn.Write(frame); err != nil {
			t.Fatalf("write frame %d: %v", msgID, err)
		}
	}

	readRsp := func() (protocol.PacketHead, map[string]any) {
		t.Helper()
		_ = cliConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var lb [2]byte
		if _, err := io.ReadFull(br, lb[:]); err != nil {
			t.Fatalf("read headLen: %v", err)
		}
		hlen := int(binary.BigEndian.Uint16(lb[:]))
		hb := make([]byte, hlen)
		if _, err := io.ReadFull(br, hb); err != nil {
			t.Fatalf("read head: %v", err)
		}
		head, err := reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		bb := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(br, bb); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if head.Flag == 1 {
			bb, err = snappy.Decode(nil, bb)
			if err != nil {
				t.Fatalf("snappy decode: %v", err)
			}
		}
		_, msg, _, err := reg.DecodeBody(head.MsgID, 0, bb)
		if err != nil || msg == nil {
			t.Fatalf("decode body msg %d: %v", head.MsgID, err)
		}
		jb, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal decoded json: %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("unmarshal decoded json: %v", err)
		}
		return head, out
	}

	// 1. 1001 登录令牌验证 VerifyLoginTokenReq -> 1002
	//
	// 1. 1001 VerifyLoginTokenReq -> 1002
	sendReq(1001, 0, map[string]any{
		"account_type": 16666,
		"device_uuid":  "example-device-001",
		"login_token":  acc.Token,
		"sdkUid":       "example",
	})
	h, body := readRsp()
	if h.MsgID != 1002 || body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1002 response: head=%+v body=%+v", h, body)
	}

	// 2. 1003 玩家登录 PlayerLoginReq -> 1004
	//
	// 2. 1003 PlayerLoginReq -> 1004
	sendReq(1003, 2, map[string]any{
		"client_version": "2026-10-24-12-00-58",
		"device_uuid":    "example-device-001",
	})
	h, body = readRsp()
	if h.MsgID != 1004 || body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1004 response: head=%+v body=%+v", h, body)
	}

	// 3. 1005 登录主数据 PlayerMainDataReq -> 1006 + 1400 + 1706 + 1940 + 1931 + 1016
	// 登录后还会下发活动初始化快照等附加通知，因此按集齐必需包判定而不是固定帧数
	//
	// 3. 1005 PlayerMainDataReq -> 1006 + 1400 + 1706 + 1940 + 1931 + 1016
	// Extra notices such as activity snapshots follow login, so the check waits until every required packet is seen rather than fixing the frame count
	sendReq(1005, 2, map[string]any{})
	required := []uint32{1006, 1400, 1706, 1940, 1931, 1016}
	requiredSet := make(map[uint32]bool, len(required))
	for _, id := range required {
		requiredSet[id] = true
	}
	seen := make(map[uint32]bool)
	seenRequired := 0
	for i := 0; i < 24 && seenRequired < len(required); i++ {
		h, body = readRsp()
		if body["status"] != "StatusCode_OK" {
			t.Fatalf("msg %d returned non-OK status: %+v", h.MsgID, body)
		}
		if requiredSet[h.MsgID] && !seen[h.MsgID] {
			seenRequired++
		}
		seen[h.MsgID] = true
	}
	for _, id := range required {
		if !seen[id] {
			t.Fatalf("missing expected post-login packet %d (seen=%v)", id, seen)
		}
	}

	// 4. 1007 探活请求 PlayerPingReq -> 1008
	//
	// 4. 1007 PlayerPingReq -> 1008
	sendReq(1007, 3, map[string]any{"client_time_ms": "1700000000000"})
	h, body = readRsp()
	if h.MsgID != 1008 || body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1008 response: head=%+v body=%+v", h, body)
	}

	// 5. 创角流程：1521 选性别 -> 1511 起名与生日 -> 1589 新手引导，并验证写入 SQLite
	//
	// 5. Onboarding flow: 1521 select sex -> 1511 set nickname and birthday -> 1589 tutorial, verifying SQLite persistence
	sendReq(1521, 4, map[string]any{"sex": "ESexType_Female"})
	h, body = readRsp()
	if h.MsgID != 1522 || body["status"] != "StatusCode_OK" || body["sex"] != "ESexType_Female" {
		t.Fatalf("unexpected 1522 response: head=%+v body=%+v", h, body)
	}

	sendReq(1511, 5, map[string]any{"nickName": "ExampleLeader", "birthday": "2001-05-01"})
	h, body = readRsp()
	if h.MsgID != 1512 || body["status"] != "StatusCode_OK" || body["nickName"] != "ExampleLeader" {
		t.Fatalf("unexpected 1512 response: head=%+v body=%+v", h, body)
	}

	sendReq(1589, 6, map[string]any{"tutorial_id": 1001, "tutorial_name": "example_intro"})
	h, body = readRsp()
	if h.MsgID != 1590 || body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1590 response: head=%+v body=%+v", h, body)
	}

	// 6. 引导完成后经由 1201 切换至罗塔广场 9999 并验证持久化
	//
	// 6. Transition from guide scene 100 to Rota Plaza 9999 via 1201 and verify SQLite persistence
	sendReq(1201, 7, map[string]any{"scene_id": 9999, "channel_id": 1})
	h, body = readRsp()
	if h.MsgID != 1202 || body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1202 response: head=%+v body=%+v", h, body)
	}
	h, body = readRsp()
	if h.MsgID != 1016 || body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1016 after scene change: head=%+v body=%+v", h, body)
	}

	saved, err := st.GetPlayer(context.Background(), acc.UID)
	if err != nil {
		t.Fatalf("load persisted player: %v", err)
	}
	if saved.PlayerName != "ExampleLeader" || saved.Birthday != "2001-05-01" || saved.Sex != 2 || saved.SceneID != 9999 {
		t.Fatalf("persisted onboarding fields mismatch: %+v", saved)
	}
}

// w2Harness 聚合一组通过真实 netx 会话接入引擎的测试客户端与协议读写辅助
//
// w2Harness aggregates test clients attached to the engine through real netx sessions with protocol helpers
type w2Harness struct {
	t       *testing.T
	reg     *protocol.Registry
	engine  *game.Engine
	tokens  *dispatch.TokenStore
	store   store.Store
	cfg     *config.Config
	uid     uint64
	clients []*w2Client
}

// w2Client 表示一个通过 net.Pipe 连接到测试引擎的客户端及其已读帧缓冲
//
// w2Client represents one client connected to the test engine over net.Pipe with a buffer of read frames
type w2Client struct {
	t      *testing.T
	conn   net.Conn
	br     *bufio.Reader
	sess   *netx.Session
	reg    *protocol.Registry
	frames []w2Frame
}

// w2Frame 保存一帧已解码的响应消息编号与 JSON 字段
//
// w2Frame stores one decoded response frame's message ID and JSON fields
type w2Frame struct {
	msgID uint32
	body  map[string]any
}

// w2NewHarness 创建带临时 SQLite 存储、协议注册表与令牌服务的测试环境
//
// w2NewHarness creates a test environment with a temporary SQLite store, protocol registry, and token service
func w2NewHarness(t *testing.T) *w2Harness {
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
	cfg := testConfig(t)
	tokens := dispatch.NewTokenStore(st)
	engine := game.NewTestEngine(t, cfg, reg, tokens, st)
	return &w2Harness{t: t, reg: reg, engine: engine, tokens: tokens, store: st, cfg: cfg}
}

// w2NewClient 建立一条走真实 OnPacket 分派的会话并把客户端连接挂到测试清理钩子
//
// w2NewClient creates one session dispatched through the real OnPacket path and registers cleanup for the client connection
func (h *w2Harness) w2NewClient() *w2Client {
	h.t.Helper()
	h.uid++
	srv, cli := net.Pipe()
	sess := netx.NewSession(h.uid, srv, h.reg, 1024, 5*time.Second)
	go sess.Run(h.engine)
	c := &w2Client{t: h.t, conn: cli, br: bufio.NewReader(cli), sess: sess, reg: h.reg}
	h.clients = append(h.clients, c)
	h.t.Cleanup(func() {
		_ = cli.Close()
		sess.Close()
	})
	return c
}

// w2Send 按给定消息编号、包序号和 seq_id 编码并写入一帧上行请求
//
// w2Send encodes and writes one inbound request frame with the given message ID, packet ID, and seq_id
func (c *w2Client) w2Send(msgID, pktID, seqID uint32, body map[string]any) {
	c.t.Helper()
	jb, err := json.Marshal(body)
	if err != nil {
		c.t.Fatalf("marshal request %d: %v", msgID, err)
	}
	pb, err := c.reg.EncodeJSON(msgID, jb)
	if err != nil {
		c.t.Fatalf("encode request %d: %v", msgID, err)
	}
	hb, err := c.reg.EncodePacketHead(protocol.PacketHead{
		MsgID: msgID, BodyLen: uint32(len(pb)), PacketID: pktID, SeqID: seqID,
	})
	if err != nil {
		c.t.Fatalf("encode head %d: %v", msgID, err)
	}
	frame := make([]byte, 2+len(hb)+len(pb))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(hb)))
	copy(frame[2:], hb)
	copy(frame[2+len(hb):], pb)
	if _, err := c.conn.Write(frame); err != nil {
		c.t.Fatalf("write frame %d: %v", msgID, err)
	}
}

// w2ReadFrame 读取并解码下一帧响应，按配置处理 snappy 压缩
//
// w2ReadFrame reads and decodes the next response frame, handling snappy compression when present
func (c *w2Client) w2ReadFrame() w2Frame {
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
	pb := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(c.br, pb); err != nil {
		c.t.Fatalf("read body: %v", err)
	}
	if head.Flag&1 == 1 {
		pb, err = snappy.Decode(nil, pb)
		if err != nil {
			c.t.Fatalf("snappy decode: %v", err)
		}
	}
	_, msg, _, err := c.reg.DecodeBody(head.MsgID, 0, pb)
	if err != nil || msg == nil {
		c.t.Fatalf("decode body msg %d: %v", head.MsgID, err)
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		c.t.Fatalf("marshal decoded msg %d: %v", head.MsgID, err)
	}
	var body map[string]any
	if err := json.Unmarshal(jb, &body); err != nil {
		c.t.Fatalf("unmarshal decoded msg %d: %v", head.MsgID, err)
	}
	frame := w2Frame{msgID: head.MsgID, body: body}
	c.frames = append(c.frames, frame)
	return frame
}

// w2ReadUntil 顺序读取帧直到指定消息编号出现，最多跳过三十二帧
//
// w2ReadUntil reads frames until the wanted message ID appears, skipping at most thirty-two frames
func (c *w2Client) w2ReadUntil(msgID uint32) w2Frame {
	c.t.Helper()
	for i := 0; i < 32; i++ {
		f := c.w2ReadFrame()
		if f.msgID == msgID {
			return f
		}
	}
	c.t.Fatalf("msg %d not received; got %+v", msgID, c.frames)
	return w2Frame{}
}

// w2TryReadFrame 在短时间内尝试读取一帧，超时返回 ok=false 而不终止测试
//
// w2TryReadFrame tries to read one frame briefly and returns ok=false on timeout without failing the test
func (c *w2Client) w2TryReadFrame(timeout time.Duration) (w2Frame, bool) {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	var lb [2]byte
	if _, err := io.ReadFull(c.br, lb[:]); err != nil {
		return w2Frame{}, false
	}
	hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
	if _, err := io.ReadFull(c.br, hb); err != nil {
		return w2Frame{}, false
	}
	head, err := c.reg.DecodePacketHead(hb)
	if err != nil {
		return w2Frame{}, false
	}
	pb := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(c.br, pb); err != nil {
		return w2Frame{}, false
	}
	if head.Flag&1 == 1 {
		pb, err = snappy.Decode(nil, pb)
		if err != nil {
			return w2Frame{}, false
		}
	}
	_, msg, _, err := c.reg.DecodeBody(head.MsgID, 0, pb)
	if err != nil || msg == nil {
		return w2Frame{}, false
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		return w2Frame{}, false
	}
	var body map[string]any
	if err := json.Unmarshal(jb, &body); err != nil {
		return w2Frame{}, false
	}
	frame := w2Frame{msgID: head.MsgID, body: body}
	c.frames = append(c.frames, frame)
	return frame, true
}

// w2DrainSilence 在短时间内排空剩余帧并断言没有指定编号的帧
//
// w2DrainSilence drains any remaining frames briefly and asserts that no frame with the given ID arrived
func (c *w2Client) w2DrainSilence(t *testing.T, forbidden uint32) {
	t.Helper()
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
		if _, err := io.ReadFull(c.br, make([]byte, head.BodyLen)); err != nil {
			return
		}
		if head.MsgID == forbidden {
			t.Fatalf("unexpected msg %d after dedup or fallback", forbidden)
		}
	}
}

// w2Login 执行 1001/1003 握手并返回账号 UID，seq_id 使用零值跳过去重
//
// w2Login performs the 1001/1003 handshake and returns the account UID, using zero seq_id to skip dedup
func (c *w2Client) w2Login(token string) uint32 {
	c.t.Helper()
	c.w2Send(1001, 1, 0, map[string]any{"login_token": token, "sdkUid": "example"})
	if f := c.w2ReadUntil(1002); f.body["status"] != "StatusCode_OK" {
		c.t.Fatalf("unexpected 1002: %+v", f.body)
	}
	c.w2Send(1003, 2, 0, map[string]any{})
	f := c.w2ReadUntil(1004)
	if f.body["status"] != "StatusCode_OK" {
		c.t.Fatalf("unexpected 1004: %+v", f.body)
	}
	return asUint32Simple(f.body["analysis_account_id"])
}

// asUint32Simple 将 JSON 解码后的字符串或浮点数字段转为 uint32
//
// asUint32Simple converts a JSON-decoded string or float field into a uint32
func asUint32Simple(v any) uint32 {
	switch x := v.(type) {
	case float64:
		return uint32(x)
	case string:
		var n uint64
		for _, ch := range x {
			if ch < '0' || ch > '9' {
				break
			}
			n = n*10 + uint64(ch-'0')
		}
		return uint32(n)
	default:
		return 0
	}
}

// asFloatVec 将 JSON 解码后的数字数组转换为浮点切片
//
// asFloatVec converts a JSON-decoded array of numbers into a float slice
func asFloatVec(v any) []float64 {
	arr, _ := v.([]any)
	out := make([]float64, 0, len(arr))
	for _, item := range arr {
		switch x := item.(type) {
		case float64:
			out = append(out, x)
		case string:
			f, _ := strconv.ParseFloat(x, 64)
			out = append(out, f)
		}
	}
	return out
}

// TestReconnectSeqIdempotencyAndTakeover 验证 seq_id 幂等去重、重连回填与同账号顶号闭环
//
// TestReconnectSeqIdempotencyAndTakeover verifies seq_id dedup, reconnect echo fields, and same-account session takeover
func TestReconnectSeqIdempotencyAndTakeover(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example")
	client := h.w2NewClient()
	uid := client.w2Login(acc.Token)
	if uid != acc.UID {
		t.Fatalf("login uid mismatch: got %d want %d", uid, acc.UID)
	}

	// 同一 seq_id 的业务请求只执行一次，第二次被幂等闸丢弃
	// A gameplay request with one seq_id executes once and the second copy is dropped by the idempotency gate
	const duplicateSeq uint32 = 7001
	client.w2Send(1443, 10, duplicateSeq, map[string]any{})
	client.w2ReadUntil(1444)
	client.w2Send(1443, 10, duplicateSeq, map[string]any{})
	client.w2DrainSilence(t, 1444)

	// 本进程内已有该玩家的真实序号记录，重连包回填 is_reconnect 与 reconnect_success
	// The process already holds a real sequence record for this player, so the reconnect packet echoes is_reconnect and reconnect_success
	client.w2Send(1003, 11, 0, map[string]any{
		"is_reconnect": true, "client_seq_id": duplicateSeq, "server_seq_id": 8100,
	})
	rsp := client.w2ReadUntil(1004)
	if rsp.body["is_reconnect"] != true || rsp.body["reconnect_success"] != true {
		t.Fatalf("reconnect flags mismatch: %+v", rsp.body)
	}
	if got := asUint32Simple(rsp.body["client_seq_id"]); got != duplicateSeq {
		t.Fatalf("client_seq_id = %d want %d", got, duplicateSeq)
	}
	if got := asUint32Simple(rsp.body["server_seq_id"]); got != 8100 {
		t.Fatalf("server_seq_id = %d want %d", got, 8100)
	}

	// 重连后再次重放相同 seq_id 仍被拦截，证明去重窗口跨重连保持
	// Resending the same seq_id after reconnect is still dropped, showing the dedup window survives reconnect
	client.w2Send(1443, 13, duplicateSeq, map[string]any{})
	client.w2DrainSilence(t, 1444)

	// 新会话登录同账号触发顶号，旧会话收到 1010 并关闭
	// A new session logging in with the same account triggers takeover, and the old session receives 1010 and closes
	oldSess := client.sess
	newClient := h.w2NewClient()
	newClient.w2Send(1001, 12, 0, map[string]any{"login_token": acc.Token, "sdkUid": "example"})
	offline := client.w2ReadUntil(1010)
	if offline.body["reason"] != "PlayerOfflineReason_ANOTHER_LOGIN" {
		t.Fatalf("unexpected offline reason: %+v", offline.body)
	}
	newRsp := newClient.w2ReadUntil(1002)
	if newRsp.body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected new session 1002: %+v", newRsp.body)
	}

	// 旧会话关闭后在线映射仍指向新会话
	// After the old session closes, the online mapping still points to the new session
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		found := false
		for _, info := range h.engine.OnlinePlayers() {
			if info.PlayerID == acc.UID && info.SessionID == newClient.sess.ID() {
				found = true
				break
			}
		}
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("onlineByPID[%d] does not point to new session after takeover (old=%v new=%v)", acc.UID, oldSess.ID(), newClient.sess.ID())
}

// TestSceneSnapshotAndEnterBroadcast 验证 1016 全量快照与 1208 仅向他人广播的严排规则
//
// TestSceneSnapshotAndEnterBroadcast verifies the full 1016 snapshot and the rule that 1208 is broadcast only to peers
func TestSceneSnapshotAndEnterBroadcast(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	firstAcc, _ := h.tokens.IssueOrGet("example_first")
	firstToken := firstAcc.Token
	secondAcc, _ := h.tokens.IssueOrGet("example_second")
	secondToken := secondAcc.Token
	first := h.w2NewClient()
	second := h.w2NewClient()

	first.w2Login(firstToken)
	first.w2Send(1005, 3, 0, map[string]any{})
	read1016 := func(c *w2Client) w2Frame {
		c.t.Helper()
		// 登录后先到的是活动初始化快照等通知，1016 排在它们之后，因此窗口放宽到 40 帧
		//
		// Activity snapshots and other notices precede 1016 after login, so the window is widened to 40 frames
		for i := 0; i < 40; i++ {
			f := c.w2ReadFrame()
			if f.msgID == 1016 {
				return f
			}
		}
		c.t.Fatalf("1016 not received")
		return w2Frame{}
	}
	firstSnap := read1016(first)
	first.w2DrainSilence(t, 1016)

	secondUID := second.w2Login(secondToken)
	second.w2Send(1005, 4, 0, map[string]any{})
	secondSnap := read1016(second)
	data, ok := secondSnap.body["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 data missing: %+v", secondSnap.body)
	}
	for _, key := range []string{"tod_time", "sceneGardenData"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("1016 snapshot missing %s: %+v", key, data)
		}
	}
	// weatherType 为枚举字段且晴天取值为零，proto3 零值不在线上字节出现，解码镜像中该键缺省即表示晴天
	// weatherType is an enum whose sunny value is zero, so proto3 omits it on the wire and its absence in the decoded mirror means sunny
	if weather, ok := data["weatherType"]; ok && weather != "WeatherType_SUNNY" && weather != "WeatherType_RAINY" {
		t.Fatalf("unexpected weatherType in 1016: %v", weather)
	}
	if firstSnap.body["status"] != "StatusCode_OK" {
		t.Fatalf("first 1016 status mismatch: %+v", firstSnap.body)
	}

	// 新玩家出生点取自 ScenesConfigAsset.json 的主城 9999 首个 Born 点 ×100
	// The new player's spawn comes from the first Born entry of hub 9999 in ScenesConfigAsset.json times 100
	players, _ := data["players"].([]any)
	if len(players) != 2 {
		t.Fatalf("1016 should carry two players, got %d", len(players))
	}
	self := findPlayerByPID(t, players, secondUID)
	team, _ := self["team"].(map[string]any)
	char1, _ := team["char1"].(map[string]any)
	pos, _ := char1["Pos"].(map[string]any)
	selfCoords := asFloatVec([]any{pos["x"], pos["y"], pos["z"]})
	if len(selfCoords) != 3 || selfCoords[0] < 2400 || selfCoords[0] > 2430 || selfCoords[1] >= 0 || selfCoords[2] < 950 || selfCoords[2] > 970 {
		t.Fatalf("new player spawn is not hub 9999 Born[0] (2415,-1,960): %v", selfCoords)
	}
	found := false
	for _, raw := range players {
		p, ok := raw.(map[string]any)
		if !ok || asUint32Simple(p["player_id"]) == 0 {
			continue
		}
		team, _ := p["team"].(map[string]any)
		char1, _ := team["char1"].(map[string]any)
		pos, _ := char1["Pos"].(map[string]any)
		coords := asFloatVec([]any{pos["x"], pos["y"], pos["z"]})
		if len(coords) == 3 && coords[0] > 2400 && coords[0] < 2430 && coords[1] < 0 && coords[2] > 950 && coords[2] < 970 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no player spawn near hub 9999 Born[0] (2415,-1,960): %+v", players)
	}

	// 新玩家 ENTER 广播的 1208 只发给同频道他人，不发给 player_id 等于本人的会话
	// The ENTER broadcast 1208 goes only to peers in the same channel and not to the session whose player_id matches the actor
	enterDeadline := time.Now().Add(2 * time.Second)
	var enter w2Frame
	for time.Now().Before(enterDeadline) {
		f, ok := first.w2TryReadFrame(100 * time.Millisecond)
		if !ok {
			continue
		}
		if f.msgID == 1208 {
			enter = f
			break
		}
	}
	if enter.msgID != 1208 {
		t.Fatalf("peer did not receive ENTER 1208; got %+v", first.frames)
	}
	if !strings.Contains(fmt.Sprint(enter.body), "SceneActionType_ENTER") {
		t.Fatalf("expected ENTER action in 1208: %+v", enter.body)
	}
	entries, _ := enter.body["data"].([]any)
	if len(entries) != 1 {
		t.Fatalf("1208 data should have one entry: %+v", enter.body)
	}
	entry, _ := entries[0].(map[string]any)
	if actor := asUint32Simple(entry["player_id"]); actor != secondUID {
		t.Fatalf("1208 actor pid = %d want %d: %+v", actor, secondUID, enter.body)
	}
	// 本人侧排空后不得收到 player_id 等于自身的 1208
	// After draining the actor's connection, no 1208 with the actor's player_id may appear
	second.w2DrainSilence(t, 1208)
}

// TestFreshReloginClearsSeqDedupWindow 验证非重连的全新重新登录会清空旧会话序号窗口并正常放行从 1 起步的请求
//
// TestFreshReloginClearsSeqDedupWindow verifies that a fresh login with is_reconnect=false clears the prior seq dedup window so seq numbers starting from 1 are accepted again
func TestFreshReloginClearsSeqDedupWindow(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, err := h.tokens.Register("example_relogin", "pass1234")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	first := h.w2NewClient()
	uid := first.w2Login(acc.Token)
	first.w2Send(1443, 10, 45, map[string]any{})
	f1 := first.w2ReadUntil(1444)
	if f1.body["status"] != "StatusCode_OK" {
		t.Fatalf("first session 1444 status = %v, want StatusCode_OK", f1.body["status"])
	}
	_ = first.conn.Close()

	second := h.w2NewClient()
	second.w2Login(acc.Token)
	second.w2Send(2555, 11, 45, map[string]any{
		"search_type": "PhotoSearchType_TODAY",
		"endIndex":    8,
	})
	f2 := second.w2ReadUntil(2556)
	if f2.body["status"] != "StatusCode_OK" {
		t.Fatalf("second fresh session (uid=%d) 2556 status = %v, want StatusCode_OK", uid, f2.body["status"])
	}
}

// w2ReconnectFlags 发送一次 1003 重连请求并返回 1004 中的重连标记与序号
//
// w2ReconnectFlags sends one 1003 reconnect request and returns the reconnect flags and sequence fields from 1004
func (c *w2Client) w2ReconnectFlags(pktID uint32, clientSeq, serverSeq uint32) (bool, bool, uint32, uint32) {
	c.t.Helper()
	c.w2Send(1003, pktID, 0, map[string]any{
		"is_reconnect": true, "client_seq_id": clientSeq, "server_seq_id": serverSeq,
	})
	f := c.w2ReadUntil(1004)
	isReconnect, _ := f.body["is_reconnect"].(bool)
	success, _ := f.body["reconnect_success"].(bool)
	return isReconnect, success, asUint32Simple(f.body["client_seq_id"]), asUint32Simple(f.body["server_seq_id"])
}

// TestReconnectWithoutSessionFallsBackToFullLoad 验证重启后空去重器遇到重连包时返回 false，客户端因此回退走完整加载流程
//
// TestReconnectWithoutSessionFallsBackToFullLoad verifies that an empty deduper after restart returns false on reconnect so the client falls back to a full load
func TestReconnectWithoutSessionFallsBackToFullLoad(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example")
	client := h.w2NewClient()
	client.w2Login(acc.Token)

	// 全新登录未产生任何非零序号记录，模拟服务端重启后去重器为空
	// The fresh login produced no non-zero sequence record, mimicking an empty deduper after restart
	isReconnect, success, clientSeq, serverSeq := client.w2ReconnectFlags(20, 165, 0)
	if !isReconnect || success {
		t.Fatalf("restart reconnect should report success=false, got is_reconnect=%v success=%v", isReconnect, success)
	}
	if clientSeq != 165 || serverSeq != 0 {
		t.Fatalf("client_seq_id=%d server_seq_id=%d want 165/0", clientSeq, serverSeq)
	}

	// 回退后同一序号不被去重误丢，1005 仍能拿到完整主数据
	// After fallback the same sequence is not dropped by dedup and 1005 still returns the full main data
	client.w2Send(1443, 21, 165, map[string]any{})
	if f := client.w2ReadUntil(1444); f.body["status"] != "StatusCode_OK" {
		t.Fatalf("post-fallback 1444 status = %v", f.body["status"])
	}
	client.w2Send(1005, 22, 0, map[string]any{})
	if f := client.w2ReadUntil(1006); f.body["status"] != "StatusCode_OK" {
		t.Fatalf("post-fallback 1006 status = %v", f.body["status"])
	}
}

// TestReconnectWithActiveSessionSucceeds 验证本进程内已有真实序号记录时重连返回 true
//
// TestReconnectWithActiveSessionSucceeds verifies that reconnect returns true when the process holds a real sequence record
func TestReconnectWithActiveSessionSucceeds(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example")
	client := h.w2NewClient()
	client.w2Login(acc.Token)

	client.w2Send(1443, 30, 88, map[string]any{})
	client.w2ReadUntil(1444)
	isReconnect, success, clientSeq, serverSeq := client.w2ReconnectFlags(31, 88, 200)
	if !isReconnect || !success {
		t.Fatalf("active reconnect should report success=true, got is_reconnect=%v success=%v", isReconnect, success)
	}
	if clientSeq != 88 || serverSeq != 200 {
		t.Fatalf("client_seq_id=%d server_seq_id=%d want 88/200", clientSeq, serverSeq)
	}
}

// TestReconnectAfterOfflineFallsBackToFullLoad 验证 1009 主动下线后再次重连返回 false
//
// TestReconnectAfterOfflineFallsBackToFullLoad verifies that reconnect after a 1009 explicit offline returns false
func TestReconnectAfterOfflineFallsBackToFullLoad(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example")
	client := h.w2NewClient()
	client.w2Login(acc.Token)
	client.w2Send(1443, 40, 77, map[string]any{})
	client.w2ReadUntil(1444)

	client.w2Send(1009, 41, 0, map[string]any{})
	// 1009 的处理器先回 1010 再关闭连接，1010 是否可读取决于写入与关闭的先后
	// 因此先把剩余帧读空，再断言连接确实结束，直接读两字节可能命中 1010 的帧头
	//
	// The 1009 handler replies 1010 and then closes, so whether 1010 is observable depends on write and close ordering
	// Drain the remaining frames first and then assert the connection really ends, since reading two bytes may hit the 1010 frame header
	for i := 0; i < 8; i++ {
		f, ok := client.w2TryReadFrame(200 * time.Millisecond)
		if !ok {
			break
		}
		if f.msgID != 1010 {
			t.Fatalf("unexpected msg %d after explicit offline", f.msgID)
		}
	}
	// 连接结束后的读取会立即失败，超时则说明连接仍然开着
	// A read fails immediately once the connection ends, so a timeout means it is still open
	_ = client.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	var probe [1]byte
	_, readErr := io.ReadFull(client.br, probe[:])
	if readErr == nil {
		t.Fatal("old session kept sending after explicit offline")
	}
	if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
		t.Fatal("old session stayed open after explicit offline")
	}

	// 1009 会关闭当前会话，因此重新建立一条会话完成登录与重连探测
	// Because 1009 closes the current session, a fresh session performs the login and reconnect probe
	reconnectClient := h.w2NewClient()
	reconnectClient.w2Send(1001, 42, 0, map[string]any{"login_token": acc.Token, "sdkUid": "example"})
	if f := reconnectClient.w2ReadUntil(1002); f.body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1002 after offline: %+v", f.body)
	}
	_, success, _, _ := reconnectClient.w2ReconnectFlags(43, 77, 0)
	if success {
		t.Fatal("reconnect after explicit offline should report success=false")
	}
}

// TestNonHubSceneKeepsOwnSpawn 验证非主城场景的 1016 玩家出生点不被主城 9999 覆盖
//
// TestNonHubSceneKeepsOwnSpawn verifies that a non-hub scene's 1016 player spawn is not overwritten by hub 9999
func TestNonHubSceneKeepsOwnSpawn(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example")
	client := h.w2NewClient()
	client.w2Login(acc.Token)

	// 切换至场景 1，其定点出生点为 (638, 98, 4822)，与主城 (2415, -1, 960) 不同
	// Switch to scene 1, whose fixed-point spawn is (638, 98, 4822) and differs from hub (2415, -1, 960)
	client.w2Send(1201, 50, 0, map[string]any{"scene_id": 1, "channel_id": 1})
	if f := client.w2ReadUntil(1202); f.body["status"] != "StatusCode_OK" {
		t.Fatalf("unexpected 1202: %+v", f.body)
	}
	var snap w2Frame
	for i := 0; i < 10; i++ {
		f := client.w2ReadFrame()
		if f.msgID == 1016 {
			snap = f
			break
		}
	}
	if snap.msgID != 1016 {
		t.Fatal("1016 not received after scene change")
	}
	data, ok := snap.body["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 data missing: %+v", snap.body)
	}
	players, _ := data["players"].([]any)
	if len(players) != 1 {
		t.Fatalf("1016 should carry one player, got %d", len(players))
	}
	p, _ := players[0].(map[string]any)
	team, _ := p["team"].(map[string]any)
	char1, _ := team["char1"].(map[string]any)
	pos, _ := char1["Pos"].(map[string]any)
	coords := asFloatVec([]any{pos["x"], pos["y"], pos["z"]})
	if len(coords) != 3 || coords[0] != 638 || coords[1] != 98 || coords[2] != 4822 {
		t.Fatalf("scene 1 spawn should be (638,98,4822), got %v", coords)
	}
}

// findPlayerByPID 在玩家快照数组中查找给定玩家编号对应的条目
//
// findPlayerByPID finds the entry matching a player ID in a snapshot player array
func findPlayerByPID(t *testing.T, players []any, pid uint32) map[string]any {
	t.Helper()
	for _, raw := range players {
		p, _ := raw.(map[string]any)
		if p != nil && asUint32Simple(p["player_id"]) == pid {
			return p
		}
	}
	t.Fatalf("player %d not found in snapshot", pid)
	return nil
}

// TestUnauthenticated1003Rejected 验证跳过 1001 直接发 1003 时返回 ACCOUNT_UNAUTH 而不自动铸造共享账号
//
// TestUnauthenticated1003Rejected verifies that a 1003 sent without 1001 returns ACCOUNT_UNAUTH instead of auto-minting a shared account
func TestUnauthenticated1003Rejected(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	client := h.w2NewClient()
	client.w2Send(1003, 1, 0, map[string]any{})
	rsp := client.w2ReadUntil(1004)
	if rsp.body["status"] != "StatusCode_ACCOUNT_UNAUTH" {
		t.Fatalf("unauthenticated 1004 status = %v, want StatusCode_ACCOUNT_UNAUTH", rsp.body["status"])
	}
	if len(h.engine.OnlinePlayers()) != 0 {
		t.Fatalf("unauthenticated login should not register an online player, got %+v", h.engine.OnlinePlayers())
	}
}

// TestShopInitNoticeCarriesPlayerShop 验证 1005 推送的 1706 携带 playerShop 字段
//
// TestShopInitNoticeCarriesPlayerShop verifies that the 1706 push from 1005 carries the playerShop field
func TestShopInitNoticeCarriesPlayerShop(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	acc, _ := h.tokens.IssueOrGet("example_shop")
	client := h.w2NewClient()
	client.w2Login(acc.Token)
	client.w2Send(1005, 3, 0, map[string]any{})
	shop := client.w2ReadUntil(1706)
	if shop.body["status"] != "StatusCode_OK" {
		t.Fatalf("1706 status = %v, want StatusCode_OK", shop.body["status"])
	}
	if _, ok := shop.body["playerShop"]; !ok {
		t.Fatalf("1706 missing playerShop: %+v", shop.body)
	}
}

// TestClientLogAuthRequiresIssuedToken 验证 2201 仅接受 1004 签发的随机令牌，重复登录会作废旧令牌
//
// TestClientLogAuthRequiresIssuedToken verifies that 2201 accepts only the random token issued in 1004 and that a fresh login invalidates the old token
func TestClientLogAuthRequiresIssuedToken(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example_log")
	client := h.w2NewClient()
	client.w2Send(1001, 1, 0, map[string]any{"login_token": acc.Token, "sdkUid": "example"})
	client.w2ReadUntil(1002)
	client.w2Send(1003, 2, 0, map[string]any{})
	loginRsp := client.w2ReadUntil(1004)
	token, _ := loginRsp.body["client_log_server_token"].(string)
	if token == "" || token == "openfield-log-token" {
		t.Fatalf("1004 should carry a fresh random log token, got %q", token)
	}

	client.w2Send(2201, 3, 0, map[string]any{
		"player_id": asUint32Simple(loginRsp.body["analysis_account_id"]), "log_server_token": token,
	})
	if rsp := client.w2ReadUntil(2202); rsp.body["status"] != "StatusCode_OK" {
		t.Fatalf("2202 with issued token status = %v, want StatusCode_OK", rsp.body["status"])
	}
	client.w2Send(2201, 4, 0, map[string]any{
		"player_id": asUint32Simple(loginRsp.body["analysis_account_id"]), "log_server_token": "example-invalid-token",
	})
	if rsp := client.w2ReadUntil(2202); rsp.body["status"] != "StatusCode_INVALID_TOKEN" {
		t.Fatalf("2202 with invalid token status = %v, want StatusCode_INVALID_TOKEN", rsp.body["status"])
	}

	// 未认证会话即使携带随意 token 也不得绕过校验
	// An unauthenticated session must not pass validation even with an arbitrary token
	guest := h.w2NewClient()
	guest.w2Send(2201, 5, 0, map[string]any{"log_server_token": token})
	if rsp := guest.w2ReadUntil(2202); rsp.body["status"] != "StatusCode_INVALID_TOKEN" {
		t.Fatalf("unauthenticated 2202 status = %v, want StatusCode_INVALID_TOKEN", rsp.body["status"])
	}
}

// TestChangeSceneChannelAppliesTeleport 验证 1201 携带的 pos/rot 在切频道 1016 中生效
//
// TestChangeSceneChannelAppliesTeleport verifies that the pos/rot carried by 1201 takes effect in the post-switch 1016
func TestChangeSceneChannelAppliesTeleport(t *testing.T) {
	t.Parallel()
	h := w2NewHarness(t)
	acc, _ := h.tokens.IssueOrGet("example_teleport")
	client := h.w2NewClient()
	client.w2Login(acc.Token)
	client.w2Send(1201, 3, 0, map[string]any{
		"scene_id": 9999, "channel_id": 1,
		"pos": map[string]any{"x": 1234, "y": 56, "z": 7890},
		"rot": map[string]any{"x": 0, "y": 90, "z": 0},
	})
	if rsp := client.w2ReadUntil(1202); rsp.body["status"] != "StatusCode_OK" {
		t.Fatalf("1202 status = %v, want StatusCode_OK", rsp.body["status"])
	}
	snap := client.w2ReadUntil(1016)
	data, ok := snap.body["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 data missing: %+v", snap.body)
	}
	players, _ := data["players"].([]any)
	if len(players) != 1 {
		t.Fatalf("1016 should carry one player, got %d", len(players))
	}
	self := findPlayerByPID(t, players, acc.UID)
	team, _ := self["team"].(map[string]any)
	char1, _ := team["char1"].(map[string]any)
	pos, _ := char1["Pos"].(map[string]any)
	coords := asFloatVec([]any{pos["x"], pos["y"], pos["z"]})
	if len(coords) != 3 || coords[0] != 1234 || coords[1] != 56 || coords[2] != 7890 {
		t.Fatalf("1201 teleport coordinates not applied in 1016: %v", coords)
	}
}
