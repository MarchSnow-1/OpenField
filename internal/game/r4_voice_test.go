// 本文件验证景点语音的播放互斥、收集进度持久化、窗口过期恢复与并发请求只触发一次
// 测试通过真实 descriptor 与 DiscardUnknown:false 严格解码 1952 响应，并使用 example 通用占位数据
//
// This file verifies scenic voice playback mutexing, collection progress persistence, recovery after the playback window, and one trigger under concurrent requests
// Tests strictly decode 1952 responses through the real descriptor with DiscardUnknown false and use generic example fixtures
package game

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
)

const (
	r4VoiceExampleFirstID  uint32 = 1001
	r4VoiceExampleSecondID uint32 = 1002
	r4VoiceExampleThirdID  uint32 = 1003
)

// r4VoiceStrictResponse 读取 1952 响应并用严格模式再次校验字段名，确认省略的 voiceId 不会被默认值回填
//
// r4VoiceStrictResponse reads a 1952 response and revalidates field names in strict mode, confirming an omitted voiceId is not backfilled with a default
func r4VoiceStrictResponse(t *testing.T, env *worldExtTestEnv) map[string]any {
	t.Helper()
	rsp := worldExtStrictResponse(t, env, 1952)
	jb, err := json.Marshal(rsp)
	if err != nil {
		t.Fatalf("marshal 1952 response: %v", err)
	}
	md, ok := env.reg.ByMsgID[1952]
	if !ok {
		t.Fatal("missing descriptor for 1952")
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, msg); err != nil {
		t.Fatalf("strict decode 1952 response: %v", err)
	}
	return rsp
}

// r4VoiceWorldExtState 从持久化存储读取世界扩展状态，用于确认被跳过的语音仍记录收集进度
//
// r4VoiceWorldExtState reads world-extension state from persistent storage to confirm skipped voices still record collection progress
func r4VoiceWorldExtState(t *testing.T, env *worldExtTestEnv) WorldExtState {
	t.Helper()
	env.engine.invMu.Lock()
	st := env.engine.loadWorldExt(worldExtTestPID)
	env.engine.invMu.Unlock()
	return st
}

// TestCollectVoiceRegionPlaybackMutex 验证连续请求只下发一次语音，第二条收集进度仍落盘，超过窗口后恢复下发
//
// TestCollectVoiceRegionPlaybackMutex verifies that consecutive requests trigger one voice, the second collection still persists, and triggering resumes after the window
func TestCollectVoiceRegionPlaybackMutex(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.playerLocks = NewPlayerLockTable()
	// 把三秒播放窗口缩短到毫秒级，再轮询等窗口过期，避免整段真实等待
	//
	// Shrink the three-second playback window to milliseconds and poll for its expiry instead of waiting it out in real time
	env.engine.voicePlaybackMs.Store(30)

	before := time.Now().UnixMilli()
	env.engine.handleCollectVoiceRegion(env.srv, worldExtRequest(t, env, 1951, map[string]any{
		"voiceId": r4VoiceExampleFirstID,
	}))
	first := r4VoiceStrictResponse(t, env)
	after := time.Now().UnixMilli()
	if first["status"] != "StatusCode_OK" || first["voiceId"] != float64(r4VoiceExampleFirstID) {
		t.Fatalf("first 1952 response = %v, want StatusCode_OK with first voiceId", first)
	}

	firstState := r4VoiceWorldExtState(t, env)
	if !firstState.VoiceRegions[r4VoiceExampleFirstID] || firstState.VoicePlayingID != r4VoiceExampleFirstID {
		t.Fatalf("first voice state not persisted: %+v", firstState)
	}
	duration := env.engine.effectiveVoicePlaybackMillis()
	if firstState.VoicePlayingUntil < before+duration || firstState.VoicePlayingUntil > after+duration {
		t.Fatalf("first voice deadline = %d, want request time plus %dms", firstState.VoicePlayingUntil, duration)
	}

	env.engine.handleCollectVoiceRegion(env.srv, worldExtRequest(t, env, 1951, map[string]any{
		"voiceId": r4VoiceExampleSecondID,
	}))
	second := r4VoiceStrictResponse(t, env)
	if second["status"] != "StatusCode_OK" {
		t.Fatalf("second 1952 status = %v, want StatusCode_OK", second["status"])
	}
	if _, ok := second["voiceId"]; ok {
		t.Fatalf("second 1952 response must omit voiceId while the first voice is playing: %v", second)
	}

	secondState := r4VoiceWorldExtState(t, env)
	if !secondState.VoiceRegions[r4VoiceExampleSecondID] {
		t.Fatalf("second voice collection progress was not persisted: %v", secondState.VoiceRegions)
	}
	if secondState.VoicePlayingID != r4VoiceExampleFirstID || secondState.VoicePlayingUntil != firstState.VoicePlayingUntil {
		t.Fatalf("second request changed the active playback state: %+v", secondState)
	}

	// 轮询等待播放窗口过期，处理函数在截止时刻之后才会再次下发 voiceId
	//
	// Poll until the playback window expires, after which the handler emits voiceId again
	pollDeadline := time.Now().Add(2 * time.Second)
	for time.Now().UnixMilli() < secondState.VoicePlayingUntil && time.Now().Before(pollDeadline) {
		time.Sleep(5 * time.Millisecond)
	}
	env.engine.handleCollectVoiceRegion(env.srv, worldExtRequest(t, env, 1951, map[string]any{
		"voiceId": r4VoiceExampleThirdID,
	}))
	third := r4VoiceStrictResponse(t, env)
	if third["status"] != "StatusCode_OK" || third["voiceId"] != float64(r4VoiceExampleThirdID) {
		t.Fatalf("third 1952 response = %v, want StatusCode_OK with third voiceId", third)
	}

	thirdState := r4VoiceWorldExtState(t, env)
	if !thirdState.VoiceRegions[r4VoiceExampleThirdID] || thirdState.VoicePlayingID != r4VoiceExampleThirdID {
		t.Fatalf("third voice state not persisted: %+v", thirdState)
	}
	if thirdState.VoicePlayingUntil <= secondState.VoicePlayingUntil {
		t.Fatalf("third voice deadline = %d, want a later deadline than %d", thirdState.VoicePlayingUntil, secondState.VoicePlayingUntil)
	}
}

