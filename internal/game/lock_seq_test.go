// 本文件测试玩家分片锁的并发安全与成对加锁的无死锁性，以及重连去重器的 seq_id 去重和窗口淘汰行为
// 使用 example 通用占位值作为测试数据，可在 -race 下运行验证数据竞争
//
// This file tests the concurrency safety of the sharded player locks, deadlock-free paired locking, and the reconnect deduper's seq_id checks and window eviction
// It uses generic example fixtures and runs under -race to detect data races
package game_test

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openfield/internal/game"
)

// TestPlayerLockTableConcurrentPair 并发执行同分片与交叉分片的成对加锁，验证无死锁且临界区互斥
// 同一分片 (1, 65) 反复加锁，另两组以相反顺序请求 (2, 3) 与 (3, 2)，通过计数器验证临界区串行
//
// TestPlayerLockTableConcurrentPair runs paired locks on the same shard and crossed shards concurrently to verify no deadlock and mutual exclusion
// The same shard pair (1, 65) is locked repeatedly while two groups request (2, 3) and (3, 2) in reverse order, and a counter checks that critical sections serialize
func TestPlayerLockTableConcurrentPair(t *testing.T) {
	t.Parallel()
	table := game.NewPlayerLockTable()
	const workers = 16
	const rounds = 200

	var active int32
	var maxActive int32

	runPair := func(a, b uint32) {
		for i := 0; i < rounds; i++ {
			table.LockPair(a, b)
			cur := atomic.AddInt32(&active, 1)
			for {
				old := atomic.LoadInt32(&maxActive)
				if cur <= old || atomic.CompareAndSwapInt32(&maxActive, old, cur) {
					break
				}
			}
			// 自旋加让出调度来拉宽临界区窗口，避免依赖计时器精度的真实休眠
			//
			// Spin and yield to widen the critical-section window instead of sleeping on timer granularity
			for spin := 0; spin < 200; spin++ {
			}
			runtime.Gosched()
			atomic.AddInt32(&active, -1)
			table.UnlockPair(a, b)
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 2 {
			case 0:
				runPair(1, 65)
			case 1:
				if i%4 == 1 {
					runPair(2, 3)
				} else {
					runPair(3, 2)
				}
			}
		}(i)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("LockPair deadlock or excessive contention")
	}

	if got := atomic.LoadInt32(&maxActive); got < 1 || got > 2 {
		t.Fatalf("critical section overlap out of range: maxActive=%d", got)
	}
}

// TestSeqDeduperZeroSeq 验证 pid 或 seq_id 为零时不参与去重且不影响序号状态
//
// TestSeqDeduperZeroSeq verifies that a zero pid or seq_id skips dedup and leaves seq state untouched
func TestSeqDeduperZeroSeq(t *testing.T) {
	t.Parallel()
	var d game.SeqDeduper
	if d.CheckAndMark(0, 7) {
		t.Fatal("zero pid should not be deduped")
	}
	if d.CheckAndMark(7, 0) {
		t.Fatal("zero seq_id should not be deduped")
	}
	if d.CheckAndMark(7, 0) {
		t.Fatal("repeated zero seq_id should still not be deduped")
	}
	if got := d.ClientSeq(7); got != 0 {
		t.Fatalf("zero seq_id must not advance client seq, got %d", got)
	}
}

// TestSeqDeduperDuplicateAndEviction 验证重复 seq_id 返回 true，超过窗口上限后最早一条被正确淘汰
//
// TestSeqDeduperDuplicateAndEviction verifies that a duplicate seq_id returns true and the oldest entry is evicted once the window is full
func TestSeqDeduperDuplicateAndEviction(t *testing.T) {
	t.Parallel()
	var d game.SeqDeduper
	const pid uint32 = 42

	if d.CheckAndMark(pid, 100) {
		t.Fatal("first seq_id should not be a duplicate")
	}
	if !d.CheckAndMark(pid, 100) {
		t.Fatal("repeated seq_id should be reported as duplicate")
	}
	if got := d.ClientSeq(pid); got != 100 {
		t.Fatalf("client seq should be 100, got %d", got)
	}

	for i := uint32(101); i <= 100+game.SeqDedupWindowSize; i++ {
		if d.CheckAndMark(pid, i) {
			t.Fatalf("fresh seq_id %d should not be duplicate", i)
		}
	}
	if got := d.ClientSeq(pid); got != 100+game.SeqDedupWindowSize {
		t.Fatalf("client seq should track the highest value, got %d", got)
	}

	// 第 100 条之前的 seq=100 已被淘汰，重新发送时应视为新包
	// seq=100 was evicted after the window filled, so resending it is treated as a fresh packet
	if d.CheckAndMark(pid, 100) {
		t.Fatal("evicted seq_id should no longer be a duplicate")
	}
	if !d.CheckAndMark(pid, 100) {
		t.Fatal("seq_id re-added after eviction should now be duplicate")
	}
}

