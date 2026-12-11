// 本文件回归 1016 场景快照中的当日时间线与天气枚举字段
// 测试使用 example 通用占位数据，按服务器时区校验时间基准，并用权威 descriptor 严格解码整帧
//
// This file covers regression checks for the day timeline and weather enum carried by the 1016 scene snapshot
// Tests use generic example fixtures, verify the clock against the server zone, and decode the full frame strictly through authoritative descriptors
package game

import (
	"encoding/json"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"
)

// TestSceneTimeOfDaySecondsUsesServerZone 验证 tod_time 按服务器时区取当日秒数
// 16:00 UTC 对应服务器时区的次日 00:00，因此结果必须归零而不是保留 UTC 的 16 小时
//
// TestSceneTimeOfDaySecondsUsesServerZone verifies tod_time counts seconds in the server zone
// 16:00 UTC maps to next-day midnight in that zone, so the result must wrap to zero instead of keeping the UTC 16-hour value
func TestSceneTimeOfDaySecondsUsesServerZone(t *testing.T) {
	t.Parallel()
	midnightUTC := time.Date(2026, time.November, 29, 16, 0, 0, 0, time.UTC)
	if got := sceneTimeOfDaySeconds(midnightUTC); got != 0 {
		t.Fatalf("server midnight seconds = %d want 0", got)
	}
	eveningUTC := time.Date(2026, time.November, 29, 13, 0, 0, 0, time.UTC)
	if got := sceneTimeOfDaySeconds(eveningUTC); got != 21*3600 {
		t.Fatalf("server evening seconds = %d want %d", got, 21*3600)
	}
	laterUTC := eveningUTC.Add(2 * time.Hour)
	if got := sceneTimeOfDaySeconds(laterUTC); got != 23*3600 {
		t.Fatalf("server time must advance by two hours, got %d", got)
	}
	if got := sceneTimeOfDaySeconds(midnightUTC.Add(-time.Second)); got >= 86400 {
		t.Fatalf("tod_time out of range: %d", got)
	}
}

// r4TimeStrictDecode1016 使用未开启 DiscardUnknown 的 protojson 严格解码完整 1016 帧
// 返回解码后的字段名 JSON，用于断言服务端下发的类型与枚举名都匹配 descriptor
//
// r4TimeStrictDecode1016 decodes a complete 1016 frame with protojson DiscardUnknown disabled
// It returns field-name JSON so assertions can verify the emitted types and enum names match the descriptor
func r4TimeStrictDecode1016(t *testing.T, h *worldTestHarness, snapshot map[string]any) map[string]any {
	t.Helper()
	jb, err := json.Marshal(map[string]any{"status": "StatusCode_OK", "data": snapshot})
	if err != nil {
		t.Fatalf("marshal 1016 frame: %v", err)
	}
	md, ok := h.reg.ByMsgID[1016]
	if !ok {
		t.Fatal("descriptor for 1016 missing")
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(jb, msg); err != nil {
		t.Fatalf("strict decode 1016: %v", err)
	}
	decoded, err := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal decoded 1016: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(decoded, &out); err != nil {
		t.Fatalf("unmarshal decoded 1016: %v", err)
	}
	return out
}

// TestSceneDataSnapshotTimeAndWeather 验证 1016 快照的时间、天气枚举与严格解码
// 时间值落在调用前后服务器时区秒数之间，天气枚举必须是已确认的两个合法名称之一
//
// TestSceneDataSnapshotTimeAndWeather verifies the time, weather enum, and strict decoding of the 1016 snapshot
// The time value must fall between the server-zone seconds sampled before and after the call, and the enum must be one of the two verified names
func TestSceneDataSnapshotTimeAndWeather(t *testing.T) {
	t.Parallel()
	h := newWorldTestHarness(t)
	peer := newWorldTestPeer(t, h, 1, 10001, 9999, 1)
	before := sceneTimeOfDaySeconds(time.Now())
	snapshot := h.manager.BuildSceneDataSnapshot(h.engine, peer.sess, 9999, 1, nil, nil)
	after := sceneTimeOfDaySeconds(time.Now())

	// 跨日边界时 after 可能归零，放宽为仅断言取值在合法区间
	//
	// Around the day boundary after may wrap to zero, so only assert the value stays within the valid range
	tod, ok := snapshot["tod_time"].(uint32)
	if !ok || tod >= 86400 {
		t.Fatalf("tod_time out of range: %v", snapshot["tod_time"])
	}
	if before <= after && (tod < before || tod > after) {
		t.Fatalf("tod_time %d outside [%d,%d]", tod, before, after)
	}

	name, _ := snapshot["weatherType"].(string)
	if name != "WeatherType_SUNNY" && name != "WeatherType_RAINY" {
		t.Fatalf("weatherType = %q is not a legal enum name", name)
	}

	decoded := r4TimeStrictDecode1016(t, h, snapshot)
	data, _ := decoded["data"].(map[string]any)
	if data == nil {
		t.Fatalf("strict decoded frame has no data: %v", decoded)
	}
	if got, _ := data["tod_time"].(float64); uint32(got) != tod {
		t.Fatalf("decoded tod_time = %v want %d", data["tod_time"], tod)
	}
	if got, _ := data["weatherType"].(string); got != name {
		t.Fatalf("decoded weatherType = %q want %q", got, name)
	}
}
