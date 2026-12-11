// 本文件实现基于外部协议数据容器的静态游戏配置表加载器
// 服务端在启动时把容器里的描述符与 JSON 行集构造成内存索引，以支持道具分类、角色模板、商店商品与抽卡奖池等核心逻辑
//
// This file implements a static game data table loader backed by an external protocol data container
// At startup the container's descriptors and JSON row sets become in-memory indexes for item tags, character templates, shop grids, and gacha pools
package gamedata

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/protocoldata"
)

// MoonShardItemID 是雪花球场景月影点收集时发放默认奖励所用的道具编号
// 该常量仅用于月影点的默认奖励
// 雪花球场景的月影点在 MoonStone.StoneUnlockData 中没有独立奖励行，收集时按该道具单件发放默认奖励
//
// MoonShardItemID is the item used as the default reward when collecting snow-globe moon spots
// This constant is used only for the moon-spot default reward
// Snow-globe moon spots have no dedicated reward row in MoonStone.StoneUnlockData, so collecting one grants a single unit of this item
const MoonShardItemID uint32 = 124

// ItemDef 描述来自 Item.bytes 的单个道具静态定义
//
// ItemDef describes a static item definition loaded from Item.bytes
type ItemDef struct {
	ID         uint32
	TextID     uint32
	Name       string
	RelateID   uint32
	Quality    uint32
	StackCount uint32
	BagItemTag int32
	UITag      int32
}

// GlobalBuffDef 描述来自 GlobalBuff.GlobalBuff 的全局 Buff 静态定义
//
// GlobalBuffDef describes a global buff definition loaded from GlobalBuff.GlobalBuff
type GlobalBuffDef struct {
	ID         uint32
	NameID     uint32
	IconID     uint32
	DefineType int32
}

// CharacterDef 描述来自 Character.bytes 的角色静态模板
//
// CharacterDef describes a static character template loaded from Character.bytes
type CharacterDef struct {
	ID                 uint32
	Name               string
	ItemID             uint32
	RuleID             uint32
	GrowthLevelID      uint32
	HatID              uint32
	HairID             uint32
	ClothID            uint32
	OrnID              uint32
	DefaultWeaponID    uint32
	SpellIDs           []uint32
	SexType            int32
	IsShow             bool
	CharacterAchieveID uint32
	AchieveRewardID    uint32
}

// CharacterAchieveRewardEntry 描述 Character.CharacterAchieveReward 子行中的单个纪念章奖励条目
//
// CharacterAchieveRewardEntry describes one badge reward entry inside a Character.CharacterAchieveReward row
type CharacterAchieveRewardEntry struct {
	Num                uint32
	UIIndex            uint32
	UnlockItemID       uint32
	UnlockItemCount    uint32
	RewardItemID       uint32
	RewardItemCount    uint32
	NewRewardPriceType uint32
}

// CharacterAchieveRewardDef 描述来自 Character.CharacterAchieveReward 的单个角色纪念章奖励配置
//
// CharacterAchieveRewardDef describes one character badge reward configuration from Character.CharacterAchieveReward
type CharacterAchieveRewardDef struct {
	ID    uint32
	Items []CharacterAchieveRewardEntry
}

// WeaponDef 描述来自 Weapon.bytes 的武器静态定义
//
// WeaponDef describes a static weapon definition loaded from Weapon.bytes
type WeaponDef struct {
	ID         uint32
	ItemID     uint32
	Durability uint32
	SystemType int32
	WeaponType int32
}

// ArmorDef 描述来自 Armor.bytes 的防具静态定义
//
// ArmorDef describes a static armor definition loaded from Armor.bytes
type ArmorDef struct {
	ID         uint32
	ItemID     uint32
	SystemType int32
	EquipType  int32
}

// FashionDef 描述来自 Fashion.bytes 的时装静态定义
//
// FashionDef describes a static fashion definition loaded from Fashion.bytes
type FashionDef struct {
	ID              uint32
	ItemID          uint32
	OnlyCharacterID uint32
	SexType         int32
	FashionType     int32
}

// GachaDef 描述来自 Gacha.bytes 的单个卡池基础配置
//
// GachaDef describes a single gacha banner configuration from Gacha.bytes
type GachaDef struct {
	ID                 uint32
	Index              uint32
	OpeningTime        string
	ClosingTime        string
	IsFree             bool
	Method1ID          uint32
	ConsumeItem1ID     uint32
	Method1Count       uint32
	ConsumeItem1Num    uint32
	ConsumeItem2ID     uint32
	Method2Count       uint32
	ConsumeItem2Num    uint32
	MaxTimes           uint32
	CharacterID1       uint32
	CharacterID2       uint32
	CharacterID3       uint32
	OptionalNum        uint32
	OptionalPoolID     uint32
	BigGuaranteePoolID uint32
	UIGachaType        int32
}

// GachaRewardEntry 描述抽卡奖励池中的单个候选道具条目
//
// GachaRewardEntry describes one candidate item entry inside a gacha reward pool
type GachaRewardEntry struct {
	ItemID     uint32
	IsOptional bool
}

// ShopDef 描述来自 Shop.bytes 的单个商店元数据
//
// ShopDef describes metadata for one shop from Shop.bytes
type ShopDef struct {
	ID       uint32
	GridID   uint32
	ShopType int32
}

// ShopGridDef 描述商店内的单个货架格子定义，愿望单折扣按 100 倍定点整数保存
//
// ShopGridDef describes one grid slot inside a shop, with the wishlist discount stored as a fixed-point integer scaled by 100
type ShopGridDef struct {
	GridID           uint32
	Index            uint32
	FirstBuyShopPool uint32
	ShopPoolID       uint32
	BuyMaxCount      int32
	RefreshType      int32
	GoodsID          string
	WishlistPrice    uint32
	WishlistDiscount uint32
	IncreasingID     uint32
	IsGift           bool
}

// ShopPoolItemDef 描述商店商品池中的单个可售条目及价格
//
// ShopPoolItemDef describes one purchasable entry and currency cost inside a shop pool
type ShopPoolItemDef struct {
	ItemID     uint32
	ItemNum    uint32
	Index      uint32
	AddItemID  uint32
	AddItemNum uint32
	CurrencyID uint32
	Price      uint32
}

// FindShopPoolItem 按商品池 ID 与池内序号查找条目，poolIndex 对应配置表 Items.Index
// 池或序号不存在时返回 false，调用方应跳过该商品而不是构造替代条目
//
// FindShopPoolItem looks up an entry by pool ID and in-pool index, where poolIndex matches Items.Index
// It returns false for a missing pool or index so callers can skip the entry instead of inventing a replacement
func (t *Tables) FindShopPoolItem(poolID, poolIndex uint32) (ShopPoolItemDef, bool) {
	if t == nil || poolID == 0 {
		return ShopPoolItemDef{}, false
	}
	for _, entry := range t.ShopPools[poolID] {
		if entry.Index == poolIndex {
			return entry, true
		}
	}
	return ShopPoolItemDef{}, false
}

// SceneDef 描述来自 Scene.bytes 的场景基础配置
//
// SceneDef describes a static scene configuration from Scene.bytes
type SceneDef struct {
	ID          uint32
	TextID      uint32
	SceneName   string
	DisplayName string
	AreaID      uint32
	SceneType   int32
}

// BattlePassLevelDef 描述战令中的单个等级及其奖励列表
//
// BattlePassLevelDef describes one level in a battle pass and its reward list
type BattlePassLevelDef struct {
	Level   uint32
	Exp     uint32
	Rewards []ItemAmount
}

// BattlePassDef 描述来自 BattlePass.bytes 的单个战令配置
//
// BattlePassDef describes one battle pass configuration from BattlePass.bytes
type BattlePassDef struct {
	ID            uint32
	ShopID        uint32
	MaxExp        uint32
	DayQuestID    uint32
	WeekQuestID   uint32
	SeasonQuestID uint32
	Levels        []BattlePassLevelDef
}

// TeamModeDef 描述来自 TeamGameplay.bytes 的单个组队玩法模式及其子模式
//
// TeamModeDef describes one team gameplay mode and its submode from TeamGameplay.bytes
type TeamModeDef struct {
	ModeID     uint32
	SubModeID  uint32
	PlayMode   int32
	GameplayID uint32
	PlayerMin  uint32
	PlayerMax  uint32
}

// TreasureBoxDef 描述来自 TreasureBox.bytes 的单个宝箱配置，RelateID 来自 TreasureBoxConfigure.RelateID
// BoxType 与 RewardType 分别来自 NewTreasureBoxType 与 NewTreasureBoxRewardType，决定奖励池推导路径
//
// TreasureBoxDef describes one treasure box configuration from TreasureBox.bytes, with RelateID taken from TreasureBoxConfigure.RelateID
// BoxType and RewardType come from NewTreasureBoxType and NewTreasureBoxRewardType and select the reward pool derivation path
type TreasureBoxDef struct {
	ID           uint32
	RelateID     uint32
	RewardPoolID uint32
	BoxType      int32
	RewardType   int32
	ShowType     int32
}

// DungeonDef 描述来自 Dungeon.bytes Dungeon sheet 的单个副本静态配置
//
// DungeonDef describes one dungeon row from the Dungeon sheet of Dungeon.bytes
type DungeonDef struct {
	ID              uint32
	DungeonID       uint32
	SceneID         uint32
	NeedPlayerLevel uint32
	RecommendLv     uint32
	RewardID        uint32
	// ItemID 与 ItemNum 是副本消耗道具与数量，NewConsumptionMode 决定在进本、开箱或通关成功的哪个节点扣除
	//
	// ItemID and ItemNum name the dungeon cost item and amount, while NewConsumptionMode selects whether deduction happens on entry, box opening, or successful completion
	ItemID                      uint32
	ItemNum                     uint32
	NewConsumptionMode          int32
	NewTreasureBoxRewardType    int32
	IsCanSweep                  bool
	ShowRewardID                uint32
	NewMissionType              int32
}

// AbyssSeasonDef 描述来自 Abyss.bytes AbyssSeason sheet 的单个深渊赛季配置
//
// AbyssSeasonDef describes one season row from the AbyssSeason sheet of Abyss.bytes
type AbyssSeasonDef struct {
	ID              uint32
	StartTime       string
	EndTime         string
	SeasonStage     uint32
	SeasonAchieve   uint32
	UnlockDungeonID uint32
}

// AbyssStageDef 描述来自 Abyss.bytes AbyssStage sheet 的单个深渊关卡及其四个编队副本 ID
//
// AbyssStageDef describes one stage row from the AbyssStage sheet of Abyss.bytes and its four team dungeon IDs
type AbyssStageDef struct {
	ID         uint32
	DungeonIDs []uint32
}

// FishInfoDef 描述来自 Fishing.bytes FishingInfo sheet 的单个鱼类尺寸与图鉴配置
// MinSize 与 MaxSize 为客户端 float 字段，直接以 float64 保存以免丢失小数精度
//
// FishInfoDef describes one fish row from the FishingInfo sheet of Fishing.bytes, holding size and book data
// MinSize and MaxSize are client float fields and are kept as float64 to preserve fractional precision
type FishInfoDef struct {
	ID                  uint32
	NeedLevel           uint32
	ItemID              uint32
	IsShow              bool
	NewSizeType         int32
	NewFishClassifyType int32
	MinSize             float64
	MaxSize             float64
}

// Tables 保存已加载的静态配置描述集、按需缓存以及核心玩法表的内存索引
// 实例由 LoadProtocolData 从外部协议数据容器构造
//
// Tables holds the loaded config descriptor set, lazy sheet cache, and in-memory indexes for core gameplay tables
// LoadProtocolData builds it from an external protocol data container
type Tables struct {
	files *protoregistry.Files

	// protocolData 非空时表示当前实例由外部协议数据容器构造，LoadSheet 从其中的 JSON 行集取数
	//
	// A non-nil protocolData marks an instance built from an external protocol data container, where LoadSheet serves its JSON row sets
	protocolData *protocoldata.Data

	mu         sync.RWMutex
	sheetCache map[string]map[int32]*dynamicpb.Message

	// localizedNames 按语言标签保存已解析的实体名称，键为实体 ID，值来自对应语言的文本子表
	//
	// localizedNames holds resolved entity names by language tag, keyed by entity ID from the matching text sub-table
	localizedItemNames      map[string]map[uint32]string
	localizedCharacterNames map[string]map[uint32]string
	localizedSceneNames     map[string]map[uint32]string

	// loading 标记 Load 正在预热索引的阶段，只有此阶段的加载失败才计入启动告警
	// 运行期按需查询同一张表失败时不重复输出告警，避免业务请求放大日志噪声
	//
	// loading marks the phase in which Load warms indexes, and only failures in this phase count as startup warnings
	// Runtime on-demand lookups of the same table do not repeat warnings, avoiding noisy logs from business requests
	loading atomic.Bool

	// loadWarnings 统计启动阶段子表解码失败的加载次数
	//
	// loadWarnings counts startup loads in which a sheet fails to decode
	loadWarnings atomic.Int64

	Items                   map[uint32]ItemDef
	GlobalBuffs             map[uint32]GlobalBuffDef
	Characters              map[uint32]CharacterDef
	CharacterOrder          []uint32
	CharacterAchieveRewards map[uint32]CharacterAchieveRewardDef
	AchieveQuests           map[uint32]AchieveQuestDef
	AchieveQuestGroups      map[uint32]AchieveQuestGroupDef
	AchieveRewardPools      map[uint32]uint32
	Weapons                 map[uint32]WeaponDef
	WeaponByItemID          map[uint32]WeaponDef
	Armors                  map[uint32]ArmorDef
	ArmorByItemID           map[uint32]ArmorDef
	Fashions                map[uint32]FashionDef
	FashionByItemID         map[uint32]FashionDef
	Posters                 map[uint32]bool
	Gachas                  map[uint32]GachaDef
	GachaOrder              []uint32
	GachaPoolLinks          map[uint32][]uint32
	GachaRewardPools        map[uint32][]GachaRewardEntry
	Shops                   map[uint32]ShopDef
	ShopOrder               []uint32
	ShopGrids               map[uint32][]ShopGridDef
	ShopPools               map[uint32][]ShopPoolItemDef
	Scenes                  map[uint32]SceneDef
	Heads                   []uint32
	QuickObtaining          map[uint32][]QuickTier

	// 全解锁模式所需的 ID 列表：功能、表情、互动动作、旗标，以及视为已拥有的外观类道具（时装/伞/挂件）
	//
	// ID lists for unlock-all mode: functions, expressions, actions, flags, and cosmetic items treated as owned (fashion/umbrella/pendant)
	UnlockFunctions     []uint32
	ExpressionIDs       []uint32
	ActionIDs           []uint32
	FlagIDs             []uint32
	CosmeticItemIDs     []uint32
	LevelRules          map[uint32][]BreakTier
	AreaMaxLevels       map[uint32]uint32
	GatherRewards       map[uint32]RewardItem
	StoryQuestIDs       map[uint32]uint32
	StoryChapters       []StoryChapterDef
	QuestConditions     map[uint32][]uint32
	Quests              map[uint32]QuestMeta
	Achieves            map[uint32]AchieveCond
	BlessTreeIDs        []uint32
	BlessTrees          map[uint32]BlessTreeDef
	BlessTreeNodes      map[uint32]map[uint32]BlessTreeNodeDef
	BadgeAreas          map[uint32]BadgeAreaDef
	BadgeAreaOrder      []uint32
	BadgeNodes          map[uint32]map[uint32]BadgeNodeDef
	BadgeAchieveItem    map[uint32]uint32
	BadgeUnlockAchieves []uint32
	AbilityLevels       map[uint32]map[uint32]AbilityLevelDef
	MaxPlayerLevel      uint32
	MaxWorldLevel       uint32
	WorldLevelAchieves  []uint32

	// 星云树节点奖励按页与格复合键索引，单条奖励复用 RewardItem
	//
	// Astral Key node rewards are indexed by a composite page and box key, with RewardItem describing each entry
	LaplaceTreeNodes map[LaplaceTreeNode][]RewardItem

	// 角色等级经验表按 GrowthLevelID 与等级两级索引，值来自 Character.Level 的 LevelInfo 子行
	// NeedExp 是升到下一级所需的单级经验，ExpToCoin 是客户端自动选书时换算金币消耗的比例
	//
	// The character level table is indexed by GrowthLevelID and then by level, from the LevelInfo subrows of Character.Level
	// NeedExp is the experience needed to advance one level, and ExpToCoin is the ratio the client uses to budget auto book selection against coins
	CharacterLevels map[uint32]map[uint32]CharacterLevelInfo

	// 角色经验书档位按 nums 下标顺序保存，顺序与单本经验都取自 GlobalConfig 与 Item.Item
	// 下标 i 对应请求 nums[i]，Exp 是该档经验书单本提供的经验
	//
	// Character experience book tiers follow the nums index order, with both order and per-book experience from GlobalConfig and Item.Item
	// Index i corresponds to request nums[i], and Exp is the experience one book of that tier provides
	CharacterExpBooks []CharacterExpBook

	GlobalConfig             map[string]string
	BattlePasses             map[uint32]*BattlePassDef
	TeamModes                map[uint32]*TeamModeDef
	TreasureBoxes            map[uint32]*TreasureBoxDef
	Dungeons                 map[uint32]DungeonDef
	AbyssSeasons             map[uint32]AbyssSeasonDef
	AbyssStages              map[uint32]AbyssStageDef
	FishInfos                map[uint32]FishInfoDef
	Weathers                 []uint32
	SceneConfigs             map[uint32]*SceneConfigEntry
	MiniGames                map[uint32]*MiniGameConfigEntry
	Activities               map[uint32]ActivityDef
	ActivitySigns            map[uint32]ActivitySignDef
	ActivityQuests           map[uint32]ActivityQuestDef
	ActivityQuestRewards     map[uint32][]ActivityQuestProgressRewardDef
	ActivityRegulars         map[uint32]ActivityRegularDef
	ActivityRegularPools     map[uint32][]ActivityRegularAchieveDef
	ActivityTurntables       map[uint32]ActivityTurntableDef
	ActivityTurntablePools   map[uint32][]ActivityTurntablePoolItemDef
	ActivityTurntableRewards map[uint32]ActivityTurntableRewardDef
	ActivityGifts            map[uint32]ActivityGiftDef
	ActivityInvites          map[uint32]ActivityInviteDef
	ActivityInviteQuests     map[uint32][]ActivityInviteQuestDef

	LifeRecipes map[int32]map[uint32]*LifeRecipeDef
	LifeLevels  map[int32]map[uint32]*LifeLevelDef
	LifeSpells  map[int32]map[uint32]*LifeSpellDef
}

