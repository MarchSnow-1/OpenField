// 本文件对角色养成、编队、时装预设、商店购买与抽卡系统进行端到端二进制协议集成测试
// 全部使用内存管道 net.Pipe() 与临时 SQLite 库，测试数据仅采用 example 通用占位值
//
// This file runs end-to-end binary protocol tests for character progression, teams, outfit presets, shops, and gacha
// It uses in-memory net.Pipe() and a temporary SQLite database with generic example fixtures
package game_test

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

	"openfield/internal/config"
	"openfield/internal/dispatch"
	"openfield/internal/game"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

func TestCharacterShopAndGachaFlows(t *testing.T) {
	t.Parallel()
	reg := sharedClientRegistry(t)
	tables := sharedClientTables(t)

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
	engine.SetTables(tables)

	srvConn, cliConn := net.Pipe()
	defer cliConn.Close()
	sess := netx.NewSession(1, srvConn, reg, 1024, 5*time.Second)
	go sess.Run(engine)
	defer sess.Close()

	br := bufio.NewReader(cliConn)
	sendReq := func(msgID, pktID uint32, body map[string]any) {
		t.Helper()
		jb, _ := json.Marshal(body)
		pbBytes, err := reg.EncodeJSON(msgID, jb)
		if err != nil {
			t.Fatalf("encode msg %d: %v", msgID, err)
		}
		headBytes, _ := reg.EncodePacketHead(protocol.PacketHead{
			MsgID:    msgID,
			BodyLen:  uint32(len(pbBytes)),
			PacketID: pktID,
		})
		frame := make([]byte, 2+len(headBytes)+len(pbBytes))
		binary.BigEndian.PutUint16(frame[0:2], uint16(len(headBytes)))
		copy(frame[2:], headBytes)
		copy(frame[2+len(headBytes):], pbBytes)
		if _, err := cliConn.Write(frame); err != nil {
			t.Fatalf("write frame %d: %v", msgID, err)
		}
	}

	readUntil := func(wantMsgID uint32) map[string]any {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			_ = cliConn.SetReadDeadline(deadline)
			var lb [2]byte
			if _, err := io.ReadFull(br, lb[:]); err != nil {
				t.Fatalf("read headLen waiting for %d: %v", wantMsgID, err)
			}
			hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
			if _, err := io.ReadFull(br, hb); err != nil {
				t.Fatalf("read head waiting for %d: %v", wantMsgID, err)
			}
			head, err := reg.DecodePacketHead(hb)
			if err != nil {
				t.Fatalf("decode head: %v", err)
			}
			body := make([]byte, head.BodyLen)
			if _, err := io.ReadFull(br, body); err != nil {
				t.Fatalf("read body: %v", err)
			}
			if head.Flag == 1 {
				body, err = snappy.Decode(nil, body)
				if err != nil {
					t.Fatalf("snappy decode: %v", err)
				}
			}
			if head.MsgID != wantMsgID {
				continue
			}
			_, msg, _, err := reg.DecodeBody(head.MsgID, 0, body)
			if err != nil {
				t.Fatalf("decode body %d: %v", head.MsgID, err)
			}
			jb, _ := protocol.MarshalJSON(msg)
			var out map[string]any
			_ = json.Unmarshal(jb, &out)
			return out
		}
		t.Fatalf("timed out waiting for msg %d", wantMsgID)
		return nil
	}

	sendReq(1001, 1, map[string]any{"login_token": acc.Token, "sdkUid": "100001"})
	readUntil(1002)
	sendReq(1003, 2, map[string]any{})
	readUntil(1004)
	sendReq(1005, 3, map[string]any{})
	readUntil(1016)

	// 1. 角色升级与时装预设更新
	// 一本最低档经验书只够升到 2 级，等级是否上升取决于真实经验表而非书本数
	//
	// 1. Character level up & outfit preset update
	// One lowest-tier book only covers level 2, so the level gain follows the real experience sheet rather than the book count
	sendReq(1039, 4, map[string]any{"charId": game.DefaultStarterCharID, "nums": []int64{1}})
	lvRsp := readUntil(1040)
	if lvRsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from CharacterLevelUpRsp, got %v", lvRsp)
	}
	if lv, _ := lvRsp["level"].(float64); lv < 2 {
		t.Fatalf("expected level >= 2 after level up, got %v", lvRsp)
	}

	sendReq(1657, 5, map[string]any{
		"charId": game.DefaultStarterCharID,
		"preset": map[string]any{"presetIndex": 1, "clothes": game.DefaultStarterClothesID, "hair": game.DefaultStarterHairID},
	})
	presetRsp := readUntil(1658)
	if presetRsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from OutfitPresetUpdateRsp, got %v", presetRsp)
	}

	// 2. 商店信息与购买（使用首个已加载商店的首个格子）
	//
	// 2. Shop info & buy (using first loaded shop with grids)
	if len(tables.ShopOrder) > 0 {
		shopID := tables.ShopOrder[0]
		sendReq(1675, 6, map[string]any{"shopId": shopID})
		shopRsp := readUntil(1676)
		if shopRsp["status"] != "StatusCode_OK" {
			t.Fatalf("expected StatusCode_OK from ShopInfoRsp, got %v", shopRsp)
		}
		if grids, ok := shopRsp["grids"].([]any); ok && len(grids) > 0 {
			firstGrid := grids[0].(map[string]any)
			gridID := uint32(firstGrid["gridId"].(float64))
			poolID := uint32(firstGrid["poolId"].(float64))
			poolIndex := uint32(firstGrid["poolIndex"].(float64))
			entry, ok := tables.FindShopPoolItem(poolID, poolIndex)
			if !ok {
				t.Fatalf("shop=%d grid=%d has no configured pool entry", shopID, gridID)
			}
			currencyID := entry.CurrencyID
			if currencyID == 0 {
				infoRows, err := tables.LoadSheet("Shop", "Info")
				if err != nil {
					t.Fatalf("load Shop.Info: %v", err)
				}
				info := infoRows[int32(shopID)]
				field := info.Descriptor().Fields().ByName("ItemIDs")
				if field == nil || !field.IsList() || info.Get(field).List().Len() == 0 {
					t.Fatalf("shop=%d has no default currency", shopID)
				}
				currencyID = uint32(info.Get(field).List().Get(0).Int())
			}
			cost := int64(entry.Price)
			if cost == 0 {
				t.Fatalf("shop=%d grid=%d example pool has no price", shopID, gridID)
			}
			if _, _, err := engine.GrantItem(acc.UID, currencyID, cost); err != nil {
				t.Fatalf("seed shop currency %d: %v", currencyID, err)
			}
			sendReq(1677, 7, map[string]any{
				"shopId":   shopID,
				"gridId":   gridID,
				"buyTimes": 1,
			})
			buyRsp := readUntil(1678)
			if buyRsp["status"] != "StatusCode_OK" {
				t.Fatalf("expected StatusCode_OK from ShopBuyRsp, got %v", buyRsp)
			}
		}
	}

	// 3. 抽卡列表、十连抽与历史查询
	//
	// 3. Gacha list, 10-pull, and history query
	sendReq(1443, 8, map[string]any{})
	gachaListRsp := readUntil(1444)
	if gachaListRsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from GachaListRsp, got %v", gachaListRsp)
	}
	if len(tables.GachaOrder) > 0 {
		gachaID := tables.GachaOrder[0]
		if pool, ok := tables.Gachas[gachaID]; ok && pool.ConsumeItem2ID != 0 {
			cost := int64(pool.ConsumeItem2Num)
			if cost <= 0 {
				cost = 10
			}
			_, _, _ = engine.GrantItem(acc.UID, pool.ConsumeItem2ID, cost)
		}
		sendReq(1445, 9, map[string]any{"gachaId": gachaID, "isSingle": false})
		drawRsp := readUntil(1446)
		items, _ := drawRsp["items"].([]any)
		if len(items) != 10 {
			t.Fatalf("expected 10 drawn items, got %d (%v)", len(items), drawRsp)
		}

		sendReq(1449, 10, map[string]any{"gachaId": gachaID, "page": 1})
		recRsp := readUntil(1450)
		recs, _ := recRsp["records"].([]any)
		if len(recs) != 5 {
			t.Fatalf("expected 5 gacha records on page 1, got %d (%v)", len(recs), recRsp)
		}
	}

	// 4. 装备实例查询与邮件领取
	//
	// 4. Equipment instance queries & Mail claim
	sendReq(1401, 11, map[string]any{})
	if rsp := readUntil(1402); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from GetWeaponRsp, got %v", rsp)
	}
	sendReq(1405, 12, map[string]any{})
	if rsp := readUntil(1406); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from GetPosterRsp, got %v", rsp)
	}
	sendReq(1121, 13, map[string]any{})
	mailRsp := readUntil(1122)
	if mails, _ := mailRsp["mails"].([]any); len(mails) == 0 {
		t.Fatalf("expected starter welcome mail, got %v", mailRsp)
	}
	sendReq(1125, 14, map[string]any{"operate_type": "MailOperateType_READ", "mail_id": 1})
	if rsp := readUntil(1126); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from OperateMailsRsp(READ), got %v", rsp)
	}
	sendReq(1125, 15, map[string]any{"operate_type": "MailOperateType_CLAIM_ALL"})
	if rsp := readUntil(1126); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from OperateMailsRsp(CLAIM_ALL), got %v", rsp)
	}
	sendReq(1621, 16, map[string]any{})
	if rsp := readUntil(1622); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from PlayerVitalityRsp, got %v", rsp)
	}

	// 5. 扩展玩法端到端检查：染色、花园家具、补给箱、副本、生活与宠物
	//
	// 5. Extended gameplay end-to-end checks: dye, garden furniture, supply box, dungeon, life and pet
	sendReq(1647, 17, map[string]any{"outfitId": 4011013, "pos": 1})
	if rsp := readUntil(1648); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from OutfitDyeRsp, got %v", rsp)
	}
	sendReq(1681, 18, map[string]any{"furnitureItemId": 50001, "layerNum": 1})
	if rsp := readUntil(1682); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from PlaceFurnitureRsp, got %v", rsp)
	}
	sendReq(1893, 19, map[string]any{})
	if rsp := readUntil(1894); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from SupplyBoxRewardRsp, got %v", rsp)
	}
	sendReq(1335, 20, map[string]any{"dungeon_id": 1001})
	if rsp := readUntil(1336); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from DungeonEnterRsp, got %v", rsp)
	}
	sendReq(1339, 21, map[string]any{})
	if rsp := readUntil(1340); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from DungeonFinishRsp, got %v", rsp)
	}
	monsterID := uint32(9001)
	if rows, err := tables.LoadSheet("Pet", "Pet"); err == nil {
		// 按最小 MonsterID 选取可捕捉配置，避免 map 遍历顺序挑到无道具编号的行
		// 可捕捉配置要求 MonsterID 与 ID 都为非零，与 loadPetConfigure 的判定一致
		//
		// Pick the smallest capturable MonsterID so map order cannot select a row without an item ID
		// A capturable row needs both MonsterID and ID set, matching the loadPetConfigure check
		bestID := uint32(0)
		for _, row := range rows {
			if row == nil {
				continue
			}
			if f := row.Descriptor().Fields().ByName("MonsterID"); f != nil {
				candidate := uint32(row.Get(f).Int())
				idField := row.Descriptor().Fields().ByName("ID")
				if candidate == 0 || idField == nil || row.Get(idField).Int() == 0 {
					continue
				}
				if bestID == 0 || candidate < bestID {
					bestID = candidate
				}
			}
		}
		if bestID != 0 {
			monsterID = bestID
		}
	}
	sendReq(4531, 22, map[string]any{"monster_id": monsterID})
	if rsp := readUntil(4532); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from PetCaptureRsp, got %v", rsp)
	}
	sendReq(4539, 23, map[string]any{})
	petRsp := readUntil(4540)
	if pets, _ := petRsp["pets"].([]any); len(pets) != 1 {
		t.Fatalf("expected 1 captured pet, got %v", petRsp)
	}
}

