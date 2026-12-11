// 本文件验证 1006 登录首屏从真实持久化状态回填染色、宠物、家园、月卡与首登字段
// 测试读取实际二进制回包并用 DiscardUnknown:false 严格解码，防止字段名或嵌套类型被静默丢弃
//
// This file verifies that opcode 1006 fills dye, pet, garden, month-card, and first-login fields from persisted state
// It reads the real binary reply and decodes it with DiscardUnknown false so invalid field names or nested types cannot be silently dropped
package game_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
)

// r3ReadRawFrame 读取一条实际网络帧并返回消息编号与解压后的 Protobuf 载荷
//
// r3ReadRawFrame reads one network frame and returns its message ID and decompressed Protobuf payload
func r3ReadRawFrame(t *testing.T, c *mpTestClient) (uint32, []byte) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var prefix [2]byte
	if _, err := io.ReadFull(c.br, prefix[:]); err != nil {
		t.Fatalf("read frame prefix: %v", err)
	}
	headBytes := make([]byte, binary.BigEndian.Uint16(prefix[:]))
	if _, err := io.ReadFull(c.br, headBytes); err != nil {
		t.Fatalf("read frame head: %v", err)
	}
	head, err := c.reg.DecodePacketHead(headBytes)
	if err != nil {
		t.Fatalf("decode frame head: %v", err)
	}
	body := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(c.br, body); err != nil {
		t.Fatalf("read frame body: %v", err)
	}
	if head.Flag&1 != 0 {
		body, err = snappy.Decode(nil, body)
		if err != nil {
			t.Fatalf("decompress frame body: %v", err)
		}
	}
	return head.MsgID, body
}