// LaplaceTreeNode 定位星云树的一个节点
//
// LaplaceTreeNode identifies one Astral Key node
type LaplaceTreeNode struct {
	Page uint32
	Box  uint32
}

// AbilityLevelDef 描述 Ability.Ability 中单个能力等级的升级消耗与能力效果道具
//
// AbilityLevelDef describes the upgrade cost and effect reward item for one level in Ability.Ability
type AbilityLevelDef struct {
	Level        uint32
	CostItemID   uint32
	CostCount    uint32
	RewardItemID uint32
}

// BadgeAreaDef 描述 MoonStone.StoneAreaData 中的单页星云树区域配置
//
// BadgeAreaDef describes one Astral Key (star tree) area page from MoonStone.StoneAreaData
type BadgeAreaDef struct {
	SceneID       uint32
	ItemID        uint32
	UnlockItemID  uint32
	UnlockID      uint32
	RewardQuestID uint32
}

// BadgeNodeDef 描述 MoonStone.StoneUnlockData 中单个星云树节点的激活消耗与前置成就
//
// BadgeNodeDef describes the activation cost and prerequisite achieves of one Astral Key node from MoonStone.StoneUnlockData
type BadgeNodeDef struct {
	BoxID            uint32
	CostItemID       uint32
	CostCount        uint32
	UnlockAchieveIDs []uint32
}

// BlessTreeNodeDef 描述祈愿树单个节点的解锁消耗与真实奖励
//
// BlessTreeNodeDef describes the unlock cost and reward of one blessing tree node from BlessingTreeInfo
type BlessTreeNodeDef struct {
	BoxID           uint32
	RelateBoxID     uint32
	CostItemID      uint32
	CostCount       uint32
	RewardItemID    uint32
	RewardItemCount uint32
}

// BlessTreeDef 描述 BlessingTree 主表中一棵树的开放窗口、关联配置与可购买根节点
//
// BlessTreeDef describes one tree from the BlessingTree sheet, including its time window, linked config, and purchasable root nodes
type BlessTreeDef struct {
	ID          uint32
	OpeningTime string
	ClosingTime string
	InfoID      uint32
	Icon        uint32
	ShopID      uint32
	NPCID       uint32
	RootBoxIDs  []uint32
}

// StoryChapterDef 描述 Story.StoryChapter 中的单个章节与剧情 ID 列表
//
// StoryChapterDef describes one story chapter and its ordered story IDs from Story.StoryChapter
type StoryChapterDef struct {
	ChapterID uint32
	StoryIDs  []uint32
}

// QuestMeta 描述 Quest.bytes 中的单条任务元数据与同组下一环任务 ID
//
// QuestMeta describes one quest row from Quest.bytes along with the next quest ID in the same QuestGroup
type QuestMeta struct {
	ID            uint32
	QuestGroup    uint32
	NextQuestID   uint32
	NewType       uint32
	IsImmedReward bool
	RewardID      uint32
	Conditions    []uint32
}

// AchieveCond 描述 Achieve.bytes 中的单条条件元数据
//
// AchieveCond describes one achievement/quest condition row from Achieve.bytes
type AchieveCond struct {
	ID         uint32
	CondType   uint32
	Params     []uint32
	CountParam uint32
}

// AchieveQuestGroupInfoEntry 描述 AchieveQuest.AchieveQuestGroup 中子条目引用的成就条件与奖励池
//
// AchieveQuestGroupInfoEntry describes one condition and reward pool reference inside an AchieveQuest.AchieveQuestGroup row
type AchieveQuestGroupInfoEntry struct {
	AchieveConditionID uint32
	GroupID            uint32
	RewardID           uint32
}

// CharacterLevelInfo 描述 Character.Level 中单个等级的经验需求与金币换算比例
// NeedExp 是升到下一级所需的单级经验，ExpToCoin 是每点经验换算的金币消耗比例
//
// CharacterLevelInfo describes the experience requirement and coin ratio of one level row in Character.Level
// NeedExp is the experience needed to advance one level, and ExpToCoin is the coin cost ratio per experience point
type CharacterLevelInfo struct {
	Level    uint32
	NeedExp  uint32
	ExpToCoin float64
}

// CharacterExpBook 描述一档角色经验书：ItemID 是道具编号，Exp 是单本提供的经验
// 档位顺序来自 GlobalConfig 的 CharacterLevelUpNeedItem，单本经验来自 Item.Item 的 RelateID
//
// CharacterExpBook describes one experience book tier: ItemID is the item number and Exp is the experience one book provides
// The tier order comes from CharacterLevelUpNeedItem in GlobalConfig, and the per-book experience comes from RelateID in Item.Item
type CharacterExpBook struct {
	ItemID uint32
	Exp    uint32
}

// AchieveQuestGroupDef 描述 AchieveQuest.AchieveQuestGroup 中的一组成就条目
//
// AchieveQuestGroupDef describes one achievement group row from AchieveQuest.AchieveQuestGroup
type AchieveQuestGroupDef struct {
	ID    uint32
	Infos []AchieveQuestGroupInfoEntry
}

// AchieveQuestDef 描述 AchieveQuest.AchieveQuest 中的分组元数据与整组奖励池
//
// AchieveQuestDef describes one group row from AchieveQuest.AchieveQuest with its group reward pool
type AchieveQuestDef struct {
	ID             uint32
	AchieveGroupID uint32
	RewardID       uint32
}

// Empty 返回初始化完所有映射表但不包含任何条目的空 Tables 实例
//
// Empty returns an initialized Tables instance with empty maps
func Empty() *Tables {
	return &Tables{
		sheetCache:               make(map[string]map[int32]*dynamicpb.Message),
		localizedItemNames:       make(map[string]map[uint32]string),
		localizedCharacterNames:  make(map[string]map[uint32]string),
		localizedSceneNames:      make(map[string]map[uint32]string),
		Items:                    make(map[uint32]ItemDef),
		GlobalBuffs:              make(map[uint32]GlobalBuffDef),
		Characters:               make(map[uint32]CharacterDef),
		CharacterAchieveRewards:  make(map[uint32]CharacterAchieveRewardDef),
		AchieveQuests:            make(map[uint32]AchieveQuestDef),
		AchieveQuestGroups:       make(map[uint32]AchieveQuestGroupDef),
		AchieveRewardPools:       make(map[uint32]uint32),
		Weapons:                  make(map[uint32]WeaponDef),
		WeaponByItemID:           make(map[uint32]WeaponDef),
		Armors:                   make(map[uint32]ArmorDef),
		ArmorByItemID:            make(map[uint32]ArmorDef),
		Fashions:                 make(map[uint32]FashionDef),
		FashionByItemID:          make(map[uint32]FashionDef),
		Posters:                  make(map[uint32]bool),
		Gachas:                   make(map[uint32]GachaDef),
		GachaPoolLinks:           make(map[uint32][]uint32),
		GachaRewardPools:         make(map[uint32][]GachaRewardEntry),
		Shops:                    make(map[uint32]ShopDef),
		ShopGrids:                make(map[uint32][]ShopGridDef),
		ShopPools:                make(map[uint32][]ShopPoolItemDef),
		Scenes:                   make(map[uint32]SceneDef),
		QuickObtaining:           make(map[uint32][]QuickTier),
		LevelRules:               make(map[uint32][]BreakTier),
		AreaMaxLevels:            make(map[uint32]uint32),
		GatherRewards:            make(map[uint32]RewardItem),
		LaplaceTreeNodes:         make(map[LaplaceTreeNode][]RewardItem),
		StoryQuestIDs:            make(map[uint32]uint32),
		QuestConditions:          make(map[uint32][]uint32),
		Quests:                   make(map[uint32]QuestMeta),
		Achieves:                 make(map[uint32]AchieveCond),
		BlessTrees:               make(map[uint32]BlessTreeDef),
		BlessTreeNodes:           make(map[uint32]map[uint32]BlessTreeNodeDef),
		BadgeAreas:               make(map[uint32]BadgeAreaDef),
		BadgeNodes:               make(map[uint32]map[uint32]BadgeNodeDef),
		BadgeAchieveItem:         make(map[uint32]uint32),
		AbilityLevels:            make(map[uint32]map[uint32]AbilityLevelDef),
		CharacterLevels:          make(map[uint32]map[uint32]CharacterLevelInfo),
		GlobalConfig:             make(map[string]string),
		BattlePasses:             make(map[uint32]*BattlePassDef),
		TeamModes:                make(map[uint32]*TeamModeDef),
		TreasureBoxes:            make(map[uint32]*TreasureBoxDef),
		Dungeons:                 make(map[uint32]DungeonDef),
		AbyssSeasons:             make(map[uint32]AbyssSeasonDef),
		AbyssStages:              make(map[uint32]AbyssStageDef),
		FishInfos:                make(map[uint32]FishInfoDef),
		SceneConfigs:             make(map[uint32]*SceneConfigEntry),
		MiniGames:                make(map[uint32]*MiniGameConfigEntry),
		Activities:               make(map[uint32]ActivityDef),
		ActivitySigns:            make(map[uint32]ActivitySignDef),
		ActivityQuests:           make(map[uint32]ActivityQuestDef),
		ActivityQuestRewards:     make(map[uint32][]ActivityQuestProgressRewardDef),
		ActivityRegulars:         make(map[uint32]ActivityRegularDef),
		ActivityRegularPools:     make(map[uint32][]ActivityRegularAchieveDef),
		ActivityTurntables:       make(map[uint32]ActivityTurntableDef),
		ActivityTurntablePools:   make(map[uint32][]ActivityTurntablePoolItemDef),
		ActivityTurntableRewards: make(map[uint32]ActivityTurntableRewardDef),
		ActivityGifts:            make(map[uint32]ActivityGiftDef),
		ActivityInvites:          make(map[uint32]ActivityInviteDef),
		ActivityInviteQuests:     make(map[uint32][]ActivityInviteQuestDef),
		LifeRecipes:              make(map[int32]map[uint32]*LifeRecipeDef),
		LifeLevels:               make(map[int32]map[uint32]*LifeLevelDef),
		LifeSpells:               make(map[int32]map[uint32]*LifeSpellDef),
	}
}

// LoadProtocolData 使用外部协议数据容器构造 Tables 并预热全部静态索引
// 启动流程只调用此函数，描述符与行集都来自外部容器
// 缺少 cfg_descriptors 段或描述符无法解析时返回错误，而不是退化成空索引
//
// LoadProtocolData builds Tables from an external protocol data container and warms every static index
// The startup path calls only this function, and both descriptors and row sets come from the container
// A missing cfg_descriptors section or an unresolvable descriptor set fails instead of degrading to empty indexes
func LoadProtocolData(d *protocoldata.Data) (*Tables, error) {
	t := Empty()
	if d == nil {
		return t, nil
	}
	raw := d.CfgDescriptors()
	if len(raw) == 0 {
		return nil, fmt.Errorf("load protocol data tables: container has no cfg_descriptors section")
	}
	files, err := loadDescriptorFiles(raw)
	if err != nil {
		return nil, fmt.Errorf("load protocol data cfg descriptors: %w", err)
	}
	t.files = files
	t.protocolData = d
	t.warmWithWarnings()
	return t, nil
}

// warmWithWarnings 在启动预热阶段构建全部索引，预热期间的加载失败计入启动告警
//
// warmWithWarnings builds every index during startup warming, where load failures count as startup warnings
func (t *Tables) warmWithWarnings() {
	// 仅在启动预热阶段记录加载告警，按需查询阶段沿用静默降级以避免放大日志噪声
	//
	// Warnings are recorded only during startup warming; on-demand queries keep silent degradation to avoid log noise
	t.loading.Store(true)
	defer t.loading.Store(false)
	t.warm()
}

