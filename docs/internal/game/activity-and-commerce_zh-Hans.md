# 活动、商业化与邮件体力

> 覆盖源码：`internal/game/activity.go`、`internal/game/commerce_generic.go`、`internal/game/ext_routes.go`、`internal/game/mail_energy.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03



## 1. 模块定位与职责边界

### 1.1 四者分工

| 文件 | 职责 | 实现位置 | 说明 |
| --- | --- | --- | --- |
| `activity.go` | 活动登录初始化与登录驱动任务的统一进度推进 | `PushActivityInitNotices`（`activity.go:75-82`）、`advanceActivityDailyLogin`（`activity.go:117-185`）、`collectActivityLoginTargets`（`activity.go:194-255`） | 登录时把成就进度写入 `QuestProgress` 并经 1720 推送，覆盖每日池的当日完成与累计池的去重登录天数（`activity.go:159-175`） |
| `commerce_generic.go` | Generic 通道的 `(rspID, gid)` 二维分派、GM 指令与商业化状态流 | `HandleGeneric`（`commerce_generic.go:176-267`）、`HandleGmCode`（`commerce_generic.go:282-349`）、`HandleMonthCardReward` / `HandleBattlePassBuyExp` / 三类码兑换（`commerce_generic.go:459-721`） | 按通道号选响应 opcode，按 `generic_msg_id` 选业务分支；商业化状态经 `GetArchiveKV` / `SetArchiveKV` 落到 `player_kv`，store 不可用时用进程内 `commerceFallback`（`commerce_generic.go:119-143`） |
| `ext_routes.go` | 未显式路由的非死代码 Req 的真实状态变更与回包 | 六条登录快照（`ext_routes.go:76-251`）、转盘（`ext_routes.go:962-1097`）、餐厅（`ext_routes.go:1104-1309`）、其它活动领奖（`ext_routes.go:1329-1752`） | 临时数据统一落在 `ext_route` 命名空间（`ext_routes.go:33`、`ext_routes.go:693-738`），未满足校验条件时回明确状态码 |
| `mail_energy.go` | 邮件收发与领取、体力 / 活力查询购买 | `GrantMail`（`mail_energy.go:215-251`）、`handleGetMails`（`mail_energy.go:376-400`）、`handleOperateMails`（`mail_energy.go:402-494`）、`purchaseEnergyOrVitality`（`mail_energy.go:597-646`） | 邮件按状态机推进并在玩家锁内批量发货，体力 / 活力按 `GlobalConfig` 档位每日限购，存储落在 `mail` 与 `energy_vitality` 两个命名空间 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| `activity.go` 不处理领奖 | 贺礼与常规活动的领奖分别在 `ext_routes.go:761-822`、`ext_routes.go:1363-1408`，登录侧只写进度与推送（`activity.go:177-184`） |
| `commerce_generic.go` 不解析请求字节 | 请求 map 由 `e.decodeReqMap` 得到（`commerce_generic.go:177`、`commerce_generic.go:289`），字段读取用 `readUint32Field` / `readStringField` / `readInt64Field`（`commerce_generic.go:152-161`） |
| `ext_routes.go` 不定义路由表 | opcode 到 handler 的映射在 `engine.go:802-1021`，本文件只提供被调函数 |
| 四个文件都不定义道具发放实现 | 发放在 `GrantItem` / `GrantItemsBatch` / `ConsumeItem` 中，本模块只调用（`ext_routes.go:673`、`ext_routes.go:812`、`ext_routes.go:1015`） |
| `commerce_generic.go` 不构造 2302/2308 回包骨架 | `GenericGameARspBody` / `GenericSceneBRspBody` 在 `ext_routes.go:1780-1798`，处理器只填 `params`（`commerce_generic.go:163-172`） |
| `mail_energy.go` 不实现 1400 的分片推送 | `pushPackNoticeItems` 在 `inventory.go:764-769`，按 `packNoticeChunk = 250` 分片；邮件的 `mailMaxPerBatch = 150` 是每封邮件附件条数上限（`mail_energy.go:25`、`mail_energy.go:315-325`） |
| `mail_energy.go` 不决定邮件内容来源 | `GrantMail` 只接收已构造的 `PlayerMail`（`mail_energy.go:215`）；默认补给邮件的构造在同文件 `buildDefaultSupplyMails`（`mail_energy.go:281-344`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/game/engine.go` | 上行包由 `OnPacket` 的 switch 分派到本模块的 handler；登录成功后在 1006 之后触发活动快照 | `engine.go:802-1021`、`engine.go:1396-1398` |
| `internal/gamedata` | 活动主表、玩法子表、奖池与强制开放窗由 `Tables` 提供，本模块只查询 | `activity.go:214-253`、`ext_routes.go:87-237`、`gamedata/activity.go:637-684` |
| `internal/store` | 扩展状态与商业化状态经 `GetArchiveKV` / `SetArchiveKV` 写入 `player_kv` | `ext_routes.go:701-722`、`commerce_generic.go:124-142` |
| `internal/game/mp_room.go` | 2304 时长与 2306 就绪参数由 MP 侧构造，转盘与餐厅状态不进入 MP | `commerce_generic.go:237`、`commerce_generic.go:243`、`mp_room.go:1723-1739` |
| `internal/game/inventory.go` | 邮件领取与体力购买经 `GrantItem` / `GrantItemsBatch` / `ConsumeItem` 改背包，1400 由背包侧推送 | `mail_energy.go:471`、`mail_energy.go:623`、`mail_energy.go:633`、`inventory.go:700-769` |

## 2. 核心数据结构与持久化

### 2.1 `activity.go` 的数据结构

`activityLoginTarget`（`activity.go:61-66`）

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `ActivityID` | `uint32` | 主表活动 ID，用于领奖账本键（`activity.go:57`） |
| `ConfigID` | `uint32` | 玩法子配置 ID，用于去重与累计登录天数（`activity.go:58`） |
| `Kind` | `activityLoginKind` | `activityLoginKindDaily` 或 `activityLoginKindCumulative`（`activity.go:45-54`） |
| `AchieveID` | `uint32` | 成就编号，用于查 `Achieves` 与写 `QuestProgress` |

| 常量 / 类型 | 值 | 位置 | 用途 |
| --- | --- | --- | --- |
| `activityKindQuest` / `activityKindGift` / `activityKindRegular` | `0` / `2` / `4` | `activity.go:23-27` | `NewActivityType` 分支 |
| `activityBattlePassInfoNoticeID` | `2138` | `activity.go:32` | 登录 burst 与买经验推送共用 |
| `activityLoginDaysCondType` | `82` | `activity.go:38` | 对应客户端 `eAchieveCondition.LoginDays` |
| `activityDailyKey(now)` | `2006-01-02` | `activity.go:104-106` | 每日账本键粒度 |
| `regularDailyRefreshPoolID(legacy, random)` | `legacy != 0` 时取 `legacy`，否则取 `random` | `activity.go:261-265` | 数据表真实列是 `RandomPoolID` |

### 2.2 `commerce_generic.go` 的数据结构

| 结构 / 常量 | 关键字段或值 | 持久化 | 依据 |
| --- | --- | --- | --- |
| `commerceMemoryState` | `mu sync.Mutex`、`kv map[string]string` | 不持久化，进程重启为空 | `commerce_generic.go:108-113` |
| `commerceFallback` | `&commerceMemoryState{kv: ...}` | 不持久化 | `commerce_generic.go:113` |
| `commerceKey` | `namespace + ":" + pid + ":" + key` | 内存键格式 | `commerce_generic.go:115-117` |
| 响应 opcode | `2302` / `2304` / `2306` / `2308` | 不持久化 | `commerce_generic.go:23-27` |
| `genericMsgDuration` 等九个 gid | `1` 到 `9` | 不持久化 | `commerce_generic.go:31-44` |
| `genericRoomDurationSeconds` | `600` | 不持久化，仅作无房间时兜底 | `commerce_generic.go:46-51` |
| 商业化状态码 | `StatusCode_AlreadyGotReward` 等六个 | 不持久化 | `commerce_generic.go:55-62` |
| 战令兜底值 | `battlePassExpPerBuy=1000`、`battlePassDefaultMaxExp=15000`、`battlePassDefaultMaxLevel=15` | 不持久化 | `commerce_generic.go:69-72` |
| `monthCardCurrencyConfigKey` | `MoonCard_Rveryday_Currency` | 不持久化，值来自 `GlobalConfig` | `commerce_generic.go:79-84` |
| 命名空间 | `prefer_channel`、`dye_scheme`、`month_card`、`battle_pass`、`redemption`、`inherit_code`、`recall_code` | `player_kv` 命名空间 | `commerce_generic.go:94-104` |

`commerceLoad` 先读 store，读失败或 `pid == 0` 时读 `commerceFallback`（`commerce_generic.go:119-131`）；`commerceSave` 先写 `commerceFallback`，再写 store（`commerce_generic.go:133-143`）

### 2.3 `ext_routes.go` 的数据结构

