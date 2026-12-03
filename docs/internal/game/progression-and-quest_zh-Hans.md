# 任务、成就、手册与祈愿

> 覆盖源码：`internal/game/progression.go`
> 核对基线：`61f2604`
> 最后核对：2026-12-04

本文描述本模块的协议、状态与领奖行为

## 1. 模块定位与职责边界

### 1.1 负责的范围

本模块实现玩家维度的任务、成就分组领奖、探索手册旗标、补给箱、角色纪念章、活动签到与战令领奖协议处理器，并把进度与已领记录聚合到 `ProgressionState`（`progression.go:1-5`、`progression.go:76-106`）。状态以单个 JSON blob 写入统一存储接口的 `player_kv`，namespace 为 `progression`，键为 `state_json`（`progression.go:25-26`、`progression.go:135`、`progression.go:248`）。模块还负责构造 `1006 PlayerMainDataRsp` 的 `quest_detail` 与 `daily_task` 快照，以及 `1718`、`1720`、`2601` 三类进度通知（`progression.go:637-671`、`progression.go:732-820`）。

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 进度状态加载与落盘 | `progression.go:108-228`、`progression.go:240-249` | 缺存档、解析失败或缺字段时按默认值补齐 |
| 任务接取、条件推进与领奖 | `progression.go:822-922`、`progression.go:927-1039` | 奖励来自 `Quest.Reward` 指向的奖励池 |
| 每日任务兑换 | `progression.go:673-730`、`progression.go:1041-1142` | 按档位扣碎片并发放道具 `125` |
| 成就分组与单条领奖 | `progression.go:1144-1341` | 奖励池 ID 取自 `AchieveQuest`，按 `Reward.RewardItemPool` 展开；缺配置时记日志并回退；账本分别为 `RewardedGroups`、`RewardedAchieves` |
| 成就进度回填与事件推进 | `progression.go:1299-1615` | 登录快照回填与 `advanceAchievements` 共用 `setAchievementProgress` |
| 手册旗标列表与解锁领奖 | `progression.go:1617-1742` | 内部状态 `0/1/2` 映射为协议 `NotReward`/`Reward` |
| 补给箱、海报图鉴与角色纪念章 | `progression.go:1744-1995` | 冷却时间、图鉴领取与纪念章索引各自独立记账 |
| 活动签到、活动任务与战令领奖 | `progression.go:1997-2351` | 签到按子配置位掩码去重，战令按等级与免费档位去重 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不实现道具发放与扣除 | 处理器调用 `GrantItem` / `ConsumeItem`（`progression.go:897`、`progression.go:1097`、`progression.go:1122`），实现不在本文件 |
| 不加载静态表 | 只读取已注入的 `e.tables`（`progression.go:284`、`progression.go:692`），加载点在 `gamedata.go:1729-1785` |
| 不管理会话与登录握手 | 请求由 `engine.go` 的 MsgID 分派进入本模块（`engine.go:654-657`、`engine.go:682-689`、`engine.go:844`） |
| 不实现祈愿树节点激活 | `2585` / `2587` 的 `handleBlessTree` / `handleBlessTreeUnlock` 在 `world_dungeon.go:2645`、`world_dungeon.go:2699`；`2602` 只负责每日兑换并发放节点所需道具 `125` |
| 不实现角色付费标记写入的扣费路径 | `MarkCharacterAchievePaid` 只同步账本（`progression.go:1864-1877`），调用点在 `shop.go:236` |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/gamedata` | 任务、成就、奖励池、活动与战令配置由 `Tables` 提供，本模块只查询 | `progression.go:284-299`、`progression.go:692-728`、`progression.go:2002-2015` |
| `internal/store` | 进度 JSON 经 `GetArchiveKV` / `SetArchiveKV` 读写，存储驱动不在本模块 | `progression.go:135`、`progression.go:248` |
| `internal/netx` | 只通过 `sess.SendJSON` 发包与 `pkt` 取参数 | `progression.go:844-851`、`progression.go:1024-1038` |
| `engine.go` | 登录快照组装处调用本模块的快照构造与成就回填 | `engine.go:1364-1365`、`engine.go:1392` |

## 2. 核心数据结构与持久化

### 2.1 `ProgressionState`（`progression.go:79-106`）

共 26 个字段，全部由 `loadProgression` 初始化（`progression.go:108-133`），JSON 反序列化后对 nil map 与定长切片做补齐（`progression.go:137-193`）

| 字段 | Go 类型 | JSON 键 | 行号 | 初值与用途 |
| --- | --- | --- | --- | --- |
| `AcceptedQuests` | `map[uint32]string` | `accepted_quests` | 80 | 空 map，保存任务状态串 |
| `QuestProgress` | `map[uint32]uint32` | `quest_progress` | 81 | 空 map，同时承载任务条件与成就进度 |
| `QuestRewarded` | `map[uint32]bool` | `quest_rewarded` | 82 | 空 map，任务领奖去重 |
| `DailyConverted` | `uint32` | `daily_converted` | 83 | 零值，当日累计兑换次数 |
| `DailyExchangeLeft` | `uint32` | `daily_exchange_left` | 84 | `10`，当日剩余兑换次数 |
| `RewardedGroups` | `map[uint32]bool` | `rewarded_groups` | 85 | 空 map，成就分组领奖去重 |
| `RewardedAchieves` | `map[uint32]bool` | `rewarded_achieves` | 86 | 空 map，单条成就领奖去重 |
| `AchieveFinishTimes` | `map[uint32]int64` | `achieve_finish_times` | 87 | 空 map，首次达标的 10 位 Unix 秒 |
| `ManualFlags` | `map[uint32]uint32` | `manual_flags` | 88 | 空 map，旗标状态 `0/1/2` |
| `SupplyNextTime` | `int64` | `supply_next_time` | 89 | 零值，补给箱下次可领的 Unix 秒 |
| `CharAchieveAwards` | `map[uint32][]uint32` | `char_achieve_awards` | 90 | 空 map，角色已领纪念章索引列表 |
| `CharAchievePaid` | `map[uint32]bool` | `char_achieve_paid` | 91 | 空 map，角色纪念章付费解锁标记 |
| `PosterIllustClaim` | `map[uint32]bool` | `poster_illust_claim` | 92 | 空 map，海报图鉴领取记录 |
| `ActivitySignRewards` | `map[uint32]uint32` | `activity_sign_rewards` | 93 | 空 map，按签到子配置 ID 存领取位掩码 |
| `ActivityQuestClaimed` | `map[string]bool` | `activity_quest_claimed` | 94 | 空 map，活动任务领奖键 |
| `ActivityLoginDayKey` | `map[uint32]string` | `activity_login_day_key` | 95 | 空 map，累计登录的日期键；读写见 `activity.go:129-151` |
| `ActivityLoginDays` | `map[uint32]uint32` | `activity_login_days` | 96 | 空 map，累计登录天数；读写见 `activity.go:147-151` |
| `BattlePassLevelClaimed` | `map[string]bool` | `battle_pass_level_claimed` | 97 | 空 map，战令等级领奖键 |
| `BattlePassQuestClaimed` | `map[string]bool` | `battle_pass_quest_claimed` | 98 | 空 map，战令任务领奖键 |
| `BattlePassLv` | `uint32` | `battle_pass_lv` | 99 | `1`，反序列化为 `0` 时重设为 `1`（`progression.go:185-187`） |
| `BattlePassExp` | `uint32` | `battle_pass_exp` | 100 | 零值，当前等级内经验 |
| `DailyExchangeDay` | `string` | `daily_exchange_day` | 101 | `time.Now().Format("2006-01-02")`，跨日重置依据 |
| `DailyBonusUsed` | `[]uint32` | `daily_bonus_used` | 102 | 长度 `dailyBonusSlotCount = 3` 的零切片 |
| `WeeklyBonusUsed` | `[]uint32` | `weekly_bonus_used` | 103 | 长度 `3` 的零切片 |
| `DailyBonusDayKey` | `string` | `daily_bonus_day_key` | 104 | 当日日期串，跨日清零日档位用量 |
| `WeeklyBonusKey` | `string` | `weekly_bonus_key` | 105 | `progressionWeekKey(time.Now())`，跨周清零周档位用量 |

### 2.2 持久化位置与重置

| 事实 | 依据 |
| --- | --- |
| `progNamespace = "progression"`，`progStoreKey = "state_json"` | `progression.go:25-26` |
| `loadProgression` 通过 `GetArchiveKV(ctx, pid, progNamespace, progStoreKey)` 读单个 JSON 字符串，`json.Unmarshal` 到 `ProgressionState` | `progression.go:134-136` |
| `saveProgression` 通过 `json.Marshal` 后调用 `SetArchiveKV(ctx, pid, progNamespace, progStoreKey, string(raw))` | `progression.go:240-249` |
| `e.store == nil` 或 `pid == 0` 时读返回默认值、写返回 `nil` | `progression.go:134`、`progression.go:241-243` |
| JSON 解析失败时保留初始化默认值，不返回错误 | `progression.go:136` |
| 26 个字段全部落在同一个 JSON blob 中，`player_kv` 内无按字段拆分的键 | `progression.go:244-248` |

跨日与跨周重置在 `loadProgression` 内完成，使用服务端时钟

| 条件 | 重置动作 | 依据 |
| --- | --- | --- |
| `DailyExchangeDay != time.Now().Format("2006-01-02")` | 更新日期串，`DailyExchangeLeft = dailyExchangeMax`，`DailyConverted = 0` | `progression.go:206-212` |
| `DailyBonusDayKey != 当日日期串` | 更新键并逐项清零 `DailyBonusUsed` | `progression.go:213-219` |
| `WeeklyBonusKey != progressionWeekKey(time.Now())` | 更新键并逐项清零 `WeeklyBonusUsed` | `progression.go:220-226` |

### 2.3 辅助结构

| 结构 | 字段 | 用途 | 依据 |
| --- | --- | --- | --- |
| `achievementBackfillSources` | `pid`、`profile *store.PlayerProfile`、`roster map[uint32]CharacterState`、`inventory map[uint32]int64`、`garden GardenState`、`areas map[uint32]AreaProgress` | 登录回填时聚合一次性存档快照，使每条条件读同一份数据 | `progression.go:1311-1321`、`progression.go:1560-1583` |

## 3. 协议与入口清单

本章列出 48 个 MsgID：22 个上行请求与 26 个下行响应/通知

### 3.1 上行请求（客户端→服务端）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1423 | PosterIllustrationListReq | 客户端→服务端 | `handlePosterIllustrationList`（`engine.go:553`） | — |
| 1425 | PosterIllustrationRewardReq | 客户端→服务端 | `handlePosterIllustrationReward`（`engine.go:555`） | `posterIllustrationId:uint32` |
| 1479 | GetCharacterAchievementListReq | 客户端→服务端 | `handleGetCharacterAchievementList`（`engine.go:569`） | `characterId:uint32` |
| 1481 | GetCharacterAchievementAwardReq | 客户端→服务端 | `handleGetCharacterAchievementAward`（`engine.go:573`） | `characterId:uint32`、`rewardIndex:uint32` |
| 1483 | GetCharacterAchievementUnlockPaymentReq | 客户端→服务端 | `handleGetCharacterAchievementUnlockPayment`（`engine.go:575`） | `characterId:uint32` |
| 1723 | AcceptQuestReq | 客户端→服务端 | `handleAcceptQuest`（`engine.go:654`） | `questId:uint32`、`questType:EQuestType` |
| 1725 | ClaimQuestRewardReq | 客户端→服务端 | `handleQuestClaimDispatch`（`engine.go:656`） | `questId:uint32`、`questType:EQuestType` |
| 1755 | GetAchieveGroupAwardReq | 客户端→服务端 | `handleGetAchieveGroupAward`（`engine.go:683`） | `groupId:uint32` |
| 1757 | GetAchieveGroupListReq | 客户端→服务端 | `handleGetAchieveGroupList`（`engine.go:685`） | — |
| 1759 | GetOneAchieveAwardReq | 客户端→服务端 | `handleGetOneAchieveAward`（`engine.go:687`） | `achieveId:uint32` |
| 1761 | GetAchieveOneGroupReq | 客户端→服务端 | `handleGetAchieveOneGroup`（`engine.go:689`） | `groupId:uint32` |
| 1803 | NpcTalkReq | 客户端→服务端 | `handleNpcTalk`（`engine.go:695`） | `id:uint32`、`talkType:NpcTalkType` |
| 1861 | ManualListReq | 客户端→服务端 | `handleManualList`（`engine.go:723`） | — |
| 1863 | ManualFlagUnlockReq | 客户端→服务端 | `handleManualFlagUnlock`（`engine.go:725`） | `flagId:uint32` |
| 1865 | ManualFlagRewardReq | 客户端→服务端 | `handleManualFlagReward`（`engine.go:727`） | `flagId:uint32` |
| 1891 | SupplyBoxInfoReq | 客户端→服务端 | `handleSupplyBoxInfo`（`engine.go:731`） | — |
| 1893 | SupplyBoxRewardReq | 客户端→服务端 | `handleSupplyBoxReward`（`engine.go:733`） | — |
| 1985 | ActivitySignInReq | 客户端→服务端 | `handleActivitySignIn`（`engine.go:773`） | `activityId:uint32`、`day:uint32` |
| 1991 | ActivityQuestRewardReq | 客户端→服务端 | `handleActivityQuestReward`（`engine.go:777`） | `activityId:uint32`、`param:uint32`、`isProgress:bool` |
| 2133 | GetActivityBattlePassLevelRewardReq | 客户端→服务端 | `handleBattlePassLevelReward`（`engine.go:799`） | `activityBattlePassId:uint32`、`level:uint32`、`isGetFreeReward:bool` |
| 2135 | GetActivityBattlePassQuestRewardReq | 客户端→服务端 | `handleBattlePassQuestReward`（`engine.go:801`） | `activityBattlePassId:uint32`、`achieveId:uint32` |
| 2602 | DailyTaskExchangeReq | 客户端→服务端 | `handleDailyTaskExchange`（`engine.go:845`） | `exchange_all:bool` |

`1725` 的分派在 `r4_commission.go:221-228`：委托类型走 `handleDelegateQuestReward`，其余走 `handleClaimQuestReward`

### 3.2 下行响应与通知（服务端→客户端）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1424 | PosterIllustrationListRsp | 服务端→客户端 | `handlePosterIllustrationList`（`progression.go:1816`） | `status`、`posterIllustrations:[]PosterIllustration` |
| 1426 | PosterIllustrationRewardRsp | 服务端→客户端 | `handlePosterIllustrationReward`（`progression.go:1847`） | `status`、`posterIllustration`、`items:[]ItemDetail` |
| 1480 | GetCharacterAchievementListRsp | 服务端→客户端 | `handleGetCharacterAchievementList`（`progression.go:1890`） | `status`、`characterId:uint32`、`hasRewardedIds:[]uint32`、`isUnlockedPayment:bool` |
| 1482 | GetCharacterAchievementAwardRsp | 服务端→客户端 | `handleGetCharacterAchievementAward`（`progression.go:1951`） | `status`、`characterId:uint32`、`rewardedIndexLst:[]uint32`、`items` |
| 1484 | GetCharacterAchievementUnlockPaymentRsp | 服务端→客户端 | `handleGetCharacterAchievementUnlockPayment`（`progression.go:1990`） | `status`、`characterId:uint32`、`isUnlock:bool` |
| 1718 | QuestNotice | 服务端→客户端 | `handleAcceptQuest`（`progression.go:848`）、`handleNpcTalk`（`progression.go:1034`） | `status`、`quests:[]Quest` |
| 1720 | AchieveNotice | 服务端→客户端 | `handleNpcTalk`（`progression.go:1028`）、`pushAchievementNotice`（`progression.go:1499`） | `status`、`achieves:[]Achieve` |
| 1724 | AcceptQuestRsp | 服务端→客户端 | `handleAcceptQuest`（`progression.go:844`） | `status`、`quest:Quest` |
| 1726 | ClaimQuestRewardRsp | 服务端→客户端 | `handleClaimQuestReward`（`progression.go:917`） | `status`、`quest`、`items:[]ItemDetail` |
| 1756 | GetAchieveGroupAwardRsp | 服务端→客户端 | `handleGetAchieveGroupAward`（`progression.go:1246`） | `status`、`rewards:[]ItemDetail` |
| 1758 | GetAchieveGroupListRsp | 服务端→客户端 | `handleGetAchieveGroupList`（`progression.go:1152`） | `status`、`rewardedGroupIdLst:[]uint32` |
| 1760 | GetOneAchieveAwardRsp | 服务端→客户端 | `handleGetOneAchieveAward`（`progression.go:1279`） | `status`、`rewards:[]ItemDetail` |
| 1762 | GetAchieveOneGroupRsp | 服务端→客户端 | `handleGetAchieveOneGroup`（`progression.go:1207`） | `status`、`isReward:bool`、`currentGroupAchieveInfo` |
| 1804 | NpcTalkRsp | 服务端→客户端 | `handleNpcTalk`（`progression.go:1024`） | `status` |
| 1862 | ManualListRsp | 服务端→客户端 | `handleManualList`（`progression.go:1662`） | `status`、`flags:[]ManualFlag` |
| 1864 | ManualFlagUnlockRsp | 服务端→客户端 | `handleManualFlagUnlock`（`progression.go:1694`） | `status`、`flag:ManualFlag` |
| 1866 | ManualFlagRewardRsp | 服务端→客户端 | `handleManualFlagReward`（`progression.go:1734`） | `status`、`flag`、`items:[]ItemDetail` |
| 1892 | SupplyBoxInfoRsp | 服务端→客户端 | `handleSupplyBoxInfo`（`progression.go:1747`） | `status`、`nextRewardTime:string` |
| 1894 | SupplyBoxRewardRsp | 服务端→客户端 | `handleSupplyBoxReward`（`progression.go:1783`） | `status`、`nextRewardTime:string`、`items` |
| 1984 | ActivitySignInDataNotice | 服务端→客户端 | `handleActivitySignIn`（`progression.go:2127`） | `status`、`info:[]PlayerActivitySignIn` |
| 1986 | ActivitySignInRsp | 服务端→客户端 | `handleActivitySignIn`（`progression.go:2121`） | `status`、`day:uint32`、`rewardId:uint32`、`rewards:[]ItemDetail` |
| 1992 | ActivityQuestRewardRsp | 服务端→客户端 | `handleActivityQuestReward`（`progression.go:2241`） | `status`、`param:uint32`、`rewardId:uint32`、`isProgress:bool`、`rewards` |
| 2134 | GetActivityBattlePassLevelRewardRsp | 服务端→客户端 | `handleBattlePassLevelReward`（`progression.go:2290`） | `status`、`rewards:[]ItemDetail` |
| 2136 | GetActivityBattlePassQuestRewardRsp | 服务端→客户端 | `handleBattlePassQuestReward`（`progression.go:2343`） | `status`、`addExp:uint32`、`currentLv:uint32`、`currentWeekExp:uint32`、`currentTotalExp:uint32`、`currentExp:uint32` |
| 2601 | DailyTaskUpdateNotice | 服务端→客户端 | `buildDailyTaskUpdateNotice`（`progression.go:651`，发点 `progression.go:1141`、`engine.go:1446`） | `status`、`tasks`、`today_converted:uint32`、`exchange_times_left:uint32`、`progress:uint32` |
| 2603 | DailyTaskExchangeRsp | 服务端→客户端 | `handleDailyTaskExchange`（`progression.go:1133`） | `status`、`rewards:[]ItemDetail`、`today_converted:uint32`、`exchange_times_left:uint32` |

### 3.3 无协议入口的内部入口

| 入口 | 调用方 | 依据 |
| --- | --- | --- |
| `loadProgression` / `saveProgression` | 各处理器与 `ext_routes.go` | `progression.go:108`、`progression.go:240` |
| `claimProgressionGrantLocked` | 各领奖处理器，调用方自行加锁 | `progression.go:267`、`progression.go:911` |
| `claimProgressionDone` | 本文件内定义，源码中未见调用点 | `progression.go:256-260` |
| `setAchievementProgress` | `handleNpcTalk`、`advanceAchievements`、`pushAchievementBackfill` | `progression.go:976`、`progression.go:1535`、`progression.go:1601` |
| `achievementGroupKnown` | `handleGetAchieveGroupAward` | `progression.go:2360` |
| `pushAchievementBackfill` | 登录主数据流程 | `engine.go:1392` |
| `advanceAchievements` | 家具摆放流程 | `garden.go:478` |
| `ActivitySignRewardMask` | 活动初始化快照 | `ext_routes.go:98` |
| `MarkCharacterAchievePaid` | 商店购买流程 | `shop.go:236` |
| `buildQuestDetailProto` / `buildPlayerDailyTaskProto` | `1006` 登录快照 | `engine.go:1364-1365` |

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Quest.Quest` | 任务 ID | `Quests` 提供 `NewType`、`QuestGroup`、`RewardID`、`IsImmedReward`；按 `QuestGroup` 生成 `NextQuestID`（`gamedata.go:1729-1768`） | `questClaimEligible` 返回 false，`1726` 回 `StatusCode_Quest_Not_Finish`（`progression.go:281-286`、`progression.go:869-871`）；`RewardID == 0` 回 `StatusCode_CFG_NOT_FOUND`（`progression.go:879-884`） |
| `Quest.ConditionSetGroup` | 条件组 ID，`Quest.ConditionSetGroupID` 关联 | 组装 `QuestConditions[questID]`（`gamedata.go:1730-1746`） | 条件列表为空时 `questClaimEligible` 只校验状态串，`buildQuestProto` 不写 `conditions`（`progression.go:291-299`、`progression.go:475-495`） |
| `Achieve.Achieve` | 成就条件 ID，分组 ID 为条件 ID 除以一万的前缀 | `Achieves` 提供 `CondType`、`Param`、`CountParam`（`gamedata.go:1769-1785`） | 单条领奖由 `achievementIDKnown` 精确校验条件编号；组领奖由 `achievementGroupKnown` 校验同前缀条件存在，否则 `1756`/`1760` 回 `StatusCode_CFG_NOT_FOUND`（`progression.go:332-338`、`progression.go:1234-1239`、`progression.go:2360-2370`） |
| `AchieveQuest.AchieveQuest` | 行 `ID`，分组编号为 `AchieveGroupID` | `AchieveQuests` 提供整组奖励池 `RewardID`，例如组 `60090000` 的 `RewardID=106` | 缺行或 `RewardID == 0` 时 `1755` 记日志并回退道具 `102 × 100`（`progression.go:1255-1297`） |
| `AchieveQuest.AchieveQuestGroup` | 行 `ID`，子表 `AchieveQuestGroupInfo.AchieveConditionID` | `AchieveRewardPools` 登记单条成就的奖励池 `RewardID`，例如 `60090011` 指向池 `103`、`60070001` 指向池 `60070001` | 缺条目或空池时 `1759` 记日志并回退道具 `102 × 20`（`progression.go:1299-1341`） |
| `Flag.Flag` | 旗标 ID 列表 | `FlagIDs` 用于存在性校验与纪念服补全（`gamedata.go:1601`） | `flagIDKnown` 返回 false，`1864`/`1866` 回 `StatusCode_CFG_NOT_FOUND`（`progression.go:306-316`、`progression.go:1673-1677`、`progression.go:1714-1717`）；补全不追加条目 |
| `Poster.Poster` | 海报图鉴 ID | `Posters` 用于列表全量下发与存在性校验（`gamedata.go:939`） | `posterIDKnown` 返回 false，`1426` 回 `StatusCode_CFG_NOT_FOUND`，列表为空（`progression.go:321-327`、`progression.go:1799-1819`、`progression.go:1833-1836`） |
| `Character.Character` | 角色 ID | `Characters` 提供 `AchieveRewardID`，`characterKnown` 校验角色（`gamedata.go:804`） | `1482` 回 `StatusCode_CharNotExist`，`1484` 回 `StatusCode_CharNotExist`（`progression.go:343-349`、`progression.go:1914-1917`、`progression.go:1969-1975`） |
| `Character.CharacterAchieveReward` | 纪念章奖励表 ID（`AchieveRewardID`，为 `0` 时回退角色 ID）；条目键为 `Num` | `FindCharacterAchieveReward` / `FindByNum` 取 `RewardItemID`、`RewardItemCount`（`gamedata.go:834`、`gamedata.go:1494-1512`） | 表或条目缺失时 `1482` 回 `StatusCode_CFG_NOT_FOUND`（`progression.go:1931-1940`） |
| `Reward.RewardPool`、`Reward.RewardItemPool` | 奖励池 ID | `PoolRewards` 展开任务奖励池，数量取配置最小值（`gamedata.go:1836-1878`） | 展开结果为空时 `1726` 回 `StatusCode_CFG_NOT_FOUND`，不发货（`progression.go:885-890`） |
| `GlobalConfig.Config` | 配置键 `DayFiveQuestBonus1/2/3` | `GlobalConfig` 的逗号分隔值，第二项解析为可用额度（`gamedata.go:1217-1233`、`progression.go:515-535`） | 缺项或解析失败记日志并保留额度 `0`，面板剩余为 `0`（`progression.go:523-533`、`progression.go:542-558`） |
| `DailyTask.DailyTaskReward` | 档位 ID，`tierID = min(converted+i+1, maxID)` | `CostItemNum` 为每次兑换的碎片花费（`progression.go:692-728`） | 表不存在、行缺失或字段非法时该次按 `20` 计（`progression.go:682`、`progression.go:693-710`、`progression.go:717-728`） |
| `BattlePass.BattlePass` | 战令 ID | `BattlePasses` 的 `Levels[].Rewards` 第一项为免费档、第二项为付费档；`DayQuestID`/`WeekQuestID`/`SeasonQuestID` 关联任务集（`gamedata.go:1235-1270`） | 战令缺失或等级不在配置中时 `2134` 回 `StatusCode_BattlePass_LevelLimit`（`progression.go:356-378`、`progression.go:2268-2272`）；`2135` 缺战令回 `StatusCode_CFG_NOT_FOUND`（`progression.go:2305-2309`） |
| `BattlePass.BattlePassQueset` | 任务集 ID（`DayQuestID`/`WeekQuestID`/`SeasonQuestID`） | `BattlePassQuesetItem.AchieveID` 与 `Exp` 决定任务经验（`progression.go:414-456`） | 表或条目未命中时回退 `battlePassFallbackQuestExp = 500`（`progression.go:48-50`、`progression.go:2326-2329`） |
| `Activity.Activity` | 活动主表 ID | `ActivityID` 关联子配置，`NewActivityType == 1` 表示签到活动（`gamedata.go:222-254`） | 活动缺失或类型不符时 `1985`/`1991` 回 `StatusCode_CFG_NOT_FOUND`（`progression.go:2002-2015`、`progression.go:2075-2079`、`progression.go:2171-2175`） |
| `ActivitySign.ActivitySign` | 签到子配置 ID（`Activity.ActivityID`） | `ActivitySignItem.Days` 与 `ActivitySignRewardItem` 决定天数与奖励（`gamedata.go:256-275`） | 子配置缺失时回 `StatusCode_CFG_NOT_FOUND`；某天配置或奖励为空时回 `StatusCode_CFG_NOT_FOUND`（`progression.go:2010-2013`、`progression.go:2052-2059`、`progression.go:2093-2097`） |
| `ActivityQuest.ActivityQuest`、`ActivityQuest.ActivityQuestReward` | 活动子配置 ID（`Activity.ActivityID`）与进度奖励表 ID（`ProgressRewardID`） | `AchieveID`、`Index`、`ConditionItemID`/`ConditionItemNum` 与奖励条目（`gamedata.go:277-322`） | 配置缺失时回 `StatusCode_CFG_NOT_FOUND`；进度条件未达标回 `StatusCode_Quest_Not_Finish`（`progression.go:2176-2181`、`progression.go:2183-2199`） |
| `Story.Story` | 故事 ID → 任务 ID | `StoryQuestIDs` 把主线请求的 Story ID 映射为真实任务 ID（`gamedata.go:1707-1716`） | 映射缺失时 `handleAcceptQuest` 保留请求中的原始 `qid`（`progression.go:831-835`） |
| `Story.StoryChapter` | 章节 ID | `StoryChapters` 提供 `quest_detail.chapters`（`gamedata.go:1717-1728`） | 无章节时 `quest_detail` 不写 `chapters` 键（`progression.go:792-799`、`progression.go:816-818`） |

