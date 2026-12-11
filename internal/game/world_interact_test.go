// 本文件对大世界交互物状态机执行协议级单元测试，覆盖椅子与载具座位互斥、座位变更广播、断线清理、篝火近距拒绝、1208 本人过滤、1016 快照字段与按场景全量种子化
// 全部使用 net.Pipe 内存连接与通用 example 占位数据，不依赖真实账号、域名或本机绝对路径
//
// This file runs protocol-level unit tests for the world interaction state machine, covering chair and vehicle seat exclusivity, seat change broadcasts, disconnect cleanup, campfire proximity rejection, 1208 self filtering, 1016 snapshot fields, and per-scene full seeding
// It uses in-memory net.Pipe connections and generic example fixtures without real accounts, domains, or machine-specific absolute paths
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

	"openfield/internal/dispatch"
	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// worldTestHarness 聚合单测所需的引擎、注册表、场景管理器与交互管理器
//
// worldTestHarness groups the engine, registry, scene manager, and interaction manager used by tests
type worldTestHarness struct {
	reg     *protocol.Registry
	engine  *Engine
	scenes  *SceneManager
	manager *WorldInteractManager
	store   store.Store
}

// newWorldTestHarness 构造隔离的测试环境，使用临时 SQLite 库与 example 通用占位账号
//
// newWorldTestHarness builds an isolated test environment with a temporary SQLite database and generic example fixture account
func newWorldTestHarness(t *testing.T) *worldTestHarness {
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

	tokens := dispatch.NewTokenStore(st)
	_, _ = tokens.IssueOrGet("example")
	engine := NewTestEngine(t, testConfig(t), reg, tokens, st)
	engine.SetTables(gamedata.Empty())
	return &worldTestHarness{
		reg:     reg,
		engine:  engine,
		scenes:  engine.scenes,
		manager: NewWorldInteractManager(),
		store:   st,
	}
}

// worldTestPeer 表示一条通过 net.Pipe 绑定的测试客户端会话
//
// worldTestPeer represents one test client session bound through net.Pipe
type worldTestPeer struct {
	sess   *netx.Session
	client net.Conn
	reader *bufio.Reader
}

// newWorldTestPeer 创建一条绑定到指定玩家与场景频道的会话并加入测试场景管理器
//
// newWorldTestPeer creates a session bound to the given player and scene channel and joins it to the test scene manager
func newWorldTestPeer(t *testing.T, h *worldTestHarness, id uint64, pid uint32, sceneID, channelID uint32) *worldTestPeer {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	sess := netx.NewSession(id, serverConn, h.reg, 1024, 5*time.Second)
	sess.BindPlayer(pid, "example")
	sess.SetLocation(sceneID, channelID)
	h.scenes.Join(sess, sceneID, channelID)
	go sess.Run(&discardHandler{})
	t.Cleanup(func() {
		sess.Close()
		_ = clientConn.Close()
	})
	return &worldTestPeer{sess: sess, client: clientConn, reader: bufio.NewReader(clientConn)}
}

// discardHandler 吞掉会话读协程收到的入站报文，单测只关注服务端出站帧
//
// discardHandler swallows inbound packets from the session read loop because tests only inspect server frames
type discardHandler struct{}

func (*discardHandler) OnConnect(*netx.Session)             {}
func (*discardHandler) OnDisconnect(*netx.Session)          {}
func (*discardHandler) OnPacket(*netx.Session, netx.Packet) {}

// requestPacket 构造一条携带请求字段的 netx.Packet，供交互管理器处理器直接调用
//
// requestPacket builds a netx.Packet carrying request fields for direct calls to interaction handlers
func requestPacket(t *testing.T, h *worldTestHarness, msgID, packetID uint32, body map[string]any) netx.Packet {
	t.Helper()
	jb, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request %d: %v", msgID, err)
	}
	payload, err := h.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode request %d: %v", msgID, err)
	}
	return netx.Packet{
		Head:    protocol.PacketHead{MsgID: msgID, PacketID: packetID},
		Payload: payload,
	}
}

// readFrame 从客户端管道读取一条服务端下发报文并按注册表解码为字段名 JSON
//
// readFrame reads one server frame from the client pipe and decodes it into field-name JSON via the registry
func readFrame(t *testing.T, h *worldTestHarness, p *worldTestPeer) (uint32, map[string]any) {
	t.Helper()
	_ = p.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	var lb [2]byte
	if _, err := io.ReadFull(p.reader, lb[:]); err != nil {
		t.Fatalf("read frame length: %v", err)
	}
	hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
	if _, err := io.ReadFull(p.reader, hb); err != nil {
		t.Fatalf("read frame head: %v", err)
	}
	head, err := h.reg.DecodePacketHead(hb)
	if err != nil {
		t.Fatalf("decode head: %v", err)
	}
	body := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(p.reader, body); err != nil {
		t.Fatalf("read frame body: %v", err)
	}
	if head.Flag == 1 {
		body, err = snappy.Decode(nil, body)
		if err != nil {
			t.Fatalf("snappy decode: %v", err)
		}
	}
	_, msg, _, err := h.reg.DecodeBody(head.MsgID, 0, body)
	if err != nil {
		t.Fatalf("decode body %d: %v", head.MsgID, err)
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal body %d: %v", head.MsgID, err)
	}
	var out map[string]any
	if err := json.Unmarshal(jb, &out); err != nil {
		t.Fatalf("unmarshal body %d: %v", head.MsgID, err)
	}
	return head.MsgID, out
}

// readFrameWant 读取下一条报文并断言消息编号
//
// readFrameWant reads the next frame and asserts its message ID
func readFrameWant(t *testing.T, h *worldTestHarness, p *worldTestPeer, want uint32) map[string]any {
	t.Helper()
	msgID, body := readFrame(t, h, p)
	if msgID != want {
		t.Fatalf("expected msg %d, got %d body=%v", want, msgID, body)
	}
	return body
}

// TestResolveDefaultSpawnAndLiveZombieGuard 验证出生点表与 live 缓存的频道归属约束
//
// TestResolveDefaultSpawnAndLiveZombieGuard verifies the spawn table and channel-membership guard for live cache entries
func TestResolveDefaultSpawnAndLiveZombieGuard(t *testing.T) {
	t.Parallel()
	pos, rot := ResolveDefaultSpawn(DefaultHubSceneID)
	if pos != (ScenePos{X: 2415, Y: -1, Z: 960}) || rot != (SceneRot{Y: 4436}) {
		t.Fatalf("unexpected hub spawn: pos=%+v rot=%+v", pos, rot)
	}
	fieldPos, fieldRot := ResolveDefaultSpawn(1)
	if fieldPos != (ScenePos{X: 638, Y: 98, Z: 4822}) || fieldRot != (SceneRot{Y: 27000}) {
		t.Fatalf("unexpected field spawn: pos=%+v rot=%+v", fieldPos, fieldRot)
	}

	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 99, 10099, 9999, 1)
	h.scenes.Leave(peer.sess)
	h.scenes.UpdateLiveState(peer.sess.ID(), ScenePos{X: 1, Y: 2, Z: 3}, true, SceneRot{}, false, 0, nil)
	h.scenes.SetMusicalItem(peer.sess.ID(), 1234, 5678, nil)
	if _, ok := h.scenes.GetLiveState(peer.sess.ID()); ok {
		t.Fatal("offline session must not create a live entry")
	}
}

// sitChairReq 构造 1801 SceneSitChairReq 报文
//
// sitChairReq builds a 1801 SceneSitChairReq packet
func sitChairReq(t *testing.T, h *worldTestHarness, chairID int64, seatID int32, isSit bool) netx.Packet {
	t.Helper()
	return requestPacket(t, h, 1801, 1, map[string]any{"chairId": chairID, "seatId": seatID, "isSit": isSit})
}

// sitVehicleReq 构造 2765 SceneSitVehicleReq 报文，载具 ID 走 uint32 字段
//
// sitVehicleReq builds a 2765 SceneSitVehicleReq packet with a uint32 vehicle ID
func sitVehicleReq(t *testing.T, h *worldTestHarness, vehicleID uint32, seatID int32, isSit bool) netx.Packet {
	t.Helper()
	return requestPacket(t, h, 2765, 1, map[string]any{"chairId": vehicleID, "seatId": seatID, "isSit": isSit})
}

// assertSeatState 断言 1802/2766 座位状态包的字段
// chairId 与 seatId 走 readInt64Field，兼容 protojson 把 int64 编码成字符串的行为
//
// assertSeatState asserts the fields of a 1802/2766 seat state frame
// chairId and seatId go through readInt64Field so protojson int64 strings decode correctly
func assertSeatState(t *testing.T, frame map[string]any, status string, playerID uint32, chairID int64, seatID int32, isSit bool) {
	t.Helper()
	if got, _ := frame["status"].(string); got != status {
		t.Fatalf("status = %v, want %s (body=%v)", frame["status"], status, frame)
	}
	if got := readUint32Field(frame, "playerId"); got != playerID {
		t.Fatalf("playerId = %v, want %d (body=%v)", frame["playerId"], playerID, frame)
	}
	if got := readInt64Field(frame, "chairId"); got != chairID {
		t.Fatalf("chairId = %v, want %d (body=%v)", frame["chairId"], chairID, frame)
	}
	if got := readInt64Field(frame, "seatId"); got != int64(seatID) {
		t.Fatalf("seatId = %v, want %d (body=%v)", frame["seatId"], seatID, frame)
	}
	// proto3 省略取值为 false 的字段，缺省即代表 isSit=false
	//
	// proto3 omits fields holding false, so a missing isSit means false
	gotIsSit, _ := frame["isSit"].(bool)
	if gotIsSit != isSit {
		t.Fatalf("isSit = %v, want %v (body=%v)", frame["isSit"], isSit, frame)
	}
}

// expectNoFrame 断言会话在等待窗口内没有收到任何报文，用于验证广播不会重复推给请求者本人
//
// expectNoFrame asserts the session receives no frame within the wait window, proving a broadcast never duplicates itself to the requester
func expectNoFrame(t *testing.T, p *worldTestPeer) {
	t.Helper()
	_ = p.client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var lb [2]byte
	if _, err := io.ReadFull(p.reader, lb[:]); err == nil {
		t.Fatalf("session %d unexpectedly received a frame", p.sess.ID())
	}
}

