# Social, Minigames, Sharded Locks, and Abilities

> Source files: `internal/game/social_music_ext.go`, `internal/game/gomoku.go`, `internal/game/lock_seq.go`, `internal/game/r4_commission.go`, `internal/game/profile_ability.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

## 1. Module Positioning and Responsibility Boundaries

Friends and pets belong to `garden-life-pet_en-US.md`

### 1.1 Scope Covered

| File | Responsibility | Implementation Location |
| --- | --- | --- |
| `social_music_ext.go` | Session-state writes for musical instrument items and performance notes, 1208 same-channel broadcast; the same file also carries the wish list, private chat records, and social extension state | `social_music_ext.go:282-418`, `social_music_ext.go:35-47` |
| `gomoku.go` | 13×13 single-player five-in-a-row verification, online matchmaking, turn-based stone placement, spectating, escrow custody, and settlement cleanup | `gomoku.go:1-11`, `gomoku.go:342-486`, `gomoku.go:543-940` |
| `lock_seq.go` | Concurrency infrastructure shared across the project: a 64-shard per-player lock table and an idempotent deduplicator for reconnection | `lock_seq.go:1-7`, `lock_seq.go:20-22`, `lock_seq.go:120-123` |
| `r4_commission.go` | Commission quest `DelegateQuest` crafting output counting, progress advancement, and reward pool claiming | `r4_commission.go:1-5`, `r4_commission.go:37-53`, `r4_commission.go:254-328` |
| `profile_ability.go` | Profile extension, world level, player level rewards, abilities, and ability badge node activation and claiming | `profile_ability.go:1-5`, `profile_ability.go:26-37`, `profile_ability.go:315-632` |

### 1.2 Scope Not Covered

| Excluded Item | Basis |
| --- | --- |
| Friend search, friend lists, friend relationships, and offline name cards are not implemented in this file; the friend list only serves as a data source for gap exploration pushes | `social_music_ext.go:2`, `life_pet_social.go:484`, `life_pet_social.go:549`, `life_pet_social.go:612` |
| Does not implement the placement and removal of board furniture itself; `OnFurnitureRemoved` is an externally callable termination entry point | `gomoku.go:867-887` |
| `lock_seq.go` does not manage session lifecycle or construct business responses; takeover and reconnection session ownership decisions are in the login loop | `lock_seq.go:214-235`, `engine.go:314-328`, `engine.go:1280-1293` |
| `r4_commission.go` does not implement life crafting itself; it only takes inventory snapshots and advances conditions before and after the original handler persists data | `r4_commission.go:32-53` |
| `profile_ability.go` does not handle the generic fields of the character master profile; wallpapers and phone cases directly modify `store.PlayerProfile` | `profile_ability.go:91-119` |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/netx` | Each handler replies via `sess.SendJSON`; broadcasts are sent per recipient through the online session table | `social_music_ext.go:306`, `gomoku.go:329-335` |
| `internal/store` | Social and profile extension state is written to `player_kv`; the gomoku single-player ledger and commission progress use the same storage interface | `social_music_ext.go:19-20`, `profile_ability.go:18-21`, `gomoku.go:290-324` |
| `internal/gamedata` | Ability levels, badge nodes, quests and conditions, and reward pools are all queried from `Tables` | `profile_ability.go:328-353`, `profile_ability.go:500-509`, `r4_commission.go:128-143` |
| `WorldInteractManager` | Furniture-sourced musical instrument instance IDs are resolved to real item IDs via `findChannelFurnitureItem` | `social_music_ext.go:352-356`, `world_interact.go:857-898` |
| `SceneManager` | Musical instruments and notes are written to session real-time state and broadcast to same-channel `Peers` | `social_music_ext.go:283-308`, `social_music_ext.go:365`, `social_music_ext.go:401` |

## 2. Core Data Structures and Persistence

