// 本文件实现 OpenField v0.1.0 的场景频道玩家管理与同屏广播逻辑
// 通过按 (scene_id, channel_id) 分组维护在线会话，支持多人同屏进入、离开、移动同步、聊天与动作广播
//
// This file implements scene-channel player tracking and multiplayer broadcast helpers for OpenField v0.1.0
// Online sessions are indexed by (scene_id, channel_id) to support entering, leaving, movement sync, chat, and emote broadcasts
package game

import (
	"sort"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
)

const (
	// DefaultGuideSceneID 表示新玩家首次登录进入的新手创角与引导场景编号（SceneGuide）
	//
	// DefaultGuideSceneID is the onboarding and character creation guide scene ID for new players
	DefaultGuideSceneID uint32 = 100

	// DefaultHubSceneID 表示罗塔广场主大厅的场景编号
	//
	// DefaultHubSceneID is the Rota Plaza main hub scene ID
	DefaultHubSceneID uint32 = 9999

	// DefaultStarterCharID 表示默认初始探索员角色编号（菲）
	//
	// DefaultStarterCharID is the starter character ID assigned to newly initialized local profiles
	DefaultStarterCharID uint32 = 101001

	// DefaultStarterClothesID 与 DefaultStarterHairID 为初始角色的默认服装与发型，缺失会导致客户端不渲染人物网格
	//
	// DefaultStarterClothesID and DefaultStarterHairID provide the default outfit and hair required for Unity to render the character mesh
	DefaultStarterClothesID uint32 = 4011013
	DefaultStarterHairID    uint32 = 4011012
	DefaultStarterWeaponID  uint32 = 1403401
)

// SceneKey 标识单个场景下的独立频道房间
//
// SceneKey identifies a specific channel instance within a scene
type SceneKey struct {
	SceneID   uint32
	ChannelID uint32
}

// ScenePos 表示场景内的三维定点坐标（与客户端 Vector3 一致，单位 1/100 米）
//
// ScenePos holds integer 3D scene coordinates matching the client Vector3 wire scale
type ScenePos struct {
	X int32
	Y int32
	Z int32
}

// SceneRot 表示场景内的三维欧拉角（与客户端 Vector3 一致）
//
// SceneRot holds integer 3D rotation angles matching the client Vector3 wire scale
type SceneRot struct {
	X int32
	Y int32
	Z int32
}

// PlayerLiveState 缓存在线玩家在当前场景内的最新坐标、朝向、角色 ID、乐器演奏状态与最近一帧同步快照
//
// PlayerLiveState caches an online player's latest scene position, rotation, character ID, musical state, and last PlayerRecorderData snapshot
type PlayerLiveState struct {
	HasPos             bool
	Pos                ScenePos
	HasRot             bool
	Rot                SceneRot
	CharID             uint32
	MusicalItemID      uint32
	MusicalItemInstID  int64
	MusicalItemSource  any
	PlayingNoteID      uint32
	PlayingNoteStartMs int64
	SuppressSyncUntil  time.Time
	LastRecord         *dynamicpb.Message
}

// PeerSnapshot 封装单名在线玩家的 ID 与最近一帧原始移动同步消息，供新入频道时直接补推 1206
//
// PeerSnapshot pairs an online peer's player ID with its latest native PlayerRecorderData message for initial 1206 sync
type PeerSnapshot struct {
	PlayerID uint32
	Record   *dynamicpb.Message
}

// sceneSyncCullPlan 保存单个接收者裁剪后的同伴顺序，PIDs 已按距离由近到远排列并截断到 top-N
//
// sceneSyncCullPlan holds one recipient's culled peer order, with PIDs sorted nearest-first and truncated to top-N
type sceneSyncCullPlan struct {
	PIDs []uint32
}

// sceneSyncCullMover 记录参与网格分桶的移动玩家及其最新坐标
//
// sceneSyncCullMover records one moving player and its latest position for grid bucketing
type sceneSyncCullMover struct {
	PID uint32
	Pos ScenePos
}

// sceneSyncGridCell 表示水平 XZ 平面上的一个正方形网格单元
//
// sceneSyncGridCell identifies one square cell on the horizontal XZ plane
type sceneSyncGridCell struct {
	X int64
	Z int64
}

// KeptActionStatus 缓存玩家在当前频道最近一条持久交互姿态及其推送类型，用于 1016.status 与晚入场 1922 补发
//
// KeptActionStatus caches a player's latest persistent interaction status in one channel for 1016.status and late-join 1922 replay
type KeptActionStatus struct {
	Status   map[string]any
	PushType any
}

// sceneAOIDiff 描述单次视野对账后某位收件人的进出视野变化及当前可见同伴列表
//
// sceneAOIDiff describes one recipient's AOI enter/leave transitions and current ordered visible peer list after reconciliation
type sceneAOIDiff struct {
	Peer    *netx.Session
	Entered []*netx.Session
	Exited  []uint32
	Visible []uint32
}

// SceneManager 维护全部在线玩家在各场景频道中的分布与实时位置快照，提供广播能力
//
// SceneManager tracks online sessions and live transform snapshots across scene channels and provides broadcast helpers
type SceneManager struct {
	mu               sync.RWMutex
	channels         map[SceneKey]map[uint64]*netx.Session
	live             map[uint64]*PlayerLiveState
	pendingSync      map[SceneKey]map[uint32][]*dynamicpb.Message
	multiAction      map[uint32][]uint32
	keptActionStatus map[SceneKey]map[uint32]KeptActionStatus
	visible          map[uint64]map[uint32]struct{}
}