// warm 按固定顺序从外部协议数据预热全部静态索引
//
// warm pre-indexes every static table from the containerd protocol data in a fixed order
func (t *Tables) warm() {
	t.loadItems()
	t.loadGlobalBuffs()
	t.loadCharacters()
	t.loadCharacterAchieveRewards()
	t.loadWeapons()
	t.loadArmors()
	t.loadFashions()
	t.loadPosters()
	t.loadGachas()
	t.loadShops()
	t.loadScenes()
	t.loadHeads()
	t.loadLocalizedNames()
	t.loadQuickObtaining()
	t.loadUnlockLists()
	t.loadLevelRules()
	t.loadAreas()
	t.buildLaplaceTreeNodes()
	t.loadGlobalConfig()
	// 等级表与经验书档位依赖 Item 索引与 GlobalConfig，放在两者加载之后
	//
	// The level sheet and experience book tiers depend on the Item index and GlobalConfig, so they load after both
	t.loadCharacterLevels()
	t.loadCharacterExpBooks()
	t.loadBattlePasses()
	t.loadTeamModes()
	t.loadTreasureBoxes()
	t.loadDungeons()
	t.loadAbyssTables()
	t.loadFishInfos()
	t.loadWeathers()
	t.loadSceneConfigs()
	t.loadLifeTables()
	t.loadActivityTables()
}

// loadDescriptorFiles 把配置表描述符集编译为文件描述符注册表
// 依赖顺序解析与协议注册表共用 protocoldata.DescriptorFiles，避免两处实现出现差异
//
// loadDescriptorFiles compiles the config descriptor set into a file descriptor registry
// Dependency resolution shares protocoldata.DescriptorFiles with the protocol registry so the two implementations cannot diverge
func loadDescriptorFiles(raw []byte) (*protoregistry.Files, error) {
	return protocoldata.DescriptorFiles(raw)
}

// LoadSheet 按表名与子表名从外部协议数据加载并缓存对应静态表，返回按 ID 索引的动态消息映射
// 启动预热阶段遇到行无法解码的情况会输出告警并计数，数据中没有该子表时静默降级
//
// LoadSheet loads and caches a sheet from the containerd protocol data by excel and sheet name, returning rows indexed by ID
// During startup warming a row that fails to decode emits a warning and increments the counter, while a sheet absent from the data degrades silently
func (t *Tables) LoadSheet(excelName, sheetName string) (map[int32]*dynamicpb.Message, error) {
	if t == nil || t.protocolData == nil {
		return nil, os.ErrNotExist
	}
	return t.loadProtocolDataSheet(excelName, sheetName)
}

// sheetSchema 返回 Excel 顶层消息、子表字段与 datas 列表字段三个描述符
// 表名或子表名不在描述符集中时返回错误，外部协议数据的每一张子表都经过这里解析
//
// sheetSchema returns the excel top message, sheet field, and datas list field descriptors
// A table or sheet absent from the descriptor set fails, and every sheet of an external protocol data container resolves through it
func (t *Tables) sheetSchema(excelName, sheetName string) (all protoreflect.MessageDescriptor, sheet, datas protoreflect.FieldDescriptor, err error) {
	msgName := protoreflect.FullName("protocol.All" + excelName + "Datas")
	desc, err := t.files.FindDescriptorByName(msgName)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("find %s: %w", msgName, err)
	}
	all, ok := desc.(protoreflect.MessageDescriptor)
	if !ok {
		return nil, nil, nil, fmt.Errorf("%s is not a message descriptor", msgName)
	}
	sheet = all.Fields().ByName(protoreflect.Name(sheetName))
	if sheet == nil || sheet.Kind() != protoreflect.MessageKind {
		return nil, nil, nil, fmt.Errorf("sheet %s not found in %s", sheetName, msgName)
	}
	datas = sheet.Message().Fields().ByName("datas")
	if datas == nil || !datas.IsList() {
		return nil, nil, nil, fmt.Errorf("datas list not found in %s.%s", msgName, sheetName)
	}
	return all, sheet, datas, nil
}

// loadProtocolDataSheet 按表名与子表名从外部协议数据返回解码后的行映射
// 行集来自容器 JSON 段，描述符来自容器 cfg 段，数据中没有该子表时返回 os.ErrNotExist
//
// loadProtocolDataSheet returns decoded rows by table and sheet name from the containerd protocol data
// Rows come from the containerd JSON section and descriptors from the containerd cfg section, while a sheet absent from the data returns os.ErrNotExist
func (t *Tables) loadProtocolDataSheet(excelName, sheetName string) (map[int32]*dynamicpb.Message, error) {
	cacheKey := excelName + "." + sheetName
	t.mu.RLock()
	cached, ok := t.sheetCache[cacheKey]
	t.mu.RUnlock()
	if ok {
		return cached, nil
	}

	// 写锁内二次复查并完成解码，使同一张子表的并发首访只解码一次
	// 不同子表之间会短暂串行，但加载阶段本就按序预热，运行期仅首次访问有此开销
	//
	// A second cache check and the decoding happen under the write lock so concurrent first access decodes a sheet once
	// Distinct sheets serialize briefly, but startup warming is already sequential and only the first runtime access pays this cost
	t.mu.Lock()
	defer t.mu.Unlock()
	if cached, ok := t.sheetCache[cacheKey]; ok {
		return cached, nil
	}
	rawRows, ok := t.protocolData.TableRows(cacheKey)
	if !ok {
		return nil, os.ErrNotExist
	}
	_, _, datasFd, err := t.sheetSchema(excelName, sheetName)
	if err != nil {
		t.recordLoadWarning(excelName, sheetName, err)
		return nil, err
	}
	rowMd := datasFd.Message()
	decoded := make(map[int32]*dynamicpb.Message, len(rawRows))
	for _, rawRow := range rawRows {
		row, err := protocoldata.RowToMessage(rawRow, rowMd)
		if err != nil {
			wrapped := fmt.Errorf("decode protocol data %s: %w", cacheKey, err)
			t.recordLoadWarning(excelName, sheetName, wrapped)
			return nil, wrapped
		}
		decoded[getInt32(row, "ID")] = row
	}
	t.sheetCache[cacheKey] = decoded
	return decoded, nil
}

// recordLoadWarning 只在启动预热阶段输出并统计一次子表加载失败
// 运行期按需查询失败不重复告警，避免业务请求放大日志噪声
//
// recordLoadWarning emits and counts a sheet load failure only during startup warming
// Runtime on-demand failures stay silent so business requests cannot amplify log noise
func (t *Tables) recordLoadWarning(excelName, sheetName string, err error) {
	if t == nil || !t.loading.Load() {
		return
	}
	t.loadWarnings.Add(1)
	log.Printf("[gamedata] warn: load protocol data %s.%s failed: %v", excelName, sheetName, err)
}

// LoadWarnings 返回启动预热阶段统计的加载告警条数
// 返回值只统计子表存在但行无法解码等非缺失类错误，数据中没有该子表属于可选表正常降级
//
// LoadWarnings returns the number of warnings counted while warming indexes at startup
// It only counts non-missing errors such as a present sheet whose rows fail to decode, since an absent sheet is an expected degradation for optional tables
func (t *Tables) LoadWarnings() int64 {
	if t == nil {
		return 0
	}
	return t.loadWarnings.Load()
}

func (t *Tables) loadItems() {
	rows, err := t.LoadSheet("Item", "Item")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		t.Items[uint32(id)] = ItemDef{
			ID:         uint32(id),
			TextID:     uint32(getInt32(row, "TextID")),
			RelateID:   uint32(getInt32(row, "RelateID")),
			Quality:    uint32(getInt32(row, "Quality")),
			StackCount: uint32(getInt32(row, "StackCount")),
			BagItemTag: getInt32(row, "NewBagItemTag"),
			UITag:      getInt32(row, "NewUITag"),
		}
	}
}

// loadGlobalBuffs 预热 GlobalBuff.GlobalBuff，供跨性别药水按 define type 查找真实 Buff 编号
// 容器缺少该表时保持空索引，不影响其他静态表使用
//
// loadGlobalBuffs warms GlobalBuff.GlobalBuff so cross-gender phials can resolve real buff IDs by define type
// A container without this sheet keeps an empty index and does not affect other static tables
func (t *Tables) loadGlobalBuffs() {
	rows, err := t.LoadSheet("GlobalBuff", "GlobalBuff")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := GlobalBuffDef{
			ID:         uint32(id),
			NameID:     uint32(getInt32(row, "NameID")),
			IconID:     uint32(getInt32(row, "IconID")),
			DefineType: getInt32(row, "NewGlobalBuffDefineType"),
		}
		t.GlobalBuffs[def.ID] = def
	}
}

func (t *Tables) loadCharacters() {
	rows, err := t.LoadSheet("Character", "Character")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := CharacterDef{
			ID:                 uint32(id),
			ItemID:             uint32(getInt32(row, "ItemID")),
			RuleID:             uint32(getInt32(row, "RuleID")),
			GrowthLevelID:      uint32(getInt32(row, "GrowthLevelID")),
			HatID:              uint32(getInt32(row, "HatID")),
			HairID:             uint32(getInt32(row, "HairID")),
			ClothID:            uint32(getInt32(row, "ClothID")),
			OrnID:              uint32(getInt32(row, "OrnID")),
			DefaultWeaponID:    uint32(getInt32(row, "DefaultWeaponID")),
			SpellIDs:           getUint32List(row, "SpellIDs"),
			SexType:            getInt32(row, "NewSexType"),
			IsShow:             getBool(row, "IsShow"),
			CharacterAchieveID: uint32(getInt32(row, "CharacterAchieveID")),
			AchieveRewardID:    uint32(getInt32(row, "AchieveRewardID")),
		}
		t.Characters[def.ID] = def
		t.CharacterOrder = append(t.CharacterOrder, def.ID)
	}
	sort.Slice(t.CharacterOrder, func(i, j int) bool { return t.CharacterOrder[i] < t.CharacterOrder[j] })
}

func (t *Tables) loadCharacterAchieveRewards() {
	rows, err := t.LoadSheet("Character", "CharacterAchieveReward")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := CharacterAchieveRewardDef{ID: uint32(id)}
		for _, sub := range t.listField(row, "AchieveRewardInfo") {
			def.Items = append(def.Items, CharacterAchieveRewardEntry{
				Num:                uint32(getInt32(sub, "Num")),
				UIIndex:            uint32(getInt32(sub, "UIIndex")),
				UnlockItemID:       uint32(getInt32(sub, "UnlockItemID")),
				UnlockItemCount:    uint32(getInt32(sub, "UnlockItemCount")),
				RewardItemID:       uint32(getInt32(sub, "RewardItemID")),
				RewardItemCount:    uint32(getInt32(sub, "RewardItemCount")),
				NewRewardPriceType: uint32(getInt32(sub, "NewRewardPriceType")),
			})
		}
		t.CharacterAchieveRewards[def.ID] = def
	}
}

func (t *Tables) loadWeapons() {
	rows, err := t.LoadSheet("Weapon", "Weapon")
	if err != nil {
		return
	}
	// 多把武器可能指向同一个 ItemID，按 ID 升序遍历使重复键的覆盖结果与 map 迭代顺序无关
	//
	// Multiple weapons may point at one ItemID, so iterating in ascending ID order keeps which entry wins independent of map iteration
	for _, id := range sortedSheetIDs(rows) {
		row := rows[id]
		if id <= 0 {
			continue
		}
		def := WeaponDef{
			ID:         uint32(id),
			ItemID:     uint32(getInt32(row, "ItemID")),
			Durability: uint32(getInt32(row, "Durability")),
			SystemType: getInt32(row, "NewWeaponSystemType"),
			WeaponType: getInt32(row, "NewWeaponType"),
		}
		t.Weapons[def.ID] = def
		if def.ItemID != 0 {
			t.WeaponByItemID[def.ItemID] = def
		}
	}
}

func (t *Tables) loadArmors() {
	rows, err := t.LoadSheet("Armor", "Armor")
	if err != nil {
		return
	}
	// 多件防具可能指向同一个 ItemID，按 ID 升序遍历使重复键的覆盖结果稳定
	//
	// Multiple armors may point at one ItemID, so iterating in ascending ID order keeps the overwrite result stable
	for _, id := range sortedSheetIDs(rows) {
		row := rows[id]
		if id <= 0 {
			continue
		}
		def := ArmorDef{
			ID:         uint32(id),
			ItemID:     uint32(getInt32(row, "ItemID")),
			SystemType: getInt32(row, "NewWeaponSystemType"),
			EquipType:  getInt32(row, "NewEquipType"),
		}
		t.Armors[def.ID] = def
		if def.ItemID != 0 {
			t.ArmorByItemID[def.ItemID] = def
		}
	}
}

func (t *Tables) loadFashions() {
	rows, err := t.LoadSheet("Fashion", "FashionInfo")
	if err != nil {
		return
	}
	// 时装条目可能共享 ItemID，按 ID 升序遍历使重复键的覆盖结果稳定
	//
	// Fashion rows may share an ItemID, so iterating in ascending ID order keeps the overwrite result stable
	for _, id := range sortedSheetIDs(rows) {
		row := rows[id]
		if id <= 0 {
			continue
		}
		def := FashionDef{
			ID:              uint32(id),
			ItemID:          uint32(getInt32(row, "ItemID")),
			OnlyCharacterID: uint32(getInt32(row, "OnlyCharacterID")),
			SexType:         getInt32(row, "NewSexType"),
			FashionType:     getInt32(row, "NewFashionType"),
		}
		t.Fashions[def.ID] = def
		if def.ItemID != 0 {
			t.FashionByItemID[def.ItemID] = def
		}
	}
}

func (t *Tables) loadPosters() {
	rows, err := t.LoadSheet("Poster", "Poster")
	if err != nil {
		return
	}
	for id := range rows {
		if id > 0 {
			t.Posters[uint32(id)] = true
		}
	}
}

