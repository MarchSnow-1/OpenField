// 本文件维护主服务端启动与退出阶段面向服主的日志文案，按语言分成四张键集一致的表
// 启动横幅、日志目录、协议数据容器版本、关闭与停止提示都走这里，语言取 console.language 并回落到 en-US
// 协议解析、存储连接、权限预置等排错日志仍由 main.go 直接用英文输出，便于 grep 与排错
//
// This file keeps the operator-facing startup and shutdown log messages of the main server in four tables with identical keys
// The startup banner, log directory, protocol data container versions, and shutdown notices live here, following console.language and falling back to en-US
// Diagnostics such as protocol parsing, storage connection, and permission bootstrap stay in plain English inside main.go so they remain easy to grep
package main

import (
	"fmt"

	"openfield/internal/i18n"
)

// zhHansMessages 是启动与退出阶段全部简体中文日志的唯一来源
//
// zhHansMessages is the single source of all startup and shutdown log messages in Simplified Chinese
var zhHansMessages = map[string]string{
	"logging_to":                `[openfield] 日志写入 %s`,
	"starting":                  `[openfield] %s 正在启动 (opcodes=%d, items=%d, chars=%d, gachas=%d, shops=%d, storage=%s, region=%s, version=%s)`,
	"shutting_down":             `[openfield] 正在关闭服务端...`,
	"stopped":                   `[openfield] 服务端已停止`,
	"container_info":            `[protocoldata] 已加载容器 %s，目标版本=%s，实际版本=%s，生成工具=%s，数据源=%s`,
	"unknown_value":             `(未知)`,
	"protocol_data_load_failed": `[openfield] 加载协议数据 (%s) 失败: %v；请把 tables.ofpd 放到工作目录，或用 -tables <路径> 指定，或设置 server.tables_path`,
	"container_unsupported":     `[openfield] 协议数据容器版本 %s 与本程序目标版本 %s 不匹配: %v；请用与目标版本匹配的 OFPD-Parser 重新生成容器`,
}

// enUSMessages 是启动与退出阶段全部英文日志的唯一来源，键集与 zhHansMessages 一致
//
// enUSMessages is the single source of all startup and shutdown log messages in English, with a key set identical to zhHansMessages
var enUSMessages = map[string]string{
	"logging_to":                `[openfield] logging to %s`,
	"starting":                  `[openfield] %s starting (opcodes=%d, items=%d, chars=%d, gachas=%d, shops=%d, storage=%s, region=%s, version=%s)`,
	"shutting_down":             `[openfield] shutting down...`,
	"stopped":                   `[openfield] stopped cleanly`,
	"container_info":            `[protocoldata] container %s target=%s format=%s producer=%s source=%s`,
	"unknown_value":             `(unknown)`,
	"protocol_data_load_failed": `[openfield] load protocol data (%s): %v; place tables.ofpd in the working directory, pass -tables <path>, or set server.tables_path`,
	"container_unsupported":     `[openfield] protocol data container version %s does not match the build target %s: %v; regenerate the container with a matching OFPD-Parser`,
}

// zhHantMessages 是启动与退出阶段全部繁体中文日志的唯一来源，键集与 zhHansMessages 一致
//
// zhHantMessages is the single source of all startup and shutdown log messages in Traditional Chinese, with a key set identical to zhHansMessages
var zhHantMessages = map[string]string{
	"logging_to":                `[openfield] 日誌寫入 %s`,
	"starting":                  `[openfield] %s 正在啟動 (opcodes=%d, items=%d, chars=%d, gachas=%d, shops=%d, storage=%s, region=%s, version=%s)`,
	"shutting_down":             `[openfield] 正在關閉伺服器...`,
	"stopped":                   `[openfield] 伺服器已停止`,
	"container_info":            `[protocoldata] 已載入容器 %s，目標版本=%s，實際版本=%s，產生工具=%s，資料來源=%s`,
	"unknown_value":             `(未知)`,
	"protocol_data_load_failed": `[openfield] 載入協定資料 (%s) 失敗: %v；請把 tables.ofpd 放到工作目錄，或用 -tables <路徑> 指定，或設定 server.tables_path`,
	"container_unsupported":     `[openfield] 協定資料容器版本 %s 與本程式目標版本 %s 不相容: %v；請用與目標版本相符的 OFPD-Parser 重新產生容器`,
}

// jaJPMessages 是启动与退出阶段全部日语日志的唯一来源，键集与 zhHansMessages 一致
//
// jaJPMessages is the single source of all startup and shutdown log messages in Japanese, with a key set identical to zhHansMessages
var jaJPMessages = map[string]string{
	"logging_to":                `[openfield] ログ出力先 %s`,
	"starting":                  `[openfield] %s を起動しています (opcodes=%d, items=%d, chars=%d, gachas=%d, shops=%d, storage=%s, region=%s, version=%s)`,
	"shutting_down":             `[openfield] サーバーをシャットダウンしています...`,
	"stopped":                   `[openfield] サーバーを停止しました`,
	"container_info":            `[protocoldata] コンテナ %s を読み込みました（目標バージョン=%s、実際のバージョン=%s、生成ツール=%s、データソース=%s）`,
	"unknown_value":             `(不明)`,
	"protocol_data_load_failed": `[openfield] プロトコルデータ (%s) の読み込みに失敗しました: %v；tables.ofpd を作業ディレクトリに配置するか、-tables <パス> で指定するか、server.tables_path を設定してください`,
	"container_unsupported":     `[openfield] プロトコルデータコンテナのバージョン %s はこのビルドの目標バージョン %s と互換性がありません: %v；目標バージョンに合う OFPD-Parser でコンテナを再生成してください`,
}

// startupMessage 按语言渲染一条启动或退出日志，未识别语言回落到 en-US，键缺失时返回键名便于测试发现漏配
//
// startupMessage formats one startup or shutdown log line for the requested language, falling back to en-US for unsupported values and returning the key itself when missing so tests expose the gap
func startupMessage(lang i18n.Language, key string, args ...any) string {
	table := enUSMessages
	switch lang {
	case i18n.LangZhHans:
		table = zhHansMessages
	case i18n.LangZhHant:
		table = zhHantMessages
	case i18n.LangJaJP:
		table = jaJPMessages
	}
	if format, ok := table[key]; ok {
		return fmt.Sprintf(format, args...)
	}
	return key
}