// r3ReadStrict1006 跳过登录通知并严格解码实际 1006 回包，未知字段会直接导致测试失败
//
// r3ReadStrict1006 skips login notices and strictly decodes the real 1006 reply so unknown fields fail the test
func r3ReadStrict1006(t *testing.T, c *mpTestClient, reg *protocol.Registry) *dynamicpb.Message {
	t.Helper()
	md, ok := reg.ByMsgID[1006]
	if !ok || string(md.Name()) != "PlayerMainDataRsp" {
		t.Fatalf("missing PlayerMainDataRsp descriptor for 1006")
	}
	// 登录后会陆续下发活动快照、等级经验、时间偏差等附加通知，因此窗口放宽到 40 帧
	//
	// Activity snapshots, level exp and time offset notices also follow login, so the window is widened to 40 frames
	for i := 0; i < 40; i++ {
		msgID, body := r3ReadRawFrame(t, c)
		if msgID != 1006 {
			continue
		}
		msg := dynamicpb.NewMessage(md)
		if err := (proto.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(body, msg); err != nil {
			t.Fatalf("strict decode 1006 rejected wire payload: %v", err)
		}
		return msg
	}
	t.Fatal("1006 response not received")
	return nil
}

// r3Field 按 Protobuf 字段名取描述符并在缺失时立即失败
//
// r3Field looks up a Protobuf field descriptor by name and fails immediately when it is missing
func r3Field(t *testing.T, msg protoreflect.Message, name string) protoreflect.FieldDescriptor {
	t.Helper()
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil {
		t.Fatalf("missing descriptor field %q in %s", name, msg.Descriptor().FullName())
	}
	return fd
}

// TestPlayerMainData1006StrictLoginFields 验证真实 1006 回包字段来源、嵌套类型与当天首登语义
//
// TestPlayerMainData1006StrictLoginFields verifies field sources, nested types, and same-day first-login semantics in the real 1006 reply
func TestPlayerMainData1006StrictLoginFields(t *testing.T) {
	t.Parallel()
	const pid = uint32(100601)
	h := newCommerceStoreHarness(t, pid)
	c := newMPTestClient(t, h.reg, h.e, 61001, pid, "example")
	ctx := context.Background()
	seed := func(namespace, key string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s/%s: %v", namespace, key, err)
		}
		if err := h.store.SetArchiveKV(ctx, pid, namespace, key, string(raw)); err != nil {
			t.Fatalf("seed %s/%s: %v", namespace, key, err)
		}
	}
	// 保底计数取阈值内的 3，proto3 会省略零值，只有非零计数才能验证该字段真的被下发
	//
	// The pity count stays at an in-range 3 because proto3 omits zero values, and only a non-zero count proves the field is really sent
	seed("outfit_dye", "state_json", game.OutfitDyeState{
		GuaranteeCount: 3, PendingOutfitID: 5001, PendingScheme: 2, SelectedColorant: 401,
		PendingColor: game.DyeRGBColor{Pos: 3, Red: 12, Green: 34, Blue: 56},
	})
	seed("life_social", "state_json", game.LifeSocialState{
		NextPetID: 100, ActivePetID: 101,
		Pets: []game.PetState{{InstanceID: 101, PetID: 1001, Name: "example"}},
	})
	seed("garden", "state_json", game.GardenState{
		LikeNums: 9,
		Furniture: []game.GardenFurnitureItem{
			{FurnitureID: 1001, FurnitureItemID: 2001},
			{FurnitureID: 1002, FurnitureItemID: 2001},
			{FurnitureID: 1003, FurnitureItemID: 2002},
		},
		PlacedChars: map[uint32]bool{101: true, 102: false, 103: true},
	})
	seed("month_card", "reward_days", 4)
	seed("player_login", "last_login_date", time.Now().AddDate(0, 0, -1).Format("2006-01-02"))

	gameDispatch(h.e, c, 1005, map[string]any{})
	msg := r3ReadStrict1006(t, c, h.reg)

	guarantee := r3Field(t, msg, "totalGuaranteeDyeNum")
	if guarantee.IsList() || guarantee.Kind() != protoreflect.Uint32Kind || !msg.Has(guarantee) || msg.Get(guarantee).Uint() != 3 {
		t.Fatalf("totalGuaranteeDyeNum = %v, want uint32 3", msg.Get(guarantee))
	}
	schemeField := r3Field(t, msg, "unSaveOutfitDyeScheme")
	if schemeField.IsList() || schemeField.Kind() != protoreflect.MessageKind || !msg.Has(schemeField) {
		t.Fatalf("unSaveOutfitDyeScheme missing or wrong type")
	}
	scheme := msg.Get(schemeField).Message()
	for name, want := range map[string]uint32{
		"outfitId": 5001, "schemeIndex": 2, "pos": 3, "dyeItemId": 401,
	} {
		fd := r3Field(t, scheme, name)
		if fd.IsList() || fd.Kind() != protoreflect.Uint32Kind || scheme.Get(fd).Uint() != uint64(want) {
			t.Fatalf("pending dye %s = %v, want %d", name, scheme.Get(fd), want)
		}
	}
	color := scheme.Get(r3Field(t, scheme, "color")).Message()
	for name, want := range map[string]uint32{"pos": 3, "red": 12, "green": 34, "blue": 56} {
		fd := r3Field(t, color, name)
		if fd.IsList() || fd.Kind() != protoreflect.Uint32Kind || color.Get(fd).Uint() != uint64(want) {
			t.Fatalf("pending color %s = %v, want %d", name, color.Get(fd), want)
		}
	}

	pet := r3Field(t, msg, "pet_instance_id")
	if pet.IsList() || pet.Kind() != protoreflect.Uint32Kind || !msg.Has(pet) || msg.Get(pet).Uint() != 101 {
		t.Fatalf("pet_instance_id = %v, want uint32 101", msg.Get(pet))
	}
	likes := r3Field(t, msg, "gardenLikesNum")
	if likes.IsList() || likes.Kind() != protoreflect.Uint32Kind || !msg.Has(likes) || msg.Get(likes).Uint() != 9 {
		t.Fatalf("gardenLikesNum = %v, want uint32 9", msg.Get(likes))
	}
	days := r3Field(t, msg, "monthCardRewardDays")
	if days.IsList() || days.Kind() != protoreflect.Uint32Kind || !msg.Has(days) || msg.Get(days).Uint() != 4 {
		t.Fatalf("monthCardRewardDays = %v, want uint32 4", msg.Get(days))
	}
	firstLogin := r3Field(t, msg, "is_today_first_login")
	if firstLogin.IsList() || firstLogin.Kind() != protoreflect.BoolKind || !msg.Has(firstLogin) || !msg.Get(firstLogin).Bool() {
		t.Fatalf("is_today_first_login = %v, want true", msg.Get(firstLogin))
	}

	furnitureField := r3Field(t, msg, "furnitureItemInfo")
	if !furnitureField.IsList() || furnitureField.Kind() != protoreflect.MessageKind {
		t.Fatalf("furnitureItemInfo must be repeated BaseItem")
	}
	furniture := msg.Get(furnitureField).List()
	if furniture.Len() != 2 {
		t.Fatalf("furnitureItemInfo length = %d, want 2", furniture.Len())
	}
	for i, want := range []struct {
		itemID uint32
		num    int64
	}{{2001, 2}, {2002, 1}} {
		item := furniture.Get(i).Message()
		itemID := r3Field(t, item, "itemId")
		num := r3Field(t, item, "num")
		if itemID.Kind() != protoreflect.Uint32Kind || num.Kind() != protoreflect.Int64Kind || item.Get(itemID).Uint() != uint64(want.itemID) || item.Get(num).Int() != want.num {
			t.Fatalf("furnitureItemInfo[%d] = %v, want itemId=%d num=%d", i, item, want.itemID, want.num)
		}
	}
	placedField := r3Field(t, msg, "placed_characters")
	if !placedField.IsList() || placedField.Kind() != protoreflect.Uint32Kind {
		t.Fatalf("placed_characters must be repeated uint32")
	}
	placed := msg.Get(placedField).List()
	placedSet := make(map[uint32]bool, placed.Len())
	for i := 0; i < placed.Len(); i++ {
		placedSet[uint32(placed.Get(i).Uint())] = true
	}
	if placed.Len() != 2 || !placedSet[101] || !placedSet[103] || placedSet[102] {
		t.Fatalf("placed_characters = %v, want IDs 101 and 103", placedSet)
	}

	gameDispatch(h.e, c, 1005, map[string]any{})
	second := r3ReadStrict1006(t, c, h.reg)
	secondFirstLogin := r3Field(t, second, "is_today_first_login")
	if secondFirstLogin.Kind() != protoreflect.BoolKind || second.Get(secondFirstLogin).Bool() {
		t.Fatalf("second same-day login is_today_first_login = %v, want false", second.Get(secondFirstLogin))
	}
}

