# 角色、装备与时装染色

> 覆盖源码：`internal/game/characters.go`、`internal/game/equipment.go`、`internal/game/outfit_dye.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03

## 1. 模块定位与职责边界

`characters.go` 实现角色列表持久化、编队管理、角色养成与时装预设处理器，角色与编队状态以 JSON 存入 `player_kv`（`characters.go:1-5`、`characters.go:23-25`）；`equipment.go` 实现武器、护甲与映象（Poster）独立实例的创建、分页查询、穿戴、强化、锁定与升星，实例以 JSON 存入 `player_kv`（`equipment.go:1-5`、`equipment.go:21-22`）；`outfit_dye.go` 实现染色全链路 1645–1656 的方案槽位解锁、选染剂、取色、染色与保存，染色结果按 `specifyColor` 自定义色、固定染色剂行色与普通染色剂随机色三种来源解析，保底计数与色板以 JSON 存入 `player_kv`（`outfit_dye.go:1-7`、`outfit_dye.go:22-23`）

| 职责 | 实现位置 | 依据 |
| --- | --- | --- |
| 角色状态与编队的读写、默认值补齐 | `loadCharacters` / `saveCharacters` / `loadTeam` / `saveTeam` / `defaultCharacterState` | `characters.go:343-381`、`characters.go:496-518`、`characters.go:181-244` |
| 角色升级、突破、升星、技能升级 | `handleCharacterLevelUp` / `handleCharacterLevelBreak` / `handleCharacterStarUp` / `handleCharacterSkillLevelUp` | `characters.go:536`、`characters.go:719`、`characters.go:877`、`characters.go:1036` |
| 时装预设更新、切换、隐藏开关与 1650 快照 | `handleOutfitPresetUpdate` / `handleOutfitPresetSwitch` / `handleOutfitHideSwitch` / `notifyOutfitPresetUpdate` | `characters.go:1124`、`characters.go:1167`、`characters.go:1196`、`characters.go:1239` |
| 装备实例生成、分页查询、穿戴、锁定与升星 | `grantEquipmentInstancesIfApplicable` / `handleGetWeapon` / `handleGetArmor` / `handleGetPoster` / `handleGetAllCharacterEquip` / `handleLockEquip` / `handlePosterStarUp` / `handleCharacterEquipUpdate` / `handleCharacterEquipPresetSwitch` | `equipment.go:455`、`equipment.go:562`、`equipment.go:587`、`equipment.go:610`、`equipment.go:633`、`equipment.go:661`、`equipment.go:962`、`equipment.go:1011`、`equipment.go:1108` |
| 武器与护甲强化 | `handleWeaponStrength` / `handleArmorStrength` 与各自的 `*StrengthCost` / `*StrengthConfigID` | `equipment.go:838`、`equipment.go:900`、`equipment.go:730`、`equipment.go:760`、`equipment.go:790`、`equipment.go:809` |
| 染色解锁、选染剂、固定色与自定义色解析、染色、保存 | `handleOutfitDyeUnlockIndex` / `handleOutfitColorantSelect` / `handleOutfitRandomColor` / `handleOutfitDye` / `handleOutFitDyeSave` | `outfit_dye.go:376`、`outfit_dye.go:438`、`outfit_dye.go:464`、`outfit_dye.go:499`、`outfit_dye.go:564` |
| 角色与装备、外观的协作 | `ensureDefaultEquipment` 在读取装备或角色快照时补齐默认武器与生活工具；`buildSceneOutfitPreset` 把生效预设与已保存色板转成场景同步结构；`sceneWeaponForCharacter` 按在用预设、穿戴实例与静态默认解析场景武器配置 ID 和星级；`broadcastScenePlayerUpdateIfCharacter` 只在装备变化属于当前场景角色时广播 1208 | `equipment.go:317`、`characters.go:1390`、`equipment.go:1157`、`characters.go:1492` |
| 登录读档的武器预设对齐 | `repairLoginWeaponReferences` 在 1005 前把在用预设与 `wearer_id` 对齐，不新增装备实例 | `player_selfheal.go:120-173` |

不负责的范围：

| 不负责项 | 实际归属 | 依据 |
| --- | --- | --- |
| MsgID 到 handler 的路由 | `engine.go` 的 `OnPacket` 与 `switch msgID` | `engine.go:437-457`、`engine.go:530-557`、`engine.go:616-633`、`engine.go:762-765` |
| 背包道具余额的读写与扣减实现 | `inventory.go` 的 `loadInventory` / `ConsumeItem` / `GrantItem` | `inventory.go:612-644`、`inventory.go:649-698` |
| 铭文状态与处理器 | `combat_world_ext.go` 的 `handleWeaponInscriptionInlaid` / `handleWeaponInscriptionRemove`，状态存 `world_ext` | `combat_world_ext.go:788`、`combat_world_ext.go:854`、`combat_world_ext.go:24-25` |
| 装备分解与奖励计算 | `combat_world_ext.go` 的 `handleEquipDisassemble` 与 `*Disassemble*` 配置链 | `combat_world_ext.go:1146`、`combat_world_ext.go:995-1107` |
| 同频道广播的会话遍历与帧下发 | `broadcastScenePlayerUpdate` 调用 `SceneManager.Peers` 与 `SendJSON` | `characters.go:1356-1384` |
| 静态表加载与索引构建 | `gamedata.Tables` 的 `LoadSheet` / `GlobalInt` / `GlobalInts` | `gamedata/gamedata.go:1184-1207`、`gamedata/gamedata.go:1920-1936` |

## 2. 核心数据结构与持久化

### 2.1 角色与编队

`CharacterState`（`characters.go:151-170`），共 15 个字段：

| 字段 | 类型 | 含义与行号 |
| --- | --- | --- |
| `CharacterID` | `uint32` | 角色编号，`json:"character_id"`，152 |
| `Level` / `MaxLevel` / `Exp` | `uint32` | 当前等级、等级上限、累计经验，153-155 |
| `Star` | `uint32` | 星级，156 |
| `InUseEquipmentPresetIndex` / `EquipmentPresets` | `uint32` / `[]map[string]any` | 在用装备预设索引与三槽预设，157-158 |
| `InUseOutfitPresetIndex` / `OutfitPresets` | `uint32` / `[]map[string]any` | 在用时装预设索引与三槽预设，159-160 |
| `Skills` | `map[uint32]uint32` | 技能编号到技能等级，161 |
| `FishingRodInstanceID` / `InsectNetInstanceID` / `LoggingAxeInstanceID` / `MiningHammerInstanceID` | `uint32` | 四类生活工具武器实例号，162-165 |
| `IsUnlockPayment` | `bool` | 纪念章 MASTER 付费解锁标记，166-169 |

`TeamState` 含 `Char1` / `Char2` / `Char3` 三个 `uint32`，默认 `Char1 = DefaultStarterCharID`（`characters.go:175-179`、`characters.go:497`）。`DefaultStarterCharID = 101001`、`DefaultStarterClothesID = 4011013`、`DefaultStarterHairID = 4011012`、`DefaultStarterWeaponID = 1403401`（`scene.go:27-40`）

### 2.2 装备实例

| 结构 | 关键字段 | 行号 |
| --- | --- | --- |
| `WeaponState` | `WeaponID`、`InstanceID`、`WearerID`、`Level`、`StrengthLevel`、`Star`、`Durability`、`IsLock` | `equipment.go:28-37` |
| `ArmorState` | `ArmorID`、`InstanceID`、`WearerID`、`Level`、`StrengthLevel`、`IsLock` | `equipment.go:42-49` |
| `PosterState` | `PosterID`、`InstanceID`、`WearerID`、`Star` | `equipment.go:54-59` |
| `EquipBagState` | `NextID`、`Weapons`、`Armors`、`Posters` | `equipment.go:64-69` |

`NextID` 初值为 `100`，加载时若小于当前最大实例号则拉齐到最大实例号（`equipment.go:104-137`）；实例号在 `grantEquipmentInstancesIfApplicable` 与 `ensureWeaponForCharacter` 中前置递增（`equipment.go:251-252`、`equipment.go:486-488`）

### 2.3 染色状态

`DyeRGBColor` 含 `Pos` / `Red` / `Green` / `Blue` 四个 `uint32`（`outfit_dye.go:44-49`）

`OutfitDyeState`（`outfit_dye.go:63-72`），共 8 个字段：

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `GuaranteeCount` | `uint32` | 保底计数，先累计到 `Fashion_DyeStuff_Num` 填满进度条，紧随其后的那一次保底染色清零；超过阈值的旧值由登录迁移重置为 0（`outfit_dye.go:34-46`、`outfit_dye.go:604-616`、`outfit_dye.go:387-396`） |
| `SelectedColorant` | `uint32` | 当前选中的染剂编号 |
| `PendingColor` | `DyeRGBColor` | 最近一次未保存的颜色 |
| `PendingOutfitID` / `PendingScheme` | `uint32` | 未保存颜色所属时装与方案索引 |
| `PendingColors` | `map[uint32]map[uint32][]DyeRGBColor` | 按时装与方案索引记录待保存色板 |
| `UnlockedSchemes` | `map[uint32]map[uint32]bool` | 已解锁的方案索引 |
| `Schemes` | `map[uint32]map[uint32][]DyeRGBColor` | 已保存方案色板 |

### 2.4 持久化位置

| 状态 | `player_kv` 键 | 读写函数与依据 |
| --- | --- | --- |
| 角色列表 JSON | `namespace="characters"`、`k="roster_json"` | `loadCharacters` / `saveCharacters`，`characters.go:23-24`、`characters.go:343-381` |
| 三人编队 JSON | `namespace="characters"`、`k="team_json"` | `loadTeam` / `saveTeam`，`characters.go:25`、`characters.go:496-518` |
| 装备实例 JSON | `namespace="equipment"`、`k="instances_json"` | `loadEquipBag` / `saveEquipBag`，`equipment.go:21-22`、`equipment.go:104-147` |
| 染色状态 JSON | `namespace="outfit_dye"`、`k="state_json"` | `loadDyeState` / `saveDyeState`，`outfit_dye.go:20-21`、`outfit_dye.go:74-105` |
| 铭文状态 JSON | `namespace="world_ext"`、`k="state_json"` | `combat_world_ext.go:24-25`、`combat_world_ext.go:101-130`；由分解链路清理，`combat_world_ext.go:1302-1315` |
| 背包道具余额 | `namespace="inventory"`、`k="items_json"` | `ConsumeItem` 内读写，`inventory.go:616-630` |

三块状态均经 `store.GetArchiveKV` / `SetArchiveKV` 持久化；`player_kv` 物理表主键为 `(player_id, namespace, k)`（`docs/internal/game/engine-and-login_zh-Hans.md:75`）

| 读取时的补齐行为 | 触发条件 | 依据 |
| --- | --- | --- |
| 写入初始角色并落库 | 存档中没有 `DefaultStarterCharID` | `characters.go:360-363` |
| `NextID` 置 100 并拉齐到最大实例号 | 存档为空或 `NextID == 0` / 小于最大实例号 | `equipment.go:104-137` |
| 初始化 `Schemes` / `PendingColors` / `UnlockedSchemes` 三张 map | 存档字段为 `nil` | `outfit_dye.go:80-93` |
| 预设补齐到三槽且保留已有武器实例号 | 角色快照中预设或槽位不足 | `characters.go:267-300` |

## 3. 协议与入口清单

消息名见 外部 OFPD 容器的 `FileDescriptorSet`（`protocol/registry.go:70-164`、`protocol/registry.go:366-377`）；三块合计 55 条 opcode，其中由本三文件 handler 直接绑定 51 条，另有 4 条下行由本三文件填充字段

### 3.1 角色块（`characters.go`，23 条）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1035 | CharacterSkillLevelUpReq | 客户端→服务端 | `handleCharacterSkillLevelUp`（`characters.go:1036`） | `char_id:uint32`、`skill_id:uint32` |
| 1036 | CharacterSkillLevelUpRsp | 服务端→客户端 | 无（由 `handleCharacterSkillLevelUp` 发送，`characters.go:1113`） | `status`、`char_id:uint32`、`skill:message`（`skillId` / `skillLevel`）、`items:message[]` |
| 1037 | CharacterStarUpReq | 客户端→服务端 | `handleCharacterStarUp`（`characters.go:877`） | `charId:uint32` |
| 1038 | CharacterStarUpRsp | 服务端→客户端 | 无（由 `handleCharacterStarUp` 发送，`characters.go:939`） | `status`、`charId:uint32`、`star:uint32`、`items:message[]` |
| 1039 | CharacterLevelUpReq | 客户端→服务端 | `handleCharacterLevelUp`（`characters.go:672`） | `charId:uint32`、`nums`（下标 i 对应第 i 档经验书的本数，全 0 时按 1 本） |
| 1040 | CharacterLevelUpRsp | 服务端→客户端 | 无（由 `handleCharacterLevelUp` 发送，`characters.go:642`） | `status`、`charId:uint32`、`level:uint32`、`exp:uint32` |
| 1041 | CharacterLevelBreakReq | 客户端→服务端 | `handleCharacterLevelBreak`（`characters.go:719`） | `charId:uint32` |
| 1042 | CharacterLevelBreakRsp | 服务端→客户端 | 无（由 `handleCharacterLevelBreak` 发送，`characters.go:808`） | `status`、`charId:uint32`、`level:uint32`、`exp:uint32`、`maxLevel:uint32` |
| 1044 | TeamCharExpUpdateNotice | 服务端→客户端 | 无（由 `notifyCharacterLevelExp` 发送，`characters.go:656`） | `charLevels:message[]`（`characterId` / `level` / `exp`，均为绝对值） |
| 1016 | SceneDataNotice | 服务端→客户端 | 无（`buildSceneOutfitPreset` 提供 `outfitPreset`，`characters.go:1390`） | `outfitPreset:message`；`char1.weaponId` / `weaponStar` 由 `sceneWeaponForCharacter` 解析（`equipment.go:1157`） |
| 1208 | ServerSceneSyncDataNotice | 服务端→客户端 | 无（由 `broadcastScenePlayerUpdate` 发送，`characters.go:1480`；装备变化由 `broadcastScenePlayerUpdateIfCharacter` 发送，`characters.go:1492`） | `data:message[]`（`action_type`、`player`）；装备变化使用 `SceneActionType_UPDATE_EQUIP` |
| 1529 | UnlockHeadListReq | 客户端→服务端 | `handleUnlockHeadList`（`characters.go:1386`） | — |
| 1530 | UnlockHeadListRsp | 服务端→客户端 | 无（由 `handleUnlockHeadList` 发送，`characters.go:1391`） | `status`、`heads:uint32[]` |
| 1641 | UpdateTeamReq | 客户端→服务端 | `handleUpdateTeam`（`characters.go:520`） | `char1` / `char2` / `char3`：`uint32` |
| 1642 | UpdateTeamRsp | 服务端→客户端 | 无（由 `handleUpdateTeam` 发送，`characters.go:532`） | `status` |
| 1650 | OutfitPresetUpdateNotice | 服务端→客户端 | 无（由 `notifyOutfitPresetUpdate` 发送，`characters.go:1239`） | `chars:message[]`（`characterId`、`outfitPresets`） |
| 1657 | OutfitPresetUpdateReq | 客户端→服务端 | `handleOutfitPresetUpdate`（`characters.go:1124`） | `charId:uint32`、`preset:message`（`presetIndex` 等） |
| 1658 | OutfitPresetUpdateRsp | 服务端→客户端 | 无（由 `handleOutfitPresetUpdate` 发送，`characters.go:1158`） | `status`、`charId:uint32`、`preset:message` |
| 1659 | OutfitPresetSwitchReq | 客户端→服务端 | `handleOutfitPresetSwitch`（`characters.go:1167`） | `charId:uint32`、`usePresetIndex:uint32` |
| 1660 | OutfitPresetSwitchRsp | 服务端→客户端 | 无（由 `handleOutfitPresetSwitch` 发送，`characters.go:1187`） | `status`、`charId:uint32`、`usePresetIndex:uint32` |
| 1661 | OutfitHideSwitchReq | 客户端→服务端 | `handleOutfitHideSwitch`（`characters.go:1196`） | `charId:uint32`、`hideInfo:message` |
| 1662 | OutfitHideSwitchRsp | 服务端→客户端 | 无（由 `handleOutfitHideSwitch` 发送，`characters.go:1225`） | `status`、`charId:uint32`、`hideInfo:message` |
| 2128 | CharacterBpBuyNotice | 服务端→客户端 | 无（由 `notifyCharacterUnlockPayment` 发送，`characters.go:333`；`shop.go:250` 调用） | `status`、`characterId:uint32` |

### 3.2 装备块（`equipment.go`，20 条）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1401 | GetWeaponReq | 客户端→服务端 | `handleGetWeapon`（`equipment.go:562`） | `startIndex:uint32`、`endIndex:uint32`；`weaponSystemType:enum` 在请求中存在但 handler 未读取 |
| 1402 | GetWeaponRsp | 服务端→客户端 | 无（由 `handleGetWeapon` 发送，`equipment.go:579`） | `status`、`weapons:message[]`、`totalNum:uint32`、`endIndex:uint32` |
| 1403 | GetArmorReq | 客户端→服务端 | `handleGetArmor`（`equipment.go:587`） | `startIndex:uint32`、`endIndex:uint32` |
| 1404 | GetArmorRsp | 服务端→客户端 | 无（由 `handleGetArmor` 发送，`equipment.go:602`） | `status`、`armors:message[]`、`totalNum:uint32`、`endIndex:uint32` |
| 1405 | GetPosterReq | 客户端→服务端 | `handleGetPoster`（`equipment.go:610`） | `startIndex:uint32`、`endIndex:uint32` |
| 1406 | GetPosterRsp | 服务端→客户端 | 无（由 `handleGetPoster` 发送，`equipment.go:625`） | `status`、`posters:message[]`、`totalNum:uint32`、`endIndex:uint32` |
| 1415 | GetAllCharacterEquipReq | 客户端→服务端 | `handleGetAllCharacterEquip`（`equipment.go:633`） | — |
| 1416 | GetAllCharacterEquipRsp | 服务端→客户端 | 无（由 `handleGetAllCharacterEquip` 发送，`equipment.go:655`） | `status`、`items:message[]` |
| 1417 | CharacterEquipUpdateReq | 客户端→服务端 | `handleCharacterEquipUpdate`（`equipment.go:1011`） | `charId:uint32`、`equipmentPreset:message`；当前场景角色的变更随后广播 `SceneActionType_UPDATE_EQUIP`（`equipment.go:1141`） |
| 1418 | CharacterEquipUpdateRsp | 服务端→客户端 | 无（由 `handleCharacterEquipUpdate` 发送，`equipment.go:1100`） | `status`、`character:message[]`、`items:message[]` |
| 1419 | CharacterEquipPresetSwitchReq | 客户端→服务端 | `handleCharacterEquipPresetSwitch`（`equipment.go:1108`） | `charId:uint32`、`presetIndex:uint32`；切换后同步新预设武器的 `wearer_id` 并广播 `SceneActionType_UPDATE_EQUIP`（`equipment.go:1147`） |
| 1420 | CharacterEquipPresetSwitchRsp | 服务端→客户端 | 无（由 `handleCharacterEquipPresetSwitch` 发送，`equipment.go:1142`） | `status`、`presetIndex:uint32`、`items:message[]` |
| 1421 | PosterStarUpReq | 客户端→服务端 | `handlePosterStarUp`（`equipment.go:962`） | `posterInstanceId:uint32`、`costPosterInstanceId:uint32[]` |
| 1422 | PosterStarUpRsp | 服务端→客户端 | 无（由 `handlePosterStarUp` 发送，`equipment.go:1002`） | `status`、`posterInstanceId:uint32`、`costPosterInstanceId:uint32[]`、`star:uint32`、`character:message[]` |
| 1427 | LockEquipReq | 客户端→服务端 | `handleLockEquip`（`equipment.go:661`） | `instanceId:uint32`；`equipType:enum` 在请求中存在但 handler 未读取 |
| 1428 | LockEquipRsp | 服务端→客户端 | 无（由 `handleLockEquip` 发送，`equipment.go:681`） | `status` |
| 1961 | WeaponStrengthReq | 客户端→服务端 | `handleWeaponStrength`（`equipment.go:838`） | `weaponInstanceId:uint32` |
| 1962 | WeaponStrengthRsp | 服务端→客户端 | 无（由 `handleWeaponStrength` 发送，`equipment.go:893`） | `status`、`weaponInstanceId:uint32`、`strengthLevel:uint32` |
| 1963 | ArmorStrengthReq | 客户端→服务端 | `handleArmorStrength`（`equipment.go:900`） | `armorInstanceId:uint32` |
| 1964 | ArmorStrengthRsp | 服务端→客户端 | 无（由 `handleArmorStrength` 发送，`equipment.go:955`） | `status`、`armorInstanceId:uint32`、`strengthLevel:uint32` |

### 3.3 染色块（`outfit_dye.go`，12 条）

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1006 | PlayerMainDataRsp | 服务端→客户端 | 无（`engine.go:1372-1373` 填充） | `unSaveOutfitDyeScheme:message`、`totalGuaranteeDyeNum:uint32` |
| 1400 | PackNotice | 服务端→客户端 | 无（保存成功后发送，`outfit_dye.go:501`） | `items:message[]`（`buildSinglePackItemWithDye`） |
| 1645 | OutfitDyeUnlockIndexReq | 客户端→服务端 | `handleOutfitDyeUnlockIndex`（`outfit_dye.go:269`） | `outfitId:uint32`、`index:uint32` |
| 1646 | OutfitDyeUnlockIndexRsp | 服务端→客户端 | 无（由 `handleOutfitDyeUnlockIndex` 发送，`outfit_dye.go:311`） | `status` |
| 1647 | OutfitDyeReq | 客户端→服务端 | `handleOutfitDye`（`outfit_dye.go:387`） | `outfitId:uint32`、`pos:uint32`、`schemeIndex:uint32`、`addRateColorIndex:uint32`、`specifyColor:message`（`red` / `green` / `blue`）；`uvy:float` 在请求中存在但 handler 未读取 |
| 1648 | OutfitDyeRsp | 服务端→客户端 | 无（由 `handleOutfitDye` 发送，`outfit_dye.go:442`） | `status`、`outfitId:uint32`、`posColor:message`、`totalGuaranteeDyeNum:uint32` |
| 1651 | OutfitColorantSelectReq | 客户端→服务端 | `handleOutfitColorantSelect`（`outfit_dye.go:331`） | `colorantItemId:uint32`；`outfitId:uint32` 在请求中存在但 handler 未读取 |
| 1652 | OutfitColorantSelectRsp | 服务端→客户端 | 无（由 `handleOutfitColorantSelect` 发送，`outfit_dye.go:346`） | `status`、`param:message`（`pictureId:uint32`、`params:float64[64]`、`uvy:float`、`isDye:bool`） |
| 1653 | OutfitRandomColorReq | 客户端→服务端 | `handleOutfitRandomColor`（`outfit_dye.go:357`） | `outfitId:uint32`、`uvy`（`readUint32Field` 取整后作为 `addRate`） |
| 1654 | OutfitRandomColorRsp | 服务端→客户端 | 无（由 `handleOutfitRandomColor` 发送，`outfit_dye.go:380`） | `status`、`outfitId:uint32`、`posColor:message` |
| 1655 | OutFitDyeSaveReq | 客户端→服务端 | `handleOutFitDyeSave`（`outfit_dye.go:450`） | `outfitId:uint32`、`schemeIndex:uint32`、`pos:uint32`、`isSaveDyeResult:bool` |
| 1656 | OutFitDyeSaveRsp | 服务端→客户端 | 无（由 `handleOutFitDyeSave` 发送，`outfit_dye.go:493`） | `status`、`schemeIndex:uint32`、`posColor:message`、`items:message[]`、`isSaveDyeResult:bool` |

1701 / 1702 / 1703 / 1704（铭文）与 1957 / 1958（分解）的 handler 在 `combat_world_ext.go:788`、`combat_world_ext.go:854`、`combat_world_ext.go:1146`，不属于本三文件的 opcode 表

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Character.Level` | 行键 `GrowthLevelID`，子行 `LevelInfo.Level` | 取 `NeedExp` 作为单级升级所需经验、`ExpToCoin` 作为金币换算比例，`gamedata/gamedata.go:2142-2155`、`characters.go:919-950` | 缺行时停止升级并把经验留在当前级，`characters.go:919-950` |
| `Character.CharacterStar` | `StarInfo.Star`，行键 `StarEffectID`（缺时取 `charID`） | `charStarCost` 读 `ItemNum` 与最大 `Star`，`characters.go:824-858` | 回退 `count = 1`、`maxStar = 6`，`characters.go:824-832` |
| `Character.Character` | `ID` | 默认服装/发型/帽子/饰品/技能、`StarEffectID`、`RepeatItemID`、`DefaultWeaponID`，`characters.go:194-207`、`characters.go:833-840`、`characters.go:863-874`、`equipment.go:364-371` | 外观回退 `DefaultStarterClothesID` / `DefaultStarterHairID`；`charRepeatItemID` 返回 0 使升星回 `StatusCode_CFG_NOT_FOUND`，`characters.go:911-915` |
| `Character.LevelRule` | `Characters.RuleID` → `LevelRules`；档位字段 `TopLevel` / `TopMaxLevel` / `Needs` | `InitialMaxLevel` 与 `BreakTiers`，`gamedata/gamedata.go:1911-1936` | 初始上限回退 20，`characters.go:227-232`；1041 无匹配档位时回 OK 且不改上限，`characters.go:760-767` |
| `Spell.SpellInfo` | `skillID`，子行 `SpellConfigureItems.Level` | `charSkillMaterials` 按当前等级取 `CostID`，`characters.go:956-982` | 等级未命中返回 nil，1036 回 `StatusCode_CFG_NOT_FOUND`，`characters.go:977-979`、`characters.go:1078-1082` |
| `Spell.SpellLevelUpInfo` | `CostID`，子行 `SpellLevelUpInfoItem` 的 `ItemID` / `Num` 并行数组 | 解析技能升级材料与金币，`characters.go:983-1005` | 表或行缺失返回 nil，1036 回 `StatusCode_CFG_NOT_FOUND` |
| `Item.Item` | `ID`，筛选 `NewBagItemTag == 19` | 经验书档位按 `CharacterLevelUpNeedItem` 顺序取 `RelateID` 作为单本经验，`gamedata/gamedata.go:2222-2249`、`characters.go:842-880` | 档位缺失时按道具编号升序兜底，单本经验回退 `defaultCharBookExp = 1000`，`characters.go:41`、`characters.go:805-840` |
| `Weapon.WeaponStrengthen` | `cfgID`，子行 `Level`，材料字段 `WeaponStrengthNeedItem.NeedItemID` / `NeedItemCount` | `weaponStrengthCost` 按目标等级取消耗，`equipment.go:730-755`、`equipment.go:706-725` | 配置缺失时 `ok = false`，1962 回 `StatusCode_CFG_NOT_FOUND`，`equipment.go:861-869` |
| `Armor.ArmorStrengthen` | `cfgID`，子行 `Level`，材料字段 `ArmorStrengthNeedItem.NeedItemID` / `NeedItemCount` | `armorStrengthCost` 按目标等级取消耗，`equipment.go:760-785` | 配置缺失时 `ok = false`，1964 回 `StatusCode_CFG_NOT_FOUND`，`equipment.go:923-931` |
| `Weapon.Weapon` / `Armor.Armor` | `ID` | `RollSpellGroupID` / `ArmorPropertyID`、`Durability`、`WeaponType`，`equipment.go:790-823`、`equipment.go:253-257`、`equipment.go:384-386` | 强化组 ID 不可用（为 0）时强化回 `StatusCode_CFG_NOT_FOUND` |
| `DyeStuff.DyeData` | `ID`，`ColorR` / `ColorG` / `ColorB` 取 0..255，`NewDyeType` 为 1 的行是固定染色剂 | `dyeTableColor` / `dyeTableFixedColor` / `dyeTableColors` 提供行色与真实色板，`outfit_dye.go:114-164`、`outfit_dye.go:252-275` | 无表或越界时 `dyeRandomColor` 用 `(index*37 + addRate*11) % 256` 等确定性公式回退，`outfit_dye.go:282-296` |
| `GlobalConfig` | 键 `Fashion_ColoringPlan_Count`、`Fashion_ColoringPlan_Price`（值按 `道具编号:数量` 解析）与 `Fashion_DyeStuff_Num`（保底次数） | `dyeUnlockConfigFor` 取方案上限与解锁单价，`dyeGuaranteeThresholdFor` 取保底次数，`outfit_dye.go:23-45`、`outfit_dye.go:322-335`、`outfit_dye.go:391-414` | 表、键或数值非法时回退上限 13、道具 401、按索引计费与保底 5 次，`outfit_dye.go:39-45`、`outfit_dye.go:397-406` |
| `Inscription.Inscription.InscriptionGroupInfo` | 铭文编号（经 `itemDetailInscriptionID` 解析） | `inscriptionLevel` 把持久化等级夹到配置等级档，`combat_world_ext.go:279-342` | 配置缺失时沿用持久化等级或回退 1，`combat_world_ext.go:324-329` |
| `Weapon.WeaponProperty` / `Weapon.WeaponDisassemble`、`Armor.ArmorProperty` / `Armor.ArmorDisassemble` | `DisassembleID`（按等级区间命中 `MinLevel` / `MaxLevel`） | 分解奖励链，`combat_world_ext.go:995-1107` | 任一环缺失返回 nil 并记日志，`combat_world_ext.go:1027-1041`、`combat_world_ext.go:1092-1106` |

