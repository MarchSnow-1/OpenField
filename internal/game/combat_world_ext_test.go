// 本文件对大世界扩展协议进行单元测试，使用真实 descriptor 以严格模式校验 1322/1324/1326/1328/1702/1958 响应无未知字段丢弃，并验证装备分解后实例不可重复分解刷币
// 测试采用 net.Pipe 内存连接、临时 SQLite 库与 example 通用占位数据，不占用本地端口
//
// This file unit-tests world extension protocols, verifying with the real descriptor in strict mode that 1322/1324/1326/1328/1702/1958 responses drop no unknown fields, and that disassembled equipment instances cannot be disassembled again for repeated gold
// It uses net.Pipe, a temporary SQLite database, and generic example fixtures without binding OS ports
package game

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
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

const worldExtTestPID uint32 = 20260101

// worldExtResponseNumber 从严格解码后的响应读取数字字段，proto3 零值被省略时返回 "0"
//
// worldExtResponseNumber reads a numeric field from a strictly decoded response, returning "0" when proto3 omits the zero value
func worldExtResponseNumber(rsp map[string]any, key string) string {
	if v, ok := rsp[key]; ok {
		return fmt.Sprint(v)
	}
	return "0"
}

// worldExtTestEnv 持有协议注册表、引擎、内存会话与临时存储，供各用例复用
//
// worldExtTestEnv holds the registry, engine, in-memory session, and temporary store shared by test cases
type worldExtTestEnv struct {
	reg     *protocol.Registry
	engine  *Engine
	srv     *netx.Session
	client  net.Conn
	readBuf *bufio.Reader
	st      store.Store
}

// newWorldExtTestEnv 构造绑定 example 玩家的内存会话与临时 SQLite 存储
//
// newWorldExtTestEnv builds an in-memory session bound to the example player with a temporary SQLite store
func newWorldExtTestEnv(t *testing.T) *worldExtTestEnv {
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
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{PlayerID: worldExtTestPID, PlayerName: "example"}); err != nil {
		t.Fatalf("save example player: %v", err)
	}

	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = cli.Close() })
	sess := netx.NewSession(1, srv, reg, 0, 5*time.Second)
	sess.BindPlayer(worldExtTestPID, "example")
	go sess.Run(nil)
	t.Cleanup(func() { sess.Close() })

	engine := &Engine{reg: reg, store: st}
	return &worldExtTestEnv{
		reg:     reg,
		engine:  engine,
		srv:     sess,
		client:  cli,
		readBuf: bufio.NewReader(cli),
		st:      st,
	}
}

// worldExtRequest 将请求字段编码为对应 MsgID 的 Protobuf 载荷
//
// worldExtRequest encodes request fields into the Protobuf payload for the given MsgID
func worldExtRequest(t *testing.T, env *worldExtTestEnv, msgID uint32, fields map[string]any) netx.Packet {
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

// worldExtStrictResponse 读取指定 MsgID 的响应帧，先用 DiscardUnknown:false 严格解码拦截被静默丢弃的字段，再返回 proto 字段名 JSON
//
// worldExtStrictResponse reads the response frame for the given MsgID, strictly decodes it with DiscardUnknown false to catch silently dropped fields, and returns proto-name JSON
func worldExtStrictResponse(t *testing.T, env *worldExtTestEnv, msgID uint32) map[string]any {
	t.Helper()
	_ = env.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(env.readBuf, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		n := int(binary.BigEndian.Uint16(lb[:]))
		hb := make([]byte, n)
		if _, err := io.ReadFull(env.readBuf, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.reg.DecodePacketHead(hb)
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
		if err := env.strictDecodeBody(msgID, body); err != nil {
			t.Fatalf("strict decode response %d: %v\nserver dropped one or more unknown fields", msgID, err)
		}
		_, decoded, _, err := env.reg.DecodeBody(msgID, 0, body)
		if err != nil {
			t.Fatalf("decode response %d: %v", msgID, err)
		}
		jb, err := protocol.MarshalJSON(decoded)
		if err != nil {
			t.Fatalf("marshal response %d: %v", msgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("unmarshal response JSON %d: %v", msgID, err)
		}
		return out
	}
}

// strictDecodeBody 将二进制载荷解码为动态消息后重新编码为 JSON，再以严格模式解析，任何未知字段都会报错
//
// strictDecodeBody decodes binary payload into a dynamic message, re-encodes it to JSON, then parses strictly so any unknown field fails
func (env *worldExtTestEnv) strictDecodeBody(msgID uint32, body []byte) error {
	_, rawMsg, _, err := env.reg.DecodeBody(msgID, 0, body)
	if err != nil {
		return err
	}
	jb, err := protocol.MarshalJSON(rawMsg)
	if err != nil {
		return err
	}
	md, ok := env.reg.ByMsgID[msgID]
	if !ok {
		return io.ErrUnexpectedEOF
	}
	check := dynamicpb.NewMessage(md)
	return (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, check)
}

// worldExtStrictRoundTrip 对给定的 JSON 字段严格验证能否无丢弃编码到 MsgID 对应的消息
//
// worldExtStrictRoundTrip strictly verifies that the given JSON fields encode into the MsgID message without being dropped
func worldExtStrictRoundTrip(t *testing.T, env *worldExtTestEnv, msgID uint32, fields map[string]any) {
	t.Helper()
	md, ok := env.reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("missing descriptor for msg %d", msgID)
	}
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal fields for %d: %v", msgID, err)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, msg); err != nil {
		t.Fatalf("strict encode fields for %d rejected (unknown field dropped): %v", msgID, err)
	}
	encoded, err := env.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode fields for %d: %v", msgID, err)
	}
	if err := env.strictDecodeBody(msgID, encoded); err != nil {
		t.Fatalf("strict round-trip fields for %d: %v", msgID, err)
	}
}

// TestWorldExtFieldNamesMatchDescriptor 用真实 descriptor 严格校验 1322/1324/1326/1328/1702 全部字段拼写，防止 snake_case 误写被 DiscardUnknown 静默丢弃
//
// TestWorldExtFieldNamesMatchDescriptor strictly validates all field spellings for 1322/1324/1326/1328/1702 against the real descriptor, preventing snake_case mistakes from being silently dropped by DiscardUnknown
func TestWorldExtFieldNamesMatchDescriptor(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)

	worldExtStrictRoundTrip(t, env, 1322, map[string]any{
		"status":         "StatusCode_OK",
		"challenge_data": map[string]any{"challengeId": 1, "useTime": 2, "state": "Finish", "star": 3},
		"dynamicTreasureBoxBaseInfo": map[string]any{
			"boxId": 300000, "index": 1, "maxQuality": 4,
		},
	})
	worldExtStrictRoundTrip(t, env, 1324, map[string]any{
		"status":      "StatusCode_OK",
		"riddle_data": map[string]any{"riddleId": 1, "isWin": true, "state": "Finish"},
		"dynamicTreasureBoxBaseInfo": map[string]any{
			"boxId": 1, "index": 2, "maxQuality": 3,
		},
	})
	worldExtStrictRoundTrip(t, env, 1326, map[string]any{
		"status": "StatusCode_OK",
		"battle_data": map[string]any{
			"battleId": 1, "state": "Finish", "type": "EMissionType_ScenicSpot", "finishTimes": 1, "voiceId": 2,
		},
		"dynamicTreasureBoxBaseInfo": map[string]any{
			"boxId": 300000, "index": 1, "maxQuality": 4,
		},
	})
	worldExtStrictRoundTrip(t, env, 1328, map[string]any{
		"status":    "StatusCode_OK",
		"encounter": map[string]any{"battleId": 1, "state": "Finish", "boxId": 300000},
		"dynamicTreasureBoxBaseInfo": map[string]any{
			"boxId": 300000, "index": 1, "maxQuality": 4,
		},
	})
	worldExtStrictRoundTrip(t, env, 1702, map[string]any{
		"status": "StatusCode_OK",
		"weaponInstances": []map[string]any{{
			"weaponId": 1, "instanceId": 101, "attack": 10, "wearerId": 1,
			"level": 1, "strengthLevel": 1, "star": 1, "inscription1": 7,
			"durability": 100, "isLock": false,
		}},
		"inscriptions": []map[string]any{{
			"inscriptionId": 7, "level": 1, "weaponInstanceId": 101,
		}},
		"items": []map[string]any{},
	})
	worldExtStrictRoundTrip(t, env, 1958, map[string]any{
		"status":    "StatusCode_OK",
		"items":     []map[string]any{},
		"character": []map[string]any{},
		"weaponIds": []uint32{},
		"armorIds":  []uint32{},
	})
}

