// 本文件对默认武器与生活工具武器实例的幂等补齐做端到端协议回归测试
// 通过真实 1006 与 1402 回包严格校验角色预设武器槽、外观工具实例 ID 与武器库实例一致
//
// This file runs end-to-end protocol regression tests for the idempotent backfill of default and life tool weapon instances
// It reads real 1006 and 1402 replies to verify that preset weapon slots, appearance tool instance IDs, and weapon instances agree
package game_test

import (
	"context"
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/game"
	"openfield/internal/store"
)

// 工具武器 ID 来自 Weapon.bytes 的静态定义，对应背包道具 ID
//
// Tool weapon IDs come from the static Weapon sheet and match their inventory item IDs
const (
	exampleFishingRodID   uint32 = 1006001
	exampleInsectNetID    uint32 = 1004001
	exampleLoggingAxeID   uint32 = 1002001
	exampleMiningHammerID uint32 = 1003001
	exampleDefaultWeapon  uint32 = 1101104
)

// weaponToolHarness 聚合补齐测试所需的注册表、引擎、存储与已绑定玩家的测试客户端
//
// weaponToolHarness holds the registry, engine, store, and a client bound to a player for backfill tests
type weaponToolHarness struct {
	env *charTestEnv
	pid uint32
	c   *mpTestClient
}

// newWeaponToolHarness 建立带独立 SQLite 存档的测试环境，静态表来自外部协议数据
//
// newWeaponToolHarness builds a test environment with its own SQLite archive and static tables from external protocol data
func newWeaponToolHarness(t *testing.T, pid uint32) *weaponToolHarness {
	t.Helper()
	env := newCharTestEnv(t)
	if err := env.st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
		SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	c := newMPTestClient(t, env.reg, env.e, uint64(pid%100000), pid, "example")
	return &weaponToolHarness{env: env, pid: pid, c: c}
}

// seedKV 把任意状态以 JSON 写入存档命名空间，用于构造老存档前置数据
//
// seedKV writes any state into an archive namespace as JSON to build old-save preconditions
func (h *weaponToolHarness) seedKV(t *testing.T, namespace, key string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %s/%s: %v", namespace, key, err)
	}
	if err := h.env.st.SetArchiveKV(context.Background(), h.pid, namespace, key, string(raw)); err != nil {
		t.Fatalf("seed %s/%s: %v", namespace, key, err)
	}
}

func (h *weaponToolHarness) seedOldRoster(t *testing.T, roster []game.CharacterState) {
	t.Helper()
	h.seedKV(t, "characters", "roster_json", roster)
}

func (h *weaponToolHarness) seedEquipBag(t *testing.T, bag game.EquipBagState) {
	t.Helper()
	h.seedKV(t, "equipment", "instances_json", bag)
}

func (h *weaponToolHarness) seedInventory(t *testing.T, counts map[string]int64) {
	t.Helper()
	h.seedKV(t, "inventory", "items_json", counts)
}

func (h *weaponToolHarness) storedEquipBag(t *testing.T) game.EquipBagState {
	t.Helper()
	raw, err := h.env.st.GetArchiveKV(context.Background(), h.pid, "equipment", "instances_json")
	if err != nil || raw == "" {
		return game.EquipBagState{}
	}
	var bag game.EquipBagState
	if err := json.Unmarshal([]byte(raw), &bag); err != nil {
		t.Fatalf("unmarshal equip bag: %v", err)
	}
	return bag
}

func (h *weaponToolHarness) storedRoster(t *testing.T) []game.CharacterState {
	t.Helper()
	raw, err := h.env.st.GetArchiveKV(context.Background(), h.pid, "characters", "roster_json")
	if err != nil || raw == "" {
		return nil
	}
	var roster []game.CharacterState
	if err := json.Unmarshal([]byte(raw), &roster); err != nil {
		t.Fatalf("unmarshal roster: %v", err)
	}
	return roster
}

