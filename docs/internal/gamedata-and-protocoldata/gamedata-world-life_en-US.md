# Activities, life professions, laplace tree, and scene tables

> Source files: `internal/gamedata/activity.go`, `internal/gamedata/life.go`, `internal/gamedata/laplace_tree.go`, `internal/gamedata/scenes.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

All line numbers refer to the corresponding files relative to the repository root

## 1. Module positioning and responsibility boundaries

### 1.1 Scope of responsibility

| Responsibility | Implementation location | Description |
| --- | --- | --- |
| Activity main table and subsheet indexes | `activity.go:212-220`, `activity.go:222-476` | Seven Excel namespaces contain 12 subsheets in total, loaded into 12 `Tables` fields with corresponding query functions (`activity.go:494-621`) |
| Activity type filtering and open time | `activity.go:628-684`, `activity.go:691-699` | `ActiveActivitiesOfTypes` filters and sorts by `NewActivityType`, `activityWindowContains` judges using a forced open window, and `ActivityTimeMillis` parses table times using a fixed UTC+8 |
| Life profession recipes, levels, and spell indexes | `life.go:165-184`, `life.go:186-315` | Six `LifeType` categories each have three tables, written into the three-tier maps `LifeRecipes`, `LifeLevels`, and `LifeSpells` |
| Laplace Tree reward table and index | `laplace_tree.go:45-250`, `laplace_tree.go:257-278` | Flat reward rows `laplaceTreeRewardRows` in the source; a `Tables.LaplaceTreeNodes` composite-key index is built at runtime |
| Scene and minigame spawn points | `scenes.go:45-104`, `scenes.go:189-209` | Builds `SceneConfigs` and `MiniGames` from built-in protocol data scene row sets; `BornPoint` resolves an exact spawn by ID, and `SceneSpawnPoint` adds the main-city fallback |

### 1.2 Out of scope

| Out-of-scope item | Basis |
| --- | --- |
| Does not handle protocol requests or responses | None of the four files has an `OnPacket` branch; request dispatch is in `OnPacket` at `internal/game/engine.go:366`, and the activity snapshot is built at `internal/game/ext_routes.go:76` |
| Does not persist player state | All four index blocks are initialized in memory by `gamedata.Empty()` (`gamedata.go:527-588`) and warmed up at startup by `LoadProtocolData` (`gamedata.go:597-614`); no path writing to a file or database is found in the source |
| Does not grant items or deduct costs | During laplace tree activation, cost deduction and item granting are done in `internal/game/profile_ability.go:511-535`; this package only provides the reward index |
| Does not parse config descriptors or row sets | `LoadSheet` delegates to `loadProtocolDataSheet` (`gamedata.go:676-680`, `gamedata.go:714-755`); descriptors come from `protocoldata.DescriptorFiles` (`gamedata.go:667-669`) |
| Does not compute life skill operation results | `life.go:317-417` only provides query functions; crafting, leveling up, and achievement pushing are in `internal/game/life_skill.go` |

### 1.3 Boundaries with neighboring modules

| Neighboring module | Boundary | Source reference |
| --- | --- | --- |
| `internal/protocoldata` | Provides `TableRows`, `SceneRows`, `MiniGameRows`, and descriptor bytes | `protocoldata/protocoldata.go:154-212`, `scenes.go:72`, `scenes.go:96`, `gamedata.go:733-751` |
| `internal/game` | Reads indexes through `Tables` query functions and the `LaplaceTreeNodes` field; does not read config tables directly | `internal/game/ext_routes.go:87-235`, `internal/game/life_skill.go:221-1293`, `internal/game/profile_ability.go:530`, `internal/game/engine.go:1559` |
| `internal/protocol` | This module does not construct protocol frames; message names are indexed by MsgID in the protocol registry | `internal/protocol/registry.go:43`, `internal/protocol/registry.go:70` |

## 2. Core data structures and persistence

All four index blocks are initialized as empty maps or empty slices by `gamedata.Empty()` (`gamedata.go:527-588`) and filled in `LoadProtocolData` via `warmWithWarnings` → `warm` (`gamedata.go:597-660`); they are reconstructed after a process restart and are not persisted. `laplaceTreeRewardRows` is a package-level slice compiled into the binary (`laplace_tree.go:45`) and does not go through `LoadSheet`

### 2.1 Activity table structures and fields

| Struct | Line | Fields |
| --- | --- | --- |
| `ActivityDef` | `activity.go:36-51` | `ID`, `AnnouncedTime`, `OpeningTime`, `ClosingTime`, `PhotoURL`, `PCURL`, `TextID`, `IconID`, `Index`, `QuestID`, `DialogID`, `ActivityID`, `NewActivityType`, `Moments` |
| `ActivityMomentDef` | `activity.go:56-59` | `OpeningMoment`, `ClosingMoment` |
| `ActivitySignDef` | `activity.go:64-67` | `ID`, `Items` |
| `ActivitySignDayDef` | `activity.go:72-75` | `Day`, `Rewards` |
| `ActivityQuestDef` | `activity.go:80-84` | `ID`, `ProgressRewardID`, `Achieves` |
| `ActivityQuestAchieveDef` | `activity.go:89-93` | `Day`, `AchieveID`, `Rewards` |
| `ActivityQuestProgressRewardDef` | `activity.go:98-104` | `Index`, `ConditionItemID`, `ConditionItemNum`, `RewardItemID`, `RewardItemNum` |
| `ActivityRegularDef` | `activity.go:109-117` | `ID`, `DailyPoolID`, `DailyRefreshPoolID`, `RandomPoolID`, `PoolID`, `NPCID`, `NpcShopID` |
| `ActivityRegularAchieveDef` | `activity.go:122-126` | `AchieveID`, `Days`, `Rewards` |
| `ActivityTurntableDef` | `activity.go:131-143` | `ID`, `TurntablePoolID`, `TextID`, `CostItemID`, `ShowCharacter`, `FirstOneNeedItemNum`, `OneNeedItemNum`, `ShowBgIndex`, `Reward5`, `ShowFashions`, `NewTurntableType` |
| `ActivityTurntablePoolItemDef` | `activity.go:148-155` | `Index`, `ItemID`, `ItemNum`, `LimitNum`, `Weight`, `IsSpecial` |
| `ActivityTurntableRewardDef` | `activity.go:160-165` | `ID`, `FinishItemID`, `FinishItemNum`, `ProgressRewards` |
| `ActivityTurntableProgressRewardDef` | `activity.go:170-175` | `Index`, `Num`, `RewardItemID`, `RewardItemNum` |
| `ActivityGiftDef` | `activity.go:180-184` | `ID`, `ShopID`, `Items` |
| `ActivityGiftAchieveDef` | `activity.go:189-192` | `AchieveID`, `Rewards` |
| `ActivityInviteDef` | `activity.go:197-201` | `ID`, `InvitorQuestGroup`, `Rewards` |
| `ActivityInviteQuestDef` | `activity.go:206-210` | `AchieveID`, `CompleteID`, `Rewards` |

There are 12 corresponding `Tables` fields: `Activities`, `ActivitySigns`, `ActivityQuests`, `ActivityQuestRewards`, `ActivityRegulars`, `ActivityRegularPools`, `ActivityTurntables`, `ActivityTurntablePools`, `ActivityTurntableRewards`, `ActivityGifts`, `ActivityInvites`, `ActivityInviteQuests` (`gamedata.go:410-421`)

### 2.2 Life profession table structures and fields

| Struct | Line | Fields |
| --- | --- | --- |
| `LifeRecipeDef` | `life.go:37-48` | `ID`, `LifeType`, `OutputItemID`, `UnlockLevel`, `NeedTime`, `ProficiencyGain`, `CookToolType`, `FishSizeType`, `Materials`, `QuestRewards` |
| `LifeRecipeQuestReward` | `life.go:27-30` | `AchieveConditionID`, `RewardID` |
| `LifeLevelDef` | `life.go:62-72` | `ID`, `LifeType`, `Level`, `Proficiency`, `CostItemID`, `CostCount`, `NeedItemID`, `NeedItemCount`, `Quests` |
| `LifeLevelQuestDef` | `life.go:53-57` | `AchieveConditionID`, `Proficiency`, `CompleteLimit` |
| `LifeSpellDef` | `life.go:92-97` | `ID`, `LifeType`, `MaxLevel`, `Levels` |
| `LifeSpellLevelDef` | `life.go:77-87` | `Level`, `NeedLifeLevel`, `NeedTime`, `NeedCurrencyID`, `NeedCurrencyCount`, `NeedItems`, `EffectType`, `Param1`, `Param2` |
| `lifeRecipeSpec` | `life.go:102-111` | `excel`, `sheet`, `levelField`, `outputField`, `materialsField`, `materialID`, `materialCount`, `questField` |
| `lifeLevelSpec` | `life.go:129-133` | `excel`, `sheet`, `questField` |
| `lifeSpellSpec` | `life.go:116-124` | `excel`, `sheet`, `itemsField`, `needLifeLevel`, `needItemField`, `param1Field`, `param2Field` |

`ItemAmount` is defined at `scenes.go:35-38` with fields `ItemID` and `Count`; it is shared by recipe materials, skill costs, and laplace tree rewards. The corresponding `Tables` fields are `LifeRecipes`, `LifeLevels`, and `LifeSpells`, all two-level `map[int32]map[uint32]*...` structures (`gamedata.go:423-425`)

The values of the six `LifeType` constants are at `life.go:15-22`: `LifeTypeCooking=1`, `LifeTypeFishing=2`, `LifeTypeMaking=3`, `LifeTypeHandicraft=4`, `LifeTypeSewing=5`, `LifeTypeGathering=6`

### 2.3 Laplace Tree reward table structures and fields

| Struct | Line | Fields |
| --- | --- | --- |
| `LaplaceTreeRewardRow` | `laplace_tree.go:35-40` | `Page uint32`, `Box uint32`, `ItemID uint32`, `Count int64` |
| `LaplaceTreeNode` | `gamedata.go:431-434` | `Page uint32`, `Box uint32` |
| `RewardItem` | `gamedata.go:1816-1819` | `ItemID uint32`, `Count uint32` |

| Data object | Line | Description |
| --- | --- | --- |
| `laplaceTreeRewardRows` | `laplace_tree.go:45-250` | Flat reward rows, 204 entries in total, covering 199 nodes, sorted in ascending order by `Page`, `Box`, and `ItemID` (`laplace_tree.go:42-44`) |
| `Tables.LaplaceTreeNodes` | `gamedata.go:394-397`, `gamedata.go:551` | `map[LaplaceTreeNode][]RewardItem`, indexed by a composite key of page and box, built at startup by `buildLaplaceTreeNodes` |

The 204 rewards cover 199 nodes: 195 nodes have item rewards, and 4 nodes have no reward row (`laplace_tree.go:6-7`, `laplace_tree_test.go:46-51`)

| Item | Rule | Source reference |
| --- | --- | --- |
| 4 nodes without items | `page2/box2`, `page4/box38`, `page4/box39`, and `page4/box40` have no reward row; on receiving an activation request they only deduct the cost and grant no items | `laplace_tree.go:6-11`, `laplace_tree.go:21-25` |
| Runtime index | `buildLaplaceTreeNodes` groups flat rows by `LaplaceTreeNode{Page, Box}` into `Tables.LaplaceTreeNodes map[LaplaceTreeNode][]RewardItem` | `laplace_tree.go:252-277`, `gamedata.go:397`, `gamedata.go:648` |

### 2.4 Scene and minigame structures

| Struct | Line | Fields |
| --- | --- | --- |
| `SceneBornPoint` | `scenes.go:20` | Type alias of `protocoldata.SceneBornPoint`, using `PosX`, `PosY`, `PosZ`, `RotX`, `RotY`, `RotZ`, fixed-point integers (`scenes.go:84-91`) |
| `SceneConfigEntry` | `scenes.go:25` | Type alias of `protocoldata.SceneConfigEntry`, using `ID`, `Borns` (`scenes.go:77`, `scenes.go:93`) |
| `MiniGameConfigEntry` | `scenes.go:30` | Type alias of `protocoldata.MiniGameConfigEntry`, using `ID`, `SceneID` (`scenes.go:101`) |
| `ItemAmount` | `scenes.go:35-38` | `ItemID uint32`, `Count uint32` |

The corresponding `Tables` fields are `SceneConfigs` and `MiniGames` (`gamedata.go:408-409`), written by `applySceneAsset` (`scenes.go:56-63`)

## 3. Protocol and entry-point inventory

This module has no protocol entry point; none of the four files appears in the `OnPacket` branch at `internal/game/engine.go:366`; the upper layer calls the query functions along the MsgID paths below; `ActivityOpenWindowMillis` returns the lower and upper bounds in Unix milliseconds (`activity.go:673-675`), and `openTime` and `closeTime` in the snapshot use this value (`ext_routes.go:95-96`)

| MsgID | Message name | Direction | Handler | Core fields and units |
| --- | --- | --- | --- | --- |
| 1984 | `ActivitySignInDataNotice` | Server→client | `buildActivityInitNotices` (`ext_routes.go:76`) | `info[].activityId`, `openTime`/`closeTime` in Unix milliseconds, `rewardId` (`ext_routes.go:93-99`) |
| 1990 | `ActivityQuestDataNotice` | Server→client | `buildActivityInitNotices` | `info[].activityId`, `progressReward`, `rewardAchieve`, `openDay` (`ext_routes.go:120-127`) |
| 1994 | `ActivityRegularDataNotice` | Server→client | `buildActivityInitNotices` | `info[].dailyAchieve`, `poolAchieve`, `dailyRefreshAchieve` (`ext_routes.go:145-153`) |
| 2124 | `ActivityGiftDataNotice` | Server→client | `buildActivityInitNotices` | `info[].rewardedIdLst`, `hasBuy` (`ext_routes.go:172-178`) |
| 2138 | `ActivityBattlePassInfoNotice` | Server→client | `buildActivityInitNotices` | `info[].level`, `totalExp`, `currentExp`, `freeLvRewardLst`, `paymentLvRewardLst` (`ext_routes.go:197-211`) |
| 2634 | `ActivityTurntableDataNotice` | Server→client | `buildActivityInitNotices` | `activities[].items`, `singleDiscount` (`ext_routes.go:229-236`) |
| 1369 | `GetLifeInfoReq` | Client→server | `HandleGetLifeInfo` (`engine.go:509`) | reads all life profession information |
| 1379 | `CookingFoodReq` | Client→server | `handleLifeCraftTracked` (`engine.go:510`) | `food_id`, hits `LifeRecipes[LifeTypeCooking]` (`life_skill.go:725`) |
| 1381 | `MakePropReq` | Client→server | `handleLifeCraftTracked` (`engine.go:512`) | craft ID, hits `LifeRecipes[LifeTypeMaking]` |
| 1383 | `HandicraftReq` | Client→server | `handleLifeCraftTracked` (`engine.go:514`) | handicraft ID, hits `LifeRecipes[LifeTypeHandicraft]` |
| 1385 | `SewingReq` | Client→server | `handleLifeCraftTracked` (`engine.go:516`) | `Sewing_id`, hits `LifeRecipes[LifeTypeSewing]` |
| 1389 | `LifeLeveUpReq` | Client→server | `HandleLifeLevelUp` (`engine.go:521`) | reads `LifeLevels[lifeType][curLevel+1]` (`life_skill.go:1221`) |
| 1393 | `LifeSkillLevelUpReq` | Client→server | `HandleLifeSkillLevelUp` (`engine.go:525`) | reads `LifeSpells[lifeType]` (`life_skill.go:1293`) |
| 1395 | `GetLifeSkillReq` | Client→server | `HandleGetLifeSkill` (`engine.go:527`) | `life_type`, reads `LifeSpellsByType` (`life_skill.go:221`) |
| 1397 | `FishingReq` | Client→server | `HandleFishing` (`engine.go:529`) | reads `LifeRecipes[LifeTypeFishing]` (`life_skill.go:454`) |
| 1633 | `AbilityBadgePageBoxActiveReq` | Client→server | `handleAbilityBadgePageBoxActive` (`engine.go:611`) | `page`, `boxId`, forming `LaplaceTreeNode` (`profile_ability.go:482-483`, `profile_ability.go:530`) |
| 1634 | `AbilityBadgePageBoxActiveRsp` | Server→client | `handleAbilityBadgePageBoxActive` | `status`, `page`, `boxId`, `items` (`profile_ability.go:538-543`) |
| 1016 | `SceneDataNotice` | Server→client | `buildLiveScenePlayer` (`engine.go:1738`) | spawn point resolved through `resolveSceneSpawn` from `SceneSpawnPoint`'s `PosX/Y/Z` and `RotX/Y/Z` (`engine.go:1830-1837`) |

## 4. Configuration table dependencies

Of the four blocks, 30 tables go through `Tables.LoadSheet`; all use `loadProtocolDataSheet` with `excelName + "." + sheetName` as the cache key, and rows are indexed by `getInt32(row, "ID")` (`gamedata.go:714-755`); when a table does not exist, `LoadSheet` returns `os.ErrNotExist`, and each load function returns directly, preserving the initialized empty map

### 4.1 Activity block: 12 tables

| `Namespace.table name` | `Tables` field | Primary key | Load function |
| --- | --- | --- | --- |
| `Activity.Activity` | `Activities` | row `ID` | `loadActivities` (`activity.go:222`) |
| `ActivitySign.ActivitySign` | `ActivitySigns` | row `ID` | `loadActivitySigns` (`activity.go:256`) |
| `ActivityQuest.ActivityQuest` | `ActivityQuests` | row `ID` | `loadActivityQuests` (`activity.go:277`) |
| `ActivityQuest.ActivityQuestReward` | `ActivityQuestRewards` | row `ID` | `loadActivityQuests` (`activity.go:303`) |
| `ActivityRegular.ActivityRegular` | `ActivityRegulars` | row `ID` | `loadActivityRegulars` (`activity.go:324`) |
| `ActivityRegular.ActivityRegularPool` | `ActivityRegularPools` | row `ID` | `loadActivityRegulars` (`activity.go:341`) |
| `ActivityTurntable.ActivityTurntable` | `ActivityTurntables` | row `ID` | `loadActivityTurntables` (`activity.go:360`) |
| `ActivityTurntable.TurntablePool` | `ActivityTurntablePools` | row `ID` | `loadActivityTurntables` (`activity.go:381`) |
| `ActivityTurntable.TurntableReward` | `ActivityTurntableRewards` | row `ID` | `loadActivityTurntables` (`activity.go:401`) |
| `ActivityGift.ActivityGift` | `ActivityGifts` | row `ID` | `loadActivityGifts` (`activity.go:425`) |
| `ActivityInvite.ActivityInvite` | `ActivityInvites` | row `ID` | `loadActivityInvites` (`activity.go:446`) |
| `ActivityInvite.ActivityInviteQuest` | `ActivityInviteQuests` | row `ID` | `loadActivityInvites` (`activity.go:459`) |

### 4.2 Life block: 18 tables

| `Namespace.table name` | `Tables` field | Primary key | Load function |
| --- | --- | --- | --- |
| `Cooking.CookFood` | `LifeRecipes[LifeTypeCooking]` | row `ID` | `loadLifeRecipes` (`life.go:136`, `life.go:186`) |
| `Cooking.CookLevel` | `LifeLevels[LifeTypeCooking]` | row `ID`, written with key `Level` (`life.go:255`) | `loadLifeLevels` (`life.go:148`, `life.go:232`) |
| `Cooking.CookSpell` | `LifeSpells[LifeTypeCooking]` | row `ID` | `loadLifeSpells` (`life.go:157`, `life.go:277`) |
| `Fishing.FishingInfo` | `LifeRecipes[LifeTypeFishing]` | row `ID` | `loadLifeRecipes` (`life.go:137`) |
| `Fishing.FishingLevel` | `LifeLevels[LifeTypeFishing]` | row `ID`, written with key `Level` | `loadLifeLevels` (`life.go:149`) |
| `Fishing.FishingSpell` | `LifeSpells[LifeTypeFishing]` | row `ID` | `loadLifeSpells` (`life.go:158`) |
| `Make.MakeItem` | `LifeRecipes[LifeTypeMaking]` | row `ID` | `loadLifeRecipes` (`life.go:138`) |
| `Make.MakeLevel` | `LifeLevels[LifeTypeMaking]` | row `ID`, written with key `Level` | `loadLifeLevels` (`life.go:150`) |
| `Make.MakeSpell` | `LifeSpells[LifeTypeMaking]` | row `ID` | `loadLifeSpells` (`life.go:159`) |
| `Handicraft.HandicraftItem` | `LifeRecipes[LifeTypeHandicraft]` | row `ID` | `loadLifeRecipes` (`life.go:139`) |
| `Handicraft.HandicraftLevel` | `LifeLevels[LifeTypeHandicraft]` | row `ID`, written with key `Level` | `loadLifeLevels` (`life.go:151`) |
| `Handicraft.HandicraftSpell` | `LifeSpells[LifeTypeHandicraft]` | row `ID` | `loadLifeSpells` (`life.go:160`) |
| `Spin.SpinItem` | `LifeRecipes[LifeTypeSewing]` | row `ID` | `loadLifeRecipes` (`life.go:140`) |
| `Spin.SpinLevel` | `LifeLevels[LifeTypeSewing]` | row `ID`, written with key `Level` | `loadLifeLevels` (`life.go:152`) |
| `Spin.SpinSpell` | `LifeSpells[LifeTypeSewing]` | row `ID` | `loadLifeSpells` (`life.go:161`) |
| `LifeGather.LifeGatherItem` | `LifeRecipes[LifeTypeGathering]` | row `ID` | `loadLifeRecipes` (`life.go:141`) |
| `LifeGather.LifeGather` | `LifeLevels[LifeTypeGathering]` | row `ID`, written with key `Level` | `loadLifeLevels` (`life.go:153`) |
| `LifeGather.LifeGatherSpell` | `LifeSpells[LifeTypeGathering]` | row `ID` | `loadLifeSpells` (`life.go:162`) |

### 4.3 Laplace Tree block: no runtime config table loading

| `Namespace.table name` | `Tables` field | Primary key | Load function |
| --- | --- | --- | --- |
| None (`laplaceTreeRewardRows` is an in-source slice) | `LaplaceTreeNodes` | `LaplaceTreeNode{Page, Box}` (`laplace_tree.go:264`) | `buildLaplaceTreeNodes` (`laplace_tree.go:257`, does not call `LoadSheet`) |

`Ability.Ability` also has a runtime loading entry, `loadAbilities` (`gamedata.go:2099-2126`), which writes to `Tables.AbilityLevels`

### 4.4 Scene block: 2 built-in row sets, not via `LoadSheet`

| `Namespace.table name` | `Tables` field | Primary key | Load function |
| --- | --- | --- | --- |
| `SceneConfig` (built-in `SceneConfig` row set, `protocoldata.go:203-205`) | `SceneConfigs` | row `ID` | `protocolDataSceneAsset` (`scenes.go:70`) → `applySceneAsset` (`scenes.go:56`) |
| `MiniGame` (built-in `MiniGame` row set, `protocoldata.go:210-212`) | `MiniGames` | row `ID` | `protocolDataSceneAsset` (`scenes.go:70`) → `applySceneAsset` (`scenes.go:56`) |

## 5. Key call chains and state machine

### 5.1 Startup warm-up to index readiness

Startup calls only `LoadProtocolData` (`gamedata.go:597`): `Empty()` first creates all empty maps, then `warm` fills them in a fixed order; the laplace tree index is built before the scene, life, and activity blocks (`gamedata.go:648`, `gamedata.go:657-659`)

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

`loadAbilities` is called within `loadAreas` (`gamedata.go:1687-1688`); in `warm`, `loadAreas` comes before `buildLaplaceTreeNodes` (`gamedata.go:647-648`), and the activity and life blocks are the last two steps (`gamedata.go:658-659`)

### 5.2 Activity login snapshot

`buildActivityInitNotices` (`ext_routes.go:76`) calls `ActiveActivitiesOfTypes` by type; type arguments come from `ext_routes.go:87`, `ext_routes.go:103`, `ext_routes.go:131`, `ext_routes.go:157`, `gamedata.ActivityTypeBattlePass` (`ext_routes.go:189`), and `ext_routes.go:215`; `ActiveActivitiesOfTypes` first builds the `allowed` set, then filters by `NewActivityType` and `activityWindowContains`, and finally returns in ascending order of the main table `ID` (`activity.go:637-656`)

| Step | Action | Source location |
| --- | --- | --- |
| 1 | The main table row uses `activity.ActivityID` to fetch the subsheet config; the main table `activity.ID` is not used as the subsheet config ID | `ext_routes.go:88`, `ext_routes.go:104`, `ext_routes.go:132` |
| 2 | The time window uses the forced window delivered by `ActivityOpenWindowMillis` | `activity.go:673-675`, `ext_routes.go:61-69` |
| 3 | Six notice entries are assembled at `ext_routes.go:239-250` | `ext_routes.go:239-250` |

### 5.3 Laplace Tree node activation

The 1633 request is first deduplicated by `BadgeActiveBoxes` in `handleAbilityBadgePageBoxActive`, then the cost is deducted by `BadgeNodes`; after writing the activation record, rewards are granted by reading `LaplaceTreeNodes`, and 1634 is returned (`profile_ability.go:479-544`)

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant T as Tables
    C->>E: 1633 AbilityBadgePageBoxActiveReq page boxId
    E->>E: BadgeActiveBoxes deduplication
    E->>T: BadgeNodes page boxID get CostItemID CostCount
    E->>E: ConsumeItem deduct cost and write BadgeActiveBoxes
    E->>T: LaplaceTreeNodes LaplaceTreeNode Page Box read rewards
    E->>C: 1634 AbilityBadgePageBoxActiveRsp items
```

