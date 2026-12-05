// 本包把标准库日志输出接到固定容量的异步队列，把文件 IO 移出调用方临界区
// 入队前按 1 KiB 硬上限截断并保留原始字节数，单次底层写超过 50ms 时原子计数
// 队列满时阻塞等待而不丢弃，关闭时按内部 10 秒上限排空队列
//
// This package connects standard library log output to a bounded asynchronous queue, moving file IO out of caller critical sections
// Each entry is truncated to a 1 KiB hard cap before enqueueing while preserving the original byte count
// A single underlying write taking more than 50ms increments an atomic counter
// A full queue blocks instead of discarding entries, and closing drains the queue with an internal 10-second bound
package asynclog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	phuslu "github.com/phuslu/log"
)

const (
	// ChannelSize 是异步队列容量，按既定参数固定为 32768 条
	// ChannelSize is the asynchronous queue capacity, fixed at 32768 entries by the agreed parameter
	ChannelSize = 32768

	// maxEntryBytes 是单条日志的硬上限，包含截断标记在内共 1 KiB
	// maxEntryBytes is the hard cap of a single entry, including the truncation marker, at 1 KiB in total
	maxEntryBytes = 1024

	// slowWriteThreshold 是底层单次写被视为慢写的耗时阈值
	// slowWriteThreshold is the duration threshold for counting one underlying write as slow
	slowWriteThreshold = 50 * time.Millisecond

	// statsInterval 是服务端输出异步日志统计的周期
	// statsInterval is the interval at which the server prints asynchronous log statistics
	statsInterval = 30 * time.Second

	// flushTimeout 是退出时等待异步队列排空的上限
	// flushTimeout is the upper bound for waiting on the asynchronous queue to drain during shutdown
	flushTimeout = 10 * time.Second

	// pendingWarnRatio 是触发统计输出的队列占用阈值，占容量四分之一
	// pendingWarnRatio is the queue occupancy threshold that triggers a stats line, one quarter of capacity
	pendingWarnRatio = 4
)

// Writer 是标准库 log.SetOutput 的入口，所有日志统一经此进入异步队列
// Writer is the entry point for log.SetOutput, and every log line enters the asynchronous queue through it
type Writer struct {
	async      *phuslu.AsyncWriter
	directSink io.Writer
	debugProbe func() bool
	puts       atomic.Uint64
	completed  atomic.Uint64
	truncated  atomic.Uint64
	slowWrites atomic.Uint64
	slowTotal  atomic.Uint64
	reporting  atomic.Bool
	started    time.Time
	lastSample statsSample
}

// statsSample 保存相邻两次采样用于计算增量，只在 PrintStats 中读写
// statsSample keeps two consecutive samples for delta checks and is only read and written in PrintStats
type statsSample struct {
	truncated  uint64
	slowWrites uint64
}

// timedWriter 记录单次底层写的耗时，只包裹异步写入协程调用的 sink
// timedWriter records the duration of each underlying write and only wraps the sink called by the async writer goroutine
type timedWriter struct {
	w    io.Writer
	puts *atomic.Uint64
	slow *atomic.Uint64
	dur  *atomic.Uint64
}

// New 构造异步日志写入器，sink 为原有输出目标，directSink 用于统计行绕开队列直写，debugProbe 报告是否开启全量调试
// New constructs the asynchronous log writer, with sink as the original output target, directSink for stats lines that bypass the queue, and debugProbe reporting verbose debug mode
func New(sink io.Writer, directSink io.Writer, debugProbe func() bool) *Writer {
	if directSink == nil {
		directSink = os.Stderr
	}
	w := &Writer{directSink: directSink, debugProbe: debugProbe, started: time.Now()}
	timed := &timedWriter{w: sink, puts: &w.completed, slow: &w.slowWrites, dur: &w.slowTotal}
	w.async = &phuslu.AsyncWriter{
		Writer:        phuslu.IOWriter{Writer: timed},
		ChannelSize:   ChannelSize,
		DiscardOnFull: false,
	}
	return w
}

// Write 实现 io.Writer，按原始长度返回写入字节数，截断后把整条日志作为一个条目入队，队列满时阻塞等待
// Write implements io.Writer, reports the original byte count, enqueues one whole line after truncation, and blocks when the queue is full
func (w *Writer) Write(p []byte) (int, error) {
	line := truncate(p)
	w.puts.Add(1)
	if len(p) > maxEntryBytes {
		w.truncated.Add(1)
	}
	_, err := w.async.Write(line)
	return len(p), err
}

