// 本文件验证控制台 mute/unmute 的参数校验、时长默认值、目标调用与补全候选
// 测试使用内存桩 Target 与 example 占位值，不依赖真实存储或网络
//
// This file tests console mute/unmute argument validation, default duration, target delegation, and completion candidates
// Tests use the in-memory Target stub and example placeholders without real storage or networking
package console_test

import (
	"strings"
	"testing"
	"time"

	"openfield/internal/console"
	"openfield/internal/game"
)

func TestConsoleMuteAndUnmute(t *testing.T) {
	t.Parallel()
	target := &stubTarget{muteRecord: game.MuteRecord{UntilUnix: time.Now().Add(time.Hour).Unix()}}
	c := console.New(target)
	out, quit := c.Execute("mute 100001")
	if quit || !strings.Contains(out, "uid=100001") {
		t.Fatalf("unexpected default mute output: %q quit=%v", out, quit)
	}
	if len(target.muteCalls) != 1 || target.muteCalls[0].duration != time.Hour || target.muteCalls[0].forever {
		t.Fatalf("default mute call = %+v, want 1h non-permanent", target.muteCalls)
	}

	target.muteRecord = game.MuteRecord{Forever: true}
	out, quit = c.Execute("mute 100001 forever")
	if quit || !strings.Contains(strings.ToLower(out), "permanent") {
		t.Fatalf("unexpected forever mute output: %q quit=%v", out, quit)
	}
	if len(target.muteCalls) != 2 || !target.muteCalls[1].forever {
		t.Fatalf("forever mute call = %+v", target.muteCalls)
	}

	out, quit = c.Execute("mute 100001 0s")
	if quit || !strings.Contains(out, "Invalid mute duration") || len(target.muteCalls) != 2 {
		t.Fatalf("invalid duration output=%q calls=%+v quit=%v", out, target.muteCalls, quit)
	}

	target.unmuteOK = true
	out, quit = c.Execute("unmute 100001")
	if quit || !strings.Contains(out, "Unmuted uid=100001") || len(target.unmuteCalls) != 1 {
		t.Fatalf("unexpected unmute output: %q calls=%+v quit=%v", out, target.unmuteCalls, quit)
	}
	target.unmuteOK = false
	out, quit = c.Execute("unmute 100001")
	if quit || !strings.Contains(out, "not currently muted") {
		t.Fatalf("unexpected not-muted output: %q quit=%v", out, quit)
	}
}

func TestConsoleModerationCompletion(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"mute", "unmute"} {
		if comp := console.CompleteAt(want, len([]rune(want))); !containsMatch(comp.Matches, want) {
			t.Fatalf("command %q not completed: %v", want, comp.Matches)
		}
	}
	for _, want := range []string{"10m", "1h", "1d", "forever"} {
		line := "mute 100001 " + want
		if comp := console.CompleteAt(line, len([]rune(line))); !containsMatch(comp.Matches, want) {
			t.Fatalf("duration %q not completed: %v", want, comp.Matches)
		}
	}
}
