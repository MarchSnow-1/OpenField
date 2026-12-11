// 本文件对探索派遣的毫秒时间戳、配置时长与领奖判定执行协议级回归测试
// 全部响应帧按真实 descriptor 以 DiscardUnknown:false 严格解码，未知字段会直接导致测试失败
// 测试使用临时 SQLite 库、net.Pipe 内存连接与 example 通用占位账号
//
// This file runs protocol-level regression tests for expedition millisecond timestamps, configured duration, and reward settlement
// Every response frame is decoded strictly with DiscardUnknown false so unknown fields fail the test immediately
// Tests use a temporary SQLite database, in-memory net.Pipe connections, and a generic example fixture account
package game

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
)

// newR4ExploreHarness 构造加载了真实 Explore 配置表的 example 测试环境
//
// newR4ExploreHarness builds an example fixture with the real Explore config table loaded
func newR4ExploreHarness(t *testing.T) (*worldTestHarness, *worldTestPeer) {
	t.Helper()
	h := newWorldTestHarness(t)
	tables := sharedClientTables(t)
	h.engine.SetTables(tables)
	const pid uint32 = 10041
	peer := newWorldTestPeer(t, h, 41, pid, 9999, 1)
	r2WorldSavePlayer(t, h, pid)
	return h, peer
}

// r4ExploreStrictFrame 读取一条服务端帧并以 DiscardUnknown:false 严格解码为字段 JSON
//
// r4ExploreStrictFrame reads one server frame and decodes it strictly into field-name JSON with DiscardUnknown false
func r4ExploreStrictFrame(t *testing.T, h *worldTestHarness, p *worldTestPeer, want uint32) map[string]any {
	t.Helper()
	_ = p.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	var prefix [2]byte
	if _, err := io.ReadFull(p.reader, prefix[:]); err != nil {
		t.Fatalf("read frame prefix: %v", err)
	}
	headBytes := make([]byte, binary.BigEndian.Uint16(prefix[:]))
	if _, err := io.ReadFull(p.reader, headBytes); err != nil {
		t.Fatalf("read frame head: %v", err)
	}
	head, err := h.reg.DecodePacketHead(headBytes)
	if err != nil {
		t.Fatalf("decode frame head: %v", err)
	}
	if head.MsgID != want {
		t.Fatalf("expected msg %d, got %d", want, head.MsgID)
	}
	body := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(p.reader, body); err != nil {
		t.Fatalf("read frame body: %v", err)
	}
	if head.Flag&1 != 0 {
		body, err = snappy.Decode(nil, body)
		if err != nil {
			t.Fatalf("decompress frame body: %v", err)
		}
	}
	md, ok := h.reg.ByMsgID[want]
	if !ok {
		t.Fatalf("missing descriptor for msg %d", want)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (proto.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(body, msg); err != nil {
		t.Fatalf("strict decode msg %d: %v", want, err)
	}
	raw, err := protojson.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal strict msg %d: %v", want, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal strict msg %d: %v", want, err)
	}
	return out
}

// r4ExploreRequireFields 严格校验字段名存在于 descriptor，防止写入时被 DiscardUnknown 静默丢弃
//
// r4ExploreRequireFields strictly validates field names against the descriptor so DiscardUnknown cannot drop them silently
func r4ExploreRequireFields(t *testing.T, h *worldTestHarness, msgID uint32, fields map[string]any) {
	t.Helper()
	md, ok := h.reg.ByMsgID[msgID]
	if !ok {
		t.Fatalf("missing descriptor for msg %d", msgID)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal strict fields: %v", err)
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, dynamicpb.NewMessage(md)); err != nil {
		t.Fatalf("strict fields for msg %d: %v", msgID, err)
	}
}

// TestR4ExploreInitNotStartedUsesZeroStartTime 验证 1820 未开始的派遣 startTime 为零且不携带不存在的 finishTime
//
// TestR4ExploreInitNotStartedUsesZeroStartTime verifies that 1820 reports zero startTime for an unstarted expedition without a finishTime field
func TestR4ExploreInitNotStartedUsesZeroStartTime(t *testing.T) {
	t.Parallel()
	h, peer := newR4ExploreHarness(t)
	const pid uint32 = 10041
	st := h.engine.loadWorldState(pid)
	st.Explores[10101] = ExploreEntry{ExploreID: 10101}
	h.engine.saveWorldState(pid, st)

	r4ExploreRequireFields(t, h, 1820, map[string]any{
		"explore": []any{map[string]any{
			"exploreId": 10101, "times": 0, "startTime": 0,
			"isQuickFinish": false, "collectItemId": []any{}, "collectReward": false,
		}},
	})
	h.engine.handleExploreInit(peer.sess, requestPacket(t, h, 1819, 1, map[string]any{}))
	rsp := r4ExploreStrictFrame(t, h, peer, 1820)
	list, ok := rsp["explore"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("1820 must contain one expedition: %v", rsp)
	}
	entry, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("1820 expedition must be an object: %v", list[0])
	}
	if got, exists := entry["startTime"]; exists && readInt64Field(map[string]any{"v": got}, "v") != 0 {
		t.Fatalf("unstarted expedition startTime must be zero: %v", entry)
	}
	if _, exists := entry["finishTime"]; exists {
		t.Fatalf("PlayerExploreInfo has no finishTime field: %v", entry)
	}
}

