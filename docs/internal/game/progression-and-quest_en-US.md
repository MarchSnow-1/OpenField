# Quests, Achievements, Manuals, and Blessings

> Source files: `internal/game/progression.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-04

This document describes the protocol, state, and reward-claim behavior of this module

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

This module implements the protocol handlers for player-scoped quests, achievement group rewards, exploration manual flags, supply boxes, character commemorative medals, event sign-ins, and battle pass rewards, and aggregates progress and claimed records into `ProgressionState` (`progression.go:1-5`, `progression.go:76-106`). The state is written as a single JSON blob into the `player_kv` of the unified storage interface, with namespace `progression` and key `state_json` (`progression.go:25-26`, `progression.go:135`, `progression.go:248`). The module also builds the `quest_detail` and `daily_task` snapshots for `1006 PlayerMainDataRsp`, as well as the three progress notifications `1718`, `1720`, and `2601` (`progression.go:637-671`, `progression.go:732-820`).

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Progress state loading and persistence | `progression.go:108-228`, `progression.go:240-249` | When the archive is missing, parsing fails, or fields are missing, default values are filled in |
| Quest acceptance, condition advancement, and reward claiming | `progression.go:822-922`, `progression.go:927-1039` | Rewards come from the reward pool pointed to by `Quest.Reward` |
| Daily quest exchange | `progression.go:673-730`, `progression.go:1041-1142` | Consumes fragments by tier and grants item `125` |
| Achievement group and individual reward claiming | `progression.go:1144-1341` | Reward pool IDs come from `AchieveQuest` and expand through `Reward.RewardItemPool`; missing config is logged and falls back; the ledgers are `RewardedGroups` and `RewardedAchieves` |
| Achievement progress backfill and event advancement | `progression.go:1299-1615` | Login snapshot backfill and `advanceAchievements` share `setAchievementProgress` |
| Manual flag list and unlock rewards | `progression.go:1617-1742` | Internal states `0/1/2` map to the protocol values `NotReward`/`Reward` |
| Supply boxes, poster pictorial books, and character commemorative medals | `progression.go:1744-1995` | Cooldown times, pictorial book claims, and commemorative medal indices are each tracked separately |
| Event sign-ins, event quests, and battle pass rewards | `progression.go:1997-2351` | Sign-ins deduplicate by sub-configuration bitmask; battle passes deduplicate by level and free tier |

### 1.2 Scope of Non-Responsibility

| Non-Responsibility | Basis |
| --- | --- |
| Does not implement item granting and consumption | Handlers call `GrantItem` / `ConsumeItem` (`progression.go:897`, `progression.go:1097`, `progression.go:1122`); the implementations are not in this file |
| Does not load static tables | Only reads the injected `e.tables` (`progression.go:284`, `progression.go:692`); the loading point is at `gamedata.go:1729-1785` |
| Does not manage sessions and login handshakes | Requests enter this module through MsgID dispatch in `engine.go` (`engine.go:654-657`, `engine.go:682-689`, `engine.go:844`) |
| Does not implement wishing tree node activation | The `handleBlessTree` / `handleBlessTreeUnlock` for `2585` / `2587` are at `world_dungeon.go:2645`, `world_dungeon.go:2699`; `2602` only handles the daily exchange and grants item `125` required by nodes |
| Does not implement the payment deduction path for writing character paid flags | `MarkCharacterAchievePaid` only syncs the ledger (`progression.go:1864-1877`); the call site is at `shop.go:236` |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/gamedata` | Quest, achievement, reward pool, event, and battle pass configurations are provided by `Tables`; this module only queries them | `progression.go:284-299`, `progression.go:692-728`, `progression.go:2002-2015` |
| `internal/store` | Progress JSON is read and written via `GetArchiveKV` / `SetArchiveKV`; the storage driver is not in this module | `progression.go:135`, `progression.go:248` |
| `internal/netx` | Only sends packets through `sess.SendJSON` and retrieves parameters through `pkt` | `progression.go:844-851`, `progression.go:1024-1038` |
| `engine.go` | Calls this module's snapshot construction and achievement backfill during login snapshot assembly | `engine.go:1364-1365`, `engine.go:1392` |

## 2. Core Data Structures and Persistence

### 2.1 `ProgressionState` (`progression.go:79-106`)

There are 26 fields in total, all initialized by `loadProgression` (`progression.go:108-133`); after JSON deserialization, nil maps and fixed-length slices are filled in (`progression.go:137-193`)

| Field | Go Type | JSON Key | Line | Initial Value and Purpose |
| --- | --- | --- | --- | --- |
| `AcceptedQuests` | `map[uint32]string` | `accepted_quests` | 80 | Empty map, stores quest status strings |
| `QuestProgress` | `map[uint32]uint32` | `quest_progress` | 81 | Empty map, carries both quest conditions and achievement progress |
| `QuestRewarded` | `map[uint32]bool` | `quest_rewarded` | 82 | Empty map, deduplicates quest reward claims |
| `DailyConverted` | `uint32` | `daily_converted` | 83 | Zero value, cumulative exchange count for the current day |
| `DailyExchangeLeft` | `uint32` | `daily_exchange_left` | 84 | `10`, remaining exchange count for the current day |
| `RewardedGroups` | `map[uint32]bool` | `rewarded_groups` | 85 | Empty map, deduplicates achievement group reward claims |
| `RewardedAchieves` | `map[uint32]bool` | `rewarded_achieves` | 86 | Empty map, deduplicates individual achievement reward claims |
| `AchieveFinishTimes` | `map[uint32]int64` | `achieve_finish_times` | 87 | Empty map, 10-digit Unix seconds of first completion |
| `ManualFlags` | `map[uint32]uint32` | `manual_flags` | 88 | Empty map, flag states `0/1/2` |
| `SupplyNextTime` | `int64` | `supply_next_time` | 89 | Zero value, Unix seconds when the supply box can next be claimed |
| `CharAchieveAwards` | `map[uint32][]uint32` | `char_achieve_awards` | 90 | Empty map, list of commemorative medal indices already claimed by characters |
| `CharAchievePaid` | `map[uint32]bool` | `char_achieve_paid` | 91 | Empty map, paid-unlock flags for character commemorative medals |
| `PosterIllustClaim` | `map[uint32]bool` | `poster_illust_claim` | 92 | Empty map, poster pictorial book claim records |
| `ActivitySignRewards` | `map[uint32]uint32` | `activity_sign_rewards` | 93 | Empty map, stores claim bitmasks by sign-in sub-configuration ID |
| `ActivityQuestClaimed` | `map[string]bool` | `activity_quest_claimed` | 94 | Empty map, event quest reward claim keys |
| `ActivityLoginDayKey` | `map[uint32]string` | `activity_login_day_key` | 95 | Empty map, date key for cumulative login; reads and writes are at `activity.go:129-151` |
| `ActivityLoginDays` | `map[uint32]uint32` | `activity_login_days` | 96 | Empty map, cumulative login days; reads and writes are at `activity.go:147-151` |
| `BattlePassLevelClaimed` | `map[string]bool` | `battle_pass_level_claimed` | 97 | Empty map, battle pass level reward claim keys |
| `BattlePassQuestClaimed` | `map[string]bool` | `battle_pass_quest_claimed` | 98 | Empty map, battle pass quest reward claim keys |
| `BattlePassLv` | `uint32` | `battle_pass_lv` | 99 | `1`, reset to `1` when deserialized as `0` (`progression.go:185-187`) |
| `BattlePassExp` | `uint32` | `battle_pass_exp` | 100 | Zero value, experience within the current level |
| `DailyExchangeDay` | `string` | `daily_exchange_day` | 101 | `time.Now().Format("2006-01-02")`, basis for cross-day reset |
| `DailyBonusUsed` | `[]uint32` | `daily_bonus_used` | 102 | Zero slice of length `dailyBonusSlotCount = 3` |
| `WeeklyBonusUsed` | `[]uint32` | `weekly_bonus_used` | 103 | Zero slice of length `3` |
| `DailyBonusDayKey` | `string` | `daily_bonus_day_key` | 104 | Date string for the current day, used to clear daily tier usage when the day changes |
| `WeeklyBonusKey` | `string` | `weekly_bonus_key` | 105 | `progressionWeekKey(time.Now())`, used to clear weekly tier usage when the week changes |