`GlobalConfig` 为源码中出现的裸名表（`outfit_dye.go:351`）；`GlobalInt` 取第一个整数，`GlobalInts` 按冒号或逗号拆分（`gamedata/gamedata.go:1184-1215`）

## 5. 关键调用链与状态机

下列链路均由 `engine.go` 的 `switch msgID` 进入（`engine.go:437-1049`）

### 5.1 角色升级与突破

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1039 / 1041 经 `OnPacket` 分派到 `handleCharacterLevelUp` / `handleCharacterLevelBreak` | `engine.go:454`、`engine.go:456` |
| 2 | 角色编号非 0 且已在存档中，否则回 `StatusCode_CFG_NOT_FOUND` | `characters.go:569-583`、`characters.go:728-742` |
| 3 | 升级在 `level >= maxLevel` 时回当前值与 OK；突破要求 `tier.TopLevel == ch.MaxLevel` 且 `ch.Level >= ch.MaxLevel`，无档位时回当前值与 OK | `characters.go:587-592`、`characters.go:749-767` |
| 4 | 升级把 `nums[i]` 映射到第 i 档经验书，按各档 `RelateID` 单本经验累加总经验；随后按 `NeedExp` 逐级结算，达到 `MaxLevel` 或经验表最高等级后停止 | `characters.go:805-840`、`characters.go:919-950` |
| 5 | 材料经 `consumeCharMaterials` 聚合后核对余额，再逐项 `ConsumeItem`，不足回 `StatusCode_ITEM_NOT_ENOUGH`；材料含各档经验书本数与按 `ExpToCoin` 换算的金币 | `characters.go:130-153`、`characters.go:881-917` |
| 6 | 重新读取角色存档，突破时用 `stillValid` 二次校验档位，写入后 `saveCharacters` 并回 1040 / 1042 | `characters.go:619-636`、`characters.go:777-814` |
| 7 | 升级成功另发 1044，载荷只带变化角色且 `level` / `exp` 为绝对值 | `characters.go:648`、`characters.go:656-670` |