| 结构 / 常量 | 关键字段或值 | 持久化 | 依据 |
| --- | --- | --- | --- |
| `activityNoticeSender` | `SendJSON(msgID, packetID uint32, v any) error` | 不持久化 | `ext_routes.go:44-46` |
| `activityInitNoticePayload` | `msgID uint32`、`payload map[string]any` | 不持久化 | `ext_routes.go:51-54` |
| `extRouteNamespace` | `ext_route` | store 命名空间 | `ext_routes.go:33` |
| 状态码 | `StatusCode_OK` / `MODULE_CLOSE` / `REPEAT_GET_REWARD` / `ITEM_NOT_ENOUGH` / `BAD_REQ` | 不持久化 | `ext_routes.go:34-38` |
| `activityTurntableStateKey` | `turntable:<activityID>` | `player_kv` 键 | `ext_routes.go:376-378` |
| 转盘状态 | `draw_count`、`remaining`、`records[]`（每条含 `index`、`itemId`、`itemNum`、`drawTime`） | JSON 字符串存入 `ext_route` | `ext_routes.go:1048-1059` |
| 餐厅状态 | `grid_list[]`（每项 `index`、`food`、`isUnLock`）、`dungeon_info` | JSON 字符串存入 `ext_route` | `ext_routes.go:1108-1116`、`ext_routes.go:1189-1190` |
| 领奖账本 | `claims` 下的业务键，值为 `true` | JSON 字符串存入 `ext_route` | `ext_routes.go:333-335`、`ext_routes.go:730-738` |
| 其它业务键 | `fg_bytes`、`reports`、`express_address`、`account_binding`、`freeze`、`sp_operate`、`sandbag:<activityID>`、`wish_txt` | JSON 字符串存入 `ext_route` | `ext_routes.go:749-752`、`ext_routes.go:864-874`、`ext_routes.go:933`、`ext_routes.go:1594-1596`、`ext_routes.go:1612-1614`、`ext_routes.go:1633-1644`、`ext_routes.go:1662-1669`、`ext_routes.go:1718-1720` |

`extRouteLoadState` 在 `store == nil`、`pid == 0`、读失败、空串或 JSON 解码失败时返回空映射；`extRouteSaveState` 在 `store == nil`、`pid == 0` 或 JSON 编码失败时返回 `false` 且不写记录（`ext_routes.go:693-723`）

### 2.4 持久化汇总

| 状态 | 落点 | 写入路径 | 进程重启后 |
| --- | --- | --- | --- |
| `QuestProgress`、`ActivityLoginDays`、`ActivityLoginDayKey` | `ProgressionState` | `e.saveProgression`（`activity.go:177`） | 从存档读回 |
| 商业化偏好、染色、月卡、战令经验与码使用标记 | `player_kv` 的七个命名空间 | `commerceSave`（`commerce_generic.go:133-143`） | store 中的值读回；`commerceFallback` 清空 |
| 转盘、餐厅、领奖账本与临时文本 | `player_kv` 的 `ext_route` 命名空间 | `extRouteSaveState`（`ext_routes.go:714-723`） | 从 store 读回；`store == nil` 时状态为空 |
| 邮件列表 `mails_v2_json` | `player_kv` 的 `mail` 命名空间 | `e.saveMails`（`mail_energy.go:365-374`） | `loadMails` 读不到或解码失败时按 `buildDefaultSupplyMails` 重建并写回（`mail_energy.go:346-362`） |
| 当日体力 / 活力购买次数 | `player_kv` 的 `energy_vitality` 命名空间 | `e.saveDailyBuyState`（`mail_energy.go:536-543`） | `Day` 与今日不一致时按零计数使用（`mail_energy.go:527-529`） |
| `activityLoginTarget`、`activityInitNoticePayload`、请求 map | 纯内存 | 构造函数内 | 重启后为空 |

### 2.5 `mail_energy.go` 的数据结构与持久化

| 结构 / 常量 | 关键字段或值 | 持久化 | 依据 |
| --- | --- | --- | --- |
| `MailRewardItem` | `ItemID:uint32`、`Count:int64`，JSON 键 `item_id`、`count` | 随 `PlayerMail` 序列化 | `mail_energy.go:43-49` |
| `PlayerMail` | `MailID`、`State`、`Sender`、`SendTime`（Unix 秒）、`Title`、`Content`、`OverdueDay`、`Rewards[]` | JSON 数组写入 `mailNamespace` | `mail_energy.go:51-63`、`mail_energy.go:365-374` |
| `mailNamespace` / `mailStoreKey` | `mail` / `mails_v2_json` | `player_kv` 键 | `mail_energy.go:22-23` |
| `mailDefaultCount` / `mailMaxPerBatch` | `10000` / `150` | 不持久化，每封补给邮件 150 件上限、每件 10000 个 | `mail_energy.go:24-25`、`mail_energy.go:315-325` |
| `buyNamespace` / `buyStateKey` | `energy_vitality` / `buy_state_json` | `player_kv` 键 | `mail_energy.go:27-28` |
| `energyBuyItemID` / `vitalityBuyItemID` | `11` / `10` | 不持久化 | `mail_energy.go:29-30` |
| `buyDefaultCurrencyID` / `buyDefaultCost` / `buyDefaultGain` / `buyDefaultTierCount` | `102` / `60` / `60` / `10` | 不持久化，仅作缺配置兜底 | `mail_energy.go:35-38` |
| `energyBuyConfigKey` / `vitalityBuyConfigKey` | `Player_Energy_Buy_Times` / `Player_Vitality_Buy_Times` | 不持久化，值取 `GlobalConfig` | `mail_energy.go:39-40` |
| `dailyBuyState` | `Day`、`EnergyBuyNum`、`VitalityBuyNum`，JSON 键 `day`、`energy_buy_num`、`vitality_buy_num` | JSON 写入 `energy_vitality` | `mail_energy.go:496-510`、`mail_energy.go:536-543` |
| `buyTier` | `currency`、`cost`、`gain` | 不持久化，按日已购次数索引 | `mail_energy.go:545-552` |

邮件状态取字符串字面量：`MailState_UNREAD`、`MailState_UNCLAIM`、`MailState_READED`、`MailState_CLAIMED`；读取存档时把旧值 `MailState_READ` 归一为 `MailState_READED`（`mail_energy.go:351-355`、`mail_energy.go:428-453`）。操作类型取 `MailOperateType_READ` / `MailOperateType_CLAIM` / `MailOperateType_CLAIM_ALL` / `MailOperateType_DELETE_ALL_READED`（`mail_energy.go:427-458`）

## 3. 协议与入口清单

活动初始化六条快照由 `engine.go:1398` 在 1006 之后触发；`pushActivityInitNotices` 按 `activity.go:95-97` 的顺序逐条 `SendJSON(msgID, 0, payload)`

### 3.1 活动登录推进与领奖

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1720 | AchieveNotice | 服务端→客户端 | 无（由 `pushAchievementNotice` 推送，`progression.go:1495`） | `status`；`achieves[]` 的 `achieveId`、`count`，`count` 为 `uint64` |
| 1984 | ActivitySignInDataNotice | 服务端→客户端 | 无（由 `buildActivityInitNotices` 构造，`ext_routes.go:240`） | `info[]`：`activityId`、`openTime` / `closeTime` 毫秒、`loginDay`、`rewardId` |
| 1990 | ActivityQuestDataNotice | 服务端→客户端 | 无（`ext_routes.go:241`） | `info[]`：`activityId`、`progressReward`、`rewardAchieve[]`、`openDay=1` |
| 1994 | ActivityRegularDataNotice | 服务端→客户端 | 无（`ext_routes.go:242`） | `info[]`：`dailyAchieve[]` / `poolAchieve[]` / `dailyRefreshAchieve[]` 的 `achieveId`、`isReward` |
| 2124 | ActivityGiftDataNotice | 服务端→客户端 | 无（`ext_routes.go:243`） | `info[]`：`activityId`、`rewardedIdLst[]`、`hasBuy=false` |
| 2138 | ActivityBattlePassInfoNotice（源码常量 `activityBattlePassInfoNoticeID`） | 服务端→客户端 | 无（`ext_routes.go:244-248`） | `info[]`：`activityId`、`level`、`totalExp`、`currentExp`、`weekExp`、`hasBuy`、五个领取列表；`questInfoLst[]` |
| 2634 | ActivityTurntableDataNotice | 服务端→客户端 | 无（`ext_routes.go:249`） | `activities[]`：`items` 按 `index` 字符串索引、`singleDiscount` |
| 1995 | ActivityRegularRewardReq | 客户端→服务端 | `e.handleActivityRegularReward`（`ext_routes.go:1363`） | `activityId:uint32`、`param:uint32`、`poolType:uint32` |
| 1996 | ActivityRegularRewardRsp | 服务端→客户端 | 无（由上述 handler 回包） | `status`、`param`、`poolType`、`rewards[]` |
| 2121 | ActivityGiftRewardReq | 客户端→服务端 | `e.handleActivityGiftReward`（`ext_routes.go:761`） | `activityId:uint32`、`achieveId:uint32` |
| 2122 | ActivityGiftRewardRsp | 服务端→客户端 | 无（`ext_routes.go:818`） | `status`、`rewards[]` |
| 1485 | GetCharacterAchievementBadgeAwardReq | 客户端→服务端 | `e.handleCharacterAchievementBadgeAward`（`ext_routes.go:1329`） | `characterId:uint32`、`achievementId:uint32` |
| 1486 | GetCharacterAchievementBadgeAwardRsp | 服务端→客户端 | 无（`ext_routes.go:1347`） | `status`、`updateItems[]`、`rewardedAchievementIdLst[]` |
| 2252 | ActivityInviteRewardClaimReq | 客户端→服务端 | `e.handleActivityInviteRewardClaim`（`ext_routes.go:1525`） | `activity_id:uint32`、`condition_id:uint32` |
| 2253 | ActivityInviteRewardClaimRsp | 服务端→客户端 | 无（`ext_routes.go:1539`） | `status`、`activity_id`、`condition_id`、`rewards[]` |
| 2254 | InviteCodeUseReq | 客户端→服务端 | `e.handleInviteCodeUse`（`ext_routes.go:1573`） | `code:string` |
| 2255 | InviteCodeUseRsp | 服务端→客户端 | 无（`ext_routes.go:1586`） | `status`、`rewards[]` |
| 2263 | AccountNameBindingCancelReq | 客户端→服务端 | `e.handleAccountNameBindingCancel`（`ext_routes.go:1592`） | 无业务字段 |
| 2264 | AccountNameBindingCancelRsp | 服务端→客户端 | 无（`ext_routes.go:1597`） | `status`、`playerId` |
| 4501 | ActivitySandbagRewardReq | 客户端→服务端 | `e.handleActivitySandbagReward`（`ext_routes.go:1679`） | `activity_id:uint32`、`seq_list[]` |
| 4502 | ActivitySandbagRewardRsp | 服务端→客户端 | 无（`ext_routes.go:1698`） | `status`、`activity_id`、`seq_list[]`、`rewards[]` |
| 4503 | ActivitySandbagHitReq | 客户端→服务端 | `e.handleActivitySandbagHit`（`ext_routes.go:1656`） | `activity_id:uint32`、`npc_id:uint32` |
| 4504 | ActivitySandbagHitRsp | 服务端→客户端 | 无（`ext_routes.go:1670`） | `status`、`activity_id`、`npc_id`、`hit_count` |
| 4511 | ActivityRecallRewardClaimReq | 客户端→服务端 | `e.handleActivityRecallRewardClaim`（`ext_routes.go:1549`） | `activity_id:uint32`、`condition_id:uint32` |
| 4512 | ActivityRecallRewardClaimRsp | 服务端→客户端 | 无（`ext_routes.go:1563`） | `status`、`activity_id`、`condition_id`、`rewards[]` |
| 4515 | ActivityUploadWishTxtReq | 客户端→服务端 | `e.handleActivityUploadWishTxt`（`ext_routes.go:1709`） | `txt:string`、`activity_id:uint32` |
| 4516 | ActivityUploadWishTxtRsp | 服务端→客户端 | 无（`ext_routes.go:1721`） | `status`、`txt`、`activity_id` |
| 4519 | ActivityKoiUseItemReq | 客户端→服务端 | `e.handleActivityKoiUseItem`（`ext_routes.go:1731`） | `num:uint32`、`activity_id:uint32` |
| 4520 | ActivityKoiUseItemRsp | 服务端→客户端 | 无（`ext_routes.go:1749`） | `status`、`num`、`codes[]`、`activity_id` |

