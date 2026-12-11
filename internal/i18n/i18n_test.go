// 本文件验证轻量语言包的解析语义：简体、繁体、日文与英文的正式值与别名，以及空串、空白、未支持值与旧双语别名回落到 en-US
// 测试使用 example 通用占位，不依赖任何具体模块的文案表
//
// This file verifies the lightweight language package resolution semantics: the official values for Simplified Chinese, Traditional Chinese, Japanese, and English resolve to their languages, while empty, whitespace, unsupported values, and legacy aliases fall back to en-US
// Tests use generic example fixtures and do not depend on any module's message tables
package i18n_test

import (
	"testing"

	"openfield/internal/i18n"
)

func TestResolveLanguage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want i18n.Language
	}{
		{"zh-Hans", i18n.LangZhHans},
		{" zh-hans ", i18n.LangZhHans},
		{"zh", i18n.LangZhHans},
		{"zh-CN", i18n.LangZhHans},
		{"zh-Hant", i18n.LangZhHant},
		{" zh-hant ", i18n.LangZhHant},
		{"ZH-HANT", i18n.LangZhHant},
		{"zh-TW", i18n.LangEnUS},
		{"zh_TW", i18n.LangEnUS},
		{"ZH_hant", i18n.LangEnUS},
		{"zh-HK", i18n.LangEnUS},
		{"tw", i18n.LangEnUS},
		{"cht", i18n.LangEnUS},
		{"traditional", i18n.LangEnUS},
		{"ja-JP", i18n.LangJaJP},
		{" ja-jp ", i18n.LangJaJP},
		{"JA-JP", i18n.LangJaJP},
		{"ja", i18n.LangEnUS},
		{"jp", i18n.LangEnUS},
		{"ja_jp", i18n.LangEnUS},
		{"ja_JP", i18n.LangEnUS},
		{"japanese", i18n.LangEnUS},
		{"jpn", i18n.LangEnUS},
		{"en-US", i18n.LangEnUS},
		{"EN_us", i18n.LangEnUS},
		{"english", i18n.LangEnUS},
		{"", i18n.LangEnUS},
		{"   ", i18n.LangEnUS},
		{"bilingual", i18n.LangEnUS},
		{"both", i18n.LangEnUS},
		{"dual", i18n.LangEnUS},
		{"example", i18n.LangEnUS},
	}
	for _, tc := range cases {
		if got := i18n.ResolveLanguage(tc.raw); got != tc.want {
			t.Errorf("ResolveLanguage(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestIsSupportedLanguage(t *testing.T) {
	t.Parallel()
	if !i18n.IsSupportedLanguage("zh-Hans") || !i18n.IsSupportedLanguage("zh-Hant") || !i18n.IsSupportedLanguage("ja-JP") || !i18n.IsSupportedLanguage("EN-US") {
		t.Error("official language values should be supported")
	}
	for _, raw := range []string{"", "bilingual", "both", "dual", "example", "zh-TW", "zh_TW", "zh_hant", "tw", "cht", "traditional", "ja", "jp", "ja_jp", "ja_JP", "japanese", "jpn"} {
		if i18n.IsSupportedLanguage(raw) {
			t.Errorf("IsSupportedLanguage(%q) = true, want false", raw)
		}
	}
}