```mermaid
graph TD
    char_req[1039 或 1041 请求] --> engine_route[engine.go 454 或 456]
    engine_route --> char_handler[handleCharacterLevelUp 536 或 handleCharacterLevelBreak 719]
    char_handler --> cap_gate{等级与档位校验}
    cap_gate -->|升级未达上限或突破档位匹配| mat_consume[consumeCharMaterials 116]
    cap_gate -->|已达上限或无匹配档位| cap_rsp[1040 或 1042 回当前值]
    mat_consume --> mat_gate{余额足够且扣费成功}
    mat_gate -->|否| short_rsp[ITEM_NOT_ENOUGH]
    mat_gate -->|是| save_state[saveCharacters 367 后回 1040 或 1042]
```

### 5.2 技能升级扣材料与金币

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1035 进入 `handleCharacterSkillLevelUp`，读取 `char_id` / `skill_id` | `engine.go:450`、`characters.go:1036-1051` |
| 2 | `charOwnsSkill` 校验技能在角色 `SpellIDs` / `ExSpellIDs` / `HandSpellID` 内；`curLv >= defaultSkillMaxLevel`（20）时回当前等级与 OK | `characters.go:1011-1034`、`characters.go:1066-1077` |
| 3 | `charSkillMaterials` 从 `Spell.SpellInfo` 取 `CostID`，再从 `Spell.SpellLevelUpInfo` 解析 `ItemID` / `Num`；配置缺失时 1036 回 `StatusCode_CFG_NOT_FOUND`，`CostID == 0` 返回空材料 | `characters.go:956-1006`、`characters.go:1078-1082` |
| 4 | `consumeCharMaterials` 先聚合余额再逐项扣费；材料或金币不足回 `StatusCode_ITEM_NOT_ENOUGH`，技能等级不变 | `characters.go:1083-1086`、`characters.go:116-139` |
| 5 | 重新读取角色，`ch.Skills[skillID]++` 后落库，回 1036 的 `skillLevel` 与 `items`；消耗道具时 `ConsumeItem` 另发 1400 | `characters.go:1088-1121`、`inventory.go:634-643` |