### 2.2 Persistence Location and Reset

| Fact | Basis |
| --- | --- |
| `progNamespace = "progression"`, `progStoreKey = "state_json"` | `progression.go:25-26` |
| `loadProgression` reads a single JSON string via `GetArchiveKV(ctx, pid, progNamespace, progStoreKey)` and `json.Unmarshal` into `ProgressionState` | `progression.go:134-136` |
| `saveProgression` calls `SetArchiveKV(ctx, pid, progNamespace, progStoreKey, string(raw))` after `json.Marshal` | `progression.go:240-249` |
| When `e.store == nil` or `pid == 0`, reads return default values and writes return `nil` | `progression.go:134`, `progression.go:241-243` |
| When JSON parsing fails, initialized default values are kept and no error is returned | `progression.go:136` |
| All 26 fields are stored in the same JSON blob; there are no per-field keys in `player_kv` | `progression.go:244-248` |

Cross-day and cross-week resets are performed within `loadProgression`, using the server clock

| Condition | Reset Action | Basis |
| --- | --- | --- |
| `DailyExchangeDay != time.Now().Format("2006-01-02")` | Update the date string, set `DailyExchangeLeft = dailyExchangeMax` and `DailyConverted = 0` | `progression.go:206-212` |
| `DailyBonusDayKey != the current date string` | Update the key and clear `DailyBonusUsed` item by item | `progression.go:213-219` |
| `WeeklyBonusKey != progressionWeekKey(time.Now())` | Update the key and clear `WeeklyBonusUsed` item by item | `progression.go:220-226` |

### 2.3 Auxiliary Structures

| Structure | Fields | Purpose | Basis |
| --- | --- | --- | --- |
| `achievementBackfillSources` | `pid`, `profile *store.PlayerProfile`, `roster map[uint32]CharacterState`, `inventory map[uint32]int64`, `garden GardenState`, `areas map[uint32]AreaProgress` | Aggregates a one-time archive snapshot during login backfill so that each condition reads the same data | `progression.go:1311-1321`, `progression.go:1560-1583` |

## 3. Protocol and Entry Point Inventory

This chapter lists 48 MsgIDs in total: 22 uplink requests and 26 downlink responses/notifications

### 3.1 Uplink Requests (Client → Server)

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1423 | PosterIllustrationListReq | Client → Server | `handlePosterIllustrationList` (`engine.go:553`) | — |
| 1425 | PosterIllustrationRewardReq | Client → Server | `handlePosterIllustrationReward` (`engine.go:555`) | `posterIllustrationId:uint32` |
| 1479 | GetCharacterAchievementListReq | Client → Server | `handleGetCharacterAchievementList` (`engine.go:569`) | `characterId:uint32` |
| 1481 | GetCharacterAchievementAwardReq | Client → Server | `handleGetCharacterAchievementAward` (`engine.go:573`) | `characterId:uint32`, `rewardIndex:uint32` |
| 1483 | GetCharacterAchievementUnlockPaymentReq | Client → Server | `handleGetCharacterAchievementUnlockPayment` (`engine.go:575`) | `characterId:uint32` |
| 1723 | AcceptQuestReq | Client → Server | `handleAcceptQuest` (`engine.go:654`) | `questId:uint32`, `questType:EQuestType` |
| 1725 | ClaimQuestRewardReq | Client → Server | `handleQuestClaimDispatch` (`engine.go:656`) | `questId:uint32`, `questType:EQuestType` |
| 1755 | GetAchieveGroupAwardReq | Client → Server | `handleGetAchieveGroupAward` (`engine.go:683`) | `groupId:uint32` |
| 1757 | GetAchieveGroupListReq | Client → Server | `handleGetAchieveGroupList` (`engine.go:685`) | — |
| 1759 | GetOneAchieveAwardReq | Client → Server | `handleGetOneAchieveAward` (`engine.go:687`) | `achieveId:uint32` |
| 1761 | GetAchieveOneGroupReq | Client → Server | `handleGetAchieveOneGroup` (`engine.go:689`) | `groupId:uint32` |
| 1803 | NpcTalkReq | Client → Server | `handleNpcTalk` (`engine.go:695`) | `id:uint32`, `talkType:NpcTalkType` |
| 1861 | ManualListReq | Client → Server | `handleManualList` (`engine.go:723`) | — |
| 1863 | ManualFlagUnlockReq | Client → Server | `handleManualFlagUnlock` (`engine.go:725`) | `flagId:uint32` |
| 1865 | ManualFlagRewardReq | Client → Server | `handleManualFlagReward` (`engine.go:727`) | `flagId:uint32` |
| 1891 | SupplyBoxInfoReq | Client → Server | `handleSupplyBoxInfo` (`engine.go:731`) | — |
| 1893 | SupplyBoxRewardReq | Client → Server | `handleSupplyBoxReward` (`engine.go:733`) | — |
| 1985 | ActivitySignInReq | Client → Server | `handleActivitySignIn` (`engine.go:773`) | `activityId:uint32`, `day:uint32` |
| 1991 | ActivityQuestRewardReq | Client → Server | `handleActivityQuestReward` (`engine.go:777`) | `activityId:uint32`, `param:uint32`, `isProgress:bool` |
| 2133 | GetActivityBattlePassLevelRewardReq | Client → Server | `handleBattlePassLevelReward` (`engine.go:799`) | `activityBattlePassId:uint32`, `level:uint32`, `isGetFreeReward:bool` |
| 2135 | GetActivityBattlePassQuestRewardReq | Client → Server | `handleBattlePassQuestReward` (`engine.go:801`) | `activityBattlePassId:uint32`, `achieveId:uint32` |
| 2602 | DailyTaskExchangeReq | Client → Server | `handleDailyTaskExchange` (`engine.go:845`) | `exchange_all:bool` |

