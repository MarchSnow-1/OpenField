# 副本、战斗扩展、深渊与首领挑战

> 覆盖源码：`internal/game/world_dungeon.go`、`internal/game/combat_world_ext.go`、`internal/game/abyss_bossrush.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 世界探索与收集 | `internal/game/world_dungeon.go:862-991` | 收集物登记与领奖、收集品编号查询，状态写入 `player_kv` 的 `world/state_json` |
| 宝箱、掉落与采集 | `internal/game/world_dungeon.go:991-1187` | 开箱、拾取、怪物掉落拾取、采集，奖励池经静态表推导 |
| 探索派遣与间隙探索 | `internal/game/world_dungeon.go:1258-1531`、`internal/game/world_dungeon.go:1588-2291` | 派遣开始/加速/领奖/取消，间隙发现、开始、加速、好友加入与领奖 |
| 副本进出与结算 | `internal/game/world_dungeon.go:2392-2552` | 副本视图、进入、退出、结算、扫荡，记录返回场景与频道 |
| 月石与祈愿树 | `internal/game/world_dungeon.go:2585-2786` | 月影点领取、月石信息、祈愿树列表与解锁 |
| 挑战、解谜与战斗扩展 | `internal/game/combat_world_ext.go:381-663` | 挑战成绩、谜题状态、旗标战斗、遭遇战与动态宝箱索引 |
| 副本扩展与铭文分解 | `internal/game/combat_world_ext.go:665-852`、`internal/game/combat_world_ext.go:984-1346` | 副本重进、任务/星级领奖、副本计时、铭文镶嵌移除、装备分解 |
| 通用游戏与考古消息 | `internal/game/combat_world_ext.go:782-786`、`internal/game/combat_world_ext.go:872-906`、`internal/game/combat_world_ext.go:1399-1533` | 临时背包、语音收集、角色死亡与采集武器、传送、考古寻宝 |
| 深渊与 BossRush | `internal/game/abyss_bossrush.go:440-834` | 深渊信息、编队、任务领奖、排行榜回包；BossRush 赛季、阶段、战斗记录与排名回包 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责 MsgID 路由 | 三块处理器均由 `Engine.OnPacket` 的 `switch msgID` 调用（`internal/game/engine.go:437-954`）；认证与去重在进入处理器之前执行（`internal/game/engine.go:372-435`） |
| 不负责静态表加载 | 三块只调用 `e.tables.LoadSheet`、`e.configInt32` 等读取接口（`internal/game/world_dungeon.go:35-71`、`internal/game/combat_world_ext.go:38-82`、`internal/game/abyss_bossrush.go:227-339`），表加载在 `internal/gamedata` |
| 不负责背包与装备包的底层持久化 | 通过 `loadInventory` / `saveInventory`、`loadEquipBag` / `saveEquipBag` 调用存储层（`internal/game/world_dungeon.go:722-743`、`internal/game/combat_world_ext.go:796-805`、`internal/game/combat_world_ext.go:1175-1251`） |
| 不负责月影点摆放与 1016 快照组装 | 摆放状态机在 `internal/game/world_interact.go:578`，`1016 SceneDataNotice` 的 riddles/dungeons 快照由 `buildWorldCombatSnapshot`（`internal/game/world_interact.go:1626-1690`）与 `buildWorldDungeonSnapshot`（`internal/game/world_interact.go:1695-1710`）读取本文覆盖的存档字段后组装 |
| 不负责真实排行榜服务 | 深渊好友榜、全服榜与 BossRush 好友榜、详情、终止接口只回空列表或状态（`internal/game/abyss_bossrush.go:550-562`、`internal/game/abyss_bossrush.go:775-802`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/game/engine.go` | 提供 `invMu`（`internal/game/engine.go:89`）、`playerLocks`（`internal/game/engine.go:78`）与 rewards 发放入口，三块处理器作为 `Engine` 方法实现 | `internal/game/engine.go:68-121` |
| `internal/gamedata` | 提供 `Tables.LoadSheet`、`PoolRewards`、`BlessTrees`、`FlagIDs` 与 `GlobalInt` | `internal/game/world_dungeon.go:39`、`internal/game/world_dungeon.go:1001-1025`、`internal/game/world_dungeon.go:2656`、`internal/game/world_dungeon.go:2022` |
| `internal/game/unlock.go` | 提供 `blessTreeOpen` 与 `blessTreeUnlockNode`，解锁处理器只消费其返回值 | `internal/game/unlock.go:61`、`internal/game/unlock.go:74`、`internal/game/world_dungeon.go:2708`、`internal/game/world_dungeon.go:2756` |
| `internal/netx` | 处理器通过 `sess.SendJSON` 发回包，`Session` 负责组帧与发送 | `internal/game/world_dungeon.go:2621`、`internal/netx/session.go:232` |

## 2. 核心数据结构与持久化

### 2.1 `WorldState`（`internal/game/world_dungeon.go:546-562`）

| 字段 | JSON 键 | 类型 | 用途与依据 |
| --- | --- | --- | --- |
| `CollectedItems` | `collected_items` | `map[uint32]bool` | 收集物登记（`internal/game/world_dungeon.go:862-905`） |
| `RewardedCollections` | `rewarded_collections` | `map[uint32]bool` | 收集物领奖登记（`internal/game/world_dungeon.go:918-958`） |
| `CollectedMoons` | `collected_moons` | `map[uint32]bool` | 月影点领取登记（`internal/game/world_dungeon.go:2599-2617`） |
| `Explores` | `explores` | `map[uint32]ExploreEntry` | 派遣实例（`internal/game/world_dungeon.go:1298-1310`） |
| `ClaimedBoxes` | `claimed_boxes` | `map[string]bool` | 一次性领奖账本，宝箱/采集/副本/祈愿树等共用（`internal/game/world_dungeon.go:677-709`） |
| `ActiveDungeonID` | `active_dungeon_id` | `uint32` | 当前进行的副本，进入时写入、1337 退出与扫荡结算时清零，1339 普通结算保留以便赛后在副本内开终局箱（`internal/game/world_dungeon.go:3055`、`internal/game/world_dungeon.go:3109`、`internal/game/world_dungeon.go:3254`） |
| `ReturnSceneID` / `ReturnChannelID` | `return_scene_id` / `return_channel_id` | `uint32` | 进入副本前的位置，退出与结算时还原（`internal/game/world_dungeon.go:2429-2430`、`internal/game/world_dungeon.go:2476-2480`） |
| `BlessTreeNodes` | `bless_tree_nodes` | `map[uint32][]uint32` | 每个祈愿树定义已解锁的节点（`internal/game/world_dungeon.go:2682`、`internal/game/world_dungeon.go:2774`） |
| `SceneProgressMap` | `scene_progress_map` | `map[uint32]uint32` | 场景进度；旧档中大于 5 的条目迁移到 `DungeonEnterCounts`（`internal/game/world_dungeon.go:627-642`） |
| `DungeonEnterCounts` | `dungeon_enter_counts` | `map[uint32]uint32` | 副本进入次数，参与结算去重键（`internal/game/world_dungeon.go:2431`、`internal/game/world_dungeon.go:2493`） |
| `DungeonFinishCounts` / `DungeonExitCounts` / `DungeonLastFinishTimes` | `dungeon_finish_counts` / `dungeon_exit_counts` / `dungeon_last_finish_times` | `map[uint32]uint32` / `map[uint32]uint32` / `map[uint32]int64` | 各副本通关次数、退出次数与最近通关时间（Unix 秒）；通关进度经 1340、1334 与 1016 的 `DungeonData.finishTimes` 下发，客户端据此解锁 `DungeonID` 指向该前置关的后继副本（`internal/game/world_dungeon.go:738-740`、`internal/game/world_dungeon.go:3129`） |
| `DynBoxSeq` / `DynBoxes` | `dyn_box_seq` / `dyn_boxes` | `uint32` / `map[uint32]uint32` | 动态宝箱索引递增序号与序号到宝箱配置编号的映射，1451 发号时登记（`internal/game/world_dungeon.go:642-646`、`internal/game/world_dungeon.go:1516-1546`） |
| `Interval` / `IntervalClosed` | `interval` / `interval_closed` | `IntervalState` | 当前间隙与最近完成槽位（`internal/game/world_dungeon.go:1733-1740`） |
| `IntervalDone` | `interval_done` | `uint32` | 间隙发现轮次（`internal/game/world_dungeon.go:1713`、`internal/game/world_dungeon.go:1738`） |

### 2.2 `ExploreEntry` 与 `IntervalState`

| 结构 | 字段 | 单位与依据 |
| --- | --- | --- |
| `ExploreEntry`（`internal/game/world_dungeon.go:469-478`） | `StartTime`、`FinishTime` | Unix 毫秒；读档时经 `normalizeExploreUnixMilli` 把旧秒级值乘 1000（`internal/game/world_dungeon.go:496-509`、`internal/game/world_dungeon.go:596-604`） |
| `ExploreEntry` | `Times`、`IsQuickFinish`、`IsActivity`、`CollectItemIDs`、`CollectReward` | 轮次、加速标记、活动标记、采集物列表与采集领奖标记（`internal/game/world_dungeon.go:657-670`） |
| `IntervalState`（`internal/game/world_dungeon.go:1588-1599`） | `IntervalID`、`SourceExploreID`、`SourceIsActivity` | 间隙编号与来源调查点；奖励按来源展开（`internal/game/world_dungeon.go:1805-1815`） |
| `IntervalState` | `CreateTime`、`ExpireTime`、`StartTime`、`FinishTime` | Unix 毫秒，`intervalSecondMilli` 为秒到毫秒换算系数（`internal/game/world_dungeon.go:1549-1557`） |
| `IntervalState` | `IsStart`、`IsQuickFinish`、`Members` | 进行标记、加速标记与成员列表（`internal/game/world_dungeon.go:2064-2075`、`internal/game/world_dungeon.go:1963-1965`） |

### 2.3 `WorldExtState`（`internal/game/combat_world_ext.go:93-135`）

| 字段组 | 字段 | 依据 |
| --- | --- | --- |
| 挑战与战斗 | `ChallengeBestTimes`、`ChallengeStars`、`ChallengeStarVersion`、`ChallengeRewarded`、`RiddleStates`、`FlagBattleStates`、`FlagBattleTimes`、`EncounterStates`、`DynamicBoxSeq` | `internal/game/combat_world_ext.go:93-135`、`internal/game/combat_world_ext.go:569-646`、`internal/game/combat_world_ext.go:647-706`、`internal/game/combat_world_ext.go:707-775`、`internal/game/combat_world_ext.go:776-817` |
| 语音 | `VoiceRegions`、`VoicePlayingID`、`VoicePlayingUntil` | `VoicePlayingUntil` 为 Unix 毫秒截止时刻，播放互斥窗口常量 `voicePlaybackDurationMillis = 3000`（`internal/game/combat_world_ext.go:30`、`internal/game/combat_world_ext.go:887-898`） |
| 铭文 | `WeaponInscriptions`、`InscriptionLevels` | 两者键均为武器实例号（`internal/game/combat_world_ext.go:798-803`） |
| 副本扩展 | `DungeonOperateStart`、`DungeonOperateDungeonID` | `DungeonOperateStart` 为 Unix 毫秒计时起点（`internal/game/combat_world_ext.go:759-771`） |
| 副本领奖与考古 | `GatherWeapons`、`TreasureRewards`、`SceneOpenedBoxes`、`TreasureAchieves`、`TreasureDigs`、`DungeonTaskClaimed`、`DungeonStarClaimed` | `internal/game/combat_world_ext.go:699-739`、`internal/game/combat_world_ext.go:1434-1550` |

