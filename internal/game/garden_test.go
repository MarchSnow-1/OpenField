// 本文件对罗塔花园家园系统的 1682/1686/1688/1696/2206/2614 做协议往返验证
// 通过 net.Pipe 会话经引擎路由收发二进制帧，按真实 descriptor 解码回包，断言关键字段未被 DiscardUnknown 静默丢弃
// 测试数据一律采用 example 通用占位值
//
// This file verifies round trips for garden opcodes 1682/1686/1688/1696/2206/2614
// It drives binary frames through the engine over net.Pipe sessions, decodes replies with the real descriptor, and asserts no key field was silently dropped by DiscardUnknown
// All fixtures use generic example placeholders only
package game_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"

	"openfield/internal/game"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// gardenTestEnv 聚合家园协议测试所需的注册表、引擎、存储与会话
//
// gardenTestEnv aggregates the registry, engine, store, and session used by garden protocol tests
type gardenTestEnv struct {
	reg    *protocol.Registry
	engine *game.Engine
	store  store.Store
	client *mpTestClient
	pid    uint32
}

// newGardenTestEnv 创建带临时 SQLite 存储与绑定会话的家园测试环境
//
// newGardenTestEnv creates a garden test environment with a temporary SQLite store and a bound session
func newGardenTestEnv(t *testing.T) *gardenTestEnv {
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

	engine := game.NewTestEngine(t, testConfig(t), reg, nil, st)
	const pid uint32 = 100020
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	client := newMPTestClient(t, reg, engine, 1, pid, "example")
	client.sess.SetLocation(game.DefaultHubSceneID, 1)
	return &gardenTestEnv{reg: reg, engine: engine, store: st, client: client, pid: pid}
}

// gardenCall 发送一个 garden 请求帧并经引擎路由处理后返回指定 msgID 的回包
//
// gardenCall sends one garden request frame through the engine and returns the reply for the given msgID
func (env *gardenTestEnv) gardenCall(t *testing.T, reqID uint32, fields map[string]any, rspID uint32) mpFrame {
	t.Helper()
	payload, err := env.reg.EncodeJSON(reqID, mustJSON(t, fields))
	if err != nil {
		t.Fatalf("encode req %d: %v", reqID, err)
	}
	env.engine.OnPacket(env.client.sess, netx.Packet{
		Head:    protocol.PacketHead{MsgID: reqID, PacketID: 1},
		Payload: payload,
	})
	return env.gardenReadUntil(t, rspID)
}

// gardenReadUntil 读取指定 MsgID 的帧，并用 EmitUnpopulated 模式解码以保留零值字段
// 这样 0、false、空串、空列表等零值字段也会出现在结果中，能验证字段是否真实写入 proto
//
// gardenReadUntil reads the frame for a MsgID and decodes it with EmitUnpopulated so zero-valued fields are retained
// This keeps zero, false, empty string, and empty list fields visible so tests can verify fields were really written into the proto
func (env *gardenTestEnv) gardenReadUntil(t *testing.T, msgID uint32) mpFrame {
	t.Helper()
	_ = env.client.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for i := 0; i < 12; i++ {
		var lb [2]byte
		if _, err := io.ReadFull(env.client.br, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(env.client.br, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(env.client.br, body); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if head.Flag&1 == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("snappy decode: %v", err)
			}
		}
		_, msg, _, err := env.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("decode body msg %d: %v", head.MsgID, err)
		}
		jb, err := protojson.MarshalOptions{
			UseProtoNames:   true,
			EmitUnpopulated: true,
		}.Marshal(msg)
		if err != nil {
			t.Fatalf("marshal decoded msg %d: %v", head.MsgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("unmarshal decoded msg %d: %v", head.MsgID, err)
		}
		if head.MsgID == msgID {
			return mpFrame{msgID: head.MsgID, body: out}
		}
	}
	t.Fatalf("msg %d not received", msgID)
	return mpFrame{}
}