// NewSceneManager 初始化空的场景频道管理器
//
// NewSceneManager creates an empty scene channel manager
func NewSceneManager() *SceneManager {
	return &SceneManager{
		channels:         make(map[SceneKey]map[uint64]*netx.Session),
		live:             make(map[uint64]*PlayerLiveState),
		pendingSync:      make(map[SceneKey]map[uint32][]*dynamicpb.Message),
		multiAction:      make(map[uint32][]uint32),
		keptActionStatus: make(map[SceneKey]map[uint32]KeptActionStatus),
		visible:          make(map[uint64]map[uint32]struct{}),
	}
}

// Join 将会话加入目标场景频道并返回同频道内的其他在线会话列表
// 加入前按玩家编号清理该玩家在其他频道及目标频道内的旧会话条目与实时缓存，避免重放 1005 造成同一玩家跨频道累积
//
// Join adds sess to the target scene channel and returns the other sessions currently in that channel
// Before adding, it removes this player's older session entries and live caches from every channel by player ID so replayed 1005 requests cannot accumulate one player across channels
func (m *SceneManager) Join(sess *netx.Session, sceneID, channelID uint32) []*netx.Session {
	pid, _ := sess.PlayerInfo()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	m.mu.Lock()
	defer m.mu.Unlock()

	for chKey, bucket := range m.channels {
		for id, other := range bucket {
			if id == sess.ID() || other == nil {
				continue
			}
			otherPID, _ := other.PlayerInfo()
			if pid == 0 || otherPID != pid {
				continue
			}
			delete(bucket, id)
			delete(m.live, id)
			delete(m.visible, id)
		}
		if len(bucket) == 0 {
			delete(m.channels, chKey)
		}
	}
	if pid != 0 {
		for chKey, chQueue := range m.pendingSync {
			delete(chQueue, pid)
			if len(chQueue) == 0 {
				delete(m.pendingSync, chKey)
			}
		}
		// 同一玩家的旧会话已按编号清理，其持久姿态缓存也随之失效
		// The previous sessions of this player are already dropped by ID, so their kept status cache expires with them
		m.clearKeptActionStatusForPlayerLocked(pid)
	}

	bucket, ok := m.channels[key]
	if !ok {
		bucket = make(map[uint64]*netx.Session)
		m.channels[key] = bucket
	}
	peers := make([]*netx.Session, 0, len(bucket))
	for id, other := range bucket {
		if id != sess.ID() {
			peers = append(peers, other)
		}
	}
	bucket[sess.ID()] = sess
	sess.SetLocation(sceneID, channelID)
	return peers
}

// Leave 将会话从其当前所在场景频道移除，清理实时位置缓存并返回同频道内剩余的其他在线会话
//
// Leave removes sess from its current scene channel, clears its cached transform, and returns the remaining peer sessions
func (m *SceneManager) Leave(sess *netx.Session) []*netx.Session {
	if sess == nil {
		return nil
	}
	sceneID, channelID := sess.Location()
	pid, _ := sess.PlayerInfo()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	m.mu.Lock()
	defer m.mu.Unlock()

	bucket, ok := m.channels[key]
	if !ok {
		return nil
	}
	// 仅当频道桶内登记的正是当前会话实例时才执行移出与清理，防止未入频或外部会话误踢在线玩家
	//
	// Only remove and clean up when the bucket holds this exact session instance, preventing unjoined or foreign sessions from evicting an active player
	if existing, exists := bucket[sess.ID()]; !exists || existing != sess {
		return nil
	}
	delete(m.live, sess.ID())
	delete(m.visible, sess.ID())
	if pid != 0 {
		if chQueue, ok := m.pendingSync[key]; ok {
			delete(chQueue, pid)
			if len(chQueue) == 0 {
				delete(m.pendingSync, key)
			}
		}
	}
	delete(bucket, sess.ID())
	m.clearKeptActionStatusLocked(key, pid)
	peers := make([]*netx.Session, 0, len(bucket))
	for otherID, other := range bucket {
		if vis, tracked := m.visible[otherID]; tracked && pid != 0 {
			if _, seen := vis[pid]; !seen {
				continue
			}
			delete(vis, pid)
		}
		peers = append(peers, other)
	}
	if len(bucket) == 0 {
		delete(m.channels, key)
	}
	return peers
}

// SetKeptActionStatus 写入指定玩家在场景频道中的持久交互姿态，status 为空时等价于清除
//
// SetKeptActionStatus stores one player's persistent interaction status in a scene channel, with an empty status clearing the entry
func (m *SceneManager) SetKeptActionStatus(sceneID, channelID, pid uint32, status map[string]any, pushType any) {
	if pid == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(status) == 0 {
		m.clearKeptActionStatusLocked(SceneKey{SceneID: sceneID, ChannelID: channelID}, pid)
		return
	}
	cloned := make(map[string]any, len(status))
	for key, value := range status {
		cloned[key] = value
	}
	if m.keptActionStatus == nil {
		m.keptActionStatus = make(map[SceneKey]map[uint32]KeptActionStatus)
	}
	channelKey := SceneKey{SceneID: sceneID, ChannelID: channelID}
	if m.keptActionStatus[channelKey] == nil {
		m.keptActionStatus[channelKey] = make(map[uint32]KeptActionStatus)
	}
	m.keptActionStatus[channelKey][pid] = KeptActionStatus{Status: cloned, PushType: pushType}
}

// ClearKeptActionStatus 清除指定玩家在场景频道中的持久交互姿态
//
// ClearKeptActionStatus removes one player's persistent interaction status from the given scene channel
func (m *SceneManager) ClearKeptActionStatus(sceneID, channelID, pid uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clearKeptActionStatusLocked(SceneKey{SceneID: sceneID, ChannelID: channelID}, pid)
}

// GetKeptActionStatus 读取指定玩家在场景频道中的持久交互姿态
//
// GetKeptActionStatus returns one player's persistent interaction status in the given scene channel
func (m *SceneManager) GetKeptActionStatus(sceneID, channelID, pid uint32) (KeptActionStatus, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	bucket, ok := m.keptActionStatus[SceneKey{SceneID: sceneID, ChannelID: channelID}]
	if !ok {
		return KeptActionStatus{}, false
	}
	kept, ok := bucket[pid]
	return kept, ok
}

