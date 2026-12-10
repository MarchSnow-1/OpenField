# Gardens, Life Skills, and Pet Social Features

> Source files: `internal/game/garden.go`, `internal/game/life_skill.go`, `internal/game/life_pet_social.go`, `internal/game/chat_console.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-10

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Garden layout and schemes | `garden.go:315-887` | Furniture placement, take out, handing registration and return, clearing, and scheme save/apply/list/rename; `GardenState` is stored as JSON in `player_kv` (`namespace="garden"`, `k="state_json"`) (`garden.go:20-21`, `garden.go:181-188`) |
| Garden permissions and statistics | `garden.go:566-714`, `garden.go:995-1062` | Privacy switch and password, likes and like records, character residency and seating, room decor; visitor temporary furniture ownership is recorded by `PlacerPID` (`garden.go:52`) |
| Life skill domain 1365–1398 | `life_skill.go:1-5`, `life_skill.go:1017-1789` | Pictorial books, overviews, crafting, achievement reward claims, leveling, skills, and fishing for the six professions; `LifePlayerState` is stored in `player_kv` (`namespace="life"`, `k="state_json"`) (`life_skill.go:25-26`, `life_skill.go:174-183`) |
| Life achievement deltas | `life_skill.go:543-647`, `life_skill.go:802-820`, `life_skill.go:975-1013` | Pictorial book achievements `BookCounts` and level achievements `LevelAchieveCounts` are maintained separately; `1378` pushes achievements and `1718` pushes quest conditions |
| Pets | `life_pet_social.go:270-479` | Capture, rename, decomposition, listing, and deployment; `LifeSocialState` is stored in `player_kv` (`namespace="life_social"`, `k="state_json"`) (`life_pet_social.go:24-25`, `life_pet_social.go:261-268`) |
| Friends and cards | `life_pet_social.go:484-695`, `social_music_ext.go:94-280` | Search, bidirectional applications, list, blacklisting, deletion, and intimacy gifting; friend relationships are stored in `player_kv` (`namespace="social_ext"`, `k="state_json"`) (`social_music_ext.go:18-20`, `social_music_ext.go:85-92`) |
| Scene social features | `life_pet_social.go:697-779` | Persistent posture caching and broadcasting, clapping, and dice rolling; posture enters the scene snapshot via `SetKeptActionStatus` / `ClearKeptActionStatus` (`life_pet_social.go:710-714`) |

### 1.2 Out of Scope

| Excluded Item | Basis |
| --- | --- |
| MsgID routing and session lifecycle | Dispatch is in the `switch msgID` at `engine.go:366-1049`; connections and unpacking are in `internal/netx` |
| Low-level reading and writing of inventory items | Balance reads go through `lifeItemBalance` (`life_skill.go:661-674`); deduction and granting call `ConsumeItem` / `GrantItem` (`life_skill.go:749`, `life_skill.go:757`); the implementation is in `inventory.go` |
| Static table loading | `gamedata.Tables` is injected by `SetTables`; this module only calls `LoadSheet` and index lookups (`life_skill.go:221`, `life_pet_social.go:156`) |
| Scene channel membership and on-screen snapshot structure | `scenes.Peers` and `SceneManager` are in `scene.go` (`garden.go:197`, `garden.go:459`) |
| Seat and campfire state of world interactables | `WorldInteractManager` is in `world_interact.go`; this module is only called on leave to clean up visitor furniture (`world_interact.go:768-770`) |
| Instrument playing, Gomoku, commissions, and ability levels are not implemented | The corresponding handlers are in the rest of `social_music_ext.go`, `gomoku.go`, and `progression.go` |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/store` | The three states are read and written via `GetArchiveKV` / `SetArchiveKV`; the player main archive is read via `GetPlayer` / `SavePlayer` | `garden.go:161`, `life_skill.go:140`, `life_pet_social.go:247`, `social_music_ext.go:59`, `life_pet_social.go:584` |
| `internal/gamedata` | The six life profession tables, `Achieve.Achieve`, `Reward.RewardPool`, and `Pet.*` are queried via `e.tables`; when a table is missing, each function falls back by branch | `gamedata/life.go:135-163`, `life_skill.go:1130-1149`, `life_pet_social.go:151-227` |
| `internal/netx` | All responses are sent via `sess.SendJSON(msgID, packetID, payload)`; `packetID` takes the request's `pkt.Head.PacketID`, and notifications use `0` | `garden.go:443`, `garden.go:461`, `life_skill.go:813`, `life_pet_social.go:334` |
| `internal/game/progression` | Furniture placement achievements go through `advanceAchievements` with condition type `129`; the caller must release `invMu` first | `garden.go:478`, `progression.go:1295`, `progression.go:1510-1549` |

## 2. Core Data Structures and Persistence

### 2.1 Garden State

`GardenState` (`garden.go:134-150`) is a single JSON document with 15 fields

| Field | Type | JSON Key | Line | Notes |
| --- | --- | --- | --- | --- |
| `NextFurnitureID` | `int64` | `next_furniture_id` | 135 | Instance ID allocator; `loadGarden` has a lower bound of `1000` (`garden.go:154`, `garden.go:163-165`) |
| `IsOpen` | `bool` | `is_open` | 136 | Privacy switch, default `true` (`garden.go:155`) |
| `Password` | `string` | `password` | 137 | Garden password |
| `PasswordExpireTime` | `int64` | `password_expire_time` | 138 | 10-digit Unix seconds; when setting a password, use `time.Now().Unix() + gardenPasswordValidSeconds` (`garden.go:601`) |
| `LikeNums` | `int64` | `like_nums` | 139 | Cumulative like count |
| `DailyLikeCount` | `int64` | `daily_like_count` | 140 | Number of likes today, reset by server local date `2006-01-02` (`garden.go:624-628`) |
| `DailyLikeDate` | `string` | `daily_like_date` | 141 | Today's date string |
| `AccessNum` | `int64` | `access_num` | 142 | Visit count |
| `Furniture` | `[]GardenFurnitureItem` | `furniture` | 143 | Placed furniture |
| `Handing` | `[]GardenFurnitureItem` | `handing` | 144 | Handing furniture, stored in the operator's own garden |
| `Schemes` | `map[uint32]GardenScheme` | `schemes` | 145 | Layout schemes, keyed by `scheme_id` |
| `PlacedChars` | `map[uint32]bool` | `placed_chars` | 146 | Boolean set of resident characters, keyed by `character_id` |
| `PlacedCharDetails` | `map[uint32]GardenPlacedCharacter` | `placed_char_details` | 147 | Furniture instances and seats of resident characters, keyed by `character_id` |
| `RoomDecors` | `[]map[string]any` | `room_decors` | 148 | Room decor list |
| `LikeRecords` | `[]GardenLikeRecord` | `like_records` | 149 | Like records |

Nested structures:

| Structure | Key Fields | Line | Notes |
| --- | --- | --- | --- |
| `GardenFurnitureItem` | `FurnitureID int64`, `FurnitureItemID uint32`, `LayerNum uint32`, `Pos map[string]any`, `Rot map[string]any`, `HandingOwnerPID uint32`, `PlacerPID uint32` | `garden.go:43-53` | `Rot` is written as `rotation` in responses (`garden.go:75`); a zero `PlacerPID` is treated as the garden owner by `gardenPlacerPID` (`garden.go:58-63`) |
| `GardenScheme` | `SchemeID uint32`, `Name string`, `Furniture []GardenFurnitureItem` | `garden.go:83-87` | A scheme stores only the garden owner's own furniture (`garden.go:835-841`) |
| `GardenLikeRecord` | `PlayerID`, `Name`, `Head`, `LikeNum`, `Sign`, `TeamLeaderBadge`, `Time int64` | `garden.go:92-100` | `toProtoMap` outputs six fields; `Time` is not included in 2206 (`garden.go:105-114`) |
| `GardenPlacedCharacter` | `CharacterID uint32`, `FurnitureID int64`, `SeatID int32`, `PlacerPID uint32` | `garden.go:122-129` | The appearance is read from the character profile of `PlacerPID` (`garden.go:953-963`) |

### 2.2 Life State

`LifePlayerState` (`life_skill.go:54-62`) has 7 maps; the first six are keyed by the string key `lifeKey(lifeType)` for the six professions

| Field | Type | JSON Key | Line | Notes |
| --- | --- | --- | --- | --- |
| `Skills` | `map[string]map[uint32]uint32` | `skills` | 55 | Profession → skill ID → skill level, filled in by `ensureLifeSkills` from the skill tables (`life_skill.go:213-241`) |
| `Proficiencies` | `map[string]uint32` | `proficiencies` | 56 | Profession proficiency; when the recipe gain is absent, `defaultProficiencyGain = 200` is used (`life_skill.go:48`, `life_skill.go:766-770`) |
| `Levels` | `map[string]uint32` | `levels` | 57 | Profession level; a zero value is treated as `1` (`life_skill.go:203-209`) |
| `BookCounts` | `map[string]uint32` | `book_counts` | 58 | Pictorial book counts, keyed by `lifeType:recipeID` (`life_skill.go:72-74`) |
| `LevelAchieveCounts` | `map[uint32]uint32` | `level_achieve_counts` | 59 | Level achievement progress, keyed by `AchieveConditionID`; when an old archive lacks the field, an empty map is filled in (`life_skill.go:159-164`) |
| `AchieveProgress` | `map[uint32]uint32` | `achieve_progress` | 60 | Legacy achievement progress field, still written during crafting for compatibility with existing archives (`life_skill.go:771-775`) |
| `RewardedAchieves` | `map[uint32]bool` | `rewarded_achieves` | 61 | Pictorial book achievement reward ledger, keyed by achievement ID |

