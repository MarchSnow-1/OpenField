// 本文件验证场景玩家快照展示角色实际穿戴武器的配置 ID 与星级，并验证 1417/1419 修改后向同频道他人广播 1208 装备更新
// 测试沿用 net.Pipe 会话、临时 SQLite 库与 example 通用占位数据，不占用本地端口
//
// This file verifies that scene player snapshots carry the equipped weapon's config ID and star, and that 1417/1419 changes broadcast a 1208 equip update to channel peers
// It reuses net.Pipe sessions, a temporary SQLite database, and generic example fixtures without binding OS ports
package game

import (
	"testing"
)

const (
	sceneWeaponTestA uint32 = 1401101
	sceneWeaponTestB uint32 = 1401102
)

// seedSceneWeaponFixture 写入角色装备预设与武器实例，供 1016、1208 与 1417/1419 用例共用
//
// seedSceneWeaponFixture persists character equipment presets and weapon instances shared by the 1016, 1208, and 1417/1419 cases
func seedSceneWeaponFixture(t *testing.T, h *worldTestHarness, pid, charID uint32, weapons []WeaponState, presets []map[string]any, inUse uint32) {
	t.Helper()
	h.engine.invMu.Lock()
	defer h.engine.invMu.Unlock()

	ch := h.engine.defaultCharacterState(charID)
	ch.EquipmentPresets = presets
	ch.InUseEquipmentPresetIndex = inUse
	_ = h.engine.saveCharacters(pid, map[uint32]CharacterState{charID: ch})
	bag := h.engine.loadEquipBag(pid)
	bag.NextID = 200
	bag.Weapons = append([]WeaponState(nil), weapons...)
	h.engine.saveEquipBag(pid, bag)
}

// sceneChar1ForPID 从 1016 或 1208 的玩家快照中取出指定玩家的 char1
//
// sceneChar1ForPID extracts char1 of the given player from a 1016 or 1208 player snapshot
func sceneChar1ForPID(t *testing.T, player map[string]any, pid uint32) map[string]any {
	t.Helper()
	if readUint32Field(player, "player_id") != pid {
		t.Fatalf("player_id = %v want %d", player["player_id"], pid)
	}
	team, ok := player["team"].(map[string]any)
	if !ok {
		t.Fatalf("team missing: %v", player)
	}
	char1, ok := team["char1"].(map[string]any)
	if !ok {
		t.Fatalf("char1 missing: %v", team)
	}
	return char1
}

// scenePlayersFrom1016 从 1016 回包中取出 players 列表
//
// scenePlayersFrom1016 extracts the players list from a 1016 response
func scenePlayersFrom1016(t *testing.T, body map[string]any) []any {
	t.Helper()
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 data missing: %v", body)
	}
	players, ok := data["players"].([]any)
	if !ok {
		t.Fatalf("1016 players missing: %v", data)
	}
	return players
}

