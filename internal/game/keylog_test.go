// 本文件验证默认报文日志的关键业务白名单，确保默认模式只记录可回溯的玩家行为且解码发生在判定之后
// 测试使用 example 通用占位值与 net.Pipe 会话，全部串行执行以避免全局日志输出与 debug 开关互相干扰
//
// This file verifies the allow-list of key business packets for default-mode logging, ensuring only traceable player actions are logged and decoding happens after the check
// Tests use generic example fixtures and net.Pipe sessions and stay serial to keep the global log output and debug switch isolated
package game

import (
	"bytes"
	"context"
	"log"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openfield/internal/dispatch"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// captureLogs 把标准库日志输出改到内存缓冲区，并在测试结束时恢复原输出
//
// captureLogs redirects the standard library logger into an in-memory buffer and restores the original output at test end
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	original := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(original) })
	return buf
}

// newKeyLogPacket 构造带指定载荷的上行报文
//
// newKeyLogPacket builds one inbound packet carrying the given payload
func newKeyLogPacket(msgID uint32, payload []byte) netx.Packet {
	return netx.Packet{
		Head:    protocol.PacketHead{MsgID: msgID, PacketID: 1},
		Payload: payload,
	}
}

// TestKeyLogMsgIDsAllowList 以表驱动方式核对白名单命中与未命中
//
// TestKeyLogMsgIDsAllowList checks allow-list hits and misses in a table-driven form
func TestKeyLogMsgIDsAllowList(t *testing.T) {
	t.Parallel()
	cases := []struct {
		msgID uint32
		name  string
		want  bool
	}{
		{1001, "VerifyLoginTokenReq", true},
		{1003, "PlayerLoginReq", true},
		{1009, "PlayerOfflineReq", true},
		{1201, "ChangeSceneChannelReq", true},
		{1525, "UnlockWorldLevelReq", true},
		{1527, "ChangeWorldLevelReq", true},
		{2315, "TransmitSceneReq", true},
		{2511, "SceneTransmitReq", true},
		{1930, "ChangeChatChannelReq", true},
		{1933, "SendChatMsgReq", true},
		{1743, "CollectionRewardReq", true},
		{1745, "TreasureBoxOpenReq", true},
		{1747, "TreasureBoxPickupReq", true},
		{1749, "PickupReq", true},
		{1751, "GatherReq", true},
		{4521, "TreasureDigReq", true},
		{1445, "GachaReq", true},
		{1447, "GachaFullPickReq", true},
		{1677, "ShopBuyReq", true},
		{2101, "CreatePayOrderReq", true},
		{2531, "BuyGameCoinReq", true},
		{2635, "ActivityTurntableDrawReq", true},
		{2689, "WishListBuyReq", true},
		{4543, "ChooseGachaReq", true},
		{1387, "GetLifeAchievementRewardReq", true},
		{1425, "PosterIllustrationRewardReq", true},
		{1481, "GetCharacterAchievementAwardReq", true},
		{1485, "GetCharacterAchievementBadgeAwardReq", true},
		{1531, "PlayerLevelRewardReq", true},
		{1723, "AcceptQuestReq", true},
		{1725, "ClaimQuestRewardReq", true},
		{1755, "GetAchieveGroupAwardReq", true},
		{1759, "GetOneAchieveAwardReq", true},
		{1953, "CharacterDeadReq", true},
		{2151, "UseRedemptionCodeReq", true},
		{2309, "MonthCardRewardReq", true},
		{3001, "InheritCodeUseReq", true},
		{4513, "RecallCodeUseReq", true},
		{1729, "FriendAddReq", true},
		{1731, "FriendDelReq", true},
		{1733, "FriendBlackReq", true},
		{1735, "FriendHandleReq", true},
		{2651, "UseItemFriendIntimacyReq", true},
		{1005, "PlayerMainDataReq", false},
		{1007, "PlayerPingReq", false},
		{1203, "PlayerSceneRecordReq", false},
		{1851, "MonsterDeadReq", false},
		{1919, "SceneInterActionPlayStatusReq", false},
		{1967, "SendActionReq", false},
		{2203, "ClientLogMessageReq", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := keyLogMsgIDs[tc.msgID]
			if got != tc.want {
				t.Fatalf("keyLogMsgIDs[%d] hit = %v, want %v", tc.msgID, got, tc.want)
			}
		})
	}
}

