// 本文件实现基于树节点的权限系统，供服务端控制台与后续游戏内聊天控制台共用
// 节点用父节点串成树，判定时从目标节点沿父链向根节点查找授予关系
// 授予关系以 JSON 数组写入统一存储的键值存档，不新增数据库表
//
// This file implements a tree-based permission system shared by the server console and the future in-game chat console
// Nodes form a tree through parent links, and a check walks from the target node up to the root looking for a grant
// Grants are stored as a JSON array in the unified key-value archive without adding a database table
package permission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"openfield/internal/store"
)

const (
	// RootNodeID 是内置管理员节点的标识，持有它即覆盖全部 admin.* 节点
	//
	// RootNodeID identifies the built-in administrator node, and holding it covers every admin.* node
	RootNodeID = "admin"
	// HelpNodeID 是全员可用的帮助命令节点，随内置默认组授予
	//
	// HelpNodeID identifies the help command node available to everyone through the built-in default group
	HelpNodeID = "help"
	// PingNodeID 是全员可用的连通检测节点，随内置默认组授予
	//
	// PingNodeID identifies the ping command node available to everyone through the built-in default group
	PingNodeID = "ping"
	// PermCheckNodeID 是玩家查询自身权限的节点，随内置默认组授予
	//
	// PermCheckNodeID identifies the self permission-check node granted by the built-in default group
	PermCheckNodeID = "perm.check"
	// PermNodeID 是权限管理子树的根，覆盖节点与权限组的增删及全量查询
	//
	// PermNodeID is the root of the permission-management subtree covering node and group edits and full checks
	PermNodeID = "admin.perm"
	// PermNodeAddNodeID 是向玩家授予节点的权限标识
	//
	// PermNodeAddNodeID identifies the permission to grant a node to a player
	PermNodeAddNodeID = "admin.perm.node.add"
	// PermNodeDelNodeID 是撤销玩家节点的权限标识
	//
	// PermNodeDelNodeID identifies the permission to revoke a node from a player
	PermNodeDelNodeID = "admin.perm.node.del"
	// PermGroupAddNodeID 是把玩家加入权限组的权限标识
	//
	// PermGroupAddNodeID identifies the permission to add a player to a group
	PermGroupAddNodeID = "admin.perm.group.add"
	// PermGroupDelNodeID 是把玩家移出权限组的权限标识
	//
	// PermGroupDelNodeID identifies the permission to remove a player from a group
	PermGroupDelNodeID = "admin.perm.group.del"
	// PermCheckAllNodeID 是查询任意玩家权限的权限标识
	//
	// PermCheckAllNodeID identifies the permission to check any player's permissions
	PermCheckAllNodeID = "admin.perm.check.all"
	// PermCheckPrefix 是查询指定玩家权限的动态节点前缀，完整标识为 admin.perm.check.<uid>
	//
	// PermCheckPrefix is the dynamic node prefix for checking one player, forming admin.perm.check.<uid>
	PermCheckPrefix = "admin.perm.check."
	// AdminChatNodeID 是聊天控制台管理子树的根
	//
	// AdminChatNodeID is the root of the chat-console administration subtree
	AdminChatNodeID = "admin.chat"
	// ChatMuteNodeID 是聊天禁言节点的标识，沿用历史常量名以平滑迁移既有调用方
	//
	// ChatMuteNodeID identifies the chat mute node, keeping its historical name so existing callers migrate smoothly
	ChatMuteNodeID = "admin.chat.mute"
	// ChatUnmuteNodeID 是解除禁言节点的标识
	//
	// ChatUnmuteNodeID identifies the chat unmute node
	ChatUnmuteNodeID = "admin.chat.unmute"
	// GiveNodeID 是发放道具或角色节点的标识
	//
	// GiveNodeID identifies the item and character grant node
	GiveNodeID = "admin.give"
	// TpNodeID 是传送玩家节点的标识
	//
	// TpNodeID identifies the player teleport node
	TpNodeID = "admin.tp"
	// AccountNodeID 是账号管理节点的标识
	//
	// AccountNodeID identifies the account management node
	AccountNodeID = "admin.account"
	// PhotoNodeID 是照片墙限额节点的标识
	//
	// PhotoNodeID identifies the photo wall quota node
	PhotoNodeID = "admin.photo"
	// DebugNodeID 是报文调试开关节点的标识
	//
	// DebugNodeID identifies the packet debugging switch node
	DebugNodeID = "admin.debug"
	// OpNodeID 是管理员授予与撤销节点的标识
	//
	// OpNodeID identifies the administrator grant and revoke node
	OpNodeID = "admin.op"
	// OnlineNodeID 是在线玩家查询节点的标识
	//
	// OnlineNodeID identifies the online-player query node
	OnlineNodeID = "admin.online"
	// LsNodeID 是静态表查询节点的标识
	//
	// LsNodeID identifies the static-table query node
	LsNodeID = "admin.ls"
	// TpsNodeID 是运行状态查询节点的标识
	//
	// TpsNodeID identifies the runtime-status query node
	TpsNodeID       = "admin.tps"
	storeNamespace  = "permission"
	grantsStoreKey  = "grants_json"
	grantsExpiryKey = "grants_expiry_json"
)

