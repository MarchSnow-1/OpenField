// 本文件提供启动期版本更新检查的日志型入口，任何分支只写一条日志且不返回错误
// 版本为 dev 时表示未注入版本号，此时不发起请求，只提示自行检查更新
// 先请求 API 地址，失败时再请求发布页地址，两者都不可用或都失败时才记一条日志，不做重试
// API 与发布页各自使用 DefaultTimeout 创建子超时，API 超时不占用发布页回退的剩余时间
// 两个检查地址由同一仓库常量拼出且只在源码中出现一次，CheckDefault 供生产调用，Check 供测试注入假地址
// 所有日志按 i18n.Language 渲染单语，不再把中文与英文拼在同一行
//
// This file provides the log-only entry point for the startup version update check, and every branch writes at most one log line without returning an error
// A dev version means no version was injected, so no request is made and the log only prompts a manual check
// It tries the API URL first and falls back to the release page URL on failure, and writes one log line only when both are unavailable or both fail, with no retry
// The API and release page each get their own DefaultTimeout child context, so an API timeout does not consume the fallback's remaining time
// Both endpoints are derived from one repository constant that appears once in the source, CheckDefault serves production and Check lets tests inject fake URLs
// Every log line is rendered in a single language selected by i18n.Language, without concatenating different languages
package updatecheck

import (
	"context"
	"net/http"
	"strings"
	"time"

	"openfield/internal/i18n"
)

// DefaultTimeout 是单次更新检查请求的短超时，API 与发布页各自独立计时
//
// DefaultTimeout is the short timeout of one update check request, and the API and release page are timed independently
const DefaultTimeout = 5 * time.Second

// DevVersion 是未通过 -ldflags 注入版本时 main.version 的默认值
//
// DevVersion is the default value of main.version when no version is injected through -ldflags
const DevVersion = "dev"

// 内置检查地址由同一仓库常量拼出，仓库名只在源码中出现一次
//
// The built-in check endpoints are derived from one repository constant so the repository name appears only once in the source
const (
	repoOwner = "MarchSnow-1"
	repoName  = "OpenField"
	apiURL    = "https://api.github.com/repos/" + repoOwner + "/" + repoName + "/releases/latest"
	pageURL   = "https://github.com/" + repoOwner + "/" + repoName + "/releases/latest"
)

// Logger 是 Check 使用的单行日志接口，标准库 log.Printf 直接满足
//
// Logger is the single-line logging interface used by Check, satisfied directly by the standard library log.Printf
type Logger func(format string, args ...any)

// CheckDefault 用内置的 API 与发布页地址执行一次版本更新检查
// 语言由调用方从 console.language 传入，经 i18n 归一化后决定日志语种
// 生产入口只需传入当前版本、语言与日志函数，测试仍使用 Check 注入 httptest 假地址
//
// CheckDefault performs one update check with the built-in API and release page endpoints
// The language comes from console.language and is normalized through i18n to select the log language
// The production entry only needs the current version, language, and logger, while tests inject httptest URLs through Check
func CheckDefault(ctx context.Context, current, language string, logf Logger) {
	Check(ctx, apiURL, pageURL, current, language, logf)
}

// Check 执行一次版本更新检查并把结果写进日志，调用方应在独立 goroutine 中启动它
// current 为 dev 或两个地址都为空时不发起请求；API 失败则用页面地址再试一次，发现落后时记录当前版本与最新版本
// 回退成功不记中间日志，最终失败只一条日志，本函数不 panic、不重试、不返回错误
// language 为配置或命令传入的原始值，未支持时由 i18n 回落到 en-US
//
// Check performs one update check and writes the result to the log, and callers should start it in a separate goroutine
// No request is made when current is dev or both URLs are empty; a failed API triggers one release-page attempt, and a newer upstream version is logged alongside the current version
// A successful fallback writes no intermediate log, a final failure writes one line, and this function does not panic, retry, or return errors
// The language is the raw value from configuration or a command, and unsupported values fall back to en-US through i18n
func Check(ctx context.Context, url, pageURL, current, language string, logf Logger) {
	checkWithTimeout(ctx, url, pageURL, current, language, logf, DefaultTimeout)
}

// CheckWithTimeout 与 Check 相同，但两个端点各使用传入的单次超时，测试借此把等待缩短到毫秒级
// 超时非正时回落到 DefaultTimeout，生产路径仍走 Check 的默认超时
//
// CheckWithTimeout behaves like Check except each endpoint uses the given per-request timeout, letting tests shrink the wait to milliseconds
// A non-positive timeout falls back to DefaultTimeout, and production keeps using Check with the default timeout
func CheckWithTimeout(ctx context.Context, url, pageURL, current, language string, logf Logger, timeout time.Duration) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	checkWithTimeout(ctx, url, pageURL, current, language, logf, timeout)
}

// checkWithTimeout 按给定单次超时执行 API 优先、发布页回退的检查流程
//
// checkWithTimeout runs the API-first, release-page-fallback flow with the given per-request timeout
func checkWithTimeout(ctx context.Context, url, pageURL, current, language string, logf Logger, timeout time.Duration) {
	if logf == nil {
		return
	}
	lang := i18n.ResolveLanguage(language)
	if strings.TrimSpace(current) == "" || strings.EqualFold(strings.TrimSpace(current), DevVersion) {
		logf("%s", render(lang, "unknown_version"))
		return
	}
	url = strings.TrimSpace(url)
	pageURL = strings.TrimSpace(pageURL)
	if url == "" && pageURL == "" {
		return
	}
	if ctx.Err() != nil {
		return
	}

	client := &http.Client{Timeout: timeout}

	var latest string
	var err error
	if url != "" {
		apiCtx, cancel := context.WithTimeout(ctx, timeout)
		latest, err = Fetch(apiCtx, client, url)
		cancel()
	}
	if err != nil || url == "" {
		if pageURL == "" {
			if err != nil {
				logf("%s", render(lang, "check_skipped", err))
			}
			return
		}
		pageCtx, cancel := context.WithTimeout(ctx, timeout)
		latest, err = FetchTagFromReleasePage(pageCtx, client, pageURL)
		cancel()
		if err != nil {
			logf("%s", render(lang, "check_skipped", err))
			return
		}
	}
	cmp, err := Compare(latest, current)
	if err != nil {
		logf("%s", render(lang, "compare_failed", err))
		return
	}
	if cmp > 0 {
		logf("%s", render(lang, "update_available", current, latest))
	}
}
