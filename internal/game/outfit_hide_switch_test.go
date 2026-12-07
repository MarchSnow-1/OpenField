// 本文件回归 GitHub Issue #35：时装隐藏开关在默认空预设、保存预设与重登后都必须保留
// 用例复用 net.Pipe 会话、临时 SQLite 库与 example 通用占位数据，逐帧核对 1662、1650、1208、1006 与 1016
//
// This file regresses GitHub Issue #35: outfit hide toggles must survive default empty presets, preset saves, and relogin
// The cases reuse net.Pipe sessions, a temporary SQLite database, and generic example fixtures, checking 1662, 1650, 1208, 1006, and 1016 frame by frame
package game

import (
	"testing"

	"openfield/internal/netx"
	"openfield/internal/protocol"
)

const (
	// outfitHideTestActorPID 与 outfitHideTestPeerPID 是隐藏开关用例的两个 example 玩家编号
	//
	// outfitHideTestActorPID and outfitHideTestPeerPID are the two example player IDs used by the hide-toggle cases
	outfitHideTestActorPID uint32 = 21401
	outfitHideTestPeerPID  uint32 = 21402
)

// outfitHideTestPreset 构造一个不含隐藏开关的服装预设，用于验证保存时沿用槽位已有开关
//
// outfitHideTestPreset builds an outfit preset without hide toggles, used to verify a save keeps the toggles already stored in the slot
func outfitHideTestPreset(presetIndex uint32, clothes uint32) map[string]any {
	return map[string]any{
		"presetIndex": presetIndex,
		"clothes":     clothes,
		"hair":        DefaultStarterHairID,
	}
}

// outfitHideTestSeed 用给定的预设与在用槽位覆盖角色存档，空切片即模拟尚未保存过任何预设的老存档
//
// outfitHideTestSeed overwrites the character save with the given presets and active slot, where an empty slice models a save with no preset yet
func outfitHideTestSeed(t *testing.T, e *Engine, pid uint32, presets []map[string]any, active uint32) {
	t.Helper()
	e.invMu.Lock()
	defer e.invMu.Unlock()
	ch := e.defaultCharacterState(DefaultStarterCharID)
	ch.OutfitPresets = presets
	ch.InUseOutfitPresetIndex = active
	if err := e.saveCharacters(pid, map[uint32]CharacterState{ch.CharacterID: ch}); err != nil {
		t.Fatalf("seed outfit presets: %v", err)
	}
}

// outfitHideTestActivePreset 读取已落盘的在用时装预设，槽位缺失时直接失败
//
// outfitHideTestActivePreset reads the persisted active outfit preset and fails when the slot is missing
func outfitHideTestActivePreset(t *testing.T, e *Engine, pid uint32) map[string]any {
	t.Helper()
	e.invMu.Lock()
	defer e.invMu.Unlock()
	ch, ok := e.loadCharacters(pid)[DefaultStarterCharID]
	if !ok {
		t.Fatalf("starter character missing from roster of player %d", pid)
	}
	i := findOutfitPresetIndex(ch.OutfitPresets, ch.InUseOutfitPresetIndex)
	if i < 0 {
		t.Fatalf("active outfit preset %d missing after save: %v", ch.InUseOutfitPresetIndex, ch.OutfitPresets)
	}
	return ch.OutfitPresets[i]
}

// outfitHideTestBool 读取隐藏开关的布尔值，字段缺失按 false 处理，非布尔值直接失败
// protojson 不会输出取值为 false 的 bool 字段，因此缺失与显式 false 在此统一按 false 断言
//
// outfitHideTestBool reads a hide-toggle boolean, treating a missing field as false and failing on non-boolean values
// protojson omits bool fields whose value is false, so a missing field and an explicit false are both asserted as false here
func outfitHideTestBool(t *testing.T, where string, hide map[string]any, key string) bool {
	t.Helper()
	v, ok := hide[key]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		t.Fatalf("%s %s = %T %v, want bool", where, key, v, v)
	}
	return b
}

