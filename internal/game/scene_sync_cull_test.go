// 本文件回归测试 1206 场景同步的距离裁剪与最近 30 人上限
// 覆盖网格分桶与朴素实现对照、半径外排除、关闭裁剪保持旧行为，以及裁剪后空包不发
// 全部测试数据使用 example 通用占位与临时构造的会话，不依赖真实账号或本地路径
//
// This file regression-tests distance culling and the nearest-30 cap for 1206 scene sync
// It covers grid versus naive comparison, peers outside the radius, the disabled path keeping legacy behaviour, and skipping empty packets after culling
// All fixtures use generic example placeholders and locally constructed sessions, with no real accounts or local paths
package game

import (
	"encoding/json"
	"math/rand"
	"net"
	"sort"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/i18n"
	"openfield/internal/netx"
	"openfield/internal/protocol"
)

// newSceneCullTestSession 构造仅用于场景索引与坐标缓存的会话，不启动读写协程
//
// newSceneCullTestSession builds a session used only for scene indexing and position caching without starting read/write loops
func newSceneCullTestSession(t *testing.T, id uint64, pid uint32) *netx.Session {
	t.Helper()
	srv, cli := net.Pipe()
	t.Cleanup(func() {
		_ = cli.Close()
		_ = srv.Close()
	})
	sess := netx.NewSession(id, srv, nil, 1024, time.Second)
	sess.BindPlayer(pid, "example")
	return sess
}

// addSceneCullPeer 把会话加入主城频道并写入水平坐标缓存
//
// addSceneCullPeer joins a session to the hub channel and caches its horizontal position
func addSceneCullPeer(t *testing.T, m *SceneManager, id uint64, pid uint32, pos ScenePos) *netx.Session {
	t.Helper()
	sess := newSceneCullTestSession(t, id, pid)
	m.Join(sess, DefaultHubSceneID, 1)
	m.UpdateLiveState(sess.ID(), pos, true, SceneRot{}, false, 0, nil)
	return sess
}

// sceneCullCandidates 把玩家编号集合转换为裁剪候选集合
//
// sceneCullCandidates converts a PID list into the candidate set used by culling
func sceneCullCandidates(pids []uint32) map[uint32]struct{} {
	out := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		out[pid] = struct{}{}
	}
	return out
}

// sceneCullRecords 为每个玩家编号构造一条空的原生 PlayerRecorderData，供 1206 组包使用
//
// sceneCullRecords builds one empty native PlayerRecorderData per PID for 1206 assembly
func sceneCullRecords(t *testing.T, e *Engine, pids []uint32) map[uint32][]*dynamicpb.Message {
	t.Helper()
	msg := e.reg.ByMsgID[1203]
	if msg == nil {
		t.Fatal("registry has no 1203 descriptor")
	}
	field := msg.Fields().ByName("data")
	if field == nil || field.Message() == nil {
		t.Fatal("1203 has no message data field")
	}
	out := make(map[uint32][]*dynamicpb.Message, len(pids))
	for _, pid := range pids {
		out[pid] = []*dynamicpb.Message{dynamicpb.NewMessage(field.Message())}
	}
	return out
}

