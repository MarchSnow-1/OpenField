// 本文件把 TTY 输入接入纯逻辑的行编辑器，处理原始按键、Tab 补全、历史翻页与日志冲刷后的重绘
// 非 TTY 或非 *os.File 输入不走这里，由 console.go 的行扫描路径保持原有行为
//
// This file connects TTY input to the pure line editor and handles raw keys, Tab completion, history paging, and redraw after log output
// Non-TTY input and readers other than *os.File stay in the line scanner path in console.go and keep their original behavior
package console

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
)

// escapeWait 是等待转义序列后续字节的最短时间
//
// escapeWait is the shortest wait for the remaining bytes of an escape sequence
const escapeWait = 60 * time.Millisecond

// interactiveFile 在输入直接来自终端文件时返回文件与描述符
//
// interactiveFile returns the file and descriptor when input comes directly from a terminal file
func interactiveFile(r io.Reader) (*os.File, int, bool) {
	file, ok := r.(*os.File)
	if !ok || file == nil {
		return nil, 0, false
	}
	fd := int(file.Fd())
	if !term.IsTerminal(fd) {
		return nil, 0, false
	}
	return file, fd, true
}

// useANSI 判断当前终端是否适合输出清行与光标序列，探测后立即恢复终端模式
// TERM 为 dumb 时不发控制序列，Windows 先试打开虚拟终端模式再按环境变量兜底
//
// useANSI decides whether clear-line and cursor sequences are appropriate and restores the terminal mode after probing
// TERM=dumb disables control sequences, and Windows first tries virtual terminal mode before falling back to environment variables
func useANSI() bool {
	ok, restore := enableANSI()
	restore()
	return ok
}

// enableANSI 打开终端的 ANSI 能力并返回退出时恢复终端模式的回调
// Windows 以虚拟终端模式是否打开成功为准，失败按环境变量判断，非 Windows 直接支持
//
// enableANSI enables ANSI capability and returns a callback that restores the terminal mode on exit
// Windows relies on virtual terminal mode, falls back to environment variables on failure, and non-Windows terminals support ANSI directly
func enableANSI() (bool, func()) {
	if os.Getenv("TERM") == "dumb" {
		return false, func() {}
	}
	if runtime.GOOS == "windows" {
		if ok, restore := enableVirtualTerminal(); ok {
			return true, restore
		}
		if os.Getenv("WT_SESSION") != "" || os.Getenv("ANSICON") != "" {
			return true, func() {}
		}
		termEnv := strings.ToLower(os.Getenv("TERM"))
		return strings.Contains(termEnv, "xterm") || strings.Contains(termEnv, "screen") || strings.Contains(termEnv, "vt100"), func() {}
	}
	return true, func() {}
}

// runRaw 在原始终端模式下运行行编辑器，退出时恢复终端设置
// MakeRaw 失败时回退到行扫描路径，避免在非交互环境里发控制序列
//
// runRaw runs the line editor in terminal raw mode and restores terminal settings on exit
// A failed MakeRaw falls back to the line scanner path so control sequences stay out of non-interactive environments
func (c *Console) runRaw(ctx context.Context, r io.Reader, file *os.File, fd int, w io.Writer, onQuit func()) {
	state, err := term.MakeRaw(fd)
	if err != nil {
		c.runLines(ctx, r, w, onQuit)
		return
	}
	defer term.Restore(fd, state)

	ansi, restoreANSI := enableANSI()
	defer restoreANSI()
	history := NewHistory(0)
	editor := NewLineEditor(history)
	hint := ""
	draw := func() {
		RenderLine(w, consolePrompt, editor.Text(), editor.Caret(), hint, ansi)
	}

	keys := make(chan byte, 32)
	go func() {
		defer close(keys)
		buf := make([]byte, 1)
		for {
			n, readErr := file.Read(buf)
			if n > 0 {
				select {
				case keys <- buf[0]:
				case <-ctx.Done():
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	draw()

	var pending []byte
	for {
		select {
		case <-ctx.Done():
			CommitLine(w, ansi)
			return
		case b, ok := <-keys:
			if !ok {
				return
			}
			switch b {
			case '\x03':
				CommitLine(w, ansi)
				if onQuit != nil {
					onQuit()
				}
				return
			case '\x04':
				if editor.Len() == 0 {
					return
				}
			case '\x15':
				editor.Clear()
				hint = ""
				draw()
			case '\x0c':
				if ansi {
					fmt.Fprint(w, "\x1b[2J\x1b[H")
				}
				draw()
			case '\t':
				text, caret := editor.Text(), editor.Caret()
				comp := CompleteAtWithDynamicCandidates(text, caret, c.giveItemCompletionCandidates(text), c.permissionGroupCompletionCandidates(text))
				next, nextCaret := ApplyCompletion(text, caret, comp)
				if next != text {
					editor.SetText(next)
					editor.SetCaret(nextCaret)
				}
				hint = CompletionHint(comp, c.t)
				draw()
			case '\r', '\n':
				line := editor.Text()
				CommitLine(w, ansi)
				editor.Clear()
				hint = ""
				history.Add(line)
				out, quit := c.Execute(line)
				if out != "" {
					fmt.Fprintln(w, out)
				}
				if quit {
					if onQuit != nil {
						onQuit()
					}
					return
				}
				fmt.Fprint(w, consolePrompt)
			case '\x7f', '\x08':
				editor.Backspace()
				hint = ""
				draw()
			case '\x1b':
				seq, ok := readEscape(ctx, keys)
				if !ok {
					return
				}
				hint = ""
				switch seq {
				case "[A", "OA":
					editor.Up()
				case "[B", "OB":
					editor.Down()
				case "[C", "OC":
					editor.MoveRight()
				case "[D", "OD":
					editor.MoveLeft()
				case "[H", "[1~", "OH":
					editor.MoveHome()
				case "[F", "[4~", "OF":
					editor.MoveEnd()
				case "[3~":
					editor.Delete()
				}
				draw()
			default:
				if b < utf8.RuneSelf {
					editor.Insert(string(rune(b)))
					hint = ""
					draw()
					continue
				}
				decoded, ready, _ := decodePending(&pending, b)
				if ready {
					editor.Insert(string(decoded))
					hint = ""
					draw()
				}
			}
		}
	}
}

// readEscape 读取 ESC 之后的有限字节并识别方向键与编辑键序列
// 无法识别的序列按原样返回，调用方忽略即可
//
// readEscape reads the bytes after ESC and recognizes arrow and editing key sequences
// Unrecognized sequences are returned as-is and can be ignored by the caller
func readEscape(ctx context.Context, keys <-chan byte) (string, bool) {
	var seq strings.Builder
	for i := 0; i < 4; i++ {
		select {
		case <-ctx.Done():
			return "", false
		case ch, ok := <-keys:
			if !ok {
				return "", false
			}
			seq.WriteByte(ch)
			if i > 0 && (ch == '~' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z') {
				return seq.String(), true
			}
		case <-time.After(escapeWait):
			return seq.String(), true
		}
	}
	return seq.String(), true
}