### 3.2 Generic 四通道

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 2301 | GenericGameAReq | 客户端→服务端 | `HandleGeneric(e, e.mp, sess, pkt, 2302)`（`engine.go:812-813`） | `generic_msg_id:uint32`、`params[]` |
| 2302 | GenericGameARsp | 服务端→客户端 | `replyGeneric`（`commerce_generic.go:163`） | `status`、`generic_msg_id`、`params[]` |
| 2303 | GenericGameBReq | 客户端→服务端 | `HandleGeneric(..., 2304)`（`engine.go:814-815`） | `generic_msg_id:uint32`、`params[]` |
| 2304 | GenericGameBRsp | 服务端→客户端 | `HandleGeneric` / `genericDurationNotice`（`commerce_generic.go:725-737`） | `status`、`generic_msg_id`、`params[]`，时长为秒 |
| 2305 | GenericSceneAReq | 客户端→服务端 | `HandleGeneric(..., 2306)`（`engine.go:816-817`） | `generic_msg_id:uint32`、`params[]` |
| 2306 | GenericSceneARsp | 服务端→客户端 | `HandleGeneric`（`commerce_generic.go:250-251`） | `status`、`generic_msg_id`、`params[]`，就绪态为 BOOL |
| 2307 | GenericSceneBReq | 客户端→服务端 | `HandleGeneric(..., 2308)`（`engine.go:818-819`） | `generic_msg_id:uint32`、`params[]` |
| 2308 | GenericSceneBRsp | 服务端→客户端 | `HandleGeneric` / `GenericSceneBRspBody`（`ext_routes.go:1796-1798`） | `status`、`generic_msg_id`、`params[]` |

`(rspID, gid)` 分派矩阵（`commerce_generic.go:182-266`）

| gid | 常量名 | 生效通道 | 处理分支 | 回包参数 |
| --- | --- | --- | --- | --- |
| 1 | `genericMsgDuration` | 2304 | `GenericDurationParams(genericRoomDurationSeconds)` | 一个 INT 参数，兜底 `600` 秒 |
| 2 | `genericMsgDungeonMulti` | 2302 | 回显 `commonParamInt(params, 0)` | 一个 INT 参数 |
| 3 | `genericMsgBeaconReady` | 2306 | `mp.SetMemberReady`，失败回 `StatusCode_MP_NOT_IN_TEAM` | `GenericReadyParams`，一个 BOOL 参数 |
| 4 | `genericMsgWeatherForecast` | 2308 | `GenericWeatherForecastParams(time.Now())` | 12 条参数，`int_value` 为 `(hour+i)%24`，`string_value` 为 `"0"` |
| 5 | `genericMsgDyeScheme` | 2302 | `dye_scheme` 命名空间登记解锁 | 一个 INT 参数，值为 `schemeID` |
| 6 | `genericMsgEmotionMoon` | 2304 | 固定回包 | 两个 INT 参数，值为 `2`、`5` |
| 7 | `genericMsgResetDye` | 2302 | 写 `dye_scheme:reset = "1"` | 空数组 |
| 8 | `genericMsgGetPrefer` | 2302 | 读 `prefer_channel:channel` | 一个 INT 参数 |
| 9 | `genericMsgSetPrefer` | 2302 | 负数回 `mpBadReq`，否则写 `prefer_channel:channel` | 一个 INT 参数 |

其它 gid 按通道回空数组：`2302` 与 `2306` 的 default 回 `mpOK`（`commerce_generic.go:221-222`、`commerce_generic.go:254`），`2308` 的 default 用 `copyGenericParams(req)` 回显请求参数（`commerce_generic.go:263`、`commerce_generic.go:269-278`）

### 3.3 商业化状态流

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1013 | GmCodeReq | 客户端→服务端 | `HandleGmCode`（`commerce_generic.go:282`） | `param:string`，分号分隔 |
| 1014 | GmCodeRsp | 服务端→客户端 | 无（`commerce_generic.go:284-286`、`commerce_generic.go:345-348`） | `status`、`result`、`online_players[]`、`reward_infos[]` |
| 2101 | CreatePayOrderReq | 客户端→服务端 | `HandleCreatePayOrder`（`commerce_generic.go:365`） | `shopId:uint32`，仅此字段被读取 |
| 2102 | CreatePayOrderRsp | 服务端→客户端 | 无（`commerce_generic.go:368-381`） | `status`、`orderId`、`resultStr` |
| 2104 | PaySendGoodsNotice | 服务端→客户端 | 无（`commerce_generic.go:382-385`） | `status`、`shopId`、`grids`、`orderId`、`items[]`、`toPlayerId` |
| 2131 | ActivityBattlePassBuyExpReq | 客户端→服务端 | `HandleBattlePassBuyExp`（`commerce_generic.go:543`） | `activityBattlePassId:uint32` |
| 2132 | ActivityBattlePassBuyExpRsp | 服务端→客户端 | 无（`commerce_generic.go:554-573`） | `status`、`activityBattlePassId`、`battlePassLv`、`totalExp`、`currentExp` |
| 2130 | ActivityBattlePassBuyNotice | 服务端→客户端 | 无（`commerce_generic.go:576-579`） | 字段与 2132 一致 |
| 2151 | UseRedemptionCodeReq | 客户端→服务端 | `HandleUseRedemptionCode`（`commerce_generic.go:602`） | `code:string` |
| 2152 | UseRedemptionCodeRsp | 服务端→客户端 | 无（`commerce_generic.go:607-636`） | `status`、`code`、`rewards[]` |
| 2309 | MonthCardRewardReq | 客户端→服务端 | `HandleMonthCardReward`（`commerce_generic.go:459`） | 无业务字段 |
| 2310 | MonthCardRewardRsp | 服务端→客户端 | 无（`commerce_generic.go:464-493`） | `status`、`monthCardRewardDays` |
| 2126 | MonthCardNotice | 服务端→客户端 | 无（`commerce_generic.go:494-496`） | `status`、`over_due_time`、`isRewardToday` |
| 3001 | InheritCodeUseReq | 客户端→服务端 | `HandleInheritCodeUse`（`commerce_generic.go:644`） | `code:string` |
| 3002 | InheritCodeUseRsp | 服务端→客户端 | 无（`commerce_generic.go:649-679`） | `status`、`codeStr`、`rewards[]` |
| 4513 | RecallCodeUseReq | 客户端→服务端 | `HandleRecallCodeUse`（`commerce_generic.go:686`） | `code:string` |
| 4514 | RecallCodeUseRsp | 服务端→客户端 | 无（`commerce_generic.go:691-719`） | `status`、`rewards[]` |

