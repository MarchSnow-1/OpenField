# Persistent Storage

> Source files: `internal/store/store.go`, `internal/store/sqlstore.go`, `internal/store/sqlite.go`, `internal/store/mysql.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

## 1. Module Positioning and Responsibility Boundaries

This module provides the unified persistence abstraction and relational implementation for the OpenField server: `store.go` defines the `Store` aggregate interface, the `Account` / `PlayerProfile` domain models, and the driver registration factory; `sqlstore.go` implements all repository methods with `database/sql` and isolates dialect differences through `sqlDialect`; `sqlite.go` and `mysql.go` provide the table-creation, UPSERT, UID-allocation, and cascading-delete statements for the two dialects respectively (`store.go:1-5`, `store.go:94-102`, `sqlstore.go:1-5`, `sqlstore.go:34-46`). The upper-layer dispatch and game packages depend only on interfaces and do not touch SQL or specific drivers (`store.go:1-5`)

### 1.1 Scope of Responsibilities

| Responsibility | Implementation location | Notes |
| --- | --- | --- |
| Unified interface and domain models | `internal/store/store.go:25-102` | `Config`, `Account`, `PlayerProfile`, `AccountStore`, `PlayerStore`, `ArchiveKVStore`, `Store` |
| Driver registration and dispatch | `internal/store/store.go:107-138` | The `Opener` type, `RegisterDriver`, `Open`; `driversMu` protects the registry |
| Generic repository implementation | `internal/store/sqlstore.go:48-412` | Read/write of accounts, player profiles, and key-value archives, plus connection-pool initialization |
| Dialect difference isolation | `internal/store/sqlstore.go:34-46` | The five methods of `sqlDialect`: `InitSchema`, `UpsertPlayerQuery`, `UpsertArchiveKVQuery`, `AllocateUIDQuery`, `DeleteAccountCascadeQueries` |
| Reserved ID check | `internal/store/sqlstore.go:75-98` | Startup returns a clear error when `accounts` already contains `ReservedVirtualFriendUID` (1000000000), so a real account never shares the ID with the built-in virtual friend |
| SQLite dialect and connection parameters | `internal/store/sqlite.go:20-197` | Registers `sqlite` / `sqlite3`; DSN pragmas, table creation, UPSERT, UID allocation, and cascading deletes |
| MySQL dialect and driver linkage | `internal/store/mysql.go:15-164` | Blank import of `github.com/go-sql-driver/mysql`, registration of `mysql`, table creation, non-empty token unique index, and UPSERT |

### 1.2 Scope of Non-Responsibilities

| Excluded item | Basis |
| --- | --- |
| Timing and condition decisions for business reads/writes | Repository methods are invoked by upper layers; for example, `internal/game/engine.go:2421` and `internal/game/engine.go:2436` call `SetArchiveKV` / `GetArchiveKV` during session handling |
| Password hash computation | The `passwordHash` passed to `CreateAccount` is supplied by the caller and written as-is (`internal/store/store.go:71`, `internal/store/sqlstore.go:141-144`) |
| Protocol frame encoding/decoding and TCP connections | The four source files of this package contain no network listener or `PacketHead` handling code |
| Static game table loading | This package does not read the external OFPD container; the table-creation statements cover only four tables—accounts, sequences, player profiles, and key-value archives (`internal/store/sqlite.go:99-147`, `internal/store/mysql.go:43-82`) |
| Player-level business state structure | `PlayerProfile.ProfileJSON` and the `v` of key-value archives are strings whose content is serialized by upper layers (`internal/store/store.go:61`, `internal/store/sqlstore.go:394`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/config` | `StorageConfig` provides the driver, DSN, and connection-pool fields; `cmd/openfield/main.go` maps them to `store.Config` | `internal/config/config.go:170-176`, `cmd/openfield/main.go:72-78` |
| `internal/game` | Reads and writes accounts and gameplay archives through the `Store` interface; this package is unaware of specific gameplay | `internal/game/engine.go:2421`, `internal/game/inventory.go:216`, `internal/game/gacha.go:114` |
| `database/sql` drivers | `sqlite` is provided by `modernc.org/sqlite` and `mysql` by `github.com/go-sql-driver/mysql`; both are registered via blank imports | `internal/store/sqlite.go:17`, `internal/store/mysql.go:15` |

## 2. Core Data Structures and Persistence

### 2.1 `Config` (`internal/store/store.go:25-31`)

| Field | Type | Line | Purpose |
| --- | --- | --- | --- |
| `Driver` | `string` | 26 | `Open` looks up the registry by the lowercased, whitespace-stripped name (`internal/store/store.go:127-137`) |
| `DSN` | `string` | 27 | Passed to `sql.Open` (`internal/store/sqlite.go:50`, `internal/store/mysql.go:29`) |
| `MaxOpenConns` | `int` | 28 | When `>0`, calls `db.SetMaxOpenConns` (`internal/store/sqlstore.go:54-56`) |
| `MaxIdleConns` | `int` | 29 | When `>0`, calls `db.SetMaxIdleConns` (`internal/store/sqlstore.go:57-59`) |
| `ConnMaxLifetime` | `time.Duration` | 30 | When `>0`, calls `db.SetConnMaxLifetime` (`internal/store/sqlstore.go:60-62`) |

