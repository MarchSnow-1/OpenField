// 本文件验证权限树的继承链判定、未授权安全失败、授予撤销往返与关闭重开后的持久化
// 测试使用临时 SQLite 数据库与 example 占位标识，不依赖外部服务
//
// This file verifies permission tree inheritance, fail-safe checks for unauthorized uids, grant and revoke round trips, and persistence across close and reopen
// Tests use a temporary SQLite database and example placeholders without external services
package permission_test

import (
	"context"
	"path/filepath"
	"testing"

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

func TestPermissionInheritanceChain(t *testing.T) {
	m := permission.New(openTestStore(t))
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.Grant(ctx, uid, permission.ChatMuteNodeID); err != nil {
		t.Fatalf("grant leaf: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	requireHas(t, m, uid, permission.ChatNodeID, false)
	requireHas(t, m, uid, permission.RootNodeID, false)

	if err := m.Grant(ctx, uid, permission.ChatNodeID); err != nil {
		t.Fatalf("grant middle: %v", err)
	}
	requireHas(t, m, uid, permission.ChatNodeID, true)
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	requireHas(t, m, uid, permission.RootNodeID, false)

	if err := m.Grant(ctx, uid, permission.RootNodeID); err != nil {
		t.Fatalf("grant root: %v", err)
	}
	for _, node := range []string{permission.RootNodeID, permission.ChatNodeID, permission.ChatMuteNodeID} {
		requireHas(t, m, uid, node, true)
	}

	if err := m.Revoke(ctx, uid, permission.ChatNodeID); err != nil {
		t.Fatalf("revoke middle: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
}

func TestPermissionUnauthorizedFailSafe(t *testing.T) {
	st := openTestStore(t)
	m := permission.New(st)
	ctx := context.Background()
	const uid = uint32(100001)

	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.ChatMuteNodeID, false)
	requireHas(t, m, 0, permission.RootNodeID, false)
	requireHas(t, m, uid, "unknown-node", false)

	if err := m.Grant(ctx, uid, permission.ChatMuteNodeID); err != nil {
		t.Fatalf("grant leaf: %v", err)
	}
	if err := m.Revoke(ctx, uid, permission.ChatMuteNodeID); err != nil {
		t.Fatalf("revoke leaf: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, false)
	requireHas(t, m, uid, permission.ChatNodeID, false)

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

func TestPermissionGrantRevokeRoundtrip(t *testing.T) {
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
		t.Fatalf("granted nodes = %+v, want root then chat.mute", list)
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

func TestPermissionPersistenceReload(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "example.db")
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	const uid = uint32(100001)
	if err := permission.New(st).Grant(ctx, uid, permission.ChatNodeID); err != nil {
		t.Fatalf("grant chat: %v", err)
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
	requireHas(t, reloaded, uid, permission.ChatNodeID, true)
	requireHas(t, reloaded, uid, permission.ChatMuteNodeID, true)
	requireHas(t, reloaded, uid, permission.RootNodeID, false)
	list, err := reloaded.ListGrants(ctx, uid)
	if err != nil || len(list) != 1 || list[0].ID != permission.ChatNodeID {
		t.Fatalf("reloaded grants = %+v err=%v", list, err)
	}
}

// TestBuiltinPermissionTree 验证内置权限树只保留 admin、chat 与 chat.mute
//
// TestBuiltinPermissionTree verifies the built-in permission tree keeps only admin, chat, and chat.mute
func TestBuiltinPermissionTree(t *testing.T) {
	m := permission.New(nil)
	nodes := m.Nodes()
	if len(nodes) != 3 {
		t.Fatalf("built-in nodes = %+v, want 3 nodes", nodes)
	}
	want := []string{permission.RootNodeID, permission.ChatNodeID, permission.ChatMuteNodeID}
	for i, node := range nodes {
		if node.ID != want[i] {
			t.Fatalf("node[%d] = %q, want %q", i, node.ID, want[i])
		}
	}
}
