# Dungeons, Combat Extensions, the Abyss, and Boss Rush

> Source files: `internal/game/world_dungeon.go`, `internal/game/combat_world_ext.go`, `internal/game/abyss_bossrush.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Description |
| --- | --- | --- |
| World exploration and collection | `internal/game/world_dungeon.go:862-991` | Collectible registration and reward claims, collectible ID queries; state written to `world/state_json` in `player_kv` |
| Treasure boxes, drops, and gathering | `internal/game/world_dungeon.go:991-1187` | Box opening, pickup, monster drop pickup, and gathering; reward pools derived from static tables |
| Exploration dispatch and interval exploration | `internal/game/world_dungeon.go:1258-1531`, `internal/game/world_dungeon.go:1588-2291` | Dispatch start / acceleration / reward claim / cancellation; interval discovery, start, acceleration, friend joining, and reward claims |
| Dungeon entry, exit, and settlement | `internal/game/world_dungeon.go:2392-2552` | Dungeon view, entry, exit, settlement, and sweep; records the return scene and channel |
| Moon stones and wishing trees | `internal/game/world_dungeon.go:2585-2786` | Moon shadow spot claims, moon stone info, wishing tree list and unlocking |
| Challenges, puzzles, and combat extensions | `internal/game/combat_world_ext.go:381-663` | Challenge results, puzzle states, flag battles, encounter battles, and dynamic treasure box indices |
| Dungeon extensions and inscription disassembly | `internal/game/combat_world_ext.go:665-852`, `internal/game/combat_world_ext.go:984-1346` | Dungeon re-entry, quest/star reward claims, dungeon timing, inscription inlaying and removal, and equipment disassembly |
| General game and archaeology messages | `internal/game/combat_world_ext.go:782-786`, `internal/game/combat_world_ext.go:872-906`, `internal/game/combat_world_ext.go:1399-1533` | Temporary packs, voice collection, character death and gathering weapons, transmission, and archaeology treasure hunting |
| Abyss and BossRush | `internal/game/abyss_bossrush.go:440-834` | Abyss info, team formation, quest reward claims, leaderboard responses; BossRush season, stage, battle record, and ranking responses |

### 1.2 Scope Not Covered

| Excluded Responsibility | Basis |
| --- | --- |
| Does not handle MsgID routing | All three handlers are invoked by the `switch msgID` in `Engine.OnPacket` (`internal/game/engine.go:437-954`); authentication and deduplication run before the handlers are entered (`internal/game/engine.go:372-435`) |
| Does not load static tables | The three modules only call read interfaces such as `e.tables.LoadSheet` and `e.configInt32` (`internal/game/world_dungeon.go:35-71`, `internal/game/combat_world_ext.go:38-82`, `internal/game/abyss_bossrush.go:227-339`); table loading lives in `internal/gamedata` |
| Does not handle low-level persistence of inventory and equipment bags | The storage layer is called via `loadInventory` / `saveInventory` and `loadEquipBag` / `saveEquipBag` (`internal/game/world_dungeon.go:722-743`, `internal/game/combat_world_ext.go:796-805`, `internal/game/combat_world_ext.go:1175-1251`) |
| Does not handle moon shadow spot placement or 1016 snapshot assembly | The placement state machine is in `internal/game/world_interact.go:578`; the riddles/dungeons snapshot of `1016 SceneDataNotice` is assembled by `buildWorldCombatSnapshot` (`internal/game/world_interact.go:1626-1690`) and `buildWorldDungeonSnapshot` (`internal/game/world_interact.go:1695-1710`) after they read the save fields covered in this document |
| Does not provide a real leaderboard service | The abyss friend and all-server leaderboards and the BossRush friend leaderboard, detail, and terminate interfaces only return empty lists or statuses (`internal/game/abyss_bossrush.go:550-562`, `internal/game/abyss_bossrush.go:775-802`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/game/engine.go` | Provides `invMu` (`internal/game/engine.go:89`), `playerLocks` (`internal/game/engine.go:78`), and the rewards granting entry point; the three handlers are implemented as `Engine` methods | `internal/game/engine.go:68-121` |
| `internal/gamedata` | Provides `Tables.LoadSheet`, `PoolRewards`, `BlessTrees`, `FlagIDs`, and `GlobalInt` | `internal/game/world_dungeon.go:39`, `internal/game/world_dungeon.go:1001-1025`, `internal/game/world_dungeon.go:2656`, `internal/game/world_dungeon.go:2022` |
| `internal/game/unlock.go` | Provides `blessTreeOpen` and `blessTreeUnlockNode`; the unlocking handler only consumes their return values | `internal/game/unlock.go:61`, `internal/game/unlock.go:74`, `internal/game/world_dungeon.go:2708`, `internal/game/world_dungeon.go:2756` |
| `internal/netx` | Handlers send responses via `sess.SendJSON`; `Session` handles framing and sending | `internal/game/world_dungeon.go:2621`, `internal/netx/session.go:232` |

## 2. Core Data Structures and Persistence

### 2.1 `WorldState` (`internal/game/world_dungeon.go:546-562`)

| Field | JSON Key | Type | Purpose and Basis |
| --- | --- | --- | --- |
| `CollectedItems` | `collected_items` | `map[uint32]bool` | Collectible registration (`internal/game/world_dungeon.go:862-905`) |
| `RewardedCollections` | `rewarded_collections` | `map[uint32]bool` | Collectible reward claim records (`internal/game/world_dungeon.go:918-958`) |
| `CollectedMoons` | `collected_moons` | `map[uint32]bool` | Moon shadow spot claim records (`internal/game/world_dungeon.go:2599-2617`) |
| `Explores` | `explores` | `map[uint32]ExploreEntry` | Dispatch instances (`internal/game/world_dungeon.go:1298-1310`) |
| `ClaimedBoxes` | `claimed_boxes` | `map[string]bool` | One-time reward-claim ledger shared by treasure boxes, gathering, dungeons, wishing trees, and others (`internal/game/world_dungeon.go:677-709`) |
| `ActiveDungeonID` | `active_dungeon_id` | `uint32` | The dungeon currently in progress; written on entry, cleared on the 1337 exit and sweep settlement, and kept by normal 1339 settlement so the player can open the final box inside the dungeon afterwards (`internal/game/world_dungeon.go:3055`, `internal/game/world_dungeon.go:3109`, `internal/game/world_dungeon.go:3254`) |
| `ReturnSceneID` / `ReturnChannelID` | `return_scene_id` / `return_channel_id` | `uint32` | The location before entering the dungeon; restored on exit and settlement (`internal/game/world_dungeon.go:2429-2430`, `internal/game/world_dungeon.go:2476-2480`) |
| `BlessTreeNodes` | `bless_tree_nodes` | `map[uint32][]uint32` | Nodes unlocked for each wishing tree definition (`internal/game/world_dungeon.go:2682`, `internal/game/world_dungeon.go:2774`) |
| `SceneProgressMap` | `scene_progress_map` | `map[uint32]uint32` | Scene progress; entries greater than 5 in older saves are migrated to `DungeonEnterCounts` (`internal/game/world_dungeon.go:627-642`) |
| `DungeonEnterCounts` | `dungeon_enter_counts` | `map[uint32]uint32` | Dungeon entry counts; part of the settlement deduplication key (`internal/game/world_dungeon.go:2431`, `internal/game/world_dungeon.go:2493`) |
| `DungeonFinishCounts` / `DungeonExitCounts` / `DungeonLastFinishTimes` | `dungeon_finish_counts` / `dungeon_exit_counts` / `dungeon_last_finish_times` | `map[uint32]uint32` / `map[uint32]uint32` / `map[uint32]int64` | Clear counts, exit counts, and last-clear times (Unix seconds) per dungeon; clear progress is carried by `DungeonData.finishTimes` in 1340, 1334, and 1016, and the client uses it to unlock the successor whose `DungeonID` names this predecessor (`internal/game/world_dungeon.go:738-740`, `internal/game/world_dungeon.go:3129`) |
| `DynBoxSeq` / `DynBoxes` | `dyn_box_seq` / `dyn_boxes` | `uint32` / `map[uint32]uint32` | Increasing dynamic treasure box sequence and the sequence-to-box-config mapping registered by 1451 (`internal/game/world_dungeon.go:642-646`, `internal/game/world_dungeon.go:1516-1546`) |
| `Interval` / `IntervalClosed` | `interval` / `interval_closed` | `IntervalState` | The current interval and the most recently completed slot (`internal/game/world_dungeon.go:1733-1740`) |
| `IntervalDone` | `interval_done` | `uint32` | Interval discovery rounds (`internal/game/world_dungeon.go:1713`, `internal/game/world_dungeon.go:1738`) |

### 2.2 `ExploreEntry` and `IntervalState`

| Structure | Fields | Units and Basis |
| --- | --- | --- |
| `ExploreEntry` (`internal/game/world_dungeon.go:469-478`) | `StartTime`, `FinishTime` | Unix milliseconds; on load, `normalizeExploreUnixMilli` multiplies legacy second-level values by 1000 (`internal/game/world_dungeon.go:496-509`, `internal/game/world_dungeon.go:596-604`) |
| `ExploreEntry` | `Times`, `IsQuickFinish`, `IsActivity`, `CollectItemIDs`, `CollectReward` | Rounds, quick-finish flags, activity flags, collectible lists, and gathering reward claim flags (`internal/game/world_dungeon.go:657-670`) |
| `IntervalState` (`internal/game/world_dungeon.go:1588-1599`) | `IntervalID`, `SourceExploreID`, `SourceIsActivity` | The interval ID and its source investigation point; rewards expand based on the source (`internal/game/world_dungeon.go:1805-1815`) |
| `IntervalState` | `CreateTime`, `ExpireTime`, `StartTime`, `FinishTime` | Unix milliseconds; `intervalSecondMilli` is the seconds-to-milliseconds conversion factor (`internal/game/world_dungeon.go:1549-1557`) |
| `IntervalState` | `IsStart`, `IsQuickFinish`, `Members` | In-progress flag, quick-finish flag, and member list (`internal/game/world_dungeon.go:2064-2075`, `internal/game/world_dungeon.go:1963-1965`) |

### 2.3 `WorldExtState` (`internal/game/combat_world_ext.go:93-135`)

| Field Group | Fields | Basis |
| --- | --- | --- |
| Challenges and combat | `ChallengeBestTimes`, `ChallengeStars`, `ChallengeStarVersion`, `ChallengeRewarded`, `RiddleStates`, `FlagBattleStates`, `FlagBattleTimes`, `EncounterStates`, `DynamicBoxSeq` | `internal/game/combat_world_ext.go:93-135`, `internal/game/combat_world_ext.go:569-646`, `internal/game/combat_world_ext.go:647-706`, `internal/game/combat_world_ext.go:707-775`, `internal/game/combat_world_ext.go:776-817` |
| Voice | `VoiceRegions`, `VoicePlayingID`, `VoicePlayingUntil` | `VoicePlayingUntil` is the Unix millisecond deadline; the playback mutual-exclusion window constant is `voicePlaybackDurationMillis = 3000` (`internal/game/combat_world_ext.go:30`, `internal/game/combat_world_ext.go:887-898`) |
| Inscriptions | `WeaponInscriptions`, `InscriptionLevels` | Both are keyed by weapon instance ID (`internal/game/combat_world_ext.go:798-803`) |
| Dungeon extensions | `DungeonOperateStart`, `DungeonOperateDungeonID` | `DungeonOperateStart` is the Unix millisecond timing start point (`internal/game/combat_world_ext.go:759-771`) |
| Dungeon reward claims and archaeology | `GatherWeapons`, `TreasureRewards`, `SceneOpenedBoxes`, `TreasureAchieves`, `TreasureDigs`, `DungeonTaskClaimed`, `DungeonStarClaimed` | `internal/game/combat_world_ext.go:699-739`, `internal/game/combat_world_ext.go:1434-1550` |