func (t *Tables) loadGachas() {
	if rows, err := t.LoadSheet("Gacha", "Info"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			def := GachaDef{
				ID:                 uint32(id),
				Index:              uint32(getInt32(row, "Index")),
				OpeningTime:        getString(row, "OpeningTime"),
				ClosingTime:        getString(row, "ClosingTime"),
				IsFree:             getBool(row, "IsFree"),
				Method1ID:          uint32(getInt32(row, "Method1ID")),
				ConsumeItem1ID:     uint32(getInt32(row, "ConsumeItem1ID")),
				Method1Count:       uint32(getInt32(row, "Method1Count")),
				ConsumeItem1Num:    uint32(getInt32(row, "ConsumeItem1Num")),
				ConsumeItem2ID:     uint32(getInt32(row, "ConsumeItem2ID")),
				Method2Count:       uint32(getInt32(row, "Method2Count")),
				ConsumeItem2Num:    uint32(getInt32(row, "ConsumeItem2Num")),
				MaxTimes:           uint32(getInt32(row, "MaxTimes")),
				CharacterID1:       uint32(getInt32(row, "CharacterID1")),
				CharacterID2:       uint32(getInt32(row, "CharacterID2")),
				CharacterID3:       uint32(getInt32(row, "CharacterID3")),
				OptionalNum:        uint32(getInt32(row, "OptionalNum")),
				OptionalPoolID:     uint32(getInt32(row, "OptionalPoolID")),
				BigGuaranteePoolID: uint32(getInt32(row, "BigGuaranteePoolID")),
				UIGachaType:        getInt32(row, "NewUIGachaType"),
			}
			t.Gachas[def.ID] = def
			t.GachaOrder = append(t.GachaOrder, def.ID)
		}
		sort.Slice(t.GachaOrder, func(i, j int) bool { return t.GachaOrder[i] < t.GachaOrder[j] })
	}

	if rows, err := t.LoadSheet("Gacha", "Pool"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			itemsF := row.Descriptor().Fields().ByName("Items")
			if itemsF == nil || !itemsF.IsList() {
				continue
			}
			list := row.Get(itemsF).List()
			var pools []uint32
			for i := 0; i < list.Len(); i++ {
				sub, ok := list.Get(i).Message().(*dynamicpb.Message)
				if !ok {
					continue
				}
				if pid := getInt32(sub, "FreeGachaPoolID"); pid > 0 {
					pools = append(pools, uint32(pid))
				}
			}
			t.GachaPoolLinks[uint32(id)] = pools
		}
	}

	if rows, err := t.LoadSheet("Gacha", "RewardPool"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			itemsF := row.Descriptor().Fields().ByName("Items")
			if itemsF == nil || !itemsF.IsList() {
				continue
			}
			list := row.Get(itemsF).List()
			entries := make([]GachaRewardEntry, 0, list.Len())
			for i := 0; i < list.Len(); i++ {
				sub, ok := list.Get(i).Message().(*dynamicpb.Message)
				if !ok {
					continue
				}
				itemID := getInt32(sub, "ItemID")
				if itemID <= 0 {
					continue
				}
				entries = append(entries, GachaRewardEntry{
					ItemID:     uint32(itemID),
					IsOptional: getBool(sub, "IsOptional"),
				})
			}
			t.GachaRewardPools[uint32(id)] = entries
		}
	}
}

func (t *Tables) loadShops() {
	if rows, err := t.LoadSheet("Shop", "Info"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			def := ShopDef{
				ID:       uint32(id),
				GridID:   uint32(getInt32(row, "GridID")),
				ShopType: getInt32(row, "NewShopType"),
			}
			t.Shops[def.ID] = def
			t.ShopOrder = append(t.ShopOrder, def.ID)
		}
		sort.Slice(t.ShopOrder, func(i, j int) bool { return t.ShopOrder[i] < t.ShopOrder[j] })
	}

	if rows, err := t.LoadSheet("Shop", "Grid"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			itemsF := row.Descriptor().Fields().ByName("Items")
			if itemsF == nil || !itemsF.IsList() {
				continue
			}
			list := row.Get(itemsF).List()
			grids := make([]ShopGridDef, 0, list.Len())
			for i := 0; i < list.Len(); i++ {
				sub, ok := list.Get(i).Message().(*dynamicpb.Message)
				if !ok {
					continue
				}
				grid := ShopGridDef{
					GridID:           uint32(getInt32(sub, "GridID")),
					Index:            uint32(getInt32(sub, "Index")),
					FirstBuyShopPool: uint32(getInt32(sub, "FirstBuyShopPoolID")),
					ShopPoolID:       uint32(getInt32(sub, "ShopPoolID")),
					BuyMaxCount:      getInt32(sub, "BuyMaxCount"),
					RefreshType:      getInt32(sub, "NewShopRefreshType"),
					GoodsID:          getString(sub, "GoodsID"),
					IsGift:           getBool(sub, "IsGift"),
				}
				// 愿望单价格与递增 ID 位于商品池首个货币条目，折扣为浮点比例并按 100 倍定点化
				//
				// Wishlist pricing and increasing ID live in the first currency entry of the shop pool, and the float discount is scaled by 100
				wp, wd, inc := t.shopPoolWishlist(grid.ShopPoolID)
				grid.WishlistPrice = wp
				grid.WishlistDiscount = uint32(math.Round(wd * 100))
				grid.IncreasingID = inc
				grids = append(grids, grid)
			}
			t.ShopGrids[uint32(id)] = grids
		}
	}

	if rows, err := t.LoadSheet("Shop", "Pool"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			itemsF := row.Descriptor().Fields().ByName("Items")
			if itemsF == nil || !itemsF.IsList() {
				continue
			}
			list := row.Get(itemsF).List()
			poolItems := make([]ShopPoolItemDef, 0, list.Len())
			for i := 0; i < list.Len(); i++ {
				sub, ok := list.Get(i).Message().(*dynamicpb.Message)
				if !ok {
					continue
				}
				entry := ShopPoolItemDef{
					ItemID:     uint32(getInt32(sub, "ItemID")),
					ItemNum:    uint32(getInt32(sub, "ItemNum")),
					Index:      uint32(getInt32(sub, "Index")),
					AddItemID:  uint32(getInt32(sub, "AddItemID")),
					AddItemNum: uint32(getInt32(sub, "AddItemNum")),
				}
				if curF := sub.Descriptor().Fields().ByName("ShopCurrencyItem"); curF != nil && curF.IsList() {
					curList := sub.Get(curF).List()
					if curList.Len() > 0 {
						if curMsg, ok := curList.Get(0).Message().(*dynamicpb.Message); ok {
							entry.CurrencyID = uint32(getInt32(curMsg, "CurrencyID"))
							entry.Price = uint32(getInt32(curMsg, "Price"))
						}
					}
				}
				poolItems = append(poolItems, entry)
			}
			t.ShopPools[uint32(id)] = poolItems
		}
	}
}

// shopPoolWishlist 从商品池首个条目的首个货币配置读取愿望单价格、折扣比例与递增价格 ID
// 商品池不存在或字段缺失时返回零值
//
// shopPoolWishlist reads wishlist price, discount ratio and increasing price ID from the first currency entry of the first item in a shop pool
// It returns zero values when the pool or fields are missing
func (t *Tables) shopPoolWishlist(poolID uint32) (price uint32, discount float64, increasingID uint32) {
	if poolID == 0 {
		return 0, 0, 0
	}
	rows, err := t.LoadSheet("Shop", "Pool")
	if err != nil {
		return 0, 0, 0
	}
	row, ok := rows[int32(poolID)]
	if !ok {
		return 0, 0, 0
	}
	items := t.listField(row, "Items")
	if len(items) == 0 {
		return 0, 0, 0
	}
	currencies := t.listField(items[0], "ShopCurrencyItem")
	if len(currencies) == 0 {
		return 0, 0, 0
	}
	cur := currencies[0]
	return uint32(getInt32(cur, "WishlistPrice")), getFloat(cur, "WishlistDiscount"), uint32(getInt32(cur, "IncreasingID"))
}

func (t *Tables) loadScenes() {
	rows, err := t.LoadSheet("Scene", "Scene")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		t.Scenes[uint32(id)] = SceneDef{
			ID:        uint32(id),
			TextID:    uint32(getInt32(row, "TextID")),
			SceneName: getString(row, "SceneName"),
			AreaID:    uint32(getInt32(row, "AreaID")),
			SceneType: getInt32(row, "NewSceneType"),
		}
	}
}

// GlobalInt 返回全局配置项的第一个整数值，键不存在或首个值无法解析时返回 def
//
// GlobalInt returns the first integer value of a global config key, or def when the key is missing or its first value is invalid
func (t *Tables) GlobalInt(key string, def int64) int64 {
	parts := globalValueParts(t.GlobalConfig[key])
	if len(parts) == 0 {
		return def
	}
	v, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return def
	}
	return v
}

// GlobalInts 返回全局配置项中以冒号或逗号分隔的全部整数值，无法解析的片段会被忽略
//
// GlobalInts returns all integer values in a global config key separated by colon or comma, ignoring unparsable parts
func (t *Tables) GlobalInts(key string) []int64 {
	parts := globalValueParts(t.GlobalConfig[key])
	out := make([]int64, 0, len(parts))
	for _, part := range parts {
		if v, err := strconv.ParseInt(part, 10, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func globalValueParts(value string) []string {
	if value == "" {
		return nil
	}
	return strings.FieldsFunc(value, func(r rune) bool { return r == ':' || r == ',' })
}

func (t *Tables) loadGlobalConfig() {
	rows, err := t.LoadSheet("GlobalConfig", "Config")
	if err != nil {
		return
	}
	// 同一个 Key 出现多行时按 ID 升序覆盖，使全局配置取值与 map 迭代顺序无关
	//
	// When one Key appears in several rows, ascending ID order decides the value so the result does not depend on map iteration
	for _, id := range sortedSheetIDs(rows) {
		row := rows[id]
		key := getString(row, "Key")
		if key == "" {
			continue
		}
		t.GlobalConfig[key] = strings.Join(getStringList(row, "Values"), ",")
	}
}

func (t *Tables) loadBattlePasses() {
	rows, err := t.LoadSheet("BattlePass", "BattlePass")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def := &BattlePassDef{
			ID:            uint32(id),
			ShopID:        uint32(getInt32(row, "ShopID")),
			MaxExp:        uint32(getInt32(row, "MaxExp")),
			DayQuestID:    uint32(getInt32(row, "DayQuestID")),
			WeekQuestID:   uint32(getInt32(row, "WeekQuestID")),
			SeasonQuestID: uint32(getInt32(row, "SeasonQuestID")),
		}
		for _, levelRow := range t.listField(row, "BattlePassLevelUps") {
			level := BattlePassLevelDef{
				Level: uint32(getInt32(levelRow, "Level")),
				Exp:   uint32(getInt32(levelRow, "Exp")),
			}
			for _, reward := range t.listField(levelRow, "BattlePassReward") {
				if itemID := getInt32(reward, "ItemID"); itemID > 0 {
					count := getInt32(reward, "ItemNum")
					if count <= 0 {
						count = 1
					}
					level.Rewards = append(level.Rewards, ItemAmount{ItemID: uint32(itemID), Count: uint32(count)})
				}
			}
			def.Levels = append(def.Levels, level)
		}
		t.BattlePasses[def.ID] = def
	}
}

// FindTeamMode 按模式 ID 与子模式 ID 查找组队玩法配置
// 任一 ID 为 0 时表示该维度不参与匹配，匹配不到时返回 nil 与 false
//
// FindTeamMode looks up a team gameplay mode by mode ID and submode ID
// A zero ID means that dimension is ignored, and it returns nil and false when no mode matches
func (t *Tables) FindTeamMode(modeID, subModeID uint32) (*TeamModeDef, bool) {
	if subModeID != 0 {
		if def, ok := t.TeamModes[subModeID]; ok && (modeID == 0 || def.ModeID == modeID) {
			return def, true
		}
	}
	if modeID != 0 {
		if def, ok := t.TeamModes[modeID]; ok {
			return def, true
		}
	}
	return nil, false
}

func (t *Tables) loadTeamModes() {
	rows, err := t.LoadSheet("TeamGameplay", "Mode")
	if err != nil {
		return
	}
	// 子模式 ID 可能与另一行的子模式重复，按 ID 升序遍历使重复键的覆盖结果稳定
	//
	// A submode ID may repeat in another row, so iterating in ascending ID order keeps the overwrite result stable
	for _, id := range sortedSheetIDs(rows) {
		row := rows[id]
		if id <= 0 {
			continue
		}
		modeID := uint32(id)
		for _, sub := range t.listField(row, "ModeItems") {
			playMode := getInt32(sub, "NewPlayMode")
			gameplayID := uint32(playMode)
			if playMode == 0 {
				gameplayID = uint32(getInt32(sub, "SubModeId"))
			}
			def := &TeamModeDef{
				ModeID:     modeID,
				SubModeID:  uint32(getInt32(sub, "SubModeId")),
				PlayMode:   getInt32(sub, "NewPlayMode"),
				GameplayID: gameplayID,
				PlayerMin:  uint32(getInt32(sub, "PlayerMin")),
				PlayerMax:  uint32(getInt32(sub, "PlayerMax")),
			}
			if def.SubModeID != 0 {
				t.TeamModes[def.SubModeID] = def
			}
			if _, ok := t.TeamModes[modeID]; !ok {
				t.TeamModes[modeID] = def
			}
		}
	}
}

func (t *Tables) loadTreasureBoxes() {
	rows, err := t.LoadSheet("TreasureBox", "TreasureBox")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		poolID := uint32(getInt32(row, "RelateID"))
		t.TreasureBoxes[uint32(id)] = &TreasureBoxDef{
			ID:           uint32(id),
			RelateID:     poolID,
			RewardPoolID: poolID,
			BoxType:      getInt32(row, "NewTreasureBoxType"),
			RewardType:   getInt32(row, "NewTreasureBoxRewardType"),
			ShowType:     getInt32(row, "NewTreasureBoxRewardShowType"),
		}
	}
}

func (t *Tables) loadWeathers() {
	rows, err := t.LoadSheet("Weather", "Weather")
	if err != nil {
		return
	}
	for id := range rows {
		if id > 0 {
			t.Weathers = append(t.Weathers, uint32(id))
		}
	}
	sort.Slice(t.Weathers, func(i, j int) bool { return t.Weathers[i] < t.Weathers[j] })
}

// loadDungeons 从 Dungeon.bytes 的 Dungeon sheet 预热副本索引
//
// loadDungeons warms the dungeon index from the Dungeon sheet of Dungeon.bytes
func (t *Tables) loadDungeons() {
	rows, err := t.LoadSheet("Dungeon", "Dungeon")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		t.Dungeons[uint32(id)] = DungeonDef{
			ID:                         uint32(id),
			DungeonID:                  uint32(getInt32(row, "DungeonID")),
			SceneID:                    uint32(getInt32(row, "SceneID")),
			NeedPlayerLevel:            uint32(getInt32(row, "NeedPlayerLevel")),
			RecommendLv:                uint32(getInt32(row, "RecommendLv")),
			RewardID:                   uint32(getInt32(row, "RewardID")),
			ItemID:                     uint32(getInt32(row, "ItemID")),
			ItemNum:                    uint32(getInt32(row, "ItemNum")),
			NewConsumptionMode:         getInt32(row, "NewConsumptionMode"),
			NewTreasureBoxRewardType:   getInt32(row, "NewTreasureBoxRewardType"),
			IsCanSweep:                 getBool(row, "IsCanSweep"),
			ShowRewardID:               uint32(getInt32(row, "ShowRewardID")),
			NewMissionType:             getInt32(row, "NewMissionType"),
		}
	}
}

