# World Interaction and Areas

> Source files: `internal/game/world_interact.go`, `internal/game/world_combat_scene.go`, `internal/game/area.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-04

## 1. Module Positioning and Responsibility Boundaries

This module is an in-memory state machine for large-world interactables, partitioned by channel according to `SceneKey`, covering chair and vehicle seat mutual exclusion, campfire proximity limits, moon spot placement, emotion moon deduplication, action study, weather switching, disconnect cleanup, and 1016 full snapshot assembly (`world_interact.go:1-7`); area devices implement close, unlock, and upgrade handlers, with area state stored as JSON in `player_kv` and the level cap provided by `AreaLevelData` (`area.go:1-5`). The handlers of both modules are mounted directly by the `OnPacket` dispatch in `engine.go` (`engine.go:692`, `engine.go:734-745`, `engine.go:912`, `engine.go:956`, `engine.go:1014-1017`)

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Chair and vehicle seat mutual exclusion | `world_interact.go:303`, `world_interact.go:387` | `HandleSitChair` handles 1801 and replies with 1802, `HandleSitVehicle` handles 2765 and replies with 2766; a player keeps only one seat per channel |
| Seat change broadcasts | `world_interact.go:234`, `world_interact.go:255`, `world_interact.go:276` | `sendChairSeatState` and `sendVehicleSeatState` push the `isSit` state; `sendSitActionCancel` pushes 1970 to cancel the pose |
| Campfire placement and removal | `world_interact.go:458`, `world_interact.go:529`, `world_interact.go:505` | 1913 replies with 1914 and broadcasts 1916, 1923 replies with 1924 and broadcasts 1926; `tooCloseLocked` performs a squared horizontal-distance check |
| Moon spot placement | `world_interact.go:583`, `world_interact.go:561` | 2743 replies with 2744, updates by Place/Remove/Move then broadcasts 2746 and pushes an empty-payload 2580 |
| Emotion moon and action study | `world_interact.go:665`, `world_interact.go:695` | 2581 replies with 2582 with deduplication; 2209 replies with 2210, broadcasting 2212 on a new unlock |
| Weather and cleanup | `world_interact.go:735`, `world_interact.go:764`, `world_interact.go:816` | `SetWeather` broadcasts 1918; `ReleasePlayer` clears seats and campfires and broadcasts 1802/2766/1926; `ReleaseChairByID` clears seats by chair |
| 1016 full snapshot | `world_interact.go:1008` | `BuildSceneDataSnapshot` assembles the scene snapshot, seeding areas, collectibles, and treasure boxes for the current scene and then overlaying player archives |
| Per-scene filtering of 1016 exploration progress | `world_interact.go:1102`, `world_interact.go:1626`, `world_combat_scene.go:43` | `buildWorldCombatSnapshot` receives the current scene ID and emits only challenges, riddles, and flags whose config owner matches that scene |
| Area devices | `area.go:66`, `area.go:104` | `handleAreaOperate` handles 1901/1903/1905 and replies with `msgID+1`; `handleAreaAchieveList` replies with 1908 |

### 1.2 Scope of Non-Responsibility

| Excluded Item | Basis |
| --- | --- |
| Not responsible for MsgID routing and the authentication gate | The `OnPacket` `switch msgID` calls this module's handlers at `engine.go:692`, `engine.go:734-745`, `engine.go:912`, `engine.go:956`, `engine.go:1014-1017` |
| Not responsible for channel membership, the on-screen cache, and 1206 construction | Provided by `SceneManager` in `scene.go`; `engine.go:1635` and `engine.go:1677` call `e.scenes` directly |
| Not responsible for the 1955 gathering weapon update logic | `handleCharacterGatherWeaponUpdate` is at `combat_world_ext.go:908`, with its entry at `engine.go:756` |
| Not responsible for collectible and treasure box claim logic | `handleCollecting` is at `world_dungeon.go:862` and `handleTreasureBoxOpen` is at `world_dungeon.go:1037`; this module only reads their persisted results to construct 1016 |
| Not responsible for player main archive and garden read/write | `engine.go:1214`, `loadGarden` / `saveGarden` in `garden.go`; this module reads via `e.store` and `e.loadGarden` |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `netx.Session` | Handler parameter; obtains the player and channel via `PlayerInfo` / `Location`, and sends via `SendJSON` | `world_interact.go:304`, `world_interact.go:309`, `world_interact.go:246` |
| `SceneManager` | `e.scenes.Peers` provides recipients in the same channel; `e.scenes.Join` is called when joining a channel | `world_interact.go:131`, `engine.go:1635` |
| `store.Store` | Area state is read/written via `GetArchiveKV` / `SetArchiveKV`; the host UID is resolved via `GetPlayer` | `area.go:46`, `area.go:59`, `world_interact.go:845` |
| `gamedata.Tables` | `e.tables` and `e.configInt32` / `LoadSheet` provide seeds and level caps | `world_interact.go:1184`, `area.go:88` |
| `Engine` | Handlers receive `*Engine` to reuse `loadAreas`, `loadWorldState`, `loadWorldExt`, and `invMu` | `world_interact.go:1248`, `world_interact.go:1335`, `world_interact.go:1559`, `area.go:72` |

## 2. Core Data Structures and Persistence

### 2.1 Key Structures

| Structure | Key Fields | Persistence | Basis |
| --- | --- | --- | --- |
| `WorldInteractManager` | `mu`,`chairs`,`vehicles`,`campFires`,`moonSpots`,`weather`,`emotionMoons`,`nextCampFireID`,`nextMoonSpotID`,`nextInstanceID`,`studiedActions` | Not persisted; empty after a process restart; resides in memory partitioned by channel via `SceneKey` | `world_interact.go:33-45`, `world_interact.go:111-124` |
| `chairSeatKey` | `ChairID int64`,`SeatID int32` | Not persisted; used as the key of `chairs` | `world_interact.go:50-53` |
| `vehicleSeatKey` | `VehicleID uint32`,`SeatID int32` | Not persisted; used as the key of `vehicles`; encoded separately from chairs | `world_interact.go:58-61` |
| `WorldCampFire` | `ID`,`Owner`,`Pos`,`Rot`,`ActionID`,`PlaceTime` | Not persisted; `toProtoMap` produces the payload shared by 1914/1916/1016 | `world_interact.go:66-84` |
| `WorldMoonSpot` | `ID`,`InstanceID`,`Owner`,`Pos`,`Rot`,`CreateTime` | Not persisted; `toProtoMap` produces the payload shared by 2744/2746/1016 | `world_interact.go:89-106` |
| `chairSeatRelease` / `vehicleSeatRelease` | `Seat`,`Owner` | Not persisted; collected during locked deletion for broadcasting after unlocking | `world_interact.go:144-155` |
| `sceneSeedConfig` | `areas []uint32`,`collections map[uint32]uint32` | Not persisted; read-only seed | `world_interact.go:1135-1138` |
| `sceneSeedKey` / `sceneSeedCache` | `tables *gamedata.Tables`,`sceneID uint32`; `byKey map[sceneSeedKey]sceneSeedConfig` | Not persisted; cached by table instance and scene ID | `world_interact.go:1143-1151` |
| `sceneTreasureBoxSeed` / `sceneTreasureBoxCache` | `BoxID`,`Index`; `sync.Once` and `byScene` | Not persisted; loaded only once on first access | `world_interact.go:1391-1399` |
| `combatSceneOwners` / `combatSceneOwnerCache` | Three ID-to-scene maps named `flags`, `riddles`, and `challenges`; cached by table instance | Not persisted; scanned once on first access and rebuilt for a different table instance | `world_combat_scene.go:22-39` |
| `AreaProgress` | `Unlocked bool`,`Level uint32` | Stored in `player_kv`, see 2.2 | `area.go:24-27` |

### 2.2 Persistence Locations

| State | Storage Location | namespace / k | Basis |
| --- | --- | --- | --- |
| Area switch and level | `player_kv` | `areaNamespace = "area"`,`areaStateKey = "areas_json"`, with a value that is the JSON of `map[uint32]AreaProgress` | `area.go:17-18`, `area.go:41-61` |
| Collected status of collectibles, dungeon entry count | `player_kv` | `worldNamespace = "world"`,`worldStoreKey = "state_json"` | `world_dungeon.go:26-27`, `world_dungeon.go:564`, `world_dungeon.go:776` |
| Opened scene boxes with refresh time, illustration/archaeology box state, challenge/riddle/flag progress | `player_kv` | `worldExtNamespace = "world_ext"`,`worldExtKey = "state_json"`; scene boxes use `SceneOpenedBoxes[sceneID:index]` and `SceneBoxRefreshTimes[sceneID:index]` while illustration and archaeology keep `TreasureRewards[boxID]` | `combat_world_ext.go:24-25`, `combat_world_ext.go:127`, `combat_world_ext.go:207`, `combat_world_ext.go:221-243` |
| Chairs, vehicle seats, campfires, moon spots, weather, emotion moons, action study | Process memory only | No persistence key | `world_interact.go:33-45`, `world_interact.go:111-124` |

The only read/write entry points for `player_kv` are `loadAreas` / `saveAreas`, `loadWorldState` / `saveWorldState`, and `loadWorldExt` / `saveWorldExt`; the seed snapshot itself is not written back to the archive (`world_interact.go:1249`, `world_interact.go:1335`, `world_interact.go:1559`). The test `TestSceneDataNoticeAreaArchiveOverridesMemorialSeed` asserts that memorial-server seeds are not written to the area archive (`world_interact_test.go:1527-1529`)

## 3. Protocol and Entry-Point Inventory

Message names and field types are provided by the `FileDescriptorSet` in the external OFPD container (`protocol.LoadRegistryBytes`, `internal/protocol/registry.go:70-164`). The protocol inventory has 45 opcodes in total: 11 mounted directly by this module, 19 produced by this module, and 15 adjacent entry points

### 3.1 Inbound Opcodes Mounted Directly by This Module

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1801 | SceneSitChairReq | Client → Server | e.worldInteract.HandleSitChair(e, sess, pkt) (engine.go:692) | `chairId:int64`,`seatId:int32`,`isSit:bool` |
| 2765 | SceneSitVehicleReq | Client → Server | e.worldInteract.HandleSitVehicle(e, sess, pkt) (engine.go:912) | `chairId:uint32`,`seatId:int32`,`isSit:bool` |
| 1913 | PlaceCampFireReq | Client → Server | e.worldInteract.HandlePlaceCampFire(e, sess, pkt) (engine.go:740) | `pos:message`,`rot:message`,`actionId:uint32` |
| 1923 | RemoveCampFireReq | Client → Server | e.worldInteract.HandleRemoveCampFire(e, sess, pkt) (engine.go:744) | `campFireId:uint32` |
| 2743 | PlaceMoonSpotReq | Client → Server | e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt) (engine.go:1016) | `operate:enum`,`data:message` |
| 2581 | EmotionMoonInteractReq | Client → Server | e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt) (engine.go:1014) | `emotionMoonId:uint32` |
| 2209 | ActionStudyReq | Client → Server | e.worldInteract.HandleActionStudy(e, sess, pkt) (engine.go:956) | `playerId:uint32`,`actionId:uint32` |
| 1901 | AreaCloseReq | Client → Server | e.handleAreaOperate(sess, pkt) (engine.go:734) | `areaId:uint32` |
| 1903 | AreaUnlockReq | Client → Server | e.handleAreaOperate(sess, pkt) (engine.go:734) | `areaId:uint32` |
| 1905 | AreaLevelUpReq | Client → Server | e.handleAreaOperate(sess, pkt) (engine.go:734) | `areaId:uint32` |
| 1907 | AreaAchieveListReq | Client → Server | e.handleAreaAchieveList(sess, pkt) (engine.go:736) | `areaId:uint32` |

### 3.2 Outbound Opcodes Produced by This Module

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1016 | SceneDataNotice | Server → Client | e.worldInteract.BuildSceneDataSnapshot(e, sess, sceneID, channelID, players, beacons) (engine.go:1650) | `status:enum`,`data:message` |
| 1802 | SceneSitChairRsp | Server → Client | HandleSitChair (world_interact.go:348,world_interact.go:362),sendChairSeatState (world_interact.go:246) | `status:enum`,`playerId:uint32`,`chairId:int64`,`seatId:int32`,`isSit:bool` |
| 2766 | SceneSitVehicleRsp | Server → Client | HandleSitVehicle (world_interact.go:431),sendVehicleSeatState (world_interact.go:267) | `status:enum`,`playerId:uint32`,`chairId:uint32`,`seatId:int32`,`isSit:bool`; the `chairId` field carries the vehicle number |
| 1970 | SendActionNotice | Server → Client | sendSitActionCancel (world_interact.go:290) | `status:enum`,`actionId:uint32`,`fromPlayerId:uint32`,`fromPlayerName:string` |
| 1914 | PlaceCampFireRsp | Server → Client | HandlePlaceCampFire (world_interact.go:490) | `status:enum`,`campFire:message` |
| 1916 | PlaceCampFireNotice | Server → Client | HandlePlaceCampFire (world_interact.go:494) | `status:enum`,`campFires:message` |
| 1924 | RemoveCampFireRsp | Server → Client | HandleRemoveCampFire (world_interact.go:549) | `status:enum` |
| 1926 | RemoveCampFireNotice | Server → Client | HandleRemoveCampFire (world_interact.go:550),ReleasePlayer (world_interact.go:807) | `status:enum`,`campFireId:uint32` |
| 2744 | PlaceMoonSpotRsp | Server → Client | HandlePlaceMoonSpot (world_interact.go:647) | `status:enum` |
| 2746 | PlaceMoonSpotNotice | Server → Client | HandlePlaceMoonSpot (world_interact.go:651) | `status:enum`,`operate:enum`,`data:message`,`player_id:uint32` |
| 2580 | CollectMoonInfoUpdateNotice | Server → Client | HandlePlaceMoonSpot (world_interact.go:657) | `status:enum`, an empty signal; spot data is provided by 1016.moonSpots |
| 2582 | EmotionMoonInteractRsp | Server → Client | HandleEmotionMoonInteract (world_interact.go:678,world_interact.go:684) | `status:enum`,`info:message` |
| 2210 | ActionStudyRsp | Server → Client | HandleActionStudy (world_interact.go:718) | `status:enum` |
| 2212 | ActionStudyNotice | Server → Client | HandleActionStudy (world_interact.go:722) | `status:enum`,`playerId:uint32`,`name:string`,`actionId:uint32` |
| 1918 | SceneWeatherChangeNotice | Server → Client | SetWeather (world_interact.go:753) | `status:enum`,`weatherType:enum`, taking `WeatherType_SUNNY` or `WeatherType_RAINY` |
| 1902 | AreaCloseRsp | Server → Client | handleAreaOperate (area.go:98, replies with `msgID+1`) | `status:enum`,`area:message` |
| 1904 | AreaUnlockRsp | Server → Client | handleAreaOperate (area.go:98, replies with `msgID+1`) | `status:enum`,`area:message` |
| 1906 | AreaLevelUpRsp | Server → Client | handleAreaOperate (area.go:98, replies with `msgID+1`) | `status:enum`,`area:message`; the descriptor also has `items:message` and `achieves:message`, which the handler does not write |
| 1908 | AreaAchieveListRsp | Server → Client | handleAreaAchieveList (area.go:106) | `status:enum`,`areaId:uint32`,`achieves:message` |

### 3.3 Adjacent Entry Points (Handlers Outside the Covered Files)

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 1005 | PlayerMainDataReq | Client → Server | e.handlePlayerMainData(sess, pkt) (engine.go:442); sends 1016 via `enterSceneAndBroadcastAt` (engine.go:1618) | No fields |
| 1201 | ChangeSceneChannelReq | Client → Server | e.handleChangeSceneChannel(sess, pkt) (engine.go:466,engine.go:1778) | `scene_id:uint32`,`channel_label:uint32`,`pos:message`,`rot:message`,`target_player_label:uint32` |
| 1202 | ChangeSceneChannelRsp | Server → Client | handleChangeSceneChannel (engine.go:1798,engine.go:1811) | `status:enum`,`scene_id:uint32`,`channel_id:uint32`,`channel_label:uint32`,`target_player_id:uint32` |
| 1955 | CharacterGatherWeaponUpdateReq | Client → Server | e.handleCharacterGatherWeaponUpdate(sess, pkt) (engine.go:756,combat_world_ext.go:908) | `character_id:uint32`,`weapon_id:uint32` |
| 1741 | CollectingReq | Client → Server | e.handleCollecting(sess, pkt) (engine.go:670,world_dungeon.go:862) | `itemId:uint32` |
| 1742 | CollectingRsp | Server → Client | handleCollecting (world_dungeon.go:862) | `status:enum`,`collections:message`,`items:message` |
| 1743 | CollectionRewardReq | Client → Server | e.handleCollectionReward(sess, pkt) (engine.go:672) | `itemId:uint32` |
| 1744 | CollectionRewardRsp | Server → Client | handleCollectionReward | `status:enum`,`collectionRewardData:message`,`items:message` |
| 1745 | TreasureBoxOpenReq | Client → Server | e.handleTreasureBoxOpen(sess, pkt) (engine.go:674,world_dungeon.go:1037) | `boxType:enum`,`treasureBoxIndex:uint32`,`loc_type:enum` |
| 1747 | TreasureBoxPickupReq | Client → Server | e.handleTreasureBoxPickup(sess, pkt) (engine.go:676) | `boxType:enum`,`boxIndex:uint32`,`pickIndex:int32`,`loc_type:enum` |
| 1751 | GatherReq | Client → Server | e.handleGather(sess, pkt) (engine.go:680) | `gatherItem:message` |
| 1919 | SceneInterActionPlayStatusReq | Client → Server | e.handleSceneInterActionPlayStatus(sess, pkt) (engine.go:742) | `actionStatus:message`,`pushType:enum` |
| 1922 | SceneInterActionPlayStatusNotice | Server → Client | engine.go:1665 unicasts a supplementary send by `GetKeptActionStatus` | `status:enum`,`actionStatus:message`,`pushType:enum`,`playerId:uint32` |
| 2578 | GetCollectMoonInfoRsp | Server → Client | Triggered by the 2577 request; the field `emotionMoons` shares its source with the 1016 emotion moons | `status:enum`,`sceneId:uint32`,`collectedMoonIds:uint32`,`emotionMoons:message` |
| 1683 | TakeOutFurnitureReq | Client → Server | The comment on `ReleaseChairByID` notes it is called by 1683 (world_interact.go:811-815); no production call site is found in the current repository | `furnitureId:int64`,`isPutInPackage:bool` |

To be confirmed: the comment on `isWorldCombatSnapshotScene` says `NewSceneType`, while the code reads `scene.SceneType` (`world_interact.go:1114-1126`); whether the two field names correspond needs to be checked against the descriptor

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `Scene.Scene` | `sceneID` | `AreaID` lets `scanSceneSeedConfig` locate the area group (`world_interact.go:1184`); `GatherRuleID` lets `gatherRuleForScene` locate the quota (`world_dungeon.go:168-177`); `SceneType` is used by `isWorldCombatSnapshotScene` (`world_interact.go:1126`) | A missing `AreaID` returns an empty seed (`world_interact.go:1185-1187`); a missing `GatherRuleID` falls through to the next level (`world_dungeon.go:179-188`); when the table is not loaded, 1..6, 100, and 1000..1003 return `true` (`world_interact.go:1121-1123`) |
| `Area.AreaData` | `AreaID` | `AreaDataGroup[].AreaID` is expanded into `cfg.areas` in ascending order (`world_interact.go:1188-1205`) | A `LoadSheet` failure or a missing row returns an empty cfg (`world_interact.go:1189-1195`) |
| `Area.AreaRelationData` | `areaID` | Integer fields starting with `Collect` in `AreaRelationDataGroup` are used as collectible IDs (`world_interact.go:1208-1236`) | A `LoadSheet` failure skips all collectibles (`world_interact.go:1209-1236`) |
| `CollectionItem.CollectionItem` | `itemID` | `NewCollectionType` determines the collectible category (`world_interact.go:1229-1232`) | A missing field skips that collectible (`world_interact.go:1230-1232`) |
| `TreasureBox.TreasureBox` | `boxID` | `NewTreasureBoxType` maps 2/3/4 to `ETreasureBoxType_Encounter` / `_Riddle` / `_Game` (`world_interact.go:1536-1550`) | Missing config or an unknown value returns `ETreasureBoxType_Normal` (`world_interact.go:1538-1550`) |
| `Area.AreaLevelData` | `areaID` | `AreaMaxLevels` takes the maximum of `AreaLevelDataGroup[].AreaLevelID` (`gamedata/gamedata.go:1966-2000`), providing the level-up cap for 1905 (`area.go:88-91`) | When `AreaMaxLevel` returns 0, no level-up occurs (`area.go:89-91`) |
| `Gather.Gather` | In-row `GatherGroupInfo[].NewGatherType` | `gatherTypesFromConfig` collects and deduplicates gathering types in ascending order (`world_dungeon.go:131-157`) | A missing table, row, or field returns an empty list (`world_dungeon.go:132-137`) |
| `Gather.GatherRule` | `ruleID`; defaults to `rows[0]` | `WoodNum` / `StoneNum` / `ButterflyNum` / `WaterNum` / `PickNum` and the corresponding `LuckyFinish*` serve as quotas (`world_dungeon.go:119-124`,`world_dungeon.go:164-188`) | A missing row falls back to `Scene.GatherNumber`, then to the default row; when all are missing, it falls back to the built-in table (`world_dungeon.go:179-188`,`world_dungeon.go:254`) |
| `Scene.GatherNumber` | `sceneID` | Secondary source of gathering quotas (`world_dungeon.go:179-183`) | A missing row falls through to the next level (`world_dungeon.go:183`) |
| `Flag.Flag` | `sheetIDs("Flag", "Flag", nil)` | `e.tables.FlagIDs` fills 1016.flagIds (`world_interact.go:1657-1660`,`gamedata/gamedata.go:1601`) | When `e.tables` is nil, an empty slice is sent (`world_interact.go:1657-1658`) |
| `Flag.Flag` | `FlagGroupInfo[].RelationID` | `scanCombatSceneOwners` maps flag battle IDs to the `SceneID` on the same row, so 1016.flags emits only battles owned by the current scene (`world_combat_scene.go:80-98`) | A missing row, relation, or scene leaves the battle ID without an owner, and the snapshot drops it with `[game] combat snapshot drop flag ...` |
| `Riddle.Riddle` | `AssetFullName` | The family is the third segment of `Level/Riddle/<Family>/`, matched against `Assets/Scenes/<Family>/` in `Scene.SceneName` (`world_combat_scene.go:116-130`,`world_combat_scene.go:141-181`) | A missing family or row leaves no owner, and the snapshot drops the ID with `[game] combat snapshot drop riddle ...` |
| `Challenge.Challenge` | `SceneID`; `AssetFullName` as fallback | `SceneID` locates the scene first, and the asset family is the fallback (`world_combat_scene.go:100-114`) | When neither field yields an owner, the snapshot drops the ID with `[game] combat snapshot drop challenge ...` |
| `ScenesConfigAsset.json` | `Scenes[].ID` or `SceneId`; `Dungeons[].ID`; `CollectionTreasureInfos[].ID` / `Index` | `parseSceneTreasureBoxAsset` parses both the `Scenes` and `Dungeons` sections, and dungeon seeds keyed by dungeon ID feed the 1332/1336 snapshots (`world_interact.go:1489-1543`, `world_interact.go:1510-1555`) | A missing file, a parse failure, or an empty scene result falls back to `builtinSceneTreasureBoxSeeds` with empty dungeon seeds; an empty seed list means 1016 emits no boxes and logs one rate-limited WARN (`world_interact.go:1583-1588`, line numbers per the current tree) |
| the external OFPD container | Not applicable | `defaultGatherTables` provides a fallback table for gathering quotas when no engine context is available (`world_dungeon.go:232-240`) | On a load failure it remains nil, and subsequent calls reuse it (`world_dungeon.go:233-239`) |

The scene clock does not use configuration tables: `serverSceneTimeZone` is `time.FixedZone("UTC+8", 8*60*60)`, matching the 28800 seconds of 1004's `server_time_zone`, and `sceneTimeOfDaySeconds` takes the local clock time (`world_interact.go:986-1001`)

To be confirmed: `buildGatherLimits` writes `gatherNum` as a fixed 0, and a source comment says the server does not accumulate the daily count (`world_dungeon.go:190-220`); whether the client tracks it on its own needs checking

## 5. Key Call Chains and State Machines

### 5.1 Entering the Scene and Switching Channels Trigger 1016

Both 1005 login and 1201 scene-channel switching enter `enterSceneAndBroadcastAt`; before joining, `ReleasePlayer` is called with the session's old position, and after `scenes.Join` succeeds the player list is built and `BuildSceneDataSnapshot` is called, followed by supplementary sends of 1922 and 1206 (`engine.go:1629-1681`)

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant W as WorldInteractManager
    C->>E: 1005 or 1201 enters the scene channel
    E->>W: ReleasePlayer seats and campfires in the old channel
    E->>E: scenes.Join and UpdateLiveState
    E->>W: BuildSceneDataSnapshot
    W-->>E: 1016 data
    E-->>C: 1016 SceneDataNotice
    E-->>C: 1922 pose and 1206 position supplementary sends
```

