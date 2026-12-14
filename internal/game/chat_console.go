// 本文件实现游戏内聊天控制台的虚拟好友与私聊命令路由
// 默认好友列表在每次应答时于首位插入一个固定编号的虚拟好友，发往该编号的私聊文本交给控制台命令执行器，输出以该虚拟好友的私聊回发
// 本文件的虚拟好友不写入好友存档，也不创建玩家档案，删除与拉黑只返回失败状态并给出一条本地化说明，避免把内置联系人当真实好友修改
//
// This file implements the in-game chat console's virtual friend and private-chat command routing
// The default friend list carries a reserved virtual friend first, private messages sent to that ID are routed to the console command executor, and the output is sent back as that virtual friend's private message
// The virtual friend in this file is not written into friend archives or player profiles, and delete or block requests fail with a localized explanation instead of changing real friend data
package game

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openfield/internal/netx"
	"openfield/internal/store"
)

const (
	// 该编号不出现在在线会话表、好友存档或玩家档案中，仅存在于好友列表、名片与私聊回包
	//
	// The ID appears only in friend lists, profile cards, and private-chat replies, not in the online session table, friend archives, or player profiles
	VirtualFriendPID uint32 = store.ReservedVirtualFriendUID

	// 分段可避免整段输出超过客户端可接收的单包长度
	//
	// Segmentation keeps a reply within the text length a client accepts in one packet
	chatConsoleMaxRunesPerMessage = 200
	chatConsoleMaxMessages = 8
	chatConsoleMaxCommandRunes = 512
)

// ChatConsoleExecutor 抽取游戏内聊天控制台需要的命令执行能力，由 internal/console 的 Console 实现
// 引擎只依赖该最小接口，避免 internal/game 反向依赖 internal/console 形成循环引用
//
// ChatConsoleExecutor extracts the command execution the in-game chat console needs, implemented by console.Console
// The engine depends only on this minimal interface, keeping internal/game from importing internal/console and creating a cycle
type ChatConsoleExecutor interface {
	ExecuteAs(ctx context.Context, actorUID uint32, line string) (string, error)
}

// 未注册执行器时发往虚拟好友的消息只收到不可用提示
//
// Messages to the virtual friend only receive an unavailable hint when no executor is registered
func (e *Engine) SetChatConsoleExecutor(executor ChatConsoleExecutor) {
	e.chatConsole = executor
}

// 优先跟随控制台切换后的共享运行时语言，未注入时用引擎构造时的配置语言
//
// Follows the shared runtime language after a console switch and falls back to the configuration language captured when the engine was built
func (e *Engine) chatConsoleText(key string, args ...any) string {
	return gameMessage(currentMessageLanguage(e.lang), key, args...)
}

// 该资料不读写玩家档案，因此打开虚拟好友名片不会在存储里生成新账号
//
// It touches no player profile, so opening the virtual friend's card does not create a stored account
func (e *Engine) virtualFriendBrief() map[string]any {
	return map[string]any{
		"playerId":        VirtualFriendPID,
		"nickName":        e.chatConsoleText("chat_console_friend_name"),
		"level":           uint32(1),
		"head":            uint32(defaultDisplayHead),
		"isOnline":        true,
		"lastLoginTime":   "0",
		"sex":             "ESexType_None",
		"teamLeaderBadge": uint32(defaultDisplayBadge),
		"phoneBackground": uint32(defaultDisplayPhoneBackground),
		"sign":            e.chatConsoleText("chat_console_sign"),
		"characterId":     DefaultStarterCharID,
		"createTime":      uint32(0),
		"playerLabel":     VirtualFriendPID,
		"accountType":     int32(16666),
		"birthday":        "",
		"avatarFrame":     uint32(defaultDisplayAvatarFrame),
		"phoneCase":       uint32(defaultDisplayPhoneCase),
	}
}

func (e *Engine) virtualFriendChatMessage(text string) map[string]any {
	return map[string]any{
		"playerId":    VirtualFriendPID,
		"name":        e.chatConsoleText("chat_console_friend_name"),
		"head":        uint32(defaultDisplayHead),
		"avatarFrame": uint32(defaultDisplayAvatarFrame),
		"badge":       uint32(defaultDisplayBadge),
		"sendTime":    strconv.FormatInt(time.Now().UnixMilli(), 10),
		"text":        text,
	}
}

