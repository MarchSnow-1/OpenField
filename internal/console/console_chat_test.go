// 本文件验证游戏内聊天控制台的命令节点映射、默认组公共命令、按权限放行、help 过滤、ping 与 perm 查询
// 测试使用临时 SQLite 权限存档、内存桩 Target 与 example 通用占位 UID，不依赖协议容器或外部服务
//
// This file verifies the chat console command-to-node mapping, default-group public commands, permission gating, help filtering, ping, and perm queries
// Tests use a temporary SQLite permission archive, the in-memory Target stub, and example placeholder UIDs without a protocol container or external service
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

// chatConsoleEnv 创建绑定权限管理器与内存桩 Target 的游戏内聊天控制台
//
// chatConsoleEnv builds an in-game chat console bound to a permission manager and the in-memory Target stub
func chatConsoleEnv(t *testing.T) (*console.Console, *permission.Manager, *stubTarget) {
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
	target := &stubTarget{bag: make(map[uint32]map[uint32]int64), unmuteOK: true}
	return console.NewWithLanguageAndPermissions(target, "en-US", m), m, target
}

// TestChatCommandNodeMapping 验证每条命令在聊天控制台中的权限节点与可用性
//
// TestChatCommandNodeMapping verifies each command's permission node and availability in the chat console
func TestChatCommandNodeMapping(t *testing.T) {
	t.Parallel()
	cases := []struct {
		line      string
		node      string
		available bool
	}{
		{"help", permission.HelpNodeID, true},
		{"?", permission.HelpNodeID, true},
		{"ping", permission.PingNodeID, true},
		{"online", permission.OnlineNodeID, true},
		{"list", permission.OnlineNodeID, true},
		{"ls item example", permission.LsNodeID, true},
		{"tps", permission.TpsNodeID, true},
		{"status", permission.TpsNodeID, true},
		{"mute 100001", permission.ChatMuteNodeID, true},
		{"unmute 100001", permission.ChatUnmuteNodeID, true},
		{"give 100001 101", permission.GiveNodeID, true},
		{"tp world 100001 9999", permission.TpNodeID, true},
		{"account list", permission.AccountNodeID, true},
		{"photo reset all", permission.PhotoNodeID, true},
		{"debug off", permission.DebugNodeID, true},
		{"op 100001", permission.OpNodeID, true},
		{"deop 100001", permission.OpNodeID, true},
		{"perm check", "", true},
		{"perm node add 100001 admin.give", "", true},
		{"example-unknown", "", true},
		{"  ", "", true},
		{"quit", "", false},
		{"exit", "", false},
		{"stop", "", false},
		{"language zh-Hans", "", false},
		{"lang", "", false},
	}
	for _, tc := range cases {
		t.Run(strings.TrimSpace(tc.line), func(t *testing.T) {
			node, available := console.ChatCommandNode(tc.line)
			if node != tc.node || available != tc.available {
				t.Fatalf("ChatCommandNode(%q) = %q, %v; want %q, %v", tc.line, node, available, tc.node, tc.available)
			}
		})
	}
}