### 2.4 `AbyssBossRushState` 与 `BossRushStageStat`（`internal/game/abyss_bossrush.go:34-56`）

| 字段 | 类型 | 用途与依据 |
| --- | --- | --- |
| `AbyssClaimed` | `map[uint32]bool` | 深渊任务按 `conditionId` 去重（`internal/game/abyss_bossrush.go:489-493`） |
| `AbyssTeams` / `AbyssTeamDungeons` | `map[uint32]TeamState` / `map[uint32]uint32` | 深渊编队与队伍对应副本（`internal/game/abyss_bossrush.go:519-527`） |
| `BossRushStage` / `BossRushBestScore` | `int32` / `uint64` | 当前阶段与最高总分（`internal/game/abyss_bossrush.go:629`、`internal/game/abyss_bossrush.go:746-748`） |
| `BossRushClaimed` | `map[uint32]bool` | BossRush 任务按 `achieve_id` 去重（`internal/game/abyss_bossrush.go:812-816`） |
| `BossRushStageStats` | `map[int32]BossRushStageStat` | 每阶段最佳成绩（`internal/game/abyss_bossrush.go:750-762`） |
| `BossRushCharacters` | `[]uint32` | 入关上报角色，上限 `bossRushMaxCharacters = 4`（`internal/game/abyss_bossrush.go:28`、`internal/game/abyss_bossrush.go:655-675`） |
| `BossRushBattleStarted` / `BossRushBattleTime` | `bool` / `int64` | 服务端记录的进行中战斗起点，`BossRushBattleTime` 为 10 位 Unix 秒（`internal/game/abyss_bossrush.go:705-709`、`internal/game/abyss_bossrush.go:758-760`） |
| `BossRushStageStat` | `BestScore`、`IsPassed`、`TotalScore`、`TotalDamageHP`（`uint64`）、`TotalConsumeTime`（Unix 秒差值） | `internal/game/abyss_bossrush.go:50-56`、`internal/game/abyss_bossrush.go:751-762` |

### 2.5 持久化位置

| 状态 | 命名空间 / 键 | 读取函数 | 写入函数 |
| --- | --- | --- | --- |
| `WorldState` | `player_kv`，namespace `world`，key `state_json`（`internal/game/world_dungeon.go:25-28`） | `loadWorldState`（`internal/game/world_dungeon.go:564-650`） | `saveWorldState`（`internal/game/world_dungeon.go:771-778`） |
| `WorldExtState` | `player_kv`，namespace `world_ext`，key `state_json`（`internal/game/combat_world_ext.go:23-25`） | `loadWorldExt`（`internal/game/combat_world_ext.go:120-194`） | `saveWorldExt`（`internal/game/combat_world_ext.go:196-203`） |
| `AbyssBossRushState` | `player_kv`，namespace `abyss_bossrush`，key `state_json`（`internal/game/abyss_bossrush.go:21-23`） | `loadAbyssState`（`internal/game/abyss_bossrush.go:88-118`） | `saveAbyssState`（`internal/game/abyss_bossrush.go:120-127`） |

三块状态均以 JSON 序列化后写入 `store.Store`；`e.store == nil` 或 `pid == 0` 时写入直接返回（`internal/game/world_dungeon.go:772`、`internal/game/combat_world_ext.go:197`、`internal/game/abyss_bossrush.go:121`）。读取时先构造带空 map 的零值结构，再覆盖反序列化字段并对 nil map 补建（`internal/game/world_dungeon.go:565-575`、`internal/game/combat_world_ext.go:121-138`、`internal/game/abyss_bossrush.go:89-114`）

## 3. 协议与入口清单

三块的请求路由统一由 `Engine.OnPacket` 完成（`internal/game/engine.go:437-954`）；下表的 Handler 列对请求给出路由函数与 `engine.go` 行号，对回包与通知给出实际调用 `SendJSON` 的函数与所在文件行号

### 3.1 `world_dungeon.go` 协议表

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1741 | CollectingReq | 客户端→服务端 | `handleCollecting`（engine.go:670） | `itemId`:uint32 |
| 1743 | CollectionRewardReq | 客户端→服务端 | `handleCollectionReward`（engine.go:672） | `itemId`:uint32 |
| 1997 | GetCollectItemIdsReq | 客户端→服务端 | `handleGetCollectItemIds`（engine.go:778） | 无请求字段 |
| 1745 | TreasureBoxOpenReq | 客户端→服务端 | `handleTreasureBoxOpen`（engine.go:674） | `boxType`:enum、`treasureBoxIndex`:uint32、`loc_type`:enum |
| 1747 | TreasureBoxPickupReq | 客户端→服务端 | `handleTreasureBoxPickup`（engine.go:676） | `boxType`:enum、`boxIndex`:uint32、`pickIndex`:int32、`loc_type`:enum |
| 1749 | PickupReq | 客户端→服务端 | `handlePickup`（engine.go:678） | `dropItemIndex`:uint32、`pickIndex`:int32 |
| 1751 | GatherReq | 客户端→服务端 | `handleGather`（engine.go:680） | `gatherItem`:message，含 `Index`/`index`、`Reward`/`reward` |
| 1451 | GamePlayRewardReq | 客户端→服务端 | `handleGamePlayReward`（engine.go:566） | `rewardId`:uint32 |
| 1851 | MonsterDeadReq | 客户端→服务端 | `handleMonsterDead`（engine.go:720） | `monsterIndex`:uint32 |
| 1871 | SceneProcessListReq | 客户端→服务端 | `handleSceneProcessList`（engine.go:728） | 无请求字段 |
| 1819 | ExploreInitReq | 客户端→服务端 | `handleExploreInit`（engine.go:696） | 无请求字段 |
| 1821 | ExploreReq | 客户端→服务端 | `handleExploreStart`（engine.go:698） | `exploreId`:uint32、`isActivity`:bool |
| 1823 | ExploreQuickFinishReq | 客户端→服务端 | `handleExploreQuickFinish`（engine.go:700） | `exploreId`:uint32、`isActivity`:bool |
| 1825 | ExploreRewardReq | 客户端→服务端 | `handleExploreReward`（engine.go:702） | `exploreId`:uint32、`isActivity`:bool |
| 1827 | ExploreCancelReq | 客户端→服务端 | `handleExploreCancel`（engine.go:704） | `exploreId`:uint32、`isActivity`:bool |
| 1829 | ExploreCollectRewardReq | 客户端→服务端 | `handleExploreCollectReward`（engine.go:706） | `exploreId`:uint32、`isActivity`:bool |
| 1833 | IntervalStartReq | 客户端→服务端 | `handleIntervalStart`（engine.go:708） | 无请求字段 |
| 1835 | IntervalJoinReq | 客户端→服务端 | `handleIntervalJoin`（engine.go:710） | `friendId`:uint32、`intervalParam`:string（`编号:发现时间`） |
| 1837 | IntervalQuickReq | 客户端→服务端 | `handleIntervalQuick`（engine.go:712） | 无请求字段 |
| 1839 | IntervalRewardReq | 客户端→服务端 | `handleIntervalReward`（engine.go:714） | `friendId`:uint32、`intervalParam`:string |
| 1841 | FriendIntervalInitReq | 客户端→服务端 | `handleFriendIntervalInit`（engine.go:716） | 无请求字段 |
| 1843 | SelfIntervalInitReq | 客户端→服务端 | `handleSelfIntervalInit`（engine.go:718） | 无请求字段 |
| 1333 | DungeonViewReq | 客户端→服务端 | `handleDungeonView`（engine.go:488） | `dungeon_id`:uint32 |
| 1335 | DungeonEnterReq | 客户端→服务端 | `handleDungeonEnter`（world_dungeon.go:2576） | `dungeon_id`:uint32、`char1/2/3`:uint32、`Pos`/`Rot`:玩家当前开放世界坐标，仅在容器缺失该副本时作为回退 |
| 1337 | DungeonExitReq | 客户端→服务端 | `handleDungeonExit`（engine.go:492） | `isForceExit`:bool |
| 1339 | DungeonFinishReq | 客户端→服务端 | `handleDungeonFinish`（engine.go:494） | 无请求字段 |
| 1341 | CollectCoinReq | 客户端→服务端 | `handleCollectCoin`（engine.go:496） | `coinIndex`:uint32 |
| 1353 | DungeonSweepReq | 客户端→服务端 | `handleDungeonSweep`（engine.go:504） | `dungeon_id`:uint32 |
| 2575 | CollectMoonReq | 客户端→服务端 | `handleCollectMoon`（engine.go:836） | `moonId`:uint32 |
| 2577 | GetCollectMoonInfoReq | 客户端→服务端 | `handleGetCollectMoonInfo`（engine.go:838） | `sceneId`:uint32 |
| 2585 | BlessTreeReq | 客户端→服务端 | `handleBlessTree`（engine.go:840） | `defId`:uint32 |
| 2587 | BlessTreeUnlockReq | 客户端→服务端 | `handleBlessTreeUnlock`（engine.go:842） | `defId`:uint32、`treeId`:uint32 |
| 1742 | CollectingRsp | 服务端→客户端 | `handleCollecting`（world_dungeon.go:893） | `status`、`collections`、`items` |
| 1744 | CollectionRewardRsp | 服务端→客户端 | `handleCollectionReward`（world_dungeon.go:949） | `status`、`items`、`collectionRewardData`、`itemId` |
| 1998 | GetCollectItemIdsRsp | 服务端→客户端 | `handleGetCollectItemIds`（world_dungeon.go:978） | `status`、`itemIds` |
| 1746 | TreasureBoxOpenRsp | 服务端→客户端 | `handleTreasureBoxOpen`（world_dungeon.go:1057） | `status`、`items` 非空且每条带 `packType: PackType_TempStorageArea`、`nextRefreshTime`（Unix 毫秒字符串，已落盘）；本帧不入包 |
| 1748 | TreasureBoxPickupRsp | 服务端→客户端 | `handleTreasureBoxPickup`（world_dungeon.go:1126） | `status`、`items` 非货币条目带 `packType: PackType_TempPack`，货币不带；本帧真正入包 |
| 1750 | PickupRsp | 服务端→客户端 | `handlePickup`（world_dungeon.go:1100） | `status`、`items` |
| 1752 | GatherRsp | 服务端→客户端 | `handleGather`（world_dungeon.go:1159） | `status`、`index`、`items`、`itemLevel`、`groupGatherLimit`、`sceneGatherLimit` |
| 1452 | GamePlayRewardRsp | 服务端→客户端 | `handleGamePlayReward`（world_dungeon.go:1201） | `status`、`dynamicTreasureBoxInfo{boxId,index}` |
| 1852 | MonsterDeadRsp | 服务端→客户端 | `handleMonsterDead`（world_dungeon.go:1213） | `status`、`monsterIndex` |
| 1872 | SceneProcessListRsp | 服务端→客户端 | `handleSceneProcessList`（world_dungeon.go:1252） | `status`、`sceneProcessList` |
| 1820 | ExploreInitRsp | 服务端→客户端 | `handleExploreInit`（world_dungeon.go:1276） | `status`、`explore`、`activityExplore` |
| 1822 | ExploreRsp | 服务端→客户端 | `handleExploreStart`（world_dungeon.go:1313） | `status`、`isActivity`、`explore` |
| 1824 | ExploreQuickFinishRsp | 服务端→客户端 | `handleExploreQuickFinish`（world_dungeon.go:1356） | `status`、`isActivity`、`explore` |
| 1826 | ExploreRewardRsp | 服务端→客户端 | `handleExploreReward`（world_dungeon.go:1447） | `status`、`isActivity`、`exploreId`、`rewardItem`、`intervalId` |
| 1828 | ExploreCancelRsp | 服务端→客户端 | `handleExploreCancel`（world_dungeon.go:1470） | `status`、`isActivity`、`exploreId`、`explore` |
| 1830 | ExploreCollectRewardRsp | 服务端→客户端 | `handleExploreCollectReward`（world_dungeon.go:1525） | `status`、`rewardItem`、`explore` |
| 1832 | IntervalChangeNotice | 服务端→客户端 | `pushIntervalNotice`（world_dungeon.go:1772-1797） | `status`、`playerId`、`intervalId`、`finishTime`（Unix 毫秒） |
| 1834 | IntervalStartRsp | 服务端→客户端 | `handleIntervalStart`（world_dungeon.go:1887） | `status`、`exploreId`、`finishTime` |
| 1836 | IntervalJoinRsp | 服务端→客户端 | `handleIntervalJoin`（world_dungeon.go:2081） | `status`、`friendId`、`exploreId`、`finishTime` |
| 1838 | IntervalQuickRsp | 服务端→客户端 | `handleIntervalQuick`（world_dungeon.go:1969） | `status`、`exploreId`、`finishTime` |
| 1840 | IntervalRewardRsp | 服务端→客户端 | `handleIntervalReward`（world_dungeon.go:2203）/ `intervalFriendReward`（world_dungeon.go:2148） | `status`、`friendId`、`exploreId`、`rewards` |
| 1842 | FriendIntervalInitRsp | 服务端→客户端 | `handleFriendIntervalInit`（world_dungeon.go:2246） | `status`、`friendInfos`、`joinInfos` |
| 1844 | SelfIntervalInitRsp | 服务端→客户端 | `handleSelfIntervalInit`（world_dungeon.go:2290） | `status`、`intervalId`、`endTime`、`isStart`、`interval` |
| 1334 | DungeonViewRsp | 服务端→客户端 | `handleDungeonView`（world_dungeon.go:2991） | `status`、`dungeon_data`（含 `enterTimes`、`exitTimes`、`finishTimes`、`lastFinishTime`，见 `world_dungeon.go:2911`） |
| 1336 | DungeonEnterRsp | 服务端→客户端 | `handleDungeonEnter`（world_dungeon.go:2576） | `status`、`team`、`dungeon_data`（`pos`/`rot` 取副本编号对应的容器 `Born[0]`，见 `world_dungeon.go:2542-2550`）、`treasureBoxes`（按副本种子生成的 `{index,boxId,type,state?}` 列表，见 `world_interact.go:1691-1715`）、`gatherLimits`、`currentGatherGroupId` |
| 1338 | DungeonExitRsp | 服务端→客户端 | `handleDungeonExit`（world_dungeon.go:2472） | `status`、`scene_id` |
| 1340 | DungeonFinishRsp | 服务端→客户端 | `handleDungeonFinish`（world_dungeon.go:3143） | `status`、`scene_id`、`dungeon_data`（结算后 `finishTimes` 已递增）、`rewards`（模式2 为空，奖励归终局箱拾取） |
| 1354 | DungeonSweepRsp | 服务端→客户端 | `handleDungeonSweep`（world_dungeon.go:2548） | `status`、`rewards` |
| 1342 | CollectCoinRsp | 服务端→客户端 | `handleCollectCoin`（world_dungeon.go:2578） | `status`、`coinIndex`、`rewards` |
| 2576 | CollectMoonRsp | 服务端→客户端 | `handleCollectMoon`（world_dungeon.go:2621） | `status`、`moonId`、`rewards` |
| 2578 | GetCollectMoonInfoRsp | 服务端→客户端 | `handleGetCollectMoonInfo`（world_dungeon.go:2638） | `status`、`sceneId`、`collectedMoonIds` |
| 2586 | BlessTreeRsp | 服务端→客户端 | `handleBlessTree`（world_dungeon.go:2690） | `status`、`defId`、`tress{treeIds}` |
| 2588 | BlessTreeUnlockRsp | 服务端→客户端 | `handleBlessTreeUnlock`（world_dungeon.go:2781） | `status`、`defId`、`treeId`、`rewards` |
| 1400 | PackNotice | 服务端→客户端 | `consumeItemLocked`（world_dungeon.go:737-741） | `status`、`tempPackMaxSize`、`items` |

