// 本文件验证异步日志的截断、不丢、满队列阻塞、并发安全与慢写计数
// This file verifies truncation, no-loss, full-queue blocking, concurrency safety, and slow-write counting of the asynchronous logger
package asynclog

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// lockedBuffer 用互斥锁保护并发写入的测试 sink
// lockedBuffer is a test sink that guards concurrent writes with a mutex
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// slowSink 每次写入都休眠，用于触发慢写计数
// slowSink sleeps on every write to trigger the slow-write counter
type slowSink struct {
	delay time.Duration
	buf   lockedBuffer
}

func (s *slowSink) Write(p []byte) (int, error) {
	time.Sleep(s.delay)
	return s.buf.Write(p)
}

func TestTruncateToEntryLimit(t *testing.T) {
	t.Parallel()
	sink := &lockedBuffer{}
	w := New(sink, &bytes.Buffer{}, nil)
	large := []byte(strings.Repeat("A", 4096) + "\n")
	n, err := w.Write(large)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if n != len(large) {
		t.Fatalf("returned n=%d, want len(p)=%d", n, len(large))
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	got := sink.String()
	if len(got) != maxEntryBytes {
		t.Fatalf("on-disk length=%d, want %d", len(got), maxEntryBytes)
	}
	if !strings.Contains(got, "...(truncated original_bytes=4097)") {
		t.Fatalf("missing truncation marker: %q", got[len(got)-80:])
	}
	_, truncated, _, _ := w.Stats()
	if truncated != 1 {
		t.Fatalf("truncated=%d, want 1", truncated)
	}
}

// TestTruncateKeepsUTF8Boundary 验证含中文的长行截断后仍是合法 UTF-8
// TestTruncateKeepsUTF8Boundary verifies that a long line with Chinese text stays valid UTF-8 after truncation
func TestTruncateKeepsUTF8Boundary(t *testing.T) {
	t.Parallel()
	sink := &lockedBuffer{}
	w := New(sink, &bytes.Buffer{}, nil)
	large := []byte(strings.Repeat("邮件标题_引导图片_", 200) + "\n")
	if !utf8.Valid(large) {
		t.Fatal("test input is not valid UTF-8")
	}
	n, err := w.Write(large)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if n != len(large) {
		t.Fatalf("Write returned n=%d, want len(p)=%d", n, len(large))
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	got := []byte(sink.String())
	if !utf8.Valid(got) {
		t.Fatal("truncated output is not valid UTF-8")
	}
	if len(got) > maxEntryBytes {
		t.Fatalf("written length=%d, want at most %d", len(got), maxEntryBytes)
	}
	if !strings.Contains(string(got), "...(truncated original_bytes=") {
		t.Fatal("missing truncation marker")
	}
}

func TestSmallEntryPreserved(t *testing.T) {
	t.Parallel()
	sink := &lockedBuffer{}
	w := New(sink, &bytes.Buffer{}, nil)
	line := "2026/01/01 00:00:00 [openfield] starting\n"
	if _, err := w.Write([]byte(line)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if got := sink.String(); got != line {
		t.Fatalf("got %q, want %q", got, line)
	}
}

func TestConcurrentWritesNoLoss(t *testing.T) {
	t.Parallel()
	sink := &lockedBuffer{}
	w := New(sink, &bytes.Buffer{}, nil)
	const (
		writers = 16
		per     = 200
	)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < per; j++ {
				line := fmt.Sprintf("writer=%d seq=%d\n", id, j)
				if _, err := w.Write([]byte(line)); err != nil {
					t.Errorf("write: %v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	got := sink.String()
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != writers*per {
		t.Fatalf("lines=%d, want %d", len(lines), writers*per)
	}
	seen := make(map[string]bool, len(lines))
	for _, line := range lines {
		if seen[line] {
			t.Fatalf("duplicate line %q", line)
		}
		seen[line] = true
	}
	for i := 0; i < writers; i++ {
		for j := 0; j < per; j++ {
			line := fmt.Sprintf("writer=%d seq=%d", i, j)
			if !seen[line] {
				t.Fatalf("missing line %q", line)
			}
		}
	}
}

// slowStartSink 阻塞首批写入，让队列填满后再放行，验证满队列阻塞不崩溃且不丢日志
// slowStartSink blocks the first writes so the queue fills, then releases them to verify full-queue blocking without panic or loss
type slowStartSink struct {
	buf     lockedBuffer
	release chan struct{}
	started int32
	count   atomic.Int64
}

func (s *slowStartSink) Write(p []byte) (int, error) {
	s.count.Add(1)
	atomic.StoreInt32(&s.started, 1)
	<-s.release
	return s.buf.Write(p)
}

func TestFullQueueBlocksWithoutLoss(t *testing.T) {
	t.Parallel()
	sink := &slowStartSink{release: make(chan struct{})}
	w := New(sink, &bytes.Buffer{}, nil)
	const total = ChannelSize + 512
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			line := fmt.Sprintf("seq=%d\n", i)
			if _, err := w.Write([]byte(line)); err != nil {
				t.Errorf("write: %v", err)
				return
			}
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&sink.started) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if atomic.LoadInt32(&sink.started) == 0 {
		t.Fatal("sink never started")
	}
	// 队列在首批写入被阻塞期间填满，此时生产者会停在满队列上等待
	// The queue fills while the first write is blocked, so the producer waits on the full queue
	for w.Pending() < ChannelSize && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(sink.release)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("producer blocked after sink release")
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	got := sink.buf.String()
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != total {
		t.Fatalf("lines=%d, want %d", len(lines), total)
	}
	for i, line := range lines {
		if want := fmt.Sprintf("seq=%d", i); line != want {
			t.Fatalf("line %d=%q, want %q", i, line, want)
		}
	}
}

func TestSlowWriteCounter(t *testing.T) {
	t.Parallel()
	sink := &slowSink{delay: 60 * time.Millisecond}
	direct := &lockedBuffer{}
	w := New(sink, direct, nil)
	for i := 0; i < 3; i++ {
		if _, err := w.Write([]byte(fmt.Sprintf("slow line %d\n", i))); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	_, _, slowWrites, slowTotal := w.Stats()
	if slowWrites < 2 {
		t.Fatalf("slowWrites=%d, want at least 2", slowWrites)
	}
	if slowTotal < 100*time.Millisecond {
		t.Fatalf("slowTotal=%s, want at least 100ms", slowTotal)
	}
	w.PrintStats()
	if !strings.Contains(direct.String(), "slow_writes=") {
		t.Fatalf("stats line missing slow_writes: %q", direct.String())
	}
}

// TestPrintStatsOnlyOnDelta 验证正常计数下不打印统计行，慢写计数增长后才打印
// TestPrintStatsOnlyOnDelta verifies that no stats line is printed with normal counters and one appears after slow writes grow
func TestPrintStatsOnlyOnDelta(t *testing.T) {
	t.Parallel()
	direct := &lockedBuffer{}
	w := New(&lockedBuffer{}, direct, nil)
	for i := 0; i < 3; i++ {
		line := fmt.Sprintf("normal line %d\n", i)
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	w.PrintStats()
	if got := direct.String(); got != "" {
		t.Fatalf("normal stats produced output: %q", got)
	}
	w.slowWrites.Add(1)
	w.PrintStats()
	if got := direct.String(); !strings.Contains(got, "slow_writes=") {
		t.Fatalf("stats line missing after slow write growth: %q", got)
	}
	direct.buf.Reset()
	w.PrintStats()
	if got := direct.String(); got != "" {
		t.Fatalf("stats line repeated without new delta: %q", got)
	}
}

// TestPrintStatsWhenDebug 验证 debug 标志开启时每周期都打印统计行
// TestPrintStatsWhenDebug verifies that debug mode prints a stats line on every cycle
func TestPrintStatsWhenDebug(t *testing.T) {
	t.Parallel()
	direct := &lockedBuffer{}
	debug := true
	w := New(&lockedBuffer{}, direct, func() bool { return debug })
	w.PrintStats()
	if !strings.Contains(direct.String(), "[asynclog] stats") {
		t.Fatalf("debug stats line missing: %q", direct.String())
	}
}