// clearKeptActionStatusLocked 在持有 m.mu 时删除一个频道内指定玩家的姿态缓存
//
// clearKeptActionStatusLocked removes one player's cached status from a channel while m.mu is held
func (m *SceneManager) clearKeptActionStatusLocked(key SceneKey, pid uint32) {
	bucket, ok := m.keptActionStatus[key]
	if !ok {
		return
	}
	delete(bucket, pid)
	if len(bucket) == 0 {
		delete(m.keptActionStatus, key)
	}
}

// clearKeptActionStatusForPlayerLocked 在持有 m.mu 时删除该玩家在所有频道的姿态缓存
//
// clearKeptActionStatusForPlayerLocked removes one player's cached status across every channel while m.mu is held
func (m *SceneManager) clearKeptActionStatusForPlayerLocked(pid uint32) {
	for key := range m.keptActionStatus {
		m.clearKeptActionStatusLocked(key, pid)
	}
}

// liveEntryForSessionLocked 在持锁状态下查找会话所属频道并复用其 live 条目
// 仅当会话确实位于某个有效频道桶内时才允许写入缓存，避免离线或尚未入频的会话残留僵尸条目
//
// liveEntryForSessionLocked finds a session's channel and reuses its live entry while the lock is held
// A cache entry is only writable when the session belongs to a valid channel bucket, which prevents stale entries for offline or not-yet-joined sessions
func (m *SceneManager) liveEntryForSessionLocked(sessID uint64) *PlayerLiveState {
	if sessID == 0 {
		return nil
	}
	for key, bucket := range m.channels {
		if key.SceneID == 0 {
			continue
		}
		if sess, ok := bucket[sessID]; !ok || sess == nil {
			continue
		}
		st, ok := m.live[sessID]
		if !ok {
			st = &PlayerLiveState{}
			m.live[sessID] = st
		}
		return st
	}
	return nil
}

// UpdateLiveState 更新指定会话的最新位置、朝向、角色与原始同步消息快照
// 会话不在任何有效频道桶内时直接返回，不创建 live 缓存条目
//
// UpdateLiveState updates the cached position, rotation, character ID, and native recorder snapshot for a session
// It returns without creating a live entry when the session is not present in any valid channel bucket
func (m *SceneManager) UpdateLiveState(sessID uint64, pos ScenePos, hasPos bool, rot SceneRot, hasRot bool, charID uint32, rec *dynamicpb.Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.liveEntryForSessionLocked(sessID)
	if st == nil {
		return
	}
	if hasPos {
		st.HasPos = true
		st.Pos = pos
	}
	if hasRot {
		st.HasRot = true
		st.Rot = rot
	}
	if charID != 0 {
		st.CharID = charID
	}
	if rec != nil {
		if cloned, ok := proto.Clone(rec).(*dynamicpb.Message); ok {
			st.LastRecord = cloned
		}
	}
}

// SetMusicalItem 更新指定会话当前手持或放置的乐器状态，放下乐器时同步清空正在演奏的音符
// 会话不在任何有效频道桶内时直接返回，不创建 live 缓存条目
//
// SetMusicalItem updates the equipped musical instrument state for a session and clears the active note when unequipped
// It returns without creating a live entry when the session is not present in any valid channel bucket
func (m *SceneManager) SetMusicalItem(sessID uint64, itemID uint32, instID int64, source any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.liveEntryForSessionLocked(sessID)
	if st == nil {
		return
	}
	st.MusicalItemID = itemID
	st.MusicalItemInstID = instID
	if instID == 0 {
		st.MusicalItemSource = nil
		st.PlayingNoteID = 0
		st.PlayingNoteStartMs = 0
	} else {
		st.MusicalItemSource = source
	}
}

// SetPlayingMusicNote 更新指定会话当前正在演奏的音符编号与起始毫秒时间戳
// 会话不在任何有效频道桶内时直接返回，避免离线会话残留 live 缓存条目
//
// SetPlayingMusicNote updates the currently playing music note ID and start timestamp in milliseconds for a session
// It returns without creating a live entry when the session is not present in any valid channel bucket
func (m *SceneManager) SetPlayingMusicNote(sessID uint64, noteID uint32, startMs int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.liveEntryForSessionLocked(sessID)
	if st == nil {
		return
	}
	st.PlayingNoteID = noteID
	if noteID == 0 {
		st.PlayingNoteStartMs = 0
	} else {
		st.PlayingNoteStartMs = startMs
	}
}

// EnqueueSyncRecord 将玩家的移动同步帧加入当前频道待广播批次，处于多人动作入场保护窗口内时直接丢弃旧帧
//
// EnqueueSyncRecord queues a player's recorder frame for the next batched 1206 flush, dropping stale frames during multiplayer-action entry suppression
func (m *SceneManager) EnqueueSyncRecord(sceneID, channelID, playerID uint32, sessID uint64, rec *dynamicpb.Message) bool {
	if sceneID == 0 || playerID == 0 || rec == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.live[sessID]; st != nil && !st.SuppressSyncUntil.IsZero() && time.Now().Before(st.SuppressSyncUntil) {
		return false
	}
	cloned, ok := proto.Clone(rec).(*dynamicpb.Message)
	if !ok || cloned == nil {
		return false
	}
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	chQueue, ok := m.pendingSync[key]
	if !ok {
		chQueue = make(map[uint32][]*dynamicpb.Message)
		m.pendingSync[key] = chQueue
	}
	list := chQueue[playerID]
	if len(list) >= 4 {
		list = list[len(list)-3:]
	}
	chQueue[playerID] = append(list, cloned)
	return true
}

