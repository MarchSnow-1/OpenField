// 本文件断言 TCP 就绪提示在简体、繁体、日文与英文四张表中键集、非空条目与占位符一致
// 同时验证 SetLanguage 选择渲染语言、未支持取值回落到 en-US，以及标签与监听地址按原样插入
// 测试使用 example 通用占位值，不监听任何真实端口
//
// This file asserts that the TCP readiness notice tables in Simplified Chinese, Traditional Chinese, Japanese, and English share identical keys, non-empty entries, and placeholders
// It also verifies that SetLanguage selects the rendering language, unsupported values fall back to en-US, and the tag and address are inserted verbatim
// Tests use generic example fixtures and do not listen on any real port
package netx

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

func TestReadinessMessagesAligned(t *testing.T) {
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

func TestSetLanguageRuntimeControlsReadinessMessage(t *testing.T) {
	runtime := i18n.NewRuntime("en-US")
	SetLanguageRuntime(runtime)
	defer SetLanguageRuntime(nil)

	cases := []struct {
		raw  string
		want string
	}{
		{"zh-Hans", "正在监听"},
		{"zh-Hant", "正在監聽"},
		{"ja-JP", "待ち受けています"},
		{"en-US", "listening on"},
		{"example-unsupported", "listening on"},
	}
	for _, tc := range cases {
		runtime.Set(i18n.ResolveLanguage(tc.raw))
		got := readyListeningMessage("game-tcp", "127.0.0.1:11001")
		if !strings.Contains(got, tc.want) {
			t.Errorf("language %q message = %q, want %q", tc.raw, got, tc.want)
		}
		if !strings.Contains(got, "game-tcp") || !strings.Contains(got, "127.0.0.1:11001") {
			t.Errorf("language %q message = %q, want tag and address", tc.raw, got)
		}
		if strings.Contains(got, "%!") || strings.Contains(got, "%s") {
			t.Errorf("language %q message = %q, placeholders were not filled", tc.raw, got)
		}
	}

	runtime.Set(i18n.LangZhHant)
	if got := readyListeningMessage("log-tcp", "127.0.0.1:21001"); !strings.Contains(got, "正在監聽") {
		t.Errorf("runtime switch to zh-Hant = %q, want Traditional Chinese", got)
	}

	SetLanguageRuntime(nil)
	if got := readyListeningMessage("game-tcp", "127.0.0.1:11001"); !strings.Contains(got, "listening on") {
		t.Errorf("nil runtime = %q, want the en-US fallback", got)
	}
	if missing := readinessMessage(i18n.LangEnUS, "example_missing_key"); missing != "example_missing_key" {
		t.Errorf("missing key render = %q, want the key itself", missing)
	}
}
