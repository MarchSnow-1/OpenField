// 本文件实现 MySQL 存储方言（建表 DDL、UTF8MB4 字符集与 ON DUPLICATE KEY UPDATE）及统一驱动注册入口
// 本包空白导入 github.com/go-sql-driver/mysql，配置 storage.driver 设为 mysql 后即可直接复用全部仓储逻辑
//
// This file implements the MySQL dialect (UTF8MB4 DDL and ON DUPLICATE KEY UPDATE) and registers the mysql driver hook
// This package blank-imports github.com/go-sql-driver/mysql so setting storage.driver to mysql reuses the entire repository layer
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	_ "github.com/go-sql-driver/mysql"
)

func init() {
	RegisterDriver("mysql", openMySQL)
}

type mysqlDialect struct{}

func openMySQL(ctx context.Context, cfg Config) (Store, error) {
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, errors.New("store: mysql dsn is required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open mysql: %w", err)
	}
	if cfg.MaxOpenConns == 0 {
		cfg.MaxOpenConns = 32
	}
	if cfg.MaxIdleConns == 0 {
		cfg.MaxIdleConns = 16
	}
	return newSQLStore(ctx, db, mysqlDialect{}, cfg)
}

func (mysqlDialect) InitSchema(ctx context.Context, db *sql.DB) error {
	ddl := []string{
		`CREATE TABLE IF NOT EXISTS accounts (
			uid INT UNSIGNED NOT NULL PRIMARY KEY,
			username VARCHAR(128) NOT NULL UNIQUE,
			password_hash VARCHAR(128) NOT NULL DEFAULT '',
			token VARCHAR(128) NOT NULL DEFAULT '',
			created_at BIGINT NOT NULL,
			INDEX idx_accounts_token (token)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;`,
		`CREATE TABLE IF NOT EXISTS uid_sequence (
			id TINYINT UNSIGNED NOT NULL PRIMARY KEY,
			next_uid INT UNSIGNED NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;`,
		`INSERT IGNORE INTO uid_sequence (id, next_uid) VALUES (1, 1000001);`,
		`UPDATE uid_sequence SET next_uid = GREATEST(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001));`,
		`CREATE TABLE IF NOT EXISTS players (
			player_id INT UNSIGNED NOT NULL PRIMARY KEY,
			player_name VARCHAR(64) NOT NULL,
			level INT UNSIGNED NOT NULL DEFAULT 1,
			exp INT UNSIGNED NOT NULL DEFAULT 0,
			head INT UNSIGNED NOT NULL DEFAULT 9001,
			sign VARCHAR(256) NOT NULL DEFAULT '',
			birthday VARCHAR(32) NOT NULL DEFAULT '2000-01-01',
			sex INT UNSIGNED NOT NULL DEFAULT 0,
			phone_background INT UNSIGNED NOT NULL DEFAULT 8001,
			phone_case INT UNSIGNED NOT NULL DEFAULT 7000,
			scene_id INT UNSIGNED NOT NULL DEFAULT 9999,
			channel_id INT UNSIGNED NOT NULL DEFAULT 1,
			register_time BIGINT NOT NULL,
			profile_json MEDIUMTEXT NOT NULL DEFAULT ('{}')
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;`,
		`CREATE TABLE IF NOT EXISTS player_kv (
			player_id INT UNSIGNED NOT NULL,
			namespace VARCHAR(128) NOT NULL,
			k VARCHAR(256) NOT NULL,
			v TEXT NOT NULL,
			updated_at BIGINT NOT NULL,
			PRIMARY KEY (player_id, namespace, k)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;`,
	}
	for _, stmt := range ddl {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("mysql ddl: %w", err)
		}
	}
	return ensureMySQLTokenUniqueIndex(ctx, db)
}

// ensureMySQLTokenUniqueIndex 以可重复执行的方式建立非空令牌的唯一索引
// MySQL 不支持部分索引，生成列把空令牌映射为 NULL，因此空令牌不参与唯一性判定
//
// ensureMySQLTokenUniqueIndex creates the unique index on non-empty tokens in an idempotent way
// MySQL has no partial indexes, so a generated column maps empty tokens to NULL and excludes them from uniqueness checks
func ensureMySQLTokenUniqueIndex(ctx context.Context, db *sql.DB) error {
	var count int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'accounts' AND COLUMN_NAME = 'token_unique'`,
	).Scan(&count); err != nil {
		return fmt.Errorf("mysql ddl: check token_unique column: %w", err)
	}
	if count == 0 {
		if _, err := db.ExecContext(ctx,
			`ALTER TABLE accounts ADD COLUMN token_unique VARCHAR(128) GENERATED ALWAYS AS (NULLIF(token, '')) STORED`,
		); err != nil {
			return fmt.Errorf("mysql ddl: add token_unique column: %w", err)
		}
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'accounts' AND INDEX_NAME = 'idx_accounts_token_unique'`,
	).Scan(&count); err != nil {
		return fmt.Errorf("mysql ddl: check token index: %w", err)
	}
	if count == 0 {
		if _, err := db.ExecContext(ctx, `CREATE UNIQUE INDEX idx_accounts_token_unique ON accounts(token_unique)`); err != nil {
			return fmt.Errorf("mysql ddl: create token index: %w", err)
		}
	}
	return nil
}

func (mysqlDialect) UpsertPlayerQuery() string {
	return `
		INSERT INTO players (
			player_id, player_name, level, exp, head, sign, birthday, sex,
			phone_background, phone_case, scene_id, channel_id, register_time, profile_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			player_name = VALUES(player_name),
			level = VALUES(level),
			exp = VALUES(exp),
			head = VALUES(head),
			sign = VALUES(sign),
			birthday = VALUES(birthday),
			sex = VALUES(sex),
			phone_background = VALUES(phone_background),
			phone_case = VALUES(phone_case),
			scene_id = VALUES(scene_id),
			channel_id = VALUES(channel_id),
			register_time = VALUES(register_time),
			profile_json = VALUES(profile_json)`
}

func (mysqlDialect) UpsertArchiveKVQuery() string {
	return `
		INSERT INTO player_kv (player_id, namespace, k, v, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			v = VALUES(v),
			updated_at = VALUES(updated_at)`
}

func (mysqlDialect) AllocateUIDQuery() string {
	return `UPDATE uid_sequence SET next_uid = next_uid + 1 WHERE id = 1`
}

func (mysqlDialect) DeleteAccountCascadeQueries() []string {
	return []string{
		`DELETE FROM player_kv WHERE player_id = ?`,
		`DELETE FROM players WHERE player_id = ?`,
		`DELETE FROM accounts WHERE uid = ?`,
	}
}