// sceneSync1206PlayerIDs 解码 1206 并返回 data 中按出现顺序排列的 player_id
//
// sceneSync1206PlayerIDs decodes 1206 and returns player_id values in data order
func sceneSync1206PlayerIDs(t *testing.T, e *Engine, raw []byte) []uint32 {
	t.Helper()
	_, msg, _, err := e.reg.DecodeBody(1206, 0, raw)
	if err != nil {
		t.Fatalf("decode 1206: %v", err)
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal 1206 JSON: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(jb, &body); err != nil {
		t.Fatalf("unmarshal 1206 JSON: %v", err)
	}
	entries, _ := body["data"].([]any)
	pids := make([]uint32, 0, len(entries))
	for _, entry := range entries {
		entryMap, _ := entry.(map[string]any)
		switch value := entryMap["player_id"].(type) {
		case float64:
			pids = append(pids, uint32(value))
		case string:
			t.Fatalf("unexpected string player_id %q", value)
		default:
			t.Fatalf("unexpected player_id type %T", entryMap["player_id"])
		}
	}
	return pids
}

func TestSceneSyncCullTopNOrder(t *testing.T) {
	t.Parallel()
	m := NewSceneManager()
	addSceneCullPeer(t, m, 9000, 1000, ScenePos{})
	pids := make([]uint32, 0, 35)
	pids = append(pids, 1000)
	for i := 1; i <= 35; i++ {
		pid := uint32(i)
		pids = append(pids, pid)
		addSceneCullPeer(t, m, uint64(9000+pid), pid, ScenePos{X: int32(i * 100)})
	}

	plans := m.planSceneSyncCull(DefaultHubSceneID, 1, sceneCullCandidates(pids), []uint32{1000}, 5000, 30)
	plan, ok := plans[1000]
	if !ok {
		t.Fatal("recipient has coordinates but received no cull plan")
	}
	if len(plan.PIDs) != 30 {
		t.Fatalf("culled peer count = %d, want 30", len(plan.PIDs))
	}
	for i, pid := range plan.PIDs {
		if want := uint32(i + 1); pid != want {
			t.Fatalf("plan[%d] = %d, want %d", i, pid, want)
		}
		if pid == 1000 {
			t.Fatal("recipient appeared in its own cull plan")
		}
	}
	e := NewTestEngine(t, nil, sharedClientRegistry(t), nil, nil)
	byPID := sceneCullRecords(t, e, pids)
	raw, ok := e.buildSceneSyncNoticeBatchOrdered(byPID, 1000, plan.PIDs)
	if !ok {
		t.Fatal("ordered batch was empty")
	}
	got := sceneSync1206PlayerIDs(t, e, raw)
	if len(got) != 30 {
		t.Fatalf("1206 entry count = %d, want 30", len(got))
	}
	for i, pid := range got {
		if want := uint32(i + 1); pid != want {
			t.Fatalf("1206 data[%d] = %d, want %d", i, pid, want)
		}
	}
}

func TestSceneSyncCullExcludesOutsideRadius(t *testing.T) {
	t.Parallel()
	m := NewSceneManager()
	addSceneCullPeer(t, m, 9100, 1000, ScenePos{})
	addSceneCullPeer(t, m, 9101, 1001, ScenePos{X: 1000})
	addSceneCullPeer(t, m, 9102, 1002, ScenePos{X: 3000})

	plans := m.planSceneSyncCull(DefaultHubSceneID, 1, sceneCullCandidates([]uint32{1001, 1002}), []uint32{1000}, 2000, 30)
	plan, ok := plans[1000]
	if !ok {
		t.Fatal("recipient received no cull plan")
	}
	if len(plan.PIDs) != 1 || plan.PIDs[0] != 1001 {
		t.Fatalf("culled peers = %v, want [1001] inside the 20-metre radius", plan.PIDs)
	}
}

// TestSceneSyncCullKeepsCoordinateLessCandidates 验证候选移动者尚未上报坐标时仍会进入收件人的裁剪计划
// 收件人已有坐标而候选缺少坐标时，旧实现只保留有坐标候选并静默丢弃后者，这里要求两者都出现在计划中
//
// TestSceneSyncCullKeepsCoordinateLessCandidates verifies a mover without reported coordinates still enters the recipient's plan
// The old path kept only positioned movers and silently dropped the rest, so both peers must appear here
func TestSceneSyncCullKeepsCoordinateLessCandidates(t *testing.T) {
	t.Parallel()
	m := NewSceneManager()
	addSceneCullPeer(t, m, 9500, 1000, ScenePos{})
	addSceneCullPeer(t, m, 9501, 1001, ScenePos{X: 1000})
	noPos := newSceneCullTestSession(t, 9502, 1002)
	m.Join(noPos, DefaultHubSceneID, 1)

	plans := m.planSceneSyncCull(DefaultHubSceneID, 1, sceneCullCandidates([]uint32{1001, 1002}), []uint32{1000}, 5000, 30)
	plan, ok := plans[1000]
	if !ok {
		t.Fatal("recipient received no cull plan")
	}
	if len(plan.PIDs) != 2 || plan.PIDs[0] != 1001 || plan.PIDs[1] != 1002 {
		t.Fatalf("culled peers = %v, want [1001 1002]", plan.PIDs)
	}
}

// TestWriteSceneEntryLiveStateSeedsSpawn 验证进入频道写入 live 时未携带落点会立即采用场景出生点坐标
//
// TestWriteSceneEntryLiveStateSeedsSpawn verifies entry live-state writing without a target position immediately uses the scene spawn
func TestWriteSceneEntryLiveStateSeedsSpawn(t *testing.T) {
	t.Parallel()
	m := NewSceneManager()
	e := &Engine{scenes: m}
	sess := newSceneCullTestSession(t, 9510, 1000)
	m.Join(sess, DefaultHubSceneID, 1)
	e.writeSceneEntryLiveState(sess, DefaultHubSceneID, ScenePos{}, false, SceneRot{}, false)

	live, ok := e.scenes.GetLiveState(sess.ID())
	if !ok {
		t.Fatal("entered session has no live state")
	}
	wantPos, wantRot := ResolveDefaultSpawn(DefaultHubSceneID)
	if !live.HasPos || live.Pos != wantPos {
		t.Fatalf("live position = %+v (hasPos=%v), want %+v", live.Pos, live.HasPos, wantPos)
	}
	if !live.HasRot || live.Rot != wantRot {
		t.Fatalf("live rotation = %+v (hasRot=%v), want %+v", live.Rot, live.HasRot, wantRot)
	}
}

func TestSceneSyncCullDisabledKeepsLegacyBatch(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Gateway.SceneSyncCullEnabled = false
	e := NewTestEngine(t, cfg, sharedClientRegistry(t), nil, nil)
	pids := make([]uint32, 0, 35)
	peers := make([]*netx.Session, 0, 35)
	for i := 1; i <= 35; i++ {
		pid := uint32(i)
		pids = append(pids, pid)
		peers = append(peers, addSceneCullPeer(t, e.scenes, uint64(9200+pid), pid, ScenePos{X: int32(i * 100)}))
	}
	byPID := sceneCullRecords(t, e, pids)
	key := SceneKey{SceneID: DefaultHubSceneID, ChannelID: 1}
	if plans := e.sceneSyncCullPlans(key, byPID, peers); plans != nil {
		t.Fatalf("disabled culling built plans: %+v", plans)
	}
	raw, ok := e.buildSceneSyncNoticeBatch(byPID, 0)
	if !ok {
		t.Fatal("legacy batch was empty")
	}
	if got := sceneSync1206PlayerIDs(t, e, raw); len(got) != 35 {
		t.Fatalf("legacy 1206 entry count = %d, want 35", len(got))
	}
}

func TestSceneSyncCullMatchesNaive(t *testing.T) {
	t.Parallel()
	const (
		recipientPID = 1000
		radius       = int32(5000)
		topN         = 30
	)
	m := NewSceneManager()
	addSceneCullPeer(t, m, 9300, recipientPID, ScenePos{})
	rng := rand.New(rand.NewSource(7))
	positions := map[uint32]ScenePos{recipientPID: {}}
	pids := make([]uint32, 0, 79)
	for i := 1; i <= 79; i++ {
		pid := uint32(1000 + i)
		pos := ScenePos{X: int32(rng.Intn(20000) - 10000), Z: int32(rng.Intn(20000) - 10000)}
		positions[pid] = pos
		pids = append(pids, pid)
		addSceneCullPeer(t, m, uint64(9300+i), pid, pos)
	}

	plans := m.planSceneSyncCull(DefaultHubSceneID, 1, sceneCullCandidates(pids), []uint32{recipientPID}, radius, topN)
	plan, ok := plans[recipientPID]
	if !ok {
		t.Fatal("recipient received no cull plan")
	}
	want := naiveSceneCullOrder(recipientPID, positions, radius, topN)
	if len(plan.PIDs) != len(want) {
		t.Fatalf("grid cull count = %d, naive count = %d", len(plan.PIDs), len(want))
	}
	for i := range want {
		if plan.PIDs[i] != want[i] {
			t.Fatalf("grid cull[%d] = %d, naive cull[%d] = %d", i, plan.PIDs[i], i, want[i])
		}
	}
}

// naiveSceneCullOrder 全量两两计算距离，作为小规模随机对照的基准实现
//
// naiveSceneCullOrder compares every pair and serves as the brute-force baseline for the small random comparison
func naiveSceneCullOrder(recipientPID uint32, positions map[uint32]ScenePos, radius int32, topN int) []uint32 {
	type candidate struct {
		pid    uint32
		distSq int64
	}
	origin := positions[recipientPID]
	nearby := make([]candidate, 0, len(positions))
	for pid, pos := range positions {
		if pid == recipientPID {
			continue
		}
		dx := int64(pos.X) - int64(origin.X)
		dz := int64(pos.Z) - int64(origin.Z)
		distSq := dx*dx + dz*dz
		if distSq <= int64(radius)*int64(radius) {
			nearby = append(nearby, candidate{pid: pid, distSq: distSq})
		}
	}
	sort.Slice(nearby, func(i, j int) bool {
		if nearby[i].distSq != nearby[j].distSq {
			return nearby[i].distSq < nearby[j].distSq
		}
		return nearby[i].pid < nearby[j].pid
	})
	if len(nearby) > topN {
		nearby = nearby[:topN]
	}
	out := make([]uint32, len(nearby))
	for i, peer := range nearby {
		out[i] = peer.pid
	}
	return out
}

func TestSceneSyncCullEmptyBatchOmits1206(t *testing.T) {
	t.Parallel()
	m := NewSceneManager()
	addSceneCullPeer(t, m, 9400, 1000, ScenePos{})
	addSceneCullPeer(t, m, 9401, 1001, ScenePos{X: 9000})
	plans := m.planSceneSyncCull(DefaultHubSceneID, 1, sceneCullCandidates([]uint32{1001}), []uint32{1000}, 1000, 30)
	plan, ok := plans[1000]
	if !ok {
		t.Fatal("recipient received no cull plan")
	}
	if len(plan.PIDs) != 0 {
		t.Fatalf("expected an empty plan, got %v", plan.PIDs)
	}
	e := NewTestEngine(t, nil, sharedClientRegistry(t), nil, nil)
	byPID := sceneCullRecords(t, e, []uint32{1001})
	if raw, ok := e.buildSceneSyncNoticeBatchOrdered(byPID, 1000, plan.PIDs); ok || len(raw) != 0 {
		t.Fatalf("empty plan produced a 1206 with %d bytes", len(raw))
	}
}

func TestSceneSyncStartupMessagesBilingual(t *testing.T) {
	t.Parallel()
	if len(zhHansMessages) != len(enUSMessages) || len(zhHansMessages) != len(zhHantMessages) || len(zhHansMessages) != len(jaJPMessages) {
		t.Fatalf("message table sizes differ: zh=%d hant=%d ja=%d en=%d", len(zhHansMessages), len(zhHantMessages), len(jaJPMessages), len(enUSMessages))
	}
	for key := range zhHansMessages {
		if _, ok := enUSMessages[key]; !ok {
			t.Fatalf("English table is missing key %q", key)
		}
		if _, ok := zhHantMessages[key]; !ok {
			t.Fatalf("Traditional Chinese table is missing key %q", key)
		}
		if _, ok := jaJPMessages[key]; !ok {
			t.Fatalf("Japanese table is missing key %q", key)
		}
	}
	zh := sceneSyncMessage(i18n.LangZhHans, "scene_sync_cull_enabled", 5, 80, 30)
	if zh == "" || !strings.Contains(zh, "距离裁剪已启用") || strings.Contains(zh, "distance culling") {
		t.Fatalf("unexpected Chinese startup message: %q", zh)
	}
	en := sceneSyncMessage(i18n.LangEnUS, "scene_sync_cull_disabled", 5)
	if en == "" || !strings.Contains(en, "culling disabled") || strings.Contains(en, "距离") {
		t.Fatalf("unexpected English startup message: %q", en)
	}
	hant := sceneSyncMessage(i18n.LangZhHant, "scene_sync_cull_enabled", 5, 80, 30)
	if hant == "" || !strings.Contains(hant, "距離裁剪已啟用") || strings.Contains(hant, "距离裁剪") || strings.Contains(hant, "distance culling") {
		t.Fatalf("unexpected Traditional Chinese startup message: %q", hant)
	}
	ja := sceneSyncMessage(i18n.LangJaJP, "scene_sync_cull_enabled", 5, 80, 30)
	if ja == "" || !strings.Contains(ja, "距離カリング有効") || strings.Contains(ja, "距离裁剪") || strings.Contains(ja, "distance culling") {
		t.Fatalf("unexpected Japanese startup message: %q", ja)
	}
}

// TestSceneLeaveIgnoresForeignSessionWithSameID 验证同编号的外部或未认证会话（如 log-tcp 超时断开）不会误踢在线玩家或清空其 live 状态
//
// TestSceneLeaveIgnoresForeignSessionWithSameID verifies that a foreign or unauthenticated session (such as a timed-out log-tcp connection) sharing the same ID never evicts an active player or clears its live state
func TestSceneLeaveIgnoresForeignSessionWithSameID(t *testing.T) {
	t.Parallel()
	sm := NewSceneManager()
	gameSess := newSceneCullTestSession(t, 1, 1000001)
	peerSess := newSceneCullTestSession(t, 2, 1000002)

	sm.Join(gameSess, 9999, 1)
	sm.Join(peerSess, 9999, 1)
	sm.UpdateLiveState(gameSess.ID(), ScenePos{X: 2450, Z: 930}, true, SceneRot{}, false, 101001, nil)
	sm.UpdateLiveState(peerSess.ID(), ScenePos{X: 2460, Z: 1000}, true, SceneRot{}, false, 101001, nil)

	// 模拟同编号的 log-tcp 未认证会话（默认 Location 为 9999/1，pid=0）触发 Leave
	// Simulate an unauthenticated log-tcp session with the same ID (default location 9999/1, pid=0) calling Leave
	foreignSess := newSceneCullTestSession(t, 1, 0)
	if peers := sm.Leave(foreignSess); len(peers) != 0 {
		t.Fatalf("foreign Leave returned %d peers, want 0", len(peers))
	}

	if peers := sm.Peers(9999, 1, 0); len(peers) != 2 {
		t.Fatalf("channel peers = %d after foreign Leave, want 2", len(peers))
	}
	st, ok := sm.GetLiveState(gameSess.ID())
	if !ok || !st.HasPos || st.Pos.X != 2450 || st.Pos.Z != 930 {
		t.Fatalf("active session live state was corrupted by foreign Leave: ok=%v st=%+v", ok, st)
	}
}

// TestSceneAOIEnterLeaveHysteresis 验证视野进出与防抖迟滞区间：80m 进入、80~90m 保持不变、超过 90m 发出 LEAVE、回到 80m 内重新发出 ENTER
//
// TestSceneAOIEnterLeaveHysteresis verifies AOI enter/leave transitions with hysteresis: enter at 80m, stay stable in 80-90m, emit LEAVE past 90m, and re-enter via ENTER within 80m
func TestSceneAOIEnterLeaveHysteresis(t *testing.T) {
	t.Parallel()
	const (
		enterR = int32(8000) // 80 m
		leaveR = int32(9000) // 90 m
		topN   = 30
	)
	sm := NewSceneManager()
	sessA := addSceneCullPeer(t, sm, 1, 1000001, ScenePos{X: 0, Z: 0})
	visA, enterToA, leaveToA := sm.InitSessionAOI(sessA, DefaultHubSceneID, 1, enterR, topN)
	if len(visA) != 0 || len(enterToA) != 0 || len(leaveToA) != 0 {
		t.Fatalf("solo InitSessionAOI unexpected: vis=%d enter=%d leave=%d", len(visA), len(enterToA), len(leaveToA))
	}

	// B 在 50m 处加入，双方互相可见
	// B joins at 50m and both sides see each other
	sessB := addSceneCullPeer(t, sm, 2, 1000002, ScenePos{X: 5000, Z: 0})
	visB, enterToB, _ := sm.InitSessionAOI(sessB, DefaultHubSceneID, 1, enterR, topN)
	if len(visB) != 1 || len(enterToB) != 1 {
		t.Fatalf("50m join expected mutual visibility, got visB=%d enterToB=%d", len(visB), len(enterToB))
	}

	diffByPID := func(diffs []sceneAOIDiff, pid uint32) sceneAOIDiff {
		for _, d := range diffs {
			p, _ := d.Peer.PlayerInfo()
			if p == pid {
				return d
			}
		}
		t.Fatalf("missing AOI diff for pid %d", pid)
		return sceneAOIDiff{}
	}

	// 移动到 85m（迟滞区间内）：保持可见，不触发 LEAVE
	// Move to 85m (inside the hysteresis band): stays visible without a LEAVE
	sm.UpdateLiveState(sessB.ID(), ScenePos{X: 8500, Z: 0}, true, SceneRot{}, false, 0, nil)
	dA := diffByPID(sm.ReconcileAOI(DefaultHubSceneID, 1, enterR, leaveR, topN), 1000001)
	if len(dA.Exited) != 0 || len(dA.Entered) != 0 || len(dA.Visible) != 1 {
		t.Fatalf("85m hysteresis should stay visible without churn, got %+v", dA)
	}

	// 移动到 95m（超出 90m 离开半径）：触发 LEAVE，从视野移除
	// Move to 95m (past the 90m leave radius): emits LEAVE and leaves the visible set
	sm.UpdateLiveState(sessB.ID(), ScenePos{X: 9500, Z: 0}, true, SceneRot{}, false, 0, nil)
	dA = diffByPID(sm.ReconcileAOI(DefaultHubSceneID, 1, enterR, leaveR, topN), 1000001)
	if len(dA.Exited) != 1 || dA.Exited[0] != 1000002 || len(dA.Visible) != 0 {
		t.Fatalf("95m expected Exited=[1000002] and Visible=[], got %+v", dA)
	}

	// 回到 85m（大于 80m 进入半径）：尚未重新进入，避免边界抖动
	// Return to 85m (beyond the 80m enter radius): not yet re-entered, avoiding boundary churn
	sm.UpdateLiveState(sessB.ID(), ScenePos{X: 8500, Z: 0}, true, SceneRot{}, false, 0, nil)
	dA = diffByPID(sm.ReconcileAOI(DefaultHubSceneID, 1, enterR, leaveR, topN), 1000001)
	if len(dA.Entered) != 0 || len(dA.Visible) != 0 {
		t.Fatalf("85m re-approach should not re-enter before 80m, got %+v", dA)
	}

	// 走近到 75m（<= 80m 进入半径）：触发 ENTER，重新出现在视野中
	// Approach to 75m (within the 80m enter radius): emits ENTER and becomes visible again
	sm.UpdateLiveState(sessB.ID(), ScenePos{X: 7500, Z: 0}, true, SceneRot{}, false, 0, nil)
	dA = diffByPID(sm.ReconcileAOI(DefaultHubSceneID, 1, enterR, leaveR, topN), 1000001)
	if len(dA.Entered) != 1 || len(dA.Visible) != 1 || dA.Visible[0] != 1000002 {
		t.Fatalf("75m expected Entered=[B] and Visible=[1000002], got %+v", dA)
	}

	// B 再次走到 95m 离开视野后真正下线，Leave 不再向 A 重复发 LEAVE
	// B moves to 95m out of view and then truly goes offline, so Leave emits no second LEAVE to A
	sm.UpdateLiveState(sessB.ID(), ScenePos{X: 9500, Z: 0}, true, SceneRot{}, false, 0, nil)
	sm.ReconcileAOI(DefaultHubSceneID, 1, enterR, leaveR, topN)
	if peers := sm.Leave(sessB); len(peers) != 0 {
		t.Fatalf("Leave for already-culled peer returned %d peers, want 0", len(peers))
	}
}