### 5.2 1016 Full Seeding

`BuildSceneDataSnapshot` first fills the base fields, then seeds areas, collectibles, and treasure boxes for the scene, and finally overlays player archive state (`world_interact.go:1008-1111`)

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | Read `m.weather`,`m.chairs`,`m.vehicles`,`m.campFires`,and `m.moonSpots` within `m.mu.RLock` | `world_interact.go:1019-1062` |
| 2 | `buildSceneCollectionsSnapshot` reads the scene seed and `loadWorldState().CollectedItems` | `world_interact.go:1064`,`world_interact.go:1333-1386` |
| 3 | `e.sceneGatherLimits(sceneID)` generates `gatherLimits` | `world_interact.go:1067`,`world_dungeon.go:248-255` |
| 4 | Reads the host's garden `placedCharacters` and `roomDecorList` via `resolveGardenOwnerPID` | `world_interact.go:1074-1080`,`world_interact.go:840-855` |
| 5 | Writes base fields such as `sceneId`,`channelId`,`channel_label`,`players`,`tod_time`,and `weatherType` into `data` | `world_interact.go:1082-1099` |
| 6 | When `isWorldCombatSnapshotScene` is true, appends `areas`,`challenges`,`riddles`,`flags`,`flagIds`,`treasureBoxes`,and `dungeons`, with three exploration-progress kinds filtered by the current scene ID | `world_interact.go:1100-1109`,`world_interact.go:1120-1130`,`world_interact.go:1599-1663` |

