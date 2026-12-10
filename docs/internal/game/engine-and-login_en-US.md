# Engine and Login

> Source files: `internal/game/engine.go`, `internal/game/unlock.go`, `internal/game/player_selfheal.go`, `internal/asynclog/asynclog.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-06

## 1. Module Positioning and Responsibility Boundaries

The header comment of `engine.go` defines this module as the v0.1.0 game business engine: it handles the client login handshake, lobby initialization pushes, heartbeat keep-alive, and basic same-screen scene synchronization; for extended gameplay requests not yet implemented in v0.1.0, as long as a corresponding response message exists in the protocol registry, it automatically replies with `StatusCode_OK` to avoid leaving the client UI stuck (`engine.go:1-5`). `Engine` implements `netx.Handler` and dispatches game and client-log TCP packets (`engine.go:68-70`).

| Responsibility | Specific entry point | Location |
| --- | --- | --- |
| MsgID routing and authentication gate | `OnPacket`: rejected-session interception, unauthenticated interception, key-business log allow-list, seq deduplication, `switch msgID` | `engine.go:366-1052` |
| Three-step login handshake and session takeover | 1001/1003/1005 handlers | `engine.go:1112`, `engine.go:1257`, `engine.go:1331` |
| Lobby initialization burst | 1006, 1400, 1706, 1940/1580/2584/1454, 1931, 1016, and catch-up frames | `engine.go:1352-1461`, `unlock.go:139-223` |
| Heartbeat, voluntary logout, and log authentication | 1007/1008, 1009/1010, 2201/2202 | `engine.go:1708`, `engine.go:1721`, `engine.go:2409` |
| Scene sync cadence | `runSceneSyncLoop` merges 1203 records into 1206; 1208/1352 perform periodic time alignment | `engine.go:171-255`, `engine.go:2593`, `engine.go:2660` |
| Fallback for unrouted requests | Replies with a minimal `StatusCode_OK` only for messages whose names end in `Req` and whose adjacent `Rsp` exists | `engine.go:1039-1050`, `protocol/registry.go:340-352` |
| Login self-check and automatic repair | `repairPlayerDataOnLogin` corrects abnormal channels, weapon preset references, world_ext residue, and legacy challenge stars before 1006 assembly | `engine.go:1529`, `player_selfheal.go:41` |

What this module explicitly does not handle:

| Out-of-scope item | Actual owner | Evidence |
| --- | --- | --- |
| Definition of scene channel membership and same-screen state structures | `SceneManager` / `SceneKey` / `BuildScenePlayer` in `scene.go` | `engine.go:77`, `scene.go:673` |
| Inventory read/write and item consumption implementation | `inventory.go` (`loadInventory` / `ConsumeItem` / `itemDetailPushSafe`) | `inventory.go:211`, `inventory.go:815` |
| Team, room, and multiplayer gameplay state | `MPManager` in `mp_room.go` | `engine.go:83`, `engine.go:963-995` |
| State of world interactables such as chairs, campfires, vehicles, and areas | `WorldInteractManager` in `world_interact.go` | `engine.go:80`, `engine.go:1636` |
| Business logic for photo walls, gomoku, shops, progression, and events | `photo_share.go`, `gomoku.go`, `shop.go`, `progression.go`, `activity.go` / `ext_routes.go` | `engine.go:81-82`, `engine.go:640-642`, `engine.go:1405` |

Boundary note: `engine.go` receives 1203 packets, clamps the `ping` field, and constructs 1206 with its cadence, but the channel member table and snapshot cache for 1206 come from `scene.go` (`engine.go:2077-2127`, `engine.go:1997-2075`).

Collaboration interfaces with other modules:

| Dependency | Injection / ownership | Usage in this module |
| --- | --- | --- |
| `netx.Session` | Parameters of `OnConnect` / `OnDisconnect` / `OnPacket` | `engine.go:269`, `engine.go:335`, `engine.go:366` |
| `protocol.Registry` | `NewEngine` input; decoding and fallback encoding | `engine.go:102`, `engine.go:1066`, `engine.go:1096` |
| `store.Store` | `NewEngine` input; profile and KV persistence | `engine.go:102`, `engine.go:1217`, `engine.go:2428` |
| `dispatch.TokenStore` | `NewEngine` input; reverse lookup of 1001 tokens | `engine.go:1122` |
| `gamedata.Tables` | Injected via `SetTables`, initially `gamedata.Empty()` | `engine.go:119`, `engine.go:260` |
| `SceneManager` / `PlayerLockTable` / `SeqDeduper` | Created inside `NewEngine` | `engine.go:120-122` |
| `WorldInteractManager` / `GomokuManager` / `PhotoShareManager` / `MPManager` | Created inside `NewEngine`; submodule handlers called from the switch | `engine.go:123-126` |

## 2. Core Data Structures and Persistence

Key `Engine` fields (only state directly read and written by this module):

| Field | Type | Role | Location |
| --- | --- | --- | --- |
| `cfg` / `reg` / `tokens` / `store` | Configuration, protocol registry, token store, unified storage | Four external dependencies injected at startup | `engine.go:72-75` |
| `tables` | `*gamedata.Tables` | Read-only static table index; `gamedata.Empty()` is used as a placeholder when tables are empty | `engine.go:76`, `engine.go:119` |
| `scenes` | `*SceneManager` | Channel members, same-screen snapshots, and the sync queue | `engine.go:77` |
| `playerLocks` | `*PlayerLockTable` | 64-shard player locks shared by critical sections across files | `engine.go:78`, `lock_seq.go:20-22` |
| `seqDedup` | `*SeqDeduper` | Maintains per-pid reconnect deduplication windows | `engine.go:79`, `lock_seq.go:120-123` |
| `metrics` | `engineMetrics` | Received-packet counts, 1203/1206 counters, and TPS statistics | `engine.go:84`, `engine.go:53-66` |
| `sessionsMu` / `onlineByPID` | `RWMutex` / `map[uint32]*netx.Session` | Map of current online sessions, indexed by player ID | `engine.go:85-86` |
| `rejectMu` / `rejectedSess` | `RWMutex` / `map[uint64]uint32` | Registry of sessions rejected due to takeover or voluntary logout, keyed by session ID | `engine.go:87-88` |
| `invMu` | `Mutex` | Shared critical section for inventory, garden, world state, dyeing, and Wishing Tree snapshots | `engine.go:89` |
| `chatMu` / `chatChannelByS` / three `Hist` values | `RWMutex` / maps and slices | Chat channel index and scene/room/private-chat histories | `engine.go:90-94` |
| `logTokenMu` / `logTokensByPID` | `RWMutex` / `map[uint32]string` | Log-server tokens issued on each login, kept in process memory only | `engine.go:95-96`, `engine.go:2379-2391` |

Where state is stored:

| State | Storage location | Key / namespace | Location |
| --- | --- | --- | --- |
| Online sessions, rejection registry, chat history, log tokens, dedup windows | Process memory only | No persistent key | `engine.go:85-96`, `engine.go:79` |
| Player profile (name/level/experience/avatar/scene/channel, etc.) | `store.GetPlayer` / `SavePlayer` | Read and written by `PlayerID`, not through `player_kv` | `engine.go:1217`, `engine.go:1250`, `engine.go:1912` |
| Whether it is the first login of the day | `player_kv` | `namespace=player_login`, `k=last_login_date`, value `2006-01-02` | `engine.go:1520-1540` |
| Free-form archive fields | `player_kv` | `namespace=archive`, `k` taken from the request `key` | `engine.go:2428`, `engine.go:2443` |
| Tutorial records | `player_kv` | `namespace=tutorial`, `k` taken from `tutorial_id` | `engine.go:2551` |
| Number of monthly-card reward days claimed | `player_kv` | `namespace=month_card`, `k=reward_days` | `engine.go:1508`, `commerce_generic.go:99` |
| Inventory item JSON | `player_kv` | `namespace=inventory`, `k=items_json` | `inventory.go:24-25`, `inventory.go:216` |
| World state JSON (including Wishing Tree nodes) | `player_kv` | `namespace=world`, `k=state_json` | `world_dungeon.go:26-27`, `world_dungeon.go:577` |

The physical table for `player_kv` is defined by `internal/store`, with primary key `(player_id, namespace, k)` (`store/sqlite.go:139-145`, `store/mysql.go:74-80`); see `store/sqlstore.go:377-394` for the read and write statements.

MemorialMode (memorial server) differences:

| Condition | Behavior | Location |
| --- | --- | --- |
| `e.cfg == nil || e.cfg.Server.MemorialMode` is true | Treated as a memorial server; empty configuration is also handled as a memorial server | `engine.go:1215` |
| An existing profile with `p.Level < maxLv` | Raise the level to `maxLv` and call `SavePlayer` immediately | `engine.go:1218-1221` |
| A newly created profile | `initialLevel = maxLv`, otherwise 1 | `engine.go:1229-1232` |
| Source of the cap | `tables.MaxPlayerLevel`, falling back to 50 when missing or zero | `engine.go:1198-1203` |
| Post-login synchronization | Send 1520 right after 1006 with the final `level` and `exp` so already-loaded player models stay aligned | `engine.go:1400`, `engine.go:2572-2586` |

## 3. Protocol and Entry Point Inventory

The `switch msgID` in `OnPacket` has 299 `case` labels, of which `case 1901, 1903, 1905` combines three MsgIDs, for **301 opcodes** in total. `protocol.LoadRegistryBytes` loads the registry from the `FileDescriptorSet` in the external OFPD container, and `SortedOpcodes()` returns the sorted opcodes (`protocol/registry.go:70-164`, `protocol/registry.go:366-377`); the descriptor also supplies field types, and fields marked "to be confirmed" in the "Core fields and units" column have only a name in the source, with no unit comment or read logic.

Inbound messages uniformly use `Req`, and no `Notify` message enters the `OnPacket` `switch`: the unrouted branch only falls back for messages whose names end in `Req` and whose adjacent number ends in `Rsp` (`engine.go:1039-1050`). Every `Req` name can be checked against this table.

### 3.1 Complete OnPacket Opcode List

| MsgID | Message name | Direction | Handler function | Core fields and units |
| --- | --- | --- | --- | --- |
| 1001 | VerifyLoginTokenReq | Client → Server | e.handleVerifyLoginToken(sess, pkt) (engine.go:441) | account_type:uint32, sdkUid:string, login_token:string, channelCode:string, os:enum, sdkUid2:string, login_token2:string, account_type2:uint32, os2:enum, device_uuid:string, language:enum |
| 1003 | PlayerLoginReq | Client → Server | e.handlePlayerLogin(sess, pkt) (engine.go:443) | lang:string, client_version:string, resource_version:string, device_uuid:string, device_model:string, version_number:string, analysis_distinct_id:string, force_scene_id:uint32, is_reconnect:bool, network:string, ip:string, ipv6:string, os_name:string, os_ver:string, client_seq_id:uint32, server_seq_id:uint32, fg_info:bytes, language:enum |
| 1005 | PlayerMainDataReq | Client → Server | e.handlePlayerMainData(sess, pkt) (engine.go:445) | — |
| 1007 | PlayerPingReq | Client → Server | e.handlePlayerPing(sess, pkt) (engine.go:447) | client_time_ms (millisecond timestamp, carried as a string in JSON) |
| 1009 | PlayerOfflineReq | Client → Server | e.handlePlayerOffline(sess, pkt) (engine.go:449) | — |
| 1013 | GmCodeReq | Client → Server | HandleGmCode(e, sess, pkt) (engine.go:451) | param:string |
| 1035 | CharacterSkillLevelUpReq | Client → Server | e.handleCharacterSkillLevelUp(sess, pkt) (engine.go:453) | char_id:uint32, skill_id:uint32 |
| 1037 | CharacterStarUpReq | Client → Server | e.handleCharacterStarUp(sess, pkt) (engine.go:455) | charId:uint32 |
| 1039 | CharacterLevelUpReq | Client → Server | e.handleCharacterLevelUp(sess, pkt) (engine.go:457) | charId:uint32, nums:int64[] |
| 1041 | CharacterLevelBreakReq | Client → Server | e.handleCharacterLevelBreak(sess, pkt) (engine.go:459) | charId:uint32 |
| 1051 | PlayerEnergyInfoReq | Client → Server | e.handlePlayerEnergyInfo(sess, pkt) (engine.go:461) | — |
| 1053 | PlayerEnergyBuyReq | Client → Server | e.handlePlayerEnergyBuy(sess, pkt) (engine.go:463) | — |
| 1121 | GetMailsReq | Client → Server | e.handleGetMails(sess, pkt) (engine.go:465) | — |
| 1125 | OperateMailsReq | Client → Server | e.handleOperateMails(sess, pkt) (engine.go:467) | operate_type:enum, mail_id:uint32 |
| 1201 | ChangeSceneChannelReq | Client → Server | e.handleChangeSceneChannel(sess, pkt) (engine.go:469) | scene_id:uint32, channel_label:uint32, pos:message, rot:message, not_in_scene:bool, password:string, target_player_label:uint32, fg_info:bytes |
| 1203 | PlayerSceneRecordReq | Client → Server | e.handlePlayerSceneRecord(sess, pkt) (engine.go:471) | data:message |
| 1211 | SetArchiveInfoReq | Client → Server | e.handleSetArchiveInfo(sess, pkt) (engine.go:473) | key:string, value:string |
| 1213 | GetArchiveInfoReq | Client → Server | e.handleGetArchiveInfo(sess, pkt) (engine.go:475) | key:string |
| 1301 | ChallengeFriendRankReq | Client → Server | e.handleChallengeFriendRank(sess, pkt) (engine.go:477) | — |
| 1321 | ChallengeStateUpdateReq | Client → Server | e.handleChallengeStateUpdate(sess, pkt) (engine.go:479) | challenge_id:uint32, battle_state:enum, use_time (unit to be confirmed) |
| 1323 | RiddleStateUpdateReq | Client → Server | e.handleRiddleStateUpdate(sess, pkt) (engine.go:481) | riddle_id:uint32, battle_state:enum, is_win:bool |
| 1325 | FlagBattleStateUpdateReq | Client → Server | e.handleFlagBattleStateUpdate(sess, pkt) (engine.go:483) | battle_id:uint32, battle_state:enum, mission_type:enum |
| 1327 | BattleEncounterStateUpdateReq | Client → Server | e.handleBattleEncounterStateUpdate(sess, pkt) (engine.go:485) | encounter_id:uint32, battleState:enum |
| 1329 | BattleEncounterInfoReq | Client → Server | e.handleBattleEncounterInfo(sess, pkt) (engine.go:487) | encounter_ids:uint32[] |
| 1331 | DungeonRepeatEnterReq | Client → Server | e.handleDungeonRepeatEnter(sess, pkt) (engine.go:489) | char1:uint32, char2:uint32, char3:uint32 |
| 1333 | DungeonViewReq | Client → Server | e.handleDungeonView(sess, pkt) (engine.go:491) | dungeon_id:uint32 |
| 1335 | DungeonEnterReq | Client → Server | e.handleDungeonEnter(sess, pkt) (engine.go:493) | char1:uint32, char2:uint32, char3:uint32, dungeon_id:uint32, cost_item_id:uint32, Pos:message, Rot:message |
| 1337 | DungeonExitReq | Client → Server | e.handleDungeonExit(sess, pkt) (engine.go:495) | isForceExit:bool |
| 1339 | DungeonFinishReq | Client → Server | e.handleDungeonFinish(sess, pkt) (engine.go:497) | — |
| 1341 | CollectCoinReq | Client → Server | e.handleCollectCoin(sess, pkt) (engine.go:499) | coinIndex:uint32 |
| 1343 | DungeonTaskFinishRewardReq | Client → Server | e.handleDungeonTaskFinishReward(sess, pkt) (engine.go:501) | dungeon_id:uint32 |
| 1345 | DungeonStarRewardReq | Client → Server | e.handleDungeonStarReward(sess, pkt) (engine.go:503) | dungeon_id:uint32 |
| 1347 | DungeonOperateReq | Client → Server | e.handleDungeonOperate(sess, pkt) (engine.go:505) | operateType:enum, bonusType:enum |
| 1353 | DungeonSweepReq | Client → Server | e.handleDungeonSweep(sess, pkt) (engine.go:507) | dungeon_id:uint32 |
| 1365 | GetOneTypeLifePictorialBookCountReq | Client → Server | e.HandlePictorialBookCount(sess, pkt) (engine.go:509) | life_type:enum |
| 1369 | GetLifeInfoReq | Client → Server | e.HandleGetLifeInfo(sess, pkt) (engine.go:511) | life_type:enum |
| 1379 | CookingFoodReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1380, gamedata.LifeTypeCooking, "food_id") (engine.go:513) | food_id:uint32, hasCampFire:bool |
| 1381 | MakePropReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1382, gamedata.LifeTypeMaking, "make_id") (engine.go:515) | make_id:uint32 |
| 1383 | HandicraftReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1384, gamedata.LifeTypeHandicraft, "handicraft_id") (engine.go:517) | handicraft_id:uint32 |
| 1385 | SewingReq | Client → Server | e.handleLifeCraftTracked(sess, pkt, 1386, gamedata.LifeTypeSewing, "Sewing_id") (engine.go:519) | Sewing_id:uint32 |
| 1387 | GetLifeAchievementRewardReq | Client → Server | e.HandleLifeAchievementReward(sess, pkt) (engine.go:521) | achieve_id:uint32, life_type:enum |
| 1389 | LifeLeveUpReq | Client → Server | e.HandleLifeLevelUp(sess, pkt) (engine.go:523) | life_type:enum |
| 1391 | GetLifeAchieveReq | Client → Server | e.HandleGetLifeAchieve(sess, pkt) (engine.go:525) | life_type:enum |
| 1393 | LifeSkillLevelUpReq | Client → Server | e.HandleLifeSkillLevelUp(sess, pkt) (engine.go:527) | life_type:enum, skill_id:uint32, is_force_study:bool |
| 1395 | GetLifeSkillReq | Client → Server | e.HandleGetLifeSkill(sess, pkt) (engine.go:529) | life_type:enum |
| 1397 | FishingReq | Client → Server | e.HandleFishing(sess, pkt) (engine.go:531) | is_cancel:bool, fishing_box_id:uint32, fishing_rod_id:uint32, fishing_pond_id:uint32 |
| 1401 | GetWeaponReq | Client → Server | e.handleGetWeapon(sess, pkt) (engine.go:533) | weaponSystemType:enum, startIndex:uint32, endIndex:uint32 |
| 1403 | GetArmorReq | Client → Server | e.handleGetArmor(sess, pkt) (engine.go:535) | weaponSystemType:enum, startIndex:uint32, endIndex:uint32 |
| 1405 | GetPosterReq | Client → Server | e.handleGetPoster(sess, pkt) (engine.go:537) | startIndex:uint32, endIndex:uint32 |
| 1407 | TempPackItemDropReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1408) (engine.go:539) | index:uint32 |
| 1409 | TempPackItemStoreReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1410) (engine.go:541) | — |
| 1411 | TempPackSortReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1412) (engine.go:543) | — |
| 1413 | TempPackWearEquipReq | Client → Server | e.handleTempPackSimple(sess, pkt, 1414) (engine.go:545) | index:uint32, charId:uint32 |
| 1415 | GetAllCharacterEquipReq | Client → Server | e.handleGetAllCharacterEquip(sess, pkt) (engine.go:547) | — |
| 1417 | CharacterEquipUpdateReq | Client → Server | e.handleCharacterEquipUpdate(sess, pkt) (engine.go:549) | charId:uint32, equipmentPreset:message |
| 1419 | CharacterEquipPresetSwitchReq | Client → Server | e.handleCharacterEquipPresetSwitch(sess, pkt) (engine.go:551) | charId:uint32, presetIndex:uint32 |
| 1421 | PosterStarUpReq | Client → Server | e.handlePosterStarUp(sess, pkt) (engine.go:553) | posterInstanceId:uint32, costPosterInstanceId:uint32[] |
| 1423 | PosterIllustrationListReq | Client → Server | e.handlePosterIllustrationList(sess, pkt) (engine.go:555) | — |
| 1425 | PosterIllustrationRewardReq | Client → Server | e.handlePosterIllustrationReward(sess, pkt) (engine.go:557) | posterIllustrationId:uint32 |
| 1427 | LockEquipReq | Client → Server | e.handleLockEquip(sess, pkt) (engine.go:559) | instanceId:uint32, equipType:enum |
| 1443 | GachaListReq | Client → Server | e.handleGachaList(sess, pkt) (engine.go:561) | — |
| 1445 | GachaReq | Client → Server | e.handleGacha(sess, pkt) (engine.go:563) | gachaId:uint32, isSingle:bool |
| 1447 | GachaFullPickReq | Client → Server | e.handleGachaFullPick(sess, pkt) (engine.go:565) | gachaId:uint32, itemId:uint32 |
| 1449 | GachaRecordReq | Client → Server | e.handleGachaRecord(sess, pkt) (engine.go:567) | gachaId:uint32, page:uint32 |
| 1451 | GamePlayRewardReq | Client → Server | e.handleGamePlayReward(sess, pkt) (engine.go:569) | rewardId:uint32, num:uint32 |
| 1479 | GetCharacterAchievementListReq | Client → Server | e.handleGetCharacterAchievementList(sess, pkt) (engine.go:571) | characterId:uint32 |
| 1485 | GetCharacterAchievementBadgeAwardReq | Client → Server | e.handleCharacterAchievementBadgeAward(sess, pkt) (engine.go:573) | characterId:uint32, achievementId:uint32 |
| 1481 | GetCharacterAchievementAwardReq | Client → Server | e.handleGetCharacterAchievementAward(sess, pkt) (engine.go:575) | characterId:uint32, rewardIndex:uint32 |
| 1483 | GetCharacterAchievementUnlockPaymentReq | Client → Server | e.handleGetCharacterAchievementUnlockPayment(sess, pkt) (engine.go:577) | characterId:uint32 |
| 1511 | ChangeNickNameReq | Client → Server | e.handleChangeNickName(sess, pkt) (engine.go:579) | nickName:string, birthday:string |
| 1513 | ChangeSignReq | Client → Server | e.handleChangeSign(sess, pkt) (engine.go:581) | sign:string |
| 1515 | ChangeHeadReq | Client → Server | e.handleChangeHead(sess, pkt) (engine.go:583) | head:uint32 |
| 1517 | ChangePhoneBackgroundReq | Client → Server | e.handleChangePhoneBackground(sess, pkt) (engine.go:585) | phoneBackground:uint32 |
| 1521 | ChangePlayerSexReq | Client → Server | e.handleChangePlayerSex(sess, pkt) (engine.go:587) | sex:enum |
| 1523 | WorldLevelAchieveListReq | Client → Server | e.handleWorldLevelAchieveList(sess, pkt) (engine.go:589) | — |
| 1525 | UnlockWorldLevelReq | Client → Server | e.handleUnlockWorldLevel(sess, pkt) (engine.go:591) | world_level:uint32 |
| 1527 | ChangeWorldLevelReq | Client → Server | e.handleChangeWorldLevel(sess, pkt) (engine.go:593) | world_level:uint32 |
| 1529 | UnlockHeadListReq | Client → Server | e.handleUnlockHeadList(sess, pkt) (engine.go:595) | — |
| 1531 | PlayerLevelRewardReq | Client → Server | e.handlePlayerLevelReward(sess, pkt) (engine.go:597) | level:uint32 |
| 1539 | ChangePhoneCaseReq | Client → Server | e.handleChangePhoneCase(sess, pkt) (engine.go:599) | phoneCase:uint32 |
| 1589 | TutorialReq | Client → Server | e.handleTutorial(sess, pkt) (engine.go:601) | tutorial_id:uint32, tutorial_name:string |
| 1611 | PlayerAbilityListReq | Client → Server | e.handlePlayerAbilityList(sess, pkt) (engine.go:603) | — |
| 1613 | PlayerAbilityLevelUpReq | Client → Server | e.handlePlayerAbilityLevelUp(sess, pkt) (engine.go:605) | abilityId:uint32 |
| 1621 | PlayerVitalityReq | Client → Server | e.handlePlayerVitality(sess, pkt) (engine.go:607) | — |
| 1623 | PlayerVitalityBuyReq | Client → Server | e.handlePlayerVitalityBuy(sess, pkt) (engine.go:609) | — |
| 1631 | AbilityBadgeListReq | Client → Server | e.handleAbilityBadgeList(sess, pkt) (engine.go:611) | sceneId:uint32 |
| 1633 | AbilityBadgePageBoxActiveReq | Client → Server | e.handleAbilityBadgePageBoxActive(sess, pkt) (engine.go:613) | page:uint32, boxId:uint32 |
| 1635 | AbilityBadgePageRewardReq | Client → Server | e.handleAbilityBadgePageReward(sess, pkt) (engine.go:615) | page:uint32 |
| 1637 | AbilityBadgeAchieveRewardReq | Client → Server | e.handleAbilityBadgeAchieveReward(sess, pkt) (engine.go:617) | achieveIds:uint32[] |
| 1641 | UpdateTeamReq | Client → Server | e.handleUpdateTeam(sess, pkt) (engine.go:619) | char1:uint32, char2:uint32, char3:uint32 |
| 1645 | OutfitDyeUnlockIndexReq | Client → Server | e.handleOutfitDyeUnlockIndex(sess, pkt) (engine.go:621) | outfitId:uint32, index:uint32 |
| 1647 | OutfitDyeReq | Client → Server | e.handleOutfitDye(sess, pkt) (engine.go:623) | outfitId:uint32, uvy:float, pos:uint32, schemeIndex:uint32, addRateColorIndex:uint32, specifyColor:message |
| 1651 | OutfitColorantSelectReq | Client → Server | e.handleOutfitColorantSelect(sess, pkt) (engine.go:625) | outfitId:uint32, colorantItemId:uint32 |
| 1653 | OutfitRandomColorReq | Client → Server | e.handleOutfitRandomColor(sess, pkt) (engine.go:627) | outfitId:uint32, uvy:float |
| 1655 | OutFitDyeSaveReq | Client → Server | e.handleOutFitDyeSave(sess, pkt) (engine.go:629) | outfitId:uint32, schemeIndex:uint32, pos:uint32, isSaveDyeResult:bool |
| 1657 | OutfitPresetUpdateReq | Client → Server | e.handleOutfitPresetUpdate(sess, pkt) (engine.go:631) | charId:uint32, preset:message |
| 1659 | OutfitPresetSwitchReq | Client → Server | e.handleOutfitPresetSwitch(sess, pkt) (engine.go:633) | charId:uint32, usePresetIndex:uint32 |
| 1661 | OutfitHideSwitchReq | Client → Server | e.handleOutfitHideSwitch(sess, pkt) (engine.go:635) | charId:uint32, hideInfo:message |
| 1671 | UpdateCharacterAppearanceReq | Client → Server | e.handleUpdateCharacterAppearance(sess, pkt) (engine.go:637) | charId:uint32, appearance:message |
| 1675 | ShopInfoReq | Client → Server | e.handleShopInfo(sess, pkt) (engine.go:639) | shopId:uint32 |
| 1677 | ShopBuyReq | Client → Server | e.handleShopBuy(sess, pkt) (engine.go:641) | shopId:uint32, gridId:uint32, buyTimes:uint32, itemId:uint32 |
| 1681 | PlaceFurnitureReq | Client → Server | e.handlePlaceFurniture(sess, pkt) (engine.go:643) | furnitureItemId:uint32, pos:message, rot:message, furnitureId:int64, layerNum:uint32 |
| 1683 | TakeOutFurnitureReq | Client → Server | e.handleTakeOutFurniture(sess, pkt) (engine.go:645) | furnitureId:int64, isPutInPackage:bool |
| 1685 | GetGardenInfoReq | Client → Server | e.handleGetGardenInfo(sess, pkt) (engine.go:647) | — |
| 1687 | SwitchGardenStatusReq | Client → Server | e.handleSwitchGardenStatus(sess, pkt) (engine.go:649) | isOpen:bool, password:string |
| 1693 | DoLikesReq | Client → Server | e.handleDoLikes(sess, pkt) (engine.go:651) | — |
| 1701 | WeaponInscriptionInlaidReq | Client → Server | e.handleWeaponInscriptionInlaid(sess, pkt) (engine.go:653) | weaponInstanceId:uint32, inscriptionId:uint32 |
| 1703 | WeaponInscriptionRemoveReq | Client → Server | e.handleWeaponInscriptionRemove(sess, pkt) (engine.go:655) | weaponInstanceId:uint32 |
| 1723 | AcceptQuestReq | Client → Server | e.handleAcceptQuest(sess, pkt) (engine.go:657) | questId:uint32, questType:enum |
| 1725 | ClaimQuestRewardReq | Client → Server | e.handleQuestClaimDispatch(sess, pkt) (engine.go:659) | questId:uint32, questType:enum |
| 1727 | FriendSearchReq | Client → Server | e.handleFriendSearch(sess, pkt) (engine.go:661) | searchArgs:string |
| 1729 | FriendAddReq | Client → Server | e.handleFriendAdd(sess, pkt) (engine.go:663) | player_id:uint32 |
| 1731 | FriendDelReq | Client → Server | e.handleFriendDel(sess, pkt) (engine.go:665) | player_id:uint32 |
| 1733 | FriendBlackReq | Client → Server | e.handleFriendBlack(sess, pkt) (engine.go:667) | player_id:uint32, isRemove:bool |
| 1735 | FriendHandleReq | Client → Server | e.handleFriendHandle(sess, pkt) (engine.go:669) | player_id:uint32, isAgree:bool |
| 1739 | FriendReq | Client → Server | e.handleFriendList(sess, pkt) (engine.go:671) | type:enum |
| 1741 | CollectingReq | Client → Server | e.handleCollecting(sess, pkt) (engine.go:673) | itemId:uint32 |
| 1743 | CollectionRewardReq | Client → Server | e.handleCollectionReward(sess, pkt) (engine.go:675) | itemId:uint32 |
| 1745 | TreasureBoxOpenReq | Client → Server | e.handleTreasureBoxOpen(sess, pkt) (engine.go:677) | boxType:enum, treasureBoxIndex:uint32, loc_type:enum |
| 1747 | TreasureBoxPickupReq | Client → Server | e.handleTreasureBoxPickup(sess, pkt) (engine.go:679) | boxType:enum, boxIndex:uint32, pickIndex:int32, loc_type:enum |
| 1749 | PickupReq | Client → Server | e.handlePickup(sess, pkt) (engine.go:681) | dropItemIndex:uint32, pickIndex:int32 |
| 1751 | GatherReq | Client → Server | e.handleGather(sess, pkt) (engine.go:683) | gatherItem:message |
| 1755 | GetAchieveGroupAwardReq | Client → Server | e.handleGetAchieveGroupAward(sess, pkt) (engine.go:685) | groupId:uint32 |
| 1757 | GetAchieveGroupListReq | Client → Server | e.handleGetAchieveGroupList(sess, pkt) (engine.go:687) | — |
| 1759 | GetOneAchieveAwardReq | Client → Server | e.handleGetOneAchieveAward(sess, pkt) (engine.go:689) | achieveId:uint32 |
| 1761 | GetAchieveOneGroupReq | Client → Server | e.handleGetAchieveOneGroup(sess, pkt) (engine.go:691) | groupId:uint32 |
| 1781 | SetFriendExtInfoReq | Client → Server | e.handleSetFriendExtInfo(sess, pkt) (engine.go:693) | playerId:uint32, data:message[] |
| 1801 | SceneSitChairReq | Client → Server | e.worldInteract.HandleSitChair(e, sess, pkt) (engine.go:695) | chairId:int64, seatId:int32, isSit:bool |
| 1803 | NpcTalkReq | Client → Server | e.handleNpcTalk(sess, pkt) (engine.go:697) | id:uint32, talkType:enum |
| 1819 | ExploreInitReq | Client → Server | e.handleExploreInit(sess, pkt) (engine.go:699) | — |
| 1821 | ExploreReq | Client → Server | e.handleExploreStart(sess, pkt) (engine.go:701) | exploreId:uint32, isActivity:bool |
| 1823 | ExploreQuickFinishReq | Client → Server | e.handleExploreQuickFinish(sess, pkt) (engine.go:703) | exploreId:uint32, isActivity:bool |
| 1825 | ExploreRewardReq | Client → Server | e.handleExploreReward(sess, pkt) (engine.go:705) | exploreId:uint32, isActivity:bool |
| 1827 | ExploreCancelReq | Client → Server | e.handleExploreCancel(sess, pkt) (engine.go:707) | exploreId:uint32, isActivity:bool |
| 1829 | ExploreCollectRewardReq | Client → Server | e.handleExploreCollectReward(sess, pkt) (engine.go:709) | exploreId:uint32, isActivity:bool |
| 1833 | IntervalStartReq | Client → Server | e.handleIntervalStart(sess, pkt) (engine.go:711) | — |
| 1835 | IntervalJoinReq | Client → Server | e.handleIntervalJoin(sess, pkt) (engine.go:713) | friendId:uint32, intervalParam:string |
| 1837 | IntervalQuickReq | Client → Server | e.handleIntervalQuick(sess, pkt) (engine.go:715) | — |
| 1839 | IntervalRewardReq | Client → Server | e.handleIntervalReward(sess, pkt) (engine.go:717) | friendId:uint32, intervalParam:string |
| 1841 | FriendIntervalInitReq | Client → Server | e.handleFriendIntervalInit(sess, pkt) (engine.go:719) | — |
| 1843 | SelfIntervalInitReq | Client → Server | e.handleSelfIntervalInit(sess, pkt) (engine.go:721) | — |
| 1851 | MonsterDeadReq | Client → Server | e.handleMonsterDead(sess, pkt) (engine.go:723) | monsterId:uint32, monsterIndex:uint32 |
| 1861 | ManualListReq | Client → Server | e.handleManualList(sess, pkt) (engine.go:725) | — |
| 1863 | ManualFlagUnlockReq | Client → Server | e.handleManualFlagUnlock(sess, pkt) (engine.go:727) | flagId:uint32 |
| 1865 | ManualFlagRewardReq | Client → Server | e.handleManualFlagReward(sess, pkt) (engine.go:729) | flagId:uint32 |
| 1871 | SceneProcessListReq | Client → Server | e.handleSceneProcessList(sess, pkt) (engine.go:731) | — |
| 1891 | SupplyBoxInfoReq | Client → Server | e.handleSupplyBoxInfo(sess, pkt) (engine.go:733) | — |
| 1893 | SupplyBoxRewardReq | Client → Server | e.handleSupplyBoxReward(sess, pkt) (engine.go:735) | — |
| 1901 | AreaCloseReq | Client → Server | e.handleAreaOperate(sess, pkt) (engine.go:737) | areaId:uint32 |
| 1903 | AreaUnlockReq | Client → Server | e.handleAreaOperate(sess, pkt) (engine.go:737) | areaId:uint32 |
| 1905 | AreaLevelUpReq | Client → Server | e.handleAreaOperate(sess, pkt) (engine.go:737) | areaId:uint32 |
| 1907 | AreaAchieveListReq | Client → Server | e.handleAreaAchieveList(sess, pkt) (engine.go:739) | areaId:uint32 |
| 1911 | PopEmojiReq | Client → Server | e.handlePopEmoji(sess, pkt) (engine.go:741) | emojiId:uint32 |
| 1913 | PlaceCampFireReq | Client → Server | e.worldInteract.HandlePlaceCampFire(e, sess, pkt) (engine.go:743) | pos:message, rot:message, actionId:uint32 |
| 1919 | SceneInterActionPlayStatusReq | Client → Server | e.handleSceneInterActionPlayStatus(sess, pkt) (engine.go:745) | actionStatus:message, pushType:enum |
| 1923 | RemoveCampFireReq | Client → Server | e.worldInteract.HandleRemoveCampFire(e, sess, pkt) (engine.go:747) | campFireId:uint32 |
| 1930 | ChangeChatChannelReq | Client → Server | e.handleChangeChatChannel(sess, pkt) (engine.go:749) | channel_id:uint32 |
| 1933 | SendChatMsgReq | Client → Server | e.handleSendChatMsg(sess, pkt) (engine.go:751) | type:enum, playerId:uint32, text:string, expression:uint32 |
| 1355 | ItemSweepReq | Client → Server | e.handleItemSweep(sess, pkt) (engine.go:753) | item_id:uint32, count:uint32, is_sweep:bool |
| 1951 | CollectVoiceRegionReq | Client → Server | e.handleCollectVoiceRegion(sess, pkt) (engine.go:755) | voiceId:uint32 |
| 1953 | CharacterDeadReq | Client → Server | e.handleCharacterDead(sess, pkt) (engine.go:757) | character_id:uint32 |
| 1955 | CharacterGatherWeaponUpdateReq | Client → Server | e.handleCharacterGatherWeaponUpdate(sess, pkt) (engine.go:759) | character_id:uint32, weapon_id:uint32 |
| 1957 | EquipDisassembleReq | Client → Server | e.handleEquipDisassemble(sess, pkt) (engine.go:761) | weaponIds:uint32[], armorIds:uint32[] |
| 1959 | ItemUseReq | Client → Server | e.handleItemUse(sess, pkt) (engine.go:763) | itemId:uint32, num:uint32, chooseItemId:uint32 |
| 1961 | WeaponStrengthReq | Client → Server | e.handleWeaponStrength(sess, pkt) (engine.go:765) | weaponInstanceId:uint32 |
| 1963 | ArmorStrengthReq | Client → Server | e.handleArmorStrength(sess, pkt) (engine.go:767) | armorInstanceId:uint32 |
| 1965 | OtherPlayerInfoReq | Client → Server | e.handleOtherPlayerInfo(sess, pkt) (engine.go:769) | playerId:uint32 |
| 1967 | SendActionReq | Client → Server | e.handleSendAction(sess, pkt) (engine.go:771) | actionId:uint32 |
| 1977 | MultipleActionAcceptReq | Client → Server | e.handleMultipleActionAccept(sess, pkt) (engine.go:773) | status:enum, actionId:uint32, fromPlayerId:uint32 |
| 1985 | ActivitySignInReq | Client → Server | e.handleActivitySignIn(sess, pkt) (engine.go:775) | activityId:uint32, day:uint32 |
| 1995 | ActivityRegularRewardReq | Client → Server | e.handleActivityRegularReward(sess, pkt) (engine.go:777) | activityId:uint32, param:uint32, poolType:uint32 |
| 1991 | ActivityQuestRewardReq | Client → Server | e.handleActivityQuestReward(sess, pkt) (engine.go:779) | activityId:uint32, param:uint32, isProgress:bool |
| 1997 | GetCollectItemIdsReq | Client → Server | e.handleGetCollectItemIds(sess, pkt) (engine.go:781) | — |
| 1999 | ClapReq | Client → Server | e.handleClap(sess, pkt) (engine.go:783) | isCancel:bool, position:message, forward:message, movementId:uint32 |
| 2003 | ThrowDiceReq | Client → Server | e.handleThrowDice(sess, pkt) (engine.go:785) | diceId:uint32, position:message, pips:uint32 |
| 2013 | PrivateChatMsgRecordReq | Client → Server | e.handlePrivateChatMsgRecord(sess, pkt) (engine.go:787) | targetPlayerId:uint32 |
| 2111 | AbyssInfoReq | Client → Server | e.handleAbyssInfo(sess, pkt) (engine.go:789) | — |
| 2113 | AbyssQuestRewardReq | Client → Server | e.handleAbyssQuestReward(sess, pkt) (engine.go:791) | seasonId:uint32, conditionId:uint32 |
| 2115 | AbyssTeamUpdateReq | Client → Server | e.handleAbyssTeamUpdate(sess, pkt) (engine.go:793) | abyssTeam:message, dungeonId:uint32, teamIndex:uint32, bonus_type:enum |
| 2117 | AbyssTeamSwitchReq | Client → Server | e.handleAbyssTeamSwitch(sess, pkt) (engine.go:795) | bonus_type:enum |
| 2119 | AbyssFriendRankReq | Client → Server | e.handleAbyssFriendRank(sess, pkt) (engine.go:797) | seasonId:uint32 |
| 2121 | ActivityGiftRewardReq | Client → Server | e.handleActivityGiftReward(sess, pkt) (engine.go:799) | activityId:uint32, achieveId:uint32 |
| 2133 | GetActivityBattlePassLevelRewardReq | Client → Server | e.handleBattlePassLevelReward(sess, pkt) (engine.go:801) | activityBattlePassId:uint32, level:uint32, isGetFreeReward:bool |
| 2135 | GetActivityBattlePassQuestRewardReq | Client → Server | e.handleBattlePassQuestReward(sess, pkt) (engine.go:803) | activityBattlePassId:uint32, achieveId:uint32 |
| 2170 | ReportReq | Client → Server | e.handleReport(sess, pkt) (engine.go:805) | report_status:enum, chat_channel:enum, reported_player_id:uint32, reported_role_name:string, reported_role_level:int32, reason:string, chat_content:string, code:int64 |
| 2201 | ClientLogAuthReq | Client → Server | e.handleClientLogAuth(sess, pkt) (engine.go:807) | player_id:uint32, log_server_token:string, device_id:string, os:string, os_version:string, app_version:string, network_type:string, game_launch_time (not read by the current handler, unit to be confirmed), device_model:string |
| 2205 | GardenLikeRecordReq | Client → Server | e.handleGardenLikeRecord(sess, pkt) (engine.go:809) | — |
| 2207 | OptionalUpPoolItemReq | Client → Server | e.handleOptionalUpPoolItem(sess, pkt) (engine.go:811) | gacha_id:uint32, poo_id:uint32, item_id:uint32 |
| 2213 | CharacterReviveReq | Client → Server | e.handleCharacterRevive(sess, pkt) (engine.go:813) | character_id:uint32 |
| 2301 | GenericGameAReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2302) (engine.go:815) | generic_msg_id:uint32, params:message[], param_map:message |
| 2303 | GenericGameBReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2304) (engine.go:817) | generic_msg_id:uint32, params:message[], param_map:message |
| 2305 | GenericSceneAReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2306) (engine.go:819) | generic_msg_id:uint32, params:message[], param_map:message |
| 2307 | GenericSceneBReq | Client → Server | HandleGeneric(e, e.mp, sess, pkt, 2308) (engine.go:821) | generic_msg_id:uint32, params:message[], param_map:message |
| 2313 | ChangeIsHideBirthdayReq | Client → Server | e.handleChangeIsHideBirthday(sess, pkt) (engine.go:823) | — |
| 2315 | TransmitSceneReq | Client → Server | e.handleTransmitScene(sess, pkt) (engine.go:825) | friend_id:uint32 |
| 2317 | ChangeHideTypeReq | Client → Server | e.handleChangeHideType(sess, pkt) (engine.go:827) | hide_type:enum |
| 2507 | HandingFurnitureReq | Client → Server | e.handleHandingFurniture(sess, pkt) (engine.go:829) | itemId:uint32 |
| 2509 | TakeOutHandingFurnitureReq | Client → Server | e.handleTakeOutHandingFurniture(sess, pkt) (engine.go:831) | furnitureId:int64 |
| 2511 | SceneTransmitReq | Client → Server | e.handleSceneTransmit(sess, pkt) (engine.go:833) | player_id:uint32 |
| 2571 | GetExpressAddressReq | Client → Server | e.handleGetExpressAddress(sess, pkt) (engine.go:835) | — |
| 2573 | UploadExpressAddressReq | Client → Server | e.handleUploadExpressAddress(sess, pkt) (engine.go:837) | name:string, phone:string, address:string, items:message[] |
| 2575 | CollectMoonReq | Client → Server | e.handleCollectMoon(sess, pkt) (engine.go:839) | moonId:uint32 |
| 2577 | GetCollectMoonInfoReq | Client → Server | e.handleGetCollectMoonInfo(sess, pkt) (engine.go:841) | sceneId:uint32 |
| 2585 | BlessTreeReq | Client → Server | e.handleBlessTree(sess, pkt) (engine.go:843) | defId:uint32 |
| 2587 | BlessTreeUnlockReq | Client → Server | e.handleBlessTreeUnlock(sess, pkt) (engine.go:845) | defId:uint32, treeId:uint32 |
| 2602 | DailyTaskExchangeReq | Client → Server | e.handleDailyTaskExchange(sess, pkt) (engine.go:847) | exchange_all:bool |
| 2611 | GardenFurnitureRemoveAllReq | Client → Server | e.handleGardenFurnitureRemoveAll(sess, pkt) (engine.go:849) | — |
| 2615 | GardenFurnitureSaveReq | Client → Server | e.handleGardenFurnitureSave(sess, pkt) (engine.go:851) | scheme_id:uint32 |
| 2617 | GardenFurnitureApplySchemeReq | Client → Server | e.handleGardenFurnitureApplyScheme(sess, pkt) (engine.go:853) | scheme_id:uint32 |
| 2619 | GardenSchemeFurnitureListReq | Client → Server | e.handleGardenSchemeFurnitureList(sess, pkt) (engine.go:855) | scheme_id:uint32 |
| 2621 | GardenFurnitureSchemeSetNameReq | Client → Server | e.handleGardenFurnitureSchemeSetName(sess, pkt) (engine.go:857) | scheme_id:uint32, name:string |
| 2623 | GardenFurnitureSchemeReq | Client → Server | e.handleGardenFurnitureScheme(sess, pkt) (engine.go:859) | — |
| 2625 | GardenPlaceCharacterReq | Client → Server | e.handleGardenPlaceCharacter(sess, pkt) (engine.go:861) | character_id:uint32, furniture_id:int64, seat_id:int32, is_remove:bool |
| 2635 | ActivityTurntableDrawReq | Client → Server | e.handleActivityTurntableDraw(sess, pkt) (engine.go:863) | activity_id:uint32, draw_times:uint32 |
| 2637 | ActivityTurntableRecordReq | Client → Server | e.handleActivityTurntableRecord(sess, pkt) (engine.go:865) | activity_id:uint32, page:uint32 |
| 2631 | UpdatePlayerAppearanceReq | Client → Server | e.handleUpdatePlayerAppearance(sess, pkt) (engine.go:867) | appearance:message |
| 2651 | UseItemFriendIntimacyReq | Client → Server | e.handleUseItemFriendIntimacy(sess, pkt) (engine.go:869) | item_id:uint32, friend_id:uint32 |
| 2661 | AbyssAllServerRankReq | Client → Server | e.handleAbyssAllServerRank(sess, pkt) (engine.go:871) | seasonId:uint32, bonus_type:enum |
| 2671 | ChangeMusicalItemReq | Client → Server | e.handleChangeMusicalItem(sess, pkt) (engine.go:873) | source:enum, musical_item_instance_id:int64 |
| 2673 | PlayMusicNoteReq | Client → Server | e.handlePlayMusicNote(sess, pkt) (engine.go:875) | music_note_id:uint32, join_player_id:uint32 |
| 2681 | WishListOperateReq | Client → Server | e.handleWishListOperate(sess, pkt) (engine.go:877) | operateType:enum, shopId:uint32, gridId:uint32 |
| 2683 | WishListByShopIdReq | Client → Server | e.handleWishListByShopID(sess, pkt) (engine.go:879) | shopId:uint32, gridId:uint32 |
| 2685 | WishListByFriendIdReq | Client → Server | e.handleWishListByFriendID(sess, pkt) (engine.go:881) | playerId:uint32 |
| 2689 | WishListBuyReq | Client → Server | e.handleWishListBuy(sess, pkt) (engine.go:883) | playerId:uint32, info:message |
| 2695 | SPOperateReq | Client → Server | e.handleSPOperate(sess, pkt) (engine.go:885) | operateType:enum, password:string, old_password:string |
| 2701 | BossRushInfoReq | Client → Server | e.handleBossRushInfo(sess, pkt) (engine.go:887) | season_id:uint32 |
| 2703 | BossRushStartChallengeReq | Client → Server | e.handleBossRushStartChallenge(sess, pkt) (engine.go:889) | season_id:uint32, stage_index:int32 |
| 2705 | BossRushEnterStageReq | Client → Server | e.handleBossRushEnterStage(sess, pkt) (engine.go:891) | season_id:uint32, characters:uint32[] |
| 2707 | BossRushStartBattleReq | Client → Server | e.handleBossRushStartBattle(sess, pkt) (engine.go:893) | season_id:uint32 |
| 2709 | BossRushLeaveStageReq | Client → Server | e.handleBossRushLeaveStage(sess, pkt) (engine.go:895) | season_id:uint32, total_damage_hp:uint64, win:bool, battle_info:message |
| 2711 | BossRushFriendRankReq | Client → Server | e.handleBossRushFriendRank(sess, pkt) (engine.go:897) | season_id:uint32 |
| 2713 | BossRushFriendDetailReq | Client → Server | e.handleBossRushFriendDetail(sess, pkt) (engine.go:899) | player_id:uint32 |
| 2715 | BossRushTerminateChallengeReq | Client → Server | e.handleBossRushTerminateChallenge(sess, pkt) (engine.go:901) | season_id:uint32 |
| 2717 | BossRushQuestRewardReq | Client → Server | e.handleBossRushQuestReward(sess, pkt) (engine.go:903) | season_id:uint32, achieve_id:uint32 |
| 2731 | RestaurantGameInfoReq | Client → Server | e.handleRestaurantGameInfo(sess, pkt) (engine.go:905) | activity_id:uint32 |
| 2733 | RestaurantGameOperateReq | Client → Server | e.handleRestaurantGameOperate(sess, pkt) (engine.go:907) | activity_id:uint32, type:enum, buy_pool_id:uint32, grid:uint32[] |
| 2735 | RestaurantGameEatReq | Client → Server | e.handleRestaurantGameEat(sess, pkt) (engine.go:909) | customer_index:uint32, grid:uint32, activity_id:uint32 |
| 2739 | RestaurantGameQuestRewardReq | Client → Server | e.handleRestaurantGameQuestReward(sess, pkt) (engine.go:911) | quest_id:uint32, activity_id:uint32 |
| 2747 | SetRoomDecorReq | Client → Server | e.handleSetRoomDecor(sess, pkt) (engine.go:913) | decor_list:message[] |
| 2765 | SceneSitVehicleReq | Client → Server | e.worldInteract.HandleSitVehicle(e, sess, pkt) (engine.go:915) | chairId:uint32, seatId:int32, isSit:bool |
| 2252 | ActivityInviteRewardClaimReq | Client → Server | e.handleActivityInviteRewardClaim(sess, pkt) (engine.go:917) | activity_id:uint32, condition_id:uint32 |
| 2254 | InviteCodeUseReq | Client → Server | e.handleInviteCodeUse(sess, pkt) (engine.go:919) | code:string |
| 2263 | AccountNameBindingCancelReq | Client → Server | e.handleAccountNameBindingCancel(sess, pkt) (engine.go:921) | — |
| 4501 | ActivitySandbagRewardReq | Client → Server | e.handleActivitySandbagReward(sess, pkt) (engine.go:923) | activity_id:uint32, reward_type:enum, seq_list:uint32[] |
| 4503 | ActivitySandbagHitReq | Client → Server | e.handleActivitySandbagHit(sess, pkt) (engine.go:925) | activity_id:uint32, npc_id:uint32, hit_count:uint32 |
| 4511 | ActivityRecallRewardClaimReq | Client → Server | e.handleActivityRecallRewardClaim(sess, pkt) (engine.go:927) | activity_id:uint32, condition_id:uint32 |
| 4515 | ActivityUploadWishTxtReq | Client → Server | e.handleActivityUploadWishTxt(sess, pkt) (engine.go:929) | txt:string, activity_id:uint32 |
| 4519 | ActivityKoiUseItemReq | Client → Server | e.handleActivityKoiUseItem(sess, pkt) (engine.go:931) | num:uint32, activity_id:uint32 |
| 4521 | TreasureDigReq | Client → Server | e.handleTreasureDig(sess, pkt) (engine.go:933) | treasure_id:uint32 |
| 4523 | TreasureIllustrationInfoReq | Client → Server | e.handleTreasureIllustrationInfo(sess, pkt) (engine.go:935) | — |
| 4525 | TreasureIllustrationRewardReq | Client → Server | e.handleTreasureIllustrationReward(sess, pkt) (engine.go:937) | archaeology_type:enum, id:uint32 |
| 4527 | GetTreasureAchieveRewardReq | Client → Server | e.handleGetTreasureAchieveReward(sess, pkt) (engine.go:939) | achieve_id:uint32, archaeology_type:enum |
| 4531 | PetCaptureReq | Client → Server | e.handlePetCapture(sess, pkt) (engine.go:941) | monster_id:uint32, hp:uint32, max_hp:uint32, catcher_id:uint32, catch_area_id:uint32 |
| 4533 | PetRenameReq | Client → Server | e.handlePetRename(sess, pkt) (engine.go:943) | pet_instance_id:uint32, name:string |
| 4535 | PetDecomposeReq | Client → Server | e.handlePetDecompose(sess, pkt) (engine.go:945) | pet_instance_ids:uint32[] |
| 4539 | GetPetReq | Client → Server | e.handleGetPet(sess, pkt) (engine.go:947) | startIndex:uint32, endIndex:uint32 |
| 4541 | ChangePetReq | Client → Server | e.handleChangePet(sess, pkt) (engine.go:949) | pet_instance_id:uint32 |
| 4543 | ChooseGachaReq | Client → Server | e.handleChooseGacha(sess, pkt) (engine.go:951) | choose_gacha_pool:uint32, gacha_id:uint32 |
| 2101 | CreatePayOrderReq | Client → Server | HandleCreatePayOrder(e, sess, pkt) (engine.go:953) | shopId:uint32, gridId:uint32, productName:string, productDescription:string, blibliPCSignParam:string, toPlayerId:uint32, poolId:uint32 |
| 2131 | ActivityBattlePassBuyExpReq | Client → Server | HandleBattlePassBuyExp(e, sess, pkt) (engine.go:955) | activityBattlePassId:uint32 |
| 2151 | UseRedemptionCodeReq | Client → Server | HandleUseRedemptionCode(e, sess, pkt) (engine.go:957) | code:string |
| 2209 | ActionStudyReq | Client → Server | e.worldInteract.HandleActionStudy(e, sess, pkt) (engine.go:959) | playerId:uint32, actionId:uint32 |
| 2309 | MonthCardRewardReq | Client → Server | HandleMonthCardReward(e, sess, pkt) (engine.go:961) | — |
| 2406 | MPTeamCreateReq | Client → Server | e.mp.HandleTeamCreate(e, sess, pkt) (engine.go:963) | team_name:string, mode_id:uint32, sub_mode_id:uint32, character_id:uint32 |
| 2412 | MPSwapCharacterReq | Client → Server | e.mp.HandleSwapCharacter(e, sess, pkt) (engine.go:965) | character_id:uint32 |
| 2414 | MPBeaconActionReq | Client → Server | e.mp.HandleBeaconAction(e, sess, pkt) (engine.go:967) | action:enum, position:message, rotation:message |
| 2419 | MPTeamGameModeChangeReq | Client → Server | e.mp.HandleGameModeChange(e, sess, pkt) (engine.go:969) | mode_id:uint32, sub_mode_id:uint32 |
| 2422 | MPTeamInfoReq | Client → Server | e.mp.HandleTeamInfo(e, sess, pkt) (engine.go:971) | team_id:uint32 |
| 2431 | MPGameStartReq | Client → Server | e.mp.HandleGameStart(e, sess, pkt) (engine.go:973) | — |
| 2441 | MPTeamRenameReq | Client → Server | e.mp.HandleTeamRename(e, sess, pkt) (engine.go:975) | new_name:string |
| 2443 | MPTeamInviteReq | Client → Server | e.mp.HandleTeamInvite(e, sess, pkt) (engine.go:977) | target_id:uint32 |
| 2445 | MPTeamJoinReq | Client → Server | e.mp.HandleTeamJoin(e, sess, pkt) (engine.go:979) | team_id:uint32, character_id:uint32 |
| 2447 | MPTeamQuitReq | Client → Server | e.mp.HandleTeamQuit(e, sess, pkt) (engine.go:981) | — |
| 2449 | MPTeamKickMemberReq | Client → Server | e.mp.HandleTeamKick(e, sess, pkt) (engine.go:983) | target_id:uint32 |
| 2451 | MPTeamDismissReq | Client → Server | e.mp.HandleTeamDismiss(e, sess, pkt) (engine.go:985) | — |
| 2469 | MPBeaconPlayerReadyReq | Client → Server | e.mp.HandleBeaconReady(e, sess, pkt) (engine.go:987) | team_id:uint32, is_ready:bool |
| 2501 | MPPlayRoomEventReq | Client → Server | e.mp.HandleRoomEvent(e, sess, pkt) (engine.go:989) | events:message[] |
| 2505 | MPPlayRoomReadyReq | Client → Server | e.mp.HandleRoomReady(e, sess, pkt) (engine.go:991) | ready:bool |
| 2515 | MPPlayRoomRewardInfoReq | Client → Server | e.mp.HandleRoomRewardInfo(e, sess, pkt) (engine.go:993) | — |
| 2517 | MPPlayRoomExitReq | Client → Server | e.mp.HandleRoomExit(e, sess, pkt) (engine.go:995) | — |
| 2521 | UploadFGBytesReq | Client → Server | e.handleUploadFGBytes(sess, pkt) (engine.go:997) | info:bytes |
| 2531 | BuyGameCoinReq | Client → Server | e.handleBuyGameCoin(sess, pkt) (engine.go:999) | buy_count:uint32 |
| 2535 | UnfreezePlayerActionReq | Client → Server | e.handleUnfreezePlayerAction(sess, pkt) (engine.go:1001) | verification_code:uint32 |
| 2551 | UploadPhotoShareReq | Client → Server | e.photos.HandleUpload(e, sess, pkt) (engine.go:1003) | file:bytes, title:string, tag1:string, tag2:string, camera_param:message, is_activity:bool, tag3:string |
| 2553 | ChangePhotoShareTitleReq | Client → Server | e.photos.HandleChangeTitle(e, sess, pkt) (engine.go:1005) | code:int64, title:string, tag1:string, tag2:string |
| 2555 | PhotoShareSearchReq | Client → Server | e.photos.HandleSearch(e, sess, pkt) (engine.go:1007) | search_type:enum, text_type:enum, text:string, startIndex:uint32, endIndex:uint32 |
| 2557 | PhotoShareDetailReq | Client → Server | e.photos.HandleDetail(e, sess, pkt) (engine.go:1009) | code:int64, search_type:enum |
| 2559 | OperatePhotoShareReq | Client → Server | e.photos.HandleOperate(e, sess, pkt) (engine.go:1011) | code:int64, operate_type:enum, activity_id:uint32 |
| 2561 | PhotoShareCopyFashionDyeReq | Client → Server | e.photos.HandleCopyFashionDye(e, sess, pkt) (engine.go:1013) | code:int64, outfit:message, activity_id:uint32 |
| 2563 | PhotoSharePaymentAddUploadGridReq | Client → Server | e.photos.HandleAddUploadGrid(e, sess, pkt) (engine.go:1015) | — |
| 2581 | EmotionMoonInteractReq | Client → Server | e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt) (engine.go:1017) | emotionMoonId:uint32 |
| 2743 | PlaceMoonSpotReq | Client → Server | e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt) (engine.go:1019) | operate:enum, data:message |
| 3001 | InheritCodeUseReq | Client → Server | HandleInheritCodeUse(e, sess, pkt) (engine.go:1021) | code:string |
| 4513 | RecallCodeUseReq | Client → Server | HandleRecallCodeUse(e, sess, pkt) (engine.go:1023) | code:string |
| 4600 | GomokuSinglePlayerRewardReq | Client → Server | e.gomoku.HandleSingleReward(e, sess, pkt) (engine.go:1025) | board:int32[], is_use_game_coin:bool, self:int32, lastRow:int32, lastCol:int32 |
| 4602 | GomokuOnlinePlayerReadyReq | Client → Server | e.gomoku.HandleOnlineReady(e, sess, pkt) (engine.go:1027) | id:int64, coin_num:uint32 |
| 4604 | GomokuOnlinePlayerWatchReq | Client → Server | e.gomoku.HandleOnlineWatch(e, sess, pkt) (engine.go:1029) | id:int64 |
| 4609 | GetGomokuOnlineChessboardReq | Client → Server | e.gomoku.HandleGetChessboard(e, sess, pkt) (engine.go:1031) | id:int64 |
| 4611 | GomokuOnlinePlayerPlaceStoneReq | Client → Server | e.gomoku.HandlePlaceStone(e, sess, pkt) (engine.go:1033) | id:int64, row:int32, col:int32 |
| 4614 | GomokuOnlinePlayerLeaveReq | Client → Server | e.gomoku.HandleLeave(e, sess, pkt) (engine.go:1035) | id:int64 |
| 4617 | GomokuOnlinePlayerStartPlayReq | Client → Server | e.gomoku.HandleStartPlay(e, sess, pkt) (engine.go:1037) | id:int64 |

### 3.2 Complete Login Burst Sequence

| Step | Uplink | Downlink | Handling location | Key fields and units |
| --- | --- | --- | --- | --- |
| 1 | 1001 `VerifyLoginTokenReq` | 1002 `VerifyLoginTokenRsp` | `engine.go:1112-1196` | Request: `login_token`, `sdkUid`, `device_uuid`, `account_type` (defaults to 16666 in the request); response: `account_type`, `device_uuid`, `is_server_open=true`, `sdkUid`, `user_id`, `time_left=4294967295` (uint32 sentinel, unit to be confirmed) |
| 2 | 1003 `PlayerLoginReq` | 1004 `PlayerLoginRsp` | `engine.go:1257-1329` | Request: `is_reconnect`, `client_seq_id`, `server_seq_id`, `force_scene_id`; response: `server_time_ms` is a Unix millisecond timestamp carried as a string (`now.UnixMilli()`, `engine.go:1322`), `register_time` is a Unix second timestamp (`engine.go:1246`), `server_time_zone=28800` (value from the source, unit to be confirmed), `region_name` (uses `example` when absent from configuration), `client_log_server_token` |
| 3 | 1005 `PlayerMainDataReq` | 1006 `PlayerMainDataRsp` | `engine.go:1331-1395` | `create_time` is a Unix second timestamp; `accountType=16666`; `unlockFunctions` comes from `allUnlockFunctions()`; `sex` is converted to an enum name via `sexEnumName`; `scene_id` / `channel_id` come from the profile |
| 4 | — | 1720 `AchieveNotice` | `engine.go:1399`, `progression.go:1556` | Backfills achievement progress from stored data; skipped when `e.tables == nil` |
| 5 | — | 1520 `PlayerLevelExpNotice` | `engine.go:1400`, `engine.go:2577-2586` | `level` / `exp` are absolute values from the profile; used for synchronization after a memorial server raises the level |
| 6 | — | 1352 `PlayerTimeOffsetNotice` | `engine.go:1401`, `engine.go:2687-2696` | `server_real_time` is a Unix millisecond timestamp; `player_time_offset` is a second-level offset set to 0 at login, and the proto3 zero value is omitted from the packet |
| 7 | — | 1984 / 1990 / 1994 / 2124 / 2138 / 2634, a six-packet event initialization burst | `engine.go:1405`, `ext_routes.go:239-250` | `openTime` / `closeTime` are millisecond values of the event window; not sent when `e.tables == nil` (`activity.go:89-91`) |
| 8 | — | 1400 `PackNotice` (up to 250 items per frame) | `engine.go:1410-1451`, `unlock.go:205-220` | Sends statically renderable inventory items first, then appends persisted weapon instances; an empty result still produces one empty frame; `tempPackMaxSize` is 50 for an empty packet |
| 9 | — | 1706 `ShopInitNotice` | `engine.go:1452`, `shop.go:107-127` | `playerShop` is omitted when tables are missing, and `StatusCode_OK` is still returned |
| 10 | — | 2601 `DailyTaskUpdateNotice` | `engine.go:1453` | Daily task initialization snapshot |
| 11 | — | 1940 / 2010 / 1580 / 2584 / 1454 / 1400 (cosmetics batch) | `unlock.go:139-223` | 1940 is sent whether or not the expression list is empty; 2010/1580 are sent only when the corresponding IDs are non-empty; `tress` in 2584 is keyed by tree ID strings; `blessTreeTimeLayout="2006-01-02 15:04:05"` is parsed in the local time zone; cosmetics 1400 carries 250 items per frame |
| 12 | — | 1931 `ChangeChatChannelRsp` | `engine.go:1455-1458` | `channel_id` comes from the profile |
| 13 | — | 1016 `SceneDataNotice` | `engine.go:1460`, `engine.go:1632-1657` | Builds a full scene snapshot after joining the channel; `data.tod_time` is the number of seconds in the day (`world_interact.go:998-1001`) |
| 14 | — | 1922 (one frame per same-channel player with a persisted pose) | `engine.go:1659-1675` | Unicast only to the newly joined player, with `actionStatus` / `pushType` / `playerId` |
| 15 | — | 1206 `PlayerSceneSyncDataNotice` (snapshots of existing players in the same channel) | `engine.go:1677-1684` | Encoded directly with `dynamicpb` by `buildSceneSyncNoticeBytes`, without JSON |
| 16 | — | 1938 `ChatMsgRecordInitNotice` | `engine.go:1686-1698` | Catches up recent chat records for the scene channel, up to 50 messages (`engine.go:2160-2166`) |
| 17 | — | 1208 `ServerSceneSyncDataNotice` (ENTER, other players only) | `engine.go:1700-1705` | `action_type=SceneActionType_ENTER`, carrying a `player` snapshot |
| 18 | 1007 `PlayerPingReq` | 1008 `PlayerPingRsp` | `engine.go:1708-1719` | Both `client_time_ms` and `server_time_ms` are millisecond timestamps; the request field descriptor is `int64`, but after `protojson` decodes it into JSON it is carried as a string, and the handler reads it as a string as well |

Frame-count note: the number of downlink frames after 1005 is not fixed — event snapshots, wishing trees, chat history, and the number of players in the channel all change it; `engine_test.go` uses "collect all required MsgIDs" rather than a fixed frame count (`engine_test.go:151-178`), and the scene snapshot case widens its read window to 40 frames (`engine_test.go:611-614`).

### 3.3 Other Key Status Code Fallbacks

| Trigger condition | Downlink and status code | Location |
| --- | --- | --- |
| An unauthenticated session (`pid==0`) sends a message other than 1001/2201 | Adjacent `Rsp` + `StatusCode_ACCOUNT_UNAUTH`; silent if it cannot be constructed safely | `engine.go:387-393`, `engine.go:1066-1094` |
| 1001 token is invalid | 1002 + `StatusCode_INVALID_TOKEN`, then `sess.Close()` | `engine.go:1122-1134` |
| The 1001 session is already bound to another account | 1002 + `StatusCode_FAIL` | `engine.go:1140-1145` |
| The 1201 follow target is offline | 1202 + `StatusCode_CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL`, echoing `target_player_id` | `engine.go:1800-1809` |
| The 1201 target is online but is not a teammate or friend | 1202 + `StatusCode_BAD_REQ` | `engine.go:1813-1822` |
| 2201 token mismatch or unauthenticated session | 2202 + `StatusCode_INVALID_TOKEN` | `engine.go:2409-2420` |
| 2587 primary table or node configuration is missing | 2588 + `StatusCode_BAD_REQ`, with no hard-coded reward fallback | `world_dungeon.go:2705-2716` |
| An unrouted real `Req` whose adjacent `Rsp` contains a `status` enum | Adjacent `Rsp` + `StatusCode_OK`; no fallback for `Notice` messages or unassigned MsgIDs | `engine.go:1039-1050`, `protocol/registry.go:340-352` |

## 4. Configuration Table Dependencies

`e.tables` is injected by `SetTables` (`engine.go:260-264`); `LoadSheet(excel, sheet)` returns a map keyed by the row field `ID` (int32) (`gamedata.go:676-681`, `gamedata.go:743-754`), and `sheetIDs` takes those keys and sorts them in ascending order (`gamedata.go:1567-1581`). The table below lists only tables read directly by `engine.go` and `unlock.go`; indirect dependencies are listed separately.

| Table (Excel.sheet) | Primary key / index key | Use in this module | Fallback when missing | Location |
| --- | --- | --- | --- | --- |
| `PlayerUnlock.PlayerUnlock` | Row `ID` | 1006 `unlockFunctions` full feature unlock | Falls back to 19 hard-coded IDs: 13 `100000xxx` plus `101000000..101000005`; 1006 still returns `StatusCode_OK` | `engine.go:1373`, `unlock.go:35-56`, `gamedata.go:1598` |
| `Expression.Expression` | Row `ID` | 1940 `expressionId` | An empty list still sends one 1940 frame | `unlock.go:140-150`, `gamedata.go:1599` |
| `Action.ActionInfo` | Row `ID` | 2010 `actionIdLst` / `studyAction` | 2010 is not sent when the ID list is empty | `unlock.go:161-167`, `gamedata.go:1600` |
| `Flag.Flag` | Row `ID` | 1580 `flagIds` | 1580 is not sent when the ID list is empty | `unlock.go:168-173`, `gamedata.go:1601` |
| `Fashion.FashionInfo`, `Umbrella.Umbrella`, `Pendant.Pendant` | Row `ID` | Aggregates `CosmeticItemIDs` for virtual delivery in the login 1400 packet | Nothing appended when the corresponding sheet has no rows | `gamedata.go:1607-1614`, `unlock.go:186` |
| `BagItemTag ∈ {33,39,42,44}` in `Item.Item` | Row `ID` | Appends cosmetics IDs for wallpapers / phone cases / avatar frames / badges | Nothing appended | `gamedata.go:1615-1623` |
| `BlessingTree.BlessingTree` | Row `ID`; fields `OpeningTime` / `ClosingTime` / `BlessingTreeInfoID` | 2584 tree snapshot and time-window checks | 2584/1454 are not sent when `e.tables` or `BlessTrees` is empty; a tree is skipped when its time string fails to parse | `unlock.go:61-69`, `unlock.go:96-134`, `unlock.go:174-184`, `gamedata.go:1630-1649` |
| `BlessingTree.BlessingTreeInfo` | Row `ID` = `InfoID`; node key `BoxID`, from `BlessingTreeInfoGroupInfo` | 2587 cost/reward nodes; nodes with `RelateBoxID=0` are inferred as root nodes | 2588 + `StatusCode_BAD_REQ`, with no hard-coded rewards | `gamedata.go:1650-1685`, `unlock.go:74-91`, `world_dungeon.go:2708-2715` |
| `MoonStone.StoneAreaData` | Row `ID`, with `BadgeAreas` keyed by `SceneID` | Appends the badge-area unlock item `UnlockItemID` to the login 1400 packet | Nothing appended; no error status returned | `gamedata.go:2006-2029`, `unlock.go:187-202` |
| `Level.PlayerLevel` | Maximum row `ID` | Cap for `maxPlayerLevel()` | Falls back to 50 | `engine.go:1198-1203`, `gamedata.go:1786-1792` |
| `Level.WorldLevel` | Maximum row field `Level` (IDs are 1..6, Level is 0..5) | Cap for `maxWorldLevel()` | Falls back to 5 | `engine.go:1205-1210`, `gamedata.go:1793-1801` |
| `SceneConfigs` (`ScenesConfigAsset.json`) | Scene or dungeon ID; takes `Borns[0]` | Player spawn point for 1016 and dungeon spawns for 1336/1332 | `BornPoint` resolves an exact row and `SceneSpawnPoint` allows the main-city fallback; when both miss, the 11 built-in scenes in `ResolveDefaultSpawn` apply and unknown scenes use hub city 9999 `(2415,-1,960)` | `engine.go:1830-1837`, `world_dungeon.go:2542-2550`, `scenes.go:189-209`, `scene.go:616-640` |
| `Item.Item` (tags checked via `ItemTagForID`) | Item `ID` | Filters out equipment items in 1400 that cannot be rendered from static configuration alone | When `e.tables == nil`, `itemDetailPushSafe` returns false and the item is filtered out; the status code is unchanged | `engine.go:1420-1425`, `inventory.go:810-825` |

Indirect dependencies (read by cross-file helpers called from `engine.go` and not expanded here): `Shop*` tables affect the `playerShop` in 1706 via `buildShopInitNoticePayload` (`shop.go:107-127`); the main event table and the `ActivitySign` / `ActivityQuest` / `ActivityRegular` / `ActivityGift` / battle-pass / turntable sub-tables determine the contents of the six notifications 1984/1990/1994/2124/2138/2634 (`ext_routes.go:76-97`, `ext_routes.go:239-250`); the achievement condition table determines the backfill scope of 1720 (`progression.go:1556-1559`).

Fallback summary: missing tables on the login handshake path do not change the `StatusCode_OK` of 1002/1004/1006 — they only appear as omitted fields, empty lists, or hard-coded caps; explicit rejections occur only in the 2587 missing-configuration case (`StatusCode_BAD_REQ`), authentication failures, and permission/offline branches.

## 5. Key Call Chains and State Machines

### 5.1 Full Login Handshake Chain

```mermaid
flowchart TD
  A["Client sends 1001 VerifyLoginTokenReq"] --> B{"tokens.ResolveByToken succeeds?"}
  B -- No --> B1["1002 INVALID_TOKEN + Close"]
  B -- Yes --> C{"Non-zero pid in sess.PlayerInfo?"}
  C -- "pid differs from the token account" --> C1["1002 FAIL"]
  C -- "pid matches the token account" --> C2["1002 OK, resend binding info"]
  C -- "pid is zero" --> D{"Does this account already have an online session?"}
  D -- Yes --> E["Takeover chain: see 5.2"]
  D -- No --> F["BindPlayer + registerOnlineSession"]
  E --> F
  F --> G["clearDedupForSession with ownership check"]
  G --> H["1002 OK"]
  H --> I["Client sends 1003 PlayerLoginReq"]
  I --> J["loadOrCreateProfile, write the profile when needed"]
  J --> K{"is_reconnect?"}
  K -- Yes --> K1{"HasSession and non-zero seq?"}
  K1 -- Yes --> K2["BumpServerSeq, reconnect_success=true"]
  K1 -- No --> K3["Clear the window, reconnect_success=false"]
  K -- No --> K4["Clear the window"]
  K2 --> L["issueClientLogToken + 1004"]
  K3 --> L
  K4 --> L
  L --> M["Client sends 1005 PlayerMainDataReq"]
  M --> N["1006: profile, characters, team, unlocks, and garden snapshot"]
  N --> O["1720 / 1520 / 1352 / six event notifications"]
  O --> P["1400 inventory (250-item chunks) + 1706 + 2601"]
  P --> Q["1940 / 2010 / 1580 / 2584 / 1454 / cosmetics 1400"]
  Q --> R["1931 + enterSceneAndBroadcastAt"]
  R --> S["1016 + 1922 + 1206 + 1938 + ENTER 1208"]