### 3.4 扩展路由

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 2521 | UploadFGBytesReq | 客户端→服务端 | `e.handleUploadFGBytes`（`ext_routes.go:745`） | `info:string`，protojson 下的 bytes base64 |
| 2522 | UploadFGBytesRsp | 服务端→客户端 | 无（`ext_routes.go:753`） | `status` |
| 2170 | ReportReq | 客户端→服务端 | `e.handleReport`（`ext_routes.go:861`） | `reported_player_id`、`reported_role_name`、`reason`、`chat_content`、`report_status` |
| 2171 | ReportRsp | 服务端→客户端 | 无（`ext_routes.go:875`） | `status` |
| 2531 | BuyGameCoinReq | 客户端→服务端 | `e.handleBuyGameCoin`（`ext_routes.go:885`） | `buy_count:uint32`，范围 `1..10` |
| 2532 | BuyGameCoinRsp | 服务端→客户端 | 无（`ext_routes.go:907`） | `status`、`itemDetails[]` |
| 2535 | UnfreezePlayerActionReq | 客户端→服务端 | `e.handleUnfreezePlayerAction`（`ext_routes.go:1605`） | `verification_code:uint32` |
| 2536 | UnfreezePlayerActionRsp | 服务端→客户端 | 无（`ext_routes.go:1615`） | `status` |
| 2571 | GetExpressAddressReq | 客户端→服务端 | `e.handleGetExpressAddress`（`ext_routes.go:944`） | 无业务字段 |
| 2572 | GetExpressAddressRsp | 服务端→客户端 | 无（`ext_routes.go:947`） | `status`、`name`、`phone`、`address`、`items`、`orderNo` |
| 2573 | UploadExpressAddressReq | 客户端→服务端 | `e.handleUploadExpressAddress`（`ext_routes.go:918`） | `name`、`phone`、`address`、`items` |
| 2574 | UploadExpressAddressRsp | 服务端→客户端 | 无（`ext_routes.go:934`） | `status`、`items`、`orderNo` |
| 2635 | ActivityTurntableDrawReq | 客户端→服务端 | `e.handleActivityTurntableDraw`（`ext_routes.go:962`） | `activity_id:uint32`、`draw_times:uint32`，`1..10` |
| 2636 | ActivityTurntableDrawRsp | 服务端→客户端 | 无（`ext_routes.go:969-975`） | `status`、`activity_id`、`rewardIndexes[]`、`rewards[]` |
| 2637 | ActivityTurntableRecordReq | 客户端→服务端 | `e.handleActivityTurntableRecord`（`ext_routes.go:1071`） | `activity_id:uint32`、`page:uint32`，`0` 按 `1` 处理 |
| 2638 | ActivityTurntableRecordRsp | 服务端→客户端 | 无（`ext_routes.go:1093`） | `status`、`activity_id`、`page`、`totalPage`、`records[]` |
| 2695 | SPOperateReq | 客户端→服务端 | `e.handleSPOperate`（`ext_routes.go:1623`） | `operateType:enum`、`password`、`old_password` |
| 2696 | SPOperateRsp | 服务端→客户端 | 无（`ext_routes.go:1645`） | `status`、`operateType`、`sp_open_status`、`sp_check_status` |
| 2731 | RestaurantGameInfoReq | 客户端→服务端 | `e.handleRestaurantGameInfo`（`ext_routes.go:1104`） | `activity_id:uint32` |
| 2732 | RestaurantGameInfoRsp | 服务端→客户端 | 无（`ext_routes.go:1122`） | `status`、`activity_id`、`grid_list[]`、`dungeon_info` |
| 2733 | RestaurantGameOperateReq | 客户端→服务端 | `e.handleRestaurantGameOperate`（`ext_routes.go:1135`） | `activity_id`、`type:enum`、`buy_pool_id`、`grid:uint32[]` |
| 2734 | RestaurantGameOperateRsp | 服务端→客户端 | 无（`ext_routes.go:1191`） | `status`、`activity_id`、`grid[]`、`itemDetails[]` |
| 2735 | RestaurantGameEatReq | 客户端→服务端 | `e.handleRestaurantGameEat`（`ext_routes.go:1202`） | `activity_id`、`customer_index`、`grid:uint32` |
| 2736 | RestaurantGameEatRsp | 服务端→客户端 | 无（`ext_routes.go:1226`） | `status`、`customer_index`、`grid[]`、`dungeon_info`、`activity_id` |
| 2739 | RestaurantGameQuestRewardReq | 客户端→服务端 | `e.handleRestaurantGameQuestReward`（`ext_routes.go:1281`） | `quest_id:uint32`、`activity_id:uint32` |
| 2740 | RestaurantGameQuestRewardRsp | 服务端→客户端 | 无（`ext_routes.go:1303`） | `status`、`quest`（仅 `quest_id`）、`itemDetails[]`、`activity_id` |

