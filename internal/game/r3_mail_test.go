// 本文件验证 1128 ReceiveMailNotice 的新增、删除与到期语义，并覆盖六类实例道具的崩溃防护
// 测试读取真实网络帧并使用 DiscardUnknown:false 严格解码，防止字段名或嵌套类型被静默丢弃
//
// This file verifies 1128 ReceiveMailNotice add, delete, and expiry semantics plus crash guards for six instance item categories
// Tests read real network frames with DiscardUnknown false so invalid field names or nested types cannot be silently dropped
package game

import (
	"encoding/binary"
	"io"
	"testing"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/gamedata"
)

// r3MailReadStrictUntil 严格解码直到目标消息，并保留途中读取的通知供跨包语义断言
//
// r3MailReadStrictUntil strictly decodes frames until the target message and retains intervening notices for cross-packet assertions
func r3MailReadStrictUntil(t *testing.T, env *econTestEnv, peer *econPeer, want uint32) (*dynamicpb.Message, []*dynamicpb.Message) {
	t.Helper()
	_ = peer.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	var seen []*dynamicpb.Message
	for {
		var prefix [2]byte
		if _, err := io.ReadFull(peer.reader, prefix[:]); err != nil {
			t.Fatalf("read frame prefix waiting for %d: %v", want, err)
		}
		headBytes := make([]byte, binary.BigEndian.Uint16(prefix[:]))
		if _, err := io.ReadFull(peer.reader, headBytes); err != nil {
			t.Fatalf("read frame head waiting for %d: %v", want, err)
		}
		head, err := env.reg.DecodePacketHead(headBytes)
		if err != nil {
			t.Fatalf("decode frame head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(peer.reader, body); err != nil {
			t.Fatalf("read frame body waiting for %d: %v", want, err)
		}
		if head.Flag&1 != 0 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("decompress frame %d: %v", head.MsgID, err)
			}
		}
		md, ok := env.reg.ByMsgID[head.MsgID]
		if !ok {
			t.Fatalf("missing descriptor for frame %d", head.MsgID)
		}
		msg := dynamicpb.NewMessage(md)
		if err := (proto.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(body, msg); err != nil {
			t.Fatalf("strict decode %d rejected wire payload: %v", head.MsgID, err)
		}
		seen = append(seen, msg)
		if head.MsgID == want {
			return msg, seen
		}
	}
}

// r3MailField 按字段名读取描述符并在缺失时立即失败
//
// r3MailField looks up a field descriptor by name and fails immediately when it is missing
func r3MailField(t *testing.T, msg protoreflect.Message, name string) protoreflect.FieldDescriptor {
	t.Helper()
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil {
		t.Fatalf("missing descriptor field %q in %s", name, msg.Descriptor().FullName())
	}
	return fd
}

// r3MailUintField 读取必需的无符号整数字段并校验描述符类型
//
// r3MailUintField reads a required unsigned integer field and validates its descriptor type
func r3MailUintField(t *testing.T, msg protoreflect.Message, name string) uint64 {
	t.Helper()
	fd := r3MailField(t, msg, name)
	if fd.IsList() || fd.Kind() != protoreflect.Uint32Kind {
		t.Fatalf("%s must be a scalar uint32", name)
	}
	return msg.Get(fd).Uint()
}