| Structure | Key Fields | Persistence | Basis |
| --- | --- | --- | --- |
| `SocialExtState` | `MusicalInstID int64`, `WishList []WishListEntry`, `WeekSendCount uint32`, `IntimacyGiftDay string`, `IntimacyGiftSent uint32`, plus maps for friends and the blacklist | JSON written to `player_kv`, namespace `social_ext`, key `state_json` | `social_music_ext.go:35-47`, `social_music_ext.go:85-92` |
| `WishListEntry` | `ShopID`, `GridID`, `PoolID` are all `uint32` | Persisted with `SocialExtState`'s JSON | `social_music_ext.go:26-30` |
| `gomokuBoard` | `ID int64`, `State string`, `Player1`/`Player2`/`FirstPlayer`/`NextPlayer uint32`, `TurnDeadline int64`, `Board [169]int32`, `Watchers map[uint32]bool`, `CoinNum uint32`, `EscrowP1`/`EscrowP2 int64`, `EscrowDone bool`, `Winner uint32`, `OverReason string` | Not persisted; empty after process restart; the single-player reward ledger is stored separately in `player_kv` | `gomoku.go:140-158` |
| `GomokuManager` | `mu sync.Mutex`, `boards map[int64]*gomokuBoard`, indexed by board furniture instance ID | Not persisted | `gomoku.go:209-219` |
| `gomokuClaimLedger` | `Day string`, `Count int`, `LastBoard string`, `LastRow`/`LastCol int` | `player_kv` namespace `gomoku_single`, key `ledger`, concatenated with `|` into a 5-segment string | `gomoku.go:276-324` |
| `gomokuStakeIntent` | `coinNum uint32`, held as a local value only within the matchmaking window to store the first player's escrow intent | Not persisted | `gomoku.go:488-493`, `gomoku.go:559` |
| `PlayerLockTable` | `shards [64]sync.Mutex`, indexed by `pid&63` | Not persisted, initialized to the zero value | `lock_seq.go:20-29` |
| `playerSeqWindow` | `lastClientSeq`, `lastServerSeq uint32`, `hasSession bool`, `seen map[uint32]struct{}`, `ring [100]uint32`, `pos int` | Not persisted | `lock_seq.go:108-115` |
| `SeqDeduper` | `mu sync.Mutex`, `byPID map[uint32]*playerSeqWindow` | Not persisted; windows are empty after service restart | `lock_seq.go:120-123`, `lock_seq.go:214-235` |
| `ProfileExtState` | `Abilities map[uint32]uint32`, `ActiveBadgeBoxes map[string]bool`, `BadgeActiveBoxes map[uint32][]uint32`, `BadgePageRewarded map[uint32]bool`, `BadgeAchieveRewarded []uint32`, `WorldLevel`, `UnlockWorldLevels`, `RewardedLevels` | JSON written to `player_kv`, namespace `profile_ext`, key `state_json` | `profile_ability.go:26-37`, `profile_ability.go:80-89` |
| Commission progress | Reuses `ProgressionState`'s `QuestProgress`, `AcceptedQuests`, `QuestRewarded` | Persisted via `saveProgression` / `claimProgressionGrantLocked` | `r4_commission.go:105-217`, `r4_commission.go:259-309` |

On load, `SocialExtState` and `ProfileExtState` backfill nil maps and invalid `WorldLevel`, and set `NextCampFireID` to 1 when it is zero (`social_music_ext.go:61-79`, `profile_ability.go:53-75`)

`WeekSendCount` is incremented at `social_music_ext.go:514-515` and returned in 2684/2686/2690

## 3. Protocol and Entry Point Inventory

### 3.1 Musical Instruments (`social_music_ext.go`)

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 2671 | ChangeMusicalItemReq | Client → Server | `handleChangeMusicalItem` (`engine.go:870`) | `musical_item_instance_id` / `musicalItemInstanceId` int64, `source` enum name or numeric value 0/1 |
| 2672 | ChangeMusicalItemRsp | Server → Client | `handleChangeMusicalItem` | `status`, `source`, `musical_item_instance_id` int64, `musical_item_id` uint32 |
| 2673 | PlayMusicNoteReq | Client → Server | `handlePlayMusicNote` (`engine.go:872`) | `music_note_id` / `musicNoteId` uint32 |
| 2674 | PlayMusicNoteRsp | Server → Client | `handlePlayMusicNote` | `start_time` 13-digit Unix milliseconds, `player_id` uint32, `music_note_id` uint32 |
| 1208 | ServerSceneSyncDataNotice | Server → Client | `broadcastMusicalSync` | `action_type=SceneActionType_UPDATE_MUSICAL_ITEM`; `data[].player` carries the instrument instance, item ID, source, and `playing_music_note` |

