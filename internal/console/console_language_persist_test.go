// 本文件验证 language 命令通过回调写回配置文件的行为
// 用例覆盖成功回执、回调收到的归一化语言、写回失败后的会话语言与双语警告
// 测试使用 example 通用占位错误与内存桩 Target，不触碰真实配置文件
//
// This file verifies that the language command writes back through the configured callback
// Cases cover the success receipt, the normalized language received by the callback, and the session language and bilingual warning after a save failure
// Tests use a generic example error and the in-memory Target stub without touching a real configuration file
package console_test

import (
	"errors"
	"strings"
	"testing"

	"openfield/internal/console"
)

func TestLanguageSwitchInvokesSaverWithNormalizedValue(t *testing.T) {
	cases := []struct {
		name      string
		initial   string
		target    string
		receiptZh string
		receiptEn string
		wantZh    bool
	}{
		{"switch to zh-Hans", "en-US", "zh-Hans", "语言已切换为 zh-Hans", "Language switched to zh-Hans", true},
		{"switch to en-US", "zh-Hans", "en-US", "语言已切换为 en-US", "Language switched to en-US", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := console.NewWithLanguage(languageFixture(), tc.initial)
			var saved []string
			c.SetLanguageSaver(func(language string) error {
				saved = append(saved, language)
				return nil
			})
			out, quit := c.Execute("language " + tc.target)
			if quit {
				t.Fatal("language: unexpected quit=true")
			}
			if len(saved) != 1 || saved[0] != tc.target {
				t.Fatalf("saver received %v, want [%s]", saved, tc.target)
			}
			if !strings.Contains(out, tc.receiptZh) && !strings.Contains(out, tc.receiptEn) {
				t.Errorf("switch receipt missing success text: %q", out)
			}
			if !strings.Contains(out, "配置") && !strings.Contains(out, "config file") {
				t.Errorf("switch receipt does not mention the config file: %q", out)
			}
			assertLanguageOutput(t, "success receipt", out, "已写回配置文件", "saved to the config file", tc.wantZh)

			out, _ = c.Execute("nope")
			assertLanguageOutput(t, "language after save", out, "未知命令", "Unknown command", tc.wantZh)
		})
	}
}

func TestLanguageSaveFailureKeepsSessionLanguage(t *testing.T) {
	saveErr := errors.New("example save failure")
	cases := []struct {
		name    string
		initial string
		target  string
		wantZh  bool
	}{
		{"display warning in zh-Hans", "en-US", "zh-Hans", true},
		{"display warning in en-US", "zh-Hans", "en-US", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := console.NewWithLanguage(languageFixture(), tc.initial)
			c.SetLanguageSaver(func(string) error {
				return saveErr
			})
			out, quit := c.Execute("language " + tc.target)
			if quit {
				t.Fatal("language: unexpected quit=true")
			}
			if !strings.Contains(out, saveErr.Error()) {
				t.Errorf("failure output lost the cause: %q", out)
			}
			assertLanguageOutput(t, "failure warning", out, "写回配置文件失败", "saving to the config file failed", tc.wantZh)
			if !strings.Contains(out, tc.target) {
				t.Errorf("failure output missing the new language %q: %q", tc.target, out)
			}

			out, _ = c.Execute("nope")
			assertLanguageOutput(t, "language after failed save", out, "未知命令", "Unknown command", tc.wantZh)
		})
	}
}
