// 本文件实现 OpenField v0.1.0 游戏业务引擎，处理客户端登录握手、大厅初始化推送、心跳保活与基础场景同屏同步
// 对于 v0.1.0 尚未展开的扩展玩法请求，若协议注册表中存在对应响应消息则自动返回 StatusCode_OK，确保客户端界面顺畅打开不卡死
//
// This file implements the OpenField v0.1.0 game engine handling login handshake, hub initialization pushes, heartbeats, and basic multiplayer scene sync
// For unimplemented gameplay requests in v0.1.0, it replies with StatusCode_OK whenever the response descriptor exists so client UI flows do not stall
package game

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/config"
	"openfield/internal/dispatch"
	"openfield/internal/gamedata"
	"openfield/internal/i18n"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

const (
	// defaultSceneSyncTPS 是未配置时场景同步循环的目标节拍
	//
	// defaultSceneSyncTPS is the target scene-sync tick rate when unset
	defaultSceneSyncTPS = 5

	// defaultSceneSyncCullRadiusMeters 是未配置时按收件人裁剪的水平半径（米）
	// 实测客户端玩家头顶名字约在 70 米处消失，默认取 80 米留出约 10 米缓冲余量
	// 超出视野的玩家会通过 1208 LEAVE 从客户端移除，重新进入视野时通过 1208 ENTER 补发完整外观与状态
	//
	// defaultSceneSyncCullRadiusMeters is the default horizontal AOI visibility radius around each recipient in meters
	// Client player nameplates fade out around 70 m in live testing, so 80 m provides ~10 m of visibility headroom
	// Peers beyond the visibility range are removed on the client via 1208 LEAVE and respawned via 1208 ENTER upon re-entry
	defaultSceneSyncCullRadiusMeters = 80

	// sceneSyncCullLeaveMarginMeters 是视野离开的防抖迟滞余量（米）
	// 进入视野按 scene_sync_cull_radius_m（默认 80 米），离开视野按半径 + 10 米（默认 90 米），避免玩家在边界来回走动时反复触发 ENTER/LEAVE 闪烁
	//
	// sceneSyncCullLeaveMarginMeters is the hysteresis margin in meters added to the enter radius for AOI leave checks
	// Peers enter at scene_sync_cull_radius_m (default 80 m) and leave beyond radius + 10 m (default 90 m) so boundary movement does not flicker ENTER/LEAVE
	sceneSyncCullLeaveMarginMeters = 10

	// defaultSceneSyncCullMaxPeers 是未配置时单条 1206 保留的最近同伴数上限
	//
	// defaultSceneSyncCullMaxPeers is the default nearest-peer cap in one 1206 when unset
	defaultSceneSyncCullMaxPeers = 30
)

// ServerStats 描述服务端实时同步节拍、包吞吐与运行时资源快照，供控制台 tps/status 命令查询
//
// ServerStats captures live scene-sync tick rate, packet throughput, and runtime metrics for the console tps/status command
type ServerStats struct {
	TargetTPS      int
	ActualTPS      float64
	AvgTickMs      float64
	MaxTickMs      float64
	SyncInPerSec   float64
	SyncOutPerSec  float64
	PacketsPerSec  float64
	OnlinePlayers  int
	ActiveChannels int
	Goroutines     int
	HeapAllocMB    float64
	Uptime         time.Duration
}

type engineMetrics struct {
	startedAt   time.Time
	targetTPS   int
	recvPackets atomic.Uint64
	recv1203    atomic.Uint64
	sent1206    atomic.Uint64
	mu          sync.RWMutex
	actualTPS   float64
	avgTickMs   float64
	maxTickMs   float64
	syncInRate  float64
	syncOutRate float64
	packetRate  float64
}

// Engine 实现 netx.Handler，负责分派全部客户端游戏与日志 TCP 报文
//
// Engine implements netx.Handler and dispatches all incoming game and client-log TCP packets
type Engine struct {
	cfg            *config.Config
	reg            *protocol.Registry
	tokens         *dispatch.TokenStore
	store          store.Store
	permissions    PermissionChecker
	chatConsole    ChatConsoleExecutor
	lang           i18n.Language
	tables         *gamedata.Tables
	scenes         *SceneManager
	playerLocks    *PlayerLockTable
	seqDedup       *SeqDeduper
	worldInteract  *WorldInteractManager
	gomoku         *GomokuManager
	photos         *PhotoShareManager
	mp             *MPManager
	metrics        engineMetrics
	sessionsMu     sync.RWMutex
	onlineByPID    map[uint32]*netx.Session
	rejectMu       sync.RWMutex
	rejectedSess   map[uint64]uint32
	invMu          sync.Mutex
	fashionPhialMu sync.Mutex
	fashionPhials  map[uint32][]FashionPhialBuff
	chatMu         sync.RWMutex
	chatChannelByS map[uint64]uint32
	sceneChatHist  map[SceneKey][]map[string]any
	roomChatHist   map[uint32][]map[string]any
	privChatHist   map[string][]map[string]any
	logTokenMu     sync.RWMutex
	logTokensByPID map[uint32]string
	stopOnce       sync.Once
	stopCh         chan struct{}
	doneCh         chan struct{}
	fishingLifeMu  sync.Mutex
	fishingClosing bool
	fishingWG      sync.WaitGroup
	// fishingDelayOverride 与 voicePlaybackMs 是单测用的每引擎覆盖值，0 表示使用生产默认
	//
	// fishingDelayOverride and voicePlaybackMs are per-engine test overrides, where zero keeps the production default
	fishingDelayOverride atomic.Int64
	voicePlaybackMs      atomic.Int64
	// commerceMemOnce 与 commerceMem 惰性持有本引擎的进程内 commerce 兜底状态，避免跨引擎与跨用例串扰
	//
	// commerceMemOnce and commerceMem lazily hold this engine's process-local commerce fallback state so engines and test cases stay isolated
	commerceMemOnce sync.Once
	commerceMem     *commerceMemoryState
	sceneCullOn          bool
	sceneCullR           int32
	sceneCullMax         int
	shopNow              func() time.Time
}

// NewEngine 创建绑定配置、协议注册表、令牌存储与统一持久化接口的游戏引擎实例
//
// NewEngine creates a game engine instance wired to cfg, reg, tokens, and the unified store.Store interface
func NewEngine(cfg *config.Config, reg *protocol.Registry, tokens *dispatch.TokenStore, st store.Store) *Engine {
	targetTPS := defaultSceneSyncTPS
	cullEnabled := true
	cullRadius := int32(defaultSceneSyncCullRadiusMeters * 100)
	cullMaxPeers := defaultSceneSyncCullMaxPeers
	if cfg != nil && cfg.Gateway.SceneSyncTPS > 0 {
		targetTPS = cfg.Gateway.SceneSyncTPS
	}
	if targetTPS > 60 {
		targetTPS = 60
	}
	if cfg != nil {
		cullEnabled = cfg.Gateway.SceneSyncCullEnabled
		if cfg.Gateway.SceneSyncCullRadiusM > 0 {
			cullRadius = int32(cfg.Gateway.SceneSyncCullRadiusM * 100)
		}
		if cfg.Gateway.SceneSyncCullMaxPeers > 0 {
			cullMaxPeers = cfg.Gateway.SceneSyncCullMaxPeers
		}
	}
	photoDir := ""
	if cfg != nil {
		photoDir = cfg.Dispatch.PhotoDir
	}
	lang := i18n.LangEnUS
	if cfg != nil {
		lang = i18n.ResolveLanguage(cfg.Console.Language)
	}
	e := &Engine{
		cfg:            cfg,
		reg:            reg,
		tokens:         tokens,
		store:          st,
		lang:           lang,
		tables:         gamedata.Empty(),
		scenes:         NewSceneManager(),
		playerLocks:    NewPlayerLockTable(),
		seqDedup:       &SeqDeduper{},
		worldInteract:  NewWorldInteractManager(),
		gomoku:         NewGomokuManager(),
		photos:         NewPhotoShareManager(st, photoDir),
		mp:             NewMPManager(),
		metrics:        engineMetrics{startedAt: time.Now(), targetTPS: targetTPS},
		onlineByPID:    make(map[uint32]*netx.Session),
		rejectedSess:   make(map[uint64]uint32),
		chatChannelByS: make(map[uint64]uint32),
		sceneChatHist:  make(map[SceneKey][]map[string]any),
		roomChatHist:   make(map[uint32][]map[string]any),
		privChatHist:   make(map[string][]map[string]any),
		logTokensByPID: make(map[uint32]string),
		fashionPhials:  make(map[uint32][]FashionPhialBuff),
		stopCh:         make(chan struct{}),
		doneCh:         make(chan struct{}),
		sceneCullOn:    cullEnabled,
		sceneCullR:     cullRadius,
		sceneCullMax:   cullMaxPeers,
		shopNow:        time.Now,
	}
	if cullEnabled {
		log.Printf("%s", sceneSyncMessage(lang, "scene_sync_cull_enabled", targetTPS, int(cullRadius/100), cullMaxPeers))
	} else {
		log.Printf("%s", sceneSyncMessage(lang, "scene_sync_cull_disabled", targetTPS))
	}
	go e.runSceneSyncLoop(targetTPS)
	return e
}

// Close 停止后台场景同步节拍与待下发的钓鱼结果，并等待相关协程退出
// 重复调用只生效一次，调用返回后不再写库、广播 1206 或推送周期对时
//
// Close stops the background scene sync ticker and pending fishing results, then waits for their goroutines to exit
// Repeated calls take effect once, and no further store writes, 1206 batching, or periodic time sync happen after it returns
func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.stopOnce.Do(func() { close(e.stopCh) })
	e.cancelFishingWork()
	e.fishingWG.Wait()
	<-e.doneCh
}

// ServerStats 返回当前服务端的实时 TPS、包速率与资源指标快照
//
// ServerStats returns a snapshot of current server tick rate, packet rates, and runtime resource usage
func (e *Engine) ServerStats() ServerStats {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	e.sessionsMu.RLock()
	online := len(e.onlineByPID)
	e.sessionsMu.RUnlock()
	e.metrics.mu.RLock()
	st := ServerStats{
		TargetTPS:      e.metrics.targetTPS,
		ActualTPS:      e.metrics.actualTPS,
		AvgTickMs:      e.metrics.avgTickMs,
		MaxTickMs:      e.metrics.maxTickMs,
		SyncInPerSec:   e.metrics.syncInRate,
		SyncOutPerSec:  e.metrics.syncOutRate,
		PacketsPerSec:  e.metrics.packetRate,
		OnlinePlayers:  online,
		ActiveChannels: e.scenes.ActiveChannels(),
		Goroutines:     runtime.NumGoroutine(),
		HeapAllocMB:    float64(mem.HeapAlloc) / (1024 * 1024),
		Uptime:         time.Since(e.metrics.startedAt),
	}
	e.metrics.mu.RUnlock()
	return st
}

// runSceneSyncLoop 按目标 TPS 节拍（默认 5 TPS / 200ms）将同频道内各玩家的 1203 同步帧合并为单条 1206 批量广播，并统计实时 TPS 与单 tick 耗时
//
// runSceneSyncLoop flushes queued per-channel 1203 recorder frames at the configured target TPS (default 5 TPS / 200ms) into a single batched 1206 notice per peer while tracking tick metrics
func (e *Engine) runSceneSyncLoop(targetTPS int) {
	if targetTPS <= 0 {
		targetTPS = defaultSceneSyncTPS
	}
	interval := time.Second / time.Duration(targetTPS)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	defer close(e.doneCh)

	windowStart := time.Now()
	lastTimeSync := time.Now()
	lastSceneSync := time.Now()
	var ticksInWindow uint64
	var totalWork time.Duration
	var maxWork time.Duration
	prevRecvPkts := e.metrics.recvPackets.Load()
	prev1203 := e.metrics.recv1203.Load()
	prev1206 := e.metrics.sent1206.Load()

	for {
		select {
		case <-e.stopCh:
			return
		case <-ticker.C:
		}
		tickStart := time.Now()
		e.flushSceneSyncBatches()
		work := time.Since(tickStart)
		ticksInWindow++
		totalWork += work
		if work > maxWork {
			maxWork = work
		}
		if elapsed := time.Since(windowStart); elapsed >= time.Second {
			secs := elapsed.Seconds()
			curPkts := e.metrics.recvPackets.Load()
			cur1203 := e.metrics.recv1203.Load()
			cur1206 := e.metrics.sent1206.Load()
			avgMs := 0.0
			if ticksInWindow > 0 {
				avgMs = float64(totalWork.Microseconds()) / 1000.0 / float64(ticksInWindow)
			}
			e.metrics.mu.Lock()
			e.metrics.actualTPS = float64(ticksInWindow) / secs
			e.metrics.avgTickMs = avgMs
			e.metrics.maxTickMs = float64(maxWork.Microseconds()) / 1000.0
			e.metrics.packetRate = float64(curPkts-prevRecvPkts) / secs
			e.metrics.syncInRate = float64(cur1203-prev1203) / secs
			e.metrics.syncOutRate = float64(cur1206-prev1206) / secs
			e.metrics.mu.Unlock()

			windowStart = time.Now()
			// 客户端各自推进本地时钟会逐渐偏离，按固定间隔重推 1352 让所有客户端重新对齐到服务器
			//
			// Clients advance their own local clocks and drift apart, so 1352 is re-pushed on a fixed interval to realign every client to the server
			if time.Since(lastTimeSync) >= timeSyncInterval {
				lastTimeSync = time.Now()
				e.broadcastTimeSync()
			}
			// 客户端进场后按 75 倍速本地推进时段，这里周期性用 1208 把它拉回服务端时间
			//
			// The client advances its time of day at 75x speed after entering, so 1208 pulls it back to server time on this interval
			if time.Since(lastSceneSync) >= sceneTimeSyncInterval {
				lastSceneSync = time.Now()
				e.broadcastSceneTimeSync()
			}
			// 药水到期只在秒级窗口扫描一次，避免把存档读取放到每个高频同步 tick
			//
			// Phial expiry scans once per second so storage reads stay out of every high-frequency sync tick
			e.expireFashionPhials(time.Now())
			ticksInWindow = 0
			totalWork = 0
			maxWork = 0
			prevRecvPkts = curPkts
			prev1203 = cur1203
			prev1206 = cur1206
		}
	}
}

