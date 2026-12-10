# 静态表核心加载器

> 覆盖源码：`internal/gamedata/gamedata.go`
> 核对基线：`5f1717e`
> 最后核对：2026-12-07

## 1. 模块定位与职责边界

本模块提供静态游戏配置表的内存加载器：`Tables` 保存描述符、行缓存和核心玩法索引，启动路径调用 `LoadProtocolData` 并预热全部索引（`gamedata.go:314-318`、`gamedata.go:590-614`）。`warm` 按固定顺序调用 28 个加载入口（`gamedata.go:628-660`、`gamedata.go:315-318`）。

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 构造空索引容器 | `gamedata.go:527-588` | `Empty` 初始化映射表与缓存，`CharacterOrder`、`GachaOrder`、`ShopOrder` 等切片保持零值 |
| 从容器构造并预热 | `gamedata.go:597-614` | `LoadProtocolData` 校验 `CfgDescriptors`，编译描述符后调用 `warmWithWarnings` |
| 描述符编译转调 | `gamedata.go:667-669` | `loadDescriptorFiles` 调用 `protocoldata.DescriptorFiles`，与协议注册表共用依赖解析 |
| 子表加载与缓存 | `gamedata.go:676-755` | `LoadSheet` 转调 `loadProtocolDataSheet`，按 `Excel.Sheet` 键缓存动态消息行 |
| 核心表索引 | `gamedata.go:782-1489`、`gamedata.go:1542-1565`、`gamedata.go:1939-2003`、`gamedata.go:2099-2139` | 道具、角色、装备、抽卡、商店、场景、副本、深渊、钓鱼、等级规则、区域、能力等索引 |
| 扩展表索引 | `gamedata.go:1597-1811`、`scenes.go:45-63`、`life.go:165-184`、`activity.go:212-220` | 由 `warm` 调用的跨文件加载器填充解锁列表、场景出生点、生活职业与活动索引 |
| 查询入口 | `gamedata.go:199-209`、`gamedata.go:1184-1208`、`gamedata.go:1277-1289`、`gamedata.go:1450-1512`、`gamedata.go:1528-1540`、`gamedata.go:1865-1906`、`gamedata.go:1920-1936`、`gamedata.go:1966-1968`、`gamedata.go:2201-2210` | 按 ID 或复合键返回定义，缺失时返回零值与 `false` 或默认参数 |
| 加载告警计数 | `gamedata.go:762-780` | `recordLoadWarning` 只在预热阶段统计子表解码失败，`LoadWarnings` 读取计数 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不处理 MsgID 与协议消息路由 | 本文件 import 列表为 `fmt`、`log`、`math`、`os`、`sort`、`strconv`、`strings`、`sync`、`sync/atomic` 与 protobuf 反射包，无 MsgID 常量与消息结构体（`gamedata.go:8-24`） |
| 不持久化索引 | 所有索引字段是内存 map、切片与原子计数，`Empty` 只做 make 初始化（`gamedata.go:319-426`、`gamedata.go:527-588`） |
| 不实现描述符依赖解析 | `loadDescriptorFiles` 转调 `protocoldata.DescriptorFiles`（`gamedata.go:667-669`） |
| 不解析场景出生点与小游戏行 | `loadSceneConfigs` 定义在 `scenes.go:45-51`，读取 `protocoldata.SceneRows` 与 `MiniGameRows`（`scenes.go:72`、`scenes.go:96`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `protocoldata` | 容器提供 `CfgDescriptors`、`TableRows`、`Texts`、`SceneRows`、`MiniGameRows` 五类数据入口 | `gamedata.go:602`、`gamedata.go:733`、`gamedata.go:2180`、`scenes.go:72`、`scenes.go:96` |
| `protoreflect` / `dynamicpb` / `protoregistry` | 描述符查找、消息名拼接与行解码由 protobuf 反射包完成 | `gamedata.go:19-21`、`gamedata.go:688-706`、`gamedata.go:742-752` |
| 业务调用方 | 本文件未 import `internal/game`，调用方在包外读取 `*Tables` 字段 | `gamedata.go:8-24` |

## 2. 核心数据结构与持久化

### 2.1 `Tables` 完整字段表（`gamedata.go:319-429`，共 83 字段）

描述符、缓存与计数

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `files` | `*protoregistry.Files` | `cfg_descriptors` 段 | `sheetSchema` 用 `FindDescriptorByName` 定位消息描述符（`gamedata.go:690`） |
| `protocolData` | `*protocoldata.Data` | `LoadProtocolData` 入参 | `LoadSheet` 取行集、文本段取名称（`gamedata.go:611`、`gamedata.go:733`、`gamedata.go:2145`） |
| `mu` | `sync.RWMutex` | 无（内存状态） | 保护 `sheetCache` 的读写（`gamedata.go:716-718`、`gamedata.go:728-729`） |
| `sheetCache` | `map[string]map[int32]*dynamicpb.Message` | `LoadSheet` 解码结果 | 以 `Excel.Sheet` 为键缓存行映射（`gamedata.go:715`、`gamedata.go:753`） |
| `localizedItemNames` | `map[string]map[uint32]string` | `<语言>.StringItemText` | 按小写语言标签索引道具 ID 名称（`gamedata.go:334`、`gamedata.go:2354-2362`） |
| `localizedCharacterNames` | `map[string]map[uint32]string` | `<语言>.StringItemText` | 按 `NameID` 解析后索引角色 ID 名称（`gamedata.go:335`、`gamedata.go:2380-2399`） |
| `localizedSceneNames` | `map[string]map[uint32]string` | `<语言>.StringScene` | 按场景 `TextID` 解析后索引场景 ID 名称（`gamedata.go:336`、`gamedata.go:2367-2375`） |
| `loading` | `atomic.Bool` | 无（内存状态） | 标记预热阶段，决定是否计告警（`gamedata.go:623-625`、`gamedata.go:763`） |
| `loadWarnings` | `atomic.Int64` | 无（内存状态） | 统计预热期子表解码失败次数（`gamedata.go:766`、`gamedata.go:775-780`） |

道具、角色与装备索引

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `Items` | `map[uint32]ItemDef` | `Item.Item` | 道具定义，`Name` 由文本段回填（`gamedata.go:783-801`、`gamedata.go:2152-2160`） |
| `Characters` | `map[uint32]CharacterDef` | `Character.Character` | 角色静态模板，`Name` 按 `NameID` 从 `StringItemText` 回填（`gamedata.go:836-864`、`gamedata.go:2288-2306`） |
| `CharacterOrder` | `[]uint32` | `Character.Character` | 角色 ID 升序列表（`gamedata.go:828-830`） |
| `CharacterAchieveRewards` | `map[uint32]CharacterAchieveRewardDef` | `Character.CharacterAchieveReward` | 角色纪念章奖励配置（`gamedata.go:833-856`） |
| `Weapons` | `map[uint32]WeaponDef` | `Weapon.Weapon` | 按武器 ID 索引（`gamedata.go:858-883`） |
| `WeaponByItemID` | `map[uint32]WeaponDef` | `Weapon.Weapon` | 按 `ItemID` 反向索引，非零才写入（`gamedata.go:878-881`） |
| `Armors` | `map[uint32]ArmorDef` | `Armor.Armor` | 按防具 ID 索引（`gamedata.go:885-909`） |
| `ArmorByItemID` | `map[uint32]ArmorDef` | `Armor.Armor` | 按 `ItemID` 反向索引（`gamedata.go:903-907`） |
| `Fashions` | `map[uint32]FashionDef` | `Fashion.FashionInfo` | 按时装 ID 索引（`gamedata.go:911-936`） |
| `FashionByItemID` | `map[uint32]FashionDef` | `Fashion.FashionInfo` | 按 `ItemID` 反向索引（`gamedata.go:931-934`） |
| `Posters` | `map[uint32]bool` | `Poster.Poster` | 海报 ID 存在性集合（`gamedata.go:938-948`） |
| `Heads` | `[]uint32` | `Head.Head` | 头饰 ID 升序列表（`gamedata.go:2128-2139`） |