// RunStats 周期性调用 PrintStats，调用方持有该协程的生命周期并在退出前停止它
// RunStats calls PrintStats periodically, and the caller owns the goroutine lifetime and stops it before exit
func (w *Writer) RunStats(ctx context.Context) {
	ticker := time.NewTicker(statsInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.PrintStats()
		}
	}
}

// PrintStats 只在相邻采样出现截断或慢写增长、队列占用超过四分之一或 debug 开启时写 directSink，避免绕回队列或在队列满时阻塞写入协程
// PrintStats writes to directSink only when truncation or slow writes grew between samples, queue occupancy exceeds one quarter, or debug is on, avoiding a round trip into the queue or blocking the writer goroutine on a full queue
func (w *Writer) PrintStats() {
	if !w.reporting.CompareAndSwap(false, true) {
		return
	}
	defer w.reporting.Store(false)
	puts, truncated, slowWrites, slowTotal := w.Stats()
	last := w.lastSample
	w.lastSample = statsSample{truncated: truncated, slowWrites: slowWrites}
	pending := w.Pending()
	debug := w.debugProbe != nil && w.debugProbe()
	if !debug && truncated == last.truncated && slowWrites == last.slowWrites && pending < ChannelSize/pendingWarnRatio {
		return
	}
	_, _ = fmt.Fprintf(w.directSink, "[asynclog] stats pending=%d/%d puts=%d truncated=%d slow_writes=%d slow_total_ms=%d uptime=%s\n",
		pending, ChannelSize, puts, truncated, slowWrites, slowTotal.Milliseconds(), time.Since(w.started).Truncate(time.Second))
}

// Stats 返回累计入队、截断与慢写次数，供测试与统计输出读取
// Stats returns cumulative enqueue, truncation, and slow-write counts for tests and statistics output
func (w *Writer) Stats() (puts, truncated, slowWrites uint64, slowTotal time.Duration) {
	return w.puts.Load(), w.truncated.Load(), w.slowWrites.Load(), time.Duration(w.slowTotal.Load())
}

// Pending 返回当前排队等待写出的条目数，等于已入队条目减去已完成写入条目
// Pending returns the number of entries waiting to be written, equal to accepted entries minus completed writes
func (w *Writer) Pending() int {
	return int(w.puts.Load() - w.completed.Load())
}

// Close 关闭队列并按内部 10 秒上限等待已入队条目写完，超时时记录未写完条数并返回错误，不强制丢弃
// Close closes the queue and waits for accepted entries for at most the internal 10-second bound, and on timeout reports the pending count and returns an error without forcing a discard
func (w *Writer) Close() error {
	done := make(chan error, 1)
	go func() { done <- w.async.Close() }()
	timer := time.NewTimer(flushTimeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		_, _ = fmt.Fprintf(w.directSink, "[asynclog] flush timeout pending=%d after=%s\n", w.Pending(), flushTimeout)
		return errors.New("asynclog flush timed out")
	}
}

func (e *timedWriter) Write(p []byte) (int, error) {
	start := time.Now()
	n, err := e.w.Write(p)
	d := time.Since(start)
	if d > slowWriteThreshold {
		e.slow.Add(1)
		e.dur.Add(uint64(d))
	}
	e.puts.Add(1)
	return n, err
}

// truncate 把超过 1 KiB 的内容在上限内按 rune 边界截断并追加带原始字节数的标记，未超限直接返回原切片
// truncate cuts content over 1 KiB at a rune boundary inside the cap and appends a marker carrying the original byte count, returning the original slice when no truncation is needed
func truncate(p []byte) []byte {
	if len(p) <= maxEntryBytes {
		return p
	}
	marker := []byte(fmt.Sprintf("...(truncated original_bytes=%d)", len(p)))
	out := make([]byte, 0, maxEntryBytes)
	cut := maxEntryBytes - len(marker)
	for cut > 0 && !utf8.RuneStart(p[cut]) {
		cut--
	}
	out = append(out, p[:cut]...)
	if !utf8.Valid(out) {
		out = []byte(strings.ToValidUTF8(string(out), ""))
	}
	out = append(out, marker...)
	return out
}

var _ io.Writer = (*Writer)(nil)
