# Static Table Core Loader

> Source files: `internal/gamedata/gamedata.go`
> Baseline commit: `5f1717e`
> Last verified: 2026-12-07

## 1. Module Positioning and Responsibility Boundaries

This module provides an in-memory loader for static game configuration tables: `Tables` holds descriptors, row caches, and core gameplay indexes, and the startup path calls `LoadProtocolData` and preheats all indexes (`gamedata.go:314-318`, `gamedata.go:590-614`). `warm` calls 28 loading entry points in a fixed order (`gamedata.go:628-660`, `gamedata.go:315-318`).

### 1.1 Scope of Responsibility

| Responsibility | Implementation location | Description |
| --- | --- | --- |
| Construct empty index container | `gamedata.go:527-588` | `Empty` initializes map tables and caches; slices such as `CharacterOrder`, `GachaOrder`, and `ShopOrder` keep their zero value |
| Construct from container and preheat | `gamedata.go:597-614` | `LoadProtocolData` validates `CfgDescriptors`, compiles descriptors, then calls `warmWithWarnings` |
| Delegate descriptor compilation | `gamedata.go:667-669` | `loadDescriptorFiles` calls `protocoldata.DescriptorFiles`, sharing dependency resolution with the protocol registry |
| Sub-table loading and caching | `gamedata.go:676-755` | `LoadSheet` delegates to `loadProtocolDataSheet`, caching dynamic message rows keyed by `Excel.Sheet` |
| Core table indexes | `gamedata.go:782-1489`, `gamedata.go:1542-1565`, `gamedata.go:1939-2003`, `gamedata.go:2099-2139` | Indexes for items, characters, equipment, gacha, shops, scenes, dungeons, abyss, fishing, level rules, areas, abilities, and others |
| Extended table indexes | `gamedata.go:1597-1811`, `scenes.go:45-63`, `life.go:165-184`, `activity.go:212-220` | Cross-file loaders called by `warm` fill unlock lists, scene spawn points, life professions, and activity indexes |
| Query entry points | `gamedata.go:199-209`, `gamedata.go:1184-1208`, `gamedata.go:1277-1289`, `gamedata.go:1450-1512`, `gamedata.go:1528-1540`, `gamedata.go:1865-1906`, `gamedata.go:1920-1936`, `gamedata.go:1966-1968`, `gamedata.go:2201-2210` | Return definitions by ID or composite key; on a miss, return zero values with `false` or default parameters |
| Load warning count | `gamedata.go:762-780` | `recordLoadWarning` counts sub-table decode failures only during preheat; `LoadWarnings` reads the count |

### 1.2 Scope Outside Responsibility

