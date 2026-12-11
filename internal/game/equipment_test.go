// 本文件对武器与护甲强化链路做单元测试，覆盖不存在实例拒绝、材料不足拒绝与强化成功后的持久化
// 采用 net.Pipe 构造会话并通过真实 Engine.OnPacket 分派报文，从管道对端解码回包帧
//
// This file unit-tests weapon and armor strengthening, covering missing-instance rejection, insufficient-material rejection, and persistence after success
// It builds sessions with net.Pipe, routes packets through the real Engine.OnPacket dispatcher, and decodes response frames from the pipe peer
package game_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	"openfield/internal/game"
	"openfield/internal/store"
)

// equipHarness 携带装备强化测试所需的 SQLite 存储、引擎与静态表
//
// equipHarness holds the SQLite store, engine, and static tables required by strengthening tests
type equipHarness struct {
	e     *game.Engine
	store store.Store
	pid   uint32
	c     *mpTestClient
}

// newEquipHarness 建立带临时 SQLite 存储的测试环境，静态表从外部协议数据解码
//
// newEquipHarness builds a test environment with temporary SQLite storage and static tables decoded from an external protocol data container
func newEquipHarness(t *testing.T, pid uint32, name string) *equipHarness {
	t.Helper()
	reg := mpRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := game.NewTestEngine(t, testConfig(t), reg, nil, st)
	tables := sharedClientTables(t)
	e.SetTables(tables)
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: name, Level: 1,
		SceneID: game.DefaultHubSceneID, ChannelID: 1,
	}); err != nil {
		t.Fatalf("save player: %v", err)
	}
	c := newMPTestClient(t, reg, e, 601, pid, name)
	return &equipHarness{e: e, store: st, pid: pid, c: c}
}

// saveEquipBag 将装备背包写入存档，用于构造预置武器或护甲实例
//
// saveEquipBag writes an equipment bag into the archive to set up pre-existing weapon or armor instances
func (h *equipHarness) saveEquipBag(t *testing.T, bag game.EquipBagState) {
	t.Helper()
	raw, err := json.Marshal(bag)
	if err != nil {
		t.Fatalf("marshal equip bag: %v", err)
	}
	if err := h.store.SetArchiveKV(context.Background(), h.pid, "equipment", "instances_json", string(raw)); err != nil {
		t.Fatalf("save equip bag: %v", err)
	}
}

// loadEquipBag 从存档读取当前装备背包，用于断言强化结果是否真实落库
//
// loadEquipBag reads the persisted equipment bag to assert that strengthening results were really saved
func (h *equipHarness) loadEquipBag(t *testing.T) game.EquipBagState {
	t.Helper()
	raw, err := h.store.GetArchiveKV(context.Background(), h.pid, "equipment", "instances_json")
	if err != nil {
		t.Fatalf("load equip bag: %v", err)
	}
	var bag game.EquipBagState
	if err := json.Unmarshal([]byte(raw), &bag); err != nil {
		t.Fatalf("unmarshal equip bag: %v", err)
	}
	return bag
}

// setItemCount 将指定道具数量写入存档背包，用于构造材料充足或不足的余额
//
// setItemCount writes a given item balance into the persisted inventory to set up sufficient or insufficient materials
func (h *equipHarness) setItemCount(t *testing.T, itemID uint32, count int64) {
	t.Helper()
	raw, err := h.store.GetArchiveKV(context.Background(), h.pid, "inventory", "items_json")
	if err != nil {
		raw = "{}"
	}
	var counts map[string]int64
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		t.Fatalf("unmarshal inventory: %v", err)
	}
	if counts == nil {
		counts = make(map[string]int64)
	}
	counts[strconv.FormatUint(uint64(itemID), 10)] = count
	data, err := json.Marshal(counts)
	if err != nil {
		t.Fatalf("marshal inventory: %v", err)
	}
	if err := h.store.SetArchiveKV(context.Background(), h.pid, "inventory", "items_json", string(data)); err != nil {
		t.Fatalf("save inventory: %v", err)
	}
}