共 66 条 opcode，其中请求 32 条、回包 32 条、通知 2 条

### 3.2 `combat_world_ext.go` 协议表

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1301 | ChallengeFriendRankReq | 客户端→服务端 | `handleChallengeFriendRank`（engine.go:474） | 无请求字段 |
| 1321 | ChallengeStateUpdateReq | 客户端→服务端 | `handleChallengeStateUpdate`（engine.go:476） | `challenge_id`:uint32、`battle_state`:enum（Start=0、Finish=1、Reset=2、Fail=3、Close=4，零值 Start 在线上被省略）、`use_time`:uint32（毫秒，处理器把表中秒级阈值换算成毫秒后判星） |
| 1323 | RiddleStateUpdateReq | 客户端→服务端 | `handleRiddleStateUpdate`（engine.go:478） | `riddle_id`:uint32、`battle_state`:enum、`is_win`:bool |
| 1325 | FlagBattleStateUpdateReq | 客户端→服务端 | `handleFlagBattleStateUpdate`（engine.go:480） | `battle_id`:uint32、`battle_state`:enum、`mission_type`:enum |
| 1327 | BattleEncounterStateUpdateReq | 客户端→服务端 | `handleBattleEncounterStateUpdate`（engine.go:482） | `encounter_id`:uint32、`battleState`:enum |
| 1329 | BattleEncounterInfoReq | 客户端→服务端 | `handleBattleEncounterInfo`（engine.go:484） | `encounter_ids`:uint32[] |
| 1331 | DungeonRepeatEnterReq | 客户端→服务端 | `handleDungeonRepeatEnter`（combat_world_ext.go:906） | `char1/2/3`:uint32、`dungeon_id`:uint32；客户端不填 `Pos`/`Rot`，出生点同样按副本编号取容器 `Born[0]` |
| 1343 | DungeonTaskFinishRewardReq | 客户端→服务端 | `handleDungeonTaskFinishReward`（engine.go:498） | `dungeon_id`:uint32 |
| 1345 | DungeonStarRewardReq | 客户端→服务端 | `handleDungeonStarReward`（engine.go:500） | `dungeon_id`:uint32 |
| 1347 | DungeonOperateReq | 客户端→服务端 | `handleDungeonOperate`（engine.go:502） | `operateType`:enum（START/END）、`bonusType`:enum |
| 1407 | TempPackItemDropReq | 客户端→服务端 | `handleTempPackSimple`（engine.go:536，回包 1408） | `index`:uint32 |
| 1409 | TempPackItemStoreReq | 客户端→服务端 | `handleTempPackSimple`（engine.go:538，回包 1410） | 无请求字段 |
| 1411 | TempPackSortReq | 客户端→服务端 | `handleTempPackSimple`（engine.go:540，回包 1412） | 无请求字段 |
| 1413 | TempPackWearEquipReq | 客户端→服务端 | `handleTempPackSimple`（engine.go:542，回包 1414） | `index`:uint32、`charId`:uint32 |
| 1701 | WeaponInscriptionInlaidReq | 客户端→服务端 | `handleWeaponInscriptionInlaid`（engine.go:650） | `weaponInstanceId`:uint32、`inscriptionId`:uint32 |
| 1703 | WeaponInscriptionRemoveReq | 客户端→服务端 | `handleWeaponInscriptionRemove`（engine.go:652） | `weaponInstanceId`:uint32 |
| 1951 | CollectVoiceRegionReq | 客户端→服务端 | `handleCollectVoiceRegion`（engine.go:752） | `voiceId`:uint32 |
| 1953 | CharacterDeadReq | 客户端→服务端 | `handleCharacterDead`（engine.go:754） | `character_id`:uint32 |
| 1955 | CharacterGatherWeaponUpdateReq | 客户端→服务端 | `handleCharacterGatherWeaponUpdate`（engine.go:756） | `character_id`:uint32、`weapon_id`:uint32 |
| 1957 | EquipDisassembleReq | 客户端→服务端 | `handleEquipDisassemble`（engine.go:758） | `weaponIds`:uint32[]、`armorIds`:uint32[] |
| 2213 | CharacterReviveReq | 客户端→服务端 | `handleCharacterRevive`（engine.go:810） | `character_id`:uint32 |
| 2315 | TransmitSceneReq | 客户端→服务端 | `handleTransmitScene`（engine.go:822） | `friend_id`:uint32 |
| 2511 | SceneTransmitReq | 客户端→服务端 | `handleSceneTransmit`（engine.go:830） | `player_id`:uint32 |
| 4521 | TreasureDigReq | 客户端→服务端 | `handleTreasureDig`（engine.go:930） | `treasure_id`:uint32 |
| 4523 | TreasureIllustrationInfoReq | 客户端→服务端 | `handleTreasureIllustrationInfo`（engine.go:932） | 无请求字段 |
| 4525 | TreasureIllustrationRewardReq | 客户端→服务端 | `handleTreasureIllustrationReward`（engine.go:934） | `archaeology_type`:enum、`id`:uint32 |
| 4527 | GetTreasureAchieveRewardReq | 客户端→服务端 | `handleGetTreasureAchieveReward`（engine.go:936） | `achieve_id`:uint32、`archaeology_type`:enum |
| 1302 | ChallengeFriendRankRsp | 服务端→客户端 | `handleChallengeFriendRank`（combat_world_ext.go:533） | `status`、`rankInfo[]{playerInfo,challenge{player_id,challenge_infos}}`（只含有成绩的好友）、`selfChallenge{player_id,challenge_infos}` |
| 1322 | ChallengeStateUpdateRsp | 服务端→客户端 | `handleChallengeStateUpdate`（combat_world_ext.go:621） | `challenge_data{challengeId,useTime,state,star}`、`dynamicTreasureBoxBaseInfo`；Fail/Reset 只回 `state=Finish` 与零用时 |
| 1324 | RiddleStateUpdateRsp | 服务端→客户端 | `handleRiddleStateUpdate`（combat_world_ext.go:523） | `riddle_data{riddleId,isWin,state}`、`dynamicTreasureBoxBaseInfo` |
| 1326 | FlagBattleStateUpdateRsp | 服务端→客户端 | `handleFlagBattleStateUpdate`（combat_world_ext.go:592） | `battle_data{battleId,finishTimes,state,type}`、`dynamicTreasureBoxBaseInfo` |
| 1328 | BattleEncounterStateUpdateRsp | 服务端→客户端 | `handleBattleEncounterStateUpdate`（combat_world_ext.go:639） | `encounter{battleId,state}`、`dynamicTreasureBoxBaseInfo` |
| 1330 | BattleEncounterInfoRsp | 服务端→客户端 | `handleBattleEncounterInfo`（combat_world_ext.go:659） | `encounters` |
| 1332 | DungeonRepeatEnterRsp | 服务端→客户端 | `handleDungeonRepeatEnter`（combat_world_ext.go:684） | `status`、`team`、`dungeon_data`、`treasureBoxes`、`gatherLimits`、`currentGatherGroupId` |
| 1344 | DungeonTaskFinishRewardRsp | 服务端→客户端 | `handleDungeonTaskFinishReward`（combat_world_ext.go:712） | `status`、`rewards` |
| 1346 | DungeonStarRewardRsp | 服务端→客户端 | `handleDungeonStarReward`（combat_world_ext.go:736） | `status`、`rewards` |
| 1348 | DungeonOperateRsp | 服务端→客户端 | `handleDungeonOperate`（combat_world_ext.go:775） | `status`、`consumeTime`（整数秒）、`star` |
| 1408 | TempPackItemDropRsp | 服务端→客户端 | `handleTempPackSimple`（combat_world_ext.go:783） | `status` |
| 1410 | TempPackItemStoreRsp | 服务端→客户端 | `handleTempPackSimple`（combat_world_ext.go:783） | `status` |
| 1412 | TempPackSortRsp | 服务端→客户端 | `handleTempPackSimple`（combat_world_ext.go:783） | `status` |
| 1414 | TempPackWearEquipRsp | 服务端→客户端 | `handleTempPackSimple`（combat_world_ext.go:783） | `status` |
| 1702 | WeaponInscriptionInlaidRsp | 服务端→客户端 | `handleWeaponInscriptionInlaid`（combat_world_ext.go:846） | `status`、`weaponInstances`、`inscriptions`、`items` |
| 1704 | WeaponInscriptionRemoveRsp | 服务端→客户端 | `handleWeaponInscriptionRemove`（combat_world_ext.go:866） | `status`、`weaponInstanceId` |
| 1952 | CollectVoiceRegionRsp | 服务端→客户端 | `handleCollectVoiceRegion`（combat_world_ext.go:901） | `status`、`voiceId`（互斥窗口内省略） |
| 1954 | CharacterDeadRsp | 服务端→客户端 | `handleCharacterDead`（combat_world_ext.go:905） | `status` |
| 1956 | CharacterGatherWeaponUpdateRsp | 服务端→客户端 | `handleCharacterGatherWeaponUpdate`（combat_world_ext.go:922） | `status` |
| 1958 | EquipDisassembleRsp | 服务端→客户端 | `handleEquipDisassemble`（combat_world_ext.go:1339） | `status`、`items`、`character`、`weaponIds`、`armorIds` |
| 2214 | CharacterReviveRsp | 服务端→客户端 | `handleCharacterRevive`（combat_world_ext.go:1349） | `status` |
| 2316 | TransmitSceneRsp | 服务端→客户端 | `handleTransmitScene`（combat_world_ext.go:1365） | `status`、`scene_id`、`channel_id` |
| 2512 | SceneTransmitRsp | 服务端→客户端 | `handleSceneTransmit`（combat_world_ext.go:1386） | `status`、`scene_id`、`channel_id`、`channel_label` |
| 4522 | TreasureDigRsp | 服务端→客户端 | `handleTreasureDig`（combat_world_ext.go:1454） | `status`、`treasure_id`、`rewards`、`success` |
| 4524 | TreasureIllustrationInfoRsp | 服务端→客户端 | `handleTreasureIllustrationInfo`（combat_world_ext.go:1470） | `status`、`treasure_reward` |
| 4526 | TreasureIllustrationRewardRsp | 服务端→客户端 | `handleTreasureIllustrationReward`（combat_world_ext.go:1503） | `status`、`id`、`rewards`、`archaeology_type` |
| 4528 | GetTreasureAchieveRewardRsp | 服务端→客户端 | `handleGetTreasureAchieveReward`（combat_world_ext.go:1529） | `status`、`items`、`rewarded_achieve_ids` |

