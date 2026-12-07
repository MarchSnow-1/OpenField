# Complete Protocol Index

> Source files: `internal/protocol/registry.go`, `internal/dispatch/server.go`, `internal/game/*.go`, the external OFPD container
> Baseline commit: `cfe74e9`
> Last verified: 2026-12-03

## 1. Index Notes



In the current baseline, 301 opcodes have a case in the `switch msgID` of `engine.go`, 644 are listed in shard document protocol tables, and 49 have no routing case or send point found

| Column | Meaning |
| --- | --- |
| MsgID | Protocol message number, digits only; sorted in ascending order |
| Message name | Short message name from the descriptor set; the `Req` / `Rsp` / `Notice` suffixes are kept verbatim |
| Direction | Determined from the message-name suffix and routing location: a `Req` dispatched by `switch msgID` is Client → Server; all others are Server → Client |
| Handling location | For inbound messages, the `handler call (engine.go:case line number)`; for outbound messages, the send function and source line number; when none is found, `No handler (message in descriptor set, no handler found)` |
| Owning module document | Path of the shard document that lists the opcode; when several documents list it, all are shown; when none does, `No shard document entry` |

An outbound message having no inbound handler is expected: the handling location gives the function that constructs or sends the message; when the source location is known but the document does not name the function, `No handler (file.go:line number)` is written; when neither a route nor a send point is found, `No handler (message in descriptor set, no handler found)` is written

Numbering: 303 message names end in `Req`; for these 303, the adjacent number (MsgID+1) exists and ends in `Rsp`, so requests and responses are paired by adjacent numbers. Even-numbered requests also occur (for example 1930 `ChangeChatChannelReq` paired with 1931 and 2406 `MPTeamCreateReq` paired with 2407); the descriptor set is the authority. The descriptor set contains 303 `Rsp` messages and 127 `Notice` messages

Message naming: `Req` denotes a request sent from the client to the server, `Rsp` the server's response to that request, and `Notice` a server-initiated push; all three suffixes are kept verbatim in message names rather than written as "request / response / notification"



## 2. Opcode Range Distribution

| Range | Approximate functional domain | Representative messages | Covering documents |
| --- | --- | --- | --- |
| 1000-1099 | Players (12), characters (8) | 1001 VerifyLoginTokenReq; 1022 NeedLoginNotice; 1054 PlayerEnergyBuyRsp | `docs/internal/game/engine-and-login_en-US.md`(12), `docs/internal/game/characters-and-equip_en-US.md`(11) |
| 1100-1199 | Mail (5) | 1121 GetMailsReq; 1125 OperateMailsReq; 1128 ReceiveMailNotice | `docs/internal/game/activity-and-commerce_en-US.md`(5), `docs/internal/game/engine-and-login_en-US.md`(2) |
| 1200-1299 | Scenes (6), archives (4) | 1201 ChangeSceneChannelReq; 1208 ServerSceneSyncDataNotice; 1214 GetArchiveInfoRsp | `docs/internal/game/scene-and-sync_en-US.md`(7), `docs/internal/game/engine-and-login_en-US.md`(4) |
| 1300-1399 | Dungeons (18), life skills (17) | 1301 ChallengeFriendRankReq; 1353 DungeonSweepReq; 1398 FishingRsp | `docs/internal/game/world-dungeon-explore_en-US.md`(32), `docs/internal/game/engine-and-login_en-US.md`(29) |
| 1400-1499 | Characters (14), equipment (10) | 1400 PackNotice; 1424 PosterIllustrationListRsp; 1486 GetCharacterAchievementBadgeAwardRsp | `docs/internal/game/engine-and-login_en-US.md`(23), `docs/internal/game/characters-and-equip_en-US.md`(17) |
| 1500-1599 | Players (5), rewards (2) | 1511 ChangeNickNameReq; 1527 ChangeWorldLevelReq; 1590 TutorialRsp | `docs/internal/game/engine-and-login_en-US.md`(12), `docs/internal/game/characters-and-equip_en-US.md`(2) |
| 1600-1699 | Appearance (17), abilities (13) | 1600 PlayerUnlockFunctionNotice; 1654 OutfitRandomColorRsp; 1698 SceneGardenFurnitureRemoveNotice | `docs/internal/game/engine-and-login_en-US.md`(25), `docs/internal/game/characters-and-equip_en-US.md`(19) |
| 1700-1799 | Friends (15), achievements (10) | 1701 WeaponInscriptionInlaidReq; 1740 FriendRsp; 1782 SetFriendExtInfoRsp | `docs/internal/game/engine-and-login_en-US.md`(21), `docs/internal/game/garden-life-pet_en-US.md`(16) |
| 1800-1899 | Interval (13), exploration (12) | 1801 SceneSitChairReq; 1838 IntervalQuickRsp; 1894 SupplyBoxRewardRsp | `docs/internal/game/world-dungeon-explore_en-US.md`(29), `docs/internal/game/engine-and-login_en-US.md`(21) |
| 1900-1999 | Actions (12), events (10) | 1901 AreaCloseReq; 1956 CharacterGatherWeaponUpdateRsp; 1999 ClapReq | `docs/internal/game/engine-and-login_en-US.md`(25), `docs/internal/game/world-interact_en-US.md`(19) |
| 2000-2099 | Dice (4), chat (3) | 2000 ClapRsp; 2010 AchieveActionUnLockNotice; 2020 NewQuestionnaireNotice | `docs/internal/game/garden-life-pet_en-US.md`(4), `docs/internal/game/engine-and-login_en-US.md`(2) |
| 2100-2199 | Events (12), abyss (11) | 2101 CreatePayOrderReq; 2124 ActivityGiftDataNotice; 2171 ReportRsp | `docs/internal/game/activity-and-commerce_en-US.md`(15), `docs/internal/game/engine-and-login_en-US.md`(12) |
| 2200-2299 | Invites (6), logs (4) | 2201 ClientLogAuthReq; 2213 CharacterReviveReq; 2264 AccountNameBindingCancelRsp | `docs/internal/game/engine-and-login_en-US.md`(8), `docs/internal/game/activity-and-commerce_en-US.md`(6) |
| 2300-2399 | Generic channels (8), scenes (6) | 2301 GenericGameAReq; 2310 MonthCardRewardRsp; 2320 GameRefreshNotice | `docs/internal/game/activity-and-commerce_en-US.md`(10), `docs/internal/game/engine-and-login_en-US.md`(8) |
| 2400-2499 | MP (40), teams (26) | 2406 MPTeamCreateReq; 2445 MPTeamJoinReq; 2470 MPBeaconPlayerReadyRsp | `docs/internal/game/mp-and-photo_en-US.md`(40), `docs/internal/game/engine-and-login_en-US.md`(13) |
| 2500-2599 | Sharing (14), photo sharing (14) | 2501 MPPlayRoomEventReq; 2553 ChangePhotoShareTitleReq; 2588 BlessTreeUnlockRsp | `docs/internal/game/mp-and-photo_en-US.md`(25), `docs/internal/game/engine-and-login_en-US.md`(24) |
| 2600-2699 | Gardens (16), furniture (13) | 2601 DailyTaskUpdateNotice; 2635 ActivityTurntableDrawReq; 2696 SPOperateRsp | `docs/internal/game/engine-and-login_en-US.md`(20), `docs/internal/game/garden-life-pet_en-US.md`(19) |
| 2700-2799 | Boss rush (18), restaurants (9) | 2701 BossRushInfoReq; 2731 RestaurantGameInfoReq; 2766 SceneSitVehicleRsp | `docs/internal/game/world-dungeon-explore_en-US.md`(18), `docs/internal/game/engine-and-login_en-US.md`(16) |
| 3000-3099 | Events and commerce, login and lobby | 3001 InheritCodeUseReq; 3002 InheritCodeUseRsp | `docs/internal/game/activity-and-commerce_en-US.md`(2), `docs/internal/game/engine-and-login_en-US.md`(1) |
| 4500-4599 | Events (14), pets (11) | 4500 ActivitySandbagNotice; 4523 TreasureIllustrationInfoReq; 4544 ChooseGachaRsp | `docs/internal/game/engine-and-login_en-US.md`(16), `docs/internal/game/activity-and-commerce_en-US.md`(12) |
| 4600-4699 | Gomoku (21), players (18) | 4600 GomokuSinglePlayerRewardReq; 4610 GetGomokuOnlineChessboardRsp; 4620 GomokuOnlineSettlementNotice | `docs/internal/game/social-minigame-and-ability_en-US.md`(21), `docs/internal/game/engine-and-login_en-US.md`(7) |
| 4700-4799 | Present in the descriptor set, not assigned to a specific module in any shard document | 4700 CollapseFailReq; 4701 CollapseFailRsp; 4702 CollapseFailNotice | No shard document |



## 3. Complete Opcode Table