测试 `TestCharacterSkillUpDeductsMaterialsAndNotifies` 预置材料 `1101:1` 与金币 `101:1250`，断言两项归零、技能等级加一并收到 1400（`characters_test.go:414-468`）

### 5.3 武器与护甲强化

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1961 / 1963 进入 `handleWeaponStrength` / `handleArmorStrength`，请求只带实例号 | `engine.go:762`、`engine.go:764`、`equipment.go:838-841`、`equipment.go:900-903` |
| 2 | 在装备包中按实例号找武器或护甲，未找到回 `StatusCode_CFG_NOT_FOUND` | `equipment.go:843-859`、`equipment.go:905-921` |
| 3 | 由静态表取强化组：`weaponStrengthConfigID` 返回 `RollSpellGroupID * 100`，`armorStrengthConfigID` 返回 `ArmorPropertyID` | `equipment.go:790-804`、`equipment.go:809-823` |
| 4 | 按组与 `curLv + 1` 读 `WeaponStrengthNeedItem` / `ArmorStrengthNeedItem`，配置缺失回 `StatusCode_CFG_NOT_FOUND` | `equipment.go:730-755`、`equipment.go:760-785`、`equipment.go:861-870`、`equipment.go:923-932` |
| 5 | `consumeStrengthCosts` 逐项 `ConsumeItem`，任一项不足或失败回 `StatusCode_ITEM_NOT_ENOUGH` 且不提升等级 | `equipment.go:828-836`、`equipment.go:871-878`、`equipment.go:933-940` |
| 6 | 重新读包，`StrengthLevel++` 后 `saveEquipBag`，回 1962 / 1964 的新 `strengthLevel` | `equipment.go:880-897`、`equipment.go:942-959` |