| Item outside scope | Basis |
| --- | --- |
| Does not handle MsgID or protocol message routing | The import list of this file is `fmt`, `log`, `math`, `os`, `sort`, `strconv`, `strings`, `sync`, `sync/atomic`, and the protobuf reflection packages; there are no MsgID constants or message structs (`gamedata.go:8-24`) |
| Does not persist indexes | All index fields are in-memory maps, slices, and atomic counters, and `Empty` only performs make initialization (`gamedata.go:319-426`, `gamedata.go:527-588`) |
| Does not implement descriptor dependency resolution | `loadDescriptorFiles` delegates to `protocoldata.DescriptorFiles` (`gamedata.go:667-669`) |
| Does not parse scene spawn points or mini-game rows | `loadSceneConfigs` is defined at `scenes.go:45-51` and reads `protocoldata.SceneRows` and `MiniGameRows` (`scenes.go:72`, `scenes.go:96`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `protocoldata` | The container provides five data entry points: `CfgDescriptors`, `TableRows`, `Texts`, `SceneRows`, and `MiniGameRows` | `gamedata.go:602`, `gamedata.go:733`, `gamedata.go:2180`, `scenes.go:72`, `scenes.go:96` |
| `protoreflect` / `dynamicpb` / `protoregistry` | Descriptor lookup, message name concatenation, and row decoding are handled by the protobuf reflection packages | `gamedata.go:19-21`, `gamedata.go:688-706`, `gamedata.go:742-752` |
| Business callers | This file does not import `internal/game`; callers read `*Tables` fields from outside the package | `gamedata.go:8-24` |

## 2. Core Data Structures and Persistence

### 2.1 `Tables` Complete Field Table (`gamedata.go:319-429`, 83 fields in total)

Descriptors, caches, and counters

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `files` | `*protoregistry.Files` | `cfg_descriptors` section | `sheetSchema` uses `FindDescriptorByName` to locate the message descriptor (`gamedata.go:690`) |
| `protocolData` | `*protocoldata.Data` | `LoadProtocolData` argument | `LoadSheet` gets row sets; text sections provide names (`gamedata.go:611`, `gamedata.go:733`, `gamedata.go:2145`) |
| `mu` | `sync.RWMutex` | None (in-memory state) | Guards reads and writes of `sheetCache` (`gamedata.go:716-718`, `gamedata.go:728-729`) |
| `sheetCache` | `map[string]map[int32]*dynamicpb.Message` | `LoadSheet` decode result | Caches row maps keyed by `Excel.Sheet` (`gamedata.go:715`, `gamedata.go:753`) |
| `localizedItemNames` | `map[string]map[uint32]string` | `<language>.StringItemText` | Indexes item-ID names by lowercase language tag (`gamedata.go:334`, `gamedata.go:2354-2362`) |
| `localizedCharacterNames` | `map[string]map[uint32]string` | `<language>.StringItemText` | Indexes character-ID names resolved through `NameID` (`gamedata.go:335`, `gamedata.go:2380-2399`) |
| `localizedSceneNames` | `map[string]map[uint32]string` | `<language>.StringScene` | Indexes scene-ID names resolved through the scene `TextID` (`gamedata.go:336`, `gamedata.go:2367-2375`) |
| `loading` | `atomic.Bool` | None (in-memory state) | Marks the preheat phase and decides whether to count warnings (`gamedata.go:623-625`, `gamedata.go:763`) |
| `loadWarnings` | `atomic.Int64` | None (in-memory state) | Counts sub-table decode failures during preheat (`gamedata.go:766`, `gamedata.go:775-780`) |

Item, character, and equipment indexes

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `Items` | `map[uint32]ItemDef` | `Item.Item` | Item definitions; `Name` is backfilled from a text section (`gamedata.go:783-801`, `gamedata.go:2152-2160`) |
| `Characters` | `map[uint32]CharacterDef` | `Character.Character` | Static character templates, with `Name` backfilled from `StringItemText` by `NameID` (`gamedata.go:836-864`, `gamedata.go:2288-2306`) |
| `CharacterOrder` | `[]uint32` | `Character.Character` | Ascending list of character IDs (`gamedata.go:828-830`) |
| `CharacterAchieveRewards` | `map[uint32]CharacterAchieveRewardDef` | `Character.CharacterAchieveReward` | Character medal reward configuration (`gamedata.go:833-856`) |
| `Weapons` | `map[uint32]WeaponDef` | `Weapon.Weapon` | Indexed by weapon ID (`gamedata.go:858-883`) |
| `WeaponByItemID` | `map[uint32]WeaponDef` | `Weapon.Weapon` | Reverse index by `ItemID`; written only when non-zero (`gamedata.go:878-881`) |
| `Armors` | `map[uint32]ArmorDef` | `Armor.Armor` | Indexed by armor ID (`gamedata.go:885-909`) |
| `ArmorByItemID` | `map[uint32]ArmorDef` | `Armor.Armor` | Reverse index by `ItemID` (`gamedata.go:903-907`) |
| `Fashions` | `map[uint32]FashionDef` | `Fashion.FashionInfo` | Indexed by fashion ID (`gamedata.go:911-936`) |
| `FashionByItemID` | `map[uint32]FashionDef` | `Fashion.FashionInfo` | Reverse index by `ItemID` (`gamedata.go:931-934`) |
| `Posters` | `map[uint32]bool` | `Poster.Poster` | Set of existing poster IDs (`gamedata.go:938-948`) |
| `Heads` | `[]uint32` | `Head.Head` | Ascending list of headwear IDs (`gamedata.go:2128-2139`) |

Gacha, shop, and scene indexes

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `Gachas` | `map[uint32]GachaDef` | `Gacha.Info` | Basic gacha pool configuration (`gamedata.go:951-982`) |
| `GachaOrder` | `[]uint32` | `Gacha.Info` | Ascending list of gacha pool IDs (`gamedata.go:979-981`) |
| `GachaPoolLinks` | `map[uint32][]uint32` | `Gacha.Pool` | List of `Items.FreeGachaPoolID` (`gamedata.go:984-1006`) |
| `GachaRewardPools` | `map[uint32][]GachaRewardEntry` | `Gacha.RewardPool` | Candidate entries of reward pools (`gamedata.go:1008-1035`) |
| `Shops` | `map[uint32]ShopDef` | `Shop.Info` | Shop metadata (`gamedata.go:1039-1053`) |
| `ShopOrder` | `[]uint32` | `Shop.Info` | Ascending list of shop IDs (`gamedata.go:1050-1052`) |
| `ShopGrids` | `map[uint32][]ShopGridDef` | `Shop.Grid`, `Shop.Pool` | Shelf grids; wishlist fields are filled in from the item pool (`gamedata.go:1055-1092`, `gamedata.go:1138-1160`) |
| `ShopPools` | `map[uint32][]ShopPoolItemDef` | `Shop.Pool` | Item pool entries and the price of the first currency item (`gamedata.go:1094-1130`) |
| `Scenes` | `map[uint32]SceneDef` | `Scene.Scene`, `StringScene` | Scene configuration; `DisplayName` is backfilled from a text section (`gamedata.go:1162-1179`, `gamedata.go:2162-2170`) |
| `QuickObtaining` | `map[uint32][]QuickTier` | `QuickObtaining.QuickObtaining` | Stores level tiers keyed by item ID (`gamedata.go:1542-1565`) |

Unlock, rules, and story indexes

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `UnlockFunctions` | `[]uint32` | `PlayerUnlock.PlayerUnlock` | List of all unlockable function IDs (`gamedata.go:1598`) |
| `ExpressionIDs` | `[]uint32` | `Expression.Expression` | List of expression IDs (`gamedata.go:1599`) |
| `ActionIDs` | `[]uint32` | `Action.ActionInfo` | List of interaction action IDs (`gamedata.go:1600`) |
| `FlagIDs` | `[]uint32` | `Flag.Flag` | List of flag IDs (`gamedata.go:1601`) |
| `CosmeticItemIDs` | `[]uint32` | `Fashion.FashionInfo`, `Umbrella.Umbrella`, `Pendant.Pendant`, `Item.Item` | Deduplicated list of cosmetic item IDs; the item table selects `33/39/42/44` by `BagItemTag` (`gamedata.go:1603-1624`) |
| `LevelRules` | `map[uint32][]BreakTier` | `Character.LevelRule` | Stores breakthrough tiers keyed by rule ID, with tiers in ascending `TopLevel` order (`gamedata.go:1939-1961`) |
| `AreaMaxLevels` | `map[uint32]uint32` | `Area.AreaLevelData`, `Area.AreaData` | Maximum level of area devices (`gamedata.go:1970-2003`) |
| `GatherRewards` | `map[uint32]RewardItem` | `Gather.GatherReward` | Gathering rewards; uses the first valid `ItemID` (`gamedata.go:1689-1706`) |
| `StoryQuestIDs` | `map[uint32]uint32` | `Story.Story` | Mapping from story ID to quest ID (`gamedata.go:1707-1716`) |
| `StoryChapters` | `[]StoryChapterDef` | `Story.StoryChapter` | Chapter and story ID list, in ascending `ChapterID` order (`gamedata.go:1717-1728`) |
| `QuestConditions` | `map[uint32][]uint32` | `Quest.Quest`, `Quest.ConditionSetGroup` | List of quest condition IDs (`gamedata.go:1729-1746`) |
| `Quests` | `map[uint32]QuestMeta` | `Quest.Quest` | Quest metadata and the next step ID within the same group (`gamedata.go:1729-1768`) |
| `Achieves` | `map[uint32]AchieveCond` | `Achieve.Achieve` | Achievement or quest condition metadata (`gamedata.go:1769-1785`) |
| `AchieveQuests` | `map[uint32]AchieveQuestDef` | `AchieveQuest.AchieveQuest` | Group reward pool `RewardID` indexed by `AchieveGroupID` (`gamedata.go:1884-1896`) |
| `AchieveQuestGroups` | `map[uint32]AchieveQuestGroupDef` | `AchieveQuest.AchieveQuestGroup` | Single achievements and reward references indexed by row ID (`gamedata.go:1897-1917`) |
| `AchieveRewardPools` | `map[uint32]uint32` | `AchieveQuest.AchieveQuestGroup` | Direct map from condition ID to reward pool ID (`gamedata.go:1905-1913`) |
| `WorldLevelAchieves` | `[]uint32` | `Level.WorldLevel` | Deduplicated ascending list of `WorldLevelInfo.AchieveID` (`gamedata.go:1793-1810`) |
| `MaxPlayerLevel` | `uint32` | `Level.PlayerLevel` | Maximum row ID (`gamedata.go:1786-1792`) |
| `MaxWorldLevel` | `uint32` | `Level.WorldLevel` | Maximum value of the `Level` field (`gamedata.go:1793-1801`) |

Laplace Tree, Wishing Tree, and ability indexes

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `BlessTreeIDs` | `[]uint32` | `BlessingTree.BlessingTree` | Ascending list of Wishing Tree IDs (`gamedata.go:1629-1649`) |
| `BlessTrees` | `map[uint32]BlessTreeDef` | `BlessingTree.BlessingTree` | Main table configuration; `RootBoxIDs` is computed from child nodes (`gamedata.go:1630-1645`, `gamedata.go:1676-1686`) |
| `BlessTreeNodes` | `map[uint32]map[uint32]BlessTreeNodeDef` | `BlessingTree.BlessingTreeInfo` | Nodes indexed by tree ID and `BoxID` (`gamedata.go:1650-1675`) |
| `BadgeAreas` | `map[uint32]BadgeAreaDef` | `MoonStone.StoneAreaData` | Area pages indexed by `SceneID` (`gamedata.go:2006-2036`) |
| `BadgeAreaOrder` | `[]uint32` | `MoonStone.StoneAreaData` | Ascending list of area `SceneID` values (`gamedata.go:2029`, `gamedata.go:2037`) |
| `BadgeNodes` | `map[uint32]map[uint32]BadgeNodeDef` | `MoonStone.StoneUnlockData` | Nodes indexed by area and `BoxID` (`gamedata.go:2040-2070`) |
| `BadgeAchieveItem` | `map[uint32]uint32` | `MoonStone.StoneRewardQuestData` | Mapping from achievement condition ID to reward item ID (`gamedata.go:2071-2092`) |
| `BadgeUnlockAchieves` | `[]uint32` | `MoonStone.StoneUnlockData`, `MoonStone.StoneRewardQuestData` | Ascending list of unlock achievement condition IDs (`gamedata.go:2055-2058`, `gamedata.go:2082-2096`) |
| `AbilityLevels` | `map[uint32]map[uint32]AbilityLevelDef` | `Ability.Ability` | Indexes costs and rewards by ability ID and level (`gamedata.go:2099-2126`) |
| `LaplaceTreeNodes` | `map[LaplaceTreeNode][]RewardItem` | `laplaceTreeRewardRows` slice in `laplace_tree.go` | Rewards indexed by a composite page-and-cell key (`laplace_tree.go:45-250`, `laplace_tree.go:257-277`) |

Global, gameplay, and dungeon indexes

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `GlobalConfig` | `map[string]string` | `GlobalConfig.Config` | Stores comma-joined `Values` keyed by `Key` (`gamedata.go:1217-1233`) |
| `BattlePasses` | `map[uint32]*BattlePassDef` | `BattlePass.BattlePass` | Battle Pass configuration and level rewards (`gamedata.go:1235-1270`) |
| `TeamModes` | `map[uint32]*TeamModeDef` | `TeamGameplay.Mode` | Stores configuration by sub-mode ID and main mode ID (`gamedata.go:1291-1327`) |
| `TreasureBoxes` | `map[uint32]*TreasureBoxDef` | `TreasureBox.TreasureBox` | `RelateID` also serves as `RewardPoolID` (`gamedata.go:1329-1345`) |
| `Dungeons` | `map[uint32]DungeonDef` | `Dungeon.Dungeon` | Static dungeon configuration (`gamedata.go:1363-1381`) |
| `AbyssSeasons` | `map[uint32]AbyssSeasonDef` | `Abyss.AbyssSeason` | Abyss season configuration (`gamedata.go:1388-1403`) |
| `AbyssStages` | `map[uint32]AbyssStageDef` | `Abyss.AbyssStage` | Abyss stages and the four formation dungeon IDs (`gamedata.go:1404-1417`) |
| `FishInfos` | `map[uint32]FishInfoDef` | `Fishing.FishingInfo` | Fish size and catalog configuration (`gamedata.go:1425-1445`) |
| `Weathers` | `[]uint32` | `Weather.Weather` | Ascending list of weather IDs (`gamedata.go:1347-1358`) |
| `SceneConfigs` | `map[uint32]*SceneConfigEntry` | `protocoldata.SceneRows` | Scene and dungeon spawn point configuration (`scenes.go:70-94`); `BornPoint` resolves an exact `Borns[0]` by ID (`scenes.go:189-193`) |
| `MiniGames` | `map[uint32]*MiniGameConfigEntry` | `protocoldata.MiniGameRows` | Mini-games and their owning scenes (`scenes.go:95-103`) |

Activity and life-profession indexes

| Field | Type | Source table | Purpose |
| --- | --- | --- | --- |
| `Activities` | `map[uint32]ActivityDef` | `Activity.Activity` | Activity main table and time windows (`activity.go:222-254`) |
| `ActivitySigns` | `map[uint32]ActivitySignDef` | `ActivitySign.ActivitySign` | Sign-in days and rewards (`activity.go:256-275`) |
| `ActivityQuests` | `map[uint32]ActivityQuestDef` | `ActivityQuest.ActivityQuest` | Activity quest achievement nodes (`activity.go:277-302`) |
| `ActivityQuestRewards` | `map[uint32][]ActivityQuestProgressRewardDef` | `ActivityQuest.ActivityQuestReward` | Progress reward list (`activity.go:303-321`) |
| `ActivityRegulars` | `map[uint32]ActivityRegularDef` | `ActivityRegular.ActivityRegular` | Standing activity configuration (`activity.go:324-340`) |
| `ActivityRegularPools` | `map[uint32][]ActivityRegularAchieveDef` | `ActivityRegular.ActivityRegularPool` | Standing activity achievement pools (`activity.go:341-357`) |
| `ActivityTurntables` | `map[uint32]ActivityTurntableDef` | `ActivityTurntable.ActivityTurntable` | Capsule-toy main table (`activity.go:360-380`) |
| `ActivityTurntablePools` | `map[uint32][]ActivityTurntablePoolItemDef` | `ActivityTurntable.TurntablePool` | Capsule-toy pool entries (`activity.go:381-400`) |
| `ActivityTurntableRewards` | `map[uint32]ActivityTurntableRewardDef` | `ActivityTurntable.TurntableReward` | Capsule-toy progress rewards (`activity.go:401-422`) |
| `ActivityGifts` | `map[uint32]ActivityGiftDef` | `ActivityGift.ActivityGift` | Activity gift bundles (`activity.go:425-444`) |
| `ActivityInvites` | `map[uint32]ActivityInviteDef` | `ActivityInvite.ActivityInvite` | Invitation activity configuration (`activity.go:446-458`) |
| `ActivityInviteQuests` | `map[uint32][]ActivityInviteQuestDef` | `ActivityInvite.ActivityInviteQuest` | Invitation activity quest chains (`activity.go:459-475`) |
| `LifeRecipes` | `map[int32]map[uint32]*LifeRecipeDef` | Six recipe tables, see `life.go:135-142` | Indexed by `LifeType` and recipe ID (`life.go:186-225`) |
| `LifeLevels` | `map[int32]map[uint32]*LifeLevelDef` | Six level tables, see `life.go:147-154` | Indexed by `LifeType` and level (`life.go:232-275`) |
| `LifeSpells` | `map[int32]map[uint32]*LifeSpellDef` | Six skill tables, see `life.go:156-163` | Indexed by `LifeType` and skill ID (`life.go:277-315`) |

### 2.2 Types and Fields Defined in This File

| Type | Line number | Fields (field name: type) |
| --- | --- | --- |
| `ItemDef` | 38-47 | `ID: uint32`, `TextID: uint32`, `Name: string`, `RelateID: uint32`, `Quality: uint32`, `StackCount: uint32`, `BagItemTag: int32`, `UITag: int32` |
| `CharacterDef` | 52-67 | `ID: uint32`, `Name: string`, `ItemID: uint32`, `RuleID: uint32`, `HatID: uint32`, `HairID: uint32`, `ClothID: uint32`, `OrnID: uint32`, `DefaultWeaponID: uint32`, `SpellIDs: []uint32`, `SexType: int32`, `IsShow: bool`, `CharacterAchieveID: uint32`, `AchieveRewardID: uint32` |
| `CharacterAchieveRewardEntry` | 71-79 | `Num: uint32`, `UIIndex: uint32`, `UnlockItemID: uint32`, `UnlockItemCount: uint32`, `RewardItemID: uint32`, `RewardItemCount: uint32`, `NewRewardPriceType: uint32` |
| `CharacterAchieveRewardDef` | 84-87 | `ID: uint32`, `Items: []CharacterAchieveRewardEntry` |
| `WeaponDef` | 92-98 | `ID: uint32`, `ItemID: uint32`, `Durability: uint32`, `SystemType: int32`, `WeaponType: int32` |
| `ArmorDef` | 103-108 | `ID: uint32`, `ItemID: uint32`, `SystemType: int32`, `EquipType: int32` |
| `FashionDef` | 113-119 | `ID: uint32`, `ItemID: uint32`, `OnlyCharacterID: uint32`, `SexType: int32`, `FashionType: int32` |
| `GachaDef` | 124-145 | `ID: uint32`, `Index: uint32`, `OpeningTime: string`, `ClosingTime: string`, `IsFree: bool`, `Method1ID: uint32`, `ConsumeItem1ID: uint32`, `Method1Count: uint32`, `ConsumeItem1Num: uint32`, `ConsumeItem2ID: uint32`, `Method2Count: uint32`, `ConsumeItem2Num: uint32`, `MaxTimes: uint32`, `CharacterID1: uint32`, `CharacterID2: uint32`, `CharacterID3: uint32`, `OptionalNum: uint32`, `OptionalPoolID: uint32`, `BigGuaranteePoolID: uint32`, `UIGachaType: int32` |
| `GachaRewardEntry` | 150-153 | `ItemID: uint32`, `IsOptional: bool` |
| `ShopDef` | 158-162 | `ID: uint32`, `GridID: uint32`, `ShopType: int32` |
| `ShopGridDef` | 167-179 | `GridID: uint32`, `Index: uint32`, `FirstBuyShopPool: uint32`, `ShopPoolID: uint32`, `BuyMaxCount: int32`, `RefreshType: int32`, `GoodsID: string`, `WishlistPrice: uint32`, `WishlistDiscount: uint32`, `IncreasingID: uint32`, `IsGift: bool` |
| `ShopPoolItemDef` | 184-192 | `ItemID: uint32`, `ItemNum: uint32`, `Index: uint32`, `AddItemID: uint32`, `AddItemNum: uint32`, `CurrencyID: uint32`, `Price: uint32` |
| `SceneDef` | 214-221 | `ID: uint32`, `TextID: uint32`, `SceneName: string`, `DisplayName: string`, `AreaID: uint32`, `SceneType: int32` |
| `BattlePassLevelDef` | 226-230 | `Level: uint32`, `Exp: uint32`, `Rewards: []ItemAmount` |
| `BattlePassDef` | 235-243 | `ID: uint32`, `ShopID: uint32`, `MaxExp: uint32`, `DayQuestID: uint32`, `WeekQuestID: uint32`, `SeasonQuestID: uint32`, `Levels: []BattlePassLevelDef` |
| `TeamModeDef` | 248-255 | `ModeID: uint32`, `SubModeID: uint32`, `PlayMode: int32`, `GameplayID: uint32`, `PlayerMin: uint32`, `PlayerMax: uint32` |
| `TreasureBoxDef` | 260-264 | `ID: uint32`, `RelateID: uint32`, `RewardPoolID: uint32` |
| `DungeonDef` | 269-276 | `ID: uint32`, `DungeonID: uint32`, `SceneID: uint32`, `NeedPlayerLevel: uint32`, `RecommendLv: uint32`, `RewardID: uint32` |
| `AbyssSeasonDef` | 281-288 | `ID: uint32`, `StartTime: string`, `EndTime: string`, `SeasonStage: uint32`, `SeasonAchieve: uint32`, `UnlockDungeonID: uint32` |
| `AbyssStageDef` | 293-296 | `ID: uint32`, `DungeonIDs: []uint32` |
| `FishInfoDef` | 303-312 | `ID: uint32`, `NeedLevel: uint32`, `ItemID: uint32`, `IsShow: bool`, `NewSizeType: int32`, `NewFishClassifyType: int32`, `MinSize: float64`, `MaxSize: float64` |
| `Tables` | 319-426 | See the 80 fields in section 2.1 |
| `LaplaceTreeNode` | 431-434 | `Page: uint32`, `Box: uint32` |
| `AbilityLevelDef` | 439-444 | `Level: uint32`, `CostItemID: uint32`, `CostCount: uint32`, `RewardItemID: uint32` |
| `BadgeAreaDef` | 449-455 | `SceneID: uint32`, `ItemID: uint32`, `UnlockItemID: uint32`, `UnlockID: uint32`, `RewardQuestID: uint32` |
| `BadgeNodeDef` | 460-465 | `BoxID: uint32`, `CostItemID: uint32`, `CostCount: uint32`, `UnlockAchieveIDs: []uint32` |
| `BlessTreeNodeDef` | 470-477 | `BoxID: uint32`, `RelateBoxID: uint32`, `CostItemID: uint32`, `CostCount: uint32`, `RewardItemID: uint32`, `RewardItemCount: uint32` |
| `BlessTreeDef` | 482-491 | `ID: uint32`, `OpeningTime: string`, `ClosingTime: string`, `InfoID: uint32`, `Icon: uint32`, `ShopID: uint32`, `NPCID: uint32`, `RootBoxIDs: []uint32` |
| `StoryChapterDef` | 496-499 | `ChapterID: uint32`, `StoryIDs: []uint32` |
| `QuestMeta` | 504-512 | `ID: uint32`, `QuestGroup: uint32`, `NextQuestID: uint32`, `NewType: uint32`, `IsImmedReward: bool`, `RewardID: uint32`, `Conditions: []uint32` |
| `AchieveCond` | 517-522 | `ID: uint32`, `CondType: uint32`, `Params: []uint32`, `CountParam: uint32` |
| `AchieveQuestGroupInfoEntry` | 530-534 | `AchieveConditionID: uint32`, `GroupID: uint32`, `RewardID: uint32` |
| `AchieveQuestGroupDef` | 539-542 | `ID: uint32`, `Infos: []AchieveQuestGroupInfoEntry` |
| `AchieveQuestDef` | 547-551 | `ID: uint32`, `AchieveGroupID: uint32`, `RewardID: uint32` |
| `QuickTier` | 1517-1521 | `PlayerLevel: uint32`, `Num: uint32`, `NeedVitalty: uint32` |
| `RewardItem` | 1816-1819 | `ItemID: uint32`, `Count: uint32` |
| `BreakTier` | 1911-1915 | `TopLevel: uint32`, `TopMaxLevel: uint32`, `Needs: []RewardItem` |

There are 37 types in total, of which `ItemAmount`, `SceneConfigEntry`, and `MiniGameConfigEntry` are defined at `scenes.go:22-38`, and the activity and life-profession types are defined in `activity.go` and `life.go`

### 2.3 Persistence

| Fact | Basis |
| --- | --- |
| `Empty` only performs make initialization for map tables; all indexes are in-process in-memory structures | `gamedata.go:527-588` |
| `LoadProtocolData` constructs from the external container and preheats; it needs to be called again after a process start | `gamedata.go:597-614` |
| No path was found in this file that serializes `Tables` fields to a file or database | `gamedata.go:1-2346` |

## 3. Protocol and Entry Point Inventory

This module has no protocol entry points; there are no MsgID constants or protocol message structs in the file. The tables below list the internal Go API

### 3.1 Construction, Loading, and Core Access Methods

| Method | Signature | Purpose | Line number |
| --- | --- | --- | --- |
| `Empty` | `func Empty() *Tables` | Returns an empty instance with all map tables initialized | 527-588 |
| `LoadProtocolData` | `func LoadProtocolData(d *protocoldata.Data) (*Tables, error)` | Validates the descriptor section and preheats all indexes; returns an empty instance when `d == nil` | 597-614 |
| `warmWithWarnings` | `func (t *Tables) warmWithWarnings()` | Sets `loading` to true before calling `warm`, and resets it on exit | 619-626 |
| `warm` | `func (t *Tables) warm()` | Calls 28 loading entry points in a fixed order | 631-660 |
| `loadDescriptorFiles` | `func loadDescriptorFiles(raw []byte) (*protoregistry.Files, error)` | Delegates to `protocoldata.DescriptorFiles` | 667-669 |
| `LoadSheet` | `func (t *Tables) LoadSheet(excelName, sheetName string) (map[int32]*dynamicpb.Message, error)` | Gets cached or decodes row sets by table name, returning a dynamic message map indexed by `ID` | 676-681 |
| `sheetSchema` | `func (t *Tables) sheetSchema(excelName, sheetName string) (all protoreflect.MessageDescriptor, sheet, datas protoreflect.FieldDescriptor, err error)` | Parses `protocol.All<Excel>Datas`, the sub-table field, and the `datas` list field | 688-707 |
| `loadProtocolDataSheet` | `func (t *Tables) loadProtocolDataSheet(excelName, sheetName string) (map[int32]*dynamicpb.Message, error)` | Decodes the sub-table with double-checked locking, converts rows to messages and indexes them by `ID` | 714-755 |
| `recordLoadWarning` | `func (t *Tables) recordLoadWarning(excelName, sheetName string, err error)` | Logs and increments the counter only when `loading` is true | 762-768 |
| `LoadWarnings` | `func (t *Tables) LoadWarnings() int64` | Returns the number of decode failures counted during preheat | 775-780 |
| `sheetIDs` | `func (t *Tables) sheetIDs(excel, sheet string, keep func(row *dynamicpb.Message) bool) []uint32` | Loads a sub-table and returns an ascending ID list; returns nil on load failure | 1567-1581 |
| `sortedSheetIDs` | `func sortedSheetIDs(rows map[int32]*dynamicpb.Message) []int32` | Returns row IDs in ascending ID order | 1588-1595 |
| `listField` | `func (t *Tables) listField(row *dynamicpb.Message, name protoreflect.Name) []*dynamicpb.Message` | Gets the list field named `name` and converts it to a dynamic message slice; returns nil if the field is not a list | 1821-1834 |
| `getInt32` | `func getInt32(msg *dynamicpb.Message, name protoreflect.Name) int32` | Reads an integer field; returns 0 if the field is missing, and uses the first element for a list field | 2281-2294 |
| `getBool` | `func getBool(msg *dynamicpb.Message, name protoreflect.Name) bool` | Reads a boolean field; returns `false` if the field is missing | 2296-2302 |
| `getFloat` | `func getFloat(msg *dynamicpb.Message, name protoreflect.Name) float64` | Reads a float field; returns 0 if the field is missing | 2304-2310 |
| `getString` | `func getString(msg *dynamicpb.Message, name protoreflect.Name) string` | Reads a string field; returns an empty string if the field is missing | 2312-2318 |
| `getUint32List` | `func getUint32List(msg *dynamicpb.Message, name protoreflect.Name) []uint32` | Reads an integer list, keeping only values greater than 0 | 2320-2333 |
| `getStringList` | `func getStringList(msg *dynamicpb.Message, name protoreflect.Name) []string` | Reads a string list; returns nil if it is not a list | 2335-2346 |

### 3.2 Query Methods

| Method | Signature | Purpose | Line number |
| --- | --- | --- | --- |
| `FindShopPoolItem` | `func (t *Tables) FindShopPoolItem(poolID, poolIndex uint32) (ShopPoolItemDef, bool)` | Looks up an item entry by pool ID and `Index` | 199-209 |
| `FindTeamMode` | `func (t *Tables) FindTeamMode(modeID, subModeID uint32) (*TeamModeDef, bool)` | Looks up configuration by sub-mode first, then main mode; a zero ID means that dimension is not part of the match | 1277-1289 |
| `FindDungeon` | `func (t *Tables) FindDungeon(id uint32) (DungeonDef, bool)` | Looks up dungeon configuration by ID | 1450-1456 |
| `FindAbyssSeason` | `func (t *Tables) FindAbyssSeason(id uint32) (AbyssSeasonDef, bool)` | Looks up abyss season configuration by ID | 1461-1467 |
| `FindAbyssStage` | `func (t *Tables) FindAbyssStage(id uint32) (AbyssStageDef, bool)` | Looks up abyss stage configuration by ID | 1472-1478 |
| `FindFishInfo` | `func (t *Tables) FindFishInfo(id uint32) (FishInfoDef, bool)` | Looks up fish size configuration by ID | 1483-1489 |
| `FindCharacterAchieveReward` | `func (t *Tables) FindCharacterAchieveReward(id uint32) (CharacterAchieveRewardDef, bool)` | Looks up character medal reward configuration by ID | 1494-1500 |
| `FindByNum` | `func (d CharacterAchieveRewardDef) FindByNum(num uint32) (CharacterAchieveRewardEntry, bool)` | Looks up a medal reward entry by `Num` | 1505-1512 |
| `AchieveGroupRewardPool` | `func (t *Tables) AchieveGroupRewardPool(groupID uint32) (uint32, bool)` | Looks up the group reward pool by group ID and returns false when the table or pool is missing | 1553-1559 |
| `AchieveRewardPool` | `func (t *Tables) AchieveRewardPool(achieveID uint32) (uint32, bool)` | Looks up the single achievement reward pool by condition ID and returns false when the table or pool is missing | 1568-1574 |
| `QuickRewardNum` | `func (t *Tables) QuickRewardNum(itemID, playerLevel uint32) (num, vitality uint32, ok bool)` | Gets the output and stamina cost of the highest tier not above the player level | 1528-1540 |
| `GlobalInt` | `func (t *Tables) GlobalInt(key string, def int64) int64` | Gets the first integer of a global config item; falls back to `def` on failure | 1184-1194 |
| `GlobalInts` | `func (t *Tables) GlobalInts(key string) []int64` | Gets all parseable integers of a global config item | 1199-1208 |
| `globalValueParts` | `func globalValueParts(value string) []string` | Splits a global config value on colons or commas | 1210-1215 |
| `PoolRewards` | `func (t *Tables) PoolRewards(poolID uint32) []RewardItem` | Expands two levels via `RewardPool` first, then falls back to `RewardItemPool` | 1865-1878 |
| `itemPoolItems` | `func (t *Tables) itemPoolItems(id int32) []RewardItem` | Expands a single `RewardItemPool` row | 1836-1858 |
| `GiftBagRewards` | `func (t *Tables) GiftBagRewards(itemID uint32) ([]RewardItem, bool)` | Looks up a gift bundle by item `RelateID` first, then by item ID | 1885-1906 |
| `BreakTiers` | `func (t *Tables) BreakTiers(charID uint32) []BreakTier` | Looks up breakthrough tiers by character `RuleID` | 1920-1926 |
| `InitialMaxLevel` | `func (t *Tables) InitialMaxLevel(charID uint32) uint32` | Gets the `TopLevel` of the lowest tier; returns 0 when there is no rule | 1931-1937 |
| `AreaMaxLevel` | `func (t *Tables) AreaMaxLevel(areaID uint32) uint32` | Looks up the maximum level by area ID; returns 0 when not configured | 1966-1968 |
| `LocalizedItemName` | `func (t *Tables) LocalizedItemName(itemID uint32, lang string) string` | Returns the item name in one language, falling back to `ItemDef.Name` when the language or entry is absent | 2415-2423 |
| `LocalizedCharacterName` | `func (t *Tables) LocalizedCharacterName(characterID uint32, lang string) string` | Returns the character name in one language, falling back to `CharacterDef.Name` when the language or entry is absent | 2428-2436 |
| `LocalizedSceneName` | `func (t *Tables) LocalizedSceneName(sceneID uint32, lang string) string` | Returns the scene name in one language, falling back to `SceneDef.DisplayName` when the language or entry is absent | 2441-2449 |
| `ItemTagForID` | `func (t *Tables) ItemTagForID(itemID uint32) string` | Returns the `EBagItemTag_*` enum name; falls back to `EBagItemTag_Item` on a miss | 2201-2210 |
| `BagItemTagName` | `func BagItemTagName(tag int32) string` | Looks up the `bagItemTagNames` map by integer tag | 2277-2279 |

### 3.3 Loading Entry Points

| Loading function | Signature | Line number |
| --- | --- | --- |
| `loadItems` | `func (t *Tables) loadItems()` | 782-801 |
| `loadCharacters` | `func (t *Tables) loadCharacters()` | 836-864 |
| `loadCharacterAchieveRewards` | `func (t *Tables) loadCharacterAchieveRewards()` | 833-856 |
| `loadAchieveQuests` | `func (t *Tables) loadAchieveQuests()` | 1883-1918 |
| `loadWeapons` | `func (t *Tables) loadWeapons()` | 858-883 |
| `loadArmors` | `func (t *Tables) loadArmors()` | 885-909 |
| `loadFashions` | `func (t *Tables) loadFashions()` | 911-936 |
| `loadPosters` | `func (t *Tables) loadPosters()` | 938-948 |
| `loadGachas` | `func (t *Tables) loadGachas()` | 950-1036 |
| `loadShops` | `func (t *Tables) loadShops()` | 1038-1131 |
| `shopPoolWishlist` | `func (t *Tables) shopPoolWishlist(poolID uint32) (price uint32, discount float64, increasingID uint32)` | 1138-1160 |
| `loadScenes` | `func (t *Tables) loadScenes()` | 1162-1179 |
| `loadGlobalConfig` | `func (t *Tables) loadGlobalConfig()` | 1217-1233 |
| `loadBattlePasses` | `func (t *Tables) loadBattlePasses()` | 1235-1270 |
| `loadTeamModes` | `func (t *Tables) loadTeamModes()` | 1291-1327 |
| `loadTreasureBoxes` | `func (t *Tables) loadTreasureBoxes()` | 1329-1345 |
| `loadWeathers` | `func (t *Tables) loadWeathers()` | 1347-1358 |
| `loadDungeons` | `func (t *Tables) loadDungeons()` | 1363-1381 |
| `loadAbyssTables` | `func (t *Tables) loadAbyssTables()` | 1388-1418 |
| `loadFishInfos` | `func (t *Tables) loadFishInfos()` | 1425-1445 |
| `loadQuickObtaining` | `func (t *Tables) loadQuickObtaining()` | 1542-1565 |
| `loadUnlockLists` | `func (t *Tables) loadUnlockLists()` | 1597-1811 |
| `loadLevelRules` | `func (t *Tables) loadLevelRules()` | 1939-1961 |
| `loadAreas` | `func (t *Tables) loadAreas()` | 1970-2003 |
| `loadMoonStone` | `func (t *Tables) loadMoonStone()` | 2005-2097 |
| `loadAbilities` | `func (t *Tables) loadAbilities()` | 2099-2126 |
| `loadHeads` | `func (t *Tables) loadHeads()` | 2128-2139 |
| `loadLocalizedNames` | `func (t *Tables) loadLocalizedNames()` | 2259-2268 |
| `applyLocalizedNames` | `func (t *Tables) applyLocalizedNames(itemNames, sceneNames map[uint32]string)` | 2273-2298 |
| `applyCharacterNames` | `func (t *Tables) applyCharacterNames(names map[uint32]string)` | 2300-2318 |
| `loadLanguageNames` | `func (t *Tables) loadLanguageNames(texts map[string][]map[string]any)` | 2325-2349 |
| `resolveItemNames` | `func (t *Tables) resolveItemNames(names map[uint32]string) map[uint32]string` | 2354-2362 |
| `resolveSceneNames` | `func (t *Tables) resolveSceneNames(names map[uint32]string) map[uint32]string` | 2367-2375 |
| `resolveCharacterNames` | `func (t *Tables) resolveCharacterNames(names map[uint32]string) map[uint32]string` | 2380-2399 |
| `protocolDataTextMap` | `func (t *Tables) protocolDataTextMap(sheetName string) map[uint32]string` | 2474-2476 |
| `textMapFromRows` | `func textMapFromRows(rows []map[string]any) map[uint32]string` | 2481-2497 |

## 4. Configuration Table Dependencies

The tables below index all table dependencies reachable by `warm`. The `ID` in the primary key column refers to the cache key that `loadProtocolDataSheet` builds with `getInt32(row, "ID")` (`gamedata.go:751`)

### 4.1 Tables Loaded by `gamedata.go` During `warm` (48 tables)

| Namespace.Table | Tables field | Primary key | Loading function |
| --- | --- | --- | --- |
| `Item.Item` | `Items` | `ID` | `loadItems` (`gamedata.go:783`) |
| `Character.Character` | `Characters`, `CharacterOrder` | `ID` | `loadCharacters` (`gamedata.go:836`) |
| `Character.CharacterAchieveReward` | `CharacterAchieveRewards` | `ID` | `loadCharacterAchieveRewards` (`gamedata.go:834`) |
| `Weapon.Weapon` | `Weapons`, `WeaponByItemID` | `ID` | `loadWeapons` (`gamedata.go:859`) |
| `Armor.Armor` | `Armors`, `ArmorByItemID` | `ID` | `loadArmors` (`gamedata.go:886`) |
| `Fashion.FashionInfo` | `Fashions`, `FashionByItemID`, `CosmeticItemIDs` | `ID` | `loadFashions` (`gamedata.go:912`), `loadUnlockLists` (`gamedata.go:1607`) |
| `Poster.Poster` | `Posters` | `ID` | `loadPosters` (`gamedata.go:939`) |
| `Gacha.Info` | `Gachas`, `GachaOrder` | `ID` | `loadGachas` (`gamedata.go:951`) |
| `Gacha.Pool` | `GachaPoolLinks` | `ID` | `loadGachas` (`gamedata.go:984`) |
| `Gacha.RewardPool` | `GachaRewardPools` | `ID` | `loadGachas` (`gamedata.go:1008`) |
| `Shop.Info` | `Shops`, `ShopOrder` | `ID` | `loadShops` (`gamedata.go:1039`) |
| `Shop.Grid` | `ShopGrids` | `ID` | `loadShops` (`gamedata.go:1055`) |
| `Shop.Pool` | `ShopPools`, `ShopGrids.WishlistPrice/WishlistDiscount/IncreasingID` | `ID` | `loadShops` (`gamedata.go:1094`), `shopPoolWishlist` (`gamedata.go:1142`) |
| `Scene.Scene` | `Scenes` | `ID` | `loadScenes` (`gamedata.go:1163`) |
| `Head.Head` | `Heads` | `ID` | `loadHeads` (`gamedata.go:2129`) |
| `GlobalConfig.Config` | `GlobalConfig` | `Key` (`gamedata.go:1227`) | `loadGlobalConfig` (`gamedata.go:1218`) |
| `BattlePass.BattlePass` | `BattlePasses` | `ID` | `loadBattlePasses` (`gamedata.go:1236`) |
| `TeamGameplay.Mode` | `TeamModes` | Row ID and `ModeItems.SubModeId` (`gamedata.go:1319-1323`) | `loadTeamModes` (`gamedata.go:1292`) |
| `TreasureBox.TreasureBox` | `TreasureBoxes` | `ID` | `loadTreasureBoxes` (`gamedata.go:1330`) |
| `Weather.Weather` | `Weathers` | `ID` | `loadWeathers` (`gamedata.go:1348`) |
| `Dungeon.Dungeon` | `Dungeons` | `ID` | `loadDungeons` (`gamedata.go:1364`) |
| `Abyss.AbyssSeason` | `AbyssSeasons` | `ID` | `loadAbyssTables` (`gamedata.go:1389`) |
| `Abyss.AbyssStage` | `AbyssStages` | `ID` | `loadAbyssTables` (`gamedata.go:1404`) |
| `Fishing.FishingInfo` | `FishInfos` | `ID` | `loadFishInfos` (`gamedata.go:1426`) |
| `QuickObtaining.QuickObtaining` | `QuickObtaining` | `ID` | `loadQuickObtaining` (`gamedata.go:1543`) |
| `PlayerUnlock.PlayerUnlock` | `UnlockFunctions` | `ID` | `loadUnlockLists` (`gamedata.go:1598`) |
| `Expression.Expression` | `ExpressionIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1599`) |
| `Action.ActionInfo` | `ActionIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1600`) |
| `Flag.Flag` | `FlagIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1601`) |
| `Umbrella.Umbrella` | `CosmeticItemIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1607`) |
| `Pendant.Pendant` | `CosmeticItemIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1607`) |
| `BlessingTree.BlessingTree` | `BlessTrees`, `BlessTreeIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1630`) |
| `BlessingTree.BlessingTreeInfo` | `BlessTreeNodes` | `ID`, linked to the main table by `InfoID` | `loadUnlockLists` (`gamedata.go:1650`) |
| `Gather.GatherReward` | `GatherRewards` | `ID` | `loadUnlockLists` (`gamedata.go:1689`) |
| `Story.Story` | `StoryQuestIDs` | `ID` | `loadUnlockLists` (`gamedata.go:1707`) |
| `Story.StoryChapter` | `StoryChapters` | `ID` | `loadUnlockLists` (`gamedata.go:1717`) |
| `Quest.Quest` | `Quests`, `QuestConditions` | `ID` | `loadUnlockLists` (`gamedata.go:1729`) |
| `Quest.ConditionSetGroup` | `QuestConditions` | `ID`, linked by `ConditionSetGroupID` (`gamedata.go:1738`) | `loadUnlockLists` (`gamedata.go:1730`) |
| `Achieve.Achieve` | `Achieves` | `ID` | `loadUnlockLists` (`gamedata.go:1769`) |
| `AchieveQuest.AchieveQuest` | `AchieveQuests` | `ID`, indexed by `AchieveGroupID` (`gamedata.go:1846-1849`) | `loadUnlockLists` (`gamedata.go:1848`) |
| `AchieveQuest.AchieveQuestGroup` | `AchieveQuestGroups`, `AchieveRewardPools` | `ID`, with the reward pool indexed by `AchieveQuestGroupInfo.AchieveConditionID` | `loadUnlockLists` (`gamedata.go:1848`) |
| `Level.PlayerLevel` | `MaxPlayerLevel` | `ID` | `loadUnlockLists` (`gamedata.go:1786`) |
| `Level.WorldLevel` | `MaxWorldLevel`, `WorldLevelAchieves` | `ID`, with the level taken from the `Level` field (`gamedata.go:1799`) | `loadUnlockLists` (`gamedata.go:1793`) |
| `MoonStone.StoneAreaData` | `BadgeAreas`, `BadgeAreaOrder` | `ID`, indexed by `SceneID` (`gamedata.go:2017-2028`) | `loadMoonStone` (`gamedata.go:2006`) |
| `MoonStone.StoneUnlockData` | `BadgeNodes`, `BadgeUnlockAchieves` | `ID`, linked to the area by `UnlockID` (`gamedata.go:2045`) | `loadMoonStone` (`gamedata.go:2040`) |
| `MoonStone.StoneRewardQuestData` | `BadgeAchieveItem`, `BadgeUnlockAchieves` | `ID`, linked to the item by `RewardQuestID` (`gamedata.go:2033-2035`) | `loadMoonStone` (`gamedata.go:2071`) |
| `Ability.Ability` | `AbilityLevels` | `ID` | `loadAbilities` (`gamedata.go:2100`) |
| `Character.LevelRule` | `LevelRules` | `ID` | `loadLevelRules` (`gamedata.go:1940`) |
| `Area.AreaLevelData` | Intermediate level map for `AreaMaxLevels` | `ID` | `loadAreas` (`gamedata.go:1971`) |
| `Area.AreaData` | `AreaMaxLevels` | `ID`, indexed by `AreaDataGroup.AreaID` (`gamedata.go:1996-2000`) | `loadAreas` (`gamedata.go:1986`) |

