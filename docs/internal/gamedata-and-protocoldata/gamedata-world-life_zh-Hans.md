# 活动、生活、星云树与场景表

> 覆盖源码：`internal/gamedata/activity.go`、`internal/gamedata/life.go`、`internal/gamedata/laplace_tree.go`、`internal/gamedata/scenes.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03

行号均相对仓库根目录的对应文件

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 活动主表与子表索引 | `activity.go:212-220`、`activity.go:222-476` | 七个 Excel 命名空间共 12 张子表，载入 12 个 `Tables` 字段并提供对应查询函数（`activity.go:494-621`） |
| 活动类型筛选与开放时间 | `activity.go:628-684`、`activity.go:691-699` | `ActiveActivitiesOfTypes` 按 `NewActivityType` 筛选并排序，`activityWindowContains` 用强制开放窗口判定，`ActivityTimeMillis` 按固定 UTC+8 解析表内时间 |
| 生活职业配方、等级与技能索引 | `life.go:165-184`、`life.go:186-315` | 六类 `LifeType` 各三张表，分别写入 `LifeRecipes`、`LifeLevels`、`LifeSpells` 三层 map |
| 星云树节点奖励表与索引 | `laplace_tree.go:45-250`、`laplace_tree.go:257-278` | 源码内扁平奖励行 `laplaceTreeRewardRows`，运行期构建 `Tables.LaplaceTreeNodes` 复合键索引 |
| 场景与小游戏出生点 | `scenes.go:45-104`、`scenes.go:189-209` | 由外部协议数据的场景行集构建 `SceneConfigs` 与 `MiniGames`，`BornPoint` 按编号精确取出生点，`SceneSpawnPoint` 再提供主城回退 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不处理协议请求与回包 | 四个文件均无 `OnPacket` 分支；请求分发在 `internal/game/engine.go:366` 的 `OnPacket`，活动快照在 `internal/game/ext_routes.go:76` 构造 |
| 不持久化玩家状态 | 四块索引都由 `gamedata.Empty()` 在内存中初始化（`gamedata.go:527-588`），启动由 `LoadProtocolData` 预热（`gamedata.go:597-614`），源码中未见写入文件或数据库的路径 |
| 不发放道具与扣除成本 | 星云树激活时扣成本与发道具由 `internal/game/profile_ability.go:511-535` 完成，本包只提供奖励索引 |
| 不解析配置描述符与行集 | `LoadSheet` 委托 `loadProtocolDataSheet`（`gamedata.go:676-680`、`gamedata.go:714-755`），描述符来自 `protocoldata.DescriptorFiles`（`gamedata.go:667-669`） |
| 不计算生活技能操作结果 | `life.go:317-417` 只提供查询函数，制作、升级与成就推送在 `internal/game/life_skill.go` |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/protocoldata` | 提供 `TableRows`、`SceneRows`、`MiniGameRows` 与描述符字节 | `protocoldata/protocoldata.go:154-212`、`scenes.go:72`、`scenes.go:96`、`gamedata.go:733-751` |
| `internal/game` | 通过 `Tables` 的查询函数与 `LaplaceTreeNodes` 字段读取索引，不直接读配置表 | `internal/game/ext_routes.go:87-235`、`internal/game/life_skill.go:221-1293`、`internal/game/profile_ability.go:530`、`internal/game/engine.go:1559` |
| `internal/protocol` | 本模块不构造协议帧，消息名由协议注册表按 MsgID 索引 | `internal/protocol/registry.go:43`、`internal/protocol/registry.go:70` |

## 2. 核心数据结构与持久化

四块索引均由 `gamedata.Empty()` 初始化为空 map 或空切片（`gamedata.go:527-588`），在 `LoadProtocolData` 中经 `warmWithWarnings` → `warm` 填充（`gamedata.go:597-660`）；进程重启后重新构造，不持久化。`laplaceTreeRewardRows` 是编译进二进制的包级切片（`laplace_tree.go:45`），不走 `LoadSheet`

### 2.1 活动表结构与字段