// loadAbyssTables 从 Abyss.bytes 的 AbyssSeason 与 AbyssStage sheet 预热深渊赛季与关卡索引
// 关卡的四个编队副本 ID 来自 AbyssStageGroupInfo 子消息的 DungeonID 字段
//
// loadAbyssTables warms the Abyss season and stage indexes from the AbyssSeason and AbyssStage sheets of Abyss.bytes
// The stage's four team dungeon IDs come from the DungeonID field of the AbyssStageGroupInfo sub-messages
func (t *Tables) loadAbyssTables() {
	if rows, err := t.LoadSheet("Abyss", "AbyssSeason"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			t.AbyssSeasons[uint32(id)] = AbyssSeasonDef{
				ID:              uint32(id),
				StartTime:       getString(row, "StartTime"),
				EndTime:         getString(row, "EndTime"),
				SeasonStage:     uint32(getInt32(row, "SeasonStage")),
				SeasonAchieve:   uint32(getInt32(row, "SeasonAchieve")),
				UnlockDungeonID: uint32(getInt32(row, "UnlockDungeonID")),
			}
		}
	}
	if rows, err := t.LoadSheet("Abyss", "AbyssStage"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			def := AbyssStageDef{ID: uint32(id)}
			for _, sub := range t.listField(row, "AbyssStageGroupInfo") {
				if dungeonID := getInt32(sub, "DungeonID"); dungeonID > 0 {
					def.DungeonIDs = append(def.DungeonIDs, uint32(dungeonID))
				}
			}
			t.AbyssStages[uint32(id)] = def
		}
	}
}

// loadFishInfos 从 Fishing.bytes 的 FishingInfo sheet 预热鱼类尺寸索引
// 尺寸字段 MinSize 与 MaxSize 是 float，直接读取浮点值
//
// loadFishInfos warms the fish size index from the FishingInfo sheet of Fishing.bytes
// The MinSize and MaxSize fields are floats and are read as floating-point values
func (t *Tables) loadFishInfos() {
	rows, err := t.LoadSheet("Fishing", "FishingInfo")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		t.FishInfos[uint32(id)] = FishInfoDef{
			ID:                  uint32(id),
			NeedLevel:           uint32(getInt32(row, "NeedLevel")),
			ItemID:              uint32(getInt32(row, "ItemID")),
			IsShow:              getBool(row, "IsShow"),
			NewSizeType:         getInt32(row, "NewSizeType"),
			NewFishClassifyType: getInt32(row, "NewFishClassifyType"),
			MinSize:             getFloat(row, "MinSize"),
			MaxSize:             getFloat(row, "MaxSize"),
		}
	}
}

// FindDungeon 按副本 ID 返回 Dungeon.bytes 中的静态配置
//
// FindDungeon returns the dungeon config keyed by ID from Dungeon.bytes
func (t *Tables) FindDungeon(id uint32) (DungeonDef, bool) {
	if t == nil {
		return DungeonDef{}, false
	}
	def, ok := t.Dungeons[id]
	return def, ok
}

// FindAbyssSeason 按赛季 ID 返回 Abyss.bytes 中的赛季配置
//
// FindAbyssSeason returns the Abyss season config keyed by ID from Abyss.bytes
func (t *Tables) FindAbyssSeason(id uint32) (AbyssSeasonDef, bool) {
	if t == nil {
		return AbyssSeasonDef{}, false
	}
	def, ok := t.AbyssSeasons[id]
	return def, ok
}

// FindAbyssStage 按关卡 ID 返回 Abyss.bytes 中的关卡配置与编队副本 ID
//
// FindAbyssStage returns the Abyss stage config and team dungeon IDs keyed by ID from Abyss.bytes
func (t *Tables) FindAbyssStage(id uint32) (AbyssStageDef, bool) {
	if t == nil {
		return AbyssStageDef{}, false
	}
	def, ok := t.AbyssStages[id]
	return def, ok
}

// FindFishInfo 按鱼类 ID 返回 Fishing.bytes FishingInfo 中的尺寸配置
//
// FindFishInfo returns the fish size config keyed by ID from the FishingInfo sheet of Fishing.bytes
func (t *Tables) FindFishInfo(id uint32) (FishInfoDef, bool) {
	if t == nil {
		return FishInfoDef{}, false
	}
	def, ok := t.FishInfos[id]
	return def, ok
}

// FindCharacterAchieveReward 按角色纪念章奖励 ID 返回配置
//
// FindCharacterAchieveReward returns the character badge reward config keyed by ID
func (t *Tables) FindCharacterAchieveReward(id uint32) (CharacterAchieveRewardDef, bool) {
	if t == nil {
		return CharacterAchieveRewardDef{}, false
	}
	def, ok := t.CharacterAchieveRewards[id]
	return def, ok
}

// FindByNum 按 Num 返回纪念章奖励条目
//
// FindByNum returns the badge reward entry keyed by Num
func (d CharacterAchieveRewardDef) FindByNum(num uint32) (CharacterAchieveRewardEntry, bool) {
	for _, item := range d.Items {
		if item.Num == num {
			return item, true
		}
	}
	return CharacterAchieveRewardEntry{}, false
}

// AchieveGroupRewardPool 返回成就分组的整组奖励池 ID
// 分组编号来自 AchieveQuest.AchieveQuest.AchieveGroupID，与 1755 请求的 groupId 同口径
// 表缺失或奖励池为 0 时返回 false，由调用方决定是否走兜底
//
// AchieveGroupRewardPool returns the group reward pool ID for an achievement group
// The group ID comes from AchieveQuest.AchieveQuest.AchieveGroupID and matches the 1755 groupId
// A missing table or zero pool ID returns false so the caller can decide on a fallback
func (t *Tables) AchieveGroupRewardPool(groupID uint32) (uint32, bool) {
	if t == nil {
		return 0, false
	}
	def, ok := t.AchieveQuests[groupID]
	return def.RewardID, ok && def.RewardID > 0
}

// AchieveRewardPool 返回单条成就条件的奖励池 ID
// 条件编号来自 AchieveQuest.AchieveQuestGroupInfo.AchieveConditionID，与 1759 请求的 achieveId 同口径
// 表缺失或奖励池为 0 时返回 false，由调用方决定是否走兜底
//
// AchieveRewardPool returns the reward pool ID for one achievement condition
// The condition ID comes from AchieveQuest.AchieveQuestGroupInfo.AchieveConditionID and matches the 1759 achieveId
// A missing table or zero pool ID returns false so the caller can decide on a fallback
func (t *Tables) AchieveRewardPool(achieveID uint32) (uint32, bool) {
	if t == nil {
		return 0, false
	}
	poolID, ok := t.AchieveRewardPools[achieveID]
	return poolID, ok && poolID > 0
}

// QuickTier 描述快速获取材料表中某个玩家等级档位的单次产出与体力消耗
//
// QuickTier describes per-sweep output and vitality cost for one player-level tier in the quick obtaining table
type QuickTier struct {
	PlayerLevel uint32
	Num         uint32
	NeedVitalty uint32
}

// QuickRewardNum 按玩家等级选取不高于该等级的最高档位，返回单次产出数量与体力消耗
// 表中不存在该道具时返回 ok=false
//
// QuickRewardNum picks the highest tier not above the player level and returns per-sweep output and vitality cost
// It returns ok=false when the item is absent from the table
func (t *Tables) QuickRewardNum(itemID, playerLevel uint32) (num, vitality uint32, ok bool) {
	tiers := t.QuickObtaining[itemID]
	if len(tiers) == 0 {
		return 0, 0, false
	}
	best := tiers[0]
	for _, tier := range tiers {
		if tier.PlayerLevel <= playerLevel && tier.PlayerLevel >= best.PlayerLevel {
			best = tier
		}
	}
	return best.Num, best.NeedVitalty, true
}

func (t *Tables) loadQuickObtaining() {
	rows, err := t.LoadSheet("QuickObtaining", "QuickObtaining")
	if err != nil {
		return
	}
	for id, row := range rows {
		itemsF := row.Descriptor().Fields().ByName("QuickObtainingItem")
		if id <= 0 || itemsF == nil || !itemsF.IsList() {
			continue
		}
		list := row.Get(itemsF).List()
		for i := 0; i < list.Len(); i++ {
			sub, ok := list.Get(i).Message().(*dynamicpb.Message)
			if !ok {
				continue
			}
			t.QuickObtaining[uint32(id)] = append(t.QuickObtaining[uint32(id)], QuickTier{
				PlayerLevel: uint32(getInt32(sub, "PlayerLevel")),
				Num:         uint32(getInt32(sub, "Num")),
				NeedVitalty: uint32(getInt32(sub, "NeedVitality")),
			})
		}
	}
}

func (t *Tables) sheetIDs(excel, sheet string, keep func(row *dynamicpb.Message) bool) []uint32 {
	rows, err := t.LoadSheet(excel, sheet)
	if err != nil {
		return nil
	}
	ids := make([]uint32, 0, len(rows))
	for id, row := range rows {
		if id <= 0 || (keep != nil && !keep(row)) {
			continue
		}
		ids = append(ids, uint32(id))
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// sortedSheetIDs 返回按 ID 升序排列的子表行 ID
// 按非 ID 字段建立索引的加载函数用它决定重复键的覆盖顺序，使同一份协议数据每次加载得到相同结果
//
// sortedSheetIDs returns sheet row IDs sorted ascending
// Loaders that index rows by another field use it to fix the overwrite order for duplicated keys so repeated loads agree
func sortedSheetIDs(rows map[int32]*dynamicpb.Message) []int32 {
	ids := make([]int32, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (t *Tables) loadUnlockLists() {
	t.UnlockFunctions = t.sheetIDs("PlayerUnlock", "PlayerUnlock", nil)
	t.ExpressionIDs = t.sheetIDs("Expression", "Expression", nil)
	t.ActionIDs = t.sheetIDs("Action", "ActionInfo", nil)
	t.FlagIDs = t.sheetIDs("Flag", "Flag", nil)

	// 时装、伞、挂件以及手机壁纸/手机壳/头像框/徽章均视为已拥有外观道具
	//
	// Fashion, umbrella, pendant, wallpaper, phone case, avatar frame, and badge items are treated as owned cosmetics
	seen := make(map[uint32]bool)
	for _, src := range [][2]string{{"Fashion", "FashionInfo"}, {"Umbrella", "Umbrella"}, {"Pendant", "Pendant"}} {
		for _, id := range t.sheetIDs(src[0], src[1], nil) {
			if !seen[id] {
				seen[id] = true
				t.CosmeticItemIDs = append(t.CosmeticItemIDs, id)
			}
		}
	}
	for id, def := range t.Items {
		switch def.BagItemTag {
		case 33, 39, 42, 44:
			if !seen[id] {
				seen[id] = true
				t.CosmeticItemIDs = append(t.CosmeticItemIDs, id)
			}
		}
	}
	sort.Slice(t.CosmeticItemIDs, func(i, j int) bool { return t.CosmeticItemIDs[i] < t.CosmeticItemIDs[j] })

	// 主表与子表分别加载：BlessTreeIDs 必须来自主表，根节点由子表 RelateBoxID 为零的节点推导
	//
	// The main sheet and info sheet load separately: BlessTreeIDs comes from the main sheet, and roots are nodes whose RelateBoxID is zero
	t.BlessTrees = make(map[uint32]BlessTreeDef)
	if rows, err := t.LoadSheet("BlessingTree", "BlessingTree"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			t.BlessTrees[uint32(id)] = BlessTreeDef{
				ID:          uint32(id),
				OpeningTime: getString(row, "OpeningTime"),
				ClosingTime: getString(row, "ClosingTime"),
				InfoID:      uint32(getInt32(row, "BlessingTreeInfoID")),
				Icon:        uint32(getInt32(row, "Icon")),
				ShopID:      uint32(getInt32(row, "ShopID")),
				NPCID:       uint32(getInt32(row, "NPCID")),
			}
		}
	}
	for id := range t.BlessTrees {
		t.BlessTreeIDs = append(t.BlessTreeIDs, id)
	}
	sort.Slice(t.BlessTreeIDs, func(i, j int) bool { return t.BlessTreeIDs[i] < t.BlessTreeIDs[j] })
	if rows, err := t.LoadSheet("BlessingTree", "BlessingTreeInfo"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			defID := uint32(id)
			nodes := make(map[uint32]BlessTreeNodeDef)
			for _, sub := range t.listField(row, "BlessingTreeInfoGroupInfo") {
				boxID := uint32(getInt32(sub, "BoxID"))
				if boxID == 0 {
					continue
				}
				nodes[boxID] = BlessTreeNodeDef{
					BoxID:           boxID,
					RelateBoxID:     uint32(getInt32(sub, "RelateBoxID")),
					CostItemID:      uint32(getInt32(sub, "ItemID")),
					CostCount:       uint32(getInt32(sub, "ItemCount")),
					RewardItemID:    uint32(getInt32(sub, "RewardItemID")),
					RewardItemCount: uint32(getInt32(sub, "RewardItemCount")),
				}
			}
			if len(nodes) > 0 {
				t.BlessTreeNodes[defID] = nodes
			}
		}
	}
	for id, def := range t.BlessTrees {
		roots := make([]uint32, 0, 1)
		for boxID, node := range t.BlessTreeNodes[def.InfoID] {
			if node.RelateBoxID == 0 {
				roots = append(roots, boxID)
			}
		}
		sort.Slice(roots, func(i, j int) bool { return roots[i] < roots[j] })
		def.RootBoxIDs = roots
		t.BlessTrees[id] = def
	}
	t.loadMoonStone()
	t.loadAbilities()
	if rows, err := t.LoadSheet("Gather", "GatherReward"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			for _, sub := range t.listField(row, "GatherRewardGroupInfo") {
				itemID := getInt32(sub, "ItemID")
				cnt := getInt32(sub, "Count")
				if itemID > 0 {
					if cnt <= 0 {
						cnt = 1
					}
					t.GatherRewards[uint32(id)] = RewardItem{ItemID: uint32(itemID), Count: uint32(cnt)}
					break
				}
			}
		}
	}
	if rows, err := t.LoadSheet("Story", "Story"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			if qid := getInt32(row, "QuestID"); qid > 0 {
				t.StoryQuestIDs[uint32(id)] = uint32(qid)
			}
		}
	}
	if rows, err := t.LoadSheet("Story", "StoryChapter"); err == nil {
		for id, row := range rows {
			if id <= 0 {
				continue
			}
			t.StoryChapters = append(t.StoryChapters, StoryChapterDef{
				ChapterID: uint32(id),
				StoryIDs:  getUint32List(row, "StoryList"),
			})
		}
		sort.Slice(t.StoryChapters, func(i, j int) bool { return t.StoryChapters[i].ChapterID < t.StoryChapters[j].ChapterID })
	}
	if qRows, err := t.LoadSheet("Quest", "Quest"); err == nil {
		condGroups, _ := t.LoadSheet("Quest", "ConditionSetGroup")
		byGroup := make(map[uint32][]uint32)
		for id, row := range qRows {
			if id <= 0 {
				continue
			}
			qid := uint32(id)
			var conds []uint32
			cgID := getInt32(row, "ConditionSetGroupID")
			if cgRow, ok := condGroups[cgID]; ok {
				for _, setMsg := range t.listField(cgRow, "QuestConditionSet") {
					conds = append(conds, getUint32List(setMsg, "AchieveConditionID")...)
				}
			}
			if len(conds) > 0 {
				t.QuestConditions[qid] = conds
			}
			qg := uint32(getInt32(row, "QuestGroup"))
			t.Quests[qid] = QuestMeta{
				ID:            qid,
				QuestGroup:    qg,
				NewType:       uint32(getInt32(row, "NewType")),
				IsImmedReward: getBool(row, "IsImmedReward"),
				RewardID:      uint32(getInt32(row, "Reward")),
				Conditions:    conds,
			}
			if qg > 0 {
				byGroup[qg] = append(byGroup[qg], qid)
			}
		}
		for _, ids := range byGroup {
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			for i := 0; i+1 < len(ids); i++ {
				m := t.Quests[ids[i]]
				m.NextQuestID = ids[i+1]
				t.Quests[ids[i]] = m
			}
		}
	}
	if aRows, err := t.LoadSheet("Achieve", "Achieve"); err == nil {
		for id, row := range aRows {
			if id <= 0 {
				continue
			}
			cnt := uint32(getInt32(row, "CountParam"))
			if cnt == 0 {
				cnt = 1
			}
			t.Achieves[uint32(id)] = AchieveCond{
				ID:         uint32(id),
				CondType:   uint32(getInt32(row, "NewAchieveCondition")),
				Params:     getUint32List(row, "Param"),
				CountParam: cnt,
			}
		}
	}
	t.loadAchieveQuests()
	if rows, err := t.LoadSheet("Level", "PlayerLevel"); err == nil {
		for id := range rows {
			if id > 0 && uint32(id) > t.MaxPlayerLevel {
				t.MaxPlayerLevel = uint32(id)
			}
		}
	}
	if rows, err := t.LoadSheet("Level", "WorldLevel"); err == nil {
		seenAch := make(map[uint32]bool)
		for _, row := range rows {
			// 客户端按 Level 字段索引世界等级（0..5），ID 为 1..6；发送超出最大 Level 的值会导致 PlayerModel.get_WorldLevel 空引用
			//
			// Client indexes WorldLevel by the Level field (0..5) while ID is 1..6; sending a value above max Level causes a NullReferenceException in PlayerModel.get_WorldLevel
			if lv := getInt32(row, "Level"); lv > 0 && uint32(lv) > t.MaxWorldLevel {
				t.MaxWorldLevel = uint32(lv)
			}
			for _, sub := range t.listField(row, "WorldLevelInfo") {
				if aid := getInt32(sub, "AchieveID"); aid > 0 && !seenAch[uint32(aid)] {
					seenAch[uint32(aid)] = true
					t.WorldLevelAchieves = append(t.WorldLevelAchieves, uint32(aid))
				}
			}
		}
		sort.Slice(t.WorldLevelAchieves, func(i, j int) bool { return t.WorldLevelAchieves[i] < t.WorldLevelAchieves[j] })
	}
}

