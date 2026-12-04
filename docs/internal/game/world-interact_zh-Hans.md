# 世界交互与区域

> 覆盖源码：`internal/game/world_interact.go`、`internal/game/world_combat_scene.go`、`internal/game/area.go`
> 核对基线：`61f2604`
> 最后核对：2026-12-04

## 1. 模块定位与职责边界

本模块是按 `SceneKey` 分频道驻留内存的大世界交互物状态机，覆盖椅子与载具座位互斥、篝火近距限制、月影点摆放、情绪月亮防重、动作学习、天气切换、断线清理与 1016 全量快照组装（`world_interact.go:1-7`）；区域装置实现关闭、解锁与升级处理器，区域状态以 JSON 存入 `player_kv`，等级上限由 `AreaLevelData` 提供（`area.go:1-5`）。两个模块的处理器由 `engine.go` 的 `OnPacket` 分派直接挂载（`engine.go:692`、`engine.go:734-745`、`engine.go:912`、`engine.go:956`、`engine.go:1014-1017`）

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 椅子与载具座位互斥 | `world_interact.go:303`、`world_interact.go:387` | `HandleSitChair` 处理 1801 回 1802，`HandleSitVehicle` 处理 2765 回 2766；同一频道一个玩家只保留一处座位 |
| 座位变更广播 | `world_interact.go:234`、`world_interact.go:255`、`world_interact.go:276` | `sendChairSeatState`、`sendVehicleSeatState` 推 `isSit` 状态；`sendSitActionCancel` 推 1970 取消姿态 |
| 篝火摆放与移除 | `world_interact.go:458`、`world_interact.go:529`、`world_interact.go:505` | 1913 回 1914 并广播 1916，1923 回 1924 并广播 1926；`tooCloseLocked` 做水平距离平方检查 |
| 月影点摆放 | `world_interact.go:583`、`world_interact.go:561` | 2743 回 2744，按 Place/Remove/Move 更新后广播 2746 并推空载荷 2580 |
| 情绪月亮与动作学习 | `world_interact.go:665`、`world_interact.go:695` | 2581 回 2582 并防重；2209 回 2210，新解锁时广播 2212 |
| 天气与清理 | `world_interact.go:735`、`world_interact.go:764`、`world_interact.go:816` | `SetWeather` 广播 1918；`ReleasePlayer` 清座位与篝火并广播 1802/2766/1926；`ReleaseChairByID` 按椅子清座 |
| 1016 全量快照 | `world_interact.go:1008` | `BuildSceneDataSnapshot` 组装场景快照，按当前场景种子化区域、收集物与宝箱后叠加玩家存档 |
| 1016 探索进度按场景过滤 | `world_interact.go:1102`、`world_interact.go:1626`、`world_combat_scene.go:43` | `buildWorldCombatSnapshot` 接收当前 sceneID，只下发配置归属该场景的挑战、谜题与旗标进度 |
| 区域装置 | `area.go:66`、`area.go:104` | `handleAreaOperate` 处理 1901/1903/1905 并回 `msgID+1`；`handleAreaAchieveList` 回 1908 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责 MsgID 路由与认证闸 | `OnPacket` 的 `switch msgID` 在 `engine.go:692`、`engine.go:734-745`、`engine.go:912`、`engine.go:956`、`engine.go:1014-1017` 调用本模块处理器 |
| 不负责频道成员、同屏缓存与 1206 构造 | 由 `scene.go` 的 `SceneManager` 提供，`engine.go:1635`、`engine.go:1677` 直接调用 `e.scenes` |
| 不负责 1955 采集武器更新业务 | `handleCharacterGatherWeaponUpdate` 在 `combat_world_ext.go:908`，入口 `engine.go:756` |
| 不负责收集物与宝箱的领取业务 | `handleCollecting` 在 `world_dungeon.go:862`，`handleTreasureBoxOpen` 在 `world_dungeon.go:1037`；本模块只读取其持久化结果构造 1016 |
| 不负责玩家主档与家园读写 | `engine.go:1214`、`garden.go` 的 `loadGarden` / `saveGarden`，本模块通过 `e.store` 与 `e.loadGarden` 读取 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `netx.Session` | 处理器入参；通过 `PlayerInfo` / `Location` 取玩家与频道，通过 `SendJSON` 下发 | `world_interact.go:304`、`world_interact.go:309`、`world_interact.go:246` |
| `SceneManager` | `e.scenes.Peers` 提供同频道接收者，`e.scenes.Join` 在进频道时被调用 | `world_interact.go:131`、`engine.go:1635` |
| `store.Store` | 区域状态经 `GetArchiveKV` / `SetArchiveKV` 读写，房主 UID 经 `GetPlayer` 解析 | `area.go:46`、`area.go:59`、`world_interact.go:845` |
| `gamedata.Tables` | `e.tables` 与 `e.configInt32` / `LoadSheet` 提供种子与等级上限 | `world_interact.go:1184`、`area.go:88` |
| `Engine` | 处理器接收 `*Engine` 以便复用 `loadAreas`、`loadWorldState`、`loadWorldExt` 与 `invMu` | `world_interact.go:1248`、`world_interact.go:1335`、`world_interact.go:1559`、`area.go:72` |

## 2. 核心数据结构与持久化

### 2.1 关键结构

