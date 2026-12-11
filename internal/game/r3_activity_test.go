// 本文件验证登录活动快照的主表 ID、子配置关联、毫秒时间窗与新账号领取状态
// 测试复用 net.Pipe 会话框架，并以固定 UTC 时间覆盖基线活动与周期活动分支
//
// This file verifies main-sheet IDs, sub-config joins, millisecond windows, and new-account claim state in login activity snapshots
// It reuses the net.Pipe session harness and fixed times to cover baseline and scheduled activity branches
package game_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
)

func TestActivityInitNoticeSnapshots(t *testing.T) {
	t.Parallel()
	tables := sharedClientTables(t)
	h := w2NewHarness(t)
	h.engine.SetTables(tables)
	client := h.w2NewClient()

	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	h.engine.PushActivityInitNotices(client.sess, now.UnixMilli())
	notices := make(map[uint32]w2Frame)
	for _, msgID := range []uint32{1984, 1990, 1994, 2124, 2138, 2634} {
		frame := client.w2ReadUntil(msgID)
		if frame.body["status"] != "StatusCode_OK" {
			t.Fatalf("activity notice %d status = %v", msgID, frame.body["status"])
		}
		notices[msgID] = frame
	}

	// 同一份 ActivitySign 子配置可能被多个主表活动引用，登录快照按子配置去重，每个子配置只下发一个周期
	// 断言因此检查「条目非空、activityId 互不重复、窗口与掩码正确」，而不是固定条数
	//
	// One ActivitySign sub-config may be referenced by several main activity rows, so the login snapshot dedupes by sub-config and emits one period each
	// The assertions therefore cover non-empty entries, unique activity ids, and correct window plus mask instead of a fixed count
	openMS, closeMS := gamedata.ActivityOpenWindowMillis()

	signInfo := activityNoticeInfo(t, notices[1984].body)
	if len(signInfo) == 0 {
		t.Fatalf("expected a non-empty sign-in snapshot")
	}
	seenSignID := make(map[uint32]bool, len(signInfo))
	for _, item := range signInfo {
		activityID := asUint32Simple(item["activityId"])
		if seenSignID[activityID] {
			t.Fatalf("sign-in notice repeats activity ID %d", activityID)
		}
		seenSignID[activityID] = true
		if got := asUint32Simple(item["loginDay"]); got == 0 {
			t.Fatalf("sign-in entry has no positive loginDay: %+v", item)
		}
		if got := activityNoticeInt64(t, item["openTime"]); got != openMS {
			t.Fatalf("sign-in openTime = %d, want %d", got, openMS)
		}
		if got := activityNoticeInt64(t, item["closeTime"]); got != closeMS {
			t.Fatalf("sign-in closeTime = %d, want %d", got, closeMS)
		}
		if got := asUint32Simple(item["rewardId"]); got != 0 {
			t.Fatalf("sign-in rewardId = %d, want empty claim mask", got)
		}
	}
	// 基线活动 2001 与 2003 各自独占一份签到时子配置，因此必然出现在快照里
	// 而 260830105 与另外四个主表行共享 ActivitySign.ID=2027，去重后只有其中一个能成为代表，不能写死这一条
	//
	// Baseline activities 2001 and 2003 each own their own sign-in sub-config and therefore always appear
	// Activity 260830105 shares ActivitySign.ID=2027 with four other main rows, so only one representative survives dedupe and cannot be pinned here
	for _, id := range []uint32{2001, 2003} {
		if _, ok := findActivityNoticeInfo(signInfo, id); !ok {
			t.Fatalf("sign-in notice missing baseline activity ID %d", id)
		}
	}

	questInfo := activityNoticeInfo(t, notices[1990].body)
	quest, ok := findActivityNoticeInfo(questInfo, 1001)
	if !ok {
		t.Fatalf("activity quest 1001 missing: %+v", questInfo)
	}
	if got := activityNoticeInt64(t, quest["openTime"]); got != openMS {
		t.Fatalf("activity quest openTime = %d, want %d", got, openMS)
	}
	if got := activityNoticeInt64(t, quest["closeTime"]); got != closeMS {
		t.Fatalf("activity quest closeTime = %d, want %d", got, closeMS)
	}
	if got := asUint32Simple(quest["openDay"]); got != 1 {
		t.Fatalf("activity quest openDay = %d, want 1", got)
	}
	if got := asUint32Simple(quest["progressReward"]); got != 0 {
		t.Fatalf("activity quest progressReward = %d, want empty claim mask", got)
	}

	regularInfo := activityNoticeInfo(t, notices[1994].body)
	regular, ok := findActivityNoticeInfo(regularInfo, 4008)
	if !ok {
		t.Fatalf("baseline regular activity 4008 missing: %+v", regularInfo)
	}
	daily := activityNoticeInfo(t, regular, "dailyAchieve")
	if len(daily) != 1 || asUint32Simple(daily[0]["achieveId"]) != 80400801 || daily[0]["isReward"] == true {
		t.Fatalf("unexpected baseline regular daily achievements: %+v", daily)
	}

	giftInfo := activityNoticeInfo(t, notices[2124].body)
	gift, ok := findActivityNoticeInfo(giftInfo, 3001)
	if !ok {
		t.Fatalf("baseline activity gift 3001 missing: %+v", giftInfo)
	}
	if gift["hasBuy"] == true {
		t.Fatalf("baseline activity gift should not be marked as bought: %+v", gift)
	}

	turntableInfo := activityNoticeInfo(t, notices[2634].body, "activities")
	turntable, ok := findActivityNoticeInfo(turntableInfo, 260730018)
	if !ok {
		t.Fatalf("activity turntable 260730018 missing: %+v", turntableInfo)
	}
	turntableItems, ok := turntable["items"].(map[string]any)
	if !ok || len(turntableItems) == 0 {
		t.Fatalf("activity turntable items missing: %+v", turntable["items"])
	}
	firstItem, ok := turntableItems["1"].(map[string]any)
	if !ok || asUint32Simple(firstItem["index"]) != 1 || asUint32Simple(firstItem["itemId"]) == 0 || asUint32Simple(firstItem["remainCount"]) == 0 {
		t.Fatalf("unexpected first activity turntable item: %+v", firstItem)
	}

	// 2138 先经真实 descriptor 严格往返，再核对战令字段与强制开放窗口
	// 帧载荷按协议设置省略零值，严格解码后的完整载荷用于覆盖全部十三个字段与数组类型
	//
	// 2138 first round-trips through the real descriptor, then battle-pass fields and the forced window are checked
	// The frame payload omits zero values per protocol settings, so the full decoded payload covers all thirteen fields and array types
	payload := activityBattlePassStrictRoundTrip(t, notices[2138].body)
	for _, key := range []string{"status", "info", "questInfoLst"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("2138 payload missing field %q: %+v", key, payload)
		}
	}
	if payload["status"] != "StatusCode_OK" {
		t.Fatalf("2138 status = %v, want StatusCode_OK", payload["status"])
	}
	battlePassInfo := activityNoticeInfo(t, payload)
	battlePass, ok := findActivityNoticeInfo(battlePassInfo, 10000)
	if !ok {
		t.Fatalf("battle-pass notice missing baseline activity 10000: %+v", battlePassInfo)
	}
	for _, key := range []string{
		"activityId", "openTime", "closeTime", "dailyAchieveRewardLst", "weeklyAchieveRewardLst",
		"seasonAchieveRewardLst", "level", "totalExp", "weekExp", "hasBuy", "freeLvRewardLst",
		"paymentLvRewardLst", "currentExp",
	} {
		if _, ok := battlePass[key]; !ok {
			t.Fatalf("battle-pass entry 10000 missing field %q: %+v", key, battlePass)
		}
	}
	if got := activityNoticeInt64(t, battlePass["openTime"]); got != openMS {
		t.Fatalf("battle-pass openTime = %d, want %d", got, openMS)
	}
	if got := activityNoticeInt64(t, battlePass["closeTime"]); got != closeMS {
		t.Fatalf("battle-pass closeTime = %d, want %d", got, closeMS)
	}
	if got := asUint32Simple(battlePass["level"]); got < 1 {
		t.Fatalf("battle-pass level = %d, want at least 1", got)
	}
	for _, key := range []string{
		"dailyAchieveRewardLst", "weeklyAchieveRewardLst", "seasonAchieveRewardLst",
		"freeLvRewardLst", "paymentLvRewardLst",
	} {
		if _, ok := battlePass[key].([]any); !ok {
			t.Fatalf("battle-pass field %q is not an array: %+v", key, battlePass[key])
		}
	}
}

