// 本文件从 Item.Item 与多语言道具名称中识别跨性别时装药水及其持续时长
// 药水在静态表里没有独立 Buff 行，名称是唯一稳定的效果与时长来源，因此识别按 Agentia 标签与名称族而非单个道具 ID
//
// This file recognizes cross-gender fashion phials and their duration from Item.Item and localized item names
// The phials have no dedicated buff row in the static tables, so recognition uses the Agentia tag and name family instead of a single item ID
package gamedata

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// agentiaBagItemTag 是 Item.Item.NewBagItemTag 中消耗类药剂对应的枚举值
//
// agentiaBagItemTag is the Item.Item.NewBagItemTag enum value for consumable agentia
const agentiaBagItemTag int32 = 29

// FashionPhialDef 描述一支跨性别时装药水的 Buff 编号、目标性别与持续时长
// Duration 为零表示静态表名称声明该档位没有到期时间
//
// FashionPhialDef describes one cross-gender fashion phial's buff ID, target sex, and duration
// A zero Duration means the static-table name declares no expiry for that tier
type FashionPhialDef struct {
	ItemID    uint32
	BuffID    uint32
	TargetSex int32
	Duration  time.Duration
}

// 时装性别沿用 FashionInfo.NewSexType 的 1 男 2 女取值
//
// Fashion sex follows the FashionInfo.NewSexType values of 1 for male and 2 for female
const (
	FashionSexMale   int32 = 1
	FashionSexFemale int32 = 2

	// 客户端 GlobalBuff.GlobalBuff 中的两条跨性别定义，旧容器未打包该表时作为兜底
	//
	// The two cross-gender rows in the client GlobalBuff.GlobalBuff table, used as a fallback for older containers that omit it
	fallbackFashionBecomeFemaleBuffID uint32 = 481
	fallbackFashionBecomeMaleBuffID   uint32 = 491
)

// femaleToMalePhialMarkers 是女性角色可穿男性时装的药水名称族
//
// femaleToMalePhialMarkers are the phial name families that let female characters wear male fashion
var femaleToMalePhialMarkers = []string{
	"roseheart", "rose heart", "蔷薇之心", "薔薇之心", "薔薇の心", "장미의 심장",
}

// maleToFemalePhialMarkers 是男性角色可穿女性时装的药水名称族
//
// maleToFemalePhialMarkers are the phial name families that let male characters wear female fashion
var maleToFemalePhialMarkers = []string{
	"soul of cross-dressing", "女装之魂", "女裝之魂", "女装の魂", "여장의 혼",
}

// fashionPhialPermanentMarkers 表示名称声明该档位没有到期时间
//
// fashionPhialPermanentMarkers mark names that declare a tier without an expiry
var fashionPhialPermanentMarkers = []string{
	"permanent", "永久", "永続", "영구",
}

// fashionPhialDurationPattern 从名称括号中读取天数与常见本地化单位
// 单位集合覆盖当前容器中的 d/day/days/天/日/日間/일，不匹配时按非药水处理以免误判其他药剂
//
// fashionPhialDurationPattern reads days and common localized units from the parenthesized name suffix
// The unit set covers d/day/days/天/日/日間/일 in the current container, and a mismatch is treated as a non-phial to avoid misclassifying other potions
var fashionPhialDurationPattern = regexp.MustCompile(`(?i)[（(]\s*(\d+)\s*(?:days|day|d|天|日間|日|일)\s*[）)]`)

// FashionPhial 返回指定道具对应的跨性别时装药水定义
// 非 Agentia、非该名称族或名称无法解析出明确档位时返回 false
//
// FashionPhial returns the cross-gender fashion phial definition for one item
// It returns false for non-Agentia items, other name families, and names without a definite tier
func (t *Tables) FashionPhial(itemID uint32) (FashionPhialDef, bool) {
	if t == nil || itemID == 0 {
		return FashionPhialDef{}, false
	}
	item, ok := t.Items[itemID]
	if !ok || item.BagItemTag != agentiaBagItemTag {
		return FashionPhialDef{}, false
	}
	name := strings.ToLower(strings.TrimSpace(item.Name))
	if name == "" {
		return FashionPhialDef{}, false
	}

	def := FashionPhialDef{ItemID: item.ID}
	var defineType int32
	switch {
	case containsAny(name, femaleToMalePhialMarkers):
		def.TargetSex = FashionSexMale
		defineType = 2
	case containsAny(name, maleToFemalePhialMarkers):
		def.TargetSex = FashionSexFemale
		defineType = 1
	default:
		return FashionPhialDef{}, false
	}
	buff, ok := t.GlobalBuffForDefineType(defineType)
	if !ok {
		switch defineType {
		case 1:
			buff = GlobalBuffDef{ID: fallbackFashionBecomeFemaleBuffID, DefineType: 1}
		case 2:
			buff = GlobalBuffDef{ID: fallbackFashionBecomeMaleBuffID, DefineType: 2}
		default:
			return FashionPhialDef{}, false
		}
	}
	def.BuffID = buff.ID
	if containsAny(name, fashionPhialPermanentMarkers) {
		return def, true
	}
	match := fashionPhialDurationPattern.FindStringSubmatch(name)
	if len(match) != 2 {
		return FashionPhialDef{}, false
	}
	days, err := strconv.Atoi(match[1])
	if err != nil || days <= 0 {
		return FashionPhialDef{}, false
	}
	def.Duration = time.Duration(days) * 24 * time.Hour
	return def, true
}

// GlobalBuffForDefineType 返回指定 eGlobalBuffDefineType 的最小 GlobalBuff 行
// 同一类型出现多行时取编号最小者，使跨性别药水的 Buff 选择不依赖表遍历顺序
//
// GlobalBuffForDefineType returns the lowest-ID GlobalBuff row for one eGlobalBuffDefineType
// When several rows share a type, the lowest ID wins so phial buff selection does not depend on table iteration order
func (t *Tables) GlobalBuffForDefineType(defineType int32) (GlobalBuffDef, bool) {
	if t == nil || defineType == 0 {
		return GlobalBuffDef{}, false
	}
	var selected GlobalBuffDef
	found := false
	for id, def := range t.GlobalBuffs {
		if def.DefineType != defineType {
			continue
		}
		if !found || id < selected.ID {
			selected = def
			found = true
		}
	}
	return selected, found
}

// containsAny 判断文本是否包含任一标记，调用方负责先做大小写归一
//
// containsAny reports whether text contains any marker, with case normalization left to the caller
func containsAny(text string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}
