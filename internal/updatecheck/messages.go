// 本文件维护 updatecheck 自己的少量日志文案，按语言分成四张表，键集一致且只渲染选中的一侧
// 文案只有版本未知提示、新版本提示、检查跳过与比较失败四条，不读取 console 的文案表
// 每条文案都是单语，不把不同语言拼在同一行
//
// This file keeps the small set of updatecheck log messages in four language tables with identical keys, rendering only the selected side
// The four messages are the unknown-version prompt, the newer-version line, the skipped-check line, and the compare-failure line, without reading console tables
// Every message is single-language, and no line concatenates different languages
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

// zhHantMessages 是更新检查全部繁体中文日志的唯一来源，键集与 zhHansMessages 一致
//
// zhHantMessages is the single source of all Traditional Chinese update check log messages, with a key set identical to zhHansMessages
var zhHantMessages = map[string]string{
	"unknown_version":  `[updatecheck] 版本未知，請自行檢查更新`,
	"update_available": `[updatecheck] 發現新版本：目前 %s，最新 %s`,
	"check_skipped":    `[updatecheck] 檢查略過：%v`,
	"compare_failed":   `[updatecheck] 版本比較失敗：%v`,
}

// jaJPMessages 是更新检查全部日语日志的唯一来源，键集与 zhHansMessages 一致
//
// jaJPMessages is the single source of all Japanese update check log messages, with a key set identical to zhHansMessages
var jaJPMessages = map[string]string{
	"unknown_version":  `[updatecheck] バージョンが不明なため、手動で更新を確認してください`,
	"update_available": `[updatecheck] 新しいバージョンがあります：現在 %s、最新 %s`,
	"check_skipped":    `[updatecheck] チェックをスキップしました：%v`,
	"compare_failed":   `[updatecheck] バージョン比較に失敗しました：%v`,
}

// render 按语言渲染一条文案，另一侧不参与输出，键缺失时返回键名以便测试暴露漏配
//
// render formats one message for the requested language, ignoring the other side, and returns the key itself when missing so tests can expose the gap
func render(lang i18n.Language, key string, args ...any) string {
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