`battlePassExpPerLevel = 1000` 定义在 `ext_routes.go:31`，由战令任务领奖用于升级进位（`progression.go:2332-2334`）

## 5. 关键调用链与状态机

### 5.1 任务接取、推进与领奖

接取从 `1723 AcceptQuestReq` 进入 `handleAcceptQuest`：主线类型先经 `StoryQuestIDs` 把 Story ID 换成任务 ID，随后在玩家锁内把 `AcceptedQuests[qid]` 置为 `QuestStatus_InProgress` 并落盘，回包 `1724` 与通知 `1718`（`progression.go:822-852`）。推进由 `1803 NpcTalkReq` 触发 `handleNpcTalk`：按任务 ID 升序遍历进行中任务，条件匹配后统一走 `setAchievementProgress`，全部条件达标时置 `Completed` 或按 `IsImmedReward` 置 `Finish`，并通过 `NextQuestID` 自动接取下一环（`progression.go:927-1039`）。领奖从 `1725` 经 `handleQuestClaimDispatch` 进入 `handleClaimQuestReward`：先查 `QuestRewarded` 去重与 `questClaimEligible` 资格，再展开 `Quest.Reward` 奖励池，按 grant→mark→save 闭环落账（`progression.go:854-922`、`r4_commission.go:221-228`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as store
    C->>E: 1723 AcceptQuestReq
    E->>S: saveProgression InProgress
    E-->>C: 1724 AcceptQuestRsp 与 1718 QuestNotice
    C->>E: 1803 NpcTalkReq
    E->>E: setAchievementProgress 与 NextQuestID
    E->>S: saveProgression
    E-->>C: 1804 NpcTalkRsp 与 1720 与 1718
    C->>E: 1725 ClaimQuestRewardReq
    E->>E: claimProgressionGrantLocked
    E-->>C: 1726 ClaimQuestRewardRsp
