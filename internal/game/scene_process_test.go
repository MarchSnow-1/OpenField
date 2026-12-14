// 本文件验证大世界场景进度与副本进入次数解耦后的 1872 响应行为
// 覆盖 MemorialMode 回填全部探索场景点数、非 MemorialMode 不伪造、以及 enterTimes 计数不受场景进度影响
//
// This file verifies 1872 response behavior after decoupling world scene progress from dungeon enter counts
// It covers MemorialMode backfill for every exploration scene, no forging outside MemorialMode, and dungeon enterTimes staying independent
package game

import (
	"testing"
)

// TestSceneProcessListMemorialBackfillsBigWorldScenes 验证 MemorialMode 下 1872 返回探索场景的 process=10000
//
// TestSceneProcessListMemorialBackfillsBigWorldScenes verifies MemorialMode 1872 returns process=10000 for exploration scenes
func TestSceneProcessListMemorialBackfillsBigWorldScenes(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	// 默认 MemorialMode 为 true，直接调用
	// MemorialMode defaults to true, so call directly
	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 1, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	list, ok := rsp["sceneProcessList"].([]any)
	if !ok {
		t.Fatalf("missing sceneProcessList: %v", rsp)
	}
	got := make(map[uint32]uint32)
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		sid := uint32(m["sceneId"].(float64))
		proc := uint32(m["process"].(float64))
		got[sid] = proc
	}
	for _, sid := range []uint32{1, 2, 3, 4, 5, 1001, 1002, 1003} {
		if got[sid] != 10000 {
			t.Fatalf("scene %d process=%d, want 10000 (list=%v)", sid, got[sid], list)
		}
	}
	prev := uint32(0)
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		sid := uint32(m["sceneId"].(float64))
		if sid <= prev && prev != 0 {
			t.Fatalf("sceneProcessList not sorted ascending: %v", list)
		}
		prev = sid
	}
}

// TestSceneProcessListNonMemorialDoesNotForge 验证非 MemorialMode 不伪造场景进度
//
// TestSceneProcessListNonMemorialDoesNotForge verifies non-MemorialMode does not fabricate scene progress
func TestSceneProcessListNonMemorialDoesNotForge(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	h.engine.cfg.Server.MemorialMode = false
	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 1, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	list, _ := rsp["sceneProcessList"].([]any)
	if len(list) != 0 {
		t.Fatalf("non-MemorialMode empty archive should not forge entries: %v", list)
	}
}

// TestDungeonEnterTimesUnaffectedBySceneProgress 验证副本进入次数计数不受场景进度影响
//
// TestDungeonEnterTimesUnaffectedBySceneProgress verifies dungeon enterTimes counting is independent of scene progress
func TestDungeonEnterTimesUnaffectedBySceneProgress(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	const dungeonID uint32 = 99030001
	enter := requestPacket(t, h, 1335, 1, map[string]any{
		"char1":      uint32(101001),
		"dungeon_id": dungeonID,
	})
	h.engine.handleDungeonEnter(peer.sess, enter)
	readFrameWant(t, h, peer, 1336)

	// 场景进度列表不应包含副本 ID 的伪造满值点数
	// The scene progress list must not contain a forged full-value entry for the dungeon ID
	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 2, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	list, _ := rsp["sceneProcessList"].([]any)
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		if sid := uint32(m["sceneId"].(float64)); sid == dungeonID {
			t.Fatalf("dungeon id leaked into scene progress list: %v", list)
		}
	}

	st := h.engine.loadWorldState(10001)
	if st.DungeonEnterCounts[dungeonID] != 1 {
		t.Fatalf("enterTimes=%d, want 1", st.DungeonEnterCounts[dungeonID])
	}
	if _, ok := st.SceneProgressMap[dungeonID]; ok {
		t.Fatalf("dungeon id should not be in SceneProgressMap: %v", st.SceneProgressMap)
	}
}