// TestCollectVoiceRegionZeroVoiceIDDoesNotStartPlayback 验证零值语音只返回 OK，不记录零值区域也不开启播放窗口
//
// TestCollectVoiceRegionZeroVoiceIDDoesNotStartPlayback verifies that a zero voice ID only returns OK, records no zero region, and starts no playback window
func TestCollectVoiceRegionZeroVoiceIDDoesNotStartPlayback(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.playerLocks = NewPlayerLockTable()

	env.engine.handleCollectVoiceRegion(env.srv, worldExtRequest(t, env, 1951, map[string]any{
		"voiceId": 0,
	}))
	rsp := r4VoiceStrictResponse(t, env)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("zero voice 1952 status = %v, want StatusCode_OK", rsp["status"])
	}
	if _, ok := rsp["voiceId"]; ok {
		t.Fatalf("zero voice 1952 response must omit voiceId: %v", rsp)
	}

	st := r4VoiceWorldExtState(t, env)
	if st.VoicePlayingID != 0 || st.VoicePlayingUntil != 0 {
		t.Fatalf("zero voice started playback state: %+v", st)
	}
	if _, ok := st.VoiceRegions[0]; ok {
		t.Fatalf("zero voice must not be recorded as a collected region: %v", st.VoiceRegions)
	}
}

// TestCollectVoiceRegionConcurrentRequestsTriggerOnce 验证同一玩家的并发请求只触发一条语音且全部收集进度落盘
//
// TestCollectVoiceRegionConcurrentRequestsTriggerOnce verifies that concurrent requests from one player trigger one voice and persist every collection
func TestCollectVoiceRegionConcurrentRequestsTriggerOnce(t *testing.T) {
	t.Parallel()
	env := newWorldExtTestEnv(t)
	env.engine.playerLocks = NewPlayerLockTable()

	const requestCount = 8
	packets := make([]netx.Packet, requestCount)
	for i := range packets {
		packets[i] = worldExtRequest(t, env, 1951, map[string]any{
			"voiceId": uint32(2000 + i),
		})
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(requestCount)
	for i := range packets {
		go func(pkt netx.Packet) {
			defer wg.Done()
			<-start
			env.engine.handleCollectVoiceRegion(env.srv, pkt)
		}(packets[i])
	}
	close(start)
	wg.Wait()

	triggered := 0
	for i := 0; i < requestCount; i++ {
		rsp := r4VoiceStrictResponse(t, env)
		if rsp["status"] != "StatusCode_OK" {
			t.Fatalf("concurrent 1952 response %d status = %v, want StatusCode_OK", i, rsp["status"])
		}
		if _, ok := rsp["voiceId"]; ok {
			triggered++
		}
	}
	if triggered != 1 {
		t.Fatalf("concurrent requests triggered %d voices, want exactly one", triggered)
	}

	st := r4VoiceWorldExtState(t, env)
	for i := 0; i < requestCount; i++ {
		voiceID := uint32(2000 + i)
		if !st.VoiceRegions[voiceID] {
			t.Fatalf("concurrent collection %d was not persisted: %v", voiceID, st.VoiceRegions)
		}
	}
}
