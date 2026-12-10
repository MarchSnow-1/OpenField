// 本文件实现服务端控制台与游戏内聊天控制台共用的权限命令入口
// 服务端本地控制台视为最高权限，聊天控制台则按 admin.perm.* 节点校验节点增删、组成员管理与权限查询
// 权限查询支持自身、admin.perm.check.all 与动态 admin.perm.check.<uid> 三级授权，全部文案经四语表渲染
//
// This file implements the permission command entry shared by the local server console and the in-game chat console
// The local console is privileged, while the chat console checks node edits, group membership, and permission queries against admin.perm.* nodes
// Permission checks support the caller, admin.perm.check.all, and the dynamic admin.perm.check.<uid>, with all text rendered from the four-language tables
package console

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"openfield/internal/game"
	"openfield/internal/permission"
)

// PermissionService 抽取控制台需要的权限操作，便于测试时替换实现
//
// PermissionService extracts the permission operations used by the console so tests can substitute an implementation
type PermissionService interface {
	Grant(ctx context.Context, uid uint32, nodeID string) error
	GrantUntil(ctx context.Context, uid uint32, nodeID string, untilUnix int64) error
	Revoke(ctx context.Context, uid uint32, nodeID string) error
	ListGrants(ctx context.Context, uid uint32) ([]permission.Node, error)
	GrantExpiries(ctx context.Context, uid uint32) (map[string]int64, error)
	Groups(ctx context.Context) ([]permission.Group, error)
	CreateGroup(ctx context.Context, groupID string) error
	DeleteGroup(ctx context.Context, groupID string) error
	GrantGroupNode(ctx context.Context, groupID, nodeID string) error
	RevokeGroupNode(ctx context.Context, groupID, nodeID string) error
	AddGroupMember(ctx context.Context, uid uint32, groupID string) error
	AddGroupMemberUntil(ctx context.Context, uid uint32, groupID string, untilUnix int64) error
	RemoveGroupMember(ctx context.Context, uid uint32, groupID string) error
	PlayerGroups(ctx context.Context, uid uint32) ([]string, error)
	PlayerGroupExpiries(ctx context.Context, uid uint32) (map[string]int64, error)
	Has(ctx context.Context, uid uint32, nodeID string) (bool, error)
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
//
// NewWithLanguageAndPermissions creates a Console with an initial language and a permission manager
// An empty or unsupported language falls back to en-US, and the runtime language command overrides this initial value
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

// cmdPerm 在服务端本地控制台按最高权限处理权限树展示、节点与权限组管理以及权限查询
//
// cmdPerm handles tree displays, node and group management, and permission checks with the local console's privileged access
func (c *Console) cmdPerm(args []string) string {
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	ctx := context.Background()
	if len(args) == 0 {
		return c.chatPermHelp(ctx, 0)
	}
	switch strings.ToLower(args[0]) {
	case "help":
		return c.chatPermHelp(ctx, 0)
	case "ls", "tree":
		return c.permissionTree(c.permissions.Nodes())
	case "check":
		return c.cmdPermCheck(ctx, 0, args[1:], true)
	case "node":
		return c.cmdPermNodeChange(ctx, 0, args[1:], true)
	case "group":
		return c.cmdPermGroupChange(ctx, 0, args[1:], true)
	}
	return c.t("perm_usage")
}

// cmdPermFromChat 在游戏内聊天控制台按调用者权限处理 perm 命令
// perm 查询自身由默认组授权，查询他人需要 admin.perm.check.all 或动态 admin.perm.check.<uid>，管理命令按对应节点校验
//
// cmdPermFromChat handles perm commands in the in-game chat console according to the caller's permissions
// Self checks come from the default group, checking others needs admin.perm.check.all or demo dynamic admin.perm.check.<uid>, and management commands check their nodes
func (c *Console) cmdPermFromChat(ctx context.Context, actorUID uint32, args []string) string {
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	if len(args) == 0 {
		return c.chatPermHelp(ctx, actorUID)
	}
	switch strings.ToLower(args[0]) {
	case "help":
		return c.chatPermHelp(ctx, actorUID)
	case "ls", "tree":
		if !c.chatPermCheck(ctx, actorUID, permission.PermNodeID) {
			return c.t("chat_permission_denied", permission.PermNodeID)
		}
		return c.permissionTree(c.permissions.Nodes())
	case "check":
		return c.cmdPermCheck(ctx, actorUID, args[1:], false)
	case "node":
		if !c.chatPermAny(ctx, actorUID, permission.PermNodeAddNodeID, permission.PermNodeDelNodeID, permission.PermNodeID) {
			return c.t("chat_permission_denied", permission.PermNodeAddNodeID)
		}
		return c.cmdPermNodeChange(ctx, actorUID, args[1:], false)
	case "group":
		if !c.chatPermAny(ctx, actorUID, permission.PermGroupAddNodeID, permission.PermGroupDelNodeID, permission.PermNodeID) {
			return c.t("chat_permission_denied", permission.PermGroupAddNodeID)
		}
		return c.cmdPermGroupChange(ctx, actorUID, args[1:], false)
	}
	return c.t("perm_usage")
}

// cmdPermCheck 渲染目标玩家的有效权限，非特权调用者按自身、查询全部与动态指定 UID 三级节点判定
//
// cmdPermCheck renders the target's effective permissions, where a non-privileged caller is checked against self, check-all, and the dynamic per-UID node
func (c *Console) cmdPermCheck(ctx context.Context, actorUID uint32, args []string, privileged bool) string {
	if len(args) > 1 {
		return c.t("perm_check_usage")
	}
	if privileged && len(args) == 0 {
		return c.t("perm_check_usage")
	}
	target := actorUID
	if len(args) == 1 {
		rawUID, err := strconv.ParseUint(args[0], 10, 32)
		if err != nil || rawUID == 0 {
			return c.t("perm_invalid_uid", args[0])
		}
		target = uint32(rawUID)
	}
	if !privileged {
		if !c.chatPermCheck(ctx, actorUID, permission.PermCheckNodeID) {
			return c.t("perm_check_denied", target)
		}
		if target != actorUID {
			allowed, err := c.actorHasAnyNode(ctx, actorUID, permission.PermCheckAllNodeID, permission.PermCheckPrefix+strconv.FormatUint(uint64(target), 10), permission.PermNodeID)
			if err != nil || !allowed {
				return c.t("perm_check_denied", target)
			}
		}
	}
	nodes := c.permissions.Nodes()
	granted, err := c.permissions.ListGrants(ctx, target)
	if err != nil {
		return c.t("perm_list_failed", err)
	}
	groupDefs, err := c.permissions.Groups(ctx)
	if err != nil {
		return c.t("perm_group_list_failed", err)
	}
	memberships, err := c.permissions.PlayerGroups(ctx, target)
	if err != nil {
		return c.t("perm_group_list_failed", err)
	}
	directExpiries, err := c.permissions.GrantExpiries(ctx, target)
	if err != nil {
		return c.t("perm_list_failed", err)
	}
	groupExpiries, err := c.permissions.PlayerGroupExpiries(ctx, target)
	if err != nil {
		return c.t("perm_group_list_failed", err)
	}
	return c.permissionEffectiveTree(target, nodes, granted, groupDefs, memberships, directExpiries, groupExpiries)
}

// cmdPermNodeChange 处理 perm node add/del，可选的时长参数只接受 d/h/m/s 组合并写入到期时间
//
// cmdPermNodeChange handles perm node add/del, where the optional duration accepts d/h/m/s units and stores an expiry
func (c *Console) cmdPermNodeChange(ctx context.Context, actorUID uint32, args []string, privileged bool) string {
	if len(args) == 0 {
		return c.t("perm_node_usage")
	}
	action := strings.ToLower(args[0])
	rest := args[1:]
	if action != "add" && action != "del" && action != "remove" {
		return c.t("perm_node_usage")
	}
	required := permission.PermNodeAddNodeID
	if action == "del" || action == "remove" {
		required = permission.PermNodeDelNodeID
	}
	if !privileged && !c.chatPermCheck(ctx, actorUID, required) {
		return c.t("chat_permission_denied", required)
	}
	if action == "del" || action == "remove" {
		if len(rest) != 2 {
			return c.t("perm_node_usage_del")
		}
	} else if len(rest) != 2 && len(rest) != 3 {
		return c.t("perm_node_usage_add")
	}
	rawUID, err := strconv.ParseUint(rest[0], 10, 32)
	if err != nil || rawUID == 0 {
		return c.t("perm_invalid_uid", rest[0])
	}
	uid := uint32(rawUID)
	nodeID := strings.TrimSpace(rest[1])
	if action == "del" || action == "remove" {
		if err := c.permissions.Revoke(ctx, uid, nodeID); err != nil {
			return c.t("perm_node_del_failed", nodeID, err)
		}
		return c.t("perm_node_del_ok", uid, nodeID)
	}
	until, err := parsePermissionUntil(rest, 2)
	if err != nil {
		return c.t("perm_duration_invalid", err)
	}
	if err := c.permissions.GrantUntil(ctx, uid, nodeID, until); err != nil {
		return c.t("perm_node_add_failed", nodeID, err)
	}
	if until > 0 {
		return c.t("perm_node_add_ok_until", uid, nodeID, time.Unix(until, 0).Format("2006-01-02 15:04:05"))
	}
	return c.t("perm_node_add_ok", uid, nodeID)
}

// cmdPermGroupChange 处理权限组查看、增删组、组内节点与成员管理
// 成员增删支持可选时长，组定义与组节点变更沿用 admin.perm.node.* 与 admin.perm.group.* 节点
//
// cmdPermGroupChange handles group views, group creation and deletion, group nodes, and membership
// Membership edits accept an optional duration, while group definitions and nodes reuse the admin.perm.node.* and admin.perm.group.* nodes
func (c *Console) cmdPermGroupChange(ctx context.Context, actorUID uint32, args []string, privileged bool) string {
	if len(args) == 0 {
		return c.permissionGroupsOverview(ctx)
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]
	switch sub {
	case "list", "ls":
		if !privileged && !c.chatPermCheck(ctx, actorUID, permission.PermNodeID) {
			return c.t("chat_permission_denied", permission.PermNodeID)
		}
		return c.permissionGroupsOverview(ctx)
	case "show", "info":
		if !privileged && !c.chatPermCheck(ctx, actorUID, permission.PermNodeID) {
			return c.t("chat_permission_denied", permission.PermNodeID)
		}
		return c.cmdPermGroupShow(rest)
	case "create":
		if !privileged && !c.chatPermCheck(ctx, actorUID, permission.PermGroupAddNodeID) {
			return c.t("chat_permission_denied", permission.PermGroupAddNodeID)
		}
		return c.cmdPermGroupCreate(rest)
	case "delete", "drop":
		if !privileged && !c.chatPermCheck(ctx, actorUID, permission.PermGroupDelNodeID) {
			return c.t("chat_permission_denied", permission.PermGroupDelNodeID)
		}
		return c.cmdPermGroupDelete(rest)
	case "node":
		return c.cmdPermGroupNode(ctx, actorUID, rest, privileged)
	case "add":
		return c.cmdPermGroupMember(ctx, actorUID, "add", rest, privileged)
	case "del", "remove":
		return c.cmdPermGroupMember(ctx, actorUID, "del", rest, privileged)
	default:
		return c.t("perm_group_usage")
	}
}

// cmdPermGroupNode 调整权限组节点，组节点变更不接受到期时长
//
// cmdPermGroupNode edits group nodes, where group-node changes accept no duration
func (c *Console) cmdPermGroupNode(ctx context.Context, actorUID uint32, args []string, privileged bool) string {
	if len(args) != 3 {
		return c.t("perm_group_usage_node")
	}
	action := strings.ToLower(args[0])
	groupID := strings.TrimSpace(args[1])
	nodeID := strings.TrimSpace(args[2])
	switch action {
	case "add", "grant":
		if !privileged && !c.chatPermCheck(ctx, actorUID, permission.PermNodeAddNodeID) {
			return c.t("chat_permission_denied", permission.PermNodeAddNodeID)
		}
		if err := c.permissions.GrantGroupNode(ctx, groupID, nodeID); err != nil {
			return c.t("perm_group_grant_failed", groupID, err)
		}
		return c.t("perm_group_grant_ok", groupID, nodeID)
	case "del", "revoke":
		if !privileged && !c.chatPermCheck(ctx, actorUID, permission.PermNodeDelNodeID) {
			return c.t("chat_permission_denied", permission.PermNodeDelNodeID)
		}
		if err := c.permissions.RevokeGroupNode(ctx, groupID, nodeID); err != nil {
			return c.t("perm_group_revoke_failed", groupID, err)
		}
		return c.t("perm_group_revoke_ok", groupID, nodeID)
	default:
		return c.t("perm_group_usage_node")
	}
}

// cmdPermGroupMember 把玩家加入或移出权限组，加入时支持可选的 d/h/m/s 时长
//
// cmdPermGroupMember adds or removes a player group membership, with an optional d/h/m/s duration when adding
func (c *Console) cmdPermGroupMember(ctx context.Context, actorUID uint32, action string, args []string, privileged bool) string {
	required := permission.PermGroupAddNodeID
	if action == "del" {
		required = permission.PermGroupDelNodeID
	}
	if !privileged && !c.chatPermCheck(ctx, actorUID, required) {
		return c.t("chat_permission_denied", required)
	}
	if action == "del" {
		if len(args) != 2 {
			return c.t("perm_group_usage_del")
		}
	} else if len(args) != 2 && len(args) != 3 {
		return c.t("perm_group_usage_add")
	}
	rawUID, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || rawUID == 0 {
		return c.t("perm_invalid_uid", args[0])
	}
	uid := uint32(rawUID)
	groupID := strings.TrimSpace(args[1])
	if action == "del" {
		if err := c.permissions.RemoveGroupMember(ctx, uid, groupID); err != nil {
			if errors.Is(err, permission.ErrDefaultMembership) {
				return c.t("perm_group_default_locked")
			}
			if errors.Is(err, permission.ErrGroupNotFound) {
				return c.t("perm_group_missing", groupID)
			}
			return c.t("perm_group_del_failed", err)
		}
		return c.t("perm_group_del_ok", uid, groupID)
	}
	until, err := parsePermissionUntil(args, 2)
	if err != nil {
		return c.t("perm_duration_invalid", err)
	}
	if err := c.permissions.AddGroupMemberUntil(ctx, uid, groupID, until); err != nil {
		if errors.Is(err, permission.ErrGroupNotFound) {
			return c.t("perm_group_missing", groupID)
		}
		return c.t("perm_group_add_failed", err)
	}
	if until > 0 {
		return c.t("perm_group_add_ok_until", uid, groupID, time.Unix(until, 0).Format("2006-01-02 15:04:05"))
	}
	return c.t("perm_group_add_ok", uid, groupID)
}

// chatPermCheck 判断聊天控制台调用者是否具备指定节点
//
// chatPermCheck reports whether the chat console caller holds the given node
func (c *Console) chatPermCheck(ctx context.Context, actorUID uint32, node string) bool {
	ok, err := c.actorHasNode(ctx, actorUID, node)
	return err == nil && ok
}

// chatPermAny 判断聊天控制台调用者是否具备给定节点中的任意一个
//
// chatPermAny reports whether the chat console caller holds any of the given nodes
func (c *Console) chatPermAny(ctx context.Context, actorUID uint32, nodes ...string) bool {
	ok, err := c.actorHasAnyNode(ctx, actorUID, nodes...)
	return err == nil && ok
}

// parsePermissionUntil 解析可选的权限时长参数，省略或 forever 表示永久有效
// 只接受 d/h/m/s 组合且不允许月与年，解析复用禁言时长解析器以共享溢出与重复单位校验
//
// parsePermissionUntil parses the optional grant duration, where omission or forever means permanent
// It accepts only d/h/m/s combinations without months or years, reusing the mute duration parser for overflow and duplicate-unit checks
func parsePermissionUntil(args []string, index int) (int64, error) {
	if len(args) <= index || strings.TrimSpace(args[index]) == "" {
		return 0, nil
	}
	duration, forever, err := parsePermissionDuration(args[index])
	if err != nil {
		return 0, err
	}
	if forever {
		return 0, nil
	}
	return time.Now().Add(duration).Unix(), nil
}

// parsePermissionDuration 解析权限时长，复用禁言时长解析器并接受 forever 表示永久
//
// parsePermissionDuration parses a permission duration through the mute duration parser and accepts forever for permanent
func parsePermissionDuration(raw string) (time.Duration, bool, error) {
	return game.ParseMuteDuration(raw)
}

// permissionNodeName 按节点标识渲染本地化名称，动态查询节点使用专用名称
//
// permissionNodeName renders a localized name from the node ID, with a dedicated name for dynamic check nodes
func (c *Console) permissionNodeName(node permission.Node) string {
	if isDynamicCheckNode(node.ID) {
		return c.t("perm_node_dynamic")
	}
	key := "perm_node_" + strings.ReplaceAll(node.ID, ".", "_")
	if name := c.t(key); name != key {
		return name
	}
	return node.Name
}

// permissionNodeDesc 按节点标识渲染本地化说明，动态查询节点与未配置说明的扩展节点各有回落
//
// permissionNodeDesc renders a localized description from the node ID, with fallbacks for dynamic check nodes and extension nodes without a description
func (c *Console) permissionNodeDesc(node permission.Node) string {
	if isDynamicCheckNode(node.ID) {
		return c.t("perm_desc_dynamic")
	}
	key := "perm_desc_" + strings.ReplaceAll(node.ID, ".", "_")
	if desc := c.t(key); desc != key {
		return desc
	}
	return c.t("perm_desc_missing")
}

// isDynamicCheckNode 判断标识是否为 admin.perm.check.<uid> 动态节点
//
// isDynamicCheckNode reports whether an ID is an admin.perm.check.<uid> dynamic node
func isDynamicCheckNode(id string) bool {
	if !strings.HasPrefix(id, permission.PermCheckPrefix) {
		return false
	}
	suffix := id[len(permission.PermCheckPrefix):]
	value, err := strconv.ParseUint(suffix, 10, 32)
	return err == nil && value > 0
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

// permissionHelp 返回权限相关命令的帮助条目，参数不属于这些命令时返回 ok=false
//
// permissionHelp returns help entries for the permission commands and ok=false for other topics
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
		return c.chatPermHelp(context.Background(), 0), true
	default:
		return "", false
	}
}