// r3PackItemID 从 1400 解码后的 JSON 载荷读取道具编号，缺失或类型不符时返回 0
//
// r3PackItemID reads an item ID from the decoded JSON payload of 1400 and returns 0 when it is missing or malformed
func r3PackItemID(mainItem map[string]any) uint32 {
	id, ok := mainItem["itemId"].(float64)
	if !ok {
		return 0
	}
	return uint32(id)
}

// r3DrainLoginFrames 按帧序读取登录回包直到 1931 到达
// 登录处理器先发完背包分片再发 1931，因此读到 1931 即确认分片已收齐
//
// r3DrainLoginFrames reads login frames until opcode 1931 arrives
// The login handler sends all pack chunks before 1931, so reaching 1931 proves the chunks are complete
func r3DrainLoginFrames(t *testing.T, c *mpTestClient) {
	t.Helper()
	for i := 0; i < 40; i++ {
		if frame := c.readFrame(); frame.msgID == 1931 {
			return
		}
	}
	t.Fatal("login frame 1931 not received")
}

// TestLoginPackNoticeFiltersUnsafeItemsAndChunks 验证登录 1400 过滤不安全道具并按每帧 250 件分片，排序末尾的家具完整送达
//
// TestLoginPackNoticeFiltersUnsafeItemsAndChunks verifies that login 1400 filters unsafe items, splits at 250 items per frame, and delivers the furniture sorted at the tail
func TestLoginPackNoticeFiltersUnsafeItemsAndChunks(t *testing.T) {
	t.Parallel()
	const pid = uint32(100602)
	const fillerCount = 300
	const furnitureID, posterID = uint32(5040001), uint32(4001000)

	h := newCommerceStoreHarness(t, pid)
	tables := freshClientTables(t)
	tables.Items[furnitureID] = gamedata.ItemDef{ID: furnitureID, BagItemTag: 34}
	tables.Items[posterID] = gamedata.ItemDef{ID: posterID, BagItemTag: 5}
	h.e.SetTables(tables)

	// 通用占位背包：300 件普通道具、1 件无实例号的海报道具与 1 件排序末尾的家具
	//
	// Generic fixture inventory: 300 ordinary items, one poster without instance data, and one furniture item sorted last
	counts := make(map[string]int64, fillerCount+2)
	for i := uint32(0); i < fillerCount; i++ {
		counts[strconv.FormatUint(uint64(4000001+i), 10)] = 1
	}
	counts[strconv.FormatUint(uint64(posterID), 10)] = 1
	counts[strconv.FormatUint(uint64(furnitureID), 10)] = 1
	raw, err := json.Marshal(counts)
	if err != nil {
		t.Fatalf("marshal inventory: %v", err)
	}
	if err := h.store.SetArchiveKV(context.Background(), pid, "inventory", "items_json", string(raw)); err != nil {
		t.Fatalf("seed inventory: %v", err)
	}

	c := newMPTestClient(t, h.reg, h.e, 61002, pid, "example")
	gameDispatch(h.e, c, 1005, map[string]any{})
	r3DrainLoginFrames(t, c)

	// unlock.go 也会下发 1400，但其 tempPackMaxSize 为 0，背包分片帧固定为 50
	//
	// unlock.go also sends 1400 with tempPackMaxSize 0, while inventory chunks always carry 50
	var packs []mpFrame
	for _, frame := range c.frames {
		if frame.msgID == 1400 && frame.body["tempPackMaxSize"] == float64(50) {
			packs = append(packs, frame)
		}
	}
	wantFrames := (fillerCount + 1 + 249) / 250
	if len(packs) != wantFrames {
		t.Fatalf("login pack frames = %d, want %d", len(packs), wantFrames)
	}

	seen := make(map[uint32]bool, fillerCount+2)
	weaponCount := 0
	for index, frame := range packs {
		if frame.body["status"] != "StatusCode_OK" {
			t.Fatalf("pack frame %d status = %v, want StatusCode_OK", index, frame.body["status"])
		}
		items, ok := frame.body["items"].([]any)
		if !ok || len(items) == 0 || len(items) > 250 {
			t.Fatalf("pack frame %d items length = %d, want 1..250", index, len(items))
		}
		if index < len(packs)-1 && len(items) != 250 {
			t.Fatalf("pack frame %d has %d items, want a full 250-item frame", index, len(items))
		}
		for _, entry := range items {
			item, ok := entry.(map[string]any)
			if !ok {
				t.Fatalf("pack frame %d item type = %T", index, entry)
			}
			main, ok := item["mainItem"].(map[string]any)
			if !ok {
				t.Fatalf("pack frame %d missing mainItem: %v", index, item)
			}
			id := r3PackItemID(main)
			if main["itemTag"] == "EBagItemTag_Weapon" {
				w, _ := main["weapon"].(map[string]any)
				instID, _ := w["instanceId"].(float64)
				if instID <= 0 {
					t.Fatalf("login weapon %d missing real instanceId: %+v", id, main)
				}
				weaponCount++
				continue
			}
			if seen[id] {
				t.Fatalf("duplicate item %d in login pack frames", id)
			}
			seen[id] = true
			if id == furnitureID && main["itemTag"] != "EBagItemTag_Furniture" {
				t.Fatalf("furniture itemTag = %v, want EBagItemTag_Furniture", main["itemTag"])
			}
		}
	}
	if len(seen) != fillerCount+1 {
		t.Fatalf("delivered non-weapon items = %d, want %d", len(seen), fillerCount+1)
	}
	if weaponCount == 0 {
		t.Fatal("expected at least one persisted default weapon instance in login pack")
	}
	if seen[posterID] {
		t.Fatal("unsafe poster was pushed in login pack")
	}
	if !seen[furnitureID] {
		t.Fatal("tail furniture item missing from login pack")
	}
}

