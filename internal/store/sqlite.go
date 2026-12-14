// 本文件实现基于纯 Go 驱动 modernc.org/sqlite 的 SQLite 存储方言与驱动注册
// 打开文件库时自动创建父目录并启用 WAL 与 busy_timeout，避免单机并发写入出现锁冲突且无需 CGO 编译环境
//
// This file implements the SQLite dialect and driver registration backed by pure-Go modernc.org/sqlite
// It creates parent directories automatically and enables WAL mode plus busy_timeout for safe local concurrency without CGO
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

func init() {
	RegisterDriver("sqlite", openSQLite)
	RegisterDriver("sqlite3", openSQLite)
}

type sqliteDialect struct{}

func openSQLite(ctx context.Context, cfg Config) (Store, error) {
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		dsn = "./data/openfield.db"
	}
	// 连接级 pragma 写入 DSN 让 modernc 驱动在每条新连接上重复执行
	// 配置 MaxOpenConns 大于一时，外键、busy 超时与 WAL 仍对所有连接生效
	//
	// Connection-level pragmas live in the DSN so the modernc driver applies them to every new connection
	// With MaxOpenConns greater than one, foreign keys, busy timeout, and WAL still hold on all connections
	dsn = withSQLitePragmas(dsn)
	dbPath := dsn
	if i := strings.IndexByte(dbPath, '?'); i >= 0 {
		dbPath = dbPath[:i]
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: mkdir %s: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite: %w", err)
	}
	// SQLite 单文件写并发由单连接串行化最稳定，同时配合 WAL 支持读写并行
	//
	// Limiting SQLite to a single open connection with WAL avoids SQLITE_BUSY write contention
	if cfg.MaxOpenConns == 0 {
		cfg.MaxOpenConns = 1
	}
	if cfg.MaxIdleConns == 0 {
		cfg.MaxIdleConns = 1
	}
	return newSQLStore(ctx, db, sqliteDialect{}, cfg)
}

// withSQLitePragmas 把各连接必须一致的 pragma 追加到 DSN 查询参数
// modernc 驱动的扩展参数（_pragma 等）由驱动消费，不传给 SQLite URI 解析
//
// withSQLitePragmas appends connection-scoped pragmas to the DSN query string
// The modernc driver consumes its underscore parameters before the name reaches SQLite URI parsing
func withSQLitePragmas(dsn string) string {
	base, query, hasQuery := strings.Cut(dsn, "?")
	values := url.Values{}
	if hasQuery {
		if parsed, err := url.ParseQuery(query); err == nil {
			values = parsed
		}
	}
	// 驱动会在每条连接上执行下面三个 shorthand 参数，配置项显式同名时保留用户取值
	//
	// The driver executes these shorthand parameters on every connection and preserves user-supplied values of the same name
	if values.Get("_journal_mode") == "" && values.Get("_journal") == "" {
		values.Set("_journal_mode", "WAL")
	}
	if values.Get("_busy_timeout") == "" && values.Get("_timeout") == "" {
		values.Set("_busy_timeout", "5000")
	}
	if values.Get("_foreign_keys") == "" && values.Get("_fk") == "" {
		values.Set("_foreign_keys", "1")
	}
	// 事务开始即取写锁，避免延迟事务在读锁升级写锁时收到 SQLITE_BUSY
	//
	// Acquire the write lock at transaction start so deferred transactions cannot fail while upgrading a read lock
	values.Set("_txlock", "immediate")
	return base + "?" + values.Encode()
}

func (sqliteDialect) InitSchema(ctx context.Context, db *sql.DB) error {
	ddl := []string{
		`CREATE TABLE IF NOT EXISTS accounts (
			uid INTEGER PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL DEFAULT '',
			token TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		);`,
		// UID 序列独立于账号表，删号后不回退，新账号不复用已删除账号的编号或其档案
		// The UID sequence lives outside the account table so deletions do not rewind allocation and a later account does not reuse a deleted UID or its archives
		`CREATE TABLE IF NOT EXISTS uid_sequence (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			next_uid INTEGER NOT NULL
		);`,
		`INSERT OR IGNORE INTO uid_sequence (id, next_uid) VALUES (1, 1000001);`,
		// 旧库升级时把已有最大 UID 纳入序列，避免新账号撞上历史账号
		//
		// Upgrade legacy databases by advancing the sequence past the largest existing UID to avoid collisions with historical accounts
		`UPDATE uid_sequence SET next_uid = MAX(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001));`,
		// 部分唯一索引只约束非空令牌，历史库中的空令牌不参与冲突判定
		//
		// The partial unique index constrains non-empty tokens only, so legacy empty tokens do not conflict
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_token_unique ON accounts(token) WHERE token <> '';`,
		`CREATE TABLE IF NOT EXISTS players (
			player_id INTEGER PRIMARY KEY,
			player_name TEXT NOT NULL,
			level INTEGER NOT NULL DEFAULT 1,
			exp INTEGER NOT NULL DEFAULT 0,
			head INTEGER NOT NULL DEFAULT 9001,
			sign TEXT NOT NULL DEFAULT '',
			birthday TEXT NOT NULL DEFAULT '2000-01-01',
			sex INTEGER NOT NULL DEFAULT 0,
			phone_background INTEGER NOT NULL DEFAULT 8001,
			phone_case INTEGER NOT NULL DEFAULT 7000,
			scene_id INTEGER NOT NULL DEFAULT 9999,
			channel_id INTEGER NOT NULL DEFAULT 1,
			register_time INTEGER NOT NULL,
			profile_json TEXT NOT NULL DEFAULT '{}'
		);`,
		`CREATE TABLE IF NOT EXISTS player_kv (
			player_id INTEGER NOT NULL,
			namespace TEXT NOT NULL,
			k TEXT NOT NULL,
			v TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (player_id, namespace, k)
		);`,
	}
	for _, stmt := range ddl {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("sqlite ddl: %w", err)
		}
	}
	return nil
}

func (sqliteDialect) UpsertPlayerQuery() string {
	return `
		INSERT INTO players (
			player_id, player_name, level, exp, head, sign, birthday, sex,
			phone_background, phone_case, scene_id, channel_id, register_time, profile_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(player_id) DO UPDATE SET
			player_name = excluded.player_name,
			level = excluded.level,
			exp = excluded.exp,
			head = excluded.head,
			sign = excluded.sign,
			birthday = excluded.birthday,
			sex = excluded.sex,
			phone_background = excluded.phone_background,
			phone_case = excluded.phone_case,
			scene_id = excluded.scene_id,
			channel_id = excluded.channel_id,
			register_time = excluded.register_time,
			profile_json = excluded.profile_json`
}

func (sqliteDialect) UpsertArchiveKVQuery() string {
	return `
		INSERT INTO player_kv (player_id, namespace, k, v, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(player_id, namespace, k) DO UPDATE SET
			v = excluded.v,
			updated_at = excluded.updated_at`
}

func (sqliteDialect) AllocateUIDQuery() string {
	return `UPDATE uid_sequence SET next_uid = next_uid + 1 WHERE id = 1 RETURNING next_uid - 1`
}

func (sqliteDialect) DeleteAccountCascadeQueries() []string {
	return []string{
		`DELETE FROM player_kv WHERE player_id = ?`,
		`DELETE FROM players WHERE player_id = ?`,
		`DELETE FROM accounts WHERE uid = ?`,
	}
}
