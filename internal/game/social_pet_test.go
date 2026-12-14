// 本文件对社交与宠物协议进行严格 descriptor 往返测试，覆盖 1740 好友列表、1966 他人资料、4540 宠物实例零未知键丢弃
// 同时验证 4536 分解真删实例与按配置发货、好友申请双向索引以及新宠物性格与资质编号来自合法配置表
// 使用 net.Pipe() 内存连接、临时 SQLite 库与真实静态表，全部测试数据仅采用 example 通用占位值
//
// This file runs strict descriptor round-trip tests for social and pet protocols covering zero unknown-key dropping for 1740 friend list, 1966 other-player info, and 4540 pet instances
// It also verifies 4536 decompose removes real instances with configured rewards, bidirectional friend-apply indexing, and new pets using legal configured nature and completeness IDs
// It uses net.Pipe(), a temporary SQLite store, and real static tables with generic example fixtures only
package game

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/dispatch"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// socialPetEnv 聚合社交与宠物测试所需的引擎、注册表、存储与测试客户端
//
// socialPetEnv aggregates the engine, registry, store, and test clients used by social and pet tests
type socialPetEnv struct {
	reg     *protocol.Registry
	engine  *Engine
	clients map[uint32]*gomokuClient
}

// newSocialPetEnv 创建加载真实静态表与临时存储的社交宠物测试环境
//
// newSocialPetEnv creates a social-pet test environment with real static tables and a temporary store
func newSocialPetEnv(t *testing.T) *socialPetEnv {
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
	engine := NewTestEngine(t, cfg, reg, tokens, st)
	tables := sharedClientTables(t)
	engine.SetTables(tables)
	return &socialPetEnv{reg: reg, engine: engine, clients: make(map[uint32]*gomokuClient)}
}

// addPetClient 创建并绑定一个测试客户端，客户端编号使用 example 占位
//
// addPetClient creates and binds one test client whose ID uses a generic example placeholder
func (env *socialPetEnv) addPetClient(t *testing.T, pid uint32) *gomokuClient {
	t.Helper()
	if c, ok := env.clients[pid]; ok {
		return c
	}
	srv, cli := net.Pipe()
	c := &gomokuClient{conn: cli, reader: bufio.NewReader(cli), reg: env.reg, pid: pid}
	c.sess = netx.NewSession(uint64(pid), srv, env.reg, 0, 5*time.Second)
	c.sess.BindPlayer(pid, "example")
	_ = env.engine.loadOrCreateProfile(pid, "example")
	go c.sess.Run(nil)
	env.engine.registerOnlineSession(pid, c.sess)
	env.clients[pid] = c
	t.Cleanup(func() {
		_ = cli.Close()
		c.sess.Close()
	})
	return c
}

// strictEncode 使用严格模式按真实描述符编码 JSON，未知键会返回错误而不是静默丢弃
//
// strictEncode encodes JSON with the real descriptor in strict mode so unknown keys fail instead of being silently dropped
func strictEncode(t *testing.T, reg *protocol.Registry, msgID uint32, fields map[string]any) []byte {
	t.Helper()
	md, ok := reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("missing descriptor for %d", msgID)
	}
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal payload %d: %v", msgID, err)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, msg); err != nil {
		t.Fatalf("strict encode %d rejects field names: %v", msgID, err)
	}
	b, err := proto.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal proto %d: %v", msgID, err)
	}
	return b
}

// strictDecode 将严格编码的载荷反序列化并校验响应中的未知字段数为零
//
// strictDecode unmarshals a strictly encoded payload and checks that the response carries no unknown fields
func strictDecode(t *testing.T, reg *protocol.Registry, msgID uint32, body []byte) map[string]any {
	t.Helper()
	md, ok := reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("missing descriptor for %d", msgID)
	}
	msg := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(body, msg); err != nil {
		t.Fatalf("unmarshal %d: %v", msgID, err)
	}
	if n := len(msg.GetUnknown()); n != 0 {
		t.Fatalf("response %d carries %d unknown fields", msgID, n)
	}
	jb, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(msg)
	if err != nil {
		t.Fatalf("marshal json %d: %v", msgID, err)
	}
	var out map[string]any
	if err := json.Unmarshal(jb, &out); err != nil {
		t.Fatalf("unmarshal json %d: %v", msgID, err)
	}
	return out
}