// TestSitChairBroadcastsToChannelPeers 验证 A 坐下后本人收到 1802 回包、同频道 B 收到广播且 A 不会收到两遍
//
// TestSitChairBroadcastsToChannelPeers verifies A gets the 1802 reply, B gets the broadcast, and A never receives it twice
func TestSitChairBroadcastsToChannelPeers(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	sitter := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.manager.HandleSitChair(h.engine, sitter.sess, sitChairReq(t, h, 9001, 1, true))

	assertSeatState(t, readFrameWant(t, h, sitter, 1802), "StatusCode_OK", 10001, 9001, 1, true)
	notice := readFrameWant(t, h, peer, 1802)
	assertSeatState(t, notice, "StatusCode_OK", 10001, 9001, 1, true)
	expectNoFrame(t, sitter)
}

// TestSitChairStandUpClearsMismatchedSeat 验证起身时 seatId 与实际占用不一致仍按 chairId 清理并广播真实座位号
//
// TestSitChairStandUpClearsMismatchedSeat verifies stand-up clears the seat by chair ID even when seatId differs and broadcasts the real seat
func TestSitChairStandUpClearsMismatchedSeat(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	sitter := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.manager.HandleSitChair(h.engine, sitter.sess, sitChairReq(t, h, 9001, 1, true))
	readFrameWant(t, h, sitter, 1802)
	readFrameWant(t, h, peer, 1802)

	h.manager.HandleSitChair(h.engine, sitter.sess, sitChairReq(t, h, 9001, 3, false))
	assertSeatState(t, readFrameWant(t, h, sitter, 1802), "StatusCode_OK", 10001, 9001, 1, false)
	assertSeatState(t, readFrameWant(t, h, peer, 1802), "StatusCode_OK", 10001, 9001, 1, false)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 9999, 1, nil, nil)
	if chairs, _ := snapshot["chairInfoList"].([]map[string]any); len(chairs) != 0 {
		t.Fatalf("chair seat must be released after stand up, got %v", chairs)
	}
}

// TestSitChairTakenKeepsOccupancy 验证抢座失败只回 isSit=false 并通知观看端取消姿态，原占用不受影响
//
// TestSitChairTakenKeepsOccupancy verifies a failed grab replies with isSit=false, cancels the pose for viewers, and keeps the holder's seat
func TestSitChairTakenKeepsOccupancy(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	holder := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	intruder := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.manager.HandleSitChair(h.engine, holder.sess, sitChairReq(t, h, 9001, 1, true))
	readFrameWant(t, h, holder, 1802)
	readFrameWant(t, h, intruder, 1802)

	h.manager.HandleSitChair(h.engine, intruder.sess, sitChairReq(t, h, 9001, 1, true))
	assertSeatState(t, readFrameWant(t, h, intruder, 1802), "StatusCode_ChairSeatTaken", 10002, 9001, 1, false)

	// 失败分支向其他玩家发 1970，字段与 proto 定义一致
	//
	// The failure path sends 1970 to the other peers with fields defined by the proto
	cancel := readFrameWant(t, h, holder, 1970)
	if got := readUint32Field(cancel, "fromPlayerId"); got != 10002 {
		t.Fatalf("1970 fromPlayerId = %v, want 10002 (body=%v)", cancel["fromPlayerId"], cancel)
	}
	if got := readUint32Field(cancel, "actionId"); got != 0 {
		t.Fatalf("1970 actionId = %v, want 0 (body=%v)", cancel["actionId"], cancel)
	}

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, holder.sess, 9999, 1, nil, nil)
	chairs, _ := snapshot["chairInfoList"].([]map[string]any)
	if len(chairs) != 1 {
		t.Fatalf("holder seat must survive a failed grab, got %v", chairs)
	}
	if pid, _ := chairs[0]["playerId"].(uint32); pid != 10001 {
		t.Fatalf("holder seat must keep player 10001, got %v", chairs[0])
	}
}

// TestSitChairSwitchReleasesOldSeat 验证换座位自动释放旧座位，椅子之间与椅子到载具都先广播 isSit=false
//
// TestSitChairSwitchReleasesOldSeat verifies switching seats releases the old one, broadcasting isSit=false for both chair-to-chair and chair-to-vehicle moves
func TestSitChairSwitchReleasesOldSeat(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	sitter := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.manager.HandleSitChair(h.engine, sitter.sess, sitChairReq(t, h, 9001, 1, true))
	readFrameWant(t, h, sitter, 1802)
	readFrameWant(t, h, peer, 1802)

	h.manager.HandleSitChair(h.engine, sitter.sess, sitChairReq(t, h, 9002, 1, true))
	assertSeatState(t, readFrameWant(t, h, sitter, 1802), "StatusCode_OK", 10001, 9002, 1, true)
	assertSeatState(t, readFrameWant(t, h, peer, 1802), "StatusCode_OK", 10001, 9001, 1, false)
	assertSeatState(t, readFrameWant(t, h, peer, 1802), "StatusCode_OK", 10001, 9002, 1, true)

	// 换到载具时椅子座位一并释放，同频道玩家先收到 1802 isSit=false 再收到 2766 isSit=true
	//
	// Moving to a vehicle also frees the chair seat, so peers see 1802 isSit=false before 2766 isSit=true
	h.manager.HandleSitVehicle(h.engine, sitter.sess, sitVehicleReq(t, h, 2048, 1, true))
	assertSeatState(t, readFrameWant(t, h, sitter, 2766), "StatusCode_OK", 10001, 2048, 1, true)
	assertSeatState(t, readFrameWant(t, h, peer, 1802), "StatusCode_OK", 10001, 9002, 1, false)
	assertSeatState(t, readFrameWant(t, h, peer, 2766), "StatusCode_OK", 10001, 2048, 1, true)
}

// TestSitSeatReleasedOnPlayerLeave 验证 ReleasePlayer 清理椅子与载具座位时向同频道广播 isSit=false
//
// TestSitSeatReleasedOnPlayerLeave verifies ReleasePlayer broadcasts isSit=false for both chair and vehicle seats
func TestSitSeatReleasedOnPlayerLeave(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	leaver := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.manager.HandleSitChair(h.engine, leaver.sess, sitChairReq(t, h, 9001, 1, true))
	readFrameWant(t, h, leaver, 1802)
	readFrameWant(t, h, peer, 1802)

	h.manager.ReleasePlayer(h.engine, 9999, 1, 10001)
	assertSeatState(t, readFrameWant(t, h, peer, 1802), "StatusCode_OK", 10001, 9001, 1, false)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 9999, 1, nil, nil)
	if chairs, _ := snapshot["chairInfoList"].([]map[string]any); len(chairs) != 0 {
		t.Fatalf("seat must be gone after ReleasePlayer, got %v", chairs)
	}
}

// TestReleaseChairByIDClearsSeats 验证 ReleaseChairByID 清理同一把椅子上的全部座位并逐条广播 1802
//
// TestReleaseChairByIDClearsSeats verifies ReleaseChairByID clears every seat on one chair and broadcasts one 1802 per seat
func TestReleaseChairByIDClearsSeats(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	first := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	second := newWorldTestPeer(t, h, 2, 10002, 9999, 1)
	observer := newWorldTestPeer(t, h, 3, 10003, 9999, 1)

	h.manager.HandleSitChair(h.engine, first.sess, sitChairReq(t, h, 9001, 1, true))
	h.manager.HandleSitChair(h.engine, second.sess, sitChairReq(t, h, 9001, 2, true))
	readFrameWant(t, h, first, 1802)
	readFrameWant(t, h, second, 1802)
	readFrameWant(t, h, second, 1802)
	readFrameWant(t, h, observer, 1802)
	readFrameWant(t, h, observer, 1802)

	h.manager.ReleaseChairByID(h.engine, 9999, 1, 9001)
	assertSeatState(t, readFrameWant(t, h, observer, 1802), "StatusCode_OK", 10001, 9001, 1, false)
	assertSeatState(t, readFrameWant(t, h, observer, 1802), "StatusCode_OK", 10002, 9001, 2, false)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, observer.sess, 9999, 1, nil, nil)
	if chairs, _ := snapshot["chairInfoList"].([]map[string]any); len(chairs) != 0 {
		t.Fatalf("ReleaseChairByID must clear every seat on the chair, got %v", chairs)
	}
}

// TestSitVehicleBroadcastsAndReleasesOnLeave 验证 2765/2766 的同频道广播、按载具 ID 清理与离场释放广播
//
// TestSitVehicleBroadcastsAndReleasesOnLeave verifies 2765/2766 channel broadcasts, seat cleanup by vehicle ID, and the release broadcast on leave
func TestSitVehicleBroadcastsAndReleasesOnLeave(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	driver := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	peer := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.manager.HandleSitVehicle(h.engine, driver.sess, sitVehicleReq(t, h, 2048, 1, true))
	assertSeatState(t, readFrameWant(t, h, driver, 2766), "StatusCode_OK", 10001, 2048, 1, true)
	assertSeatState(t, readFrameWant(t, h, peer, 2766), "StatusCode_OK", 10001, 2048, 1, true)
	expectNoFrame(t, driver)

	// 起身传的 seatId 与实际占用不一致时仍按载具 ID 清理，广播使用真实座位号
	//
	// Stand-up clears seats by vehicle ID even with a mismatched seatId and broadcasts the real seat
	h.manager.HandleSitVehicle(h.engine, driver.sess, sitVehicleReq(t, h, 2048, 2, false))
	assertSeatState(t, readFrameWant(t, h, driver, 2766), "StatusCode_OK", 10001, 2048, 1, false)
	assertSeatState(t, readFrameWant(t, h, peer, 2766), "StatusCode_OK", 10001, 2048, 1, false)

	h.manager.HandleSitVehicle(h.engine, driver.sess, sitVehicleReq(t, h, 2048, 1, true))
	readFrameWant(t, h, driver, 2766)
	readFrameWant(t, h, peer, 2766)

	h.manager.ReleasePlayer(h.engine, 9999, 1, 10001)
	assertSeatState(t, readFrameWant(t, h, peer, 2766), "StatusCode_OK", 10001, 2048, 1, false)
}

