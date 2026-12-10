// 本文件实现游戏内聊天控制台的虚拟好友与私聊命令路由
// 默认好友列表在每次应答时于首位插入一个固定编号的虚拟好友，发往该编号的私聊文本交给控制台命令执行器，输出以该虚拟好友的私聊回发
// 虚拟好友不写入好友存档，也不创建玩家档案，删除与拉黑只返回失败状态并给出一条本地化说明，避免把内置联系人当真实好友修改
//
// This file implements the in-game chat console's virtual friend and private-chat command routing
// The default friend list carries a reserved virtual friend first, private messages sent to that ID are routed to the console command executor, and the output is sent back as that virtual friend's private message
// The virtual friend is never written into friend archives or player profiles, and delete or block requests fail with a localized explanation instead of changing real friend data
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
	// VirtualFriendPID 是内置虚拟好友的固定玩家编号，与账号分配序列保留的编号保持一致
	// 该编号不出现在在线会话表、好友存档或玩家档案中，仅存在于好友列表、名片与私聊回包
	//
	// VirtualFriendPID is the fixed player ID of the built-in virtual friend and matches the ID reserved in account allocation
	// The ID appears only in friend lists, profile cards, and private-chat replies, never in the online session table, friend archives, or player profiles
	VirtualFriendPID uint32 = store.ReservedVirtualFriendUID

	// chatConsoleMaxRunesPerMessage 是回发单条私聊文本的最大字符数，分段可避免整段输出超过客户端可接收的单包长度
	//
	// chatConsoleMaxRunesPerMessage caps one reply's rune count so a segmented reply never exceeds the text length a client accepts in one packet
	chatConsoleMaxRunesPerMessage = 200
	// chatConsoleMaxMessages 是单次命令输出最多回发的私聊条数，超出部分截断并追加本地化提示
	//
	// chatConsoleMaxMessages caps how many replies one command may produce, and the remainder is truncated with a localized hint
	chatConsoleMaxMessages = 8
	// chatConsoleMaxCommandRunes 是玩家单条命令文本的字符上限，超长输入直接拒绝执行
	//
	// chatConsoleMaxCommandRunes caps one player command, and longer input is rejected without execution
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

// SetChatConsoleExecutor 注册游戏内聊天控制台的命令执行器，未注册时发往虚拟好友的消息只收到不可用提示
//
// SetChatConsoleExecutor registers the command executor of the in-game chat console, and messages to the virtual friend only receive an unavailable hint when none is registered
func (e *Engine) SetChatConsoleExecutor(executor ChatConsoleExecutor) {
	e.chatConsole = executor
}

// chatConsoleText 渲染一条游戏内文案，优先跟随控制台切换后的共享运行时语言，未注入时用引擎构造时的配置语言
//
// chatConsoleText renders one in-game message, following the shared runtime language after a console switch and falling back to the configuration language captured when the engine was built
func (e *Engine) chatConsoleText(key string, args ...any) string {
	return gameMessage(currentMessageLanguage(e.lang), key, args...)
}

// virtualFriendBrief 构造虚拟好友的简要资料，编号与在线状态固定，其余展示字段使用默认有效图标编号
// 该资料不读写玩家档案，因此打开虚拟好友名片不会在存储里生成新账号
//
// virtualFriendBrief builds the virtual friend's brief profile with a fixed ID and online state while other display fields use valid default icon IDs
// It touches no player profile, so opening the virtual friend's card never creates a stored account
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

// virtualFriendChatMessage 构造虚拟好友发出的单条私聊消息，字段名与 1936 的 ChatMsgData 保持一致
//
// virtualFriendChatMessage builds one private-chat message from the virtual friend, matching the ChatMsgData field names carried by 1936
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

// sendVirtualFriendMessage 以虚拟好友身份向玩家回发一条私聊，并写入本次会话的私聊记录供 2014 查询
// 优先复用调用方持有的会话，未提供时再按玩家编号查找在线会话；两者都不可用时不写历史也不创建任何持久化记录
//
// sendVirtualFriendMessage sends one private message to the player as the virtual friend and appends it to the session's private-chat history for 2014 lookups
// It reuses the caller's session when given and otherwise looks up the online session by player ID, writing no history and creating no persisted record when neither exists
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

// handleChatConsoleCommand 把玩家发往虚拟好友的私聊文本交给命令执行器，并把输出分段回发
// 发送者被禁言时 1933 入口已经拦截，本函数不再重复判定禁言
//
// handleChatConsoleCommand hands a private message addressed to the virtual friend to the command executor and sends the output back in segments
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

// splitChatConsoleOutput 把命令输出切成不超过 limit 个字符的私聊分段，超过 maxMessages 段时截断并追加提示
// 分段优先在换行处切开，窗口内没有换行时按字符数硬切；空白输出与空分段不产生消息
//
// splitChatConsoleOutput cuts command output into private messages of at most limit runes and truncates beyond maxMessages with a notice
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
			// When the notice fills the limit on its own, the last segment is replaced so the reply count never exceeds the cap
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

// appendChunk 追加非空分段并去掉分段末尾的换行，保持每条私聊文本紧凑
//
// appendChunk appends a non-empty segment after trimming trailing newlines so each private message stays compact
func appendChunk(chunks []string, chunk string) []string {
	chunk = strings.TrimRight(chunk, "\n")
	if strings.TrimSpace(chunk) == "" {
		return chunks
	}
	return append(chunks, chunk)
}

// isVirtualFriendPID 判断编号是否为内置虚拟好友，供好友操作与名片构造走只读分支
//
// isVirtualFriendPID reports whether an ID is the built-in virtual friend so friend operations and profile cards take the read-only branch
func isVirtualFriendPID(pid uint32) bool {
	return pid == VirtualFriendPID
}

// friendListIDs 把好友来源集合展开为升序编号，默认好友列表在首位插入内置虚拟好友
// 来源中即便混入虚拟编号也只输出一次，避免历史存档脏数据造成重复条目
//
// friendListIDs expands a friend source set into ascending IDs and prepends the built-in virtual friend for the default friend list
// A virtual ID already present in the source is emitted once, so legacy dirty archives cannot duplicate the entry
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
