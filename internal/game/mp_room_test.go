// 本文件对多人联机队伍、信标、准备、开局、局内事件、结算与退出的完整状态流做单元测试
// 采用 net.Pipe 构造会话并手工构造 netx.Packet 直调导出 handler，从管道对端解码回包帧
//
// This file unit-tests the complete multiplayer flow across teams, beacons, readiness, start, room events, settlement, and exit
// It builds sessions with net.Pipe, constructs netx.Packet values by hand, calls exported handlers, and decodes frames from the pipe peer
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
	"sync"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/game"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

type mpNoopHandler struct{}

func (mpNoopHandler) OnConnect(*netx.Session)             {}
func (mpNoopHandler) OnPacket(*netx.Session, netx.Packet) {}
func (mpNoopHandler) OnDisconnect(*netx.Session)          {}

type mpTestClient struct {
	t      *testing.T
	reg    *protocol.Registry
	conn   net.Conn
	br     *bufio.Reader
	sess   *netx.Session
	pid    uint32
	frames []mpFrame
}

type mpFrame struct {
	msgID uint32
	body  map[string]any
}

func newMPTestClient(t *testing.T, reg *protocol.Registry, e *game.Engine, id uint64, pid uint32, name string) *mpTestClient {
	t.Helper()
	srv, cli := net.Pipe()
	reg2 := reg
	sess := netx.NewSession(id, srv, reg, 1024, 5*time.Second)
	sess.BindPlayer(pid, name)
	go sess.Run(mpNoopHandler{})
	e.BindMPSession(pid, sess)
	c := &mpTestClient{
		t: t, reg: reg2, conn: cli, br: bufio.NewReader(cli), sess: sess, pid: pid,
	}
	t.Cleanup(func() {
		sess.Close()
		cli.Close()
	})
	return c
}

func (c *mpTestClient) packet(msgID uint32, req map[string]any) netx.Packet {
	c.t.Helper()
	payload, err := c.reg.EncodeJSON(msgID, mustJSON(c.t, req))
	if err != nil {
		c.t.Fatalf("encode msg %d: %v", msgID, err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: msgID, PacketID: 1}, Payload: payload}
}

func (c *mpTestClient) send(msgID uint32, req map[string]any) {
	c.t.Helper()
	payload, err := c.reg.EncodeJSON(msgID, mustJSON(c.t, req))
	if err != nil {
		c.t.Fatalf("encode msg %d: %v", msgID, err)
	}
	head, err := c.reg.EncodePacketHead(protocol.PacketHead{
		MsgID: msgID, BodyLen: uint32(len(payload)), PacketID: 1,
	})
	if err != nil {
		c.t.Fatalf("encode head msg %d: %v", msgID, err)
	}
	frame := make([]byte, 2+len(head)+len(payload))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(head)))
	copy(frame[2:], head)
	copy(frame[2+len(head):], payload)
	if _, err := c.conn.Write(frame); err != nil {
		c.t.Fatalf("write frame %d: %v", msgID, err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return raw
}

func (c *mpTestClient) readFrame() mpFrame {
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
	if err := json.Unmarshal(jb, &out); err != nil {
		c.t.Fatalf("unmarshal decoded msg %d: %v", head.MsgID, err)
	}
	frame := mpFrame{msgID: head.MsgID, body: out}
	c.frames = append(c.frames, frame)
	return frame
}

func (c *mpTestClient) readUntil(msgID uint32) mpFrame {
	c.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if frame := c.readFrame(); frame.msgID == msgID {
			return frame
		}
	}
	c.t.Fatalf("msg %d not received; got %+v", msgID, c.frames)
	return mpFrame{}
}

func (c *mpTestClient) drain() {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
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
		c.frames = append(c.frames, mpFrame{msgID: head.MsgID, body: out})
	}
}

func mpRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	return sharedClientRegistry(t)
}

func statusOf(frame mpFrame) string {
	status, _ := frame.body["status"].(string)
	return status
}

func asUint(v any) uint32 {
	switch x := v.(type) {
	case float64:
		return uint32(x)
	case string:
		n, _ := json.Number(x).Int64()
		return uint32(n)
	default:
		return 0
	}
}

