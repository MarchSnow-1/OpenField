// 本文件维护游戏内面向玩家的简体中文、繁体中文、日文与英文文案，按语言分成四张键集一致的表
// 当前覆盖场景同步启动提示与游戏内聊天控制台的虚拟好友名称、拒绝与截断提示，单条输出内不混排不同语言
//
// This file keeps the player-facing Simplified Chinese, Traditional Chinese, Japanese, and English messages in four tables with identical keys
// It currently covers scene-sync startup lines and the in-game chat console's virtual friend name, rejection, and truncation hints, without mixing languages in one output
package game

import (
	"fmt"
	"sync/atomic"

	"openfield/internal/i18n"
)

// languageRuntime 是游戏内提示优先读取的共享运行时语言，main 在启动时注入与控制台消息同一实例
//
// languageRuntime is the shared runtime language preferred by in-game notices, and main injects the same instance used by console messages at startup
var languageRuntime atomic.Pointer[i18n.Runtime]

var zhHansMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] 场景同步：%d TPS，距离裁剪已启用（半径 %d 米，单条 1206 最多 %d 人）`,
	"scene_sync_cull_disabled": `[game] 场景同步：%d TPS，距离裁剪已关闭（单条 1206 携带该 tick 全部移动玩家）`,

	"chat_console_friend_name":    `控制台`,
	"chat_console_sign":           `OpenField 聊天控制台，发送 help 查看可用命令`,
	"chat_console_unavailable":    `聊天控制台暂不可用，请稍后再试`,
	"chat_console_failed":         `执行命令失败: %v`,
	"chat_console_truncated":      `……输出过长，已截断`,
	"chat_console_too_long":       `命令过长，请缩短后重试`,
	"chat_console_contact_locked": `内置聊天控制台好友不可删除或拉黑，发送 help 查看可用命令`,
	"chat_console_contact_added":  `已添加内置聊天控制台好友，发送 help 查看可用命令`,
}

var enUSMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] scene sync: %d TPS, distance culling enabled (radius %d m, max %d peers per 1206)`,
	"scene_sync_cull_disabled": `[game] scene sync: %d TPS, distance culling disabled (every mover per 1206)`,

	"chat_console_friend_name":    `Console`,
	"chat_console_sign":           `OpenField in-game chat console, send help for available commands`,
	"chat_console_unavailable":    `The chat console is unavailable right now, please try again later`,
	"chat_console_failed":         `Command failed: %v`,
	"chat_console_truncated":      `... output too long, truncated`,
	"chat_console_too_long":       `Command is too long, please shorten it and try again`,
	"chat_console_contact_locked": `The built-in chat console contact cannot be removed or blocked, send help for available commands`,
	"chat_console_contact_added":  `Built-in chat console contact added, send help for available commands`,
}

var zhHantMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] 場景同步：%d TPS，距離裁剪已啟用（半徑 %d 公尺，單一 1206 最多 %d 人）`,
	"scene_sync_cull_disabled": `[game] 場景同步：%d TPS，距離裁剪已關閉（單一 1206 攜帶該 tick 全部移動玩家）`,

	"chat_console_friend_name":    `主控台`,
	"chat_console_sign":           `OpenField 聊天主控台，傳送 help 查看可用指令`,
	"chat_console_unavailable":    `聊天主控台暫時無法使用，請稍後再試`,
	"chat_console_failed":         `執行指令失敗: %v`,
	"chat_console_truncated":      `……輸出過長，已截斷`,
	"chat_console_too_long":       `指令過長，請縮短後重試`,
	"chat_console_contact_locked": `內建聊天主控台好友無法刪除或封鎖，傳送 help 查看可用指令`,
	"chat_console_contact_added":  `已加入內建聊天主控台好友，傳送 help 查看可用指令`,
}

var jaJPMessages = map[string]string{
	"scene_sync_cull_enabled":  `[game] シーン同期：%d TPS、距離カリング有効（半径 %d m、1 つの 1206 あたり最大 %d 人）`,
	"scene_sync_cull_disabled": `[game] シーン同期：%d TPS、距離カリング無効（1 つの 1206 にその tick の移動プレイヤーをすべて収録）`,

	"chat_console_friend_name":    `コンソール`,
	"chat_console_sign":           `OpenField チャットコンソールです。help を送信すると利用できるコマンドを表示します`,
	"chat_console_unavailable":    `チャットコンソールを現在利用できません。しばらくしてからお試しください`,
	"chat_console_failed":         `コマンドの実行に失敗しました: %v`,
	"chat_console_truncated":      `……出力が長すぎるため切り詰めました`,
	"chat_console_too_long":       `コマンドが長すぎます。短くしてから再試行してください`,
	"chat_console_contact_locked": `組み込みのチャットコンソール連絡先は削除もブロックもできません。help を送信すると利用できるコマンドを表示します`,
	"chat_console_contact_added":  `組み込みのチャットコンソール連絡先を追加しました。help を送信すると利用できるコマンドを表示します`,
}

// sceneSyncMessage 按语言渲染一条场景同步启动提示，另一侧不参与输出
//
// sceneSyncMessage renders one scene-sync startup message for the requested language, ignoring the other side
func sceneSyncMessage(lang i18n.Language, key string, args ...any) string {
	return gameMessage(lang, key, args...)
}

// gameMessage 按语言渲染一条游戏内文案，未配置的语言回落到简体中文，缺失键返回键名
//
// gameMessage renders one in-game message for the requested language, falling back to Simplified Chinese and returning a missing key as its own name
func gameMessage(lang i18n.Language, key string, args ...any) string {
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

// SetLanguageRuntime 注入游戏内提示优先读取的共享运行时语言，传 nil 时回到调用方给出的回退语言
//
// SetLanguageRuntime injects the shared runtime language preferred by in-game notices, falling back to the caller's language when nil
func SetLanguageRuntime(runtime *i18n.Runtime) {
	languageRuntime.Store(runtime)
}

// currentMessageLanguage 返回优先采用的运行时语言，未注入运行时状态时返回 fallback
//
// currentMessageLanguage returns the runtime language when one is injected, otherwise the fallback language
func currentMessageLanguage(fallback i18n.Language) i18n.Language {
	if runtime := languageRuntime.Load(); runtime != nil {
		return runtime.Current()
	}
	return fallback
}