When a node has no reward row, `LaplaceTreeNodes` yields an empty slice; the loop grants no items, and the response still carries `StatusCode_OK` (`profile_ability.go:528-543`, `z_laplace_tree_no_reward_test.go:28-40`)

### 5.4 Scene spawn point fallback

`BornPoint` resolves the exact `SceneConfigs[id].Borns[0]` and returns a zero value and `false` on a miss (`scenes.go:189-193`); `SceneSpawnPoint` adds the `SceneConfigs[9999].Borns[0]` fallback after an exact miss (`scenes.go:204-209`); `resolveSceneSpawn` makes scene entry and the 1016 snapshot prefer the container row (`engine.go:1830-1837`), while dungeon 1336/1332 responses use the same row through `dungeonSpawnPoint` by dungeon ID (`world_dungeon.go:2542-2550`)

## 6. Concurrency, lock order, and invariants

| Mechanism | Location | Effect |
| --- | --- | --- |
| `Tables.mu sync.RWMutex` and `sheetCache` | `gamedata.go:327-328`, `gamedata.go:716-732` | The cache is checked under a read lock; on a miss, a second check inside the write lock precedes decoding, so concurrent first access to the same subsheet decodes only once |
| `loading atomic.Bool` | `gamedata.go:335`, `gamedata.go:623-625` | Marks the startup warm-up phase; only load failures in that phase count toward warnings |
| `loadWarnings atomic.Int64` | `gamedata.go:337-340`, `gamedata.go:762-768` | Counts cases where a subsheet exists but row decoding fails; missing tables do not count |
| Fixed `warm` order | `gamedata.go:631-660` | A single goroutine warms in sequence; the laplace tree index comes before the scene, life, and activity blocks |
| `buildLaplaceTreeNodes` rebuilds the map | `laplace_tree.go:261-277` | First `make`s a new map, then deduplicates by the `(Page, Box, ItemID)` triple; repeated builds do not accumulate reward entries (`laplace_tree_test.go:72-79`) |
| Row primary-key filtering | `activity.go:228-230`, `life.go:192-194`, `scenes.go:73-76` | Rows with `id <= 0` or `ID == 0` are skipped and not written to the index |
| Stable sorting | `activity.go:272`, `activity.go:294-299`, `activity.go:318`, `activity.go:354`, `activity.go:397`, `activity.go:419`, `activity.go:441`, `activity.go:472`, `life.go:311`, `life.go:343`, `life.go:358`, `life.go:395`, `activity.go:654` | Subsheet lists and query results are sorted by fixed fields, eliminating the effect of map iteration order |
| Empty-table safety | `gamedata.go:527-588`, `activity.go:495-497`, `life.go:320-323` | `Empty()` initializes all maps; query entry points return a zero value and `false` when `t == nil` or a map is `nil` |

