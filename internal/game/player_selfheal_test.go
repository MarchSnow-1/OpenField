// 本文件验证登录读档自检与跨场景区域过滤，全部使用 example 通用占位账号与临时 SQLite 存储
// 断言同时覆盖内存状态与落盘内容，确保修复只在确有脱节时发生
//
// This file verifies login self-checks and cross-scene area filtering with generic example accounts and temporary SQLite storage
// Assertions cover both in-memory state and persisted content so repairs happen only on real inconsistencies
package game

import (
	"context"
	"testing"

	"openfield/internal/store"
)

// TestRepairPlayerDataOnLoginResetsAbnormalChannel 验证非家园场景的异常频道号回落与家园场景保留房主频道
//
// TestRepairPlayerDataOnLoginResetsAbnormalChannel verifies abnormal channel fallback outside home scenes and owner channel retention in home scenes
func TestRepairPlayerDataOnLoginResetsAbnormalChannel(t *testing.T) {
	cases := []struct {
		name      string
		sceneID   uint32
		channelID uint32
		want      uint32
	}{
		{"pid channel outside home", 2, 30001, 1},
		{"large channel outside home", 2, 1500, 1},
		{"guide home keeps owner channel", DefaultGuideSceneID, 30003, 30003},
		{"plaza home keeps owner channel", DefaultHubSceneID, 30004, 30004},
		{"normal public channel unchanged", 2, 2, 2},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWorldTestHarness(t)
			pid := uint32(30001 + i)
			profile := &store.PlayerProfile{
				PlayerID: pid, PlayerName: "example", Level: 1,
				SceneID: tc.sceneID, ChannelID: tc.channelID,
			}
			if err := h.store.SavePlayer(context.Background(), profile); err != nil {
				t.Fatalf("save example profile: %v", err)
			}
			h.engine.repairPlayerDataOnLogin(pid, profile)
			if profile.ChannelID != tc.want {
				t.Fatalf("in-memory channel = %d, want %d", profile.ChannelID, tc.want)
			}
			saved, err := h.store.GetPlayer(context.Background(), pid)
			if err != nil {
				t.Fatalf("load saved profile: %v", err)
			}
			if saved.ChannelID != tc.want {
				t.Fatalf("persisted channel = %d, want %d", saved.ChannelID, tc.want)
			}
		})
	}
}