// outfitHideTestWant 断言给定位置隐藏开关的 hideBraid 与 hideOrn
//
// outfitHideTestWant asserts hideBraid and hideOrn of the hide toggles found at the given location
func outfitHideTestWant(t *testing.T, where string, hide map[string]any, wantBraid, wantOrn bool) {
	t.Helper()
	if got := outfitHideTestBool(t, where, hide, "hideBraid"); got != wantBraid {
		t.Fatalf("%s hideBraid = %v, want %v (hide=%v)", where, got, wantBraid, hide)
	}
	if got := outfitHideTestBool(t, where, hide, "hideOrn"); got != wantOrn {
		t.Fatalf("%s hideOrn = %v, want %v (hide=%v)", where, got, wantOrn, hide)
	}
}

// outfitHideTestPresetOf 从预设映射中取出隐藏开关，兼容只写入 hideInfo 的历史形态
//
// outfitHideTestPresetOf extracts the hide toggles from a preset map, accepting the legacy hideInfo-only shape
func outfitHideTestPresetOf(t *testing.T, where string, preset map[string]any) map[string]any {
	t.Helper()
	if hide, ok := preset["outfitHideInfo"].(map[string]any); ok {
		return hide
	}
	if hide, ok := preset["hideInfo"].(map[string]any); ok {
		return hide
	}
	t.Fatalf("%s carries no outfitHideInfo: %v", where, preset)
	return nil
}

// outfitHideTestFrameOf 从 1650 快照中取出指定角色的指定槽位预设
//
// outfitHideTestFrameOf extracts the given slot of the given character from a 1650 snapshot
func outfitHideTestFrameOf(t *testing.T, body map[string]any, charID, presetIndex uint32) map[string]any {
	t.Helper()
	chars, ok := body["chars"].([]any)
	if !ok || len(chars) == 0 {
		t.Fatalf("1650 chars missing: %v", body)
	}
	for _, raw := range chars {
		char, ok := raw.(map[string]any)
		if !ok || readUint32Field(char, "characterId") != charID {
			continue
		}
		presets, ok := char["outfitPresets"].([]any)
		if !ok {
			t.Fatalf("1650 outfitPresets missing: %v", char)
		}
		for _, rawPreset := range presets {
			preset, ok := rawPreset.(map[string]any)
			if ok && readUint32Field(preset, "presetIndex") == presetIndex {
				return preset
			}
		}
		t.Fatalf("1650 preset %d missing for character %d: %v", presetIndex, charID, presets)
	}
	t.Fatalf("1650 character %d missing: %v", charID, chars)
	return nil
}

// outfitHideTestScenePreset 从 1016 或 1208 的玩家快照中取出场景时装预设
//
// outfitHideTestScenePreset extracts the scene outfit preset from a 1016 or 1208 player snapshot
func outfitHideTestScenePreset(t *testing.T, where string, player map[string]any) map[string]any {
	t.Helper()
	team, ok := player["team"].(map[string]any)
	if !ok {
		t.Fatalf("%s team missing: %v", where, player)
	}
	char1, ok := team["char1"].(map[string]any)
	if !ok {
		t.Fatalf("%s char1 missing: %v", where, team)
	}
	preset, ok := char1["outfitPreset"].(map[string]any)
	if !ok {
		t.Fatalf("%s outfitPreset missing: %v", where, char1)
	}
	return preset
}

// outfitHideTest1016Preset 从 1016 全量快照中取出指定玩家的场景时装预设
//
// outfitHideTest1016Preset extracts the scene outfit preset of the given player from a 1016 snapshot
func outfitHideTest1016Preset(t *testing.T, body map[string]any, pid uint32) map[string]any {
	t.Helper()
	for _, raw := range scenePlayersFrom1016(t, body) {
		player, ok := raw.(map[string]any)
		if !ok || readUint32Field(player, "player_id") != pid {
			continue
		}
		return outfitHideTestScenePreset(t, "1016", player)
	}
	t.Fatalf("1016 players missing %d: %v", pid, body)
	return nil
}

// outfitHideTest1208Preset 从 1208 广播中取出指定玩家动作携带的场景时装预设
//
// outfitHideTest1208Preset extracts the scene outfit preset of the given player action from a 1208 broadcast
func outfitHideTest1208Preset(t *testing.T, body map[string]any, pid uint32, action string) map[string]any {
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
	return outfitHideTestScenePreset(t, "1208", player)
}

