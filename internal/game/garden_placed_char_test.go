// 本文件对花园入驻角色的完整外观快照做协议级回归测试
// 测试重点为 2628 通知与 1016 场景快照中的 ScenePlacedCharacter.outfitPreset，使用通用 example 占位数据
//
// This file runs protocol-level regression tests for the full appearance of garden placed characters
// It checks ScenePlacedCharacter.outfitPreset in both the 2628 notice and the 1016 snapshot using generic example fixtures
package game

import (
	"context"
	"strconv"
	"testing"

	"openfield/internal/store"
)

// TestGardenPlaceCharacterNoticeCarriesFullOutfit 验证 2628 通知携带角色外观、家具实例与座位
//
// TestGardenPlaceCharacterNoticeCarriesFullOutfit verifies the 2628 notice carries the outfit, furniture instance, and seat
func TestGardenPlaceCharacterNoticeCarriesFullOutfit(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const charID uint32 = 103002
	const clothes uint32 = 4011023
	const hair uint32 = 4201042
	const hat uint32 = 4012011
	roster := map[uint32]CharacterState{
		charID: {
			CharacterID:            charID,
			InUseOutfitPresetIndex: 0,
			OutfitPresets: []map[string]any{
				{
					"presetIndex":    uint32(0),
					"clothes":        clothes,
					"hair":           hair,
					"hat":            hat,
					"outfitHideInfo": map[string]any{},
				},
			},
			Skills: map[uint32]uint32{},
		},
	}
	if err := h.engine.saveCharacters(pid, roster); err != nil {
		t.Fatalf("save example roster: %v", err)
	}

	req := requestPacket(t, h, 2625, 997, map[string]any{
		"character_id": charID,
		"furniture_id": "-1011",
		"seat_id":      int32(2),
	})
	h.engine.OnPacket(peer.sess, req)

	rsp := readFrameWant(t, h, peer, 2626)
	if got := r4GardenStatus(rsp); got != "StatusCode_OK" {
		t.Fatalf("2626 status = %q body=%v", got, rsp)
	}
	if got := gardenPlacedUint32(t, rsp["character_id"]); got != charID {
		t.Fatalf("2626 character_id = %d, want %d", got, charID)
	}
	if got, _ := rsp["furniture_id"].(string); got != "-1011" {
		t.Fatalf("2626 furniture_id = %v, want -1011", rsp["furniture_id"])
	}

	notice := readFrameWant(t, h, peer, 2628)
	if got := r4GardenStatus(notice); got != "StatusCode_OK" {
		t.Fatalf("2628 status = %q body=%v", got, notice)
	}
	placed, ok := notice["character"].(map[string]any)
	if !ok {
		t.Fatalf("2628 must carry a complete character, body=%v", notice)
	}
	if got := gardenPlacedUint32(t, placed["character_id"]); got != charID {
		t.Fatalf("2628 character_id = %v, want %d", placed["character_id"], charID)
	}
	if got, _ := placed["furniture_id"].(string); got != "-1011" {
		t.Fatalf("2628 furniture_id = %v, want -1011", placed["furniture_id"])
	}
	if got := gardenPlacedUint32(t, placed["seat_id"]); got != 2 {
		t.Fatalf("2628 seat_id = %v, want 2", placed["seat_id"])
	}
	assertGardenPlacedOutfit(t, placed, clothes, hair, hat)

	st := h.engine.loadGarden(pid)
	if !st.PlacedChars[charID] {
		t.Fatalf("placed_chars must keep character %d: %v", charID, st.PlacedChars)
	}
	rec, ok := st.PlacedCharDetails[charID]
	if !ok || rec.FurnitureID != -1011 || rec.SeatID != 2 || rec.PlacerPID != pid {
		t.Fatalf("placed character record = %+v (found=%v), want the request seat", rec, ok)
	}
}

// TestGardenPlacedCharacterRemoveClearsRecord 验证召回通知只带 remove_character_id 并清理坐席记录
//
// TestGardenPlacedCharacterRemoveClearsRecord verifies a recall notice only carries remove_character_id and clears the seat record
func TestGardenPlacedCharacterRemoveClearsRecord(t *testing.T) {
	t.Parallel()
	h, peer, pid := r4NewGardenPeer(t)
	const charID uint32 = 103003
	h.engine.saveGarden(pid, GardenState{
		IsOpen:            true,
		Schemes:           make(map[uint32]GardenScheme),
		PlacedChars:       map[uint32]bool{charID: true},
		PlacedCharDetails: map[uint32]GardenPlacedCharacter{charID: {CharacterID: charID, FurnitureID: -1011, SeatID: 2, PlacerPID: pid}},
	})

	h.engine.OnPacket(peer.sess, requestPacket(t, h, 2625, 998, map[string]any{
		"character_id": charID,
		"is_remove":    true,
	}))
	readFrameWant(t, h, peer, 2626)
	notice := readFrameWant(t, h, peer, 2628)
	if got := gardenPlacedUint32(t, notice["remove_character_id"]); got != charID {
		t.Fatalf("2628 remove_character_id = %v, want %d", notice["remove_character_id"], charID)
	}
	if _, ok := notice["character"]; ok {
		t.Fatalf("recall notice must not carry a character: %v", notice)
	}
	st := h.engine.loadGarden(pid)
	if st.PlacedChars[charID] {
		t.Fatalf("placed_chars must drop character %d", charID)
	}
	if _, ok := st.PlacedCharDetails[charID]; ok {
		t.Fatalf("placed character record must be cleared: %v", st.PlacedCharDetails)
	}
}

// TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat 验证 1016 快照按房主下发完整入驻角色，并兼容旧存档
//
// TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat verifies the 1016 snapshot carries full placed characters from the owner and stays compatible with legacy saves
func TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const ownerPID uint32 = 1000003
	const viewerPID uint32 = 10001
	const fullCharID uint32 = 103002
	const legacyCharID uint32 = 103003
	if err := h.store.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: ownerPID, PlayerName: "example", SceneID: DefaultHubSceneID, ChannelID: ownerPID,
	}); err != nil {
		t.Fatalf("save example owner: %v", err)
	}
	h.engine.saveGarden(ownerPID, GardenState{
		IsOpen:      true,
		Schemes:     make(map[uint32]GardenScheme),
		PlacedChars: map[uint32]bool{fullCharID: true, legacyCharID: true},
		PlacedCharDetails: map[uint32]GardenPlacedCharacter{
			fullCharID: {CharacterID: fullCharID, FurnitureID: -1011, SeatID: 2, PlacerPID: ownerPID},
		},
	})

	viewer := newWorldTestPeer(t, h, 1, viewerPID, DefaultHubSceneID, ownerPID)
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, viewer.sess, DefaultHubSceneID, ownerPID, nil, nil)
	placed, ok := snapshot["placedCharacters"].([]map[string]any)
	if !ok || len(placed) != 2 {
		t.Fatalf("1016 placedCharacters = %v, want two owner entries", snapshot["placedCharacters"])
	}
	byID := make(map[uint32]map[string]any, len(placed))
	for _, entry := range placed {
		byID[gardenPlacedUint32(t, entry["character_id"])] = entry
	}
	full, ok := byID[fullCharID]
	if !ok {
		t.Fatalf("1016 placedCharacters missed character %d: %v", fullCharID, placed)
	}
	if got, _ := full["furniture_id"].(string); got != "-1011" {
		t.Fatalf("1016 furniture_id = %v, want -1011", full["furniture_id"])
	}
	if got := gardenPlacedUint32(t, full["seat_id"]); got != 2 {
		t.Fatalf("1016 seat_id = %v, want 2", full["seat_id"])
	}
	assertGardenPlacedOutfit(t, full, DefaultStarterClothesID, DefaultStarterHairID, 0)
	legacy, ok := byID[legacyCharID]
	if !ok {
		t.Fatalf("1016 placedCharacters missed legacy character %d: %v", legacyCharID, placed)
	}
	assertGardenPlacedOutfit(t, legacy, DefaultStarterClothesID, DefaultStarterHairID, 0)

	// 通过权威 descriptor 再走一次编解码，确认 outfitPreset 等字段不会在组包时被丢弃
	// Encode and decode through the authoritative descriptor to confirm outfitPreset survives packaging
	joined := assertCollectionRoundTrip(t, h, 1016, map[string]any{"status": "StatusCode_OK", "data": snapshot})
	data, ok := joined["data"].(map[string]any)
	if !ok {
		t.Fatalf("1016 round trip lost data: %v", joined)
	}
	decodedPlaced, ok := data["placedCharacters"].([]any)
	if !ok || len(decodedPlaced) != 2 {
		t.Fatalf("1016 round trip lost placedCharacters: %v", data["placedCharacters"])
	}
	decoded, ok := decodedPlaced[0].(map[string]any)["outfitPreset"].(map[string]any)
	if !ok {
		t.Fatalf("1016 round trip lost outfitPreset: %v", decodedPlaced[0])
	}
	if got := gardenPlacedUint32(t, decoded["hair"]); got == 0 {
		t.Fatalf("1016 round trip dropped hair: %v", decoded)
	}
	if got := gardenPlacedUint32(t, decoded["clothes"]); got == 0 {
		t.Fatalf("1016 round trip dropped clothes: %v", decoded)
	}
}

// gardenPlacedUint32 把快照原始值与 protojson 解码值统一转换为 uint32
//
// gardenPlacedUint32 converts both raw snapshot values and decoded protojson values to uint32
func gardenPlacedUint32(t *testing.T, v any) uint32 {
	t.Helper()
	switch x := v.(type) {
	case uint32:
		return x
	case int32:
		return uint32(x)
	case int64:
		return uint32(x)
	case float64:
		return uint32(x)
	case string:
		n, err := strconv.ParseUint(x, 10, 32)
		if err != nil {
			t.Fatalf("parse uint32 %q: %v", x, err)
		}
		return uint32(n)
	default:
		t.Fatalf("unexpected uint32 value %T %v", v, v)
		return 0
	}
}

// assertGardenPlacedOutfit 校验 ScenePlacedCharacter.outfitPreset 的关键外观字段
//
// assertGardenPlacedOutfit checks the key appearance fields of ScenePlacedCharacter.outfitPreset
func assertGardenPlacedOutfit(t *testing.T, placed map[string]any, clothes, hair, hat uint32) {
	t.Helper()
	outfit, ok := placed["outfitPreset"].(map[string]any)
	if !ok {
		t.Fatalf("placed character must carry outfitPreset: %v", placed)
	}
	if got := gardenPlacedUint32(t, outfit["clothes"]); got != clothes {
		t.Fatalf("outfitPreset clothes = %d, want %d", got, clothes)
	}
	if got := gardenPlacedUint32(t, outfit["hair"]); got != hair {
		t.Fatalf("outfitPreset hair = %d, want %d", got, hair)
	}
	if _, ok := outfit["hideInfo"].(map[string]any); !ok {
		t.Fatalf("outfitPreset must carry hideInfo: %v", outfit)
	}
	if hat != 0 {
		if got := gardenPlacedUint32(t, outfit["hat"]); got != hat {
			t.Fatalf("outfitPreset hat = %d, want %d", got, hat)
		}
	}
}