`Config` is not persisted; it is constructed from runtime configuration by `cmd/openfield/main.go:72-78`

### 2.2 `Account` (`internal/store/store.go:36-42`)

| Field | Type | Line | Corresponding `accounts` column |
| --- | --- | --- | --- |
| `UID` | `uint32` | 37 | `uid` |
| `Username` | `string` | 38 | `username` |
| `PasswordHash` | `string` | 39 | `password_hash` |
| `Token` | `string` | 40 | `token` |
| `CreatedAt` | `int64` | 41 | `created_at`, taking `time.Now().Unix()` (`internal/store/sqlstore.go:140`) |

### 2.3 `PlayerProfile` (`internal/store/store.go:47-62`)

There are 14 fields, all mapped to the `players` table

| Field | Type | Line | Corresponding column | SQLite default | MySQL default |
| --- | --- | --- | --- | --- | --- |
| `PlayerID` | `uint32` | 48 | `player_id` | primary key, no default | primary key, no default |
| `PlayerName` | `string` | 49 | `player_name` | no default | no default |
| `Level` | `uint32` | 50 | `level` | `1` | `1` |
| `Exp` | `uint32` | 51 | `exp` | `0` | `0` |
| `Head` | `uint32` | 52 | `head` | `9001` | `9001` |
| `Sign` | `string` | 53 | `sign` | `''` | `''` |
| `Birthday` | `string` | 54 | `birthday` | `'2000-01-01'` | `'2000-01-01'` |
| `Sex` | `uint32` | 55 | `sex` | `0` | `0` |
| `PhoneBackground` | `uint32` | 56 | `phone_background` | `8001` | `8001` |
| `PhoneCase` | `uint32` | 57 | `phone_case` | `7000` | `7000` |
| `SceneID` | `uint32` | 58 | `scene_id` | `9999` | `9999` |
| `ChannelID` | `uint32` | 59 | `channel_id` | `1` | `1` |
| `RegisterTime` | `int64` | 60 | `register_time` | no default | no default |
| `ProfileJSON` | `string` | 61 | `profile_json` | `'{}'` | `'{}'` |

### 2.4 Table Structures and Key Naming Rules

The four tables are created in `newSQLStore` through `dialect.InitSchema(ctx, db)` in the order of the DDL list (`internal/store/sqlstore.go:67-70`); both dialects use identical table and column names, while column types and UPSERT syntax differ

#### 2.4.1 SQLite Table-Creation Statements (`internal/store/sqlite.go:99-147`)

```sql
CREATE TABLE IF NOT EXISTS accounts (
    uid INTEGER PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL DEFAULT '',
    token TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS uid_sequence (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    next_uid INTEGER NOT NULL
);
INSERT OR IGNORE INTO uid_sequence (id, next_uid) VALUES (1, 1000001);
UPDATE uid_sequence SET next_uid = MAX(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001));
CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_token_unique ON accounts(token) WHERE token <> '';
CREATE TABLE IF NOT EXISTS players (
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
);
CREATE TABLE IF NOT EXISTS player_kv (
    player_id INTEGER NOT NULL,
    namespace TEXT NOT NULL,
    k TEXT NOT NULL,
    v TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (player_id, namespace, k)
);
```

#### 2.4.2 MySQL Table-Creation Statements (`internal/store/mysql.go:43-89`)

```sql
CREATE TABLE IF NOT EXISTS accounts (
    uid INT UNSIGNED NOT NULL PRIMARY KEY,
    username VARCHAR(128) NOT NULL UNIQUE,
    password_hash VARCHAR(128) NOT NULL DEFAULT '',
    token VARCHAR(128) NOT NULL DEFAULT '',
    created_at BIGINT NOT NULL,
    INDEX idx_accounts_token (token)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE IF NOT EXISTS uid_sequence (
    id TINYINT UNSIGNED NOT NULL PRIMARY KEY,
    next_uid INT UNSIGNED NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
INSERT IGNORE INTO uid_sequence (id, next_uid) VALUES (1, 1000001);
UPDATE uid_sequence SET next_uid = GREATEST(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001));
CREATE TABLE IF NOT EXISTS players (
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE TABLE IF NOT EXISTS player_kv (
    player_id INT UNSIGNED NOT NULL,
    namespace VARCHAR(128) NOT NULL,
    k VARCHAR(256) NOT NULL,
    v TEXT NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (player_id, namespace, k)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
```

Non-empty token uniqueness on MySQL is completed by `ensureMySQLTokenUniqueIndex` after the DDL: the generated column `token_unique` is `NULLIF(token, '')`, and a unique index is built on `idx_accounts_token_unique` (`internal/store/mysql.go:88`, `internal/store/mysql.go:96-121`)

#### 2.4.3 namespace / key Conventions for `player_kv`

The primary key of `player_kv` is `(player_id, namespace, k)`, and records are located by these three columns on reads and writes; `v` stores a string, and `updated_at` takes `time.Now().Unix()` (`internal/store/sqlite.go:139-146`, `internal/store/mysql.go:74-81`, `internal/store/sqlstore.go:377-400`)

