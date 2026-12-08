// 本文件为控制台命令提供单语查表与语言选择能力
// 每条文案在简体中文、繁体中文、日文与英文表中共用同一个键，四侧键集由单测断言完全一致
// 输出语言支持 zh-Hans、zh-Hant、ja-JP 与 en-US，未识别的取值回落到 en-US
// 运行时 language 命令的设置优先于启动时传入的配置值
//
// This file provides single-language message lookup and language selection for console commands
// Every message shares one key in the Simplified Chinese, Traditional Chinese, Japanese, and English maps, and tests assert that all key sets match exactly
// Output languages are zh-Hans, zh-Hant, ja-JP, and en-US, and unrecognized values fall back to en-US
// A value set by the runtime language command takes precedence over the value passed in at startup
package console

import (
	"fmt"
	"sync"

	"openfield/internal/i18n"
)

// Language 表示控制台当前使用的输出语言模式
//
// Language represents the current console output language mode
type Language = i18n.Language

const (
	// LangZhHans 只输出简体中文文案
	//
	// LangZhHans renders Simplified Chinese messages only
	LangZhHans = i18n.LangZhHans
	// LangZhHant 只输出繁体中文文案
	//
	// LangZhHant renders Traditional Chinese messages only
	LangZhHant = i18n.LangZhHant
	// LangJaJP 只输出日语文案
	//
	// LangJaJP renders Japanese messages only
	LangJaJP = i18n.LangJaJP
	// LangEnUS 只输出英文文案
	//
	// LangEnUS renders English messages only
	LangEnUS = i18n.LangEnUS
)

// ResolveLanguage 把配置值或命令参数归一化为受支持的语言模式
// 空串与未知取值返回 en-US，常见缩写按对应语言处理
//
// ResolveLanguage normalizes a configuration value or command argument into a supported language mode
// An empty or unknown value returns en-US, and common aliases map to their corresponding languages
func ResolveLanguage(raw string) Language {
	return i18n.ResolveLanguage(raw)
}

// IsSupportedLanguage 判断归一化后的取值是否为可直接设置的语言模式
// 别名在解析阶段已被处理，因此这里只接受四种正式取值
//
// IsSupportedLanguage reports whether a normalized value is a directly selectable language mode
// Aliases are handled during resolution, so only the four official values are accepted here
func IsSupportedLanguage(raw string) bool {
	return i18n.IsSupportedLanguage(raw)
}

// render 按指定语言模式渲染一条文案
// 函数只格式化当前语言对应的一侧，另一侧不参与输出
// 键缺失时返回键名，便于单测暴露漏配条目
//
// render formats one message for the requested language mode
// Only the entry for the requested language is formatted, and the other entry never contributes to the output
// A missing key returns the key itself so tests can expose the gap
func render(lang Language, key string, args ...any) string {
	zh, hasZh := zhHansMessages[key]
	en, hasEn := enUSMessages[key]
	switch lang {
	case LangEnUS:
		if hasEn {
			return fmt.Sprintf(en, args...)
		}
	case LangZhHant:
		if hant, ok := zhHantMessages[key]; ok {
			return fmt.Sprintf(hant, args...)
		}
	case LangJaJP:
		if ja, ok := jaJPMessages[key]; ok {
			return fmt.Sprintf(ja, args...)
		}
	default:
		if hasZh {
			return fmt.Sprintf(zh, args...)
		}
	}
	return key
}

// console 内的语言状态通过读写锁保护，避免并发 Execute 时切语言产生数据竞争
//
// The language state inside Console is guarded by a read/write lock to avoid data races when Execute runs concurrently
type languageState struct {
	mu   sync.RWMutex
	lang Language
}

func (s *languageState) current() Language {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lang
}

func (s *languageState) set(lang Language) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lang = lang
}