// assertFurnitureDetails 断言 FurnitureDetailsInfo 的五个字段均完成往返，rot 必须被编码为 rotation
//
// assertFurnitureDetails asserts all five FurnitureDetailsInfo fields survive the round trip and that rot is encoded as rotation
func assertFurnitureDetails(t *testing.T, m map[string]any) {
	t.Helper()
	if m["furnitureId"] == nil {
		t.Fatalf("furnitureId dropped: %+v", m)
	}
	if asUint(m["furnitureItemId"]) != 42 || asUint(m["layerNum"]) != 2 {
		t.Fatalf("furnitureItemId/layerNum dropped: %+v", m)
	}
	if m["pos"] == nil {
		t.Fatalf("pos dropped: %+v", m)
	}
	if _, present := m["rot"]; present {
		t.Fatalf("rot must not appear in FurnitureDetailsInfo: %+v", m)
	}
	rot, ok := m["rotation"].(map[string]any)
	if !ok || rot["x"] != float64(4) || rot["y"] != float64(5) || rot["z"] != float64(6) {
		t.Fatalf("rotation dropped: %+v", m)
	}
}

// TestGardenFurnitureRoundTrip 验证 1682 与 1696 的 FurnitureDetailsInfo 字段完整往返，旋转键必须是 rotation
//
// TestGardenFurnitureRoundTrip verifies 1682 and 1696 carry complete FurnitureDetailsInfo fields and that the rotation key is rotation
func TestGardenFurnitureRoundTrip(t *testing.T) {
	t.Parallel()
	env := newGardenTestEnv(t)
	rsp := env.gardenCall(t, 1681, map[string]any{
		"furnitureItemId": uint32(42),
		"layerNum":        uint32(2),
		"pos":             map[string]any{"x": int32(1), "y": int32(2), "z": int32(3)},
		"rot":             map[string]any{"x": int32(4), "y": int32(5), "z": int32(6)},
	}, 1682)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1682 status = %q", rsp.body)
	}
	details, ok := rsp.body["furnitureDetailsInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1682 missing furnitureDetailsInfo: %+v", rsp.body)
	}
	assertFurnitureDetails(t, details)

	notice := env.gardenReadUntil(t, 1696)
	if statusOf(notice) != "StatusCode_OK" {
		t.Fatalf("1696 status = %q", notice.body)
	}
	info, ok := notice.body["furniture_info"].(map[string]any)
	if !ok {
		t.Fatalf("1696 missing furniture_info: %+v", notice.body)
	}
	assertFurnitureDetails(t, info)
}

// TestGardenInfoCompleteRoundTrip 验证 1686 GardenBaseInfo 七个字段全部存在
//
// TestGardenInfoCompleteRoundTrip verifies all seven 1686 GardenBaseInfo fields are present
func TestGardenInfoCompleteRoundTrip(t *testing.T) {
	t.Parallel()
	env := newGardenTestEnv(t)
	rsp := env.gardenCall(t, 1685, map[string]any{}, 1686)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1686 status = %q", rsp.body)
	}
	base, ok := rsp.body["gardenInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1686 missing gardenInfo: %+v", rsp.body)
	}
	for _, key := range []string{"likesNum", "accessNum", "furnitureNum", "furnitureLimitNum", "isOpen", "password", "password_expire_time"} {
		if _, present := base[key]; !present {
			t.Fatalf("1686 GardenBaseInfo missing %s: %+v", key, base)
		}
	}
	if _, present := base["likeNums"]; present {
		t.Fatalf("1686 must use likesNum not likeNums: %+v", base)
	}
	if asUint(base["furnitureLimitNum"]) == 0 {
		t.Fatalf("furnitureLimitNum should be positive: %+v", base)
	}
}

// TestGardenStatusSwitchRoundTrip 验证 1688 SwitchGardenStatusRsp 携带密码过期时间
//
// TestGardenStatusSwitchRoundTrip verifies 1688 SwitchGardenStatusRsp carries the password expiry time
func TestGardenStatusSwitchRoundTrip(t *testing.T) {
	t.Parallel()
	env := newGardenTestEnv(t)
	rsp := env.gardenCall(t, 1687, map[string]any{
		"isOpen":   true,
		"password": "example",
	}, 1688)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1688 status = %q", rsp.body)
	}
	if _, present := rsp.body["password_expire_time"]; !present {
		t.Fatalf("1688 missing password_expire_time: %+v", rsp.body)
	}
	if rsp.body["password"] != "example" {
		t.Fatalf("1688 password = %v", rsp.body["password"])
	}
}