`ArchiveKVStore` serves client key-value archives (1211/1213); the corresponding requests are dispatched by `internal/game/engine.go:470-473` to `handleSetArchiveInfo` and `handleGetArchiveInfo` (`internal/game/engine.go:2415`, `internal/game/engine.go:2430`)

Both namespace and key are supplied by the caller, and this package does not validate their values; the actual values come from constants and dynamic keys in `internal/game`

| namespace | key | Definition location |
| --- | --- | --- |
| `inventory` | `items_json` | `internal/game/inventory.go:24-25` |
| `characters` | `roster_json`, `team_json` | `internal/game/characters.go:23-25` |
| `equipment` | `instances_json` | `internal/game/equipment.go:21-22` |
| `gacha` | `state_v2_json`, `history_json` | `internal/game/gacha.go:21-23` |
| `shop` | `buy_counts_json` | `internal/game/shop.go:21-22` |
| `garden` | `state_json` | `internal/game/garden.go:20-21` |
| `progression` | `state_json` | `internal/game/progression.go:25-26` |
| `life` | `state_json` | `internal/game/life_skill.go:25-26` |
| `life_social` | `state_json` | `internal/game/life_pet_social.go:24-25` |
| `abyss_bossrush` | `state_json` | `internal/game/abyss_bossrush.go:22-23` |
| `world` | `state_json` | `internal/game/world_dungeon.go:26-27` |
| `world_ext` | `state_json` | `internal/game/combat_world_ext.go:24-25` |
| `area` | `areas_json` | `internal/game/area.go:17-18` |
| `mail` | `mails_v2_json` | `internal/game/mail_energy.go:22-23` |
| `energy_vitality` | `buy_state_json` | `internal/game/mail_energy.go:27-28` |
| `outfit_dye` | `state_json` | `internal/game/outfit_dye.go:20-21` |
| `profile_ext` | `state_json` | `internal/game/profile_ability.go:19-20` |
| `social_ext` | `state_json` | `internal/game/social_music_ext.go:19-20` |
| `photo_share` | `all`, with `playerID` passed as `0` | `internal/game/photo_share.go:45-46`, `internal/game/photo_share.go:167`, `internal/game/photo_share.go:235` |
| `player_login` | `last_login_date`, whose value is a `2006-01-02` date string | `internal/game/engine.go:1517-1518`, `internal/game/engine.go:1519-1529` |
| `archive` | the client-requested `key`, written only when non-empty | `internal/game/engine.go:2418-2421`, `internal/game/engine.go:2433-2436` |
| `ext_route` | the `key` supplied by the caller | `internal/game/ext_routes.go:33`, `internal/game/ext_routes.go:701`, `internal/game/ext_routes.go:722` |
| `tutorial` | dynamic key based on the tutorial ID | `internal/game/engine.go:2544` |
| `prefer_channel`, `dye_scheme`, `month_card`, `battle_pass`, `redemption`, `inherit_code`, `recall_code` | supplied by `commerce_generic.go` | `internal/game/commerce_generic.go:97-103`, `internal/game/commerce_generic.go:124`, `internal/game/commerce_generic.go:141` |

## 3. Protocol and Entry-Point Inventory

### 3.1 Complete Method Table of the `Store` Interface

`Store` aggregates `AccountStore`, `PlayerStore`, and `ArchiveKVStore` and adds `Close` (`internal/store/store.go:97-102`), for 13 methods in total

