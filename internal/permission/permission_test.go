// 本文件验证点分权限树的执行端父节点继承、历史别名归一、时效授予、未授权安全失败与授予撤销持久化
// 测试使用临时 SQLite 数据库与 example 占位标识，不依赖外部服务
//
// This file verifies check-time dotted parent inheritance, legacy alias normalization, timed grants, fail-safe unauthorized checks, and grant persistence
// Tests use a temporary SQLite database and example placeholders without external services
package permission_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"openfield/internal/permission"
	"openfield/internal/store"
)

func openTestStore(t *testing.T) store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func requireHas(t *testing.T, m *permission.Manager, uid uint32, node string, want bool) {
	t.Helper()
	got, err := m.Has(context.Background(), uid, node)
	if err != nil {
		t.Fatalf("Has(uid=%d, node=%q) error: %v", uid, node, err)
	}
	if got != want {
		t.Fatalf("Has(uid=%d, node=%q) = %v, want %v", uid, node, got, want)
	}
}

// TestPermissionDottedInheritance 验证授予父节点只存储父节点本身，并在鉴权时动态覆盖所有点分后代
//
// TestPermissionDottedInheritance verifies a parent grant stores only the parent and dynamically covers every dotted descendant at check time
func TestPermissionDottedInheritance(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.Grant(ctx, uid, permission.PermNodeID); err != nil {
		t.Fatalf("grant admin.perm: %v", err)
	}
	for _, node := range []string{
		permission.PermNodeID,
		permission.PermNodeAddNodeID,
		permission.PermNodeDelNodeID,
		permission.PermGroupAddNodeID,
		permission.PermGroupDelNodeID,
		permission.PermCheckAllNodeID,
		permission.PermCheckPrefix + "100002",
	} {
		requireHas(t, m, uid, node, true)
	}
	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.ChatMuteNodeID, false)

	if err := m.Grant(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("grant admin: %v", err)
	}
	for _, node := range []string{
		permission.RootNodeID,
		permission.ChatMuteNodeID,
		permission.ChatUnmuteNodeID,
		permission.GiveNodeID,
		permission.TpsNodeID,
		permission.PermCheckPrefix + "100002",
	} {
		requireHas(t, m, uid, node, true)
	}
	const leafUID = uint32(100002)
	if err := m.Grant(ctx, leafUID, permission.PermCheckPrefix+"100002"); err != nil {
		t.Fatalf("grant dynamic check: %v", err)
	}
	requireHas(t, m, leafUID, permission.PermCheckPrefix+"100002", true)
	requireHas(t, m, leafUID, permission.PermCheckPrefix+"100003", false)
	requireHas(t, m, leafUID, permission.PermNodeID, false)

	grants, err := m.ListGrants(ctx, uid)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	ids := make(map[string]bool, len(grants))
	for _, node := range grants {
		ids[node.ID] = true
	}
	if !ids[permission.PermNodeID] || !ids[permission.RootNodeID] {
		t.Fatalf("ListGrants should return the two directly granted parents only: %+v", grants)
	}
	if ids[permission.PermNodeAddNodeID] {
		t.Fatalf("child nodes must not be expanded into grants: %+v", grants)
	}
}

