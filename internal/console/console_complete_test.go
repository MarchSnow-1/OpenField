// 本文件验证补全候选生成、前缀匹配、公共前缀、最近建议与超长输入的表现
// 测试全部直接调用纯逻辑函数，不创建终端也不启动行编辑循环
//
// This file verifies completion candidate generation, prefix matching, common prefixes, nearest suggestions, and overlong input
// Tests call pure functions directly and do not create a terminal or start the line editing loop
package console

import (
	"strings"
	"testing"
)

func containsValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// rendererFor 返回指定语言的文案渲染器，供按语言断言补全提示
//
// rendererFor returns a message renderer for one language so completion hints can be asserted per language
func rendererFor(lang Language) messageRenderer {
	return func(key string, args ...any) string {
		return render(lang, key, args...)
	}
}

func TestCompletionCandidatesGeneratedByPosition(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, line, want string
		caret            int
	}{
		{"empty first word", "", "give", 0},
		{"first word prefix", "gi", "give", 2},
		{"help topic", "help ", "give", 5},
		{"tp subcommand", "tp ", "channel", 3},
		{"account subcommand", "account ", "create", 8},
		{"give target type item", "give 100001 ", "item", 12},
		{"give target type char", "give 100001 ", "char", 12},
		{"give typed item all", "give 100001 item ", "all", 17},
		{"give all typed item", "give all ", "item", 9},
		{"debug value", "debug ", "on", 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			comp := CompleteAt(tc.line, tc.caret)
			if !containsValue(comp.Matches, tc.want) {
				t.Fatalf("%q: matches %v missing %q", tc.line, comp.Matches, tc.want)
			}
		})
	}
}

func TestCompletionGiveItemCandidates(t *testing.T) {
	t.Parallel()
	comp := CompleteAtWithGiveItems("give 100001 item ", 17, []string{"101", "102"})
	for _, want := range []string{"all", "101", "102"} {
		if !containsValue(comp.Matches, want) {
			t.Fatalf("give item matches %v missing %q", comp.Matches, want)
		}
	}
	comp = CompleteAtWithGiveItems("give 100001 item 10", 20, []string{"101", "102"})
	if len(comp.Matches) != 2 || comp.Matches[0] != "101" || comp.Matches[1] != "102" {
		t.Fatalf("give item prefix matches = %v, want [101 102]", comp.Matches)
	}
}

func TestCompletionCandidatesIncludeAliases(t *testing.T) {
	t.Parallel()
	comp := CompleteAt("", 0)
	for _, alias := range []string{"?", "list", "acc", "status", "exit", "stop"} {
		if !containsValue(comp.Matches, alias) {
			t.Errorf("command candidates missing alias %q", alias)
		}
	}
	if len(comp.Matches) != len(commandWords()) {
		t.Fatalf("matches = %v, want all command words", comp.Matches)
	}
	for i := 1; i < len(comp.Matches); i++ {
		if comp.Matches[i-1] > comp.Matches[i] {
			t.Fatalf("candidates not sorted: %v", comp.Matches)
		}
	}
}

func TestCompletionPrefixMatchAndApply(t *testing.T) {
	t.Parallel()
	comp := CompleteAt("gi", 2)
	if len(comp.Matches) != 1 || comp.Matches[0] != "give" {
		t.Fatalf("prefix matches = %v, want [give]", comp.Matches)
	}
	next, caret := ApplyCompletion("gi", 2, comp)
	if next != "give " || caret != 5 {
		t.Fatalf("applied = %q caret=%d, want %q caret=5", next, caret, "give ")
	}

	comp = CompleteAt("t", 1)
	if comp.CommonPrefix != "tp" {
		t.Fatalf("common prefix = %q, want tp", comp.CommonPrefix)
	}
	next, caret = ApplyCompletion("t", 1, comp)
	if next != "tp" || caret != 2 {
		t.Fatalf("applied = %q caret=%d, want tp caret=2", next, caret)
	}
	if hint := CompletionHint(comp, rendererFor(LangEnUS)); !strings.Contains(hint, "Candidates") || strings.Contains(hint, "候选") {
		t.Fatalf("hint = %q, want English candidate list", hint)
	}
	if hint := CompletionHint(comp, rendererFor(LangZhHans)); !strings.Contains(hint, "候选") || strings.Contains(hint, "Candidates") {
		t.Fatalf("hint = %q, want Chinese candidate list", hint)
	}
}

