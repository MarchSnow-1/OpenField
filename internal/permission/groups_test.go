// 本文件验证权限组的默认组全员生效、组定义与节点管理、成员加入移出、成员时效、内置保护与持久化
// 测试使用临时 SQLite 数据库与 example 占位标识，组定义写入保留玩家编号 0 的存档行
//
// This file verifies implicit default-group coverage, group definitions and nodes, membership edits, membership expiry, built-in protection, and persistence
// Tests use a temporary SQLite database and example placeholders, with group definitions stored on the reserved player ID 0 row
package permission_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"openfield/internal/permission"
	"openfield/internal/store"
)

// TestGroupsDefaultAppliesToEveryone 验证默认组不需要任何配置即授予 help、ping 与 perm.check
//
// TestGroupsDefaultAppliesToEveryone verifies the default group grants help, ping, and perm.check without any configuration
func TestGroupsDefaultAppliesToEveryone(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	const uid = uint32(100001)
	for _, node := range []string{
		permission.HelpNodeID,
		permission.PingNodeID,
		permission.PermCheckNodeID,
	} {
		requireHas(t, m, uid, node, true)
	}
	requireHas(t, m, uid, permission.RootNodeID, false)
	requireHas(t, m, uid, permission.PermNodeID, false)

	groups, err := m.PlayerGroups(context.Background(), uid)
	if err != nil {
		t.Fatalf("player groups: %v", err)
	}
	if len(groups) != 1 || groups[0] != permission.DefaultGroupID {
		t.Fatalf("default memberships = %v", groups)
	}
}

