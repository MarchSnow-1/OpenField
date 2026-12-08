// 本文件验证服务端控制台 op、deop、perm 命令的参数校验、权限往返与单语输出
// 测试使用临时 SQLite 数据库与 example 占位 UID，沿用现有内存桩 Target
//
// This file tests the server console op, deop, and perm commands for argument validation, permission round trips, and single-language output
// Tests use a temporary SQLite database and example placeholder uids with the existing in-memory Target stub
package console_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"openfield/internal/console"
	"openfield/internal/permission"
	"openfield/internal/store"
)

func permissionConsole(t *testing.T) (*console.Console, *permission.Manager) {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := permission.New(st)
	return console.NewWithLanguageAndPermissions(&stubTarget{}, "en-US", m), m
}

func TestConsolePermissionCommands(t *testing.T) {
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100001)

	for _, line := range []string{"op", "deop", "perm 100001 100002", "op 0", "deop nope", "perm 0"} {
		out, quit := c.Execute(line)
		if quit || !strings.Contains(out, "Usage:") && !strings.Contains(out, "Invalid uid") {
			t.Fatalf("line %q: expected usage or invalid uid hint, got %q quit=%v", line, out, quit)
		}
		if strings.Contains(out, "用法") {
			t.Fatalf("line %q: unexpected Chinese text in en-US output %q", line, out)
		}
	}

	out, quit := c.Execute("op 100001")
	if quit || !strings.Contains(out, "Granted admin to uid=100001") || strings.Contains(out, "已授权") {
		t.Fatalf("unexpected op output: %q quit=%v", out, quit)
	}
	has, err := m.Has(ctx, uid, permission.ChatMuteNodeID)
	if err != nil || !has {
		t.Fatalf("inherited chat mute after op: has=%v err=%v", has, err)
	}

	out, quit = c.Execute("perm 100001")
	if quit || !strings.Contains(out, "id=admin") || !strings.Contains(out, "Granted nodes") || strings.Contains(out, "已授予权限") {
		t.Fatalf("unexpected perm uid output: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("deop 100001")
	if quit || !strings.Contains(out, "Revoked admin from uid=100001") || strings.Contains(out, "已撤销") {
		t.Fatalf("unexpected deop output: %q quit=%v", out, quit)
	}
	has, err = m.Has(ctx, uid, permission.RootNodeID)
	if err != nil || has {
		t.Fatalf("admin after deop: has=%v err=%v", has, err)
	}
	out, quit = c.Execute("perms 100001")
	if quit || !strings.Contains(out, "has no granted nodes") || strings.Contains(out, "没有直接授予") {
		t.Fatalf("unexpected empty perm output: %q quit=%v", out, quit)
	}
}

func TestConsolePermissionTreeAndHelp(t *testing.T) {
	c, _ := permissionConsole(t)

	out, quit := c.Execute("perm")
	if quit || !strings.Contains(out, "Permission tree") || strings.Contains(out, "权限树") ||
		!strings.Contains(out, "id=chat.mute") || !strings.Contains(out, "parent=chat") {
		t.Fatalf("unexpected perm tree output: %q quit=%v", out, quit)
	}
	for _, line := range []string{"help op", "help deop", "help perm", "help perms"} {
		out, quit = c.Execute(line)
		if quit || !strings.Contains(out, "Usage:") || strings.Contains(out, "用法") {
			t.Fatalf("line %q: unexpected help output %q quit=%v", line, out, quit)
		}
	}
	out, quit = c.Execute("help give")
	if quit || !strings.Contains(out, "Valid arguments") {
		t.Fatalf("existing help entry changed: %q quit=%v", out, quit)
	}
}

// TestConsolePermissionNodeNamesLocalized 验证权限树与授予列表的节点名只输出当前语言，不出现中英并排
// 内置节点名来自 i18n 表，各支持语言只取对应一侧，任一语言都不应包含其他语言的文字
//
// TestConsolePermissionNodeNamesLocalized verifies permission tree and grant listings render node names in one language only
// Built-in node names come from the i18n tables, and no supported language may contain text from another
func TestConsolePermissionNodeNamesLocalized(t *testing.T) {
	c, _ := permissionConsole(t)
	if out, _ := c.Execute("op 100001"); !strings.Contains(out, "Granted admin to uid=100001") {
		t.Fatalf("seed admin failed: %q", out)
	}

	out, quit := c.Execute("perm")
	if quit || !strings.Contains(out, "Authorized administrator") || !strings.Contains(out, "Chat mute") {
		t.Fatalf("en-US tree missing localized names: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "授权管理员") || strings.Contains(out, "聊天禁言") || strings.Contains(out, "/") {
		t.Fatalf("en-US tree leaked Chinese or slash-joined text: %q", out)
	}

	out, quit = c.Execute("perm 100001")
	if quit || !strings.Contains(out, "Authorized administrator") {
		t.Fatalf("en-US grant list missing localized name: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "授权管理员") {
		t.Fatalf("en-US grant list leaked Chinese text: %q", out)
	}

	if out, _ := c.Execute("language zh-Hans"); !strings.Contains(out, "zh-Hans") {
		t.Fatalf("switch language: %q", out)
	}
	out, quit = c.Execute("perm")
	if quit || !strings.Contains(out, "授权管理员") || !strings.Contains(out, "聊天禁言") {
		t.Fatalf("zh-Hans tree missing localized names: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "Authorized administrator") || strings.Contains(out, "Chat mute") || strings.Contains(out, "/") {
		t.Fatalf("zh-Hans tree leaked English or slash-joined text: %q", out)
	}

	if out, _ := c.Execute("language zh-Hant"); !strings.Contains(out, "zh-Hant") {
		t.Fatalf("switch language: %q", out)
	}
	out, quit = c.Execute("perm")
	if quit || !strings.Contains(out, "授權管理員") || !strings.Contains(out, "聊天禁言") {
		t.Fatalf("zh-Hant tree missing localized names: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "授权管理员") || strings.Contains(out, "Authorized administrator") || strings.Contains(out, "/") {
		t.Fatalf("zh-Hant tree leaked other-language or slash-joined text: %q", out)
	}

	if out, _ := c.Execute("language ja-JP"); !strings.Contains(out, "ja-JP") {
		t.Fatalf("switch language: %q", out)
	}
	out, quit = c.Execute("perm")
	if quit || !strings.Contains(out, "権限管理者") || !strings.Contains(out, "チャットミュート") {
		t.Fatalf("ja-JP tree missing localized names: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "授權管理員") || strings.Contains(out, "Authorized administrator") || strings.Contains(out, "/") {
		t.Fatalf("ja-JP tree leaked other-language or slash-joined text: %q", out)
	}
}

// TestConsolePermissionOutputHasNoFormatArtifacts 验证权限输出不出现 fmt 的缺失或多余参数标记
// 模板占位符数量与调用参数数量不一致时会渲染出 %!d 或 %!(EXTRA 标记，用户可见输出不应包含它们
//
// TestConsolePermissionOutputHasNoFormatArtifacts verifies permission output contains no fmt missing or extra argument markers
// A mismatch between template placeholders and call arguments renders %!d or %!(EXTRA markers, which user-facing output must not contain
func TestConsolePermissionOutputHasNoFormatArtifacts(t *testing.T) {
	c, _ := permissionConsole(t)
	lines := []string{
		"op 100001", "perm", "perm 100001", "perm 0", "perm abc", "op 0", "op", "deop", "deop nope",
		"help op", "help deop", "help perm", "deop 100001", "perm 100001", "op 100002",
	}
	for _, line := range lines {
		out, _ := c.Execute(line)
		if strings.Contains(out, "%!") || strings.Contains(out, "EXTRA") || strings.Contains(out, "MISSING") {
			t.Fatalf("line %q produced format artifacts: %q", line, out)
		}
	}
}

// TestConsolePermissionRootHelpListsCommands 验证根 help 列表里能看到三个权限命令
// 子命令详情由 permissionHelp 渲染，根列表缺项时用户无法发现这些命令
//
// TestConsolePermissionRootHelpListsCommands verifies the root help list shows the three permission commands
// Detailed topics come from permissionHelp, and a missing root entry hides these commands from users
func TestConsolePermissionRootHelpListsCommands(t *testing.T) {
	c, _ := permissionConsole(t)
	out, quit := c.Execute("help")
	if quit {
		t.Fatalf("help requested shutdown")
	}
	for _, want := range []string{"op <uid>", "deop <uid>", "perm [uid]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("root help missing %q:\n%s", want, out)
		}
	}

	if out, _ := c.Execute("language zh-Hans"); !strings.Contains(out, "zh-Hans") {
		t.Fatalf("switch language: %q", out)
	}
	out, _ = c.Execute("help")
	for _, want := range []string{"op <uid>", "deop <uid>", "perm [uid]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("zh-Hans root help missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Grant the built-in administrator") {
		t.Fatalf("zh-Hans root help leaked English permission text:\n%s", out)
	}
}

// TestConsolePermissionCompletion 验证 Tab 补全能补出权限命令与 help 主题
//
// TestConsolePermissionCompletion verifies Tab completion offers the permission commands and their help topics
func TestConsolePermissionCompletion(t *testing.T) {
	for _, want := range []string{"op", "deop", "perm", "perms", "permissions"} {
		if comp := console.CompleteAt(want, len([]rune(want))); !containsMatch(comp.Matches, want) {
			t.Fatalf("first word %q not completed: %v", want, comp.Matches)
		}
		if comp := console.CompleteAt("help "+want, len([]rune("help "+want))); !containsMatch(comp.Matches, want) {
			t.Fatalf("help topic %q not completed: %v", want, comp.Matches)
		}
	}
	if comp := console.CompleteAt("perm gr", len([]rune("perm gr"))); !containsMatch(comp.Matches, "grant") {
		t.Fatalf("perm subcommand grant not completed: %v", comp.Matches)
	}
	if comp := console.CompleteAt("perm grant 100001 chat.m", len([]rune("perm grant 100001 chat.m"))); !containsMatch(comp.Matches, "chat.mute") {
		t.Fatalf("permission node not completed: %v", comp.Matches)
	}
}

// TestConsolePermissionNodeGrantRevoke 验证 perm grant/revoke 能授予与撤销细粒度节点
//
// TestConsolePermissionNodeGrantRevoke verifies perm grant/revoke grants and revokes a fine-grained node
func TestConsolePermissionNodeGrantRevoke(t *testing.T) {
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100001)
	out, quit := c.Execute("perm grant 100001 chat.mute")
	if quit || !strings.Contains(out, "chat.mute") {
		t.Fatalf("unexpected perm grant output: %q quit=%v", out, quit)
	}
	has, err := m.Has(ctx, uid, permission.ChatMuteNodeID)
	if err != nil || !has {
		t.Fatalf("chat.mute after grant: has=%v err=%v", has, err)
	}
	out, quit = c.Execute("perm revoke 100001 chat.mute")
	if quit || !strings.Contains(out, "chat.mute") {
		t.Fatalf("unexpected perm revoke output: %q quit=%v", out, quit)
	}
	has, err = m.Has(ctx, uid, permission.ChatMuteNodeID)
	if err != nil || has {
		t.Fatalf("chat.mute after revoke: has=%v err=%v", has, err)
	}
	out, quit = c.Execute("perm grant 100001 unknown.node")
	if quit || !strings.Contains(out, "unknown.node") {
		t.Fatalf("unknown node should be reported: %q quit=%v", out, quit)
	}
}

// containsMatch 判断补全候选是否包含指定取值
//
// containsMatch reports whether the completion candidates contain the given value
func containsMatch(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestConsolePermissionDisabledWithoutManager(t *testing.T) {
	c := console.New(&stubTarget{})
	for _, line := range []string{"op 100001", "deop 100001", "perm", "perm 100001"} {
		out, quit := c.Execute(line)
		if quit || !strings.Contains(out, "not enabled") || strings.Contains(out, "未启用") {
			t.Fatalf("line %q: expected disabled hint, got %q quit=%v", line, out, quit)
		}
	}
}

func TestConsolePermissionChineseLanguage(t *testing.T) {
	c, _ := permissionConsole(t)
	out, quit := c.Execute("language zh-Hans")
	if quit || !strings.Contains(out, "zh-Hans") {
		t.Fatalf("switch language: %q quit=%v", out, quit)
	}
	for _, line := range []string{"perm", "help op", "op 0", "perm 100001"} {
		out, quit = c.Execute(line)
		if quit || !strings.Contains(out, "权限") && !strings.Contains(out, "用法") && !strings.Contains(out, "无效") {
			t.Fatalf("line %q: expected Chinese output, got %q quit=%v", line, out, quit)
		}
		if strings.Contains(out, "Permission") || strings.Contains(out, "Usage") {
			t.Fatalf("line %q: unexpected English text in zh-Hans output %q", line, out)
		}
	}
}
