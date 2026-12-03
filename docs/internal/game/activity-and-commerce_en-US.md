# Activities, Commerce, Mail, and Energy

> Source files: `internal/game/activity.go`, `internal/game/commerce_generic.go`, `internal/game/ext_routes.go`, `internal/game/mail_energy.go`
> Baseline commit: `61f2604`
> Last verified: 2026-12-03



## 1. Module Positioning and Responsibility Boundaries

### 1.1 Division of Responsibilities Among the Four Files

| File | Responsibility | Implementation Location | Notes |
| --- | --- | --- | --- |
| `activity.go` | Activity login initialization and unified progress advancement for login-driven quests | `PushActivityInitNotices` (`activity.go:75-82`), `advanceActivityDailyLogin` (`activity.go:117-185`), `collectActivityLoginTargets` (`activity.go:194-255`) | On login, writes achievement progress into `QuestProgress` and pushes it via 1720, covering same-day completion in the daily pool and deduplicated login days in the cumulative pool (`activity.go:159-175`) |
| `commerce_generic.go` | Two-dimensional `(rspID, gid)` dispatch of the Generic channel, GM commands, and commerce state flow | `HandleGeneric` (`commerce_generic.go:176-267`), `HandleGmCode` (`commerce_generic.go:282-349`), `HandleMonthCardReward` / `HandleBattlePassBuyExp` / redemption of three code types (`commerce_generic.go:459-721`) | Selects the response opcode by channel number and the business branch by `generic_msg_id`; commerce state is persisted to `player_kv` via `GetArchiveKV` / `SetArchiveKV`, and the in-process `commerceFallback` is used when the store is unavailable (`commerce_generic.go:119-143`) |
| `ext_routes.go` | Real state changes and responses for non-dead-code Reqs without explicit routes | Six login snapshots (`ext_routes.go:76-251`), turntable (`ext_routes.go:962-1097`), restaurant (`ext_routes.go:1104-1309`), other activity reward claims (`ext_routes.go:1329-1752`) | Temporary data is stored uniformly in the `ext_route` namespace (`ext_routes.go:33`, `ext_routes.go:693-738`); an explicit status code is returned when validation conditions are not met |
| `mail_energy.go` | Mail sending/receiving and claiming, energy / vitality queries and purchases | `GrantMail` (`mail_energy.go:215-251`), `handleGetMails` (`mail_energy.go:376-400`), `handleOperateMails` (`mail_energy.go:402-494`), `purchaseEnergyOrVitality` (`mail_energy.go:597-646`) | Mail advances through a state machine and grants rewards in batches under the player lock; energy / vitality purchases are limited daily by `GlobalConfig` tiers, with storage in the `mail` and `energy_vitality` namespaces |

### 1.2 Scope of Non-Responsibility