// getWeaponFrame 通过真实分派器请求 1401 并返回 1402 回包
//
// getWeaponFrame requests 1401 through the real dispatcher and returns the 1402 reply
func (h *weaponToolHarness) getWeaponFrame(t *testing.T) mpFrame {
	t.Helper()
	gameDispatch(h.env.e, h.c, 1401, map[string]any{"startIndex": uint32(0), "endIndex": uint32(100)})
	// 登录后仍有活动、商店等通知在管道中，遍历足够多的帧以免 1402 被前面的通知挤出读取窗口
	// Login leaves activity and shop notices in the pipe, so scan enough frames to keep 1402 from falling outside the read window
	for i := 0; i < 200; i++ {
		frame := h.c.readFrame()
		if frame.msgID == 1402 {
			return frame
		}
	}
	t.Fatal("1402 response not received")
	return mpFrame{}
}

// strict1006 触发 1005 并严格解码真实 1006 回包，未知字段会直接失败
//
// strict1006 triggers 1005 and strictly decodes the real 1006 reply so unknown fields fail immediately
func (h *weaponToolHarness) strict1006(t *testing.T) *dynamicpb.Message {
	t.Helper()
	gameDispatch(h.env.e, h.c, 1005, map[string]any{})
	return r3ReadStrict1006(t, h.c, h.env.reg)
}

// weaponIDToInstance 从 1402 回包读取武器配置 ID 到实例 ID 的映射
//
// weaponIDToInstance reads a weapon config ID to instance ID map from a 1402 reply
func weaponIDToInstance(t *testing.T, frame mpFrame) map[uint32]uint32 {
	t.Helper()
	if got := statusOf(frame); got != "StatusCode_OK" {
		t.Fatalf("1402 status = %q want StatusCode_OK, body=%+v", got, frame.body)
	}
	// 空列表在严格 proto 解码时会被丢弃，frame.body 中可能没有 weapons 键，按空背包处理
	// An empty list is dropped by strict proto decoding, so weapons may be absent from frame.body and means an empty bag
	list, _ := frame.body["weapons"].([]any)
	out := make(map[uint32]uint32, len(list))
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("1402 weapon entry is not an object: %+v", raw)
		}
		weaponID := jsonUint32(item, "weaponId")
		instID := jsonUint32(item, "instanceId")
		if weaponID == 0 || instID == 0 {
			t.Fatalf("1402 weapon missing weaponId or instanceId: %+v", item)
		}
		out[weaponID] = instID
	}
	return out
}

func jsonUint32(m map[string]any, key string) uint32 {
	switch v := m[key].(type) {
	case float64:
		return uint32(v)
	case uint32:
		return v
	case int64:
		return uint32(v)
	}
	return 0
}

// protoUint32 按 proto 字段名从严格解码的消息中读取 uint32 值
//
// protoUint32 reads a uint32 value from a strictly decoded message by proto field name
func protoUint32(t *testing.T, msg protoreflect.Message, field string) uint32 {
	t.Helper()
	fd := r3Field(t, msg, field)
	return uint32(msg.Get(fd).Uint())
}

// characterMessages 从严格解码的 1006 中取出全部 Character 子消息
//
// characterMessages extracts all Character submessages from a strictly decoded 1006 reply
func characterMessages(t *testing.T, msg *dynamicpb.Message) []protoreflect.Message {
	t.Helper()
	fd := r3Field(t, msg, "characters")
	list := msg.Get(fd).List()
	out := make([]protoreflect.Message, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		out = append(out, list.Get(i).Message())
	}
	return out
}

// presetZeroWeapon 从严格解码的 Character 中读取 presetIndex=0 的武器实例号
//
// presetZeroWeapon reads the presetIndex=0 weapon instance ID from a strictly decoded Character
func presetZeroWeapon(t *testing.T, ch protoreflect.Message) uint32 {
	t.Helper()
	fd := r3Field(t, ch, "equipmentPresets")
	list := ch.Get(fd).List()
	for i := 0; i < list.Len(); i++ {
		preset := list.Get(i).Message()
		if protoUint32(t, preset, "presetIndex") != 0 {
			continue
		}
		return protoUint32(t, preset, "weapon")
	}
	return 0
}