Pending fishing results are in-process memory state and are not persisted

| Structure | Field | Location | Notes |
| --- | --- | --- | --- |
| `fishingPendingResult` | `cancel chan struct{}` | `life_skill.go:1506-1508` | `close(cancel)` on cancellation (`life_skill.go:1605`) |
| `fishingResultPending` | `map[*Engine]map[uint32]*fishingPendingResult`, protected by `fishingResultMu` | `life_skill.go:1515-1518` | engine → player → pending result |
| `fishingResultDelayOverride` | `atomic.Int64` | `life_skill.go:1513` | Test override for the delay: `<=0` stores `-1` (immediate); a positive value is used as that duration (`life_skill.go:1523-1529`, `life_skill.go:1534-1545`) |

### 2.3 Pet and Friend State

| Structure | Key Fields | Location | Notes |
| --- | --- | --- | --- |
| `LifeSocialState` | `LifeLevels map[string]uint32`, `NextPetID uint32`, `ActivePetID uint32`, `Pets []PetState`, `Friends []uint32`, `Blacklist []uint32` | `life_pet_social.go:232-239` | `NextPetID` has a lower bound of `100` (`life_pet_social.go:244`, `life_pet_social.go:252-254`) |
| `PetState` | `ItemID`, `InstanceID`, `Name`, `Level`, `NatureID`, `SpecialColor`, `IntegrityID`, `Integrity []PetIntegrityState`, `Star`, `CatchSceneID`, `CatchAreaID`, `CatchTime int64`, `Size`, `Weight`, `BadgeID`, `BadgeIDs []uint32`, `PetID` | `life_pet_social.go:78-96` | Corresponds item by item with the 4540 `PetInstance` descriptor; `CatchTime` uses `time.Now().UnixMilli()` (13-digit Unix milliseconds, `life_pet_social.go:313`) |
| `PetIntegrityState` | `Attr string`, `Value uint32` | `life_pet_social.go:70-73` | `Attr` is a `PetAttribute_*` enum name (`life_pet_social.go:143-146`) |
| `SocialExtState` | `Friends`, `Applies`, `SentApplies`, `Blocked` as four `map[uint32]bool`, `Intimacy map[uint32]uint32`, gift day and count | `social_music_ext.go:35-47` | The bidirectional application index is maintained separately by `Applies` / `SentApplies` (`social_music_ext.go:121-124`) |

### 2.4 Persistence Locations

| State | Storage | namespace / key | Load and Save |
| --- | --- | --- | --- |
| Garden JSON | `player_kv` | `garden` / `state_json` | `loadGarden` (`garden.go:152-179`), `saveGarden` (`garden.go:181-188`) |
| Life skill JSON | `player_kv` | `life` / `state_json` | `loadLifeState` (`life_skill.go:135-172`), `saveLifeState` returns an error (`life_skill.go:174-183`) |
| Pet JSON | `player_kv` | `life_social` / `state_json` | `loadLifeSocial` (`life_pet_social.go:241-259`), `saveLifeSocial` (`life_pet_social.go:261-268`) |
| Friend JSON | `player_kv` | `social_ext` / `state_json` | `loadSocialExt` (`social_music_ext.go:49-83`), `saveSocialExt` (`social_music_ext.go:85-92`) |
| Pending fishing map | process memory | no persistent key | `fishingResultPending` (`life_skill.go:1515-1518`) |

## 3. Protocol and Entry Point Inventory

This chapter lists 112 opcodes in total: 38 for gardens, 29 for life skills, and 45 for pet social features (11 pets, 26 friends and teleportation, and 8 scene social). The "Direction" column in the three tables only distinguishes uplink from downlink

### 3.1 Gardens

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1681 | PlaceFurnitureReq | Client → Server | `handlePlaceFurniture` (`garden.go:315`) | `furnitureItemId:uint32`, `pos:message`, `rot:message`, `furnitureId:int64`, `layerNum:uint32` |
| 1683 | TakeOutFurnitureReq | Client → Server | `handleTakeOutFurniture` (`garden.go:482`) | `furnitureId:int64`; the descriptor also has `isPutInPackage:bool`, which the handler does not read (`garden.go:485`) |
| 1685 | GetGardenInfoReq | Client → Server | `handleGetGardenInfo` (`garden.go:566`) | No fields |
| 1687 | SwitchGardenStatusReq | Client → Server | `handleSwitchGardenStatus` (`garden.go:588`) | `isOpen:bool`, `password:string` |
| 1693 | DoLikesReq | Client → Server | `handleDoLikes` (`garden.go:616`) | No fields |
| 2205 | GardenLikeRecordReq | Client → Server | `handleGardenLikeRecord` (`garden.go:703`) | No fields |
| 2507 | HandingFurnitureReq | Client → Server | `handleHandingFurniture` (`garden.go:716`) | `itemId:uint32` |
| 2509 | TakeOutHandingFurnitureReq | Client → Server | `handleTakeOutHandingFurniture` (`garden.go:771`) | `furnitureId:int64` |
| 2611 | GardenFurnitureRemoveAllReq | Client → Server | `handleGardenFurnitureRemoveAll` (`garden.go:807`) | No fields |
| 2615 | GardenFurnitureSaveReq | Client → Server | `handleGardenFurnitureSave` (`garden.go:824`) | `scheme_id:uint32` |
| 2617 | GardenFurnitureApplySchemeReq | Client → Server | `handleGardenFurnitureApplyScheme` (`garden.go:852`) | `scheme_id:uint32` |
| 2619 | GardenSchemeFurnitureListReq | Client → Server | `handleGardenSchemeFurnitureList` (`garden.go:889`) | `scheme_id:uint32` |
| 2621 | GardenFurnitureSchemeSetNameReq | Client → Server | `handleGardenFurnitureSchemeSetName` (`garden.go:907`) | `scheme_id:uint32`, `name:string` |
| 2623 | GardenFurnitureSchemeReq | Client → Server | `handleGardenFurnitureScheme` (`garden.go:929`) | No fields |
| 2625 | GardenPlaceCharacterReq | Client → Server | `handleGardenPlaceCharacter` (`garden.go:995`) | `character_id:uint32`, `furniture_id:int64`, `seat_id:int32`, `is_remove:bool` |
| 2747 | SetRoomDecorReq | Client → Server | `handleSetRoomDecor` (`garden.go:1039`) | `decor_list:message[]` |
| 1682 | PlaceFurnitureRsp | Server → Client | `handlePlaceFurniture` (`garden.go:443`) | `status`, `furnitureDetailsInfo:message`; `furnitureId` is a decimal string (`garden.go:67`) |
| 1684 | TakeOutFurnitureRsp | Server → Client | `handleTakeOutFurniture` (`garden.go:543`) | `status`, `furnitureId:int64` (decimal string, `garden.go:508`) |
| 1686 | GetGardenInfoRsp | Server → Client | `handleGetGardenInfo` (`garden.go:574`) | `status`, `gardenInfo:message`; `likesNum` / `accessNum` / `password_expire_time` are decimal strings (`garden.go:577-583`) |
| 1688 | SwitchGardenStatusRsp | Server → Client | `handleSwitchGardenStatus` (`garden.go:608`) | `status`, `isOpen:bool`, `password:string`, `password_expire_time:int64` (10-digit Unix seconds, a string in JSON) |
| 1694 | DoLikesRsp | Server → Client | `handleDoLikes` (`garden.go:660`) | `status`, `leftLikeNums:uint32`, `likeNums:int64` (a string in JSON) |
| 1696 | SceneGardenFurnitureUpdateNotice | Server → Client | `handlePlaceFurniture` (`garden.go:461-464`) | `status`, `furniture_info:message` |
| 1698 | SceneGardenFurnitureRemoveNotice | Server → Client | `handleTakeOutFurniture` (`garden.go:558-560`), `cleanupVisitorFurnitureOnLeave` (`garden.go:1113`) | `status`, `furniture_id:int64` (decimal string), `item_id:uint32` |
| 2206 | GardenLikeRecordRsp | Server → Client | `handleGardenLikeRecord` (`garden.go:710`) | `status`, `record:message[]`; `toProtoMap` does not include `time` (`garden.go:105-114`) |
| 2312 | FurnitureItemChangeNotice | Server → Client | `pushFurnitureItemPlacedDelta` (`garden.go:227`) | `status`, `furnitureItemInfo:{itemId:uint32, num:int64}`; `num` is the client-side subtraction delta |
| 2508 | HandingFurnitureRsp | Server → Client | `handleHandingFurniture` (`garden.go:765`) | `status`, `furnitureId:int64` (decimal string) |
| 2510 | TakeOutHandingFurnitureRsp | Server → Client | `handleTakeOutHandingFurniture` (`garden.go:801`) | `status`, `furnitureId:int64` (decimal string) |
| 2612 | GardenFurnitureRemoveAllRsp | Server → Client | `handleGardenFurnitureRemoveAll` (`garden.go:815`) | `status` |
| 2614 | GardenFurnitureBatchUpdateNotice | Server → Client | `handlePlaceFurniture` (`garden.go:468`), `handleGardenFurnitureApplyScheme` (`garden.go:881`), `handleGardenFurnitureRemoveAll` (`garden.go:816`) | `status`, `player_id:uint32`, `furniturePointNum:uint32`, `new_furniture_list:message[]` |
| 2616 | GardenFurnitureSaveRsp | Server → Client | `handleGardenFurnitureSave` (`garden.go:846`) | `status`, `scheme_id:uint32` |
| 2618 | GardenFurnitureApplySchemeRsp | Server → Client | `handleGardenFurnitureApplyScheme` (`garden.go:877`) | `status`, `scheme_id:uint32` |
| 2620 | GardenSchemeFurnitureListRsp | Server → Client | `handleGardenSchemeFurnitureList` (`garden.go:900`) | `status`, `scheme_id:uint32`, `furnitureItemId:uint32[]` |
| 2622 | GardenFurnitureSchemeSetNameRsp | Server → Client | `handleGardenFurnitureSchemeSetName` (`garden.go:922`) | `status`, `scheme_id:uint32`, `name:string` |
| 2624 | GardenFurnitureSchemeRsp | Server → Client | `handleGardenFurnitureScheme` (`garden.go:936`) | `status`, `schemes:message`; keys are `scheme_id` as decimal strings and values are `name` (`garden.go:933-935`) |
| 2626 | GardenPlaceCharacterRsp | Server → Client | `handleGardenPlaceCharacter` (`garden.go:1023`) | `status`, `character_id:uint32`, `furniture_id:int64` (decimal string), `seat_id:int32`, `is_remove:bool` |
| 2628 | GardenPlaceCharacterNotice | Server → Client | `handleGardenPlaceCharacter` (`garden.go:1036`) | `status`, `character:message`, `remove_character_id:uint32` |
| 2748 | SetRoomDecorRsp | Server → Client | `handleSetRoomDecor` (`garden.go:1057`) | `status` |
| 2750 | RoomDecorNotice | Server → Client | `handleSetRoomDecor` (`garden.go:1058`) | `status`, `decor_list:message[]` |

