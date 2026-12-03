# 社交、小游戏、分片锁与能力

> 覆盖源码：`internal/game/social_music_ext.go`、`internal/game/gomoku.go`、`internal/game/lock_seq.go`、`internal/game/r4_commission.go`、`internal/game/profile_ability.go`
> 核对基线：`61f2604`
> 最后核对：2026-12-03

## 1. 模块定位与职责边界

好友与宠物归 `garden-life-pet_zh-Hans.md`

### 1.1 负责的范围

| 文件 | 职责 | 实现位置 |
| --- | --- | --- |
| `social_music_ext.go` | 乐器物品与演奏音符的会话态写入、1208 同频道广播；同文件还承载心愿单、私聊记录与社交扩展状态 | `social_music_ext.go:282-418`、`social_music_ext.go:35-47` |
| `gomoku.go` | 13×13 单人五连复核、联机配对、轮流落子、观战、押注托管与结算清理 | `gomoku.go:1-11`、`gomoku.go:342-486`、`gomoku.go:543-940` |
| `lock_seq.go` | 全项目共用的并发基础设施：玩家维度 64 分片锁表与重连幂等去重器 | `lock_seq.go:1-7`、`lock_seq.go:20-22`、`lock_seq.go:120-123` |
| `r4_commission.go` | 委托任务 `DelegateQuest` 的制作产出计数、进度推进与奖励池领奖 | `r4_commission.go:1-5`、`r4_commission.go:37-53`、`r4_commission.go:254-328` |
| `profile_ability.go` | 个人资料扩展、世界等级、玩家等级奖励、能力与能力徽章节点激活和领奖 | `profile_ability.go:1-5`、`profile_ability.go:26-37`、`profile_ability.go:315-632` |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 好友搜索、好友列表、好友关系与离线名片不在本文件实现，好友列表只作为间隙探索推送的数据源 | `social_music_ext.go:2`、`life_pet_social.go:484`、`life_pet_social.go:549`、`life_pet_social.go:612` |
| 不实现棋盘家具的摆放与拆除本体，`OnFurnitureRemoved` 是供外部调用的结束入口 | `gomoku.go:867-887` |
| `lock_seq.go` 不管理会话生命周期，也不构造业务回包；顶号与重连的会话归属判定在登录闭环 | `lock_seq.go:214-235`、`engine.go:314-328`、`engine.go:1280-1293` |
| `r4_commission.go` 不实现生活制作本身，只在原处理器入库前后做库存快照与条件推进 | `r4_commission.go:32-53` |
| `profile_ability.go` 不负责角色主档的通用字段，壁纸与手机壳直接改 `store.PlayerProfile` | `profile_ability.go:91-119` |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/netx` | 各 handler 通过 `sess.SendJSON` 回包，广播经在线会话表逐人发送 | `social_music_ext.go:306`、`gomoku.go:329-335` |
| `internal/store` | 社交与资料扩展状态写入 `player_kv`；五子棋单人账本与委托进度走同一存储接口 | `social_music_ext.go:19-20`、`profile_ability.go:18-21`、`gomoku.go:290-324` |
| `internal/gamedata` | 能力等级、徽章节点、任务与条件、奖励池均从 `Tables` 查询 | `profile_ability.go:328-353`、`profile_ability.go:500-509`、`r4_commission.go:128-143` |
| `WorldInteractManager` | 家具来源的乐器实例号经 `findChannelFurnitureItem` 解析为真实物品号 | `social_music_ext.go:352-356`、`world_interact.go:857-898` |
| `SceneManager` | 乐器与音符写入会话实时态并向同频道 `Peers` 广播 | `social_music_ext.go:283-308`、`social_music_ext.go:365`、`social_music_ext.go:401` |

## 2. 核心数据结构与持久化

| 结构 | 关键字段 | 持久化 | 依据 |
| --- | --- | --- | --- |
| `SocialExtState` | `MusicalInstID int64`、`WishList []WishListEntry`、`WeekSendCount uint32`、`IntimacyGiftDay string`、`IntimacyGiftSent uint32`，另有好友与黑名单等 map | JSON 写入 `player_kv`，namespace `social_ext`、key `state_json` | `social_music_ext.go:35-47`、`social_music_ext.go:85-92` |
| `WishListEntry` | `ShopID`、`GridID`、`PoolID` 均为 `uint32` | 随 `SocialExtState` 的 JSON 落库 | `social_music_ext.go:26-30` |
| `gomokuBoard` | `ID int64`、`State string`、`Player1`/`Player2`/`FirstPlayer`/`NextPlayer uint32`、`TurnDeadline int64`、`Board [169]int32`、`Watchers map[uint32]bool`、`CoinNum uint32`、`EscrowP1`/`EscrowP2 int64`、`EscrowDone bool`、`Winner uint32`、`OverReason string` | 不持久化，进程重启后为空；单人领奖账本另存 `player_kv` | `gomoku.go:140-158` |
| `GomokuManager` | `mu sync.Mutex`、`boards map[int64]*gomokuBoard`，按棋盘家具实例号索引 | 不持久化 | `gomoku.go:209-219` |
| `gomokuClaimLedger` | `Day string`、`Count int`、`LastBoard string`、`LastRow`/`LastCol int` | `player_kv` namespace `gomoku_single`、key `ledger`，以 `|` 拼接为 5 段字符串 | `gomoku.go:276-324` |
| `gomokuStakeIntent` | `coinNum uint32`，只在配对窗口内作为局部值保存首位玩家的押注意图 | 不持久化 | `gomoku.go:488-493`、`gomoku.go:559` |
| `PlayerLockTable` | `shards [64]sync.Mutex`，按 `pid&63` 索引 | 不持久化，零值初始化 | `lock_seq.go:20-29` |
| `playerSeqWindow` | `lastClientSeq`、`lastServerSeq uint32`、`hasSession bool`、`seen map[uint32]struct{}`、`ring [100]uint32`、`pos int` | 不持久化 | `lock_seq.go:108-115` |
| `SeqDeduper` | `mu sync.Mutex`、`byPID map[uint32]*playerSeqWindow` | 不持久化，服务重启后窗口为空 | `lock_seq.go:120-123`、`lock_seq.go:214-235` |
| `ProfileExtState` | `Abilities map[uint32]uint32`、`ActiveBadgeBoxes map[string]bool`、`BadgeActiveBoxes map[uint32][]uint32`、`BadgePageRewarded map[uint32]bool`、`BadgeAchieveRewarded []uint32`、`WorldLevel`、`UnlockWorldLevels`、`RewardedLevels` | JSON 写入 `player_kv`，namespace `profile_ext`、key `state_json` | `profile_ability.go:26-37`、`profile_ability.go:80-89` |
| 委托进度 | 复用 `ProgressionState` 的 `QuestProgress`、`AcceptedQuests`、`QuestRewarded` | 经 `saveProgression` / `claimProgressionGrantLocked` 持久化 | `r4_commission.go:105-217`、`r4_commission.go:259-309` |

`SocialExtState` 与 `ProfileExtState` 加载时对 nil map 与非法 `WorldLevel` 做回填，`NextCampFireID` 为零时置 1（`social_music_ext.go:61-79`、`profile_ability.go:53-75`）

`WeekSendCount` 在 `social_music_ext.go:514-515` 递增并在 2684/2686/2690 回包

## 3. 协议与入口清单

### 3.1 乐器（`social_music_ext.go`）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 2671 | ChangeMusicalItemReq | 客户端→服务端 | `handleChangeMusicalItem`（`engine.go:870`） | `musical_item_instance_id` / `musicalItemInstanceId` int64、`source` 枚举名或数值 0/1 |
| 2672 | ChangeMusicalItemRsp | 服务端→客户端 | `handleChangeMusicalItem` | `status`、`source`、`musical_item_instance_id` int64、`musical_item_id` uint32 |
| 2673 | PlayMusicNoteReq | 客户端→服务端 | `handlePlayMusicNote`（`engine.go:872`） | `music_note_id` / `musicNoteId` uint32 |
| 2674 | PlayMusicNoteRsp | 服务端→客户端 | `handlePlayMusicNote` | `start_time` 13 位 Unix 毫秒、`player_id` uint32、`music_note_id` uint32 |
| 1208 | ServerSceneSyncDataNotice | 服务端→客户端 | `broadcastMusicalSync` | `action_type=SceneActionType_UPDATE_MUSICAL_ITEM`；`data[].player` 携带乐器实例、物品号、来源与 `playing_music_note` |

### 3.2 五子棋（`gomoku.go`）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 4600 | GomokuSinglePlayerRewardReq | 客户端→服务端 | `HandleSingleReward`（`engine.go:1022`） | `board` 169 项 int32、`self` 1/2、`lastRow`/`lastCol` 0-12、`is_use_game_coin` bool |
| 4601 | GomokuSinglePlayerRewardRsp | 服务端→客户端 | `HandleSingleReward` | `status`、`items`、`extraRewards`、`isSelfWin` |
| 4602 | GomokuOnlinePlayerReadyReq | 客户端→服务端 | `HandleOnlineReady`（`engine.go:1024`） | `id` int64 家具实例号、`coin_num` uint32 押注意图 |
| 4603 | GomokuOnlinePlayerReadyRsp | 服务端→客户端 | `HandleOnlineReady` | `status` |
| 4604 | GomokuOnlinePlayerWatchReq | 客户端→服务端 | `HandleOnlineWatch`（`engine.go:1026`） | `id` int64 |
| 4605 | GomokuOnlinePlayerWatchRsp | 服务端→客户端 | `HandleOnlineWatch` | `status` |
| 4606 | GomokuOnlinePlayerNotice | 服务端→客户端 | `HandleOnlineReady` | 仅 `status` 与 `first_player_id`（int64 转十进制字符串） |
| 4607 | GomokuOnlinePlayerWatchNotice | 服务端→客户端 | `HandleOnlineWatch` | `status`、`player_id` uint32 |
| 4608 | GomokuOnlinePlayerRemoveNotice | 服务端→客户端 | `settleGomoku` | `winner_id` int64 字符串、`over_reason` |
| 4609 | GetGomokuOnlineChessboardReq | 客户端→服务端 | `HandleGetChessboard`（`engine.go:1028`） | `id` int64 |
| 4610 | GetGomokuOnlineChessboardRsp | 服务端→客户端 | `HandleGetChessboard` | `board` 169 项、`boardState`、`chest_players`、`watch_players`、`next_player_id`、`turn_deadline` 字符串 |
| 4611 | GomokuOnlinePlayerPlaceStoneReq | 客户端→服务端 | `HandlePlaceStone`（`engine.go:1030`） | `id` int64、`row`/`col` 0-12 |
| 4612 | GomokuOnlinePlayerPlaceStoneRsp | 服务端→客户端 | `HandlePlaceStone` | `is_win`、`next_player_id`、`turn_deadline` |
| 4613 | GomokuOnlinePlayerPlaceStoneNotice | 服务端→客户端 | `HandlePlaceStone` | `row`、`col`、`chess` 1/2、`next_player_id`、`turn_deadline`、`is_win` |
| 4614 | GomokuOnlinePlayerLeaveReq | 客户端→服务端 | `HandleLeave`（`engine.go:1032`） | `id` int64 |
| 4615 | GomokuOnlinePlayerLeaveRsp | 服务端→客户端 | `HandleLeave` | `status` |
| 4616 | GomokuOnlinePlayerLeaveNotice | 服务端→客户端 | `HandleLeave` | `player_id`、`is_player` |
| 4617 | GomokuOnlinePlayerStartPlayReq | 客户端→服务端 | `HandleStartPlay`（`engine.go:1034`） | `id` int64 |
| 4618 | GomokuOnlinePlayerStartPlayRsp | 服务端→客户端 | `HandleStartPlay` | `turn_deadline` 13 位 Unix 毫秒字符串 |
| 4619 | GomokuOnlinePlayerStartPlayNotice | 服务端→客户端 | `HandleStartPlay` | `first_player_id`、`turn_deadline` |
| 4620 | GomokuOnlineSettlementNotice | 服务端→客户端 | `settleGomoku` | `id` 字符串、`is_win`、`over_reason`、`items` |

### 3.3 委托任务（`r4_commission.go`）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1385 | SewingReq | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:517`）包装 `HandleLifeCraft` | `Sewing_id` uint32 配方号 |
| 1386 | SewingRsp | 服务端→客户端 | `HandleLifeCraft` | `status`、`lifeCommonResult` |
| 1718 | QuestNotice | 服务端→客户端 | `advanceDelegateCraft`、`handleDelegateQuestReward` | `quests[]` 含 `questId`、`conditions[].progress` |
| 1720 | AchieveNotice | 服务端→客户端 | `advanceDelegateCraft` | `achieves[]` 含 `achieveId`、`count` |
| 1723 | AcceptQuestReq | 客户端→服务端 | `handleAcceptQuest`（`engine.go:654`） | `questId` uint32、`questType` 为 `EQuestType_DelegateQuest` 或 `8` |
| 1724 | AcceptQuestRsp | 服务端→客户端 | `handleAcceptQuest` | `status`、`quest` |
| 1725 | ClaimQuestRewardReq | 客户端→服务端 | `handleQuestClaimDispatch`（`engine.go:656`） | `questId` uint32、`questType` |
| 1726 | ClaimQuestRewardRsp | 服务端→客户端 | `handleDelegateQuestReward` | `status`、`quest`、`items` |

