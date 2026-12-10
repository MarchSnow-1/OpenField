// 本文件实现聊天禁言的时长解析、归档持久化、发送拦截与带操作者权限校验的复用接口
// 禁言状态按玩家 UID 写入 moderation 命名空间，服务端控制台与后续游戏内聊天控制台共用同一份记录
// 解析器只接受正整数的 s/m/h/d 组合或 forever，避免负数、零时长与重复单位产生歧义
//
// This file implements chat mute duration parsing, archive persistence, send interception, and reusable actor-checked interfaces
// Mute state is stored per player UID under the moderation namespace, shared by the server console and the future in-game chat console
// The parser accepts only positive s/m/h/d combinations or forever, avoiding ambiguity from negatives, zero durations, and repeated units
package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"openfield/internal/permission"
	"openfield/internal/store"
)

const (
	// MuteNamespace 是禁言记录使用的归档命名空间
	//
	// MuteNamespace is the archive namespace used by mute records
	MuteNamespace = "moderation"
	// MuteStoreKey 是每位玩家禁言记录的归档键
	//
	// MuteStoreKey is the archive key of each player's mute record
	MuteStoreKey = "mute_json"
	// mutedChatFailStatus 是协议描述符中的专用禁言失败状态
	//
	// mutedChatFailStatus is the dedicated muted-chat failure status from the protocol descriptors
	mutedChatFailStatus = "StatusCode_MUTED_PLAYER_CHAT_FAIL"
	// maxMuteSeconds 限制单个禁言时长的秒数，避免 time.Duration 溢出
	//
	// maxMuteSeconds bounds one mute duration in seconds so time.Duration cannot overflow
	maxMuteSeconds = int64(1<<62) / int64(time.Second)
)

// ErrMutePermission 表示操作者没有 chat.mute 权限或权限检查器未配置
//
// ErrMutePermission reports that the actor lacks chat.mute or no permission checker is configured
var ErrMutePermission = errors.New("moderation: operator lacks chat.mute permission")

// MuteRecord 是落盘的单玩家禁言记录，Forever 为真时忽略 UntilUnix
//
// MuteRecord is the persisted per-player mute record, and UntilUnix is ignored when Forever is true
type MuteRecord struct {
	Forever   bool  `json:"forever"`
	UntilUnix int64 `json:"until_unix"`
}

// PermissionChecker 抽取禁言操作需要的权限判定，便于游戏内聊天控制台注入
//
// PermissionChecker extracts the permission check used by mute operations so the in-game chat console can inject it
type PermissionChecker interface {
	Has(ctx context.Context, uid uint32, nodeID string) (bool, error)
}

// SetPermissionChecker 注册禁言接口使用的权限检查器
//
// SetPermissionChecker registers the permission checker used by mute interfaces
func (e *Engine) SetPermissionChecker(checker PermissionChecker) {
	e.permissions = checker
}

// ParseMuteDuration 解析禁言时长，空串默认一小时，forever 表示永久
// 支持大小写不敏感的 s/m/h/d 单位组合，单位不能重复，总时长必须大于零
//
// ParseMuteDuration parses a mute duration, defaulting an empty string to one hour, with forever meaning permanent
// It accepts case-insensitive s/m/h/d unit combinations, rejects repeated units, and requires a total above zero
func ParseMuteDuration(raw string) (time.Duration, bool, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Hour, false, nil
	}
	if strings.EqualFold(value, "forever") {
		return 0, true, nil
	}

	var total int64
	seen := make(map[byte]bool, 4)
	for i := 0; i < len(value); {
		start := i
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
		if start == i {
			return 0, false, fmt.Errorf("moderation: missing number at %q", value[start:])
		}
		number, err := parsePositiveSeconds(value[start:i])
		if err != nil {
			return 0, false, err
		}
		if i >= len(value) {
			return 0, false, fmt.Errorf("moderation: missing unit after %q", value[start:i])
		}
		unit := value[i]
		i++
		factor, ok := muteUnitSeconds(unit)
		if !ok {
			return 0, false, fmt.Errorf("moderation: unit %q must be one of s, m, h, d", string(unit))
		}
		normalized := unit
		if normalized >= 'A' && normalized <= 'Z' {
			normalized += 'a' - 'A'
		}
		if seen[normalized] {
			return 0, false, fmt.Errorf("moderation: duplicate unit %q", string(unit))
		}
		seen[normalized] = true
		if number > (maxMuteSeconds-total)/factor {
			return 0, false, errors.New("moderation: duration is too long")
		}
		total += number * factor
	}
	if total <= 0 {
		return 0, false, errors.New("moderation: duration must be greater than zero")
	}
	return time.Duration(total) * time.Second, false, nil
}

func parsePositiveSeconds(raw string) (int64, error) {
	var value int64
	for i := 0; i < len(raw); i++ {
		digit := int64(raw[i] - '0')
		if value > (maxMuteSeconds-digit)/10 {
			return 0, errors.New("moderation: duration is too long")
		}
		value = value*10 + digit
	}
	if value <= 0 {
		return 0, errors.New("moderation: duration values must be greater than zero")
	}
	return value, nil
}