The `furnitureItemInfo` of 1006 `PlayerMainDataRsp` is filled with the placed count by `engine.go:1371`; the `placed_characters` of 1016 `SceneDataNotice` is constructed by `buildGardenPlacedCharactersProto` (`garden.go:974-993`)

### 3.2 Life Skills

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1365 | GetOneTypeLifePictorialBookCountReq | Client → Server | `HandlePictorialBookCount` (`life_skill.go:1017`) | `life_type:enum` (six `LIFE_TYPE_*` values, `life_skill.go:76-93`) |
| 1369 | GetLifeInfoReq | Client → Server | `HandleGetLifeInfo` (`life_skill.go:1064`) | `life_type:enum` |
| 1379 | CookingFoodReq | Client → Server | `handleLifeCraftTracked` (`engine.go:511` → `HandleLifeCraft`, `life_skill.go:1088`) | `food_id:uint32`, `hasCampFire:bool` (the handler reads `food_id`) |
| 1381 | MakePropReq | Client → Server | `handleLifeCraftTracked` (`engine.go:513` → `HandleLifeCraft`) | `make_id:uint32` |
| 1383 | HandicraftReq | Client → Server | `handleLifeCraftTracked` (`engine.go:515` → `HandleLifeCraft`) | `handicraft_id:uint32` |
| 1385 | SewingReq | Client → Server | `handleLifeCraftTracked` (`engine.go:517` → `HandleLifeCraft`) | `Sewing_id:uint32` |
| 1387 | GetLifeAchievementRewardReq | Client → Server | `HandleLifeAchievementReward` (`life_skill.go:1154`) | `achieve_id:uint32`, `life_type:enum` |
| 1389 | LifeLeveUpReq | Client → Server | `HandleLifeLevelUp` (`life_skill.go:1213`) | `life_type:enum` |
| 1391 | GetLifeAchieveReq | Client → Server | `HandleGetLifeAchieve` (`life_skill.go:1257`) | `life_type:enum` |
| 1393 | LifeSkillLevelUpReq | Client → Server | `HandleLifeSkillLevelUp` (`life_skill.go:1273`) | `life_type:enum`, `skill_id:uint32`, `is_force_study:bool` |
| 1395 | GetLifeSkillReq | Client → Server | `HandleGetLifeSkill` (`life_skill.go:1382`) | `life_type:enum` |
| 1397 | FishingReq | Client → Server | `HandleFishing` (`life_skill.go:1717`) | `is_cancel:bool`, `fishing_box_id:uint32`, `fishing_rod_id:uint32` (not read by the handler), `fishing_pond_id:uint32` |
| 1366 | GetOneTypeLifePictorialBookCountRsp | Server → Client | `HandlePictorialBookCount` (`life_skill.go:1035`) | `status`, `lifeAchieveCountLst:message[]` (`id`, `count`) |
| 1368 | LifeProficiencyNotice | Server → Client | `pushLifeProficiency` (`life_skill.go:788`) | `status`, `lifeProficiency:message` |
| 1370 | GetLifeInfoRsp | Server → Client | `HandleGetLifeInfo` (`life_skill.go:1074`) | `status`, `lifeBaseInfo:message`, `lifeSkill:message`, `lifeAchieve:message` |
| 1374 | FishingResultNotice | Server → Client | `finishFishingResult` (`life_skill.go:1686`) | `status`, `items:message[]`; sent with a delay and not sent when the player is offline (`life_skill.go:1644-1648`) |
| 1376 | LifeSkillLevelUpNotice | Server → Client | `HandleLifeSkillLevelUp` (`life_skill.go:1375`) | `status`, `lifeSkills:message[]`, `items:[]` |
| 1378 | LifeAchieveNotice | Server → Client | `pushLifeAchieves` (`life_skill.go:813`) | `status`, `lifeAchieves:message[]`; only entries changed in this round |
| 1380 | CookingFoodRsp | Server → Client | `HandleLifeCraft` (`life_skill.go:1110`) | `status`, `lifeCommonResult:message` (`resultItems[]`, `isSuccess:bool`, `lifeType`, `skillReturnItems[]`, `isLuckyReturn:bool`) |
| 1382 | MakePropRsp | Server → Client | `HandleLifeCraft` (`life_skill.go:1110`) | Same fields as 1380 |
| 1384 | HandicraftRsp | Server → Client | `HandleLifeCraft` (`life_skill.go:1110`) | Same fields as 1380 |
| 1386 | SewingRsp | Server → Client | `HandleLifeCraft` (`life_skill.go:1110`) | Same fields as 1380 |
| 1388 | GetLifeAchievementRewardRsp | Server → Client | `HandleLifeAchievementReward` (`life_skill.go:1162`) | `status`, `items:message[]`, `rewarded_achieve_ids:uint32[]` |
| 1390 | LifeLeveUpRsp | Server → Client | `HandleLifeLevelUp` (`life_skill.go:1223-1251`) | `status`, `lifeBaseInfo:message` |
| 1392 | GetLifeAchieveRsp | Server → Client | `HandleGetLifeAchieve` (`life_skill.go:1262`) | `status`, `lifeAchieve:message` |
| 1394 | LifeSkillLevelUpRsp | Server → Client | `HandleLifeSkillLevelUp` (`life_skill.go:1285-1371`) | `status`, `lifeSkills:message`, `items:[]`, `is_force_study:bool` |
| 1396 | GetLifeSkillRsp | Server → Client | `HandleGetLifeSkill` (`life_skill.go:1404`) | `status`, `life_type:enum`, `skillInfo:message[]` |
| 1398 | FishingRsp | Server → Client | `sendFishingRsp` (`life_skill.go:1707`) | `status`, `isCancel:bool`, `fishingEventResult:message` (`costEndurance:uint32`, `fishingEventList[]`, `costTime:uint32`, `fishInfos[]`) |
| 1718 | QuestNotice | Server → Client | `pushLifeLevelTaskConditions` (`life_skill.go:992`), `pushLifeLevelTaskSnapshot` (`life_skill.go:1010`) | `status`, `quests:message[]`; also sent once after the achievement panel is initialized (`life_skill.go:1268`) |

The related entry `1720 AchieveNotice` is emitted by `pushAchievementNotice` (`progression.go:1495-1499`); successful furniture placement goes through this frame via `advanceAchievements` (`garden.go:478`, `progression.go:1548`)