```mermaid
graph TD
    game_snapshot[BuildSceneDataSnapshot 1008] --> game_seed[sceneSeedConfigFor 1156]
    game_seed --> game_scan[scanSceneSeedConfig 1182]
    game_scan --> game_area[buildWorldAreaSnapshot 1248]
    game_scan --> game_collect[buildSceneCollectionsSnapshot 1282]
    game_box[sceneTreasureBoxesFor 1353] --> game_boxes[buildSceneTreasureBoxSnapshot 1507]
    game_gather[sceneGatherLimits 1067] --> game_snapshot
    game_area --> game_out[1016 areas]
    game_collect --> game_collect_out[1016 collections]
    game_boxes --> game_box_out[1016 treasureBoxes]
```

#### Scene Seed Scanning

`sceneSeedConfigFor` uses `(tables instance, sceneID)` as the key for a double-checked cache, calling `scanSceneSeedConfig` on a miss (`world_interact.go:1153-1175`). Scan chain: `Scene.Scene.AreaID` locates `Area.AreaData` rows, `AreaDataGroup[].AreaID` is expanded into `areas` in ascending order; each area's `Area.AreaRelationData` row is read, integer fields starting with `Collect` in `AreaRelationDataGroup` are used as collectible IDs, and `CollectionItem.CollectionItem.NewCollectionType` provides the category (`world_interact.go:1182-1239`)

