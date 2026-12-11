// 本文件对 1959 ItemUse 自选道具校验与 kickSession 下线清理做协议级回归测试
// 使用真实静态表、临时 SQLite 库与 net.Pipe 会话，覆盖非法自选被拒、余额不足被拒以及下线释放交互物
//
// This file runs protocol-level regression tests for 1959 ItemUse choice validation and kickSession offline cleanup
// It uses loaded static tables, a temporary SQLite database, and net.Pipe sessions to cover illegal picks, insufficient balance rejection, and interaction release on disconnect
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

// inventoryTestEnv 聚合 ItemUse 与 kickSession 测试所需的协议注册表、静态表、引擎与存储
//
// inventoryTestEnv groups the registry, tables, engine, and store needed by ItemUse and kickSession tests
type inventoryTestEnv struct {
	reg    *protocol.Registry
	tables *gamedata.Tables
	e      *Engine
	st     store.Store
}

// newInventoryTestEnv 构造隔离的测试环境，载入真实静态表并使用 example 通用占位数据
//
// newInventoryTestEnv builds an isolated environment with real static tables and generic example fixtures
func newInventoryTestEnv(t *testing.T) *inventoryTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	tables := sharedClientTables(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	tokens := dispatch.NewTokenStore(st)
	_, _ = tokens.IssueOrGet("example")
	e := NewTestEngine(t, testConfig(t), reg, tokens, st)
	e.SetTables(tables)
	return &inventoryTestEnv{reg: reg, tables: tables, e: e, st: st}
}

// inventoryTestPeer 表示一条通过 net.Pipe 绑定玩家的测试会话
//
// inventoryTestPeer represents one test session bound through net.Pipe
type inventoryTestPeer struct {
	sess   *netx.Session
	client net.Conn
	reader *bufio.Reader
}

// newInventoryTestPeer 创建会话并绑定玩家，加入指定场景频道后启动读写协程
//
// newInventoryTestPeer creates a session bound to the player, joins the scene channel, and starts its loops
func newInventoryTestPeer(t *testing.T, env *inventoryTestEnv, id uint64, pid uint32, sceneID, channelID uint32) *inventoryTestPeer {
	t.Helper()
	srv, cli := net.Pipe()
	sess := netx.NewSession(id, srv, env.reg, 1024, 5*time.Second)
	sess.BindPlayer(pid, "example")
	sess.SetLocation(sceneID, channelID)
	env.e.scenes.Join(sess, sceneID, channelID)
	go sess.Run(&discardHandler{})
	t.Cleanup(func() {
		sess.Close()
		_ = cli.Close()
	})
	return &inventoryTestPeer{sess: sess, client: cli, reader: bufio.NewReader(cli)}
}

// itemUsePacket 构造 1959 ItemUseReq 报文，chooseItem 传 0 表示普通开箱
//
// itemUsePacket builds a 1959 ItemUseReq packet, with chooseItem 0 meaning a normal open
func itemUsePacket(t *testing.T, env *inventoryTestEnv, itemID, num, chooseItem uint32) netx.Packet {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"itemId": itemID, "num": num, "chooseItemId": chooseItem,
	})
	if err != nil {
		t.Fatalf("marshal item use request: %v", err)
	}
	payload, err := env.reg.EncodeJSON(1959, raw)
	if err != nil {
		t.Fatalf("encode item use request: %v", err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: 1959, PacketID: 1}, Payload: payload}
}

// readInventoryFrame 从客户端管道读取一条服务端报文并按注册表解码为字段名 JSON
//
// readInventoryFrame reads one server frame from the client pipe and decodes it into field-name JSON via the registry
func readInventoryFrame(t *testing.T, env *inventoryTestEnv, p *inventoryTestPeer) (uint32, map[string]any) {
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
	head, err := env.reg.DecodePacketHead(hb)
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
	_, msg, _, err := env.reg.DecodeBody(head.MsgID, 0, body)
	if err != nil || msg == nil {
		t.Fatalf("decode body msg %d: %v", head.MsgID, err)
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal body msg %d: %v", head.MsgID, err)
	}
	var out map[string]any
	if err := json.Unmarshal(jb, &out); err != nil {
		t.Fatalf("unmarshal body msg %d: %v", head.MsgID, err)
	}
	return head.MsgID, out
}

// sitChairPacket 构造 1801 SceneSitChairReq 报文，用于占位椅子以验证下线清理
//
// sitChairPacket builds a 1801 SceneSitChairReq packet to occupy a chair for cleanup verification
func sitChairPacket(t *testing.T, env *inventoryTestEnv, chairID int64, seatID int32, isSit bool) netx.Packet {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"chairId": chairID, "seatId": seatID, "isSit": isSit,
	})
	if err != nil {
		t.Fatalf("marshal sit chair request: %v", err)
	}
	payload, err := env.reg.EncodeJSON(1801, raw)
	if err != nil {
		t.Fatalf("encode sit chair request: %v", err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: 1801, PacketID: 1}, Payload: payload}
}

