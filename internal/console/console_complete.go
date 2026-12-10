// 本文件提供控制台 Tab 补全的纯逻辑，候选生成、前缀匹配与最近建议都不依赖终端或游戏引擎
// 候选表按首词与后续词分层，重复结果按字典序输出，便于在无 TTY 的单测里直接断言
//
// This file provides the pure logic behind console Tab completion, including candidate generation, prefix matching, and nearest suggestions
// The catalog is layered by the first word and later words, and results are sorted for direct assertions in tests without a TTY
package console

import (
	"sort"
	"strings"

	"openfield/internal/permission"
)

// completionMaxCandidates 限制补全提示一次展示的候选数量
//
// completionMaxCandidates limits how many candidates one completion hint displays
const completionMaxCandidates = 8

// completionMaxDistance 定义短词最近建议允许的最大编辑距离
//
// completionMaxDistance is the maximum edit distance allowed for a nearest suggestion on short words
const completionMaxDistance = 3

// commandAliases 把命令别名归一到主命令，供候选表按主命令查表
//
// commandAliases normalizes command aliases to primary names so the catalog can be looked up by one key
var commandAliases = map[string]string{
	"?":           "help",
	"list":        "online",
	"acc":         "account",
	"status":      "tps",
	"exit":        "quit",
	"stop":        "quit",
	"lang":        "language",
	"perms":       "perm",
	"permissions": "perm",
}

// completionCatalog 描述每个主命令在第二个词位置可补全的取值
//
// completionCatalog describes the values that can be completed at the second word of each primary command
var completionCatalog = map[string][]string{
	"help":       {"give", "tp", "ls", "account", "photo", "tps", "debug", "language", "lang", "quit", "online", "acc", "photoreset", "status", "exit", "stop", "op", "deop", "perm", "perms", "permissions", "ping"},
	"online":     {},
	"give":       {"all"},
	"tp":         {"world", "channel", "ch", "list", "worlds", "scenes", "all"},
	"ls":         {"scene", "char", "item"},
	"account":    {"create", "add", "del", "delete", "rm", "change", "passwd", "pwd", "list", "ls"},
	"photo":      {"reset", "all"},
	"photoreset": {"all"},
	"op":         {},
	"deop":       {},
	"perm":       {"ls", "check", "node", "group", "help"},
	"ping":       {},
	"mute":       {},
	"unmute":     {},
	"tps":        {},
	"debug":      {"on", "off", "true", "false", "enable", "disable"},
	"language":   {string(LangZhHans), string(LangZhHant), string(LangJaJP), string(LangEnUS)},
	"quit":       {},
}

var permissionNodeCandidates = []string{
	permission.RootNodeID,
	permission.PermNodeID,
	permission.PermNodeAddNodeID,
	permission.PermNodeDelNodeID,
	permission.PermGroupAddNodeID,
	permission.PermGroupDelNodeID,
	permission.PermCheckAllNodeID,
	permission.AdminChatNodeID,
	permission.ChatMuteNodeID,
	permission.ChatUnmuteNodeID,
	permission.GiveNodeID,
	permission.TpNodeID,
	permission.AccountNodeID,
	permission.PhotoNodeID,
	permission.DebugNodeID,
	permission.OpNodeID,
	permission.OnlineNodeID,
	permission.LsNodeID,
	permission.TpsNodeID,
	permission.HelpNodeID,
	permission.PingNodeID,
	permission.PermCheckNodeID,
}

// permSubcommandCandidates 返回 perm 的子命令候选
//
// permSubcommandCandidates returns the perm subcommand candidates
var permSubcommandCandidates = []string{"ls", "check", "node", "group", "help"}

// permGroupSubcommandCandidates 返回 perm group 的子命令候选
//
// permGroupSubcommandCandidates returns the perm group subcommand candidates
var permGroupSubcommandCandidates = []string{"list", "show", "create", "delete", "node", "add", "del"}

// permNodeSubcommandCandidates 返回 perm node 与 perm group node 的子命令候选
//
// permNodeSubcommandCandidates returns the subcommand candidates of perm node and perm group node
var permNodeSubcommandCandidates = []string{"add", "del", "remove"}

// isGroupIDSubcommand 判断 perm group 的哪个子命令后面需要组标识参数
//
// isGroupIDSubcommand reports which perm group subcommands take a group ID argument
func isGroupIDSubcommand(word string) bool {
	switch strings.ToLower(word) {
	case "add", "del", "remove", "show", "info", "create", "delete", "drop":
		return true
	default:
		return false
	}
}

var muteDurationCandidates = []string{"10m", "1h", "1d", "forever"}

// giveTypeCandidates 返回 give 目标 UID 之后的类型候选，all 目标只支持道具形式
//
// giveTypeCandidates returns the type candidates after a give target UID, and the all target supports only the item form
func giveTypeCandidates(target string) []string {
	if strings.EqualFold(target, "all") {
		return []string{"item"}
	}
	return []string{"item", "char"}
}

