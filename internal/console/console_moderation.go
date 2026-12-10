// 本文件实现服务端控制台的禁言与解除禁言命令，复用游戏引擎的归档禁言接口
// 服务端本地控制台视为最高权限，命令不校验操作者权限；游戏内聊天控制台使用带 actor 校验的接口
// 时长解析与文案渲染分别由 game.ParseMuteDuration 与 i18n.go 提供
//
// This file implements the server console mute and unmute commands on top of the engine's archived mute interfaces
// The local server console is privileged and skips actor checks, while the in-game chat console uses the actor-checked interfaces
// game.ParseMuteDuration handles duration parsing and i18n.go renders the messages
package console

import (
	"context"
	"strconv"
	"strings"
	"time"

	"openfield/internal/game"
)

// cmdMute 禁言指定 uid，时长缺省为一小时，输出包含 UID 与截止时间或永久状态
// actorUID 非零时走引擎的操作者校验接口，游戏内聊天控制台因此无法绕过 chat.mute 节点
//
// cmdMute mutes the given uid with a one-hour default and reports the uid plus the deadline or permanent state
// A non-zero actorUID uses the engine's actor-checked entry so the in-game chat console cannot bypass the chat.mute node
func (c *Console) cmdMute(args []string, actorUID uint32) string {
	if len(args) < 1 || len(args) > 2 {
		return c.t("mute_usage")
	}
	uid, hint := c.parseUID(args[0])
	if hint != "" {
		return hint
	}
	rawTime := ""
	if len(args) == 2 {
		rawTime = args[1]
	}
	duration, forever, err := game.ParseMuteDuration(rawTime)
	if err != nil {
		return c.t("mute_invalid_time", err)
	}
	var record game.MuteRecord
	if actorUID != 0 {
		record, err = c.target.MutePlayerAs(context.Background(), actorUID, uid, duration, forever)
	} else {
		record, err = c.target.MutePlayer(context.Background(), uid, duration, forever)
	}
	if err != nil {
		return c.t("mute_failed", err)
	}
	if record.Forever {
		return c.t("mute_ok_forever", uid)
	}
	until := time.Unix(record.UntilUnix, 0).Format("2006-01-02 15:04:05")
	return c.t("mute_ok_until", uid, until)
}

// cmdUnmute 解除指定 uid 的禁言，未处于禁言期时返回友好提示
// actorUID 非零时同样走引擎的操作者校验接口
//
// cmdUnmute lifts the mute on the given uid and returns a friendly hint when no active mute exists
// A non-zero actorUID likewise uses the engine's actor-checked entry
func (c *Console) cmdUnmute(args []string, actorUID uint32) string {
	if len(args) != 1 {
		return c.t("unmute_usage")
	}
	uid, hint := c.parseUID(args[0])
	if hint != "" {
		return hint
	}
	var removed bool
	var err error
	if actorUID != 0 {
		removed, err = c.target.UnmutePlayerAs(context.Background(), actorUID, uid)
	} else {
		removed, err = c.target.UnmutePlayer(context.Background(), uid)
	}
	if err != nil {
		return c.t("unmute_failed", err)
	}
	if !removed {
		return c.t("unmute_not_muted", uid)
	}
	return c.t("unmute_ok", uid)
}

func (c *Console) parseUID(raw string) (uint32, string) {
	value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
	if err != nil || value == 0 {
		return 0, c.t("mute_invalid_uid", raw)
	}
	return uint32(value), ""
}