### 3.2 Gomoku (`gomoku.go`)

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 4600 | GomokuSinglePlayerRewardReq | Client → Server | `HandleSingleReward` (`engine.go:1022`) | `board` 169 int32 entries, `self` 1/2, `lastRow`/`lastCol` 0-12, `is_use_game_coin` bool |
| 4601 | GomokuSinglePlayerRewardRsp | Server → Client | `HandleSingleReward` | `status`, `items`, `extraRewards`, `isSelfWin` |
| 4602 | GomokuOnlinePlayerReadyReq | Client → Server | `HandleOnlineReady` (`engine.go:1024`) | `id` int64 furniture instance ID, `coin_num` uint32 escrow intent |
| 4603 | GomokuOnlinePlayerReadyRsp | Server → Client | `HandleOnlineReady` | `status` |
| 4604 | GomokuOnlinePlayerWatchReq | Client → Server | `HandleOnlineWatch` (`engine.go:1026`) | `id` int64 |
| 4605 | GomokuOnlinePlayerWatchRsp | Server → Client | `HandleOnlineWatch` | `status` |
| 4606 | GomokuOnlinePlayerNotice | Server → Client | `HandleOnlineReady` | Only `status` and `first_player_id` (int64 converted to a decimal string) |
| 4607 | GomokuOnlinePlayerWatchNotice | Server → Client | `HandleOnlineWatch` | `status`, `player_id` uint32 |
| 4608 | GomokuOnlinePlayerRemoveNotice | Server → Client | `settleGomoku` | `winner_id` int64 string, `over_reason` |
| 4609 | GetGomokuOnlineChessboardReq | Client → Server | `HandleGetChessboard` (`engine.go:1028`) | `id` int64 |
| 4610 | GetGomokuOnlineChessboardRsp | Server → Client | `HandleGetChessboard` | `board` 169 entries, `boardState`, `chest_players`, `watch_players`, `next_player_id`, `turn_deadline` string |
| 4611 | GomokuOnlinePlayerPlaceStoneReq | Client → Server | `HandlePlaceStone` (`engine.go:1030`) | `id` int64, `row`/`col` 0-12 |
| 4612 | GomokuOnlinePlayerPlaceStoneRsp | Server → Client | `HandlePlaceStone` | `is_win`, `next_player_id`, `turn_deadline` |
| 4613 | GomokuOnlinePlayerPlaceStoneNotice | Server → Client | `HandlePlaceStone` | `row`, `col`, `chess` 1/2, `next_player_id`, `turn_deadline`, `is_win` |
| 4614 | GomokuOnlinePlayerLeaveReq | Client → Server | `HandleLeave` (`engine.go:1032`) | `id` int64 |
| 4615 | GomokuOnlinePlayerLeaveRsp | Server → Client | `HandleLeave` | `status` |
| 4616 | GomokuOnlinePlayerLeaveNotice | Server → Client | `HandleLeave` | `player_id`, `is_player` |
| 4617 | GomokuOnlinePlayerStartPlayReq | Client → Server | `HandleStartPlay` (`engine.go:1034`) | `id` int64 |
| 4618 | GomokuOnlinePlayerStartPlayRsp | Server → Client | `HandleStartPlay` | `turn_deadline` 13-digit Unix millisecond string |
| 4619 | GomokuOnlinePlayerStartPlayNotice | Server → Client | `HandleStartPlay` | `first_player_id`, `turn_deadline` |
| 4620 | GomokuOnlineSettlementNotice | Server → Client | `settleGomoku` | `id` string, `is_win`, `over_reason`, `items` |

### 3.3 Commission Quests (`r4_commission.go`)

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1385 | SewingReq | Client → Server | `handleLifeCraftTracked` (`engine.go:517`) wraps `HandleLifeCraft` | `Sewing_id` uint32 recipe ID |
| 1386 | SewingRsp | Server → Client | `HandleLifeCraft` | `status`, `lifeCommonResult` |
| 1718 | QuestNotice | Server → Client | `advanceDelegateCraft`, `handleDelegateQuestReward` | `quests[]` containing `questId`, `conditions[].progress` |
| 1720 | AchieveNotice | Server → Client | `advanceDelegateCraft` | `achieves[]` containing `achieveId`, `count` |
| 1723 | AcceptQuestReq | Client → Server | `handleAcceptQuest` (`engine.go:654`) | `questId` uint32, `questType` is `EQuestType_DelegateQuest` or `8` |
| 1724 | AcceptQuestRsp | Server → Client | `handleAcceptQuest` | `status`, `quest` |
| 1725 | ClaimQuestRewardReq | Client → Server | `handleQuestClaimDispatch` (`engine.go:656`) | `questId` uint32, `questType` |
| 1726 | ClaimQuestRewardRsp | Server → Client | `handleDelegateQuestReward` | `status`, `quest`, `items` |

### 3.4 Abilities and Badges (`profile_ability.go`)

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1611 | PlayerAbilityListReq | Client → Server | `handlePlayerAbilityList` (`engine.go:600`) | No required fields |
| 1612 | PlayerAbilityListRsp | Server → Client | `handlePlayerAbilityList` | `abilityList[].abilityId`/`level` |
| 1613 | PlayerAbilityLevelUpReq | Client → Server | `handlePlayerAbilityLevelUp` (`engine.go:602`) | `abilityId` uint32 |
| 1614 | PlayerAbilityLevelUpRsp | Server → Client | `handlePlayerAbilityLevelUp` | `status`, `ability`, `items` |
| 1616 | PlayerAbilityUnlockNotice | Server → Client | `notifyAbilityUnlock` | `abilityId`, taken from the `AbilityLevels` table key |
| 1631 | AbilityBadgeListReq | Client → Server | `handleAbilityBadgeList` (`engine.go:608`) | `sceneId` / `scene_id` uint32 |
| 1632 | AbilityBadgeListRsp | Server → Client | `handleAbilityBadgeList` | `abilityBadgePages[]`, `abilityBadgeAchieves[]`, `abilityBadgeRewardAchieveIds[]` |
| 1633 | AbilityBadgePageBoxActiveReq | Client → Server | `handleAbilityBadgePageBoxActive` (`engine.go:610`) | `page` uint32, `boxId` uint32 |
| 1634 | AbilityBadgePageBoxActiveRsp | Server → Client | `handleAbilityBadgePageBoxActive` | `status`, `page`, `boxId`, `items` |
| 1635 | AbilityBadgePageRewardReq | Client → Server | `handleAbilityBadgePageReward` (`engine.go:612`) | `page` uint32 |
| 1636 | AbilityBadgePageRewardRsp | Server → Client | `handleAbilityBadgePageReward` | `status`, `page`, `items` |
| 1637 | AbilityBadgeAchieveRewardReq | Client → Server | `handleAbilityBadgeAchieveReward` (`engine.go:614`) | `achieveIds[]` uint32 |
| 1638 | AbilityBadgeAchieveRewardRsp | Server → Client | `handleAbilityBadgeAchieveReward` | `status`, `achieveIds[]`, `items` |

