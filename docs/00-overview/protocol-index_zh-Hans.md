# 协议全量索引

> 覆盖源码：`internal/protocol/registry.go`、`internal/dispatch/server.go`、`internal/game/*.go`、外部 OFPD 容器
> 核对基线：`cfe74e9`
> 最后核对：2026-12-03

## 1. 索引说明



当前基线中 301 个 opcode 在 `engine.go` 的 `switch msgID` 中有 case，644 个被分片文档协议表收录，49 个没有找到路由 case 或发送点

| 列 | 含义 |
| --- | --- |
| MsgID | 协议消息编号，纯数字；按升序排列 |
| 消息名 | 描述集中的消息短名，后缀保留 `Req` / `Rsp` / `Notice` 原文 |
| 方向 | 按消息名后缀与路由位置判定：`Req` 且被 `switch msgID` 分派为「客户端→服务端」，其余为「服务端→客户端」 |
| 处理位置 | 入站写 `handler 调用（engine.go:case 行号）`；下行写发送函数与源码行号；未找到写「无处理器（描述集存在，无 handler）」 |
| 所属模块文档 | 收录该 opcode 的分片文档路径；多篇同时收录时全部列出，未收录写「无分片文档收录」 |

下行消息没有入站 handler 属正常形态：处理位置写构造或发送该消息的函数；仅给出源码位置而文档未写出函数名时写「无处理器（file.go:行号）」；路由与发送点都未找到时写「无处理器（描述集存在，无 handler）」

编号规则：消息名以 `Req` 结尾的共 303 条，这 303 条的相邻编号（MsgID+1）均存在且以 `Rsp` 结尾，请求与响应按相邻编号配对；也存在偶数编号请求（如 1930 `ChangeChatChannelReq` 对应 1931、2406 `MPTeamCreateReq` 对应 2407），以描述集为准。描述集中 `Rsp` 共 303 条、`Notice` 共 127 条

消息命名规则：`Req` 表示客户端发往服务端的请求，`Rsp` 表示服务端对该请求的响应，`Notice` 表示服务端主动推送，三者在消息名中保留原文，不写成「请求 / 响应 / 通知」



## 2. Opcode 区间分布

| 区间 | 大致功能域 | 代表消息 | 覆盖文档 |
| --- | --- | --- | --- |
| 1000-1099 | 玩家（12 条）、角色（8 条） | 1001 VerifyLoginTokenReq；1022 NeedLoginNotice；1054 PlayerEnergyBuyRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（12）、`docs/internal/game/characters-and-equip_zh-Hans.md`（11） |
| 1100-1199 | 邮件（5 条） | 1121 GetMailsReq；1125 OperateMailsReq；1128 ReceiveMailNotice | `docs/internal/game/activity-and-commerce_zh-Hans.md`（5）、`docs/internal/game/engine-and-login_zh-Hans.md`（2） |
| 1200-1299 | 场景（6 条）、档案（4 条） | 1201 ChangeSceneChannelReq；1208 ServerSceneSyncDataNotice；1214 GetArchiveInfoRsp | `docs/internal/game/scene-and-sync_zh-Hans.md`（7）、`docs/internal/game/engine-and-login_zh-Hans.md`（4） |
| 1300-1399 | 副本（18 条）、生活技能（17 条） | 1301 ChallengeFriendRankReq；1353 DungeonSweepReq；1398 FishingRsp | `docs/internal/game/world-dungeon-explore_zh-Hans.md`（32）、`docs/internal/game/engine-and-login_zh-Hans.md`（29） |
| 1400-1499 | 角色（14 条）、装备（10 条） | 1400 PackNotice；1424 PosterIllustrationListRsp；1486 GetCharacterAchievementBadgeAwardRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（23）、`docs/internal/game/characters-and-equip_zh-Hans.md`（17） |
| 1500-1599 | 玩家（5 条）、奖励（2 条） | 1511 ChangeNickNameReq；1527 ChangeWorldLevelReq；1590 TutorialRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（12）、`docs/internal/game/characters-and-equip_zh-Hans.md`（2） |
| 1600-1699 | 外观（17 条）、能力（13 条） | 1600 PlayerUnlockFunctionNotice；1654 OutfitRandomColorRsp；1698 SceneGardenFurnitureRemoveNotice | `docs/internal/game/engine-and-login_zh-Hans.md`（25）、`docs/internal/game/characters-and-equip_zh-Hans.md`（19） |
| 1700-1799 | 好友（15 条）、成就（10 条） | 1701 WeaponInscriptionInlaidReq；1740 FriendRsp；1782 SetFriendExtInfoRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（21）、`docs/internal/game/garden-life-pet_zh-Hans.md`（16） |
| 1800-1899 | Interval（13 条）、探索（12 条） | 1801 SceneSitChairReq；1838 IntervalQuickRsp；1894 SupplyBoxRewardRsp | `docs/internal/game/world-dungeon-explore_zh-Hans.md`（29）、`docs/internal/game/engine-and-login_zh-Hans.md`（21） |
| 1900-1999 | 动作（12 条）、活动（10 条） | 1901 AreaCloseReq；1956 CharacterGatherWeaponUpdateRsp；1999 ClapReq | `docs/internal/game/engine-and-login_zh-Hans.md`（25）、`docs/internal/game/world-interact_zh-Hans.md`（19） |
| 2000-2099 | 骰子（4 条）、聊天（3 条） | 2000 ClapRsp；2010 AchieveActionUnLockNotice；2020 NewQuestionnaireNotice | `docs/internal/game/garden-life-pet_zh-Hans.md`（4）、`docs/internal/game/engine-and-login_zh-Hans.md`（2） |
| 2100-2199 | 活动（12 条）、深渊（11 条） | 2101 CreatePayOrderReq；2124 ActivityGiftDataNotice；2171 ReportRsp | `docs/internal/game/activity-and-commerce_zh-Hans.md`（15）、`docs/internal/game/engine-and-login_zh-Hans.md`（12） |
| 2200-2299 | 邀请（6 条）、日志（4 条） | 2201 ClientLogAuthReq；2213 CharacterReviveReq；2264 AccountNameBindingCancelRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（8）、`docs/internal/game/activity-and-commerce_zh-Hans.md`（6） |
| 2300-2399 | 通用通道（8 条）、场景（6 条） | 2301 GenericGameAReq；2310 MonthCardRewardRsp；2320 GameRefreshNotice | `docs/internal/game/activity-and-commerce_zh-Hans.md`（10）、`docs/internal/game/engine-and-login_zh-Hans.md`（8） |
| 2400-2499 | MP（40 条）、队伍（26 条） | 2406 MPTeamCreateReq；2445 MPTeamJoinReq；2470 MPBeaconPlayerReadyRsp | `docs/internal/game/mp-and-photo_zh-Hans.md`（40）、`docs/internal/game/engine-and-login_zh-Hans.md`（13） |
| 2500-2599 | 分享（14 条）、摄影（14 条） | 2501 MPPlayRoomEventReq；2553 ChangePhotoShareTitleReq；2588 BlessTreeUnlockRsp | `docs/internal/game/mp-and-photo_zh-Hans.md`（25）、`docs/internal/game/engine-and-login_zh-Hans.md`（24） |
| 2600-2699 | 家园（16 条）、家具（13 条） | 2601 DailyTaskUpdateNotice；2635 ActivityTurntableDrawReq；2696 SPOperateRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（20）、`docs/internal/game/garden-life-pet_zh-Hans.md`（19） |
| 2700-2799 | 首领挑战（18 条）、餐厅（9 条） | 2701 BossRushInfoReq；2731 RestaurantGameInfoReq；2766 SceneSitVehicleRsp | `docs/internal/game/world-dungeon-explore_zh-Hans.md`（18）、`docs/internal/game/engine-and-login_zh-Hans.md`（16） |
| 3000-3099 | 活动与商业化、登录与大厅 | 3001 InheritCodeUseReq；3002 InheritCodeUseRsp | `docs/internal/game/activity-and-commerce_zh-Hans.md`（2）、`docs/internal/game/engine-and-login_zh-Hans.md`（1） |
| 4500-4599 | 活动（14 条）、宠物（11 条） | 4500 ActivitySandbagNotice；4523 TreasureIllustrationInfoReq；4544 ChooseGachaRsp | `docs/internal/game/engine-and-login_zh-Hans.md`（16）、`docs/internal/game/activity-and-commerce_zh-Hans.md`（12） |
| 4600-4699 | 五子棋（21 条）、玩家（18 条） | 4600 GomokuSinglePlayerRewardReq；4610 GetGomokuOnlineChessboardRsp；4620 GomokuOnlineSettlementNotice | `docs/internal/game/social-minigame-and-ability_zh-Hans.md`（21）、`docs/internal/game/engine-and-login_zh-Hans.md`（7） |
| 4700-4799 | 描述集存在，分片文档未归入具体模块 | 4700 CollapseFailReq；4701 CollapseFailRsp；4702 CollapseFailNotice | 无分片文档 |



## 3. 全量 Opcode 表