// TestCampFireTooCloseRejected 验证 2 米内第二座篝火被 StatusCode_CAMP_FIRE_TOO_CLOSE 拒绝
//
// TestCampFireTooCloseRejected verifies a second campfire within two metres is rejected with StatusCode_CAMP_FIRE_TOO_CLOSE
func TestCampFireTooCloseRejected(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	near := requestPacket(t, h, 1913, 1, map[string]any{
		"pos":      map[string]any{"x": 2415, "y": -1, "z": 960},
		"rot":      map[string]any{"x": 0, "y": 4436, "z": 0},
		"actionId": 7001,
	})

	h.manager.HandlePlaceCampFire(h.engine, peer.sess, near)
	if rsp := readFrameWant(t, h, peer, 1914); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("first campfire expected OK, got %v", rsp)
	}
	readFrameWant(t, h, peer, 1916)

	// 水平距离 1 米：x 差 100，小于 2 米的平方阈值
	//
	// One metre apart: x differs by 100, below the two-metre squared threshold
	closeBy := requestPacket(t, h, 1913, 2, map[string]any{
		"pos":      map[string]any{"x": 2515, "y": -1, "z": 960},
		"rot":      map[string]any{"x": 0, "y": 4436, "z": 0},
		"actionId": 7001,
	})
	h.manager.HandlePlaceCampFire(h.engine, peer.sess, closeBy)
	if rsp := readFrameWant(t, h, peer, 1914); rsp["status"] != "StatusCode_CAMP_FIRE_TOO_CLOSE" {
		t.Fatalf("expected CAMP_FIRE_TOO_CLOSE, got %v", rsp)
	}
}

// TestMoonSpotPlaceAndEmotionMoonDedup 验证月影点枚举解析与情绪月亮重复交互防重
//
// TestMoonSpotPlaceAndEmotionMoonDedup verifies moon spot enum parsing and emotion moon duplicate-interaction rejection
func TestMoonSpotPlaceAndEmotionMoonDedup(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	place := requestPacket(t, h, 2743, 1, map[string]any{
		"operate": "OperateType_Place",
		"data": map[string]any{
			"id":          1001,
			"instance_id": 1,
			"pos":         map[string]any{"x": 2415, "y": -1, "z": 960},
			"rot":         map[string]any{"y": 4436},
			"create_time": 1,
		},
	})
	h.manager.HandlePlaceMoonSpot(h.engine, peer.sess, place)
	if rsp := readFrameWant(t, h, peer, 2744); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("moon spot place expected OK, got %v", rsp)
	}
	readFrameWant(t, h, peer, 2746)
	readFrameWant(t, h, peer, 2580)

	interact := requestPacket(t, h, 2581, 2, map[string]any{"emotionMoonId": 7001})
	h.manager.HandleEmotionMoonInteract(h.engine, peer.sess, interact)
	if rsp := readFrameWant(t, h, peer, 2582); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("first emotion moon interaction expected OK, got %v", rsp)
	}
	h.manager.HandleEmotionMoonInteract(h.engine, peer.sess, interact)
	if rsp := readFrameWant(t, h, peer, 2582); rsp["status"] != "StatusCode_ALREADY_COLLECTED" {
		t.Fatalf("duplicate interaction expected ALREADY_COLLECTED, got %v", rsp)
	}
}

// TestActionStudyAndWeather 验证动作学习解锁与天气广播
//
// TestActionStudyAndWeather verifies action study unlock and weather broadcast
func TestActionStudyAndWeather(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	study := requestPacket(t, h, 2209, 1, map[string]any{"playerId": 10001, "actionId": 2007})
	h.manager.HandleActionStudy(h.engine, peer.sess, study)
	readFrameWant(t, h, peer, 2210)
	if notice := readFrameWant(t, h, peer, 2212); notice["actionId"] != float64(2007) {
		t.Fatalf("expected actionId 2007 in 2212, got %v", notice)
	}

	h.manager.SetWeather(h.engine, 9999, 1, 1)
	if notice := readFrameWant(t, h, peer, 1918); notice["weatherType"] != "WeatherType_RAINY" {
		t.Fatalf("expected RAINY in 1918, got %v", notice)
	}
}

// TestBroadcastSceneActionSkipsActor 验证 1208 广播不向 player_id 等于本人的会话发送
//
// TestBroadcastSceneActionSkipsActor verifies 1208 broadcasts skip the session whose player ID equals the actor
func TestBroadcastSceneActionSkipsActor(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	actor := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	other := newWorldTestPeer(t, h, 2, 10002, 9999, 1)

	h.scenes.BroadcastSceneAction([]*netx.Session{actor.sess, other.sess}, 10001, []map[string]any{
		{"action_type": "SceneActionType_ENTER"},
	})

	// 本人侧不应收到 1208，他人侧应收到一条
	//
	// The actor must not receive 1208 while the other peer receives exactly one
	_ = actor.client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var lb [2]byte
	if _, err := io.ReadFull(actor.reader, lb[:]); err == nil {
		t.Fatalf("actor unexpectedly received a frame")
	}
	body := readFrameWant(t, h, other, 1208)
	entries, _ := body["data"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected one 1208 entry, got %v", body)
	}
	entry := entries[0].(map[string]any)
	if pid, _ := entry["player_id"].(float64); uint32(pid) != 10001 {
		t.Fatalf("expected actor player_id 10001, got %v", entry["player_id"])
	}
}

// TestBuildSceneDataSnapshotFields 验证 1016 快照的必填字段全部填充且可被协议编码
//
// TestBuildSceneDataSnapshotFields verifies all required 1016 snapshot fields are populated and protocol-encodable
func TestBuildSceneDataSnapshotFields(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	seed := newWorldTestPeer(t, h, 1, 10001, 1, 1)
	player := BuildScenePlayer(10001, "example")

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, seed.sess, 1, 1, []map[string]any{player}, nil)
	required := []string{
		"sceneId", "channelId", "channel_label", "players", "tod_time", "weatherType",
		"collections", "gatherLimits", "sceneGardenData", "chairInfoList", "vehicleInfoList",
		"campFires", "moonSpots", "m_p_beacons", "placedCharacters", "roomDecorList",
		"areas", "challenges", "riddles", "flags", "flagIds", "dungeons", "treasureBoxes",
	}
	for _, key := range required {
		if _, ok := snapshot[key]; !ok {
			t.Fatalf("missing 1016 field %s in %v", key, snapshot)
		}
	}
	if garden, ok := snapshot["sceneGardenData"].(map[string]any); !ok || len(garden) != 0 {
		t.Fatalf("sceneGardenData must be a non-nil empty object, got %v", snapshot["sceneGardenData"])
	}
	if tod, ok := snapshot["tod_time"].(uint32); !ok || tod >= 86400 {
		t.Fatalf("tod_time out of range: %v", snapshot["tod_time"])
	}
	jb, err := json.Marshal(map[string]any{"status": "StatusCode_OK", "data": snapshot})
	if err != nil {
		t.Fatalf("marshal 1016 snapshot: %v", err)
	}
	if _, err := h.reg.EncodeJSON(1016, jb); err != nil {
		t.Fatalf("encode 1016 snapshot: %v", err)
	}
}

// TestSceneDataGatherLimitsFollowConfig 验证 1016 采集上限按场景 GatherRuleID 与 Gather 工具类型生成
//
// TestSceneDataGatherLimitsFollowConfig verifies that 1016 gather limits follow the scene GatherRuleID and Gather tool types
func TestSceneDataGatherLimitsFollowConfig(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	peer := newWorldTestPeer(t, h, 1, 10022, 1, 1)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 1, 1, nil, nil)
	limits, ok := snapshot["gatherLimits"].([]map[string]any)
	if !ok || len(limits) == 0 {
		t.Fatalf("1016 gatherLimits must be populated: %v", snapshot["gatherLimits"])
	}
	byType := make(map[uint32]map[string]any, len(limits))
	for _, limit := range limits {
		typ := readUint32Field(limit, "gatherType")
		if typ == 0 || byType[typ] != nil {
			t.Fatalf("duplicate or invalid gatherType in 1016: %v", limits)
		}
		byType[typ] = limit
	}
	// 场景 1 的 GatherRuleID 为 1，规则中 WoodNum=50、StoneNum=15、LuckyFinishwoodNum=50
	// Scene 1 points to GatherRuleID 1, whose WoodNum is 50, StoneNum is 15, and LuckyFinishwoodNum is 50
	for _, tc := range []struct {
		gatherType uint32
		limitNum   uint32
		luckyNum   uint32
	}{
		{1, 50, 50},
		{2, 15, 10},
		{3, 15, 10},
	} {
		limit := byType[tc.gatherType]
		if limit == nil {
			t.Fatalf("1016 gatherLimits missing configured type %d: %v", tc.gatherType, limits)
		}
		if got := readUint32Field(limit, "gatherLimitNum"); got != tc.limitNum {
			t.Fatalf("type %d gatherLimitNum = %d, want %d", tc.gatherType, got, tc.limitNum)
		}
		if got := readUint32Field(limit, "luckyGatherLimitNum"); got != tc.luckyNum {
			t.Fatalf("type %d luckyGatherLimitNum = %d, want %d", tc.gatherType, got, tc.luckyNum)
		}
	}
	if len(limits) != len(gatherTypesFromConfig(h.engine.tables)) {
		t.Fatalf("1016 gatherLimits should cover every configured tool type: %v", limits)
	}
	jb, err := json.Marshal(map[string]any{"status": "StatusCode_OK", "data": snapshot})
	if err != nil {
		t.Fatalf("marshal 1016 snapshot: %v", err)
	}
	if _, err := h.reg.EncodeJSON(1016, jb); err != nil {
		t.Fatalf("encode 1016 snapshot with configured gatherLimits: %v", err)
	}
}