// chatPermHelp 渲染按调用者权限过滤的 perm 帮助，本地控制台传 0 时展示全部条目
//
// chatPermHelp renders perm help filtered by the caller, and a zero caller from the local console shows every entry
func (c *Console) chatPermHelp(ctx context.Context, actorUID uint32) string {
	lines := []string{c.t("help_perm_usage")}
	allowed := func(node string) bool {
		if actorUID == 0 {
			return true
		}
		return c.chatPermCheck(ctx, actorUID, node)
	}
	if allowed(permission.PermNodeID) {
		lines = append(lines, c.t("help_perm_ls"))
	}
	if allowed(permission.PermCheckNodeID) {
		lines = append(lines, c.t("help_perm_check"))
	}
	if allowed(permission.PermNodeAddNodeID) {
		lines = append(lines, c.t("help_perm_node_add"))
	}
	if allowed(permission.PermNodeDelNodeID) {
		lines = append(lines, c.t("help_perm_node_del"))
	}
	if allowed(permission.PermGroupAddNodeID) {
		lines = append(lines, c.t("help_perm_group_add"))
	}
	if allowed(permission.PermGroupDelNodeID) {
		lines = append(lines, c.t("help_perm_group_del"))
	}
	if allowed(permission.PermNodeID) {
		lines = append(lines, c.t("help_perm_group_view"))
	}
	lines = append(lines, c.t("help_perm_help"))
	return strings.Join(lines, "\n")
}