| MsgID | 消息名 | 方向 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- | --- |
| 1001 | VerifyLoginTokenReq | 客户端→服务端 | e.handleVerifyLoginToken(sess, pkt)（engine.go:438） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1002 | VerifyLoginTokenRsp | 服务端→客户端 | handleVerifyLoginToken（internal/game/engine.go:1122） | 无分片文档收录 |
| 1003 | PlayerLoginReq | 客户端→服务端 | e.handlePlayerLogin(sess, pkt)（engine.go:440） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1004 | PlayerLoginRsp | 服务端→客户端 | handlePlayerLogin（internal/game/engine.go:1310） | 无分片文档收录 |
| 1005 | PlayerMainDataReq | 客户端→服务端 | e.handlePlayerMainData(sess, pkt)（engine.go:442） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1006 | PlayerMainDataRsp | 服务端→客户端 | handlePlayerMainData（internal/game/engine.go:1345） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1007 | PlayerPingReq | 客户端→服务端 | e.handlePlayerPing(sess, pkt)（engine.go:444） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1008 | PlayerPingRsp | 服务端→客户端 | e.handlePlayerPing（engine.go:1707） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1009 | PlayerOfflineReq | 客户端→服务端 | e.handlePlayerOffline(sess, pkt)（engine.go:446） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1010 | PlayerOfflineRsp | 服务端→客户端 | kickSession（inventory.go:82-85） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1013 | GmCodeReq | 客户端→服务端 | HandleGmCode(e, sess, pkt)（engine.go:448） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1014 | GmCodeRsp | 服务端→客户端 | HandleGmCode（internal/game/commerce_generic.go:284） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1016 | SceneDataNotice | 服务端→客户端 | e.enterSceneAndBroadcastAt（engine.go:1647） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1022 | NeedLoginNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1035 | CharacterSkillLevelUpReq | 客户端→服务端 | e.handleCharacterSkillLevelUp(sess, pkt)（engine.go:450） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1036 | CharacterSkillLevelUpRsp | 服务端→客户端 | handleCharacterSkillLevelUp（internal/game/characters.go:1036） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1037 | CharacterStarUpReq | 客户端→服务端 | e.handleCharacterStarUp(sess, pkt)（engine.go:452） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1038 | CharacterStarUpRsp | 服务端→客户端 | handleCharacterStarUp（internal/game/characters.go:877） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1039 | CharacterLevelUpReq | 客户端→服务端 | e.handleCharacterLevelUp(sess, pkt)（engine.go:454） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1040 | CharacterLevelUpRsp | 服务端→客户端 | handleCharacterLevelUp（internal/game/characters.go:536） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1041 | CharacterLevelBreakReq | 客户端→服务端 | e.handleCharacterLevelBreak(sess, pkt)（engine.go:456） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1042 | CharacterLevelBreakRsp | 服务端→客户端 | handleCharacterLevelBreak（internal/game/characters.go:719） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1044 | TeamCharExpUpdateNotice | 服务端→客户端 | notifyCharacterLevelExp（internal/game/characters.go:656） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1051 | PlayerEnergyInfoReq | 客户端→服务端 | e.handlePlayerEnergyInfo(sess, pkt)（engine.go:458） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1052 | PlayerEnergyInfoRsp | 服务端→客户端 | handlePlayerEnergyInfo（internal/game/mail_energy.go:653） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1053 | PlayerEnergyBuyReq | 客户端→服务端 | e.handlePlayerEnergyBuy(sess, pkt)（engine.go:460） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1054 | PlayerEnergyBuyRsp | 服务端→客户端 | 无处理器（mail_energy.go:626） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1121 | GetMailsReq | 客户端→服务端 | e.handleGetMails(sess, pkt)（engine.go:462） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1122 | GetMailsRsp | 服务端→客户端 | handleGetMails（internal/game/mail_energy.go:385） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1125 | OperateMailsReq | 客户端→服务端 | e.handleOperateMails(sess, pkt)（engine.go:464） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1126 | OperateMailsRsp | 服务端→客户端 | handleOperateMails（internal/game/mail_energy.go:466） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1128 | ReceiveMailNotice | 服务端→客户端 | sendMailNotice（internal/game/mail_energy.go:180） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1201 | ChangeSceneChannelReq | 客户端→服务端 | e.handleChangeSceneChannel(sess, pkt)（engine.go:466） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1202 | ChangeSceneChannelRsp | 服务端→客户端 | handleChangeSceneChannel（engine.go:1939-2037） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1203 | PlayerSceneRecordReq | 客户端→服务端 | e.handlePlayerSceneRecord(sess, pkt)（engine.go:2254） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1204 | PlayerSceneRecordRsp | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1206 | PlayerSceneSyncDataNotice | 服务端→客户端 | e.buildSceneSyncNoticeBatch（engine.go:2188）/ e.buildSceneSyncNoticeBatchOrdered（engine.go:2199） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1208 | ServerSceneSyncDataNotice | 服务端→客户端 | broadcastScenePlayerUpdate（internal/game/characters.go:1356） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1211 | SetArchiveInfoReq | 客户端→服务端 | e.handleSetArchiveInfo(sess, pkt)（engine.go:470） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1212 | SetArchiveInfoRsp | 服务端→客户端 | handleSetArchiveInfo（internal/game/engine.go:2599） | 无分片文档收录 |
| 1213 | GetArchiveInfoReq | 客户端→服务端 | e.handleGetArchiveInfo(sess, pkt)（engine.go:472） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1214 | GetArchiveInfoRsp | 服务端→客户端 | e.handleGetArchiveInfo（engine.go:2614） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1301 | ChallengeFriendRankReq | 客户端→服务端 | e.handleChallengeFriendRank(sess, pkt)（engine.go:474） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1302 | ChallengeFriendRankRsp | 服务端→客户端 | handleChallengeFriendRank（combat_world_ext.go:453） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1321 | ChallengeStateUpdateReq | 客户端→服务端 | e.handleChallengeStateUpdate(sess, pkt)（engine.go:476） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1322 | ChallengeStateUpdateRsp | 服务端→客户端 | handleChallengeStateUpdate（combat_world_ext.go:467） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1323 | RiddleStateUpdateReq | 客户端→服务端 | e.handleRiddleStateUpdate(sess, pkt)（engine.go:478） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1324 | RiddleStateUpdateRsp | 服务端→客户端 | handleRiddleStateUpdate（combat_world_ext.go:523） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1325 | FlagBattleStateUpdateReq | 客户端→服务端 | e.handleFlagBattleStateUpdate(sess, pkt)（engine.go:480） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1326 | FlagBattleStateUpdateRsp | 服务端→客户端 | handleFlagBattleStateUpdate（combat_world_ext.go:592） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1327 | BattleEncounterStateUpdateReq | 客户端→服务端 | e.handleBattleEncounterStateUpdate(sess, pkt)（engine.go:482） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1328 | BattleEncounterStateUpdateRsp | 服务端→客户端 | handleBattleEncounterStateUpdate（combat_world_ext.go:639） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1329 | BattleEncounterInfoReq | 客户端→服务端 | e.handleBattleEncounterInfo(sess, pkt)（engine.go:484） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1330 | BattleEncounterInfoRsp | 服务端→客户端 | handleBattleEncounterInfo（combat_world_ext.go:659） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1331 | DungeonRepeatEnterReq | 客户端→服务端 | e.handleDungeonRepeatEnter(sess, pkt)（engine.go:486） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1332 | DungeonRepeatEnterRsp | 服务端→客户端 | handleDungeonRepeatEnter（combat_world_ext.go:684） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1333 | DungeonViewReq | 客户端→服务端 | e.handleDungeonView(sess, pkt)（engine.go:488） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1334 | DungeonViewRsp | 服务端→客户端 | handleDungeonView（world_dungeon.go:2397） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1335 | DungeonEnterReq | 客户端→服务端 | e.handleDungeonEnter(sess, pkt)（engine.go:490） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1336 | DungeonEnterRsp | 服务端→客户端 | handleDungeonEnter（world_dungeon.go:2450） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1337 | DungeonExitReq | 客户端→服务端 | e.handleDungeonExit(sess, pkt)（engine.go:492） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1338 | DungeonExitRsp | 服务端→客户端 | handleDungeonExit（world_dungeon.go:2472） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1339 | DungeonFinishReq | 客户端→服务端 | e.handleDungeonFinish(sess, pkt)（engine.go:494） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1340 | DungeonFinishRsp | 服务端→客户端 | handleDungeonFinish（world_dungeon.go:2510） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1341 | CollectCoinReq | 客户端→服务端 | e.handleCollectCoin(sess, pkt)（engine.go:496） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1342 | CollectCoinRsp | 服务端→客户端 | handleCollectCoin（world_dungeon.go:2578） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1343 | DungeonTaskFinishRewardReq | 客户端→服务端 | e.handleDungeonTaskFinishReward(sess, pkt)（engine.go:498） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1344 | DungeonTaskFinishRewardRsp | 服务端→客户端 | handleDungeonTaskFinishReward（combat_world_ext.go:712） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1345 | DungeonStarRewardReq | 客户端→服务端 | e.handleDungeonStarReward(sess, pkt)（engine.go:500） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1346 | DungeonStarRewardRsp | 服务端→客户端 | handleDungeonStarReward（combat_world_ext.go:736） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1347 | DungeonOperateReq | 客户端→服务端 | e.handleDungeonOperate(sess, pkt)（engine.go:502） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1348 | DungeonOperateRsp | 服务端→客户端 | handleDungeonOperate（combat_world_ext.go:775） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1352 | PlayerTimeOffsetNotice | 服务端→客户端 | e.broadcastTimeSync（engine.go:2660） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1353 | DungeonSweepReq | 客户端→服务端 | e.handleDungeonSweep(sess, pkt)（engine.go:504） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1354 | DungeonSweepRsp | 服务端→客户端 | handleDungeonSweep（world_dungeon.go:2548） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1355 | ItemSweepReq | 客户端→服务端 | e.handleItemSweep(sess, pkt)（engine.go:750） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1356 | ItemSweepRsp | 服务端→客户端 | handleItemSweep（inventory.go:886-889） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1365 | GetOneTypeLifePictorialBookCountReq | 客户端→服务端 | e.HandlePictorialBookCount(sess, pkt)（engine.go:506） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1366 | GetOneTypeLifePictorialBookCountRsp | 服务端→客户端 | HandlePictorialBookCount（life_skill.go:1035） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1368 | LifeProficiencyNotice | 服务端→客户端 | pushLifeProficiency（life_skill.go:788） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1369 | GetLifeInfoReq | 客户端→服务端 | e.HandleGetLifeInfo(sess, pkt)（engine.go:508） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1370 | GetLifeInfoRsp | 服务端→客户端 | HandleGetLifeInfo（life_skill.go:1074） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1374 | FishingResultNotice | 服务端→客户端 | finishFishingResult（life_skill.go:1686） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1376 | LifeSkillLevelUpNotice | 服务端→客户端 | HandleLifeSkillLevelUp（life_skill.go:1375） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1378 | LifeAchieveNotice | 服务端→客户端 | pushLifeAchieves（life_skill.go:813） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1379 | CookingFoodReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1380, gamedata.LifeTypeCooking, "food_id")（engine.go:510） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1380 | CookingFoodRsp | 服务端→客户端 | HandleLifeCraft（life_skill.go:1110） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1381 | MakePropReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1382, gamedata.LifeTypeMaking, "make_id")（engine.go:512） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1382 | MakePropRsp | 服务端→客户端 | HandleLifeCraft（life_skill.go:1110） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1383 | HandicraftReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1384, gamedata.LifeTypeHandicraft, "handicraft_id")（engine.go:514） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1384 | HandicraftRsp | 服务端→客户端 | HandleLifeCraft（life_skill.go:1110） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1385 | SewingReq | 客户端→服务端 | e.handleLifeCraftTracked(sess, pkt, 1386, gamedata.LifeTypeSewing, "Sewing_id")（engine.go:516） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1386 | SewingRsp | 服务端→客户端 | HandleLifeCraft（life_skill.go:1110） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1387 | GetLifeAchievementRewardReq | 客户端→服务端 | e.HandleLifeAchievementReward(sess, pkt)（engine.go:518） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1388 | GetLifeAchievementRewardRsp | 服务端→客户端 | HandleLifeAchievementReward（life_skill.go:1162） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1389 | LifeLeveUpReq | 客户端→服务端 | e.HandleLifeLevelUp(sess, pkt)（engine.go:520） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1390 | LifeLeveUpRsp | 服务端→客户端 | HandleLifeLevelUp（life_skill.go:1223-1251） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1391 | GetLifeAchieveReq | 客户端→服务端 | e.HandleGetLifeAchieve(sess, pkt)（engine.go:522） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1392 | GetLifeAchieveRsp | 服务端→客户端 | HandleGetLifeAchieve（life_skill.go:1262） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1393 | LifeSkillLevelUpReq | 客户端→服务端 | e.HandleLifeSkillLevelUp(sess, pkt)（engine.go:524） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1394 | LifeSkillLevelUpRsp | 服务端→客户端 | HandleLifeSkillLevelUp（life_skill.go:1285-1371） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1395 | GetLifeSkillReq | 客户端→服务端 | e.HandleGetLifeSkill(sess, pkt)（engine.go:526） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1396 | GetLifeSkillRsp | 服务端→客户端 | HandleGetLifeSkill（life_skill.go:1404） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1397 | FishingReq | 客户端→服务端 | e.HandleFishing(sess, pkt)（engine.go:528） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1398 | FishingRsp | 服务端→客户端 | sendFishingRsp（life_skill.go:1707） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1400 | PackNotice | 服务端→客户端 | GrantItemsBatch（internal/game/inventory.go:703） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1401 | GetWeaponReq | 客户端→服务端 | e.handleGetWeapon(sess, pkt)（engine.go:530） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1402 | GetWeaponRsp | 服务端→客户端 | handleGetWeapon（internal/game/equipment.go:562） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1403 | GetArmorReq | 客户端→服务端 | e.handleGetArmor(sess, pkt)（engine.go:532） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1404 | GetArmorRsp | 服务端→客户端 | handleGetArmor（internal/game/equipment.go:587） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1405 | GetPosterReq | 客户端→服务端 | e.handleGetPoster(sess, pkt)（engine.go:534） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1406 | GetPosterRsp | 服务端→客户端 | handleGetPoster（internal/game/equipment.go:610） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1407 | TempPackItemDropReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1408)（engine.go:536） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1408 | TempPackItemDropRsp | 服务端→客户端 | handleTempPackSimple（combat_world_ext.go:783） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1409 | TempPackItemStoreReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1410)（engine.go:538） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1410 | TempPackItemStoreRsp | 服务端→客户端 | handleTempPackSimple（combat_world_ext.go:783） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1411 | TempPackSortReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1412)（engine.go:540） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1412 | TempPackSortRsp | 服务端→客户端 | handleTempPackSimple（combat_world_ext.go:783） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1413 | TempPackWearEquipReq | 客户端→服务端 | e.handleTempPackSimple(sess, pkt, 1414)（engine.go:542） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1414 | TempPackWearEquipRsp | 服务端→客户端 | handleTempPackSimple（combat_world_ext.go:783） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1415 | GetAllCharacterEquipReq | 客户端→服务端 | e.handleGetAllCharacterEquip(sess, pkt)（engine.go:544） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1416 | GetAllCharacterEquipRsp | 服务端→客户端 | handleGetAllCharacterEquip（internal/game/equipment.go:633） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1417 | CharacterEquipUpdateReq | 客户端→服务端 | e.handleCharacterEquipUpdate(sess, pkt)（engine.go:546） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1418 | CharacterEquipUpdateRsp | 服务端→客户端 | handleCharacterEquipUpdate（internal/game/equipment.go:1011） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1419 | CharacterEquipPresetSwitchReq | 客户端→服务端 | e.handleCharacterEquipPresetSwitch(sess, pkt)（engine.go:548） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1420 | CharacterEquipPresetSwitchRsp | 服务端→客户端 | handleCharacterEquipPresetSwitch（internal/game/equipment.go:1107） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1421 | PosterStarUpReq | 客户端→服务端 | e.handlePosterStarUp(sess, pkt)（engine.go:550） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1422 | PosterStarUpRsp | 服务端→客户端 | handlePosterStarUp（internal/game/equipment.go:962） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1423 | PosterIllustrationListReq | 客户端→服务端 | e.handlePosterIllustrationList(sess, pkt)（engine.go:552） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1424 | PosterIllustrationListRsp | 服务端→客户端 | handlePosterIllustrationList（progression.go:1816） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1425 | PosterIllustrationRewardReq | 客户端→服务端 | e.handlePosterIllustrationReward(sess, pkt)（engine.go:554） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1426 | PosterIllustrationRewardRsp | 服务端→客户端 | handlePosterIllustrationReward（progression.go:1847） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1427 | LockEquipReq | 客户端→服务端 | e.handleLockEquip(sess, pkt)（engine.go:556） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1428 | LockEquipRsp | 服务端→客户端 | handleLockEquip（internal/game/equipment.go:661） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1442 | PlayerTagUpdateNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1443 | GachaListReq | 客户端→服务端 | e.handleGachaList(sess, pkt)（engine.go:558） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1444 | GachaListRsp | 服务端→客户端 | handleGachaList（gacha.go:248-251） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1445 | GachaReq | 客户端→服务端 | e.handleGacha(sess, pkt)（engine.go:560） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1446 | GachaRsp | 服务端→客户端 | handleGacha（internal/game/gacha.go:441） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1447 | GachaFullPickReq | 客户端→服务端 | e.handleGachaFullPick(sess, pkt)（engine.go:562） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1448 | GachaFullPickRsp | 服务端→客户端 | handleGachaFullPick（gacha.go:598-643） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1449 | GachaRecordReq | 客户端→服务端 | e.handleGachaRecord(sess, pkt)（engine.go:564） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1450 | GachaRecordRsp | 服务端→客户端 | handleGachaRecord（gacha.go:681-687） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1451 | GamePlayRewardReq | 客户端→服务端 | e.handleGamePlayReward(sess, pkt)（engine.go:566） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1452 | GamePlayRewardRsp | 服务端→客户端 | handleGamePlayReward（world_dungeon.go:1201） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1454 | ModuleCloseNotice | 服务端→客户端 | pushUnlockAll（internal/game/unlock.go:180） | 无分片文档收录 |
| 1479 | GetCharacterAchievementListReq | 客户端→服务端 | e.handleGetCharacterAchievementList(sess, pkt)（engine.go:568） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1480 | GetCharacterAchievementListRsp | 服务端→客户端 | handleGetCharacterAchievementList（progression.go:1890） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1481 | GetCharacterAchievementAwardReq | 客户端→服务端 | e.handleGetCharacterAchievementAward(sess, pkt)（engine.go:572） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1482 | GetCharacterAchievementAwardRsp | 服务端→客户端 | handleGetCharacterAchievementAward（progression.go:1951） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1483 | GetCharacterAchievementUnlockPaymentReq | 客户端→服务端 | e.handleGetCharacterAchievementUnlockPayment(sess, pkt)（engine.go:574） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1484 | GetCharacterAchievementUnlockPaymentRsp | 服务端→客户端 | handleGetCharacterAchievementUnlockPayment（progression.go:1990） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1485 | GetCharacterAchievementBadgeAwardReq | 客户端→服务端 | e.handleCharacterAchievementBadgeAward(sess, pkt)（engine.go:570） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1486 | GetCharacterAchievementBadgeAwardRsp | 服务端→客户端 | handleCharacterAchievementBadgeAward（internal/game/ext_routes.go:1335） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1511 | ChangeNickNameReq | 客户端→服务端 | e.handleChangeNickName(sess, pkt)（engine.go:576） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1512 | ChangeNickNameRsp | 服务端→客户端 | handleChangeNickName（internal/game/engine.go:2477） | 无分片文档收录 |
| 1513 | ChangeSignReq | 客户端→服务端 | e.handleChangeSign(sess, pkt)（engine.go:578） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1514 | ChangeSignRsp | 服务端→客户端 | handleChangeSign（internal/game/engine.go:2498） | 无分片文档收录 |
| 1515 | ChangeHeadReq | 客户端→服务端 | e.handleChangeHead(sess, pkt)（engine.go:580） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1516 | ChangeHeadRsp | 服务端→客户端 | handleChangeHead（internal/game/engine.go:2516） | 无分片文档收录 |
| 1517 | ChangePhoneBackgroundReq | 客户端→服务端 | e.handleChangePhoneBackground(sess, pkt)（engine.go:582） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1518 | ChangePhoneBackgroundRsp | 服务端→客户端 | handleChangePhoneBackground（internal/game/profile_ability.go:100） | 无分片文档收录 |
| 1520 | PlayerLevelExpNotice | 服务端→客户端 | notifyPlayerLevelExp（internal/game/engine.go:2574） | 无分片文档收录 |
| 1521 | ChangePlayerSexReq | 客户端→服务端 | e.handleChangePlayerSex(sess, pkt)（engine.go:584） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1522 | ChangePlayerSexRsp | 服务端→客户端 | handleChangePlayerSex（internal/game/engine.go:2531） | 无分片文档收录 |
| 1523 | WorldLevelAchieveListReq | 客户端→服务端 | e.handleWorldLevelAchieveList(sess, pkt)（engine.go:586） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1524 | WorldLevelAchieveListRsp | 服务端→客户端 | handleWorldLevelAchieveList（internal/game/profile_ability.go:183） | 无分片文档收录 |
| 1525 | UnlockWorldLevelReq | 客户端→服务端 | e.handleUnlockWorldLevel(sess, pkt)（engine.go:588） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1526 | UnlockWorldLevelRsp | 服务端→客户端 | handleUnlockWorldLevel（internal/game/profile_ability.go:214） | 无分片文档收录 |
| 1527 | ChangeWorldLevelReq | 客户端→服务端 | e.handleChangeWorldLevel(sess, pkt)（engine.go:590） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1528 | ChangeWorldLevelRsp | 服务端→客户端 | handleChangeWorldLevel（internal/game/profile_ability.go:233） | 无分片文档收录 |
| 1529 | UnlockHeadListReq | 客户端→服务端 | e.handleUnlockHeadList(sess, pkt)（engine.go:592） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1530 | UnlockHeadListRsp | 服务端→客户端 | handleUnlockHeadList（internal/game/characters.go:1386） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1531 | PlayerLevelRewardReq | 客户端→服务端 | e.handlePlayerLevelReward(sess, pkt)（engine.go:594） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1532 | PlayerLevelRewardRsp | 服务端→客户端 | handlePlayerLevelReward（internal/game/profile_ability.go:253） | 无分片文档收录 |
| 1534 | ForbiddenInfoNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1536 | ClientIFIxGMNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1538 | SpeechRecyclingNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1539 | ChangePhoneCaseReq | 客户端→服务端 | e.handleChangePhoneCase(sess, pkt)（engine.go:596） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1540 | ChangePhoneCaseRsp | 服务端→客户端 | handleChangePhoneCase（internal/game/profile_ability.go:115） | 无分片文档收录 |
| 1580 | FlagUnlockAddNotice | 服务端→客户端 | pushUnlockAll（internal/game/unlock.go:169） | 无分片文档收录 |
| 1582 | FlagUnLockRemoveNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1589 | TutorialReq | 客户端→服务端 | e.handleTutorial(sess, pkt)（engine.go:598） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1590 | TutorialRsp | 服务端→客户端 | handleTutorial（internal/game/engine.go:2547） | 无分片文档收录 |
| 1600 | PlayerUnlockFunctionNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1611 | PlayerAbilityListReq | 客户端→服务端 | e.handlePlayerAbilityList(sess, pkt)（engine.go:600） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1612 | PlayerAbilityListRsp | 服务端→客户端 | handlePlayerAbilityList（internal/game/profile_ability.go:299） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1613 | PlayerAbilityLevelUpReq | 客户端→服务端 | e.handlePlayerAbilityLevelUp(sess, pkt)（engine.go:602） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1614 | PlayerAbilityLevelUpRsp | 服务端→客户端 | handlePlayerAbilityLevelUp（internal/game/profile_ability.go:315） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1616 | PlayerAbilityUnlockNotice | 服务端→客户端 | notifyAbilityUnlock（internal/game/profile_ability.go:399） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1621 | PlayerVitalityReq | 客户端→服务端 | e.handlePlayerVitality(sess, pkt)（engine.go:604） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1622 | PlayerVitalityRsp | 服务端→客户端 | handlePlayerVitality（internal/game/mail_energy.go:669） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1623 | PlayerVitalityBuyReq | 客户端→服务端 | e.handlePlayerVitalityBuy(sess, pkt)（engine.go:606） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1624 | PlayerVitalityBuyRsp | 服务端→客户端 | 无处理器（mail_energy.go:616） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1631 | AbilityBadgeListReq | 客户端→服务端 | e.handleAbilityBadgeList(sess, pkt)（engine.go:608） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1632 | AbilityBadgeListRsp | 服务端→客户端 | handleAbilityBadgeList（internal/game/profile_ability.go:416） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1633 | AbilityBadgePageBoxActiveReq | 客户端→服务端 | e.handleAbilityBadgePageBoxActive(sess, pkt)（engine.go:610） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1634 | AbilityBadgePageBoxActiveRsp | 服务端→客户端 | handleAbilityBadgePageBoxActive（internal/game/profile_ability.go:479） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1635 | AbilityBadgePageRewardReq | 客户端→服务端 | e.handleAbilityBadgePageReward(sess, pkt)（engine.go:612） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1636 | AbilityBadgePageRewardRsp | 服务端→客户端 | handleAbilityBadgePageReward（internal/game/profile_ability.go:546） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1637 | AbilityBadgeAchieveRewardReq | 客户端→服务端 | e.handleAbilityBadgeAchieveReward(sess, pkt)（engine.go:614） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1638 | AbilityBadgeAchieveRewardRsp | 服务端→客户端 | handleAbilityBadgeAchieveReward（internal/game/profile_ability.go:573） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1641 | UpdateTeamReq | 客户端→服务端 | e.handleUpdateTeam(sess, pkt)（engine.go:616） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1642 | UpdateTeamRsp | 服务端→客户端 | handleUpdateTeam（internal/game/characters.go:520） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1645 | OutfitDyeUnlockIndexReq | 客户端→服务端 | e.handleOutfitDyeUnlockIndex(sess, pkt)（engine.go:618） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1646 | OutfitDyeUnlockIndexRsp | 服务端→客户端 | handleOutfitDyeUnlockIndex（internal/game/outfit_dye.go:269） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1647 | OutfitDyeReq | 客户端→服务端 | e.handleOutfitDye(sess, pkt)（engine.go:620） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1648 | OutfitDyeRsp | 服务端→客户端 | handleOutfitDye（internal/game/outfit_dye.go:387） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1650 | OutfitPresetUpdateNotice | 服务端→客户端 | notifyOutfitPresetUpdate（internal/game/characters.go:1239） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1651 | OutfitColorantSelectReq | 客户端→服务端 | e.handleOutfitColorantSelect(sess, pkt)（engine.go:622） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1652 | OutfitColorantSelectRsp | 服务端→客户端 | handleOutfitColorantSelect（internal/game/outfit_dye.go:331） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1653 | OutfitRandomColorReq | 客户端→服务端 | e.handleOutfitRandomColor(sess, pkt)（engine.go:624） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1654 | OutfitRandomColorRsp | 服务端→客户端 | handleOutfitRandomColor（internal/game/outfit_dye.go:357） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1655 | OutFitDyeSaveReq | 客户端→服务端 | e.handleOutFitDyeSave(sess, pkt)（engine.go:626） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1656 | OutFitDyeSaveRsp | 服务端→客户端 | handleOutFitDyeSave（internal/game/outfit_dye.go:450） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1657 | OutfitPresetUpdateReq | 客户端→服务端 | e.handleOutfitPresetUpdate(sess, pkt)（engine.go:628） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1658 | OutfitPresetUpdateRsp | 服务端→客户端 | handleOutfitPresetUpdate（internal/game/characters.go:1124） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1659 | OutfitPresetSwitchReq | 客户端→服务端 | e.handleOutfitPresetSwitch(sess, pkt)（engine.go:630） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1660 | OutfitPresetSwitchRsp | 服务端→客户端 | handleOutfitPresetSwitch（internal/game/characters.go:1167） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1661 | OutfitHideSwitchReq | 客户端→服务端 | e.handleOutfitHideSwitch(sess, pkt)（engine.go:632） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1662 | OutfitHideSwitchRsp | 服务端→客户端 | handleOutfitHideSwitch（internal/game/characters.go:1196） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1671 | UpdateCharacterAppearanceReq | 客户端→服务端 | e.handleUpdateCharacterAppearance(sess, pkt)（engine.go:634） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1672 | UpdateCharacterAppearanceRsp | 服务端→客户端 | handleUpdateCharacterAppearance（internal/game/engine.go:2552） | 无分片文档收录 |
| 1674 | CharacterAppearanceUpdateNotice | 服务端→客户端 | handleUpdateCharacterAppearance（internal/game/engine.go:2558） | 无分片文档收录 |
| 1675 | ShopInfoReq | 客户端→服务端 | e.handleShopInfo(sess, pkt)（engine.go:636） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1676 | ShopInfoRsp | 服务端→客户端 | handleShopInfo（shop.go:137-141） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1677 | ShopBuyReq | 客户端→服务端 | e.handleShopBuy(sess, pkt)（engine.go:638） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1678 | ShopBuyRsp | 服务端→客户端 | handleShopBuy（internal/game/shop.go:177） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1680 | ShopRefreshNotice | 服务端→客户端 | handleShopBuy（internal/game/shop.go:251） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1681 | PlaceFurnitureReq | 客户端→服务端 | e.handlePlaceFurniture(sess, pkt)（engine.go:640） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1682 | PlaceFurnitureRsp | 服务端→客户端 | handlePlaceFurniture（garden.go:443） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1683 | TakeOutFurnitureReq | 客户端→服务端 | e.handleTakeOutFurniture(sess, pkt)（engine.go:642） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1684 | TakeOutFurnitureRsp | 服务端→客户端 | handleTakeOutFurniture（garden.go:543） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1685 | GetGardenInfoReq | 客户端→服务端 | e.handleGetGardenInfo(sess, pkt)（engine.go:644） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1686 | GetGardenInfoRsp | 服务端→客户端 | handleGetGardenInfo（garden.go:574） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1687 | SwitchGardenStatusReq | 客户端→服务端 | e.handleSwitchGardenStatus(sess, pkt)（engine.go:646） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1688 | SwitchGardenStatusRsp | 服务端→客户端 | handleSwitchGardenStatus（garden.go:608） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1693 | DoLikesReq | 客户端→服务端 | e.handleDoLikes(sess, pkt)（engine.go:648） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1694 | DoLikesRsp | 服务端→客户端 | handleDoLikes（garden.go:660） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1696 | SceneGardenFurnitureUpdateNotice | 服务端→客户端 | handlePlaceFurniture（garden.go:461-464） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1698 | SceneGardenFurnitureRemoveNotice | 服务端→客户端 | handleTakeOutFurniture（garden.go:558-560） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1701 | WeaponInscriptionInlaidReq | 客户端→服务端 | e.handleWeaponInscriptionInlaid(sess, pkt)（engine.go:650） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1702 | WeaponInscriptionInlaidRsp | 服务端→客户端 | handleWeaponInscriptionInlaid（combat_world_ext.go:846） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1703 | WeaponInscriptionRemoveReq | 客户端→服务端 | e.handleWeaponInscriptionRemove(sess, pkt)（engine.go:652） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1704 | WeaponInscriptionRemoveRsp | 服务端→客户端 | handleWeaponInscriptionRemove（combat_world_ext.go:866） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1706 | ShopInitNotice | 服务端→客户端 | handlePlayerMainData（internal/game/engine.go:1445） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1718 | QuestNotice | 服务端→客户端 | pushLifeLevelTaskConditions（life_skill.go:992） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1720 | AchieveNotice | 服务端→客户端 | pushAchievementNotice（internal/game/progression.go:1495） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1722 | GmNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1723 | AcceptQuestReq | 客户端→服务端 | e.handleAcceptQuest(sess, pkt)（engine.go:654） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1724 | AcceptQuestRsp | 服务端→客户端 | handleAcceptQuest（progression.go:844） | `docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1725 | ClaimQuestRewardReq | 客户端→服务端 | e.handleQuestClaimDispatch(sess, pkt)（engine.go:656） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1726 | ClaimQuestRewardRsp | 服务端→客户端 | handleClaimQuestReward（progression.go:917） | `docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1727 | FriendSearchReq | 客户端→服务端 | e.handleFriendSearch(sess, pkt)（engine.go:658） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1728 | FriendSearchRsp | 服务端→客户端 | handleFriendSearch（life_pet_social.go:554-571） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1729 | FriendAddReq | 客户端→服务端 | e.handleFriendAdd(sess, pkt)（engine.go:660） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1730 | FriendAddRsp | 服务端→客户端 | handleFriendAdd（social_music_ext.go:99-127） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1731 | FriendDelReq | 客户端→服务端 | e.handleFriendDel(sess, pkt)（engine.go:662） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1732 | FriendDelRsp | 服务端→客户端 | handleFriendDel（social_music_ext.go:155） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1733 | FriendBlackReq | 客户端→服务端 | e.handleFriendBlack(sess, pkt)（engine.go:664） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1734 | FriendBlackRsp | 服务端→客户端 | handleFriendBlack（social_music_ext.go:180） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1735 | FriendHandleReq | 客户端→服务端 | e.handleFriendHandle(sess, pkt)（engine.go:666） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1736 | FriendHandleRsp | 服务端→客户端 | handleFriendHandle（social_music_ext.go:204） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1738 | FriendHandleNotice | 服务端→客户端 | handleFriendAdd（social_music_ext.go:129） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1739 | FriendReq | 客户端→服务端 | e.handleFriendList(sess, pkt)（engine.go:668） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1740 | FriendRsp | 服务端→客户端 | handleFriendList（life_pet_social.go:659） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1741 | CollectingReq | 客户端→服务端 | e.handleCollecting(sess, pkt)（engine.go:670） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1742 | CollectingRsp | 服务端→客户端 | handleCollecting（world_dungeon.go:893） | `docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1743 | CollectionRewardReq | 客户端→服务端 | e.handleCollectionReward(sess, pkt)（engine.go:672） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1744 | CollectionRewardRsp | 服务端→客户端 | handleCollectionReward（world_dungeon.go:949） | `docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1745 | TreasureBoxOpenReq | 客户端→服务端 | e.handleTreasureBoxOpen(sess, pkt)（engine.go:674） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1746 | TreasureBoxOpenRsp | 服务端→客户端 | handleTreasureBoxOpen（world_dungeon.go:1053） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1747 | TreasureBoxPickupReq | 客户端→服务端 | e.handleTreasureBoxPickup(sess, pkt)（engine.go:676） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1748 | TreasureBoxPickupRsp | 服务端→客户端 | handleTreasureBoxPickup（world_dungeon.go:1076） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1749 | PickupReq | 客户端→服务端 | e.handlePickup(sess, pkt)（engine.go:678） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1750 | PickupRsp | 服务端→客户端 | handlePickup（world_dungeon.go:1100） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1751 | GatherReq | 客户端→服务端 | e.handleGather(sess, pkt)（engine.go:680） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1752 | GatherRsp | 服务端→客户端 | handleGather（world_dungeon.go:1159） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1754 | GatherSceneLimitRecoveryNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1755 | GetAchieveGroupAwardReq | 客户端→服务端 | e.handleGetAchieveGroupAward(sess, pkt)（engine.go:682） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1756 | GetAchieveGroupAwardRsp | 服务端→客户端 | handleGetAchieveGroupAward（progression.go:1246） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1757 | GetAchieveGroupListReq | 客户端→服务端 | e.handleGetAchieveGroupList(sess, pkt)（engine.go:684） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1758 | GetAchieveGroupListRsp | 服务端→客户端 | handleGetAchieveGroupList（progression.go:1152） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1759 | GetOneAchieveAwardReq | 客户端→服务端 | e.handleGetOneAchieveAward(sess, pkt)（engine.go:686） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1760 | GetOneAchieveAwardRsp | 服务端→客户端 | handleGetOneAchieveAward（progression.go:1279） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1761 | GetAchieveOneGroupReq | 客户端→服务端 | e.handleGetAchieveOneGroup(sess, pkt)（engine.go:688） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1762 | GetAchieveOneGroupRsp | 服务端→客户端 | handleGetAchieveOneGroup（progression.go:1207） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1764 | AchieveFinishNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1781 | SetFriendExtInfoReq | 客户端→服务端 | e.handleSetFriendExtInfo(sess, pkt)（engine.go:690） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1782 | SetFriendExtInfoRsp | 服务端→客户端 | handleSetFriendExtInfo（social_music_ext.go:225） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1801 | SceneSitChairReq | 客户端→服务端 | e.worldInteract.HandleSitChair(e, sess, pkt)（engine.go:692） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1802 | SceneSitChairRsp | 服务端→客户端 | sendChairSeatState（internal/game/world_interact.go:246） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1803 | NpcTalkReq | 客户端→服务端 | e.handleNpcTalk(sess, pkt)（engine.go:694） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1804 | NpcTalkRsp | 服务端→客户端 | handleNpcTalk（progression.go:1024） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1819 | ExploreInitReq | 客户端→服务端 | e.handleExploreInit(sess, pkt)（engine.go:696） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1820 | ExploreInitRsp | 服务端→客户端 | handleExploreInit（world_dungeon.go:1276） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1821 | ExploreReq | 客户端→服务端 | e.handleExploreStart(sess, pkt)（engine.go:698） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1822 | ExploreRsp | 服务端→客户端 | handleExploreStart（world_dungeon.go:1313） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1823 | ExploreQuickFinishReq | 客户端→服务端 | e.handleExploreQuickFinish(sess, pkt)（engine.go:700） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1824 | ExploreQuickFinishRsp | 服务端→客户端 | handleExploreQuickFinish（world_dungeon.go:1356） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1825 | ExploreRewardReq | 客户端→服务端 | e.handleExploreReward(sess, pkt)（engine.go:702） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1826 | ExploreRewardRsp | 服务端→客户端 | handleExploreReward（world_dungeon.go:1447） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1827 | ExploreCancelReq | 客户端→服务端 | e.handleExploreCancel(sess, pkt)（engine.go:704） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1828 | ExploreCancelRsp | 服务端→客户端 | handleExploreCancel（world_dungeon.go:1470） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1829 | ExploreCollectRewardReq | 客户端→服务端 | e.handleExploreCollectReward(sess, pkt)（engine.go:706） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1830 | ExploreCollectRewardRsp | 服务端→客户端 | handleExploreCollectReward（world_dungeon.go:1525） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1832 | IntervalChangeNotice | 服务端→客户端 | pushIntervalNotice（world_dungeon.go:1772-1797） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1833 | IntervalStartReq | 客户端→服务端 | e.handleIntervalStart(sess, pkt)（engine.go:708） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1834 | IntervalStartRsp | 服务端→客户端 | handleIntervalStart（world_dungeon.go:1887） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1835 | IntervalJoinReq | 客户端→服务端 | e.handleIntervalJoin(sess, pkt)（engine.go:710） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1836 | IntervalJoinRsp | 服务端→客户端 | handleIntervalJoin（world_dungeon.go:2081） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1837 | IntervalQuickReq | 客户端→服务端 | e.handleIntervalQuick(sess, pkt)（engine.go:712） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1838 | IntervalQuickRsp | 服务端→客户端 | handleIntervalQuick（world_dungeon.go:1969） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1839 | IntervalRewardReq | 客户端→服务端 | e.handleIntervalReward(sess, pkt)（engine.go:714） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1840 | IntervalRewardRsp | 服务端→客户端 | handleIntervalReward（world_dungeon.go:2203） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1841 | FriendIntervalInitReq | 客户端→服务端 | e.handleFriendIntervalInit(sess, pkt)（engine.go:716） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1842 | FriendIntervalInitRsp | 服务端→客户端 | handleFriendIntervalInit（world_dungeon.go:2246） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1843 | SelfIntervalInitReq | 客户端→服务端 | e.handleSelfIntervalInit(sess, pkt)（engine.go:718） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1844 | SelfIntervalInitRsp | 服务端→客户端 | handleSelfIntervalInit（world_dungeon.go:2290） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1851 | MonsterDeadReq | 客户端→服务端 | e.handleMonsterDead(sess, pkt)（engine.go:720） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1852 | MonsterDeadRsp | 服务端→客户端 | handleMonsterDead（world_dungeon.go:1213） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1861 | ManualListReq | 客户端→服务端 | e.handleManualList(sess, pkt)（engine.go:722） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1862 | ManualListRsp | 服务端→客户端 | handleManualList（progression.go:1662） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1863 | ManualFlagUnlockReq | 客户端→服务端 | e.handleManualFlagUnlock(sess, pkt)（engine.go:724） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1864 | ManualFlagUnlockRsp | 服务端→客户端 | handleManualFlagUnlock（progression.go:1694） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1865 | ManualFlagRewardReq | 客户端→服务端 | e.handleManualFlagReward(sess, pkt)（engine.go:726） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1866 | ManualFlagRewardRsp | 服务端→客户端 | handleManualFlagReward（progression.go:1734） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1871 | SceneProcessListReq | 客户端→服务端 | e.handleSceneProcessList(sess, pkt)（engine.go:728） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1872 | SceneProcessListRsp | 服务端→客户端 | e.handleSceneProcessList（world_dungeon.go:1252） | `docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1880 | PlayerBuffNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1891 | SupplyBoxInfoReq | 客户端→服务端 | e.handleSupplyBoxInfo(sess, pkt)（engine.go:730） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1892 | SupplyBoxInfoRsp | 服务端→客户端 | handleSupplyBoxInfo（progression.go:1747） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1893 | SupplyBoxRewardReq | 客户端→服务端 | e.handleSupplyBoxReward(sess, pkt)（engine.go:732） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1894 | SupplyBoxRewardRsp | 服务端→客户端 | handleSupplyBoxReward（progression.go:1783） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1901 | AreaCloseReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:734） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1902 | AreaCloseRsp | 服务端→客户端 | 无处理器（area.go:98） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1903 | AreaUnlockReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:734） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1904 | AreaUnlockRsp | 服务端→客户端 | 无处理器（area.go:98） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1905 | AreaLevelUpReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:734） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1906 | AreaLevelUpRsp | 服务端→客户端 | 无处理器（area.go:98） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1907 | AreaAchieveListReq | 客户端→服务端 | e.handleAreaAchieveList(sess, pkt)（engine.go:736） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1908 | AreaAchieveListRsp | 服务端→客户端 | handleAreaAchieveList（internal/game/area.go:106） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1910 | PopEmojiNotice | 服务端→客户端 | handlePopEmoji（internal/game/engine.go:2363） | 无分片文档收录 |
| 1911 | PopEmojiReq | 客户端→服务端 | e.handlePopEmoji(sess, pkt)（engine.go:738） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1912 | PopEmojiRsp | 服务端→客户端 | handlePopEmoji（internal/game/engine.go:2349） | 无分片文档收录 |
| 1913 | PlaceCampFireReq | 客户端→服务端 | e.worldInteract.HandlePlaceCampFire(e, sess, pkt)（engine.go:740） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1914 | PlaceCampFireRsp | 服务端→客户端 | HandlePlaceCampFire（internal/game/world_interact.go:471） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1916 | PlaceCampFireNotice | 服务端→客户端 | 无处理器（world_interact.go:494） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1918 | SceneWeatherChangeNotice | 服务端→客户端 | SetWeather（internal/game/world_interact.go:753） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1919 | SceneInterActionPlayStatusReq | 客户端→服务端 | e.handleSceneInterActionPlayStatus(sess, pkt)（engine.go:742） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1920 | SceneInterActionPlayStatusRsp | 服务端→客户端 | handleSceneInterActionPlayStatus（life_pet_social.go:700） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1922 | SceneInterActionPlayStatusNotice | 服务端→客户端 | handleSceneInterActionPlayStatus（life_pet_social.go:724） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1923 | RemoveCampFireReq | 客户端→服务端 | e.worldInteract.HandleRemoveCampFire(e, sess, pkt)（engine.go:744） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1924 | RemoveCampFireRsp | 服务端→客户端 | HandleRemoveCampFire（internal/game/world_interact.go:540） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1926 | RemoveCampFireNotice | 服务端→客户端 | ReleasePlayer（internal/game/world_interact.go:807） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1930 | ChangeChatChannelReq | 客户端→服务端 | e.handleChangeChatChannel(sess, pkt)（engine.go:746） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1931 | ChangeChatChannelRsp | 服务端→客户端 | handlePlayerMainData（internal/game/engine.go:1448） | 无分片文档收录 |
| 1933 | SendChatMsgReq | 客户端→服务端 | e.handleSendChatMsg(sess, pkt)（engine.go:748） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1934 | SendChatMsgRsp | 服务端→客户端 | handleSendChatMsg（internal/game/engine.go:2174） | 无分片文档收录 |
| 1936 | ChatMsgNotice | 服务端→客户端 | handleSendChatMsg（internal/game/engine.go:2211） | 无分片文档收录 |
| 1938 | ChatMsgRecordInitNotice | 服务端→客户端 | e.enterSceneAndBroadcastAt（engine.go:1686） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1940 | ChatUnLockExpressionNotice | 服务端→客户端 | pushUnlockAll（internal/game/unlock.go:147） | 无分片文档收录 |
| 1951 | CollectVoiceRegionReq | 客户端→服务端 | e.handleCollectVoiceRegion(sess, pkt)（engine.go:752） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1952 | CollectVoiceRegionRsp | 服务端→客户端 | handleCollectVoiceRegion（combat_world_ext.go:901） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1953 | CharacterDeadReq | 客户端→服务端 | e.handleCharacterDead(sess, pkt)（engine.go:754） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1954 | CharacterDeadRsp | 服务端→客户端 | handleCharacterDead（combat_world_ext.go:905） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1955 | CharacterGatherWeaponUpdateReq | 客户端→服务端 | e.handleCharacterGatherWeaponUpdate(sess, pkt)（engine.go:756） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1956 | CharacterGatherWeaponUpdateRsp | 服务端→客户端 | handleCharacterGatherWeaponUpdate（combat_world_ext.go:922） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1957 | EquipDisassembleReq | 客户端→服务端 | e.handleEquipDisassemble(sess, pkt)（engine.go:758） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1958 | EquipDisassembleRsp | 服务端→客户端 | handleEquipDisassemble（combat_world_ext.go:1339） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1959 | ItemUseReq | 客户端→服务端 | e.handleItemUse(sess, pkt)（engine.go:760） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1960 | ItemUseRsp | 服务端→客户端 | handleItemUse（inventory.go:909-941） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1961 | WeaponStrengthReq | 客户端→服务端 | e.handleWeaponStrength(sess, pkt)（engine.go:762） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1962 | WeaponStrengthRsp | 服务端→客户端 | handleWeaponStrength（internal/game/equipment.go:838） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1963 | ArmorStrengthReq | 客户端→服务端 | e.handleArmorStrength(sess, pkt)（engine.go:764） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1964 | ArmorStrengthRsp | 服务端→客户端 | handleArmorStrength（internal/game/equipment.go:900） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1965 | OtherPlayerInfoReq | 客户端→服务端 | e.handleOtherPlayerInfo(sess, pkt)（engine.go:766） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1966 | OtherPlayerInfoRsp | 服务端→客户端 | handleOtherPlayerInfo（life_pet_social.go:686） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1967 | SendActionReq | 客户端→服务端 | e.handleSendAction(sess, pkt)（engine.go:768） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1968 | SendActionRsp | 服务端→客户端 | handleSendAction（internal/game/engine.go:2294） | 无分片文档收录 |
| 1970 | SendActionNotice | 服务端→客户端 | cancelMultiActionPartners（internal/game/engine.go:2286） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1972 | SendActionStudyNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1974 | SendActionAddNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1976 | SendMultipleActionNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1977 | MultipleActionAcceptReq | 客户端→服务端 | e.handleMultipleActionAccept(sess, pkt)（engine.go:770） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 1978 | MultipleActionAcceptRsp | 服务端→客户端 | handleMultipleActionAccept（internal/game/engine.go:2319） | 无分片文档收录 |
| 1980 | SendMultipleActionCompleteNotice | 服务端→客户端 | handleMultipleActionAccept（internal/game/engine.go:2342） | 无分片文档收录 |
| 1982 | ActivityChangeNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1984 | ActivitySignInDataNotice | 服务端→客户端 | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1985 | ActivitySignInReq | 客户端→服务端 | e.handleActivitySignIn(sess, pkt)（engine.go:772） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1986 | ActivitySignInRsp | 服务端→客户端 | handleActivitySignIn（progression.go:2121） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1988 | PlayerNotInSceneChannelNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1990 | ActivityQuestDataNotice | 服务端→客户端 | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1991 | ActivityQuestRewardReq | 客户端→服务端 | e.handleActivityQuestReward(sess, pkt)（engine.go:776） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1992 | ActivityQuestRewardRsp | 服务端→客户端 | handleActivityQuestReward（progression.go:2241） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 1994 | ActivityRegularDataNotice | 服务端→客户端 | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1995 | ActivityRegularRewardReq | 客户端→服务端 | e.handleActivityRegularReward(sess, pkt)（engine.go:774） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 1996 | ActivityRegularRewardRsp | 服务端→客户端 | handleActivityRegularReward（internal/game/ext_routes.go:1372） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 1997 | GetCollectItemIdsReq | 客户端→服务端 | e.handleGetCollectItemIds(sess, pkt)（engine.go:778） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1998 | GetCollectItemIdsRsp | 服务端→客户端 | handleGetCollectItemIds（world_dungeon.go:978） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1999 | ClapReq | 客户端→服务端 | e.handleClap(sess, pkt)（engine.go:780） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2000 | ClapRsp | 服务端→客户端 | handleClap（life_pet_social.go:750） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2002 | ClapResultNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2003 | ThrowDiceReq | 客户端→服务端 | e.handleThrowDice(sess, pkt)（engine.go:782） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2004 | ThrowDiceRsp | 服务端→客户端 | handleThrowDice（life_pet_social.go:762） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2006 | ThrowDiceNotice | 服务端→客户端 | handleThrowDice（internal/game/life_pet_social.go:773） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2008 | ThrowDiceResultNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2010 | AchieveActionUnLockNotice | 服务端→客户端 | pushUnlockAll（internal/game/unlock.go:162） | 无分片文档收录 |
| 2012 | PrivateChatOfflineNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2013 | PrivateChatMsgRecordReq | 客户端→服务端 | e.handlePrivateChatMsgRecord(sess, pkt)（engine.go:784） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2014 | PrivateChatMsgRecordRsp | 服务端→客户端 | handlePrivateChatMsgRecord（internal/game/social_music_ext.go:238） | 无分片文档收录 |
| 2016 | SystemNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2018 | PlayerTiredDropNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2020 | NewQuestionnaireNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2101 | CreatePayOrderReq | 客户端→服务端 | HandleCreatePayOrder(e, sess, pkt)（engine.go:950） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2102 | CreatePayOrderRsp | 服务端→客户端 | HandleCreatePayOrder（internal/game/commerce_generic.go:368） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2104 | PaySendGoodsNotice | 服务端→客户端 | HandleCreatePayOrder（internal/game/commerce_generic.go:382） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2106 | PackNotShowNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2110 | AbyssSeasonNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2111 | AbyssInfoReq | 客户端→服务端 | e.handleAbyssInfo(sess, pkt)（engine.go:786） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2112 | AbyssInfoRsp | 服务端→客户端 | handleAbyssInfo（abyss_bossrush.go:471） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2113 | AbyssQuestRewardReq | 客户端→服务端 | e.handleAbyssQuestReward(sess, pkt)（engine.go:788） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2114 | AbyssQuestRewardRsp | 服务端→客户端 | handleAbyssQuestReward（abyss_bossrush.go:505） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2115 | AbyssTeamUpdateReq | 客户端→服务端 | e.handleAbyssTeamUpdate(sess, pkt)（engine.go:790） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2116 | AbyssTeamUpdateRsp | 服务端→客户端 | handleAbyssTeamUpdate（abyss_bossrush.go:530） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2117 | AbyssTeamSwitchReq | 客户端→服务端 | e.handleAbyssTeamSwitch(sess, pkt)（engine.go:792） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2118 | AbyssTeamSwitchRsp | 服务端→客户端 | handleAbyssTeamSwitch（abyss_bossrush.go:544） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2119 | AbyssFriendRankReq | 客户端→服务端 | e.handleAbyssFriendRank(sess, pkt)（engine.go:794） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2120 | AbyssFriendRankRsp | 服务端→客户端 | handleAbyssFriendRank（abyss_bossrush.go:551） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2121 | ActivityGiftRewardReq | 客户端→服务端 | e.handleActivityGiftReward(sess, pkt)（engine.go:796） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2122 | ActivityGiftRewardRsp | 服务端→客户端 | handleActivityGiftReward（internal/game/ext_routes.go:767） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2124 | ActivityGiftDataNotice | 服务端→客户端 | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 2126 | MonthCardNotice | 服务端→客户端 | HandleMonthCardReward（internal/game/commerce_generic.go:494） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2128 | CharacterBpBuyNotice | 服务端→客户端 | notifyCharacterUnlockPayment（internal/game/characters.go:333） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2130 | ActivityBattlePassBuyNotice | 服务端→客户端 | HandleBattlePassBuyExp（internal/game/commerce_generic.go:576） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2131 | ActivityBattlePassBuyExpReq | 客户端→服务端 | HandleBattlePassBuyExp(e, sess, pkt)（engine.go:952） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2132 | ActivityBattlePassBuyExpRsp | 服务端→客户端 | HandleBattlePassBuyExp（internal/game/commerce_generic.go:554） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2133 | GetActivityBattlePassLevelRewardReq | 客户端→服务端 | e.handleBattlePassLevelReward(sess, pkt)（engine.go:798） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2134 | GetActivityBattlePassLevelRewardRsp | 服务端→客户端 | handleBattlePassLevelReward（progression.go:2290） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2135 | GetActivityBattlePassQuestRewardReq | 客户端→服务端 | e.handleBattlePassQuestReward(sess, pkt)（engine.go:800） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2136 | GetActivityBattlePassQuestRewardRsp | 服务端→客户端 | handleBattlePassQuestReward（progression.go:2343） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2138 | ActivityBattlePassInfoNotice | 服务端→客户端 | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 2140 | ActivityGiftBuyNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2151 | UseRedemptionCodeReq | 客户端→服务端 | HandleUseRedemptionCode(e, sess, pkt)（engine.go:954） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2152 | UseRedemptionCodeRsp | 服务端→客户端 | HandleUseRedemptionCode（internal/game/commerce_generic.go:607） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2160 | FireworksStartNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2170 | ReportReq | 客户端→服务端 | e.handleReport(sess, pkt)（engine.go:802） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2171 | ReportRsp | 服务端→客户端 | handleReport（internal/game/ext_routes.go:875） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2201 | ClientLogAuthReq | 客户端→服务端 | e.handleClientLogAuth(sess, pkt)（engine.go:804） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2202 | ClientLogAuthRsp | 服务端→客户端 | handleClientLogAuth（internal/game/engine.go:2412） | 无分片文档收录 |
| 2203 | ClientLogMessageReq | 客户端→服务端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2204 | ClientLogMessageRsp | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2205 | GardenLikeRecordReq | 客户端→服务端 | e.handleGardenLikeRecord(sess, pkt)（engine.go:806） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2206 | GardenLikeRecordRsp | 服务端→客户端 | handleGardenLikeRecord（garden.go:710） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2207 | OptionalUpPoolItemReq | 客户端→服务端 | e.handleOptionalUpPoolItem(sess, pkt)（engine.go:808） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2208 | OptionalUpPoolItemRsp | 服务端→客户端 | handleOptionalUpPoolItem（gacha.go:703-741） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2209 | ActionStudyReq | 客户端→服务端 | e.worldInteract.HandleActionStudy(e, sess, pkt)（engine.go:956） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 2210 | ActionStudyRsp | 服务端→客户端 | HandleActionStudy（internal/game/world_interact.go:718） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2212 | ActionStudyNotice | 服务端→客户端 | 无处理器（world_interact.go:722） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2213 | CharacterReviveReq | 客户端→服务端 | e.handleCharacterRevive(sess, pkt)（engine.go:810） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2214 | CharacterReviveRsp | 服务端→客户端 | handleCharacterRevive（combat_world_ext.go:1349） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2231 | QuestionnaireRemoveNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2232 | ChangeChatChannelNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2251 | ActivityInviteNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2252 | ActivityInviteRewardClaimReq | 客户端→服务端 | e.handleActivityInviteRewardClaim(sess, pkt)（engine.go:914） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2253 | ActivityInviteRewardClaimRsp | 服务端→客户端 | handleActivityInviteRewardClaim（internal/game/ext_routes.go:1536） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2254 | InviteCodeUseReq | 客户端→服务端 | e.handleInviteCodeUse(sess, pkt)（engine.go:916） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2255 | InviteCodeUseRsp | 服务端→客户端 | handleInviteCodeUse（internal/game/ext_routes.go:1578） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2256 | ActivityInviteCountUpdateNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2263 | AccountNameBindingCancelReq | 客户端→服务端 | e.handleAccountNameBindingCancel(sess, pkt)（engine.go:918） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2264 | AccountNameBindingCancelRsp | 服务端→客户端 | handleAccountNameBindingCancel（internal/game/ext_routes.go:1597） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2301 | GenericGameAReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2302)（engine.go:812） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2302 | GenericGameARsp | 服务端→客户端 | replyGeneric（commerce_generic.go:163） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2303 | GenericGameBReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2304)（engine.go:814） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2304 | GenericGameBRsp | 服务端→客户端 | genericDurationNotice（commerce_generic.go:725-737） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2305 | GenericSceneAReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2306)（engine.go:816） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2306 | GenericSceneARsp | 服务端→客户端 | HandleGeneric（commerce_generic.go:250-251） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2307 | GenericSceneBReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2308)（engine.go:818） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2308 | GenericSceneBRsp | 服务端→客户端 | GenericSceneBRspBody（ext_routes.go:1796-1798） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 2309 | MonthCardRewardReq | 客户端→服务端 | HandleMonthCardReward(e, sess, pkt)（engine.go:958） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2310 | MonthCardRewardRsp | 服务端→客户端 | HandleMonthCardReward（internal/game/commerce_generic.go:464） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2312 | FurnitureItemChangeNotice | 服务端→客户端 | pushFurnitureItemPlacedDelta（garden.go:227） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2313 | ChangeIsHideBirthdayReq | 客户端→服务端 | e.handleChangeIsHideBirthday(sess, pkt)（engine.go:820） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2314 | ChangeIsHideBirthdayRsp | 服务端→客户端 | handleChangeIsHideBirthday（internal/game/profile_ability.go:128） | 无分片文档收录 |
| 2315 | TransmitSceneReq | 客户端→服务端 | e.handleTransmitScene(sess, pkt)（engine.go:822） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2316 | TransmitSceneRsp | 服务端→客户端 | handleTransmitScene（combat_world_ext.go:1358-1369） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2317 | ChangeHideTypeReq | 客户端→服务端 | e.handleChangeHideType(sess, pkt)（engine.go:824） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2318 | ChangeHideTypeRsp | 服务端→客户端 | handleChangeHideType（internal/game/profile_ability.go:142） | 无分片文档收录 |
| 2320 | GameRefreshNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2406 | MPTeamCreateReq | 客户端→服务端 | e.mp.HandleTeamCreate(e, sess, pkt)（engine.go:960） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2407 | MPTeamCreateRsp | 服务端→客户端 | HandleTeamCreate（internal/game/mp_room.go:695） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2412 | MPSwapCharacterReq | 客户端→服务端 | e.mp.HandleSwapCharacter(e, sess, pkt)（engine.go:962） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2413 | MPSwapCharacterRsp | 服务端→客户端 | HandleSwapCharacter（internal/game/mp_room.go:809） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2414 | MPBeaconActionReq | 客户端→服务端 | e.mp.HandleBeaconAction(e, sess, pkt)（engine.go:964） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2415 | MPBeaconActionRsp | 服务端→客户端 | HandleBeaconAction（internal/game/mp_room.go:940） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2418 | MPTeamBeaconNotice | 服务端→客户端 | sendMPTeamBeaconNotice（internal/game/mp_room.go:523） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2419 | MPTeamGameModeChangeReq | 客户端→服务端 | e.mp.HandleGameModeChange(e, sess, pkt)（engine.go:966） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2420 | MPTeamGameModeChangeRsp | 服务端→客户端 | HandleGameModeChange（internal/game/mp_room.go:833） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2421 | MPTeamGameModeChangeNotice | 服务端→客户端 | HandleGameModeChange（internal/game/mp_room.go:833） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2422 | MPTeamInfoReq | 客户端→服务端 | e.mp.HandleTeamInfo(e, sess, pkt)（engine.go:968） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2423 | MPTeamInfoRsp | 服务端→客户端 | HandleTeamInfo（internal/game/mp_room.go:874） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2424 | SceneMPBeaconNotice | 服务端→客户端 | sendMPSceneBeaconNotice（internal/game/mp_room.go:532） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2430 | MPBeaconCanStartNotice | 服务端→客户端 | SetMemberReady（internal/game/mp_room.go:1318） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2431 | MPGameStartReq | 客户端→服务端 | e.mp.HandleGameStart(e, sess, pkt)（engine.go:970） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2432 | MPGameStartRsp | 服务端→客户端 | HandleGameStart（internal/game/mp_room.go:1380） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2441 | MPTeamRenameReq | 客户端→服务端 | e.mp.HandleTeamRename(e, sess, pkt)（engine.go:972） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2442 | MPTeamRenameRsp | 服务端→客户端 | HandleTeamRename（internal/game/mp_room.go:897） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2443 | MPTeamInviteReq | 客户端→服务端 | e.mp.HandleTeamInvite(e, sess, pkt)（engine.go:974） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2444 | MPTeamInviteRsp | 服务端→客户端 | HandleTeamInvite（internal/game/mp_room.go:1119） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2445 | MPTeamJoinReq | 客户端→服务端 | e.mp.HandleTeamJoin(e, sess, pkt)（engine.go:976） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2446 | MPTeamJoinRsp | 服务端→客户端 | HandleTeamJoin（internal/game/mp_room.go:1156） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2447 | MPTeamQuitReq | 客户端→服务端 | e.mp.HandleTeamQuit(e, sess, pkt)（engine.go:978） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2448 | MPTeamQuitRsp | 服务端→客户端 | HandleTeamQuit（internal/game/mp_room.go:1212） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2449 | MPTeamKickMemberReq | 客户端→服务端 | e.mp.HandleTeamKick(e, sess, pkt)（engine.go:980） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2450 | MPTeamKickMemberRsp | 服务端→客户端 | HandleTeamKick（internal/game/mp_room.go:1244） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2451 | MPTeamDismissReq | 客户端→服务端 | e.mp.HandleTeamDismiss(e, sess, pkt)（engine.go:982） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2452 | MPTeamDismissRsp | 服务端→客户端 | HandleTeamDismiss（internal/game/mp_room.go:1282） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2453 | MPTeamDismissNotice | 服务端→客户端 | HandleTeamDismiss（internal/game/mp_room.go:1282） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2454 | MPTeamInviteNotice | 服务端→客户端 | HandleTeamInvite（internal/game/mp_room.go:1119） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2455 | MPTeamPlayerKickedNotice | 服务端→客户端 | HandleTeamKick（internal/game/mp_room.go:1244） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2456 | PlayerNotInMPTeamNotice | 服务端→客户端 | sendMPNotInTeamNotice（internal/game/mp_room.go:495） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2458 | MPTeamMemberNotice | 服务端→客户端 | mpMemberNotice（internal/game/mp_room.go:333） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2460 | MPTeamRenameNotice | 服务端→客户端 | HandleTeamRename（internal/game/mp_room.go:897） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2462 | PlayerMPGameNotice | 服务端→客户端 | HandleTeamJoin（internal/game/mp_room.go:1156） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2465 | MPRoomAssignHostNotice | 服务端→客户端 | HandleGameStart（internal/game/mp_room.go:1380） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2467 | MPRoomDismissNotice | 服务端→客户端 | broadcastMPRoomDismiss（internal/game/mp_room.go:511） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2468 | MPRoomEnterNotice | 服务端→客户端 | HandleGameStart（internal/game/mp_room.go:1380） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2469 | MPBeaconPlayerReadyReq | 客户端→服务端 | e.mp.HandleBeaconReady(e, sess, pkt)（engine.go:984） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2470 | MPBeaconPlayerReadyRsp | 服务端→客户端 | HandleBeaconReady（internal/game/mp_room.go:1366） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2501 | MPPlayRoomEventReq | 客户端→服务端 | e.mp.HandleRoomEvent(e, sess, pkt)（engine.go:986） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2502 | MPPlayRoomEventRsp | 服务端→客户端 | HandleRoomEvent（internal/game/mp_room.go:1517） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2504 | MPPlayRoomEventNotice | 服务端→客户端 | HandleRoomEvent（internal/game/mp_room.go:1517） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2505 | MPPlayRoomReadyReq | 客户端→服务端 | e.mp.HandleRoomReady(e, sess, pkt)（engine.go:988） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2506 | MPPlayRoomReadyRsp | 服务端→客户端 | HandleRoomReady（internal/game/mp_room.go:1496） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2507 | HandingFurnitureReq | 客户端→服务端 | e.handleHandingFurniture(sess, pkt)（engine.go:826） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2508 | HandingFurnitureRsp | 服务端→客户端 | handleHandingFurniture（garden.go:765） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2509 | TakeOutHandingFurnitureReq | 客户端→服务端 | e.handleTakeOutHandingFurniture(sess, pkt)（engine.go:828） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2510 | TakeOutHandingFurnitureRsp | 服务端→客户端 | handleTakeOutHandingFurniture（garden.go:801） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2511 | SceneTransmitReq | 客户端→服务端 | e.handleSceneTransmit(sess, pkt)（engine.go:830） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2512 | SceneTransmitRsp | 服务端→客户端 | handleSceneTransmit（combat_world_ext.go:1379-1391） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2514 | MPPlayRoomSettlementNotice | 服务端→客户端 | settleRoom（internal/game/mp_room.go:1566） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2515 | MPPlayRoomRewardInfoReq | 客户端→服务端 | e.mp.HandleRoomRewardInfo(e, sess, pkt)（engine.go:990） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2516 | MPPlayRoomRewardInfoRsp | 服务端→客户端 | HandleRoomRewardInfo（internal/game/mp_room.go:1614） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2517 | MPPlayRoomExitReq | 客户端→服务端 | e.mp.HandleRoomExit(e, sess, pkt)（engine.go:992） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2518 | MPPlayRoomExitRsp | 服务端→客户端 | HandleRoomExit（internal/game/mp_room.go:1639） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2519 | MPPlayRoomExitNotice | 服务端→客户端 | HandleRoomExit（internal/game/mp_room.go:1639） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2520 | UploadFGBytesNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2521 | UploadFGBytesReq | 客户端→服务端 | e.handleUploadFGBytes(sess, pkt)（engine.go:994） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2522 | UploadFGBytesRsp | 服务端→客户端 | handleUploadFGBytes（internal/game/ext_routes.go:753） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2531 | BuyGameCoinReq | 客户端→服务端 | e.handleBuyGameCoin(sess, pkt)（engine.go:996） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2532 | BuyGameCoinRsp | 服务端→客户端 | handleBuyGameCoin（internal/game/ext_routes.go:890） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2534 | FreezePlayerActionNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2535 | UnfreezePlayerActionReq | 客户端→服务端 | e.handleUnfreezePlayerAction(sess, pkt)（engine.go:998） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2536 | UnfreezePlayerActionRsp | 服务端→客户端 | handleUnfreezePlayerAction（internal/game/ext_routes.go:1609） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2551 | UploadPhotoShareReq | 客户端→服务端 | e.photos.HandleUpload(e, sess, pkt)（engine.go:1000） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2552 | UploadPhotoShareRsp | 服务端→客户端 | HandleUpload（internal/game/photo_share.go:524） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2553 | ChangePhotoShareTitleReq | 客户端→服务端 | e.photos.HandleChangeTitle(e, sess, pkt)（engine.go:1002） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2554 | ChangePhotoShareTitleRsp | 服务端→客户端 | HandleChangeTitle（internal/game/photo_share.go:607） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2555 | PhotoShareSearchReq | 客户端→服务端 | e.photos.HandleSearch(e, sess, pkt)（engine.go:1004） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2556 | PhotoShareSearchRsp | 服务端→客户端 | HandleSearch（internal/game/photo_share.go:677） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2557 | PhotoShareDetailReq | 客户端→服务端 | e.photos.HandleDetail(e, sess, pkt)（engine.go:1006） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2558 | PhotoShareDetailRsp | 服务端→客户端 | HandleDetail（internal/game/photo_share.go:802） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2559 | OperatePhotoShareReq | 客户端→服务端 | e.photos.HandleOperate(e, sess, pkt)（engine.go:1008） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2560 | OperatePhotoShareRsp | 服务端→客户端 | HandleOperate（internal/game/photo_share.go:826） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2561 | PhotoShareCopyFashionDyeReq | 客户端→服务端 | e.photos.HandleCopyFashionDye(e, sess, pkt)（engine.go:1010） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2562 | PhotoShareCopyFashionDyeRsp | 服务端→客户端 | HandleCopyFashionDye（internal/game/photo_share.go:888） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2563 | PhotoSharePaymentAddUploadGridReq | 客户端→服务端 | e.photos.HandleAddUploadGrid(e, sess, pkt)（engine.go:1012） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2564 | PhotoSharePaymentAddUploadGridRsp | 服务端→客户端 | HandleAddUploadGrid（internal/game/photo_share.go:910） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2571 | GetExpressAddressReq | 客户端→服务端 | e.handleGetExpressAddress(sess, pkt)（engine.go:832） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2572 | GetExpressAddressRsp | 服务端→客户端 | handleGetExpressAddress（internal/game/ext_routes.go:947） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2573 | UploadExpressAddressReq | 客户端→服务端 | e.handleUploadExpressAddress(sess, pkt)（engine.go:834） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2574 | UploadExpressAddressRsp | 服务端→客户端 | handleUploadExpressAddress（internal/game/ext_routes.go:925） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2575 | CollectMoonReq | 客户端→服务端 | e.handleCollectMoon(sess, pkt)（engine.go:836） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2576 | CollectMoonRsp | 服务端→客户端 | handleCollectMoon（world_dungeon.go:2621） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2577 | GetCollectMoonInfoReq | 客户端→服务端 | e.handleGetCollectMoonInfo(sess, pkt)（engine.go:838） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2578 | GetCollectMoonInfoRsp | 服务端→客户端 | handleGetCollectMoonInfo（world_dungeon.go:2638） | `docs/internal/game/world-dungeon-explore_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 2580 | CollectMoonInfoUpdateNotice | 服务端→客户端 | 无处理器（world_interact.go:657） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2581 | EmotionMoonInteractReq | 客户端→服务端 | e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt)（engine.go:1014） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 2582 | EmotionMoonInteractRsp | 服务端→客户端 | HandleEmotionMoonInteract（internal/game/world_interact.go:678） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2584 | BlessTreeNotice | 服务端→客户端 | pushUnlockAll（internal/game/unlock.go:176） | 无分片文档收录 |
| 2585 | BlessTreeReq | 客户端→服务端 | e.handleBlessTree(sess, pkt)（engine.go:840） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2586 | BlessTreeRsp | 服务端→客户端 | handleBlessTree（world_dungeon.go:2690） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2587 | BlessTreeUnlockReq | 客户端→服务端 | e.handleBlessTreeUnlock(sess, pkt)（engine.go:842） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2588 | BlessTreeUnlockRsp | 服务端→客户端 | handleBlessTreeUnlock（world_dungeon.go:2781） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2601 | DailyTaskUpdateNotice | 服务端→客户端 | handlePlayerMainData（internal/game/engine.go:1446） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2602 | DailyTaskExchangeReq | 客户端→服务端 | e.handleDailyTaskExchange(sess, pkt)（engine.go:844） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2603 | DailyTaskExchangeRsp | 服务端→客户端 | handleDailyTaskExchange（progression.go:1133） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2604 | MPGameWeaponUpdateNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2611 | GardenFurnitureRemoveAllReq | 客户端→服务端 | e.handleGardenFurnitureRemoveAll(sess, pkt)（engine.go:846） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2612 | GardenFurnitureRemoveAllRsp | 服务端→客户端 | handleGardenFurnitureRemoveAll（garden.go:815） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2614 | GardenFurnitureBatchUpdateNotice | 服务端→客户端 | handlePlaceFurniture（garden.go:468） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2615 | GardenFurnitureSaveReq | 客户端→服务端 | e.handleGardenFurnitureSave(sess, pkt)（engine.go:848） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2616 | GardenFurnitureSaveRsp | 服务端→客户端 | handleGardenFurnitureSave（garden.go:846） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2617 | GardenFurnitureApplySchemeReq | 客户端→服务端 | e.handleGardenFurnitureApplyScheme(sess, pkt)（engine.go:850） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2618 | GardenFurnitureApplySchemeRsp | 服务端→客户端 | handleGardenFurnitureApplyScheme（garden.go:877） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2619 | GardenSchemeFurnitureListReq | 客户端→服务端 | e.handleGardenSchemeFurnitureList(sess, pkt)（engine.go:852） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2620 | GardenSchemeFurnitureListRsp | 服务端→客户端 | handleGardenSchemeFurnitureList（garden.go:900） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2621 | GardenFurnitureSchemeSetNameReq | 客户端→服务端 | e.handleGardenFurnitureSchemeSetName(sess, pkt)（engine.go:854） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2622 | GardenFurnitureSchemeSetNameRsp | 服务端→客户端 | handleGardenFurnitureSchemeSetName（garden.go:922） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2623 | GardenFurnitureSchemeReq | 客户端→服务端 | e.handleGardenFurnitureScheme(sess, pkt)（engine.go:856） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2624 | GardenFurnitureSchemeRsp | 服务端→客户端 | handleGardenFurnitureScheme（garden.go:936） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2625 | GardenPlaceCharacterReq | 客户端→服务端 | e.handleGardenPlaceCharacter(sess, pkt)（engine.go:858） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2626 | GardenPlaceCharacterRsp | 服务端→客户端 | handleGardenPlaceCharacter（garden.go:1023） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2628 | GardenPlaceCharacterNotice | 服务端→客户端 | handleGardenPlaceCharacter（garden.go:1036） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2630 | GMRecommendChannelNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2631 | UpdatePlayerAppearanceReq | 客户端→服务端 | e.handleUpdatePlayerAppearance(sess, pkt)（engine.go:864） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2632 | UpdatePlayerAppearanceRsp | 服务端→客户端 | handleUpdatePlayerAppearance（internal/game/engine.go:2720） | 无分片文档收录 |
| 2634 | ActivityTurntableDataNotice | 服务端→客户端 | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 2635 | ActivityTurntableDrawReq | 客户端→服务端 | e.handleActivityTurntableDraw(sess, pkt)（engine.go:860） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2636 | ActivityTurntableDrawRsp | 服务端→客户端 | handleActivityTurntableDraw（internal/game/ext_routes.go:969） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2637 | ActivityTurntableRecordReq | 客户端→服务端 | e.handleActivityTurntableRecord(sess, pkt)（engine.go:862） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2638 | ActivityTurntableRecordRsp | 服务端→客户端 | handleActivityTurntableRecord（internal/game/ext_routes.go:1093） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2648 | AbyssServerRankNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2651 | UseItemFriendIntimacyReq | 客户端→服务端 | e.handleUseItemFriendIntimacy(sess, pkt)（engine.go:866） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2652 | UseItemFriendIntimacyRsp | 服务端→客户端 | handleUseItemFriendIntimacy（social_music_ext.go:272） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2658 | IntimacyGiftDayCountNotice | 服务端→客户端 | handleUseItemFriendIntimacy（social_music_ext.go:279） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2661 | AbyssAllServerRankReq | 客户端→服务端 | e.handleAbyssAllServerRank(sess, pkt)（engine.go:868） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2662 | AbyssAllServerRankRsp | 服务端→客户端 | handleAbyssAllServerRank（abyss_bossrush.go:558） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2671 | ChangeMusicalItemReq | 客户端→服务端 | e.handleChangeMusicalItem(sess, pkt)（engine.go:870） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 2672 | ChangeMusicalItemRsp | 服务端→客户端 | handleChangeMusicalItem（internal/game/social_music_ext.go:337） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 2673 | PlayMusicNoteReq | 客户端→服务端 | e.handlePlayMusicNote(sess, pkt)（engine.go:872） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 2674 | PlayMusicNoteRsp | 服务端→客户端 | handlePlayMusicNote（internal/game/social_music_ext.go:385） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 2681 | WishListOperateReq | 客户端→服务端 | e.handleWishListOperate(sess, pkt)（engine.go:874） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2682 | WishListOperateRsp | 服务端→客户端 | handleWishListOperate（internal/game/social_music_ext.go:460） | 无分片文档收录 |
| 2683 | WishListByShopIdReq | 客户端→服务端 | e.handleWishListByShopID(sess, pkt)（engine.go:876） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2684 | WishListByShopIdRsp | 服务端→客户端 | handleWishListByShopID（internal/game/social_music_ext.go:466） | 无分片文档收录 |
| 2685 | WishListByFriendIdReq | 客户端→服务端 | e.handleWishListByFriendID(sess, pkt)（engine.go:878） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2686 | WishListByFriendIdRsp | 服务端→客户端 | handleWishListByFriendID（internal/game/social_music_ext.go:489） | 无分片文档收录 |
| 2688 | WishListBuyNotice | 服务端→客户端 | handleWishListBuy（internal/game/social_music_ext.go:530） | 无分片文档收录 |
| 2689 | WishListBuyReq | 客户端→服务端 | e.handleWishListBuy(sess, pkt)（engine.go:880） | `docs/internal/game/engine-and-login_zh-Hans.md` |
| 2690 | WishListBuyRsp | 服务端→客户端 | handleWishListBuy（internal/game/social_music_ext.go:527） | 无分片文档收录 |
| 2695 | SPOperateReq | 客户端→服务端 | e.handleSPOperate(sess, pkt)（engine.go:882） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2696 | SPOperateRsp | 服务端→客户端 | handleSPOperate（internal/game/ext_routes.go:1630） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2701 | BossRushInfoReq | 客户端→服务端 | e.handleBossRushInfo(sess, pkt)（engine.go:884） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2702 | BossRushInfoRsp | 服务端→客户端 | handleBossRushInfo（abyss_bossrush.go:598） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2703 | BossRushStartChallengeReq | 客户端→服务端 | e.handleBossRushStartChallenge(sess, pkt)（engine.go:886） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2704 | BossRushStartChallengeRsp | 服务端→客户端 | handleBossRushStartChallenge（abyss_bossrush.go:633） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2705 | BossRushEnterStageReq | 客户端→服务端 | e.handleBossRushEnterStage(sess, pkt)（engine.go:888） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2706 | BossRushEnterStageRsp | 服务端→客户端 | handleBossRushEnterStage（abyss_bossrush.go:690） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2707 | BossRushStartBattleReq | 客户端→服务端 | e.handleBossRushStartBattle(sess, pkt)（engine.go:890） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2708 | BossRushStartBattleRsp | 服务端→客户端 | handleBossRushStartBattle（abyss_bossrush.go:712） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2709 | BossRushLeaveStageReq | 客户端→服务端 | e.handleBossRushLeaveStage(sess, pkt)（engine.go:892） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2710 | BossRushLeaveStageRsp | 服务端→客户端 | handleBossRushLeaveStage（abyss_bossrush.go:767） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2711 | BossRushFriendRankReq | 客户端→服务端 | e.handleBossRushFriendRank(sess, pkt)（engine.go:894） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2712 | BossRushFriendRankRsp | 服务端→客户端 | handleBossRushFriendRank（abyss_bossrush.go:778） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2713 | BossRushFriendDetailReq | 客户端→服务端 | e.handleBossRushFriendDetail(sess, pkt)（engine.go:896） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2714 | BossRushFriendDetailRsp | 服务端→客户端 | handleBossRushFriendDetail（abyss_bossrush.go:788） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2715 | BossRushTerminateChallengeReq | 客户端→服务端 | e.handleBossRushTerminateChallenge(sess, pkt)（engine.go:898） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2716 | BossRushTerminateChallengeRsp | 服务端→客户端 | handleBossRushTerminateChallenge（abyss_bossrush.go:798） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2717 | BossRushQuestRewardReq | 客户端→服务端 | e.handleBossRushQuestReward(sess, pkt)（engine.go:900） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2718 | BossRushQuestRewardRsp | 服务端→客户端 | handleBossRushQuestReward（abyss_bossrush.go:828） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 2731 | RestaurantGameInfoReq | 客户端→服务端 | e.handleRestaurantGameInfo(sess, pkt)（engine.go:902） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2732 | RestaurantGameInfoRsp | 服务端→客户端 | handleRestaurantGameInfo（internal/game/ext_routes.go:1122） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2733 | RestaurantGameOperateReq | 客户端→服务端 | e.handleRestaurantGameOperate(sess, pkt)（engine.go:904） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2734 | RestaurantGameOperateRsp | 服务端→客户端 | handleRestaurantGameOperate（internal/game/ext_routes.go:1142） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2735 | RestaurantGameEatReq | 客户端→服务端 | e.handleRestaurantGameEat(sess, pkt)（engine.go:906） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2736 | RestaurantGameEatRsp | 服务端→客户端 | handleRestaurantGameEat（internal/game/ext_routes.go:1211） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2738 | RestaurantGameDayNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2739 | RestaurantGameQuestRewardReq | 客户端→服务端 | e.handleRestaurantGameQuestReward(sess, pkt)（engine.go:908） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 2740 | RestaurantGameQuestRewardRsp | 服务端→客户端 | handleRestaurantGameQuestReward（internal/game/ext_routes.go:1287） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2742 | MoonQuestGamePlayRewardNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2743 | PlaceMoonSpotReq | 客户端→服务端 | e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt)（engine.go:1016） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 2744 | PlaceMoonSpotRsp | 服务端→客户端 | HandlePlaceMoonSpot（internal/game/world_interact.go:647） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2746 | PlaceMoonSpotNotice | 服务端→客户端 | 无处理器（world_interact.go:651） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2747 | SetRoomDecorReq | 客户端→服务端 | e.handleSetRoomDecor(sess, pkt)（engine.go:910） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2748 | SetRoomDecorRsp | 服务端→客户端 | handleSetRoomDecor（garden.go:1057） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2750 | RoomDecorNotice | 服务端→客户端 | handleSetRoomDecor（garden.go:1058） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2760 | DungeonOpenFinalBoxNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2765 | SceneSitVehicleReq | 客户端→服务端 | e.worldInteract.HandleSitVehicle(e, sess, pkt)（engine.go:912） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 2766 | SceneSitVehicleRsp | 服务端→客户端 | sendVehicleSeatState（internal/game/world_interact.go:267） | `docs/internal/game/world-interact_zh-Hans.md` |
| 3001 | InheritCodeUseReq | 客户端→服务端 | HandleInheritCodeUse(e, sess, pkt)（engine.go:1018） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 3002 | InheritCodeUseRsp | 服务端→客户端 | HandleInheritCodeUse（internal/game/commerce_generic.go:649） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4500 | ActivitySandbagNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4501 | ActivitySandbagRewardReq | 客户端→服务端 | e.handleActivitySandbagReward(sess, pkt)（engine.go:920） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 4502 | ActivitySandbagRewardRsp | 服务端→客户端 | handleActivitySandbagReward（internal/game/ext_routes.go:1689） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4503 | ActivitySandbagHitReq | 客户端→服务端 | e.handleActivitySandbagHit(sess, pkt)（engine.go:922） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 4504 | ActivitySandbagHitRsp | 服务端→客户端 | handleActivitySandbagHit（internal/game/ext_routes.go:1670） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4508 | ActivitySandbagDropNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4510 | ActivityRecallNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4511 | ActivityRecallRewardClaimReq | 客户端→服务端 | e.handleActivityRecallRewardClaim(sess, pkt)（engine.go:924） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 4512 | ActivityRecallRewardClaimRsp | 服务端→客户端 | handleActivityRecallRewardClaim（internal/game/ext_routes.go:1560） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4513 | RecallCodeUseReq | 客户端→服务端 | HandleRecallCodeUse(e, sess, pkt)（engine.go:1020） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 4514 | RecallCodeUseRsp | 服务端→客户端 | HandleRecallCodeUse（internal/game/commerce_generic.go:691） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4515 | ActivityUploadWishTxtReq | 客户端→服务端 | e.handleActivityUploadWishTxt(sess, pkt)（engine.go:926） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 4516 | ActivityUploadWishTxtRsp | 服务端→客户端 | handleActivityUploadWishTxt（internal/game/ext_routes.go:1715） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4518 | ActivityKoiNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4519 | ActivityKoiUseItemReq | 客户端→服务端 | e.handleActivityKoiUseItem(sess, pkt)（engine.go:928） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/engine-and-login_zh-Hans.md` |
| 4520 | ActivityKoiUseItemRsp | 服务端→客户端 | handleActivityKoiUseItem（internal/game/ext_routes.go:1737） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 4521 | TreasureDigReq | 客户端→服务端 | e.handleTreasureDig(sess, pkt)（engine.go:930） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4522 | TreasureDigRsp | 服务端→客户端 | handleTreasureDig（combat_world_ext.go:1454） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4523 | TreasureIllustrationInfoReq | 客户端→服务端 | e.handleTreasureIllustrationInfo(sess, pkt)（engine.go:932） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4524 | TreasureIllustrationInfoRsp | 服务端→客户端 | handleTreasureIllustrationInfo（combat_world_ext.go:1470） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4525 | TreasureIllustrationRewardReq | 客户端→服务端 | e.handleTreasureIllustrationReward(sess, pkt)（engine.go:934） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4526 | TreasureIllustrationRewardRsp | 服务端→客户端 | handleTreasureIllustrationReward（combat_world_ext.go:1503） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4527 | GetTreasureAchieveRewardReq | 客户端→服务端 | e.handleGetTreasureAchieveReward(sess, pkt)（engine.go:936） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4528 | GetTreasureAchieveRewardRsp | 服务端→客户端 | handleGetTreasureAchieveReward（combat_world_ext.go:1529） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 4531 | PetCaptureReq | 客户端→服务端 | e.handlePetCapture(sess, pkt)（engine.go:938） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4532 | PetCaptureRsp | 服务端→客户端 | handlePetCapture（life_pet_social.go:323） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4533 | PetRenameReq | 客户端→服务端 | e.handlePetRename(sess, pkt)（engine.go:940） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4534 | PetRenameRsp | 服务端→客户端 | handlePetRename（life_pet_social.go:357） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4535 | PetDecomposeReq | 客户端→服务端 | e.handlePetDecompose(sess, pkt)（engine.go:942） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4536 | PetDecomposeRsp | 服务端→客户端 | handlePetDecompose（life_pet_social.go:418） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4538 | PetWarehouseLimitNotice | 服务端→客户端 | pushPetWarehouseLimit（life_pet_social.go:333） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4539 | GetPetReq | 客户端→服务端 | e.handleGetPet(sess, pkt)（engine.go:944） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4540 | GetPetRsp | 服务端→客户端 | handleGetPet（life_pet_social.go:437） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4541 | ChangePetReq | 客户端→服务端 | e.handleChangePet(sess, pkt)（engine.go:946） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4542 | ChangePetRsp | 服务端→客户端 | handleChangePet（life_pet_social.go:475） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4543 | ChooseGachaReq | 客户端→服务端 | e.handleChooseGacha(sess, pkt)（engine.go:948） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 4544 | ChooseGachaRsp | 服务端→客户端 | handleChooseGacha（gacha.go:762-766） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 4600 | GomokuSinglePlayerRewardReq | 客户端→服务端 | e.gomoku.HandleSingleReward(e, sess, pkt)（engine.go:1022） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4601 | GomokuSinglePlayerRewardRsp | 服务端→客户端 | HandleSingleReward（internal/game/gomoku.go:342） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4602 | GomokuOnlinePlayerReadyReq | 客户端→服务端 | e.gomoku.HandleOnlineReady(e, sess, pkt)（engine.go:1024） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4603 | GomokuOnlinePlayerReadyRsp | 服务端→客户端 | HandleOnlineReady（internal/game/gomoku.go:543） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4604 | GomokuOnlinePlayerWatchReq | 客户端→服务端 | e.gomoku.HandleOnlineWatch(e, sess, pkt)（engine.go:1026） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4605 | GomokuOnlinePlayerWatchRsp | 服务端→客户端 | HandleOnlineWatch（internal/game/gomoku.go:621） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4606 | GomokuOnlinePlayerNotice | 服务端→客户端 | HandleOnlineReady（internal/game/gomoku.go:543） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4607 | GomokuOnlinePlayerWatchNotice | 服务端→客户端 | HandleOnlineWatch（internal/game/gomoku.go:621） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4608 | GomokuOnlinePlayerRemoveNotice | 服务端→客户端 | settleGomoku（internal/game/gomoku.go:894） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4609 | GetGomokuOnlineChessboardReq | 客户端→服务端 | e.gomoku.HandleGetChessboard(e, sess, pkt)（engine.go:1028） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4610 | GetGomokuOnlineChessboardRsp | 服务端→客户端 | HandleGetChessboard（internal/game/gomoku.go:645） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4611 | GomokuOnlinePlayerPlaceStoneReq | 客户端→服务端 | e.gomoku.HandlePlaceStone(e, sess, pkt)（engine.go:1030） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4612 | GomokuOnlinePlayerPlaceStoneRsp | 服务端→客户端 | HandlePlaceStone（internal/game/gomoku.go:731） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4613 | GomokuOnlinePlayerPlaceStoneNotice | 服务端→客户端 | HandlePlaceStone（internal/game/gomoku.go:731） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4614 | GomokuOnlinePlayerLeaveReq | 客户端→服务端 | e.gomoku.HandleLeave(e, sess, pkt)（engine.go:1032） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4615 | GomokuOnlinePlayerLeaveRsp | 服务端→客户端 | HandleLeave（internal/game/gomoku.go:815） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4616 | GomokuOnlinePlayerLeaveNotice | 服务端→客户端 | HandleLeave（internal/game/gomoku.go:815） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4617 | GomokuOnlinePlayerStartPlayReq | 客户端→服务端 | e.gomoku.HandleStartPlay(e, sess, pkt)（engine.go:1034） | `docs/internal/game/engine-and-login_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4618 | GomokuOnlinePlayerStartPlayRsp | 服务端→客户端 | HandleStartPlay（internal/game/gomoku.go:683） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4619 | GomokuOnlinePlayerStartPlayNotice | 服务端→客户端 | HandleStartPlay（internal/game/gomoku.go:683） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4620 | GomokuOnlineSettlementNotice | 服务端→客户端 | settleGomoku（internal/game/gomoku.go:894） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4700 | CollapseFailReq | 客户端→服务端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4701 | CollapseFailRsp | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4702 | CollapseFailNotice | 服务端→客户端 | 无处理器（描述集存在，无 handler） | 无分片文档收录 |