| 结构 | 关键字段 | 持久化 | 依据 |
| --- | --- | --- | --- |
| `WorldInteractManager` | `mu`、`chairs`、`vehicles`、`campFires`、`moonSpots`、`weather`、`emotionMoons`、`nextCampFireID`、`nextMoonSpotID`、`nextInstanceID`、`studiedActions` | 不持久化，进程重启后为空；按 `SceneKey` 分频道驻留内存 | `world_interact.go:33-45`、`world_interact.go:111-124` |
| `chairSeatKey` | `ChairID int64`、`SeatID int32` | 不持久化，作为 `chairs` 的键 | `world_interact.go:50-53` |
| `vehicleSeatKey` | `VehicleID uint32`、`SeatID int32` | 不持久化，作为 `vehicles` 的键；与椅子分开编码 | `world_interact.go:58-61` |
| `WorldCampFire` | `ID`、`Owner`、`Pos`、`Rot`、`ActionID`、`PlaceTime` | 不持久化；`toProtoMap` 产出 1914/1916/1016 共用载荷 | `world_interact.go:66-84` |
| `WorldMoonSpot` | `ID`、`InstanceID`、`Owner`、`Pos`、`Rot`、`CreateTime` | 不持久化；`toProtoMap` 产出 2744/2746/1016 共用载荷 | `world_interact.go:89-106` |
| `chairSeatRelease` / `vehicleSeatRelease` | `Seat`、`Owner` | 不持久化，持锁删除时使用于解锁后广播 | `world_interact.go:144-155` |
| `sceneSeedConfig` | `areas []uint32`、`collections map[uint32]uint32` | 不持久化，只读种子 | `world_interact.go:1135-1138` |
| `sceneSeedKey` / `sceneSeedCache` | `tables *gamedata.Tables`、`sceneID uint32`；`byKey map[sceneSeedKey]sceneSeedConfig` | 不持久化，按表实例与场景 ID 缓存 | `world_interact.go:1143-1151` |
| `sceneTreasureBoxSeed` / `sceneTreasureBoxCache` | `BoxID`、`Index`；`sync.Once` 与 `byScene` | 不持久化，首次访问只加载一次 | `world_interact.go:1391-1399` |
| `combatSceneOwners` / `combatSceneOwnerCache` | `flags`、`riddles`、`challenges` 三个编号到场景集合的映射；按表实例缓存 | 不持久化，首次访问扫表后缓存，表实例不同则重新构建 | `world_combat_scene.go:22-39` |
| `AreaProgress` | `Unlocked bool`、`Level uint32` | 存 `player_kv`，见 2.2 | `area.go:24-27` |

### 2.2 持久化位置

| 状态 | 存放位置 | namespace / k | 依据 |
| --- | --- | --- | --- |
| 区域开关与等级 | `player_kv` | `areaNamespace = "area"`、`areaStateKey = "areas_json"`，值为 `map[uint32]AreaProgress` 的 JSON | `area.go:17-18`、`area.go:41-61` |
| 收集物已领状态、副本进入次数 | `player_kv` | `worldNamespace = "world"`、`worldStoreKey = "state_json"` | `world_dungeon.go:26-27`、`world_dungeon.go:564`、`world_dungeon.go:776` |
| 场景宝箱已开状态与刷新时间、图鉴/考古宝箱状态、挑战/谜题/旗标进度 | `player_kv` | `worldExtNamespace = "world_ext"`、`worldExtKey = "state_json"`；场景宝箱键为 `SceneOpenedBoxes[sceneID:index]` 与 `SceneBoxRefreshTimes[sceneID:index]`，图鉴/考古仍用 `TreasureRewards[boxID]` | `combat_world_ext.go:24-25`、`combat_world_ext.go:127`、`combat_world_ext.go:207`、`combat_world_ext.go:221-243` |
| 椅子、载具座位、篝火、月影点、天气、情绪月亮、动作学习 | 仅进程内存 | 无持久键 | `world_interact.go:33-45`、`world_interact.go:111-124` |

`player_kv` 的读写入口只有 `loadAreas` / `saveAreas`、`loadWorldState` / `saveWorldState` 与 `loadWorldExt` / `saveWorldExt`，种子快照本身不写回存档（`world_interact.go:1249`、`world_interact.go:1335`、`world_interact.go:1559`）。测试 `TestSceneDataNoticeAreaArchiveOverridesMemorialSeed` 断言纪念服种子不写入区域存档（`world_interact_test.go:1527-1529`）

## 3. 协议与入口清单

消息名与字段类型由 `protocoldata/tables.gz` 的 `FileDescriptorSet` 提供（`protocol.LoadRegistryBytes`，`internal/protocol/registry.go:70-164`）。协议入口共 45 条 opcode：本模块直接挂载 11 条、本模块产出 19 条、相邻入口 15 条

### 3.1 本模块直接挂载的入站 opcode

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1801 | SceneSitChairReq | 客户端→服务端 | e.worldInteract.HandleSitChair(e, sess, pkt)（engine.go:692） | `chairId:int64`、`seatId:int32`、`isSit:bool` |
| 2765 | SceneSitVehicleReq | 客户端→服务端 | e.worldInteract.HandleSitVehicle(e, sess, pkt)（engine.go:912） | `chairId:uint32`、`seatId:int32`、`isSit:bool` |
| 1913 | PlaceCampFireReq | 客户端→服务端 | e.worldInteract.HandlePlaceCampFire(e, sess, pkt)（engine.go:740） | `pos:message`、`rot:message`、`actionId:uint32` |
| 1923 | RemoveCampFireReq | 客户端→服务端 | e.worldInteract.HandleRemoveCampFire(e, sess, pkt)（engine.go:744） | `campFireId:uint32` |
| 2743 | PlaceMoonSpotReq | 客户端→服务端 | e.worldInteract.HandlePlaceMoonSpot(e, sess, pkt)（engine.go:1016） | `operate:enum`、`data:message` |
| 2581 | EmotionMoonInteractReq | 客户端→服务端 | e.worldInteract.HandleEmotionMoonInteract(e, sess, pkt)（engine.go:1014） | `emotionMoonId:uint32` |
| 2209 | ActionStudyReq | 客户端→服务端 | e.worldInteract.HandleActionStudy(e, sess, pkt)（engine.go:956） | `playerId:uint32`、`actionId:uint32` |
| 1901 | AreaCloseReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:734） | `areaId:uint32` |
| 1903 | AreaUnlockReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:734） | `areaId:uint32` |
| 1905 | AreaLevelUpReq | 客户端→服务端 | e.handleAreaOperate(sess, pkt)（engine.go:734） | `areaId:uint32` |
| 1907 | AreaAchieveListReq | 客户端→服务端 | e.handleAreaAchieveList(sess, pkt)（engine.go:736） | `areaId:uint32` |

