// 本文件验证控制台核心输出同时包含中文与英文，涵盖 help、give 列表与发放回执、在线/世界/道具列表、状态与错误提示及启动横幅
// 测试沿用内存桩 Target 与 example 通用占位值，同时校验 uid=、new total= 等机器可解析字段在双语化后保持不变
//
// This file verifies that core console output contains both Chinese and English, covering help, give lists and grant receipts, online/scene/item lists, status and error hints, and the startup banner
// Tests reuse the in-memory Target stub with generic example fixtures and also assert that machine-parseable fields such as uid= and new total= stay unchanged after bilingual formatting
package console_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"openfield/internal/console"
	"openfield/internal/game"
)

func assertBilingual(t *testing.T, name, out, chinese, english string) {
	t.Helper()
	if !strings.Contains(out, chinese) {
		t.Errorf("%s: missing Chinese %q in output %q", name, chinese, out)
	}
	if !strings.Contains(out, english) {
		t.Errorf("%s: missing English %q in output %q", name, english, out)
	}
}

func bilingualFixture() *stubTarget {
	return &stubTarget{
		players: []game.OnlinePlayerInfo{
			{SessionID: 1, PlayerID: 100001, PlayerName: "example", SceneID: 9999, ChannelID: 1, RemoteAddr: "127.0.0.1:50000"},
		},
		bag: make(map[uint32]map[uint32]int64),
		scenes: []game.SceneSummary{
			{ID: 1, SceneName: "ExampleWorld", DisplayName: "ExampleGarden"},
			{ID: 9999, SceneName: "ExampleHub", DisplayName: "ExamplePlaza"},
		},
		items: []game.ItemSummary{
			{ID: 101, Name: "ExampleCoin", Tag: "Currency"},
		},
	}
}

func TestConsoleBilingualHelpAndLists(t *testing.T) {
	c := console.New(bilingualFixture())

	cases := []struct {
		name, line, chinese, english string
	}{
		{"help", "help", "控制台命令", "OpenField Console Commands"},
		{"help give", "help give", "合法参数", "Valid arguments"},
		{"help give item list", "help give", "常用货币与道具", "Common currency and item IDs"},
		{"help tp", "help tp", "部分可传送世界", "Sample teleportable worlds"},
		{"help scenes", "help scenes", "可按关键词筛选", "filter by keyword"},
		{"help items", "help items", "可用分类关键词", "Category keywords"},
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
		{"scenes", "scenes", "世界", "Scenes"},
		{"items", "items", "道具", "Items"},
		{"tps", "tps", "场景同步", "Scene Sync TPS"},
		{"account list", "account list", "已注册账号", "Registered accounts"},
	}

	for _, tc := range cases {
		out, quit := c.Execute(tc.line)
		if quit {
			t.Fatalf("%s: unexpected quit=true", tc.name)
		}
		assertBilingual(t, tc.name, out, tc.chinese, tc.english)
	}
}

func TestConsoleBilingualErrorsAndUsage(t *testing.T) {
	c := console.New(bilingualFixture())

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
		{"debug usage", "debug maybe", "用法", "Usage: debug"},
		{"debug off", "debug off", "报文调试日志已关闭", "Debug packet logging: OFF"},
		{"quit", "quit", "正在关闭", "Shutting down"},
	}

	for _, tc := range cases {
		out, quit := c.Execute(tc.line)
		assertBilingual(t, tc.name, out, tc.chinese, tc.english)
		if tc.name == "quit" && !quit {
			t.Fatal("quit: expected quit=true")
		}
	}
}

func TestConsoleBilingualKeepsMachineFields(t *testing.T) {
	c := console.New(bilingualFixture())

	out, _ := c.Execute("give 100001 101 500")
	for _, want := range []string{"uid=100001", "item 101 x500", "new total=500", "1400 PackNotice"} {
		if !strings.Contains(out, want) {
			t.Errorf("give output missing machine field %q: %q", want, out)
		}
	}

	out, _ = c.Execute("online")
	for _, want := range []string{"uid=100001", "name=example", "world=9999", "ch=1", "addr=127.0.0.1:50000"} {
		if !strings.Contains(out, want) {
			t.Errorf("online output missing machine field %q: %q", want, out)
		}
	}

	out, _ = c.Execute("tps")
	for _, want := range []string{"online=", "channels=", "goroutines=", "heap=", "uptime="} {
		if !strings.Contains(out, want) {
			t.Errorf("tps output missing machine field %q: %q", want, out)
		}
	}

	out, _ = c.Execute("give 100001 all 7")
	if !strings.Contains(out, "2 item kinds x7") {
		t.Errorf("give-all output missing count field: %q", out)
	}
}

func TestConsoleBilingualStartupBanner(t *testing.T) {
	var out bytes.Buffer
	c := console.New(bilingualFixture())
	c.Run(context.Background(), strings.NewReader("help\n"), &out, nil)
	assertBilingual(t, "startup banner", out.String(), "交互式控制台已就绪", "Interactive console ready")
}