// DrainPendingSync 原子取出并清空全部频道已累积的待广播移动同步批次
//
// DrainPendingSync atomically swaps out all queued per-channel recorder frames for batched 1206 broadcast
func (m *SceneManager) DrainPendingSync() map[SceneKey]map[uint32][]*dynamicpb.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.pendingSync) == 0 {
		return nil
	}
	drained := m.pendingSync
	m.pendingSync = make(map[SceneKey]map[uint32][]*dynamicpb.Message)
	return drained
}

// SuppressSync 在多人动作达成后短时间内丢弃参与者未对齐前的在途位置帧，并清除队列中残留的旧帧
// 仅对指定频道桶内实际存在的会话生效，不在此频道内的会话不会创建 live 缓存条目
//
// SuppressSync drops in-flight pre-snap movement frames for participants right after a multiplayer action starts and purges already-queued frames
// Only sessions present in the target channel bucket are affected, and sessions outside that bucket do not create live cache entries
func (m *SceneManager) SuppressSync(sessIDs []uint64, pids []uint32, key SceneKey, duration time.Duration) {
	until := time.Now().Add(duration)
	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.channels[key]
	for _, sid := range sessIDs {
		if sid == 0 {
			continue
		}
		if bucket == nil {
			continue
		}
		if sess, ok := bucket[sid]; !ok || sess == nil {
			continue
		}
		st, ok := m.live[sid]
		if !ok {
			st = &PlayerLiveState{}
			m.live[sid] = st
		}
		st.SuppressSyncUntil = until
	}
	if chQueue, ok := m.pendingSync[key]; ok {
		for _, pid := range pids {
			delete(chQueue, pid)
		}
		if len(chQueue) == 0 {
			delete(m.pendingSync, key)
		}
	}
}

// ClearSyncSuppression 立即解除指定会话的同步帧保护窗口
//
// ClearSyncSuppression clears the movement sync suppression window for the given sessions immediately
func (m *SceneManager) ClearSyncSuppression(sessIDs []uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sid := range sessIDs {
		if st := m.live[sid]; st != nil {
			st.SuppressSyncUntil = time.Time{}
		}
	}
}

// IsSyncSuppressed 检查指定会话当前是否处于多人动作入场同步帧保护窗口内
//
// IsSyncSuppressed reports whether the session is currently inside the multiplayer-action sync suppression window
func (m *SceneManager) IsSyncSuppressed(sessID uint64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.live[sessID]
	return st != nil && !st.SuppressSyncUntil.IsZero() && time.Now().Before(st.SuppressSyncUntil)
}

// SetMultiActionGroup 记录正在共同执行多人动作的玩家组，替换旧分组关系
//
// SetMultiActionGroup records the active multiplayer action participant group, replacing any previous membership
func (m *SceneManager) SetMultiActionGroup(pids []uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, pid := range pids {
		if old, ok := m.multiAction[pid]; ok {
			for _, member := range old {
				delete(m.multiAction, member)
			}
		}
	}
	group := append([]uint32(nil), pids...)
	for _, pid := range group {
		if pid != 0 {
			m.multiAction[pid] = group
		}
	}
}

// DissolveMultiActionGroup 解散玩家所在的多人动作分组并返回除其本人外的同伴 ID 列表
//
// DissolveMultiActionGroup removes the player's active multiplayer action group and returns the other participant IDs
func (m *SceneManager) DissolveMultiActionGroup(pid uint32) []uint32 {
	if pid == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	group, ok := m.multiAction[pid]
	if !ok {
		return nil
	}
	partners := make([]uint32, 0, len(group))
	for _, member := range group {
		delete(m.multiAction, member)
		if member != 0 && member != pid {
			partners = append(partners, member)
		}
	}
	return partners
}

// GetLiveState 读取指定会话当前缓存的实时位置与角色状态
//
// GetLiveState returns the cached transform and character state for a session
func (m *SceneManager) GetLiveState(sessID uint64) (PlayerLiveState, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.live[sessID]
	if !ok || st == nil {
		return PlayerLiveState{}, false
	}
	return *st, true
}

// PeerSnapshots 返回目标频道内除 excludeID 外所有已有最近同步帧的玩家快照
//
// PeerSnapshots returns cached native recorder snapshots for all peers in the channel except excludeID
func (m *SceneManager) PeerSnapshots(sceneID, channelID uint32, excludeID uint64) []PeerSnapshot {
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	m.mu.RLock()
	defer m.mu.RUnlock()
	bucket, ok := m.channels[key]
	if !ok {
		return nil
	}
	out := make([]PeerSnapshot, 0, len(bucket))
	for id, other := range bucket {
		if excludeID != 0 && id == excludeID {
			continue
		}
		pid, _ := other.PlayerInfo()
		if pid == 0 {
			continue
		}
		if st := m.live[id]; st != nil && st.LastRecord != nil {
			out = append(out, PeerSnapshot{
				PlayerID: pid,
				Record:   st.LastRecord,
			})
		}
	}
	return out
}