// TestR4ExploreStartUsesMillisAndConfiguredDuration 验证 1822 的 startTime 为 Unix 毫秒且结束时间使用 ExploreArea.NeedTime
//
// TestR4ExploreStartUsesMillisAndConfiguredDuration verifies that 1822 startTime is Unix milliseconds and the deadline uses ExploreArea.NeedTime
func TestR4ExploreStartUsesMillisAndConfiguredDuration(t *testing.T) {
	t.Parallel()
	h, peer := newR4ExploreHarness(t)
	const pid uint32 = 10041
	r4ExploreRequireFields(t, h, 1822, map[string]any{
		"explore": map[string]any{"exploreId": 10102, "startTime": 1, "times": 1},
	})
	before := time.Now().UnixMilli()
	h.engine.handleExploreStart(peer.sess, requestPacket(t, h, 1821, 1, map[string]any{"exploreId": uint32(10102)}))
	rsp := r4ExploreStrictFrame(t, h, peer, 1822)
	entry, ok := rsp["explore"].(map[string]any)
	if !ok {
		t.Fatalf("1822 missing explore: %v", rsp)
	}
	start := readInt64Field(entry, "startTime")
	if start < before-2000 || start > time.Now().UnixMilli()+2000 {
		t.Fatalf("startTime must be Unix milliseconds near now, got %d", start)
	}
	if start <= exploreMilliThreshold {
		t.Fatalf("startTime looks like Unix seconds instead of milliseconds: %d", start)
	}
	stored := h.engine.loadWorldState(pid).Explores[10102]
	if stored.StartTime != start {
		t.Fatalf("persisted startTime %d differs from protocol %d", stored.StartTime, start)
	}
	wantFinish := start + 1800*int64(time.Second/time.Millisecond)
	if stored.FinishTime < wantFinish-2000 || stored.FinishTime > wantFinish+2000 {
		t.Fatalf("finish time must use configured 1800 seconds, got %d want about %d", stored.FinishTime, wantFinish)
	}
}

// TestR4ExploreRewardAfterConfiguredDuration 验证超过配置时长且 FinishTime 为零时 1826 仍可领奖
//
// TestR4ExploreRewardAfterConfiguredDuration verifies that 1826 grants rewards after the configured duration even when FinishTime is zero
func TestR4ExploreRewardAfterConfiguredDuration(t *testing.T) {
	t.Parallel()
	h, peer := newR4ExploreHarness(t)
	const pid uint32 = 10041
	st := h.engine.loadWorldState(pid)
	st.Explores[10102] = ExploreEntry{
		ExploreID: 10102,
		StartTime: time.Now().UnixMilli() - 31*60*int64(time.Second/time.Millisecond),
		Times:     1,
	}
	h.engine.saveWorldState(pid, st)

	r4ExploreRequireFields(t, h, 1826, map[string]any{
		"exploreId": 10102, "explore": map[string]any{"startTime": 1},
		"rewardItem": []any{}, "intervalId": 1,
	})
	before := r2WorldBalance(t, h, pid, 101)
	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 1, map[string]any{"exploreId": uint32(10102)}))
	rsp := r4ExploreStrictFrame(t, h, peer, 1826)
	r2WorldWantStatus(t, rsp, "StatusCode_OK")
	// ExploreArea 10102 的 RewarItemID 展开为 item101×1，期望值来自配置快照
	// ExploreArea 10102 expands to item101 times one, so the expectation is the config snapshot
	if got := r2WorldBalance(t, h, pid, 101); got-before != 1 {
		t.Fatalf("reward after deadline must grant configured item101 1, got %d", got-before)
	}
	entry, ok := rsp["explore"].(map[string]any)
	if !ok || readInt64Field(entry, "startTime") <= exploreMilliThreshold {
		t.Fatalf("1826 explore must carry millisecond startTime: %v", rsp)
	}
	if _, exists := entry["finishTime"]; exists {
		t.Fatalf("1826 must not emit finishTime: %v", entry)
	}
}

