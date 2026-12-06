// 本文件验证控制台语言选择行为，覆盖配置初始值、运行时切换优先级、缺省回落与未支持取值的安全处理
// 测试沿用内存桩 Target 与 example 通用占位值，同一命令在 zh-Hans 与 en-US 下分别断言只输出对应语言
//
// This file verifies console language selection behavior, covering the configured initial value, runtime override precedence, empty-value fallback, and safe handling of unsupported values
// Tests reuse the in-memory Target stub with generic example fixtures and assert single-language output under zh-Hans and en-US for the same command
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
	zh := console.NewWithLanguage(languageFixture(), "zh-Hans")
	out, _ := zh.Execute("nope")
	assertLanguageOutput(t, "configured zh-Hans", out, "未知命令", "Unknown command", true)

	en := console.NewWithLanguage(languageFixture(), "en-US")
	out, _ = en.Execute("nope")
	assertLanguageOutput(t, "configured en-US", out, "未知命令", "Unknown command", false)
}

func TestRuntimeLanguageOverridesConfiguredValue(t *testing.T) {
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
}

func TestLanguageSwitchAppliesToEveryCommandFamily(t *testing.T) {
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
}

func TestEmptyAndUnsupportedLanguageFallback(t *testing.T) {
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
	c := console.New(languageFixture())
	out, _ := c.Execute("nope")
	assertLanguageOutput(t, "default New", out, "未知命令", "Unknown command", false)
}