### 5.4 装备分解（武器与模组）

分解 handler 不在本三文件，但直接改写 `EquipBagState`、`CharacterState` 与铭文状态

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1957 进入 `handleEquipDisassemble`，读取 `weaponIds` / `armorIds` 两个 `uint32` 数组 | `engine.go:758`、`combat_world_ext.go:1146-1163` |
| 2 | 校验请求非空、无重复、实例存在且 `IsLock == false`；任一无效则整单 `StatusCode_PARTIAL_EQUIP_DISASSEMBLE_FAILED` | `combat_world_ext.go:1186-1215`、`combat_world_ext.go:1319-1324` |
| 3 | 武器按 `WeaponPropertyID → WeaponProperty.WeaponPropertyGroupInfo → DisassembleID → WeaponDisassembleItem` 计算奖励；护甲/模组按 `ArmorPropertyID → ArmorPropertyGroupInfo → ArmorDisassembleItem` | `combat_world_ext.go:995-1042`、`combat_world_ext.go:1044-1107` |
| 4 | 从 `bag.Weapons` / `bag.Armors` 移除实例并 `saveEquipBag` | `combat_world_ext.go:1217-1251` |
| 5 | 清理各角色 `EquipmentPresets` 中的 `weapon` / `armorId` 与 `toolAppearanceSlots` 对应外观实例号，`saveCharacters` | `combat_world_ext.go:1253-1300`、`equipment.go:172-185` |
| 6 | 删除被分解武器的 `WeaponInscriptions` / `InscriptionLevels` 并 `saveWorldExt` | `combat_world_ext.go:1302-1315` |
| 7 | `grantConfigRewards` 发奖后回 1958，`character` 字段用 `buildPlayerCharactersProto` 重建 | `combat_world_ext.go:1325-1345`、`characters.go:479-494` |