// e2eHarness 聚合一组走真实 netx 会话与 Engine.OnPacket 分派的端到端测试环境
// 每个实例持有独立的临时 SQLite 库与令牌服务，测试数据仅采用 example 通用占位值
//
// e2eHarness aggregates an end-to-end environment whose clients run through real netx sessions and Engine.OnPacket
// Each instance owns a temporary SQLite store and token service and uses generic example fixtures only
type e2eHarness struct {
	t      *testing.T
	reg    *protocol.Registry
	engine *game.Engine
	tokens *dispatch.TokenStore
	uid    uint64
}

// e2eFrame 保存一帧已解码响应的消息编号与 JSON 字段
//
// e2eFrame stores the message ID and JSON fields of one decoded response frame
type e2eFrame struct {
	msgID uint32
	body  map[string]any
}

// e2eClient 表示一个通过 net.Pipe 接入引擎的客户端及其协议读写辅助
//
// e2eClient wraps one net.Pipe client together with protocol read and write helpers
type e2eClient struct {
	t      *testing.T
	conn   net.Conn
	br     *bufio.Reader
	sess   *netx.Session
	reg    *protocol.Registry
	frames []e2eFrame
}

// e2eNewHarness 按给定配置创建带协议注册表、临时存储与令牌服务的测试环境
//
// e2eNewHarness creates a test environment with a protocol registry, temporary store, and token service under the given config
func e2eNewHarness(t *testing.T, cfg *config.Config) *e2eHarness {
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
	engine := game.NewTestEngine(t, cfg, reg, tokens, st)
	return &e2eHarness{t: t, reg: reg, engine: engine, tokens: tokens}
}