The dispatch for `1725` is at `r4_commission.go:221-228`: delegate types go to `handleDelegateQuestReward`, and the rest go to `handleClaimQuestReward`

### 3.2 Downlink Responses and Notifications (Server → Client)

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1424 | PosterIllustrationListRsp | Server → Client | `handlePosterIllustrationList` (`progression.go:1816`) | `status`, `posterIllustrations:[]PosterIllustration` |
| 1426 | PosterIllustrationRewardRsp | Server → Client | `handlePosterIllustrationReward` (`progression.go:1847`) | `status`, `posterIllustration`, `items:[]ItemDetail` |
| 1480 | GetCharacterAchievementListRsp | Server → Client | `handleGetCharacterAchievementList` (`progression.go:1890`) | `status`, `characterId:uint32`, `hasRewardedIds:[]uint32`, `isUnlockedPayment:bool` |
| 1482 | GetCharacterAchievementAwardRsp | Server → Client | `handleGetCharacterAchievementAward` (`progression.go:1951`) | `status`, `characterId:uint32`, `rewardedIndexLst:[]uint32`, `items` |
| 1484 | GetCharacterAchievementUnlockPaymentRsp | Server → Client | `handleGetCharacterAchievementUnlockPayment` (`progression.go:1990`) | `status`, `characterId:uint32`, `isUnlock:bool` |
| 1718 | QuestNotice | Server → Client | `handleAcceptQuest` (`progression.go:848`), `handleNpcTalk` (`progression.go:1034`) | `status`, `quests:[]Quest` |
| 1720 | AchieveNotice | Server → Client | `handleNpcTalk` (`progression.go:1028`), `pushAchievementNotice` (`progression.go:1499`) | `status`, `achieves:[]Achieve` |
| 1724 | AcceptQuestRsp | Server → Client | `handleAcceptQuest` (`progression.go:844`) | `status`, `quest:Quest` |
| 1726 | ClaimQuestRewardRsp | Server → Client | `handleClaimQuestReward` (`progression.go:917`) | `status`, `quest`, `items:[]ItemDetail` |
| 1756 | GetAchieveGroupAwardRsp | Server → Client | `handleGetAchieveGroupAward` (`progression.go:1246`) | `status`, `rewards:[]ItemDetail` |
| 1758 | GetAchieveGroupListRsp | Server → Client | `handleGetAchieveGroupList` (`progression.go:1152`) | `status`, `rewardedGroupIdLst:[]uint32` |
| 1760 | GetOneAchieveAwardRsp | Server → Client | `handleGetOneAchieveAward` (`progression.go:1279`) | `status`, `rewards:[]ItemDetail` |
| 1762 | GetAchieveOneGroupRsp | Server → Client | `handleGetAchieveOneGroup` (`progression.go:1207`) | `status`, `isReward:bool`, `currentGroupAchieveInfo` |
| 1804 | NpcTalkRsp | Server → Client | `handleNpcTalk` (`progression.go:1024`) | `status` |
| 1862 | ManualListRsp | Server → Client | `handleManualList` (`progression.go:1662`) | `status`, `flags:[]ManualFlag` |
| 1864 | ManualFlagUnlockRsp | Server → Client | `handleManualFlagUnlock` (`progression.go:1694`) | `status`, `flag:ManualFlag` |
| 1866 | ManualFlagRewardRsp | Server → Client | `handleManualFlagReward` (`progression.go:1734`) | `status`, `flag`, `items:[]ItemDetail` |
| 1892 | SupplyBoxInfoRsp | Server → Client | `handleSupplyBoxInfo` (`progression.go:1747`) | `status`, `nextRewardTime:string` |
| 1894 | SupplyBoxRewardRsp | Server → Client | `handleSupplyBoxReward` (`progression.go:1783`) | `status`, `nextRewardTime:string`, `items` |
| 1984 | ActivitySignInDataNotice | Server → Client | `handleActivitySignIn` (`progression.go:2127`) | `status`, `info:[]PlayerActivitySignIn` |
| 1986 | ActivitySignInRsp | Server → Client | `handleActivitySignIn` (`progression.go:2121`) | `status`, `day:uint32`, `rewardId:uint32`, `rewards:[]ItemDetail` |
| 1992 | ActivityQuestRewardRsp | Server → Client | `handleActivityQuestReward` (`progression.go:2241`) | `status`, `param:uint32`, `rewardId:uint32`, `isProgress:bool`, `rewards` |
| 2134 | GetActivityBattlePassLevelRewardRsp | Server → Client | `handleBattlePassLevelReward` (`progression.go:2290`) | `status`, `rewards:[]ItemDetail` |
| 2136 | GetActivityBattlePassQuestRewardRsp | Server → Client | `handleBattlePassQuestReward` (`progression.go:2343`) | `status`, `addExp:uint32`, `currentLv:uint32`, `currentWeekExp:uint32`, `currentTotalExp:uint32`, `currentExp:uint32` |
| 2601 | DailyTaskUpdateNotice | Server → Client | `buildDailyTaskUpdateNotice` (`progression.go:651`, send points `progression.go:1141`, `engine.go:1446`) | `status`, `tasks`, `today_converted:uint32`, `exchange_times_left:uint32`, `progress:uint32` |
| 2603 | DailyTaskExchangeRsp | Server → Client | `handleDailyTaskExchange` (`progression.go:1133`) | `status`, `rewards:[]ItemDetail`, `today_converted:uint32`, `exchange_times_left:uint32` |

### 3.3 Internal Entry Points Without Protocols