```

状态迁移口径：`AcceptedQuests[qid]` 的 `QuestStatus_InProgress` 由接取入口或面板补齐写入；`handleNpcTalk` 在条件全达标后写 `QuestStatus_Completed`，`IsImmedReward` 为真时写 `QuestStatus_Finish`；领奖成功后无论原状态都写 `QuestStatus_Finish` 并置 `QuestRewarded[qid]`（`progression.go:839`、`progression.go:1001-1012`、`progression.go:904-909`）

### 5.2 成就进度回填与推进

| 阶段 | 触发 | 处理 | 终点 | 依据 |
| --- | --- | --- | --- | --- |
| 登录存量回填 | `1005 PlayerMainDataReq` 处理接近末尾 | `pushAchievementBackfill` 聚合角色名册、背包、家园、区域与玩家档案快照 | 逐条调用 `setAchievementProgress`，变化项落盘后批量推 `1720` | `engine.go:1392`、`progression.go:1556-1615` |
| 条件类型筛选 | 回填入口 | `isAchievementBackfillCond` 只放行 8 类有明确存档来源的条件 | 其他类型不参与登录回填 | `progression.go:1288-1309`、`progression.go:1586-1592` |
| 存档取值 | `achievementBackfillValue` | 按 `CondType` 从快照计算，负数有符号计数经 `archiveCountToUint32` 裁剪 | 计算值为 `0` 的条目跳过 | `progression.go:1355-1427`、`progression.go:1597-1600` |
| 家具摆放事件 | `handlePlaceFurniture` 成功 | `advanceAchievements(sess, pid, achieveCondPlacingFurniture0, nil, 1)` | 按条件类型与参数匹配后累加并推 `1720` | `garden.go:478`、`progression.go:1510-1549` |
| 进度写入 | `setAchievementProgress` | 先钳到 `CountParam` 上限，仅在新值高于旧值时写 `QuestProgress` | 首次达标写 `AchieveFinishTimes[cond.ID] = time.Now().Unix()` | `progression.go:1429-1464` |

组领奖从 `1755 GetAchieveGroupAwardReq` 进入 `handleGetAchieveGroupAward`，先按 `RewardedGroups[gid]` 去重，再用 `achievementGroupKnown` 按 `id/10000 == gid/10000` 校验分组前缀，通过后按 `AchieveQuest.AchieveQuest.RewardID` 展开奖励池并发货，例如鸳鸯锅组 `60090000` 的池 `106` 发放招募券 `104 × 1`；缺表或空池时记日志并回退 `102 × 100`（`progression.go:1224-1297`、`progression.go:2418-2428`）。单条成就 `1759` 由 `achievementIDKnown` 精确校验条件编号，再按 `AchieveQuestGroupInfo.RewardID` 展开奖励池，多数条目池 `103` 发放星石 `102 × 5`，`60070001` 等池发放 `102 × 60`，缺配置时回退 `102 × 20`（`progression.go:1299-1341`）。

`pushAchievementBackfill` 在档案读取失败时改用 `loadOrCreateProfile(pid, name)` 补建，使队长等级条件不因读档失败被跳过（`progression.go:1567-1583`）

### 5.3 手册标记

| 请求 | 入口 | 关键分支 | 落盘与回包 |
| --- | --- | --- | --- |
| `1861 ManualListReq` | `handleManualList`（`progression.go:1629`） | 先复制 `ManualFlags`；`e.cfg == nil` 或 `MemorialMode` 为真时把 `FlagIDs` 中缺失项填为 `1` | 只组装本次响应的 `statuses`，不调用 `saveProgression`；`1862` 按 `flagId` 升序下发（`progression.go:1632-1666`） |
| `1863 ManualFlagUnlockReq` | `handleManualFlagUnlock`（`progression.go:1668`） | `flagIDKnown` 校验；状态已是 `1` 或 `2` 时回重复；否则置 `1` | 在玩家锁内 `saveProgression`，`1864` 回 `Reward`（`progression.go:1679-1701`） |
| `1865 ManualFlagRewardReq` | `handleManualFlagReward`（`progression.go:1703`） | 状态 `2` 回重复；状态不为 `1` 回 `StatusCode_MANUAL_NOT_UNLOCK` | `claimProgressionGrantLocked` 发放道具 `102` × `50` 并把状态置 `2`，`1866` 回包（`progression.go:1714-1742`） |

`manualRewardStatus` 把内部状态 `0` 映射为 `NotReward`，`1` 与 `2` 都映射为 `Reward`（`progression.go:1617-1627`）

### 5.4 纪念章领奖

| 请求 | 入口 | 关键分支 | 落盘与回包 |
| --- | --- | --- | --- |
| `1479 GetCharacterAchievementListReq` | `handleGetCharacterAchievementList`（`progression.go:1879`） | `paid` 取 `CharAchievePaid[cid]`，为假时再读 `loadCharacters(pid)[cid].IsUnlockPayment` | 只读，不写盘；`1480` 回 `hasRewardedIds` 与 `isUnlockedPayment`（`progression.go:1884-1895`） |
| `1481 GetCharacterAchievementAwardReq` | `handleGetCharacterAchievementAward`（`progression.go:1898`） | `characterKnown` 校验；`CharAchieveAwards[cid]` 含 `rewardIndex` 时回重复；按 `AchieveRewardID`（为 `0` 回退 `cid`）查配置并 `FindByNum(idx)` | `claimProgressionGrantLocked` 发放 `RewardItemID × RewardItemCount`，`mark` 追加 `idx` 到 `CharAchieveAwards[cid]`，`1482` 回包（`progression.go:1914-1956`） |
| `1483 GetCharacterAchievementUnlockPaymentReq` | `handleGetCharacterAchievementUnlockPayment`（`progression.go:1959`） | `characterKnown` 校验；已付费回重复，否则置 `CharAchievePaid[cid] = true` | 玩家锁内 `saveProgression`，`1484` 回 `isUnlock: true`（`progression.go:1964-1995`） |

商店购买成功后调用 `MarkCharacterAchievePaid(pid, charID)` 同步账本，该函数在已标记时直接返回，避免重复购买覆盖并发进度（`progression.go:1857-1877`、`shop.go:235-236`）

### 5.5 祈愿树兑换

`2602 DailyTaskExchangeReq` 进入 `handleDailyTaskExchange` 后，先按 `DailyExchangeLeft` 判断剩余次数，再由 `dailyTaskExchangeCosts(st.DailyConverted, st.DailyExchangeLeft)` 算出逐次花费；`exchange_all` 为真时从背包道具 `124` 的余额逐档累加可支付次数，为假时只兑一次并校验首档花费（`progression.go:1041-1094`）。扣费成功后先持久化兑换计数，再发放道具 `125`（祈愿石），任一写盘或发货失败都回滚计数与碎片（`progression.go:1095-1131`）。成功后除 `2603` 外补推一包 `2601`，用于同步客户端的每日任务模型（`progression.go:1139-1142`）

```mermaid
graph TD
    a_exchange_req[2602 DailyTaskExchangeReq] --> b_exchange[handleDailyTaskExchange]
    b_exchange --> c_cost[dailyTaskExchangeCosts]
    c_cost --> d_consume[ConsumeItem 124]
    d_consume --> e_save[saveProgression 兑换次数]
    e_save --> f_grant[GrantItem 125]
    f_grant --> g_rsp[2603 DailyTaskExchangeRsp]
    f_grant --> h_notice[2601 DailyTaskUpdateNotice]