### 3.3 Pets, Friends, and Scene Social Features

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 4531 | PetCaptureReq | Client → Server | `handlePetCapture` (`life_pet_social.go:270`) | `monster_id:uint32`, `hp:uint32`, `max_hp:uint32`, `catcher_id:uint32`, `catch_area_id:uint32`; the handler reads `monster_id` and `catch_area_id` |
| 4533 | PetRenameReq | Client → Server | `handlePetRename` (`life_pet_social.go:340`) | `pet_instance_id:uint32`, `name:string` |
| 4535 | PetDecomposeReq | Client → Server | `handlePetDecompose` (`life_pet_social.go:364`) | `pet_instance_ids:uint32[]` |
| 4539 | GetPetReq | Client → Server | `handleGetPet` (`life_pet_social.go:425`) | `startIndex:uint32`, `endIndex:uint32` |
| 4541 | ChangePetReq | Client → Server | `handleChangePet` (`life_pet_social.go:464`) | `pet_instance_id:uint32` |
| 4532 | PetCaptureRsp | Server → Client | `handlePetCapture` (`life_pet_social.go:323`) | `status`, `success:bool`, `items:[]` (empty placeholder) |
| 4534 | PetRenameRsp | Server → Client | `handlePetRename` (`life_pet_social.go:357`) | `status`, `pet_instance_id:uint32`, `name:string` |
| 4536 | PetDecomposeRsp | Server → Client | `handlePetDecompose` (`life_pet_social.go:418`) | `status`, `pet_instance_ids:uint32[]`, `items:message[]` |
| 4538 | PetWarehouseLimitNotice | Server → Client | `pushPetWarehouseLimit` (`life_pet_social.go:333`) | `status`, `warehouse_limit:uint32` (constant `petWarehouseLimit = 100`, `life_pet_social.go:29`) |
| 4540 | GetPetRsp | Server → Client | `handleGetPet` (`life_pet_social.go:437`) | `status`, `pets:message[]`, `totalNum:uint32`, `endIndex:uint32` |
| 4542 | ChangePetRsp | Server → Client | `handleChangePet` (`life_pet_social.go:475`) | `status`, `pet_instance_id:uint32` |
| 1201 | ChangeSceneChannelReq | Client → Server | `handleChangeSceneChannel` (`engine.go:1774`) | `target_player_label:uint32`; the friend/teammate follow branch is at `engine.go:1786-1816` |
| 1202 | ChangeSceneChannelRsp | Server → Client | `handleChangeSceneChannel` (`engine.go:1794-1813`) | `status`, `scene_id:uint32`, `channel_id:uint32`, `channel_label:uint32`, `target_player_id:uint32`; an offline target returns `StatusCode_CANT_JOIN_PLAYER_CURRENT_SCENE_CHANNEL` |
| 1727 | FriendSearchReq | Client → Server | `handleFriendSearch` (`life_pet_social.go:549`) | `searchArgs:string` |
| 1728 | FriendSearchRsp | Server → Client | `handleFriendSearch` (`life_pet_social.go:554-571`) | `status`, `data:message` (`PlayerBriefInfo`), `friendStatus:enum` (0/1/2/3, `life_pet_social.go:563-570`) |
| 1729 | FriendAddReq | Client → Server | `handleFriendAdd` (`social_music_ext.go:94`) | `player_id:uint32` |
| 1730 | FriendAddRsp | Server → Client | `handleFriendAdd` (`social_music_ext.go:99-127`) | `status`: `StatusCode_FRIEND_ADD_FAIL` / `StatusCode_FRIEND_BLACK` / `StatusCode_FRIEND_EXIST` / `StatusCode_FRIEND_APPLY_EXIST` / `StatusCode_OK` |
| 1731 | FriendDelReq | Client → Server | `handleFriendDel` (`social_music_ext.go:137`) | `player_id:uint32` |
| 1732 | FriendDelRsp | Server → Client | `handleFriendDel` (`social_music_ext.go:155`) | `status` |
| 1733 | FriendBlackReq | Client → Server | `handleFriendBlack` (`social_music_ext.go:158`) | `player_id:uint32`, `isRemove:bool` |
| 1734 | FriendBlackRsp | Server → Client | `handleFriendBlack` (`social_music_ext.go:180`) | `status` |
| 1735 | FriendHandleReq | Client → Server | `handleFriendHandle` (`social_music_ext.go:183`) | `player_id:uint32`, `isAgree:bool` |
| 1736 | FriendHandleRsp | Server → Client | `handleFriendHandle` (`social_music_ext.go:204`) | `status` |
| 1738 | FriendHandleNotice | Server → Client | `handleFriendAdd` (`social_music_ext.go:129`), `handleFriendHandle` (`social_music_ext.go:207`) | `status`, `type:enum` (`FriendHandleType_APPLY` / `FriendHandleType_ADD`), `targetPlayerId:uint32` |
| 1739 | FriendReq | Client → Server | `handleFriendList` (`life_pet_social.go:612`) | `type:enum`: `FriendListType_APPLY` / `FriendListType_APPLY_MY` / `"4"` / `FriendListType_BLACK`; the rest go through `Friends` |
| 1740 | FriendRsp | Server → Client | `handleFriendList` (`life_pet_social.go:659`) | `status`, `info:message[]` (`info:message` + `friend_intimacy:uint32`) |
| 1781 | SetFriendExtInfoReq | Client → Server | `handleSetFriendExtInfo` (`social_music_ext.go:216`) | `playerId:uint32`, `data:message` |
| 1782 | SetFriendExtInfoRsp | Server → Client | `handleSetFriendExtInfo` (`social_music_ext.go:225`) | `status`, `playerId:uint32`, `data:message` |
| 1965 | OtherPlayerInfoReq | Client → Server | `handleOtherPlayerInfo` (`life_pet_social.go:665`) | `playerId:uint32` |
| 1966 | OtherPlayerInfoRsp | Server → Client | `handleOtherPlayerInfo` (`life_pet_social.go:686`) | `status`, `otherInfo:message`, `friendStatus:enum`, `alias:string`, `friend_tag:uint32`, `friend_intimacy:uint32`, `friend_background:uint32` |
| 2315 | TransmitSceneReq | Client → Server | `handleTransmitScene` (`combat_world_ext.go:1352`) | `friend_id:uint32` |
| 2316 | TransmitSceneRsp | Server → Client | `handleTransmitScene` (`combat_world_ext.go:1358-1369`) | `status`, `scene_id:uint32`, `channel_id:uint32`; when the target is offline, return `DefaultHubSceneID` and `1` |
| 2511 | SceneTransmitReq | Client → Server | `handleSceneTransmit` (`combat_world_ext.go:1372`) | `player_id:uint32` |
| 2512 | SceneTransmitRsp | Server → Client | `handleSceneTransmit` (`combat_world_ext.go:1379-1391`) | `status`, `scene_id:uint32`, `channel_id:uint32`, `channel_label:uint32` |
| 2651 | UseItemFriendIntimacyReq | Client → Server | `handleUseItemFriendIntimacy` (`social_music_ext.go:244`) | `item_id:uint32`, `friend_id:uint32` |
| 2652 | UseItemFriendIntimacyRsp | Server → Client | `handleUseItemFriendIntimacy` (`social_music_ext.go:272`) | `status`, `friend_id:uint32`, `intimacy:uint32` (`+10` each time, `social_music_ext.go:260`) |
| 2658 | IntimacyGiftDayCountNotice | Server → Client | `handleUseItemFriendIntimacy` (`social_music_ext.go:279`) | `status`, `count:uint32` (gifts today) |
| 1919 | SceneInterActionPlayStatusReq | Client → Server | `handleSceneInterActionPlayStatus` (`life_pet_social.go:697`) | `actionStatus:message`, `pushType:enum` (`2` is `InterActionPushType_AddKeepingStatus`) |
| 1920 | SceneInterActionPlayStatusRsp | Server → Client | `handleSceneInterActionPlayStatus` (`life_pet_social.go:700`) | `status` |
| 1922 | SceneInterActionPlayStatusNotice | Server → Client | `handleSceneInterActionPlayStatus` (`life_pet_social.go:724`) | `status`, `actionStatus:message`, `pushType:enum`, `playerId:uint32` |
| 1999 | ClapReq | Client → Server | `handleClap` (`life_pet_social.go:746`) | `isCancel:bool`, `position:message`, `forward:message`, `movementId:uint32` |
| 2000 | ClapRsp | Server → Client | `handleClap` (`life_pet_social.go:750`) | `status`, `movementId:uint32`, `isCancel:bool` |
| 2003 | ThrowDiceReq | Client → Server | `handleThrowDice` (`life_pet_social.go:757`) | `diceId:uint32`, `position:message`, `pips:uint32` |
| 2004 | ThrowDiceRsp | Server → Client | `handleThrowDice` (`life_pet_social.go:762`) | `status` |
| 2006 | ThrowDiceNotice | Server → Client | `handleThrowDice` (`life_pet_social.go:773` / `life_pet_social.go:777`) | `status`, `position:message`, `pips:uint32`, `playerName:string`, `diceId:uint32` |

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `GardenBaseInfo` | `furnitureLimitNum` | Capacity limit (`garden.go:23-24`) | `garden.go` does not read this table; the constants take effect directly at `garden.go:360` and `garden.go:422` |
| `Achieve.Achieve` | `ID` | Furniture placement achievement condition type `129` (`progression.go:1295`) and life level conditions (`life_skill.go:463`, `life_skill.go:614`) | `lifeAchieveLinks` logs and skips the link (`life_skill.go:463-467`); `advanceLifeLevelAchieves` skips the condition (`life_skill.go:614-617`); `advanceAchievements` does not include this ID (`progression.go:1517-1520`) |
| `Cooking.CookFood` | row ID | `LifeRecipeDef`, producing `GetItemID`, with materials `CookFoodItems` and rewards `CookFoodQuestRewards` (`gamedata/life.go:136`) | A missing `LifeRecipe` row returns `lifeCfgNotFound`; the crafting Rsp carries empty `resultItems` with `isSuccess=false` (`life_skill.go:725-727`, `life_skill.go:1096-1101`) |
| `Fishing.FishingInfo` | row ID | Fishing recipe `ItemID` / `NeedTime` / `FishAchieveRewards`, with fish length derived from `MinSize` / `MaxSize` (`gamedata/life.go:137`, `life_skill.go:1413-1439`) | A missing recipe row goes through `lifeCfgNotFound`; `fishingLength` returns `1` when the table, the row, the `MinSize/MaxSize` fields are missing, or the range is invalid (`life_skill.go:1414-1437`) |
| `Make.MakeItem` | row ID | Crafting recipe, `MakeItems` / `MakeAchieveRewards` (`gamedata/life.go:138`) | Same `lifeCfgNotFound` branch as 1379 |
| `Handicraft.HandicraftItem` | row ID | Handicraft recipe, `HandicraftItems` / `HandicraftAchieveRewards` (`gamedata/life.go:139`) | Same `lifeCfgNotFound` branch as 1379 |
| `Spin.SpinItem` | row ID | Sewing recipe, `SpinItems` / `SpinAchieveRewards` (`gamedata/life.go:140`) | Same `lifeCfgNotFound` branch as 1379 |
| `LifeGather.LifeGatherItem` | row ID | Gathering recipe, `LifeGatherAchieveRewards` (`gamedata/life.go:141`) | Gathering goes through `pushGatherLifeAchieves` and returns directly when the reward list is empty (`life_skill.go:828-839`) |
| `Cooking.CookLevel`, `Fishing.FishingLevel`, `Make.MakeLevel`, `Handicraft.HandicraftLevel`, `Spin.SpinLevel`, `LifeGather.LifeGather` | row ID (`Level`) | `LifeLevelDef`, including `CompleteLimit` / `Proficiency` / condition list (`gamedata/life.go:147-154`) | A missing `LifeLevelDef` row returns `lifeMaxLv` (`life_skill.go:1221-1227`); when `LifeLevelDefsUpTo` has no rows, `advanceLifeLevelAchieves` produces no delta and does not send 1378/1718 (`life_skill.go:607-646`) |
| `Cooking.CookSpell`, `Fishing.FishingSpell`, `Make.MakeSpell`, `Handicraft.HandicraftSpell`, `Spin.SpinSpell`, `LifeGather.LifeGatherSpell` | skill ID | `LifeSpellDef`; `ensureLifeSkills` fills in skill levels (`gamedata/life.go:156-163`, `life_skill.go:213-241`) | When the table is missing, the skill dictionary is not written; 1394 returns `lifeSkillNotExist` for an unregistered `skill_id` (`life_skill.go:1283-1289`) |
| `Reward.RewardPool` | `rewardID` | Existence check for achievement reward pools and expansion of `PoolRewards` (`life_skill.go:1130-1137`) | The whole grant is rejected if the pool does not exist, has no reward rows, has a quantity of 0, or an item is not configured; 1388 returns `lifeCfgNotFound` (`life_skill.go:1126-1149`, `life_skill.go:1181-1184`) |
| `Item.Item` | `ItemID` | Reward item existence check and bait tag determination via `ItemTagForID` (`life_skill.go:1145`, `life_skill.go:1560-1568`) | The whole grant is rejected when a reward item is missing; IDs not categorized as `EBagItemTag_Baitbox` are not deducted and are only logged (`life_skill.go:1754-1758`) |
| `Fishing.FishingEvent` | row ID | `fishingEventForRound` takes the smallest valid ID and its smallest positive `Index` (`life_skill.go:1454-1491`) | Returns `nil` when the table is missing, there is no `FishingEventItems` list, or there is no positive `Index`; `fishingEventList` in 1398 is empty (`life_skill.go:1778-1781`) |
| `Pet.Pet` | `MonsterID` (match field), row ID → `ItemID` | Initializes pet instances on capture and the decomposition reward `ReleaseReward` (`life_pet_social.go:151-195`) | When the table is missing or no row matches `MonsterID`, 4531 returns `StatusCode_CFG_NOT_FOUND` (`life_pet_social.go:282-290`); reward granting is skipped during decomposition (`life_pet_social.go:404-408`) |
| `Pet.Nature` | subtable row ID, valid range `[110, 153]` | Nature template ID; `loadPetTemplateID` takes the smallest valid ID (`life_pet_social.go:308`) | Falls back to `defaultPetNatureID = 110` when the table is missing or has no valid rows (`life_pet_social.go:36-38`, `life_pet_social.go:202-227`) |
| `Pet.Completeness` | subtable row ID, valid range `[100000, 100050]` | Completeness template ID (`life_pet_social.go:310`) | Falls back to `defaultPetCompletenessID = 100000` when the table is missing or has no valid rows (`life_pet_social.go:39-41`) |
| `Item.bytes` / `Head.bytes` basic items | display ID | Default card display values `defaultDisplayHead = 9005`, `defaultDisplayBadge = 5000`, `defaultDisplayPhoneBackground = 8001`, `defaultDisplayPhoneCase = 7000`, `defaultDisplayAvatarFrame = 7247` | When a profile field is `0`, `normalizeDisplayFields` fills in the default value (`life_pet_social.go:43-49`, `life_pet_social.go:54-65`) |

