// 本文件验证历史记录的上下翻页边界、去重、容量上限、空输入与超长输入
// 测试只操作内存中的 History，不依赖终端状态
//
// This file verifies history paging boundaries, deduplication, capacity, blank input, and overlong input
// Tests only manipulate an in-memory History and do not depend on terminal state
package console

import (
	"strings"
	"testing"
)

func TestHistoryPagingBoundaries(t *testing.T) {
	t.Parallel()
	h := NewHistory(3)
	for _, line := range []string{"example one", "example two", "example three"} {
		h.Add(line)
	}

	if got := h.Up("draft"); got != "example three" {
		t.Fatalf("first Up = %q, want example three", got)
	}
	if got := h.Up(""); got != "example two" {
		t.Fatalf("second Up = %q, want example two", got)
	}
	if got := h.Up(""); got != "example one" {
		t.Fatalf("third Up = %q, want example one", got)
	}
	if got := h.Up(""); got != "example one" {
		t.Fatalf("Up at oldest = %q, want example one", got)
	}
	if got := h.Down(""); got != "example two" {
		t.Fatalf("first Down = %q, want example two", got)
	}
	if got := h.Down(""); got != "example three" {
		t.Fatalf("second Down = %q, want example three", got)
	}
	if got := h.Down(""); got != "draft" {
		t.Fatalf("Down at newest = %q, want saved draft", got)
	}
	if !h.AtLive() || h.Down("draft") != "draft" {
		t.Fatal("Down at live state must keep the current line")
	}
}

func TestHistoryEmptyAndConsecutiveDuplicates(t *testing.T) {
	t.Parallel()
	h := NewHistory(0)
	if got := h.Up("example draft"); got != "example draft" {
		t.Fatalf("Up on empty history = %q, want unchanged draft", got)
	}
	if got := h.Down("example draft"); got != "example draft" {
		t.Fatalf("Down on empty history = %q, want unchanged draft", got)
	}
	for _, line := range []string{"", "   ", "\t"} {
		h.Add(line)
	}
	if h.Len() != 0 {
		t.Fatalf("blank lines stored %d entries", h.Len())
	}
	h.Add("example")
	h.Add("  example  ")
	if h.Len() != 1 {
		t.Fatalf("duplicate stored %d entries, want 1", h.Len())
	}
}

func TestHistoryCapacityAndLongLine(t *testing.T) {
	t.Parallel()
	h := NewHistory(2)
	h.Add("example one")
	h.Add("example two")
	h.Add("example three")
	entries := h.Entries()
	if len(entries) != 2 || entries[0] != "example two" || entries[1] != "example three" {
		t.Fatalf("entries = %v, want newest two", entries)
	}
	entries[0] = "changed"
	if h.Entries()[0] != "example two" {
		t.Fatal("Entries returned internal storage instead of a copy")
	}

	long := strings.Repeat("example", 2000)
	h.Add(long)
	stored := h.Entries()[1]
	if len([]rune(stored)) != maxHistoryRunes {
		t.Fatalf("stored length = %d, want %d", len([]rune(stored)), maxHistoryRunes)
	}
}

func TestHistoryRestoresDraftAfterPaging(t *testing.T) {
	t.Parallel()
	h := NewHistory(4)
	h.Add("example one")
	h.Add("example two")
	if got := h.Up("example draft"); got != "example two" {
		t.Fatalf("Up = %q", got)
	}
	if got := h.Down(""); got != "example draft" {
		t.Fatalf("restored draft = %q, want example draft", got)
	}
	if !h.AtLive() {
		t.Fatal("history must be back at live state")
	}
}