// TestR4ExploreRewardBeforeConfiguredDuration 验证未到配置时长时 1826 拒绝领奖且不发奖
//
// TestR4ExploreRewardBeforeConfiguredDuration verifies that 1826 rejects an early claim and grants nothing
func TestR4ExploreRewardBeforeConfiguredDuration(t *testing.T) {
	t.Parallel()
	h, peer := newR4ExploreHarness(t)
	const pid uint32 = 10041
	st := h.engine.loadWorldState(pid)
	st.Explores[10102] = ExploreEntry{
		ExploreID: 10102,
		StartTime: time.Now().UnixMilli() - 10*60*int64(time.Second/time.Millisecond),
		Times:     1,
	}
	h.engine.saveWorldState(pid, st)

	before := r2WorldBalance(t, h, pid, 101)
	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 1, map[string]any{"exploreId": uint32(10102)}))
	rsp := r4ExploreStrictFrame(t, h, peer, 1826)
	r2WorldWantStatus(t, rsp, "StatusCode_EXPLORE_NOT_FINISH")
	if got := r2WorldBalance(t, h, pid, 101); got != before {
		t.Fatalf("rejected claim must not grant items: %d -> %d", before, got)
	}
}

// TestR4ExploreLegacySecondArchiveMigrates 验证旧存档秒级 start_time 提升为毫秒并可正常领奖
//
// TestR4ExploreLegacySecondArchiveMigrates verifies that legacy second-level start_time upgrades to milliseconds and remains claimable
func TestR4ExploreLegacySecondArchiveMigrates(t *testing.T) {
	t.Parallel()
	h, peer := newR4ExploreHarness(t)
	const pid uint32 = 10041
	startSec := time.Now().Unix() - 31*60
	st := h.engine.loadWorldState(pid)
	st.Explores[10102] = ExploreEntry{
		ExploreID:  10102,
		StartTime:  startSec,
		FinishTime: startSec + 3600,
		Times:      1,
	}
	h.engine.saveWorldState(pid, st)

	h.engine.handleExploreInit(peer.sess, requestPacket(t, h, 1819, 1, map[string]any{}))
	initRsp := r4ExploreStrictFrame(t, h, peer, 1820)
	list, ok := initRsp["explore"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("1820 must contain migrated expedition: %v", initRsp)
	}
	entry, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("migrated expedition must be an object: %v", list[0])
	}
	if got := readInt64Field(entry, "startTime"); got < startSec*1000-1000 || got > startSec*1000+1000 {
		t.Fatalf("legacy seconds must migrate to milliseconds: got %d want about %d", got, startSec*1000)
	}

	before := r2WorldBalance(t, h, pid, 101)
	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 2, map[string]any{"exploreId": uint32(10102)}))
	rewardRsp := r4ExploreStrictFrame(t, h, peer, 1826)
	r2WorldWantStatus(t, rewardRsp, "StatusCode_OK")
	if got := r2WorldBalance(t, h, pid, 101); got-before != 1 {
		t.Fatalf("migrated archive must grant configured item101 1, got %d", got-before)
	}
}

// TestR4ExploreQuickFinishReportsMillis 验证 1824 的 startTime 为毫秒且加速后立即可领奖
//
// TestR4ExploreQuickFinishReportsMillis verifies that 1824 startTime is milliseconds and quick finish is immediately claimable
func TestR4ExploreQuickFinishReportsMillis(t *testing.T) {
	t.Parallel()
	h, peer := newR4ExploreHarness(t)
	const pid uint32 = 10041
	h.engine.handleExploreStart(peer.sess, requestPacket(t, h, 1821, 1, map[string]any{"exploreId": uint32(10102)}))
	r4ExploreStrictFrame(t, h, peer, 1822)

	h.engine.handleExploreQuickFinish(peer.sess, requestPacket(t, h, 1823, 2, map[string]any{"exploreId": uint32(10102)}))
	quickRsp := r4ExploreStrictFrame(t, h, peer, 1824)
	entry, ok := quickRsp["explore"].(map[string]any)
	if !ok || entry["isQuickFinish"] != true {
		t.Fatalf("1824 must report quick finish: %v", quickRsp)
	}
	start := readInt64Field(entry, "startTime")
	if start <= exploreMilliThreshold {
		t.Fatalf("1824 startTime must be milliseconds: %d", start)
	}
	stored := h.engine.loadWorldState(pid).Explores[10102]
	if !stored.IsQuickFinish || stored.FinishTime < start {
		t.Fatalf("quick finish must persist flag and millisecond deadline: %+v", stored)
	}

	h.engine.handleExploreReward(peer.sess, requestPacket(t, h, 1825, 3, map[string]any{"exploreId": uint32(10102)}))
	r2WorldWantStatus(t, r4ExploreStrictFrame(t, h, peer, 1826), "StatusCode_OK")
}
