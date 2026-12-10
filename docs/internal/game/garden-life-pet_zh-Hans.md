# 家园、生活技能与宠物社交

> 覆盖源码：`internal/game/garden.go`、`internal/game/life_skill.go`、`internal/game/life_pet_social.go`、`internal/game/chat_console.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-10

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 家园布局与方案 | `garden.go:315-887` | 家具摆放、收回、手持登记与归还、清空、方案保存/应用/列表/改名；`GardenState` 以 JSON 存入 `player_kv`（`namespace="garden"`，`k="state_json"`）（`garden.go:20-21`、`garden.go:181-188`） |
| 家园权限与统计 | `garden.go:566-714`、`garden.go:995-1062` | 隐私开关与密码、点赞与点赞记录、角色入驻与坐席、房间装饰；访客临时家具归属由 `PlacerPID` 记录（`garden.go:52`） |
| 生活技能域 1365–1398 | `life_skill.go:1-5`、`life_skill.go:1017-1789` | 六职业的图鉴、总览、制作、成就领奖、升级、技能与钓鱼；`LifePlayerState` 存入 `player_kv`（`namespace="life"`，`k="state_json"`）（`life_skill.go:25-26`、`life_skill.go:174-183`） |
| 生活成就增量 | `life_skill.go:543-647`、`life_skill.go:802-820`、`life_skill.go:975-1013` | 图鉴成就 `BookCounts`、等级成就 `LevelAchieveCounts` 分别维护，`1378` 推成就、`1718` 推任务条件 |
| 宠物 | `life_pet_social.go:270-479` | 捕捉、改名、分解、列表与出战；`LifeSocialState` 存入 `player_kv`（`namespace="life_social"`，`k="state_json"`）（`life_pet_social.go:24-25`、`life_pet_social.go:261-268`） |
| 好友与名片 | `life_pet_social.go:484-695`、`social_music_ext.go:94-280` | 搜索、双向申请、列表、拉黑、删除、亲密度赠礼；好友关系存入 `player_kv`（`namespace="social_ext"`，`k="state_json"`）（`social_music_ext.go:18-20`、`social_music_ext.go:85-92`） |
| 场景社交 | `life_pet_social.go:697-779` | 持久姿态缓存与广播、拍手、掷骰子；姿态通过 `SetKeptActionStatus` / `ClearKeptActionStatus` 进入场景快照（`life_pet_social.go:710-714`） |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责 MsgID 路由与会话生命周期 | 分派在 `engine.go:366-1049` 的 `switch msgID`，连接与拆包在 `internal/netx` |
| 不负责背包道具的底层读写 | 余额读取走 `lifeItemBalance`（`life_skill.go:661-674`），扣除与发放调用 `ConsumeItem` / `GrantItem`（`life_skill.go:749`、`life_skill.go:757`），实现位于 `inventory.go` |
| 不负责静态表加载 | `gamedata.Tables` 由 `SetTables` 注入，本模块只调用 `LoadSheet` 与索引查询（`life_skill.go:221`、`life_pet_social.go:156`） |
| 不负责场景频道成员与同屏快照结构 | `scenes.Peers` 与 `SceneManager` 位于 `scene.go`（`garden.go:197`、`garden.go:459`） |
| 不负责世界交互物的座位与篝火状态 | `WorldInteractManager` 位于 `world_interact.go`；本模块只在离场时被调用清理访客家具（`world_interact.go:768-770`） |
| 不实现乐器演奏、五子棋、委托与能力等级 | 对应处理器位于 `social_music_ext.go` 其余部分、`gomoku.go`、`progression.go` |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/store` | 三份状态经 `GetArchiveKV` / `SetArchiveKV` 读写；玩家主档经 `GetPlayer` / `SavePlayer` 读取 | `garden.go:161`、`life_skill.go:140`、`life_pet_social.go:247`、`social_music_ext.go:59`、`life_pet_social.go:584` |
| `internal/gamedata` | 生活六职业表、`Achieve.Achieve`、`Reward.RewardPool`、`Pet.*` 由 `e.tables` 查询；缺表时各函数按分支回退 | `gamedata/life.go:135-163`、`life_skill.go:1130-1149`、`life_pet_social.go:151-227` |
| `internal/netx` | 所有回包经 `sess.SendJSON(msgID, packetID, payload)` 发出；`packetID` 取请求 `pkt.Head.PacketID`，通知取 `0` | `garden.go:443`、`garden.go:461`、`life_skill.go:813`、`life_pet_social.go:334` |
| `internal/game/progression` | 家具摆放成就经 `advanceAchievements` 走条件类型 `129`，调用方须先释放 `invMu` | `garden.go:478`、`progression.go:1295`、`progression.go:1510-1549` |

## 2. 核心数据结构与持久化

### 2.1 家园状态

`GardenState`（`garden.go:134-150`）为单一 JSON 文档，共 15 个字段

| 字段 | 类型 | json 键 | 行号 | 说明 |
| --- | --- | --- | --- | --- |
| `NextFurnitureID` | `int64` | `next_furniture_id` | 135 | 实例号分配器，`loadGarden` 下限为 `1000`（`garden.go:154`、`garden.go:163-165`） |
| `IsOpen` | `bool` | `is_open` | 136 | 隐私开关，默认 `true`（`garden.go:155`） |
| `Password` | `string` | `password` | 137 | 花园密码 |
| `PasswordExpireTime` | `int64` | `password_expire_time` | 138 | 10 位 Unix 秒，设置密码时取 `time.Now().Unix() + gardenPasswordValidSeconds`（`garden.go:601`） |
| `LikeNums` | `int64` | `like_nums` | 139 | 累计点赞数 |
| `DailyLikeCount` | `int64` | `daily_like_count` | 140 | 今日已点赞次数，按服务器本地日期 `2006-01-02` 重置（`garden.go:624-628`） |
| `DailyLikeDate` | `string` | `daily_like_date` | 141 | 今日日期字符串 |
| `AccessNum` | `int64` | `access_num` | 142 | 访问次数 |
| `Furniture` | `[]GardenFurnitureItem` | `furniture` | 143 | 已摆放家具 |
| `Handing` | `[]GardenFurnitureItem` | `handing` | 144 | 手持家具，存在操作者自己的花园里 |
| `Schemes` | `map[uint32]GardenScheme` | `schemes` | 145 | 布局方案，键为 `scheme_id` |
| `PlacedChars` | `map[uint32]bool` | `placed_chars` | 146 | 入驻角色布尔集合，键为 `character_id` |
| `PlacedCharDetails` | `map[uint32]GardenPlacedCharacter` | `placed_char_details` | 147 | 入驻角色的家具实例与坐席，键为 `character_id` |
| `RoomDecors` | `[]map[string]any` | `room_decors` | 148 | 房间装饰列表 |
| `LikeRecords` | `[]GardenLikeRecord` | `like_records` | 149 | 点赞记录 |

嵌套结构：

| 结构 | 关键字段 | 行号 | 说明 |
| --- | --- | --- | --- |
| `GardenFurnitureItem` | `FurnitureID int64`、`FurnitureItemID uint32`、`LayerNum uint32`、`Pos map[string]any`、`Rot map[string]any`、`HandingOwnerPID uint32`、`PlacerPID uint32` | `garden.go:43-53` | `Rot` 在回包里写成 `rotation`（`garden.go:75`）；`PlacerPID` 零值由 `gardenPlacerPID` 按房主处理（`garden.go:58-63`） |
| `GardenScheme` | `SchemeID uint32`、`Name string`、`Furniture []GardenFurnitureItem` | `garden.go:83-87` | 方案只存房主自己的家具（`garden.go:835-841`） |
| `GardenLikeRecord` | `PlayerID`、`Name`、`Head`、`LikeNum`、`Sign`、`TeamLeaderBadge`、`Time int64` | `garden.go:92-100` | `toProtoMap` 输出六个字段，`Time` 不进 2206（`garden.go:105-114`） |
| `GardenPlacedCharacter` | `CharacterID uint32`、`FurnitureID int64`、`SeatID int32`、`PlacerPID uint32` | `garden.go:122-129` | 外观按 `PlacerPID` 的角色档案读取（`garden.go:953-963`） |

### 2.2 生活状态

`LifePlayerState`（`life_skill.go:54-62`）共 7 张 map；前六张按 `lifeKey(lifeType)` 的字符串键索引六职业

| 字段 | 类型 | json 键 | 行号 | 说明 |
| --- | --- | --- | --- | --- |
| `Skills` | `map[string]map[uint32]uint32` | `skills` | 55 | 职业 → 技能 ID → 技能等级，由 `ensureLifeSkills` 按技能表补全（`life_skill.go:213-241`） |
| `Proficiencies` | `map[string]uint32` | `proficiencies` | 56 | 职业熟练度，配方增益缺省时取 `defaultProficiencyGain = 200`（`life_skill.go:48`、`life_skill.go:766-770`） |
| `Levels` | `map[string]uint32` | `levels` | 57 | 职业等级，零值按 1 处理（`life_skill.go:203-209`） |
| `BookCounts` | `map[string]uint32` | `book_counts` | 58 | 图鉴计数，键为 `lifeType:recipeID`（`life_skill.go:72-74`） |
| `LevelAchieveCounts` | `map[uint32]uint32` | `level_achieve_counts` | 59 | 等级成就进度，键为 `AchieveConditionID`；旧存档缺字段时补空表（`life_skill.go:159-164`） |
| `AchieveProgress` | `map[uint32]uint32` | `achieve_progress` | 60 | 旧成就进度字段，仍随制作写入以兼容既有存档（`life_skill.go:771-775`） |
| `RewardedAchieves` | `map[uint32]bool` | `rewarded_achieves` | 61 | 图鉴成就领奖账本，键为成就 ID |