| MsgID | Message name | Direction | Handling location | Owning module document |
| --- | --- | --- | --- | --- |
| 1001 | VerifyLoginTokenReq | Client → Server | e.handleVerifyLoginToken(sess, pkt)(engine.go:438) | `docs/internal/game/engine-and-login_en-US.md` |
| 1002 | VerifyLoginTokenRsp | Server → Client | handleVerifyLoginToken(internal/game/engine.go:1122) | No shard document entry |
| 1003 | PlayerLoginReq | Client → Server | e.handlePlayerLogin(sess, pkt)(engine.go:440) | `docs/internal/game/engine-and-login_en-US.md` |
| 1004 | PlayerLoginRsp | Server → Client | handlePlayerLogin(internal/game/engine.go:1310) | No shard document entry |
| 1005 | PlayerMainDataReq | Client → Server | e.handlePlayerMainData(sess, pkt)(engine.go:442) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1006 | PlayerMainDataRsp | Server → Client | handlePlayerMainData(internal/game/engine.go:1345) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1007 | PlayerPingReq | Client → Server | e.handlePlayerPing(sess, pkt)(engine.go:444) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md` |
| 1008 | PlayerPingRsp | Server → Client | e.handlePlayerPing(engine.go:1707) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1009 | PlayerOfflineReq | Client → Server | e.handlePlayerOffline(sess, pkt)(engine.go:446) | `docs/internal/game/engine-and-login_en-US.md` |
| 1010 | PlayerOfflineRsp | Server → Client | kickSession(inventory.go:82-85) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1013 | GmCodeReq | Client → Server | HandleGmCode(e, sess, pkt)(engine.go:448) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1014 | GmCodeRsp | Server → Client | HandleGmCode(internal/game/commerce_generic.go:284) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1016 | SceneDataNotice | Server → Client | e.enterSceneAndBroadcastAt(engine.go:1647) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-interact_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1022 | NeedLoginNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1035 | CharacterSkillLevelUpReq | Client → Server | e.handleCharacterSkillLevelUp(sess, pkt)(engine.go:450) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1036 | CharacterSkillLevelUpRsp | Server → Client | handleCharacterSkillLevelUp(internal/game/characters.go:1036) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1037 | CharacterStarUpReq | Client → Server | e.handleCharacterStarUp(sess, pkt)(engine.go:452) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1038 | CharacterStarUpRsp | Server → Client | handleCharacterStarUp(internal/game/characters.go:877) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1039 | CharacterLevelUpReq | Client → Server | e.handleCharacterLevelUp(sess, pkt)(engine.go:454) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1040 | CharacterLevelUpRsp | Server → Client | handleCharacterLevelUp(internal/game/characters.go:536) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1041 | CharacterLevelBreakReq | Client → Server | e.handleCharacterLevelBreak(sess, pkt)(engine.go:456) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1042 | CharacterLevelBreakRsp | Server → Client | handleCharacterLevelBreak(internal/game/characters.go:719) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1044 | TeamCharExpUpdateNotice | Server → Client | notifyCharacterLevelExp(internal/game/characters.go:656) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1051 | PlayerEnergyInfoReq | Client → Server | e.handlePlayerEnergyInfo(sess, pkt)(engine.go:458) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1052 | PlayerEnergyInfoRsp | Server → Client | handlePlayerEnergyInfo(internal/game/mail_energy.go:653) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1053 | PlayerEnergyBuyReq | Client → Server | e.handlePlayerEnergyBuy(sess, pkt)(engine.go:460) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1054 | PlayerEnergyBuyRsp | Server → Client | No handler (mail_energy.go:626) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1121 | GetMailsReq | Client → Server | e.handleGetMails(sess, pkt)(engine.go:462) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1122 | GetMailsRsp | Server → Client | handleGetMails(internal/game/mail_energy.go:385) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1125 | OperateMailsReq | Client → Server | e.handleOperateMails(sess, pkt)(engine.go:464) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1126 | OperateMailsRsp | Server → Client | handleOperateMails(internal/game/mail_energy.go:466) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1128 | ReceiveMailNotice | Server → Client | sendMailNotice(internal/game/mail_energy.go:180) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1201 | ChangeSceneChannelReq | Client → Server | e.handleChangeSceneChannel(sess, pkt)(engine.go:466) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1202 | ChangeSceneChannelRsp | Server → Client | handleChangeSceneChannel(engine.go:1939-2037) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1203 | PlayerSceneRecordReq | Client → Server | e.handlePlayerSceneRecord(sess, pkt)(engine.go:2254) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md` |
| 1204 | PlayerSceneRecordRsp | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1206 | PlayerSceneSyncDataNotice | Server → Client | e.buildSceneSyncNoticeBatch(engine.go:2188) / e.buildSceneSyncNoticeBatchOrdered(engine.go:2199) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1208 | ServerSceneSyncDataNotice | Server → Client | broadcastScenePlayerUpdate(internal/game/characters.go:1356) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1211 | SetArchiveInfoReq | Client → Server | e.handleSetArchiveInfo(sess, pkt)(engine.go:470) | `docs/internal/game/engine-and-login_en-US.md` |
| 1212 | SetArchiveInfoRsp | Server → Client | handleSetArchiveInfo(internal/game/engine.go:2599) | No shard document entry |
| 1213 | GetArchiveInfoReq | Client → Server | e.handleGetArchiveInfo(sess, pkt)(engine.go:472) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md` |
| 1214 | GetArchiveInfoRsp | Server → Client | e.handleGetArchiveInfo(engine.go:2614) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1301 | ChallengeFriendRankReq | Client → Server | e.handleChallengeFriendRank(sess, pkt)(engine.go:474) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1302 | ChallengeFriendRankRsp | Server → Client | handleChallengeFriendRank(combat_world_ext.go:533) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1321 | ChallengeStateUpdateReq | Client → Server | e.handleChallengeStateUpdate(sess, pkt)(engine.go:476) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1322 | ChallengeStateUpdateRsp | Server → Client | handleChallengeStateUpdate(combat_world_ext.go:467) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1323 | RiddleStateUpdateReq | Client → Server | e.handleRiddleStateUpdate(sess, pkt)(engine.go:478) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1324 | RiddleStateUpdateRsp | Server → Client | handleRiddleStateUpdate(combat_world_ext.go:523) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1325 | FlagBattleStateUpdateReq | Client → Server | e.handleFlagBattleStateUpdate(sess, pkt)(engine.go:480) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1326 | FlagBattleStateUpdateRsp | Server → Client | handleFlagBattleStateUpdate(combat_world_ext.go:592) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1327 | BattleEncounterStateUpdateReq | Client → Server | e.handleBattleEncounterStateUpdate(sess, pkt)(engine.go:482) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1328 | BattleEncounterStateUpdateRsp | Server → Client | handleBattleEncounterStateUpdate(combat_world_ext.go:639) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1329 | BattleEncounterInfoReq | Client → Server | e.handleBattleEncounterInfo(sess, pkt)(engine.go:484) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1330 | BattleEncounterInfoRsp | Server → Client | handleBattleEncounterInfo(combat_world_ext.go:659) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1331 | DungeonRepeatEnterReq | Client → Server | e.handleDungeonRepeatEnter(sess, pkt)(engine.go:486) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1332 | DungeonRepeatEnterRsp | Server → Client | handleDungeonRepeatEnter(combat_world_ext.go:684) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1333 | DungeonViewReq | Client → Server | e.handleDungeonView(sess, pkt)(engine.go:488) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1334 | DungeonViewRsp | Server → Client | handleDungeonView(world_dungeon.go:2397) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1335 | DungeonEnterReq | Client → Server | e.handleDungeonEnter(sess, pkt)(engine.go:490) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1336 | DungeonEnterRsp | Server → Client | handleDungeonEnter(world_dungeon.go:2450) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1337 | DungeonExitReq | Client → Server | e.handleDungeonExit(sess, pkt)(engine.go:492) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1338 | DungeonExitRsp | Server → Client | handleDungeonExit(world_dungeon.go:2472) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1339 | DungeonFinishReq | Client → Server | e.handleDungeonFinish(sess, pkt)(engine.go:494) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1340 | DungeonFinishRsp | Server → Client | handleDungeonFinish(world_dungeon.go:2510) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1341 | CollectCoinReq | Client → Server | e.handleCollectCoin(sess, pkt)(engine.go:496) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1342 | CollectCoinRsp | Server → Client | handleCollectCoin(world_dungeon.go:2578) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1343 | DungeonTaskFinishRewardReq | Client → Server | e.handleDungeonTaskFinishReward(sess, pkt)(engine.go:498) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1344 | DungeonTaskFinishRewardRsp | Server → Client | handleDungeonTaskFinishReward(combat_world_ext.go:712) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1345 | DungeonStarRewardReq | Client → Server | e.handleDungeonStarReward(sess, pkt)(engine.go:500) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1346 | DungeonStarRewardRsp | Server → Client | handleDungeonStarReward(combat_world_ext.go:736) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1347 | DungeonOperateReq | Client → Server | e.handleDungeonOperate(sess, pkt)(engine.go:502) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1348 | DungeonOperateRsp | Server → Client | handleDungeonOperate(combat_world_ext.go:775) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1352 | PlayerTimeOffsetNotice | Server → Client | e.broadcastTimeSync(engine.go:2660) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1353 | DungeonSweepReq | Client → Server | e.handleDungeonSweep(sess, pkt)(engine.go:504) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1354 | DungeonSweepRsp | Server → Client | handleDungeonSweep(world_dungeon.go:2548) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1355 | ItemSweepReq | Client → Server | e.handleItemSweep(sess, pkt)(engine.go:750) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1356 | ItemSweepRsp | Server → Client | handleItemSweep(inventory.go:886-889) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1365 | GetOneTypeLifePictorialBookCountReq | Client → Server | e.HandlePictorialBookCount(sess, pkt)(engine.go:506) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1366 | GetOneTypeLifePictorialBookCountRsp | Server → Client | HandlePictorialBookCount(life_skill.go:1035) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1368 | LifeProficiencyNotice | Server → Client | pushLifeProficiency(life_skill.go:788) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1369 | GetLifeInfoReq | Client → Server | e.HandleGetLifeInfo(sess, pkt)(engine.go:508) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1370 | GetLifeInfoRsp | Server → Client | HandleGetLifeInfo(life_skill.go:1074) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1374 | FishingResultNotice | Server → Client | finishFishingResult(life_skill.go:1686) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1376 | LifeSkillLevelUpNotice | Server → Client | HandleLifeSkillLevelUp(life_skill.go:1375) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1378 | LifeAchieveNotice | Server → Client | pushLifeAchieves(life_skill.go:813) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1379 | CookingFoodReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1380, gamedata.LifeTypeCooking, "food_id")(engine.go:510) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1380 | CookingFoodRsp | Server → Client | HandleLifeCraft(life_skill.go:1110) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1381 | MakePropReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1382, gamedata.LifeTypeMaking, "make_id")(engine.go:512) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1382 | MakePropRsp | Server → Client | HandleLifeCraft(life_skill.go:1110) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1383 | HandicraftReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1384, gamedata.LifeTypeHandicraft, "handicraft_id")(engine.go:514) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1384 | HandicraftRsp | Server → Client | HandleLifeCraft(life_skill.go:1110) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1385 | SewingReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1386, gamedata.LifeTypeSewing, "Sewing_id")(engine.go:516) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1386 | SewingRsp | Server → Client | HandleLifeCraft(life_skill.go:1110) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1387 | GetLifeAchievementRewardReq | Client → Server | e.HandleLifeAchievementReward(sess, pkt)(engine.go:518) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1388 | GetLifeAchievementRewardRsp | Server → Client | HandleLifeAchievementReward(life_skill.go:1162) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1389 | LifeLeveUpReq | Client → Server | e.HandleLifeLevelUp(sess, pkt)(engine.go:520) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1390 | LifeLeveUpRsp | Server → Client | HandleLifeLevelUp(life_skill.go:1223-1251) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1391 | GetLifeAchieveReq | Client → Server | e.HandleGetLifeAchieve(sess, pkt)(engine.go:522) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1392 | GetLifeAchieveRsp | Server → Client | HandleGetLifeAchieve(life_skill.go:1262) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1393 | LifeSkillLevelUpReq | Client → Server | e.HandleLifeSkillLevelUp(sess, pkt)(engine.go:524) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1394 | LifeSkillLevelUpRsp | Server → Client | HandleLifeSkillLevelUp(life_skill.go:1285-1371) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1395 | GetLifeSkillReq | Client → Server | e.HandleGetLifeSkill(sess, pkt)(engine.go:526) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1396 | GetLifeSkillRsp | Server → Client | HandleGetLifeSkill(life_skill.go:1404) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1397 | FishingReq | Client → Server | e.HandleFishing(sess, pkt)(engine.go:528) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1398 | FishingRsp | Server → Client | sendFishingRsp(life_skill.go:1707) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1400 | PackNotice | Server → Client | GrantItemsBatch(internal/game/inventory.go:703) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1401 | GetWeaponReq | Client → Server | e.handleGetWeapon(sess, pkt)(engine.go:530) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1402 | GetWeaponRsp | Server → Client | handleGetWeapon(internal/game/equipment.go:562) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1403 | GetArmorReq | Client → Server | e.handleGetArmor(sess, pkt)(engine.go:532) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1404 | GetArmorRsp | Server → Client | handleGetArmor(internal/game/equipment.go:587) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1405 | GetPosterReq | Client → Server | e.handleGetPoster(sess, pkt)(engine.go:534) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1406 | GetPosterRsp | Server → Client | handleGetPoster(internal/game/equipment.go:610) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1407 | TempPackItemDropReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1408)(engine.go:536) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1408 | TempPackItemDropRsp | Server → Client | handleTempPackSimple(combat_world_ext.go:783) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1409 | TempPackItemStoreReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1410)(engine.go:538) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1410 | TempPackItemStoreRsp | Server → Client | handleTempPackSimple(combat_world_ext.go:783) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1411 | TempPackSortReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1412)(engine.go:540) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1412 | TempPackSortRsp | Server → Client | handleTempPackSimple(combat_world_ext.go:783) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1413 | TempPackWearEquipReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1414)(engine.go:542) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1414 | TempPackWearEquipRsp | Server → Client | handleTempPackSimple(combat_world_ext.go:783) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1415 | GetAllCharacterEquipReq | Client → Server | e.handleGetAllCharacterEquip(sess, pkt)(engine.go:544) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1416 | GetAllCharacterEquipRsp | Server → Client | handleGetAllCharacterEquip(internal/game/equipment.go:633) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1417 | CharacterEquipUpdateReq | Client → Server | e.handleCharacterEquipUpdate(sess, pkt)(engine.go:546) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1418 | CharacterEquipUpdateRsp | Server → Client | handleCharacterEquipUpdate(internal/game/equipment.go:1011) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1419 | CharacterEquipPresetSwitchReq | Client → Server | e.handleCharacterEquipPresetSwitch(sess, pkt)(engine.go:548) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1420 | CharacterEquipPresetSwitchRsp | Server → Client | handleCharacterEquipPresetSwitch(internal/game/equipment.go:1107) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1421 | PosterStarUpReq | Client → Server | e.handlePosterStarUp(sess, pkt)(engine.go:550) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1422 | PosterStarUpRsp | Server → Client | handlePosterStarUp(internal/game/equipment.go:962) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1423 | PosterIllustrationListReq | Client → Server | e.handlePosterIllustrationList(sess, pkt)(engine.go:552) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1424 | PosterIllustrationListRsp | Server → Client | handlePosterIllustrationList(progression.go:1816) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1425 | PosterIllustrationRewardReq | Client → Server | e.handlePosterIllustrationReward(sess, pkt)(engine.go:554) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1426 | PosterIllustrationRewardRsp | Server → Client | handlePosterIllustrationReward(progression.go:1847) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1427 | LockEquipReq | Client → Server | e.handleLockEquip(sess, pkt)(engine.go:556) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1428 | LockEquipRsp | Server → Client | handleLockEquip(internal/game/equipment.go:661) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1442 | PlayerTagUpdateNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1443 | GachaListReq | Client → Server | e.handleGachaList(sess, pkt)(engine.go:558) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1444 | GachaListRsp | Server → Client | handleGachaList(gacha.go:248-251) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1445 | GachaReq | Client → Server | e.handleGacha(sess, pkt)(engine.go:560) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1446 | GachaRsp | Server → Client | handleGacha(internal/game/gacha.go:441) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1447 | GachaFullPickReq | Client → Server | e.handleGachaFullPick(sess, pkt)(engine.go:562) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1448 | GachaFullPickRsp | Server → Client | handleGachaFullPick(gacha.go:598-643) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1449 | GachaRecordReq | Client → Server | e.handleGachaRecord(sess, pkt)(engine.go:564) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1450 | GachaRecordRsp | Server → Client | handleGachaRecord(gacha.go:681-687) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1451 | GamePlayRewardReq | Client → Server | e.handleGamePlayReward(sess, pkt)(engine.go:566) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1452 | GamePlayRewardRsp | Server → Client | handleGamePlayReward(world_dungeon.go:1201) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1454 | ModuleCloseNotice | Server → Client | pushUnlockAll(internal/game/unlock.go:180) | No shard document entry |
| 1479 | GetCharacterAchievementListReq | Client → Server | e.handleGetCharacterAchievementList(sess, pkt)(engine.go:568) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1480 | GetCharacterAchievementListRsp | Server → Client | handleGetCharacterAchievementList(progression.go:1890) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1481 | GetCharacterAchievementAwardReq | Client → Server | e.handleGetCharacterAchievementAward(sess, pkt)(engine.go:572) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1482 | GetCharacterAchievementAwardRsp | Server → Client | handleGetCharacterAchievementAward(progression.go:1951) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1483 | GetCharacterAchievementUnlockPaymentReq | Client → Server | e.handleGetCharacterAchievementUnlockPayment(sess, pkt)(engine.go:574) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1484 | GetCharacterAchievementUnlockPaymentRsp | Server → Client | handleGetCharacterAchievementUnlockPayment(progression.go:1990) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1485 | GetCharacterAchievementBadgeAwardReq | Client → Server | e.handleCharacterAchievementBadgeAward(sess, pkt)(engine.go:570) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1486 | GetCharacterAchievementBadgeAwardRsp | Server → Client | handleCharacterAchievementBadgeAward(internal/game/ext_routes.go:1335) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1511 | ChangeNickNameReq | Client → Server | e.handleChangeNickName(sess, pkt)(engine.go:576) | `docs/internal/game/engine-and-login_en-US.md` |
| 1512 | ChangeNickNameRsp | Server → Client | handleChangeNickName(internal/game/engine.go:2477) | No shard document entry |
| 1513 | ChangeSignReq | Client → Server | e.handleChangeSign(sess, pkt)(engine.go:578) | `docs/internal/game/engine-and-login_en-US.md` |
| 1514 | ChangeSignRsp | Server → Client | handleChangeSign(internal/game/engine.go:2498) | No shard document entry |
| 1515 | ChangeHeadReq | Client → Server | e.handleChangeHead(sess, pkt)(engine.go:580) | `docs/internal/game/engine-and-login_en-US.md` |
| 1516 | ChangeHeadRsp | Server → Client | handleChangeHead(internal/game/engine.go:2516) | No shard document entry |
| 1517 | ChangePhoneBackgroundReq | Client → Server | e.handleChangePhoneBackground(sess, pkt)(engine.go:582) | `docs/internal/game/engine-and-login_en-US.md` |
| 1518 | ChangePhoneBackgroundRsp | Server → Client | handleChangePhoneBackground(internal/game/profile_ability.go:100) | No shard document entry |
| 1520 | PlayerLevelExpNotice | Server → Client | notifyPlayerLevelExp(internal/game/engine.go:2574) | No shard document entry |
| 1521 | ChangePlayerSexReq | Client → Server | e.handleChangePlayerSex(sess, pkt)(engine.go:584) | `docs/internal/game/engine-and-login_en-US.md` |
| 1522 | ChangePlayerSexRsp | Server → Client | handleChangePlayerSex(internal/game/engine.go:2531) | No shard document entry |
| 1523 | WorldLevelAchieveListReq | Client → Server | e.handleWorldLevelAchieveList(sess, pkt)(engine.go:586) | `docs/internal/game/engine-and-login_en-US.md` |
| 1524 | WorldLevelAchieveListRsp | Server → Client | handleWorldLevelAchieveList(internal/game/profile_ability.go:183) | No shard document entry |
| 1525 | UnlockWorldLevelReq | Client → Server | e.handleUnlockWorldLevel(sess, pkt)(engine.go:588) | `docs/internal/game/engine-and-login_en-US.md` |
| 1526 | UnlockWorldLevelRsp | Server → Client | handleUnlockWorldLevel(internal/game/profile_ability.go:214) | No shard document entry |
| 1527 | ChangeWorldLevelReq | Client → Server | e.handleChangeWorldLevel(sess, pkt)(engine.go:590) | `docs/internal/game/engine-and-login_en-US.md` |
| 1528 | ChangeWorldLevelRsp | Server → Client | handleChangeWorldLevel(internal/game/profile_ability.go:233) | No shard document entry |
| 1529 | UnlockHeadListReq | Client → Server | e.handleUnlockHeadList(sess, pkt)(engine.go:592) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1530 | UnlockHeadListRsp | Server → Client | handleUnlockHeadList(internal/game/characters.go:1386) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1531 | PlayerLevelRewardReq | Client → Server | e.handlePlayerLevelReward(sess, pkt)(engine.go:594) | `docs/internal/game/engine-and-login_en-US.md` |
| 1532 | PlayerLevelRewardRsp | Server → Client | handlePlayerLevelReward(internal/game/profile_ability.go:253) | No shard document entry |
| 1534 | ForbiddenInfoNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1536 | ClientIFIxGMNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1538 | SpeechRecyclingNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1539 | ChangePhoneCaseReq | Client → Server | e.handleChangePhoneCase(sess, pkt)(engine.go:596) | `docs/internal/game/engine-and-login_en-US.md` |
| 1540 | ChangePhoneCaseRsp | Server → Client | handleChangePhoneCase(internal/game/profile_ability.go:115) | No shard document entry |
| 1580 | FlagUnlockAddNotice | Server → Client | pushUnlockAll(internal/game/unlock.go:169) | No shard document entry |
| 1582 | FlagUnLockRemoveNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1589 | TutorialReq | Client → Server | e.handleTutorial(sess, pkt)(engine.go:598) | `docs/internal/game/engine-and-login_en-US.md` |
| 1590 | TutorialRsp | Server → Client | handleTutorial(internal/game/engine.go:2547) | No shard document entry |
| 1600 | PlayerUnlockFunctionNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1611 | PlayerAbilityListReq | Client → Server | e.handlePlayerAbilityList(sess, pkt)(engine.go:600) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1612 | PlayerAbilityListRsp | Server → Client | handlePlayerAbilityList(internal/game/profile_ability.go:299) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1613 | PlayerAbilityLevelUpReq | Client → Server | e.handlePlayerAbilityLevelUp(sess, pkt)(engine.go:602) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1614 | PlayerAbilityLevelUpRsp | Server → Client | handlePlayerAbilityLevelUp(internal/game/profile_ability.go:315) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1616 | PlayerAbilityUnlockNotice | Server → Client | notifyAbilityUnlock(internal/game/profile_ability.go:399) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1621 | PlayerVitalityReq | Client → Server | e.handlePlayerVitality(sess, pkt)(engine.go:604) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1622 | PlayerVitalityRsp | Server → Client | handlePlayerVitality(internal/game/mail_energy.go:669) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1623 | PlayerVitalityBuyReq | Client → Server | e.handlePlayerVitalityBuy(sess, pkt)(engine.go:606) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1624 | PlayerVitalityBuyRsp | Server → Client | No handler (mail_energy.go:616) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1631 | AbilityBadgeListReq | Client → Server | e.handleAbilityBadgeList(sess, pkt)(engine.go:608) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1632 | AbilityBadgeListRsp | Server → Client | handleAbilityBadgeList(internal/game/profile_ability.go:416) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1633 | AbilityBadgePageBoxActiveReq | Client → Server | e.handleAbilityBadgePageBoxActive(sess, pkt)(engine.go:610) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1634 | AbilityBadgePageBoxActiveRsp | Server → Client | handleAbilityBadgePageBoxActive(internal/game/profile_ability.go:479) | `docs/internal/game/social-minigame-and-ability_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1635 | AbilityBadgePageRewardReq | Client → Server | e.handleAbilityBadgePageReward(sess, pkt)(engine.go:612) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1636 | AbilityBadgePageRewardRsp | Server → Client | handleAbilityBadgePageReward(internal/game/profile_ability.go:546) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1637 | AbilityBadgeAchieveRewardReq | Client → Server | e.handleAbilityBadgeAchieveReward(sess, pkt)(engine.go:614) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1638 | AbilityBadgeAchieveRewardRsp | Server → Client | handleAbilityBadgeAchieveReward(internal/game/profile_ability.go:573) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1641 | UpdateTeamReq | Client → Server | e.handleUpdateTeam(sess, pkt)(engine.go:616) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1642 | UpdateTeamRsp | Server → Client | handleUpdateTeam(internal/game/characters.go:520) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1645 | OutfitDyeUnlockIndexReq | Client → Server | e.handleOutfitDyeUnlockIndex(sess, pkt)(engine.go:618) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1646 | OutfitDyeUnlockIndexRsp | Server → Client | handleOutfitDyeUnlockIndex(internal/game/outfit_dye.go:269) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1647 | OutfitDyeReq | Client → Server | e.handleOutfitDye(sess, pkt)(engine.go:620) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1648 | OutfitDyeRsp | Server → Client | handleOutfitDye(internal/game/outfit_dye.go:387) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1650 | OutfitPresetUpdateNotice | Server → Client | notifyOutfitPresetUpdate(internal/game/characters.go:1239) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1651 | OutfitColorantSelectReq | Client → Server | e.handleOutfitColorantSelect(sess, pkt)(engine.go:622) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1652 | OutfitColorantSelectRsp | Server → Client | handleOutfitColorantSelect(internal/game/outfit_dye.go:331) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1653 | OutfitRandomColorReq | Client → Server | e.handleOutfitRandomColor(sess, pkt)(engine.go:624) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1654 | OutfitRandomColorRsp | Server → Client | handleOutfitRandomColor(internal/game/outfit_dye.go:357) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1655 | OutFitDyeSaveReq | Client → Server | e.handleOutFitDyeSave(sess, pkt)(engine.go:626) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1656 | OutFitDyeSaveRsp | Server → Client | handleOutFitDyeSave(internal/game/outfit_dye.go:450) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1657 | OutfitPresetUpdateReq | Client → Server | e.handleOutfitPresetUpdate(sess, pkt)(engine.go:628) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1658 | OutfitPresetUpdateRsp | Server → Client | handleOutfitPresetUpdate(internal/game/characters.go:1124) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1659 | OutfitPresetSwitchReq | Client → Server | e.handleOutfitPresetSwitch(sess, pkt)(engine.go:630) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1660 | OutfitPresetSwitchRsp | Server → Client | handleOutfitPresetSwitch(internal/game/characters.go:1167) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1661 | OutfitHideSwitchReq | Client → Server | e.handleOutfitHideSwitch(sess, pkt)(engine.go:632) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1662 | OutfitHideSwitchRsp | Server → Client | handleOutfitHideSwitch(internal/game/characters.go:1196) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1671 | UpdateCharacterAppearanceReq | Client → Server | e.handleUpdateCharacterAppearance(sess, pkt)(engine.go:634) | `docs/internal/game/engine-and-login_en-US.md` |
| 1672 | UpdateCharacterAppearanceRsp | Server → Client | handleUpdateCharacterAppearance(internal/game/engine.go:2552) | No shard document entry |
| 1674 | CharacterAppearanceUpdateNotice | Server → Client | handleUpdateCharacterAppearance(internal/game/engine.go:2558) | No shard document entry |
| 1675 | ShopInfoReq | Client → Server | e.handleShopInfo(sess, pkt)(engine.go:636) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1676 | ShopInfoRsp | Server → Client | handleShopInfo(shop.go:137-141) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1677 | ShopBuyReq | Client → Server | e.handleShopBuy(sess, pkt)(engine.go:638) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1678 | ShopBuyRsp | Server → Client | handleShopBuy(internal/game/shop.go:177) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1680 | ShopRefreshNotice | Server → Client | handleShopBuy(internal/game/shop.go:251) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1681 | PlaceFurnitureReq | Client → Server | e.handlePlaceFurniture(sess, pkt)(engine.go:640) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1682 | PlaceFurnitureRsp | Server → Client | handlePlaceFurniture(garden.go:443) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1683 | TakeOutFurnitureReq | Client → Server | e.handleTakeOutFurniture(sess, pkt)(engine.go:642) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1684 | TakeOutFurnitureRsp | Server → Client | handleTakeOutFurniture(garden.go:543) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1685 | GetGardenInfoReq | Client → Server | e.handleGetGardenInfo(sess, pkt)(engine.go:644) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1686 | GetGardenInfoRsp | Server → Client | handleGetGardenInfo(garden.go:574) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1687 | SwitchGardenStatusReq | Client → Server | e.handleSwitchGardenStatus(sess, pkt)(engine.go:646) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1688 | SwitchGardenStatusRsp | Server → Client | handleSwitchGardenStatus(garden.go:608) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1693 | DoLikesReq | Client → Server | e.handleDoLikes(sess, pkt)(engine.go:648) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1694 | DoLikesRsp | Server → Client | handleDoLikes(garden.go:660) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1696 | SceneGardenFurnitureUpdateNotice | Server → Client | handlePlaceFurniture(garden.go:461-464) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1698 | SceneGardenFurnitureRemoveNotice | Server → Client | handleTakeOutFurniture(garden.go:558-560) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1701 | WeaponInscriptionInlaidReq | Client → Server | e.handleWeaponInscriptionInlaid(sess, pkt)(engine.go:650) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1702 | WeaponInscriptionInlaidRsp | Server → Client | handleWeaponInscriptionInlaid(combat_world_ext.go:846) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1703 | WeaponInscriptionRemoveReq | Client → Server | e.handleWeaponInscriptionRemove(sess, pkt)(engine.go:652) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1704 | WeaponInscriptionRemoveRsp | Server → Client | handleWeaponInscriptionRemove(combat_world_ext.go:866) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1706 | ShopInitNotice | Server → Client | handlePlayerMainData(internal/game/engine.go:1445) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1718 | QuestNotice | Server → Client | pushLifeLevelTaskConditions(life_skill.go:992) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1720 | AchieveNotice | Server → Client | pushAchievementNotice(internal/game/progression.go:1495) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1722 | GmNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1723 | AcceptQuestReq | Client → Server | e.handleAcceptQuest(sess, pkt)(engine.go:654) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1724 | AcceptQuestRsp | Server → Client | handleAcceptQuest(progression.go:844) | `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1725 | ClaimQuestRewardReq | Client → Server | e.handleQuestClaimDispatch(sess, pkt)(engine.go:656) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1726 | ClaimQuestRewardRsp | Server → Client | handleClaimQuestReward(progression.go:917) | `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1727 | FriendSearchReq | Client → Server | e.handleFriendSearch(sess, pkt)(engine.go:658) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1728 | FriendSearchRsp | Server → Client | handleFriendSearch(life_pet_social.go:554-571) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1729 | FriendAddReq | Client → Server | e.handleFriendAdd(sess, pkt)(engine.go:660) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1730 | FriendAddRsp | Server → Client | handleFriendAdd(social_music_ext.go:99-127) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1731 | FriendDelReq | Client → Server | e.handleFriendDel(sess, pkt)(engine.go:662) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1732 | FriendDelRsp | Server → Client | handleFriendDel(social_music_ext.go:155) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1733 | FriendBlackReq | Client → Server | e.handleFriendBlack(sess, pkt)(engine.go:664) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1734 | FriendBlackRsp | Server → Client | handleFriendBlack(social_music_ext.go:180) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1735 | FriendHandleReq | Client → Server | e.handleFriendHandle(sess, pkt)(engine.go:666) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1736 | FriendHandleRsp | Server → Client | handleFriendHandle(social_music_ext.go:204) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1738 | FriendHandleNotice | Server → Client | handleFriendAdd(social_music_ext.go:129) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1739 | FriendReq | Client → Server | e.handleFriendList(sess, pkt)(engine.go:668) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1740 | FriendRsp | Server → Client | handleFriendList(life_pet_social.go:659) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1741 | CollectingReq | Client → Server | e.handleCollecting(sess, pkt)(engine.go:670) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1742 | CollectingRsp | Server → Client | handleCollecting(world_dungeon.go:893) | `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1743 | CollectionRewardReq | Client → Server | e.handleCollectionReward(sess, pkt)(engine.go:672) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1744 | CollectionRewardRsp | Server → Client | handleCollectionReward(world_dungeon.go:949) | `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1745 | TreasureBoxOpenReq | Client → Server | e.handleTreasureBoxOpen(sess, pkt)(engine.go:674) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1746 | TreasureBoxOpenRsp | Server → Client | handleTreasureBoxOpen(world_dungeon.go:1053) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1747 | TreasureBoxPickupReq | Client → Server | e.handleTreasureBoxPickup(sess, pkt)(engine.go:676) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1748 | TreasureBoxPickupRsp | Server → Client | handleTreasureBoxPickup(world_dungeon.go:1076) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1749 | PickupReq | Client → Server | e.handlePickup(sess, pkt)(engine.go:678) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1750 | PickupRsp | Server → Client | handlePickup(world_dungeon.go:1100) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1751 | GatherReq | Client → Server | e.handleGather(sess, pkt)(engine.go:680) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1752 | GatherRsp | Server → Client | handleGather(world_dungeon.go:1159) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1754 | GatherSceneLimitRecoveryNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1755 | GetAchieveGroupAwardReq | Client → Server | e.handleGetAchieveGroupAward(sess, pkt)(engine.go:682) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1756 | GetAchieveGroupAwardRsp | Server → Client | handleGetAchieveGroupAward(progression.go:1246) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1757 | GetAchieveGroupListReq | Client → Server | e.handleGetAchieveGroupList(sess, pkt)(engine.go:684) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1758 | GetAchieveGroupListRsp | Server → Client | handleGetAchieveGroupList(progression.go:1152) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1759 | GetOneAchieveAwardReq | Client → Server | e.handleGetOneAchieveAward(sess, pkt)(engine.go:686) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1760 | GetOneAchieveAwardRsp | Server → Client | handleGetOneAchieveAward(progression.go:1279) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1761 | GetAchieveOneGroupReq | Client → Server | e.handleGetAchieveOneGroup(sess, pkt)(engine.go:688) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1762 | GetAchieveOneGroupRsp | Server → Client | handleGetAchieveOneGroup(progression.go:1207) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1764 | AchieveFinishNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1781 | SetFriendExtInfoReq | Client → Server | e.handleSetFriendExtInfo(sess, pkt)(engine.go:690) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1782 | SetFriendExtInfoRsp | Server → Client | handleSetFriendExtInfo(social_music_ext.go:225) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1801 | SceneSitChairReq | Client → Server | e.worldInteract.HandleSitChair(e, sess, pkt)(engine.go:692) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1802 | SceneSitChairRsp | Server → Client | sendChairSeatState(internal/game/world_interact.go:246) | `docs/internal/game/world-interact_en-US.md` |
| 1803 | NpcTalkReq | Client → Server | e.handleNpcTalk(sess, pkt)(engine.go:694) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1804 | NpcTalkRsp | Server → Client | handleNpcTalk(progression.go:1024) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1819 | ExploreInitReq | Client → Server | e.handleExploreInit(sess, pkt)(engine.go:696) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1820 | ExploreInitRsp | Server → Client | handleExploreInit(world_dungeon.go:1276) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1821 | ExploreReq | Client → Server | e.handleExploreStart(sess, pkt)(engine.go:698) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1822 | ExploreRsp | Server → Client | handleExploreStart(world_dungeon.go:1313) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1823 | ExploreQuickFinishReq | Client → Server | e.handleExploreQuickFinish(sess, pkt)(engine.go:700) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1824 | ExploreQuickFinishRsp | Server → Client | handleExploreQuickFinish(world_dungeon.go:1356) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1825 | ExploreRewardReq | Client → Server | e.handleExploreReward(sess, pkt)(engine.go:702) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1826 | ExploreRewardRsp | Server → Client | handleExploreReward(world_dungeon.go:1447) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1827 | ExploreCancelReq | Client → Server | e.handleExploreCancel(sess, pkt)(engine.go:704) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1828 | ExploreCancelRsp | Server → Client | handleExploreCancel(world_dungeon.go:1470) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1829 | ExploreCollectRewardReq | Client → Server | e.handleExploreCollectReward(sess, pkt)(engine.go:706) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1830 | ExploreCollectRewardRsp | Server → Client | handleExploreCollectReward(world_dungeon.go:1525) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1832 | IntervalChangeNotice | Server → Client | pushIntervalNotice(world_dungeon.go:1772-1797) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1833 | IntervalStartReq | Client → Server | e.handleIntervalStart(sess, pkt)(engine.go:708) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1834 | IntervalStartRsp | Server → Client | handleIntervalStart(world_dungeon.go:1887) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1835 | IntervalJoinReq | Client → Server | e.handleIntervalJoin(sess, pkt)(engine.go:710) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1836 | IntervalJoinRsp | Server → Client | handleIntervalJoin(world_dungeon.go:2081) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1837 | IntervalQuickReq | Client → Server | e.handleIntervalQuick(sess, pkt)(engine.go:712) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1838 | IntervalQuickRsp | Server → Client | handleIntervalQuick(world_dungeon.go:1969) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1839 | IntervalRewardReq | Client → Server | e.handleIntervalReward(sess, pkt)(engine.go:714) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1840 | IntervalRewardRsp | Server → Client | handleIntervalReward(world_dungeon.go:2203) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1841 | FriendIntervalInitReq | Client → Server | e.handleFriendIntervalInit(sess, pkt)(engine.go:716) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1842 | FriendIntervalInitRsp | Server → Client | handleFriendIntervalInit(world_dungeon.go:2246) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1843 | SelfIntervalInitReq | Client → Server | e.handleSelfIntervalInit(sess, pkt)(engine.go:718) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1844 | SelfIntervalInitRsp | Server → Client | handleSelfIntervalInit(world_dungeon.go:2290) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1851 | MonsterDeadReq | Client → Server | e.handleMonsterDead(sess, pkt)(engine.go:720) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1852 | MonsterDeadRsp | Server → Client | handleMonsterDead(world_dungeon.go:1213) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1861 | ManualListReq | Client → Server | e.handleManualList(sess, pkt)(engine.go:722) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1862 | ManualListRsp | Server → Client | handleManualList(progression.go:1662) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1863 | ManualFlagUnlockReq | Client → Server | e.handleManualFlagUnlock(sess, pkt)(engine.go:724) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1864 | ManualFlagUnlockRsp | Server → Client | handleManualFlagUnlock(progression.go:1694) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1865 | ManualFlagRewardReq | Client → Server | e.handleManualFlagReward(sess, pkt)(engine.go:726) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1866 | ManualFlagRewardRsp | Server → Client | handleManualFlagReward(progression.go:1734) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1871 | SceneProcessListReq | Client → Server | e.handleSceneProcessList(sess, pkt)(engine.go:728) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1872 | SceneProcessListRsp | Server → Client | e.handleSceneProcessList(world_dungeon.go:1252) | `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1880 | PlayerBuffNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1891 | SupplyBoxInfoReq | Client → Server | e.handleSupplyBoxInfo(sess, pkt)(engine.go:730) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1892 | SupplyBoxInfoRsp | Server → Client | handleSupplyBoxInfo(progression.go:1747) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1893 | SupplyBoxRewardReq | Client → Server | e.handleSupplyBoxReward(sess, pkt)(engine.go:732) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1894 | SupplyBoxRewardRsp | Server → Client | handleSupplyBoxReward(progression.go:1783) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1901 | AreaCloseReq | Client → Server | e.handleAreaOperate(sess, pkt)(engine.go:734) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1902 | AreaCloseRsp | Server → Client | No handler (area.go:98) | `docs/internal/game/world-interact_en-US.md` |
| 1903 | AreaUnlockReq | Client → Server | e.handleAreaOperate(sess, pkt)(engine.go:734) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1904 | AreaUnlockRsp | Server → Client | No handler (area.go:98) | `docs/internal/game/world-interact_en-US.md` |
| 1905 | AreaLevelUpReq | Client → Server | e.handleAreaOperate(sess, pkt)(engine.go:734) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1906 | AreaLevelUpRsp | Server → Client | No handler (area.go:98) | `docs/internal/game/world-interact_en-US.md` |
| 1907 | AreaAchieveListReq | Client → Server | e.handleAreaAchieveList(sess, pkt)(engine.go:736) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1908 | AreaAchieveListRsp | Server → Client | handleAreaAchieveList(internal/game/area.go:106) | `docs/internal/game/world-interact_en-US.md` |
| 1910 | PopEmojiNotice | Server → Client | handlePopEmoji(internal/game/engine.go:2363) | No shard document entry |
| 1911 | PopEmojiReq | Client → Server | e.handlePopEmoji(sess, pkt)(engine.go:738) | `docs/internal/game/engine-and-login_en-US.md` |
| 1912 | PopEmojiRsp | Server → Client | handlePopEmoji(internal/game/engine.go:2349) | No shard document entry |
| 1913 | PlaceCampFireReq | Client → Server | e.worldInteract.HandlePlaceCampFire(e, sess, pkt)(engine.go:740) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1914 | PlaceCampFireRsp | Server → Client | HandlePlaceCampFire(internal/game/world_interact.go:471) | `docs/internal/game/world-interact_en-US.md` |
| 1916 | PlaceCampFireNotice | Server → Client | No handler (world_interact.go:494) | `docs/internal/game/world-interact_en-US.md` |
| 1918 | SceneWeatherChangeNotice | Server → Client | SetWeather(internal/game/world_interact.go:753) | `docs/internal/game/world-interact_en-US.md` |
| 1919 | SceneInterActionPlayStatusReq | Client → Server | e.handleSceneInterActionPlayStatus(sess, pkt)(engine.go:742) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1920 | SceneInterActionPlayStatusRsp | Server → Client | handleSceneInterActionPlayStatus(life_pet_social.go:700) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1922 | SceneInterActionPlayStatusNotice | Server → Client | handleSceneInterActionPlayStatus(life_pet_social.go:724) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1923 | RemoveCampFireReq | Client → Server | e.worldInteract.HandleRemoveCampFire(e, sess, pkt)(engine.go:744) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1924 | RemoveCampFireRsp | Server → Client | HandleRemoveCampFire(internal/game/world_interact.go:540) | `docs/internal/game/world-interact_en-US.md` |
| 1926 | RemoveCampFireNotice | Server → Client | ReleasePlayer(internal/game/world_interact.go:807) | `docs/internal/game/world-interact_en-US.md` |
| 1930 | ChangeChatChannelReq | Client → Server | e.handleChangeChatChannel(sess, pkt)(engine.go:746) | `docs/internal/game/engine-and-login_en-US.md` |
| 1931 | ChangeChatChannelRsp | Server → Client | handlePlayerMainData(internal/game/engine.go:1448) | No shard document entry |
| 1933 | SendChatMsgReq | Client → Server | e.handleSendChatMsg(sess, pkt)(engine.go:748) | `docs/internal/game/engine-and-login_en-US.md` |
| 1934 | SendChatMsgRsp | Server → Client | handleSendChatMsg(internal/game/engine.go:2174) | No shard document entry |
| 1936 | ChatMsgNotice | Server → Client | handleSendChatMsg(internal/game/engine.go:2211) | No shard document entry |
| 1938 | ChatMsgRecordInitNotice | Server → Client | e.enterSceneAndBroadcastAt(engine.go:1686) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1940 | ChatUnLockExpressionNotice | Server → Client | pushUnlockAll(internal/game/unlock.go:147) | No shard document entry |
| 1951 | CollectVoiceRegionReq | Client → Server | e.handleCollectVoiceRegion(sess, pkt)(engine.go:752) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1952 | CollectVoiceRegionRsp | Server → Client | handleCollectVoiceRegion(combat_world_ext.go:901) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1953 | CharacterDeadReq | Client → Server | e.handleCharacterDead(sess, pkt)(engine.go:754) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1954 | CharacterDeadRsp | Server → Client | handleCharacterDead(combat_world_ext.go:905) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1955 | CharacterGatherWeaponUpdateReq | Client → Server | e.handleCharacterGatherWeaponUpdate(sess, pkt)(engine.go:756) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1956 | CharacterGatherWeaponUpdateRsp | Server → Client | handleCharacterGatherWeaponUpdate(combat_world_ext.go:922) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1957 | EquipDisassembleReq | Client → Server | e.handleEquipDisassemble(sess, pkt)(engine.go:758) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1958 | EquipDisassembleRsp | Server → Client | handleEquipDisassemble(combat_world_ext.go:1339) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1959 | ItemUseReq | Client → Server | e.handleItemUse(sess, pkt)(engine.go:760) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1960 | ItemUseRsp | Server → Client | handleItemUse(inventory.go:909-941) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1961 | WeaponStrengthReq | Client → Server | e.handleWeaponStrength(sess, pkt)(engine.go:762) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1962 | WeaponStrengthRsp | Server → Client | handleWeaponStrength(internal/game/equipment.go:838) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1963 | ArmorStrengthReq | Client → Server | e.handleArmorStrength(sess, pkt)(engine.go:764) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1964 | ArmorStrengthRsp | Server → Client | handleArmorStrength(internal/game/equipment.go:900) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1965 | OtherPlayerInfoReq | Client → Server | e.handleOtherPlayerInfo(sess, pkt)(engine.go:766) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 1966 | OtherPlayerInfoRsp | Server → Client | handleOtherPlayerInfo(life_pet_social.go:686) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1967 | SendActionReq | Client → Server | e.handleSendAction(sess, pkt)(engine.go:768) | `docs/internal/game/engine-and-login_en-US.md` |
| 1968 | SendActionRsp | Server → Client | handleSendAction(internal/game/engine.go:2294) | No shard document entry |
| 1970 | SendActionNotice | Server → Client | cancelMultiActionPartners(internal/game/engine.go:2286) | `docs/internal/game/world-interact_en-US.md` |
| 1972 | SendActionStudyNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1974 | SendActionAddNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1976 | SendMultipleActionNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1977 | MultipleActionAcceptReq | Client → Server | e.handleMultipleActionAccept(sess, pkt)(engine.go:770) | `docs/internal/game/engine-and-login_en-US.md` |
| 1978 | MultipleActionAcceptRsp | Server → Client | handleMultipleActionAccept(internal/game/engine.go:2319) | No shard document entry |
| 1980 | SendMultipleActionCompleteNotice | Server → Client | handleMultipleActionAccept(internal/game/engine.go:2342) | No shard document entry |
| 1982 | ActivityChangeNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1984 | ActivitySignInDataNotice | Server → Client | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1985 | ActivitySignInReq | Client → Server | e.handleActivitySignIn(sess, pkt)(engine.go:772) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1986 | ActivitySignInRsp | Server → Client | handleActivitySignIn(progression.go:2121) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1988 | PlayerNotInSceneChannelNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1990 | ActivityQuestDataNotice | Server → Client | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1991 | ActivityQuestRewardReq | Client → Server | e.handleActivityQuestReward(sess, pkt)(engine.go:776) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 1992 | ActivityQuestRewardRsp | Server → Client | handleActivityQuestReward(progression.go:2241) | `docs/internal/game/progression-and-quest_en-US.md` |
| 1994 | ActivityRegularDataNotice | Server → Client | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1995 | ActivityRegularRewardReq | Client → Server | e.handleActivityRegularReward(sess, pkt)(engine.go:774) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 1996 | ActivityRegularRewardRsp | Server → Client | handleActivityRegularReward(internal/game/ext_routes.go:1372) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 1997 | GetCollectItemIdsReq | Client → Server | e.handleGetCollectItemIds(sess, pkt)(engine.go:778) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1998 | GetCollectItemIdsRsp | Server → Client | handleGetCollectItemIds(world_dungeon.go:978) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1999 | ClapReq | Client → Server | e.handleClap(sess, pkt)(engine.go:780) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2000 | ClapRsp | Server → Client | handleClap(life_pet_social.go:750) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2002 | ClapResultNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2003 | ThrowDiceReq | Client → Server | e.handleThrowDice(sess, pkt)(engine.go:782) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2004 | ThrowDiceRsp | Server → Client | handleThrowDice(life_pet_social.go:762) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2006 | ThrowDiceNotice | Server → Client | handleThrowDice(internal/game/life_pet_social.go:773) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2008 | ThrowDiceResultNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2010 | AchieveActionUnLockNotice | Server → Client | pushUnlockAll(internal/game/unlock.go:162) | No shard document entry |
| 2012 | PrivateChatOfflineNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2013 | PrivateChatMsgRecordReq | Client → Server | e.handlePrivateChatMsgRecord(sess, pkt)(engine.go:784) | `docs/internal/game/engine-and-login_en-US.md` |
| 2014 | PrivateChatMsgRecordRsp | Server → Client | handlePrivateChatMsgRecord(internal/game/social_music_ext.go:238) | No shard document entry |
| 2016 | SystemNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2018 | PlayerTiredDropNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2020 | NewQuestionnaireNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2101 | CreatePayOrderReq | Client → Server | HandleCreatePayOrder(e, sess, pkt)(engine.go:950) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2102 | CreatePayOrderRsp | Server → Client | HandleCreatePayOrder(internal/game/commerce_generic.go:368) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2104 | PaySendGoodsNotice | Server → Client | HandleCreatePayOrder(internal/game/commerce_generic.go:382) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2106 | PackNotShowNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2110 | AbyssSeasonNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2111 | AbyssInfoReq | Client → Server | e.handleAbyssInfo(sess, pkt)(engine.go:786) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2112 | AbyssInfoRsp | Server → Client | handleAbyssInfo(abyss_bossrush.go:471) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2113 | AbyssQuestRewardReq | Client → Server | e.handleAbyssQuestReward(sess, pkt)(engine.go:788) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2114 | AbyssQuestRewardRsp | Server → Client | handleAbyssQuestReward(abyss_bossrush.go:505) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2115 | AbyssTeamUpdateReq | Client → Server | e.handleAbyssTeamUpdate(sess, pkt)(engine.go:790) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2116 | AbyssTeamUpdateRsp | Server → Client | handleAbyssTeamUpdate(abyss_bossrush.go:530) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2117 | AbyssTeamSwitchReq | Client → Server | e.handleAbyssTeamSwitch(sess, pkt)(engine.go:792) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2118 | AbyssTeamSwitchRsp | Server → Client | handleAbyssTeamSwitch(abyss_bossrush.go:544) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2119 | AbyssFriendRankReq | Client → Server | e.handleAbyssFriendRank(sess, pkt)(engine.go:794) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2120 | AbyssFriendRankRsp | Server → Client | handleAbyssFriendRank(abyss_bossrush.go:551) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2121 | ActivityGiftRewardReq | Client → Server | e.handleActivityGiftReward(sess, pkt)(engine.go:796) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2122 | ActivityGiftRewardRsp | Server → Client | handleActivityGiftReward(internal/game/ext_routes.go:767) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2124 | ActivityGiftDataNotice | Server → Client | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 2126 | MonthCardNotice | Server → Client | HandleMonthCardReward(internal/game/commerce_generic.go:494) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2128 | CharacterBpBuyNotice | Server → Client | notifyCharacterUnlockPayment(internal/game/characters.go:333) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2130 | ActivityBattlePassBuyNotice | Server → Client | HandleBattlePassBuyExp(internal/game/commerce_generic.go:576) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2131 | ActivityBattlePassBuyExpReq | Client → Server | HandleBattlePassBuyExp(e, sess, pkt)(engine.go:952) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2132 | ActivityBattlePassBuyExpRsp | Server → Client | HandleBattlePassBuyExp(internal/game/commerce_generic.go:554) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2133 | GetActivityBattlePassLevelRewardReq | Client → Server | e.handleBattlePassLevelReward(sess, pkt)(engine.go:798) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 2134 | GetActivityBattlePassLevelRewardRsp | Server → Client | handleBattlePassLevelReward(progression.go:2290) | `docs/internal/game/progression-and-quest_en-US.md` |
| 2135 | GetActivityBattlePassQuestRewardReq | Client → Server | e.handleBattlePassQuestReward(sess, pkt)(engine.go:800) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 2136 | GetActivityBattlePassQuestRewardRsp | Server → Client | handleBattlePassQuestReward(progression.go:2343) | `docs/internal/game/progression-and-quest_en-US.md` |
| 2138 | ActivityBattlePassInfoNotice | Server → Client | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 2140 | ActivityGiftBuyNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2151 | UseRedemptionCodeReq | Client → Server | HandleUseRedemptionCode(e, sess, pkt)(engine.go:954) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2152 | UseRedemptionCodeRsp | Server → Client | HandleUseRedemptionCode(internal/game/commerce_generic.go:607) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2160 | FireworksStartNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2170 | ReportReq | Client → Server | e.handleReport(sess, pkt)(engine.go:802) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2171 | ReportRsp | Server → Client | handleReport(internal/game/ext_routes.go:875) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2201 | ClientLogAuthReq | Client → Server | e.handleClientLogAuth(sess, pkt)(engine.go:804) | `docs/internal/game/engine-and-login_en-US.md` |
| 2202 | ClientLogAuthRsp | Server → Client | handleClientLogAuth(internal/game/engine.go:2412) | No shard document entry |
| 2203 | ClientLogMessageReq | Client → Server | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2204 | ClientLogMessageRsp | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2205 | GardenLikeRecordReq | Client → Server | e.handleGardenLikeRecord(sess, pkt)(engine.go:806) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2206 | GardenLikeRecordRsp | Server → Client | handleGardenLikeRecord(garden.go:710) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2207 | OptionalUpPoolItemReq | Client → Server | e.handleOptionalUpPoolItem(sess, pkt)(engine.go:808) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2208 | OptionalUpPoolItemRsp | Server → Client | handleOptionalUpPoolItem(gacha.go:703-741) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2209 | ActionStudyReq | Client → Server | e.worldInteract.HandleActionStudy(e, sess, pkt)(engine.go:956) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 2210 | ActionStudyRsp | Server → Client | HandleActionStudy(internal/game/world_interact.go:718) | `docs/internal/game/world-interact_en-US.md` |
| 2212 | ActionStudyNotice | Server → Client | No handler (world_interact.go:722) | `docs/internal/game/world-interact_en-US.md` |
| 2213 | CharacterReviveReq | Client → Server | e.handleCharacterRevive(sess, pkt)(engine.go:810) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2214 | CharacterReviveRsp | Server → Client | handleCharacterRevive(combat_world_ext.go:1349) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2231 | QuestionnaireRemoveNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2232 | ChangeChatChannelNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2251 | ActivityInviteNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2252 | ActivityInviteRewardClaimReq | Client → Server | e.handleActivityInviteRewardClaim(sess, pkt)(engine.go:914) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2253 | ActivityInviteRewardClaimRsp | Server → Client | handleActivityInviteRewardClaim(internal/game/ext_routes.go:1536) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2254 | InviteCodeUseReq | Client → Server | e.handleInviteCodeUse(sess, pkt)(engine.go:916) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2255 | InviteCodeUseRsp | Server → Client | handleInviteCodeUse(internal/game/ext_routes.go:1578) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2256 | ActivityInviteCountUpdateNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2263 | AccountNameBindingCancelReq | Client → Server | e.handleAccountNameBindingCancel(sess, pkt)(engine.go:918) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2264 | AccountNameBindingCancelRsp | Server → Client | handleAccountNameBindingCancel(internal/game/ext_routes.go:1597) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2301 | GenericGameAReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2302)(engine.go:812) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2302 | GenericGameARsp | Server → Client | replyGeneric(commerce_generic.go:163) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2303 | GenericGameBReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2304)(engine.go:814) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2304 | GenericGameBRsp | Server → Client | genericDurationNotice(commerce_generic.go:725-737) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2305 | GenericSceneAReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2306)(engine.go:816) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2306 | GenericSceneARsp | Server → Client | HandleGeneric(commerce_generic.go:250-251) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2307 | GenericSceneBReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2308)(engine.go:818) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2308 | GenericSceneBRsp | Server → Client | GenericSceneBRspBody(ext_routes.go:1796-1798) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 2309 | MonthCardRewardReq | Client → Server | HandleMonthCardReward(e, sess, pkt)(engine.go:958) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2310 | MonthCardRewardRsp | Server → Client | HandleMonthCardReward(internal/game/commerce_generic.go:464) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2312 | FurnitureItemChangeNotice | Server → Client | pushFurnitureItemPlacedDelta(garden.go:227) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2313 | ChangeIsHideBirthdayReq | Client → Server | e.handleChangeIsHideBirthday(sess, pkt)(engine.go:820) | `docs/internal/game/engine-and-login_en-US.md` |
| 2314 | ChangeIsHideBirthdayRsp | Server → Client | handleChangeIsHideBirthday(internal/game/profile_ability.go:128) | No shard document entry |
| 2315 | TransmitSceneReq | Client → Server | e.handleTransmitScene(sess, pkt)(engine.go:822) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2316 | TransmitSceneRsp | Server → Client | handleTransmitScene(combat_world_ext.go:1358-1369) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2317 | ChangeHideTypeReq | Client → Server | e.handleChangeHideType(sess, pkt)(engine.go:824) | `docs/internal/game/engine-and-login_en-US.md` |
| 2318 | ChangeHideTypeRsp | Server → Client | handleChangeHideType(internal/game/profile_ability.go:142) | No shard document entry |
| 2320 | GameRefreshNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2406 | MPTeamCreateReq | Client → Server | e.mp.HandleTeamCreate(e, sess, pkt)(engine.go:960) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2407 | MPTeamCreateRsp | Server → Client | HandleTeamCreate(internal/game/mp_room.go:695) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2412 | MPSwapCharacterReq | Client → Server | e.mp.HandleSwapCharacter(e, sess, pkt)(engine.go:962) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2413 | MPSwapCharacterRsp | Server → Client | HandleSwapCharacter(internal/game/mp_room.go:809) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2414 | MPBeaconActionReq | Client → Server | e.mp.HandleBeaconAction(e, sess, pkt)(engine.go:964) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2415 | MPBeaconActionRsp | Server → Client | HandleBeaconAction(internal/game/mp_room.go:940) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2418 | MPTeamBeaconNotice | Server → Client | sendMPTeamBeaconNotice(internal/game/mp_room.go:523) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2419 | MPTeamGameModeChangeReq | Client → Server | e.mp.HandleGameModeChange(e, sess, pkt)(engine.go:966) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2420 | MPTeamGameModeChangeRsp | Server → Client | HandleGameModeChange(internal/game/mp_room.go:833) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2421 | MPTeamGameModeChangeNotice | Server → Client | HandleGameModeChange(internal/game/mp_room.go:833) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2422 | MPTeamInfoReq | Client → Server | e.mp.HandleTeamInfo(e, sess, pkt)(engine.go:968) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2423 | MPTeamInfoRsp | Server → Client | HandleTeamInfo(internal/game/mp_room.go:874) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2424 | SceneMPBeaconNotice | Server → Client | sendMPSceneBeaconNotice(internal/game/mp_room.go:532) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2430 | MPBeaconCanStartNotice | Server → Client | SetMemberReady(internal/game/mp_room.go:1318) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2431 | MPGameStartReq | Client → Server | e.mp.HandleGameStart(e, sess, pkt)(engine.go:970) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2432 | MPGameStartRsp | Server → Client | HandleGameStart(internal/game/mp_room.go:1380) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2441 | MPTeamRenameReq | Client → Server | e.mp.HandleTeamRename(e, sess, pkt)(engine.go:972) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2442 | MPTeamRenameRsp | Server → Client | HandleTeamRename(internal/game/mp_room.go:897) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2443 | MPTeamInviteReq | Client → Server | e.mp.HandleTeamInvite(e, sess, pkt)(engine.go:974) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2444 | MPTeamInviteRsp | Server → Client | HandleTeamInvite(internal/game/mp_room.go:1119) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2445 | MPTeamJoinReq | Client → Server | e.mp.HandleTeamJoin(e, sess, pkt)(engine.go:976) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2446 | MPTeamJoinRsp | Server → Client | HandleTeamJoin(internal/game/mp_room.go:1156) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2447 | MPTeamQuitReq | Client → Server | e.mp.HandleTeamQuit(e, sess, pkt)(engine.go:978) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2448 | MPTeamQuitRsp | Server → Client | HandleTeamQuit(internal/game/mp_room.go:1212) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2449 | MPTeamKickMemberReq | Client → Server | e.mp.HandleTeamKick(e, sess, pkt)(engine.go:980) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2450 | MPTeamKickMemberRsp | Server → Client | HandleTeamKick(internal/game/mp_room.go:1244) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2451 | MPTeamDismissReq | Client → Server | e.mp.HandleTeamDismiss(e, sess, pkt)(engine.go:982) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2452 | MPTeamDismissRsp | Server → Client | HandleTeamDismiss(internal/game/mp_room.go:1282) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2453 | MPTeamDismissNotice | Server → Client | HandleTeamDismiss(internal/game/mp_room.go:1282) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2454 | MPTeamInviteNotice | Server → Client | HandleTeamInvite(internal/game/mp_room.go:1119) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2455 | MPTeamPlayerKickedNotice | Server → Client | HandleTeamKick(internal/game/mp_room.go:1244) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2456 | PlayerNotInMPTeamNotice | Server → Client | sendMPNotInTeamNotice(internal/game/mp_room.go:495) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2458 | MPTeamMemberNotice | Server → Client | mpMemberNotice(internal/game/mp_room.go:333) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2460 | MPTeamRenameNotice | Server → Client | HandleTeamRename(internal/game/mp_room.go:897) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2462 | PlayerMPGameNotice | Server → Client | HandleTeamJoin(internal/game/mp_room.go:1156) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2465 | MPRoomAssignHostNotice | Server → Client | HandleGameStart(internal/game/mp_room.go:1380) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2467 | MPRoomDismissNotice | Server → Client | broadcastMPRoomDismiss(internal/game/mp_room.go:511) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2468 | MPRoomEnterNotice | Server → Client | HandleGameStart(internal/game/mp_room.go:1380) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2469 | MPBeaconPlayerReadyReq | Client → Server | e.mp.HandleBeaconReady(e, sess, pkt)(engine.go:984) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2470 | MPBeaconPlayerReadyRsp | Server → Client | HandleBeaconReady(internal/game/mp_room.go:1366) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2501 | MPPlayRoomEventReq | Client → Server | e.mp.HandleRoomEvent(e, sess, pkt)(engine.go:986) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2502 | MPPlayRoomEventRsp | Server → Client | HandleRoomEvent(internal/game/mp_room.go:1517) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2504 | MPPlayRoomEventNotice | Server → Client | HandleRoomEvent(internal/game/mp_room.go:1517) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2505 | MPPlayRoomReadyReq | Client → Server | e.mp.HandleRoomReady(e, sess, pkt)(engine.go:988) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2506 | MPPlayRoomReadyRsp | Server → Client | HandleRoomReady(internal/game/mp_room.go:1496) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2507 | HandingFurnitureReq | Client → Server | e.handleHandingFurniture(sess, pkt)(engine.go:826) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2508 | HandingFurnitureRsp | Server → Client | handleHandingFurniture(garden.go:765) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2509 | TakeOutHandingFurnitureReq | Client → Server | e.handleTakeOutHandingFurniture(sess, pkt)(engine.go:828) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2510 | TakeOutHandingFurnitureRsp | Server → Client | handleTakeOutHandingFurniture(garden.go:801) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2511 | SceneTransmitReq | Client → Server | e.handleSceneTransmit(sess, pkt)(engine.go:830) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2512 | SceneTransmitRsp | Server → Client | handleSceneTransmit(combat_world_ext.go:1379-1391) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2514 | MPPlayRoomSettlementNotice | Server → Client | settleRoom(internal/game/mp_room.go:1566) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2515 | MPPlayRoomRewardInfoReq | Client → Server | e.mp.HandleRoomRewardInfo(e, sess, pkt)(engine.go:990) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2516 | MPPlayRoomRewardInfoRsp | Server → Client | HandleRoomRewardInfo(internal/game/mp_room.go:1614) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2517 | MPPlayRoomExitReq | Client → Server | e.mp.HandleRoomExit(e, sess, pkt)(engine.go:992) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2518 | MPPlayRoomExitRsp | Server → Client | HandleRoomExit(internal/game/mp_room.go:1639) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2519 | MPPlayRoomExitNotice | Server → Client | HandleRoomExit(internal/game/mp_room.go:1639) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2520 | UploadFGBytesNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2521 | UploadFGBytesReq | Client → Server | e.handleUploadFGBytes(sess, pkt)(engine.go:994) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2522 | UploadFGBytesRsp | Server → Client | handleUploadFGBytes(internal/game/ext_routes.go:753) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2531 | BuyGameCoinReq | Client → Server | e.handleBuyGameCoin(sess, pkt)(engine.go:996) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2532 | BuyGameCoinRsp | Server → Client | handleBuyGameCoin(internal/game/ext_routes.go:890) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2534 | FreezePlayerActionNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2535 | UnfreezePlayerActionReq | Client → Server | e.handleUnfreezePlayerAction(sess, pkt)(engine.go:998) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2536 | UnfreezePlayerActionRsp | Server → Client | handleUnfreezePlayerAction(internal/game/ext_routes.go:1609) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2551 | UploadPhotoShareReq | Client → Server | e.photos.HandleUpload(e, sess, pkt)(engine.go:1000) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2552 | UploadPhotoShareRsp | Server → Client | HandleUpload(internal/game/photo_share.go:524) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2553 | ChangePhotoShareTitleReq | Client → Server | e.photos.HandleChangeTitle(e, sess, pkt)(engine.go:1002) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2554 | ChangePhotoShareTitleRsp | Server → Client | HandleChangeTitle(internal/game/photo_share.go:607) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2555 | PhotoShareSearchReq | Client → Server | e.photos.HandleSearch(e, sess, pkt)(engine.go:1004) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2556 | PhotoShareSearchRsp | Server → Client | HandleSearch(internal/game/photo_share.go:677) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2557 | PhotoShareDetailReq | Client → Server | e.photos.HandleDetail(e, sess, pkt)(engine.go:1006) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2558 | PhotoShareDetailRsp | Server → Client | HandleDetail(internal/game/photo_share.go:802) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2559 | OperatePhotoShareReq | Client → Server | e.photos.HandleOperate(e, sess, pkt)(engine.go:1008) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2560 | OperatePhotoShareRsp | Server → Client | HandleOperate(internal/game/photo_share.go:826) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2561 | PhotoShareCopyFashionDyeReq | Client → Server | e.photos.HandleCopyFashionDye(e, sess, pkt)(engine.go:1010) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2562 | PhotoShareCopyFashionDyeRsp | Server → Client | HandleCopyFashionDye(internal/game/photo_share.go:888) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2563 | PhotoSharePaymentAddUploadGridReq | Client → Server | e.photos.HandleAddUploadGrid(e, sess, pkt)(engine.go:1012) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/mp-and-photo_en-US.md` |
| 2564 | PhotoSharePaymentAddUploadGridRsp | Server → Client | HandleAddUploadGrid(internal/game/photo_share.go:910) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2571 | GetExpressAddressReq | Client → Server | e.handleGetExpressAddress(sess, pkt)(engine.go:832) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2572 | GetExpressAddressRsp | Server → Client | handleGetExpressAddress(internal/game/ext_routes.go:947) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2573 | UploadExpressAddressReq | Client → Server | e.handleUploadExpressAddress(sess, pkt)(engine.go:834) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2574 | UploadExpressAddressRsp | Server → Client | handleUploadExpressAddress(internal/game/ext_routes.go:925) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2575 | CollectMoonReq | Client → Server | e.handleCollectMoon(sess, pkt)(engine.go:836) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2576 | CollectMoonRsp | Server → Client | handleCollectMoon(world_dungeon.go:2621) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2577 | GetCollectMoonInfoReq | Client → Server | e.handleGetCollectMoonInfo(sess, pkt)(engine.go:838) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2578 | GetCollectMoonInfoRsp | Server → Client | handleGetCollectMoonInfo(world_dungeon.go:2638) | `docs/internal/game/world-dungeon-explore_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 2580 | CollectMoonInfoUpdateNotice | Server → Client | No handler (world_interact.go:657) | `docs/internal/game/world-interact_en-US.md` |
| 2581 | EmotionMoonInteractReq | Client → Server | e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt)(engine.go:1014) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 2582 | EmotionMoonInteractRsp | Server → Client | HandleEmotionMoonInteract(internal/game/world_interact.go:678) | `docs/internal/game/world-interact_en-US.md` |
| 2584 | BlessTreeNotice | Server → Client | pushUnlockAll(internal/game/unlock.go:176) | No shard document entry |
| 2585 | BlessTreeReq | Client → Server | e.handleBlessTree(sess, pkt)(engine.go:840) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2586 | BlessTreeRsp | Server → Client | handleBlessTree(world_dungeon.go:2690) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2587 | BlessTreeUnlockReq | Client → Server | e.handleBlessTreeUnlock(sess, pkt)(engine.go:842) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2588 | BlessTreeUnlockRsp | Server → Client | handleBlessTreeUnlock(world_dungeon.go:2781) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2601 | DailyTaskUpdateNotice | Server → Client | handlePlayerMainData(internal/game/engine.go:1446) | `docs/internal/game/progression-and-quest_en-US.md` |
| 2602 | DailyTaskExchangeReq | Client → Server | e.handleDailyTaskExchange(sess, pkt)(engine.go:844) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md` |
| 2603 | DailyTaskExchangeRsp | Server → Client | handleDailyTaskExchange(progression.go:1133) | `docs/internal/game/progression-and-quest_en-US.md` |
| 2604 | MPGameWeaponUpdateNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2611 | GardenFurnitureRemoveAllReq | Client → Server | e.handleGardenFurnitureRemoveAll(sess, pkt)(engine.go:846) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2612 | GardenFurnitureRemoveAllRsp | Server → Client | handleGardenFurnitureRemoveAll(garden.go:815) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2614 | GardenFurnitureBatchUpdateNotice | Server → Client | handlePlaceFurniture(garden.go:468) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2615 | GardenFurnitureSaveReq | Client → Server | e.handleGardenFurnitureSave(sess, pkt)(engine.go:848) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2616 | GardenFurnitureSaveRsp | Server → Client | handleGardenFurnitureSave(garden.go:846) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2617 | GardenFurnitureApplySchemeReq | Client → Server | e.handleGardenFurnitureApplyScheme(sess, pkt)(engine.go:850) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2618 | GardenFurnitureApplySchemeRsp | Server → Client | handleGardenFurnitureApplyScheme(garden.go:877) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2619 | GardenSchemeFurnitureListReq | Client → Server | e.handleGardenSchemeFurnitureList(sess, pkt)(engine.go:852) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2620 | GardenSchemeFurnitureListRsp | Server → Client | handleGardenSchemeFurnitureList(garden.go:900) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2621 | GardenFurnitureSchemeSetNameReq | Client → Server | e.handleGardenFurnitureSchemeSetName(sess, pkt)(engine.go:854) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2622 | GardenFurnitureSchemeSetNameRsp | Server → Client | handleGardenFurnitureSchemeSetName(garden.go:922) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2623 | GardenFurnitureSchemeReq | Client → Server | e.handleGardenFurnitureScheme(sess, pkt)(engine.go:856) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2624 | GardenFurnitureSchemeRsp | Server → Client | handleGardenFurnitureScheme(garden.go:936) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2625 | GardenPlaceCharacterReq | Client → Server | e.handleGardenPlaceCharacter(sess, pkt)(engine.go:858) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2626 | GardenPlaceCharacterRsp | Server → Client | handleGardenPlaceCharacter(garden.go:1023) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2628 | GardenPlaceCharacterNotice | Server → Client | handleGardenPlaceCharacter(garden.go:1036) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2630 | GMRecommendChannelNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2631 | UpdatePlayerAppearanceReq | Client → Server | e.handleUpdatePlayerAppearance(sess, pkt)(engine.go:864) | `docs/internal/game/engine-and-login_en-US.md` |
| 2632 | UpdatePlayerAppearanceRsp | Server → Client | handleUpdatePlayerAppearance(internal/game/engine.go:2720) | No shard document entry |
| 2634 | ActivityTurntableDataNotice | Server → Client | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 2635 | ActivityTurntableDrawReq | Client → Server | e.handleActivityTurntableDraw(sess, pkt)(engine.go:860) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2636 | ActivityTurntableDrawRsp | Server → Client | handleActivityTurntableDraw(internal/game/ext_routes.go:969) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2637 | ActivityTurntableRecordReq | Client → Server | e.handleActivityTurntableRecord(sess, pkt)(engine.go:862) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2638 | ActivityTurntableRecordRsp | Server → Client | handleActivityTurntableRecord(internal/game/ext_routes.go:1093) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2648 | AbyssServerRankNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2651 | UseItemFriendIntimacyReq | Client → Server | e.handleUseItemFriendIntimacy(sess, pkt)(engine.go:866) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2652 | UseItemFriendIntimacyRsp | Server → Client | handleUseItemFriendIntimacy(social_music_ext.go:272) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2658 | IntimacyGiftDayCountNotice | Server → Client | handleUseItemFriendIntimacy(social_music_ext.go:279) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2661 | AbyssAllServerRankReq | Client → Server | e.handleAbyssAllServerRank(sess, pkt)(engine.go:868) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2662 | AbyssAllServerRankRsp | Server → Client | handleAbyssAllServerRank(abyss_bossrush.go:558) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2671 | ChangeMusicalItemReq | Client → Server | e.handleChangeMusicalItem(sess, pkt)(engine.go:870) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 2672 | ChangeMusicalItemRsp | Server → Client | handleChangeMusicalItem(internal/game/social_music_ext.go:337) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 2673 | PlayMusicNoteReq | Client → Server | e.handlePlayMusicNote(sess, pkt)(engine.go:872) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 2674 | PlayMusicNoteRsp | Server → Client | handlePlayMusicNote(internal/game/social_music_ext.go:385) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 2681 | WishListOperateReq | Client → Server | e.handleWishListOperate(sess, pkt)(engine.go:874) | `docs/internal/game/engine-and-login_en-US.md` |
| 2682 | WishListOperateRsp | Server → Client | handleWishListOperate(internal/game/social_music_ext.go:460) | No shard document entry |
| 2683 | WishListByShopIdReq | Client → Server | e.handleWishListByShopID(sess, pkt)(engine.go:876) | `docs/internal/game/engine-and-login_en-US.md` |
| 2684 | WishListByShopIdRsp | Server → Client | handleWishListByShopID(internal/game/social_music_ext.go:466) | No shard document entry |
| 2685 | WishListByFriendIdReq | Client → Server | e.handleWishListByFriendID(sess, pkt)(engine.go:878) | `docs/internal/game/engine-and-login_en-US.md` |
| 2686 | WishListByFriendIdRsp | Server → Client | handleWishListByFriendID(internal/game/social_music_ext.go:489) | No shard document entry |
| 2688 | WishListBuyNotice | Server → Client | handleWishListBuy(internal/game/social_music_ext.go:530) | No shard document entry |
| 2689 | WishListBuyReq | Client → Server | e.handleWishListBuy(sess, pkt)(engine.go:880) | `docs/internal/game/engine-and-login_en-US.md` |
| 2690 | WishListBuyRsp | Server → Client | handleWishListBuy(internal/game/social_music_ext.go:527) | No shard document entry |
| 2695 | SPOperateReq | Client → Server | e.handleSPOperate(sess, pkt)(engine.go:882) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2696 | SPOperateRsp | Server → Client | handleSPOperate(internal/game/ext_routes.go:1630) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2701 | BossRushInfoReq | Client → Server | e.handleBossRushInfo(sess, pkt)(engine.go:884) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2702 | BossRushInfoRsp | Server → Client | handleBossRushInfo(abyss_bossrush.go:598) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2703 | BossRushStartChallengeReq | Client → Server | e.handleBossRushStartChallenge(sess, pkt)(engine.go:886) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2704 | BossRushStartChallengeRsp | Server → Client | handleBossRushStartChallenge(abyss_bossrush.go:633) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2705 | BossRushEnterStageReq | Client → Server | e.handleBossRushEnterStage(sess, pkt)(engine.go:888) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2706 | BossRushEnterStageRsp | Server → Client | handleBossRushEnterStage(abyss_bossrush.go:690) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2707 | BossRushStartBattleReq | Client → Server | e.handleBossRushStartBattle(sess, pkt)(engine.go:890) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2708 | BossRushStartBattleRsp | Server → Client | handleBossRushStartBattle(abyss_bossrush.go:712) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2709 | BossRushLeaveStageReq | Client → Server | e.handleBossRushLeaveStage(sess, pkt)(engine.go:892) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2710 | BossRushLeaveStageRsp | Server → Client | handleBossRushLeaveStage(abyss_bossrush.go:767) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2711 | BossRushFriendRankReq | Client → Server | e.handleBossRushFriendRank(sess, pkt)(engine.go:894) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2712 | BossRushFriendRankRsp | Server → Client | handleBossRushFriendRank(abyss_bossrush.go:778) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2713 | BossRushFriendDetailReq | Client → Server | e.handleBossRushFriendDetail(sess, pkt)(engine.go:896) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2714 | BossRushFriendDetailRsp | Server → Client | handleBossRushFriendDetail(abyss_bossrush.go:788) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2715 | BossRushTerminateChallengeReq | Client → Server | e.handleBossRushTerminateChallenge(sess, pkt)(engine.go:898) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2716 | BossRushTerminateChallengeRsp | Server → Client | handleBossRushTerminateChallenge(abyss_bossrush.go:798) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2717 | BossRushQuestRewardReq | Client → Server | e.handleBossRushQuestReward(sess, pkt)(engine.go:900) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2718 | BossRushQuestRewardRsp | Server → Client | handleBossRushQuestReward(abyss_bossrush.go:828) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 2731 | RestaurantGameInfoReq | Client → Server | e.handleRestaurantGameInfo(sess, pkt)(engine.go:902) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2732 | RestaurantGameInfoRsp | Server → Client | handleRestaurantGameInfo(internal/game/ext_routes.go:1122) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2733 | RestaurantGameOperateReq | Client → Server | e.handleRestaurantGameOperate(sess, pkt)(engine.go:904) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2734 | RestaurantGameOperateRsp | Server → Client | handleRestaurantGameOperate(internal/game/ext_routes.go:1142) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2735 | RestaurantGameEatReq | Client → Server | e.handleRestaurantGameEat(sess, pkt)(engine.go:906) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2736 | RestaurantGameEatRsp | Server → Client | handleRestaurantGameEat(internal/game/ext_routes.go:1211) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2738 | RestaurantGameDayNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2739 | RestaurantGameQuestRewardReq | Client → Server | e.handleRestaurantGameQuestReward(sess, pkt)(engine.go:908) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 2740 | RestaurantGameQuestRewardRsp | Server → Client | handleRestaurantGameQuestReward(internal/game/ext_routes.go:1287) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2742 | MoonQuestGamePlayRewardNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2743 | PlaceMoonSpotReq | Client → Server | e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt)(engine.go:1016) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 2744 | PlaceMoonSpotRsp | Server → Client | HandlePlaceMoonSpot(internal/game/world_interact.go:647) | `docs/internal/game/world-interact_en-US.md` |
| 2746 | PlaceMoonSpotNotice | Server → Client | No handler (world_interact.go:651) | `docs/internal/game/world-interact_en-US.md` |
| 2747 | SetRoomDecorReq | Client → Server | e.handleSetRoomDecor(sess, pkt)(engine.go:910) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 2748 | SetRoomDecorRsp | Server → Client | handleSetRoomDecor(garden.go:1057) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2750 | RoomDecorNotice | Server → Client | handleSetRoomDecor(garden.go:1058) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2760 | DungeonOpenFinalBoxNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2765 | SceneSitVehicleReq | Client → Server | e.worldInteract.HandleSitVehicle(e, sess, pkt)(engine.go:912) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 2766 | SceneSitVehicleRsp | Server → Client | sendVehicleSeatState(internal/game/world_interact.go:267) | `docs/internal/game/world-interact_en-US.md` |
| 3001 | InheritCodeUseReq | Client → Server | HandleInheritCodeUse(e, sess, pkt)(engine.go:1018) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 3002 | InheritCodeUseRsp | Server → Client | HandleInheritCodeUse(internal/game/commerce_generic.go:649) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4500 | ActivitySandbagNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4501 | ActivitySandbagRewardReq | Client → Server | e.handleActivitySandbagReward(sess, pkt)(engine.go:920) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 4502 | ActivitySandbagRewardRsp | Server → Client | handleActivitySandbagReward(internal/game/ext_routes.go:1689) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4503 | ActivitySandbagHitReq | Client → Server | e.handleActivitySandbagHit(sess, pkt)(engine.go:922) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 4504 | ActivitySandbagHitRsp | Server → Client | handleActivitySandbagHit(internal/game/ext_routes.go:1670) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4508 | ActivitySandbagDropNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4510 | ActivityRecallNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4511 | ActivityRecallRewardClaimReq | Client → Server | e.handleActivityRecallRewardClaim(sess, pkt)(engine.go:924) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 4512 | ActivityRecallRewardClaimRsp | Server → Client | handleActivityRecallRewardClaim(internal/game/ext_routes.go:1560) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4513 | RecallCodeUseReq | Client → Server | HandleRecallCodeUse(e, sess, pkt)(engine.go:1020) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 4514 | RecallCodeUseRsp | Server → Client | HandleRecallCodeUse(internal/game/commerce_generic.go:691) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4515 | ActivityUploadWishTxtReq | Client → Server | e.handleActivityUploadWishTxt(sess, pkt)(engine.go:926) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 4516 | ActivityUploadWishTxtRsp | Server → Client | handleActivityUploadWishTxt(internal/game/ext_routes.go:1715) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4518 | ActivityKoiNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4519 | ActivityKoiUseItemReq | Client → Server | e.handleActivityKoiUseItem(sess, pkt)(engine.go:928) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/engine-and-login_en-US.md` |
| 4520 | ActivityKoiUseItemRsp | Server → Client | handleActivityKoiUseItem(internal/game/ext_routes.go:1737) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 4521 | TreasureDigReq | Client → Server | e.handleTreasureDig(sess, pkt)(engine.go:930) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4522 | TreasureDigRsp | Server → Client | handleTreasureDig(combat_world_ext.go:1454) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4523 | TreasureIllustrationInfoReq | Client → Server | e.handleTreasureIllustrationInfo(sess, pkt)(engine.go:932) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4524 | TreasureIllustrationInfoRsp | Server → Client | handleTreasureIllustrationInfo(combat_world_ext.go:1470) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4525 | TreasureIllustrationRewardReq | Client → Server | e.handleTreasureIllustrationReward(sess, pkt)(engine.go:934) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4526 | TreasureIllustrationRewardRsp | Server → Client | handleTreasureIllustrationReward(combat_world_ext.go:1503) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4527 | GetTreasureAchieveRewardReq | Client → Server | e.handleGetTreasureAchieveReward(sess, pkt)(engine.go:936) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4528 | GetTreasureAchieveRewardRsp | Server → Client | handleGetTreasureAchieveReward(combat_world_ext.go:1529) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 4531 | PetCaptureReq | Client → Server | e.handlePetCapture(sess, pkt)(engine.go:938) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 4532 | PetCaptureRsp | Server → Client | handlePetCapture(life_pet_social.go:323) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4533 | PetRenameReq | Client → Server | e.handlePetRename(sess, pkt)(engine.go:940) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 4534 | PetRenameRsp | Server → Client | handlePetRename(life_pet_social.go:357) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4535 | PetDecomposeReq | Client → Server | e.handlePetDecompose(sess, pkt)(engine.go:942) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 4536 | PetDecomposeRsp | Server → Client | handlePetDecompose(life_pet_social.go:418) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4538 | PetWarehouseLimitNotice | Server → Client | pushPetWarehouseLimit(life_pet_social.go:333) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4539 | GetPetReq | Client → Server | e.handleGetPet(sess, pkt)(engine.go:944) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 4540 | GetPetRsp | Server → Client | handleGetPet(life_pet_social.go:437) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4541 | ChangePetReq | Client → Server | e.handleChangePet(sess, pkt)(engine.go:946) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/garden-life-pet_en-US.md` |
| 4542 | ChangePetRsp | Server → Client | handleChangePet(life_pet_social.go:475) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4543 | ChooseGachaReq | Client → Server | e.handleChooseGacha(sess, pkt)(engine.go:948) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 4544 | ChooseGachaRsp | Server → Client | handleChooseGacha(gacha.go:762-766) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 4600 | GomokuSinglePlayerRewardReq | Client → Server | e.gomoku.HandleSingleReward(e, sess, pkt)(engine.go:1022) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4601 | GomokuSinglePlayerRewardRsp | Server → Client | HandleSingleReward(internal/game/gomoku.go:342) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4602 | GomokuOnlinePlayerReadyReq | Client → Server | e.gomoku.HandleOnlineReady(e, sess, pkt)(engine.go:1024) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4603 | GomokuOnlinePlayerReadyRsp | Server → Client | HandleOnlineReady(internal/game/gomoku.go:543) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4604 | GomokuOnlinePlayerWatchReq | Client → Server | e.gomoku.HandleOnlineWatch(e, sess, pkt)(engine.go:1026) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4605 | GomokuOnlinePlayerWatchRsp | Server → Client | HandleOnlineWatch(internal/game/gomoku.go:621) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4606 | GomokuOnlinePlayerNotice | Server → Client | HandleOnlineReady(internal/game/gomoku.go:543) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4607 | GomokuOnlinePlayerWatchNotice | Server → Client | HandleOnlineWatch(internal/game/gomoku.go:621) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4608 | GomokuOnlinePlayerRemoveNotice | Server → Client | settleGomoku(internal/game/gomoku.go:894) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4609 | GetGomokuOnlineChessboardReq | Client → Server | e.gomoku.HandleGetChessboard(e, sess, pkt)(engine.go:1028) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4610 | GetGomokuOnlineChessboardRsp | Server → Client | HandleGetChessboard(internal/game/gomoku.go:645) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4611 | GomokuOnlinePlayerPlaceStoneReq | Client → Server | e.gomoku.HandlePlaceStone(e, sess, pkt)(engine.go:1030) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4612 | GomokuOnlinePlayerPlaceStoneRsp | Server → Client | HandlePlaceStone(internal/game/gomoku.go:731) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4613 | GomokuOnlinePlayerPlaceStoneNotice | Server → Client | HandlePlaceStone(internal/game/gomoku.go:731) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4614 | GomokuOnlinePlayerLeaveReq | Client → Server | e.gomoku.HandleLeave(e, sess, pkt)(engine.go:1032) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4615 | GomokuOnlinePlayerLeaveRsp | Server → Client | HandleLeave(internal/game/gomoku.go:815) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4616 | GomokuOnlinePlayerLeaveNotice | Server → Client | HandleLeave(internal/game/gomoku.go:815) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4617 | GomokuOnlinePlayerStartPlayReq | Client → Server | e.gomoku.HandleStartPlay(e, sess, pkt)(engine.go:1034) | `docs/internal/game/engine-and-login_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4618 | GomokuOnlinePlayerStartPlayRsp | Server → Client | HandleStartPlay(internal/game/gomoku.go:683) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4619 | GomokuOnlinePlayerStartPlayNotice | Server → Client | HandleStartPlay(internal/game/gomoku.go:683) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4620 | GomokuOnlineSettlementNotice | Server → Client | settleGomoku(internal/game/gomoku.go:894) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4700 | CollapseFailReq | Client → Server | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4701 | CollapseFailRsp | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4702 | CollapseFailNotice | Server → Client | No handler (message in descriptor set, no handler found) | No shard document entry |

## 4. Special Channels and Generic Responses

### 4.1 The Four Generic Channels

`2301-2308` form a generic two-dimensional dispatch channel: requests carry `generic_msg_id` and `params`, and `HandleGeneric` dispatches them through the `(rspID, gid)` matrix; this is not a shop purchase entry point (`commerce_generic.go:182-266`). `2302` / `2304` / `2306` / `2308` are the corresponding responses; their handling locations are listed below

| MsgID | Message name | Direction | Handling location | Dispatch notes |
| --- | --- | --- | --- | --- |
| 2301 | GenericGameAReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2302)(engine.go:812) | GameA request, replied with `2302` |
| 2302 | GenericGameARsp | Server → Client | replyGeneric(commerce_generic.go:163) | GameA response; `gid=2/5/7/8/9` uses this channel |
| 2303 | GenericGameBReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2304)(engine.go:814) | GameB request, replied with `2304` |
| 2304 | GenericGameBRsp | Server → Client | genericDurationNotice(commerce_generic.go:725-737) | GameB response; `gid=1/6` uses this channel, duration in seconds |
| 2305 | GenericSceneAReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2306)(engine.go:816) | SceneA request, replied with `2306` |
| 2306 | GenericSceneARsp | Server → Client | HandleGeneric(commerce_generic.go:250-251) | SceneA response; `gid=3` in the ready state uses this channel |
| 2307 | GenericSceneBReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2308)(engine.go:818) | SceneB request, replied with `2308` |
| 2308 | GenericSceneBRsp | Server → Client | GenericSceneBRspBody(ext_routes.go:1796-1798) | SceneB response; `gid=4` for the weather forecast uses this channel |

For other `gid` values the channel returns an empty array: the default branch of `2302` and `2306` returns `mpOK`, and the default branch of `2308` echoes the request parameters (`commerce_generic.go:221-222`, `commerce_generic.go:254`, `commerce_generic.go:263`). `1001` token verification, `2101` payment order creation and `2151` redemption codes go through their own handlers and do not pass through the Generic matrix

### 4.2 1400 PackNotice Chunking

The full inventory push is chunked at a maximum of 250 items per frame: `packNoticeChunk = 250` at `inventory.go:765` and `cosmeticPackChunk = 250` at `unlock.go:20`. The login path first reads the equipment pack under `invMu`, then uses `itemDetailPushSafe` outside the lock to filter out equipment items that cannot be rendered from static configuration alone, and sends the result in chunks; even when the filtered set is empty, an empty frame is sent (`engine.go:1403-1444`, `unlock.go:205-220`). The `250`-item cap is also checked frame by frame in `r3_login_test.go:275-291`

### 4.3 1007 / 1008 Heartbeat

`1007 PlayerPingReq` is handled by `e.handlePlayerPing` (`engine.go:444`, `engine.go:1701`); the request field `client_time_ms` is `int64` in the descriptor and is read as a string after `protojson` decoding. `1008 PlayerPingRsp` fills in `server_time_ms` (`engine.go:1707-1710`). Heartbeats skip seq deduplication together with `1001/1003/1005` (`engine.go:428`), and the default log filter does not output heartbeat packets (`engine.go:399`)

### 4.4 Empty Responses and EncodeStatusOK

`EncodeStatusOK(msgID)` builds a minimal payload containing only `status = StatusCode_OK` for the given response message; when the message is absent or has no `status` enum field, it returns empty bytes and `false` (`internal/protocol/registry.go:311-333`). `EncodeStatusOKRspOnly(reqMsgID)` derives a response number and calls the former only when the inbound message ends in `Req`, the adjacent number exists and ends in `Rsp`, so `Notice` messages and messages without a number are not used as fallbacks (`internal/protocol/registry.go:340-352`). The `default` branch of `OnPacket` uses it for unrouted requests (`engine.go:1036-1047`); for unauthenticated sessions, `encodeStatusRspOnly` returns the adjacent response carrying `StatusCode_ACCOUNT_UNAUTH` (`engine.go:382-393`, `engine.go:1063`)

## 5. Notification Messages (Notice)

There are 127 messages ending in `Notice` in the descriptor set; `1720 AchieveNotice` is sent with the login burst, while `1764 AchieveFinishNotice` is present in the descriptor set but no send point was found

### 5.1 Login Burst and Lobby

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1016 | SceneDataNotice | e.enterSceneAndBroadcastAt(engine.go:1647) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-interact_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1400 | PackNotice | GrantItemsBatch(internal/game/inventory.go:703) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1454 | ModuleCloseNotice | pushUnlockAll(internal/game/unlock.go:180) | No shard document entry |
| 1520 | PlayerLevelExpNotice | notifyPlayerLevelExp(internal/game/engine.go:2574) | No shard document entry |
| 1580 | FlagUnlockAddNotice | pushUnlockAll(internal/game/unlock.go:169) | No shard document entry |
| 1706 | ShopInitNotice | handlePlayerMainData(internal/game/engine.go:1445) | `docs/internal/game/inventory-shop-gacha_en-US.md` |
| 1720 | AchieveNotice | pushAchievementNotice(internal/game/progression.go:1495) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1922 | SceneInterActionPlayStatusNotice | handleSceneInterActionPlayStatus(life_pet_social.go:724) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/world-interact_en-US.md` |
| 1938 | ChatMsgRecordInitNotice | e.enterSceneAndBroadcastAt(engine.go:1686) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1940 | ChatUnLockExpressionNotice | pushUnlockAll(internal/game/unlock.go:147) | No shard document entry |
| 1984 | ActivitySignInDataNotice | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1990 | ActivityQuestDataNotice | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 1994 | ActivityRegularDataNotice | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 2010 | AchieveActionUnLockNotice | pushUnlockAll(internal/game/unlock.go:162) | No shard document entry |
| 2124 | ActivityGiftDataNotice | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 2138 | ActivityBattlePassInfoNotice | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |
| 2584 | BlessTreeNotice | pushUnlockAll(internal/game/unlock.go:176) | No shard document entry |
| 2601 | DailyTaskUpdateNotice | handlePlayerMainData(internal/game/engine.go:1446) | `docs/internal/game/progression-and-quest_en-US.md` |
| 2634 | ActivityTurntableDataNotice | buildActivityInitNotices(internal/game/ext_routes.go:76) | `docs/internal/game/activity-and-commerce_en-US.md`, `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` |