#### Area Snapshot Overlay

`buildWorldAreaSnapshot` first calls `e.loadAreas(pid)`, then emits entries in `configAreas` order. For areas without an archive, when `e.cfg == nil || e.cfg.Server.MemorialMode`, it sends `Unlock` / level 5 without writing to disk; non-memorial servers keep `Close` / level 0; saved entries override the seed; archived areas outside the config are appended in ascending ID order, but only those owned by the current scene (`world_interact.go:1248-1279`)

`areaSceneOwners` resolves `Scene.Scene.AreaID` back to `Area.AreaData`'s `AreaDataGroup[].AreaID`, producing a many-to-many area-to-scene mapping, so area 3001 shared by scenes 3 and 6 is emitted only in those two scenes and does not leak into scene 2; without tables the mapping stays empty and out-of-config areas are skipped entirely (`world_interact.go:1281-1324`)

#### Collectible and Treasure Box Snapshot Overlay

`buildSceneCollectionsSnapshot` merges the seed categories with `loadWorldState().CollectedItems` and aggregates by category: the `itemMap` key is the decimal item number, collected items get `status=Reward` and the rest `NotReward`; `level` is the number collected in that category and `exp` is 0 (`world_interact.go:1333-1386`). `buildSceneTreasureBoxSnapshot` takes seeds from `sceneTreasureBoxesFor` and checks only `SceneOpenedBoxes[sceneID:index]`, with `TreasureRewards` excluded from the scene snapshot; opened boxes get `TreasureBoxState_Open` and the persisted `nextRefreshTime` with no rewards, while unopened boxes omit `state`, `rewards`, and `nextRefreshTime` so the client applies the descriptor default of `Close` (`world_interact.go:1580-1605`)

