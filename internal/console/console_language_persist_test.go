// 本文件验证 language 命令通过回调写回配置文件的行为
// 用例覆盖成功回执、回调收到的归一化语言、写回失败后的会话语言与对应语言的警告
// 测试使用 example 通用占位错误与内存桩 Target，不触碰真实配置文件
//
// This file verifies that the language command writes back through the configured callback
// Cases cover the success receipt, the normalized language received by the callback, and the session language and warning in the selected language after a save failure
// Tests use a generic example error and the in-memory Target stub without touching a real configuration file
package console_test

import (
	"errors"
	"strings"
	"testing"

	"openfield/internal/console"
)

func TestLanguageSwitchInvokesSaverWithNormalizedValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		initial     string
		target      string
		wantReceipt string
		wantSaved   string
		wantCommand string
	}{
		{"switch to zh-Hans", "en-US", "zh-Hans", "语言已切换为 zh-Hans", "已写回配置文件", "未知命令"},
		{"switch to zh-Hant", "en-US", "zh-Hant", "語言已切換為 zh-Hant", "已寫回設定檔", "未知指令"},
		{"switch to ja-JP", "en-US", "ja-JP", "言語を ja-JP に切り替え", "設定ファイルへ書き戻しました", "不明なコマンド"},
		{"switch to en-US", "zh-Hans", "en-US", "Language switched to en-US", "saved to the config file", "Unknown command"},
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
			if !strings.Contains(out, tc.wantReceipt) {
				t.Errorf("switch receipt missing success text: %q", out)
			}
			if !strings.Contains(out, "配置") && !strings.Contains(out, "設定檔") && !strings.Contains(out, "設定ファイル") && !strings.Contains(out, "config file") {
				t.Errorf("switch receipt does not mention the config file: %q", out)
			}
			if !strings.Contains(out, tc.wantSaved) {
				t.Errorf("switch receipt missing saved text %q: %q", tc.wantSaved, out)
			}

			out, _ = c.Execute("nope")
			if !strings.Contains(out, tc.wantCommand) {
				t.Errorf("language after save = %q, want %q", out, tc.wantCommand)
			}
		})
	}
}

func TestLanguageSaveFailureKeepsSessionLanguage(t *testing.T) {
	t.Parallel()
	saveErr := errors.New("example save failure")
	cases := []struct {
		name        string
		initial     string
		target      string
		wantWarning string
		wantCommand string
	}{
		{"display warning in zh-Hans", "en-US", "zh-Hans", "写回配置文件失败", "未知命令"},
		{"display warning in zh-Hant", "en-US", "zh-Hant", "寫回設定檔失敗", "未知指令"},
		{"display warning in ja-JP", "en-US", "ja-JP", "設定ファイルへの書き戻しに失敗しました", "不明なコマンド"},
		{"display warning in en-US", "zh-Hans", "en-US", "saving to the config file failed", "Unknown command"},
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
			if !strings.Contains(out, tc.wantWarning) {
				t.Errorf("failure warning missing %q: %q", tc.wantWarning, out)
			}
			if !strings.Contains(out, tc.target) {
				t.Errorf("failure output missing the new language %q: %q", tc.target, out)
			}

			out, _ = c.Execute("nope")
			if !strings.Contains(out, tc.wantCommand) {
				t.Errorf("language after failed save = %q, want %q", out, tc.wantCommand)
			}
		})
	}
}