## 5. Key Call Chains and State Machines

### 5.1 Furniture Placement and the 2312 Delta

1. `handlePlaceFurniture` (`garden.go:315`) first checks `furnitureItemId != 0`, then resolves the garden owner via `gardenOwnerForSession` (`garden.go:289-296`), and enters the critical section in the order `lockGardenPlayers` → `invMu.Lock` (`garden.go:333-336`)
2. `furnitureId == 0` takes the legacy client creation path and only checks `gardenFurnitureLimitNum`; a nonzero instance ID is first looked up in the placed list, and on a hit only the transform is updated while the original `HandingOwnerPID` and `PlacerPID` are preserved (`garden.go:354-391`)
3. When there is no hit, the operator's `Handing` is checked; after validating `FurnitureItemID`, `HandingOwnerPID`, and capacity, the item moves from handing into the owner's `Furniture` and `placedCountChanged = true` is set (`garden.go:394-430`)
4. After responding with 1682, within the same channel traversal, 1696 is written first and then 2614 is written to peers other than the operator (`garden.go:441-470`)
5. Only when `placedCountChanged` is true is 2312 pushed with `num=-1` and `advanceAchievements(..., achieveCondPlacingFurniture0, nil, 1)` called (`garden.go:473-479`)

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

### 5.2 Visitor Furniture Ownership and Leave Cleanup

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | On placement, `item.PlacerPID = pid`; the instance ID is allocated by the target garden's `NextFurnitureID` | `garden.go:343-350`, `garden.go:365-367`, `garden.go:750-751` |
| 2 | When moving placed furniture, the original `PlacerPID` is preserved to prevent a visitor from using the same ID to count the owner's furniture as their own placement | `garden.go:388-390` |
| 3 | Before a 1683 take out, `gardenPlacerPID(removed, ownerPID) != pid` rejects unauthorized requests; the handing record writes `HandingOwnerPID = ownerPID` | `garden.go:513-520`, `garden.go:527-534` |
| 4 | Scheme saving copies only furniture with `gardenPlacerPID(item, pid) == pid`; applying a scheme replaces only that furniture and leaves the rest unchanged | `garden.go:835-841`, `garden.go:862-868` |
| 5 | On leave, `WorldInteractManager.ReleasePlayer` calls `cleanupVisitorFurnitureOnLeave` | `world_interact.go:764-770`, `garden.go:1073` |
| 6 | Cleanup resolves the garden owner; it returns when the owner is `0` or is the departing player; otherwise it splits `removed` and `kept` by `item.PlacerPID == pid` and saves | `garden.go:1077-1099` |
| 7 | After both locks are released, 1698 is broadcast item by item; when the departing player is still online, `perItem` is aggregated by item to push a positive 2312 delta | `garden.go:1103-1132` |
| 8 | Instances left in `Handing` are not cleared; 2509 can put them back into the inventory from any channel | `garden.go:1067`, `garden.go:1072`, `garden.go:771-805` |

### 5.3 Scheme Saving, Likes, and Achievements

| Entry Point | State Transition | Response and Side Effects |
| --- | --- | --- |
| 2615 `handleGardenFurnitureSave` | `st.Schemes[schemeID].Furniture` ← the owner's own placed furniture (`garden.go:829-843`) | 2616 carries `scheme_id` (`garden.go:846-849`) |
| 2617 `handleGardenFurnitureApplyScheme` | `st.Furniture` ← scheme furniture + visitor furniture (`garden.go:857-870`) | 2618 + 2614 full snapshot (`garden.go:877-886`) |
| 1693 `handleDoLikes` | First reset `DailyLikeCount` by local date; if it exceeds `gardenDailyLikeLimit = 20`, return `StatusCode_TIPS_LIKES_NUM_LIMIT`; otherwise increment both `DailyLikeCount` and `LikeNums` by `+1` and append to `LikeRecords` (`garden.go:620-657`) | 1694 carries `leftLikeNums` and `likeNums`; `Time` uses 10-digit Unix seconds (`garden.go:653`) |
| 2205 `handleGardenLikeRecord` | Read `LikeRecords` only and output via `toProtoMap` | 2206 `record` (`garden.go:703-714`) |

### 5.4 Two-Stage Fishing

1. `HandleFishing` (`life_skill.go:1717`), when `is_cancel` is true, first calls `cancelFishingResult(pid)`, then responds with 1398 and `isCancel=true` (`life_skill.go:1720-1727`)
2. A new request first revokes the old result within `lockPlayer` (`life_skill.go:1728-1734`); if there is no fishing recipe, it returns `lifeCfgNotFound` (`life_skill.go:1737-1741`)
3. Bait is checked and one unit is deducted only in the request phase; insufficient balance voids the whole request and no result is registered (`life_skill.go:1745-1753`); non-bait IDs are only logged (`life_skill.go:1754-1758`)
4. Select the recipe by `fishing_pond_id` (default `recipes[0]`); `costTime` is `fishingCostTime(chosen.NeedTime)` with a lower bound of `fishingMinCostTime = 3` (`life_skill.go:1760-1774`, `life_skill.go:1496`, `life_skill.go:1550-1555`)
5. 1398 carries only process information: `fishingEventList` comes from `fishingEventForRound`, and the length of `fishInfos` comes from `fishingLength` (`life_skill.go:1778-1787`)
6. `scheduleFishingResult` registers the pending result and starts a timer (`life_skill.go:1612-1638`); on expiry, `takeFishingPending` runs before `finishFishingResult`, and no grant is made if the player is offline (`life_skill.go:1625-1636`, `life_skill.go:1644-1648`)
7. After `finishFishingResult` grants the fish, it pushes 1374, then 1368, 1718, and 1378 (`life_skill.go:1652-1691`)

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