抽卡、商店与场景索引

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `Gachas` | `map[uint32]GachaDef` | `Gacha.Info` | 卡池基础配置（`gamedata.go:951-982`） |
| `GachaOrder` | `[]uint32` | `Gacha.Info` | 卡池 ID 升序列表（`gamedata.go:979-981`） |
| `GachaPoolLinks` | `map[uint32][]uint32` | `Gacha.Pool` | `Items.FreeGachaPoolID` 列表（`gamedata.go:984-1006`） |
| `GachaRewardPools` | `map[uint32][]GachaRewardEntry` | `Gacha.RewardPool` | 奖池候选条目（`gamedata.go:1008-1035`） |
| `Shops` | `map[uint32]ShopDef` | `Shop.Info` | 商店元数据（`gamedata.go:1039-1053`） |
| `ShopOrder` | `[]uint32` | `Shop.Info` | 商店 ID 升序列表（`gamedata.go:1050-1052`） |
| `ShopGrids` | `map[uint32][]ShopGridDef` | `Shop.Grid`、`Shop.Pool` | 货架格子，愿望单字段由商品池补入（`gamedata.go:1055-1092`、`gamedata.go:1138-1160`） |
| `ShopPools` | `map[uint32][]ShopPoolItemDef` | `Shop.Pool` | 商品池条目与首个货币项价格（`gamedata.go:1094-1130`） |
| `Scenes` | `map[uint32]SceneDef` | `Scene.Scene`、`StringScene` | 场景配置，`DisplayName` 由文本段回填（`gamedata.go:1162-1179`、`gamedata.go:2162-2170`） |
| `QuickObtaining` | `map[uint32][]QuickTier` | `QuickObtaining.QuickObtaining` | 按道具 ID 存等级档位（`gamedata.go:1542-1565`） |

解锁、规则与剧情索引

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `UnlockFunctions` | `[]uint32` | `PlayerUnlock.PlayerUnlock` | 全解锁功能 ID 列表（`gamedata.go:1598`） |
| `ExpressionIDs` | `[]uint32` | `Expression.Expression` | 表情 ID 列表（`gamedata.go:1599`） |
| `ActionIDs` | `[]uint32` | `Action.ActionInfo` | 互动动作 ID 列表（`gamedata.go:1600`） |
| `FlagIDs` | `[]uint32` | `Flag.Flag` | 旗标 ID 列表（`gamedata.go:1601`） |
| `CosmeticItemIDs` | `[]uint32` | `Fashion.FashionInfo`、`Umbrella.Umbrella`、`Pendant.Pendant`、`Item.Item` | 外观类道具 ID 去重列表，道具表按 `BagItemTag` 取 `33/39/42/44`（`gamedata.go:1603-1624`） |
| `LevelRules` | `map[uint32][]BreakTier` | `Character.LevelRule` | 按规则 ID 存突破档位，档位按 `TopLevel` 升序（`gamedata.go:1939-1961`） |
| `AreaMaxLevels` | `map[uint32]uint32` | `Area.AreaLevelData`、`Area.AreaData` | 区域装置最高等级（`gamedata.go:1970-2003`） |
| `GatherRewards` | `map[uint32]RewardItem` | `Gather.GatherReward` | 采集奖励，取首个有效 `ItemID`（`gamedata.go:1689-1706`） |
| `StoryQuestIDs` | `map[uint32]uint32` | `Story.Story` | 剧情 ID 到任务 ID 映射（`gamedata.go:1707-1716`） |
| `StoryChapters` | `[]StoryChapterDef` | `Story.StoryChapter` | 章节与剧情 ID 列表，按 `ChapterID` 升序（`gamedata.go:1717-1728`） |
| `QuestConditions` | `map[uint32][]uint32` | `Quest.Quest`、`Quest.ConditionSetGroup` | 任务条件 ID 列表（`gamedata.go:1729-1746`） |
| `Quests` | `map[uint32]QuestMeta` | `Quest.Quest` | 任务元数据与同组下一环 ID（`gamedata.go:1729-1768`） |
| `Achieves` | `map[uint32]AchieveCond` | `Achieve.Achieve` | 成就或任务条件元数据（`gamedata.go:1769-1785`） |
| `AchieveQuests` | `map[uint32]AchieveQuestDef` | `AchieveQuest.AchieveQuest` | 按 `AchieveGroupID` 索引整组奖励池 `RewardID`（`gamedata.go:1884-1896`） |
| `AchieveQuestGroups` | `map[uint32]AchieveQuestGroupDef` | `AchieveQuest.AchieveQuestGroup` | 按行 ID 索引单条成就与奖励池引用（`gamedata.go:1860-1917`） |
| `AchieveRewardPools` | `map[uint32]uint32` | `AchieveQuest.AchieveQuestGroup` | 条件 ID 到奖励池 ID 的直接映射（`gamedata.go:1905-1913`） |
| `WorldLevelAchieves` | `[]uint32` | `Level.WorldLevel` | `WorldLevelInfo.AchieveID` 去重升序列表（`gamedata.go:1793-1810`） |
| `MaxPlayerLevel` | `uint32` | `Level.PlayerLevel` | 行 ID 最大值（`gamedata.go:1786-1792`） |
| `MaxWorldLevel` | `uint32` | `Level.WorldLevel` | `Level` 字段最大值（`gamedata.go:1793-1801`） |

星云树、祈愿树与能力索引

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `BlessTreeIDs` | `[]uint32` | `BlessingTree.BlessingTree` | 祈愿树 ID 升序列表（`gamedata.go:1629-1649`） |
| `BlessTrees` | `map[uint32]BlessTreeDef` | `BlessingTree.BlessingTree` | 主表配置，`RootBoxIDs` 由子节点计算得出（`gamedata.go:1630-1645`、`gamedata.go:1676-1686`） |
| `BlessTreeNodes` | `map[uint32]map[uint32]BlessTreeNodeDef` | `BlessingTree.BlessingTreeInfo` | 按树 ID 与 `BoxID` 索引节点（`gamedata.go:1650-1675`） |
| `BadgeAreas` | `map[uint32]BadgeAreaDef` | `MoonStone.StoneAreaData` | 按 `SceneID` 索引区域页（`gamedata.go:2006-2036`） |
| `BadgeAreaOrder` | `[]uint32` | `MoonStone.StoneAreaData` | 区域 `SceneID` 升序列表（`gamedata.go:2029`、`gamedata.go:2037`） |
| `BadgeNodes` | `map[uint32]map[uint32]BadgeNodeDef` | `MoonStone.StoneUnlockData` | 按区域与 `BoxID` 索引节点（`gamedata.go:2040-2070`） |
| `BadgeAchieveItem` | `map[uint32]uint32` | `MoonStone.StoneRewardQuestData` | 成就条件 ID 到奖励道具 ID 映射（`gamedata.go:2071-2092`） |
| `BadgeUnlockAchieves` | `[]uint32` | `MoonStone.StoneUnlockData`、`MoonStone.StoneRewardQuestData` | 解锁成就条件 ID 升序列表（`gamedata.go:2055-2058`、`gamedata.go:2082-2096`） |
| `AbilityLevels` | `map[uint32]map[uint32]AbilityLevelDef` | `Ability.Ability` | 按能力 ID 与等级索引消耗与奖励（`gamedata.go:2099-2126`） |
| `LaplaceTreeNodes` | `map[LaplaceTreeNode][]RewardItem` | `laplace_tree.go` 的 `laplaceTreeRewardRows` 切片 | 按页与格复合键索引奖励（`laplace_tree.go:45-250`、`laplace_tree.go:257-277`） |

全局、玩法与副本索引

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `GlobalConfig` | `map[string]string` | `GlobalConfig.Config` | 按 `Key` 存逗号连接的 `Values`（`gamedata.go:1217-1233`） |
| `BattlePasses` | `map[uint32]*BattlePassDef` | `BattlePass.BattlePass` | 战令配置与等级奖励（`gamedata.go:1235-1270`） |
| `TeamModes` | `map[uint32]*TeamModeDef` | `TeamGameplay.Mode` | 按子模式 ID 与主模式 ID 存配置（`gamedata.go:1291-1327`） |
| `TreasureBoxes` | `map[uint32]*TreasureBoxDef` | `TreasureBox.TreasureBox` | `RelateID` 同时作为 `RewardPoolID`（`gamedata.go:1329-1345`） |
| `Dungeons` | `map[uint32]DungeonDef` | `Dungeon.Dungeon` | 副本静态配置（`gamedata.go:1363-1381`） |
| `AbyssSeasons` | `map[uint32]AbyssSeasonDef` | `Abyss.AbyssSeason` | 深渊赛季配置（`gamedata.go:1388-1403`） |
| `AbyssStages` | `map[uint32]AbyssStageDef` | `Abyss.AbyssStage` | 深渊关卡与四个编队副本 ID（`gamedata.go:1404-1417`） |
| `FishInfos` | `map[uint32]FishInfoDef` | `Fishing.FishingInfo` | 鱼类尺寸与图鉴配置（`gamedata.go:1425-1445`） |
| `Weathers` | `[]uint32` | `Weather.Weather` | 天气 ID 升序列表（`gamedata.go:1347-1358`） |
| `SceneConfigs` | `map[uint32]*SceneConfigEntry` | `protocoldata.SceneRows` | 场景与副本出生点配置（`scenes.go:70-94`），`BornPoint` 按编号精确取 `Borns[0]`（`scenes.go:189-193`） |
| `MiniGames` | `map[uint32]*MiniGameConfigEntry` | `protocoldata.MiniGameRows` | 小游戏与所属场景（`scenes.go:95-103`） |