```

`2602` 产出的道具 `125` 是祈愿树节点激活的消耗物：主表 `118` 的根节点配置为 `CostItemID = 125`、`CostCount = 10`（`r4_wishtree_test.go:48-51`）。节点激活本身由 `2585` / `2587` 处理，不在本模块内（`world_dungeon.go:2645`、`world_dungeon.go:2699`）

## 6. 并发、锁顺序与不变量

### 6.1 锁对象与加锁边界

| 锁 | 定义 | 保护对象 | 依据 |
| --- | --- | --- | --- |
| `PlayerLockTable` | 64 把 `sync.Mutex`，按 `pid&63` 索引 | 同一玩家的进度读写与领奖账本 | `lock_seq.go:17-35`、`lock_seq.go:88-103` |
| `invMu` | `sync.Mutex` | 成就进度的读改写与背包等共享状态 | `engine.go:89`、`progression.go:1514-1547` |

在玩家锁内执行的入口：`handleAcceptQuest`（`progression.go:837-841`）、`handleClaimQuestReward`（`progression.go:859-916`）、`handleManualFlagUnlock`（`progression.go:1679-1681`）、`handleManualFlagReward`（`progression.go:1708-1733`）、`handleSupplyBoxReward`（`progression.go:1758-1782`）、`handlePosterIllustrationReward`（`progression.go:1827-1846`）、`handleGetCharacterAchievementAward`（`progression.go:1904-1950`）、`handleGetCharacterAchievementUnlockPayment`（`progression.go:1964-1965`）、`handleActivitySignIn`（`progression.go:2082-2120`）、`handleActivityQuestReward`（`progression.go:2155-2240`）、`handleBattlePassLevelReward`（`progression.go:2262-2289`）、`handleDailyTaskExchange`（`progression.go:1046-1047`）、`ActivitySignRewardMask`（`progression.go:2042-2044`）

在 `invMu` 内执行的入口：`handleNpcTalk`（`progression.go:936-1021`）、`advanceAchievements`（`progression.go:1514-1547`）、`pushAchievementBackfill`（`progression.go:1584-1613`）。`advanceAchievements` 的注释要求调用方不持有 `invMu`（`progression.go:1505-1509`）；`setAchievementProgress` 自身不加锁，由调用方保证串行（`progression.go:1429-1433`）

`handleDailyTaskExchange` 在持有玩家锁时调用会自取 `invMu` 的 `ConsumeItem` 与 `GrantItem`，因此本模块的锁顺序为玩家锁先于 `invMu`（`progression.go:1097`、`progression.go:1122`，`characters.go:768`、`gomoku.go:500` 记录了 `ConsumeItem` 内部加 `invMu` 的约束）。本文件的处理器中没有出现先持 `invMu` 再取玩家锁的路径

### 6.2 `claimProgressionGrantLocked` 闭环

| 步骤 | 动作 | 依据 |
| --- | --- | --- |
| 前置条件 | 调用方已持有玩家锁 | `progression.go:262-267` |
| 1 | 执行 `grant()`，失败时直接返回错误，不写账本 | `progression.go:268-270` |
| 2 | 执行 `mark()` 修改内存中的账本字段 | `progression.go:271` |
| 3 | `saveProgression(pid, *st)` 落盘，失败返回错误 | `progression.go:272` |
| 失败处理 | 调用方解锁并回 `StatusCode_SYS_ERR` | 例如 `progression.go:911-915`、`progression.go:1241-1243` |

`claimProgressionDone`（`progression.go:256-260`）封装了加锁与上述闭环，本文件内的领奖处理器直接调用 `claimProgressionGrantLocked` 并自行加解锁

`claimProgressionDone` 是未导出方法，`internal/game` 内未见调用点

### 6.3 领奖幂等去重键

| 领域 | 去重载体 | 键或判定 | 依据 |
| --- | --- | --- | --- |
| 任务 | `QuestRewarded` | `qid`，命中即回重复 | `progression.go:865-868` |
| 成就分组 | `RewardedGroups` | `gid` | `progression.go:1230-1233` |
| 单条成就 | `RewardedAchieves` | `aid` | `progression.go:1263-1266` |
| 手册解锁 | `ManualFlags` | 状态为 `1` 或 `2` 即回重复 | `progression.go:1682-1687` |
| 手册领奖 | `ManualFlags` | 状态为 `2` 回重复，不为 `1` 回未解锁 | `progression.go:1718-1727` |
| 海报图鉴 | `PosterIllustClaim` | `id` | `progression.go:1837-1840` |
| 补给箱 | `SupplyNextTime` | `now.Unix() < st.SupplyNextTime` 回重复 | `progression.go:1755-1770` |
| 角色纪念章 | `CharAchieveAwards` | 列表含 `rewardIndex` | `progression.go:1918-1923` |
| 角色付费 | `CharAchievePaid` | `cid`；`MarkCharacterAchievePaid` 已标记时提前返回 | `progression.go:1872-1874`、`progression.go:1976-1983` |
| 活动签到 | `ActivitySignRewards` | `rewardID & (1 << day)`，掩码键为子配置 `config.ID` | `progression.go:2084-2101`、`progression.go:2112-2114` |
| 活动任务 | `ActivityQuestClaimed` | `claimProgressionKey(activityID, param, progressFlag)` | `progression.go:2149-2164` |
| 战令等级 | `BattlePassLevelClaimed` | `claimProgressionKey(bpID, level, freeFlag)` | `progression.go:2256-2275` |
| 战令任务 | `BattlePassQuestClaimed` | `claimProgressionKey(bpID, achieveID)` | `progression.go:2314-2325` |

`claimProgressionKey` 用 `:` 连接十进制数值字段，返回可直接作为 JSON 对象键的字符串（`progression.go:461-467`）

### 6.4 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 发货成功才写领奖账本 | `claimProgressionGrantLocked` 中 `mark()` 位于 `grant()` 成功之后（`progression.go:268-272`） |
| 写盘失败回 `StatusCode_SYS_ERR`，账本不静默生效 | `saveProgression` 的错误由调用方转成系统错误回包（`progression.go:911-915`、`progression.go:1115-1118`） |
| 同一玩家并发领奖不重复发放 | 去重检查与 grant→mark→save 处于同一玩家锁临界区（`progression.go:859-916`、`progression.go:1224-1245`） |
| 兑换计数先落盘再发货，失败可回退 | 旧值 `oldLeft`/`oldConv` 保存后先写盘，发货失败时回滚并再次写盘（`progression.go:1111-1130`） |
| 已用档位超过额度时面板剩余不出现下溢 | `dailyQuestBonusPayload` 仅在 `quotas[i] > usedCount` 时做减法（`progression.go:542-552`） |
| 成就进度只增不减 | `setAchievementProgress` 在新值不高于旧值时返回 `false`，不修改存档（`progression.go:1448-1451`） |
| 成就完成时间只在首次达标写入 | 仅当 `AchieveFinishTimes[cond.ID] == 0` 时赋当前秒（`progression.go:1455-1462`） |

## 7. 关联测试与验收命令

测试文件均位于 `internal/game/`，包名为 `game`，使用 `net.Pipe` 会话、临时 SQLite 库与 descriptor 严格编解码（`progression_test.go:7-85`）

### 7.1 `progression_test.go`（963 行，17 个顶层测试）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestActivitySignInRejectsReplay` | 第 1 天掩码 `2`、重复领取回 `StatusCode_REPEAT_GET_REWARD` 且掩码不变，不同子配置独立 | `go test ./internal/game -run TestActivitySignInRejectsReplay -count=1` |
| `TestBattlePassAndAchievementRejectReplay` | `2133`/`2135`/`1759` 三类领奖重复请求被账本拒绝 | `go test ./internal/game -run TestBattlePassAndAchievementRejectReplay -count=1` |
| `TestBattlePassLevelRewardUsesConfiguredTier` | 免费档取 `BattlePassReward` 第一项、付费档取第二项 | `go test ./internal/game -run TestBattlePassLevelRewardUsesConfiguredTier -count=1` |
| `TestBattlePassLevelRewardFallsBackWithoutTier` | 档位缺失回退道具 `102 × 100` | `go test ./internal/game -run TestBattlePassLevelRewardFallsBackWithoutTier -count=1` |
| `TestBattlePassQuestExpUsesConfig` | 经验取 `BattlePassQuesetItem.Exp`，写入回包并升级进位 | `go test ./internal/game -run TestBattlePassQuestExpUsesConfig -count=1` |
| `TestBattlePassQuestExpFallsBackWithoutConfig` | 未命中任务集时回退 `500` 经验 | `go test ./internal/game -run TestBattlePassQuestExpFallsBackWithoutConfig -count=1` |
| `TestSupplyBoxRejectsCooldownReplay` | 补给箱首领成功、冷却期内重复领取被拒 | `go test ./internal/game -run TestSupplyBoxRejectsCooldownReplay -count=1` |
| `TestPosterIllustrationStrictDescriptorEncoding` | `1426` 字段与 descriptor 一致且无陈旧字段，`1424` 按 ID 升序全量下发 | `go test ./internal/game -run TestPosterIllustrationStrictDescriptorEncoding -count=1` |
| `TestManualListMemorialModeFillsFlagsWithoutPersisting` | 纪念服补全全部旗标且不写账，非纪念服只返回存档条目 | `go test ./internal/game -run TestManualListMemorialModeFillsFlagsWithoutPersisting -count=1` |
| `TestManualFlagUnlockAndRewardUseRewardStatus` | `1864`/`1866` 嵌套 `flag.status` 使用 `Reward` | `go test ./internal/game -run TestManualFlagUnlockAndRewardUseRewardStatus -count=1` |
| `TestDailyExchangePushesDailyTaskUpdateNotice` | `2602` 成功后额外推送 `2601` 且计数来自账本 | `go test ./internal/game -run TestDailyExchangePushesDailyTaskUpdateNotice -count=1` |
| `TestCharacterAchievementAwardConfigDriven` | `1481` 按配置发奖、重复索引回重复、未知索引回未找到 | `go test ./internal/game -run TestCharacterAchievementAwardConfigDriven -count=1` |
| `TestDailyExchangeUsesTieredCost` | 单次 `2602` 按当前档位扣 `60` 并推进兑换次数 | `go test ./internal/game -run TestDailyExchangeUsesTieredCost -count=1` |
| `TestDailyExchangeAllSumsTieredCosts` | `exchange_all` 逐档扣费，`320` 碎片兑五次后余额为零 | `go test ./internal/game -run TestDailyExchangeAllSumsTieredCosts -count=1` |
| `TestDailyExchangeTierCapsAtMaxID` | 累计次数超过最大档位 ID 后沿用最后一档费用 | `go test ./internal/game -run TestDailyExchangeTierCapsAtMaxID -count=1` |
| `TestDailyExchangeFlatCostWithoutDailyTaskSheet` | 显式缺 `DailyTask` 表时回退固定 `20` 碎片 | `go test ./internal/game -run TestDailyExchangeFlatCostWithoutDailyTaskSheet -count=1` |
| `TestCharacterAchievementListReadsLegacyUnlockFlag` | 旧存档仅有角色付费标记时 `1480` 仍返回已解锁 | `go test ./internal/game -run TestCharacterAchievementListReadsLegacyUnlockFlag -count=1` |