// mpJoinSceneChannel 让测试会话真正加入场景频道桶，2424 的频道广播因此存在收件人
// TeleportPlayer 会先下发 1202 与 1016，测试在调用后清空管道，只保留待验证的信标帧
//
// mpJoinSceneChannel puts a test session into the real scene channel bucket so the 2424 channel broadcast has a recipient
// TeleportPlayer first sends 1202 and 1016, which the test drains so only the beacon frames under test remain
func mpJoinSceneChannel(t *testing.T, e *game.Engine, c *mpTestClient, sceneID, channelID uint32) {
	t.Helper()
	c.sess.SetLocation(sceneID, channelID)
	if err := e.TeleportPlayer(c.pid, sceneID, channelID); err != nil {
		t.Fatalf("teleport player %d: %v", c.pid, err)
	}
	c.drain()
	c.resetFrames()
}

// resetFrames 清空已读帧记录，供按消息编号统计一次操作内收包次数
//
// resetFrames clears the recorded frames so one operation's per-message counts can be checked
func (c *mpTestClient) resetFrames() {
	c.frames = nil
}

// countFrames 返回已读帧中指定消息编号出现的次数
//
// countFrames returns how many recorded frames carry the given message ID
func (c *mpTestClient) countFrames(msgID uint32) int {
	count := 0
	for _, frame := range c.frames {
		if frame.msgID == msgID {
			count++
		}
	}
	return count
}

func TestMPTeamCreateAndValidation(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	c := newMPTestClient(t, reg, e, 1, 101, "example_leader")
	c.sess.SetLocation(game.DefaultHubSceneID, 1)

	mp.HandleTeamCreate(e, c.sess, c.packet(2406, map[string]any{
		"team_name": "  ", "mode_id": 1001, "sub_mode_id": 100101, "character_id": 101001,
	}))
	if got := statusOf(c.readUntil(2407)); got != "StatusCode_MP_TEAM_NAME_EMPTY" {
		t.Fatalf("empty team name status = %q", got)
	}

	mp.HandleTeamCreate(e, c.sess, c.packet(2406, map[string]any{
		"team_name": "example_team", "mode_id": 0, "sub_mode_id": 0, "character_id": 101001,
	}))
	rsp := c.readUntil(2407)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("team create status = %q", rsp.body)
	}
	detail, ok := rsp.body["team_detail"].(map[string]any)
	if !ok {
		t.Fatalf("team_detail missing: %+v", rsp.body)
	}
	base, ok := detail["base"].(map[string]any)
	if !ok || asUint(base["max_members"]) != 4 || asUint(base["current_members"]) != 1 {
		t.Fatalf("unexpected team base: %+v", detail)
	}
	members, ok := detail["members"].(map[string]any)
	if !ok || asUint(members["leader"]) != 101 {
		t.Fatalf("unexpected team members: %+v", detail)
	}
	c.drain()
}

func TestMPInviteJoinReadyAndStart(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 1, 201, "example_leader")
	member := newMPTestClient(t, reg, e, 2, 202, "example_member")
	leader.sess.SetLocation(game.DefaultHubSceneID, 1)
	member.sess.SetLocation(game.DefaultHubSceneID, 1)

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{
		"team_name": "example_team", "character_id": 101001,
	}))
	if got := statusOf(leader.readUntil(2407)); got != "StatusCode_OK" {
		t.Fatalf("create status = %q", got)
	}
	leader.drain()

	mp.HandleTeamInvite(e, leader.sess, leader.packet(2443, map[string]any{"target_id": 202}))
	if got := statusOf(leader.readUntil(2444)); got != "StatusCode_OK" {
		t.Fatalf("invite status = %q", got)
	}
	notice := member.readUntil(2454)
	if statusOf(notice) != "StatusCode_OK" || asUint(notice.body["inviter"]) != 201 {
		t.Fatalf("unexpected 2454: %+v", notice.body)
	}

	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{
		"team_id": 1, "character_id": 101002,
	}))
	if got := statusOf(member.readUntil(2446)); got != "StatusCode_OK" {
		t.Fatalf("join status = %q", got)
	}
	member.readUntil(2462)
	leader.readUntil(2458)
	leader.drain()
	member.drain()

	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	if got := statusOf(leader.readUntil(2432)); got != "StatusCode_MP_TEAM_NOT_READY" {
		t.Fatalf("start before ready status = %q", got)
	}
	leader.drain()
	member.drain()

	if !mp.SetMemberReady(e, 201, true) || !mp.SetMemberReady(e, 202, true) {
		t.Fatal("SetMemberReady failed")
	}
	leader.readUntil(2458)
	leader.readUntil(2458)
	leader.readUntil(2430)
	member.readUntil(2458)
	member.readUntil(2458)
	member.readUntil(2430)
	leader.drain()
	member.drain()

	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	if got := statusOf(leader.readUntil(2432)); got != "StatusCode_OK" {
		t.Fatalf("start status = %q", got)
	}
	host := leader.readUntil(2465)
	if asUint(host.body["room_id"]) == 0 {
		t.Fatalf("room_id missing in 2465: %+v", host.body)
	}
	leader.readUntil(2468)
	member.readUntil(2465)
	member.readUntil(2468)
	leader.drain()
	member.drain()
}