活动与生活职业索引

| 字段 | 类型 | 来源表 | 用途 |
| --- | --- | --- | --- |
| `Activities` | `map[uint32]ActivityDef` | `Activity.Activity` | 活动主表与时间窗（`activity.go:222-254`） |
| `ActivitySigns` | `map[uint32]ActivitySignDef` | `ActivitySign.ActivitySign` | 签到天数与奖励（`activity.go:256-275`） |
| `ActivityQuests` | `map[uint32]ActivityQuestDef` | `ActivityQuest.ActivityQuest` | 活动任务成就节点（`activity.go:277-302`） |
| `ActivityQuestRewards` | `map[uint32][]ActivityQuestProgressRewardDef` | `ActivityQuest.ActivityQuestReward` | 进度奖励列表（`activity.go:303-321`） |
| `ActivityRegulars` | `map[uint32]ActivityRegularDef` | `ActivityRegular.ActivityRegular` | 常驻活动配置（`activity.go:324-340`） |
| `ActivityRegularPools` | `map[uint32][]ActivityRegularAchieveDef` | `ActivityRegular.ActivityRegularPool` | 常驻活动成就池（`activity.go:341-357`） |
| `ActivityTurntables` | `map[uint32]ActivityTurntableDef` | `ActivityTurntable.ActivityTurntable` | 扭蛋主表（`activity.go:360-380`） |
| `ActivityTurntablePools` | `map[uint32][]ActivityTurntablePoolItemDef` | `ActivityTurntable.TurntablePool` | 扭蛋池条目（`activity.go:381-400`） |
| `ActivityTurntableRewards` | `map[uint32]ActivityTurntableRewardDef` | `ActivityTurntable.TurntableReward` | 扭蛋进度奖励（`activity.go:401-422`） |
| `ActivityGifts` | `map[uint32]ActivityGiftDef` | `ActivityGift.ActivityGift` | 活动礼包（`activity.go:425-444`） |
| `ActivityInvites` | `map[uint32]ActivityInviteDef` | `ActivityInvite.ActivityInvite` | 邀请活动配置（`activity.go:446-458`） |
| `ActivityInviteQuests` | `map[uint32][]ActivityInviteQuestDef` | `ActivityInvite.ActivityInviteQuest` | 邀请活动任务链（`activity.go:459-475`） |
| `LifeRecipes` | `map[int32]map[uint32]*LifeRecipeDef` | 六张配方表，见 `life.go:135-142` | 按 `LifeType` 与配方 ID 索引（`life.go:186-225`） |
| `LifeLevels` | `map[int32]map[uint32]*LifeLevelDef` | 六张等级表，见 `life.go:147-154` | 按 `LifeType` 与等级索引（`life.go:232-275`） |
| `LifeSpells` | `map[int32]map[uint32]*LifeSpellDef` | 六张技能表，见 `life.go:156-163` | 按 `LifeType` 与技能 ID 索引（`life.go:277-315`） |

### 2.2 本文件定义的类型及字段

| 类型 | 行号 | 字段（字段名: 类型） |
| --- | --- | --- |
| `ItemDef` | 38-47 | `ID: uint32`、`TextID: uint32`、`Name: string`、`RelateID: uint32`、`Quality: uint32`、`StackCount: uint32`、`BagItemTag: int32`、`UITag: int32` |
| `CharacterDef` | 52-67 | `ID: uint32`、`Name: string`、`ItemID: uint32`、`RuleID: uint32`、`HatID: uint32`、`HairID: uint32`、`ClothID: uint32`、`OrnID: uint32`、`DefaultWeaponID: uint32`、`SpellIDs: []uint32`、`SexType: int32`、`IsShow: bool`、`CharacterAchieveID: uint32`、`AchieveRewardID: uint32` |
| `CharacterAchieveRewardEntry` | 71-79 | `Num: uint32`、`UIIndex: uint32`、`UnlockItemID: uint32`、`UnlockItemCount: uint32`、`RewardItemID: uint32`、`RewardItemCount: uint32`、`NewRewardPriceType: uint32` |
| `CharacterAchieveRewardDef` | 84-87 | `ID: uint32`、`Items: []CharacterAchieveRewardEntry` |
| `WeaponDef` | 92-98 | `ID: uint32`、`ItemID: uint32`、`Durability: uint32`、`SystemType: int32`、`WeaponType: int32` |
| `ArmorDef` | 103-108 | `ID: uint32`、`ItemID: uint32`、`SystemType: int32`、`EquipType: int32` |
| `FashionDef` | 113-119 | `ID: uint32`、`ItemID: uint32`、`OnlyCharacterID: uint32`、`SexType: int32`、`FashionType: int32` |
| `GachaDef` | 124-145 | `ID: uint32`、`Index: uint32`、`OpeningTime: string`、`ClosingTime: string`、`IsFree: bool`、`Method1ID: uint32`、`ConsumeItem1ID: uint32`、`Method1Count: uint32`、`ConsumeItem1Num: uint32`、`ConsumeItem2ID: uint32`、`Method2Count: uint32`、`ConsumeItem2Num: uint32`、`MaxTimes: uint32`、`CharacterID1: uint32`、`CharacterID2: uint32`、`CharacterID3: uint32`、`OptionalNum: uint32`、`OptionalPoolID: uint32`、`BigGuaranteePoolID: uint32`、`UIGachaType: int32` |
| `GachaRewardEntry` | 150-153 | `ItemID: uint32`、`IsOptional: bool` |
| `ShopDef` | 158-162 | `ID: uint32`、`GridID: uint32`、`ShopType: int32` |
| `ShopGridDef` | 167-179 | `GridID: uint32`、`Index: uint32`、`FirstBuyShopPool: uint32`、`ShopPoolID: uint32`、`BuyMaxCount: int32`、`RefreshType: int32`、`GoodsID: string`、`WishlistPrice: uint32`、`WishlistDiscount: uint32`、`IncreasingID: uint32`、`IsGift: bool` |
| `ShopPoolItemDef` | 184-192 | `ItemID: uint32`、`ItemNum: uint32`、`Index: uint32`、`AddItemID: uint32`、`AddItemNum: uint32`、`CurrencyID: uint32`、`Price: uint32` |
| `SceneDef` | 214-221 | `ID: uint32`、`TextID: uint32`、`SceneName: string`、`DisplayName: string`、`AreaID: uint32`、`SceneType: int32` |
| `BattlePassLevelDef` | 226-230 | `Level: uint32`、`Exp: uint32`、`Rewards: []ItemAmount` |
| `BattlePassDef` | 235-243 | `ID: uint32`、`ShopID: uint32`、`MaxExp: uint32`、`DayQuestID: uint32`、`WeekQuestID: uint32`、`SeasonQuestID: uint32`、`Levels: []BattlePassLevelDef` |
| `TeamModeDef` | 248-255 | `ModeID: uint32`、`SubModeID: uint32`、`PlayMode: int32`、`GameplayID: uint32`、`PlayerMin: uint32`、`PlayerMax: uint32` |
| `TreasureBoxDef` | 260-264 | `ID: uint32`、`RelateID: uint32`、`RewardPoolID: uint32` |
| `DungeonDef` | 269-276 | `ID: uint32`、`DungeonID: uint32`、`SceneID: uint32`、`NeedPlayerLevel: uint32`、`RecommendLv: uint32`、`RewardID: uint32` |
| `AbyssSeasonDef` | 281-288 | `ID: uint32`、`StartTime: string`、`EndTime: string`、`SeasonStage: uint32`、`SeasonAchieve: uint32`、`UnlockDungeonID: uint32` |
| `AbyssStageDef` | 293-296 | `ID: uint32`、`DungeonIDs: []uint32` |
| `FishInfoDef` | 303-312 | `ID: uint32`、`NeedLevel: uint32`、`ItemID: uint32`、`IsShow: bool`、`NewSizeType: int32`、`NewFishClassifyType: int32`、`MinSize: float64`、`MaxSize: float64` |
| `Tables` | 319-426 | 见 2.1 节的 80 个字段 |
| `LaplaceTreeNode` | 431-434 | `Page: uint32`、`Box: uint32` |
| `AbilityLevelDef` | 439-444 | `Level: uint32`、`CostItemID: uint32`、`CostCount: uint32`、`RewardItemID: uint32` |
| `BadgeAreaDef` | 449-455 | `SceneID: uint32`、`ItemID: uint32`、`UnlockItemID: uint32`、`UnlockID: uint32`、`RewardQuestID: uint32` |
| `BadgeNodeDef` | 460-465 | `BoxID: uint32`、`CostItemID: uint32`、`CostCount: uint32`、`UnlockAchieveIDs: []uint32` |
| `BlessTreeNodeDef` | 470-477 | `BoxID: uint32`、`RelateBoxID: uint32`、`CostItemID: uint32`、`CostCount: uint32`、`RewardItemID: uint32`、`RewardItemCount: uint32` |
| `BlessTreeDef` | 482-491 | `ID: uint32`、`OpeningTime: string`、`ClosingTime: string`、`InfoID: uint32`、`Icon: uint32`、`ShopID: uint32`、`NPCID: uint32`、`RootBoxIDs: []uint32` |
| `StoryChapterDef` | 496-499 | `ChapterID: uint32`、`StoryIDs: []uint32` |
| `QuestMeta` | 504-512 | `ID: uint32`、`QuestGroup: uint32`、`NextQuestID: uint32`、`NewType: uint32`、`IsImmedReward: bool`、`RewardID: uint32`、`Conditions: []uint32` |
| `AchieveCond` | 517-522 | `ID: uint32`、`CondType: uint32`、`Params: []uint32`、`CountParam: uint32` |
| `AchieveQuestGroupInfoEntry` | 530-534 | `AchieveConditionID: uint32`、`GroupID: uint32`、`RewardID: uint32` |
| `AchieveQuestGroupDef` | 539-542 | `ID: uint32`、`Infos: []AchieveQuestGroupInfoEntry` |
| `AchieveQuestDef` | 547-551 | `ID: uint32`、`AchieveGroupID: uint32`、`RewardID: uint32` |
| `QuickTier` | 1517-1521 | `PlayerLevel: uint32`、`Num: uint32`、`NeedVitalty: uint32` |
| `RewardItem` | 1816-1819 | `ItemID: uint32`、`Count: uint32` |
| `BreakTier` | 1911-1915 | `TopLevel: uint32`、`TopMaxLevel: uint32`、`Needs: []RewardItem` |