// TestGroupManagementRoundtrip 验证创建组、组节点授予、成员加入移出、组节点撤销与删除组
//
// TestGroupManagementRoundtrip verifies group creation, node grants, membership add and remove, node revoke, and group deletion
func TestGroupManagementRoundtrip(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.CreateGroup(ctx, "moderators"); err != nil {
		t.Fatalf("create group: %v", err)
	}
	groups, err := m.Groups(ctx)
	if err != nil || len(groups) != 2 || groups[0].ID != permission.DefaultGroupID || groups[1].ID != "moderators" {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}

	if err := m.GrantGroupNode(ctx, "moderators", "chat.mute"); err != nil {
		t.Fatalf("grant group node: %v", err)
	}
	if err := m.AddGroupMember(ctx, uid, "moderators"); err != nil {
		t.Fatalf("add member: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	requireHas(t, m, uid, permission.ChatUnmuteNodeID, false)
	requireHas(t, m, uid, permission.RootNodeID, false)

	memberships, _ := m.PlayerGroups(ctx, uid)
	if len(memberships) != 2 || memberships[1] != "moderators" {
		t.Fatalf("memberships = %v", memberships)
	}

	if err := m.RemoveGroupMember(ctx, uid, "moderators"); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, false)

	if err := m.AddGroupMember(ctx, uid, "moderators"); err != nil {
		t.Fatalf("re-add member: %v", err)
	}
	if err := m.RevokeGroupNode(ctx, "moderators", permission.ChatMuteNodeID); err != nil {
		t.Fatalf("revoke group node: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, false)

	if err := m.DeleteGroup(ctx, "moderators"); err != nil {
		t.Fatalf("delete group: %v", err)
	}
	if err := m.DeleteGroup(ctx, "moderators"); !errors.Is(err, permission.ErrGroupNotFound) {
		t.Fatalf("second delete error = %v, want ErrGroupNotFound", err)
	}
	groups, _ = m.Groups(ctx)
	if len(groups) != 1 || groups[0].ID != permission.DefaultGroupID {
		t.Fatalf("groups after delete = %+v", groups)
	}
}

// TestDefaultGroupNodeExtension 验证给默认组追加节点后对所有玩家生效，且历史别名归一
//
// TestDefaultGroupNodeExtension verifies extending the default group applies to every player and normalizes legacy aliases
func TestDefaultGroupNodeExtension(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.GrantGroupNode(ctx, permission.DefaultGroupID, "chat.mute"); err != nil {
		t.Fatalf("grant default group node: %v", err)
	}
	requireHas(t, m, uid, permission.ChatMuteNodeID, true)
	requireHas(t, m, uid, permission.ChatUnmuteNodeID, false)

	if err := m.GrantGroupNode(ctx, permission.DefaultGroupID, "admin.ls"); err != nil {
		t.Fatalf("grant admin.ls to default: %v", err)
	}
	requireHas(t, m, uid, permission.LsNodeID, true)
}

// TestGroupMembershipExpiry 验证组成员到期后自动失效，PlayerGroups 不再返回该组
//
// TestGroupMembershipExpiry verifies a group membership expires automatically and disappears from PlayerGroups
func TestGroupMembershipExpiry(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	m := permission.New(st)
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.CreateGroup(ctx, "temporary"); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := m.GrantGroupNode(ctx, "temporary", permission.GiveNodeID); err != nil {
		t.Fatalf("grant node: %v", err)
	}
	until := time.Now().Add(time.Hour).Unix()
	if err := m.AddGroupMemberUntil(ctx, uid, "temporary", until); err != nil {
		t.Fatalf("add timed member: %v", err)
	}
	requireHas(t, m, uid, permission.GiveNodeID, true)
	expiries, err := m.PlayerGroupExpiries(ctx, uid)
	if err != nil || expiries["temporary"] != until {
		t.Fatalf("group expiries = %v err=%v, want %d", expiries, err, until)
	}

	patched, err := json.Marshal(map[string]int64{"temporary": time.Now().Add(-time.Minute).Unix()})
	if err != nil {
		t.Fatalf("marshal patched expiry: %v", err)
	}
	if err := st.SetArchiveKV(ctx, uid, "permission", "groups_expiry_json", string(patched)); err != nil {
		t.Fatalf("patch membership expiry: %v", err)
	}
	requireHas(t, m, uid, permission.GiveNodeID, false)
	groups, err := m.PlayerGroups(ctx, uid)
	if err != nil {
		t.Fatalf("player groups after expiry: %v", err)
	}
	if len(groups) != 1 || groups[0] != permission.DefaultGroupID {
		t.Fatalf("expired membership should disappear: %v", groups)
	}
	if expiries, err = m.PlayerGroupExpiries(ctx, uid); err != nil || len(expiries) != 0 {
		t.Fatalf("expired group expiries = %v err=%v, want empty", expiries, err)
	}
}

// TestGroupProtectionAndValidation 验证内置组保护、默认组成员保护、标识校验与未知组错误
//
// TestGroupProtectionAndValidation verifies built-in protection, default membership protection, ID validation, and unknown-group errors
func TestGroupProtectionAndValidation(t *testing.T) {
	t.Parallel()
	m := permission.New(openTestStore(t))
	ctx := context.Background()
	const uid = uint32(100001)

	if err := m.DeleteGroup(ctx, permission.DefaultGroupID); !errors.Is(err, permission.ErrBuiltinGroup) {
		t.Fatalf("delete default error = %v, want ErrBuiltinGroup", err)
	}
	if err := m.RemoveGroupMember(ctx, uid, permission.DefaultGroupID); !errors.Is(err, permission.ErrDefaultMembership) {
		t.Fatalf("remove default error = %v, want ErrDefaultMembership", err)
	}
	if err := m.AddGroupMember(ctx, uid, permission.DefaultGroupID); err != nil {
		t.Fatalf("joining default should be a no-op: %v", err)
	}
	if err := m.AddGroupMember(ctx, uid, "missing"); !errors.Is(err, permission.ErrGroupNotFound) {
		t.Fatalf("missing group error = %v, want ErrGroupNotFound", err)
	}
	if err := m.GrantGroupNode(ctx, "missing", permission.GiveNodeID); !errors.Is(err, permission.ErrGroupNotFound) {
		t.Fatalf("grant node on missing group error = %v, want ErrGroupNotFound", err)
	}
	if err := m.GrantGroupNode(ctx, permission.DefaultGroupID, "unknown-node"); err == nil {
		t.Fatal("granting an unknown node to a group should fail")
	}
	for _, id := range []string{"", "Example", "example group", "with/slash"} {
		if err := m.CreateGroup(ctx, id); err == nil {
			t.Fatalf("invalid group id %q should be rejected", id)
		}
	}
	if err := m.CreateGroup(ctx, "moderators"); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := m.CreateGroup(ctx, "moderators"); !errors.Is(err, permission.ErrGroupExists) {
		t.Fatalf("duplicate group error = %v, want ErrGroupExists", err)
	}
}

// TestGroupsPersistenceReload 验证组定义、组节点与成员关系在关闭重开后仍然生效
//
// TestGroupsPersistenceReload verifies group definitions, nodes, and membership remain effective after closing and reopening
func TestGroupsPersistenceReload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "example.db")
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	const uid = uint32(100001)
	m := permission.New(st)
	if err := m.CreateGroup(ctx, "moderators"); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := m.GrantGroupNode(ctx, "moderators", permission.ChatMuteNodeID); err != nil {
		t.Fatalf("grant group node: %v", err)
	}
	if err := m.AddGroupMember(ctx, uid, "moderators"); err != nil {
		t.Fatalf("add member: %v", err)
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
	requireHas(t, reloaded, uid, permission.ChatMuteNodeID, true)
	groups, err := reloaded.Groups(ctx)
	if err != nil || len(groups) != 2 || groups[1].ID != "moderators" || len(groups[1].Nodes) != 1 {
		t.Fatalf("reloaded groups = %+v err=%v", groups, err)
	}
}