// outfitHideTestSendHideSwitch 调用 1661 处理器并返回 1662 回包与随后的 1650 快照
//
// outfitHideTestSendHideSwitch invokes the 1661 handler and returns its 1662 reply plus the following 1650 snapshot
func outfitHideTestSendHideSwitch(t *testing.T, h *worldTestHarness, p *worldTestPeer, hideInfo map[string]any) (map[string]any, map[string]any) {
	t.Helper()
	body := map[string]any{"charId": DefaultStarterCharID}
	if hideInfo != nil {
		body["hideInfo"] = hideInfo
	}
	h.engine.handleOutfitHideSwitch(p.sess, requestPacket(t, h, 1661, 1, body))
	rsp := readFrameWant(t, h, p, 1662)
	notice := readFrameWant(t, h, p, 1650)
	if got := rsp["status"]; got != "StatusCode_OK" {
		t.Fatalf("1662 status = %v want StatusCode_OK", got)
	}
	return rsp, notice
}

// outfitHideTestReadLoginBurst 读取一次登录突发直到 1016 场景快照，返回 1006 主数据与 1016 快照
// 以 1016 作为结束边界，避免读超时被误判成快照缺字段
//
// outfitHideTestReadLoginBurst reads one login burst through the 1016 scene snapshot, returning the 1006 main data and the 1016 snapshot
// The 1016 frame bounds the burst so a read timeout cannot be mistaken for a missing snapshot field
func outfitHideTestReadLoginBurst(t *testing.T, h *worldTestHarness, p *worldTestPeer) (map[string]any, map[string]any) {
	t.Helper()
	var mainData, sceneData map[string]any
	for i := 0; i < 200; i++ {
		msgID, body := readFrame(t, h, p)
		switch msgID {
		case 1006:
			mainData = body
		case 1016:
			sceneData = body
		}
		if sceneData != nil {
			break
		}
	}
	if mainData == nil {
		t.Fatal("1006 main data not received in login burst")
	}
	if sceneData == nil {
		t.Fatal("1016 scene snapshot not received in login burst")
	}
	return mainData, sceneData
}

// TestOutfitHideSwitchPersistsWithoutSavedPreset 验证默认空预设与缺失在用槽位下 1661 仍能落盘、回包并广播
//
// TestOutfitHideSwitchPersistsWithoutSavedPreset verifies 1661 still persists, replies, and broadcasts when no preset is saved yet or the active slot is missing
func TestOutfitHideSwitchPersistsWithoutSavedPreset(t *testing.T) {
	cases := []struct {
		name    string
		presets []map[string]any
		active  uint32
	}{
		{"empty preset list", nil, 0},
		{"active slot missing", []map[string]any{outfitHideTestPreset(0, DefaultStarterClothesID)}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newWorldTestHarness(t)
			actor := newWorldTestPeer(t, h, 1, outfitHideTestActorPID, DefaultHubSceneID, 1)
			peer := newWorldTestPeer(t, h, 2, outfitHideTestPeerPID, DefaultHubSceneID, 1)
			outfitHideTestSeed(t, h.engine, outfitHideTestActorPID, c.presets, c.active)

			rsp, notice := outfitHideTestSendHideSwitch(t, h, actor, map[string]any{"hideBraid": true})

			// 1662 回包按请求值返回，客户端据此确认开关已生效
			//
			// The 1662 reply echoes the requested toggles so the client confirms the switch took effect
			hide, ok := rsp["hideInfo"].(map[string]any)
			if !ok {
				t.Fatalf("1662 hideInfo missing: %v", rsp)
			}
			outfitHideTestWant(t, "1662", hide, true, false)

			// 落盘值必须包含两个显式布尔字段，缺失在用槽位时按实际生效外观补出该槽
			//
			// The persisted value must carry both explicit booleans, creating the active slot from the appearance in effect when it was missing
			persisted := outfitHideTestActivePreset(t, h.engine, outfitHideTestActorPID)
			outfitHideTestWant(t, "persisted outfitHideInfo", outfitHideTestPresetOf(t, "persisted preset", persisted), true, false)
			if got := readUint32Field(persisted, "presetIndex"); got != c.active {
				t.Fatalf("persisted presetIndex = %d want %d", got, c.active)
			}

			// 1650 快照按整槽覆盖下发，双马尾隐藏标记必须随在用槽位一起回到客户端
			//
			// The 1650 snapshot overwrites whole slots, so the pigtail-hide marker must come back with the active slot
			noticePreset := outfitHideTestFrameOf(t, notice, DefaultStarterCharID, c.active)
			outfitHideTestWant(t, "1650", outfitHideTestPresetOf(t, "1650 preset", noticePreset), true, false)

			// 同频道他人收到 UPDATE_FASHION，场景中的角色外观随之更新
			//
			// Channel peers receive UPDATE_FASHION so the character appearance updates in the scene
			notice1208 := readFrameWant(t, h, peer, 1208)
			scenePreset := outfitHideTest1208Preset(t, notice1208, outfitHideTestActorPID, "SceneActionType_UPDATE_FASHION")
			outfitHideTestWant(t, "1208", outfitHideTestPresetOf(t, "1208 outfitPreset", scenePreset), true, false)
		})
	}
}

