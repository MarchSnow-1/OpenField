# 引擎与登录

> 覆盖源码：`internal/game/engine.go`、`internal/game/unlock.go`、`internal/game/player_selfheal.go`、`internal/asynclog/asynclog.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-06

## 1. 模块定位与职责边界

`engine.go` 文件头把本模块定义为 v0.1.0 游戏业务引擎：处理客户端登录握手、大厅初始化推送、心跳保活与基础场景同屏同步；对 v0.1.0 尚未展开的扩展玩法请求，只要协议注册表里存在对应响应消息，就自动回 `StatusCode_OK`，避免客户端界面卡住（`engine.go:1-5`）。`Engine` 实现 `netx.Handler`，分派游戏与客户端日志 TCP 报文（`engine.go:68-70`）。

| 职责 | 具体入口 | 位置 |
| --- | --- | --- |
| MsgID 路由与认证闸 | `OnPacket`：拒收会话拦截、未认证拦截、关键业务日志白名单、seq 去重、`switch msgID` | `engine.go:366-1052` |
| 登录三步握手与顶号 | 1001/1003/1005 处理器 | `engine.go:1112`、`engine.go:1257`、`engine.go:1331` |
| 大厅初始化 burst | 1006、1400、1706、1940/1580/2584/1454、1931、1016 及补发帧 | `engine.go:1352-1461`、`unlock.go:139-223` |
| 心跳、主动下线、日志鉴权 | 1007/1008、1009/1010、2201/2202 | `engine.go:1708`、`engine.go:1721`、`engine.go:2409` |
| 场景同步节拍 | `runSceneSyncLoop` 把 1203 记录合并为 1206；1208/1352 周期对时 | `engine.go:171-255`、`engine.go:2593`、`engine.go:2660` |
| 未路由请求兜底 | 仅对名字以 `Req` 结尾且相邻 `Rsp` 存在的消息回最小 `StatusCode_OK` | `engine.go:1039-1050`、`protocol/registry.go:340-352` |
| 登录读档自检与自动纠错 | `repairPlayerDataOnLogin` 在 1006 组装前修正异常频道号、武器预设引用、world_ext 残留与旧挑战星级 | `engine.go:1529`、`player_selfheal.go:41` |

明确不负责的部分：

| 不负责的内容 | 实际归属 | 依据 |
| --- | --- | --- |
| 场景频道成员、同屏状态结构的定义 | `scene.go` 的 `SceneManager` / `SceneKey` / `BuildScenePlayer` | `engine.go:77`、`scene.go:673` |
| 背包读写与道具消耗实现 | `inventory.go`（`loadInventory` / `ConsumeItem` / `itemDetailPushSafe`） | `inventory.go:211`、`inventory.go:815` |
| 队伍、房间与多人玩法状态 | `mp_room.go` 的 `MPManager` | `engine.go:83`、`engine.go:963-995` |
| 椅子、篝火、载具、区域等世界交互物状态 | `world_interact.go` 的 `WorldInteractManager` | `engine.go:80`、`engine.go:1636` |
| 照片墙、五子棋、商店、养成、活动的业务实现 | `photo_share.go`、`gomoku.go`、`shop.go`、`progression.go`、`activity.go` / `ext_routes.go` | `engine.go:81-82`、`engine.go:640-642`、`engine.go:1405` |

边界说明：`engine.go` 负责 1203 的接包、`ping` 字段钳制、1206 的构造与节拍，但 1206 的频道成员表与快照缓存由 `scene.go` 提供（`engine.go:2077-2127`、`engine.go:1997-2075`）。

与其他模块的协作接口：

| 依赖对象 | 注入/持有方式 | 本模块使用点 |
| --- | --- | --- |
| `netx.Session` | `OnConnect` / `OnDisconnect` / `OnPacket` 参数 | `engine.go:269`、`engine.go:335`、`engine.go:366` |
| `protocol.Registry` | `NewEngine` 入参，解码与兜底编码 | `engine.go:102`、`engine.go:1066`、`engine.go:1096` |
| `store.Store` | `NewEngine` 入参，主档与 KV 持久化 | `engine.go:102`、`engine.go:1217`、`engine.go:2428` |
| `dispatch.TokenStore` | `NewEngine` 入参，1001 令牌反查 | `engine.go:1122` |
| `gamedata.Tables` | `SetTables` 注入，初值为 `gamedata.Empty()` | `engine.go:119`、`engine.go:260` |
| `SceneManager` / `PlayerLockTable` / `SeqDeduper` | `NewEngine` 内创建 | `engine.go:120-122` |
| `WorldInteractManager` / `GomokuManager` / `PhotoShareManager` / `MPManager` | `NewEngine` 内创建，子模块处理器从 switch 调用 | `engine.go:123-126` |

## 2. 核心数据结构与持久化

`Engine` 关键字段（只列本模块直接读写的状态）：

| 字段 | 类型 | 作用 | 位置 |
| --- | --- | --- | --- |
| `cfg` / `reg` / `tokens` / `store` | 配置、协议注册表、令牌库、统一存储 | 启动注入的四项外部依赖 | `engine.go:72-75` |
| `tables` | `*gamedata.Tables` | 只读静态表索引；空表用 `gamedata.Empty()` 占位 | `engine.go:76`、`engine.go:119` |
| `scenes` | `*SceneManager` | 频道成员、同屏快照与同步队列 | `engine.go:77` |
| `playerLocks` | `*PlayerLockTable` | 64 分片玩家锁，供跨文件关键区共用 | `engine.go:78`、`lock_seq.go:20-22` |
| `seqDedup` | `*SeqDeduper` | 按 pid 维护重连去重窗口 | `engine.go:79`、`lock_seq.go:120-123` |
| `metrics` | `engineMetrics` | 收包计数、1203/1206 计数与 TPS 统计 | `engine.go:84`、`engine.go:53-66` |
| `sessionsMu` / `onlineByPID` | `RWMutex` / `map[uint32]*netx.Session` | 当前在线会话映射，按玩家编号索引 | `engine.go:85-86` |
| `rejectMu` / `rejectedSess` | `RWMutex` / `map[uint64]uint32` | 顶号或主动下线的会话拒收登记，键为会话 ID | `engine.go:87-88` |
| `invMu` | `Mutex` | 背包、家园、世界状态、染色与祈愿树快照的共享临界区 | `engine.go:89` |
| `chatMu` / `chatChannelByS` / 三份 `Hist` | `RWMutex` / 映射与切片 | 聊天频道索引与场景/房间/私聊历史 | `engine.go:90-94` |
| `logTokenMu` / `logTokensByPID` | `RWMutex` / `map[uint32]string` | 每次登录签发的日志服令牌，仅进程内存 | `engine.go:95-96`、`engine.go:2379-2391` |

状态存放位置：

| 状态 | 存放位置 | 键 / namespace | 位置 |
| --- | --- | --- | --- |
| 在线会话、拒收登记、聊天历史、日志令牌、去重窗口 | 仅进程内存 | 无持久键 | `engine.go:85-96`、`engine.go:79` |
| 玩家主档（名字/等级/经验/头像/场景/频道等） | `store.GetPlayer` / `SavePlayer` | 按 `PlayerID` 读写，不走 `player_kv` | `engine.go:1217`、`engine.go:1250`、`engine.go:1912` |
| 当天是否首次登录 | `player_kv` | `namespace=player_login`，`k=last_login_date`，值为 `2006-01-02` | `engine.go:1520-1540` |
| 档案自由字段 | `player_kv` | `namespace=archive`，`k` 取请求 `key` | `engine.go:2428`、`engine.go:2443` |
| 新手引导记录 | `player_kv` | `namespace=tutorial`，`k` 取 `tutorial_id` | `engine.go:2551` |
| 月卡已领天数 | `player_kv` | `namespace=month_card`，`k=reward_days` | `engine.go:1508`、`commerce_generic.go:99` |
| 背包道具 JSON | `player_kv` | `namespace=inventory`，`k=items_json` | `inventory.go:24-25`、`inventory.go:216` |
| 世界状态 JSON（含祈愿树节点） | `player_kv` | `namespace=world`，`k=state_json` | `world_dungeon.go:26-27`、`world_dungeon.go:577` |

`player_kv` 的物理表由 `internal/store` 定义，主键为 `(player_id, namespace, k)`（`store/sqlite.go:139-145`、`store/mysql.go:74-80`），读写语句见 `store/sqlstore.go:377-394`。

MemorialMode（纪念服）差异：

| 条件 | 行为 | 位置 |
| --- | --- | --- |
| `e.cfg == nil || e.cfg.Server.MemorialMode` 为真 | 判定为纪念服；配置为空时也按纪念服处理 | `engine.go:1215` |
| 已存在主档且 `p.Level < maxLv` | 把等级抬到 `maxLv` 并立即 `SavePlayer` | `engine.go:1218-1221` |
| 新建主档 | `initialLevel = maxLv`，否则为 1 | `engine.go:1229-1232` |
| 上限来源 | `tables.MaxPlayerLevel`，缺失或为 0 时回退 50 | `engine.go:1198-1203` |
| 登录后同步 | 紧随 1006 下发 1520，携带最终 `level` 与 `exp`，让已加载的玩家模型对齐 | `engine.go:1400`、`engine.go:2572-2586` |

## 3. 协议与入口清单

`OnPacket` 的 `switch msgID` 有 299 个 `case` 标签，其中 `case 1901, 1903, 1905` 合并三个 MsgID，共 **301 条 opcode**。`protocol.LoadRegistryBytes` 从 外部 OFPD 容器的 `FileDescriptorSet` 加载注册表，`SortedOpcodes()` 返回排序后的 opcode（`protocol/registry.go:70-164`、`protocol/registry.go:366-377`）；描述符同时提供字段类型，“核心字段与单位”列中标注“待确认”的字段在源码中只有名字、没有单位注释或读取逻辑。

入站方向统一为 `Req`，尚无 `Notify` 进入 `OnPacket` 的 `switch`：未路由分支只对消息名以 `Req` 结尾、相邻编号以 `Rsp` 结尾的消息兜底（`engine.go:1039-1050`）。所有 `Req` 名称均可在本表核对。

### 3.1 OnPacket 全量 opcode

| MsgID | 消息名 | 方向 | Handler 函数 | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1001 | VerifyLoginTokenReq | 客户端→服务端 | e.handleVerifyLoginToken(sess, pkt)（engine.go:441） | account_type:uint32、sdkUid:string、login_token:string、channelCode:string、os:enum、sdkUid2:string、login_token2:string、account_type2:uint32、os2:enum、device_uuid:string、language:enum |
| 1003 | PlayerLoginReq | 客户端→服务端 | e.handlePlayerLogin(sess, pkt)（engine.go:443） | lang:string、client_version:string、resource_version:string、device_uuid:string、device_model:string、version_number:string、analysis_distinct_id:string、force_scene_id:uint32、is_reconnect:bool、network:string、ip:string、ipv6:string、os_name:string、os_ver:string、client_seq_id:uint32、server_seq_id:uint32、fg_info:bytes、language:enum |
| 1005 | PlayerMainDataReq | 客户端→服务端 | e.handlePlayerMainData(sess, pkt)（engine.go:445） | — |
| 1007 | PlayerPingReq | 客户端→服务端 | e.handlePlayerPing(sess, pkt)（engine.go:447） | client_time_ms（毫秒时间戳，JSON 中为字符串） |
| 1009 | PlayerOfflineReq | 客户端→服务端 | e.handlePlayerOffline(sess, pkt)（engine.go:449） | — |
| 1013 | GmCodeReq | 客户端→服务端 | HandleGmCode(e, sess, pkt)（engine.go:451） | param:string |
| 1035 | CharacterSkillLevelUpReq | 客户端→服务端 | e.handleCharacterSkillLevelUp(sess, pkt)（engine.go:453） | char_id:uint32、skill_id:uint32 |
| 1037 | CharacterStarUpReq | 客户端→服务端 | e.handleCharacterStarUp(sess, pkt)（engine.go:455） | charId:uint32 |
| 1039 | CharacterLevelUpReq | 客户端→服务端 | e.handleCharacterLevelUp(sess, pkt)（engine.go:457） | charId:uint32、nums:int64[] |
| 1041 | CharacterLevelBreakReq | 客户端→服务端 | e.handleCharacterLevelBreak(sess, pkt)（engine.go:459） | charId:uint32 |
| 1051 | PlayerEnergyInfoReq | 客户端→服务端 | e.handlePlayerEnergyInfo(sess, pkt)（engine.go:461） | — |
| 1053 | PlayerEnergyBuyReq | 客户端→服务端 | e.handlePlayerEnergyBuy(sess, pkt)（engine.go:463） | — |
| 1121 | GetMailsReq | 客户端→服务端 | e.handleGetMails(sess, pkt)（engine.go:465） | — |
| 1125 | OperateMailsReq | 客户端→服务端 | e.handleOperateMails(sess, pkt)（engine.go:467） | operate_type:enum、mail_id:uint32 |
| 1201 | ChangeSceneChannelReq | 客户端→服务端 | e.handleChangeSceneChannel(sess, pkt)（engine.go:469） | scene_id:uint32、channel_label:uint32、pos:message、rot:message、not_in_scene:bool、password:string、target_player_label:uint32、fg_info:bytes |
| 1203 | PlayerSceneRecordReq | 客户端→服务端 | e.handlePlayerSceneRecord(sess, pkt)（engine.go:471） | data:message |
| 1211 | SetArchiveInfoReq | 客户端→服务端 | e.handleSetArchiveInfo(sess, pkt)（engine.go:473） | key:string、value:string |
| 1213 | GetArchiveInfoReq | 客户端→服务端 | e.handleGetArchiveInfo(sess, pkt)（engine.go:475） | key:string |
| 1301 | ChallengeFriendRankReq | 客户端→服务端 | e.handleChallengeFriendRank(sess, pkt)（engine.go:477） | — |
| 1321 | ChallengeStateUpdateReq | 客户端→服务端 | e.handleChallengeStateUpdate(sess, pkt)（engine.go:479） | challenge_id:uint32、battle_state:enum、use_time（单位待确认） |
| 1323 | RiddleStateUpdateReq | 客户端→服务端 | e.handleRiddleStateUpdate(sess, pkt)（engine.go:481） | riddle_id:uint32、battle_state:enum、is_win:bool |
| 1325 | FlagBattleStateUpdateReq | 客户端→服务端 | e.handleFlagBattleStateUpdate(sess, pkt)（engine.go:483） | battle_id:uint32、battle_state:enum、mission_type:enum |
| 1327 | BattleEncounterStateUpdateReq | 客户端→服务端 | e.handleBattleEncounterStateUpdate(sess, pkt)（engine.go:485） | encounter_id:uint32、battleState:enum |
| 1329 | BattleEncounterInfoReq | 客户端→服务端 | e.handleBattleEncounterInfo(sess, pkt)（engine.go:487） | encounter_ids:uint32[] |
| 1331 | DungeonRepeatEnterReq | 客户端→服务端 | e.handleDungeonRepeatEnter(sess, pkt)（engine.go:489） | char1:uint32、char2:uint32、char3:uint32 |
| 1333 | DungeonViewReq | 客户端→服务端 | e.handleDungeonView(sess, pkt)（engine.go:491） | dungeon_id:uint32 |
| 1335 | DungeonEnterReq | 客户端→服务端 | e.handleDungeonEnter(sess, pkt)（engine.go:493） | char1:uint32、char2:uint32、char3:uint32、dungeon_id:uint32、cost_item_id:uint32、Pos:message、Rot:message |
| 1337 | DungeonExitReq | 客户端→服务端 | e.handleDungeonExit(sess, pkt)（engine.go:495） | isForceExit:bool |
| 1339 | DungeonFinishReq | 客户端→服务端 | e.handleDungeonFinish(sess, pkt)（engine.go:497） | — |
| 1341 | CollectCoinReq | 客户端→服务端 | e.handleCollectCoin(sess, pkt)（engine.go:499） | coinIndex:uint32 |
| 1343 | DungeonTaskFinishRewardReq | 客户端→服务端 | e.handleDungeonTaskFinishReward(sess, pkt)（engine.go:501） | dungeon_id:uint32 |
| 1345 | DungeonStarRewardReq | 客户端→服务端 | e.handleDungeonStarReward(sess, pkt)（engine.go:503） | dungeon_id:uint32 |
| 1347 | DungeonOperateReq | 客户端→服务端 | e.handleDungeonOperate(sess, pkt)（engine.go:505） | operateType:enum、bonusType:enum |
| 1353 | DungeonSweepReq | 客户端→服务端 | e.handleDungeonSweep(sess, pkt)（engine.go:507） | dungeon_id:uint32 |
| 1365 | GetOneTypeLifePictorialBookCountReq | 客户端→服务端 | e.HandlePictorialBookCount(sess, pkt)（engine.go:509） | life_type:enum |
| 1369 | GetLifeInfoReq | 客户端→服务端 | e.HandleGetLifeInfo(sess, pkt)（engine.go:511） | life_type:enum |
| 1379 | CookingFoodReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1380, gamedata.LifeTypeCooking, "food_id")（engine.go:513） | food_id:uint32、hasCampFire:bool |
| 1381 | MakePropReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1382, gamedata.LifeTypeMaking, "make_id")（engine.go:515） | make_id:uint32 |
| 1383 | HandicraftReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1384, gamedata.LifeTypeHandicraft, "handicraft_id")（engine.go:517） | handicraft_id:uint32 |
| 1385 | SewingReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1386, gamedata.LifeTypeSewing, "Sewing_id")（engine.go:519） | Sewing_id:uint32 |
| 1387 | GetLifeAchievementRewardReq | 客户端→服务端 | e.HandleLifeAchievementReward(sess, pkt)（engine.go:521） | achieve_id:uint32、life_type:enum |
| 1389 | LifeLeveUpReq | 客户端→服务端 | e.HandleLifeLevelUp(sess, pkt)（engine.go:523） | life_type:enum |
| 1391 | GetLifeAchieveReq | 客户端→服务端 | e.HandleGetLifeAchieve(sess, pkt)（engine.go:525） | life_type:enum |
| 1393 | LifeSkillLevelUpReq | 客户端→服务端 | e.HandleLifeSkillLevelUp(sess, pkt)（engine.go:527） | life_type:enum、skill_id:uint32、is_force_study:bool |
| 1395 | GetLifeSkillReq | 客户端→服务端 | e.HandleGetLifeSkill(sess, pkt)（engine.go:529） | life_type:enum |
| 1397 | FishingReq | 客户端→服务端 | e.HandleFishing(sess, pkt)（engine.go:531） | is_cancel:bool、fishing_box_id:uint32、fishing_rod_id:uint32、fishing_pond_id:uint32 |
| 1401 | GetWeaponReq | 客户端→服务端 | e.handleGetWeapon(sess, pkt)（engine.go:533） | weaponSystemType:enum、startIndex:uint32、endIndex:uint32 |
| 1403 | GetArmorReq | 客户端→服务端 | e.handleGetArmor(sess, pkt)（engine.go:535） | weaponSystemType:enum、startIndex:uint32、endIndex:uint32 |
| 1405 | GetPosterReq | 客户端→服务端 | e.handleGetPoster(sess, pkt)（engine.go:537） | startIndex:uint32、endIndex:uint32 |
| 1407 | TempPackItemDropReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1408)（engine.go:539） | index:uint32 |
| 1409 | TempPackItemStoreReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1410)（engine.go:541） | — |
| 1411 | TempPackSortReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1412)（engine.go:543） | — |
| 1413 | TempPackWearEquipReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1414)（engine.go:545） | index:uint32、charId:uint32 |
| 1415 | GetAllCharacterEquipReq | 客户端→服务端 | e.handleGetAllCharacterEquip(sess, pkt)（engine.go:547） | — |
| 1417 | CharacterEquipUpdateReq | 客户端→服务端 | e.handleCharacterEquipUpdate(sess, pkt)（engine.go:549） | charId:uint32、equipmentPreset:message |
| 1419 | CharacterEquipPresetSwitchReq | 客户端→服务端 | e.handleCharacterEquipPresetSwitch(sess, pkt)（engine.go:551） | charId:uint32、presetIndex:uint32 |
| 1421 | PosterStarUpReq | 客户端→服务端 | e.handlePosterStarUp(sess, pkt)（engine.go:553） | posterInstanceId:uint32、costPosterInstanceId:uint32[] |
| 1423 | PosterIllustrationListReq | 客户端→服务端 | e.handlePosterIllustrationList(sess, pkt)（engine.go:555） | — |
| 1425 | PosterIllustrationRewardReq | 客户端→服务端 | e.handlePosterIllustrationReward(sess, pkt)（engine.go:557） | posterIllustrationId:uint32 |
| 1427 | LockEquipReq | 客户端→服务端 | e.handleLockEquip(sess, pkt)（engine.go:559） | instanceId:uint32、equipType:enum |
| 1443 | GachaListReq | 客户端→服务端 | e.handleGachaList(sess, pkt)（engine.go:561） | — |
| 1445 | GachaReq | 客户端→服务端 | e.handleGacha(sess, pkt)（engine.go:563） | gachaId:uint32、isSingle:bool |
| 1447 | GachaFullPickReq | 客户端→服务端 | e.handleGachaFullPick(sess, pkt)（engine.go:565） | gachaId:uint32、itemId:uint32 |
| 1449 | GachaRecordReq | 客户端→服务端 | e.handleGachaRecord(sess, pkt)（engine.go:567） | gachaId:uint32、page:uint32 |
| 1451 | GamePlayRewardReq | 客户端→服务端 | e.handleGamePlayReward(sess, pkt)（engine.go:569） | rewardId:uint32、num:uint32 |
| 1479 | GetCharacterAchievementListReq | 客户端→服务端 | e.handleGetCharacterAchievementList(sess, pkt)（engine.go:571） | characterId:uint32 |
| 1485 | GetCharacterAchievementBadgeAwardReq | 客户端→服务端 | e.handleCharacterAchievementBadgeAward(sess, pkt)（engine.go:573） | characterId:uint32、achievementId:uint32 |
| 1481 | GetCharacterAchievementAwardReq | 客户端→服务端 | e.handleGetCharacterAchievementAward(sess, pkt)（engine.go:575） | characterId:uint32、rewardIndex:uint32 |
| 1483 | GetCharacterAchievementUnlockPaymentReq | 客户端→服务端 | e.handleGetCharacterAchievementUnlockPayment(sess, pkt)（engine.go:577） | characterId:uint32 |
| 1511 | ChangeNickNameReq | 客户端→服务端 | e.handleChangeNickName(sess, pkt)（engine.go:579） | nickName:string、birthday:string |
| 1513 | ChangeSignReq | 客户端→服务端 | e.handleChangeSign(sess, pkt)（engine.go:581） | sign:string |
| 1515 | ChangeHeadReq | 客户端→服务端 | e.handleChangeHead(sess, pkt)（engine.go:583） | head:uint32 |
| 1517 | ChangePhoneBackgroundReq | 客户端→服务端 | e.handleChangePhoneBackground(sess, pkt)（engine.go:585） | phoneBackground:uint32 |
| 1521 | ChangePlayerSexReq | 客户端→服务端 | e.handleChangePlayerSex(sess, pkt)（engine.go:587） | sex:enum |
| 1523 | WorldLevelAchieveListReq | 客户端→服务端 | e.handleWorldLevelAchieveList(sess, pkt)（engine.go:589） | — |
| 1525 | UnlockWorldLevelReq | 客户端→服务端 | e.handleUnlockWorldLevel(sess, pkt)（engine.go:591） | world_level:uint32 |
| 1527 | ChangeWorldLevelReq | 客户端→服务端 | e.handleChangeWorldLevel(sess, pkt)（engine.go:593） | world_level:uint32 |
| 1529 | UnlockHeadListReq | 客户端→服务端 | e.handleUnlockHeadList(sess, pkt)（engine.go:595） | — |
| 1531 | PlayerLevelRewardReq | 客户端→服务端 | e.handlePlayerLevelReward(sess, pkt)（engine.go:597） | level:uint32 |
| 1539 | ChangePhoneCaseReq | 客户端→服务端 | e.handleChangePhoneCase(sess, pkt)（engine.go:599） | phoneCase:uint32 |
| 1589 | TutorialReq | 客户端→服务端 | e.handleTutorial(sess, pkt)（engine.go:601） | tutorial_id:uint32、tutorial_name:string |
| 1611 | PlayerAbilityListReq | 客户端→服务端 | e.handlePlayerAbilityList(sess, pkt)（engine.go:603） | — |
| 1613 | PlayerAbilityLevelUpReq | 客户端→服务端 | e.handlePlayerAbilityLevelUp(sess, pkt)（engine.go:605） | abilityId:uint32 |
| 1621 | PlayerVitalityReq | 客户端→服务端 | e.handlePlayerVitality(sess, pkt)（engine.go:607） | — |
| 1623 | PlayerVitalityBuyReq | 客户端→服务端 | e.handlePlayerVitalityBuy(sess, pkt)（engine.go:609） | — |
| 1631 | AbilityBadgeListReq | 客户端→服务端 | e.handleAbilityBadgeList(sess, pkt)（engine.go:611） | sceneId:uint32 |
| 1633 | AbilityBadgePageBoxActiveReq | 客户端→服务端 | e.handleAbilityBadgePageBoxActive(sess, pkt)（engine.go:613） | page:uint32、boxId:uint32 |
| 1635 | AbilityBadgePageRewardReq | 客户端→服务端 | e.handleAbilityBadgePageReward(sess, pkt)（engine.go:615） | page:uint32 |
| 1637 | AbilityBadgeAchieveRewardReq | 客户端→服务端 | e.handleAbilityBadgeAchieveReward(sess, pkt)（engine.go:617） | achieveIds:uint32[] |
| 1641 | UpdateTeamReq | 客户端→服务端 | e.handleUpdateTeam(sess, pkt)（engine.go:619） | char1:uint32、char2:uint32、char3:uint32 |
| 1645 | OutfitDyeUnlockIndexReq | 客户端→服务端 | e.handleOutfitDyeUnlockIndex(sess, pkt)（engine.go:621） | outfitId:uint32、index:uint32 |
| 1647 | OutfitDyeReq | 客户端→服务端 | e.handleOutfitDye(sess, pkt)（engine.go:623） | outfitId:uint32、uvy:float、pos:uint32、schemeIndex:uint32、addRateColorIndex:uint32、specifyColor:message |
| 1651 | OutfitColorantSelectReq | 客户端→服务端 | e.handleOutfitColorantSelect(sess, pkt)（engine.go:625） | outfitId:uint32、colorantItemId:uint32 |
| 1653 | OutfitRandomColorReq | 客户端→服务端 | e.handleOutfitRandomColor(sess, pkt)（engine.go:627） | outfitId:uint32、uvy:float |
| 1655 | OutFitDyeSaveReq | 客户端→服务端 | e.handleOutFitDyeSave(sess, pkt)（engine.go:629） | outfitId:uint32、schemeIndex:uint32、pos:uint32、isSaveDyeResult:bool |
| 1657 | OutfitPresetUpdateReq | 客户端→服务端 | e.handleOutfitPresetUpdate(sess, pkt)（engine.go:631） | charId:uint32、preset:message |
| 1659 | OutfitPresetSwitchReq | 客户端→服务端 | e.handleOutfitPresetSwitch(sess, pkt)（engine.go:633） | charId:uint32、usePresetIndex:uint32 |
| 1661 | OutfitHideSwitchReq | 客户端→服务端 | e.handleOutfitHideSwitch(sess, pkt)（engine.go:635） | charId:uint32、hideInfo:message |
| 1671 | UpdateCharacterAppearanceReq | 客户端→服务端 | e.handleUpdateCharacterAppearance(sess, pkt)（engine.go:637） | charId:uint32、appearance:message |
| 1675 | ShopInfoReq | 客户端→服务端 | e.handleShopInfo(sess, pkt)（engine.go:639） | shopId:uint32 |
| 1677 | ShopBuyReq | 客户端→服务端 | e.handleShopBuy(sess, pkt)（engine.go:641） | shopId:uint32、gridId:uint32、buyTimes:uint32、itemId:uint32 |
| 1681 | PlaceFurnitureReq | 客户端→服务端 | e.handlePlaceFurniture(sess, pkt)（engine.go:643） | furnitureItemId:uint32、pos:message、rot:message、furnitureId:int64、layerNum:uint32 |
| 1683 | TakeOutFurnitureReq | 客户端→服务端 | e.handleTakeOutFurniture(sess, pkt)（engine.go:645） | furnitureId:int64、isPutInPackage:bool |
| 1685 | GetGardenInfoReq | 客户端→服务端 | e.handleGetGardenInfo(sess, pkt)（engine.go:647） | — |
| 1687 | SwitchGardenStatusReq | 客户端→服务端 | e.handleSwitchGardenStatus(sess, pkt)（engine.go:649） | isOpen:bool、password:string |
| 1693 | DoLikesReq | 客户端→服务端 | e.handleDoLikes(sess, pkt)（engine.go:651） | — |
| 1701 | WeaponInscriptionInlaidReq | 客户端→服务端 | e.handleWeaponInscriptionInlaid(sess, pkt)（engine.go:653） | weaponInstanceId:uint32、inscriptionId:uint32 |
| 1703 | WeaponInscriptionRemoveReq | 客户端→服务端 | e.handleWeaponInscriptionRemove(sess, pkt)（engine.go:655） | weaponInstanceId:uint32 |
| 1723 | AcceptQuestReq | 客户端→服务端 | e.handleAcceptQuest(sess, pkt)（engine.go:657） | questId:uint32、questType:enum |
| 1725 | ClaimQuestRewardReq | 客户端→服务端 | e.handleQuestClaimDispatch(sess, pkt)（engine.go:659） | questId:uint32、questType:enum |
| 1727 | FriendSearchReq | 客户端→服务端 | e.handleFriendSearch(sess, pkt)（engine.go:661） | searchArgs:string |
| 1729 | FriendAddReq | 客户端→服务端 | e.handleFriendAdd(sess, pkt)（engine.go:663） | player_id:uint32 |
| 1731 | FriendDelReq | 客户端→服务端 | e.handleFriendDel(sess, pkt)（engine.go:665） | player_id:uint32 |
| 1733 | FriendBlackReq | 客户端→服务端 | e.handleFriendBlack(sess, pkt)（engine.go:667） | player_id:uint32、isRemove:bool |
| 1735 | FriendHandleReq | 客户端→服务端 | e.handleFriendHandle(sess, pkt)（engine.go:669） | player_id:uint32、isAgree:bool |
| 1739 | FriendReq | 客户端→服务端 | e.handleFriendList(sess, pkt)（engine.go:671） | type:enum |
| 1741 | CollectingReq | 客户端→服务端 | e.handleCollecting(sess, pkt)（engine.go:673） | itemId:uint32 |
| 1743 | CollectionRewardReq | 客户端→服务端 | e.handleCollectionReward(sess, pkt)（engine.go:675） | itemId:uint32 |
| 1745 | TreasureBoxOpenReq | 客户端→服务端 | e.handleTreasureBoxOpen(sess, pkt)（engine.go:677） | boxType:enum、treasureBoxIndex:uint32、loc_type:enum |
| 1747 | TreasureBoxPickupReq | 客户端→服务端 | e.handleTreasureBoxPickup(sess, pkt)（engine.go:679） | boxType:enum、boxIndex:uint32、pickIndex:int32、loc_type:enum |
| 1749 | PickupReq | 客户端→服务端 | e.handlePickup(sess, pkt)（engine.go:681） | dropItemIndex:uint32、pickIndex:int32 |
| 1751 | GatherReq | 客户端→服务端 | e.handleGather(sess, pkt)（engine.go:683） | gatherItem:message |
| 1755 | GetAchieveGroupAwardReq | 客户端→服务端 | e.handleGetAchieveGroupAward(sess, pkt)（engine.go:685） | groupId:uint32 |
| 1757 | GetAchieveGroupListReq | 客户端→服务端 | e.handleGetAchieveGroupList(sess, pkt)（engine.go:687） | — |
| 1759 | GetOneAchieveAwardReq | 客户端→服务端 | e.handleGetOneAchieveAward(sess, pkt)（engine.go:689） | achieveId:uint32 |
| 1761 | GetAchieveOneGroupReq | 客户端→服务端 | e.handleGetAchieveOneGroup(sess, pkt)（engine.go:691） | groupId:uint32 |
| 1781 | SetFriendExtInfoReq | 客户端→服务端 | e.handleSetFriendExtInfo(sess, pkt)（engine.go:693） | playerId:uint32、data:message[] |
| 1801 | SceneSitChairReq | 客户端→服务端 | e.worldInteract.HandleSitChair(e, sess, pkt)（engine.go:695） | chairId:int64、seatId:int32、isSit:bool |
| 1803 | NpcTalkReq | 客户端→服务端 | e.handleNpcTalk(sess, pkt)（engine.go:697） | id:uint32、talkType:enum |
| 1819 | ExploreInitReq | 客户端→服务端 | e.handleExploreInit(sess, pkt)（engine.go:699） | — |
| 1821 | ExploreReq | 客户端→服务端 | e.handleExploreStart(sess, pkt)（engine.go:701） | exploreId:uint32、isActivity:bool |
| 1823 | ExploreQuickFinishReq | 客户端→服务端 | e.handleExploreQuickFinish(sess, pkt)（engine.go:703） | exploreId:uint32、isActivity:bool |
| 1825 | ExploreRewardReq | 客户端→服务端 | e.handleExploreReward(sess, pkt)（engine.go:705） | exploreId:uint32、isActivity:bool |
| 1827 | ExploreCancelReq | 客户端→服务端 | e.handleExploreCancel(sess, pkt)（engine.go:707） | exploreId:uint32、isActivity:bool |
| 1829 | ExploreCollectRewardReq | 客户端→服务端 | e.handleExploreCollectReward(sess, pkt)（engine.go:709） | exploreId:uint32、isActivity:bool |
| 1833 | IntervalStartReq | 客户端→服务端 | e.handleIntervalStart(sess, pkt)（engine.go:711） | — |
| 1835 | IntervalJoinReq | 客户端→服务端 | e.handleIntervalJoin(sess, pkt)（engine.go:713） | friendId:uint32、intervalParam:string |
| 1837 | IntervalQuickReq | 客户端→服务端 | e.handleIntervalQuick(sess, pkt)（engine.go:715） | — |
| 1839 | IntervalRewardReq | 客户端→服务端 | e.handleIntervalReward(sess, pkt)（engine.go:717） | friendId:uint32、intervalParam:string |
| 1841 | FriendIntervalInitReq | 客户端→服务端 | e.handleFriendIntervalInit(sess, pkt)（engine.go:719） | — |
| 1843 | SelfIntervalInitReq | 客户端→服务端 | e.handleSelfIntervalInit(sess, pkt)（engine.go:721） | — |
| 1851 | MonsterDeadReq | 客户端→服务端 | e.handleMonsterDead(sess, pkt)（engine.go:723） | monsterId:uint32、monsterIndex:uint32 |
| 1861 | ManualListReq | 客户端→服务端 | e.handleManualList(sess, pkt)（engine.go:725） | — |
| 1863 | ManualFlagUnlockReq | 客户端→服务端 | e.handleManualFlagUnlock(sess, pkt)（engine.go:727） | flagId:uint32 |
| 1865 | ManualFlagRewardReq | 客户端→服务端 | e.handleManualFlagReward(sess, pkt)（engine.go:729） | flagId:uint32 |
| 1871 | SceneProcessListReq | 客户端→服务端 | e.handleSceneProcessList(sess, pkt)（engine.go:731） | — |
| 1891 | SupplyBoxInfoReq | 客户端→服务端 | e.handleSupplyBoxInfo(sess, pkt)（engine.go:733） | — |
| 1893 | SupplyBoxRewardReq | 客户端→服务端 | e.handleSupplyBoxReward(sess, pkt)（engine.go:735） | — |
| 1901 | AreaCloseReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:737） | areaId:uint32 |
| 1903 | AreaUnlockReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:737） | areaId:uint32 |
| 1905 | AreaLevelUpReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:737） | areaId:uint32 |
| 1907 | AreaAchieveListReq | 客户端→服务端 | e.handleAreaAchieveList(sess, pkt)（engine.go:739） | areaId:uint32 |
| 1911 | PopEmojiReq | 客户端→服务端 | e.handlePopEmoji(sess, pkt)（engine.go:741） | emojiId:uint32 |
| 1913 | PlaceCampFireReq | 客户端→服务端 | e.worldInteract.HandlePlaceCampFire(e, sess, pkt)（engine.go:743） | pos:message、rot:message、actionId:uint32 |
| 1919 | SceneInterActionPlayStatusReq | 客户端→服务端 | e.handleSceneInterActionPlayStatus(sess, pkt)（engine.go:745） | actionStatus:message、pushType:enum |
| 1923 | RemoveCampFireReq | 客户端→服务端 | e.worldInteract.HandleRemoveCampFire(e, sess, pkt)（engine.go:747） | campFireId:uint32 |
| 1930 | ChangeChatChannelReq | 客户端→服务端 | e.handleChangeChatChannel(sess, pkt)（engine.go:749） | channel_id:uint32 |
| 1933 | SendChatMsgReq | 客户端→服务端 | e.handleSendChatMsg(sess, pkt)（engine.go:751） | type:enum、playerId:uint32、text:string、expression:uint32 |
| 1355 | ItemSweepReq | 客户端→服务端 | e.handleItemSweep(sess, pkt)（engine.go:753） | item_id:uint32、count:uint32、is_sweep:bool |
| 1951 | CollectVoiceRegionReq | 客户端→服务端 | e.handleCollectVoiceRegion(sess, pkt)（engine.go:755） | voiceId:uint32 |
| 1953 | CharacterDeadReq | 客户端→服务端 | e.handleCharacterDead(sess, pkt)（engine.go:757） | character_id:uint32 |
| 1955 | CharacterGatherWeaponUpdateReq | 客户端→服务端 | e.handleCharacterGatherWeaponUpdate(sess, pkt)（engine.go:759） | character_id:uint32、weapon_id:uint32 |
| 1957 | EquipDisassembleReq | 客户端→服务端 | e.handleEquipDisassemble(sess, pkt)（engine.go:761） | weaponIds:uint32[]、armorIds:uint32[] |
| 1959 | ItemUseReq | 客户端→服务端 | e.handleItemUse(sess, pkt)（engine.go:763） | itemId:uint32、num:uint32、chooseItemId:uint32 |
| 1961 | WeaponStrengthReq | 客户端→服务端 | e.handleWeaponStrength(sess, pkt)（engine.go:765） | weaponInstanceId:uint32 |
| 1963 | ArmorStrengthReq | 客户端→服务端 | e.handleArmorStrength(sess, pkt)（engine.go:767） | armorInstanceId:uint32 |
| 1965 | OtherPlayerInfoReq | 客户端→服务端 | e.handleOtherPlayerInfo(sess, pkt)（engine.go:769） | playerId:uint32 |
| 1967 | SendActionReq | 客户端→服务端 | e.handleSendAction(sess, pkt)（engine.go:771） | actionId:uint32 |
| 1977 | MultipleActionAcceptReq | 客户端→服务端 | e.handleMultipleActionAccept(sess, pkt)（engine.go:773） | status:enum、actionId:uint32、fromPlayerId:uint32 |
| 1985 | ActivitySignInReq | 客户端→服务端 | e.handleActivitySignIn(sess, pkt)（engine.go:775） | activityId:uint32、day:uint32 |
| 1995 | ActivityRegularRewardReq | 客户端→服务端 | e.handleActivityRegularReward(sess, pkt)（engine.go:777） | activityId:uint32、param:uint32、poolType:uint32 |
| 1991 | ActivityQuestRewardReq | 客户端→服务端 | e.handleActivityQuestReward(sess, pkt)（engine.go:779） | activityId:uint32、param:uint32、isProgress:bool |
| 1997 | GetCollectItemIdsReq | 客户端→服务端 | e.handleGetCollectItemIds(sess, pkt)（engine.go:781） | — |
| 1999 | ClapReq | 客户端→服务端 | e.handleClap(sess, pkt)（engine.go:783） | isCancel:bool、position:message、forward:message、movementId:uint32 |
| 2003 | ThrowDiceReq | 客户端→服务端 | e.handleThrowDice(sess, pkt)（engine.go:785） | diceId:uint32、position:message、pips:uint32 |
| 2013 | PrivateChatMsgRecordReq | 客户端→服务端 | e.handlePrivateChatMsgRecord(sess, pkt)（engine.go:787） | targetPlayerId:uint32 |
| 2111 | AbyssInfoReq | 客户端→服务端 | e.handleAbyssInfo(sess, pkt)（engine.go:789） | — |
| 2113 | AbyssQuestRewardReq | 客户端→服务端 | e.handleAbyssQuestReward(sess, pkt)（engine.go:791） | seasonId:uint32、conditionId:uint32 |
| 2115 | AbyssTeamUpdateReq | 客户端→服务端 | e.handleAbyssTeamUpdate(sess, pkt)（engine.go:793） | abyssTeam:message、dungeonId:uint32、teamIndex:uint32、bonus_type:enum |
| 2117 | AbyssTeamSwitchReq | 客户端→服务端 | e.handleAbyssTeamSwitch(sess, pkt)（engine.go:795） | bonus_type:enum |
| 2119 | AbyssFriendRankReq | 客户端→服务端 | e.handleAbyssFriendRank(sess, pkt)（engine.go:797） | seasonId:uint32 |
| 2121 | ActivityGiftRewardReq | 客户端→服务端 | e.handleActivityGiftReward(sess, pkt)（engine.go:799） | activityId:uint32、achieveId:uint32 |
| 2133 | GetActivityBattlePassLevelRewardReq | 客户端→服务端 | e.handleBattlePassLevelReward(sess, pkt)（engine.go:801） | activityBattlePassId:uint32、level:uint32、isGetFreeReward:bool |
| 2135 | GetActivityBattlePassQuestRewardReq | 客户端→服务端 | e.handleBattlePassQuestReward(sess, pkt)（engine.go:803） | activityBattlePassId:uint32、achieveId:uint32 |
| 2170 | ReportReq | 客户端→服务端 | e.handleReport(sess, pkt)（engine.go:805） | report_status:enum、chat_channel:enum、reported_player_id:uint32、reported_role_name:string、reported_role_level:int32、reason:string、chat_content:string、code:int64 |
| 2201 | ClientLogAuthReq | 客户端→服务端 | e.handleClientLogAuth(sess, pkt)（engine.go:807） | player_id:uint32、log_server_token:string、device_id:string、os:string、os_version:string、app_version:string、network_type:string、game_launch_time（当前处理器未读取，单位待确认）、device_model:string |
| 2205 | GardenLikeRecordReq | 客户端→服务端 | e.handleGardenLikeRecord(sess, pkt)（engine.go:809） | — |
| 2207 | OptionalUpPoolItemReq | 客户端→服务端 | e.handleOptionalUpPoolItem(sess, pkt)（engine.go:811） | gacha_id:uint32、poo_id:uint32、item_id:uint32 |
| 2213 | CharacterReviveReq | 客户端→服务端 | e.handleCharacterRevive(sess, pkt)（engine.go:813） | character_id:uint32 |
| 2301 | GenericGameAReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2302)（engine.go:815） | generic_msg_id:uint32、params:message[]、param_map:message |
| 2303 | GenericGameBReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2304)（engine.go:817） | generic_msg_id:uint32、params:message[]、param_map:message |
| 2305 | GenericSceneAReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2306)（engine.go:819） | generic_msg_id:uint32、params:message[]、param_map:message |
| 2307 | GenericSceneBReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2308)（engine.go:821） | generic_msg_id:uint32、params:message[]、param_map:message |
| 2313 | ChangeIsHideBirthdayReq | 客户端→服务端 | e.handleChangeIsHideBirthday(sess, pkt)（engine.go:823） | — |
| 2315 | TransmitSceneReq | 客户端→服务端 | e.handleTransmitScene(sess, pkt)（engine.go:825） | friend_id:uint32 |
| 2317 | ChangeHideTypeReq | 客户端→服务端 | e.handleChangeHideType(sess, pkt)（engine.go:827） | hide_type:enum |
| 2507 | HandingFurnitureReq | 客户端→服务端 | e.handleHandingFurniture(sess, pkt)（engine.go:829） | itemId:uint32 |
| 2509 | TakeOutHandingFurnitureReq | 客户端→服务端 | e.handleTakeOutHandingFurniture(sess, pkt)（engine.go:831） | furnitureId:int64 |
| 2511 | SceneTransmitReq | 客户端→服务端 | e.handleSceneTransmit(sess, pkt)（engine.go:833） | player_id:uint32 |
| 2571 | GetExpressAddressReq | 客户端→服务端 | e.handleGetExpressAddress(sess, pkt)（engine.go:835） | — |
| 2573 | UploadExpressAddressReq | 客户端→服务端 | e.handleUploadExpressAddress(sess, pkt)（engine.go:837） | name:string、phone:string、address:string、items:message[] |
| 2575 | CollectMoonReq | 客户端→服务端 | e.handleCollectMoon(sess, pkt)（engine.go:839） | moonId:uint32 |
| 2577 | GetCollectMoonInfoReq | 客户端→服务端 | e.handleGetCollectMoonInfo(sess, pkt)（engine.go:841） | sceneId:uint32 |
| 2585 | BlessTreeReq | 客户端→服务端 | e.handleBlessTree(sess, pkt)（engine.go:843） | defId:uint32 |
| 2587 | BlessTreeUnlockReq | 客户端→服务端 | e.handleBlessTreeUnlock(sess, pkt)（engine.go:845） | defId:uint32、treeId:uint32 |
| 2602 | DailyTaskExchangeReq | 客户端→服务端 | e.handleDailyTaskExchange(sess, pkt)（engine.go:847） | exchange_all:bool |
| 2611 | GardenFurnitureRemoveAllReq | 客户端→服务端 | e.handleGardenFurnitureRemoveAll(sess, pkt)（engine.go:849） | — |
| 2615 | GardenFurnitureSaveReq | 客户端→服务端 | e.handleGardenFurnitureSave(sess, pkt)（engine.go:851） | scheme_id:uint32 |
| 2617 | GardenFurnitureApplySchemeReq | 客户端→服务端 | e.handleGardenFurnitureApplyScheme(sess, pkt)（engine.go:853） | scheme_id:uint32 |
| 2619 | GardenSchemeFurnitureListReq | 客户端→服务端 | e.handleGardenSchemeFurnitureList(sess, pkt)（engine.go:855） | scheme_id:uint32 |
| 2621 | GardenFurnitureSchemeSetNameReq | 客户端→服务端 | e.handleGardenFurnitureSchemeSetName(sess, pkt)（engine.go:857） | scheme_id:uint32、name:string |
| 2623 | GardenFurnitureSchemeReq | 客户端→服务端 | e.handleGardenFurnitureScheme(sess, pkt)（engine.go:859） | — |
| 2625 | GardenPlaceCharacterReq | 客户端→服务端 | e.handleGardenPlaceCharacter(sess, pkt)（engine.go:861） | character_id:uint32、furniture_id:int64、seat_id:int32、is_remove:bool |
| 2635 | ActivityTurntableDrawReq | 客户端→服务端 | e.handleActivityTurntableDraw(sess, pkt)（engine.go:863） | activity_id:uint32、draw_times:uint32 |
| 2637 | ActivityTurntableRecordReq | 客户端→服务端 | e.handleActivityTurntableRecord(sess, pkt)（engine.go:865） | activity_id:uint32、page:uint32 |
| 2631 | UpdatePlayerAppearanceReq | 客户端→服务端 | e.handleUpdatePlayerAppearance(sess, pkt)（engine.go:867） | appearance:message |
| 2651 | UseItemFriendIntimacyReq | 客户端→服务端 | e.handleUseItemFriendIntimacy(sess, pkt)（engine.go:869） | item_id:uint32、friend_id:uint32 |
| 2661 | AbyssAllServerRankReq | 客户端→服务端 | e.handleAbyssAllServerRank(sess, pkt)（engine.go:871） | seasonId:uint32、bonus_type:enum |
| 2671 | ChangeMusicalItemReq | 客户端→服务端 | e.handleChangeMusicalItem(sess, pkt)（engine.go:873） | source:enum、musical_item_instance_id:int64 |
| 2673 | PlayMusicNoteReq | 客户端→服务端 | e.handlePlayMusicNote(sess, pkt)（engine.go:875） | music_note_id:uint32、join_player_id:uint32 |
| 2681 | WishListOperateReq | 客户端→服务端 | e.handleWishListOperate(sess, pkt)（engine.go:877） | operateType:enum、shopId:uint32、gridId:uint32 |
| 2683 | WishListByShopIdReq | 客户端→服务端 | e.handleWishListByShopID(sess, pkt)（engine.go:879） | shopId:uint32、gridId:uint32 |
| 2685 | WishListByFriendIdReq | 客户端→服务端 | e.handleWishListByFriendID(sess, pkt)（engine.go:881） | playerId:uint32 |
| 2689 | WishListBuyReq | 客户端→服务端 | e.handleWishListBuy(sess, pkt)（engine.go:883） | playerId:uint32、info:message |
| 2695 | SPOperateReq | 客户端→服务端 | e.handleSPOperate(sess, pkt)（engine.go:885） | operateType:enum、password:string、old_password:string |
| 2701 | BossRushInfoReq | 客户端→服务端 | e.handleBossRushInfo(sess, pkt)（engine.go:887） | season_id:uint32 |
| 2703 | BossRushStartChallengeReq | 客户端→服务端 | e.handleBossRushStartChallenge(sess, pkt)（engine.go:889） | season_id:uint32、stage_index:int32 |
| 2705 | BossRushEnterStageReq | 客户端→服务端 | e.handleBossRushEnterStage(sess, pkt)（engine.go:891） | season_id:uint32、characters:uint32[] |
| 2707 | BossRushStartBattleReq | 客户端→服务端 | e.handleBossRushStartBattle(sess, pkt)（engine.go:893） | season_id:uint32 |
| 2709 | BossRushLeaveStageReq | 客户端→服务端 | e.handleBossRushLeaveStage(sess, pkt)（engine.go:895） | season_id:uint32、total_damage_hp:uint64、win:bool、battle_info:message |
| 2711 | BossRushFriendRankReq | 客户端→服务端 | e.handleBossRushFriendRank(sess, pkt)（engine.go:897） | season_id:uint32 |
| 2713 | BossRushFriendDetailReq | 客户端→服务端 | e.handleBossRushFriendDetail(sess, pkt)（engine.go:899） | player_id:uint32 |
| 2715 | BossRushTerminateChallengeReq | 客户端→服务端 | e.handleBossRushTerminateChallenge(sess, pkt)（engine.go:901） | season_id:uint32 |
| 2717 | BossRushQuestRewardReq | 客户端→服务端 | e.handleBossRushQuestReward(sess, pkt)（engine.go:903） | season_id:uint32、achieve_id:uint32 |
| 2731 | RestaurantGameInfoReq | 客户端→服务端 | e.handleRestaurantGameInfo(sess, pkt)（engine.go:905） | activity_id:uint32 |
| 2733 | RestaurantGameOperateReq | 客户端→服务端 | e.handleRestaurantGameOperate(sess, pkt)（engine.go:907） | activity_id:uint32、type:enum、buy_pool_id:uint32、grid:uint32[] |
| 2735 | RestaurantGameEatReq | 客户端→服务端 | e.handleRestaurantGameEat(sess, pkt)（engine.go:909） | customer_index:uint32、grid:uint32、activity_id:uint32 |
| 2739 | RestaurantGameQuestRewardReq | 客户端→服务端 | e.handleRestaurantGameQuestReward(sess, pkt)（engine.go:911） | quest_id:uint32、activity_id:uint32 |
| 2747 | SetRoomDecorReq | 客户端→服务端 | e.handleSetRoomDecor(sess, pkt)（engine.go:913） | decor_list:message[] |
| 2765 | SceneSitVehicleReq | 客户端→服务端 | e.worldInteract.HandleSitVehicle(e, sess, pkt)（engine.go:915） | chairId:uint32、seatId:int32、isSit:bool |
| 2252 | ActivityInviteRewardClaimReq | 客户端→服务端 | e.handleActivityInviteRewardClaim(sess, pkt)（engine.go:917） | activity_id:uint32、condition_id:uint32 |
| 2254 | InviteCodeUseReq | 客户端→服务端 | e.handleInviteCodeUse(sess, pkt)（engine.go:919） | code:string |
| 2263 | AccountNameBindingCancelReq | 客户端→服务端 | e.handleAccountNameBindingCancel(sess, pkt)（engine.go:921） | — |
| 4501 | ActivitySandbagRewardReq | 客户端→服务端 | e.handleActivitySandbagReward(sess, pkt)（engine.go:923） | activity_id:uint32、reward_type:enum、seq_list:uint32[] |
| 4503 | ActivitySandbagHitReq | 客户端→服务端 | e.handleActivitySandbagHit(sess, pkt)（engine.go:925） | activity_id:uint32、npc_id:uint32、hit_count:uint32 |
| 4511 | ActivityRecallRewardClaimReq | 客户端→服务端 | e.handleActivityRecallRewardClaim(sess, pkt)（engine.go:927） | activity_id:uint32、condition_id:uint32 |
| 4515 | ActivityUploadWishTxtReq | 客户端→服务端 | e.handleActivityUploadWishTxt(sess, pkt)（engine.go:929） | txt:string、activity_id:uint32 |
| 4519 | ActivityKoiUseItemReq | 客户端→服务端 | e.handleActivityKoiUseItem(sess, pkt)（engine.go:931） | num:uint32、activity_id:uint32 |
| 4521 | TreasureDigReq | 客户端→服务端 | e.handleTreasureDig(sess, pkt)（engine.go:933） | treasure_id:uint32 |
| 4523 | TreasureIllustrationInfoReq | 客户端→服务端 | e.handleTreasureIllustrationInfo(sess, pkt)（engine.go:935） | — |
| 4525 | TreasureIllustrationRewardReq | 客户端→服务端 | e.handleTreasureIllustrationReward(sess, pkt)（engine.go:937） | archaeology_type:enum、id:uint32 |
| 4527 | GetTreasureAchieveRewardReq | 客户端→服务端 | e.handleGetTreasureAchieveReward(sess, pkt)（engine.go:939） | achieve_id:uint32、archaeology_type:enum |
| 4531 | PetCaptureReq | 客户端→服务端 | e.handlePetCapture(sess, pkt)（engine.go:941） | monster_id:uint32、hp:uint32、max_hp:uint32、catcher_id:uint32、catch_area_id:uint32 |
| 4533 | PetRenameReq | 客户端→服务端 | e.handlePetRename(sess, pkt)（engine.go:943） | pet_instance_id:uint32、name:string |
| 4535 | PetDecomposeReq | 客户端→服务端 | e.handlePetDecompose(sess, pkt)（engine.go:945） | pet_instance_ids:uint32[] |
| 4539 | GetPetReq | 客户端→服务端 | e.handleGetPet(sess, pkt)（engine.go:947） | startIndex:uint32、endIndex:uint32 |
| 4541 | ChangePetReq | 客户端→服务端 | e.handleChangePet(sess, pkt)（engine.go:949） | pet_instance_id:uint32 |
| 4543 | ChooseGachaReq | 客户端→服务端 | e.handleChooseGacha(sess, pkt)（engine.go:951） | choose_gacha_pool:uint32、gacha_id:uint32 |
| 2101 | CreatePayOrderReq | 客户端→服务端 | HandleCreatePayOrder(e, sess, pkt)（engine.go:953） | shopId:uint32、gridId:uint32、productName:string、productDescription:string、blibliPCSignParam:string、toPlayerId:uint32、poolId:uint32 |
| 2131 | ActivityBattlePassBuyExpReq | 客户端→服务端 | HandleBattlePassBuyExp(e, sess, pkt)（engine.go:955） | activityBattlePassId:uint32 |
| 2151 | UseRedemptionCodeReq | 客户端→服务端 | HandleUseRedemptionCode(e, sess, pkt)（engine.go:957） | code:string |
| 2209 | ActionStudyReq | 客户端→服务端 | e.worldInteract.HandleActionStudy(e, sess, pkt)（engine.go:959） | playerId:uint32、actionId:uint32 |
| 2309 | MonthCardRewardReq | 客户端→服务端 | HandleMonthCardReward(e, sess, pkt)（engine.go:961） | — |
| 2406 | MPTeamCreateReq | 客户端→服务端 | e.mp.HandleTeamCreate(e, sess, pkt)（engine.go:963） | team_name:string、mode_id:uint32、sub_mode_id:uint32、character_id:uint32 |
| 2412 | MPSwapCharacterReq | 客户端→服务端 | e.mp.HandleSwapCharacter(e, sess, pkt)（engine.go:965） | character_id:uint32 |
| 2414 | MPBeaconActionReq | 客户端→服务端 | e.mp.HandleBeaconAction(e, sess, pkt)（engine.go:967） | action:enum、position:message、rotation:message |
| 2419 | MPTeamGameModeChangeReq | 客户端→服务端 | e.mp.HandleGameModeChange(e, sess, pkt)（engine.go:969） | mode_id:uint32、sub_mode_id:uint32 |
| 2422 | MPTeamInfoReq | 客户端→服务端 | e.mp.HandleTeamInfo(e, sess, pkt)（engine.go:971） | team_id:uint32 |
| 2431 | MPGameStartReq | 客户端→服务端 | e.mp.HandleGameStart(e, sess, pkt)（engine.go:973） | — |
| 2441 | MPTeamRenameReq | 客户端→服务端 | e.mp.HandleTeamRename(e, sess, pkt)（engine.go:975） | new_name:string |
| 2443 | MPTeamInviteReq | 客户端→服务端 | e.mp.HandleTeamInvite(e, sess, pkt)（engine.go:977） | target_id:uint32 |
| 2445 | MPTeamJoinReq | 客户端→服务端 | e.mp.HandleTeamJoin(e, sess, pkt)（engine.go:979） | team_id:uint32、character_id:uint32 |
| 2447 | MPTeamQuitReq | 客户端→服务端 | e.mp.HandleTeamQuit(e, sess, pkt)（engine.go:981） | — |
| 2449 | MPTeamKickMemberReq | 客户端→服务端 | e.mp.HandleTeamKick(e, sess, pkt)（engine.go:983） | target_id:uint32 |
| 2451 | MPTeamDismissReq | 客户端→服务端 | e.mp.HandleTeamDismiss(e, sess, pkt)（engine.go:985） | — |
| 2469 | MPBeaconPlayerReadyReq | 客户端→服务端 | e.mp.HandleBeaconReady(e, sess, pkt)（engine.go:987） | team_id:uint32、is_ready:bool |
| 2501 | MPPlayRoomEventReq | 客户端→服务端 | e.mp.HandleRoomEvent(e, sess, pkt)（engine.go:989） | events:message[] |
| 2505 | MPPlayRoomReadyReq | 客户端→服务端 | e.mp.HandleRoomReady(e, sess, pkt)（engine.go:991） | ready:bool |
| 2515 | MPPlayRoomRewardInfoReq | 客户端→服务端 | e.mp.HandleRoomRewardInfo(e, sess, pkt)（engine.go:993） | — |
| 2517 | MPPlayRoomExitReq | 客户端→服务端 | e.mp.HandleRoomExit(e, sess, pkt)（engine.go:995） | — |
| 2521 | UploadFGBytesReq | 客户端→服务端 | e.handleUploadFGBytes(sess, pkt)（engine.go:997） | info:bytes |
| 2531 | BuyGameCoinReq | 客户端→服务端 | e.handleBuyGameCoin(sess, pkt)（engine.go:999） | buy_count:uint32 |
| 2535 | UnfreezePlayerActionReq | 客户端→服务端 | e.handleUnfreezePlayerAction(sess, pkt)（engine.go:1001） | verification_code:uint32 |
| 2551 | UploadPhotoShareReq | 客户端→服务端 | e.photos.HandleUpload(e, sess, pkt)（engine.go:1003） | file:bytes、title:string、tag1:string、tag2:string、camera_param:message、is_activity:bool、tag3:string |
| 2553 | ChangePhotoShareTitleReq | 客户端→服务端 | e.photos.HandleChangeTitle(e, sess, pkt)（engine.go:1005） | code:int64、title:string、tag1:string、tag2:string |
| 2555 | PhotoShareSearchReq | 客户端→服务端 | e.photos.HandleSearch(e, sess, pkt)（engine.go:1007） | search_type:enum、text_type:enum、text:string、startIndex:uint32、endIndex:uint32 |
| 2557 | PhotoShareDetailReq | 客户端→服务端 | e.photos.HandleDetail(e, sess, pkt)（engine.go:1009） | code:int64、search_type:enum |
| 2559 | OperatePhotoShareReq | 客户端→服务端 | e.photos.HandleOperate(e, sess, pkt)（engine.go:1011） | code:int64、operate_type:enum、activity_id:uint32 |
| 2561 | PhotoShareCopyFashionDyeReq | 客户端→服务端 | e.photos.HandleCopyFashionDye(e, sess, pkt)（engine.go:1013） | code:int64、outfit:message、activity_id:uint32 |
| 2563 | PhotoSharePaymentAddUploadGridReq | 客户端→服务端 | e.photos.HandleAddUploadGrid(e, sess, pkt)（engine.go:1015） | — |
| 2581 | EmotionMoonInteractReq | 客户端→服务端 | e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt)（engine.go:1017） | emotionMoonId:uint32 |
| 2743 | PlaceMoonSpotReq | 客户端→服务端 | e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt)（engine.go:1019） | operate:enum、data:message |
| 3001 | InheritCodeUseReq | 客户端→服务端 | HandleInheritCodeUse(e, sess, pkt)（engine.go:1021） | code:string |
| 4513 | RecallCodeUseReq | 客户端→服务端 | HandleRecallCodeUse(e, sess, pkt)（engine.go:1023） | code:string |
| 4600 | GomokuSinglePlayerRewardReq | 客户端→服务端 | e.gomoku.HandleSingleReward(e, sess, pkt)（engine.go:1025） | board:int32[]、is_use_game_coin:bool、self:int32、lastRow:int32、lastCol:int32 |
| 4602 | GomokuOnlinePlayerReadyReq | 客户端→服务端 | e.gomoku.HandleOnlineReady(e, sess, pkt)（engine.go:1027） | id:int64、coin_num:uint32 |
| 4604 | GomokuOnlinePlayerWatchReq | 客户端→服务端 | e.gomoku.HandleOnlineWatch(e, sess, pkt)（engine.go:1029） | id:int64 |
| 4609 | GetGomokuOnlineChessboardReq | 客户端→服务端 | e.gomoku.HandleGetChessboard(e, sess, pkt)（engine.go:1031） | id:int64 |
| 4611 | GomokuOnlinePlayerPlaceStoneReq | 客户端→服务端 | e.gomoku.HandlePlaceStone(e, sess, pkt)（engine.go:1033） | id:int64、row:int32、col:int32 |
| 4614 | GomokuOnlinePlayerLeaveReq | 客户端→服务端 | e.gomoku.HandleLeave(e, sess, pkt)（engine.go:1035） | id:int64 |
| 4617 | GomokuOnlinePlayerStartPlayReq | 客户端→服务端 | e.gomoku.HandleStartPlay(e, sess, pkt)（engine.go:1037） | id:int64 |

### 3.2 登录 burst 完整顺序

| 步骤 | 上行 | 下行 | 处理位置 | 关键字段与单位 |
| --- | --- | --- | --- | --- |
| 1 | 1001 `VerifyLoginTokenReq` | 1002 `VerifyLoginTokenRsp` | `engine.go:1112-1196` | 请求 `login_token`、`sdkUid`、`device_uuid`、`account_type`（请求默认 16666）；回包 `account_type`、`device_uuid`、`is_server_open=true`、`sdkUid`、`user_id`、`time_left=4294967295`（uint32 哨兵，单位待确认） |
| 2 | 1003 `PlayerLoginReq` | 1004 `PlayerLoginRsp` | `engine.go:1257-1329` | 请求 `is_reconnect`、`client_seq_id`、`server_seq_id`、`force_scene_id`；回包 `server_time_ms` 为字符串形式的 Unix 毫秒时间戳（`now.UnixMilli()`，`engine.go:1322`）、`register_time` 为 Unix 秒时间戳（`engine.go:1246`）、`server_time_zone=28800`（数值来自源码，单位待确认）、`region_name`（配置为缺省时用 `example`）、`client_log_server_token` |
| 3 | 1005 `PlayerMainDataReq` | 1006 `PlayerMainDataRsp` | `engine.go:1331-1395` | `create_time` 为 Unix 秒时间戳；`accountType=16666`；`unlockFunctions` 来自 `allUnlockFunctions()`；`sex` 经 `sexEnumName` 转为枚举名；`scene_id` / `channel_id` 来自主档 |
| 4 | — | 1720 `AchieveNotice` | `engine.go:1399`、`progression.go:1556` | 按存量回填成就进度，`e.tables == nil` 时跳过 |
| 5 | — | 1520 `PlayerLevelExpNotice` | `engine.go:1400`、`engine.go:2577-2586` | `level` / `exp` 为主档绝对值；纪念服抬起等级后据此同步 |
| 6 | — | 1352 `PlayerTimeOffsetNotice` | `engine.go:1401`、`engine.go:2687-2696` | `server_real_time` 为 Unix 毫秒时间戳；`player_time_offset` 为秒级偏差，登录时取 0，proto3 零值在报文中省略 |
| 7 | — | 1984 / 1990 / 1994 / 2124 / 2138 / 2634 活动初始化六连包 | `engine.go:1405`、`ext_routes.go:239-250` | `openTime` / `closeTime` 为活动窗毫秒值；`e.tables == nil` 时不发（`activity.go:89-91`） |
| 8 | — | 1400 `PackNotice`（每帧最多 250 件） | `engine.go:1410-1451`、`unlock.go:205-220` | 先下发可静态渲染的背包道具，再追加持久化武器实例；空结果也发一帧空包；`tempPackMaxSize` 空包时为 50 |
| 9 | — | 1706 `ShopInitNotice` | `engine.go:1452`、`shop.go:107-127` | `playerShop` 在表缺失时省略，仍回 `StatusCode_OK` |
| 10 | — | 2601 `DailyTaskUpdateNotice` | `engine.go:1453` | 每日任务初始化快照 |
| 11 | — | 1940 / 2010 / 1580 / 2584 / 1454 / 1400（外观批） | `unlock.go:139-223` | 1940 无论表情列表是否为空都发；2010/1580 仅在对应 ID 非空时发；2584 的 `tress` 按树 ID 字符串索引；`blessTreeTimeLayout="2006-01-02 15:04:05"` 按本地时区解析；外观 1400 每帧 250 件 |
| 12 | — | 1931 `ChangeChatChannelRsp` | `engine.go:1455-1458` | `channel_id` 来自主档 |
| 13 | — | 1016 `SceneDataNotice` | `engine.go:1460`、`engine.go:1632-1657` | 进入频道后构造全量场景快照；`data.tod_time` 为当日秒数（`world_interact.go:998-1001`） |
| 14 | — | 1922（每位有持久姿态的同频道玩家一帧） | `engine.go:1659-1675` | 仅单播给新进玩家，`actionStatus` / `pushType` / `playerId` |
| 15 | — | 1206 `PlayerSceneSyncDataNotice`（同频道已有玩家快照） | `engine.go:1677-1684` | 由 `buildSceneSyncNoticeBytes` 用 `dynamicpb` 直编，不走 JSON |
| 16 | — | 1938 `ChatMsgRecordInitNotice` | `engine.go:1686-1698` | 补发场景频道最近聊天记录，最多 50 条（`engine.go:2160-2166`） |
| 17 | — | 1208 `ServerSceneSyncDataNotice`（ENTER，仅其他玩家） | `engine.go:1700-1705` | `action_type=SceneActionType_ENTER`，携带 `player` 快照 |
| 18 | 1007 `PlayerPingReq` | 1008 `PlayerPingRsp` | `engine.go:1708-1719` | `client_time_ms` 与 `server_time_ms` 均为毫秒时间戳；请求字段描述符为 `int64`，`protojson` 解码到 JSON 后以字符串承载，处理器也按字符串读取 |

帧数说明：1005 之后的下行帧数不固定，活动快照、祈愿树、聊天历史与同频道人数都会改变帧数；`engine_test.go` 用“收齐必需编号”判定而不是固定帧数（`engine_test.go:151-178`），场景快照用例把读取窗口放宽到 40 帧（`engine_test.go:611-614`）。

### 3.3 其他关键状态码回退

| 触发条件 | 下行与状态码 | 位置 |
| --- | --- | --- |
| 未认证会话（`pid==0`）发送 1001/2201 以外的消息 | 相邻 `Rsp` + `StatusCode_ACCOUNT_UNAUTH`；若无法安全构造则静默 | `engine.go:387-393`、`engine.go:1066-1094` |
| 1001 令牌无效 | 1002 + `StatusCode_INVALID_TOKEN`，随后 `sess.Close()` | `engine.go:1122-1134` |
| 1001 会话已绑定其他账号 | 1002 + `StatusCode_FAIL` | `engine.go:1140-1145` |
| 1201 跟随目标离线 | 1202 + `StatusCode_CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL`，回显 `target_player_id` | `engine.go:1800-1809` |
| 1201 目标在线但非队友/好友 | 1202 + `StatusCode_BAD_REQ` | `engine.go:1813-1822` |
| 2201 令牌不匹配或未认证 | 2202 + `StatusCode_INVALID_TOKEN` | `engine.go:2409-2420` |
| 2587 主表或节点配置缺失 | 2588 + `StatusCode_BAD_REQ`，不做硬编码奖励兜底 | `world_dungeon.go:2705-2716` |
| 未路由的真实 `Req`，相邻 `Rsp` 含 `status` 枚举 | 相邻 `Rsp` + `StatusCode_OK`；`Notice` 或未分配编号不兜底 | `engine.go:1039-1050`、`protocol/registry.go:340-352` |

## 4. 配置表依赖

`e.tables` 由 `SetTables` 注入（`engine.go:260-264`）；`LoadSheet(excel, sheet)` 返回以行字段 `ID`（int32）为键的映射（`gamedata.go:676-681`、`gamedata.go:743-754`），`sheetIDs` 取这些键并升序排序（`gamedata.go:1567-1581`）。下表只列 `engine.go` 与 `unlock.go` 直接读取的表，间接依赖单列。

| 表（Excel.子表） | 主键 / 索引键 | 本模块用途 | 缺失时回退 | 位置 |
| --- | --- | --- | --- | --- |
| `PlayerUnlock.PlayerUnlock` | 行 `ID` | 1006 `unlockFunctions` 全功能解锁 | 回退 19 个硬编码 ID：13 个 `100000xxx` 加 `101000000..101000005`；1006 仍为 `StatusCode_OK` | `engine.go:1373`、`unlock.go:35-56`、`gamedata.go:1598` |
| `Expression.Expression` | 行 `ID` | 1940 `expressionId` | 空列表仍发一帧 1940 | `unlock.go:140-150`、`gamedata.go:1599` |
| `Action.ActionInfo` | 行 `ID` | 2010 `actionIdLst` / `studyAction` | ID 列表为空时不发 2010 | `unlock.go:161-167`、`gamedata.go:1600` |
| `Flag.Flag` | 行 `ID` | 1580 `flagIds` | ID 列表为空时不发 1580 | `unlock.go:168-173`、`gamedata.go:1601` |
| `Fashion.FashionInfo`、`Umbrella.Umbrella`、`Pendant.Pendant` | 行 `ID` | 汇总 `CosmeticItemIDs`，在登录 1400 虚拟下发 | 对应子表无行时不追加 | `gamedata.go:1607-1614`、`unlock.go:186` |
| `Item.Item` 中 `BagItemTag ∈ {33,39,42,44}` | 行 `ID` | 追加壁纸/手机壳/头像框/徽章类外观 ID | 无追加 | `gamedata.go:1615-1623` |
| `BlessingTree.BlessingTree` | 行 `ID`；字段 `OpeningTime` / `ClosingTime` / `BlessingTreeInfoID` | 2584 树快照与时间窗判定 | `e.tables` 或 `BlessTrees` 为空时不发 2584/1454；时间串解析失败跳过该树 | `unlock.go:61-69`、`unlock.go:96-134`、`unlock.go:174-184`、`gamedata.go:1630-1649` |
| `BlessingTree.BlessingTreeInfo` | 行 `ID` = `InfoID`；节点键 `BoxID`，来自 `BlessingTreeInfoGroupInfo` | 2587 成本/奖励节点；`RelateBoxID=0` 的节点推导为根节点 | 2588 + `StatusCode_BAD_REQ`，不硬编码奖励 | `gamedata.go:1650-1685`、`unlock.go:74-91`、`world_dungeon.go:2708-2715` |
| `MoonStone.StoneAreaData` | 行 `ID`，按 `SceneID` 建 `BadgeAreas` | 登录 1400 追加徽章区解锁道具 `UnlockItemID` | 无追加；不返回错误状态 | `gamedata.go:2006-2029`、`unlock.go:187-202` |
| `Level.PlayerLevel` | 行 `ID` 最大值 | `maxPlayerLevel()` 上限 | 回退 50 | `engine.go:1198-1203`、`gamedata.go:1786-1792` |
| `Level.WorldLevel` | 行字段 `Level` 最大值（ID 为 1..6，Level 为 0..5） | `maxWorldLevel()` 上限 | 回退 5 | `engine.go:1205-1210`、`gamedata.go:1793-1801` |
| `SceneConfigs`（`ScenesConfigAsset.json`） | 场景或副本 ID；取 `Borns[0]` | 1016 玩家出生点与 1336/1332 副本出生点 | `BornPoint` 按编号精确取行，`SceneSpawnPoint` 允许主城回退；均缺失时回退 `ResolveDefaultSpawn` 的 11 个内置场景，未知场景再回退主城 9999 `(2415,-1,960)` | `engine.go:1830-1837`、`world_dungeon.go:2542-2550`、`scenes.go:189-209`、`scene.go:616-640` |
| `Item.Item`（`ItemTagForID` 判标签） | 道具 `ID` | 过滤 1400 中不能仅凭静态配置渲染的装备类道具 | `e.tables == nil` 时 `itemDetailPushSafe` 返回 false，道具被过滤；不改变状态码 | `engine.go:1420-1425`、`inventory.go:810-825` |

间接依赖（由 `engine.go` 调用的跨文件 helper 读取，不在本文展开）：`Shop*` 表经 `buildShopInitNoticePayload` 影响 1706 的 `playerShop`（`shop.go:107-127`）；活动主表与 `ActivitySign` / `ActivityQuest` / `ActivityRegular` / `ActivityGift` / 战令 / 转盘子表决定 1984/1990/1994/2124/2138/2634 六条通知的内容（`ext_routes.go:76-97`、`ext_routes.go:239-250`）；成就条件表决定 1720 回填范围（`progression.go:1556-1559`）。

回退总结：登录握手路径上的表缺失不会改变 1002/1004/1006 的 `StatusCode_OK`，只体现为字段省略、空列表或硬编码上限；显式拒绝只出现在 2587 配置缺失（`StatusCode_BAD_REQ`）、认证失败与权限/离线分支。

## 5. 关键调用链与状态机

### 5.1 登录握手全链路

```mermaid
flowchart TD
  A["客户端发 1001 VerifyLoginTokenReq"] --> B{"tokens.ResolveByToken 成功?"}
  B -- 否 --> B1["1002 INVALID_TOKEN + Close"]
  B -- 是 --> C{"sess.PlayerInfo 的 pid 非零?"}
  C -- "pid 与令牌账号不同" --> C1["1002 FAIL"]
  C -- "pid 与令牌账号相同" --> C2["1002 OK，重发绑定信息"]
  C -- "pid 为零" --> D{"该账号已有在线会话?"}
  D -- 是 --> E["顶号链路：见 5.2"]
  D -- 否 --> F["BindPlayer + registerOnlineSession"]
  E --> F
  F --> G["clearDedupForSession，带归属校验"]
  G --> H["1002 OK"]
  H --> I["客户端发 1003 PlayerLoginReq"]
  I --> J["loadOrCreateProfile，必要时写主档"]
  J --> K{"is_reconnect?"}
  K -- 是 --> K1{"HasSession 且 seq 非零?"}
  K1 -- 是 --> K2["BumpServerSeq，reconnect_success=true"]
  K1 -- 否 --> K3["Clear 窗口，reconnect_success=false"]
  K -- 否 --> K4["Clear 窗口"]
  K2 --> L["issueClientLogToken + 1004"]
  K3 --> L
  K4 --> L
  L --> M["客户端发 1005 PlayerMainDataReq"]
  M --> N["1006：主档、角色、编队、解锁与家园快照"]
  N --> O["1720 / 1520 / 1352 / 六条活动通知"]
  O --> P["1400 背包（250 件分片）+ 1706 + 2601"]
  P --> Q["1940 / 2010 / 1580 / 2584 / 1454 / 外观 1400"]
  Q --> R["1931 + enterSceneAndBroadcastAt"]
  R --> S["1016 + 1922 + 1206 + 1938 + ENTER 1208"]