#### Per-Scene Filtering of Combat Snapshots

`combatSceneOwnersFor` caches three reverse maps by table instance: `Flag.Flag.FlagGroupInfo[].RelationID` links flag battle IDs to the `SceneID` on the same row, `Challenge.Challenge` prefers `SceneID` and falls back to the asset family, and `Riddle.Riddle` takes the family from `Level/Riddle/<Family>/` (`world_combat_scene.go:43-98`)

`sceneAssetFamilies` builds a family-to-scene reverse map from `Assets/Scenes/<Family>/` in `Scene.SceneName`, normalizes `TestSceneBattle00x` to `SceneBattle00x`, and lets scenes 1 and 3, 2 and 4, and 5 and 6 share ownership through common families; `buildWorldCombatSnapshot` checks the current scene ID against each ID's owner set, drops IDs without an owner with one log line, and leaves cross-scene progress in the archive untouched (`world_interact.go:1599-1663`,`world_combat_scene.go:141-231`)

#### Vehicle Seat Encoding

In the descriptor, `seatInfo` is `map<int32,uint32>`, and protojson accepts only JSON objects whose keys are decimal strings of seat numbers. `BuildSceneDataSnapshot` first aggregates `m.vehicles[key]` by `VehicleID` into `seatsByVehicle`, then generates one `VehicleInfo` per vehicle with fields `chairId` and `seatInfo`; multiple seats of the same vehicle share one map (`world_interact.go:1032-1049`)