| Method | Signature | Purpose | Transactional |
| --- | --- | --- | --- |
| `GetAccountByUsername` | `(ctx context.Context, username string) (*Account, error)` | Looks up an account by username; interface at `store.go:68`, implementation at `sqlstore.go:81-87` | No; a single `SELECT ... WHERE username = ?` |
| `GetAccountByToken` | `(ctx context.Context, token string) (*Account, error)` | Looks up an account by token; interface at `store.go:69`, implementation at `sqlstore.go:89-95` | No; a single `SELECT ... WHERE token = ?` |
| `GetAccountByUID` | `(ctx context.Context, uid uint32) (*Account, error)` | Looks up an account by UID; interface at `store.go:70`, implementation at `sqlstore.go:97-103` | No; a single `SELECT ... WHERE uid = ?` |
| `CreateAccount` | `(ctx context.Context, username, passwordHash, token string) (*Account, error)` | Allocates a UID and inserts an account; interface at `store.go:71`, implementation at `sqlstore.go:105-121` | Yes; `createAccountOnce` allocates and inserts within a single transaction (`sqlstore.go:128-158`), rolling back and retrying on conflict |
| `UpdateAccountToken` | `(ctx context.Context, uid uint32, token string) error` | Updates an account token; interface at `store.go:72`, implementation at `sqlstore.go:206-230` | No; first looks up by `GetAccountByToken`, then a single `UPDATE`; the two statements have no explicit transaction |
| `UpdateAccountPasswordByUID` | `(ctx context.Context, uid uint32, passwordHash, newToken string) (*Account, error)` | Updates the password hash and the new token; interface at `store.go:73`, implementation at `sqlstore.go:232-244` | No; first `GetAccountByUID`, then a single `UPDATE`; the two statements have no explicit transaction |
| `DeleteAccountByUID` | `(ctx context.Context, uid uint32) (*Account, error)` | Deletes an account by UID with cascading cleanup; interface at `store.go:74`, implementation at `sqlstore.go:246-262` | Yes; `deleteAccountOnce` reads the account, runs the cascade statements, and deletes the account within the same transaction (`sqlstore.go:269-295`) |
| `ListAccounts` | `(ctx context.Context) ([]*Account, error)` | Lists accounts by `uid ASC`; interface at `store.go:75`, implementation at `sqlstore.go:330-345` | No; a single `SELECT ... ORDER BY uid ASC` |
| `GetPlayer` | `(ctx context.Context, playerID uint32) (*PlayerProfile, error)` | Reads a player profile; interface at `store.go:82`, implementation at `sqlstore.go:347-364` | No; a single `SELECT`, with `sql.ErrNoRows` mapped to `ErrNotFound` |
| `SavePlayer` | `(ctx context.Context, profile *PlayerProfile) error` | Writes or updates a player profile; interface at `store.go:83`, implementation at `sqlstore.go:366-375` | No; a single dialect UPSERT via `ExecContext` |
| `GetArchiveKV` | `(ctx context.Context, playerID uint32, namespace, key string) (string, error)` | Reads a key-value archive; interface at `store.go:90`, implementation at `sqlstore.go:377-390` | No; a single `SELECT v FROM player_kv WHERE player_id = ? AND namespace = ? AND k = ?` |
| `SetArchiveKV` | `(ctx context.Context, playerID uint32, namespace, key, value string) error` | Writes a key-value archive; interface at `store.go:91`, implementation at `sqlstore.go:392-400` | No; a single dialect UPSERT via `ExecContext` |
| `Close` | `() error` | Closes `sql.DB`; interface at `store.go:101`, implementation at `sqlstore.go:77-79` | No; calls `db.Close()` |

### 3.2 Package-Level Entry Points

| Entry point | Signature / type | Purpose |
| --- | --- | --- |
| `ErrNotFound` | `var ErrNotFound = errors.New("store: record not found")` | The unified record-not-found error for the repository layer (`internal/store/store.go:17-20`) |
| `Opener` | `func(ctx context.Context, cfg Config) (Store, error)` | Constructor type for concrete backends (`internal/store/store.go:104-107`) |
| `RegisterDriver` | `(name string, opener Opener)` | Registers a driver by its lowercased, whitespace-stripped name, protected by the `driversMu` write lock (`internal/store/store.go:114-121`) |
| `Open` | `(ctx context.Context, cfg Config) (Store, error)` | Looks up `cfg.Driver` and calls `Opener`; an empty name uses `sqlite`, and an unregistered name returns `store: unknown driver %q` (`internal/store/store.go:123-138`) |
| `sqlite` initialization | `init()` | Registers both `sqlite` and `sqlite3` (`internal/store/sqlite.go:20-23`) |
| `mysql` initialization | `init()` | Registers `mysql` (`internal/store/mysql.go:18-20`) |

### 3.3 Protocol Entry Points

This module has no MsgID handling entry point and is called by upper layers: `ArchiveKVStore` corresponds to client key-value archives (1211/1213) (`internal/store/store.go:86-88`), with requests dispatched by `internal/game/engine.go:470-473` to `handleSetArchiveInfo` and `handleGetArchiveInfo` (`internal/game/engine.go:2415-2428`, `internal/game/engine.go:2430-2439`)

## 4. Configuration Table Dependencies

**No static game table dependencies**

| Fact | Basis |
| --- | --- |
| This package does not read configuration tables or `protocoldata` data | The four source files of `internal/store` contain no table-loading code, and `InitSchema` handles only four SQL tables (`internal/store/sqlite.go:99-147`, `internal/store/mysql.go:43-82`) |
| All runtime parameters come from `StorageConfig` and `store.Config` | `internal/config/config.go:170-176`, `cmd/openfield/main.go:72-78` |

Runtime parameters and behavior when values are missing

