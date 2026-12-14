// 本文件实现服务端本地控制台的命令分派，解析与标准输入循环解耦，便于单测直接调用 Execute
// 全部输出经 i18n.go 查表渲染，语言由构造参数或运行时 language 命令决定
//
// This file implements local server console dispatch, decoupled from the stdin loop so tests can call Execute directly
// All output is rendered through the i18n.go tables, with the language chosen at construction or by the runtime language command
package console

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"openfield/internal/game"
	"openfield/internal/netx"
)

// Target 定义控制台操作游戏引擎所需的最小抽象接口，降低模块耦合
//
// Target defines the minimal game engine operations required by the console to keep coupling low
type Target interface {
	OnlinePlayers() []game.OnlinePlayerInfo
	GrantItem(playerID, itemID uint32, count int64) (newTotal int64, pushedOnline bool, err error)
	GrantAllItems(playerID uint32, count int64) (kinds int, err error)
	TeleportPlayer(playerID, sceneID, channelID uint32) error
	TeleportWorld(playerID, sceneID uint32) error
	TeleportChannel(playerID, channelID uint32) error
	ListScenes(keyword, lang string) []game.SceneSummary
	ListCharacters(keyword, lang string) []game.CharacterSummary
	ListItems(keyword, lang string) []game.ItemSummary
	ResolveScene(query string) (game.SceneSummary, bool)
	SearchItems(keyword string, limit int) []game.ItemSummary
	CreateAccount(username, password string) (uid uint32, err error)
	DeleteAccount(uid uint32) (username string, kicked bool, err error)
	ChangeAccountPassword(uid uint32, newPassword string) (username string, kicked bool, err error)
	ListAccounts() ([]game.AccountSummary, error)
	GrantCharacters(uid uint32, charIDs []uint32) (game.CharacterGrantResult, error)
	ServerStats() game.ServerStats
	ResetPhotoQuota(playerID uint32) error
	MutePlayer(ctx context.Context, playerID uint32, duration time.Duration, forever bool) (game.MuteRecord, error)
	MutePlayerAs(ctx context.Context, actorUID, playerID uint32, duration time.Duration, forever bool) (game.MuteRecord, error)
	UnmutePlayer(ctx context.Context, playerID uint32) (bool, error)
	UnmutePlayerAs(ctx context.Context, actorUID, playerID uint32) (bool, error)
}

// Console 封装命令分派器与帮助文档
//
// Console encapsulates the command dispatcher and built-in help descriptions
type Console struct {
	target       Target
	lang         languageState
	permissions  PermissionService
	callbackMu   sync.RWMutex
	saverFunc    func(string) error
	listenerFunc func(Language)
}

// New 创建绑定目标游戏引擎的控制台实例
// 该构造函数按默认的 en-US 初始化，供不读取配置的调用方直接使用
//
// New creates a Console bound to target
// This constructor initializes the language to the en-US default for callers that do not read configuration
func New(target Target) *Console {
	return NewWithLanguage(target, string(LangEnUS))
}

// NewWithLanguage 创建控制台实例并按给定配置值设置初始语言
// 空串或未支持的值回落到 en-US，运行时 language 命令可覆盖该初始值
//
// NewWithLanguage creates a Console and sets the initial language from the given configuration value
// An empty or unsupported value falls back to en-US, and the runtime language command overrides this initial value
func NewWithLanguage(target Target, rawLanguage string) *Console {
	return &Console{target: target, lang: languageState{lang: ResolveLanguage(rawLanguage)}}
}

// SetLanguageSaver 注册语言切换后的持久化回调
// 回调参数为归一化后的 zh-Hans、zh-Hant 或 en-US，控制台不直接依赖文件系统
//
// SetLanguageSaver registers the persistence callback used after a language switch
// The callback receives the normalized zh-Hans, zh-Hant, or en-US value, keeping the console independent of the file system
func (c *Console) SetLanguageSaver(fn func(string) error) {
	c.callbackMu.Lock()
	defer c.callbackMu.Unlock()
	c.saverFunc = fn
}

func (c *Console) languageSaver() func(string) error {
	c.callbackMu.RLock()
	defer c.callbackMu.RUnlock()
	return c.saverFunc
}