The profile extension entries 1517/1518, 1523-1532, 1539/1540 in the same file are covered in `engine-and-login_en-US.md`

### 3.5 `lock_seq.go` Has No Protocol Entry

This module has no protocol entry; `Engine` constructs `playerLocks` and `seqDedup` at `engine.go:121-122` for handlers to call

| Caller | Method Called | Location |
| --- | --- | --- |
| `OnPacket` pre-routing dedup check | `CheckAndMark` (login handshake and heartbeat 1001/1003/1005/1007 skipped) | `engine.go:423-435` |
| `handlePlayerLevelReward`, `handleDelegateQuestReward` | `lockPlayer` / `unlockPlayer` | `profile_ability.go:260-261`, `r4_commission.go:259`, `r4_commission.go:309` |
| Two-player operations such as furniture placement | `LockPair` / `UnlockPair` | `garden.go:272-284` |
| Login, 1009, and disconnection | `clearDedupForSession` → `Clear` | `engine.go:314-328`, `engine.go:1181`, `engine.go:1735` |
| Reconnection loop | `HasSession`, `BumpServerSeq`, `ServerSeq`, `ClientSeq`, `Clear` | `engine.go:1280-1302` |

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `Ability.Ability` | `ID`; subtable `LevelInfo`'s `Level` | Loads `CostItemID`, `CostCount`, `RewardItemID` into `AbilityLevels[aid][lv]` (`gamedata.go:2099-2125`) | An ability without config returns `StatusCode_CFG_NOT_FOUND`; a missing target-level row returns `StatusCode_ABILITY_LEVEL_LIMIT` (`profile_ability.go:328-346`) |
| `MoonStone.StoneAreaData` | `SceneID` | Loads `BadgeAreas` and the ascending `BadgeAreaOrder` (`gamedata.go:2005-2037`) | Returns immediately when `LoadSheet` fails; `badgeSceneOrder` falls back to `{1,2,3,4,5,1001,1002,1003}` (`profile_ability.go:409-414`) |
| `MoonStone.StoneUnlockData` | `UnlockID` → `SceneID`, subtable `StoneUnlockDataGroupInfo.BoxID` | Loads `CostItemID`, `CostCount` into `BadgeNodes[scene][box]` (`gamedata.go:2040-2070`) | When a node has no config, `costItemID` stays zero; deduction is skipped and the cell is written as activated directly (`profile_ability.go:500-526`) |
| `MoonStone.StoneRewardQuestData` | `AchieveConditionID` | Loads `BadgeAchieveItem` and `BadgeUnlockAchieves` (`gamedata.go:2071-2096`) | When a condition has no mapped item, `itemID` is zero; the row is skipped and not counted as newly claimed (`profile_ability.go:597-607`) |
| `LaplaceTreeNodes` (embedding `laplaceTreeRewardRows`) | `LaplaceTreeNode{Page, Box}` | Indexed in memory by `buildLaplaceTreeNodes` for rewards after 1634 activation (`laplace_tree.go:252-277`, `profile_ability.go:529-536`) | 4 nodes have no reward row: `{2,2}`, `{4,38}`, `{4,39}`, `{4,40}`; activation only deducts the cost without granting items (`laplace_tree.go:6-7`, `laplace_tree_test.go:82-95`) |
| `Achieve.Achieve` | `ID` | Commission conditions `CondType`/`CountParam`/`Params`; condition count for the badge list | When a commission condition row is missing, log and skip that condition (`r4_commission.go:137-142`); when a badge condition row is missing, the count is taken as 1 (`profile_ability.go:454-463`) |
| `Quest.Quest` + `Quest.ConditionSetGroup` | `ID` | Commission quest's `NewType`, `RewardID`, `IsImmedReward`, and condition ID list (`gamedata.go:1729-1768`) | When the quest row is missing or `NewType != 8`, no advancement occurs; claiming returns `progStatusNotFound` (`r4_commission.go:127-131`, `r4_commission.go:273-277`) |
| `Reward.RewardItemPool` / `Reward.RewardPool` | Reward pool ID | `PoolRewards(meta.RewardID)` expands reward items (`gamedata.go:1837-1904`) | When the reward pool is empty, log and return `progStatusNotFound` without granting items (`r4_commission.go:282-287`) |
| `Spin.SpinItem` / `Make.MakeItem` / `Handicraft.HandicraftItem` | Recipe ID | `LifeRecipe(lifeType, recipeID)` takes `OutputItemID` as the output item (`life.go:135-142`, `life.go:317-331`) | When `e.tables == nil`, the recipe ID is zero, or the output is zero, log and return 0 without advancing the commission (`r4_commission.go:67-83`) |

