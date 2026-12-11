// 本文件验证禁言时长解析、归档持久化、操作者权限校验与 1933 聊天入口拦截
// 测试使用临时 SQLite、example 占位 UID 与真实 netx 会话，不依赖外部数据库或固定端口
//
// This file verifies mute duration parsing, archive persistence, actor permission checks, and 1933 chat interception
// Tests use a temporary SQLite store, example placeholder uids, and real netx sessions without external databases or fixed ports
package game_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"openfield/internal/dispatch"
	"openfield/internal/game"
	"openfield/internal/store"
)

func TestParseMuteDuration(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw      string
		duration time.Duration
		forever  bool
		invalid  bool
	}{
		{"", time.Hour, false, false},
		{"1s", time.Second, false, false},
		{"1m", time.Minute, false, false},
		{"1h", time.Hour, false, false},
		{"1h1m1s", time.Hour + time.Minute + time.Second, false, false},
		{"1d", 24 * time.Hour, false, false},
		{"10d", 240 * time.Hour, false, false},
		{"100d", 2400 * time.Hour, false, false},
		{"2d12h30m", 60*time.Hour + 30*time.Minute, false, false},
		{"30m1h", time.Hour + 30*time.Minute, false, false},
		{"forever", 0, true, false},
		{"FoReVeR", 0, true, false},
		{"0", 0, false, true},
		{"0s", 0, false, true},
		{"-1h", 0, false, true},
		{"h", 0, false, true},
		{"1x", 0, false, true},
		{"1hfoo", 0, false, true},
		{"1h1h", 0, false, true},
		{"1.5h", 0, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			duration, forever, err := game.ParseMuteDuration(tc.raw)
			if tc.invalid {
				if err == nil {
					t.Fatalf("ParseMuteDuration(%q) error = nil, want error", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMuteDuration(%q): %v", tc.raw, err)
			}
			if duration != tc.duration || forever != tc.forever {
				t.Fatalf("ParseMuteDuration(%q) = %v, %v; want %v, %v", tc.raw, duration, forever, tc.duration, tc.forever)
			}
		})
	}
}

type muteChecker struct {
	allowed bool
}

func (m muteChecker) Has(context.Context, uint32, string) (bool, error) {
	return m.allowed, nil
}

func TestMutePersistenceAndPermission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := testConfig(t)
	reg := sharedClientRegistry(t)
	st, err := store.Open(ctx, store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tokens := dispatch.NewTokenStore(st)
	engine := game.NewTestEngine(t, cfg, reg, tokens, st)
	record, err := engine.MutePlayer(ctx, 100001, time.Hour, false)
	if err != nil || record.Forever || record.UntilUnix == 0 {
		t.Fatalf("MutePlayer = %+v err=%v", record, err)
	}
	muted, _, err := engine.IsMuted(ctx, 100001)
	if err != nil || !muted {
		t.Fatalf("IsMuted after mute = %v err=%v", muted, err)
	}
	engine.Close()

	reloaded := game.NewTestEngine(t, cfg, reg, tokens, st)
	muted, _, err = reloaded.IsMuted(ctx, 100001)
	if err != nil || !muted {
		t.Fatalf("IsMuted after reload = %v err=%v", muted, err)
	}
	if _, err := reloaded.MutePlayerAs(ctx, 100002, 100001, time.Hour, false); !errors.Is(err, game.ErrMutePermission) {
		t.Fatalf("MutePlayerAs without checker error = %v, want ErrMutePermission", err)
	}
	reloaded.SetPermissionChecker(muteChecker{allowed: false})
	if _, err := reloaded.MutePlayerAs(ctx, 100002, 100001, time.Hour, false); !errors.Is(err, game.ErrMutePermission) {
		t.Fatalf("MutePlayerAs denied error = %v, want ErrMutePermission", err)
	}
	reloaded.SetPermissionChecker(muteChecker{allowed: true})
	if _, err := reloaded.MutePlayerAs(ctx, 100002, 100001, time.Hour, false); err != nil {
		t.Fatalf("MutePlayerAs allowed: %v", err)
	}
	removed, err := reloaded.UnmutePlayer(ctx, 100001)
	if err != nil || !removed {
		t.Fatalf("UnmutePlayer = %v err=%v", removed, err)
	}
	removed, err = reloaded.UnmutePlayer(ctx, 100001)
	if err != nil || removed {
		t.Fatalf("second UnmutePlayer = %v err=%v", removed, err)
	}
}

func TestMutedChatBlockedAtSendEntry(t *testing.T) {
	t.Parallel()
	h := e2eNewHarness(t, testConfig(t))
	client := h.e2eNewClient()
	client.sess.BindPlayer(100001, "example")
	if _, err := h.engine.MutePlayer(context.Background(), 100001, time.Hour, false); err != nil {
		t.Fatalf("mute player: %v", err)
	}
	client.e2eSend(1933, 1, map[string]any{"text": "hello", "type": "ChatChannel_Default"})
	frame := client.e2eReadUntil(1934)
	if frame.body["status"] != "StatusCode_MUTED_PLAYER_CHAT_FAIL" {
		t.Fatalf("muted chat status = %v, want StatusCode_MUTED_PLAYER_CHAT_FAIL", frame.body["status"])
	}
	if _, err := h.engine.UnmutePlayer(context.Background(), 100001); err != nil {
		t.Fatalf("unmute player: %v", err)
	}
	client.e2eSend(1933, 2, map[string]any{"text": "hello", "type": "ChatChannel_Default"})
	frame = client.e2eReadUntil(1934)
	if frame.body["status"] != "StatusCode_OK" {
		t.Fatalf("unmuted chat status = %v, want StatusCode_OK", frame.body["status"])
	}
}