// flushSceneSyncBatches 执行单个同步 tick：换出全部待广播帧，按收件人裁剪后再逐条编码 1206
// 关闭裁剪时 sceneSyncCullPlans 直接返回 nil，既不收集候选也不构建网格
//
// flushSceneSyncBatches runs one sync tick: it swaps out all pending frames, culls per recipient, and then encodes one 1206 per recipient
// When culling is off, sceneSyncCullPlans returns nil without collecting candidates or building a grid
func (e *Engine) flushSceneSyncBatches() {
	batches := e.scenes.DrainPendingSync()
	for key, byPID := range batches {
		if e.sceneCullOn {
			leaveRadius := e.sceneCullR + int32(sceneSyncCullLeaveMarginMeters*100)
			diffs := e.scenes.ReconcileAOI(key.SceneID, key.ChannelID, e.sceneCullR, leaveRadius, e.sceneCullMax)
			for _, diff := range diffs {
				if diff.Peer == nil {
					continue
				}
				peerPID, _ := diff.Peer.PlayerInfo()
				singlePeer := []*netx.Session{diff.Peer}
				for _, exitedPID := range diff.Exited {
					e.scenes.BroadcastSceneAction(singlePeer, exitedPID, []map[string]any{
						{"action_type": "SceneActionType_LEAVE"},
					})
				}
				var enteredSnaps []PeerSnapshot
				for _, enteredSess := range diff.Entered {
					enteredPID, _ := enteredSess.PlayerInfo()
					if enteredPID == 0 || enteredPID == peerPID {
						continue
					}
					e.scenes.BroadcastSceneAction(singlePeer, enteredPID, []map[string]any{
						{
							"action_type": "SceneActionType_ENTER",
							"player":      e.buildLiveScenePlayer(enteredSess),
						},
					})
					if kept, ok := e.scenes.GetKeptActionStatus(key.SceneID, key.ChannelID, enteredPID); ok && len(kept.Status) > 0 {
						_ = diff.Peer.SendJSON(1922, 0, map[string]any{
							"status":       "StatusCode_OK",
							"actionStatus": kept.Status,
							"pushType":     kept.PushType,
							"playerId":     enteredPID,
						})
					}
					if len(byPID[enteredPID]) == 0 {
						if st, ok := e.scenes.GetLiveState(enteredSess.ID()); ok && st.LastRecord != nil {
							enteredSnaps = append(enteredSnaps, PeerSnapshot{
								PlayerID: enteredPID,
								Record:   st.LastRecord,
							})
						}
					}
				}
				if len(enteredSnaps) > 0 {
					if raw, err := e.buildSceneSyncNoticeBytes(enteredSnaps); err == nil && len(raw) > 0 {
						if err := diff.Peer.SendRaw(1206, 0, raw); err == nil {
							e.metrics.sent1206.Add(1)
						}
					}
				}
				if raw, ok := e.buildSceneSyncNoticeBatchOrdered(byPID, peerPID, diff.Visible); ok && len(raw) > 0 {
					if err := diff.Peer.SendRaw(1206, 0, raw); err == nil {
						e.metrics.sent1206.Add(1)
					}
				}
			}
			continue
		}

		peers := e.scenes.Peers(key.SceneID, key.ChannelID, 0)
		if len(peers) == 0 {
			continue
		}
		for _, peer := range peers {
			peerPID, _ := peer.PlayerInfo()
			raw, ok := e.buildSceneSyncNoticeBatch(byPID, peerPID)
			if !ok || len(raw) == 0 {
				continue
			}
			if err := peer.SendRaw(1206, 0, raw); err == nil {
				e.metrics.sent1206.Add(1)
			}
		}
	}
}

// sceneSyncCullPlans 在一次 tick 内为整个频道构建一次网格，并返回每位收件人的裁剪顺序
// 关闭裁剪时直接返回 nil，调用方回退到遍历完整 byPID 的旧路径
//
// sceneSyncCullPlans builds the channel grid once per tick and returns every recipient's culled order
// With culling disabled it returns nil immediately, so callers fall back to the legacy full byPID walk
func (e *Engine) sceneSyncCullPlans(key SceneKey, byPID map[uint32][]*dynamicpb.Message, peers []*netx.Session) map[uint32]sceneSyncCullPlan {
	if !e.sceneCullOn || len(byPID) == 0 || len(peers) == 0 {
		return nil
	}
	candidates := make(map[uint32]struct{}, len(byPID))
	for pid, recs := range byPID {
		if pid != 0 && len(recs) > 0 {
			candidates[pid] = struct{}{}
		}
	}
	recipients := make([]uint32, 0, len(peers))
	for _, peer := range peers {
		if peer == nil {
			continue
		}
		pid, _ := peer.PlayerInfo()
		if pid != 0 {
			recipients = append(recipients, pid)
		}
	}
	return e.scenes.planSceneSyncCull(key.SceneID, key.ChannelID, candidates, recipients, e.sceneCullR, e.sceneCullMax)
}

// SetTables 注入静态游戏配置表索引，供背包分类、角色模板、商店与抽卡系统使用
//
// SetTables attaches loaded static game data tables used by inventory tagging, characters, shops, and gacha
func (e *Engine) SetTables(tables *gamedata.Tables) {
	if tables != nil {
		e.tables = tables
	}
}

// OnConnect 记录新客户端 TCP 会话建立事件
//
// OnConnect logs when a new client TCP session connects
func (e *Engine) OnConnect(sess *netx.Session) {
	log.Printf("[game] session %d connected from %s", sess.ID(), sess.RemoteAddr())
}

// markSessionRejected 在顶号开始时原子登记被拒会话及其玩家编号
// 同一会话重复登记时按首次归属保留，避免顶号与主动下线互相覆盖归属
//
// markSessionRejected atomically registers a rejected session and its player ID at takeover start
// Repeated registration for one session keeps the first owner so takeover and explicit offline do not overwrite each other
func (e *Engine) markSessionRejected(sess *netx.Session, pid uint32) {
	if sess == nil {
		return
	}
	e.rejectMu.Lock()
	if e.rejectedSess == nil {
		e.rejectedSess = make(map[uint64]uint32)
	}
	if _, exists := e.rejectedSess[sess.ID()]; !exists {
		e.rejectedSess[sess.ID()] = pid
	}
	e.rejectMu.Unlock()
}

// isSessionRejected 判断会话是否已被顶号或主动下线标记为拒收业务
//
// isSessionRejected reports whether a session has been marked to reject business traffic by takeover or explicit offline
func (e *Engine) isSessionRejected(sess *netx.Session) bool {
	if sess == nil {
		return true
	}
	e.rejectMu.RLock()
	_, rejected := e.rejectedSess[sess.ID()]
	e.rejectMu.RUnlock()
	return rejected
}

// clearSessionRejected 在会话真正断开时移除拒收登记，供同编号会话在测试或重连场景复用
//
// clearSessionRejected removes the rejection entry when a session disconnects so the ID can be reused in tests or reconnect flows
func (e *Engine) clearSessionRejected(sessID uint64) {
	e.rejectMu.Lock()
	delete(e.rejectedSess, sessID)
	e.rejectMu.Unlock()
}

// clearDedupForSession 在会话归属校验通过后清空该玩家的去重窗口
// 仅当 pid 对应的在线会话就是当前会话或已经没有在线会话时才清空，避免顶号冲刷窗口内的旧包误清新会话窗口
//
// clearDedupForSession resets the dedup window for a player only after session ownership checks pass
// It clears only when the online session matches the caller or no online session remains, so old packets in a takeover flush window cannot reset the new session's window
func (e *Engine) clearDedupForSession(sess *netx.Session, pid uint32) {
	if e.seqDedup == nil || pid == 0 {
		return
	}
	current, ok := e.getOnlineSession(pid)
	if ok && current != nil && current != sess {
		return
	}
	e.seqDedup.Clear(pid)
}

// OnDisconnect 在连接断开时将玩家移出所在频道并向同屏其他玩家广播离开事件
// 顶号或被拒会话在 OnPacket 与 1009 中已清过位置与频道，此处只移除去重登记与聊天索引，不再重复 Leave 广播
//
// OnDisconnect removes the session from its scene channel and broadcasts a leave notice to remaining peers
// A taken-over or rejected session already cleared its location and channel in OnPacket or 1009, so this path only drops dedup and chat state without a second Leave broadcast
func (e *Engine) OnDisconnect(sess *netx.Session) {
	pid, name := sess.PlayerInfo()
	rejected := e.isSessionRejected(sess)
	var sceneID, channelID uint32
	if !rejected {
		sceneID, channelID = sess.Location()
		e.cancelMultiActionPartners(sess, pid, sceneID, channelID)
	}
	current, stillCurrent := e.getOnlineSession(pid)
	isCurrent := stillCurrent && current == sess
	e.unregisterOnlineSession(pid, sess)
	e.clearSessionRejected(sess.ID())
	e.chatMu.Lock()
	delete(e.chatChannelByS, sess.ID())
	e.chatMu.Unlock()
	if isCurrent && !rejected {
		e.worldInteract.ReleasePlayer(e, sceneID, channelID, pid)
	}
	if !rejected && pid != 0 {
		peers := e.scenes.Leave(sess)
		e.scenes.BroadcastSceneAction(peers, pid, []map[string]any{
			{"action_type": "SceneActionType_LEAVE"},
		})
		e.mp.HandlePlayerDisconnect(e, pid)
	}
	log.Printf("[game] session %d disconnected (player_id=%d name=%q)", sess.ID(), pid, name)
}