### 2.4 `AbyssBossRushState` and `BossRushStageStat` (`internal/game/abyss_bossrush.go:34-56`)

| Field | Type | Purpose and Basis |
| --- | --- | --- |
| `AbyssClaimed` | `map[uint32]bool` | Abyss quests are deduplicated by `conditionId` (`internal/game/abyss_bossrush.go:489-493`) |
| `AbyssTeams` / `AbyssTeamDungeons` | `map[uint32]TeamState` / `map[uint32]uint32` | Abyss team formations and the dungeons corresponding to each team (`internal/game/abyss_bossrush.go:519-527`) |
| `BossRushStage` / `BossRushBestScore` | `int32` / `uint64` | The current stage and the highest total score (`internal/game/abyss_bossrush.go:629`, `internal/game/abyss_bossrush.go:746-748`) |
| `BossRushClaimed` | `map[uint32]bool` | BossRush quests are deduplicated by `achieve_id` (`internal/game/abyss_bossrush.go:812-816`) |
| `BossRushStageStats` | `map[int32]BossRushStageStat` | The best result for each stage (`internal/game/abyss_bossrush.go:750-762`) |
| `BossRushCharacters` | `[]uint32` | Characters reported at stage entry, capped at `bossRushMaxCharacters = 4` (`internal/game/abyss_bossrush.go:28`, `internal/game/abyss_bossrush.go:655-675`) |
| `BossRushBattleStarted` / `BossRushBattleTime` | `bool` / `int64` | The in-progress battle start recorded by the server; `BossRushBattleTime` is a 10-digit Unix timestamp in seconds (`internal/game/abyss_bossrush.go:705-709`, `internal/game/abyss_bossrush.go:758-760`) |
| `BossRushStageStat` | `BestScore`, `IsPassed`, `TotalScore`, `TotalDamageHP` (`uint64`), `TotalConsumeTime` (Unix-second difference) | `internal/game/abyss_bossrush.go:50-56`, `internal/game/abyss_bossrush.go:751-762` |

### 2.5 Persistence Locations

| State | Namespace / Key | Read Function | Write Function |
| --- | --- | --- | --- |
| `WorldState` | `player_kv`, namespace `world`, key `state_json` (`internal/game/world_dungeon.go:25-28`) | `loadWorldState` (`internal/game/world_dungeon.go:564-650`) | `saveWorldState` (`internal/game/world_dungeon.go:771-778`) |
| `WorldExtState` | `player_kv`, namespace `world_ext`, key `state_json` (`internal/game/combat_world_ext.go:23-25`) | `loadWorldExt` (`internal/game/combat_world_ext.go:120-194`) | `saveWorldExt` (`internal/game/combat_world_ext.go:196-203`) |
| `AbyssBossRushState` | `player_kv`, namespace `abyss_bossrush`, key `state_json` (`internal/game/abyss_bossrush.go:21-23`) | `loadAbyssState` (`internal/game/abyss_bossrush.go:88-118`) | `saveAbyssState` (`internal/game/abyss_bossrush.go:120-127`) |

All three state structures are serialized as JSON and written to `store.Store`; when `e.store == nil` or `pid == 0`, writes return directly (`internal/game/world_dungeon.go:772`, `internal/game/combat_world_ext.go:197`, `internal/game/abyss_bossrush.go:121`). On read, a zero-value structure with empty maps is constructed first, then deserialized fields are overlaid and nil maps are recreated (`internal/game/world_dungeon.go:565-575`, `internal/game/combat_world_ext.go:121-138`, `internal/game/abyss_bossrush.go:89-114`)

## 3. Protocol and Entry Point Inventory

Request routing for the three modules is handled uniformly by `Engine.OnPacket` (`internal/game/engine.go:437-954`); in the Handler column below, requests are paired with their routing function and `engine.go` line number, while responses and notifications are paired with the function that actually calls `SendJSON` and its file line number

### 3.1 `world_dungeon.go` Protocol Table

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1741 | CollectingReq | Client → Server | `handleCollecting` (engine.go:670) | `itemId`:uint32 |
| 1743 | CollectionRewardReq | Client → Server | `handleCollectionReward` (engine.go:672) | `itemId`:uint32 |
| 1997 | GetCollectItemIdsReq | Client → Server | `handleGetCollectItemIds` (engine.go:778) | No request fields |
| 1745 | TreasureBoxOpenReq | Client → Server | `handleTreasureBoxOpen` (engine.go:674) | `boxType`:enum, `treasureBoxIndex`:uint32, `loc_type`:enum |
| 1747 | TreasureBoxPickupReq | Client → Server | `handleTreasureBoxPickup` (engine.go:676) | `boxType`:enum, `boxIndex`:uint32, `pickIndex`:int32, `loc_type`:enum |
| 1749 | PickupReq | Client → Server | `handlePickup` (engine.go:678) | `dropItemIndex`:uint32, `pickIndex`:int32 |
| 1751 | GatherReq | Client → Server | `handleGather` (engine.go:680) | `gatherItem`:message, containing `Index`/`index` and `Reward`/`reward` |
| 1451 | GamePlayRewardReq | Client → Server | `handleGamePlayReward` (engine.go:566) | `rewardId`:uint32 |
| 1851 | MonsterDeadReq | Client → Server | `handleMonsterDead` (engine.go:720) | `monsterIndex`:uint32 |
| 1871 | SceneProcessListReq | Client → Server | `handleSceneProcessList` (engine.go:728) | No request fields |
| 1819 | ExploreInitReq | Client → Server | `handleExploreInit` (engine.go:696) | No request fields |
| 1821 | ExploreReq | Client → Server | `handleExploreStart` (engine.go:698) | `exploreId`:uint32, `isActivity`:bool |
| 1823 | ExploreQuickFinishReq | Client → Server | `handleExploreQuickFinish` (engine.go:700) | `exploreId`:uint32, `isActivity`:bool |
| 1825 | ExploreRewardReq | Client → Server | `handleExploreReward` (engine.go:702) | `exploreId`:uint32, `isActivity`:bool |
| 1827 | ExploreCancelReq | Client → Server | `handleExploreCancel` (engine.go:704) | `exploreId`:uint32, `isActivity`:bool |
| 1829 | ExploreCollectRewardReq | Client → Server | `handleExploreCollectReward` (engine.go:706) | `exploreId`:uint32, `isActivity`:bool |
| 1833 | IntervalStartReq | Client → Server | `handleIntervalStart` (engine.go:708) | No request fields |
| 1835 | IntervalJoinReq | Client → Server | `handleIntervalJoin` (engine.go:710) | `friendId`:uint32, `intervalParam`:string (`ID:discovery time`) |
| 1837 | IntervalQuickReq | Client → Server | `handleIntervalQuick` (engine.go:712) | No request fields |
| 1839 | IntervalRewardReq | Client → Server | `handleIntervalReward` (engine.go:714) | `friendId`:uint32, `intervalParam`:string |
| 1841 | FriendIntervalInitReq | Client → Server | `handleFriendIntervalInit` (engine.go:716) | No request fields |
| 1843 | SelfIntervalInitReq | Client → Server | `handleSelfIntervalInit` (engine.go:718) | No request fields |
| 1333 | DungeonViewReq | Client → Server | `handleDungeonView` (engine.go:488) | `dungeon_id`:uint32 |
| 1335 | DungeonEnterReq | Client → Server | `handleDungeonEnter` (world_dungeon.go:2576) | `dungeon_id`:uint32, `char1/2/3`:uint32, `Pos`/`Rot`:the player's current open-field coordinates, used only as a fallback when the container lacks the dungeon |
| 1337 | DungeonExitReq | Client → Server | `handleDungeonExit` (engine.go:492) | `isForceExit`:bool |
| 1339 | DungeonFinishReq | Client → Server | `handleDungeonFinish` (engine.go:494) | No request fields |
| 1341 | CollectCoinReq | Client → Server | `handleCollectCoin` (engine.go:496) | `coinIndex`:uint32 |
| 1353 | DungeonSweepReq | Client → Server | `handleDungeonSweep` (engine.go:504) | `dungeon_id`:uint32 |
| 2575 | CollectMoonReq | Client → Server | `handleCollectMoon` (engine.go:836) | `moonId`:uint32 |
| 2577 | GetCollectMoonInfoReq | Client → Server | `handleGetCollectMoonInfo` (engine.go:838) | `sceneId`:uint32 |
| 2585 | BlessTreeReq | Client → Server | `handleBlessTree` (engine.go:840) | `defId`:uint32 |
| 2587 | BlessTreeUnlockReq | Client → Server | `handleBlessTreeUnlock` (engine.go:842) | `defId`:uint32, `treeId`:uint32 |
| 1742 | CollectingRsp | Server → Client | `handleCollecting` (world_dungeon.go:893) | `status`, `collections`, `items` |
| 1744 | CollectionRewardRsp | Server → Client | `handleCollectionReward` (world_dungeon.go:949) | `status`, `items`, `collectionRewardData`, `itemId` |
| 1998 | GetCollectItemIdsRsp | Server → Client | `handleGetCollectItemIds` (world_dungeon.go:978) | `status`, `itemIds` |
| 1746 | TreasureBoxOpenRsp | Server → Client | `handleTreasureBoxOpen` (world_dungeon.go:1057) | `status`, non-empty `items` each carrying `packType: PackType_TempStorageArea`, `nextRefreshTime` as a persisted Unix millisecond string; the bag is not credited here |
| 1748 | TreasureBoxPickupRsp | Server → Client | `handleTreasureBoxPickup` (world_dungeon.go:1126) | `status`, `items` with `packType: PackType_TempPack` except for currency; the bag is credited on this reply |
| 1750 | PickupRsp | Server → Client | `handlePickup` (world_dungeon.go:1100) | `status`, `items` |
| 1752 | GatherRsp | Server → Client | `handleGather` (world_dungeon.go:1159) | `status`, `index`, `items`, `itemLevel`, `groupGatherLimit`, `sceneGatherLimit` |
| 1452 | GamePlayRewardRsp | Server → Client | `handleGamePlayReward` (world_dungeon.go:1201) | `status`, `dynamicTreasureBoxInfo{boxId,index}` |
| 1852 | MonsterDeadRsp | Server → Client | `handleMonsterDead` (world_dungeon.go:1213) | `status`, `monsterIndex` |
| 1872 | SceneProcessListRsp | Server → Client | `handleSceneProcessList` (world_dungeon.go:1252) | `status`, `sceneProcessList` |
| 1820 | ExploreInitRsp | Server → Client | `handleExploreInit` (world_dungeon.go:1276) | `status`, `explore`, `activityExplore` |
| 1822 | ExploreRsp | Server → Client | `handleExploreStart` (world_dungeon.go:1313) | `status`, `isActivity`, `explore` |
| 1824 | ExploreQuickFinishRsp | Server → Client | `handleExploreQuickFinish` (world_dungeon.go:1356) | `status`, `isActivity`, `explore` |
| 1826 | ExploreRewardRsp | Server → Client | `handleExploreReward` (world_dungeon.go:1447) | `status`, `isActivity`, `exploreId`, `rewardItem`, `intervalId` |
| 1828 | ExploreCancelRsp | Server → Client | `handleExploreCancel` (world_dungeon.go:1470) | `status`, `isActivity`, `exploreId`, `explore` |
| 1830 | ExploreCollectRewardRsp | Server → Client | `handleExploreCollectReward` (world_dungeon.go:1525) | `status`, `rewardItem`, `explore` |
| 1832 | IntervalChangeNotice | Server → Client | `pushIntervalNotice` (world_dungeon.go:1772-1797) | `status`, `playerId`, `intervalId`, `finishTime` (Unix milliseconds) |
| 1834 | IntervalStartRsp | Server → Client | `handleIntervalStart` (world_dungeon.go:1887) | `status`, `exploreId`, `finishTime` |
| 1836 | IntervalJoinRsp | Server → Client | `handleIntervalJoin` (world_dungeon.go:2081) | `status`, `friendId`, `exploreId`, `finishTime` |
| 1838 | IntervalQuickRsp | Server → Client | `handleIntervalQuick` (world_dungeon.go:1969) | `status`, `exploreId`, `finishTime` |
| 1840 | IntervalRewardRsp | Server → Client | `handleIntervalReward` (world_dungeon.go:2203) / `intervalFriendReward` (world_dungeon.go:2148) | `status`, `friendId`, `exploreId`, `rewards` |
| 1842 | FriendIntervalInitRsp | Server → Client | `handleFriendIntervalInit` (world_dungeon.go:2246) | `status`, `friendInfos`, `joinInfos` |
| 1844 | SelfIntervalInitRsp | Server → Client | `handleSelfIntervalInit` (world_dungeon.go:2290) | `status`, `intervalId`, `endTime`, `isStart`, `interval` |
| 1334 | DungeonViewRsp | Server → Client | `handleDungeonView` (world_dungeon.go:2991) | `status`, `dungeon_data` (including `enterTimes`, `exitTimes`, `finishTimes`, `lastFinishTime`; see `world_dungeon.go:2911`) |
| 1336 | DungeonEnterRsp | Server → Client | `handleDungeonEnter` (world_dungeon.go:2576) | `status`, `team`, `dungeon_data` (`pos`/`rot` use the container `Born[0]` of the dungeon ID, see `world_dungeon.go:2542-2550`), `treasureBoxes` (the `{index,boxId,type,state?}` list built from dungeon seeds, see `world_interact.go:1691-1715`), `gatherLimits`, `currentGatherGroupId` |
| 1338 | DungeonExitRsp | Server → Client | `handleDungeonExit` (world_dungeon.go:2472) | `status`, `scene_id` |
| 1340 | DungeonFinishRsp | Server → Client | `handleDungeonFinish` (world_dungeon.go:3143) | `status`, `scene_id`, `dungeon_data` (`finishTimes` already incremented after settlement), `rewards` (empty for mode 2, whose rewards belong to the final-box pickup) |
| 1354 | DungeonSweepRsp | Server → Client | `handleDungeonSweep` (world_dungeon.go:2548) | `status`, `rewards` |
| 1342 | CollectCoinRsp | Server → Client | `handleCollectCoin` (world_dungeon.go:2578) | `status`, `coinIndex`, `rewards` |
| 2576 | CollectMoonRsp | Server → Client | `handleCollectMoon` (world_dungeon.go:2621) | `status`, `moonId`, `rewards` |
| 2578 | GetCollectMoonInfoRsp | Server → Client | `handleGetCollectMoonInfo` (world_dungeon.go:2638) | `status`, `sceneId`, `collectedMoonIds` |
| 2586 | BlessTreeRsp | Server → Client | `handleBlessTree` (world_dungeon.go:2690) | `status`, `defId`, `tress{treeIds}` |
| 2588 | BlessTreeUnlockRsp | Server → Client | `handleBlessTreeUnlock` (world_dungeon.go:2781) | `status`, `defId`, `treeId`, `rewards` |
| 1400 | PackNotice | Server → Client | `consumeItemLocked` (world_dungeon.go:737-741) | `status`, `tempPackMaxSize`, `items` |

