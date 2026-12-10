// 本文件实现权限组：全局组定义持久化、组内节点管理、玩家加入与移出，以及直授节点与组节点的合并鉴权
// 组定义写入统一存储 player_kv 的 permission/groups_json（保留玩家编号 0），玩家所属组写入该玩家自己的 permission/groups_json
// 内置 default 组对全体玩家隐式生效，默认授予 chat.help 与 chat.ping，删除组时残留的玩家成员记录在鉴权与展示时忽略
//
// This file implements permission groups: global group definitions, per-group nodes, player membership, and merged authorization of direct and group nodes
// Group definitions live in player_kv under permission/groups_json with player ID 0 reserved, and each player's memberships live in permission/groups_json on that player
// The built-in default group applies implicitly to every player and grants chat.help and chat.ping by default, while membership records of a deleted group are ignored by checks and displays
package permission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"openfield/internal/store"
)

const (
	// DefaultGroupID 是全体玩家隐式加入的内置权限组
	//
	// DefaultGroupID is the built-in group every player joins implicitly
	DefaultGroupID  = "default"
	groupsStoreKey  = "groups_json"
	groupsExpiryKey = "groups_expiry_json"
	// globalArchiveUID 是全局组定义使用的保留玩家编号，player_kv 没有外键约束因此该行不属于任何账号
	//
	// globalArchiveUID is the reserved player ID holding global group definitions; player_kv has no foreign keys so the row belongs to no account
	globalArchiveUID uint32 = 0
	maxGroupIDLength        = 64
)

var (
	// ErrGroupNotFound 表示权限组不存在
	//
	// ErrGroupNotFound reports that the group does not exist
	ErrGroupNotFound = errors.New("permission: unknown group")
	// ErrGroupExists 表示权限组标识已被占用
	//
	// ErrGroupExists reports that the group ID is already taken
	ErrGroupExists = errors.New("permission: group already exists")
	// ErrBuiltinGroup 表示内置权限组不能删除
	//
	// ErrBuiltinGroup reports that a built-in group cannot be deleted
	ErrBuiltinGroup = errors.New("permission: built-in group cannot be deleted")
	// ErrDefaultMembership 表示默认组的成员身份由系统隐式维护
	//
	// ErrDefaultMembership reports that default-group membership is maintained implicitly by the system
	ErrDefaultMembership = errors.New("permission: the default group applies to every player")
)

// Group 描述一个权限组，Name 为空时展示方回落到组标识
//
// Group describes one permission group, and displays fall back to the ID when Name is empty
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Nodes   []string `json:"nodes"`
	Builtin bool     `json:"builtin,omitempty"`
}

// DefaultGroup 返回内置默认组的定义副本，默认节点为聊天帮助与连通检测
//
// DefaultGroup returns a copy of the built-in default group, whose default nodes are help, ping, and self permission checking
func DefaultGroup() Group {
	return Group{
		ID:      DefaultGroupID,
		Name:    "Default",
		Nodes:   []string{HelpNodeID, PingNodeID, PermCheckNodeID},
		Builtin: true,
	}
}

// ValidGroupID 判断权限组标识是否合法：1 到 64 位的小写字母、数字、点、下划线与连字符
//
// ValidGroupID reports whether a group ID is legal: one to 64 lowercase letters, digits, dots, underscores, or hyphens
func ValidGroupID(id string) bool {
	value := strings.TrimSpace(id)
	if value == "" || len(value) > maxGroupIDLength {
		return false
	}
	for i := 0; i < len(value); i++ {
		char := value[i]
		switch {
		case char >= 'a' && char <= 'z':
		case char >= '0' && char <= '9':
		case char == '.' || char == '_' || char == '-':
		default:
			return false
		}
	}
	return true
}

// Groups 按内置默认组在前的顺序返回全部权限组定义
//
// Groups returns every group definition with the built-in default group first
func (m *Manager) Groups(ctx context.Context) ([]Group, error) {
	kv, err := m.archive()
	if err != nil {
		return nil, err
	}
	return loadGroups(kv, ctx)
}