// TestSeqDeduperClearAndServerSeq 验证 Clear 清空窗口，BumpServerSeq 仅推进更大的值
//
// TestSeqDeduperClearAndServerSeq verifies that Clear resets the window and BumpServerSeq advances only on larger values
func TestSeqDeduperClearAndServerSeq(t *testing.T) {
	t.Parallel()
	var d game.SeqDeduper
	const pid uint32 = 9

	if d.CheckAndMark(pid, 55) {
		t.Fatal("first seq_id should not be duplicate")
	}
	if got := d.BumpServerSeq(pid, 80); got != 80 {
		t.Fatalf("server seq should be 80, got %d", got)
	}
	if got := d.BumpServerSeq(pid, 60); got != 80 {
		t.Fatalf("server seq should stay at 80, got %d", got)
	}
	if got := d.ServerSeq(pid); got != 80 {
		t.Fatalf("server seq readback should be 80, got %d", got)
	}

	d.Clear(pid)
	if got := d.ClientSeq(pid); got != 0 {
		t.Fatalf("client seq should reset to zero, got %d", got)
	}
	if got := d.ServerSeq(pid); got != 0 {
		t.Fatalf("server seq should reset to zero, got %d", got)
	}
	if d.CheckAndMark(pid, 55) {
		t.Fatal("seq_id after Clear should not be duplicate")
	}
}

// TestSeqDeduperHasSession 验证会话标记随真实序号登记与清除变化，重启后的空窗口返回 false
//
// TestSeqDeduperHasSession verifies that the session flag follows real sequence registration and clearing, and an empty window after restart returns false
func TestSeqDeduperHasSession(t *testing.T) {
	t.Parallel()
	var d game.SeqDeduper
	const pid uint32 = 77
	if d.HasSession(pid) {
		t.Fatal("empty deduper should have no session")
	}
	if d.CheckAndMark(pid, 0) {
		t.Fatal("zero seq_id should not be deduped")
	}
	if d.HasSession(pid) {
		t.Fatal("zero seq_id should not create a session")
	}
	d.CheckAndMark(pid, 165)
	if !d.HasSession(pid) {
		t.Fatal("a real client seq should create a session")
	}
	d.Clear(pid)
	if d.HasSession(pid) {
		t.Fatal("Clear should remove the session")
	}
	d.BumpServerSeq(pid, 200)
	if !d.HasSession(pid) {
		t.Fatal("a real server seq should create a session")
	}
}

// TestSeqDeduperConcurrent 验证多协程并发登记不同 seq_id 时无数据竞争且计数正确
//
// TestSeqDeduperConcurrent verifies no data races and correct counting when multiple goroutines register distinct seq_id values
func TestSeqDeduperConcurrent(t *testing.T) {
	t.Parallel()
	var d game.SeqDeduper
	const pid uint32 = 11
	const workers = 10
	const perWorker = 50

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				seq := uint32(w*perWorker + i + 1)
				if d.CheckAndMark(pid, seq) {
					t.Errorf("unexpected duplicate for fresh seq_id %s", fmt.Sprint(seq))
				}
			}
		}(w)
	}
	wg.Wait()

	if got := d.ClientSeq(pid); got != workers*perWorker {
		t.Fatalf("client seq should be %d, got %d", workers*perWorker, got)
	}
}

// TestPlayerLockTablesAreIndependent 验证不同锁表实例锁同一 pid 时不互相阻塞，表明锁表不再来自包级全局
// 两个 goroutine 各持有一张表并互相等待对方释放另一张表时，若底层仍是包级全局锁则会死锁
//
// TestPlayerLockTablesAreIndependent verifies that distinct lock tables locking the same pid do not block each other, showing the table is no longer a package global
// Two goroutines each hold one table and wait for the other to release a different table; a package-level global would deadlock this pattern
func TestPlayerLockTablesAreIndependent(t *testing.T) {
	t.Parallel()
	first := game.NewPlayerLockTable()
	second := game.NewPlayerLockTable()
	const pid uint32 = 3

	first.Lock(pid)
	second.Lock(pid)
	done := make(chan struct{})
	go func() {
		first.Unlock(pid)
		second.Unlock(pid)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("distinct lock tables unexpectedly shared a global lock")
	}
}