### 4.2 Tables Loaded On Demand by `gamedata.go` at Runtime (3 tables)

| Namespace.Table | Tables field | Primary key | Loading function |
| --- | --- | --- | --- |
| `Reward.RewardItemPool` | Return value `[]RewardItem`, cached in `sheetCache` | `ID` | `itemPoolItems` (`gamedata.go:1837`) |
| `Reward.RewardPool` | Return value `[]RewardItem`, cached in `sheetCache` | `ID` | `PoolRewards` (`gamedata.go:1866`) |
| `GiftBag.GiftBag` | Return value `([]RewardItem, bool)`, cached in `sheetCache` | `ID` | `GiftBagRewards` (`gamedata.go:1886`) |

### 4.3 Tables Involved by Cross-File Loaders Called by `warm` (30 tables)

`warm` calls `loadSceneConfigs`, `loadLifeTables`, and `loadActivityTables` at `gamedata.go:657-659`; the table below is grouped by defining file

| Namespace.Table | Tables field | Primary key | Loading function |
| --- | --- | --- | --- |
| `Activity.Activity` | `Activities` | `ID` | `loadActivities` (`activity.go:223`) |
| `ActivitySign.ActivitySign` | `ActivitySigns` | `ID` | `loadActivitySigns` (`activity.go:257`) |
| `ActivityQuest.ActivityQuest` | `ActivityQuests` | `ID` | `loadActivityQuests` (`activity.go:278`) |
| `ActivityQuest.ActivityQuestReward` | `ActivityQuestRewards` | `ID` | `loadActivityQuests` (`activity.go:303`) |
| `ActivityRegular.ActivityRegular` | `ActivityRegulars` | `ID` | `loadActivityRegulars` (`activity.go:325`) |
| `ActivityRegular.ActivityRegularPool` | `ActivityRegularPools` | `ID` | `loadActivityRegulars` (`activity.go:341`) |
| `ActivityTurntable.ActivityTurntable` | `ActivityTurntables` | `ID` | `loadActivityTurntables` (`activity.go:361`) |
| `ActivityTurntable.TurntablePool` | `ActivityTurntablePools` | `ID` | `loadActivityTurntables` (`activity.go:381`) |
| `ActivityTurntable.TurntableReward` | `ActivityTurntableRewards` | `ID` | `loadActivityTurntables` (`activity.go:401`) |
| `ActivityGift.ActivityGift` | `ActivityGifts` | `ID` | `loadActivityGifts` (`activity.go:426`) |
| `ActivityInvite.ActivityInvite` | `ActivityInvites` | `ID` | `loadActivityInvites` (`activity.go:447`) |
| `ActivityInvite.ActivityInviteQuest` | `ActivityInviteQuests` | `ID` | `loadActivityInvites` (`activity.go:459`) |
| `Cooking.CookFood` | `LifeRecipes[LifeTypeCooking]` | `ID` | `loadLifeRecipes` (`life.go:136`, `life.go:187`) |
| `Fishing.FishingInfo` | `LifeRecipes[LifeTypeFishing]` | `ID` | `loadLifeRecipes` (`life.go:137`, `life.go:187`) |
| `Make.MakeItem` | `LifeRecipes[LifeTypeMaking]` | `ID` | `loadLifeRecipes` (`life.go:138`, `life.go:187`) |
| `Handicraft.HandicraftItem` | `LifeRecipes[LifeTypeHandicraft]` | `ID` | `loadLifeRecipes` (`life.go:139`, `life.go:187`) |
| `Spin.SpinItem` | `LifeRecipes[LifeTypeSewing]` | `ID` | `loadLifeRecipes` (`life.go:140`, `life.go:187`) |
| `LifeGather.LifeGatherItem` | `LifeRecipes[LifeTypeGathering]` | `ID` | `loadLifeRecipes` (`life.go:141`, `life.go:187`) |
| `Cooking.CookLevel` | `LifeLevels[LifeTypeCooking]` | `ID` | `loadLifeLevels` (`life.go:148`, `life.go:233`) |
| `Fishing.FishingLevel` | `LifeLevels[LifeTypeFishing]` | `ID` | `loadLifeLevels` (`life.go:149`, `life.go:233`) |
| `Make.MakeLevel` | `LifeLevels[LifeTypeMaking]` | `ID` | `loadLifeLevels` (`life.go:150`, `life.go:233`) |
| `Handicraft.HandicraftLevel` | `LifeLevels[LifeTypeHandicraft]` | `ID` | `loadLifeLevels` (`life.go:151`, `life.go:233`) |
| `Spin.SpinLevel` | `LifeLevels[LifeTypeSewing]` | `ID` | `loadLifeLevels` (`life.go:152`, `life.go:233`) |
| `LifeGather.LifeGather` | `LifeLevels[LifeTypeGathering]` | `ID` | `loadLifeLevels` (`life.go:153`, `life.go:233`) |
| `Cooking.CookSpell` | `LifeSpells[LifeTypeCooking]` | `ID` | `loadLifeSpells` (`life.go:157`, `life.go:278`) |
| `Fishing.FishingSpell` | `LifeSpells[LifeTypeFishing]` | `ID` | `loadLifeSpells` (`life.go:158`, `life.go:278`) |
| `Make.MakeSpell` | `LifeSpells[LifeTypeMaking]` | `ID` | `loadLifeSpells` (`life.go:159`, `life.go:278`) |
| `Handicraft.HandicraftSpell` | `LifeSpells[LifeTypeHandicraft]` | `ID` | `loadLifeSpells` (`life.go:160`, `life.go:278`) |
| `Spin.SpinSpell` | `LifeSpells[LifeTypeSewing]` | `ID` | `loadLifeSpells` (`life.go:161`, `life.go:278`) |
| `LifeGather.LifeGatherSpell` | `LifeSpells[LifeTypeGathering]` | `ID` | `loadLifeSpells` (`life.go:162`, `life.go:278`) |