| Entry Point | Caller | Basis |
| --- | --- | --- |
| `loadProgression` / `saveProgression` | Various handlers and `ext_routes.go` | `progression.go:108`, `progression.go:240` |
| `claimProgressionGrantLocked` | Various reward handlers; callers apply their own locks | `progression.go:267`, `progression.go:911` |
| `claimProgressionDone` | Defined within this file; no call site found in the source | `progression.go:256-260` |
| `setAchievementProgress` | `handleNpcTalk`, `advanceAchievements`, `pushAchievementBackfill` | `progression.go:976`, `progression.go:1535`, `progression.go:1601` |
| `achievementGroupKnown` | `handleGetAchieveGroupAward` | `progression.go:2360` |
| `pushAchievementBackfill` | Login main data flow | `engine.go:1392` |
| `advanceAchievements` | Furniture placement flow | `garden.go:478` |
| `ActivitySignRewardMask` | Event initialization snapshot | `ext_routes.go:98` |
| `MarkCharacterAchievePaid` | Shop purchase flow | `shop.go:236` |
| `buildQuestDetailProto` / `buildPlayerDailyTaskProto` | `1006` login snapshot | `engine.go:1364-1365` |

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `Quest.Quest` | Quest ID | `Quests` provides `NewType`, `QuestGroup`, `RewardID`, `IsImmedReward`; `NextQuestID` is generated by `QuestGroup` (`gamedata.go:1729-1768`) | `questClaimEligible` returns false and `1726` replies with `StatusCode_Quest_Not_Finish` (`progression.go:281-286`, `progression.go:869-871`); `RewardID == 0` replies with `StatusCode_CFG_NOT_FOUND` (`progression.go:879-884`) |
| `Quest.ConditionSetGroup` | Condition group ID, associated via `Quest.ConditionSetGroupID` | Assembles `QuestConditions[questID]` (`gamedata.go:1730-1746`) | When the condition list is empty, `questClaimEligible` only checks the status string and `buildQuestProto` does not write `conditions` (`progression.go:291-299`, `progression.go:475-495`) |
| `Achieve.Achieve` | Achievement condition ID, with a group ID derived from the condition ID divided by ten thousand | `Achieves` provides `CondType`, `Param`, `CountParam` (`gamedata.go:1769-1785`) | Single claims use the exact check in `achievementIDKnown`; group claims use `achievementGroupKnown` to check that a condition with the same prefix exists, otherwise `1756`/`1760` reply with `StatusCode_CFG_NOT_FOUND` (`progression.go:332-338`, `progression.go:1234-1239`, `progression.go:2360-2370`) |
| `AchieveQuest.AchieveQuest` | Row `ID`, with the group ID in `AchieveGroupID` | `AchieveQuests` provides the group reward pool `RewardID`; for example group `60090000` has `RewardID=106` | A missing row or `RewardID == 0` makes `1755` log and fall back to item `102 × 100` (`progression.go:1255-1297`) |
| `AchieveQuest.AchieveQuestGroup` | Row `ID`, with the condition ID in `AchieveQuestGroupInfo.AchieveConditionID` | `AchieveRewardPools` registers the reward pool `RewardID` of one achievement; for example `60090011` points to pool `103` and `60070001` points to pool `60070001` | A missing entry or empty pool makes `1759` log and fall back to item `102 × 20` (`progression.go:1299-1341`) |
| `Flag.Flag` | Flag ID list | `FlagIDs` are used for existence checks and memorial server completion (`gamedata.go:1601`) | `flagIDKnown` returns false and `1864`/`1866` reply with `StatusCode_CFG_NOT_FOUND` (`progression.go:306-316`, `progression.go:1673-1677`, `progression.go:1714-1717`); completion does not append entries |
| `Poster.Poster` | Poster pictorial book ID | `Posters` are used for full list delivery and existence checks (`gamedata.go:939`) | `posterIDKnown` returns false, `1426` replies with `StatusCode_CFG_NOT_FOUND`, and the list is empty (`progression.go:321-327`, `progression.go:1799-1819`, `progression.go:1833-1836`) |
| `Character.Character` | Character ID | `Characters` provides `AchieveRewardID`, and `characterKnown` validates the character (`gamedata.go:804`) | `1482` replies with `StatusCode_CharNotExist`, and `1484` replies with `StatusCode_CharNotExist` (`progression.go:343-349`, `progression.go:1914-1917`, `progression.go:1969-1975`) |
| `Character.CharacterAchieveReward` | Commemorative medal reward table ID (`AchieveRewardID`, falls back to character ID when `0`); entry key is `Num` | `FindCharacterAchieveReward` / `FindByNum` retrieve `RewardItemID` and `RewardItemCount` (`gamedata.go:834`, `gamedata.go:1494-1512`) | When the table or entry is missing, `1482` replies with `StatusCode_CFG_NOT_FOUND` (`progression.go:1931-1940`) |
| `Reward.RewardPool`, `Reward.RewardItemPool` | Reward pool ID | `PoolRewards` expands the quest reward pool, taking the minimum configured quantity (`gamedata.go:1836-1878`) | When the expansion result is empty, `1726` replies with `StatusCode_CFG_NOT_FOUND` and no items are granted (`progression.go:885-890`) |
| `GlobalConfig.Config` | Config keys `DayFiveQuestBonus1/2/3` | Comma-separated values in `GlobalConfig`, with the second item parsed as the available quota (`gamedata.go:1217-1233`, `progression.go:515-535`) | When an item is missing or parsing fails, a log is written, the quota is kept at `0`, and the panel shows `0` remaining (`progression.go:523-533`, `progression.go:542-558`) |
| `DailyTask.DailyTaskReward` | Tier ID, `tierID = min(converted+i+1, maxID)` | `CostItemNum` is the fragment cost per exchange (`progression.go:692-728`) | When the table does not exist, a row is missing, or a field is invalid, this exchange is counted as `20` (`progression.go:682`, `progression.go:693-710`, `progression.go:717-728`) |
| `BattlePass.BattlePass` | Battle pass ID | The first item of `Levels[].Rewards` in `BattlePasses` is the free tier and the second is the paid tier; `DayQuestID`/`WeekQuestID`/`SeasonQuestID` associate quest sets (`gamedata.go:1235-1270`) | When the battle pass is missing or the level is not in the config, `2134` replies with `StatusCode_BattlePass_LevelLimit` (`progression.go:356-378`, `progression.go:2268-2272`); when `2135` lacks a battle pass it replies with `StatusCode_CFG_NOT_FOUND` (`progression.go:2305-2309`) |
| `BattlePass.BattlePassQueset` | Quest set ID (`DayQuestID`/`WeekQuestID`/`SeasonQuestID`) | `BattlePassQuesetItem.AchieveID` and `Exp` determine quest experience (`progression.go:414-456`) | When the table or entry is not matched, it falls back to `battlePassFallbackQuestExp = 500` (`progression.go:48-50`, `progression.go:2326-2329`) |
| `Activity.Activity` | Event main table ID | `ActivityID` associates sub-configurations, and `NewActivityType == 1` indicates a sign-in event (`gamedata.go:222-254`) | When the event is missing or the type does not match, `1985`/`1991` reply with `StatusCode_CFG_NOT_FOUND` (`progression.go:2002-2015`, `progression.go:2075-2079`, `progression.go:2171-2175`) |
| `ActivitySign.ActivitySign` | Sign-in sub-configuration ID (`Activity.ActivityID`) | `ActivitySignItem.Days` and `ActivitySignRewardItem` determine days and rewards (`gamedata.go:256-275`) | When the sub-configuration is missing, it replies with `StatusCode_CFG_NOT_FOUND`; when a day's config or reward is empty, it replies with `StatusCode_CFG_NOT_FOUND` (`progression.go:2010-2013`, `progression.go:2052-2059`, `progression.go:2093-2097`) |
| `ActivityQuest.ActivityQuest`, `ActivityQuest.ActivityQuestReward` | Event sub-configuration ID (`Activity.ActivityID`) and progress reward table ID (`ProgressRewardID`) | `AchieveID`, `Index`, `ConditionItemID`/`ConditionItemNum`, and reward entries (`gamedata.go:277-322`) | When the config is missing, it replies with `StatusCode_CFG_NOT_FOUND`; when progress conditions are not met, it replies with `StatusCode_Quest_Not_Finish` (`progression.go:2176-2181`, `progression.go:2183-2199`) |
| `Story.Story` | Story ID → Quest ID | `StoryQuestIDs` maps the Story ID of main-line requests to the real quest ID (`gamedata.go:1707-1716`) | When the mapping is missing, `handleAcceptQuest` keeps the original `qid` from the request (`progression.go:831-835`) |
| `Story.StoryChapter` | Chapter ID | `StoryChapters` provides `quest_detail.chapters` (`gamedata.go:1717-1728`) | When there are no chapters, `quest_detail` does not write the `chapters` key (`progression.go:792-799`, `progression.go:816-818`) |