// planSceneSyncCull 为一批接收者计算距离裁剪结果，网格只构建一次并在每个接收者间复用
// 网格边长取裁剪半径，圆内任意两点在 XZ 轴上的格坐标差不超过 1，因此查询 3x3 邻格即可覆盖半径内全部候选
// 坐标缺失的候选玩家按 PID 稳定追加到未满的 topN，缺少坐标的接收者不建计划并由调用方回退到完整批次
//
// planSceneSyncCull computes distance culling for a batch of recipients, building the grid once and reusing it across recipients
// The cell size equals the culling radius, so any point inside the radius differs by at most one cell on each XZ axis and a 3x3 neighbour query covers every candidate
// Candidate players without coordinates are appended to unfilled topN plans in PID order, while recipients without coordinates get no plan and callers fall back to the full batch
func (m *SceneManager) planSceneSyncCull(sceneID, channelID uint32, candidatePIDs map[uint32]struct{}, recipientPIDs []uint32, radius int32, topN int) map[uint32]sceneSyncCullPlan {
	if radius <= 0 || topN <= 0 || len(candidatePIDs) == 0 || len(recipientPIDs) == 0 {
		return nil
	}
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	m.mu.RLock()
	defer m.mu.RUnlock()
	bucket := m.channels[key]
	if len(bucket) == 0 {
		return nil
	}

	recipientSet := make(map[uint32]struct{}, len(recipientPIDs))
	for _, pid := range recipientPIDs {
		if pid != 0 {
			recipientSet[pid] = struct{}{}
		}
	}
	if len(recipientSet) == 0 {
		return nil
	}

	movers := make([]sceneSyncCullMover, 0, len(candidatePIDs))
	coordinateLess := make([]uint32, 0, len(candidatePIDs))
	origins := make(map[uint32]ScenePos, len(recipientSet))
	for sessID, sess := range bucket {
		if sess == nil {
			continue
		}
		pid, _ := sess.PlayerInfo()
		if pid == 0 {
			continue
		}
		st := m.live[sessID]
		if st == nil || !st.HasPos {
			if _, ok := candidatePIDs[pid]; ok {
				coordinateLess = append(coordinateLess, pid)
			}
			continue
		}
		if _, ok := candidatePIDs[pid]; ok {
			movers = append(movers, sceneSyncCullMover{PID: pid, Pos: st.Pos})
		}
		if _, ok := recipientSet[pid]; ok {
			origins[pid] = st.Pos
		}
	}
	if len(origins) == 0 {
		return nil
	}
	sort.Slice(coordinateLess, func(i, j int) bool { return coordinateLess[i] < coordinateLess[j] })

	cellSize := int64(radius)
	grid := make(map[sceneSyncGridCell][]sceneSyncCullMover, len(movers))
	for _, mover := range movers {
		cell := sceneSyncGridCell{
			X: sceneSyncFloorDiv(int64(mover.Pos.X), cellSize),
			Z: sceneSyncFloorDiv(int64(mover.Pos.Z), cellSize),
		}
		grid[cell] = append(grid[cell], mover)
	}

	radiusSq := cellSize * cellSize
	plans := make(map[uint32]sceneSyncCullPlan, len(origins))
	for recipientPID, origin := range origins {
		cell := sceneSyncGridCell{
			X: sceneSyncFloorDiv(int64(origin.X), cellSize),
			Z: sceneSyncFloorDiv(int64(origin.Z), cellSize),
		}
		type nearbyPeer struct {
			pid    uint32
			distSq int64
		}
		nearby := make([]nearbyPeer, 0, topN)
		for dx := int64(-1); dx <= 1; dx++ {
			for dz := int64(-1); dz <= 1; dz++ {
				for _, mover := range grid[sceneSyncGridCell{X: cell.X + dx, Z: cell.Z + dz}] {
					if mover.PID == 0 || mover.PID == recipientPID {
						continue
					}
					deltaX := int64(mover.Pos.X) - int64(origin.X)
					deltaZ := int64(mover.Pos.Z) - int64(origin.Z)
					distSq := deltaX*deltaX + deltaZ*deltaZ
					if distSq <= radiusSq {
						nearby = append(nearby, nearbyPeer{pid: mover.PID, distSq: distSq})
					}
				}
			}
		}
		sort.Slice(nearby, func(i, j int) bool {
			if nearby[i].distSq != nearby[j].distSq {
				return nearby[i].distSq < nearby[j].distSq
			}
			return nearby[i].pid < nearby[j].pid
		})
		if len(nearby) > topN {
			nearby = nearby[:topN]
		}
		pids := make([]uint32, len(nearby), topN)
		for i, peer := range nearby {
			pids[i] = peer.pid
		}
		for _, pid := range coordinateLess {
			if len(pids) >= topN {
				break
			}
			if pid == recipientPID {
				continue
			}
			pids = append(pids, pid)
		}
		plans[recipientPID] = sceneSyncCullPlan{PIDs: pids}
	}
	return plans
}

// sceneSyncFloorDiv 返回向下取整的整数除法，负坐标也能落到连续的网格单元
//
// sceneSyncFloorDiv returns floor division so negative coordinates map to contiguous grid cells
func sceneSyncFloorDiv(value, divisor int64) int64 {
	quotient := value / divisor
	if value%divisor != 0 && (value < 0) != (divisor < 0) {
		quotient--
	}
	return quotient
}

