// 本文件从配置给出的地址读取上游最新版本，不内置任何地址或仓库名
// Fetch 从 JSON 对象取 tag_name，FetchTagFromReleasePage 从重定向的 Location 路径取 tag，都不读取 release 正文
// FetchTagFromReleasePage 不自动跟随重定向，Location 命中 /releases/tag/ 后直接解析 tag，不请求目标 HTML 页
// Fetch 只发一次 GET，FetchTagFromReleasePage 最多手动跟随 maxReleaseRedirects 次同主机重定向，都不重试
// 返回的错误只用于日志提示，调用方不得因抓取失败改变启动流程
//
// This file reads the latest upstream version from configured endpoints, with no built-in address or repository name
// Fetch takes tag_name from a JSON object and FetchTagFromReleasePage takes the tag from a redirect Location path, neither reads the release body
// FetchTagFromReleasePage disables automatic redirects, parses the tag once a Location hits /releases/tag/, and does not request the target HTML page
// Fetch sends one GET, FetchTagFromReleasePage manually follows at most maxReleaseRedirects same-host redirects, and neither retries
// Returned errors are only for log messages and callers must not change the startup flow because of a fetch failure
package updatecheck

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// maxResponseBytes 限制单次读取的响应体大小，避免异常上游返回过大内容
// maxReleaseRedirects 限制发布页手动跟随的同主机重定向次数，超过后按错误处理
// updateCheckUserAgent 是更新检查请求的标识，GitHub API 缺少该头时返回 403
//
// maxResponseBytes caps the response body of a single request so an abnormal upstream cannot return an oversized payload
// maxReleaseRedirects caps the same-host redirects followed manually for a release page and reports an error beyond it
// updateCheckUserAgent identifies update check requests, and the GitHub API returns 403 when the header is missing
const (
	maxResponseBytes     = 1 << 20
	maxReleaseRedirects  = 10
	updateCheckUserAgent = "OpenField"
)

// Fetch 用 client 对 url 发起一次 GET 并解析 tag_name，返回上游版本字符串
// 状态码非 2xx、空 tag_name、JSON 解析失败与读失败都按错误处理，不返回重试
//
// Fetch performs one GET through client against url and parses tag_name, returning the upstream version string
// Non-2xx status, an empty tag_name, JSON parsing failures, and read failures are all returned as errors with no retry
func Fetch(ctx context.Context, client *http.Client, url string) (string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("build update check request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", updateCheckUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request update check: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("update check status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read update check response: %w", err)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("parse update check response: %w", err)
	}
	tag := strings.TrimSpace(payload.TagName)
	if tag == "" {
		return "", fmt.Errorf("update check response has empty tag_name")
	}
	return tag, nil
}

// FetchTagFromReleasePage 禁止自动跟随重定向，手动处理同主机的 3xx Location，并从 /releases/tag/ 后取 tag
// Location 一旦命中 /releases/tag/ 就直接返回 tag，不再请求该地址，避免拉取整个 GitHub HTML 页面
// 中间地址的主机必须与配置页面地址一致，路径不含 /releases/tag/ 时报错，例如无 release 时跳到 /releases 的情况
// 未重定向或 3xx 响应缺少 Location 时，按最终响应的 URL 解析 tag
// 只关闭响应体不读正文，tag 为空或地址无法解析时报错，不做重试
//
// FetchTagFromReleasePage disables automatic redirects, handles same-host 3xx Location values manually, and takes the tag after /releases/tag/
// Once a Location hits /releases/tag/, it returns the tag without requesting that address, avoiding a full GitHub HTML page download
// Intermediate addresses must stay on the configured page host, and a path without /releases/tag/ is an error, such as a redirect to /releases when no release exists
// Without a redirect, or when a 3xx response has no Location, the final response URL is parsed instead
// Only the response body is closed without reading it, and an empty tag or unparsable address is an error with no retry
func FetchTagFromReleasePage(ctx context.Context, client *http.Client, pageURL string) (string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	configured, err := url.Parse(pageURL)
	if err != nil {
		return "", fmt.Errorf("parse release page URL: %w", err)
	}

	// 只改浅拷贝上的 CheckRedirect，保留调用方传入的 Transport 与超时设置
	//
	// Only CheckRedirect changes on a shallow copy, preserving the caller's Transport and timeout settings
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	current := pageURL
	for redirects := 0; ; redirects++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			return "", fmt.Errorf("build release page request: %w", err)
		}
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		req.Header.Set("User-Agent", updateCheckUserAgent)

		resp, err := noRedirect.Do(req)
		if err != nil {
			return "", fmt.Errorf("request release page: %w", err)
		}
		if resp.Request == nil || resp.Request.URL == nil {
			resp.Body.Close()
			return "", fmt.Errorf("release page response has no final URL")
		}
		final := resp.Request.URL
		location := resp.Header.Get("Location")
		resp.Body.Close()

		if !strings.EqualFold(final.Host, configured.Host) {
			return "", fmt.Errorf("release page redirected to a different host")
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && location != "" {
			next, err := final.Parse(location)
			if err != nil {
				return "", fmt.Errorf("parse release page redirect: %w", err)
			}
			if !strings.EqualFold(next.Host, configured.Host) {
				return "", fmt.Errorf("release page redirected to a different host")
			}
			if strings.Contains(next.Path, "/releases/tag/") {
				return releaseTag(next)
			}
			if redirects >= maxReleaseRedirects {
				return "", fmt.Errorf("release page redirected too many times")
			}
			current = next.String()
			continue
		}
		return releaseTag(final)
	}
}

// releaseTag 从 URL 路径的 /releases/tag/ 后取最后一段作为 tag，路径缺失或结果为空时报错
//
// releaseTag takes the last segment after /releases/tag/ in the URL path and reports an error when the segment is missing or empty
func releaseTag(u *url.URL) (string, error) {
	idx := strings.Index(u.Path, "/releases/tag/")
	if idx < 0 {
		return "", fmt.Errorf("release page final URL has no release tag")
	}
	tag := path.Base(strings.TrimSuffix(u.Path[idx+len("/releases/tag/"):], "/"))
	if tag == "" || tag == "." || tag == "/" {
		return "", fmt.Errorf("release page final URL has empty release tag")
	}
	return tag, nil
}