| 结构体 | 行号 | 字段 |
| --- | --- | --- |
| `ActivityDef` | `activity.go:36-51` | `ID`、`AnnouncedTime`、`OpeningTime`、`ClosingTime`、`PhotoURL`、`PCURL`、`TextID`、`IconID`、`Index`、`QuestID`、`DialogID`、`ActivityID`、`NewActivityType`、`Moments` |
| `ActivityMomentDef` | `activity.go:56-59` | `OpeningMoment`、`ClosingMoment` |
| `ActivitySignDef` | `activity.go:64-67` | `ID`、`Items` |
| `ActivitySignDayDef` | `activity.go:72-75` | `Day`、`Rewards` |
| `ActivityQuestDef` | `activity.go:80-84` | `ID`、`ProgressRewardID`、`Achieves` |
| `ActivityQuestAchieveDef` | `activity.go:89-93` | `Day`、`AchieveID`、`Rewards` |
| `ActivityQuestProgressRewardDef` | `activity.go:98-104` | `Index`、`ConditionItemID`、`ConditionItemNum`、`RewardItemID`、`RewardItemNum` |
| `ActivityRegularDef` | `activity.go:109-117` | `ID`、`DailyPoolID`、`DailyRefreshPoolID`、`RandomPoolID`、`PoolID`、`NPCID`、`NpcShopID` |
| `ActivityRegularAchieveDef` | `activity.go:122-126` | `AchieveID`、`Days`、`Rewards` |
| `ActivityTurntableDef` | `activity.go:131-143` | `ID`、`TurntablePoolID`、`TextID`、`CostItemID`、`ShowCharacter`、`FirstOneNeedItemNum`、`OneNeedItemNum`、`ShowBgIndex`、`Reward5`、`ShowFashions`、`NewTurntableType` |
| `ActivityTurntablePoolItemDef` | `activity.go:148-155` | `Index`、`ItemID`、`ItemNum`、`LimitNum`、`Weight`、`IsSpecial` |
| `ActivityTurntableRewardDef` | `activity.go:160-165` | `ID`、`FinishItemID`、`FinishItemNum`、`ProgressRewards` |
| `ActivityTurntableProgressRewardDef` | `activity.go:170-175` | `Index`、`Num`、`RewardItemID`、`RewardItemNum` |
| `ActivityGiftDef` | `activity.go:180-184` | `ID`、`ShopID`、`Items` |
| `ActivityGiftAchieveDef` | `activity.go:189-192` | `AchieveID`、`Rewards` |
| `ActivityInviteDef` | `activity.go:197-201` | `ID`、`InvitorQuestGroup`、`Rewards` |
| `ActivityInviteQuestDef` | `activity.go:206-210` | `AchieveID`、`CompleteID`、`Rewards` |

对应 `Tables` 字段共 12 个：`Activities`、`ActivitySigns`、`ActivityQuests`、`ActivityQuestRewards`、`ActivityRegulars`、`ActivityRegularPools`、`ActivityTurntables`、`ActivityTurntablePools`、`ActivityTurntableRewards`、`ActivityGifts`、`ActivityInvites`、`ActivityInviteQuests`（`gamedata.go:410-421`）

### 2.2 生活职业表结构与字段

| 结构体 | 行号 | 字段 |
| --- | --- | --- |
| `LifeRecipeDef` | `life.go:37-48` | `ID`、`LifeType`、`OutputItemID`、`UnlockLevel`、`NeedTime`、`ProficiencyGain`、`CookToolType`、`FishSizeType`、`Materials`、`QuestRewards` |
| `LifeRecipeQuestReward` | `life.go:27-30` | `AchieveConditionID`、`RewardID` |
| `LifeLevelDef` | `life.go:62-72` | `ID`、`LifeType`、`Level`、`Proficiency`、`CostItemID`、`CostCount`、`NeedItemID`、`NeedItemCount`、`Quests` |
| `LifeLevelQuestDef` | `life.go:53-57` | `AchieveConditionID`、`Proficiency`、`CompleteLimit` |
| `LifeSpellDef` | `life.go:92-97` | `ID`、`LifeType`、`MaxLevel`、`Levels` |
| `LifeSpellLevelDef` | `life.go:77-87` | `Level`、`NeedLifeLevel`、`NeedTime`、`NeedCurrencyID`、`NeedCurrencyCount`、`NeedItems`、`EffectType`、`Param1`、`Param2` |
| `lifeRecipeSpec` | `life.go:102-111` | `excel`、`sheet`、`levelField`、`outputField`、`materialsField`、`materialID`、`materialCount`、`questField` |
| `lifeLevelSpec` | `life.go:129-133` | `excel`、`sheet`、`questField` |
| `lifeSpellSpec` | `life.go:116-124` | `excel`、`sheet`、`itemsField`、`needLifeLevel`、`needItemField`、`param1Field`、`param2Field` |

