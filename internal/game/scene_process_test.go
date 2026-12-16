// 本文件验证大世界场景进度与副本进入次数解耦后的 1872 响应行为
// 覆盖 MemorialMode 回填全部探索场景点数、非 MemorialMode 不伪造、正常模式按已有存档现算、新增收集实时计入、单类完成数截断、以及 enterTimes 计数不受场景进度影响
//
// This file verifies 1872 response behavior after decoupling world scene progress from dungeon enter counts
// It covers MemorialMode backfill for every exploration scene, no forging outside MemorialMode, on-demand recomputation from an existing archive in normal mode, immediate counting of a new collection, per-type count capping, and dungeon enterTimes staying independent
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
	if stored := h.engine.loadWorldState(10001).SceneProgressMap; len(stored) != 0 {
		t.Fatalf("MemorialMode backfill must not be persisted: %v", stored)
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

// sceneProcessListMap 把 1872 响应解析为场景到点数的映射
//
// sceneProcessListMap parses a 1872 response into a scene to points map
func sceneProcessListMap(t *testing.T, rsp map[string]any) map[uint32]uint32 {
	t.Helper()
	list, _ := rsp["sceneProcessList"].([]any)
	got := make(map[uint32]uint32, len(list))
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		got[readUint32Field(m, "sceneId")] = readUint32Field(m, "process")
	}
	return got
}

// TestSceneProcessListNormalModeCountsExistingArchive 验证正常模式按已有存档现算场景点数并写回
// 场景一总量合计 456 点分母下，已种入的水晶、传送点、区域、景点、挑战与谜题共完成 18 项
//
// TestSceneProcessListNormalModeCountsExistingArchive verifies normal mode recomputes scene points from an already persisted archive and writes them back
// Against the scene-one denominator of 456 total items, the seeded crystals, portals, areas, scenic spot, challenge, and riddle complete 18 items
func TestSceneProcessListNormalModeCountsExistingArchive(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	h.engine.cfg.Server.MemorialMode = false
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	if got := h.engine.tables.SceneProgress[1].Totals[3]; got != 266 {
		t.Fatalf("scene 1 crystal total = %d, want 266", got)
	}

	const pid uint32 = 10001
	st := h.engine.loadWorldState(pid)
	for id := uint32(10801001); id <= 10801010; id++ {
		st.CollectedItems[id] = true
	}
	for id := uint32(10501001); id <= 10501003; id++ {
		st.CollectedItems[id] = true
	}
	h.engine.saveWorldState(pid, st)
	h.engine.saveAreas(pid, map[uint32]AreaProgress{
		1001: {Unlocked: true, Level: 1},
		1002: {Unlocked: true, Level: 1},
	})
	ext := h.engine.loadWorldExt(pid)
	ext.ChallengeBestTimes[100001] = 60
	ext.RiddleStates[100001] = "Finish"
	ext.FlagBattleStates[1001] = "Finish"
	h.engine.saveWorldExt(pid, ext)

	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 1, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	if got := sceneProcessListMap(t, rsp)[1]; got != 18*10000/456 {
		t.Fatalf("scene 1 process = %d, want %d", got, 18*10000/456)
	}
	if stored := h.engine.loadWorldState(pid).SceneProgressMap[1]; stored != 18*10000/456 {
		t.Fatalf("persisted scene 1 process = %d, want %d", stored, 18*10000/456)
	}
}

// TestSceneProcessListNormalModeReflectsNewCollection 验证正常模式新增一件收集后下一次 1871 立即计入
//
// TestSceneProcessListNormalModeReflectsNewCollection verifies a collection gained in normal mode counts in the next 1871
func TestSceneProcessListNormalModeReflectsNewCollection(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	h.engine.cfg.Server.MemorialMode = false
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	h.engine.handleCollecting(peer.sess, requestPacket(t, h, 1741, 1, map[string]any{"itemId": uint32(10801090)}))
	readFrameWant(t, h, peer, 1742)

	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 2, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	if got := sceneProcessListMap(t, rsp)[1]; got != 10000/456 {
		t.Fatalf("scene 1 process after one crystal = %d, want %d", got, 10000/456)
	}
}

// TestSceneProcessListNormalModeCapsTypeAtTotal 验证单类已完成数超过静态总量时按总量截断
// 场景三水晶条目数多于其总量，未计入的其他类型保持为零，因此点数只由截断后的水晶数贡献
//
// TestSceneProcessListNormalModeCapsTypeAtTotal verifies a per-type count above its static total is capped at that total
// Scene three holds more crystal entries than its total, and every other type stays at zero, so only the capped crystal count contributes points
func TestSceneProcessListNormalModeCapsTypeAtTotal(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	h.engine.cfg.Server.MemorialMode = false
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	rows, err := h.engine.tables.LoadSheet("CollectionItem", "CollectionItem")
	if err != nil {
		t.Fatalf("load collection sheet: %v", err)
	}
	const pid uint32 = 10001
	st := h.engine.loadWorldState(pid)
	seeded := uint32(0)
	for id, row := range rows {
		entryID := uint32(id)
		fd := row.Descriptor().Fields().ByName("NewCollectionType")
		if fd == nil || row.Get(fd).Int() != 8 || collectionEntrySceneCode(entryID) != 3 {
			continue
		}
		st.CollectedItems[entryID] = true
		seeded++
	}
	if seeded <= 264 {
		t.Fatalf("seeded scene 3 crystals = %d, want more than the 264 total", seeded)
	}
	h.engine.saveWorldState(pid, st)

	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 1, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	if got := sceneProcessListMap(t, rsp)[3]; got != 264*10000/468 {
		t.Fatalf("scene 3 process = %d, want %d", got, 264*10000/468)
	}
}

// TestSceneProcessListNormalModeEmptyArchiveIsZero 验证正常模式空存档下各场景点数为零
//
// TestSceneProcessListNormalModeEmptyArchiveIsZero verifies every scene reports zero points for an empty archive in normal mode
func TestSceneProcessListNormalModeEmptyArchiveIsZero(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	h.engine.SetTables(sharedClientTables(t))
	h.engine.cfg.Server.MemorialMode = false
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)

	h.engine.handleSceneProcessList(peer.sess, requestPacket(t, h, 1871, 1, map[string]any{}))
	rsp := readFrameWant(t, h, peer, 1872)
	got := sceneProcessListMap(t, rsp)
	for _, sid := range []uint32{1, 2, 3, 4, 5, 1001, 1002, 1003, 9999} {
		proc, ok := got[sid]
		if !ok || proc != 0 {
			t.Fatalf("scene %d process = %d present=%v, want a present zero entry (list=%v)", sid, proc, ok, got)
		}
	}
}
