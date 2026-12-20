// 本文件使用标准库 httptest 验证 HTTP Dispatch 与本地 OAuth 登录路由的响应格式与状态码
// 测试数据全部使用 example 占位值，不依赖外部网络或真实端口绑定
//
// This file validates HTTP Dispatch and local OAuth routes using stdlib httptest
// All test fixtures use generic example placeholders without external network calls or OS port binds
package dispatch_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openfield/internal/config"
	"openfield/internal/dispatch"
	"openfield/internal/store"
)

func TestDispatchAndOAuthRoutes(t *testing.T) {
	t.Parallel()
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	cfg := testConfig(t)
	tokens := dispatch.NewTokenStore(st)
	srv := dispatch.NewServer(cfg, tokens)
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/client_hot_update", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("hot_update status=%d", rec.Code)
	}
	var hot map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &hot); err != nil {
		t.Fatalf("hot_update json: %v", err)
	}
	if hot["status"] != true || hot["currentVersion"] != cfg.Server.CurrentVersion() {
		t.Fatalf("unexpected hot_update response: %+v", hot)
	}
	if hot["open_gm"] != cfg.Server.OpenGM || hot["isTestServer"] != false {
		t.Fatalf("unexpected hot_update gm/test flags: %+v", hot)
	}
	if hot["server_id"] != cfg.Server.ServerID {
		t.Fatalf("unexpected hot_update server_id: %+v", hot)
	}
	if strings.Join(cfg.Dispatch.ResourceBaseURLs, ";") != hot["hotOssUrl"] {
		t.Fatalf("unexpected hot_update hotOssUrl: %+v", hot)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/region_info", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("region_info status=%d", rec.Code)
	}
	var reg map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil {
		t.Fatalf("region_info json: %v", err)
	}
	if reg["gate_tcp_ip"] != cfg.Dispatch.PublicGateIP || int(reg["gate_tcp_port"].(float64)) != cfg.Dispatch.PublicGatePort {
		t.Fatalf("unexpected region_info response: %+v", reg)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/register", bytes.NewBufferString(`{"username":"example","password":"example-pass"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("api/register status=%d", rec.Code)
	}
	var regRsp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &regRsp); err != nil {
		t.Fatalf("api/register json: %v", err)
	}
	if regRsp["success"] != true || !strings.HasPrefix(regRsp["successUrl"].(string), "/loginSuccess.html?") {
		t.Fatalf("unexpected api/register response: %+v", regRsp)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewBufferString(`{"username":"example","password":"wrong-pass"}`)))
	var badLogin map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &badLogin)
	if badLogin["success"] != false {
		t.Fatalf("expected failed login for wrong password, got %+v", badLogin)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewBufferString(`{"username":"example","password":"example-pass"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("api/login status=%d", rec.Code)
	}
	var loginRsp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &loginRsp); err != nil {
		t.Fatalf("api/login json: %v", err)
	}
	successURL, _ := loginRsp["successUrl"].(string)
	if loginRsp["success"] != true || !strings.HasPrefix(successURL, "/loginSuccess.html?") {
		t.Fatalf("unexpected api/login response: %+v", loginRsp)
	}
}

// TestDispatchCompatibilityRoutes 校验兼容路由的响应细节，包括空体登录列表与强更配置
//
// TestDispatchCompatibilityRoutes validates compatibility route responses such as the empty login list and force-update config
func TestDispatchCompatibilityRoutes(t *testing.T) {
	t.Parallel()
	tokens := dispatch.NewTokenStore(nil)
	srv := dispatch.NewServer(testConfig(t), tokens)
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/get_login_url_list", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("login_url_list status=%d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("login_url_list content-type=%q", got)
	}
	var loginList struct {
		Data []config.LoginURLEntry `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginList); err != nil {
		t.Fatalf("login_url_list json: %v", err)
	}
	if loginList.Data == nil || len(loginList.Data) != 0 {
		t.Fatalf("login_url_list must hold an empty JSON array: %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/Packages/ForceUpdateConfig.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("force_update status=%d", rec.Code)
	}
	var force map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &force); err != nil {
		t.Fatalf("force_update json: %v", err)
	}
	configs, ok := force["ChannelForceUpdateConfigs"].([]any)
	if !ok || len(configs) != 0 {
		t.Fatalf("unexpected force_update response: %+v", force)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/resolve?domain=example.com", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve status=%d", rec.Code)
	}
	var resolved map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resolved); err != nil {
		t.Fatalf("resolve json: %v", err)
	}
	ips, ok := resolved["ips"].([]any)
	if !ok || len(ips) != 1 || ips[0] != "127.0.0.1" {
		t.Fatalf("unexpected resolve response: %+v", resolved)
	}
	if resolved["host"] != "example.com" || resolved["ttl"] != float64(60) {
		t.Fatalf("resolve must echo host and ttl: %+v", resolved)
	}
	if resolved["cip"] == "" {
		t.Fatalf("resolve must include client ip: %+v", resolved)
	}
	cl, ok := resolved["cl"].([]any)
	if !ok || len(cl) != 1 {
		t.Fatalf("resolve must include cl array: %+v", resolved)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/get_notice_url_list", nil))
	var noticeURLs map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &noticeURLs); err != nil {
		t.Fatalf("notice_url_list json: %v", err)
	}
	if _, ok := noticeURLs["serverTime"]; ok {
		t.Fatalf("notice_url_list must not contain serverTime: %+v", noticeURLs)
	}
}