`ItemAmount` 定义在 `scenes.go:35-38`，字段为 `ItemID`、`Count`，被配方原料、技能消耗与星云树奖励共用。对应 `Tables` 字段为 `LifeRecipes`、`LifeLevels`、`LifeSpells`，均为 `map[int32]map[uint32]*...` 的两级结构（`gamedata.go:423-425`）

六类 `LifeType` 常量取值见 `life.go:15-22`：`LifeTypeCooking=1`、`LifeTypeFishing=2`、`LifeTypeMaking=3`、`LifeTypeHandicraft=4`、`LifeTypeSewing=5`、`LifeTypeGathering=6`

### 2.3 星云树奖励表结构与字段

| 结构体 | 行号 | 字段 |
| --- | --- | --- |
| `LaplaceTreeRewardRow` | `laplace_tree.go:35-40` | `Page uint32`、`Box uint32`、`ItemID uint32`、`Count int64` |
| `LaplaceTreeNode` | `gamedata.go:431-434` | `Page uint32`、`Box uint32` |
| `RewardItem` | `gamedata.go:1816-1819` | `ItemID uint32`、`Count uint32` |

| 数据对象 | 行号 | 说明 |
| --- | --- | --- |
| `laplaceTreeRewardRows` | `laplace_tree.go:45-250` | 扁平奖励行，共 204 条，覆盖 199 个节点，按 `Page`、`Box`、`ItemID` 升序排列（`laplace_tree.go:42-44`） |
| `Tables.LaplaceTreeNodes` | `gamedata.go:394-397`、`gamedata.go:551` | `map[LaplaceTreeNode][]RewardItem`，按页与格复合键索引，启动由 `buildLaplaceTreeNodes` 构建 |

204 条奖励覆盖 199 个节点，其中 195 个节点有道具奖励，4 个节点没有奖励行（`laplace_tree.go:6-7`、`laplace_tree_test.go:46-51`）

| 项 | 规则 | 源码依据 |
| --- | --- | --- |
| 4 个无道具节点 | `page2/box2`、`page4/box38`、`page4/box39`、`page4/box40` 没有奖励行，收到激活请求时只扣成本不发道具 | `laplace_tree.go:6-11`、`laplace_tree.go:21-25` |
| 运行时索引 | `buildLaplaceTreeNodes` 把扁平行按 `LaplaceTreeNode{Page, Box}` 归入 `Tables.LaplaceTreeNodes map[LaplaceTreeNode][]RewardItem` | `laplace_tree.go:252-277`、`gamedata.go:397`、`gamedata.go:648` |

### 2.4 场景与小游戏结构

| 结构体 | 行号 | 字段 |
| --- | --- | --- |
| `SceneBornPoint` | `scenes.go:20` | `protocoldata.SceneBornPoint` 的类型别名，使用 `PosX`、`PosY`、`PosZ`、`RotX`、`RotY`、`RotZ`，定点整数（`scenes.go:84-91`） |
| `SceneConfigEntry` | `scenes.go:25` | `protocoldata.SceneConfigEntry` 的类型别名，使用 `ID`、`Borns`（`scenes.go:77`、`scenes.go:93`） |
| `MiniGameConfigEntry` | `scenes.go:30` | `protocoldata.MiniGameConfigEntry` 的类型别名，使用 `ID`、`SceneID`（`scenes.go:101`） |
| `ItemAmount` | `scenes.go:35-38` | `ItemID uint32`、`Count uint32` |

对应 `Tables` 字段为 `SceneConfigs`、`MiniGames`（`gamedata.go:408-409`），由 `applySceneAsset` 写入（`scenes.go:56-63`）

## 3. 协议与入口清单