// e2eNewClient 建立一条由 Engine.OnPacket 真实分派的会话并注册清理钩子
//
// e2eNewClient creates one session dispatched by the real Engine.OnPacket and registers cleanup hooks
func (h *e2eHarness) e2eNewClient() *e2eClient {
	h.t.Helper()
	h.uid++
	srv, cli := net.Pipe()
	sess := netx.NewSession(h.uid, srv, h.reg, 1024, 5*time.Second)
	go sess.Run(h.engine)
	c := &e2eClient{t: h.t, conn: cli, br: bufio.NewReader(cli), sess: sess, reg: h.reg}
	h.t.Cleanup(func() {
		_ = cli.Close()
		sess.Close()
	})
	return c
}

// e2eSend 按给定消息编号与包序号编码 JSON 字段并写入一帧上行请求
//
// e2eSend encodes JSON fields into one inbound frame with the given message ID and packet ID
func (c *e2eClient) e2eSend(msgID, pktID uint32, body map[string]any) {
	c.t.Helper()
	jb, err := json.Marshal(body)
	if err != nil {
		c.t.Fatalf("marshal request %d: %v", msgID, err)
	}
	pb, err := c.reg.EncodeJSON(msgID, jb)
	if err != nil {
		c.t.Fatalf("encode request %d: %v", msgID, err)
	}
	c.e2eSendRaw(msgID, pktID, pb)
}