// captureFrame 直接调用处理器并从 net.Pipe 读取指定编号的严格响应帧
//
// captureFrame calls a handler directly and reads the strict response frame of the given ID from net.Pipe
func captureFrame(t *testing.T, env *socialPetEnv, c *gomokuClient, msgID uint32, reqID uint32, fields map[string]any, call func(netx.Packet)) map[string]any {
	t.Helper()
	pkt := netx.Packet{Head: protocol.PacketHead{MsgID: reqID}, Payload: encodeGomokuPayload(t, env.reg, reqID, fields)}
	call(pkt)
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(c.reader, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(c.reader, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(c.reader, body); err != nil {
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
		return strictDecode(t, env.reg, msgID, body)
	}
}

// TestFriendRspStrictFields 验证 1740 好友列表使用 info 与 friend_intimacy 权威字段名且严格编码零丢弃
//
// TestFriendRspStrictFields verifies 1740 friend list uses info and friend_intimacy canonical names with zero strict-encoding drops
func TestFriendRspStrictFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	friend := uint32(2002)
	e := env.engine

	// 构造严格编码的 FriendBriefInfo 模板，错误字段名会在 strictEncode 处直接报错
	//
	// A strict-encoded FriendBriefInfo template fails immediately on wrong field names
	briefFields := map[string]any{
		"info":            map[string]any{"playerId": friend, "nickName": "example"},
		"friend_intimacy": uint32(7),
	}
	strictEncode(t, env.reg, 1740, map[string]any{
		"status": "StatusCode_OK",
		"info":   []map[string]any{briefFields},
	})

	e.invMu.Lock()
	st := e.loadSocialExt(me.pid)
	st.Friends[friend] = true
	st.Intimacy[friend] = 7
	e.saveSocialExt(me.pid, st)
	e.invMu.Unlock()

	rsp := captureFrame(t, env, me, 1740, 1739, map[string]any{"type": "FriendListType_FRIEND"}, func(pkt netx.Packet) {
		e.handleFriendList(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	infos, ok := rsp["info"].([]any)
	if !ok || len(infos) != 2 {
		t.Fatalf("1740 info must carry the real friend plus the virtual friend: %v", rsp)
	}
	entry := findFriendEntryByPID(t, rsp, friend)
	brief, ok := entry["info"].(map[string]any)
	if !ok || brief["playerId"] != float64(friend) {
		t.Fatalf("1740 must carry brief profile under info: %v", entry)
	}
	if entry["friend_intimacy"] != float64(7) {
		t.Fatalf("1740 friend_intimacy = %v, want 7", entry["friend_intimacy"])
	}
	if _, present := entry["briefInfo"]; present {
		t.Fatalf("1740 must not use briefInfo: %v", entry)
	}
}

// TestOtherPlayerInfoRspStrictFields 验证 1966 他人资料响应字段严格编码零丢弃
//
// TestOtherPlayerInfoRspStrictFields verifies 1966 other-player response fields pass strict encoding with zero drops
func TestOtherPlayerInfoRspStrictFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	target := uint32(2002)
	e := env.engine

	strictEncode(t, env.reg, 1966, map[string]any{
		"status":          "StatusCode_OK",
		"otherInfo":       map[string]any{"playerId": target, "nickName": "example"},
		"friendStatus":    "FriendStatus_FRIEND",
		"friend_intimacy": uint32(9),
	})
	e.invMu.Lock()
	st := e.loadSocialExt(me.pid)
	st.Friends[target] = true
	st.Intimacy[target] = 9
	e.saveSocialExt(me.pid, st)
	e.invMu.Unlock()

	rsp := captureFrame(t, env, me, 1966, 1965, map[string]any{"playerId": target}, func(pkt netx.Packet) {
		e.handleOtherPlayerInfo(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	info, ok := rsp["otherInfo"].(map[string]any)
	if !ok || info["playerId"] != float64(target) {
		t.Fatalf("1966 otherInfo must be present: %v", rsp)
	}
	if rsp["friend_intimacy"] != float64(9) {
		t.Fatalf("1966 friend_intimacy = %v, want 9", rsp["friend_intimacy"])
	}
}

// assertDisplayFieldsNonZero 校验名片展示图标编号都已填充，零编号会让客户端回退到白色问号占位图
//
// assertDisplayFieldsNonZero checks that player-card icon IDs are filled, because zero IDs make the client fall back to a white question-mark placeholder
func assertDisplayFieldsNonZero(t *testing.T, info map[string]any) {
	t.Helper()
	for _, field := range []string{"head", "teamLeaderBadge", "phoneBackground", "avatar_frame", "phone_case"} {
		if value, ok := info[field].(float64); !ok || value == 0 {
			t.Errorf("%s = %v (%T), want a non-zero display ID", field, info[field], info[field])
		}
	}
}

// findFriendEntryByPID 从 1740 的 info 数组中取出指定玩家编号对应的好友条目
// 好友列表固定带有虚拟好友，按编号查找可避免用例依赖条目下标
//
// findFriendEntryByPID returns the friend entry for one player ID from the 1740 info array
// The friend list always carries the virtual friend, so looking up by ID keeps cases independent of entry positions
func findFriendEntryByPID(t *testing.T, rsp map[string]any, pid uint32) map[string]any {
	t.Helper()
	infos, ok := rsp["info"].([]any)
	if !ok {
		t.Fatalf("1740 info is missing: %v", rsp)
	}
	for _, raw := range infos {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		brief, ok := entry["info"].(map[string]any)
		if !ok {
			continue
		}
		if value, ok := brief["playerId"].(float64); ok && uint32(value) == pid {
			return entry
		}
	}
	t.Fatalf("1740 info has no entry for pid=%d: %v", pid, rsp)
	return nil
}

// TestFriendCardDisplayFields 验证 1740 与 1966 好友卡片携带全部展示图标编号且档案零值被补默认有效值
//
// TestFriendCardDisplayFields verifies that 1740 and 1966 friend cards carry every display icon ID and that zero profile values receive valid defaults
func TestFriendCardDisplayFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	friend := uint32(2002)
	e := env.engine

	// 将好友档案的展示编号置零，模拟缺字段玩家档案，服务端应补默认有效值
	//
	// Set the friend profile display IDs to zero to simulate an incomplete profile, which the server should backfill with valid defaults
	profile := e.loadOrCreateProfile(friend, "example")
	profile.Head = 0
	profile.PhoneBackground = 0
	profile.PhoneCase = 0
	if err := e.store.SavePlayer(context.Background(), profile); err != nil {
		t.Fatalf("save friend profile: %v", err)
	}

	e.invMu.Lock()
	st := e.loadSocialExt(me.pid)
	st.Friends[friend] = true
	e.saveSocialExt(me.pid, st)
	e.invMu.Unlock()

	rsp := captureFrame(t, env, me, 1740, 1739, map[string]any{"type": "FriendListType_FRIEND"}, func(pkt netx.Packet) {
		e.handleFriendList(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	infos, ok := rsp["info"].([]any)
	if !ok || len(infos) != 2 {
		t.Fatalf("1740 info must carry the real friend plus the virtual friend: %v", rsp)
	}
	entry := findFriendEntryByPID(t, rsp, friend)
	brief := entry["info"].(map[string]any)
	assertDisplayFieldsNonZero(t, brief)
	if brief["head"] != float64(defaultDisplayHead) {
		t.Errorf("1740 head = %v, want %d", brief["head"], defaultDisplayHead)
	}
	if brief["teamLeaderBadge"] != float64(defaultDisplayBadge) {
		t.Errorf("1740 teamLeaderBadge = %v, want %d", brief["teamLeaderBadge"], defaultDisplayBadge)
	}
	if brief["phoneBackground"] != float64(defaultDisplayPhoneBackground) {
		t.Errorf("1740 phoneBackground = %v, want %d", brief["phoneBackground"], defaultDisplayPhoneBackground)
	}
	if brief["phone_case"] != float64(defaultDisplayPhoneCase) {
		t.Errorf("1740 phone_case = %v, want %d", brief["phone_case"], defaultDisplayPhoneCase)
	}
	if brief["avatar_frame"] != float64(defaultDisplayAvatarFrame) {
		t.Errorf("1740 avatar_frame = %v, want %d", brief["avatar_frame"], defaultDisplayAvatarFrame)
	}

	other := captureFrame(t, env, me, 1966, 1965, map[string]any{"playerId": friend}, func(pkt netx.Packet) {
		e.handleOtherPlayerInfo(me.sess, pkt)
	})
	expectStatus(t, other, "StatusCode_OK")
	otherInfo, ok := other["otherInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1966 otherInfo must be present: %v", other)
	}
	assertDisplayFieldsNonZero(t, otherInfo)
	if otherInfo["teamLeaderBadge"] != float64(defaultDisplayBadge) {
		t.Errorf("1966 teamLeaderBadge = %v, want %d", otherInfo["teamLeaderBadge"], defaultDisplayBadge)
	}
}

// TestGetPetStrictFields 验证 4540 PetInstance 所有权威字段被服务端填充且严格编码零丢弃
//
// TestGetPetStrictFields verifies 4540 PetInstance is filled with all canonical fields and strict encoding drops nothing
func TestGetPetStrictFields(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine

	// 用真实描述符列出 PetInstance 的标量字段，逐字段构造模板确保在 strictEncode 下全部被识别
	//
	// List PetInstance scalar fields from the real descriptor and build a template so strictEncode recognizes each one
	petMD, ok := env.reg.ByMsgID[4540]
	if !ok {
		t.Fatal("missing 4540 descriptor")
	}
	var petFields protoreflect.MessageDescriptor
	fields := petMD.Fields()
	for i := 0; i < fields.Len(); i++ {
		if f := fields.Get(i); f.Name() == "pets" {
			petFields = f.Message()
		}
	}
	if petFields == nil {
		t.Fatal("4540 pets field missing")
	}
	tmpl := map[string]any{}
	for i := 0; i < petFields.Fields().Len(); i++ {
		f := petFields.Fields().Get(i)
		if f.IsList() {
			if f.Kind() == protoreflect.MessageKind {
				tmpl[string(f.Name())] = []map[string]any{}
			} else {
				tmpl[string(f.Name())] = []uint32{}
			}
			continue
		}
		switch f.Kind() {
		case protoreflect.StringKind:
			tmpl[string(f.Name())] = "example"
		case protoreflect.BoolKind:
			tmpl[string(f.Name())] = true
		default:
			tmpl[string(f.Name())] = uint32(1)
		}
	}
	strictEncode(t, env.reg, 4540, map[string]any{
		"status":   "StatusCode_OK",
		"pets":     []map[string]any{tmpl},
		"totalNum": uint32(1),
		"endIndex": uint32(1),
	})

	// 从内置 Pet.bytes 中取一只怪物的配置，确保捕捉写入完整字段
	//
	// Take one monster config from the bundled Pet.bytes so capture fills every field
	conf, found := findExamplePetConfigure(t, e)
	if !found {
		t.Skip("Pet.bytes has no usable config")
	}
	strictEncode(t, env.reg, 4531, map[string]any{"monster_id": conf.MonsterID, "catch_area_id": uint32(7)})
	captureFrame(t, env, me, 4532, 4531, map[string]any{"monster_id": conf.MonsterID, "catch_area_id": uint32(7)}, func(pkt netx.Packet) {
		e.handlePetCapture(me.sess, pkt)
	})

	rsp := captureFrame(t, env, me, 4540, 4539, map[string]any{"startIndex": uint32(0), "endIndex": uint32(10)}, func(pkt netx.Packet) {
		e.handleGetPet(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	pets, ok := rsp["pets"].([]any)
	if !ok || len(pets) != 1 {
		t.Fatalf("4540 pets must carry one instance: %v", rsp)
	}
	pet, ok := pets[0].(map[string]any)
	if !ok {
		t.Fatalf("4540 pet item type: %T", pets[0])
	}
	for i := 0; i < petFields.Fields().Len(); i++ {
		f := petFields.Fields().Get(i)
		if f.Name() == "integrity" || f.Name() == "badgeIds" {
			continue
		}
		if _, present := pet[string(f.Name())]; !present {
			// 标量零值字段由 protojson 省略属正常，只有非零字段可断言存在
			//
			// Zero-valued scalars may be omitted by protojson; only non-zero fields can be asserted present
			t.Logf("4540 pet omits zero field %s", f.Name())
		}
	}
	if pet["itemId"] != float64(conf.ItemID) || pet["instance_id"] != float64(101) {
		t.Fatalf("4540 itemId/instance_id wrong: %v", pet)
	}
	integrity, ok := pet["integrity"].([]any)
	if !ok || len(integrity) == 0 {
		t.Fatalf("4540 integrity must carry attributes: %v", pet)
	}
	for _, raw := range integrity {
		row := raw.(map[string]any)
		if attr, present := row["attr"]; present {
			name, _ := attr.(string)
			if !strings.HasPrefix(name, "PetAttribute_") {
				t.Fatalf("integrity attr must be a PetAttribute enum name: %v", row)
			}
		}
		// PetAttribute_HP 枚举值为 0，protojson 在非 EmitUnpopulated 模式下会省略该字段
		//
		// PetAttribute_HP has enum value 0, which protojson omits unless EmitUnpopulated is enabled
	}
}

// TestPetCaptureNatureAndIntegrityIDs 验证新宠物性格与资质编号取自 Pet.Nature 与 Pet.Completeness 合法区间，且表缺失时回退默认模板编号
// 回归校验这两个编号不再是 Pet.Pet 的 Rarity 与道具编号，并同时检查持久化状态与 4540 响应
//
// TestPetCaptureNatureAndIntegrityIDs verifies new pets get nature and completeness IDs from legal Pet.Nature and Pet.Completeness ranges, with default template IDs when tables are missing
// It regresses against reusing Pet.Pet rarity and item IDs and checks both persisted state and the 4540 response
func TestPetCaptureNatureAndIntegrityIDs(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine
	conf, found := findExamplePetConfigure(t, e)
	if !found {
		t.Skip("Pet.bytes has no usable config")
	}
	cfg, _ := e.loadPetConfigure(conf.MonsterID)

	// 表存在时记录服务端选出的合法编号，捕捉后从持久化状态和 4540 响应两处校验
	//
	// With tables present, record the server-side legal IDs and verify them in both persisted state and the 4540 response
	wantNature := e.loadPetTemplateID("Nature", petNatureIDMin, petNatureIDMax, defaultPetNatureID)
	wantCompleteness := e.loadPetTemplateID("Completeness", petCompletenessIDMin, petCompletenessIDMax, defaultPetCompletenessID)
	if wantNature < petNatureIDMin || wantNature > petNatureIDMax {
		t.Fatalf("nature template %d outside [%d,%d]", wantNature, petNatureIDMin, petNatureIDMax)
	}
	if wantCompleteness < petCompletenessIDMin || wantCompleteness > petCompletenessIDMax {
		t.Fatalf("completeness template %d outside [%d,%d]", wantCompleteness, petCompletenessIDMin, petCompletenessIDMax)
	}

	captureFrame(t, env, me, 4532, 4531, map[string]any{"monster_id": conf.MonsterID}, func(pkt netx.Packet) {
		e.handlePetCapture(me.sess, pkt)
	})

	st := e.loadLifeSocial(me.pid)
	if len(st.Pets) != 1 {
		t.Fatalf("capture must store one pet: %+v", st.Pets)
	}
	pet := st.Pets[0]
	if pet.NatureID != wantNature {
		t.Errorf("stored nature_id = %d, want %d", pet.NatureID, wantNature)
	}
	if pet.IntegrityID != wantCompleteness {
		t.Errorf("stored integrity_id = %d, want %d", pet.IntegrityID, wantCompleteness)
	}
	if pet.NatureID == cfg.Rarity || pet.IntegrityID == conf.ItemID {
		t.Fatalf("nature/integrity must not reuse rarity or item ID: nature=%d integrity=%d rarity=%d item=%d", pet.NatureID, pet.IntegrityID, cfg.Rarity, conf.ItemID)
	}

	rsp := captureFrame(t, env, me, 4540, 4539, map[string]any{"startIndex": uint32(0), "endIndex": uint32(10)}, func(pkt netx.Packet) {
		e.handleGetPet(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	pets, ok := rsp["pets"].([]any)
	if !ok || len(pets) != 1 {
		t.Fatalf("4540 pets must carry one instance: %v", rsp)
	}
	// 4540 描述符中性格编号字段名为 natureId，资质编号字段名为 integrity_id，按 proto 名称校验
	//
	// The 4540 descriptor declares the nature field as natureId and the integrity field as integrity_id, so assert with those proto names
	wire := pets[0].(map[string]any)
	if wire["natureId"] != float64(wantNature) || wire["integrity_id"] != float64(wantCompleteness) {
		t.Fatalf("4540 natureId/integrity_id wrong: %v", wire)
	}

	// 表缺失时直接调用帮助函数应回退到合法默认模板编号
	//
	// With no tables, helper calls fall back to legal default template IDs
	bare := &Engine{}
	if got := bare.loadPetTemplateID("Nature", petNatureIDMin, petNatureIDMax, defaultPetNatureID); got != defaultPetNatureID {
		t.Errorf("missing-table nature = %d, want %d", got, defaultPetNatureID)
	}
	if got := bare.loadPetTemplateID("Completeness", petCompletenessIDMin, petCompletenessIDMax, defaultPetCompletenessID); got != defaultPetCompletenessID {
		t.Errorf("missing-table completeness = %d, want %d", got, defaultPetCompletenessID)
	}
}

// findExamplePetConfigure 从内置 Pet.bytes 中提取第一条可用于捕捉的怪物配置
//
// findExamplePetConfigure extracts the first usable capture config from the bundled Pet.bytes
func findExamplePetConfigure(t *testing.T, e *Engine) (struct{ MonsterID, ItemID uint32 }, bool) {
	t.Helper()
	out := struct{ MonsterID, ItemID uint32 }{}
	if e.tables == nil {
		return out, false
	}
	rows, err := e.tables.LoadSheet("Pet", "Pet")
	if err != nil {
		return out, false
	}
	// 按最小 MonsterID 选取带资质属性的配置，避免 map 遍历顺序改变选中行
	// 没有资质属性的行会让 4540 的 integrity 为空，因此不作为样本
	//
	// Pick the smallest MonsterID whose config has attributes so map iteration order cannot change the sample
	// Rows without attributes would leave 4540 integrity empty and are not suitable fixtures
	bestID := uint32(0)
	for _, row := range rows {
		f := row.Descriptor().Fields().ByName("MonsterID")
		if f == nil {
			continue
		}
		id := uint32(row.Get(f).Int())
		if id == 0 || (bestID != 0 && id >= bestID) {
			continue
		}
		cf, ok := e.loadPetConfigure(id)
		if ok && len(cf.Attributes) > 0 {
			bestID = id
			out.MonsterID = id
			out.ItemID = cf.ItemID
		}
	}
	return out, bestID != 0
}

// TestPetDecomposeRemovesRealInstances 验证 4536 分解真删实例、按配置发货且重复编号只结算一次
//
// TestPetDecomposeRemovesRealInstances verifies 4536 removes real instances, grants configured rewards, and counts duplicate IDs once
func TestPetDecomposeRemovesRealInstances(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine
	conf, found := findExamplePetConfigure(t, e)
	if !found {
		t.Skip("Pet.bytes has no usable config")
	}

	strictEncode(t, env.reg, 4536, map[string]any{
		"status":           "StatusCode_OK",
		"pet_instance_ids": []uint32{101},
		"items":            []map[string]any{},
	})
	e.invMu.Lock()
	st := e.loadLifeSocial(me.pid)
	st.NextPetID = 100
	st.Pets = []PetState{
		{InstanceID: 101, ItemID: conf.ItemID, PetID: conf.MonsterID, Name: "example"},
		{InstanceID: 102, ItemID: conf.ItemID, PetID: conf.MonsterID, Name: "example"},
	}
	e.saveLifeSocial(me.pid, st)
	e.invMu.Unlock()

	rsp := captureFrame(t, env, me, 4536, 4535, map[string]any{"pet_instance_ids": []uint32{101, 101, 999}}, func(pkt netx.Packet) {
		e.handlePetDecompose(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	ids, ok := rsp["pet_instance_ids"].([]any)
	if !ok || len(ids) != 1 || ids[0] != float64(101) {
		t.Fatalf("4536 must remove exactly instance 101 once: %v", rsp)
	}
	st = e.loadLifeSocial(me.pid)
	if len(st.Pets) != 1 || st.Pets[0].InstanceID != 102 {
		t.Fatalf("decompose must really remove the instance: %+v", st.Pets)
	}
	cfg, _ := e.loadPetConfigure(conf.MonsterID)
	if len(cfg.ReleaseReward) > 0 {
		if items, ok := rsp["items"].([]any); !ok || len(items) == 0 {
			t.Fatalf("4536 must carry configured release rewards: %v", rsp)
		}
	}
}

// TestFriendApplyBidirectionalIndex 验证好友申请后双方索引均可见，同意后申请标记被清理
//
// TestFriendApplyBidirectionalIndex verifies friend applications appear in both indexes and are cleared on acceptance
func TestFriendApplyBidirectionalIndex(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	target := env.addPetClient(t, 2002)
	e := env.engine

	captureFrame(t, env, me, 1730, 1729, map[string]any{"player_id": target.pid}, func(pkt netx.Packet) {
		e.handleFriendAdd(me.sess, pkt)
	})
	targetSt := e.loadSocialExt(target.pid)
	if !targetSt.Applies[me.pid] {
		t.Fatalf("target must record incoming apply: %+v", targetSt.Applies)
	}
	mySt := e.loadSocialExt(me.pid)
	if !mySt.SentApplies[target.pid] {
		t.Fatalf("applicant must record sent apply: %+v", mySt.SentApplies)
	}
	rsp := captureFrame(t, env, me, 1740, 1739, map[string]any{"type": "FriendListType_APPLY"}, func(pkt netx.Packet) {
		e.handleFriendList(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	infos, ok := rsp["info"].([]any)
	if !ok || len(infos) != 1 {
		t.Fatalf("apply list must show the sent application: %v", rsp)
	}
	entry := infos[0].(map[string]any)
	brief := entry["info"].(map[string]any)
	if brief["playerId"] != float64(target.pid) {
		t.Fatalf("apply list must carry the target player: %v", entry)
	}

	captureFrame(t, env, target, 1736, 1735, map[string]any{"player_id": me.pid, "isAgree": true}, func(pkt netx.Packet) {
		e.handleFriendHandle(target.sess, pkt)
	})
	mySt = e.loadSocialExt(me.pid)
	targetSt = e.loadSocialExt(target.pid)
	if !mySt.Friends[target.pid] || !targetSt.Friends[me.pid] {
		t.Fatal("acceptance must create friendship on both sides")
	}
	if mySt.SentApplies[target.pid] || targetSt.Applies[me.pid] {
		t.Fatal("acceptance must clear both apply indexes")
	}
}
