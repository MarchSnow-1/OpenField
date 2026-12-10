// 本文件维护 TCP 网关就绪提示的四语文案，语言由 main 在启动时按 console.language 设置
// 只有监听成功那一行面向服主，会话与协议解析错误仍由 server.go、session.go 直接用英文输出
// 未设置或未识别的取值回落到 en-US，与配置和控制台的语言回落规则一致
//
// This file keeps the four-language readiness notice of the TCP gateway, with the language set from console.language by main at startup
// Only the successful-listening line is operator-facing, while session and protocol errors stay in plain English inside server.go and session.go
// An unset or unsupported value falls back to en-US, matching the fallback rule of configuration and console
package netx

import (
	"fmt"
	"sync/atomic"

	"openfield/internal/i18n"
)

// zhHansMessages 是 TCP 就绪提示的简体中文文案
//
// zhHansMessages holds the Simplified Chinese readiness notice of the TCP gateway
var zhHansMessages = map[string]string{
	"listening": `[%s] TCP 服务正在监听 %s`,
}

// enUSMessages 是 TCP 就绪提示的英文文案，键集与 zhHansMessages 一致
//
// enUSMessages holds the English readiness notice of the TCP gateway, with a key set identical to zhHansMessages
var enUSMessages = map[string]string{
	"listening": `[%s] TCP server listening on %s`,
}

// zhHantMessages 是 TCP 就绪提示的繁体中文文案，键集与 zhHansMessages 一致
//
// zhHantMessages holds the Traditional Chinese readiness notice of the TCP gateway, with a key set identical to zhHansMessages
var zhHantMessages = map[string]string{
	"listening": `[%s] TCP 伺服器正在監聽 %s`,
}

// jaJPMessages 是 TCP 就绪提示的日语文案，键集与 zhHansMessages 一致
//
// jaJPMessages holds the Japanese readiness notice of the TCP gateway, with a key set identical to zhHansMessages
var jaJPMessages = map[string]string{
	"listening": `[%s] TCP サーバーが %s で待ち受けています`,
}

// languageRuntime 是就绪提示读取的共享运行时语言，main 在启动时注入同一个实例
// 未注入时回落到 en-US，控制台切换语言后下一次渲染会读到新值
//
// languageRuntime is the shared runtime language the readiness notice reads, and main injects the same instance at startup
// Without injection the notice falls back to en-US, and the next render after a console switch reads the new value
var languageRuntime atomic.Pointer[i18n.Runtime]

// SetLanguageRuntime 注入 TCP 就绪提示读取的共享运行时语言，传 nil 时回到 en-US
// main 在读取配置后调用一次，同一进程内的 game-tcp 与 log-tcp 共用同一个实例
//
// SetLanguageRuntime injects the shared runtime language read by the TCP readiness notice, falling back to en-US when it is nil
// main calls it once after loading configuration, and game-tcp and log-tcp share the same instance inside one process
func SetLanguageRuntime(runtime *i18n.Runtime) {
	languageRuntime.Store(runtime)
}

// readyListeningMessage 渲染监听成功提示，标签与监听地址按原样插入
//
// readyListeningMessage renders the successful-listening notice with the tag and address inserted verbatim
func readyListeningMessage(tag, addr string) string {
	return readinessMessage(readyLanguage(), "listening", tag, addr)
}

// readyLanguage 读取共享运行时语言，未注入时回落到 en-US
//
// readyLanguage reads the shared runtime language and falls back to en-US when none was injected
func readyLanguage() i18n.Language {
	if runtime := languageRuntime.Load(); runtime != nil {
		return runtime.Current()
	}
	return i18n.LangEnUS
}

// readinessMessage 按语言渲染一条就绪提示，未识别语言回落到 en-US，键缺失时返回键名便于测试发现漏配
//
// readinessMessage formats one readiness notice for the requested language, falling back to en-US for unsupported values and returning the key itself when missing so tests expose the gap
func readinessMessage(lang i18n.Language, key string, args ...any) string {
	table := enUSMessages
	switch lang {
	case i18n.LangZhHans:
		table = zhHansMessages
	case i18n.LangZhHant:
		table = zhHantMessages
	case i18n.LangJaJP:
		table = jaJPMessages
	}
	if format, ok := table[key]; ok {
		return fmt.Sprintf(format, args...)
	}
	return key
}