本模块无协议入口，四个文件均未出现在 `internal/game/engine.go:366` 的 `OnPacket` 分支中，由上层按下列 MsgID 路径调用查询函数。`ActivityOpenWindowMillis` 返回 Unix 毫秒上下界（`activity.go:673-675`），快照中的 `openTime`、`closeTime` 使用该值（`ext_routes.go:95-96`）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1984 | `ActivitySignInDataNotice` | 服务端→客户端 | `buildActivityInitNotices`（`ext_routes.go:76`） | `info[].activityId`、`openTime`/`closeTime` 为 Unix 毫秒、`rewardId`（`ext_routes.go:93-99`） |
| 1990 | `ActivityQuestDataNotice` | 服务端→客户端 | `buildActivityInitNotices` | `info[].activityId`、`progressReward`、`rewardAchieve`、`openDay`（`ext_routes.go:120-127`） |
| 1994 | `ActivityRegularDataNotice` | 服务端→客户端 | `buildActivityInitNotices` | `info[].dailyAchieve`、`poolAchieve`、`dailyRefreshAchieve`（`ext_routes.go:145-153`） |
| 2124 | `ActivityGiftDataNotice` | 服务端→客户端 | `buildActivityInitNotices` | `info[].rewardedIdLst`、`hasBuy`（`ext_routes.go:172-178`） |
| 2138 | `ActivityBattlePassInfoNotice` | 服务端→客户端 | `buildActivityInitNotices` | `info[].level`、`totalExp`、`currentExp`、`freeLvRewardLst`、`paymentLvRewardLst`（`ext_routes.go:197-211`） |
| 2634 | `ActivityTurntableDataNotice` | 服务端→客户端 | `buildActivityInitNotices` | `activities[].items`、`singleDiscount`（`ext_routes.go:229-236`） |
| 1369 | `GetLifeInfoReq` | 客户端→服务端 | `HandleGetLifeInfo`（`engine.go:509`） | 读取全部生活职业信息 |
| 1379 | `CookingFoodReq` | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:510`） | `food_id`，命中 `LifeRecipes[LifeTypeCooking]`（`life_skill.go:725`） |
| 1381 | `MakePropReq` | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:512`） | 制作 ID，命中 `LifeRecipes[LifeTypeMaking]` |
| 1383 | `HandicraftReq` | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:514`） | 手工 ID，命中 `LifeRecipes[LifeTypeHandicraft]` |
| 1385 | `SewingReq` | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:516`） | `Sewing_id`，命中 `LifeRecipes[LifeTypeSewing]` |
| 1389 | `LifeLeveUpReq` | 客户端→服务端 | `HandleLifeLevelUp`（`engine.go:521`） | 读取 `LifeLevels[lifeType][curLevel+1]`（`life_skill.go:1221`） |
| 1393 | `LifeSkillLevelUpReq` | 客户端→服务端 | `HandleLifeSkillLevelUp`（`engine.go:525`） | 读取 `LifeSpells[lifeType]`（`life_skill.go:1293`） |
| 1395 | `GetLifeSkillReq` | 客户端→服务端 | `HandleGetLifeSkill`（`engine.go:527`） | `life_type`，读取 `LifeSpellsByType`（`life_skill.go:221`） |
| 1397 | `FishingReq` | 客户端→服务端 | `HandleFishing`（`engine.go:529`） | 读取 `LifeRecipes[LifeTypeFishing]`（`life_skill.go:454`） |
| 1633 | `AbilityBadgePageBoxActiveReq` | 客户端→服务端 | `handleAbilityBadgePageBoxActive`（`engine.go:611`） | `page`、`boxId`，组成 `LaplaceTreeNode`（`profile_ability.go:482-483`、`profile_ability.go:530`） |
| 1634 | `AbilityBadgePageBoxActiveRsp` | 服务端→客户端 | `handleAbilityBadgePageBoxActive` | `status`、`page`、`boxId`、`items`（`profile_ability.go:538-543`） |
| 1016 | `SceneDataNotice` | 服务端→客户端 | `buildLiveScenePlayer`（`engine.go:1738`） | 出生点经 `resolveSceneSpawn` 取 `SceneSpawnPoint` 的 `PosX/Y/Z`、`RotX/Y/Z`（`engine.go:1830-1837`） |

## 4. 配置表依赖

四块共 30 张表走 `Tables.LoadSheet`，均由 `loadProtocolDataSheet` 以 `excelName + "." + sheetName` 为缓存键，行按 `getInt32(row, "ID")` 索引（`gamedata.go:714-755`）。表不存在时 `LoadSheet` 返回 `os.ErrNotExist`，各加载函数直接 `return`，保留已初始化的空 map