钓鱼待下发结果为进程内存状态，不持久化

| 结构 | 字段 | 位置 | 说明 |
| --- | --- | --- | --- |
| `fishingPendingResult` | `cancel chan struct{}` | `life_skill.go:1506-1508` | 取消时 `close(cancel)`（`life_skill.go:1605`） |
| `fishingResultPending` | `map[*Engine]map[uint32]*fishingPendingResult`，由 `fishingResultMu` 保护 | `life_skill.go:1515-1518` | 引擎 → 玩家 → 待下发结果 |
| `fishingResultDelayOverride` | `atomic.Int64` | `life_skill.go:1513` | 单测覆盖延迟：`<=0` 存 `-1`（立即），正值按该时长（`life_skill.go:1523-1529`、`life_skill.go:1534-1545`） |

### 2.3 宠物与好友状态

| 结构 | 关键字段 | 位置 | 说明 |
| --- | --- | --- | --- |
| `LifeSocialState` | `LifeLevels map[string]uint32`、`NextPetID uint32`、`ActivePetID uint32`、`Pets []PetState`、`Friends []uint32`、`Blacklist []uint32` | `life_pet_social.go:232-239` | `NextPetID` 下限为 `100`（`life_pet_social.go:244`、`life_pet_social.go:252-254`） |
| `PetState` | `ItemID`、`InstanceID`、`Name`、`Level`、`NatureID`、`SpecialColor`、`IntegrityID`、`Integrity []PetIntegrityState`、`Star`、`CatchSceneID`、`CatchAreaID`、`CatchTime int64`、`Size`、`Weight`、`BadgeID`、`BadgeIDs []uint32`、`PetID` | `life_pet_social.go:78-96` | 与 4540 `PetInstance` 描述符逐项对应；`CatchTime` 取 `time.Now().UnixMilli()`（13 位 Unix 毫秒，`life_pet_social.go:313`） |
| `PetIntegrityState` | `Attr string`、`Value uint32` | `life_pet_social.go:70-73` | `Attr` 为 `PetAttribute_*` 枚举名（`life_pet_social.go:143-146`） |
| `SocialExtState` | `Friends`、`Applies`、`SentApplies`、`Blocked` 四张 `map[uint32]bool`，`Intimacy map[uint32]uint32`，赠礼日与计数 | `social_music_ext.go:35-47` | 双向申请索引由 `Applies` / `SentApplies` 分别维护（`social_music_ext.go:121-124`） |

### 2.4 持久化位置

| 状态 | 存储 | namespace / key | 加载与保存 |
| --- | --- | --- | --- |
| 家园 JSON | `player_kv` | `garden` / `state_json` | `loadGarden`（`garden.go:152-179`）、`saveGarden`（`garden.go:181-188`） |
| 生活技能 JSON | `player_kv` | `life` / `state_json` | `loadLifeState`（`life_skill.go:135-172`）、`saveLifeState` 返回错误（`life_skill.go:174-183`） |
| 宠物 JSON | `player_kv` | `life_social` / `state_json` | `loadLifeSocial`（`life_pet_social.go:241-259`）、`saveLifeSocial`（`life_pet_social.go:261-268`） |
| 好友 JSON | `player_kv` | `social_ext` / `state_json` | `loadSocialExt`（`social_music_ext.go:49-83`）、`saveSocialExt`（`social_music_ext.go:85-92`） |
| 钓鱼待下发 map | 进程内存 | 无持久键 | `fishingResultPending`（`life_skill.go:1515-1518`） |

## 3. 协议与入口清单

本章列出 112 条 opcode：家园 38 条、生活 29 条、宠物社交 45 条（其中宠物 11、好友与传送 26、场景社交 8）。三张表的「方向」列只区分上行与下行

### 3.1 家园

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1681 | PlaceFurnitureReq | 客户端→服务端 | `handlePlaceFurniture`（`garden.go:315`） | `furnitureItemId:uint32`、`pos:message`、`rot:message`、`furnitureId:int64`、`layerNum:uint32` |
| 1683 | TakeOutFurnitureReq | 客户端→服务端 | `handleTakeOutFurniture`（`garden.go:482`） | `furnitureId:int64`；描述符另有 `isPutInPackage:bool`，处理器未读取（`garden.go:485`） |
| 1685 | GetGardenInfoReq | 客户端→服务端 | `handleGetGardenInfo`（`garden.go:566`） | 无字段 |
| 1687 | SwitchGardenStatusReq | 客户端→服务端 | `handleSwitchGardenStatus`（`garden.go:588`） | `isOpen:bool`、`password:string` |
| 1693 | DoLikesReq | 客户端→服务端 | `handleDoLikes`（`garden.go:616`） | 无字段 |
| 2205 | GardenLikeRecordReq | 客户端→服务端 | `handleGardenLikeRecord`（`garden.go:703`） | 无字段 |
| 2507 | HandingFurnitureReq | 客户端→服务端 | `handleHandingFurniture`（`garden.go:716`） | `itemId:uint32` |
| 2509 | TakeOutHandingFurnitureReq | 客户端→服务端 | `handleTakeOutHandingFurniture`（`garden.go:771`） | `furnitureId:int64` |
| 2611 | GardenFurnitureRemoveAllReq | 客户端→服务端 | `handleGardenFurnitureRemoveAll`（`garden.go:807`） | 无字段 |
| 2615 | GardenFurnitureSaveReq | 客户端→服务端 | `handleGardenFurnitureSave`（`garden.go:824`） | `scheme_id:uint32` |
| 2617 | GardenFurnitureApplySchemeReq | 客户端→服务端 | `handleGardenFurnitureApplyScheme`（`garden.go:852`） | `scheme_id:uint32` |
| 2619 | GardenSchemeFurnitureListReq | 客户端→服务端 | `handleGardenSchemeFurnitureList`（`garden.go:889`） | `scheme_id:uint32` |
| 2621 | GardenFurnitureSchemeSetNameReq | 客户端→服务端 | `handleGardenFurnitureSchemeSetName`（`garden.go:907`） | `scheme_id:uint32`、`name:string` |
| 2623 | GardenFurnitureSchemeReq | 客户端→服务端 | `handleGardenFurnitureScheme`（`garden.go:929`） | 无字段 |
| 2625 | GardenPlaceCharacterReq | 客户端→服务端 | `handleGardenPlaceCharacter`（`garden.go:995`） | `character_id:uint32`、`furniture_id:int64`、`seat_id:int32`、`is_remove:bool` |
| 2747 | SetRoomDecorReq | 客户端→服务端 | `handleSetRoomDecor`（`garden.go:1039`） | `decor_list:message[]` |
| 1682 | PlaceFurnitureRsp | 服务端→客户端 | `handlePlaceFurniture`（`garden.go:443`） | `status`、`furnitureDetailsInfo:message`；`furnitureId` 为十进制字符串（`garden.go:67`） |
| 1684 | TakeOutFurnitureRsp | 服务端→客户端 | `handleTakeOutFurniture`（`garden.go:543`） | `status`、`furnitureId:int64`（十进制字符串，`garden.go:508`） |
| 1686 | GetGardenInfoRsp | 服务端→客户端 | `handleGetGardenInfo`（`garden.go:574`） | `status`、`gardenInfo:message`；`likesNum` / `accessNum` / `password_expire_time` 为十进制字符串（`garden.go:577-583`） |
| 1688 | SwitchGardenStatusRsp | 服务端→客户端 | `handleSwitchGardenStatus`（`garden.go:608`） | `status`、`isOpen:bool`、`password:string`、`password_expire_time:int64`（10 位 Unix 秒，JSON 中为字符串） |
| 1694 | DoLikesRsp | 服务端→客户端 | `handleDoLikes`（`garden.go:660`） | `status`、`leftLikeNums:uint32`、`likeNums:int64`（JSON 中为字符串） |
| 1696 | SceneGardenFurnitureUpdateNotice | 服务端→客户端 | `handlePlaceFurniture`（`garden.go:461-464`） | `status`、`furniture_info:message` |
| 1698 | SceneGardenFurnitureRemoveNotice | 服务端→客户端 | `handleTakeOutFurniture`（`garden.go:558-560`）、`cleanupVisitorFurnitureOnLeave`（`garden.go:1113`） | `status`、`furniture_id:int64`（十进制字符串）、`item_id:uint32` |
| 2206 | GardenLikeRecordRsp | 服务端→客户端 | `handleGardenLikeRecord`（`garden.go:710`） | `status`、`record:message[]`；`toProtoMap` 不含 `time`（`garden.go:105-114`） |
| 2312 | FurnitureItemChangeNotice | 服务端→客户端 | `pushFurnitureItemPlacedDelta`（`garden.go:227`） | `status`、`furnitureItemInfo:{itemId:uint32, num:int64}`；`num` 为客户端减法差量 |
| 2508 | HandingFurnitureRsp | 服务端→客户端 | `handleHandingFurniture`（`garden.go:765`） | `status`、`furnitureId:int64`（十进制字符串） |
| 2510 | TakeOutHandingFurnitureRsp | 服务端→客户端 | `handleTakeOutHandingFurniture`（`garden.go:801`） | `status`、`furnitureId:int64`（十进制字符串） |
| 2612 | GardenFurnitureRemoveAllRsp | 服务端→客户端 | `handleGardenFurnitureRemoveAll`（`garden.go:815`） | `status` |
| 2614 | GardenFurnitureBatchUpdateNotice | 服务端→客户端 | `handlePlaceFurniture`（`garden.go:468`）、`handleGardenFurnitureApplyScheme`（`garden.go:881`）、`handleGardenFurnitureRemoveAll`（`garden.go:816`） | `status`、`player_id:uint32`、`furniturePointNum:uint32`、`new_furniture_list:message[]` |
| 2616 | GardenFurnitureSaveRsp | 服务端→客户端 | `handleGardenFurnitureSave`（`garden.go:846`） | `status`、`scheme_id:uint32` |
| 2618 | GardenFurnitureApplySchemeRsp | 服务端→客户端 | `handleGardenFurnitureApplyScheme`（`garden.go:877`） | `status`、`scheme_id:uint32` |
| 2620 | GardenSchemeFurnitureListRsp | 服务端→客户端 | `handleGardenSchemeFurnitureList`（`garden.go:900`） | `status`、`scheme_id:uint32`、`furnitureItemId:uint32[]` |
| 2622 | GardenFurnitureSchemeSetNameRsp | 服务端→客户端 | `handleGardenFurnitureSchemeSetName`（`garden.go:922`） | `status`、`scheme_id:uint32`、`name:string` |
| 2624 | GardenFurnitureSchemeRsp | 服务端→客户端 | `handleGardenFurnitureScheme`（`garden.go:936`） | `status`、`schemes:message`；键为 `scheme_id` 十进制字符串、值为 `name`（`garden.go:933-935`） |
| 2626 | GardenPlaceCharacterRsp | 服务端→客户端 | `handleGardenPlaceCharacter`（`garden.go:1023`） | `status`、`character_id:uint32`、`furniture_id:int64`（十进制字符串）、`seat_id:int32`、`is_remove:bool` |
| 2628 | GardenPlaceCharacterNotice | 服务端→客户端 | `handleGardenPlaceCharacter`（`garden.go:1036`） | `status`、`character:message`、`remove_character_id:uint32` |
| 2748 | SetRoomDecorRsp | 服务端→客户端 | `handleSetRoomDecor`（`garden.go:1057`） | `status` |
| 2750 | RoomDecorNotice | 服务端→客户端 | `handleSetRoomDecor`（`garden.go:1058`） | `status`、`decor_list:message[]` |