func (c *Console) t(key string, args ...any) string {
	return render(c.lang.current(), key, args...)
}

// Run 从 r 持续读取用户输入并向 w 输出命令结果，收到 quit/exit 或 ctx 取消时优雅退出
// 输入直接来自终端文件时启用行编辑、补全与历史，其余输入沿用行扫描路径
//
// Run reads user input from r and writes command output to w until quit/exit, EOF, or ctx cancellation
// Input directly from a terminal file enables the line editor, completion, and history, while other inputs keep the line scanner path
func (c *Console) Run(ctx context.Context, r io.Reader, w io.Writer, onQuit func()) {
	fmt.Fprintln(w, c.t("console_ready"))
	if file, fd, ok := interactiveFile(r); ok {
		c.runRaw(ctx, r, file, fd, w, onQuit)
		return
	}
	c.runLines(ctx, r, w, onQuit)
}

func (c *Console) runLines(ctx context.Context, r io.Reader, w io.Writer, onQuit func()) {
	scanner := bufio.NewScanner(r)
	fmt.Fprint(w, consolePrompt)

	lines := make(chan string)
	go func() {
		defer close(lines)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case line, ok := <-lines:
			if !ok {
				return
			}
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
		}
	}
}

// Execute 以服务端本地控制台的最高权限解析并执行单行命令，返回展示文本以及是否请求退出服务端
//
// Execute parses and runs one command line with the local server console's privileged access, returning formatted output and whether shutdown was requested
func (c *Console) Execute(line string) (string, bool) {
	return c.execute(0, line)
}

// execute 按操作者身份分派单行命令，actorUID 为 0 表示服务端本地控制台
// 只有禁言与解除禁言需要操作者身份，其余命令沿用法不变
//
// execute dispatches one command line for the given actor, where a zero actorUID marks the local server console
// Only mute and unmute use the actor identity, and every other command keeps its previous behaviour
func (c *Console) execute(actorUID uint32, line string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return "", false
	}
	cmd := strings.ToLower(fields[0])
	args := fields[1:]

	switch cmd {
	case "help", "?":
		if len(args) > 0 {
			if text, ok := c.permissionHelp(args); ok {
				return text, false
			}
		}
		return c.cmdHelp(args), false
	case "online", "list":
		return c.cmdOnline(), false
	case "give":
		return c.cmdGive(args), false
	case "tp":
		return c.cmdTeleport(args), false
	case "ls":
		return c.cmdLS(args), false
	case "account", "acc":
		return c.cmdAccount(args), false
	case "photo":
		return c.cmdPhoto(args), false
	case "op":
		return c.cmdOp(args), false
	case "deop":
		return c.cmdDeop(args), false
	case "perm", "perms", "permissions":
		return c.cmdPerm(args), false
	case "mute":
		return c.cmdMute(args, actorUID), false
	case "unmute":
		return c.cmdUnmute(args, actorUID), false
	case "photoreset":
		return c.cmdPhoto(append([]string{"reset"}, args...)), false
	case "ping":
		return c.cmdPing(), false
	case "tps", "status":
		return c.cmdTPS(), false
	case "debug":
		return c.cmdDebug(args), false
	case "language", "lang":
		return c.cmdLanguage(args), false
	case "quit", "exit", "stop":
		return c.t("shutdown"), true
	default:
		return c.t("unknown_command", cmd), false
	}
}