// InitSessionAOI 在会话刚加入或同频传送后初始化其视野集合，并同步更新同频道其他会话的视野
// 返回新会话初始可见同伴（用于 1016/1922/1206）、应收到新会话 ENTER 的同伴，以及因新会话传送远离而应收到 LEAVE 的同伴
//
// InitSessionAOI initializes the AOI visibility set for a newly joined or teleported session and updates peer visibility
// It returns peers initially visible to sess (for 1016/1922/1206), peers that should receive ENTER, and peers that should receive LEAVE if sess teleported away
func (m *SceneManager) InitSessionAOI(sess *netx.Session, sceneID, channelID uint32, enterRadius int32, topN int) (visiblePeers []*netx.Session, notifyEnterTo []*netx.Session, notifyLeaveTo []*netx.Session) {
	if sess == nil || enterRadius <= 0 || topN <= 0 {
		return nil, nil, nil
	}
	pid, _ := sess.PlayerInfo()
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}

	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.channels[key]
	if len(bucket) == 0 {
		return nil, nil, nil
	}

	selfSt := m.live[sess.ID()]
	selfHasPos := selfSt != nil && selfSt.HasPos
	var selfPos ScenePos
	if selfHasPos {
		selfPos = selfSt.Pos
	}
	radiusSq := int64(enterRadius) * int64(enterRadius)

	type candidate struct {
		sess   *netx.Session
		pid    uint32
		distSq int64
		hasPos bool
	}
	nearby := make([]candidate, 0, len(bucket))
	coordinateLess := make([]candidate, 0, 4)

	for otherID, other := range bucket {
		if other == nil || otherID == sess.ID() {
			continue
		}
		otherPID, _ := other.PlayerInfo()
		if otherPID == 0 {
			continue
		}
		otherSt := m.live[otherID]
		otherHasPos := otherSt != nil && otherSt.HasPos
		inRange := true
		var distSq int64
		if selfHasPos && otherHasPos {
			dx := int64(otherSt.Pos.X) - int64(selfPos.X)
			dz := int64(otherSt.Pos.Z) - int64(selfPos.Z)
			distSq = dx*dx + dz*dz
			inRange = distSq <= radiusSq
		}

		if inRange {
			if otherHasPos {
				nearby = append(nearby, candidate{sess: other, pid: otherPID, distSq: distSq, hasPos: true})
			} else {
				coordinateLess = append(coordinateLess, candidate{sess: other, pid: otherPID})
			}
		}

		if pid != 0 {
			otherVis := m.visible[otherID]
			_, alreadySeen := otherVis[pid]
			if inRange && (alreadySeen || len(otherVis) < topN) {
				if otherVis == nil {
					otherVis = make(map[uint32]struct{}, topN)
					m.visible[otherID] = otherVis
				}
				otherVis[pid] = struct{}{}
				notifyEnterTo = append(notifyEnterTo, other)
			} else if !inRange && alreadySeen {
				delete(otherVis, pid)
				notifyLeaveTo = append(notifyLeaveTo, other)
			}
		}
	}

	sort.Slice(nearby, func(i, j int) bool {
		if nearby[i].distSq != nearby[j].distSq {
			return nearby[i].distSq < nearby[j].distSq
		}
		return nearby[i].pid < nearby[j].pid
	})
	sort.Slice(coordinateLess, func(i, j int) bool { return coordinateLess[i].pid < coordinateLess[j].pid })

	selfVis := make(map[uint32]struct{}, topN)
	visiblePeers = make([]*netx.Session, 0, topN)
	for _, c := range nearby {
		if len(visiblePeers) >= topN {
			break
		}
		visiblePeers = append(visiblePeers, c.sess)
		selfVis[c.pid] = struct{}{}
	}
	for _, c := range coordinateLess {
		if len(visiblePeers) >= topN {
			break
		}
		visiblePeers = append(visiblePeers, c.sess)
		selfVis[c.pid] = struct{}{}
	}
	m.visible[sess.ID()] = selfVis
	return visiblePeers, notifyEnterTo, notifyLeaveTo
}

// ReconcileAOI 按进入半径、离开迟滞半径与人数上限对整个频道做一次视野对账
// 仅需构建一次 XZ 网格并在频道内所有收件人间复用，返回每位收件人新进视野（需 1208 ENTER）、离开视野（需 1208 LEAVE）与当前有序可见列表
//
// ReconcileAOI reconciles AOI visibility for every session in a scene channel using enter radius, hysteresis leave radius, and a top-N peer cap
// It builds the XZ spatial grid once per tick and returns per-recipient entered sessions (1208 ENTER), exited PIDs (1208 LEAVE), and ordered visible PIDs
func (m *SceneManager) ReconcileAOI(sceneID, channelID uint32, enterRadius, leaveRadius int32, topN int) []sceneAOIDiff {
	if enterRadius <= 0 || topN <= 0 {
		return nil
	}
	if leaveRadius < enterRadius {
		leaveRadius = enterRadius
	}
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}

	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.channels[key]
	if len(bucket) == 0 {
		return nil
	}

	type peerNode struct {
		sessID uint64
		sess   *netx.Session
		pid    uint32
		pos    ScenePos
		hasPos bool
	}
	nodes := make([]peerNode, 0, len(bucket))
	coordinateLess := make([]peerNode, 0, 4)
	byPID := make(map[uint32]*netx.Session, len(bucket))

	cellSize := int64(leaveRadius)
	grid := make(map[sceneSyncGridCell][]peerNode, len(bucket))

	for sessID, sess := range bucket {
		if sess == nil {
			continue
		}
		pid, _ := sess.PlayerInfo()
		if pid == 0 {
			continue
		}
		byPID[pid] = sess
		st := m.live[sessID]
		node := peerNode{sessID: sessID, sess: sess, pid: pid}
		if st != nil && st.HasPos {
			node.hasPos = true
			node.pos = st.Pos
			cell := sceneSyncGridCell{
				X: sceneSyncFloorDiv(int64(node.pos.X), cellSize),
				Z: sceneSyncFloorDiv(int64(node.pos.Z), cellSize),
			}
			grid[cell] = append(grid[cell], node)
		} else {
			coordinateLess = append(coordinateLess, node)
		}
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil
	}
	sort.Slice(coordinateLess, func(i, j int) bool { return coordinateLess[i].pid < coordinateLess[j].pid })

	enterSq := int64(enterRadius) * int64(enterRadius)
	leaveSq := int64(leaveRadius) * int64(leaveRadius)

	diffs := make([]sceneAOIDiff, 0, len(nodes))
	for _, recipient := range nodes {
		prev := m.visible[recipient.sessID]

		type nearbyPeer struct {
			pid    uint32
			distSq int64
		}
		desiredPIDs := make([]uint32, 0, topN)
		if recipient.hasPos {
			cell := sceneSyncGridCell{
				X: sceneSyncFloorDiv(int64(recipient.pos.X), cellSize),
				Z: sceneSyncFloorDiv(int64(recipient.pos.Z), cellSize),
			}
			nearby := make([]nearbyPeer, 0, topN)
			for dx := int64(-1); dx <= 1; dx++ {
				for dz := int64(-1); dz <= 1; dz++ {
					for _, other := range grid[sceneSyncGridCell{X: cell.X + dx, Z: cell.Z + dz}] {
						if other.pid == 0 || other.pid == recipient.pid {
							continue
						}
						deltaX := int64(other.pos.X) - int64(recipient.pos.X)
						deltaZ := int64(other.pos.Z) - int64(recipient.pos.Z)
						distSq := deltaX*deltaX + deltaZ*deltaZ
						if distSq <= enterSq {
							nearby = append(nearby, nearbyPeer{pid: other.pid, distSq: distSq})
						} else if distSq <= leaveSq {
							if _, wasVisible := prev[other.pid]; wasVisible {
								nearby = append(nearby, nearbyPeer{pid: other.pid, distSq: distSq})
							}
						}
					}
				}
			}
			sort.Slice(nearby, func(i, j int) bool {
				if nearby[i].distSq != nearby[j].distSq {
					return nearby[i].distSq < nearby[j].distSq
				}
				return nearby[i].pid < nearby[j].pid
			})
			if len(nearby) > topN {
				nearby = nearby[:topN]
			}
			for _, peer := range nearby {
				desiredPIDs = append(desiredPIDs, peer.pid)
			}
			for _, peer := range coordinateLess {
				if len(desiredPIDs) >= topN {
					break
				}
				if peer.pid == recipient.pid {
					continue
				}
				desiredPIDs = append(desiredPIDs, peer.pid)
			}
		} else {
			for _, other := range nodes {
				if other.pid == recipient.pid {
					continue
				}
				desiredPIDs = append(desiredPIDs, other.pid)
			}
			sort.Slice(desiredPIDs, func(i, j int) bool { return desiredPIDs[i] < desiredPIDs[j] })
			if len(desiredPIDs) > topN {
				desiredPIDs = desiredPIDs[:topN]
			}
		}

		desiredSet := make(map[uint32]struct{}, len(desiredPIDs))
		var entered []*netx.Session
		for _, pid := range desiredPIDs {
			desiredSet[pid] = struct{}{}
			if _, wasVisible := prev[pid]; !wasVisible {
				if targetSess := byPID[pid]; targetSess != nil {
					entered = append(entered, targetSess)
				}
			}
		}

		var exited []uint32
		for oldPID := range prev {
			if _, stillVisible := desiredSet[oldPID]; !stillVisible {
				exited = append(exited, oldPID)
			}
		}
		if len(exited) > 1 {
			sort.Slice(exited, func(i, j int) bool { return exited[i] < exited[j] })
		}

		m.visible[recipient.sessID] = desiredSet
		diffs = append(diffs, sceneAOIDiff{
			Peer:    recipient.sess,
			Entered: entered,
			Exited:  exited,
			Visible: desiredPIDs,
		})
	}
	return diffs
}