### 5.2 Scene Synchronization

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1206 | PlayerSceneSyncDataNotice | e.buildSceneSyncNoticeBatch(engine.go:2188) / e.buildSceneSyncNoticeBatchOrdered(engine.go:2199) | `docs/internal/game/scene-and-sync_en-US.md` |
| 1352 | PlayerTimeOffsetNotice | e.broadcastTimeSync(engine.go:2844) | `docs/internal/game/scene-and-sync_en-US.md` |

### 5.3 Inventory Changes

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1680 | ShopRefreshNotice | handleShopBuy(internal/game/shop.go:251) | `docs/internal/game/inventory-shop-gacha_en-US.md` |

### 5.4 Friends and Social Changes

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1616 | PlayerAbilityUnlockNotice | notifyAbilityUnlock(internal/game/profile_ability.go:399) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4606 | GomokuOnlinePlayerNotice | HandleOnlineReady(internal/game/gomoku.go:543) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4607 | GomokuOnlinePlayerWatchNotice | HandleOnlineWatch(internal/game/gomoku.go:621) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4608 | GomokuOnlinePlayerRemoveNotice | settleGomoku(internal/game/gomoku.go:894) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4613 | GomokuOnlinePlayerPlaceStoneNotice | HandlePlaceStone(internal/game/gomoku.go:731) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4616 | GomokuOnlinePlayerLeaveNotice | HandleLeave(internal/game/gomoku.go:815) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4619 | GomokuOnlinePlayerStartPlayNotice | HandleStartPlay(internal/game/gomoku.go:683) | `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 4620 | GomokuOnlineSettlementNotice | settleGomoku(internal/game/gomoku.go:894) | `docs/internal/game/social-minigame-and-ability_en-US.md` |

### 5.5 MP Room State

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 2418 | MPTeamBeaconNotice | sendMPTeamBeaconNotice(internal/game/mp_room.go:523) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2421 | MPTeamGameModeChangeNotice | HandleGameModeChange(internal/game/mp_room.go:833) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2424 | SceneMPBeaconNotice | sendMPSceneBeaconNotice(internal/game/mp_room.go:532) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2430 | MPBeaconCanStartNotice | SetMemberReady(internal/game/mp_room.go:1318) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2453 | MPTeamDismissNotice | HandleTeamDismiss(internal/game/mp_room.go:1282) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2454 | MPTeamInviteNotice | HandleTeamInvite(internal/game/mp_room.go:1119) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2455 | MPTeamPlayerKickedNotice | HandleTeamKick(internal/game/mp_room.go:1244) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2456 | PlayerNotInMPTeamNotice | sendMPNotInTeamNotice(internal/game/mp_room.go:495) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2458 | MPTeamMemberNotice | mpMemberNotice(internal/game/mp_room.go:333) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2460 | MPTeamRenameNotice | HandleTeamRename(internal/game/mp_room.go:897) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2462 | PlayerMPGameNotice | HandleTeamJoin(internal/game/mp_room.go:1156) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2465 | MPRoomAssignHostNotice | HandleGameStart(internal/game/mp_room.go:1380) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2467 | MPRoomDismissNotice | broadcastMPRoomDismiss(internal/game/mp_room.go:511) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2468 | MPRoomEnterNotice | HandleGameStart(internal/game/mp_room.go:1380) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2504 | MPPlayRoomEventNotice | HandleRoomEvent(internal/game/mp_room.go:1517) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2514 | MPPlayRoomSettlementNotice | settleRoom(internal/game/mp_room.go:1566) | `docs/internal/game/mp-and-photo_en-US.md` |
| 2519 | MPPlayRoomExitNotice | HandleRoomExit(internal/game/mp_room.go:1639) | `docs/internal/game/mp-and-photo_en-US.md` |

### 5.6 World Interaction and Exploration

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1832 | IntervalChangeNotice | pushIntervalNotice(world_dungeon.go:1772-1797) | `docs/internal/game/world-dungeon-explore_en-US.md` |
| 1916 | PlaceCampFireNotice | No handler (world_interact.go:494) | `docs/internal/game/world-interact_en-US.md` |
| 1918 | SceneWeatherChangeNotice | SetWeather(internal/game/world_interact.go:753) | `docs/internal/game/world-interact_en-US.md` |
| 1926 | RemoveCampFireNotice | ReleasePlayer(internal/game/world_interact.go:807) | `docs/internal/game/world-interact_en-US.md` |
| 1970 | SendActionNotice | cancelMultiActionPartners(internal/game/engine.go:2286) | `docs/internal/game/world-interact_en-US.md` |
| 2212 | ActionStudyNotice | No handler (world_interact.go:722) | `docs/internal/game/world-interact_en-US.md` |
| 2580 | CollectMoonInfoUpdateNotice | No handler (world_interact.go:657) | `docs/internal/game/world-interact_en-US.md` |
| 2746 | PlaceMoonSpotNotice | No handler (world_interact.go:651) | `docs/internal/game/world-interact_en-US.md` |

### 5.7 Gardens, Life Skills and Pets

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1368 | LifeProficiencyNotice | pushLifeProficiency(life_skill.go:788) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1374 | FishingResultNotice | finishFishingResult(life_skill.go:1686) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1376 | LifeSkillLevelUpNotice | HandleLifeSkillLevelUp(life_skill.go:1375) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1378 | LifeAchieveNotice | pushLifeAchieves(life_skill.go:813) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1696 | SceneGardenFurnitureUpdateNotice | handlePlaceFurniture(garden.go:461-464) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1698 | SceneGardenFurnitureRemoveNotice | handleTakeOutFurniture(garden.go:558-560) | `docs/internal/game/garden-life-pet_en-US.md` |
| 1718 | QuestNotice | pushLifeLevelTaskConditions(life_skill.go:992) | `docs/internal/game/garden-life-pet_en-US.md`, `docs/internal/game/progression-and-quest_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1738 | FriendHandleNotice | handleFriendAdd(social_music_ext.go:129) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2006 | ThrowDiceNotice | handleThrowDice(internal/game/life_pet_social.go:773) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2312 | FurnitureItemChangeNotice | pushFurnitureItemPlacedDelta(garden.go:227) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2614 | GardenFurnitureBatchUpdateNotice | handlePlaceFurniture(garden.go:468) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2628 | GardenPlaceCharacterNotice | handleGardenPlaceCharacter(garden.go:1036) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2658 | IntimacyGiftDayCountNotice | handleUseItemFriendIntimacy(social_music_ext.go:279) | `docs/internal/game/garden-life-pet_en-US.md` |
| 2750 | RoomDecorNotice | handleSetRoomDecor(garden.go:1058) | `docs/internal/game/garden-life-pet_en-US.md` |
| 4538 | PetWarehouseLimitNotice | pushPetWarehouseLimit(life_pet_social.go:333) | `docs/internal/game/garden-life-pet_en-US.md` |