// e2eSendRaw 直接写入一帧原始载荷，用于注册表里不存在的高编号消息
//
// e2eSendRaw writes one frame with a raw payload for message IDs absent from the registry
func (c *e2eClient) e2eSendRaw(msgID, pktID uint32, body []byte) {
	c.t.Helper()
	hb, err := c.reg.EncodePacketHead(protocol.PacketHead{
		MsgID: msgID, BodyLen: uint32(len(body)), PacketID: pktID,
	})
	if err != nil {
		c.t.Fatalf("encode head %d: %v", msgID, err)
	}
	frame := make([]byte, 2+len(hb)+len(body))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(hb)))
	copy(frame[2:], hb)
	copy(frame[2+len(hb):], body)
	if _, err := c.conn.Write(frame); err != nil {
		c.t.Fatalf("write frame %d: %v", msgID, err)
	}
}

// e2eReadFrame 读取并解码下一帧响应，按帧头标记处理 snappy 压缩
//
// e2eReadFrame reads and decodes the next response frame, honoring the snappy flag in the head
func (c *e2eClient) e2eReadFrame() e2eFrame {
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
	f := e2eFrame{msgID: head.MsgID, body: body}
	c.frames = append(c.frames, f)
	return f
}

// e2eReadUntil 顺序读取响应帧直到指定消息编号出现，最多跳过十六帧
//
// e2eReadUntil reads response frames until the wanted message ID appears, skipping at most sixteen frames
func (c *e2eClient) e2eReadUntil(msgID uint32) e2eFrame {
	c.t.Helper()
	for i := 0; i < 16; i++ {
		f := c.e2eReadFrame()
		if f.msgID == msgID {
			return f
		}
	}
	c.t.Fatalf("msg %d not received; got %+v", msgID, c.frames)
	return e2eFrame{}
}