// OnPacket 根据报文 MsgID 路由到对应业务处理器
//
// OnPacket dispatches incoming packets by MsgID to the matching v0.1.0 handler
func (e *Engine) OnPacket(sess *netx.Session, pkt netx.Packet) {
	e.metrics.recvPackets.Add(1)
	msgID := pkt.Head.MsgID
	packetID := pkt.Head.PacketID
	pid, _ := sess.PlayerInfo()

	// 顶号冲刷窗口内的旧会话、已主动下线的会话一律拒收业务包
	// 在去重与路由之前拦截，避免旧会话的 readLoop 在连接关闭前重放 1009、队伍与领奖请求产生副作用
	//
	// Packets from a taken-over or explicitly offline session are rejected inside the takeover flush window
	// The check runs before dedup and routing so the old session's readLoop cannot replay 1009, team, or reward requests before the connection closes
	if e.isSessionRejected(sess) {
		log.Printf("[game] <- sess=%d pid=%d msg=%d dropped rejected session packet", sess.ID(), pid, msgID)
		return
	}

	// 未认证的 TCP 连接只允许发送 1001 令牌校验与 2201 日志服鉴权
	// 其余业务请求在 pid 为零时返回 ACCOUNT_UNAUTH，避免自动铸造共享账号造成越权与存档覆盖
	//
	// An unauthenticated TCP connection may only send 1001 token verification and 2201 log auth
	// Every other business request with a zero pid returns ACCOUNT_UNAUTH, so no shared account is minted implicitly
	if pid == 0 && msgID != 1001 && msgID != 2201 {
		log.Printf("[game] !! sess=%d rejected unauthenticated msg=%d", sess.ID(), msgID)
		if rspID, body, ok := e.encodeStatusRspOnly(msgID, "StatusCode_ACCOUNT_UNAUTH"); ok {
			_ = sess.SendRaw(rspID, packetID, body)
		}
		return
	}

	// 默认仅记录 keyLogMsgIDs 中的关键业务请求，白名单判定在解码之前，未入选报文不进入日志分支
	// 开启 debug 模式后记录包括心跳、移动同步与客户端日志在内的全部完整报文
	//
	// By default log only the key business requests in keyLogMsgIDs, checking the allow-list before decoding so unlisted packets skip the logging branch
	// When debug mode is enabled, log every inbound packet including pings, movement sync, and client logs in full
	debug := netx.DebugEnabled()
	_, keyLog := keyLogMsgIDs[msgID]
	if debug || keyLog {
		msgName := fmt.Sprintf("Msg_%d", msgID)
		if md, ok := e.reg.ByMsgID[msgID]; ok {
			msgName = string(md.Name())
		}
		bodyPreview := "{}"
		if len(pkt.Payload) > 0 {
			if _, msg, _, err := e.reg.DecodeBody(msgID, 0, pkt.Payload); err == nil && msg != nil {
				if jb, err := protocol.MarshalJSON(msg); err == nil {
					if debug {
						bodyPreview = string(jb)
					} else {
						bodyPreview = truncateLogText(string(jb), 240)
					}
				}
			}
		}
		prefix := "[game]"
		if debug {
			prefix = "[debug]"
		}
		log.Printf("%s <- sess=%d pid=%d msg=%d (%s) pkt=%d bytes=%d body=%s", prefix, sess.ID(), pid, msgID, msgName, packetID, len(pkt.Payload), bodyPreview)
	}

	// 重连重放包按 (pid, seq_id) 幂等去重，已处理过的 seq 直接丢弃避免重复执行业务副作用
	// 登录握手与心跳报文（1001/1003/1005/1007）不参与去重，防止客户端重新登录重置序号时被旧窗口误拦
	//
	// Reconnect resend packets are deduplicated by (pid, seq_id) so an already processed seq is dropped before any side effects
	// Login handshake and ping packets (1001/1003/1005/1007) bypass deduplication so a fresh login resetting client seq is not blocked by a prior window
	if msgID != 1001 && msgID != 1003 && msgID != 1005 && msgID != 1007 {
		if pid != 0 && pkt.Head.SeqID > 0 && e.seqDedup != nil {
			if e.seqDedup.CheckAndMark(pid, pkt.Head.SeqID) {
				log.Printf("[game] <- sess=%d pid=%d msg=%d pkt=%d dropped duplicate seq=%d", sess.ID(), pid, msgID, packetID, pkt.Head.SeqID)
				return
			}
		}
	}

	switch msgID {
	case 1001:
		e.handleVerifyLoginToken(sess, pkt)
	case 1003:
		e.handlePlayerLogin(sess, pkt)
	case 1005:
		e.handlePlayerMainData(sess, pkt)
	case 1007:
		e.handlePlayerPing(sess, pkt)
	case 1009:
		e.handlePlayerOffline(sess, pkt)
	case 1013:
		HandleGmCode(e, sess, pkt)
	case 1035:
		e.handleCharacterSkillLevelUp(sess, pkt)
	case 1037:
		e.handleCharacterStarUp(sess, pkt)
	case 1039:
		e.handleCharacterLevelUp(sess, pkt)
	case 1041:
		e.handleCharacterLevelBreak(sess, pkt)
	case 1051:
		e.handlePlayerEnergyInfo(sess, pkt)
	case 1053:
		e.handlePlayerEnergyBuy(sess, pkt)
	case 1121:
		e.handleGetMails(sess, pkt)
	case 1125:
		e.handleOperateMails(sess, pkt)
	case 1201:
		e.handleChangeSceneChannel(sess, pkt)
	case 1203:
		e.handlePlayerSceneRecord(sess, pkt)
	case 1211:
		e.handleSetArchiveInfo(sess, pkt)
	case 1213:
		e.handleGetArchiveInfo(sess, pkt)
	case 1301:
		e.handleChallengeFriendRank(sess, pkt)
	case 1321:
		e.handleChallengeStateUpdate(sess, pkt)
	case 1323:
		e.handleRiddleStateUpdate(sess, pkt)
	case 1325:
		e.handleFlagBattleStateUpdate(sess, pkt)
	case 1327:
		e.handleBattleEncounterStateUpdate(sess, pkt)
	case 1329:
		e.handleBattleEncounterInfo(sess, pkt)
	case 1331:
		e.handleDungeonRepeatEnter(sess, pkt)
	case 1333:
		e.handleDungeonView(sess, pkt)
	case 1335:
		e.handleDungeonEnter(sess, pkt)
	case 1337:
		e.handleDungeonExit(sess, pkt)
	case 1339:
		e.handleDungeonFinish(sess, pkt)
	case 1341:
		e.handleCollectCoin(sess, pkt)
	case 1343:
		e.handleDungeonTaskFinishReward(sess, pkt)
	case 1345:
		e.handleDungeonStarReward(sess, pkt)
	case 1347:
		e.handleDungeonOperate(sess, pkt)
	case 1353:
		e.handleDungeonSweep(sess, pkt)
	case 1365:
		e.HandlePictorialBookCount(sess, pkt)
	case 1369:
		e.HandleGetLifeInfo(sess, pkt)
	case 1379:
		e.handleLifeCraftTracked(sess, pkt, 1380, gamedata.LifeTypeCooking, "food_id")
	case 1381:
		e.handleLifeCraftTracked(sess, pkt, 1382, gamedata.LifeTypeMaking, "make_id")
	case 1383:
		e.handleLifeCraftTracked(sess, pkt, 1384, gamedata.LifeTypeHandicraft, "handicraft_id")
	case 1385:
		e.handleLifeCraftTracked(sess, pkt, 1386, gamedata.LifeTypeSewing, "Sewing_id")
	case 1387:
		e.HandleLifeAchievementReward(sess, pkt)
	case 1389:
		e.HandleLifeLevelUp(sess, pkt)
	case 1391:
		e.HandleGetLifeAchieve(sess, pkt)
	case 1393:
		e.HandleLifeSkillLevelUp(sess, pkt)
	case 1395:
		e.HandleGetLifeSkill(sess, pkt)
	case 1397:
		e.HandleFishing(sess, pkt)
	case 1401:
		e.handleGetWeapon(sess, pkt)
	case 1403:
		e.handleGetArmor(sess, pkt)
	case 1405:
		e.handleGetPoster(sess, pkt)
	case 1407:
		e.handleTempPackSimple(sess, pkt, 1408)
	case 1409:
		e.handleTempPackSimple(sess, pkt, 1410)
	case 1411:
		e.handleTempPackSimple(sess, pkt, 1412)
	case 1413:
		e.handleTempPackSimple(sess, pkt, 1414)
	case 1415:
		e.handleGetAllCharacterEquip(sess, pkt)
	case 1417:
		e.handleCharacterEquipUpdate(sess, pkt)
	case 1419:
		e.handleCharacterEquipPresetSwitch(sess, pkt)
	case 1421:
		e.handlePosterStarUp(sess, pkt)
	case 1423:
		e.handlePosterIllustrationList(sess, pkt)
	case 1425:
		e.handlePosterIllustrationReward(sess, pkt)
	case 1427:
		e.handleLockEquip(sess, pkt)
	case 1443:
		e.handleGachaList(sess, pkt)
	case 1445:
		e.handleGacha(sess, pkt)
	case 1447:
		e.handleGachaFullPick(sess, pkt)
	case 1449:
		e.handleGachaRecord(sess, pkt)
	case 1451:
		e.handleGamePlayReward(sess, pkt)
	case 1479:
		e.handleGetCharacterAchievementList(sess, pkt)
	case 1485:
		e.handleCharacterAchievementBadgeAward(sess, pkt)
	case 1481:
		e.handleGetCharacterAchievementAward(sess, pkt)
	case 1483:
		e.handleGetCharacterAchievementUnlockPayment(sess, pkt)
	case 1511:
		e.handleChangeNickName(sess, pkt)
	case 1513:
		e.handleChangeSign(sess, pkt)
	case 1515:
		e.handleChangeHead(sess, pkt)
	case 1517:
		e.handleChangePhoneBackground(sess, pkt)
	case 1521:
		e.handleChangePlayerSex(sess, pkt)
	case 1523:
		e.handleWorldLevelAchieveList(sess, pkt)
	case 1525:
		e.handleUnlockWorldLevel(sess, pkt)
	case 1527:
		e.handleChangeWorldLevel(sess, pkt)
	case 1529:
		e.handleUnlockHeadList(sess, pkt)
	case 1531:
		e.handlePlayerLevelReward(sess, pkt)
	case 1539:
		e.handleChangePhoneCase(sess, pkt)
	case 1589:
		e.handleTutorial(sess, pkt)
	case 1611:
		e.handlePlayerAbilityList(sess, pkt)
	case 1613:
		e.handlePlayerAbilityLevelUp(sess, pkt)
	case 1621:
		e.handlePlayerVitality(sess, pkt)
	case 1623:
		e.handlePlayerVitalityBuy(sess, pkt)
	case 1631:
		e.handleAbilityBadgeList(sess, pkt)
	case 1633:
		e.handleAbilityBadgePageBoxActive(sess, pkt)
	case 1635:
		e.handleAbilityBadgePageReward(sess, pkt)
	case 1637:
		e.handleAbilityBadgeAchieveReward(sess, pkt)
	case 1641:
		e.handleUpdateTeam(sess, pkt)
	case 1645:
		e.handleOutfitDyeUnlockIndex(sess, pkt)
	case 1647:
		e.handleOutfitDye(sess, pkt)
	case 1651:
		e.handleOutfitColorantSelect(sess, pkt)
	case 1653:
		e.handleOutfitRandomColor(sess, pkt)
	case 1655:
		e.handleOutFitDyeSave(sess, pkt)
	case 1657:
		e.handleOutfitPresetUpdate(sess, pkt)
	case 1659:
		e.handleOutfitPresetSwitch(sess, pkt)
	case 1661:
		e.handleOutfitHideSwitch(sess, pkt)
	case 1671:
		e.handleUpdateCharacterAppearance(sess, pkt)
	case 1675:
		e.handleShopInfo(sess, pkt)
	case 1677:
		e.handleShopBuy(sess, pkt)
	case 1681:
		e.handlePlaceFurniture(sess, pkt)
	case 1683:
		e.handleTakeOutFurniture(sess, pkt)
	case 1685:
		e.handleGetGardenInfo(sess, pkt)
	case 1687:
		e.handleSwitchGardenStatus(sess, pkt)
	case 1693:
		e.handleDoLikes(sess, pkt)
	case 1701:
		e.handleWeaponInscriptionInlaid(sess, pkt)
	case 1703:
		e.handleWeaponInscriptionRemove(sess, pkt)
	case 1723:
		e.handleAcceptQuest(sess, pkt)
	case 1725:
		e.handleQuestClaimDispatch(sess, pkt)
	case 1727:
		e.handleFriendSearch(sess, pkt)
	case 1729:
		e.handleFriendAdd(sess, pkt)
	case 1731:
		e.handleFriendDel(sess, pkt)
	case 1733:
		e.handleFriendBlack(sess, pkt)
	case 1735:
		e.handleFriendHandle(sess, pkt)
	case 1739:
		e.handleFriendList(sess, pkt)
	case 1741:
		e.handleCollecting(sess, pkt)
	case 1743:
		e.handleCollectionReward(sess, pkt)
	case 1745:
		e.handleTreasureBoxOpen(sess, pkt)
	case 1747:
		e.handleTreasureBoxPickup(sess, pkt)
	case 1749:
		e.handlePickup(sess, pkt)
	case 1751:
		e.handleGather(sess, pkt)
	case 1755:
		e.handleGetAchieveGroupAward(sess, pkt)
	case 1757:
		e.handleGetAchieveGroupList(sess, pkt)
	case 1759:
		e.handleGetOneAchieveAward(sess, pkt)
	case 1761:
		e.handleGetAchieveOneGroup(sess, pkt)
	case 1781:
		e.handleSetFriendExtInfo(sess, pkt)
	case 1801:
		e.worldInteract.HandleSitChair(e, sess, pkt)
	case 1803:
		e.handleNpcTalk(sess, pkt)
	case 1819:
		e.handleExploreInit(sess, pkt)
	case 1821:
		e.handleExploreStart(sess, pkt)
	case 1823:
		e.handleExploreQuickFinish(sess, pkt)
	case 1825:
		e.handleExploreReward(sess, pkt)
	case 1827:
		e.handleExploreCancel(sess, pkt)
	case 1829:
		e.handleExploreCollectReward(sess, pkt)
	case 1833:
		e.handleIntervalStart(sess, pkt)
	case 1835:
		e.handleIntervalJoin(sess, pkt)
	case 1837:
		e.handleIntervalQuick(sess, pkt)
	case 1839:
		e.handleIntervalReward(sess, pkt)
	case 1841:
		e.handleFriendIntervalInit(sess, pkt)
	case 1843:
		e.handleSelfIntervalInit(sess, pkt)
	case 1851:
		e.handleMonsterDead(sess, pkt)
	case 1861:
		e.handleManualList(sess, pkt)
	case 1863:
		e.handleManualFlagUnlock(sess, pkt)
	case 1865:
		e.handleManualFlagReward(sess, pkt)
	case 1871:
		e.handleSceneProcessList(sess, pkt)
	case 1891:
		e.handleSupplyBoxInfo(sess, pkt)
	case 1893:
		e.handleSupplyBoxReward(sess, pkt)
	case 1901, 1903, 1905:
		e.handleAreaOperate(sess, pkt)
	case 1907:
		e.handleAreaAchieveList(sess, pkt)
	case 1911:
		e.handlePopEmoji(sess, pkt)
	case 1913:
		e.worldInteract.HandlePlaceCampFire(e, sess, pkt)
	case 1919:
		e.handleSceneInterActionPlayStatus(sess, pkt)
	case 1923:
		e.worldInteract.HandleRemoveCampFire(e, sess, pkt)
	case 1930:
		e.handleChangeChatChannel(sess, pkt)
	case 1933:
		e.handleSendChatMsg(sess, pkt)
	case 1355:
		e.handleItemSweep(sess, pkt)
	case 1951:
		e.handleCollectVoiceRegion(sess, pkt)
	case 1953:
		e.handleCharacterDead(sess, pkt)
	case 1955:
		e.handleCharacterGatherWeaponUpdate(sess, pkt)
	case 1957:
		e.handleEquipDisassemble(sess, pkt)
	case 1959:
		e.handleItemUse(sess, pkt)
	case 1961:
		e.handleWeaponStrength(sess, pkt)
	case 1963:
		e.handleArmorStrength(sess, pkt)
	case 1965:
		e.handleOtherPlayerInfo(sess, pkt)
	case 1967:
		e.handleSendAction(sess, pkt)
	case 1977:
		e.handleMultipleActionAccept(sess, pkt)
	case 1985:
		e.handleActivitySignIn(sess, pkt)
	case 1995:
		e.handleActivityRegularReward(sess, pkt)
	case 1991:
		e.handleActivityQuestReward(sess, pkt)
	case 1997:
		e.handleGetCollectItemIds(sess, pkt)
	case 1999:
		e.handleClap(sess, pkt)
	case 2003:
		e.handleThrowDice(sess, pkt)
	case 2013:
		e.handlePrivateChatMsgRecord(sess, pkt)
	case 2111:
		e.handleAbyssInfo(sess, pkt)
	case 2113:
		e.handleAbyssQuestReward(sess, pkt)
	case 2115:
		e.handleAbyssTeamUpdate(sess, pkt)
	case 2117:
		e.handleAbyssTeamSwitch(sess, pkt)
	case 2119:
		e.handleAbyssFriendRank(sess, pkt)
	case 2121:
		e.handleActivityGiftReward(sess, pkt)
	case 2133:
		e.handleBattlePassLevelReward(sess, pkt)
	case 2135:
		e.handleBattlePassQuestReward(sess, pkt)
	case 2170:
		e.handleReport(sess, pkt)
	case 2201:
		e.handleClientLogAuth(sess, pkt)
	case 2205:
		e.handleGardenLikeRecord(sess, pkt)
	case 2207:
		e.handleOptionalUpPoolItem(sess, pkt)
	case 2213:
		e.handleCharacterRevive(sess, pkt)
	case 2301:
		HandleGeneric(e, e.mp, sess, pkt, 2302)
	case 2303:
		HandleGeneric(e, e.mp, sess, pkt, 2304)
	case 2305:
		HandleGeneric(e, e.mp, sess, pkt, 2306)
	case 2307:
		HandleGeneric(e, e.mp, sess, pkt, 2308)
	case 2313:
		e.handleChangeIsHideBirthday(sess, pkt)
	case 2315:
		e.handleTransmitScene(sess, pkt)
	case 2317:
		e.handleChangeHideType(sess, pkt)
	case 2507:
		e.handleHandingFurniture(sess, pkt)
	case 2509:
		e.handleTakeOutHandingFurniture(sess, pkt)
	case 2511:
		e.handleSceneTransmit(sess, pkt)
	case 2571:
		e.handleGetExpressAddress(sess, pkt)
	case 2573:
		e.handleUploadExpressAddress(sess, pkt)
	case 2575:
		e.handleCollectMoon(sess, pkt)
	case 2577:
		e.handleGetCollectMoonInfo(sess, pkt)
	case 2585:
		e.handleBlessTree(sess, pkt)
	case 2587:
		e.handleBlessTreeUnlock(sess, pkt)
	case 2602:
		e.handleDailyTaskExchange(sess, pkt)
	case 2611:
		e.handleGardenFurnitureRemoveAll(sess, pkt)
	case 2615:
		e.handleGardenFurnitureSave(sess, pkt)
	case 2617:
		e.handleGardenFurnitureApplyScheme(sess, pkt)
	case 2619:
		e.handleGardenSchemeFurnitureList(sess, pkt)
	case 2621:
		e.handleGardenFurnitureSchemeSetName(sess, pkt)
	case 2623:
		e.handleGardenFurnitureScheme(sess, pkt)
	case 2625:
		e.handleGardenPlaceCharacter(sess, pkt)
	case 2635:
		e.handleActivityTurntableDraw(sess, pkt)
	case 2637:
		e.handleActivityTurntableRecord(sess, pkt)
	case 2631:
		e.handleUpdatePlayerAppearance(sess, pkt)
	case 2651:
		e.handleUseItemFriendIntimacy(sess, pkt)
	case 2661:
		e.handleAbyssAllServerRank(sess, pkt)
	case 2671:
		e.handleChangeMusicalItem(sess, pkt)
	case 2673:
		e.handlePlayMusicNote(sess, pkt)
	case 2681:
		e.handleWishListOperate(sess, pkt)
	case 2683:
		e.handleWishListByShopID(sess, pkt)
	case 2685:
		e.handleWishListByFriendID(sess, pkt)
	case 2689:
		e.handleWishListBuy(sess, pkt)
	case 2695:
		e.handleSPOperate(sess, pkt)
	case 2701:
		e.handleBossRushInfo(sess, pkt)
	case 2703:
		e.handleBossRushStartChallenge(sess, pkt)
	case 2705:
		e.handleBossRushEnterStage(sess, pkt)
	case 2707:
		e.handleBossRushStartBattle(sess, pkt)
	case 2709:
		e.handleBossRushLeaveStage(sess, pkt)
	case 2711:
		e.handleBossRushFriendRank(sess, pkt)
	case 2713:
		e.handleBossRushFriendDetail(sess, pkt)
	case 2715:
		e.handleBossRushTerminateChallenge(sess, pkt)
	case 2717:
		e.handleBossRushQuestReward(sess, pkt)
	case 2731:
		e.handleRestaurantGameInfo(sess, pkt)
	case 2733:
		e.handleRestaurantGameOperate(sess, pkt)
	case 2735:
		e.handleRestaurantGameEat(sess, pkt)
	case 2739:
		e.handleRestaurantGameQuestReward(sess, pkt)
	case 2747:
		e.handleSetRoomDecor(sess, pkt)
	case 2765:
		e.worldInteract.HandleSitVehicle(e, sess, pkt)
	case 2252:
		e.handleActivityInviteRewardClaim(sess, pkt)
	case 2254:
		e.handleInviteCodeUse(sess, pkt)
	case 2263:
		e.handleAccountNameBindingCancel(sess, pkt)
	case 4501:
		e.handleActivitySandbagReward(sess, pkt)
	case 4503:
		e.handleActivitySandbagHit(sess, pkt)
	case 4511:
		e.handleActivityRecallRewardClaim(sess, pkt)
	case 4515:
		e.handleActivityUploadWishTxt(sess, pkt)
	case 4519:
		e.handleActivityKoiUseItem(sess, pkt)
	case 4521:
		e.handleTreasureDig(sess, pkt)
	case 4523:
		e.handleTreasureIllustrationInfo(sess, pkt)
	case 4525:
		e.handleTreasureIllustrationReward(sess, pkt)
	case 4527:
		e.handleGetTreasureAchieveReward(sess, pkt)
	case 4531:
		e.handlePetCapture(sess, pkt)
	case 4533:
		e.handlePetRename(sess, pkt)
	case 4535:
		e.handlePetDecompose(sess, pkt)
	case 4539:
		e.handleGetPet(sess, pkt)
	case 4541:
		e.handleChangePet(sess, pkt)
	case 4543:
		e.handleChooseGacha(sess, pkt)
	case 2101:
		HandleCreatePayOrder(e, sess, pkt)
	case 2131:
		HandleBattlePassBuyExp(e, sess, pkt)
	case 2151:
		HandleUseRedemptionCode(e, sess, pkt)
	case 2209:
		e.worldInteract.HandleActionStudy(e, sess, pkt)
	case 2309:
		HandleMonthCardReward(e, sess, pkt)
	case 2406:
		e.mp.HandleTeamCreate(e, sess, pkt)
	case 2412:
		e.mp.HandleSwapCharacter(e, sess, pkt)
	case 2414:
		e.mp.HandleBeaconAction(e, sess, pkt)
	case 2419:
		e.mp.HandleGameModeChange(e, sess, pkt)
	case 2422:
		e.mp.HandleTeamInfo(e, sess, pkt)
	case 2431:
		e.mp.HandleGameStart(e, sess, pkt)
	case 2441:
		e.mp.HandleTeamRename(e, sess, pkt)
	case 2443:
		e.mp.HandleTeamInvite(e, sess, pkt)
	case 2445:
		e.mp.HandleTeamJoin(e, sess, pkt)
	case 2447:
		e.mp.HandleTeamQuit(e, sess, pkt)
	case 2449:
		e.mp.HandleTeamKick(e, sess, pkt)
	case 2451:
		e.mp.HandleTeamDismiss(e, sess, pkt)
	case 2469:
		e.mp.HandleBeaconReady(e, sess, pkt)
	case 2501:
		e.mp.HandleRoomEvent(e, sess, pkt)
	case 2505:
		e.mp.HandleRoomReady(e, sess, pkt)
	case 2515:
		e.mp.HandleRoomRewardInfo(e, sess, pkt)
	case 2517:
		e.mp.HandleRoomExit(e, sess, pkt)
	case 2521:
		e.handleUploadFGBytes(sess, pkt)
	case 2531:
		e.handleBuyGameCoin(sess, pkt)
	case 2535:
		e.handleUnfreezePlayerAction(sess, pkt)
	case 2551:
		e.photos.HandleUpload(e, sess, pkt)
	case 2553:
		e.photos.HandleChangeTitle(e, sess, pkt)
	case 2555:
		e.photos.HandleSearch(e, sess, pkt)
	case 2557:
		e.photos.HandleDetail(e, sess, pkt)
	case 2559:
		e.photos.HandleOperate(e, sess, pkt)
	case 2561:
		e.photos.HandleCopyFashionDye(e, sess, pkt)
	case 2563:
		e.photos.HandleAddUploadGrid(e, sess, pkt)
	case 2581:
		e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt)
	case 2743:
		e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt)
	case 3001:
		HandleInheritCodeUse(e, sess, pkt)
	case 4513:
		HandleRecallCodeUse(e, sess, pkt)
	case 4600:
		e.gomoku.HandleSingleReward(e, sess, pkt)
	case 4602:
		e.gomoku.HandleOnlineReady(e, sess, pkt)
	case 4604:
		e.gomoku.HandleOnlineWatch(e, sess, pkt)
	case 4609:
		e.gomoku.HandleGetChessboard(e, sess, pkt)
	case 4611:
		e.gomoku.HandlePlaceStone(e, sess, pkt)
	case 4614:
		e.gomoku.HandleLeave(e, sess, pkt)
	case 4617:
		e.gomoku.HandleStartPlay(e, sess, pkt)
	default:
		// 未路由请求仅对真实 Req 回相邻 Rsp 的最小 StatusCode_OK，避免向 Notice 或其他消息类型兜底
		//
		// Unrouted requests only receive a minimal StatusCode_OK on the adjacent Rsp for genuine Reqs, never on Notice or unrelated message types
		if rspID, body, ok := e.reg.EncodeStatusOKRspOnly(msgID); ok {
			if msgID != 2203 {
				log.Printf("[game] -> sess=%d fallback StatusCode_OK req=%d rsp=%d", sess.ID(), msgID, rspID)
			}
			_ = sess.SendRaw(rspID, packetID, body)
		} else if msgID != 2203 {
			log.Printf("[game] !! sess=%d unhandled msg=%d (no safe rsp)", sess.ID(), msgID)
		}
	}
}