```

Key ordering constraint: `UpdateLiveState` must be called after `scenes.Join`; otherwise the session does not yet belong to the target channel bucket and the live-state cache entry is discarded (`engine.go:1625-1631`, `engine.go:1638-1641`).

### 5.2 Session Takeover (Repeated Login with the Same Account)

```mermaid
flowchart TD
  A["New session resolves acc.UID from 1001"] --> B["getOnlineSession finds an old session that is not the current one"]
  B --> C["markSessionRejected(old, uid) registers the rejection"]
  C --> D["Read the old session's location: oldScene/oldCh"]
  E["Send 1010 to the old session, reason=PlayerOfflineReason_ANOTHER_LOGIN"]
  F["cancelMultiActionPartners disbands multi-player actions and broadcasts 1970"]
  G["worldInteract.ReleasePlayer frees chairs, vehicles, and campfires"]
  H["scenes.Leave + broadcast SceneActionType_LEAVE"]
  H --> I["mp.HandlePlayerDisconnect"]
  J["old.FlushAndClose(500ms) flushes before closing"]
  J --> K["unregisterOnlineSession(uid, old)"]
  L["New session: BindPlayer + registerOnlineSession"]
  M["clearDedupForSession: clear the window only when the online session is this one or none exists"]
```

Rejection registration takes effect before routing and deduplication, so 1009, team, and reward-claim requests replayed by the old session within the flush window are dropped directly (`engine.go:372-380`). `registerOnlineSession` also has a `prev != nil` `kickSession` fallback (`inventory.go:50-66`); the takeover path calls `unregisterOnlineSession` first, so on the normal path that fallback does not trigger twice.

### 5.3 Disconnect Cleanup

```mermaid
flowchart TD
  A["OnDisconnect(sess)"] --> B["isSessionRejected determines takeover or voluntary logout"]
  B -- No --> C["Read Location and call cancelMultiActionPartners"]
  B -- Yes --> D["Skip location and interactable cleanup"]
  E["getOnlineSession checks current session ownership"]
  D --> E
  E --> F["unregisterOnlineSession + clearSessionRejected"]
  G["chatMu removes the chatChannelByS index"]
  H{"Current session and not rejected?"}
  H -- Yes --> I["worldInteract.ReleasePlayer"]
  H -- No --> J["Skip ReleasePlayer"]
  I --> K{"Not rejected?"}
  J --> K
  K -- Yes --> L["scenes.Leave + broadcast LEAVE + mp.HandlePlayerDisconnect"]
  K -- No --> M["Log only, without broadcasting LEAVE"]
