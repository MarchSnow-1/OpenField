// 本文件实现基于标准库 database/sql 的通用关系型存储基类，通过 dialect 接口隔离 SQLite 与 MySQL 的建表与 UPSERT 语法差异
// 这样业务查询逻辑只需维护一份，后续新增或切换关系型数据库时无需改动上层代码
//
// This file implements the shared database/sql repository layer with a dialect interface isolating SQLite and MySQL DDL/UPSERT differences
// Business queries are maintained in one place so adding or switching relational backends requires no changes in upper layers
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// uidAllocateAttempts 是 UID 撞号后重新读取最大值并重试的次数上限
// 正常路径首次插入即成功，重试只覆盖多个实例并发读到相同 MAX(uid) 的情形
//
// uidAllocateAttempts bounds retries after a UID collision by re-reading the maximum and trying again
// The first insert normally succeeds, so retries only cover concurrent readers observing the same MAX(uid)
const uidAllocateAttempts = 8

// busyRetryAttempts 与 busyRetryDelay 描述写入遇到 SQLITE_BUSY 时的退避预算
// 每次重试线性增加等待时间，覆盖短时锁竞争而不让失败请求长时间挂起
//
// busyRetryAttempts and busyRetryDelay describe the backoff budget for SQLITE_BUSY write contention
// Each retry waits progressively longer, covering brief lock contention without leaving failed requests hanging
const (
	busyRetryAttempts = 12
	busyRetryDelay    = 25 * time.Millisecond
)

type sqlDialect interface {
	InitSchema(ctx context.Context, db *sql.DB) error
	UpsertPlayerQuery() string
	UpsertArchiveKVQuery() string
	// AllocateUIDQuery 在事务内递增独立序列并返回本轮分配到的 UID
	//
	// AllocateUIDQuery increments the dedicated sequence inside a transaction and returns the UID reserved for this round
	AllocateUIDQuery() string
	// DeleteAccountCascadeQueries 返回删号同事务级联清理档案与键值存档的语句
	//
	// DeleteAccountCascadeQueries returns statements that cascade profile and KV archive cleanup in the same delete transaction
	DeleteAccountCascadeQueries() []string
}

type sqlStore struct {
	db      *sql.DB
	dialect sqlDialect
}

func newSQLStore(ctx context.Context, db *sql.DB, dialect sqlDialect, cfg Config) (*sqlStore, error) {
	if cfg.MaxOpenConns > 0 {
		db.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping database: %w", err)
	}
	if err := dialect.InitSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: init schema: %w", err)
	}
	result := &sqlStore{
		db:      db,
		dialect: dialect,
	}
	if err := result.ensureReservedUIDAvailable(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return result, nil
}

// ensureReservedUIDAvailable 在启动时确认保留编号没有被旧账号占用，避免真实账号与内置虚拟好友共用编号
// 旧库正常按序列创建账号时不会到达该编号，此检查只覆盖手工导入或异常数据留下的冲突，冲突时拒绝启动并提示处理
//
// ensureReservedUIDAvailable confirms at startup that no legacy account occupies the reserved ID, so a real account never shares it with the built-in virtual friend
// A normally sequenced legacy database never reaches that ID, so this check only covers conflicts left by manual imports or abnormal data and refuses to start with a clear hint
func (s *sqlStore) ensureReservedUIDAvailable(ctx context.Context) error {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM accounts WHERE uid = ?`, ReservedVirtualFriendUID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: check reserved uid: %w", err)
	}
	return fmt.Errorf("store: uid %d is reserved for the built-in virtual friend but already belongs to an account; reassign that account before starting", ReservedVirtualFriendUID)
}

func (s *sqlStore) Close() error {
	return s.db.Close()
}

func (s *sqlStore) GetAccountByUsername(ctx context.Context, username string) (*Account, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT uid, username, password_hash, token, created_at FROM accounts WHERE username = ?`,
		username,
	)
	return scanAccount(row)
}

func (s *sqlStore) GetAccountByToken(ctx context.Context, token string) (*Account, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT uid, username, password_hash, token, created_at FROM accounts WHERE token = ?`,
		token,
	)
	return scanAccount(row)
}

func (s *sqlStore) GetAccountByUID(ctx context.Context, uid uint32) (*Account, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT uid, username, password_hash, token, created_at FROM accounts WHERE uid = ?`,
		uid,
	)
	return scanAccount(row)
}

func (s *sqlStore) CreateAccount(ctx context.Context, username, passwordHash, token string) (*Account, error) {
	var lastErr error
	for attempt := 0; attempt < uidAllocateAttempts+busyRetryAttempts; attempt++ {
		acc, err := s.createAccountOnce(ctx, username, passwordHash, token)
		if err == nil {
			return acc, nil
		}
		if !isUIDConflict(err) && !isBusyError(err) {
			return nil, err
		}
		lastErr = err
		if waitErr := busyBackoff(ctx, attempt); waitErr != nil {
			return nil, waitErr
		}
	}
	return nil, fmt.Errorf("store: allocate uid for %q after retries: %w", username, lastErr)
}