共 54 条 opcode，请求与回包各 27 条

### 3.3 `abyss_bossrush.go` 协议表

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 2111 | AbyssInfoReq | 客户端→服务端 | `handleAbyssInfo`（engine.go:786） | 无请求字段 |
| 2113 | AbyssQuestRewardReq | 客户端→服务端 | `handleAbyssQuestReward`（engine.go:788） | `seasonId`:uint32、`conditionId`:uint32 |
| 2115 | AbyssTeamUpdateReq | 客户端→服务端 | `handleAbyssTeamUpdate`（engine.go:790） | `abyssTeam`:message、`dungeonId`:uint32、`teamIndex`:uint32、`bonus_type`:enum |
| 2117 | AbyssTeamSwitchReq | 客户端→服务端 | `handleAbyssTeamSwitch`（engine.go:792） | `bonus_type`:enum |
| 2119 | AbyssFriendRankReq | 客户端→服务端 | `handleAbyssFriendRank`（engine.go:794） | `seasonId`:uint32 |
| 2661 | AbyssAllServerRankReq | 客户端→服务端 | `handleAbyssAllServerRank`（engine.go:868） | `seasonId`:uint32、`bonus_type`:enum |
| 2701 | BossRushInfoReq | 客户端→服务端 | `handleBossRushInfo`（engine.go:884） | `season_id`:uint32 |
| 2703 | BossRushStartChallengeReq | 客户端→服务端 | `handleBossRushStartChallenge`（engine.go:886） | `season_id`:uint32、`stage_index`:int32 |
| 2705 | BossRushEnterStageReq | 客户端→服务端 | `handleBossRushEnterStage`（engine.go:888） | `season_id`:uint32、`characters`:uint32[] |
| 2707 | BossRushStartBattleReq | 客户端→服务端 | `handleBossRushStartBattle`（engine.go:890） | `season_id`:uint32 |
| 2709 | BossRushLeaveStageReq | 客户端→服务端 | `handleBossRushLeaveStage`（engine.go:892） | `season_id`:uint32、`total_damage_hp`:uint64、`win`:bool、`battle_info`:message |
| 2711 | BossRushFriendRankReq | 客户端→服务端 | `handleBossRushFriendRank`（engine.go:894） | `season_id`:uint32 |
| 2713 | BossRushFriendDetailReq | 客户端→服务端 | `handleBossRushFriendDetail`（engine.go:896） | `player_id`:uint32 |
| 2715 | BossRushTerminateChallengeReq | 客户端→服务端 | `handleBossRushTerminateChallenge`（engine.go:898） | `season_id`:uint32 |
| 2717 | BossRushQuestRewardReq | 客户端→服务端 | `handleBossRushQuestReward`（engine.go:900） | `season_id`:uint32、`achieve_id`:uint32 |
| 2112 | AbyssInfoRsp | 服务端→客户端 | `handleAbyssInfo`（abyss_bossrush.go:471） | `status`、`inProgressSeasonId`、`abyssInfo{playerId,seasonInfo}` |
| 2114 | AbyssQuestRewardRsp | 服务端→客户端 | `handleAbyssQuestReward`（abyss_bossrush.go:505） | `status`、`rewards` |
| 2116 | AbyssTeamUpdateRsp | 服务端→客户端 | `handleAbyssTeamUpdate`（abyss_bossrush.go:530） | `status` |
| 2118 | AbyssTeamSwitchRsp | 服务端→客户端 | `handleAbyssTeamSwitch`（abyss_bossrush.go:544） | `status`、`team` |
| 2120 | AbyssFriendRankRsp | 服务端→客户端 | `handleAbyssFriendRank`（abyss_bossrush.go:551） | `status`、`rankList`（空列表） |
| 2662 | AbyssAllServerRankRsp | 服务端→客户端 | `handleAbyssAllServerRank`（abyss_bossrush.go:558） | `status`、`rankList`（空列表） |
| 2702 | BossRushInfoRsp | 服务端→客户端 | `handleBossRushInfo`（abyss_bossrush.go:598） | `status`、`info{season_id,best_total_score,total_rank_ratio,current_stage_index,stage_infos,start_time,end_time,show_rank_time,challenge_end_time,used_characters}`，时间字段为 10 位 Unix 秒 |
| 2704 | BossRushStartChallengeRsp | 服务端→客户端 | `handleBossRushStartChallenge`（abyss_bossrush.go:633） | `status`、`season_id`、`stage_info` |
| 2706 | BossRushEnterStageRsp | 服务端→客户端 | `handleBossRushEnterStage`（abyss_bossrush.go:690） | `status`、`season_id`、`battle_info{stage_index,trigger_id,monsters}` |
| 2708 | BossRushStartBattleRsp | 服务端→客户端 | `handleBossRushStartBattle`（abyss_bossrush.go:712） | `status`、`season_id`、`stage_index`、`battle_start_time`（10 位 Unix 秒） |
| 2710 | BossRushLeaveStageRsp | 服务端→客户端 | `handleBossRushLeaveStage`（abyss_bossrush.go:767） | `status`、`stage_best_score`、`best_total_score`、`total_rank_ratio` |
| 2712 | BossRushFriendRankRsp | 服务端→客户端 | `handleBossRushFriendRank`（abyss_bossrush.go:778） | `status`、`season_id`、`rank_info`（空列表） |
| 2714 | BossRushFriendDetailRsp | 服务端→客户端 | `handleBossRushFriendDetail`（abyss_bossrush.go:788） | `status`、`player_id`、`details`（空列表） |
| 2716 | BossRushTerminateChallengeRsp | 服务端→客户端 | `handleBossRushTerminateChallenge`（abyss_bossrush.go:798） | `status`、`season_id` |
| 2718 | BossRushQuestRewardRsp | 服务端→客户端 | `handleBossRushQuestReward`（abyss_bossrush.go:828） | `status`、`season_id`、`achieve_id`、`rewards` |