// zhHansMessages 是控制台全部简体中文文案的唯一来源
//
// zhHansMessages is the single source of all Simplified Chinese console messages
var zhHansMessages = map[string]string{
	"console_ready":   `[console] 交互式控制台已就绪，输入 'help' 查看可用命令`,
	"shutdown":        `正在关闭 OpenField 服务端`,
	"unknown_command": `未知命令 %q，输入 'help' 查看用法`,

	"language_usage":          `用法: language [zh-Hans|zh-Hant|ja-JP|en-US]`,
	"language_current":        `当前语言: %s`,
	"language_switched":       `语言已切换为 %s`,
	"language_switched_saved": `语言已切换为 %s，并已写回配置文件`,
	"language_save_failed":    `语言已切换为 %s，但写回配置文件失败: %v；当前会话继续使用新语言`,
	"language_invalid":        `不支持的语言 %q，可用值为 zh-Hans、zh-Hant、ja-JP 或 en-US`,

	"help_title":           `OpenField 控制台命令:`,
	"help_help":            `  help [cmd]                               查看全部命令或详细参数与合法值列表（如 help give / help tp）`,
	"help_online":          `  online                                   查看当前在线玩家 UID、世界与频道`,
	"help_give":            `  give <uid|all> <item_id|all> [count]     向玩家发放道具或全部道具并落库推送 1400 PackNotice`,
	"help_ls":              `  ls <scene|char|item> [关键词] [页码]     分页查询场景、角色与道具静态表（每页 20 条）`,
	"help_root_tp_world":   `  tp world <uid|all> <scene_id|世界名>     传送玩家到指定世界（保持当前频道）`,
	"help_root_tp_channel": `  tp channel <uid|all> <channel_id>        仅切换玩家频道（保持当前世界，别名 tp ch）`,
	"help_root_tp_short":   `  tp <uid|all> <scene_id|世界名> [ch_id]   简写：传送到指定世界并可选指定频道`,
	"help_account":         `  account create/del/change/list ...       管理合法登录账号与密码（输入 help account 查看详情）`,
	"help_photo":           `  photo reset <uid|all>                    重置照片墙每日上传限额（all 为全服，简写 photoreset）`,
	"help_tps":             `  tps                                      查看实时同步 TPS、tick 耗时、包速率与内存占用（别名 status）`,
	"help_debug":           `  debug [on|off]                           实时开关全量报文调试日志（显示全部收发报文）`,
	"help_language":        `  language [zh-Hans|zh-Hant|ja-JP|en-US]  查看或切换控制台语言，运行时设置优先于配置文件`,
	"help_quit":            `  quit                                     优雅关闭服务端`,
	"help_unknown":         `没有 %q 的帮助条目，输入 'help' 查看全部命令`,

	"help_give_usage":       `用法: give <uid|all> <item_id|all> [amount]   原有纯数字道具语法`,
	"help_give_typed_usage": `      give <uid|all> item <item_id|all> [amount]   类型化道具语法`,
	"help_give_char_usage":  `      give <uid> char <char_id> [char_id...]      角色发放语法`,
	"help_give_valid_args":  `  合法参数:`,
	"help_give_uid":         `    <uid|all>  : 道具形式可用玩家数字 UID 或 all（全体在线玩家），角色形式只接受单个 UID`,
	"help_give_item":        `    <item_id>  : 道具数字 ID（可用 ls item [关键词|分类] 分页检索全部 11,206 个道具）`,
	"help_give_item_all":    `                 填 all 表示配置表中的全部道具，每件各发 amount 个`,
	"help_give_count":       `    [amount]   : 正整数数量，默认 1`,
	"help_give_note":        `  说明: 道具发放后自动写入数据库并实时推送 1400 PackNotice；若道具对应角色会自动解锁角色`,
	"help_give_char_note":   `  说明: 角色发放按 UID 校验账号与角色编号，已拥有角色保留原有养成；新增角色需重新登录后可见，give all char 不支持`,
	"help_give_common":      `  常用货币与道具 ID（来自外部 OFPD 容器的 Item 表）:`,
	"help_give_categories":  `  可用分类关键词: currency, weapon, armor, fashion, material, furniture, food, poster, pet, head, dyestuff, expbook`,
	"help_give_examples":    `  分类检索示例: ls item currency / ls item fashion / ls item weapon / ls item 抽卡`,

	"help_tp_usage":      `用法:`,
	"help_tp_world":      `  tp world <uid|all> <scene_id|世界名>    传送玩家到指定世界（保持当前频道）`,
	"help_tp_channel":    `  tp channel <uid|all> <channel_id>       仅切换玩家频道（保持当前世界不变，别名 tp ch）`,
	"help_tp_short":      `  tp <uid|all> <scene_id|世界名> [ch_id]  简写：同时指定世界与可选频道`,
	"help_tp_list":       `  tp list [关键词]                        列出可用世界列表（也可用 ls scene 分页查看）`,
	"help_tp_valid_args": `  合法参数:`,
	"help_tp_uid":        `    <uid|all>           : 玩家数字 UID 或 all（全体在线玩家）`,
	"help_tp_scene":      `    <scene_id|世界名>   : 世界数字 ID（如 9999、100、1、2）或名称关键词（如 罗塔、樱庭）`,
	"help_tp_channel_id": `    <channel_id>        : 正整数频道号（如 1、2、3）`,
	"help_tp_samples":    `  部分可传送世界（输入 ls scene 分页查看全部）:`,
	"help_tp_more":       `    ... 输入 'ls scene [关键词]' 浏览全部 %d 个世界`,

	"help_ls_usage": `用法: ls <scene|char|item> [关键词] [页码]`,
	"help_ls_desc":  `  统一分页查询本地静态表，每页 20 条，类型别名兼容单复数与 character / characters`,
	"help_ls_scene": `  scene  : 场景 ID、显示名称与内部场景名，别名 scenes`,
	"help_ls_char":  `  char   : 角色 ID 与名称，仅列出 IsShow=true 的角色，别名 chars / character / characters`,
	"help_ls_item":  `  item   : 道具 ID、名称与标签，别名 items`,
	"help_ls_page":  `  页码省略时为第 1 页；第二个参数为正整数时视为页码，否则视为关键词，第三个正整数视为页码`,

	"help_online_usage": `用法: online   （别名: list）`,
	"help_online_desc":  `  列出当前所有已登录在线玩家的 UID、昵称、世界 ID、频道号与连接地址`,

	"help_account_usage":  `用法:`,
	"help_account_create": `  account create <email> <password>        创建登录邮箱账号并分配 UID（密码 4–128 位；游戏内昵称独立且可改）`,
	"help_account_del":    `  account del <uid>                        按 UID 删除指定账号并踢下其在线会话（别名 delete / rm）`,
	"help_account_change": `  account change <uid> <new_password>      按 UID 修改账号密码、作废旧令牌并踢下在线会话（别名 passwd / pwd）`,
	"help_account_list":   `  account list                             列出全部已注册账号的 UID、登录邮箱与在线状态（别名 ls）`,

	"help_tps_usage": `用法: tps   （别名: status）`,
	"help_tps_desc":  `  查看场景同步循环实时 TPS、单 tick 耗时（ms）、1203/1206 包速率、在线人数、活跃频道、协程数与堆内存`,

	"help_debug_usage": `用法: debug [on|off]`,
	"help_debug_desc":  `  实时开关全量报文调试日志（输出包括 1007/1008 心跳、1203/1206 移动同步、1208 场景广播与 2201-2204 日志服在内的所有完整报文）；不带参数时切换当前状态`,

	"help_photo_usage": `用法: photo reset <uid|all>   （简写: photoreset <uid|all>）`,
	"help_photo_all":   `  all       : 重置全服所有玩家的照片墙每日上传限额`,
	"help_photo_uid":   `  <uid>     : 正整数玩家 UID（可用 online 查看），仅重置该玩家的每日上传限额`,

	"help_quit_usage": `用法: quit   （别名: exit, stop）`,
	"help_quit_desc":  `  优雅关闭 OpenField 服务端并释放端口与数据库连接`,

	"help_language_usage":    `用法: language [zh-Hans|zh-Hant|ja-JP|en-US]`,
	"help_language_values":   `  zh-Hans    : 仅输出简体中文文案`,
	"help_language_hant":     `  zh-Hant    : 仅输出繁体中文文案`,
	"help_language_ja":       `  ja-JP      : 仅输出日语文案`,
	"help_language_en":       `  en-US      : 仅输出英文文案`,
	"help_language_save":     `  切换语言时同时写回当前配置文件的 console.language，下次启动沿用最近一次成功写入的取值`,
	"help_language_priority": `  查看当前语言时不填写参数；运行时设置的优先级高于 console.language 配置项，未配置或未识别时回落到 en-US`,

	"photo_usage":       `用法: photo reset <uid|all>  （或 'photoreset <uid|all>'）`,
	"photo_invalid_uid": `无效的 uid %q：必须是正整数或 'all'`,
	"photo_failed":      `重置照片墙上传限额失败: %v`,
	"photo_reset_ok":    `已重置 %s 的照片墙每日上传限额`,
	"scope_all_players": `全体玩家`,

	"debug_usage": `用法: debug [on|off]`,
	"debug_on":    `报文调试日志已开启`,
	"debug_off":   `报文调试日志已关闭`,

	"tps_line":         `场景同步 TPS : %.1f / %d  (avg=%.3fms max=%.3fms)`,
	"tps_packet_line":  `包速率 : total=%.1f pkt/s  1203_in=%.1f/s  1206_out=%.1f/s`,
	"tps_runtime_line": `运行状态 : online=%d  channels=%d  goroutines=%d  heap=%.2fMB  uptime=%s`,

	"online_empty":   `当前没有在线玩家`,
	"online_header":  `在线玩家 (%d):`,
	"online_columns": `  uid 玩家ID  name 昵称  world 世界  ch 频道  addr 地址`,

	"scenes_empty":   `没有匹配 %q 的世界`,
	"scenes_header":  `世界 (%d):`,
	"scenes_columns": `  ID 世界ID  名称 显示名称       内部场景 场景名`,

	"ls_usage":             `用法: ls <scene|char|item> [关键词] [页码]`,
	"ls_unknown_type":      `未知查询类型 %q，可用类型为 scene、char 或 item`,
	"ls_invalid_page":      `无效页码 %q：必须是正整数`,
	"ls_page_out_of_range": `页码 %d 超出范围（共 %d 页）`,
	"ls_empty_all":         `%s: 暂无条目`,
	"ls_empty":             `%s: 没有匹配 %q 的条目`,
	"ls_header":            `%s 第 %d/%d 页（共 %d 条）`,
	"ls_columns_scene":     `  ID 场景ID  名称 显示名称       内部场景 场景名`,
	"ls_columns_char":      `  ID 角色ID  名称 名称`,
	"ls_columns_item":      `  ID 道具ID  名称 名称                标签 标签`,
	"ls_kind_scene":        `场景`,
	"ls_kind_char":         `角色`,
	"ls_kind_item":         `道具`,

	"give_usage":                `用法: give <uid|all> <item_id|all> [amount] | give <uid|all> item <item_id|all> [amount] | give <uid> char <char_id> [char_id...]`,
	"give_invalid_count":        `无效数量: %q（必须是正整数）`,
	"give_invalid_item":         `无效的 item_id: %q（使用 'all' 表示全部道具，或 ls item <关键词> 检索道具 ID）`,
	"give_no_players":           `没有可发放道具的在线玩家`,
	"give_failed_line":          `  uid=%d 发放失败: %v`,
	"give_ok_all_line":          `  uid=%d 已发放 %d 种道具 x%d`,
	"give_ok_item_line":         `  uid=%d 已发放道具 %d x%d (total=%d)`,
	"give_invalid_uid":          `无效的 uid: %q（请使用数字 UID 或 'all'）`,
	"give_all_failed":           `发放失败: %v`,
	"give_all_ok":               `已发放 %d 种道具 x%d 给 uid=%d`,
	"give_failed":               `发放失败: %v`,
	"push_offline":              `离线，已入库`,
	"push_online":               `在线，已推送 1400 PackNotice`,
	"give_ok_item":              `已发放道具 %d x%d 给 uid=%d (new total=%d, %s)`,
	"give_char_all_unsupported": `give all char 不支持：角色发放必须指定单个账号 UID`,
	"give_char_usage":           `用法: give <uid> char <char_id> [char_id...]`,
	"give_char_invalid_id":      `无效的角色编号 %q：必须是正整数`,
	"give_char_unknown_uid":     `未找到账号编号 %d，未写入任何角色`,
	"give_char_unknown_ids":     `未知角色编号 %s，未写入任何角色`,
	"give_char_failed":          `发放角色失败: %v`,
	"give_char_summary":         `账号 %d 角色发放完成：新增 %s，跳过 %s（已拥有角色保留原有养成）`,
	"give_char_summary_relogin": `账号 %d 角色发放完成：新增 %s，跳过 %s（新增角色需重新登录后可见）`,
	"give_char_none":            `无`,

	"tp_usage":                 `用法: tp world <uid|all> <scene_id|name> | tp channel <uid|all> <channel_id> | tp list [keyword]`,
	"tp_world_usage":           `用法: tp world <uid|all> <scene_id|世界名>`,
	"tp_unknown_world":         `未知世界 %q，输入 'ls scene' 查看合法世界`,
	"tp_channel_usage":         `用法: tp channel <uid|all> <channel_id>`,
	"tp_invalid_channel":       `无效的 channel_id: %q (must be a positive integer)`,
	"tp_short_usage":           `用法: tp <uid|all> <scene_id|世界名> [channel_id]  （或 'tp world' / 'tp channel'）`,
	"tp_invalid_channel_short": `无效的 channel_id: %q`,
	"dest_world":               `世界 %d (%s)`,
	"dest_channel":             `频道 %d`,
	"dest_world_channel":       `世界 %d (%s) 频道 %d`,
	"tp_no_players":            `没有可传送的在线玩家`,
	"tp_failed_line":           `  uid=%d 传送失败: %v`,
	"tp_ok_line":               `  uid=%d 已传送至 %s`,
	"tp_invalid_uid":           `无效的 uid: %q（请使用数字 UID 或 'all'）`,
	"tp_failed":                `传送失败: %v`,
	"tp_ok":                    `已传送 uid=%d 至 %s`,

	"account_create_usage":   `用法: account create <email> <password>`,
	"account_create_failed":  `创建账号失败: %v`,
	"account_created":        `已创建账号 email=%q (uid=%d)`,
	"account_del_usage":      `用法: account del <uid>`,
	"account_invalid_uid":    `无效的 uid %q：必须是正整数`,
	"account_del_failed":     `删除账号失败: %v`,
	"account_deleted_kicked": `已删除账号并踢下在线会话 uid=%d (%q)`,
	"account_deleted":        `已删除账号 uid=%d (%q)`,
	"account_change_usage":   `用法: account change <uid> <new_password>`,
	"account_change_failed":  `修改密码失败: %v`,
	"account_changed_kicked": `已修改密码并踢下在线会话 uid=%d (%q)`,
	"account_changed":        `已修改密码 uid=%d (%q)`,
	"account_list_failed":    `列出账号失败: %v`,
	"account_no_entries":     `暂无已注册账号，输入 'account create <email> <password>' 创建`,
	"account_header":         `已注册账号 (%d):`,
	"account_columns":        `  uid UID   email 登录邮箱      password 密码  status 状态`,
	"account_state_offline":  `离线`,
	"account_state_online":   `在线`,
	"account_pwd_set":        `已设置`,
	"account_pwd_none":       `未设置`,
	"account_unknown_sub":    `未知账号子命令 %q，输入 'help account' 查看用法`,

	"complete_candidates":   `候选: %s`,
	"complete_did_you_mean": `是否想输入: %s`,

	"perm_disabled":           `权限系统未启用`,
	"perm_grant_failed":       `授权管理员失败: %v`,
	"perm_grant_ok":           `已授权 uid=%d 为管理员`,
	"perm_revoke_failed":      `撤销管理员失败: %v`,
	"perm_revoke_ok":          `已撤销 uid=%d 的管理员权限`,
	"perm_usage_self":         `用法: perm [uid]`,
	"perm_usage_grant":        `用法: perm grant <uid> <node>`,
	"perm_usage_revoke":       `用法: perm revoke <uid> <node>`,
	"perm_node_grant_ok":      `已授予 uid=%d 权限节点 %s`,
	"perm_node_grant_failed":  `授予权限节点 %s 失败: %v`,
	"perm_node_revoke_ok":     `已撤销 uid=%d 的权限节点 %s`,
	"perm_node_revoke_failed": `撤销权限节点 %s 失败: %v`,
	"perm_tree_header":        `权限树 (%d):`,
	"perm_tree_columns":       `  id=%-12s parent=%-12s %s`,
	"perm_parent_none":        `-`,
	"perm_invalid_uid":        `无效的 uid %q：必须是正整数`,
	"perm_list_failed":        `查询权限失败: %v`,
	"perm_none_granted":       `uid=%d 没有直接授予的权限节点`,
	"perm_granted_header":     `已授予权限 uid=%d (%d):`,
	"perm_granted_line":       `  id=%-12s %s`,
	"help_op_usage":           `用法: op <uid>`,
	"help_op_desc":            `  将玩家设为内置授权管理员，服务端控制台本身不需要权限校验`,
	"help_deop_usage":         `用法: deop <uid>`,
	"help_deop_desc":          `  撤销玩家的内置授权管理员节点，其他权限节点保留`,
	"help_perm_usage":         `用法: perm [uid]   （别名: perms, permissions）`,
	"help_perm_desc":          `  不带 uid 时列出权限树定义，带 uid 时列出该玩家直接授予的节点`,
	"help_perm_grant_usage":   `用法: perm grant <uid> <node>`,
	"help_perm_revoke_usage":  `用法: perm revoke <uid> <node>`,
	"help_op":                 `  op <uid>                                 将玩家设为内置授权管理员`,
	"help_deop":               `  deop <uid>                               撤销玩家的内置授权管理员节点`,
	"help_perm":               `  perm [uid]                               列出权限树定义或指定玩家已授予的节点（别名 perms）`,
	"perm_node_admin":         `授权管理员`,
	"perm_node_chat":          `聊天控制台`,
	"perm_node_chat_mute":     `聊天禁言`,
	"perm_usage_self_syntax":  `用法: %s`,
	"mute_usage":              `用法: mute <uid> [time]`,
	"mute_invalid_uid":        `无效的 uid %q：必须是正整数`,
	"mute_invalid_time":       `无效的禁言时长: %v`,
	"mute_failed":             `禁言失败: %v`,
	"mute_ok_until":           `已禁言 uid=%d，截止 %s`,
	"mute_ok_forever":         `已禁言 uid=%d，永久禁言`,
	"unmute_usage":            `用法: unmute <uid>`,
	"unmute_failed":           `解除禁言失败: %v`,
	"unmute_not_muted":        `uid=%d 当前未被禁言`,
	"unmute_ok":               `已解除 uid=%d 的禁言`,
	"help_mute_usage":         `用法: mute <uid> [time]`,
	"help_mute_desc":          `  禁言玩家，time 支持 s/m/h/d 组合，省略为 1h，forever 表示永久`,
	"help_unmute_usage":       `用法: unmute <uid>`,
	"help_unmute_desc":        `  解除玩家的禁言`,
	"help_mute":               `  mute <uid> [time]                       禁言玩家，省略时长为 1h`,
	"help_unmute":             `  unmute <uid>                            解除玩家的禁言`,
}