// TestWorldExtChallengeRspFieldsSurviveStrictDecode 触发 1322 真实响应并断言挑战数据与宝箱字段在严格模式下完整保留
//
// TestWorldExtChallengeRspFieldsSurviveStrictDecode triggers the real 1322 response and asserts challenge data and box fields survive strict decoding
func TestWorldExtChallengeRspFieldsSurviveStrictDecode(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.handleChallengeStateUpdate(env.srv, worldExtRequest(t, env, 1321, map[string]any{
		"challenge_id": 11, "battle_state": "Finish", "use_time": 12,
	}))
	rsp := worldExtStrictResponse(t, env, 1322)
	cdata, ok := rsp["challenge_data"].(map[string]any)
	if !ok {
		t.Fatalf("1322 challenge_data missing: %v", rsp)
	}
	if cdata["challengeId"] != float64(11) || cdata["useTime"] != float64(12) || cdata["state"] != "Finish" || cdata["star"] != float64(3) {
		t.Fatalf("1322 challenge_data fields dropped: %v", cdata)
	}
	box, ok := rsp["dynamicTreasureBoxBaseInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1322 dynamicTreasureBoxBaseInfo missing: %v", rsp)
	}
	if box["boxId"] != float64(300000) || box["index"] == nil {
		t.Fatalf("1322 dynamicTreasureBoxBaseInfo fields dropped: %v", box)
	}
}

// TestWorldExtChallengeStarFromConfig 验证 1322 按 Challenge.Challenge 的 StarTimer1/2/3 与毫秒用时计算星级
// 挑战 205001 的三档门槛为 120/80/40 秒，用例用时按毫秒给出，慢于最宽松阈值仍保留一星，缺配置或缺用时回退三星
//
// TestWorldExtChallengeStarFromConfig verifies 1322 derives the star from Challenge.Challenge StarTimer1/2/3 and the millisecond elapsed time
// Challenge 205001 uses 120/80/40 second thresholds while cases report milliseconds, slower than the loosest keeps one star, and missing config or time falls back to three
func TestWorldExtChallengeStarFromConfig(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		cid      uint32
		useTime  uint32
		wantStar float64
	}{
		{"fast", 205001, 30000, 3},
		{"middle", 205001, 60000, 2},
		{"slow", 205001, 100000, 1},
		{"over-time", 205001, 400000, 1},
		{"no-time", 205001, 0, 3},
		{"no-config", 11, 30000, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.SetTables(sharedClientTables(t))
			env.engine.handleChallengeStateUpdate(env.srv, worldExtRequest(t, env, 1321, map[string]any{
				"challenge_id": tc.cid, "battle_state": "Finish", "use_time": tc.useTime,
			}))
			rsp := worldExtStrictResponse(t, env, 1322)
			cdata, ok := rsp["challenge_data"].(map[string]any)
			if !ok || cdata["star"] != tc.wantStar {
				t.Fatalf("1322 star = %v, want %v: %v", cdata["star"], tc.wantStar, rsp)
			}
		})
	}
}

// TestWorldExtDungeonOperateStarFromElapsed 验证 1348 按 START/END 实际耗时与 Dungeon 表 StarTimer1/2/3 返回 consumeTime 与 star
// 副本 99030203 的三档门槛为 300/240/180 秒，用例直接回拨持久化起点避免真实等待
//
// TestWorldExtDungeonOperateStarFromElapsed verifies 1348 returns consumeTime and star from the START/END elapsed time and Dungeon StarTimer1/2/3
// Dungeon 99030203 uses 300/240/180 second thresholds, and cases rewind the persisted origin instead of sleeping
func TestWorldExtDungeonOperateStarFromElapsed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		elapsed     int64
		wantConsume uint64
		wantStar    float64
	}{
		{"fast", 100, 100, 3},
		{"middle", 200, 200, 2},
		{"slow", 250, 250, 1},
		{"over-time", 400, 400, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.SetTables(sharedClientTables(t))
			env.engine.invMu.Lock()
			ws := env.engine.loadWorldState(worldExtTestPID)
			ws.ActiveDungeonID = 99030203
			env.engine.saveWorldState(worldExtTestPID, ws)
			env.engine.invMu.Unlock()

			env.engine.handleDungeonOperate(env.srv, worldExtRequest(t, env, 1347, map[string]any{"operateType": uint32(0)}))
			startRsp := worldExtStrictResponse(t, env, 1348)
			if worldExtResponseNumber(startRsp, "consumeTime") != "0" || startRsp["star"] != float64(3) {
				t.Fatalf("1347 START reply unexpected: %v", startRsp)
			}

			env.engine.invMu.Lock()
			st := env.engine.loadWorldExt(worldExtTestPID)
			st.DungeonOperateStart = time.Now().UnixMilli() - tc.elapsed*1000
			env.engine.saveWorldExt(worldExtTestPID, st)
			env.engine.invMu.Unlock()

			env.engine.handleDungeonOperate(env.srv, worldExtRequest(t, env, 1347, map[string]any{"operateType": uint32(1)}))
			rsp := worldExtStrictResponse(t, env, 1348)
			if got := worldExtResponseNumber(rsp, "consumeTime"); got != fmt.Sprint(tc.wantConsume) {
				t.Fatalf("1348 consumeTime = %s, want %d: %v", got, tc.wantConsume, rsp)
			}
			if rsp["star"] != tc.wantStar {
				t.Fatalf("1348 star = %v, want %v: %v", rsp["star"], tc.wantStar, rsp)
			}
		})
	}
}

// TestWorldExtDungeonOperateWithoutStartFallsBack 验证没有 START 计时起点时 END 仍回退 0/3 且不误报耗时
//
// TestWorldExtDungeonOperateWithoutStartFallsBack verifies END without a START origin falls back to 0/3 instead of reporting a bogus elapsed time
func TestWorldExtDungeonOperateWithoutStartFallsBack(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.handleDungeonOperate(env.srv, worldExtRequest(t, env, 1347, map[string]any{"operateType": uint32(1)}))
	rsp := worldExtStrictResponse(t, env, 1348)
	if worldExtResponseNumber(rsp, "consumeTime") != "0" || rsp["star"] != float64(3) {
		t.Fatalf("1348 fallback reply unexpected: %v", rsp)
	}
}

