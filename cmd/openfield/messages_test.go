// 本文件断言主服务端启动与退出文案在简体、繁体、日文与英文四张表中键集、非空条目与格式占位符完全一致
// 同时验证启动横幅、协议数据容器版本提示与未知值占位在各语言下的渲染，未知语言回落到 en-US
// 测试使用 example 通用占位值，不依赖真实的协议数据容器
//
// This file asserts that the startup and shutdown tables in Simplified Chinese, Traditional Chinese, Japanese, and English share identical keys, non-empty entries, and format placeholders
// It also verifies the startup banner, protocol data container notices, and unknown-value placeholder in every language, with unsupported values falling back to en-US
// Tests use generic example fixtures and do not depend on a real protocol data container
package main

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"testing"

	"openfield/internal/console"
	"openfield/internal/i18n"
	"openfield/protocoldata"
)

var formatVerbPattern = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)

func formatVerbs(s string) []string {
	return formatVerbPattern.FindAllString(s, -1)
}

func TestStartupMessagesAligned(t *testing.T) {
	t.Parallel()
	tables := map[string]map[string]string{
		"zh-Hans": zhHansMessages,
		"zh-Hant": zhHantMessages,
		"ja-JP":   jaJPMessages,
		"en-US":   enUSMessages,
	}
	base := zhHansMessages
	baseKeys := make([]string, 0, len(base))
	for key := range base {
		baseKeys = append(baseKeys, key)
	}
	sort.Strings(baseKeys)

	for name, table := range tables {
		if len(table) != len(base) {
			t.Fatalf("%s table has %d keys, want %d", name, len(table), len(base))
		}
		for _, key := range baseKeys {
			entry, ok := table[key]
			if !ok {
				t.Fatalf("%s table is missing key %q", name, key)
			}
			if strings.TrimSpace(entry) == "" {
				t.Errorf("%s entry %q is empty", name, key)
			}
			if got, want := strings.Join(formatVerbs(entry), ","), strings.Join(formatVerbs(base[key]), ","); got != want {
				t.Errorf("%s entry %q placeholders = %q, want %q", name, key, got, want)
			}
		}
	}
}

func TestStartupMessagesRenderLanguage(t *testing.T) {
	t.Parallel()
	args := []any{"0.6.2", 1, 2, 3, 4, 5, "example-driver", "example-region", "example-version"}
	cases := []struct {
		lang string
		want string
		deny string
	}{
		{string(i18n.LangZhHans), "正在启动", "starting"},
		{string(i18n.LangZhHant), "正在啟動", "正在启动"},
		{string(i18n.LangJaJP), "を起動しています", "starting"},
		{string(i18n.LangEnUS), "starting", "正在启动"},
	}
	for _, tc := range cases {
		got := startupMessage(i18n.ResolveLanguage(tc.lang), "starting", args...)
		if !strings.Contains(got, tc.want) || !strings.Contains(got, "0.6.2") || !strings.Contains(got, "example-version") {
			t.Errorf("starting in %s = %q, want %q and the version values", tc.lang, got, tc.want)
		}
		if strings.Contains(got, tc.deny) {
			t.Errorf("starting in %s = %q, must not contain %q", tc.lang, got, tc.deny)
		}
		if strings.Contains(got, "%!") || strings.Contains(got, "%s") || strings.Contains(got, "%d") {
			t.Errorf("starting in %s = %q, placeholders were not filled", tc.lang, got)
		}
	}
}

func TestStartupMessagesFallbackToEnglish(t *testing.T) {
	t.Parallel()
	want := startupMessage(i18n.LangEnUS, "shutting_down")
	for _, raw := range []string{"", "   ", "bilingual", "both", "dual", "zh-TW", "ja", "example-unsupported"} {
		if got := startupMessage(i18n.ResolveLanguage(raw), "shutting_down"); got != want {
			t.Errorf("language %q rendered %q, want English %q", raw, got, want)
		}
	}
	if got := startupMessage(i18n.LangEnUS, "example_missing_key"); got != "example_missing_key" {
		t.Errorf("missing key render = %q, want the key itself", got)
	}
}

