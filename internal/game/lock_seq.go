// 本文件提供玩家维度的分片锁表与重连幂等去重器，分别用于约束同一玩家的并发抽卡写操作和识别重连重放包
// 分片锁按 pid 低 6 位索引以控制锁粒度，成对加锁固定按分片序号升序获取以避免跨玩家死锁
// 去重窗口保留最近 100 个客户端 seq_id，与客户端重连重放缓存上限保持一致
//
// This file provides a per-player sharded lock table and a reconnect idempotency deduper
// Sharded locks are indexed by the low 6 bits of pid to bound lock granularity, and paired locks are always acquired in ascending shard order to avoid cross-player deadlocks
// The dedup window keeps the most recent 100 client seq_id values, matching the client reconnect resend cache limit
package game

import "sync"

// SeqDedupWindowSize 是重连去重窗口大小，与客户端 MAX_CLIENT_RESEND_NUM 的 100 条上限一致
//
// SeqDedupWindowSize is the reconnect dedup window size, matching the client MAX_CLIENT_RESEND_NUM limit of 100
const SeqDedupWindowSize = 100

// PlayerLockTable 是 64 分片玩家锁表，同一玩家的操作共用同一把锁，不同玩家按分片并发
//
// PlayerLockTable is a 64-shard per-player lock table where one player shares one lock and distinct players proceed concurrently by shard
type PlayerLockTable struct {
	shards [64]sync.Mutex
}

// NewPlayerLockTable 创建一把零值的 64 分片玩家锁表
//
// NewPlayerLockTable creates a zero-valued 64-shard player lock table
func NewPlayerLockTable() *PlayerLockTable {
	return &PlayerLockTable{}
}

// Lock 锁住 pid 所在的分片
//
// Lock locks the shard that pid maps to
func (t *PlayerLockTable) Lock(pid uint32) {
	t.shards[pid&63].Lock()
}

// Unlock 释放 pid 所在的分片
//
// Unlock releases the shard that pid maps to
func (t *PlayerLockTable) Unlock(pid uint32) {
	t.shards[pid&63].Unlock()
}

// LockPair 按分片序号升序锁住两名玩家，sa 与 sb 相等时只加锁一次
// 固定顺序获取避免两个协程以相反顺序请求同一对分片造成互相等待
//
// LockPair locks two players in ascending shard order and locks only once when sa equals sb
// The fixed order prevents two goroutines requesting the same pair in reverse order from waiting on each other
func (t *PlayerLockTable) LockPair(a, b uint32) {
	sa, sb := a&63, b&63
	if sa == sb {
		t.shards[sa].Lock()
		return
	}
	if sa < sb {
		t.shards[sa].Lock()
		t.shards[sb].Lock()
		return
	}
	t.shards[sb].Lock()
	t.shards[sa].Lock()
}

// UnlockPair 按加锁的逆序释放两名玩家的分片，sa 与 sb 相等时只解锁一次
//
// UnlockPair releases two player shards in reverse acquisition order and unlocks only once when sa equals sb
func (t *PlayerLockTable) UnlockPair(a, b uint32) {
	sa, sb := a&63, b&63
	if sa == sb {
		t.shards[sa].Unlock()
		return
	}
	if sa < sb {
		t.shards[sb].Unlock()
		t.shards[sa].Unlock()
		return
	}
	t.shards[sa].Unlock()
	t.shards[sb].Unlock()
}

// lockPlayer 锁住当前玩家的默认分片，供抽卡关键区使用
// 锁实际取自 Engine.playerLocks，使同一引擎实例内所有玩家关键区共用一张锁表
//
// lockPlayer locks the current player's default shard for gacha critical sections
// The lock comes from Engine.playerLocks so all critical sections in one engine instance share one table
func (e *Engine) lockPlayer(pid uint32) {
	if e.playerLocks != nil {
		e.playerLocks.Lock(pid)
	}
}

// unlockPlayer 释放当前玩家的默认分片，供抽卡关键区使用
// 与 lockPlayer 配对，从同一引擎实例的锁表取锁
//
// unlockPlayer releases the current player's default shard for gacha critical sections
// It pairs with lockPlayer and uses the lock table of the same engine instance
func (e *Engine) unlockPlayer(pid uint32) {
	if e.playerLocks != nil {
		e.playerLocks.Unlock(pid)
	}
}