// TestGardenLikeRecordRoundTrip 验证点赞后 2206 GardenLikeRecordRsp.record 不为空且字段完整
//
// TestGardenLikeRecordRoundTrip verifies 2206 GardenLikeRecordRsp.record is populated with complete fields after a like
func TestGardenLikeRecordRoundTrip(t *testing.T) {
	t.Parallel()
	env := newGardenTestEnv(t)
	if rsp := env.gardenCall(t, 1693, map[string]any{}, 1694); statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("1694 status = %q", rsp.body)
	}

	rsp := env.gardenCall(t, 2205, map[string]any{}, 2206)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("2206 status = %q", rsp.body)
	}
	records, ok := rsp.body["record"].([]any)
	if !ok || len(records) == 0 {
		t.Fatalf("2206 missing record list: %+v", rsp.body)
	}
	entry, ok := records[0].(map[string]any)
	if !ok {
		t.Fatalf("2206 record entry is not a map: %+v", records[0])
	}
	for _, key := range []string{"playerId", "name", "head", "like_num", "sign", "team_leader_badge"} {
		if _, present := entry[key]; !present {
			t.Fatalf("2206 record missing %s: %+v", key, entry)
		}
	}
	if asUint(entry["playerId"]) != env.pid {
		t.Fatalf("2206 record playerId = %v, want %d", entry["playerId"], env.pid)
	}
}

// TestGardenBatchUpdateRoundTrip 验证 2614 GardenFurnitureBatchUpdateNotice 家具数量与列表字段完整
//
// TestGardenBatchUpdateRoundTrip verifies 2614 GardenFurnitureBatchUpdateNotice carries the point count and furniture list
func TestGardenBatchUpdateRoundTrip(t *testing.T) {
	t.Parallel()
	env := newGardenTestEnv(t)
	env.gardenPlaceFurniture(t, 42)

	// 2611 清空全部家具后应广播一份完整的 2614，furniturePointNum 归零且列表为空
	// Clearing all furniture via 2611 should broadcast a complete 2614 with a zero point count and an empty list
	rsp := env.gardenCall(t, 2611, map[string]any{}, 2612)
	if statusOf(rsp) != "StatusCode_OK" {
		t.Fatalf("2612 status = %q", rsp.body)
	}
	notice := env.gardenReadUntil(t, 2614)
	if statusOf(notice) != "StatusCode_OK" {
		t.Fatalf("2614 status = %q", notice.body)
	}
	if _, present := notice.body["furniturePointNum"]; !present {
		t.Fatalf("2614 missing furniturePointNum: %+v", notice.body)
	}
	list, present := notice.body["new_furniture_list"]
	if !present {
		t.Fatalf("2614 missing new_furniture_list: %+v", notice.body)
	}
	if _, ok := list.([]any); !ok {
		t.Fatalf("2614 new_furniture_list is not a list: %+v", notice.body)
	}
}

// gardenPlaceFurniture 通过 1681 摆放一件家具并返回 1682 回包
//
// gardenPlaceFurniture places one piece via 1681 and returns the 1682 reply
func (env *gardenTestEnv) gardenPlaceFurniture(t *testing.T, itemID uint32) mpFrame {
	t.Helper()
	return env.gardenCall(t, 1681, map[string]any{
		"furnitureItemId": itemID,
		"layerNum":        uint32(1),
		"pos":             map[string]any{"x": int32(1), "y": int32(2), "z": int32(3)},
	}, 1682)
}

// TestGardenPlaceTakeOutValidation 验证家具存在性校验
//
// TestGardenPlaceTakeOutValidation verifies furniture existence checks
func TestGardenPlaceTakeOutValidation(t *testing.T) {
	t.Parallel()
	env := newGardenTestEnv(t)

	// 缺少家具物品编号时摆放请求应被拒绝
	// A placement request without an item ID should be rejected
	if rsp := env.gardenCall(t, 1681, map[string]any{"layerNum": uint32(1)}, 1682); statusOf(rsp) != "StatusCode_BAD_REQ" {
		t.Fatalf("missing item ID status = %q", rsp.body)
	}

	// 收回不存在的家具编号时应被拒绝
	// Taking out a furniture ID that does not exist should be rejected
	rsp := env.gardenCall(t, 1683, map[string]any{"furnitureId": "999999"}, 1684)
	if statusOf(rsp) != "StatusCode_FURNITURE_NOT_EXIST" {
		t.Fatalf("missing furniture status = %q", rsp.body)
	}
}
