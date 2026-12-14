// 本文件验证 ls 命令的场景、角色与道具分页、类型别名、关键词与页码组合及越界提示，并断言独立列表命令名未被分派
// 测试使用 25 条 example 通用占位记录覆盖两页数据，断言分页头、行数与首尾条目边界
//
// This file verifies ls pagination for scenes, characters, and items, its type aliases, keyword and page combinations, and out-of-range hints, and asserts that standalone list command names stay unassigned
// Tests use 25 generic example records to cover two pages and assert the page header, row count, and first/last entry boundaries
package console_test

import (
	"fmt"
	"strings"
	"testing"

	"openfield/internal/console"
	"openfield/internal/game"
)

func lsFixture() *stubTarget {
	st := &stubTarget{
		bag: make(map[uint32]map[uint32]int64),
	}
	for i := 1; i <= 25; i++ {
		st.scenes = append(st.scenes, game.SceneSummary{
			ID:          uint32(i),
			SceneName:   fmt.Sprintf("ExampleWorld%02d", i),
			DisplayName: fmt.Sprintf("ExampleScene%02d", i),
		})
		st.characters = append(st.characters, game.CharacterSummary{
			ID:   uint32(i),
			Name: fmt.Sprintf("ExampleCharacter%02d", i),
		})
		st.items = append(st.items, game.ItemSummary{
			ID:   uint32(i),
			Name: fmt.Sprintf("ExampleItem%02d", i),
			Tag:  "Material",
		})
	}
	return st
}

func TestConsoleLSPagination(t *testing.T) {
	t.Parallel()
	c := console.New(lsFixture())
	cases := []struct {
		line, header, first, absent string
		rows                        int
	}{
		{"ls scene", "Scenes page 1/2 (25 entries)", "ExampleScene01", "ExampleScene21", 20},
		{"ls scenes 2", "Scenes page 2/2 (25 entries)", "ExampleScene21", "ExampleScene01", 5},
		{"ls char", "Characters page 1/2 (25 entries)", "ExampleCharacter01", "ExampleCharacter21", 20},
		{"ls chars 2", "Characters page 2/2 (25 entries)", "ExampleCharacter21", "ExampleCharacter01", 5},
		{"ls item", "Items page 1/2 (25 entries)", "ExampleItem01", "ExampleItem21", 20},
		{"ls items 2", "Items page 2/2 (25 entries)", "ExampleItem21", "ExampleItem01", 5},
	}
	for _, tc := range cases {
		t.Run(tc.line, func(t *testing.T) {
			out, quit := c.Execute(tc.line)
			if quit {
				t.Fatalf("%q: unexpected quit=true", tc.line)
			}
			if !strings.Contains(out, tc.header) {
				t.Fatalf("%q: missing header %q in %q", tc.line, tc.header, out)
			}
			if !strings.Contains(out, tc.first) {
				t.Fatalf("%q: missing first entry %q in %q", tc.line, tc.first, out)
			}
			if strings.Contains(out, tc.absent) {
				t.Fatalf("%q: unexpected other-page entry %q in %q", tc.line, tc.absent, out)
			}
			if got := len(strings.Split(out, "\n")); got != tc.rows+2 {
				t.Fatalf("%q: output lines = %d, want %d: %q", tc.line, got, tc.rows+2, out)
			}
		})
	}
}

