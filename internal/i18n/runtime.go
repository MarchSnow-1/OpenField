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

func NewRuntime(raw string) *Runtime {
	return &Runtime{lang: ResolveLanguage(raw)}
}

func (r *Runtime) Current() Language {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lang
}

func (r *Runtime) Set(lang Language) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lang = lang
}
