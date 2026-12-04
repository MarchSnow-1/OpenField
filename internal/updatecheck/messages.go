// 本文件维护 updatecheck 自己的少量日志文案，按语言分成两张表，键集一致且只渲染选中的一侧
// 文案只有版本未知提示、新版本提示、检查跳过与比较失败四条，不读取 console 的文案表
// 每条文案都是单语，不再把中文与英文拼在同一行
//
// This file keeps the small set of updatecheck log messages in two language tables with identical keys, rendering only the selected side
// The four messages are the unknown-version prompt, the newer-version line, the skipped-check line, and the compare-failure line, without reading console tables
// Every message is single-language, and no line concatenates Chinese and English
package updatecheck

import (
	"fmt"

	"openfield/internal/i18n"
)

// zhHansMessages 是更新检查全部中文日志的唯一来源
//
// zhHansMessages is the single source of all Chinese update check log messages
var zhHansMessages = map[string]string{
	"unknown_version":  `[updatecheck] 版本未知，请自行检查更新`,
	"update_available": `[updatecheck] 发现新版本：当前 %s，最新 %s`,
	"check_skipped":    `[updatecheck] 检查跳过：%v`,
	"compare_failed":   `[updatecheck] 版本比较失败：%v`,
}

// enUSMessages 是更新检查全部英文日志的唯一来源，键集与 zhHansMessages 一致
//
// enUSMessages is the single source of all English update check log messages, with a key set identical to zhHansMessages
var enUSMessages = map[string]string{
	"unknown_version":  `[updatecheck] version unknown, check for updates manually`,
	"update_available": `[updatecheck] update available: current %s, latest %s`,
	"check_skipped":    `[updatecheck] check skipped: %v`,
	"compare_failed":   `[updatecheck] compare failed: %v`,
}

// render 按语言渲染一条文案，另一侧不参与输出，键缺失时返回键名以便测试暴露漏配
//
// render formats one message for the requested language, ignoring the other side, and returns the key itself when missing so tests can expose the gap
func render(lang i18n.Language, key string, args ...any) string {
	var table map[string]string
	if lang == i18n.LangEnUS {
		table = enUSMessages
	} else {
		table = zhHansMessages
	}
	if format, ok := table[key]; ok {
		return fmt.Sprintf(format, args...)
	}
	return key
}