// TestOutfitPresetSaveKeepsExistingHideInfo 验证 1657 未携带 outfitHideInfo 时保留槽位已有开关，携带时以请求值为准
//
// TestOutfitPresetSaveKeepsExistingHideInfo verifies 1657 keeps the slot's hide toggles when the request carries none and takes the request value when it does
func TestOutfitPresetSaveKeepsExistingHideInfo(t *testing.T) {
	h := newWorldTestHarness(t)
	actor := newWorldTestPeer(t, h, 1, outfitHideTestActorPID, DefaultHubSceneID, 1)
	peer := newWorldTestPeer(t, h, 2, outfitHideTestPeerPID, DefaultHubSceneID, 1)
	outfitHideTestSeed(t, h.engine, outfitHideTestActorPID, nil, 0)

	if _, notice := outfitHideTestSendHideSwitch(t, h, actor, map[string]any{"hideBraid": true}); notice == nil {
		t.Fatal("1650 snapshot missing after 1661")
	}

	// 换装保存请求只携带服装与发型，不带隐藏开关，落盘时该槽的 hideBraid 必须保持 true
	//
	// The outfit save carries only clothes and hair without hide toggles, so the slot's hideBraid must stay true when persisted
	const newClothes uint32 = 1401101
	h.engine.handleOutfitPresetUpdate(actor.sess, requestPacket(t, h, 1657, 2, map[string]any{
		"charId": DefaultStarterCharID,
		"preset": outfitHideTestPreset(0, newClothes),
	}))
	rsp := readFrameWant(t, h, actor, 1658)
	if got := rsp["status"]; got != "StatusCode_OK" {
		t.Fatalf("1658 status = %v want StatusCode_OK", got)
	}
	// 1658 回包携带合并后的槽位，因此隐藏开关与本次提交的服装同时可见
	//
	// The 1658 reply carries the merged slot, so the hide toggles and the submitted clothes are visible together
	rspPreset, ok := rsp["preset"].(map[string]any)
	if !ok {
		t.Fatalf("1658 preset missing: %v", rsp)
	}
	if got := readUint32Field(rspPreset, "clothes"); got != newClothes {
		t.Fatalf("1658 clothes = %d want %d", got, newClothes)
	}
	outfitHideTestWant(t, "1658", outfitHideTestPresetOf(t, "1658 preset", rspPreset), true, false)

	persisted := outfitHideTestActivePreset(t, h.engine, outfitHideTestActorPID)
	if got := readUint32Field(persisted, "clothes"); got != newClothes {
		t.Fatalf("persisted clothes = %d want %d", got, newClothes)
	}
	outfitHideTestWant(t, "persisted outfitHideInfo", outfitHideTestPresetOf(t, "persisted preset", persisted), true, false)

	notice := readFrameWant(t, h, actor, 1650)
	noticePreset := outfitHideTestFrameOf(t, notice, DefaultStarterCharID, 0)
	outfitHideTestWant(t, "1650", outfitHideTestPresetOf(t, "1650 preset", noticePreset), true, false)

	// 保存预设后紧随 1208 换装广播，双马尾隐藏标记不能因整槽替换而丢失
	//
	// The outfit save broadcasts 1208 right after, and the pigtail-hide marker must not be lost by the slot replacement
	notice1208 := readFrameWant(t, h, peer, 1208)
	scenePreset := outfitHideTest1208Preset(t, notice1208, outfitHideTestActorPID, "SceneActionType_UPDATE_FASHION")
	outfitHideTestWant(t, "1208", outfitHideTestPresetOf(t, "1208 outfitPreset", scenePreset), true, false)

	// 请求显式携带 outfitHideInfo 时以请求值为准，允许客户端在保存预设时同时关闭隐藏开关
	//
	// A request carrying outfitHideInfo takes precedence, letting the client switch the toggles off while saving a preset
	h.engine.handleOutfitPresetUpdate(actor.sess, requestPacket(t, h, 1657, 3, map[string]any{
		"charId": DefaultStarterCharID,
		"preset": map[string]any{
			"presetIndex":    uint32(0),
			"clothes":        newClothes,
			"hair":           DefaultStarterHairID,
			"outfitHideInfo": map[string]any{"hideBraid": false, "hideOrn": true},
		},
	}))
	if got := readFrameWant(t, h, actor, 1658)["status"]; got != "StatusCode_OK" {
		t.Fatalf("1658 status = %v want StatusCode_OK", got)
	}
	persisted = outfitHideTestActivePreset(t, h.engine, outfitHideTestActorPID)
	outfitHideTestWant(t, "persisted outfitHideInfo", outfitHideTestPresetOf(t, "persisted preset", persisted), false, true)
	if got := outfitHideTestBool(t, "1650", outfitHideTestPresetOf(t, "1650 preset",
		outfitHideTestFrameOf(t, readFrameWant(t, h, actor, 1650), DefaultStarterCharID, 0)), "hideOrn"); !got {
		t.Fatalf("1650 hideOrn should be true after explicit save")
	}
	_ = readFrameWant(t, h, peer, 1208)
}

