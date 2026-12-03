// 本文件实现 OpenField 的交互式服务端命令行控制台，支持 help、give、online、tp（切世界/切频道）、scenes、items、photo（重置照片墙每日上传限额）与 quit 等管理指令
// 指令解析与标准输入循环解耦，便于单元测试直接调用 Execute 验证全部命令行为
//
// This file implements the OpenField interactive server console supporting help, give, online, tp (world/channel), scenes, items, photo (photo wall daily upload quota reset), and quit commands
// Command execution is decoupled from stdin reading so unit tests can exercise all commands directly via Execute
package console

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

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
	ListScenes(keyword string) []game.SceneSummary
	ResolveScene(query string) (game.SceneSummary, bool)
	SearchItems(keyword string, limit int) []game.ItemSummary
	CreateAccount(username, password string) (uid uint32, err error)
	DeleteAccount(uid uint32) (username string, kicked bool, err error)
	ChangeAccountPassword(uid uint32, newPassword string) (username string, kicked bool, err error)
	ListAccounts() ([]game.AccountSummary, error)
	ServerStats() game.ServerStats
	ResetPhotoQuota(playerID uint32) error
}

// Console 封装命令分派器与帮助文档
//
// Console encapsulates the command dispatcher and built-in help descriptions
type Console struct {
	target Target
}

// New 创建绑定目标游戏引擎的控制台实例
//
// New creates a Console bound to target
func New(target Target) *Console {
	return &Console{target: target}
}

// Run 从 r 持续读取用户输入并向 w 输出命令结果，收到 quit/exit 或 ctx 取消时优雅退出
//
// Run reads lines from r and writes command output to w until quit/exit, EOF, or ctx cancellation
func (c *Console) Run(ctx context.Context, r io.Reader, w io.Writer, onQuit func()) {
	scanner := bufio.NewScanner(r)
	fmt.Fprintln(w, "[console] 交互式控制台已就绪，输入 'help' 查看可用命令 / Interactive console ready. Type 'help' to list available commands.")
	fmt.Fprint(w, "openfield> ")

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
			fmt.Fprint(w, "openfield> ")
		}
	}
}

// Execute 解析并执行单行控制台命令，返回展示文本以及是否请求退出服务端
//
// Execute parses and runs a single console command line, returning formatted output and whether shutdown was requested
func (c *Console) Execute(line string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return "", false
	}
	cmd := strings.ToLower(fields[0])
	args := fields[1:]

	switch cmd {
	case "help", "?":
		return c.cmdHelp(args), false
	case "online", "list":
		return c.cmdOnline(), false
	case "give":
		return c.cmdGive(args), false
	case "tp":
		return c.cmdTeleport(args), false
	case "scenes", "worlds":
		return c.cmdScenes(args), false
	case "items", "find":
		return c.cmdItems(args), false
	case "account", "acc":
		return c.cmdAccount(args), false
	case "photo":
		return c.cmdPhoto(args), false
	case "photoreset":
		return c.cmdPhoto(append([]string{"reset"}, args...)), false
	case "tps", "status":
		return c.cmdTPS(), false
	case "debug":
		return c.cmdDebug(args), false
	case "quit", "exit", "stop":
		return "正在关闭 OpenField 服务端 / Shutting down OpenField server...", true
	default:
		return fmt.Sprintf("未知命令 %q，输入 'help' 查看用法 / Unknown command %q. Type 'help' for usage.", cmd, cmd), false
	}
}