1006 `PlayerMainDataRsp` 的 `furnitureItemInfo` 由 `engine.go:1371` 填入已摆放数量，`1016 SceneDataNotice` 的 `placed_characters` 由 `buildGardenPlacedCharactersProto`（`garden.go:974-993`）构造

### 3.2 生活

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1365 | GetOneTypeLifePictorialBookCountReq | 客户端→服务端 | `HandlePictorialBookCount`（`life_skill.go:1017`） | `life_type:enum`（`LIFE_TYPE_*` 六值，`life_skill.go:76-93`） |
| 1369 | GetLifeInfoReq | 客户端→服务端 | `HandleGetLifeInfo`（`life_skill.go:1064`） | `life_type:enum` |
| 1379 | CookingFoodReq | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:511` → `HandleLifeCraft`，`life_skill.go:1088`） | `food_id:uint32`、`hasCampFire:bool`（处理器读 `food_id`） |
| 1381 | MakePropReq | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:513` → `HandleLifeCraft`） | `make_id:uint32` |
| 1383 | HandicraftReq | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:515` → `HandleLifeCraft`） | `handicraft_id:uint32` |
| 1385 | SewingReq | 客户端→服务端 | `handleLifeCraftTracked`（`engine.go:517` → `HandleLifeCraft`） | `Sewing_id:uint32` |
| 1387 | GetLifeAchievementRewardReq | 客户端→服务端 | `HandleLifeAchievementReward`（`life_skill.go:1154`） | `achieve_id:uint32`、`life_type:enum` |
| 1389 | LifeLeveUpReq | 客户端→服务端 | `HandleLifeLevelUp`（`life_skill.go:1213`） | `life_type:enum` |
| 1391 | GetLifeAchieveReq | 客户端→服务端 | `HandleGetLifeAchieve`（`life_skill.go:1257`） | `life_type:enum` |
| 1393 | LifeSkillLevelUpReq | 客户端→服务端 | `HandleLifeSkillLevelUp`（`life_skill.go:1273`） | `life_type:enum`、`skill_id:uint32`、`is_force_study:bool` |
| 1395 | GetLifeSkillReq | 客户端→服务端 | `HandleGetLifeSkill`（`life_skill.go:1382`） | `life_type:enum` |
| 1397 | FishingReq | 客户端→服务端 | `HandleFishing`（`life_skill.go:1717`） | `is_cancel:bool`、`fishing_box_id:uint32`、`fishing_rod_id:uint32`（处理器未读取）、`fishing_pond_id:uint32` |
| 1366 | GetOneTypeLifePictorialBookCountRsp | 服务端→客户端 | `HandlePictorialBookCount`（`life_skill.go:1035`） | `status`、`lifeAchieveCountLst:message[]`（`id`、`count`） |
| 1368 | LifeProficiencyNotice | 服务端→客户端 | `pushLifeProficiency`（`life_skill.go:788`） | `status`、`lifeProficiency:message` |
| 1370 | GetLifeInfoRsp | 服务端→客户端 | `HandleGetLifeInfo`（`life_skill.go:1074`） | `status`、`lifeBaseInfo:message`、`lifeSkill:message`、`lifeAchieve:message` |
| 1374 | FishingResultNotice | 服务端→客户端 | `finishFishingResult`（`life_skill.go:1686`） | `status`、`items:message[]`；延迟下发，离线时不发（`life_skill.go:1644-1648`） |
| 1376 | LifeSkillLevelUpNotice | 服务端→客户端 | `HandleLifeSkillLevelUp`（`life_skill.go:1375`） | `status`、`lifeSkills:message[]`、`items:[]` |
| 1378 | LifeAchieveNotice | 服务端→客户端 | `pushLifeAchieves`（`life_skill.go:813`） | `status`、`lifeAchieves:message[]`；仅本次变化条目 |
| 1380 | CookingFoodRsp | 服务端→客户端 | `HandleLifeCraft`（`life_skill.go:1110`） | `status`、`lifeCommonResult:message`（`resultItems[]`、`isSuccess:bool`、`lifeType`、`skillReturnItems[]`、`isLuckyReturn:bool`） |
| 1382 | MakePropRsp | 服务端→客户端 | `HandleLifeCraft`（`life_skill.go:1110`） | 同 1380 字段 |
| 1384 | HandicraftRsp | 服务端→客户端 | `HandleLifeCraft`（`life_skill.go:1110`） | 同 1380 字段 |
| 1386 | SewingRsp | 服务端→客户端 | `HandleLifeCraft`（`life_skill.go:1110`） | 同 1380 字段 |
| 1388 | GetLifeAchievementRewardRsp | 服务端→客户端 | `HandleLifeAchievementReward`（`life_skill.go:1162`） | `status`、`items:message[]`、`rewarded_achieve_ids:uint32[]` |
| 1390 | LifeLeveUpRsp | 服务端→客户端 | `HandleLifeLevelUp`（`life_skill.go:1223-1251`） | `status`、`lifeBaseInfo:message` |
| 1392 | GetLifeAchieveRsp | 服务端→客户端 | `HandleGetLifeAchieve`（`life_skill.go:1262`） | `status`、`lifeAchieve:message` |
| 1394 | LifeSkillLevelUpRsp | 服务端→客户端 | `HandleLifeSkillLevelUp`（`life_skill.go:1285-1371`） | `status`、`lifeSkills:message`、`items:[]`、`is_force_study:bool` |
| 1396 | GetLifeSkillRsp | 服务端→客户端 | `HandleGetLifeSkill`（`life_skill.go:1404`） | `status`、`life_type:enum`、`skillInfo:message[]` |
| 1398 | FishingRsp | 服务端→客户端 | `sendFishingRsp`（`life_skill.go:1707`） | `status`、`isCancel:bool`、`fishingEventResult:message`（`costEndurance:uint32`、`fishingEventList[]`、`costTime:uint32`、`fishInfos[]`） |
| 1718 | QuestNotice | 服务端→客户端 | `pushLifeLevelTaskConditions`（`life_skill.go:992`）、`pushLifeLevelTaskSnapshot`（`life_skill.go:1010`） | `status`、`quests:message[]`；成就面板初始化后也补一次（`life_skill.go:1268`） |

关联条目 `1720 AchieveNotice` 由 `pushAchievementNotice`（`progression.go:1495-1499`）发出，家具摆放成功经 `advanceAchievements` 走该帧（`garden.go:478`、`progression.go:1548`）

### 3.3 宠物、好友与场景社交

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 4531 | PetCaptureReq | 客户端→服务端 | `handlePetCapture`（`life_pet_social.go:270`） | `monster_id:uint32`、`hp:uint32`、`max_hp:uint32`、`catcher_id:uint32`、`catch_area_id:uint32`；处理器读 `monster_id` 与 `catch_area_id` |
| 4533 | PetRenameReq | 客户端→服务端 | `handlePetRename`（`life_pet_social.go:340`） | `pet_instance_id:uint32`、`name:string` |
| 4535 | PetDecomposeReq | 客户端→服务端 | `handlePetDecompose`（`life_pet_social.go:364`） | `pet_instance_ids:uint32[]` |
| 4539 | GetPetReq | 客户端→服务端 | `handleGetPet`（`life_pet_social.go:425`） | `startIndex:uint32`、`endIndex:uint32` |
| 4541 | ChangePetReq | 客户端→服务端 | `handleChangePet`（`life_pet_social.go:464`） | `pet_instance_id:uint32` |
| 4532 | PetCaptureRsp | 服务端→客户端 | `handlePetCapture`（`life_pet_social.go:323`） | `status`、`success:bool`、`items:[]`（空占位） |
| 4534 | PetRenameRsp | 服务端→客户端 | `handlePetRename`（`life_pet_social.go:357`） | `status`、`pet_instance_id:uint32`、`name:string` |
| 4536 | PetDecomposeRsp | 服务端→客户端 | `handlePetDecompose`（`life_pet_social.go:418`） | `status`、`pet_instance_ids:uint32[]`、`items:message[]` |
| 4538 | PetWarehouseLimitNotice | 服务端→客户端 | `pushPetWarehouseLimit`（`life_pet_social.go:333`） | `status`、`warehouse_limit:uint32`（常量 `petWarehouseLimit = 100`，`life_pet_social.go:29`） |
| 4540 | GetPetRsp | 服务端→客户端 | `handleGetPet`（`life_pet_social.go:437`） | `status`、`pets:message[]`、`totalNum:uint32`、`endIndex:uint32` |
| 4542 | ChangePetRsp | 服务端→客户端 | `handleChangePet`（`life_pet_social.go:475`） | `status`、`pet_instance_id:uint32` |
| 1201 | ChangeSceneChannelReq | 客户端→服务端 | `handleChangeSceneChannel`（`engine.go:1774`） | `target_player_label:uint32`；好友/队友跟随分支见 `engine.go:1786-1816` |
| 1202 | ChangeSceneChannelRsp | 服务端→客户端 | `handleChangeSceneChannel`（`engine.go:1794-1813`） | `status`、`scene_id:uint32`、`channel_id:uint32`、`channel_label:uint32`、`target_player_id:uint32`；离线目标回 `StatusCode_CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL` |
| 1727 | FriendSearchReq | 客户端→服务端 | `handleFriendSearch`（`life_pet_social.go:549`） | `searchArgs:string` |
| 1728 | FriendSearchRsp | 服务端→客户端 | `handleFriendSearch`（`life_pet_social.go:554-571`） | `status`、`data:message`（`PlayerBriefInfo`）、`friendStatus:enum`（0/1/2/3，`life_pet_social.go:563-570`） |
| 1729 | FriendAddReq | 客户端→服务端 | `handleFriendAdd`（`social_music_ext.go:94`） | `player_id:uint32` |
| 1730 | FriendAddRsp | 服务端→客户端 | `handleFriendAdd`（`social_music_ext.go:99-127`） | `status`：`StatusCode_FRIEND_ADD_FAIL` / `StatusCode_FRIEND_BLACK` / `StatusCode_FRIEND_EXIST` / `StatusCode_FRIEND_APPLY_EXIST` / `StatusCode_OK` |
| 1731 | FriendDelReq | 客户端→服务端 | `handleFriendDel`（`social_music_ext.go:137`） | `player_id:uint32` |
| 1732 | FriendDelRsp | 服务端→客户端 | `handleFriendDel`（`social_music_ext.go:155`） | `status` |
| 1733 | FriendBlackReq | 客户端→服务端 | `handleFriendBlack`（`social_music_ext.go:158`） | `player_id:uint32`、`isRemove:bool` |
| 1734 | FriendBlackRsp | 服务端→客户端 | `handleFriendBlack`（`social_music_ext.go:180`） | `status` |
| 1735 | FriendHandleReq | 客户端→服务端 | `handleFriendHandle`（`social_music_ext.go:183`） | `player_id:uint32`、`isAgree:bool` |
| 1736 | FriendHandleRsp | 服务端→客户端 | `handleFriendHandle`（`social_music_ext.go:204`） | `status` |
| 1738 | FriendHandleNotice | 服务端→客户端 | `handleFriendAdd`（`social_music_ext.go:129`）、`handleFriendHandle`（`social_music_ext.go:207`） | `status`、`type:enum`（`FriendHandleType_APPLY` / `FriendHandleType_ADD`）、`targetPlayerId:uint32` |
| 1739 | FriendReq | 客户端→服务端 | `handleFriendList`（`life_pet_social.go:612`） | `type:enum`：`FriendListType_APPLY` / `FriendListType_APPLY_MY` / `"4"` / `FriendListType_BLACK`，其余走 `Friends` |
| 1740 | FriendRsp | 服务端→客户端 | `handleFriendList`（`life_pet_social.go:659`） | `status`、`info:message[]`（`info:message` + `friend_intimacy:uint32`） |
| 1781 | SetFriendExtInfoReq | 客户端→服务端 | `handleSetFriendExtInfo`（`social_music_ext.go:216`） | `playerId:uint32`、`data:message` |
| 1782 | SetFriendExtInfoRsp | 服务端→客户端 | `handleSetFriendExtInfo`（`social_music_ext.go:225`） | `status`、`playerId:uint32`、`data:message` |
| 1965 | OtherPlayerInfoReq | 客户端→服务端 | `handleOtherPlayerInfo`（`life_pet_social.go:665`） | `playerId:uint32` |
| 1966 | OtherPlayerInfoRsp | 服务端→客户端 | `handleOtherPlayerInfo`（`life_pet_social.go:686`） | `status`、`otherInfo:message`、`friendStatus:enum`、`alias:string`、`friend_tag:uint32`、`friend_intimacy:uint32`、`friend_background:uint32` |
| 2315 | TransmitSceneReq | 客户端→服务端 | `handleTransmitScene`（`combat_world_ext.go:1352`） | `friend_id:uint32` |
| 2316 | TransmitSceneRsp | 服务端→客户端 | `handleTransmitScene`（`combat_world_ext.go:1358-1369`） | `status`、`scene_id:uint32`、`channel_id:uint32`；目标离线时回 `DefaultHubSceneID` 与 `1` |
| 2511 | SceneTransmitReq | 客户端→服务端 | `handleSceneTransmit`（`combat_world_ext.go:1372`） | `player_id:uint32` |
| 2512 | SceneTransmitRsp | 服务端→客户端 | `handleSceneTransmit`（`combat_world_ext.go:1379-1391`） | `status`、`scene_id:uint32`、`channel_id:uint32`、`channel_label:uint32` |
| 2651 | UseItemFriendIntimacyReq | 客户端→服务端 | `handleUseItemFriendIntimacy`（`social_music_ext.go:244`） | `item_id:uint32`、`friend_id:uint32` |
| 2652 | UseItemFriendIntimacyRsp | 服务端→客户端 | `handleUseItemFriendIntimacy`（`social_music_ext.go:272`） | `status`、`friend_id:uint32`、`intimacy:uint32`（每次 `+10`，`social_music_ext.go:260`） |
| 2658 | IntimacyGiftDayCountNotice | 服务端→客户端 | `handleUseItemFriendIntimacy`（`social_music_ext.go:279`） | `status`、`count:uint32`（当日赠礼次数） |
| 1919 | SceneInterActionPlayStatusReq | 客户端→服务端 | `handleSceneInterActionPlayStatus`（`life_pet_social.go:697`） | `actionStatus:message`、`pushType:enum`（`2` 为 `InterActionPushType_AddKeepingStatus`） |
| 1920 | SceneInterActionPlayStatusRsp | 服务端→客户端 | `handleSceneInterActionPlayStatus`（`life_pet_social.go:700`） | `status` |
| 1922 | SceneInterActionPlayStatusNotice | 服务端→客户端 | `handleSceneInterActionPlayStatus`（`life_pet_social.go:724`） | `status`、`actionStatus:message`、`pushType:enum`、`playerId:uint32` |
| 1999 | ClapReq | 客户端→服务端 | `handleClap`（`life_pet_social.go:746`） | `isCancel:bool`、`position:message`、`forward:message`、`movementId:uint32` |
| 2000 | ClapRsp | 服务端→客户端 | `handleClap`（`life_pet_social.go:750`） | `status`、`movementId:uint32`、`isCancel:bool` |
| 2003 | ThrowDiceReq | 客户端→服务端 | `handleThrowDice`（`life_pet_social.go:757`） | `diceId:uint32`、`position:message`、`pips:uint32` |
| 2004 | ThrowDiceRsp | 服务端→客户端 | `handleThrowDice`（`life_pet_social.go:762`） | `status` |
| 2006 | ThrowDiceNotice | 服务端→客户端 | `handleThrowDice`（`life_pet_social.go:773` / `life_pet_social.go:777`） | `status`、`position:message`、`pips:uint32`、`playerName:string`、`diceId:uint32` |

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `GardenBaseInfo` | `furnitureLimitNum` | 容量上限（`garden.go:23-24`） | `garden.go` 不读取该表，常量在 `garden.go:360` 与 `garden.go:422` 直接生效 |
| `Achieve.Achieve` | `ID` | 摆放成就条件类型 `129`（`progression.go:1295`）与生活等级条件（`life_skill.go:463`、`life_skill.go:614`） | `lifeAchieveLinks` 记录日志并跳过该关联（`life_skill.go:463-467`）；`advanceLifeLevelAchieves` 跳过该条件（`life_skill.go:614-617`）；`advanceAchievements` 不纳入该 ID（`progression.go:1517-1520`） |
| `Cooking.CookFood` | 行 ID | `LifeRecipeDef`，产出 `GetItemID`、材料 `CookFoodItems`、奖励 `CookFoodQuestRewards`（`gamedata/life.go:136`） | `LifeRecipe` 缺行回 `lifeCfgNotFound`，制作 Rsp 带空 `resultItems` 且 `isSuccess=false`（`life_skill.go:725-727`、`life_skill.go:1096-1101`） |
| `Fishing.FishingInfo` | 行 ID | 钓鱼配方 `ItemID` / `NeedTime` / `FishAchieveRewards`，并由 `MinSize` / `MaxSize` 派生鱼长（`gamedata/life.go:137`、`life_skill.go:1413-1439`） | 配方缺行走 `lifeCfgNotFound`；`fishingLength` 在表缺失、行缺失、`MinSize/MaxSize` 字段缺失或区间非法时返回 `1`（`life_skill.go:1414-1437`） |
| `Make.MakeItem` | 行 ID | 制作配方，`MakeItems` / `MakeAchieveRewards`（`gamedata/life.go:138`） | 同 1379 的 `lifeCfgNotFound` 分支 |
| `Handicraft.HandicraftItem` | 行 ID | 工艺配方，`HandicraftItems` / `HandicraftAchieveRewards`（`gamedata/life.go:139`） | 同 1379 的 `lifeCfgNotFound` 分支 |
| `Spin.SpinItem` | 行 ID | 缝纫配方，`SpinItems` / `SpinAchieveRewards`（`gamedata/life.go:140`） | 同 1379 的 `lifeCfgNotFound` 分支 |
| `LifeGather.LifeGatherItem` | 行 ID | 采集配方，`LifeGatherAchieveRewards`（`gamedata/life.go:141`） | 采集走 `pushGatherLifeAchieves`，奖励列表为空时直接返回（`life_skill.go:828-839`） |
| `Cooking.CookLevel`、`Fishing.FishingLevel`、`Make.MakeLevel`、`Handicraft.HandicraftLevel`、`Spin.SpinLevel`、`LifeGather.LifeGather` | 行 ID（`Level`） | `LifeLevelDef`，含 `CompleteLimit` / `Proficiency` / 条件列表（`gamedata/life.go:147-154`） | `LifeLevelDef` 缺行回 `lifeMaxLv`（`life_skill.go:1221-1227`）；`LifeLevelDefsUpTo` 无行时 `advanceLifeLevelAchieves` 无增量、不发 1378/1718（`life_skill.go:607-646`） |
| `Cooking.CookSpell`、`Fishing.FishingSpell`、`Make.MakeSpell`、`Handicraft.HandicraftSpell`、`Spin.SpinSpell`、`LifeGather.LifeGatherSpell` | 技能 ID | `LifeSpellDef`，`ensureLifeSkills` 补齐技能等级（`gamedata/life.go:156-163`、`life_skill.go:213-241`） | 缺表时不写入技能字典，1394 对未登记的 `skill_id` 回 `lifeSkillNotExist`（`life_skill.go:1283-1289`） |
| `Reward.RewardPool` | `rewardID` | 成就奖励池存在性校验与 `PoolRewards` 展开（`life_skill.go:1130-1137`） | 池不存在、无奖励行、数量为 0 或道具未配置时整笔拒绝，1388 回 `lifeCfgNotFound`（`life_skill.go:1126-1149`、`life_skill.go:1181-1184`） |
| `Item.Item` | `ItemID` | 奖励道具存在校验与鱼饵标签判定 `ItemTagForID`（`life_skill.go:1145`、`life_skill.go:1560-1568`） | 奖励道具缺失时整笔拒绝；非 `EBagItemTag_Baitbox` 分类的编号不扣除，只记日志（`life_skill.go:1754-1758`） |
| `Fishing.FishingEvent` | 行 ID | `fishingEventForRound` 取最小合法 ID 与其最小正 `Index`（`life_skill.go:1454-1491`） | 表缺失、无 `FishingEventItems` 列表或无正 `Index` 时返回 `nil`，1398 的 `fishingEventList` 为空（`life_skill.go:1778-1781`） |
| `Pet.Pet` | `MonsterID`（匹配字段），行 ID → `ItemID` | 捕捉时初始化宠物实例与分解奖励 `ReleaseReward`（`life_pet_social.go:151-195`） | 表缺失或 `MonsterID` 无匹配行时 4531 回 `StatusCode_CFG_NOT_FOUND`（`life_pet_social.go:282-290`）；分解时跳过奖励发放（`life_pet_social.go:404-408`） |
| `Pet.Nature` | 子表行 ID，合法区间 `[110, 153]` | 性格模板编号，`loadPetTemplateID` 取最小合法 ID（`life_pet_social.go:308`） | 表缺失或无合法行时回退 `defaultPetNatureID = 110`（`life_pet_social.go:36-38`、`life_pet_social.go:202-227`） |
| `Pet.Completeness` | 子表行 ID，合法区间 `[100000, 100050]` | 资质模板编号（`life_pet_social.go:310`） | 表缺失或无合法行时回退 `defaultPetCompletenessID = 100000`（`life_pet_social.go:39-41`） |
| `Item.bytes` / `Head.bytes` 基础项 | 展示编号 | 名片默认展示值 `defaultDisplayHead = 9005`、`defaultDisplayBadge = 5000`、`defaultDisplayPhoneBackground = 8001`、`defaultDisplayPhoneCase = 7000`、`defaultDisplayAvatarFrame = 7247` | 档案字段为 `0` 时由 `normalizeDisplayFields` 补默认值（`life_pet_social.go:43-49`、`life_pet_social.go:54-65`） |

## 5. 关键调用链与状态机

### 5.1 家具摆放与 2312 差量

1. `handlePlaceFurniture`（`garden.go:315`）先校验 `furnitureItemId != 0`，再经 `gardenOwnerForSession`（`garden.go:289-296`）解析房主，按 `lockGardenPlayers` → `invMu.Lock` 顺序进入临界区（`garden.go:333-336`）
2. `furnitureId == 0` 走旧客户端新建路径，只校验 `gardenFurnitureLimitNum`；非零实例号先在已摆放列表查找，命中则只更新 transform 并保留原 `HandingOwnerPID` 与 `PlacerPID`（`garden.go:354-391`）
3. 未命中时查操作者 `Handing`，校验 `FurnitureItemID`、`HandingOwnerPID` 与容量后从手持移入房主 `Furniture`，置 `placedCountChanged = true`（`garden.go:394-430`）
4. 回 1682 后，同一频道遍历内先写 1696，再给除操作者外的 peer 写 2614（`garden.go:441-470`）
5. 只有 `placedCountChanged` 为真时推 2312 `num=-1` 并调用 `advanceAchievements(..., achieveCondPlacingFurniture0, nil, 1)`（`garden.go:473-479`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant O as GardenState
    participant P as ChannelPeers
    C->>E: 1681 PlaceFurnitureReq
    E->>O: lockGardenPlayers then invMu.LoadGarden
    E->>O: Handing to Furniture, PlacerPID set
    E->>O: saveGarden
    E-->>C: 1682 PlaceFurnitureRsp
    E-->>P: 1696 SceneGardenFurnitureUpdateNotice
    E-->>P: 2614 GardenFurnitureBatchUpdateNotice except operator
    E-->>C: 2312 num=-1, then 1720 AchieveNotice
```