// assertCollectionRoundTrip 验证 collections 载荷经 EncodeJSON 与 DecodeBody 后字段不丢失
//
// assertCollectionRoundTrip verifies collection payloads keep every field after EncodeJSON and DecodeBody
func assertCollectionRoundTrip(t *testing.T, h *worldTestHarness, msgID uint32, body map[string]any) map[string]any {
	t.Helper()
	jb, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal msg %d: %v", msgID, err)
	}
	payload, err := h.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode msg %d: %v", msgID, err)
	}
	_, msg, _, err := h.reg.DecodeBody(msgID, 0, payload)
	if err != nil {
		t.Fatalf("decode msg %d: %v", msgID, err)
	}
	decoded, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal decoded msg %d: %v", msgID, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decoded, &out); err != nil {
		t.Fatalf("unmarshal decoded msg %d: %v", msgID, err)
	}
	return out
}

// TestCollectingAndRewardProtobufRoundTrip 验证 1741/1742、1743/1744 与 1016.collections 的真实字段结构
//
// TestCollectingAndRewardProtobufRoundTrip verifies the real field layout for 1741/1742, 1743/1744, and 1016.collections
func TestCollectingAndRewardProtobufRoundTrip(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	collectReq := requestPacket(t, h, 1741, 1, map[string]any{"itemId": uint32(10499002)})
	h.engine.handleCollecting(peer.sess, collectReq)
	rsp := readFrameWant(t, h, peer, 1742)
	collections, ok := rsp["collections"].([]any)
	if !ok || len(collections) == 0 {
		t.Fatalf("1742 missing collections: %v", rsp)
	}
	group := collections[0].(map[string]any)
	if typ, _ := group["type"].(float64); uint32(typ) != 4 {
		t.Fatalf("expected collection type 4 for item 10499002, got %v", group)
	}
	itemMap, ok := group["itemMap"].(map[string]any)
	if !ok {
		t.Fatalf("missing itemMap: %v", group)
	}
	entry, ok := itemMap["10499002"].(map[string]any)
	if !ok || entry["itemId"] != float64(10499002) {
		t.Fatalf("unexpected collection entry: %v", entry)
	}
	if status, _ := entry["status"].(string); status != "" && status != "NotReward" {
		t.Fatalf("unexpected collection status: %v", entry)
	}
	if lvl, _ := group["level"].(float64); lvl != 1 {
		t.Fatalf("expected level 1 after one collection, got %v", group)
	}

	// 重复拾取不再发奖，collections 仍返回最新结构
	//
	// A duplicate collect grants no reward but still returns the latest collections layout
	h.engine.handleCollecting(peer.sess, collectReq)
	repeat := readFrameWant(t, h, peer, 1742)
	if items, _ := repeat["items"].([]any); len(items) != 0 {
		t.Fatalf("duplicate collect must not grant rewards, got %v", repeat)
	}

	rewardReq := requestPacket(t, h, 1743, 2, map[string]any{"itemId": uint32(10499002)})
	h.engine.handleCollectionReward(peer.sess, rewardReq)
	rewardRsp := readFrameWant(t, h, peer, 1744)
	data, ok := rewardRsp["collectionRewardData"].(map[string]any)
	if !ok || data["itemId"] != float64(10499002) || data["status"] != "Reward" {
		t.Fatalf("unexpected collectionRewardData: %v", rewardRsp)
	}

	// 1016 复用同一结构，已领取的收集物保持 Reward 态
	//
	// 1016 reuses the same layout so a rewarded collection stays in Reward state
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 9999, 1, nil, nil)
	joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
	dataMap, ok := joined["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 missing data after round trip: %v", joined)
	}
	collections, ok = dataMap["collections"].([]any)
	if !ok || len(collections) == 0 {
		t.Fatalf("1016 missing collections after round trip: %v", dataMap)
	}
	group = collections[0].(map[string]any)
	itemMap = group["itemMap"].(map[string]any)
	entry = itemMap["10499002"].(map[string]any)
	if entry["status"] != "Reward" {
		t.Fatalf("expected Reward status in 1016 after reward, got %v", entry)
	}
	if exp, _ := group["exp"].(float64); exp != 0 {
		t.Fatalf("expected exp zero, got %v", group)
	}
}

// TestSceneGardenDataForOwnerChannel 验证进入主人频道时 1016.sceneGardenData 返回昵称与真实家具
//
// TestSceneGardenDataForOwnerChannel verifies 1016.sceneGardenData carries the owner name and real furniture when entering an owner channel
func TestSceneGardenDataForOwnerChannel(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerUID uint32 = 1000002
	owner := &store.PlayerProfile{
		PlayerID:   ownerUID,
		PlayerName: "example",
		SceneID:    DefaultHubSceneID,
		ChannelID:  ownerUID,
	}
	if err := h.store.SavePlayer(context.Background(), owner); err != nil {
		t.Fatalf("save owner profile: %v", err)
	}
	garden := GardenState{
		NextFurnitureID: 1002,
		IsOpen:          true,
		LikeNums:        7,
		Schemes:         make(map[uint32]GardenScheme),
		PlacedChars:     make(map[uint32]bool),
		Furniture: []GardenFurnitureItem{
			{
				FurnitureID:     1001,
				FurnitureItemID: 5041605,
				LayerNum:        1,
				Pos:             map[string]any{"x": 1858, "z": -332},
				Rot:             map[string]any{"y": 31857},
			},
		},
	}
	h.engine.saveGarden(ownerUID, garden)

	viewer := newWorldTestPeer(t, h, 1, 10001, DefaultHubSceneID, ownerUID)
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, viewer.sess, DefaultHubSceneID, ownerUID, []map[string]any{BuildScenePlayer(ownerUID, "example")}, nil)
	joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
	dataMap, ok := joined["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 missing data after round trip: %v", joined)
	}
	gardenData, ok := dataMap["sceneGardenData"].(map[string]any)
	if !ok {
		t.Fatalf("sceneGardenData missing or empty: %v", dataMap["sceneGardenData"])
	}
	if name, _ := gardenData["gardenName"].(string); name != "example" {
		t.Fatalf("expected gardenName example, got %v", gardenData)
	}
	if likes, _ := gardenData["likesNum"].(string); likes != "7" {
		t.Fatalf("expected likesNum 7, got %v", gardenData)
	}
	furnitureMap, ok := gardenData["gardenFurnitureInfoMap"].(map[string]any)
	if !ok {
		t.Fatalf("missing gardenFurnitureInfoMap: %v", gardenData)
	}
	entry, ok := furnitureMap["1001"].(map[string]any)
	if !ok || entry["rotation"] == nil {
		t.Fatalf("missing furniture rotation after round trip: %v", entry)
	}
}

// TestSceneDataNoticeVehicleSeatInfoRoundTrip 验证 1016 在载具座位已占用时能用真实 descriptor 完成编码解码往返
// descriptor 中 seatInfo 为 map<int32,uint32>，编码前必须是座位号字符串到玩家 UID 的 JSON 对象
//
// TestSceneDataNoticeVehicleSeatInfoRoundTrip verifies 1016 encodes and decodes with a real descriptor when a vehicle seat is occupied
// Since seatInfo is a map<int32,uint32> in the descriptor, it must be a JSON object mapping decimal seat numbers to player UIDs before encoding
func TestSceneDataNoticeVehicleSeatInfoRoundTrip(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	viewer := newWorldTestPeer(t, h, 1, 10001, 1, 1)
	sitReq := requestPacket(t, h, 2765, 1, map[string]any{
		"chairId": uint32(2048),
		"seatId":  int64(2),
		"isSit":   true,
	})
	h.manager.HandleSitVehicle(h.engine, viewer.sess, sitReq)
	if rsp := readFrameWant(t, h, viewer, 2766); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("sit vehicle expected OK, got %v", rsp)
	}

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, viewer.sess, 1, 1, nil, nil)
	vehicles, ok := snapshot["vehicleInfoList"].([]map[string]any)
	if !ok || len(vehicles) != 1 {
		t.Fatalf("expected one vehicle in snapshot, got %v", snapshot["vehicleInfoList"])
	}
	seats, ok := vehicles[0]["seatInfo"].(map[string]uint32)
	if !ok || seats["2"] != 10001 {
		t.Fatalf("unexpected seatInfo map before encoding: %v", vehicles[0]["seatInfo"])
	}

	jb, err := json.Marshal(map[string]any{"status": "StatusCode_OK", "data": snapshot})
	if err != nil {
		t.Fatalf("marshal 1016 snapshot with vehicle: %v", err)
	}
	payload, err := h.reg.EncodeJSON(1016, jb)
	if err != nil {
		t.Fatalf("encode 1016 snapshot with occupied vehicle must succeed: %v", err)
	}
	_, msg, _, err := h.reg.DecodeBody(1016, 0, payload)
	if err != nil {
		t.Fatalf("decode 1016 snapshot with occupied vehicle: %v", err)
	}
	decodedJSON, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal decoded 1016: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(decodedJSON, &out); err != nil {
		t.Fatalf("unmarshal decoded 1016: %v", err)
	}
	dataMap, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 missing data after round trip: %v", out)
	}
	decodedVehicles, ok := dataMap["vehicleInfoList"].([]any)
	if !ok || len(decodedVehicles) != 1 {
		t.Fatalf("1016 missing vehicleInfoList after round trip: %v", dataMap["vehicleInfoList"])
	}
	decodedSeats, ok := decodedVehicles[0].(map[string]any)["seatInfo"].(map[string]any)
	if !ok || decodedSeats["2"] != float64(10001) {
		t.Fatalf("1016 seat mapping not restored after round trip: %v", decodedVehicles[0])
	}
}

