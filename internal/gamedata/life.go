// 本文件按 LifeType 映射加载六张生活职业表，为生活技能协议提供配方、等级与技能查询
//
// This file loads the six life profession tables using the LifeType mapping and serves recipe, level and skill queries for life protocols
package gamedata

import (
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// pb.LifeType 枚举值与表的对应关系，Spin 对应 Sewing(5)，LifeGather 对应 Gathering(6)
//
// The pb.LifeType enum values and their table mapping, where Spin maps to Sewing(5) and LifeGather maps to Gathering(6)
const (
	LifeTypeCooking    int32 = 1
	LifeTypeFishing    int32 = 2
	LifeTypeMaking     int32 = 3
	LifeTypeHandicraft int32 = 4
	LifeTypeSewing     int32 = 5
	LifeTypeGathering  int32 = 6
)

// LifeRecipeQuestReward 描述配方行上的图鉴或成就奖励关联
//
// LifeRecipeQuestReward describes one pictorial-book or achievement reward link on a recipe row
type LifeRecipeQuestReward struct {
	AchieveConditionID uint32
	RewardID           uint32
}

// LifeRecipeDef 描述单条生活配方，产出道具来自 GetItemID 或 ItemID，原料合并固定消耗与材料列表
// CookToolType 与 FishSizeType 分别取自烹饪的 NewCookToolType 与钓鱼的 NewSizeType，供等级条件按分类匹配
//
// LifeRecipeDef describes one life recipe, whose output comes from GetItemID or ItemID and whose materials merge the fixed cost with the item list
// CookToolType and FishSizeType come from the cooking NewCookToolType and fishing NewSizeType fields so level conditions can match by category
type LifeRecipeDef struct {
	ID              uint32
	LifeType        int32
	OutputItemID    uint32
	UnlockLevel     uint32
	NeedTime        uint32
	ProficiencyGain uint32
	CookToolType    uint32
	FishSizeType    uint32
	Materials       []ItemAmount
	QuestRewards    []LifeRecipeQuestReward
}

// LifeLevelQuestDef 描述生活等级表上的一条等级成就条件，目标次数由 CompleteLimit 给出
//
// LifeLevelQuestDef describes one level-achievement condition on a life level row, whose target count is CompleteLimit
type LifeLevelQuestDef struct {
	AchieveConditionID uint32
	Proficiency        uint32
	CompleteLimit      uint32
}

// LifeLevelDef 描述生活职业单个等级的熟练度门槛与升级消耗
//
// LifeLevelDef describes the proficiency threshold and upgrade cost of one level in a life profession
type LifeLevelDef struct {
	ID            uint32
	LifeType      int32
	Level         uint32
	Proficiency   uint32
	CostItemID    uint32
	CostCount     uint32
	NeedItemID    uint32
	NeedItemCount uint32
	Quests        []LifeLevelQuestDef
}

// LifeSpellLevelDef 描述生活技能的单个等级及其解锁条件与消耗
//
// LifeSpellLevelDef describes one level of a life skill with its unlock condition and costs
type LifeSpellLevelDef struct {
	Level             uint32
	NeedLifeLevel     uint32
	NeedTime          uint32
	NeedCurrencyID    uint32
	NeedCurrencyCount uint32
	NeedItems         []ItemAmount
	EffectType        int32
	Param1            float64
	Param2            float64
}

// LifeSpellDef 描述单个生活技能及其全部等级
//
// LifeSpellDef describes one life skill and all of its levels
type LifeSpellDef struct {
	ID       uint32
	LifeType int32
	MaxLevel uint32
	Levels   []LifeSpellLevelDef
}

// lifeRecipeSpec 描述一张配方表在描述集与数据中的精确字段名
//
// lifeRecipeSpec holds the exact field names of one recipe table in the descriptor set and data
type lifeRecipeSpec struct {
	excel          string
	sheet          string
	levelField     protoreflect.Name
	outputField    protoreflect.Name
	materialsField protoreflect.Name
	materialID     protoreflect.Name
	materialCount  protoreflect.Name
	questField     protoreflect.Name
}

// lifeSpellSpec 描述一张技能表在描述集与数据中的精确字段名
//
// lifeSpellSpec holds the exact field names of one spell table in the descriptor set and data
type lifeSpellSpec struct {
	excel         string
	sheet         string
	itemsField    protoreflect.Name
	needLifeLevel protoreflect.Name
	needItemField protoreflect.Name
	param1Field   protoreflect.Name
	param2Field   protoreflect.Name
}

// lifeLevelSpec 描述一张等级表在描述集与数据中的精确字段名，questField 指向该等级的成就条件列表
//
// lifeLevelSpec holds the exact field names of one level table, where questField is the level-achievement condition list
type lifeLevelSpec struct {
	excel      string
	sheet      string
	questField protoreflect.Name
}

var lifeRecipeSpecs = map[int32]lifeRecipeSpec{
	LifeTypeCooking:    {"Cooking", "CookFood", "CookLevel", "GetItemID", "CookFoodItems", "FoodItemID", "FoodItemCount", "CookFoodQuestRewards"},
	LifeTypeFishing:    {"Fishing", "FishingInfo", "NeedLevel", "ItemID", "", "", "", "FishAchieveRewards"},
	LifeTypeMaking:     {"Make", "MakeItem", "MakeLevel", "GetItemID", "MakeItems", "ItemID", "ItemCount", "MakeAchieveRewards"},
	LifeTypeHandicraft: {"Handicraft", "HandicraftItem", "HandicraftLevel", "GetItemID", "HandicraftItems", "ItemID", "ItemCount", "HandicraftAchieveRewards"},
	LifeTypeSewing:     {"Spin", "SpinItem", "SpinLevel", "GetItemID", "SpinItems", "ItemID", "ItemCount", "SpinAchieveRewards"},
	LifeTypeGathering:  {"LifeGather", "LifeGatherItem", "GatherLevel", "ItemID", "", "", "", "LifeGatherAchieveRewards"},
}

// lifeLevelSpecs 按 LifeType 映射六张等级表及其等级成就条件字段
//
// lifeLevelSpecs maps each LifeType to its level table and level-achievement condition field
var lifeLevelSpecs = map[int32]lifeLevelSpec{
	LifeTypeCooking:    {"Cooking", "CookLevel", "CookLevelQuest"},
	LifeTypeFishing:    {"Fishing", "FishingLevel", "FishingLevelQuest"},
	LifeTypeMaking:     {"Make", "MakeLevel", "MakeLevelAchieve"},
	LifeTypeHandicraft: {"Handicraft", "HandicraftLevel", "HandicraftLevelAchieve"},
	LifeTypeSewing:     {"Spin", "SpinLevel", "SpinLevelAchieve"},
	LifeTypeGathering:  {"LifeGather", "LifeGather", "LifeGatherLevelAchieve"},
}

var lifeSpellSpecs = map[int32]lifeSpellSpec{
	LifeTypeCooking:    {"Cooking", "CookSpell", "CookSpellItems", "NeedCookLevel", "CookNeedItem", "SpellParam1", "SpellParam2"},
	LifeTypeFishing:    {"Fishing", "FishingSpell", "FishingSpellItems", "NeedFishLevel", "FishingNeedItem", "Param1", "Param2"},
	LifeTypeMaking:     {"Make", "MakeSpell", "MakeSpellItems", "NeedMakeLevel", "MakeNeedItem", "SpellParam1", "SpellParam2"},
	LifeTypeHandicraft: {"Handicraft", "HandicraftSpell", "HandicraftSpellItems", "NeedHandicraftLevel", "HandicraftNeedItem", "SpellParam1", "SpellParam2"},
	LifeTypeSewing:     {"Spin", "SpinSpell", "SpinSpellItems", "NeedSpinLevel", "SpinNeedItem", "SpellParam1", "SpellParam2"},
	LifeTypeGathering:  {"LifeGather", "LifeGatherSpell", "LifeGatherSpellItems", "NeedGatherLevel", "LifeGatherNeedItem", "SpellParam1", "SpellParam2"},
}

func (t *Tables) loadLifeTables() {
	for lifeType := range lifeRecipeSpecs {
		t.LifeRecipes[lifeType] = make(map[uint32]*LifeRecipeDef)
	}
	for lifeType := range lifeLevelSpecs {
		t.LifeLevels[lifeType] = make(map[uint32]*LifeLevelDef)
	}
	for lifeType := range lifeSpellSpecs {
		t.LifeSpells[lifeType] = make(map[uint32]*LifeSpellDef)
	}
	for lifeType, spec := range lifeRecipeSpecs {
		t.loadLifeRecipes(lifeType, spec)
	}
	for lifeType, spec := range lifeLevelSpecs {
		t.loadLifeLevels(lifeType, spec)
	}
	for lifeType, spec := range lifeSpellSpecs {
		t.loadLifeSpells(lifeType, spec)
	}
}

func (t *Tables) loadLifeRecipes(lifeType int32, spec lifeRecipeSpec) {
	rows, err := t.LoadSheet(spec.excel, spec.sheet)
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := &LifeRecipeDef{
			ID:           uint32(id),
			LifeType:     lifeType,
			UnlockLevel:  uint32(getInt32(row, spec.levelField)),
			NeedTime:     uint32(getInt32(row, "NeedTime")),
			OutputItemID: uint32(getInt32(row, spec.outputField)),
			CookToolType: uint32(getInt32(row, "NewCookToolType")),
			FishSizeType: uint32(getInt32(row, "NewSizeType")),
		}
		if def.OutputItemID == 0 {
			def.OutputItemID = uint32(id)
		}
		if costID := getInt32(row, "NeedItemID"); costID > 0 {
			def.Materials = append(def.Materials, ItemAmount{ItemID: uint32(costID), Count: uint32(getInt32(row, "NeedItemCount"))})
		}
		if spec.materialsField != "" {
			for _, sub := range t.listField(row, spec.materialsField) {
				if itemID := getInt32(sub, spec.materialID); itemID > 0 {
					def.Materials = append(def.Materials, ItemAmount{ItemID: uint32(itemID), Count: uint32(getInt32(sub, spec.materialCount))})
				}
			}
		}
		for _, sub := range t.listField(row, spec.questField) {
			def.QuestRewards = append(def.QuestRewards, LifeRecipeQuestReward{
				AchieveConditionID: uint32(getInt32(sub, "AchieveConditionID")),
				RewardID:           uint32(getInt32(sub, "RewardID")),
			})
		}
		t.LifeRecipes[lifeType][def.ID] = def
	}
}