## 4. 特殊通道与通用响应

### 4.1 Generic 四通道

`2301-2308` 是通用二维分派通道：请求携带 `generic_msg_id` 与 `params`，由 `HandleGeneric` 按 `(rspID, gid)` 矩阵分派，不是商店购买入口（`commerce_generic.go:182-266`）。`2302` / `2304` / `2306` / `2308` 是对应响应，处理位置见下表

| MsgID | 消息名 | 方向 | 处理位置 | 分派说明 |
| --- | --- | --- | --- | --- |
| 2301 | GenericGameAReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2302)（engine.go:812） | GameA 请求，回包 `2302` |
| 2302 | GenericGameARsp | 服务端→客户端 | replyGeneric（commerce_generic.go:163） | GameA 响应；`gid=2/5/7/8/9` 走此通道 |
| 2303 | GenericGameBReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2304)（engine.go:814） | GameB 请求，回包 `2304` |
| 2304 | GenericGameBRsp | 服务端→客户端 | genericDurationNotice（commerce_generic.go:725-737） | GameB 响应；`gid=1/6` 走此通道，时长为秒 |
| 2305 | GenericSceneAReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2306)（engine.go:816） | SceneA 请求，回包 `2306` |
| 2306 | GenericSceneARsp | 服务端→客户端 | HandleGeneric（commerce_generic.go:250-251） | SceneA 响应；`gid=3` 准备态走此通道 |
| 2307 | GenericSceneBReq | 客户端→服务端 | HandleGeneric(e, e.mp, sess, pkt, 2308)（engine.go:818） | SceneB 请求，回包 `2308` |
| 2308 | GenericSceneBRsp | 服务端→客户端 | GenericSceneBRspBody（ext_routes.go:1796-1798） | SceneB 响应；`gid=4` 天气预报走此通道 |