| Parameter | Source | Use in the storage layer | Behavior when missing |
| --- | --- | --- | --- |
| `Driver` | `StorageConfig.Driver` (`internal/config/config.go:171`), default `sqlite` (`internal/config/config.go:215`), example `sqlite` (`configs/config.example.yaml:56`) | `Open` looks up the registry (`internal/store/store.go:127-137`) | An empty string is treated as `sqlite` (`internal/store/store.go:128-130`); an unregistered name returns `store: unknown driver %q` (`internal/store/store.go:134-136`) |
| `DSN` | `StorageConfig.DSN` (`internal/config/config.go:172`), default `./data/openfield.db` (`internal/config/config.go:216`), example uses the same value (`configs/config.example.yaml:57`) | The connection string for `sql.Open` (`internal/store/sqlite.go:50`, `internal/store/mysql.go:29`) | For SQLite, an empty string uses `./data/openfield.db` (`internal/store/sqlite.go:28-31`); for MySQL, an empty string returns `store: mysql dsn is required` (`internal/store/mysql.go:25-28`) |
| `MaxOpenConns` | `StorageConfig.MaxOpenConns` (`internal/config/config.go:173`), default `0` (`internal/config/config.go:217`) | When `>0`, sets the pool limit (`internal/store/sqlstore.go:54-56`) | SQLite sets `1` when the value is `0` (`internal/store/sqlite.go:57-59`); MySQL sets `32` when the value is `0` (`internal/store/mysql.go:33-35`) |
| `MaxIdleConns` | `StorageConfig.MaxIdleConns` (`internal/config/config.go:174`), default `0` (`internal/config/config.go:218`) | When `>0`, sets the idle connection count (`internal/store/sqlstore.go:57-59`) | SQLite sets `1` when the value is `0` (`internal/store/sqlite.go:60-62`); MySQL sets `16` when the value is `0` (`internal/store/mysql.go:36-38`) |
| `ConnMaxLifetimeSeconds` | `StorageConfig.ConnMaxLifetimeSeconds` (`internal/config/config.go:175`), default `3600` (`internal/config/config.go:219`) | Converted to `time.Duration` by `cmd/openfield/main.go:77` and passed to `Config.ConnMaxLifetime` (`internal/store/store.go:30`) | When `<=0`, `newSQLStore` does not call `SetConnMaxLifetime` (`internal/store/sqlstore.go:60-62`) |

## 5. Key Call Chains and State Machines

### 5.1 Read Path

`Open` first selects an `Opener` by `cfg.Driver`; `newSQLStore` configures the connection pool, calls `PingContext`, and runs `InitSchema`; repository methods then fetch data with `QueryRowContext` / `QueryContext`, and `sql.ErrNoRows` is consistently mapped to `ErrNotFound`

```mermaid
graph TD
    store_open[store.Open selects Opener] --> store_new[newSQLStore configures pool and Pings]
    store_new --> store_schema[dialect.InitSchema creates tables]
    store_schema --> sql_query[sqlstore QueryRowContext or QueryContext]
    sql_query --> store_scan[scanAccount or Scan parses columns]
    store_scan --> store_notfound[sql.ErrNoRows maps to ErrNotFound]
```

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `Open` normalizes the driver name, looks up `drivers`, and calls `opener(ctx, cfg)` | `internal/store/store.go:126-138` |
| 2 | `openSQLite` / `openMySQL` handle DSN and connection-pool defaults, then call `newSQLStore` | `internal/store/sqlite.go:27-64`, `internal/store/mysql.go:24-40` |
| 3 | `newSQLStore` sets pool parameters; a failed `PingContext` closes and returns an error, and a failed `InitSchema` likewise closes | `internal/store/sqlstore.go:53-75` |
| 4 | Executes `SELECT` separately for accounts, players, and key-values; `scanAccount` parses five columns | `internal/store/sqlstore.go:81-103`, `internal/store/sqlstore.go:347-364`, `internal/store/sqlstore.go:377-390`, `internal/store/sqlstore.go:402-411` |
| 5 | `ListAccounts` scans row by row with `QueryContext` and returns based on `rows.Err()` | `internal/store/sqlstore.go:330-345` |

### 5.2 Write Path

`SavePlayer` and `SetArchiveKV` each execute one dialect UPSERT; `UpdateAccountToken` and `UpdateAccountPasswordByUID` read before writing and are not in the same transaction

| Method | Write statement | Dialect branch |
| --- | --- | --- |
| `SavePlayer` | `ExecContext(s.dialect.UpsertPlayerQuery(), ...14 arguments)` (`internal/store/sqlstore.go:366-375`) | SQLite `ON CONFLICT(player_id) DO UPDATE SET excluded.*` (`internal/store/sqlite.go:156-176`); MySQL `ON DUPLICATE KEY UPDATE ... VALUES(*)` (`internal/store/mysql.go:123-143`) |
| `SetArchiveKV` | `ExecContext(s.dialect.UpsertArchiveKVQuery(), playerID, namespace, key, value, time.Now().Unix())` (`internal/store/sqlstore.go:392-400`) | SQLite `ON CONFLICT(player_id, namespace, k) DO UPDATE SET v, updated_at` (`internal/store/sqlite.go:178-185`); MySQL `ON DUPLICATE KEY UPDATE v, updated_at` (`internal/store/mysql.go:145-152`) |
| `UpdateAccountToken` | An empty token returns an error directly; a token already used by another UID returns an error; otherwise `UPDATE accounts SET token = ? WHERE uid = ?`, with `RowsAffected()==0` returning `ErrNotFound` (`internal/store/sqlstore.go:206-230`) | No dialect branch |
| `UpdateAccountPasswordByUID` | After `GetAccountByUID`, `UPDATE accounts SET password_hash = ?, token = ? WHERE uid = ?`, and updates the two fields of the returned object (`internal/store/sqlstore.go:232-244`) | No dialect branch |

### 5.3 Transaction Commit and Rollback