// TestConfiguredNoticeAndPhoto 校验配置公告读取与 webp 静态文件 MIME 类型
//
// TestConfiguredNoticeAndPhoto validates configured notice loading and the webp static file MIME type
func TestConfiguredNoticeAndPhoto(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.PhotoDir = filepath.Join(t.TempDir(), "photo")
	cfg.Dispatch.Notices = []config.NoticeEntry{{
		NoticeID:  1,
		Title:     "example",
		Content:   []config.NoticeContentItem{{OrderID: 1, Text: "example"}},
		StartTime: 1700000000,
		EndTime:   4092599349,
	}}
	wantBytes := []byte("example-webp-bytes")
	if err := os.MkdirAll(cfg.Dispatch.PhotoDir, 0o755); err != nil {
		t.Fatalf("create photo dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Dispatch.PhotoDir, "123.webp"), wantBytes, 0o644); err != nil {
		t.Fatalf("write webp fixture: %v", err)
	}

	srv := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil))
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/get_notice_list", nil))
	var noticeRsp struct {
		Data       []config.NoticeEntry `json:"data"`
		ServerTime int64                `json:"serverTime"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &noticeRsp); err != nil {
		t.Fatalf("notice_list json: %v", err)
	}
	if len(noticeRsp.Data) != 1 || noticeRsp.Data[0].NoticeID != 1 || noticeRsp.Data[0].Title != "example" {
		t.Fatalf("unexpected notice_list response: %+v", noticeRsp)
	}
	if noticeRsp.ServerTime == 0 {
		t.Fatalf("notice_list must contain serverTime: %+v", noticeRsp)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/photo/123.webp", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("photo status=%d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/webp" {
		t.Fatalf("photo content-type=%q", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), wantBytes) {
		t.Fatalf("photo bytes=%q", rec.Body.String())
	}
}

// TestPhotoURLVariants 校验四种照片路径变体返回同一张 webp 图片
//
// TestPhotoURLVariants validates that four photo URL variants return the same webp image
func TestPhotoURLVariants(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.PhotoDir = filepath.Join(t.TempDir(), "photo")
	wantBytes := []byte("example-webp-bytes")
	if err := os.MkdirAll(cfg.Dispatch.PhotoDir, 0o755); err != nil {
		t.Fatalf("create photo dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Dispatch.PhotoDir, "123.webp"), wantBytes, 0o644); err != nil {
		t.Fatalf("write webp fixture: %v", err)
	}

	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()
	for _, path := range []string{
		"/photo/123",
		"/photo/123.webp",
		"/photo/thumb/123",
		"/photo/thumb/123.webp",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("photo status=%d", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != "image/webp" {
				t.Fatalf("photo content-type=%q", got)
			}
			if !bytes.Equal(rec.Body.Bytes(), wantBytes) {
				t.Fatalf("photo bytes=%q", rec.Body.String())
			}
		})
	}
}

// TestPhotoPathTraversalRejected 校验路径穿越与非数字文件名被照片路由拒绝
//
// TestPhotoPathTraversalRejected validates that path traversal attempts and non-digit names are rejected by the photo route
func TestPhotoPathTraversalRejected(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.PhotoDir = filepath.Join(t.TempDir(), "photo")
	if err := os.MkdirAll(cfg.Dispatch.PhotoDir, 0o755); err != nil {
		t.Fatalf("create photo dir: %v", err)
	}

	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	// 编码后的穿越与非数字文件名会进入处理器并被拒绝为 404
	//
	// Encoded traversal and non-digit names reach the handler and are rejected with 404
	for _, path := range []string{
		"/photo/..%2Fexample.webp",
		"/photo/thumb/example",
		"/photo/123/456",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("photo status=%d, want 404", rec.Code)
			}
		})
	}

	// 未编码的 .. 段由 ServeMux 先做规范化重定向，同样不会返回图片
	//
	// Unencoded .. segments are normalized and redirected by ServeMux first, so no image is served either
	for _, path := range []string{
		"/photo/../example.webp",
		"/photo/thumb/../example.webp",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code == http.StatusOK {
				t.Fatalf("photo traversal must not return 200, got %d", rec.Code)
			}
		})
	}
}

// TestResourceFallbackRedirect 校验回源开关只对缺失的 GET/HEAD 资源返回 302，本地文件、关闭开关与非法路径不参与回源
//
// TestResourceFallbackRedirect verifies the fallback switch redirects only missing GET/HEAD resources and does not apply to local files, disabled switches, or illegal paths
func TestResourceFallbackRedirect(t *testing.T) {
	t.Parallel()
	const rel = "2026-10-24-12-00-58/example.bundle"
	const missingRel = "2026-10-24-12-00-58/missing.bundle"
	const base = "https://cdn.example.com/Resources/"
	fixture := []byte("example-bundle-bytes")

	cfg := testConfig(t)
	cfg.Dispatch.ResourceFallbackRedirect = true
	cfg.Dispatch.ResourceFallbackBaseURL = base
	cfg.Dispatch.ResourcesDir = filepath.Join(t.TempDir(), "resources")
	localDir := filepath.Join(cfg.Dispatch.ResourcesDir, "2026-10-24-12-00-58")
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatalf("create resource dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "example.bundle"), fixture, 0o644); err != nil {
		t.Fatalf("write local resource: %v", err)
	}
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	t.Run("existing local file is served", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/Resources/"+rel, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("resource status=%d, want 200", rec.Code)
		}
		if location := rec.Header().Get("Location"); location != "" {
			t.Fatalf("existing resource Location=%q, want empty", location)
		}
		if !bytes.Equal(rec.Body.Bytes(), fixture) {
			t.Fatalf("resource body=%q, want %q", rec.Body.String(), fixture)
		}
	})

	t.Run("missing file redirects with query", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/Resources/"+missingRel+"?tick=example", nil))
		if rec.Code != http.StatusFound {
			t.Fatalf("missing resource status=%d, want 302", rec.Code)
		}
		want := "https://cdn.example.com/Resources/" + missingRel + "?tick=example"
		if got := rec.Header().Get("Location"); got != want {
			t.Fatalf("missing resource Location=%q, want %q", got, want)
		}
	})

	t.Run("missing file redirects for HEAD", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/Resources/"+missingRel, nil))
		if rec.Code != http.StatusFound {
			t.Fatalf("missing HEAD status=%d, want 302", rec.Code)
		}
		want := "https://cdn.example.com/Resources/" + missingRel
		if got := rec.Header().Get("Location"); got != want {
			t.Fatalf("missing HEAD Location=%q, want %q", got, want)
		}
	})

	t.Run("empty resources dir still redirects", func(t *testing.T) {
		emptyCfg := testConfig(t)
		emptyCfg.Dispatch.ResourcesDir = ""
		emptyCfg.Dispatch.ResourceFallbackRedirect = true
		emptyCfg.Dispatch.ResourceFallbackBaseURL = "https://cdn.example.com/Resources"
		emptyHandler := dispatch.NewServer(emptyCfg, dispatch.NewTokenStore(nil)).Handler()

		rec := httptest.NewRecorder()
		emptyHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/Resources/"+missingRel, nil))
		if rec.Code != http.StatusFound {
			t.Fatalf("empty resources dir status=%d, want 302", rec.Code)
		}
		want := "https://cdn.example.com/Resources/" + missingRel
		if got := rec.Header().Get("Location"); got != want {
			t.Fatalf("empty resources dir Location=%q, want %q", got, want)
		}
	})

	t.Run("disabled switch keeps 404", func(t *testing.T) {
		disabledCfg := testConfig(t)
		disabledCfg.Dispatch.ResourcesDir = filepath.Join(t.TempDir(), "resources")
		disabledHandler := dispatch.NewServer(disabledCfg, dispatch.NewTokenStore(nil)).Handler()

		rec := httptest.NewRecorder()
		disabledHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/Resources/"+missingRel, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("disabled fallback status=%d, want 404", rec.Code)
		}
		if location := rec.Header().Get("Location"); location != "" {
			t.Fatalf("disabled fallback Location=%q, want empty", location)
		}
	})

	t.Run("illegal paths do not enter fallback", func(t *testing.T) {
		for _, target := range []string{
			"/Resources/",
			"/Resources/2026-10-24-12-00-58/%2e%2e/example.bundle",
			"/Resources/2026-10-24-12-00-58/%5Cexample.bundle",
		} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
			if rec.Code == http.StatusFound {
				t.Fatalf("illegal path %q status=302 Location=%q", target, rec.Header().Get("Location"))
			}
		}
	})
}

// TestHotUpdateReflectsOpenGM 校验热更接口的 GM 开关随配置变化
//
// TestHotUpdateReflectsOpenGM validates that the hot-update GM flag follows configuration
func TestHotUpdateReflectsOpenGM(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Server.OpenGM = true
	srv := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil))

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/client_hot_update", nil))
	var hot map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &hot); err != nil {
		t.Fatalf("hot_update json: %v", err)
	}
	if hot["open_gm"] != true || hot["isTestServer"] != false {
		t.Fatalf("unexpected hot_update flags: %+v", hot)
	}
}

// TestOAuthRedirectWhitelist 校验 OAuth 回跳参数拦截外部域名并放行本机与配置主机
//
// TestOAuthRedirectWhitelist validates that OAuth redirect parameters block external hosts and allow local and configured hosts
func TestOAuthRedirectWhitelist(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.TLSExtraHosts = []string{"example.com"}
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	// 合法回跳：相对路径、本机回环与配置中的额外主机
	//
	// Valid redirects: relative paths, loopback and configured extra hosts
	for _, target := range []string{
		"/loginSuccess.html",
		"/loginSuccess.html?uid=1",
		"http://localhost/loginSuccess.html",
		"https://127.0.0.1:443/loginCancel.html",
		"https://example.com/loginSuccess.html",
	} {
		t.Run("allow_"+target, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?successUrl="+url.QueryEscape(target), nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("trusted redirect %q status=%d body=%q", target, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), target) {
				t.Fatalf("trusted redirect %q not present in page", target)
			}
		})
	}

	// 非法回跳：任意外部域名、协议相对地址与 javascript 协议
	//
	// Invalid redirects: arbitrary external hosts, protocol-relative and javascript schemes
	for _, target := range []string{
		"https://evil.example.net/steal",
		"//evil.example.net/steal",
		"javascript:alert(1)",
		"http://user@evil.example.net/",
	} {
		t.Run("block_"+target, func(t *testing.T) {
			for _, key := range []string{"successUrl", "cancelUrl"} {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?"+key+"="+url.QueryEscape(target), nil))
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("untrusted %s %q status=%d, want 400", key, target, rec.Code)
				}
			}
		})
	}
}

// TestOAuthTokenSuffixNotLeaked 校验令牌查询串在外部绝对回跳时被剥离
//
// TestOAuthTokenSuffixNotLeaked validates that token query strings are stripped on absolute external redirects
func TestOAuthTokenSuffixNotLeaked(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.TLSExtraHosts = []string{"example.com"}
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?successUrl="+url.QueryEscape("https://example.com/loginSuccess.html"), nil))
	page := rec.Body.String()
	// 仅配置在 tls_extra_hosts 的主机不在 oauth_callback_hosts 白名单里，页面必须丢弃凭证查询串
	//
	// A host listed only in tls_extra_hosts is absent from the oauth_callback_hosts allowlist, so the page must drop the credential query
	if !strings.Contains(page, "const isRelative = !(customSuccess") || !strings.Contains(page, "const allowSuffix = false") {
		t.Fatalf("oauth page must guard token suffix on undeclared absolute redirects: %q", page)
	}
}

// TestOAuthTokenSuffixAllowedForCallbackHost 校验 oauth_callback_hosts 白名单内的回调域会收到凭证查询串
// PCSDKUI 依赖该查询串取回 uid 与 userToken，白名单就是运营方对该泄漏面的显式授权
//
// TestOAuthTokenSuffixAllowedForCallbackHost verifies that callback hosts inside oauth_callback_hosts receive the credential query
// PCSDKUI needs that query for uid and userToken, and the allowlist is the operator's explicit grant for that exposure
func TestOAuthTokenSuffixAllowedForCallbackHost(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.OAuthCallbackHosts = []string{"example.net"}
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?successUrl="+url.QueryEscape("https://example.net/loginSuccess.html"), nil))
	page := rec.Body.String()
	if !strings.Contains(page, "const allowSuffix = true") {
		t.Fatalf("oauth page must append the token suffix for a declared callback host: %q", page)
	}
}

// TestNoticeListArrayShape 校验空公告与有公告时 content 均为对象数组且权威字段齐全
//
// TestNoticeListArrayShape validates that content is an object array with all authoritative fields for empty and populated notices
func TestNoticeListArrayShape(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.Notices = []config.NoticeEntry{{
		NoticeID:         7,
		Title:            "example",
		Content:          []config.NoticeContentItem{{OrderID: 1, Text: "example"}},
		BeforeLoginPopup: true,
		IsPopup:          true,
		Priority:         3,
		Language:         "example",
	}}
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/get_notice_list", nil))
	var rsp struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rsp); err != nil {
		t.Fatalf("notice_list json: %v", err)
	}
	if len(rsp.Data) != 1 {
		t.Fatalf("notice_list len=%d body=%q", len(rsp.Data), rec.Body.String())
	}
	entry := rsp.Data[0]
	content, ok := entry["content"].([]any)
	if !ok || len(content) != 1 {
		t.Fatalf("content must be an array: %+v", entry)
	}
	item, ok := content[0].(map[string]any)
	if !ok || item["orderId"] != float64(1) || item["text"] != "example" {
		t.Fatalf("content item mismatch: %+v", entry["content"])
	}
	for _, key := range []string{
		"noticeId", "title", "startTime", "endTime", "lastUpdTime", "orderId",
		"beforeLoginPopup", "afterLoginPopup", "isPopup", "isMaintenance",
		"imageUrl", "imageHeight", "jumpType", "jumpValue", "channel",
		"oriNoticeId", "language", "condition", "priority", "refreshRedPoint", "todayOnceNotice",
	} {
		if _, ok := entry[key]; !ok {
			t.Fatalf("notice entry missing %q: %+v", key, entry)
		}
	}

	cfg.Dispatch.Notices = nil
	h = dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/get_notice_list", nil))
	if !strings.Contains(rec.Body.String(), `"data":[]`) {
		t.Fatalf("empty notice list must be a JSON array: %q", rec.Body.String())
	}
}

// TestLoginUrlListConfigured 校验已配置登录地址时按 loginUrl/name 输出
//
// TestLoginUrlListConfigured validates configured login URLs are emitted with loginUrl and name fields
func TestLoginUrlListConfigured(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.Dispatch.LoginURLs = []config.LoginURLEntry{{LoginURL: "/example-login", Name: "example"}}
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dispatch/get_login_url_list", nil))
	var rsp struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rsp); err != nil {
		t.Fatalf("login_url_list json: %v", err)
	}
	if len(rsp.Data) != 1 || rsp.Data[0]["loginUrl"] != "/example-login" || rsp.Data[0]["name"] != "example" {
		t.Fatalf("unexpected login_url_list response: %+v", rsp.Data)
	}
}

// TestMemorialSupplyMailDefault 校验纪念服补给邮件开关默认开启且可由 YAML 覆盖
//
// TestMemorialSupplyMailDefault validates that the memorial supply mail switch defaults on and is overridable from YAML
func TestMemorialSupplyMailDefault(t *testing.T) {
	t.Parallel()
	if !testConfig(t).Gameplay.MemorialSupplyMail {
		t.Fatal("memorial supply mail must default to enabled")
	}
	path := filepath.Join(t.TempDir(), "example.yaml")
	body := []byte("gameplay:\n  memorial_supply_mail: false\n")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Gameplay.MemorialSupplyMail {
		t.Fatal("memorial supply mail must honor explicit false from YAML")
	}
}

// TestCheckTokenRequiresToken 验证 checkToken 在缺少全部令牌参数时返回 valid:false
// 三个参数全缺失、部分缺失但为空串、以及未知令牌三种情形都返回 valid:false
//
// TestCheckTokenRequiresToken verifies checkToken returns valid:false when all token parameters are missing
// Missing all three parameters, empty strings, and unknown tokens all return valid:false
func TestCheckTokenRequiresToken(t *testing.T) {
	t.Parallel()
	tokens := dispatch.NewTokenStore(nil)
	acc, err := tokens.IssueOrGet("example")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	h := dispatch.NewServer(testConfig(t), tokens).Handler()

	for _, path := range []string{
		"/openCenter/checkToken",
		"/openCenter/checkToken?token=",
		"/openCenter/checkToken?userToken=&authToken=",
		"/openCenter/checkToken?token=example-unknown-token",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			var rsp struct {
				Status bool           `json:"status"`
				Data   map[string]any `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &rsp); err != nil {
				t.Fatalf("checkToken json: %v", err)
			}
			if rsp.Data["valid"] != false {
				t.Fatalf("checkToken %q returned valid=%v, want false: %s", path, rsp.Data["valid"], rec.Body.String())
			}
		})
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openCenter/checkToken?token="+url.QueryEscape(acc.Token), nil))
	var okRsp struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &okRsp); err != nil {
		t.Fatalf("valid checkToken json: %v", err)
	}
	if okRsp.Data["valid"] != true {
		t.Fatalf("valid token returned valid=%v, want true: %s", okRsp.Data["valid"], rec.Body.String())
	}
}