// TestExecuteAsDefaultGroupCommands 验证未额外授权的玩家通过默认组可以使用 help、ping 与 perm check
//
// TestExecuteAsDefaultGroupCommands verifies an unprivileged player can use help, ping, and perm check through the default group
func TestExecuteAsDefaultGroupCommands(t *testing.T) {
	t.Parallel()
	c, _, _ := chatConsoleEnv(t)
	ctx := context.Background()
	const uid = uint32(100001)

	out, err := c.ExecuteAs(ctx, uid, "help")
	if err != nil || !strings.Contains(out, "Commands you can use") {
		t.Fatalf("default help should run: %q err=%v", out, err)
	}
	if strings.Contains(out, "give <uid") || strings.Contains(out, "online") {
		t.Fatalf("default help must hide unauthorized commands: %q", out)
	}
	out, err = c.ExecuteAs(ctx, uid, "ping")
	if err != nil || !strings.Contains(out, "pong") {
		t.Fatalf("default ping should run: %q err=%v", out, err)
	}
	out, err = c.ExecuteAs(ctx, uid, "perm check")
	if err != nil || !strings.Contains(out, "Effective permissions of uid=100001") || !strings.Contains(out, "Groups (1):") {
		t.Fatalf("self perm check should run: %q err=%v", out, err)
	}
	out, err = c.ExecuteAs(ctx, uid, "perm")
	if err != nil || !strings.Contains(out, "Usage: perm <subcommand>") || !strings.Contains(out, "perm check [uid]") {
		t.Fatalf("bare perm should show filtered help: %q err=%v", out, err)
	}
	if strings.Contains(out, "perm node add") || strings.Contains(out, "perm ls") {
		t.Fatalf("default help must hide unauthorized perm subcommands: %q", out)
	}
	out, err = c.ExecuteAs(ctx, uid, "perm ls")
	if err != nil || !strings.Contains(out, "required node admin.perm") {
		t.Fatalf("perm ls should require admin.perm: %q err=%v", out, err)
	}
	if strings.Contains(out, "Direct grant") && strings.Contains(out, "perm.check") {
		// 默认组授予的节点应标记为组授予，而不是直接授予
		//
		// Nodes granted by the default group must be marked as group grants rather than direct grants
		if !strings.Contains(out, "Granted by group default") {
			t.Fatalf("default nodes should use the group marker: %q", out)
		}
	}
	out, err = c.ExecuteAs(ctx, uid, "ls item 1")
	if err != nil || !strings.Contains(out, "required node admin.ls") {
		t.Fatalf("ls should require admin.ls: %q err=%v", out, err)
	}
	out, err = c.ExecuteAs(ctx, uid, "give 100001 101")
	if err != nil || !strings.Contains(out, "required node admin.give") {
		t.Fatalf("give should require admin.give: %q err=%v", out, err)
	}
}

// TestExecuteAsPermissionGating 验证各功能节点只放行自己的命令，admin 覆盖全部 admin.* 节点
//
// TestExecuteAsPermissionGating verifies each functional node admits only its own commands and admin covers every admin.* node
func TestExecuteAsPermissionGating(t *testing.T) {
	t.Parallel()
	c, m, target := chatConsoleEnv(t)
	ctx := context.Background()
	const lsUID, giveUID, unmuteUID, permUID = uint32(100001), uint32(100002), uint32(100003), uint32(100004)

	if err := m.Grant(ctx, lsUID, permission.LsNodeID); err != nil {
		t.Fatalf("grant admin.ls: %v", err)
	}
	if out, _ := c.ExecuteAs(ctx, lsUID, "ls item 1"); strings.Contains(out, "required node") {
		t.Fatalf("admin.ls should allow ls: %q", out)
	}
	if out, _ := c.ExecuteAs(ctx, lsUID, "give 100001 101"); !strings.Contains(out, "required node admin.give") {
		t.Fatalf("admin.ls must not allow give: %q", out)
	}

	if err := m.Grant(ctx, giveUID, permission.GiveNodeID); err != nil {
		t.Fatalf("grant admin.give: %v", err)
	}
	if out, _ := c.ExecuteAs(ctx, giveUID, "give 100001 101"); !strings.Contains(out, "Granted item") {
		t.Fatalf("admin.give should allow give: %q", out)
	}
	if len(target.bag[100001]) != 1 {
		t.Fatalf("give should grant one item: %v", target.bag)
	}

	if err := m.Grant(ctx, unmuteUID, permission.ChatUnmuteNodeID); err != nil {
		t.Fatalf("grant admin.chat.unmute: %v", err)
	}
	if out, _ := c.ExecuteAs(ctx, unmuteUID, "unmute 100001"); !strings.Contains(out, "Unmuted") {
		t.Fatalf("admin.chat.unmute should allow unmute: %q", out)
	}
	if len(target.unmuteAsCalls) != 1 || target.unmuteAsCalls[0][0] != unmuteUID {
		t.Fatalf("unmute should use the actor-checked entry: %+v", target.unmuteAsCalls)
	}
	if out, _ := c.ExecuteAs(ctx, unmuteUID, "mute 100001 10m"); !strings.Contains(out, "required node admin.chat.mute") {
		t.Fatalf("admin.chat.unmute must not allow mute: %q", out)
	}

	if err := m.Grant(ctx, permUID, permission.PermNodeAddNodeID); err != nil {
		t.Fatalf("grant admin.perm.node.add: %v", err)
	}
	if out, _ := c.ExecuteAs(ctx, permUID, "perm node add 100005 admin.give 1h"); !strings.Contains(out, "Granted uid=100005 node admin.give") {
		t.Fatalf("perm node add should run with its node: %q", out)
	}
	if has, _ := m.Has(ctx, 100005, permission.GiveNodeID); !has {
		t.Fatal("timed grant should be effective")
	}
	if out, _ := c.ExecuteAs(ctx, permUID, "perm check 100005"); !strings.Contains(out, "You may not check") && !strings.Contains(out, "Effective permissions of uid=100005") {
		t.Fatalf("unexpected perm check reply: %q", out)
	}
}

