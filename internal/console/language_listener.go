// 本文件提供控制台语言切换后的通知接口，供主程序把运行时语言同步给启动、关服与就绪提示
// 回调在内存语言更新之后、写回配置文件之前触发，写回失败时其他模块仍使用新语言
// 同一把 callbackMu 保护持久化回调与通知回调，注册与读取不会相互覆盖
//
// This file provides the notification hook fired after a console language switch, so the main program can share the runtime language with startup, shutdown, and readiness notices
// The callback runs after the in-memory language changes and before the config write-back, so other modules still use the new language when the write-back fails
// One callbackMu guards both the persistence callback and the notification callback, so registration and reads never overwrite each other
package console

// SetLanguageListener 注册语言切换后的通知回调
// 多次注册时后一次覆盖前一次，传 nil 表示取消通知
//
// SetLanguageListener registers the notification callback fired after a language switch
// A later registration replaces the earlier one, and nil cancels the notification
func (c *Console) SetLanguageListener(fn func(Language)) {
	c.callbackMu.Lock()
	defer c.callbackMu.Unlock()
	c.listenerFunc = fn
}

// languageListener 返回当前注册的通知回调，未注册时返回 nil
//
// languageListener returns the registered notification callback, or nil when none is registered
func (c *Console) languageListener() func(Language) {
	c.callbackMu.RLock()
	defer c.callbackMu.RUnlock()
	return c.listenerFunc
}

// notifyLanguage 在语言状态更新后通知其他模块，没有注册回调时直接返回
//
// notifyLanguage notifies other modules after the language state changes and returns immediately when no callback is registered
func (c *Console) notifyLanguage(lang Language) {
	if fn := c.languageListener(); fn != nil {
		fn(lang)
	}
}

// Language 返回当前会话语言，供主程序在关服等场景读取最新取值
//
// Language returns the current session language so the main program can read the latest value at shutdown and similar points
func (c *Console) Language() Language {
	return c.lang.current()
}