// e2eLogin 执行 1001 与 1003 握手，握手后的会话在没有其他流量时保持静默
//
// e2eLogin performs the 1001 and 1003 handshake, after which the session stays quiet without other traffic
func (c *e2eClient) e2eLogin(token string) {
	c.t.Helper()
	c.e2eSend(1001, 1, map[string]any{
		"login_token": token, "sdkUid": "example",
		"device_uuid": "example-device-001", "account_type": 16666,
	})
	if f := c.e2eReadUntil(1002); f.body["status"] != "StatusCode_OK" {
		c.t.Fatalf("unexpected 1002: %+v", f.body)
	}
	c.e2eSend(1003, 2, map[string]any{
		"client_version": "2026-10-24-12-00-58", "device_uuid": "example-device-001",
	})
	if f := c.e2eReadUntil(1004); f.body["status"] != "StatusCode_OK" {
		c.t.Fatalf("unexpected 1004: %+v", f.body)
	}
}

// e2eExpectSilence 在短时间内读取并断言没有任何响应帧到达
//
// e2eExpectSilence reads briefly and asserts that no response frame arrives
func (c *e2eClient) e2eExpectSilence() {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var lb [2]byte
	if _, err := io.ReadFull(c.br, lb[:]); err == nil {
		c.t.Fatal("unexpected response frame during silence check")
	}
}

// e2eDrainSilence 在短时间内排空响应帧并断言没有指定编号的帧到达
//
// e2eDrainSilence drains response frames briefly and asserts that no frame with the given ID arrives
func (c *e2eClient) e2eDrainSilence(forbidden ...uint32) {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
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
		for _, id := range forbidden {
			if head.MsgID == id {
				c.t.Fatalf("unexpected msg %d during silence check", id)
			}
		}
	}
}

// e2eWebP 构造满足 RIFF 与 WEBP 魔数校验的最小 WebP 容器载荷
//
// e2eWebP builds a minimal WebP container payload satisfying the RIFF and WEBP magic checks
func e2eWebP() []byte {
	b := append([]byte("RIFF"), []byte{0x10, 0x00, 0x00, 0x00}...)
	b = append(b, []byte("WEBP")...)
	return append(b, []byte("example-webp-payload")...)
}

// TestE2EGomokuSingleRewardViaOnPacket 通过真实 OnPacket 路径验证五子棋 4600 的非法棋盘与合法五连回包
// 长度不足的棋盘返回 BAD_REQ，四连伪造返回 FAIL，合法五连返回 OK 并携带奖励
//
// TestE2EGomokuSingleRewardViaOnPacket verifies Gomoku 4600 forged and winning board replies via the real OnPacket path
// A short board returns BAD_REQ, a four-in-a-row forgery returns FAIL, and a valid five-in-a-row returns OK with rewards
func TestE2EGomokuSingleRewardViaOnPacket(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	cli := h.e2eNewClient()
	acc, _ := h.tokens.IssueOrGet("example")
	cli.e2eLogin(acc.Token)

	const size = 13
	if int(game.GomokuCellCount) != size*size {
		t.Fatalf("unexpected board cell count %d", game.GomokuCellCount)
	}
	// 合法棋盘按交替落子构造：self 五子成线且对手四子在另一行，满足先手子数约束
	//
	// A legal board follows alternating turns: self forms a five-in-a-row and the opponent has four stones elsewhere
	fiveBoard := make([]int32, game.GomokuCellCount)
	for _, row := range []int{3, 4, 5, 6, 7} {
		fiveBoard[row*size+2] = 1
	}
	for _, col := range []int{0, 1, 2, 3} {
		fiveBoard[10*size+col] = 2
	}
	fourBoard := make([]int32, game.GomokuCellCount)
	for _, row := range []int{3, 4, 5, 6} {
		fourBoard[row*size+2] = 1
	}
	for _, col := range []int{0, 1, 2, 3} {
		fourBoard[10*size+col] = 2
	}

	cases := []struct {
		name   string
		fields map[string]any
		status string
		win    bool
	}{
		{"short board", map[string]any{"board": []int32{1, 1, 1}, "self": 1, "lastRow": 6, "lastCol": 2}, "StatusCode_BAD_REQ", false},
		{"four in a row", map[string]any{"board": fourBoard, "self": 1, "lastRow": 6, "lastCol": 2}, "StatusCode_FAIL", false},
		{"valid five", map[string]any{"board": fiveBoard, "self": 1, "lastRow": 6, "lastCol": 2, "is_use_game_coin": false}, "StatusCode_OK", true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cli.e2eSend(4600, uint32(100+i), tc.fields)
			rsp := cli.e2eReadUntil(4601)
			if rsp.body["status"] != tc.status {
				t.Fatalf("4601 status = %v, want %s, rsp=%v", rsp.body["status"], tc.status, rsp.body)
			}
			if !tc.win {
				return
			}
			if won, _ := rsp.body["isSelfWin"].(bool); !won {
				t.Fatalf("isSelfWin should be true: %v", rsp.body)
			}
			if items, ok := rsp.body["items"].([]any); !ok || len(items) == 0 {
				t.Fatalf("items should carry a reward: %v", rsp.body)
			}
		})
	}
}

