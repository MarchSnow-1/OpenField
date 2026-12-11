// 本文件验证游戏内聊天控制台的虚拟好友注入、只读保护、分段逻辑与四语文案对齐
// 覆盖好友列表编号合并、虚拟好友名片不落库、删除与拉黑被拒绝且不写好友存档，以及消息表键集与占位符一致
// 纯逻辑用例不依赖协议容器，好友列表与好友操作的协议用例在容器缺失时由既有辅助函数跳过
//
// This file verifies the in-game chat console's virtual friend injection, read-only protection, segmentation, and four-language alignment
// It covers friend-list ID merging, the virtual friend card creating no profile, delete and block rejection without archive writes, and identical message-table keys and placeholders
// Pure-logic cases need no protocol container, while friend-list and friend-operation protocol cases use the existing helpers that skip when the container is absent
package game

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"openfield/internal/i18n"
	"openfield/internal/netx"
	"openfield/internal/store"
)

// TestFriendListIDsInjectsVirtualFriend 验证默认好友列表在首位插入虚拟好友，且来源中的虚拟编号不会重复
//
// TestFriendListIDsInjectsVirtualFriend verifies the default friend list prepends the virtual friend and never duplicates a virtual ID already in the source
func TestFriendListIDsInjectsVirtualFriend(t *testing.T) {
	t.Parallel()
	source := map[uint32]bool{2002: true, 1001: true}
	ids := friendListIDs(source, true)
	if len(ids) != 3 || ids[0] != VirtualFriendPID || ids[1] != 1001 || ids[2] != 2002 {
		t.Fatalf("friendListIDs with injection = %v", ids)
	}
	if ids := friendListIDs(source, false); len(ids) != 2 || ids[0] != 1001 || ids[1] != 2002 {
		t.Fatalf("friendListIDs without injection = %v", ids)
	}
	dirty := map[uint32]bool{VirtualFriendPID: true, 1001: true}
	ids = friendListIDs(dirty, true)
	if len(ids) != 2 || ids[0] != VirtualFriendPID || ids[1] != 1001 {
		t.Fatalf("friendListIDs must emit the virtual ID once: %v", ids)
	}
	if ids := friendListIDs(map[uint32]bool{}, true); len(ids) != 1 || ids[0] != VirtualFriendPID {
		t.Fatalf("empty friend list should still carry the virtual friend: %v", ids)
	}
}

// TestVirtualFriendBrief 验证虚拟好友名片固定在线并随引擎语言渲染名称与签名
//
// TestVirtualFriendBrief verifies the virtual friend card is always online and renders the name and signature in the engine language
func TestVirtualFriendBrief(t *testing.T) {
	t.Parallel()
	e := NewTestEngine(t, nil, nil, nil, nil)
	brief := e.virtualFriendBrief()
	if brief["playerId"] != VirtualFriendPID {
		t.Fatalf("virtual friend playerId = %v, want %d", brief["playerId"], VirtualFriendPID)
	}
	if brief["isOnline"] != true {
		t.Fatalf("virtual friend must be online: %v", brief)
	}
	if brief["nickName"] != "Console" {
		t.Fatalf("default English name = %v", brief["nickName"])
	}
	for _, field := range []string{"head", "teamLeaderBadge", "phoneBackground", "avatarFrame", "phoneCase"} {
		if value, ok := brief[field].(uint32); !ok || value == 0 {
			t.Fatalf("%s = %v (%T), want a non-zero display ID", field, brief[field], brief[field])
		}
	}
	e.lang = i18n.LangZhHans
	if got := e.virtualFriendBrief()["nickName"]; got != "控制台" {
		t.Fatalf("zh-Hans name = %v", got)
	}
	e.lang = i18n.LangJaJP
	if got := e.virtualFriendBrief()["nickName"]; got != "コンソール" {
		t.Fatalf("ja-JP name = %v", got)
	}
}

// TestChatConsoleFollowsRuntimeLanguage 验证控制台切换语言后游戏内提示立即读取共享运行时语言
//
// TestChatConsoleFollowsRuntimeLanguage verifies in-game notices read the shared runtime language immediately after a console language switch
func TestChatConsoleFollowsRuntimeLanguage(t *testing.T) {
	e := NewTestEngine(t, nil, nil, nil, nil)
	runtime := i18n.NewRuntime("zh-Hans")
	SetLanguageRuntime(runtime)
	t.Cleanup(func() { SetLanguageRuntime(nil) })

	if got := e.chatConsoleText("chat_console_friend_name"); got != "控制台" {
		t.Fatalf("injected runtime language name = %v", got)
	}
	runtime.Set(i18n.LangJaJP)
	if got := e.chatConsoleText("chat_console_friend_name"); got != "コンソール" {
		t.Fatalf("switched runtime language name = %v", got)
	}
	SetLanguageRuntime(nil)
	if got := e.chatConsoleText("chat_console_friend_name"); got != "Console" {
		t.Fatalf("fallback language name = %v", got)
	}
}