// ActiveChannels 返回当前至少有一名在线玩家的场景频道数量
//
// ActiveChannels returns the number of scene channels with at least one online session
func (m *SceneManager) ActiveChannels() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.channels)
}

// Peers 返回指定场景频道内的全部在线会话，excludeID 非 0 时跳过对应会话
//
// Peers returns all sessions in the given scene channel, optionally excluding excludeID when non-zero
func (m *SceneManager) Peers(sceneID, channelID uint32, excludeID uint64) []*netx.Session {
	key := SceneKey{SceneID: sceneID, ChannelID: channelID}
	m.mu.RLock()
	defer m.mu.RUnlock()

	bucket, ok := m.channels[key]
	if !ok {
		return nil
	}
	peers := make([]*netx.Session, 0, len(bucket))
	for id, other := range bucket {
		if excludeID != 0 && id == excludeID {
			continue
		}
		peers = append(peers, other)
	}
	return peers
}

// ResolveDefaultSpawn 按场景编号返回 ScenesConfigAsset.json Born[0]×100 定点出生点
// 内置 11 个场景的精确坐标与朝向，未知场景回退到主城 9999 的出生点，供场景 1016 与 gamedata.SceneSpawnPoint 共用
//
// ResolveDefaultSpawn returns the ScenesConfigAsset.json Born[0]×100 fixed-point spawn for a scene ID
// It carries 11 built-in scenes and falls back to hub 9999 for unknown IDs, shared by 1016 and the gamedata.SceneSpawnPoint path
func ResolveDefaultSpawn(sceneID uint32) (ScenePos, SceneRot) {
	switch sceneID {
	case 100:
		return ScenePos{X: -22, Y: 916, Z: 983}, SceneRot{Y: 18630}
	case 1:
		return ScenePos{X: 638, Y: 98, Z: 4822}, SceneRot{Y: 27000}
	case 2:
		return ScenePos{X: -1276, Y: 16709, Z: 6381}, SceneRot{Y: 14843}
	case 3:
		return ScenePos{X: -676, Y: 5815, Z: -64}, SceneRot{Y: 9191}
	case 4:
		return ScenePos{X: 5847, Y: 42729, Z: 628}, SceneRot{Y: 32763}
	case 5:
		return ScenePos{X: -3110, Y: 20845, Z: 700}, SceneRot{Y: 11489}
	case 1000:
		return ScenePos{X: 605, Y: 1387, Z: 2765}, SceneRot{Y: 18000}
	case 1001:
		return ScenePos{X: -3930, Y: 1435, Z: -2519}, SceneRot{Y: 1675}
	case 1002:
		return ScenePos{X: 710, Y: 2620, Z: 502}, SceneRot{Y: 4036}
	case 1003:
		return ScenePos{X: 2942, Y: 141, Z: -4363}, SceneRot{Y: 27000}
	default:
		return ScenePos{X: 2415, Y: -1, Z: 960}, SceneRot{Y: 4436}
	}
}