// playerSeqWindow 维护单个玩家的去重窗口、最大客户端与服务端 seq 以及环形淘汰位置
//
// playerSeqWindow maintains one player's dedup window, highest client and server seq, and the ring eviction cursor
type playerSeqWindow struct {
	lastClientSeq uint32
	lastServerSeq uint32
	hasSession    bool
	seen          map[uint32]struct{}
	ring          [SeqDedupWindowSize]uint32
	pos           int
}

// SeqDeduper 按玩家维度保存重连去重窗口，并用 mu 保护并发访问
//
// SeqDeduper holds reconnect dedup windows per player and guards concurrent access with mu
type SeqDeduper struct {
	mu    sync.Mutex
	byPID map[uint32]*playerSeqWindow
}

// CheckAndMark 判断 seqID 是否为重复包并在首次出现时登记
// pid 或 seqID 为零时返回 false 表示不参与去重，已在窗口内返回 true 表示重复包
// 窗口满时淘汰 ring[pos] 处最旧的值并写入新 seqID，最后更新 lastClientSeq
// 登记非零 seqID 时一并标记该玩家在当前进程内存在会话记录
//
// CheckAndMark reports whether seqID is a duplicate and marks it on first sight
// A zero pid or seqID returns false and skips dedup, while a value already in the window returns true as a duplicate
// When the window is full it evicts the oldest value at ring[pos], writes the new seqID, and updates lastClientSeq
// Marking a non-zero seqID also records that the player has a session in the current process
func (d *SeqDeduper) CheckAndMark(pid, seqID uint32) bool {
	if pid == 0 || seqID == 0 {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.byPID == nil {
		d.byPID = make(map[uint32]*playerSeqWindow)
	}
	w := d.byPID[pid]
	if w == nil {
		w = &playerSeqWindow{seen: make(map[uint32]struct{})}
		d.byPID[pid] = w
	}
	if _, ok := w.seen[seqID]; ok {
		return true
	}
	old := w.ring[w.pos]
	if old != 0 {
		delete(w.seen, old)
	}
	w.ring[w.pos] = seqID
	w.pos = (w.pos + 1) % SeqDedupWindowSize
	w.seen[seqID] = struct{}{}
	if seqID > w.lastClientSeq {
		w.lastClientSeq = seqID
	}
	w.hasSession = true
	return false
}

// ClientSeq 返回该玩家已处理的最大客户端 seq，未知玩家返回零
//
// ClientSeq returns the highest processed client seq for a player and returns zero for unknown players
func (d *SeqDeduper) ClientSeq(pid uint32) uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if w := d.byPID[pid]; w != nil {
		return w.lastClientSeq
	}
	return 0
}

// ServerSeq 返回该玩家已发出的最大服务端 seq，未知玩家返回零
//
// ServerSeq returns the highest emitted server seq for a player and returns zero for unknown players
func (d *SeqDeduper) ServerSeq(pid uint32) uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if w := d.byPID[pid]; w != nil {
		return w.lastServerSeq
	}
	return 0
}

// BumpServerSeq 将服务端 seq 推进到 seqID（仅当 seqID 更大）并返回当前值
// 非零 seqID 同样标记该玩家在当前进程内存在会话记录
//
// BumpServerSeq advances the server seq to seqID only when it is larger and returns the current value
// A non-zero seqID also records that the player has a session in the current process
func (d *SeqDeduper) BumpServerSeq(pid uint32, seqID uint32) uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.byPID == nil {
		d.byPID = make(map[uint32]*playerSeqWindow)
	}
	w := d.byPID[pid]
	if w == nil {
		w = &playerSeqWindow{seen: make(map[uint32]struct{})}
		d.byPID[pid] = w
	}
	if seqID > w.lastServerSeq {
		w.lastServerSeq = seqID
	}
	if seqID > 0 {
		w.hasSession = true
	}
	return w.lastServerSeq
}

// Clear 清空指定玩家的去重窗口与序号状态，并在窗口不存在时不创建记录
//
// Clear resets a player's dedup window and seq state without creating a record when none exists
func (d *SeqDeduper) Clear(pid uint32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.byPID, pid)
}

// HasSession 判断该玩家在当前服务端进程内是否已有真实序号记录且未被 Clear 清除
// 服务端重启后去重器为空时返回 false，主动下线或全新登录 Clear 后同样返回 false
//
// HasSession reports whether the player has a real sequence record in the current server process and has not been Cleared
// It returns false after a server restart empties the deduper and also after an explicit offline or fresh login Clear
func (d *SeqDeduper) HasSession(pid uint32) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if w := d.byPID[pid]; w != nil {
		return w.hasSession
	}
	return false
}
