// 本文件验证控制台语言选择行为，覆盖配置初始值、运行时切换优先级、缺省回落与未支持取值的安全处理
// 测试沿用内存桩 Target 与 example 通用占位值，同一命令在 zh-Hans、zh-Hant、ja-JP 与 en-US 下分别断言只输出对应语言
//
// This file verifies console language selection behavior, covering the configured initial value, runtime override precedence, empty-value fallback, and safe handling of unsupported values
// Tests reuse the in-memory Target stub with generic example fixtures and assert single-language output under zh-Hans, zh-Hant, ja-JP, and en-US for the same command
package console_test

import (
	"strings"
	"testing"

	"openfield/internal/console"
)

func assertLanguageOutput(t *testing.T, name, out, chinese, english string, wantChinese bool) {
	t.Helper()
	hasChinese := strings.Contains(out, chinese)
	hasEnglish := strings.Contains(out, english)
	if hasChinese != wantChinese || hasEnglish == wantChinese {
		t.Errorf("%s: output %q hasChinese=%v hasEnglish=%v, wantChinese=%v", name, out, hasChinese, hasEnglish, wantChinese)
	}
}

func TestConfiguredLanguageSelectsOutput(t *testing.T) {
	t.Parallel()
	zh := console.NewWithLanguage(languageFixture(), "zh-Hans")
	out, _ := zh.Execute("nope")
	assertLanguageOutput(t, "configured zh-Hans", out, "未知命令", "Unknown command", true)

	en := console.NewWithLanguage(languageFixture(), "en-US")
	out, _ = en.Execute("nope")
	assertLanguageOutput(t, "configured en-US", out, "未知命令", "Unknown command", false)

	hant := console.NewWithLanguage(languageFixture(), "zh-Hant")
	out, _ = hant.Execute("nope")
	if !strings.Contains(out, "未知指令") || strings.Contains(out, "未知命令") || strings.Contains(out, "Unknown command") {
		t.Errorf("configured zh-Hant output = %q", out)
	}

	ja := console.NewWithLanguage(languageFixture(), "ja-JP")
	out, _ = ja.Execute("nope")
	if !strings.Contains(out, "不明なコマンド") || strings.Contains(out, "未知命令") || strings.Contains(out, "未知指令") || strings.Contains(out, "Unknown command") {
		t.Errorf("configured ja-JP output = %q", out)
	}

	alias := console.NewWithLanguage(languageFixture(), "zh_TW")
	out, _ = alias.Execute("nope")
	assertLanguageOutput(t, "zh_TW alias fallback", out, "未知命令", "Unknown command", false)

	jpAlias := console.NewWithLanguage(languageFixture(), "jp")
	out, _ = jpAlias.Execute("nope")
	assertLanguageOutput(t, "jp alias fallback", out, "未知命令", "Unknown command", false)
}

func TestRuntimeLanguageOverridesConfiguredValue(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "en-US")
	out, _ := c.Execute("nope")
	assertLanguageOutput(t, "before switch", out, "未知命令", "Unknown command", false)

	out, quit := c.Execute("language zh-Hans")
	if quit {
		t.Fatal("language: unexpected quit=true")
	}
	assertLanguageOutput(t, "switch receipt", out, "语言已切换为 zh-Hans", "Language switched to zh-Hans", true)

	out, _ = c.Execute("nope")
	assertLanguageOutput(t, "after switch", out, "未知命令", "Unknown command", true)

	out, _ = c.Execute("language")
	if !strings.Contains(out, "zh-Hans") {
		t.Errorf("language query should report current language: %q", out)
	}

	out, _ = c.Execute("language zh-Hant")
	assertTraditionalChineseOutput(t, "switch to zh-Hant", out, "語言已切換為 zh-Hant")

	out, _ = c.Execute("nope")
	assertTraditionalChineseOutput(t, "after zh-Hant switch", out, "未知指令")

	out, _ = c.Execute("language")
	if !strings.Contains(out, "zh-Hant") {
		t.Errorf("language query should report zh-Hant: %q", out)
	}

	out, _ = c.Execute("language ja-JP")
	if !strings.Contains(out, "言語を ja-JP に切り替えました") {
		t.Errorf("switch to ja-JP receipt = %q", out)
	}

	out, _ = c.Execute("nope")
	if !strings.Contains(out, "不明なコマンド") {
		t.Errorf("after ja-JP switch = %q", out)
	}

	out, _ = c.Execute("language")
	if !strings.Contains(out, "ja-JP") {
		t.Errorf("language query should report ja-JP: %q", out)
	}
}