// loadLifeLevels 解析单张等级表的等级、熟练度门槛与等级成就条件列表
// 条件列表来自该表的 questField，任一子项缺少 AchieveConditionID 时跳过该子项，其余字段按原值保留
//
// loadLifeLevels parses one level table's levels, proficiency thresholds and level-achievement condition list
// The condition list comes from the table's questField, and a sub-entry without AchieveConditionID is skipped while other fields keep their configured values
func (t *Tables) loadLifeLevels(lifeType int32, spec lifeLevelSpec) {
	rows, err := t.LoadSheet(spec.excel, spec.sheet)
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		needItemID := getInt32(row, "NeedItemID")
		needItemCount := getInt32(row, "NeedItemCount")
		costItemID, costCount := needItemID, needItemCount
		// 钓鱼表使用 UpLevelNeedItemID/Count 表示升级消耗，NeedItemID/Count 表示钓鱼前置消耗
		//
		// The fishing table uses UpLevelNeedItemID/Count for the upgrade cost and NeedItemID/Count for the fishing prerequisite
		if lifeType == LifeTypeFishing {
			if upID := getInt32(row, "UpLevelNeedItemID"); upID > 0 {
				costItemID, costCount = upID, getInt32(row, "UpLevelNeedItemCount")
			}
		}
		def := &LifeLevelDef{
			ID:            uint32(id),
			LifeType:      lifeType,
			Level:         uint32(id),
			Proficiency:   uint32(getInt32(row, "UpgradeLevelByProficiency")),
			CostItemID:    uint32(costItemID),
			CostCount:     uint32(costCount),
			NeedItemID:    uint32(needItemID),
			NeedItemCount: uint32(needItemCount),
		}
		for _, sub := range t.listField(row, spec.questField) {
			achieveID := uint32(getInt32(sub, "AchieveConditionID"))
			if achieveID == 0 {
				continue
			}
			def.Quests = append(def.Quests, LifeLevelQuestDef{
				AchieveConditionID: achieveID,
				Proficiency:        uint32(getInt32(sub, "Proficiency")),
				CompleteLimit:      uint32(getInt32(sub, "CompleteLimit")),
			})
		}
		t.LifeLevels[lifeType][def.Level] = def
	}
}