// TestE2EPhotoUploadViaOnPacket 通过真实 OnPacket 路径验证摄影分享 2551 的 WebP 魔数校验与落盘结果
// 合法 WebP 载荷返回 OK，JPEG 魔数返回 BAD_REQ，图片目录指向临时目录避免写入仓库数据
//
// TestE2EPhotoUploadViaOnPacket verifies photo share 2551 WebP magic validation via the real OnPacket path
// A valid WebP payload returns OK, a JPEG magic prefix returns BAD_REQ, and the photo directory points at a temporary directory
func TestE2EPhotoUploadViaOnPacket(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.PhotoDir = t.TempDir()
	h := e2eNewHarness(t, cfg)
	cli := h.e2eNewClient()
	acc, _ := h.tokens.IssueOrGet("example")
	cli.e2eLogin(acc.Token)

	cli.e2eSend(2551, 200, map[string]any{"file": e2eWebP(), "title": "example"})
	if rsp := cli.e2eReadUntil(2552); rsp.body["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from 2552, got %v", rsp.body)
	}

	bad := append([]byte("JPEG"), []byte{0x10, 0x00, 0x00, 0x00}...)
	bad = append(bad, []byte("WEBP")...)
	cli.e2eSend(2551, 201, map[string]any{"file": bad, "title": "example"})
	if rsp := cli.e2eReadUntil(2552); rsp.body["status"] != "StatusCode_BAD_REQ" {
		t.Fatalf("expected StatusCode_BAD_REQ from 2552, got %v", rsp.body)
	}
}

// TestE2EMPTeamCreateViaOnPacket 通过真实 OnPacket 路径验证多人联机 2406 使用非纯数字队名建队成功
// 建队响应 2407 返回 OK 且携带队伍详情，随后的 2458 成员通知由 readUntil 自动跳过
//
// TestE2EMPTeamCreateViaOnPacket verifies MP 2406 team creation with a non-digit name via the real OnPacket path
// The 2407 reply returns OK with team details and the following 2458 member notice is skipped by readUntil
func TestE2EMPTeamCreateViaOnPacket(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	cli := h.e2eNewClient()
	acc, _ := h.tokens.IssueOrGet("example")
	cli.e2eLogin(acc.Token)

	cli.e2eSend(2406, 300, map[string]any{
		"team_name": "example_team", "mode_id": 0, "sub_mode_id": 0, "character_id": 101001,
	})
	rsp := cli.e2eReadUntil(2407)
	if rsp.body["status"] != "StatusCode_OK" {
		t.Fatalf("expected StatusCode_OK from 2407, got %v", rsp.body)
	}
	if detail, ok := rsp.body["team_detail"].(map[string]any); !ok || len(detail) == 0 {
		t.Fatalf("team_detail missing from 2407: %v", rsp.body)
	}
}

