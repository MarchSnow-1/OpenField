// 本文件提供启动期版本更新检查的日志型入口，任何分支只写一条日志且不返回错误
// 版本为 dev 时表示未注入版本号，此时不发起请求，只提示自行检查更新
// 先请求 API 地址，失败时再请求发布页地址，两者都不可用或都失败时才记一条日志，不做重试
// 两个检查地址由同一仓库常量拼出且只在源码中出现一次，CheckDefault 供生产调用，Check 供测试注入假地址
//
// This file provides the log-only entry point for the startup version update check, and every branch writes at most one log line without returning an error
// A dev version means no version was injected, so no request is made and the log only prompts a manual check
// It tries the API URL first and falls back to the release page URL on failure, and writes one log line only when both are unavailable or both fail, with no retry
// Both endpoints are derived from one repository constant that appears once in the source, CheckDefault serves production and Check lets tests inject fake URLs
package updatecheck

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// DefaultTimeout 是单次更新检查的短超时，仅覆盖一次请求
//
// DefaultTimeout is the short timeout of a single update check and covers exactly one request
const DefaultTimeout = 3 * time.Second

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
// 生产入口只需传入当前版本与日志函数，测试仍使用 Check 注入 httptest 假地址
//
// CheckDefault performs one update check with the built-in API and release page endpoints
// The production entry only needs the current version and logger, while tests inject httptest URLs through Check
func CheckDefault(ctx context.Context, current string, logf Logger) {
	Check(ctx, apiURL, pageURL, current, logf)
}

// Check 执行一次版本更新检查并把结果写进日志，调用方应在独立 goroutine 中启动它
// current 为 dev 或两个地址都为空时不发起请求；API 失败则用页面地址再试一次，发现落后时记录当前版本与最新版本
// 回退成功不记中间日志，最终失败只一条日志，本函数不 panic、不重试、不返回错误
//
// Check performs one update check and writes the result to the log, and callers should start it in a separate goroutine
// No request is made when current is dev or both URLs are empty; a failed API triggers one release-page attempt, and a newer upstream version is logged alongside the current version
// A successful fallback writes no intermediate log, a final failure writes one line, and this function does not panic, retry, or return errors
func Check(ctx context.Context, url, pageURL, current string, logf Logger) {
	if logf == nil {
		return
	}
	if strings.TrimSpace(current) == "" || strings.EqualFold(strings.TrimSpace(current), DevVersion) {
		logf("[updatecheck] 版本未知，请自行检查更新 / version unknown, check for updates manually")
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

	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()

	client := &http.Client{Timeout: DefaultTimeout}

	var latest string
	var err error
	if url != "" {
		latest, err = Fetch(ctx, client, url)
	}
	if err != nil || url == "" {
		if pageURL == "" || ctx.Err() != nil {
			if err != nil {
				logf("[updatecheck] check skipped: %v", err)
			}
			return
		}
		latest, err = FetchTagFromReleasePage(ctx, client, pageURL)
		if err != nil {
			logf("[updatecheck] check skipped: %v", err)
			return
		}
	}
	cmp, err := Compare(latest, current)
	if err != nil {
		logf("[updatecheck] compare failed: %v", err)
		return
	}
	if cmp > 0 {
		logf("[updatecheck] 发现新版本：当前 %s，最新 %s / update available: current %s, latest %s", current, latest, current, latest)
	}
}
