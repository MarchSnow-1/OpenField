// 本文件断言控制台中英文案表的键集与格式占位符完全一致，并验证语言归一化与两种语言的渲染
// 测试数据使用 example 通用占位值，键缺失或占位符数量不一致会在此处直接失败
//
// This file asserts that the Chinese and English console message tables share identical keys and format placeholders
// It also verifies language normalization and rendering in the two supported languages using generic example fixtures
// Missing keys or mismatched placeholders fail directly in this test
package console

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

var formatVerbPattern = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)

func formatVerbs(s string) []string {
	return formatVerbPattern.FindAllString(s, -1)
}

func TestI18nMessageKeysAligned(t *testing.T) {
	zhKeys := make([]string, 0, len(zhHansMessages))
	for key := range zhHansMessages {
		zhKeys = append(zhKeys, key)
	}
	enKeys := make([]string, 0, len(enUSMessages))
	for key := range enUSMessages {
		enKeys = append(enKeys, key)
	}
	sort.Strings(zhKeys)
	sort.Strings(enKeys)

	zhSet := make(map[string]bool, len(zhKeys))
	for _, key := range zhKeys {
		zhSet[key] = true
	}
	enSet := make(map[string]bool, len(enKeys))
	for _, key := range enKeys {
		enSet[key] = true
	}

	for _, key := range zhKeys {
		if !enSet[key] {
			t.Errorf("key %q exists in Chinese table but not in English table", key)
		}
	}
	for _, key := range enKeys {
		if !zhSet[key] {
			t.Errorf("key %q exists in English table but not in Chinese table", key)
		}
	}

	for _, key := range zhKeys {
		zh := zhHansMessages[key]
		en, ok := enUSMessages[key]
		if !ok {
			continue
		}
		if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
			t.Errorf("key %q has an empty entry", key)
		}
		zhVerbs := formatVerbs(zh)
		enVerbs := formatVerbs(en)
		if strings.Join(zhVerbs, ",") != strings.Join(enVerbs, ",") {
			t.Errorf("key %q placeholder mismatch: zh=%v en=%v", key, zhVerbs, enVerbs)
		}
	}

	t.Logf("aligned entries: zh=%d en=%d", len(zhHansMessages), len(enUSMessages))
}

func TestResolveLanguageFallback(t *testing.T) {
	cases := []struct {
		input string
		want  Language
	}{
		{"", LangEnUS},
		{"example-unsupported", LangEnUS},
		{"zh-Hans", LangZhHans},
		{"ZH", LangZhHans},
		{"en-US", LangEnUS},
		{"EN", LangEnUS},
		{"bilingual", LangEnUS},
		{"both", LangEnUS},
		{" dual ", LangEnUS},
	}
	for _, tc := range cases {
		if got := ResolveLanguage(tc.input); got != tc.want {
			t.Errorf("ResolveLanguage(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	for _, value := range []string{"zh-Hans", "en-US"} {
		if !IsSupportedLanguage(value) {
			t.Errorf("IsSupportedLanguage(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "example-unsupported", "bilingual", "both", "dual"} {
		if IsSupportedLanguage(value) {
			t.Errorf("IsSupportedLanguage(%q) = true, want false", value)
		}
	}
}

func TestRenderLanguageModes(t *testing.T) {
	zh := render(LangZhHans, "unknown_command", "example")
	if !strings.Contains(zh, "未知命令") || strings.Contains(zh, "Unknown command") {
		t.Errorf("zh-Hans render = %q", zh)
	}
	en := render(LangEnUS, "unknown_command", "example")
	if !strings.Contains(en, "Unknown command") || strings.Contains(en, "未知命令") {
		t.Errorf("en-US render = %q", en)
	}
	fallback := render(ResolveLanguage("bilingual"), "unknown_command", "example")
	if fallback != en {
		t.Errorf("bilingual fallback render = %q, want %q", fallback, en)
	}
	unsupported := render(ResolveLanguage("example-unsupported"), "unknown_command", "example")
	if unsupported != en {
		t.Errorf("unsupported language render = %q, want %q", unsupported, en)
	}
	missing := render(LangEnUS, "example_missing_key")
	if missing != "example_missing_key" {
		t.Errorf("missing key render = %q, want the key itself", missing)
	}
}