### 4.4 Text Section and Row Set Entry Points (4 items)

| Data source | Tables field | Primary key | Loading function |
| --- | --- | --- | --- |
| Text section `StringItemText` | `Items[].Name`, `Characters[].Name`, `localizedItemNames`, `localizedCharacterNames` | `ID` | `textMapFromRows` (`gamedata.go:2474-2497`), `loadLanguageNames` (`gamedata.go:2325-2349`) |
| Text section `StringScene` | `Scenes[].DisplayName`, `localizedSceneNames` | `ID` | `textMapFromRows` (`gamedata.go:2474-2497`), `loadLanguageNames` (`gamedata.go:2325-2349`) |
| Scene row set `SceneRows` | `SceneConfigs` | `ID` | `protocolDataSceneAsset` (`scenes.go:70-94`) |
| Mini-game row set `MiniGameRows` | `MiniGames` | `ID` | `protocolDataSceneAsset` (`scenes.go:95-103`) |

The `texts` section recognizes languages dynamically from `<language>.StringItemText` and `<language>.StringScene` without a hardcoded list; the unprefixed tables are the default names, and the 1.2.0 container uses English as that default

## 5. Key Call Chains and State Machine

### 5.1 Fixed Loading Order of `warm` (`gamedata.go:631-660`)