// newKeyLogHarness 构造绑定示例玩家的会话与引擎，并为测试结束注册清理
//
// newKeyLogHarness builds a session bound to an example player and an engine, registering cleanup at test end
func newKeyLogHarness(t *testing.T) (*Engine, *netx.Session, func()) {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	tokens := dispatch.NewTokenStore(st)
	e := NewTestEngine(t, testConfig(t), reg, tokens, st)
	srv, cli := net.Pipe()
	sess := netx.NewSession(73000, srv, reg, 1024, 5*time.Second)
	sess.BindPlayer(1, "example")
	go sess.Run(nil)
	cleanup := func() {
		_ = cli.Close()
		sess.Close()
		_ = st.Close()
	}
	t.Cleanup(cleanup)
	return e, sess, cleanup
}

// TestOnPacketDefaultLogScope 断言默认模式不记录高频只读请求与周期同步，并记录白名单业务请求
//
// TestOnPacketDefaultLogScope asserts that default mode skips high-frequency read and periodic packets while logging allow-listed business requests
func TestOnPacketDefaultLogScope(t *testing.T) {
	originalDebug := netx.DebugEnabled()
	netx.SetDebug(false)
	t.Cleanup(func() { netx.SetDebug(originalDebug) })
	buf := captureLogs(t)
	e, sess, _ := newKeyLogHarness(t)

	e.OnPacket(sess, newKeyLogPacket(1005, nil))
	if strings.Contains(buf.String(), "msg=1005") {
		t.Fatalf("default mode logged high-frequency read request 1005: %s", buf.String())
	}
	e.OnPacket(sess, newKeyLogPacket(1007, nil))
	e.OnPacket(sess, newKeyLogPacket(1203, nil))
	e.OnPacket(sess, newKeyLogPacket(2203, nil))
	if strings.Contains(buf.String(), "msg=1007") || strings.Contains(buf.String(), "msg=1203") || strings.Contains(buf.String(), "msg=2203") {
		t.Fatalf("default mode logged periodic or high-volume packet: %s", buf.String())
	}

	buf.Reset()
	e.OnPacket(sess, newKeyLogPacket(1745, nil))
	if !strings.Contains(buf.String(), "[game]") || !strings.Contains(buf.String(), "msg=1745") {
		t.Fatalf("default mode did not log allow-listed 1745: %s", buf.String())
	}
}

// TestOnPacketDebugLogsAll 断言 debug 模式下包括默认静默报文在内的所有报文都记录
//
// TestOnPacketDebugLogsAll asserts that debug mode logs every packet including the ones silent in default mode
func TestOnPacketDebugLogsAll(t *testing.T) {
	originalDebug := netx.DebugEnabled()
	netx.SetDebug(true)
	t.Cleanup(func() { netx.SetDebug(originalDebug) })
	buf := captureLogs(t)
	e, sess, _ := newKeyLogHarness(t)

	for _, msgID := range []uint32{1005, 1007, 1203, 2203, 1851, 1967, 1745} {
		buf.Reset()
		e.OnPacket(sess, newKeyLogPacket(msgID, nil))
		if !strings.Contains(buf.String(), "[debug]") || !strings.Contains(buf.String(), "msg="+strconv.FormatUint(uint64(msgID), 10)) {
			t.Fatalf("debug mode did not log msg %d: %s", msgID, buf.String())
		}
	}
}

// TestOnPacketDecodeOrder 用损坏载荷验证白名单判定先于反序列化
// 非白名单报文喂入损坏载荷时不应出现解码路径产物
// 白名单报文喂入相同载荷时应进入解码路径并记录该报文
//
// TestOnPacketDecodeOrder uses malformed payloads to verify that the allow-list check precedes decoding
// A non-allow-listed packet with a malformed body must produce no decoding-path artifacts
// An allow-listed packet with the same body must enter the decoding path and still log the packet
func TestOnPacketDecodeOrder(t *testing.T) {
	originalDebug := netx.DebugEnabled()
	netx.SetDebug(false)
	t.Cleanup(func() { netx.SetDebug(originalDebug) })
	buf := captureLogs(t)
	e, sess, _ := newKeyLogHarness(t)

	malformed := []byte{0xff, 0xff, 0xff}
	e.OnPacket(sess, newKeyLogPacket(1005, malformed))
	if strings.Contains(buf.String(), "msg=1005") {
		t.Fatalf("non-allow-listed packet reached the logging and decoding path: %s", buf.String())
	}

	buf.Reset()
	e.OnPacket(sess, newKeyLogPacket(1745, malformed))
	if !strings.Contains(buf.String(), "msg=1745") {
		t.Fatalf("allow-listed packet did not enter the logging path: %s", buf.String())
	}
}