// TestAuthenticateWithoutAccountStoreRejected 验证 TokenStore(nil) 时密码认证返回错误而非自动建号
// 配置无账号存储时任何非空密码都不得绕过认证签发令牌
//
// TestAuthenticateWithoutAccountStoreRejected verifies password authentication errors out when no account store is configured
// With a nil account store, no non-empty password may bypass authentication and obtain a token
func TestAuthenticateWithoutAccountStoreRejected(t *testing.T) {
	t.Parallel()
	tokens := dispatch.NewTokenStore(nil)
	acc, err := tokens.Authenticate("example", "example-wrong-password")
	if err == nil {
		t.Fatalf("authenticate without account store succeeded: %+v", acc)
	}
	if acc != nil {
		t.Fatalf("authenticate without account store returned a session: %+v", acc)
	}

	list, err := tokens.ListAccounts()
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("authenticate created %d accounts: %+v", len(list), list)
	}
}

// TestAPILoginWithoutAccountStoreRejected 验证无账号存储时 /api/login 返回失败响应
// 经 HTTP 路由确认错误密码无法通过登录端点换取令牌
//
// TestAPILoginWithoutAccountStoreRejected verifies /api/login returns a failure response without an account store
// It confirms the HTTP route cannot exchange a wrong password for a token
func TestAPILoginWithoutAccountStoreRejected(t *testing.T) {
	t.Parallel()
	h := dispatch.NewServer(testConfig(t), dispatch.NewTokenStore(nil)).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login",
		bytes.NewBufferString(`{"username":"example","password":"example-wrong-password"}`)))
	var rsp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rsp); err != nil {
		t.Fatalf("api/login json: %v", err)
	}
	if rsp["success"] != false {
		t.Fatalf("api/login without store must fail, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "successUrl") {
		t.Fatalf("api/login without store must not issue a token: %s", rec.Body.String())
	}
}

