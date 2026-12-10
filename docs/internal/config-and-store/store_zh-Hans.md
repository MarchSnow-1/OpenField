# 持久化存储

> 覆盖源码：`internal/store/store.go`、`internal/store/sqlstore.go`、`internal/store/sqlite.go`、`internal/store/mysql.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03

## 1. 模块定位与职责边界

本模块提供 OpenField 服务端统一的持久化抽象与关系型实现：`store.go` 定义 `Store` 聚合接口、`Account` / `PlayerProfile` 领域模型与驱动注册工厂，`sqlstore.go` 用 `database/sql` 实现全部仓储方法并通过 `sqlDialect` 隔离方言差异，`sqlite.go` 与 `mysql.go` 分别提供两种方言的建表、UPSERT、UID 分配与级联删除语句（`store.go:1-5`、`store.go:94-102`、`sqlstore.go:1-5`、`sqlstore.go:34-46`）。上层 dispatch 与 game 只依赖接口，不接触 SQL 与具体驱动（`store.go:1-5`）

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 统一接口与领域模型 | `internal/store/store.go:25-102` | `Config`、`Account`、`PlayerProfile`、`AccountStore`、`PlayerStore`、`ArchiveKVStore`、`Store` |
| 驱动注册与分派 | `internal/store/store.go:107-138` | `Opener` 类型、`RegisterDriver`、`Open`；`driversMu` 保护注册表 |
| 通用仓储实现 | `internal/store/sqlstore.go:48-412` | 账号、玩家档案、键值存档的读写与连接池初始化 |
| 方言差异隔离 | `internal/store/sqlstore.go:34-46` | `sqlDialect` 的 5 个方法：`InitSchema`、`UpsertPlayerQuery`、`UpsertArchiveKVQuery`、`AllocateUIDQuery`、`DeleteAccountCascadeQueries` |
| 保留编号检查 | `internal/store/sqlstore.go:75-98` | 启动时若 `accounts` 已存在 `ReservedVirtualFriendUID`（1000000000）则返回明确错误，避免真实账号与内置虚拟好友共用编号 |
| SQLite 方言与连接参数 | `internal/store/sqlite.go:20-197` | 注册 `sqlite` / `sqlite3`，DSN pragma、建表、UPSERT、UID 分配与级联删除 |
| MySQL 方言与驱动链接 | `internal/store/mysql.go:15-164` | 空白导入 `github.com/go-sql-driver/mysql`，注册 `mysql`，建表、非空令牌唯一索引与 UPSERT |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责业务读写的时机与条件判断 | 仓储方法由上层调用，例如 `internal/game/engine.go:2421`、`internal/game/engine.go:2436` 在会话处理中调用 `SetArchiveKV` / `GetArchiveKV` |
| 不负责密码哈希计算 | `CreateAccount` 的 `passwordHash` 由调用方传入并原样写入（`internal/store/store.go:71`、`internal/store/sqlstore.go:141-144`） |
| 不负责协议帧编解码与 TCP 连接 | 本包四个源文件无网络监听与 `PacketHead` 处理代码 |
| 不负责静态游戏表加载 | 本包不读取 外部 OFPD 容器，建表语句只涉及账号、序列、玩家档案与键值存档四张表（`internal/store/sqlite.go:99-147`、`internal/store/mysql.go:43-82`） |
| 不负责玩家级业务状态结构 | `PlayerProfile.ProfileJSON` 与键值存档的 `v` 为字符串，内容由上层序列化（`internal/store/store.go:61`、`internal/store/sqlstore.go:394`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/config` | `StorageConfig` 提供驱动、DSN 与连接池字段，`cmd/openfield/main.go` 映射为 `store.Config` | `internal/config/config.go:170-176`、`cmd/openfield/main.go:72-78` |
| `internal/game` | 通过 `Store` 接口读写账号与玩法存档，本包不感知具体玩法 | `internal/game/engine.go:2421`、`internal/game/inventory.go:216`、`internal/game/gacha.go:114` |
| `database/sql` 驱动 | `sqlite` 由 `modernc.org/sqlite` 提供，`mysql` 由 `github.com/go-sql-driver/mysql` 提供，均以空白导入注册 | `internal/store/sqlite.go:17`、`internal/store/mysql.go:15` |

## 2. 核心数据结构与持久化

### 2.1 `Config`（`internal/store/store.go:25-31`）