func TestLanguageSwitchAppliesToEveryCommandFamily(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "en-US")
	for _, line := range []string{"help", "give", "tp", "ls scene", "ls char", "ls item", "photo reset nope", "account nope", "online", "tps"} {
		out, _ := c.Execute(line)
		if strings.Contains(out, "用法:") || strings.Contains(out, "无效") || strings.Contains(out, "当前没有在线玩家") {
			t.Errorf("line %q produced Chinese output in en-US mode: %q", line, out)
		}
	}
	c.Execute("language zh-Hans")
	for _, line := range []string{"help", "give", "tp", "ls scene", "ls char", "ls item", "photo reset nope", "account nope", "online", "tps"} {
		out, _ := c.Execute(line)
		if strings.Contains(out, "Usage:") || strings.Contains(out, "Invalid ") || strings.Contains(out, "No players currently online") {
			t.Errorf("line %q produced English output in zh-Hans mode: %q", line, out)
		}
	}

	c.Execute("language zh-Hant")
	for _, line := range []string{"help", "give", "tp", "ls scene", "ls char", "ls item", "photo reset nope", "account nope", "online", "tps"} {
		out, _ := c.Execute(line)
		if strings.Contains(out, "Usage:") || strings.Contains(out, "无效") || strings.Contains(out, "当前") || strings.Contains(out, "在线") || strings.Contains(out, "账号") {
			t.Errorf("line %q produced Simplified Chinese or English output in zh-Hant mode: %q", line, out)
		}
	}

	c.Execute("language ja-JP")
	for _, line := range []string{"help", "give", "tp", "ls scene", "ls char", "ls item", "photo reset nope", "account nope", "online", "tps"} {
		out, _ := c.Execute(line)
		if strings.Contains(out, "Usage:") || strings.Contains(out, "用法:") || strings.Contains(out, "无效") || strings.Contains(out, "無效") || strings.Contains(out, "当前") || strings.Contains(out, "目前") || strings.Contains(out, "在线") || strings.Contains(out, "線上") || strings.Contains(out, "账号") || strings.Contains(out, "帳號") {
			t.Errorf("line %q produced Chinese or English output in ja-JP mode: %q", line, out)
		}
	}
}

func TestEmptyAndUnsupportedLanguageFallback(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "   ", "example-unsupported", "bilingual", "both", "dual"} {
		c := console.NewWithLanguage(languageFixture(), raw)
		out, _ := c.Execute("nope")
		assertLanguageOutput(t, "initial fallback "+raw, out, "未知命令", "Unknown command", false)

		if strings.TrimSpace(raw) != "" {
			out, _ = c.Execute("language " + raw)
			assertLanguageOutput(t, "runtime rejection "+raw, out, "不支持的语言", "Unsupported language", false)
		}

		out, _ = c.Execute("nope")
		assertLanguageOutput(t, "state after rejection "+raw, out, "未知命令", "Unknown command", false)
	}
}

func TestDefaultConstructorUsesEnUS(t *testing.T) {
	t.Parallel()
	c := console.New(languageFixture())
	out, _ := c.Execute("nope")
	assertLanguageOutput(t, "default New", out, "未知命令", "Unknown command", false)
}

func assertTraditionalChineseOutput(t *testing.T, name, out, want string) {
	t.Helper()
	if !strings.Contains(out, want) {
		t.Errorf("%s: output %q does not contain %q", name, out, want)
	}
	if strings.Contains(out, "Unknown command") {
		t.Errorf("%s: output %q unexpectedly contains English", name, out)
	}
}