### 3.2 本模块产出的出站 opcode

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1016 | SceneDataNotice | 服务端→客户端 | e.worldInteract.BuildSceneDataSnapshot(e, sess, sceneID, channelID, players, beacons)（engine.go:1650） | `status:enum`、`data:message` |
| 1802 | SceneSitChairRsp | 服务端→客户端 | HandleSitChair（world_interact.go:348、world_interact.go:362）、sendChairSeatState（world_interact.go:246） | `status:enum`、`playerId:uint32`、`chairId:int64`、`seatId:int32`、`isSit:bool` |
| 2766 | SceneSitVehicleRsp | 服务端→客户端 | HandleSitVehicle（world_interact.go:431）、sendVehicleSeatState（world_interact.go:267） | `status:enum`、`playerId:uint32`、`chairId:uint32`、`seatId:int32`、`isSit:bool`；`chairId` 字段载具编号 |
| 1970 | SendActionNotice | 服务端→客户端 | sendSitActionCancel（world_interact.go:290） | `status:enum`、`actionId:uint32`、`fromPlayerId:uint32`、`fromPlayerName:string` |
| 1914 | PlaceCampFireRsp | 服务端→客户端 | HandlePlaceCampFire（world_interact.go:490） | `status:enum`、`campFire:message` |
| 1916 | PlaceCampFireNotice | 服务端→客户端 | HandlePlaceCampFire（world_interact.go:494） | `status:enum`、`campFires:message` |
| 1924 | RemoveCampFireRsp | 服务端→客户端 | HandleRemoveCampFire（world_interact.go:549） | `status:enum` |
| 1926 | RemoveCampFireNotice | 服务端→客户端 | HandleRemoveCampFire（world_interact.go:550）、ReleasePlayer（world_interact.go:807） | `status:enum`、`campFireId:uint32` |
| 2744 | PlaceMoonSpotRsp | 服务端→客户端 | HandlePlaceMoonSpot（world_interact.go:647） | `status:enum` |
| 2746 | PlaceMoonSpotNotice | 服务端→客户端 | HandlePlaceMoonSpot（world_interact.go:651） | `status:enum`、`operate:enum`、`data:message`、`player_id:uint32` |
| 2580 | CollectMoonInfoUpdateNotice | 服务端→客户端 | HandlePlaceMoonSpot（world_interact.go:657） | `status:enum`，空信号，点位数据由 1016.moonSpots 提供 |
| 2582 | EmotionMoonInteractRsp | 服务端→客户端 | HandleEmotionMoonInteract（world_interact.go:678、world_interact.go:684） | `status:enum`、`info:message` |
| 2210 | ActionStudyRsp | 服务端→客户端 | HandleActionStudy（world_interact.go:718） | `status:enum` |
| 2212 | ActionStudyNotice | 服务端→客户端 | HandleActionStudy（world_interact.go:722） | `status:enum`、`playerId:uint32`、`name:string`、`actionId:uint32` |
| 1918 | SceneWeatherChangeNotice | 服务端→客户端 | SetWeather（world_interact.go:753） | `status:enum`、`weatherType:enum`，取 `WeatherType_SUNNY` 或 `WeatherType_RAINY` |
| 1902 | AreaCloseRsp | 服务端→客户端 | handleAreaOperate（area.go:98，回 `msgID+1`） | `status:enum`、`area:message` |
| 1904 | AreaUnlockRsp | 服务端→客户端 | handleAreaOperate（area.go:98，回 `msgID+1`） | `status:enum`、`area:message` |
| 1906 | AreaLevelUpRsp | 服务端→客户端 | handleAreaOperate（area.go:98，回 `msgID+1`） | `status:enum`、`area:message`；descriptor 还有 `items:message`、`achieves:message`，处理器未写入 |
| 1908 | AreaAchieveListRsp | 服务端→客户端 | handleAreaAchieveList（area.go:106） | `status:enum`、`areaId:uint32`、`achieves:message` |

### 3.3 相邻入口（Handler 不在覆盖文件内）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1005 | PlayerMainDataReq | 客户端→服务端 | e.handlePlayerMainData(sess, pkt)（engine.go:442）；经 `enterSceneAndBroadcastAt` 下发 1016（engine.go:1618） | 无字段 |
| 1201 | ChangeSceneChannelReq | 客户端→服务端 | e.handleChangeSceneChannel(sess, pkt)（engine.go:466、engine.go:1778） | `scene_id:uint32`、`channel_label:uint32`、`pos:message`、`rot:message`、`target_player_label:uint32` |
| 1202 | ChangeSceneChannelRsp | 服务端→客户端 | handleChangeSceneChannel（engine.go:1798、engine.go:1811） | `status:enum`、`scene_id:uint32`、`channel_id:uint32`、`channel_label:uint32`、`target_player_id:uint32` |
| 1955 | CharacterGatherWeaponUpdateReq | 客户端→服务端 | e.handleCharacterGatherWeaponUpdate(sess, pkt)（engine.go:756、combat_world_ext.go:908） | `character_id:uint32`、`weapon_id:uint32` |
| 1741 | CollectingReq | 客户端→服务端 | e.handleCollecting(sess, pkt)（engine.go:670、world_dungeon.go:862） | `itemId:uint32` |
| 1742 | CollectingRsp | 服务端→客户端 | handleCollecting（world_dungeon.go:862） | `status:enum`、`collections:message`、`items:message` |
| 1743 | CollectionRewardReq | 客户端→服务端 | e.handleCollectionReward(sess, pkt)（engine.go:672） | `itemId:uint32` |
| 1744 | CollectionRewardRsp | 服务端→客户端 | handleCollectionReward | `status:enum`、`collectionRewardData:message`、`items:message` |
| 1745 | TreasureBoxOpenReq | 客户端→服务端 | e.handleTreasureBoxOpen(sess, pkt)（engine.go:674、world_dungeon.go:1037） | `boxType:enum`、`treasureBoxIndex:uint32`、`loc_type:enum` |
| 1747 | TreasureBoxPickupReq | 客户端→服务端 | e.handleTreasureBoxPickup(sess, pkt)（engine.go:676） | `boxType:enum`、`boxIndex:uint32`、`pickIndex:int32`、`loc_type:enum` |
| 1751 | GatherReq | 客户端→服务端 | e.handleGather(sess, pkt)（engine.go:680） | `gatherItem:message` |
| 1919 | SceneInterActionPlayStatusReq | 客户端→服务端 | e.handleSceneInterActionPlayStatus(sess, pkt)（engine.go:742） | `actionStatus:message`、`pushType:enum` |
| 1922 | SceneInterActionPlayStatusNotice | 服务端→客户端 | engine.go:1665 按 `GetKeptActionStatus` 单播补发 | `status:enum`、`actionStatus:message`、`pushType:enum`、`playerId:uint32` |
| 2578 | GetCollectMoonInfoRsp | 服务端→客户端 | 由 2577 请求触发，字段 `emotionMoons` 与 1016 情绪月亮共用来源 | `status:enum`、`sceneId:uint32`、`collectedMoonIds:uint32`、`emotionMoons:message` |
| 1683 | TakeOutFurnitureReq | 客户端→服务端 | `ReleaseChairByID` 的注释标注供 1683 调用（world_interact.go:811-815），当前仓库未见生产调用点 | `furnitureId:int64`、`isPutInPackage:bool` |