func TestEquipmentStrengthRejectsMissingInstance(t *testing.T) {
	t.Parallel()
	h := newEquipHarness(t, 640, "example")
	h.saveEquipBag(t, game.EquipBagState{NextID: 100})

	c := h.c
	gameDispatch(h.e, c, 1961, map[string]any{"weaponInstanceId": 999})
	rsp := c.readUntil(1962)
	assertFrameStatus(t, "missing weapon instance", rsp, "StatusCode_CFG_NOT_FOUND")

	gameDispatch(h.e, c, 1963, map[string]any{"armorInstanceId": 999})
	rsp = c.readUntil(1964)
	assertFrameStatus(t, "missing armor instance", rsp, "StatusCode_CFG_NOT_FOUND")
}

func TestEquipmentStrengthRejectsInsufficientMaterial(t *testing.T) {
	t.Parallel()
	h := newEquipHarness(t, 641, "example")
	h.setItemCount(t, 270, 0)
	h.saveEquipBag(t, game.EquipBagState{
		NextID:  100,
		Weapons: []game.WeaponState{{WeaponID: 1000001, InstanceID: 100, Level: 1, StrengthLevel: 0, Durability: 100}},
		Armors:  []game.ArmorState{{ArmorID: 2111001, InstanceID: 101, Level: 1, StrengthLevel: 0}},
	})

	c := h.c
	gameDispatch(h.e, c, 1961, map[string]any{"weaponInstanceId": 100})
	rsp := c.readUntil(1962)
	assertFrameStatus(t, "weapon insufficient material", rsp, "StatusCode_ITEM_NOT_ENOUGH")

	gameDispatch(h.e, c, 1963, map[string]any{"armorInstanceId": 101})
	rsp = c.readUntil(1964)
	assertFrameStatus(t, "armor insufficient material", rsp, "StatusCode_ITEM_NOT_ENOUGH")

	bag := h.loadEquipBag(t)
	if len(bag.Weapons) != 1 || bag.Weapons[0].StrengthLevel != 0 || bag.Weapons[0].Level != 1 {
		t.Fatalf("weapon state changed on insufficient material: %+v", bag.Weapons)
	}
	if len(bag.Armors) != 1 || bag.Armors[0].StrengthLevel != 0 || bag.Armors[0].Level != 1 {
		t.Fatalf("armor state changed on insufficient material: %+v", bag.Armors)
	}
}

func TestEquipmentStrengthPersistsAndKeepsInstanceLevel(t *testing.T) {
	t.Parallel()
	h := newEquipHarness(t, 642, "example")
	h.setItemCount(t, 270, 10)
	h.setItemCount(t, 250, 10)
	h.setItemCount(t, 251, 10)
	h.saveEquipBag(t, game.EquipBagState{
		NextID:  100,
		Weapons: []game.WeaponState{{WeaponID: 1000001, InstanceID: 100, Level: 5, StrengthLevel: 0, Durability: 100}},
		Armors:  []game.ArmorState{{ArmorID: 2111001, InstanceID: 101, Level: 5, StrengthLevel: 0}},
	})

	c := h.c
	gameDispatch(h.e, c, 1961, map[string]any{"weaponInstanceId": 100})
	rsp := c.readUntil(1962)
	assertFrameStatus(t, "weapon strength", rsp, "StatusCode_OK")
	if got := asUint(rsp.body["strengthLevel"]); got != 1 {
		t.Fatalf("weapon strengthLevel = %d want 1", got)
	}

	gameDispatch(h.e, c, 1963, map[string]any{"armorInstanceId": 101})
	rsp = c.readUntil(1964)
	assertFrameStatus(t, "armor strength", rsp, "StatusCode_OK")
	if got := asUint(rsp.body["strengthLevel"]); got != 1 {
		t.Fatalf("armor strengthLevel = %d want 1", got)
	}

	bag := h.loadEquipBag(t)
	if len(bag.Weapons) != 1 || bag.Weapons[0].StrengthLevel != 1 || bag.Weapons[0].Level != 5 {
		t.Fatalf("persisted weapon = %+v want strengthLevel=1 level=5", bag.Weapons)
	}
	if len(bag.Armors) != 1 || bag.Armors[0].StrengthLevel != 1 || bag.Armors[0].Level != 5 {
		t.Fatalf("persisted armor = %+v want strengthLevel=1 level=5", bag.Armors)
	}
}