### 3.4 能力与徽章（`profile_ability.go`）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1611 | PlayerAbilityListReq | 客户端→服务端 | `handlePlayerAbilityList`（`engine.go:600`） | 无必填字段 |
| 1612 | PlayerAbilityListRsp | 服务端→客户端 | `handlePlayerAbilityList` | `abilityList[].abilityId`/`level` |
| 1613 | PlayerAbilityLevelUpReq | 客户端→服务端 | `handlePlayerAbilityLevelUp`（`engine.go:602`） | `abilityId` uint32 |
| 1614 | PlayerAbilityLevelUpRsp | 服务端→客户端 | `handlePlayerAbilityLevelUp` | `status`、`ability`、`items` |
| 1616 | PlayerAbilityUnlockNotice | 服务端→客户端 | `notifyAbilityUnlock` | `abilityId`，取自 `AbilityLevels` 表键 |
| 1631 | AbilityBadgeListReq | 客户端→服务端 | `handleAbilityBadgeList`（`engine.go:608`） | `sceneId` / `scene_id` uint32 |
| 1632 | AbilityBadgeListRsp | 服务端→客户端 | `handleAbilityBadgeList` | `abilityBadgePages[]`、`abilityBadgeAchieves[]`、`abilityBadgeRewardAchieveIds[]` |
| 1633 | AbilityBadgePageBoxActiveReq | 客户端→服务端 | `handleAbilityBadgePageBoxActive`（`engine.go:610`） | `page` uint32、`boxId` uint32 |
| 1634 | AbilityBadgePageBoxActiveRsp | 服务端→客户端 | `handleAbilityBadgePageBoxActive` | `status`、`page`、`boxId`、`items` |
| 1635 | AbilityBadgePageRewardReq | 客户端→服务端 | `handleAbilityBadgePageReward`（`engine.go:612`） | `page` uint32 |
| 1636 | AbilityBadgePageRewardRsp | 服务端→客户端 | `handleAbilityBadgePageReward` | `status`、`page`、`items` |
| 1637 | AbilityBadgeAchieveRewardReq | 客户端→服务端 | `handleAbilityBadgeAchieveReward`（`engine.go:614`） | `achieveIds[]` uint32 |
| 1638 | AbilityBadgeAchieveRewardRsp | 服务端→客户端 | `handleAbilityBadgeAchieveReward` | `status`、`achieveIds[]`、`items` |