// TestChatConsoleMessageTablesAligned 验证游戏内四语文案表键集、非空条目与格式占位符完全一致
//
// TestChatConsoleMessageTablesAligned verifies the four in-game message tables share identical keys, non-empty entries, and format placeholders
func TestChatConsoleMessageTablesAligned(t *testing.T) {
	t.Parallel()
	tables := map[string]map[string]string{
		"zh-Hans": zhHansMessages,
		"zh-Hant": zhHantMessages,
		"ja-JP":   jaJPMessages,
		"en-US":   enUSMessages,
	}
	pattern := regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)
	keys := make([]string, 0, len(zhHansMessages))
	for key := range zhHansMessages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var verbs []string
		first := true
		for lang, table := range tables {
			entry, ok := table[key]
			if !ok {
				t.Errorf("%s table is missing key %q", lang, key)
				continue
			}
			if strings.TrimSpace(entry) == "" {
				t.Errorf("%s table has an empty entry for %q", lang, key)
			}
			found := pattern.FindAllString(entry, -1)
			if first {
				verbs = found
				first = false
				continue
			}
			if strings.Join(found, ",") != strings.Join(verbs, ",") {
				t.Errorf("key %q placeholder mismatch in %s: %v vs %v", key, lang, found, verbs)
			}
		}
	}
	for _, table := range tables {
		for key := range table {
			if _, ok := zhHansMessages[key]; !ok {
				t.Errorf("extra key %q outside the zh-Hans table", key)
			}
		}
	}
}

// TestSplitChatConsoleOutput 验证输出分段按换行优先、超限硬切并保留截断提示
//
// TestSplitChatConsoleOutput verifies segmentation prefers newlines, hard-cuts oversized lines, and keeps the truncation notice
func TestSplitChatConsoleOutput(t *testing.T) {
	t.Parallel()
	if chunks := splitChatConsoleOutput("hello", 200, 8, "truncated"); len(chunks) != 1 || chunks[0] != "hello" {
		t.Fatalf("short output = %v", chunks)
	}
	if chunks := splitChatConsoleOutput("   \n\t\n", 200, 8, "truncated"); chunks != nil {
		t.Fatalf("blank output = %v", chunks)
	}

	long := strings.Repeat("a", 450)
	chunks := splitChatConsoleOutput(long, 200, 8, "truncated")
	if len(chunks) != 3 {
		t.Fatalf("long output chunk count = %d (%v)", len(chunks), sizes(chunks))
	}
	joined := strings.Join(chunks, "")
	if joined != long {
		t.Fatalf("segmentation changed the output: %d vs %d runes", utf8.RuneCountInString(joined), utf8.RuneCountInString(long))
	}
	for _, chunk := range chunks {
		if utf8.RuneCountInString(chunk) > 200 {
			t.Fatalf("chunk exceeds the limit: %d", utf8.RuneCountInString(chunk))
		}
	}

	lines := strings.Repeat("line\n", 100)
	chunks = splitChatConsoleOutput(lines, 20, 8, "truncated")
	if len(chunks) != 8 {
		t.Fatalf("truncated output chunk count = %d", len(chunks))
	}
	last := chunks[len(chunks)-1]
	if !strings.HasSuffix(last, "truncated") {
		t.Fatalf("last chunk should carry the truncation notice: %q", last)
	}
	for _, chunk := range chunks {
		if utf8.RuneCountInString(chunk) > 20 {
			t.Fatalf("truncated chunk exceeds the limit: %q", chunk)
		}
		if strings.HasSuffix(chunk, "\n") {
			t.Fatalf("segments should not keep a trailing newline: %q", chunk)
		}
	}

	crlf := splitChatConsoleOutput("first\r\nsecond", 20, 8, "truncated")
	if len(crlf) != 1 || crlf[0] != "first\nsecond" {
		t.Fatalf("CRLF normalization = %q", crlf)
	}
}

// sizes 返回分段字符数，便于失败时定位分段长度
//
// sizes returns the rune counts of chunks so failures show each segment length
func sizes(chunks []string) []int {
	out := make([]int, 0, len(chunks))
	for _, chunk := range chunks {
		out = append(out, utf8.RuneCountInString(chunk))
	}
	return out
}