共 37 个类型，其中 `ItemAmount`、`SceneConfigEntry`、`MiniGameConfigEntry` 定义在 `scenes.go:22-38`，活动与生活职业类型定义在 `activity.go`、`life.go`

### 2.3 持久化

| 事实 | 依据 |
| --- | --- |
| `Empty` 只 make 初始化映射表，所有索引为进程内内存结构 | `gamedata.go:527-588` |
| `LoadProtocolData` 从内置容器构造并预热，进程启动后需重新调用 | `gamedata.go:597-614` |
| 本文件未见把 `Tables` 字段序列化到文件或数据库的路径 | `gamedata.go:1-2346` |

## 3. 协议与入口清单

本模块无协议入口，文件内无 MsgID 常量与协议消息结构体，下表列出内部 Go API

### 3.1 构造、加载与核心访问方法

| 方法 | 签名 | 用途 | 行号 |
| --- | --- | --- | --- |
| `Empty` | `func Empty() *Tables` | 返回所有映射表已初始化的空实例 | 527-588 |
| `LoadProtocolData` | `func LoadProtocolData(d *protocoldata.Data) (*Tables, error)` | 校验描述符段并预热全部索引，`d == nil` 时返回空实例 | 597-614 |
| `warmWithWarnings` | `func (t *Tables) warmWithWarnings()` | 置 `loading` 为真后调用 `warm`，退出时复位 | 619-626 |
| `warm` | `func (t *Tables) warm()` | 按固定顺序调用 28 个加载入口 | 631-660 |
| `loadDescriptorFiles` | `func loadDescriptorFiles(raw []byte) (*protoregistry.Files, error)` | 转调 `protocoldata.DescriptorFiles` | 667-669 |
| `LoadSheet` | `func (t *Tables) LoadSheet(excelName, sheetName string) (map[int32]*dynamicpb.Message, error)` | 按表名取缓存或解码行集，返回按 `ID` 索引的动态消息映射 | 676-681 |
| `sheetSchema` | `func (t *Tables) sheetSchema(excelName, sheetName string) (all protoreflect.MessageDescriptor, sheet, datas protoreflect.FieldDescriptor, err error)` | 解析 `protocol.All<Excel>Datas`、子表字段与 `datas` 列表字段 | 688-707 |
| `loadProtocolDataSheet` | `func (t *Tables) loadProtocolDataSheet(excelName, sheetName string) (map[int32]*dynamicpb.Message, error)` | 双检锁解码子表，逐行转消息并按 `ID` 建索引 | 714-755 |
| `recordLoadWarning` | `func (t *Tables) recordLoadWarning(excelName, sheetName string, err error)` | 仅在 `loading` 为真时输出日志并增加计数 | 762-768 |
| `LoadWarnings` | `func (t *Tables) LoadWarnings() int64` | 返回预热期统计的解码失败次数 | 775-780 |
| `sheetIDs` | `func (t *Tables) sheetIDs(excel, sheet string, keep func(row *dynamicpb.Message) bool) []uint32` | 加载子表并返回升序 ID 列表，加载失败返回 nil | 1567-1581 |
| `sortedSheetIDs` | `func sortedSheetIDs(rows map[int32]*dynamicpb.Message) []int32` | 返回按 ID 升序排列的行 ID | 1588-1595 |
| `listField` | `func (t *Tables) listField(row *dynamicpb.Message, name protoreflect.Name) []*dynamicpb.Message` | 取名为 `name` 的列表字段并转为动态消息切片，字段非列表时返回 nil | 1821-1834 |
| `getInt32` | `func getInt32(msg *dynamicpb.Message, name protoreflect.Name) int32` | 读取整型字段，字段缺失返回 0，列表字段取首元素 | 2281-2294 |
| `getBool` | `func getBool(msg *dynamicpb.Message, name protoreflect.Name) bool` | 读取布尔字段，字段缺失返回 `false` | 2296-2302 |
| `getFloat` | `func getFloat(msg *dynamicpb.Message, name protoreflect.Name) float64` | 读取浮点字段，字段缺失返回 0 | 2304-2310 |
| `getString` | `func getString(msg *dynamicpb.Message, name protoreflect.Name) string` | 读取字符串字段，字段缺失返回空串 | 2312-2318 |
| `getUint32List` | `func getUint32List(msg *dynamicpb.Message, name protoreflect.Name) []uint32` | 读取整型列表，只保留大于 0 的值 | 2320-2333 |
| `getStringList` | `func getStringList(msg *dynamicpb.Message, name protoreflect.Name) []string` | 读取字符串列表，非列表时返回 nil | 2335-2346 |

### 3.2 查询方法