func (c *Console) cmdHelp(args []string) string {
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "give":
			var b strings.Builder
			b.WriteString("用法 / Usage: give <uid|all> <item_id|all> [count]\n")
			b.WriteString("  合法参数 / Valid arguments:\n")
			b.WriteString("    <uid|all>  : 玩家数字 UID（可用 online 查看）或 all（全体在线玩家） / Numeric player UID (see 'online') or all (all online players)\n")
			b.WriteString("    <item_id>  : 道具数字 ID（可用 items [关键词|分类] 检索全部 11,206 个道具） / Numeric item ID (use 'items [keyword|category]' to search all 11,206 items)\n")
			b.WriteString("                 填 all 表示配置表中的全部道具，每件各发 count 个 / 'all' grants every configured item at count each\n")
			b.WriteString("    [count]    : 正整数数量，默认 1 / Positive integer quantity, defaults to 1\n")
			b.WriteString("  说明 / Note: 发放后自动写入数据库并实时推送 1400 PackNotice；若道具对应角色会自动解锁角色 / Grants are saved to the database and push a 1400 PackNotice in real time; a matching character is unlocked automatically\n")
			if common := c.target.SearchItems("", 15); len(common) > 0 {
				b.WriteString("  常用货币与道具 ID（来自本地 Item.bytes） / Common currency and item IDs (from local Item.bytes):\n")
				for _, it := range common {
					fmt.Fprintf(&b, "    %-7d %-18s [%s]\n", it.ID, displayOrDash(it.Name), it.Tag)
				}
			}
			b.WriteString("  常用分类检索示例 / Category examples: items currency / items fashion / items weapon / items 抽卡")
			return b.String()

		case "tp":
			var b strings.Builder
			b.WriteString("用法 / Usage:\n")
			b.WriteString("  tp world <uid|all> <scene_id|世界名>    传送玩家到指定世界（保持当前频道） / Teleport players to a world (keeps current channel)\n")
			b.WriteString("  tp channel <uid|all> <channel_id>       仅切换玩家频道（保持当前世界不变，别名 tp ch） / Switch player channel only (keeps current world; alias: tp ch)\n")
			b.WriteString("  tp <uid|all> <scene_id|世界名> [ch_id]  简写：同时指定世界与可选频道 / Shorthand: set world and optional channel together\n")
			b.WriteString("  tp list [关键词]                        列出可用世界列表（同 scenes 命令） / List available worlds (same as scenes)\n")
			b.WriteString("  合法参数 / Valid arguments:\n")
			b.WriteString("    <uid|all>           : 玩家数字 UID 或 all（全体在线玩家） / Numeric player UID or all (all online players)\n")
			b.WriteString("    <scene_id|世界名>   : 世界数字 ID（如 9999、100、1、2）或名称关键词（如 罗塔、樱庭） / Numeric world ID (e.g. 9999, 100, 1, 2) or a name keyword (e.g. 罗塔, 樱庭)\n")
			b.WriteString("    <channel_id>        : 正整数频道号（如 1、2、3） / Positive integer channel ID (e.g. 1, 2, 3)\n")
			if scenes := c.target.ListScenes(""); len(scenes) > 0 {
				b.WriteString("  部分可传送世界（输入 scenes 查看全部） / Sample teleportable worlds (type 'scenes' to see all):\n")
				limit := len(scenes)
				if limit > 15 {
					limit = 15
				}
				for _, sc := range scenes[:limit] {
					fmt.Fprintf(&b, "    %-6d %-22s %s\n", sc.ID, displayOrDash(sc.DisplayName), sc.SceneName)
				}
				if len(scenes) > limit {
					fmt.Fprintf(&b, "    ... 输入 'scenes [关键词]' 浏览全部 %d 个世界 / type 'scenes [keyword]' to browse all %d worlds", len(scenes), len(scenes))
				}
			}
			return strings.TrimRight(b.String(), "\n")

		case "scenes", "worlds":
			return strings.Join([]string{
				"用法 / Usage: scenes [关键词]   （别名 / alias: worlds, tp list）",
				"  列出所有合法可传送世界的 ID、中文名与内部场景名，可按关键词筛选（如 scenes 樱庭 / scenes 9999） / List all valid teleportable worlds with ID, display name, and internal scene name; filter by keyword (e.g. scenes 樱庭 / scenes 9999)",
			}, "\n")

		case "items", "find":
			return strings.Join([]string{
				"用法 / Usage: items [关键词|分类] [数量上限]   （别名 / alias: find）",
				"  检索本地静态表中的合法道具 ID，默认返回最多 25 条；不填参数时列出常用货币与体力类道具 / Search valid item IDs in the local static table; returns up to 25 results, or common currency and stamina items when no keyword is given",
				"  可用分类关键词 / Category keywords: currency, weapon, armor, fashion, material, furniture, food, poster, pet, head, dyestuff, expbook",
				"  示例 / Examples: items currency / items 抽卡 / items fashion 30",
			}, "\n")

		case "online", "list":
			return strings.Join([]string{
				"用法 / Usage: online   （别名 / alias: list）",
				"  列出当前所有已登录在线玩家的 UID、昵称、世界 ID、频道号与连接地址 / List all logged-in online players with UID, nickname, world ID, channel ID, and connection address",
			}, "\n")

		case "account", "acc":
			return strings.Join([]string{
				"用法 / Usage:",
				"  account create <email> <password>        创建登录邮箱账号并分配 UID（密码 4–128 位；游戏内昵称独立且可改） / Create a login account and assign a UID (password 4–128 chars; the in-game nickname is separate and editable)",
				"  account del <uid>                        按 UID 删除指定账号并踢下其在线会话（别名 delete / rm） / Delete an account by UID and kick its online session (alias: delete / rm)",
				"  account change <uid> <new_password>      按 UID 修改账号密码、作废旧令牌并踢下在线会话（别名 passwd / pwd） / Change an account password by UID, revoke old tokens, and kick the online session (alias: passwd / pwd)",
				"  account list                             列出全部已注册账号的 UID、登录邮箱与在线状态（别名 ls） / List all registered accounts with UID, login email, and online status (alias: ls)",
			}, "\n")

		case "tps", "status":
			return strings.Join([]string{
				"用法 / Usage: tps   （别名 / alias: status）",
				"  查看场景同步循环实时 TPS、单 tick 耗时（ms）、1203/1206 包速率、在线人数、活跃频道、协程数与堆内存 / Show real-time scene sync TPS, per-tick time (ms), 1203/1206 packet rates, online players, active channels, goroutines, and heap usage",
			}, "\n")

		case "debug":
			return strings.Join([]string{
				"用法 / Usage: debug [on|off]",
				"  实时开关全量报文调试日志（输出包括 1007/1008 心跳、1203/1206 移动同步、1208 场景广播与 2201-2204 日志服在内的所有完整报文）；不带参数时切换当前状态 / Toggle full packet logging (all complete packets including 1007/1008 heartbeats, 1203/1206 movement sync, 1208 scene broadcasts, and 2201-2204 log-server traffic); no argument toggles the current state",
			}, "\n")

		case "photo", "photoreset":
			return strings.Join([]string{
				"用法 / Usage: photo reset <uid|all>   （简写 / alias: photoreset <uid|all>）",
				"  all       : 重置全服所有玩家的照片墙每日上传限额 / Reset the photo wall daily upload quota for every player",
				"  <uid>     : 正整数玩家 UID（可用 online 查看），仅重置该玩家的每日上传限额 / Numeric player UID (see 'online'); reset the daily upload quota for that player only",
			}, "\n")

		case "quit", "exit", "stop":
			return strings.Join([]string{
				"用法 / Usage: quit   （别名 / alias: exit, stop）",
				"  优雅关闭 OpenField 服务端并释放端口与数据库连接 / Gracefully shut down the OpenField server and release ports and database connections",
			}, "\n")

		default:
			return fmt.Sprintf("没有 %q 的帮助条目，输入 'help' 查看全部命令 / No help entry for %q. Type 'help' to see all commands.", args[0], args[0])
		}
	}

	return strings.Join([]string{
		"OpenField 控制台命令 / OpenField Console Commands:",
		"  help [cmd]                               查看全部命令或详细参数与合法值列表（如 help give / help tp） / Show all commands or detailed help for one command",
		"  online                                   查看当前在线玩家 UID、世界与频道 / List online players with UID, world, and channel",
		"  give <uid|all> <item_id|all> [count]     向玩家发放道具或全部道具并落库推送 1400 PackNotice / Grant items or all items to a player, save to db, and push a 1400 PackNotice",
		"  items [关键词|分类] [上限]               检索合法道具 ID（不填列出常用货币/抽卡券） / Search valid item IDs (no argument lists common currency and gacha tickets)",
		"  tp world <uid|all> <scene_id|世界名>     传送玩家到指定世界（保持当前频道） / Teleport players to a world (keeps current channel)",
		"  tp channel <uid|all> <channel_id>        仅切换玩家频道（保持当前世界，别名 tp ch） / Switch player channel only (keeps current world; alias: tp ch)",
		"  tp <uid|all> <scene_id|世界名> [ch_id]   简写：传送到指定世界并可选指定频道 / Shorthand: teleport to a world with an optional channel",
		"  scenes [关键词]                          列出全部合法可传送世界（别名 worlds / tp list） / List all valid teleportable worlds (alias: worlds / tp list)",
		"  account create/del/change/list ...       管理合法登录账号与密码（输入 help account 查看详情） / Manage login accounts and passwords (type 'help account' for details)",
		"  photo reset <uid|all>                    重置照片墙每日上传限额（all 为全服，简写 photoreset） / Reset the photo wall daily upload quota (all = every player; alias: photoreset)",
		"  tps                                      查看实时同步 TPS、tick 耗时、包速率与内存占用（别名 status） / Show live sync TPS, tick time, packet rates, and memory usage (alias: status)",
		"  debug [on|off]                           实时开关全量报文调试日志（显示全部收发报文） / Toggle full packet logging (shows all inbound/outbound packets)",
		"  quit                                     优雅关闭服务端 / Gracefully shut down the server",
	}, "\n")
}