共 30 条 opcode，请求与回包各 15 条；三块合计 150 条 opcode

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Gather.Gather` | 行 ID；按 `GatherGroupInfo.Reward` 匹配请求 Reward | `gatherTypeByReward` 读 `NewGatherType` 回填 1752 的工具类型（`internal/game/world_dungeon.go:78-106`）；`gatherTypesFromConfig` 生成采集上限列表（`internal/game/world_dungeon.go:131-157`） | 表、行、字段缺失或类型非法时返回传入 fallback `2`（`internal/game/world_dungeon.go:1158`）；工具类型列表为空时 `buildGatherLimits` 返回空列表（`internal/game/world_dungeon.go:195-221`） |
| `Gather.GatherRule` | 行 ID；由 `Scene.Scene.GatherRuleID` 指向或取默认行 | `gatherRuleForScene` 与 `dungeonGatherLimits` 提供配额字段（`internal/game/world_dungeon.go:164-188`、`internal/game/world_dungeon.go:2383-2390`） | 场景规则、场景表或默认行逐级缺失时返回 nil（`internal/game/world_dungeon.go:187`），对应配额值为 0（`internal/game/world_dungeon.go:204-211`） |
| `Scene.GatherNumber` | `sceneId` | 场景采集配额的次级来源（`internal/game/world_dungeon.go:179-183`） | 行缺失时继续退回 `Gather.GatherRule` 默认行 |
| `Scene.Scene` | `sceneId` | 取 `GatherRuleID`（`internal/game/world_dungeon.go:168-177`） | 表或行缺失时跳过该级查找 |
| `Reward.RewardPool` | 池 ID，经 `e.tables.PoolRewards` 展开 | 奖励池展开，`configPoolRewards` 与宝箱池校验共用（`internal/game/world_dungeon.go:274-285`、`internal/game/world_dungeon.go:1001-1025`） | 池为空时返回 nil，调用方回 `StatusCode_OK` 与空 `items`（`internal/game/world_dungeon.go:280-283`、`internal/game/world_dungeon.go:1033-1035`） |
| `TreasureBoxes`（`e.tables.TreasureBoxes`） | 宝箱配置 ID | 按地点与箱型先经种子或动态映射反查配置编号（`internal/game/world_dungeon.go:1241-1273`），未命中时按请求索引直查 `RewardPoolID`（`internal/game/world_dungeon.go:1150-1171`） | 种子编号无可发奖励池时回退静态表中编号最小且奖励池非空的宝箱（`internal/game/world_dungeon.go:1186-1204`）；无可发池时回包保持空 `items` |
| `CollectionItem.CollectionItem` | 条目 ID 或 `Item.RelateID`；按 `NewCollectionType` 取分类 | `collectionTypeOfItem` 判定月影点 type 10，并要求编号段为 1100 或 1105（`internal/game/world_dungeon.go:785-816`、`internal/game/world_dungeon.go:444-455`） | 表/行缺失或不在两段内时返回 `ok=false`，月影点兜底不成立 |
| `CollectionItem.CollectionItemBook/File/Data/Item/Portal/Tape`、`CollectItemPhotoItem` | 收集物 ID | `collectionConfigReward` 逐个查找 `RewardID`（`internal/game/world_dungeon.go:323-346`） | 所有子表未命中或 `RewardID` 非正时返回 nil，不发奖 |
| `MoonStone.StoneUnlockData` | `StoneUnlockDataGroupInfo.BoxID` | `moonConfigReward` 按 `ItemID`/`ItemCount` 生成月石奖励（`internal/game/world_dungeon.go:390-427`） | 无奖励行时：命中 1100 或 1105 段的已配置月影点发 `gamedata.MoonShardItemID` 一件；否则 2576 回 `StatusCode_CFG_NOT_FOUND` 且不落库（`internal/game/world_dungeon.go:2624-2633`） |
| `Dungeon.Dungeon` | `dungeon_id` | `RewardID` 用于结算/任务/星级奖励（`internal/game/world_dungeon.go:309-316`）；`SceneID` 用于采集规则（`internal/game/world_dungeon.go:2438-2448`）；`StarTimer1/2/3` 用于 1348 星级（`internal/game/combat_world_ext.go:284-297`）；`DungeonID` 指向前置关（如 130602 的 `DungeonID=130601`），前置关的 `DungeonData.finishTimes` 大于零即解锁该后继副本 | `RewardID` 缺失返回 nil 与空奖励；`SceneID` 缺失时 `sceneID=0` 并走内置默认规则；星级配置缺失或顺序异常回退三星 |
| `Explore.ExploreArea` / `Explore.ExploreActivity` | `exploreId` | `NeedTime`（秒）推导派遣结束时间（`internal/game/world_dungeon.go:516-541`）；`ExploreAreaItem.RewarItemID` 或 `SpecialRewardItemID` 提供奖励（`internal/game/world_dungeon.go:353-389`、`internal/game/world_dungeon.go:447-462`） | 表/行/字段缺失时 `NeedTime` 用 `defaultExploreNeedTimeSec = 1800` 秒；奖励返回 nil |
| `Explore.ExploreInterval` | 间隙 ID | `Time`/`RetentionTime`/`NeedItemID`/`QuickNeedItem`/`QuickNeedItemCount`/`MemberCount`（`internal/game/world_dungeon.go:1606-1648`） | 表缺失、无有效行或 `TimeSec<=0` 时 `intervalConfigs` 返回空列表，派遣结算不发现新间隙（`internal/game/world_dungeon.go:1431-1436`） |
| `GlobalConfig`（`GlobalInt`） | 键 `Explore_InterVal_ReduceTime`，值按分钟解释 | 好友加入间隙时缩短房主 `FinishTime`（`internal/game/world_dungeon.go:1557`、`internal/game/world_dungeon.go:2020-2023`、`internal/game/world_dungeon.go:2070-2076`） | 取不到时按 0 处理，不缩短结束时间 |
| `Challenge.Challenge` | `challenge_id` | `StarTimer1/2/3`（秒）换算为毫秒后计算 1322 星级（`internal/game/combat_world_ext.go:284-297`、`internal/game/combat_world_ext.go:353-358`） | 阈值缺失、非正或顺序异常时回退三星（`internal/game/combat_world_ext.go:304-316`） |
| `Riddle.Riddle` | `riddle_id` | 首通用 `RewardPoolID`、重复用 `RepeatRewardPoolID`（`internal/game/combat_world_ext.go:38-49`） | 字段缺失时记日志并返回 nil，不发奖 |
| `Inscription.Inscription` | `itemDetailInscriptionID` 解析后的配置主键 | `InscriptionGroupInfo.Level` 生成可用等级列表（`internal/game/combat_world_ext.go:284-315`） | 表/行/等级列表缺失时等级列表为空，`inscriptionLevel` 保留已存等级或回退 1（`internal/game/combat_world_ext.go:322-342`） |
| `Weapon.Weapon` / `Weapon.WeaponProperty` / `Weapon.WeaponDisassemble` | `WeaponID` → `WeaponPropertyID` → `WeaponPropertyGroupInfo` 按 `MinLevel`/`MaxLevel` 命中 `DisassembleID` | 武器分解奖励链（`internal/game/combat_world_ext.go:984-1042`） | 任一环缺失返回 nil，记日志且本次分解不发奖励（`internal/game/combat_world_ext.go:985-1041`） |
| `Armor.Armor` / `Armor.ArmorProperty` / `Armor.ArmorDisassemble` | `ArmorID` → `ArmorPropertyID` → `ArmorPropertyGroupInfo` 按等级命中 `DisassembleID` | 护甲/模组分解奖励链（`internal/game/combat_world_ext.go:1049-1106`） | 任一环缺失返回 nil 并记日志 |
| `Treasure.Treasure` | `treasure_id` | `treasureIDConfigured` 校验考古道具（`internal/game/combat_world_ext.go:1399-1414`） | 未配置时 4521 回失败状态；`TreasureDigs` 不登记 |
| `ArchaeologyAchieve.ArchaeologyAchieve` | `AchieveID`；`Items.RewardID` | 考古成就奖励池（`internal/game/combat_world_ext.go:56-82`、`internal/game/combat_world_ext.go:1420-1426`） | 表/行/字段缺失时返回 nil，4528 回空 `items` |
| `Abyss.AbyssSeason` | `ID`；`StartTime`/`EndTime`、`SeasonAchieve` | 深渊赛季判定与成就分组映射（`internal/game/abyss_bossrush.go:227-240`、`internal/game/abyss_bossrush.go:422-438`） | 表/行/时间解析失败时走内置 2026 区间；超出全部区间回 `9000001`（`internal/game/abyss_bossrush.go:383-415`） |
| `Abyss.SeasonAchieve` | 分组行 ID；`SeasonAchieveGroupInfo` 按 `AchieveID` 取 `RewardID` | 2113 任务奖励池（`internal/game/abyss_bossrush.go:249-271`） | 查不到池时回退固定 `GrantItem(pid, 102, 100)`（`internal/game/abyss_bossrush.go:500-503`） |
| `BossRush.BossRushSeason` | `ID`；`StartTime`/`EndTime`/`ShowRankTime`/`BattleTime` | 当前赛季与 2702 时间字段（`internal/game/abyss_bossrush.go:294-311`、`internal/game/abyss_bossrush.go:589-597`） | 表或时间解析失败时 `bossRushCurrentSeason` 返回零值，调用方用请求赛季号兜底（`internal/game/abyss_bossrush.go:572-576`） |
| `BossRush.BossRushStage` | `ID`（赛季）；`BossRushStageGroupInfo.DungeonID`/`BeginDay`/`MaxHP` | 阶段列表与入关怪物（`internal/game/abyss_bossrush.go:316-339`、`internal/game/abyss_bossrush.go:677-689`） | 表缺失或阶段列表为空时不生成怪物，2706 回空 `monsters` |
| `BossRush.BossRushAchieve` | 赛季 ID；`BossRushAchieveGroupInfo` 按 `AchieveID` 取 `RewardID` | 2717 任务奖励池（`internal/game/abyss_bossrush.go:278-287`） | 查不到池时回退固定 `GrantItem(pid, 102, 100)`（`internal/game/abyss_bossrush.go:822-826`） |

## 5. 关键调用链与状态机

### 5.1 副本进入、计时与结算

`1335 DungeonEnterReq` 读取 `char1/2/3` 与定点落点，落点先交给 `dungeonSpawnPoint` 按副本编号取容器 `Born[0]`（`internal/game/world_dungeon.go:2542-2550`、`internal/game/world_dungeon.go:2590-2594`），再在 `invMu` 内写 `ActiveDungeonID`、`ReturnSceneID`、`ReturnChannelID` 并把 `DungeonEnterCounts[did]` 加一（`internal/game/world_dungeon.go:2603-2611`）；随后按 `Dungeon.Dungeon.SceneID` 生成 `gatherLimits` 并回 1336，`dungeon_data` 由 `buildDungeonDataProto` 从持久化状态组装（`internal/game/world_dungeon.go:2613-2635`、`internal/game/world_dungeon.go:2911`）。`1331` 重复进入不携带落点，同样按副本配置取出生点（`internal/game/combat_world_ext.go:906-937`）。`1339` 与 `1353` 分别用 `dungeon-finish:<did>:<enterTimes>` 与 `dungeon-sweep:<activeID>:<enterTimes>` 登记一次性账本并递增通关次数（`internal/game/world_dungeon.go:3129-3262`）；其中 `1353` 随后清空 `ActiveDungeonID`，而 `1339` 普通结算保留 `ActiveDungeonID` 且不推 1016，玩家在副本内完成 1745/1747 终局箱后由 `1337` 退出清当前副本并回大世界下发含通关进度的快照（`internal/game/world_dungeon.go:3090-3208`、`internal/game/world_interact.go:1790`）。`1347` 的 START/END 只影响 1348 的 `consumeTime`/`star`，不直接触发发奖（`internal/game/combat_world_ext.go:742-780`）

```mermaid
graph TD
    dungeon_enter[1335 DungeonEnterReq 写 ActiveDungeonID 与进入次数] --> dungeon_timer[1347 DungeonOperateReq START/END]
    dungeon_timer --> dungeon_operate_rsp[1348 DungeonOperateRsp consumeTime 与 star]
    dungeon_enter --> dungeon_finish[1339 DungeonFinishReq 或 1353 DungeonSweepReq]
    dungeon_finish --> dungeon_ledger[claimMarkedLocked 按副本实例与轮次去重]
    dungeon_ledger --> dungeon_reward[1340 或 1354 回包与 Dungeon.RewardID 奖励]
