// 本文件对任务面板与任务奖励做回归测试，覆盖事件与兼职页签的真实配置下发、奖励池展开以及缺失配置拒绝发放
// 使用真实静态表、临时 SQLite 存储与 net.Pipe 会话，严格解码回包并检查未知字段，测试数据仅采用 example 通用占位值
//
// This file regression-tests quest panels and quest rewards, covering real config delivery for event and part-time tabs, reward pool expansion, and rejection of missing config
// It uses real static tables, a temporary SQLite store, and net.Pipe sessions with strict response decoding and unknown-field checks, with example fixtures only
package game

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/reflect/protoreflect"

	"openfield/internal/gamedata"
	"openfield/internal/protocol"
)

// questAssertNoUnknown 递归检查动态消息及其嵌套消息是否携带未知字段
// SendJSON 使用 DiscardUnknown 编码，本测试用严格解码结果反向确认所有字段名都在权威描述符中
//
// questAssertNoUnknown recursively checks a dynamic message and its nested messages for unknown fields
// SendJSON encodes with DiscardUnknown, and this test verifies every field name exists in the authoritative descriptor
func questAssertNoUnknown(t *testing.T, msg protoreflect.Message) {
	t.Helper()
	if raw := msg.GetUnknown(); len(raw) != 0 {
		t.Fatalf("message %s has %d unknown bytes", msg.Descriptor().FullName(), len(raw))
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case fd.IsList():
			list := value.List()
			if fd.Kind() == protoreflect.MessageKind {
				for i := 0; i < list.Len(); i++ {
					questAssertNoUnknown(t, list.Get(i).Message())
				}
			}
		case fd.IsMap():
			if fd.MapValue().Kind() == protoreflect.MessageKind {
				value.Map().Range(func(_ protoreflect.MapKey, item protoreflect.Value) bool {
					questAssertNoUnknown(t, item.Message())
					return true
				})
			}
		case fd.Kind() == protoreflect.MessageKind:
			questAssertNoUnknown(t, value.Message())
		}
		return true
	})
}

// questStrictReadUntil 跳过无关通知，读取指定 MsgID 的回包并严格解码为动态消息与 JSON 映射
//
// questStrictReadUntil skips unrelated notices and strictly decodes the response for one MsgID into a dynamic message and JSON map
func questStrictReadUntil(t *testing.T, env *econTestEnv, peer *econPeer, msgID uint32) (protoreflect.Message, map[string]any) {
	t.Helper()
	_ = peer.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lengthBytes [2]byte
		if _, err := io.ReadFull(peer.reader, lengthBytes[:]); err != nil {
			t.Fatalf("read head length waiting for %d: %v", msgID, err)
		}
		headBytes := make([]byte, binary.BigEndian.Uint16(lengthBytes[:]))
		if _, err := io.ReadFull(peer.reader, headBytes); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.reg.DecodePacketHead(headBytes)
		if err != nil {
			t.Fatalf("decode packet head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(peer.reader, body); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if head.Flag == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("snappy decode: %v", err)
			}
		}
		if head.MsgID != msgID {
			continue
		}
		_, msg, _, err := env.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("strict decode body %d: %v", msgID, err)
		}
		questAssertNoUnknown(t, msg)
		encoded, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal response %d: %v", msgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(encoded, &out); err != nil {
			t.Fatalf("unmarshal response %d: %v", msgID, err)
		}
		return msg, out
	}
}

// questDecodePayload 用权威描述符对服务端构造的载荷做严格往返解码
//
// questDecodePayload round-trips a server-built payload through the authoritative descriptor with strict decoding
func questDecodePayload(t *testing.T, env *econTestEnv, msgID uint32, payload map[string]any) (protoreflect.Message, map[string]any) {
	t.Helper()
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload %d: %v", msgID, err)
	}
	wire, err := env.reg.EncodeJSON(msgID, rawJSON)
	if err != nil {
		t.Fatalf("encode payload %d: %v", msgID, err)
	}
	_, msg, _, err := env.reg.DecodeBody(msgID, 0, wire)
	if err != nil {
		t.Fatalf("strict decode payload %d: %v", msgID, err)
	}
	questAssertNoUnknown(t, msg)
	encoded, err := protocol.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("marshal decoded payload %d: %v", msgID, err)
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("unmarshal decoded payload %d: %v", msgID, err)
	}
	return msg, out
}