### 7.2 `achievement_progress_test.go`（577 行，7 个顶层测试）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestLoginBackfillPushesPlayerLevelAchievements` | 50 级登录后回填各等级档成就，访客家具不计入家具成就 | `go test ./internal/game -run TestLoginBackfillPushesPlayerLevelAchievements -count=1` |
| `TestPlacingFurnitureAdvancesAchievement` | 每次摆放推进条件并推 `1720`，第五次达到 `5/5` | `go test ./internal/game -run TestPlacingFurnitureAdvancesAchievement -count=1` |
| `TestAchievementGroupPanelReturnsPersistedProgress` | `1762` 返回分组内持久化进度与完成时间 | `go test ./internal/game -run TestAchievementGroupPanelReturnsPersistedProgress -count=1` |
| `TestAchievementGroupAwardUsesGroupPrefix` | 组内条件满进度后 `1755` 按分组前缀领奖成功且只发一次，按池 `106` 发招募券 `104 × 1`，未知分组回 `StatusCode_CFG_NOT_FOUND` 且不写账本 | `go test ./internal/game -run TestAchievementGroupAwardUsesGroupPrefix -count=1` |
| `TestSetAchievementProgressRecordsFinishTime` | 首次达标写秒级完成时间，重复调用不覆盖，`CountParam == 0` 按一次达标 | `go test ./internal/game -run TestSetAchievementProgressRecordsFinishTime -count=1` |
| `TestAchievementGroupFinishTimesFallBackForOldSaves` | 老存档完成时间用当前秒兜底，有记录时回显原值 | `go test ./internal/game -run TestAchievementGroupFinishTimesFallBackForOldSaves -count=1` |
| `TestNpcTalkRecordsAchievementFinishTime` | `1803` 推进条件走统一入口并记录完成时间 | `go test ./internal/game -run TestNpcTalkRecordsAchievementFinishTime -count=1` |
| `TestAchieveRewardsFollowClientConfig` | 示例分组与单条成就按 `AchieveQuest` 的池 `106`/`103`/`60070001`/`60080172` 发奖，数量分别为 `1`/`5`/`60`/`100` | `go test ./internal/game -run TestAchieveRewardsFollowClientConfig -count=1` |
| `TestAchieveRewardsFallBackWithoutConfig` | `AchieveQuest` 缺行时 `1755` 回退 `102 × 100`、`1759` 回退 `102 × 20` 且仍写账本 | `go test ./internal/game -run TestAchieveRewardsFallBackWithoutConfig -count=1` |