func TestMPBeaconActionsAndChannelQuery(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	c := newMPTestClient(t, reg, e, 3, 301, "example_leader")
	c.sess.SetLocation(game.DefaultHubSceneID, 7)

	mp.HandleTeamCreate(e, c.sess, c.packet(2406, map[string]any{"team_name": "example_team"}))
	if got := statusOf(c.readUntil(2407)); got != "StatusCode_OK" {
		t.Fatalf("create status = %q", got)
	}
	c.drain()

	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action":   "MPBeaconAction_PLACE",
		"position": map[string]any{"x": 1, "y": 2, "z": 3},
		"rotation": map[string]any{"x": 4, "y": 5, "z": 6},
	}))
	rsp := c.readUntil(2415)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("beacon place status = %q", rsp.body)
	}
	beacon, ok := rsp.body["beacon"].(map[string]any)
	if !ok || beacon["status"] != "MPBeaconStatus_PLACED" {
		t.Fatalf("unexpected beacon: %+v", rsp.body)
	}
	beacons := mp.BeaconsInChannel(game.DefaultHubSceneID, 7)
	if len(beacons) != 1 || beacons[0]["status"] != "MPBeaconStatus_PLACED" {
		t.Fatalf("BeaconsInChannel = %+v", beacons)
	}
	if got := len(mp.BeaconsInChannel(game.DefaultHubSceneID, 8)); got != 0 {
		t.Fatalf("other channel beacon count = %d", got)
	}

	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action": "MPBeaconAction_MOVE", "position": map[string]any{"x": 9},
	}))
	if got := statusOf(c.readUntil(2415)); got != "StatusCode_OK" {
		t.Fatalf("beacon move status = %q", got)
	}
	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action": "MPBeaconAction_RETRIVE",
	}))
	if got := statusOf(c.readUntil(2415)); got != "StatusCode_OK" {
		t.Fatalf("beacon retrieve status = %q", got)
	}
	if got := len(mp.BeaconsInChannel(game.DefaultHubSceneID, 7)); got != 0 {
		t.Fatalf("beacon count after retrieve = %d", got)
	}
}

func TestMPRoomEventSettlementAndExit(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 4, 401, "example_leader")
	member := newMPTestClient(t, reg, e, 5, 402, "example_member")

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	leader.readUntil(2407)
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	member.readUntil(2446)
	member.readUntil(2462)
	leader.readUntil(2458)
	leader.drain()
	member.drain()

	mp.SetMemberReady(e, 401, true)
	mp.SetMemberReady(e, 402, true)
	leader.drain()
	member.drain()
	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	leader.readUntil(2432)
	leader.readUntil(2465)
	leader.readUntil(2468)
	member.readUntil(2465)
	member.readUntil(2468)
	leader.drain()
	member.drain()

	mp.HandleRoomReady(e, leader.sess, leader.packet(2505, map[string]any{"ready": true}))
	if got := statusOf(leader.readUntil(2506)); got != "StatusCode_OK" {
		t.Fatalf("room ready status = %q", got)
	}
	mp.HandleRoomEvent(e, leader.sess, leader.packet(2501, map[string]any{
		"events": []any{map[string]any{
			"event_type": 2, "id": 1, "player_id": 0,
		}},
	}))
	if got := statusOf(leader.readUntil(2502)); got != "StatusCode_OK" {
		t.Fatalf("room event status = %q", got)
	}
	eventNotice := member.readUntil(2504)
	events, _ := eventNotice.body["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("2504 events = %+v", eventNotice.body)
	}
	first, _ := events[0].(map[string]any)
	if asUint(first["player_id"]) != 401 {
		t.Fatalf("event player_id not filled: %+v", first)
	}

	mp.HandleRoomEvent(e, leader.sess, leader.packet(2501, map[string]any{
		"events": []any{map[string]any{"event_type": 3, "id": 2}},
	}))
	leader.readUntil(2502)
	member.readUntil(2504)
	settlement := leader.readUntil(2514)
	if statusOf(settlement) != "StatusCode_OK" {
		t.Fatalf("settlement status = %q", settlement.body)
	}
	member.readUntil(2514)

	mp.HandleRoomRewardInfo(e, leader.sess, leader.packet(2515, map[string]any{}))
	if got := statusOf(leader.readUntil(2516)); got != "StatusCode_OK" {
		t.Fatalf("reward info status = %q", got)
	}
	mp.HandleRoomExit(e, leader.sess, leader.packet(2517, map[string]any{}))
	if got := statusOf(leader.readUntil(2518)); got != "StatusCode_OK" {
		t.Fatalf("room exit status = %q", got)
	}
	if got := statusOf(member.readUntil(2519)); got != "StatusCode_OK" {
		t.Fatalf("exit notice status = %q", got)
	}
}