// TestSceneDataNoticeGardenDataUsesChannelOwner 验证访问他人家园时 placedCharacters 与 roomDecorList 取房主而非查看者
//
// TestSceneDataNoticeGardenDataUsesChannelOwner verifies placedCharacters and roomDecorList use the channel owner instead of the viewer when visiting another home
func TestSceneDataNoticeGardenDataUsesChannelOwner(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerUID uint32 = 1000003
	owner := &store.PlayerProfile{
		PlayerID:   ownerUID,
		PlayerName: "example",
		SceneID:    DefaultHubSceneID,
		ChannelID:  ownerUID,
	}
	if err := h.store.SavePlayer(context.Background(), owner); err != nil {
		t.Fatalf("save owner profile: %v", err)
	}
	h.engine.saveGarden(ownerUID, GardenState{
		IsOpen:      true,
		Schemes:     make(map[uint32]GardenScheme),
		PlacedChars: map[uint32]bool{101001: true},
		RoomDecors:  []map[string]any{{"decorId": uint32(3001)}},
	})
	h.engine.saveGarden(10001, GardenState{
		IsOpen:      true,
		Schemes:     make(map[uint32]GardenScheme),
		PlacedChars: map[uint32]bool{202002: true},
		RoomDecors:  []map[string]any{{"decorId": uint32(4001)}},
	})

	viewer := newWorldTestPeer(t, h, 1, 10001, DefaultHubSceneID, ownerUID)
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, viewer.sess, DefaultHubSceneID, ownerUID, nil, nil)
	placed, ok := snapshot["placedCharacters"].([]map[string]any)
	if !ok || len(placed) != 1 || placed[0]["character_id"] != uint32(101001) {
		t.Fatalf("placedCharacters must come from the channel owner: %v", snapshot["placedCharacters"])
	}
	decorList, ok := snapshot["roomDecorList"].([]map[string]any)
	if !ok || len(decorList) != 1 {
		t.Fatalf("roomDecorList must come from the channel owner: %v", snapshot["roomDecorList"])
	}
	decorID, _ := decorList[0]["decorId"].(float64)
	if uint32(decorID) != 3001 {
		t.Fatalf("roomDecorList must come from the channel owner: %v", snapshot["roomDecorList"])
	}
}

// TestSetPlayingMusicNoteIgnoresOfflineSession 验证离线会话不会因演奏音符写入而残留 live 缓存条目
//
// TestSetPlayingMusicNoteIgnoresOfflineSession verifies an offline session gets no stale live cache entry when a music note is set
func TestSetPlayingMusicNoteIgnoresOfflineSession(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 7, 10007, 9999, 1)
	h.scenes.Leave(peer.sess)
	h.scenes.SetPlayingMusicNote(peer.sess.ID(), 15, 1234)
	if live := h.scenes.live[peer.sess.ID()]; live != nil {
		t.Fatalf("offline session must not create a live entry, got %+v", live)
	}
}

// TestSceneGardenDataSplitsFurnitureByPlacer 验证 1016 的 f1 只含房主家具，f6 覆盖全部家具而 f7 只含访客家具
//
// TestSceneGardenDataSplitsFurnitureByPlacer verifies 1016 f1 holds only owner furniture, f6 covers every instance, and f7 holds only visitor furniture
func TestSceneGardenDataSplitsFurnitureByPlacer(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerPID uint32 = 1000101
	const visitorPID uint32 = 1000102
	const secondVisitorPID uint32 = 1000103
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: ownerPID, PlayerName: "example", SceneID: DefaultHubSceneID, ChannelID: ownerPID,
	}); err != nil {
		t.Fatalf("save example owner: %v", err)
	}
	h.engine.saveGarden(ownerPID, GardenState{
		NextFurnitureID: 1004,
		IsOpen:          true,
		Schemes:         make(map[uint32]GardenScheme),
		PlacedChars:     make(map[uint32]bool),
		Furniture: []GardenFurnitureItem{
			{FurnitureID: 1001, FurnitureItemID: 5040001, PlacerPID: 0, LayerNum: 1},
			{FurnitureID: 1002, FurnitureItemID: 5040002, PlacerPID: ownerPID, LayerNum: 2},
			{FurnitureID: 1003, FurnitureItemID: 5040003, PlacerPID: visitorPID, LayerNum: 3},
			{FurnitureID: 1004, FurnitureItemID: 5040004, PlacerPID: secondVisitorPID, LayerNum: 4},
		},
	})
	viewer := newWorldTestPeer(t, h, 1, 1000104, DefaultHubSceneID, ownerPID)
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, viewer.sess, DefaultHubSceneID, ownerPID, nil, nil)
	joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
	data := joined["data"].(map[string]any)
	garden := data["sceneGardenData"].(map[string]any)

	f1, ok := garden["gardenFurnitureInfoMap"].(map[string]any)
	if !ok || len(f1) != 2 || f1["1001"] == nil || f1["1002"] == nil {
		t.Fatalf("f1 must hold the two owner-placed instances: %v", garden["gardenFurnitureInfoMap"])
	}
	f6, ok := garden["furniturePlayerMap"].(map[string]any)
	if !ok || len(f6) != 4 {
		t.Fatalf("f6 must map every placed instance to its placer: %v", garden["furniturePlayerMap"])
	}
	wantPlacers := map[string]float64{
		"1001": float64(ownerPID),
		"1002": float64(ownerPID),
		"1003": float64(visitorPID),
		"1004": float64(secondVisitorPID),
	}
	for key, want := range wantPlacers {
		if got, ok := f6[key].(float64); !ok || got != want {
			t.Fatalf("f6[%s] = %v, want %v", key, f6[key], want)
		}
	}
	f7, ok := garden["otherPlayerFurnitureInfoMap"].(map[string]any)
	if !ok || len(f7) != 2 || f7["1001"] != nil || f7["1002"] != nil {
		t.Fatalf("f7 must hold only visitor-placed instances: %v", garden["otherPlayerFurnitureInfoMap"])
	}
	for key, wantPID := range map[string]float64{"1003": float64(visitorPID), "1004": float64(secondVisitorPID)} {
		entry, ok := f7[key].(map[string]any)
		if !ok {
			t.Fatalf("f7[%s] is not a map: %v", key, f7[key])
		}
		if got, ok := entry["playerId"].(float64); !ok || got != wantPID {
			t.Fatalf("f7[%s].playerId = %v, want %v", key, entry["playerId"], wantPID)
		}
		info, ok := entry["furnitureInfo"].(map[string]any)
		if !ok || info["furnitureId"] != key {
			t.Fatalf("f7[%s].furnitureInfo = %v", key, entry["furnitureInfo"])
		}
	}
}

// TestSceneInterActionKeepingStatusReplay 验证 1919 持久姿态进入 1016.status 并单播补给晚入场玩家
//
// TestSceneInterActionKeepingStatusReplay verifies a 1919 persistent pose reaches 1016.status and is replayed only to a late joiner
func TestSceneInterActionKeepingStatusReplay(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const sceneID uint32 = DefaultHubSceneID
	const channelID uint32 = 401
	const hostPID uint32 = 1000201
	const latePID uint32 = 1000202
	host := newWorldTestPeer(t, h, 1, hostPID, sceneID, channelID)
	late := newWorldTestPeer(t, h, 2, latePID, sceneID, channelID)

	keepReq := requestPacket(t, h, 1919, 1, map[string]any{
		"actionStatus": map[string]any{"id": uint32(17), "value1": int64(23)},
		"pushType":     uint32(2),
	})
	h.engine.OnPacket(host.sess, keepReq)
	readFrameWant(t, h, host, 1920)
	readFrameWant(t, h, host, 1922)
	live := readFrameWant(t, h, late, 1922)
	if got, ok := live["playerId"].(float64); !ok || got != float64(hostPID) {
		t.Fatalf("1922 playerId = %v, want %d", live["playerId"], hostPID)
	}
	if got, ok := live["actionStatus"].(map[string]any); !ok || got["id"] != float64(17) || got["value1"] != "23" {
		t.Fatalf("1922 actionStatus = %v", live["actionStatus"])
	}

	sp := h.engine.buildLiveScenePlayer(host.sess)
	status, ok := sp["status"].(map[string]any)
	if !ok || status["id"] != float64(17) {
		t.Fatalf("1016 ScenePlayer.status = %v, want kept status 17", sp["status"])
	}

	h.engine.enterSceneAndBroadcastAt(late.sess, sceneID, channelID, ScenePos{}, false, SceneRot{}, false)
	readFrameWant(t, h, host, 1208)
	joined := readFrameWant(t, h, late, 1016)
	replay := readFrameWant(t, h, late, 1922)
	if got, ok := replay["playerId"].(float64); !ok || got != float64(hostPID) {
		t.Fatalf("late-join 1922 playerId = %v, want %d", replay["playerId"], hostPID)
	}
	if got, ok := replay["actionStatus"].(map[string]any); !ok || got["id"] != float64(17) {
		t.Fatalf("late-join 1922 actionStatus = %v", replay["actionStatus"])
	}
	if got, ok := replay["pushType"].(string); !ok || got != "AddKeepingStatus" {
		t.Fatalf("late-join 1922 pushType = %v", replay["pushType"])
	}
	data := joined["data"].(map[string]any)
	players, ok := data["players"].([]any)
	if !ok {
		t.Fatalf("1016 players = %v", data["players"])
	}
	foundStatus := false
	for _, entry := range players {
		player, ok := entry.(map[string]any)
		if !ok || player["player_id"] != float64(hostPID) {
			continue
		}
		if st, ok := player["status"].(map[string]any); ok && st["id"] == float64(17) {
			foundStatus = true
		}
	}
	if !foundStatus {
		t.Fatalf("1016 players carry no kept status for %d: %v", hostPID, players)
	}

	// RemovingStatus 与零编号都清除缓存，后续入场不再收到持久姿态补发
	// RemovingStatus and a zero status ID both drop the cache, so later snapshots carry no persistent pose
	h.engine.OnPacket(host.sess, requestPacket(t, h, 1919, 2, map[string]any{
		"actionStatus": map[string]any{"id": uint32(17)},
		"pushType":     uint32(3),
	}))
	readFrameWant(t, h, host, 1920)
	readFrameWant(t, h, host, 1922)
	readFrameWant(t, h, late, 1922)
	if _, ok := h.scenes.GetKeptActionStatus(sceneID, channelID, hostPID); ok {
		t.Fatal("RemovingStatus must clear the kept action status")
	}
	h.engine.OnPacket(host.sess, requestPacket(t, h, 1919, 3, map[string]any{
		"actionStatus": map[string]any{"id": uint32(0)},
		"pushType":     uint32(2),
	}))
	readFrameWant(t, h, host, 1920)
	readFrameWant(t, h, host, 1922)
	readFrameWant(t, h, late, 1922)
	if _, ok := h.scenes.GetKeptActionStatus(sceneID, channelID, hostPID); ok {
		t.Fatal("zero status id must clear the kept action status")
	}
}