func (t *Tables) loadLifeSpells(lifeType int32, spec lifeSpellSpec) {
	rows, err := t.LoadSheet(spec.excel, spec.sheet)
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := &LifeSpellDef{
			ID:       uint32(id),
			LifeType: lifeType,
		}
		for _, sub := range t.listField(row, spec.itemsField) {
			level := LifeSpellLevelDef{
				Level:             uint32(getInt32(sub, "Level")),
				NeedLifeLevel:     uint32(getInt32(sub, spec.needLifeLevel)),
				NeedTime:          uint32(getInt32(sub, "NeedTime")),
				NeedCurrencyID:    uint32(getInt32(sub, "NeedCurrencyID")),
				NeedCurrencyCount: uint32(getInt32(sub, "NeedCurrencyCount")),
				EffectType:        getInt32(sub, "NewLifeSpellEffectType"),
				Param1:            getFloat(sub, spec.param1Field),
				Param2:            getFloat(sub, spec.param2Field),
			}
			for _, need := range t.listField(sub, spec.needItemField) {
				if itemID := getInt32(need, "NeedItemID"); itemID > 0 {
					level.NeedItems = append(level.NeedItems, ItemAmount{ItemID: uint32(itemID), Count: uint32(getInt32(need, "NeedItemCount"))})
				}
			}
			def.Levels = append(def.Levels, level)
		}
		if len(def.Levels) == 0 {
			continue
		}
		sort.Slice(def.Levels, func(i, j int) bool { return def.Levels[i].Level < def.Levels[j].Level })
		def.MaxLevel = def.Levels[len(def.Levels)-1].Level
		t.LifeSpells[lifeType][def.ID] = def
	}
}