// TestRepairPlayerDataOnLoginAlignsWeaponReferences 验证武器预设与 wearer_id 脱节的三种分支
// 已穿戴武器时改写预设，空闲武器实例时补写 wearer_id，被他人占用的实例保持原状
//
// TestRepairPlayerDataOnLoginAlignsWeaponReferences covers three branches of weapon preset and wearer_id inconsistency
// A worn weapon rewrites the preset, an unclaimed instance gains a wearer, and an instance claimed by another character stays untouched
func TestRepairPlayerDataOnLoginAlignsWeaponReferences(t *testing.T) {
	const charID uint32 = DefaultStarterCharID

	t.Run("align preset to worn weapon", func(t *testing.T) {
		h := newWorldTestHarness(t)
		const pid uint32 = 30011
		roster := map[uint32]CharacterState{
			charID: {
				CharacterID: charID, InUseEquipmentPresetIndex: 0,
				EquipmentPresets: []map[string]any{{"presetIndex": uint32(0), "weapon": uint32(9001)}},
			},
		}
		bag := EquipBagState{NextID: 9002, Weapons: []WeaponState{
			{WeaponID: 1403401, InstanceID: 9002, WearerID: charID},
		}}
		h.engine.saveCharacters(pid, roster)
		h.engine.saveEquipBag(pid, bag)

		h.engine.repairPlayerDataOnLogin(pid, &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", SceneID: 2, ChannelID: 1,
		})

		got := h.engine.loadCharacters(pid)[charID]
		if weapon := activePresetWeapon(got); weapon != 9002 {
			t.Fatalf("preset weapon = %d, want 9002", weapon)
		}
		storedBag := h.engine.loadEquipBag(pid)
		if len(storedBag.Weapons) != 1 || storedBag.Weapons[0].WearerID != charID {
			t.Fatalf("equipment bag = %+v, want unchanged worn weapon", storedBag.Weapons)
		}
	})

	t.Run("fill idle weapon wearer", func(t *testing.T) {
		h := newWorldTestHarness(t)
		const pid uint32 = 30012
		roster := map[uint32]CharacterState{
			charID: {
				CharacterID: charID, InUseEquipmentPresetIndex: 0,
				EquipmentPresets: []map[string]any{{"presetIndex": uint32(0), "weapon": uint32(9003)}},
			},
		}
		bag := EquipBagState{NextID: 9003, Weapons: []WeaponState{
			{WeaponID: 1403401, InstanceID: 9003, WearerID: 0},
		}}
		h.engine.saveCharacters(pid, roster)
		h.engine.saveEquipBag(pid, bag)

		h.engine.repairPlayerDataOnLogin(pid, &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", SceneID: 2, ChannelID: 1,
		})

		storedBag := h.engine.loadEquipBag(pid)
		if len(storedBag.Weapons) != 1 || storedBag.Weapons[0].WearerID != charID {
			t.Fatalf("equipment bag = %+v, want wearer %d", storedBag.Weapons, charID)
		}
		got := h.engine.loadCharacters(pid)[charID]
		if weapon := activePresetWeapon(got); weapon != 9003 {
			t.Fatalf("preset weapon = %d, want 9003", weapon)
		}
	})

	t.Run("keep weapon worn by other character", func(t *testing.T) {
		h := newWorldTestHarness(t)
		const pid uint32 = 30013
		const otherChar uint32 = 103001
		roster := map[uint32]CharacterState{
			charID: {
				CharacterID: charID, InUseEquipmentPresetIndex: 0,
				EquipmentPresets: []map[string]any{{"presetIndex": uint32(0), "weapon": uint32(9004)}},
			},
			otherChar: {
				CharacterID: otherChar, InUseEquipmentPresetIndex: 0,
				EquipmentPresets: []map[string]any{{"presetIndex": uint32(0), "weapon": uint32(9004)}},
			},
		}
		bag := EquipBagState{NextID: 9004, Weapons: []WeaponState{
			{WeaponID: 1403401, InstanceID: 9004, WearerID: otherChar},
		}}
		h.engine.saveCharacters(pid, roster)
		h.engine.saveEquipBag(pid, bag)

		h.engine.repairPlayerDataOnLogin(pid, &store.PlayerProfile{
			PlayerID: pid, PlayerName: "example", SceneID: 2, ChannelID: 1,
		})

		storedBag := h.engine.loadEquipBag(pid)
		if len(storedBag.Weapons) != 1 || storedBag.Weapons[0].WearerID != otherChar {
			t.Fatalf("equipment bag = %+v, want other character retained", storedBag.Weapons)
		}
		got := h.engine.loadCharacters(pid)[charID]
		if weapon := activePresetWeapon(got); weapon != 9004 {
			t.Fatalf("preset weapon = %d, want 9004", weapon)
		}
	})
}

// TestBuildWorldAreaSnapshotFiltersAreasByScene 验证配置外存档区域只在其归属场景的快照中出现
//
// TestBuildWorldAreaSnapshotFiltersAreasByScene verifies out-of-config saved areas appear only in snapshots of their owning scene
func TestBuildWorldAreaSnapshotFiltersAreasByScene(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 30021
	h.engine.saveAreas(pid, map[uint32]AreaProgress{
		3001:   {Unlocked: false, Level: 2},
		2001:   {Unlocked: true, Level: 3},
		999999: {Unlocked: true, Level: 1},
	})
	peer := newWorldTestPeer(t, h, 1, pid, 2, 1)

	owners := areaSceneOwners(h.engine)
	if !owners[3001][3] || owners[3001][2] {
		t.Fatalf("area 3001 owners = %v, want scene 3 but not scene 2", owners[3001])
	}

	findArea := func(snapshot []map[string]any, areaID uint32) map[string]any {
		t.Helper()
		for _, area := range snapshot {
			if readUint32Field(area, "areaId") == areaID {
				return area
			}
		}
		return nil
	}
	snapshotFor := func(sceneID uint32) []map[string]any {
		t.Helper()
		snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, sceneID, 1, nil, nil)
		areas, _ := snapshot["areas"].([]map[string]any)
		return areas
	}

	plazaAreas := snapshotFor(2)
	if area := findArea(plazaAreas, 2001); area == nil || readUint32Field(area, "level") != 3 {
		t.Fatalf("scene 2 own saved area = %v, want level 3", area)
	}
	if area := findArea(plazaAreas, 3001); area != nil {
		t.Fatalf("scene 3 area leaked into scene 2: %v", area)
	}
	if area := findArea(plazaAreas, 999999); area != nil {
		t.Fatalf("unowned area leaked into scene 2: %v", area)
	}

	worldAreas := snapshotFor(3)
	if area := findArea(worldAreas, 3001); area == nil || area["areaState"] != "Close" || readUint32Field(area, "level") != 2 {
		t.Fatalf("scene 3 own saved area = %v, want Close/2", area)
	}
	if area := findArea(worldAreas, 2001); area != nil {
		t.Fatalf("scene 2 area leaked into scene 3: %v", area)
	}
	if area := findArea(worldAreas, 999999); area != nil {
		t.Fatalf("unowned area leaked into scene 3: %v", area)
	}
}