func (c *Console) cmdHelp(args []string) string {
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "give":
			var b strings.Builder
			for _, key := range []string{
				"help_give_usage", "help_give_typed_usage", "help_give_char_usage",
				"help_give_valid_args", "help_give_uid", "help_give_item",
				"help_give_item_all", "help_give_count", "help_give_note", "help_give_char_note",
			} {
				b.WriteString(c.t(key) + "\n")
			}
			if common := c.target.SearchItems("", 15); len(common) > 0 {
				b.WriteString(c.t("help_give_common") + "\n")
				for _, it := range common {
					fmt.Fprintf(&b, "    %-7d %-18s [%s]\n", it.ID, displayOrDash(it.Name), it.Tag)
				}
			}
			b.WriteString(c.t("help_give_categories") + "\n")
			b.WriteString(c.t("help_give_examples"))
			return b.String()

		case "tp":
			var b strings.Builder
			for _, key := range []string{
				"help_tp_usage", "help_tp_world", "help_tp_channel", "help_tp_short",
				"help_tp_list", "help_tp_valid_args", "help_tp_uid", "help_tp_scene", "help_tp_channel_id",
			} {
				b.WriteString(c.t(key) + "\n")
			}
			if scenes := c.target.ListScenes("", string(c.lang.current())); len(scenes) > 0 {
				b.WriteString(c.t("help_tp_samples") + "\n")
				limit := len(scenes)
				if limit > 15 {
					limit = 15
				}
				for _, sc := range scenes[:limit] {
					fmt.Fprintf(&b, "    %-6d %-22s %s\n", sc.ID, displayOrDash(sc.DisplayName), sc.SceneName)
				}
				if len(scenes) > limit {
					b.WriteString(c.t("help_tp_more", len(scenes)))
				}
			}
			return strings.TrimRight(b.String(), "\n")

		case "ls":
			return strings.Join([]string{
				c.t("help_ls_usage"), c.t("help_ls_desc"), c.t("help_ls_scene"),
				c.t("help_ls_char"), c.t("help_ls_item"), c.t("help_ls_page"),
			}, "\n")

		case "online", "list":
			return c.t("help_online_usage") + "\n" + c.t("help_online_desc")

		case "account", "acc":
			return strings.Join([]string{
				c.t("help_account_usage"), c.t("help_account_create"), c.t("help_account_del"),
				c.t("help_account_change"), c.t("help_account_list"),
			}, "\n")

		case "tps", "status":
			return c.t("help_tps_usage") + "\n" + c.t("help_tps_desc")

		case "debug":
			return c.t("help_debug_usage") + "\n" + c.t("help_debug_desc")

		case "photo", "photoreset":
			return strings.Join([]string{
				c.t("help_photo_usage"), c.t("help_photo_all"), c.t("help_photo_uid"),
			}, "\n")

		case "quit", "exit", "stop":
			return c.t("help_quit_usage") + "\n" + c.t("help_quit_desc")

		case "language", "lang":
			return strings.Join([]string{
				c.t("help_language_usage"), c.t("help_language_values"), c.t("help_language_hant"), c.t("help_language_ja"), c.t("help_language_en"),
				c.t("help_language_save"), c.t("help_language_priority"),
			}, "\n")

		case "mute":
			return strings.Join([]string{c.t("help_mute_usage"), c.t("help_mute_desc")}, "\n")

		case "unmute":
			return strings.Join([]string{c.t("help_unmute_usage"), c.t("help_unmute_desc")}, "\n")

		case "ping":
			return strings.Join([]string{c.t("help_ping_usage"), c.t("help_ping_desc")}, "\n")

		default:
			return c.t("help_unknown", args[0])
		}
	}

	return strings.Join([]string{
		c.t("help_title"),
		c.t("help_help"), c.t("help_ping"), c.t("help_online"), c.t("help_give"), c.t("help_ls"),
		c.t("help_root_tp_world"), c.t("help_root_tp_channel"), c.t("help_root_tp_short"),
		c.t("help_account"), c.t("help_photo"), c.t("help_tps"),
		c.t("help_op"), c.t("help_deop"), c.t("help_perm"),
		c.t("help_mute"), c.t("help_unmute"),
		c.t("help_debug"), c.t("help_language"), c.t("help_quit"),
	}, "\n")
}

// cmdPhoto 重置照片墙每日上传限额，all 重置全服，正整数 UID 仅重置指定玩家
// 参数缺失、子命令错误或 UID 非法时返回用法提示而不调用目标方法
//
// cmdPhoto resets the photo wall daily upload quota, where all clears every player and a positive UID clears one player
// Missing arguments, an unknown subcommand, or an invalid UID return a usage hint without calling the target
func (c *Console) cmdPhoto(args []string) string {
	if len(args) != 2 || !strings.EqualFold(args[0], "reset") {
		return c.t("photo_usage")
	}
	playerID := uint32(0)
	scope := c.t("scope_all_players")
	if !strings.EqualFold(args[1], "all") {
		rawUID, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil || rawUID == 0 {
			return c.t("photo_invalid_uid", args[1])
		}
		playerID = uint32(rawUID)
		scope = fmt.Sprintf("uid=%d", playerID)
	}
	if err := c.target.ResetPhotoQuota(playerID); err != nil {
		return c.t("photo_failed", err)
	}
	return c.t("photo_reset_ok", scope)
}

