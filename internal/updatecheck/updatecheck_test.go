// 本文件用纯函数表与 httptest 本地假服务验证版本比较、发布页重定向解析与日志型检查入口
// 测试只使用 example 通用占位与本地环回地址，不访问外部域名或真实仓库
//
// This file verifies version comparison, release-page redirect parsing, and the log-only check entry point with tables and local httptest servers
// Tests only use generic example fixtures and loopback addresses, without reaching external domains or real repositories
package updatecheck_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openfield/internal/updatecheck"
)

func TestCompare(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		a         string
		b         string
		want      int
		wantError bool
	}{
		{"same version", "0.1.4-beta5-gabc1234", "0.1.4-beta5-gabc1234", 0, false},
		{"core number wins over beta", "0.2.0-beta0-gabc1234", "0.1.9", 1, false},
		{"beta count differs", "0.1.4-beta6-gabc1234", "0.1.4-beta5-gabc1234", 1, false},
		{"plain tag is older than revision tag", "0.1.0", "0.1.4", -1, false},
		{"numeric core parts", "1.0.9", "1.0.10", -1, false},
		{"commit builds use prerelease order", "0.1.4-beta5-gdef5678", "0.1.4-beta5-gabc1234", 1, false},
		{"release outranks beta", "0.1.4", "0.1.4-beta9-gabc1234", 1, false},
		{"v prefix is accepted", "v0.1.4-beta5", "0.1.4-beta5", 0, false},
		{"short core version pads zeros", "v0.1", "0.1.0", 0, false},
		{"pure semver prerelease", "1.0.0-rc.2", "1.0.0-rc.1", 1, false},
		{"dev is invalid", "dev", "0.1.4", 0, true},
		{"empty input is an error", "", "0.1.4", 0, true},
		{"non numeric core is an error", "example", "0.1.4", 0, true},
		{"too many core parts is an error", "0.1.4.5", "0.1.4", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := updatecheck.Compare(tc.a, tc.b)
			if (err != nil) != tc.wantError {
				t.Fatalf("Compare(%q, %q) error = %v, wantError %t", tc.a, tc.b, err, tc.wantError)
			}
			if err == nil && got != tc.want {
				t.Errorf("Compare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestFetchUsesOneRequestAndParsesTag(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/example" {
			t.Errorf("request path = %q, want /example", r.URL.Path)
		}
		if got := r.Header.Get("User-Agent"); got != "OpenField" {
			t.Errorf("User-Agent = %q, want OpenField", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"tag_name":"0.1.5-beta1-gabc1234"}`)
	}))
	defer srv.Close()

	got, err := updatecheck.Fetch(context.Background(), srv.Client(), srv.URL+"/example")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got != "0.1.5-beta1-gabc1234" {
		t.Fatalf("Fetch = %q, want upstream tag", got)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("request count = %d, want 1", n)
	}
}

func TestFetchErrorBranches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"non 2xx status", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }},
		{"invalid json", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "not-json") }},
		{"empty tag", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"tag_name":""}`) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			if _, err := updatecheck.Fetch(context.Background(), srv.Client(), srv.URL); err == nil {
				t.Error("Fetch returned no error, want failure")
			}
		})
	}
}

func TestCheckSkipsRequestForDevVersion(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"tag_name":"9.0.0"}`)
	}))
	defer srv.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), srv.URL, "", updatecheck.DevVersion, "en-US", logf)

	if n := calls.Load(); n != 0 {
		t.Errorf("request count = %d, want 0 for dev version", n)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "version unknown") {
		t.Errorf("logs = %v, want one manual-check message", logs)
	}
}

func TestCheckSkipsRequestForEmptyURL(t *testing.T) {
	t.Parallel()
	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), "", "", "0.1.4-beta5-gabc1234", "en-US", logf)
	if len(logs) != 0 {
		t.Errorf("logs = %v, want none for empty URL", logs)
	}
}

// 本测试覆盖开关关闭时传入空地址的三种行为矩阵，用计数服务器确认没有请求
// 空地址的 dev 版本输出手动检查提示，空地址的已知版本保持静默，有效地址的已知版本正常检查
//
// This test covers the three-behavior matrix when an empty URL is passed with the switch off, using a counting server to confirm no request
// A dev version with an empty URL prints the manual-check prompt, a known version with an empty URL stays silent, and a known version with a valid URL checks normally
func TestCheckSwitchOnlyControlsNetwork(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"tag_name":"0.2.0"}`)
	}))
	defer srv.Close()

	collect := func(url, current string) []string {
		var logs []string
		logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
		updatecheck.Check(context.Background(), url, "", current, "en-US", logf)
		return logs
	}

	devLogs := collect("", updatecheck.DevVersion)
	if len(devLogs) != 1 || !strings.Contains(devLogs[0], "version unknown") {
		t.Errorf("dev with empty URL logs = %v, want one manual-check line", devLogs)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("dev with empty URL made %d requests, want 0", n)
	}

	knownLogs := collect("", "0.1.4-beta5-gabc1234")
	if len(knownLogs) != 0 {
		t.Errorf("known version with empty URL logs = %v, want none", knownLogs)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("known version with empty URL made %d requests, want 0", n)
	}

	enabledLogs := collect(srv.URL, "0.1.4-beta5-gabc1234")
	if len(enabledLogs) != 1 || !strings.Contains(enabledLogs[0], "0.2.0") {
		t.Errorf("known version with valid URL logs = %v, want one newer-version line", enabledLogs)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("known version with valid URL made %d requests, want 1", n)
	}
}