// TestPermissionLegacyAliases 验证历史 chat 与 chat.mute 标识归一到 admin.* 并继续生效
//
// TestPermissionLegacyAliases verifies historical chat and chat.mute IDs normalize to admin.* and keep working
func TestPermissionLegacyAliases(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.Grant(ctx, uid, "chat.mute"); err != nil {
		t.Fatalf("grant legacy chat.mute: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	requireHas(t, m, uid, "chat.mute", true)
	requireHas(t, m, uid, permission.ChatUnmuteNodeID, false)

	if err := m.Grant(ctx, uid, "chat"); err != nil {
		t.Fatalf("grant legacy chat: %v", err)
	}
	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.PermNodeAddNodeID, false)
	requireHas(t, m, uid, permission.AdminChatNodeID, true)
	requireHas(t, m, uid, permission.ChatUnmuteNodeID, true)
	requireHas(t, m, uid, "chat.mute", true)

	grants, err := m.ListGrants(ctx, uid)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	for _, node := range grants {
		if node.ID == "chat" || node.ID == "chat.mute" {
			t.Fatalf("legacy IDs must be stored canonically: %+v", grants)
		}
	}
}

// TestPermissionLegacyArchiveCompatibility 验证旧存档只有 grants_json、没有到期与组记录时的读取兼容
// 旧标识在读取时归一，缺失的到期记录按永久处理，缺失的组记录由内置默认组补足，不会报错或丢失已授予能力
//
// TestPermissionLegacyArchiveCompatibility verifies reads stay compatible when a legacy archive has only grants_json without expiry or group records
// Legacy IDs normalize on read, missing expiries count as permanent, and the built-in default group fills in missing group records without errors or lost grants
func TestPermissionLegacyArchiveCompatibility(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	ctx := context.Background()
	const uid = uint32(100001)

	legacy, err := json.Marshal([]string{"admin", "chat", "chat.mute"})
	if err != nil {
		t.Fatalf("encode legacy grants: %v", err)
	}
	if err := st.SetArchiveKV(ctx, uid, "permission", "grants_json", string(legacy)); err != nil {
		t.Fatalf("seed legacy grants: %v", err)
	}
	m := permission.New(st)

	requireHas(t, m, uid, permission.RootNodeID, true)
	requireHas(t, m, uid, "chat", true)
	requireHas(t, m, uid, "chat.mute", true)
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	requireHas(t, m, uid, permission.PermNodeAddNodeID, true)
	requireHas(t, m, uid, permission.HelpNodeID, true)
	requireHas(t, m, uid, permission.PingNodeID, true)
	requireHas(t, m, uid, permission.PermCheckNodeID, true)
	requireHas(t, m, uid, permission.GiveNodeID, true)

	const chatOnlyUID = uint32(100002)
	chatOnly, err := json.Marshal([]string{"chat"})
	if err != nil {
		t.Fatalf("encode chat-only grants: %v", err)
	}
	if err := st.SetArchiveKV(ctx, chatOnlyUID, "permission", "grants_json", string(chatOnly)); err != nil {
		t.Fatalf("seed chat-only grants: %v", err)
	}
	requireHas(t, m, chatOnlyUID, permission.AdminChatNodeID, true)
	requireHas(t, m, chatOnlyUID, permission.ChatMuteNodeID, true)
	requireHas(t, m, chatOnlyUID, permission.ChatUnmuteNodeID, true)
	requireHas(t, m, chatOnlyUID, permission.RootNodeID, false)
	requireHas(t, m, chatOnlyUID, permission.GiveNodeID, false)

	expiries, err := m.GrantExpiries(ctx, uid)
	if err != nil {
		t.Fatalf("legacy grant expiries: %v", err)
	}
	for id, until := range expiries {
		if until != 0 {
			t.Fatalf("legacy grant %q should be permanent, got %d", id, until)
		}
	}
	groups, err := m.PlayerGroups(ctx, uid)
	if err != nil || len(groups) != 1 || groups[0] != permission.DefaultGroupID {
		t.Fatalf("legacy archive groups = %v err=%v, want the implicit default group", groups, err)
	}
}

// TestPermissionEmptyArchiveDefaultGroup 验证完全没有任何权限记录的旧账号仍通过默认组获得 help、ping 与 perm.check
//
// TestPermissionEmptyArchiveDefaultGroup verifies an old account with no permission records at all still gets help, ping, and perm.check from the default group
func TestPermissionEmptyArchiveDefaultGroup(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	const uid = uint32(100001)
	requireHas(t, m, uid, permission.HelpNodeID, true)
	requireHas(t, m, uid, permission.PingNodeID, true)
	requireHas(t, m, uid, permission.PermCheckNodeID, true)
	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.LsNodeID, false)
}

