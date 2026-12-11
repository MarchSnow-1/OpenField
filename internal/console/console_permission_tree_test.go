// 本文件验证权限树的层级渲染、四语节点名称、有效权限的来源标注与动态查询节点展示
// 测试复用服务端控制台与临时 SQLite 权限存档，输出断言使用 en-US 主语言与 example 占位 UID
//
// This file verifies hierarchical tree rendering, four-language node names, effective-permission source markers, and dynamic check node displays
// Tests reuse the server console and a temporary SQLite permission archive, asserting en-US output with example placeholder uids
package console_test

import (
	"context"
	"strings"
	"testing"

	"openfield/internal/permission"
)

func TestPermissionTreeRendering(t *testing.T) {
	t.Parallel()
	c, _ := permissionConsole(t)
	out, quit := c.Execute("perm ls")
	if quit || strings.Count(out, "\n") < 20 {
		t.Fatalf("permission tree output too short: %q quit=%v", out, quit)
	}
	for _, want := range []string{
		"Permission tree (22 nodes):",
		"admin  Authorized administrator (Owns every node, including grants and revokes)",
		"├── admin.perm  Permission management",
		"│   ├── admin.perm.node.add  Grant nodes",
		"│   └── admin.perm.check.all  Check any permissions",
		"├── admin.chat  Chat administration",
		"│   ├── admin.chat.mute  Chat mute",
		"│   └── admin.chat.unmute  Chat unmute",
		"└── admin.tps  Query runtime status",
		"help  Help (View available commands and usage)",
		"ping  Ping (Check that the console is online)",
		"perm.check  Check own permissions (Check your own effective permissions and groups)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("tree output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "chat.query") || strings.Contains(out, "chat.help") {
		t.Fatalf("tree should not mention removed chat.* nodes: %q", out)
	}
}

func TestPermissionTreeLocalized(t *testing.T) {
	t.Parallel()
	c, _ := permissionConsole(t)
	cases := []struct {
		language string
		want     string
		unwanted string
	}{
		{"en-US", "Authorized administrator", "授权管理员"},
		{"zh-Hans", "授权管理员", "Authorized administrator"},
		{"zh-Hant", "授權管理員", "Authorized administrator"},
		{"ja-JP", "権限管理者", "Authorized administrator"},
	}
	for _, tc := range cases {
		if out, _ := c.Execute("language " + tc.language); out == "" {
			t.Fatalf("switch to %s failed", tc.language)
		}
		out, quit := c.Execute("perm ls")
		if quit || !strings.Contains(out, tc.want) || strings.Contains(out, tc.unwanted) {
			t.Fatalf("%s tree = %q err=%v, want %q without %q", tc.language, out, quit, tc.want, tc.unwanted)
		}
		if !strings.Contains(out, "├──") || !strings.Contains(out, "└──") {
			t.Fatalf("%s tree lost its branch glyphs: %q", tc.language, out)
		}
	}
}

func TestPermissionEffectiveTreeMarkers(t *testing.T) {
	t.Parallel()
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100001)
	if err := m.Grant(ctx, uid, permission.PermNodeID); err != nil {
		t.Fatalf("grant admin.perm: %v", err)
	}

	out, quit := c.Execute("perm check 100001")
	if quit || !strings.Contains(out, "Effective permissions of uid=100001") {
		t.Fatalf("unexpected effective tree header: %q quit=%v", out, quit)
	}
	for _, want := range []string{
		"admin  Authorized administrator",
		"[Path only]",
		"admin.perm  Permission management",
		"[Direct grant]",
		"admin.perm.node.add  Grant nodes",
		"[Inherited from a parent]",
		"[Granted by group default]",
		"Groups (1):",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("effective tree missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "admin.give") {
		t.Fatalf("unrelated branches should be pruned: %s", out)
	}
}

func TestPermissionDynamicCheckNodeDisplay(t *testing.T) {
	t.Parallel()
	c, m := permissionConsole(t)
	ctx := context.Background()
	const uid = uint32(100002)
	if err := m.Grant(ctx, uid, permission.PermCheckPrefix+"100003"); err != nil {
		t.Fatalf("grant dynamic check: %v", err)
	}
	out, quit := c.Execute("perm check 100002")
	if quit || !strings.Contains(out, "admin.perm.check.100003") ||
		!strings.Contains(out, "Check one player (Check one player's effective permissions)") ||
		!strings.Contains(out, "[Direct grant]") {
		t.Fatalf("dynamic check node should render under its parent: %q quit=%v", out, quit)
	}
	if !strings.Contains(out, "admin.perm  Permission management") {
		t.Fatalf("dynamic node should hang beneath admin.perm: %q", out)
	}
}

func TestPermissionGroupOverviewLocalized(t *testing.T) {
	t.Parallel()
	c, _ := permissionConsole(t)
	cases := []struct {
		language string
		want     string
	}{
		{"en-US", "Default group (applies to everyone)"},
		{"zh-Hans", "默认权限组（全员自动生效）"},
		{"zh-Hant", "預設權限組（全員自動生效）"},
		{"ja-JP", "既定の権限グループ（全員に自動適用）"},
	}
	for _, tc := range cases {
		if out, _ := c.Execute("language " + tc.language); out == "" {
			t.Fatalf("switch to %s failed", tc.language)
		}
		out, quit := c.Execute("perm group list")
		if quit || !strings.Contains(out, tc.want) || !strings.Contains(out, "perm.check") {
			t.Fatalf("%s group overview = %q err=%v, want %q", tc.language, out, quit, tc.want)
		}
	}
}