`battlePassExpPerLevel = 1000` is defined at `ext_routes.go:31` and is used by battle pass quest rewards for level carry-over (`progression.go:2332-2334`)

## 5. Key Call Chains and State Machines

### 5.1 Quest Acceptance, Advancement, and Reward Claiming

Acceptance enters `handleAcceptQuest` from `1723 AcceptQuestReq`: for the main-line type, `StoryQuestIDs` first converts the Story ID into a quest ID, then within the player lock `AcceptedQuests[qid]` is set to `QuestStatus_InProgress` and persisted, with reply `1724` and notification `1718` (`progression.go:822-852`). Advancement is triggered by `1803 NpcTalkReq` through `handleNpcTalk`: it iterates in-progress quests in ascending quest ID order, and after conditions match, everything goes through `setAchievementProgress`; when all conditions are met it sets `Completed`, or sets `Finish` according to `IsImmedReward`, and automatically accepts the next link via `NextQuestID` (`progression.go:927-1039`). Reward claiming enters `handleClaimQuestReward` from `1725` via `handleQuestClaimDispatch`: it first checks `QuestRewarded` for deduplication and `questClaimEligible` for eligibility, then expands the `Quest.Reward` reward pool and records the transaction through the grant→mark→save closed loop (`progression.go:854-922`, `r4_commission.go:221-228`)

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as store
    C->>E: 1723 AcceptQuestReq
    E->>S: saveProgression InProgress
    E-->>C: 1724 AcceptQuestRsp and 1718 QuestNotice
    C->>E: 1803 NpcTalkReq
    E->>E: setAchievementProgress and NextQuestID
    E->>S: saveProgression
    E-->>C: 1804 NpcTalkRsp and 1720 and 1718
    C->>E: 1725 ClaimQuestRewardReq
    E->>E: claimProgressionGrantLocked
    E-->>C: 1726 ClaimQuestRewardRsp
```

State transition conventions: `QuestStatus_InProgress` of `AcceptedQuests[qid]` is written by the acceptance entry point or panel completion; `handleNpcTalk` writes `QuestStatus_Completed` after all conditions are met and writes `QuestStatus_Finish` when `IsImmedReward` is true; after a successful reward claim, `QuestStatus_Finish` is written regardless of the original state and `QuestRewarded[qid]` is set (`progression.go:839`, `progression.go:1001-1012`, `progression.go:904-909`)

### 5.2 Achievement Progress Backfill and Advancement

| Stage | Trigger | Processing | Endpoint | Basis |
| --- | --- | --- | --- | --- |
| Login existing-data backfill | Near the end of `1005 PlayerMainDataReq` processing | `pushAchievementBackfill` aggregates character roster, inventory, garden, area, and player profile snapshots | Calls `setAchievementProgress` item by item, then batch-pushes `1720` after changed items are persisted | `engine.go:1392`, `progression.go:1556-1615` |
| Condition type filtering | Backfill entry | `isAchievementBackfillCond` only allows 8 types of conditions with clear archive sources | Other types do not participate in login backfill | `progression.go:1288-1309`, `progression.go:1586-1592` |
| Archive value retrieval | `achievementBackfillValue` | Computes from the snapshot by `CondType`, with negative signed counts clipped by `archiveCountToUint32` | Entries whose computed value is `0` are skipped | `progression.go:1355-1427`, `progression.go:1597-1600` |
| Furniture placement event | `handlePlaceFurniture` succeeds | `advanceAchievements(sess, pid, achieveCondPlacingFurniture0, nil, 1)` | After matching by condition type and parameters, increments and pushes `1720` | `garden.go:478`, `progression.go:1510-1549` |
| Progress writing | `setAchievementProgress` | First clamps to the `CountParam` upper limit, and writes `QuestProgress` only when the new value is higher than the old one | On first completion, writes `AchieveFinishTimes[cond.ID] = time.Now().Unix()` | `progression.go:1429-1464` |

Group claims enter `handleGetAchieveGroupAward` through `1755 GetAchieveGroupAwardReq`, deduplicate on `RewardedGroups[gid]`, validate the group prefix with `achievementGroupKnown` using `id/10000 == gid/10000`, then expand the reward pool from `AchieveQuest.AchieveQuest.RewardID`, for example pool `106` of the hotpot group `60090000` grants one recruitment ticket `104`; missing or empty config is logged and falls back to `102 × 100` (`progression.go:1224-1297`, `progression.go:2418-2428`). Single achievement claims through `1759` keep the exact check in `achievementIDKnown` and expand the pool from `AchieveQuestGroupInfo.RewardID`; most entries use pool `103` for five stones `102`, while pools such as `60070001` grant `102 × 60`, and missing config falls back to `102 × 20` (`progression.go:1299-1341`).

When profile reading fails, `pushAchievementBackfill` instead uses `loadOrCreateProfile(pid, name)` to create one, so that the leader level condition is not skipped due to a read failure (`progression.go:1567-1583`)

### 5.3 Manual Flags

| Request | Entry | Key Branches | Persistence and Reply |
| --- | --- | --- | --- |
| `1861 ManualListReq` | `handleManualList` (`progression.go:1629`) | First copies `ManualFlags`; when `e.cfg == nil` or `MemorialMode` is true, missing entries in `FlagIDs` are filled with `1` | Only assembles the `statuses` for this response and does not call `saveProgression`; `1862` is delivered in ascending `flagId` order (`progression.go:1632-1666`) |
| `1863 ManualFlagUnlockReq` | `handleManualFlagUnlock` (`progression.go:1668`) | `flagIDKnown` validation; replies with a duplicate when the state is already `1` or `2`; otherwise sets `1` | `saveProgression` within the player lock, and `1864` replies with `Reward` (`progression.go:1679-1701`) |
| `1865 ManualFlagRewardReq` | `handleManualFlagReward` (`progression.go:1703`) | State `2` replies with a duplicate; a state other than `1` replies with `StatusCode_MANUAL_NOT_UNLOCK` | `claimProgressionGrantLocked` grants item `102 × 50` and sets the state to `2`, and `1866` replies (`progression.go:1714-1742`) |

`manualRewardStatus` maps internal state `0` to `NotReward`, and maps both `1` and `2` to `Reward` (`progression.go:1617-1627`)

### 5.4 Commemorative Medal Reward Claiming

| Request | Entry | Key Branches | Persistence and Reply |
| --- | --- | --- | --- |
| `1479 GetCharacterAchievementListReq` | `handleGetCharacterAchievementList` (`progression.go:1879`) | `paid` is taken from `CharAchievePaid[cid]`, and when false it additionally reads `loadCharacters(pid)[cid].IsUnlockPayment` | Read-only, no persistence; `1480` replies with `hasRewardedIds` and `isUnlockedPayment` (`progression.go:1884-1895`) |
| `1481 GetCharacterAchievementAwardReq` | `handleGetCharacterAchievementAward` (`progression.go:1898`) | `characterKnown` validation; replies with a duplicate when `CharAchieveAwards[cid]` contains `rewardIndex`; looks up config by `AchieveRewardID` (falling back to `cid` when `0`) and calls `FindByNum(idx)` | `claimProgressionGrantLocked` grants `RewardItemID × RewardItemCount`, `mark` appends `idx` to `CharAchieveAwards[cid]`, and `1482` replies (`progression.go:1914-1956`) |
| `1483 GetCharacterAchievementUnlockPaymentReq` | `handleGetCharacterAchievementUnlockPayment` (`progression.go:1959`) | `characterKnown` validation; replies with a duplicate when already paid, otherwise sets `CharAchievePaid[cid] = true` | `saveProgression` within the player lock, and `1484` replies with `isUnlock: true` (`progression.go:1964-1995`) |

After a successful shop purchase, `MarkCharacterAchievePaid(pid, charID)` is called to sync the ledger; this function returns immediately when already flagged, so that repeated purchases do not overwrite concurrent progress (`progression.go:1857-1877`, `shop.go:235-236`)

### 5.5 Wishing Tree Exchange

After `2602 DailyTaskExchangeReq` enters `handleDailyTaskExchange`, it first determines the remaining count from `DailyExchangeLeft`, then computes the per-exchange cost with `dailyTaskExchangeCosts(st.DailyConverted, st.DailyExchangeLeft)`; when `exchange_all` is true, it accumulates the payable count tier by tier from the balance of inventory item `124`, and when false it exchanges once and validates the first-tier cost (`progression.go:1041-1094`). After a successful deduction, the exchange count is persisted first, then item `125` (blessing stone) is granted; if either persistence or granting fails, the count and fragments are rolled back (`progression.go:1095-1131`). On success, in addition to `2603`, a `2601` packet is pushed to sync the client's daily quest model (`progression.go:1139-1142`)

```mermaid
graph TD
    a_exchange_req[2602 DailyTaskExchangeReq] --> b_exchange[handleDailyTaskExchange]
    b_exchange --> c_cost[dailyTaskExchangeCosts]
    c_cost --> d_consume[ConsumeItem 124]
    d_consume --> e_save[saveProgression exchange count]
    e_save --> f_grant[GrantItem 125]
    f_grant --> g_rsp[2603 DailyTaskExchangeRsp]
    f_grant --> h_notice[2601 DailyTaskUpdateNotice]