| 方法 | 签名 | 用途 | 行号 |
| --- | --- | --- | --- |
| `FindShopPoolItem` | `func (t *Tables) FindShopPoolItem(poolID, poolIndex uint32) (ShopPoolItemDef, bool)` | 按池 ID 与 `Index` 查商品条目 | 199-209 |
| `FindTeamMode` | `func (t *Tables) FindTeamMode(modeID, subModeID uint32) (*TeamModeDef, bool)` | 先按子模式后按主模式查配置，零 ID 表示该维度不参与匹配 | 1277-1289 |
| `FindDungeon` | `func (t *Tables) FindDungeon(id uint32) (DungeonDef, bool)` | 按 ID 查副本配置 | 1450-1456 |
| `FindAbyssSeason` | `func (t *Tables) FindAbyssSeason(id uint32) (AbyssSeasonDef, bool)` | 按 ID 查深渊赛季配置 | 1461-1467 |
| `FindAbyssStage` | `func (t *Tables) FindAbyssStage(id uint32) (AbyssStageDef, bool)` | 按 ID 查深渊关卡配置 | 1472-1478 |
| `FindFishInfo` | `func (t *Tables) FindFishInfo(id uint32) (FishInfoDef, bool)` | 按 ID 查鱼类尺寸配置 | 1483-1489 |
| `FindCharacterAchieveReward` | `func (t *Tables) FindCharacterAchieveReward(id uint32) (CharacterAchieveRewardDef, bool)` | 按 ID 查角色纪念章奖励配置 | 1494-1500 |
| `FindByNum` | `func (d CharacterAchieveRewardDef) FindByNum(num uint32) (CharacterAchieveRewardEntry, bool)` | 按 `Num` 查纪念章奖励条目 | 1505-1512 |
| `AchieveGroupRewardPool` | `func (t *Tables) AchieveGroupRewardPool(groupID uint32) (uint32, bool)` | 按分组编号查整组奖励池，缺表或池为 0 时返回 false | 1553-1559 |
| `AchieveRewardPool` | `func (t *Tables) AchieveRewardPool(achieveID uint32) (uint32, bool)` | 按成就条件编号查单条奖励池，缺表或池为 0 时返回 false | 1568-1574 |
| `QuickRewardNum` | `func (t *Tables) QuickRewardNum(itemID, playerLevel uint32) (num, vitality uint32, ok bool)` | 取不高于玩家等级的最高档位产出与体力消耗 | 1528-1540 |
| `GlobalInt` | `func (t *Tables) GlobalInt(key string, def int64) int64` | 取全局配置项首个整数，失败回 `def` | 1184-1194 |
| `GlobalInts` | `func (t *Tables) GlobalInts(key string) []int64` | 取全局配置项全部可解析整数 | 1199-1208 |
| `globalValueParts` | `func globalValueParts(value string) []string` | 按冒号或逗号切分全局配置值 | 1210-1215 |
| `PoolRewards` | `func (t *Tables) PoolRewards(poolID uint32) []RewardItem` | 先按 `RewardPool` 两级展开，再回退到 `RewardItemPool` | 1865-1878 |
| `itemPoolItems` | `func (t *Tables) itemPoolItems(id int32) []RewardItem` | 展开单个 `RewardItemPool` 行 | 1836-1858 |
| `GiftBagRewards` | `func (t *Tables) GiftBagRewards(itemID uint32) ([]RewardItem, bool)` | 先按道具 `RelateID` 再按道具 ID 查礼包 | 1885-1906 |
| `BreakTiers` | `func (t *Tables) BreakTiers(charID uint32) []BreakTier` | 按角色 `RuleID` 查突破档位 | 1920-1926 |
| `InitialMaxLevel` | `func (t *Tables) InitialMaxLevel(charID uint32) uint32` | 取最低档位的 `TopLevel`，无规则返回 0 | 1931-1937 |
| `AreaMaxLevel` | `func (t *Tables) AreaMaxLevel(areaID uint32) uint32` | 按区域 ID 查最高等级，未配置返回 0 | 1966-1968 |
| `LocalizedItemName` | `func (t *Tables) LocalizedItemName(itemID uint32, lang string) string` | 返回指定语言的道具名称，语言或条目缺失时回退 `ItemDef.Name` | 2415-2423 |
| `LocalizedCharacterName` | `func (t *Tables) LocalizedCharacterName(characterID uint32, lang string) string` | 返回指定语言的角色名称，语言或条目缺失时回退 `CharacterDef.Name` | 2428-2436 |
| `LocalizedSceneName` | `func (t *Tables) LocalizedSceneName(sceneID uint32, lang string) string` | 返回指定语言的场景名称，语言或条目缺失时回退 `SceneDef.DisplayName` | 2441-2449 |
| `ItemTagForID` | `func (t *Tables) ItemTagForID(itemID uint32) string` | 返回 `EBagItemTag_*` 枚举名，未命中回 `EBagItemTag_Item` | 2201-2210 |
| `BagItemTagName` | `func BagItemTagName(tag int32) string` | 按整型标签查 `bagItemTagNames` 映射 | 2277-2279 |

### 3.3 加载入口

| 加载函数 | 签名 | 行号 |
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

## 4. 配置表依赖

下表是 `warm` 可达的全部表依赖索引，主键列的 `ID` 指 `loadProtocolDataSheet` 用 `getInt32(row, "ID")` 建立的缓存键（`gamedata.go:751`）

### 4.1 `gamedata.go` 在 `warm` 阶段加载的表（48 张）

| 命名空间.表名 | Tables 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| `Item.Item` | `Items` | `ID` | `loadItems`（`gamedata.go:783`） |
| `Character.Character` | `Characters`、`CharacterOrder` | `ID` | `loadCharacters`（`gamedata.go:836`） |
| `Character.CharacterAchieveReward` | `CharacterAchieveRewards` | `ID` | `loadCharacterAchieveRewards`（`gamedata.go:834`） |
| `Weapon.Weapon` | `Weapons`、`WeaponByItemID` | `ID` | `loadWeapons`（`gamedata.go:859`） |
| `Armor.Armor` | `Armors`、`ArmorByItemID` | `ID` | `loadArmors`（`gamedata.go:886`） |
| `Fashion.FashionInfo` | `Fashions`、`FashionByItemID`、`CosmeticItemIDs` | `ID` | `loadFashions`（`gamedata.go:912`）、`loadUnlockLists`（`gamedata.go:1607`） |
| `Poster.Poster` | `Posters` | `ID` | `loadPosters`（`gamedata.go:939`） |
| `Gacha.Info` | `Gachas`、`GachaOrder` | `ID` | `loadGachas`（`gamedata.go:951`） |
| `Gacha.Pool` | `GachaPoolLinks` | `ID` | `loadGachas`（`gamedata.go:984`） |
| `Gacha.RewardPool` | `GachaRewardPools` | `ID` | `loadGachas`（`gamedata.go:1008`） |
| `Shop.Info` | `Shops`、`ShopOrder` | `ID` | `loadShops`（`gamedata.go:1039`） |
| `Shop.Grid` | `ShopGrids` | `ID` | `loadShops`（`gamedata.go:1055`） |
| `Shop.Pool` | `ShopPools`、`ShopGrids.WishlistPrice/WishlistDiscount/IncreasingID` | `ID` | `loadShops`（`gamedata.go:1094`）、`shopPoolWishlist`（`gamedata.go:1142`） |
| `Scene.Scene` | `Scenes` | `ID` | `loadScenes`（`gamedata.go:1163`） |
| `Head.Head` | `Heads` | `ID` | `loadHeads`（`gamedata.go:2129`） |
| `GlobalConfig.Config` | `GlobalConfig` | `Key`（`gamedata.go:1227`） | `loadGlobalConfig`（`gamedata.go:1218`） |
| `BattlePass.BattlePass` | `BattlePasses` | `ID` | `loadBattlePasses`（`gamedata.go:1236`） |
| `TeamGameplay.Mode` | `TeamModes` | 行 ID 与 `ModeItems.SubModeId`（`gamedata.go:1319-1323`） | `loadTeamModes`（`gamedata.go:1292`） |
| `TreasureBox.TreasureBox` | `TreasureBoxes` | `ID` | `loadTreasureBoxes`（`gamedata.go:1330`） |
| `Weather.Weather` | `Weathers` | `ID` | `loadWeathers`（`gamedata.go:1348`） |
| `Dungeon.Dungeon` | `Dungeons` | `ID` | `loadDungeons`（`gamedata.go:1364`） |
| `Abyss.AbyssSeason` | `AbyssSeasons` | `ID` | `loadAbyssTables`（`gamedata.go:1389`） |
| `Abyss.AbyssStage` | `AbyssStages` | `ID` | `loadAbyssTables`（`gamedata.go:1404`） |
| `Fishing.FishingInfo` | `FishInfos` | `ID` | `loadFishInfos`（`gamedata.go:1426`） |
| `QuickObtaining.QuickObtaining` | `QuickObtaining` | `ID` | `loadQuickObtaining`（`gamedata.go:1543`） |
| `PlayerUnlock.PlayerUnlock` | `UnlockFunctions` | `ID` | `loadUnlockLists`（`gamedata.go:1598`） |
| `Expression.Expression` | `ExpressionIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1599`） |
| `Action.ActionInfo` | `ActionIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1600`） |
| `Flag.Flag` | `FlagIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1601`） |
| `Umbrella.Umbrella` | `CosmeticItemIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1607`） |
| `Pendant.Pendant` | `CosmeticItemIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1607`） |
| `BlessingTree.BlessingTree` | `BlessTrees`、`BlessTreeIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1630`） |
| `BlessingTree.BlessingTreeInfo` | `BlessTreeNodes` | `ID`，由 `InfoID` 关联主表 | `loadUnlockLists`（`gamedata.go:1650`） |
| `Gather.GatherReward` | `GatherRewards` | `ID` | `loadUnlockLists`（`gamedata.go:1689`） |
| `Story.Story` | `StoryQuestIDs` | `ID` | `loadUnlockLists`（`gamedata.go:1707`） |
| `Story.StoryChapter` | `StoryChapters` | `ID` | `loadUnlockLists`（`gamedata.go:1717`） |
| `Quest.Quest` | `Quests`、`QuestConditions` | `ID` | `loadUnlockLists`（`gamedata.go:1729`） |
| `Quest.ConditionSetGroup` | `QuestConditions` | `ID`，由 `ConditionSetGroupID` 关联（`gamedata.go:1738`） | `loadUnlockLists`（`gamedata.go:1730`） |
| `Achieve.Achieve` | `Achieves` | `ID` | `loadUnlockLists`（`gamedata.go:1769`） |
| `AchieveQuest.AchieveQuest` | `AchieveQuests` | `ID`，以 `AchieveGroupID` 建索引（`gamedata.go:1846-1849`） | `loadUnlockLists`（`gamedata.go:1848`） |
| `AchieveQuest.AchieveQuestGroup` | `AchieveQuestGroups`、`AchieveRewardPools` | `ID`，以 `AchieveQuestGroupInfo.AchieveConditionID` 建奖励池索引 | `loadUnlockLists`（`gamedata.go:1848`） |
| `Level.PlayerLevel` | `MaxPlayerLevel` | `ID` | `loadUnlockLists`（`gamedata.go:1786`） |
| `Level.WorldLevel` | `MaxWorldLevel`、`WorldLevelAchieves` | `ID`，等级取 `Level` 字段（`gamedata.go:1799`） | `loadUnlockLists`（`gamedata.go:1793`） |
| `MoonStone.StoneAreaData` | `BadgeAreas`、`BadgeAreaOrder` | `ID`，以 `SceneID` 建索引（`gamedata.go:2017-2028`） | `loadMoonStone`（`gamedata.go:2006`） |
| `MoonStone.StoneUnlockData` | `BadgeNodes`、`BadgeUnlockAchieves` | `ID`，由 `UnlockID` 关联区域（`gamedata.go:2045`） | `loadMoonStone`（`gamedata.go:2040`） |
| `MoonStone.StoneRewardQuestData` | `BadgeAchieveItem`、`BadgeUnlockAchieves` | `ID`，由 `RewardQuestID` 关联道具（`gamedata.go:2033-2035`） | `loadMoonStone`（`gamedata.go:2071`） |
| `Ability.Ability` | `AbilityLevels` | `ID` | `loadAbilities`（`gamedata.go:2100`） |
| `Character.LevelRule` | `LevelRules` | `ID` | `loadLevelRules`（`gamedata.go:1940`） |
| `Area.AreaLevelData` | `AreaMaxLevels` 的中间等级映射 | `ID` | `loadAreas`（`gamedata.go:1971`） |
| `Area.AreaData` | `AreaMaxLevels` | `ID`，以 `AreaDataGroup.AreaID` 建索引（`gamedata.go:1996-2000`） | `loadAreas`（`gamedata.go:1986`） |