// loadAchieveQuests 加载成就分组与单条成就的奖励池引用
// 分组奖励取自 AchieveQuest.AchieveQuest.RewardID，单条奖励取自 AchieveQuestGroupInfo.RewardID
// 奖励池 ID 只做引用登记，实际道具由 PoolRewards 按需展开
//
// loadAchieveQuests loads reward pool references for achievement groups and single entries
// The group reward comes from AchieveQuest.AchieveQuest.RewardID and a single reward from AchieveQuestGroupInfo.RewardID
// Only pool IDs are indexed here, while actual items are expanded on demand by PoolRewards
func (t *Tables) loadAchieveQuests() {
	if rows, err := t.LoadSheet("AchieveQuest", "AchieveQuest"); err == nil {
		for id, row := range rows {
			gid := uint32(getInt32(row, "AchieveGroupID"))
			if gid == 0 {
				gid = uint32(id)
			}
			t.AchieveQuests[gid] = AchieveQuestDef{
				ID:             uint32(id),
				AchieveGroupID: gid,
				RewardID:       uint32(getInt32(row, "RewardID")),
			}
		}
	}
	if rows, err := t.LoadSheet("AchieveQuest", "AchieveQuestGroup"); err == nil {
		for id, row := range rows {
			def := AchieveQuestGroupDef{ID: uint32(id)}
			for _, sub := range t.listField(row, "AchieveQuestGroupInfo") {
				condID := uint32(getInt32(sub, "AchieveConditionID"))
				if condID == 0 {
					continue
				}
				poolID := uint32(getInt32(sub, "RewardID"))
				def.Infos = append(def.Infos, AchieveQuestGroupInfoEntry{
					AchieveConditionID: condID,
					GroupID:            uint32(getInt32(sub, "GroupID")),
					RewardID:           poolID,
				})
				if poolID > 0 {
					t.AchieveRewardPools[condID] = poolID
				}
			}
			t.AchieveQuestGroups[def.ID] = def
		}
	}
}

// RewardItem 描述奖励池展开后的单个道具与数量
//
// RewardItem describes one item and quantity produced by expanding a reward pool
type RewardItem struct {
	ItemID uint32
	Count  uint32
}

func (t *Tables) listField(row *dynamicpb.Message, name protoreflect.Name) []*dynamicpb.Message {
	fd := row.Descriptor().Fields().ByName(name)
	if fd == nil || !fd.IsList() {
		return nil
	}
	list := row.Get(fd).List()
	out := make([]*dynamicpb.Message, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		if m, ok := list.Get(i).Message().(*dynamicpb.Message); ok {
			out = append(out, m)
		}
	}
	return out
}

func (t *Tables) itemPoolItems(id int32) []RewardItem {
	rows, err := t.LoadSheet("Reward", "RewardItemPool")
	if err != nil {
		return nil
	}
	row, ok := rows[id]
	if !ok {
		return nil
	}
	var out []RewardItem
	for _, sub := range t.listField(row, "RewardItemPoolGroup") {
		itemID := getInt32(sub, "ItemID")
		count := getInt32(sub, "ItemMinCount")
		if itemID <= 0 {
			continue
		}
		if count <= 0 {
			count = 1
		}
		out = append(out, RewardItem{ItemID: uint32(itemID), Count: uint32(count)})
	}
	return out
}