### 5.2 访客家具归属与离场清理

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 摆放时 `item.PlacerPID = pid`，实例号由目标花园的 `NextFurnitureID` 分配 | `garden.go:343-350`、`garden.go:365-367`、`garden.go:750-751` |
| 2 | 移动已摆放家具时保留原 `PlacerPID`，避免访客借同一编号把房主家具算成自己摆放 | `garden.go:388-390` |
| 3 | 1683 收回前用 `gardenPlacerPID(removed, ownerPID) != pid` 拒绝越权；手持记录写 `HandingOwnerPID = ownerPID` | `garden.go:513-520`、`garden.go:527-534` |
| 4 | 方案保存只拷 `gardenPlacerPID(item, pid) == pid` 的家具；应用方案只替换这些家具，其余原样保留 | `garden.go:835-841`、`garden.go:862-868` |
| 5 | 离场由 `WorldInteractManager.ReleasePlayer` 调用 `cleanupVisitorFurnitureOnLeave` | `world_interact.go:764-770`、`garden.go:1073` |
| 6 | 清理解析房主；房主为 `0` 或就是离开者时返回；否则按 `item.PlacerPID == pid` 拆出 `removed` 与 `kept` 并保存 | `garden.go:1077-1099` |
| 7 | 两把锁释放后再按件广播 1698；离开者仍在线时按道具聚合 `perItem` 推 2312 正数差量 | `garden.go:1103-1132` |
| 8 | 留在 `Handing` 的实例不清，2509 可在任意频道放回背包 | `garden.go:1067`、`garden.go:1072`、`garden.go:771-805` |