// TestSceneKeptActionStatusClearedOnLeaveAndJoin 验证离场与切频道会清掉姿态缓存
//
// TestSceneKeptActionStatusClearedOnLeaveAndJoin verifies leaving and channel switching drop the cached pose
func TestSceneKeptActionStatusClearedOnLeaveAndJoin(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const pid uint32 = 1000301
	peer := newWorldTestPeer(t, h, 1, pid, DefaultHubSceneID, 501)
	status := map[string]any{"id": uint32(9), "value2": int64(11)}
	h.scenes.SetKeptActionStatus(DefaultHubSceneID, 501, pid, status, "InterActionPushType_AddKeepingStatus")
	if _, ok := h.scenes.GetKeptActionStatus(DefaultHubSceneID, 501, pid); !ok {
		t.Fatal("SetKeptActionStatus must cache a persistent pose")
	}
	h.scenes.Leave(peer.sess)
	if _, ok := h.scenes.GetKeptActionStatus(DefaultHubSceneID, 501, pid); ok {
		t.Fatal("leaving a channel must clear the cached pose")
	}

	h.scenes.SetKeptActionStatus(DefaultHubSceneID, 501, pid, status, "InterActionPushType_AddKeepingStatus")
	h.scenes.Join(peer.sess, DefaultHubSceneID, 502)
	if _, ok := h.scenes.GetKeptActionStatus(DefaultHubSceneID, 501, pid); ok {
		t.Fatal("switching channels must clear the cached pose from the old channel")
	}
	if _, ok := h.scenes.GetKeptActionStatus(DefaultHubSceneID, 502, pid); ok {
		t.Fatal("switching channels must not carry the cached pose into the new channel")
	}
}

// TestSceneFurnitureNoticesExcludeOperator 验证 1681 的 2614 与 1683 的 1698 只发给同频道其他玩家
//
// TestSceneFurnitureNoticesExcludeOperator verifies 1681's 2614 and 1683's 1698 only reach channel peers, never the operator
func TestSceneFurnitureNoticesExcludeOperator(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerPID uint32 = 1000401
	const itemID uint32 = 5040001
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: ownerPID, PlayerName: "example", SceneID: DefaultHubSceneID, ChannelID: ownerPID,
	}); err != nil {
		t.Fatalf("save example owner: %v", err)
	}
	owner := newWorldTestPeer(t, h, 1, ownerPID, DefaultHubSceneID, ownerPID)
	observer := newWorldTestPeer(t, h, 2, 1000402, DefaultHubSceneID, ownerPID)
	if _, _, err := h.engine.GrantItem(ownerPID, itemID, 1); err != nil {
		t.Fatalf("grant example furniture: %v", err)
	}

	h.engine.OnPacket(owner.sess, requestPacket(t, h, 2507, 1, map[string]any{"itemId": itemID}))
	readFrameWant(t, h, owner, 2508)
	h.engine.OnPacket(owner.sess, requestPacket(t, h, 1681, 2, map[string]any{
		"furnitureItemId": itemID,
		"layerNum":        uint32(1),
		"pos":             map[string]any{"x": int32(11), "z": int32(22)},
	}))
	readFrameWant(t, h, owner, 1682)
	readFrameWant(t, h, owner, 1696)
	readFrameWant(t, h, owner, 2312)
	readFrameWant(t, h, observer, 1696)
	batch := readFrameWant(t, h, observer, 2614)
	if status, _ := batch["status"].(string); status != "StatusCode_OK" {
		t.Fatalf("2614 status = %v", batch["status"])
	}
	if got, ok := batch["player_id"].(float64); !ok || got != float64(ownerPID) {
		t.Fatalf("2614 player_id = %v, want %d", batch["player_id"], ownerPID)
	}
	if got, ok := batch["furniturePointNum"].(float64); !ok || got != 1 {
		t.Fatalf("2614 furniturePointNum = %v, want 1", batch["furniturePointNum"])
	}
	list, ok := batch["new_furniture_list"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("2614 new_furniture_list = %v, want one item", batch["new_furniture_list"])
	}
	furnitureID := h.engine.loadGarden(ownerPID).Furniture[0].FurnitureID
	entry := list[0].(map[string]any)
	if got, ok := entry["furnitureId"].(string); !ok || got != strconv.FormatInt(furnitureID, 10) {
		t.Fatalf("2614 furnitureId = %v, want %d", entry["furnitureId"], furnitureID)
	}

	h.engine.OnPacket(owner.sess, requestPacket(t, h, 1683, 3, map[string]any{"furnitureId": strconv.FormatInt(furnitureID, 10)}))
	reply := readFrameWant(t, h, owner, 1684)
	if status, _ := reply["status"].(string); status != "StatusCode_OK" {
		t.Fatalf("1684 status = %v", reply["status"])
	}
	// 1698 若误发给操作者会先于 2312 到达，此处按帧顺序直接断言收不到
	// An erroneous 1698 would arrive before 2312, so frame order proves the operator is excluded
	readFrameWant(t, h, owner, 2312)
	remove := readFrameWant(t, h, observer, 1698)
	if got, ok := remove["furniture_id"].(string); !ok || got != strconv.FormatInt(furnitureID, 10) {
		t.Fatalf("1698 furniture_id = %v, want %d", remove["furniture_id"], furnitureID)
	}
	if got, ok := remove["item_id"].(float64); !ok || got != float64(itemID) {
		t.Fatalf("1698 item_id = %v, want %d", remove["item_id"], itemID)
	}
}

// changeMusicalItemReq 构造 2671 ChangeMusicalItemReq 报文
//
// changeMusicalItemReq builds a 2671 ChangeMusicalItemReq packet
func changeMusicalItemReq(t *testing.T, h *worldTestHarness, source string, instID int64) netx.Packet {
	t.Helper()
	return requestPacket(t, h, 2671, 1, map[string]any{
		"source":                   source,
		"musical_item_instance_id": instID,
	})
}

// assertChangeMusicalItemRsp 校验 2672 回包的来源、实例号与乐器物品号
//
// assertChangeMusicalItemRsp checks the source, instance ID, and musical item ID of a 2672 reply
func assertChangeMusicalItemRsp(t *testing.T, body map[string]any, source string, instID int64, itemID uint32) {
	t.Helper()
	if got, _ := body["status"].(string); got != "StatusCode_OK" {
		t.Fatalf("2672 status = %v, want StatusCode_OK (body=%v)", body["status"], body)
	}
	gotSource, _ := body["source"].(string)
	// proto3 省略取默认值的枚举字段，缺省 source 即 MusicalItemSource_Self
	// proto3 omits an enum field holding its default value, so a missing source means MusicalItemSource_Self
	if gotSource == "" && source == "MusicalItemSource_Self" {
		gotSource = source
	}
	if gotSource != source {
		t.Fatalf("2672 source = %v, want %s (body=%v)", body["source"], source, body)
	}
	if got := readInt64Field(body, "musical_item_instance_id"); got != instID {
		t.Fatalf("2672 musical_item_instance_id = %v, want %d (body=%v)", body["musical_item_instance_id"], instID, body)
	}
	if got := readUint32Field(body, "musical_item_id"); got != itemID {
		t.Fatalf("2672 musical_item_id = %v, want %d (body=%v)", body["musical_item_id"], itemID, body)
	}
}

// assertMusicalSyncNotice 校验 1208 乐器状态广播里的玩家编号、来源与乐器物品号
//
// assertMusicalSyncNotice checks the player ID, source, and musical item ID carried by a 1208 sync notice
func assertMusicalSyncNotice(t *testing.T, body map[string]any, pid uint32, source string, instID int64, itemID uint32) {
	t.Helper()
	data, ok := body["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("1208 data = %v, want one entry", body["data"])
	}
	entry, ok := data[0].(map[string]any)
	if !ok || readUint32Field(entry, "player_id") != pid {
		t.Fatalf("1208 player_id = %v, want %d", data[0], pid)
	}
	serverData, ok := entry["serverData"].([]any)
	if !ok || len(serverData) != 1 {
		t.Fatalf("1208 serverData = %v, want one entry", entry["serverData"])
	}
	action, ok := serverData[0].(map[string]any)
	if !ok || action["action_type"] != "SceneActionType_UPDATE_MUSICAL_ITEM" {
		t.Fatalf("1208 action_type = %v", serverData[0])
	}
	player, ok := action["player"].(map[string]any)
	if !ok {
		t.Fatalf("1208 player = %v", action["player"])
	}
	if got, _ := player["musical_item_source"].(string); got != source {
		t.Fatalf("1208 musical_item_source = %v, want %s", player["musical_item_source"], source)
	}
	if got := readInt64Field(player, "musical_item_instance_id"); got != instID {
		t.Fatalf("1208 musical_item_instance_id = %v, want %d", player["musical_item_instance_id"], instID)
	}
	if got := readUint32Field(player, "musical_item_id"); got != itemID {
		t.Fatalf("1208 musical_item_id = %v, want %d", player["musical_item_id"], itemID)
	}
}