// PoolRewards 展开奖励池 ID：先按 RewardPool 两级展开，不存在时当作 RewardItemPool 直接展开
// 数量取配置的最小值，使本地结果可预期；随机池因此只给出确定的保底内容
//
// PoolRewards expands a reward pool ID via the two-level RewardPool first, falling back to RewardItemPool directly
// Counts use the configured minimum so local results are predictable, meaning random pools yield their deterministic baseline
func (t *Tables) PoolRewards(poolID uint32) []RewardItem {
	if rows, err := t.LoadSheet("Reward", "RewardPool"); err == nil {
		if row, ok := rows[int32(poolID)]; ok {
			var out []RewardItem
			for _, sub := range t.listField(row, "RewardPoolGroup") {
				out = append(out, t.itemPoolItems(getInt32(sub, "RewardPoolGroupID"))...)
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return t.itemPoolItems(int32(poolID))
}

// PoolDrawContext 是奖励抽取上下文，世界等级用于 WorldLevelPool 选组，玩家等级用于条目等级带过滤
// Owned 判定玩家是否持有某道具供 NeedItems 门控使用，为空时门控视为未持有
//
// PoolDrawContext carries draw inputs where world level selects the WorldLevelPool group and player level filters entry level bands
// Owned reports whether the player holds an item for the NeedItems gate and nil means nothing is held
type PoolDrawContext struct {
	PlayerLevel uint32
	WorldLevel  uint32
	Owned       func(itemID uint32) bool
	Rand        *rand.Rand
}

// rewardPoolEntry 是 RewardItemPool 单条目的完整抽取视图
//
// rewardPoolEntry is the full draw view of one RewardItemPool entry
type rewardPoolEntry struct {
	ItemID    uint32
	NeedItems []uint32
	ShowItemID uint32
	MinCount  uint32
	MaxCount  uint32
	MinLevel  uint32
	MaxLevel  uint32
}

// itemPoolEntries 读取指定 RewardItemPool 的全部原始条目
//
// itemPoolEntries reads every raw entry of one RewardItemPool
func (t *Tables) itemPoolEntries(id int32) []rewardPoolEntry {
	rows, err := t.LoadSheet("Reward", "RewardItemPool")
	if err != nil {
		return nil
	}
	row, ok := rows[id]
	if !ok {
		return nil
	}
	var out []rewardPoolEntry
	for _, sub := range t.listField(row, "RewardItemPoolGroup") {
		entry := rewardPoolEntry{
			ItemID:    uint32(getInt32(sub, "ItemID")),
			ShowItemID: uint32(getInt32(sub, "ShowItemID")),
			MinCount:  uint32(getInt32(sub, "ItemMinCount")),
			MaxCount:  uint32(getInt32(sub, "ItemMaxCount")),
			MinLevel:  uint32(getInt32(sub, "MinLevelLimit")),
			MaxLevel:  uint32(getInt32(sub, "MaxLevelLimit")),
		}
		if fd := sub.Descriptor().Fields().ByName("NeedItems"); fd != nil && fd.IsList() {
			list := sub.Get(fd).List()
			for i := 0; i < list.Len(); i++ {
				entry.NeedItems = append(entry.NeedItems, uint32(list.Get(i).Int()))
			}
		}
		if entry.ItemID != 0 {
			out = append(out, entry)
		}
	}
	return out
}

// HasItemPool 报告指定编号是否存在 RewardItemPool 行
//
// HasItemPool reports whether a RewardItemPool row exists for the given ID
func (t *Tables) HasItemPool(id uint32) bool {
	rows, err := t.LoadSheet("Reward", "RewardItemPool")
	if err != nil {
		return false
	}
	_, ok := rows[int32(id)]
	return ok
}

// hasRewardPool reports whether a RewardPool row exists for the given ID
func (t *Tables) hasRewardPool(id uint32) bool {
	rows, err := t.LoadSheet("Reward", "RewardPool")
	if err != nil {
		return false
	}
	_, ok := rows[int32(id)]
	return ok
}

// ResolveWorldLevelPool 按玩家世界等级在 WorldLevelPool 中为基号选定实际奖励池
// 精确等级组优先，其次基档零组，仅有一组时回退该组；基号没有 WorldLevelPool 行时返回未命中
//
// ResolveWorldLevelPool selects the effective reward pool for a base ID by player world level
// An exact world-level group wins, then the base zero group, then the sole group when only one exists
func (t *Tables) ResolveWorldLevelPool(baseID uint32, worldLv uint32) (uint32, bool) {
	rows, err := t.LoadSheet("Reward", "WorldLevelPool")
	if err != nil {
		return 0, false
	}
	row, ok := rows[int32(baseID)]
	if !ok {
		return 0, false
	}
	type wlGroup struct {
		worldLv uint32
		poolID  uint32
	}
	var groups []wlGroup
	for _, sub := range t.listField(row, "WorldLevelPoolGroup") {
		groups = append(groups, wlGroup{
			worldLv: uint32(getInt32(sub, "WorldLevel")),
			poolID:  uint32(getInt32(sub, "PoolID")),
		})
	}
	if len(groups) == 0 {
		return 0, false
	}
	if len(groups) == 1 {
		return groups[0].poolID, groups[0].poolID != 0
	}
	for _, g := range groups {
		if g.worldLv == worldLv && g.poolID != 0 {
			return g.poolID, true
		}
	}
	for _, g := range groups {
		if g.worldLv == 0 && g.poolID != 0 {
			return g.poolID, true
		}
	}
	return groups[0].poolID, groups[0].poolID != 0
}

// WlBaseForRelate 按字符串拼接构造宝箱关联编号对应的 WorldLevelPool 基号
// 构造式为前三位拼接数字2再拼接其余位与末尾0，该式已由七组组长行与官服开箱样本交叉验证
//
// WlBaseForRelate builds the WorldLevelPool base ID for a box relate ID by string splicing
// The construction splices the first three digits, the digit 2, the remaining digits, and a trailing zero, verified by seven group-leader rows and official open-box samples
func WlBaseForRelate(relate uint32) uint32 {
	s := strconv.FormatUint(uint64(relate), 10)
	if len(s) < 3 {
		return 0
	}
	base, err := strconv.ParseUint(s[:3]+"2"+s[3:]+"0", 10, 32)
	if err != nil {
		return 0
	}
	return uint32(base)
}

// BoxPoolID 按宝箱配置编号推导实际奖励池编号
// 谜题箱按关联编号直查奖励池，其余箱按关联编号的 WorldLevelPool 基号选组，基号无行时回退关联编号直查；均无可用池时返回未命中
//
// BoxPoolID derives the effective reward pool ID for a treasure box config ID
// Riddle boxes query the pool by relate ID directly, other boxes select through the relate ID world-level base, and a missing base falls back to the relate ID itself
func (t *Tables) BoxPoolID(boxID uint32, worldLv uint32) (uint32, bool) {
	if t == nil {
		return 0, false
	}
	box, ok := t.TreasureBoxes[boxID]
	if !ok || box == nil {
		return 0, false
	}
	relate := box.RelateID
	if relate == 0 {
		relate = boxID
	}
	if box.BoxType == 3 {
		if t.hasRewardPool(relate) || t.HasItemPool(relate) {
			return relate, true
		}
		return 0, false
	}
	if base := WlBaseForRelate(relate); base != 0 {
		if poolID, hit := t.ResolveWorldLevelPool(base, worldLv); hit {
			return poolID, true
		}
	}
	if t.hasRewardPool(relate) || t.HasItemPool(relate) {
		return relate, true
	}
	return 0, false
}

// DrawPoolRewards 按官服两级池语义抽取奖励：组槽位逐个抽取，条目经持有限制与等级带过滤后选一，数量在区间内掷点
// 同道具分段条目按最窄等级带选档，与官服抓包的货币分段恒定出值一致；多道具组均匀抽一条
// 本方法不读玩家背包与等级以外的状态，门控通过上下文 Owned 注入
//
// DrawPoolRewards draws rewards with official two-level pool semantics, rolling each group slot through ownership and level-band filters to one entry with an in-range count
// Same-item banded entries select the narrowest band, matching the constant currency band seen in official captures, while multi-item groups pick uniformly
// Ownership is injected through the context so this method reads no player state beyond the given context
func (t *Tables) DrawPoolRewards(poolID uint32, ctx PoolDrawContext) []RewardItem {
	if t == nil || poolID == 0 {
		return nil
	}
	if eff, ok := t.ResolveWorldLevelPool(poolID, ctx.WorldLevel); ok {
		poolID = eff
	}
	rng := ctx.Rand
	if rng == nil {
		rng = rand.New(rand.NewSource(1))
	}
	var groupIDs []uint32
	if rows, err := t.LoadSheet("Reward", "RewardPool"); err == nil {
		if row, ok := rows[int32(poolID)]; ok {
			for _, sub := range t.listField(row, "RewardPoolGroup") {
				groupIDs = append(groupIDs, uint32(getInt32(sub, "RewardPoolGroupID")))
			}
		}
	}
	if len(groupIDs) == 0 {
		if !t.HasItemPool(poolID) {
			return nil
		}
		groupIDs = []uint32{poolID}
	}
	var out []RewardItem
	for _, gid := range groupIDs {
		entries := t.itemPoolEntries(int32(gid))
		candidates := entries[:0]
		for _, e := range entries {
			needMet := true
			for _, need := range e.NeedItems {
				if ctx.Owned == nil || !ctx.Owned(need) {
					needMet = false
					break
				}
			}
			if !needMet {
				if e.ShowItemID == 0 {
					continue
				}
				e.ItemID = e.ShowItemID
			}
			if !levelBandPasses(e.MinLevel, e.MaxLevel, ctx.PlayerLevel) {
				continue
			}
			candidates = append(candidates, e)
		}
		if len(candidates) == 0 {
			continue
		}
		pick := pickPoolEntry(candidates, rng)
		lo := pick.MinCount
		if lo == 0 {
			lo = 1
		}
		hi := pick.MaxCount
		if hi < lo {
			hi = lo
		}
		count := lo
		if hi > lo {
			count = lo + uint32(rng.Intn(int(hi-lo)+1))
		}
		out = append(out, RewardItem{ItemID: pick.ItemID, Count: count})
	}
	return out
}

// levelBandPasses 报告玩家等级是否落在条目等级带内，零零带视为不限
//
// levelBandPasses reports whether the player level falls inside the entry band, with a zero-zero band meaning unlimited
func levelBandPasses(minLv, maxLv, playerLv uint32) bool {
	if minLv == 0 && maxLv == 0 {
		return true
	}
	if playerLv < minLv {
		return false
	}
	if maxLv != 0 && playerLv > maxLv {
		return false
	}
	return true
}

// pickPoolEntry 在候选条目中选一条：同道具分段取最窄带，其余均匀随机
//
// pickPoolEntry selects one candidate entry where same-item bands take the narrowest band and everything else picks uniformly
func pickPoolEntry(candidates []rewardPoolEntry, rng *rand.Rand) rewardPoolEntry {
	sameItem := true
	for _, e := range candidates[1:] {
		if e.ItemID != candidates[0].ItemID {
			sameItem = false
			break
		}
	}
	if !sameItem {
		return candidates[rng.Intn(len(candidates))]
	}
	best := candidates[0]
	bestWidth := bandWidth(best)
	for _, e := range candidates[1:] {
		if w := bandWidth(e); w < bestWidth || (w == bestWidth && e.MinLevel > best.MinLevel) {
			best = e
			bestWidth = w
		}
	}
	return best
}

// bandWidth 计算等级带宽度，上限为零时视为无穷宽
//
// bandWidth computes the level band width with a zero upper bound treated as unbounded
func bandWidth(e rewardPoolEntry) uint32 {
	if e.MaxLevel == 0 {
		return ^uint32(0)
	}
	if e.MaxLevel <= e.MinLevel {
		return 0
	}
	return e.MaxLevel - e.MinLevel
}

// GiftBagRewards 返回礼包类道具打开后的奖励；先按道具 RelateID 再按道具 ID 查 GiftBag 表
// 未找到礼包配置时返回 ok=false
//
// GiftBagRewards returns the rewards of opening a gift-bag item, looking up GiftBag by the item's RelateID and then its own ID
// It returns ok=false when no gift bag is configured
func (t *Tables) GiftBagRewards(itemID uint32) ([]RewardItem, bool) {
	rows, err := t.LoadSheet("GiftBag", "GiftBag")
	if err != nil {
		return nil, false
	}
	keys := []int32{int32(itemID)}
	if def, ok := t.Items[itemID]; ok && def.RelateID != 0 && def.RelateID != itemID {
		keys = []int32{int32(def.RelateID), int32(itemID)}
	}
	for _, k := range keys {
		row, ok := rows[k]
		if !ok {
			continue
		}
		var out []RewardItem
		for _, sub := range t.listField(row, "GiftBagGroup") {
			out = append(out, t.PoolRewards(uint32(getInt32(sub, "RewardPoolGroupID")))...)
		}
		return out, true
	}
	return nil, false
}

// BreakTier 描述角色突破规则的一个档位：等级到达 TopLevel 时可突破，突破后等级上限为 TopMaxLevel
//
// BreakTier describes one character break tier: breaking is allowed at TopLevel and raises the level cap to TopMaxLevel
type BreakTier struct {
	TopLevel    uint32
	TopMaxLevel uint32
	Needs       []RewardItem
}

// BreakTiers 返回角色的突破档位，按 TopLevel 升序排列
//
// BreakTiers returns the character's break tiers sorted by TopLevel ascending
func (t *Tables) BreakTiers(charID uint32) []BreakTier {
	def, ok := t.Characters[charID]
	if !ok {
		return nil
	}
	return t.LevelRules[def.RuleID]
}

// InitialMaxLevel 返回角色未突破时的等级上限，即最低档位的 TopLevel，无规则时返回 0
//
// InitialMaxLevel returns the unbroken level cap, which is the lowest tier TopLevel, or 0 when no rule exists
func (t *Tables) InitialMaxLevel(charID uint32) uint32 {
	tiers := t.BreakTiers(charID)
	if len(tiers) == 0 {
		return 0
	}
	return tiers[0].TopLevel
}

// CharacterLevelInfo 返回角色在指定等级的经验配置，等级行缺失时返回 false
// 角色的等级表由 Character.Character 的 GrowthLevelID 决定，与客户端 GetCharacterLevelInfo 的取表方式一致
//
// CharacterLevelInfo returns the experience configuration of a character at one level, reporting false when the level row is missing
// A character's level sheet comes from GrowthLevelID in Character.Character, matching how the client GetCharacterLevelInfo picks the sheet
func (t *Tables) CharacterLevelInfo(charID, level uint32) (CharacterLevelInfo, bool) {
	if t == nil || level == 0 {
		return CharacterLevelInfo{}, false
	}
	growthLevelID := t.characterGrowthLevelID(charID)
	if growthLevelID == 0 {
		return CharacterLevelInfo{}, false
	}
	info, ok := t.CharacterLevels[growthLevelID][level]
	return info, ok
}

// CharacterMaxLevel 返回角色等级表中的最高等级，无等级表时返回 0
//
// CharacterMaxLevel returns the highest level in the character's level sheet, or 0 when the sheet is absent
func (t *Tables) CharacterMaxLevel(charID uint32) uint32 {
	if t == nil {
		return 0
	}
	growthLevelID := t.characterGrowthLevelID(charID)
	if growthLevelID == 0 {
		return 0
	}
	var top uint32
	for level := range t.CharacterLevels[growthLevelID] {
		if level > top {
			top = level
		}
	}
	return top
}

// characterGrowthLevelID 返回角色使用的等级表编号，角色行缺失时回退到 1 号表
//
// characterGrowthLevelID returns the level sheet a character uses, falling back to sheet 1 when the character row is absent
func (t *Tables) characterGrowthLevelID(charID uint32) uint32 {
	if def, ok := t.Characters[charID]; ok && def.GrowthLevelID != 0 {
		return def.GrowthLevelID
	}
	// 角色行缺失时按 1 号表兜底，客户端对未知角色也不会取到空表
	//
	// Fall back to sheet 1 when the character row is absent, so an unknown character still resolves a sheet like the client does
	if _, ok := t.CharacterLevels[1]; ok {
		return 1
	}
	return 0
}

func (t *Tables) loadCharacterLevels() {
	rows, err := t.LoadSheet("Character", "Level")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		levels := make(map[uint32]CharacterLevelInfo)
		for _, sub := range t.listField(row, "LevelInfo") {
			level := uint32(getInt32(sub, "Level"))
			if level == 0 {
				continue
			}
			levels[level] = CharacterLevelInfo{
				Level:     level,
				NeedExp:   uint32(getInt32(sub, "NeedExp")),
				ExpToCoin: getFloat(sub, "ExpToCoin"),
			}
		}
		if len(levels) > 0 {
			t.CharacterLevels[uint32(id)] = levels
		}
	}
}

// loadCharacterExpBooks 按 CharacterLevelUpNeedItem 的顺序建立经验书档位索引
// 每档的单本经验取自 Item.Item 的 RelateID，缺少该配置或道具行时跳过该档，保持下标顺序稳定
//
// loadCharacterExpBooks builds the experience book tier index in CharacterLevelUpNeedItem order
// Each tier takes its per-book experience from RelateID in Item.Item, and a tier is skipped when that config or item row is missing while the index order stays stable
func (t *Tables) loadCharacterExpBooks() {
	ids := t.GlobalInts("CharacterLevelUpNeedItem")
	if len(ids) == 0 {
		return
	}
	rows, err := t.LoadSheet("Item", "Item")
	if err != nil {
		return
	}
	books := make([]CharacterExpBook, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			books = append(books, CharacterExpBook{})
			continue
		}
		book := CharacterExpBook{ItemID: uint32(id)}
		if row, ok := rows[int32(id)]; ok {
			if exp := getInt32(row, "RelateID"); exp > 0 {
				book.Exp = uint32(exp)
			}
		}
		books = append(books, book)
	}
	t.CharacterExpBooks = books
}

func (t *Tables) loadLevelRules() {
	rows, err := t.LoadSheet("Character", "LevelRule")
	if err != nil {
		return
	}
	for id, row := range rows {
		var tiers []BreakTier
		for _, sub := range t.listField(row, "LevelRuleInfo") {
			tier := BreakTier{
				TopLevel:    uint32(getInt32(sub, "TopLevel")),
				TopMaxLevel: uint32(getInt32(sub, "TopMaxLevel")),
			}
			for _, need := range t.listField(sub, "RuleNeedItem") {
				if itemID := getInt32(need, "NeedItemID"); itemID > 0 {
					tier.Needs = append(tier.Needs, RewardItem{ItemID: uint32(itemID), Count: uint32(getInt32(need, "NeedItemCount"))})
				}
			}
			tiers = append(tiers, tier)
		}
		sort.Slice(tiers, func(i, j int) bool { return tiers[i].TopLevel < tiers[j].TopLevel })
		t.LevelRules[uint32(id)] = tiers
	}
}

// AreaMaxLevel 返回区域装置的最高等级；未配置时返回 0
//
// AreaMaxLevel returns the highest level of an area device, or 0 when unconfigured
func (t *Tables) AreaMaxLevel(areaID uint32) uint32 {
	return t.AreaMaxLevels[areaID]
}

func (t *Tables) loadAreas() {
	levelRows, err := t.LoadSheet("Area", "AreaLevelData")
	if err != nil {
		return
	}
	maxByLevelID := make(map[uint32]uint32, len(levelRows))
	for _, id := range sortedSheetIDs(levelRows) {
		row := levelRows[id]
		var top uint32
		for _, sub := range t.listField(row, "AreaLevelDataGroup") {
			if lv := uint32(getInt32(sub, "Level")); lv > top {
				top = lv
			}
		}
		maxByLevelID[uint32(id)] = top
	}
	areaRows, err := t.LoadSheet("Area", "AreaData")
	if err != nil {
		return
	}
	// 同一个 AreaID 可能由多行区域数据提供，按 ID 升序遍历使最高等级取值稳定
	//
	// One AreaID may be provided by several rows, so ascending ID order keeps the highest level value stable
	for _, id := range sortedSheetIDs(areaRows) {
		row := areaRows[id]
		for _, sub := range t.listField(row, "AreaDataGroup") {
			areaID := uint32(getInt32(sub, "AreaID"))
			if areaID == 0 {
				continue
			}
			t.AreaMaxLevels[areaID] = maxByLevelID[uint32(getInt32(sub, "AreaLevelID"))]
		}
	}
}

func (t *Tables) loadMoonStone() {
	areaRows, err := t.LoadSheet("MoonStone", "StoneAreaData")
	if err != nil {
		return
	}
	unlockByID := make(map[uint32]uint32)
	questByID := make(map[uint32]uint32)
	// 同一个 SceneID 可能由多行提供，按 ID 升序遍历使区域覆盖结果稳定
	//
	// One SceneID may be provided by several rows, so ascending ID order keeps the area overwrite result stable
	for _, id := range sortedSheetIDs(areaRows) {
		row := areaRows[id]
		sceneID := uint32(getInt32(row, "SceneID"))
		if sceneID == 0 {
			continue
		}
		area := BadgeAreaDef{
			SceneID:       sceneID,
			ItemID:        uint32(getInt32(row, "ItemID")),
			UnlockItemID:  uint32(getInt32(row, "UnlockItemID")),
			UnlockID:      uint32(getInt32(row, "UnlockID")),
			RewardQuestID: uint32(getInt32(row, "RewardQuestID")),
		}
		t.BadgeAreas[sceneID] = area
		t.BadgeAreaOrder = append(t.BadgeAreaOrder, sceneID)
		if area.UnlockID != 0 {
			unlockByID[area.UnlockID] = sceneID
		}
		if area.RewardQuestID != 0 && area.ItemID != 0 {
			questByID[area.RewardQuestID] = area.ItemID
		}
	}
	sort.Slice(t.BadgeAreaOrder, func(i, j int) bool { return t.BadgeAreaOrder[i] < t.BadgeAreaOrder[j] })

	achieveSet := make(map[uint32]struct{})
	if unlockRows, err := t.LoadSheet("MoonStone", "StoneUnlockData"); err == nil {
		for id, row := range unlockRows {
			if id <= 0 {
				continue
			}
			sceneID, ok := unlockByID[uint32(id)]
			if !ok {
				continue
			}
			nodes := make(map[uint32]BadgeNodeDef)
			for _, sub := range t.listField(row, "StoneUnlockDataGroupInfo") {
				boxID := uint32(getInt32(sub, "BoxID"))
				if boxID == 0 {
					continue
				}
				uAchieves := getUint32List(sub, "UnlockAchieveID")
				for _, aid := range uAchieves {
					achieveSet[aid] = struct{}{}
				}
				nodes[boxID] = BadgeNodeDef{
					BoxID:            boxID,
					CostItemID:       uint32(getInt32(sub, "ItemID")),
					CostCount:        uint32(getInt32(sub, "ItemCount")),
					UnlockAchieveIDs: uAchieves,
				}
			}
			if len(nodes) > 0 {
				t.BadgeNodes[sceneID] = nodes
			}
		}
	}
	if questRows, err := t.LoadSheet("MoonStone", "StoneRewardQuestData"); err == nil {
		// 同一个成就条件可能出现在多行奖励任务中，按 ID 升序遍历使奖励道具映射稳定
		//
		// One achievement condition may appear in several reward quest rows, so ascending ID order keeps the item mapping stable
		for _, id := range sortedSheetIDs(questRows) {
			row := questRows[id]
			if id <= 0 {
				continue
			}
			itemID := questByID[uint32(id)]
			for _, sub := range t.listField(row, "StoneRewardQuestDataGroupInfo") {
				aid := uint32(getInt32(sub, "AchieveConditionID"))
				if aid == 0 {
					continue
				}
				achieveSet[aid] = struct{}{}
				if itemID != 0 {
					t.BadgeAchieveItem[aid] = itemID
				}
			}
		}
	}
	for aid := range achieveSet {
		t.BadgeUnlockAchieves = append(t.BadgeUnlockAchieves, aid)
	}
	sort.Slice(t.BadgeUnlockAchieves, func(i, j int) bool { return t.BadgeUnlockAchieves[i] < t.BadgeUnlockAchieves[j] })
}

func (t *Tables) loadAbilities() {
	rows, err := t.LoadSheet("Ability", "Ability")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		aid := uint32(id)
		levels := make(map[uint32]AbilityLevelDef)
		for _, sub := range t.listField(row, "LevelInfo") {
			lv := uint32(getInt32(sub, "Level"))
			if lv == 0 {
				continue
			}
			levels[lv] = AbilityLevelDef{
				Level:        lv,
				CostItemID:   uint32(getInt32(sub, "CostItemID")),
				CostCount:    uint32(getInt32(sub, "CostCount")),
				RewardItemID: uint32(getInt32(sub, "RewardItemID")),
			}
		}
		if len(levels) > 0 {
			t.AbilityLevels[aid] = levels
		}
	}
}