```

关键顺序约束：`UpdateLiveState` 必须在 `scenes.Join` 之后调用，否则会话尚未属于目标频道桶，实时状态缓存条目会被丢弃（`engine.go:1625-1631`、`engine.go:1638-1641`）。

### 5.2 顶号（同账号重复登录）

```mermaid
flowchart TD
  A["新会话 1001 解析出 acc.UID"] --> B["getOnlineSession 找到旧会话且不是当前会话"]
  B --> C["markSessionRejected(old, uid)，登记拒收"]
  C --> D["读旧会话位置 oldScene/oldCh"]
  D --> E["给旧会话发 1010，reason=PlayerOfflineReason_ANOTHER_LOGIN"]
  E --> F["cancelMultiActionPartners 解散多人动作并广播 1970"]
  F --> G["worldInteract.ReleasePlayer 释放椅座载具篝火"]
  G --> H["scenes.Leave + 广播 SceneActionType_LEAVE"]
  H --> I["mp.HandlePlayerDisconnect"]
  I --> J["old.FlushAndClose(500ms) 冲刷后关闭"]
  J --> K["unregisterOnlineSession(uid, old)"]
  K --> L["新会话 BindPlayer + registerOnlineSession"]
  L --> M["clearDedupForSession：仅当在线会话就是自己或无人时清窗口"]