// TestE2EGMCodeViaOnPacket 通过真实 OnPacket 路径验证 GM 开关对 1013 add_item 指令的影响
// 开启 GM 时 1014 返回 OK 且结果非空，关闭 GM 时使用独立引擎的会话收到 FAIL
//
// TestE2EGMCodeViaOnPacket verifies the GM switch effect on the 1013 add_item command via the real OnPacket path
// With GM open 1014 returns OK with a non-empty result, and with GM closed a separate engine session receives FAIL
func TestE2EGMCodeViaOnPacket(t *testing.T) {
	t.Parallel()
	t.Run("open", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Server.OpenGM = true
		h := e2eNewHarness(t, cfg)
		cli := h.e2eNewClient()
		acc, _ := h.tokens.IssueOrGet("example")
		cli.e2eLogin(acc.Token)

		cli.e2eSend(1013, 400, map[string]any{"param": "add_item 101 1"})
		rsp := cli.e2eReadUntil(1014)
		if rsp.body["status"] != "StatusCode_OK" {
			t.Fatalf("expected StatusCode_OK from 1014, got %v", rsp.body)
		}
		if result, _ := rsp.body["result"].(string); result == "" {
			t.Fatalf("GM result should not be empty: %v", rsp.body)
		}
	})
	t.Run("closed", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Server.OpenGM = false
		h := e2eNewHarness(t, cfg)
		cli := h.e2eNewClient()
		acc, _ := h.tokens.IssueOrGet("example")
		cli.e2eLogin(acc.Token)

		cli.e2eSend(1013, 400, map[string]any{"param": "add_item 101 1"})
		rsp := cli.e2eReadUntil(1014)
		if rsp.body["status"] != "StatusCode_FAIL" {
			t.Fatalf("expected StatusCode_FAIL from 1014, got %v", rsp.body)
		}
	})
}

// TestE2EOnPacketFallbackViaOnPacket 验证未路由请求只在相邻 Rsp 回最小 OK，且不向 Notice 或未分配编号回包
// 每个子测试使用独立的全新会话，在登录握手后立即检查帧序列与静默窗口
//
// TestE2EOnPacketFallbackViaOnPacket verifies unrouted requests only receive a minimal OK on the adjacent Rsp and never on notices or unassigned IDs
// Every subtest uses a separate fresh session and checks the frame sequence and silence window right after the login handshake
func TestE2EOnPacketFallbackViaOnPacket(t *testing.T) {
	t.Parallel()
	t.Run("unrouted req", func(t *testing.T) {
		t.Parallel()
		h := e2eNewHarness(t, testConfig(t))
		cli := h.e2eNewClient()
		acc, _ := h.tokens.IssueOrGet("example")
		cli.e2eLogin(acc.Token)

		cli.e2eSend(1995, 500, map[string]any{})
		rsp := cli.e2eReadFrame()
		if rsp.msgID != 1996 {
			t.Fatalf("expected fallback rsp 1996, got msg %d", rsp.msgID)
		}
		if rsp.body["status"] != "StatusCode_OK" {
			t.Fatalf("expected StatusCode_OK from 1996, got %v", rsp.body)
		}
		cli.e2eExpectSilence()
	})
	t.Run("routed req without notice", func(t *testing.T) {
		t.Parallel()
		h := e2eNewHarness(t, testConfig(t))
		cli := h.e2eNewClient()
		acc, _ := h.tokens.IssueOrGet("example")
		cli.e2eLogin(acc.Token)

		cli.e2eSend(1403, 501, map[string]any{})
		rsp := cli.e2eReadFrame()
		if rsp.msgID != 1404 {
			t.Fatalf("expected rsp 1404, got msg %d", rsp.msgID)
		}
		if rsp.body["status"] != "StatusCode_OK" {
			t.Fatalf("expected StatusCode_OK from 1404, got %v", rsp.body)
		}
		cli.e2eDrainSilence(1016)
	})
	t.Run("notice and unassigned id", func(t *testing.T) {
		t.Parallel()
		h := e2eNewHarness(t, testConfig(t))
		cli := h.e2eNewClient()
		acc, _ := h.tokens.IssueOrGet("example")
		cli.e2eLogin(acc.Token)

		cli.e2eSend(1016, 502, map[string]any{})
		cli.e2eExpectSilence()
		cli.e2eSendRaw(39999, 503, nil)
		cli.e2eExpectSilence()
	})
}