// TestWorldExtRiddleRspFieldsSurviveStrictDecode 触发 1324 真实响应并断言谜题数据与宝箱字段完整保留
//
// TestWorldExtRiddleRspFieldsSurviveStrictDecode triggers the real 1324 response and asserts riddle data and box fields survive
func TestWorldExtRiddleRspFieldsSurviveStrictDecode(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.handleRiddleStateUpdate(env.srv, worldExtRequest(t, env, 1323, map[string]any{
		"riddle_id": 21, "battle_state": "Finish", "is_win": true,
	}))
	rsp := worldExtStrictResponse(t, env, 1324)
	rdata, ok := rsp["riddle_data"].(map[string]any)
	if !ok {
		t.Fatalf("1324 riddle_data missing: %v", rsp)
	}
	if rdata["riddleId"] != float64(21) || rdata["isWin"] != true || rdata["state"] != "Finish" {
		t.Fatalf("1324 riddle_data fields dropped: %v", rdata)
	}
	box, ok := rsp["dynamicTreasureBoxBaseInfo"].(map[string]any)
	if !ok || box["boxId"] != float64(21) || box["index"] == nil {
		t.Fatalf("1324 dynamicTreasureBoxBaseInfo fields dropped: %v", rsp)
	}
}

// TestWorldExtFlagBattleRspFieldsSurviveStrictDecode 触发 1326 真实响应并断言旗标战斗数据与宝箱字段完整保留
//
// TestWorldExtFlagBattleRspFieldsSurviveStrictDecode triggers the real 1326 response and asserts flag battle data and box fields survive
func TestWorldExtFlagBattleRspFieldsSurviveStrictDecode(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.handleFlagBattleStateUpdate(env.srv, worldExtRequest(t, env, 1325, map[string]any{
		"battle_id": 31, "battle_state": "Finish", "mission_type": "EMissionType_ScenicSpot",
	}))
	rsp := worldExtStrictResponse(t, env, 1326)
	bdata, ok := rsp["battle_data"].(map[string]any)
	if !ok {
		t.Fatalf("1326 battle_data missing: %v", rsp)
	}
	if bdata["battleId"] != float64(31) || bdata["state"] != "Finish" || bdata["finishTimes"] != float64(1) {
		t.Fatalf("1326 battle_data fields dropped: %v", bdata)
	}
	box, ok := rsp["dynamicTreasureBoxBaseInfo"].(map[string]any)
	if !ok || box["boxId"] != float64(300000) || box["index"] == nil {
		t.Fatalf("1326 dynamicTreasureBoxBaseInfo fields dropped: %v", rsp)
	}
}

// TestWorldExtEncounterRspFieldsSurviveStrictDecode 触发 1328 真实响应并断言遭遇战数据与宝箱字段完整保留
//
// TestWorldExtEncounterRspFieldsSurviveStrictDecode triggers the real 1328 response and asserts encounter data and box fields survive
func TestWorldExtEncounterRspFieldsSurviveStrictDecode(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.handleBattleEncounterStateUpdate(env.srv, worldExtRequest(t, env, 1327, map[string]any{
		"encounter_id": 41, "battleState": "Finish",
	}))
	rsp := worldExtStrictResponse(t, env, 1328)
	edata, ok := rsp["encounter"].(map[string]any)
	if !ok {
		t.Fatalf("1328 encounter missing: %v", rsp)
	}
	if edata["battleId"] != float64(41) || edata["state"] != "Finish" || edata["boxId"] != float64(300000) {
		t.Fatalf("1328 encounter fields dropped: %v", edata)
	}
	box, ok := rsp["dynamicTreasureBoxBaseInfo"].(map[string]any)
	if !ok || box["boxId"] != float64(300000) || box["index"] == nil {
		t.Fatalf("1328 dynamicTreasureBoxBaseInfo fields dropped: %v", rsp)
	}
}

// TestWorldExtInscriptionInlaidRspStrictDecode 触发 1702 真实响应并断言武器实例、铭文与道具三个必填字段在严格模式下保留
//
// TestWorldExtInscriptionInlaidRspStrictDecode triggers the real 1702 response and asserts the three required weapon, inscription, and item fields survive strict decoding
func TestWorldExtInscriptionInlaidRspStrictDecode(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 2, InstanceID: 101, Level: 1, Durability: 100})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	env.engine.handleWeaponInscriptionInlaid(env.srv, worldExtRequest(t, env, 1701, map[string]any{
		"weaponInstanceId": 101, "inscriptionId": 7,
	}))
	rsp := worldExtStrictResponse(t, env, 1702)
	if rsp["weaponInstances"] == nil || rsp["inscriptions"] == nil || rsp["items"] == nil {
		t.Fatalf("1702 required fields dropped: %v", rsp)
	}
	weapons, ok := rsp["weaponInstances"].([]any)
	if !ok || len(weapons) != 1 {
		t.Fatalf("1702 weaponInstances unexpected: %v", rsp["weaponInstances"])
	}
	wm := weapons[0].(map[string]any)
	if wm["instanceId"] != float64(101) || wm["inscription1"] != float64(7) {
		t.Fatalf("1702 weapon instance fields dropped: %v", wm)
	}
	inscriptions := rsp["inscriptions"].([]any)
	if len(inscriptions) != 1 {
		t.Fatalf("1702 inscriptions unexpected: %v", inscriptions)
	}
	im := inscriptions[0].(map[string]any)
	if im["inscriptionId"] != float64(7) || im["weaponInstanceId"] != float64(101) {
		t.Fatalf("1702 inscription fields dropped: %v", im)
	}
}

// TestWorldExtInscriptionLevelUsesPersistedAndConfig 验证 1702 的 inscriptions 与 items 都读取铭文真实等级
// 铭文 20205 的配置含 1 至 10 级，已存等级命中配置时直接采用，配置缺失时沿用已存等级，未记录时取最低档
//
// TestWorldExtInscriptionLevelUsesPersistedAndConfig verifies 1702 reports the real inscription level in both inscriptions and items
// Inscription 20205 configures levels one through ten, a stored level matching config is used as is, missing config keeps the stored level, and an unrecorded level takes the lowest tier
func TestWorldExtInscriptionLevelUsesPersistedAndConfig(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		iid       uint32
		persisted uint32
		wantLevel float64
	}{
		{"stored level", 20205, 3, 3},
		{"stored second level", 20205, 2, 2},
		{"config minimum", 20205, 0, 1},
		{"no config keeps stored", 7, 4, 4},
		{"no config fallback", 7, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.SetTables(sharedClientTables(t))
			env.engine.invMu.Lock()
			bag := env.engine.loadEquipBag(worldExtTestPID)
			bag.NextID = 100
			bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 2, InstanceID: 101, Level: 1, Durability: 100})
			env.engine.saveEquipBag(worldExtTestPID, bag)
			st := env.engine.loadWorldExt(worldExtTestPID)
			st.InscriptionLevels[101] = tc.persisted
			env.engine.saveWorldExt(worldExtTestPID, st)
			env.engine.invMu.Unlock()

			env.engine.handleWeaponInscriptionInlaid(env.srv, worldExtRequest(t, env, 1701, map[string]any{
				"weaponInstanceId": 101, "inscriptionId": tc.iid,
			}))
			rsp := worldExtStrictResponse(t, env, 1702)
			inscriptions, ok := rsp["inscriptions"].([]any)
			if !ok || len(inscriptions) != 1 {
				t.Fatalf("1702 inscriptions unexpected: %v", rsp["inscriptions"])
			}
			im := inscriptions[0].(map[string]any)
			if im["level"] != tc.wantLevel {
				t.Fatalf("1702 inscription level = %v, want %v: %v", im["level"], tc.wantLevel, im)
			}
			items, ok := rsp["items"].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("1702 items unexpected: %v", rsp["items"])
			}
			main, ok := items[0].(map[string]any)["mainItem"].(map[string]any)
			if !ok {
				t.Fatalf("1702 mainItem missing: %v", items[0])
			}
			ins, ok := main["inscription"].(map[string]any)
			if !ok || ins["level"] != tc.wantLevel {
				t.Fatalf("1702 item inscription level = %v, want %v: %v", ins, tc.wantLevel, main)
			}
		})
	}
}