```

拒收登记在路由与去重之前生效，旧会话在冲刷窗口内重放的 1009、队伍、领奖请求会被直接丢弃（`engine.go:372-380`）。`registerOnlineSession` 内还有一层 `prev != nil` 的 `kickSession` 兜底（`inventory.go:50-66`）；顶号路径已先 `unregisterOnlineSession`，因此正常路径下该兜底不会重复触发。

### 5.3 断线清理

```mermaid
flowchart TD
  A["OnDisconnect(sess)"] --> B["isSessionRejected 判定是否已顶号/主动下线"]
  B -- 否 --> C["读 Location 并 cancelMultiActionPartners"]
  B -- 是 --> D["跳过位置与交互物清理"]
  C --> E["getOnlineSession 判断当前会话归属"]
  D --> E
  E --> F["unregisterOnlineSession + clearSessionRejected"]
  F --> G["chatMu 删除 chatChannelByS 索引"]
  G --> H{"是当前会话且未拒收?"}
  H -- 是 --> I["worldInteract.ReleasePlayer"]
  H -- 否 --> J["跳过 ReleasePlayer"]
  I --> K{"未拒收?"}
  J --> K
  K -- 是 --> L["scenes.Leave + 广播 LEAVE + mp.HandlePlayerDisconnect"]
  K -- 否 --> M["只记日志，不再广播 LEAVE"]