### 5.3 Seat Occupancy State Machine

| Scenario | Precondition | State Change and Sends | Source Location |
| --- | --- | --- | --- |
| Sit on a chair | Target seat is unoccupied or belongs to the player | Under the lock, release all of the player's old chair and vehicle seats and write the new seat; after unlocking, reply with 1802 `isSit=true`, broadcasting `isSit=false` for released seats before broadcasting the new seat | `world_interact.go:319-377` |
| Seat takeover failure | The seat belongs to another player | `status=StatusCode_ChairSeatTaken`, reply with 1802 `isSit=false`, leave occupancy unchanged; send 1970 to other players | `world_interact.go:326-328`,`world_interact.go:347-357` |
| Stand up | `isSit=false` | Clear all seats of that player on this chair by `chairId`; the reply and broadcast use the actually released `seatId` | `world_interact.go:338-343`,`world_interact.go:358-368` |
| Sit in a vehicle | Target seat is unoccupied or belongs to the player | Release the player's old vehicle and chair seats and write the new seat; after unlocking, reply with 2766 and broadcast 2766 | `world_interact.go:400-450` |
| Cleanup | `ReleasePlayer` with `pid != 0` | Clear seats and owned campfires, broadcast 1802/2766/1926; when all three categories are empty, return immediately | `world_interact.go:764-809` |

### 5.4 Area and Moon Spot State Machine

1901 writes `Unlocked=false`; 1903 writes `Unlocked=true` and sets the level to 1 when it is 0; 1905 increments by `AreaMaxLevel` on top of 1903's behavior, without incrementing when `limit == 0` or the current level is not below the cap. The three requests share `e.invMu`, calling `loadAreas` before `saveAreas`, and reply with `msgID+1` (`area.go:72-101`)

The `operate` field of 2743 accepts the name strings `OperateType_Place` / `OperateType_Remove` / `OperateType_Move` and the numbers 1/2/3; unknown values go to `StatusCode_BAD_REQ`. Place replies with `StatusCode_FurnitureNumLimit` when the channel bucket reaches 30; Remove deletes by `instance_id`; only the host may change `pos` in Move (`world_interact.go:561-657`)

## 6. Concurrency, Lock Order, and Invariants

| Lock / Synchronization Object | Protected Object | Acquisition Order and Critical Section | Source Basis |
| --- | --- | --- | --- |
| `m.mu` (`sync.RWMutex`) | `chairs`,`vehicles`,`campFires`,`moonSpots`,`weather`,`emotionMoons`,`studiedActions`, and the three ID allocators | Lock first to check occupancy, delete, and write; collect the `chairSeatRelease` / `vehicleSeatRelease` entries to be broadcast into slices; perform network I/O after unlocking | `world_interact.go:34`,`world_interact.go:313-344`,`world_interact.go:757-809` |
| `m.mu.RLock` | Snapshot reads | Reads the channel's weather and interactables inside `BuildSceneDataSnapshot`, calls `RUnlock` immediately after reading, and performs config and archive reads after unlocking | `world_interact.go:1019-1064` |
| `e.invMu` | Area archive | Inside the lock, sequentially call `loadAreas`, modify `areas[areaID]`, and `saveAreas`; after unlocking, call `SendJSON` and log | `area.go:72-97` |
| `sceneSeedCache` (`sync.RWMutex`) | `byKey` | `RLock` to check the cache first, scan the table on a miss, then `Lock` to write the cache; the key includes the table instance pointer | `world_interact.go:1148-1175` |
| `sceneTreasureBoxCache` (`sync.Once`) | `byScene` | `loadSceneTreasureBoxSeeds` is called only once on first access; other accesses read the map directly | `world_interact.go:1396-1409` |

Invariants and boundaries:

| Invariant | Implementation | Source Basis |
| --- | --- | --- |
| A player occupies only one seat within a channel | Before sitting, `dropChairSeatsLocked` and `dropVehicleSeatsLocked` use the `owner` and `keep` parameters to retain the target seat and clear the others | `world_interact.go:329-336`,`world_interact.go:410-417` |
| A failed takeover leaves existing occupancy unchanged | The locked branch first checks `owner != 0 && owner != pid`, setting only `status` without writing `bucket` | `world_interact.go:326-337`,`world_interact.go:407-418` |
| Delete the channel key when a channel bucket becomes empty | `dropChairSeatsLocked` / `dropVehicleSeatsLocked` delete `m.chairs[key]` / `m.vehicles[key]` when `len(bucket) == 0` | `world_interact.go:181-183`,`world_interact.go:217-219` |
| Release broadcasts use the actually released seat ID | The release functions return `[]chairSeatRelease` / `[]vehicleSeatRelease`, and after unlocking broadcast each by `rel.Seat`; the stand-up reply takes `chairChanges[0].Seat.SeatID` | `world_interact.go:358-374`,`world_interact.go:427-449` |
| Cleanup applies only to the target channel and the specified player | `ReleasePlayer` returns when `pid == 0`; `ReleaseChairByID` returns when `channelID > math.MaxUint32` | `world_interact.go:765-767`,`world_interact.go:817-820` |
| Only the owner may remove a campfire | When `cf == nil || cf.Owner != pid`, reply with `StatusCode_FURNITURE_NOT_EXIST` | `world_interact.go:536-542` |
| The channel moon spot limit is 30 | The Place branch replies with `StatusCode_FurnitureNumLimit` when `len(bucket) >= 30` | `world_interact.go:602-605` |
| Emotion moons and action study deduplicate by the same key | A hit in `emotionMoons[pid][moonID]` replies with `StatusCode_ALREADY_COLLECTED`; a hit in `studiedActions[targetPID][actionID]` replies with `StatusCode_HasUnlocked` | `world_interact.go:676-681`,`world_interact.go:711-715` |