## 5. Key Call Chains and State Machines

### 5.1 Gomoku State Machine

The board is `[GomokuCellCount]int32` with `GomokuCellCount = 169`, and coordinates map as `row*13+col` (`gomoku.go:32`, `gomoku.go:99-108`). `chessOf` maps the two players to stones 1/2 and other players to 0 (`gomoku.go:160-171`)

| State | Entry Condition | Key Field Changes |
| --- | --- | --- |
| `EGomokuChessBoardStatus_None` | `boardOrCreate` creates a new board or after `reset` | `Player1`/`Player2`/`NextPlayer`/`TurnDeadline` zeroed, `Board` cleared, `Watchers` rebuilt |
| `EGomokuChessBoardStatus_Start` | 4602 both sides ready and escrow processed | `FirstPlayer`/`NextPlayer` set to `p1`, `EscrowDone` set true, `EscrowP1`/`EscrowP2` recorded |
| `EGomokuChessBoardStatus_Playing` | 4617 initiated by one of the two players | `TurnDeadline = deadlineAfter(30)`, broadcast 4619 |
| `EGomokuChessBoardStatus_Over` | 4611 five-in-a-row, 4614 leaving mid-game, `OnFurnitureRemoved` | Record `Winner`/`OverReason`; the 4611 and 4614 branches then call `reset()`, while the `OnFurnitureRemoved` branch keeps the `Over` state; settlement is issued based on the saved escrow amounts |

```mermaid
graph TD
    gomoku_none[None boardOrCreate or reset] -->|4602| gomoku_start[Start escrow deducted EscrowDone]
    gomoku_start -->|4617| gomoku_playing[Playing TurnDeadline 30 seconds]
    gomoku_playing -->|4611 hasFiveInRow| gomoku_over[Over Winner OverReason Win]
    gomoku_playing -->|4614| gomoku_leave[Over OverReason Leave]
    gomoku_playing -->|OnFurnitureRemoved| gomoku_furn[Over Winner 0 OverReason Furniture]
    gomoku_over -->|reset| gomoku_none
    gomoku_leave -->|reset| gomoku_none
```

`OnFurnitureRemoved` does not call `reset()` after setting `Over`; it only calls `settleGomoku` to notify both sides (`gomoku.go:870-887`)

Stone-placement chain: `HandlePlaceStone`, under `m.mu`, sequentially verifies that the state is `Playing`, that `pid == NextPlayer` and `chessOf(pid) != 0`, and that the coordinates are valid and the cell is empty; it then writes the stone and uses `hasFiveInRow` to accumulate in both directions along the four axes `{1,0}`, `{0,1}`, `{1,1}`, `{1,-1}` (`gomoku.go:731-774`, `gomoku.go:110-135`)

When no five is formed, `NextPlayer = opponentOf(pid)` switches and `TurnDeadline` is refreshed; when five is formed, `Over` is set, `Winner`/`OverReason` are recorded, then `reset()` runs; after unlocking, 4613 is broadcast and `settleGomoku` is called (`gomoku.go:782-809`)

`Watchers` are registered at 4604; `participants()` places the two players before the spectators; the 4610 response constructs `watch_players` one by one with `briefInfo` (`gomoku.go:236-248`, `gomoku.go:621-640`, `gomoku.go:645-676`)

### 5.2 Commission Crafting Advancement

`handleLifeCraftTracked` reads the output item's inventory before calling `HandleLifeCraft`; afterward it passes only the increment where `gained > 0` to `advanceDelegateCraft` (`r4_commission.go:37-53`)

```mermaid
graph TD
    commission_craft[1385 SewingReq] -->|handleLifeCraftTracked| commission_wrap[Inventory snapshot]
    commission_wrap -->|HandleLifeCraft| commission_orig[Original handler]
    commission_orig -->|advanceDelegateCraft| commission_gain[gained greater than 0]
    commission_gain -->|Condition match| commission_advance[QuestProgress accumulation]
    commission_advance -->|SendJSON 1718 and 1720| commission_notice[Refresh notification]
    commission_advance -->|QuestStatus_Completed| commission_done[Set status when target met]
    commission_done -->|1725| commission_claim[handleQuestClaimDispatch]
    commission_claim -->|handleDelegateQuestReward| commission_reward[1726 grant pool items by RewardID]
```

Condition matching requires the quest's `NewType == 8`, a status of `QuestStatus_InProgress` or `QuestStatus_IN_PROGRESS`, `Achieve.CondType` equal to the life-profession mapped value, and `Params` containing the output item ID (`r4_commission.go:87-98`, `r4_commission.go:119-155`)