func TestCheckLogsNewerVersion(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"0.2.0"}`)
	}))
	defer srv.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), srv.URL, "", "0.1.4-beta5-gabc1234", "en-US", logf)

	if len(logs) != 1 {
		t.Fatalf("logs = %v, want one line", logs)
	}
	for _, want := range []string{"0.1.4-beta5-gabc1234", "0.2.0"} {
		if !strings.Contains(logs[0], want) {
			t.Errorf("log %q does not contain %q", logs[0], want)
		}
	}
}

func TestCheckNetworkFailureOnlyLogs(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	url := srv.URL
	srv.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	done := make(chan struct{})
	go func() {
		updatecheck.Check(context.Background(), url, "", "0.1.4", "en-US", logf)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Check blocked after a network failure")
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "check skipped") {
		t.Errorf("logs = %v, want one failure line", logs)
	}
}

func TestCheckCancelledContextMakesNoRequest(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"tag_name":"9.0.0"}`)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	updatecheck.Check(ctx, srv.URL, "", "0.1.4", "en-US", nil)
	if n := calls.Load(); n != 0 {
		t.Errorf("request count = %d, want 0 for cancelled context", n)
	}
}

// 本组测试用 httptest 本地假服务验证发布页回退，只用 example 路径占位
// 覆盖 API 限流与连接失败后的回退、无 tag 重定向、跨主机重定向和双失败静默
//
// This group verifies release-page fallback with local httptest servers and example-only paths
// It covers fallback after API throttling and connection failure, redirects without a tag, cross-host redirects, and silence when both endpoints fail
func TestFetchTagFromReleasePage(t *testing.T) {
	t.Parallel()
	var targetCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "OpenField" {
			t.Errorf("User-Agent = %q, want OpenField", got)
		}
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v0.1.4", http.StatusFound)
		case "/release-hop":
			http.Redirect(w, r, "/release-step", http.StatusFound)
		case "/release-step":
			http.Redirect(w, r, "/releases/tag/v0.1.4", http.StatusFound)
		case "/releases/tag/v0.1.4":
			targetCalls.Add(1)
			fmt.Fprint(w, "release notes are not read")
		case "/no-tag/latest":
			http.Redirect(w, r, "/no-tag", http.StatusFound)
		case "/releases/tag/":
			fmt.Fprint(w, "empty tag")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Run("stops at tag redirect without requesting the target", func(t *testing.T) {
		got, err := updatecheck.FetchTagFromReleasePage(context.Background(), srv.Client(), srv.URL+"/releases/latest")
		if err != nil {
			t.Fatalf("FetchTagFromReleasePage: %v", err)
		}
		if got != "v0.1.4" {
			t.Errorf("tag = %q, want v0.1.4", got)
		}
	})

	t.Run("follows multiple same-host redirects before the tag", func(t *testing.T) {
		got, err := updatecheck.FetchTagFromReleasePage(context.Background(), srv.Client(), srv.URL+"/release-hop")
		if err != nil {
			t.Fatalf("FetchTagFromReleasePage: %v", err)
		}
		if got != "v0.1.4" {
			t.Errorf("tag = %q, want v0.1.4", got)
		}
	})

	t.Run("redirect without tag is an error", func(t *testing.T) {
		if _, err := updatecheck.FetchTagFromReleasePage(context.Background(), srv.Client(), srv.URL+"/no-tag/latest"); err == nil {
			t.Error("expected an error when the final path has no release tag")
		}
	})

	t.Run("empty tag is an error", func(t *testing.T) {
		if _, err := updatecheck.FetchTagFromReleasePage(context.Background(), srv.Client(), srv.URL+"/releases/tag/"); err == nil {
			t.Error("expected an error for an empty tag")
		}
	})

	if n := targetCalls.Load(); n != 0 {
		t.Errorf("target tag endpoint received %d requests, want 0", n)
	}
}