### 3.5 邮件与体力 / 活力

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1121 | GetMailsReq | 客户端→服务端 | `e.handleGetMails`（`engine.go:462-463`、`mail_energy.go:376`） | 无业务字段 |
| 1122 | GetMailsRsp | 服务端→客户端 | 无（`mail_energy.go:393-396`） | `status`、`mails[]`，`send_time` 为字符串形式的 Unix 秒 |
| 1125 | OperateMailsReq | 客户端→服务端 | `e.handleOperateMails`（`engine.go:464-465`、`mail_energy.go:402`） | `operate_type:string`、`mail_id:uint32`，`mail_id = 0` 表示全部 |
| 1126 | OperateMailsRsp | 服务端→客户端 | 无（`mail_energy.go:481-487`） | `status`、`mails[]`、`claim_result[]`、`deleted_mail_ids[]`、`operate_type` |
| 1128 | ReceiveMailNotice | 服务端→客户端 | 无（由 `sendMailNotice` 推送，`mail_energy.go:180-192`） | `status`、`mail`（新增时）；删除 / 到期时只有 `deleted_mail_id` |
| 1051 | PlayerEnergyInfoReq | 客户端→服务端 | `e.handlePlayerEnergyInfo`（`engine.go:458-459`、`mail_energy.go:648`） | 无业务字段 |
| 1052 | PlayerEnergyInfoRsp | 服务端→客户端 | 无（`mail_energy.go:653-657`） | `status`、`energyBuyNum`、`energyItem` |
| 1053 | PlayerEnergyBuyReq | 客户端→服务端 | `e.handlePlayerEnergyBuy`（`engine.go:460-461`、`mail_energy.go:660`） | 无业务字段，档位由当日已购次数决定 |
| 1054 | PlayerEnergyBuyRsp | 服务端→客户端 | 无（`mail_energy.go:626-645`） | `status`、`energyBuyNum`、`items[]` |
| 1621 | PlayerVitalityReq | 客户端→服务端 | `e.handlePlayerVitality`（`engine.go:604-605`、`mail_energy.go:664`） | 无业务字段 |
| 1622 | PlayerVitalityRsp | 服务端→客户端 | 无（`mail_energy.go:669-673`） | `status`、`vitalityBuyNum`、`items[]` |
| 1623 | PlayerVitalityBuyReq | 客户端→服务端 | `e.handlePlayerVitalityBuy`（`engine.go:606-607`、`mail_energy.go:676`） | 无业务字段 |
| 1624 | PlayerVitalityBuyRsp | 服务端→客户端 | 无（`mail_energy.go:616-645`） | `status`、`vitalityBuyNum`、`items[]` |
| 1400 | PackNotice | 服务端→客户端 | 无（由 `GrantItemsBatch` → `pushPackNoticeItems` 推送，`inventory.go:700-769`） | `items[]`，分片上限 `250` 件，邮箱附件每封上限 `150` 件 |

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Activity.Activity` | `ID`（`e.tables.Activities`） | 主表行提供 `NewActivityType` 与有效活动列表（`activity.go:214`、`ext_routes.go:87-215`） | 转盘按 ID 查不到时 `activityTurntableConfig` 返回 `false`，2635 回 `MODULE_CLOSE`（`ext_routes.go:487-490`、`ext_routes.go:989-991`）；常规领奖查不到时走每日固定奖励兜底（`ext_routes.go:1461-1463`、`ext_routes.go:1400`） |
| `ActivitySign` | 子配置 `ID`，经 `ActivityID` 关联 | 签到快照的 `loginDay` 与 `rewardId`（`ext_routes.go:88-99`） | 查不到时跳过该活动，不追加签到条目（`ext_routes.go:88-91`） |
| `ActivityQuest` | `ActivityID` | 七日任务快照的 `rewardAchieve`，累计登录目标（`ext_routes.go:104-127`、`activity.go:217-223`） | 查不到时跳过快照条目或继续下一种玩法（`activity.go:217-220`） |
| `ActivityRegular` | `ActivityID` | 常规活动三类奖池 ID 的入口（`activity.go:233-251`、`ext_routes.go:132-153`） | 查不到时跳过快照条目（`ext_routes.go:131-134`） |
| `ActivityRegularPool` | `poolID` | 成就编号、登录条件与配置奖励（`activity.go:237-251`、`ext_routes.go:1477-1490`） | 查不到时成就列表为空、目标不收集，领奖走固定奖励兜底（`ext_routes.go:320-323`、`ext_routes.go:1478-1481`） |
| `ActivityGift` | `ActivityID` + `Items[].AchieveID` | 礼包奖励与快照 `rewardedIdLst`（`ext_routes.go:165-171`、`ext_routes.go:831-853`） | 查不到或奖励为空时 2121 回 `StatusCode_CFG_NOT_FOUND`（`ext_routes.go:775-780`、`ext_routes.go:848-850`） |
| `BattlePass` | `activityID`（`e.tables.BattlePasses`） | 买经验上限 `MaxExp` 与等级上限 `Levels[].Level`（`commerce_generic.go:509-524`） | 表 / 条目 / 字段缺失时回退 `15000` / `15`（`commerce_generic.go:504-511`） |
| `Achieve` | `achieveID`（`e.tables.Achieves`） | `CondType == 82` 判定登录类、`CountParam` 作为目标次数（`activity.go:198-201`、`ext_routes.go:786-790`） | 查不到时 `add` 跳过该目标，领奖不启用进度门槛（`activity.go:198-201`、`ext_routes.go:785-786`） |
| `ActivityTurntable` | `ActivityID` | `CostItemID`、`FirstOneNeedItemNum`、`OneNeedItemNum`、`TurntablePoolID`（`ext_routes.go:501-514`） | 查不到时回 `MODULE_CLOSE`（`ext_routes.go:501-504`） |
| `ActivityTurntablePool` | `TurntablePoolID` | 格子 `Index`、`ItemID`、`ItemNum`、`LimitNum`、`Weight`、`IsSpecial`（`ext_routes.go:510-513`） | 查不到时回 `MODULE_CLOSE`；单条奖品道具配置缺失时跳过该条（`ext_routes.go:447-450`） |
| `QuestConditions` | `questID` | 战令日 / 周 / 赛季任务成就归一（`ext_routes.go:290-306`） | 表指针为空时领取列表与任务列表均为空（`ext_routes.go:285-286`） |
| `GlobalConfig` | 键 `MoonCard_Rveryday_Currency` | `GlobalInts` 取 `[itemID, count]`（`commerce_generic.go:398-403`） | 少于两项、物品编号非正或超出 `uint32`、数量非正时 2309 回 `StatusCode_FAIL`（`commerce_generic.go:399-402`、`commerce_generic.go:469-475`） |
| `GlobalConfig` | 键 `GameCoinBuy` | `GlobalInts` 取 `[costItemID, costPerBatch, coinsPerBatch]`（`ext_routes.go:655-659`） | 三项任一缺失或非正时沿用 `102 / 100 / 100`（`ext_routes.go:656-657`、`ext_routes.go:893-896`） |
| `RestaurantGame.RestaurantGameQuest` | `GameQuestID`，多行时取最小行 ID | 餐厅任务代币、积分与数量（`ext_routes.go:1239-1272`） | `LoadSheet` 失败、任务缺失或关键字段为 0 时回退 `102 × 50`（`ext_routes.go:1243-1245`、`ext_routes.go:1294-1297`） |
| `ActivityInvite` / `ActivityInviteQuestPool` | `ActivityID` / `InvitorQuestGroup` + `AchieveID` | 邀请与召回共用任务链奖励（`ext_routes.go:1500-1518`） | 主表、任务链或奖励为空时回退 `102 × 80`（`ext_routes.go:1530-1533`、`ext_routes.go:1554-1557`） |
| `GlobalConfig` | 键 `Player_Energy_Buy_Times` / `Player_Vitality_Buy_Times` | `GlobalConfig[key]` 原值按逗号分档，单档 `币种ID:价格:产出数量`；档位数即每日限购数（`mail_energy.go:554-590`） | `tables == nil`、键为空、空串或全档非法时回退 10 档 `102 / 60 / 60`；单档非法只把该档替换为兜底（`mail_energy.go:558-589`） |
| `Item.Item` | `ItemID`（`e.tables.Items`） | 邮件附件展示与发货前校验道具存在（`mail_energy.go:97-104`） | 查不到时跳过该附件（`mail_energy.go:98-103`） |
| `Weapon` / `Armor` / `Poster` / `Pet` / Treasure 与 `Character` | 道具编号或映射后的角色编号 | 六类实例道具配置校验（`mail_energy.go:121-175`） | 对应实例配置缺失时跳过该附件；`EBagItemTag_Card` / `EBagItemTag_Character` 需 `Characters[itemID]` 或 `def.ItemID == itemID`（`mail_energy.go:106-117`、`mail_energy.go:162-175`） |
| `Pet.Pet` | `itemID`（`LoadSheet("Pet", "Pet")`） | 宠物类邮件附件校验（`mail_energy.go:147-153`） | `LoadSheet` 失败或行不存在时跳过该附件（`mail_energy.go:148-153`） |

强制开放窗来自代码常量 `activityForcedOpenFrom=2026-01-01`、`activityForcedOpenTo=2077-01-01`（固定 `UTC+8`），不是配置表字段；`ActivityOpenWindowMillis` 返回其 Unix 毫秒边界，`activityWindowContains` 忽略表内排期（`gamedata/activity.go:658-684`）

运行配置（非静态表）

| 字段 | 位置 | 用途 | 缺失 / 关闭时行为 |
| --- | --- | --- | --- |
| `cfg.Server.OpenGM` | `config.go:82` | GM 指令开关（`commerce_generic.go:283`） | 关闭时 1014 回 `StatusCode_FAIL`（`commerce_generic.go:283-288`） |
| `cfg.Server.MemorialMode` | `config.go:81` | 直购下单模拟发货（`commerce_generic.go:367`） | 关闭时 2102 回 `StatusCode_FAIL`（`commerce_generic.go:367-374`） |
| `cfg.Commerce.RedemptionCodeReward` / `InheritCodeReward` / `RecallCodeReward` | `config.go:37-39` | 三类码的奖励清单（`commerce_generic.go:413-421`） | 空清单或条目物品编号 / 数量为 0 时拒绝兑换（`commerce_generic.go:424-434`） |
| `cfg.Gameplay.MemorialSupplyMail` | `config.go:56`，默认 `true` 见 `config.go:222` | 首次进入时是否注入全物品补给邮件（`mail_energy.go:281-290`） | 值为 `false` 时回退单封欢迎邮件（`mail_energy.go:284-286`）；`e.cfg == nil` 时继续按静态表构造补给邮件 |

## 5. 关键调用链与状态机

### 5.1 登录推进与六条快照

登录主数据回包之后，`engine.go:1398` 调用 `PushActivityInitNotices`；先由 `advanceActivityDailyLogin` 在 `lockPlayer` 内推进进度并保存，失败时清空推送列表，再按固定顺序发六条快照。快照中 `openTime` / `closeTime` 统一取强制开放窗毫秒值（`ext_routes.go:61-69`、`ext_routes.go:95-96`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as store
    C->>E: 1005 主数据请求
    E->>E: engine.go:1398 PushActivityInitNotices
    E->>E: activity.go:127 lockPlayer 并 loadProgression
    E->>S: activity.go:177 saveProgression
    E->>C: 1720 AchieveNotice
    E->>C: 1984 1990 1994 2124 2138 2634
```

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `PushActivityInitNotices` 取 `PlayerInfo()`，用 `time.UnixMilli(now)` 推进登录任务 | `activity.go:75-82` |
| 2 | `collectActivityLoginTargets` 按 `ActiveActivitiesOfTypes` 收集三类玩法的登录条件成就，`seen` 键为 `kind:activityID:configID:achieveID` | `activity.go:194-213` |
| 3 | 累计池按 `ConfigID` 去重，日期键不同才把 `ActivityLoginDays` 加一并写 `ActivityLoginDayKey` | `activity.go:139-154` |
| 4 | 每日池 `setAchievementProgress(..., 1)` 且每次登录都入推送列表；累计池仅在 `changedNow && next > 0` 时入列表 | `activity.go:159-175` |
| 5 | `saveProgression` 失败时记录日志并把 `pushes` 置空，随后 `unlockPlayer` | `activity.go:177-181` |
| 6 | `buildActivityInitNotices` 构造六条载荷，`pushActivityInitNotices` 顺序发送 | `ext_routes.go:76-251`、`activity.go:88-98` |

### 5.2 转盘抽取

`drawActivityTurntable` 是 2635 处理器与回归测试共用的入口；`draw_times` 为 `0` 或大于 `10` 时直接回 `BAD_REQ`（`ext_routes.go:982-984`）

```mermaid
graph TD
    a[2635 请求] --> b[drawActivityTurntable 加锁]
    b --> c[activityTurntableConfig 校验窗与子配置]
    c --> d[activityTurntableRemaining 合并库存]
    d --> e[ConsumeItem 按首抽折扣扣费]
    e --> f[pickActivityTurntableItem 用 roll 抽取]
    f --> g[workingRemaining 自减并 GrantItem]
    g --> h[records 截断至 50 条并写 state]
    h --> i[2636 回包]
```

| 环节 | 操作 | 源码位置 |
| --- | --- | --- |
| 库存 | `activityTurntableRemaining` 用 `records[].index` 统计已用次数，再被 `state["remaining"]` 覆盖，结果钳制在 `[0, LimitNum]` | `ext_routes.go:396-433` |
| 可抽总量 | 遍历奖池累加 `remaining[index]`，`available < drawTimes` 时回 `MODULE_CLOSE` | `ext_routes.go:1001-1007` |
| 扣费 | `activityTurntableDrawCost` 以 `OneNeedItemNum * drawTimes` 为基数，`totalDraws == 0` 时加 `FirstOneNeedItemNum - OneNeedItemNum`；`CostItemID == 0` 且需扣费时回 `MODULE_CLOSE` | `ext_routes.go:520-529`、`ext_routes.go:1009-1019` |
| 抽取 | 复制 `remaining` 为 `workingRemaining`；每抽先算 `activityTurntableWeightTotal`，再以 `rand.Int63n(totalWeight)` 作为 `roll` 传给 `pickActivityTurntableItem`，命中后 `workingRemaining[index]--` | `ext_routes.go:1021-1037`、`ext_routes.go:531-569`、`ext_routes.go:574-586` |
| `roll` 边界 | 负值钳到 `0`，不小于总权重时钳到 `total-1`；权重按剩余次数大于 0 的格子累加 | `ext_routes.go:548-553` |
| 发货与记录 | 每个 `selected` 调 `GrantItem`，记录写入 `index`、`itemId`、`itemNum`、`drawTime`（Unix 秒）；任一项发放失败即回 `MODULE_CLOSE` | `ext_routes.go:1042-1051` |
| 落库 | 新记录追加到旧 `records` 之后，`len(records) > 50` 时只保留末 50 条；写 `draw_count = totalDraws + drawTimes`、`remaining = workingRemaining`，保存失败只记日志 | `ext_routes.go:1052-1063` |