| Order | Call | Definition location |
| --- | --- | --- |
| 1 | `loadItems` | `gamedata.go:632`, implemented at `gamedata.go:782` |
| 2 | `loadCharacters` | `gamedata.go:633`, implemented at `gamedata.go:803` |
| 3 | `loadCharacterAchieveRewards` | `gamedata.go:634`, implemented at `gamedata.go:833` |
| 4 | `loadWeapons` | `gamedata.go:635`, implemented at `gamedata.go:858` |
| 5 | `loadArmors` | `gamedata.go:636`, implemented at `gamedata.go:885` |
| 6 | `loadFashions` | `gamedata.go:637`, implemented at `gamedata.go:911` |
| 7 | `loadPosters` | `gamedata.go:638`, implemented at `gamedata.go:938` |
| 8 | `loadGachas` | `gamedata.go:639`, implemented at `gamedata.go:950` |
| 9 | `loadShops` | `gamedata.go:640`, implemented at `gamedata.go:1038` |
| 10 | `loadScenes` | `gamedata.go:641`, implemented at `gamedata.go:1162` |
| 11 | `loadHeads` | `gamedata.go:642`, implemented at `gamedata.go:2128` |
| 12 | `loadLocalizedNames` | `gamedata.go:676`, implemented at `gamedata.go:2249` |
| 13 | `loadQuickObtaining` | `gamedata.go:644`, implemented at `gamedata.go:1542` |
| 14 | `loadUnlockLists` | `gamedata.go:645`, implemented at `gamedata.go:1597` |
| 15 | `loadLevelRules` | `gamedata.go:646`, implemented at `gamedata.go:1939` |
| 16 | `loadAreas` | `gamedata.go:647`, implemented at `gamedata.go:1970` |
| 17 | `buildLaplaceTreeNodes` | `gamedata.go:648`, implemented at `laplace_tree.go:257` |
| 18 | `loadGlobalConfig` | `gamedata.go:649`, implemented at `gamedata.go:1217` |
| 19 | `loadBattlePasses` | `gamedata.go:650`, implemented at `gamedata.go:1235` |
| 20 | `loadTeamModes` | `gamedata.go:651`, implemented at `gamedata.go:1291` |
| 21 | `loadTreasureBoxes` | `gamedata.go:652`, implemented at `gamedata.go:1329` |
| 22 | `loadDungeons` | `gamedata.go:653`, implemented at `gamedata.go:1363` |
| 23 | `loadAbyssTables` | `gamedata.go:654`, implemented at `gamedata.go:1388` |
| 24 | `loadFishInfos` | `gamedata.go:655`, implemented at `gamedata.go:1425` |
| 25 | `loadWeathers` | `gamedata.go:656`, implemented at `gamedata.go:1347` |
| 26 | `loadSceneConfigs` | `gamedata.go:657`, implemented at `scenes.go:45` |
| 27 | `loadLifeTables` | `gamedata.go:658`, implemented at `life.go:165` |
| 28 | `loadActivityTables` | `gamedata.go:659`, implemented at `activity.go:212` |