// enUSMessages 是控制台全部英文文案的唯一来源，键集与 zhHansMessages、zhHantMessages、jaJPMessages 完全一致
//
// enUSMessages is the single source of all English console messages, with a key set identical to zhHansMessages, zhHantMessages, and jaJPMessages
var enUSMessages = map[string]string{
	"console_ready":   `[console] Interactive console ready. Type 'help' to list available commands.`,
	"shutdown":        `Shutting down OpenField server...`,
	"unknown_command": `Unknown command %q. Type 'help' for usage.`,

	"language_usage":          `Usage: language [zh-Hans|zh-Hant|ja-JP|en-US]`,
	"language_current":        `Current language: %s`,
	"language_switched":       `Language switched to %s`,
	"language_switched_saved": `Language switched to %s and saved to the config file`,
	"language_save_failed":    `Language switched to %s, but saving to the config file failed: %v; this session keeps the new language`,
	"language_invalid":        `Unsupported language %q, use zh-Hans, zh-Hant, ja-JP, or en-US`,

	"help_title":           `OpenField Console Commands:`,
	"help_help":            `  help [cmd]                               Show all commands or detailed help for one command`,
	"help_online":          `  online                                   List online players with UID, world, and channel`,
	"help_give":            `  give <uid|all> <item_id|all> [count]     Grant items or all items to a player, save to db, and push a 1400 PackNotice`,
	"help_ls":              `  ls <scene|char|item> [keyword] [page]    Paginate scenes, characters, and items (20 entries per page)`,
	"help_root_tp_world":   `  tp world <uid|all> <scene_id|name>       Teleport players to a world (keeps current channel)`,
	"help_root_tp_channel": `  tp channel <uid|all> <channel_id>        Switch player channel only (keeps current world; alias: tp ch)`,
	"help_root_tp_short":   `  tp <uid|all> <scene_id|name> [ch_id]     Shorthand: teleport to a world with an optional channel`,
	"help_account":         `  account create/del/change/list ...       Manage login accounts and passwords (type 'help account' for details)`,
	"help_photo":           `  photo reset <uid|all>                    Reset the photo wall daily upload quota (all = every player; alias: photoreset)`,
	"help_tps":             `  tps                                      Show live sync TPS, tick time, packet rates, and memory usage (alias: status)`,
	"help_debug":           `  debug [on|off]                           Toggle full packet logging (shows all inbound/outbound packets)`,
	"help_language":        `  language [zh-Hans|zh-Hant|ja-JP|en-US]  Show or switch console language, runtime value overrides config file`,
	"help_quit":            `  quit                                     Gracefully shut down the server`,
	"help_unknown":         `No help entry for %q. Type 'help' to see all commands.`,

	"help_give_usage":       `Usage: give <uid|all> <item_id|all> [amount]   Legacy numeric item form`,
	"help_give_typed_usage": `       give <uid|all> item <item_id|all> [amount]   Typed item form`,
	"help_give_char_usage":  `       give <uid> char <char_id> [char_id...]      Character grant form`,
	"help_give_valid_args":  `  Valid arguments:`,
	"help_give_uid":         `    <uid|all>  : Item forms accept a numeric UID or all (all online players); the character form accepts one UID`,
	"help_give_item":        `    <item_id>  : Numeric item ID (use 'ls item [keyword|category]' to page through all 11,206 items)`,
	"help_give_item_all":    `                 'all' grants every configured item at amount each`,
	"help_give_count":       `    [amount]   : Positive integer quantity, defaults to 1`,
	"help_give_note":        `  Note: Item grants are saved to the database and push a 1400 PackNotice in real time; a matching character is unlocked automatically`,
	"help_give_char_note":   `  Note: Character grants check the UID account and character IDs, keep owned characters and their progression, and require relogin for new characters; give all char is not supported`,
	"help_give_common":      `  Common currency and item IDs (from the external OFPD container's Item table):`,
	"help_give_categories":  `  Category keywords: currency, weapon, armor, fashion, material, furniture, food, poster, pet, head, dyestuff, expbook`,
	"help_give_examples":    `  Category examples: ls item currency / ls item fashion / ls item weapon / ls item 抽卡`,

	"help_tp_usage":      `Usage:`,
	"help_tp_world":      `  tp world <uid|all> <scene_id|world name>    Teleport players to a world (keeps current channel)`,
	"help_tp_channel":    `  tp channel <uid|all> <channel_id>           Switch player channel only (keeps current world; alias: tp ch)`,
	"help_tp_short":      `  tp <uid|all> <scene_id|world name> [ch_id]  Shorthand: set world and optional channel together`,
	"help_tp_list":       `  tp list [keyword]                          List available worlds (or page through them with ls scene)`,
	"help_tp_valid_args": `  Valid arguments:`,
	"help_tp_uid":        `    <uid|all>          : Numeric player UID or all (all online players)`,
	"help_tp_scene":      `    <scene_id|name>    : Numeric world ID (e.g. 9999, 100, 1, 2) or a name keyword (e.g. 罗塔, 樱庭)`,
	"help_tp_channel_id": `    <channel_id>       : Positive integer channel ID (e.g. 1, 2, 3)`,
	"help_tp_samples":    `  Sample teleportable worlds (type 'ls scene' to page through all):`,
	"help_tp_more":       `    ... type 'ls scene [keyword]' to browse all %d worlds`,

	"help_ls_usage": `Usage: ls <scene|char|item> [keyword] [page]`,
	"help_ls_desc":  `  Unified paginated query over local static tables with 20 entries per page; type aliases accept singular and plural forms plus character / characters`,
	"help_ls_scene": `  scene  : Scene ID, display name, and internal scene name; alias scenes`,
	"help_ls_char":  `  char   : Character ID and name, listing only entries whose IsShow is true; aliases chars / character / characters`,
	"help_ls_item":  `  item   : Item ID, name, and tag; alias items`,
	"help_ls_page":  `  The page defaults to 1; a positive second argument is a page number, otherwise it is a keyword and a positive third argument is the page`,

	"help_online_usage": `Usage: online   (alias: list)`,
	"help_online_desc":  `  List all logged-in online players with UID, nickname, world ID, channel ID, and connection address`,

	"help_account_usage":  `Usage:`,
	"help_account_create": `  account create <email> <password>        Create a login account and assign a UID (password 4-128 chars; the in-game nickname is separate and editable)`,
	"help_account_del":    `  account del <uid>                        Delete an account by UID and kick its online session (alias: delete / rm)`,
	"help_account_change": `  account change <uid> <new_password>      Change an account password by UID, revoke old tokens, and kick the online session (alias: passwd / pwd)`,
	"help_account_list":   `  account list                             List all registered accounts with UID, login email, and online status (alias: ls)`,

	"help_tps_usage": `Usage: tps   (alias: status)`,
	"help_tps_desc":  `  Show real-time scene sync TPS, per-tick time (ms), 1203/1206 packet rates, online players, active channels, goroutines, and heap usage`,

	"help_debug_usage": `Usage: debug [on|off]`,
	"help_debug_desc":  `  Toggle full packet logging (all complete packets including 1007/1008 heartbeats, 1203/1206 movement sync, 1208 scene broadcasts, and 2201-2204 log-server traffic); no argument toggles the current state`,

	"help_photo_usage": `Usage: photo reset <uid|all>   (alias: photoreset <uid|all>)`,
	"help_photo_all":   `  all       : Reset the photo wall daily upload quota for every player`,
	"help_photo_uid":   `  <uid>     : Numeric player UID (see 'online'); reset the daily upload quota for that player only`,

	"help_quit_usage": `Usage: quit   (alias: exit, stop)`,
	"help_quit_desc":  `  Gracefully shut down the OpenField server and release ports and database connections`,

	"help_language_usage":    `Usage: language [zh-Hans|zh-Hant|ja-JP|en-US]`,
	"help_language_values":   `  zh-Hans    : Render Simplified Chinese messages only`,
	"help_language_hant":     `  zh-Hant    : Render Traditional Chinese messages only`,
	"help_language_ja":       `  ja-JP      : Render Japanese messages only`,
	"help_language_en":       `  en-US      : Render English messages only`,
	"help_language_save":     `  A switch also writes console.language back to the active config file, and the next start uses the last value that was saved successfully`,
	"help_language_priority": `  Leave the argument out to show the current language; the runtime value overrides console.language, and an unset or unknown value falls back to en-US`,

	"photo_usage":       `Usage: photo reset <uid|all>  (or 'photoreset <uid|all>')`,
	"photo_invalid_uid": `Invalid uid %q: must be a positive integer or 'all'`,
	"photo_failed":      `Reset photo quota failed: %v`,
	"photo_reset_ok":    `Reset photo wall daily upload quota for %s`,
	"scope_all_players": `all players`,

	"debug_usage": `Usage: debug [on|off]`,
	"debug_on":    `Debug packet logging: ON (all inbound/outbound packets will be logged)`,
	"debug_off":   `Debug packet logging: OFF`,

	"tps_line":         `Scene Sync TPS : %.1f / %d  (avg=%.3fms max=%.3fms)`,
	"tps_packet_line":  `Packet Rate : total=%.1f pkt/s  1203_in=%.1f/s  1206_out=%.1f/s`,
	"tps_runtime_line": `Runtime : online=%d  channels=%d  goroutines=%d  heap=%.2fMB  uptime=%s`,

	"online_empty":   `No players currently online`,
	"online_header":  `Online players (%d):`,
	"online_columns": `  uid player ID  name nickname  world world  ch channel  addr address`,

	"scenes_empty":   `No scenes matched %q`,
	"scenes_header":  `Scenes (%d):`,
	"scenes_columns": `  ID world ID  display name           internal scene name`,

	"ls_usage":             `Usage: ls <scene|char|item> [keyword] [page]`,
	"ls_unknown_type":      `Unknown query type %q; use scene, char, or item`,
	"ls_invalid_page":      `Invalid page %q: must be a positive integer`,
	"ls_page_out_of_range": `Page %d is out of range (%d pages in total)`,
	"ls_empty_all":         `%s: no entries available`,
	"ls_empty":             `%s: no entries matched %q`,
	"ls_header":            `%s page %d/%d (%d entries)`,
	"ls_columns_scene":     `  ID scene ID  display name           internal scene name`,
	"ls_columns_char":      `  ID character ID  name`,
	"ls_columns_item":      `  ID item ID  name                 tag`,
	"ls_kind_scene":        `Scenes`,
	"ls_kind_char":         `Characters`,
	"ls_kind_item":         `Items`,

	"give_usage":                `Usage: give <uid|all> <item_id|all> [amount] | give <uid|all> item <item_id|all> [amount] | give <uid> char <char_id> [char_id...]`,
	"give_invalid_count":        `Invalid count: %q (must be a positive integer)`,
	"give_invalid_item":         `Invalid item_id: %q (use 'all' for every item, or 'ls item <keyword>' to find item IDs)`,
	"give_no_players":           `No online players to grant items to`,
	"give_failed_line":          `  uid=%d failed: %v`,
	"give_ok_all_line":          `  uid=%d granted %d item kinds x%d`,
	"give_ok_item_line":         `  uid=%d granted item %d x%d (total=%d)`,
	"give_invalid_uid":          `Invalid uid: %q (use a numeric UID or 'all')`,
	"give_all_failed":           `give failed: %v`,
	"give_all_ok":               `Granted %d item kinds x%d to uid=%d`,
	"give_failed":               `give failed: %v`,
	"push_offline":              `offline (saved to db)`,
	"push_online":               `online (pushed 1400 PackNotice)`,
	"give_ok_item":              `Granted item %d x%d to uid=%d (new total=%d, %s)`,
	"give_char_all_unsupported": `give all char is not supported; specify one account UID`,
	"give_char_usage":           `Usage: give <uid> char <char_id> [char_id...]`,
	"give_char_invalid_id":      `Invalid character ID %q: must be a positive integer`,
	"give_char_unknown_uid":     `Account uid=%d not found; no characters were written`,
	"give_char_unknown_ids":     `Unknown character IDs: %s; no characters were written`,
	"give_char_failed":          `Grant characters failed: %v`,
	"give_char_summary":         `Account %d character grant complete: added %s; skipped %s (owned characters keep their progression)`,
	"give_char_summary_relogin": `Account %d character grant complete: added %s; skipped %s (new characters appear after relogin)`,
	"give_char_none":            `none`,

	"tp_usage":                 `Usage: tp world <uid|all> <scene_id|name> | tp channel <uid|all> <channel_id> | tp list [keyword]`,
	"tp_world_usage":           `Usage: tp world <uid|all> <scene_id|world name>`,
	"tp_unknown_world":         `Unknown world %q. Type 'ls scene' to list valid worlds.`,
	"tp_channel_usage":         `Usage: tp channel <uid|all> <channel_id>`,
	"tp_invalid_channel":       `Invalid channel_id: %q (must be a positive integer)`,
	"tp_short_usage":           `Usage: tp <uid|all> <scene_id|world name> [channel_id]  (or 'tp world' / 'tp channel')`,
	"tp_invalid_channel_short": `Invalid channel_id: %q`,
	"dest_world":               `world %d (%s)`,
	"dest_channel":             `channel %d`,
	"dest_world_channel":       `world %d (%s) channel %d`,
	"tp_no_players":            `No online players to teleport`,
	"tp_failed_line":           `  uid=%d failed: %v`,
	"tp_ok_line":               `  uid=%d teleported to %s`,
	"tp_invalid_uid":           `Invalid uid: %q (use a numeric UID or 'all')`,
	"tp_failed":                `tp failed: %v`,
	"tp_ok":                    `Teleported uid=%d to %s`,

	"account_create_usage":   `Usage: account create <email> <password>`,
	"account_create_failed":  `Create account failed: %v`,
	"account_created":        `Created account email=%q (uid=%d)`,
	"account_del_usage":      `Usage: account del <uid>`,
	"account_invalid_uid":    `Invalid uid %q: must be a positive integer`,
	"account_del_failed":     `Delete account failed: %v`,
	"account_deleted_kicked": `Deleted account uid=%d (%q) and kicked active session`,
	"account_deleted":        `Deleted account uid=%d (%q)`,
	"account_change_usage":   `Usage: account change <uid> <new_password>`,
	"account_change_failed":  `Change password failed: %v`,
	"account_changed_kicked": `Changed password for uid=%d (%q) and kicked active session`,
	"account_changed":        `Changed password for uid=%d (%q)`,
	"account_list_failed":    `List accounts failed: %v`,
	"account_no_entries":     `No registered accounts. Use 'account create <email> <password>' to create one`,
	"account_header":         `Registered accounts (%d):`,
	"account_columns":        `  uid UID   email login email      password password  status status`,
	"account_state_offline":  `offline`,
	"account_state_online":   `online`,
	"account_pwd_set":        `set`,
	"account_pwd_none":       `none`,
	"account_unknown_sub":    `Unknown account subcommand %q. Type 'help account' for usage.`,

	"complete_candidates":   `Candidates: %s`,
	"complete_did_you_mean": `Did you mean: %s`,

	"perm_disabled":           `Permission system is not enabled`,
	"perm_grant_failed":       `Grant admin failed: %v`,
	"perm_grant_ok":           `Granted admin to uid=%d`,
	"perm_revoke_failed":      `Revoke admin failed: %v`,
	"perm_revoke_ok":          `Revoked admin from uid=%d`,
	"perm_usage_self":         `Usage: perm [uid]`,
	"perm_usage_grant":        `Usage: perm grant <uid> <node>`,
	"perm_usage_revoke":       `Usage: perm revoke <uid> <node>`,
	"perm_node_grant_ok":      `Granted node to uid=%d: %s`,
	"perm_node_grant_failed":  `Grant node %s failed: %v`,
	"perm_node_revoke_ok":     `Revoked node from uid=%d: %s`,
	"perm_node_revoke_failed": `Revoke node %s failed: %v`,
	"perm_tree_header":        `Permission tree (%d):`,
	"perm_tree_columns":       `  id=%-12s parent=%-12s %s`,
	"perm_parent_none":        `-`,
	"perm_invalid_uid":        `Invalid uid %q: must be a positive integer`,
	"perm_list_failed":        `List grants failed: %v`,
	"perm_none_granted":       `uid=%d has no granted nodes`,
	"perm_granted_header":     `Granted nodes uid=%d (%d):`,
	"perm_granted_line":       `  id=%-12s %s`,
	"help_op_usage":           `Usage: op <uid>`,
	"help_op_desc":            `  Grants the built-in administrator node; the server console needs no permission check`,
	"help_deop_usage":         `Usage: deop <uid>`,
	"help_deop_desc":          `  Revokes the built-in administrator node and keeps other granted nodes`,
	"help_perm_usage":         `Usage: perm [uid]   (alias: perms, permissions)`,
	"help_perm_desc":          `  Without a uid, lists the tree definition; with a uid, lists directly granted nodes`,
	"help_perm_grant_usage":   `Usage: perm grant <uid> <node>`,
	"help_perm_revoke_usage":  `Usage: perm revoke <uid> <node>`,
	"help_op":                 `  op <uid>                                 Grant the built-in administrator node to a player`,
	"help_deop":               `  deop <uid>                               Revoke the built-in administrator node from a player`,
	"help_perm":               `  perm [uid]                               List the permission tree or the nodes granted to one player (alias perms)`,
	"perm_node_admin":         `Authorized administrator`,
	"perm_node_chat":          `Chat console`,
	"perm_node_chat_mute":     `Chat mute`,
	"perm_usage_self_syntax":  `Usage: %s`,
	"mute_usage":              `Usage: mute <uid> [time]`,
	"mute_invalid_uid":        `Invalid uid %q: must be a positive integer`,
	"mute_invalid_time":       `Invalid mute duration: %v`,
	"mute_failed":             `Mute failed: %v`,
	"mute_ok_until":           `Muted uid=%d until %s`,
	"mute_ok_forever":         `Muted uid=%d permanently`,
	"unmute_usage":            `Usage: unmute <uid>`,
	"unmute_failed":           `Unmute failed: %v`,
	"unmute_not_muted":        `uid=%d is not currently muted`,
	"unmute_ok":               `Unmuted uid=%d`,
	"help_mute_usage":         `Usage: mute <uid> [time]`,
	"help_mute_desc":          `  Mutes a player; time accepts s/m/h/d combinations, defaults to 1h, and forever is permanent`,
	"help_unmute_usage":       `Usage: unmute <uid>`,
	"help_unmute_desc":        `  Lifts a player's mute`,
	"help_mute":               `  mute <uid> [time]                       Mute a player, defaulting to 1h`,
	"help_unmute":             `  unmute <uid>                            Lift a player's mute`,
}