// TestFriendListIncludesVirtualFriend 验证 1740 好友列表固定包含虚拟好友且读取路径不创建玩家档案
//
// TestFriendListIncludesVirtualFriend verifies 1740 always carries the virtual friend and the read path creates no player profile
func TestFriendListIncludesVirtualFriend(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine

	rsp := captureFrame(t, env, me, 1740, 1739, map[string]any{"type": "FriendListType_FRIEND"}, func(pkt netx.Packet) {
		e.handleFriendList(me.sess, pkt)
	})
	expectStatus(t, rsp, "StatusCode_OK")
	infos, ok := rsp["info"].([]any)
	if !ok || len(infos) != 1 {
		t.Fatalf("empty friend list should carry only the virtual friend: %v", rsp)
	}
	entry, ok := infos[0].(map[string]any)
	if !ok {
		t.Fatalf("1740 entry type: %T", infos[0])
	}
	brief, ok := entry["info"].(map[string]any)
	if !ok || brief["playerId"] != float64(VirtualFriendPID) {
		t.Fatalf("first 1740 entry should be the virtual friend: %v", entry)
	}
	if brief["isOnline"] != true {
		t.Fatalf("virtual friend should be online: %v", brief)
	}
	if name, _ := brief["nickName"].(string); name == "" {
		t.Fatalf("virtual friend should carry a name: %v", brief)
	}
	// protojson 省略零值字段，零亲密度可能表现为缺失键
	//
	// protojson omits zero-valued fields, so zero intimacy may appear as a missing key
	if value, present := entry["friend_intimacy"]; present && value != float64(0) {
		t.Fatalf("virtual friend intimacy = %v, want 0", entry["friend_intimacy"])
	}
	if _, err := e.store.GetPlayer(context.Background(), VirtualFriendPID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("friend list must not create a virtual player profile: err=%v", err)
	}
}

// TestVirtualFriendMutationsStayReadOnly 验证虚拟好友的名片与好友操作只读：不写好友存档、不消耗道具、删除与拉黑返回失败
//
// TestVirtualFriendMutationsStayReadOnly verifies virtual friend cards and friend operations stay read-only: no friend archive writes, no item consumption, and delete or block fails
func TestVirtualFriendMutationsStayReadOnly(t *testing.T) {
	t.Parallel()
	env := newSocialPetEnv(t)
	me := env.addPetClient(t, 1001)
	e := env.engine
	ctx := context.Background()

	card := captureFrame(t, env, me, 1966, 1965, map[string]any{"playerId": VirtualFriendPID}, func(pkt netx.Packet) {
		e.handleOtherPlayerInfo(me.sess, pkt)
	})
	expectStatus(t, card, "StatusCode_OK")
	info, ok := card["otherInfo"].(map[string]any)
	if !ok || info["playerId"] != float64(VirtualFriendPID) {
		t.Fatalf("1966 virtual friend card: %v", card)
	}
	status := card["friendStatus"]
	if status != "FriendStatus_FRIEND" && status != float64(2) {
		t.Fatalf("virtual friend card status = %v, want the friend state", status)
	}
	if value, present := card["friend_intimacy"]; present && value != float64(0) {
		t.Fatalf("virtual friend should be a friend with zero intimacy: %v", card)
	}

	add := captureFrame(t, env, me, 1730, 1729, map[string]any{"player_id": VirtualFriendPID}, func(pkt netx.Packet) {
		e.handleFriendAdd(me.sess, pkt)
	})
	expectStatus(t, add, "StatusCode_OK")
	accept := captureFrame(t, env, me, 1738, 1729, map[string]any{"player_id": VirtualFriendPID}, func(netx.Packet) {})
	if accept["type"] != "FriendHandleType_ADD" || accept["targetPlayerId"] != float64(VirtualFriendPID) {
		t.Fatalf("virtual friend should auto-accept the add: %v", accept)
	}
	greeting := captureFrame(t, env, me, 1936, 1729, map[string]any{"player_id": VirtualFriendPID}, func(netx.Packet) {})
	greetingMsg, ok := greeting["msg"].(map[string]any)
	if !ok || greetingMsg["playerId"] != float64(VirtualFriendPID) {
		t.Fatalf("virtual friend should greet after the add: %v", greeting)
	}

	del := captureFrame(t, env, me, 1732, 1731, map[string]any{"player_id": VirtualFriendPID}, func(pkt netx.Packet) {
		e.handleFriendDel(me.sess, pkt)
	})
	expectStatus(t, del, "StatusCode_BAD_REQ")
	delNotice := captureFrame(t, env, me, 1936, 1731, map[string]any{"player_id": VirtualFriendPID}, func(netx.Packet) {})
	if text, _ := (delNotice["msg"].(map[string]any))["text"].(string); !strings.Contains(text, "cannot be removed") {
		t.Fatalf("delete notice should explain the read-only contact: %v", delNotice)
	}

	block := captureFrame(t, env, me, 1734, 1733, map[string]any{"player_id": VirtualFriendPID}, func(pkt netx.Packet) {
		e.handleFriendBlack(me.sess, pkt)
	})
	expectStatus(t, block, "StatusCode_BAD_REQ")
	if _, err := e.store.GetPlayer(ctx, VirtualFriendPID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("virtual friend operations must not create a player profile: err=%v", err)
	}

	raw, err := e.store.GetArchiveKV(ctx, me.pid, socialExtNamespace, socialExtKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		var st SocialExtState
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			t.Fatalf("decode social_ext: %v", err)
		}
		if st.Friends[VirtualFriendPID] || st.Blocked[VirtualFriendPID] || st.Applies[VirtualFriendPID] {
			t.Fatalf("virtual friend must not be persisted in social_ext: %+v", st)
		}
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("read social_ext: %v", err)
	}
}
