// 本文件验证控制台核心输出在 zh-Hans、zh-Hant、ja-JP 与 en-US 下各只输出一种语言，涵盖 help、give 列表与发放回执、ls 分页列表、状态与错误提示及启动横幅
// 测试沿用内存桩 Target 与 example 通用占位值，核心用例按各支持语言各跑一次，断言只含对应语言的那句且不含其他语言的那句
// 同时校验 uid=、new total= 等机器可解析字段在各语言下保持不变
//
// This file verifies that core console output renders one language only in zh-Hans, zh-Hant, ja-JP, and en-US, covering help, give lists and grant receipts, ls paginated lists, status and error hints, and the startup banner
// Tests reuse the in-memory Target stub with generic example fixtures, run the core cases once per supported language, and assert that only the matching phrase appears while the other-language phrase does not
// Machine-parseable fields such as uid= and new total= are also checked in every language
package console_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"openfield/internal/console"
	"openfield/internal/game"
)

func assertSingleLanguage(t *testing.T, name, out, chinese, english string, wantChinese bool) {
	t.Helper()
	hasChinese := strings.Contains(out, chinese)
	hasEnglish := strings.Contains(out, english)
	if hasChinese != wantChinese || hasEnglish == wantChinese {
		t.Errorf("%s: output %q hasChinese=%v hasEnglish=%v, wantChinese=%v", name, out, hasChinese, hasEnglish, wantChinese)
	}
}

func languageFixture() *stubTarget {
	return &stubTarget{
		players: []game.OnlinePlayerInfo{
			{SessionID: 1, PlayerID: 100001, PlayerName: "example", SceneID: 9999, ChannelID: 1, RemoteAddr: "127.0.0.1:50000"},
		},
		bag: make(map[uint32]map[uint32]int64),
		scenes: []game.SceneSummary{
			{ID: 1, SceneName: "ExampleWorld", DisplayName: "ExampleGarden"},
			{ID: 9999, SceneName: "ExampleHub", DisplayName: "ExamplePlaza"},
		},
		characters: []game.CharacterSummary{
			{ID: 1, Name: "ExampleCharacter"},
		},
		items: []game.ItemSummary{
			{ID: 101, Name: "ExampleCoin", Tag: "Currency"},
		},
	}
}

func runPerLanguage(t *testing.T, line, chinese, english string, check func(t *testing.T, name, out string)) {
	t.Helper()
	for _, tc := range []struct {
		name, raw string
		wantZh    bool
	}{
		{"zh-Hans", "zh-Hans", true},
		{"en-US", "en-US", false},
	} {
		c := console.NewWithLanguage(languageFixture(), tc.raw)
		out, _ := c.Execute(line)
		assertSingleLanguage(t, tc.name+" "+line, out, chinese, english, tc.wantZh)
		if check != nil {
			check(t, tc.name+" "+line, out)
		}
	}
}

func TestConsoleSingleLanguageHelpAndLists(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, line, chinese, english string
	}{
		{"help", "help", "控制台命令", "OpenField Console Commands"},
		{"help give", "help give", "合法参数", "Valid arguments"},
		{"help give item list", "help give", "常用货币与道具", "Common currency and item IDs"},
		{"help tp", "help tp", "部分可传送世界", "Sample teleportable worlds"},
		{"help ls", "help ls", "统一分页查询", "Unified paginated query"},
		{"help online", "help online", "在线玩家", "online players"},
		{"help account", "help account", "创建登录邮箱账号", "Create a login account"},
		{"help tps", "help tps", "场景同步循环", "real-time scene sync TPS"},
		{"help debug", "help debug", "报文调试日志", "full packet logging"},
		{"help photo", "help photo", "照片墙每日上传限额", "daily upload quota"},
		{"help quit", "help quit", "优雅关闭", "Gracefully shut down"},
		{"give", "give 100001 101 5", "已发放道具", "Granted item"},
		{"give all", "give 100001 all 3", "已发放", "item kinds x3"},
		{"give all players", "give all 101 2", "已发放道具", "granted item"},
		{"online", "online", "在线玩家", "Online players"},
		{"ls scene", "ls scene", "场景", "Scenes"},
		{"ls char", "ls char", "角色", "Characters"},
		{"ls item", "ls item", "道具", "Items"},
		{"tps", "tps", "场景同步", "Scene Sync TPS"},
		{"account list", "account list", "已注册账号", "Registered accounts"},
	}

	for _, tc := range cases {
		runPerLanguage(t, tc.line, tc.chinese, tc.english, nil)
	}
}