66 opcodes in total: 32 requests, 32 responses, and 2 notifications

### 3.2 `combat_world_ext.go` Protocol Table

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1301 | ChallengeFriendRankReq | Client → Server | `handleChallengeFriendRank` (engine.go:474) | No request fields |
| 1321 | ChallengeStateUpdateReq | Client → Server | `handleChallengeStateUpdate` (engine.go:476) | `challenge_id`:uint32, `battle_state`:enum (Start=0, Finish=1, Reset=2, Fail=3, Close=4, with the zero Start omitted on the wire), `use_time`:uint32 (milliseconds; the handler converts the second-based thresholds to milliseconds before computing the star) |
| 1323 | RiddleStateUpdateReq | Client → Server | `handleRiddleStateUpdate` (engine.go:478) | `riddle_id`:uint32, `battle_state`:enum, `is_win`:bool |
| 1325 | FlagBattleStateUpdateReq | Client → Server | `handleFlagBattleStateUpdate` (engine.go:480) | `battle_id`:uint32, `battle_state`:enum, `mission_type`:enum |
| 1327 | BattleEncounterStateUpdateReq | Client → Server | `handleBattleEncounterStateUpdate` (engine.go:482) | `encounter_id`:uint32, `battleState`:enum |
| 1329 | BattleEncounterInfoReq | Client → Server | `handleBattleEncounterInfo` (engine.go:484) | `encounter_ids`:uint32[] |
| 1331 | DungeonRepeatEnterReq | Client → Server | `handleDungeonRepeatEnter` (combat_world_ext.go:906) | `char1/2/3`:uint32, `dungeon_id`:uint32; the client sends no `Pos`/`Rot`, and the spawn likewise comes from the container `Born[0]` of the dungeon ID |
| 1343 | DungeonTaskFinishRewardReq | Client → Server | `handleDungeonTaskFinishReward` (engine.go:498) | `dungeon_id`:uint32 |
| 1345 | DungeonStarRewardReq | Client → Server | `handleDungeonStarReward` (engine.go:500) | `dungeon_id`:uint32 |
| 1347 | DungeonOperateReq | Client → Server | `handleDungeonOperate` (engine.go:502) | `operateType`:enum (START/END), `bonusType`:enum |
| 1407 | TempPackItemDropReq | Client → Server | `handleTempPackSimple` (engine.go:536, response 1408) | `index`:uint32 |
| 1409 | TempPackItemStoreReq | Client → Server | `handleTempPackSimple` (engine.go:538, response 1410) | No request fields |
| 1411 | TempPackSortReq | Client → Server | `handleTempPackSimple` (engine.go:540, response 1412) | No request fields |
| 1413 | TempPackWearEquipReq | Client → Server | `handleTempPackSimple` (engine.go:542, response 1414) | `index`:uint32, `charId`:uint32 |
| 1701 | WeaponInscriptionInlaidReq | Client → Server | `handleWeaponInscriptionInlaid` (engine.go:650) | `weaponInstanceId`:uint32, `inscriptionId`:uint32 |
| 1703 | WeaponInscriptionRemoveReq | Client → Server | `handleWeaponInscriptionRemove` (engine.go:652) | `weaponInstanceId`:uint32 |
| 1951 | CollectVoiceRegionReq | Client → Server | `handleCollectVoiceRegion` (engine.go:752) | `voiceId`:uint32 |
| 1953 | CharacterDeadReq | Client → Server | `handleCharacterDead` (engine.go:754) | `character_id`:uint32 |
| 1955 | CharacterGatherWeaponUpdateReq | Client → Server | `handleCharacterGatherWeaponUpdate` (engine.go:756) | `character_id`:uint32, `weapon_id`:uint32 |
| 1957 | EquipDisassembleReq | Client → Server | `handleEquipDisassemble` (engine.go:758) | `weaponIds`:uint32[], `armorIds`:uint32[] |
| 2213 | CharacterReviveReq | Client → Server | `handleCharacterRevive` (engine.go:810) | `character_id`:uint32 |
| 2315 | TransmitSceneReq | Client → Server | `handleTransmitScene` (engine.go:822) | `friend_id`:uint32 |
| 2511 | SceneTransmitReq | Client → Server | `handleSceneTransmit` (engine.go:830) | `player_id`:uint32 |
| 4521 | TreasureDigReq | Client → Server | `handleTreasureDig` (engine.go:930) | `treasure_id`:uint32 |
| 4523 | TreasureIllustrationInfoReq | Client → Server | `handleTreasureIllustrationInfo` (engine.go:932) | No request fields |
| 4525 | TreasureIllustrationRewardReq | Client → Server | `handleTreasureIllustrationReward` (engine.go:934) | `archaeology_type`:enum, `id`:uint32 |
| 4527 | GetTreasureAchieveRewardReq | Client → Server | `handleGetTreasureAchieveReward` (engine.go:936) | `achieve_id`:uint32, `archaeology_type`:enum |
| 1302 | ChallengeFriendRankRsp | Server → Client | `handleChallengeFriendRank` (combat_world_ext.go:533) | `status`, `rankInfo[]{playerInfo,challenge{player_id,challenge_infos}}` for friends with results, `selfChallenge{player_id,challenge_infos}` |
| 1322 | ChallengeStateUpdateRsp | Server → Client | `handleChallengeStateUpdate` (combat_world_ext.go:621) | `challenge_data{challengeId,useTime,state,star}`, `dynamicTreasureBoxBaseInfo`; Fail and Reset reply with `state=Finish` and a zero time only |
| 1324 | RiddleStateUpdateRsp | Server → Client | `handleRiddleStateUpdate` (combat_world_ext.go:523) | `riddle_data{riddleId,isWin,state}`, `dynamicTreasureBoxBaseInfo` |
| 1326 | FlagBattleStateUpdateRsp | Server → Client | `handleFlagBattleStateUpdate` (combat_world_ext.go:592) | `battle_data{battleId,finishTimes,state,type}`, `dynamicTreasureBoxBaseInfo` |
| 1328 | BattleEncounterStateUpdateRsp | Server → Client | `handleBattleEncounterStateUpdate` (combat_world_ext.go:639) | `encounter{battleId,state}`, `dynamicTreasureBoxBaseInfo` |
| 1330 | BattleEncounterInfoRsp | Server → Client | `handleBattleEncounterInfo` (combat_world_ext.go:659) | `encounters` |
| 1332 | DungeonRepeatEnterRsp | Server → Client | `handleDungeonRepeatEnter` (combat_world_ext.go:684) | `status`, `team`, `dungeon_data`, `treasureBoxes`, `gatherLimits`, `currentGatherGroupId` |
| 1344 | DungeonTaskFinishRewardRsp | Server → Client | `handleDungeonTaskFinishReward` (combat_world_ext.go:712) | `status`, `rewards` |
| 1346 | DungeonStarRewardRsp | Server → Client | `handleDungeonStarReward` (combat_world_ext.go:736) | `status`, `rewards` |
| 1348 | DungeonOperateRsp | Server → Client | `handleDungeonOperate` (combat_world_ext.go:775) | `status`, `consumeTime` (integer seconds), `star` |
| 1408 | TempPackItemDropRsp | Server → Client | `handleTempPackSimple` (combat_world_ext.go:783) | `status` |
| 1410 | TempPackItemStoreRsp | Server → Client | `handleTempPackSimple` (combat_world_ext.go:783) | `status` |
| 1412 | TempPackSortRsp | Server → Client | `handleTempPackSimple` (combat_world_ext.go:783) | `status` |
| 1414 | TempPackWearEquipRsp | Server → Client | `handleTempPackSimple` (combat_world_ext.go:783) | `status` |
| 1702 | WeaponInscriptionInlaidRsp | Server → Client | `handleWeaponInscriptionInlaid` (combat_world_ext.go:846) | `status`, `weaponInstances`, `inscriptions`, `items` |
| 1704 | WeaponInscriptionRemoveRsp | Server → Client | `handleWeaponInscriptionRemove` (combat_world_ext.go:866) | `status`, `weaponInstanceId` |
| 1952 | CollectVoiceRegionRsp | Server → Client | `handleCollectVoiceRegion` (combat_world_ext.go:901) | `status`, `voiceId` (omitted within the mutual-exclusion window) |
| 1954 | CharacterDeadRsp | Server → Client | `handleCharacterDead` (combat_world_ext.go:905) | `status` |
| 1956 | CharacterGatherWeaponUpdateRsp | Server → Client | `handleCharacterGatherWeaponUpdate` (combat_world_ext.go:922) | `status` |
| 1958 | EquipDisassembleRsp | Server → Client | `handleEquipDisassemble` (combat_world_ext.go:1339) | `status`, `items`, `character`, `weaponIds`, `armorIds` |
| 2214 | CharacterReviveRsp | Server → Client | `handleCharacterRevive` (combat_world_ext.go:1349) | `status` |
| 2316 | TransmitSceneRsp | Server → Client | `handleTransmitScene` (combat_world_ext.go:1365) | `status`, `scene_id`, `channel_id` |
| 2512 | SceneTransmitRsp | Server → Client | `handleSceneTransmit` (combat_world_ext.go:1386) | `status`, `scene_id`, `channel_id`, `channel_label` |
| 4522 | TreasureDigRsp | Server → Client | `handleTreasureDig` (combat_world_ext.go:1454) | `status`, `treasure_id`, `rewards`, `success` |
| 4524 | TreasureIllustrationInfoRsp | Server → Client | `handleTreasureIllustrationInfo` (combat_world_ext.go:1470) | `status`, `treasure_reward` |
| 4526 | TreasureIllustrationRewardRsp | Server → Client | `handleTreasureIllustrationReward` (combat_world_ext.go:1503) | `status`, `id`, `rewards`, `archaeology_type` |
| 4528 | GetTreasureAchieveRewardRsp | Server → Client | `handleGetTreasureAchieveReward` (combat_world_ext.go:1529) | `status`, `items`, `rewarded_achieve_ids` |