```

1009 主动下线的顺序不同：先回 1010，再 `markSessionRejected` 并 `Close()`，之后才解散动作、释放交互物、`scenes.Leave`、广播 LEAVE 与 `mp.HandlePlayerDisconnect`，最后带归属校验清去重窗口（`engine.go:1721-1743`）。先关闭连接是为了让清理工作不延迟关闭，客户端读到的是 1010 或连接结束而不是等待。

### 5.4 切频道与传送

1201 `ChangeSceneChannelReq` 的关键链路：解析 `scene_id` / `channel_label` / `channel_id` / `target_player_label` → 目标离线回 1202 专属错误码，权限不足回 `BAD_REQ` → 读取目标频道 → `cancelMultiActionPartners` → `ReleasePlayer(旧频道)` → `scenes.Leave` 并给旧频道其他玩家发 1208 LEAVE → 1202 回包 → 保存主档位置 → `enterSceneAndBroadcastAt` 在 `Join` 成功后写入请求携带的 `pos` / `rot`，再发 1016（`engine.go:1781-1915`）。

### 5.5 登录读档自检与自动纠错

1005 在组装主数据前调用 `repairPlayerDataOnLogin`，处理异常频道号、武器预设脱节、world_ext 残留与旧挑战星级四类历史存档偏差，四个分支都只在确有修改时落盘（`engine.go:1529`、`player_selfheal.go:41`、`player_selfheal.go:180-183`）：

| 自检项 | 触发条件 | 修复动作 | 落盘与日志 |
| --- | --- | --- | --- |
| 非家园场景异常频道号 | `SceneID` 不是 100 / 9999，且 `ChannelID == pid` 或 `ChannelID > 1000` | `ChannelID` 重置为 1 | 仅在确有修改时 `SavePlayer`，打印 `[game] repair login channel ...`（`player_selfheal.go:45-54`） |
| 武器预设与 `wearer_id` 脱节 | 在用预设的 `weapon` 实例不存在，或该实例的 `wearer_id` 不是本角色 | 优先改写本角色穿戴中的武器实例；无穿戴武器时把未被他人引用的空闲实例补成本角色 | 仅在确有修改时保存角色表或装备包，打印 `[game] repair login weapon ...`（`player_selfheal.go:120-173`） |
| world_ext 残留 | 谜题与旗标编号在配置中不存在，或 `gather_weapons` 中武器值为 0 | 删除不存在的谜题与旗标编号及其旗标用时，删除零值采集武器；配置表缺失时只清理零值采集武器 | 仅在确有修改时 `saveWorldExt`，打印 `[game] repair login world_ext ...`（`player_selfheal.go:193-233`、`world_combat_scene.go:43`） |
| 旧挑战星级 | `ChallengeBestTimes` 中有正数毫秒用时，且存档 `challenge_star_version` 低于 `challengeStarMigrationVersion` | 按 `Challenge.Challenge` 的秒级阈值换算毫秒重算星级，只提升不降低，与 Finish 时的取 max 合并一致；配置缺失或用时为零的条目不参与 | 迁移后写回版本号并 `saveWorldExt`，逐条打印 `[game] migrate challenge star ...`，汇总打印 `[game] migrate challenge stars ...`（`combat_world_ext.go:388-422`、`player_selfheal.go:180-183`） |

家园场景 100 与 9999 的频道号即房主 UID，因此跳过频道号自检（`player_selfheal.go:30-32`）。武器自检不新增任何装备实例，被其他角色占用的实例保持原状（`player_selfheal.go:157-165`）。world_ext 自检不删除跨场景但配置合法的进度，1016 组装时才按当前场景过滤，玩家回到原场景仍能看到原进度（`world_interact.go:1599`、`world_combat_scene.go:43`）。旧挑战星级迁移在 `invMu` 内完成读写，版本号达到常量后不再重算（`combat_world_ext.go:392-393`）。

## 6. 并发、锁顺序与不变量

涉及的锁：

| 锁 | 保护对象 | 本模块加解锁位置 |
| --- | --- | --- |
| `sessionsMu` | `onlineByPID` | `engine.go:146-148`、`inventory.go:54-57`、`inventory.go:174-178`、`inventory.go:182-184` |
| `rejectMu` | `rejectedSess` | `engine.go:282-289`、`engine.go:299-302`、`engine.go:309-311` |
| `invMu` | 背包、家园、世界状态、染色、祈愿树快照 | `engine.go:1429-1431`、`unlock.go:100-102`、`unlock.go:130-132` |
| `chatMu` | 聊天频道索引与三份历史 | `engine.go:347-349`、`engine.go:1689-1691`、`engine.go:2135-2151`、`engine.go:2212-2256` |
| `logTokenMu` | `logTokensByPID` | `engine.go:2385-2390`、`engine.go:2403-2405` |
| `metrics.mu` | TPS、包速率与耗时快照 | `engine.go:149-164`、`engine.go:223-230` |
| `seqDedup.mu` | 每玩家去重窗口与 seq 状态 | `lock_seq.go:134-235` |
| `playerLocks`（64 分片） | 玩家维度的跨文件关键区 | `engine.go:1527-1528`、`lock_seq.go:88-103` |
| 子模块自有锁 | `scenes` / `mp` / `gomoku` / `photos` 的内部状态 | 不在这两个文件的职责内 |

锁顺序与持锁规则：

| 规则 | 源码依据 |
| --- | --- |
| 两名玩家成对加锁时按 `pid&63` 分片序号升序获取，释放按逆序；分片相同只加一次 | `lock_seq.go:50-81` |
| `recordFirstLoginFor1006` 在玩家分片锁内读写 `player_login/last_login_date`，存储不可用或读写失败返回 false | `engine.go:1520-1540` |
| `blessTreeNoticeState` 整段在 `invMu` 内读取、补种根节点并按 `changed` 决定是否回写 `world/state_json` | `unlock.go:96-134` |
| 登录构造 1006 只短持有 `invMu` 读取装备包，随后在锁外组装 1400 | `engine.go:1429-1431` |
| 2587 的存在性检查、扣费、节点写入与领奖账本在同一个 `invMu` 临界区，扣费用 `consumeItemLocked` 避免 `ConsumeItem` 二次加 `invMu` | `world_dungeon.go:2718-2727` |
| 扣费在 `gomoku` 锁之外执行，避免持 `gomoku` 锁调用自锁 `invMu` 的 `ConsumeItem` 造成锁序倒置 | `gomoku.go:496-500` |
| `ensureDefaultWeapon` 一类函数由调用方保证不持有 `invMu`，函数内部自锁 | `equipment.go:309-322` |
| 聊天房间分支先写历史并释放 `chatMu`，再持 `sessionsMu.RLock` 收集接收者，循环内才取 `chatMu.RLock` | `engine.go:2223-2247` |
| `clearDedupForSession` 先查 `getOnlineSession`（内部 `sessionsMu.RLock` 结束后返回），再决定是否取 `seqDedup.mu`，两把锁不同时持有 | `engine.go:319-328`、`inventory.go:181-184` |

幂等与去重规则：

| 规则 | 具体行为 | 位置 |
| --- | --- | --- |
| 去重窗口大小 | `SeqDedupWindowSize = 100`，与客户端 `MAX_CLIENT_RESEND_NUM` 上限一致；环形淘汰最旧值 | `lock_seq.go:12-15`、`lock_seq.go:151-160` |
| 跳过去重的消息 | 1001 / 1003 / 1005 / 1007，避免客户端重新登录重置序号后被旧窗口误拦 | `engine.go:423-438` |
| 去重条件 | `pid != 0`、`SeqID > 0`、`seqDedup != nil`；`CheckAndMark` 命中即丢弃，不再执行业务 | `engine.go:431-437`、`lock_seq.go:134-162` |
| 重连判定 | 本进程内有 `HasSession` 记录且 `clientSeq > 0 || serverSeq > 0` 才算 `reconnect_success=true`；否则 `Clear` 窗口并让客户端回退走完整 1005 | `engine.go:1278-1296`、`lock_seq.go:223-235` |
| 全新登录 | `is_reconnect=false` 时同样 `Clear` 窗口 | `engine.go:1293-1295` |
| 顶号后的窗口清理 | 仅当 `onlineByPID[pid]` 就是当前会话或已无在线会话时才 `Clear`，防止冲刷窗口内的旧包误清新会话窗口 | `engine.go:314-328`、`engine.go:1181-1184` |
| 拒收优先 | 拒收检查在去重与路由之前，旧会话重放包不产生任何副作用 | `engine.go:372-380` |
| 1009 并发重放 | 先标记拒收再 `Close` 再清理，避免二次 LEAVE 广播 | `engine.go:1724-1730` |
| 重复 1001 | 会话已绑定同账号时直接回 1002 OK 并返回，不重复顶号；绑定其他账号时回 `FAIL` | `engine.go:1135-1156` |

## 7. 关联测试与验收命令

`engine_test.go` 中的关键测试：

| 测试函数 | 验证内容 | 位置 |
| --- | --- | --- |
| `TestLobbyLoginAndPingFlow` | 1001→1002→1003→1004→1005→1006/1400/1706/1940/1931/1016 的二进制帧收发；1007→1008；创角 1521/1511/1589；1201 切场景并校验 SQLite 落库 | `engine_test.go:32-230` |
| `TestReconnectSeqIdempotencyAndTakeover` | 同一 seq 的 1443 只执行一次；重连回填 `is_reconnect` / `reconnect_success` / 两个 seq；顶号后旧会话收 1010 且在线映射指向新会话 | `engine_test.go:524-593` |
| `TestSceneSnapshotAndEnterBroadcast` | 1016 含 `tod_time` / `sceneGardenData`；主城出生点；ENTER 1208 只发给同频道他人 | `engine_test.go:598-710` |
| `TestFreshReloginClearsSeqDedupWindow` | 非重连重新登录后，从 1 起步的 seq 不再被旧窗口误判 | `engine_test.go:715-741` |
| `TestReconnectWithoutSessionFallsBackToFullLoad` | 空去重器下重连返回 `success=false`，随后 1443 与 1005 正常放行 | `engine_test.go:760-786` |
| `TestReconnectWithActiveSessionSucceeds` | 本进程有真实序号记录时重连返回 `success=true` 并回显 seq | `engine_test.go:791-806` |
| `TestReconnectAfterOfflineFallsBackToFullLoad` | 1009 主动下线后连接结束，新会话重连返回 `success=false` | `engine_test.go:811-857` |
| `TestNonHubSceneKeepsOwnSpawn` | 场景 1 的 1016 出生点保持 `(638,98,4822)`，不被主城覆盖 | `engine_test.go:862-901` |
| `TestUnauthenticated1003Rejected` | 跳过 1001 的 1003 返回 `ACCOUNT_UNAUTH`，且不登记在线玩家 | `engine_test.go:921-932` |
| `TestShopInitNoticeCarriesPlayerShop` | 注入表后 1005 推的 1706 携带 `playerShop` | `engine_test.go:937-952` |
| `TestClientLogAuthRequiresIssuedToken` | 2201 只接受 1004 签发的随机令牌；非法令牌与未认证会话均返回 `StatusCode_INVALID_TOKEN` | `engine_test.go:957-990` |
| `TestChangeSceneChannelAppliesTeleport` | 1201 的 `pos` / `rot` 在切频道后的 1016 中生效 | `engine_test.go:995-1025` |
| `TestRepairPlayerDataOnLoginResetsAbnormalChannel` | 非家园场景的 `channel_id == pid` 或 `> 1000` 回落为 1 并落盘，家园场景 100 / 9999 保留房主频道 | `player_selfheal_test.go:18-59` |
| `TestRepairWorldExtSceneStateKeepsCrossSceneProgress` | 登录自检保留场景 1001 谜题与场景 4 旗标，删除配置不存在的编号与零值采集武器；空表时不按配置删除 | `player_selfheal_test.go:223-290` |
| `TestMigrateChallengeStarsOnLogin` | 登录迁移按毫秒最佳用时提升旧星级，保留偏高值与仅星级条目，配置缺失时不套用三星回退 | `combat_world_ext_test.go:1047` |
| `TestMigrateChallengeStarsOnLoginIdempotent` | 登录入口只迁移一次，版本回退后重算仍取 max 不产生改动 | `combat_world_ext_test.go:1097` |
| `TestMigrateChallengeStarsOnLoginConcurrent` | 多个并发迁移在同一把 `invMu` 下串行完成且最终星级与版本一致 | `combat_world_ext_test.go:1138` |

验收命令（在仓库根目录执行）：

```bash
# 登录后 Burst 与心跳全链路
go test ./internal/game/ -run TestLobbyLoginAndPingFlow -count=1 -v

