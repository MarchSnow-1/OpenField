// 本文件断言 Dispatch 就绪提示在简体、繁体、日文与英文四张表中键集、非空条目与占位符一致
// 同时验证语言取自 console.language、未配置与未支持取值回落到 en-US，以及证书路径按原样插入
// 测试使用 example 通用占位值，不占用任何真实端口
//
// This file asserts that the Dispatch readiness notice tables in Simplified Chinese, Traditional Chinese, Japanese, and English share identical keys, non-empty entries, and placeholders
// It also verifies that the language comes from console.language, unset and unsupported values fall back to en-US, and the certificate path is inserted verbatim
// Tests use generic example fixtures and do not occupy any real port
package dispatch

import (
	"regexp"
	"strings"
	"testing"

	"openfield/internal/config"
	"openfield/internal/i18n"
)

var formatVerbPattern = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)

func formatVerbs(s string) []string {
	return formatVerbPattern.FindAllString(s, -1)
}

func TestDispatchMessagesAligned(t *testing.T) {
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

func TestDispatchLanguageFollowsConfig(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.Console.Language = string(i18n.LangJaJP)
	if got := dispatchLanguage(cfg); got != i18n.LangJaJP {
		t.Errorf("dispatchLanguage = %q, want ja-JP", got)
	}
	cfg.Console.Language = "example-unsupported"
	if got := dispatchLanguage(cfg); got != i18n.LangEnUS {
		t.Errorf("unsupported language = %q, want en-US", got)
	}
	cfg.Console.Language = ""
	if got := dispatchLanguage(cfg); got != i18n.LangEnUS {
		t.Errorf("empty language = %q, want en-US", got)
	}
	if got := dispatchLanguage(nil); got != i18n.LangEnUS {
		t.Errorf("nil config = %q, want en-US", got)
	}
}

func TestDispatchLanguageFollowsRuntimeSwitch(t *testing.T) {
	cfg := config.Default()
	cfg.Console.Language = string(i18n.LangEnUS)
	runtime := i18n.NewRuntime(string(i18n.LangZhHant))
	SetLanguageRuntime(runtime)
	defer SetLanguageRuntime(nil)

	if got := dispatchLanguage(cfg); got != i18n.LangZhHant {
		t.Errorf("runtime language = %q, want zh-Hant over config", got)
	}
	runtime.Set(i18n.LangJaJP)
	if got := dispatchLanguage(cfg); got != i18n.LangJaJP {
		t.Errorf("runtime switch = %q, want ja-JP", got)
	}
	if got := dispatchMessage(dispatchLanguage(cfg), "http_listening", "0.0.0.0:18881"); !strings.Contains(got, "待ち受けています") {
		t.Errorf("http_listening after switch = %q, want Japanese", got)
	}
	SetLanguageRuntime(nil)
	if got := dispatchLanguage(cfg); got != i18n.LangEnUS {
		t.Errorf("nil runtime = %q, want the configured en-US", got)
	}
}

func TestDispatchReadinessMessagesRender(t *testing.T) {
	t.Parallel()
	cases := []struct {
		lang string
		want string
	}{
		{string(i18n.LangZhHans), "正在监听"},
		{string(i18n.LangZhHant), "正在監聽"},
		{string(i18n.LangJaJP), "待ち受けています"},
		{string(i18n.LangEnUS), "listening on"},
	}
	for _, tc := range cases {
		lang := i18n.ResolveLanguage(tc.lang)
		httpLine := dispatchMessage(lang, "http_listening", "0.0.0.0:18881")
		if !strings.Contains(httpLine, tc.want) || !strings.Contains(httpLine, "0.0.0.0:18881") {
			t.Errorf("http_listening in %s = %q, want %q with the address", tc.lang, httpLine, tc.want)
		}
		httpsLine := dispatchMessage(lang, "https_listening", "0.0.0.0:443", "./data/tls/server.crt")
		if !strings.Contains(httpsLine, "0.0.0.0:443") || !strings.Contains(httpsLine, "./data/tls/server.crt") {
			t.Errorf("https_listening in %s = %q, want the address and certificate", tc.lang, httpsLine)
		}
		if strings.Contains(httpLine, "%!") || strings.Contains(httpsLine, "%!") {
			t.Errorf("language %q output = %q / %q, placeholders were not filled", tc.lang, httpLine, httpsLine)
		}
	}
	if missing := dispatchMessage(i18n.LangEnUS, "example_missing_key"); missing != "example_missing_key" {
		t.Errorf("missing key render = %q, want the key itself", missing)
	}
}