### 5.5 Life Achievement Deltas and the Dual 1718 Channels

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `craftLifeRecipe` aggregates materials, prechecks all balances, calls `ConsumeItem` item by item, and then calls `GrantItem` for the actual output | `life_skill.go:736-759` |
| 2 | `BookCounts` and `Proficiencies` are updated; pictorial book deltas go through `lifeBookAchieveDelta` and level deltas through `advanceLifeLevelAchieves`; after merging, `sortLifeAchieveDeltas` deduplicates and sorts ascending | `life_skill.go:761-785`, `life_skill.go:569-585`, `life_skill.go:594-647` |
| 3 | After `HandleLifeCraft` succeeds, it returns the Rsp and pushes 1368, 1718, and 1378; failed attempts due to insufficient materials also push failure/progress deltas | `life_skill.go:1109-1119`, `life_skill.go:1096-1107`, `life_skill.go:707-717` |
| 4 | `pushLifeAchieves` builds `lifeAchieve` only from deltas; an empty list does not send 1378 | `life_skill.go:802-820` |
| 5 | `pushLifeLevelTaskConditions` picks level task IDs from deltas, builds Quests by `questId` / `completeCount` / `conditions[].progress`, and sends 1718 | `life_skill.go:957-995`, `life_skill.go:880-893` |
| 6 | After the 1369/1391 query responses, each sends one additional full 1718 snapshot covering cumulative counts before login | `life_skill.go:1083`, `life_skill.go:1268`, `life_skill.go:1002-1013` |

1378 covers achievement entries and 1718 covers the set of quest conditions; the two channels each target a different panel (`life_skill.go:975-979`)

### 5.6 Pet Creation and 4538

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | 4531 checks that `monster_id` is nonzero, then reads `ItemID` / `Rarity` / attributes / `ReleaseReward` from `Pet.Pet` by `MonsterID` | `life_pet_social.go:273-290`, `life_pet_social.go:151-195` |
| 2 | `NextPetID++` is used as `InstanceID`, `PetID = monsterID`, `Name = "Pet"`, and `Level = 1` | `life_pet_social.go:299-315` |
| 3 | `NatureID` / `IntegrityID` take the smallest valid template ID from `Pet.Nature` / `Pet.Completeness`, falling back to default values when a table is missing | `life_pet_social.go:308-310`, `life_pet_social.go:202-227` |
| 4 | After saving `LifeSocialState`, respond with 4532 (`success=true`, `items` as an empty array) | `life_pet_social.go:319-327` |
| 5 | `pushPetWarehouseLimit` pushes 4538 with `warehouse_limit = 100`; one is also pushed after a 4539 list query completes | `life_pet_social.go:328`, `life_pet_social.go:333-338`, `life_pet_social.go:443` |

### 5.7 Friend Relationships and Cards

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | 1727 search: `findStoredPlayer` first treats a purely numeric input as a `playerID` for an exact lookup; on a miss, it traverses `ListAccounts` for a case-insensitive match on nickname or account name | `life_pet_social.go:484-515`, `life_pet_social.go:549-575` |
| 2 | When nothing is found, return `StatusCode_PLAYER_NOT_FOUND` without `data`; when found, compute `friendStatus` 3/2/1/0 from both sides' `Blocked` / `Friends` / `Applies` | `life_pet_social.go:553-575` |
| 3 | 1729 application writes the target's `Applies[pid]` and the sender's `SentApplies[tid]`; when the target is online, push 1738 `FriendHandleType_APPLY` | `social_music_ext.go:94-135` |
| 4 | After 1735 accepts, both sides write each other into `Friends`, application indexes are deleted, and 1738 `FriendHandleType_ADD` is pushed | `social_music_ext.go:183-214` |
| 5 | 1739 list selects the source by `type`: `FriendListType_APPLY` merges `Applies` and `SentApplies`, `APPLY_MY` / `"4"` use `SentApplies`, `BLACK` uses `Blocked`, and the rest use `Friends`; IDs ascending | `life_pet_social.go:623-645` |
| 6 | For the 1965 card, `isOnline` comes from the live session table and `lastLoginTime` from the archive's `RegisterTime` (10-digit Unix seconds); display IDs of `0` are filled with defaults | `life_pet_social.go:583-610`, `life_pet_social.go:665-695` |
| 7 | When 1201 follows a target, an offline target returns the dedicated channel join failure code, and an online but non-teammate/non-friend target returns `BAD_REQ`; nearby players in the same valid scene+channel do not require a friend relationship | `engine.go:1743-1772`, `engine.go:1786-1816` |
| 8 | 2651 gifting first calls `ConsumeItem` for one unit, then `Intimacy[fid] += 10`, and pushes 2658 after resetting the daily count by local date | `social_music_ext.go:244-279` |
| 9 | 1740 always inserts the virtual friend with ID `1000000000` first and writes no `social_ext` on reads; 1729 replies success for the virtual friend plus a 1738 `ADD`, 1731/1733 reply `BAD_REQ` with a private-chat notice, and the 1965 card is always online and creates no profile | `chat_console.go:28`, `chat_console.go:72-140`, `life_pet_social.go:617-663` |

## 6. Concurrency, Lock Order, and Invariants

### 6.1 Lock Objects and Order