54 opcodes in total: 27 requests and 27 responses

### 3.3 `abyss_bossrush.go` Protocol Table

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 2111 | AbyssInfoReq | Client → Server | `handleAbyssInfo` (engine.go:786) | No request fields |
| 2113 | AbyssQuestRewardReq | Client → Server | `handleAbyssQuestReward` (engine.go:788) | `seasonId`:uint32, `conditionId`:uint32 |
| 2115 | AbyssTeamUpdateReq | Client → Server | `handleAbyssTeamUpdate` (engine.go:790) | `abyssTeam`:message, `dungeonId`:uint32, `teamIndex`:uint32, `bonus_type`:enum |
| 2117 | AbyssTeamSwitchReq | Client → Server | `handleAbyssTeamSwitch` (engine.go:792) | `bonus_type`:enum |
| 2119 | AbyssFriendRankReq | Client → Server | `handleAbyssFriendRank` (engine.go:794) | `seasonId`:uint32 |
| 2661 | AbyssAllServerRankReq | Client → Server | `handleAbyssAllServerRank` (engine.go:868) | `seasonId`:uint32, `bonus_type`:enum |
| 2701 | BossRushInfoReq | Client → Server | `handleBossRushInfo` (engine.go:884) | `season_id`:uint32 |
| 2703 | BossRushStartChallengeReq | Client → Server | `handleBossRushStartChallenge` (engine.go:886) | `season_id`:uint32, `stage_index`:int32 |
| 2705 | BossRushEnterStageReq | Client → Server | `handleBossRushEnterStage` (engine.go:888) | `season_id`:uint32, `characters`:uint32[] |
| 2707 | BossRushStartBattleReq | Client → Server | `handleBossRushStartBattle` (engine.go:890) | `season_id`:uint32 |
| 2709 | BossRushLeaveStageReq | Client → Server | `handleBossRushLeaveStage` (engine.go:892) | `season_id`:uint32, `total_damage_hp`:uint64, `win`:bool, `battle_info`:message |
| 2711 | BossRushFriendRankReq | Client → Server | `handleBossRushFriendRank` (engine.go:894) | `season_id`:uint32 |
| 2713 | BossRushFriendDetailReq | Client → Server | `handleBossRushFriendDetail` (engine.go:896) | `player_id`:uint32 |
| 2715 | BossRushTerminateChallengeReq | Client → Server | `handleBossRushTerminateChallenge` (engine.go:898) | `season_id`:uint32 |
| 2717 | BossRushQuestRewardReq | Client → Server | `handleBossRushQuestReward` (engine.go:900) | `season_id`:uint32, `achieve_id`:uint32 |
| 2112 | AbyssInfoRsp | Server → Client | `handleAbyssInfo` (abyss_bossrush.go:471) | `status`, `inProgressSeasonId`, `abyssInfo{playerId,seasonInfo}` |
| 2114 | AbyssQuestRewardRsp | Server → Client | `handleAbyssQuestReward` (abyss_bossrush.go:505) | `status`, `rewards` |
| 2116 | AbyssTeamUpdateRsp | Server → Client | `handleAbyssTeamUpdate` (abyss_bossrush.go:530) | `status` |
| 2118 | AbyssTeamSwitchRsp | Server → Client | `handleAbyssTeamSwitch` (abyss_bossrush.go:544) | `status`, `team` |
| 2120 | AbyssFriendRankRsp | Server → Client | `handleAbyssFriendRank` (abyss_bossrush.go:551) | `status`, `rankList` (empty list) |
| 2662 | AbyssAllServerRankRsp | Server → Client | `handleAbyssAllServerRank` (abyss_bossrush.go:558) | `status`, `rankList` (empty list) |
| 2702 | BossRushInfoRsp | Server → Client | `handleBossRushInfo` (abyss_bossrush.go:598) | `status`, `info{season_id,best_total_score,total_rank_ratio,current_stage_index,stage_infos,start_time,end_time,show_rank_time,challenge_end_time,used_characters}`, time fields are 10-digit Unix seconds |
| 2704 | BossRushStartChallengeRsp | Server → Client | `handleBossRushStartChallenge` (abyss_bossrush.go:633) | `status`, `season_id`, `stage_info` |
| 2706 | BossRushEnterStageRsp | Server → Client | `handleBossRushEnterStage` (abyss_bossrush.go:690) | `status`, `season_id`, `battle_info{stage_index,trigger_id,monsters}` |
| 2708 | BossRushStartBattleRsp | Server → Client | `handleBossRushStartBattle` (abyss_bossrush.go:712) | `status`, `season_id`, `stage_index`, `battle_start_time` (10-digit Unix seconds) |
| 2710 | BossRushLeaveStageRsp | Server → Client | `handleBossRushLeaveStage` (abyss_bossrush.go:767) | `status`, `stage_best_score`, `best_total_score`, `total_rank_ratio` |
| 2712 | BossRushFriendRankRsp | Server → Client | `handleBossRushFriendRank` (abyss_bossrush.go:778) | `status`, `season_id`, `rank_info` (empty list) |
| 2714 | BossRushFriendDetailRsp | Server → Client | `handleBossRushFriendDetail` (abyss_bossrush.go:788) | `status`, `player_id`, `details` (empty list) |
| 2716 | BossRushTerminateChallengeRsp | Server → Client | `handleBossRushTerminateChallenge` (abyss_bossrush.go:798) | `status`, `season_id` |
| 2718 | BossRushQuestRewardRsp | Server → Client | `handleBossRushQuestReward` (abyss_bossrush.go:828) | `status`, `season_id`, `achieve_id`, `rewards` |

