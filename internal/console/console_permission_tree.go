// 本文件实现权限树的层级化展示，把注册顺序的节点列表渲染为带树枝缩进的单语树形文本
// `perm` 展示完整权限树并以空行分隔权限组概览，`perm check` 只展示有效权限及其祖先路径，并标注直接授予、组授予、继承与仅路径
//
// This file renders the permission tree hierarchically, turning the registration-ordered node list into single-language tree text with branch indentation
// `perm` shows the full tree separated from the group overview by a blank line, while `perm check` shows only effective permissions plus ancestor paths marked as direct, group, inherited, or path only
package console

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"openfield/internal/permission"
)

// permissionTreeView 把节点列表整理为按父节点分组的只读视图，未知父节点按根节点处理
//
// permissionTreeView arranges the node list into read-only parent-to-children groups and treats an unknown parent as a root
type permissionTreeView struct {
	nodes    []permission.Node
	children map[string][]int
	roots    []int
}

// newPermissionTreeView 按注册顺序构建视图，根节点保持注册顺序，子节点也按注册顺序排列
//
// newPermissionTreeView builds the view in registration order, keeping both roots and children in that order
func newPermissionTreeView(nodes []permission.Node) permissionTreeView {
	view := permissionTreeView{
		nodes:    append([]permission.Node(nil), nodes...),
		children: make(map[string][]int, len(nodes)),
	}
	known := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		known[node.ID] = true
	}
	for i, node := range nodes {
		if node.Parent == "" || !known[node.Parent] {
			view.roots = append(view.roots, i)
			continue
		}
		view.children[node.Parent] = append(view.children[node.Parent], i)
	}
	return view
}

// addPermissionNode 追加一个节点并挂到其父节点下，父节点不存在时作为新根
//
// addPermissionNode appends a node under its parent, adding it as a new root when the parent is absent
func (v *permissionTreeView) addPermissionNode(node permission.Node) {
	index := len(v.nodes)
	v.nodes = append(v.nodes, node)
	for _, root := range v.roots {
		if v.nodes[root].ID == node.ID {
			return
		}
	}
	if node.Parent != "" {
		found := false
		for _, root := range v.roots {
			if v.nodes[root].ID == node.Parent {
				found = true
				break
			}
		}
		if _, ok := v.children[node.Parent]; ok || found {
			v.children[node.Parent] = append(v.children[node.Parent], index)
			return
		}
	}
	v.roots = append(v.roots, index)
}

// permissionTree 渲染完整权限树，根节点逐行列出，子节点使用 ├──、└── 与 │ 表示层级
//
// permissionTree renders the full permission tree with each root on its own line and children using ├──, └──, and │ for depth
func (c *Console) permissionTree(nodes []permission.Node) string {
	view := newPermissionTreeView(nodes)
	var b strings.Builder
	b.WriteString(c.t("perm_tree_header", len(nodes)) + "\n")
	for _, root := range view.roots {
		node := view.nodes[root]
		b.WriteString(c.permissionTreeLine("", node) + "\n")
		c.appendPermissionSiblings(&b, view, view.children[node.ID], "")
	}
	return strings.TrimRight(b.String(), "\n")
}