```

Item `125` produced by `2602` is the consumable for wishing tree node activation: the root node config of main table `118` is `CostItemID = 125`, `CostCount = 10` (`r4_wishtree_test.go:48-51`). Node activation itself is handled by `2585` / `2587` and is outside this module (`world_dungeon.go:2645`, `world_dungeon.go:2699`)

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Lock Objects and Locking Boundaries

| Lock | Definition | Protected Objects | Basis |
| --- | --- | --- | --- |
| `PlayerLockTable` | 64 `sync.Mutex` instances, indexed by `pid&63` | Progress reads/writes and reward ledgers for the same player | `lock_seq.go:17-35`, `lock_seq.go:88-103` |
| `invMu` | `sync.Mutex` | Read-modify-write of achievement progress and shared state such as inventory | `engine.go:89`, `progression.go:1514-1547` |

Entries executed within the player lock: `handleAcceptQuest` (`progression.go:837-841`), `handleClaimQuestReward` (`progression.go:859-916`), `handleManualFlagUnlock` (`progression.go:1679-1681`), `handleManualFlagReward` (`progression.go:1708-1733`), `handleSupplyBoxReward` (`progression.go:1758-1782`), `handlePosterIllustrationReward` (`progression.go:1827-1846`), `handleGetCharacterAchievementAward` (`progression.go:1904-1950`), `handleGetCharacterAchievementUnlockPayment` (`progression.go:1964-1965`), `handleActivitySignIn` (`progression.go:2082-2120`), `handleActivityQuestReward` (`progression.go:2155-2240`), `handleBattlePassLevelReward` (`progression.go:2262-2289`), `handleDailyTaskExchange` (`progression.go:1046-1047`), `ActivitySignRewardMask` (`progression.go:2042-2044`)

Entries executed within `invMu`: `handleNpcTalk` (`progression.go:936-1021`), `advanceAchievements` (`progression.go:1514-1547`), `pushAchievementBackfill` (`progression.go:1584-1613`). The comment on `advanceAchievements` requires callers not to hold `invMu` (`progression.go:1505-1509`); `setAchievementProgress` does not lock by itself, and callers ensure serialization (`progression.go:1429-1433`)

`handleDailyTaskExchange` calls `ConsumeItem` and `GrantItem`, which acquire `invMu` internally, while holding the player lock; therefore the lock order in this module is player lock before `invMu` (`progression.go:1097`, `progression.go:1122`; `characters.go:768` and `gomoku.go:500` record the constraint that `ConsumeItem` acquires `invMu` internally). No path in this file's handlers acquires `invMu` before the player lock

### 6.2 `claimProgressionGrantLocked` Closed Loop

| Step | Action | Basis |
| --- | --- | --- |
| Prerequisite | The caller already holds the player lock | `progression.go:262-267` |
| 1 | Executes `grant()`, returning an error directly on failure without writing the ledger | `progression.go:268-270` |
| 2 | Executes `mark()` to modify in-memory ledger fields | `progression.go:271` |
| 3 | `saveProgression(pid, *st)` persists to disk, returning an error on failure | `progression.go:272` |
| Failure handling | The caller unlocks and replies with `StatusCode_SYS_ERR` | For example, `progression.go:911-915`, `progression.go:1241-1243` |

`claimProgressionDone` (`progression.go:256-260`) encapsulates locking and the closed loop above; the reward handlers in this file call `claimProgressionGrantLocked` directly and apply their own lock and unlock

`claimProgressionDone` is an unexported method and no call site was found within `internal/game`

### 6.3 Idempotent Reward Deduplication Keys

| Domain | Deduplication Carrier | Key or Criterion | Basis |
| --- | --- | --- | --- |
| Quest | `QuestRewarded` | `qid`; a hit replies with a duplicate | `progression.go:865-868` |
| Achievement group | `RewardedGroups` | `gid` | `progression.go:1230-1233` |
| Individual achievement | `RewardedAchieves` | `aid` | `progression.go:1263-1266` |
| Manual unlock | `ManualFlags` | State `1` or `2` replies with a duplicate | `progression.go:1682-1687` |
| Manual reward | `ManualFlags` | State `2` replies with a duplicate; a state other than `1` replies with not unlocked | `progression.go:1718-1727` |
| Poster pictorial book | `PosterIllustClaim` | `id` | `progression.go:1837-1840` |
| Supply box | `SupplyNextTime` | `now.Unix() < st.SupplyNextTime` replies with a duplicate | `progression.go:1755-1770` |
| Character commemorative medal | `CharAchieveAwards` | List contains `rewardIndex` | `progression.go:1918-1923` |
| Character payment | `CharAchievePaid` | `cid`; `MarkCharacterAchievePaid` returns early when already flagged | `progression.go:1872-1874`, `progression.go:1976-1983` |
| Event sign-in | `ActivitySignRewards` | `rewardID & (1 << day)`, with the mask keyed by sub-configuration `config.ID` | `progression.go:2084-2101`, `progression.go:2112-2114` |
| Event quest | `ActivityQuestClaimed` | `claimProgressionKey(activityID, param, progressFlag)` | `progression.go:2149-2164` |
| Battle pass level | `BattlePassLevelClaimed` | `claimProgressionKey(bpID, level, freeFlag)` | `progression.go:2256-2275` |
| Battle pass quest | `BattlePassQuestClaimed` | `claimProgressionKey(bpID, achieveID)` | `progression.go:2314-2325` |

`claimProgressionKey` joins decimal numeric fields with `:` and returns a string that can be used directly as a JSON object key (`progression.go:461-467`)

### 6.4 Invariants

| Invariant | Implementation |
| --- | --- |
| The reward ledger is written only after granting succeeds | In `claimProgressionGrantLocked`, `mark()` is placed after `grant()` succeeds (`progression.go:268-272`) |
| A persistence failure replies with `StatusCode_SYS_ERR`, and the ledger does not take effect silently | Errors from `saveProgression` are converted by the caller into a system-error reply (`progression.go:911-915`, `progression.go:1115-1118`) |
| Concurrent reward claims by the same player do not grant duplicates | The deduplication check and grant→mark→save are in the same player-lock critical section (`progression.go:859-916`, `progression.go:1224-1245`) |
| The exchange count is persisted before granting, and failures can be rolled back | The old values `oldLeft`/`oldConv` are saved and persisted first; on a grant failure they are rolled back and persisted again (`progression.go:1111-1130`) |
| When used tiers exceed the quota, the panel remaining does not underflow | `dailyQuestBonusPayload` only subtracts when `quotas[i] > usedCount` (`progression.go:542-552`) |
| Achievement progress only increases and does not decrease | `setAchievementProgress` returns false when the new value is not higher than the old one, without modifying the archive (`progression.go:1448-1451`) |
| The achievement completion time is written only on first completion | The current seconds are assigned only when `AchieveFinishTimes[cond.ID] == 0` (`progression.go:1455-1462`) |

## 7. Related Tests and Acceptance Commands

The test files are all located in `internal/game/`, with package name `game`, using `net.Pipe` sessions, temporary SQLite databases, and strict descriptor encoding/decoding (`progression_test.go:7-85`)

### 7.1 `progression_test.go` (963 lines, 17 top-level tests)

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestActivitySignInRejectsReplay` | Day 1 mask `2`, repeated claims reply with `StatusCode_REPEAT_GET_REWARD` with the mask unchanged, and different sub-configurations are independent | `go test ./internal/game -run TestActivitySignInRejectsReplay -count=1` |
| `TestBattlePassAndAchievementRejectReplay` | Repeated reward requests for the three types `2133`/`2135`/`1759` are rejected by the ledger | `go test ./internal/game -run TestBattlePassAndAchievementRejectReplay -count=1` |
| `TestBattlePassLevelRewardUsesConfiguredTier` | The free tier takes the first item of `BattlePassReward` and the paid tier takes the second | `go test ./internal/game -run TestBattlePassLevelRewardUsesConfiguredTier -count=1` |
| `TestBattlePassLevelRewardFallsBackWithoutTier` | A missing tier falls back to item `102 × 100` | `go test ./internal/game -run TestBattlePassLevelRewardFallsBackWithoutTier -count=1` |
| `TestBattlePassQuestExpUsesConfig` | Experience is taken from `BattlePassQuesetItem.Exp`, written into the reply and used for level carry-over | `go test ./internal/game -run TestBattlePassQuestExpUsesConfig -count=1` |
| `TestBattlePassQuestExpFallsBackWithoutConfig` | When no quest set is matched, it falls back to `500` experience | `go test ./internal/game -run TestBattlePassQuestExpFallsBackWithoutConfig -count=1` |
| `TestSupplyBoxRejectsCooldownReplay` | The first supply box claim succeeds, and repeated claims during cooldown are rejected | `go test ./internal/game -run TestSupplyBoxRejectsCooldownReplay -count=1` |
| `TestPosterIllustrationStrictDescriptorEncoding` | `1426` fields match the descriptor with no stale fields, and `1424` delivers all entries in ascending ID order | `go test ./internal/game -run TestPosterIllustrationStrictDescriptorEncoding -count=1` |
| `TestManualListMemorialModeFillsFlagsWithoutPersisting` | The memorial server fills all flags without writing the ledger, and non-memorial servers return only archived entries | `go test ./internal/game -run TestManualListMemorialModeFillsFlagsWithoutPersisting -count=1` |
| `TestManualFlagUnlockAndRewardUseRewardStatus` | The nested `flag.status` in `1864`/`1866` uses `Reward` | `go test ./internal/game -run TestManualFlagUnlockAndRewardUseRewardStatus -count=1` |
| `TestDailyExchangePushesDailyTaskUpdateNotice` | After `2602` succeeds, `2601` is additionally pushed with counts sourced from the ledger | `go test ./internal/game -run TestDailyExchangePushesDailyTaskUpdateNotice -count=1` |
| `TestCharacterAchievementAwardConfigDriven` | `1481` grants rewards by config, replies with a duplicate for repeated indices and not found for unknown indices | `go test ./internal/game -run TestCharacterAchievementAwardConfigDriven -count=1` |
| `TestDailyExchangeUsesTieredCost` | A single `2602` deducts `60` at the current tier and advances the exchange count | `go test ./internal/game -run TestDailyExchangeUsesTieredCost -count=1` |
| `TestDailyExchangeAllSumsTieredCosts` | `exchange_all` deducts tier by tier, and after exchanging five times with `320` fragments the balance is zero | `go test ./internal/game -run TestDailyExchangeAllSumsTieredCosts -count=1` |
| `TestDailyExchangeTierCapsAtMaxID` | After the cumulative count exceeds the maximum tier ID, the last tier's cost is used | `go test ./internal/game -run TestDailyExchangeTierCapsAtMaxID -count=1` |
| `TestDailyExchangeFlatCostWithoutDailyTaskSheet` | When the `DailyTask` table is explicitly missing, it falls back to a fixed `20` fragments | `go test ./internal/game -run TestDailyExchangeFlatCostWithoutDailyTaskSheet -count=1` |
| `TestCharacterAchievementListReadsLegacyUnlockFlag` | When an old archive only has the character paid flag, `1480` still returns unlocked | `go test ./internal/game -run TestCharacterAchievementListReadsLegacyUnlockFlag -count=1` |