// cmdPhoto 重置照片墙每日上传限额，all 重置全服，正整数 UID 仅重置指定玩家
// 参数缺失、子命令错误或 UID 非法时返回用法提示而不调用目标方法
//
// cmdPhoto resets the photo wall daily upload quota, where all clears every player and a positive UID clears one player
// Missing arguments, an unknown subcommand, or an invalid UID return a usage hint without calling the target
func (c *Console) cmdPhoto(args []string) string {
	if len(args) != 2 || !strings.EqualFold(args[0], "reset") {
		return "用法 / Usage: photo reset <uid|all>  （或 / or 'photoreset <uid|all>'）"
	}
	playerID := uint32(0)
	scope := "all players"
	if !strings.EqualFold(args[1], "all") {
		rawUID, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil || rawUID == 0 {
			return fmt.Sprintf("无效的 uid %q：必须是正整数或 'all' / Invalid uid %q: must be a positive integer or 'all'", args[1], args[1])
		}
		playerID = uint32(rawUID)
		scope = fmt.Sprintf("uid=%d", playerID)
	}
	if err := c.target.ResetPhotoQuota(playerID); err != nil {
		return fmt.Sprintf("重置照片墙上传限额失败 / Reset photo quota failed: %v", err)
	}
	return fmt.Sprintf("已重置 %s 的照片墙每日上传限额 / Reset photo wall daily upload quota for %s", scope, scope)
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
			return "用法 / Usage: debug [on|off]"
		}
	}
	netx.SetDebug(next)
	if next {
		return "报文调试日志已开启 / Debug packet logging: ON (all inbound/outbound packets will be logged)"
	}
	return "报文调试日志已关闭 / Debug packet logging: OFF"
}