Progress is capped by `CountParam`; once all conditions are met the quest is set to `QuestStatus_Completed`, and when `meta.IsImmedReward` is true it is set to `QuestStatus_Finish` (`r4_commission.go:157-195`)

### 5.3 Ability Level Up

`handlePlayerAbilityLevelUp` reads the current level from `ProfileExtState.Abilities[aid]`; the new level is `curLv + 1`, and the client-reported level is not trusted (`profile_ability.go:315-324`)

| Step | Action | Location |
| --- | --- | --- |
| 1 | Look up `AbilityLevels[aid][newLv]`; an ability without config returns `StatusCode_CFG_NOT_FOUND`, a missing level row returns `StatusCode_ABILITY_LEVEL_LIMIT` | `profile_ability.go:328-346` |
| 2 | `ConsumeItem(pid, CostItemID, CostCount)` deducts the upgrade cost; failure returns `StatusCode_ITEM_NOT_ENOUGH` | `profile_ability.go:355-366` |
| 3 | Deduct one `prevRewardID` item from the previous level | `profile_ability.go:367-369` |
| 4 | Write back `Abilities[aid] = newLv` and `saveProfileExt`, then grant one `RewardItemID` item for the new level | `profile_ability.go:371-381` |
| 5 | `notifyAbilityUnlock` sends 1616 first, then the 1614 response carries the new level and items | `profile_ability.go:383-407` |

### 5.4 Laplace Tree Node Activation (1634)

`handleAbilityBadgePageBoxActive` first checks under `invMu` whether `BadgeActiveBoxes[page]` already contains `boxID`; if already activated, it directly returns 1634 success without deducting any cost (`profile_ability.go:479-498`)

It then takes `CostItemID`/`CostCount` from `BadgeNodes[page][boxID]` and actually deducts the cost, then writes the activated cell and persists it (`profile_ability.go:500-526`)

Rewards iterate `Tables.LaplaceTreeNodes` by `gamedata.LaplaceTreeNode{Page: page, Box: boxID}`, calling `GrantItem` row by row; when there is no reward row, `granted` is empty but activation has already taken effect (`profile_ability.go:528-543`)

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 `PlayerLockTable`: 64 Shards and Locking Rules

| Rule | Content | Location |
| --- | --- | --- |
| Shard mapping | `Lock(pid)` / `Unlock(pid)` operate on `shards[pid&63]`; the same player shares one lock, different players shard by the low 6 bits for concurrency | `lock_seq.go:20-22`, `lock_seq.go:34-43` |
| Paired locking | `LockPair(a, b)` takes `sa = a&63`, `sb = b&63` and acquires in ascending shard order: when `sa < sb`, lock `sa` then `sb`; otherwise lock `sb` then `sa` | `lock_seq.go:50-63` |
| Same shard | When `sa == sb`, lock only once | `lock_seq.go:52-55`, `lock_seq.go:70-73` |
| Release order | `UnlockPair` releases in the reverse order of acquisition | `lock_seq.go:68-81` |
| Deadlock-avoidance invariant | When two goroutines request the same shard pair in opposite player orders, both take the smaller shard first, so they do not wait on each other | `lock_seq.go:45-49`, `lock_seq_test.go:18-22` |
| Instance isolation | The lock table is held by `Engine.playerLocks`; different instances do not affect each other; `lockPlayer` skips when `playerLocks == nil` | `engine.go:78`, `engine.go:121`, `lock_seq.go:83-103`, `lock_seq_test.go:226-248` |

### 6.2 `SeqDeduper`: 100-Entry Ring Window and Takeover Detection

| Rule | Content | Location |
| --- | --- | --- |
| Participation condition | When `pid == 0` or `seqID == 0`, `CheckAndMark` returns false and does not participate in deduplication | `lock_seq.go:134-137`, `engine.go:428-430` |
| Exempt messages | 1001/1003/1005/1007 skip deduplication, avoiding interception by an old window after re-login resets the sequence | `engine.go:423-428` |
| Ring eviction | A hit in `seen` returns true (duplicate packet); the new value is written to `ring[pos]`, `pos = (pos+1) % 100`, and if the overwritten old value is nonzero it is removed from `seen` | `lock_seq.go:148-157` |
| Window semantics | The `ring` length is fixed at `SeqDedupWindowSize = 100`, matching the client's `MAX_CLIENT_RESEND_NUM` limit; old `seq_id` values beyond the window are no longer recognized as duplicates | `lock_seq.go:12-15`, `lock_seq.go:113`, `lock_seq_test.go:126-133` |
| Sequence advancement | `lastClientSeq` is updated only when larger; `BumpServerSeq` likewise advances `lastServerSeq` only when larger | `lock_seq.go:158-160`, `lock_seq.go:194-212` |
| Session marking | `hasSession = true` is set when a nonzero client or server seq is registered; an empty window after restart and after `Clear` both return false | `lock_seq.go:161`, `lock_seq.go:208-210`, `lock_seq.go:223-235` |
| Takeover detection | Reconnection succeeds when `HasSession(pid) && (clientSeq > 0 || serverSeq > 0)`; otherwise `Clear(pid)` makes the client fall back to a full 1005 load | `engine.go:1280-1293` |
| Ownership check | `clearDedupForSession` returns immediately when an online session exists and differs from the caller, so an old session's 1009 cannot clear the new session's window | `engine.go:314-328`, `engine.go:1732-1735` |
| Clearing timing | The window is cleared after a new session is registered, on 1009 exit, on disconnection, on a fresh login, and on reconnection failure | `engine.go:1181`, `engine.go:1735`, `engine.go:327`, `engine.go:1291` |

