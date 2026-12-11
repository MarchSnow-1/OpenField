// 本文件验证行编辑器的插入、删除、光标移动、超长输入以及渲染层的 ANSI 与降级输出
// 渲染测试使用 bytes.Buffer，不创建任何终端或伪终端
//
// This file verifies editor insertion, deletion, caret movement, overlong input, and the ANSI and fallback renderer output
// Rendering tests use bytes.Buffer and do not create a terminal or pseudo terminal
package console

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestLineEditorEditing(t *testing.T) {
	t.Parallel()
	editor := NewLineEditor(nil)
	editor.Insert("example")
	if editor.Text() != "example" || editor.Caret() != 7 {
		t.Fatalf("after insert text=%q caret=%d", editor.Text(), editor.Caret())
	}
	editor.Backspace()
	if editor.Text() != "exampl" || editor.Caret() != 6 {
		t.Fatalf("after backspace text=%q caret=%d", editor.Text(), editor.Caret())
	}
	editor.MoveHome()
	editor.Insert("X")
	if editor.Text() != "Xexampl" || editor.Caret() != 1 {
		t.Fatalf("after home insert text=%q caret=%d", editor.Text(), editor.Caret())
	}
	editor.Delete()
	if editor.Text() != "Xxampl" {
		t.Fatalf("after delete text=%q", editor.Text())
	}
	editor.MoveEnd()
	editor.MoveLeft()
	if editor.Caret() != 5 {
		t.Fatalf("caret after left = %d, want 5", editor.Caret())
	}
	editor.Clear()
	if editor.Text() != "" || editor.Caret() != 0 || editor.Len() != 0 {
		t.Fatalf("after clear text=%q caret=%d", editor.Text(), editor.Caret())
	}
}

func TestLineEditorEmptyAndLongInput(t *testing.T) {
	t.Parallel()
	editor := NewLineEditor(nil)
	editor.Insert("")
	editor.Backspace()
	editor.Delete()
	editor.MoveLeft()
	editor.MoveRight()
	if editor.Text() != "" || editor.Caret() != 0 {
		t.Fatalf("empty editing produced %q caret=%d", editor.Text(), editor.Caret())
	}

	long := strings.Repeat("example", 2000)
	editor.Insert(long)
	if editor.Len() != maxLineRunes || editor.Caret() != maxLineRunes {
		t.Fatalf("long insert len=%d caret=%d, want %d", editor.Len(), editor.Caret(), maxLineRunes)
	}
	editor.Insert("extra")
	if editor.Len() != maxLineRunes {
		t.Fatalf("insert beyond cap changed len to %d", editor.Len())
	}
	editor.SetText(long + "more")
	if editor.Len() != maxLineRunes {
		t.Fatalf("SetText beyond cap changed len to %d", editor.Len())
	}
}

func TestLineEditorHistoryPaging(t *testing.T) {
	t.Parallel()
	history := NewHistory(4)
	history.Add("example one")
	history.Add("example two")
	editor := NewLineEditor(history)
	editor.Insert("example draft")
	editor.Up()
	if editor.Text() != "example two" {
		t.Fatalf("Up text = %q", editor.Text())
	}
	editor.Up()
	if editor.Text() != "example one" {
		t.Fatalf("second Up text = %q", editor.Text())
	}
	editor.Down()
	editor.Down()
	if editor.Text() != "example draft" {
		t.Fatalf("Down text = %q, want draft", editor.Text())
	}
}

func TestLineEditorCompletionRangeReplacement(t *testing.T) {
	t.Parallel()
	editor := NewLineEditor(nil)
	editor.Insert("give example")
	editor.MoveHome()
	editor.MoveRight()
	editor.MoveRight()
	editor.MoveRight()
	editor.ReplaceWord(0, 4, "account")
	if editor.Text() != "account example" || editor.Caret() != 7 {
		t.Fatalf("replacement text=%q caret=%d", editor.Text(), editor.Caret())
	}
	editor.ReplaceWord(-1, 2, "ignored")
	if editor.Text() != "account example" {
		t.Fatalf("invalid range changed text to %q", editor.Text())
	}
}

func TestRenderLineANSIAndFallback(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	RenderLine(&out, consolePrompt, "example", 3, "", true)
	got := out.String()
	if !strings.Contains(got, "\r\x1b[2K") || !strings.Contains(got, "example") || !strings.Contains(got, "\r\x1b[") {
		t.Fatalf("ANSI render = %q", got)
	}

	out.Reset()
	RenderLine(&out, consolePrompt, "example", 0, "hint", false)
	got = out.String()
	if strings.Contains(got, "\x1b") || !strings.HasPrefix(got, "\n") || !strings.Contains(got, "hint") {
		t.Fatalf("fallback render = %q", got)
	}

	out.Reset()
	RenderLine(&out, consolePrompt, "example", -3, "", true)
	if !strings.Contains(out.String(), "\r\x1b[11C") {
		t.Fatalf("clamped caret render = %q", out.String())
	}
	out.Reset()
	RenderLine(&out, consolePrompt, "example", 99, "", true)
	if !strings.Contains(out.String(), "\r\x1b[18C") {
		t.Fatalf("clamped high caret render = %q", out.String())
	}
}

func TestNonTTYInputKeepsLineMode(t *testing.T) {
	t.Parallel()
	if _, _, ok := interactiveFile(strings.NewReader("example\n")); ok {
		t.Fatal("strings.Reader must not be treated as a terminal")
	}
	var out bytes.Buffer
	console := New(nil)
	console.Run(context.Background(), strings.NewReader("quit\n"), &out, nil)
	got := out.String()
	if strings.Contains(got, "\x1b") {
		t.Fatalf("non-TTY output contains ANSI sequences: %q", got)
	}
	if !strings.Contains(got, consolePrompt) || !strings.Contains(got, "Shutting down") {
		t.Fatalf("non-TTY output = %q", got)
	}
}