// appearanceMessage 从严格解码的 Character 中读取 characterAppearance 子消息
//
// appearanceMessage reads the characterAppearance submessage from a strictly decoded Character
func appearanceMessage(t *testing.T, ch protoreflect.Message) protoreflect.Message {
	t.Helper()
	fd := r3Field(t, ch, "characterAppearance")
	return ch.Get(fd).Message()
}

func TestWeaponDefaultBackfillNewPlayerAndExistingPreset(t *testing.T) {
	t.Parallel()
	t.Run("new player", func(t *testing.T) {
		h := newWeaponToolHarness(t, 72001)
		msg := h.strict1006(t)
		chars := characterMessages(t, msg)
		if len(chars) == 0 {
			t.Fatal("1006 characters is empty")
		}
		frame := h.getWeaponFrame(t)
		byID := weaponIDToInstance(t, frame)
		instID, ok := byID[exampleDefaultWeapon]
		if !ok || instID == 0 {
			t.Fatalf("1402 missing default weapon %d: %+v", exampleDefaultWeapon, byID)
		}
		for _, ch := range chars {
			if got := presetZeroWeapon(t, ch); got != instID {
				t.Fatalf("1006 preset weapon = %d want %d", got, instID)
			}
		}
		bag := h.storedEquipBag(t)
		if len(bag.Weapons) != 1 || bag.Weapons[0].WeaponID != exampleDefaultWeapon || bag.Weapons[0].WearerID != game.DefaultStarterCharID {
			t.Fatalf("persisted default weapon unexpected: %+v", bag.Weapons)
		}
	})

	t.Run("existing preset empty slot is preserved", func(t *testing.T) {
		h := newWeaponToolHarness(t, 72002)
		h.seedOldRoster(t, []game.CharacterState{{
			CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Star: 1,
			Skills: map[uint32]uint32{1010700: 1},
			EquipmentPresets: []map[string]any{
				{"presetIndex": uint32(0), "weapon": uint32(0)},
				{"presetIndex": uint32(1)},
			},
		}})
		h.seedEquipBag(t, game.EquipBagState{NextID: 100})

		byID := weaponIDToInstance(t, h.getWeaponFrame(t))
		if _, ok := byID[exampleDefaultWeapon]; ok {
			t.Fatalf("default weapon must not be recreated for intentional empty slot: %+v", byID)
		}
		msg := h.strict1006(t)
		for _, ch := range characterMessages(t, msg) {
			if got := presetZeroWeapon(t, ch); got != 0 {
				t.Fatalf("1006 preset weapon = %d want 0 for intentional empty slot", got)
			}
		}
		bag := h.storedEquipBag(t)
		if len(bag.Weapons) != 0 {
			t.Fatalf("equip bag must remain empty: %+v", bag.Weapons)
		}
	})

	t.Run("dangling preset weapon with no wearer is cleared", func(t *testing.T) {
		h := newWeaponToolHarness(t, 72006)
		h.seedOldRoster(t, []game.CharacterState{{
			CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Star: 1,
			Skills: map[uint32]uint32{1010700: 1},
			EquipmentPresets: []map[string]any{
				{"presetIndex": uint32(0), "weapon": uint32(999)},
				{"presetIndex": uint32(1)},
			},
		}})
		h.seedEquipBag(t, game.EquipBagState{NextID: 100})

		byID := weaponIDToInstance(t, h.getWeaponFrame(t))
		if _, ok := byID[exampleDefaultWeapon]; ok {
			t.Fatalf("dangling empty-slot case must not recreate default weapon: %+v", byID)
		}
		for _, c := range h.storedRoster(t) {
			if got := readPresetWeapon(c); got != 0 {
				t.Fatalf("persisted preset weapon = %d want 0 for dangling reference", got)
			}
		}
	})
}