| 字段 | 类型 | 行号 | 用途 |
| --- | --- | --- | --- |
| `Driver` | `string` | 26 | `Open` 按小写去空格后的名字查注册表（`internal/store/store.go:127-137`） |
| `DSN` | `string` | 27 | 传给 `sql.Open`（`internal/store/sqlite.go:50`、`internal/store/mysql.go:29`） |
| `MaxOpenConns` | `int` | 28 | `>0` 时调用 `db.SetMaxOpenConns`（`internal/store/sqlstore.go:54-56`） |
| `MaxIdleConns` | `int` | 29 | `>0` 时调用 `db.SetMaxIdleConns`（`internal/store/sqlstore.go:57-59`） |
| `ConnMaxLifetime` | `time.Duration` | 30 | `>0` 时调用 `db.SetConnMaxLifetime`（`internal/store/sqlstore.go:60-62`） |

`Config` 不持久化，由 `cmd/openfield/main.go:72-78` 从运行时配置构造

### 2.2 `Account`（`internal/store/store.go:36-42`）

| 字段 | 类型 | 行号 | 对应 `accounts` 列 |
| --- | --- | --- | --- |
| `UID` | `uint32` | 37 | `uid` |
| `Username` | `string` | 38 | `username` |
| `PasswordHash` | `string` | 39 | `password_hash` |
| `Token` | `string` | 40 | `token` |
| `CreatedAt` | `int64` | 41 | `created_at`，取 `time.Now().Unix()`（`internal/store/sqlstore.go:140`） |

### 2.3 `PlayerProfile`（`internal/store/store.go:47-62`）

共 14 个字段，全部映射到 `players` 表

| 字段 | 类型 | 行号 | 对应列 | SQLite 默认 | MySQL 默认 |
| --- | --- | --- | --- | --- | --- |
| `PlayerID` | `uint32` | 48 | `player_id` | 主键，无默认 | 主键，无默认 |
| `PlayerName` | `string` | 49 | `player_name` | 无默认 | 无默认 |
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
| `RegisterTime` | `int64` | 60 | `register_time` | 无默认 | 无默认 |
| `ProfileJSON` | `string` | 61 | `profile_json` | `'{}'` | `'{}'` |

### 2.4 表结构与 Key 命名规则

四张表在 `newSQLStore` 的 `dialect.InitSchema(ctx, db)` 中按 DDL 列表顺序创建（`internal/store/sqlstore.go:67-70`），两种方言的表名与列名一致，列类型与 UPSERT 语法不同

#### 2.4.1 SQLite 建表语句（`internal/store/sqlite.go:99-147`）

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

#### 2.4.2 MySQL 建表语句（`internal/store/mysql.go:43-89`）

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

MySQL 的非空令牌唯一性由 `ensureMySQLTokenUniqueIndex` 在 DDL 之后补齐：生成列 `token_unique` 为 `NULLIF(token, '')`，在 `idx_accounts_token_unique` 上建唯一索引（`internal/store/mysql.go:88`、`internal/store/mysql.go:96-121`）

#### 2.4.3 `player_kv` 的 namespace / key 约定

`player_kv` 主键为 `(player_id, namespace, k)`，读写时以这三列定位记录；`v` 存字符串，`updated_at` 取 `time.Now().Unix()`（`internal/store/sqlite.go:139-146`、`internal/store/mysql.go:74-81`、`internal/store/sqlstore.go:377-400`）

`ArchiveKVStore` 面向客户端键值存档（1211/1213），对应请求由 `internal/game/engine.go:470-473` 分派到 `handleSetArchiveInfo` 与 `handleGetArchiveInfo`（`internal/game/engine.go:2415`、`internal/game/engine.go:2430`）

namespace 与 key 均由调用方传入，本包不校验取值；实际取值来自 `internal/game` 的常量与动态键

| namespace | key | 定义位置 |
| --- | --- | --- |
| `inventory` | `items_json` | `internal/game/inventory.go:24-25` |
| `characters` | `roster_json`、`team_json` | `internal/game/characters.go:23-25` |
| `equipment` | `instances_json` | `internal/game/equipment.go:21-22` |
| `gacha` | `state_v2_json`、`history_json` | `internal/game/gacha.go:21-23` |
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
| `photo_share` | `all`，`playerID` 传 `0` | `internal/game/photo_share.go:45-46`、`internal/game/photo_share.go:167`、`internal/game/photo_share.go:235` |
| `player_login` | `last_login_date`，值为 `2006-01-02` 日期串 | `internal/game/engine.go:1517-1518`、`internal/game/engine.go:1519-1529` |
| `archive` | 客户端请求的 `key`，非空才写入 | `internal/game/engine.go:2418-2421`、`internal/game/engine.go:2433-2436` |
| `ext_route` | 调用方传入的 `key` | `internal/game/ext_routes.go:33`、`internal/game/ext_routes.go:701`、`internal/game/ext_routes.go:722` |
| `tutorial` | 教程编号动态键 | `internal/game/engine.go:2544` |
| `prefer_channel`、`dye_scheme`、`month_card`、`battle_pass`、`redemption`、`inherit_code`、`recall_code` | 由 `commerce_generic.go` 传入 | `internal/game/commerce_generic.go:97-103`、`internal/game/commerce_generic.go:124`、`internal/game/commerce_generic.go:141` |