### 5.5 铭文

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1701 / 1703 进入 `handleWeaponInscriptionInlaid` / `handleWeaponInscriptionRemove` | `engine.go:650`、`engine.go:652`、`combat_world_ext.go:788`、`combat_world_ext.go:854` |
| 2 | 镶嵌时在同一临界区读 `loadWorldExt` 与 `loadEquipBag`，替换铭文时先把 `InscriptionLevels[wid]` 置 0，再写 `WeaponInscriptions[wid]` 并用 `inscriptionLevel` 计算等级 | `combat_world_ext.go:794-805`、`combat_world_ext.go:322-342` |
| 3 | 移除时 `delete` 两张 map 后 `saveWorldExt` | `combat_world_ext.go:859-864` |
| 4 | 1702 按武器实例回填 `inscription1`，并组装 `inscriptions` 与 `items`（`itemTag` 为 `EBagItemTag_Inscription`）；1704 只回实例号 | `combat_world_ext.go:807-851`、`combat_world_ext.go:866-869` |

### 5.6 染色方案选择、染色与保存

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 1645 取 `outfitId` / `index`，`dyeUnlockConfigFor` 读上限与单价；`index > cfg.maxIndex` 回 `StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK`，已解锁回 `StatusCode_OUTFIT_SCHEME_INDEX_HAS_UNLOCKED` | `outfit_dye.go:376-390`、`outfit_dye.go:346-369` |
| 2 | 0 号方案免费；其余按 `cfg.cost` 扣 `cfg.itemID`，无表或非法配置时按索引扣费；扣费失败回 `StatusCode_ITEM_NOT_ENOUGH` 且不落库 | `outfit_dye.go:391-406` |
| 3 | 成功时在 `invMu` 内重新读状态，写 `UnlockedSchemes[outfitID][index] = true` 并落库 | `outfit_dye.go:407-416` |
| 4 | 1651 写入 `SelectedColorant` 并落库，同时用 `generateSwirlParams` 生成 1..4 的贴图 ID 与 64 个浮点参数，随 1652 下发 | `outfit_dye.go:438-461`、`outfit_dye.go:421-436` |
| 5 | 1647 按语义取色：`specifyColor` 出现时用指定 RGB（纯黑同样有效），否则固定染色剂取 `DyeStuff.DyeData` 行色，普通染色剂从色板或确定性回退取色 | `outfit_dye.go:499-532` |
| 6 | 先判定 `GuaranteeCount >= Fashion_DyeStuff_Num`：成立时清零并让本次保底产出用户选中的那一项色板颜色，否则计数自增；保底只覆盖随机分支，指定色与固定色不被替换；写入 `PendingColor` / `PendingColors`，回 1648 的 `totalGuaranteeDyeNum`，该值经 `clampDyePity` 收敛在 0..阈值内 | `outfit_dye.go:559-590`、`outfit_dye.go:644` |
| 7 | 1655 在 `isSaveDyeResult == true` 时校验方案已解锁，写入 `Schemes[outfitID][schemeIdx]`，按 `pos` 覆盖或追加颜色，删除对应 `PendingColors` 项并按需清空 `PendingColor` | `outfit_dye.go:564-614` |
| 8 | 1656 成功后另发 1400（携带 `buildSinglePackItemWithDye`）、1650 全量快照与 1208 场景更新 | `outfit_dye.go:610-624`、`characters.go:1239`、`characters.go:1356` |

2561 抄作业把请求中的照片染色方案交给 `applyCopiedDyeScheme` 写入 `Schemes`，同一方案的未保存颜色同时清空，重登与 1006 重建都会返回抄到的颜色（`outfit_dye.go:206-244`、`photo_share.go:932-984`）

### 5.7 染色保底计数的旧存档迁移

保底阈值从写死的 10 改为 `Fashion_DyeStuff_Num`（当前为 5）后，旧存档可能记录 6..10 的计数，直接下发会让客户端进度条超出「n/5」范围

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 登录自检 `repairLoginStateOnLoad` 在挑战星级迁移之后调用 `migrateDyePityOnLogin` | `player_selfheal.go:180-185` |
| 2 | 迁移读取当前阈值，持 `invMu` 读取染色存档；计数不超过阈值时直接返回，不写库 | `outfit_dye.go:387-396` |
| 3 | 计数超过阈值时置 0 并 `saveDyeState` 落库，同时打印 `migrate dye pity` 英文日志 | `outfit_dye.go:393-396` |
| 4 | 重复登录时计数已在阈值内，迁移不再改动，保持幂等 | `outfit_dye.go:392-394` |
| 5 | 1006 与 1648 两处下发都经 `clampDyePity` 收敛，迁移未跑到的路径也不会下发越界值 | `outfit_dye.go:363-377`、`outfit_dye.go:644` |

```mermaid
sequenceDiagram
    participant C as 客户端
    participant E as Engine
    participant S as store
    C->>E: 1651 OutfitColorantSelectReq
    E->>S: saveDyeState SelectedColorant
    E-->>C: 1652 pictureId 与 64 个 params
    C->>E: 1647 OutfitDyeReq
    E->>S: saveDyeState PendingColor 与 GuaranteeCount
    E-->>C: 1648 posColor 与 totalGuaranteeDyeNum
    C->>E: 1655 OutFitDyeSaveReq
    E->>S: saveDyeState Schemes 并清理 Pending
    E-->>C: 1656 status 与 posColor
    E-->>C: 1400 PackNotice
```

## 6. 并发、锁顺序与不变量

### 6.1 锁对象与使用范围

| 锁 | 保护对象 | 使用点 |
| --- | --- | --- |
| `e.invMu` | 角色存档、装备包、染色状态、背包余额的读改写临界区 | `characters.go:576-585`、`characters.go:619-636`、`equipment.go:483-537`、`equipment.go:1049-1098`、`outfit_dye.go:407-416`、`outfit_dye.go:572-614` |
| `e.playerLocks` 分片锁 | 同一玩家的养成链路串行化，按 `pid & 63` 索引 | `lock_seq.go:20-22`、`lock_seq.go:34-43`、`lock_seq.go:88-103` |
| `ConsumeItem` 内部 `invMu` | 单次扣费的余额核对与落库 | `inventory.go:616-630` |

角色升级、突破、升星与技能升级持有 `lockPlayer(pid)`，其他装备与染色 handler 只使用 `invMu`（`characters.go:574-575`、`characters.go:733-734`、`characters.go:891-892`、`characters.go:1053-1054`）

### 6.2 锁顺序

| 顺序 | 操作 | 依据 |
| --- | --- | --- |
| 1 | `lockPlayer(pid)` → `invMu.Lock()` → 读存档取当前值 → `invMu.Unlock()` | `characters.go:574-585`、`characters.go:733-742` |
| 2 | 在**未持有** `invMu` 时调用 `ConsumeItem`，由它自行加锁扣费 | `characters.go:768-776`、`inventory.go:616` |
| 3 | 再次 `invMu.Lock()` → 重新读取存档 → 复核条件 → 写状态并保存 → `invMu.Unlock()` → `defer unlockPlayer(pid)` | `characters.go:619-636`、`characters.go:777-801`、`characters.go:922-933` |
| 4 | 仅用 `invMu` 的链路：加锁 → 读状态 → 修改 → 保存 → 解锁，扣费放在加锁之前 | `equipment.go:843-891`、`outfit_dye.go:391-416` |

`ensureDefaultEquipment` 内部自取 `invMu`，调用方需在进入前释放该锁（`equipment.go:306-322`、`equipment.go:568-572`）；`GrantItem` 在释放 `invMu` 后才调用它（`inventory.go:665-685`）