同文件的资料扩展入口 1517/1518、1523-1532、1539/1540 见 `engine-and-login_zh-Hans.md`

### 3.5 `lock_seq.go` 无协议入口

本模块无协议入口，由 `Engine` 在 `engine.go:121-122` 构造 `playerLocks` 与 `seqDedup` 后供各 handler 调用

| 调用方 | 调用的方法 | 位置 |
| --- | --- | --- |
| `OnPacket` 去重前置检查 | `CheckAndMark`（登录握手与心跳 1001/1003/1005/1007 跳过） | `engine.go:423-435` |
| `handlePlayerLevelReward`、`handleDelegateQuestReward` | `lockPlayer` / `unlockPlayer` | `profile_ability.go:260-261`、`r4_commission.go:259`、`r4_commission.go:309` |
| 家具摆放等双人操作 | `LockPair` / `UnlockPair` | `garden.go:272-284` |
| 登录、1009 与断线 | `clearDedupForSession` → `Clear` | `engine.go:314-328`、`engine.go:1181`、`engine.go:1735` |
| 重连闭环 | `HasSession`、`BumpServerSeq`、`ServerSeq`、`ClientSeq`、`Clear` | `engine.go:1280-1302` |

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Ability.Ability` | `ID`；子表 `LevelInfo` 的 `Level` | 载入 `AbilityLevels[aid][lv]` 的 `CostItemID`、`CostCount`、`RewardItemID`（`gamedata.go:2099-2125`） | 能力无配置回 `StatusCode_CFG_NOT_FOUND`，目标等级缺行回 `StatusCode_ABILITY_LEVEL_LIMIT`（`profile_ability.go:328-346`） |
| `MoonStone.StoneAreaData` | `SceneID` | 载入 `BadgeAreas` 与升序的 `BadgeAreaOrder`（`gamedata.go:2005-2037`） | `LoadSheet` 失败时直接返回，`badgeSceneOrder` 回退 `{1,2,3,4,5,1001,1002,1003}`（`profile_ability.go:409-414`） |
| `MoonStone.StoneUnlockData` | `UnlockID` → `SceneID`，子表 `StoneUnlockDataGroupInfo.BoxID` | 载入 `BadgeNodes[scene][box]` 的 `CostItemID`、`CostCount`（`gamedata.go:2040-2070`） | 节点无配置时 `costItemID` 保持零，跳过扣费直接写入已激活格（`profile_ability.go:500-526`） |
| `MoonStone.StoneRewardQuestData` | `AchieveConditionID` | 载入 `BadgeAchieveItem` 与 `BadgeUnlockAchieves`（`gamedata.go:2071-2096`） | 条件无映射道具时 `itemID` 为零，该条跳过且不计入新领取（`profile_ability.go:597-607`） |
| `LaplaceTreeNodes`（内嵌 `laplaceTreeRewardRows`） | `LaplaceTreeNode{Page, Box}` | 由 `buildLaplaceTreeNodes` 归入内存索引，供 1634 激活后发奖（`laplace_tree.go:252-277`、`profile_ability.go:529-536`） | 4 个节点无奖励行：`{2,2}`、`{4,38}`、`{4,39}`、`{4,40}`，激活只扣成本不发道具（`laplace_tree.go:6-7`、`laplace_tree_test.go:82-95`） |
| `Achieve.Achieve` | `ID` | 委托条件 `CondType`/`CountParam`/`Params`；徽章列表的条件数量 | 委托条件缺行时打日志并跳过该条件（`r4_commission.go:137-142`）；徽章条件缺行时计数取 1（`profile_ability.go:454-463`） |
| `Quest.Quest` + `Quest.ConditionSetGroup` | `ID` | 委托任务的 `NewType`、`RewardID`、`IsImmedReward` 与条件 ID 列表（`gamedata.go:1729-1768`） | 任务缺行或 `NewType != 8` 时不推进、领奖回 `progStatusNotFound`（`r4_commission.go:127-131`、`r4_commission.go:273-277`） |
| `Reward.RewardItemPool` / `Reward.RewardPool` | 奖励池 ID | `PoolRewards(meta.RewardID)` 展开领奖道具（`gamedata.go:1837-1904`） | 奖励池为空时打日志并回 `progStatusNotFound`，不发货（`r4_commission.go:282-287`） |
| `Spin.SpinItem` / `Make.MakeItem` / `Handicraft.HandicraftItem` | 配方 ID | `LifeRecipe(lifeType, recipeID)` 取 `OutputItemID` 作为产出物（`life.go:135-142`、`life.go:317-331`） | `e.tables == nil`、配方 ID 为零或产出为零时记日志并返回 0，不推进委托（`r4_commission.go:67-83`） |

## 5. 关键调用链与状态机

### 5.1 五子棋状态机

棋盘为 `[GomokuCellCount]int32`，`GomokuCellCount = 169`，坐标按 `row*13+col` 映射（`gomoku.go:32`、`gomoku.go:99-108`）。`chessOf` 把对弈者映射为棋子 1/2，其他玩家为 0（`gomoku.go:160-171`）

| 状态 | 进入条件 | 关键字段变化 |
| --- | --- | --- |
| `EGomokuChessBoardStatus_None` | `boardOrCreate` 新建或 `reset` 后 | `Player1`/`Player2`/`NextPlayer`/`TurnDeadline` 归零，`Board` 清空，`Watchers` 重建 |
| `EGomokuChessBoardStatus_Start` | 4602 双方就绪且押注处理后 | `FirstPlayer`/`NextPlayer` 设为 `p1`，`EscrowDone` 置真，记 `EscrowP1`/`EscrowP2` |
| `EGomokuChessBoardStatus_Playing` | 4617 由对弈双方之一发起 | `TurnDeadline = deadlineAfter(30)`，广播 4619 |
| `EGomokuChessBoardStatus_Over` | 4611 成五、4614 中途离开、`OnFurnitureRemoved` | 记 `Winner`/`OverReason`；4611 与 4614 分支随后 `reset()`，`OnFurnitureRemoved` 分支保留 `Over` 状态；结算按已保存的押注额发放 |

```mermaid
graph TD
    gomoku_none[None boardOrCreate 或 reset] -->|4602| gomoku_start[Start 扣押注 EscrowDone]
    gomoku_start -->|4617| gomoku_playing[Playing TurnDeadline 30 秒]
    gomoku_playing -->|4611 hasFiveInRow| gomoku_over[Over Winner OverReason Win]
    gomoku_playing -->|4614| gomoku_leave[Over OverReason Leave]
    gomoku_playing -->|OnFurnitureRemoved| gomoku_furn[Over Winner 0 OverReason Furniture]
    gomoku_over -->|reset| gomoku_none
    gomoku_leave -->|reset| gomoku_none
