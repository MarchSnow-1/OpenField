// 本文件断言更新检查日志在简体、繁体、日文与英文四张表中键集、非空条目与格式占位符完全一致
// 同时验证未支持语言先回落 en-US、键缺失时返回键名，与检查入口的单语渲染规则保持一致
// 测试只使用 example 通用占位值，不发起任何网络请求
//
// This file asserts that the update check log tables in Simplified Chinese, Traditional Chinese, Japanese, and English share identical keys, non-empty entries, and format placeholders
// It also verifies that unsupported values fall back to en-US and a missing key returns the key itself, matching the single-language rule of the check entry point
// Tests use generic example fixtures only and issue no network requests
package updatecheck

import (
	"regexp"
	"strings"
	"testing"

	"openfield/internal/i18n"
)

var formatVerbPattern = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)

func formatVerbs(s string) []string {
	return formatVerbPattern.FindAllString(s, -1)
}

func TestUpdateCheckMessagesAligned(t *testing.T) {
	t.Parallel()
	tables := map[string]map[string]string{
		"zh-Hans": zhHansMessages,
		"zh-Hant": zhHantMessages,
		"ja-JP":   jaJPMessages,
		"en-US":   enUSMessages,
	}
	for name, table := range tables {
		if len(table) != len(zhHansMessages) {
			t.Fatalf("%s table has %d keys, want %d", name, len(table), len(zhHansMessages))
		}
		for key, base := range zhHansMessages {
			entry, ok := table[key]
			if !ok {
				t.Fatalf("%s table is missing key %q", name, key)
			}
			if strings.TrimSpace(entry) == "" {
				t.Errorf("%s entry %q is empty", name, key)
			}
			if got, want := strings.Join(formatVerbs(entry), ","), strings.Join(formatVerbs(base), ","); got != want {
				t.Errorf("%s entry %q placeholders = %q, want %q", name, key, got, want)
			}
		}
	}
}

func TestUpdateCheckMessageFallbackAndMissingKey(t *testing.T) {
	t.Parallel()
	want := render(i18n.LangEnUS, "update_available", "1.0.0", "1.0.1")
	for _, raw := range []string{"", "bilingual", "both", "dual", "zh-TW", "ja", "example-unsupported"} {
		if got := render(i18n.ResolveLanguage(raw), "update_available", "1.0.0", "1.0.1"); got != want {
			t.Errorf("language %q rendered %q, want English %q", raw, got, want)
		}
	}
	if missing := render(i18n.LangEnUS, "example_missing_key"); missing != "example_missing_key" {
		t.Errorf("missing key render = %q, want the key itself", missing)
	}
}
