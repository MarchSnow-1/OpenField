// 本文件实现服务端控制台的权限管理命令，提供 op、deop 与 perm（含 grant/revoke 子命令）入口
// 服务端控制台本身视为最高权限，命令不校验调用者权限，避免没有管理员时无法授予管理员
// 判定的消费方是后续游戏内聊天控制台，本文件不引入 netx 会话或协议处理
// 命令文案复用 i18n.go 的查表渲染，输出语言与主命令一致
//
// This file implements the server console permission commands: op, deop, and perm with its grant and revoke subcommands
// The server console is treated as privileged, so these commands do not check the caller, avoiding a deadlock when no admin exists
// The checks are consumed by the future in-game chat console, so this file pulls in no netx session or protocol handling
// Command messages reuse the lookup tables in i18n.go, so the output language matches the main commands
package console

import (
	"context"
	"strconv"
	"strings"

	"openfield/internal/permission"
)

// PermissionService 抽取控制台需要的权限操作，便于测试时替换实现
//
// PermissionService extracts the permission operations used by the console so tests can substitute an implementation
type PermissionService interface {
	Grant(ctx context.Context, uid uint32, nodeID string) error
	Revoke(ctx context.Context, uid uint32, nodeID string) error
	ListGrants(ctx context.Context, uid uint32) ([]permission.Node, error)
	Nodes() []permission.Node
}

// NewWithPermissions 创建绑定目标引擎与权限管理器的控制台实例
// 未指定语言时按 en-US 初始化，未注入权限管理器时权限命令返回未启用提示
//
// NewWithPermissions creates a console bound to the engine and a permission manager
// It initializes the language to en-US when none is given, and permission commands report that the system is disabled without a manager
func NewWithPermissions(target Target, permissions PermissionService) *Console {
	return NewWithLanguageAndPermissions(target, string(LangEnUS), permissions)
}

// NewWithLanguageAndPermissions 创建控制台实例并设置初始语言与权限管理器
// 空串或未支持的语言取值回落到 en-US，运行时 language 命令可覆盖该初始值
// 权限注入叠加在语言状态之上，不影响既有命令的查表渲染
//
// NewWithLanguageAndPermissions creates a Console with an initial language and a permission manager
// An empty or unsupported language falls back to en-US, and the runtime language command overrides this initial value
// Permission injection layers on top of the language state without changing how existing commands render messages
func NewWithLanguageAndPermissions(target Target, rawLanguage string, permissions PermissionService) *Console {
	return &Console{target: target, lang: languageState{lang: ResolveLanguage(rawLanguage)}, permissions: permissions}
}

// cmdOp 把指定 uid 授予内置管理员节点，参数缺失或 UID 非法时只返回用法提示
//
// cmdOp grants the built-in administrator node to uid, returning a usage hint for missing or invalid arguments
func (c *Console) cmdOp(args []string) string {
	uid, hint := c.parsePermissionUID(args, "op <uid>")
	if hint != "" {
		return hint
	}
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	if err := c.permissions.Grant(context.Background(), uid, permission.RootNodeID); err != nil {
		return c.t("perm_grant_failed", err)
	}
	return c.t("perm_grant_ok", uid)
}

// cmdDeop 撤销指定 uid 的内置管理员节点，其他已授予节点不受影响
//
// cmdDeop revokes the built-in administrator node from uid and leaves other granted nodes untouched
func (c *Console) cmdDeop(args []string) string {
	uid, hint := c.parsePermissionUID(args, "deop <uid>")
	if hint != "" {
		return hint
	}
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	if err := c.permissions.Revoke(context.Background(), uid, permission.RootNodeID); err != nil {
		return c.t("perm_revoke_failed", err)
	}
	return c.t("perm_revoke_ok", uid)
}