### 5.3 方案保存、点赞与成就

| 入口 | 状态迁移 | 回包与副作用 |
| --- | --- | --- |
| 2615 `handleGardenFurnitureSave` | `st.Schemes[schemeID].Furniture` ← 房主自己的已摆放家具（`garden.go:829-843`） | 2616 带 `scheme_id`（`garden.go:846-849`） |
| 2617 `handleGardenFurnitureApplyScheme` | `st.Furniture` ← 方案家具 + 访客家具（`garden.go:857-870`） | 2618 + 2614 全量快照（`garden.go:877-886`） |
| 1693 `handleDoLikes` | 先按本地日期重置 `DailyLikeCount`，超 `gardenDailyLikeLimit = 20` 则回 `StatusCode_TIPS_LIKES_NUM_LIMIT`；否则 `DailyLikeCount` 与 `LikeNums` 各 `+1` 并追加 `LikeRecords`（`garden.go:620-657`） | 1694 带 `leftLikeNums` 与 `likeNums`；`Time` 用 10 位 Unix 秒（`garden.go:653`） |
| 2205 `handleGardenLikeRecord` | 只读 `LikeRecords`，经 `toProtoMap` 输出 | 2206 `record`（`garden.go:703-714`） |

### 5.4 钓鱼两阶段

