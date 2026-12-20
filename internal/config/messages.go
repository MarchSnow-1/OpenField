// 本文件维护配置校验错误的简体中文、繁体中文、日文与英文文案，按语言分成四张键集一致的表
// 错误在启动加载配置时输出，语言跟随 console.language，非法取值以错误报告而不静默使用默认值
//
// This file keeps Simplified Chinese, Traditional Chinese, Japanese, and English configuration-validation messages in four tables with identical keys
// Errors are printed while loading configuration at startup, follow console.language, and report invalid values instead of silently using defaults
package config

import (
	"fmt"

	"openfield/internal/i18n"
)

var zhHansMessages = map[string]string{
	"scene_sync_cull_radius_invalid":     `gateway.scene_sync_cull_radius_m 必须为正数，当前为 %d`,
	"scene_sync_cull_max_positive":       `gateway.scene_sync_cull_max_peers 必须为正数，当前为 %d`,
	"scene_sync_cull_max_too_large":      `gateway.scene_sync_cull_max_peers 不能超过 %d，当前为 %d`,
	"resource_fallback_base_url_invalid": `dispatch.resource_fallback_base_url 必须是绝对 HTTP(S) 地址且不含查询串或片段，当前为 %q`,
}

var enUSMessages = map[string]string{
	"scene_sync_cull_radius_invalid":     `gateway.scene_sync_cull_radius_m must be positive, got %d`,
	"scene_sync_cull_max_positive":       `gateway.scene_sync_cull_max_peers must be positive, got %d`,
	"scene_sync_cull_max_too_large":      `gateway.scene_sync_cull_max_peers must be at most %d, got %d`,
	"resource_fallback_base_url_invalid": `dispatch.resource_fallback_base_url must be an absolute HTTP(S) URL without query or fragment, got %q`,
}

var zhHantMessages = map[string]string{
	"scene_sync_cull_radius_invalid":     `gateway.scene_sync_cull_radius_m 必須為正數，目前為 %d`,
	"scene_sync_cull_max_positive":       `gateway.scene_sync_cull_max_peers 必須為正數，目前為 %d`,
	"scene_sync_cull_max_too_large":      `gateway.scene_sync_cull_max_peers 不能超過 %d，目前為 %d`,
	"resource_fallback_base_url_invalid": `dispatch.resource_fallback_base_url 必須是絕對 HTTP(S) 網址且不含查詢字串或片段，目前為 %q`,
}

var jaJPMessages = map[string]string{
	"scene_sync_cull_radius_invalid":     `gateway.scene_sync_cull_radius_m は正の値である必要があります（現在 %d）`,
	"scene_sync_cull_max_positive":       `gateway.scene_sync_cull_max_peers は正の値である必要があります（現在 %d）`,
	"scene_sync_cull_max_too_large":      `gateway.scene_sync_cull_max_peers は %d 以下である必要があります（現在 %d）`,
	"resource_fallback_base_url_invalid": `dispatch.resource_fallback_base_url はクエリ文字列やフラグメントを含まない絶対 HTTP(S) URL である必要があります（現在 %q）`,
}

// renderMessage 按语言渲染一条配置错误，另一侧不参与输出，键缺失时返回键名便于测试发现漏配
//
// renderMessage renders one configuration error for the requested language, ignoring the other side and returning the key when missing so tests expose a gap
func renderMessage(lang i18n.Language, key string, args ...any) string {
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

func (c *Config) message(key string, args ...any) error {
	lang := i18n.LangEnUS
	if c != nil {
		lang = i18n.ResolveLanguage(c.Console.Language)
	}
	return fmt.Errorf("%s", renderMessage(lang, key, args...))
}