// permissionEffectiveTree 渲染某玩家的有效权限树，包含有效节点及其祖先路径
// 动态节点挂到最近的一个已注册祖先下，直接授予、组授予、继承与仅路径四种来源分别标注
//
// permissionEffectiveTree renders one player's effective permissions plus ancestor paths
// Dynamic nodes attach under the nearest registered ancestor, and the four sources direct, group, inherited, and path-only are marked separately
func (c *Console) permissionEffectiveTree(uid uint32, nodes []permission.Node, granted []permission.Node, groupDefs []permission.Group, memberships []string, directExpiries, groupExpiries map[string]int64) string {
	view := newPermissionTreeView(nodes)
	direct := make(map[string]bool, len(granted))
	for _, node := range granted {
		direct[node.ID] = true
	}
	sources := make(map[string]string, len(granted))
	for id := range direct {
		sources[id] = c.t("perm_grant_direct")
	}
	member := make(map[string]bool, len(memberships))
	for _, id := range memberships {
		member[id] = true
	}
	for _, group := range groupDefs {
		if !member[group.ID] {
			continue
		}
		for _, nodeID := range group.Nodes {
			if direct[nodeID] {
				continue
			}
			if _, ok := sources[nodeID]; ok {
				continue
			}
			sources[nodeID] = c.t("perm_grant_group", group.ID)
		}
	}
	registered := make(map[string]bool, len(view.nodes))
	for _, node := range view.nodes {
		registered[node.ID] = true
	}
	extras := make([]permission.Node, 0)
	for id := range sources {
		if registered[id] {
			continue
		}
		extras = append(extras, permission.Node{ID: id, Name: "Dynamic permission", Parent: nearestRegisteredAncestor(registered, id)})
	}
	sort.Slice(extras, func(i, j int) bool { return extras[i].ID < extras[j].ID })
	for _, node := range extras {
		view.addPermissionNode(node)
	}

	effective := func(id string) bool {
		for _, ancestor := range permissionAncestors(id) {
			if _, ok := sources[ancestor]; ok {
				return true
			}
		}
		return false
	}
	count := 0
	for _, node := range view.nodes {
		if effective(node.ID) {
			count++
		}
	}
	marker := func(id string) string {
		if source, ok := sources[id]; ok {
			return source
		}
		if effective(id) {
			return c.t("perm_grant_inherited")
		}
		return c.t("perm_grant_path")
	}

	var b strings.Builder
	b.WriteString(c.t("perm_granted_header", uid, count) + "\n")
	now := time.Now()
	b.WriteString(c.t("perm_check_direct_header", len(granted)) + "\n")
	for _, node := range granted {
		b.WriteString(c.t("perm_check_entry_line", node.ID, c.permissionExpiryText(directExpiries[node.ID], now)) + "\n")
	}
	b.WriteString(c.t("perm_group_header", len(memberships)) + "\n")
	for _, id := range memberships {
		b.WriteString(c.t("perm_check_entry_line", id, c.permissionExpiryText(groupExpiries[id], now)) + "\n")
	}
	for _, root := range view.roots {
		node := view.nodes[root]
		if !permissionNeeded(view, effective, node.ID) {
			continue
		}
		b.WriteString(c.permissionGrantLine("", node, marker(node.ID)) + "\n")
		c.appendPermissionGrantSiblings(&b, view, effective, marker, view.children[node.ID], "")
	}
	return strings.TrimRight(b.String(), "\n")
}

// permissionTreeLine 渲染完整权限树中的一行，prefix 为空时用于根节点
//
// permissionTreeLine renders one full-tree line, with an empty prefix for the root
func (c *Console) permissionTreeLine(prefix string, node permission.Node) string {
	return c.t("perm_tree_line", prefix, node.ID, c.permissionNodeName(node), c.permissionNodeDesc(node))
}

// permissionGrantLine 渲染有效权限树中的一行，方括号内标注该节点的授予来源
//
// permissionGrantLine renders one effective-permission line with the grant source in brackets
func (c *Console) permissionGrantLine(prefix string, node permission.Node, marker string) string {
	return c.t("perm_tree_grant_line", prefix, node.ID, c.permissionNodeName(node), c.permissionNodeDesc(node), marker)
}

// appendPermissionSiblings 递归渲染一组兄弟节点，最后一个子节点使用 └── 并让后续层级不再绘制竖线
//
// appendPermissionSiblings renders one sibling group recursively, where the last child uses └── and deeper levels stop drawing the vertical bar
func (c *Console) appendPermissionSiblings(b *strings.Builder, view permissionTreeView, siblings []int, prefix string) {
	for i, index := range siblings {
		last := i == len(siblings)-1
		connector, continuation := "├── ", "│   "
		if last {
			connector, continuation = "└── ", "    "
		}
		node := view.nodes[index]
		b.WriteString(c.permissionTreeLine(prefix+connector, node) + "\n")
		c.appendPermissionSiblings(b, view, view.children[node.ID], prefix+continuation)
	}
}