func (t *Tables) loadHeads() {
	rows, err := t.LoadSheet("Head", "Head")
	if err != nil {
		return
	}
	for id := range rows {
		if id > 0 {
			t.Heads = append(t.Heads, uint32(id))
		}
	}
	sort.Slice(t.Heads, func(i, j int) bool { return t.Heads[i] < t.Heads[j] })
}

func (t *Tables) loadLocalizedNames() {
	if t.protocolData == nil {
		return
	}
	texts := t.protocolData.Texts()
	itemNames := textMapFromRows(texts["StringItemText"])
	t.applyLocalizedNames(itemNames, textMapFromRows(texts["StringScene"]))
	t.applyCharacterNames(itemNames)
	t.loadLanguageNames(texts)
}

// applyLocalizedNames 把道具与场景的名称写回条目，优先按 TextID 匹配，缺失时按条目自身 ID 匹配
//
// applyLocalizedNames writes item and scene names back onto the entries, preferring the TextID match and falling back to the entry ID
func (t *Tables) applyLocalizedNames(itemNames, sceneNames map[uint32]string) {
	for id, item := range t.Items {
		if name, ok := itemNames[item.TextID]; ok {
			item.Name = name
			t.Items[id] = item
		} else if name, ok := itemNames[id]; ok {
			item.Name = name
			t.Items[id] = item
		}
	}

	for id, sc := range t.Scenes {
		if name, ok := sceneNames[sc.TextID]; ok {
			sc.DisplayName = name
			t.Scenes[id] = sc
		} else if name, ok := sceneNames[id]; ok {
			sc.DisplayName = name
			t.Scenes[id] = sc
		}
	}
}

// applyCharacterNames 按 Character.Character 的 NameID 从 StringItemText 回填角色名称
// NameID 缺失或文本不存在时保留空名称，不阻断其余角色
//
// applyCharacterNames fills character names from StringItemText using the NameID of each Character.Character row
// A missing NameID or text keeps the name empty without blocking the other characters
func (t *Tables) applyCharacterNames(names map[uint32]string) {
	rows, err := t.LoadSheet("Character", "Character")
	if err != nil {
		return
	}
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def, ok := t.Characters[uint32(id)]
		if !ok {
			continue
		}
		if name, ok := names[uint32(getInt32(row, "NameID"))]; ok {
			def.Name = name
			t.Characters[def.ID] = def
		}
	}
}

// loadLanguageNames 按 `<语言>.StringItemText` 与 `<语言>.StringScene` 前缀动态建立多语言名称索引
// 语言标签不写死在代码里，容器新增语种子表后无需改代码即可生效；无前缀表仍作为默认名称来源
//
// loadLanguageNames builds the multilingual name indexes dynamically from `<language>.StringItemText` and `<language>.StringScene` prefixes
// Language tags are not hardcoded, so new container text sub-tables take effect without code changes while unprefixed tables stay the default source
func (t *Tables) loadLanguageNames(texts map[string][]map[string]any) {
	sheets := make([]string, 0, len(texts))
	for sheet := range texts {
		sheets = append(sheets, sheet)
	}
	sort.Strings(sheets)
	for _, sheet := range sheets {
		lang, base, ok := strings.Cut(sheet, ".")
		if !ok {
			continue
		}
		lang = normalizeTextLanguage(lang)
		if lang == "" {
			continue
		}
		names := textMapFromRows(texts[sheet])
		switch base {
		case "StringItemText":
			t.localizedItemNames[lang] = t.resolveItemNames(names)
			t.localizedCharacterNames[lang] = t.resolveCharacterNames(names)
		case "StringScene":
			t.localizedSceneNames[lang] = t.resolveSceneNames(names)
		}
	}
}

// resolveItemNames 把文本 ID 名称表解析为道具 ID 名称表，优先 TextID 匹配并回退条目 ID
//
// resolveItemNames resolves a text-ID name map into an item-ID name map, preferring TextID and falling back to the item ID
func (t *Tables) resolveItemNames(names map[uint32]string) map[uint32]string {
	out := make(map[uint32]string, len(t.Items))
	for id, item := range t.Items {
		if name, ok := textName(names, item.TextID, id); ok {
			out[id] = name
		}
	}
	return out
}

// resolveSceneNames 把文本 ID 名称表解析为场景 ID 名称表，优先 TextID 匹配并回退条目 ID
//
// resolveSceneNames resolves a text-ID name map into a scene-ID name map, preferring TextID and falling back to the scene ID
func (t *Tables) resolveSceneNames(names map[uint32]string) map[uint32]string {
	out := make(map[uint32]string, len(t.Scenes))
	for id, scene := range t.Scenes {
		if name, ok := textName(names, scene.TextID, id); ok {
			out[id] = name
		}
	}
	return out
}

// resolveCharacterNames 按 Character.Character 的 NameID 把文本名称表解析为角色 ID 名称表
//
// resolveCharacterNames resolves a text name map into a character-ID name map through Character.Character.NameID
func (t *Tables) resolveCharacterNames(names map[uint32]string) map[uint32]string {
	rows, err := t.LoadSheet("Character", "Character")
	if err != nil {
		return nil
	}
	out := make(map[uint32]string, len(t.Characters))
	for id, row := range rows {
		if id <= 0 {
			continue
		}
		def, ok := t.Characters[uint32(id)]
		if !ok {
			continue
		}
		if name, ok := names[uint32(getInt32(row, "NameID"))]; ok {
			out[def.ID] = name
		}
	}
	return out
}

// textName 按文本 ID 优先、实体 ID 回退取名称，两者都缺失时返回 false
//
// textName reads a name by text ID first and falls back to the entity ID, returning false when both are absent
func textName(names map[uint32]string, textID, entityID uint32) (string, bool) {
	if name, ok := names[textID]; ok {
		return name, true
	}
	name, ok := names[entityID]
	return name, ok
}

// LocalizedItemName 返回指定语言的道具名称，目标语言或条目缺失时回退默认 `ItemDef.Name`
//
// LocalizedItemName returns the item name in the requested language and falls back to the default `ItemDef.Name` when the language or entry is absent
func (t *Tables) LocalizedItemName(itemID uint32, lang string) string {
	if t == nil {
		return ""
	}
	if name := lookupLocalizedName(t.localizedItemNames, itemID, lang); name != "" {
		return name
	}
	return t.Items[itemID].Name
}

// LocalizedCharacterName 返回指定语言的角色名称，目标语言或条目缺失时回退默认 `CharacterDef.Name`
//
// LocalizedCharacterName returns the character name in the requested language and falls back to the default `CharacterDef.Name` when the language or entry is absent
func (t *Tables) LocalizedCharacterName(characterID uint32, lang string) string {
	if t == nil {
		return ""
	}
	if name := lookupLocalizedName(t.localizedCharacterNames, characterID, lang); name != "" {
		return name
	}
	return t.Characters[characterID].Name
}

// LocalizedSceneName 返回指定语言的场景名称，目标语言或条目缺失时回退默认 `SceneDef.DisplayName`
//
// LocalizedSceneName returns the scene name in the requested language and falls back to the default `SceneDef.DisplayName` when the language or entry is absent
func (t *Tables) LocalizedSceneName(sceneID uint32, lang string) string {
	if t == nil {
		return ""
	}
	if name := lookupLocalizedName(t.localizedSceneNames, sceneID, lang); name != "" {
		return name
	}
	return t.Scenes[sceneID].DisplayName
}

// lookupLocalizedName 在指定语言索引中按实体 ID 查名称，未命中返回空串
//
// lookupLocalizedName looks up a name by entity ID in one language index and returns an empty string on a miss
func lookupLocalizedName(index map[string]map[uint32]string, entityID uint32, lang string) string {
	names, ok := index[normalizeTextLanguage(lang)]
	if !ok {
		return ""
	}
	return names[entityID]
}

// normalizeTextLanguage 把语言标签归一为小写并统一用连字符分隔，查询时兼容大小写与下划线写法
//
// normalizeTextLanguage lowercases a language tag and uses hyphens consistently so lookups accept case and underscores
func normalizeTextLanguage(lang string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"))
}

// protocolDataTextMap 从容器文本段读取某张子表的首条文本
// 行 ID 为零或首条文本为空时跳过该行
//
// protocolDataTextMap reads the first text of one sub-table from the containerd text section
// A row whose ID is zero or whose first text is empty is skipped
func (t *Tables) protocolDataTextMap(sheetName string) map[uint32]string {
	return textMapFromRows(t.protocolData.Texts()[sheetName])
}

// textMapFromRows 把文本行集转换为 ID 到首条文本的映射，行 ID 为零或首条文本为空时跳过
//
// textMapFromRows converts text rows into an ID-to-first-text map and skips zero IDs or empty first texts
func textMapFromRows(rows []map[string]any) map[uint32]string {
	out := make(map[uint32]string)
	for _, row := range rows {
		id := rowUint32(row, "ID")
		if id == 0 {
			continue
		}
		texts, ok := row["Text"].([]any)
		if !ok || len(texts) == 0 {
			continue
		}
		if text, ok := texts[0].(string); ok && text != "" {
			out[id] = text
		}
	}
	return out
}

// ItemTagForID 返回指定道具 ID 对应的 Protobuf EBagItemTag 枚举名称
// 若本地未加载 Item 表或未查到该 ID，则回退至 EBagItemTag_Item
//
// ItemTagForID returns the Protobuf EBagItemTag enum name for the given item ID
// When the Item table is unloaded or the ID is unknown, it falls back to EBagItemTag_Item
func (t *Tables) ItemTagForID(itemID uint32) string {
	if t != nil {
		if def, ok := t.Items[itemID]; ok {
			if name := BagItemTagName(def.BagItemTag); name != "" {
				return name
			}
		}
	}
	return "EBagItemTag_Item"
}

var bagItemTagNames = map[int32]string{
	0:  "EBagItemTag_None",
	1:  "EBagItemTag_Gift",
	2:  "EBagItemTag_Weapon",
	3:  "EBagItemTag_Armor",
	4:  "EBagItemTag_Fragment",
	5:  "EBagItemTag_Poster",
	6:  "EBagItemTag_Collection",
	7:  "EBagItemTag_Card",
	8:  "EBagItemTag_Material",
	9:  "EBagItemTag_Currency",
	10: "EBagItemTag_Food",
	11: "EBagItemTag_SpellCard",
	12: "EBagItemTag_Item",
	13: "EBagItemTag_Fish",
	14: "EBagItemTag_Recipe",
	15: "EBagItemTag_Baitbox",
	16: "EBagItemTag_Quest",
	17: "EBagItemTag_Inscription",
	18: "EBagItemTag_StrengthStone",
	19: "EBagItemTag_ExpBook",
	20: "EBagItemTag_Head",
	21: "EBagItemTag_Fashion",
	22: "EBagItemTag_UnlockItem",
	23: "EBagItemTag_AbilityItem",
	24: "EBagItemTag_UnlockAbilityItem",
	25: "EBagItemTag_CharacterBadge",
	26: "EBagItemTag_DyeStuff",
	27: "EBagItemTag_PlayerExp",
	28: "EBagItemTag_WorldLevel",
	29: "EBagItemTag_Agentia",
	30: "EBagItemTag_MoonStone",
	31: "EBagItemTag_Umbrella",
	32: "EBagItemTag_Vitality",
	33: "EBagItemTag_Badge",
	34: "EBagItemTag_Furniture",
	35: "EBagItemTag_Energy",
	36: "EBagItemTag_ShowWeapon",
	37: "EBagItemTag_ShowArmor",
	38: "EBagItemTag_TeleportKey",
	39: "EBagItemTag_WallPaper",
	40: "EBagItemTag_Expression",
	41: "EBagItemTag_MoonCard",
	42: "EBagItemTag_PhoneCase",
	43: "EBagItemTag_Pendant",
	44: "EBagItemTag_AvatarFrame",
	45: "EBagItemTag_IntimacyGift",
	46: "EBagItemTag_MusicNote",
	47: "EBagItemTag_MonthlyCard",
	48: "EBagItemTag_BattlePassCard",
	49: "EBagItemTag_MonthlyGiftCard",
	50: "EBagItemTag_BattlePassGiftCard",
	51: "EBagItemTag_SeasonalMiniGamesItem",
	52: "EBagItemTag_Vehicle",
	53: "EBagItemTag_TreasureMap",
	54: "EBagItemTag_TreasureMapFrag",
	55: "EBagItemTag_Catcher",
	56: "EBagItemTag_Pet",
	57: "EBagItemTag_PetGrid",
	58: "EBagItemTag_PetMmaterials",
}

// BagItemTagName 将静态表中的整型 NewBagItemTag 映射为 Protobuf 枚举名
//
// BagItemTagName maps an integer NewBagItemTag from static tables to its Protobuf enum name
func BagItemTagName(tag int32) string {
	return bagItemTagNames[tag]
}

func getInt32(msg *dynamicpb.Message, name protoreflect.Name) int32 {
	fd := msg.Descriptor().Fields().ByName(name)
	if fd == nil {
		return 0
	}
	if fd.IsList() {
		list := msg.Get(fd).List()
		if list.Len() == 0 {
			return 0
		}
		return int32(list.Get(0).Int())
	}
	return int32(msg.Get(fd).Int())
}

func getBool(msg *dynamicpb.Message, name protoreflect.Name) bool {
	fd := msg.Descriptor().Fields().ByName(name)
	if fd == nil {
		return false
	}
	return msg.Get(fd).Bool()
}

func getFloat(msg *dynamicpb.Message, name protoreflect.Name) float64 {
	fd := msg.Descriptor().Fields().ByName(name)
	if fd == nil {
		return 0
	}
	return msg.Get(fd).Float()
}

func getString(msg *dynamicpb.Message, name protoreflect.Name) string {
	fd := msg.Descriptor().Fields().ByName(name)
	if fd == nil {
		return ""
	}
	return msg.Get(fd).String()
}

func getUint32List(msg *dynamicpb.Message, name protoreflect.Name) []uint32 {
	fd := msg.Descriptor().Fields().ByName(name)
	if fd == nil || !fd.IsList() {
		return nil
	}
	list := msg.Get(fd).List()
	out := make([]uint32, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		if v := list.Get(i).Int(); v > 0 {
			out = append(out, uint32(v))
		}
	}
	return out
}

func getStringList(msg *dynamicpb.Message, name protoreflect.Name) []string {
	fd := msg.Descriptor().Fields().ByName(name)
	if fd == nil || !fd.IsList() {
		return nil
	}
	list := msg.Get(fd).List()
	out := make([]string, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		out = append(out, list.Get(i).String())
	}
	return out
}