func muteUnitSeconds(unit byte) (int64, bool) {
	switch unit {
	case 's', 'S':
		return 1, true
	case 'm', 'M':
		return 60, true
	case 'h', 'H':
		return 3600, true
	case 'd', 'D':
		return 86400, true
	default:
		return 0, false
	}
}

// MutePlayer 以服务端本地控制台的最高权限禁言目标玩家，并返回写入的记录
//
// MutePlayer mutes the target with the server console's privileged access and returns the stored record
func (e *Engine) MutePlayer(ctx context.Context, targetUID uint32, duration time.Duration, forever bool) (MuteRecord, error) {
	if targetUID == 0 {
		return MuteRecord{}, errors.New("moderation: target uid must be positive")
	}
	if !forever && duration <= 0 {
		return MuteRecord{}, errors.New("moderation: duration must be greater than zero")
	}
	record := MuteRecord{Forever: forever}
	if !forever {
		record.UntilUnix = time.Now().Add(duration).Unix()
	}
	return record, e.saveMute(ctx, targetUID, record)
}

// MutePlayerAs 校验操作者拥有 admin.chat.mute 后禁言目标玩家，供游戏内聊天控制台复用
//
// MutePlayerAs checks that the actor holds admin.chat.mute before muting the target, for reuse by the in-game chat console
func (e *Engine) MutePlayerAs(ctx context.Context, actorUID, targetUID uint32, duration time.Duration, forever bool) (MuteRecord, error) {
	if err := e.requireNodePermission(ctx, actorUID, permission.ChatMuteNodeID); err != nil {
		return MuteRecord{}, err
	}
	return e.MutePlayer(ctx, targetUID, duration, forever)
}

// UnmutePlayer 以服务端本地控制台的最高权限解除禁言，未处于禁言期时返回 false
//
// UnmutePlayer lifts a mute with the server console's privileged access, returning false when no active mute exists
func (e *Engine) UnmutePlayer(ctx context.Context, targetUID uint32) (bool, error) {
	if targetUID == 0 {
		return false, errors.New("moderation: target uid must be positive")
	}
	active, _, err := e.IsMuted(ctx, targetUID)
	if err != nil || !active {
		return false, err
	}
	return true, e.saveMute(ctx, targetUID, MuteRecord{})
}

// UnmutePlayerAs 校验操作者拥有 admin.chat.unmute 后解除禁言
//
// UnmutePlayerAs checks that the actor holds admin.chat.unmute before lifting the mute
func (e *Engine) UnmutePlayerAs(ctx context.Context, actorUID, targetUID uint32) (bool, error) {
	if err := e.requireNodePermission(ctx, actorUID, permission.ChatUnmuteNodeID); err != nil {
		return false, err
	}
	return e.UnmutePlayer(ctx, targetUID)
}

// IsMuted 读取目标玩家的禁言记录，已过期或没有记录时返回 false
//
// IsMuted reads the target's mute record and returns false for an expired or missing record
func (e *Engine) IsMuted(ctx context.Context, uid uint32) (bool, MuteRecord, error) {
	if uid == 0 || e.store == nil {
		return false, MuteRecord{}, nil
	}
	raw, err := e.store.GetArchiveKV(ctx, uid, MuteNamespace, MuteStoreKey)
	if errors.Is(err, store.ErrNotFound) || (err == nil && strings.TrimSpace(raw) == "") {
		return false, MuteRecord{}, nil
	}
	if err != nil {
		return false, MuteRecord{}, fmt.Errorf("moderation: read mute uid=%d: %w", uid, err)
	}
	var record MuteRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return false, MuteRecord{}, fmt.Errorf("moderation: decode mute uid=%d: %w", uid, err)
	}
	if record.Forever {
		return true, record, nil
	}
	if record.UntilUnix > time.Now().Unix() {
		return true, record, nil
	}
	return false, record, nil
}

func (e *Engine) saveMute(ctx context.Context, uid uint32, record MuteRecord) error {
	if e.store == nil {
		return errors.New("moderation: store is not configured")
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("moderation: encode mute uid=%d: %w", uid, err)
	}
	if err := e.store.SetArchiveKV(ctx, uid, MuteNamespace, MuteStoreKey, string(raw)); err != nil {
		return fmt.Errorf("moderation: save mute uid=%d: %w", uid, err)
	}
	return nil
}

func (e *Engine) requireNodePermission(ctx context.Context, actorUID uint32, nodeID string) error {
	if actorUID == 0 || e.permissions == nil {
		return ErrMutePermission
	}
	ok, err := e.permissions.Has(ctx, actorUID, nodeID)
	if err != nil {
		return fmt.Errorf("moderation: check %s uid=%d: %w", nodeID, actorUID, err)
	}
	if !ok {
		return ErrMutePermission
	}
	return nil
}