// TestEquipDisassembleRemovesInstancesAndBlocksReplay 验证分解真正删除装备实例且重复分解被拒绝
// 本环境无对应配置行时按链路缺失处理：实例删除、无奖励发放、回包字段完整
//
// TestEquipDisassembleRemovesInstancesAndBlocksReplay verifies disassembly removes equipment instances and rejects replay of the same instance
// When no config row exists in this environment, the missing chain yields deletion with no reward and complete response fields
func TestEquipDisassembleRemovesInstancesAndBlocksReplay(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 2, InstanceID: 101, Level: 1})
	bag.Armors = append(bag.Armors, ArmorState{ArmorID: 3, InstanceID: 102, Level: 1})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	req := map[string]any{"weaponIds": []uint32{101}, "armorIds": []uint32{102}}
	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, req))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_OK" || rsp["character"] == nil {
		t.Fatalf("1958 first disassemble response incomplete: %v", rsp)
	}
	if items, ok := rsp["items"].([]any); ok && len(items) != 0 {
		t.Fatalf("disassembly must not grant unmapped rewards: %v", items)
	}
	wid := rsp["weaponIds"].([]any)
	aid := rsp["armorIds"].([]any)
	if len(wid) != 1 || wid[0] != float64(101) || len(aid) != 1 || aid[0] != float64(102) {
		t.Fatalf("1958 disassembled ids unexpected: %v", rsp)
	}
	env.engine.invMu.Lock()
	bag = env.engine.loadEquipBag(worldExtTestPID)
	env.engine.invMu.Unlock()
	if len(bag.Weapons) != 0 || len(bag.Armors) != 0 {
		t.Fatalf("disassembled instances still in bag: weapons=%v armors=%v", bag.Weapons, bag.Armors)
	}

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, req))
	replay := worldExtStrictResponse(t, env, 1958)
	if replay["status"] != "StatusCode_PARTIAL_EQUIP_DISASSEMBLE_FAILED" {
		t.Fatalf("replay should be rejected, got: %v", replay)
	}
	if items, ok := replay["items"].([]any); ok && len(items) != 0 {
		t.Fatalf("replay items must be empty: %v", replay["items"])
	}
	if ids, ok := replay["weaponIds"].([]any); ok && len(ids) != 0 {
		t.Fatalf("replay weaponIds must be empty: %v", replay["weaponIds"])
	}
	if ids, ok := replay["armorIds"].([]any); ok && len(ids) != 0 {
		t.Fatalf("replay armorIds must be empty: %v", replay["armorIds"])
	}
}

// TestEquipDisassembleRejectsLockedInstance 验证锁定实例无法被分解，金币不入账
//
// TestEquipDisassembleRejectsLockedInstance verifies locked instances cannot be disassembled and no gold is granted
func TestEquipDisassembleRejectsLockedInstance(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 2, InstanceID: 103, IsLock: true})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, map[string]any{
		"weaponIds": []uint32{103},
	}))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_PARTIAL_EQUIP_DISASSEMBLE_FAILED" {
		t.Fatalf("locked instance should reject disassembly, got: %v", rsp)
	}
	if items, ok := rsp["items"].([]any); ok && len(items) != 0 {
		t.Fatalf("locked reject items must be empty: %v", rsp["items"])
	}
	if ids, ok := rsp["weaponIds"].([]any); ok && len(ids) != 0 {
		t.Fatalf("locked reject weaponIds must be empty: %v", rsp["weaponIds"])
	}
	if ids, ok := rsp["armorIds"].([]any); ok && len(ids) != 0 {
		t.Fatalf("locked reject armorIds must be empty: %v", rsp["armorIds"])
	}
	env.engine.invMu.Lock()
	bag = env.engine.loadEquipBag(worldExtTestPID)
	env.engine.invMu.Unlock()
	if len(bag.Weapons) != 1 || bag.Weapons[0].InstanceID != 103 {
		t.Fatalf("locked instance should remain: %v", bag.Weapons)
	}
}

// disassembleResponseItemIDs 从 1958 items 中提取奖励道具编号，strict 解码后空列表会被省略
//
// disassembleResponseItemIDs extracts reward item IDs from 1958 items, where strict decoding omits empty lists
func disassembleResponseItemIDs(t *testing.T, rsp map[string]any) map[uint32]bool {
	t.Helper()
	out := make(map[uint32]bool)
	items, _ := rsp["items"].([]any)
	for _, raw := range items {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		main, ok := m["mainItem"].(map[string]any)
		if !ok {
			continue
		}
		id, ok := main["itemId"].(float64)
		if ok && id > 0 {
			out[uint32(id)] = true
		}
	}
	return out
}

// TestEquipDisassembleGrantsConfiguredWeaponRewards 验证武器按 Weapon.Weapon -> WeaponProperty 等级 -> WeaponDisassemble 真实配置链发奖
// 1101104 在 1 级命中 DisassembleID=101，其中 270 为 100% 保底，因此 270 必得
//
// TestEquipDisassembleGrantsConfiguredWeaponRewards verifies weapon rewards follow the real Weapon.Weapon -> WeaponProperty level -> WeaponDisassemble config chain
// Weapon 1101104 at level 1 resolves to DisassembleID 101, where item 270 is a guaranteed drop
func TestEquipDisassembleGrantsConfiguredWeaponRewards(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 1101104, InstanceID: 101, Level: 1})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, map[string]any{
		"weaponIds": []uint32{101},
	}))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1958 status = %v want OK", rsp["status"])
	}
	ids := disassembleResponseItemIDs(t, rsp)
	if !ids[270] {
		t.Fatalf("weapon disassemble must grant guaranteed material 270, items=%v", rsp["items"])
	}
	inv := env.engine.loadInventory(worldExtTestPID)
	if inv[270] < 1 {
		t.Fatalf("inventory item 270 = %d want >= 1", inv[270])
	}
}