// TestPlayerMainData1006MigratesLegacyDyePity 验证旧存档里超过阈值的保底计数在登录后不会原样下发
// 存档写入旧阈值 10 下的 9，登录 1005 触发迁移后 1006 的 totalGuaranteeDyeNum 要么被省略（零值）要么为 0，不会超出阈值
//
// TestPlayerMainData1006MigratesLegacyDyePity verifies a legacy pity counter above the threshold is never forwarded verbatim after login
// The archive holds 9 from the old threshold of 10, and after the 1005 login migration the 1006 totalGuaranteeDyeNum is either omitted as zero or 0, never out of range
func TestPlayerMainData1006MigratesLegacyDyePity(t *testing.T) {
	t.Parallel()
	const pid = uint32(100602)
	h := newCommerceStoreHarness(t, pid)
	h.e.SetTables(sharedClientTables(t))
	c := newMPTestClient(t, h.reg, h.e, 61002, pid, "example")

	raw, err := json.Marshal(game.OutfitDyeState{GuaranteeCount: 9})
	if err != nil {
		t.Fatalf("marshal legacy dye state: %v", err)
	}
	if err := h.store.SetArchiveKV(context.Background(), pid, "outfit_dye", "state_json", string(raw)); err != nil {
		t.Fatalf("seed legacy dye state: %v", err)
	}

	gameDispatch(h.e, c, 1005, map[string]any{})
	msg := r3ReadStrict1006(t, c, h.reg)

	guarantee := r3Field(t, msg, "totalGuaranteeDyeNum")
	if guarantee.IsList() || guarantee.Kind() != protoreflect.Uint32Kind {
		t.Fatalf("totalGuaranteeDyeNum kind = %v, want uint32", guarantee.Kind())
	}
	if msg.Has(guarantee) && msg.Get(guarantee).Uint() != 0 {
		t.Fatalf("totalGuaranteeDyeNum = %v, want 0 or omitted", msg.Get(guarantee))
	}
	if got := h.e.DyePityFor1006(pid); got != 0 {
		t.Fatalf("pity after login = %d, want 0", got)
	}
}