```

The 1009 voluntary logout follows a different order: reply with 1010 first, then call `markSessionRejected` and `Close()`, and only then disband actions, release interactables, call `scenes.Leave`, broadcast LEAVE and call `mp.HandlePlayerDisconnect`, finally clearing the dedup window with an ownership check (`engine.go:1721-1743`). Closing the connection first keeps cleanup from delaying the close, so the client reads 1010 or the end of the connection instead of waiting.

### 5.4 Channel Switching and Teleportation

Key chain for 1201 `ChangeSceneChannelReq`: parse `scene_id` / `channel_label` / `channel_id` / `target_player_label` → if the target is offline, reply with the 1202-specific error code; if permission is insufficient, reply with `BAD_REQ` → read the target channel → `cancelMultiActionPartners` → `ReleasePlayer(old channel)` → `scenes.Leave` and send 1208 LEAVE to other players in the old channel → reply with 1202 → save the profile location → `enterSceneAndBroadcastAt` writes the request's `pos` / `rot` after `Join` succeeds, then sends 1016 (`engine.go:1781-1915`).

### 5.5 Login Self-Check and Automatic Repair

Before assembling main data, 1005 calls `repairPlayerDataOnLogin`, which handles abnormal channels, detached weapon presets, world_ext residue, and legacy challenge stars, with all four branches persisting only on an actual change (`engine.go:1529`, `player_selfheal.go:41`, `player_selfheal.go:180-183`):

| Check | Trigger | Repair action | Persistence and log |
| --- | --- | --- | --- |
| Abnormal channel outside home scenes | `SceneID` is neither 100 nor 9999, and `ChannelID == pid` or `ChannelID > 1000` | `ChannelID` is reset to 1 | `SavePlayer` only on an actual change, logging `[game] repair login channel ...` (`player_selfheal.go:45-54`) |
| Weapon preset detached from `wearer_id` | The active preset's `weapon` instance is missing, or that instance's `wearer_id` is not this character | The character's worn weapon instance is written into the preset first; without a worn weapon, an unclaimed instance no other character references is assigned to this character | The character roster or equipment bag is saved only on an actual change, logging `[game] repair login weapon ...` (`player_selfheal.go:120-173`) |
| world_ext residue | Riddle or flag IDs absent from config, or a `gather_weapons` entry with value 0 | Drops missing riddle and flag IDs with their flag times and removes zero-valued gather weapons; with tables missing, only zero-valued gather weapons are cleaned | `saveWorldExt` only on an actual change, logging `[game] repair login world_ext ...` (`player_selfheal.go:193-233`, `world_combat_scene.go:43`) |
| Legacy challenge stars | A positive millisecond best time in `ChallengeBestTimes`, and a stored `challenge_star_version` below `challengeStarMigrationVersion` | Recomputes the star from the `Challenge.Challenge` second thresholds converted to milliseconds, raising only and matching the max merge on Finish; entries with missing config or zero time are skipped | The version is written back with `saveWorldExt`, each raise logs `[game] migrate challenge star ...`, and the summary logs `[game] migrate challenge stars ...` (`combat_world_ext.go:388-422`, `player_selfheal.go:180-183`) |

Guide scene 100 and Rota Plaza 9999 use the owner UID as the channel ID, so the channel check is skipped there (`player_selfheal.go:30-32`). The weapon check creates no equipment instances, and instances claimed by another character stay untouched (`player_selfheal.go:157-165`). The world_ext check keeps legally configured progress from other scenes, because filtering happens at 1016 assembly and the player can revisit that scene (`world_interact.go:1599`, `world_combat_scene.go:43`). The legacy challenge star migration reads and writes under `invMu` and stops recomputing once the stored version reaches the constant (`combat_world_ext.go:392-393`).

## 6. Concurrency, Lock Ordering, and Invariants

Locks involved:

| Lock | Protected object | Lock/unlock sites in this module |
| --- | --- | --- |
| `sessionsMu` | `onlineByPID` | `engine.go:146-148`, `inventory.go:54-57`, `inventory.go:174-178`, `inventory.go:182-184` |
| `rejectMu` | `rejectedSess` | `engine.go:282-289`, `engine.go:299-302`, `engine.go:309-311` |
| `invMu` | Inventory, garden, world state, dyeing, and Wishing Tree snapshots | `engine.go:1429-1431`, `unlock.go:100-102`, `unlock.go:130-132` |
| `chatMu` | Chat channel index and the three histories | `engine.go:347-349`, `engine.go:1689-1691`, `engine.go:2135-2151`, `engine.go:2212-2256` |
| `logTokenMu` | `logTokensByPID` | `engine.go:2385-2390`, `engine.go:2403-2405` |
| `metrics.mu` | TPS, packet rate, and latency snapshots | `engine.go:149-164`, `engine.go:223-230` |
| `seqDedup.mu` | Per-player dedup windows and seq state | `lock_seq.go:134-235` |
| `playerLocks` (64 shards) | Per-player critical sections across files | `engine.go:1527-1528`, `lock_seq.go:88-103` |
| Submodule-owned locks | Internal state of `scenes` / `mp` / `gomoku` / `photos` | Outside the responsibilities of these two files |

Lock ordering and lock-holding rules:

| Rule | Source evidence |
| --- | --- |
| When locking two players as a pair, acquire them in ascending order of `pid&63` shard index and release in reverse order; if both map to the same shard, lock once | `lock_seq.go:50-81` |
| `recordFirstLoginFor1006` reads and writes `player_login/last_login_date` under the player shard lock, returning false when storage is unavailable or a read/write fails | `engine.go:1520-1540` |
| `blessTreeNoticeState` reads the whole structure under `invMu`, seeds missing root nodes, and uses `changed` to decide whether to write back `world/state_json` | `unlock.go:96-134` |
| When building 1006 at login, `invMu` is held briefly only to read the equipment pack; 1400 is assembled outside the lock | `engine.go:1429-1431` |
| For 2587, the existence check, charge, node write, and reward ledger all run in the same `invMu` critical section; the charge uses `consumeItemLocked` to avoid `ConsumeItem` acquiring `invMu` a second time | `world_dungeon.go:2718-2727` |
| The charge runs outside the `gomoku` lock, avoiding a lock-order inversion from calling `ConsumeItem` (which locks `invMu` internally) while holding the `gomoku` lock | `gomoku.go:496-500` |
| For functions such as `ensureDefaultWeapon`, the caller ensures `invMu` is not held; the function locks it internally | `equipment.go:309-322` |
| The chat room branch writes history and releases `chatMu` first, then holds `sessionsMu.RLock` to collect recipients, and only takes `chatMu.RLock` inside the loop | `engine.go:2223-2247` |
| `clearDedupForSession` calls `getOnlineSession` first (its internal `sessionsMu.RLock` ends before returning), then decides whether to take `seqDedup.mu`; the two locks are not held at the same time | `engine.go:319-328`, `inventory.go:181-184` |

Idempotency and deduplication rules:

| Rule | Concrete behavior | Location |
| --- | --- | --- |
| Dedup window size | `SeqDedupWindowSize = 100`, matching the client's `MAX_CLIENT_RESEND_NUM` limit; a ring evicts the oldest value | `lock_seq.go:12-15`, `lock_seq.go:151-160` |
| Messages skipped by deduplication | 1001 / 1003 / 1005 / 1007, so a client re-login that resets its sequence numbers is not falsely blocked by an old window | `engine.go:423-438` |
| Deduplication conditions | `pid != 0`, `SeqID > 0`, `seqDedup != nil`; a `CheckAndMark` hit drops the packet without running business logic | `engine.go:431-437`, `lock_seq.go:134-162` |
| Reconnection determination | `reconnect_success=true` requires a `HasSession` record in this process and `clientSeq > 0 || serverSeq > 0`; otherwise `Clear` the window and let the client fall back to a full 1005 | `engine.go:1278-1296`, `lock_seq.go:223-235` |
| Fresh login | `Clear` the window when `is_reconnect=false` as well | `engine.go:1293-1295` |
| Window clearing after takeover | `Clear` only when `onlineByPID[pid]` is the current session or no online session exists, preventing old packets in the flush window from clearing the new session's window | `engine.go:314-328`, `engine.go:1181-1184` |
| Rejection takes priority | The rejection check runs before deduplication and routing, so replayed packets from the old session produce no side effects | `engine.go:372-380` |
| Concurrent replay of 1009 | Mark as rejected, then `Close`, then clean up, avoiding a second LEAVE broadcast | `engine.go:1724-1730` |
| Repeated 1001 | When the session is already bound to the same account, reply with 1002 OK and return without another takeover; when bound to another account, reply with `FAIL` | `engine.go:1135-1156` |

## 7. Related Tests and Acceptance Commands

Key tests in `engine_test.go`:

| Test function | What it verifies | Location |
| --- | --- | --- |
| `TestLobbyLoginAndPingFlow` | Binary frame send/receive for 1001→1002→1003→1004→1005→1006/1400/1706/1940/1931/1016; 1007→1008; character creation 1521/1511/1589; 1201 scene switch with SQLite persistence checks | `engine_test.go:32-230` |
| `TestReconnectSeqIdempotencyAndTakeover` | 1443 with the same seq executes once; reconnect backfills `is_reconnect` / `reconnect_success` / both seq values; after takeover the old session receives 1010 and the online map points to the new session | `engine_test.go:524-593` |
| `TestSceneSnapshotAndEnterBroadcast` | 1016 contains `tod_time` / `sceneGardenData`; hub city spawn point; ENTER 1208 is sent only to other players in the same channel | `engine_test.go:598-710` |
| `TestFreshReloginClearsSeqDedupWindow` | After a non-reconnect re-login, seq values starting from 1 are no longer misjudged by the old window | `engine_test.go:715-741` |
| `TestReconnectWithoutSessionFallsBackToFullLoad` | With an empty deduper, reconnect returns `success=false`, then 1443 and 1005 pass normally | `engine_test.go:760-786` |
| `TestReconnectWithActiveSessionSucceeds` | With a real sequence record in this process, reconnect returns `success=true` and echoes the seq | `engine_test.go:791-806` |
| `TestReconnectAfterOfflineFallsBackToFullLoad` | After 1009 voluntary logout ends the connection, a new session's reconnect returns `success=false` | `engine_test.go:811-857` |
| `TestNonHubSceneKeepsOwnSpawn` | Scene 1's 1016 spawn point stays at `(638,98,4822)` and is not overridden by the hub city | `engine_test.go:862-901` |
| `TestUnauthenticated1003Rejected` | A 1003 sent without 1001 returns `ACCOUNT_UNAUTH` and does not register an online player | `engine_test.go:921-932` |
| `TestShopInitNoticeCarriesPlayerShop` | After injecting tables, the 1706 pushed by 1005 carries `playerShop` | `engine_test.go:937-952` |
| `TestClientLogAuthRequiresIssuedToken` | 2201 accepts only the random token issued by 1004; both invalid tokens and unauthenticated sessions return `StatusCode_INVALID_TOKEN` | `engine_test.go:957-990` |
| `TestChangeSceneChannelAppliesTeleport` | 1201's `pos` / `rot` take effect in 1016 after the channel switch | `engine_test.go:995-1025` |
| `TestRepairPlayerDataOnLoginResetsAbnormalChannel` | Outside home scenes `channel_id == pid` or `> 1000` falls back to 1 and is persisted, while home scenes 100 / 9999 keep the owner channel | `player_selfheal_test.go:18-59` |
| `TestRepairWorldExtSceneStateKeepsCrossSceneProgress` | Login repair keeps a scene 1001 riddle and a scene 4 flag, drops IDs absent from config and zero-valued gather weapons, and skips config-based cleanup with empty tables | `player_selfheal_test.go:223-290` |
| `TestMigrateChallengeStarsOnLogin` | The login migration raises legacy stars from millisecond best times, keeps higher stale values and star-only entries, and never applies the three-star fallback for missing config | `combat_world_ext_test.go:1047` |
| `TestMigrateChallengeStarsOnLoginIdempotent` | The login entry migrates once, and a version rollback followed by a recompute changes nothing because it takes the max | `combat_world_ext_test.go:1097` |
| `TestMigrateChallengeStarsOnLoginConcurrent` | Concurrent migrations serialize on the same `invMu` and end with one consistent star and version | `combat_world_ext_test.go:1138` |

Acceptance commands (run from the repository root):

```bash
# Post-login burst and full heartbeat chain
go test ./internal/game/ -run TestLobbyLoginAndPingFlow -count=1 -v