// TestDispatchMobileVersionAndLANHostAdaptation 验证移动端上报独立版本号及局域网来源时的自动适配
//
// TestDispatchMobileVersionAndLANHostAdaptation verifies version echo and LAN IP rewriting for mobile clients
func TestDispatchMobileVersionAndLANHostAdaptation(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	h := dispatch.NewServer(cfg, dispatch.NewTokenStore(nil)).Handler()

	form := url.Values{}
	form.Set("version", "2026-10-24-14-25-51")
	form.Set("os", "2")
	form.Set("accountType", "18888")

	req := httptest.NewRequest(http.MethodPost, "/dispatch/client_hot_update", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.168.1.50:54321"
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{
		IP:   net.ParseIP("192.168.1.10"),
		Port: 18881,
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var hot map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &hot); err != nil {
		t.Fatalf("hot_update json: %v", err)
	}
	wantVer := "2026-10-24-14-25-51_2026-11-25-17-28-26"
	if hot["currentVersion"] != wantVer {
		t.Fatalf("hot_update currentVersion = %v, want %s", hot["currentVersion"], wantVer)
	}
	if hot["hotOssUrl"] != "http://192.168.1.10:18881/Resources" {
		t.Fatalf("hot_update hotOssUrl = %v, want LAN URL", hot["hotOssUrl"])
	}

	regReq := httptest.NewRequest(http.MethodPost, "/dispatch/region_info", strings.NewReader(form.Encode()))
	regReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	regReq.RemoteAddr = "192.168.1.50:54322"
	regReq = regReq.WithContext(context.WithValue(regReq.Context(), http.LocalAddrContextKey, &net.TCPAddr{
		IP:   net.ParseIP("192.168.1.10"),
		Port: 18881,
	}))
	regRec := httptest.NewRecorder()
	h.ServeHTTP(regRec, regReq)
	var reg map[string]any
	if err := json.Unmarshal(regRec.Body.Bytes(), &reg); err != nil {
		t.Fatalf("region_info json: %v", err)
	}
	if reg["currentVersion"] != wantVer || reg["gate_tcp_ip"] != "192.168.1.10" || reg["photo_share_cdn_url"] != "http://192.168.1.10:18881/photo" {
		t.Fatalf("unexpected LAN region_info: %+v", reg)
	}

	initRec := httptest.NewRecorder()
	h.ServeHTTP(initRec, httptest.NewRequest(http.MethodPost, "/v2/system/init", nil))
	var initRsp map[string]any
	if err := json.Unmarshal(initRec.Body.Bytes(), &initRsp); err != nil {
		t.Fatalf("v2/system/init json: %v", err)
	}
	if initRsp["result"] != true {
		t.Fatalf("unexpected v2/system/init response: %+v", initRsp)
	}
}

// TestDispatchAndroidVersionAndPCDefault 验证安卓 os=1 与 PC 缺省的 currentVersion 解析
// 安卓补丁版本按 os 替换，程序版本继续回显客户端上报值，PC 缺省保持配置值
//
// TestDispatchAndroidVersionAndPCDefault verifies currentVersion resolution for Android os=1 and the PC default
// The Android patch version is replaced by os while the program version echoes the client, and the PC default keeps the configured value
func TestDispatchAndroidVersionAndPCDefault(t *testing.T) {
	t.Parallel()
	h := dispatch.NewServer(testConfig(t), dispatch.NewTokenStore(nil)).Handler()

	form := url.Values{}
	form.Set("version", "2026-10-24-14-26-45")
	form.Set("os", "1")
	form.Set("accountType", "17777")

	req := httptest.NewRequest(http.MethodPost, "/dispatch/client_hot_update", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var hot map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &hot); err != nil {
		t.Fatalf("hot_update json: %v", err)
	}
	wantAndroid := "2026-10-24-14-26-45_2026-11-25-17-28-15"
	if hot["currentVersion"] != wantAndroid {
		t.Fatalf("hot_update currentVersion = %v, want %s", hot["currentVersion"], wantAndroid)
	}

	regReq := httptest.NewRequest(http.MethodPost, "/dispatch/region_info", strings.NewReader(form.Encode()))
	regReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	regRec := httptest.NewRecorder()
	h.ServeHTTP(regRec, regReq)
	var reg map[string]any
	if err := json.Unmarshal(regRec.Body.Bytes(), &reg); err != nil {
		t.Fatalf("region_info json: %v", err)
	}
	if reg["currentVersion"] != wantAndroid {
		t.Fatalf("region_info currentVersion = %v, want %s", reg["currentVersion"], wantAndroid)
	}

	pcForm := url.Values{}
	pcForm.Set("version", "2026-10-24-12-00-58")
	pcForm.Set("os", "0")
	pcForm.Set("accountType", "16666")
	pcReq := httptest.NewRequest(http.MethodPost, "/dispatch/client_hot_update", strings.NewReader(pcForm.Encode()))
	pcReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	pcRec := httptest.NewRecorder()
	h.ServeHTTP(pcRec, pcReq)
	var pcHot map[string]any
	if err := json.Unmarshal(pcRec.Body.Bytes(), &pcHot); err != nil {
		t.Fatalf("pc hot_update json: %v", err)
	}
	wantPC := "2026-10-24-12-00-58_2026-11-25-17-28-12"
	if pcHot["currentVersion"] != wantPC {
		t.Fatalf("pc hot_update currentVersion = %v, want %s", pcHot["currentVersion"], wantPC)
	}
}

// TestMobileSDKv2LoginAndVisitorFlow 验证 QuickSDK Mobile v2 游客注册、账号登录与令牌解析闭环
//
// TestMobileSDKv2LoginAndVisitorFlow verifies QuickSDK Mobile v2 visitor/login responses and TokenStore resolution
func TestMobileSDKv2LoginAndVisitorFlow(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	tokens := dispatch.NewTokenStore(nil)
	h := dispatch.NewServer(cfg, tokens).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v2/user/registerVisitor?productCode=test", nil))
	var visRsp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &visRsp); err != nil {
		t.Fatalf("registerVisitor json: %v", err)
	}
	if visRsp["result"] != true {
		t.Fatalf("registerVisitor failed: %+v", visRsp)
	}
	visData := visRsp["data"].(map[string]any)
	visUser := visData["user_data"].(map[string]any)
	visTok, _ := visUser["token"].(string)
	if visTok == "" || visUser["isGuest"] != "1" || visUser["username"] != "ios_visitor" {
		t.Fatalf("unexpected registerVisitor user_data: %+v", visUser)
	}
	if acc, ok := tokens.ResolveByToken(visTok); !ok || acc.Username != "ios_visitor" {
		t.Fatalf("registerVisitor token not resolvable: ok=%v acc=%+v", ok, acc)
	}

	cfg.Dispatch.MobileDefaultAccount = "example_mobile"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v2/user/loginByName?productCode=test", nil))
	var loginRsp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &loginRsp); err != nil {
		t.Fatalf("loginByName json: %v", err)
	}
	loginUser := loginRsp["data"].(map[string]any)["user_data"].(map[string]any)
	loginTok, _ := loginUser["token"].(string)
	if loginUser["username"] != "example_mobile" || loginUser["isGuest"] != "0" {
		t.Fatalf("unexpected loginByName user_data: %+v", loginUser)
	}
	if acc, ok := tokens.ResolveByToken(loginTok); !ok || acc.Username != "example_mobile" {
		t.Fatalf("loginByName token not resolvable: ok=%v acc=%+v", ok, acc)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v2/auth/asyUonline?productCode=test", nil))
	var onlineRsp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &onlineRsp); err != nil {
		t.Fatalf("asyUonline json: %v", err)
	}
	if onlineRsp["result"] != true {
		t.Fatalf("unexpected asyUonline response: %+v", onlineRsp)
	}
}

