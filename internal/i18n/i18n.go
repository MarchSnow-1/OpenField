// 本文件提供与具体模块无关的轻量语言类型与解析规则，只描述支持哪些语言，不存放任何文案表
// 解析把空串、空白与未识别的取值回落到 en-US，bilingual、both、dual 等旧取值也走同一回落分支
// 需要文案的模块自行维护消息表，本包不依赖 console、game 或 netx
// runtime.go 另外提供并发安全的运行时语言状态，供控制台切换后其他模块立即读到新值
//
// This file provides a lightweight language type and parsing rules shared by modules, without storing any message tables
// Resolution maps empty, whitespace, and unrecognized values to en-US, and legacy values such as bilingual, both, and dual take the same fallback
// Modules that render messages keep their own tables, and this package depends on neither console, game, nor netx
// runtime.go also provides a concurrency-safe runtime language state so other modules see a new value right after the console switches language
package i18n

import "strings"

// Language 表示单语输出模式，支持 zh-Hans、zh-Hant、ja-JP 与 en-US 四种
//
// Language represents a single-language output mode, supporting zh-Hans, zh-Hant, ja-JP, and en-US
type Language string

const (
	// LangZhHans 只输出简体中文文案
	//
	// LangZhHans renders Simplified Chinese messages only
	LangZhHans Language = "zh-Hans"
	// LangZhHant 只输出繁体中文文案
	//
	// LangZhHant renders Traditional Chinese messages only
	LangZhHant Language = "zh-Hant"
	// LangJaJP 只输出日语文案
	//
	// LangJaJP renders Japanese messages only
	LangJaJP Language = "ja-JP"
	// LangEnUS 只输出英文文案
	//
	// LangEnUS renders English messages only
	LangEnUS Language = "en-US"
)

// ResolveLanguage 把配置值或命令参数归一化为受支持的语言模式
// 空串、空白、未支持值与旧的双语别名都返回 en-US，常见缩写按对应语言处理
//
// ResolveLanguage normalizes a configuration value or command argument into a supported language mode
// Empty, whitespace, unsupported values, and legacy bilingual aliases all return en-US, and common abbreviations map to their corresponding languages
func ResolveLanguage(raw string) Language {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en", "en-us", "en_us", "english":
		return LangEnUS
	case "zh", "zh-hans", "zh_hans", "zh-cn", "chinese":
		return LangZhHans
	case "zh-hant":
		return LangZhHant
	case "ja-jp":
		return LangJaJP
	default:
		return LangEnUS
	}
}

// IsSupportedLanguage 判断归一化后的取值是否为可直接设置的语言模式
// 别名在解析阶段已被处理，因此这里只接受四种正式取值
//
// IsSupportedLanguage reports whether a normalized value is a directly selectable language mode
// Aliases are handled during resolution, so only the four official values are accepted here
func IsSupportedLanguage(raw string) bool {
	value := strings.ToLower(strings.TrimSpace(raw))
	return value == strings.ToLower(string(LangZhHans)) ||
		value == strings.ToLower(string(LangZhHant)) ||
		value == strings.ToLower(string(LangJaJP)) ||
		value == strings.ToLower(string(LangEnUS))
}
