// 本文件对委托任务域进行单元测试，覆盖制作普通布料推进 0/6 进度、奖励池发放金币、重复领奖拦截和配置缺失跳过
// 测试使用临时 SQLite 库、内置 descriptor 与 example 通用占位数据
//
// This file unit-tests delegate quests covering normal-cloth crafting progress from 0/6, reward-pool gold grants, replay rejection, and missing-config skips
// It uses a temporary SQLite database, bundled descriptors, and generic example fixtures
package game

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

const (
	commissionTestQuestID      uint32 = 401501
	commissionTestConditionID  uint32 = 14010501
	commissionTestRecipeID     uint32 = 5032001
	commissionTestOutputItemID uint32 = 5032001
	commissionTestGoldItemID   uint32 = 101
	commissionTestNeedCount    uint32 = 6
)

type commissionTestEnv struct {
	engine  *Engine
	client  net.Conn
	readBuf *bufio.Reader
	sess    *netx.Session
}

func newCommissionTestEnv(t *testing.T, pid uint32) *commissionTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SavePlayer(context.Background(), &store.PlayerProfile{
		PlayerID: pid, PlayerName: "example", Level: 1,
	}); err != nil {
		t.Fatalf("save example player: %v", err)
	}
	engine := NewTestEngine(t, testConfig(t), reg, nil, st)
	tables := sharedClientTables(t)
	engine.SetTables(tables)
	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = cli.Close() })
	sess := netx.NewSession(1, srv, reg, 0, 5*time.Second)
	go sess.Run(nil)
	t.Cleanup(func() { sess.Close() })
	sess.BindPlayer(pid, "example")
	return &commissionTestEnv{engine: engine, client: cli, readBuf: bufio.NewReader(cli), sess: sess}
}

func (env *commissionTestEnv) packet(t *testing.T, msgID uint32, fields map[string]any) netx.Packet {
	t.Helper()
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal request %d: %v", msgID, err)
	}
	payload, err := env.engine.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode request %d: %v", msgID, err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: msgID}, Payload: payload}
}

func (env *commissionTestEnv) readUntil(t *testing.T, msgID uint32) map[string]any {
	t.Helper()
	_ = env.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(env.readBuf, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(env.readBuf, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.engine.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(env.readBuf, body); err != nil {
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
		_, msg, _, err := env.engine.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("decode body %d: %v", msgID, err)
		}
		encoded, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal response %d: %v", msgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(encoded, &out); err != nil {
			t.Fatalf("unmarshal response %d: %v", msgID, err)
		}
		return out
	}
}

func commissionQuestProgress(t *testing.T, notice map[string]any, qid, cid, want uint32) {
	t.Helper()
	quests, ok := notice["quests"].([]any)
	if !ok {
		t.Fatalf("quest notice has no quests: %+v", notice)
	}
	for _, raw := range quests {
		quest, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if uint32(quest["questId"].(float64)) != qid {
			continue
		}
		conds, ok := quest["conditions"].([]any)
		if !ok {
			t.Fatalf("quest %d has no conditions: %+v", qid, quest)
		}
		for _, item := range conds {
			cond, ok := item.(map[string]any)
			if !ok || uint32(cond["conditionId"].(float64)) != cid {
				continue
			}
			progress := uint32(0)
			if rawProgress := cond["progress"]; rawProgress != nil {
				progress = uint32(rawProgress.(float64))
			}
			if got := progress; got != want {
				t.Fatalf("quest %d condition %d progress = %d, want %d", qid, cid, got, want)
			}
			return
		}
		t.Fatalf("quest %d has no condition %d: %+v", qid, cid, quest)
	}
	t.Fatalf("quest notice misses quest %d: %+v", qid, notice)
}