// TestOAuthLoginFailureStaysOnPage 校验登录失败分支只在页面展示消息且无自动跳转语句
// TestOAuthLoginFailureStaysOnPage verifies that login failures stay on the page with no automatic redirect statement
func TestOAuthLoginFailureStaysOnPage(t *testing.T) {
	t.Parallel()
	h := dispatch.NewServer(testConfig(t), dispatch.NewTokenStore(nil)).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?cancelUrl="+url.QueryEscape("/loginCancel.html"), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("oauth page status=%d", rec.Code)
	}
	page := rec.Body.String()

	// 失败分支只调用 showLoginError，分支内不含跳转语句
	//
	// The failure branch only calls showLoginError and contains no redirect statement
	idx := strings.Index(page, "} else {")
	if idx < 0 {
		t.Fatalf("login failure branch not found: %q", page)
	}
	failBlock := page[idx:]
	if end := strings.Index(failBlock, "}\n}"); end >= 0 {
		failBlock = failBlock[:end]
	}
	if strings.Contains(failBlock, "window.location.href") || strings.Contains(failBlock, "customCancel") {
		t.Fatalf("failure branch must not redirect: %q", failBlock)
	}
	if !strings.Contains(failBlock, "showLoginError(errEl, data.msg)") {
		t.Fatalf("failure branch must display data.msg: %q", failBlock)
	}

	for _, want := range []string{
		"account not found; create one via server console",
		"incorrect password",
		"invalid request body",
		"账号不存在",
		"密码错误",
		"请求体非法",
		"Account not found",
		"Incorrect password",
		"Invalid request body",
		"errEl.title = msg",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("oauth page missing %q", want)
		}
	}
}