func truncateLogText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "...(truncated)"
}

// encodeStatusRspOnly 为未认证请求构造相邻 Rsp 的指定状态码最小载荷
// 仅当入站消息名以 Req 结尾、相邻消息以 Rsp 结尾且目标枚举存在时才返回成功，避免向 Notice 或未分配编号兜底
//
// encodeStatusRspOnly builds a minimal adjacent Rsp payload carrying the requested status code
// It only succeeds when the inbound name ends with Req, the adjacent message ends with Rsp, and the target enum exists, so Notice or unassigned IDs never receive a fallback
func (e *Engine) encodeStatusRspOnly(reqMsgID uint32, statusName string) (uint32, []byte, bool) {
	if e.reg == nil {
		return 0, nil, false
	}
	reqMD, ok := e.reg.ByMsgID[reqMsgID]
	if !ok || !strings.HasSuffix(string(reqMD.Name()), "Req") {
		return 0, nil, false
	}
	rspID := reqMsgID + 1
	rspMD, ok := e.reg.ByMsgID[rspID]
	if !ok || !strings.HasSuffix(string(rspMD.Name()), "Rsp") {
		return 0, nil, false
	}
	statusField := rspMD.Fields().ByName("status")
	if statusField == nil || statusField.Kind() != protoreflect.EnumKind {
		return 0, nil, false
	}
	statusValue := statusField.Enum().Values().ByName(protoreflect.Name(statusName))
	if statusValue == nil {
		return 0, nil, false
	}
	rsp := dynamicpb.NewMessage(rspMD)
	rsp.Set(statusField, protoreflect.ValueOfEnum(statusValue.Number()))
	body, err := proto.Marshal(rsp)
	if err != nil {
		return 0, nil, false
	}
	return rspID, body, true
}