// createAccountOnce 在单个事务内递增 UID 序列并插入账号，冲突时回滚便于调用方重试
// SQLite 使用 _txlock=immediate 在事务开始取写锁，多连接下由 busy 退避重试兜底
//
// createAccountOnce reserves a uid from the sequence and inserts the account in one transaction, rolling back on conflict for the caller to retry
// SQLite uses _txlock=immediate to take the write lock at begin time, with busy backoff retries covering a larger connection pool
func (s *sqlStore) createAccountOnce(ctx context.Context, username, passwordHash, token string) (*Account, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin create account: %w", err)
	}
	defer tx.Rollback()

	nextUID, err := s.allocateUID(ctx, tx)
	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	_, err = tx.ExecContext(ctx,
		`INSERT INTO accounts (uid, username, password_hash, token, created_at) VALUES (?, ?, ?, ?, ?)`,
		nextUID, username, passwordHash, token, now,
	)
	if err != nil {
		return nil, fmt.Errorf("store: insert account %q: %w", username, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit create account %q: %w", username, err)
	}
	return &Account{
		UID:          nextUID,
		Username:     username,
		PasswordHash: passwordHash,
		Token:        token,
		CreatedAt:    now,
	}, nil
}

// allocateUID 在事务内从独立序列表中取号，兼容 RETURNING 与先更新后查询两种方言
// 序列只在创建账号时递增，删号不会回退，因此旧 UID 在删号后不会被下一个账号复用
// 取到保留给内置虚拟好友的编号时继续向后取号，保证真实账号不会占用该编号
//
// allocateUID reserves a uid from the dedicated sequence inside a transaction, supporting both RETURNING and update-then-select dialects
// The sequence only advances on account creation and never rewinds on deletion, so a deleted uid is not reused by the next account
// When the reserved virtual-friend uid comes up, allocation advances again so a real account never takes that ID
func (s *sqlStore) allocateUID(ctx context.Context, tx *sql.Tx) (uint32, error) {
	query := s.dialect.AllocateUIDQuery()
	returning := strings.Contains(strings.ToUpper(query), "RETURNING")
	for {
		var uid uint64
		if returning {
			if err := tx.QueryRowContext(ctx, query).Scan(&uid); err != nil {
				return 0, fmt.Errorf("store: allocate uid: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return 0, fmt.Errorf("store: advance uid sequence: %w", err)
			}
			if err := tx.QueryRowContext(ctx, `SELECT next_uid - 1 FROM uid_sequence WHERE id = 1`).Scan(&uid); err != nil {
				return 0, fmt.Errorf("store: read uid sequence: %w", err)
			}
		}
		if uid == 0 || uid > uint64(^uint32(0)) {
			return 0, fmt.Errorf("store: allocate uid: uid out of range: %d", uid)
		}
		if reservedUID(uint32(uid)) {
			continue
		}
		return uint32(uid), nil
	}
}

// isUIDConflict 区分主键撞号与用户名或令牌重复，只有撞号才值得重试分配
// SQLite 以 UNIQUE constraint failed accounts.uid 呈现，MySQL 以 Duplicate entry 加 PRIMARY 键名呈现
//
// isUIDConflict distinguishes a primary-key collision from duplicate username or token, and only the former warrants a retry
// SQLite reports UNIQUE constraint failed on accounts.uid, while MySQL reports Duplicate entry with the PRIMARY key name
func isUIDConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if strings.Contains(msg, "UNIQUE constraint failed") && strings.Contains(msg, "accounts.uid") {
		return true
	}
	return strings.Contains(msg, "Duplicate entry") && strings.Contains(msg, "PRIMARY")
}

func (s *sqlStore) UpdateAccountToken(ctx context.Context, uid uint32, token string) error {
	if token == "" {
		return errors.New("store: update account token: empty token")
	}
	// 先按令牌查询避免把同一令牌写进两个账号时只返回底层唯一约束错误
	//
	// Resolve the token first so assigning one token to two accounts yields a clear error instead of a raw constraint message
	if existing, err := s.GetAccountByToken(ctx, token); err == nil && existing.UID != uid {
		return fmt.Errorf("store: update account token: token already used by uid %d", existing.UID)
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET token = ? WHERE uid = ?`, token, uid)
	if err != nil {
		return fmt.Errorf("store: update account token: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update account token rows: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *sqlStore) UpdateAccountPasswordByUID(ctx context.Context, uid uint32, passwordHash, newToken string) (*Account, error) {
	acc, err := s.GetAccountByUID(ctx, uid)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE accounts SET password_hash = ?, token = ? WHERE uid = ?`, passwordHash, newToken, uid)
	if err != nil {
		return nil, fmt.Errorf("store: update account password uid=%d: %w", uid, err)
	}
	acc.PasswordHash = passwordHash
	acc.Token = newToken
	return acc, nil
}