// TestOutfitHideSurvivesReloginAndSceneSync 验证隐藏开关经重登 1006 与进场 1016 保留，并可由再次 1661 恢复
//
// TestOutfitHideSurvivesReloginAndSceneSync verifies the hide toggle survives relogin 1006 and scene entry 1016, and can be restored by a later 1661
func TestOutfitHideSurvivesReloginAndSceneSync(t *testing.T) {
	h := newWorldTestHarness(t)
	actor := newWorldTestPeer(t, h, 1, outfitHideTestActorPID, DefaultHubSceneID, 1)
	outfitHideTestSeed(t, h.engine, outfitHideTestActorPID, nil, 0)

	// 先在一次登录流程里隐藏双马尾，模拟玩家在客户端切换开关
	//
	// Hide the pigtails in one login session first, modelling the player flipping the switch in the client
	_, notice := outfitHideTestSendHideSwitch(t, h, actor, map[string]any{"hideBraid": true})
	outfitHideTestWant(t, "1650", outfitHideTestPresetOf(t, "1650 preset",
		outfitHideTestFrameOf(t, notice, DefaultStarterCharID, 0)), true, false)

	// 重登时 1006 的完整角色列表与紧随的 1016 场景快照都必须携带 hideBraid true
	//
	// On relogin the full 1006 roster and the 1016 scene snapshot that follows must both carry hideBraid true
	h.engine.handlePlayerMainData(actor.sess, netx.Packet{Head: protocol.PacketHead{MsgID: 1005, PacketID: 4}})
	mainData, sceneData := outfitHideTestReadLoginBurst(t, h, actor)

	chars, ok := mainData["characters"].([]any)
	if !ok || len(chars) == 0 {
		t.Fatalf("1006 characters missing: %v", mainData)
	}
	found := false
	for _, raw := range chars {
		char, ok := raw.(map[string]any)
		if !ok || readUint32Field(char, "characterId") != DefaultStarterCharID {
			continue
		}
		presets, ok := char["outfitPresets"].([]any)
		if !ok {
			t.Fatalf("1006 outfitPresets missing: %v", char)
		}
		for _, rawPreset := range presets {
			preset, ok := rawPreset.(map[string]any)
			if !ok || readUint32Field(preset, "presetIndex") != 0 {
				continue
			}
			outfitHideTestWant(t, "1006", outfitHideTestPresetOf(t, "1006 preset", preset), true, false)
			found = true
		}
	}
	if !found {
		t.Fatalf("1006 starter character preset 0 missing: %v", chars)
	}
	outfitHideTestWant(t, "1016", outfitHideTestPresetOf(t, "1016 outfitPreset",
		outfitHideTest1016Preset(t, sceneData, outfitHideTestActorPID)), true, false)

	// 再次调用 1661 关闭隐藏开关后，落盘值、回包与 1650 都应恢复为不隐藏
	//
	// Calling 1661 again with the toggle off restores the persisted value, the reply, and the 1650 snapshot to no hiding
	rsp, notice := outfitHideTestSendHideSwitch(t, h, actor, map[string]any{"hideBraid": false})
	hide, ok := rsp["hideInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1662 hideInfo missing: %v", rsp)
	}
	outfitHideTestWant(t, "1662", hide, false, false)
	outfitHideTestWant(t, "persisted outfitHideInfo",
		outfitHideTestPresetOf(t, "persisted preset", outfitHideTestActivePreset(t, h.engine, outfitHideTestActorPID)), false, false)
	outfitHideTestWant(t, "1650", outfitHideTestPresetOf(t, "1650 preset",
		outfitHideTestFrameOf(t, notice, DefaultStarterCharID, 0)), false, false)

	// 场景同步同样回落为不隐藏，客户端据此恢复双马尾
	//
	// Scene sync falls back to no hiding as well, letting the client restore the pigtails
	h.engine.enterSceneAndBroadcastAt(actor.sess, DefaultHubSceneID, 1, ScenePos{}, false, SceneRot{}, false)
	sceneSnapshot := readFrameWant(t, h, actor, 1016)
	outfitHideTestWant(t, "1016", outfitHideTestPresetOf(t, "1016 outfitPreset",
		outfitHideTest1016Preset(t, sceneSnapshot, outfitHideTestActorPID)), false, false)
}