```

### 5.2 宝箱开启、拾取与怪物掉落（1745/1747/1749）

| 请求 | 防重键 | 奖励池定位 | 回包 |
| --- | --- | --- | --- |
| 1745 `TreasureBoxOpenReq` | 场景请求用 `boxDedupKey("open", sceneID, ...)`，`loc_type=DUNGEON` 时改用 `dungeonBoxDedupKey("open", dungeonID, enterCount, ...)` 按副本实例入键；带消耗副本在登记前做余额预判 | `treasureBoxConfigRewardsFor(pid, sceneID, req, "treasureBoxIndex", "TreasureBoxOpen")` 按地点与箱型经种子、动态映射或 WorldLevelPool 链定位奖励池，抽定后经 `stageTreasureRewards` 按开箱防重键暂存（含装备实例号），真实池缺失时走预览推导自建池（`internal/game/world_dungeon.go:395`、`internal/game/world_dungeon.go:1527`、`internal/game/world_dungeon.go:625`） | 1746 `status`、非空 `items`（`packType: PackType_TempStorageArea`，不入包；装备条目逐实例携带 `instanceId`）、`nextRefreshTime = now+24h` 的 Unix 毫秒；副本开箱额外写实例账本，模式2/3 在首次开箱时整轮扣一次（`internal/game/world_dungeon.go:461`、`internal/game/world_dungeon.go:1614`） |
| 1747 `TreasureBoxPickupReq` | 先校验已开状态（场景键或副本实例键）再经 `claimTreasurePickupOnce` 登记，`pickIndex` 不入键；副本拾取只登记实例键以便重进刷新 | 按同一开箱防重键读取暂存批并经 `grantStagedTreasureRewards` 入袋，装备实例按暂存实例号入装备袋并只累加背包计数，普通奖励走 `GrantItem`，真实入包只发生一次；旧档无暂存批时当场补抽一批（`internal/game/world_dungeon.go:500`、`internal/game/world_dungeon.go:1718`） | 1748 `status`、`items`（非货币带 `PackType_TempPack` 与递增 `tempPackIndex`，货币不带）仅供弹窗，装备实例号与 1746 暂存批一致 |
| 1749 `PickupReq` | `"drop:"+sceneID+":"+dropItemIndex+":"+pickIndex`（`internal/game/world_dungeon.go:1101-1104`） | `treasureBoxConfigRewards(req, "dropItemIndex", "Pickup")`（`internal/game/world_dungeon.go:1116`） | 1750 `status`、`items`（`internal/game/world_dungeon.go:1117-1120`） |

1745 与 1749 经 `claimOnce` 在 `ClaimedBoxes` 登记，重复请求回 `StatusCode_REPEAT_GET_REWARD` 且不再发奖（`internal/game/world_dungeon.go:688-706`）；防重键包含 `sceneID` 后旧无场景编号记录不再命中，老玩家可能对同一箱再领一次；1747 的拾取账本负责唯一入包，1746 只把奖励放进暂存区不发货；两条链路合起来让同一箱只发一次。1745 开箱成功后写 `WorldExtState.SceneOpenedBoxes[sceneID:index]` 与 `SceneBoxRefreshTimes[sceneID:index]`，1016 只按场景账本回显 Open 与持久化的毫秒 `nextRefreshTime`，`TreasureRewards` 保留给图鉴/4524（`combat_world_ext.go:221-243`、`world_interact.go:1580-1605`）；副本内开箱同时写实例键 `dungeon:<副本ID>:<进入轮次>:<索引>`，1332/1336 的 `treasureBoxes` 按当前轮次回显已开状态，重新进入同副本即刷新（`internal/game/combat_world_ext.go:284-300`、`internal/game/world_interact.go:1691-1715`）

1746 装备条目缺 `instanceId` 时客户端会丢弃该条目且不弹领奖窗、不发 1747，玩家再点箱子便命中开箱防重键回 `StatusCode_REPEAT_GET_REWARD`；协议中 `ArmorInstance` 与 `WeaponInstance` 都以 `instanceId` 为实例键，开箱必须先分配实例号再回包。现实现在 1745 抽定时为武器/护甲/映象预分配实例号并按开箱防重键暂存整批奖励（`StagedBoxRewards`），1746 逐实例回网，1747 按同一批实例入装备袋且背包计数与之对应，弹窗消失后关箱重开走防重而非重发；旧实现开箱与拾取各抽一次，拾取奖励与 1746 展示不一致的问题随之消除（`internal/game/world_dungeon.go:395`、`internal/game/world_dungeon.go:500`）

旧档迁移在同一趟读取里完成：`SceneBoxRefreshTimes` 中小于 `exploreMilliThreshold` 的秒级值按毫秒乘 1000，同时按 `scene:index` 补登记 `pick:<scene>:<index>`，因为这类箱子在旧流程开箱时已发货；毫秒级新箱不补登记。`ClaimedBoxes` 中带箱型、地点与 `pickIndex` 的旧六段拾取键也会兜底迁移为箱子粒度键，不删除旧键，重复读取保持幂等（`combat_world_ext.go:188-199`、`combat_world_ext.go:238-248`、`world_dungeon.go:625-640`、`world_dungeon.go:683-697`）

### 5.2.1 真实奖励池与预览推导自建池的边界

真实池按下列链路发放，缺失时才进入预览推导自建池；自建池无官服发奖抓包证实，运行时日志以 preview-derived 标记来源

| 类别 | 池来源 | 确凿性 |
| --- | --- | --- |
| 大世界场景箱 | boxId→RelateID(组长)→WorldLevelPool 基号(字符串构造)→世界等级组→RewardPool 两级池抽取 | 实锤（抓包三连落位） |
| 谜题箱(Type3) | RelateID=self 直查 RewardPool/RewardItemPool | 实锤 |
| 副本结算/星级/任务/扫荡 | Dungeon.RewardID 经 WorldLevelPool 恒等行抽取 | 实锤（结算）；星级任务复用为约定 |
| mt7 资源本静态箱 | RIP[副本ID] 单件池（36 行存在时）优先，其次场景 WorldLevelPool 链 | 实锤（前者）/推断（后者） |
| 预览推导自建池 | ShowRewardID→ManualShowReward 预览行（货币行必出 ShowNum，非货币条目从候选里随机抽 2~4 件，NeedItems 未持有用 ShowItemID 占位，`internal/gamedata/previewdata.go:219`）；无预览行时按类别通用近似池 | 未证·自建近似 |

体力消耗按 NewConsumptionMode 分流：模式1 进本时扣；模式2 开终局/副本箱首次开箱时整轮扣一次（进本只做余额门禁）；模式3 开指定 RewardType 箱时扣一次；模式4 通关结算成功时扣；扫荡同额直扣；数量取 Dungeon.ItemID/ItemNum 且经 ConsumeItem 推 1400；不足回 StatusCode_ITEM_NOT_ENOUGH。模式2 的官方确切扣点（1745/2760 分发/1747）无抓包样本，本实现取首次开箱。模式2 副本全表均无 `RewardID`（如 130601），1339 结算不发奖、回包 `rewards` 为空，奖励全部归终局箱在 1745/1747 发放，避免同一预览池在结算与开箱重复发放（`internal/game/world_dungeon.go:3195-3208`）。

2760 终局分发箱本身不在本轮实现：服务端仍不发送 DungeonOpenFinalBoxNotice，但结算后已留置玩家在副本内，终局静态箱在 1339 后经 1745/1747 开启；客户端 Dispense 不清表且离开会重发，下发 2760 仍需先做实例级防重，另行立项。

### 5.3 间隙探索状态机

1825 结算派遣后，如果当前间隙为空，`discoverIntervalLocked` 按 `IntervalDone % len(configs)` 选一条 `Explore.ExploreInterval` 配置，写入 `IntervalID`、`SourceExploreID`、`CreateTime`、`ExpireTime`，并推 1832（`internal/game/world_dungeon.go:1415-1445`、`internal/game/world_dungeon.go:1708-1726`）

```mermaid
graph TD
    interval_none[无间隙 IntervalID=0] --> interval_found[已发现 IsStart=false ExpireTime]
    interval_found --> interval_running[1833 IntervalStartReq 进行 IsStart=true FinishTime]
    interval_running --> interval_quick[1837 IntervalQuickReq IsQuickFinish=true]
    interval_running --> interval_join[1835 IntervalJoinReq 追加 Members 并缩短 FinishTime]
    interval_quick --> interval_claim[1839 IntervalRewardReq]
    interval_running --> interval_claim
    interval_claim --> interval_closed[clearIntervalLocked 写入 IntervalClosed 并递增 IntervalDone]
