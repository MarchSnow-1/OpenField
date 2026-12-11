// 本文件验证服务端控制台 op、deop、perm 系列命令的参数校验、权限往返、树形展示、组管理与单语输出
// 测试使用临时 SQLite 数据库与 example 占位 UID，沿用现有内存桩 Target
//
// This file tests the server console op, deop, and perm commands for argument validation, permission round trips, tree displays, group management, and single-language output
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

// containsMatch 判断补全候选里是否包含指定词，供其他测试复用的公共辅助
//
// containsMatch reports whether the completion candidates contain a word, shared by other tests
func containsMatch(matches []string, want string) bool {
	for _, match := range matches {
		if match == want {
			return true
		}
	}
	return false
}

func TestConsolePermissionCommands(t *testing.T) {
	t.Parallel()
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100001)

	for _, line := range []string{
		"op", "deop", "perm 100001 100002", "op 0", "deop nope", "perm 0",
		"perm node add", "perm node add 100001", "perm node del 100001",
		"perm group add", "perm group add 100001", "perm group del 100001",
		"perm check 100001 100002", "perm check",
	} {
		out, quit := c.Execute(line)
		if quit || (!strings.Contains(out, "Usage:") && !strings.Contains(out, "Invalid uid")) {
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

	out, quit = c.Execute("perm check 100001")
	if quit || !strings.Contains(out, "Effective permissions of uid=100001") ||
		!strings.Contains(out, "Direct grant") || !strings.Contains(out, "admin") ||
		strings.Contains(out, "有效权限") {
		t.Fatalf("unexpected perm check output: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("deop 100001")
	if quit || !strings.Contains(out, "Revoked admin from uid=100001") || strings.Contains(out, "已撤销") {
		t.Fatalf("unexpected deop output: %q quit=%v", out, quit)
	}
	has, err = m.Has(ctx, uid, permission.RootNodeID)
	if err != nil || has {
		t.Fatalf("admin after deop: has=%v err=%v", has, err)
	}
	out, quit = c.Execute("perm check 100001")
	if quit || !strings.Contains(out, "Effective permissions of uid=100001") ||
		!strings.Contains(out, "Granted by group default") || !strings.Contains(out, "Groups (1):") {
		t.Fatalf("deop should leave default-group permissions: %q quit=%v", out, quit)
	}
}

func TestConsolePermissionNodeCommands(t *testing.T) {
	t.Parallel()
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100002)

	out, quit := c.Execute("perm node add 100002 admin.ls 1d1h1m1s")
	if quit || !strings.Contains(out, "Granted uid=100002 node admin.ls until") || strings.Contains(out, "已授予") {
		t.Fatalf("unexpected node add output: %q quit=%v", out, quit)
	}
	has, err := m.Has(ctx, uid, permission.LsNodeID)
	if err != nil || !has {
		t.Fatalf("admin.ls after timed grant: has=%v err=%v", has, err)
	}
	out, quit = c.Execute("perm check 100002")
	if quit || !strings.Contains(out, "Direct grants (1):") ||
		!strings.Contains(out, "  admin.ls  ") || !strings.Contains(out, "remaining") {
		t.Fatalf("timed direct grant should show its remaining validity: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("perm node add 100003 admin.give forever")
	if quit || !strings.Contains(out, "Granted uid=100003 node admin.give") || strings.Contains(out, "until") {
		t.Fatalf("forever should be permanent: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm check 100003")
	if quit || !strings.Contains(out, "Direct grants (1):") || !strings.Contains(out, "Permanent") {
		t.Fatalf("permanent grant should show as permanent: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("perm node add 100002 admin.ls 1y")
	if quit || !strings.Contains(out, "Invalid permission duration") {
		t.Fatalf("months and years should be rejected: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm node add 100002 admin.ls 1mo")
	if quit || !strings.Contains(out, "Invalid permission duration") {
		t.Fatalf("month-like units should be rejected: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm node add 100006 admin.ls 1h1d1m1s")
	if quit || !strings.Contains(out, "Granted uid=100006 node admin.ls until") {
		t.Fatalf("d/h/m/s combinations should accept any order: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm node add 100002 admin.ls 0")
	if quit || !strings.Contains(out, "Invalid permission duration") {
		t.Fatalf("zero duration should be rejected: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("perm node del 100002 admin.ls")
	if quit || !strings.Contains(out, "Revoked uid=100002 node admin.ls") {
		t.Fatalf("unexpected node del output: %q quit=%v", out, quit)
	}
	has, err = m.Has(ctx, uid, permission.LsNodeID)
	if err != nil || has {
		t.Fatalf("admin.ls after revoke: has=%v err=%v", has, err)
	}
	if out, quit = c.Execute("perm node add 100002 admin.ls"); quit || !strings.Contains(out, "Granted uid=100002 node admin.ls") {
		t.Fatalf("re-grant for remove alias failed: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm node remove 100002 admin.ls")
	if quit || !strings.Contains(out, "Revoked uid=100002 node admin.ls") {
		t.Fatalf("remove alias should revoke the node: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm node add 100002 unknown-node")
	if quit || !strings.Contains(out, "Failed to grant node") && !strings.Contains(out, "unknown node") {
		t.Fatalf("unknown node should fail: %q quit=%v", out, quit)
	}
}

func TestConsolePermissionGroupCommands(t *testing.T) {
	t.Parallel()
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100001)

	out, quit := c.Execute("perm group list")
	if quit || !strings.Contains(out, "Groups (1):") || !strings.Contains(out, "Default group") ||
		!strings.Contains(out, "perm.check") {
		t.Fatalf("unexpected group list: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group show default")
	if quit || !strings.Contains(out, "Nodes of group default (3):") || !strings.Contains(out, "help") {
		t.Fatalf("unexpected group show: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("perm group create moderators")
	if quit || !strings.Contains(out, `Created group "moderators"`) {
		t.Fatalf("unexpected group create: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group node add moderators admin.tps")
	if quit || !strings.Contains(out, "Granted node to group moderators: admin.tps") {
		t.Fatalf("unexpected group node grant: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group add 100001 moderators 2h")
	if quit || !strings.Contains(out, "Added uid=100001 to group moderators until") || strings.Contains(out, "已将") {
		t.Fatalf("unexpected group member add: %q quit=%v", out, quit)
	}
	has, err := m.Has(ctx, uid, permission.TpsNodeID)
	if err != nil || !has {
		t.Fatalf("admin.tps via group: has=%v err=%v", has, err)
	}
	out, quit = c.Execute("perm check 100001")
	if quit || !strings.Contains(out, "Groups (2):") || !strings.Contains(out, "moderators") ||
		!strings.Contains(out, "remaining") || !strings.Contains(out, "Granted by group moderators") {
		t.Fatalf("group membership should be visible in check output: %q quit=%v", out, quit)
	}

	out, quit = c.Execute("perm group del 100001 moderators")
	if quit || !strings.Contains(out, "Removed uid=100001 from group moderators") {
		t.Fatalf("unexpected group member removal: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group delete moderators")
	if quit || !strings.Contains(out, `Deleted group "moderators"`) {
		t.Fatalf("unexpected group delete: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group show moderators")
	if quit || !strings.Contains(out, `Unknown group "moderators"`) {
		t.Fatalf("deleted group should be unknown: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group delete default")
	if quit || !strings.Contains(out, `Built-in group "default" cannot be deleted`) {
		t.Fatalf("default group should be protected: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm group del 100001 default")
	if quit || !strings.Contains(out, "default group applies to everyone") {
		t.Fatalf("default membership should be protected: %q quit=%v", out, quit)
	}
}

func TestConsolePermissionTreeAndHelp(t *testing.T) {
	t.Parallel()
	c, _ := permissionConsole(t)

	out, quit := c.Execute("perm ls")
	if quit || !strings.Contains(out, "Permission tree (22 nodes):") ||
		!strings.Contains(out, "Authorized administrator") ||
		!strings.Contains(out, "admin.perm.node.add") ||
		!strings.Contains(out, "Chat mute") ||
		!strings.Contains(out, "├──") || !strings.Contains(out, "└──") {
		t.Fatalf("unexpected permission tree: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "Groups (") {
		t.Fatalf("perm ls should show only the tree: %q", out)
	}
	if strings.Contains(out, "chat.query") || strings.Contains(out, "chat.give") {
		t.Fatalf("tree should use unified admin.* nodes only: %q", out)
	}

	out, quit = c.Execute("perm check 100002")
	if quit || !strings.Contains(out, "Effective permissions of uid=100002 (3):") ||
		!strings.Contains(out, "Groups (1):") ||
		!strings.Contains(out, "[Granted by group default]") ||
		!strings.Contains(out, "help") || !strings.Contains(out, "perm.check") {
		t.Fatalf("default-only check output: %q quit=%v", out, quit)
	}
	if strings.Contains(out, "admin   Authorized administrator") {
		t.Fatalf("default-only player should not show the admin branch: %q", out)
	}

	out, quit = c.Execute("help")
	if quit || !strings.Contains(out, "ping") || !strings.Contains(out, "perm check") {
		t.Fatalf("local help should stay full and include ping: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("help ping")
	if quit || !strings.Contains(out, "Usage: ping") {
		t.Fatalf("local help ping should show usage: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("help perm")
	if quit || !strings.Contains(out, "perm check [uid]") || !strings.Contains(out, "perm node add") ||
		!strings.Contains(out, "perm group add") {
		t.Fatalf("help perm should describe the new command set: %q quit=%v", out, quit)
	}
	helpPerm, _ := c.Execute("help perm")
	permHelp, _ := c.Execute("perm")
	if permHelp != helpPerm {
		t.Fatalf("perm without arguments should equal help perm:\nperm=%q\nhelp=%q", permHelp, helpPerm)
	}
	explicitHelp, _ := c.Execute("perm help")
	if explicitHelp != helpPerm {
		t.Fatalf("perm help should equal help perm:\nperm help=%q\nhelp=%q", explicitHelp, helpPerm)
	}
	for _, want := range []string{"perm ls", "perm check", "perm node add", "perm group add", "perm help"} {
		if !strings.Contains(permHelp, want) {
			t.Fatalf("perm help missing %q: %q", want, permHelp)
		}
	}
	for _, unwanted := range []string{"perm grant", "perm revoke"} {
		if strings.Contains(permHelp, unwanted) {
			t.Fatalf("perm help should not mention %q: %q", unwanted, permHelp)
		}
	}
}

func TestConsolePermissionLocalized(t *testing.T) {
	t.Parallel()
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100001)
	if err := m.Grant(ctx, uid, permission.PermNodeID); err != nil {
		t.Fatalf("grant admin.perm: %v", err)
	}
	cases := []struct {
		language string
		want     string
		unwanted string
	}{
		{"zh-Hans", "授权管理员", "Authorized administrator"},
		{"zh-Hant", "授權管理員", "Authorized administrator"},
		{"ja-JP", "権限管理者", "Authorized administrator"},
		{"en-US", "Authorized administrator", "授权管理员"},
	}
	for _, tc := range cases {
		if out, _ := c.Execute("language " + tc.language); out == "" {
			t.Fatalf("switch to %s failed", tc.language)
		}
		out, quit := c.Execute("perm ls")
		if quit || !strings.Contains(out, tc.want) || strings.Contains(out, tc.unwanted) {
			t.Fatalf("%s tree = %q quit=%v, want %q without %q", tc.language, out, quit, tc.want, tc.unwanted)
		}
	}
}

func TestConsolePermissionDisabled(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguageAndPermissions(&stubTarget{}, "en-US", nil)
	out, quit := c.Execute("perm")
	if quit || !strings.Contains(out, "Permission system is not enabled") {
		t.Fatalf("disabled permission system output: %q quit=%v", out, quit)
	}
	out, quit = c.Execute("perm check 100001")
	if quit || !strings.Contains(out, "Permission system is not enabled") {
		t.Fatalf("disabled check output: %q quit=%v", out, quit)
	}
}

func TestConsolePermissionCompletion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		line string
		want []string
	}{
		{"perm ", []string{"ls", "check", "group", "node", "help"}},
		{"perm group ", []string{"add", "del", "list", "node", "show"}},
		{"perm node ", []string{"add", "del", "remove"}},
		{"perm node add 100001 ", []string{permission.PermNodeAddNodeID, permission.ChatMuteNodeID}},
		{"perm node remove 100001 ", []string{permission.PermNodeAddNodeID}},
		{"perm group node add ", []string{"moderators"}},
		{"perm group add 100001 ", []string{"default"}},
	}
	for _, tc := range cases {
		comp := console.CompleteAtWithDynamicCandidates(tc.line, len([]rune(tc.line)), nil, []string{"default", "moderators"})
		for _, want := range tc.want {
			found := false
			for _, match := range comp.Matches {
				if match == want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("CompleteAt(%q) matches = %v, want %q", tc.line, comp.Matches, want)
			}
		}
	}
	comp := console.CompleteAtWithDynamicCandidates("perm ", len([]rune("perm ")), nil, nil)
	for _, unwanted := range []string{"grant", "revoke"} {
		if containsMatch(comp.Matches, unwanted) {
			t.Fatalf("perm completion should not offer %q: %v", unwanted, comp.Matches)
		}
	}
}