1. `HandleFishing`（`life_skill.go:1717`）在 `is_cancel` 为真时先 `cancelFishingResult(pid)` 再回 1398 且 `isCancel=true`（`life_skill.go:1720-1727`）
2. 新请求在 `lockPlayer` 内先撤销旧结果（`life_skill.go:1728-1734`）；无钓鱼配方回 `lifeCfgNotFound`（`life_skill.go:1737-1741`）
3. 鱼饵只在请求阶段校验并扣 1 件；余额不足整次作废且不登记结果（`life_skill.go:1745-1753`）；非鱼饵编号只记日志（`life_skill.go:1754-1758`）
4. 按 `fishing_pond_id` 选配方（缺省 `recipes[0]`），`costTime` 取 `fishingCostTime(chosen.NeedTime)` 且下限 `fishingMinCostTime = 3`（`life_skill.go:1760-1774`、`life_skill.go:1496`、`life_skill.go:1550-1555`）
5. 1398 只带过程信息：`fishingEventList` 来自 `fishingEventForRound`，`fishInfos` 的长度来自 `fishingLength`（`life_skill.go:1778-1787`）
6. `scheduleFishingResult` 登记 `pending` 并起定时器（`life_skill.go:1612-1638`）；到期后先 `takeFishingPending` 再 `finishFishingResult`，玩家离线则不发放（`life_skill.go:1625-1636`、`life_skill.go:1644-1648`）
7. `finishFishingResult` 发放鱼类后推 1374，再推 1368、1718、1378（`life_skill.go:1652-1691`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant M as fishingResultPending
    participant S as LifePlayerState
    C->>E: 1397 FishingReq
    E->>E: cancelFishingResult, consume bait
    E-->>C: 1398 FishingRsp with costTime
    E->>M: scheduleFishingResult registers pending
    C->>E: 1397 is_cancel true
    E->>M: cancelFishingResult closes cancel
    E-->>C: no 1374 when pending was cancelled
    E->>S: GrantItem and BookCounts increment when timer fires
    E-->>C: 1374 FishingResultNotice, 1368, 1718, 1378
```

### 5.5 生活成就增量与 1718 双通道

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `craftLifeRecipe` 汇总材料、预检全部余额、逐项 `ConsumeItem`，再 `GrantItem` 真实产出 | `life_skill.go:736-759` |
| 2 | `BookCounts` 与 `Proficiencies` 更新；图鉴增量经 `lifeBookAchieveDelta`，等级增量经 `advanceLifeLevelAchieves`，二者合并后 `sortLifeAchieveDeltas` 去重升序 | `life_skill.go:761-785`、`life_skill.go:569-585`、`life_skill.go:594-647` |
| 3 | `HandleLifeCraft` 成功后回 Rsp，推 1368、1718、1378；材料不足的失败尝试也推失败/过程类增量 | `life_skill.go:1109-1119`、`life_skill.go:1096-1107`、`life_skill.go:707-717` |
| 4 | `pushLifeAchieves` 只按 deltas 构造 `lifeAchieve`，空列表不发 1378 | `life_skill.go:802-820` |
| 5 | `pushLifeLevelTaskConditions` 从 deltas 挑出等级任务 ID，按 `questId` / `completeCount` / `conditions[].progress` 构造 Quest 并发 1718 | `life_skill.go:957-995`、`life_skill.go:880-893` |
| 6 | 1369/1391 查询回包后各补一次 1718 全量快照，覆盖登录前累计次数 | `life_skill.go:1083`、`life_skill.go:1268`、`life_skill.go:1002-1013` |

1378 覆盖成就条目，1718 覆盖任务条件集合，两条通道各自面向不同面板（`life_skill.go:975-979`）

### 5.6 宠物创建与 4538

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 4531 校验 `monster_id` 非零，再按 `MonsterID` 从 `Pet.Pet` 读取 `ItemID` / `Rarity` / 属性 / `ReleaseReward` | `life_pet_social.go:273-290`、`life_pet_social.go:151-195` |
| 2 | `NextPetID++` 作为 `InstanceID`，`PetID = monsterID`，`Name = "Pet"`，`Level = 1` | `life_pet_social.go:299-315` |
| 3 | `NatureID` / `IntegrityID` 取 `Pet.Nature` / `Pet.Completeness` 的最小合法模板编号，表缺失时回退默认值 | `life_pet_social.go:308-310`、`life_pet_social.go:202-227` |
| 4 | 保存 `LifeSocialState` 后回 4532（`success=true`，`items` 为空数组） | `life_pet_social.go:319-327` |
| 5 | `pushPetWarehouseLimit` 推 4538，`warehouse_limit = 100`；4539 列表查询结束后也推一次 | `life_pet_social.go:328`、`life_pet_social.go:333-338`、`life_pet_social.go:443` |

### 5.7 好友关系与名片

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1727 搜索：`findStoredPlayer` 先把纯数字当 `playerID` 精确查，未命中再遍历 `ListAccounts` 按昵称或账号名不区分大小写匹配 | `life_pet_social.go:484-515`、`life_pet_social.go:549-575` |
| 2 | 查不到回 `StatusCode_PLAYER_NOT_FOUND` 且不带 `data`；查到时按双方 `Blocked` / `Friends` / `Applies` 算出 `friendStatus` 3/2/1/0 | `life_pet_social.go:553-575` |
| 3 | 1729 申请写入目标 `Applies[pid]` 与本人 `SentApplies[tid]`，目标在线时推 1738 `FriendHandleType_APPLY` | `social_music_ext.go:94-135` |
| 4 | 1735 同意后双方 `Friends` 互写、申请索引删除，并推 1738 `FriendHandleType_ADD` | `social_music_ext.go:183-214` |
| 5 | 1739 列表按 `type` 选来源：`FriendListType_APPLY` 合并 `Applies` 与 `SentApplies`，`APPLY_MY` / `"4"` 取 `SentApplies`，`BLACK` 取 `Blocked`，其余取 `Friends`；ID 升序 | `life_pet_social.go:623-645` |
| 6 | 1965 名片 `isOnline` 取实时会话表，`lastLoginTime` 取档案 `RegisterTime`（10 位 Unix 秒），展示编号为 0 时补默认值 | `life_pet_social.go:583-610`、`life_pet_social.go:665-695` |
| 7 | 1201 跟随目标时，离线回专属频道加入失败码，在线但非队友/非好友回 `BAD_REQ`；同有效 scene+channel 的身边玩家无需好友关系 | `engine.go:1743-1772`、`engine.go:1786-1816` |
| 8 | 2651 赠礼先 `ConsumeItem` 1 件，再 `Intimacy[fid] += 10`，并按本地日期重置当日计数后推 2658 | `social_music_ext.go:244-279` |
| 9 | 1740 好友列表首位固定插入编号 `1000000000` 的虚拟好友，读取不写 `social_ext`；1729 对虚拟好友回成功并补 1738 `ADD`，1731/1733 回 `BAD_REQ` 并附私聊说明，1965 名片固定在线且不建档案 | `chat_console.go:28`、`chat_console.go:72-140`、`life_pet_social.go:617-663` |

## 6. 并发、锁顺序与不变量

### 6.1 锁对象与顺序

| 入口 | 加锁顺序 | 释放顺序 | 位置 |
| --- | --- | --- | --- |
| 1681 摆放 | `lockGardenPlayers(pid, ownerPID)` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers` | `garden.go:333-336`、`garden.go:439`、`garden.go:335` |
| 1683 收回 | `lockGardenPlayers` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers` | `garden.go:492-495`、`garden.go:541`、`garden.go:494` |
| 2507 手持 | `lockGardenPlayers` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers` | `garden.go:732-735`、`garden.go:763`、`garden.go:734` |
| 1693 点赞 | `lockPlayer(pid)` → `invMu.Lock()` | `invMu.Unlock()` → `unlockPlayer` | `garden.go:620-622`、`garden.go:658`、`garden.go:621` |
| 离场清理 | `lockGardenPlayers(pid, ownerPID)` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers`，之后才广播与推送 | `garden.go:1081-1082`、`garden.go:1100-1104` |
| 制作/升级/领奖 | `lockPlayer(pid)`，内部读写 `LifePlayerState` 后才 `saveLifeState` | `defer unlockPlayer(pid)` | `life_skill.go:1090-1091`、`life_skill.go:1156-1157`、`life_skill.go:1215-1216`、`life_skill.go:1275-1276` |
| 钓鱼结果 | `fishingResultMu` 保护 pending map；`finishFishingResult` 在 `lockPlayer` 内改状态 | 锁内 `takeFishingPending` / `cancelFishingResult`；定时器协程先摘登记再发货 | `life_skill.go:1573-1607`、`life_skill.go:1614-1619`、`life_skill.go:1649-1650` |

`lockGardenPlayers` 与 `unlockGardenPlayers` 分别调用 `playerLocks.LockPair` / `UnlockPair`，按分片号固定顺序获取与逆序释放（`garden.go:271-285`）

`advanceAchievements` 要求调用方不持有 `invMu`，函数内部自行加锁；`handlePlaceFurniture` 在 `garden.go:439` 释放 `invMu` 后于 `garden.go:478` 调用（`progression.go:1510-1549`）

### 6.2 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 摆放与手持不减少背包数量 | 背包维持「拥有总数」；2312 只在已摆放数量变化时发送（`garden.go:210-222`） |
| 可选数量不会因重复取出而超出持有量 | 2507 用 `owned - placedByMe - heldByMe <= 0` 拒绝（`garden.go:742-749`） |
| 实例号在单个花园内唯一 | 新建与手持登记都从目标花园的 `NextFurnitureID` 递增（`garden.go:365-367`、`garden.go:750-751`） |
| 手持实例只能在登记的花园摆放 | `HandingOwnerPID` 为零按操作者本人处理，与 `ownerPID` 不一致时回 `StatusCode_BAD_REQ`（`garden.go:411-421`） |
| 访客家具不进入房主方案 | 保存与应用都按 `gardenPlacerPID` 过滤（`garden.go:835-841`、`garden.go:862-868`） |
| 取消与钓鱼发货只有一方生效 | `takeFishingPending` 摘除成功才调 `finishFishingResult`，取消分支 `close(pending.cancel)`（`life_skill.go:1573-1607`、`life_skill.go:1630-1636`） |
| 领奖标记与发货在失败时回退 | 先置 `RewardedAchieves[achieveID] = true` 并保存，`GrantItemsBatch` 失败时回退并再保存（`life_skill.go:1190-1203`） |
| 材料不足时不扣除前序材料 | 先按道具汇总 `needed` 并逐个预检，全部足够后才逐项扣除（`life_skill.go:736-752`） |
| 奖励池任一配置缺失则整笔拒绝 | `lifeAchievementRewards` 对池、奖励行、数量与道具配置逐项校验（`life_skill.go:1126-1149`） |

## 7. 关联测试与验收命令

测试文件使用 `net.Pipe()` 或临时 SQLite 库，协议载荷按内置描述符严格编解码

### 7.1 家园

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestGardenFurnitureRoundTrip`（`garden_test.go:164`） | 1681/1683 往返与状态落盘 | `go test ./internal/game -run TestGardenFurnitureRoundTrip -count=1` |
| `TestGardenInfoCompleteRoundTrip`（`garden_test.go:195`） | 1686 `gardenInfo` 字段齐全 | `go test ./internal/game -run TestGardenInfoCompleteRoundTrip -count=1` |
| `TestGardenStatusSwitchRoundTrip`（`garden_test.go:221`） | 1687 密码与过期时间迁移 | `go test ./internal/game -run TestGardenStatusSwitchRoundTrip -count=1` |
| `TestGardenLikeRecordRoundTrip`（`garden_test.go:241`） | 2206 `record` 字段与 2205 查询 | `go test ./internal/game -run TestGardenLikeRecordRoundTrip -count=1` |
| `TestGardenBatchUpdateRoundTrip`（`garden_test.go:272`） | 2614 批量快照字段 | `go test ./internal/game -run TestGardenBatchUpdateRoundTrip -count=1` |
| `TestGardenPlaceTakeOutValidation`（`garden_test.go:313`） | 1681/1683 非法编号拒绝 | `go test ./internal/game -run TestGardenPlaceTakeOutValidation -count=1` |
| `TestGardenPlaceCharacterNoticeCarriesFullOutfit`（`garden_placed_char_test.go:19`） | 2628 带完整外观 | `go test ./internal/game -run TestGardenPlaceCharacterNoticeCarriesFullOutfit -count=1` |
| `TestGardenPlacedCharacterRemoveClearsRecord`（`garden_placed_char_test.go:95`） | `is_remove` 清空两份 map | `go test ./internal/game -run TestGardenPlacedCharacterRemoveClearsRecord -count=1` |
| `TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat`（`garden_placed_char_test.go:129`） | 1016 快照带外观与坐席 | `go test ./internal/game -run TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat -count=1` |
| `TestGardenVisitorFurnitureRemovedOnLeave`（`garden_visitor_test.go:88`） | 访客离场删记录、广播 1698、推 2312、背包不重复发 | `go test ./internal/game -run TestGardenVisitorFurnitureRemovedOnLeave -count=1` |
| `TestGardenLeaveCleanupSkipsOwnerChannel`（`garden_visitor_test.go:173`） | 房主离开自己频道不清理家具 | `go test ./internal/game -run TestGardenLeaveCleanupSkipsOwnerChannel -count=1` |
| `TestGardenVisitorCannotTakeOutOwnerFurniture`（`garden_visitor_test.go:192`） | 访客收回房主家具被拒 | `go test ./internal/game -run TestGardenVisitorCannotTakeOutOwnerFurniture -count=1` |
| `TestGardenOwnerCannotTakeOutVisitorFurniture`（`garden_visitor_test.go:219`） | 房主收回访客家具被拒 | `go test ./internal/game -run TestGardenOwnerCannotTakeOutVisitorFurniture -count=1` |
| `TestGardenSchemeSaveSkipsVisitorFurniture`（`garden_visitor_test.go:243`） | 2615 不写访客家具 | `go test ./internal/game -run TestGardenSchemeSaveSkipsVisitorFurniture -count=1` |
| `TestGardenSchemeApplyKeepsVisitorFurniture`（`garden_visitor_test.go:275`） | 2617 保留访客家具 | `go test ./internal/game -run TestGardenSchemeApplyKeepsVisitorFurniture -count=1` |
| `TestR4FurnitureHandingPlaceAndTakeBack`（`r4_garden_test.go:141`） | 2507→1681→1683→2509 背包保持拥有总数 | `go test ./internal/game -run TestR4FurnitureHandingPlaceAndTakeBack -count=1` |
| `TestR4FurnitureRejectUnknownAndOutOfStock`（`r4_garden_test.go:221`） | 未知实例与超出持有量被拒 | `go test ./internal/game -run TestR4FurnitureRejectUnknownAndOutOfStock -count=1` |
| `TestR4DailyLikeLimit`（`r4_garden_test.go:245`） | 每日 20 次点赞上限与超限状态码 | `go test ./internal/game -run TestR4DailyLikeLimit -count=1` |
| `TestR4FurnitureGardenInfoFlow`（`r4_garden_test.go:290`） | 1686/1688/1694/2206 全流程 | `go test ./internal/game -run TestR4FurnitureGardenInfoFlow -count=1` |
| `TestR4FurnitureWrongIdKeepsState`（`r4_garden_test.go:391`） | 错 ID 请求不改变状态 | `go test ./internal/game -run TestR4FurnitureWrongIdKeepsState -count=1` |
| `TestR4FurnitureLimitRejectsPlacement`（`r4_garden_test.go:459`） | 容量上限拒绝 `StatusCode_FurnitureNumLimit` | `go test ./internal/game -run TestR4FurnitureLimitRejectsPlacement -count=1` |
| `TestR4FurnitureChangeNotices`（`r4_garden_test.go:512`） | 2312 符号反转与客户端保留计数不变负 | `go test ./internal/game -run TestR4FurnitureChangeNotices -count=1` |
| `TestR4FurnitureHandingMapInSceneData`（`r4_garden_test.go:621`） | 1016 手持家具映射随 2507/1681 变化 | `go test ./internal/game -run TestR4FurnitureHandingMapInSceneData -count=1` |
| `TestR4VisitorFurnitureOwnership`（`r4_garden_test.go:761`） | 访客摆放归属 `PlacerPID` | `go test ./internal/game -run TestR4VisitorFurnitureOwnership -count=1` |
| `TestR4VisitorFurnitureOwnerSnapshot`（`r4_garden_test.go:785`） | 房主 1016 快照含访客家具 | `go test ./internal/game -run TestR4VisitorFurnitureOwnerSnapshot -count=1` |
| `TestR4VisitorFurnitureTakeOut`（`r4_garden_test.go:840`） | 访客收回自己的临时家具 | `go test ./internal/game -run TestR4VisitorFurnitureTakeOut -count=1` |
| `TestR4OwnerChannelPlacementUnchanged`（`r4_garden_test.go:882`） | 房主频道摆放归属不变 | `go test ./internal/game -run TestR4OwnerChannelPlacementUnchanged -count=1` |
| `TestR4PublicChannelGardenFallback`（`r4_garden_test.go:923`） | 公共频道回退到操作者 | `go test ./internal/game -run TestR4PublicChannelGardenFallback -count=1` |
| `TestR4HandingCannotCrossGardens`（`r4_garden_test.go:967`） | 手持家具不能跨花园摆放 | `go test ./internal/game -run TestR4HandingCannotCrossGardens -count=1` |
| `TestR4FurnitureInstanceIDPerGarden`（`r4_garden_test.go:1013`） | 不同花园计数器各自分配实例号 | `go test ./internal/game -run TestR4FurnitureInstanceIDPerGarden -count=1` |
| `TestPlacingFurnitureAdvancesAchievement`（`achievement_progress_test.go:162`） | 摆放推进条件类型 129 成就 | `go test ./internal/game -run TestPlacingFurnitureAdvancesAchievement -count=1` |

