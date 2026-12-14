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

var ErrNotFound = errors.New("store: record not found")

// ReservedVirtualFriendUID 是保留给服务端内置虚拟好友的玩家编号，账号分配遇到该值会继续向后取号
// 该值取在 int32 上限以内，避免客户端把玩家编号按有符号 32 位整数解析时变成负数
//
// ReservedVirtualFriendUID is the player ID reserved for the server-side virtual friend, and account allocation advances past it
// It stays below the int32 maximum so a client that parses player IDs as signed 32-bit integers does not read a negative value
const ReservedVirtualFriendUID uint32 = 1000000000

func reservedUID(uid uint32) bool {
	return uid == ReservedVirtualFriendUID
}

type Config struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

type Account struct {
	UID          uint32
	Username     string
	PasswordHash string
	Token        string
	CreatedAt    int64
}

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

type PlayerStore interface {
	GetPlayer(ctx context.Context, playerID uint32) (*PlayerProfile, error)
	SavePlayer(ctx context.Context, profile *PlayerProfile) error
}

type ArchiveKVStore interface {
	GetArchiveKV(ctx context.Context, playerID uint32, namespace, key string) (string, error)
	SetArchiveKV(ctx context.Context, playerID uint32, namespace, key, value string) error
}

type Store interface {
	AccountStore
	PlayerStore
	ArchiveKVStore
	Close() error
}

type Opener func(ctx context.Context, cfg Config) (Store, error)

var (
	driversMu sync.RWMutex
	drivers   = make(map[string]Opener)
)

func RegisterDriver(name string, opener Opener) {
	driversMu.Lock()
	defer driversMu.Unlock()
	drivers[strings.ToLower(strings.TrimSpace(name))] = opener
}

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