func TestLoginPushesActivityInitNotices(t *testing.T) {
	t.Parallel()
	tables := sharedClientTables(t)
	h := w2NewHarness(t)
	h.engine.SetTables(tables)
	account, _ := h.tokens.IssueOrGet("example")
	client := h.w2NewClient()
	client.w2Login(account.Token)
	client.w2Send(1005, 3, 0, map[string]any{})

	reachedScene := false
	for i := 0; i < 32; i++ {
		frame := client.w2ReadFrame()
		if frame.msgID == 1016 {
			reachedScene = true
			break
		}
	}
	if !reachedScene {
		t.Fatalf("1016 scene notice not received after login: %+v", client.frames)
	}

	mainDataIndex := -1
	for i, frame := range client.frames {
		if frame.msgID == 1006 {
			mainDataIndex = i
			break
		}
	}
	if mainDataIndex < 0 {
		t.Fatalf("1006 main data response missing: %+v", client.frames)
	}
	seen := make(map[uint32]bool)
	for _, frame := range client.frames[mainDataIndex+1:] {
		if frame.msgID == 1016 {
			break
		}
		seen[frame.msgID] = true
	}
	for _, msgID := range []uint32{1984, 1990, 1994, 2124, 2138, 2634} {
		if !seen[msgID] {
			t.Fatalf("activity notice %d missing between 1006 and 1016: %+v", msgID, client.frames)
		}
	}
}