func TestCompletionNearestSuggestion(t *testing.T) {
	t.Parallel()
	candidates := []string{"example", "samples", "other"}
	if got := nearestSuggestion("exampl", candidates); got != "example" {
		t.Fatalf("nearest = %q, want example", got)
	}
	comp := CompleteAt("qit", 3)
	if comp.Suggestion != "quit" {
		t.Fatalf("suggestion = %q, want quit", comp.Suggestion)
	}
	next, caret := ApplyCompletion("qit", 3, comp)
	if next != "qit" || caret != 3 {
		t.Fatalf("suggestion changed input to %q caret=%d", next, caret)
	}
	if hint := CompletionHint(comp, rendererFor(LangEnUS)); !strings.Contains(hint, "Did you mean") || strings.Contains(hint, "是否想输入") {
		t.Fatalf("hint = %q, want English suggestion text", hint)
	}
	if hint := CompletionHint(comp, rendererFor(LangZhHans)); !strings.Contains(hint, "是否想输入") || strings.Contains(hint, "Did you mean") {
		t.Fatalf("hint = %q, want Chinese suggestion text", hint)
	}
}

func TestCompletionLSSubcommands(t *testing.T) {
	t.Parallel()
	comp := CompleteAt("ls ", 3)
	for _, want := range []string{"scene", "char", "item"} {
		if !containsValue(comp.Matches, want) {
			t.Fatalf("ls candidates %v missing %q", comp.Matches, want)
		}
	}
	if containsValue(comp.Matches, "scenes") || containsValue(comp.Matches, "items") {
		t.Fatalf("ls candidates should list singular types only: %v", comp.Matches)
	}
}

// TestCompletionLanguageCommandAndValues 验证 language 命令名、别名与语言参数候选
//
// TestCompletionLanguageCommandAndValues verifies the language command name, its alias, and language argument candidates
func TestCompletionLanguageCommandAndValues(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"language", "lang"} {
		if !containsValue(commandWords(), want) {
			t.Errorf("command candidates missing %q", want)
		}
	}
	for _, want := range []string{"language", "lang"} {
		if !containsValue(CompleteAt("", 0).Matches, want) {
			t.Errorf("root completion missing %q", want)
		}
	}
	for _, want := range []string{"language", "lang"} {
		if !containsValue(CompleteAt("help ", 5).Matches, want) {
			t.Errorf("help completion missing %q", want)
		}
	}

	values := CompleteAt("language ", 9)
	for _, want := range []string{string(LangZhHans), string(LangZhHant), string(LangJaJP), string(LangEnUS)} {
		if !containsValue(values.Matches, want) {
			t.Errorf("language completion missing %q: %v", want, values.Matches)
		}
	}
	if len(values.Matches) != 4 {
		t.Fatalf("language candidates = %v, want exactly zh-Hans, zh-Hant, ja-JP, and en-US", values.Matches)
	}

	for _, tc := range []struct {
		line  string
		caret int
		want  []string
	}{
		{"language en", 11, []string{string(LangEnUS)}},
		{"language zh", 11, []string{string(LangZhHans), string(LangZhHant)}},
		{"language zh-Hant", 16, []string{string(LangZhHant)}},
		{"language ja", 11, []string{string(LangJaJP)}},
		{"lang en", 7, []string{string(LangEnUS)}},
	} {
		comp := CompleteAt(tc.line, tc.caret)
		if len(comp.Matches) != len(tc.want) {
			t.Fatalf("%q matches = %v, want %v", tc.line, comp.Matches, tc.want)
		}
		for i, want := range tc.want {
			if comp.Matches[i] != want {
				t.Fatalf("%q matches = %v, want %v", tc.line, comp.Matches, tc.want)
			}
		}
	}

	next, caret := ApplyCompletion("language en", 11, CompleteAt("language en", 11))
	if next != "language en-US " || caret != 15 {
		t.Fatalf("applied = %q caret=%d, want %q caret=15", next, caret, "language en-US ")
	}
}

func TestCompletionNoMatchOnLongInput(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("example", 2000)
	if got := nearestSuggestion(long, []string{"example"}); got != "" {
		t.Fatalf("long nearest = %q, want empty", got)
	}
	comp := CompleteAt(long, len([]rune(long)))
	if len(comp.Matches) != 0 || comp.Suggestion != "" {
		t.Fatalf("long input produced matches=%v suggestion=%q", comp.Matches, comp.Suggestion)
	}
}

func TestCompletionClampsCaret(t *testing.T) {
	t.Parallel()
	for _, caret := range []int{-5, 0, 3, 99} {
		comp := CompleteAt("gi", caret)
		if comp.Start < 0 || comp.Start > 2 {
			t.Fatalf("caret=%d produced start=%d", caret, comp.Start)
		}
	}
}
