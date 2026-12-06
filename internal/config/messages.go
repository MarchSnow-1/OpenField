// 本文件维护配置校验错误的中英文文案，按语言分成两张键集一致的表
// 错误在启动加载配置时输出，语言跟随 console.language，非法取值不会静默回落到默认值
//
// This file keeps Chinese and English configuration-validation messages in two tables with identical keys
// Errors are printed while loading configuration at startup, follow console.language, and never silently fall back to defaults
package config

import (
	"fmt"

	"openfield/internal/i18n"
)

var zhHansMessages = map[string]string{
	"scene_sync_cull_radius_invalid": `gateway.scene_sync_cull_radius_m 必须为正数，当前为 %d`,
	"scene_sync_cull_max_positive":   `gateway.scene_sync_cull_max_peers 必须为正数，当前为 %d`,
	"scene_sync_cull_max_too_large":  `gateway.scene_sync_cull_max_peers 不能超过 %d，当前为 %d`,
}

var enUSMessages = map[string]string{
	"scene_sync_cull_radius_invalid": `gateway.scene_sync_cull_radius_m must be positive, got %d`,
	"scene_sync_cull_max_positive":   `gateway.scene_sync_cull_max_peers must be positive, got %d`,
	"scene_sync_cull_max_too_large":  `gateway.scene_sync_cull_max_peers must be at most %d, got %d`,
}

// renderMessage 按语言渲染一条配置错误，另一侧不参与输出，键缺失时返回键名便于测试发现漏配
//
// renderMessage renders one configuration error for the requested language, ignoring the other side and returning the key when missing so tests expose a gap
func renderMessage(lang i18n.Language, key string, args ...any) string {
	table := zhHansMessages
	if lang == i18n.LangEnUS {
		table = enUSMessages
	}
	if format, ok := table[key]; ok {
		return fmt.Sprintf(format, args...)
	}
	return key
}

// message 按当前配置的控制台语言渲染一条配置错误
//
// message renders one configuration error using the console language in the current configuration
func (c *Config) message(key string, args ...any) error {
	lang := i18n.LangEnUS
	if c != nil {
		lang = i18n.ResolveLanguage(c.Console.Language)
	}
	return fmt.Errorf("%s", renderMessage(lang, key, args...))
}