func TestMPNotInTeamAndQuitDismiss(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 6, 501, "example_leader")
	member := newMPTestClient(t, reg, e, 7, 502, "example_member")

	mp.HandleTeamQuit(e, member.sess, member.packet(2447, map[string]any{}))
	if got := statusOf(member.readUntil(2448)); got != "StatusCode_MP_NOT_IN_TEAM" {
		t.Fatalf("quit out of team status = %q", got)
	}

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	leader.readUntil(2407)
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	member.readUntil(2446)
	member.readUntil(2462)
	leader.readUntil(2458)
	member.drain()

	mp.HandleTeamQuit(e, leader.sess, leader.packet(2447, map[string]any{}))
	if got := statusOf(leader.readUntil(2448)); got != "StatusCode_MP_LEADER_CANNOT_QUIT" {
		t.Fatalf("leader quit status = %q", got)
	}
	leader.drain()

	mp.HandleTeamDismiss(e, leader.sess, leader.packet(2451, map[string]any{}))
	if got := statusOf(leader.readUntil(2452)); got != "StatusCode_OK" {
		t.Fatalf("dismiss status = %q", got)
	}
	dismissNotice := member.readUntil(2453)
	if statusOf(dismissNotice) != "StatusCode_OK" {
		t.Fatalf("dismiss notice status = %q", statusOf(dismissNotice))
	}

	mp.HandleTeamQuit(e, member.sess, member.packet(2447, map[string]any{}))
	if got := statusOf(member.readUntil(2448)); got != "StatusCode_MP_NOT_IN_TEAM" {
		t.Fatalf("quit after dismiss status = %q", got)
	}
}

func TestMPConcurrentReady(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	var wg sync.WaitGroup
	for i := uint32(0); i < 4; i++ {
		wg.Add(1)
		go func(pid uint32) {
			defer wg.Done()
			_ = mp.SetMemberReady(e, pid, true)
		}(i + 1)
	}
	wg.Wait()
}

// mpStoredItemCount 从临时 SQLite 库读取玩家道具余额，用于确认 2514 真正入包而非仅返回展示数据
//
// mpStoredItemCount reads a player's item balance from the temporary SQLite store to confirm that 2514 really credits items
func mpStoredItemCount(t *testing.T, st store.Store, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := st.GetArchiveKV(context.Background(), pid, "inventory", "items_json")
	if err != nil {
		t.Fatalf("load inventory for %d: %v", pid, err)
	}
	var counts map[string]int64
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &counts); err != nil {
			t.Fatalf("unmarshal inventory: %v", err)
		}
	}
	return counts[fmt.Sprintf("%d", itemID)]
}

