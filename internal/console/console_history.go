// 本文件提供控制台历史命令的纯逻辑，翻页边界、去重与长度上限都可脱离终端直接测试
// 历史只保存成功提交的命令行，编辑中的草稿保存在游标之外
//
// This file provides console command history as pure logic, so paging boundaries, deduplication, and length caps can be tested without a terminal
// Only committed command lines are stored, and the in-progress draft lives outside the cursor
package console

import "strings"

// defaultHistoryLimit 是未指定容量时保留的历史条数
//
// defaultHistoryLimit is the number of entries kept when no capacity is given
const defaultHistoryLimit = 128

// maxHistoryRunes 是单条历史记录保留的最大 rune 数
//
// maxHistoryRunes is the maximum number of runes kept for one history entry
const maxHistoryRunes = 4096

// History 保存提交过的命令行与上下翻页游标
// cursor 等于条目数时表示当前处于可编辑的新行状态
//
// History stores committed command lines and the up/down paging cursor
// A cursor equal to the entry count means the user is back on a fresh editable line
type History struct {
	entries []string
	cursor  int
	draft   string
	limit   int
}

// NewHistory 创建历史容器，容量非正数时采用默认上限
//
// NewHistory creates a history container and uses the default limit for non-positive capacities
func NewHistory(limit int) *History {
	if limit <= 0 {
		limit = defaultHistoryLimit
	}
	return &History{limit: limit}
}

// Add 记录一条提交的命令，空行、与末条重复的行会被忽略，超长行按上限截断
//
// Add records one committed command, ignores blank lines and repeats of the last entry, and truncates overlong lines
func (h *History) Add(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	runes := []rune(line)
	if len(runes) > maxHistoryRunes {
		runes = runes[:maxHistoryRunes]
	}
	line = strings.TrimSpace(string(runes))
	if line == "" {
		return
	}
	if len(h.entries) > 0 && h.entries[len(h.entries)-1] == line {
		return
	}
	h.entries = append(h.entries, line)
	if len(h.entries) > h.limit {
		h.entries = h.entries[len(h.entries)-h.limit:]
	}
	h.cursor = len(h.entries)
	h.draft = ""
}

// Up 切换到更早的一条历史，到达最早一条后保持不动
// 首次从新行状态向上翻页时保存当前输入作为草稿
//
// Up moves to an older entry and stays put at the oldest one
// The first move from a fresh line saves the current input as a draft
func (h *History) Up(current string) string {
	if len(h.entries) == 0 {
		return current
	}
	if h.cursor == len(h.entries) {
		h.draft = current
	}
	if h.cursor > 0 {
		h.cursor--
	}
	return h.entries[h.cursor]
}

// Down 切换到更新的一条历史，越过最新一条后恢复草稿
// 已处于新行状态时原样返回当前输入
//
// Down moves to a newer entry and restores the draft after the newest one
// It returns the current input unchanged when already on a fresh line
func (h *History) Down(current string) string {
	if h.cursor >= len(h.entries) {
		return current
	}
	h.cursor++
	if h.cursor == len(h.entries) {
		draft := h.draft
		h.draft = ""
		return draft
	}
	return h.entries[h.cursor]
}

// Len 返回已保存的历史条数
//
// Len returns the number of stored history entries
func (h *History) Len() int {
	return len(h.entries)
}

// AtLive 报告游标是否处于可编辑的新行状态
//
// AtLive reports whether the cursor is back on a fresh editable line
func (h *History) AtLive() bool {
	return h.cursor >= len(h.entries)
}

// Entries 返回历史条目的副本，调用方修改副本不会影响内部状态
//
// Entries returns a copy of the history entries so callers cannot mutate internal state
func (h *History) Entries() []string {
	return append([]string(nil), h.entries...)
}