func (s *sqlStore) DeleteAccountByUID(ctx context.Context, uid uint32) (*Account, error) {
	var lastErr error
	for attempt := 0; attempt < busyRetryAttempts; attempt++ {
		acc, err := s.deleteAccountOnce(ctx, uid)
		if err == nil {
			return acc, nil
		}
		if !isBusyError(err) {
			return nil, err
		}
		lastErr = err
		if waitErr := busyBackoff(ctx, attempt); waitErr != nil {
			return nil, waitErr
		}
	}
	return nil, fmt.Errorf("store: delete account uid=%d after %d attempts: %w", uid, busyRetryAttempts, lastErr)
}

// deleteAccountOnce 在同事务内按 UID 删除账号及其档案与键值存档
// 档案随账号一并清理后，即使 UID 序列因旧库升级回退，新账号也不会读到死者存档
//
// deleteAccountOnce removes the account together with its profile and KV archives in a single transaction
// Cleaning archives alongside the account prevents a new account from reading a deleted player's data even after a legacy sequence rewind
func (s *sqlStore) deleteAccountOnce(ctx context.Context, uid uint32) (*Account, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin delete account uid=%d: %w", uid, err)
	}
	defer tx.Rollback()

	var acc Account
	err = tx.QueryRowContext(ctx,
		`SELECT uid, username, password_hash, token, created_at FROM accounts WHERE uid = ?`, uid,
	).Scan(&acc.UID, &acc.Username, &acc.PasswordHash, &acc.Token, &acc.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: read account uid=%d: %w", uid, err)
	}
	for _, stmt := range s.dialect.DeleteAccountCascadeQueries() {
		if _, err := tx.ExecContext(ctx, stmt, uid); err != nil {
			return nil, fmt.Errorf("store: cascade delete uid=%d: %w", uid, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit delete account uid=%d: %w", uid, err)
	}
	return &acc, nil
}

// isBusyError 判断错误是否由 SQLITE_BUSY 或 database is locked 引起
// MySQL 侧对应的锁等待超时同样纳入退避，避免在短时争用下直接失败
//
// isBusyError reports whether an error stems from SQLITE_BUSY or a database lock message
// MySQL lock wait timeouts are also retried so short contention does not fail the request
func isBusyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "lock wait timeout")
}

// busyBackoff 在上下文允许的范围内等待锁竞争消退
// 等待被取消时返回上下文错误，让调用方立即停止重试
//
// busyBackoff waits for lock contention to subside within context bounds
// It returns the context error when cancelled so callers stop retrying immediately
func busyBackoff(ctx context.Context, attempt int) error {
	delay := time.Duration(attempt+1) * busyRetryDelay
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *sqlStore) ListAccounts(ctx context.Context) ([]*Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid, username, password_hash, token, created_at FROM accounts ORDER BY uid ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list accounts: %w", err)
	}
	defer rows.Close()
	var list []*Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.UID, &a.Username, &a.PasswordHash, &a.Token, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan account list: %w", err)
		}
		list = append(list, &a)
	}
	return list, rows.Err()
}

func (s *sqlStore) GetPlayer(ctx context.Context, playerID uint32) (*PlayerProfile, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT player_id, player_name, level, exp, head, sign, birthday, sex,
		       phone_background, phone_case, scene_id, channel_id, register_time, profile_json
		FROM players WHERE player_id = ?`, playerID)
	var p PlayerProfile
	err := row.Scan(
		&p.PlayerID, &p.PlayerName, &p.Level, &p.Exp, &p.Head, &p.Sign, &p.Birthday, &p.Sex,
		&p.PhoneBackground, &p.PhoneCase, &p.SceneID, &p.ChannelID, &p.RegisterTime, &p.ProfileJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: scan player %d: %w", playerID, err)
	}
	return &p, nil
}

func (s *sqlStore) SavePlayer(ctx context.Context, p *PlayerProfile) error {
	_, err := s.db.ExecContext(ctx, s.dialect.UpsertPlayerQuery(),
		p.PlayerID, p.PlayerName, p.Level, p.Exp, p.Head, p.Sign, p.Birthday, p.Sex,
		p.PhoneBackground, p.PhoneCase, p.SceneID, p.ChannelID, p.RegisterTime, p.ProfileJSON,
	)
	if err != nil {
		return fmt.Errorf("store: save player %d: %w", p.PlayerID, err)
	}
	return nil
}

func (s *sqlStore) GetArchiveKV(ctx context.Context, playerID uint32, namespace, key string) (string, error) {
	var val string
	err := s.db.QueryRowContext(ctx,
		`SELECT v FROM player_kv WHERE player_id = ? AND namespace = ? AND k = ?`,
		playerID, namespace, key,
	).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: get archive kv: %w", err)
	}
	return val, nil
}

func (s *sqlStore) SetArchiveKV(ctx context.Context, playerID uint32, namespace, key, value string) error {
	_, err := s.db.ExecContext(ctx, s.dialect.UpsertArchiveKVQuery(),
		playerID, namespace, key, value, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("store: set archive kv: %w", err)
	}
	return nil
}

func scanAccount(row *sql.Row) (*Account, error) {
	var a Account
	err := row.Scan(&a.UID, &a.Username, &a.PasswordHash, &a.Token, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: scan account: %w", err)
	}
	return &a, nil
}