# Reconnect deduplication, takeover, and voluntary logout
go test ./internal/game/ -run 'TestReconnectSeqIdempotencyAndTakeover|TestFreshReloginClearsSeqDedupWindow|TestReconnectWithoutSessionFallsBackToFullLoad|TestReconnectWithActiveSessionSucceeds|TestReconnectAfterOfflineFallsBackToFullLoad' -count=1 -v

# Scene snapshots, spawn points, and teleportation
go test ./internal/game/ -run 'TestSceneSnapshotAndEnterBroadcast|TestNonHubSceneKeepsOwnSpawn|TestChangeSceneChannelAppliesTeleport' -count=1 -v

# Authentication, log tokens, and shop initialization
go test ./internal/game/ -run 'TestUnauthenticated1003Rejected|TestClientLogAuthRequiresIssuedToken|TestShopInitNoticeCarriesPlayerShop' -count=1 -v

# Login self-check and world_ext residue cleanup
go test ./internal/game/ -run 'TestRepairPlayerDataOnLogin|TestRepairWorldExtSceneState' -count=1 -v

# All tests in this module
go test ./internal/game/ -count=1 -v
```

### To Be Confirmed

| Item | What needs confirmation | Current state |
| --- | --- | --- |
| 1002 `time_left` | The unit and client interpretation of the fixed `uint32(4294967295)` | The source gives only the value, with no unit comment |
| 1004 `server_time_zone` | The unit of the fixed value 28800 | The source gives only the value, with no unit comment |
| 1321 `use_time` | The unit of the `uint32` field | The descriptor gives only the type; the handler does not read it |
| 2201 `game_launch_time` | The unit of the `int64` field | The current `handleClientLogAuth` reads only `log_server_token` |
| Frame count after 1005 | Event snapshots, wishing trees, and chat history make the frame count vary with the save data and time | Tests use a "collect all required MsgIDs" check rather than a fixed frame count |

## 8. Engine lifecycle

`NewEngine` starts the `runSceneSyncLoop` ticker, and `Close` closes the stop channel and waits for the goroutine to exit (`engine.go:153`, `engine.go:194`)
`Close` also cancels pending fishing results and waits for their goroutines, so no store writes, 1206 batching, or periodic time sync run after it returns
Tests call `Close` from cleanup through `NewTestEngine` so engine instances and background goroutines do not accumulate across cases (`testengine_lifecycle_test.go:25`)

## 9. Default Packet Logging Scope

The allow-list check in `OnPacket` runs before payload decoding and JSON formatting, so unlisted packets skip the whole logging branch and add no decoding or formatting work (`engine.go:424-431`, `keylog.go:1-8`)

Default mode logs only the key business requests in `keyLogMsgIDs`, 42 MsgIDs in seven groups:

| Group | MsgIDs | Reason |
| --- | --- | --- |
| Login and logout | 1001, 1003, 1009 | Mark session boundaries so one can trace who came online or went offline |
| Scene and world switches | 1201, 1525, 1527, 2315, 2511 | Switching scenes, channels, and world levels sets the context for later actions |
| Chat | 1930, 1933 | Switching chat channels and sending messages are direct evidence of social behavior |
| Chest opening and gathering | 1743, 1745, 1747, 1749, 1751, 4521 | Key actions that take resources from the world and explain where loot came from |
| Shop and gacha | 1445, 1447, 1677, 2101, 2531, 2635, 2689, 4543 | Involve spending and high-value gains, which help economic investigations |
| Tasks and rewards | 1387, 1425, 1481, 1485, 1531, 1723, 1725, 1755, 1759, 1953, 2151, 2309, 3001, 4513 | Record task progress changes, death events, and reward claims |
| Friend write operations | 1729, 1731, 1733, 1735, 2651 | Change friend relations or state visible to other players |

Evaluated and excluded: 1851 `MonsterDeadReq` is a high-frequency kill event in combat, and default logging would bring back global log lock contention; 1967 `SendActionReq` is a presentation emote and is not a key business event (`keylog.go:30-32`)

High-frequency read and periodic channels are skipped in default mode: 1005 `PlayerMainDataReq`, 1007 `PlayerPingReq`, 1203 `PlayerSceneRecordReq`, and 2203 client log uploads (`keylog.go:32`)

With `-debug` or `log.debug` enabled, every inbound and outbound packet including the silent ones above goes to full logging, keeping `body=` on inbound lines and the `[debug]` prefix, matching the behavior before this change (`engine.go:429-452`, `netx/session.go:243-259`)

In sampled traffic the three most frequent allow-listed IDs are 1445, 1677 and 1747, at roughly 0.6%, 0.5% and 0.2% of inbound packets, and no ID exceeds 5%, so default logging does not reintroduce the contention caused by 1203

Related tests: `TestKeyLogMsgIDsAllowList` checks hits and misses in a table, `TestOnPacketDefaultLogScope` asserts no logs for 1005/1007/1203/2203 and a log for 1745, `TestOnPacketDebugLogsAll` asserts debug logs everything, and `TestOnPacketDecodeOrder` uses a malformed body to prove the check runs before decoding (`keylog_test.go`)

Outbound logging is narrowed by `internal/netx/outlog.go` along the same groups: default mode logs only non-OK error responses and key business responses, skips periodic notices and high-frequency sync frames, and renders key responses with `msg` and `status` only; see section 8 of `docs/internal/netx-and-dispatch/netx_en-US.md`

## 10. Asynchronous Logging for All Log Lines

`cmd/openfield/main.go` unconditionally replaces the standard library log output with the bounded asynchronous queue of `internal/asynclog`, so no call site changes and every log line uses one queue, keeping file IO out of the global mutex of `log.Logger` (`cmd/openfield/main.go:59-76`, `internal/asynclog/asynclog.go:1-4`)

The queue capacity is `ChannelSize = 32768` entries, backed by `AsyncWriter` from `github.com/phuslu/log`, and `DiscardOnFull=false` makes callers block for a free slot when the queue is full instead of dropping logs (`internal/asynclog/asynclog.go:26-28`, `internal/asynclog/asynclog.go:72-84`)

Each entry is capped at 1 KiB, and an overlong entry backs up from the cap to a rune boundary before appending `...(truncated original_bytes=N)`, where `N` is the original byte count, with the marker counted inside the 1 KiB cap and `utf8.Valid` asserted so Chinese text is never cut mid-character; `Write` returns the original byte count to avoid a short write, and entries within the cap are handed to `AsyncWriter` directly (`internal/asynclog/asynclog.go:30-32`, `internal/asynclog/asynclog.go:86-96`, `internal/asynclog/asynclog.go:167-183`)

Production already truncates packet bodies to 240 characters at `engine.go:443`, so normal logs are far below 1 KiB, and the cap bounds memory growth if that truncation length is raised later

The memory bound is 32768 × (1 KiB cap + about 80 bytes of structure overhead), roughly 35 MB in the theoretical worst case and about 11 to 12 MB at the observed production average of 350 bytes per entry, with the worst case constrained because any entry over 1 KiB is truncated

An underlying write taking more than 50ms increments the atomic `slowWrites` counter and adds its duration to `slowTotal`, `Pending` is accepted entries minus completed writes, and `PrintStats` writes queue depth, entry count, truncation count, slow-write count, and cumulative slow-write duration to the console directly every 30 seconds (`internal/asynclog/asynclog.go:34-44`, `internal/asynclog/asynclog.go:98-135`)

Stats lines must bypass the queue because a full queue also blocks the writer goroutine, and routing stats back through the queue would self-deadlock the whole write path

On shutdown, the parameterless `Close` runs after `wg.Wait()` and drains the queue with an internal fixed 10-second bound, and on timeout it only reports the number of unwritten entries and returns an error without forcing a discard, with no external cancellation path so the API does not promise cancellation it cannot honor (`cmd/openfield/main.go:147-154`, `internal/asynclog/asynclog.go:137-151`)

Related tests: `TestTruncateToEntryLimit` checks written length and the marker, `TestTruncateKeepsUTF8Boundary` checks that a long Chinese line stays valid UTF-8 and that `Write` returns the original length, `TestConcurrentWritesNoLoss` checks concurrent delivery, `TestFullQueueBlocksWithoutLoss` checks blocking and full delivery after the queue fills, `TestSlowWriteCounter` checks counter growth, and `go test -race ./internal/asynclog/...` checks concurrent safety (`internal/asynclog/asynclog_test.go`)