// assertSceneWeaponNotice 校验 1208 中指定玩家的 action 与 char1 武器配置 ID、星级
//
// assertSceneWeaponNotice checks the action and char1 weapon config ID/star of the given player inside a 1208 notice
func assertSceneWeaponNotice(t *testing.T, body map[string]any, pid uint32, action string, weaponID, weaponStar uint32) {
	t.Helper()
	entries, ok := body["data"].([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("1208 data = %v want one entry", body["data"])
	}
	entry, ok := entries[0].(map[string]any)
	if !ok || readUint32Field(entry, "player_id") != pid {
		t.Fatalf("1208 entry = %v want player %d", entries[0], pid)
	}
	actions, ok := entry["serverData"].([]any)
	if !ok || len(actions) != 1 {
		t.Fatalf("1208 serverData = %v want one action", entry["serverData"])
	}
	act, ok := actions[0].(map[string]any)
	if !ok || act["action_type"] != action {
		t.Fatalf("1208 action = %v want %s", actions[0], action)
	}
	player, ok := act["player"].(map[string]any)
	if !ok {
		t.Fatalf("1208 player missing: %v", act)
	}
	char1 := sceneChar1ForPID(t, player, pid)
	if got := readUint32Field(char1, "weaponId"); got != weaponID {
		t.Fatalf("1208 weaponId = %d want %d", got, weaponID)
	}
	if got := readUint32Field(char1, "weaponStar"); got != weaponStar {
		t.Fatalf("1208 weaponStar = %d want %d", got, weaponStar)
	}
}

// TestSceneWeaponSnapshotUsesEquippedConfig 验证 1016 与 1208 ENTER 都携带真实武器配置 ID 与星级
//
// TestSceneWeaponSnapshotUsesEquippedConfig verifies both 1016 and 1208 ENTER carry the real weapon config ID and star
func TestSceneWeaponSnapshotUsesEquippedConfig(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const actorPID uint32 = 21101
	const peerPID uint32 = 21102
	actor := newWorldTestPeer(t, h, 1, actorPID, DefaultHubSceneID, 1)
	peer := newWorldTestPeer(t, h, 2, peerPID, DefaultHubSceneID, 1)
	seedSceneWeaponFixture(t, h, actorPID, DefaultStarterCharID,
		[]WeaponState{{WeaponID: sceneWeaponTestA, InstanceID: 101, WearerID: DefaultStarterCharID, Star: 3}},
		[]map[string]any{{"presetIndex": uint32(0), "weapon": uint32(101)}}, 0)

	h.engine.enterSceneAndBroadcastAt(actor.sess, DefaultHubSceneID, 1, ScenePos{}, false, SceneRot{}, false)

	snapshot := readFrameWant(t, h, actor, 1016)
	found := false
	for _, raw := range scenePlayersFrom1016(t, snapshot) {
		player, ok := raw.(map[string]any)
		if !ok || readUint32Field(player, "player_id") != actorPID {
			continue
		}
		char1 := sceneChar1ForPID(t, player, actorPID)
		if got := readUint32Field(char1, "weaponId"); got != sceneWeaponTestA {
			t.Fatalf("1016 weaponId = %d want %d", got, sceneWeaponTestA)
		}
		if got := readUint32Field(char1, "weaponStar"); got != 3 {
			t.Fatalf("1016 weaponStar = %d want 3", got)
		}
		found = true
	}
	if !found {
		t.Fatalf("1016 players missing actor %d: %v", actorPID, snapshot)
	}

	notice := readFrameWant(t, h, peer, 1208)
	assertSceneWeaponNotice(t, notice, actorPID, "SceneActionType_ENTER", sceneWeaponTestA, 3)
}

// TestEquipUpdateBroadcastsEquippedWeapon 验证 1417 更换武器后同频道他人收到新配置 ID 与星级，且穿戴关系落库
//
// TestEquipUpdateBroadcastsEquippedWeapon verifies a 1417 weapon change sends peers the new config ID/star and persists the wearer relation
func TestEquipUpdateBroadcastsEquippedWeapon(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const actorPID uint32 = 21201
	const peerPID uint32 = 21202
	actor := newWorldTestPeer(t, h, 1, actorPID, DefaultHubSceneID, 1)
	peer := newWorldTestPeer(t, h, 2, peerPID, DefaultHubSceneID, 1)
	seedSceneWeaponFixture(t, h, actorPID, DefaultStarterCharID,
		[]WeaponState{
			{WeaponID: sceneWeaponTestA, InstanceID: 101, WearerID: DefaultStarterCharID, Star: 3},
			{WeaponID: sceneWeaponTestB, InstanceID: 102, Star: 2},
		},
		[]map[string]any{{"presetIndex": uint32(0), "weapon": uint32(101)}}, 0)

	h.engine.handleCharacterEquipUpdate(actor.sess, requestPacket(t, h, 1417, 1, map[string]any{
		"charId": DefaultStarterCharID,
		"equipmentPreset": map[string]any{
			"presetIndex": uint32(0),
			"weapon":      uint32(102),
		},
	}))
	if rsp := readFrameWant(t, h, actor, 1418); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1418 status = %v want StatusCode_OK", rsp["status"])
	}
	assertSceneWeaponNotice(t, readFrameWant(t, h, peer, 1208), actorPID, "SceneActionType_UPDATE_EQUIP", sceneWeaponTestB, 2)
	gatherNoFrame(t, actor)

	h.engine.invMu.Lock()
	bag := h.engine.loadEquipBag(actorPID)
	h.engine.invMu.Unlock()
	for _, w := range bag.Weapons {
		want := uint32(0)
		if w.InstanceID == 102 {
			want = DefaultStarterCharID
		}
		if w.WearerID != want {
			t.Fatalf("weapon %d wearer = %d want %d", w.InstanceID, w.WearerID, want)
		}
	}
}