### 5.2 Dependency Constraints

| Constraint | Source basis |
| --- | --- |
| `loadDescriptorFiles` runs before `warm`; otherwise `sheetSchema` cannot look up descriptors in `t.files` | `gamedata.go:606-612`, `gamedata.go:690` |
| `loadLocalizedNames` runs after `loadItems`, `loadCharacters`, and `loadScenes`, writing default names and calling `loadLanguageNames` to build the multilingual indexes | `gamedata.go:665-676`, `gamedata.go:2259-2268`, `gamedata.go:2325-2349` |
| `loadUnlockLists` runs after `loadItems`, reading `BagItemTag` of `Items` to build the cosmetic item list | `gamedata.go:632`, `gamedata.go:645`, `gamedata.go:1615-1623` |
| Inside `loadUnlockLists`, the Wishing Tree main table and info table are loaded first, then root nodes are computed from `RelateBoxID == 0` | `gamedata.go:1629-1686` |
| Inside `loadUnlockLists`, `loadMoonStone` and `loadAbilities` are called in sequence | `gamedata.go:1687-1688` |
| `loadAchieveQuests` runs after the `Achieve.Achieve` conditions are loaded, and both AchieveQuest sheets only register reward pool IDs during this warm-up | `gamedata.go:1848`, `gamedata.go:1883-1918` |
| `loadMoonStone` first builds `unlockByID` and `questByID` from `StoneAreaData`, then reads `StoneUnlockData` and `StoneRewardQuestData` | `gamedata.go:2010-2011`, `gamedata.go:2040`, `gamedata.go:2071` |
| `loadAreas` first builds `maxByLevelID`, then uses `AreaData` to write `AreaMaxLevels` | `gamedata.go:1975-1985`, `gamedata.go:1993-2001` |
| When reading `Shop.Grid`, `loadShops` accesses `Shop.Pool` through `shopPoolWishlist`; both tables are served by the same cache | `gamedata.go:1055-1092`, `gamedata.go:1142` |
| At runtime `BreakTiers` gets `LevelRules` by `Characters[charID].RuleID`; the lookup happens after preheat | `gamedata.go:1920-1926` |