### 4.2 `gamedata.go` 运行期按需加载的表（3 张）

| 命名空间.表名 | Tables 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| `Reward.RewardItemPool` | 返回值 `[]RewardItem`，缓存进 `sheetCache` | `ID` | `itemPoolItems`（`gamedata.go:1837`） |
| `Reward.RewardPool` | 返回值 `[]RewardItem`，缓存进 `sheetCache` | `ID` | `PoolRewards`（`gamedata.go:1866`） |
| `GiftBag.GiftBag` | 返回值 `([]RewardItem, bool)`，缓存进 `sheetCache` | `ID` | `GiftBagRewards`（`gamedata.go:1886`） |

### 4.3 `warm` 调用的跨文件加载器涉及的表（30 张）

`warm` 在 `gamedata.go:657-659` 调用 `loadSceneConfigs`、`loadLifeTables`、`loadActivityTables`，下表按定义文件分组

| 命名空间.表名 | Tables 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| `Activity.Activity` | `Activities` | `ID` | `loadActivities`（`activity.go:223`） |
| `ActivitySign.ActivitySign` | `ActivitySigns` | `ID` | `loadActivitySigns`（`activity.go:257`） |
| `ActivityQuest.ActivityQuest` | `ActivityQuests` | `ID` | `loadActivityQuests`（`activity.go:278`） |
| `ActivityQuest.ActivityQuestReward` | `ActivityQuestRewards` | `ID` | `loadActivityQuests`（`activity.go:303`） |
| `ActivityRegular.ActivityRegular` | `ActivityRegulars` | `ID` | `loadActivityRegulars`（`activity.go:325`） |
| `ActivityRegular.ActivityRegularPool` | `ActivityRegularPools` | `ID` | `loadActivityRegulars`（`activity.go:341`） |
| `ActivityTurntable.ActivityTurntable` | `ActivityTurntables` | `ID` | `loadActivityTurntables`（`activity.go:361`） |
| `ActivityTurntable.TurntablePool` | `ActivityTurntablePools` | `ID` | `loadActivityTurntables`（`activity.go:381`） |
| `ActivityTurntable.TurntableReward` | `ActivityTurntableRewards` | `ID` | `loadActivityTurntables`（`activity.go:401`） |
| `ActivityGift.ActivityGift` | `ActivityGifts` | `ID` | `loadActivityGifts`（`activity.go:426`） |
| `ActivityInvite.ActivityInvite` | `ActivityInvites` | `ID` | `loadActivityInvites`（`activity.go:447`） |
| `ActivityInvite.ActivityInviteQuest` | `ActivityInviteQuests` | `ID` | `loadActivityInvites`（`activity.go:459`） |
| `Cooking.CookFood` | `LifeRecipes[LifeTypeCooking]` | `ID` | `loadLifeRecipes`（`life.go:136`、`life.go:187`） |
| `Fishing.FishingInfo` | `LifeRecipes[LifeTypeFishing]` | `ID` | `loadLifeRecipes`（`life.go:137`、`life.go:187`） |
| `Make.MakeItem` | `LifeRecipes[LifeTypeMaking]` | `ID` | `loadLifeRecipes`（`life.go:138`、`life.go:187`） |
| `Handicraft.HandicraftItem` | `LifeRecipes[LifeTypeHandicraft]` | `ID` | `loadLifeRecipes`（`life.go:139`、`life.go:187`） |
| `Spin.SpinItem` | `LifeRecipes[LifeTypeSewing]` | `ID` | `loadLifeRecipes`（`life.go:140`、`life.go:187`） |
| `LifeGather.LifeGatherItem` | `LifeRecipes[LifeTypeGathering]` | `ID` | `loadLifeRecipes`（`life.go:141`、`life.go:187`） |
| `Cooking.CookLevel` | `LifeLevels[LifeTypeCooking]` | `ID` | `loadLifeLevels`（`life.go:148`、`life.go:233`） |
| `Fishing.FishingLevel` | `LifeLevels[LifeTypeFishing]` | `ID` | `loadLifeLevels`（`life.go:149`、`life.go:233`） |
| `Make.MakeLevel` | `LifeLevels[LifeTypeMaking]` | `ID` | `loadLifeLevels`（`life.go:150`、`life.go:233`） |
| `Handicraft.HandicraftLevel` | `LifeLevels[LifeTypeHandicraft]` | `ID` | `loadLifeLevels`（`life.go:151`、`life.go:233`） |
| `Spin.SpinLevel` | `LifeLevels[LifeTypeSewing]` | `ID` | `loadLifeLevels`（`life.go:152`、`life.go:233`） |
| `LifeGather.LifeGather` | `LifeLevels[LifeTypeGathering]` | `ID` | `loadLifeLevels`（`life.go:153`、`life.go:233`） |
| `Cooking.CookSpell` | `LifeSpells[LifeTypeCooking]` | `ID` | `loadLifeSpells`（`life.go:157`、`life.go:278`） |
| `Fishing.FishingSpell` | `LifeSpells[LifeTypeFishing]` | `ID` | `loadLifeSpells`（`life.go:158`、`life.go:278`） |
| `Make.MakeSpell` | `LifeSpells[LifeTypeMaking]` | `ID` | `loadLifeSpells`（`life.go:159`、`life.go:278`） |
| `Handicraft.HandicraftSpell` | `LifeSpells[LifeTypeHandicraft]` | `ID` | `loadLifeSpells`（`life.go:160`、`life.go:278`） |
| `Spin.SpinSpell` | `LifeSpells[LifeTypeSewing]` | `ID` | `loadLifeSpells`（`life.go:161`、`life.go:278`） |
| `LifeGather.LifeGatherSpell` | `LifeSpells[LifeTypeGathering]` | `ID` | `loadLifeSpells`（`life.go:162`、`life.go:278`） |