// readPresetWeapon 从持久化角色状态读取 presetIndex=0 武器实例号
//
// readPresetWeapon reads the presetIndex=0 weapon instance ID from persisted character state
func readPresetWeapon(c game.CharacterState) uint32 {
	for _, p := range c.EquipmentPresets {
		if readFieldUint32(p, "presetIndex") == 0 {
			return readFieldUint32(p, "weapon")
		}
	}
	return 0
}

func readFieldUint32(m map[string]any, key string) uint32 {
	switch v := m[key].(type) {
	case float64:
		return uint32(v)
	case uint32:
		return v
	}
	return 0
}

func TestWeaponLifeToolBackfill(t *testing.T) {
	t.Parallel()
	h := newWeaponToolHarness(t, 72003)
	h.seedInventory(t, map[string]int64{
		"1006001": 1, "1004001": 1, "1002001": 1, "1003001": 1,
	})
	// 预置一个已存在的鱼竿实例，验证补齐逻辑复用既有实例而不重复创建
	// Seed an existing fishing rod instance to verify backfill reuses it instead of creating a duplicate
	h.seedEquipBag(t, game.EquipBagState{
		NextID:  800,
		Weapons: []game.WeaponState{{WeaponID: exampleFishingRodID, InstanceID: 777, Level: 1, Star: 1}},
	})

	first := weaponIDToInstance(t, h.getWeaponFrame(t))
	wantTools := map[uint32]uint32{
		exampleFishingRodID:   777,
		exampleInsectNetID:    first[exampleInsectNetID],
		exampleLoggingAxeID:   first[exampleLoggingAxeID],
		exampleMiningHammerID: first[exampleMiningHammerID],
	}
	for weaponID, instID := range wantTools {
		if instID == 0 {
			t.Fatalf("1402 missing tool weapon %d: %+v", weaponID, first)
		}
		if got := first[weaponID]; got != instID {
			t.Fatalf("1402 tool %d instance = %d want %d", weaponID, got, instID)
		}
	}

	second := weaponIDToInstance(t, h.getWeaponFrame(t))
	if len(second) != len(first) {
		t.Fatalf("repeated 1402 changed weapon count: first=%+v second=%+v", first, second)
	}
	for weaponID, instID := range wantTools {
		if second[weaponID] != instID {
			t.Fatalf("repeated 1402 changed tool %d instance: %d want %d", weaponID, second[weaponID], instID)
		}
	}

	bag := h.storedEquipBag(t)
	for weaponID, instID := range wantTools {
		found := false
		for _, w := range bag.Weapons {
			if w.WeaponID == weaponID && w.InstanceID == instID {
				found = true
			}
		}
		if !found {
			t.Fatalf("tool weapon %d instance %d not persisted: %+v", weaponID, instID, bag.Weapons)
		}
	}

	msg := h.strict1006(t)
	chars := characterMessages(t, msg)
	if len(chars) == 0 {
		t.Fatal("1006 characters is empty")
	}
	wantAppearance := map[string]uint32{
		"fishingRodInstanceId":   wantTools[exampleFishingRodID],
		"insectNetInstanceId":    wantTools[exampleInsectNetID],
		"loggingAxeInstanceId":   wantTools[exampleLoggingAxeID],
		"miningHammerInstanceId": wantTools[exampleMiningHammerID],
	}
	for _, ch := range chars {
		appearance := appearanceMessage(t, ch)
		for field, want := range wantAppearance {
			if got := protoUint32(t, appearance, field); got != want {
				t.Fatalf("1006 appearance %s = %d want %d", field, got, want)
			}
		}
	}

	for _, stored := range h.storedRoster(t) {
		if stored.FishingRodInstanceID != wantAppearance["fishingRodInstanceId"] ||
			stored.InsectNetInstanceID != wantAppearance["insectNetInstanceId"] ||
			stored.LoggingAxeInstanceID != wantAppearance["loggingAxeInstanceId"] ||
			stored.MiningHammerInstanceID != wantAppearance["miningHammerInstanceId"] {
			t.Fatalf("persisted appearance tool IDs mismatch: %+v", stored)
		}
	}
}

