// 本文件验证 1955 切换采集工具后会向同频道他人广播 1208 装备更新并在角色快照中携带 gatherWeapon
// 测试沿用大世界交互用例的 net.Pipe 会话与通用 example 占位数据，不占用本地端口
//
// This file verifies that a 1955 gather tool switch broadcasts a 1208 equip update with gatherWeapon in the player snapshot to channel peers
// It reuses the net.Pipe sessions and generic example fixtures from the world interaction tests without binding OS ports
package game

import (
	"io"
	"testing"
	"time"
)

// gatherNoFrame 断言连接上短时间内没有服务端帧，用于确认本人或未涉及的会话不会收到 1208
//
// gatherNoFrame asserts that no server frame arrives within a short window, confirming the actor or an unrelated session receives no 1208
func gatherNoFrame(t *testing.T, p *worldTestPeer) {
	t.Helper()
	_ = p.client.SetReadDeadline(time.Now().Add(120 * time.Millisecond))
	var head [1]byte
	if _, err := io.ReadFull(p.reader, head[:]); err == nil {
		t.Fatal("unexpected server frame on a session that should receive no broadcast")
	}
}

// TestGatherWeaponSwitchBroadcastsSceneEquipUpdate 验证切换捕虫网后 1956 正常返回，同频道他人收到带 gatherWeapon 的 1208 装备更新
//
// TestGatherWeaponSwitchBroadcastsSceneEquipUpdate verifies that switching to the insect net replies 1956 and sends channel peers a 1208 equip update carrying gatherWeapon
func TestGatherWeaponSwitchBroadcastsSceneEquipUpdate(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const actorPID uint32 = 20201
	const peerPID uint32 = 20202
	const netInstanceID uint32 = 8001
	actor := newWorldTestPeer(t, h, 1, actorPID, DefaultHubSceneID, 1)
	peer := newWorldTestPeer(t, h, 2, peerPID, DefaultHubSceneID, 1)

	h.engine.handleCharacterGatherWeaponUpdate(actor.sess, requestPacket(t, h, 1955, 1, map[string]any{
		"character_id": DefaultStarterCharID,
		"weapon_id":    netInstanceID,
	}))

	rsp := readFrameWant(t, h, actor, 1956)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("1956 status = %v want StatusCode_OK", rsp["status"])
	}

	notice := readFrameWant(t, h, peer, 1208)
	if notice["status"] != "StatusCode_OK" {
		t.Fatalf("1208 status = %v want StatusCode_OK", notice["status"])
	}
	entries, ok := notice["data"].([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("1208 data = %v want one entry", notice["data"])
	}
	entry, ok := entries[0].(map[string]any)
	if !ok || entry["player_id"] != float64(actorPID) {
		t.Fatalf("1208 entry = %v want actor %d", entries[0], actorPID)
	}
	serverData, ok := entry["serverData"].([]any)
	if !ok || len(serverData) == 0 {
		t.Fatalf("1208 serverData = %v want one action", entry["serverData"])
	}
	action, ok := serverData[0].(map[string]any)
	if !ok || action["action_type"] != "SceneActionType_UPDATE_EQUIP" {
		t.Fatalf("1208 action = %v want SceneActionType_UPDATE_EQUIP", serverData[0])
	}
	player, ok := action["player"].(map[string]any)
	if !ok {
		t.Fatalf("1208 player missing: %v", action)
	}
	team, ok := player["team"].(map[string]any)
	if !ok {
		t.Fatalf("1208 team missing: %v", player)
	}
	char1, ok := team["char1"].(map[string]any)
	if !ok {
		t.Fatalf("1208 char1 missing: %v", team)
	}
	if char1["char_id"] != float64(DefaultStarterCharID) {
		t.Fatalf("1208 char_id = %v want %d", char1["char_id"], DefaultStarterCharID)
	}
	if char1["gatherWeapon"] != float64(netInstanceID) {
		t.Fatalf("1208 gatherWeapon = %v want %d", char1["gatherWeapon"], netInstanceID)
	}
	gatherNoFrame(t, actor)

	h.engine.invMu.Lock()
	st := h.engine.loadWorldExt(actorPID)
	stored := st.GatherWeapons[DefaultStarterCharID]
	h.engine.invMu.Unlock()
	if stored != netInstanceID {
		t.Fatalf("persisted gather weapon = %d want %d", stored, netInstanceID)
	}
}

// TestGatherWeaponSwitchSkipsInvalidCharAndOtherChannels 验证角色编号为零时不落库也不广播，其他频道会话不会收到 1208
//
// TestGatherWeaponSwitchSkipsInvalidCharAndOtherChannels verifies that a zero character ID is neither persisted nor broadcast and that sessions in other channels receive no 1208
func TestGatherWeaponSwitchSkipsInvalidCharAndOtherChannels(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	const actorPID uint32 = 20203
	actor := newWorldTestPeer(t, h, 3, actorPID, DefaultHubSceneID, 2)
	peer := newWorldTestPeer(t, h, 4, 20204, DefaultHubSceneID, 2)
	stranger := newWorldTestPeer(t, h, 5, 20205, DefaultHubSceneID, 3)

	h.engine.handleCharacterGatherWeaponUpdate(actor.sess, requestPacket(t, h, 1955, 2, map[string]any{
		"character_id": uint32(0),
		"weapon_id":    uint32(8002),
	}))
	readFrameWant(t, h, actor, 1956)
	gatherNoFrame(t, peer)
	gatherNoFrame(t, stranger)

	h.engine.invMu.Lock()
	st := h.engine.loadWorldExt(actorPID)
	_, written := st.GatherWeapons[0]
	h.engine.invMu.Unlock()
	if written {
		t.Fatalf("zero character ID must not be persisted: %v", st.GatherWeapons)
	}
}

// TestGatherWeaponUpdateToleratesMissingSceneManager 验证没有场景管理器时 1955 仍正常回包且不触发广播
//
// TestGatherWeaponUpdateToleratesMissingSceneManager verifies that 1955 still replies and skips the broadcast when no scene manager is available
func TestGatherWeaponUpdateToleratesMissingSceneManager(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 6, 20206, DefaultHubSceneID, 4)
	bare := &Engine{reg: h.reg, store: h.store}

	bare.handleCharacterGatherWeaponUpdate(peer.sess, requestPacket(t, h, 1955, 3, map[string]any{
		"character_id": DefaultStarterCharID,
		"weapon_id":    uint32(8003),
	}))
	readFrameWant(t, h, peer, 1956)
	gatherNoFrame(t, peer)
}