// TestEquipDisassembleGrantsConfiguredArmorRewards 验证护甲/模组按 Armor.Armor -> ArmorProperty 等级 -> ArmorDisassemble 真实配置链发奖
// 2333010 的 ArmorPropertyID=1300，1 级命中 DisassembleID=301，其中 250 为 100% 保底
//
// TestEquipDisassembleGrantsConfiguredArmorRewards verifies armor/module rewards follow the real Armor.Armor -> ArmorProperty level -> ArmorDisassemble config chain
// Armor 2333010 has ArmorPropertyID 1300 whose level 1 resolves to DisassembleID 301, where item 250 is a guaranteed drop
func TestEquipDisassembleGrantsConfiguredArmorRewards(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Armors = append(bag.Armors, ArmorState{ArmorID: 2333010, InstanceID: 201, Level: 1})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, map[string]any{
		"armorIds": []uint32{201},
	}))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1958 status = %v want OK", rsp["status"])
	}
	ids := disassembleResponseItemIDs(t, rsp)
	if !ids[250] {
		t.Fatalf("armor disassemble must grant guaranteed material 250, items=%v", rsp["items"])
	}
	inv := env.engine.loadInventory(worldExtTestPID)
	if inv[250] < 1 {
		t.Fatalf("inventory item 250 = %d want >= 1", inv[250])
	}
}

// TestEquipDisassembleClearsInscription 验证分解带铭文武器时同步删除 WeaponInscriptions 状态，1702 不再列出该实例
//
// TestEquipDisassembleClearsInscription verifies disassembly removes the WeaponInscriptions state so 1702 no longer lists the instance
func TestEquipDisassembleClearsInscription(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 1101104, InstanceID: 101, Level: 1})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	st := env.engine.loadWorldExt(worldExtTestPID)
	st.WeaponInscriptions[101] = 7
	env.engine.saveWorldExt(worldExtTestPID, st)
	env.engine.invMu.Unlock()

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, map[string]any{
		"weaponIds": []uint32{101},
	}))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1958 status = %v want OK", rsp["status"])
	}
	env.engine.invMu.Lock()
	st = env.engine.loadWorldExt(worldExtTestPID)
	env.engine.invMu.Unlock()
	if _, ok := st.WeaponInscriptions[101]; ok {
		t.Fatalf("inscription for disassembled weapon still present: %v", st.WeaponInscriptions)
	}
}

// TestEquipDisassembleWornWeaponDoesNotResurrect 验证分解穿戴中默认武器后角色预设清空且后续读路径不再重生武器，next_id 不跳号
//
// TestEquipDisassembleWornWeaponDoesNotResurrect verifies disassembling a worn default weapon clears the preset and later reads do not resurrect it, without skipping next_id
func TestEquipDisassembleWornWeaponDoesNotResurrect(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	roster := env.engine.loadCharacters(worldExtTestPID)
	ch := roster[DefaultStarterCharID]
	ch.EquipmentPresets = []map[string]any{{"presetIndex": uint32(0), "weapon": uint32(101)}}
	roster[DefaultStarterCharID] = ch
	if err := env.engine.saveCharacters(worldExtTestPID, roster); err != nil {
		t.Fatalf("save roster: %v", err)
	}
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 1101104, InstanceID: 101, Level: 1, WearerID: DefaultStarterCharID})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, map[string]any{
		"weaponIds": []uint32{101},
	}))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1958 status = %v want OK", rsp["status"])
	}

	// 回包与后续角色快照都会触发 ensureDefaultEquipment，两次读路径都不应重建默认武器
	// Both the reply and a later character snapshot trigger ensureDefaultEquipment, and neither read path may rebuild the default weapon
	env.engine.buildPlayerCharactersProto(worldExtTestPID)
	env.engine.invMu.Lock()
	bag = env.engine.loadEquipBag(worldExtTestPID)
	roster = env.engine.loadCharacters(worldExtTestPID)
	env.engine.invMu.Unlock()
	if len(bag.Weapons) != 0 {
		t.Fatalf("disassembled default weapon resurrected: %+v", bag.Weapons)
	}
	if bag.NextID != 101 {
		t.Fatalf("next_id = %d want 101 (no skipped ID)", bag.NextID)
	}
	if got := readPresetWeaponFromState(roster[DefaultStarterCharID]); got != 0 {
		t.Fatalf("preset weapon = %d want 0 after disassembly", got)
	}
}

// readPresetWeaponFromState 读取角色 presetIndex=0 的武器槽，供同包测试直接断言持久化状态
//
// readPresetWeaponFromState reads the presetIndex=0 weapon slot for direct persisted-state assertions in this package
func readPresetWeaponFromState(ch CharacterState) uint32 {
	for _, p := range ch.EquipmentPresets {
		if readUint32Field(p, "presetIndex") == 0 {
			return readUint32Field(p, "weapon")
		}
	}
	return 0
}

// TestEquipDisassembleRejectsLockedInstanceWithTables 在真实配置表存在时验证锁定武器仍整单拒绝 1471 且回包列表为空
//
// TestEquipDisassembleRejectsLockedInstanceWithTables verifies locked weapons are still rejected as a whole with 1471 and empty response lists even when real config tables exist
func TestEquipDisassembleRejectsLockedInstanceWithTables(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	bag := env.engine.loadEquipBag(worldExtTestPID)
	bag.NextID = 100
	bag.Weapons = append(bag.Weapons, WeaponState{WeaponID: 1101104, InstanceID: 101, Level: 1, IsLock: true})
	env.engine.saveEquipBag(worldExtTestPID, bag)
	env.engine.invMu.Unlock()

	env.engine.handleEquipDisassemble(env.srv, worldExtRequest(t, env, 1957, map[string]any{
		"weaponIds": []uint32{101},
	}))
	rsp := worldExtStrictResponse(t, env, 1958)
	if rsp["status"] != "StatusCode_PARTIAL_EQUIP_DISASSEMBLE_FAILED" {
		t.Fatalf("locked weapon should be rejected, got: %v", rsp)
	}
	if ids := disassembleResponseItemIDs(t, rsp); len(ids) != 0 {
		t.Fatalf("locked reject must grant no items: %v", rsp["items"])
	}
	env.engine.invMu.Lock()
	bag = env.engine.loadEquipBag(worldExtTestPID)
	env.engine.invMu.Unlock()
	if len(bag.Weapons) != 1 || bag.Weapons[0].InstanceID != 101 {
		t.Fatalf("locked weapon must remain: %v", bag.Weapons)
	}
}

// worldExtPackBaseItemNum 从严格解码后的 1400 PackNotice 读取指定普通道具的数量字符串，缺失时返回空串
//
// worldExtPackBaseItemNum reads the base-item count string for the given item from a strictly decoded 1400 PackNotice, returning an empty string when absent
func worldExtPackBaseItemNum(t *testing.T, notice map[string]any, itemID uint32) string {
	t.Helper()
	items, ok := notice["items"].([]any)
	if !ok {
		t.Fatalf("1400 items missing: %v", notice)
	}
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		main, ok := item["mainItem"].(map[string]any)
		if !ok {
			continue
		}
		base, ok := main["baseItem"].(map[string]any)
		if !ok {
			continue
		}
		if uint32(readUint32Field(base, "itemId")) != itemID {
			continue
		}
		num, _ := base["num"].(string)
		return num
	}
	return ""
}

