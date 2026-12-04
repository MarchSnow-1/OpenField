// 本文件验证轻量语言包的解析语义：空串、空白、未支持值与旧双语别名回落到 en-US
// 测试使用 example 通用占位，不依赖任何具体模块的文案表
//
// This file verifies the lightweight language package resolution semantics: empty, whitespace, unsupported values, and legacy bilingual aliases fall back to en-US
// Tests use generic example fixtures and do not depend on any module's message tables
package i18n_test

import (
	"testing"

	"openfield/internal/i18n"
)

func TestResolveLanguage(t *testing.T) {
	cases := []struct {
		raw  string
		want i18n.Language
	}{
		{"zh-Hans", i18n.LangZhHans},
		{" zh-hans ", i18n.LangZhHans},
		{"zh", i18n.LangZhHans},
		{"zh-CN", i18n.LangZhHans},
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
	if !i18n.IsSupportedLanguage("zh-Hans") || !i18n.IsSupportedLanguage("EN-US") {
		t.Error("official language values should be supported")
	}
	for _, raw := range []string{"", "bilingual", "both", "dual", "example"} {
		if i18n.IsSupportedLanguage(raw) {
			t.Errorf("IsSupportedLanguage(%q) = true, want false", raw)
		}
	}
}