func (c *Console) cmdTPS() string {
	st := c.target.ServerStats()
	actual := st.ActualTPS
	if actual == 0 && st.TargetTPS > 0 {
		actual = float64(st.TargetTPS)
	}
	return strings.Join([]string{
		fmt.Sprintf("场景同步 TPS / Scene Sync TPS : %.1f / %d  (avg=%.3fms max=%.3fms)", actual, st.TargetTPS, st.AvgTickMs, st.MaxTickMs),
		fmt.Sprintf("包速率 / Packet Rate : total=%.1f pkt/s  1203_in=%.1f/s  1206_out=%.1f/s", st.PacketsPerSec, st.SyncInPerSec, st.SyncOutPerSec),
		fmt.Sprintf("运行状态 / Runtime : online=%d  channels=%d  goroutines=%d  heap=%.2fMB  uptime=%s",
			st.OnlinePlayers, st.ActiveChannels, st.Goroutines, st.HeapAllocMB, st.Uptime.Round(1000000000)),
	}, "\n")
}

func (c *Console) cmdOnline() string {
	players := c.target.OnlinePlayers()
	if len(players) == 0 {
		return "当前没有在线玩家 / No players currently online."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "在线玩家 / Online players (%d):\n", len(players))
	b.WriteString("  uid / 玩家ID  name / 昵称  world / 世界  ch / 频道  addr / 地址\n")
	for _, p := range players {
		fmt.Fprintf(&b, "  uid=%-8d name=%-16s world=%-5d ch=%-2d addr=%s\n",
			p.PlayerID, p.PlayerName, p.SceneID, p.ChannelID, p.RemoteAddr)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (c *Console) cmdScenes(args []string) string {
	kw := strings.Join(args, " ")
	scenes := c.target.ListScenes(kw)
	if len(scenes) == 0 {
		return fmt.Sprintf("没有匹配 %q 的世界 / No scenes matched %q.", kw, kw)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "世界 / Scenes (%d):\n", len(scenes))
	b.WriteString("  ID / 世界ID  名称 / Display Name       内部场景 / Scene Name\n")
	for _, sc := range scenes {
		fmt.Fprintf(&b, "  %-6d %-22s %s\n", sc.ID, displayOrDash(sc.DisplayName), sc.SceneName)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (c *Console) cmdItems(args []string) string {
	kw := ""
	limit := 25
	if len(args) >= 1 {
		kw = args[0]
	}
	if len(args) >= 2 {
		if n, err := strconv.Atoi(args[1]); err == nil && n > 0 {
			limit = n
		}
	}
	items := c.target.SearchItems(kw, limit)
	if len(items) == 0 {
		return fmt.Sprintf("没有匹配 %q 的道具（请确认已加载本地 Item.bytes） / No items matched %q (make sure local Item.bytes is loaded).", kw, kw)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "道具 / Items (%d shown):\n", len(items))
	b.WriteString("  ID / 道具ID  名称 / Name                标签 / Tag\n")
	for _, it := range items {
		fmt.Fprintf(&b, "  %-8d %-24s [%s]\n", it.ID, displayOrDash(it.Name), it.Tag)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (c *Console) cmdGive(args []string) string {
	if len(args) < 2 || len(args) > 3 {
		return "用法 / Usage: give <uid|all> <item_id|all> [count]  （输入 'help give' 或 'items' 查看合法道具 ID / type 'help give' or 'items' for valid item IDs）"
	}

	count := int64(1)
	var err error
	if len(args) == 3 {
		count, err = strconv.ParseInt(args[2], 10, 64)
		if err != nil || count <= 0 {
			return fmt.Sprintf("无效数量 / Invalid count: %q (must be a positive integer)", args[2])
		}
	}

	// 道具位接受 all，表示配置表中的全部道具各发 count 件
	//
	// The item argument accepts all, meaning every configured item at count each
	allItems := strings.EqualFold(args[1], "all")
	itemID := uint32(0)
	if !allItems {
		itemID64, parseErr := strconv.ParseUint(args[1], 10, 32)
		if parseErr != nil || itemID64 == 0 {
			return fmt.Sprintf("无效的 item_id / Invalid item_id: %q (use 'all' for every item, or 'items <keyword>' to find item IDs)", args[1])
		}
		itemID = uint32(itemID64)
	}

	if strings.EqualFold(args[0], "all") {
		players := c.target.OnlinePlayers()
		if len(players) == 0 {
			return "没有可发放道具的在线玩家 / No online players to grant items to."
		}
		var b strings.Builder
		for _, p := range players {
			if allItems {
				kinds, grantErr := c.target.GrantAllItems(p.PlayerID, count)
				if grantErr != nil {
					fmt.Fprintf(&b, "  uid=%d 发放失败 / failed: %v\n", p.PlayerID, grantErr)
					continue
				}
				fmt.Fprintf(&b, "  uid=%d 已发放 %d 种道具 / granted %d item kinds x%d\n", p.PlayerID, kinds, kinds, count)
				continue
			}
			total, _, grantErr := c.target.GrantItem(p.PlayerID, itemID, count)
			if grantErr != nil {
				fmt.Fprintf(&b, "  uid=%d 发放失败 / failed: %v\n", p.PlayerID, grantErr)
			} else {
				fmt.Fprintf(&b, "  uid=%d 已发放道具 / granted item %d x%d (total=%d)\n", p.PlayerID, itemID, count, total)
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}

	uid64, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || uid64 == 0 {
		return fmt.Sprintf("无效的 uid / Invalid uid: %q (use a numeric UID or 'all')", args[0])
	}

	if allItems {
		kinds, grantErr := c.target.GrantAllItems(uint32(uid64), count)
		if grantErr != nil {
			return fmt.Sprintf("发放失败 / give failed: %v", grantErr)
		}
		return fmt.Sprintf("已发放 / Granted %d item kinds x%d to uid=%d", kinds, count, uid64)
	}

	total, online, err := c.target.GrantItem(uint32(uid64), itemID, count)
	if err != nil {
		return fmt.Sprintf("发放失败 / give failed: %v", err)
	}
	pushState := "离线，已入库 / offline (saved to db)"
	if online {
		pushState = "在线，已推送 1400 PackNotice / online (pushed 1400 PackNotice)"
	}
	return fmt.Sprintf("已发放道具 / Granted item %d x%d to uid=%d (new total=%d, %s)", itemID, count, uid64, total, pushState)
}

func (c *Console) cmdTeleport(args []string) string {
	if len(args) == 0 {
		return "用法 / Usage: tp world <uid|all> <scene_id|name> | tp channel <uid|all> <channel_id> | tp list [keyword]"
	}
	sub := strings.ToLower(args[0])
	switch sub {
	case "list", "worlds", "scenes":
		return c.cmdScenes(args[1:])
	case "world", "w":
		if len(args) != 3 {
			return "用法 / Usage: tp world <uid|all> <scene_id|世界名>"
		}
		sc, ok := c.target.ResolveScene(args[2])
		if !ok {
			return fmt.Sprintf("未知世界 %q，输入 'scenes' 查看合法世界 / Unknown world %q. Type 'scenes' to list valid worlds.", args[2], args[2])
		}
		return c.applyTeleportTargets(args[1], func(pid uint32) error {
			return c.target.TeleportWorld(pid, sc.ID)
		}, fmt.Sprintf("世界 / world %d (%s)", sc.ID, displayOrDash(sc.DisplayName)))

	case "channel", "ch":
		if len(args) != 3 {
			return "用法 / Usage: tp channel <uid|all> <channel_id>"
		}
		ch64, err := strconv.ParseUint(args[2], 10, 32)
		if err != nil || ch64 == 0 {
			return fmt.Sprintf("无效的 channel_id / Invalid channel_id: %q (must be a positive integer)", args[2])
		}
		chID := uint32(ch64)
		return c.applyTeleportTargets(args[1], func(pid uint32) error {
			return c.target.TeleportChannel(pid, chID)
		}, fmt.Sprintf("频道 / channel %d", chID))

	default:
		if len(args) < 2 || len(args) > 3 {
			return "用法 / Usage: tp <uid|all> <scene_id|世界名> [channel_id]  （或 / or 'tp world' / 'tp channel'）"
		}
		sc, ok := c.target.ResolveScene(args[1])
		if !ok {
			return fmt.Sprintf("未知世界 %q，输入 'scenes' 查看合法世界 / Unknown world %q. Type 'scenes' to list valid worlds.", args[1], args[1])
		}
		if len(args) == 2 {
			return c.applyTeleportTargets(args[0], func(pid uint32) error {
				return c.target.TeleportWorld(pid, sc.ID)
			}, fmt.Sprintf("世界 / world %d (%s)", sc.ID, displayOrDash(sc.DisplayName)))
		}
		ch64, err := strconv.ParseUint(args[2], 10, 32)
		if err != nil || ch64 == 0 {
			return fmt.Sprintf("无效的 channel_id / Invalid channel_id: %q", args[2])
		}
		chID := uint32(ch64)
		return c.applyTeleportTargets(args[0], func(pid uint32) error {
			return c.target.TeleportPlayer(pid, sc.ID, chID)
		}, fmt.Sprintf("世界 / world %d (%s) 频道 / channel %d", sc.ID, displayOrDash(sc.DisplayName), chID))
	}
}

func (c *Console) applyTeleportTargets(targetArg string, fn func(pid uint32) error, destDesc string) string {
	if strings.EqualFold(targetArg, "all") {
		players := c.target.OnlinePlayers()
		if len(players) == 0 {
			return "没有可传送的在线玩家 / No online players to teleport."
		}
		var b strings.Builder
		for _, p := range players {
			if err := fn(p.PlayerID); err != nil {
				fmt.Fprintf(&b, "  uid=%d 传送失败 / failed: %v\n", p.PlayerID, err)
			} else {
				fmt.Fprintf(&b, "  uid=%d 已传送至 / teleported to %s\n", p.PlayerID, destDesc)
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	uid64, err := strconv.ParseUint(targetArg, 10, 32)
	if err != nil || uid64 == 0 {
		return fmt.Sprintf("无效的 uid / Invalid uid: %q (use a numeric UID or 'all')", targetArg)
	}
	if err := fn(uint32(uid64)); err != nil {
		return fmt.Sprintf("传送失败 / tp failed: %v", err)
	}
	return fmt.Sprintf("已传送 / Teleported uid=%d to %s", uid64, destDesc)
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
			return "用法 / Usage: account create <email> <password>"
		}
		uid, err := c.target.CreateAccount(args[1], args[2])
		if err != nil {
			return fmt.Sprintf("创建账号失败 / Create account failed: %v", err)
		}
		return fmt.Sprintf("已创建账号 / Created account email=%q (uid=%d).", args[1], uid)

	case "del", "delete", "rm":
		if len(args) < 2 {
			return "用法 / Usage: account del <uid>"
		}
		rawUID, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil || rawUID == 0 {
			return fmt.Sprintf("无效的 uid %q：必须是正整数 / Invalid uid %q: must be a positive integer", args[1], args[1])
		}
		uid := uint32(rawUID)
		username, kicked, err := c.target.DeleteAccount(uid)
		if err != nil {
			return fmt.Sprintf("删除账号失败 / Delete account failed: %v", err)
		}
		if kicked {
			return fmt.Sprintf("已删除账号并踢下在线会话 / Deleted account uid=%d (%q) and kicked active session.", uid, username)
		}
		return fmt.Sprintf("已删除账号 / Deleted account uid=%d (%q).", uid, username)

	case "change", "passwd", "pwd":
		if len(args) < 3 {
			return "用法 / Usage: account change <uid> <new_password>"
		}
		rawUID, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil || rawUID == 0 {
			return fmt.Sprintf("无效的 uid %q：必须是正整数 / Invalid uid %q: must be a positive integer", args[1], args[1])
		}
		uid := uint32(rawUID)
		username, kicked, err := c.target.ChangeAccountPassword(uid, args[2])
		if err != nil {
			return fmt.Sprintf("修改密码失败 / Change password failed: %v", err)
		}
		if kicked {
			return fmt.Sprintf("已修改密码并踢下在线会话 / Changed password for uid=%d (%q) and kicked active session.", uid, username)
		}
		return fmt.Sprintf("已修改密码 / Changed password for uid=%d (%q).", uid, username)

	case "list", "ls":
		list, err := c.target.ListAccounts()
		if err != nil {
			return fmt.Sprintf("列出账号失败 / List accounts failed: %v", err)
		}
		if len(list) == 0 {
			return "暂无已注册账号，输入 'account create <email> <password>' 创建 / No registered accounts. Use 'account create <email> <password>' to create one."
		}
		var b strings.Builder
		fmt.Fprintf(&b, "已注册账号 / Registered accounts (%d):\n", len(list))
		b.WriteString("  uid / UID   email / 登录邮箱      password / 密码  status / 状态\n")
		for _, a := range list {
			state := "offline"
			if a.Online {
				state = "online"
			}
			pwd := "set"
			if !a.HasPassword {
				pwd = "none"
			}
			fmt.Fprintf(&b, "  uid=%-7d email=%-24s password=%-4s status=%s\n", a.UID, a.Username, pwd, state)
		}
		return strings.TrimRight(b.String(), "\n")

	default:
		return fmt.Sprintf("未知账号子命令 %q，输入 'help account' 查看用法 / Unknown account subcommand %q. Type 'help account' for usage.", sub, sub)
	}
}