// TestPermCheckAuthorization 验证 perm check 的自身、全量与动态 UID 三级授权
//
// TestPermCheckAuthorization verifies the self, check-all, and dynamic per-UID authorization levels of perm check
func TestPermCheckAuthorization(t *testing.T) {
	t.Parallel()
	c, m, _ := chatConsoleEnv(t)
	ctx := context.Background()
	const selfUID, allUID, dynamicUID, outsiderUID = uint32(100001), uint32(100002), uint32(100003), uint32(100004)

	if out, _ := c.ExecuteAs(ctx, selfUID, "perm check 100002"); !strings.Contains(out, "You may not check") {
		t.Fatalf("self caller must not check another uid: %q", out)
	}
	if err := m.Grant(ctx, allUID, permission.PermCheckAllNodeID); err != nil {
		t.Fatalf("grant check.all: %v", err)
	}
	if out, _ := c.ExecuteAs(ctx, allUID, "perm check 100002"); !strings.Contains(out, "Effective permissions of uid=100002") {
		t.Fatalf("check.all should allow any uid: %q", out)
	}
	if err := m.Grant(ctx, dynamicUID, permission.PermCheckPrefix+"100002"); err != nil {
		t.Fatalf("grant dynamic check: %v", err)
	}
	if out, _ := c.ExecuteAs(ctx, dynamicUID, "perm check 100002"); !strings.Contains(out, "Effective permissions of uid=100002") {
		t.Fatalf("dynamic node should allow the matching uid: %q", out)
	}
	if out, _ := c.ExecuteAs(ctx, dynamicUID, "perm check 100004"); !strings.Contains(out, "You may not check") {
		t.Fatalf("dynamic node must not cover another uid: %q", out)
	}
	if out, _ := c.ExecuteAs(ctx, outsiderUID, "perm check"); !strings.Contains(out, "Effective permissions of uid=100004") {
		t.Fatalf("self check should always work: %q", out)
	}
}

// TestChatHelpFiltersByPermission 验证 help 根列表与 help <cmd> 都按执行者权限过滤，不暴露无权限命令详情
//
// TestChatHelpFiltersByPermission verifies both the help root and help <cmd> filter by the caller's permissions without exposing unauthorized details
func TestChatHelpFiltersByPermission(t *testing.T) {
	t.Parallel()
	c, m, _ := chatConsoleEnv(t)
	ctx := context.Background()
	const uid = uint32(100001)

	out, _ := c.ExecuteAs(ctx, uid, "help give")
	if !strings.Contains(out, "No help entry") || strings.Contains(out, "<uid>") {
		t.Fatalf("unauthorized help topic must be hidden: %q", out)
	}
	if err := m.Grant(ctx, uid, permission.GiveNodeID); err != nil {
		t.Fatalf("grant admin.give: %v", err)
	}
	out, _ = c.ExecuteAs(ctx, uid, "help")
	if !strings.Contains(out, "give <uid") {
		t.Fatalf("authorized help root should list give: %q", out)
	}
	out, _ = c.ExecuteAs(ctx, uid, "help give")
	if !strings.Contains(out, "give <uid") {
		t.Fatalf("authorized help topic should expand: %q", out)
	}
	out, _ = c.ExecuteAs(ctx, uid, "help ping")
	if !strings.Contains(out, "Usage: ping") {
		t.Fatalf("ping help topic should expand for default grant: %q", out)
	}
	if err := m.Grant(ctx, uid, permission.PermNodeAddNodeID); err != nil {
		t.Fatalf("grant admin.perm.node.add: %v", err)
	}
	helpPerm, _ := c.ExecuteAs(ctx, uid, "help perm")
	barePerm, _ := c.ExecuteAs(ctx, uid, "perm")
	explicitPerm, _ := c.ExecuteAs(ctx, uid, "perm help")
	if helpPerm != barePerm || helpPerm != explicitPerm {
		t.Fatalf("perm help forms should match:\nhelp=%q\nperm=%q\nperm help=%q", helpPerm, barePerm, explicitPerm)
	}
	if !strings.Contains(helpPerm, "perm node add") || !strings.Contains(helpPerm, "perm check [uid]") {
		t.Fatalf("authorized perm help should list node add and check: %q", helpPerm)
	}
	out, _ = c.ExecuteAs(ctx, uid, "help quit")
	if !strings.Contains(out, "No help entry") {
		t.Fatalf("forbidden command help must be hidden: %q", out)
	}
}

