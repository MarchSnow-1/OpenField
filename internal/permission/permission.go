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
	"strings"
	"sync"

	"openfield/internal/store"
)

const (
	// RootNodeID 是内置管理员节点的标识，也是权限树的根
	//
	// RootNodeID identifies the built-in administrator node and the root of the tree
	RootNodeID = "admin"
	// ChatNodeID 是聊天控制台节点的标识
	//
	// ChatNodeID identifies the chat console node
	ChatNodeID = "chat"
	// ChatMuteNodeID 是聊天禁言子节点的标识
	//
	// ChatMuteNodeID identifies the chat mute child node
	ChatMuteNodeID = "chat.mute"
	// ChatKickNodeID 是聊天踢出子节点的标识
	//
	// ChatKickNodeID identifies the chat kick child node
	ChatKickNodeID = "chat.kick"

	storeNamespace = "permission"
	grantsStoreKey = "grants_json"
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
	{ID: ChatNodeID, Name: "Chat console", Parent: RootNodeID, Builtin: true},
	{ID: ChatMuteNodeID, Name: "Chat mute", Parent: ChatNodeID, Builtin: true},
	{ID: ChatKickNodeID, Name: "Chat kick", Parent: ChatNodeID, Builtin: true},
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

// Has 判定 uid 是否具备指定节点，沿父链向上查找任意已授予节点
// uid 为零、节点不存在、存档记录缺失或存档内容损坏时返回 false，不因配置缺失而放行
// 存储读取出错时同样返回 false 并把错误交给调用方
//
// Has reports whether uid holds the node, walking up the parent chain for any granted ancestor
// A zero uid, an unknown node, a missing record, or malformed stored data returns false without granting access
// A storage read failure also returns false and passes the error to the caller
func (m *Manager) Has(ctx context.Context, uid uint32, nodeID string) (bool, error) {
	if uid == 0 || nodeID == "" {
		return false, nil
	}
	nodes, _ := m.graph()
	if _, exists := nodes[nodeID]; !exists {
		return false, nil
	}
	granted, err := m.load(ctx, uid)
	if err != nil {
		return false, err
	}
	visited := make(map[string]bool)
	for id := nodeID; id != "" && !visited[id]; id = nodes[id].Parent {
		visited[id] = true
		if granted[id] {
			return true, nil
		}
		if _, exists := nodes[id]; !exists {
			break
		}
	}
	return false, nil
}

// Grant 给 uid 授予指定节点，节点必须已注册且 uid 必须为正整数
// 写入在同一管理器内串行执行，重复授予不产生额外写入
//
// Grant gives uid the specified node, which must be registered and have a positive uid
// Writes are serialized within one manager, and a duplicate grant performs no extra write
func (m *Manager) Grant(ctx context.Context, uid uint32, nodeID string) error {
	if uid == 0 {
		return errors.New("permission: uid must be positive")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.nodes[nodeID]; !exists {
		return fmt.Errorf("permission: unknown node %q", nodeID)
	}
	granted, err := m.loadLocked(ctx, uid)
	if err != nil {
		return err
	}
	if granted[nodeID] {
		return nil
	}
	granted[nodeID] = true
	return m.saveLocked(ctx, uid, granted)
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.nodes[nodeID]; !exists {
		return fmt.Errorf("permission: unknown node %q", nodeID)
	}
	granted, err := m.loadLocked(ctx, uid)
	if err != nil {
		return err
	}
	if !granted[nodeID] {
		return nil
	}
	delete(granted, nodeID)
	return m.saveLocked(ctx, uid, granted)
}

// ListGrants 按注册顺序返回 uid 已直接授予的节点定义，父链继承的节点不在结果中
// uid 为零或没有记录时返回空列表
//
// ListGrants returns the node definitions directly granted to uid in registration order, excluding nodes inherited through parents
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
	for _, id := range order {
		if granted[id] {
			out = append(out, nodes[id])
		}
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

// load 读取 uid 的授予集合，未配置存储接口时返回错误而不是放行
//
// load reads the grant set of uid and returns an error instead of allowing access when no store is configured
func (m *Manager) load(ctx context.Context, uid uint32) (map[string]bool, error) {
	m.mu.RLock()
	kv := m.kv
	m.mu.RUnlock()
	if kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return loadFrom(kv, ctx, uid)
}

// loadLocked 在调用方持有写锁时读取授予集合，读锁不重入
//
// loadLocked reads the grant set while the caller holds the write lock, avoiding re-entrant read locking
func (m *Manager) loadLocked(ctx context.Context, uid uint32) (map[string]bool, error) {
	if m.kv == nil {
		return nil, errors.New("permission: store is not configured")
	}
	return loadFrom(m.kv, ctx, uid)
}

// loadFrom 从键值存档解析节点标识集合，缺少记录或空串表示没有授予
//
// loadFrom parses the node ID set from the archive, where a missing record or empty string means no grants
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
	granted := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			granted[id] = true
		}
	}
	return granted, nil
}

// saveLocked 在调用方持有写锁时把授予集合排序后写回键值存档
//
// saveLocked sorts the grant set and writes it back while the caller holds the write lock
func (m *Manager) saveLocked(ctx context.Context, uid uint32, granted map[string]bool) error {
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
	return nil
}