2637 记录查询：`page == 0` 按 `1` 处理，`pageSize = 5`，`totalPage = ceil(len(records)/5)`；`start >= len(records)` 时 `start = end = len(records)`，回空数组但仍带回 `totalPage`（`ext_routes.go:1071-1097`）

### 5.3 餐厅简化版

| 操作 | 请求 | 状态变更 | 回包 |
| --- | --- | --- | --- |
| 查询 | 2731 | 无记录时按 `index = 1..8` 生成 8 个 `{food: 0, isUnLock: false}`，并写回 `restaurant` | 2732 回 `grid_list`、`dungeon_info` |
| 购买 | 2733 `type = Buy` 或 `"1"` | 对每个 `grid` 先 `ConsumeItem(pid, 102, 20)`，再 `GrantItem(pid, 102, 10)`，把 `food` 置为 `buy_pool_id` | 2734 回更新后的 `grid[]`、`itemDetails` 空数组 |
| 回收 | 2733 `type = Recycle` 或 `"3"` | 校验格子当前 `food != 0`，直接置 `food = 0`；不调用 `ConsumeItem` 也不调用 `GrantItem` | 2734 同上 |
| 合成 | 2733 `type = Mix` 或 `"2"` | 不读状态、不改格子 | 2734 回 `StatusCode_MODULE_CLOSE` |
| 食用 | 2735 | 校验 `grid` 在 `1..len(grids)` 且 `food != 0`，置 `food = 0`；不产生货币 | 2736 回 `customer_index`、`grid[]`、`dungeon_info` |
| 任务领奖 | 2739 | `extRouteClaimOnce` 以 `restaurant_quest:<activityID>:<questID>` 登记，奖励来自配置表或回退 `102 × 50` | 2740 回 `quest`、`itemDetails`、`activity_id` |

格子编号先经 `readUint32Field(map[string]any{"grid": raw}, "grid")` 归一化，`grid == 0` 或大于 `len(grids)` 时回 `BAD_REQ` 且不修改任何格子（`ext_routes.go:1149-1165`）

### 5.4 签到去重与强制开放窗

`buildActivityInitNotices` 用 `seenSign[config.ID]` 去重：同一份 `ActivitySign` 子配置被多个主表活动引用时只下发一个周期，避免客户端显示多份奖励相同的签到面板（`ext_routes.go:81-92`）

| 字段 | 来源 | 源码位置 |
| --- | --- | --- |
| `activityId` | 主表行 `activity.ID` | `ext_routes.go:94` |
| `openTime` / `closeTime` | `activityWindowOpenMS()` / `activityWindowCloseMS()`，即 `gamedata.ActivityOpenWindowMillis()` | `ext_routes.go:61-69`、`ext_routes.go:95-96` |
| `loginDay` | `e.ActivitySignTotalDays(&activity)` | `ext_routes.go:97`、`progression.go:2022` |
| `rewardId` | `e.ActivitySignRewardMask(pid, config.ID)` | `ext_routes.go:98`、`progression.go:2038` |

`ActiveActivitiesOfTypes` 不传类型时返回全部有效活动，传入类型时按客户端 `EActivityType` 数值筛选并按 `ID` 升序排序；`activityWindowContains` 只用强制窗判断，表内时间解析失败也不影响筛选（`gamedata/activity.go:632-684`）

### 5.5 商业化领取与码兑换

| 流程 | 门槛 | 先写账本还是先发货 | 回包与推送 |
| --- | --- | --- | --- |
| 2309 月卡 | `claimed_day != today`，奖励配置有效，`GrantItem` 成功 | 先发货，成功后写 `claimed_day` 与 `reward_days` | 2310 + 2126 |
| 2131 买经验 | `exp < maxExp`，`maxExp` / `maxLevel` 来自配置或兜底 | 先写 `battle_pass:<activityID>`，再回包 | 2132 + 2130 + 2138 |
| 2151 兑换码 | 码等于 `EXAMPLE2026` / `MEMORIAL2026`，`used != "1"`，配置清单有效 | 先 `grantConfiguredRewards`，成功后写 `used` | 2152 |
| 3001 传承码 | 码等于 `EXAMPLEINHERIT`，`used != "1"`，配置清单有效 | 同上 | 3002 |
| 4513 回归码 | 码等于 `EXAMPLERECALL`，`used != "1"`，配置清单有效 | 同上 | 4514 |

`commerceRedeemKey` 对输入码先 `TrimSpace` 再 `ToUpper`，因此 `" EXAMPLE2026 "` 与 `"example2026"` 视为同一码（`commerce_generic.go:594-596`、`commerce_generic_test.go:383-389`）

### 5.6 邮件状态机

邮件列表在 `loadMails` 中按 `mails_v2_json` 读取；读不到或解码失败时由 `buildDefaultSupplyMails` 重建并写回（`mail_energy.go:346-362`）。`GrantMail` 与两个 handler 都在 `lockPlayer` 内完成状态读写（`mail_energy.go:219-220`、`mail_energy.go:378-379`、`mail_energy.go:410-411`）

| 当前状态 | 操作 `operate_type` | 条件 | 目标状态 / 结果 | 依据 |
| --- | --- | --- | --- | --- |
| `MailState_UNREAD` | `MailOperateType_READ` | `Rewards` 非空 | `MailState_UNCLAIM` | `mail_energy.go:427-431` |
| `MailState_UNREAD` | `MailOperateType_READ` | `Rewards` 为空 | `MailState_READED` | `mail_energy.go:431-433` |
| 非 `MailState_CLAIMED` | `MailOperateType_CLAIM` / `MailOperateType_CLAIM_ALL` | 每条奖励再经 `validMailReward` 校验 | 状态置 `MailState_CLAIMED`，奖励进入 `batchGrants` | `mail_energy.go:437-450` |
| `MailState_READED` / `MailState_CLAIMED` | `MailOperateType_DELETE_ALL_READED` | 满足其一 | 加入 `deletedIDs`，从 `kept` 中移除 | `mail_energy.go:452-457` |
| 其它状态 | `MailOperateType_DELETE_ALL_READED` | 不满足上述条件 | 保留原记录 | `mail_energy.go:455-457` |
| 未知操作 | 任意未列举值 | 默认分支 | 保留原记录，不改状态 | `mail_energy.go:458-460` |

1125 的处理顺序：`filterExpiredMails` 先分离到期邮件，遍历邮件构造状态变更与 `batchGrants`，先 `saveMails`，再 `GrantItemsBatch`，最后回 1126 并对删除 / 到期邮件各推一条 1128（`mail_energy.go:413-493`）。到期判定为 `now >= SendTime + OverdueDay*86400`，`SendTime` 为 Unix 秒（`mail_energy.go:194-208`）

默认补给邮件按六类 `tags` 分组，物品 ID 排序后每 `mailMaxPerBatch = 150` 件封一封，标题在分片多于一份时追加 `(c+1)/totalChunks`，每件数量 `mailDefaultCount = 10000`，`OverdueDay = 30`（`mail_energy.go:296-343`）。`cfg.Gameplay.MemorialSupplyMail == false` 或静态表为空时改为 `buildWelcomeMail` 的单封 `MailState_UNREAD` 邮件（`mail_energy.go:262-290`）

### 5.7 体力 / 活力购买

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 进入 `lockPlayer`，按 `itemID` 选 `energyBuyConfigKey` 或 `vitalityBuyConfigKey`，`buyTiers` 解析档位 | `mail_energy.go:597-606` |
| 2 | `loadDailyBuyState` 读取当日计数；`state.Day` 置为今天的 `buyDayKey`，取对应 `EnergyBuyNum` / `VitalityBuyNum` | `mail_energy.go:607-612` |
| 3 | `bought >= len(tiers)` 时回 `shopStatusBuyLimit`（`StatusCode_SHOP_GRID_BUY_NUM_LIMIT`），不扣费 | `mail_energy.go:615-621` |
| 4 | 以 `tiers[bought]` 的 `currency` / `cost` 调 `ConsumeItem`，失败回 `statusItemNotEnough`（`StatusCode_ITEM_NOT_ENOUGH`）且不递增次数 | `mail_energy.go:622-632` |
| 5 | `GrantItem(pid, itemID, tier.gain)` 取回全量余额 `total`，次数加一后写 `saveDailyBuyState` | `mail_energy.go:633-640` |
| 6 | 回 `gachaStatusOK`（`StatusCode_OK`）、更新后的购买次数与一条 `items` 明细 | `mail_energy.go:641-645` |

查询侧 `handlePlayerEnergyInfo` / `handlePlayerVitality` 无锁，直接从 `loadInventory` 读当前余额并从 `loadDailyBuyState` 读当日次数（`mail_energy.go:648-674`）

## 6. 并发、锁顺序与不变量