// TestR3ReceiveMailNoticeStrictGrantAndDedup 验证新增通知字段、Unix 秒时间与同 mailId 去重
//
// TestR3ReceiveMailNoticeStrictGrantAndDedup verifies add-notice fields, Unix-second time, and duplicate mailId suppression
func TestR3ReceiveMailNoticeStrictGrantAndDedup(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(91001)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 91, pid)
	env.e.registerOnlineSession(pid, peer.sess)
	t.Cleanup(func() { env.e.unregisterOnlineSession(pid, peer.sess) })
	if err := env.e.saveMails(pid, []PlayerMail{}); err != nil {
		t.Fatalf("seed empty mail archive: %v", err)
	}
	if _, ok := env.tables.Items[102]; !ok {
		env.tables.Items[102] = gamedata.ItemDef{ID: 102, BagItemTag: 9}
	}
	sendTime := time.Now().Unix() - 60
	mail := PlayerMail{
		MailID: 41, State: "MailState_UNREAD", Sender: "example", SendTime: sendTime,
		Title: "example", Content: "example", OverdueDay: 30,
		Rewards: []MailRewardItem{{ItemID: 102, Count: 3}},
	}
	if err := env.e.GrantMail(pid, mail); err != nil {
		t.Fatalf("GrantMail: %v", err)
	}
	notice, _ := r3MailReadStrictUntil(t, env, peer, 1128)
	mailField := r3MailField(t, notice, "mail")
	if mailField.IsList() || mailField.Kind() != protoreflect.MessageKind || !notice.Has(mailField) {
		t.Fatalf("1128 mail missing or wrong type: %v", notice)
	}
	brief := notice.Get(mailField).Message()
	if got := r3MailUintField(t, brief, "mail_id"); got != 41 {
		t.Fatalf("mail_id = %d, want 41", got)
	}
	modelField := r3MailField(t, brief, "model_id")
	if modelField.Kind() != protoreflect.Uint32Kind || brief.Get(modelField).Uint() != 0 {
		t.Fatalf("model_id = %v, want safe zero value", brief.Get(modelField))
	}
	sendField := r3MailField(t, brief, "send_time")
	if sendField.Kind() != protoreflect.Int64Kind || brief.Get(sendField).Int() != sendTime {
		t.Fatalf("send_time = %v, want Unix seconds %d", brief.Get(sendField), sendTime)
	}
	deletedField := r3MailField(t, notice, "deleted_mail_id")
	if notice.Has(deletedField) || notice.Get(deletedField).Uint() != 0 {
		t.Fatalf("add notice must omit deleted_mail_id: %v", notice)
	}
	rewardField := r3MailField(t, brief, "reward")
	if !rewardField.IsList() || rewardField.Kind() != protoreflect.MessageKind || brief.Get(rewardField).List().Len() != 1 {
		t.Fatalf("reward must contain one ItemDetail: %v", brief)
	}
	detail := brief.Get(rewardField).List().Get(0).Message()
	mainItem := detail.Get(r3MailField(t, detail, "mainItem")).Message()
	if got := r3MailUintField(t, mainItem, "itemId"); got != 102 {
		t.Fatalf("reward itemId = %d, want 102", got)
	}

	if err := env.e.GrantMail(pid, mail); err == nil {
		t.Fatal("duplicate mailId must be rejected")
	}
	if got := len(env.e.loadMails(pid)); got != 1 {
		t.Fatalf("stored mail count = %d, want 1 after duplicate rejection", got)
	}
}

// TestR3ReceiveMailNoticeStrictDelete 验证删除回包后推送不带 mail 的 1128 删除通知
//
// TestR3ReceiveMailNoticeStrictDelete verifies that deletion is followed by a 1128 notice without mail
func TestR3ReceiveMailNoticeStrictDelete(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(91002)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 92, pid)
	mails := []PlayerMail{
		{MailID: 42, State: "MailState_READED", Sender: "example", SendTime: time.Now().Unix(), Title: "example", Content: "example"},
		{MailID: 43, State: "MailState_UNREAD", Sender: "example", SendTime: time.Now().Unix(), Title: "example", Content: "example"},
	}
	if err := env.e.saveMails(pid, mails); err != nil {
		t.Fatalf("seed mails: %v", err)
	}
	env.e.handleOperateMails(peer.sess, env.econPacket(t, 1125, map[string]any{
		"operate_type": "MailOperateType_DELETE_ALL_READED", "mail_id": uint32(0),
	}))
	_, _ = r3MailReadStrictUntil(t, env, peer, 1126)
	notice, _ := r3MailReadStrictUntil(t, env, peer, 1128)
	mailField := r3MailField(t, notice, "mail")
	if notice.Has(mailField) {
		t.Fatalf("delete notice must omit mail: %v", notice)
	}
	if got := r3MailUintField(t, notice, "deleted_mail_id"); got != 42 {
		t.Fatalf("deleted_mail_id = %d, want 42", got)
	}
	kept := env.e.loadMails(pid)
	if len(kept) != 1 || kept[0].MailID != 43 {
		t.Fatalf("remaining mails = %+v, want only mail 43", kept)
	}
}

// TestR3ReceiveMailNoticeStrictExpiry 验证过期邮件从列表清理并推送对应删除通知
//
// TestR3ReceiveMailNoticeStrictExpiry verifies that expired mail is removed from the list and announced for deletion
func TestR3ReceiveMailNoticeStrictExpiry(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(91003)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 93, pid)
	now := time.Now().Unix()
	mails := []PlayerMail{
		{MailID: 44, State: "MailState_UNREAD", Sender: "example", SendTime: now - 2*86400, OverdueDay: 1, Title: "example", Content: "example"},
		{MailID: 45, State: "MailState_UNREAD", Sender: "example", SendTime: now, OverdueDay: 1, Title: "example", Content: "example"},
	}
	if err := env.e.saveMails(pid, mails); err != nil {
		t.Fatalf("seed mails: %v", err)
	}
	env.e.handleGetMails(peer.sess, env.econPacket(t, 1121, map[string]any{}))
	list, _ := r3MailReadStrictUntil(t, env, peer, 1122)
	mailsField := r3MailField(t, list, "mails")
	if !mailsField.IsList() || mailsField.Kind() != protoreflect.MessageKind || list.Get(mailsField).List().Len() != 1 {
		t.Fatalf("1122 must contain only the active mail: %v", list)
	}
	active := list.Get(mailsField).List().Get(0).Message()
	if got := r3MailUintField(t, active, "mail_id"); got != 45 {
		t.Fatalf("active mail_id = %d, want 45", got)
	}
	notice, _ := r3MailReadStrictUntil(t, env, peer, 1128)
	if notice.Has(r3MailField(t, notice, "mail")) || r3MailUintField(t, notice, "deleted_mail_id") != 44 {
		t.Fatalf("expiry notice = %v, want deletion of mail 44 without mail", notice)
	}
}