// TestOAuthCancelRequiresExplicitClick 校验取消跳转只由取消按钮的点击函数触发
//
// TestOAuthCancelRequiresExplicitClick verifies that cancel redirects are triggered only by the cancel button handler
func TestOAuthCancelRequiresExplicitClick(t *testing.T) {
	t.Parallel()
	h := dispatch.NewServer(testConfig(t), dispatch.NewTokenStore(nil)).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?cancelUrl="+url.QueryEscape("/loginCancel.html"), nil))
	page := rec.Body.String()

	if !strings.Contains(page, `<button id="cancelBtn" class="cancel" type="button" onclick="doCancel()">Cancel / 取消</button>`) {
		t.Fatalf("oauth page must render the cancel button: %q", page)
	}
	if !strings.Contains(page, "function doCancel() {\n  if (customCancel) { window.location.href = customCancel; }\n}") {
		t.Fatalf("cancel redirect must live in the explicit click handler: %q", page)
	}
	if !strings.Contains(page, `const customCancel = "/loginCancel.html";`) {
		t.Fatalf("cancel target not injected: %q", page)
	}
	if got := strings.Count(page, "window.location.href"); got != 2 {
		t.Fatalf("expected only success and explicit cancel redirects, got %d", got)
	}
}

// TestOAuthCancelButtonOmittedWithoutCancelURL 校验未提供 cancelUrl 时页面不渲染取消按钮
//
// TestOAuthCancelButtonOmittedWithoutCancelURL verifies that no cancel button is rendered when cancelUrl is absent
func TestOAuthCancelButtonOmittedWithoutCancelURL(t *testing.T) {
	t.Parallel()
	h := dispatch.NewServer(testConfig(t), dispatch.NewTokenStore(nil)).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?successUrl="+url.QueryEscape("/loginSuccess.html"), nil))
	page := rec.Body.String()
	if strings.Contains(page, `id="cancelBtn"`) || strings.Contains(page, "Cancel / 取消") {
		t.Fatalf("oauth page must omit the cancel button without cancelUrl: %q", page)
	}
	if !strings.Contains(page, `const customCancel = "";`) {
		t.Fatalf("empty cancel target not injected: %q", page)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?successUrl="+url.QueryEscape("/loginSuccess.html")+"&cancelUrl="+url.QueryEscape("/loginCancel.html"), nil))
	if !strings.Contains(rec.Body.String(), `id="cancelBtn"`) {
		t.Fatalf("oauth page must render the cancel button with cancelUrl: %q", rec.Body.String())
	}
}

// TestOAuthCancelURLJSONEscaped 校验 cancelUrl 中的引号经 JSON 转义后注入页面脚本
//
// TestOAuthCancelURLJSONEscaped verifies that quotes in cancelUrl are JSON-escaped before injection into the page script
func TestOAuthCancelURLJSONEscaped(t *testing.T) {
	t.Parallel()
	h := dispatch.NewServer(testConfig(t), dispatch.NewTokenStore(nil)).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi/oauth?cancelUrl="+url.QueryEscape(`/loginCancel.html?note="example"`), nil))
	page := rec.Body.String()
	if !strings.Contains(page, `const customCancel = "/loginCancel.html?note=\"example\"";`) {
		t.Fatalf("cancel target must stay JSON-escaped: %q", page)
	}
	if !strings.Contains(page, `id="cancelBtn"`) {
		t.Fatalf("escaped cancel target must still render the cancel button: %q", page)
	}
}