### 7.3 `r4_quest_test.go`（471 行，4 个顶层测试）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestQuestPanelDataStrictDecode` | `1006`/`1718`/`2601` 的任务面板字段与 descriptor 严格匹配，事件任务条数受 `eventQuestPanelLimit` 约束 | `go test ./internal/game -run TestQuestPanelDataStrictDecode -count=1` |
| `TestQuestRewardUsesConfiguredRewardPool` | `1725` 按 `Quest.RewardID` 展开奖励池发货，重复领取回重复 | `go test ./internal/game -run TestQuestRewardUsesConfiguredRewardPool -count=1` |
| `TestQuestRewardRejectsMissingRewardConfig` | 奖励池缺失时回 `StatusCode_CFG_NOT_FOUND` 且不发道具 | `go test ./internal/game -run TestQuestRewardRejectsMissingRewardConfig -count=1` |
| `TestQuestDailyTaskNoticeCountsWishTreeTasks` | `2601` 的 `progress` 统计 `NewType == 7` 与 `NewType == 4` 已领奖任务 | `go test ./internal/game -run TestQuestDailyTaskNoticeCountsWishTreeTasks -count=1` |

### 7.4 `r4_signin_test.go`（265 行，5 个顶层测试）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestActivitySignInUsesConfiguredRewardsAndMask` | 配置奖励发货、掩码持久化、`1984` 通知与越界状态码 | `go test ./internal/game -run TestActivitySignInUsesConfiguredRewardsAndMask -count=1` |
| `TestActivitySignInDay31UsesHighMaskBit` | 第 31 天使用 `uint32(1) << 31` 且回包保持无符号 | `go test ./internal/game -run TestActivitySignInDay31UsesHighMaskBit -count=1` |
| `TestActivitySignTotalDaysUsesRenderedItemCount` | 总天数取 `ActivitySignItem` 列表长度而非最大天序号 | `go test ./internal/game -run TestActivitySignTotalDaysUsesRenderedItemCount -count=1` |
| `TestActivitySignInUsesServerIndependentTotalDays` | 总天数不随活动开放窗口变化 | `go test ./internal/game -run TestActivitySignInUsesServerIndependentTotalDays -count=1` |
| `TestActivitySignInSharesMaskAcrossMainActivities` | 共享同一子配置的主活动之间掩码互通且不重复发货 | `go test ./internal/game -run TestActivitySignInSharesMaskAcrossMainActivities -count=1` |