`CreateAccount` and `DeleteAccountByUID` are the only two explicit transaction paths; both use `defer tx.Rollback()` to cover all error branches before commit

```mermaid
sequenceDiagram
    participant C as Caller
    participant S as sqlStore
    participant D as sqlDialect
    participant DB as database/sql

    C->>S: CreateAccount / DeleteAccountByUID
    S->>DB: BeginTx(ctx, nil)
    S->>DB: allocateUID or read account to delete
    S->>D: AllocateUIDQuery / DeleteAccountCascadeQueries
    S->>DB: INSERT accounts or cascading DELETE
    DB-->>S: Commit or error triggers Rollback
    S-->>C: return Account or error
    S->>S: back off and retry when isUIDConflict / isBusyError matches
```

| Path | Starting point | In-transaction actions | Commit / rollback | Retry condition |
| --- | --- | --- | --- | --- |
| Account creation | The loop in `CreateAccount` runs at most `uidAllocateAttempts + busyRetryAttempts = 20` times (`internal/store/sqlstore.go:105-121`) | `createAccountOnce`: `BeginTx` → `allocateUID` → `INSERT INTO accounts` (`internal/store/sqlstore.go:128-147`) | `defer tx.Rollback()` at `:133`, `tx.Commit()` at `:148` | `busyBackoff` when `isUIDConflict` or `isBusyError` is true (`internal/store/sqlstore.go:112-118`) |
| Account deletion | The loop in `DeleteAccountByUID` runs at most `busyRetryAttempts = 12` times (`internal/store/sqlstore.go:246-262`) | `deleteAccountOnce`: `BeginTx` → read the account by UID → run the cascade statements one by one (`internal/store/sqlstore.go:269-290`) | `defer tx.Rollback()` at `:274`, `tx.Commit()` at `:291` | Back off only when `isBusyError` is true (`internal/store/sqlstore.go:253-259`) |
| UID allocation | `allocateUID` is called by `createAccountOnce` (`internal/store/sqlstore.go:135`) | SQLite takes the `RETURNING` branch (`internal/store/sqlstore.go:167-176`, `internal/store/sqlite.go:187-189`); MySQL takes the `Exec` + `SELECT next_uid - 1 FROM uid_sequence WHERE id = 1` branch (`internal/store/sqlstore.go:177-187`, `internal/store/mysql.go:154-156`) | Both branches complete within the same transaction | The allocated value must satisfy `0 < uid <= ^uint32(0)` (`internal/store/sqlstore.go:172-174`, `internal/store/sqlstore.go:184-186`) |
| Cascading delete | `DeleteAccountCascadeQueries()` returns three statements | SQLite and MySQL return the same values: `DELETE FROM player_kv` → `DELETE FROM players` → `DELETE FROM accounts` (`internal/store/sqlite.go:191-197`, `internal/store/mysql.go:158-164`) | The three statements share one transaction with the account deletion (`internal/store/sqlstore.go:286-293`) | Controlled by the busy branch of the outer `DeleteAccountByUID` |

`busyBackoff` waits linearly by `(attempt+1) * 25ms` and returns the context error when `ctx.Done()` fires (`internal/store/sqlstore.go:29-32`, `internal/store/sqlstore.go:318-328`)

### 5.4 SQLite vs. MySQL Branch Comparison

| Branch point | SQLite | MySQL |
| --- | --- | --- |
| Registered names | `sqlite`, `sqlite3` (`internal/store/sqlite.go:20-23`) | `mysql` (`internal/store/mysql.go:18-20`) |
| Default DSN | `./data/openfield.db` (`internal/store/sqlite.go:28-31`) | No default; an empty string returns an error (`internal/store/mysql.go:25-28`) |
| Default connection pool | `MaxOpenConns=1`, `MaxIdleConns=1` (`internal/store/sqlite.go:57-62`) | `MaxOpenConns=32`, `MaxIdleConns=16` (`internal/store/mysql.go:33-38`) |
| Connection parameters | The DSN appends `_journal_mode=WAL`, `_busy_timeout=5000`, `_foreign_keys=1`, `_txlock=immediate` (`internal/store/sqlite.go:71-95`) | Determined by the DSN and server configuration; this package appends no parameters |
| Table column types | `INTEGER` / `TEXT` / `INTEGER` timestamps (`internal/store/sqlite.go:100-146`) | `INT UNSIGNED` / `VARCHAR` / `BIGINT` / `MEDIUMTEXT`, `InnoDB`, `utf8mb4` (`internal/store/mysql.go:44-81`) |
| Non-empty token uniqueness | Partial unique index `idx_accounts_token_unique ... WHERE token <> ''` (`internal/store/sqlite.go:122`) | Generated column `token_unique = NULLIF(token, '')` plus a unique index (`internal/store/mysql.go:96-121`) |
| UID allocation | `UPDATE ... RETURNING next_uid - 1` (`internal/store/sqlite.go:187-189`) | `UPDATE ...` followed by a separate query on `uid_sequence` (`internal/store/mysql.go:154-156`, `internal/store/sqlstore.go:177-187`) |
| Player UPSERT | `ON CONFLICT(player_id) DO UPDATE SET excluded.*` (`internal/store/sqlite.go:156-176`) | `ON DUPLICATE KEY UPDATE ... VALUES(*)` (`internal/store/mysql.go:123-143`) |
| Key-value UPSERT | `ON CONFLICT(player_id, namespace, k) DO UPDATE SET excluded.*` (`internal/store/sqlite.go:178-185`) | `ON DUPLICATE KEY UPDATE ... VALUES(*)` (`internal/store/mysql.go:145-152`) |
| Sequence initialization advance | `MAX(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001))` (`internal/store/sqlite.go:118`) | `GREATEST(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001))` (`internal/store/mysql.go:57`) |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Connection Pool