// TestExecuteAsBlocksServerControlCommands 验证聊天控制台即使管理员也不能关闭服务端或切换控制台语言
//
// TestExecuteAsBlocksServerControlCommands verifies the chat console cannot shut down the server or switch console language even for an administrator
func TestExecuteAsBlocksServerControlCommands(t *testing.T) {
	t.Parallel()
	c, m, _ := chatConsoleEnv(t)
	ctx := context.Background()
	const uid = uint32(100001)
	if err := m.Grant(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("grant admin: %v", err)
	}
	for _, line := range []string{"quit", "exit", "stop", "language zh-Hans", "lang en-US"} {
		out, err := c.ExecuteAs(ctx, uid, line)
		if err != nil || !strings.Contains(out, "not available in the in-game chat console") {
			t.Fatalf("line %q should be unavailable: %q err=%v", line, out, err)
		}
	}
	if out, quit := c.Execute("quit"); !quit || out == "" {
		t.Fatalf("local console quit must still request shutdown: %q quit=%v", out, quit)
	}
	if out, _ := c.Execute("ping"); !strings.Contains(out, "pong") {
		t.Fatalf("local console ping should answer pong: %q", out)
	}
}

// TestExecuteAsLocalizedDenials 验证拒绝提示只输出当前语言
//
// TestExecuteAsLocalizedDenials verifies denial hints render in the current language only
func TestExecuteAsLocalizedDenials(t *testing.T) {
	t.Parallel()
	c, _, _ := chatConsoleEnv(t)
	ctx := context.Background()
	const uid = uint32(100001)
	cases := []struct {
		language string
		want     string
		unwanted string
	}{
		{"en-US", "You do not have permission", "没有执行"},
		{"zh-Hans", "没有执行该命令的权限", "You do not have permission"},
		{"zh-Hant", "沒有執行該指令的權限", "没有执行"},
		{"ja-JP", "このコマンドを実行する権限がありません", "You do not have permission"},
	}
	for _, tc := range cases {
		if out, _ := c.Execute("language " + tc.language); out == "" {
			t.Fatalf("switch to %s failed", tc.language)
		}
		out, err := c.ExecuteAs(ctx, uid, "ls item 1")
		if err != nil || !strings.Contains(out, tc.want) || strings.Contains(out, tc.unwanted) {
			t.Fatalf("%s denial = %q err=%v, want %q without %q", tc.language, out, err, tc.want, tc.unwanted)
		}
	}
}

// TestExecuteAsPermissionStorageFailure 验证权限存档不可用时返回本地化错误而不是放行
//
// TestExecuteAsPermissionStorageFailure verifies an unavailable permission archive renders a localized error instead of granting access
func TestExecuteAsPermissionStorageFailure(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguageAndPermissions(&stubTarget{}, "en-US", permission.New(nil))
	out, err := c.ExecuteAs(context.Background(), 100001, "ls item 1")
	if err != nil {
		t.Fatalf("ExecuteAs with broken archive should not return a Go error: %v", err)
	}
	if !strings.Contains(out, "Permission check failed") {
		t.Fatalf("broken archive should render a localized error: %q", out)
	}
}

// TestExecuteAsEmptyLine 验证空行不产生任何回发文本
//
// TestExecuteAsEmptyLine verifies a blank line produces no reply text
func TestExecuteAsEmptyLine(t *testing.T) {
	t.Parallel()
	c, _, _ := chatConsoleEnv(t)
	out, err := c.ExecuteAs(context.Background(), 100001, "   ")
	if err != nil || out != "" {
		t.Fatalf("blank line = %q err=%v, want empty output", out, err)
	}
}