// cmdPerm 不带 uid 时列出权限树定义，带 uid 时列出该玩家直接授予的节点
// 服务端控制台没有玩家身份，查询自身权限由后续游戏内聊天控制台传入自己的 uid
//
// cmdPerm lists the tree definition without a uid and the nodes directly granted to a player with a uid
// The server console has no player identity, so the future in-game chat console passes its own uid for self lookup
func (c *Console) cmdPerm(args []string) string {
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "grant":
			return c.cmdPermNode("grant", args[1:])
		case "revoke":
			return c.cmdPermNode("revoke", args[1:])
		}
	}
	if len(args) > 1 {
		return c.t("perm_usage_self")
	}
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	nodes := c.permissions.Nodes()
	if len(args) == 0 {
		var b strings.Builder
		b.WriteString(c.t("perm_tree_header", len(nodes)) + "\n")
		parentNone := c.t("perm_parent_none")
		for _, node := range nodes {
			parent := node.Parent
			if parent == "" {
				parent = parentNone
			}
			b.WriteString(c.t("perm_tree_columns", node.ID, parent, c.permissionNodeName(node)) + "\n")
		}
		return strings.TrimRight(b.String(), "\n")
	}

	rawUID, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || rawUID == 0 {
		return c.t("perm_invalid_uid", args[0])
	}
	uid := uint32(rawUID)
	granted, err := c.permissions.ListGrants(context.Background(), uid)
	if err != nil {
		return c.t("perm_list_failed", err)
	}
	if len(granted) == 0 {
		return c.t("perm_none_granted", uid)
	}
	var b strings.Builder
	b.WriteString(c.t("perm_granted_header", uid, len(granted)) + "\n")
	for _, node := range granted {
		b.WriteString(c.t("perm_granted_line", node.ID, c.permissionNodeName(node)) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// cmdPermNode 处理 perm grant/revoke 的 uid 与节点参数，节点不存在或存储失败时返回错误提示
//
// cmdPermNode handles uid and node arguments for perm grant/revoke and reports unknown nodes or storage failures
func (c *Console) cmdPermNode(action string, args []string) string {
	if len(args) != 2 {
		return c.t("perm_usage_" + action)
	}
	rawUID, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || rawUID == 0 {
		return c.t("perm_invalid_uid", args[0])
	}
	nodeID := strings.TrimSpace(args[1])
	if nodeID == "" {
		return c.t("perm_usage_" + action)
	}
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	uid := uint32(rawUID)
	if action == "grant" {
		if err := c.permissions.Grant(context.Background(), uid, nodeID); err != nil {
			return c.t("perm_node_grant_failed", nodeID, err)
		}
		return c.t("perm_node_grant_ok", uid, nodeID)
	}
	if err := c.permissions.Revoke(context.Background(), uid, nodeID); err != nil {
		return c.t("perm_node_revoke_failed", nodeID, err)
	}
	return c.t("perm_node_revoke_ok", uid, nodeID)
}

// permissionHelp 返回新增权限命令的帮助条目，参数不属于这些命令时返回 ok=false
//
// permissionHelp returns help entries for the new permission commands and ok=false for other topics
func (c *Console) permissionHelp(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch strings.ToLower(args[0]) {
	case "op":
		return strings.Join([]string{c.t("help_op_usage"), c.t("help_op_desc")}, "\n"), true
	case "deop":
		return strings.Join([]string{c.t("help_deop_usage"), c.t("help_deop_desc")}, "\n"), true
	case "perm", "perms", "permissions":
		return strings.Join([]string{
			c.t("help_perm_usage"), c.t("help_perm_desc"),
			c.t("help_perm_grant_usage"), c.t("help_perm_revoke_usage"),
		}, "\n"), true
	default:
		return "", false
	}
}

// permissionNodeName 按节点标识渲染本地化名称，未知节点回落到节点自带名称
// 内置节点在 permission 包中只保留英文标识名，本地化名称由本表提供
//
// permissionNodeName renders a localized name from the node ID and falls back to the node name for unknown IDs
// Built-in nodes keep only an English identifier in the permission package, and the localized names come from this table
func (c *Console) permissionNodeName(node permission.Node) string {
	key := "perm_node_" + strings.ReplaceAll(node.ID, ".", "_")
	if name := c.t(key); name != key {
		return name
	}
	return node.Name
}

// parsePermissionUID 解析单个正整数 UID，返回 uid 与用法或错误提示
//
// parsePermissionUID parses one positive integer uid and returns the uid plus a usage or error hint
func (c *Console) parsePermissionUID(args []string, usage string) (uint32, string) {
	if len(args) != 1 {
		return 0, c.t("perm_usage_self_syntax", usage)
	}
	rawUID, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || rawUID == 0 {
		return 0, c.t("perm_invalid_uid", args[0])
	}
	return uint32(rawUID), ""
}