// commandWords 返回全部可补全的首词，按字典序排列
//
// commandWords returns every completable first word in lexicographic order
func commandWords() []string {
	seen := make(map[string]struct{}, len(completionCatalog)+len(commandAliases))
	for name := range completionCatalog {
		seen[name] = struct{}{}
	}
	for alias := range commandAliases {
		seen[alias] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// subcommandWords 返回某个首词对应的后续候选，未知命令返回空切片
//
// subcommandWords returns later-word candidates for a first word, and an empty slice for unknown commands
func subcommandWords(first string) []string {
	name := strings.ToLower(strings.TrimSpace(first))
	if primary, ok := commandAliases[name]; ok {
		name = primary
	}
	values, ok := completionCatalog[name]
	if !ok {
		return nil
	}
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

// messageRenderer 按当前语言渲染一条查表文案，供补全提示复用控制台语言状态
//
// messageRenderer renders one lookup message in the current language so completion hints can reuse the console language state
type messageRenderer func(key string, args ...any) string

// CompleteAtWithGiveItems 在 give item 位置追加常用道具 ID 候选
// itemIDs 为空时行为与 CompleteAt 一致
//
// CompleteAtWithGiveItems adds common item ID candidates at the give item position
// An empty itemIDs slice keeps the result identical to CompleteAt
func CompleteAtWithGiveItems(line string, caret int, itemIDs []string) Completion {
	return completeAt(line, caret, itemIDs, nil)
}

// CompleteAtWithDynamicCandidates 在 give item 与权限组位置追加动态候选
// itemIDs 只作用于 give item 位置，groupIDs 只作用于 perm group 的组标识位置
//
// CompleteAtWithDynamicCandidates adds dynamic candidates at the give item and group positions
// itemIDs applies only to the give item position, and groupIDs only to group ID positions under perm group
func CompleteAtWithDynamicCandidates(line string, caret int, itemIDs, groupIDs []string) Completion {
	return completeAt(line, caret, itemIDs, groupIDs)
}

// Completion 描述一次补全的输入位置、匹配结果、公共前缀与最近建议
//
// Completion describes the input range, matches, common prefix, and nearest suggestion of one completion
type Completion struct {
	Word         string
	Start        int
	Matches      []string
	CommonPrefix string
	Suggestion   string
}

// CompleteAt 按 rune 下标解析光标前的文本并生成补全结果
// 首词位置给命令候选，第二词位置给子命令候选，give 的目标与类型位置给固定类型词
//
// CompleteAt parses the text before a rune-indexed caret and builds a completion result
// The first word offers command candidates, the second word offers subcommand candidates, and give target and type positions offer fixed type words
func CompleteAt(line string, caret int) Completion {
	return completeAt(line, caret, nil, nil)
}

// completeAt 是补全生成的内部实现
// giveItemIDs 只在 give item 位置追加，groupIDs 只在 perm group 的组标识位置追加
//
// completeAt is the internal completion builder
// giveItemIDs is appended only at the give item position, and groupIDs only at group ID positions under perm group
func completeAt(line string, caret int, giveItemIDs, groupIDs []string) Completion {
	runes := []rune(line)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	start := caret
	for start > 0 && !isSpace(runes[start-1]) {
		start--
	}
	word := string(runes[start:caret])
	tokens := strings.Fields(string(runes[:start]))
	var candidates []string
	switch {
	case len(tokens) == 0:
		candidates = commandWords()
	case len(tokens) == 1:
		candidates = subcommandWords(tokens[0])
	case len(tokens) == 2 && strings.EqualFold(tokens[0], "give"):
		candidates = giveTypeCandidates(tokens[1])
	case len(tokens) == 3 && strings.EqualFold(tokens[0], "give") && strings.EqualFold(tokens[2], "item"):
		candidates = append([]string{"all"}, giveItemIDs...)
	case len(tokens) == 2 && strings.EqualFold(tokens[0], "mute"):
		candidates = muteDurationCandidates
	case len(tokens) == 2 && strings.EqualFold(tokens[0], "perm"):
		switch strings.ToLower(tokens[1]) {
		case "group":
			candidates = permGroupSubcommandCandidates
		case "node":
			candidates = permNodeSubcommandCandidates
		}
	case len(tokens) == 3 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "node"):
		candidates = permNodeSubcommandCandidates
	case len(tokens) == 3 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "group") && strings.EqualFold(tokens[2], "node"):
		candidates = permNodeSubcommandCandidates
	case len(tokens) == 3 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "group") && isGroupIDSubcommand(tokens[2]):
		candidates = groupIDs
	case len(tokens) == 4 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "node") && (strings.EqualFold(tokens[2], "add") || strings.EqualFold(tokens[2], "del") || strings.EqualFold(tokens[2], "remove")):
		candidates = permissionNodeCandidates
	case len(tokens) == 4 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "group") && strings.EqualFold(tokens[2], "node") && (strings.EqualFold(tokens[3], "add") || strings.EqualFold(tokens[3], "del")):
		candidates = groupIDs
	case len(tokens) == 4 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "group") && isGroupIDSubcommand(tokens[2]):
		candidates = groupIDs
	case len(tokens) == 5 && strings.EqualFold(tokens[0], "perm") && strings.EqualFold(tokens[1], "group") && strings.EqualFold(tokens[2], "node") && (strings.EqualFold(tokens[3], "add") || strings.EqualFold(tokens[3], "del")):
		candidates = permissionNodeCandidates
	}

	result := Completion{Word: word, Start: start}
	if len(candidates) == 0 {
		return result
	}
	if word == "" {
		result.Matches = append([]string(nil), candidates...)
	} else {
		needle := strings.ToLower(word)
		for _, candidate := range candidates {
			if strings.HasPrefix(strings.ToLower(candidate), needle) {
				result.Matches = append(result.Matches, candidate)
			}
		}
	}
	if len(result.Matches) == 0 {
		result.Suggestion = nearestSuggestion(word, candidates)
		return result
	}
	result.CommonPrefix = commonPrefix(result.Matches)
	return result
}