| Entry Point | Lock Order | Unlock Order | Location |
| --- | --- | --- | --- |
| 1681 placement | `lockGardenPlayers(pid, ownerPID)` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers` | `garden.go:333-336`, `garden.go:439`, `garden.go:335` |
| 1683 take out | `lockGardenPlayers` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers` | `garden.go:492-495`, `garden.go:541`, `garden.go:494` |
| 2507 handing | `lockGardenPlayers` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers` | `garden.go:732-735`, `garden.go:763`, `garden.go:734` |
| 1693 likes | `lockPlayer(pid)` → `invMu.Lock()` | `invMu.Unlock()` → `unlockPlayer` | `garden.go:620-622`, `garden.go:658`, `garden.go:621` |
| Leave cleanup | `lockGardenPlayers(pid, ownerPID)` → `invMu.Lock()` | `invMu.Unlock()` → `unlockGardenPlayers`; broadcasting and pushing happen after that | `garden.go:1081-1082`, `garden.go:1100-1104` |
| Crafting/leveling/reward claim | `lockPlayer(pid)`; `LifePlayerState` is read and written internally before `saveLifeState` | `defer unlockPlayer(pid)` | `life_skill.go:1090-1091`, `life_skill.go:1156-1157`, `life_skill.go:1215-1216`, `life_skill.go:1275-1276` |
| Fishing result | `fishingResultMu` protects the pending map; `finishFishingResult` changes state within `lockPlayer` | `takeFishingPending` / `cancelFishingResult` under the lock; the timer goroutine removes the registration before granting | `life_skill.go:1573-1607`, `life_skill.go:1614-1619`, `life_skill.go:1649-1650` |

`lockGardenPlayers` and `unlockGardenPlayers` call `playerLocks.LockPair` / `UnlockPair` respectively, acquiring in a fixed order by shard number and releasing in reverse (`garden.go:271-285`)

`advanceAchievements` requires the caller not to hold `invMu` and takes the lock internally; `handlePlaceFurniture` calls it at `garden.go:478` after releasing `invMu` at `garden.go:439` (`progression.go:1510-1549`)

### 6.2 Invariants

| Invariant | Implementation |
| --- | --- |
| Placement and handing leave the inventory count unchanged | The inventory maintains the "owned total"; 2312 is sent only when the placed count changes (`garden.go:210-222`) |
| Repeated take outs do not raise the selectable count above the owned amount | 2507 rejects with `owned - placedByMe - heldByMe <= 0` (`garden.go:742-749`) |
| Instance IDs are unique within a single garden | Creation and handing registration both increment from the target garden's `NextFurnitureID` (`garden.go:365-367`, `garden.go:750-751`) |
| A handing instance can be placed only in its registered garden | A zero `HandingOwnerPID` is treated as the operator themself; a mismatch with `ownerPID` returns `StatusCode_BAD_REQ` (`garden.go:411-421`) |
| Visitor furniture does not enter the owner's schemes | Saving and applying both filter by `gardenPlacerPID` (`garden.go:835-841`, `garden.go:862-868`) |
| Only one of cancellation and fishing grant takes effect | `takeFishingPending` calls `finishFishingResult` only after a successful removal; the cancellation branch closes `pending.cancel` (`life_skill.go:1573-1607`, `life_skill.go:1630-1636`) |
| The reward flag and grant are rolled back on failure | Set `RewardedAchieves[achieveID] = true` and save first; if `GrantItemsBatch` fails, roll back and save again (`life_skill.go:1190-1203`) |
| Prior materials are not deducted when materials are insufficient | Aggregate `needed` by item and precheck each one; deduct item by item only after all are sufficient (`life_skill.go:736-752`) |
| The whole grant is rejected if any reward-pool configuration is missing | `lifeAchievementRewards` checks the pool, reward rows, quantity, and item configuration one by one (`life_skill.go:1126-1149`) |

## 7. Related Tests and Acceptance Commands

Test files use `net.Pipe()` or a temporary SQLite database, and protocol payloads are encoded and decoded strictly according to the built-in descriptors

### 7.1 Gardens

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestGardenFurnitureRoundTrip` (`garden_test.go:164`) | 1681/1683 round trip and state persistence | `go test ./internal/game -run TestGardenFurnitureRoundTrip -count=1` |
| `TestGardenInfoCompleteRoundTrip` (`garden_test.go:195`) | 1686 `gardenInfo` has all fields | `go test ./internal/game -run TestGardenInfoCompleteRoundTrip -count=1` |
| `TestGardenStatusSwitchRoundTrip` (`garden_test.go:221`) | 1687 password and expiration time transition | `go test ./internal/game -run TestGardenStatusSwitchRoundTrip -count=1` |
| `TestGardenLikeRecordRoundTrip` (`garden_test.go:241`) | 2206 `record` fields and the 2205 query | `go test ./internal/game -run TestGardenLikeRecordRoundTrip -count=1` |
| `TestGardenBatchUpdateRoundTrip` (`garden_test.go:272`) | 2614 batch snapshot fields | `go test ./internal/game -run TestGardenBatchUpdateRoundTrip -count=1` |
| `TestGardenPlaceTakeOutValidation` (`garden_test.go:313`) | 1681/1683 rejection of invalid IDs | `go test ./internal/game -run TestGardenPlaceTakeOutValidation -count=1` |
| `TestGardenPlaceCharacterNoticeCarriesFullOutfit` (`garden_placed_char_test.go:19`) | 2628 carries the full appearance | `go test ./internal/game -run TestGardenPlaceCharacterNoticeCarriesFullOutfit -count=1` |
| `TestGardenPlacedCharacterRemoveClearsRecord` (`garden_placed_char_test.go:95`) | `is_remove` clears both maps | `go test ./internal/game -run TestGardenPlacedCharacterRemoveClearsRecord -count=1` |
| `TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat` (`garden_placed_char_test.go:129`) | 1016 snapshot carries the appearance and seat | `go test ./internal/game -run TestGardenPlacedCharacterSnapshotCarriesOutfitAndSeat -count=1` |
| `TestGardenVisitorFurnitureRemovedOnLeave` (`garden_visitor_test.go:88`) | On visitor leave: records deleted, 1698 broadcast, 2312 pushed, inventory not granted twice | `go test ./internal/game -run TestGardenVisitorFurnitureRemovedOnLeave -count=1` |
| `TestGardenLeaveCleanupSkipsOwnerChannel` (`garden_visitor_test.go:173`) | The owner leaving their own channel does not clean up furniture | `go test ./internal/game -run TestGardenLeaveCleanupSkipsOwnerChannel -count=1` |
| `TestGardenVisitorCannotTakeOutOwnerFurniture` (`garden_visitor_test.go:192`) | A visitor taking out the owner's furniture is rejected | `go test ./internal/game -run TestGardenVisitorCannotTakeOutOwnerFurniture -count=1` |
| `TestGardenOwnerCannotTakeOutVisitorFurniture` (`garden_visitor_test.go:219`) | The owner taking out visitor furniture is rejected | `go test ./internal/game -run TestGardenOwnerCannotTakeOutVisitorFurniture -count=1` |
| `TestGardenSchemeSaveSkipsVisitorFurniture` (`garden_visitor_test.go:243`) | 2615 does not write visitor furniture | `go test ./internal/game -run TestGardenSchemeSaveSkipsVisitorFurniture -count=1` |
| `TestGardenSchemeApplyKeepsVisitorFurniture` (`garden_visitor_test.go:275`) | 2617 preserves visitor furniture | `go test ./internal/game -run TestGardenSchemeApplyKeepsVisitorFurniture -count=1` |
| `TestR4FurnitureHandingPlaceAndTakeBack` (`r4_garden_test.go:141`) | 2507→1681→1683→2509 keeps the inventory's owned total | `go test ./internal/game -run TestR4FurnitureHandingPlaceAndTakeBack -count=1` |
| `TestR4FurnitureRejectUnknownAndOutOfStock` (`r4_garden_test.go:221`) | Unknown instances and amounts beyond the owned amount are rejected | `go test ./internal/game -run TestR4FurnitureRejectUnknownAndOutOfStock -count=1` |
| `TestR4DailyLikeLimit` (`r4_garden_test.go:245`) | Daily limit of 20 likes and the over-limit status code | `go test ./internal/game -run TestR4DailyLikeLimit -count=1` |
| `TestR4FurnitureGardenInfoFlow` (`r4_garden_test.go:290`) | 1686/1688/1694/2206 full flow | `go test ./internal/game -run TestR4FurnitureGardenInfoFlow -count=1` |
| `TestR4FurnitureWrongIdKeepsState` (`r4_garden_test.go:391`) | A request with a wrong ID does not change state | `go test ./internal/game -run TestR4FurnitureWrongIdKeepsState -count=1` |
| `TestR4FurnitureLimitRejectsPlacement` (`r4_garden_test.go:459`) | Capacity limit rejects with `StatusCode_FurnitureNumLimit` | `go test ./internal/game -run TestR4FurnitureLimitRejectsPlacement -count=1` |
| `TestR4FurnitureChangeNotices` (`r4_garden_test.go:512`) | 2312 sign inversion and the client's retained count not going negative | `go test ./internal/game -run TestR4FurnitureChangeNotices -count=1` |
| `TestR4FurnitureHandingMapInSceneData` (`r4_garden_test.go:621`) | 1016 handing furniture mapping changes with 2507/1681 | `go test ./internal/game -run TestR4FurnitureHandingMapInSceneData -count=1` |
| `TestR4VisitorFurnitureOwnership` (`r4_garden_test.go:761`) | Visitor placement ownership via `PlacerPID` | `go test ./internal/game -run TestR4VisitorFurnitureOwnership -count=1` |
| `TestR4VisitorFurnitureOwnerSnapshot` (`r4_garden_test.go:785`) | Owner's 1016 snapshot includes visitor furniture | `go test ./internal/game -run TestR4VisitorFurnitureOwnerSnapshot -count=1` |
| `TestR4VisitorFurnitureTakeOut` (`r4_garden_test.go:840`) | A visitor takes out their own temporary furniture | `go test ./internal/game -run TestR4VisitorFurnitureTakeOut -count=1` |
| `TestR4OwnerChannelPlacementUnchanged` (`r4_garden_test.go:882`) | Placement ownership in the owner's channel is unchanged | `go test ./internal/game -run TestR4OwnerChannelPlacementUnchanged -count=1` |
| `TestR4PublicChannelGardenFallback` (`r4_garden_test.go:923`) | Public channel falls back to the operator | `go test ./internal/game -run TestR4PublicChannelGardenFallback -count=1` |
| `TestR4HandingCannotCrossGardens` (`r4_garden_test.go:967`) | Handing furniture is rejected in a garden other than its registered one | `go test ./internal/game -run TestR4HandingCannotCrossGardens -count=1` |
| `TestR4FurnitureInstanceIDPerGarden` (`r4_garden_test.go:1013`) | Different gardens allocate instance IDs from their own counters | `go test ./internal/game -run TestR4FurnitureInstanceIDPerGarden -count=1` |
| `TestPlacingFurnitureAdvancesAchievement` (`achievement_progress_test.go:162`) | Placement advances condition type 129 achievements | `go test ./internal/game -run TestPlacingFurnitureAdvancesAchievement -count=1` |