| 锁 / 机制 | 保护对象 | 获取顺序与临界区 | 依据 |
| --- | --- | --- | --- |
| `e.lockPlayer(pid)` | 活动登录进度、转盘状态 | 先加锁，再 `loadProgression` / 改进度 / `saveProgression`，最后 `unlockPlayer` | `activity.go:127-181`、`ext_routes.go:986-987` |
| `commerceFallback.mu` | `commerceFallback.kv` | 读时先查 store，未命中再 `Lock` 读内存；写时先 `Lock` 写内存，`Unlock` 后再写 store | `commerce_generic.go:109-143` |
| `e.sessionsMu.RLock()` | `e.onlineByPID` | 只读遍历后 `RUnlock`，用于 GM 回包的 `online_players` | `commerce_generic.go:353-360` |
| `mp.mu.RLock()` | `MPTeam` 成员集合 | 读成员 PID 列表后立即 `RUnlock`，再逐个推送 2304 | `commerce_generic.go:725-737` |
| `e.lockPlayer(pid)`（邮件） | 邮件列表与领取状态 | 1121 / 1125 / `GrantMail` 均先加锁，读完 `loadMails`、改状态、`saveMails` 后才解锁 | `mail_energy.go:219-220`、`mail_energy.go:378-379`、`mail_energy.go:410-411` |
| `e.lockPlayer(pid)`（购买） | 当日购买次数与背包 | 扣费、发货、`saveDailyBuyState` 与回包都在同一把玩家锁内 | `mail_energy.go:599-600`、`mail_energy.go:623-645` |

`lockPlayer` / `unlockPlayer` 定义在 `lock_seq.go:88-100`，同一玩家共用一把分片锁；源码中未见 `commerceFallback.mu` 与 `e.sessionsMu` 嵌套持有的路径

| 不变量 | 实现方式 | 依据 |
| --- | --- | --- |
| 同一累计配置每个日历日只加一天 | 只有 `ActivityLoginDayKey[ConfigID] != dayKey` 时才 `count++` 并更新键；同日重复登录被 `counted` 去重 | `activity.go:139-154` |
| 每日池每次登录都回推，累计池仅在进度变化时回推 | 两条分支分别构造 `pushes`，累计池要求 `changedNow && next > 0` | `activity.go:159-175` |
| 进度保存失败时不推送伪进度 | `saveProgression` 出错后 `pushes = nil`，解锁后再判断长度 | `activity.go:177-184` |
| 转盘库存不会抽成负数 | 可抽总量小于 `draw_times` 时拒绝，`workingRemaining` 每命中一次减一，权重只统计剩余大于 0 的格子 | `ext_routes.go:1001-1007`、`ext_routes.go:1026-1037`、`ext_routes.go:535-544` |
| 转盘记录只保留最近 50 条 | `records = records[len(records)-50:]` 在写状态前执行 | `ext_routes.go:1052-1056` |
| 同一业务键同一天只领一次奖 | `extRouteClaimOnce` 在 `claims` 中写入 `<key>:<YYYY-MM-DD>`；永久键由 `extRouteClaimPermanent` 写入 | `ext_routes.go:364-371`、`ext_routes.go:730-738` |
| 餐厅越界格子不改变状态 | 校验在遍历中提前 `return`，写回 `grid_list` 发生在循环之后 | `ext_routes.go:1160-1190` |
| 码兑换失败不消耗使用机会 | `grantConfiguredRewards` 返回错误时不写 `used` 键 | `commerce_generic.go:626-634` |
| 同一邮件不会因并发 1125 重复发货 | 领取全链路在玩家锁内，`MailState_CLAIMED` 分支不再累加 `batchGrants` | `mail_energy.go:408-411`、`mail_energy.go:437-450` |
| 写盘失败时不发邮件奖励 | `saveMails` 出错立即回 `StatusCode_SYS_ERR` 并返回，`GrantItemsBatch` 在其后执行 | `mail_energy.go:464-474` |
| 每日限购次数与日期绑定 | `loadDailyBuyState` 在 `Day != buyDayKey(time.Now())` 时返回零值，购买成功后才写递增次数 | `mail_energy.go:527-529`、`mail_energy.go:634-640` |
| 同一 `mailId` 只写入一次 | `GrantMail` 在锁内遍历已有邮件，命中相同 `MailID` 时返回错误且不推送 | `mail_energy.go:222-227` |

`drawActivityTurntable` 的发货循环逐项 `GrantItem`，状态写回发生在循环之后；源码中未见失败时对已发道具的回滚路径（`ext_routes.go:1042-1060`）

## 7. 关联测试与验收命令

测试分布在 `internal/game` 的包 `game` 与 `game_test` 中；下表命令均带 `-count=1`，可按函数名单独复验

### 7.1 活动登录与快照

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestActivityLoginCondTypeMatchesLoginDays` | `activityLoginDaysCondType` 等于 `82` | `go test ./internal/game -run TestActivityLoginCondTypeMatchesLoginDays -count=1` |
| `TestActivityDailyLoginProgressOnLogin` | 登录后每日池成就进度为 `1` 且 1720 携带该成就 | `go test ./internal/game -run TestActivityDailyLoginProgressOnLogin -count=1` |
| `TestActivityRegularDailyLoginRewardClaimOnce` | 1995 首次回 `StatusCode_OK` 且发配置奖励，二次回 `REPEAT_GET_REWARD` | `go test ./internal/game -run TestActivityRegularDailyLoginRewardClaimOnce -count=1` |
| `TestActivityRegularSnapshotCarriesClaimState` | 领取后 1994 的 `isReward` 为真 | `go test ./internal/game -run TestActivityRegularSnapshotCarriesClaimState -count=1` |
| `TestActivityCumulativeLoginDaysAdvanceByDistinctDays` | 累计池同日只计一天，跨日加一 | `go test ./internal/game -run TestActivityCumulativeLoginDaysAdvanceByDistinctDays -count=1` |
| `TestActivityCumulativeRewardNeedsProgress` | 累计领奖先 `Quest_Not_Finish`，达标后 `OK`，再领 `REPEAT` | `go test ./internal/game -run TestActivityCumulativeRewardNeedsProgress -count=1` |
| `TestActivityInitNoticeSnapshots` | 1984 / 1990 / 1994 / 2124 / 2138 / 2634 六条快照的主表 ID、子配置去重、毫秒窗与新账号领取位 | `go test ./internal/game -run TestActivityInitNoticeSnapshots -count=1` |
| `TestLoginPushesActivityInitNotices` | 六条快照在 1006 与 1016 之间到达 | `go test ./internal/game -run TestLoginPushesActivityInitNotices -count=1` |

### 7.2 Generic 与商业化

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestGenericGameAChannel` | 2302 的 gid `2` / `5` / `7` / `8` / `9` 分派与偏好频道持久化 | `go test ./internal/game -run TestGenericGameAChannel -count=1` |
| `TestGenericGameBSceneAAndSceneB` | 2304 gid `6`、2308 gid `4` 的 12 条天气参数、2306 gid `3` 的 `BOOL` 参数与无队伍拒绝 | `go test ./internal/game -run TestGenericGameBSceneAAndSceneB -count=1` |
| `TestEmotionMoonGenericMsgID` | 2304 gid `6` 回包带 `generic_msg_id = 6` | `go test ./internal/game -run TestEmotionMoonGenericMsgID -count=1` |
| `TestGmCode` | GM 关闭回 `FAIL`，开启后分号拆分指令并执行 `goto_scene` | `go test ./internal/game -run TestGmCode -count=1` |
| `TestCommerceFlows` | 2101 / 2102 / 2104 纪念服发货、月卡防重领、2131 买满上限 | `go test ./internal/game -run TestCommerceFlows -count=1` |
| `TestRedemptionCodes` | 兑换码 / 传承码 / 回归码的未知码、有效码与重复码状态码 | `go test ./internal/game -run TestRedemptionCodes -count=1` |
| `TestRedemptionCodesGrantItems` | 三类码按配置发货入包，重复兑换不追加背包数量 | `go test ./internal/game -run TestRedemptionCodesGrantItems -count=1` |
| `TestRedemptionGrantFailureDoesNotMarkUsed` | 发货失败时回 `FAIL` 且不写 `used` | `go test ./internal/game -run TestRedemptionGrantFailureDoesNotMarkUsed -count=1` |
| `TestMonthCardRewardFollowsGlobalConfig` | 2309 奖励物品与数量取自 `GlobalConfig` 并真实入包 | `go test ./internal/game -run TestMonthCardRewardFollowsGlobalConfig -count=1` |
| `TestBattlePassBuyExpConfiguredCap` | 2131 上限取自 `BattlePass.MaxExp` 与最大等级 | `go test ./internal/game -run TestBattlePassBuyExpConfiguredCap -count=1` |
| `TestBattlePassLevelCapFromConfig` | 等级上限取自 `Levels` 最大等级 | `go test ./internal/game -run TestBattlePassLevelCapFromConfig -count=1` |
| `TestBattlePassBuyExpFallbackWithoutConfig` | 空表时按 `15000` / `15` 兜底，第 16 次被拒 | `go test ./internal/game -run TestBattlePassBuyExpFallbackWithoutConfig -count=1` |
| `TestR3Generic2304DurationIntValue` | 2304 载荷在严格 descriptor 下 `Params[0].IntValue` 不丢字段 | `go test ./internal/game -run TestR3Generic2304DurationIntValue -count=1` |
| `TestR3Generic2306ReadyBoolValue` | 2306 的 `Params[0].BoolValue` 为 `COMMON_PARAM_TYPE_BOOL` | `go test ./internal/game -run TestR3Generic2306ReadyBoolValue -count=1` |
| `TestR3Generic2302IntParams` | 2302 副本与偏好频道 gid 的 INT 参数可读 | `go test ./internal/game -run TestR3Generic2302IntParams -count=1` |
| `TestR3Generic2308ParamsDispatch` | 2308 回显与天气预报的 12 条参数字段齐全 | `go test ./internal/game -run TestR3Generic2308ParamsDispatch -count=1` |
| `TestR3Generic2304DurationPushFrame` | `PushGenericDurationNotice` 真实发出 2304 帧且可严格解码 | `go test ./internal/game -run TestR3Generic2304DurationPushFrame -count=1` |
| `TestR3Generic2304DurationRemainSeconds` | 剩余秒数在部分进行、已超时、未来开始与无房间四种边界的取值 | `go test ./internal/game -run TestR3Generic2304DurationRemainSeconds -count=1` |