其他 `gid` 按通道回空数组：`2302` 与 `2306` 的 default 回 `mpOK`，`2308` 的 default 回显请求参数（`commerce_generic.go:221-222`、`commerce_generic.go:254`、`commerce_generic.go:263`）。`1001` 令牌校验、`2101` 支付下单、`2151` 兑换码走各自独立处理器，不经过 Generic 矩阵

### 4.2 1400 PackNotice 分片

背包全量推送按每帧最多 250 件分片：`inventory.go:765` 的 `packNoticeChunk = 250`、`unlock.go:20` 的 `cosmeticPackChunk = 250`。登录路径先在 `invMu` 内读取装备包，锁外用 `itemDetailPushSafe` 过滤不能仅凭静态配置渲染的装备类道具，再分片发送；过滤后为空也发一帧空包（`engine.go:1403-1444`、`unlock.go:205-220`）。`250` 件上限也由 `r3_login_test.go:275-291` 逐帧核对

### 4.3 1007 / 1008 心跳

`1007 PlayerPingReq` 由 `e.handlePlayerPing` 处理（`engine.go:444`、`engine.go:1701`），请求字段 `client_time_ms` 在描述符中为 `int64`，`protojson` 解码后按字符串读取；`1008 PlayerPingRsp` 回填 `server_time_ms`（`engine.go:1707-1710`）。心跳与 `1001/1003/1005` 一起跳过 seq 去重（`engine.go:428`），且默认日志过滤不会输出心跳报文（`engine.go:399`）