```mermaid
graph TD
    A[LoadProtocolData constructs Tables] --> B[Empty initializes map tables]
    B --> C[loadDescriptorFiles compiles cfg_descriptors]
    C --> D[warmWithWarnings sets loading to true]
    D --> E[warm preheats in 28 steps]
    E --> F[loadItems, loadCharacters, and loadScenes precede loadLocalizedNames]
    F --> G[loadUnlockLists reads Items and calls loadMoonStone and loadAbilities]
    G --> H[loadAreas builds the AreaLevelData map before reading AreaData]
    H --> I[loadLifeTables and loadActivityTables fill cross-file indexes]
    I --> J[loading is reset and the count is read through LoadWarnings]
```

### 5.3 `LoadSheet` Cache First-Access Sequence (`gamedata.go:714-755`)

```mermaid
sequenceDiagram
    participant L as Caller
    participant T as Tables
    participant P as protocoldata
    L->>T: LoadSheet(excelName, sheetName)
    T->>T: mu.RLock checks sheetCache
    alt cache hit
        T-->>L: return cached row map
    else cache miss
        T->>T: mu.Lock double-check
        T->>P: TableRows(Excel.Sheet)
        T->>T: sheetSchema parses datas descriptor
        T->>P: RowToMessage decodes row by row
        T->>T: index by ID and write to sheetCache
        T-->>L: return newly decoded row map
    end
```

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Participant | Execution location | Concurrency note |
| --- | --- | --- |
| `warm` and the 28 loading entry points | `LoadProtocolData` caller goroutine | Executes serially in the order of `gamedata.go:632-659` |
| `LoadSheet` read path | Any business caller | Looks up the cache under `mu.RLock` and can run in parallel (`gamedata.go:716-718`) |
| `LoadSheet` decode path | First caller with a miss | Double-checks and decodes under `mu.Lock`; different sub-tables are briefly serialized (`gamedata.go:728-754`) |
| `recordLoadWarning` | Load-failure path | Atomic counter `loadWarnings.Add(1)` (`gamedata.go:766`) |
| `LoadWarnings` | Any caller | Atomically reads `loadWarnings.Load()` (`gamedata.go:775-780`) |