### 6.3 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 请求中的角色编号不凭空创建角色 | 四条养成入口先查 `roster[charID]`，未命中回 `StatusCode_CFG_NOT_FOUND`，`characters.go:578-583`、`characters.go:737-742`、`characters.go:895-900`、`characters.go:1057-1062` |
| 升级后等级不超过 `MaxLevel` 与经验表最高等级 | 循环条件同时校验 `maxLevel` 与 `charMaxSheetLevel`，`characters.go:919-950`、`characters.go:965-970` |
| 当前级余量经验不越过 `uint32` 上界 | 结算后按 `^uint32(0)` 截断，`characters.go:919-950` |
| 星级不超过配置上限 | `star >= cap` 时回当前值与 OK；表缺失时 cap 回退 6，`characters.go:824-825`、`characters.go:904-910` |
| 并发突破不二次抬升上限 | 扣料后重新读档，`stillValid` 命中同档位才写 `MaxLevel`，`characters.go:785-799` |
| 强化等级只在扣料成功后增加 | 扣费失败提前返回，`StrengthLevel++` 仅在随后重读的背包上执行，`equipment.go:871-891` |
| 染色解锁扣费失败不写 `UnlockedSchemes` | 写入发生在 `status == "StatusCode_OK"` 分支内，`outfit_dye.go:391-416` |
| 未解锁方案不能保存色板 | `saveFlag && (outfitID == 0 || !st.UnlockedSchemes[outfitID][schemeIdx])` 时回 `StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK`，`outfit_dye.go:580` |
| 实例号只增不复用旧号 | `NextID` 加载时拉齐到最大实例号，新增实例前置递增，`equipment.go:104-137`、`equipment.go:486-488` |
| 登录自检不改动被他人引用的实例 | 空闲实例才补 `wearer_id`，被其他角色预设引用的实例保持原状，`player_selfheal.go:157-165` |
| 场景武器字段只写配置 ID | `sceneWeaponForCharacter` 从在用预设实例读取 `WeaponState.WeaponID`，实例缺失才回退静态默认；实例号不进入 `char1.weaponId`，`equipment.go:1157-1184` |

装备与染色 handler 未使用 `lockPlayer`（对比 `characters.go:574-575` 与 `outfit_dye.go:376-419`）

## 7. 关联测试与验收命令