```

`OnFurnitureRemoved` 置 `Over` 后不调用 `reset()`，只调用 `settleGomoku` 通知双方（`gomoku.go:870-887`）

落子链路：`HandlePlaceStone` 在 `m.mu` 内依次校验状态为 `Playing`、`pid == NextPlayer` 且 `chessOf(pid) != 0`、坐标合法且格子为空，随后写子并用 `hasFiveInRow` 沿 `{1,0}`、`{0,1}`、`{1,1}`、`{1,-1}` 四方向正反累计（`gomoku.go:731-774`、`gomoku.go:110-135`）

未成五时切换 `NextPlayer = opponentOf(pid)` 并刷新 `TurnDeadline`；成五时置 `Over`、记 `Winner`/`OverReason` 后 `reset()`，解锁后广播 4613 并调用 `settleGomoku`（`gomoku.go:782-809`）

`Watchers` 在 4604 登记，`participants()` 把对弈双方排在观战者之前；4610 回包把 `watch_players` 逐个用 `briefInfo` 构造（`gomoku.go:236-248`、`gomoku.go:621-640`、`gomoku.go:645-676`）

### 5.2 委托制作推进

`handleLifeCraftTracked` 在调用 `HandleLifeCraft` 前读产出物库存，调用后只把增量 `gained > 0` 的部分交给 `advanceDelegateCraft`（`r4_commission.go:37-53`）

```mermaid
graph TD
    commission_craft[1385 SewingReq] -->|handleLifeCraftTracked| commission_wrap[库存快照]
    commission_wrap -->|HandleLifeCraft| commission_orig[原处理器]
    commission_orig -->|advanceDelegateCraft| commission_gain[gained 大于 0]
    commission_gain -->|条件匹配| commission_advance[QuestProgress 累加]
    commission_advance -->|SendJSON 1718 与 1720| commission_notice[通知刷新]
    commission_advance -->|QuestStatus_Completed| commission_done[达标置状态]
    commission_done -->|1725| commission_claim[handleQuestClaimDispatch]
    commission_claim -->|handleDelegateQuestReward| commission_reward[1726 按 RewardID 发池内道具]