// TestEquipPresetSwitchBroadcastsEquippedWeapon 验证 1419 切换预设后广播新武器，并把 wearer_id 切到新预设实例
//
// TestEquipPresetSwitchBroadcastsEquippedWeapon verifies a 1419 preset switch broadcasts the new weapon and moves wearer_id to the new preset instance
func TestEquipPresetSwitchBroadcastsEquippedWeapon(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const actorPID uint32 = 21301
	const peerPID uint32 = 21302
	actor := newWorldTestPeer(t, h, 1, actorPID, DefaultHubSceneID, 1)
	peer := newWorldTestPeer(t, h, 2, peerPID, DefaultHubSceneID, 1)
	seedSceneWeaponFixture(t, h, actorPID, DefaultStarterCharID,
		[]WeaponState{
			{WeaponID: sceneWeaponTestA, InstanceID: 101, WearerID: DefaultStarterCharID, Star: 3},
			{WeaponID: sceneWeaponTestB, InstanceID: 102, Star: 2},
		},
		[]map[string]any{
			{"presetIndex": uint32(0), "weapon": uint32(101)},
			{"presetIndex": uint32(1), "weapon": uint32(102)},
		}, 0)

	h.engine.handleCharacterEquipPresetSwitch(actor.sess, requestPacket(t, h, 1419, 2, map[string]any{
		"charId":      DefaultStarterCharID,
		"presetIndex": uint32(1),
	}))
	if rsp := readFrameWant(t, h, actor, 1420); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1420 status = %v want StatusCode_OK", rsp["status"])
	}
	assertSceneWeaponNotice(t, readFrameWant(t, h, peer, 1208), actorPID, "SceneActionType_UPDATE_EQUIP", sceneWeaponTestB, 2)

	h.engine.invMu.Lock()
	bag := h.engine.loadEquipBag(actorPID)
	h.engine.invMu.Unlock()
	for _, w := range bag.Weapons {
		want := uint32(0)
		if w.InstanceID == 102 {
			want = DefaultStarterCharID
		}
		if w.WearerID != want {
			t.Fatalf("weapon %d wearer = %d want %d", w.InstanceID, w.WearerID, want)
		}
	}
}

// TestEquipUpdateSkipsNonActiveCharacterBroadcast 验证更新非出战角色时只回 1418，不向同频道他人广播场景外观
//
// TestEquipUpdateSkipsNonActiveCharacterBroadcast verifies updating a non-active character replies 1418 without broadcasting a scene appearance change
func TestEquipUpdateSkipsNonActiveCharacterBroadcast(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const actorPID uint32 = 21401
	const peerPID uint32 = 21402
	const otherChar uint32 = 101002
	actor := newWorldTestPeer(t, h, 1, actorPID, DefaultHubSceneID, 1)
	peer := newWorldTestPeer(t, h, 2, peerPID, DefaultHubSceneID, 1)

	h.engine.handleCharacterEquipUpdate(actor.sess, requestPacket(t, h, 1417, 3, map[string]any{
		"charId": otherChar,
		"equipmentPreset": map[string]any{
			"presetIndex": uint32(0),
			"weapon":      uint32(0),
		},
	}))
	if rsp := readFrameWant(t, h, actor, 1418); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1418 status = %v want StatusCode_OK", rsp["status"])
	}
	gatherNoFrame(t, peer)
}