func (e *Engine) decodeReqMap(pkt netx.Packet) map[string]any {
	_, msg, _, err := e.reg.DecodeBody(pkt.Head.MsgID, 0, pkt.Payload)
	if err != nil || msg == nil {
		return map[string]any{}
	}
	jb, err := protocol.MarshalJSON(msg)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(jb, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func (e *Engine) handleVerifyLoginToken(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	loginToken, _ := req["login_token"].(string)
	sdkUID, _ := req["sdkUid"].(string)
	deviceUUID, _ := req["device_uuid"].(string)
	accountType := uint32(16666)
	if v, ok := req["account_type"].(float64); ok && v > 0 {
		accountType = uint32(v)
	}

	acc, ok := e.tokens.ResolveByToken(loginToken)
	if !ok {
		log.Printf("[game] VerifyLoginToken REJECTED session=%d sdkUid=%q (invalid or unregistered token)", sess.ID(), sdkUID)
		_ = sess.SendJSON(1002, pkt.Head.PacketID, map[string]any{
			"status":         "StatusCode_INVALID_TOKEN",
			"account_type":   accountType,
			"device_uuid":    deviceUUID,
			"is_server_open": true,
			"text":           "Invalid account or login token. Please log in with an account created via 'account create <user> <pass>'.",
		})
		sess.Close()
		return
	}
	// 同一会话重复 1001 或会话已绑定其他账号时直接拒绝，避免重绑留下幽灵在线登记
	// 校验在解析 token 之后、任何绑定或顶号清理之前执行，不改变合法首次登录路径
	//
	// A repeated 1001 on one session or a session already bound to another account is rejected directly so rebinding cannot leave a ghost online registration
	// The check runs after token resolution and before any binding or takeover cleanup, leaving the legitimate first-login path unchanged
	if boundPID, _ := sess.PlayerInfo(); boundPID != 0 {
		if boundPID != acc.UID {
			log.Printf("[game] VerifyLoginToken REJECTED session=%d bound pid=%d token pid=%d", sess.ID(), boundPID, acc.UID)
			_ = sess.SendJSON(1002, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FAIL"})
			return
		}
		_ = sess.SendJSON(1002, pkt.Head.PacketID, map[string]any{
			"status":         "StatusCode_OK",
			"account_type":   accountType,
			"device_uuid":    deviceUUID,
			"is_server_open": true,
			"sdkUid":         fmt.Sprintf("%d", acc.UID),
			"time_left":      uint32(4294967295),
			"user_id":        acc.UID,
		})
		return
	}
	// 顶号闭环：先给旧会话置拒收标志，再发 1010、解散多人动作、释放世界交互物、广播 LEAVE 并等待冲刷完毕
	// 冲刷结束后才按当前在线会话归属清空去重窗口，避免旧包在冲刷窗口内重放副作用或误清新会话窗口
	//
	// Takeover first marks the old session as rejecting inbound traffic, then sends 1010, dismisses group actions, releases world interactions, broadcasts LEAVE, and waits for the flush
	// The dedup window is cleared only after the flush with an ownership check so old packets cannot replay side effects or reset the new session's window
	if old, ok := e.getOnlineSession(acc.UID); ok && old != nil && old != sess {
		e.markSessionRejected(old, acc.UID)
		oldScene, oldCh := old.Location()
		_ = old.SendJSON(1010, 0, map[string]any{
			"status": "StatusCode_OK",
			"reason": "PlayerOfflineReason_ANOTHER_LOGIN",
		})
		e.cancelMultiActionPartners(old, acc.UID, oldScene, oldCh)
		e.worldInteract.ReleasePlayer(e, oldScene, oldCh, acc.UID)
		oldPeers := e.scenes.Leave(old)
		e.scenes.BroadcastSceneAction(oldPeers, acc.UID, []map[string]any{
			{"action_type": "SceneActionType_LEAVE"},
		})
		e.mp.HandlePlayerDisconnect(e, acc.UID)
		old.FlushAndClose(500 * time.Millisecond)
		e.unregisterOnlineSession(acc.UID, old)
	}
	sess.BindPlayer(acc.UID, acc.Username)
	e.registerOnlineSession(acc.UID, sess)
	// 新会话登记完成后清理去重窗口，保证新会话从零起步的合法 seq 不被旧窗口误判为重放包
	//
	// Clear the dedup window after the new session is registered so its legal seq numbering from zero is not misread as a replay
	e.clearDedupForSession(sess, acc.UID)
	log.Printf("[game] VerifyLoginToken session=%d uid=%d username=%q", sess.ID(), acc.UID, acc.Username)

	_ = sess.SendJSON(1002, pkt.Head.PacketID, map[string]any{
		"status":         "StatusCode_OK",
		"account_type":   accountType,
		"device_uuid":    deviceUUID,
		"is_server_open": true,
		"sdkUid":         fmt.Sprintf("%d", acc.UID),
		"time_left":      uint32(4294967295),
		"user_id":        acc.UID,
	})
}

func (e *Engine) maxPlayerLevel() uint32 {
	if e.tables != nil && e.tables.MaxPlayerLevel > 0 {
		return e.tables.MaxPlayerLevel
	}
	return 50
}

func (e *Engine) maxWorldLevel() uint32 {
	if e.tables != nil && e.tables.MaxWorldLevel > 0 {
		return e.tables.MaxWorldLevel
	}
	return 5
}

func (e *Engine) loadOrCreateProfile(pid uint32, fallbackName string) *store.PlayerProfile {
	now := time.Now().Unix()
	maxLv := e.maxPlayerLevel()
	memorial := e.cfg == nil || e.cfg.Server.MemorialMode
	if e.store != nil {
		if p, err := e.store.GetPlayer(context.Background(), pid); err == nil {
			if memorial && p.Level < maxLv {
				p.Level = maxLv
				_ = e.store.SavePlayer(context.Background(), p)
			}
			return p
		}
	}
	initialName := strings.TrimSpace(fallbackName)
	if initialName == "" || strings.Contains(initialName, "@") {
		initialName = fmt.Sprintf("Player_%d", pid)
	}
	initialLevel := uint32(1)
	if memorial {
		initialLevel = maxLv
	}
	p := &store.PlayerProfile{
		PlayerID:        pid,
		PlayerName:      initialName,
		Level:           initialLevel,
		Exp:             0,
		Head:            9005,
		Sign:            "Welcome to OpenField",
		Birthday:        "2000-01-01",
		Sex:             0,
		PhoneBackground: 8001,
		PhoneCase:       7000,
		SceneID:         DefaultHubSceneID,
		ChannelID:       1,
		RegisterTime:    now,
		ProfileJSON:     "{}",
	}
	if e.store != nil {
		if err := e.store.SavePlayer(context.Background(), p); err != nil {
			log.Printf("[game] save initial player %d failed: %v", pid, err)
		}
	}
	return p
}

func (e *Engine) handlePlayerLogin(sess *netx.Session, pkt netx.Packet) {
	pid, name := sess.PlayerInfo()
	if pid == 0 {
		log.Printf("[game] !! sess=%d PlayerLoginReq with no authenticated session", sess.ID())
		return
	}
	req := e.decodeReqMap(pkt)
	isReconnect, _ := req["is_reconnect"].(bool)
	clientSeq := readUint32Field(req, "client_seq_id")
	serverSeq := readUint32Field(req, "server_seq_id")
	forceSceneID := readUint32Field(req, "force_scene_id")

	profile := e.loadOrCreateProfile(pid, name)
	sess.BindPlayer(profile.PlayerID, profile.PlayerName)
	if forceSceneID != 0 {
		profile.SceneID = forceSceneID
		if e.store != nil {
			_ = e.store.SavePlayer(context.Background(), profile)
		}
	}

	// 只有本进程内确有该玩家序号记录时才认作有效重连，否则清空窗口让客户端回退走完整 1005 加载流程
	// 全新登录（is_reconnect=false）同样清空旧会话的序号窗口
	//
	// Reconnect succeeds only when this process holds a prior sequence record for the player, otherwise the window is cleared so the client falls back to the full 1005 load flow
	// A fresh login (is_reconnect=false) also clears the prior session sequence window
	reconnectSuccess := false
	if e.seqDedup != nil {
		hasSession := e.seqDedup.HasSession(pid)
		if isReconnect {
			reconnectSuccess = hasSession && (clientSeq > 0 || serverSeq > 0)
			if reconnectSuccess {
				e.seqDedup.BumpServerSeq(pid, serverSeq)
			} else {
				e.seqDedup.Clear(pid)
			}
		} else {
			e.seqDedup.Clear(pid)
		}
	}

	serverSeqNow := uint32(0)
	clientSeqNow := clientSeq
	if e.seqDedup != nil {
		serverSeqNow = e.seqDedup.ServerSeq(pid)
		if cSeq := e.seqDedup.ClientSeq(pid); cSeq != 0 {
			clientSeqNow = cSeq
		}
	}

	now := time.Now()
	logToken := e.issueClientLogToken(pid)
	region := "example"
	if cfg := e.cfg; cfg != nil && cfg.Server.Region != "" {
		region = cfg.Server.Region
	}
	_ = sess.SendJSON(1004, pkt.Head.PacketID, map[string]any{
		"status":                  "StatusCode_OK",
		"analysis_account_id":     fmt.Sprintf("%d", profile.PlayerID),
		"channel_id":              profile.ChannelID,
		"client_log_server_token": logToken,
		"player_name":             profile.PlayerName,
		"region_name":             region,
		"register_time":           profile.RegisterTime,
		"scene_id":                profile.SceneID,
		"server_time_ms":          fmt.Sprintf("%d", now.UnixMilli()),
		"server_time_zone":        28800,
		"is_reconnect":            isReconnect,
		"reconnect_success":       reconnectSuccess,
		"client_seq_id":           clientSeqNow,
		"server_seq_id":           serverSeqNow,
	})
}

func (e *Engine) handlePlayerMainData(sess *netx.Session, pkt netx.Packet) {
	pid, name := sess.PlayerInfo()
	profile := e.loadOrCreateProfile(pid, name)

	// 主数据组装前先做一次轻量自检，异常频道号与武器预设脱节在此修正后再进入 1006 与 1016
	//
	// Run a light self-check before main data assembly so abnormal channels and stale weapon presets are corrected before 1006 and 1016
	e.repairPlayerDataOnLogin(pid, profile)
	// 登录时先清理已到期药水与随之失效的异性时装，再构造 1006 快照
	//
	// Prune elapsed phials and their now-invalid opposite-gender outfits before building the 1006 snapshot
	e.pruneExpiredFashionPhialsFor(pid, time.Now())

	team := e.loadTeam(pid)
	teamMap := map[string]any{"char1": team.Char1}
	if team.Char2 != 0 {
		teamMap["char2"] = team.Char2
	}
	if team.Char3 != 0 {
		teamMap["char3"] = team.Char3
	}
	gardenLikes, furnitureItems, placedCharacters := e.gardenLoginDataFor1006(pid)

	// 1. 回发 1006 PlayerMainDataRsp（携带持久化档案、完整角色列表、编队与基础大厅功能解锁）
	//
	// 1. Send 1006 PlayerMainDataRsp with persisted profile fields, full character roster, active team, and core hub unlocks
	_ = sess.SendJSON(1006, pkt.Head.PacketID, map[string]any{
		"status":                "StatusCode_OK",
		"accountType":           16666,
		"player_id":             profile.PlayerID,
		"player_name":           profile.PlayerName,
		"level":                 profile.Level,
		"exp":                   profile.Exp,
		"head":                  profile.Head,
		"phone_background":      profile.PhoneBackground,
		"phone_case":            profile.PhoneCase,
		"sign":                  profile.Sign,
		"birthday":              profile.Birthday,
		"sex":                   sexEnumName(profile.Sex),
		"create_time":           profile.RegisterTime,
		"scene_id":              profile.SceneID,
		"channel_id":            profile.ChannelID,
		"channel_label":         profile.ChannelID,
		"player_label":          profile.PlayerID,
		"world_level":           e.loadProfileExt(pid).WorldLevel,
		"quest_detail":          e.buildQuestDetailProto(pid),
		"daily_task":            e.buildPlayerDailyTaskProto(pid),
		"unlockFunctions":       e.allUnlockFunctions(),
		"player_buffs":          e.buildPlayerBuffsProto(pid, time.Now()),
		"unSaveOutfitDyeScheme": e.DyePendingSchemeFor1006(pid),
		"totalGuaranteeDyeNum":  e.DyePityFor1006(pid),
		"pet_instance_id":       e.PetInstanceFor1006(pid),
		"furnitureItemInfo":     furnitureItems,
		"placed_characters":     placedCharacters,
		"gardenLikesNum":        gardenLikes,
		"monthCardRewardDays":   e.monthCardRewardDaysFor1006(pid),
		"is_today_first_login":  e.recordFirstLoginFor1006(pid, time.Now()),
		"questionnaire_info":    map[string]any{},
		"sp_open_status":        true,
		"sp_check_status":       true,
		"appearance": map[string]any{
			"avatar_frame": 7247,
		},
		"team":       teamMap,
		"characters": e.buildPlayerCharactersProto(pid),
		"playerDropRateInfo": map[string]any{
			"killDropRate":     100,
			"treasureDropRate": 100,
		},
	})
	// 登录快照不含成就进度，这里按持久化存量回填并推送 1720，避免客户端成就面板全部显示 0%
	//
	// The login snapshot carries no achievement progress, so persisted state is backfilled and pushed through 1720 to avoid an all-zero achievement panel
	e.pushAchievementBackfill(sess, pid)
	e.notifyPlayerLevelExp(sess, profile)
	e.notifyPlayerTimeOffset(sess)

	// 登录后紧随 1006 批量下发活动初始化快照，客户端活动面板依赖这批主动推送而非动作回包
	// Activity initialization snapshots follow 1006 immediately, because the client activity panel depends on this burst rather than action replies
	e.PushActivityInitNotices(sess, time.Now().UnixMilli())

	// 2. 推送背包、商店、聊天与场景初始化通知
	//
	// 2. Push initial pack, shop, chat, and scene notices
	inv := e.loadInventory(pid)
	log.Printf("[game] PlayerMainData sess=%d pid=%d name=%q scene=%d ch=%d chars=%d inv=%d",
		sess.ID(), profile.PlayerID, profile.PlayerName, profile.SceneID, profile.ChannelID, len(e.loadCharacters(pid)), len(inv))
	// 登录背包只下发能仅凭静态配置渲染的道具，并按每帧 250 件分片，避免尾部家具道具随超限单帧被客户端丢弃
	// 过滤后为空时仍发一帧空包，保持既有登录通知时序
	// 101000000 段功能解锁标记已由 1006 unlockFunctions 快照静默初始化，在登录 1400 中重发会被客户端当成新功能并弹出 Feature Unlocked
	//
	// Login pack pushes only items renderable from static config and splits frames at 250 items so trailing furniture is not dropped with an oversized frame
	// One empty frame is still sent when nothing survives filtering to keep the existing login notice order
	// The 101000000-range function-unlock markers are initialized silently by the 1006 unlockFunctions snapshot, and resending them in login 1400 makes the client pop Feature Unlocked
	safeInv := make(map[uint32]int64, len(inv))
	for id, num := range inv {
		if e.itemDetailPushSafe(id) && !isFunctionUnlockMarker(id) {
			safeInv[id] = num
		}
	}
	packItems := e.buildPackNoticeItemsForPlayer(pid, safeInv)
	// 把已持久化的真实武器实例（含默认武器与生活工具）随登录 1400 下发，确保未打开装备页前 BagModel 就能按 instanceId 索引到鱼竿/捕虫网/斧头/挖矿锤
	// Push persisted WeaponInstance records (default weapons and life tools) in login 1400 so BagModel resolves tool instanceIds before opening the equip screen
	e.invMu.Lock()
	equipBag := e.loadEquipBag(pid)
	e.invMu.Unlock()
	for _, w := range equipBag.Weapons {
		if w.InstanceID == 0 || w.WeaponID == 0 {
			continue
		}
		packItems = append(packItems, map[string]any{
			"mainItem": map[string]any{
				"itemId":  w.WeaponID,
				"itemTag": "EBagItemTag_Weapon",
				"weapon":  w.toProtoMap(),
			},
		})
	}
	if len(packItems) == 0 {
		_ = sess.SendJSON(1400, 0, map[string]any{
			"status":          "StatusCode_OK",
			"tempPackMaxSize": 50,
		})
	} else {
		e.pushPackNoticeItems(sess, packItems)
	}
	_ = sess.SendJSON(1706, 0, e.buildShopInitNoticePayload(pid))
	_ = sess.SendJSON(2601, 0, e.buildDailyTaskUpdateNotice(pid))
	e.pushUnlockAll(sess)
	_ = sess.SendJSON(1931, 0, map[string]any{
		"status":     "StatusCode_OK",
		"channel_id": profile.ChannelID,
	})

	e.enterSceneAndBroadcast(sess, profile.SceneID, profile.ChannelID)
}

// gardenLoginDataFor1006 从家园存档构造首屏点赞数、家具物品计数与放置角色列表
// 点赞数裁剪到 uint32 范围，家具按物品 ID 合并数量，仅保留标记为 true 的非零角色 ID
//
// gardenLoginDataFor1006 derives login likes, furniture item counts, and placed character IDs from garden state
// Likes are clamped to uint32, furniture counts are merged by item ID, and only nonzero IDs marked as placed are returned
func (e *Engine) gardenLoginDataFor1006(pid uint32) (uint32, []map[string]any, []uint32) {
	garden := e.loadGarden(pid)
	likes := uint32(0)
	if garden.LikeNums > 0 {
		likes = uint32(garden.LikeNums)
		if garden.LikeNums > int64(^uint32(0)) {
			likes = ^uint32(0)
		}
	}
	counts := make(map[uint32]int64)
	order := make([]uint32, 0, len(garden.Furniture))
	for _, item := range garden.Furniture {
		if item.FurnitureItemID == 0 {
			continue
		}
		if _, exists := counts[item.FurnitureItemID]; !exists {
			order = append(order, item.FurnitureItemID)
		}
		counts[item.FurnitureItemID]++
	}
	furniture := make([]map[string]any, 0, len(order))
	for _, itemID := range order {
		furniture = append(furniture, map[string]any{
			"itemId": itemID,
			"num":    strconv.FormatInt(counts[itemID], 10),
		})
	}
	placed := make([]uint32, 0, len(garden.PlacedChars))
	for charID, isPlaced := range garden.PlacedChars {
		if isPlaced && charID != 0 {
			placed = append(placed, charID)
		}
	}
	return likes, furniture, placed
}

// monthCardRewardDaysFor1006 从月卡领奖记录读取已领天数，缺失或非法值按零值处理
//
// monthCardRewardDaysFor1006 reads claimed days from month-card state and treats missing or invalid values as zero
func (e *Engine) monthCardRewardDaysFor1006(pid uint32) uint32 {
	days, err := strconv.Atoi(commerceLoad(e, pid, monthCardNamespace, "reward_days"))
	if err != nil || days < 0 {
		return 0
	}
	return uint32(days)
}

// recordFirstLoginFor1006 按服务器本地日期记录登录日并返回当天是否首次登录
// 同一引擎内用玩家分片锁串行化日期读写，存储不可用或读写失败时返回 false
//
// recordFirstLoginFor1006 records the server-local login date and reports whether it is the player's first login that day
// A player shard lock serializes date reads and writes within one engine, while unavailable storage or failed I/O returns false
func (e *Engine) recordFirstLoginFor1006(pid uint32, now time.Time) bool {
	if e == nil || e.store == nil || pid == 0 {
		return false
	}
	const namespace = "player_login"
	const key = "last_login_date"
	today := now.Format("2006-01-02")
	e.lockPlayer(pid)
	defer e.unlockPlayer(pid)
	last, err := e.store.GetArchiveKV(context.Background(), pid, namespace, key)
	if err == nil && last == today {
		return false
	}
	if err != nil && err != store.ErrNotFound {
		return false
	}
	if err := e.store.SetArchiveKV(context.Background(), pid, namespace, key, today); err != nil {
		return false
	}
	return true
}

func (e *Engine) buildLiveScenePlayer(sess *netx.Session) map[string]any {
	pid, name := sess.PlayerInfo()
	charID := DefaultStarterCharID
	if team := e.loadTeam(pid); team.Char1 != 0 {
		charID = team.Char1
	}
	var pos ScenePos
	var rot SceneRot
	var hasPos, hasRot bool
	var live PlayerLiveState
	var hasLive bool
	if st, ok := e.scenes.GetLiveState(sess.ID()); ok {
		live = st
		hasLive = true
		if st.CharID != 0 {
			charID = st.CharID
		}
		pos, hasPos = st.Pos, st.HasPos
		rot, hasRot = st.Rot, st.HasRot
	}
	if !hasPos || !hasRot {
		sceneID, _ := sess.Location()
		fallbackPos, fallbackRot := e.resolveSceneSpawn(sceneID)
		if !hasPos {
			pos = fallbackPos
			hasPos = true
		}
		if !hasRot {
			rot = fallbackRot
			hasRot = true
		}
	}
	var ch CharacterState
	weaponID, weaponStar := DefaultStarterWeaponID, uint32(1)
	if pid != 0 {
		roster := e.loadCharacters(pid)
		var ok bool
		ch, ok = roster[charID]
		if !ok {
			ch = e.defaultCharacterState(charID)
		}
		weaponID, weaponStar = e.sceneWeaponForCharacter(e.loadEquipBag(pid), ch)
	}
	sp := BuildScenePlayerAt(pid, name, charID, weaponID, weaponStar, pos, hasPos, rot, hasRot)
	if pid != 0 {
		sp["globalBuffIds"] = e.sceneGlobalBuffIDs(pid, time.Now())
		statusSceneID, statusChannelID := sess.Location()
		if kept, ok := e.scenes.GetKeptActionStatus(statusSceneID, statusChannelID, pid); ok && len(kept.Status) > 0 {
			sp["status"] = kept.Status
		}
		if teamMap, ok := sp["team"].(map[string]any); ok {
			if c1, ok := teamMap["char1"].(map[string]any); ok {
				if ch.Level > 0 {
					c1["charLv"] = ch.Level
				}
				if ch.Star > 0 {
					c1["charStar"] = ch.Star
				}
				c1["outfitPreset"] = e.buildSceneOutfitPreset(pid, ch)
			}
		}
	}
	if hasLive {
		if live.MusicalItemInstID != 0 {
			sp["musical_item_id"] = live.MusicalItemID
			sp["musical_item_instance_id"] = live.MusicalItemInstID
			if live.MusicalItemSource != nil {
				sp["musical_item_source"] = live.MusicalItemSource
			}
		}
		if live.PlayingNoteID != 0 {
			sp["playing_music_note"] = map[string]any{
				"music_note_id": live.PlayingNoteID,
				"start_time":    live.PlayingNoteStartMs,
			}
		}
	}
	return sp
}

// enterSceneAndBroadcast 在未携带落点时使用场景出生点进入目标频道
//
// enterSceneAndBroadcast enters the target channel using the scene spawn when no position is supplied
func (e *Engine) enterSceneAndBroadcast(sess *netx.Session, sceneID, channelID uint32) {
	e.enterSceneAndBroadcastAt(sess, sceneID, channelID, ScenePos{}, false, SceneRot{}, false)
}

// resolveSceneSpawn 优先使用容器场景行的出生点，容器缺失该场景时回退到内置场景表
// gamedata.SceneSpawnPoint 自身保留主城 9999 兜底，未知场景因此仍与旧行为一致
//
// resolveSceneSpawn prefers the container scene row and falls back to the built-in scene table when the container lacks the scene
// gamedata.SceneSpawnPoint keeps its own main city 9999 fallback, so an unknown scene still behaves as before
func (e *Engine) resolveSceneSpawn(sceneID uint32) (ScenePos, SceneRot) {
	if e != nil && e.tables != nil {
		if born, ok := e.tables.SceneSpawnPoint(sceneID); ok {
			return ScenePos{X: born.PosX, Y: born.PosY, Z: born.PosZ}, SceneRot{X: born.RotX, Y: born.RotY, Z: born.RotZ}
		}
	}
	return ResolveDefaultSpawn(sceneID)
}

// enterSceneAndBroadcastAt 在 Join 成功后写入请求携带的传送落点再构造 1016 快照
// 请求没有落点时写入场景出生点，使刚进图或尚未上报坐标的玩家在 live 中具备有效坐标
// 加入前按会话当前位置释放旧频道的椅座、载具座位与篝火，使 1005 重登录不会遗留交互物占位
// 必须在 scenes.Join 之后调用 UpdateLiveState，因此时会话才属于目标频道桶，缓存条目才会被接受
//
// enterSceneAndBroadcastAt applies the requested spawn transform after Join and before the 1016 snapshot is built
// When the request carries no spawn, it writes the scene spawn so a newly joined or not-yet-reported player has a valid live position
// Held chairs, vehicle seats, and campfires at the session's previous location are released before joining so a replayed 1005 leaves no stranded interactions
// UpdateLiveState must follow scenes.Join because only then does the session belong to the target channel bucket and its live entry get accepted
func (e *Engine) enterSceneAndBroadcastAt(sess *netx.Session, sceneID, channelID uint32, pos ScenePos, hasPos bool, rot SceneRot, hasRot bool) {
	pid, _ := sess.PlayerInfo()
	prevScene, prevCh := sess.Location()
	if prevScene != sceneID || prevCh != channelID {
		e.worldInteract.ReleasePlayer(e, prevScene, prevCh, pid)
	}
	peers := e.scenes.Join(sess, sceneID, channelID)
	e.writeSceneEntryLiveState(sess, sceneID, pos, hasPos, rot, hasRot)

	visiblePeers := peers
	notifyEnterTo := peers
	var notifyLeaveTo []*netx.Session
	if e.sceneCullOn {
		visiblePeers, notifyEnterTo, notifyLeaveTo = e.scenes.InitSessionAOI(sess, sceneID, channelID, e.sceneCullR, e.sceneCullMax)
	}

	selfPlayer := e.buildLiveScenePlayer(sess)
	players := make([]map[string]any, 0, len(visiblePeers)+1)
	players = append(players, selfPlayer)
	for _, peer := range visiblePeers {
		ppid, _ := peer.PlayerInfo()
		if ppid != 0 {
			players = append(players, e.buildLiveScenePlayer(peer))
		}
	}

	data := e.worldInteract.BuildSceneDataSnapshot(e, sess, sceneID, channelID, players, e.mp.BeaconsInChannel(sceneID, channelID))
	_ = sess.SendJSON(1016, 0, map[string]any{
		"status": "StatusCode_OK",
		"data":   data,
	})

	// 晚入场玩家只能从 1016.status 看到持久姿态；按可见同伴遍历，把各自的 1922 仅单播给新玩家
	//
	// A late joiner only sees persistent poses through 1016.status, so replay one 1922 per visible peer to the new session alone
	for _, peer := range visiblePeers {
		peerPID, _ := peer.PlayerInfo()
		if peerPID == 0 {
			continue
		}
		if kept, ok := e.scenes.GetKeptActionStatus(sceneID, channelID, peerPID); ok && len(kept.Status) > 0 {
			_ = sess.SendJSON(1922, 0, map[string]any{
				"status":       "StatusCode_OK",
				"actionStatus": kept.Status,
				"pushType":     kept.PushType,
				"playerId":     peerPID,
			})
		}
	}

	// 紧随 1016 向新进频道玩家补发视野内已有玩家的最新 1206 姿态快照，避免必须等对方移动后才显示正确位置
	//
	// Immediately follow 1016 with a 1206 snapshot of visible peers so their live positions and poses appear on frame 1
	if len(visiblePeers) > 0 {
		visibleSet := make(map[uint32]struct{}, len(visiblePeers))
		for _, peer := range visiblePeers {
			if ppid, _ := peer.PlayerInfo(); ppid != 0 {
				visibleSet[ppid] = struct{}{}
			}
		}
		allSnaps := e.scenes.PeerSnapshots(sceneID, channelID, sess.ID())
		snaps := make([]PeerSnapshot, 0, len(allSnaps))
		for _, snap := range allSnaps {
			if _, ok := visibleSet[snap.PlayerID]; ok {
				snaps = append(snaps, snap)
			}
		}
		if len(snaps) > 0 {
			if raw, err := e.buildSceneSyncNoticeBytes(snaps); err == nil {
				_ = sess.SendRaw(1206, 0, raw)
			}
		}
	}

	// 补发当前场景频道的近期聊天记录
	//
	// Replay recent scene channel chat history to the newly joined player
	e.chatMu.RLock()
	recent := append([]map[string]any(nil), e.sceneChatHist[SceneKey{SceneID: sceneID, ChannelID: channelID}]...)
	e.chatMu.RUnlock()
	if len(recent) > 0 {
		_ = sess.SendJSON(1938, 0, map[string]any{
			"status": "StatusCode_OK",
			"type":   "ChatChannel_Default",
			"msg":    recent,
		})
	}

	if len(notifyLeaveTo) > 0 {
		e.scenes.BroadcastSceneAction(notifyLeaveTo, pid, []map[string]any{
			{"action_type": "SceneActionType_LEAVE"},
		})
	}
	e.scenes.BroadcastSceneAction(notifyEnterTo, pid, []map[string]any{
		{
			"action_type": "SceneActionType_ENTER",
			"player":      selfPlayer,
		},
	})
}

// writeSceneEntryLiveState 在 Join 后写入请求落点，请求未携带落点时改用场景出生点
// 无论走哪条分支都会写入 HasPos，避免刚进图或静止玩家在裁剪时处于无坐标盲区
//
// writeSceneEntryLiveState writes the requested entry pose after Join and falls back to the scene spawn when none is supplied
// Both branches write HasPos so a newly joined or idle player never enters culling without coordinates
func (e *Engine) writeSceneEntryLiveState(sess *netx.Session, sceneID uint32, pos ScenePos, hasPos bool, rot SceneRot, hasRot bool) {
	if !hasPos {
		pos, rot = e.resolveSceneSpawn(sceneID)
		hasPos, hasRot = true, true
	}
	e.scenes.UpdateLiveState(sess.ID(), pos, hasPos, rot, hasRot, 0, nil)
}

// cullSceneSyncSnapshots 对晚入场补发的 1206 快照执行与 tick 相同的距离裁剪
// 关闭裁剪或收件人没有坐标时原样返回，新进玩家不会因为裁剪暂时看不到任何已有同伴
//
// cullSceneSyncSnapshots applies the same distance culling as the tick path to the late-join 1206 snapshot
// It returns the input unchanged when culling is off or the recipient has no coordinates
func (e *Engine) cullSceneSyncSnapshots(sceneID, channelID, recipientPID uint32, snaps []PeerSnapshot) []PeerSnapshot {
	if !e.sceneCullOn || recipientPID == 0 || len(snaps) == 0 {
		return snaps
	}
	candidates := make(map[uint32]struct{}, len(snaps))
	for _, snap := range snaps {
		if snap.PlayerID != 0 {
			candidates[snap.PlayerID] = struct{}{}
		}
	}
	plans := e.scenes.planSceneSyncCull(sceneID, channelID, candidates, []uint32{recipientPID}, e.sceneCullR, e.sceneCullMax)
	plan, ok := plans[recipientPID]
	if !ok {
		return snaps
	}
	byPID := make(map[uint32]*dynamicpb.Message, len(snaps))
	for _, snap := range snaps {
		if snap.PlayerID != 0 && snap.Record != nil {
			byPID[snap.PlayerID] = snap.Record
		}
	}
	culled := make([]PeerSnapshot, 0, len(plan.PIDs))
	for _, peerPID := range plan.PIDs {
		if record, ok := byPID[peerPID]; ok {
			culled = append(culled, PeerSnapshot{PlayerID: peerPID, Record: record})
		}
	}
	return culled
}

func (e *Engine) handlePlayerPing(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	clientTime := fmt.Sprintf("%d", time.Now().UnixMilli())
	if v, ok := req["client_time_ms"].(string); ok && v != "" {
		clientTime = v
	}
	_ = sess.SendJSON(1008, pkt.Head.PacketID, map[string]any{
		"status":         "StatusCode_OK",
		"client_time_ms": clientTime,
		"server_time_ms": fmt.Sprintf("%d", time.Now().UnixMilli()),
	})
}

func (e *Engine) handlePlayerOffline(sess *netx.Session, pkt netx.Packet) {
	_ = sess.SendJSON(1010, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	pid, _ := sess.PlayerInfo()
	// 先关闭连接再清理频道与交互物，避免额外工作延迟关闭使客户端读到 1010 而非连接结束
	// 标记拒收后再清理可防止同一会话并发重放 1009 时二次 Leave 广播
	//
	// Close the connection before channel cleanup so extra work cannot delay closure and let the client read 1010 instead of EOF
	// Marking the session as rejecting traffic before cleanup prevents a concurrent 1009 replay from broadcasting a second Leave
	e.markSessionRejected(sess, pid)
	sess.Close()
	sceneID, channelID := sess.Location()
	e.cancelMultiActionPartners(sess, pid, sceneID, channelID)
	e.worldInteract.ReleasePlayer(e, sceneID, channelID, pid)
	oldPeers := e.scenes.Leave(sess)
	e.scenes.BroadcastSceneAction(oldPeers, pid, []map[string]any{
		{"action_type": "SceneActionType_LEAVE"},
	})
	e.mp.HandlePlayerDisconnect(e, pid)
	// 归属校验保证旧会话的 1009 不会清掉新会话刚建立的去重窗口
	//
	// An ownership check keeps an old session's 1009 from resetting the dedup window of the new session
	e.clearDedupForSession(sess, pid)
}

// canFollowTarget 判断请求者是否有权跟随目标玩家进入其所在频道
// 同处一个有效 scene+channel、同队、同房间或好友关系才授权跟随，目标不在线时无从取频道也视为不可跟随
//
// canFollowTarget reports whether the requester may follow a target player into that player's channel
// Following is authorized when both share a valid scene and channel, or are teammates, roommates, or friends, and an offline target has no channel to follow
func (e *Engine) canFollowTarget(pid, targetPID uint32) bool {
	if pid == 0 || targetPID == 0 || pid == targetPID {
		return false
	}
	targetSess, ok := e.getOnlineSession(targetPID)
	if !ok || targetSess == nil {
		return false
	}
	// 请求者与目标同处一个有效 scene+channel 时就在身边，无需好友或队友关系也能跟随
	// 位置尚未初始化的会话不在此列，避免把两个零坐标会话当成同处一地
	//
	// A requester sharing a valid scene and channel with the target is already beside that player and needs no friend or teammate relation
	// Sessions without an initialized location are excluded so two zero-coordinate sessions are not treated as co-located
	if current, ok := e.getOnlineSession(pid); ok && current != nil {
		cs, cc := current.Location()
		ts, tc := targetSess.Location()
		if cs != 0 && cc != 0 && cs == ts && cc == tc {
			return true
		}
	}
	if e.mp.AreTeammates(pid, targetPID) {
		return true
	}
	if e.store != nil {
		if e.loadSocialExt(pid).Friends[targetPID] || e.loadSocialExt(targetPID).Friends[pid] {
			return true
		}
	}
	return false
}

func (e *Engine) handleChangeSceneChannel(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	sceneID, channelID := sess.Location()
	if v := readUint32Field(req, "scene_id"); v > 0 {
		sceneID = v
	}
	if v := readUint32Field(req, "channel_label"); v > 0 {
		channelID = v
	} else if v := readUint32Field(req, "channel_id"); v > 0 {
		channelID = v
	}
	targetPID := readUint32Field(req, "target_player_label")
	if targetPID != 0 {
		// 目标离线时没有可加入的频道，返回专属的频道加入失败码而不是笼统的 BAD_REQ
		// 回显 target_player_id 让客户端把回包与刚点击的跟随目标关联起来
		//
		// An offline target has no channel to join, so reply with the channel-join status instead of the generic BAD_REQ
		// Echoing target_player_id lets the client correlate the reply with the follow target it just selected
		if targetSess, ok := e.getOnlineSession(targetPID); !ok || targetSess == nil {
			_ = sess.SendJSON(1202, pkt.Head.PacketID, map[string]any{
				"status":           "StatusCode_CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL",
				"scene_id":         sceneID,
				"channel_id":       channelID,
				"channel_label":    channelID,
				"target_player_id": targetPID,
			})
			return
		}
		// 目标在线但请求者与目标既非队友也非好友时维持 BAD_REQ，把权限失败与离线失败分开
		//
		// An online target still yields BAD_REQ when the requester is neither teammate nor friend, keeping permission and offline failures distinct
		if !e.canFollowTarget(pid, targetPID) {
			_ = sess.SendJSON(1202, pkt.Head.PacketID, map[string]any{
				"status":           "StatusCode_BAD_REQ",
				"scene_id":         sceneID,
				"channel_id":       channelID,
				"channel_label":    channelID,
				"target_player_id": targetPID,
			})
			return
		}
	}
	if targetPID != 0 {
		if targetSess, ok := e.getOnlineSession(targetPID); ok && targetSess != nil {
			ts, tc := targetSess.Location()
			if ts != 0 {
				sceneID = ts
			}
			if tc != 0 {
				channelID = tc
			}
		}
	}
	prevScene, prevCh := sess.Location()
	if channelID == 0 {
		if prevCh > 0 {
			channelID = prevCh
		} else {
			channelID = 1
		}
	}

	e.cancelMultiActionPartners(sess, pid, prevScene, prevCh)
	// 离开旧频道前先释放该玩家占用的椅座、载具座位与篝火，避免在旧频道留下无法回收的交互物
	//
	// Release held chairs, vehicle seats, and campfires before leaving the old channel so no interactions remain stranded there
	e.worldInteract.ReleasePlayer(e, prevScene, prevCh, pid)
	oldPeers := e.scenes.Leave(sess)
	if pid != 0 && len(oldPeers) > 0 {
		leaveNotice := map[string]any{
			"status": "StatusCode_OK",
			"data": []map[string]any{
				{
					"player_id": pid,
					"serverData": []map[string]any{
						{"action_type": "SceneActionType_LEAVE"},
					},
				},
			},
		}
		for _, peer := range oldPeers {
			_ = peer.SendJSON(1208, 0, leaveNotice)
		}
	}

	// 读取客户端随 1201 指定的传送落点，待新频道 Join 成功后再写入实时坐标
	// 在 Leave 之后写入会被 UpdateLiveState 的频道归属校验丢弃，落点由 enterSceneAndBroadcastAt 在 Join 后写入
	//
	// Read the target spawn carried by 1201 and apply it only after the new channel Join succeeds
	// Writing it after Leave would be dropped by the channel-membership check in UpdateLiveState, so enterSceneAndBroadcastAt applies it after Join
	var targetPos ScenePos
	var targetRot SceneRot
	var hasTargetPos, hasTargetRot bool
	if posMap, ok := req["pos"].(map[string]any); ok {
		targetPos = ScenePos{
			X: int32(readInt64Field(posMap, "x")),
			Y: int32(readInt64Field(posMap, "y")),
			Z: int32(readInt64Field(posMap, "z")),
		}
		var rot SceneRot
		hasRot := false
		if rotMap, ok := req["rot"].(map[string]any); ok {
			rot = SceneRot{
				X: int32(readInt64Field(rotMap, "x")),
				Y: int32(readInt64Field(rotMap, "y")),
				Z: int32(readInt64Field(rotMap, "z")),
			}
			hasRot = true
		}
		if targetPos.X != 0 || targetPos.Y != 0 || targetPos.Z != 0 {
			hasTargetPos = true
			targetRot, hasTargetRot = rot, hasRot
		}
	}

	rsp := map[string]any{
		"status":        "StatusCode_OK",
		"scene_id":      sceneID,
		"channel_id":    channelID,
		"channel_label": channelID,
	}
	if targetPID != 0 {
		rsp["target_player_id"] = targetPID
	}
	_ = sess.SendJSON(1202, pkt.Head.PacketID, rsp)
	if e.store != nil && pid != 0 {
		_, name := sess.PlayerInfo()
		profile := e.loadOrCreateProfile(pid, name)
		profile.SceneID = sceneID
		profile.ChannelID = channelID
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	e.enterSceneAndBroadcastAt(sess, sceneID, channelID, targetPos, hasTargetPos, targetRot, hasTargetRot)
}

// extractRecorderTransform 从原生 PlayerRecorderData 中提取最新的角色 ID、非零位置与朝向
//
// extractRecorderTransform extracts the latest character ID, non-zero position, and rotation from a native PlayerRecorderData message
func extractRecorderTransform(rec *dynamicpb.Message) (pos ScenePos, hasPos bool, rot SceneRot, hasRot bool, charID uint32) {
	if rec == nil {
		return
	}
	fd := rec.Descriptor().Fields().ByName("charRecorderDataLst")
	if fd == nil || !fd.IsList() {
		return
	}
	list := rec.Get(fd).List()
	if list.Len() == 0 {
		return
	}
	first, ok := list.Get(0).Message().(*dynamicpb.Message)
	if !ok || first == nil {
		return
	}
	if cf := first.Descriptor().Fields().ByName("charId"); cf != nil && first.Has(cf) {
		charID = uint32(first.Get(cf).Uint())
	}
	readVec := func(parent *dynamicpb.Message, fieldName protoreflect.Name) (int32, int32, int32, bool) {
		vf := parent.Descriptor().Fields().ByName(fieldName)
		if vf == nil || !parent.Has(vf) {
			return 0, 0, 0, false
		}
		vm, ok := parent.Get(vf).Message().(*dynamicpb.Message)
		if !ok || vm == nil {
			return 0, 0, 0, false
		}
		var x, y, z int32
		if xf := vm.Descriptor().Fields().ByName("x"); xf != nil && vm.Has(xf) {
			x = int32(vm.Get(xf).Int())
		}
		if yf := vm.Descriptor().Fields().ByName("y"); yf != nil && vm.Has(yf) {
			y = int32(vm.Get(yf).Int())
		}
		if zf := vm.Descriptor().Fields().ByName("z"); zf != nil && vm.Has(zf) {
			z = int32(vm.Get(zf).Int())
		}
		if x == 0 && y == 0 && z == 0 {
			return 0, 0, 0, false
		}
		return x, y, z, true
	}
	if x, y, z, ok := readVec(first, "pos"); ok {
		pos, hasPos = ScenePos{X: x, Y: y, Z: z}, true
	}
	if x, y, z, ok := readVec(first, "rot"); ok {
		rot, hasRot = SceneRot{X: x, Y: y, Z: z}, true
	}
	if dlf := first.Descriptor().Fields().ByName("dataLst"); dlf != nil && dlf.IsList() {
		dl := first.Get(dlf).List()
		for i := dl.Len() - 1; i >= 0; i-- {
			frame, ok := dl.Get(i).Message().(*dynamicpb.Message)
			if !ok || frame == nil {
				continue
			}
			if !hasPos {
				if x, y, z, ok := readVec(frame, "pos"); ok {
					pos, hasPos = ScenePos{X: x, Y: y, Z: z}, true
				}
			}
			if !hasRot {
				if x, y, z, ok := readVec(frame, "rot"); ok {
					rot, hasRot = SceneRot{X: x, Y: y, Z: z}, true
				}
			}
			if hasPos && hasRot {
				break
			}
		}
	}
	return
}

// buildSceneSyncNoticeBytes 直接使用原生 dynamicpb 组装 1206 PlayerSceneSyncDataNotice，避免高频移动同步的 JSON 往返损耗与精度抖动
//
// buildSceneSyncNoticeBytes encodes a 1206 PlayerSceneSyncDataNotice directly via native dynamicpb without JSON roundtrips
func (e *Engine) buildSceneSyncNoticeBytes(snaps []PeerSnapshot) ([]byte, error) {
	noticeDesc, ok := e.reg.ByMsgID[1206]
	if !ok {
		return nil, fmt.Errorf("missing descriptor for 1206")
	}
	notice := dynamicpb.NewMessage(noticeDesc)
	if sf := noticeDesc.Fields().ByName("status"); sf != nil {
		notice.Set(sf, protoreflect.ValueOfEnum(1))
	}
	df := noticeDesc.Fields().ByName("data")
	if df == nil || !df.IsList() {
		return proto.Marshal(notice)
	}
	dataList := notice.Mutable(df).List()
	entryDesc := df.Message()
	pidField := entryDesc.Fields().ByName("player_id")
	recListField := entryDesc.Fields().ByName("data")
	for _, snap := range snaps {
		if snap.PlayerID == 0 || snap.Record == nil {
			continue
		}
		entry := dynamicpb.NewMessage(entryDesc)
		if pidField != nil {
			entry.Set(pidField, protoreflect.ValueOfUint32(snap.PlayerID))
		}
		if recListField != nil && recListField.IsList() {
			entry.Mutable(recListField).List().Append(protoreflect.ValueOfMessage(snap.Record))
		}
		dataList.Append(protoreflect.ValueOfMessage(entry))
	}
	return proto.Marshal(notice)
}

func (e *Engine) buildSceneSyncNoticeBatch(byPID map[uint32][]*dynamicpb.Message, excludePID uint32) ([]byte, bool) {
	return e.buildSceneSyncNoticeBatchOrdered(byPID, excludePID, nil)
}

// buildSceneSyncNoticeBatchOrdered 按给定玩家顺序组装 1206，order 为 nil 时保持遍历 byPID 的旧行为
// 裁剪路径传入已按距离排序的 order，条目编码在筛选之后发生，裁剪掉的同学不会被 dynamicpb 编码
// 裁剪后 order 为空时 count 保持 0 并返回 false，调用方不会发出空 1206
//
// buildSceneSyncNoticeBatchOrdered assembles 1206 in the given player order, keeping the legacy byPID walk when order is nil
// The culling path passes a distance-sorted order, so encoding happens after filtering and culled peers never reach dynamicpb
// When order is empty after culling, count stays 0 and the function returns false, so callers never send an empty 1206
func (e *Engine) buildSceneSyncNoticeBatchOrdered(byPID map[uint32][]*dynamicpb.Message, excludePID uint32, order []uint32) ([]byte, bool) {
	noticeDesc, ok := e.reg.ByMsgID[1206]
	if !ok {
		return nil, false
	}
	notice := dynamicpb.NewMessage(noticeDesc)
	if sf := noticeDesc.Fields().ByName("status"); sf != nil {
		notice.Set(sf, protoreflect.ValueOfEnum(1))
	}
	df := noticeDesc.Fields().ByName("data")
	if df == nil || !df.IsList() {
		return nil, false
	}
	dataList := notice.Mutable(df).List()
	entryDesc := df.Message()
	pidField := entryDesc.Fields().ByName("player_id")
	recListField := entryDesc.Fields().ByName("data")
	count := 0
	pids := order
	if pids == nil {
		pids = make([]uint32, 0, len(byPID))
		for pid := range byPID {
			pids = append(pids, pid)
		}
	}
	for _, pid := range pids {
		recs := byPID[pid]
		if pid == 0 || pid == excludePID || len(recs) == 0 {
			continue
		}
		entry := dynamicpb.NewMessage(entryDesc)
		if pidField != nil {
			entry.Set(pidField, protoreflect.ValueOfUint32(pid))
		}
		if recListField != nil && recListField.IsList() {
			rl := entry.Mutable(recListField).List()
			for _, rec := range recs {
				if rec != nil {
					rl.Append(protoreflect.ValueOfMessage(rec))
				}
			}
		}
		dataList.Append(protoreflect.ValueOfMessage(entry))
		count++
	}
	if count == 0 {
		return nil, false
	}
	raw, err := proto.Marshal(notice)
	if err != nil {
		return nil, false
	}
	return raw, true
}

func (e *Engine) handlePlayerSceneRecord(sess *netx.Session, pkt netx.Packet) {
	e.metrics.recv1203.Add(1)
	// 1203 PlayerSceneRecordReq 为单向同步包，服务端不回发 1204
	//
	// 1203 PlayerSceneRecordReq is fire-and-forget, so the server sends no 1204 reply
	_, msg, _, err := e.reg.DecodeBody(1203, 0, pkt.Payload)
	if err != nil || msg == nil {
		return
	}
	dataField := msg.Descriptor().Fields().ByName("data")
	if dataField == nil || !msg.Has(dataField) {
		return
	}
	rec, ok := msg.Get(dataField).Message().(*dynamicpb.Message)
	if !ok || rec == nil {
		return
	}

	// 钳制移动同步帧中的 ping 字段，避免高 RTT 发送者把接收端回放缓冲放大到 1~2 秒
	// 兼容字符串、64 位与 32 位整数三种编码，仅在超过 100 时写回 100
	//
	// Clamp the ping field of the movement sync frame so a high-RTT sender cannot inflate the receiver replay buffer to 1-2 seconds
	// Accept string, 64-bit integer, and 32-bit integer encodings, writing back 100 only when the value exceeds 100
	if pingField := rec.Descriptor().Fields().ByName("ping"); pingField != nil && !pingField.IsList() && !pingField.IsMap() {
		switch pingField.Kind() {
		case protoreflect.StringKind:
			if v, err := strconv.Atoi(rec.Get(pingField).String()); err == nil && v > 100 {
				rec.Set(pingField, protoreflect.ValueOfString("100"))
			}
		case protoreflect.Int64Kind:
			if rec.Get(pingField).Int() > 100 {
				rec.Set(pingField, protoreflect.ValueOfInt64(100))
			}
		case protoreflect.Int32Kind:
			if rec.Get(pingField).Int() > 100 {
				rec.Set(pingField, protoreflect.ValueOfInt32(100))
			}
		}
	}

	if e.scenes.IsSyncSuppressed(sess.ID()) {
		return
	}

	pos, hasPos, rot, hasRot, charID := extractRecorderTransform(rec)
	e.scenes.UpdateLiveState(sess.ID(), pos, hasPos, rot, hasRot, charID, rec)

	sceneID, channelID := sess.Location()
	pid, _ := sess.PlayerInfo()
	e.scenes.EnqueueSyncRecord(sceneID, channelID, pid, sess.ID(), rec)
}

func (e *Engine) handleChangeChatChannel(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	ch := uint32(1)
	if v, ok := req["channel_id"].(float64); ok && v > 0 {
		ch = uint32(v)
	}
	e.chatMu.Lock()
	e.chatChannelByS[sess.ID()] = ch
	recent := append([]map[string]any(nil), e.roomChatHist[ch]...)
	e.chatMu.Unlock()

	_ = sess.SendJSON(1931, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"channel_id": ch,
	})
	if len(recent) > 0 {
		_ = sess.SendJSON(1938, 0, map[string]any{
			"status": "StatusCode_OK",
			"type":   "ChatChannel_ChatRoom",
			"msg":    recent,
		})
	}
}

func privateChatKey(a, b uint32) string {
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("%d:%d", a, b)
}

func appendChatHistory(slice []map[string]any, msg map[string]any) []map[string]any {
	slice = append(slice, msg)
	if len(slice) > 50 {
		slice = slice[len(slice)-50:]
	}
	return slice
}

func (e *Engine) handleSendChatMsg(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	text, _ := req["text"].(string)
	if text == "" {
		text, _ = req["content"].(string)
	}
	expr := readUint32Field(req, "expression")
	chType, _ := req["type"].(string)
	if chType == "" {
		chType = "ChatChannel_Default"
	}
	targetPID := readUint32Field(req, "playerId")
	pid, name := sess.PlayerInfo()
	if muted, _, err := e.IsMuted(context.Background(), pid); err == nil && muted {
		_ = sess.SendJSON(1934, pkt.Head.PacketID, map[string]any{
			"status": mutedChatFailStatus,
			"text":   text,
		})
		return
	} else if err != nil {
		log.Printf("[game] mute check uid=%d: %v", pid, err)
	}

	_ = sess.SendJSON(1934, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"text":   text,
	})

	prof := e.loadOrCreateProfile(pid, name)
	msgData := map[string]any{
		"playerId":    pid,
		"name":        prof.PlayerName,
		"head":        prof.Head,
		"avatarFrame": uint32(7247),
		"badge":       uint32(5000),
		"sendTime":    strconv.FormatInt(time.Now().UnixMilli(), 10),
	}
	if text != "" {
		msgData["text"] = text
	}
	if expr != 0 {
		msgData["expression"] = expr
	}

	chatNotice := map[string]any{
		"status": "StatusCode_OK",
		"type":   chType,
		"msg":    msgData,
	}

	switch chType {
	case "ChatChannel_Private":
		if targetPID != 0 {
			e.chatMu.Lock()
			pk := privateChatKey(pid, targetPID)
			e.privChatHist[pk] = appendChatHistory(e.privChatHist[pk], msgData)
			e.chatMu.Unlock()
			// 发往内置虚拟好友的私聊不投递给真实会话，而是转交聊天控制台执行并以其名义回发结果
			//
			// A private message to the built-in virtual friend is not delivered to a real session, but handed to the chat console whose replies come back under that name
			if isVirtualFriendPID(targetPID) {
				e.handleChatConsoleCommand(sess, pid, text)
				return
			}
			if targetPID != pid {
				if targetSess, ok := e.getOnlineSession(targetPID); ok && targetSess != nil {
					_ = targetSess.SendJSON(1936, 0, chatNotice)
				}
			}
		}
	case "ChatChannel_ChatRoom":
		e.chatMu.Lock()
		chatCh := e.chatChannelByS[sess.ID()]
		if chatCh == 0 {
			chatCh = 1
		}
		e.roomChatHist[chatCh] = appendChatHistory(e.roomChatHist[chatCh], msgData)
		e.chatMu.Unlock()

		e.sessionsMu.RLock()
		recipients := make([]*netx.Session, 0, len(e.onlineByPID))
		for _, s := range e.onlineByPID {
			if s.ID() == sess.ID() {
				continue
			}
			e.chatMu.RLock()
			sc := e.chatChannelByS[s.ID()]
			e.chatMu.RUnlock()
			if sc == 0 {
				sc = 1
			}
			if sc == chatCh {
				recipients = append(recipients, s)
			}
		}
		e.sessionsMu.RUnlock()
		for _, peer := range recipients {
			_ = peer.SendJSON(1936, 0, chatNotice)
		}
	default:
		sceneID, channelID := sess.Location()
		e.chatMu.Lock()
		sk := SceneKey{SceneID: sceneID, ChannelID: channelID}
		e.sceneChatHist[sk] = appendChatHistory(e.sceneChatHist[sk], msgData)
		e.chatMu.Unlock()

		peers := e.scenes.Peers(sceneID, channelID, sess.ID())
		for _, peer := range peers {
			_ = peer.SendJSON(1936, 0, chatNotice)
		}
	}
}

// cancelMultiActionPartners 解散当前玩家所在的多人动作分组，并向同频道广播同伴的 1970 动作取消通知
//
// cancelMultiActionPartners dissolves the player's active multiplayer action group and broadcasts 1970 cancel notices for all partners
func (e *Engine) cancelMultiActionPartners(sess *netx.Session, pid, sceneID, channelID uint32) {
	partners := e.scenes.DissolveMultiActionGroup(pid)
	if len(partners) == 0 {
		return
	}
	clearIDs := make([]uint64, 0, len(partners)+1)
	if sess != nil {
		clearIDs = append(clearIDs, sess.ID())
	}
	peers := e.scenes.Peers(sceneID, channelID, 0)
	for _, partnerPID := range partners {
		partnerName := fmt.Sprintf("Player_%d", partnerPID)
		if ps, ok := e.getOnlineSession(partnerPID); ok && ps != nil {
			clearIDs = append(clearIDs, ps.ID())
			if _, pn := ps.PlayerInfo(); pn != "" {
				partnerName = pn
			}
		}
		cancelNotice := map[string]any{
			"status":         "StatusCode_OK",
			"fromPlayerId":   partnerPID,
			"fromPlayerName": partnerName,
			"actionId":       uint32(0),
		}
		for _, peer := range peers {
			_ = peer.SendJSON(1970, 0, cancelNotice)
		}
	}
	e.scenes.ClearSyncSuppression(clearIDs)
}

func (e *Engine) handleSendAction(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	_ = sess.SendJSON(1968, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})

	pid, name := sess.PlayerInfo()
	actionID := readUint32Field(req, "actionId")
	sceneID, channelID := sess.Location()
	e.cancelMultiActionPartners(sess, pid, sceneID, channelID)

	peers := e.scenes.Peers(sceneID, channelID, 0)
	notice := map[string]any{
		"status":         "StatusCode_OK",
		"fromPlayerId":   pid,
		"fromPlayerName": name,
		"actionId":       actionID,
	}
	for _, peer := range peers {
		_ = peer.SendJSON(1970, 0, notice)
	}
}

func (e *Engine) handleMultipleActionAccept(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	actionID := readUint32Field(req, "actionId")
	fromPID := readUint32Field(req, "fromPlayerId")
	pid, _ := sess.PlayerInfo()

	_ = sess.SendJSON(1978, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})

	sceneID, channelID := sess.Location()
	groupPIDs := []uint32{fromPID, pid}
	e.scenes.SetMultiActionGroup(groupPIDs)

	// 在广播 1980 前清空并短暂屏蔽双方尚未对齐前的在途 1203 位置帧，防止邀请者画面将受邀者拉回旧坐标
	//
	// Purge queued records and briefly suppress in-flight pre-snap 1203 frames before 1980 so the inviter does not snap the invitee back to a stale position
	suppressIDs := []uint64{sess.ID()}
	if fromSess, ok := e.getOnlineSession(fromPID); ok && fromSess != nil {
		suppressIDs = append(suppressIDs, fromSess.ID())
	}
	e.scenes.SuppressSync(suppressIDs, groupPIDs, SceneKey{SceneID: sceneID, ChannelID: channelID}, 600*time.Millisecond)

	peers := e.scenes.Peers(sceneID, channelID, 0)
	completeNotice := map[string]any{
		"status":          "StatusCode_OK",
		"actionId":        actionID,
		"fromPlayerId":    fromPID,
		"actionPlayerIds": groupPIDs,
	}
	for _, peer := range peers {
		_ = peer.SendJSON(1980, 0, completeNotice)
	}
}

func (e *Engine) handlePopEmoji(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	emojiID := readUint32Field(req, "emojiId")
	_ = sess.SendJSON(1912, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})

	pid, _ := sess.PlayerInfo()
	sceneID, channelID := sess.Location()
	// 发送者端在收到 1912 后已触发本地表情动画，1910 仅广播给同频道其他玩家避免重复弹出两次
	//
	// The sender plays the emoji locally on 1912; broadcast 1910 only to other peers in the channel to avoid double playback
	peers := e.scenes.Peers(sceneID, channelID, sess.ID())
	notice := map[string]any{
		"status":       "StatusCode_OK",
		"fromPlayerId": pid,
		"emojiId":      emojiID,
	}
	for _, peer := range peers {
		_ = peer.SendJSON(1910, 0, notice)
	}
}