```

条件匹配要求任务 `NewType == 8`、状态为 `QuestStatus_InProgress` 或 `QuestStatus_IN_PROGRESS`，且 `Achieve.CondType` 等于生活职业映射值、`Params` 含产出物 ID（`r4_commission.go:87-98`、`r4_commission.go:119-155`）

进度按 `CountParam` 封顶；全部条件达标后任务置 `QuestStatus_Completed`，`meta.IsImmedReward` 为真时置 `QuestStatus_Finish`（`r4_commission.go:157-195`）

### 5.3 能力升级

`handlePlayerAbilityLevelUp` 从 `ProfileExtState.Abilities[aid]` 读当前等级，新等级为 `curLv + 1`，不采信客户端上报的等级（`profile_ability.go:315-324`）

| 步骤 | 动作 | 位置 |
| --- | --- | --- |
| 1 | 查 `AbilityLevels[aid][newLv]`；能力缺配置回 `StatusCode_CFG_NOT_FOUND`，等级缺行回 `StatusCode_ABILITY_LEVEL_LIMIT` | `profile_ability.go:328-346` |
| 2 | `ConsumeItem(pid, CostItemID, CostCount)` 扣升级成本，失败回 `StatusCode_ITEM_NOT_ENOUGH` | `profile_ability.go:355-366` |
| 3 | 扣除上一级的 `prevRewardID` 单件 | `profile_ability.go:367-369` |
| 4 | 写回 `Abilities[aid] = newLv` 并 `saveProfileExt`，再发新等级 `RewardItemID` 单件 | `profile_ability.go:371-381` |
| 5 | `notifyAbilityUnlock` 先发 1616，随后 1614 回包带新等级与道具 | `profile_ability.go:383-407` |

### 5.4 星云树节点激活（1634）

`handleAbilityBadgePageBoxActive` 先在 `invMu` 下检查 `BadgeActiveBoxes[page]` 是否已含 `boxID`，已激活则直接回 1634 成功且不扣费（`profile_ability.go:479-498`）

随后从 `BadgeNodes[page][boxID]` 取 `CostItemID`/`CostCount` 并真实扣费，再写入已激活格并落盘（`profile_ability.go:500-526`）

奖励按 `gamedata.LaplaceTreeNode{Page: page, Box: boxID}` 遍历 `Tables.LaplaceTreeNodes`，逐条 `GrantItem`；无奖励行时 `granted` 为空但激活已生效（`profile_ability.go:528-543`）

## 6. 并发、锁顺序与不变量

### 6.1 `PlayerLockTable`：64 分片与加锁规则

| 规则 | 内容 | 位置 |
| --- | --- | --- |
| 分片映射 | `Lock(pid)` / `Unlock(pid)` 操作 `shards[pid&63]`，同一玩家共用一把锁，不同玩家按低 6 位分片并发 | `lock_seq.go:20-22`、`lock_seq.go:34-43` |
| 成对加锁 | `LockPair(a, b)` 取 `sa = a&63`、`sb = b&63`，按分片序号升序获取：`sa < sb` 先锁 `sa` 再锁 `sb`，否则先锁 `sb` 再锁 `sa` | `lock_seq.go:50-63` |
| 同分片 | `sa == sb` 时只加锁一次 | `lock_seq.go:52-55`、`lock_seq.go:70-73` |
| 释放顺序 | `UnlockPair` 按加锁的逆序释放 | `lock_seq.go:68-81` |
| 防死锁不变量 | 两个协程以相反玩家顺序请求同一对分片时，都先取较小分片，因此不会互相等待 | `lock_seq.go:45-49`、`lock_seq_test.go:18-22` |
| 实例隔离 | 锁表由 `Engine.playerLocks` 持有，不同实例互不影响；`lockPlayer` 在 `playerLocks == nil` 时跳过 | `engine.go:78`、`engine.go:121`、`lock_seq.go:83-103`、`lock_seq_test.go:226-248` |

### 6.2 `SeqDeduper`：100 项环形窗口与顶号判定

| 规则 | 内容 | 位置 |
| --- | --- | --- |
| 参与条件 | `pid == 0` 或 `seqID == 0` 时 `CheckAndMark` 返回 false，不参与去重 | `lock_seq.go:134-137`、`engine.go:428-430` |
| 豁免消息 | 1001/1003/1005/1007 不走去重，避免重新登录重置序号后被旧窗口拦截 | `engine.go:423-428` |
| 环形淘汰 | `seen` 命中返回 true（重复包）；新值写入 `ring[pos]`，`pos = (pos+1) % 100`，若被覆盖的旧值非零则从 `seen` 删除 | `lock_seq.go:148-157` |
| 窗口语义 | `ring` 长度恒为 `SeqDedupWindowSize = 100`，与客户端 `MAX_CLIENT_RESEND_NUM` 上限一致；超出窗口的旧 `seq_id` 不再被识别为重复 | `lock_seq.go:12-15`、`lock_seq.go:113`、`lock_seq_test.go:126-133` |
| 序号推进 | `lastClientSeq` 仅在更大时更新；`BumpServerSeq` 同样只在更大时推进 `lastServerSeq` | `lock_seq.go:158-160`、`lock_seq.go:194-212` |
| 会话标记 | 登记非零客户端或服务端 seq 时置 `hasSession = true`，重启后空窗口与 `Clear` 后均返回 false | `lock_seq.go:161`、`lock_seq.go:208-210`、`lock_seq.go:223-235` |
| 顶号判定 | 重连成功条件为 `HasSession(pid) && (clientSeq > 0 || serverSeq > 0)`；否则 `Clear(pid)` 让客户端回退完整 1005 加载 | `engine.go:1280-1293` |
| 归属校验 | `clearDedupForSession` 在在线会话存在且不等于调用方时直接返回，使旧会话的 1009 无法清掉新会话窗口 | `engine.go:314-328`、`engine.go:1732-1735` |
| 清空时机 | 新会话登记后、1009 退出、断线、全新登录与重连失败均会清空窗口 | `engine.go:1181`、`engine.go:1735`、`engine.go:327`、`engine.go:1291` |

`SeqDeduper` 的所有公开方法都持有同一把 `mu`，并发登记不同 `seq_id` 时由互斥保证计数正确（`lock_seq.go:138-139`、`lock_seq.go:168-170`、`lock_seq.go:195-196`、`lock_seq_test.go:197-224`）

### 6.3 五子棋与业务锁顺序

| 锁对象 | 临界区 | 位置 |
| --- | --- | --- |
| `GomokuManager.mu` | `boards` 表读写、状态迁移、落子写盘、观战表与押注字段更新 | `gomoku.go:209-212`、`gomoku.go:552-571`、`gomoku.go:738-792` |
| `invMu` | `SocialExtState`、`ProfileExtState`、`ProgressionState` 的加载与保存 | `social_music_ext.go:103-125`、`profile_ability.go:320-323`、`r4_commission.go:114-203` |
| `chatMu` | `privChatHist` 的读快照 | `social_music_ext.go:232-234` |

扣注在 `GomokuManager.mu` 之外执行，因为 `ConsumeItem` 内部会锁 `invMu`，持棋盘锁调用会造成锁序倒置；扣费后重新取棋盘锁复核双方与状态，复核不通过时退还已扣金额（`gomoku.go:495-501`、`gomoku.go:573-594`）

发奖、广播与记账在 `m.mu` 解锁后进行；胜负状态、押注额在锁内先取局部副本，避免后续操作持有棋盘锁（`gomoku.go:776-792`、`gomoku.go:830-850`、`gomoku.go:882-886`）

委托领奖使用 `lockPlayer` 独占玩家分片，拒绝分支与成功分支都显式 `unlockPlayer`；`claimProgressionGrantLocked` 在锁内完成发货与账本写入（`r4_commission.go:259-309`）

### 6.4 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 同一玩家的关键区串行 | `lockPlayer` 按 `pid&63` 取同一分片（`lock_seq.go:34-36`、`lock_seq.go:88-92`） |
| 成对操作无跨玩家死锁 | `LockPair` 固定按分片序号升序获取，`UnlockPair` 逆序释放（`lock_seq.go:50-81`） |
| 重复 seq 不执行第二次业务副作用 | `OnPacket` 在路由前 `CheckAndMark`，命中即 `return`（`engine.go:428-435`） |
| 押注只按已落库数额结算 | `EscrowP1`/`EscrowP2` 在配对时由 `ConsumeItem` 的真实结果写入，`settleGomoku` 只读这两个字段，客户端 `coin_num` 不参与（`gomoku.go:577-582`、`gomoku.go:903-914`） |
| 任一方余额不足时不留半扣 | 第二方扣费失败后 `GrantItem` 退还第一方，双方押注记为零（`gomoku.go:510-519`） |
| 单人五连账本按自然日隔离 | `gomokuToday()` 生成 `2006-01-02` 键，日期不匹配时视为新账本（`gomoku.go:269-307`） |
| 徽章节点与等级奖励可重入不重复发 | `BadgeActiveBoxes`、`BadgePageRewarded`、`RewardedLevels` 在扣费或发货前查重（`profile_ability.go:264-272`、`profile_ability.go:485-498`、`profile_ability.go:551-560`） |

## 7. 关联测试与验收命令

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestHasFiveInRowFourDirections` | 横、竖、两条对角线四方向五连成立，四连与异色不成立 | `go test ./internal/game -run TestHasFiveInRowFourDirections -count=1` |
| `TestHasFiveInRowBoundsAndForgedBoard` | 越界坐标、空子、短棋盘与离群棋子不判五连 | `go test ./internal/game -run TestHasFiveInRowBoundsAndForgedBoard -count=1` |
| `TestSingleRewardValidation` | 4600 对短棋盘、非法 `self`、越界坐标、末子不符、伪造与全己方棋盘分别回 `BAD_REQ`/`FAIL` | `go test ./internal/game -run TestSingleRewardValidation -count=1` |
| `TestSingleRewardExtraCoin` | 使用游戏币时真实扣除成本并在 4601 返回 `extraRewards` | `go test ./internal/game -run TestSingleRewardExtraCoin -count=1` |
| `TestSingleRewardCoinAndReplayGuard` | 余额不足、同局重放与每日上限均拒绝发奖 | `go test ./internal/game -run TestSingleRewardCoinAndReplayGuard -count=1` |
| `TestOnlineFullMatch` | 4602 配对、4609 查盘、4617 开局、4611 五连与 4620/4608 结算全链路 | `go test ./internal/game -run TestOnlineFullMatch -count=1` |
| `TestOnlinePlaceStoneValidation` | 4611 对未开局、非轮次、越界与重复占位分别回错误码 | `go test ./internal/game -run TestOnlinePlaceStoneValidation -count=1` |
| `TestOnlineWatchFlow` | 4604 观战登记、4607 广播与 4610 的 `watch_players` | `go test ./internal/game -run TestOnlineWatchFlow -count=1` |
| `TestOnlineLeaveSettlement` | 4614 离开时广播 4616 并以 `Leave` 原因结算给对手 | `go test ./internal/game -run TestOnlineLeaveSettlement -count=1` |
| `TestFurnitureRemovedSettlement` | 拆家具以 `Furniture` 原因结算且不产生胜者 | `go test ./internal/game -run TestFurnitureRemovedSettlement -count=1` |
| `TestStartPlayAuthorization` | 4617 仅房内双方可开局，房外与未配对棋盘回 `StatusCode_MP_PLAYER_NOT_IN_ROOM` | `go test ./internal/game -run TestStartPlayAuthorization -count=1` |
| `TestOnlineStakeCapAndSettlement` | `coin_num` 截断到上限，余额为零时胜方只拿基础奖励 | `go test ./internal/game -run TestOnlineStakeCapAndSettlement -count=1` |
| `TestOnlineStakeEscrowedFromRealBalance` | 余额充足时双方真实扣注，结算只发基础奖励加已托管数额 | `go test ./internal/game -run TestOnlineStakeEscrowedFromRealBalance -count=1` |
| `TestGomokuNoticeContractStrict` | 4606/4607/4613/4616/4608 严格解码字段齐全，且配对后不主动下发 4610 | `go test ./internal/game -run TestGomokuNoticeContractStrict -count=1` |
| `TestGomokuNoticeWinFlagStrict` | 五连获胜时 4613 在链路携带 `is_win=true` 并触发结算 | `go test ./internal/game -run TestGomokuNoticeWinFlagStrict -count=1` |
| `TestPlayerLockTableConcurrentPair` | 同分片与交叉分片成对加锁无死锁且临界区串行 | `go test ./internal/game -run TestPlayerLockTableConcurrentPair -count=1` |
| `TestSeqDeduperZeroSeq` | 零 pid 或零 `seq_id` 不参与去重且不推进序号 | `go test ./internal/game -run TestSeqDeduperZeroSeq -count=1` |
| `TestSeqDeduperDuplicateAndEviction` | 重复 `seq_id` 判重，超出 100 项窗口后最早值被淘汰 | `go test ./internal/game -run TestSeqDeduperDuplicateAndEviction -count=1` |
| `TestSeqDeduperClearAndServerSeq` | `Clear` 清空窗口，`BumpServerSeq` 只推进更大的值 | `go test ./internal/game -run TestSeqDeduperClearAndServerSeq -count=1` |
| `TestSeqDeduperHasSession` | 会话标记随真实序号登记与清除变化，空窗口返回 false | `go test ./internal/game -run TestSeqDeduperHasSession -count=1` |
| `TestSeqDeduperConcurrent` | 多协程登记不同 `seq_id` 无数据竞争且计数正确 | `go test ./internal/game -run TestSeqDeduperConcurrent -count=1` |
| `TestPlayerLockTablesAreIndependent` | 不同锁表实例锁同一 pid 不互相阻塞 | `go test ./internal/game -run TestPlayerLockTablesAreIndependent -count=1` |
| `TestCommissionCraftProgressAndPoolReward` | 缝纫 0/6 推进、奖励池发 1000 金币、重复领奖被拦截 | `go test ./internal/game -run TestCommissionCraftProgressAndPoolReward -count=1` |
| `TestCommissionMissingConfigSkipsProgress` | 任务配置缺失时条件进度保持 0 | `go test ./internal/game -run TestCommissionMissingConfigSkipsProgress -count=1` |
| 全包竞态检查 | 在竞态检测下运行 `internal/game` 全部测试 | `go test ./internal/game -race -count=1` |

测试环境使用临时 SQLite 库与内置描述符，`net.Pipe()` 构造全双工连接，不依赖外部服务或固定端口（`gomoku_test.go:52-92`、`r4_commission_test.go:45-71`）