func TestFetchTagFromReleasePageRejectsDifferentHost(t *testing.T) {
	t.Parallel()
	var otherCalls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherCalls.Add(1)
		fmt.Fprint(w, "untrusted")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/releases/tag/v9.0.0", http.StatusFound)
	}))
	defer srv.Close()

	if _, err := updatecheck.FetchTagFromReleasePage(context.Background(), srv.Client(), srv.URL+"/releases/latest"); err == nil {
		t.Fatal("expected an error when the final URL host differs from the configured host")
	}
	if n := otherCalls.Load(); n != 0 {
		t.Errorf("cross-host target received %d requests, want 0", n)
	}
}

func TestCheckFallsBackAfterAPIThrottled(t *testing.T) {
	t.Parallel()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer api.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v0.2.0", http.StatusFound)
	}))
	defer page.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), api.URL, page.URL, "0.1.4-beta5-gabc1234", "en-US", logf)

	if len(logs) != 1 || !strings.Contains(logs[0], "0.2.0") {
		t.Errorf("logs = %v, want one newer-version line from the fallback", logs)
	}
}

func TestCheckFallsBackAfterAPIConnectionFailure(t *testing.T) {
	t.Parallel()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	apiURL := api.URL
	api.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v0.2.0", http.StatusFound)
	}))
	defer page.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), apiURL, page.URL, "0.1.4-beta5-gabc1234", "en-US", logf)

	if len(logs) != 1 || !strings.Contains(logs[0], "0.2.0") {
		t.Errorf("logs = %v, want one newer-version line from the fallback", logs)
	}
}

// 本测试让 API 请求一直阻塞到客户端超时，确认发布页回退仍能使用自己的独立超时完成
// 目标 tag 页不应收到请求，最终只记录一条来自发布页的新版本日志
//
// This test blocks the API request until the client times out and confirms the release-page fallback still finishes with its own timeout
// The target tag page must receive no request, and exactly one newer-version log from the fallback is expected
func TestCheckFallsBackAfterAPITimeout(t *testing.T) {
	t.Parallel()
	var apiCalls, pageCalls, targetCalls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		<-r.Context().Done()
	}))
	defer api.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageCalls.Add(1)
		if r.URL.Path == "/releases/tag/v0.2.0" {
			targetCalls.Add(1)
			fmt.Fprint(w, "release notes are not read")
			return
		}
		http.Redirect(w, r, "/releases/tag/v0.2.0", http.StatusFound)
	}))
	defer page.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	// 用短单次超时注入代替生产默认的五秒等待，验证的仍是同一条超时回退路径
	//
	// Inject a short per-request timeout instead of waiting out the five-second production default, while exercising the same timeout-fallback path
	updatecheck.CheckWithTimeout(context.Background(), api.URL, page.URL, "0.1.4-beta5-gabc1234", "en-US", logf, 200*time.Millisecond)

	if len(logs) != 1 || !strings.Contains(logs[0], "0.2.0") {
		t.Errorf("logs = %v, want one newer-version line from the fallback", logs)
	}
	if n := apiCalls.Load(); n != 1 {
		t.Errorf("API request count = %d, want 1", n)
	}
	if n := pageCalls.Load(); n != 1 {
		t.Errorf("release page request count = %d, want 1", n)
	}
	if n := targetCalls.Load(); n != 0 {
		t.Errorf("target tag endpoint received %d requests, want 0", n)
	}
}

func TestCheckBothEndpointsFailWritesOneLog(t *testing.T) {
	t.Parallel()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer api.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/example-releases", http.StatusFound)
	}))
	defer page.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), api.URL, page.URL, "0.1.4-beta5-gabc1234", "en-US", logf)

	if len(logs) != 1 || !strings.Contains(logs[0], "check skipped") {
		t.Errorf("logs = %v, want one skip line after both endpoints fail", logs)
	}
}

func TestCheckPageOnlySkipsAPI(t *testing.T) {
	t.Parallel()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v0.2.0", http.StatusFound)
	}))
	defer page.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), "", page.URL, "0.1.4-beta5-gabc1234", "en-US", logf)

	if len(logs) != 1 || !strings.Contains(logs[0], "0.2.0") {
		t.Errorf("logs = %v, want one newer-version line from the page-only check", logs)
	}
}

// 本测试确认生产入口对 dev 版本只提示且不发起网络请求
// 内置地址指向外部服务，测试用 dev 版本走提前返回分支，不产生任何外联
//
// This test confirms the production entry only prompts for a dev version without making a network request
// Built-in endpoints point to external services, and a dev version takes the early return branch so no traffic is produced
func TestCheckDefaultWithDevVersionMakesNoRequest(t *testing.T) {
	t.Parallel()
	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.CheckDefault(context.Background(), updatecheck.DevVersion, "en-US", logf)
	if len(logs) != 1 || !strings.Contains(logs[0], "version unknown") {
		t.Errorf("logs = %v, want one manual-check line", logs)
	}
}