```

`intervalExpired` 只对未开始的间隙按 `ExpireTime` 判过期，进行中的间隙按 `FinishTime` 判定（`internal/game/world_dungeon.go:1684-1689`）。1839 由 `friendId` 区分房主与好友领奖：房主领奖后清当前间隙并推 1832，好友领奖只把 `Members` 中对应玩家的 `IsReward` 置位（`internal/game/world_dungeon.go:2095-2210`）。1835 加入前校验好友关系、进行状态、结束时间、`intervalParam` 中的间隙编号与发现时间、重复加入及 `MemberCount` 上限（`internal/game/world_dungeon.go:2034-2063`）

### 5.4 月影点领取与解谜进度

月影点领取链：`2575 CollectMoonReq` → `handleCollectMoon` 校验 `moonId` 与 `CollectedMoons` → `moonConfigReward` 读 `MoonStone.StoneUnlockData`；编号段为 1100 或 1105 且 `collectionTypeOfItem(mid) == 10` 时走 `isSnowGlobeMoonSpot` 兜底发 `gamedata.MoonShardItemID` 一件（`internal/game/world_dungeon.go:2602-2643`、`internal/game/world_dungeon.go:442-455`）。领取状态写入 `world/state_json` 的 `CollectedMoons`，2577 按编号升序遍历出 `collectedMoonIds`（`internal/game/world_dungeon.go:2628-2643`）

解谜进度链：`1323 RiddleStateUpdateReq` 在 `battle_state == "Finish" && is_win` 且首次完成时置 `firstClear`，递增 `DynamicBoxSeq` 写入 `RiddleStates[rid]`，1324 回 `riddle_data` 与 `dynamicTreasureBoxBaseInfo`，并按 `RewardPoolID`/`RepeatRewardPoolID` 发奖（`internal/game/combat_world_ext.go:470-528`）。`1016 SceneDataNotice` 的 `riddles` 由 `buildWorldCombatSnapshot` 读取同一份 `RiddleStates` 组装（`internal/game/world_interact.go:1626-1690`）

### 5.5 深渊赛季与编队

`currentAbyssSeasonID` 优先按 `Abyss.AbyssSeason` 行的 `StartTime`/`EndTime` 和 `time.Local` 选赛季，无表或解析失败时走内置 2026 区间，超出区间回 `9000001`（`internal/game/abyss_bossrush.go:383-438`）。2112 以当前赛季为键组装 `seasonInfo`，`dungeonInfo` 由 `AbyssTeams` 与 `AbyssTeamDungeons` 生成；2115 写入队伍与副本映射，2117 用索引 0 的队伍或 `DefaultStarterCharID` 回 `team`（`internal/game/abyss_bossrush.go:440-548`）。2113 先经 `AbyssSeason.SeasonAchieve` 映射分组，再在 `SeasonAchieveGroupInfo` 按 `AchieveID` 查 `RewardID`，查不到回退固定 102×100（`internal/game/abyss_bossrush.go:249-271`、`internal/game/abyss_bossrush.go:481-509`）

### 5.6 BossRush 阶段与排名

`bossRushCurrentSeason` 以 `BossRush.BossRushSeason` 的 `StartTime`/`EndTime` 和 `time.Local` 取当前赛季；`bossRushStageDefs` 按 `BeginDay` 升序返回阶段（`internal/game/abyss_bossrush.go:294-339`）。2703 写 `BossRushStage`，2705 用逗号-ok 形式读可选 `characters` 并按 `bossRushMaxCharacters = 4` 去重覆盖（`internal/game/abyss_bossrush.go:615-699`）。2707 记录 `BossRushBattleStarted` 与 10 位 Unix 秒起点；2709 要求战斗已开始，更新 `BestScore`、`TotalDamageHP`、`IsPassed`、`TotalConsumeTime` 与 `BossRushBestScore`（`internal/game/abyss_bossrush.go:701-773`）。2710 与 2702 回 `total_rank_ratio = 100`；2711、2713、2715 只回 `season_id`/`player_id` 与空列表或状态（`internal/game/abyss_bossrush.go:775-802`）

### 5.7 挑战状态回包与好友排行

1321 的 `battle_state` 取 `BattleState` 枚举 `Start=0`、`Finish=1`、`Reset=2`、`Fail=3`、`Close=4`，其中 `Start` 是零值，proto3 在线上省略该字段，客户端按零值处理。只有 `Finish` 写 `ChallengeBestTimes`、`ChallengeStars` 与首通宝箱，星级按毫秒用时与换算为毫秒的表阈值比较（`internal/game/combat_world_ext.go:621-709`、`internal/game/combat_world_ext.go:335-344`）。

`Fail` 与 `Reset` 不写任何成绩，回包改发 `state=Finish` 且 `useTime` 为零，客户端据此走 `SetState(0)` 把挑战点从 `Opening` 复原，零用时又不会被判定为通关（`internal/game/combat_world_ext.go:643-652`、`internal/game/combat_world_ext.go:688-694`）。

1302 的 `rankInfo` 由 `buildChallengeFriendRankInfo` 按 `SocialExtState.Friends` 组装，每个好友一条 `ChallengeFriendRankInfo{playerInfo,challenge}`，`challenge.player_id` 与 `playerInfo.playerId` 相同；只下发至少有一条正数最佳用时的好友，档案缺失的好友跳过且不新建账号，本人不进 `rankInfo` 而走 `selfChallenge`（`internal/game/combat_world_ext.go:533-541`、`internal/game/combat_world_ext.go:550-579`）。

## 6. 并发、锁顺序与不变量

| 对象 | 加锁顺序与临界区 | 成立的不变量 | 依据 |
| --- | --- | --- | --- |
| `Engine.invMu`（`sync.Mutex`） | 三块状态与装备包读写共用同一把锁，写入后才释放；`handleEquipDisassemble` 在锁内完成校验、删除实例与清理铭文 | 同一请求内的检查与登记不会被另一个请求插入 | `internal/game/engine.go:89`、`internal/game/combat_world_ext.go:1175-1317` |
| `lockPlayer(pid)` → `invMu` | 1951 先取玩家分片锁，再取 `invMu`，释放顺序相反 | 同一玩家的语音收集与播放串行，`invMu` 仍保护共享状态 | `internal/game/lock_seq.go:88-101`、`internal/game/combat_world_ext.go:884-899` |
| `claimOnce` | 自行 `Lock`/`Unlock`，内部读取 `ClaimedBoxes` 并立即落库 | 注册失败时状态不变且回 `REPEAT_GET_REWARD` | `internal/game/world_dungeon.go:677-696` |
| `claimOnceLocked` / `claimMarkedLocked` | 调用方已持 `invMu` 时使用，登记后由调用方统一落库 | 同一临界区内多次读取不覆盖先前登记 | `internal/game/world_dungeon.go:683-709` |
| `consumeItemLocked` | 调用方已持 `invMu` 时直接读写背包，不再次调用会自锁的 `ConsumeItem` | 祈愿树解锁不会因重复加锁阻塞；余额不足时不落库 | `internal/game/world_dungeon.go:711-743`、`internal/game/world_dungeon.go:2718-2727` |
| 1833/1837 两段式扣费 | 先检查并释放 `invMu` → `ConsumeItem` → 重新加锁复核间隙状态 → 状态已变则 `GrantItem` 退还 | 并发请求中只有一次扣费真正改变间隙状态 | `internal/game/world_dungeon.go:1852-1885`、`internal/game/world_dungeon.go:1929-1958` |
| 通知发送 | `pushIntervalNotice` 由调用方在释放 `invMu` 后调用 | 持锁期间不发包 | `internal/game/world_dungeon.go:1767-1781`、`internal/game/world_dungeon.go:1892`、`internal/game/world_dungeon.go:2209` |
| BossRush 战斗标志 | 2707 在 `invMu` 内置 `BossRushBattleStarted = true`，2709 在同一锁内检查并清除 | 未开启战斗的 2709 回 `StatusCode_BAD_REQ`，重复上报不累积战斗时长 | `internal/game/abyss_bossrush.go:706-711`、`internal/game/abyss_bossrush.go:731-765` |
| 只读路径 | 1334、1819、2577、2112、2117、2701、4523 直接 `loadWorldState`/`loadWorldExt`/`loadAbyssState`，未取 `invMu` | 这些处理器只构造回包，不写状态 | `internal/game/world_dungeon.go:2396`、`internal/game/world_dungeon.go:1260`、`internal/game/world_dungeon.go:2632`、`internal/game/abyss_bossrush.go:443`、`internal/game/abyss_bossrush.go:537`、`internal/game/abyss_bossrush.go:568`、`internal/game/combat_world_ext.go:1464` |
| 好友间隙读取 | 1841 按好友编号逐个加/解 `invMu` 读取他人状态，锁外组装回包 | 每个好友的快照来自同一份持久化状态 | `internal/game/world_dungeon.go:2229-2245` |

## 7. 关联测试与验收命令

四份测试文件均为 `package game`，使用内置静态表与 `net.Pipe` 内存连接，无外部服务或固定端口

### 7.1 `abyss_bossrush_test.go`（262 行）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestAbyssQuestRewardUsesConfiguredPool` | 2114 按 `Abyss.SeasonAchieve` 展开配置奖励（`internal/game/abyss_bossrush_test.go:109`） | `go test ./internal/game -run TestAbyssQuestRewardUsesConfiguredPool -count=1` |
| `TestBossRushQuestRewardUsesConfiguredPool` | 2718 按 `BossRush.BossRushAchieve` 展开配置奖励（`internal/game/abyss_bossrush_test.go:157`） | `go test ./internal/game -run TestBossRushQuestRewardUsesConfiguredPool -count=1` |
| `TestQuestRewardFallbackWhenConfigMissing` | 配置缺失时 2114/2718 回退固定 102×100（`internal/game/abyss_bossrush_test.go:212`） | `go test ./internal/game -run TestQuestRewardFallbackWhenConfigMissing -count=1` |

### 7.2 `abyss_dungeon_test.go`（352 行）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestCurrentAbyssSeasonID` | 内置赛季区间与 `9000001` 兜底（`internal/game/abyss_dungeon_test.go:16`） | `go test ./internal/game -run TestCurrentAbyssSeasonID -count=1` |
| `TestDungeonEnterAndRepeatEnterResponse` | 1336 与 1332 的队伍、副本数据与采集上限（`internal/game/abyss_dungeon_test.go:60`） | `go test ./internal/game -run TestDungeonEnterAndRepeatEnterResponse -count=1` |
| `TestDungeonExitPushesSceneDataToOriginalChannel` | 1337 还原进入前频道并推 1016（`internal/game/abyss_dungeon_test.go:89`） | `go test ./internal/game -run TestDungeonExitPushesSceneDataToOriginalChannel -count=1` |
| `TestAbyssInfoAndTeamSwitch` | 2112 赛季信息与 2118 队伍快照（`internal/game/abyss_dungeon_test.go:121`） | `go test ./internal/game -run TestAbyssInfoAndTeamSwitch -count=1` |
| `TestBlessTreeUnlockRejectsInsufficientBalance` | 2587 余额不足回 `StatusCode_ITEM_NOT_ENOUGH` 且不写入节点（`internal/game/abyss_dungeon_test.go:193`） | `go test ./internal/game -run TestBlessTreeUnlockRejectsInsufficientBalance -count=1` |
| `TestExploreStartTimeSurvivesProtocolRoundTrip` | 1820/1822 的 `startTime` 经严格解码仍为毫秒值（`internal/game/abyss_dungeon_test.go:228`） | `go test ./internal/game -run TestExploreStartTimeSurvivesProtocolRoundTrip -count=1` |
| `TestBossRushResponsesCarryFullDescriptorFields` | 2702/2704/2706/2708/2710 字段在严格解码下保留（`internal/game/abyss_dungeon_test.go:281`） | `go test ./internal/game -run TestBossRushResponsesCarryFullDescriptorFields -count=1` |

### 7.3 `combat_world_ext_test.go`（1315 行）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestWorldExtFieldNamesMatchDescriptor` | 回包字段名与 descriptor 一致（`internal/game/combat_world_ext_test.go:206`） | `go test ./internal/game -run TestWorldExtFieldNamesMatchDescriptor -count=1` |
| `TestWorldExtChallengeStarFromConfig` | 1322 按 `Challenge.Challenge` 的秒级阈值与毫秒用时算星级，缺配置回三星（`internal/game/combat_world_ext_test.go:291`） | `go test ./internal/game -run TestWorldExtChallengeStarFromConfig -count=1` |
| `TestWorldExtDungeonOperateStarFromElapsed` | 1348 按 START/END 耗时与 `Dungeon.Dungeon` 阈值回 `consumeTime`/`star`（`internal/game/combat_world_ext_test.go:325`） | `go test ./internal/game -run TestWorldExtDungeonOperateStarFromElapsed -count=1` |
| `TestWorldExtDungeonOperateWithoutStartFallsBack` | 无 START 时 1348 回退 0/3（`internal/game/combat_world_ext_test.go:374`） | `go test ./internal/game -run TestWorldExtDungeonOperateWithoutStartFallsBack -count=1` |
| `TestWorldExtRiddleRspFieldsSurviveStrictDecode` | 1324 的 `riddle_data` 与动态箱字段严格解码后保留（`internal/game/combat_world_ext_test.go:387`） | `go test ./internal/game -run TestWorldExtRiddleRspFieldsSurviveStrictDecode -count=1` |
| `TestWorldExtInscriptionLevelUsesPersistedAndConfig` | 1702 按持久化等级与 `Inscription.Inscription` 配置回真实等级（`internal/game/combat_world_ext_test.go:492`） | `go test ./internal/game -run TestWorldExtInscriptionLevelUsesPersistedAndConfig -count=1` |
| `TestEquipDisassembleRemovesInstancesAndBlocksReplay` | 1957 删除实例且重复分解被拒（`internal/game/combat_world_ext_test.go:552`） | `go test ./internal/game -run TestEquipDisassembleRemovesInstancesAndBlocksReplay -count=1` |
| `TestEquipDisassembleGrantsConfiguredWeaponRewards` | 1958 按 `Weapon.*` 分解链发配置奖励（`internal/game/combat_world_ext_test.go:664`） | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredWeaponRewards -count=1` |
| `TestEquipDisassembleGrantsConfiguredArmorRewards` | 1958 按 `Armor.*` 分解链发配置奖励（`internal/game/combat_world_ext_test.go:696`） | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredArmorRewards -count=1` |
| `TestEquipDisassembleClearsInscription` | 分解同步清除铭文与等级（`internal/game/combat_world_ext_test.go:726`） | `go test ./internal/game -run TestEquipDisassembleClearsInscription -count=1` |
| `TestWorldExtRiddle1551003Scene1001RewardAndReentry` | 谜题 1551003 在场景 1001 发奖且重进后 1016 带 `riddles`（`internal/game/combat_world_ext_test.go:879`） | `go test ./internal/game -run TestWorldExtRiddle1551003Scene1001RewardAndReentry -count=1` |
| `TestWorldExtChallengeFriendRankCarriesChallengeInfos` | 1302 的 `selfChallenge` 带回按编号升序的毫秒最佳用时，无成绩的挑战与空 `rankInfo` 保持原样（`internal/game/combat_world_ext_test.go:951`） | `go test ./internal/game -run TestWorldExtChallengeFriendRankCarriesChallengeInfos -count=1` |
| `TestWorldExtChallengeStarMillisecondBoundaries` | 毫秒用时在阈值 1000 倍边界上取档，边界保留高档、超出 1 毫秒降档，实测 32647 毫秒为二星（`internal/game/combat_world_ext_test.go:1013`） | `go test ./internal/game -run TestWorldExtChallengeStarMillisecondBoundaries -count=1` |
| `TestMigrateChallengeStarsOnLogin` | 登录迁移按毫秒最佳用时提升旧星级，保留偏高值与仅星级条目，配置缺失时不套用三星回退（`internal/game/combat_world_ext_test.go:1047`） | `go test ./internal/game -run TestMigrateChallengeStarsOnLogin -count=1` |
| `TestMigrateChallengeStarsOnLoginIdempotent` | 登录入口只迁移一次，版本回退后重算仍取 max 不产生改动（`internal/game/combat_world_ext_test.go:1097`） | `go test ./internal/game -run TestMigrateChallengeStarsOnLoginIdempotent -count=1` |
| `TestMigrateChallengeStarsOnLoginConcurrent` | 多个并发迁移在同一把 `invMu` 下串行完成且最终星级与版本一致（`internal/game/combat_world_ext_test.go:1138`） | `go test ./internal/game -run TestMigrateChallengeStarsOnLoginConcurrent -count=1` |
| `TestWorldExtChallengeFailRepliesFinishWithoutResult` | 1321 的 Fail 与 Reset 不写成绩、星级与首通宝箱，回包改发 `state=Finish` 与零用时（`internal/game/combat_world_ext_test.go:1172`） | `go test ./internal/game -run TestWorldExtChallengeFailRepliesFinishWithoutResult -count=1` |
| `TestWorldExtChallengeStartAckKeepsStateWithoutResult` | 1321 的 Start 只回 `challengeId`，不带星级与宝箱，也不改动已有成绩（`internal/game/combat_world_ext_test.go:1217`） | `go test ./internal/game -run TestWorldExtChallengeStartAckKeepsStateWithoutResult -count=1` |
| `TestWorldExtChallengeFriendRankListsFriendResults` | 1302 的 `rankInfo` 按官服形状带回有成绩的好友，本人留在 `selfChallenge`（`internal/game/combat_world_ext_test.go:1261`） | `go test ./internal/game -run TestWorldExtChallengeFriendRankListsFriendResults -count=1` |