| Fact | Basis |
| --- | --- |
| `database/sql` manages the connection pool, and `newSQLStore` calls the three setters only when the configured value is `>0` | `internal/store/sqlstore.go:53-62` |
| SQLite defaults to a single connection, and writes are serialized by that connection; WAL provides parallelism on the read side | `internal/store/sqlite.go:54-62`, `internal/store/sqlite.go:82-84` |
| Pragmas are written into the DSN and take effect repeatedly as each new connection is established; the semantics stay the same when the pool grows | `internal/store/sqlite.go:32-37`, `internal/store/sqlite.go:71-95` |
| MySQL defaults to 32 open connections and 16 idle connections, with no connection-level parameters set | `internal/store/mysql.go:33-38` |
| SQLite pragmas and concurrent reads/writes with multiple connections are verified by tests, and a `-wal` sidecar file exists after the first write | `internal/store/store_test.go:190-232` |

### 6.2 Transaction Isolation and Lock Ordering

| Order | Operation | Location |
| --- | --- | --- |
| 1 | `driversMu.Lock()` → write `drivers[name]` → `Unlock()` | `internal/store/store.go:117-121` |
| 2 | `driversMu.RLock()` → read `drivers[name]` → `RUnlock()` → call `opener` | `internal/store/store.go:131-137` |
| 3 | `BeginTx(ctx, nil)` → read / write inside the transaction → `Commit()`; error paths are covered by `defer tx.Rollback()` | `internal/store/sqlstore.go:128-158`, `internal/store/sqlstore.go:269-295` |

The second argument of `BeginTx` is `nil`; the source does not explicitly set an isolation level, so the driver default applies (`internal/store/sqlstore.go:129`, `internal/store/sqlstore.go:270`). SQLite takes a write lock at transaction start through the DSN's `_txlock=immediate`, avoiding `SQLITE_BUSY` when a deferred transaction upgrades a read lock to a write lock (`internal/store/sqlite.go:91-94`, `internal/store/sqlstore.go:123-127`)

To be confirmed: the actual isolation level on the MySQL side is determined by the DSN and server configuration; no explicit setting appears in this package's source

### 6.3 Concurrent Writes to the Same Player

| Fact | Basis |
| --- | --- |
| The only mutex in this package is `driversMu`, which protects the driver registry; no player-level or table-level application lock appears | `internal/store/store.go:109-112`, the four source files in full |
| `SavePlayer` and `SetArchiveKV` are each a single UPSERT located by primary key `(player_id)` or `(player_id, namespace, k)`, with no read-then-write window | `internal/store/sqlstore.go:366-375`, `internal/store/sqlstore.go:392-400` |
| `SetArchiveKV` takes the current Unix second for `updated_at` on each write; when the same key is written repeatedly, the last executed statement prevails | `internal/store/sqlstore.go:394` |
| `UpdateAccountToken` and `UpdateAccountPasswordByUID` are read-then-write and not wrapped in a transaction, with no package-level serialization between the two statements | `internal/store/sqlstore.go:206-244` |
| Reads and writes of a player's login date are serialized by the caller with `lockPlayer(pid)` / `unlockPlayer(pid)`; the lock is not in the storage package | `internal/game/engine.go:1520-1521` |
| Concurrent account creation is covered by a separate sequence and conflict / busy backoff retries; UID uniqueness was verified with 32 goroutines under both single-connection and 4-connection configurations | `internal/store/store_test.go:101-148`, `internal/store/store_test.go:299-351` |

### 6.4 Invariants