// CreateGroup 创建空权限组，标识必须合法且不能与已有组重复
//
// CreateGroup creates an empty group, requiring a legal ID that no existing group uses
func (m *Manager) CreateGroup(ctx context.Context, groupID string) error {
	id := strings.TrimSpace(groupID)
	if !ValidGroupID(id) {
		return fmt.Errorf("permission: invalid group id %q", groupID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	kv, err := m.archiveLocked()
	if err != nil {
		return err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return err
	}
	for _, group := range groups {
		if group.ID == id {
			return ErrGroupExists
		}
	}
	groups = append(groups, Group{ID: id, Nodes: []string{}})
	return saveGroups(kv, ctx, groups)
}

// DeleteGroup 删除自定义权限组，内置默认组不能删除
//
// DeleteGroup removes a custom group, while the built-in default group cannot be deleted
func (m *Manager) DeleteGroup(ctx context.Context, groupID string) error {
	id := strings.TrimSpace(groupID)
	m.mu.Lock()
	defer m.mu.Unlock()
	kv, err := m.archiveLocked()
	if err != nil {
		return err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return err
	}
	kept := make([]Group, 0, len(groups))
	found := false
	for _, group := range groups {
		if group.ID != id {
			kept = append(kept, group)
			continue
		}
		found = true
		if group.Builtin {
			return ErrBuiltinGroup
		}
	}
	if !found {
		return ErrGroupNotFound
	}
	return saveGroups(kv, ctx, kept)
}

// GrantGroupNode 向权限组追加节点，节点必须已注册且组必须存在
//
// GrantGroupNode adds a node to a group, requiring a registered node and an existing group
func (m *Manager) GrantGroupNode(ctx context.Context, groupID, nodeID string) error {
	target := canonicalNodeID(nodeID)
	if !m.grantableNode(target) {
		return fmt.Errorf("permission: unknown node %q", nodeID)
	}
	return m.updateGroupNodes(ctx, groupID, func(group *Group) bool {
		for _, node := range group.Nodes {
			if node == target {
				return false
			}
		}
		group.Nodes = append(group.Nodes, target)
		return true
	})
}

// RevokeGroupNode 从权限组移除节点，节点本不在组内时视为成功
//
// RevokeGroupNode removes a node from a group, and a node absent from the group succeeds without an extra write
func (m *Manager) RevokeGroupNode(ctx context.Context, groupID, nodeID string) error {
	target := canonicalNodeID(nodeID)
	return m.updateGroupNodes(ctx, groupID, func(group *Group) bool {
		kept := make([]string, 0, len(group.Nodes))
		for _, node := range group.Nodes {
			if node != target {
				kept = append(kept, node)
			}
		}
		changed := len(kept) != len(group.Nodes)
		group.Nodes = kept
		return changed
	})
}

// AddGroupMember 把玩家永久加入权限组，等价于 untilUnix 为 0 的 AddGroupMemberUntil
//
// AddGroupMember adds a player to a group permanently and is equivalent to AddGroupMemberUntil with a zero untilUnix
func (m *Manager) AddGroupMember(ctx context.Context, uid uint32, groupID string) error {
	return m.AddGroupMemberUntil(ctx, uid, groupID, 0)
}

// AddGroupMemberUntil 把玩家加入权限组并写入到期时间，untilUnix 为 0 表示永久有效
// 加入默认组不产生额外写入，因为默认组对全体玩家隐式生效
//
// AddGroupMemberUntil adds a player to a group with an expiry, where a zero untilUnix means permanent
// Joining the default group performs no extra write because it applies implicitly to every player
func (m *Manager) AddGroupMemberUntil(ctx context.Context, uid uint32, groupID string, untilUnix int64) error {
	if uid == 0 {
		return errors.New("permission: uid must be positive")
	}
	id := strings.TrimSpace(groupID)
	m.mu.Lock()
	defer m.mu.Unlock()
	kv, err := m.archiveLocked()
	if err != nil {
		return err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return err
	}
	if !groupExists(groups, id) {
		return ErrGroupNotFound
	}
	if id == DefaultGroupID {
		return nil
	}
	members, err := loadMemberships(kv, ctx, uid)
	if err != nil {
		return err
	}
	expiries, err := loadMembershipExpiries(kv, ctx, uid)
	if err != nil {
		return err
	}
	members[id] = true
	if untilUnix > 0 {
		expiries[id] = untilUnix
	} else {
		delete(expiries, id)
	}
	return saveMemberships(kv, ctx, uid, members, expiries)
}

// RemoveGroupMember 把玩家移出权限组，默认组的成员身份不能移除
//
// RemoveGroupMember removes a player from a group, while default-group membership cannot be removed
func (m *Manager) RemoveGroupMember(ctx context.Context, uid uint32, groupID string) error {
	if uid == 0 {
		return errors.New("permission: uid must be positive")
	}
	id := strings.TrimSpace(groupID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == DefaultGroupID {
		return ErrDefaultMembership
	}
	kv, err := m.archiveLocked()
	if err != nil {
		return err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return err
	}
	if !groupExists(groups, id) {
		return ErrGroupNotFound
	}
	members, err := loadMemberships(kv, ctx, uid)
	if err != nil {
		return err
	}
	expiries, err := loadMembershipExpiries(kv, ctx, uid)
	if err != nil {
		return err
	}
	if !members[id] {
		return nil
	}
	delete(members, id)
	delete(expiries, id)
	return saveMemberships(kv, ctx, uid, members, expiries)
}

// PlayerGroups 返回玩家所属权限组，默认组固定排在最前且不写入玩家存档
//
// PlayerGroups returns the groups of a player, with the default group first and never stored in the player archive
func (m *Manager) PlayerGroups(ctx context.Context, uid uint32) ([]string, error) {
	if uid == 0 {
		return []string{DefaultGroupID}, nil
	}
	kv, err := m.archive()
	if err != nil {
		return nil, err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return nil, err
	}
	members, err := loadMemberships(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(groups))
	for _, group := range groups {
		known[group.ID] = true
	}
	out := []string{DefaultGroupID}
	ids := make([]string, 0, len(members))
	for id := range members {
		if id != DefaultGroupID && known[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return append(out, ids...), nil
}

// PlayerGroupExpiries 返回玩家当前有效权限组成员的到期时间，0 表示永久有效
// 默认组由系统隐式维护，不会出现在返回值中，其展示有效期由调用方按永久处理
//
// PlayerGroupExpiries returns the expiry of a player's currently effective group memberships, where zero means permanent
// The default group is maintained implicitly and is absent from the result, so callers display its validity as permanent
func (m *Manager) PlayerGroupExpiries(ctx context.Context, uid uint32) (map[string]int64, error) {
	if uid == 0 {
		return map[string]int64{}, nil
	}
	kv, err := m.archive()
	if err != nil {
		return nil, err
	}
	members, err := loadMemberships(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	expiries, err := loadMembershipExpiries(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(members))
	for id := range members {
		out[id] = expiries[id]
	}
	return out, nil
}

// effectiveGrants 把直接授予节点与所属权限组节点合并为一个集合，供 Has 沿父链判定
//
// effectiveGrants merges direct grants with the nodes of joined groups into one set for Has to walk the parent chain
func (m *Manager) effectiveGrants(ctx context.Context, uid uint32) (map[string]bool, error) {
	kv, err := m.archive()
	if err != nil {
		return nil, err
	}
	granted, err := loadFrom(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return nil, err
	}
	members, err := loadMemberships(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	members[DefaultGroupID] = true
	for _, group := range groups {
		if !members[group.ID] {
			continue
		}
		for _, node := range group.Nodes {
			if node != "" {
				granted[node] = true
			}
		}
	}
	return granted, nil
}

// archive 返回已配置的键值存档，未配置时返回错误而不是放行
//
// archive returns the configured key-value archive, or an error instead of allowing access when none is configured
func (m *Manager) archive() (store.ArchiveKVStore, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return m.kv, nil
}

// archiveLocked 在调用方已持有写锁时返回键值存档，避免重复获取读锁造成自锁
//
// archiveLocked returns the key-value archive while the caller already holds the write lock, avoiding a self-deadlock from re-acquiring the read lock
func (m *Manager) archiveLocked() (store.ArchiveKVStore, error) {
	if m.kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return m.kv, nil
}

// updateGroupNodes 在写锁内定位权限组并应用节点变更，变更返回 false 时不写库
//
// updateGroupNodes locates a group under the write lock and applies a node change, skipping the write when the change reports false
func (m *Manager) updateGroupNodes(ctx context.Context, groupID string, change func(group *Group) bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kv, err := m.archiveLocked()
	if err != nil {
		return err
	}
	groups, err := loadGroups(kv, ctx)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(groupID)
	found := false
	for i := range groups {
		if groups[i].ID != id {
			continue
		}
		found = true
		if !change(&groups[i]) {
			return nil
		}
		groups[i].Nodes = canonicalNodeList(groups[i].Nodes)
		return saveGroups(kv, ctx, groups)
	}
	if !found {
		return ErrGroupNotFound
	}
	return nil
}

// loadGroups 读取全局组定义，缺少记录时返回内置默认组，默认组缺失时补在最前
//
// loadGroups reads the global group definitions, returning the built-in default group when the record is missing and restoring a missing default group first
func loadGroups(kv store.ArchiveKVStore, ctx context.Context) ([]Group, error) {
	raw, err := kv.GetArchiveKV(ctx, globalArchiveUID, storeNamespace, groupsStoreKey)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("permission: read groups: %w", err)
	}
	groups := []Group{}
	if err == nil && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &groups); err != nil {
			return nil, fmt.Errorf("permission: decode groups: %w", err)
		}
	}
	return normalizeGroups(groups), nil
}

// saveGroups 在调用方持有写锁时排序并写回全局组定义
//
// saveGroups sorts and writes the global group definitions while the caller holds the write lock
func saveGroups(kv store.ArchiveKVStore, ctx context.Context, groups []Group) error {
	raw, err := json.Marshal(normalizeGroups(groups))
	if err != nil {
		return fmt.Errorf("permission: encode groups: %w", err)
	}
	if err := kv.SetArchiveKV(ctx, globalArchiveUID, storeNamespace, groupsStoreKey, string(raw)); err != nil {
		return fmt.Errorf("permission: save groups: %w", err)
	}
	return nil
}

// normalizeGroups 去重并整理组定义，默认组固定在内置位置，其余组按标识升序
//
// normalizeGroups deduplicates and orders group definitions, keeping the default group in its built-in position and sorting the rest by ID
func normalizeGroups(groups []Group) []Group {
	byID := make(map[string]Group, len(groups))
	for _, group := range groups {
		id := strings.TrimSpace(group.ID)
		if id == "" || !ValidGroupID(id) {
			continue
		}
		group.ID = id
		group.Nodes = canonicalNodeList(group.Nodes)
		if id == DefaultGroupID {
			group.Builtin = true
		}
		if existing, ok := byID[id]; ok {
			existing.Nodes = canonicalNodeList(append(existing.Nodes, group.Nodes...))
			byID[id] = existing
			continue
		}
		byID[id] = group
	}
	def, ok := byID[DefaultGroupID]
	if !ok {
		def = DefaultGroup()
	}
	def.Builtin = true
	out := []Group{def}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		if id != DefaultGroupID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		out = append(out, byID[id])
	}
	return out
}

// loadMemberships 读取玩家当前有效的显式权限组集合，缺少记录表示只保留隐式的默认组
// 到期时间小于等于当前秒数的成员记录视为失效，下一次写入时会从存档中移除
//
// loadMemberships reads the currently effective explicit groups of a player, where a missing record means only the implicit default group applies
// Memberships whose expiry is at or before the current second count as expired and are dropped from the archive by the next write
func loadMemberships(kv store.ArchiveKVStore, ctx context.Context, uid uint32) (map[string]bool, error) {
	raw, err := kv.GetArchiveKV(ctx, uid, storeNamespace, groupsStoreKey)
	if errors.Is(err, store.ErrNotFound) || (err == nil && strings.TrimSpace(raw) == "") {
		return make(map[string]bool), nil
	}
	if err != nil {
		return nil, fmt.Errorf("permission: read groups uid=%d: %w", uid, err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("permission: decode groups uid=%d: %w", uid, err)
	}
	expiries, err := loadMembershipExpiries(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	members := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if until := expiries[id]; until > 0 && until <= now {
			continue
		}
		members[id] = true
	}
	return members, nil
}

// loadMembershipExpiries 读取玩家权限组成员到期时间表，缺少记录表示全部永久有效
//
// loadMembershipExpiries reads the expiry map of a player's group memberships, where a missing record means permanent memberships
func loadMembershipExpiries(kv store.ArchiveKVStore, ctx context.Context, uid uint32) (map[string]int64, error) {
	raw, err := kv.GetArchiveKV(ctx, uid, storeNamespace, groupsExpiryKey)
	if errors.Is(err, store.ErrNotFound) || (err == nil && strings.TrimSpace(raw) == "") {
		return make(map[string]int64), nil
	}
	if err != nil {
		return nil, fmt.Errorf("permission: read group expiries uid=%d: %w", uid, err)
	}
	var expiries map[string]int64
	if err := json.Unmarshal([]byte(raw), &expiries); err != nil {
		return nil, fmt.Errorf("permission: decode group expiries uid=%d: %w", uid, err)
	}
	out := make(map[string]int64, len(expiries))
	for id, until := range expiries {
		if id != "" && until > 0 {
			out[id] = until
		}
	}
	return out, nil
}

// saveMemberships 在调用方持有写锁时排序写回玩家显式加入的权限组与到期时间
//
// saveMemberships sorts and writes the player's explicit group memberships and expiries while the caller holds the write lock
func saveMemberships(kv store.ArchiveKVStore, ctx context.Context, uid uint32, members map[string]bool, expiries map[string]int64) error {
	ids := make([]string, 0, len(members))
	for id := range members {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	raw, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("permission: encode groups uid=%d: %w", uid, err)
	}
	if err := kv.SetArchiveKV(ctx, uid, storeNamespace, groupsStoreKey, string(raw)); err != nil {
		return fmt.Errorf("permission: save groups uid=%d: %w", uid, err)
	}
	active := make(map[string]int64, len(expiries))
	for id, until := range expiries {
		if members[id] && until > 0 {
			active[id] = until
		}
	}
	expiryRaw, err := json.Marshal(active)
	if err != nil {
		return fmt.Errorf("permission: encode group expiries uid=%d: %w", uid, err)
	}
	if err := kv.SetArchiveKV(ctx, uid, storeNamespace, groupsExpiryKey, string(expiryRaw)); err != nil {
		return fmt.Errorf("permission: save group expiries uid=%d: %w", uid, err)
	}
	return nil
}

// canonicalNodeList 把节点标识归一到统一命名后去重排序
//
// canonicalNodeList normalizes node IDs to the unified naming, then deduplicates and sorts them
func canonicalNodeList(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := canonicalNodeID(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// groupExists 判断组定义列表中是否存在指定标识
//
// groupExists reports whether the group list contains the given ID
func groupExists(groups []Group, id string) bool {
	for _, group := range groups {
		if group.ID == id {
			return true
		}
	}
	return false
}