## 3. 协议与入口清单

### 3.1 `Store` 接口完整方法表

`Store` 聚合 `AccountStore`、`PlayerStore`、`ArchiveKVStore` 并追加 `Close`（`internal/store/store.go:97-102`），共 13 个方法

| 方法 | 签名 | 用途 | 事务性 |
| --- | --- | --- | --- |
| `GetAccountByUsername` | `(ctx context.Context, username string) (*Account, error)` | 按用户名查账号，接口见 `store.go:68`，实现见 `sqlstore.go:81-87` | 否，单条 `SELECT ... WHERE username = ?` |
| `GetAccountByToken` | `(ctx context.Context, token string) (*Account, error)` | 按令牌查账号，接口见 `store.go:69`，实现见 `sqlstore.go:89-95` | 否，单条 `SELECT ... WHERE token = ?` |
| `GetAccountByUID` | `(ctx context.Context, uid uint32) (*Account, error)` | 按 UID 查账号，接口见 `store.go:70`，实现见 `sqlstore.go:97-103` | 否，单条 `SELECT ... WHERE uid = ?` |
| `CreateAccount` | `(ctx context.Context, username, passwordHash, token string) (*Account, error)` | 分配 UID 并插入账号，接口见 `store.go:71`，实现见 `sqlstore.go:105-121` | 是，`createAccountOnce` 在单事务内分配并插入（`sqlstore.go:128-158`），冲突时回滚重试 |
| `UpdateAccountToken` | `(ctx context.Context, uid uint32, token string) error` | 更新账号令牌，接口见 `store.go:72`，实现见 `sqlstore.go:206-230` | 否，先 `GetAccountByToken` 反查再单条 `UPDATE`，两条语句无显式事务 |
| `UpdateAccountPasswordByUID` | `(ctx context.Context, uid uint32, passwordHash, newToken string) (*Account, error)` | 更新密码哈希与新令牌，接口见 `store.go:73`，实现见 `sqlstore.go:232-244` | 否，先 `GetAccountByUID` 再单条 `UPDATE`，两条语句无显式事务 |
| `DeleteAccountByUID` | `(ctx context.Context, uid uint32) (*Account, error)` | 按 UID 删号并级联清理，接口见 `store.go:74`，实现见 `sqlstore.go:246-262` | 是，`deleteAccountOnce` 在同事务内读账号、执行级联语句并删除账号（`sqlstore.go:269-295`） |
| `ListAccounts` | `(ctx context.Context) ([]*Account, error)` | 按 `uid ASC` 列出账号，接口见 `store.go:75`，实现见 `sqlstore.go:330-345` | 否，单条 `SELECT ... ORDER BY uid ASC` |
| `GetPlayer` | `(ctx context.Context, playerID uint32) (*PlayerProfile, error)` | 读取玩家档案，接口见 `store.go:82`，实现见 `sqlstore.go:347-364` | 否，单条 `SELECT`，`sql.ErrNoRows` 映射为 `ErrNotFound` |
| `SavePlayer` | `(ctx context.Context, profile *PlayerProfile) error` | 写入或更新玩家档案，接口见 `store.go:83`，实现见 `sqlstore.go:366-375` | 否，单条方言 UPSERT `ExecContext` |
| `GetArchiveKV` | `(ctx context.Context, playerID uint32, namespace, key string) (string, error)` | 读取键值存档，接口见 `store.go:90`，实现见 `sqlstore.go:377-390` | 否，单条 `SELECT v FROM player_kv WHERE player_id = ? AND namespace = ? AND k = ?` |
| `SetArchiveKV` | `(ctx context.Context, playerID uint32, namespace, key, value string) error` | 写入键值存档，接口见 `store.go:91`，实现见 `sqlstore.go:392-400` | 否，单条方言 UPSERT `ExecContext` |
| `Close` | `() error` | 关闭 `sql.DB`，接口见 `store.go:101`，实现见 `sqlstore.go:77-79` | 否，调用 `db.Close()` |

### 3.2 包级入口

