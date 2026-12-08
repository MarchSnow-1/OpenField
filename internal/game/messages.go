// 本文件维护场景同步启动提示的简体中文、繁体中文、日文与英文文案，按语言分成四张键集一致的表
// 启动提示只描述当前生效的 TPS、裁剪开关、半径与单包人数上限，日志行内不混排不同语言
//
// This file keeps Simplified Chinese, Traditional Chinese, Japanese, and English scene-sync startup messages in four tables with identical keys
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

var zhHantMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] 場景同步：%d TPS，距離裁剪已啟用（半徑 %d 公尺，單一 1206 最多 %d 人）`,
	"scene_sync_cull_disabled": `[game] 場景同步：%d TPS，距離裁剪已關閉（單一 1206 攜帶該 tick 全部移動玩家）`,
}

var jaJPMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] シーン同期：%d TPS、距離カリング有効（半径 %d m、1 つの 1206 あたり最大 %d 人）`,
	"scene_sync_cull_disabled": `[game] シーン同期：%d TPS、距離カリング無効（1 つの 1206 にその tick の移動プレイヤーをすべて収録）`,
}

// sceneSyncMessage 按语言渲染一条场景同步启动提示，另一侧不参与输出
//
// sceneSyncMessage renders one scene-sync startup message for the requested language, ignoring the other side
func sceneSyncMessage(lang i18n.Language, key string, args ...any) string {
	var table map[string]string
	switch lang {
	case i18n.LangEnUS:
		table = enUSMessages
	case i18n.LangZhHant:
		table = zhHantMessages
	case i18n.LangJaJP:
		table = jaJPMessages
	default:
		table = zhHansMessages
	}
	if format, ok := table[key]; ok {
		return fmt.Sprintf(format, args...)
	}
	return key
}