// Node 描述权限树中的一个节点，Parent 为空表示根节点，Builtin 标记随包内置的节点
//
// Node describes one permission tree node, where an empty Parent marks the root and Builtin marks a packaged node
type Node struct {
	ID      string
	Name    string
	Parent  string
	Builtin bool
}

// builtinNodes 定义随包提供的节点，父节点必须排在该节点之前
// Name 只保存英文标识名，面向用户的本地化名称由消费方按节点标识查表渲染
//
// builtinNodes defines the packaged nodes, with each parent listed before its children
// Name stores only an English identifier, and consumers render the localized display name from the node ID
var builtinNodes = []Node{
	{ID: RootNodeID, Name: "Authorized administrator", Parent: "", Builtin: true},
	{ID: PermNodeID, Name: "Permission management", Parent: RootNodeID, Builtin: true},
	{ID: PermNodeAddNodeID, Name: "Grant nodes", Parent: PermNodeID, Builtin: true},
	{ID: PermNodeDelNodeID, Name: "Revoke nodes", Parent: PermNodeID, Builtin: true},
	{ID: PermGroupAddNodeID, Name: "Add group members", Parent: PermNodeID, Builtin: true},
	{ID: PermGroupDelNodeID, Name: "Remove group members", Parent: PermNodeID, Builtin: true},
	{ID: PermCheckAllNodeID, Name: "Check any permissions", Parent: PermNodeID, Builtin: true},
	{ID: AdminChatNodeID, Name: "Chat administration", Parent: RootNodeID, Builtin: true},
	{ID: ChatMuteNodeID, Name: "Chat mute", Parent: AdminChatNodeID, Builtin: true},
	{ID: ChatUnmuteNodeID, Name: "Chat unmute", Parent: AdminChatNodeID, Builtin: true},
	{ID: GiveNodeID, Name: "Grant items and characters", Parent: RootNodeID, Builtin: true},
	{ID: TpNodeID, Name: "Teleport players", Parent: RootNodeID, Builtin: true},
	{ID: AccountNodeID, Name: "Manage accounts", Parent: RootNodeID, Builtin: true},
	{ID: PhotoNodeID, Name: "Reset photo quota", Parent: RootNodeID, Builtin: true},
	{ID: DebugNodeID, Name: "Toggle packet debugging", Parent: RootNodeID, Builtin: true},
	{ID: OpNodeID, Name: "Grant and revoke administrators", Parent: RootNodeID, Builtin: true},
	{ID: OnlineNodeID, Name: "Query online players", Parent: RootNodeID, Builtin: true},
	{ID: LsNodeID, Name: "Query static tables", Parent: RootNodeID, Builtin: true},
	{ID: TpsNodeID, Name: "Query runtime status", Parent: RootNodeID, Builtin: true},
	{ID: HelpNodeID, Name: "Help", Parent: "", Builtin: true},
	{ID: PingNodeID, Name: "Ping", Parent: "", Builtin: true},
	{ID: PermCheckNodeID, Name: "Check own permissions", Parent: "", Builtin: true},
}