| 入口 | 签名 / 类型 | 用途 |
| --- | --- | --- |
| `ErrNotFound` | `var ErrNotFound = errors.New("store: record not found")` | 仓储层统一的记录不存在错误（`internal/store/store.go:17-20`） |
| `Opener` | `func(ctx context.Context, cfg Config) (Store, error)` | 具体后端的构造函数类型（`internal/store/store.go:104-107`） |
| `RegisterDriver` | `(name string, opener Opener)` | 以小写去空格后的名字注册驱动，`driversMu` 写锁保护（`internal/store/store.go:114-121`） |
| `Open` | `(ctx context.Context, cfg Config) (Store, error)` | 按 `cfg.Driver` 查表并调用 `Opener`；空名字用 `sqlite`，未注册返回 `store: unknown driver %q`（`internal/store/store.go:123-138`） |
| `sqlite` 初始化 | `init()` | 注册 `sqlite` 与 `sqlite3` 两个名字（`internal/store/sqlite.go:20-23`） |
| `mysql` 初始化 | `init()` | 注册 `mysql`（`internal/store/mysql.go:18-20`） |

### 3.3 协议入口

本模块无 MsgID 处理入口，被上层调用：`ArchiveKVStore` 对应客户端键值存档（1211/1213）（`internal/store/store.go:86-88`），请求由 `internal/game/engine.go:470-473` 分派到 `handleSetArchiveInfo` 与 `handleGetArchiveInfo`（`internal/game/engine.go:2415-2428`、`internal/game/engine.go:2430-2439`）

## 4. 配置表依赖

**无静态游戏表依赖**

| 事实 | 依据 |
| --- | --- |
| 本包不读取配置表与 `protocoldata` 数据 | `internal/store` 四个源文件无表加载代码，`InitSchema` 只处理四张 SQL 表（`internal/store/sqlite.go:99-147`、`internal/store/mysql.go:43-82`） |
| 所有运行时参数来自 `StorageConfig` 与 `store.Config` | `internal/config/config.go:170-176`、`cmd/openfield/main.go:72-78` |

运行时参数与缺失时行为

| 参数 | 来源 | 存储层用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Driver` | `StorageConfig.Driver`（`internal/config/config.go:171`），默认 `sqlite`（`internal/config/config.go:215`），示例 `sqlite`（`configs/config.example.yaml:56`） | `Open` 查注册表（`internal/store/store.go:127-137`） | 空字符串按 `sqlite` 处理（`internal/store/store.go:128-130`）；未注册的名字返回 `store: unknown driver %q`（`internal/store/store.go:134-136`） |
| `DSN` | `StorageConfig.DSN`（`internal/config/config.go:172`），默认 `./data/openfield.db`（`internal/config/config.go:216`），示例同值（`configs/config.example.yaml:57`） | `sql.Open` 的连接串（`internal/store/sqlite.go:50`、`internal/store/mysql.go:29`） | SQLite 空串用 `./data/openfield.db`（`internal/store/sqlite.go:28-31`）；MySQL 空串返回 `store: mysql dsn is required`（`internal/store/mysql.go:25-28`） |
| `MaxOpenConns` | `StorageConfig.MaxOpenConns`（`internal/config/config.go:173`），默认 `0`（`internal/config/config.go:217`） | `>0` 时设置池上限（`internal/store/sqlstore.go:54-56`） | SQLite 为 `0` 时置 `1`（`internal/store/sqlite.go:57-59`）；MySQL 为 `0` 时置 `32`（`internal/store/mysql.go:33-35`） |
| `MaxIdleConns` | `StorageConfig.MaxIdleConns`（`internal/config/config.go:174`），默认 `0`（`internal/config/config.go:218`） | `>0` 时设置空闲连接数（`internal/store/sqlstore.go:57-59`） | SQLite 为 `0` 时置 `1`（`internal/store/sqlite.go:60-62`）；MySQL 为 `0` 时置 `16`（`internal/store/mysql.go:36-38`） |
| `ConnMaxLifetimeSeconds` | `StorageConfig.ConnMaxLifetimeSeconds`（`internal/config/config.go:175`），默认 `3600`（`internal/config/config.go:219`） | 由 `cmd/openfield/main.go:77` 转为 `time.Duration` 后传入 `Config.ConnMaxLifetime`（`internal/store/store.go:30`） | `<=0` 时 `newSQLStore` 不调用 `SetConnMaxLifetime`（`internal/store/sqlstore.go:60-62`） |

## 5. 关键调用链与状态机

### 5.1 读路径

`Open` 先按 `cfg.Driver` 选 `Opener`，`newSQLStore` 设置连接池、`PingContext` 并执行 `InitSchema`，随后仓储方法用 `QueryRowContext` / `QueryContext` 取数据，`sql.ErrNoRows` 统一映射为 `ErrNotFound`

```mermaid
graph TD
    store_open[store.Open 选 Opener] --> store_new[newSQLStore 设置池并 Ping]
    store_new --> store_schema[dialect.InitSchema 建表]
    store_schema --> sql_query[sqlstore QueryRowContext 或 QueryContext]
    sql_query --> store_scan[scanAccount 或 Scan 解析列]
    store_scan --> store_notfound[sql.ErrNoRows 映射 ErrNotFound]