### 7.4 `r2_world_test.go`（810 行）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestR2CollectMoonValidatesConfigAndRepeat` | 2575 配置校验、重复领取与未配置编号不落库（`internal/game/r2_world_test.go:36`） | `go test ./internal/game -run TestR2CollectMoonValidatesConfigAndRepeat -count=1` |
| `TestCollectMoonSnowGlobeSpotsGrantShardAndDedup` | 1105 段月影点发默认月亮碎片并按编号去重（`internal/game/r2_world_test.go:76`） | `go test ./internal/game -run TestCollectMoonSnowGlobeSpotsGrantShardAndDedup -count=1` |
| `TestCollectMoonOverworldType10Spot` | 1100 段 type10 月影点 11001002 发默认月亮碎片并落库（`internal/game/r2_world_test.go:121`） | `go test ./internal/game -run TestCollectMoonOverworldType10Spot -count=1` |
| `TestR2DungeonFinishAndSweepRejectReplay` | 1339/1353 按副本实例与进入轮次拒绝重复结算（`internal/game/r2_world_test.go:163`） | `go test ./internal/game -run TestR2DungeonFinishAndSweepRejectReplay -count=1` |
| `TestR2CollectCoinRejectsReplayAndNoDungeon` | 1341 在无副本或重复索引时不铸币（`internal/game/r2_world_test.go:226`） | `go test ./internal/game -run TestR2CollectCoinRejectsReplayAndNoDungeon -count=1` |
| `TestR2ExploreQuickFinishAndCollectRejectForgedEID` | 1823/1829 拒绝伪造或未开始的派遣编号（`internal/game/r2_world_test.go:247`） | `go test ./internal/game -run TestR2ExploreQuickFinishAndCollectRejectForgedEID -count=1` |
| `TestR2TreasureBoxDedupKeysDistinct` | 1745 按箱型、索引、地点区分防重键，1747 按箱子粒度只发一次（`internal/game/r2_world_test.go:326`） | `go test ./internal/game -run TestR2TreasureBoxDedupKeysDistinct -count=1` |
| `TestIssue8PickupRequiresOpenAndIgnoresPickIndex` | 未开箱直接 1747 不发货，换 `pickIndex` 重放同一箱仍只发一次（`internal/game/issue8_treasure_box_test.go:119`） | `go test ./internal/game -run TestIssue8PickupRequiresOpenAndIgnoresPickIndex -count=1` |
| `TestIssue51DungeonChestOpenPickupGrantsRewards` | 1336 下发副本宝箱种子，1745 暂存非空、1747 入包并推 1400，同实例重放双拒（`internal/game/issue51_dungeon_chest_test.go:177`） | `go test ./internal/game -run TestIssue51DungeonChestOpenPickupGrantsRewards -count=1` |
| `TestIssue51DungeonChestRefreshOnReenter` | 重进同一副本后快照回到未开且可再次开箱发奖（`internal/game/issue51_dungeon_chest_test.go:272`） | `go test ./internal/game -run TestIssue51DungeonChestRefreshOnReenter -count=1` |
| `TestIssue51DynamicGamePlayRewardBoxMapping` | 1451 校验宝箱编号、登记序号映射，动态箱按映射奖励池开箱拾取（`internal/game/issue51_dungeon_chest_test.go:313`） | `go test ./internal/game -run TestIssue51DynamicGamePlayRewardBoxMapping -count=1` |
| `TestIssue51PreviewDerivedPoolDraw` | 预览推导池货币行必出、条目来源限于预览行（`internal/game/issue51_dungeon_chest_test.go:418`） | `go test ./internal/game -run TestIssue51PreviewDerivedPoolDraw -count=1` |
| `TestIssue51PreviewDrawCapsNonCurrency` | 预览推导五十个种子下货币行恒定一笔且非货币掉落恒在 2~4 件（`internal/game/issue51_dungeon_chest_test.go:459`） | `go test ./internal/game -run TestIssue51PreviewDrawCapsNonCurrency -count=1` |
| `TestIssue51FinalBoxArmorStagingFlow` | 130601 终局箱 1746 护甲带实例号且不入袋入包，1747 按同批实例入袋、1748 实例号一致、重放被拒（`internal/game/issue51_dungeon_chest_test.go:514`） | `go test ./internal/game -run TestIssue51FinalBoxArmorStagingFlow -count=1` |
| `TestIssue51SceneBoxWorldLevelDraw` | 大世界场景箱经 WorldLevelPool 链抽取且货币取最窄等级带（`internal/game/issue51_dungeon_chest_test.go:624`） | `go test ./internal/game -run TestIssue51SceneBoxWorldLevelDraw -count=1` |
| `TestIssue51StaminaMode2GateAndOpenDeduct` | 资源本体力门禁拒绝、首次副本开箱扣整轮一次（`internal/game/issue51_dungeon_chest_test.go:665`） | `go test ./internal/game -run TestIssue51StaminaMode2GateAndOpenDeduct -count=1` |
| `TestIssue51StaminaMode4FinishDeduct` | 通关成功模式结算时扣活动券并发 RewardID 池（`internal/game/issue51_dungeon_chest_test.go:713`） | `go test ./internal/game -run TestIssue51StaminaMode4FinishDeduct -count=1` |
| `TestIssue8LegacySecondsBoxMigrated` | 秒级旧值归一为毫秒并补登记拾取键，旧箱点开不再发货且重复读取幂等（`internal/game/issue8_legacy_test.go:48`） | `go test ./internal/game -run TestIssue8LegacySecondsBoxMigrated -count=1` |
| `TestIssue8LegacyPickKeyMigrated` | 带旧六段拾取键的箱子补登记后不二次发货（`internal/game/issue8_legacy_test.go:73`） | `go test ./internal/game -run TestIssue8LegacyPickKeyMigrated -count=1` |
| `TestIssue8MillisecondBoxNotMigrated` | 毫秒级新箱不被迁移逻辑占键，1747 可正常入包（`internal/game/issue8_legacy_test.go:95`） | `go test ./internal/game -run TestIssue8MillisecondBoxNotMigrated -count=1` |
| `TestR2TreasureBoxOpenStagesConfiguredRewards` | 1746 的 `items` 为暂存区条目且拾取前余额不变（`internal/game/r2_world_test.go:363`） | `go test ./internal/game -run TestR2TreasureBoxOpenStagesConfiguredRewards -count=1` |
| `TestIssue8OpenedBoxStateRoundTripAndSceneIsolation` | 防重键与回显账本都按 sceneID 隔离，重复开箱仍回 `REPEAT_GET_REWARD`（`internal/game/issue8_treasure_box_test.go:46`） | `go test ./internal/game -run TestIssue8OpenedBoxStateRoundTripAndSceneIsolation -count=1` |
| `TestR2GatherTypeFollowsRewardConfig` | 1752 的 `gatherType` 随配置 `NewGatherType` 变化（`internal/game/r2_world_test.go:468`） | `go test ./internal/game -run TestR2GatherTypeFollowsRewardConfig -count=1` |
| `TestR2DungeonGatherLimitsFollowConfig` | 1336 的采集上限随场景与 `Gather.GatherRule` 配置变化（`internal/game/r2_world_test.go:502`） | `go test ./internal/game -run TestR2DungeonGatherLimitsFollowConfig -count=1` |
| `TestR2BlessTreeUnlockAtomicUnderConcurrency` | 并发 2587 只有一个请求通过（`internal/game/r2_world_test.go:554`） | `go test ./internal/game -run TestR2BlessTreeUnlockAtomicUnderConcurrency -count=1` |
| `TestR2TreasureDigRejectsForgedIDAndReplay` | 4521 拒绝伪造考古编号与重复挖掘（`internal/game/r2_world_test.go:650`） | `go test ./internal/game -run TestR2TreasureDigRejectsForgedIDAndReplay -count=1` |
| `TestR2BossRushUint64DamageAndCharacterOverwrite` | 2709 按字符串读 `total_damage_hp`，2705 覆盖历史角色列表（`internal/game/r2_world_test.go:707`） | `go test ./internal/game -run TestR2BossRushUint64DamageAndCharacterOverwrite -count=1` |
| `TestR2FieldNamesSurviveStrictDescriptorRoundTrip` | 三块相关回包字段在严格解码下无丢弃（`internal/game/r2_world_test.go:797`） | `go test ./internal/game -run TestR2FieldNamesSurviveStrictDescriptorRoundTrip -count=1` |

### 7.5 `dungeon_spawn_test.go`（169 行）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestDungeonEnterUsesConfiguredBornPoint` | 1336 的 `team` 与 `dungeon_data` 对深渊 `99030001` 与元素模拟 `220101` 使用容器 `Born[0]`，忽略请求携带的主城坐标（`internal/game/dungeon_spawn_test.go:101`） | `go test ./internal/game -run TestDungeonEnterUsesConfiguredBornPoint -count=1` |
| `TestDungeonRepeatEnterUsesConfiguredBornPoint` | 无落点的 1331 重复进入按副本编号取 `Born[0]`，不再回到坐标原点（`internal/game/dungeon_spawn_test.go:134`） | `go test ./internal/game -run TestDungeonRepeatEnterUsesConfiguredBornPoint -count=1` |
| `TestDungeonSpawnPointWithoutContainerKeepsRequest` | 容器没有该副本时沿用请求落点，保持无容器部署的旧行为（`internal/game/dungeon_spawn_test.go:161`） | `go test ./internal/game -run TestDungeonSpawnPointWithoutContainerKeepsRequest -count=1` |

整体回归命令：`go test ./internal/game -count=1`