// TestChangeMusicalItemFurnitureResolvesChannelGarden 验证房主、访客与公共频道玩家都能演奏频道内放置的乐器家具
// 家具来源的实例号按频道对应花园解析成真实乐器物品号，他人频道读房主花园，公共频道回退到操作者并遍历同频道玩家
//
// TestChangeMusicalItemFurnitureResolvesChannelGarden verifies the owner, visitors, and public channel players can all play an instrument furniture placed in the channel
// A furniture source instance ID is resolved to the real musical item ID from the channel garden, with a friend's channel reading the owner and a public channel falling back to the operator then scanning peers
func TestChangeMusicalItemFurnitureResolvesChannelGarden(t *testing.T) {
	t.Parallel()
	const (
		itemID        uint32 = 5045002
		instID        int64  = 6001
		source               = "MusicalItemSource_Furniture"
		publicChannel        = 777
	)
	cases := []struct {
		name       string
		ownerPID   uint32
		operatorID uint32
		channelID  uint32
		placerPID  uint32
		gardenPID  uint32
	}{
		{name: "owner plays own instrument", ownerPID: 1000501, operatorID: 1000501, channelID: 1000501, placerPID: 1000501, gardenPID: 1000501},
		{name: "visitor plays owner instrument", ownerPID: 1000511, operatorID: 1000512, channelID: 1000511, placerPID: 1000511, gardenPID: 1000511},
		{name: "visitor plays visitor instrument", ownerPID: 1000521, operatorID: 1000522, channelID: 1000521, placerPID: 1000522, gardenPID: 1000521},
		{name: "public channel peer instrument", ownerPID: 0, operatorID: 1000532, channelID: publicChannel, placerPID: 1000531, gardenPID: 1000531},
		{name: "public channel own instrument", ownerPID: 0, operatorID: 1000541, channelID: publicChannel, placerPID: 1000541, gardenPID: 1000541},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWorldTestHarness(t)
			if tc.ownerPID != 0 {
				if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
					PlayerID: tc.ownerPID, PlayerName: "example", SceneID: DefaultHubSceneID, ChannelID: tc.ownerPID,
				}); err != nil {
					t.Fatalf("save example channel owner: %v", err)
				}
			}
			h.engine.saveGarden(tc.gardenPID, GardenState{
				NextFurnitureID: instID + 1,
				Schemes:         make(map[uint32]GardenScheme),
				PlacedChars:     make(map[uint32]bool),
				Furniture: []GardenFurnitureItem{{
					FurnitureID: instID, FurnitureItemID: itemID, PlacerPID: tc.placerPID, LayerNum: 1,
				}},
			})
			operator := newWorldTestPeer(t, h, 1, tc.operatorID, DefaultHubSceneID, tc.channelID)
			// 同一玩家编号重复入频道会顶掉前一条会话，此处只在摆放者与操作者不同时补一个观察者
			// Joining the same player ID twice replaces the earlier session, so only add a second peer when the IDs differ
			if tc.placerPID != tc.operatorID {
				_ = newWorldTestPeer(t, h, 2, tc.placerPID, DefaultHubSceneID, tc.channelID)
			}

			h.engine.OnPacket(operator.sess, changeMusicalItemReq(t, h, source, instID))
			body := readFrameWant(t, h, operator, 2672)
			assertChangeMusicalItemRsp(t, body, source, instID, itemID)

			notice := readFrameWant(t, h, operator, 1208)
			assertMusicalSyncNotice(t, notice, tc.operatorID, source, instID, itemID)
			live, ok := h.scenes.GetLiveState(operator.sess.ID())
			if !ok || live.MusicalItemID != itemID || live.MusicalItemInstID != instID {
				t.Fatalf("live musical state = %+v, want item %d instance %d", live, itemID, instID)
			}
		})
	}
}

// TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote 验证演奏放置在他人频道的乐器后音符随 1208 广播给同频道玩家
//
// TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote verifies a note played on an instrument placed in another player's channel reaches peers through 1208
func TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerPID uint32 = 1000601
	const visitorPID uint32 = 1000602
	const instID int64 = 6002
	const itemID uint32 = 5045003
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: ownerPID, PlayerName: "example", SceneID: DefaultHubSceneID, ChannelID: ownerPID,
	}); err != nil {
		t.Fatalf("save example channel owner: %v", err)
	}
	h.engine.saveGarden(ownerPID, GardenState{
		NextFurnitureID: instID + 1,
		Schemes:         make(map[uint32]GardenScheme),
		PlacedChars:     make(map[uint32]bool),
		Furniture: []GardenFurnitureItem{{
			FurnitureID: instID, FurnitureItemID: itemID, PlacerPID: visitorPID, LayerNum: 1,
		}},
	})
	visitor := newWorldTestPeer(t, h, 1, visitorPID, DefaultHubSceneID, ownerPID)
	observer := newWorldTestPeer(t, h, 2, ownerPID, DefaultHubSceneID, ownerPID)

	h.engine.OnPacket(visitor.sess, changeMusicalItemReq(t, h, "MusicalItemSource_Furniture", instID))
	readFrameWant(t, h, visitor, 2672)
	readFrameWant(t, h, visitor, 1208)
	readFrameWant(t, h, observer, 1208)

	h.engine.OnPacket(visitor.sess, requestPacket(t, h, 2673, 2, map[string]any{"music_note_id": uint32(17), "join_player_id": ownerPID}))
	rsp := readFrameWant(t, h, visitor, 2674)
	if got := readUint32Field(rsp, "music_note_id"); got != 17 {
		t.Fatalf("2674 music_note_id = %v, want 17", rsp["music_note_id"])
	}
	notice := readFrameWant(t, h, visitor, 1208)
	assertMusicalSyncNotice(t, notice, visitorPID, "MusicalItemSource_Furniture", instID, itemID)
	data := notice["data"].([]any)[0].(map[string]any)
	player := data["serverData"].([]any)[0].(map[string]any)["player"].(map[string]any)
	note, ok := player["playing_music_note"].(map[string]any)
	if !ok || readUint32Field(note, "music_note_id") != 17 {
		t.Fatalf("1208 playing_music_note = %v, want note 17", player["playing_music_note"])
	}
	peerNotice := readFrameWant(t, h, observer, 1208)
	assertMusicalSyncNotice(t, peerNotice, visitorPID, "MusicalItemSource_Furniture", instID, itemID)
}

// TestChangeMusicalItemSelfSourceKeepsInstanceAsItem 验证手持乐器来源仍把实例号当作乐器物品号
//
// TestChangeMusicalItemSelfSourceKeepsInstanceAsItem verifies a self-sourced instrument still uses the instance ID as the item ID
func TestChangeMusicalItemSelfSourceKeepsInstanceAsItem(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const pid uint32 = 1000701
	const itemID uint32 = 5045002
	peer := newWorldTestPeer(t, h, 1, pid, DefaultHubSceneID, 1)
	h.engine.OnPacket(peer.sess, changeMusicalItemReq(t, h, "MusicalItemSource_Self", int64(itemID)))
	body := readFrameWant(t, h, peer, 2672)
	assertChangeMusicalItemRsp(t, body, "MusicalItemSource_Self", int64(itemID), itemID)
	readFrameWant(t, h, peer, 1208)
}

// TestSceneDataNoticeSeedsAllInteractables 验证进入星愿学院与大世界时 1016 全量下发区域、收集物与宝箱
// 快照先按场景配置种子化，再叠加玩家状态，且必须能通过真实 descriptor 编码解码往返
//
// TestSceneDataNoticeSeedsAllInteractables verifies 1016 seeds every area, collectible, and treasure box for Star Wish Academy and the overworld
// The snapshot seeds from scene config before overlaying player state and must survive a real descriptor encode/decode round trip
func TestSceneDataNoticeSeedsAllInteractables(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		sceneID         uint32
		wantAreaIDs     []uint32
		wantBoxCount    int
		wantBoxID       uint32
		wantBoxIndex    uint32
		sampleCollectID uint32
		sampleCollectTy uint32
		minCollectibles int
	}{
		{
			name:            "StarWishAcademy",
			sceneID:         1003,
			wantAreaIDs:     []uint32{1003001, 1003002},
			wantBoxCount:    2,
			wantBoxID:       153001,
			wantBoxIndex:    0,
			sampleCollectID: 10153001,
			sampleCollectTy: 1,
			minCollectibles: 40,
		},
		{
			name:            "Overworld",
			sceneID:         1,
			wantAreaIDs:     []uint32{1001, 1002, 1003, 1004, 1005, 1006, 1007, 1008},
			wantBoxCount:    134,
			wantBoxID:       101001,
			wantBoxIndex:    0,
			sampleCollectID: 10101001,
			sampleCollectTy: 1,
			minCollectibles: 40,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWorldTestHarness(t)
			h.engine.SetTables(sharedClientTables(t))
			peer := newWorldTestPeer(t, h, 1, 10001, tc.sceneID, 1)
			snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, tc.sceneID, 1, nil, nil)

			areas, ok := snapshot["areas"].([]map[string]any)
			if !ok || len(areas) != len(tc.wantAreaIDs) {
				t.Fatalf("1016 areas count = %v, want %d: %v", snapshot["areas"], len(tc.wantAreaIDs), snapshot["areas"])
			}
			areaByID := make(map[uint32]map[string]any, len(areas))
			for _, area := range areas {
				areaByID[readUint32Field(area, "areaId")] = area
			}
			for _, areaID := range tc.wantAreaIDs {
				area := areaByID[areaID]
				if area == nil || area["areaState"] != "Unlock" || readUint32Field(area, "level") != 5 {
					t.Fatalf("1016 area %d = %v, want Unlock/5", areaID, area)
				}
			}

			collections, ok := snapshot["collections"].([]map[string]any)
			if !ok || len(collections) == 0 {
				t.Fatalf("1016 collections = %v", snapshot["collections"])
			}
			collectibles := 0
			var sample map[string]any
			for _, group := range collections {
				itemMap, ok := group["itemMap"].(map[string]any)
				if !ok {
					t.Fatalf("collection group missing itemMap: %v", group)
				}
				collectibles += len(itemMap)
				if readUint32Field(group, "type") == tc.sampleCollectTy {
					key := strconv.FormatUint(uint64(tc.sampleCollectID), 10)
					sample, _ = itemMap[key].(map[string]any)
				}
			}
			if collectibles < tc.minCollectibles || sample == nil {
				t.Fatalf("1016 collections seeded %d items, sample %d missing: %v", collectibles, tc.sampleCollectID, collections)
			}
			if sample["status"] != "NotReward" || readUint32Field(sample, "itemId") != tc.sampleCollectID {
				t.Fatalf("1016 collection sample = %v, want NotReward item %d", sample, tc.sampleCollectID)
			}

			boxes, ok := snapshot["treasureBoxes"].([]map[string]any)
			if !ok || len(boxes) != tc.wantBoxCount {
				t.Fatalf("1016 treasureBoxes count = %v, want %d", snapshot["treasureBoxes"], tc.wantBoxCount)
			}
			foundBox := false
			for _, box := range boxes {
				if readUint32Field(box, "boxId") != tc.wantBoxID {
					continue
				}
				foundBox = true
				if readUint32Field(box, "index") != tc.wantBoxIndex || box["type"] != "ETreasureBoxType_Normal" {
					t.Fatalf("1016 box %d = %v, want index %d and Normal type", tc.wantBoxID, box, tc.wantBoxIndex)
				}
			}
			if !foundBox {
				t.Fatalf("1016 missing box %d in %v", tc.wantBoxID, boxes)
			}

			joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
			data, ok := joined["data"].(map[string]any)
			if !ok {
				t.Fatalf("1016 round trip missing data: %v", joined)
			}
			if got, ok := data["areas"].([]any); !ok || len(got) != len(tc.wantAreaIDs) {
				t.Fatalf("1016 round trip areas = %v", data["areas"])
			}
			if got, ok := data["collections"].([]any); !ok || len(got) == 0 {
				t.Fatalf("1016 round trip collections = %v", data["collections"])
			}
			if got, ok := data["treasureBoxes"].([]any); !ok || len(got) != tc.wantBoxCount {
				t.Fatalf("1016 round trip treasureBoxes = %v", data["treasureBoxes"])
			}
		})
	}
}