// TestMPRoomSettlementGrantsItems 验证 GameFinish 后 2514 真实发放道具且重复事件不重复发奖
//
// TestMPRoomSettlementGrantsItems verifies 2514 really credits items after GameFinish and repeated events do not grant twice
func TestMPRoomSettlementGrantsItems(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()
	e := game.NewTestEngine(t, testConfig(t), reg, nil, st)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 10, 901, "example_leader")
	member := newMPTestClient(t, reg, e, 11, 902, "example_member")
	for _, pid := range []uint32{901, 902} {
		if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example",
		}); err != nil {
			t.Fatalf("create profile %d: %v", pid, err)
		}
	}

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	leader.readUntil(2407)
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	member.readUntil(2446)
	member.readUntil(2462)
	leader.readUntil(2458)
	leader.drain()
	member.drain()
	mp.SetMemberReady(e, 901, true)
	mp.SetMemberReady(e, 902, true)
	leader.drain()
	member.drain()
	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	leader.readUntil(2432)
	leader.readUntil(2465)
	leader.readUntil(2468)
	member.readUntil(2465)
	member.readUntil(2468)
	leader.drain()
	member.drain()

	finish := func() {
		mp.HandleRoomEvent(e, leader.sess, leader.packet(2501, map[string]any{
			"events": []any{map[string]any{"event_type": 3, "id": 1}},
		}))
		leader.readUntil(2502)
		member.readUntil(2504)
		expectStatusFrame(t, leader.readUntil(2514), "StatusCode_OK")
		expectStatusFrame(t, member.readUntil(2514), "StatusCode_OK")
	}
	finish()
	for _, pid := range []uint32{901, 902} {
		want := int64(100)
		if got := mpStoredItemCount(t, st, pid, 101); got != want {
			t.Fatalf("pid %d reward = %d, want %d", pid, got, want)
		}
	}

	// 重复 GameFinish 不再发奖，2514 不再送达
	//
	// A repeated GameFinish grants nothing and no further 2514 notice is delivered
	mp.HandleRoomEvent(e, leader.sess, leader.packet(2501, map[string]any{
		"events": []any{map[string]any{"event_type": 3, "id": 2}},
	}))
	leader.readUntil(2502)
	member.readUntil(2504)
	leader.drain()
	member.drain()
	for _, pid := range []uint32{901, 902} {
		if got := mpStoredItemCount(t, st, pid, 101); got != 100 {
			t.Fatalf("pid %d reward after duplicate settlement = %d, want 100", pid, got)
		}
	}
}

// TestMPRoomExitReclaimsEmptyRoom 验证最后一名成员退房后房间被回收且再次退房返回未入房状态
//
// TestMPRoomExitReclaimsEmptyRoom verifies the room is reclaimed when the last member exits and a second exit reports not in room
func TestMPRoomExitReclaimsEmptyRoom(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 12, 903, "example_leader")
	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	leader.readUntil(2407)
	leader.drain()
	mp.SetMemberReady(e, 903, true)
	leader.drain()
	mp.HandleGameStart(e, leader.sess, leader.packet(2431, map[string]any{}))
	leader.readUntil(2432)
	leader.readUntil(2465)
	leader.readUntil(2468)
	leader.drain()

	mp.HandleRoomExit(e, leader.sess, leader.packet(2517, map[string]any{}))
	expectStatusFrame(t, leader.readUntil(2518), "StatusCode_OK")
	mp.HandleRoomExit(e, leader.sess, leader.packet(2517, map[string]any{}))
	if got := statusOf(leader.readUntil(2518)); got != "StatusCode_MP_PLAYER_NOT_IN_ROOM" {
		t.Fatalf("second room exit status = %q, want not-in-room", got)
	}
}

// TestMPTeamModeLimitsApplied 验证 TeamModeLimits 回调配置的队伍人数上限在邀请时生效
//
// TestMPTeamModeLimitsApplied verifies the TeamModeLimits callback drives the team size limit enforced on invites
func TestMPTeamModeLimitsApplied(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	mp.TeamModeLimits = func(modeID, subModeID uint32) (uint32, uint32) {
		return 1, 2
	}
	leader := newMPTestClient(t, reg, e, 13, 904, "example_leader")
	first := newMPTestClient(t, reg, e, 14, 905, "example_member")
	second := newMPTestClient(t, reg, e, 15, 906, "example_member")

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{
		"team_name": "example_team", "mode_id": 0, "sub_mode_id": 0,
	}))
	rsp := leader.readUntil(2407)
	expectStatusFrame(t, rsp, "StatusCode_OK")
	detail := rsp.body["team_detail"].(map[string]any)
	base := detail["base"].(map[string]any)
	if got := asUint(base["max_members"]); got != 2 {
		t.Fatalf("max_members = %d, want 2 from TeamModeLimits", got)
	}
	leader.drain()

	mp.HandleTeamJoin(e, first.sess, first.packet(2445, map[string]any{"team_id": 1}))
	expectStatusFrame(t, first.readUntil(2446), "StatusCode_OK")
	first.readUntil(2462)
	leader.readUntil(2458)
	leader.drain()
	first.drain()

	mp.HandleTeamJoin(e, second.sess, second.packet(2445, map[string]any{"team_id": 1}))
	if got := statusOf(second.readUntil(2446)); got != "StatusCode_MP_TEAM_FULL" {
		t.Fatalf("join over configured limit status = %q", got)
	}
}

func expectStatusFrame(t *testing.T, frame mpFrame, want string) {
	t.Helper()
	if got := statusOf(frame); got != want {
		t.Fatalf("status = %q, want %q, body=%v", got, want, frame.body)
	}
}