| Item Not Handled | Basis |
| --- | --- |
| `activity.go` does not handle reward claims | Gift and regular activity reward claims are at `ext_routes.go:761-822` and `ext_routes.go:1363-1408` respectively; the login side only writes progress and pushes (`activity.go:177-184`) |
| `commerce_generic.go` does not parse request bytes | The request map is obtained via `e.decodeReqMap` (`commerce_generic.go:177`, `commerce_generic.go:289`); fields are read with `readUint32Field` / `readStringField` / `readInt64Field` (`commerce_generic.go:152-161`) |
| `ext_routes.go` does not define the route table | The mapping from opcode to handler is at `engine.go:802-1021`; this file only provides the functions that are called |
| None of the four files defines item grant implementations | Grants are in `GrantItem` / `GrantItemsBatch` / `ConsumeItem`; this module only calls them (`ext_routes.go:673`, `ext_routes.go:812`, `ext_routes.go:1015`) |
| `commerce_generic.go` does not construct the 2302/2308 response skeletons | `GenericGameARspBody` / `GenericSceneBRspBody` are at `ext_routes.go:1780-1798`; the handler only fills `params` (`commerce_generic.go:163-172`) |
| `mail_energy.go` does not implement the 1400 chunked push | `pushPackNoticeItems` is at `inventory.go:764-769`, chunking by `packNoticeChunk = 250`; the mail's `mailMaxPerBatch = 150` is the per-mail attachment item-count limit (`mail_energy.go:25`, `mail_energy.go:315-325`) |
| `mail_energy.go` does not determine the source of mail content | `GrantMail` only accepts an already-constructed `PlayerMail` (`mail_energy.go:215`); the construction of default supply mails is in `buildDefaultSupplyMails` in the same file (`mail_energy.go:281-344`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/game/engine.go` | Uplink packets are dispatched by the `OnPacket` switch to this module's handlers; after a successful login, activity snapshots are triggered after 1006 | `engine.go:802-1021`, `engine.go:1396-1398` |
| `internal/gamedata` | The activity main table, gameplay sub-tables, reward pools, and forced open windows are provided by `Tables`; this module only queries them | `activity.go:214-253`, `ext_routes.go:87-237`, `gamedata/activity.go:637-684` |
| `internal/store` | Extended state and commerce state are written to `player_kv` via `GetArchiveKV` / `SetArchiveKV` | `ext_routes.go:701-722`, `commerce_generic.go:124-142` |
| `internal/game/mp_room.go` | The 2304 duration and 2306 ready parameters are constructed on the MP side; turntable and restaurant state does not enter MP | `commerce_generic.go:237`, `commerce_generic.go:243`, `mp_room.go:1723-1739` |
| `internal/game/inventory.go` | Mail claims and energy purchases modify the inventory via `GrantItem` / `GrantItemsBatch` / `ConsumeItem`; 1400 is pushed by the inventory side | `mail_energy.go:471`, `mail_energy.go:623`, `mail_energy.go:633`, `inventory.go:700-769` |

## 2. Core Data Structures and Persistence

### 2.1 Data Structures in `activity.go`

`activityLoginTarget` (`activity.go:61-66`)

| Field | Type | Meaning |
| --- | --- | --- |
| `ActivityID` | `uint32` | Main-table activity ID, used as the reward-claim ledger key (`activity.go:57`) |
| `ConfigID` | `uint32` | Gameplay sub-configuration ID, used for deduplication and cumulative login days (`activity.go:58`) |
| `Kind` | `activityLoginKind` | `activityLoginKindDaily` or `activityLoginKindCumulative` (`activity.go:45-54`) |
| `AchieveID` | `uint32` | Achievement ID, used to look up `Achieves` and write `QuestProgress` |

| Constant / Type | Value | Location | Purpose |
| --- | --- | --- | --- |
| `activityKindQuest` / `activityKindGift` / `activityKindRegular` | `0` / `2` / `4` | `activity.go:23-27` | `NewActivityType` branches |
| `activityBattlePassInfoNoticeID` | `2138` | `activity.go:32` | Shared by the login burst and the buy-exp push |
| `activityLoginDaysCondType` | `82` | `activity.go:38` | Corresponds to the client's `eAchieveCondition.LoginDays` |
| `activityDailyKey(now)` | `2006-01-02` | `activity.go:104-106` | Daily ledger key granularity |
| `regularDailyRefreshPoolID(legacy, random)` | Takes `legacy` when `legacy != 0`, otherwise takes `random` | `activity.go:261-265` | The actual data-table column is `RandomPoolID` |

### 2.2 Data Structures in `commerce_generic.go`

| Structure / Constant | Key Fields or Values | Persistence | Basis |
| --- | --- | --- | --- |
| `commerceMemoryState` | `mu sync.Mutex`, `kv map[string]string` | Not persisted; empty after a process restart | `commerce_generic.go:108-113` |
| `commerceFallback` | `&commerceMemoryState{kv: ...}` | Not persisted | `commerce_generic.go:113` |
| `commerceKey` | `namespace + ":" + pid + ":" + key` | In-memory key format | `commerce_generic.go:115-117` |
| Response opcodes | `2302` / `2304` / `2306` / `2308` | Not persisted | `commerce_generic.go:23-27` |
| The nine gids including `genericMsgDuration` | `1` to `9` | Not persisted | `commerce_generic.go:31-44` |
| `genericRoomDurationSeconds` | `600` | Not persisted; used only as a fallback when there is no room | `commerce_generic.go:46-51` |
| Commerce status codes | Six codes including `StatusCode_AlreadyGotReward` | Not persisted | `commerce_generic.go:55-62` |
| Battle pass fallback values | `battlePassExpPerBuy=1000`, `battlePassDefaultMaxExp=15000`, `battlePassDefaultMaxLevel=15` | Not persisted | `commerce_generic.go:69-72` |
| `monthCardCurrencyConfigKey` | `MoonCard_Rveryday_Currency` | Not persisted; value comes from `GlobalConfig` | `commerce_generic.go:79-84` |
| Namespaces | `prefer_channel`, `dye_scheme`, `month_card`, `battle_pass`, `redemption`, `inherit_code`, `recall_code` | `player_kv` namespaces | `commerce_generic.go:94-104` |

`commerceLoad` reads the store first and reads `commerceFallback` when the read fails or `pid == 0` (`commerce_generic.go:119-131`); `commerceSave` writes `commerceFallback` first and then the store (`commerce_generic.go:133-143`)

### 2.3 Data Structures in `ext_routes.go`

| Structure / Constant | Key Fields or Values | Persistence | Basis |
| --- | --- | --- | --- |
| `activityNoticeSender` | `SendJSON(msgID, packetID uint32, v any) error` | Not persisted | `ext_routes.go:44-46` |
| `activityInitNoticePayload` | `msgID uint32`, `payload map[string]any` | Not persisted | `ext_routes.go:51-54` |
| `extRouteNamespace` | `ext_route` | store namespace | `ext_routes.go:33` |
| Status codes | `StatusCode_OK` / `MODULE_CLOSE` / `REPEAT_GET_REWARD` / `ITEM_NOT_ENOUGH` / `BAD_REQ` | Not persisted | `ext_routes.go:34-38` |
| `activityTurntableStateKey` | `turntable:<activityID>` | `player_kv` key | `ext_routes.go:376-378` |
| Turntable state | `draw_count`, `remaining`, `records[]` (each containing `index`, `itemId`, `itemNum`, `drawTime`) | Stored as a JSON string in `ext_route` | `ext_routes.go:1048-1059` |
| Restaurant state | `grid_list[]` (each with `index`, `food`, `isUnLock`), `dungeon_info` | Stored as a JSON string in `ext_route` | `ext_routes.go:1108-1116`, `ext_routes.go:1189-1190` |
| Reward-claim ledger | Business keys under `claims` with value `true` | Stored as a JSON string in `ext_route` | `ext_routes.go:333-335`, `ext_routes.go:730-738` |
| Other business keys | `fg_bytes`, `reports`, `express_address`, `account_binding`, `freeze`, `sp_operate`, `sandbag:<activityID>`, `wish_txt` | Stored as a JSON string in `ext_route` | `ext_routes.go:749-752`, `ext_routes.go:864-874`, `ext_routes.go:933`, `ext_routes.go:1594-1596`, `ext_routes.go:1612-1614`, `ext_routes.go:1633-1644`, `ext_routes.go:1662-1669`, `ext_routes.go:1718-1720` |

`extRouteLoadState` returns an empty map when `store == nil`, `pid == 0`, the read fails, the string is empty, or JSON decoding fails; `extRouteSaveState` returns `false` and writes no record when `store == nil`, `pid == 0`, or JSON encoding fails (`ext_routes.go:693-723`)

### 2.4 Persistence Summary

| State | Storage Location | Write Path | After Process Restart |
| --- | --- | --- | --- |
| `QuestProgress`, `ActivityLoginDays`, `ActivityLoginDayKey` | `ProgressionState` | `e.saveProgression` (`activity.go:177`) | Read back from the save |
| Commerce preferences, dyeing, month card, battle pass exp, and code-usage flags | Seven namespaces in `player_kv` | `commerceSave` (`commerce_generic.go:133-143`) | Values read back from the store; `commerceFallback` cleared |
| Turntable, restaurant, reward-claim ledger, and temporary text | The `ext_route` namespace in `player_kv` | `extRouteSaveState` (`ext_routes.go:714-723`) | Read back from the store; empty state when `store == nil` |
| Mail list `mails_v2_json` | The `mail` namespace in `player_kv` | `e.saveMails` (`mail_energy.go:365-374`) | Rebuilt and written back via `buildDefaultSupplyMails` when `loadMails` fails to read or decode (`mail_energy.go:346-362`) |
| Daily energy / vitality purchase counts | The `energy_vitality` namespace in `player_kv` | `e.saveDailyBuyState` (`mail_energy.go:536-543`) | Treated as zero when `Day` does not match today (`mail_energy.go:527-529`) |
| `activityLoginTarget`, `activityInitNoticePayload`, request map | Pure in-memory | Inside constructors | Empty after restart |

### 2.5 Data Structures and Persistence in `mail_energy.go`

| Structure / Constant | Key Fields or Values | Persistence | Basis |
| --- | --- | --- | --- |
| `MailRewardItem` | `ItemID:uint32`, `Count:int64`, JSON keys `item_id`, `count` | Serialized with `PlayerMail` | `mail_energy.go:43-49` |
| `PlayerMail` | `MailID`, `State`, `Sender`, `SendTime` (Unix seconds), `Title`, `Content`, `OverdueDay`, `Rewards[]` | Written as a JSON array into `mailNamespace` | `mail_energy.go:51-63`, `mail_energy.go:365-374` |
| `mailNamespace` / `mailStoreKey` | `mail` / `mails_v2_json` | `player_kv` key | `mail_energy.go:22-23` |
| `mailDefaultCount` / `mailMaxPerBatch` | `10000` / `150` | Not persisted; a 150-item limit per supply mail and 10000 units per item | `mail_energy.go:24-25`, `mail_energy.go:315-325` |
| `buyNamespace` / `buyStateKey` | `energy_vitality` / `buy_state_json` | `player_kv` key | `mail_energy.go:27-28` |
| `energyBuyItemID` / `vitalityBuyItemID` | `11` / `10` | Not persisted | `mail_energy.go:29-30` |
| `buyDefaultCurrencyID` / `buyDefaultCost` / `buyDefaultGain` / `buyDefaultTierCount` | `102` / `60` / `60` / `10` | Not persisted; fallback only when configuration is missing | `mail_energy.go:35-38` |
| `energyBuyConfigKey` / `vitalityBuyConfigKey` | `Player_Energy_Buy_Times` / `Player_Vitality_Buy_Times` | Not persisted; values taken from `GlobalConfig` | `mail_energy.go:39-40` |
| `dailyBuyState` | `Day`, `EnergyBuyNum`, `VitalityBuyNum`, JSON keys `day`, `energy_buy_num`, `vitality_buy_num` | Written as JSON into `energy_vitality` | `mail_energy.go:496-510`, `mail_energy.go:536-543` |
| `buyTier` | `currency`, `cost`, `gain` | Not persisted; indexed by the number of purchases made that day | `mail_energy.go:545-552` |

Mail states use string literals: `MailState_UNREAD`, `MailState_UNCLAIM`, `MailState_READED`, `MailState_CLAIMED`; when reading a save, the legacy value `MailState_READ` is normalized to `MailState_READED` (`mail_energy.go:351-355`, `mail_energy.go:428-453`). Operation types use `MailOperateType_READ` / `MailOperateType_CLAIM` / `MailOperateType_CLAIM_ALL` / `MailOperateType_DELETE_ALL_READED` (`mail_energy.go:427-458`)

## 3. Protocol and Entry Point Inventory

The six activity-initialization snapshots are triggered by `engine.go:1398` after 1006; `pushActivityInitNotices` calls `SendJSON(msgID, 0, payload)` for each one in the order given by `activity.go:95-97`

### 3.1 Activity Login Advancement and Reward Claims

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1720 | AchieveNotice | Server → Client | None (pushed by `pushAchievementNotice`, `progression.go:1495`) | `status`; `achieveId`, `count` in `achieves[]`, with `count` as `uint64` |
| 1984 | ActivitySignInDataNotice | Server → Client | None (constructed by `buildActivityInitNotices`, `ext_routes.go:240`) | `info[]`: `activityId`, `openTime` / `closeTime` in milliseconds, `loginDay`, `rewardId` |
| 1990 | ActivityQuestDataNotice | Server → Client | None (`ext_routes.go:241`) | `info[]`: `activityId`, `progressReward`, `rewardAchieve[]`, `openDay=1` |
| 1994 | ActivityRegularDataNotice | Server → Client | None (`ext_routes.go:242`) | `info[]`: `achieveId`, `isReward` in `dailyAchieve[]` / `poolAchieve[]` / `dailyRefreshAchieve[]` |
| 2124 | ActivityGiftDataNotice | Server → Client | None (`ext_routes.go:243`) | `info[]`: `activityId`, `rewardedIdLst[]`, `hasBuy=false` |
| 2138 | ActivityBattlePassInfoNotice (source constant `activityBattlePassInfoNoticeID`) | Server → Client | None (`ext_routes.go:244-248`) | `info[]`: `activityId`, `level`, `totalExp`, `currentExp`, `weekExp`, `hasBuy`, five claim lists; `questInfoLst[]` |
| 2634 | ActivityTurntableDataNotice | Server → Client | None (`ext_routes.go:249`) | `activities[]`: `items` indexed by `index` string, `singleDiscount` |
| 1995 | ActivityRegularRewardReq | Client → Server | `e.handleActivityRegularReward` (`ext_routes.go:1363`) | `activityId:uint32`, `param:uint32`, `poolType:uint32` |
| 1996 | ActivityRegularRewardRsp | Server → Client | None (responded by the handler above) | `status`, `param`, `poolType`, `rewards[]` |
| 2121 | ActivityGiftRewardReq | Client → Server | `e.handleActivityGiftReward` (`ext_routes.go:761`) | `activityId:uint32`, `achieveId:uint32` |
| 2122 | ActivityGiftRewardRsp | Server → Client | None (`ext_routes.go:818`) | `status`, `rewards[]` |
| 1485 | GetCharacterAchievementBadgeAwardReq | Client → Server | `e.handleCharacterAchievementBadgeAward` (`ext_routes.go:1329`) | `characterId:uint32`, `achievementId:uint32` |
| 1486 | GetCharacterAchievementBadgeAwardRsp | Server → Client | None (`ext_routes.go:1347`) | `status`, `updateItems[]`, `rewardedAchievementIdLst[]` |
| 2252 | ActivityInviteRewardClaimReq | Client → Server | `e.handleActivityInviteRewardClaim` (`ext_routes.go:1525`) | `activity_id:uint32`, `condition_id:uint32` |
| 2253 | ActivityInviteRewardClaimRsp | Server → Client | None (`ext_routes.go:1539`) | `status`, `activity_id`, `condition_id`, `rewards[]` |
| 2254 | InviteCodeUseReq | Client → Server | `e.handleInviteCodeUse` (`ext_routes.go:1573`) | `code:string` |
| 2255 | InviteCodeUseRsp | Server → Client | None (`ext_routes.go:1586`) | `status`, `rewards[]` |
| 2263 | AccountNameBindingCancelReq | Client → Server | `e.handleAccountNameBindingCancel` (`ext_routes.go:1592`) | No business fields |
| 2264 | AccountNameBindingCancelRsp | Server → Client | None (`ext_routes.go:1597`) | `status`, `playerId` |
| 4501 | ActivitySandbagRewardReq | Client → Server | `e.handleActivitySandbagReward` (`ext_routes.go:1679`) | `activity_id:uint32`, `seq_list[]` |
| 4502 | ActivitySandbagRewardRsp | Server → Client | None (`ext_routes.go:1698`) | `status`, `activity_id`, `seq_list[]`, `rewards[]` |
| 4503 | ActivitySandbagHitReq | Client → Server | `e.handleActivitySandbagHit` (`ext_routes.go:1656`) | `activity_id:uint32`, `npc_id:uint32` |
| 4504 | ActivitySandbagHitRsp | Server → Client | None (`ext_routes.go:1670`) | `status`, `activity_id`, `npc_id`, `hit_count` |
| 4511 | ActivityRecallRewardClaimReq | Client → Server | `e.handleActivityRecallRewardClaim` (`ext_routes.go:1549`) | `activity_id:uint32`, `condition_id:uint32` |
| 4512 | ActivityRecallRewardClaimRsp | Server → Client | None (`ext_routes.go:1563`) | `status`, `activity_id`, `condition_id`, `rewards[]` |
| 4515 | ActivityUploadWishTxtReq | Client → Server | `e.handleActivityUploadWishTxt` (`ext_routes.go:1709`) | `txt:string`, `activity_id:uint32` |
| 4516 | ActivityUploadWishTxtRsp | Server → Client | None (`ext_routes.go:1721`) | `status`, `txt`, `activity_id` |
| 4519 | ActivityKoiUseItemReq | Client → Server | `e.handleActivityKoiUseItem` (`ext_routes.go:1731`) | `num:uint32`, `activity_id:uint32` |
| 4520 | ActivityKoiUseItemRsp | Server → Client | None (`ext_routes.go:1749`) | `status`, `num`, `codes[]`, `activity_id` |

### 3.2 The Four Generic Channels

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 2301 | GenericGameAReq | Client → Server | `HandleGeneric(e, e.mp, sess, pkt, 2302)` (`engine.go:812-813`) | `generic_msg_id:uint32`, `params[]` |
| 2302 | GenericGameARsp | Server → Client | `replyGeneric` (`commerce_generic.go:163`) | `status`, `generic_msg_id`, `params[]` |
| 2303 | GenericGameBReq | Client → Server | `HandleGeneric(..., 2304)` (`engine.go:814-815`) | `generic_msg_id:uint32`, `params[]` |
| 2304 | GenericGameBRsp | Server → Client | `HandleGeneric` / `genericDurationNotice` (`commerce_generic.go:725-737`) | `status`, `generic_msg_id`, `params[]`, duration in seconds |
| 2305 | GenericSceneAReq | Client → Server | `HandleGeneric(..., 2306)` (`engine.go:816-817`) | `generic_msg_id:uint32`, `params[]` |
| 2306 | GenericSceneARsp | Server → Client | `HandleGeneric` (`commerce_generic.go:250-251`) | `status`, `generic_msg_id`, `params[]`, ready state is BOOL |
| 2307 | GenericSceneBReq | Client → Server | `HandleGeneric(..., 2308)` (`engine.go:818-819`) | `generic_msg_id:uint32`, `params[]` |
| 2308 | GenericSceneBRsp | Server → Client | `HandleGeneric` / `GenericSceneBRspBody` (`ext_routes.go:1796-1798`) | `status`, `generic_msg_id`, `params[]` |

`(rspID, gid)` dispatch matrix (`commerce_generic.go:182-266`)

| gid | Constant Name | Active Channel | Handler Branch | Response Parameters |
| --- | --- | --- | --- | --- |
| 1 | `genericMsgDuration` | 2304 | `GenericDurationParams(genericRoomDurationSeconds)` | One INT parameter, falling back to `600` seconds |
| 2 | `genericMsgDungeonMulti` | 2302 | Echoes `commonParamInt(params, 0)` | One INT parameter |
| 3 | `genericMsgBeaconReady` | 2306 | `mp.SetMemberReady`; returns `StatusCode_MP_NOT_IN_TEAM` on failure | `GenericReadyParams`, one BOOL parameter |
| 4 | `genericMsgWeatherForecast` | 2308 | `GenericWeatherForecastParams(time.Now())` | 12 parameters, with `int_value` = `(hour+i)%24` and `string_value` = `"0"` |
| 5 | `genericMsgDyeScheme` | 2302 | Registers unlocks in the `dye_scheme` namespace | One INT parameter with value `schemeID` |
| 6 | `genericMsgEmotionMoon` | 2304 | Fixed response | Two INT parameters with values `2` and `5` |
| 7 | `genericMsgResetDye` | 2302 | Writes `dye_scheme:reset = "1"` | Empty array |
| 8 | `genericMsgGetPrefer` | 2302 | Reads `prefer_channel:channel` | One INT parameter |
| 9 | `genericMsgSetPrefer` | 2302 | Returns `mpBadReq` for a negative number; otherwise writes `prefer_channel:channel` | One INT parameter |

Other gids return an empty array by channel: the defaults for `2302` and `2306` return `mpOK` (`commerce_generic.go:221-222`, `commerce_generic.go:254`), while the `2308` default echoes the request parameters with `copyGenericParams(req)` (`commerce_generic.go:263`, `commerce_generic.go:269-278`)

### 3.3 Commerce State Flow

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1013 | GmCodeReq | Client → Server | `HandleGmCode` (`commerce_generic.go:282`) | `param:string`, semicolon-separated |
| 1014 | GmCodeRsp | Server → Client | None (`commerce_generic.go:284-286`, `commerce_generic.go:345-348`) | `status`, `result`, `online_players[]`, `reward_infos[]` |
| 2101 | CreatePayOrderReq | Client → Server | `HandleCreatePayOrder` (`commerce_generic.go:365`) | `shopId:uint32`; only this field is read |
| 2102 | CreatePayOrderRsp | Server → Client | None (`commerce_generic.go:368-381`) | `status`, `orderId`, `resultStr` |
| 2104 | PaySendGoodsNotice | Server → Client | None (`commerce_generic.go:382-385`) | `status`, `shopId`, `grids`, `orderId`, `items[]`, `toPlayerId` |
| 2131 | ActivityBattlePassBuyExpReq | Client → Server | `HandleBattlePassBuyExp` (`commerce_generic.go:543`) | `activityBattlePassId:uint32` |
| 2132 | ActivityBattlePassBuyExpRsp | Server → Client | None (`commerce_generic.go:554-573`) | `status`, `activityBattlePassId`, `battlePassLv`, `totalExp`, `currentExp` |
| 2130 | ActivityBattlePassBuyNotice | Server → Client | None (`commerce_generic.go:576-579`) | Same fields as 2132 |
| 2151 | UseRedemptionCodeReq | Client → Server | `HandleUseRedemptionCode` (`commerce_generic.go:602`) | `code:string` |
| 2152 | UseRedemptionCodeRsp | Server → Client | None (`commerce_generic.go:607-636`) | `status`, `code`, `rewards[]` |
| 2309 | MonthCardRewardReq | Client → Server | `HandleMonthCardReward` (`commerce_generic.go:459`) | No business fields |
| 2310 | MonthCardRewardRsp | Server → Client | None (`commerce_generic.go:464-493`) | `status`, `monthCardRewardDays` |
| 2126 | MonthCardNotice | Server → Client | None (`commerce_generic.go:494-496`) | `status`, `over_due_time`, `isRewardToday` |
| 3001 | InheritCodeUseReq | Client → Server | `HandleInheritCodeUse` (`commerce_generic.go:644`) | `code:string` |
| 3002 | InheritCodeUseRsp | Server → Client | None (`commerce_generic.go:649-679`) | `status`, `codeStr`, `rewards[]` |
| 4513 | RecallCodeUseReq | Client → Server | `HandleRecallCodeUse` (`commerce_generic.go:686`) | `code:string` |
| 4514 | RecallCodeUseRsp | Server → Client | None (`commerce_generic.go:691-719`) | `status`, `rewards[]` |

### 3.4 Extended Routes

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 2521 | UploadFGBytesReq | Client → Server | `e.handleUploadFGBytes` (`ext_routes.go:745`) | `info:string`, bytes as base64 under protojson |
| 2522 | UploadFGBytesRsp | Server → Client | None (`ext_routes.go:753`) | `status` |
| 2170 | ReportReq | Client → Server | `e.handleReport` (`ext_routes.go:861`) | `reported_player_id`, `reported_role_name`, `reason`, `chat_content`, `report_status` |
| 2171 | ReportRsp | Server → Client | None (`ext_routes.go:875`) | `status` |
| 2531 | BuyGameCoinReq | Client → Server | `e.handleBuyGameCoin` (`ext_routes.go:885`) | `buy_count:uint32`, range `1..10` |
| 2532 | BuyGameCoinRsp | Server → Client | None (`ext_routes.go:907`) | `status`, `itemDetails[]` |
| 2535 | UnfreezePlayerActionReq | Client → Server | `e.handleUnfreezePlayerAction` (`ext_routes.go:1605`) | `verification_code:uint32` |
| 2536 | UnfreezePlayerActionRsp | Server → Client | None (`ext_routes.go:1615`) | `status` |
| 2571 | GetExpressAddressReq | Client → Server | `e.handleGetExpressAddress` (`ext_routes.go:944`) | No business fields |
| 2572 | GetExpressAddressRsp | Server → Client | None (`ext_routes.go:947`) | `status`, `name`, `phone`, `address`, `items`, `orderNo` |
| 2573 | UploadExpressAddressReq | Client → Server | `e.handleUploadExpressAddress` (`ext_routes.go:918`) | `name`, `phone`, `address`, `items` |
| 2574 | UploadExpressAddressRsp | Server → Client | None (`ext_routes.go:934`) | `status`, `items`, `orderNo` |
| 2635 | ActivityTurntableDrawReq | Client → Server | `e.handleActivityTurntableDraw` (`ext_routes.go:962`) | `activity_id:uint32`, `draw_times:uint32`, `1..10` |
| 2636 | ActivityTurntableDrawRsp | Server → Client | None (`ext_routes.go:969-975`) | `status`, `activity_id`, `rewardIndexes[]`, `rewards[]` |
| 2637 | ActivityTurntableRecordReq | Client → Server | `e.handleActivityTurntableRecord` (`ext_routes.go:1071`) | `activity_id:uint32`, `page:uint32`, `0` treated as `1` |
| 2638 | ActivityTurntableRecordRsp | Server → Client | None (`ext_routes.go:1093`) | `status`, `activity_id`, `page`, `totalPage`, `records[]` |
| 2695 | SPOperateReq | Client → Server | `e.handleSPOperate` (`ext_routes.go:1623`) | `operateType:enum`, `password`, `old_password` |
| 2696 | SPOperateRsp | Server → Client | None (`ext_routes.go:1645`) | `status`, `operateType`, `sp_open_status`, `sp_check_status` |
| 2731 | RestaurantGameInfoReq | Client → Server | `e.handleRestaurantGameInfo` (`ext_routes.go:1104`) | `activity_id:uint32` |
| 2732 | RestaurantGameInfoRsp | Server → Client | None (`ext_routes.go:1122`) | `status`, `activity_id`, `grid_list[]`, `dungeon_info` |
| 2733 | RestaurantGameOperateReq | Client → Server | `e.handleRestaurantGameOperate` (`ext_routes.go:1135`) | `activity_id`, `type:enum`, `buy_pool_id`, `grid:uint32[]` |
| 2734 | RestaurantGameOperateRsp | Server → Client | None (`ext_routes.go:1191`) | `status`, `activity_id`, `grid[]`, `itemDetails[]` |
| 2735 | RestaurantGameEatReq | Client → Server | `e.handleRestaurantGameEat` (`ext_routes.go:1202`) | `activity_id`, `customer_index`, `grid:uint32` |
| 2736 | RestaurantGameEatRsp | Server → Client | None (`ext_routes.go:1226`) | `status`, `customer_index`, `grid[]`, `dungeon_info`, `activity_id` |
| 2739 | RestaurantGameQuestRewardReq | Client → Server | `e.handleRestaurantGameQuestReward` (`ext_routes.go:1281`) | `quest_id:uint32`, `activity_id:uint32` |
| 2740 | RestaurantGameQuestRewardRsp | Server → Client | None (`ext_routes.go:1303`) | `status`, `quest` (only `quest_id`), `itemDetails[]`, `activity_id` |

### 3.5 Mail and Energy / Vitality

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1121 | GetMailsReq | Client → Server | `e.handleGetMails` (`engine.go:462-463`, `mail_energy.go:376`) | No business fields |
| 1122 | GetMailsRsp | Server → Client | None (`mail_energy.go:393-396`) | `status`, `mails[]`, with `send_time` as Unix seconds in string form |
| 1125 | OperateMailsReq | Client → Server | `e.handleOperateMails` (`engine.go:464-465`, `mail_energy.go:402`) | `operate_type:string`, `mail_id:uint32`; `mail_id = 0` means all |
| 1126 | OperateMailsRsp | Server → Client | None (`mail_energy.go:481-487`) | `status`, `mails[]`, `claim_result[]`, `deleted_mail_ids[]`, `operate_type` |
| 1128 | ReceiveMailNotice | Server → Client | None (pushed by `sendMailNotice`, `mail_energy.go:180-192`) | `status`, `mail` (on addition); only `deleted_mail_id` on deletion / expiry |
| 1051 | PlayerEnergyInfoReq | Client → Server | `e.handlePlayerEnergyInfo` (`engine.go:458-459`, `mail_energy.go:648`) | No business fields |
| 1052 | PlayerEnergyInfoRsp | Server → Client | None (`mail_energy.go:653-657`) | `status`, `energyBuyNum`, `energyItem` |
| 1053 | PlayerEnergyBuyReq | Client → Server | `e.handlePlayerEnergyBuy` (`engine.go:460-461`, `mail_energy.go:660`) | No business fields; the tier is determined by the number of purchases made that day |
| 1054 | PlayerEnergyBuyRsp | Server → Client | None (`mail_energy.go:626-645`) | `status`, `energyBuyNum`, `items[]` |
| 1621 | PlayerVitalityReq | Client → Server | `e.handlePlayerVitality` (`engine.go:604-605`, `mail_energy.go:664`) | No business fields |
| 1622 | PlayerVitalityRsp | Server → Client | None (`mail_energy.go:669-673`) | `status`, `vitalityBuyNum`, `items[]` |
| 1623 | PlayerVitalityBuyReq | Client → Server | `e.handlePlayerVitalityBuy` (`engine.go:606-607`, `mail_energy.go:676`) | No business fields |
| 1624 | PlayerVitalityBuyRsp | Server → Client | None (`mail_energy.go:616-645`) | `status`, `vitalityBuyNum`, `items[]` |
| 1400 | PackNotice | Server → Client | None (pushed by `GrantItemsBatch` → `pushPackNoticeItems`, `inventory.go:700-769`) | `items[]`, chunk limit `250` items, per-mail attachment limit `150` items |

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `Activity.Activity` | `ID` (`e.tables.Activities`) | Main-table rows provide `NewActivityType` and the list of valid activities (`activity.go:214`, `ext_routes.go:87-215`) | When a turntable lookup by ID fails, `activityTurntableConfig` returns `false` and 2635 returns `MODULE_CLOSE` (`ext_routes.go:487-490`, `ext_routes.go:989-991`); when a regular reward-claim lookup fails, the daily fixed-reward fallback is used (`ext_routes.go:1461-1463`, `ext_routes.go:1400`) |
| `ActivitySign` | Sub-configuration `ID`, linked via `ActivityID` | `loginDay` and `rewardId` of the sign-in snapshot (`ext_routes.go:88-99`) | When not found, skips that activity and does not append a sign-in entry (`ext_routes.go:88-91`) |
| `ActivityQuest` | `ActivityID` | `rewardAchieve` of the seven-day quest snapshot, cumulative login targets (`ext_routes.go:104-127`, `activity.go:217-223`) | When not found, skips the snapshot entry or moves on to the next gameplay type (`activity.go:217-220`) |
| `ActivityRegular` | `ActivityID` | Entry point for the three reward-pool ID types of regular activities (`activity.go:233-251`, `ext_routes.go:132-153`) | When not found, skips the snapshot entry (`ext_routes.go:131-134`) |
| `ActivityRegularPool` | `poolID` | Achievement IDs, login conditions, and configured rewards (`activity.go:237-251`, `ext_routes.go:1477-1490`) | When not found, the achievement list is empty, no targets are collected, and reward claims use the fixed-reward fallback (`ext_routes.go:320-323`, `ext_routes.go:1478-1481`) |
| `ActivityGift` | `ActivityID` + `Items[].AchieveID` | Gift rewards and the snapshot `rewardedIdLst` (`ext_routes.go:165-171`, `ext_routes.go:831-853`) | When not found or rewards are empty, 2121 returns `StatusCode_CFG_NOT_FOUND` (`ext_routes.go:775-780`, `ext_routes.go:848-850`) |
| `BattlePass` | `activityID` (`e.tables.BattlePasses`) | Buy-exp cap `MaxExp` and level cap `Levels[].Level` (`commerce_generic.go:509-524`) | When the table / entry / field is missing, falls back to `15000` / `15` (`commerce_generic.go:504-511`) |
| `Achieve` | `achieveID` (`e.tables.Achieves`) | `CondType == 82` identifies login-type entries; `CountParam` is the target count (`activity.go:198-201`, `ext_routes.go:786-790`) | When not found, `add` skips that target and reward claims do not enable a progress threshold (`activity.go:198-201`, `ext_routes.go:785-786`) |
| `ActivityTurntable` | `ActivityID` | `CostItemID`, `FirstOneNeedItemNum`, `OneNeedItemNum`, `TurntablePoolID` (`ext_routes.go:501-514`) | When not found, returns `MODULE_CLOSE` (`ext_routes.go:501-504`) |
| `ActivityTurntablePool` | `TurntablePoolID` | Cell `Index`, `ItemID`, `ItemNum`, `LimitNum`, `Weight`, `IsSpecial` (`ext_routes.go:510-513`) | When not found, returns `MODULE_CLOSE`; when an individual prize's item configuration is missing, skips that entry (`ext_routes.go:447-450`) |
| `QuestConditions` | `questID` | Normalization of battle pass daily / weekly / season quest achievements (`ext_routes.go:290-306`) | When the table pointer is nil, both the claim list and the quest list are empty (`ext_routes.go:285-286`) |
| `GlobalConfig` | Key `MoonCard_Rveryday_Currency` | `GlobalInts` yields `[itemID, count]` (`commerce_generic.go:398-403`) | When there are fewer than two entries, the item ID is non-positive or exceeds `uint32`, or the count is non-positive, 2309 returns `StatusCode_FAIL` (`commerce_generic.go:399-402`, `commerce_generic.go:469-475`) |
| `GlobalConfig` | Key `GameCoinBuy` | `GlobalInts` yields `[costItemID, costPerBatch, coinsPerBatch]` (`ext_routes.go:655-659`) | When any of the three is missing or non-positive, uses `102 / 100 / 100` (`ext_routes.go:656-657`, `ext_routes.go:893-896`) |
| `RestaurantGame.RestaurantGameQuest` | `GameQuestID`; when multiple rows exist, takes the smallest row ID | Restaurant quest currency, score, and count (`ext_routes.go:1239-1272`) | When `LoadSheet` fails, the quest is missing, or a key field is 0, falls back to `102 × 50` (`ext_routes.go:1243-1245`, `ext_routes.go:1294-1297`) |
| `ActivityInvite` / `ActivityInviteQuestPool` | `ActivityID` / `InvitorQuestGroup` + `AchieveID` | Shared quest-chain rewards for invites and recalls (`ext_routes.go:1500-1518`) | When the main table, quest chain, or rewards are empty, falls back to `102 × 80` (`ext_routes.go:1530-1533`, `ext_routes.go:1554-1557`) |
| `GlobalConfig` | Keys `Player_Energy_Buy_Times` / `Player_Vitality_Buy_Times` | The raw `GlobalConfig[key]` value is split by comma into tiers, each in the form `currencyID:price:yieldCount`; the number of tiers is the daily purchase limit (`mail_energy.go:554-590`) | When `tables == nil`, the key is empty, the string is empty, or all tiers are invalid, falls back to 10 tiers of `102 / 60 / 60`; an invalid single tier replaces only that tier with the fallback (`mail_energy.go:558-589`) |
| `Item.Item` | `ItemID` (`e.tables.Items`) | Displays mail attachments and verifies item existence before granting (`mail_energy.go:97-104`) | When not found, skips that attachment (`mail_energy.go:98-103`) |
| `Weapon` / `Armor` / `Poster` / `Pet` / Treasure and `Character` | Item IDs or mapped character IDs | Configuration checks for six types of instance items (`mail_energy.go:121-175`) | When the corresponding instance configuration is missing, skips that attachment; `EBagItemTag_Card` / `EBagItemTag_Character` require `Characters[itemID]` or `def.ItemID == itemID` (`mail_energy.go:106-117`, `mail_energy.go:162-175`) |
| `Pet.Pet` | `itemID` (`LoadSheet("Pet", "Pet")`) | Validation of pet-type mail attachments (`mail_energy.go:147-153`) | When `LoadSheet` fails or the row does not exist, skips that attachment (`mail_energy.go:148-153`) |

The forced open window comes from the code constants `activityForcedOpenFrom=2026-01-01` and `activityForcedOpenTo=2077-01-01` (fixed `UTC+8`), not from a configuration-table field; `ActivityOpenWindowMillis` returns its Unix millisecond boundaries, and `activityWindowContains` ignores in-table scheduling (`gamedata/activity.go:658-684`)

Runtime configuration (non-static tables)

| Field | Location | Purpose | Behavior When Missing / Disabled |
| --- | --- | --- | --- |
| `cfg.Server.OpenGM` | `config.go:82` | GM command switch (`commerce_generic.go:283`) | When disabled, 1014 returns `StatusCode_FAIL` (`commerce_generic.go:283-288`) |
| `cfg.Server.MemorialMode` | `config.go:81` | Simulated fulfillment for direct-purchase orders (`commerce_generic.go:367`) | When disabled, 2102 returns `StatusCode_FAIL` (`commerce_generic.go:367-374`) |
| `cfg.Commerce.RedemptionCodeReward` / `InheritCodeReward` / `RecallCodeReward` | `config.go:37-39` | Reward lists for the three code types (`commerce_generic.go:413-421`) | When the list is empty or an entry's item ID / count is 0, rejects the redemption (`commerce_generic.go:424-434`) |
| `cfg.Gameplay.MemorialSupplyMail` | `config.go:56`, default `true` see `config.go:222` | Whether to inject an all-items supply mail on first entry (`mail_energy.go:281-290`) | When the value is `false`, falls back to a single welcome mail (`mail_energy.go:284-286`); when `e.cfg == nil`, continues to construct supply mails from the static tables |

## 5. Key Call Chains and State Machines

### 5.1 Login Advancement and the Six Snapshots

After the login main-data response, `engine.go:1398` calls `PushActivityInitNotices`; `advanceActivityDailyLogin` first advances and saves progress inside `lockPlayer`, clearing the push list on failure, and then the six snapshots are sent in a fixed order. In the snapshots, `openTime` / `closeTime` uniformly take the forced open window's millisecond values (`ext_routes.go:61-69`, `ext_routes.go:95-96`)

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as store
    C->>E: 1005 main-data request
    E->>E: engine.go:1398 PushActivityInitNotices
    E->>E: activity.go:127 lockPlayer and loadProgression
    E->>S: activity.go:177 saveProgression
    E->>C: 1720 AchieveNotice
    E->>C: 1984 1990 1994 2124 2138 2634
```

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `PushActivityInitNotices` obtains `PlayerInfo()` and uses `time.UnixMilli(now)` to advance login quests | `activity.go:75-82` |
| 2 | `collectActivityLoginTargets` uses `ActiveActivitiesOfTypes` to collect the login-condition achievements of the three gameplay types, with the `seen` key `kind:activityID:configID:achieveID` | `activity.go:194-213` |
| 3 | The cumulative pool deduplicates by `ConfigID`, incrementing `ActivityLoginDays` and writing `ActivityLoginDayKey` only when the date key differs | `activity.go:139-154` |
| 4 | The daily pool calls `setAchievementProgress(..., 1)` and enters the push list on every login; the cumulative pool enters the list only when `changedNow && next > 0` | `activity.go:159-175` |
| 5 | When `saveProgression` fails, logs the error and sets `pushes` to empty, then calls `unlockPlayer` | `activity.go:177-181` |
| 6 | `buildActivityInitNotices` constructs the six payloads and `pushActivityInitNotices` sends them in order | `ext_routes.go:76-251`, `activity.go:88-98` |

### 5.2 Turntable Draws

`drawActivityTurntable` is the entry point shared by the 2635 handler and the regression tests; when `draw_times` is `0` or greater than `10`, it returns `BAD_REQ` directly (`ext_routes.go:982-984`)

```mermaid
graph TD
    a[2635 request] --> b[drawActivityTurntable acquires lock]
    b --> c[activityTurntableConfig validates window and sub-configuration]
    c --> d[activityTurntableRemaining merges inventory]
    d --> e[ConsumeItem charges with first-draw discount]
    e --> f[pickActivityTurntableItem selects using roll]
    f --> g[workingRemaining decrements and GrantItem]
    g --> h[records truncated to 50 and state written]
    h --> i[2636 response]
```

| Stage | Operation | Source Location |
| --- | --- | --- |
| Inventory | `activityTurntableRemaining` counts used draws with `records[].index`, then is overridden by `state["remaining"]`, with the result clamped to `[0, LimitNum]` | `ext_routes.go:396-433` |
| Total available draws | Iterates the reward pool accumulating `remaining[index]`; returns `MODULE_CLOSE` when `available < drawTimes` | `ext_routes.go:1001-1007` |
| Charging | `activityTurntableDrawCost` uses `OneNeedItemNum * drawTimes` as the base and adds `FirstOneNeedItemNum - OneNeedItemNum` when `totalDraws == 0`; returns `MODULE_CLOSE` when `CostItemID == 0` and a charge is required | `ext_routes.go:520-529`, `ext_routes.go:1009-1019` |
| Selection | Copies `remaining` to `workingRemaining`; for each draw first computes `activityTurntableWeightTotal`, then passes `rand.Int63n(totalWeight)` as `roll` to `pickActivityTurntableItem`, decrementing `workingRemaining[index]` on a hit | `ext_routes.go:1021-1037`, `ext_routes.go:531-569`, `ext_routes.go:574-586` |
| `roll` bounds | Negative values are clamped to `0`; values not less than the total weight are clamped to `total-1`; weights are accumulated over cells with remaining count greater than 0 | `ext_routes.go:548-553` |
| Granting and recording | Calls `GrantItem` for each `selected`, writing `index`, `itemId`, `itemNum`, `drawTime` (Unix seconds) into the record; returns `MODULE_CLOSE` if any grant fails | `ext_routes.go:1042-1051` |
| Persistence | Appends new records to the old `records`, keeping only the last 50 when `len(records) > 50`; writes `draw_count = totalDraws + drawTimes` and `remaining = workingRemaining`, logging only on save failure | `ext_routes.go:1052-1063` |

2637 record query: `page == 0` is treated as `1`, `pageSize = 5`, `totalPage = ceil(len(records)/5)`; when `start >= len(records)`, `start = end = len(records)`, returning an empty array but still carrying `totalPage` (`ext_routes.go:1071-1097`)

### 5.3 Simplified Restaurant

| Operation | Request | State Change | Response |
| --- | --- | --- | --- |
| Query | 2731 | When there is no record, generates 8 entries `{food: 0, isUnLock: false}` for `index = 1..8` and writes them back to `restaurant` | 2732 returns `grid_list`, `dungeon_info` |
| Purchase | 2733 with `type = Buy` or `"1"` | For each `grid`, first calls `ConsumeItem(pid, 102, 20)`, then `GrantItem(pid, 102, 10)`, setting `food` to `buy_pool_id` | 2734 returns the updated `grid[]` and an empty `itemDetails` array |
| Recycle | 2733 with `type = Recycle` or `"3"` | Verifies the cell's current `food != 0`, then sets `food = 0` directly; calls neither `ConsumeItem` nor `GrantItem` | 2734 same as above |
| Combine | 2733 with `type = Mix` or `"2"` | Reads no state and changes no cells | 2734 returns `StatusCode_MODULE_CLOSE` |
| Eat | 2735 | Verifies `grid` is within `1..len(grids)` and `food != 0`, then sets `food = 0`; produces no currency | 2736 returns `customer_index`, `grid[]`, `dungeon_info` |
| Quest reward claim | 2739 | `extRouteClaimOnce` registers under `restaurant_quest:<activityID>:<questID>`; rewards come from the configuration table or fall back to `102 × 50` | 2740 returns `quest`, `itemDetails`, `activity_id` |

Cell numbers are first normalized via `readUint32Field(map[string]any{"grid": raw}, "grid")`; when `grid == 0` or greater than `len(grids)`, returns `BAD_REQ` and modifies no cells (`ext_routes.go:1149-1165`)

### 5.4 Sign-In Deduplication and the Forced Open Window

`buildActivityInitNotices` deduplicates with `seenSign[config.ID]`: when the same `ActivitySign` sub-configuration is referenced by multiple main-table activities, only one period is sent, avoiding the client displaying multiple sign-in panels with identical rewards (`ext_routes.go:81-92`)

| Field | Source | Source Location |
| --- | --- | --- |
| `activityId` | Main-table row `activity.ID` | `ext_routes.go:94` |
| `openTime` / `closeTime` | `activityWindowOpenMS()` / `activityWindowCloseMS()`, i.e. `gamedata.ActivityOpenWindowMillis()` | `ext_routes.go:61-69`, `ext_routes.go:95-96` |
| `loginDay` | `e.ActivitySignTotalDays(&activity)` | `ext_routes.go:97`, `progression.go:2022` |
| `rewardId` | `e.ActivitySignRewardMask(pid, config.ID)` | `ext_routes.go:98`, `progression.go:2038` |

`ActiveActivitiesOfTypes` returns all valid activities when no type is passed; when types are passed, it filters by the client's `EActivityType` values and sorts by `ID` ascending; `activityWindowContains` judges only by the forced window, and a failure to parse in-table times does not affect filtering (`gamedata/activity.go:632-684`)

### 5.5 Commerce Claims and Code Redemption

| Flow | Gate | Ledger First or Grant First | Responses and Pushes |
| --- | --- | --- | --- |
| 2309 month card | `claimed_day != today`, reward configuration valid, `GrantItem` succeeds | Grants first, then writes `claimed_day` and `reward_days` on success | 2310 + 2126 |
| 2131 buy exp | `exp < maxExp`, with `maxExp` / `maxLevel` from configuration or fallback | Writes `battle_pass:<activityID>` first, then responds | 2132 + 2130 + 2138 |
| 2151 redemption code | Code equals `EXAMPLE2026` / `MEMORIAL2026`, `used != "1"`, configuration list valid | Calls `grantConfiguredRewards` first, then writes `used` on success | 2152 |
| 3001 inherit code | Code equals `EXAMPLEINHERIT`, `used != "1"`, configuration list valid | Same as above | 3002 |
| 4513 recall code | Code equals `EXAMPLERECALL`, `used != "1"`, configuration list valid | Same as above | 4514 |

`commerceRedeemKey` applies `TrimSpace` then `ToUpper` to the input code, so `" EXAMPLE2026 "` and `"example2026"` are treated as the same code (`commerce_generic.go:594-596`, `commerce_generic_test.go:383-389`)

### 5.6 Mail State Machine

The mail list is read from `mails_v2_json` in `loadMails`; when the read fails or decoding fails, it is rebuilt and written back by `buildDefaultSupplyMails` (`mail_energy.go:346-362`). `GrantMail` and both handlers perform state reads and writes inside `lockPlayer` (`mail_energy.go:219-220`, `mail_energy.go:378-379`, `mail_energy.go:410-411`)

| Current State | Operation `operate_type` | Condition | Target State / Result | Basis |
| --- | --- | --- | --- | --- |
| `MailState_UNREAD` | `MailOperateType_READ` | `Rewards` is non-empty | `MailState_UNCLAIM` | `mail_energy.go:427-431` |
| `MailState_UNREAD` | `MailOperateType_READ` | `Rewards` is empty | `MailState_READED` | `mail_energy.go:431-433` |
| Not `MailState_CLAIMED` | `MailOperateType_CLAIM` / `MailOperateType_CLAIM_ALL` | Each reward is further validated by `validMailReward` | Sets the state to `MailState_CLAIMED`, rewards enter `batchGrants` | `mail_energy.go:437-450` |
| `MailState_READED` / `MailState_CLAIMED` | `MailOperateType_DELETE_ALL_READED` | Either condition is met | Added to `deletedIDs`, removed from `kept` | `mail_energy.go:452-457` |
| Other states | `MailOperateType_DELETE_ALL_READED` | Does not meet the above conditions | Keeps the original record | `mail_energy.go:455-457` |
| Unknown operation | Any unlisted value | Default branch | Keeps the original record, state unchanged | `mail_energy.go:458-460` |

The 1125 processing order: `filterExpiredMails` first separates expired mails, then iterates the mails building state changes and `batchGrants`, calls `saveMails` first, then `GrantItemsBatch`, and finally responds with 1126 and pushes one 1128 for each deleted / expired mail (`mail_energy.go:413-493`). Expiry is determined by `now >= SendTime + OverdueDay*86400`, with `SendTime` in Unix seconds (`mail_energy.go:194-208`)

Default supply mails are grouped by six categories of `tags`; after sorting by item ID, one mail is sealed per `mailMaxPerBatch = 150` items, the title appends `(c+1)/totalChunks` when there is more than one chunk, the per-item quantity is `mailDefaultCount = 10000`, and `OverdueDay = 30` (`mail_energy.go:296-343`). When `cfg.Gameplay.MemorialSupplyMail == false` or the static tables are empty, a single `MailState_UNREAD` mail from `buildWelcomeMail` is used instead (`mail_energy.go:262-290`)

### 5.7 Energy / Vitality Purchases

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | Enters `lockPlayer`, selects `energyBuyConfigKey` or `vitalityBuyConfigKey` by `itemID`, and `buyTiers` parses the tiers | `mail_energy.go:597-606` |
| 2 | `loadDailyBuyState` reads the daily count; `state.Day` is set to today's `buyDayKey`, and the corresponding `EnergyBuyNum` / `VitalityBuyNum` is taken | `mail_energy.go:607-612` |
| 3 | When `bought >= len(tiers)`, returns `shopStatusBuyLimit` (`StatusCode_SHOP_GRID_BUY_NUM_LIMIT`) without charging | `mail_energy.go:615-621` |
| 4 | Calls `ConsumeItem` with `currency` / `cost` from `tiers[bought]`; on failure returns `statusItemNotEnough` (`StatusCode_ITEM_NOT_ENOUGH`) without incrementing the count | `mail_energy.go:622-632` |
| 5 | `GrantItem(pid, itemID, tier.gain)` retrieves the full balance `total`, increments the count by one, then writes `saveDailyBuyState` | `mail_energy.go:633-640` |
| 6 | Returns `gachaStatusOK` (`StatusCode_OK`), the updated purchase count, and one `items` entry | `mail_energy.go:641-645` |

The query-side `handlePlayerEnergyInfo` / `handlePlayerVitality` take no lock, reading the current balance directly from `loadInventory` and the daily count from `loadDailyBuyState` (`mail_energy.go:648-674`)

## 6. Concurrency, Lock Order, and Invariants

| Lock / Mechanism | Protected Object | Acquisition Order and Critical Section | Basis |
| --- | --- | --- | --- |
| `e.lockPlayer(pid)` | Activity login progress, turntable state | Acquires the lock first, then `loadProgression` / advances progress / `saveProgression`, and finally `unlockPlayer` | `activity.go:127-181`, `ext_routes.go:986-987` |
| `commerceFallback.mu` | `commerceFallback.kv` | On reads, checks the store first and only `Lock`s to read memory on a miss; on writes, `Lock`s to write memory first and writes the store after `Unlock` | `commerce_generic.go:109-143` |
| `e.sessionsMu.RLock()` | `e.onlineByPID` | Read-only iteration followed by `RUnlock`, used for the `online_players` in the GM response | `commerce_generic.go:353-360` |
| `mp.mu.RLock()` | `MPTeam` member set | Reads the member PID list, immediately `RUnlock`s, then pushes 2304 one by one | `commerce_generic.go:725-737` |
| `e.lockPlayer(pid)` (mail) | Mail list and claim state | 1121 / 1125 / `GrantMail` all acquire the lock first and release it only after `loadMails`, state changes, and `saveMails` | `mail_energy.go:219-220`, `mail_energy.go:378-379`, `mail_energy.go:410-411` |
| `e.lockPlayer(pid)` (purchase) | Daily purchase count and inventory | Charging, granting, `saveDailyBuyState`, and the response all occur under the same player lock | `mail_energy.go:599-600`, `mail_energy.go:623-645` |

`lockPlayer` / `unlockPlayer` are defined at `lock_seq.go:88-100`, with one sharded lock shared per player; no path holding `commerceFallback.mu` and `e.sessionsMu` nested was found in the source

| Invariant | Implementation | Basis |
| --- | --- | --- |
| The same cumulative configuration adds one day per calendar day | `count++` and a key update occur only when `ActivityLoginDayKey[ConfigID] != dayKey`; repeated logins on the same day are deduplicated by `counted` | `activity.go:139-154` |
| The daily pool pushes on every login; the cumulative pool pushes only when progress changes | The two branches construct `pushes` separately, with the cumulative pool requiring `changedNow && next > 0` | `activity.go:159-175` |
| No bogus progress is pushed when progress saving fails | After a `saveProgression` error, `pushes = nil`, and the length is checked after unlocking | `activity.go:177-184` |
| Turntable inventory is not drawn below zero | Draws are rejected when the total available is less than `draw_times`, `workingRemaining` decrements by one per hit, and weights are counted only over cells with remaining greater than 0 | `ext_routes.go:1001-1007`, `ext_routes.go:1026-1037`, `ext_routes.go:535-544` |
| Turntable records keep only the most recent 50 | `records = records[len(records)-50:]` runs before writing state | `ext_routes.go:1052-1056` |
| The same business key can claim a reward once per day | `extRouteClaimOnce` writes `<key>:<YYYY-MM-DD>` in `claims`; permanent keys are written by `extRouteClaimPermanent` | `ext_routes.go:364-371`, `ext_routes.go:730-738` |
| Out-of-bounds restaurant cells do not change state | Validation returns early during iteration, and writing back `grid_list` occurs after the loop | `ext_routes.go:1160-1190` |
| A failed code redemption does not consume the use | When `grantConfiguredRewards` returns an error, the `used` key is not written | `commerce_generic.go:626-634` |
| The same mail is not granted twice by concurrent 1125 requests | The entire claim path is under the player lock, and the `MailState_CLAIMED` branch does not add to `batchGrants` | `mail_energy.go:408-411`, `mail_energy.go:437-450` |
| Mail rewards are not granted when the write fails | A `saveMails` error immediately returns `StatusCode_SYS_ERR`, and `GrantItemsBatch` runs afterwards | `mail_energy.go:464-474` |
| The daily purchase limit is bound to the date | `loadDailyBuyState` returns a zero value when `Day != buyDayKey(time.Now())`, and the incremented count is written only after a successful purchase | `mail_energy.go:527-529`, `mail_energy.go:634-640` |
| The same `mailId` is written only once | `GrantMail` iterates existing mails under the lock, returning an error and pushing nothing when it finds the same `MailID` | `mail_energy.go:222-227` |

`drawActivityTurntable` calls `GrantItem` item by item in its grant loop, and the state write-back occurs after the loop; no rollback path for already-granted items on failure was found in the source (`ext_routes.go:1042-1060`)

## 7. Related Tests and Acceptance Commands

Tests are distributed in the packages `game` and `game_test` under `internal/game`; all commands in the table below include `-count=1` and can be re-run individually by function name

### 7.1 Activity Login and Snapshots

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestActivityLoginCondTypeMatchesLoginDays` | `activityLoginDaysCondType` equals `82` | `go test ./internal/game -run TestActivityLoginCondTypeMatchesLoginDays -count=1` |
| `TestActivityDailyLoginProgressOnLogin` | After login, the daily-pool achievement progress is `1` and 1720 carries that achievement | `go test ./internal/game -run TestActivityDailyLoginProgressOnLogin -count=1` |
| `TestActivityRegularDailyLoginRewardClaimOnce` | 1995 returns `StatusCode_OK` and grants the configured reward on the first call, and `REPEAT_GET_REWARD` on the second | `go test ./internal/game -run TestActivityRegularDailyLoginRewardClaimOnce -count=1` |
| `TestActivityRegularSnapshotCarriesClaimState` | After claiming, `isReward` in 1994 is true | `go test ./internal/game -run TestActivityRegularSnapshotCarriesClaimState -count=1` |
| `TestActivityCumulativeLoginDaysAdvanceByDistinctDays` | The cumulative pool counts one day per calendar day, incrementing across days | `go test ./internal/game -run TestActivityCumulativeLoginDaysAdvanceByDistinctDays -count=1` |
| `TestActivityCumulativeRewardNeedsProgress` | Cumulative reward claims return `Quest_Not_Finish` first, `OK` after the threshold is met, and `REPEAT` on a further claim | `go test ./internal/game -run TestActivityCumulativeRewardNeedsProgress -count=1` |
| `TestActivityInitNoticeSnapshots` | Main-table IDs, sub-configuration deduplication, millisecond windows, and the new-account claim flag in the six snapshots 1984 / 1990 / 1994 / 2124 / 2138 / 2634 | `go test ./internal/game -run TestActivityInitNoticeSnapshots -count=1` |
| `TestLoginPushesActivityInitNotices` | The six snapshots arrive between 1006 and 1016 | `go test ./internal/game -run TestLoginPushesActivityInitNotices -count=1` |

### 7.2 Generic and Commerce

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestGenericGameAChannel` | Dispatch of gid `2` / `5` / `7` / `8` / `9` in 2302 and persistence of the preferred channel | `go test ./internal/game -run TestGenericGameAChannel -count=1` |
| `TestGenericGameBSceneAAndSceneB` | The 12 weather parameters of 2304 gid `6` and 2308 gid `4`, the `BOOL` parameter of 2306 gid `3`, and rejection when there is no team | `go test ./internal/game -run TestGenericGameBSceneAAndSceneB -count=1` |
| `TestEmotionMoonGenericMsgID` | 2304 gid `6` response carries `generic_msg_id = 6` | `go test ./internal/game -run TestEmotionMoonGenericMsgID -count=1` |
| `TestGmCode` | GM disabled returns `FAIL`; when enabled, splits commands by semicolons and executes `goto_scene` | `go test ./internal/game -run TestGmCode -count=1` |
| `TestCommerceFlows` | MemorialMode fulfillment for 2101 / 2102 / 2104, month-card duplicate-claim prevention, and the 2131 purchase cap | `go test ./internal/game -run TestCommerceFlows -count=1` |
| `TestRedemptionCodes` | Status codes for unknown, valid, and duplicate codes among redemption / inherit / recall codes | `go test ./internal/game -run TestRedemptionCodes -count=1` |
| `TestRedemptionCodesGrantItems` | The three code types grant configured items into the inventory; duplicate redemption does not add inventory quantities | `go test ./internal/game -run TestRedemptionCodesGrantItems -count=1` |
| `TestRedemptionGrantFailureDoesNotMarkUsed` | Returns `FAIL` and does not write `used` when granting fails | `go test ./internal/game -run TestRedemptionGrantFailureDoesNotMarkUsed -count=1` |
| `TestMonthCardRewardFollowsGlobalConfig` | 2309 reward items and counts come from `GlobalConfig` and are actually added to the inventory | `go test ./internal/game -run TestMonthCardRewardFollowsGlobalConfig -count=1` |
| `TestBattlePassBuyExpConfiguredCap` | The 2131 cap comes from `BattlePass.MaxExp` and the maximum level | `go test ./internal/game -run TestBattlePassBuyExpConfiguredCap -count=1` |
| `TestBattlePassLevelCapFromConfig` | The level cap comes from the maximum level in `Levels` | `go test ./internal/game -run TestBattlePassLevelCapFromConfig -count=1` |
| `TestBattlePassBuyExpFallbackWithoutConfig` | With an empty table, falls back to `15000` / `15`, and the 16th purchase is rejected | `go test ./internal/game -run TestBattlePassBuyExpFallbackWithoutConfig -count=1` |
| `TestR3Generic2304DurationIntValue` | In the 2304 payload under the strict descriptor, `Params[0].IntValue` does not lose fields | `go test ./internal/game -run TestR3Generic2304DurationIntValue -count=1` |
| `TestR3Generic2306ReadyBoolValue` | 2306's `Params[0].BoolValue` is `COMMON_PARAM_TYPE_BOOL` | `go test ./internal/game -run TestR3Generic2306ReadyBoolValue -count=1` |
| `TestR3Generic2302IntParams` | The INT parameters of 2302's dungeon and preferred-channel gids are readable | `go test ./internal/game -run TestR3Generic2302IntParams -count=1` |
| `TestR3Generic2308ParamsDispatch` | All 12 parameter fields are present for 2308's echo and weather forecast | `go test ./internal/game -run TestR3Generic2308ParamsDispatch -count=1` |
| `TestR3Generic2304DurationPushFrame` | `PushGenericDurationNotice` actually sends a 2304 frame that can be strictly decoded | `go test ./internal/game -run TestR3Generic2304DurationPushFrame -count=1` |
| `TestR3Generic2304DurationRemainSeconds` | Values of the remaining seconds at four boundaries: partially elapsed, already timed out, starting in the future, and no room | `go test ./internal/game -run TestR3Generic2304DurationRemainSeconds -count=1` |

### 7.3 Extended Routes and Turntable

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestR2ExtRestaurantGridAndEat` | The 8 cells of 2732, the enum and repeated grid of 2733, and the grid arrays of 2734/2736 | `go test ./internal/game -run TestR2ExtRestaurantGridAndEat -count=1` |
| `TestR2ExtTurntableRejectsMissingConfig` | For an unconfigured activity, 2635 returns `MODULE_CLOSE` without reward indexes, and 2638 records are empty | `go test ./internal/game -run TestR2ExtTurntableRejectsMissingConfig -count=1` |
| `TestR2ExtTurntableRecordPageSize` | 40 records are split into 8 pages of 5, page 9 is empty, and the default page number is 1 | `go test ./internal/game -run TestR2ExtTurntableRecordPageSize -count=1` |
| `TestR2ExtSPOperateEnum` | A 2695 request by enum name returns `OK` and echoes a valid enum | `go test ./internal/game -run TestR2ExtSPOperateEnum -count=1` |
| `TestR2ExtActivityReplies` | The response fields of 4512 and 4520 are filled in by the handler | `go test ./internal/game -run TestR2ExtActivityReplies -count=1` |
| `TestR2ExtAllReplySchemas` | Strict round-trip of representative field sets for all response opcodes covered in this document | `go test ./internal/game -run TestR2ExtAllReplySchemas -count=1` |
| `TestR2ExtQuestRewardNoNestedActivity` | 2740's `quest` does not contain `activity_id`, while the top level still carries the ID | `go test ./internal/game -run TestR2ExtQuestRewardNoNestedActivity -count=1` |
| `TestActivityGiftRewardUsesConfiguredItems` | 2121 grants per `ActivityGift` configuration and actually adds items to the inventory | `go test ./internal/game -run TestActivityGiftRewardUsesConfiguredItems -count=1` |
| `TestActivityGiftMissingAchieveDoesNotConsumeClaim` | With missing configuration, 2121 returns `CFG_NOT_FOUND` on both calls and the inventory is unchanged | `go test ./internal/game -run TestActivityGiftMissingAchieveDoesNotConsumeClaim -count=1` |
| `TestR2ExtBuyGameCoinUsesConfiguredRatio` | 2531 charges per `GameCoinBuy` and grants game coins | `go test ./internal/game -run TestR2ExtBuyGameCoinUsesConfiguredRatio -count=1` |
| `TestR2ExtBuyGameCoinFallsBackWithoutConfig` | With no table, 2531 uses `102 / 100 / 100` | `go test ./internal/game -run TestR2ExtBuyGameCoinFallsBackWithoutConfig -count=1` |
| `TestR2ExtRestaurantQuestRewardUsesConfiguredTable` | 2739 grants currency and score per configuration; a repeat on the same day returns `REPEAT` | `go test ./internal/game -run TestR2ExtRestaurantQuestRewardUsesConfiguredTable -count=1` |
| `TestR2ExtRestaurantQuestRewardFallsBackWithoutTable` | Falls back to `102 × 50` when the restaurant quest table is missing | `go test ./internal/game -run TestR2ExtRestaurantQuestRewardFallsBackWithoutTable -count=1` |
| `TestR2ExtInviteRewardUsesConfiguredPool` | 2252 and 4511 share the invite quest-chain configuration for grants | `go test ./internal/game -run TestR2ExtInviteRewardUsesConfiguredPool -count=1` |
| `TestR2ExtInviteRewardFallsBackWithoutTable` | Falls back to `102 × 80` when the invite and recall configuration is missing | `go test ./internal/game -run TestR2ExtInviteRewardFallsBackWithoutTable -count=1` |
| `TestActivityTurntableConfigAndCost` | Activity-to-turntable sub-configuration mapping and first-draw / ten-draw costs | `go test ./internal/game -run TestActivityTurntableConfigAndCost -count=1` |
| `TestActivityTurntableWeightedSelectionAndRemaining` | `roll` boundaries at `0` and `total-1`, and cells no longer selected after their remaining count reaches zero | `go test ./internal/game -run TestActivityTurntableWeightedSelectionAndRemaining -count=1` |
| `TestActivityTurntableDrawGrantsOutfitAndPersists` | Actual charging, the outfit reward branch, persistence of `draw_count` and `remaining`, and the 2634 echo | `go test ./internal/game -run TestActivityTurntableDrawGrantsOutfitAndPersists -count=1` |
| `TestActivityTurntableRejectsUnknownActivity` | An unknown activity is neither charged nor granted rewards | `go test ./internal/game -run TestActivityTurntableRejectsUnknownActivity -count=1` |

### 7.4 Mail and Energy / Vitality

| Test Function | Verification Content | Command |
| --- | --- | --- |
| `TestR3ReceiveMailNoticeStrictGrantAndDedup` | 1128 addition-notification fields, Unix-second send time, and deduplication by `mailId` | `go test ./internal/game -run TestR3ReceiveMailNoticeStrictGrantAndDedup -count=1` |
| `TestR3ReceiveMailNoticeStrictDelete` | The `deleted_mail_id` semantics of the 1128 deletion notification | `go test ./internal/game -run TestR3ReceiveMailNoticeStrictDelete -count=1` |
| `TestR3ReceiveMailNoticeStrictExpiry` | Semantics of the 1128 expiry-deletion notification | `go test ./internal/game -run TestR3ReceiveMailNoticeStrictExpiry -count=1` |
| `TestR3MailRewardsSkipInvalidInstanceConfigurations` | Attachments are skipped when the configuration of any of the six instance-item types is missing | `go test ./internal/game -run TestR3MailRewardsSkipInvalidInstanceConfigurations -count=1` |
| `TestMailClaimAllRejectsReplay` | A repeated 1125 claim-all request does not grant rewards again | `go test ./internal/game -run TestMailClaimAllRejectsReplay -count=1` |
| `TestMemorialSupplyMailDisabledSendsNoAllItemsMail` | With the switch disabled, 1122 contains only one welcome mail with no rewards | `go test ./internal/game -run TestMemorialSupplyMailDisabledSendsNoAllItemsMail -count=1` |
| `TestMemorialSupplyMailEnabledKeepsAllItemsMail` | With the switch enabled, 1122 contains a supply mail with rewards | `go test ./internal/game -run TestMemorialSupplyMailEnabledKeepsAllItemsMail -count=1` |
| `TestEnergyBuyChargesCurrencyAndCountsDaily` | 1053 actually charges currency and increments `energyBuyNum` | `go test ./internal/game -run TestEnergyBuyChargesCurrencyAndCountsDaily -count=1` |
| `TestEnergyBuyInsufficientBalanceRejects` | With insufficient balance, 1054 returns `ITEM_NOT_ENOUGH` and grants nothing | `go test ./internal/game -run TestEnergyBuyInsufficientBalanceRejects -count=1` |
| `TestEnergyBuyDailyLimitEnforced` | Returns the purchase-limit status when the daily count reaches the number of tiers | `go test ./internal/game -run TestEnergyBuyDailyLimitEnforced -count=1` |
| `TestVitalityBuyChargesCurrencyAndCountsDaily` | 1623 actually charges currency and increments `vitalityBuyNum` | `go test ./internal/game -run TestVitalityBuyChargesCurrencyAndCountsDaily -count=1` |
| `TestEnergyBuyUsesConfiguredTiersOverHardcoded` | 1053 uses `GlobalConfig` tiers instead of hardcoded values | `go test ./internal/game -run TestEnergyBuyUsesConfiguredTiersOverHardcoded -count=1` |
| `TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig` | With no configuration, falls back to 10 tiers of `102 / 60 / 60` | `go test ./internal/game -run TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig -count=1` |
| `TestEnergyBuyInvalidTierKeepsFollowingTiers` | When a single tier is invalid, only that tier falls back and subsequent tiers remain in effect | `go test ./internal/game -run TestEnergyBuyInvalidTierKeepsFollowingTiers -count=1` |

Package-level commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/game -run 'TestActivity\|TestGeneric\|TestCommerce\|TestRedemption\|TestMonthCard\|TestBattlePass\|TestR3Generic\|TestR2Ext\|TestR3ReceiveMail\|TestR3Mail\|TestMail\|TestMemorialSupplyMail\|TestEnergyBuy\|TestVitalityBuy' -count=1` | Runs all test-name prefixes referenced in this document |
| `go test ./internal/game -count=1` | Runs all tests in the package |
| `go test ./internal/game -race -count=1` | Runs all tests in the package under race detection |

Tests construct sessions and storage with `net.Pipe` or temporary SQLite files, and protocol data comes from built-in descriptors, requiring no external service or fixed port (`commerce_generic_test.go:42-60`, `r2_ext_routes_test.go:32-37`, `r3_activity_test.go:20-27`)