### 4.1 活动块：12 张表

| `命名空间.表名` | `Tables` 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| `Activity.Activity` | `Activities` | 行 `ID` | `loadActivities`（`activity.go:222`） |
| `ActivitySign.ActivitySign` | `ActivitySigns` | 行 `ID` | `loadActivitySigns`（`activity.go:256`） |
| `ActivityQuest.ActivityQuest` | `ActivityQuests` | 行 `ID` | `loadActivityQuests`（`activity.go:277`） |
| `ActivityQuest.ActivityQuestReward` | `ActivityQuestRewards` | 行 `ID` | `loadActivityQuests`（`activity.go:303`） |
| `ActivityRegular.ActivityRegular` | `ActivityRegulars` | 行 `ID` | `loadActivityRegulars`（`activity.go:324`） |
| `ActivityRegular.ActivityRegularPool` | `ActivityRegularPools` | 行 `ID` | `loadActivityRegulars`（`activity.go:341`） |
| `ActivityTurntable.ActivityTurntable` | `ActivityTurntables` | 行 `ID` | `loadActivityTurntables`（`activity.go:360`） |
| `ActivityTurntable.TurntablePool` | `ActivityTurntablePools` | 行 `ID` | `loadActivityTurntables`（`activity.go:381`） |
| `ActivityTurntable.TurntableReward` | `ActivityTurntableRewards` | 行 `ID` | `loadActivityTurntables`（`activity.go:401`） |
| `ActivityGift.ActivityGift` | `ActivityGifts` | 行 `ID` | `loadActivityGifts`（`activity.go:425`） |
| `ActivityInvite.ActivityInvite` | `ActivityInvites` | 行 `ID` | `loadActivityInvites`（`activity.go:446`） |
| `ActivityInvite.ActivityInviteQuest` | `ActivityInviteQuests` | 行 `ID` | `loadActivityInvites`（`activity.go:459`） |

### 4.2 生活块：18 张表

| `命名空间.表名` | `Tables` 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| `Cooking.CookFood` | `LifeRecipes[LifeTypeCooking]` | 行 `ID` | `loadLifeRecipes`（`life.go:136`、`life.go:186`） |
| `Cooking.CookLevel` | `LifeLevels[LifeTypeCooking]` | 行 `ID`，写入键为 `Level`（`life.go:255`） | `loadLifeLevels`（`life.go:148`、`life.go:232`） |
| `Cooking.CookSpell` | `LifeSpells[LifeTypeCooking]` | 行 `ID` | `loadLifeSpells`（`life.go:157`、`life.go:277`） |
| `Fishing.FishingInfo` | `LifeRecipes[LifeTypeFishing]` | 行 `ID` | `loadLifeRecipes`（`life.go:137`） |
| `Fishing.FishingLevel` | `LifeLevels[LifeTypeFishing]` | 行 `ID`，写入键为 `Level` | `loadLifeLevels`（`life.go:149`） |
| `Fishing.FishingSpell` | `LifeSpells[LifeTypeFishing]` | 行 `ID` | `loadLifeSpells`（`life.go:158`） |
| `Make.MakeItem` | `LifeRecipes[LifeTypeMaking]` | 行 `ID` | `loadLifeRecipes`（`life.go:138`） |
| `Make.MakeLevel` | `LifeLevels[LifeTypeMaking]` | 行 `ID`，写入键为 `Level` | `loadLifeLevels`（`life.go:150`） |
| `Make.MakeSpell` | `LifeSpells[LifeTypeMaking]` | 行 `ID` | `loadLifeSpells`（`life.go:159`） |
| `Handicraft.HandicraftItem` | `LifeRecipes[LifeTypeHandicraft]` | 行 `ID` | `loadLifeRecipes`（`life.go:139`） |
| `Handicraft.HandicraftLevel` | `LifeLevels[LifeTypeHandicraft]` | 行 `ID`，写入键为 `Level` | `loadLifeLevels`（`life.go:151`） |
| `Handicraft.HandicraftSpell` | `LifeSpells[LifeTypeHandicraft]` | 行 `ID` | `loadLifeSpells`（`life.go:160`） |
| `Spin.SpinItem` | `LifeRecipes[LifeTypeSewing]` | 行 `ID` | `loadLifeRecipes`（`life.go:140`） |
| `Spin.SpinLevel` | `LifeLevels[LifeTypeSewing]` | 行 `ID`，写入键为 `Level` | `loadLifeLevels`（`life.go:152`） |
| `Spin.SpinSpell` | `LifeSpells[LifeTypeSewing]` | 行 `ID` | `loadLifeSpells`（`life.go:161`） |
| `LifeGather.LifeGatherItem` | `LifeRecipes[LifeTypeGathering]` | 行 `ID` | `loadLifeRecipes`（`life.go:141`） |
| `LifeGather.LifeGather` | `LifeLevels[LifeTypeGathering]` | 行 `ID`，写入键为 `Level` | `loadLifeLevels`（`life.go:153`） |
| `LifeGather.LifeGatherSpell` | `LifeSpells[LifeTypeGathering]` | 行 `ID` | `loadLifeSpells`（`life.go:162`） |

