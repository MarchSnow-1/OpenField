// 本文件断言场景同步启动提示在简体、繁体、日文与英文四张表中键集、非空条目与格式占位符完全一致
// 同时验证未支持语言先回落 en-US、键缺失时返回键名，与启动日志的单语渲染规则保持一致
// 测试只使用 example 通用占位值，不构造真实会话或协议数据
//
// This file asserts that the scene-sync startup message tables in Simplified Chinese, Traditional Chinese, Japanese, and English share identical keys, non-empty entries, and format placeholders
// It also verifies that unsupported values fall back to en-US and a missing key returns the key itself, matching the single-language rule of startup logs
// Tests use generic example fixtures only and construct neither real sessions nor protocol data
package game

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

func TestSceneSyncMessagesAligned(t *testing.T) {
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

func TestSceneSyncMessageFallbackAndMissingKey(t *testing.T) {
	t.Parallel()
	want := sceneSyncMessage(i18n.LangEnUS, "scene_sync_cull_enabled", 5, 80, 30)
	for _, raw := range []string{"", "bilingual", "both", "dual", "zh-TW", "ja", "example-unsupported"} {
		if got := sceneSyncMessage(i18n.ResolveLanguage(raw), "scene_sync_cull_enabled", 5, 80, 30); got != want {
			t.Errorf("language %q rendered %q, want English %q", raw, got, want)
		}
	}
	if missing := sceneSyncMessage(i18n.LangEnUS, "example_missing_key"); missing != "example_missing_key" {
		t.Errorf("missing key render = %q, want the key itself", missing)
	}
}