Invariants: activity reward items keep only rows with `ItemID > 0` and `Count > 0` (`activity.go:481-487`); life recipe materials keep only rows with `itemID > 0` (`life.go:207-215`); laplace tree rewards keep only rows with `ItemID != 0` and `Count > 0` (`laplace_tree.go:273-276`)

## 7. Related tests and acceptance commands

Test files: `internal/gamedata/gamedata_test.go` (package `gamedata`), `internal/gamedata/life_level_test.go` (package `gamedata`), `internal/gamedata/laplace_tree_test.go` (package `gamedata`), `internal/game/z_laplace_tree_no_reward_test.go` (package `game_test`)

### 7.1 Test inventory

| Test function | Verification | Command |
| --- | --- | --- |
| `TestBundledActivityTables` | 12 activity indexes are non-empty; the main table row `260830105` has `ActivityID` `2027`; filtering by type returns rows with the corresponding `NewActivityType` | `go test ./internal/gamedata -run TestBundledActivityTables -count=1` |
| `TestEmptySafeDegradation` | The 12 activity indexes and query entry points of `Empty()` are empty and return `false` | `go test ./internal/gamedata -run TestEmptySafeDegradation -count=1` |
| `TestBundledLifeTables` | Recipe, level, and spell indexes for all six `LifeType` categories are non-empty | `go test ./internal/gamedata -run TestBundledLifeTables -count=1` |
| `TestLifeTablesEmptySafe` | `Empty()`'s life recipe panel and spell queries return empty values | `go test ./internal/gamedata -run TestLifeTablesEmptySafe -count=1` |
| `TestLifeLevelQuestsParsed` | Levels in the six level tables are continuous; except for gathering, achievement conditions can be parsed and the conditions correspond to `Achieves` rows | `go test ./internal/gamedata -run TestLifeLevelQuestsParsed -count=1` |
| `TestLifeLevelQuestsTargets` | The `AchieveConditionID`, `Proficiency`, and `CompleteLimit` of the level-1 conditions for cooking and fishing match the config | `go test ./internal/gamedata -run TestLifeLevelQuestsTargets -count=1` |
| `TestLifeLevelQuestsMissingConditionSkipped` | Subentries with an empty `AchieveConditionID` are not written as conditions; `LifeLevelDefsUpTo` truncates at the level cap | `go test ./internal/gamedata -run TestLifeLevelQuestsMissingConditionSkipped -count=1` |
| `TestBuildLaplaceTreeNodes` | 204 flat rows; the index covers 195 nodes; rewards are in ascending `ItemID` order and repeated builds do not accumulate | `go test ./internal/gamedata -run TestBuildLaplaceTreeNodes -count=1` |
| `TestLaplaceTreeNodesLookup` | Composite-key lookups return single, multiple, and empty results | `go test ./internal/gamedata -run TestLaplaceTreeNodesLookup -count=1` |
| `TestLaplaceTreeNodesWithoutRewards` | No rewards for `page2/box2`, `page4/box38`, `page4/box39`, and `page4/box40` | `go test ./internal/gamedata -run TestLaplaceTreeNodesWithoutRewards -count=1` |
| `TestLaplaceTreeNodeWithoutRewardGrantsNothing` | Activating a node without rewards via 1633 deducts only the cost, and the response `items` is empty | `go test ./internal/game -run TestLaplaceTreeNodeWithoutRewardGrantsNothing -count=1` |
| `TestSceneSpawnPointFallback` | An exact scene spawn point hits; an unknown scene falls back to main city `9999`; if neither exists, a zero value and `false` are returned | `go test ./internal/gamedata -run TestSceneSpawnPointFallback -count=1` |
| `TestBornPointExactLookup` | An exact dungeon born point hits; an unknown ID does not fall back to the main city, while `SceneSpawnPoint` keeps the main-city fallback | `go test ./internal/gamedata -run TestBornPointExactLookup -count=1` |
| `TestBundledDungeonBornPoints` | With an external container, Abyss `99030001` and element simulation `220101` return their real born coordinates | `go test ./internal/gamedata -run TestBundledDungeonBornPoints -count=1` |
| `TestBundledSceneSpawnAndNewTables` | With an external container, the main city `9999` spawn point is loaded | `go test ./internal/gamedata -run TestBundledSceneSpawnAndNewTables -count=1` |
| `TestLoadSheetConcurrentFirstAccessDecodesOnce` | Concurrent first access to the same subsheet decodes only once | `go test ./internal/gamedata -run TestLoadSheetConcurrentFirstAccessDecodesOnce -count=1` |

16 top-level test functions in total

### 7.2 Supplementary commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/gamedata -v` | Run all tests in this package |
| `go test ./internal/gamedata -race -v` | Run all tests in this package under the race detector |
| `go test ./internal/game -run TestMoonStone -v` | Run tests related to laplace tree nodes without rewards |

Test protocol data is read from an external container via `OPENFIELD_TABLES` by `protocoldata.LoadFromEnv()` (`gamedata_test.go:189-200`)