| Invariant | Implementation |
| --- | --- |
| UIDs are allocated starting from `1000001` | `INSERT ... uid_sequence (1, 1000001)` in both dialects (`internal/store/sqlite.go:114`, `internal/store/mysql.go:56`) |
| The UID sequence only increases and does not roll back on account deletion | `AllocateUIDQuery` only performs `next_uid + 1`, and cascading deletes do not include `uid_sequence` (`internal/store/sqlite.go:187-189`, `internal/store/mysql.go:154-156`, `internal/store/sqlite.go:191-197`, `internal/store/mysql.go:158-164`) |
| After upgrading an existing database, new UIDs do not collide with historical accounts | Table creation folds the existing `MAX(uid) + 1` into the sequence (`internal/store/sqlite.go:118`, `internal/store/mysql.go:57`) |
| Allocated UIDs fall within the `uint32` range | Out-of-range values return `store: allocate uid: uid out of range` (`internal/store/sqlstore.go:172-174`, `internal/store/sqlstore.go:184-186`) |
| When an account is deleted, profiles and key-value archives are cleaned up together | The three cascade statements share a transaction with the account deletion (`internal/store/sqlstore.go:286-293`) |
| Non-empty tokens are unique, and empty tokens do not participate in conflict checks | SQLite partial unique index (`internal/store/sqlite.go:122`); MySQL generated column maps the empty string to `NULL` before building a unique index (`internal/store/mysql.go:96-121`) |
| Missing records consistently return `ErrNotFound` | `sql.ErrNoRows` is converted in `scanAccount`, `GetPlayer`, `GetArchiveKV`, and `deleteAccountOnce` (`internal/store/sqlstore.go:280-282`, `internal/store/sqlstore.go:357-359`, `internal/store/sqlstore.go:383-385`, `internal/store/sqlstore.go:405-407`) |
| Retries have an upper bound and can be cancelled | Up to 20 attempts for account creation and 12 for deletion, with `busyBackoff` bounded by `ctx.Done()` (`internal/store/sqlstore.go:22`, `internal/store/sqlstore.go:30-32`, `internal/store/sqlstore.go:318-328`) |

To be confirmed: the handling once the UID sequence reaches the `uint32` limit; the source returns an out-of-range error, and no path for resetting the sequence appears

## 7. Related Tests and Acceptance Commands

Test file: `internal/store/store_test.go`, with package name `store_test`; all tests use `example` placeholder values under `t.TempDir()` (`internal/store/store_test.go:1-6`, `internal/store/store_test.go:23`)

### 7.1 Test Functions

| Test function | Lines | Verified content |
| --- | --- | --- |
| `TestSQLiteStorePersistence` | 21-94 | The starting UID for account creation is `1000001`, token updates take effect, accounts, player profiles, and key-value archives persist after close and reopen, and a missing key returns `ErrNotFound` |
| `TestSQLiteConcurrentCreateAccountUIDUnique` | 101-148 | 32 goroutines creating accounts concurrently yield consecutive, unique UIDs |
| `TestSQLiteCreateAccountRejectsDuplicateToken` | 153-167 | A second account creation with a duplicate non-empty token returns an error |
| `TestSQLiteUpdateAccountTokenMissingUID` | 172-183 | Updating the token of a non-existent UID returns `ErrNotFound` |
| `TestSQLitePragmasWithMultipleConnections` | 190-232 | With `MaxOpenConns=4`, 16 goroutines concurrently read and write key-value archives successfully, and a `-wal` sidecar file appears after writes |
| `TestSQLiteDeleteAccountDoesNotRecycleUID` | 239-292 | After account deletion, the old profile and key-values are unreadable, and the new account has a larger UID and does not inherit old data |
| `TestSQLiteConcurrentCreateAccountMultipleConnections` | 299-351 | With `MaxOpenConns=4`, 32 goroutines create accounts with no duplicates and no lost IDs |
| `TestMySQLDriverLinked` | 358-369 | `sql.Drivers()` includes `mysql` |

There are 8 top-level test functions in total

### 7.2 Acceptance Commands

| Test function | Verified content | Command |
| --- | --- | --- |
| `TestSQLiteStorePersistence` | Data persistence across close and reopen | `go test ./internal/store/ -run TestSQLiteStorePersistence -count=1` |
| `TestSQLiteConcurrentCreateAccountUIDUnique` | UID uniqueness for concurrent account creation on a single connection | `go test ./internal/store/ -run TestSQLiteConcurrentCreateAccountUIDUnique -count=1` |
| `TestSQLiteCreateAccountRejectsDuplicateToken` | Non-empty token uniqueness constraint | `go test ./internal/store/ -run TestSQLiteCreateAccountRejectsDuplicateToken -count=1` |
| `TestSQLiteUpdateAccountTokenMissingUID` | A missing account returns `ErrNotFound` | `go test ./internal/store/ -run TestSQLiteUpdateAccountTokenMissingUID -count=1` |
| `TestSQLitePragmasWithMultipleConnections` | WAL and concurrent reads/writes with multiple connections | `go test ./internal/store/ -run TestSQLitePragmasWithMultipleConnections -count=1` |
| `TestSQLiteDeleteAccountDoesNotRecycleUID` | Cascading deletion and no UID reuse | `go test ./internal/store/ -run TestSQLiteDeleteAccountDoesNotRecycleUID -count=1` |
| `TestSQLiteConcurrentCreateAccountMultipleConnections` | No lost IDs in concurrent account creation with multiple connections | `go test ./internal/store/ -run TestSQLiteConcurrentCreateAccountMultipleConnections -count=1` |
| `TestMySQLDriverLinked` | The MySQL driver is linked into the binary | `go test ./internal/store/ -run TestMySQLDriverLinked -count=1` |

Whole-package acceptance: `go test ./internal/store/ -v`, `go test ./internal/store/ -race -v`

The tests do not depend on an external database service; SQLite cases use temporary directories, and the MySQL case only checks driver registration (`internal/store/store_test.go:23`, `internal/store/store_test.go:358-369`)