30 opcodes in total: 15 requests and 15 responses; the three modules have 150 opcodes in total

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `Gather.Gather` | Row ID; matches the request Reward by `GatherGroupInfo.Reward` | `gatherTypeByReward` reads `NewGatherType` to fill in the tool type for 1752 (`internal/game/world_dungeon.go:78-106`); `gatherTypesFromConfig` generates the gathering limit list (`internal/game/world_dungeon.go:131-157`) | When the table, row, field, or type is missing or invalid, the supplied fallback `2` is returned (`internal/game/world_dungeon.go:1158`); when the tool type list is empty, `buildGatherLimits` returns an empty list (`internal/game/world_dungeon.go:195-221`) |
| `Gather.GatherRule` | Row ID; pointed to by `Scene.Scene.GatherRuleID` or taken from the default row | `gatherRuleForScene` and `dungeonGatherLimits` provide the quota fields (`internal/game/world_dungeon.go:164-188`, `internal/game/world_dungeon.go:2383-2390`) | When the scene rule, scene table, or default row is missing at successive levels, nil is returned (`internal/game/world_dungeon.go:187`), and the corresponding quota value is 0 (`internal/game/world_dungeon.go:204-211`) |
| `Scene.GatherNumber` | `sceneId` | Secondary source of scene gathering quotas (`internal/game/world_dungeon.go:179-183`) | When the row is missing, fall back further to the `Gather.GatherRule` default row |
| `Scene.Scene` | `sceneId` | Reads `GatherRuleID` (`internal/game/world_dungeon.go:168-177`) | When the table or row is missing, skip that level of the lookup |
| `Reward.RewardPool` | Pool ID, expanded via `e.tables.PoolRewards` | Reward pool expansion, shared by `configPoolRewards` and treasure box pool validation (`internal/game/world_dungeon.go:274-285`, `internal/game/world_dungeon.go:1001-1025`) | When the pool is empty, nil is returned and the caller responds with `StatusCode_OK` and empty `items` (`internal/game/world_dungeon.go:280-283`, `internal/game/world_dungeon.go:1033-1035`) |
| `TreasureBoxes` (`e.tables.TreasureBoxes`) | Treasure box config ID | Resolves the config ID first from seeds or the dynamic mapping by location and box type (`internal/game/world_dungeon.go:1241-1273`), then by direct request-index lookup of `RewardPoolID` (`internal/game/world_dungeon.go:1150-1171`) | When the seeded box has no grantable pool, the smallest configured box with a non-empty pool is used (`internal/game/world_dungeon.go:1186-1204`); if no grantable pool exists, the response keeps empty `items` |
| `CollectionItem.CollectionItem` | Entry ID or `Item.RelateID`; category taken from `NewCollectionType` | `collectionTypeOfItem` identifies moon shadow spots as type 10 within the 1100 and 1105 ID ranges (`internal/game/world_dungeon.go:785-816`, `internal/game/world_dungeon.go:444-455`) | When the table/row is missing or outside both ranges, `ok=false` is returned and the moon shadow spot fallback does not apply |
| `CollectionItem.CollectionItemBook/File/Data/Item/Portal/Tape`, `CollectItemPhotoItem` | Collectible ID | `collectionConfigReward` looks up `RewardID` one by one (`internal/game/world_dungeon.go:323-346`) | If no sub-table matches or `RewardID` is not positive, nil is returned and no reward is granted |
| `MoonStone.StoneUnlockData` | `StoneUnlockDataGroupInfo.BoxID` | `moonConfigReward` generates moon stone rewards from `ItemID`/`ItemCount` (`internal/game/world_dungeon.go:390-427`) | When there is no reward row: a configured moon shadow spot in the 1100 or 1105 range grants one `gamedata.MoonShardItemID`; otherwise 2576 responds with `StatusCode_CFG_NOT_FOUND` and nothing is persisted (`internal/game/world_dungeon.go:2624-2633`) |
| `Dungeon.Dungeon` | `dungeon_id` | `RewardID` is used for settlement / quest / star rating rewards (`internal/game/world_dungeon.go:309-316`); `SceneID` for gathering rules (`internal/game/world_dungeon.go:2438-2448`); `StarTimer1/2/3` for the 1348 star rating (`internal/game/combat_world_ext.go:284-297`); `DungeonID` names the predecessor dungeon (for example 130602 has `DungeonID=130601`), and a predecessor `DungeonData.finishTimes` above zero unlocks that successor | If `RewardID` is missing, nil and empty rewards are returned; if `SceneID` is missing, `sceneID=0` and the built-in default rule is used; if the star rating configuration is missing or out of order, the fallback is a three-star rating |
| `Explore.ExploreArea` / `Explore.ExploreActivity` | `exploreId` | `NeedTime` (seconds) derives the dispatch end time (`internal/game/world_dungeon.go:516-541`); `ExploreAreaItem.RewarItemID` or `SpecialRewardItemID` provides rewards (`internal/game/world_dungeon.go:353-389`, `internal/game/world_dungeon.go:447-462`) | When the table/row/field is missing, `NeedTime` uses `defaultExploreNeedTimeSec = 1800` seconds; rewards return nil |
| `Explore.ExploreInterval` | Interval ID | `Time`/`RetentionTime`/`NeedItemID`/`QuickNeedItem`/`QuickNeedItemCount`/`MemberCount` (`internal/game/world_dungeon.go:1606-1648`) | When the table is missing, there are no valid rows, or `TimeSec<=0`, `intervalConfigs` returns an empty list and dispatch settlement discovers no new interval (`internal/game/world_dungeon.go:1431-1436`) |
| `GlobalConfig` (`GlobalInt`) | Key `Explore_InterVal_ReduceTime`; the value is interpreted in minutes | Shortens the host's `FinishTime` when a friend joins the interval (`internal/game/world_dungeon.go:1557`, `internal/game/world_dungeon.go:2020-2023`, `internal/game/world_dungeon.go:2070-2076`) | If unavailable, it is treated as 0 and the end time is not shortened |
| `Challenge.Challenge` | `challenge_id` | `StarTimer1/2/3` (seconds) are converted to milliseconds before computing the 1322 star rating (`internal/game/combat_world_ext.go:284-297`, `internal/game/combat_world_ext.go:353-358`) | If thresholds are missing, non-positive, or out of order, the fallback is a three-star rating (`internal/game/combat_world_ext.go:304-316`) |
| `Riddle.Riddle` | `riddle_id` | First clear uses `RewardPoolID`, repeats use `RepeatRewardPoolID` (`internal/game/combat_world_ext.go:38-49`) | When fields are missing, a log is written and nil is returned; no reward is granted |
| `Inscription.Inscription` | Config primary key resolved from `itemDetailInscriptionID` | `InscriptionGroupInfo.Level` generates the list of available levels (`internal/game/combat_world_ext.go:284-315`) | When the table/row/level list is missing, the level list is empty and `inscriptionLevel` keeps the stored level or falls back to 1 (`internal/game/combat_world_ext.go:322-342`) |
| `Weapon.Weapon` / `Weapon.WeaponProperty` / `Weapon.WeaponDisassemble` | `WeaponID` → `WeaponPropertyID` → `WeaponPropertyGroupInfo` matches `DisassembleID` by `MinLevel`/`MaxLevel` | Weapon disassembly reward chain (`internal/game/combat_world_ext.go:984-1042`) | If any link is missing, nil is returned, a log is written, and this disassembly grants no rewards (`internal/game/combat_world_ext.go:985-1041`) |
| `Armor.Armor` / `Armor.ArmorProperty` / `Armor.ArmorDisassemble` | `ArmorID` → `ArmorPropertyID` → `ArmorPropertyGroupInfo` matches `DisassembleID` by level | Armor/module disassembly reward chain (`internal/game/combat_world_ext.go:1049-1106`) | If any link is missing, nil is returned and a log is written |
| `Treasure.Treasure` | `treasure_id` | `treasureIDConfigured` validates archaeology items (`internal/game/combat_world_ext.go:1399-1414`) | If not configured, 4521 responds with a failure status and `TreasureDigs` does not record it |
| `ArchaeologyAchieve.ArchaeologyAchieve` | `AchieveID`; `Items.RewardID` | Archaeology achievement reward pool (`internal/game/combat_world_ext.go:56-82`, `internal/game/combat_world_ext.go:1420-1426`) | When the table/row/field is missing, nil is returned and 4528 responds with empty `items` |
| `Abyss.AbyssSeason` | `ID`; `StartTime`/`EndTime`, `SeasonAchieve` | Abyss season determination and achievement group mapping (`internal/game/abyss_bossrush.go:227-240`, `internal/game/abyss_bossrush.go:422-438`) | If table/row/time parsing fails, the built-in 2026 range is used; if it exceeds all ranges, `9000001` is returned (`internal/game/abyss_bossrush.go:383-415`) |
| `Abyss.SeasonAchieve` | Group row ID; `SeasonAchieveGroupInfo` takes `RewardID` by `AchieveID` | 2113 quest reward pool (`internal/game/abyss_bossrush.go:249-271`) | If no pool is found, the fixed `GrantItem(pid, 102, 100)` fallback is used (`internal/game/abyss_bossrush.go:500-503`) |
| `BossRush.BossRushSeason` | `ID`; `StartTime`/`EndTime`/`ShowRankTime`/`BattleTime` | Current season and 2702 time fields (`internal/game/abyss_bossrush.go:294-311`, `internal/game/abyss_bossrush.go:589-597`) | If the table or time parsing fails, `bossRushCurrentSeason` returns a zero value and the caller falls back to the requested season ID (`internal/game/abyss_bossrush.go:572-576`) |
| `BossRush.BossRushStage` | `ID` (season); `BossRushStageGroupInfo.DungeonID`/`BeginDay`/`MaxHP` | Stage list and stage-entry monsters (`internal/game/abyss_bossrush.go:316-339`, `internal/game/abyss_bossrush.go:677-689`) | If the table is missing or the stage list is empty, no monsters are generated and 2706 responds with empty `monsters` |
| `BossRush.BossRushAchieve` | Season ID; `BossRushAchieveGroupInfo` takes `RewardID` by `AchieveID` | 2717 quest reward pool (`internal/game/abyss_bossrush.go:278-287`) | If no pool is found, the fixed `GrantItem(pid, 102, 100)` fallback is used (`internal/game/abyss_bossrush.go:822-826`) |

## 5. Key Call Chains and State Machines

### 5.1 Dungeon Entry, Timing, and Settlement

`1335 DungeonEnterReq` reads `char1/2/3` and the fixed-point transform, and `dungeonSpawnPoint` first resolves the container `Born[0]` by dungeon ID (`internal/game/world_dungeon.go:2542-2550`, `internal/game/world_dungeon.go:2590-2594`); under `invMu` it then writes `ActiveDungeonID`, `ReturnSceneID`, and `ReturnChannelID` and increments `DungeonEnterCounts[did]` (`internal/game/world_dungeon.go:2603-2611`), after which it generates `gatherLimits` from `Dungeon.Dungeon.SceneID` and responds with 1336 whose `dungeon_data` is assembled from persisted state by `buildDungeonDataProto` (`internal/game/world_dungeon.go:2613-2635`, `internal/game/world_dungeon.go:2911`). A repeated `1331` carries no transform and resolves the same configured spawn (`internal/game/combat_world_ext.go:906-937`). `1339` and `1353` register one-time ledger entries with `dungeon-finish:<did>:<enterTimes>` and `dungeon-sweep:<activeID>:<enterTimes>` respectively and increment the clear count (`internal/game/world_dungeon.go:3129-3262`); `1353` then clears `ActiveDungeonID`, while normal `1339` settlement keeps `ActiveDungeonID` and pushes no 1016, so after the in-dungeon 1745/1747 final box the 1337 exit clears the instance and returns to the overworld with a snapshot carrying the clear progress (`internal/game/world_dungeon.go:3090-3208`, `internal/game/world_interact.go:1790`). The START/END of `1347` only affect `consumeTime`/`star` in 1348 and do not directly trigger reward granting (`internal/game/combat_world_ext.go:742-780`)

```mermaid
graph TD
    dungeon_enter[1335 DungeonEnterReq writes ActiveDungeonID and the entry count] --> dungeon_timer[1347 DungeonOperateReq START/END]
    dungeon_timer --> dungeon_operate_rsp[1348 DungeonOperateRsp consumeTime and star]
    dungeon_enter --> dungeon_finish[1339 DungeonFinishReq or 1353 DungeonSweepReq]
    dungeon_finish --> dungeon_ledger[claimMarkedLocked deduplicates by dungeon instance and round]
    dungeon_ledger --> dungeon_reward[1340 or 1354 response with Dungeon.RewardID rewards]
```

### 5.2 Treasure Box Opening, Pickup, and Monster Drops (1745/1747/1749)

| Request | Deduplication Key | Reward Pool Location | Response |
| --- | --- | --- | --- |
| 1745 `TreasureBoxOpenReq` | Scene requests use `boxDedupKey("open", sceneID, ...)`, while `loc_type=DUNGEON` switches to `dungeonBoxDedupKey("open", dungeonID, enterCount, ...)` keyed by dungeon instance; cost-carrying dungeons pre-check balance before any claim | `treasureBoxConfigRewardsFor(pid, sceneID, req, "treasureBoxIndex", "TreasureBoxOpen")` resolves the pool from seeds, the dynamic mapping, or the WorldLevelPool chain by location and box type, then `stageTreasureRewards` stages the drawn batch under the open dedup key including equipment instance IDs, with preview-derived self-built pools when no real pool resolves (`internal/game/world_dungeon.go:395`, `internal/game/world_dungeon.go:1527`, `internal/game/world_dungeon.go:625`) | 1746 carries `status`, non-empty `items` with `packType: PackType_TempStorageArea` and no bag credit, where equipment entries carry a per-instance `instanceId`, and `nextRefreshTime = now+24h` in Unix milliseconds; dungeon opens also write the instance ledger, and modes 2/3 deduct once at the first qualifying open (`internal/game/world_dungeon.go:461`, `internal/game/world_dungeon.go:1614`) |
| 1747 `TreasureBoxPickupReq` | Validates the opened state (scene key or dungeon instance key) before registering through `claimTreasurePickupOnce`, excluding pickIndex from the key; dungeon pickups register only the instance key so re-entry refreshes | Reads the staged batch under the same open dedup key and credits it through `grantStagedTreasureRewards`: equipment instances enter the equipment bag under their staged IDs while only inventory counts increase, plain rewards go through `GrantItem`, and this is the only credit; saves without a staged batch draw one on the spot (`internal/game/world_dungeon.go:500`, `internal/game/world_dungeon.go:1718`) | 1748 carries `status` and `items` with `PackType_TempPack` and increasing `tempPackIndex` except for currency, for the popup, with equipment instance IDs matching the 1746 staged batch |
| 1749 `PickupReq` | `"drop:"+sceneID+":"+dropItemIndex+":"+pickIndex` (`internal/game/world_dungeon.go:1101-1104`) | `treasureBoxConfigRewards(req, "dropItemIndex", "Pickup")` (`internal/game/world_dungeon.go:1116`) | 1750 `status`, `items` (`internal/game/world_dungeon.go:1117-1120`) |