// appendPermissionGrantSiblings 递归渲染有效权限树中的一组兄弟节点，只保留有效节点及其祖先路径
//
// appendPermissionGrantSiblings renders one effective-permission sibling group recursively, keeping effective nodes and their ancestor paths only
func (c *Console) appendPermissionGrantSiblings(b *strings.Builder, view permissionTreeView, effective func(string) bool, marker func(string) string, siblings []int, prefix string) {
	needed := make([]int, 0, len(siblings))
	for _, index := range siblings {
		if permissionNeeded(view, effective, view.nodes[index].ID) {
			needed = append(needed, index)
		}
	}
	for i, index := range needed {
		last := i == len(needed)-1
		connector, continuation := "├── ", "│   "
		if last {
			connector, continuation = "└── ", "    "
		}
		node := view.nodes[index]
		b.WriteString(c.permissionGrantLine(prefix+connector, node, marker(node.ID)) + "\n")
		c.appendPermissionGrantSiblings(b, view, effective, marker, view.children[node.ID], prefix+continuation)
	}
}

// permissionNeeded 判定节点是否需要出现在有效权限树中，有效节点及其通往授予节点的祖先路径都需要展示
//
// permissionNeeded reports whether a node belongs in the effective-permission tree, which covers effective nodes and ancestor paths leading to a grant
func permissionNeeded(view permissionTreeView, effective func(string) bool, id string) bool {
	if effective(id) {
		return true
	}
	for _, index := range view.children[id] {
		if permissionNeeded(view, effective, view.nodes[index].ID) {
			return true
		}
	}
	return false
}

// permissionAncestors 返回按点分层级从自身到根的标识序列
//
// permissionAncestors returns the dotted identifiers from the node up to its root
func permissionAncestors(id string) []string {
	out := make([]string, 0, 4)
	for current := id; current != ""; {
		out = append(out, current)
		index := strings.LastIndexByte(current, '.')
		if index <= 0 {
			break
		}
		current = current[:index]
	}
	return out
}

// nearestRegisteredAncestor 返回动态节点最近的一个已注册祖先，没有时返回空串
//
// nearestRegisteredAncestor returns the nearest registered ancestor of a dynamic node, or an empty string when none exists
func nearestRegisteredAncestor(registered map[string]bool, id string) string {
	ancestors := permissionAncestors(id)
	for i := 1; i < len(ancestors); i++ {
		if registered[ancestors[i]] {
			return ancestors[i]
		}
	}
	return ""
}

// permissionGroupsOverview 渲染权限组概览，每组下方以树枝缩进列出节点
//
// permissionGroupsOverview renders the group overview with each group's nodes indented beneath it
func (c *Console) permissionGroupsOverview(ctx context.Context) string {
	if c.permissions == nil {
		return c.t("perm_disabled")
	}
	groups, err := c.permissions.Groups(ctx)
	if err != nil {
		return c.t("perm_group_list_failed", err)
	}
	nodes := c.permissions.Nodes()
	var b strings.Builder
	b.WriteString(c.t("perm_group_header", len(groups)) + "\n")
	for _, group := range groups {
		b.WriteString(c.t("perm_group_line", group.ID, c.permissionGroupName(group), len(group.Nodes)) + "\n")
		c.appendPermissionGroupNodes(&b, nodes, group.Nodes, "    ")
	}
	return strings.TrimRight(b.String(), "\n")
}

// permissionExpiryText 渲染一条授予的剩余有效期，零值表示永久有效
//
// permissionExpiryText renders the remaining validity of one grant, where zero means permanent
func (c *Console) permissionExpiryText(until int64, now time.Time) string {
	if until <= 0 {
		return c.t("perm_expiry_permanent")
	}
	return c.t("perm_expiry_remaining", formatRemainingDuration(until-now.Unix()))
}

// formatRemainingDuration 把剩余秒数格式化为 d/h/m/s 组合，只输出非零单位
//
// formatRemainingDuration formats remaining seconds into a d/h/m/s combination, printing non-zero units only
func formatRemainingDuration(seconds int64) string {
	if seconds <= 0 {
		return "0s"
	}
	units := []struct {
		name string
		size int64
	}{
		{"d", 86400},
		{"h", 3600},
		{"m", 60},
		{"s", 1},
	}
	parts := make([]string, 0, len(units))
	for _, unit := range units {
		if seconds < unit.size {
			continue
		}
		parts = append(parts, strconv.FormatInt(seconds/unit.size, 10)+unit.name)
		seconds %= unit.size
	}
	if len(parts) == 0 {
		return "0s"
	}
	return strings.Join(parts, " ")
}