// BroadcastSceneAction 向同频道会话广播 1208 ServerSceneSyncDataNotice
// 遍历时跳过 player_id 与 actorPID 相等的会话，客户端在 1208.player_id 等于本人时会跳过整个 switch
//
// BroadcastSceneAction broadcasts a 1208 ServerSceneSyncDataNotice to the given peers
// It skips any peer whose player ID equals actorPID because the client skips the whole switch when 1208.player_id matches the local player
func (m *SceneManager) BroadcastSceneAction(peers []*netx.Session, actorPID uint32, serverData []map[string]any) {
	if actorPID == 0 || len(peers) == 0 || len(serverData) == 0 {
		return
	}
	notice := map[string]any{
		"status": "StatusCode_OK",
		"data": []map[string]any{
			{
				"player_id":  actorPID,
				"serverData": serverData,
			},
		},
	}
	for _, peer := range peers {
		if peer == nil {
			continue
		}
		peerPID, _ := peer.PlayerInfo()
		if peerPID == actorPID {
			continue
		}
		_ = peer.SendJSON(1208, 0, notice)
	}
}

// BuildScenePlayer 构造供 1016 SceneDataNotice 与 1208 ServerSceneSyncDataNotice 使用的完整玩家场景快照
// 默认坐标取主城 9999 出生点，使客户端在罗塔广场渲染玩家角色模型
//
// BuildScenePlayer builds a complete ScenePlayer payload for 1016 SceneDataNotice and 1208 ServerSceneSyncDataNotice
// The default position uses hub 9999 spawn so the client renders the player model in Rota Plaza
func BuildScenePlayer(playerID uint32, playerName string) map[string]any {
	pos, rot := ResolveDefaultSpawn(DefaultHubSceneID)
	return BuildScenePlayerAt(playerID, playerName, DefaultStarterCharID, DefaultStarterWeaponID, 1, pos, true, rot, true)
}

// BuildScenePlayerAt 使用指定角色、武器配置 ID、武器星级、实时坐标与朝向构造 ScenePlayer 快照
// 武器参数由调用方按玩家实际装备解析，char1.weaponId 写入的是武器配置 ID 而不是装备实例号
//
// BuildScenePlayerAt builds a ScenePlayer payload using the given character, weapon config ID, weapon star, and live position/rotation
// The caller resolves the weapon from the player's actual equipment, and char1.weaponId carries the weapon config ID rather than the equipment instance ID
func BuildScenePlayerAt(playerID uint32, playerName string, charID, weaponID, weaponStar uint32, pos ScenePos, hasPos bool, rot SceneRot, hasRot bool) map[string]any {
	if charID == 0 {
		charID = DefaultStarterCharID
	}
	if weaponID == 0 {
		weaponID = DefaultStarterWeaponID
	}
	if weaponStar == 0 {
		weaponStar = 1
	}
	if !hasPos || !hasRot {
		defaultPos, defaultRot := ResolveDefaultSpawn(DefaultHubSceneID)
		if !hasPos {
			pos = defaultPos
		}
		if !hasRot {
			rot = defaultRot
		}
	}
	return map[string]any{
		"player_id":     playerID,
		"player_name":   playerName,
		"avatar_frame":  7247,
		"phone_case":    7000,
		"globalBuffIds": []uint32{1000},
		"team": map[string]any{
			"char1": map[string]any{
				"char_id":     charID,
				"charLv":      1,
				"charStar":    1,
				"charBreakLv": 1,
				"weaponId":    weaponID,
				"weaponStar":  weaponStar,
				"characterAppearance": map[string]any{
					"badge":      5000,
					"umbrellaId": 4050,
				},
				"outfitPreset": map[string]any{
					"clothes": DefaultStarterClothesID,
					"hair":    DefaultStarterHairID,
					"clothDyeScheme": map[string]any{
						"isUnLock": true,
					},
					"hairDyeScheme": map[string]any{
						"isUnLock": true,
					},
					"hideInfo": map[string]any{},
				},
				"Pos": map[string]any{
					"x": pos.X,
					"y": pos.Y,
					"z": pos.Z,
				},
				"Rot": map[string]any{
					"x": rot.X,
					"y": rot.Y,
					"z": rot.Z,
				},
			},
		},
	}
}

// BuildStarterCharacter 构造供 1006 PlayerMainDataRsp 使用的初始角色完整数据（含默认时装预设、装备预设与技能）
//
// BuildStarterCharacter builds the starter Character payload for 1006 PlayerMainDataRsp including outfit presets, equipment presets, and skills
func BuildStarterCharacter() map[string]any {
	return map[string]any{
		"characterId": DefaultStarterCharID,
		"level":       1,
		"maxLevel":    20,
		"exp":         0,
		"star":        1,
		"characterAppearance": map[string]any{
			"badge":      5000,
			"umbrellaId": 4050,
		},
		"characterSkillList": []map[string]any{
			{"skillId": 1010700, "skillLevel": 1},
			{"skillId": 1010715, "skillLevel": 1},
			{"skillId": 1010725, "skillLevel": 1},
		},
		"equipmentPresets": []map[string]any{
			{"presetIndex": 0},
			{"presetIndex": 1},
			{"presetIndex": 2},
		},
		"outfitPresets": []map[string]any{
			{
				"presetIndex":    0,
				"clothes":        DefaultStarterClothesID,
				"hair":           DefaultStarterHairID,
				"outfitHideInfo": map[string]any{},
			},
			{
				"presetIndex":    1,
				"clothes":        DefaultStarterClothesID,
				"hair":           DefaultStarterHairID,
				"outfitHideInfo": map[string]any{},
			},
			{
				"presetIndex":    2,
				"clothes":        DefaultStarterClothesID,
				"hair":           DefaultStarterHairID,
				"outfitHideInfo": map[string]any{},
			},
		},
	}
}