### 7.3 扩展路由与转盘

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestR2ExtRestaurantGridAndEat` | 2732 的 8 格、2733 的枚举与 repeated grid、2734/2736 的 grid 数组 | `go test ./internal/game -run TestR2ExtRestaurantGridAndEat -count=1` |
| `TestR2ExtTurntableRejectsMissingConfig` | 未配置活动 2635 回 `MODULE_CLOSE` 且不返回奖励索引，2638 记录为空 | `go test ./internal/game -run TestR2ExtTurntableRejectsMissingConfig -count=1` |
| `TestR2ExtTurntableRecordPageSize` | 40 条记录按每页 5 条分 8 页，第 9 页为空，缺省页码为 1 | `go test ./internal/game -run TestR2ExtTurntableRecordPageSize -count=1` |
| `TestR2ExtSPOperateEnum` | 2695 枚举名请求回 `OK` 且回显合法枚举 | `go test ./internal/game -run TestR2ExtSPOperateEnum -count=1` |
| `TestR2ExtActivityReplies` | 4512 与 4520 的回包字段由 handler 回填 | `go test ./internal/game -run TestR2ExtActivityReplies -count=1` |
| `TestR2ExtAllReplySchemas` | 本文覆盖的全部响应 opcode 代表字段集严格往返 | `go test ./internal/game -run TestR2ExtAllReplySchemas -count=1` |
| `TestR2ExtQuestRewardNoNestedActivity` | 2740 的 `quest` 不含 `activity_id`，顶层仍带回编号 | `go test ./internal/game -run TestR2ExtQuestRewardNoNestedActivity -count=1` |
| `TestActivityGiftRewardUsesConfiguredItems` | 2121 按 `ActivityGift` 配置发放并真实入包 | `go test ./internal/game -run TestActivityGiftRewardUsesConfiguredItems -count=1` |
| `TestActivityGiftMissingAchieveDoesNotConsumeClaim` | 配置缺失时 2121 两次都回 `CFG_NOT_FOUND` 且背包不变 | `go test ./internal/game -run TestActivityGiftMissingAchieveDoesNotConsumeClaim -count=1` |
| `TestR2ExtBuyGameCoinUsesConfiguredRatio` | 2531 按 `GameCoinBuy` 扣费并发游戏币 | `go test ./internal/game -run TestR2ExtBuyGameCoinUsesConfiguredRatio -count=1` |
| `TestR2ExtBuyGameCoinFallsBackWithoutConfig` | 无表时 2531 沿用 `102 / 100 / 100` | `go test ./internal/game -run TestR2ExtBuyGameCoinFallsBackWithoutConfig -count=1` |
| `TestR2ExtRestaurantQuestRewardUsesConfiguredTable` | 2739 按配置发代币与积分，同日重放回 `REPEAT` | `go test ./internal/game -run TestR2ExtRestaurantQuestRewardUsesConfiguredTable -count=1` |
| `TestR2ExtRestaurantQuestRewardFallsBackWithoutTable` | 餐厅任务表缺失时回退 `102 × 50` | `go test ./internal/game -run TestR2ExtRestaurantQuestRewardFallsBackWithoutTable -count=1` |
| `TestR2ExtInviteRewardUsesConfiguredPool` | 2252 与 4511 共用邀请任务链配置发奖 | `go test ./internal/game -run TestR2ExtInviteRewardUsesConfiguredPool -count=1` |
| `TestR2ExtInviteRewardFallsBackWithoutTable` | 邀请与召回配置缺失时回退 `102 × 80` | `go test ./internal/game -run TestR2ExtInviteRewardFallsBackWithoutTable -count=1` |
| `TestActivityTurntableConfigAndCost` | 活动到转盘子配置映射与首抽 / 十连消耗 | `go test ./internal/game -run TestActivityTurntableConfigAndCost -count=1` |
| `TestActivityTurntableWeightedSelectionAndRemaining` | `roll` 为 `0` 与 `total-1` 的边界、库存归零后不再被抽中 | `go test ./internal/game -run TestActivityTurntableWeightedSelectionAndRemaining -count=1` |
| `TestActivityTurntableDrawGrantsOutfitAndPersists` | 真实扣费、outfit 奖励分支、`draw_count` 与 `remaining` 落库、2634 回显 | `go test ./internal/game -run TestActivityTurntableDrawGrantsOutfitAndPersists -count=1` |
| `TestActivityTurntableRejectsUnknownActivity` | 未知活动不扣费也不发货 | `go test ./internal/game -run TestActivityTurntableRejectsUnknownActivity -count=1` |

### 7.4 邮件与体力 / 活力

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestR3ReceiveMailNoticeStrictGrantAndDedup` | 1128 新增通知字段、Unix 秒发送时间与同 `mailId` 去重 | `go test ./internal/game -run TestR3ReceiveMailNoticeStrictGrantAndDedup -count=1` |
| `TestR3ReceiveMailNoticeStrictDelete` | 1128 删除通知的 `deleted_mail_id` 语义 | `go test ./internal/game -run TestR3ReceiveMailNoticeStrictDelete -count=1` |
| `TestR3ReceiveMailNoticeStrictExpiry` | 1128 到期删除通知语义 | `go test ./internal/game -run TestR3ReceiveMailNoticeStrictExpiry -count=1` |
| `TestR3MailRewardsSkipInvalidInstanceConfigurations` | 六类实例道具配置缺失时附件被跳过 | `go test ./internal/game -run TestR3MailRewardsSkipInvalidInstanceConfigurations -count=1` |
| `TestMailClaimAllRejectsReplay` | 1125 一键领取重复请求不再发奖 | `go test ./internal/game -run TestMailClaimAllRejectsReplay -count=1` |
| `TestMemorialSupplyMailDisabledSendsNoAllItemsMail` | 开关关闭时 1122 只有一封无奖励欢迎邮件 | `go test ./internal/game -run TestMemorialSupplyMailDisabledSendsNoAllItemsMail -count=1` |
| `TestMemorialSupplyMailEnabledKeepsAllItemsMail` | 开关开启时 1122 含带奖励的补给邮件 | `go test ./internal/game -run TestMemorialSupplyMailEnabledKeepsAllItemsMail -count=1` |
| `TestEnergyBuyChargesCurrencyAndCountsDaily` | 1053 真实扣费并递增 `energyBuyNum` | `go test ./internal/game -run TestEnergyBuyChargesCurrencyAndCountsDaily -count=1` |
| `TestEnergyBuyInsufficientBalanceRejects` | 余额不足时 1054 回 `ITEM_NOT_ENOUGH` 且不发货 | `go test ./internal/game -run TestEnergyBuyInsufficientBalanceRejects -count=1` |
| `TestEnergyBuyDailyLimitEnforced` | 当日次数达到档位数时回限购状态 | `go test ./internal/game -run TestEnergyBuyDailyLimitEnforced -count=1` |
| `TestVitalityBuyChargesCurrencyAndCountsDaily` | 1623 真实扣费并递增 `vitalityBuyNum` | `go test ./internal/game -run TestVitalityBuyChargesCurrencyAndCountsDaily -count=1` |
| `TestEnergyBuyUsesConfiguredTiersOverHardcoded` | 1053 使用 `GlobalConfig` 档位而非写死值 | `go test ./internal/game -run TestEnergyBuyUsesConfiguredTiersOverHardcoded -count=1` |
| `TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig` | 无配置时回退 `102 / 60 / 60`、10 档 | `go test ./internal/game -run TestEnergyBuyFallsBackToLegacyDefaultsWithoutConfig -count=1` |
| `TestEnergyBuyInvalidTierKeepsFollowingTiers` | 单档非法时只该档回退，后续档继续生效 | `go test ./internal/game -run TestEnergyBuyInvalidTierKeepsFollowingTiers -count=1` |

包级命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game -run 'TestActivity\|TestGeneric\|TestCommerce\|TestRedemption\|TestMonthCard\|TestBattlePass\|TestR3Generic\|TestR2Ext\|TestR3ReceiveMail\|TestR3Mail\|TestMail\|TestMemorialSupplyMail\|TestEnergyBuy\|TestVitalityBuy' -count=1` | 运行本文涉及的测试名前缀 |
| `go test ./internal/game -count=1` | 运行该包全部测试 |
| `go test ./internal/game -race -count=1` | 在竞态检测下运行该包全部测试 |

测试用 `net.Pipe` 或临时 SQLite 文件构造会话与存储，协议数据来自外部容器描述符，无需外部服务或固定端口（`commerce_generic_test.go:42-60`、`r2_ext_routes_test.go:32-37`、`r3_activity_test.go:20-27`）