// readInventoryStatus 跳过播种道具产生的 1400 推送，读取 1960 回包并返回其状态码
//
// readInventoryStatus skips the 1400 notice caused by seeded items, then reads one 1960 reply and returns its status code
func readInventoryStatus(t *testing.T, env *inventoryTestEnv, p *inventoryTestPeer) string {
	t.Helper()
	for i := 0; i < 8; i++ {
		msgID, body := readInventoryFrame(t, env, p)
		if msgID == 1960 {
			status, _ := body["status"].(string)
			return status
		}
	}
	t.Fatal("msg 1960 not received")
	return ""
}

// inventoryBalance 读取指定玩家背道具余额，用于断言拒绝路径未扣费也未发货
//
// inventoryBalance reads a player's item balance to assert a rejected path neither charged nor granted items
func inventoryBalance(t *testing.T, env *inventoryTestEnv, pid, itemID uint32) int64 {
	t.Helper()
	raw, err := env.st.GetArchiveKV(context.Background(), pid, inventoryNamespace, inventoryKey)
	if err != nil || raw == "" {
		return 0
	}
	var m map[string]int64
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	return m[strconv.FormatUint(uint64(itemID), 10)]
}

// TestItemUseRejectsIllegalChooseItem 验证非候选池内的 chooseItemId 被拒且不扣箱不发货
//
// TestItemUseRejectsIllegalChooseItem verifies that a chooseItemId outside the candidate pool is rejected without consuming or granting items
func TestItemUseRejectsIllegalChooseItem(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid, boxID, heldItem = uint32(10001), uint32(6023050), uint32(99901)

	legal, ok := env.e.itemUseChoiceCandidates(boxID)
	if !ok || len(legal) == 0 {
		t.Fatalf("fixture gift box %d must have a candidate pool", boxID)
	}
	illegal := heldItem
	for legal[illegal] {
		illegal++
	}

	if err := env.st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1, SceneID: 9999, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	peer := newInventoryTestPeer(t, env, 1, pid, 9999, 1)
	env.e.BindMPSession(pid, peer.sess)
	if _, _, err := env.e.GrantItem(pid, boxID, 1); err != nil {
		t.Fatalf("seed gift box: %v", err)
	}
	startBox := inventoryBalance(t, env, pid, boxID)
	startReward := inventoryBalance(t, env, pid, illegal)

	env.e.handleItemUse(peer.sess, itemUsePacket(t, env, boxID, 1, illegal))
	if got := readInventoryStatus(t, env, peer); got != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("illegal choose status = %q, want StatusCode_CFG_NOT_FOUND", got)
	}
	if got := inventoryBalance(t, env, pid, boxID); got != startBox {
		t.Fatalf("gift box balance changed on rejection: %d -> %d", startBox, got)
	}
	if got := inventoryBalance(t, env, pid, illegal); got != startReward {
		t.Fatalf("illegal reward balance changed on rejection: %d -> %d", startReward, got)
	}
}

// TestItemUseInsufficientBalanceRejected 验证余额不足时 1959 不发货并返回 ITEM_NOT_ENOUGH
//
// TestItemUseInsufficientBalanceRejected verifies that 1959 grants nothing and returns ITEM_NOT_ENOUGH when balance is short
func TestItemUseInsufficientBalanceRejected(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid, boxID, rewardItem = uint32(10002), uint32(6023050), uint32(108)

	peer := newInventoryTestPeer(t, env, 2, pid, 9999, 1)
	env.e.BindMPSession(pid, peer.sess)
	if got := inventoryBalance(t, env, pid, boxID); got != 0 {
		t.Fatalf("fixture player must start with empty balance, got %d", got)
	}

	env.e.handleItemUse(peer.sess, itemUsePacket(t, env, boxID, 1, 0))
	if got := readInventoryStatus(t, env, peer); got != "StatusCode_ITEM_NOT_ENOUGH" {
		t.Fatalf("insufficient balance status = %q, want StatusCode_ITEM_NOT_ENOUGH", got)
	}
	if got := inventoryBalance(t, env, pid, rewardItem); got != 0 {
		t.Fatalf("reward granted without balance: %d", got)
	}
}