// 本组测试验证更新检查日志按语言输出单语，未支持值回落到英文
// 中文输出不得含常用英文词，英文输出不得含汉字，测试只用 example 通用占位
//
// This group verifies that update check logs render one language and unsupported values fall back to English
// Chinese output must not contain common English words, English output must not contain Han characters, and tests only use example fixtures
func TestCheckLogLanguage(t *testing.T) {
	t.Parallel()
	collectDev := func(language string) string {
		var logs []string
		logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
		updatecheck.Check(context.Background(), "", "", updatecheck.DevVersion, language, logf)
		if len(logs) != 1 {
			t.Fatalf("language %q produced %d logs, want 1", language, len(logs))
		}
		return logs[0]
	}

	zh := collectDev("zh-Hans")
	if !strings.Contains(zh, "版本未知") || strings.Contains(zh, "version unknown") {
		t.Errorf("zh-Hans log = %q, want Chinese only", zh)
	}

	en := collectDev("en-US")
	if !strings.Contains(en, "version unknown") || strings.Contains(en, "版本未知") {
		t.Errorf("en-US log = %q, want English only", en)
	}

	hant := collectDev("zh-Hant")
	if !strings.Contains(hant, "版本未知") || strings.Contains(hant, "version unknown") {
		t.Errorf("zh-Hant log = %q, want Traditional Chinese only", hant)
	}

	ja := collectDev("ja-JP")
	if !strings.Contains(ja, "バージョンが不明") || strings.Contains(ja, "version unknown") {
		t.Errorf("ja-JP log = %q, want Japanese only", ja)
	}

	for _, raw := range []string{"", "  ", "bilingual", "both", "dual", "example"} {
		fallback := collectDev(raw)
		if !strings.Contains(fallback, "version unknown") || strings.Contains(fallback, "版本未知") {
			t.Errorf("language %q log = %q, want English fallback", raw, fallback)
		}
	}
}

func TestCheckNewerVersionLogLanguage(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"0.2.0"}`)
	}))
	defer srv.Close()

	collect := func(language string) string {
		var logs []string
		logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
		updatecheck.Check(context.Background(), srv.URL, "", "0.1.4-beta5-gabc1234", language, logf)
		if len(logs) != 1 {
			t.Fatalf("language %q produced %d logs, want 1", language, len(logs))
		}
		return logs[0]
	}

	zh := collect("zh-Hans")
	if !strings.Contains(zh, "发现新版本") || strings.Contains(zh, "update available") {
		t.Errorf("zh-Hans newer-version log = %q, want Chinese only", zh)
	}
	en := collect("en-US")
	if !strings.Contains(en, "update available") || strings.Contains(en, "发现新版本") {
		t.Errorf("en-US newer-version log = %q, want English only", en)
	}
	hant := collect("zh-Hant")
	if !strings.Contains(hant, "發現新版本") || strings.Contains(hant, "发现新版本") || strings.Contains(hant, "update available") {
		t.Errorf("zh-Hant newer-version log = %q, want Traditional Chinese only", hant)
	}
	ja := collect("ja-JP")
	if !strings.Contains(ja, "新しいバージョンがあります") || strings.Contains(ja, "发现新版本") || strings.Contains(ja, "update available") {
		t.Errorf("ja-JP newer-version log = %q, want Japanese only", ja)
	}
}

func TestCheckFailureLogsAreLocalized(t *testing.T) {
	t.Parallel()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer api.Close()

	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	updatecheck.Check(context.Background(), api.URL, "", "0.1.4-beta5-gabc1234", "zh-Hans", logf)

	if len(logs) != 1 || !strings.Contains(logs[0], "检查跳过") || strings.Contains(logs[0], "check skipped") {
		t.Errorf("zh-Hans failure log = %v, want Chinese only", logs)
	}

	logs = nil
	updatecheck.Check(context.Background(), api.URL, "", "0.1.4-beta5-gabc1234", "zh-Hant", logf)
	if len(logs) != 1 || !strings.Contains(logs[0], "檢查略過") || strings.Contains(logs[0], "检查跳过") || strings.Contains(logs[0], "check skipped") {
		t.Errorf("zh-Hant failure log = %v, want Traditional Chinese only", logs)
	}

	logs = nil
	updatecheck.Check(context.Background(), api.URL, "", "0.1.4-beta5-gabc1234", "ja-JP", logf)
	if len(logs) != 1 || !strings.Contains(logs[0], "チェックをスキップ") || strings.Contains(logs[0], "检查跳过") || strings.Contains(logs[0], "check skipped") {
		t.Errorf("ja-JP failure log = %v, want Japanese only", logs)
	}
}