// LifeRecipe 按 LifeType 与配方 ID 查询单条生活配方
//
// LifeRecipe looks up one life recipe by LifeType and recipe ID
func (t *Tables) LifeRecipe(lifeType int32, recipeID uint32) (*LifeRecipeDef, bool) {
	if t == nil || t.LifeRecipes == nil {
		return nil, false
	}
	byID := t.LifeRecipes[lifeType]
	if byID == nil {
		return nil, false
	}
	def, ok := byID[recipeID]
	return def, ok
}

// LifeRecipesByType 返回指定 LifeType 的全部配方，按 ID 升序排列
//
// LifeRecipesByType returns all recipes of the given LifeType sorted by ID ascending
func (t *Tables) LifeRecipesByType(lifeType int32) []*LifeRecipeDef {
	if t == nil || t.LifeRecipes == nil {
		return nil
	}
	out := make([]*LifeRecipeDef, 0, len(t.LifeRecipes[lifeType]))
	for _, def := range t.LifeRecipes[lifeType] {
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LifeSpellsByType 返回指定 LifeType 的全部技能，按技能 ID 升序排列
//
// LifeSpellsByType returns all skills of the given LifeType sorted by skill ID ascending
func (t *Tables) LifeSpellsByType(lifeType int32) []*LifeSpellDef {
	if t == nil || t.LifeSpells == nil {
		return nil
	}
	out := make([]*LifeSpellDef, 0, len(t.LifeSpells[lifeType]))
	for _, def := range t.LifeSpells[lifeType] {
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LifeLevelDef 按 LifeType 与等级查询单条生活等级配置
//
// LifeLevelDef looks up one life level configuration by LifeType and level
func (t *Tables) LifeLevelDef(lifeType int32, level uint32) (*LifeLevelDef, bool) {
	if t == nil || t.LifeLevels == nil {
		return nil, false
	}
	byLevel := t.LifeLevels[lifeType]
	if byLevel == nil {
		return nil, false
	}
	def, ok := byLevel[level]
	return def, ok
}

// LifeLevelDefs 返回指定生活职业的全部等级配置，按等级升序排列
//
// LifeLevelDefs returns every level configuration of one profession sorted by level ascending
func (t *Tables) LifeLevelDefs(lifeType int32) []*LifeLevelDef {
	if t == nil || t.LifeLevels == nil {
		return nil
	}
	byLevel := t.LifeLevels[lifeType]
	if len(byLevel) == 0 {
		return nil
	}
	out := make([]*LifeLevelDef, 0, len(byLevel))
	for _, def := range byLevel {
		if def == nil {
			continue
		}
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Level < out[j].Level })
	return out
}

// LifeLevelDefsUpTo 返回不超过指定等级的等级配置，按等级升序排列
// 生活等级成就按已解锁等级推进，因此这里给出从 1 级到当前等级的完整列表
//
// LifeLevelDefsUpTo returns the level configurations up to the given level sorted by level ascending
// Life level achievements advance across unlocked levels, so the result covers level 1 through the requested level
func (t *Tables) LifeLevelDefsUpTo(lifeType int32, maxLevel uint32) []*LifeLevelDef {
	if maxLevel == 0 {
		return nil
	}
	all := t.LifeLevelDefs(lifeType)
	out := make([]*LifeLevelDef, 0, len(all))
	for _, def := range all {
		if def.Level > maxLevel {
			break
		}
		out = append(out, def)
	}
	return out
}