// TestMPBeaconPlaceFillsMembersAndRefreshes 验证放置信标写入队伍全量成员表，且再次放置按重新放置处理
//
// TestMPBeaconPlaceFillsMembersAndRefreshes verifies placement writes the full roster into the member map and a second placement refreshes the beacon
func TestMPBeaconPlaceFillsMembersAndRefreshes(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	c := newMPTestClient(t, reg, e, 41, 4101, "example_leader")
	c.sess.SetLocation(game.DefaultHubSceneID, 3)

	mp.HandleTeamCreate(e, c.sess, c.packet(2406, map[string]any{"team_name": "example_team"}))
	expectStatusFrame(t, c.readUntil(2407), "StatusCode_OK")
	c.drain()

	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action":   "MPBeaconAction_PLACE",
		"position": map[string]any{"x": 1, "y": 2, "z": 3},
		"rotation": map[string]any{"y": 4},
	}))
	rsp := c.readUntil(2415)
	expectStatusFrame(t, rsp, "StatusCode_OK")
	beacon, ok := rsp.body["beacon"].(map[string]any)
	if !ok {
		t.Fatalf("place response has no beacon: %+v", rsp.body)
	}
	members, _ := beacon["members"].(map[string]any)
	if len(members) != 1 {
		t.Fatalf("beacon members = %+v, want the one team member", members)
	}
	if _, ok := members["4101"]; !ok {
		t.Fatalf("beacon members do not include the leader: %+v", members)
	}
	if canStart, _ := beacon["can_start"].(bool); canStart {
		t.Fatalf("can_start = true while the leader is not ready: %+v", beacon)
	}
	c.drain()

	// 客户端在召集后再次放置时服务端按重新放置处理，坐标更新且不再返回重复状态
	//
	// A placement after calling in is handled as a refresh, so the position updates and no duplicate status is returned
	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action":   "MPBeaconAction_PLACE",
		"position": map[string]any{"x": 9, "y": 8, "z": 7},
	}))
	rsp = c.readUntil(2415)
	expectStatusFrame(t, rsp, "StatusCode_OK")
	beacon, _ = rsp.body["beacon"].(map[string]any)
	position, _ := beacon["position"].(map[string]any)
	if asUint(position["x"]) != 9 || asUint(position["z"]) != 7 {
		t.Fatalf("re-placed beacon position = %+v", position)
	}
	if status, _ := beacon["status"].(string); status != "MPBeaconStatus_PLACED" {
		t.Fatalf("re-placed beacon status = %q", status)
	}

	// 全员准备后重新放置，快照里的 can_start 与成员准备态保持一致
	//
	// After every member is ready a refresh renders can_start and the member readiness consistently
	if !mp.SetMemberReady(e, 4101, true) {
		t.Fatal("SetMemberReady failed")
	}
	c.drain()
	mp.HandleBeaconAction(e, c.sess, c.packet(2414, map[string]any{
		"action": "MPBeaconAction_PLACE", "position": map[string]any{"x": 5},
	}))
	beacon, _ = c.readUntil(2415).body["beacon"].(map[string]any)
	if canStart, _ := beacon["can_start"].(bool); !canStart {
		t.Fatalf("can_start = false after every member is ready: %+v", beacon)
	}
	members, _ = beacon["members"].(map[string]any)
	if ready, ok := members["4101"].(bool); !ok || !ready {
		t.Fatalf("beacon member readiness = %+v", members)
	}
}