The public methods of `SeqDeduper` hold the same `mu`; when different `seq_id` values are registered concurrently, mutual exclusion keeps the count correct (`lock_seq.go:138-139`, `lock_seq.go:168-170`, `lock_seq.go:195-196`, `lock_seq_test.go:197-224`)

### 6.3 Gomoku and Business Lock Ordering

| Lock Object | Critical Section | Location |
| --- | --- | --- |
| `GomokuManager.mu` | `boards` table reads/writes, state transitions, stone-placement writes, spectator table and escrow field updates | `gomoku.go:209-212`, `gomoku.go:552-571`, `gomoku.go:738-792` |
| `invMu` | Loading and saving of `SocialExtState`, `ProfileExtState`, `ProgressionState` | `social_music_ext.go:103-125`, `profile_ability.go:320-323`, `r4_commission.go:114-203` |
| `chatMu` | Read snapshot of `privChatHist` | `social_music_ext.go:232-234` |

Escrow deduction executes outside `GomokuManager.mu`, because `ConsumeItem` locks `invMu` internally and calling it while holding the board lock would invert the lock order; after deduction the board lock is re-acquired to recheck both players and the state, and if the recheck fails the deducted amount is refunded (`gomoku.go:495-501`, `gomoku.go:573-594`)

Reward granting, broadcasting, and bookkeeping happen after `m.mu` is unlocked; the win/loss state and escrow amounts are first copied to local variables inside the lock, so subsequent operations do not hold the board lock (`gomoku.go:776-792`, `gomoku.go:830-850`, `gomoku.go:882-886`)

Commission claiming uses `lockPlayer` to exclusively hold the player shard; both the rejection branch and the success branch explicitly call `unlockPlayer`; `claimProgressionGrantLocked` completes item granting and ledger writing inside the lock (`r4_commission.go:259-309`)

### 6.4 Invariants

| Invariant | Implementation |
| --- | --- |
| Critical sections for the same player are serialized | `lockPlayer` takes the same shard by `pid&63` (`lock_seq.go:34-36`, `lock_seq.go:88-92`) |
| Paired operations have no cross-player deadlock | `LockPair` acquires strictly in ascending shard order and `UnlockPair` releases in reverse (`lock_seq.go:50-81`) |
| A duplicate seq does not perform a second business side effect | `OnPacket` calls `CheckAndMark` before routing and returns immediately on a hit (`engine.go:428-435`) |
| Escrow is settled only by the persisted amount | `EscrowP1`/`EscrowP2` are written at matchmaking from `ConsumeItem`'s actual result; `settleGomoku` reads only these two fields, and the client's `coin_num` is not involved (`gomoku.go:577-582`, `gomoku.go:903-914`) |
| No partial deduction is left when either side has insufficient balance | After the second party's deduction fails, `GrantItem` refunds the first party and both escrow amounts are recorded as zero (`gomoku.go:510-519`) |
| The single-player five-in-a-row ledger is isolated by calendar day | `gomokuToday()` generates a `2006-01-02` key; a date mismatch is treated as a new ledger (`gomoku.go:269-307`) |
| Badge nodes and level rewards are re-entrant without duplicate grants | `BadgeActiveBoxes`, `BadgePageRewarded`, `RewardedLevels` are checked for duplicates before deduction or granting (`profile_ability.go:264-272`, `profile_ability.go:485-498`, `profile_ability.go:551-560`) |