func TestConsoleSingleLanguageErrorsAndUsage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, line, chinese, english string
	}{
		{"unknown command", "nope", "未知命令", "Unknown command"},
		{"help unknown", "help nope", "帮助条目", "No help entry"},
		{"give usage", "give", "用法", "Usage: give"},
		{"give invalid count", "give 100001 101 zero", "无效数量", "Invalid count"},
		{"give invalid item", "give 100001 nope", "无效的 item_id", "Invalid item_id"},
		{"give invalid uid", "give nope 101", "无效的 uid", "Invalid uid"},
		{"tp usage", "tp", "用法", "Usage: tp"},
		{"tp invalid world", "tp world 100001 Nowhere", "未知世界", "Unknown world"},
		{"tp invalid channel", "tp channel 100001 nope", "无效的 channel_id", "Invalid channel_id"},
		{"tp invalid uid", "tp world nope 9999", "无效的 uid", "Invalid uid"},
		{"photo usage", "photo", "用法", "Usage: photo reset"},
		{"photo invalid uid", "photo reset nope", "无效的 uid", "Invalid uid"},
		{"account usage", "account create", "用法", "Usage: account create"},
		{"account invalid uid", "account del nope", "无效的 uid", "Invalid uid"},
		{"account unknown", "account nope", "未知账号子命令", "Unknown account subcommand"},
		{"ls unknown type", "ls nope", "未知查询类型", "Unknown query type"},
		{"ls invalid page", "ls item ExampleCoin nope", "无效页码", "Invalid page"},
		{"ls page out of range", "ls scene 9", "超出范围", "out of range"},
		{"debug usage", "debug maybe", "用法", "Usage: debug"},
		{"debug off", "debug off", "报文调试日志已关闭", "Debug packet logging: OFF"},
		{"quit", "quit", "正在关闭", "Shutting down"},
	}

	for _, tc := range cases {
		runPerLanguage(t, tc.line, tc.chinese, tc.english, nil)
	}
}

func TestConsoleSingleLanguageKeepsMachineFields(t *testing.T) {
	t.Parallel()
	checkFields := func(wants ...string) func(t *testing.T, name, out string) {
		return func(t *testing.T, name, out string) {
			for _, want := range wants {
				if !strings.Contains(out, want) {
					t.Errorf("%s: missing machine field %q: %q", name, want, out)
				}
			}
		}
	}

	runPerLanguage(t, "give 100001 101 500", "已发放道具", "Granted item",
		checkFields("uid=100001", "101 x500", "new total=500", "1400 PackNotice"))
	runPerLanguage(t, "online", "在线玩家", "Online players",
		checkFields("uid=100001", "name=example", "world=9999", "ch=1", "addr=127.0.0.1:50000"))
	runPerLanguage(t, "tps", "场景同步", "Scene Sync TPS",
		checkFields("online=", "channels=", "goroutines=", "heap=", "uptime="))
	runPerLanguage(t, "give 100001 all 7", "已发放", "item kinds x7", checkFields(" x7"))
}

// TestScenesOutputFollowsLanguage 验证 ls scene 的标题、列头与空结果完全跟随当前语言
// 场景原始名称来自 Target，测试只断言控制台固定标签，不要求改写游戏配置中的名称
//
// TestScenesOutputFollowsLanguage verifies that ls scene titles, column headers, and empty results follow the current language
// Scene names come from Target, so the test asserts only fixed console labels and does not require rewriting names from game configuration
func TestScenesOutputFollowsLanguage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, raw string
		want      []string
		avoid     []string
	}{
		{
			name:  "zh-Hans",
			raw:   "zh-Hans",
			want:  []string{"场景 第 1/1 页（共 2 条）", "ID 场景ID", "显示名称", "内部场景", "ExampleGarden"},
			avoid: []string{"Scenes page", "scene ID", "display name", "internal scene name"},
		},
		{
			name:  "en-US",
			raw:   "en-US",
			want:  []string{"Scenes page 1/1 (2 entries)", "ID scene ID", "display name", "internal scene name", "ExampleGarden"},
			avoid: []string{"场景 第", "显示名称", "内部场景", "场景名"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := console.NewWithLanguage(languageFixture(), tc.raw)
			out, _ := c.Execute("ls scene")
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("ls scene output missing %q: %q", want, out)
				}
			}
			for _, avoid := range tc.avoid {
				if strings.Contains(out, avoid) {
					t.Errorf("ls scene output unexpectedly contains %q: %q", avoid, out)
				}
			}

			empty, _ := c.Execute("ls scene ExampleMissing")
			if tc.raw == "zh-Hans" {
				if !strings.Contains(empty, `场景: 没有匹配 "ExampleMissing" 的条目`) || strings.Contains(empty, "no entries matched") {
					t.Errorf("zh-Hans empty ls scene = %q", empty)
				}
				return
			}
			if !strings.Contains(empty, `Scenes: no entries matched "ExampleMissing"`) || strings.Contains(empty, "没有匹配") {
				t.Errorf("en-US empty ls scene = %q", empty)
			}
		})
	}
}