待确认：`isWorldCombatSnapshotScene` 的注释写 `NewSceneType`，代码读取 `scene.SceneType`（`world_interact.go:1114-1126`），两者的字段名是否对应需按 descriptor 核对

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Scene.Scene` | `sceneID` | `AreaID` 供 `scanSceneSeedConfig` 定位区域组（`world_interact.go:1184`）；`GatherRuleID` 供 `gatherRuleForScene` 定位配额（`world_dungeon.go:168-177`）；`SceneType` 供 `isWorldCombatSnapshotScene`（`world_interact.go:1126`） | `AreaID` 缺失返回空种子（`world_interact.go:1185-1187`）；`GatherRuleID` 缺失继续下一级（`world_dungeon.go:179-188`）；表未加载时 1..6、100、1000..1003 返回 `true`（`world_interact.go:1121-1123`） |
| `Area.AreaData` | `AreaID` | `AreaDataGroup[].AreaID` 展开为 `cfg.areas` 并升序（`world_interact.go:1188-1205`） | `LoadSheet` 失败或行缺失返回空 cfg（`world_interact.go:1189-1195`） |
| `Area.AreaRelationData` | `areaID` | `AreaRelationDataGroup` 中以 `Collect` 开头的整数字段作为收集物 ID（`world_interact.go:1208-1236`） | `LoadSheet` 失败时跳过全部收集物（`world_interact.go:1209-1236`） |
| `CollectionItem.CollectionItem` | `itemID` | `NewCollectionType` 决定收集物分类（`world_interact.go:1229-1232`） | 字段缺失时跳过该收集物（`world_interact.go:1230-1232`） |
| `TreasureBox.TreasureBox` | `boxID` | `NewTreasureBoxType` 映射 2/3/4 为 `ETreasureBoxType_Encounter` / `_Riddle` / `_Game`（`world_interact.go:1536-1550`） | 缺配置或未知值返回 `ETreasureBoxType_Normal`（`world_interact.go:1538-1550`） |
| `Area.AreaLevelData` | `areaID` | `AreaMaxLevels` 由 `AreaLevelDataGroup[].AreaLevelID` 取最大值（`gamedata/gamedata.go:1966-2000`），供 1905 升级上限（`area.go:88-91`） | `AreaMaxLevel` 返回 0 时不升级（`area.go:89-91`） |
| `Gather.Gather` | 行内 `GatherGroupInfo[].NewGatherType` | `gatherTypesFromConfig` 收集并升序去重采集类型（`world_dungeon.go:131-157`） | 表、行或字段缺失返回空列表（`world_dungeon.go:132-137`） |
| `Gather.GatherRule` | `ruleID`；默认取 `rows[0]` | `WoodNum` / `StoneNum` / `ButterflyNum` / `WaterNum` / `PickNum` 及对应 `LuckyFinish*` 作为配额（`world_dungeon.go:119-124`、`world_dungeon.go:164-188`） | 缺行时回退 `Scene.GatherNumber`，再回退默认行；全部缺失时回退内置表（`world_dungeon.go:179-188`、`world_dungeon.go:254`） |
| `Scene.GatherNumber` | `sceneID` | 采集配额的次选来源（`world_dungeon.go:179-183`） | 缺行继续下一级（`world_dungeon.go:183`） |
| `Flag.Flag` | `sheetIDs("Flag", "Flag", nil)` | `e.tables.FlagIDs` 填充 1016.flagIds（`world_interact.go:1657-1660`、`gamedata/gamedata.go:1601`） | `e.tables` 为 nil 时下发空切片（`world_interact.go:1657-1658`） |
| `Flag.Flag` | `FlagGroupInfo[].RelationID` | `scanCombatSceneOwners` 把旗标战斗编号映射到同行 `SceneID`，只下发归属当前场景的 1016.flags（`world_combat_scene.go:80-98`） | 行、RelationID 或 SceneID 缺失时该编号无归属，快照丢弃并打印 `[game] combat snapshot drop flag ...` |
| `Riddle.Riddle` | `AssetFullName` | 家族名取 `Level/Riddle/<Family>/` 第三段，与 `Scene.SceneName` 的 `Assets/Scenes/<Family>/` 对齐（`world_combat_scene.go:116-130`、`world_combat_scene.go:141-181`） | 家族或行缺失时无归属，快照丢弃并打印 `[game] combat snapshot drop riddle ...` |
| `Challenge.Challenge` | `SceneID`；缺省时 `AssetFullName` | 优先用 `SceneID` 定位场景，缺失时按资源家族兜底（`world_combat_scene.go:100-114`） | 两个字段都不可用时无归属，快照丢弃并打印 `[game] combat snapshot drop challenge ...` |
| `ScenesConfigAsset.json` | `Scenes[].ID` 或 `SceneId`；`CollectionTreasureInfos[].ID` / `Index` | `loadSceneTreasureBoxSeeds` 只解析 `Scenes`，`Dungeons` 中的 815 条宝箱信息不加载（`world_interact.go:1436-1479`） | 文件不存在、解析失败或解析结果为空时回退 `builtinSceneTreasureBoxSeeds`（`world_interact.go:1437-1440`、`world_interact.go:1452-1454`、`world_interact.go:1475-1477`）；某场景种子为空时 1016 不下发宝箱，首次触发打一条限流 WARN（`world_interact.go:1583-1588`） |
| `protocoldata/tables.gz` | 不适用 | `defaultGatherTables` 为无引擎上下文的采集配额提供兜底表（`world_dungeon.go:232-240`） | 加载失败后保留 nil，后续调用沿用（`world_dungeon.go:233-239`） |

场景时钟不取配置表：`serverSceneTimeZone` 为 `time.FixedZone("UTC+8", 8*60*60)`，与 1004 的 `server_time_zone` 28800 秒一致，`sceneTimeOfDaySeconds` 取本地钟面时间（`world_interact.go:986-1001`）

待确认：`buildGatherLimits` 把 `gatherNum` 固定写为 0，源码注释说明服务端未累计当日次数（`world_dungeon.go:190-220`），是否由客户端自行统计需核对

## 5. 关键调用链与状态机

### 5.1 进场与切频道触发 1016

1005 登录与 1201 切换场景频道都进入 `enterSceneAndBroadcastAt`；加入前按会话旧位置调用 `ReleasePlayer`，`scenes.Join` 成功后构造玩家列表并调用 `BuildSceneDataSnapshot`，随后补发 1922 与 1206（`engine.go:1629-1681`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant W as WorldInteractManager
    C->>E: 1005 或 1201 进入场景频道
    E->>W: ReleasePlayer 旧频道座位与篝火
    E->>E: scenes.Join 与 UpdateLiveState
    E->>W: BuildSceneDataSnapshot
    W-->>E: 1016 data
    E-->>C: 1016 SceneDataNotice
    E-->>C: 1922 姿态与 1206 位置补发
```

