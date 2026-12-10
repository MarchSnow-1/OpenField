// 本文件实现控制台权限组的查看与定义管理辅助：组展示名、组节点树渲染、组详情与自定义组的创建删除
// 组定义按内置默认组在前、其余组标识升序排列，展示沿用权限树的树枝缩进，文案全部经四语表渲染
//
// This file implements console permission-group viewing and definition helpers: display names, group-node tree rendering, group detail, and custom group creation and deletion
// Definitions list the built-in default group first and the rest by ID, displays reuse the permission-tree branch indentation, and all text is rendered from the four-language tables
package console

import (
	"context"
	"errors"
	"strings"

	"openfield/internal/permission"
)

// cmdPermGroupShow 展示一个权限组的定义与节点
//
// cmdPermGroupShow shows one group's definition and nodes
func (c *Console) cmdPermGroupShow(args []string) string {
	if len(args) != 1 {
		return c.t("perm_group_usage_show")
	}
	groups, err := c.permissions.Groups(context.Background())
	if err != nil {
		return c.t("perm_group_list_failed", err)
	}
	id := strings.TrimSpace(args[0])
	group, ok := findPermissionGroup(groups, id)
	if !ok {
		return c.t("perm_group_missing", id)
	}
	var b strings.Builder
	b.WriteString(c.t("perm_group_nodes_header", group.ID, len(group.Nodes)) + "\n")
	c.appendPermissionGroupNodes(&b, c.permissions.Nodes(), group.Nodes, "")
	return strings.TrimRight(b.String(), "\n")
}

// cmdPermGroupCreate 创建空自定义权限组，标识非法或重复时返回本地化提示
//
// cmdPermGroupCreate creates an empty custom group and reports an invalid or duplicate ID in the current language
func (c *Console) cmdPermGroupCreate(args []string) string {
	if len(args) != 1 {
		return c.t("perm_group_usage_create")
	}
	id := strings.TrimSpace(args[0])
	if !permission.ValidGroupID(id) {
		return c.t("perm_group_invalid_id", id)
	}
	if err := c.permissions.CreateGroup(context.Background(), id); err != nil {
		if errors.Is(err, permission.ErrGroupExists) {
			return c.t("perm_group_exists", id)
		}
		return c.t("perm_group_create_failed", err)
	}
	return c.t("perm_group_created", id)
}

// cmdPermGroupDelete 删除自定义权限组，内置默认组与未知组分别返回专用提示
//
// cmdPermGroupDelete removes a custom group and returns dedicated hints for the built-in default group and unknown groups
func (c *Console) cmdPermGroupDelete(args []string) string {
	if len(args) != 1 {
		return c.t("perm_group_usage_delete")
	}
	id := strings.TrimSpace(args[0])
	if err := c.permissions.DeleteGroup(context.Background(), id); err != nil {
		switch {
		case errors.Is(err, permission.ErrBuiltinGroup):
			return c.t("perm_group_builtin_locked", id)
		case errors.Is(err, permission.ErrGroupNotFound):
			return c.t("perm_group_missing", id)
		default:
			return c.t("perm_group_delete_failed", err)
		}
	}
	return c.t("perm_group_deleted", id)
}

// permissionGroupName 渲染权限组展示名，内置默认组与未命名的自定义组各有回落
//
// permissionGroupName renders a group display name, with fallbacks for the built-in default group and unnamed custom groups
func (c *Console) permissionGroupName(group permission.Group) string {
	if group.ID == permission.DefaultGroupID {
		return c.t("perm_group_default")
	}
	if name := strings.TrimSpace(group.Name); name != "" {
		return name
	}
	return group.ID
}

// appendPermissionGroupNodes 按注册顺序渲染组内节点，前缀由调用方决定层级
//
// appendPermissionGroupNodes renders a group's nodes in registration order, with the caller choosing the prefix
func (c *Console) appendPermissionGroupNodes(b *strings.Builder, nodes []permission.Node, groupNodes []string, prefix string) {
	wanted := make(map[string]bool, len(groupNodes))
	for _, node := range groupNodes {
		wanted[node] = true
	}
	selected := make([]permission.Node, 0, len(groupNodes))
	for _, node := range nodes {
		if wanted[node.ID] {
			selected = append(selected, node)
		}
	}
	for i, node := range selected {
		last := i == len(selected)-1
		connector := "├── "
		if last {
			connector = "└── "
		}
		b.WriteString(c.permissionTreeLine(prefix+connector, node) + "\n")
	}
}

// findPermissionGroup 在组定义列表中按标识查找权限组
//
// findPermissionGroup looks up a group by ID in the definitions
func findPermissionGroup(groups []permission.Group, id string) (permission.Group, bool) {
	for _, group := range groups {
		if group.ID == id {
			return group, true
		}
	}
	return permission.Group{}, false
}

// permissionGroupCompletionCandidates 为 perm group 的权限组标识参数位置返回补全候选
//
// permissionGroupCompletionCandidates returns group ID candidates for perm group argument positions that take a group ID
func (c *Console) permissionGroupCompletionCandidates(line string) []string {
	if c.permissions == nil {
		return nil
	}
	fields := strings.Fields(line)
	if len(fields) < 3 || !strings.EqualFold(fields[0], "perm") || !strings.EqualFold(fields[1], "group") {
		return nil
	}
	switch strings.ToLower(fields[2]) {
	case "add", "del", "remove":
	case "show", "info", "create", "delete", "drop":
	default:
		return nil
	}
	if len(fields) == 3 {
		if strings.HasSuffix(line, " ") {
			return c.permissionGroupIDs()
		}
		return nil
	}
	if len(fields) == 4 {
		return c.permissionGroupIDs()
	}
	return nil
}

// permissionGroupIDs 读取权限组标识列表，读取失败时返回空候选
//
// permissionGroupIDs reads the group ID list and returns no candidates when the read fails
func (c *Console) permissionGroupIDs() []string {
	groups, err := c.permissions.Groups(context.Background())
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		ids = append(ids, group.ID)
	}
	return ids
}