1745 and 1749 register in `ClaimedBoxes` via `claimOnce`, and duplicate requests respond with `StatusCode_REPEAT_GET_REWARD` without further grants (`internal/game/world_dungeon.go:688-706`); adding `sceneID` to the key means older records without it stop matching, so a player may claim one box once more; 1747 enters its own claim ledger and is the only place that credits the bag, while 1746 only stages rewards; together they grant one box exactly once; a successful 1745 writes `WorldExtState.SceneOpenedBoxes[sceneID:index]` and `SceneBoxRefreshTimes[sceneID:index]`, while 1016 reports Open and the persisted millisecond `nextRefreshTime` from the scene ledger only and `TreasureRewards` stays with illustration and 4524 (`combat_world_ext.go:221-243`, `world_interact.go:1580-1605`); dungeon opens also write the instance key `dungeon:<dungeonID>:<enterCount>:<index>`, the 1332/1336 `treasureBoxes` snapshot reports opened state for the current round, and re-entering the same dungeon refreshes the boxes (`internal/game/combat_world_ext.go:284-300`, `internal/game/world_interact.go:1691-1715`)

When a 1746 equipment entry lacks `instanceId`, the client drops the entry, shows no reward popup, and sends no 1747, so clicking the box again hits the open dedup key and replies `StatusCode_REPEAT_GET_REWARD`; in the protocol both `ArmorInstance` and `WeaponInstance` key instances by `instanceId`, so IDs must be allocated before the reply. The current flow allocates weapon, armor, and poster instance IDs when the 1745 batch is drawn and stages the whole batch under the open dedup key (`StagedBoxRewards`), replies per instance in 1746, and bags those exact instances at 1747 with matching inventory counts, instead of rejecting the resend as a replay without a grant; this also removes the old mismatch where open and pickup drew separate batches (`internal/game/world_dungeon.go:395`, `internal/game/world_dungeon.go:500`)

Legacy migration happens in the same read pass: second-level values in `SceneBoxRefreshTimes` below `exploreMilliThreshold` are multiplied by 1000, and a `pick:<scene>:<index>` key is registered for each `scene:index` entry because those boxes were already granted by the old flow; millisecond-era boxes are not registered. Legacy six-part pickup keys carrying box type, location, and `pickIndex` are also migrated to box-scoped keys as a fallback, with old keys left in place so repeated reads stay idempotent (`combat_world_ext.go:188-199`, `combat_world_ext.go:238-248`, `world_dungeon.go:625-640`, `world_dungeon.go:683-697`)

### 5.2.1 Real Pools Versus Preview-Derived Self-Built Pools

Real pools grant through the chains below, and preview-derived self-built pools apply only when none resolves; self-built pools have no official grant capture confirming them, and runtime logs mark the source with preview-derived

| Category | Pool source | Certainty |
| --- | --- | --- |
| Overworld scene boxes | boxId to RelateID (group leader) to the WorldLevelPool base (string construction) to the world-level group to two-level RewardPool draws | Confirmed (three capture samples land inside) |
| Riddle boxes (Type 3) | RelateID equals itself and queries RewardPool/RewardItemPool directly | Confirmed |
| Dungeon settlement, star, task, and sweep | Dungeon.RewardID drawn through its identity WorldLevelPool row | Confirmed (settlement); star/task reuse by convention |
| mt7 resource static boxes | The single-item RIP[dungeonID] pool first when present (36 rows), then the scene WorldLevelPool chain | Confirmed (the former) / inferred (the latter) |
| Preview-derived self-built pool | ShowRewardID to ManualShowReward preview rows (currency row always grants ShowNum, non-currency rows draw 2 to 4 random picks from the candidates, unmet NeedItems substitute ShowItemID, `internal/gamedata/previewdata.go:219`); category generic pools when no preview rows exist | Unproven self-built approximation |

Stamina costs split by NewConsumptionMode: mode 1 deducts at entry; mode 2 deducts once per run at the first dungeon/final box open (entry only gates on balance); mode 3 deducts once at the first specified RewardType box open; mode 4 deducts on successful settlement; sweeps deduct the same single-run amount; amounts come from Dungeon.ItemID/ItemNum through ConsumeItem with 1400 pushes, and shortage replies StatusCode_ITEM_NOT_ENOUGH. No capture sample proves the official mode-2 node among 1745 open, 2760 dispatch, and 1747 pickup, so this implementation deducts at the first open. Every mode-2 dungeon row lacks `RewardID` (such as 130601), so 1339 settlement grants nothing with an empty `rewards` reply and the final box owns the reward at 1745/1747 instead of paying the same preview pool at both settlement and opening (`internal/game/world_dungeon.go:3195-3208`).

The 2760 final-box dispenser itself stays out of scope: the server still never sends DungeonOpenFinalBoxNotice, but settlement now keeps the player inside the dungeon so the static final box opens through 1745/1747 after 1339; the client dispenser never clears its table and resends on leave, so sending 2760 still needs instance-level dedup as a separate task.

### 5.3 Interval Exploration State Machine

After 1825 settles a dispatch, if there is no current interval, `discoverIntervalLocked` selects an `Explore.ExploreInterval` configuration by `IntervalDone % len(configs)`, writes `IntervalID`, `SourceExploreID`, `CreateTime`, and `ExpireTime`, and pushes 1832 (`internal/game/world_dungeon.go:1415-1445`, `internal/game/world_dungeon.go:1708-1726`)

```mermaid
graph TD
    interval_none[No interval, IntervalID=0] --> interval_found[Discovered, IsStart=false, ExpireTime]
    interval_found --> interval_running[1833 IntervalStartReq running, IsStart=true, FinishTime]
    interval_running --> interval_quick[1837 IntervalQuickReq IsQuickFinish=true]
    interval_running --> interval_join[1835 IntervalJoinReq appends Members and shortens FinishTime]
    interval_quick --> interval_claim[1839 IntervalRewardReq]
    interval_running --> interval_claim
    interval_claim --> interval_closed[clearIntervalLocked writes IntervalClosed and increments IntervalDone]
```

`intervalExpired` checks expiry by `ExpireTime` only for intervals that have not started; in-progress intervals are checked by `FinishTime` (`internal/game/world_dungeon.go:1684-1689`). 1839 distinguishes host and friend reward claims by `friendId`: after the host claims, the current interval is cleared and 1832 is pushed; a friend's claim only sets `IsReward` for the corresponding player in `Members` (`internal/game/world_dungeon.go:2095-2210`). Before joining, 1835 validates the friendship, in-progress state, end time, the interval ID and discovery time in `intervalParam`, duplicate joins, and the `MemberCount` limit (`internal/game/world_dungeon.go:2034-2063`)

### 5.4 Moon Shadow Spot Claims and Puzzle Progress

Moon shadow spot claim chain: `2575 CollectMoonReq` → `handleCollectMoon` validates `moonId` and `CollectedMoons` → `moonConfigReward` reads `MoonStone.StoneUnlockData`; when the ID range is 1100 or 1105 and `collectionTypeOfItem(mid) == 10`, the `isSnowGlobeMoonSpot` fallback grants one `gamedata.MoonShardItemID` (`internal/game/world_dungeon.go:2602-2643`, `internal/game/world_dungeon.go:442-455`). Claim status is written to `CollectedMoons` in `world/state_json`, and 2577 enumerates `collectedMoonIds` in ascending ID order (`internal/game/world_dungeon.go:2628-2643`)

Puzzle progress chain: `1323 RiddleStateUpdateReq` sets `firstClear` when `battle_state == "Finish" && is_win` on a first clear, increments `DynamicBoxSeq` and writes `RiddleStates[rid]`; 1324 responds with `riddle_data` and `dynamicTreasureBoxBaseInfo` and grants rewards by `RewardPoolID`/`RepeatRewardPoolID` (`internal/game/combat_world_ext.go:470-528`). The `riddles` of `1016 SceneDataNotice` are assembled by `buildWorldCombatSnapshot` from the same `RiddleStates` (`internal/game/world_interact.go:1626-1690`)

### 5.5 Abyss Seasons and Team Formation

`currentAbyssSeasonID` selects a season by the `StartTime`/`EndTime` of `Abyss.AbyssSeason` rows and `time.Local`; if the table is absent or parsing fails, the built-in 2026 range is used, and values outside the range return `9000001` (`internal/game/abyss_bossrush.go:383-438`). 2112 assembles `seasonInfo` keyed by the current season; `dungeonInfo` is generated from `AbyssTeams` and `AbyssTeamDungeons`; 2115 writes the team-to-dungeon mapping, and 2117 responds with `team` from the team at index 0 or `DefaultStarterCharID` (`internal/game/abyss_bossrush.go:440-548`). 2113 first maps the group via `AbyssSeason.SeasonAchieve`, then looks up `RewardID` by `AchieveID` in `SeasonAchieveGroupInfo`; if none is found, the fixed 102×100 fallback is used (`internal/game/abyss_bossrush.go:249-271`, `internal/game/abyss_bossrush.go:481-509`)

### 5.6 BossRush Stages and Rankings

`bossRushCurrentSeason` takes the current season from `BossRush.BossRushSeason`'s `StartTime`/`EndTime` and `time.Local`; `bossRushStageDefs` returns stages in ascending `BeginDay` order (`internal/game/abyss_bossrush.go:294-339`). 2703 writes `BossRushStage`; 2705 reads the optional `characters` in comma-ok form and deduplicates and overwrites them under `bossRushMaxCharacters = 4` (`internal/game/abyss_bossrush.go:615-699`). 2707 records `BossRushBattleStarted` and a 10-digit Unix-second start point; 2709 requires a battle to have started, then updates `BestScore`, `TotalDamageHP`, `IsPassed`, `TotalConsumeTime`, and `BossRushBestScore` (`internal/game/abyss_bossrush.go:701-773`). 2710 and 2702 respond with `total_rank_ratio = 100`; 2711, 2713, and 2715 only respond with `season_id`/`player_id` and an empty list or status (`internal/game/abyss_bossrush.go:775-802`)

### 5.7 Challenge State Replies and Friend Ranking

The 1321 `battle_state` uses the `BattleState` enum `Start=0`, `Finish=1`, `Reset=2`, `Fail=3`, `Close=4`, where `Start` is the zero value that proto3 omits on the wire and the client reads as the default. Only `Finish` writes `ChallengeBestTimes`, `ChallengeStars`, and the first-clear box, and the star compares the millisecond time against table thresholds converted to milliseconds (`internal/game/combat_world_ext.go:621-709`, `internal/game/combat_world_ext.go:335-344`).