func TestWeaponBackfillRepairsStalePresetAndClearsTool(t *testing.T) {
	t.Parallel()
	h := newWeaponToolHarness(t, 72004)
	h.seedOldRoster(t, []game.CharacterState{{
		CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Star: 1,
		Skills: map[uint32]uint32{1010700: 1},
		EquipmentPresets: []map[string]any{
			{"presetIndex": uint32(0)},
			{"presetIndex": uint32(1)},
		},
		FishingRodInstanceID: 999,
	}})
	h.seedEquipBag(t, game.EquipBagState{
		NextID: 100,
		Weapons: []game.WeaponState{{
			WeaponID: exampleDefaultWeapon, InstanceID: 101, WearerID: game.DefaultStarterCharID,
		}},
	})

	byID := weaponIDToInstance(t, h.getWeaponFrame(t))
	if len(byID) != 1 || byID[exampleDefaultWeapon] != 101 {
		t.Fatalf("stale preset repair changed weapon list: %+v", byID)
	}
	msg := h.strict1006(t)
	chars := characterMessages(t, msg)
	if len(chars) == 0 {
		t.Fatal("1006 characters is empty")
	}
	for _, ch := range chars {
		if got := presetZeroWeapon(t, ch); got != 101 {
			t.Fatalf("1006 preset weapon = %d want 101", got)
		}
		if got := protoUint32(t, appearanceMessage(t, ch), "fishingRodInstanceId"); got != 0 {
			t.Fatalf("1006 stale fishingRodInstanceId = %d want 0", got)
		}
	}
	for _, stored := range h.storedRoster(t) {
		if got := readPresetWeapon(stored); got != 101 {
			t.Fatalf("persisted preset weapon = %d want 101", got)
		}
		if stored.FishingRodInstanceID != 0 {
			t.Fatalf("persisted stale tool ID = %d want 0", stored.FishingRodInstanceID)
		}
	}
}

func TestWeaponLifeToolPrefersBaseWeaponID(t *testing.T) {
	t.Parallel()
	h := newWeaponToolHarness(t, 72005)
	h.seedOldRoster(t, []game.CharacterState{{
		CharacterID: game.DefaultStarterCharID, Level: 1, MaxLevel: 20, Star: 1,
		Skills: map[uint32]uint32{1010700: 1},
		EquipmentPresets: []map[string]any{
			{"presetIndex": uint32(0)},
			{"presetIndex": uint32(1)},
		},
		InsectNetInstanceID: 700,
	}})
	h.seedEquipBag(t, game.EquipBagState{
		NextID: 900,
		Weapons: []game.WeaponState{
			{WeaponID: 1004007, InstanceID: 700, Level: 1, Star: 1},
			{WeaponID: exampleInsectNetID, InstanceID: 800, Level: 1, Star: 1},
		},
	})

	msg := h.strict1006(t)
	chars := characterMessages(t, msg)
	if len(chars) == 0 {
		t.Fatal("1006 characters is empty")
	}
	for _, ch := range chars {
		if got := protoUint32(t, appearanceMessage(t, ch), "insectNetInstanceId"); got != 800 {
			t.Fatalf("1006 appearance insectNetInstanceId = %d want 800", got)
		}
	}
	for _, stored := range h.storedRoster(t) {
		if stored.InsectNetInstanceID != 800 {
			t.Fatalf("persisted insectNetInstanceId = %d want 800", stored.InsectNetInstanceID)
		}
	}
}
