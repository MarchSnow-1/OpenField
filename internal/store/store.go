// 本文件定义 OpenField 统一的持久化存储接口、领域数据模型与驱动注册工厂
// 上层业务（dispatch 与 game）仅依赖本文件的抽象接口，不直接接触 SQL 语句或具体数据库驱动，从而在 SQLite 与 MySQL 之间无缝切换
//
// This file defines the unified persistence interfaces, domain models, and driver factory for OpenField
// Upper layers (dispatch and game) depend only on these interfaces without coupling to SQL queries or concrete database drivers, enabling seamless switching between SQLite and MySQL
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrNotFound 表示目标记录在存储层中不存在
//
// ErrNotFound indicates that the requested record does not exist in storage
var ErrNotFound = errors.New("store: record not found")

// ReservedVirtualFriendUID 是保留给服务端内置虚拟好友的玩家编号，账号分配遇到该值会继续向后取号
// 该值取在 int32 上限以内，避免客户端把玩家编号按有符号 32 位整数解析时变成负数
//
// ReservedVirtualFriendUID is the player ID reserved for the server-side virtual friend, and account allocation advances past it
// It stays below the int32 maximum so a client that parses player IDs as signed 32-bit integers does not read a negative value
const ReservedVirtualFriendUID uint32 = 1000000000

// reservedUID 判断账号分配得到的编号是否为保留编号
//
// reservedUID reports whether an allocated account ID is the reserved one
func reservedUID(uid uint32) bool {
	return uid == ReservedVirtualFriendUID
}

// Config 描述存储后端的连接与连接池参数
//
// Config describes storage backend driver selection and connection pool settings
type Config struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// Account 表示持久化的账号认证记录
//
// Account represents a persisted authentication account record
type Account struct {
	UID          uint32
	Username     string
	PasswordHash string
	Token        string
	CreatedAt    int64
}

// PlayerProfile 表示持久化的玩家基础档案与扩展数据快照
//
// PlayerProfile represents a persisted player profile and extensible JSON payload
type PlayerProfile struct {
	PlayerID        uint32
	PlayerName      string
	Level           uint32
	Exp             uint32
	Head            uint32
	Sign            string
	Birthday        string
	Sex             uint32
	PhoneBackground uint32
	PhoneCase       uint32
	SceneID         uint32
	ChannelID       uint32
	RegisterTime    int64
	ProfileJSON     string
}

// AccountStore 定义账号注册、登录凭证与令牌查询接口
//
// AccountStore defines account creation, credential lookup, and session token resolution
type AccountStore interface {
	GetAccountByUsername(ctx context.Context, username string) (*Account, error)
	GetAccountByToken(ctx context.Context, token string) (*Account, error)
	GetAccountByUID(ctx context.Context, uid uint32) (*Account, error)
	CreateAccount(ctx context.Context, username, passwordHash, token string) (*Account, error)
	UpdateAccountToken(ctx context.Context, uid uint32, token string) error
	UpdateAccountPasswordByUID(ctx context.Context, uid uint32, passwordHash, newToken string) (*Account, error)
	DeleteAccountByUID(ctx context.Context, uid uint32) (*Account, error)
	ListAccounts(ctx context.Context) ([]*Account, error)
}

// PlayerStore 定义玩家档案读取、创建与保存接口
//
// PlayerStore defines player profile lookup, initialization, and persistence
type PlayerStore interface {
	GetPlayer(ctx context.Context, playerID uint32) (*PlayerProfile, error)
	SavePlayer(ctx context.Context, profile *PlayerProfile) error
}

// ArchiveKVStore 定义客户端键值存档（1211/1213）的持久化读写接口
//
// ArchiveKVStore defines persistence for client key-value archive records (1211/1213)
type ArchiveKVStore interface {
	GetArchiveKV(ctx context.Context, playerID uint32, namespace, key string) (string, error)
	SetArchiveKV(ctx context.Context, playerID uint32, namespace, key, value string) error
}

// Store 聚合 OpenField 服务端所需的全部持久化仓储接口
//
// Store aggregates all persistence repositories required by the OpenField server
type Store interface {
	AccountStore
	PlayerStore
	ArchiveKVStore
	Close() error
}

// Opener 表示按配置打开具体存储后端的构造函数
//
// Opener constructs a concrete Store implementation from Config
type Opener func(ctx context.Context, cfg Config) (Store, error)

var (
	driversMu sync.RWMutex
	drivers   = make(map[string]Opener)
)

// RegisterDriver 注册命名存储驱动（如 sqlite、mysql）供 Open 统一分派
//
// RegisterDriver registers a named storage backend driver (such as sqlite or mysql) for Open
func RegisterDriver(name string, opener Opener) {
	driversMu.Lock()
	defer driversMu.Unlock()
	drivers[strings.ToLower(strings.TrimSpace(name))] = opener
}

// Open 根据 cfg.Driver 打开并初始化对应的统一存储实例
//
// Open initializes and returns a Store for the configured driver
func Open(ctx context.Context, cfg Config) (Store, error) {
	name := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if name == "" {
		name = "sqlite"
	}
	driversMu.RLock()
	opener, ok := drivers[name]
	driversMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("store: unknown driver %q", cfg.Driver)
	}
	return opener(ctx, cfg)
}
