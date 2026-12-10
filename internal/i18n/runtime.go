// 本文件提供进程内共享的运行时语言状态，控制台切换语言后其他模块在下一次渲染时立即读到新值
// 读取与写入由读写锁保护，启动期与关服期的并发访问不会产生数据竞争
//
// This file provides the process-wide runtime language state, so other modules read a new value on their next render right after the console switches language
// Reads and writes are guarded by an RWMutex, so concurrent access during startup and shutdown does not race
package i18n

import "sync"

// Runtime 保存进程内运行时语言，调用方应使用 NewRuntime 构造而不是直接声明零值
//
// Runtime holds the process-wide runtime language, and callers should construct it with NewRuntime instead of declaring a zero value
type Runtime struct {
	mu   sync.RWMutex
	lang Language
}

// NewRuntime 按配置值或命令参数创建运行时语言状态，空值与未支持值回落到 en-US
//
// NewRuntime creates the runtime language state from a configuration value or command argument, falling back to en-US for empty or unsupported values
func NewRuntime(raw string) *Runtime {
	return &Runtime{lang: ResolveLanguage(raw)}
}

// Current 返回当前语言，供每次渲染日志或提示时读取最新值
//
// Current returns the current language for every log or notice render to read the latest value
func (r *Runtime) Current() Language {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lang
}

// Set 写入已经归一化的语言，控制台语言命令在内存状态更新后调用
//
// Set stores an already normalized language, called by the console language command after updating its in-memory state
func (r *Runtime) Set(lang Language) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lang = lang
}