测试文件为 `internal/game/characters_test.go`（包名 `game_test`，`characters_test.go:6`）、`internal/game/equipment_test.go`（`equipment_test.go:6`）与 `internal/game/outfit_dye_test.go`（`outfit_dye_test.go:6`）；环境用临时 SQLite 与 `net.Pipe` 会话，染色回包另用 `DiscardUnknown: false` 做严格 descriptor 往返校验（`outfit_dye_test.go:57-87`），无需外部服务或固定端口

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestCharacterProgressionRejectsUnowned` | 1039/1041/1037/1035 对编号 0 与未知角色回 `StatusCode_CFG_NOT_FOUND`，且未知角色不写入存档 | `go test ./internal/game -run TestCharacterProgressionRejectsUnowned -count=1` |
| `TestCharacterLevelUpIncreasesExpAndLevel` | 1039 按真实经验表结算等级与当前级余量，落库值与 1040 一致 | `go test ./internal/game -run TestCharacterLevelUpIncreasesExpAndLevel -count=1` |
| `TestCharacterLevelUpHighTierBookGainsMultipleLevels` | 1 本高阶经验书一次连升多级，覆盖 Issue #34 | `go test ./internal/game -run TestCharacterLevelUpHighTierBookGainsMultipleLevels -count=1` |
| `TestCharacterLevelUpMixedBookTiers` | 混合多档经验书按真实经验表精确升级并逐档扣道具 | `go test ./internal/game -run TestCharacterLevelUpMixedBookTiers -count=1` |
| `TestCharacterLevelUpStopsAtMaxLevel` | 已达 `MaxLevel` 时等级被截断不越界 | `go test ./internal/game -run TestCharacterLevelUpStopsAtMaxLevel -count=1` |
| `TestCharacterLevelUpStopsAtSheetTop` | 升到经验表最高等级后停止，不越界读取等级行 | `go test ./internal/game -run TestCharacterLevelUpStopsAtSheetTop -count=1` |
| `TestCharacterBreakRejectsWhenMaterialsShort` | 材料不足时 1042 回 `StatusCode_ITEM_NOT_ENOUGH` 且 `MaxLevel` 不变 | `go test ./internal/game -run TestCharacterBreakRejectsWhenMaterialsShort -count=1` |
| `TestCharacterBreakSucceedsAndPersists` | 材料充足时 1042 回 `tier.TopMaxLevel`，存档上限更新且材料归零 | `go test ./internal/game -run TestCharacterBreakSucceedsAndPersists -count=1` |
| `TestCharacterStarUpChecksMaterials` | 1037 材料不足拒绝且星级不变，充足时星级加一并扣碎片 | `go test ./internal/game -run TestCharacterStarUpChecksMaterials -count=1` |
| `TestCharacterSkillUpChecksMaterials` | 未拥有技能被拒绝且不写 `Skills`，材料不足时技能等级不变 | `go test ./internal/game -run TestCharacterSkillUpChecksMaterials -count=1` |
| `TestCharacterSkillUpDeductsMaterialsAndNotifies` | 1035 扣 `1101:1` 与金币 `101:1250`，技能等级加一、落库并收到 1400 | `go test ./internal/game -run TestCharacterSkillUpDeductsMaterialsAndNotifies -count=1` |
| `TestCharacterSkillUpRejectsWhenMaterialsShort2` | 只预置材料而金币不足时 1036 回 `StatusCode_ITEM_NOT_ENOUGH` 且不扣费 | `go test ./internal/game -run TestCharacterSkillUpRejectsWhenMaterialsShort2 -count=1` |
| `TestEquipmentStrengthRejectsMissingInstance` | 1961/1963 对不存在实例回 `StatusCode_CFG_NOT_FOUND` | `go test ./internal/game -run TestEquipmentStrengthRejectsMissingInstance -count=1` |
| `TestEquipmentStrengthRejectsInsufficientMaterial` | 材料不足时 1962/1964 回 `StatusCode_ITEM_NOT_ENOUGH`，背包中等级与强化等级不变 | `go test ./internal/game -run TestEquipmentStrengthRejectsInsufficientMaterial -count=1` |
| `TestEquipmentStrengthPersistsAndKeepsInstanceLevel` | 1961/1963 强化成功后 `strengthLevel=1` 且原 `Level=5` 保留并落库 | `go test ./internal/game -run TestEquipmentStrengthPersistsAndKeepsInstanceLevel -count=1` |
| `TestOutfitDyeUnlockPersists` | 1645 解锁落库、重复解锁回 `StatusCode_OUTFIT_SCHEME_INDEX_HAS_UNLOCKED`、余额不足不落库、越界回 `StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK` | `go test ./internal/game -run TestOutfitDyeUnlockPersists -count=1` |
| `TestOutfitDyeSchemeSave` | 1647 染色后 1655 保存，`Schemes[5001][1]` 落库且 `PendingColor` 被清空 | `go test ./internal/game -run TestOutfitDyeSchemeSave -count=1` |
| `TestOutfitDyeDescriptorRoundTrip` | 1645–1656 与 1006 的全部字段按 descriptor 严格编码往返，无字段丢弃 | `go test ./internal/game -run TestOutfitDyeDescriptorRoundTrip -count=1` |
| `TestOutfitDyeTableDrivenColors` | 1653 取色来自 `DyeStuff.DyeData`，保底计数填满配置次数后下一次染色归零并产出选中项 | `go test ./internal/game -run TestOutfitDyeTableDrivenColors -count=1` |
| `TestOutfitDyeUnlockFollowsGlobalConfig` | 解锁道具与单价来自 `GlobalConfig`，两次扣费后余额为零，超上限被拒 | `go test ./internal/game -run TestOutfitDyeUnlockFollowsGlobalConfig -count=1` |
| `TestOutfitDyeUnlockDefaultSchemeFree` | 配置生效时 0 号方案不扣道具且仍写入解锁标记 | `go test ./internal/game -run TestOutfitDyeUnlockDefaultSchemeFree -count=1` |
| `TestOutfitDyeUnlockFallbackWithoutTables` | 无表时按索引扣道具 401，解锁索引 3 后余额为 17，索引 14 被拒 | `go test ./internal/game -run TestOutfitDyeUnlockFallbackWithoutTables -count=1` |
| `TestOutfitDyeUnlockFallbackOnMissingKeys` | 表存在但两个键被删除时同样回退 401 按索引扣费，索引 14 被拒 | `go test ./internal/game -run TestOutfitDyeUnlockFallbackOnMissingKeys -count=1` |
| `TestOutfitDyeFixedColorantDeterministic` | 固定染色剂 402/403/404 在 1653 与不带 `specifyColor` 的 1647 中都返回行色 | `go test ./internal/game -run TestOutfitDyeFixedColorantDeterministic -count=1` |
| `TestOutfitDyeSpecifiedColorOverridesRandomAndPity` | 指定色（含纯黑）优先于随机与保底，保底那一次染色仍返回指定色并清零计数 | `go test ./internal/game -run TestOutfitDyeSpecifiedColorOverridesRandomAndPity -count=1` |
| `TestOutfitDyeGuaranteeUsesConfiguredThreshold` | 保底次数取自 `Fashion_DyeStuff_Num`，改为 3 后第 4 次染色即触发保底 | `go test ./internal/game -run TestOutfitDyeGuaranteeUsesConfiguredThreshold -count=1` |
| `TestOutfitDyeGuaranteeFallsBackWithoutKey` | 配置键缺失时保底次数回退到 5，与客户端进度条默认展示一致 | `go test ./internal/game -run TestOutfitDyeGuaranteeFallsBackWithoutKey -count=1` |
| `TestOutfitDyeReplyNeverExceedsThreshold` | 旧存档越界计数不会让 1648 回包的 `totalGuaranteeDyeNum` 超出阈值 | `go test ./internal/game -run TestOutfitDyeReplyNeverExceedsThreshold -count=1` |
| `TestMigrateDyePityOnLoginResetsOutOfRange` | 旧计数 6、9、10 迁移为 0，0、3、5 保持不变，且改动落库 | `go test ./internal/game -run TestMigrateDyePityOnLoginResetsOutOfRange -count=1` |
| `TestMigrateDyePityOnLoginIdempotent` | 重复迁移不再改动已收敛的计数，阈值内的新值不被重置 | `go test ./internal/game -run TestMigrateDyePityOnLoginIdempotent -count=1` |
| `TestDyePityDownloadStaysWithinThreshold` | 1006 下发的 `totalGuaranteeDyeNum` 在任何旧值下都不超过阈值 | `go test ./internal/game -run TestDyePityDownloadStaysWithinThreshold -count=1` |
| `TestRepairPlayerDataOnLoginMigratesDyePity` | 登录自检入口 `repairPlayerDataOnLogin` 确实接线到保底迁移 | `go test ./internal/game -run TestRepairPlayerDataOnLoginMigratesDyePity -count=1` |
| `TestPlayerMainData1006MigratesLegacyDyePity` | 旧存档 9 经 1005 登录迁移后，1006 的 `totalGuaranteeDyeNum` 为 0 或省略，不越界 | `go test ./internal/game -run TestPlayerMainData1006MigratesLegacyDyePity -count=1` |
| `TestOutfitDyeRandomColorantKeepsPaletteDraw` | 普通染色剂在无 `specifyColor` 时仍从真实色板取色 | `go test ./internal/game -run TestOutfitDyeRandomColorantKeepsPaletteDraw -count=1` |
| `TestOutfitDyeBoundaryInputs` | 越界分量收敛到 255，空 `specifyColor` 按纯黑处理，未知染剂无表时回退确定性色值 | `go test ./internal/game -run TestOutfitDyeBoundaryInputs -count=1` |

第 5.4 与 5.5 节的跨文件链路另有以下验收点：

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestWorldExtInscriptionLevelUsesPersistedAndConfig` | 铭文等级按持久化值与配置档位夹取 | `go test ./internal/game -run TestWorldExtInscriptionLevelUsesPersistedAndConfig -count=1` |
| `TestEquipDisassembleRemovesInstancesAndBlocksReplay` | 1957 真实移除实例，重复请求不再发放奖励 | `go test ./internal/game -run TestEquipDisassembleRemovesInstancesAndBlocksReplay -count=1` |
| `TestEquipDisassembleRejectsLockedInstance` | 锁定实例使整单分解被拒 | `go test ./internal/game -run TestEquipDisassembleRejectsLockedInstance -count=1` |
| `TestEquipDisassembleGrantsConfiguredWeaponRewards` | 武器分解按 `WeaponDisassemble` 配置发放奖励 | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredWeaponRewards -count=1` |
| `TestEquipDisassembleGrantsConfiguredArmorRewards` | 护甲/模组分解按 `ArmorDisassemble` 配置发放奖励 | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredArmorRewards -count=1` |
| `TestEquipDisassembleClearsInscription` | 分解武器时清除对应铭文记录 | `go test ./internal/game -run TestEquipDisassembleClearsInscription -count=1` |
| `TestEquipDisassembleWornWeaponDoesNotResurrect` | 分解穿戴中武器后角色预设与外观引用不复活 | `go test ./internal/game -run TestEquipDisassembleWornWeaponDoesNotResurrect -count=1` |
| `TestEquipDisassembleRejectsLockedInstanceWithTables` | 加载真实表时锁定实例仍使分解被拒 | `go test ./internal/game -run TestEquipDisassembleRejectsLockedInstanceWithTables -count=1` |
| `TestRepairPlayerDataOnLoginAlignsWeaponReferences` | 预设指向缺失或他人实例时改写为本角色穿戴中武器，预设指向空闲实例时补 `wearer_id`，被他人占用的实例不动 | `go test ./internal/game -run TestRepairPlayerDataOnLoginAlignsWeaponReferences -count=1` |
| `TestSceneWeaponSnapshotUsesEquippedConfig` | 1016 与 1208 ENTER 的 `char1.weaponId` / `weaponStar` 反映真实穿戴武器，而不是初始武器（`scene_weapon_sync_test.go:107-144`） | `go test ./internal/game -run TestSceneWeaponSnapshotUsesEquippedConfig -count=1` |
| `TestEquipUpdateBroadcastsEquippedWeapon` | 1417 更换武器后同频道他人收到新配置 ID、星级与 `SceneActionType_UPDATE_EQUIP`，穿戴关系落库（`scene_weapon_sync_test.go:146-187`） | `go test ./internal/game -run TestEquipUpdateBroadcastsEquippedWeapon -count=1` |
| `TestEquipPresetSwitchBroadcastsEquippedWeapon` | 1419 切换预设后广播新武器，并把 `wearer_id` 切到新预设实例（`scene_weapon_sync_test.go:189-229`） | `go test ./internal/game -run TestEquipPresetSwitchBroadcastsEquippedWeapon -count=1` |
| `TestEquipUpdateSkipsNonActiveCharacterBroadcast` | 修改非出战角色只回 1418，不向同频道他人广播场景外观（`scene_weapon_sync_test.go:231-249`） | `go test ./internal/game -run TestEquipUpdateSkipsNonActiveCharacterBroadcast -count=1` |
