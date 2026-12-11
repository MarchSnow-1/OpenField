// 本文件验证控制台语言切换通知：监听器只在合法切换后收到归一化语言，写回失败仍触发，传 nil 可取消通知
// 同时验证 Language() 返回当前会话语言，非法参数不会改变语言或触发通知
// 测试沿用内存桩 Target 与 example 通用占位值，不读取配置文件
//
// This file verifies the console language notification: the listener receives the normalized language only after a valid switch, fires even when the save fails, and can be cancelled with nil
// It also verifies that Language() returns the current session language and an unsupported argument neither changes the language nor notifies
// Tests reuse the in-memory Target stub and generic example fixtures without reading a configuration file
package console_test

import (
	"errors"
	"strings"
	"testing"

	"openfield/internal/console"
)

func TestLanguageListenerReceivesNormalizedSwitch(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "zh-Hans")
	if got := c.Language(); got != console.LangZhHans {
		t.Fatalf("initial Language() = %q, want zh-Hans", got)
	}

	var notified []console.Language
	c.SetLanguageListener(func(lang console.Language) {
		notified = append(notified, lang)
	})

	if out, _ := c.Execute("lang zh-Hant"); !strings.Contains(out, "語言已切換為 zh-Hant") {
		t.Fatalf("switch receipt = %q, want the Traditional Chinese receipt", out)
	}
	if out, _ := c.Execute("language ja-JP"); !strings.Contains(out, "言語を ja-JP に切り替えました") {
		t.Fatalf("switch receipt = %q, want the Japanese receipt", out)
	}
	if out, _ := c.Execute("lang en-US"); !strings.Contains(out, "Language switched to en-US") {
		t.Fatalf("switch receipt = %q, want the English receipt", out)
	}
	if out, _ := c.Execute("lang example-unsupported"); !strings.Contains(out, "Unsupported language") {
		t.Fatalf("invalid receipt = %q, want the unsupported hint", out)
	}
	if out, _ := c.Execute("language"); !strings.Contains(out, "en-US") {
		t.Fatalf("current language receipt = %q, want en-US", out)
	}

	want := []console.Language{console.LangZhHant, console.LangJaJP, console.LangEnUS}
	if len(notified) != len(want) {
		t.Fatalf("listener calls = %d, want %d: %v", len(notified), len(want), notified)
	}
	for i := range want {
		if notified[i] != want[i] {
			t.Errorf("listener call %d = %q, want %q", i, notified[i], want[i])
		}
	}
	if got := c.Language(); got != console.LangEnUS {
		t.Errorf("Language() after switch = %q, want en-US", got)
	}
}

func TestLanguageListenerFiresBeforeSaveFailure(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "en-US")
	var notified console.Language
	c.SetLanguageListener(func(lang console.Language) {
		notified = lang
	})
	c.SetLanguageSaver(func(string) error { return errors.New("example save failure") })

	out, quit := c.Execute("lang ja-JP")
	if quit {
		t.Fatal("language switch must not request a quit")
	}
	if !strings.Contains(out, "書き戻しに失敗") || !strings.Contains(out, "example save failure") {
		t.Fatalf("save failure receipt = %q, want the localized warning", out)
	}
	if notified != console.LangJaJP {
		t.Errorf("listener call = %q, want ja-JP even when the save fails", notified)
	}
	if got := c.Language(); got != console.LangJaJP {
		t.Errorf("Language() after failed save = %q, want ja-JP", got)
	}
}

func TestLanguageListenerCancelWithNil(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "en-US")
	calls := 0
	c.SetLanguageListener(func(console.Language) { calls++ })
	c.SetLanguageListener(nil)

	c.Execute("lang zh-Hans")
	if calls != 0 {
		t.Errorf("listener calls after cancel = %d, want 0", calls)
	}
	if got := c.Language(); got != console.LangZhHans {
		t.Errorf("Language() = %q, want zh-Hans even with no listener", got)
	}
}