// issueClientLogToken 为每次登录签发随机日志服令牌并覆盖该玩家的旧令牌
// 令牌仅存于当前进程内存，服务端重启后客户端需重新走 1003 获取新令牌
//
// issueClientLogToken issues a fresh random log-server token on each login, replacing the previous token for the player
// Tokens live only in process memory, so clients must fetch a new one through 1003 after a server restart
func (e *Engine) issueClientLogToken(pid uint32) string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("example-log-token-%d-%d", pid, time.Now().UnixNano())
	}
	token := hex.EncodeToString(b)
	e.logTokenMu.Lock()
	if e.logTokensByPID == nil {
		e.logTokensByPID = make(map[uint32]string)
	}
	e.logTokensByPID[pid] = token
	e.logTokenMu.Unlock()
	return token
}

// validateClientLogToken 校验 2201 上报的日志服令牌是否等于该玩家最近一次登录签发的令牌
// pid 为零或令牌为空时一律拒绝，避免未认证连接或空令牌通过校验
//
// validateClientLogToken checks that the 2201 token matches the latest token issued to that player on login
// A zero pid or empty token is always rejected so unauthenticated sessions or empty tokens cannot pass
func (e *Engine) validateClientLogToken(pid uint32, token string) bool {
	if pid == 0 || token == "" {
		return false
	}
	e.logTokenMu.RLock()
	want, ok := e.logTokensByPID[pid]
	e.logTokenMu.RUnlock()
	return ok && subtle.ConstantTimeCompare([]byte(want), []byte(token)) == 1
}