// TestPermissionTimedGrantExpiry 验证带到期时间的授予到点后自动失效，且 ListGrants 不再返回
//
// TestPermissionTimedGrantExpiry verifies a timed grant expires automatically and disappears from ListGrants
func TestPermissionTimedGrantExpiry(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	m := permission.New(st)
	ctx := context.Background()
	const uid = uint32(100001)

	until := time.Now().Add(time.Hour).Unix()
	if err := m.GrantUntil(ctx, uid, permission.GiveNodeID, until); err != nil {
		t.Fatalf("grant with expiry: %v", err)
	}
	requireHas(t, m, uid, permission.GiveNodeID, true)
	expiries, err := m.GrantExpiries(ctx, uid)
	if err != nil || expiries[permission.GiveNodeID] != until {
		t.Fatalf("grant expiries = %v err=%v, want %d", expiries, err, until)
	}

	patched, err := json.Marshal(map[string]int64{permission.GiveNodeID: time.Now().Add(-time.Minute).Unix()})
	if err != nil {
		t.Fatalf("marshal patched expiry: %v", err)
	}
	if err := st.SetArchiveKV(ctx, uid, "permission", "grants_expiry_json", string(patched)); err != nil {
		t.Fatalf("patch expiry: %v", err)
	}
	requireHas(t, m, uid, permission.GiveNodeID, false)
	grants, err := m.ListGrants(ctx, uid)
	if err != nil {
		t.Fatalf("list grants after expiry: %v", err)
	}
	if len(grants) != 0 {
		t.Fatalf("expired grants must not be listed: %+v", grants)
	}
	if expiries, err = m.GrantExpiries(ctx, uid); err != nil || len(expiries) != 0 {
		t.Fatalf("expired grant expiries = %v err=%v, want empty", expiries, err)
	}

	if err := m.GrantUntil(ctx, uid, permission.GiveNodeID, 0); err != nil {
		t.Fatalf("grant permanent: %v", err)
	}
	requireHas(t, m, uid, permission.GiveNodeID, true)
	if expiries, err = m.GrantExpiries(ctx, uid); err != nil || expiries[permission.GiveNodeID] != 0 {
		t.Fatalf("permanent grant expiry = %v err=%v, want 0", expiries, err)
	}
}

// TestPermissionUnauthorizedFailSafe 验证未授权、uid 为零、未知节点、损坏内容与无存储接口都返回 false
//
// TestPermissionUnauthorizedFailSafe verifies unauthorized, zero-uid, unknown-node, malformed-content, and missing-store checks all return false
func TestPermissionUnauthorizedFailSafe(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	m := permission.New(st)
	ctx := context.Background()
	const uid = uint32(100001)

	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.GiveNodeID, false)
	requireHas(t, m, 0, permission.RootNodeID, false)
	requireHas(t, m, uid, "unknown-node", false)

	if err := m.Grant(ctx, uid, permission.GiveNodeID); err != nil {
		t.Fatalf("grant give: %v", err)
	}
	if err := m.Revoke(ctx, uid, permission.GiveNodeID); err != nil {
		t.Fatalf("revoke give: %v", err)
	}
	requireHas(t, m, uid, permission.GiveNodeID, false)

	if err := st.SetArchiveKV(ctx, uid, "permission", "grants_json", "not-json"); err != nil {
		t.Fatalf("seed malformed grants: %v", err)
	}
	got, err := m.Has(ctx, uid, permission.RootNodeID)
	if got || err == nil {
		t.Fatalf("malformed grants: Has=%v err=%v, want false and an error", got, err)
	}

	got, err = permission.New(nil).Has(ctx, uid, permission.RootNodeID)
	if got || err == nil {
		t.Fatalf("missing store: Has=%v err=%v, want false and an error", got, err)
	}
}