### 5.2 1016 全量种子化

`BuildSceneDataSnapshot` 先填充基础字段，再按场景种子化区域、收集物与宝箱，最后叠加玩家存档状态（`world_interact.go:1008-1111`）

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 读 `m.weather`、`m.chairs`、`m.vehicles`、`m.campFires`、`m.moonSpots`，在 `m.mu.RLock` 内完成 | `world_interact.go:1019-1062` |
| 2 | `buildSceneCollectionsSnapshot` 读场景种子与 `loadWorldState().CollectedItems` | `world_interact.go:1064`、`world_interact.go:1333-1386` |
| 3 | `e.sceneGatherLimits(sceneID)` 生成 `gatherLimits` | `world_interact.go:1067`、`world_dungeon.go:248-255` |
| 4 | 按 `resolveGardenOwnerPID` 读取房主花园的 `placedCharacters` 与 `roomDecorList` | `world_interact.go:1074-1080`、`world_interact.go:840-855` |
| 5 | 基础字段 `sceneId`、`channelId`、`channel_label`、`players`、`tod_time`、`weatherType` 等写入 `data` | `world_interact.go:1082-1099` |
| 6 | `isWorldCombatSnapshotScene` 为真时追加 `areas`、`challenges`、`riddles`、`flags`、`flagIds`、`treasureBoxes`、`dungeons`，其中三类探索进度按当前 sceneID 过滤 | `world_interact.go:1100-1109`、`world_interact.go:1120-1130`、`world_interact.go:1599-1663` |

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

#### 场景种子扫描

`sceneSeedConfigFor` 以 `(tables 实例, sceneID)` 为键做双层检查缓存，未命中时调用 `scanSceneSeedConfig`（`world_interact.go:1153-1175`）。扫描链路：`Scene.Scene.AreaID` 定位 `Area.AreaData` 行，展开 `AreaDataGroup[].AreaID` 得到 `areas` 并升序；逐区域读 `Area.AreaRelationData` 行，把 `AreaRelationDataGroup` 中以 `Collect` 开头的整数字段作为收集物 ID，再以 `CollectionItem.CollectionItem.NewCollectionType` 得到分类（`world_interact.go:1182-1239`）

#### 区域快照叠加

`buildWorldAreaSnapshot` 先取 `e.loadAreas(pid)`，再按 `configAreas` 顺序输出。未存档区域在 `e.cfg == nil || e.cfg.Server.MemorialMode` 时下发 `Unlock` / level 5，不写盘；非纪念服保持 `Close` / level 0；已存档项始终覆盖种子；配置外但已存档的区域按 ID 升序追加，且只追加归属当前场景的条目（`world_interact.go:1248-1279`）

`areaSceneOwners` 以 `Scene.Scene.AreaID` 反查 `Area.AreaData` 的 `AreaDataGroup[].AreaID`，得到区域到场景的多对多映射，因此场景 3 与场景 6 共用的 3001 只在这两个场景下发，不会泄露到场景 2；表缺失时映射为空，配置外区域整批跳过（`world_interact.go:1281-1324`）

#### 收集物与宝箱快照叠加

`buildSceneCollectionsSnapshot` 把种子分类与 `loadWorldState().CollectedItems` 合并，按分类聚合：`itemMap` 的键为十进制物品号，已收集项 `status=Reward`，其余 `NotReward`；`level` 为该分类已收集数量，`exp` 为 0（`world_interact.go:1333-1386`）。`buildSceneTreasureBoxSnapshot` 从 `sceneTreasureBoxesFor` 取种子，只按 `SceneOpenedBoxes[sceneID:index]` 判定已开，`TreasureRewards` 不参与场景快照；已开写 `TreasureBoxState_Open` 与持久化的 `nextRefreshTime`，`rewards` 留空；未开箱省略 `state`、`rewards` 与 `nextRefreshTime`，让客户端按 descriptor 默认的 `Close` 处理（`world_interact.go:1580-1605`）

#### 战斗进度快照的场景过滤

`combatSceneOwnersFor` 按表实例缓存三类反查映射：`Flag.Flag.FlagGroupInfo[].RelationID` 关联旗标战斗编号并取同行 `SceneID`，`Challenge.Challenge` 优先读 `SceneID` 再用资源家族兜底，`Riddle.Riddle` 取 `Level/Riddle/<Family>/` 的家族名（`world_combat_scene.go:43-98`）