### 7.2 `achievement_progress_test.go` (577 lines, 7 top-level tests)

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestLoginBackfillPushesPlayerLevelAchievements` | After login at level 50, achievements for each level tier are backfilled, and visitor furniture does not count toward furniture achievements | `go test ./internal/game -run TestLoginBackfillPushesPlayerLevelAchievements -count=1` |
| `TestPlacingFurnitureAdvancesAchievement` | Each placement advances the condition and pushes `1720`, reaching `5/5` on the fifth placement | `go test ./internal/game -run TestPlacingFurnitureAdvancesAchievement -count=1` |
| `TestAchievementGroupPanelReturnsPersistedProgress` | `1762` returns persisted progress and completion times within the group | `go test ./internal/game -run TestAchievementGroupPanelReturnsPersistedProgress -count=1` |
| `TestAchievementGroupAwardUsesGroupPrefix` | A completed group wins `1755` by prefix and grants once from pool `106` as one ticket `104`, while an unknown group returns `StatusCode_CFG_NOT_FOUND` without a ledger write | `go test ./internal/game -run TestAchievementGroupAwardUsesGroupPrefix -count=1` |
| `TestSetAchievementProgressRecordsFinishTime` | First completion writes a second-level completion time, repeated calls do not overwrite it, and `CountParam == 0` counts as one completion | `go test ./internal/game -run TestSetAchievementProgressRecordsFinishTime -count=1` |
| `TestAchievementGroupFinishTimesFallBackForOldSaves` | Completion times for old saves fall back to the current seconds, and recorded values are echoed back | `go test ./internal/game -run TestAchievementGroupFinishTimesFallBackForOldSaves -count=1` |
| `TestNpcTalkRecordsAchievementFinishTime` | `1803` advances conditions through the unified entry and records the completion time | `go test ./internal/game -run TestNpcTalkRecordsAchievementFinishTime -count=1` |
| `TestAchieveRewardsFollowClientConfig` | Example group and single achievements grant from pools `106`/`103`/`60070001`/`60080172`, with counts `1`/`5`/`60`/`100` | `go test ./internal/game -run TestAchieveRewardsFollowClientConfig -count=1` |
| `TestAchieveRewardsFallBackWithoutConfig` | Missing `AchieveQuest` rows make `1755` fall back to `102 × 100` and `1759` to `102 × 20`, while the ledger is still written | `go test ./internal/game -run TestAchieveRewardsFallBackWithoutConfig -count=1` |

### 7.3 `r4_quest_test.go` (471 lines, 4 top-level tests)

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestQuestPanelDataStrictDecode` | The quest panel fields of `1006`/`1718`/`2601` strictly match the descriptor, and the number of event quest entries is constrained by `eventQuestPanelLimit` | `go test ./internal/game -run TestQuestPanelDataStrictDecode -count=1` |
| `TestQuestRewardUsesConfiguredRewardPool` | `1725` expands the reward pool by `Quest.RewardID` to grant items, and repeated claims reply with a duplicate | `go test ./internal/game -run TestQuestRewardUsesConfiguredRewardPool -count=1` |
| `TestQuestRewardRejectsMissingRewardConfig` | When the reward pool is missing, it replies with `StatusCode_CFG_NOT_FOUND` and grants no items | `go test ./internal/game -run TestQuestRewardRejectsMissingRewardConfig -count=1` |
| `TestQuestDailyTaskNoticeCountsWishTreeTasks` | The `progress` of `2601` counts claimed quests with `NewType == 7` and `NewType == 4` | `go test ./internal/game -run TestQuestDailyTaskNoticeCountsWishTreeTasks -count=1` |