func (c *Console) cmdDebug(args []string) string {
	var next bool
	if len(args) == 0 {
		next = !netx.DebugEnabled()
	} else {
		switch strings.ToLower(args[0]) {
		case "on", "true", "1", "enable":
			next = true
		case "off", "false", "0", "disable":
			next = false
		default:
			return c.t("debug_usage")
		}
	}
	netx.SetDebug(next)
	if next {
		return c.t("debug_on")
	}
	return c.t("debug_off")
}

func (c *Console) cmdPing() string {
	return c.t("ping_pong")
}

func (c *Console) cmdTPS() string {
	st := c.target.ServerStats()
	actual := st.ActualTPS
	if actual == 0 && st.TargetTPS > 0 {
		actual = float64(st.TargetTPS)
	}
	return strings.Join([]string{
		c.t("tps_line", actual, st.TargetTPS, st.AvgTickMs, st.MaxTickMs),
		c.t("tps_packet_line", st.PacketsPerSec, st.SyncInPerSec, st.SyncOutPerSec),
		c.t("tps_runtime_line", st.OnlinePlayers, st.ActiveChannels, st.Goroutines, st.HeapAllocMB, st.Uptime.Round(1000000000)),
	}, "\n")
}

func (c *Console) cmdOnline() string {
	players := c.target.OnlinePlayers()
	if len(players) == 0 {
		return c.t("online_empty")
	}
	var b strings.Builder
	b.WriteString(c.t("online_header", len(players)) + "\n")
	b.WriteString(c.t("online_columns") + "\n")
	for _, p := range players {
		fmt.Fprintf(&b, "  uid=%-8d name=%-16s world=%-5d ch=%-2d addr=%s\n",
			p.PlayerID, p.PlayerName, p.SceneID, p.ChannelID, p.RemoteAddr)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (c *Console) cmdScenes(args []string) string {
	kw := strings.Join(args, " ")
	scenes := c.target.ListScenes(kw, string(c.lang.current()))
	if len(scenes) == 0 {
		return c.t("scenes_empty", kw)
	}
	var b strings.Builder
	b.WriteString(c.t("scenes_header", len(scenes)) + "\n")
	b.WriteString(c.t("scenes_columns") + "\n")
	for _, sc := range scenes {
		fmt.Fprintf(&b, "  %-6d %-22s %s\n", sc.ID, displayOrDash(sc.DisplayName), sc.SceneName)
	}
	return strings.TrimRight(b.String(), "\n")
}

const lsPageSize = 20

// cmdLS 按场景、角色或道具分页查询静态表，页码缺省为 1
// 第二个参数为正整数时视为页码，否则视为关键词，此时第三个参数可选为正整数页码
//
// cmdLS paginates scenes, characters, or items and defaults the page to 1
// A positive second argument is a page number; otherwise it is a keyword and an optional positive third argument is the page
func (c *Console) cmdLS(args []string) string {
	if len(args) == 0 || len(args) > 3 {
		return c.t("ls_usage")
	}
	kind, ok := normalizeLSKind(args[0])
	if !ok {
		return c.t("ls_unknown_type", args[0])
	}
	keyword := ""
	page := 1
	rest := args[1:]
	if len(rest) > 0 {
		if n, ok := positiveInt(rest[0]); ok {
			page = n
			if len(rest) > 1 {
				return c.t("ls_usage")
			}
		} else {
			keyword = rest[0]
			if len(rest) > 1 {
				n, ok := positiveInt(rest[1])
				if !ok {
					return c.t("ls_invalid_page", rest[1])
				}
				page = n
			}
		}
	}

	switch kind {
	case "scene":
		rows := c.target.ListScenes(keyword, string(c.lang.current()))
		if len(rows) == 0 {
			return c.lsEmpty(kind, keyword)
		}
		pageRows, pages, ok := slicePage(rows, page)
		if !ok {
			return c.t("ls_page_out_of_range", page, pages)
		}
		var b strings.Builder
		b.WriteString(c.t("ls_header", c.t("ls_kind_scene"), page, pages, len(rows)) + "\n")
		b.WriteString(c.t("ls_columns_scene") + "\n")
		for _, sc := range pageRows {
			fmt.Fprintf(&b, "  %-6d %-22s %s\n", sc.ID, displayOrDash(sc.DisplayName), sc.SceneName)
		}
		return strings.TrimRight(b.String(), "\n")

	case "char":
		rows := c.target.ListCharacters(keyword, string(c.lang.current()))
		if len(rows) == 0 {
			return c.lsEmpty(kind, keyword)
		}
		pageRows, pages, ok := slicePage(rows, page)
		if !ok {
			return c.t("ls_page_out_of_range", page, pages)
		}
		var b strings.Builder
		b.WriteString(c.t("ls_header", c.t("ls_kind_char"), page, pages, len(rows)) + "\n")
		b.WriteString(c.t("ls_columns_char") + "\n")
		for _, ch := range pageRows {
			fmt.Fprintf(&b, "  %-6d %s\n", ch.ID, displayOrDash(ch.Name))
		}
		return strings.TrimRight(b.String(), "\n")

	default:
		rows := c.target.ListItems(keyword, string(c.lang.current()))
		if len(rows) == 0 {
			return c.lsEmpty(kind, keyword)
		}
		pageRows, pages, ok := slicePage(rows, page)
		if !ok {
			return c.t("ls_page_out_of_range", page, pages)
		}
		var b strings.Builder
		b.WriteString(c.t("ls_header", c.t("ls_kind_item"), page, pages, len(rows)) + "\n")
		b.WriteString(c.t("ls_columns_item") + "\n")
		for _, it := range pageRows {
			fmt.Fprintf(&b, "  %-8d %-24s [%s]\n", it.ID, displayOrDash(it.Name), it.Tag)
		}
		return strings.TrimRight(b.String(), "\n")
	}
}

func normalizeLSKind(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "scene", "scenes":
		return "scene", true
	case "char", "chars", "character", "characters":
		return "char", true
	case "item", "items":
		return "item", true
	default:
		return "", false
	}
}

func positiveInt(raw string) (int, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func slicePage[T any](rows []T, page int) ([]T, int, bool) {
	pages := (len(rows) + lsPageSize - 1) / lsPageSize
	if page < 1 || page > pages {
		return nil, pages, false
	}
	start := (page - 1) * lsPageSize
	end := min(start+lsPageSize, len(rows))
	return rows[start:end], pages, true
}

func (c *Console) lsEmpty(kind, keyword string) string {
	label := c.lsKindLabel(kind)
	if keyword == "" {
		return c.t("ls_empty_all", label)
	}
	return c.t("ls_empty", label, keyword)
}

func (c *Console) lsKindLabel(kind string) string {
	switch kind {
	case "scene":
		return c.t("ls_kind_scene")
	case "char":
		return c.t("ls_kind_char")
	default:
		return c.t("ls_kind_item")
	}
}

func (c *Console) cmdGive(args []string) string {
	if len(args) < 2 {
		return c.t("give_usage")
	}
	switch strings.ToLower(args[1]) {
	case "item":
		return c.giveItems(args[0], args[2:])
	case "char":
		return c.giveCharacters(args[0], args[2:])
	default:
		return c.giveLegacyItems(args)
	}
}

// giveLegacyItems 兼容纯数字道具语法 give <uid|all> <item_id|all> [amount]
//
// giveLegacyItems keeps the numeric item form give <uid|all> <item_id|all> [amount]
func (c *Console) giveLegacyItems(args []string) string {
	if len(args) < 2 || len(args) > 3 {
		return c.t("give_usage")
	}
	return c.giveItems(args[0], args[1:])
}

func (c *Console) giveItems(target string, rest []string) string {
	if len(rest) < 1 || len(rest) > 2 {
		return c.t("give_usage")
	}
	count := int64(1)
	var err error
	if len(rest) == 2 {
		count, err = strconv.ParseInt(rest[1], 10, 64)
		if err != nil || count <= 0 {
			return c.t("give_invalid_count", rest[1])
		}
	}

	// 道具位接受 all，表示配置表中的全部道具各发 count 件
	//
	// The item argument accepts all, meaning every configured item at count each
	allItems := strings.EqualFold(rest[0], "all")
	itemID := uint32(0)
	if !allItems {
		itemID64, parseErr := strconv.ParseUint(rest[0], 10, 32)
		if parseErr != nil || itemID64 == 0 {
			return c.t("give_invalid_item", rest[0])
		}
		itemID = uint32(itemID64)
	}

	if strings.EqualFold(target, "all") {
		players := c.target.OnlinePlayers()
		if len(players) == 0 {
			return c.t("give_no_players")
		}
		var b strings.Builder
		for _, p := range players {
			if allItems {
				kinds, grantErr := c.target.GrantAllItems(p.PlayerID, count)
				if grantErr != nil {
					b.WriteString(c.t("give_failed_line", p.PlayerID, grantErr) + "\n")
					continue
				}
				b.WriteString(c.t("give_ok_all_line", p.PlayerID, kinds, count) + "\n")
				continue
			}
			total, _, grantErr := c.target.GrantItem(p.PlayerID, itemID, count)
			if grantErr != nil {
				b.WriteString(c.t("give_failed_line", p.PlayerID, grantErr) + "\n")
			} else {
				b.WriteString(c.t("give_ok_item_line", p.PlayerID, itemID, count, total) + "\n")
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}

	uid64, err := strconv.ParseUint(target, 10, 32)
	if err != nil || uid64 == 0 {
		return c.t("give_invalid_uid", target)
	}

	if allItems {
		kinds, grantErr := c.target.GrantAllItems(uint32(uid64), count)
		if grantErr != nil {
			return c.t("give_all_failed", grantErr)
		}
		return c.t("give_all_ok", kinds, count, uid64)
	}

	total, online, err := c.target.GrantItem(uint32(uid64), itemID, count)
	if err != nil {
		return c.t("give_failed", err)
	}
	pushState := c.t("push_offline")
	if online {
		pushState = c.t("push_online")
	}
	return c.t("give_ok_item", itemID, count, uid64, total, pushState)
}

// giveCharacters 按 UID 添加一个或多个角色，拒绝 all 目标并复用 GrantCharacters 的账号与角色校验
//
// giveCharacters adds one or more characters by UID, rejects the all target, and reuses the account and character checks in GrantCharacters
func (c *Console) giveCharacters(target string, rawIDs []string) string {
	if strings.EqualFold(target, "all") {
		return c.t("give_char_all_unsupported")
	}
	if len(rawIDs) == 0 {
		return c.t("give_char_usage")
	}
	rawUID, err := strconv.ParseUint(target, 10, 32)
	if err != nil || rawUID == 0 {
		return c.t("give_invalid_uid", target)
	}
	uid := uint32(rawUID)
	ids := make([]uint32, 0, len(rawIDs))
	for _, raw := range rawIDs {
		rawID, parseErr := strconv.ParseUint(raw, 10, 32)
		if parseErr != nil || rawID == 0 {
			return c.t("give_char_invalid_id", raw)
		}
		ids = append(ids, uint32(rawID))
	}
	result, err := c.target.GrantCharacters(uid, ids)
	if err != nil {
		var grantErr *game.CharacterGrantError
		if errors.As(err, &grantErr) {
			if errors.Is(err, game.ErrAccountNotFound) {
				return c.t("give_char_unknown_uid", uid)
			}
			if errors.Is(err, game.ErrUnknownCharacterID) {
				return c.t("give_char_unknown_ids", c.formatCharacterIDs(grantErr.UnknownIDs))
			}
		}
		return c.t("give_char_failed", err)
	}
	summaryKey := "give_char_summary"
	if len(result.Added) > 0 {
		summaryKey = "give_char_summary_relogin"
	}
	names := c.characterNameMap()
	return c.t(summaryKey, uid, c.formatCharacterIDsWithNames(result.Added, names), c.formatCharacterIDsWithNames(result.Skipped, names))
}

// giveItemCompletionCandidates 为 give item 位置返回常用道具 ID 补全候选
// 当前词仍是 item 时返回空，保证 Tab 先把类型词补全完整
//
// giveItemCompletionCandidates returns common item ID candidates for the give item position
// It returns nothing while the current word is still item so Tab first completes the type word
func (c *Console) giveItemCompletionCandidates(line string) []string {
	fields := strings.Fields(line)
	if len(fields) < 3 || !strings.EqualFold(fields[0], "give") || !strings.EqualFold(fields[2], "item") {
		return nil
	}
	if !strings.HasSuffix(line, " ") && strings.EqualFold(fields[len(fields)-1], "item") {
		return nil
	}
	items := c.target.SearchItems("", 15)
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, strconv.FormatUint(uint64(item.ID), 10))
	}
	return out
}

func (c *Console) cmdTeleport(args []string) string {
	if len(args) == 0 {
		return c.t("tp_usage")
	}
	sub := strings.ToLower(args[0])
	switch sub {
	case "list", "worlds", "scenes":
		return c.cmdScenes(args[1:])
	case "world", "w":
		if len(args) != 3 {
			return c.t("tp_world_usage")
		}
		sc, ok := c.target.ResolveScene(args[2])
		if !ok {
			return c.t("tp_unknown_world", args[2])
		}
		return c.applyTeleportTargets(args[1], func(pid uint32) error {
			return c.target.TeleportWorld(pid, sc.ID)
		}, c.t("dest_world", sc.ID, displayOrDash(sc.DisplayName)))

	case "channel", "ch":
		if len(args) != 3 {
			return c.t("tp_channel_usage")
		}
		ch64, err := strconv.ParseUint(args[2], 10, 32)
		if err != nil || ch64 == 0 {
			return c.t("tp_invalid_channel", args[2])
		}
		chID := uint32(ch64)
		return c.applyTeleportTargets(args[1], func(pid uint32) error {
			return c.target.TeleportChannel(pid, chID)
		}, c.t("dest_channel", chID))

	default:
		if len(args) < 2 || len(args) > 3 {
			return c.t("tp_short_usage")
		}
		sc, ok := c.target.ResolveScene(args[1])
		if !ok {
			return c.t("tp_unknown_world", args[1])
		}
		if len(args) == 2 {
			return c.applyTeleportTargets(args[0], func(pid uint32) error {
				return c.target.TeleportWorld(pid, sc.ID)
			}, c.t("dest_world", sc.ID, displayOrDash(sc.DisplayName)))
		}
		ch64, err := strconv.ParseUint(args[2], 10, 32)
		if err != nil || ch64 == 0 {
			return c.t("tp_invalid_channel_short", args[2])
		}
		chID := uint32(ch64)
		return c.applyTeleportTargets(args[0], func(pid uint32) error {
			return c.target.TeleportPlayer(pid, sc.ID, chID)
		}, c.t("dest_world_channel", sc.ID, displayOrDash(sc.DisplayName), chID))
	}
}

func (c *Console) applyTeleportTargets(targetArg string, fn func(pid uint32) error, destDesc string) string {
	if strings.EqualFold(targetArg, "all") {
		players := c.target.OnlinePlayers()
		if len(players) == 0 {
			return c.t("tp_no_players")
		}
		var b strings.Builder
		for _, p := range players {
			if err := fn(p.PlayerID); err != nil {
				b.WriteString(c.t("tp_failed_line", p.PlayerID, err) + "\n")
			} else {
				b.WriteString(c.t("tp_ok_line", p.PlayerID, destDesc) + "\n")
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	uid64, err := strconv.ParseUint(targetArg, 10, 32)
	if err != nil || uid64 == 0 {
		return c.t("tp_invalid_uid", targetArg)
	}
	if err := fn(uint32(uid64)); err != nil {
		return c.t("tp_failed", err)
	}
	return c.t("tp_ok", uid64, destDesc)
}

// cmdLanguage 查看或切换控制台语言，参数缺省时只返回当前语言
// 未支持的参数不改变当前语言，并返回包含合法取值的提示
// 支持的参数先更新当前会话语言，再通过可选回调写回配置文件，失败时保留新语言并返回含原因的警告
//
// cmdLanguage shows or switches the console language, and returns the current language without an argument
// An unsupported argument leaves the current language unchanged and returns a hint listing valid values
// A supported argument updates the session language first and then writes it back through the optional callback, keeping the new language and returning a warning with the cause on failure
func (c *Console) cmdLanguage(args []string) string {
	if len(args) == 0 {
		return c.t("language_usage") + "\n" + c.t("language_current", c.lang.current())
	}
	raw := strings.TrimSpace(args[0])
	if !IsSupportedLanguage(raw) {
		return c.t("language_invalid", raw)
	}
	lang := ResolveLanguage(raw)
	c.lang.set(lang)
	c.notifyLanguage(lang)
	saver := c.languageSaver()
	if saver == nil {
		return c.t("language_switched", lang)
	}
	if err := saver(string(lang)); err != nil {
		return c.t("language_save_failed", lang, err)
	}
	return c.t("language_switched_saved", lang)
}

func displayOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func (c *Console) cmdAccount(args []string) string {
	if len(args) == 0 {
		return c.cmdHelp([]string{"account"})
	}
	sub := strings.ToLower(args[0])
	switch sub {
	case "create", "add":
		if len(args) < 3 {
			return c.t("account_create_usage")
		}
		uid, err := c.target.CreateAccount(args[1], args[2])
		if err != nil {
			return c.t("account_create_failed", err)
		}
		return c.t("account_created", args[1], uid)

	case "del", "delete", "rm":
		if len(args) < 2 {
			return c.t("account_del_usage")
		}
		rawUID, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil || rawUID == 0 {
			return c.t("account_invalid_uid", args[1])
		}
		uid := uint32(rawUID)
		username, kicked, err := c.target.DeleteAccount(uid)
		if err != nil {
			return c.t("account_del_failed", err)
		}
		if kicked {
			return c.t("account_deleted_kicked", uid, username)
		}
		return c.t("account_deleted", uid, username)

	case "change", "passwd", "pwd":
		if len(args) < 3 {
			return c.t("account_change_usage")
		}
		rawUID, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil || rawUID == 0 {
			return c.t("account_invalid_uid", args[1])
		}
		uid := uint32(rawUID)
		username, kicked, err := c.target.ChangeAccountPassword(uid, args[2])
		if err != nil {
			return c.t("account_change_failed", err)
		}
		if kicked {
			return c.t("account_changed_kicked", uid, username)
		}
		return c.t("account_changed", uid, username)

	case "list", "ls":
		list, err := c.target.ListAccounts()
		if err != nil {
			return c.t("account_list_failed", err)
		}
		if len(list) == 0 {
			return c.t("account_no_entries")
		}
		var b strings.Builder
		b.WriteString(c.t("account_header", len(list)) + "\n")
		b.WriteString(c.t("account_columns") + "\n")
		for _, a := range list {
			state := c.t("account_state_offline")
			if a.Online {
				state = c.t("account_state_online")
			}
			pwd := c.t("account_pwd_set")
			if !a.HasPassword {
				pwd = c.t("account_pwd_none")
			}
			fmt.Fprintf(&b, "  uid=%-7d email=%-24s password=%-4s status=%s\n", a.UID, a.Username, pwd, state)
		}
		return strings.TrimRight(b.String(), "\n")

	default:
		return c.t("account_unknown_sub", sub)
	}
}

func (c *Console) formatCharacterIDs(ids []uint32) string {
	return c.formatCharacterIDsWithNames(ids, nil)
}

func (c *Console) characterNameMap() map[uint32]string {
	rows := c.target.ListCharacters("", string(c.lang.current()))
	if len(rows) == 0 {
		return nil
	}
	names := make(map[uint32]string, len(rows))
	for _, row := range rows {
		if name := strings.TrimSpace(row.Name); name != "" {
			names[row.ID] = name
		}
	}
	return names
}

func (c *Console) formatCharacterIDsWithNames(ids []uint32, names map[uint32]string) string {
	if len(ids) == 0 {
		return c.t("give_char_none")
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		text := strconv.FormatUint(uint64(id), 10)
		if name := strings.TrimSpace(names[id]); name != "" {
			text = fmt.Sprintf("%s (%s)", text, name)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}
