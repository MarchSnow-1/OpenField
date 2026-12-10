// 本文件维护 HTTP Dispatch 与 HTTPS OAuth 就绪提示的四语文案，语言取 console.language
// 只有监听成功的那两行面向服主，证书错误、静态目录创建失败与请求日志仍由 server.go 直接用英文输出
// 未配置或未识别的取值回落到 en-US，与配置和控制台的语言回落规则一致
//
// This file keeps the four-language readiness notices of HTTP Dispatch and HTTPS OAuth, selecting the language from console.language
// Only the two successful-listening lines are operator-facing, while certificate errors, static directory failures, and request logs stay in plain English inside server.go
// An unset or unsupported value falls back to en-US, matching the fallback rule of configuration and console
package dispatch

import (
	"fmt"
	"sync/atomic"

	"openfield/internal/config"
	"openfield/internal/i18n"
)

// zhHansMessages 是 Dispatch 就绪提示的简体中文文案
//
// zhHansMessages holds the Simplified Chinese readiness notices of Dispatch
var zhHansMessages = map[string]string{
	"http_listening":  `[dispatch] HTTP 服务正在监听 %s`,
	"https_listening": `[dispatch] HTTPS OAuth 服务正在监听 %s (cert=%s)`,
}

// enUSMessages 是 Dispatch 就绪提示的英文文案，键集与 zhHansMessages 一致
//
// enUSMessages holds the English readiness notices of Dispatch, with a key set identical to zhHansMessages
var enUSMessages = map[string]string{
	"http_listening":  `[dispatch] HTTP server listening on %s`,
	"https_listening": `[dispatch] HTTPS OAuth server listening on %s (cert=%s)`,
}

// zhHantMessages 是 Dispatch 就绪提示的繁体中文文案，键集与 zhHansMessages 一致
//
// zhHantMessages holds the Traditional Chinese readiness notices of Dispatch, with a key set identical to zhHansMessages
var zhHantMessages = map[string]string{
	"http_listening":  `[dispatch] HTTP 伺服器正在監聽 %s`,
	"https_listening": `[dispatch] HTTPS OAuth 伺服器正在監聽 %s (cert=%s)`,
}

// jaJPMessages 是 Dispatch 就绪提示的日语文案，键集与 zhHansMessages 一致
//
// jaJPMessages holds the Japanese readiness notices of Dispatch, with a key set identical to zhHansMessages
var jaJPMessages = map[string]string{
	"http_listening":  `[dispatch] HTTP サーバーが %s で待ち受けています`,
	"https_listening": `[dispatch] HTTPS OAuth サーバーが %s で待ち受けています (cert=%s)`,
}

// languageRuntime 是就绪提示优先读取的共享运行时语言，main 在启动时注入同一个实例
// 未注入时按配置取值回落，控制台切换语言后下一次渲染会读到新值
//
// languageRuntime is the shared runtime language the readiness notice prefers, and main injects the same instance at startup
// Without injection the notice falls back to the configured value, and the next render after a console switch reads the new value
var languageRuntime atomic.Pointer[i18n.Runtime]

// SetLanguageRuntime 注入就绪提示优先读取的共享运行时语言，传 nil 时回到按配置取值
// main 在读取配置后调用一次，HTTP 与 HTTPS 两条就绪提示共用同一个实例
//
// SetLanguageRuntime injects the shared runtime language preferred by the readiness notices, falling back to the configured value when it is nil
// main calls it once after loading configuration, and the HTTP and HTTPS notices share the same instance
func SetLanguageRuntime(runtime *i18n.Runtime) {
	languageRuntime.Store(runtime)
}

// dispatchLanguage 优先读取共享运行时语言，未注入时按配置取值，配置缺失时回落到 en-US
//
// dispatchLanguage prefers the shared runtime language, falls back to the configured value when none was injected, and uses en-US when configuration is absent
func dispatchLanguage(cfg *config.Config) i18n.Language {
	if runtime := languageRuntime.Load(); runtime != nil {
		return runtime.Current()
	}
	if cfg == nil {
		return i18n.LangEnUS
	}
	return i18n.ResolveLanguage(cfg.Console.Language)
}

// dispatchMessage 按语言渲染一条就绪提示，未识别语言回落到 en-US，键缺失时返回键名便于测试发现漏配
//
// dispatchMessage formats one readiness notice for the requested language, falling back to en-US for unsupported values and returning the key itself when missing so tests expose the gap
func dispatchMessage(lang i18n.Language, key string, args ...any) string {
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