// TestR3MailRewardsSkipInvalidInstanceConfigurations 验证六类实例配置缺失与未知道具不会进入邮件或发货包
//
// TestR3MailRewardsSkipInvalidInstanceConfigurations verifies that missing configuration for six instance categories and unknown items never reach mail or grant packets
func TestR3MailRewardsSkipInvalidInstanceConfigurations(t *testing.T) {
	t.Parallel()
	env := newEconTestEnv(t)
	const pid = uint32(91004)
	env.econSavePlayer(t, pid, 1)
	peer := env.newEconPeer(t, 94, pid)
	env.e.registerOnlineSession(pid, peer.sess)
	t.Cleanup(func() { env.e.unregisterOnlineSession(pid, peer.sess) })
	if _, ok := env.tables.Items[102]; !ok {
		env.tables.Items[102] = gamedata.ItemDef{ID: 102, BagItemTag: 9}
	}
	invalid := []struct {
		itemID uint32
		tag    int32
	}{
		{990001, 2}, {990002, 3}, {990003, 5}, {990004, 7}, {990005, 53}, {990006, 56},
	}
	rewards := []MailRewardItem{{ItemID: 102, Count: 5}, {ItemID: 990099, Count: 5}}
	for _, entry := range invalid {
		env.tables.Items[entry.itemID] = gamedata.ItemDef{ID: entry.itemID, BagItemTag: entry.tag}
		rewards = append(rewards, MailRewardItem{ItemID: entry.itemID, Count: 5})
	}
	mail := PlayerMail{
		MailID: 46, State: "MailState_UNCLAIM", Sender: "example", SendTime: time.Now().Unix(),
		Title: "example", Content: "example", Rewards: rewards,
	}
	if err := env.e.GrantMail(pid, mail); err != nil {
		t.Fatalf("GrantMail with dirty rewards: %v", err)
	}
	notice, _ := r3MailReadStrictUntil(t, env, peer, 1128)
	brief := notice.Get(r3MailField(t, notice, "mail")).Message()
	rewardField := r3MailField(t, brief, "reward")
	if got := brief.Get(rewardField).List().Len(); got != 1 {
		t.Fatalf("1128 reward count = %d, want only the valid currency item", got)
	}

	dirty := mail
	dirty.MailID = 47
	dirty.Rewards = rewards
	if err := env.e.saveMails(pid, []PlayerMail{dirty}); err != nil {
		t.Fatalf("seed dirty archived mail: %v", err)
	}
	env.e.handleOperateMails(peer.sess, env.econPacket(t, 1125, map[string]any{
		"operate_type": "MailOperateType_CLAIM_ALL", "mail_id": uint32(0),
	}))
	rsp, seen := r3MailReadStrictUntil(t, env, peer, 1126)
	claimField := r3MailField(t, rsp, "claim_result")
	if !claimField.IsList() || rsp.Get(claimField).List().Len() != 1 {
		t.Fatalf("claim_result must contain only the valid currency item: %v", rsp)
	}
	foundPack := false
	for _, frame := range seen {
		if string(frame.Descriptor().Name()) != "PackNotice" {
			continue
		}
		itemsField := r3MailField(t, frame, "items")
		items := frame.Get(itemsField).List()
		if items.Len() != 1 {
			t.Fatalf("1400 items = %d, want only the valid currency item", items.Len())
		}
		detail := items.Get(0).Message()
		mainItem := detail.Get(r3MailField(t, detail, "mainItem")).Message()
		if got := r3MailUintField(t, mainItem, "itemId"); got != 102 {
			t.Fatalf("1400 itemId = %d, want 102", got)
		}
		foundPack = true
	}
	if !foundPack {
		t.Fatal("1400 PackNotice not received before 1126")
	}
	for _, reward := range rewards[1:] {
		if got := env.econBalance(t, pid, reward.ItemID); got != 0 {
			t.Fatalf("invalid item %d was granted with balance %d", reward.ItemID, got)
		}
	}
	if got := env.econBalance(t, pid, 102); got != 5 {
		t.Fatalf("valid currency balance = %d, want 5", got)
	}
}