### 4.4 空响应与 EncodeStatusOK

`EncodeStatusOK(msgID)` 为指定响应消息构造只含 `status = StatusCode_OK` 的最小载荷；消息不存在或没有 `status` 枚举字段时返回空字节与 `false`（`internal/protocol/registry.go:311-333`）。`EncodeStatusOKRspOnly(reqMsgID)` 仅在入站消息以 `Req` 结尾、相邻编号存在且以 `Rsp` 结尾时才推导响应编号并调用前者，避免向 `Notice` 或无编号的消息兜底（`internal/protocol/registry.go:340-352`）。`OnPacket` 的 `default` 分支用它处理未路由请求（`engine.go:1036-1047`）；未认证会话则用 `encodeStatusRspOnly` 回带 `StatusCode_ACCOUNT_UNAUTH` 的相邻响应（`engine.go:382-393`、`engine.go:1063`）

## 5. 通知类消息（Notice）

描述集中以 `Notice` 结尾的消息共 127 条；`1720 AchieveNotice` 随登录 burst 下发，`1764 AchieveFinishNotice` 在描述集存在但未找到发送点

### 5.1 登录 burst 与大厅

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1016 | SceneDataNotice | e.enterSceneAndBroadcastAt（engine.go:1647） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1400 | PackNotice | GrantItemsBatch（internal/game/inventory.go:703） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1454 | ModuleCloseNotice | pushUnlockAll（internal/game/unlock.go:180） | 无分片文档收录 |
| 1520 | PlayerLevelExpNotice | notifyPlayerLevelExp（internal/game/engine.go:2574） | 无分片文档收录 |
| 1580 | FlagUnlockAddNotice | pushUnlockAll（internal/game/unlock.go:169） | 无分片文档收录 |
| 1706 | ShopInitNotice | handlePlayerMainData（internal/game/engine.go:1445） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |
| 1720 | AchieveNotice | pushAchievementNotice（internal/game/progression.go:1495） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1922 | SceneInterActionPlayStatusNotice | handleSceneInterActionPlayStatus（life_pet_social.go:724） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/world-interact_zh-Hans.md` |
| 1938 | ChatMsgRecordInitNotice | e.enterSceneAndBroadcastAt（engine.go:1686） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1940 | ChatUnLockExpressionNotice | pushUnlockAll（internal/game/unlock.go:147） | 无分片文档收录 |
| 1984 | ActivitySignInDataNotice | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1990 | ActivityQuestDataNotice | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 1994 | ActivityRegularDataNotice | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 2010 | AchieveActionUnLockNotice | pushUnlockAll（internal/game/unlock.go:162） | 无分片文档收录 |
| 2124 | ActivityGiftDataNotice | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 2138 | ActivityBattlePassInfoNotice | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |
| 2584 | BlessTreeNotice | pushUnlockAll（internal/game/unlock.go:176） | 无分片文档收录 |
| 2601 | DailyTaskUpdateNotice | handlePlayerMainData（internal/game/engine.go:1446） | `docs/internal/game/progression-and-quest_zh-Hans.md` |
| 2634 | ActivityTurntableDataNotice | buildActivityInitNotices（internal/game/ext_routes.go:76） | `docs/internal/game/activity-and-commerce_zh-Hans.md`、`docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` |

### 5.2 场景同步

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1206 | PlayerSceneSyncDataNotice | e.buildSceneSyncNoticeBatch（engine.go:2188）/ e.buildSceneSyncNoticeBatchOrdered（engine.go:2199） | `docs/internal/game/scene-and-sync_zh-Hans.md` |
| 1352 | PlayerTimeOffsetNotice | e.broadcastTimeSync（engine.go:2844） | `docs/internal/game/scene-and-sync_zh-Hans.md` |

### 5.3 背包变更

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1680 | ShopRefreshNotice | handleShopBuy（internal/game/shop.go:251） | `docs/internal/game/inventory-shop-gacha_zh-Hans.md` |

### 5.4 好友与社交变更

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1616 | PlayerAbilityUnlockNotice | notifyAbilityUnlock（internal/game/profile_ability.go:399） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4606 | GomokuOnlinePlayerNotice | HandleOnlineReady（internal/game/gomoku.go:543） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4607 | GomokuOnlinePlayerWatchNotice | HandleOnlineWatch（internal/game/gomoku.go:621） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4608 | GomokuOnlinePlayerRemoveNotice | settleGomoku（internal/game/gomoku.go:894） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4613 | GomokuOnlinePlayerPlaceStoneNotice | HandlePlaceStone（internal/game/gomoku.go:731） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4616 | GomokuOnlinePlayerLeaveNotice | HandleLeave（internal/game/gomoku.go:815） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4619 | GomokuOnlinePlayerStartPlayNotice | HandleStartPlay（internal/game/gomoku.go:683） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 4620 | GomokuOnlineSettlementNotice | settleGomoku（internal/game/gomoku.go:894） | `docs/internal/game/social-minigame-and-ability_zh-Hans.md` |

### 5.5 MP 房间状态

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 2418 | MPTeamBeaconNotice | sendMPTeamBeaconNotice（internal/game/mp_room.go:523） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2421 | MPTeamGameModeChangeNotice | HandleGameModeChange（internal/game/mp_room.go:833） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2424 | SceneMPBeaconNotice | sendMPSceneBeaconNotice（internal/game/mp_room.go:532） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2430 | MPBeaconCanStartNotice | SetMemberReady（internal/game/mp_room.go:1318） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2453 | MPTeamDismissNotice | HandleTeamDismiss（internal/game/mp_room.go:1282） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2454 | MPTeamInviteNotice | HandleTeamInvite（internal/game/mp_room.go:1119） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2455 | MPTeamPlayerKickedNotice | HandleTeamKick（internal/game/mp_room.go:1244） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2456 | PlayerNotInMPTeamNotice | sendMPNotInTeamNotice（internal/game/mp_room.go:495） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2458 | MPTeamMemberNotice | mpMemberNotice（internal/game/mp_room.go:333） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2460 | MPTeamRenameNotice | HandleTeamRename（internal/game/mp_room.go:897） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2462 | PlayerMPGameNotice | HandleTeamJoin（internal/game/mp_room.go:1156） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2465 | MPRoomAssignHostNotice | HandleGameStart（internal/game/mp_room.go:1380） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2467 | MPRoomDismissNotice | broadcastMPRoomDismiss（internal/game/mp_room.go:511） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2468 | MPRoomEnterNotice | HandleGameStart（internal/game/mp_room.go:1380） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2504 | MPPlayRoomEventNotice | HandleRoomEvent（internal/game/mp_room.go:1517） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2514 | MPPlayRoomSettlementNotice | settleRoom（internal/game/mp_room.go:1566） | `docs/internal/game/mp-and-photo_zh-Hans.md` |
| 2519 | MPPlayRoomExitNotice | HandleRoomExit（internal/game/mp_room.go:1639） | `docs/internal/game/mp-and-photo_zh-Hans.md` |

### 5.6 世界交互与探索

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1832 | IntervalChangeNotice | pushIntervalNotice（world_dungeon.go:1772-1797） | `docs/internal/game/world-dungeon-explore_zh-Hans.md` |
| 1916 | PlaceCampFireNotice | 无处理器（world_interact.go:494） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1918 | SceneWeatherChangeNotice | SetWeather（internal/game/world_interact.go:753） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1926 | RemoveCampFireNotice | ReleasePlayer（internal/game/world_interact.go:807） | `docs/internal/game/world-interact_zh-Hans.md` |
| 1970 | SendActionNotice | cancelMultiActionPartners（internal/game/engine.go:2286） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2212 | ActionStudyNotice | 无处理器（world_interact.go:722） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2580 | CollectMoonInfoUpdateNotice | 无处理器（world_interact.go:657） | `docs/internal/game/world-interact_zh-Hans.md` |
| 2746 | PlaceMoonSpotNotice | 无处理器（world_interact.go:651） | `docs/internal/game/world-interact_zh-Hans.md` |

### 5.7 家园、生活与宠物

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1368 | LifeProficiencyNotice | pushLifeProficiency（life_skill.go:788） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1374 | FishingResultNotice | finishFishingResult（life_skill.go:1686） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1376 | LifeSkillLevelUpNotice | HandleLifeSkillLevelUp（life_skill.go:1375） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1378 | LifeAchieveNotice | pushLifeAchieves（life_skill.go:813） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1696 | SceneGardenFurnitureUpdateNotice | handlePlaceFurniture（garden.go:461-464） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1698 | SceneGardenFurnitureRemoveNotice | handleTakeOutFurniture（garden.go:558-560） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 1718 | QuestNotice | pushLifeLevelTaskConditions（life_skill.go:992） | `docs/internal/game/garden-life-pet_zh-Hans.md`、`docs/internal/game/progression-and-quest_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1738 | FriendHandleNotice | handleFriendAdd（social_music_ext.go:129） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2006 | ThrowDiceNotice | handleThrowDice（internal/game/life_pet_social.go:773） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2312 | FurnitureItemChangeNotice | pushFurnitureItemPlacedDelta（garden.go:227） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2614 | GardenFurnitureBatchUpdateNotice | handlePlaceFurniture（garden.go:468） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2628 | GardenPlaceCharacterNotice | handleGardenPlaceCharacter（garden.go:1036） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2658 | IntimacyGiftDayCountNotice | handleUseItemFriendIntimacy（social_music_ext.go:279） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 2750 | RoomDecorNotice | handleSetRoomDecor（garden.go:1058） | `docs/internal/game/garden-life-pet_zh-Hans.md` |
| 4538 | PetWarehouseLimitNotice | pushPetWarehouseLimit（life_pet_social.go:333） | `docs/internal/game/garden-life-pet_zh-Hans.md` |