`Fail` and `Reset` write no results at all, and their reply switches to `state=Finish` with a zero `useTime`, so the client runs `SetState(0)` to restore the challenge point from `Opening` while the zero time keeps the run from counting as a clear (`internal/game/combat_world_ext.go:643-652`, `internal/game/combat_world_ext.go:688-694`).

The 1302 `rankInfo` is assembled by `buildChallengeFriendRankInfo` from `SocialExtState.Friends`, one `ChallengeFriendRankInfo{playerInfo,challenge}` per friend where `challenge.player_id` equals `playerInfo.playerId`; only friends with at least one positive best time are sent, a friend without a stored profile is skipped rather than created, and the caller stays out of `rankInfo` because its results travel in `selfChallenge` (`internal/game/combat_world_ext.go:533-541`, `internal/game/combat_world_ext.go:550-579`).

## 6. Concurrency, Lock Order, and Invariants

| Object | Lock Order and Critical Section | Invariant Held | Basis |
| --- | --- | --- | --- |
| `Engine.invMu` (`sync.Mutex`) | The three state structures and the equipment bag share one lock for reads and writes, released only after writes; `handleEquipDisassemble` completes validation, instance deletion, and inscription cleanup inside the lock | Checks and registrations within one request are not interleaved by another request | `internal/game/engine.go:89`, `internal/game/combat_world_ext.go:1175-1317` |
| `lockPlayer(pid)` → `invMu` | 1951 acquires the player shard lock first, then `invMu`, and releases them in the reverse order | Voice collection and playback for the same player are serialized, while `invMu` still protects shared state | `internal/game/lock_seq.go:88-101`, `internal/game/combat_world_ext.go:884-899` |
| `claimOnce` | Performs its own `Lock`/`Unlock`, reads `ClaimedBoxes` internally, and persists immediately | On registration failure, state is unchanged and `REPEAT_GET_REWARD` is returned | `internal/game/world_dungeon.go:677-696` |
| `claimOnceLocked` / `claimMarkedLocked` | Used when the caller already holds `invMu`; the caller persists all registrations together afterward | Multiple reads within one critical section do not overwrite earlier registrations | `internal/game/world_dungeon.go:683-709` |
| `consumeItemLocked` | When the caller already holds `invMu`, reads and writes the inventory directly instead of calling `ConsumeItem` again, which would lock recursively | Wishing Tree unlocking does not block on repeated locking; when the balance is insufficient, nothing is persisted | `internal/game/world_dungeon.go:711-743`, `internal/game/world_dungeon.go:2718-2727` |
| 1833/1837 two-stage deduction | Check first and release `invMu` → `ConsumeItem` → reacquire the lock and recheck the interval state → if the state has changed, refund via `GrantItem` | Among concurrent requests, only one deduction actually changes the interval state | `internal/game/world_dungeon.go:1852-1885`, `internal/game/world_dungeon.go:1929-1958` |
| Notification sending | `pushIntervalNotice` is called by the caller after releasing `invMu` | No packets are sent while the lock is held | `internal/game/world_dungeon.go:1767-1781`, `internal/game/world_dungeon.go:1892`, `internal/game/world_dungeon.go:2209` |
| BossRush battle flag | 2707 sets `BossRushBattleStarted = true` under `invMu`; 2709 checks and clears it under the same lock | 2709 without a started battle responds with `StatusCode_BAD_REQ`; duplicate reports do not accumulate battle duration | `internal/game/abyss_bossrush.go:706-711`, `internal/game/abyss_bossrush.go:731-765` |
| Read-only paths | 1334, 1819, 2577, 2112, 2117, 2701, and 4523 call `loadWorldState`/`loadWorldExt`/`loadAbyssState` directly without acquiring `invMu` | These handlers only construct responses and do not write state | `internal/game/world_dungeon.go:2396`, `internal/game/world_dungeon.go:1260`, `internal/game/world_dungeon.go:2632`, `internal/game/abyss_bossrush.go:443`, `internal/game/abyss_bossrush.go:537`, `internal/game/abyss_bossrush.go:568`, `internal/game/combat_world_ext.go:1464` |
| Friend interval reads | 1841 acquires and releases `invMu` for each friend ID in turn to read another player's state, and assembles the response outside the lock | Each friend's snapshot comes from the same persisted state | `internal/game/world_dungeon.go:2229-2245` |

## 7. Related Tests and Acceptance Commands

All four test files use `package game`, built-in static tables, and in-memory `net.Pipe` connections, with no external services or fixed ports

### 7.1 `abyss_bossrush_test.go` (262 lines)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestAbyssQuestRewardUsesConfiguredPool` | 2114 expands configured rewards via `Abyss.SeasonAchieve` (`internal/game/abyss_bossrush_test.go:109`) | `go test ./internal/game -run TestAbyssQuestRewardUsesConfiguredPool -count=1` |
| `TestBossRushQuestRewardUsesConfiguredPool` | 2718 expands configured rewards via `BossRush.BossRushAchieve` (`internal/game/abyss_bossrush_test.go:157`) | `go test ./internal/game -run TestBossRushQuestRewardUsesConfiguredPool -count=1` |
| `TestQuestRewardFallbackWhenConfigMissing` | When config is missing, 2114/2718 fall back to the fixed 102×100 (`internal/game/abyss_bossrush_test.go:212`) | `go test ./internal/game -run TestQuestRewardFallbackWhenConfigMissing -count=1` |

### 7.2 `abyss_dungeon_test.go` (352 lines)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestCurrentAbyssSeasonID` | Built-in season ranges and the `9000001` fallback (`internal/game/abyss_dungeon_test.go:16`) | `go test ./internal/game -run TestCurrentAbyssSeasonID -count=1` |
| `TestDungeonEnterAndRepeatEnterResponse` | Team, dungeon data, and gathering limits in 1336 and 1332 (`internal/game/abyss_dungeon_test.go:60`) | `go test ./internal/game -run TestDungeonEnterAndRepeatEnterResponse -count=1` |
| `TestDungeonExitPushesSceneDataToOriginalChannel` | 1337 restores the pre-entry channel and pushes 1016 (`internal/game/abyss_dungeon_test.go:89`) | `go test ./internal/game -run TestDungeonExitPushesSceneDataToOriginalChannel -count=1` |
| `TestAbyssInfoAndTeamSwitch` | 2112 season info and 2118 team snapshot (`internal/game/abyss_dungeon_test.go:121`) | `go test ./internal/game -run TestAbyssInfoAndTeamSwitch -count=1` |
| `TestBlessTreeUnlockRejectsInsufficientBalance` | 2587 responds with `StatusCode_ITEM_NOT_ENOUGH` on insufficient balance and does not write the node (`internal/game/abyss_dungeon_test.go:193`) | `go test ./internal/game -run TestBlessTreeUnlockRejectsInsufficientBalance -count=1` |
| `TestExploreStartTimeSurvivesProtocolRoundTrip` | The `startTime` in 1820/1822 remains a millisecond value after strict decoding (`internal/game/abyss_dungeon_test.go:228`) | `go test ./internal/game -run TestExploreStartTimeSurvivesProtocolRoundTrip -count=1` |
| `TestBossRushResponsesCarryFullDescriptorFields` | Fields of 2702/2704/2706/2708/2710 are preserved under strict decoding (`internal/game/abyss_dungeon_test.go:281`) | `go test ./internal/game -run TestBossRushResponsesCarryFullDescriptorFields -count=1` |

### 7.3 `combat_world_ext_test.go` (1315 lines)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestWorldExtFieldNamesMatchDescriptor` | Response field names match the descriptor (`internal/game/combat_world_ext_test.go:206`) | `go test ./internal/game -run TestWorldExtFieldNamesMatchDescriptor -count=1` |
| `TestWorldExtChallengeStarFromConfig` | 1322 computes the star rating from `Challenge.Challenge` second thresholds and millisecond elapsed time; missing config falls back to three stars (`internal/game/combat_world_ext_test.go:291`) | `go test ./internal/game -run TestWorldExtChallengeStarFromConfig -count=1` |
| `TestWorldExtDungeonOperateStarFromElapsed` | 1348 responds with `consumeTime`/`star` from START/END elapsed time and `Dungeon.Dungeon` thresholds (`internal/game/combat_world_ext_test.go:325`) | `go test ./internal/game -run TestWorldExtDungeonOperateStarFromElapsed -count=1` |
| `TestWorldExtDungeonOperateWithoutStartFallsBack` | 1348 falls back to 0/3 without START (`internal/game/combat_world_ext_test.go:374`) | `go test ./internal/game -run TestWorldExtDungeonOperateWithoutStartFallsBack -count=1` |
| `TestWorldExtRiddleRspFieldsSurviveStrictDecode` | The `riddle_data` and dynamic box fields of 1324 survive strict decoding (`internal/game/combat_world_ext_test.go:387`) | `go test ./internal/game -run TestWorldExtRiddleRspFieldsSurviveStrictDecode -count=1` |
| `TestWorldExtInscriptionLevelUsesPersistedAndConfig` | 1702 responds with the actual level from the persisted level and `Inscription.Inscription` config (`internal/game/combat_world_ext_test.go:492`) | `go test ./internal/game -run TestWorldExtInscriptionLevelUsesPersistedAndConfig -count=1` |
| `TestEquipDisassembleRemovesInstancesAndBlocksReplay` | 1957 deletes instances and rejects repeated disassembly (`internal/game/combat_world_ext_test.go:552`) | `go test ./internal/game -run TestEquipDisassembleRemovesInstancesAndBlocksReplay -count=1` |
| `TestEquipDisassembleGrantsConfiguredWeaponRewards` | 1958 grants configured rewards through the `Weapon.*` disassembly chain (`internal/game/combat_world_ext_test.go:664`) | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredWeaponRewards -count=1` |
| `TestEquipDisassembleGrantsConfiguredArmorRewards` | 1958 grants configured rewards through the `Armor.*` disassembly chain (`internal/game/combat_world_ext_test.go:696`) | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredArmorRewards -count=1` |
| `TestEquipDisassembleClearsInscription` | Disassembly also clears inscriptions and levels (`internal/game/combat_world_ext_test.go:726`) | `go test ./internal/game -run TestEquipDisassembleClearsInscription -count=1` |
| `TestWorldExtRiddle1551003Scene1001RewardAndReentry` | Puzzle 1551003 grants rewards in scene 1001 and 1016 carries `riddles` after re-entry (`internal/game/combat_world_ext_test.go:879`) | `go test ./internal/game -run TestWorldExtRiddle1551003Scene1001RewardAndReentry -count=1` |
| `TestWorldExtChallengeFriendRankCarriesChallengeInfos` | 1302 `selfChallenge` carries millisecond best times sorted by challenge ID, while challenges without a result and the empty `rankInfo` stay as they are (`internal/game/combat_world_ext_test.go:951`) | `go test ./internal/game -run TestWorldExtChallengeFriendRankCarriesChallengeInfos -count=1` |
| `TestWorldExtChallengeStarMillisecondBoundaries` | Millisecond elapsed time is tiered at the 1000x threshold boundaries, where the boundary keeps the higher star and one more millisecond drops it, and the measured 32647 milliseconds is two stars (`internal/game/combat_world_ext_test.go:1013`) | `go test ./internal/game -run TestWorldExtChallengeStarMillisecondBoundaries -count=1` |
| `TestMigrateChallengeStarsOnLogin` | The login migration raises legacy stars from millisecond best times, keeps higher stale values and star-only entries, and never applies the three-star fallback for missing config (`internal/game/combat_world_ext_test.go:1047`) | `go test ./internal/game -run TestMigrateChallengeStarsOnLogin -count=1` |
| `TestMigrateChallengeStarsOnLoginIdempotent` | The login entry migrates once, and a version rollback followed by a recompute changes nothing because it takes the max (`internal/game/combat_world_ext_test.go:1097`) | `go test ./internal/game -run TestMigrateChallengeStarsOnLoginIdempotent -count=1` |
| `TestMigrateChallengeStarsOnLoginConcurrent` | Concurrent migrations serialize on the same `invMu` and end with one consistent star and version (`internal/game/combat_world_ext_test.go:1138`) | `go test ./internal/game -run TestMigrateChallengeStarsOnLoginConcurrent -count=1` |
| `TestWorldExtChallengeFailRepliesFinishWithoutResult` | 1321 Fail and Reset write neither results, stars, nor the first-clear box, and the reply switches to `state=Finish` with a zero time (`internal/game/combat_world_ext_test.go:1172`) | `go test ./internal/game -run TestWorldExtChallengeFailRepliesFinishWithoutResult -count=1` |
| `TestWorldExtChallengeStartAckKeepsStateWithoutResult` | 1321 Start replies with `challengeId` only, carrying no star or box and leaving stored results untouched (`internal/game/combat_world_ext_test.go:1217`) | `go test ./internal/game -run TestWorldExtChallengeStartAckKeepsStateWithoutResult -count=1` |
| `TestWorldExtChallengeFriendRankListsFriendResults` | 1302 `rankInfo` carries friends with results in the official shape while the caller stays in `selfChallenge` (`internal/game/combat_world_ext_test.go:1261`) | `go test ./internal/game -run TestWorldExtChallengeFriendRankListsFriendResults -count=1` |

