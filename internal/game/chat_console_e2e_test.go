// 本文件通过真实 1933 私聊报文验证游戏内聊天控制台的命令路由、输出分段、超长截断、未配置执行器与禁言拦截
// 使用 net.Pipe 会话、临时 SQLite 与严格协议编解码，全部测试数据采用 example 通用占位值，容器缺失时由辅助函数跳过
//
// This file drives the real 1933 private-chat packet through the in-game chat console to verify command routing, output segmentation, long-output truncation, the missing-executor hint, and mute interception
// It uses net.Pipe sessions, a temporary SQLite store, and strict protocol encoding with generic example fixtures, and the helpers skip when the container is absent
package game_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"openfield/internal/game"
)

// chatConsoleCallRecord 记录一次聊天控制台命令执行请求
//
// chatConsoleCallRecord records one chat console execution request
type chatConsoleCallRecord struct {
	actor uint32
	line  string
}

// chatConsoleExecutorStub 实现 game.ChatConsoleExecutor，按用例返回固定输出
//
// chatConsoleExecutorStub implements game.ChatConsoleExecutor and returns case-specific output
type chatConsoleExecutorStub struct {
	calls  []chatConsoleCallRecord
	output string
	err    error
}

func (s *chatConsoleExecutorStub) ExecuteAs(_ context.Context, actorUID uint32, line string) (string, error) {
	s.calls = append(s.calls, chatConsoleCallRecord{actor: actorUID, line: line})
	return s.output, s.err
}

// sendVirtualFriendChat 向虚拟好友发送一条私聊并读取 1934 回执
//
// sendVirtualFriendChat sends one private message to the virtual friend and reads the 1934 acknowledgement
func sendVirtualFriendChat(t *testing.T, client *e2eClient, text string) {
	t.Helper()
	client.e2eSend(1933, 1, map[string]any{
		"text":     text,
		"type":     "ChatChannel_Private",
		"playerId": game.VirtualFriendPID,
	})
}

// replyText 取出 1936 私聊通知中的文本
//
// replyText extracts the text carried by a 1936 private-chat notice
func replyText(t *testing.T, frame e2eFrame) string {
	t.Helper()
	msg, ok := frame.body["msg"].(map[string]any)
	if !ok {
		t.Fatalf("1936 msg payload = %v", frame.body)
	}
	text, _ := msg["text"].(string)
	return text
}

// TestChatConsoleRoutesCommandAndRecordsHistory 验证私聊命令交给执行器、以虚拟好友名义回发并写入 2014 私聊记录
//
// TestChatConsoleRoutesCommandAndRecordsHistory verifies a private-chat command reaches the executor, replies as the virtual friend, and lands in the 2014 history
func TestChatConsoleRoutesCommandAndRecordsHistory(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")
	stub := &chatConsoleExecutorStub{output: "hello"}
	h.engine.SetChatConsoleExecutor(stub)

	sendVirtualFriendChat(t, client, "help")
	ack := client.e2eReadUntil(1934)
	if ack.body["status"] != "StatusCode_OK" {
		t.Fatalf("1933 private chat to the virtual friend should be acknowledged: %v", ack.body)
	}
	reply := client.e2eReadUntil(1936)
	msg, ok := reply.body["msg"].(map[string]any)
	if !ok {
		t.Fatalf("1936 msg payload = %v", reply.body)
	}
	if msg["playerId"] != float64(game.VirtualFriendPID) {
		t.Fatalf("reply should come from the virtual friend: %v", msg)
	}
	if name, _ := msg["name"].(string); name == "" {
		t.Fatalf("reply should carry the virtual friend name: %v", msg)
	}
	if text, _ := msg["text"].(string); text != "hello" {
		t.Fatalf("reply text = %q, want hello", text)
	}
	if len(stub.calls) != 1 || stub.calls[0].actor != 100001 || stub.calls[0].line != "help" {
		t.Fatalf("executor calls = %+v", stub.calls)
	}

	client.e2eSend(2013, 2, map[string]any{"targetPlayerId": game.VirtualFriendPID})
	record := client.e2eReadUntil(2014)
	recs, ok := record.body["msgRecord"].([]any)
	if !ok || len(recs) != 2 {
		t.Fatalf("2014 private history = %v", record.body)
	}
	first := recs[0].(map[string]any)
	second := recs[1].(map[string]any)
	if first["text"] != "help" || second["text"] != "hello" {
		t.Fatalf("history order = %v / %v", first["text"], second["text"])
	}
	if second["playerId"] != float64(game.VirtualFriendPID) {
		t.Fatalf("history reply should be attributed to the virtual friend: %v", second)
	}
}