func findActivityNoticeInfo(items []map[string]any, id uint32) (map[string]any, bool) {
	for _, item := range items {
		if asUint32Simple(item["activityId"]) == id {
			return item, true
		}
	}
	return nil, false
}

func activityNoticeInfo(t *testing.T, body map[string]any, key ...string) []map[string]any {
	t.Helper()
	var value any
	if len(key) == 0 {
		value = body["info"]
	} else {
		value = body[key[0]]
	}
	items, _ := value.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if entry, ok := item.(map[string]any); ok {
			out = append(out, entry)
		}
	}
	return out
}

func activityNoticeInt64(t *testing.T, value any) int64 {
	t.Helper()
	switch typed := value.(type) {
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 64)
		if err != nil {
			t.Fatalf("parse int64 field %q: %v", typed, err)
		}
		return parsed
	case float64:
		return int64(typed)
	case int64:
		return typed
	case nil:
		return 0
	default:
		t.Fatalf("unexpected int64 field type %T", value)
		return 0
	}
}

// activityBattlePassStrictRoundTrip 用真实 descriptor 严格校验 2138 载荷并返回保留零值的完整字段
// 未知字段或类型写错会在严格解码时失败；EmitUnpopulated 输出用于核对帧载荷省略的零值与空数组
//
// activityBattlePassStrictRoundTrip strictly checks the 2138 payload against the real descriptor and returns the full zero-preserving fields
// Unknown fields or wrong types fail strict decoding; emitting unpopulated fields covers zeros and empty arrays omitted from the frame payload
func activityBattlePassStrictRoundTrip(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	md, ok := sharedClientRegistry(t).ByMsgID[2138]
	if !ok {
		t.Fatalf("msg 2138 missing from descriptor")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal 2138 body: %v", err)
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, msg); err != nil {
		t.Fatalf("strict decode 2138: %v, body=%s", err, raw)
	}
	back, err := protojson.Marshal(msg)
	if err != nil {
		t.Fatalf("re-marshal 2138: %v", err)
	}
	check := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(back, check); err != nil {
		t.Fatalf("strict round-trip 2138: %v, body=%s", err, back)
	}
	// 严格解码后的消息按原始字段名输出，零值与空列表也保留，便于逐字段核对
	// The strictly decoded message is emitted with proto field names, keeping zero values and empty lists for field checks
	full, err := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal full 2138: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(full, &payload); err != nil {
		t.Fatalf("unmarshal full 2138: %v", err)
	}
	return payload
}