// questIDsOfType 从静态表按 NewType 收集任务 ID 并升序排列
//
// questIDsOfType collects quest IDs of one NewType from the static table in ascending order
func questIDsOfType(tables *gamedata.Tables, newType uint32) []uint32 {
	ids := make([]uint32, 0)
	for qid, meta := range tables.Quests {
		if meta.NewType == newType {
			ids = append(ids, qid)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// questJSONMap 从严格解码后的映射中取出对象字段
//
// questJSONMap extracts an object field from a strictly decoded response map
func questJSONMap(t *testing.T, value any, field string) map[string]any {
	t.Helper()
	out, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("field %s is %T, want object", field, value)
	}
	return out
}

// TestQuestPanelDataStrictDecode 验证事件与兼职页签在 1006、1718 与 2601 上携带真实配置且字段严格匹配描述符
//
// TestQuestPanelDataStrictDecode verifies that event and part-time panels carry real config on 1006, 1718, and 2601 with descriptor-exact fields
func TestQuestPanelDataStrictDecode(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(24001)
	env.econSavePlayer(t, pid, 1)

	eventIDs := questIDsOfType(env.tables, 7)
	dailyIDs := questIDsOfType(env.tables, 4)
	storyIDs := questIDsOfType(env.tables, 9)
	sideIDs := questIDsOfType(env.tables, 2)
	if len(eventIDs) == 0 || len(dailyIDs) == 0 {
		t.Fatalf("static quest tables are empty: events=%d daily=%d", len(eventIDs), len(dailyIDs))
	}

	detail := env.e.buildQuestDetailProto(pid)
	dailyTask := env.e.buildPlayerDailyTaskProto(pid)
	_, mainData := questDecodePayload(t, env, 1006, map[string]any{
		"status":       "StatusCode_OK",
		"quest_detail": detail,
		"daily_task":   dailyTask,
	})
	detailOut := questJSONMap(t, mainData["quest_detail"], "quest_detail")
	questList, ok := detailOut["quests"].([]any)
	if !ok {
		t.Fatalf("quest_detail.quests has type %T", detailOut["quests"])
	}
	seen := make(map[uint32]bool)
	eventQuests := 0
	for _, raw := range questList {
		quest := questJSONMap(t, raw, "quest")
		qid := uint32(readUint32Field(map[string]any{"questId": quest["questId"]}, "questId"))
		seen[qid] = true
		if meta, ok := env.tables.Quests[qid]; ok && meta.NewType == 7 {
			eventQuests++
		}
		if qid == eventIDs[0] || qid == dailyIDs[0] {
			// 未接取的事件与兼职任务以进行中下发，客户端据此渲染成带奖励图标的正式任务行
			//
			// Unaccepted event and part-time quests ship as in progress so the client renders full task rows with reward icons
			if quest["status"] != "QuestStatus_InProgress" {
				t.Fatalf("quest %d status = %v, want InProgress", qid, quest["status"])
			}
		}
		if len(storyIDs) > 0 && qid == storyIDs[0] {
			// 外传任务默认标记完成，纪念服下不残留未完成状态
			//
			// Outer-story quests are marked finished by default so memorial mode leaves no unfinished outer-story entries
			if quest["status"] != "QuestStatus_Finish" {
				t.Fatalf("quest %d status = %v, want Finish", qid, quest["status"])
			}
		}
		if len(sideIDs) > 0 && qid == sideIDs[0] {
			// 事件页签 SIDE QUEST 任务以进行中下发，保证页签不为空
			//
			// Event-tab SIDE QUEST entries ship as in progress so the tab is not empty
			if quest["status"] != "QuestStatus_InProgress" {
				t.Fatalf("quest %d status = %v, want InProgress", qid, quest["status"])
			}
			if _, ok := quest["bonusTimes"]; !ok {
				t.Fatalf("quest %d is missing bonusTimes", qid)
			}
			if _, ok := quest["conditions"]; !ok {
				t.Fatalf("quest %d is missing conditions", qid)
			}
		}
	}
	for _, qid := range []uint32{eventIDs[0], dailyIDs[0]} {
		if !seen[qid] {
			t.Fatalf("quest %d is absent from quest_detail.quests", qid)
		}
	}
	if len(sideIDs) > 0 && !seen[sideIDs[0]] {
		t.Fatalf("quest %d is absent from quest_detail.quests", sideIDs[0])
	}
	if len(storyIDs) > 0 {
		storySeen := false
		for _, raw := range questList {
			quest := questJSONMap(t, raw, "quest")
			qid := uint32(readUint32Field(map[string]any{"questId": quest["questId"]}, "questId"))
			if qid == storyIDs[0] {
				storySeen = true
			}
		}
		if !storySeen {
			t.Fatalf("quest %d is absent from quest_detail.quests", storyIDs[0])
		}
	}
	// 事件任务条数受 eventQuestPanelLimit 约束，避免整张事件表铺成数十条并列任务
	//
	// The event quest count is bounded by eventQuestPanelLimit so the sheet never renders as dozens of parallel tasks
	if eventQuests > eventQuestPanelLimit {
		t.Fatalf("event quests in quest_detail = %d, want at most %d", eventQuests, eventQuestPanelLimit)
	}

	weekLeft := questJSONMap(t, detailOut["dailyQuestBonusWeekLeft"], "dailyQuestBonusWeekLeft")
	dayLeft := questJSONMap(t, detailOut["dailyQuestBonusDayLeft"], "dailyQuestBonusDayLeft")
	expectBonuses := map[string]uint32{"bonus1Left": 3, "bonus2Left": 5, "bonus3Left": 10}
	for _, payload := range []map[string]any{weekLeft, dayLeft} {
		for field, want := range expectBonuses {
			got := uint32(readUint32Field(map[string]any{field: payload[field]}, field))
			if got != want {
				t.Fatalf("%s = %d, want %d from GlobalConfig", field, got, want)
			}
		}
	}

	taskOut := questJSONMap(t, mainData["daily_task"], "daily_task")
	entries, ok := taskOut["tasks"].(map[string]any)
	if !ok {
		t.Fatalf("daily_task.tasks has type %T", taskOut["tasks"])
	}
	// 槽位数与事件任务下发条数一致，受 eventQuestPanelLimit 约束
	//
	// The slot count matches the shipped event quest count and is bounded by eventQuestPanelLimit
	wantEvents := len(eventIDs)
	if wantEvents > eventQuestPanelLimit {
		wantEvents = eventQuestPanelLimit
	}
	if len(entries) != wantEvents {
		t.Fatalf("daily_task.tasks has %d entries, want %d", len(entries), wantEvents)
	}
	for i := 0; i < wantEvents; i++ {
		key := strconv.Itoa(i + 1)
		got := uint32(readUint32Field(map[string]any{"value": entries[key]}, "value"))
		if got != eventIDs[i] {
			t.Fatalf("daily_task.tasks[%s] = %d, want %d", key, got, eventIDs[i])
		}
	}
	// 客户端把 daily_task 的 value 当作显示名单，再逐个去 quest_detail 里查
	// 名单里的任务若不在 quest_detail 中会被静默跳过，因此两个通道必须始终同源
	//
	// The client treats daily_task values as the roster and looks each one up in quest_detail
	// A roster entry missing from quest_detail is silently skipped, so both channels have to stay in sync
	for key, raw := range entries {
		qid := uint32(readUint32Field(map[string]any{"value": raw}, "value"))
		if !seen[qid] {
			t.Fatalf("daily_task.tasks[%s] = %d is absent from quest_detail.quests", key, qid)
		}
	}
	if got := uint32(readUint32Field(map[string]any{"v": taskOut["exchange_times_left"]}, "v")); got != dailyExchangeMax {
		t.Fatalf("exchange_times_left = %d, want %d", got, dailyExchangeMax)
	}

	_, notice := questDecodePayload(t, env, 2601, env.e.buildDailyTaskUpdateNotice(pid))
	if got := uint32(readUint32Field(map[string]any{"v": notice["exchange_times_left"]}, "v")); got != dailyExchangeMax {
		t.Fatalf("2601 exchange_times_left = %d, want %d", got, dailyExchangeMax)
	}
	if _, ok := notice["tasks"]; !ok {
		t.Fatal("2601 notice is missing tasks")
	}

	noticePayload := map[string]any{
		"status":                 "StatusCode_OK",
		"quests":                 detailOut["quests"],
		"dailyQuestDayBonusInfo": dayLeft,
		"randomQuestBonusInfo":   map[string]any{"bonusLeft": uint32(0)},
	}
	_, questNotice := questDecodePayload(t, env, 1718, noticePayload)
	noticeQuests, ok := questNotice["quests"].([]any)
	if !ok || len(noticeQuests) == 0 {
		t.Fatalf("1718 quests is empty or has type %T", questNotice["quests"])
	}
}

// questMarkEligible 在持久化账本中把任务置为可领奖状态
//
// questMarkEligible stores a quest as claimable in the persisted ledger
func questMarkEligible(t *testing.T, env *econTestEnv, pid, qid uint32) {
	t.Helper()
	st := env.e.loadProgression(pid)
	st.AcceptedQuests[qid] = "QuestStatus_Completed"
	for _, cid := range env.tables.QuestConditions[qid] {
		need := uint32(1)
		if cond, ok := env.tables.Achieves[cid]; ok && cond.CountParam > 0 {
			need = cond.CountParam
		}
		st.QuestProgress[cid] = need
	}
	if err := env.e.saveProgression(pid, st); err != nil {
		t.Fatalf("save progression: %v", err)
	}
}

// TestQuestRewardUsesConfiguredRewardPool 验证任务奖励按 Quest.RewardID 展开奖励池且重复领取被拒绝
//
// TestQuestRewardUsesConfiguredRewardPool verifies that quest rewards expand the pool named by Quest.RewardID and replay is rejected
func TestQuestRewardUsesConfiguredRewardPool(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(24002)
	env.econSavePlayer(t, pid, 1)
	ids := questIDsOfType(env.tables, 7)
	var qid uint32
	var rewards []gamedata.RewardItem
	for _, candidate := range ids {
		def := env.tables.Quests[candidate]
		if def.RewardID != 0 {
			rewards = env.tables.PoolRewards(def.RewardID)
			if len(rewards) > 0 {
				qid = candidate
				break
			}
		}
	}
	if qid == 0 {
		t.Fatal("no event quest with a configured reward pool")
	}
	questMarkEligible(t, env, pid, qid)
	peer := env.newEconPeer(t, 1, pid)

	env.e.handleClaimQuestReward(peer.sess, env.econPacket(t, 1725, map[string]any{"questId": qid}))
	_, rsp := questStrictReadUntil(t, env, peer, 1726)
	if got := econStatus(t, rsp); got != "StatusCode_OK" {
		t.Fatalf("quest reward status = %q, want OK", got)
	}
	for _, reward := range rewards {
		if got := env.econBalance(t, pid, reward.ItemID); got != int64(reward.Count) {
			t.Fatalf("reward item %d balance = %d, want %d", reward.ItemID, got, reward.Count)
		}
	}

	env.e.handleClaimQuestReward(peer.sess, env.econPacket(t, 1725, map[string]any{"questId": qid}))
	_, replay := questStrictReadUntil(t, env, peer, 1726)
	if got := econStatus(t, replay); got != "StatusCode_REPEAT_GET_REWARD" {
		t.Fatalf("replayed quest reward status = %q, want REPEAT_GET_REWARD", got)
	}
}

// TestQuestRewardRejectsMissingRewardConfig 验证任务存在但奖励池配置缺失时拒绝发放且不产生任何道具
//
// TestQuestRewardRejectsMissingRewardConfig verifies that a quest with no reward pool configuration is rejected without granting items
func TestQuestRewardRejectsMissingRewardConfig(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(24003)
	env.econSavePlayer(t, pid, 1)
	const qid = uint32(100011)
	def, ok := env.tables.Quests[qid]
	if !ok || def.RewardID != 0 {
		t.Fatalf("fixture quest %d is not a zero-reward config", qid)
	}
	questMarkEligible(t, env, pid, qid)
	peer := env.newEconPeer(t, 1, pid)

	env.e.handleClaimQuestReward(peer.sess, env.econPacket(t, 1725, map[string]any{"questId": qid}))
	_, rsp := questStrictReadUntil(t, env, peer, 1726)
	if got := econStatus(t, rsp); got != "StatusCode_CFG_NOT_FOUND" {
		t.Fatalf("missing reward config status = %q, want CFG_NOT_FOUND", got)
	}
	if got := env.econBalance(t, pid, 101); got != 0 {
		t.Fatalf("currency balance = %d after rejected claim, want 0", got)
	}
}

// TestQuestDailyTaskNoticeCountsWishTreeTasks 验证 2601 祈愿树任务进度正确统计 NewType==7（兼职逻辑不回归）
//
// TestQuestDailyTaskNoticeCountsWishTreeTasks verifies that 2601 counts claimed NewType==7 wish-tree tasks in progress while retaining part-time counting
func TestQuestDailyTaskNoticeCountsWishTreeTasks(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(260101)
	env.econSavePlayer(t, pid, 1)

	// 取 NewType==7 与 NewType==4 编号最小的任务，避免 map 遍历顺序改变样本
	// Pick the smallest NewType==7 and NewType==4 quest IDs so map order cannot change the samples
	var wishQID, partQID uint32
	for qid, meta := range env.tables.Quests {
		if meta.NewType == 7 && (wishQID == 0 || qid < wishQID) {
			wishQID = qid
		}
		if meta.NewType == 4 && (partQID == 0 || qid < partQID) {
			partQID = qid
		}
	}
	if wishQID == 0 || partQID == 0 {
		t.Fatalf("missing quest fixtures wish=%d part=%d", wishQID, partQID)
	}

	// 未领奖时进度为 0
	// Progress is zero before any claim
	notice := env.e.buildDailyTaskUpdateNotice(pid)
	if got := uint32(readUint32Field(map[string]any{"v": notice["progress"]}, "v")); got != 0 {
		t.Fatalf("initial progress = %d, want 0", got)
	}

	// 标记一个祈愿树任务已领奖，进度应为 1
	// Marking one wish-tree task claimed should raise progress to 1
	st := env.e.loadProgression(pid)
	st.QuestRewarded[wishQID] = true
	if err := env.e.saveProgression(pid, st); err != nil {
		t.Fatalf("save progression: %v", err)
	}
	notice = env.e.buildDailyTaskUpdateNotice(pid)
	if got := uint32(readUint32Field(map[string]any{"v": notice["progress"]}, "v")); got != 1 {
		t.Fatalf("wish-tree progress = %d, want 1", got)
	}

	// 兼职任务已领奖逻辑不回归：再标记一个兼职任务，进度应为 2
	// Part-time claim logic must not regress: marking one more part-time task should raise progress to 2
	st = env.e.loadProgression(pid)
	st.QuestRewarded[partQID] = true
	if err := env.e.saveProgression(pid, st); err != nil {
		t.Fatalf("save progression: %v", err)
	}
	notice = env.e.buildDailyTaskUpdateNotice(pid)
	if got := uint32(readUint32Field(map[string]any{"v": notice["progress"]}, "v")); got != 2 {
		t.Fatalf("combined progress = %d, want 2", got)
	}
}