`sceneAssetFamilies` 从 `Scene.SceneName` 的 `Assets/Scenes/<Family>/` 建立家族到场景的反查，`TestSceneBattle00x` 归一为 `SceneBattle00x`，场景 1 与 3、场景 2 与 4、场景 5 与 6 因共用家族而共享归属；`buildWorldCombatSnapshot` 对三类编号逐条判断当前 sceneID 是否在归属集合中，解析不到归属的编号不下发并打一条日志，存档中的跨场景进度保持原状（`world_interact.go:1599-1663`、`world_combat_scene.go:141-231`）

#### 载具座位编码

descriptor 中 `seatInfo` 为 `map<int32,uint32>`，protojson 只接受座位号十进制字符串作为键的 JSON 对象。`BuildSceneDataSnapshot` 先把 `m.vehicles[key]` 按 `VehicleID` 聚合到 `seatsByVehicle`，再为每台载具生成一条 `VehicleInfo`，字段为 `chairId` 与 `seatInfo`；同一载具的多个座位共用一张映射（`world_interact.go:1032-1049`）

### 5.3 座位占用状态机

| 场景 | 前置条件 | 状态变化与下发 | 源码位置 |
| --- | --- | --- | --- |
| 坐下椅子 | 目标座位无人或为本人 | 持锁释放本人全部旧椅子座位与旧载具座位，写入新座位；解锁后回 1802 `isSit=true`，先广播释放项的 `isSit=false` 再广播新座位 | `world_interact.go:319-377` |
| 抢座失败 | 座位属于他人 | `status=StatusCode_ChairSeatTaken`，回 1802 `isSit=false`，不改动占用；向其他玩家发 1970 | `world_interact.go:326-328`、`world_interact.go:347-357` |
| 起身 | `isSit=false` | 按 `chairId` 清理该玩家在这把椅子上的全部座位，回包与广播使用真正释放的 `seatId` | `world_interact.go:338-343`、`world_interact.go:358-368` |
| 坐下载具 | 目标座位无人或为本人 | 释放本人旧载具座位与旧椅子座位，写入新座位；解锁后回 2766 并广播 2766 | `world_interact.go:400-450` |
| 清理 | `ReleasePlayer` 且 `pid != 0` | 清座位与自有篝火，广播 1802/2766/1926；三类都为空时直接返回 | `world_interact.go:764-809` |

### 5.4 区域与月影点状态机

1901 写 `Unlocked=false`；1903 写 `Unlocked=true`，等级为 0 时置 1；1905 在 1903 的基础上按 `AreaMaxLevel` 递增，`limit == 0` 或当前等级不小于上限时不递增。三种请求共用 `e.invMu`，先 `loadAreas` 再 `saveAreas`，回包编号为 `msgID+1`（`area.go:72-101`）

2743 的 `operate` 支持名称字符串 `OperateType_Place` / `OperateType_Remove` / `OperateType_Move` 与数字 1/2/3，未知值走 `StatusCode_BAD_REQ`。Place 在频道桶达到 30 时回 `StatusCode_FurnitureNumLimit`；Remove 按 `instance_id` 删除；Move 仅房主可改 `pos`（`world_interact.go:561-657`）

## 6. 并发、锁顺序与不变量

| 锁 / 同步对象 | 保护对象 | 获取顺序与临界区 | 源码依据 |
| --- | --- | --- | --- |
| `m.mu`（`sync.RWMutex`） | `chairs`、`vehicles`、`campFires`、`moonSpots`、`weather`、`emotionMoons`、`studiedActions` 与三个 ID 分配器 | 先加锁做查占用、删除与写入，把待广播的 `chairSeatRelease` / `vehicleSeatRelease` 收集到切片，解锁后再做网络 I/O | `world_interact.go:34`、`world_interact.go:313-344`、`world_interact.go:757-809` |
| `m.mu.RLock` | 快照读取 | 在 `BuildSceneDataSnapshot` 内读频道的天气与交互物，读完立即 `RUnlock`，配置与存档读取放在解锁之后 | `world_interact.go:1019-1064` |
| `e.invMu` | 区域存档 | 锁内依次 `loadAreas`、修改 `areas[areaID]`、`saveAreas`，解锁后再 `SendJSON` 与记日志 | `area.go:72-97` |
| `sceneSeedCache`（`sync.RWMutex`） | `byKey` | 先 `RLock` 查缓存，未命中时扫表，再 `Lock` 写缓存；键含表实例指针 | `world_interact.go:1148-1175` |
| `sceneTreasureBoxCache`（`sync.Once`） | `byScene` | 首次访问只调用一次 `loadSceneTreasureBoxSeeds`，其余访问直接读映射 | `world_interact.go:1396-1409` |

不变量与边界：

| 不变量 | 实现方式 | 源码依据 |
| --- | --- | --- |
| 同一频道内一个玩家只占一处座位 | 坐下前 `dropChairSeatsLocked` 与 `dropVehicleSeatsLocked` 用 `owner` 与 `keep` 参数保留目标座位并清掉其余座位 | `world_interact.go:329-336`、`world_interact.go:410-417` |
| 抢座失败不改动已有占用 | 先在持锁分支判 `owner != 0 && owner != pid`，只置 `status` 不写 `bucket` | `world_interact.go:326-337`、`world_interact.go:407-418` |
| 频道桶清空后删除频道键 | `dropChairSeatsLocked` / `dropVehicleSeatsLocked` 在 `len(bucket) == 0` 时删除 `m.chairs[key]` / `m.vehicles[key]` | `world_interact.go:181-183`、`world_interact.go:217-219` |
| 释放广播使用真正释放的座位号 | 释放函数返回 `[]chairSeatRelease` / `[]vehicleSeatRelease`，解锁后按 `rel.Seat` 逐条广播；起身回包取 `chairChanges[0].Seat.SeatID` | `world_interact.go:358-374`、`world_interact.go:427-449` |
| 清理只作用于目标频道与指定玩家 | `ReleasePlayer` 在 `pid == 0` 时返回；`ReleaseChairByID` 在 `channelID > math.MaxUint32` 时返回 | `world_interact.go:765-767`、`world_interact.go:817-820` |
| 篝火仅归属者可移除 | `cf == nil || cf.Owner != pid` 时回 `StatusCode_FURNITURE_NOT_EXIST` | `world_interact.go:536-542` |
| 频道月影点数量上限为 30 | Place 分支在 `len(bucket) >= 30` 时回 `StatusCode_FurnitureNumLimit` | `world_interact.go:602-605` |
| 情绪月亮与动作学习对同一键去重 | `emotionMoons[pid][moonID]` 命中时回 `StatusCode_ALREADY_COLLECTED`；`studiedActions[targetPID][actionID]` 命中时回 `StatusCode_HasUnlocked` | `world_interact.go:676-681`、`world_interact.go:711-715` |