// 写入本次会话的私聊记录供 2014 查询，优先复用调用方持有的会话，无可用会话时不写历史也不创建持久化记录
//
// Appends to the session's private-chat history for 2014 lookups, reuses the caller's session when given, and writes no history or persisted record when no session is available
func (e *Engine) sendVirtualFriendMessage(sess *netx.Session, targetPID uint32, text string) {
	if targetPID == 0 || targetPID == VirtualFriendPID || text == "" {
		return
	}
	targetSess := sess
	if targetSess == nil {
		online, ok := e.getOnlineSession(targetPID)
		if !ok {
			return
		}
		targetSess = online
	}
	if targetSess == nil {
		return
	}
	msgData := e.virtualFriendChatMessage(text)
	e.chatMu.Lock()
	pk := privateChatKey(targetPID, VirtualFriendPID)
	e.privChatHist[pk] = appendChatHistory(e.privChatHist[pk], msgData)
	e.chatMu.Unlock()
	_ = targetSess.SendJSON(1936, 0, map[string]any{
		"status": "StatusCode_OK",
		"type":   "ChatChannel_Private",
		"msg":    msgData,
	})
}

// 发送者被禁言时 1933 入口已经拦截，本函数不再重复判定禁言
//
// The 1933 entry already rejects muted senders, so this function performs no second mute check
func (e *Engine) handleChatConsoleCommand(sess *netx.Session, pid uint32, text string) {
	line := strings.TrimSpace(text)
	if pid == 0 || pid == VirtualFriendPID || line == "" {
		return
	}
	if utf8.RuneCountInString(line) > chatConsoleMaxCommandRunes {
		e.sendVirtualFriendMessage(sess, pid, e.chatConsoleText("chat_console_too_long"))
		return
	}
	executor := e.chatConsole
	if executor == nil {
		e.sendVirtualFriendMessage(sess, pid, e.chatConsoleText("chat_console_unavailable"))
		return
	}
	output, err := executor.ExecuteAs(context.Background(), pid, line)
	if err != nil {
		e.sendVirtualFriendMessage(sess, pid, e.chatConsoleText("chat_console_failed", err))
		return
	}
	for _, chunk := range splitChatConsoleOutput(output, chatConsoleMaxRunesPerMessage, chatConsoleMaxMessages, e.chatConsoleText("chat_console_truncated")) {
		e.sendVirtualFriendMessage(sess, pid, chunk)
	}
}

// 分段优先在换行处切开，窗口内没有换行时按字符数硬切；空白输出与空分段不产生消息
//
// Cuts prefer newlines, fall back to a hard rune cut when no newline is present, and neither blank output nor empty segments produce a message
func splitChatConsoleOutput(text string, limit, maxMessages int, truncatedNotice string) []string {
	if limit <= 0 || maxMessages <= 0 {
		return nil
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.TrimRight(normalized, " \t\n")
	if normalized == "" {
		return nil
	}
	remaining := []rune(normalized)
	chunks := make([]string, 0, maxMessages)
	for len(remaining) > 0 && len(chunks) < maxMessages {
		if len(remaining) <= limit {
			chunks = appendChunk(chunks, string(remaining))
			remaining = nil
			break
		}
		cut := limit
		for i := limit - 1; i > 0; i-- {
			if remaining[i] == '\n' {
				cut = i
				break
			}
		}
		chunks = appendChunk(chunks, string(remaining[:cut]))
		remaining = remaining[cut:]
		for len(remaining) > 0 && remaining[0] == '\n' {
			remaining = remaining[1:]
		}
	}
	if len(remaining) > 0 {
		notice := []rune(truncatedNotice)
		if len(notice) > limit {
			notice = notice[:limit]
		}
		if len(chunks) == 0 {
			return nil
		}
		last := []rune(chunks[len(chunks)-1])
		room := limit - len(notice)
		if room <= 0 {
			// 提示本身占满上限时直接替换最后一段，保证回发条数不超过上限
			//
			// When the notice fills the limit on its own, the last segment is replaced so the reply count stays within the cap
			chunks[len(chunks)-1] = string(notice)
			return chunks
		}
		if len(last) > room {
			last = last[:room]
		}
		chunks[len(chunks)-1] = string(last) + string(notice)
	}
	return chunks
}

func appendChunk(chunks []string, chunk string) []string {
	chunk = strings.TrimRight(chunk, "\n")
	if strings.TrimSpace(chunk) == "" {
		return chunks
	}
	return append(chunks, chunk)
}

// 好友操作与名片构造据此对虚拟好友走只读分支
//
// Friend operations and profile cards branch read-only for the virtual friend
func isVirtualFriendPID(pid uint32) bool {
	return pid == VirtualFriendPID
}

// 来源中的虚拟编号不重复输出，避免历史存档脏数据造成重复条目
//
// A virtual ID in the source is not emitted twice, so legacy dirty archives do not duplicate the entry
func friendListIDs(source map[uint32]bool, injectVirtual bool) []uint32 {
	ids := make([]uint32, 0, len(source)+1)
	for fid := range source {
		if isVirtualFriendPID(fid) {
			continue
		}
		ids = append(ids, fid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if injectVirtual {
		ids = append([]uint32{VirtualFriendPID}, ids...)
	}
	return ids
}