### 7.5 `r4_wishtree_test.go`（219 行，7 个顶层测试）

本文件验证的是祈愿树节点激活（`2585`/`2587`，实现在 `world_dungeon.go:2645`、`world_dungeon.go:2699`），与 `2602` 通过道具 `125` 形成经济闭环，不直接覆盖 `progression.go` 的处理器

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestR4BlessTreeConfigUsesMainSheetAndTimeWindow` | 主表行数、时间窗与根节点 `CostItemID = 125` | `go test ./internal/game -run TestR4BlessTreeConfigUsesMainSheetAndTimeWindow -count=1` |
| `TestR4BlessTreeNoticeSeedsOnlyOpenRoots` | `2584` 只为开放树补根节点 | `go test ./internal/game -run TestR4BlessTreeNoticeSeedsOnlyOpenRoots -count=1` |
| `TestR4BlessTreeUnlockRejectsMissingOrClosedConfig` | 缺配置或关闭时间窗时的拒绝分支 | `go test ./internal/game -run TestR4BlessTreeUnlockRejectsMissingOrClosedConfig -count=1` |
| `TestR4BlessTreeReqSeedsConfiguredRoot` | `2585` 按配置补根节点 | `go test ./internal/game -run TestR4BlessTreeReqSeedsConfiguredRoot -count=1` |
| `TestR4BlessTreeUnlockMissingConfigGrantsNothing` | 缺配置不发奖 | `go test ./internal/game -run TestR4BlessTreeUnlockMissingConfigGrantsNothing -count=1` |
| `TestR4BlessTreeUnlockChecksWindowBeforeSpending` | 时间窗校验先于扣费 | `go test ./internal/game -run TestR4BlessTreeUnlockChecksWindowBeforeSpending -count=1` |
| `TestR4BlessTreeUnlockSpendsConfiguredCurrency` | 按配置货币与数量扣费 | `go test ./internal/game -run TestR4BlessTreeUnlockSpendsConfiguredCurrency -count=1` |

### 7.6 批量验收命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game -run 'TestActivitySignIn|TestDailyExchange|TestQuestReward|TestManual|TestBattlePass|TestAchieve|TestLoginBackfill|TestSetAchievementProgress|TestNpcTalk|TestSupplyBox|TestPosterIllustration|TestCharacterAchievement' -count=1` | 运行本模块相关测试 |
| `go test ./internal/game -v` | 运行该包全部测试 |
| `go test ./internal/game -race -v` | 在竞态检测下运行该包全部测试 |

测试用 SQLite 库由 `t.TempDir()` 提供，协议数据来自内置 descriptor（`progression_test.go:40-60`），无需外部服务或固定端口