## 7. Related Tests and Acceptance Commands

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestHasFiveInRowFourDirections` | Five-in-a-row holds horizontally, vertically, and along both diagonals; four-in-a-row and mixed colors do not | `go test ./internal/game -run TestHasFiveInRowFourDirections -count=1` |
| `TestHasFiveInRowBoundsAndForgedBoard` | Out-of-bounds coordinates, empty cells, a short board, and stray stones are not judged as five-in-a-row | `go test ./internal/game -run TestHasFiveInRowBoundsAndForgedBoard -count=1` |
| `TestSingleRewardValidation` | 4600 returns `BAD_REQ`/`FAIL` respectively for a short board, invalid `self`, out-of-bounds coordinates, a mismatched last stone, forgery, and an all-own-stones board | `go test ./internal/game -run TestSingleRewardValidation -count=1` |
| `TestSingleRewardExtraCoin` | When game coins are used, the cost is actually deducted and `extraRewards` is returned in 4601 | `go test ./internal/game -run TestSingleRewardExtraCoin -count=1` |
| `TestSingleRewardCoinAndReplayGuard` | Insufficient balance, replay within the same game, and the daily cap all reject reward granting | `go test ./internal/game -run TestSingleRewardCoinAndReplayGuard -count=1` |
| `TestOnlineFullMatch` | Full chain of 4602 matchmaking, 4609 board query, 4617 game start, 4611 five-in-a-row, and 4620/4608 settlement | `go test ./internal/game -run TestOnlineFullMatch -count=1` |
| `TestOnlinePlaceStoneValidation` | 4611 returns error codes respectively for no game started, not one's turn, out-of-bounds, and a duplicate occupied cell | `go test ./internal/game -run TestOnlinePlaceStoneValidation -count=1` |
| `TestOnlineWatchFlow` | 4604 spectator registration, 4607 broadcast, and 4610's `watch_players` | `go test ./internal/game -run TestOnlineWatchFlow -count=1` |
| `TestOnlineLeaveSettlement` | 4614 broadcasts 4616 on leaving and settles with the `Leave` reason for the opponent | `go test ./internal/game -run TestOnlineLeaveSettlement -count=1` |
| `TestFurnitureRemovedSettlement` | Furniture removal settles with the `Furniture` reason and produces no winner | `go test ./internal/game -run TestFurnitureRemovedSettlement -count=1` |
| `TestStartPlayAuthorization` | 4617 allows only the two in-room players to start; outside the room and unmatched boards return `StatusCode_MP_PLAYER_NOT_IN_ROOM` | `go test ./internal/game -run TestStartPlayAuthorization -count=1` |
| `TestOnlineStakeCapAndSettlement` | `coin_num` is capped at the limit; when the balance is zero the winner receives only the base reward | `go test ./internal/game -run TestOnlineStakeCapAndSettlement -count=1` |
| `TestOnlineStakeEscrowedFromRealBalance` | With sufficient balance both sides actually deduct escrow; settlement grants only the base reward plus the escrowed amount | `go test ./internal/game -run TestOnlineStakeEscrowedFromRealBalance -count=1` |
| `TestGomokuNoticeContractStrict` | 4606/4607/4613/4616/4608 decode strictly with all fields present, and 4610 is not pushed proactively after matchmaking | `go test ./internal/game -run TestGomokuNoticeContractStrict -count=1` |
| `TestGomokuNoticeWinFlagStrict` | On a five-in-a-row win, 4613 carries `is_win=true` in the chain and triggers settlement | `go test ./internal/game -run TestGomokuNoticeWinFlagStrict -count=1` |
| `TestPlayerLockTableConcurrentPair` | Paired locking on the same and crossing shards has no deadlock and critical sections are serialized | `go test ./internal/game -run TestPlayerLockTableConcurrentPair -count=1` |
| `TestSeqDeduperZeroSeq` | Zero pid or zero `seq_id` does not participate in deduplication or advance the sequence | `go test ./internal/game -run TestSeqDeduperZeroSeq -count=1` |
| `TestSeqDeduperDuplicateAndEviction` | Duplicate `seq_id` is detected; beyond the 100-entry window the earliest value is evicted | `go test ./internal/game -run TestSeqDeduperDuplicateAndEviction -count=1` |
| `TestSeqDeduperClearAndServerSeq` | `Clear` empties the window; `BumpServerSeq` advances only larger values | `go test ./internal/game -run TestSeqDeduperClearAndServerSeq -count=1` |
| `TestSeqDeduperHasSession` | Session marking changes with real sequence registration and clearing; an empty window returns false | `go test ./internal/game -run TestSeqDeduperHasSession -count=1` |
| `TestSeqDeduperConcurrent` | Multiple goroutines registering different `seq_id` have no data race and the count is correct | `go test ./internal/game -run TestSeqDeduperConcurrent -count=1` |
| `TestPlayerLockTablesAreIndependent` | Different lock table instances locking the same pid do not block each other | `go test ./internal/game -run TestPlayerLockTablesAreIndependent -count=1` |
| `TestCommissionCraftProgressAndPoolReward` | Sewing 0/6 advancement, reward pool granting 1000 coins, and duplicate claiming being blocked | `go test ./internal/game -run TestCommissionCraftProgressAndPoolReward -count=1` |
| `TestCommissionMissingConfigSkipsProgress` | When the quest config is missing, condition progress stays at 0 | `go test ./internal/game -run TestCommissionMissingConfigSkipsProgress -count=1` |
| Full-package race check | Run all `internal/game` tests under race detection | `go test ./internal/game -race -count=1` |

The test environment uses a temporary SQLite database and built-in descriptors; `net.Pipe()` constructs a full-duplex connection, with no dependency on external services or fixed ports (`gomoku_test.go:52-92`, `r4_commission_test.go:45-71`)
