// 本文件验证 SQLite 统一存储实现在账号创建、令牌更新、玩家档案跨重启持久化与键值存档读写上的正确性
// 测试全部在临时目录中执行并使用 example 通用占位值，不污染工作区文件
//
// This file tests the SQLite Store implementation across account creation, token updates, player profile persistence across reopens, and archive KV reads/writes
// All tests run inside t.TempDir() with generic example fixtures so the workspace remains clean
package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"openfield/internal/store"
)

func TestSQLiteStorePersistence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "nested", "example.db")

	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	acc, err := st.CreateAccount(ctx, "example", "hash-example", "token-example-1")
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if acc.UID != 1000001 {
		t.Fatalf("expected initial uid 1000001, got %d", acc.UID)
	}

	if err := st.UpdateAccountToken(ctx, acc.UID, "token-example-2"); err != nil {
		t.Fatalf("update token: %v", err)
	}

	profile := &store.PlayerProfile{
		PlayerID:        acc.UID,
		PlayerName:      "example",
		Level:           5,
		Exp:             120,
		Head:            9001,
		Sign:            "example sign",
		Birthday:        "2000-01-01",
		PhoneBackground: 8001,
		PhoneCase:       7000,
		SceneID:         9999,
		ChannelID:       2,
		RegisterTime:    acc.CreatedAt,
		ProfileJSON:     `{"starter":true}`,
	}
	if err := st.SavePlayer(ctx, profile); err != nil {
		t.Fatalf("save player: %v", err)
	}
	if err := st.SetArchiveKV(ctx, acc.UID, "client", "example_key", "example_val"); err != nil {
		t.Fatalf("set kv: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	// 重新打开同一数据库文件，验证所有数据均已落盘保留
	//
	// Reopen the same database file to verify all records persisted cleanly
	st2, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("reopen sqlite: %v", err)
	}
	defer st2.Close()

	gotAcc, err := st2.GetAccountByToken(ctx, "token-example-2")
	if err != nil || gotAcc.UID != acc.UID || gotAcc.Username != "example" {
		t.Fatalf("reopened account mismatch: got=%+v err=%v", gotAcc, err)
	}

	gotPlayer, err := st2.GetPlayer(ctx, acc.UID)
	if err != nil || gotPlayer.PlayerName != "example" || gotPlayer.Level != 5 || gotPlayer.ChannelID != 2 {
		t.Fatalf("reopened player mismatch: got=%+v err=%v", gotPlayer, err)
	}

	gotVal, err := st2.GetArchiveKV(ctx, acc.UID, "client", "example_key")
	if err != nil || gotVal != "example_val" {
		t.Fatalf("reopened kv mismatch: val=%q err=%v", gotVal, err)
	}

	if _, err := st2.GetArchiveKV(ctx, acc.UID, "client", "missing_key"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing key, got %v", err)
	}
}

// TestSQLiteConcurrentCreateAccountUIDUnique 验证并发创建账号时 UID 连续且唯一
// 起始 UID 保持七位 1000001，所有新账号通过唯一键分配且无重复
//
// TestSQLiteConcurrentCreateAccountUIDUnique verifies concurrent account creation yields consecutive unique UIDs
// The starting UID remains the seven-digit 1000001 and every account is allocated through a unique key without duplicates
func TestSQLiteConcurrentCreateAccountUIDUnique(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db")})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	const workers = 32
	var wg sync.WaitGroup
	uids := make(chan uint32, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			acc, err := st.CreateAccount(ctx, fmt.Sprintf("example-%d", i), "hash-example", fmt.Sprintf("token-example-%d", i))
			if err != nil {
				errs <- err
				return
			}
			uids <- acc.UID
		}(i)
	}
	wg.Wait()
	close(uids)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent create account: %v", err)
	}

	seen := make(map[uint32]bool, workers)
	for uid := range uids {
		if seen[uid] {
			t.Errorf("duplicate uid %d", uid)
		}
		seen[uid] = true
	}
	if len(seen) != workers {
		t.Fatalf("expected %d unique uids, got %d", workers, len(seen))
	}
	for i := 0; i < workers; i++ {
		want := uint32(1000001 + i)
		if !seen[want] {
			t.Errorf("missing uid %d", want)
		}
	}
}

// TestSQLiteCreateAccountRejectsDuplicateToken 验证令牌唯一性约束覆盖空令牌以外的重复值
//
// TestSQLiteCreateAccountRejectsDuplicateToken verifies token uniqueness is enforced for duplicate non-empty values
func TestSQLiteCreateAccountRejectsDuplicateToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db")})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	if _, err := st.CreateAccount(ctx, "example-first", "hash-example", "token-example-shared"); err != nil {
		t.Fatalf("create first account: %v", err)
	}
	if _, err := st.CreateAccount(ctx, "example-second", "hash-example", "token-example-shared"); err == nil {
		t.Fatal("expected duplicate token to be rejected")
	}
}

// TestSQLiteUpdateAccountTokenMissingUID 验证更新不存在账号的令牌返回明确错误
//
// TestSQLiteUpdateAccountTokenMissingUID verifies updating a token for a missing account returns an explicit error
func TestSQLiteUpdateAccountTokenMissingUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db")})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	if err := st.UpdateAccountToken(ctx, 1000001, "token-example"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing uid, got %v", err)
	}
}