func TestContainerNoticesUseTargetAndActualVersions(t *testing.T) {
	t.Parallel()
	err := errors.New("example container failure")
	zh := startupMessage(i18n.LangZhHans, "container_unsupported", "1.2.0", protocoldata.ContainerFormat, err)
	for _, fragment := range []string{"1.2.0", protocoldata.ContainerFormat, err.Error()} {
		if !strings.Contains(zh, fragment) {
			t.Errorf("zh container_unsupported = %q, missing %q", zh, fragment)
		}
	}
	en := startupMessage(i18n.LangEnUS, "container_unsupported", "1.2.0", protocoldata.ContainerFormat, err)
	if !strings.Contains(en, "build target") || !strings.Contains(en, protocoldata.ContainerFormat) {
		t.Errorf("en container_unsupported = %q, want the target version", en)
	}
	ja := startupMessage(i18n.LangJaJP, "container_unsupported", "1.2.0", protocoldata.ContainerFormat, err)
	if !strings.Contains(ja, "互換性がありません") {
		t.Errorf("ja container_unsupported = %q, want the compatibility warning", ja)
	}
}

func TestUnknownValuePlaceholderFollowsLanguage(t *testing.T) {
	t.Parallel()
	if got := valueOrUnknown(i18n.LangZhHans, ""); got != "(未知)" {
		t.Errorf("zh-Hans placeholder = %q", got)
	}
	if got := valueOrUnknown(i18n.LangZhHant, ""); got != "(未知)" {
		t.Errorf("zh-Hant placeholder = %q", got)
	}
	if got := valueOrUnknown(i18n.LangJaJP, ""); got != "(不明)" {
		t.Errorf("ja-JP placeholder = %q", got)
	}
	if got := valueOrUnknown(i18n.LangEnUS, ""); got != "(unknown)" {
		t.Errorf("en-US placeholder = %q", got)
	}
	if got := valueOrUnknown(i18n.LangZhHans, "example-version"); got != "example-version" {
		t.Errorf("known value = %q, want the original value", got)
	}
}

func TestConsoleSwitchUpdatesShutdownMessages(t *testing.T) {
	t.Parallel()
	runtime := i18n.NewRuntime(string(i18n.LangEnUS))
	cons := console.NewWithLanguage(nil, string(i18n.LangEnUS))
	cons.SetLanguageListener(runtime.Set)

	if got := startupMessage(runtime.Current(), "shutting_down"); !strings.Contains(got, "shutting down") {
		t.Fatalf("initial shutting_down = %q, want English", got)
	}

	out, quit := cons.Execute("lang zh-Hans")
	if quit {
		t.Fatal("language switch must not request a quit")
	}
	if !strings.Contains(out, "语言已切换为 zh-Hans") {
		t.Fatalf("switch receipt = %q, want the Simplified Chinese receipt", out)
	}
	if cons.Language() != i18n.LangZhHans || runtime.Current() != i18n.LangZhHans {
		t.Fatalf("language after switch = console %q runtime %q, want zh-Hans", cons.Language(), runtime.Current())
	}
	if got := startupMessage(runtime.Current(), "shutting_down"); !strings.Contains(got, "正在关闭服务端") {
		t.Errorf("shutting_down after switch = %q, want Simplified Chinese", got)
	}
	if got := startupMessage(runtime.Current(), "stopped"); !strings.Contains(got, "服务端已停止") {
		t.Errorf("stopped after switch = %q, want Simplified Chinese", got)
	}

	cons.SetLanguageSaver(func(string) error { return errors.New("example save failure") })
	out, _ = cons.Execute("lang ja-JP")
	if !strings.Contains(out, "書き戻しに失敗") || !strings.Contains(out, "example save failure") {
		t.Fatalf("save failure receipt = %q, want the localized warning", out)
	}
	if runtime.Current() != i18n.LangJaJP {
		t.Fatalf("runtime after failed save = %q, want ja-JP", runtime.Current())
	}
	if got := startupMessage(runtime.Current(), "shutting_down"); !strings.Contains(got, "シャットダウンしています") {
		t.Errorf("shutting_down after failed save = %q, want Japanese", got)
	}

	cons.Execute("lang example-unsupported")
	if runtime.Current() != i18n.LangJaJP {
		t.Errorf("runtime after unsupported value = %q, want the unchanged ja-JP", runtime.Current())
	}
	if got := startupMessage(runtime.Current(), "stopped"); !strings.Contains(got, "停止しました") {
		t.Errorf("stopped after unsupported value = %q, want Japanese", got)
	}
}