// TestSceneDataNoticeAreaArchiveOverridesMemorialSeed 验证 MemorialMode 种子不覆盖显式区域存档且非纪念服不伪造解锁
// 同时验证宝箱已开状态合并进全量种子，不影响未开宝箱的字段布局
//
// TestSceneDataNoticeAreaArchiveOverridesMemorialSeed verifies MemorialMode seeds never overwrite explicit area archives and non-memorial mode does not forge unlocks
// It also verifies saved open boxes merge into the full seed without changing the layout of unopened boxes
func TestSceneDataNoticeAreaArchiveOverridesMemorialSeed(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10002
	peer := newWorldTestPeer(t, h, 1, pid, 1003, 1)

	findArea := func(snapshot map[string]any, areaID uint32) map[string]any {
		areas, _ := snapshot["areas"].([]map[string]any)
		for _, area := range areas {
			if readUint32Field(area, "areaId") == areaID {
				return area
			}
		}
		return nil
	}
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 1003, 1, nil, nil)
	if area := findArea(snapshot, 1003001); area == nil || area["areaState"] != "Unlock" || readUint32Field(area, "level") != 5 {
		t.Fatalf("memorial default area = %v, want Unlock/5", area)
	}

	h.engine.saveAreas(pid, map[uint32]AreaProgress{1003001: {Unlocked: false, Level: 2}})
	snapshot = h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 1003, 1, nil, nil)
	if area := findArea(snapshot, 1003001); area == nil || area["areaState"] != "Close" || readUint32Field(area, "level") != 2 {
		t.Fatalf("explicit area archive = %v, want Close/2", area)
	}
	if area := findArea(snapshot, 1003002); area == nil || area["areaState"] != "Unlock" {
		t.Fatalf("other area should keep memorial seed: %v", area)
	}
	if areas := h.engine.loadAreas(pid); len(areas) != 1 {
		t.Fatalf("memorial snapshot must not write seed into archive: %v", areas)
	}

	h.engine.cfg.Server.MemorialMode = false
	nonMemorialPeer := newWorldTestPeer(t, h, 2, 10003, 1003, 1)
	snapshot = h.manager.BuildSceneDataSnapshot(h.engine, nonMemorialPeer.sess, 1003, 1, nil, nil)
	if area := findArea(snapshot, 1003002); area == nil || area["areaState"] != "Close" || readUint32Field(area, "level") != 0 {
		t.Fatalf("non-memorial unsaved area = %v, want Close/0", area)
	}

	ext := h.engine.loadWorldExt(pid)
	ext.SceneOpenedBoxes[sceneOpenedBoxKey(1003, 0)] = true
	ext.SceneBoxRefreshTimes[sceneOpenedBoxKey(1003, 0)] = 1796456821000
	h.engine.saveWorldExt(pid, ext)
	snapshot = h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 1003, 1, nil, nil)
	boxes, ok := snapshot["treasureBoxes"].([]map[string]any)
	if !ok || len(boxes) != 2 {
		t.Fatalf("1016 boxes after open = %v", snapshot["treasureBoxes"])
	}
	opened := false
	for _, box := range boxes {
		if readUint32Field(box, "boxId") == 153001 {
			opened = box["state"] == "TreasureBoxState_Open"
		}
	}
	if !opened {
		t.Fatalf("opened box state not merged: %v", boxes)
	}
	assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
}

// TestBuildWorldCombatSnapshotFiltersProgressByScene 验证 1016 只下发归属当前场景的挑战、谜题与旗标进度
// 种子数据包含场景 1001 的谜题、场景 4 与 5 的旗标以及场景 1 的挑战，并混入配置中不存在的编号
// 快照过滤只影响下发结果，存档里的跨场景进度保持原状
//
// TestBuildWorldCombatSnapshotFiltersProgressByScene verifies that 1016 emits only challenge, riddle, and flag progress owned by the current scene
// Fixtures include a scene 1001 riddle, scene 4 and 5 flags, a scene 1 challenge, and IDs absent from config
// Filtering affects only the snapshot while cross-scene progress stays in the archive
func TestBuildWorldCombatSnapshotFiltersProgressByScene(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10031
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	ext := h.engine.loadWorldExt(pid)
	ext.RiddleStates[1551003] = "Finish"
	ext.FlagBattleStates[4004] = "Finish"
	ext.FlagBattleTimes[4004] = 2
	ext.FlagBattleStates[510100] = "Finish"
	ext.ChallengeBestTimes[100001] = 60
	ext.ChallengeStars[100001] = 3
	ext.RiddleStates[999999] = "Finish"
	ext.FlagBattleStates[888888] = "Finish"
	h.engine.saveWorldExt(pid, ext)

	owners := combatSceneOwnersFor(h.engine)
	if !owners.flags[4004][4] || owners.flags[4004][1] {
		t.Fatalf("flag battle 4004 owners = %v, want scene 4 but not scene 1", owners.flags[4004])
	}
	if !owners.riddles[1551003][1001] || owners.riddles[1551003][1] {
		t.Fatalf("riddle 1551003 owners = %v, want scene 1001 but not scene 1", owners.riddles[1551003])
	}
	if !owners.challenges[100001][1] || owners.challenges[100001][4] {
		t.Fatalf("challenge 100001 owners = %v, want scene 1 but not scene 4", owners.challenges[100001])
	}

	idsOf := func(snapshot map[string]any, key, field string) map[uint32]bool {
		t.Helper()
		entries, _ := snapshot[key].([]map[string]any)
		ids := make(map[uint32]bool, len(entries))
		for _, entry := range entries {
			ids[readUint32Field(entry, field)] = true
		}
		return ids
	}
	snapshotFor := func(sceneID uint32) map[string]any {
		t.Helper()
		return h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, sceneID, 1, nil, nil)
	}
	requireOnly := func(sceneID uint32, key, field string, want []uint32) {
		t.Helper()
		got := idsOf(snapshotFor(sceneID), key, field)
		if len(got) != len(want) {
			t.Fatalf("scene %d %s ids = %v, want %v", sceneID, key, got, want)
		}
		for _, id := range want {
			if !got[id] {
				t.Fatalf("scene %d %s missing id %d: %v", sceneID, key, id, got)
			}
		}
	}

	requireOnly(1, "riddles", "riddleId", nil)
	requireOnly(1, "flags", "battleId", nil)
	requireOnly(1, "challenges", "challengeId", []uint32{100001})
	requireOnly(1001, "riddles", "riddleId", []uint32{1551003})
	requireOnly(1001, "flags", "battleId", nil)
	requireOnly(4, "flags", "battleId", []uint32{4004})
	requireOnly(4, "riddles", "riddleId", nil)
	requireOnly(5, "flags", "battleId", []uint32{510100})
	requireOnly(5, "riddles", "riddleId", nil)

	assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshotFor(1001)})

	stored := h.engine.loadWorldExt(pid)
	for _, id := range []uint32{1551003, 999999} {
		if stored.RiddleStates[id] == "" {
			t.Fatalf("snapshot filtering removed saved riddle %d: %v", id, stored.RiddleStates)
		}
	}
	for _, id := range []uint32{4004, 510100, 888888} {
		if stored.FlagBattleStates[id] == "" {
			t.Fatalf("snapshot filtering removed saved flag battle %d: %v", id, stored.FlagBattleStates)
		}
	}
}

func TestBuildWorldCombatSnapshotEmitsFlagMissionType(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 10032
	peer := newWorldTestPeer(t, h, 1, pid, 1, 1)

	ext := h.engine.loadWorldExt(pid)
	ext.FlagBattleStates[130020] = "Finish"
	ext.FlagBattleTimes[130020] = 1
	ext.FlagBattleStates[110030] = "Finish"
	ext.FlagBattleTimes[110030] = 1
	h.engine.saveWorldExt(pid, ext)

	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 1, 1, nil, nil)
	entries, _ := snapshot["flags"].([]map[string]any)
	got := make(map[uint32]any, len(entries))
	for _, entry := range entries {
		got[readUint32Field(entry, "battleId")] = entry["type"]
	}
	if got[130020] != "EMissionType_GuideBattle" {
		t.Fatalf("flag 130020 type = %v, want EMissionType_GuideBattle", got[130020])
	}
	if got[110030] != "EMissionType_NormalBattle" {
		t.Fatalf("flag 110030 type = %v, want EMissionType_NormalBattle", got[110030])
	}
	assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
}