func (e *Engine) handleClientLogAuth(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	token, _ := req["log_server_token"].(string)
	status := "StatusCode_INVALID_TOKEN"
	if e.validateClientLogToken(pid, token) {
		status = "StatusCode_OK"
	} else {
		log.Printf("[game] !! sess=%d pid=%d ClientLogAuth rejected invalid token", sess.ID(), pid)
	}
	_ = sess.SendJSON(2202, pkt.Head.PacketID, map[string]any{"status": status})
}

func (e *Engine) handleSetArchiveInfo(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	key, _ := req["key"].(string)
	val, _ := req["value"].(string)
	if e.store != nil && pid != 0 && key != "" {
		_ = e.store.SetArchiveKV(context.Background(), pid, "archive", key, val)
	}
	_ = sess.SendJSON(1212, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"key":    key,
		"value":  val,
	})
}

func (e *Engine) handleGetArchiveInfo(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	key, _ := req["key"].(string)
	val := ""
	if e.store != nil && pid != 0 && key != "" {
		if v, err := e.store.GetArchiveKV(context.Background(), pid, "archive", key); err == nil {
			val = v
		}
	}
	// 默认跳过祈愿树与图文引导教学弹窗，避免每次重复弹出
	//
	// Suppress repeated blessing-tree and picture tutorial popups by default when not yet saved
	if val == "" {
		switch {
		case key == "BlessingTreeTutotal" || strings.Contains(key, "Tutorial") || strings.Contains(key, "Tutotal"):
			val = "1"
		case strings.HasPrefix(key, "引导图片_") || strings.Contains(key, "引导"):
			val = "已显示"
		}
	}
	_ = sess.SendJSON(1214, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"key":    key,
		"value":  val,
	})
}

