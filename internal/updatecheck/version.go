// 本文件用 golang.org/x/mod/semver 对 CI 注入的版本字符串做语义化版本比较，不自行解析也不访问网络
// 调用前去掉首尾空白并补 v 前缀，0.1.4-beta5-gabc1234 的预发布段是合法 semver 标识符，无需改写
// 两个 commit 构建之间的先后按预发布段字符串字典序判定，不代表真实提交时间，这个差异只在核心版本与 beta 计数相同时才影响结果
//
// This file compares CI-injected version strings with golang.org/x/mod/semver instead of a hand-rolled parser and without network access
// Inputs are trimmed and prefixed with v, and the prerelease of 0.1.4-beta5-gabc1234 is already a valid semver identifier requiring no rewrite
// Two commit builds are ordered by the prerelease string lexicographically rather than real commit time, which only matters when the core version and beta count match
package updatecheck

import (
	"fmt"
	"strings"

	"golang.org/x/mod/semver"
)

// canonicalVersion 去掉首尾空白并补 v 前缀，已有 v 前缀时原样返回
//
// canonicalVersion trims surrounding whitespace and adds a v prefix, leaving an existing v prefix unchanged
func canonicalVersion(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "v") || strings.HasPrefix(s, "V") {
		return "v" + s[1:]
	}
	return "v" + s
}

// Compare 按语义化版本新旧返回 -1、0 或 1，任一输入非法时返回错误
// 合法输入包括 0.1.0 这类普通 tag 与 0.1.4-beta5-gabc1234 这类 CI 版本，核心版本按数字比较
// 预发布版本低于同名正式版，其余按 semver 预发布规则比较，非法输入不参与大小判定
//
// Compare returns -1, 0, or 1 by semantic version order and returns an error when either input is invalid
// Valid inputs include plain tags such as 0.1.0 and CI versions such as 0.1.4-beta5-gabc1234, with core versions compared numerically
// A prerelease ranks below the matching release, other cases follow semver prerelease rules, and invalid inputs are not ordered
func Compare(a, b string) (int, error) {
	va, vb := canonicalVersion(a), canonicalVersion(b)
	if !semver.IsValid(va) {
		return 0, fmt.Errorf("compare %q: invalid semantic version", a)
	}
	if !semver.IsValid(vb) {
		return 0, fmt.Errorf("compare %q: invalid semantic version", b)
	}
	return semver.Compare(va, vb), nil
}