// ApplyCompletion 把唯一匹配或更长的公共前缀写回当前词，返回新文本与新光标
// 多匹配且公共前缀不变时只更新提示，不改动输入
//
// ApplyCompletion writes the single match or a longer common prefix back into the current word and returns the new text and caret
// When several matches share no longer prefix, only the hint changes and the input stays as it is
func ApplyCompletion(line string, caret int, c Completion) (string, int) {
	runes := []rune(line)
	if c.Start < 0 || c.Start > len(runes) || caret < c.Start || caret > len(runes) {
		return line, caret
	}
	replacement := ""
	switch {
	case len(c.Matches) == 1:
		replacement = c.Matches[0] + " "
	case len(c.Matches) > 1 && len([]rune(c.CommonPrefix)) > len([]rune(c.Word)):
		replacement = c.CommonPrefix
	default:
		return line, caret
	}
	added := []rune(replacement)
	out := append([]rune(nil), runes[:c.Start]...)
	out = append(out, added...)
	out = append(out, runes[caret:]...)
	if len(out) > maxLineRunes {
		out = out[:maxLineRunes]
	}
	next := c.Start + len(added)
	if next > len(out) {
		next = len(out)
	}
	return string(out), next
}

// CompletionHint 按当前语言生成补全提示，候选过多时只展示前若干个
// render 为空时回落到英文，保证不依赖控制台实例的单测仍可直接调用
//
// CompletionHint builds a completion hint in the current language and truncates long candidate lists
// A nil render falls back to English so tests without a console instance can still call it directly
func CompletionHint(c Completion, renderer messageRenderer) string {
	if renderer == nil {
		renderer = func(key string, args ...any) string { return render(LangEnUS, key, args...) }
	}
	if len(c.Matches) > 1 {
		shown := c.Matches
		suffix := ""
		if len(shown) > completionMaxCandidates {
			shown = shown[:completionMaxCandidates]
			suffix = " ..."
		}
		return renderer("complete_candidates", strings.Join(shown, "  ")+suffix)
	}
	if c.Suggestion != "" {
		return renderer("complete_did_you_mean", c.Suggestion)
	}
	return ""
}

// commonPrefix 返回一组候选的最长公共前缀，比较时忽略大小写
//
// commonPrefix returns the longest shared prefix of candidates with case-insensitive comparison
func commonPrefix(values []string) string {
	if len(values) == 0 {
		return ""
	}
	first := []rune(values[0])
	loweredFirst := []rune(strings.ToLower(values[0]))
	limit := min(len(first), len(loweredFirst))
	for _, value := range values[1:] {
		other := []rune(strings.ToLower(value))
		n := 0
		for n < limit && n < len(other) && loweredFirst[n] == other[n] {
			n++
		}
		if n < limit {
			limit = n
		}
	}
	return string(first[:limit])
}

// nearestSuggestion 在候选表中找编辑距离最近的词，超出阈值时不返回建议
// 同距离时按字典序取靠前的候选，保证结果稳定
//
// nearestSuggestion finds the closest candidate by edit distance and stays silent past the threshold
// Equal distances are resolved by lexicographic order so the result stays stable
func nearestSuggestion(word string, candidates []string) string {
	if word == "" || len(candidates) == 0 {
		return ""
	}
	needle := []rune(strings.ToLower(word))
	limit := completionMaxDistance
	if len(needle) > 8 {
		limit = len(needle) / 2
		if limit > 6 {
			limit = 6
		}
	}
	best := ""
	bestDistance := limit + 1
	for _, candidate := range candidates {
		value := []rune(strings.ToLower(candidate))
		distance := editDistance(needle, value)
		if distance < bestDistance || (distance == bestDistance && distance <= limit && candidate < best) {
			best = candidate
			bestDistance = distance
		}
	}
	if bestDistance > limit {
		return ""
	}
	return best
}

// editDistance 计算两个 rune 序列之间的 Levenshtein 距离
//
// editDistance computes the Levenshtein distance between two rune slices
func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

// isSpace 判断 rune 是否为空白字符
//
// isSpace reports whether a rune is a whitespace character
func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f'
}