func (e *Engine) handleChangeNickName(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, name := sess.PlayerInfo()
	nameChanged := false
	if newName, ok := req["nickName"].(string); ok && newName != "" {
		nameChanged = newName != name
		name = newName
	}
	profile := e.loadOrCreateProfile(pid, name)
	profile.PlayerName = name
	birthdayChanged := false
	if birthday, ok := req["birthday"].(string); ok && birthday != "" {
		birthdayChanged = birthday != profile.Birthday
		profile.Birthday = birthday
	}
	sess.BindPlayer(pid, name)
	if e.store != nil {
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	_ = sess.SendJSON(1512, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"nickName": name,
	})
	if nameChanged {
		e.broadcastScenePlayerUpdate(sess, "SceneActionType_UPDATE_NICKNAME")
	}
	if birthdayChanged {
		e.broadcastScenePlayerUpdate(sess, "SceneActionType_Birthday_Update")
	}
}

func (e *Engine) handleChangeSign(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, name := sess.PlayerInfo()
	sign, _ := req["sign"].(string)
	profile := e.loadOrCreateProfile(pid, name)
	profile.Sign = sign
	if e.store != nil {
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	_ = sess.SendJSON(1514, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"sign":   sign,
	})
}

func (e *Engine) handleChangeHead(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, name := sess.PlayerInfo()
	head := uint32(9001)
	if v, ok := req["head"].(float64); ok && v > 0 {
		head = uint32(v)
	}
	profile := e.loadOrCreateProfile(pid, name)
	profile.Head = head
	if e.store != nil {
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	_ = sess.SendJSON(1516, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"head":   head,
	})
}

func (e *Engine) handleChangePlayerSex(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, name := sess.PlayerInfo()
	sex := parseSexEnum(req["sex"])
	profile := e.loadOrCreateProfile(pid, name)
	profile.Sex = sex
	if e.store != nil {
		_ = e.store.SavePlayer(context.Background(), profile)
	}
	_ = sess.SendJSON(1522, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"sex":    sexEnumName(sex),
	})
}

func (e *Engine) handleTutorial(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()
	if e.store != nil && pid != 0 {
		tid := fmt.Sprintf("%v", req["tutorial_id"])
		tname, _ := req["tutorial_name"].(string)
		if tid != "" && tid != "<nil>" {
			_ = e.store.SetArchiveKV(context.Background(), pid, "tutorial", tid, tname)
		}
	}
	_ = sess.SendJSON(1590, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

func (e *Engine) handleUpdateCharacterAppearance(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	_ = sess.SendJSON(1672, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"charId":     req["charId"],
		"appearance": req["appearance"],
	})
	if appearance := characterAppearanceForNotice(req["appearance"]); appearance != nil {
		_ = sess.SendJSON(1674, 0, map[string]any{
			"status":     "StatusCode_OK",
			"appearance": appearance,
		})
	}
}

// notifyPlayerLevelExp 在 1006 之后下发 1520，level 与 exp 使用档案中的新绝对值
// 纪念模式登录会把等级抬到上限，该通知让已加载的玩家模型同步最终等级经验
//
// notifyPlayerLevelExp pushes 1520 right after 1006 with the absolute level and exp from the persisted profile
// Memorial mode raises the level to the cap at login, so the notice syncs the final level and exp into the loaded player model
func (e *Engine) notifyPlayerLevelExp(sess *netx.Session, profile *store.PlayerProfile) {
	if sess == nil || profile == nil {
		return
	}
	_ = sess.SendJSON(1520, 0, map[string]any{
		"status": "StatusCode_OK",
		"level":  profile.Level,
		"exp":    profile.Exp,
	})
}

// sceneTimeSyncInterval 是周期性 1208 对时的间隔
// 客户端进场后按 Tod_Diurnal_Cycle 倍速本地推进时段，只有 1208 的 TOD 分支能把它重新拉回服务端时间
//
// sceneTimeSyncInterval is how often the 1208 time-of-day sync fires
// After entering a scene the client advances its time of day locally by the Tod_Diurnal_Cycle factor, and only the 1208 TOD branch pulls it back to server time
const sceneTimeSyncInterval = 30 * time.Second

// buildSceneTimeSyncNotice 构造单帧 1208 的 TOD 对时载荷
// player_id 必须是接收者之外的同频道玩家，客户端只在该编号与本人不同时才处理 TOD 分支
//
// buildSceneTimeSyncNotice builds one 1208 time-of-day frame
// player_id has to be a same-channel player other than the recipient, since the client only handles the TOD branch when that id differs from itself
func buildSceneTimeSyncNotice(witnessPID, todTime uint32) map[string]any {
	return map[string]any{
		"status": "StatusCode_OK",
		"data": []map[string]any{
			{
				"player_id": witnessPID,
				"serverData": []map[string]any{
					{
						"action_type": "SceneActionType_TOD_UPDATE",
						"tod_time":    todTime,
					},
				},
			},
		},
	}
}

// broadcastSceneTimeSync 按场景频道向同频道会话推送 1208 的 TOD 对时帧
// 客户端在 data.player_id 等于本人时会跳过整条分支，因此每帧都填一个同频道的其他玩家编号
//
// broadcastSceneTimeSync pushes 1208 time-of-day frames to sessions sharing one scene channel
// The client skips the whole branch when data.player_id matches the local player, so every frame carries another peer's id
func (e *Engine) broadcastSceneTimeSync() {
	todTime := sceneTimeOfDaySeconds(time.Now())
	type sceneKey struct {
		sceneID   uint32
		channelID uint32
	}
	groups := make(map[sceneKey][]*netx.Session)
	for _, player := range e.OnlinePlayers() {
		sess, online := e.getOnlineSession(player.PlayerID)
		if !online {
			continue
		}
		sceneID, channelID := sess.Location()
		key := sceneKey{sceneID: sceneID, channelID: channelID}
		groups[key] = append(groups[key], sess)
	}
	for _, peers := range groups {
		// 单独一人时没有可比对的旁证编号，客户端也会跳过整条分支
		//
		// A lone player has no other id to act as witness, and the client would skip the branch anyway
		if len(peers) < 2 {
			continue
		}
		for i, peer := range peers {
			witnessPID, _ := peers[(i+1)%len(peers)].PlayerInfo()
			if witnessPID == 0 {
				continue
			}
			_ = peer.SendJSON(1208, 0, buildSceneTimeSyncNotice(witnessPID, todTime))
		}
	}
}

// timeSyncInterval 是周期性重推 1352 的间隔
// 客户端拿到 server_real_time 后按本地帧推进时钟，长时间运行会与其它客户端逐渐偏离
//
// timeSyncInterval is how often 1352 is re-pushed
// Clients advance the clock from their own frame time after receiving server_real_time, so long sessions drift apart
const timeSyncInterval = 20 * time.Second

// broadcastTimeSync 向全部在线会话重推 1352，携带当前毫秒级服务器时间与秒级偏差
// 与登录阶段的 notifyPlayerTimeOffset 使用同一份载荷结构，使客户端按同一条路径重新对齐
//
// broadcastTimeSync re-pushes 1352 to every online session with the current millisecond server time and second-level offset
// It shares the payload shape of the login-time notifyPlayerTimeOffset so clients realign through the same path
func (e *Engine) broadcastTimeSync() {
	now := time.Now().UnixMilli()
	for _, player := range e.OnlinePlayers() {
		sess, online := e.getOnlineSession(player.PlayerID)
		if !online {
			continue
		}
		_ = sess.SendJSON(1352, 0, map[string]any{
			"status":             "StatusCode_OK",
			"player_time_offset": int64(0),
			"server_real_time":   now,
		})
	}
}

// notifyPlayerTimeOffset 在登录阶段下发 1352，携带毫秒级服务器时间与秒级偏差
// 偏差按服务器领先为正计算，同机服务取零值时 proto3 会省略该字段而客户端按默认零处理
//
// notifyPlayerTimeOffset pushes 1352 during login with millisecond server time and a second-level offset
// The offset is positive when the server leads, and a zero offset on a co-located server is omitted by proto3 while the client defaults to zero
func (e *Engine) notifyPlayerTimeOffset(sess *netx.Session) {
	if sess == nil {
		return
	}
	_ = sess.SendJSON(1352, 0, map[string]any{
		"status":             "StatusCode_OK",
		"player_time_offset": int64(0),
		"server_real_time":   time.Now().UnixMilli(),
	})
}

// characterAppearanceForNotice 把外观请求转换为 1674 的补丁式载荷，零值槽位被跳过
// 客户端把非零值覆盖到对应槽位，因此全零请求返回 nil，不产生空通知
//
// characterAppearanceForNotice converts an appearance request into the patch-style payload for 1674 and skips zero slots
// The client overwrites only nonzero slots, so an all-zero request returns nil and emits no empty notice
func characterAppearanceForNotice(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return nil
	}
	fields := []string{
		"badge", "umbrellaId", "insectNetInstanceId", "loggingAxeInstanceId",
		"waterBottleInstanceId", "miningHammerInstanceId", "collectionGlovesInstanceId",
		"fishingRodInstanceId", "vehicleInstanceId", "shovelInstanceId",
	}
	out := make(map[string]any, len(fields))
	for _, name := range fields {
		if id := readUint32Field(m, name); id != 0 {
			out[name] = id
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (e *Engine) handleUpdatePlayerAppearance(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	_ = sess.SendJSON(2632, pkt.Head.PacketID, map[string]any{
		"status":     "StatusCode_OK",
		"appearance": req["appearance"],
	})
}

func sexEnumName(sex uint32) string {
	switch sex {
	case 1:
		return "ESexType_Male"
	case 2:
		return "ESexType_Female"
	default:
		return "ESexType_None"
	}
}

func parseSexEnum(v any) uint32 {
	switch x := v.(type) {
	case string:
		switch x {
		case "ESexType_Male":
			return 1
		case "ESexType_Female":
			return 2
		default:
			return 0
		}
	case float64:
		return uint32(x)
	default:
		return 0
	}
}