func TestCommissionCraftProgressAndPoolReward(t *testing.T) {
	t.Parallel()
	const pid uint32 = 1001
	env := newCommissionTestEnv(t, pid)

	if _, _, err := env.engine.GrantItem(pid, 11, 10); err != nil {
		t.Fatalf("grant sewing material: %v", err)
	}
	if _, _, err := env.engine.GrantItem(pid, 5031001, 30); err != nil {
		t.Fatalf("grant cloth material: %v", err)
	}

	env.engine.handleAcceptQuest(env.sess, env.packet(t, 1723, map[string]any{
		"questId":   commissionTestQuestID,
		"questType": commissionQuestType,
	}))
	if rsp := env.readUntil(t, 1724); rsp["status"] != progStatusOK {
		t.Fatalf("accept delegate quest status = %v, want OK", rsp["status"])
	}
	commissionQuestProgress(t, env.readUntil(t, 1718), commissionTestQuestID, commissionTestConditionID, 0)

	for i := uint32(1); i <= commissionTestNeedCount; i++ {
		env.engine.handleLifeCraftTracked(env.sess, env.packet(t, 1385, map[string]any{
			"Sewing_id": commissionTestRecipeID,
		}), 1386, gamedata.LifeTypeSewing, "Sewing_id")
		// 缝纫制作会先推送生活等级任务 1718，再推送委托任务 1718，跳过非目标任务的 1718 通知
		// Sewing pushes the life-level task 1718 before the delegate quest 1718, so read until the delegate quest notice arrives
		var questNotice map[string]any
		for {
			notice := env.readUntil(t, 1718)
			if noticeHasQuestID(notice, commissionTestQuestID) {
				questNotice = notice
				break
			}
		}
		commissionQuestProgress(t, questNotice, commissionTestQuestID, commissionTestConditionID, i)
	}

	st := env.engine.loadProgression(pid)
	if got := st.QuestProgress[commissionTestConditionID]; got != commissionTestNeedCount {
		t.Fatalf("persisted condition progress = %d, want %d", got, commissionTestNeedCount)
	}
	if got := st.AcceptedQuests[commissionTestQuestID]; got != "QuestStatus_Completed" {
		t.Fatalf("quest status = %q, want QuestStatus_Completed", got)
	}

	beforeGold := env.engine.loadInventory(pid)[commissionTestGoldItemID]
	env.engine.handleQuestClaimDispatch(env.sess, env.packet(t, 1725, map[string]any{
		"questId":   commissionTestQuestID,
		"questType": commissionQuestType,
	}))
	rsp := env.readUntil(t, 1726)
	if rsp["status"] != progStatusOK {
		t.Fatalf("claim delegate quest status = %v, want OK", rsp["status"])
	}
	items, ok := rsp["items"].([]any)
	if !ok {
		t.Fatalf("claim response has no items: %+v", rsp)
	}
	foundGold := false
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		mainItem, ok := item["mainItem"].(map[string]any)
		if !ok {
			continue
		}
		baseItem, ok := mainItem["baseItem"].(map[string]any)
		if !ok {
			continue
		}
		itemIDValue := mainItem["itemId"]
		if itemIDValue == nil {
			itemIDValue = baseItem["itemId"]
		}
		itemID, ok := itemIDValue.(float64)
		if !ok || uint32(itemID) != commissionTestGoldItemID {
			continue
		}
		numText := ""
		switch typed := baseItem["num"].(type) {
		case string:
			numText = typed
		case float64:
			numText = strconv.FormatFloat(typed, 'f', 0, 64)
		}
		num, err := strconv.ParseInt(numText, 10, 64)
		if err != nil {
			t.Fatalf("parse reward gold count %q: %v", numText, err)
		}
		foundGold = true
		if num != 1000 {
			t.Fatalf("reward gold = %d, want 1000", num)
		}
	}
	if !foundGold {
		t.Fatalf("reward pool did not grant gold: %+v", items)
	}
	if got := env.engine.loadInventory(pid)[commissionTestGoldItemID] - beforeGold; got != 1000 {
		t.Fatalf("inventory gold increase = %d, want 1000", got)
	}
	_ = env.readUntil(t, 1718)

	env.engine.handleQuestClaimDispatch(env.sess, env.packet(t, 1725, map[string]any{
		"questId":   commissionTestQuestID,
		"questType": commissionQuestType,
	}))
	if rsp := env.readUntil(t, 1726); rsp["status"] != progStatusRepeated {
		t.Fatalf("replayed claim status = %v, want REPEAT_GET_REWARD", rsp["status"])
	}
	if got := env.engine.loadInventory(pid)[commissionTestGoldItemID] - beforeGold; got != 1000 {
		t.Fatalf("replayed claim granted extra gold, increase = %d", got)
	}
}

func TestCommissionMissingConfigSkipsProgress(t *testing.T) {
	t.Parallel()
	const pid uint32 = 1002
	env := newCommissionTestEnv(t, pid)

	st := env.engine.loadProgression(pid)
	st.AcceptedQuests[999999] = "QuestStatus_InProgress"
	if err := env.engine.saveProgression(pid, st); err != nil {
		t.Fatalf("save progression: %v", err)
	}
	env.engine.advanceDelegateCraft(env.sess, pid, gamedata.LifeTypeSewing, commissionTestOutputItemID, 1)

	after := env.engine.loadProgression(pid)
	if got := after.QuestProgress[commissionTestConditionID]; got != 0 {
		t.Fatalf("missing-config progress = %d, want 0", got)
	}
}

func noticeHasQuestID(notice map[string]any, questID uint32) bool {
	quests, _ := notice["quests"].([]any)
	for _, raw := range quests {
		q, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if qid, ok := q["questId"].(float64); ok && uint32(qid) == questID {
			return true
		}
	}
	return false
}