### 7.4 `r2_world_test.go` (810 lines)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestR2CollectMoonValidatesConfigAndRepeat` | 2575 config validation, duplicate claims, and unconfigured IDs are not persisted (`internal/game/r2_world_test.go:36`) | `go test ./internal/game -run TestR2CollectMoonValidatesConfigAndRepeat -count=1` |
| `TestCollectMoonSnowGlobeSpotsGrantShardAndDedup` | Moon shadow spots in the 1105 range grant the default moon shard and deduplicate by ID (`internal/game/r2_world_test.go:76`) | `go test ./internal/game -run TestCollectMoonSnowGlobeSpotsGrantShardAndDedup -count=1` |
| `TestCollectMoonOverworldType10Spot` | Type10 moon spot 11001002 in the 1100 range grants the default shard and persists the claim (`internal/game/r2_world_test.go:121`) | `go test ./internal/game -run TestCollectMoonOverworldType10Spot -count=1` |
| `TestR2DungeonFinishAndSweepRejectReplay` | 1339/1353 reject duplicate settlement by dungeon instance and entry round (`internal/game/r2_world_test.go:163`) | `go test ./internal/game -run TestR2DungeonFinishAndSweepRejectReplay -count=1` |
| `TestR2CollectCoinRejectsReplayAndNoDungeon` | 1341 does not mint coins without a dungeon or on duplicate indices (`internal/game/r2_world_test.go:226`) | `go test ./internal/game -run TestR2CollectCoinRejectsReplayAndNoDungeon -count=1` |
| `TestR2ExploreQuickFinishAndCollectRejectForgedEID` | 1823/1829 reject forged or unstarted dispatch IDs (`internal/game/r2_world_test.go:247`) | `go test ./internal/game -run TestR2ExploreQuickFinishAndCollectRejectForgedEID -count=1` |
| `TestR2TreasureBoxDedupKeysDistinct` | 1745 keys differ by box type, index, and location, while 1747 grants once per box (`internal/game/r2_world_test.go:326`) | `go test ./internal/game -run TestR2TreasureBoxDedupKeysDistinct -count=1` |
| `TestIssue8PickupRequiresOpenAndIgnoresPickIndex` | An unopened 1747 grants nothing and a replay with a different pickIndex grants only once (`internal/game/issue8_treasure_box_test.go:119`) | `go test ./internal/game -run TestIssue8PickupRequiresOpenAndIgnoresPickIndex -count=1` |
| `TestIssue51DungeonChestOpenPickupGrantsRewards` | 1336 lists dungeon box seeds, 1745 stages non-empty items, 1747 credits the bag with 1400 pushes, and same-instance replays are rejected (`internal/game/issue51_dungeon_chest_test.go:177`) | `go test ./internal/game -run TestIssue51DungeonChestOpenPickupGrantsRewards -count=1` |
| `TestIssue51DungeonChestRefreshOnReenter` | Re-entering the same dungeon restores the closed snapshot and grants again on a fresh open (`internal/game/issue51_dungeon_chest_test.go:272`) | `go test ./internal/game -run TestIssue51DungeonChestRefreshOnReenter -count=1` |
| `TestIssue51DynamicGamePlayRewardBoxMapping` | 1451 validates the box ID and registers the sequence mapping, and the dynamic box grants through the mapped pool (`internal/game/issue51_dungeon_chest_test.go:313`) | `go test ./internal/game -run TestIssue51DynamicGamePlayRewardBoxMapping -count=1` |
| `TestIssue51PreviewDerivedPoolDraw` | The preview-derived pool always grants the currency row and every drawn item comes from preview rows (`internal/game/issue51_dungeon_chest_test.go:418`) | `go test ./internal/game -run TestIssue51PreviewDerivedPoolDraw -count=1` |
| `TestIssue51PreviewDrawCapsNonCurrency` | Across fifty seeds the preview draw keeps exactly one currency row and 2 to 4 non-currency drops (`internal/game/issue51_dungeon_chest_test.go:459`) | `go test ./internal/game -run TestIssue51PreviewDrawCapsNonCurrency -count=1` |
| `TestIssue51FinalBoxArmorStagingFlow` | Dungeon 130601 final box: 1746 armor carries instance IDs without bag or inventory credit, 1747 bags the same instances, 1748 IDs match, and replays are rejected (`internal/game/issue51_dungeon_chest_test.go:514`) | `go test ./internal/game -run TestIssue51FinalBoxArmorStagingFlow -count=1` |
| `TestIssue51SceneBoxWorldLevelDraw` | Scene boxes draw through the WorldLevelPool chain with the narrowest currency band (`internal/game/issue51_dungeon_chest_test.go:624`) | `go test ./internal/game -run TestIssue51SceneBoxWorldLevelDraw -count=1` |
| `TestIssue51StaminaMode2GateAndOpenDeduct` | The resource-dungeon stamina gate rejects entry and the first box open deducts once per run (`internal/game/issue51_dungeon_chest_test.go:665`) | `go test ./internal/game -run TestIssue51StaminaMode2GateAndOpenDeduct -count=1` |
| `TestIssue51StaminaMode4FinishDeduct` | The success mode deducts the activity ticket at settlement and grants the RewardID pool (`internal/game/issue51_dungeon_chest_test.go:713`) | `go test ./internal/game -run TestIssue51StaminaMode4FinishDeduct -count=1` |
| `TestIssue8LegacySecondsBoxMigrated` | A second-level value becomes milliseconds and registers a pickup key, so the old box grants nothing and repeated reads stay idempotent (`internal/game/issue8_legacy_test.go:48`) | `go test ./internal/game -run TestIssue8LegacySecondsBoxMigrated -count=1` |
| `TestIssue8LegacyPickKeyMigrated` | A box with a legacy six-part pickup key is migrated without a second grant (`internal/game/issue8_legacy_test.go:73`) | `go test ./internal/game -run TestIssue8LegacyPickKeyMigrated -count=1` |
| `TestIssue8MillisecondBoxNotMigrated` | A millisecond-era box is not blocked by migration and a 1747 grants normally (`internal/game/issue8_legacy_test.go:95`) | `go test ./internal/game -run TestIssue8MillisecondBoxNotMigrated -count=1` |
| `TestR2TreasureBoxOpenStagesConfiguredRewards` | 1746 carries staging entries and leaves balances unchanged until pickup (`internal/game/r2_world_test.go:363`) | `go test ./internal/game -run TestR2TreasureBoxOpenStagesConfiguredRewards -count=1` |
| `TestIssue8OpenedBoxStateRoundTripAndSceneIsolation` | Dedup keys and the opened-state ledger are isolated by scene, and a replay still returns `REPEAT_GET_REWARD` (`internal/game/issue8_treasure_box_test.go:46`) | `go test ./internal/game -run TestIssue8OpenedBoxStateRoundTripAndSceneIsolation -count=1` |
| `TestR2GatherTypeFollowsRewardConfig` | The `gatherType` of 1752 follows the configured `NewGatherType` (`internal/game/r2_world_test.go:468`) | `go test ./internal/game -run TestR2GatherTypeFollowsRewardConfig -count=1` |
| `TestR2DungeonGatherLimitsFollowConfig` | The gathering limits of 1336 follow the scene and `Gather.GatherRule` config (`internal/game/r2_world_test.go:502`) | `go test ./internal/game -run TestR2DungeonGatherLimitsFollowConfig -count=1` |
| `TestR2BlessTreeUnlockAtomicUnderConcurrency` | Only one concurrent 2587 request passes (`internal/game/r2_world_test.go:554`) | `go test ./internal/game -run TestR2BlessTreeUnlockAtomicUnderConcurrency -count=1` |
| `TestR2TreasureDigRejectsForgedIDAndReplay` | 4521 rejects forged archaeology IDs and repeated digs (`internal/game/r2_world_test.go:650`) | `go test ./internal/game -run TestR2TreasureDigRejectsForgedIDAndReplay -count=1` |
| `TestR2BossRushUint64DamageAndCharacterOverwrite` | 2709 reads `total_damage_hp` as a string; 2705 overwrites the historical character list (`internal/game/r2_world_test.go:707`) | `go test ./internal/game -run TestR2BossRushUint64DamageAndCharacterOverwrite -count=1` |
| `TestR2FieldNamesSurviveStrictDescriptorRoundTrip` | Response fields related to the three modules are not dropped under strict decoding (`internal/game/r2_world_test.go:797`) | `go test ./internal/game -run TestR2FieldNamesSurviveStrictDescriptorRoundTrip -count=1` |

### 7.5 `dungeon_spawn_test.go` (169 lines)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestDungeonEnterUsesConfiguredBornPoint` | The `team` and `dungeon_data` of 1336 use the container `Born[0]` for Abyss `99030001` and element simulation `220101`, ignoring the hub coordinates carried by the request (`internal/game/dungeon_spawn_test.go:101`) | `go test ./internal/game -run TestDungeonEnterUsesConfiguredBornPoint -count=1` |
| `TestDungeonRepeatEnterUsesConfiguredBornPoint` | A repeated 1331 entry without a transform resolves `Born[0]` by dungeon ID instead of returning to the origin (`internal/game/dungeon_spawn_test.go:134`) | `go test ./internal/game -run TestDungeonRepeatEnterUsesConfiguredBornPoint -count=1` |
| `TestDungeonSpawnPointWithoutContainerKeepsRequest` | When the container lacks the dungeon, the requested transform is kept, preserving the previous behavior of container-less deployments (`internal/game/dungeon_spawn_test.go:161`) | `go test ./internal/game -run TestDungeonSpawnPointWithoutContainerKeepsRequest -count=1` |

Overall regression command: `go test ./internal/game -count=1`
