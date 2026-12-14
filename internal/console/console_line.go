// 本文件实现控制台单行编辑器的纯状态逻辑与 ANSI 渲染层
// 编辑状态不接触终端，渲染函数只把文本和光标序列写到给定的 io.Writer
//
// This file implements the pure state logic of the console single-line editor and a separate ANSI rendering layer
// Editor state does not touch a terminal, and rendering only writes text and cursor sequences to a given io.Writer
package console

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const maxLineRunes = 4096

const consolePrompt = "openfield> "

type LineEditor struct {
	buf     []rune
	caret   int
	history *History
}

// NewLineEditor 创建绑定历史的编辑器，history 为空时仍可编辑但不能翻页
//
// NewLineEditor creates an editor bound to a history, and a nil history leaves paging unavailable
func NewLineEditor(history *History) *LineEditor {
	return &LineEditor{history: history}
}

func (e *LineEditor) Text() string {
	return string(e.buf)
}

func (e *LineEditor) Caret() int {
	return e.caret
}

// SetCaret 把光标限制在文本范围内后设置新位置
//
// SetCaret clamps the caret into the text range before setting a new position
func (e *LineEditor) SetCaret(caret int) {
	if caret < 0 {
		caret = 0
	}
	if caret > len(e.buf) {
		caret = len(e.buf)
	}
	e.caret = caret
}

func (e *LineEditor) Len() int {
	return len(e.buf)
}

// SetText 整行替换输入并把光标放到行尾，超长文本按上限截断
//
// SetText replaces the whole line and moves the caret to the end, truncating overlong text
func (e *LineEditor) SetText(text string) {
	runes := []rune(text)
	if len(runes) > maxLineRunes {
		runes = runes[:maxLineRunes]
	}
	e.buf = runes
	e.caret = len(e.buf)
}

func (e *LineEditor) Clear() {
	e.buf = e.buf[:0]
	e.caret = 0
}

// Insert 在光标处插入文本，超出上限的部分被丢弃
//
// Insert places text at the caret and drops the part beyond the length cap
func (e *LineEditor) Insert(text string) {
	runes := []rune(text)
	room := maxLineRunes - len(e.buf)
	if room <= 0 || len(runes) == 0 {
		return
	}
	if len(runes) > room {
		runes = runes[:room]
	}
	tail := append([]rune(nil), e.buf[e.caret:]...)
	e.buf = append(e.buf[:e.caret], runes...)
	e.buf = append(e.buf, tail...)
	e.caret += len(runes)
}

func (e *LineEditor) Backspace() {
	if e.caret == 0 {
		return
	}
	e.buf = append(e.buf[:e.caret-1], e.buf[e.caret:]...)
	e.caret--
}

func (e *LineEditor) Delete() {
	if e.caret >= len(e.buf) {
		return
	}
	e.buf = append(e.buf[:e.caret], e.buf[e.caret+1:]...)
}

func (e *LineEditor) MoveLeft() {
	if e.caret > 0 {
		e.caret--
	}
}

func (e *LineEditor) MoveRight() {
	if e.caret < len(e.buf) {
		e.caret++
	}
}

func (e *LineEditor) MoveHome() {
	e.caret = 0
}

func (e *LineEditor) MoveEnd() {
	e.caret = len(e.buf)
}

// Up 切换到更早的历史命令，空历史时保持当前输入
//
// Up switches to an older history command and keeps the input when history is empty
func (e *LineEditor) Up() {
	if e.history == nil {
		return
	}
	e.SetText(e.history.Up(e.Text()))
}

// Down 切换到更新的历史命令，已在新行状态时保持当前输入
//
// Down switches to a newer history command and keeps the input when already on a fresh line
func (e *LineEditor) Down() {
	if e.history == nil {
		return
	}
	e.SetText(e.history.Down(e.Text()))
}

// ReplaceWord 用补全结果替换指定 rune 区间并把光标放到替换文本末尾
//
// ReplaceWord swaps a rune range for a completion result and places the caret after the replacement
func (e *LineEditor) ReplaceWord(start, caret int, replacement string) {
	if start < 0 || caret < start || start > len(e.buf) || caret > len(e.buf) {
		return
	}
	added := []rune(replacement)
	rest := len(e.buf) - caret
	if len(added)+start+rest > maxLineRunes {
		added = added[:max(0, maxLineRunes-start-rest)]
	}
	out := make([]rune, 0, start+len(added)+rest)
	out = append(out, e.buf[:start]...)
	out = append(out, added...)
	out = append(out, e.buf[caret:]...)
	e.buf = out
	e.caret = start + len(added)
}

// RenderLine 把提示符、输入、提示与光标位置写到 w
// ansi 为真时先清当前行再把光标移到目标列，否则换行重绘且不发控制序列
//
// RenderLine writes the prompt, input, hint, and caret position to w
// With ansi set it clears the current line and moves the caret, otherwise it redraws on a new line without control sequences
func RenderLine(w io.Writer, prompt, text string, caret int, hint string, ansi bool) {
	runes := []rune(text)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	line := prompt + text
	if hint = trimHint(hint); hint != "" {
		line += "  " + hint
	}
	if !ansi {
		fmt.Fprint(w, "\n", line)
		return
	}
	fmt.Fprint(w, "\r\x1b[2K", line)
	offset := displayWidth(prompt) + displayWidth(string(runes[:caret]))
	if offset == 0 {
		fmt.Fprint(w, "\r")
		return
	}
	fmt.Fprintf(w, "\r\x1b[%dC", offset)
}

func CommitLine(w io.Writer, ansi bool) {
	if ansi {
		fmt.Fprint(w, "\r\n")
		return
	}
	fmt.Fprint(w, "\n")
}

// displayWidth 估算 rune 串占用的终端列数，东亚宽字符按两列计算
// 组合字符与不可见控制符不在统计范围内，光标定位在包含这些字符时可能有偏差
//
// displayWidth estimates the number of terminal columns used by a string and counts East Asian wide runes as two
// Combining marks and invisible controls are not counted, so caret placement may drift when they are present
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		if isWideRune(r) {
			width += 2
			continue
		}
		width++
	}
	return width
}

func isWideRune(r rune) bool {
	return r == 0x2329 || r == 0x232a ||
		(r >= 0x1100 && r <= 0x115f) ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6)
}

func decodePending(pending *[]byte, b byte) (rune, bool, int) {
	*pending = append(*pending, b)
	for len(*pending) > 0 {
		r, size := utf8.DecodeRune(*pending)
		if r == utf8.RuneError && size == 1 && len(*pending) < utf8.UTFMax {
			return 0, false, 0
		}
		if size <= 0 {
			size = 1
		}
		*pending = (*pending)[size:]
		return r, true, size
	}
	return 0, false, 0
}

func trimHint(hint string) string {
	return strings.TrimSpace(hint)
}
