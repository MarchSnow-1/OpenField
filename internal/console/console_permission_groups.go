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

func (c *Console) permissionGroupName(group permission.Group) string {
	if group.ID == permission.DefaultGroupID {
		return c.t("perm_group_default")
	}
	if name := strings.TrimSpace(group.Name); name != "" {
		return name
	}
	return group.ID
}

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

func findPermissionGroup(groups []permission.Group, id string) (permission.Group, bool) {
	for _, group := range groups {
		if group.ID == id {
			return group, true
		}
	}
	return permission.Group{}, false
}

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