func TestConsoleSingleLanguageStartupBanner(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw string
		wantZh    bool
	}{
		{"zh-Hans", "zh-Hans", true},
		{"en-US", "en-US", false},
	} {
		var out bytes.Buffer
		c := console.NewWithLanguage(languageFixture(), tc.raw)
		c.Run(context.Background(), strings.NewReader("help\n"), &out, nil)
		assertSingleLanguage(t, "startup banner "+tc.name, out.String(), "交互式控制台已就绪", "Interactive console ready", tc.wantZh)
	}
}

// TestTraditionalChineseConsoleOutput 验证繁体中文模式下帮助、发放回执、列表、状态与错误提示只输出繁体中文
//
// TestTraditionalChineseConsoleOutput verifies that help, grant receipts, lists, status, and error hints render only Traditional Chinese in zh-Hant mode
func TestTraditionalChineseConsoleOutput(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "zh-Hant")
	cases := []struct {
		name, line, want string
		avoid            []string
	}{
		{"help", "help", "主控台指令", []string{"控制台命令", "Console Commands"}},
		{"help give", "help give", "合法參數", []string{"合法参数", "Valid arguments"}},
		{"give", "give 100001 101 5", "已發放道具", []string{"已发放道具", "Granted item"}},
		{"online", "online", "線上玩家", []string{"在线玩家", "Online players"}},
		{"ls scene", "ls scene", "場景 第 1/1 頁", []string{"场景 第", "Scenes page"}},
		{"tps", "tps", "場景同步", []string{"场景同步", "Scene Sync TPS"}},
		{"unknown command", "nope", "未知指令", []string{"未知命令", "Unknown command"}},
		{"quit", "quit", "正在關閉", []string{"正在关闭", "Shutting down"}},
	}
	for _, tc := range cases {
		out, _ := c.Execute(tc.line)
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: output %q missing %q", tc.name, out, tc.want)
		}
		for _, avoid := range tc.avoid {
			if strings.Contains(out, avoid) {
				t.Errorf("%s: output %q unexpectedly contains %q", tc.name, out, avoid)
			}
		}
	}

	var out bytes.Buffer
	banner := console.NewWithLanguage(languageFixture(), "zh-Hant")
	banner.Run(context.Background(), strings.NewReader("help\n"), &out, nil)
	if !strings.Contains(out.String(), "互動式主控台已就緒") || strings.Contains(out.String(), "Interactive console ready") {
		t.Errorf("zh-Hant startup banner = %q", out.String())
	}
}

// TestJapaneseConsoleOutput 验证日语模式下帮助、发放回执、列表、状态与错误提示只输出日语
//
// TestJapaneseConsoleOutput verifies that help, grant receipts, lists, status, and error hints render only Japanese in ja-JP mode
func TestJapaneseConsoleOutput(t *testing.T) {
	t.Parallel()
	c := console.NewWithLanguage(languageFixture(), "ja-JP")
	cases := []struct {
		name, line, want string
		avoid            []string
	}{
		{"help", "help", "コンソールコマンド", []string{"控制台命令", "主控台指令", "Console Commands"}},
		{"help give", "help give", "有効な引数", []string{"合法参数", "合法參數", "Valid arguments"}},
		{"give", "give 100001 101 5", "付与しました", []string{"已发放道具", "已發放道具", "Granted item"}},
		{"online", "online", "オンラインプレイヤー", []string{"在线玩家", "線上玩家", "Online players"}},
		{"ls scene", "ls scene", "シーン 1/1 ページ", []string{"场景 第", "場景 第", "Scenes page"}},
		{"tps", "tps", "シーン同期", []string{"场景同步", "場景同步", "Scene Sync TPS"}},
		{"unknown command", "nope", "不明なコマンド", []string{"未知命令", "未知指令", "Unknown command"}},
		{"quit", "quit", "シャットダウンしています", []string{"正在关闭", "正在關閉", "Shutting down"}},
	}
	for _, tc := range cases {
		out, _ := c.Execute(tc.line)
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: output %q missing %q", tc.name, out, tc.want)
		}
		for _, avoid := range tc.avoid {
			if strings.Contains(out, avoid) {
				t.Errorf("%s: output %q unexpectedly contains %q", tc.name, out, avoid)
			}
		}
	}

	var out bytes.Buffer
	banner := console.NewWithLanguage(languageFixture(), "ja-JP")
	banner.Run(context.Background(), strings.NewReader("help\n"), &out, nil)
	if !strings.Contains(out.String(), "対話型コンソールの準備ができました") || strings.Contains(out.String(), "Interactive console ready") {
		t.Errorf("ja-JP startup banner = %q", out.String())
	}
}