// TestWorldExtRiddle1551003Scene1001RewardAndReentry 验证世界挑战堆叠礼物 1551003 在雪花球场景 1001 发奖并在重进后恢复 1016.riddles
// 使用真实 Riddle/Reward 配置表，1323 Finish 后断言 1400 发放 item 192 x10，再用新引擎重进场景读取 1016 快照
//
// TestWorldExtRiddle1551003Scene1001RewardAndReentry verifies the Stack Giftbox riddle 1551003 grants its reward in snow-globe scene 1001 and restores 1016.riddles after re-entry
// It uses the real Riddle and Reward tables, asserts the 1400 pack grants item 192 x10 after a 1323 Finish, then re-enters with a fresh engine to read the 1016 snapshot
func TestWorldExtRiddle1551003Scene1001RewardAndReentry(t *testing.T) {
	t.Parallel()
	const (
		riddleID = uint32(1551003)
		sceneID  = uint32(1001)
		itemID   = uint32(192)
	)
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.onlineByPID = make(map[uint32]*netx.Session)
	env.engine.registerOnlineSession(worldExtTestPID, env.srv)
	t.Cleanup(func() { env.engine.unregisterOnlineSession(worldExtTestPID, env.srv) })
	env.srv.SetLocation(sceneID, 1)

	env.engine.handleRiddleStateUpdate(env.srv, worldExtRequest(t, env, 1323, map[string]any{
		"riddle_id": riddleID, "battle_state": "Finish", "is_win": true,
	}))
	rsp := worldExtStrictResponse(t, env, 1324)
	rdata, ok := rsp["riddle_data"].(map[string]any)
	if !ok || readUint32Field(rdata, "riddleId") != riddleID || rdata["state"] != "Finish" || rdata["isWin"] != true {
		t.Fatalf("1324 riddle_data = %v, want riddle 1551003 Finish", rsp["riddle_data"])
	}
	if num := worldExtPackBaseItemNum(t, worldExtStrictResponse(t, env, 1400), itemID); num != "10" {
		t.Fatalf("1400 item %d num = %q, want 10", itemID, num)
	}

	// 用新引擎模拟重进，确认进度从存档恢复且 1001 的 1016 快照带 riddles
	// Re-enter with a fresh engine to confirm the saved progress is restored and scene 1001's 1016 snapshot carries riddles
	reEntry := &Engine{reg: env.reg, store: env.st}
	reEntry.SetTables(sharedClientTables(t))
	snapshot := NewWorldInteractManager().BuildSceneDataSnapshot(reEntry, env.srv, sceneID, 1, nil, nil)
	riddles, ok := snapshot["riddles"].([]map[string]any)
	if !ok {
		t.Fatalf("1016 %d riddles missing: %v", sceneID, snapshot)
	}
	found := false
	for _, riddle := range riddles {
		if readUint32Field(riddle, "riddleId") != riddleID {
			continue
		}
		found = true
		if riddle["state"] != "Finish" || riddle["isWin"] != true {
			t.Fatalf("1016 riddle %d = %v, want Finish/Win", riddleID, riddle)
		}
	}
	if !found {
		t.Fatalf("1016 riddles missing riddle %d: %v", riddleID, riddles)
	}
	for _, key := range []string{"areas", "challenges", "flags", "flagIds", "dungeons", "treasureBoxes"} {
		if _, ok := snapshot[key]; !ok {
			t.Fatalf("1016 %d missing exploration field %s", sceneID, key)
		}
	}
	jb, err := json.Marshal(map[string]any{"status": "StatusCode_OK", "data": snapshot})
	if err != nil {
		t.Fatalf("marshal 1016 snapshot: %v", err)
	}
	if _, err := env.reg.EncodeJSON(1016, jb); err != nil {
		t.Fatalf("encode 1016 snapshot for scene %d: %v", sceneID, err)
	}

	hub := NewWorldInteractManager().BuildSceneDataSnapshot(reEntry, env.srv, 9999, 1, nil, nil)
	if _, ok := hub["riddles"]; ok {
		t.Fatalf("non-exploration scene 9999 should not carry riddles")
	}
}

// TestWorldExtChallengeFriendRankCarriesChallengeInfos 验证 1302 的 selfChallenge 带回按编号升序的最佳用时且保持毫秒原值
// 只有星级没有最佳用时的挑战不出现在 challenge_infos 中，没有好友数据源时 rankInfo 保持空数组
//
// TestWorldExtChallengeFriendRankCarriesChallengeInfos verifies 1302 selfChallenge carries best times sorted by challenge ID in milliseconds
// A challenge with only a star and no best time is absent from challenge_infos, and rankInfo stays an empty array without a friend source
func TestWorldExtChallengeFriendRankCarriesChallengeInfos(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		best    map[uint32]uint32
		stars   map[uint32]uint32
		wantIDs []float64
		wantUse []float64
	}{
		{"sorted millis", map[uint32]uint32{1105001: 32647, 205001: 90000, 7: 0}, map[uint32]uint32{7: 3}, []float64{205001, 1105001}, []float64{90000, 32647}},
		{"empty archive", nil, nil, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.invMu.Lock()
			st := env.engine.loadWorldExt(worldExtTestPID)
			for cid, useTime := range tc.best {
				st.ChallengeBestTimes[cid] = useTime
			}
			for cid, star := range tc.stars {
				st.ChallengeStars[cid] = star
			}
			env.engine.saveWorldExt(worldExtTestPID, st)
			env.engine.invMu.Unlock()

			env.engine.handleChallengeFriendRank(env.srv, worldExtRequest(t, env, 1301, map[string]any{}))
			rsp := worldExtStrictResponse(t, env, 1302)
			if rsp["status"] != "StatusCode_OK" {
				t.Fatalf("1302 status = %v want StatusCode_OK", rsp["status"])
			}
			if rankInfo, ok := rsp["rankInfo"].([]any); ok && len(rankInfo) != 0 {
				t.Fatalf("1302 rankInfo must stay empty without a friend source: %v", rankInfo)
			}
			self, ok := rsp["selfChallenge"].(map[string]any)
			if !ok {
				t.Fatalf("1302 selfChallenge missing: %v", rsp)
			}
			if self["player_id"] != float64(worldExtTestPID) {
				t.Fatalf("1302 selfChallenge player_id = %v want %d", self["player_id"], worldExtTestPID)
			}
			infos, _ := self["challenge_infos"].([]any)
			if len(infos) != len(tc.wantIDs) {
				t.Fatalf("1302 challenge_infos = %v want %d entries", self["challenge_infos"], len(tc.wantIDs))
			}
			for i, raw := range infos {
				info, ok := raw.(map[string]any)
				if !ok {
					t.Fatalf("1302 challenge_infos[%d] is not an object: %v", i, raw)
				}
				if info["challenge_id"] != tc.wantIDs[i] || info["use_time"] != tc.wantUse[i] {
					t.Fatalf("1302 challenge_infos[%d] = %v want id %v use_time %v", i, info, tc.wantIDs[i], tc.wantUse[i])
				}
			}
		})
	}
}