### 4.4 文本段与行集入口（4 项）

| 数据源 | Tables 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| 文本段 `StringItemText` | `Items[].Name`、`Characters[].Name`、`localizedItemNames`、`localizedCharacterNames` | `ID` | `textMapFromRows`（`gamedata.go:2474-2497`）、`loadLanguageNames`（`gamedata.go:2325-2349`） |
| 文本段 `StringScene` | `Scenes[].DisplayName`、`localizedSceneNames` | `ID` | `textMapFromRows`（`gamedata.go:2474-2497`）、`loadLanguageNames`（`gamedata.go:2325-2349`） |
| 场景行集 `SceneRows` | `SceneConfigs` | `ID` | `protocolDataSceneAsset`（`scenes.go:70-94`） |
| 小游戏行集 `MiniGameRows` | `MiniGames` | `ID` | `protocolDataSceneAsset`（`scenes.go:95-103`） |

`texts` 段以 `<语言>.StringItemText` 与 `<语言>.StringScene` 动态识别语种，语言列表不写死；无前缀表是默认名称，1.2.0 容器的默认文本为英文

## 5. 关键调用链与状态机

### 5.1 `warm` 的固定加载顺序（`gamedata.go:631-660`）

| 顺序 | 调用 | 定义位置 |
| --- | --- | --- |
| 1 | `loadItems` | `gamedata.go:632`，实现 `gamedata.go:782` |
| 2 | `loadCharacters` | `gamedata.go:633`，实现 `gamedata.go:803` |
| 3 | `loadCharacterAchieveRewards` | `gamedata.go:634`，实现 `gamedata.go:833` |
| 4 | `loadWeapons` | `gamedata.go:635`，实现 `gamedata.go:858` |
| 5 | `loadArmors` | `gamedata.go:636`，实现 `gamedata.go:885` |
| 6 | `loadFashions` | `gamedata.go:637`，实现 `gamedata.go:911` |
| 7 | `loadPosters` | `gamedata.go:638`，实现 `gamedata.go:938` |
| 8 | `loadGachas` | `gamedata.go:639`，实现 `gamedata.go:950` |
| 9 | `loadShops` | `gamedata.go:640`，实现 `gamedata.go:1038` |
| 10 | `loadScenes` | `gamedata.go:641`，实现 `gamedata.go:1162` |
| 11 | `loadHeads` | `gamedata.go:642`，实现 `gamedata.go:2128` |
| 12 | `loadLocalizedNames` | `gamedata.go:676`，实现 `gamedata.go:2249` |
| 13 | `loadQuickObtaining` | `gamedata.go:644`，实现 `gamedata.go:1542` |
| 14 | `loadUnlockLists` | `gamedata.go:645`，实现 `gamedata.go:1597` |
| 15 | `loadLevelRules` | `gamedata.go:646`，实现 `gamedata.go:1939` |
| 16 | `loadAreas` | `gamedata.go:647`，实现 `gamedata.go:1970` |
| 17 | `buildLaplaceTreeNodes` | `gamedata.go:648`，实现 `laplace_tree.go:257` |
| 18 | `loadGlobalConfig` | `gamedata.go:649`，实现 `gamedata.go:1217` |
| 19 | `loadBattlePasses` | `gamedata.go:650`，实现 `gamedata.go:1235` |
| 20 | `loadTeamModes` | `gamedata.go:651`，实现 `gamedata.go:1291` |
| 21 | `loadTreasureBoxes` | `gamedata.go:652`，实现 `gamedata.go:1329` |
| 22 | `loadDungeons` | `gamedata.go:653`，实现 `gamedata.go:1363` |
| 23 | `loadAbyssTables` | `gamedata.go:654`，实现 `gamedata.go:1388` |
| 24 | `loadFishInfos` | `gamedata.go:655`，实现 `gamedata.go:1425` |
| 25 | `loadWeathers` | `gamedata.go:656`，实现 `gamedata.go:1347` |
| 26 | `loadSceneConfigs` | `gamedata.go:657`，实现 `scenes.go:45` |
| 27 | `loadLifeTables` | `gamedata.go:658`，实现 `life.go:165` |
| 28 | `loadActivityTables` | `gamedata.go:659`，实现 `activity.go:212` |

### 5.2 依赖约束

| 约束 | 源码依据 |
| --- | --- |
| `loadDescriptorFiles` 在 `warm` 之前执行，否则 `sheetSchema` 无法从 `t.files` 查描述符 | `gamedata.go:606-612`、`gamedata.go:690` |
| `loadLocalizedNames` 在 `loadItems`、`loadCharacters` 与 `loadScenes` 之后执行，写入默认名称并调用 `loadLanguageNames` 建立多语言索引 | `gamedata.go:665-676`、`gamedata.go:2259-2268`、`gamedata.go:2325-2349` |
| `loadUnlockLists` 在 `loadItems` 之后执行，读取 `Items` 的 `BagItemTag` 生成外观道具列表 | `gamedata.go:632`、`gamedata.go:645`、`gamedata.go:1615-1623` |
| `loadUnlockLists` 内部先加载祈愿树主表与信息表，再由 `RelateBoxID == 0` 推导根节点 | `gamedata.go:1629-1686` |
| `loadUnlockLists` 内部依次调用 `loadMoonStone` 与 `loadAbilities` | `gamedata.go:1687-1688` |
| `loadAchieveQuests` 在 `Achieve.Achieve` 条件加载之后执行，两张 AchieveQuest 子表只在本次预热中登记奖励池 ID | `gamedata.go:1848`、`gamedata.go:1883-1918` |
| `loadMoonStone` 先从 `StoneAreaData` 建 `unlockByID` 与 `questByID`，再读 `StoneUnlockData` 与 `StoneRewardQuestData` | `gamedata.go:2010-2011`、`gamedata.go:2040`、`gamedata.go:2071` |
| `loadAreas` 先建 `maxByLevelID`，再用 `AreaData` 写入 `AreaMaxLevels` | `gamedata.go:1975-1985`、`gamedata.go:1993-2001` |
| `loadShops` 读 `Shop.Grid` 时通过 `shopPoolWishlist` 访问 `Shop.Pool`，两表由同一缓存提供 | `gamedata.go:1055-1092`、`gamedata.go:1142` |
| `BreakTiers` 运行时按 `Characters[charID].RuleID` 取 `LevelRules`，查询发生在预热之后 | `gamedata.go:1920-1926` |

```mermaid
graph TD
    A[LoadProtocolData 构造 Tables] --> B[Empty 初始化映射表]
    B --> C[loadDescriptorFiles 编译 cfg_descriptors]
    C --> D[warmWithWarnings 置 loading 为真]
    D --> E[warm 按 28 步预热]
    E --> F[loadItems、loadCharacters 与 loadScenes 先于 loadLocalizedNames]
    F --> G[loadUnlockLists 读取 Items 并调用 loadMoonStone 与 loadAbilities]
    G --> H[loadAreas 先建 AreaLevelData 映射后读 AreaData]
    H --> I[loadLifeTables 与 loadActivityTables 填充跨文件索引]
    I --> J[loading 复位并经 LoadWarnings 读取计数]
```

### 5.3 `LoadSheet` 缓存首访时序（`gamedata.go:714-755`）