### 7.2 生活

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestLifeInfoComplete`（`life_skill_test.go:73`） | 1370 base/skill/achieve 齐全 | `go test ./internal/game -run TestLifeInfoComplete -count=1` |
| `TestLifeCraftAndPictorialBook`（`life_skill_test.go:107`） | 制作产出与图鉴计数 | `go test ./internal/game -run TestLifeCraftAndPictorialBook -count=1` |
| `TestLifeLevelUpAndSkillList`（`life_skill_test.go:177`） | 1389/1395/1396 升级与技能列表 | `go test ./internal/game -run TestLifeLevelUpAndSkillList -count=1` |
| `TestLifeSkillLevelUp`（`life_skill_test.go:231`） | 1393 升级并推 1376 | `go test ./internal/game -run TestLifeSkillLevelUp -count=1` |
| `TestFishingAndAchievements`（`life_skill_test.go:257`） | 钓鱼产出与成就联动 | `go test ./internal/game -run TestFishingAndAchievements -count=1` |
| `TestLifeFishingCancel`（`life_skill_test.go:311`） | `is_cancel` 不再发货 | `go test ./internal/game -run TestLifeFishingCancel -count=1` |
| `TestLifeOnPacketRouting`（`life_skill_test.go:321`） | 1365–1397 路由 | `go test ./internal/game -run TestLifeOnPacketRouting -count=1` |
| `TestLifeCraftMaterialsPrecheck`（`life_skill_test.go:376`） | 材料不足不扣前序材料 | `go test ./internal/game -run TestLifeCraftMaterialsPrecheck -count=1` |
| `TestLifeSkillUpgradeDeductsCurrency`（`life_skill_test.go:428`） | 货币与 `NeedItems` 预检后扣除 | `go test ./internal/game -run TestLifeSkillUpgradeDeductsCurrency -count=1` |
| `TestFishingResponseDescriptorStrict`（`life_skill_test.go:535`） | 1398 字段严格编码零丢弃 | `go test ./internal/game -run TestFishingResponseDescriptorStrict -count=1` |
| `TestFishingEventListFromConfig`（`life_fishing_test.go:19`） | 事件 ID/Index 来自 `Fishing.FishingEvent` | `go test ./internal/game -run TestFishingEventListFromConfig -count=1` |
| `TestR4LifeAchieveCountUsesBookCounts`（`r4_life_test.go:245`） | 1366 以 `BookCounts` 为准 | `go test ./internal/game -run TestR4LifeAchieveCountUsesBookCounts -count=1` |
| `TestR4LifeRewardPoolExpansionAndClaim`（`r4_life_test.go:282`） | `Reward.RewardPool` 展开与领奖 | `go test ./internal/game -run TestR4LifeRewardPoolExpansionAndClaim -count=1` |
| `TestR4LifeAchievementNeedAndReplayRejected`（`r4_life_test.go:317`） | 进度不足与重复领奖被拒 | `go test ./internal/game -run TestR4LifeAchievementNeedAndReplayRejected -count=1` |
| `TestR4LifeMissingConfigRejectsWithoutRewards`（`r4_life_test.go:369`） | 缺配置不发奖励 | `go test ./internal/game -run TestR4LifeMissingConfigRejectsWithoutRewards -count=1` |
| `TestR4LifeAchievementsAreScopedByLifeType`（`r4_life_test.go:407`） | 成就按职业隔离 | `go test ./internal/game -run TestR4LifeAchievementsAreScopedByLifeType -count=1` |
| `TestR4LifeRewardedListIndependentOfAchieveEntries`（`r4_life_test.go:462`） | 领奖列表独立于成就条目 | `go test ./internal/game -run TestR4LifeRewardedListIndependentOfAchieveEntries -count=1` |
| `TestR4LifeLevelTaskQuestNoticeCarriesProgress`（`r4_life_test.go:547`） | 1718 带当前次数 | `go test ./internal/game -run TestR4LifeLevelTaskQuestNoticeCarriesProgress -count=1` |
| `TestR4LifeLevelTaskSnapshotOnInfoQuery`（`r4_life_test.go:602`） | 查询后补 1718 快照 | `go test ./internal/game -run TestR4LifeLevelTaskSnapshotOnInfoQuery -count=1` |
| `TestR4LifeLevelTaskNoNoticeWithoutChange`（`r4_life_test.go:651`） | 无变化不发 1718 | `go test ./internal/game -run TestR4LifeLevelTaskNoNoticeWithoutChange -count=1` |
| `TestR4LifeSewingTaskProgressMatchesPanel`（`r4_life_test.go:668`） | 缝纫任务进度与面板一致 | `go test ./internal/game -run TestR4LifeSewingTaskProgressMatchesPanel -count=1` |
| `TestR4LifeBookAchieveDeltaStopsAtTarget`（`r4_life_test.go:783`） | 达标档位不再进增量 | `go test ./internal/game -run TestR4LifeBookAchieveDeltaStopsAtTarget -count=1` |
| `TestR4LifePushAchievesOnlyChangedEntries`（`r4_life_test.go:808`） | 1378 只推变化条目 | `go test ./internal/game -run TestR4LifePushAchievesOnlyChangedEntries -count=1` |
| `TestR4LifePushAchievesSkipsEmptyDelta`（`r4_life_test.go:840`） | 空增量不发 1378 | `go test ./internal/game -run TestR4LifePushAchievesSkipsEmptyDelta -count=1` |
| `TestR4LifeLevelAchieveCappedAfterLimit`（`r4_life_test.go:855`） | 进度封顶 `CompleteLimit` | `go test ./internal/game -run TestR4LifeLevelAchieveCappedAfterLimit -count=1` |
| `TestR4LifeLevelAchieveCookingProgress`（`r4_life_test.go:891`） | 烹饪等级成就推进 | `go test ./internal/game -run TestR4LifeLevelAchieveCookingProgress -count=1` |
| `TestR4LifeLevelAchieveFishingProgress`（`r4_life_test.go:931`） | 钓鱼等级成就推进 | `go test ./internal/game -run TestR4LifeLevelAchieveFishingProgress -count=1` |
| `TestR4LifeLevelAchieveGatherProgress`（`r4_life_test.go:973`） | 采集产出条件推进 | `go test ./internal/game -run TestR4LifeLevelAchieveGatherProgress -count=1` |
| `TestR4LifeLevelCondTypesCovered`（`r4_life_test.go:1096`） | 等级条件类型分派覆盖 | `go test ./internal/game -run TestR4LifeLevelCondTypesCovered -count=1` |
| `TestR4LifeLevelAchieveSmallCapPushOnce`（`r4_life_test.go:1158`） | 小上限只推一次 | `go test ./internal/game -run TestR4LifeLevelAchieveSmallCapPushOnce -count=1` |
| `TestR4LifeFishingBaitDeducted`（`r4_life_test.go:1247`） | 鱼饵在请求阶段扣 1 件 | `go test ./internal/game -run TestR4LifeFishingBaitDeducted -count=1` |
| `TestR4LifeFishingBaitRejected`（`r4_life_test.go:1281`） | 非鱼饵编号与余额不足处理 | `go test ./internal/game -run TestR4LifeFishingBaitRejected -count=1` |
| `TestR4LifeFishingResultDeferred`（`r4_life_test.go:1307`） | 先 1398 后 1374 | `go test ./internal/game -run TestR4LifeFishingResultDeferred -count=1` |
| `TestR4LifeFishingCancelStopsResult`（`r4_life_test.go:1330`） | 取消后不发 1374 | `go test ./internal/game -run TestR4LifeFishingCancelStopsResult -count=1` |
| `TestR4LifeFishingSecondRequestCancelsFirst`（`r4_life_test.go:1356`） | 再次发起撤销旧结果 | `go test ./internal/game -run TestR4LifeFishingSecondRequestCancelsFirst -count=1` |

### 7.3 宠物与好友

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestFriendRspStrictFields`（`social_pet_test.go:181`） | 1740 `info` / `friend_intimacy` 严格编码 | `go test ./internal/game -run TestFriendRspStrictFields -count=1` |
| `TestOtherPlayerInfoRspStrictFields`（`social_pet_test.go:233`） | 1966 字段严格编码 | `go test ./internal/game -run TestOtherPlayerInfoRspStrictFields -count=1` |
| `TestFriendCardDisplayFields`（`social_pet_test.go:280`） | 1740/1966 展示编号补默认值 | `go test ./internal/game -run TestFriendCardDisplayFields -count=1` |
| `TestGetPetStrictFields`（`social_pet_test.go:347`） | 4540 权威字段齐全，样本按最小 MonsterID 选取 | `go test ./internal/game -run TestGetPetStrictFields -count=1` |
| `TestPetCaptureNatureAndIntegrityIDs`（`social_pet_test.go:458`） | 性格/资质模板编号范围与回退 | `go test ./internal/game -run TestPetCaptureNatureAndIntegrityIDs -count=1` |
| `TestPetDecomposeRemovesRealInstances`（`social_pet_test.go:568`） | 4536 真删实例、重复编号只结算一次 | `go test ./internal/game -run TestPetDecomposeRemovesRealInstances -count=1` |
| `TestFriendApplyBidirectionalIndex`（`social_pet_test.go:615`） | 申请双向索引与同意后清理 | `go test ./internal/game -run TestFriendApplyBidirectionalIndex -count=1` |
| `TestFriendSearchNotFound`（`friend_search_test.go:86`） | 未找到回 `StatusCode_PLAYER_NOT_FOUND` 且无 `data` | `go test ./internal/game -run TestFriendSearchNotFound -count=1` |
| `TestFriendSearchByUID`（`friend_search_test.go:102`） | 纯数字按 ID 搜索 | `go test ./internal/game -run TestFriendSearchByUID -count=1` |
| `TestFriendSearchByNickname`（`friend_search_test.go:129`） | 昵称搜索 | `go test ./internal/game -run TestFriendSearchByNickname -count=1` |
| `TestFriendSearchCaseInsensitiveNickname`（`friend_search_test.go:153`） | 昵称忽略大小写 | `go test ./internal/game -run TestFriendSearchCaseInsensitiveNickname -count=1` |
| `TestFriendOfflineCardUsesPersistedLoginTime`（`friend_offline_teleport_test.go:18`） | 离线名片 `isOnline=false`、`lastLoginTime` 取档案 | `go test ./internal/game -run TestFriendOfflineCardUsesPersistedLoginTime -count=1` |
| `TestFriendOfflineTeleportUsesChannelJoinStatus`（`friend_offline_teleport_test.go:58`） | 离线跟随回专属失败码并回显目标 | `go test ./internal/game -run TestFriendOfflineTeleportUsesChannelJoinStatus -count=1` |
| `TestFriendTeleportRejectsNonFriendWithBadReq`（`friend_offline_teleport_test.go:81`） | 在线非好友回 `StatusCode_BAD_REQ` | `go test ./internal/game -run TestFriendTeleportRejectsNonFriendWithBadReq -count=1` |
| `TestFriendTeleportAllowsNeighborInSameChannel`（`friend_offline_teleport_test.go:102`） | 同频道身边玩家无需好友关系 | `go test ./internal/game -run TestFriendTeleportAllowsNeighborInSameChannel -count=1` |

### 7.4 批量验收

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game -run 'Garden|Furniture|Visitor|Like' -count=1` | 家园相关全部测试 |
| `go test ./internal/game -run 'Life|Fishing|Pictorial' -count=1` | 生活技能相关全部测试 |
| `go test ./internal/game -run 'Pet|Friend' -count=1` | 宠物与好友相关全部测试 |
| `go test ./internal/game -v -count=1` | 该包全部测试 |