### 6.2 Lock Ordering

| Order | Operation | Location |
| --- | --- | --- |
| 1 | `mu.RLock()` → look up `sheetCache[cacheKey]` → `RUnlock()` | `gamedata.go:716-718` |
| 2 | `mu.Lock()` → second lookup of `sheetCache` → `TableRows` → `sheetSchema` → decode row by row → write `sheetCache` → `Unlock` (defer) | `gamedata.go:728-754` |
| 3 | `loading.Store(true)` → `warm` → `defer loading.Store(false)` | `gamedata.go:623-625` |

In the source, `mu` guards only `sheetCache`; each index map is written by a single goroutine during preheat and is read by query callers after loading completes

### 6.3 Atomic Flags and Counters

| State | Type | Location | Set and read points |
| --- | --- | --- | --- |
| `loading` | `atomic.Bool` | `gamedata.go:335` | `Store(true)` at `gamedata.go:623`, `Store(false)` at `gamedata.go:624`, `Load` at `gamedata.go:763` |
| `loadWarnings` | `atomic.Int64` | `gamedata.go:340` | `Add(1)` at `gamedata.go:766`, `Load` at `gamedata.go:779` |

### 6.4 Invariants

| Invariant | Implementation |
| --- | --- |
| Concurrent first access to the same sub-table decodes only once | The read-lock fast path and the second check under the write lock share `sheetCache` (`gamedata.go:716-732`), tested in `gamedata_test.go:143-182` |
| A sub-table that fails to load is not written to the cache | An error from `sheetSchema` or `RowToMessage` returns immediately, and the cache write happens only after the loop succeeds (`gamedata.go:737-754`) |
| Decode failures during preheat count as warnings; those at runtime do not | `recordLoadWarning` checks `loading.Load()` first (`gamedata.go:762-768`) |
| A missing sub-table produces no warning count | `loadProtocolDataSheet` returns `os.ErrNotExist` directly when `TableRows` misses, without calling `recordLoadWarning` (`gamedata.go:733-736`) |
| Duplicate-key overwrite order is independent of map iteration order | `sortedSheetIDs` sorts by ascending ID (`gamedata.go:1588-1595`) and is used for weapons, armor, fashions, global config, team modes, areas, the Laplace Tree, and reward quests (`gamedata.go:866`, `gamedata.go:893`, `gamedata.go:919`, `gamedata.go:1225`, `gamedata.go:1299`, `gamedata.go:1976`, `gamedata.go:1993`, `gamedata.go:2015`, `gamedata.go:2075`) |
| A `nil` receiver returns zero values in guarded query methods | `FindDungeon`, `FindAbyssSeason`, `FindAbyssStage`, `FindFishInfo`, `FindCharacterAchieveReward`, and `ItemTagForID` all check `t == nil` first (`gamedata.go:1451`, `gamedata.go:1462`, `gamedata.go:1473`, `gamedata.go:1484`, `gamedata.go:1495`, `gamedata.go:2202`) |

To be confirmed: methods such as `GlobalInt` (`gamedata.go:1184`), `AreaMaxLevel` (`gamedata.go:1966`), `QuickRewardNum` (`gamedata.go:1528`), and `PoolRewards` (`gamedata.go:1865`) read receiver fields directly, and no nil check was found in their bodies; callers need to ensure the receiver is non-nil

## 7. Related Tests and Acceptance Commands

The test files are `internal/gamedata/gamedata_test.go`, `internal/gamedata/laplace_tree_test.go`, and `internal/gamedata/life_level_test.go`; the package name is `gamedata` for all of them, and the container is constructed from an external container by `protocoldata.LoadFromEnv()` (`gamedata_test.go:1-4`, `gamedata_test.go:189-200`)

| Test function | Verification | Command |
| --- | --- | --- |
| `TestEmptyTablesTagMapping` | Empty-table maps are empty, warnings are 0, `ItemTagForID(101)` falls back to `EBagItemTag_Item`, and `BagItemTagName(9)` returns `EBagItemTag_Currency` | `go test ./internal/gamedata -run TestEmptyTablesTagMapping -count=1` |
| `TestLoadWarningOnCorruptSheet` | Accessing a sub-table with bad rows during preheat returns an error and accumulates one warning | `go test ./internal/gamedata -run TestLoadWarningOnCorruptSheet -count=1` |
| `TestNoWarningOnCleanSheet` | A valid sub-table decodes one row with zero warnings, and `getInt32` reads `Value=2` | `go test ./internal/gamedata -run TestNoWarningOnCleanSheet -count=1` |
| `TestLoadSheetConcurrentFirstAccessDecodesOnce` | 16 goroutines concurrently access an uncached sub-table for the first time; all read one row with no errors | `go test ./internal/gamedata -run TestLoadSheetConcurrentFirstAccessDecodesOnce -count=1` |
| `TestBundledProtocolDataTables` | Preheating the external container produces no warnings; item, character, gacha pool, shop, and scene indexes are non-empty and item tags are correct | `go test ./internal/gamedata -run TestBundledProtocolDataTables -count=1` |
| `TestSceneSpawnPointFallback` | A specified scene returns its own spawn point, an unknown scene falls back to the main city `9999`, and an empty table has no spawn point | `go test ./internal/gamedata -run TestSceneSpawnPointFallback -count=1` |
| `TestBornPointExactLookup` | An exact dungeon born point hits; an unknown ID does not fall back to the main city, while `SceneSpawnPoint` keeps the main-city fallback | `go test ./internal/gamedata -run TestBornPointExactLookup -count=1` |
| `TestBundledDungeonBornPoints` | With an external container, Abyss and element-simulation dungeons return real born coordinates, and an unknown ID returns no main-city coordinates | `go test ./internal/gamedata -run TestBundledDungeonBornPoints -count=1` |
| `TestEmptySafeDegradation` | With empty tables, queries return zero values or `false`; map tables are initialized and warnings are 0 | `go test ./internal/gamedata -run TestEmptySafeDegradation -count=1` |
| `TestBundledSceneSpawnAndNewTables` | Main-city spawn coordinates, global config `Player_Level_Max=50`, and Battle Pass, team mode, and weather indexes are non-empty | `go test ./internal/gamedata -run TestBundledSceneSpawnAndNewTables -count=1` |
| `TestBundledStaticPlayTables` | Specific field values of dungeon, abyss season, abyss stage, and fish indexes | `go test ./internal/gamedata -run TestBundledStaticPlayTables -count=1` |
| `TestBundledActivityTables` | 12 activity indexes are non-empty; sign-in, quest, capsule-toy, gift bundle, and invitation config fields are correct, and type filtering takes effect | `go test ./internal/gamedata -run TestBundledActivityTables -count=1` |
| `TestLifeTablesEmptySafe` | With empty tables, recipe, level, and skill queries return zero values | `go test ./internal/gamedata -run TestLifeTablesEmptySafe -count=1` |
| `TestBundledLifeTables` | Recipe, level, and skill indexes for six life professions are non-empty; cooking recipe outputs and ingredients are correct | `go test ./internal/gamedata -run TestBundledLifeTables -count=1` |
| `TestLaplaceTreeNodesLookup` | Laplace Tree nodes return rewards by page and cell; a node with no reward returns empty | `go test ./internal/gamedata -run TestLaplaceTreeNodesLookup -count=1` |
| `TestBuildLaplaceTreeNodes` | 204 reward rows are grouped into 195 nodes; keys and items are non-zero, rewards are in ascending `ItemID` order, and repeated builds keep the same count | `go test ./internal/gamedata -run TestBuildLaplaceTreeNodes -count=1` |
| `TestLifeLevelQuestsParsed` | Levels in the six level tables are ascending; except for gathering, level achievement conditions are parsed and mapped to `Achieves` rows | `go test ./internal/gamedata -run TestLifeLevelQuestsParsed -count=1` |

| Command | Purpose |
| --- | --- |
| `go test ./internal/gamedata -v` | Runs all tests in the package |
| `go test ./internal/gamedata -race -v` | Runs all tests in the package with race detection, covering the concurrent first-access path |