```

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `Open` 规范化驱动名，查 `drivers`，调用 `opener(ctx, cfg)` | `internal/store/store.go:126-138` |
| 2 | `openSQLite` / `openMySQL` 处理 DSN 与连接池默认值，调用 `newSQLStore` | `internal/store/sqlite.go:27-64`、`internal/store/mysql.go:24-40` |
| 3 | `newSQLStore` 设置池参数，`PingContext` 失败时关闭并回错，`InitSchema` 失败同样关闭 | `internal/store/sqlstore.go:53-75` |
| 4 | 按账号、玩家、键值分别执行 `SELECT`，`scanAccount` 解析五列 | `internal/store/sqlstore.go:81-103`、`internal/store/sqlstore.go:347-364`、`internal/store/sqlstore.go:377-390`、`internal/store/sqlstore.go:402-411` |
| 5 | `ListAccounts` 用 `QueryContext` 逐行扫描并按 `rows.Err()` 返回 | `internal/store/sqlstore.go:330-345` |

### 5.2 写路径

`SavePlayer` 与 `SetArchiveKV` 各执行一条方言 UPSERT；`UpdateAccountToken` 与 `UpdateAccountPasswordByUID` 先读后写且不在同一事务内

| 方法 | 写入语句 | 方言分支 |
| --- | --- | --- |
| `SavePlayer` | `ExecContext(s.dialect.UpsertPlayerQuery(), ...14 个参数)`（`internal/store/sqlstore.go:366-375`） | SQLite `ON CONFLICT(player_id) DO UPDATE SET excluded.*`（`internal/store/sqlite.go:156-176`）；MySQL `ON DUPLICATE KEY UPDATE ... VALUES(*)`（`internal/store/mysql.go:123-143`） |
| `SetArchiveKV` | `ExecContext(s.dialect.UpsertArchiveKVQuery(), playerID, namespace, key, value, time.Now().Unix())`（`internal/store/sqlstore.go:392-400`） | SQLite `ON CONFLICT(player_id, namespace, k) DO UPDATE SET v, updated_at`（`internal/store/sqlite.go:178-185`）；MySQL `ON DUPLICATE KEY UPDATE v, updated_at`（`internal/store/mysql.go:145-152`） |
| `UpdateAccountToken` | 空令牌直接回错；令牌已被其他 UID 占用时回错；否则 `UPDATE accounts SET token = ? WHERE uid = ?`，`RowsAffected()==0` 回 `ErrNotFound`（`internal/store/sqlstore.go:206-230`） | 无方言分支 |
| `UpdateAccountPasswordByUID` | `GetAccountByUID` 后 `UPDATE accounts SET password_hash = ?, token = ? WHERE uid = ?`，并更新返回对象的两个字段（`internal/store/sqlstore.go:232-244`） | 无方言分支 |

### 5.3 事务提交与回滚

`CreateAccount` 与 `DeleteAccountByUID` 是仅有的两个显式事务路径，两者都用 `defer tx.Rollback()` 覆盖提交前的所有错误分支

```mermaid
sequenceDiagram
    participant C as Caller
    participant S as sqlStore
    participant D as sqlDialect
    participant DB as database/sql

    C->>S: CreateAccount / DeleteAccountByUID
    S->>DB: BeginTx(ctx, nil)
    S->>DB: allocateUID 或读取待删账号
    S->>D: AllocateUIDQuery / DeleteAccountCascadeQueries
    S->>DB: INSERT accounts 或级联 DELETE
    DB-->>S: Commit 或错误触发 Rollback
    S-->>C: 返回 Account 或错误
    S->>S: isUIDConflict / isBusyError 命中时退避重试