# 重连去重、顶号与主动下线
go test ./internal/game/ -run 'TestReconnectSeqIdempotencyAndTakeover|TestFreshReloginClearsSeqDedupWindow|TestReconnectWithoutSessionFallsBackToFullLoad|TestReconnectWithActiveSessionSucceeds|TestReconnectAfterOfflineFallsBackToFullLoad' -count=1 -v

# 场景快照、出生点与传送
go test ./internal/game/ -run 'TestSceneSnapshotAndEnterBroadcast|TestNonHubSceneKeepsOwnSpawn|TestChangeSceneChannelAppliesTeleport' -count=1 -v

# 认证、日志令牌与商店初始化
go test ./internal/game/ -run 'TestUnauthenticated1003Rejected|TestClientLogAuthRequiresIssuedToken|TestShopInitNoticeCarriesPlayerShop' -count=1 -v

# 登录读档自检与 world_ext 残留清理
go test ./internal/game/ -run 'TestRepairPlayerDataOnLogin|TestRepairWorldExtSceneState' -count=1 -v

# 本模块全部测试
go test ./internal/game/ -count=1 -v
```

### 待确认

| 项目 | 待确认内容 | 现状 |
| --- | --- | --- |
| 1002 `time_left` | 固定 `uint32(4294967295)` 的单位与客户端解释 | 源码只给数值，无单位注释 |
| 1004 `server_time_zone` | 固定 28800 的单位 | 源码只给数值，无单位注释 |
| 1321 `use_time` | `uint32` 字段的单位 | 描述符只给类型，处理器未读取 |
| 2201 `game_launch_time` | `int64` 字段的单位 | 当前 `handleClientLogAuth` 只读取 `log_server_token` |
| 1005 之后的帧数 | 活动快照、祈愿树、聊天历史使帧数随存档与时间变化 | 测试按“收齐必需编号”判定，不按固定帧数 |

## 8. 引擎生命周期

`NewEngine` 启动 `runSceneSyncLoop` 后台节拍，`Close` 关闭停止通道并等待协程退出（`engine.go:153`、`engine.go:194`）
`Close` 同时取消待下发的钓鱼结果并等待其协程，返回后不再写库、广播 1206 与周期对时
测试通过 `NewTestEngine` 在清理阶段调用 `Close`，避免引擎与后台协程跨用例累积（`testengine_lifecycle_test.go:25`）

## 9. 默认报文日志范围

`OnPacket` 的白名单判定在载荷反序列化与 JSON 格式化之前，未入选报文跳过整个日志分支，不产生解码或格式化开销（`engine.go:424-431`、`keylog.go:1-8`）

默认模式只记录 `keyLogMsgIDs` 中的关键业务请求，共 42 个 MsgID，按七组划分：

| 分组 | MsgID | 判定理由 |
| --- | --- | --- |
| 登录与退出 | 1001、1003、1009 | 标记会话起止，可回溯谁在何时上线或下线 |
| 场景与世界切换 | 1201、1525、1527、2315、2511 | 切换场景、频道与世界等级决定后续行为的上下文 |
| 聊天 | 1930、1933 | 切换聊天频道与发送消息是社交行为的直接证据 |
| 开箱与采集 | 1743、1745、1747、1749、1751、4521 | 从世界获取资源的关键动作，可核对收获来源 |
| 商店与抽卡 | 1445、1447、1677、2101、2531、2635、2689、4543 | 涉及消耗与高价物品获得，便于经济问题排查 |
| 任务与领奖 | 1387、1425、1481、1485、1531、1723、1725、1755、1759、1953、2151、2309、3001、4513 | 记录任务进度变更、死亡事件与奖励领取动作 |
| 好友写操作 | 1729、1731、1733、1735、2651 | 改变好友关系或他人可见状态 |

已评估但排除：1851 `MonsterDeadReq` 在战斗场景属于高频击杀，默认记录会把全局日志锁竞争带回来；1967 `SendActionReq` 属于展示类动作，不作为关键业务事件（`keylog.go:17-19`）

高频只读与周期通道默认不记录：1005 `PlayerMainDataReq`、1007 `PlayerPingReq`、1203 `PlayerSceneRecordReq` 与 2203 客户端日志上报（`keylog.go:19`）

开启 `-debug` 或 `log.debug` 后，包括上述静默报文在内的全部收发报文走全量日志，入站仍带 `body=`，前缀为 `[debug]`，行为与本次改动前一致（`engine.go:429-452`、`netx/session.go:243-259`）

抽样统计中，允许列表内频率最高的三项为 1445、1677 与 1747，占比分别约 0.6%、0.5% 与 0.2%，没有消息号占比超过 5%，因此默认日志不会重新引入由 1203 引发的锁竞争

相关测试：`TestKeyLogMsgIDsAllowList` 表驱动核对命中与未命中，`TestOnPacketDefaultLogScope` 断言 1005/1007/1203/2203 默认无日志且 1745 有日志，`TestOnPacketDebugLogsAll` 断言 debug 全量，`TestOnPacketDecodeOrder` 用损坏载荷验证判定先于解码（`keylog_test.go`）

出站方向由 `internal/netx/outlog.go` 按相同分组收敛，默认只记录非 OK 错误响应与关键业务响应，周期通知与高频同步不打；关键业务响应只输出 `msg` 与 `status`，详见 `docs/internal/netx-and-dispatch/netx_zh-Hans.md` 第 8 节

## 10. 全量日志异步化

标准库日志输出由 `cmd/openfield/main.go` 无条件替换为 `internal/asynclog` 的有界异步队列，所有调用点无需改动，所有日志都走同一队列，文件 IO 不再占用标准库 `log.Logger` 的全局互斥锁（`cmd/openfield/main.go:59-76`、`internal/asynclog/asynclog.go:1-4`）

队列容量为 `ChannelSize = 32768` 条，底层使用 `github.com/phuslu/log` 的 `AsyncWriter`，`DiscardOnFull=false` 使队列满时调用方阻塞等待空位，不丢弃日志（`internal/asynclog/asynclog.go:26-28`、`internal/asynclog/asynclog.go:72-84`）

单条日志上限 1 KiB，超过时从上限向前退到 rune 边界再追加 `...(truncated original_bytes=N)`，其中 `N` 是原始字节数，标记计入 1 KiB 内并用 `utf8.Valid` 断言，落盘长度不超过上限且不切坏中文；`Write` 按原始长度返回字节数以免被标准库视作短写，未超限直接把原切片交给 `AsyncWriter` 复制（`internal/asynclog/asynclog.go:30-32`、`internal/asynclog/asynclog.go:86-96`、`internal/asynclog/asynclog.go:167-183`）

生产环境 `engine.go:443` 已把报文体截断到 240 字符，正常日志远低于 1 KiB，该上限用于约束将来调大截断长度后的内存增长

内存上界为 32768 × (1 KiB 上限 + 约 80 字节结构开销)，理论最坏约 35 MB；按生产实际单条约 350 字节计算约 11 至 12 MB；单条超过 1 KiB 会被截断，因此最坏上界受此约束

底层单次写超过 50ms 时 `slowWrites` 原子计数加一，`slowTotal` 累加耗时，`Pending` 为已入队减去已写完成的条数，`PrintStats` 每 30 秒直接写控制台，输出队列深度、入队数、截断数、慢写次数与累计慢写耗时（`internal/asynclog/asynclog.go:34-44`、`internal/asynclog/asynclog.go:98-135`）

统计行必须绕开队列直写，因为队列满时写入协程也在等待同一队列，若统计走队列会形成自锁并卡住整个写入链路

退出时在 `wg.Wait()` 之后调用无参数的 `Close`，内部按固定 10 秒上限等待队列排空，超时时只记录未写完条数并返回错误，不强制丢弃，也不提供外部取消入口，避免承诺无法兑现的取消语义（`cmd/openfield/main.go:147-154`、`internal/asynclog/asynclog.go:137-151`）

相关测试：`TestTruncateToEntryLimit` 验证落盘长度与标记，`TestTruncateKeepsUTF8Boundary` 验证中文长行截断后 `utf8.Valid` 为真且 `Write` 返回原始长度，`TestConcurrentWritesNoLoss` 验证并发不丢，`TestFullQueueBlocksWithoutLoss` 验证满队列阻塞后全部落盘，`TestSlowWriteCounter` 验证慢写计数增长，并可用 `go test -race ./internal/asynclog/...` 检查并发安全（`internal/asynclog/asynclog_test.go`）