### 7.2 Life Skills

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestLifeInfoComplete` (`life_skill_test.go:73`) | 1370 base/skill/achieve fields complete | `go test ./internal/game -run TestLifeInfoComplete -count=1` |
| `TestLifeCraftAndPictorialBook` (`life_skill_test.go:107`) | Crafting output and pictorial book counts | `go test ./internal/game -run TestLifeCraftAndPictorialBook -count=1` |
| `TestLifeLevelUpAndSkillList` (`life_skill_test.go:177`) | 1389/1395/1396 leveling and skill list | `go test ./internal/game -run TestLifeLevelUpAndSkillList -count=1` |
| `TestLifeSkillLevelUp` (`life_skill_test.go:231`) | 1393 leveling and pushing 1376 | `go test ./internal/game -run TestLifeSkillLevelUp -count=1` |
| `TestFishingAndAchievements` (`life_skill_test.go:257`) | Fishing output and achievement linkage | `go test ./internal/game -run TestFishingAndAchievements -count=1` |
| `TestLifeFishingCancel` (`life_skill_test.go:311`) | `is_cancel` prevents the grant | `go test ./internal/game -run TestLifeFishingCancel -count=1` |
| `TestLifeOnPacketRouting` (`life_skill_test.go:321`) | 1365–1397 routing | `go test ./internal/game -run TestLifeOnPacketRouting -count=1` |
| `TestLifeCraftMaterialsPrecheck` (`life_skill_test.go:376`) | Insufficient materials do not deduct prior materials | `go test ./internal/game -run TestLifeCraftMaterialsPrecheck -count=1` |
| `TestLifeSkillUpgradeDeductsCurrency` (`life_skill_test.go:428`) | Currency and `NeedItems` are deducted after precheck | `go test ./internal/game -run TestLifeSkillUpgradeDeductsCurrency -count=1` |
| `TestFishingResponseDescriptorStrict` (`life_skill_test.go:535`) | 1398 fields are encoded strictly with no zero dropping | `go test ./internal/game -run TestFishingResponseDescriptorStrict -count=1` |
| `TestFishingEventListFromConfig` (`life_fishing_test.go:19`) | Event ID/Index come from `Fishing.FishingEvent` | `go test ./internal/game -run TestFishingEventListFromConfig -count=1` |
| `TestR4LifeAchieveCountUsesBookCounts` (`r4_life_test.go:245`) | 1366 uses `BookCounts` as the source of truth | `go test ./internal/game -run TestR4LifeAchieveCountUsesBookCounts -count=1` |
| `TestR4LifeRewardPoolExpansionAndClaim` (`r4_life_test.go:282`) | `Reward.RewardPool` expansion and reward claim | `go test ./internal/game -run TestR4LifeRewardPoolExpansionAndClaim -count=1` |
| `TestR4LifeAchievementNeedAndReplayRejected` (`r4_life_test.go:317`) | Insufficient progress and duplicate claims are rejected | `go test ./internal/game -run TestR4LifeAchievementNeedAndReplayRejected -count=1` |
| `TestR4LifeMissingConfigRejectsWithoutRewards` (`r4_life_test.go:369`) | No rewards are granted when configuration is missing | `go test ./internal/game -run TestR4LifeMissingConfigRejectsWithoutRewards -count=1` |
| `TestR4LifeAchievementsAreScopedByLifeType` (`r4_life_test.go:407`) | Achievements are scoped by profession | `go test ./internal/game -run TestR4LifeAchievementsAreScopedByLifeType -count=1` |
| `TestR4LifeRewardedListIndependentOfAchieveEntries` (`r4_life_test.go:462`) | The rewarded list is independent of achievement entries | `go test ./internal/game -run TestR4LifeRewardedListIndependentOfAchieveEntries -count=1` |
| `TestR4LifeLevelTaskQuestNoticeCarriesProgress` (`r4_life_test.go:547`) | 1718 carries the current count | `go test ./internal/game -run TestR4LifeLevelTaskQuestNoticeCarriesProgress -count=1` |
| `TestR4LifeLevelTaskSnapshotOnInfoQuery` (`r4_life_test.go:602`) | A 1718 snapshot is sent after the query | `go test ./internal/game -run TestR4LifeLevelTaskSnapshotOnInfoQuery -count=1` |
| `TestR4LifeLevelTaskNoNoticeWithoutChange` (`r4_life_test.go:651`) | No 1718 is sent when there is no change | `go test ./internal/game -run TestR4LifeLevelTaskNoNoticeWithoutChange -count=1` |
| `TestR4LifeSewingTaskProgressMatchesPanel` (`r4_life_test.go:668`) | Sewing task progress matches the panel | `go test ./internal/game -run TestR4LifeSewingTaskProgressMatchesPanel -count=1` |
| `TestR4LifeBookAchieveDeltaStopsAtTarget` (`r4_life_test.go:783`) | Tiers that reached the target no longer enter the delta | `go test ./internal/game -run TestR4LifeBookAchieveDeltaStopsAtTarget -count=1` |
| `TestR4LifePushAchievesOnlyChangedEntries` (`r4_life_test.go:808`) | 1378 pushes only changed entries | `go test ./internal/game -run TestR4LifePushAchievesOnlyChangedEntries -count=1` |
| `TestR4LifePushAchievesSkipsEmptyDelta` (`r4_life_test.go:840`) | No 1378 is sent for an empty delta | `go test ./internal/game -run TestR4LifePushAchievesSkipsEmptyDelta -count=1` |
| `TestR4LifeLevelAchieveCappedAfterLimit` (`r4_life_test.go:855`) | Progress is capped at `CompleteLimit` | `go test ./internal/game -run TestR4LifeLevelAchieveCappedAfterLimit -count=1` |
| `TestR4LifeLevelAchieveCookingProgress` (`r4_life_test.go:891`) | Cooking level achievement advancement | `go test ./internal/game -run TestR4LifeLevelAchieveCookingProgress -count=1` |
| `TestR4LifeLevelAchieveFishingProgress` (`r4_life_test.go:931`) | Fishing level achievement advancement | `go test ./internal/game -run TestR4LifeLevelAchieveFishingProgress -count=1` |
| `TestR4LifeLevelAchieveGatherProgress` (`r4_life_test.go:973`) | Gathering output condition advancement | `go test ./internal/game -run TestR4LifeLevelAchieveGatherProgress -count=1` |
| `TestR4LifeLevelCondTypesCovered` (`r4_life_test.go:1096`) | Coverage of level condition type dispatch | `go test ./internal/game -run TestR4LifeLevelCondTypesCovered -count=1` |
| `TestR4LifeLevelAchieveSmallCapPushOnce` (`r4_life_test.go:1158`) | A small cap pushes only once | `go test ./internal/game -run TestR4LifeLevelAchieveSmallCapPushOnce -count=1` |
| `TestR4LifeFishingBaitDeducted` (`r4_life_test.go:1247`) | One bait unit is deducted in the request phase | `go test ./internal/game -run TestR4LifeFishingBaitDeducted -count=1` |
| `TestR4LifeFishingBaitRejected` (`r4_life_test.go:1281`) | Handling of non-bait IDs and insufficient balance | `go test ./internal/game -run TestR4LifeFishingBaitRejected -count=1` |
| `TestR4LifeFishingResultDeferred` (`r4_life_test.go:1307`) | 1398 precedes 1374 | `go test ./internal/game -run TestR4LifeFishingResultDeferred -count=1` |
| `TestR4LifeFishingCancelStopsResult` (`r4_life_test.go:1330`) | No 1374 is sent after cancellation | `go test ./internal/game -run TestR4LifeFishingCancelStopsResult -count=1` |
| `TestR4LifeFishingSecondRequestCancelsFirst` (`r4_life_test.go:1356`) | A new request revokes the old result | `go test ./internal/game -run TestR4LifeFishingSecondRequestCancelsFirst -count=1` |

### 7.3 Pets and Friends

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestFriendRspStrictFields` (`social_pet_test.go:181`) | 1740 `info` / `friend_intimacy` strict encoding | `go test ./internal/game -run TestFriendRspStrictFields -count=1` |
| `TestOtherPlayerInfoRspStrictFields` (`social_pet_test.go:233`) | 1966 strict field encoding | `go test ./internal/game -run TestOtherPlayerInfoRspStrictFields -count=1` |
| `TestFriendCardDisplayFields` (`social_pet_test.go:280`) | 1740/1966 display IDs filled with defaults | `go test ./internal/game -run TestFriendCardDisplayFields -count=1` |
| `TestGetPetStrictFields` (`social_pet_test.go:347`) | 4540 authoritative fields complete with the smallest MonsterID sample | `go test ./internal/game -run TestGetPetStrictFields -count=1` |
| `TestPetCaptureNatureAndIntegrityIDs` (`social_pet_test.go:458`) | Nature/completeness template ID range and fallback | `go test ./internal/game -run TestPetCaptureNatureAndIntegrityIDs -count=1` |
| `TestPetDecomposeRemovesRealInstances` (`social_pet_test.go:568`) | 4536 actually deletes instances and settles duplicate IDs only once | `go test ./internal/game -run TestPetDecomposeRemovesRealInstances -count=1` |
| `TestFriendApplyBidirectionalIndex` (`social_pet_test.go:615`) | Bidirectional application index and cleanup after acceptance | `go test ./internal/game -run TestFriendApplyBidirectionalIndex -count=1` |
| `TestFriendSearchNotFound` (`friend_search_test.go:86`) | Not found returns `StatusCode_PLAYER_NOT_FOUND` without `data` | `go test ./internal/game -run TestFriendSearchNotFound -count=1` |
| `TestFriendSearchByUID` (`friend_search_test.go:102`) | Purely numeric input searched by ID | `go test ./internal/game -run TestFriendSearchByUID -count=1` |
| `TestFriendSearchByNickname` (`friend_search_test.go:129`) | Nickname search | `go test ./internal/game -run TestFriendSearchByNickname -count=1` |
| `TestFriendSearchCaseInsensitiveNickname` (`friend_search_test.go:153`) | Case-insensitive nickname search | `go test ./internal/game -run TestFriendSearchCaseInsensitiveNickname -count=1` |
| `TestFriendOfflineCardUsesPersistedLoginTime` (`friend_offline_teleport_test.go:18`) | Offline card: `isOnline=false` and `lastLoginTime` from the archive | `go test ./internal/game -run TestFriendOfflineCardUsesPersistedLoginTime -count=1` |
| `TestFriendOfflineTeleportUsesChannelJoinStatus` (`friend_offline_teleport_test.go:58`) | Offline teleport returns the dedicated failure code and echoes the target | `go test ./internal/game -run TestFriendOfflineTeleportUsesChannelJoinStatus -count=1` |
| `TestFriendTeleportRejectsNonFriendWithBadReq` (`friend_offline_teleport_test.go:81`) | Online non-friend returns `StatusCode_BAD_REQ` | `go test ./internal/game -run TestFriendTeleportRejectsNonFriendWithBadReq -count=1` |
| `TestFriendTeleportAllowsNeighborInSameChannel` (`friend_offline_teleport_test.go:102`) | Nearby players in the same channel do not require a friend relationship | `go test ./internal/game -run TestFriendTeleportAllowsNeighborInSameChannel -count=1` |

### 7.4 Batch Acceptance

| Command | Purpose |
| --- | --- |
| `go test ./internal/game -run 'Garden|Furniture|Visitor|Like' -count=1` | All garden-related tests |
| `go test ./internal/game -run 'Life|Fishing|Pictorial' -count=1` | All life-skill-related tests |
| `go test ./internal/game -run 'Pet|Friend' -count=1` | All pet- and friend-related tests |
| `go test ./internal/game -v -count=1` | All tests in that package |