待确认：`ReleaseChairByID` 的注释写「供家具移除 1683 调用」，当前仓库只见 `world_interact_test.go:396` 的测试调用，未见生产调用点；`SetWeather` 同样只见 `world_interact_test.go:513` 的测试调用，触发入口待确认

## 7. 关联测试与验收命令

`world_interact_test.go` 使用 `newWorldTestHarness` 构造临时 SQLite 与 `net.Pipe` 会话（`world_interact_test.go:44-94`），`r4_explore_test.go` 复用该 harness 并加载真实 `Explore` 配置表，响应帧以 `DiscardUnknown:false` 严格解码（`r4_explore_test.go:23-35`、`r4_explore_test.go:37-103`）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestResolveDefaultSpawnAndLiveZombieGuard` | 大厅与大世界出生点坐标，以及离频道会话不写入 live 缓存 | `go test ./internal/game -run TestResolveDefaultSpawnAndLiveZombieGuard -count=1` |
| `TestSitChairBroadcastsToChannelPeers` | A 坐下收到 1802 回包、同频道 B 收到广播且 A 不重复收 | `go test ./internal/game -run TestSitChairBroadcastsToChannelPeers -count=1` |
| `TestSitChairStandUpClearsMismatchedSeat` | 起身 `seatId` 不一致仍按 `chairId` 清理并广播真实座位号 | `go test ./internal/game -run TestSitChairStandUpClearsMismatchedSeat -count=1` |
| `TestSitChairTakenKeepsOccupancy` | 抢座失败回 `StatusCode_ChairSeatTaken`、发 1970 且原占用不变 | `go test ./internal/game -run TestSitChairTakenKeepsOccupancy -count=1` |
| `TestSitChairSwitchReleasesOldSeat` | 换椅子与换载具先广播旧座位 `isSit=false` 再广播新座位 | `go test ./internal/game -run TestSitChairSwitchReleasesOldSeat -count=1` |
| `TestSitSeatReleasedOnPlayerLeave` | `ReleasePlayer` 清理座位并广播 `isSit=false` | `go test ./internal/game -run TestSitSeatReleasedOnPlayerLeave -count=1` |
| `TestReleaseChairByIDClearsSeats` | `ReleaseChairByID` 逐座位广播 1802 并清空指定椅子上的全部座位 | `go test ./internal/game -run TestReleaseChairByIDClearsSeats -count=1` |
| `TestSitVehicleBroadcastsAndReleasesOnLeave` | 2765/2766 广播、按载具 ID 清理与离场释放 | `go test ./internal/game -run TestSitVehicleBroadcastsAndReleasesOnLeave -count=1` |
| `TestCampFireTooCloseRejected` | 水平 1 米内第二座篝火被 `StatusCode_CAMP_FIRE_TOO_CLOSE` 拒绝 | `go test ./internal/game -run TestCampFireTooCloseRejected -count=1` |
| `TestMoonSpotPlaceAndEmotionMoonDedup` | 2743 名称枚举解析、2744/2746/2580 顺序与 2582 重复交互防重 | `go test ./internal/game -run TestMoonSpotPlaceAndEmotionMoonDedup -count=1` |
| `TestActionStudyAndWeather` | 2209 解锁后 2212 带 `actionId=2007`，`SetWeather(1)` 后 1918 为 `WeatherType_RAINY` | `go test ./internal/game -run TestActionStudyAndWeather -count=1` |
| `TestBroadcastSceneActionSkipsActor` | 1208 不发给动作发起者本人，他人侧收到一条 | `go test ./internal/game -run TestBroadcastSceneActionSkipsActor -count=1` |
| `TestBuildSceneDataSnapshotFields` | 1016 的 23 个字段齐全，`tod_time < 86400` 且 `EncodeJSON(1016)` 成功 | `go test ./internal/game -run TestBuildSceneDataSnapshotFields -count=1` |
| `TestSceneDataGatherLimitsFollowConfig` | 采集类型 1/2/3 的 `gatherLimitNum` 为 50/15/15，幸运配额为 50/10/10 | `go test ./internal/game -run TestSceneDataGatherLimitsFollowConfig -count=1` |
| `TestCollectingAndRewardProtobufRoundTrip` | 1742/1744 与 1016.collections 共用 `type`/`itemMap`/`level`/`exp` 结构且 `exp=0` | `go test ./internal/game -run TestCollectingAndRewardProtobufRoundTrip -count=1` |
| `TestSceneGardenDataForOwnerChannel` | 主人频道 1016 `gardenName`、`likesNum` 与家具 `rotation` 字段 | `go test ./internal/game -run TestSceneGardenDataForOwnerChannel -count=1` |
| `TestSceneDataNoticeVehicleSeatInfoRoundTrip` | `seatInfo` 编码前为 `map[string]uint32`，1016 经真实 descriptor 往返后 `seatInfo["2"]` 仍为 10001 | `go test ./internal/game -run TestSceneDataNoticeVehicleSeatInfoRoundTrip -count=1` |
| `TestSceneDataNoticeGardenDataUsesChannelOwner` | 访问他人家园时 `placedCharacters` 与 `roomDecorList` 取房主而非查看者 | `go test ./internal/game -run TestSceneDataNoticeGardenDataUsesChannelOwner -count=1` |
| `TestSetPlayingMusicNoteIgnoresOfflineSession` | 离线会话写演奏音符不产生 live 缓存条目 | `go test ./internal/game -run TestSetPlayingMusicNoteIgnoresOfflineSession -count=1` |
| `TestSceneGardenDataSplitsFurnitureByPlacer` | 1016 的 f1 只含房主家具、f6 覆盖全部实例、f7 只含访客家具 | `go test ./internal/game -run TestSceneGardenDataSplitsFurnitureByPlacer -count=1` |
| `TestSceneInterActionKeepingStatusReplay` | 1919 持久姿态进入 1016.status 并以 1922 单播给晚入场玩家，清理条件生效 | `go test ./internal/game -run TestSceneInterActionKeepingStatusReplay -count=1` |
| `TestSceneKeptActionStatusClearedOnLeaveAndJoin` | 离场与切频道清掉持久姿态缓存 | `go test ./internal/game -run TestSceneKeptActionStatusClearedOnLeaveAndJoin -count=1` |
| `TestSceneFurnitureNoticesExcludeOperator` | 1681 的 2614 与 1683 的 1698 只发给同频道其他玩家 | `go test ./internal/game -run TestSceneFurnitureNoticesExcludeOperator -count=1` |
| `TestChangeMusicalItemFurnitureResolvesChannelGarden` | 房主、访客与公共频道玩家都能把频道内家具实例解析为乐器物品号 | `go test ./internal/game -run TestChangeMusicalItemFurnitureResolvesChannelGarden -count=1` |
| `TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote` | 演奏他人频道乐器后音符随 1208 广播给同频道玩家 | `go test ./internal/game -run TestPlayMusicNoteAfterPlacedInstrumentBroadcastsNote -count=1` |
| `TestChangeMusicalItemSelfSourceKeepsInstanceAsItem` | 手持来源下实例号仍作为乐器物品号处理 | `go test ./internal/game -run TestChangeMusicalItemSelfSourceKeepsInstanceAsItem -count=1` |
| `TestSceneDataNoticeSeedsAllInteractables` | 1003 与 1 场景的 1016 全量下发 2/8 个区域、至少 40 个收集物、2/134 个宝箱，且可编码往返 | `go test ./internal/game -run TestSceneDataNoticeSeedsAllInteractables -count=1` |
| `TestSceneDataNoticeAreaArchiveOverridesMemorialSeed` | 纪念服种子不写盘、显式区域存档优先、非纪念服不伪造解锁、已开宝箱状态合并 | `go test ./internal/game -run TestSceneDataNoticeAreaArchiveOverridesMemorialSeed -count=1` |
| `TestIssue8OpenedBoxStateRoundTripAndSceneIsolation` | 1745 开箱后 1016 回显 Open、已开箱带 `nextRefreshTime` 且不带 `rewards`、重复开箱回 `REPEAT_GET_REWARD`、相同索引跨场景不串状态 | `go test ./internal/game -run TestIssue8OpenedBoxStateRoundTripAndSceneIsolation -count=1` |
| `TestIssue8LegacyTreasureRewardsIgnored` | 旧 `TreasureRewards[boxID]` 不再让宝箱回显 Open，场景快照只认场景账本 | `go test ./internal/game -run TestIssue8LegacyTreasureRewardsIgnored -count=1` |
| `TestBuildWorldAreaSnapshotFiltersAreasByScene` | 配置外存档区域只在归属场景下发，场景 3 的 3001 不泄露到场景 2，无归属配置的区域被丢弃 | `go test ./internal/game -run TestBuildWorldAreaSnapshotFiltersAreasByScene -count=1` |
| `TestBuildWorldCombatSnapshotFiltersProgressByScene` | 场景 1001 的谜题与场景 4/5 的旗标只在本场景 1016 出现，场景 1 不含它们，挑战只留在场景 1，过滤不删存档 | `go test ./internal/game -run TestBuildWorldCombatSnapshotFiltersProgressByScene -count=1` |
| `TestR4ExploreInitNotStartedUsesZeroStartTime` | 1820 未开始派遣 `startTime=0` 且不含 `finishTime` | `go test ./internal/game -run TestR4ExploreInitNotStartedUsesZeroStartTime -count=1` |
| `TestR4ExploreStartUsesMillisAndConfiguredDuration` | 1822 `startTime` 为 Unix 毫秒，`FinishTime` 按 `NeedTime` 配置 1800 秒 | `go test ./internal/game -run TestR4ExploreStartUsesMillisAndConfiguredDuration -count=1` |
| `TestR4ExploreRewardAfterConfiguredDuration` | 超过配置时长且 `FinishTime` 为零时 1826 仍发奖 | `go test ./internal/game -run TestR4ExploreRewardAfterConfiguredDuration -count=1` |
| `TestR4ExploreRewardBeforeConfiguredDuration` | 未到时长时 1826 回 `StatusCode_EXPLORE_NOT_FINISH` 且不发奖 | `go test ./internal/game -run TestR4ExploreRewardBeforeConfiguredDuration -count=1` |
| `TestR4ExploreLegacySecondArchiveMigrates` | 旧存档秒级 `start_time` 提升为毫秒并可领奖 | `go test ./internal/game -run TestR4ExploreLegacySecondArchiveMigrates -count=1` |
| `TestR4ExploreQuickFinishReportsMillis` | 1824 `startTime` 为毫秒且加速后立即可领奖 | `go test ./internal/game -run TestR4ExploreQuickFinishReportsMillis -count=1` |

`world_interact_test.go` 共 29 个顶层测试函数，`r4_explore_test.go` 共 6 个顶层测试函数，合计 35 个

批量验收命令：

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game -run 'TestSitChair\|TestSitVehicle\|TestReleaseChairByID\|TestSitSeatReleasedOnPlayerLeave\|TestCampFire\|TestMoonSpot\|TestActionStudyAndWeather' -count=1` | 座位、篝火、月影点与天气处理器 |
| `go test ./internal/game -run 'TestBuildSceneDataSnapshot\|TestBuildWorldCombatSnapshotFiltersProgressByScene\|TestSceneDataGatherLimits\|TestSceneDataNotice\|TestSceneGardenData\|TestCollectingAndReward' -count=1` | 1016 快照、按场景过滤、种子化与编码往返 |
| `go test ./internal/game -run 'TestR4Explore' -count=1` | 探索进度严格解码回归 |
| `go test ./internal/game -run 'TestSceneDataNoticeSeedsAllInteractables\|TestSceneDataNoticeAreaArchiveOverridesMemorialSeed\|TestSceneDataNoticeVehicleSeatInfoRoundTrip' -count=1 -v` | 1016 全量种子化、区域存档覆盖纪念服种子与载具座位 `seatInfo` 编码往返 |