```mermaid
sequenceDiagram
    participant L as 调用方
    participant T as Tables
    participant P as protocoldata
    L->>T: LoadSheet(excelName, sheetName)
    T->>T: mu.RLock 查 sheetCache
    alt 缓存命中
        T-->>L: 返回缓存行映射
    else 缓存未命中
        T->>T: mu.Lock 二次复查
        T->>P: TableRows(Excel.Sheet)
        T->>T: sheetSchema 解析 datas 描述符
        T->>P: RowToMessage 逐行解码
        T->>T: 按 ID 建索引并写入 sheetCache
        T-->>L: 返回新解码行映射
    end
```

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 参与者 | 运行位置 | 并发说明 |
| --- | --- | --- |
| `warm` 与 28 个加载入口 | `LoadProtocolData` 调用方协程 | 按 `gamedata.go:632-659` 顺序串行执行 |
| `LoadSheet` 读路径 | 任意业务调用方 | `mu.RLock` 内查缓存，可并行（`gamedata.go:716-718`） |
| `LoadSheet` 解码路径 | 首个未命中的调用方 | `mu.Lock` 内二次复查并解码，不同子表短暂串行（`gamedata.go:728-754`） |
| `recordLoadWarning` | 加载失败路径 | 原子计数 `loadWarnings.Add(1)`（`gamedata.go:766`） |
| `LoadWarnings` | 任意调用方 | 原子读取 `loadWarnings.Load()`（`gamedata.go:775-780`） |

### 6.2 锁顺序

| 顺序 | 操作 | 位置 |
| --- | --- | --- |
| 1 | `mu.RLock()` → 查 `sheetCache[cacheKey]` → `RUnlock()` | `gamedata.go:716-718` |
| 2 | `mu.Lock()` → 二次查 `sheetCache` → `TableRows` → `sheetSchema` → 逐行解码 → 写 `sheetCache` → `Unlock`（defer） | `gamedata.go:728-754` |
| 3 | `loading.Store(true)` → `warm` → `defer loading.Store(false)` | `gamedata.go:623-625` |

源码中 `mu` 只保护 `sheetCache`，各索引 map 在预热阶段单协程写入，加载完成后由查询方读取

### 6.3 原子标志与计数

| 状态 | 类型 | 位置 | 置位与读取点 |
| --- | --- | --- | --- |
| `loading` | `atomic.Bool` | `gamedata.go:335` | `Store(true)` 在 `gamedata.go:623`，`Store(false)` 在 `gamedata.go:624`，`Load` 在 `gamedata.go:763` |
| `loadWarnings` | `atomic.Int64` | `gamedata.go:340` | `Add(1)` 在 `gamedata.go:766`，`Load` 在 `gamedata.go:779` |

### 6.4 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 同一子表并发首访只解码一次 | 读锁快路径与写锁内二次复查共用 `sheetCache`（`gamedata.go:716-732`），测试 `gamedata_test.go:143-182` |
| 加载失败的子表不写入缓存 | `sheetSchema` 或 `RowToMessage` 出错时直接返回，缓存写入只在循环成功后执行（`gamedata.go:737-754`） |
| 预热期解码失败计入告警，运行期不计 | `recordLoadWarning` 先检查 `loading.Load()`（`gamedata.go:762-768`） |
| 缺子表不产生告警计数 | `loadProtocolDataSheet` 在 `TableRows` 未命中时直接返回 `os.ErrNotExist`，不调用 `recordLoadWarning`（`gamedata.go:733-736`） |
| 重复键覆盖顺序与 map 迭代顺序无关 | `sortedSheetIDs` 按 ID 升序（`gamedata.go:1588-1595`），用于武器、防具、时装、全局配置、组队模式、区域、星云树与奖励任务（`gamedata.go:866`、`gamedata.go:893`、`gamedata.go:919`、`gamedata.go:1225`、`gamedata.go:1299`、`gamedata.go:1976`、`gamedata.go:1993`、`gamedata.go:2015`、`gamedata.go:2075`） |
| `nil` 接收者在带守卫的查询方法上返回零值 | `FindDungeon`、`FindAbyssSeason`、`FindAbyssStage`、`FindFishInfo`、`FindCharacterAchieveReward`、`ItemTagForID` 均先判 `t == nil`（`gamedata.go:1451`、`gamedata.go:1462`、`gamedata.go:1473`、`gamedata.go:1484`、`gamedata.go:1495`、`gamedata.go:2202`） |

待确认：`GlobalInt`（`gamedata.go:1184`）、`AreaMaxLevel`（`gamedata.go:1966`）、`QuickRewardNum`（`gamedata.go:1528`）、`PoolRewards`（`gamedata.go:1865`）等方法直接读取接收者字段，函数体内未见 nil 检查，调用方需保证接收者非 nil

## 7. 关联测试与验收命令

测试文件为 `internal/gamedata/gamedata_test.go`、`internal/gamedata/laplace_tree_test.go`、`internal/gamedata/life_level_test.go`，包名均为 `gamedata`，容器由 `protocoldata.LoadFromEnv()` 从外部容器构造（`gamedata_test.go:1-4`、`gamedata_test.go:189-200`）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestEmptyTablesTagMapping` | 空表映射为空、告警为 0、`ItemTagForID(101)` 回退 `EBagItemTag_Item`、`BagItemTagName(9)` 返回 `EBagItemTag_Currency` | `go test ./internal/gamedata -run TestEmptyTablesTagMapping -count=1` |
| `TestLoadWarningOnCorruptSheet` | 预热期访问坏行子表返回错误并累计 1 条告警 | `go test ./internal/gamedata -run TestLoadWarningOnCorruptSheet -count=1` |
| `TestNoWarningOnCleanSheet` | 合法子表解码出一行且告警为 0，`getInt32` 读到 `Value=2` | `go test ./internal/gamedata -run TestNoWarningOnCleanSheet -count=1` |
| `TestLoadSheetConcurrentFirstAccessDecodesOnce` | 16 个协程同时首访未缓存子表，全部读到一行且无错误 | `go test ./internal/gamedata -run TestLoadSheetConcurrentFirstAccessDecodesOnce -count=1` |
| `TestBundledProtocolDataTables` | 外部容器预热无告警，道具、角色、卡池、商店、场景索引非空且道具标签正确 | `go test ./internal/gamedata -run TestBundledProtocolDataTables -count=1` |
| `TestSceneSpawnPointFallback` | 指定场景返回自身出生点，未知场景回退主城 `9999`，空表无出生点 | `go test ./internal/gamedata -run TestSceneSpawnPointFallback -count=1` |
| `TestBornPointExactLookup` | 精确命中副本出生点，未知编号不回退主城，`SceneSpawnPoint` 仍保留主城兜底 | `go test ./internal/gamedata -run TestBornPointExactLookup -count=1` |
| `TestBundledDungeonBornPoints` | 外部容器下深渊与元素模拟副本返回真实出生坐标，未知编号不返回主城坐标 | `go test ./internal/gamedata -run TestBundledDungeonBornPoints -count=1` |
| `TestEmptySafeDegradation` | 空表下各查询返回零值或 `false`，映射表已初始化且告警为 0 | `go test ./internal/gamedata -run TestEmptySafeDegradation -count=1` |
| `TestBundledSceneSpawnAndNewTables` | 主城出生点坐标、全局配置 `Player_Level_Max=50`、战令、组队模式、天气索引非空 | `go test ./internal/gamedata -run TestBundledSceneSpawnAndNewTables -count=1` |
| `TestBundledStaticPlayTables` | 副本、深渊赛季、深渊关卡与鱼类索引的具体字段值 | `go test ./internal/gamedata -run TestBundledStaticPlayTables -count=1` |
| `TestBundledActivityTables` | 12 张活动索引非空，签到、任务、扭蛋、礼包与邀请配置字段正确，类型筛选生效 | `go test ./internal/gamedata -run TestBundledActivityTables -count=1` |
| `TestLifeTablesEmptySafe` | 空表下配方、等级、技能查询返回零值 | `go test ./internal/gamedata -run TestLifeTablesEmptySafe -count=1` |
| `TestBundledLifeTables` | 六类生活职业的配方、等级、技能索引非空，烹饪配方产出与材料正确 | `go test ./internal/gamedata -run TestBundledLifeTables -count=1` |
| `TestLaplaceTreeNodesLookup` | 星云树节点按页与格查到奖励，无奖励节点返回空 | `go test ./internal/gamedata -run TestLaplaceTreeNodesLookup -count=1` |
| `TestBuildLaplaceTreeNodes` | 204 条奖励行归入 195 个节点，键与道具非零、奖励按 `ItemID` 升序、重复构建数量不变 | `go test ./internal/gamedata -run TestBuildLaplaceTreeNodes -count=1` |
| `TestLifeLevelQuestsParsed` | 六张等级表等级升序，除采集外均解析出等级成就条件并对应到 `Achieves` 行 | `go test ./internal/gamedata -run TestLifeLevelQuestsParsed -count=1` |

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/gamedata -v` | 运行该包全部测试 |
| `go test ./internal/gamedata -race -v` | 在竞态检测下运行该包全部测试，覆盖并发首访路径 |