```

| 路径 | 起点 | 事务内动作 | 提交 / 回滚 | 重试条件 |
| --- | --- | --- | --- | --- |
| 创建账号 | `CreateAccount` 的循环最多 `uidAllocateAttempts + busyRetryAttempts = 20` 次（`internal/store/sqlstore.go:105-121`） | `createAccountOnce`：`BeginTx` → `allocateUID` → `INSERT INTO accounts`（`internal/store/sqlstore.go:128-147`） | `defer tx.Rollback()` 在 `:133`，`tx.Commit()` 在 `:148` | `isUIDConflict` 或 `isBusyError` 为真时 `busyBackoff`（`internal/store/sqlstore.go:112-118`） |
| 删除账号 | `DeleteAccountByUID` 的循环最多 `busyRetryAttempts = 12` 次（`internal/store/sqlstore.go:246-262`） | `deleteAccountOnce`：`BeginTx` → 按 UID 读账号 → 逐条执行级联语句（`internal/store/sqlstore.go:269-290`） | `defer tx.Rollback()` 在 `:274`，`tx.Commit()` 在 `:291` | 仅 `isBusyError` 为真时退避（`internal/store/sqlstore.go:253-259`） |
| UID 分配 | `allocateUID` 由 `createAccountOnce` 调用（`internal/store/sqlstore.go:135`） | SQLite 走 `RETURNING` 分支（`internal/store/sqlstore.go:167-176`、`internal/store/sqlite.go:187-189`）；MySQL 走 `Exec` + `SELECT next_uid - 1 FROM uid_sequence WHERE id = 1`（`internal/store/sqlstore.go:177-187`、`internal/store/mysql.go:154-156`） | 两种分支都在同事务内完成 | 分配值须满足 `0 < uid <= ^uint32(0)`（`internal/store/sqlstore.go:172-174`、`internal/store/sqlstore.go:184-186`） |
| 级联删除 | `DeleteAccountCascadeQueries()` 返回三条语句 | SQLite 与 MySQL 返回值相同：`DELETE FROM player_kv` → `DELETE FROM players` → `DELETE FROM accounts`（`internal/store/sqlite.go:191-197`、`internal/store/mysql.go:158-164`） | 三条语句与账号删除同在一个事务（`internal/store/sqlstore.go:286-293`） | 由外层 `DeleteAccountByUID` 的 busy 分支控制 |

`busyBackoff` 按 `(attempt+1) * 25ms` 线性等待，`ctx.Done()` 时返回上下文错误（`internal/store/sqlstore.go:29-32`、`internal/store/sqlstore.go:318-328`）

### 5.4 SQLite 与 MySQL 分支对照

| 分支点 | SQLite | MySQL |
| --- | --- | --- |
| 注册名 | `sqlite`、`sqlite3`（`internal/store/sqlite.go:20-23`） | `mysql`（`internal/store/mysql.go:18-20`） |
| 默认 DSN | `./data/openfield.db`（`internal/store/sqlite.go:28-31`） | 无默认，空串回错（`internal/store/mysql.go:25-28`） |
| 默认连接池 | `MaxOpenConns=1`、`MaxIdleConns=1`（`internal/store/sqlite.go:57-62`） | `MaxOpenConns=32`、`MaxIdleConns=16`（`internal/store/mysql.go:33-38`） |
| 连接参数 | DSN 追加 `_journal_mode=WAL`、`_busy_timeout=5000`、`_foreign_keys=1`、`_txlock=immediate`（`internal/store/sqlite.go:71-95`） | 由 DSN 与服务端配置决定，本包未追加参数 |
| 建表列类型 | `INTEGER` / `TEXT` / `INTEGER` 时间戳（`internal/store/sqlite.go:100-146`） | `INT UNSIGNED` / `VARCHAR` / `BIGINT` / `MEDIUMTEXT`，`InnoDB`、`utf8mb4`（`internal/store/mysql.go:44-81`） |
| 非空令牌唯一 | 部分唯一索引 `idx_accounts_token_unique ... WHERE token <> ''`（`internal/store/sqlite.go:122`） | 生成列 `token_unique = NULLIF(token, '')` + 唯一索引（`internal/store/mysql.go:96-121`） |
| UID 分配 | `UPDATE ... RETURNING next_uid - 1`（`internal/store/sqlite.go:187-189`） | `UPDATE ...` 后另查 `uid_sequence`（`internal/store/mysql.go:154-156`、`internal/store/sqlstore.go:177-187`） |
| 玩家 UPSERT | `ON CONFLICT(player_id) DO UPDATE SET excluded.*`（`internal/store/sqlite.go:156-176`） | `ON DUPLICATE KEY UPDATE ... VALUES(*)`（`internal/store/mysql.go:123-143`） |
| 键值 UPSERT | `ON CONFLICT(player_id, namespace, k) DO UPDATE SET excluded.*`（`internal/store/sqlite.go:178-185`） | `ON DUPLICATE KEY UPDATE ... VALUES(*)`（`internal/store/mysql.go:145-152`） |
| 序列初始化推进 | `MAX(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001))`（`internal/store/sqlite.go:118`） | `GREATEST(next_uid, COALESCE((SELECT MAX(uid) + 1 FROM accounts), 1000001))`（`internal/store/mysql.go:57`） |

## 6. 并发、锁顺序与不变量

### 6.1 连接池

| 事实 | 依据 |
| --- | --- |
| `database/sql` 管理连接池，`newSQLStore` 仅在配置值 `>0` 时调用三个 Setter | `internal/store/sqlstore.go:53-62` |
| SQLite 默认单连接，写操作由单连接串行化；WAL 在读侧提供并行 | `internal/store/sqlite.go:54-62`、`internal/store/sqlite.go:82-84` |
| pragma 写入 DSN，随每条新连接建立而重复生效，连接池放大后语义不变 | `internal/store/sqlite.go:32-37`、`internal/store/sqlite.go:71-95` |
| MySQL 默认 32 打开连接、16 空闲连接，未设置连接级参数 | `internal/store/mysql.go:33-38` |
| 多连接 SQLite 的 pragma 与并发读写由测试验证，首次写入后存在 `-wal` 旁路文件 | `internal/store/store_test.go:190-232` |

### 6.2 事务隔离与锁顺序

| 顺序 | 操作 | 位置 |
| --- | --- | --- |
| 1 | `driversMu.Lock()` → 写 `drivers[name]` → `Unlock()` | `internal/store/store.go:117-121` |
| 2 | `driversMu.RLock()` → 读 `drivers[name]` → `RUnlock()` → 调用 `opener` | `internal/store/store.go:131-137` |
| 3 | `BeginTx(ctx, nil)` → 事务内读 / 写 → `Commit()`；错误路径由 `defer tx.Rollback()` 覆盖 | `internal/store/sqlstore.go:128-158`、`internal/store/sqlstore.go:269-295` |

`BeginTx` 的第二参数为 `nil`，源码未显式指定隔离级别，使用驱动默认值（`internal/store/sqlstore.go:129`、`internal/store/sqlstore.go:270`）。SQLite 通过 DSN 的 `_txlock=immediate` 在事务开始取写锁，避免延迟事务读锁升级写锁时收到 `SQLITE_BUSY`（`internal/store/sqlite.go:91-94`、`internal/store/sqlstore.go:123-127`）

待确认：MySQL 侧的实际隔离级别由 DSN 与服务端配置决定，本包源码中未见显式设置

### 6.3 并发写同一玩家

| 事实 | 依据 |
| --- | --- |
| 本包内唯一的互斥锁是保护驱动注册表的 `driversMu`，未见玩家级或表级应用锁 | `internal/store/store.go:109-112`、四个源文件全文 |
| `SavePlayer` 与 `SetArchiveKV` 均为单条 UPSERT，按主键 `(player_id)` 或 `(player_id, namespace, k)` 定位，无先读后写窗口 | `internal/store/sqlstore.go:366-375`、`internal/store/sqlstore.go:392-400` |
| `SetArchiveKV` 的 `updated_at` 每次取当前 Unix 秒，重复写同一键时以最后执行的语句为准 | `internal/store/sqlstore.go:394` |
| `UpdateAccountToken` 与 `UpdateAccountPasswordByUID` 为读后写且未包在事务内，两条语句之间无本包级别的串行化 | `internal/store/sqlstore.go:206-244` |
| 同一玩家的登录日期读写在调用方用 `lockPlayer(pid)` / `unlockPlayer(pid)` 串行化，锁不在存储包内 | `internal/game/engine.go:1520-1521` |
| 并发建号由独立序列与冲突 / busy 退避重试覆盖，32 个协程在单连接与 4 连接配置下都验证过 UID 唯一 | `internal/store/store_test.go:101-148`、`internal/store/store_test.go:299-351` |

### 6.4 不变量

| 不变量 | 实现方式 |
| --- | --- |
| UID 从 `1000001` 起分配 | 两种方言的 `INSERT ... uid_sequence (1, 1000001)`（`internal/store/sqlite.go:114`、`internal/store/mysql.go:56`） |
| UID 序列只递增，删号不回退 | `AllocateUIDQuery` 只做 `next_uid + 1`，级联删除不含 `uid_sequence`（`internal/store/sqlite.go:187-189`、`internal/store/mysql.go:154-156`、`internal/store/sqlite.go:191-197`、`internal/store/mysql.go:158-164`） |
| 旧库升级后新 UID 不与历史账号相撞 | 建表时把已有 `MAX(uid) + 1` 纳入序列（`internal/store/sqlite.go:118`、`internal/store/mysql.go:57`） |
| 分配出的 UID 落在 `uint32` 范围内 | 越界返回 `store: allocate uid: uid out of range`（`internal/store/sqlstore.go:172-174`、`internal/store/sqlstore.go:184-186`） |
| 账号删除时档案与键值存档一并清理 | 三条级联语句与账号删除同事务（`internal/store/sqlstore.go:286-293`） |
| 非空令牌唯一，空令牌不参与冲突判定 | SQLite 部分唯一索引（`internal/store/sqlite.go:122`）；MySQL 生成列映射空串为 `NULL` 后建唯一索引（`internal/store/mysql.go:96-121`） |
| 记录不存在统一返回 `ErrNotFound` | `sql.ErrNoRows` 在 `scanAccount`、`GetPlayer`、`GetArchiveKV`、`deleteAccountOnce` 中转换（`internal/store/sqlstore.go:280-282`、`internal/store/sqlstore.go:357-359`、`internal/store/sqlstore.go:383-385`、`internal/store/sqlstore.go:405-407`） |
| 重试次数有上限且可被取消 | 建号最多 20 次、删号最多 12 次，`busyBackoff` 受 `ctx.Done()` 约束（`internal/store/sqlstore.go:22`、`internal/store/sqlstore.go:30-32`、`internal/store/sqlstore.go:318-328`） |

待确认：UID 序列达到 `uint32` 上限后的处理，源码只返回越界错误，未见重置序列的路径

## 7. 关联测试与验收命令

测试文件：`internal/store/store_test.go`，包名为 `store_test`，全部测试在 `t.TempDir()` 下使用 `example` 占位值（`internal/store/store_test.go:1-6`、`internal/store/store_test.go:23`）

### 7.1 测试函数

| 测试函数 | 行号 | 验证内容 |
| --- | --- | --- |
| `TestSQLiteStorePersistence` | 21-94 | 建号起始 UID 为 `1000001`，令牌更新有效，关闭再打开后账号、玩家档案与键值存档仍在，缺失键返回 `ErrNotFound` |
| `TestSQLiteConcurrentCreateAccountUIDUnique` | 101-148 | 32 个协程并发建号得到连续且唯一的 UID |
| `TestSQLiteCreateAccountRejectsDuplicateToken` | 153-167 | 重复非空令牌的第二次建号返回错误 |
| `TestSQLiteUpdateAccountTokenMissingUID` | 172-183 | 更新不存在 UID 的令牌返回 `ErrNotFound` |
| `TestSQLitePragmasWithMultipleConnections` | 190-232 | `MaxOpenConns=4` 下 16 个协程并发读写键值存档成功，写入后出现 `-wal` 旁路文件 |
| `TestSQLiteDeleteAccountDoesNotRecycleUID` | 239-292 | 删号后旧档案与键值不可读，新账号 UID 更大且不继承旧数据 |
| `TestSQLiteConcurrentCreateAccountMultipleConnections` | 299-351 | `MaxOpenConns=4` 下 32 个协程建号无重复、无丢号 |
| `TestMySQLDriverLinked` | 358-369 | `sql.Drivers()` 包含 `mysql` |

共 8 个顶层测试函数

### 7.2 验收命令

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestSQLiteStorePersistence` | 跨关闭与重新打开的数据持久化 | `go test ./internal/store/ -run TestSQLiteStorePersistence -count=1` |
| `TestSQLiteConcurrentCreateAccountUIDUnique` | 单连接并发建号 UID 唯一 | `go test ./internal/store/ -run TestSQLiteConcurrentCreateAccountUIDUnique -count=1` |
| `TestSQLiteCreateAccountRejectsDuplicateToken` | 非空令牌唯一约束 | `go test ./internal/store/ -run TestSQLiteCreateAccountRejectsDuplicateToken -count=1` |
| `TestSQLiteUpdateAccountTokenMissingUID` | 缺失账号返回 `ErrNotFound` | `go test ./internal/store/ -run TestSQLiteUpdateAccountTokenMissingUID -count=1` |
| `TestSQLitePragmasWithMultipleConnections` | 多连接下 WAL 与并发读写 | `go test ./internal/store/ -run TestSQLitePragmasWithMultipleConnections -count=1` |
| `TestSQLiteDeleteAccountDoesNotRecycleUID` | 级联删除与 UID 不复用 | `go test ./internal/store/ -run TestSQLiteDeleteAccountDoesNotRecycleUID -count=1` |
| `TestSQLiteConcurrentCreateAccountMultipleConnections` | 多连接并发建号无丢号 | `go test ./internal/store/ -run TestSQLiteConcurrentCreateAccountMultipleConnections -count=1` |
| `TestMySQLDriverLinked` | MySQL 驱动已链接到二进制 | `go test ./internal/store/ -run TestMySQLDriverLinked -count=1` |

整包验收：`go test ./internal/store/ -v`、`go test ./internal/store/ -race -v`

测试不依赖外部数据库服务，SQLite 用例使用临时目录，MySQL 用例只检查驱动注册（`internal/store/store_test.go:23`、`internal/store/store_test.go:358-369`）