// Manager 持有节点定义与统一存储接口，读写锁保护节点注册以及同一进程内的授予撤销串行化
//
// Manager holds node definitions and the unified storage interface, with a read-write lock guarding registration and serializing grants and revokes within one process
type Manager struct {
	kv    store.ArchiveKVStore
	mu    sync.RWMutex
	nodes map[string]Node
	order []string
}

// New 创建使用给定键值存档的管理器并注册全部内置节点
//
// New creates a manager backed by the given key-value archive and registers every built-in node
func New(kv store.ArchiveKVStore) *Manager {
	m := &Manager{
		kv:    kv,
		nodes: make(map[string]Node, len(builtinNodes)),
	}
	for _, node := range builtinNodes {
		m.nodes[node.ID] = node
		m.order = append(m.order, node.ID)
	}
	return m
}

// Register 追加一个扩展节点，父节点必须已经注册且标识不能重复
// 该方法供后续玩法向权限树挂接新节点，内置节点不通过它修改
//
// Register appends an extension node whose parent must already be registered and whose ID must be unique
// Later gameplay features use it to attach nodes, while built-in nodes are not modified through it
func (m *Manager) Register(node Node) error {
	id := strings.TrimSpace(node.ID)
	if id == "" {
		return errors.New("permission: empty node id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.nodes[id]; exists {
		return fmt.Errorf("permission: duplicate node %q", id)
	}
	if node.Parent != "" {
		if _, exists := m.nodes[node.Parent]; !exists {
			return fmt.Errorf("permission: unknown parent %q for node %q", node.Parent, id)
		}
	}
	node.ID = id
	m.nodes[id] = node
	m.order = append(m.order, id)
	return nil
}

// Nodes 按注册顺序返回全部节点定义的副本
//
// Nodes returns a copy of every node definition in registration order
func (m *Manager) Nodes() []Node {
	nodes, order := m.graph()
	out := make([]Node, 0, len(order))
	for _, id := range order {
		out = append(out, nodes[id])
	}
	return out
}

// Has 判定 uid 是否具备指定节点，合并直接授予与所属权限组节点后按点分层级逐级向上查找
// 授予父节点即覆盖其全部 P.* 后代，因此 admin 覆盖 admin.*，admin.perm 覆盖 admin.perm.check.<uid> 等动态节点
// 已过期的授予与成员记录视为不存在；uid 为零、标识为空或存档内容损坏时返回 false，不因配置缺失而放行
// 存储读取出错时同样返回 false 并把错误交给调用方
//
// Has reports whether uid holds the node after merging direct grants with joined-group nodes and walking the dotted hierarchy upward
// Granting a parent covers every P.* descendant, so admin covers admin.* and admin.perm covers dynamic nodes such as admin.perm.check.<uid>
// Expired grants and memberships count as absent, and a zero uid, empty ID, or malformed stored data returns false without granting access
// A storage read failure also returns false and passes the error to the caller
func (m *Manager) Has(ctx context.Context, uid uint32, nodeID string) (bool, error) {
	target := canonicalNodeID(nodeID)
	if uid == 0 || target == "" {
		return false, nil
	}
	granted, err := m.effectiveGrants(ctx, uid)
	if err != nil {
		return false, err
	}
	for _, id := range nodeAncestors(target) {
		if granted[id] {
			return true, nil
		}
	}
	return false, nil
}

// Grant 给 uid 永久授予指定节点，等价于 untilUnix 为 0 的 GrantUntil
//
// Grant gives uid the specified node permanently and is equivalent to GrantUntil with a zero untilUnix
func (m *Manager) Grant(ctx context.Context, uid uint32, nodeID string) error {
	return m.GrantUntil(ctx, uid, nodeID, 0)
}

// GrantUntil 给 uid 授予指定节点并写入到期时间，untilUnix 为 0 表示永久有效
// 节点必须是内置节点或 admin.perm.check.<uid> 动态节点，历史 chat/chat.mute 标识会归一到 admin.* 标识
// 写入在同一管理器内串行执行，重复授予会覆盖到期时间
//
// GrantUntil gives uid the specified node with an expiry, where a zero untilUnix means permanent
// The node must be built in or a dynamic admin.perm.check.<uid> node, and legacy chat/chat.mute IDs normalize to admin.*
// Writes are serialized within one manager, and a duplicate grant replaces the expiry
func (m *Manager) GrantUntil(ctx context.Context, uid uint32, nodeID string, untilUnix int64) error {
	if uid == 0 {
		return errors.New("permission: uid must be positive")
	}
	target := canonicalNodeID(nodeID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.grantableNode(target) {
		return fmt.Errorf("permission: unknown node %q", nodeID)
	}
	granted, err := m.loadLocked(ctx, uid)
	if err != nil {
		return err
	}
	expiries, err := m.loadExpiriesLocked(ctx, uid)
	if err != nil {
		return err
	}
	granted[target] = true
	if untilUnix > 0 {
		expiries[target] = untilUnix
	} else {
		delete(expiries, target)
	}
	return m.saveLocked(ctx, uid, granted, expiries)
}

// Revoke 撤销 uid 的指定节点，不影响其他节点及其祖先节点
// 未授予过的节点返回成功且不产生额外写入，撤销后没有节点时写入空数组
//
// Revoke removes the specified node from uid without touching other nodes or ancestors
// Revoking a node that was not granted succeeds without an extra write, and an empty array is stored when no grants remain
func (m *Manager) Revoke(ctx context.Context, uid uint32, nodeID string) error {
	if uid == 0 {
		return errors.New("permission: uid must be positive")
	}
	target := canonicalNodeID(nodeID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.nodes[target]; !exists && !isDynamicCheckNode(target) {
		return fmt.Errorf("permission: unknown node %q", nodeID)
	}
	granted, err := m.loadLocked(ctx, uid)
	if err != nil {
		return err
	}
	expiries, err := m.loadExpiriesLocked(ctx, uid)
	if err != nil {
		return err
	}
	if !granted[target] {
		delete(expiries, target)
		return nil
	}
	delete(granted, target)
	delete(expiries, target)
	return m.saveLocked(ctx, uid, granted, expiries)
}

// ListGrants 按注册顺序返回 uid 当前有效的直接授予节点，已过期记录不返回
// 动态节点（如 admin.perm.check.<uid>）未注册，按标识升序追加在注册节点之后并给出点分父节点
// uid 为零或没有记录时返回空列表
//
// ListGrants returns the currently effective direct grants of uid in registration order, excluding expired records
// Dynamic nodes such as admin.perm.check.<uid> are not registered, so they follow the registered nodes in ascending order with their dotted parent
// A zero uid or a missing record yields an empty list
func (m *Manager) ListGrants(ctx context.Context, uid uint32) ([]Node, error) {
	if uid == 0 {
		return []Node{}, nil
	}
	granted, err := m.load(ctx, uid)
	if err != nil {
		return nil, err
	}
	nodes, order := m.graph()
	out := make([]Node, 0, len(order))
	known := make(map[string]bool, len(order))
	for _, id := range order {
		known[id] = true
		if granted[id] {
			out = append(out, nodes[id])
		}
	}
	dynamic := make([]string, 0, len(granted))
	for id := range granted {
		if !known[id] {
			dynamic = append(dynamic, id)
		}
	}
	sort.Strings(dynamic)
	for _, id := range dynamic {
		out = append(out, Node{ID: id, Name: "Dynamic permission", Parent: dynamicNodeParent(id)})
	}
	return out, nil
}

// GrantExpiries 返回 uid 当前有效直接授予的到期时间，0 表示永久有效
// 返回值只保留仍然生效的授予，已过期或已撤销的节点不会出现
//
// GrantExpiries returns the expiry of uid's currently effective direct grants, where zero means permanent
// The result keeps only still-effective grants, omitting expired or revoked nodes
func (m *Manager) GrantExpiries(ctx context.Context, uid uint32) (map[string]int64, error) {
	if uid == 0 {
		return map[string]int64{}, nil
	}
	granted, err := m.load(ctx, uid)
	if err != nil {
		return nil, err
	}
	kv, err := m.archive()
	if err != nil {
		return nil, err
	}
	expiries, err := loadExpiries(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(granted))
	for id := range granted {
		out[id] = expiries[id]
	}
	return out, nil
}

// graph 返回节点表与注册顺序的副本，避免调用方持有内部 map
//
// graph returns copies of the node map and registration order so callers cannot hold the internal map
func (m *Manager) graph() (map[string]Node, []string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	nodes := make(map[string]Node, len(m.nodes))
	for id, node := range m.nodes {
		nodes[id] = node
	}
	return nodes, append([]string(nil), m.order...)
}

// load 读取 uid 当前有效的直接授予集合，未配置存储接口时返回错误而不是放行
//
// load reads uid's currently effective direct grants, returning an error instead of allowing access when no store is configured
func (m *Manager) load(ctx context.Context, uid uint32) (map[string]bool, error) {
	m.mu.RLock()
	kv := m.kv
	m.mu.RUnlock()
	if kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return loadFrom(kv, ctx, uid)
}

// loadLocked 在调用方持有写锁时读取有效直接授予，读锁不重入
//
// loadLocked reads effective direct grants while the caller holds the write lock, avoiding re-entrant read locking
func (m *Manager) loadLocked(ctx context.Context, uid uint32) (map[string]bool, error) {
	if m.kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return loadFrom(m.kv, ctx, uid)
}

// loadExpiriesLocked 在调用方持有写锁时读取授予到期时间，缺少记录表示全部永久有效
//
// loadExpiriesLocked reads grant expiries while the caller holds the write lock, where a missing record means permanent grants
func (m *Manager) loadExpiriesLocked(ctx context.Context, uid uint32) (map[string]int64, error) {
	if m.kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return loadExpiries(m.kv, ctx, uid)
}

// loadFrom 从键值存档解析当前有效的节点标识集合，缺少记录或空串表示没有授予
// 节点标识先归一到统一 admin.* 命名，再按到期时间过滤，到期时间小于等于当前秒数视为失效
//
// loadFrom parses the currently effective node ID set from the archive, where a missing record or empty string means no grants
// Each ID normalizes to the unified admin.* naming and then filters by expiry, treating an expiry at or before the current second as expired
func loadFrom(kv store.ArchiveKVStore, ctx context.Context, uid uint32) (map[string]bool, error) {
	raw, err := kv.GetArchiveKV(ctx, uid, storeNamespace, grantsStoreKey)
	if errors.Is(err, store.ErrNotFound) || (err == nil && strings.TrimSpace(raw) == "") {
		return make(map[string]bool), nil
	}
	if err != nil {
		return nil, fmt.Errorf("permission: read grants uid=%d: %w", uid, err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("permission: decode grants uid=%d: %w", uid, err)
	}
	expiries, err := loadExpiries(kv, ctx, uid)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	granted := make(map[string]bool, len(ids))
	for _, rawID := range ids {
		id := canonicalNodeID(rawID)
		if id == "" {
			continue
		}
		if until := expiries[id]; until > 0 && until <= now {
			continue
		}
		granted[id] = true
	}
	return granted, nil
}

// loadExpiries 读取授予到期时间表，缺少记录表示没有到期限制
//
// loadExpiries reads the grant expiry map, where a missing record means no expiry limits
func loadExpiries(kv store.ArchiveKVStore, ctx context.Context, uid uint32) (map[string]int64, error) {
	raw, err := kv.GetArchiveKV(ctx, uid, storeNamespace, grantsExpiryKey)
	if errors.Is(err, store.ErrNotFound) || (err == nil && strings.TrimSpace(raw) == "") {
		return make(map[string]int64), nil
	}
	if err != nil {
		return nil, fmt.Errorf("permission: read grant expiries uid=%d: %w", uid, err)
	}
	var expiries map[string]int64
	if err := json.Unmarshal([]byte(raw), &expiries); err != nil {
		return nil, fmt.Errorf("permission: decode grant expiries uid=%d: %w", uid, err)
	}
	out := make(map[string]int64, len(expiries))
	for rawID, until := range expiries {
		id := canonicalNodeID(rawID)
		if id != "" && until > 0 {
			out[id] = until
		}
	}
	return out, nil
}

// saveLocked 在调用方持有写锁时把授予集合与到期时间排序后写回键值存档
//
// saveLocked sorts and writes the grant set and expiries while the caller holds the write lock
func (m *Manager) saveLocked(ctx context.Context, uid uint32, granted map[string]bool, expiries map[string]int64) error {
	ids := make([]string, 0, len(granted))
	for id := range granted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	raw, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("permission: encode grants uid=%d: %w", uid, err)
	}
	if err := m.kv.SetArchiveKV(ctx, uid, storeNamespace, grantsStoreKey, string(raw)); err != nil {
		return fmt.Errorf("permission: save grants uid=%d: %w", uid, err)
	}
	active := make(map[string]int64, len(expiries))
	for id, until := range expiries {
		if granted[id] && until > 0 {
			active[id] = until
		}
	}
	expiryRaw, err := json.Marshal(active)
	if err != nil {
		return fmt.Errorf("permission: encode grant expiries uid=%d: %w", uid, err)
	}
	if err := m.kv.SetArchiveKV(ctx, uid, storeNamespace, grantsExpiryKey, string(expiryRaw)); err != nil {
		return fmt.Errorf("permission: save grant expiries uid=%d: %w", uid, err)
	}
	return nil
}

// legacyNodeAliases 把历史节点标识映射到统一的 admin.* 标识，旧存档与旧命令继续生效
//
// legacyNodeAliases maps historical node IDs to the unified admin.* naming so legacy archives and commands keep working
var legacyNodeAliases = map[string]string{
	"chat":      AdminChatNodeID,
	"chat.mute": ChatMuteNodeID,
}

// canonicalNodeID 返回节点标识的统一形式，历史别名折算到 admin.*
//
// canonicalNodeID returns the unified form of a node ID, folding historical aliases into admin.*
func canonicalNodeID(id string) string {
	value := strings.TrimSpace(id)
	if canonical, ok := legacyNodeAliases[value]; ok {
		return canonical
	}
	return value
}

// nodeAncestors 返回按点分层级从自身到根的标识序列，授予任一祖先即覆盖目标节点
//
// nodeAncestors returns the dotted identifiers from the node up to its root, and a grant on any ancestor covers the target
func nodeAncestors(id string) []string {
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

// dynamicNodeParent 返回动态节点的点分父节点，未注册的动态节点据此在树形展示中挂到已有层级下
//
// dynamicNodeParent returns the dotted parent of a dynamic node so unregistered nodes still hang under an existing level in tree displays
func dynamicNodeParent(id string) string {
	index := strings.LastIndexByte(id, '.')
	if index <= 0 {
		return ""
	}
	return id[:index]
}

// isDynamicCheckNode 判断标识是否为 admin.perm.check.<uid> 动态节点，后缀必须是正整数
//
// isDynamicCheckNode reports whether an ID is an admin.perm.check.<uid> dynamic node whose suffix is a positive integer
func isDynamicCheckNode(id string) bool {
	if !strings.HasPrefix(id, PermCheckPrefix) {
		return false
	}
	suffix := id[len(PermCheckPrefix):]
	if suffix == "" {
		return false
	}
	value, err := strconv.ParseUint(suffix, 10, 32)
	return err == nil && value > 0
}

// grantableNode 判断节点是否可被授予：已注册节点或动态查询节点
// 调用方必须持有 m.mu 的读锁或写锁
//
// grantableNode reports whether a node may be granted: a registered node or a dynamic check node
// The caller must hold m.mu for reading or writing
func (m *Manager) grantableNode(id string) bool {
	if _, exists := m.nodes[id]; exists {
		return true
	}
	return isDynamicCheckNode(id)
}
