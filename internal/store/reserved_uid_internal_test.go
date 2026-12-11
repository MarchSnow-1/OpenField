// 本文件验证账号编号分配会跳过保留给内置虚拟好友的编号
// 测试直接把序列推到保留编号之前，确认下一个真实账号拿到保留编号之后的值，且保留编号上不存在账号记录
//
// This file verifies account ID allocation skips the ID reserved for the built-in virtual friend
// The test advances the sequence to just before the reserved ID and confirms the next real account receives the following value while no account exists on the reserved ID
package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllocateUIDSkipsReservedVirtualFriendUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := Open(ctx, Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db")})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sqlStoreValue, ok := st.(*sqlStore)
	if !ok {
		t.Fatalf("sqlite store type = %T", st)
	}
	if _, err := sqlStoreValue.db.ExecContext(ctx, `UPDATE uid_sequence SET next_uid = ? WHERE id = 1`, ReservedVirtualFriendUID); err != nil {
		t.Fatalf("seed uid sequence: %v", err)
	}

	acc, err := st.CreateAccount(ctx, "example", "hash-example", "token-example")
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if want := ReservedVirtualFriendUID + 1; acc.UID != want {
		t.Fatalf("allocated uid = %d, want %d", acc.UID, want)
	}
	if reservedUID(acc.UID) {
		t.Fatalf("allocated uid %d must not be reserved", acc.UID)
	}
	if _, err := st.GetAccountByUID(ctx, ReservedVirtualFriendUID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reserved uid should have no account: err=%v", err)
	}
}

// TestOpenRejectsLegacyAccountOnReservedUID 验证旧库若已有账号占用保留编号，启动会返回明确错误而不是与虚拟好友冲突
//
// TestOpenRejectsLegacyAccountOnReservedUID verifies startup returns a clear error when a legacy account occupies the reserved ID instead of colliding with the virtual friend
func TestOpenRejectsLegacyAccountOnReservedUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "example.db")
	st, err := Open(ctx, Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlStoreValue, ok := st.(*sqlStore)
	if !ok {
		t.Fatalf("sqlite store type = %T", st)
	}
	acc, err := st.CreateAccount(ctx, "example", "hash-example", "token-example")
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := sqlStoreValue.db.ExecContext(ctx, `UPDATE accounts SET uid = ? WHERE uid = ?`, ReservedVirtualFriendUID, acc.UID); err != nil {
		t.Fatalf("move account onto reserved uid: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	reopened, err := Open(ctx, Config{Driver: "sqlite", DSN: dbPath})
	if err == nil || !strings.Contains(err.Error(), "reserved for the built-in virtual friend") {
		t.Fatalf("reopen with a reserved-uid account error = %v, want a clear reserved-uid error", err)
	}
	if reopened != nil {
		t.Logf("reopen returned a store handle alongside the error: %T", reopened)
	}
}
