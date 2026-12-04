// 本文件从配置给出的地址读取上游最新版本，不内置任何地址或仓库名
// Fetch 从 JSON 对象取 tag_name，FetchTagFromReleasePage 从重定向后的 URL 路径取 tag，都不读取 release 正文
// 每个函数只允许一次 GET 请求，无重试，超时由传入的 context 控制
// 返回的错误只用于日志提示，调用方不得因抓取失败改变启动流程
//
// This file reads the latest upstream version from configured endpoints, with no built-in address or repository name
// Fetch takes tag_name from a JSON object and FetchTagFromReleasePage takes the tag from the redirected URL path, neither reads the release body
// Each function performs at most one GET request with no retries, and timeouts come from the caller's context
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
//
// maxResponseBytes caps the response body of a single request so an abnormal upstream cannot return an oversized payload
const maxResponseBytes = 1 << 20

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

// FetchTagFromReleasePage 用默认重定向规则请求页面地址，并从最终 URL 的 /releases/tag/ 后取 tag
// 最终地址的主机必须与配置页面地址一致，路径不含 /releases/tag/ 时报错，例如无 release 时跳到 /releases 的情况
// 只关闭响应体不读正文，tag 为空或地址无法解析时报错，不做重试
//
// FetchTagFromReleasePage requests the page URL with default redirect rules and takes the tag after /releases/tag/ in the final URL
// The final URL host must match the configured page host, and a path without /releases/tag/ is an error, such as a redirect to /releases when no release exists
// Only the response body is closed without reading it, and an empty tag or unparsable address is an error with no retry
func FetchTagFromReleasePage(ctx context.Context, client *http.Client, pageURL string) (string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", fmt.Errorf("build release page request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request release page: %w", err)
	}
	defer resp.Body.Close()

	configured, err := url.Parse(pageURL)
	if err != nil {
		return "", fmt.Errorf("parse release page URL: %w", err)
	}
	if resp.Request == nil || resp.Request.URL == nil {
		return "", fmt.Errorf("release page response has no final URL")
	}
	final := resp.Request.URL
	if !strings.EqualFold(final.Host, configured.Host) {
		return "", fmt.Errorf("release page redirected to a different host")
	}
	idx := strings.Index(final.Path, "/releases/tag/")
	if idx < 0 {
		return "", fmt.Errorf("release page final URL has no release tag")
	}
	tag := path.Base(strings.TrimSuffix(final.Path[idx+len("/releases/tag/"):], "/"))
	if tag == "" || tag == "." || tag == "/" {
		return "", fmt.Errorf("release page final URL has empty release tag")
	}
	return tag, nil
}
