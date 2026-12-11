// 本文件验证 give char 的参数校验、目标调用、汇总输出与中英单语渲染
// 测试使用内存桩 Target 与 example 通用占位值，不依赖真实网络或外部数据库
//
// This file verifies give char argument validation, target delegation, summary output, and single-language rendering
// Tests use the in-memory Target stub with generic example fixtures and need no real network or external database
package console_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"openfield/internal/console"
	"openfield/internal/game"
)

func TestConsoleGiveCharGrantSummary(t *testing.T) {
	t.Parallel()
	st := &stubTarget{charResult: game.CharacterGrantResult{
		Added:   []uint32{101002, 101003},
		Skipped: []uint32{101001},
	}}
	c := console.New(st)

	out, quit := c.Execute("give 100001 char 101002 101003 101001")
	if quit || !strings.Contains(out, "100001") || !strings.Contains(out, "101002, 101003") || !strings.Contains(out, "101001") || !strings.Contains(out, "relogin") {
		t.Fatalf("unexpected give char output: %q quit=%v", out, quit)
	}
	if len(st.charCalls) != 1 || st.charCalls[0].uid != 100001 {
		t.Fatalf("unexpected grant calls: %+v", st.charCalls)
	}
	if got := st.charCalls[0].ids; len(got) != 3 || got[0] != 101002 || got[1] != 101003 || got[2] != 101001 {
		t.Fatalf("unexpected granted ids: %v", got)
	}
}

func TestConsoleGiveCharSkipsAndHelp(t *testing.T) {
	t.Parallel()
	st := &stubTarget{charResult: game.CharacterGrantResult{Skipped: []uint32{101001}}}
	c := console.New(st)

	out, _ := c.Execute("give 100001 char 101001")
	if !strings.Contains(out, "none") || strings.Contains(out, "account_char_none") {
		t.Fatalf("all-skipped summary should render none: %q", out)
	}

	out, _ = c.Execute("help give")
	if !strings.Contains(out, "give <uid> char <char_id> [char_id...]") || !strings.Contains(out, "require relogin") {
		t.Fatalf("help give missing character form: %q", out)
	}
	out, _ = c.Execute("help")
	if strings.Contains(out, "account create/del/change/char") || !strings.Contains(out, "account create/del/change/list") {
		t.Fatalf("main help still advertises account char: %q", out)
	}
}

func TestConsoleGiveCharRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	st := &stubTarget{}
	c := console.New(st)

	for _, line := range []string{
		"give 100001 char",
		"give nope char 101001",
		"give 100001 char nope",
		"give 100001 char 0",
		"give all char 101001",
		"give all char",
	} {
		out, quit := c.Execute(line)
		if quit || !strings.Contains(out, "Usage:") && !strings.Contains(out, "Invalid") && !strings.Contains(out, "not supported") {
			t.Fatalf("line %q: expected usage, invalid, or unsupported hint, got %q quit=%v", line, out, quit)
		}
	}
	if len(st.charCalls) != 0 {
		t.Fatalf("invalid input reached target: %+v", st.charCalls)
	}

	st.charErr = &game.CharacterGrantError{UID: 100001, Cause: game.ErrAccountNotFound}
	if out, _ := c.Execute("give 100001 char 101001"); !strings.Contains(out, "not found") || !strings.Contains(out, "no characters were written") {
		t.Fatalf("unexpected unknown uid output: %q", out)
	}
	st.charErr = &game.CharacterGrantError{UID: 100001, UnknownIDs: []uint32{99999999}, Cause: game.ErrUnknownCharacterID}
	out, _ := c.Execute("give 100001 char 99999999")
	if !strings.Contains(out, "99999999") || !strings.Contains(out, "Unknown character IDs") {
		t.Fatalf("unexpected unknown character output: %q", out)
	}
	st.charErr = errors.New("storage unavailable")
	if out, _ := c.Execute("give 100001 char 101001"); !strings.Contains(out, "Grant characters failed") {
		t.Fatalf("unexpected generic failure output: %q", out)
	}
}

func TestConsoleGiveCharRendersOneLanguage(t *testing.T) {
	t.Parallel()
	latin := regexp.MustCompile(`[A-Za-z]`)
	st := &stubTarget{charResult: game.CharacterGrantResult{
		Added:   []uint32{101002},
		Skipped: []uint32{101001},
	}}
	for _, tc := range []struct {
		name string
		lang string
	}{
		{"zh-Hans", "zh-Hans"},
		{"en-US", "en-US"},
	} {
		c := console.NewWithLanguage(st, tc.lang)
		out, _ := c.Execute("give 100001 char 101002 101001")
		if tc.lang == "zh-Hans" {
			if latin.MatchString(out) {
				t.Fatalf("Chinese output contains Latin text: %q", out)
			}
			if !strings.Contains(out, "账号") {
				t.Fatalf("Chinese output missing Chinese wording: %q", out)
			}
			if !strings.Contains(out, "重新登录") {
				t.Fatalf("Chinese output missing relogin hint: %q", out)
			}
			continue
		}
		if strings.ContainsFunc(out, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Fatalf("English output contains Han text: %q", out)
		}
		if !strings.Contains(out, "Account") {
			t.Fatalf("English output missing English wording: %q", out)
		}
	}
}

func TestConsoleGiveCharFormatsLocalizedNames(t *testing.T) {
	t.Parallel()
	st := &stubTarget{
		characters: []game.CharacterSummary{
			{ID: 101001, Name: "Example Alpha"},
			{ID: 101002, Name: "Example Beta"},
		},
		charNames: map[string]map[uint32]string{
			"zh-Hans": {
				101001: "示例甲",
				101002: "示例乙",
			},
			"en-US": {
				101001: "Example Alpha",
				101002: "Example Beta",
			},
		},
		charResult: game.CharacterGrantResult{
			Added:   []uint32{101002, 101003},
			Skipped: []uint32{101001},
		},
	}

	zh := console.NewWithLanguage(st, "zh-Hans")
	zhOut, quit := zh.Execute("give 100001 char 101002 101003 101001")
	if quit || !strings.Contains(zhOut, "101002 (示例乙), 101003") || !strings.Contains(zhOut, "101001 (示例甲)") {
		t.Fatalf("unexpected zh-Hans localized grant output: %q quit=%v", zhOut, quit)
	}

	en := console.NewWithLanguage(st, "en-US")
	enOut, quit := en.Execute("give 100001 char 101002 101003 101001")
	if quit || !strings.Contains(enOut, "101002 (Example Beta), 101003") || !strings.Contains(enOut, "101001 (Example Alpha)") {
		t.Fatalf("unexpected en-US localized grant output: %q quit=%v", enOut, quit)
	}
}