// TestMPBeaconNoticesUseDisjointAudiences 验证 2418 只发给队员、2424 只发给频道内非队员，且每次操作各只发一遍
//
// TestMPBeaconNoticesUseDisjointAudiences verifies 2418 reaches members only, 2424 reaches non-member channel peers only, and each is sent once
func TestMPBeaconNoticesUseDisjointAudiences(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 42, 4201, "example_leader")
	member := newMPTestClient(t, reg, e, 43, 4202, "example_member")
	observer := newMPTestClient(t, reg, e, 44, 4203, "example_observer")
	for _, c := range []*mpTestClient{leader, member, observer} {
		mpJoinSceneChannel(t, e, c, game.DefaultHubSceneID, 4)
	}

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	expectStatusFrame(t, leader.readUntil(2407), "StatusCode_OK")
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	expectStatusFrame(t, member.readUntil(2446), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member} {
		c.drain()
		c.resetFrames()
	}

	mp.HandleBeaconAction(e, leader.sess, leader.packet(2414, map[string]any{
		"action": "MPBeaconAction_PLACE", "position": map[string]any{"x": 1, "y": 2, "z": 3},
	}))
	expectStatusFrame(t, leader.readUntil(2415), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member, observer} {
		c.drain()
	}
	for _, c := range []*mpTestClient{leader, member} {
		if got := c.countFrames(2418); got != 1 {
			t.Fatalf("member %d received %d team beacon notices, want 1: %+v", c.pid, got, c.frames)
		}
		if got := c.countFrames(2424); got != 0 {
			t.Fatalf("member %d received %d scene beacon notices, want 0: %+v", c.pid, got, c.frames)
		}
	}
	if got := observer.countFrames(2424); got != 1 {
		t.Fatalf("channel peer received %d scene beacon notices, want 1: %+v", got, observer.frames)
	}
	if got := observer.countFrames(2418); got != 0 {
		t.Fatalf("channel peer received %d team beacon notices, want 0: %+v", got, observer.frames)
	}
}

// TestMPBeaconMemberListFollowsRoster 验证信标成员表随队伍成员加入、准备与退出同步刷新
//
// TestMPBeaconMemberListFollowsRoster verifies the beacon member map follows join, ready, and quit changes of the roster
func TestMPBeaconMemberListFollowsRoster(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 45, 4301, "example_leader")
	member := newMPTestClient(t, reg, e, 46, 4302, "example_member")
	leader.sess.SetLocation(game.DefaultHubSceneID, 5)

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	expectStatusFrame(t, leader.readUntil(2407), "StatusCode_OK")
	leader.drain()
	mp.HandleBeaconAction(e, leader.sess, leader.packet(2414, map[string]any{
		"action": "MPBeaconAction_PLACE", "position": map[string]any{"x": 1},
	}))
	expectStatusFrame(t, leader.readUntil(2415), "StatusCode_OK")
	leader.drain()

	beaconMembers := func() map[string]any {
		beacons := mp.BeaconsInChannel(game.DefaultHubSceneID, 5)
		if len(beacons) != 1 {
			t.Fatalf("beacons in channel = %+v", beacons)
		}
		members, _ := beacons[0]["members"].(map[string]any)
		return members
	}
	if members := beaconMembers(); len(members) != 1 {
		t.Fatalf("beacon members before join = %+v", members)
	}

	// 新成员加入后即使尚未准备，也应出现在信标成员表里，客户端人数显示才与队伍一致
	//
	// A new member appears in the beacon member map even before ready so the client count matches the team
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	expectStatusFrame(t, member.readUntil(2446), "StatusCode_OK")
	full := member.readUntil(2462)
	beacon, _ := full.body["beacon"].(map[string]any)
	if len(beacon) == 0 {
		t.Fatalf("2462 beacon is empty although the team has one: %+v", full.body)
	}
	if members, _ := beacon["members"].(map[string]any); len(members) != 2 {
		t.Fatalf("2462 beacon members = %+v", members)
	}
	leader.drain()
	member.drain()
	if members := beaconMembers(); len(members) != 2 {
		t.Fatalf("beacon members after join = %+v", members)
	}

	if !mp.SetMemberReady(e, 4302, true) {
		t.Fatal("SetMemberReady failed")
	}
	leader.drain()
	member.drain()
	if members := beaconMembers(); members["4302"] != true {
		t.Fatalf("beacon readiness of the joined member = %+v", members)
	}

	mp.HandleTeamQuit(e, member.sess, member.packet(2447, map[string]any{}))
	expectStatusFrame(t, member.readUntil(2448), "StatusCode_OK")
	leader.drain()
	member.drain()
	if members := beaconMembers(); len(members) != 1 {
		t.Fatalf("beacon members after quit = %+v", members)
	}
}

