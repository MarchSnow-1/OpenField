// 本文件断言控制台简繁中文、日文与英文文案表的键集、非空条目与格式占位符完全一致，并验证语言归一化与四语渲染
// 测试数据使用 example 通用占位值，键缺失或占位符数量不一致会在此处直接失败
//
// This file asserts that the Simplified Chinese, Traditional Chinese, Japanese, and English console message tables share identical keys, non-empty entries, and format placeholders
// It also verifies language normalization and rendering in the four supported languages using generic example fixtures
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
	t.Parallel()
	zhKeys := make([]string, 0, len(zhHansMessages))
	for key := range zhHansMessages {
		zhKeys = append(zhKeys, key)
	}
	enKeys := make([]string, 0, len(enUSMessages))
	for key := range enUSMessages {
		enKeys = append(enKeys, key)
	}
	hantKeys := make([]string, 0, len(zhHantMessages))
	for key := range zhHantMessages {
		hantKeys = append(hantKeys, key)
	}
	jaKeys := make([]string, 0, len(jaJPMessages))
	for key := range jaJPMessages {
		jaKeys = append(jaKeys, key)
	}
	sort.Strings(zhKeys)
	sort.Strings(enKeys)
	sort.Strings(hantKeys)
	sort.Strings(jaKeys)

	zhSet := make(map[string]bool, len(zhKeys))
	for _, key := range zhKeys {
		zhSet[key] = true
	}
	enSet := make(map[string]bool, len(enKeys))
	for _, key := range enKeys {
		enSet[key] = true
	}
	hantSet := make(map[string]bool, len(hantKeys))
	for _, key := range hantKeys {
		hantSet[key] = true
	}
	jaSet := make(map[string]bool, len(jaKeys))
	for _, key := range jaKeys {
		jaSet[key] = true
	}

	for _, key := range zhKeys {
		if !enSet[key] {
			t.Errorf("key %q exists in Chinese table but not in English table", key)
		}
		if !hantSet[key] {
			t.Errorf("key %q exists in Chinese table but not in Traditional Chinese table", key)
		}
		if !jaSet[key] {
			t.Errorf("key %q exists in Chinese table but not in Japanese table", key)
		}
	}
	for _, key := range enKeys {
		if !zhSet[key] {
			t.Errorf("key %q exists in English table but not in Chinese table", key)
		}
	}
	for _, key := range hantKeys {
		if !zhSet[key] {
			t.Errorf("key %q exists in Traditional Chinese table but not in Chinese table", key)
		}
	}
	for _, key := range jaKeys {
		if !zhSet[key] {
			t.Errorf("key %q exists in Japanese table but not in Chinese table", key)
		}
	}

	for _, key := range zhKeys {
		zh := zhHansMessages[key]
		en, ok := enUSMessages[key]
		if !ok {
			continue
		}
		hant, ok := zhHantMessages[key]
		if !ok {
			continue
		}
		ja, ok := jaJPMessages[key]
		if !ok {
			continue
		}
		if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" || strings.TrimSpace(hant) == "" || strings.TrimSpace(ja) == "" {
			t.Errorf("key %q has an empty entry", key)
		}
		zhVerbs := formatVerbs(zh)
		enVerbs := formatVerbs(en)
		hantVerbs := formatVerbs(hant)
		jaVerbs := formatVerbs(ja)
		zhJoined := strings.Join(zhVerbs, ",")
		if zhJoined != strings.Join(enVerbs, ",") || zhJoined != strings.Join(hantVerbs, ",") || zhJoined != strings.Join(jaVerbs, ",") {
			t.Errorf("key %q placeholder mismatch: zh=%v hant=%v ja=%v en=%v", key, zhVerbs, hantVerbs, jaVerbs, enVerbs)
		}
	}

	t.Logf("aligned entries: zh=%d hant=%d ja=%d en=%d", len(zhHansMessages), len(zhHantMessages), len(jaJPMessages), len(enUSMessages))
}

func TestResolveLanguageFallback(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input string
		want  Language
	}{
		{"", LangEnUS},
		{"example-unsupported", LangEnUS},
		{"zh-Hans", LangZhHans},
		{"ZH", LangZhHans},
		{"zh-Hant", LangZhHant},
		{"ZH-HANT", LangZhHant},
		{"zh-TW", LangEnUS},
		{"zh_TW", LangEnUS},
		{"zh_hant", LangEnUS},
		{"CHT", LangEnUS},
		{"tw", LangEnUS},
		{"ja-JP", LangJaJP},
		{"JA-JP", LangJaJP},
		{" ja-jp ", LangJaJP},
		{"ja", LangEnUS},
		{"jp", LangEnUS},
		{"ja_jp", LangEnUS},
		{"ja_JP", LangEnUS},
		{"japanese", LangEnUS},
		{"jpn", LangEnUS},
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
	for _, value := range []string{"zh-Hans", "zh-Hant", "ja-JP", "en-US"} {
		if !IsSupportedLanguage(value) {
			t.Errorf("IsSupportedLanguage(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "example-unsupported", "bilingual", "both", "dual", "zh-TW", "zh_TW", "zh_hant", "tw", "cht", "ja", "jp", "ja_jp", "ja_JP", "japanese", "jpn"} {
		if IsSupportedLanguage(value) {
			t.Errorf("IsSupportedLanguage(%q) = true, want false", value)
		}
	}
}

func TestRenderLanguageModes(t *testing.T) {
	t.Parallel()
	zh := render(LangZhHans, "unknown_command", "example")
	if !strings.Contains(zh, "未知命令") || strings.Contains(zh, "Unknown command") {
		t.Errorf("zh-Hans render = %q", zh)
	}
	en := render(LangEnUS, "unknown_command", "example")
	if !strings.Contains(en, "Unknown command") || strings.Contains(en, "未知命令") {
		t.Errorf("en-US render = %q", en)
	}
	hant := render(LangZhHant, "unknown_command", "example")
	if !strings.Contains(hant, "未知指令") || strings.Contains(hant, "未知命令") || strings.Contains(hant, "Unknown command") {
		t.Errorf("zh-Hant render = %q", hant)
	}
	ja := render(LangJaJP, "unknown_command", "example")
	if !strings.Contains(ja, "不明なコマンド") || strings.Contains(ja, "未知命令") || strings.Contains(ja, "Unknown command") {
		t.Errorf("ja-JP render = %q", ja)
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