// TestRepairWorldExtSceneStateKeepsCrossSceneProgress 验证登录自检只删除配置不存在的编号与零值采集武器
// 场景 1001 的谜题与场景 4 的旗标属于合法跨场景进度，自检后仍在存档中
// 自检经 repairPlayerDataOnLogin 调用，确认登录入口接线生效
//
// TestRepairWorldExtSceneStateKeepsCrossSceneProgress verifies that login repair drops only IDs absent from config and zero-valued gather weapons
// The scene 1001 riddle and scene 4 flag are legal cross-scene progress and remain in the archive after repair
// The check runs through repairPlayerDataOnLogin so the login entry wiring is covered
func TestRepairWorldExtSceneStateKeepsCrossSceneProgress(t *testing.T) {
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	const pid uint32 = 30031

	st := h.engine.loadWorldExt(pid)
	st.RiddleStates[1551003] = "Finish"
	st.FlagBattleStates[4004] = "Finish"
	st.FlagBattleTimes[4004] = 2
	st.RiddleStates[999999] = "Finish"
	st.FlagBattleStates[888888] = "Finish"
	st.FlagBattleTimes[888888] = 7
	st.GatherWeapons[9001] = 1403401
	st.GatherWeapons[9002] = 0
	h.engine.saveWorldExt(pid, st)

	h.engine.repairPlayerDataOnLogin(pid, &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1, SceneID: 1, ChannelID: 1,
	})

	got := h.engine.loadWorldExt(pid)
	if got.RiddleStates[1551003] != "Finish" || got.FlagBattleStates[4004] != "Finish" || got.FlagBattleTimes[4004] != 2 {
		t.Fatalf("legal cross-scene progress was removed: %+v", got)
	}
	if _, ok := got.RiddleStates[999999]; ok {
		t.Fatalf("missing riddle 999999 was kept: %v", got.RiddleStates)
	}
	if _, ok := got.FlagBattleStates[888888]; ok {
		t.Fatalf("missing flag battle 888888 was kept: %v", got.FlagBattleStates)
	}
	if _, ok := got.FlagBattleTimes[888888]; ok {
		t.Fatalf("orphan flag battle time 888888 was kept: %v", got.FlagBattleTimes)
	}
	if got.GatherWeapons[9001] != 1403401 {
		t.Fatalf("non-zero gather weapon was removed: %v", got.GatherWeapons)
	}
	if _, ok := got.GatherWeapons[9002]; ok {
		t.Fatalf("zero gather weapon was kept: %v", got.GatherWeapons)
	}
}

// TestRepairWorldExtSceneStateSkipsConfigCleanupWithoutTables 验证空表环境下不按配置删除进度但零值采集武器仍被清理
//
// TestRepairWorldExtSceneStateSkipsConfigCleanupWithoutTables verifies that an empty table keeps config-based cleanup skipped while zero gather weapons are still removed
func TestRepairWorldExtSceneStateSkipsConfigCleanupWithoutTables(t *testing.T) {
	h := newWorldTestHarness(t)
	const pid uint32 = 30032

	st := h.engine.loadWorldExt(pid)
	st.RiddleStates[999999] = "Finish"
	st.FlagBattleStates[888888] = "Finish"
	st.GatherWeapons[9002] = 0
	h.engine.saveWorldExt(pid, st)

	h.engine.repairWorldExtSceneState(pid)

	got := h.engine.loadWorldExt(pid)
	if got.RiddleStates[999999] != "Finish" || got.FlagBattleStates[888888] != "Finish" {
		t.Fatalf("empty tables should keep saved progress: %+v", got)
	}
	if _, ok := got.GatherWeapons[9002]; ok {
		t.Fatalf("zero gather weapon was kept: %v", got.GatherWeapons)
	}
}
