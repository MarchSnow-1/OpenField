// 本文件实现游戏内聊天控制台的命令入口，按统一的 admin.* 节点分级校验后交给既有命令分派器
// 公共命令 help、ping 与 perm check 由内置默认组授予，未额外授权的玩家也能使用；其余命令按功能节点或权限组控制
// 服务端运维命令（quit/exit/stop/language/lang）永不进入聊天控制台，帮助输出按执行者实际权限过滤
//
// This file implements the in-game chat console command entry, grading commands through the unified admin.* nodes before handing them to the existing dispatcher
// Public commands help, ping, and perm check come from the built-in default group so unprivileged players can use them, while other commands follow their functional node or group
// Server operations (quit/exit/stop/language/lang) never enter the chat console, and help output is filtered by the caller's actual permissions
package console

import (
	"context"
	"strings"

	"openfield/internal/permission"
)

// chatHelpEntry 描述聊天控制台帮助根列表中的一条命令及其帮助键
//
// chatHelpEntry describes one command and its help key in the chat console help root
type chatHelpEntry struct {
	command string
	keys    []string
}

// chatHelpEntries 按显示顺序列出聊天控制台可提供的命令，help 与 ping 之外按功能分组
// 每条命令在执行时仍由 ChatCommandNode 与权限判定决定是否对当前执行者可见
//
// chatHelpEntries lists the commands the chat console can offer in display order, grouped by function apart from help and ping
// Whether a command is visible to the current caller is still decided by ChatCommandNode and the permission check at run time
var chatHelpEntries = []chatHelpEntry{
	{command: "help", keys: []string{"help_help"}},
	{command: "ping", keys: []string{"help_ping"}},
	{command: "online", keys: []string{"help_online"}},
	{command: "give", keys: []string{"help_give"}},
	{command: "ls", keys: []string{"help_ls"}},
	{command: "tp", keys: []string{"help_root_tp_world", "help_root_tp_channel", "help_root_tp_short"}},
	{command: "account", keys: []string{"help_account"}},
	{command: "photo", keys: []string{"help_photo"}},
	{command: "tps", keys: []string{"help_tps"}},
	{command: "op", keys: []string{"help_op"}},
	{command: "deop", keys: []string{"help_deop"}},
	{command: "perm", keys: []string{"help_perm"}},
	{command: "mute", keys: []string{"help_mute"}},
	{command: "unmute", keys: []string{"help_unmute"}},
	{command: "debug", keys: []string{"help_debug"}},
}

// ChatCommandNode 返回一行命令在游戏内聊天控制台中需要的权限节点
// 空节点表示由命令处理器自行校验（perm 查询与本地公开错误提示），第二个返回值为 false 表示该命令不提供给聊天控制台
//
// ChatCommandNode returns the permission node one command line needs in the in-game chat console
// An empty node means the command handler validates the caller itself (perm queries and local public errors), and a false second result marks a command the chat console does not offer
func ChatCommandNode(line string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return "", true
	}
	switch strings.ToLower(fields[0]) {
	case "help", "?":
		return permission.HelpNodeID, true
	case "ping":
		return permission.PingNodeID, true
	case "online", "list":
		return permission.OnlineNodeID, true
	case "ls":
		return permission.LsNodeID, true
	case "tps", "status":
		return permission.TpsNodeID, true
	case "mute":
		return permission.ChatMuteNodeID, true
	case "unmute":
		return permission.ChatUnmuteNodeID, true
	case "give":
		return permission.GiveNodeID, true
	case "tp":
		return permission.TpNodeID, true
	case "account", "acc":
		return permission.AccountNodeID, true
	case "photo", "photoreset":
		return permission.PhotoNodeID, true
	case "debug":
		return permission.DebugNodeID, true
	case "op", "deop":
		return permission.OpNodeID, true
	case "perm", "perms", "permissions":
		return "", true
	case "quit", "exit", "stop", "language", "lang":
		return "", false
	default:
		return "", true
	}
}

// ExecuteAs 以指定玩家身份执行一行聊天控制台命令，返回回发给玩家的展示文本
// perm 查询与权限管理命令由处理器按调用者与目标做细粒度判定，help 输出只列出调用者实际可执行的命令
//
// ExecuteAs runs one chat console command for the given player and returns the text sent back to that player
// Permission queries and management commands are validated per caller and target in their handlers, and help lists only commands the caller can actually run
func (c *Console) ExecuteAs(ctx context.Context, actorUID uint32, line string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return "", nil
	}
	cmd := strings.ToLower(fields[0])
	node, available := ChatCommandNode(line)
	if !available {
		return c.t("chat_command_unavailable", cmd), nil
	}
	if cmd == "perm" || cmd == "perms" || cmd == "permissions" {
		return c.cmdPermFromChat(ctx, actorUID, fields[1:]), nil
	}
	if node != "" {
		ok, err := c.actorHasNode(ctx, actorUID, node)
		if err != nil {
			return c.t("chat_permission_error", err), nil
		}
		if !ok {
			return c.t("chat_permission_denied", node), nil
		}
	}
	if cmd == "help" || cmd == "?" {
		return c.chatHelp(ctx, actorUID, fields[1:]), nil
	}
	out, quit := c.execute(actorUID, line)
	if quit {
		// 退出别名已在 ChatCommandNode 拦截，这里再兜底一次，聊天控制台不会把关闭请求传回调用方
		//
		// Exit aliases are already rejected by ChatCommandNode, and this second guard keeps the chat console from ever returning a shutdown request
		return c.t("chat_command_unavailable", cmd), nil
	}
	return out, nil
}