// TestMPTeamDismissRemovesSceneBeacon 验证解散队伍会向原队员清空信标并向频道内其他玩家广播墓碑
//
// TestMPTeamDismissRemovesSceneBeacon verifies dismissal clears the beacon for former members and broadcasts a tombstone to other channel players
func TestMPTeamDismissRemovesSceneBeacon(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 47, 4401, "example_leader")
	member := newMPTestClient(t, reg, e, 48, 4402, "example_member")
	observer := newMPTestClient(t, reg, e, 49, 4403, "example_observer")
	for _, c := range []*mpTestClient{leader, member, observer} {
		mpJoinSceneChannel(t, e, c, game.DefaultHubSceneID, 6)
	}

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	expectStatusFrame(t, leader.readUntil(2407), "StatusCode_OK")
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	expectStatusFrame(t, member.readUntil(2446), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member} {
		c.drain()
		c.resetFrames()
	}
	mp.HandleBeaconAction(e, leader.sess, leader.packet(2414, map[string]any{
		"action": "MPBeaconAction_PLACE", "position": map[string]any{"x": 1, "y": 2, "z": 3},
	}))
	expectStatusFrame(t, leader.readUntil(2415), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member, observer} {
		c.drain()
		c.resetFrames()
	}

	mp.HandleTeamDismiss(e, leader.sess, leader.packet(2451, map[string]any{}))
	expectStatusFrame(t, leader.readUntil(2452), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member} {
		expectStatusFrame(t, c.readUntil(2453), "StatusCode_OK")
		cleared := c.readUntil(2418)
		if beacon, _ := cleared.body["beacon"].(map[string]any); len(beacon) != 0 {
			t.Fatalf("2418 beacon not cleared for %d: %+v", c.pid, cleared.body)
		}
	}
	tombstone := observer.readUntil(2424)
	tombstones, _ := tombstone.body["beacons"].(map[string]any)
	value, ok := tombstones["4401"].(map[string]any)
	if !ok {
		t.Fatalf("2424 tombstone missing the owner key: %+v", tombstone.body)
	}
	if asUint(value["owner_id"]) == 4401 {
		t.Fatalf("2424 tombstone owner_id should differ from the key: %+v", tombstone.body)
	}
	if got := len(mp.BeaconsInChannel(game.DefaultHubSceneID, 6)); got != 0 {
		t.Fatalf("beacons in channel after dismiss = %d", got)
	}
}

// TestMPLeaderDisconnectRemovesSceneBeacon 验证队长断线解散队伍时同样广播撤除信标
//
// TestMPLeaderDisconnectRemovesSceneBeacon verifies a leader disconnect dissolves the team and also broadcasts beacon removal
func TestMPLeaderDisconnectRemovesSceneBeacon(t *testing.T) {
	t.Parallel()
	reg := mpRegistry(t)
	e := game.NewTestEngine(t, testConfig(t), reg, nil, nil)
	mp := game.NewMPManager()
	leader := newMPTestClient(t, reg, e, 50, 4501, "example_leader")
	member := newMPTestClient(t, reg, e, 51, 4502, "example_member")
	observer := newMPTestClient(t, reg, e, 52, 4503, "example_observer")
	for _, c := range []*mpTestClient{leader, member, observer} {
		mpJoinSceneChannel(t, e, c, game.DefaultHubSceneID, 7)
	}

	mp.HandleTeamCreate(e, leader.sess, leader.packet(2406, map[string]any{"team_name": "example_team"}))
	expectStatusFrame(t, leader.readUntil(2407), "StatusCode_OK")
	mp.HandleTeamJoin(e, member.sess, member.packet(2445, map[string]any{"team_id": 1}))
	expectStatusFrame(t, member.readUntil(2446), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member} {
		c.drain()
		c.resetFrames()
	}
	mp.HandleBeaconAction(e, leader.sess, leader.packet(2414, map[string]any{
		"action": "MPBeaconAction_PLACE", "position": map[string]any{"x": 1, "y": 2, "z": 3},
	}))
	expectStatusFrame(t, leader.readUntil(2415), "StatusCode_OK")
	for _, c := range []*mpTestClient{leader, member, observer} {
		c.drain()
		c.resetFrames()
	}

	mp.HandlePlayerDisconnect(e, 4501)
	cleared := member.readUntil(2418)
	if beacon, _ := cleared.body["beacon"].(map[string]any); len(beacon) != 0 {
		t.Fatalf("2418 beacon not cleared after leader disconnect: %+v", cleared.body)
	}
	tombstone := observer.readUntil(2424)
	tombstones, _ := tombstone.body["beacons"].(map[string]any)
	value, ok := tombstones["4501"].(map[string]any)
	if !ok {
		t.Fatalf("2424 tombstone missing the owner key: %+v", tombstone.body)
	}
	if asUint(value["owner_id"]) == 4501 {
		t.Fatalf("2424 tombstone owner_id should differ from the key: %+v", tombstone.body)
	}
	if got := len(mp.BeaconsInChannel(game.DefaultHubSceneID, 7)); got != 0 {
		t.Fatalf("beacons in channel after leader disconnect = %d", got)
	}
}