### 7.4 `r4_signin_test.go` (265 lines, 5 top-level tests)

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestActivitySignInUsesConfiguredRewardsAndMask` | Configured reward granting, mask persistence, the `1984` notification, and out-of-range status codes | `go test ./internal/game -run TestActivitySignInUsesConfiguredRewardsAndMask -count=1` |
| `TestActivitySignInDay31UsesHighMaskBit` | Day 31 uses `uint32(1) << 31` and the reply remains unsigned | `go test ./internal/game -run TestActivitySignInDay31UsesHighMaskBit -count=1` |
| `TestActivitySignTotalDaysUsesRenderedItemCount` | The total days are taken from the length of the `ActivitySignItem` list rather than the maximum day number | `go test ./internal/game -run TestActivitySignTotalDaysUsesRenderedItemCount -count=1` |
| `TestActivitySignInUsesServerIndependentTotalDays` | The total days do not change with the event's open window | `go test ./internal/game -run TestActivitySignInUsesServerIndependentTotalDays -count=1` |
| `TestActivitySignInSharesMaskAcrossMainActivities` | Main activities sharing the same sub-configuration share masks and do not grant duplicates | `go test ./internal/game -run TestActivitySignInSharesMaskAcrossMainActivities -count=1` |

### 7.5 `r4_wishtree_test.go` (219 lines, 7 top-level tests)

This file verifies wishing tree node activation (`2585`/`2587`, implemented at `world_dungeon.go:2645`, `world_dungeon.go:2699`), which forms an economic closed loop with `2602` through item `125`, and does not directly cover the handlers in `progression.go`

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestR4BlessTreeConfigUsesMainSheetAndTimeWindow` | Main table row count, time window, and root node `CostItemID = 125` | `go test ./internal/game -run TestR4BlessTreeConfigUsesMainSheetAndTimeWindow -count=1` |
| `TestR4BlessTreeNoticeSeedsOnlyOpenRoots` | `2584` seeds root nodes only for open trees | `go test ./internal/game -run TestR4BlessTreeNoticeSeedsOnlyOpenRoots -count=1` |
| `TestR4BlessTreeUnlockRejectsMissingOrClosedConfig` | The rejection branches when config is missing or the time window is closed | `go test ./internal/game -run TestR4BlessTreeUnlockRejectsMissingOrClosedConfig -count=1` |
| `TestR4BlessTreeReqSeedsConfiguredRoot` | `2585` seeds the root node according to config | `go test ./internal/game -run TestR4BlessTreeReqSeedsConfiguredRoot -count=1` |
| `TestR4BlessTreeUnlockMissingConfigGrantsNothing` | Missing config grants no rewards | `go test ./internal/game -run TestR4BlessTreeUnlockMissingConfigGrantsNothing -count=1` |
| `TestR4BlessTreeUnlockChecksWindowBeforeSpending` | Time window validation precedes deduction | `go test ./internal/game -run TestR4BlessTreeUnlockChecksWindowBeforeSpending -count=1` |
| `TestR4BlessTreeUnlockSpendsConfiguredCurrency` | Deducts according to the configured currency and quantity | `go test ./internal/game -run TestR4BlessTreeUnlockSpendsConfiguredCurrency -count=1` |

### 7.6 Batch Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/game -run 'TestActivitySignIn|TestDailyExchange|TestQuestReward|TestManual|TestBattlePass|TestAchieve|TestLoginBackfill|TestSetAchievementProgress|TestNpcTalk|TestSupplyBox|TestPosterIllustration|TestCharacterAchievement' -count=1` | Runs tests related to this module |
| `go test ./internal/game -v` | Runs all tests in the package |
| `go test ./internal/game -race -v` | Runs all tests in the package under race detection |

The SQLite database for tests is provided by `t.TempDir()`, and protocol data comes from the built-in descriptor (`progression_test.go:40-60`); no external service or fixed port is required