// TestWorldExtChallengeStarMillisecondBoundaries 验证毫秒用时在秒级阈值的 1000 倍边界上按客户端规则取档
// 挑战 205001 的 40/80 秒对应 40000/80000 毫秒，边界值保留高档，超出 1 毫秒即降档，挑战 1105001 的实测 32647 毫秒为二星
//
// TestWorldExtChallengeStarMillisecondBoundaries verifies millisecond elapsed time is tiered at the 1000x boundaries of the second thresholds, following the client rule
// Challenge 205001 maps 40/80 seconds to 40000/80000 milliseconds, where the boundary keeps the higher star and one more millisecond drops it, and challenge 1105001 at the measured 32647 milliseconds is two stars
func TestWorldExtChallengeStarMillisecondBoundaries(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		cid      uint32
		useTime  uint32
		wantStar float64
	}{
		{"three-star edge", 205001, 40000, 3},
		{"two-star after edge", 205001, 40001, 2},
		{"two-star edge", 205001, 80000, 2},
		{"one-star after edge", 205001, 80001, 1},
		{"reported challenge", 1105001, 32647, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.SetTables(sharedClientTables(t))
			env.engine.handleChallengeStateUpdate(env.srv, worldExtRequest(t, env, 1321, map[string]any{
				"challenge_id": tc.cid, "battle_state": "Finish", "use_time": tc.useTime,
			}))
			rsp := worldExtStrictResponse(t, env, 1322)
			cdata, ok := rsp["challenge_data"].(map[string]any)
			if !ok || cdata["star"] != tc.wantStar {
				t.Fatalf("1322 star = %v, want %v: %v", cdata["star"], tc.wantStar, rsp)
			}
		})
	}
}

// TestMigrateChallengeStarsOnLogin 验证登录迁移按毫秒最佳用时提升旧星级，并覆盖不降级、仅星级、仅用时、缺配置与零用时分支
// 挑战 205001 的三档门槛为 120/80/40 秒，旧值偏高时保留原值，配置缺失时不套用三星回退
//
// TestMigrateChallengeStarsOnLogin verifies the login migration raises legacy stars from millisecond best times and covers no-downgrade, star-only, time-only, missing config, and zero time
// Challenge 205001 uses 120/80/40 second thresholds, a higher stale value is kept, and missing config never applies the three-star fallback
func TestMigrateChallengeStarsOnLogin(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		cid      uint32
		best     uint32
		hasBest  bool
		star     uint32
		wantStar uint32
	}{
		{"raise low star", 205001, 30000, true, 1, 3},
		{"keep correct star", 205001, 30000, true, 3, 3},
		{"keep higher star", 205001, 100000, true, 3, 3},
		{"add missing star", 205001, 30000, true, 0, 3},
		{"keep star without time", 7, 0, false, 2, 2},
		{"skip missing config", 11, 30000, true, 1, 1},
		{"keep zero time", 205001, 0, true, 2, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.SetTables(sharedClientTables(t))
			env.engine.invMu.Lock()
			st := env.engine.loadWorldExt(worldExtTestPID)
			if tc.hasBest {
				st.ChallengeBestTimes[tc.cid] = tc.best
			}
			if tc.star != 0 {
				st.ChallengeStars[tc.cid] = tc.star
			}
			env.engine.saveWorldExt(worldExtTestPID, st)
			env.engine.invMu.Unlock()

			env.engine.migrateChallengeStarsOnLogin(worldExtTestPID)

			env.engine.invMu.Lock()
			st = env.engine.loadWorldExt(worldExtTestPID)
			env.engine.invMu.Unlock()
			if got := st.ChallengeStars[tc.cid]; got != tc.wantStar {
				t.Fatalf("challenge %d star = %d want %d", tc.cid, got, tc.wantStar)
			}
			if st.ChallengeStarVersion != challengeStarMigrationVersion {
				t.Fatalf("migration version = %d want %d", st.ChallengeStarVersion, challengeStarMigrationVersion)
			}
		})
	}
}

// TestMigrateChallengeStarsOnLoginIdempotent 验证登录入口执行一次后重复执行不再改动，版本回退后重算也保持同一结果
//
// TestMigrateChallengeStarsOnLoginIdempotent verifies one login entry migrates once and a repeated run, even after a version rollback, keeps the same result
func TestMigrateChallengeStarsOnLoginIdempotent(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	st := env.engine.loadWorldExt(worldExtTestPID)
	st.ChallengeBestTimes[205001] = 30000
	st.ChallengeStars[205001] = 1
	env.engine.saveWorldExt(worldExtTestPID, st)
	env.engine.invMu.Unlock()

	env.engine.repairLoginStateOnLoad(worldExtTestPID)
	env.engine.invMu.Lock()
	st = env.engine.loadWorldExt(worldExtTestPID)
	env.engine.invMu.Unlock()
	if st.ChallengeStars[205001] != 3 || st.ChallengeStarVersion != challengeStarMigrationVersion {
		t.Fatalf("first migration = star %d version %d, want 3/%d",
			st.ChallengeStars[205001], st.ChallengeStarVersion, challengeStarMigrationVersion)
	}

	// 回退版本号模拟存档回滚，第二次重算应因取 max 而不产生任何改动
	//
	// Roll the version back to simulate an archive rollback, and the second recompute must change nothing because it takes the max
	env.engine.invMu.Lock()
	st = env.engine.loadWorldExt(worldExtTestPID)
	st.ChallengeStarVersion = 0
	env.engine.saveWorldExt(worldExtTestPID, st)
	env.engine.invMu.Unlock()

	env.engine.migrateChallengeStarsOnLogin(worldExtTestPID)
	env.engine.invMu.Lock()
	st = env.engine.loadWorldExt(worldExtTestPID)
	env.engine.invMu.Unlock()
	if st.ChallengeStars[205001] != 3 || st.ChallengeStarVersion != challengeStarMigrationVersion {
		t.Fatalf("second migration = star %d version %d, want 3/%d",
			st.ChallengeStars[205001], st.ChallengeStarVersion, challengeStarMigrationVersion)
	}
}

// TestMigrateChallengeStarsOnLoginConcurrent 验证多个并发迁移在同一把 invMu 下串行完成且结果一致
//
// TestMigrateChallengeStarsOnLoginConcurrent verifies concurrent migrations serialize on the same invMu and end with one consistent result
func TestMigrateChallengeStarsOnLoginConcurrent(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	st := env.engine.loadWorldExt(worldExtTestPID)
	st.ChallengeBestTimes[1105001] = 32647
	st.ChallengeStars[1105001] = 1
	env.engine.saveWorldExt(worldExtTestPID, st)
	env.engine.invMu.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			env.engine.migrateChallengeStarsOnLogin(worldExtTestPID)
		}()
	}
	wg.Wait()

	env.engine.invMu.Lock()
	st = env.engine.loadWorldExt(worldExtTestPID)
	env.engine.invMu.Unlock()
	if st.ChallengeStars[1105001] != 2 || st.ChallengeStarVersion != challengeStarMigrationVersion {
		t.Fatalf("concurrent migration = star %d version %d, want 2/%d",
			st.ChallengeStars[1105001], st.ChallengeStarVersion, challengeStarMigrationVersion)
	}
}