// chatHelp 渲染按执行者权限过滤的帮助：无参时只列出可执行命令，带命令名时只展开有权限的详情
// 无权限命令与未知命令都返回未知帮助提示，避免向普通玩家暴露不可用的命令入口
//
// chatHelp renders permission-filtered help: without arguments it lists runnable commands, and with a command it expands only an authorized detail
// Unauthorized and unknown commands both return the unknown-topic hint so unavailable command entries are not exposed to ordinary players
func (c *Console) chatHelp(ctx context.Context, actorUID uint32, args []string) string {
	if len(args) == 0 {
		lines := []string{c.t("chat_help_title")}
		for _, entry := range chatHelpEntries {
			allowed, err := c.actorCanRunCommand(ctx, actorUID, entry.command)
			if err != nil || !allowed {
				continue
			}
			for _, key := range entry.keys {
				lines = append(lines, c.t(key))
			}
		}
		return strings.Join(lines, "\n")
	}
	topic := strings.ToLower(args[0])
	if !c.actorCanSeeHelpTopic(ctx, actorUID, topic) {
		return c.t("help_unknown", args[0])
	}
	if topic == "perm" || topic == "perms" || topic == "permissions" {
		return c.chatPermHelp(ctx, actorUID)
	}
	return c.cmdHelp(args)
}

// actorCanRunCommand 判断执行者能否运行某条命令，命令必须对聊天控制台可用且具备所需节点
//
// actorCanRunCommand reports whether the caller can run a command that the chat console offers and the caller holds its node
func (c *Console) actorCanRunCommand(ctx context.Context, actorUID uint32, command string) (bool, error) {
	node, available := ChatCommandNode(command)
	if !available {
		return false, nil
	}
	if node == "" {
		// perm 与未知命令由处理器或公开提示兜底，help 过滤时只承认明确可用的 perm 查询
		//
		// perm and unknown commands rely on their handlers or public hints, so help filtering only accepts explicit perm queries
		if command == "perm" || command == "perms" || command == "permissions" {
			return c.actorHasAnyNode(ctx, actorUID, permission.PermCheckNodeID, permission.PermNodeID, permission.PermNodeAddNodeID, permission.PermNodeDelNodeID, permission.PermGroupAddNodeID, permission.PermGroupDelNodeID, permission.PermCheckAllNodeID)
		}
		return false, nil
	}
	return c.actorHasNode(ctx, actorUID, node)
}

// actorCanSeeHelpTopic 判断帮助主题是否可展开，未知主题与无权限主题都返回 false
//
// actorCanSeeHelpTopic reports whether a help topic may expand, returning false for unknown topics and topics without a grant
func (c *Console) actorCanSeeHelpTopic(ctx context.Context, actorUID uint32, topic string) bool {
	switch topic {
	case "help", "?":
		return true
	case "ping", "online", "give", "ls", "tp", "account", "acc", "photo", "photoreset", "tps", "status",
		"mute", "unmute", "op", "deop", "debug", "perm", "perms", "permissions":
		allowed, err := c.actorCanRunCommand(ctx, actorUID, topic)
		return err == nil && allowed
	default:
		return false
	}
}

// actorHasAnyNode 判断执行者是否具备给定节点中的任意一个，读取失败按无权限处理
//
// actorHasAnyNode reports whether the caller holds any of the nodes, treating a read failure as no grant
func (c *Console) actorHasAnyNode(ctx context.Context, actorUID uint32, nodes ...string) (bool, error) {
	for _, node := range nodes {
		ok, err := c.actorHasNode(ctx, actorUID, node)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// actorHasNode 判定玩家是否具备指定权限节点，未注入权限服务或玩家编号无效时按无权限处理
//
// actorHasNode reports whether the player holds the node, treating a missing permission service or an invalid player ID as no grant
func (c *Console) actorHasNode(ctx context.Context, actorUID uint32, node string) (bool, error) {
	if actorUID == 0 || node == "" || c.permissions == nil {
		return false, nil
	}
	return c.permissions.Has(ctx, actorUID, node)
}