// TestPermissionGrantRevokeRoundtrip 验证授予撤销往返、重复操作与空集合写回 []
//
// TestPermissionGrantRevokeRoundtrip verifies grant/revoke round trips, repeated operations, and an empty array write
func TestPermissionGrantRevokeRoundtrip(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	m := permission.New(st)
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.Grant(ctx, 0, permission.RootNodeID); err == nil {
		t.Fatal("grant with uid=0 should fail")
	}
	if err := m.Grant(ctx, uid, "unknown-node"); err == nil {
		t.Fatal("grant with unknown node should fail")
	}
	if err := m.Revoke(ctx, uid, "unknown-node"); err == nil {
		t.Fatal("revoke with unknown node should fail")
	}

	if err := m.Grant(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("grant root: %v", err)
	}
	if err := m.Grant(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("duplicate grant: %v", err)
	}
	if err := m.Grant(ctx, uid, permission.ChatMuteNodeID); err != nil {
		t.Fatalf("grant leaf: %v", err)
	}
	list, err := m.ListGrants(ctx, uid)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(list) != 2 || list[0].ID != permission.RootNodeID || list[1].ID != permission.ChatMuteNodeID {
		t.Fatalf("granted nodes = %+v, want root then admin.chat.mute", list)
	}

	if err := m.Revoke(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("revoke root: %v", err)
	}
	if err := m.Revoke(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("duplicate revoke: %v", err)
	}
	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	if err := m.Revoke(ctx, uid, permission.ChatMuteNodeID); err != nil {
		t.Fatalf("revoke leaf: %v", err)
	}
	list, err = m.ListGrants(ctx, uid)
	if err != nil || len(list) != 0 {
		t.Fatalf("empty grants = %+v err=%v", list, err)
	}

	raw, err := st.GetArchiveKV(ctx, uid, "permission", "grants_json")
	if err != nil || raw != "[]" {
		t.Fatalf("stored grants = %q err=%v, want []", raw, err)
	}
}

// TestPermissionPersistenceReload 验证关闭并重新打开数据库后授予仍然生效
//
// TestPermissionPersistenceReload verifies grants still apply after the database is closed and reopened
func TestPermissionPersistenceReload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "example.db")
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	const uid = uint32(100001)
	if err := permission.New(st).Grant(ctx, uid, permission.PermNodeID); err != nil {
		t.Fatalf("grant admin.perm: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	reopened, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()

	reloaded := permission.New(reopened)
	requireHas(t, reloaded, uid, permission.PermNodeID, true)
	requireHas(t, reloaded, uid, permission.PermNodeAddNodeID, true)
	requireHas(t, reloaded, uid, permission.RootNodeID, false)
	list, err := reloaded.ListGrants(ctx, uid)
	if err != nil || len(list) != 1 || list[0].ID != permission.PermNodeID {
		t.Fatalf("reloaded grants = %+v err=%v", list, err)
	}
}

// TestBuiltinPermissionTree 验证内置权限树的 22 个节点按父节点在前的顺序注册
//
// TestBuiltinPermissionTree verifies the 22 built-in nodes register in parent-first order
func TestBuiltinPermissionTree(t *testing.T) {
	t.Parallel()
	m := permission.New(nil)
	nodes := m.Nodes()
	if len(nodes) != 22 {
		t.Fatalf("built-in nodes = %+v, want 22 nodes", nodes)
	}
	want := []string{
		permission.RootNodeID,
		permission.PermNodeID,
		permission.PermNodeAddNodeID,
		permission.PermNodeDelNodeID,
		permission.PermGroupAddNodeID,
		permission.PermGroupDelNodeID,
		permission.PermCheckAllNodeID,
		permission.AdminChatNodeID,
		permission.ChatMuteNodeID,
		permission.ChatUnmuteNodeID,
		permission.GiveNodeID,
		permission.TpNodeID,
		permission.AccountNodeID,
		permission.PhotoNodeID,
		permission.DebugNodeID,
		permission.OpNodeID,
		permission.OnlineNodeID,
		permission.LsNodeID,
		permission.TpsNodeID,
		permission.HelpNodeID,
		permission.PingNodeID,
		permission.PermCheckNodeID,
	}
	for i, node := range nodes {
		if node.ID != want[i] {
			t.Fatalf("node[%d] = %q, want %q", i, node.ID, want[i])
		}
		if !node.Builtin {
			t.Fatalf("node[%d] %q should be built in", i, node.ID)
		}
	}
	if nodes[0].Parent != "" {
		t.Fatalf("root parent = %q, want empty", nodes[0].Parent)
	}
	if nodes[1].Parent != permission.RootNodeID || nodes[7].Parent != permission.RootNodeID {
		t.Fatalf("second-level parents = %q / %q, want admin", nodes[1].Parent, nodes[7].Parent)
	}
}