// TestWorldExtChallengeFailRepliesFinishWithoutResult 验证 1321 的 Fail 与 Reset 不写成绩、星级与首通宝箱
// 回包改发 state=Finish 且不带 star 与 dynamicTreasureBoxBaseInfo，让客户端复原挑战点又不判为通关
//
// TestWorldExtChallengeFailRepliesFinishWithoutResult verifies 1321 Fail and Reset write neither results, stars, nor the first-clear box
// The reply switches to state=Finish without star or dynamicTreasureBoxBaseInfo, restoring the challenge point without counting a clear
func TestWorldExtChallengeFailRepliesFinishWithoutResult(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"Fail", "Reset"} {
		t.Run(state, func(t *testing.T) {
			env := newWorldExtTestEnv(t)
			env.engine.SetTables(sharedClientTables(t))
			env.engine.handleChallengeStateUpdate(env.srv, worldExtRequest(t, env, 1321, map[string]any{
				"challenge_id": 205001, "battle_state": state, "use_time": 5000,
			}))
			rsp := worldExtStrictResponse(t, env, 1322)
			cdata, ok := rsp["challenge_data"].(map[string]any)
			if !ok {
				t.Fatalf("1322 challenge_data missing: %v", rsp)
			}
			if cdata["state"] != "Finish" {
				t.Fatalf("1322 %s state = %v want Finish", state, cdata["state"])
			}
			if _, carried := cdata["star"]; carried {
				t.Fatalf("1322 %s reply must not carry star: %v", state, cdata)
			}
			if _, carried := rsp["dynamicTreasureBoxBaseInfo"]; carried {
				t.Fatalf("1322 %s reply must not carry a treasure box: %v", state, rsp)
			}
			if got := worldExtResponseNumber(cdata, "useTime"); got != "0" {
				t.Fatalf("1322 %s useTime = %s want 0", state, got)
			}

			env.engine.invMu.Lock()
			st := env.engine.loadWorldExt(worldExtTestPID)
			env.engine.invMu.Unlock()
			if _, recorded := st.ChallengeBestTimes[205001]; recorded {
				t.Fatalf("%s must not record a best time: %v", state, st.ChallengeBestTimes)
			}
			if _, recorded := st.ChallengeStars[205001]; recorded {
				t.Fatalf("%s must not record a star: %v", state, st.ChallengeStars)
			}
			if st.ChallengeRewarded[205001] {
				t.Fatalf("%s must not mark the first clear as rewarded", state)
			}
		})
	}
}

// TestWorldExtChallengeStartAckKeepsStateWithoutResult 验证 1321 的 Start 只回状态确认，不改动已有成绩
//
// TestWorldExtChallengeStartAckKeepsStateWithoutResult verifies a 1321 Start replies with a plain state acknowledgement and leaves stored results untouched
func TestWorldExtChallengeStartAckKeepsStateWithoutResult(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.SetTables(sharedClientTables(t))
	env.engine.invMu.Lock()
	st := env.engine.loadWorldExt(worldExtTestPID)
	st.ChallengeBestTimes[205001] = 30000
	st.ChallengeStars[205001] = 3
	env.engine.saveWorldExt(worldExtTestPID, st)
	env.engine.invMu.Unlock()

	env.engine.handleChallengeStateUpdate(env.srv, worldExtRequest(t, env, 1321, map[string]any{
		"challenge_id": 205001, "battle_state": "Start",
	}))
	rsp := worldExtStrictResponse(t, env, 1322)
	cdata, ok := rsp["challenge_data"].(map[string]any)
	if !ok || worldExtResponseNumber(cdata, "challengeId") != "205001" {
		t.Fatalf("1322 start challenge_data = %v want challengeId 205001", rsp["challenge_data"])
	}
	// Start 是 BattleState 零值，proto3 在线上省略该字段，客户端按零值即 Start 处理
	//
	// Start is the zero BattleState value that proto3 omits on the wire, so the client reads an absent state as Start
	if state, carried := cdata["state"]; carried && state != "Start" {
		t.Fatalf("1322 start state = %v want Start or absent", state)
	}
	if _, carried := cdata["star"]; carried {
		t.Fatalf("1322 start must not carry star: %v", cdata)
	}
	if _, carried := rsp["dynamicTreasureBoxBaseInfo"]; carried {
		t.Fatalf("1322 start must not carry a treasure box: %v", rsp)
	}

	env.engine.invMu.Lock()
	st = env.engine.loadWorldExt(worldExtTestPID)
	env.engine.invMu.Unlock()
	if st.ChallengeBestTimes[205001] != 30000 || st.ChallengeStars[205001] != 3 {
		t.Fatalf("start must not change stored results: best=%d star=%d", st.ChallengeBestTimes[205001], st.ChallengeStars[205001])
	}
}

// TestWorldExtChallengeFriendRankListsFriendResults 验证 1302.rankInfo 按官服形状带回有成绩的好友
// 条目为 ChallengeFriendRankInfo{playerInfo, challenge}，本人只在 selfChallenge，无成绩的好友不下发
//
// TestWorldExtChallengeFriendRankListsFriendResults verifies 1302.rankInfo carries friends with results in the official shape
// An entry is ChallengeFriendRankInfo{playerInfo, challenge}, the caller stays in selfChallenge, and a friend without results is omitted
func TestWorldExtChallengeFriendRankListsFriendResults(t *testing.T) {
	t.Parallel()
	const (
		friendWithResults = uint32(20260202)
		friendNoResults   = uint32(20260303)
	)
	env := newWorldExtTestEnv(t)
	for _, fid := range []uint32{friendWithResults, friendNoResults} {
		if err := env.st.SavePlayer(context.Background(), &store.PlayerProfile{PlayerID: fid, PlayerName: "example"}); err != nil {
			t.Fatalf("save friend %d: %v", fid, err)
		}
	}
	env.engine.invMu.Lock()
	social := env.engine.loadSocialExt(worldExtTestPID)
	social.Friends[friendWithResults] = true
	social.Friends[friendNoResults] = true
	env.engine.saveSocialExt(worldExtTestPID, social)
	friendExt := env.engine.loadWorldExt(friendWithResults)
	friendExt.ChallengeBestTimes[1105001] = 32647
	env.engine.saveWorldExt(friendWithResults, friendExt)
	env.engine.invMu.Unlock()

	env.engine.handleChallengeFriendRank(env.srv, worldExtRequest(t, env, 1301, map[string]any{}))
	rsp := worldExtStrictResponse(t, env, 1302)
	rank, ok := rsp["rankInfo"].([]any)
	if !ok || len(rank) != 1 {
		t.Fatalf("1302 rankInfo = %v want one friend with results", rsp["rankInfo"])
	}
	entry, ok := rank[0].(map[string]any)
	if !ok {
		t.Fatalf("1302 rankInfo entry type: %T", rank[0])
	}
	info, ok := entry["playerInfo"].(map[string]any)
	if !ok || info["playerId"] != float64(friendWithResults) {
		t.Fatalf("1302 playerInfo = %v want playerId %d", entry["playerInfo"], friendWithResults)
	}
	challenge, ok := entry["challenge"].(map[string]any)
	if !ok {
		t.Fatalf("1302 challenge missing: %v", entry)
	}
	if challenge["player_id"] != float64(friendWithResults) {
		t.Fatalf("1302 challenge.player_id = %v want %d", challenge["player_id"], friendWithResults)
	}
	infos, _ := challenge["challenge_infos"].([]any)
	if len(infos) != 1 {
		t.Fatalf("1302 challenge_infos = %v want one entry", challenge["challenge_infos"])
	}
	got, ok := infos[0].(map[string]any)
	if !ok || got["challenge_id"] != float64(1105001) || got["use_time"] != float64(32647) {
		t.Fatalf("1302 challenge info = %v want 1105001/32647", got)
	}
	self, ok := rsp["selfChallenge"].(map[string]any)
	if !ok || self["player_id"] != float64(worldExtTestPID) {
		t.Fatalf("1302 selfChallenge = %v want caller %d", rsp["selfChallenge"], worldExtTestPID)
	}
}
