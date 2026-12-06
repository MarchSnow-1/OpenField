// 本文件维护场景同步启动提示的中英文文案，按语言分成两张键集一致的表
// 启动提示只描述当前生效的 TPS、裁剪开关、半径与单包人数上限，日志行内不混排中英文
//
// This file keeps Chinese and English scene-sync startup messages in two tables with identical keys
// The startup line describes the effective TPS, culling switch, radius, and per-packet peer cap without mixing languages in one line
package game

import (
	"fmt"

	"openfield/internal/i18n"
)

var zhHansMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] 场景同步：%d TPS，距离裁剪已启用（半径 %d 米，单条 1206 最多 %d 人）`,
	"scene_sync_cull_disabled": `[game] 场景同步：%d TPS，距离裁剪已关闭（单条 1206 携带该 tick 全部移动玩家）`,
}

var enUSMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] scene sync: %d TPS, distance culling enabled (radius %d m, max %d peers per 1206)`,
	"scene_sync_cull_disabled": `[game] scene sync: %d TPS, distance culling disabled (every mover per 1206)`,
}

// sceneSyncMessage 按语言渲染一条场景同步启动提示，另一侧不参与输出
//
// sceneSyncMessage renders one scene-sync startup message for the requested language, ignoring the other side
func sceneSyncMessage(lang i18n.Language, key string, args ...any) string {
	table := zhHansMessages
	if lang == i18n.LangEnUS {
		table = enUSMessages
	}
	if format, ok := table[key]; ok {
		return fmt.Sprintf(format, args...)
	}
	return key
}