### 5.8 活动与商业化

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1128 | ReceiveMailNotice | sendMailNotice（internal/game/mail_energy.go:180） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2104 | PaySendGoodsNotice | HandleCreatePayOrder（internal/game/commerce_generic.go:382） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2126 | MonthCardNotice | HandleMonthCardReward（internal/game/commerce_generic.go:494） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |
| 2130 | ActivityBattlePassBuyNotice | HandleBattlePassBuyExp（internal/game/commerce_generic.go:576） | `docs/internal/game/activity-and-commerce_zh-Hans.md` |

### 5.9 角色与装备

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1044 | TeamCharExpUpdateNotice | notifyCharacterLevelExp（internal/game/characters.go:656） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 1208 | ServerSceneSyncDataNotice | broadcastScenePlayerUpdate（internal/game/characters.go:1356） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md`、`docs/internal/game/scene-and-sync_zh-Hans.md`、`docs/internal/game/social-minigame-and-ability_zh-Hans.md` |
| 1650 | OutfitPresetUpdateNotice | notifyOutfitPresetUpdate（internal/game/characters.go:1239） | `docs/internal/game/characters-and-equip_zh-Hans.md` |
| 2128 | CharacterBpBuyNotice | notifyCharacterUnlockPayment（internal/game/characters.go:333） | `docs/internal/game/characters-and-equip_zh-Hans.md`、`docs/internal/game/inventory-shop-gacha_zh-Hans.md` |

### 5.10 未发现发送点的 Notice

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1022 | NeedLoginNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1442 | PlayerTagUpdateNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1534 | ForbiddenInfoNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1536 | ClientIFIxGMNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1538 | SpeechRecyclingNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1582 | FlagUnLockRemoveNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1600 | PlayerUnlockFunctionNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1722 | GmNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1754 | GatherSceneLimitRecoveryNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1764 | AchieveFinishNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1880 | PlayerBuffNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1972 | SendActionStudyNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1974 | SendActionAddNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1976 | SendMultipleActionNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1982 | ActivityChangeNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 1988 | PlayerNotInSceneChannelNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2002 | ClapResultNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2008 | ThrowDiceResultNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2012 | PrivateChatOfflineNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2016 | SystemNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2018 | PlayerTiredDropNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2020 | NewQuestionnaireNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2106 | PackNotShowNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2110 | AbyssSeasonNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2140 | ActivityGiftBuyNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2160 | FireworksStartNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2231 | QuestionnaireRemoveNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2232 | ChangeChatChannelNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2251 | ActivityInviteNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2256 | ActivityInviteCountUpdateNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2320 | GameRefreshNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2520 | UploadFGBytesNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2534 | FreezePlayerActionNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2604 | MPGameWeaponUpdateNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2630 | GMRecommendChannelNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2648 | AbyssServerRankNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2738 | RestaurantGameDayNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2742 | MoonQuestGamePlayRewardNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 2760 | DungeonOpenFinalBoxNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4500 | ActivitySandbagNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4508 | ActivitySandbagDropNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4510 | ActivityRecallNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4518 | ActivityKoiNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |
| 4702 | CollapseFailNotice | 无处理器（描述集存在，无 handler） | 无分片文档收录 |

### 5.11 其他模块

| MsgID | 消息名 | 处理位置 | 所属模块文档 |
| --- | --- | --- | --- |
| 1674 | CharacterAppearanceUpdateNotice | handleUpdateCharacterAppearance（internal/game/engine.go:2558） | 无分片文档收录 |
| 1910 | PopEmojiNotice | handlePopEmoji（internal/game/engine.go:2363） | 无分片文档收录 |
| 1936 | ChatMsgNotice | handleSendChatMsg（internal/game/engine.go:2211） | 无分片文档收录 |
| 1980 | SendMultipleActionCompleteNotice | handleMultipleActionAccept（internal/game/engine.go:2342） | 无分片文档收录 |
| 2688 | WishListBuyNotice | handleWishListBuy（internal/game/social_music_ext.go:530） | 无分片文档收录 |

## 6. 按模块反查

| 模块文档 | 负责的 opcode 列表 | 说明 |
| --- | --- | --- |
| `docs/README_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/cmd/entrypoints_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/internal/config-and-store/config_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/internal/config-and-store/store_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/internal/game/activity-and-commerce_zh-Hans.md` | 1013、1014、1051、1052、1053、1054、1121、1122、1125、1126、1128、1400、1485、1486、1621、1622、1623、1624、1720、1984、1990、1994、1995、1996、2101、2102、2104、2121、2122、2124、2126、2130、2131、2132、2138、2151、2152、2170、2171、2252、2253、2254、2255、2263、2264、2301、2302、2303、2304、2305、2306、2307、2308、2309、2310、2521、2522、2531、2532、2535、2536、2571、2572、2573、2574、2634、2635、2636、2637、2638、2695、2696、2731、2732、2733、2734、2735、2736、2739、2740、3001、3002、4501、4502、4503、4504、4511、4512、4513、4514、4515、4516、4519、4520 | 活动、商业化与邮件体力；贡献 94 个去重 opcode |
| `docs/internal/game/characters-and-equip_zh-Hans.md` | 1006、1016、1035、1036、1037、1038、1039、1040、1041、1042、1044、1208、1400、1401、1402、1403、1404、1405、1406、1415、1416、1417、1418、1419、1420、1421、1422、1427、1428、1529、1530、1641、1642、1645、1646、1647、1648、1650、1651、1652、1653、1654、1655、1656、1657、1658、1659、1660、1661、1662、1961、1962、1963、1964、2128 | 角色、装备与时装染色；贡献 55 个去重 opcode |
| `docs/internal/game/engine-and-login_zh-Hans.md` | 1001、1003、1005、1007、1009、1013、1035、1037、1039、1041、1051、1053、1121、1125、1201、1203、1211、1213、1301、1321、1323、1325、1327、1329、1331、1333、1335、1337、1339、1341、1343、1345、1347、1353、1355、1365、1369、1379、1381、1383、1385、1387、1389、1391、1393、1395、1397、1401、1403、1405、1407、1409、1411、1413、1415、1417、1419、1421、1423、1425、1427、1443、1445、1447、1449、1451、1479、1481、1483、1485、1511、1513、1515、1517、1521、1523、1525、1527、1529、1531、1539、1589、1611、1613、1621、1623、1631、1633、1635、1637、1641、1645、1647、1651、1653、1655、1657、1659、1661、1671、1675、1677、1681、1683、1685、1687、1693、1701、1703、1723、1725、1727、1729、1731、1733、1735、1739、1741、1743、1745、1747、1749、1751、1755、1757、1759、1761、1781、1801、1803、1819、1821、1823、1825、1827、1829、1833、1835、1837、1839、1841、1843、1851、1861、1863、1865、1871、1891、1893、1901、1903、1905、1907、1911、1913、1919、1923、1930、1933、1951、1953、1955、1957、1959、1961、1963、1965、1967、1977、1985、1991、1995、1997、1999、2003、2013、2101、2111、2113、2115、2117、2119、2121、2131、2133、2135、2151、2170、2201、2205、2207、2209、2213、2252、2254、2263、2301、2303、2305、2307、2309、2313、2315、2317、2406、2412、2414、2419、2422、2431、2441、2443、2445、2447、2449、2451、2469、2501、2505、2507、2509、2511、2515、2517、2521、2531、2535、2551、2553、2555、2557、2559、2561、2563、2571、2573、2575、2577、2581、2585、2587、2602、2611、2615、2617、2619、2621、2623、2625、2631、2635、2637、2651、2661、2671、2673、2681、2683、2685、2689、2695、2701、2703、2705、2707、2709、2711、2713、2715、2717、2731、2733、2735、2739、2743、2747、2765、3001、4501、4503、4511、4513、4515、4519、4521、4523、4525、4527、4531、4533、4535、4539、4541、4543、4600、4602、4604、4609、4611、4614、4617 | 引擎与登录；贡献 301 个去重 opcode |
| `docs/internal/game/garden-life-pet_zh-Hans.md` | 1201、1202、1365、1366、1368、1369、1370、1374、1376、1378、1379、1380、1381、1382、1383、1384、1385、1386、1387、1388、1389、1390、1391、1392、1393、1394、1395、1396、1397、1398、1681、1682、1683、1684、1685、1686、1687、1688、1693、1694、1696、1698、1718、1727、1728、1729、1730、1731、1732、1733、1734、1735、1736、1738、1739、1740、1781、1782、1919、1920、1922、1965、1966、1999、2000、2003、2004、2006、2205、2206、2312、2315、2316、2507、2508、2509、2510、2511、2512、2611、2612、2614、2615、2616、2617、2618、2619、2620、2621、2622、2623、2624、2625、2626、2628、2651、2652、2658、2747、2748、2750、4531、4532、4533、4534、4535、4536、4538、4539、4540、4541、4542 | 家园、生活技能与宠物社交；贡献 112 个去重 opcode |
| `docs/internal/game/inventory-shop-gacha_zh-Hans.md` | 1010、1202、1208、1355、1356、1400、1443、1444、1445、1446、1447、1448、1449、1450、1675、1676、1677、1678、1680、1706、1959、1960、2128、2207、2208、2301、2302、2303、2304、2305、2306、2307、2308、4543、4544 | 背包、商店与抽卡；贡献 35 个去重 opcode |
| `docs/internal/game/mp-and-photo_zh-Hans.md` | 2304、2306、2406、2407、2412、2413、2414、2415、2418、2419、2420、2421、2422、2423、2424、2430、2431、2432、2441、2442、2443、2444、2445、2446、2447、2448、2449、2450、2451、2452、2453、2454、2455、2456、2458、2460、2462、2465、2467、2468、2469、2470、2501、2502、2504、2505、2506、2514、2515、2516、2517、2518、2519、2551、2552、2553、2554、2555、2556、2557、2558、2559、2560、2561、2562、2563、2564 | 联机游戏厅与摄影分享；贡献 67 个去重 opcode |
| `docs/internal/game/progression-and-quest_zh-Hans.md` | 1423、1424、1425、1426、1479、1480、1481、1482、1483、1484、1718、1720、1723、1724、1725、1726、1755、1756、1757、1758、1759、1760、1761、1762、1803、1804、1861、1862、1863、1864、1865、1866、1891、1892、1893、1894、1984、1985、1986、1991、1992、2133、2134、2135、2136、2601、2602、2603 | 任务、成就、手册与祈愿；贡献 48 个去重 opcode |
| `docs/internal/game/scene-and-sync_zh-Hans.md` | 1007、1008、1016、1201、1202、1203、1206、1208、1213、1214、1352、1871、1872、1922、1938 | 场景与移动同步；贡献 15 个去重 opcode |
| `docs/internal/game/social-minigame-and-ability_zh-Hans.md` | 1208、1385、1386、1611、1612、1613、1614、1616、1631、1632、1633、1634、1635、1636、1637、1638、1718、1720、1723、1724、1725、1726、2671、2672、2673、2674、4600、4601、4602、4603、4604、4605、4606、4607、4608、4609、4610、4611、4612、4613、4614、4615、4616、4617、4618、4619、4620 | 社交、小游戏、分片锁与能力；贡献 47 个去重 opcode |
| `docs/internal/game/world-dungeon-explore_zh-Hans.md` | 1301、1302、1321、1322、1323、1324、1325、1326、1327、1328、1329、1330、1331、1332、1333、1334、1335、1336、1337、1338、1339、1340、1341、1342、1343、1344、1345、1346、1347、1348、1353、1354、1400、1407、1408、1409、1410、1411、1412、1413、1414、1451、1452、1701、1702、1703、1704、1741、1742、1743、1744、1745、1746、1747、1748、1749、1750、1751、1752、1819、1820、1821、1822、1823、1824、1825、1826、1827、1828、1829、1830、1832、1833、1834、1835、1836、1837、1838、1839、1840、1841、1842、1843、1844、1851、1852、1871、1872、1951、1952、1953、1954、1955、1956、1957、1958、1997、1998、2111、2112、2113、2114、2115、2116、2117、2118、2119、2120、2213、2214、2315、2316、2511、2512、2575、2576、2577、2578、2585、2586、2587、2588、2661、2662、2701、2702、2703、2704、2705、2706、2707、2708、2709、2710、2711、2712、2713、2714、2715、2716、2717、2718、4521、4522、4523、4524、4525、4526、4527、4528 | 副本、战斗扩展、深渊与首领挑战；贡献 150 个去重 opcode |
| `docs/internal/game/world-interact_zh-Hans.md` | 1005、1016、1201、1202、1683、1741、1742、1743、1744、1745、1747、1751、1801、1802、1901、1902、1903、1904、1905、1906、1907、1908、1913、1914、1916、1918、1919、1922、1923、1924、1926、1955、1970、2209、2210、2212、2578、2580、2581、2582、2743、2744、2746、2765、2766 | 世界交互与区域；贡献 45 个去重 opcode |
| `docs/internal/gamedata-and-protocoldata/gamedata-core_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/internal/gamedata-and-protocoldata/gamedata-world-life_zh-Hans.md` | 1016、1369、1379、1381、1383、1385、1389、1393、1395、1397、1633、1634、1984、1990、1994、2124、2138、2634 | 活动、生活、星云树与场景表；贡献 18 个去重 opcode |
| `docs/internal/gamedata-and-protocoldata/protocoldata_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/internal/netx-and-dispatch/dispatch-and-http_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/internal/netx-and-dispatch/netx_zh-Hans.md` | 无 | 协议表未收录 opcode |
| `docs/pkg/pkg_zh-Hans.md` | 无 | 协议表未收录 opcode |



## 7. 已确认无处理器的 Opcode

描述集中有 case 的 opcode 共 301 条；其余 432 条中有 383 条能在源码字面量发送点或分片文档协议表中找到处理位置，以下 49 条没有找到路由 case 与发送点

| MsgID | 消息名 | 方向 | 未实现依据 | 说明 |
| --- | --- | --- | --- | --- |
| 1022 | NeedLoginNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1204 | PlayerSceneRecordRsp | 服务端→客户端 | engine.go:2072-2074 | 1203 是单向同步包，处理器明确不回发 1204 |
| 1442 | PlayerTagUpdateNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1534 | ForbiddenInfoNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1536 | ClientIFIxGMNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1538 | SpeechRecyclingNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1582 | FlagUnLockRemoveNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1600 | PlayerUnlockFunctionNotice | 服务端→客户端 | unlock.go:151-157 | 1006 已下发同一份 `unlockFunctions`，登录阶段不再发增量通知；运行期解锁路径可单独发送 |
| 1722 | GmNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1754 | GatherSceneLimitRecoveryNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1764 | AchieveFinishNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1880 | PlayerBuffNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1972 | SendActionStudyNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1974 | SendActionAddNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1976 | SendMultipleActionNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1982 | ActivityChangeNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 1988 | PlayerNotInSceneChannelNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2002 | ClapResultNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2008 | ThrowDiceResultNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2012 | PrivateChatOfflineNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2016 | SystemNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2018 | PlayerTiredDropNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2020 | NewQuestionnaireNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2106 | PackNotShowNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2110 | AbyssSeasonNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2140 | ActivityGiftBuyNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2160 | FireworksStartNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2203 | ClientLogMessageReq | 客户端→服务端 | engine.go:399、engine.go:1041、engine.go:1045 | 客户端日志报文在 `OnPacket` 的日志与兜底分支中被显式排除，game-tcp 不路由该编号 |
| 2204 | ClientLogMessageRsp | 服务端→客户端 | internal/netx/session.go:244 | 日志服响应编号，只在非调试模式日志过滤列表中出现，不属于 game-tcp 路由 |
| 2231 | QuestionnaireRemoveNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2232 | ChangeChatChannelNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2251 | ActivityInviteNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2256 | ActivityInviteCountUpdateNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2320 | GameRefreshNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2520 | UploadFGBytesNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2534 | FreezePlayerActionNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2604 | MPGameWeaponUpdateNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2630 | GMRecommendChannelNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2648 | AbyssServerRankNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2738 | RestaurantGameDayNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2742 | MoonQuestGamePlayRewardNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 2760 | DungeonOpenFinalBoxNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 4500 | ActivitySandbagNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 4508 | ActivitySandbagDropNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 4510 | ActivityRecallNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 4518 | ActivityKoiNotice | 服务端→客户端 | switch msgID 无 case；字面量发送点扫描未命中 | 描述集存在，当前 `internal/game` 未使用该消息 |
| 4700 | CollapseFailReq | 客户端→服务端 | 描述集与导出扫描 | CollapseFail 三连包在描述集存在，源码未检索到对应编号或消息名 |
| 4701 | CollapseFailRsp | 服务端→客户端 | 描述集与导出扫描 | CollapseFail 三连包在描述集存在，源码未检索到对应编号或消息名 |
| 4702 | CollapseFailNotice | 服务端→客户端 | 描述集与导出扫描 | CollapseFail 三连包在描述集存在，源码未检索到对应编号或消息名 |