### 5.8 Events and Commerce

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1128 | ReceiveMailNotice | sendMailNotice(internal/game/mail_energy.go:180) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2104 | PaySendGoodsNotice | HandleCreatePayOrder(internal/game/commerce_generic.go:382) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2126 | MonthCardNotice | HandleMonthCardReward(internal/game/commerce_generic.go:494) | `docs/internal/game/activity-and-commerce_en-US.md` |
| 2130 | ActivityBattlePassBuyNotice | HandleBattlePassBuyExp(internal/game/commerce_generic.go:576) | `docs/internal/game/activity-and-commerce_en-US.md` |

### 5.9 Characters and Equipment

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1044 | TeamCharExpUpdateNotice | notifyCharacterLevelExp(internal/game/characters.go:656) | `docs/internal/game/characters-and-equip_en-US.md` |
| 1208 | ServerSceneSyncDataNotice | broadcastScenePlayerUpdate(internal/game/characters.go:1356) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md`, `docs/internal/game/scene-and-sync_en-US.md`, `docs/internal/game/social-minigame-and-ability_en-US.md` |
| 1650 | OutfitPresetUpdateNotice | notifyOutfitPresetUpdate(internal/game/characters.go:1239) | `docs/internal/game/characters-and-equip_en-US.md` |
| 2128 | CharacterBpBuyNotice | notifyCharacterUnlockPayment(internal/game/characters.go:333) | `docs/internal/game/characters-and-equip_en-US.md`, `docs/internal/game/inventory-shop-gacha_en-US.md` |

### 5.10 Notices with No Send Point Found

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1022 | NeedLoginNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1442 | PlayerTagUpdateNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1534 | ForbiddenInfoNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1536 | ClientIFIxGMNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1538 | SpeechRecyclingNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1582 | FlagUnLockRemoveNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1600 | PlayerUnlockFunctionNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1722 | GmNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1754 | GatherSceneLimitRecoveryNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1764 | AchieveFinishNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1880 | PlayerBuffNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1972 | SendActionStudyNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1974 | SendActionAddNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1976 | SendMultipleActionNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1982 | ActivityChangeNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 1988 | PlayerNotInSceneChannelNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2002 | ClapResultNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2008 | ThrowDiceResultNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2012 | PrivateChatOfflineNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2016 | SystemNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2018 | PlayerTiredDropNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2020 | NewQuestionnaireNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2106 | PackNotShowNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2110 | AbyssSeasonNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2140 | ActivityGiftBuyNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2160 | FireworksStartNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2231 | QuestionnaireRemoveNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2232 | ChangeChatChannelNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2251 | ActivityInviteNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2256 | ActivityInviteCountUpdateNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2320 | GameRefreshNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2520 | UploadFGBytesNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2534 | FreezePlayerActionNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2604 | MPGameWeaponUpdateNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2630 | GMRecommendChannelNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2648 | AbyssServerRankNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2738 | RestaurantGameDayNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2742 | MoonQuestGamePlayRewardNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 2760 | DungeonOpenFinalBoxNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4500 | ActivitySandbagNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4508 | ActivitySandbagDropNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4510 | ActivityRecallNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4518 | ActivityKoiNotice | No handler (message in descriptor set, no handler found) | No shard document entry |
| 4702 | CollapseFailNotice | No handler (message in descriptor set, no handler found) | No shard document entry |

### 5.11 Other Modules

| MsgID | Message name | Handling location | Owning module document |
| --- | --- | --- | --- |
| 1674 | CharacterAppearanceUpdateNotice | handleUpdateCharacterAppearance(internal/game/engine.go:2558) | No shard document entry |
| 1910 | PopEmojiNotice | handlePopEmoji(internal/game/engine.go:2363) | No shard document entry |
| 1936 | ChatMsgNotice | handleSendChatMsg(internal/game/engine.go:2211) | No shard document entry |
| 1980 | SendMultipleActionCompleteNotice | handleMultipleActionAccept(internal/game/engine.go:2342) | No shard document entry |
| 2688 | WishListBuyNotice | handleWishListBuy(internal/game/social_music_ext.go:530) | No shard document entry |

## 6. Reverse Lookup by Module

| Module document | Opcode list covered | Notes |
| --- | --- | --- |
| `docs/README_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/cmd/entrypoints_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/internal/config-and-store/config_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/internal/config-and-store/store_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/internal/game/activity-and-commerce_en-US.md` | 1013, 1014, 1051, 1052, 1053, 1054, 1121, 1122, 1125, 1126, 1128, 1400, 1485, 1486, 1621, 1622, 1623, 1624, 1720, 1984, 1990, 1994, 1995, 1996, 2101, 2102, 2104, 2121, 2122, 2124, 2126, 2130, 2131, 2132, 2138, 2151, 2152, 2170, 2171, 2252, 2253, 2254, 2255, 2263, 2264, 2301, 2302, 2303, 2304, 2305, 2306, 2307, 2308, 2309, 2310, 2521, 2522, 2531, 2532, 2535, 2536, 2571, 2572, 2573, 2574, 2634, 2635, 2636, 2637, 2638, 2695, 2696, 2731, 2732, 2733, 2734, 2735, 2736, 2739, 2740, 3001, 3002, 4501, 4502, 4503, 4504, 4511, 4512, 4513, 4514, 4515, 4516, 4519, 4520 | Events, commerce, mail and energy; contributes 94 unique opcodes |
| `docs/internal/game/characters-and-equip_en-US.md` | 1006, 1016, 1035, 1036, 1037, 1038, 1039, 1040, 1041, 1042, 1044, 1208, 1400, 1401, 1402, 1403, 1404, 1405, 1406, 1415, 1416, 1417, 1418, 1419, 1420, 1421, 1422, 1427, 1428, 1529, 1530, 1641, 1642, 1645, 1646, 1647, 1648, 1650, 1651, 1652, 1653, 1654, 1655, 1656, 1657, 1658, 1659, 1660, 1661, 1662, 1961, 1962, 1963, 1964, 2128 | Characters, equipment and outfit dyeing; contributes 55 unique opcodes |
| `docs/internal/game/engine-and-login_en-US.md` | 1001, 1003, 1005, 1007, 1009, 1013, 1035, 1037, 1039, 1041, 1051, 1053, 1121, 1125, 1201, 1203, 1211, 1213, 1301, 1321, 1323, 1325, 1327, 1329, 1331, 1333, 1335, 1337, 1339, 1341, 1343, 1345, 1347, 1353, 1355, 1365, 1369, 1379, 1381, 1383, 1385, 1387, 1389, 1391, 1393, 1395, 1397, 1401, 1403, 1405, 1407, 1409, 1411, 1413, 1415, 1417, 1419, 1421, 1423, 1425, 1427, 1443, 1445, 1447, 1449, 1451, 1479, 1481, 1483, 1485, 1511, 1513, 1515, 1517, 1521, 1523, 1525, 1527, 1529, 1531, 1539, 1589, 1611, 1613, 1621, 1623, 1631, 1633, 1635, 1637, 1641, 1645, 1647, 1651, 1653, 1655, 1657, 1659, 1661, 1671, 1675, 1677, 1681, 1683, 1685, 1687, 1693, 1701, 1703, 1723, 1725, 1727, 1729, 1731, 1733, 1735, 1739, 1741, 1743, 1745, 1747, 1749, 1751, 1755, 1757, 1759, 1761, 1781, 1801, 1803, 1819, 1821, 1823, 1825, 1827, 1829, 1833, 1835, 1837, 1839, 1841, 1843, 1851, 1861, 1863, 1865, 1871, 1891, 1893, 1901, 1903, 1905, 1907, 1911, 1913, 1919, 1923, 1930, 1933, 1951, 1953, 1955, 1957, 1959, 1961, 1963, 1965, 1967, 1977, 1985, 1991, 1995, 1997, 1999, 2003, 2013, 2101, 2111, 2113, 2115, 2117, 2119, 2121, 2131, 2133, 2135, 2151, 2170, 2201, 2205, 2207, 2209, 2213, 2252, 2254, 2263, 2301, 2303, 2305, 2307, 2309, 2313, 2315, 2317, 2406, 2412, 2414, 2419, 2422, 2431, 2441, 2443, 2445, 2447, 2449, 2451, 2469, 2501, 2505, 2507, 2509, 2511, 2515, 2517, 2521, 2531, 2535, 2551, 2553, 2555, 2557, 2559, 2561, 2563, 2571, 2573, 2575, 2577, 2581, 2585, 2587, 2602, 2611, 2615, 2617, 2619, 2621, 2623, 2625, 2631, 2635, 2637, 2651, 2661, 2671, 2673, 2681, 2683, 2685, 2689, 2695, 2701, 2703, 2705, 2707, 2709, 2711, 2713, 2715, 2717, 2731, 2733, 2735, 2739, 2743, 2747, 2765, 3001, 4501, 4503, 4511, 4513, 4515, 4519, 4521, 4523, 4525, 4527, 4531, 4533, 4535, 4539, 4541, 4543, 4600, 4602, 4604, 4609, 4611, 4614, 4617 | Engine and login; contributes 301 unique opcodes |
| `docs/internal/game/garden-life-pet_en-US.md` | 1201, 1202, 1365, 1366, 1368, 1369, 1370, 1374, 1376, 1378, 1379, 1380, 1381, 1382, 1383, 1384, 1385, 1386, 1387, 1388, 1389, 1390, 1391, 1392, 1393, 1394, 1395, 1396, 1397, 1398, 1681, 1682, 1683, 1684, 1685, 1686, 1687, 1688, 1693, 1694, 1696, 1698, 1718, 1727, 1728, 1729, 1730, 1731, 1732, 1733, 1734, 1735, 1736, 1738, 1739, 1740, 1781, 1782, 1919, 1920, 1922, 1965, 1966, 1999, 2000, 2003, 2004, 2006, 2205, 2206, 2312, 2315, 2316, 2507, 2508, 2509, 2510, 2511, 2512, 2611, 2612, 2614, 2615, 2616, 2617, 2618, 2619, 2620, 2621, 2622, 2623, 2624, 2625, 2626, 2628, 2651, 2652, 2658, 2747, 2748, 2750, 4531, 4532, 4533, 4534, 4535, 4536, 4538, 4539, 4540, 4541, 4542 | Gardens, life skills and pet social features; contributes 112 unique opcodes |
| `docs/internal/game/inventory-shop-gacha_en-US.md` | 1010, 1202, 1208, 1355, 1356, 1400, 1443, 1444, 1445, 1446, 1447, 1448, 1449, 1450, 1675, 1676, 1677, 1678, 1680, 1706, 1959, 1960, 2128, 2207, 2208, 2301, 2302, 2303, 2304, 2305, 2306, 2307, 2308, 4543, 4544 | Inventory, shop and gacha; contributes 35 unique opcodes |
| `docs/internal/game/mp-and-photo_en-US.md` | 2304, 2306, 2406, 2407, 2412, 2413, 2414, 2415, 2418, 2419, 2420, 2421, 2422, 2423, 2424, 2430, 2431, 2432, 2441, 2442, 2443, 2444, 2445, 2446, 2447, 2448, 2449, 2450, 2451, 2452, 2453, 2454, 2455, 2456, 2458, 2460, 2462, 2465, 2467, 2468, 2469, 2470, 2501, 2502, 2504, 2505, 2506, 2514, 2515, 2516, 2517, 2518, 2519, 2551, 2552, 2553, 2554, 2555, 2556, 2557, 2558, 2559, 2560, 2561, 2562, 2563, 2564 | Multiplayer game rooms and photo sharing; contributes 67 unique opcodes |
| `docs/internal/game/progression-and-quest_en-US.md` | 1423, 1424, 1425, 1426, 1479, 1480, 1481, 1482, 1483, 1484, 1718, 1720, 1723, 1724, 1725, 1726, 1755, 1756, 1757, 1758, 1759, 1760, 1761, 1762, 1803, 1804, 1861, 1862, 1863, 1864, 1865, 1866, 1891, 1892, 1893, 1894, 1984, 1985, 1986, 1991, 1992, 2133, 2134, 2135, 2136, 2601, 2602, 2603 | Quests, achievements, manuals and wishes; contributes 48 unique opcodes |
| `docs/internal/game/scene-and-sync_en-US.md` | 1007, 1008, 1016, 1201, 1202, 1203, 1206, 1208, 1213, 1214, 1352, 1871, 1872, 1922, 1938 | Scenes and movement synchronization; contributes 15 unique opcodes |
| `docs/internal/game/social-minigame-and-ability_en-US.md` | 1208, 1385, 1386, 1611, 1612, 1613, 1614, 1616, 1631, 1632, 1633, 1634, 1635, 1636, 1637, 1638, 1718, 1720, 1723, 1724, 1725, 1726, 2671, 2672, 2673, 2674, 4600, 4601, 4602, 4603, 4604, 4605, 4606, 4607, 4608, 4609, 4610, 4611, 4612, 4613, 4614, 4615, 4616, 4617, 4618, 4619, 4620 | Social features, minigames, shard locks and abilities; contributes 47 unique opcodes |
| `docs/internal/game/world-dungeon-explore_en-US.md` | 1301, 1302, 1321, 1322, 1323, 1324, 1325, 1326, 1327, 1328, 1329, 1330, 1331, 1332, 1333, 1334, 1335, 1336, 1337, 1338, 1339, 1340, 1341, 1342, 1343, 1344, 1345, 1346, 1347, 1348, 1353, 1354, 1400, 1407, 1408, 1409, 1410, 1411, 1412, 1413, 1414, 1451, 1452, 1701, 1702, 1703, 1704, 1741, 1742, 1743, 1744, 1745, 1746, 1747, 1748, 1749, 1750, 1751, 1752, 1819, 1820, 1821, 1822, 1823, 1824, 1825, 1826, 1827, 1828, 1829, 1830, 1832, 1833, 1834, 1835, 1836, 1837, 1838, 1839, 1840, 1841, 1842, 1843, 1844, 1851, 1852, 1871, 1872, 1951, 1952, 1953, 1954, 1955, 1956, 1957, 1958, 1997, 1998, 2111, 2112, 2113, 2114, 2115, 2116, 2117, 2118, 2119, 2120, 2213, 2214, 2315, 2316, 2511, 2512, 2575, 2576, 2577, 2578, 2585, 2586, 2587, 2588, 2661, 2662, 2701, 2702, 2703, 2704, 2705, 2706, 2707, 2708, 2709, 2710, 2711, 2712, 2713, 2714, 2715, 2716, 2717, 2718, 4521, 4522, 4523, 4524, 4525, 4526, 4527, 4528 | Dungeons, combat extensions, abyss and boss rush; contributes 150 unique opcodes |
| `docs/internal/game/world-interact_en-US.md` | 1005, 1016, 1201, 1202, 1683, 1741, 1742, 1743, 1744, 1745, 1747, 1751, 1801, 1802, 1901, 1902, 1903, 1904, 1905, 1906, 1907, 1908, 1913, 1914, 1916, 1918, 1919, 1922, 1923, 1924, 1926, 1955, 1970, 2209, 2210, 2212, 2578, 2580, 2581, 2582, 2743, 2744, 2746, 2765, 2766 | World interaction and areas; contributes 45 unique opcodes |
| `docs/internal/gamedata-and-protocoldata/gamedata-core_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/internal/gamedata-and-protocoldata/gamedata-world-life_en-US.md` | 1016, 1369, 1379, 1381, 1383, 1385, 1389, 1393, 1395, 1397, 1633, 1634, 1984, 1990, 1994, 2124, 2138, 2634 | Events, life skills, Laplace Tree and scene tables; contributes 18 unique opcodes |
| `docs/internal/gamedata-and-protocoldata/protocoldata_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/internal/netx-and-dispatch/dispatch-and-http_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/internal/netx-and-dispatch/netx_en-US.md` | None | No opcodes listed in the protocol tables |
| `docs/pkg/pkg_en-US.md` | None | No opcodes listed in the protocol tables |



## 7. Opcodes Confirmed to Have No Handler

301 opcodes in the descriptor set have a case; of the remaining 432, 383 have a handling location found in a literal send site in the source or in a shard document protocol table. The following 49 have neither a routing case nor a send point found

| MsgID | Message name | Direction | Evidence of No Handler | Notes |
| --- | --- | --- | --- | --- |
| 1022 | NeedLoginNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1204 | PlayerSceneRecordRsp | Server → Client | engine.go:2072-2074 | 1203 is a one-way synchronization packet and the handler explicitly does not send 1204 back |
| 1442 | PlayerTagUpdateNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1534 | ForbiddenInfoNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1536 | ClientIFIxGMNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1538 | SpeechRecyclingNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1582 | FlagUnLockRemoveNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1600 | PlayerUnlockFunctionNotice | Server → Client | unlock.go:151-157 | 1006 already sends the same `unlockFunctions`, so no incremental notice is sent during login; runtime unlock paths may send it separately |
| 1722 | GmNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1754 | GatherSceneLimitRecoveryNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1764 | AchieveFinishNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1880 | PlayerBuffNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1972 | SendActionStudyNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1974 | SendActionAddNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1976 | SendMultipleActionNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1982 | ActivityChangeNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 1988 | PlayerNotInSceneChannelNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2002 | ClapResultNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2008 | ThrowDiceResultNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2012 | PrivateChatOfflineNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2016 | SystemNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2018 | PlayerTiredDropNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2020 | NewQuestionnaireNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2106 | PackNotShowNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2110 | AbyssSeasonNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2140 | ActivityGiftBuyNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2160 | FireworksStartNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2203 | ClientLogMessageReq | Client → Server | engine.go:399, engine.go:1041, engine.go:1045 | Client log packets are explicitly excluded in the logging and fallback branches of `OnPacket`, and game-tcp does not route this number |
| 2204 | ClientLogMessageRsp | Server → Client | internal/netx/session.go:244 | Log server response number, appearing only in the log filter list for non-debug mode, not part of game-tcp routing |
| 2231 | QuestionnaireRemoveNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2232 | ChangeChatChannelNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2251 | ActivityInviteNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2256 | ActivityInviteCountUpdateNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2320 | GameRefreshNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2520 | UploadFGBytesNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2534 | FreezePlayerActionNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2604 | MPGameWeaponUpdateNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2630 | GMRecommendChannelNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2648 | AbyssServerRankNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2738 | RestaurantGameDayNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2742 | MoonQuestGamePlayRewardNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 2760 | DungeonOpenFinalBoxNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 4500 | ActivitySandbagNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 4508 | ActivitySandbagDropNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 4510 | ActivityRecallNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 4518 | ActivityKoiNotice | Server → Client | No case in `switch msgID`; literal send-site scan found no match | Present in the descriptor set; currently unused in `internal/game` |
| 4700 | CollapseFailReq | Client → Server | Descriptor set and export scan | The three CollapseFail messages are present in the descriptor set, but no matching number or message name was found in the source |
| 4701 | CollapseFailRsp | Server → Client | Descriptor set and export scan | The three CollapseFail messages are present in the descriptor set, but no matching number or message name was found in the source |
| 4702 | CollapseFailNotice | Server → Client | Descriptor set and export scan | The three CollapseFail messages are present in the descriptor set, but no matching number or message name was found in the source |