func TestConsoleLSFollowsCurrentLanguage(t *testing.T) {
	t.Parallel()
	st := &stubTarget{
		scenes: []game.SceneSummary{
			{ID: 9999, SceneName: "RotaPlaza", DisplayName: "Rota Garden Plaza"},
		},
		characters: []game.CharacterSummary{
			{ID: 101001, Name: "Fei"},
		},
		items: []game.ItemSummary{
			{ID: 101001, Name: "Fei", Tag: "Character"},
		},
		sceneNames: map[string]map[uint32]string{
			"zh-Hans": {9999: "罗塔花园广场"},
		},
		charNames: map[string]map[uint32]string{
			"zh-Hans": {101001: "菲"},
		},
		itemNames: map[string]map[uint32]string{
			"zh-Hans": {101001: "菲"},
		},
	}
	zh := console.NewWithLanguage(st, "zh-Hans")
	en := console.NewWithLanguage(st, "en-US")

	zhScene, _ := zh.Execute("ls scene 罗塔")
	if !strings.Contains(zhScene, "9999") || !strings.Contains(zhScene, "罗塔花园广场") {
		t.Fatalf("zh-Hans scene query = %q", zhScene)
	}
	if out, _ := zh.Execute("ls scene Garden"); strings.Contains(out, "9999") {
		t.Fatalf("zh-Hans scene search matched the English name: %q", out)
	}
	enScene, _ := en.Execute("ls scene Garden")
	if !strings.Contains(enScene, "9999") || !strings.Contains(enScene, "Rota Garden Plaza") {
		t.Fatalf("en-US scene query = %q", enScene)
	}

	zhChar, _ := zh.Execute("ls char 菲")
	if !strings.Contains(zhChar, "101001") || !strings.Contains(zhChar, "菲") {
		t.Fatalf("zh-Hans character query = %q", zhChar)
	}
	enChar, _ := en.Execute("ls char Fei")
	if !strings.Contains(enChar, "101001") || !strings.Contains(enChar, "Fei") {
		t.Fatalf("en-US character query = %q", enChar)
	}

	zhItem, _ := zh.Execute("ls item 菲")
	if !strings.Contains(zhItem, "101001") || !strings.Contains(zhItem, "菲") {
		t.Fatalf("zh-Hans item query = %q", zhItem)
	}
	enItem, _ := en.Execute("ls item Fei")
	if !strings.Contains(enItem, "101001") || !strings.Contains(enItem, "Fei") {
		t.Fatalf("en-US item query = %q", enItem)
	}
}

func TestConsoleLSTypeAliases(t *testing.T) {
	t.Parallel()
	c := console.New(lsFixture())
	for _, line := range []string{"ls scene", "ls scenes", "ls char", "ls chars", "ls character", "ls characters", "ls item", "ls items"} {
		out, _ := c.Execute(line)
		if strings.Contains(out, "Unknown query type") || strings.Contains(out, "Usage:") {
			t.Fatalf("%q: alias rejected: %q", line, out)
		}
	}
}

func TestConsoleLSKeywordAndPage(t *testing.T) {
	t.Parallel()
	c := console.New(lsFixture())

	out, _ := c.Execute("ls item ExampleItem")
	if !strings.Contains(out, "Items page 1/2 (25 entries)") {
		t.Fatalf("keyword without page did not default to page 1: %q", out)
	}

	out, _ = c.Execute("ls item ExampleItem 2")
	if !strings.Contains(out, "Items page 2/2 (25 entries)") || !strings.Contains(out, "ExampleItem21") {
		t.Fatalf("keyword with page did not select page 2: %q", out)
	}

	out, _ = c.Execute("ls item ExampleItem21")
	if !strings.Contains(out, "Items page 1/1 (1 entries)") || !strings.Contains(out, "ExampleItem21") {
		t.Fatalf("specific keyword filtering failed: %q", out)
	}

	out, _ = c.Execute("ls char ExampleCharacter03 2")
	if !strings.Contains(out, "Page 2 is out of range") {
		t.Fatalf("single-result keyword should have one page: %q", out)
	}
}

func TestConsoleLSErrorsAndRemovedCommands(t *testing.T) {
	t.Parallel()
	c := console.New(lsFixture())
	cases := []struct {
		line, want string
	}{
		{"ls", "Usage: ls"},
		{"ls nope", "Unknown query type"},
		{"ls scene 9", "out of range"},
		{"ls item ExampleItem nope", "Invalid page"},
		{"ls item 1 extra", "Usage: ls"},
		{"scenes", "Unknown command"},
		{"items", "Unknown command"},
		{"worlds", "Unknown command"},
		{"find", "Unknown command"},
		{"help scenes", "No help entry"},
		{"help items", "No help entry"},
	}
	for _, tc := range cases {
		out, quit := c.Execute(tc.line)
		if quit || !strings.Contains(out, tc.want) {
			t.Fatalf("%q: got %q quit=%v, want substring %q", tc.line, out, quit, tc.want)
		}
	}
	if out, _ := c.Execute("tp list"); !strings.Contains(out, "ExampleScene01") {
		t.Fatalf("tp list should keep working: %q", out)
	}
	if out, _ := c.Execute("account list"); !strings.Contains(out, "example") {
		t.Fatalf("account list should keep working: %q", out)
	}
}