### 4.3 星云树块：无运行期配置表加载

| `命名空间.表名` | `Tables` 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| 无（`laplaceTreeRewardRows` 为源码内切片） | `LaplaceTreeNodes` | `LaplaceTreeNode{Page, Box}`（`laplace_tree.go:264`） | `buildLaplaceTreeNodes`（`laplace_tree.go:257`，不调用 `LoadSheet`） |

`Ability.Ability` 另有运行期加载入口 `loadAbilities`（`gamedata.go:2099-2126`），写入 `Tables.AbilityLevels`

### 4.4 场景块：2 个内置行集，不走 `LoadSheet`

| `命名空间.表名` | `Tables` 字段 | 主键 | 加载函数 |
| --- | --- | --- | --- |
| `SceneConfig`（内置 `SceneConfig` 行集，`protocoldata.go:203-205`） | `SceneConfigs` | 行 `ID` | `protocolDataSceneAsset`（`scenes.go:70`）→ `applySceneAsset`（`scenes.go:56`） |
| `MiniGame`（内置 `MiniGame` 行集，`protocoldata.go:210-212`） | `MiniGames` | 行 `ID` | `protocolDataSceneAsset`（`scenes.go:70`）→ `applySceneAsset`（`scenes.go:56`） |

## 5. 关键调用链与状态机

### 5.1 启动预热到索引就绪

启动只调用 `LoadProtocolData`（`gamedata.go:597`），先由 `Empty()` 建好全部空 map，再由 `warm` 按固定顺序填充；星云树索引在场景、生活、活动三块之前构建（`gamedata.go:648`、`gamedata.go:657-659`）

```mermaid
graph TD
    A[LoadProtocolData] --> B[Empty]
    B --> C[warmWithWarnings]
    C --> D[warm]
    D --> E[buildLaplaceTreeNodes]
    D --> F[loadSceneConfigs]
    D --> G[loadLifeTables]
    D --> H[loadActivityTables]
    F --> I[protocolDataSceneAsset]
    G --> J[LoadSheet]
    H --> J
    J --> K[loadProtocolDataSheet]
```

`loadAbilities` 在 `loadAreas` 内被调用（`gamedata.go:1687-1688`），`warm` 中 `loadAreas` 位于 `buildLaplaceTreeNodes` 之前（`gamedata.go:647-648`），活动与生活块在最后两步（`gamedata.go:658-659`）

### 5.2 活动登录快照

`buildActivityInitNotices`（`ext_routes.go:76`）按类型调用 `ActiveActivitiesOfTypes`，类型参数来自 `ext_routes.go:87`、`ext_routes.go:103`、`ext_routes.go:131`、`ext_routes.go:157`、`gamedata.ActivityTypeBattlePass`（`ext_routes.go:189`）与 `ext_routes.go:215`；`ActiveActivitiesOfTypes` 先构造 `allowed` 集合，再按 `NewActivityType` 与 `activityWindowContains` 过滤，最后按主表 `ID` 升序返回（`activity.go:637-656`）

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 主表行 `activity.ActivityID` 取子配置，不拿主表 `activity.ID` 当子配置 ID | `ext_routes.go:88`、`ext_routes.go:104`、`ext_routes.go:132` |
| 2 | 时间窗用 `ActivityOpenWindowMillis` 下发的强制窗口 | `activity.go:673-675`、`ext_routes.go:61-69` |
| 3 | 六个通知条目在 `ext_routes.go:239-250` 组装 | `ext_routes.go:239-250` |