To be confirmed: the comment on `ReleaseChairByID` says it is called "for furniture removal by 1683", but the current repository shows only a test call at `world_interact_test.go:396` and no production call site; likewise, `SetWeather` appears only in a test call at `world_interact_test.go:513`, so its trigger entry point needs confirmation

## 7. Related Tests and Acceptance Commands

`world_interact_test.go` uses `newWorldTestHarness` to construct a temporary SQLite and `net.Pipe` session (`world_interact_test.go:44-94`); `r4_explore_test.go` reuses this harness and loads the real `Explore` config table, and response frames are strictly decoded with `DiscardUnknown:false` (`r4_explore_test.go:23-35`,`r4_explore_test.go:37-103`)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestResolveDefaultSpawnAndLiveZombieGuard` | Coordinates of the lobby and large-world spawn points, and that sessions which left the channel do not write to the live cache | `go test ./internal/game -run TestResolveDefaultSpawnAndLiveZombieGuard -count=1` |
| `TestSitChairBroadcastsToChannelPeers` | A receives an 1802 reply on sitting down, B in the same channel receives the broadcast, and A does not receive it twice | `go test ./internal/game -run TestSitChairBroadcastsToChannelPeers -count=1` |
| `TestSitChairStandUpClearsMismatchedSeat` | On standing up, a mismatched `seatId` still clears by `chairId` and broadcasts the actual seat ID | `go test ./internal/game -run TestSitChairStandUpClearsMismatchedSeat -count=1` |
| `TestSitChairTakenKeepsOccupancy` | A failed takeover replies with `StatusCode_ChairSeatTaken`, sends 1970, and leaves the original occupancy unchanged | `go test ./internal/game -run TestSitChairTakenKeepsOccupancy -count=1` |
| `TestSitChairSwitchReleasesOldSeat` | Switching chairs or vehicles broadcasts the old seat with `isSit=false` before broadcasting the new seat | `go test ./internal/game -run TestSitChairSwitchReleasesOldSeat -count=1` |
| `TestSitSeatReleasedOnPlayerLeave` | `ReleasePlayer` clears seats and broadcasts `isSit=false` | `go test ./internal/game -run TestSitSeatReleasedOnPlayerLeave -count=1` |
| `TestReleaseChairByIDClearsSeats` | `ReleaseChairByID` broadcasts 1802 per seat and clears all seats on the specified chair | `go test ./internal/game -run TestReleaseChairByIDClearsSeats -count=1` |
| `TestSitVehicleBroadcastsAndReleasesOnLeave` | 2765/2766 broadcasts, cleanup by vehicle ID, and release on leaving | `go test ./internal/game -run TestSitVehicleBroadcastsAndReleasesOnLeave -count=1` |
| `TestCampFireTooCloseRejected` | A second campfire within 1 meter horizontally is rejected with `StatusCode_CAMP_FIRE_TOO_CLOSE` | `go test ./internal/game -run TestCampFireTooCloseRejected -count=1` |
| `TestMoonSpotPlaceAndEmotionMoonDedup` | 2743 name-enum parsing, the 2744/2746/2580 order, and deduplication of repeated 2582 interactions | `go test ./internal/game -run TestMoonSpotPlaceAndEmotionMoonDedup -count=1` |
| `TestActionStudyAndWeather` | After a 2209 unlock, 2212 carries `actionId=2007`; after `SetWeather(1)`, 1918 is `WeatherType_RAINY` | `go test ./internal/game -run TestActionStudyAndWeather -count=1` |
| `TestBroadcastSceneActionSkipsActor` | 1208 is not sent to the actor themself, and other players receive one copy | `go test ./internal/game -run TestBroadcastSceneActionSkipsActor -count=1` |
| `TestBuildSceneDataSnapshotFields` | All 23 fields of 1016 are present, `tod_time < 86400`, and `EncodeJSON(1016)` succeeds | `go test ./internal/game -run TestBuildSceneDataSnapshotFields -count=1` |
| `TestSceneDataGatherLimitsFollowConfig` | `gatherLimitNum` for gathering types 1/2/3 is 50/15/15, and the lucky quotas are 50/10/10 | `go test ./internal/game -run TestSceneDataGatherLimitsFollowConfig -count=1` |
| `TestCollectingAndRewardProtobufRoundTrip` | 1742/1744 and 1016.collections share the `type`/`itemMap`/`level`/`exp` structure with `exp=0` | `go test ./internal/game -run TestCollectingAndRewardProtobufRoundTrip -count=1` |
| `TestSceneGardenDataForOwnerChannel` | The `gardenName`,`likesNum`, and furniture `rotation` fields of 1016 in the host's channel | `go test ./internal/game -run TestSceneGardenDataForOwnerChannel -count=1` |
| `TestSceneDataNoticeVehicleSeatInfoRoundTrip` | `seatInfo` is `map[string]uint32` before encoding, and after a real descriptor round trip of 1016, `seatInfo["2"]` remains 10001 | `go test ./internal/game -run TestSceneDataNoticeVehicleSeatInfoRoundTrip -count=1` |
| `TestSceneDataNoticeGardenDataUsesChannelOwner` | When visiting another player's garden, `placedCharacters` and `roomDecorList` come from the host rather than the viewer | `go test ./internal/game -run TestSceneDataNoticeGardenDataUsesChannelOwner -count=1` |
| `TestSetPlayingMusicNoteIgnoresOfflineSession` | Writing a music note from an offline session produces no live cache entry | `go test ./internal/game -run TestSetPlayingMusicNoteIgnoresOfflineSession -count=1` |
| `TestSceneGardenDataSplitsFurnitureByPlacer` | In 1016, f1 contains only host furniture, f6 covers all instances, and f7 contains only visitor furniture | `go test ./internal/game -run TestSceneGardenDataSplitsFurnitureByPlacer -count=1` |
| `TestSceneInterActionKeepingStatusReplay` | A 1919 persistent pose enters 1016.status and is unicast to late-joining players via 1922, with the cleanup condition taking effect | `go test ./internal/game -run TestSceneInterActionKeepingStatusReplay -count=1` |
| `TestSceneKeptActionStatusClearedOnLeaveAndJoin` | Leaving and switching channels clear the persistent pose cache | `go test ./internal/game -run TestSceneKeptActionStatusClearedOnLeaveAndJoin -count=1` |
| `TestSceneFurnitureNoticesExcludeOperator` | 1681's 2614 and 1683's 1698 are sent only to other players in the same channel | `go test ./internal/game -run TestSceneFurnitureNoticesExcludeOperator -count=1` |
| `TestChangeMusicalItemFurnitureResolvesChannelGarden` | Hosts, visitors, and public-channel players can all resolve in-channel furniture instances to musical item numbers | `go test ./internal/game -run TestChangeMusicalItemFurnitureResolvesChannelGarden -count=1` |
| `TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote` | After playing an instrument in another player's channel, the note is broadcast to players in that channel via 1208 | `go test ./internal/game -run TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote -count=1` |
| `TestChangeMusicalItemSelfSourceKeepsInstanceAsItem` | With a hand-held source, the instance ID is still handled as a musical item number | `go test ./internal/game -run TestChangeMusicalItemSelfSourceKeepsInstanceAsItem -count=1` |
| `TestSceneDataNoticeSeedsAllInteractables` | For scenes 1003 and 1, 1016 fully delivers 2/8 areas, at least 40 collectibles, and 2/134 treasure boxes, and can be encoded round-trip | `go test ./internal/game -run TestSceneDataNoticeSeedsAllInteractables -count=1` |
| `TestSceneDataNoticeAreaArchiveOverridesMemorialSeed` | Memorial-server seeds are not written to disk, explicit area archives take precedence, non-memorial servers do not fabricate unlocks, and opened treasure box states are merged | `go test ./internal/game -run TestSceneDataNoticeAreaArchiveOverridesMemorialSeed -count=1` |
| `TestIssue8OpenedBoxStateRoundTripAndSceneIsolation` | A 1745 open is reported as Open in 1016 with `nextRefreshTime` and no rewards, a replay returns `REPEAT_GET_REWARD`, and the same index in another scene stays independent | `go test ./internal/game -run TestIssue8OpenedBoxStateRoundTripAndSceneIsolation -count=1` |
| `TestIssue8LegacyTreasureRewardsIgnored` | A legacy `TreasureRewards[boxID]` record no longer reports an opened box because the snapshot only trusts the scene ledger | `go test ./internal/game -run TestIssue8LegacyTreasureRewardsIgnored -count=1` |
| `TestBuildWorldAreaSnapshotFiltersAreasByScene` | Out-of-config saved areas are emitted only in their owning scene, area 3001 of scene 3 does not leak into scene 2, and areas with no configured owner are dropped | `go test ./internal/game -run TestBuildWorldAreaSnapshotFiltersAreasByScene -count=1` |
| `TestBuildWorldCombatSnapshotFiltersProgressByScene` | A scene 1001 riddle and scene 4/5 flags appear only in their own 1016, scene 1 omits them, the challenge stays in scene 1, and filtering does not delete the archive | `go test ./internal/game -run TestBuildWorldCombatSnapshotFiltersProgressByScene -count=1` |
| `TestR4ExploreInitNotStartedUsesZeroStartTime` | 1820 for a not-yet-started dispatch has `startTime=0` and no `finishTime` | `go test ./internal/game -run TestR4ExploreInitNotStartedUsesZeroStartTime -count=1` |
| `TestR4ExploreStartUsesMillisAndConfiguredDuration` | In 1822, `startTime` is Unix milliseconds and `FinishTime` follows the `NeedTime` config of 1800 seconds | `go test ./internal/game -run TestR4ExploreStartUsesMillisAndConfiguredDuration -count=1` |
| `TestR4ExploreRewardAfterConfiguredDuration` | 1826 still grants a reward when the configured duration has passed and `FinishTime` is zero | `go test ./internal/game -run TestR4ExploreRewardAfterConfiguredDuration -count=1` |
| `TestR4ExploreRewardBeforeConfiguredDuration` | Before the duration is reached, 1826 replies with `StatusCode_EXPLORE_NOT_FINISH` and grants no reward | `go test ./internal/game -run TestR4ExploreRewardBeforeConfiguredDuration -count=1` |
| `TestR4ExploreLegacySecondArchiveMigrates` | Legacy archives with second-level `start_time` are promoted to milliseconds and become claimable | `go test ./internal/game -run TestR4ExploreLegacySecondArchiveMigrates -count=1` |
| `TestR4ExploreQuickFinishReportsMillis` | In 1824, `startTime` is in milliseconds and the reward is immediately claimable after acceleration | `go test ./internal/game -run TestR4ExploreQuickFinishReportsMillis -count=1` |

`world_interact_test.go` has 29 top-level test functions and `r4_explore_test.go` has 6, totaling 35

Batch acceptance commands:

| Command | Purpose |
| --- | --- |
| `go test ./internal/game -run 'TestSitChair\|TestSitVehicle\|TestReleaseChairByID\|TestSitSeatReleasedOnPlayerLeave\|TestCampFire\|TestMoonSpot\|TestActionStudyAndWeather' -count=1` | Seat, campfire, moon spot, and weather handlers |
| `go test ./internal/game -run 'TestBuildSceneDataSnapshot\|TestBuildWorldCombatSnapshotFiltersProgressByScene\|TestSceneDataGatherLimits\|TestSceneDataNotice\|TestSceneGardenData\|TestCollectingAndReward' -count=1` | 1016 snapshots, per-scene filtering, seeding, and encoding round trips |
| `go test ./internal/game -run 'TestR4Explore' -count=1` | Exploration progress strict-decoding regression |
| `go test ./internal/game -run 'TestSceneDataNoticeSeedsAllInteractables\|TestSceneDataNoticeAreaArchiveOverridesMemorialSeed\|TestSceneDataNoticeVehicleSeatInfoRoundTrip' -count=1 -v` | 1016 full seeding, area archives overriding memorial-server seeds, and vehicle seat `seatInfo` encoding round trips |