// TestSQLitePragmasWithMultipleConnections 验证多连接配置下 WAL 模式生效且并发读写均成功
// busy_timeout 与 foreign_keys 写入 DSN 随每条连接建立而应用，避免连接池放大后语义漂移
//
// TestSQLitePragmasWithMultipleConnections verifies WAL mode is active and concurrent reads and writes succeed with a larger pool
// busy_timeout and foreign_keys live in the DSN so they apply as each connection opens, avoiding semantic drift when the pool grows
func TestSQLitePragmasWithMultipleConnections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "example.db")
	st, err := store.Open(ctx, store.Config{
		Driver:       "sqlite",
		DSN:          dbPath,
		MaxOpenConns: 4,
		MaxIdleConns: 4,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("example_key_%d", i)
			if err := st.SetArchiveKV(ctx, 1000001, "client", key, "example_val"); err != nil {
				errs <- err
				return
			}
			if _, err := st.GetArchiveKV(ctx, 1000001, "client", key); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent kv access: %v", err)
	}

	// WAL 模式在首次写入后会生成 -wal 旁路文件，据此确认 pragma 已实际生效
	//
	// WAL mode creates a -wal sidecar file after the first write, confirming the pragma took effect
	if _, err := os.Stat(dbPath + "-wal"); err != nil {
		t.Fatalf("expected WAL sidecar file: %v", err)
	}
}

// TestSQLiteDeleteAccountDoesNotRecycleUID 验证删号后新账号不会复用旧 UID，也不会继承旧档案
// 先建号并写入玩家档案与键值存档，删号后再建号并检查 UID 递增且旧档案不可读
//
// TestSQLiteDeleteAccountDoesNotRecycleUID verifies that deleting an account does not recycle its UID or leak old archives
// It creates an account with a profile and KV record, deletes it, then asserts the next account gets a fresh UID with no old data
func TestSQLiteDeleteAccountDoesNotRecycleUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "example.db")})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	victim, err := st.CreateAccount(ctx, "example-victim", "hash-example", "token-example-victim")
	if err != nil {
		t.Fatalf("create victim account: %v", err)
	}
	profile := &store.PlayerProfile{
		PlayerID:     victim.UID,
		PlayerName:   "example-victim",
		Level:        99,
		RegisterTime: victim.CreatedAt,
		ProfileJSON:  `{"secret":"example-secret"}`,
	}
	if err := st.SavePlayer(ctx, profile); err != nil {
		t.Fatalf("save victim profile: %v", err)
	}
	if err := st.SetArchiveKV(ctx, victim.UID, "client", "example_key", "example-secret"); err != nil {
		t.Fatalf("set victim kv: %v", err)
	}

	if _, err := st.DeleteAccountByUID(ctx, victim.UID); err != nil {
		t.Fatalf("delete victim account: %v", err)
	}

	// 级联删除后旧 UID 的档案与键值记录均不可读
	//
	// After cascading deletion, the old UID's profile and KV records are no longer readable
	if _, err := st.GetPlayer(ctx, victim.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted player profile still present: %v", err)
	}
	if _, err := st.GetArchiveKV(ctx, victim.UID, "client", "example_key"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted archive kv still present: %v", err)
	}

	heir, err := st.CreateAccount(ctx, "example-heir", "hash-example", "token-example-heir")
	if err != nil {
		t.Fatalf("create heir account: %v", err)
	}
	if heir.UID == victim.UID || heir.UID <= victim.UID {
		t.Fatalf("heir uid %d must be greater than deleted uid %d", heir.UID, victim.UID)
	}
	if _, err := st.GetPlayer(ctx, heir.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("new account inherited a profile: %v", err)
	}
	if _, err := st.GetArchiveKV(ctx, heir.UID, "client", "example_key"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("new account inherited archive kv: %v", err)
	}
}

// TestSQLiteConcurrentCreateAccountMultipleConnections 验证多连接下并发建号全部成功
// 使用 MaxOpenConns=4 与 32 个 goroutine，确认独立 UID 序列与 busy 退避在大连接池下不丢号
//
// TestSQLiteConcurrentCreateAccountMultipleConnections verifies concurrent account creation succeeds across multiple connections
// It uses MaxOpenConns=4 with 32 goroutines, confirming the dedicated sequence and busy backoff avoid lost allocations on a larger pool
func TestSQLiteConcurrentCreateAccountMultipleConnections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Driver:       "sqlite",
		DSN:          filepath.Join(t.TempDir(), "example.db"),
		MaxOpenConns: 4,
		MaxIdleConns: 4,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	const workers = 32
	var wg sync.WaitGroup
	uids := make(chan uint32, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			acc, err := st.CreateAccount(ctx, fmt.Sprintf("example-%d", i), "hash-example", fmt.Sprintf("token-example-%d", i))
			if err != nil {
				errs <- err
				return
			}
			uids <- acc.UID
		}(i)
	}
	wg.Wait()
	close(uids)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent create account on 4 connections: %v", err)
	}

	seen := make(map[uint32]bool, workers)
	for uid := range uids {
		if seen[uid] {
			t.Errorf("duplicate uid %d", uid)
		}
		seen[uid] = true
	}
	if len(seen) != workers {
		t.Fatalf("expected %d unique uids, got %d", workers, len(seen))
	}
	for i := 0; i < workers; i++ {
		want := uint32(1000001 + i)
		if !seen[want] {
			t.Errorf("missing uid %d", want)
		}
	}
}

// TestMySQLDriverLinked 验证 MySQL 驱动已链接到二进制中
// 本包空白导入 go-sql-driver/mysql，配置 mysql 后端时 sql.Open 不会因驱动缺失而失败
//
// TestMySQLDriverLinked verifies the MySQL driver is linked into the binary
// This package blank-imports go-sql-driver/mysql so sql.Open succeeds when the mysql backend is configured
func TestMySQLDriverLinked(t *testing.T) {
	t.Parallel()
	found := false
	for _, name := range sql.Drivers() {
		if name == "mysql" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("mysql driver not registered, available drivers: %v", sql.Drivers())
	}
}