// TestChatConsoleSegmentsLongOutput 验证超过单条上限的输出被拆成多条私聊且不改动内容
//
// TestChatConsoleSegmentsLongOutput verifies output over the per-message limit is split across replies without changing the content
func TestChatConsoleSegmentsLongOutput(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")
	long := strings.Repeat("a", 450)
	h.engine.SetChatConsoleExecutor(&chatConsoleExecutorStub{output: long})

	sendVirtualFriendChat(t, client, "help")
	if ack := client.e2eReadUntil(1934); ack.body["status"] != "StatusCode_OK" {
		t.Fatalf("chat ack = %v", ack.body)
	}
	var parts []string
	for i := 0; i < 3; i++ {
		text := replyText(t, client.e2eReadUntil(1936))
		if utf8.RuneCountInString(text) > 200 {
			t.Fatalf("reply %d carries %d runes", i, utf8.RuneCountInString(text))
		}
		parts = append(parts, text)
	}
	if got := strings.Join(parts, ""); got != long {
		t.Fatalf("segmented output changed content: %d vs %d runes", utf8.RuneCountInString(got), utf8.RuneCountInString(long))
	}
}

// TestChatConsoleTruncatesExcessOutput 验证超过回发条数上限的输出被截断并追加本地化提示
//
// TestChatConsoleTruncatesExcessOutput verifies output beyond the reply cap is truncated with a localized notice
func TestChatConsoleTruncatesExcessOutput(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")
	h.engine.SetChatConsoleExecutor(&chatConsoleExecutorStub{output: strings.Repeat("b", 2000)})

	sendVirtualFriendChat(t, client, "help")
	if ack := client.e2eReadUntil(1934); ack.body["status"] != "StatusCode_OK" {
		t.Fatalf("chat ack = %v", ack.body)
	}
	last := ""
	for i := 0; i < 8; i++ {
		last = replyText(t, client.e2eReadUntil(1936))
	}
	if !strings.HasSuffix(last, "output too long, truncated") {
		t.Fatalf("last reply should carry the truncation notice: %q", last)
	}
}

// TestChatConsoleUnavailableWithoutExecutor 验证未注册执行器时回发本地化不可用提示且不投递给任何真实会话
//
// TestChatConsoleUnavailableWithoutExecutor verifies a missing executor yields the localized unavailable hint without delivering to a real session
func TestChatConsoleUnavailableWithoutExecutor(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")

	sendVirtualFriendChat(t, client, "help")
	if ack := client.e2eReadUntil(1934); ack.body["status"] != "StatusCode_OK" {
		t.Fatalf("chat ack = %v", ack.body)
	}
	text := replyText(t, client.e2eReadUntil(1936))
	if !strings.Contains(text, "chat console is unavailable") {
		t.Fatalf("unavailable reply = %q", text)
	}
}

// TestChatConsoleRejectsOverlongCommand 验证超长命令直接拒绝且不调用执行器
//
// TestChatConsoleRejectsOverlongCommand verifies an overlong command is rejected without reaching the executor
func TestChatConsoleRejectsOverlongCommand(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")
	stub := &chatConsoleExecutorStub{output: "unused"}
	h.engine.SetChatConsoleExecutor(stub)

	sendVirtualFriendChat(t, client, strings.Repeat("c", 600))
	if ack := client.e2eReadUntil(1934); ack.body["status"] != "StatusCode_OK" {
		t.Fatalf("chat ack = %v", ack.body)
	}
	text := replyText(t, client.e2eReadUntil(1936))
	if !strings.Contains(text, "Command is too long") {
		t.Fatalf("overlong reply = %q", text)
	}
	if len(stub.calls) != 0 {
		t.Fatalf("overlong command must not reach the executor: %+v", stub.calls)
	}
}

// TestMutedPlayerCannotReachChatConsole 验证禁言玩家发往虚拟好友的私聊在 1933 入口就被拦截
//
// TestMutedPlayerCannotReachChatConsole verifies a muted player's private message is intercepted at the 1933 entry before the chat console
func TestMutedPlayerCannotReachChatConsole(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")
	stub := &chatConsoleExecutorStub{output: "unused"}
	h.engine.SetChatConsoleExecutor(stub)
	if _, err := h.engine.MutePlayer(context.Background(), 100001, time.Hour, false); err != nil {
		t.Fatalf("mute player: %v", err)
	}

	sendVirtualFriendChat(t, client, "help")
	ack := client.e2eReadUntil(1934)
	if ack.body["status"] != "StatusCode_MUTED_PLAYER_CHAT_FAIL" {
		t.Fatalf("muted chat status = %v", ack.body["status"])
	}
	if len(stub.calls) != 0 {
		t.Fatalf("muted player must not reach the chat console: %+v", stub.calls)
	}
}