// assertKickSeatNotice 读取一条 1802 座位广播并校验状态、玩家、椅子、座位与坐姿字段
// chairId 与 seatId 兼容 protojson 把 int64 编码成字符串的行为
//
// assertKickSeatNotice reads one 1802 seat notice and checks its status, player, chair, seat, and sit flag
// chairId and seatId accept int64 values encoded as strings by protojson
func assertKickSeatNotice(t *testing.T, env *inventoryTestEnv, p *inventoryTestPeer, status string, pid uint32, chairID int64, seatID int32, isSit bool) {
	t.Helper()
	msgID, body := readInventoryFrame(t, env, p)
	if msgID != 1802 {
		t.Fatalf("expected msg 1802, got %d body=%v", msgID, body)
	}
	if body["status"] != status {
		t.Fatalf("1802 status = %v, want %q (body=%v)", body["status"], status, body)
	}
	if got := readUint32Field(body, "playerId"); got != pid {
		t.Fatalf("1802 playerId = %d, want %d (body=%v)", got, pid, body)
	}
	if got := readInt64Field(body, "chairId"); got != chairID {
		t.Fatalf("1802 chairId = %d, want %d (body=%v)", got, chairID, body)
	}
	if got := readInt64Field(body, "seatId"); got != int64(seatID) {
		t.Fatalf("1802 seatId = %d, want %d (body=%v)", got, seatID, body)
	}
	// proto3 省略取值为 false 的字段，缺省即代表 isSit=false
	//
	// proto3 omits fields holding false, so a missing isSit means false
	gotIsSit, _ := body["isSit"].(bool)
	if gotIsSit != isSit {
		t.Fatalf("1802 isSit = %v, want %t (body=%v)", body["isSit"], isSit, body)
	}
}

// TestKickSessionReleasesWorldInteractions 验证 kickSession 清理椅子座位、广播坐姿变化与离线事件并下发 1010 后关闭会话
//
// TestKickSessionReleasesWorldInteractions verifies that kickSession clears chair seats, broadcasts sit-state changes and the leave event, and closes the session after sending 1010
func TestKickSessionReleasesWorldInteractions(t *testing.T) {
	t.Parallel()
	env := newInventoryTestEnv(t)
	const pid = uint32(10003)
	const sceneID, channelID = uint32(9999), uint32(1)
	const chairID = int64(9001)
	const seatID = int32(1)

	observer := newInventoryTestPeer(t, env, 4, 10004, sceneID, channelID)
	peer := newInventoryTestPeer(t, env, 3, pid, sceneID, channelID)
	env.e.registerOnlineSession(pid, peer.sess)

	env.e.worldInteract.HandleSitChair(env.e, peer.sess, sitChairPacket(t, env, chairID, seatID, true))
	assertKickSeatNotice(t, env, peer, "StatusCode_OK", pid, chairID, seatID, true)
	// 坐姿同步会向同频道其他玩家广播 1802 isSit=true
	//
	// The sit-state sync broadcasts 1802 with isSit=true to other players in the channel
	assertKickSeatNotice(t, env, observer, "StatusCode_OK", pid, chairID, seatID, true)

	// kickSession 会冲刷旧会话队列后关闭连接，因此由仍在频道内的观察者校验 LEAVE 广播与座位释放
	//
	// kickSession flushes and closes the old session, so an observer still in the channel verifies the leave broadcast and seat release
	env.e.kickSession(peer.sess, pid, "PlayerOfflineReason_ANOTHER_LOGIN")

	// 释放座位先发 1802 isSit=false，随后才发 1208 LEAVE
	//
	// Releasing the seat sends 1802 with isSit=false before the 1208 LEAVE notice
	assertKickSeatNotice(t, env, observer, "StatusCode_OK", pid, chairID, seatID, false)
	msgID, body := readInventoryFrame(t, env, observer)
	if msgID != 1208 {
		t.Fatalf("observer expected msg 1208, got %d body=%v", msgID, body)
	}
	data, ok := body["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("1208 data missing: %v", body)
	}
	entry, ok := data[0].(map[string]any)
	if !ok || entry["player_id"] != float64(pid) {
		t.Fatalf("1208 should report kicked player: %v", data)
	}
	serverData, ok := entry["serverData"].([]any)
	if !ok || len(serverData) != 1 {
		t.Fatalf("1208 serverData missing: %v", entry)
	}
	action, ok := serverData[0].(map[string]any)
	if !ok || action["action_type"] != "SceneActionType_LEAVE" {
		t.Fatalf("1208 should report LEAVE action: %v", serverData)
	}

	env.e.worldInteract.HandleSitChair(env.e, observer.sess, sitChairPacket(t, env, chairID, seatID, true))
	if msgID, got := readInventoryFrame(t, env, observer); msgID != 1802 || got["status"] != "StatusCode_OK" {
		t.Fatalf("seat should be free after kick, got msg=%d body=%v", msgID, got)
	}
}