### 5.3 星云树节点激活

1633 请求在 `handleAbilityBadgePageBoxActive` 中先按 `BadgeActiveBoxes` 去重，再按 `BadgeNodes` 扣成本，写入激活记录后读 `LaplaceTreeNodes` 发放奖励，回 1634（`profile_ability.go:479-544`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant T as Tables
    C->>E: 1633 AbilityBadgePageBoxActiveReq page boxId
    E->>E: BadgeActiveBoxes 去重
    E->>T: BadgeNodes page boxID 取 CostItemID CostCount
    E->>E: ConsumeItem 扣成本并写 BadgeActiveBoxes
    E->>T: LaplaceTreeNodes LaplaceTreeNode Page Box 读奖励
    E->>C: 1634 AbilityBadgePageBoxActiveRsp items
```

节点无奖励行时 `LaplaceTreeNodes` 查得空切片，循环不发道具，回包仍带 `StatusCode_OK`（`profile_ability.go:528-543`、`z_laplace_tree_no_reward_test.go:28-40`）

### 5.4 场景出生点回退

`BornPoint` 按编号精确取 `SceneConfigs[id].Borns[0]`，未命中返回零值与 `false`（`scenes.go:189-193`）；`SceneSpawnPoint` 在精确命中后回退 `SceneConfigs[9999].Borns[0]`（`scenes.go:204-209`）；`resolveSceneSpawn` 让场景进场与 1016 快照优先使用容器行（`engine.go:1830-1837`），副本 1336/1332 由 `dungeonSpawnPoint` 按副本编号取同一行（`world_dungeon.go:2542-2550`）

## 6. 并发、锁顺序与不变量

| 机制 | 位置 | 作用 |
| --- | --- | --- |
| `Tables.mu sync.RWMutex` 与 `sheetCache` | `gamedata.go:327-328`、`gamedata.go:716-732` | 读锁查缓存，未命中时写锁内二次复查再解码，同一子表并发首访只解码一次 |
| `loading atomic.Bool` | `gamedata.go:335`、`gamedata.go:623-625` | 标记启动预热阶段，只有该阶段的加载失败计入告警 |
| `loadWarnings atomic.Int64` | `gamedata.go:337-340`、`gamedata.go:762-768` | 记录子表存在但行解码失败的次数，数据缺表不计入 |
| `warm` 固定顺序 | `gamedata.go:631-660` | 单协程按序预热，星云树索引早于场景、生活、活动三块 |
| `buildLaplaceTreeNodes` 重建 map | `laplace_tree.go:261-277` | 先 `make` 新 map，再按 `(Page, Box, ItemID)` 三元组去重，重复构建不累加奖励条数（`laplace_tree_test.go:72-79`） |
| 行主键过滤 | `activity.go:228-230`、`life.go:192-194`、`scenes.go:73-76` | `id <= 0` 或 `ID == 0` 的行跳过，不写入索引 |
| 稳定排序 | `activity.go:272`、`activity.go:294-299`、`activity.go:318`、`activity.go:354`、`activity.go:397`、`activity.go:419`、`activity.go:441`、`activity.go:472`、`life.go:311`、`life.go:343`、`life.go:358`、`life.go:395`、`activity.go:654` | 子表列表与查询结果按固定字段排序，消除 map 遍历顺序影响 |
| 空表安全 | `gamedata.go:527-588`、`activity.go:495-497`、`life.go:320-323` | `Empty()` 初始化全部 map，查询入口在 `t == nil` 或 map 为 `nil` 时返回零值与 `false` |

不变量：活动奖励项只收 `ItemID > 0` 且 `Count > 0` 的行（`activity.go:481-487`）；生活配方原料只收 `itemID > 0` 的行（`life.go:207-215`）；星云树奖励只收 `ItemID != 0` 且 `Count > 0` 的行（`laplace_tree.go:273-276`）

## 7. 关联测试与验收命令

测试文件：`internal/gamedata/gamedata_test.go`（包 `gamedata`）、`internal/gamedata/life_level_test.go`（包 `gamedata`）、`internal/gamedata/laplace_tree_test.go`（包 `gamedata`）、`internal/game/z_laplace_tree_no_reward_test.go`（包 `game_test`）

### 7.1 测试清单

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestBundledActivityTables` | 12 个活动索引非空，主表 `260830105` 的 `ActivityID` 为 `2027`，按类型筛选返回对应 `NewActivityType` 的行 | `go test ./internal/gamedata -run TestBundledActivityTables -count=1` |
| `TestEmptySafeDegradation` | `Empty()` 的 12 个活动索引与查询入口均为空且返回 `false` | `go test ./internal/gamedata -run TestEmptySafeDegradation -count=1` |
| `TestBundledLifeTables` | 六类 `LifeType` 的配方、等级、技能索引非空 | `go test ./internal/gamedata -run TestBundledLifeTables -count=1` |
| `TestLifeTablesEmptySafe` | `Empty()` 的生活配方面板与技能查询返回空值 | `go test ./internal/gamedata -run TestLifeTablesEmptySafe -count=1` |
| `TestLifeLevelQuestsParsed` | 六张等级表等级连续，除采集外均能解析成就条件且条件对应 `Achieves` 行 | `go test ./internal/gamedata -run TestLifeLevelQuestsParsed -count=1` |
| `TestLifeLevelQuestsTargets` | 烹饪与钓鱼 1 级条件的 `AchieveConditionID`、`Proficiency`、`CompleteLimit` 与配置一致 | `go test ./internal/gamedata -run TestLifeLevelQuestsTargets -count=1` |
| `TestLifeLevelQuestsMissingConditionSkipped` | 空 `AchieveConditionID` 子项不写入条件，`LifeLevelDefsUpTo` 按等级上限截取 | `go test ./internal/gamedata -run TestLifeLevelQuestsMissingConditionSkipped -count=1` |
| `TestBuildLaplaceTreeNodes` | 扁平行 204 条，索引覆盖 195 个节点，奖励按 `ItemID` 升序且重复构建不累加 | `go test ./internal/gamedata -run TestBuildLaplaceTreeNodes -count=1` |
| `TestLaplaceTreeNodesLookup` | 复合键查表返回单条、多条与空结果 | `go test ./internal/gamedata -run TestLaplaceTreeNodesLookup -count=1` |
| `TestLaplaceTreeNodesWithoutRewards` | `page2/box2`、`page4/box38`、`page4/box39`、`page4/box40` 无奖励 | `go test ./internal/gamedata -run TestLaplaceTreeNodesWithoutRewards -count=1` |
| `TestLaplaceTreeNodeWithoutRewardGrantsNothing` | 1633 激活无奖励节点只扣成本，回包 `items` 为空 | `go test ./internal/game -run TestLaplaceTreeNodeWithoutRewardGrantsNothing -count=1` |
| `TestSceneSpawnPointFallback` | 精确场景出生点命中，未知场景回退主城 `9999`，均无则零值与 `false` | `go test ./internal/gamedata -run TestSceneSpawnPointFallback -count=1` |
| `TestBornPointExactLookup` | 精确命中副本出生点，未知编号不回退主城，`SceneSpawnPoint` 仍保留主城兜底 | `go test ./internal/gamedata -run TestBornPointExactLookup -count=1` |
| `TestBundledDungeonBornPoints` | 外部容器下深渊 `99030001` 与元素模拟 `220101` 返回真实出生坐标 | `go test ./internal/gamedata -run TestBundledDungeonBornPoints -count=1` |
| `TestBundledSceneSpawnAndNewTables` | 外部容器下主城 `9999` 出生点已加载 | `go test ./internal/gamedata -run TestBundledSceneSpawnAndNewTables -count=1` |
| `TestLoadSheetConcurrentFirstAccessDecodesOnce` | 同一子表并发首访只解码一次 | `go test ./internal/gamedata -run TestLoadSheetConcurrentFirstAccessDecodesOnce -count=1` |

共 16 个顶层测试函数

### 7.2 补充命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/gamedata -v` | 运行该包全部测试 |
| `go test ./internal/gamedata -race -v` | 在竞态检测下运行该包全部测试 |
| `go test ./internal/game -run TestMoonStone -v` | 运行星云树无奖励节点相关测试 |

测试用协议数据由 `protocoldata.LoadFromEnv()` 按 `OPENFIELD_TABLES` 读取外部容器（`gamedata_test.go:189-200`）