// TestOutfitHideSwitchNormalizesMissingHideInfo 验证 1661 缺少 hideInfo 时按两个开关均为 false 落盘并回包
//
// TestOutfitHideSwitchNormalizesMissingHideInfo verifies 1661 with no hideInfo persists and replies with both toggles off
func TestOutfitHideSwitchNormalizesMissingHideInfo(t *testing.T) {
	h := newWorldTestHarness(t)
	actor := newWorldTestPeer(t, h, 1, outfitHideTestActorPID, DefaultHubSceneID, 1)
	outfitHideTestSeed(t, h.engine, outfitHideTestActorPID, nil, 0)

	// 先打开两个开关，再用不带 hideInfo 的请求覆盖，确认缺失字段被规范化为 false 而不是被忽略
	//
	// Turn both toggles on first, then overwrite with a request without hideInfo to confirm missing fields normalize to false instead of being ignored
	if _, notice := outfitHideTestSendHideSwitch(t, h, actor, map[string]any{"hideBraid": true, "hideOrn": true}); notice == nil {
		t.Fatal("1650 snapshot missing after 1661")
	}
	rsp, notice := outfitHideTestSendHideSwitch(t, h, actor, nil)
	hide, ok := rsp["hideInfo"].(map[string]any)
	if !ok {
		t.Fatalf("1662 hideInfo missing: %v", rsp)
	}
	outfitHideTestWant(t, "1662", hide, false, false)
	outfitHideTestWant(t, "persisted outfitHideInfo",
		outfitHideTestPresetOf(t, "persisted preset", outfitHideTestActivePreset(t, h.engine, outfitHideTestActorPID)), false, false)
	outfitHideTestWant(t, "1650", outfitHideTestPresetOf(t, "1650 preset",
		outfitHideTestFrameOf(t, notice, DefaultStarterCharID, 0)), false, false)
}
