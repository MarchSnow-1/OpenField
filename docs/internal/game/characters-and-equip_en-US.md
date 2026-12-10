# Characters, Equipment, and Outfit Dye

> Source files: `internal/game/characters.go`, `internal/game/equipment.go`, `internal/game/outfit_dye.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

## 1. Module Positioning and Responsibility Boundaries

`characters.go` implements character roster persistence, team management, character progression, and outfit preset handlers, with character and team states stored as JSON in `player_kv` (`characters.go:1-5`, `characters.go:23-25`); `equipment.go` implements the creation, paginated query, equipping, strengthen, locking, and star up of independent weapon, armor, and poster (Poster) instances, with instances stored as JSON in `player_kv` (`equipment.go:1-5`, `equipment.go:21-22`); `outfit_dye.go` implements the full outfit dye chain 1645–1656 of dye scheme slot unlocking, colorant selection, color resolution, dyeing, and saving, resolves a dye result from one of three sources (the `specifyColor` custom color, a fixed colorant row color, or an ordinary colorant random color), and stores the guarantee count and color palette as JSON in `player_kv` (`outfit_dye.go:1-7`, `outfit_dye.go:22-23`)

| Responsibility | Implementation location | Evidence |
| --- | --- | --- |
| Reading and writing character state and teams, filling in default values | `loadCharacters` / `saveCharacters` / `loadTeam` / `saveTeam` / `defaultCharacterState` | `characters.go:343-381`, `characters.go:496-518`, `characters.go:181-244` |
| Character level up, breakthrough, star up, and skill level up | `handleCharacterLevelUp` / `handleCharacterLevelBreak` / `handleCharacterStarUp` / `handleCharacterSkillLevelUp` | `characters.go:536`, `characters.go:719`, `characters.go:877`, `characters.go:1036` |
| Outfit preset update, switch, hide toggle, and the 1650 snapshot | `handleOutfitPresetUpdate` / `handleOutfitPresetSwitch` / `handleOutfitHideSwitch` / `notifyOutfitPresetUpdate` | `characters.go:1124`, `characters.go:1167`, `characters.go:1196`, `characters.go:1239` |
| Equipment instance creation, paginated query, equipping, locking, and star up | `grantEquipmentInstancesIfApplicable` / `handleGetWeapon` / `handleGetArmor` / `handleGetPoster` / `handleGetAllCharacterEquip` / `handleLockEquip` / `handlePosterStarUp` / `handleCharacterEquipUpdate` / `handleCharacterEquipPresetSwitch` | `equipment.go:455`, `equipment.go:562`, `equipment.go:587`, `equipment.go:610`, `equipment.go:633`, `equipment.go:661`, `equipment.go:962`, `equipment.go:1011`, `equipment.go:1108` |
| Weapon and armor strengthen | `handleWeaponStrength` / `handleArmorStrength` and their respective `*StrengthCost` / `*StrengthConfigID` | `equipment.go:838`, `equipment.go:900`, `equipment.go:730`, `equipment.go:760`, `equipment.go:790`, `equipment.go:809` |
| Dye unlock, colorant selection, fixed and custom color resolution, dyeing, and saving | `handleOutfitDyeUnlockIndex` / `handleOutfitColorantSelect` / `handleOutfitRandomColor` / `handleOutfitDye` / `handleOutFitDyeSave` | `outfit_dye.go:376`, `outfit_dye.go:438`, `outfit_dye.go:464`, `outfit_dye.go:499`, `outfit_dye.go:564` |
| Coordination between characters, equipment, and appearance | `ensureDefaultEquipment` fills in the default weapon and life tools when reading equipment or a character snapshot; `buildSceneOutfitPreset` converts the active preset and saved palette into a scene synchronization structure; `sceneWeaponForCharacter` resolves the scene weapon config ID and star from the active preset, worn instance, and static default; `broadcastScenePlayerUpdateIfCharacter` broadcasts 1208 only when the equipment change belongs to the character currently shown in the scene | `equipment.go:317`, `characters.go:1390`, `equipment.go:1157`, `characters.go:1492` |
| Weapon preset alignment on login load | `repairLoginWeaponReferences` aligns the active preset with `wearer_id` before 1005 without creating equipment instances | `player_selfheal.go:120-173` |

Out of scope:

| Out-of-scope item | Actual owner | Evidence |
| --- | --- | --- |
| Routing from MsgID to handler | `OnPacket` and `switch msgID` in `engine.go` | `engine.go:437-457`, `engine.go:530-557`, `engine.go:616-633`, `engine.go:762-765` |
| Reading, writing, and deducting inventory item balances | `loadInventory` / `ConsumeItem` / `GrantItem` in `inventory.go` | `inventory.go:612-644`, `inventory.go:649-698` |
| Inscription state and handlers | `handleWeaponInscriptionInlaid` / `handleWeaponInscriptionRemove` in `combat_world_ext.go`, with state stored in `world_ext` | `combat_world_ext.go:788`, `combat_world_ext.go:854`, `combat_world_ext.go:24-25` |
| Equipment disassemble and reward calculation | `handleEquipDisassemble` in `combat_world_ext.go` and the `*Disassemble*` configuration chain | `combat_world_ext.go:1146`, `combat_world_ext.go:995-1107` |
| Session traversal and frame dispatch for same-channel broadcast | `broadcastScenePlayerUpdate` calls `SceneManager.Peers` and `SendJSON` | `characters.go:1356-1384` |
| Static table loading and index building | `LoadSheet` / `GlobalInt` / `GlobalInts` of `gamedata.Tables` | `gamedata/gamedata.go:1184-1207`, `gamedata/gamedata.go:1920-1936` |

## 2. Core Data Structures and Persistence

### 2.1 Characters and Teams

`CharacterState` (`characters.go:151-170`), 15 fields in total:

| Field | Type | Meaning and line number |
| --- | --- | --- |
| `CharacterID` | `uint32` | Character ID, `json:"character_id"`, 152 |
| `Level` / `MaxLevel` / `Exp` | `uint32` | Current level, level cap, and cumulative experience, 153-155 |
| `Star` | `uint32` | Star level, 156 |
| `InUseEquipmentPresetIndex` / `EquipmentPresets` | `uint32` / `[]map[string]any` | Active equipment preset index and three-slot presets, 157-158 |
| `InUseOutfitPresetIndex` / `OutfitPresets` | `uint32` / `[]map[string]any` | Active outfit preset index and three-slot presets, 159-160 |
| `Skills` | `map[uint32]uint32` | Skill ID to skill level mapping, 161 |
| `FishingRodInstanceID` / `InsectNetInstanceID` / `LoggingAxeInstanceID` / `MiningHammerInstanceID` | `uint32` | Instance IDs of the four types of life-tool weapons, 162-165 |
| `IsUnlockPayment` | `bool` | Medal MASTER paid-unlock flag, 166-169 |

`TeamState` contains three `uint32` fields, `Char1` / `Char2` / `Char3`, with `Char1 = DefaultStarterCharID` by default (`characters.go:175-179`, `characters.go:497`). `DefaultStarterCharID = 101001`, `DefaultStarterClothesID = 4011013`, `DefaultStarterHairID = 4011012`, `DefaultStarterWeaponID = 1403401` (`scene.go:27-40`)

### 2.2 Equipment Instances

| Structure | Key fields | Line number |
| --- | --- | --- |
| `WeaponState` | `WeaponID`, `InstanceID`, `WearerID`, `Level`, `StrengthLevel`, `Star`, `Durability`, `IsLock` | `equipment.go:28-37` |
| `ArmorState` | `ArmorID`, `InstanceID`, `WearerID`, `Level`, `StrengthLevel`, `IsLock` | `equipment.go:42-49` |
| `PosterState` | `PosterID`, `InstanceID`, `WearerID`, `Star` | `equipment.go:54-59` |
| `EquipBagState` | `NextID`, `Weapons`, `Armors`, `Posters` | `equipment.go:64-69` |

`NextID` starts at `100`; on load, if it is smaller than the current maximum instance ID, it is raised to that maximum (`equipment.go:104-137`); instance IDs are pre-incremented in `grantEquipmentInstancesIfApplicable` and `ensureWeaponForCharacter` (`equipment.go:251-252`, `equipment.go:486-488`)

### 2.3 Dye State

`DyeRGBColor` contains four `uint32` fields: `Pos` / `Red` / `Green` / `Blue` (`outfit_dye.go:44-49`)

`OutfitDyeState` (`outfit_dye.go:63-72`), 8 fields in total:

| Field | Type | Meaning |
| --- | --- | --- |
| `GuaranteeCount` | `uint32` | Guarantee count that fills up to `Fashion_DyeStuff_Num` first, and the guaranteed dye right after it resets the value; a legacy value above the threshold is reset to 0 by the login migration (`outfit_dye.go:34-46`, `outfit_dye.go:604-616`, `outfit_dye.go:387-396`) |
| `SelectedColorant` | `uint32` | ID of the currently selected colorant |
| `PendingColor` | `DyeRGBColor` | Most recent unsaved color |
| `PendingOutfitID` / `PendingScheme` | `uint32` | Outfit and scheme index to which the unsaved color belongs |
| `PendingColors` | `map[uint32]map[uint32][]DyeRGBColor` | Pending palettes recorded by outfit and scheme index |
| `UnlockedSchemes` | `map[uint32]map[uint32]bool` | Unlocked scheme indexes |
| `Schemes` | `map[uint32]map[uint32][]DyeRGBColor` | Saved scheme palettes |

### 2.4 Persistence Locations

| State | `player_kv` key | Read/write functions and evidence |
| --- | --- | --- |
| Character roster JSON | `namespace="characters"`, `k="roster_json"` | `loadCharacters` / `saveCharacters`, `characters.go:23-24`, `characters.go:343-381` |
| Three-character team JSON | `namespace="characters"`, `k="team_json"` | `loadTeam` / `saveTeam`, `characters.go:25`, `characters.go:496-518` |
| Equipment instance JSON | `namespace="equipment"`, `k="instances_json"` | `loadEquipBag` / `saveEquipBag`, `equipment.go:21-22`, `equipment.go:104-147` |
| Dye state JSON | `namespace="outfit_dye"`, `k="state_json"` | `loadDyeState` / `saveDyeState`, `outfit_dye.go:20-21`, `outfit_dye.go:74-105` |
| Inscription state JSON | `namespace="world_ext"`, `k="state_json"` | `combat_world_ext.go:24-25`, `combat_world_ext.go:101-130`; cleared by the disassemble chain, `combat_world_ext.go:1302-1315` |
| Inventory item balances | `namespace="inventory"`, `k="items_json"` | Read and written inside `ConsumeItem`, `inventory.go:616-630` |

All three states are persisted via `store.GetArchiveKV` / `SetArchiveKV`; the primary key of the `player_kv` physical table is `(player_id, namespace, k)` (`docs/internal/game/engine-and-login_en-US.md:75`)

| Fill-in behavior on load | Trigger condition | Evidence |
| --- | --- | --- |
| Write the initial character and persist it | `DefaultStarterCharID` is absent from the save | `characters.go:360-363` |
| Set `NextID` to 100 and raise it to the maximum instance ID | Save is empty, or `NextID == 0` / smaller than the maximum instance ID | `equipment.go:104-137` |
| Initialize the three maps `Schemes` / `PendingColors` / `UnlockedSchemes` | Save field is `nil` | `outfit_dye.go:80-93` |
| Fill presets to three slots and preserve existing weapon instance IDs | Presets or slots are missing in the character snapshot | `characters.go:267-300` |

## 3. Protocol and Entry Point List

Message names come from the `FileDescriptorSet` of the external OFPD container (`protocol/registry.go:70-164`, `protocol/registry.go:366-377`); the three blocks total 55 opcodes, of which 51 are bound directly by handlers in these three files and 4 more are downstream messages whose fields are filled by these three files

### 3.1 Character Block (`characters.go`, 23 opcodes)

| MsgID | Message name | Direction | Handler | Core fields and units |
| --- | --- | --- | --- | --- |
| 1035 | CharacterSkillLevelUpReq | Client → Server | `handleCharacterSkillLevelUp` (`characters.go:1036`) | `char_id:uint32`, `skill_id:uint32` |
| 1036 | CharacterSkillLevelUpRsp | Server → Client | None (sent by `handleCharacterSkillLevelUp`, `characters.go:1113`) | `status`, `char_id:uint32`, `skill:message` (`skillId` / `skillLevel`), `items:message[]` |
| 1037 | CharacterStarUpReq | Client → Server | `handleCharacterStarUp` (`characters.go:877`) | `charId:uint32` |
| 1038 | CharacterStarUpRsp | Server → Client | None (sent by `handleCharacterStarUp`, `characters.go:939`) | `status`, `charId:uint32`, `star:uint32`, `items:message[]` |
| 1039 | CharacterLevelUpReq | Client → Server | `handleCharacterLevelUp` (`characters.go:672`) | `charId:uint32`, `nums` (index i holds the count of tier i experience books, treated as one book when all are 0) |
| 1040 | CharacterLevelUpRsp | Server → Client | None (sent by `handleCharacterLevelUp`, `characters.go:642`) | `status`, `charId:uint32`, `level:uint32`, `exp:uint32` |
| 1041 | CharacterLevelBreakReq | Client → Server | `handleCharacterLevelBreak` (`characters.go:719`) | `charId:uint32` |
| 1042 | CharacterLevelBreakRsp | Server → Client | None (sent by `handleCharacterLevelBreak`, `characters.go:808`) | `status`, `charId:uint32`, `level:uint32`, `exp:uint32`, `maxLevel:uint32` |
| 1044 | TeamCharExpUpdateNotice | Server → Client | None (sent by `notifyCharacterLevelExp`, `characters.go:656`) | `charLevels:message[]` (`characterId` / `level` / `exp`, all absolute values) |
| 1016 | SceneDataNotice | Server → Client | None (`buildSceneOutfitPreset` supplies `outfitPreset`, `characters.go:1390`) | `outfitPreset:message`; `char1.weaponId` / `weaponStar` are resolved by `sceneWeaponForCharacter` (`equipment.go:1157`) |
| 1208 | ServerSceneSyncDataNotice | Server → Client | None (sent by `broadcastScenePlayerUpdate`, `characters.go:1480`; equipment changes are sent by `broadcastScenePlayerUpdateIfCharacter`, `characters.go:1492`) | `data:message[]` (`action_type`, `player`); equipment changes use `SceneActionType_UPDATE_EQUIP` |
| 1529 | UnlockHeadListReq | Client → Server | `handleUnlockHeadList` (`characters.go:1386`) | — |
| 1530 | UnlockHeadListRsp | Server → Client | None (sent by `handleUnlockHeadList`, `characters.go:1391`) | `status`, `heads:uint32[]` |
| 1641 | UpdateTeamReq | Client → Server | `handleUpdateTeam` (`characters.go:520`) | `char1` / `char2` / `char3`: `uint32` |
| 1642 | UpdateTeamRsp | Server → Client | None (sent by `handleUpdateTeam`, `characters.go:532`) | `status` |
| 1650 | OutfitPresetUpdateNotice | Server → Client | None (sent by `notifyOutfitPresetUpdate`, `characters.go:1239`) | `chars:message[]` (`characterId`, `outfitPresets`) |
| 1657 | OutfitPresetUpdateReq | Client → Server | `handleOutfitPresetUpdate` (`characters.go:1124`) | `charId:uint32`, `preset:message` (`presetIndex`, etc.) |
| 1658 | OutfitPresetUpdateRsp | Server → Client | None (sent by `handleOutfitPresetUpdate`, `characters.go:1158`) | `status`, `charId:uint32`, `preset:message` |
| 1659 | OutfitPresetSwitchReq | Client → Server | `handleOutfitPresetSwitch` (`characters.go:1167`) | `charId:uint32`, `usePresetIndex:uint32` |
| 1660 | OutfitPresetSwitchRsp | Server → Client | None (sent by `handleOutfitPresetSwitch`, `characters.go:1187`) | `status`, `charId:uint32`, `usePresetIndex:uint32` |
| 1661 | OutfitHideSwitchReq | Client → Server | `handleOutfitHideSwitch` (`characters.go:1196`) | `charId:uint32`, `hideInfo:message` |
| 1662 | OutfitHideSwitchRsp | Server → Client | None (sent by `handleOutfitHideSwitch`, `characters.go:1225`) | `status`, `charId:uint32`, `hideInfo:message` |
| 2128 | CharacterBpBuyNotice | Server → Client | None (sent by `notifyCharacterUnlockPayment`, `characters.go:333`; called from `shop.go:250`) | `status`, `characterId:uint32` |

### 3.2 Equipment Block (`equipment.go`, 20 opcodes)

| MsgID | Message name | Direction | Handler | Core fields and units |
| --- | --- | --- | --- | --- |
| 1401 | GetWeaponReq | Client → Server | `handleGetWeapon` (`equipment.go:562`) | `startIndex:uint32`, `endIndex:uint32`; `weaponSystemType:enum` is present in the request but not read by the handler |
| 1402 | GetWeaponRsp | Server → Client | None (sent by `handleGetWeapon`, `equipment.go:579`) | `status`, `weapons:message[]`, `totalNum:uint32`, `endIndex:uint32` |
| 1403 | GetArmorReq | Client → Server | `handleGetArmor` (`equipment.go:587`) | `startIndex:uint32`, `endIndex:uint32` |
| 1404 | GetArmorRsp | Server → Client | None (sent by `handleGetArmor`, `equipment.go:602`) | `status`, `armors:message[]`, `totalNum:uint32`, `endIndex:uint32` |
| 1405 | GetPosterReq | Client → Server | `handleGetPoster` (`equipment.go:610`) | `startIndex:uint32`, `endIndex:uint32` |
| 1406 | GetPosterRsp | Server → Client | None (sent by `handleGetPoster`, `equipment.go:625`) | `status`, `posters:message[]`, `totalNum:uint32`, `endIndex:uint32` |
| 1415 | GetAllCharacterEquipReq | Client → Server | `handleGetAllCharacterEquip` (`equipment.go:633`) | — |
| 1416 | GetAllCharacterEquipRsp | Server → Client | None (sent by `handleGetAllCharacterEquip`, `equipment.go:655`) | `status`, `items:message[]` |
| 1417 | CharacterEquipUpdateReq | Client → Server | `handleCharacterEquipUpdate` (`equipment.go:1011`) | `charId:uint32`, `equipmentPreset:message`; a change to the character currently shown in the scene is followed by a `SceneActionType_UPDATE_EQUIP` broadcast (`equipment.go:1141`) |
| 1418 | CharacterEquipUpdateRsp | Server → Client | None (sent by `handleCharacterEquipUpdate`, `equipment.go:1100`) | `status`, `character:message[]`, `items:message[]` |
| 1419 | CharacterEquipPresetSwitchReq | Client → Server | `handleCharacterEquipPresetSwitch` (`equipment.go:1108`) | `charId:uint32`, `presetIndex:uint32`; after the switch the new preset weapon's `wearer_id` is synchronized and `SceneActionType_UPDATE_EQUIP` is broadcast (`equipment.go:1147`) |
| 1420 | CharacterEquipPresetSwitchRsp | Server → Client | None (sent by `handleCharacterEquipPresetSwitch`, `equipment.go:1142`) | `status`, `presetIndex:uint32`, `items:message[]` |
| 1421 | PosterStarUpReq | Client → Server | `handlePosterStarUp` (`equipment.go:962`) | `posterInstanceId:uint32`, `costPosterInstanceId:uint32[]` |
| 1422 | PosterStarUpRsp | Server → Client | None (sent by `handlePosterStarUp`, `equipment.go:1002`) | `status`, `posterInstanceId:uint32`, `costPosterInstanceId:uint32[]`, `star:uint32`, `character:message[]` |
| 1427 | LockEquipReq | Client → Server | `handleLockEquip` (`equipment.go:661`) | `instanceId:uint32`; `equipType:enum` is present in the request but not read by the handler |
| 1428 | LockEquipRsp | Server → Client | None (sent by `handleLockEquip`, `equipment.go:681`) | `status` |
| 1961 | WeaponStrengthReq | Client → Server | `handleWeaponStrength` (`equipment.go:838`) | `weaponInstanceId:uint32` |
| 1962 | WeaponStrengthRsp | Server → Client | None (sent by `handleWeaponStrength`, `equipment.go:893`) | `status`, `weaponInstanceId:uint32`, `strengthLevel:uint32` |
| 1963 | ArmorStrengthReq | Client → Server | `handleArmorStrength` (`equipment.go:900`) | `armorInstanceId:uint32` |
| 1964 | ArmorStrengthRsp | Server → Client | None (sent by `handleArmorStrength`, `equipment.go:955`) | `status`, `armorInstanceId:uint32`, `strengthLevel:uint32` |

### 3.3 Dye Block (`outfit_dye.go`, 12 opcodes)

| MsgID | Message name | Direction | Handler | Core fields and units |
| --- | --- | --- | --- | --- |
| 1006 | PlayerMainDataRsp | Server → Client | None (filled in at `engine.go:1372-1373`) | `unSaveOutfitDyeScheme:message`, `totalGuaranteeDyeNum:uint32` |
| 1400 | PackNotice | Server → Client | None (sent after a successful save, `outfit_dye.go:501`) | `items:message[]` (`buildSinglePackItemWithDye`) |
| 1645 | OutfitDyeUnlockIndexReq | Client → Server | `handleOutfitDyeUnlockIndex` (`outfit_dye.go:269`) | `outfitId:uint32`, `index:uint32` |
| 1646 | OutfitDyeUnlockIndexRsp | Server → Client | None (sent by `handleOutfitDyeUnlockIndex`, `outfit_dye.go:311`) | `status` |
| 1647 | OutfitDyeReq | Client → Server | `handleOutfitDye` (`outfit_dye.go:387`) | `outfitId:uint32`, `pos:uint32`, `schemeIndex:uint32`, `addRateColorIndex:uint32`, `specifyColor:message` (`red` / `green` / `blue`); `uvy:float` is present in the request but not read by the handler |
| 1648 | OutfitDyeRsp | Server → Client | None (sent by `handleOutfitDye`, `outfit_dye.go:442`) | `status`, `outfitId:uint32`, `posColor:message`, `totalGuaranteeDyeNum:uint32` |
| 1651 | OutfitColorantSelectReq | Client → Server | `handleOutfitColorantSelect` (`outfit_dye.go:331`) | `colorantItemId:uint32`; `outfitId:uint32` is present in the request but not read by the handler |
| 1652 | OutfitColorantSelectRsp | Server → Client | None (sent by `handleOutfitColorantSelect`, `outfit_dye.go:346`) | `status`, `param:message` (`pictureId:uint32`, `params:float64[64]`, `uvy:float`, `isDye:bool`) |
| 1653 | OutfitRandomColorReq | Client → Server | `handleOutfitRandomColor` (`outfit_dye.go:357`) | `outfitId:uint32`, `uvy` (read as an integer via `readUint32Field` and used as `addRate`) |
| 1654 | OutfitRandomColorRsp | Server → Client | None (sent by `handleOutfitRandomColor`, `outfit_dye.go:380`) | `status`, `outfitId:uint32`, `posColor:message` |
| 1655 | OutFitDyeSaveReq | Client → Server | `handleOutFitDyeSave` (`outfit_dye.go:450`) | `outfitId:uint32`, `schemeIndex:uint32`, `pos:uint32`, `isSaveDyeResult:bool` |
| 1656 | OutFitDyeSaveRsp | Server → Client | None (sent by `handleOutFitDyeSave`, `outfit_dye.go:493`) | `status`, `schemeIndex:uint32`, `posColor:message`, `items:message[]`, `isSaveDyeResult:bool` |

The handlers for 1701 / 1702 / 1703 / 1704 (inscription) and 1957 / 1958 (disassemble) are at `combat_world_ext.go:788`, `combat_world_ext.go:854`, and `combat_world_ext.go:1146`; they are not part of the opcode tables of these three files

## 4. Configuration Table Dependencies

| Table name | Primary key | Purpose | Behavior when missing |
| --- | --- | --- | --- |
| `Character.Level` | Row key `GrowthLevelID`, subrow `LevelInfo.Level` | Take `NeedExp` as the single-level requirement and `ExpToCoin` as the coin ratio, `gamedata/gamedata.go:2142-2155`, `characters.go:919-950` | A missing row stops leveling and keeps the experience on the current level, `characters.go:919-950` |
| `Character.CharacterStar` | `StarInfo.Star`, row key `StarEffectID` (falling back to `charID` when absent) | `charStarCost` reads `ItemNum` and the maximum `Star`, `characters.go:824-858` | Fall back to `count = 1` and `maxStar = 6`, `characters.go:824-832` |
| `Character.Character` | `ID` | Default clothing / hairstyle / hat / accessory / skills, `StarEffectID`, `RepeatItemID`, `DefaultWeaponID`, `characters.go:194-207`, `characters.go:833-840`, `characters.go:863-874`, `equipment.go:364-371` | Appearance falls back to `DefaultStarterClothesID` / `DefaultStarterHairID`; `charRepeatItemID` returns 0, making star up return `StatusCode_CFG_NOT_FOUND`, `characters.go:911-915` |
| `Character.LevelRule` | `Characters.RuleID` → `LevelRules`; tier fields `TopLevel` / `TopMaxLevel` / `Needs` | `InitialMaxLevel` and `BreakTiers`, `gamedata/gamedata.go:1911-1936` | Initial cap falls back to 20, `characters.go:227-232`; for 1041 with no matching tier, return OK without changing the cap, `characters.go:760-767` |
| `Spell.SpellInfo` | `skillID`, subrow `SpellConfigureItems.Level` | `charSkillMaterials` takes `CostID` by current level, `characters.go:956-982` | Returns nil when the level does not match; 1036 returns `StatusCode_CFG_NOT_FOUND`, `characters.go:977-979`, `characters.go:1078-1082` |
| `Spell.SpellLevelUpInfo` | `CostID`, with parallel arrays of `ItemID` / `Num` in subrows `SpellLevelUpInfoItem` | Resolve skill level up materials and coins, `characters.go:983-1005` | Returns nil when the table or row is missing; 1036 returns `StatusCode_CFG_NOT_FOUND` |
| `Item.Item` | `ID`, filtered by `NewBagItemTag == 19` | Experience book tiers take `RelateID` as the per-book experience in `CharacterLevelUpNeedItem` order, `gamedata/gamedata.go:2222-2249`, `characters.go:842-880` | Missing tiers fall back to ascending item IDs and per-book experience falls back to `defaultCharBookExp = 1000`, `characters.go:41`, `characters.go:805-840` |
| `Weapon.WeaponStrengthen` | `cfgID`, subrow `Level`, material fields `WeaponStrengthNeedItem.NeedItemID` / `NeedItemCount` | `weaponStrengthCost` takes the cost by target level, `equipment.go:730-755`, `equipment.go:706-725` | When the config is missing, `ok = false` and 1962 returns `StatusCode_CFG_NOT_FOUND`, `equipment.go:861-869` |
| `Armor.ArmorStrengthen` | `cfgID`, subrow `Level`, material fields `ArmorStrengthNeedItem.NeedItemID` / `NeedItemCount` | `armorStrengthCost` takes the cost by target level, `equipment.go:760-785` | When the config is missing, `ok = false` and 1964 returns `StatusCode_CFG_NOT_FOUND`, `equipment.go:923-931` |
| `Weapon.Weapon` / `Armor.Armor` | `ID` | `RollSpellGroupID` / `ArmorPropertyID`, `Durability`, `WeaponType`, `equipment.go:790-823`, `equipment.go:253-257`, `equipment.go:384-386` | When the strengthen group ID is unavailable (0), strengthen returns `StatusCode_CFG_NOT_FOUND` |
| `DyeStuff.DyeData` | `ID`, with `ColorR` / `ColorG` / `ColorB` in 0..255 and `NewDyeType` 1 marking a fixed colorant | `dyeTableColor` / `dyeTableFixedColor` / `dyeTableColors` provide the row color and the real palette, `outfit_dye.go:114-164`, `outfit_dye.go:252-275` | When the table is absent or out of range, `dyeRandomColor` falls back to deterministic formulas such as `(index*37 + addRate*11) % 256`, `outfit_dye.go:282-296` |
| `GlobalConfig` | Keys `Fashion_ColoringPlan_Count` and `Fashion_ColoringPlan_Price` (values parsed as `item ID:quantity`) plus `Fashion_DyeStuff_Num` (pity count) | `dyeUnlockConfigFor` takes the scheme cap and per-unlock price, and `dyeGuaranteeThresholdFor` takes the pity count, `outfit_dye.go:23-45`, `outfit_dye.go:322-335`, `outfit_dye.go:391-414` | When the table, key, or value is invalid, fall back to cap 13, item 401, per-index pricing, and 5 pity dyes, `outfit_dye.go:39-45`, `outfit_dye.go:397-406` |
| `Inscription.Inscription.InscriptionGroupInfo` | Inscription ID (resolved via `itemDetailInscriptionID`) | `inscriptionLevel` clamps the persisted level to the configured level tier, `combat_world_ext.go:279-342` | When the config is missing, keep the persisted level or fall back to 1, `combat_world_ext.go:324-329` |
| `Weapon.WeaponProperty` / `Weapon.WeaponDisassemble`, `Armor.ArmorProperty` / `Armor.ArmorDisassemble` | `DisassembleID` (matched by level range against `MinLevel` / `MaxLevel`) | Disassemble reward chain, `combat_world_ext.go:995-1107` | Returns nil and logs when any link is missing, `combat_world_ext.go:1027-1041`, `combat_world_ext.go:1092-1106` |

`GlobalConfig` is a bare-named table appearing in the source (`outfit_dye.go:351`); `GlobalInt` takes the first integer, and `GlobalInts` splits on colons or commas (`gamedata/gamedata.go:1184-1215`)

## 5. Key Call Chains and State Machines

All of the following chains are entered through `switch msgID` in `engine.go` (`engine.go:437-1049`)

### 5.1 Character Level Up and Breakthrough

| Step | Action | Source location |
| --- | --- | --- |
| 1 | 1039 / 1041 are dispatched via `OnPacket` to `handleCharacterLevelUp` / `handleCharacterLevelBreak` | `engine.go:454`, `engine.go:456` |
| 2 | Character ID must be non-zero and present in the save; otherwise return `StatusCode_CFG_NOT_FOUND` | `characters.go:569-583`, `characters.go:728-742` |
| 3 | For level up, when `level >= maxLevel`, return current values with OK; breakthrough requires `tier.TopLevel == ch.MaxLevel` and `ch.Level >= ch.MaxLevel`, and returns current values with OK when no tier matches | `characters.go:587-592`, `characters.go:749-767` |
| 4 | Level up maps `nums[i]` onto tier i, accumulates total experience from each tier `RelateID`, then settles level by level against `NeedExp` and stops at `MaxLevel` or the sheet top | `characters.go:805-840`, `characters.go:919-950` |
| 5 | Materials are aggregated by `consumeCharMaterials`, balances are checked, then `ConsumeItem` is called item by item; insufficient balance returns `StatusCode_ITEM_NOT_ENOUGH`, and the cost covers per-tier book counts plus coins converted through `ExpToCoin` | `characters.go:130-153`, `characters.go:881-917` |
| 6 | Re-read the character save; for breakthrough, re-check the tier with `stillValid`; after writing, call `saveCharacters` and return 1040 / 1042 | `characters.go:619-636`, `characters.go:777-814` |
| 7 | On a successful level up, 1044 is sent separately; its payload carries only the changed characters, with `level` / `exp` as absolute values | `characters.go:648`, `characters.go:656-670` |

```mermaid
graph TD
    char_req[1039 or 1041 request] --> engine_route[engine.go 454 or 456]
    engine_route --> char_handler[handleCharacterLevelUp 536 or handleCharacterLevelBreak 719]
    char_handler --> cap_gate{Level and tier validation}
    cap_gate -->|Upgrade below cap or breakthrough tier matches| mat_consume[consumeCharMaterials 116]
    cap_gate -->|Cap reached or no matching tier| cap_rsp[1040 or 1042 return current values]
    mat_consume --> mat_gate{Balance sufficient and deduction succeeds}
    mat_gate -->|No| short_rsp[ITEM_NOT_ENOUGH]
    mat_gate -->|Yes| save_state[After saveCharacters 367, return 1040 or 1042]
```

### 5.2 Skill Level Up Material and Coin Deduction

| Step | Action | Source location |
| --- | --- | --- |
| 1 | 1035 enters `handleCharacterSkillLevelUp`, which reads `char_id` / `skill_id` | `engine.go:450`, `characters.go:1036-1051` |
| 2 | `charOwnsSkill` checks that the skill is among the character's `SpellIDs` / `ExSpellIDs` / `HandSpellID`; when `curLv >= defaultSkillMaxLevel` (20), return the current level with OK | `characters.go:1011-1034`, `characters.go:1066-1077` |
| 3 | `charSkillMaterials` takes `CostID` from `Spell.SpellInfo`, then resolves `ItemID` / `Num` from `Spell.SpellLevelUpInfo`; when config is missing, 1036 returns `StatusCode_CFG_NOT_FOUND`, and `CostID == 0` returns empty materials | `characters.go:956-1006`, `characters.go:1078-1082` |
| 4 | `consumeCharMaterials` aggregates balances first, then deducts item by item; insufficient materials or coins return `StatusCode_ITEM_NOT_ENOUGH` and the skill level stays unchanged | `characters.go:1083-1086`, `characters.go:116-139` |
| 5 | Re-read the character, increment `ch.Skills[skillID]++`, persist it, and return `skillLevel` and `items` in 1036; when items are consumed, `ConsumeItem` sends 1400 separately | `characters.go:1088-1121`, `inventory.go:634-643` |

The test `TestCharacterSkillUpDeductsMaterialsAndNotifies` preloads material `1101:1` and coins `101:1250`, then asserts both are reduced to zero, the skill level increases by one, and 1400 is received (`characters_test.go:414-468`)

### 5.3 Weapon and Armor Strengthen

| Step | Action | Source location |
| --- | --- | --- |
| 1 | 1961 / 1963 enter `handleWeaponStrength` / `handleArmorStrength`; the request carries only the instance ID | `engine.go:762`, `engine.go:764`, `equipment.go:838-841`, `equipment.go:900-903` |
| 2 | Find the weapon or armor by instance ID in the equipment bag; if not found, return `StatusCode_CFG_NOT_FOUND` | `equipment.go:843-859`, `equipment.go:905-921` |
| 3 | Take the strengthen group from static tables: `weaponStrengthConfigID` returns `RollSpellGroupID * 100`, and `armorStrengthConfigID` returns `ArmorPropertyID` | `equipment.go:790-804`, `equipment.go:809-823` |
| 4 | Read `WeaponStrengthNeedItem` / `ArmorStrengthNeedItem` by group and `curLv + 1`; a missing config returns `StatusCode_CFG_NOT_FOUND` | `equipment.go:730-755`, `equipment.go:760-785`, `equipment.go:861-870`, `equipment.go:923-932` |
| 5 | `consumeStrengthCosts` calls `ConsumeItem` item by item; if any item is insufficient or any call fails, return `StatusCode_ITEM_NOT_ENOUGH` without raising the level | `equipment.go:828-836`, `equipment.go:871-878`, `equipment.go:933-940` |
| 6 | Re-read the bag, increment `StrengthLevel++`, call `saveEquipBag`, and return the new `strengthLevel` in 1962 / 1964 | `equipment.go:880-897`, `equipment.go:942-959` |

### 5.4 Equipment Disassemble (Weapons and Modules)

The disassemble handler is not in these three files, but it directly rewrites `EquipBagState`, `CharacterState`, and inscription state

| Step | Action | Source location |
| --- | --- | --- |
| 1 | 1957 enters `handleEquipDisassemble`, which reads the two `uint32` arrays `weaponIds` / `armorIds` | `engine.go:758`, `combat_world_ext.go:1146-1163` |
| 2 | Validate that the request is non-empty, has no duplicates, instances exist, and `IsLock == false`; if any check fails, the whole order returns `StatusCode_PARTIAL_EQUIP_DISASSEMBLE_FAILED` | `combat_world_ext.go:1186-1215`, `combat_world_ext.go:1319-1324` |
| 3 | Weapons calculate rewards via `WeaponPropertyID → WeaponProperty.WeaponPropertyGroupInfo → DisassembleID → WeaponDisassembleItem`; armor/modules via `ArmorPropertyID → ArmorPropertyGroupInfo → ArmorDisassembleItem` | `combat_world_ext.go:995-1042`, `combat_world_ext.go:1044-1107` |
| 4 | Remove instances from `bag.Weapons` / `bag.Armors` and call `saveEquipBag` | `combat_world_ext.go:1217-1251` |
| 5 | Clear the `weapon` / `armorId` and the appearance instance IDs corresponding to `toolAppearanceSlots` in each character's `EquipmentPresets`, then call `saveCharacters` | `combat_world_ext.go:1253-1300`, `equipment.go:172-185` |
| 6 | Delete `WeaponInscriptions` / `InscriptionLevels` for disassembled weapons and call `saveWorldExt` | `combat_world_ext.go:1302-1315` |
| 7 | After `grantConfigRewards` grants rewards, return 1958, with the `character` field rebuilt by `buildPlayerCharactersProto` | `combat_world_ext.go:1325-1345`, `characters.go:479-494` |

### 5.5 Inscriptions

| Step | Action | Source location |
| --- | --- | --- |
| 1 | 1701 / 1703 enter `handleWeaponInscriptionInlaid` / `handleWeaponInscriptionRemove` | `engine.go:650`, `engine.go:652`, `combat_world_ext.go:788`, `combat_world_ext.go:854` |
| 2 | When inlaying, read `loadWorldExt` and `loadEquipBag` in the same critical section; when replacing an inscription, first set `InscriptionLevels[wid]` to 0, then write `WeaponInscriptions[wid]` and compute the level with `inscriptionLevel` | `combat_world_ext.go:794-805`, `combat_world_ext.go:322-342` |
| 3 | On removal, `delete` both maps and then call `saveWorldExt` | `combat_world_ext.go:859-864` |
| 4 | 1702 fills `inscription1` by weapon instance and assembles `inscriptions` and `items` (`itemTag` is `EBagItemTag_Inscription`); 1704 returns only the instance ID | `combat_world_ext.go:807-851`, `combat_world_ext.go:866-869` |

### 5.6 Dye Scheme Selection, Dyeing, and Saving

| Step | Action | Source location |
| --- | --- | --- |
| 1 | 1645 takes `outfitId` / `index`, and `dyeUnlockConfigFor` reads the cap and unit price; `index > cfg.maxIndex` returns `StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK`, and an already-unlocked index returns `StatusCode_OUTFIT_SCHEME_INDEX_HAS_UNLOCKED` | `outfit_dye.go:376-390`, `outfit_dye.go:346-369` |
| 2 | Scheme 0 is free; others deduct `cfg.itemID` according to `cfg.cost`, falling back to per-index charging when the table is absent or config is invalid; a deduction failure returns `StatusCode_ITEM_NOT_ENOUGH` without persisting | `outfit_dye.go:391-406` |
| 3 | On success, re-read the state under `invMu`, write `UnlockedSchemes[outfitID][index] = true`, and persist it | `outfit_dye.go:407-416` |
| 4 | 1651 writes `SelectedColorant` and persists it, while `generateSwirlParams` generates texture IDs 1..4 and 64 floating-point parameters, sent with 1652 | `outfit_dye.go:438-461`, `outfit_dye.go:421-436` |
| 5 | 1647 resolves the color by semantics: a present `specifyColor` uses the specified RGB (pure black included), a fixed colorant uses its `DyeStuff.DyeData` row color, and an ordinary colorant draws from the palette or the deterministic fallback | `outfit_dye.go:499-532` |
| 6 | `GuaranteeCount >= Fashion_DyeStuff_Num` is checked first: when it holds the counter resets and that dye yields the palette entry the user selected, otherwise the counter increments; pity only overrides the random branch, so specified and fixed colors stay unchanged; write `PendingColor` / `PendingColors` and return `totalGuaranteeDyeNum` in 1648, converged into 0..threshold by `clampDyePity` | `outfit_dye.go:559-590`, `outfit_dye.go:644` |
| 7 | When `isSaveDyeResult == true`, 1655 verifies the scheme is unlocked, writes `Schemes[outfitID][schemeIdx]`, overwrites or appends the color by `pos`, deletes the corresponding `PendingColors` entry, and clears `PendingColor` as needed | `outfit_dye.go:564-614` |
| 8 | After a successful 1656, 1400 (carrying `buildSinglePackItemWithDye`), the full 1650 snapshot, and the 1208 scene update are sent separately | `outfit_dye.go:610-624`, `characters.go:1239`, `characters.go:1356` |

2561 dye copying hands the photo dye scheme in the request to `applyCopiedDyeScheme`, which writes `Schemes` and clears the pending colors of the same scheme, so relogin and 1006 rebuild return the copied colors (`outfit_dye.go:206-244`, `photo_share.go:932-984`)

### 5.7 Legacy Migration of the Dye Pity Counter

After the pity threshold moved from a hardcoded 10 to `Fashion_DyeStuff_Num` (currently 5), a legacy archive may still hold 6..10, which would push the client "n/5" gauge out of range if forwarded as is

| Step | Action | Source location |
| --- | --- | --- |
| 1 | The login self-check `repairLoginStateOnLoad` calls `migrateDyePityOnLogin` right after the challenge star migration | `player_selfheal.go:180-185` |
| 2 | The migration reads the current threshold and the dye archive under `invMu`; a counter within the threshold returns immediately without writing | `outfit_dye.go:387-396` |
| 3 | A counter above the threshold becomes 0 and is persisted through `saveDyeState`, with an English `migrate dye pity` log line | `outfit_dye.go:393-396` |
| 4 | On a repeated login the counter is already within the threshold, so the migration changes nothing and stays idempotent | `outfit_dye.go:392-394` |
| 5 | Both the 1006 and 1648 downloads pass through `clampDyePity`, so a path that skipped the migration still never sends an out-of-range value | `outfit_dye.go:363-377`, `outfit_dye.go:644` |

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as store
    C->>E: 1651 OutfitColorantSelectReq
    E->>S: saveDyeState SelectedColorant
    E-->>C: 1652 pictureId and 64 params
    C->>E: 1647 OutfitDyeReq
    E->>S: saveDyeState PendingColor and GuaranteeCount
    E-->>C: 1648 posColor and totalGuaranteeDyeNum
    C->>E: 1655 OutFitDyeSaveReq
    E->>S: saveDyeState Schemes and clear Pending
    E-->>C: 1656 status and posColor
    E-->>C: 1400 PackNotice
```

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Lock Objects and Usage Scope

| Lock | Protected objects | Usage points |
| --- | --- | --- |
| `e.invMu` | Critical section for read-modify-write of character saves, equipment bags, dye state, and inventory balances | `characters.go:576-585`, `characters.go:619-636`, `equipment.go:483-537`, `equipment.go:1049-1098`, `outfit_dye.go:407-416`, `outfit_dye.go:572-614` |
| `e.playerLocks` sharded lock | Serializes progression chains for the same player, indexed by `pid & 63` | `lock_seq.go:20-22`, `lock_seq.go:34-43`, `lock_seq.go:88-103` |
| `invMu` inside `ConsumeItem` | Balance check and persistence for a single deduction | `inventory.go:616-630` |

Character level up, breakthrough, star up, and skill level up hold `lockPlayer(pid)`, while other equipment and dye handlers use only `invMu` (`characters.go:574-575`, `characters.go:733-734`, `characters.go:891-892`, `characters.go:1053-1054`)

### 6.2 Lock Ordering

| Order | Operation | Evidence |
| --- | --- | --- |
| 1 | `lockPlayer(pid)` → `invMu.Lock()` → read the save to get current values → `invMu.Unlock()` | `characters.go:574-585`, `characters.go:733-742` |
| 2 | Call `ConsumeItem` **without holding** `invMu`; it takes the lock itself to deduct | `characters.go:768-776`, `inventory.go:616` |
| 3 | Call `invMu.Lock()` again → re-read the save → re-check conditions → write state and save → `invMu.Unlock()` → `defer unlockPlayer(pid)` | `characters.go:619-636`, `characters.go:777-801`, `characters.go:922-933` |
| 4 | Chains using only `invMu`: lock → read state → modify → save → unlock, with deduction placed before locking | `equipment.go:843-891`, `outfit_dye.go:391-416` |

`ensureDefaultEquipment` takes `invMu` internally, so callers need to release that lock before entering (`equipment.go:306-322`, `equipment.go:568-572`); `GrantItem` is called only after `invMu` is released (`inventory.go:665-685`)

### 6.3 Invariants

| Invariant | Implementation |
| --- | --- |
| A character ID in a request does not create a character out of thin air | The four progression entry points first check `roster[charID]`; on a miss they return `StatusCode_CFG_NOT_FOUND`, `characters.go:578-583`, `characters.go:737-742`, `characters.go:895-900`, `characters.go:1057-1062` |
| Level after level up does not exceed `MaxLevel` or the sheet top | The loop checks both `maxLevel` and `charMaxSheetLevel`, `characters.go:919-950`, `characters.go:965-970` |
| Current-level remainder does not cross the `uint32` upper bound | Clamped to `^uint32(0)` after settlement, `characters.go:919-950` |
| Star level does not exceed the configured cap | When `star >= cap`, return current values with OK; when the table is missing, cap falls back to 6, `characters.go:824-825`, `characters.go:904-910` |
| Concurrent breakthroughs do not raise the cap twice | Re-read the save after deducting materials; `MaxLevel` is written only when `stillValid` matches the same tier, `characters.go:785-799` |
| Strengthen level increases only after materials are successfully deducted | A deduction failure returns early; `StrengthLevel++` is applied only on the subsequently re-read bag, `equipment.go:871-891` |
| A failed dye-unlock deduction does not write `UnlockedSchemes` | The write happens inside the `status == "StatusCode_OK"` branch, `outfit_dye.go:391-416` |
| A palette cannot be saved to a scheme that is not unlocked | When `saveFlag && (outfitID == 0 || !st.UnlockedSchemes[outfitID][schemeIdx])`, return `StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK`, `outfit_dye.go:580` |
| Instance IDs only increase, and old IDs are not reused | On load, `NextID` is raised to the maximum instance ID, and new instances pre-increment it, `equipment.go:104-137`, `equipment.go:486-488` |
| The login self-check leaves instances referenced by others unchanged | Only an unclaimed instance gains a `wearer_id`, while an instance referenced by another character's preset stays untouched, `player_selfheal.go:157-165` |
| Scene weapon fields carry only config IDs | `sceneWeaponForCharacter` reads `WeaponState.WeaponID` from the active preset instance and falls back to the static default only when the instance is missing; the instance ID never enters `char1.weaponId`, `equipment.go:1157-1184` |

Equipment and dye handlers do not use `lockPlayer` (compare `characters.go:574-575` with `outfit_dye.go:376-419`)

## 7. Associated Tests and Acceptance Commands

The test files are `internal/game/characters_test.go` (package `game_test`, `characters_test.go:6`), `internal/game/equipment_test.go` (`equipment_test.go:6`), and `internal/game/outfit_dye_test.go` (`outfit_dye_test.go:6`); the environment uses a temporary SQLite database and `net.Pipe` sessions, and dye response packets additionally use `DiscardUnknown: false` for strict descriptor round-trip validation (`outfit_dye_test.go:57-87`); no external service or fixed port is needed

| Test function | Verification | Command |
| --- | --- | --- |
| `TestCharacterProgressionRejectsUnowned` | 1039/1041/1037/1035 return `StatusCode_CFG_NOT_FOUND` for ID 0 and unknown characters, and unknown characters are not written to the save | `go test ./internal/game -run TestCharacterProgressionRejectsUnowned -count=1` |
| `TestCharacterLevelUpIncreasesExpAndLevel` | 1039 settles level and current-level remainder from the real sheet, with persisted values matching 1040 | `go test ./internal/game -run TestCharacterLevelUpIncreasesExpAndLevel -count=1` |
| `TestCharacterLevelUpHighTierBookGainsMultipleLevels` | One high-tier book gains multiple levels at once, covering Issue #34 | `go test ./internal/game -run TestCharacterLevelUpHighTierBookGainsMultipleLevels -count=1` |
| `TestCharacterLevelUpMixedBookTiers` | Mixed tiers settle the level exactly and deduct each tier | `go test ./internal/game -run TestCharacterLevelUpMixedBookTiers -count=1` |
| `TestCharacterLevelUpStopsAtMaxLevel` | A request at `MaxLevel` is capped without going past it | `go test ./internal/game -run TestCharacterLevelUpStopsAtMaxLevel -count=1` |
| `TestCharacterLevelUpStopsAtSheetTop` | Leveling stops at the sheet top without reading past it | `go test ./internal/game -run TestCharacterLevelUpStopsAtSheetTop -count=1` |
| `TestCharacterBreakRejectsWhenMaterialsShort` | With insufficient materials, 1042 returns `StatusCode_ITEM_NOT_ENOUGH` and `MaxLevel` stays unchanged | `go test ./internal/game -run TestCharacterBreakRejectsWhenMaterialsShort -count=1` |
| `TestCharacterBreakSucceedsAndPersists` | With sufficient materials, 1042 returns `tier.TopMaxLevel`, the save cap is updated, and materials are reduced to zero | `go test ./internal/game -run TestCharacterBreakSucceedsAndPersists -count=1` |
| `TestCharacterStarUpChecksMaterials` | 1037 rejects when materials are insufficient and the star level stays unchanged; with sufficient materials, the star level increases by one and shards are deducted | `go test ./internal/game -run TestCharacterStarUpChecksMaterials -count=1` |
| `TestCharacterSkillUpChecksMaterials` | An unowned skill is rejected and `Skills` is not written; with insufficient materials, the skill level stays unchanged | `go test ./internal/game -run TestCharacterSkillUpChecksMaterials -count=1` |
| `TestCharacterSkillUpDeductsMaterialsAndNotifies` | 1035 deducts `1101:1` and coins `101:1250`, increments the skill level, persists it, and receives 1400 | `go test ./internal/game -run TestCharacterSkillUpDeductsMaterialsAndNotifies -count=1` |
| `TestCharacterSkillUpRejectsWhenMaterialsShort2` | When only materials are preloaded but coins are insufficient, 1036 returns `StatusCode_ITEM_NOT_ENOUGH` and deducts nothing | `go test ./internal/game -run TestCharacterSkillUpRejectsWhenMaterialsShort2 -count=1` |
| `TestEquipmentStrengthRejectsMissingInstance` | 1961/1963 return `StatusCode_CFG_NOT_FOUND` for non-existent instances | `go test ./internal/game -run TestEquipmentStrengthRejectsMissingInstance -count=1` |
| `TestEquipmentStrengthRejectsInsufficientMaterial` | With insufficient materials, 1962/1964 return `StatusCode_ITEM_NOT_ENOUGH` and the bag's level and strengthen level stay unchanged | `go test ./internal/game -run TestEquipmentStrengthRejectsInsufficientMaterial -count=1` |
| `TestEquipmentStrengthPersistsAndKeepsInstanceLevel` | After a successful strengthen via 1961/1963, `strengthLevel=1` and the original `Level=5` is preserved and persisted | `go test ./internal/game -run TestEquipmentStrengthPersistsAndKeepsInstanceLevel -count=1` |
| `TestOutfitDyeUnlockPersists` | 1645 unlock persists; a repeated unlock returns `StatusCode_OUTFIT_SCHEME_INDEX_HAS_UNLOCKED`; insufficient balance does not persist; an out-of-range index returns `StatusCode_OUTFIT_SCHEME_INDEX_NOT_UNLOCK` | `go test ./internal/game -run TestOutfitDyeUnlockPersists -count=1` |
| `TestOutfitDyeSchemeSave` | After dyeing with 1647 and saving with 1655, `Schemes[5001][1]` is persisted and `PendingColor` is cleared | `go test ./internal/game -run TestOutfitDyeSchemeSave -count=1` |
| `TestOutfitDyeDescriptorRoundTrip` | All fields of 1645–1656 and 1006 round-trip through strict descriptor encoding with no field dropped | `go test ./internal/game -run TestOutfitDyeDescriptorRoundTrip -count=1` |
| `TestOutfitDyeTableDrivenColors` | 1653 takes colors from `DyeStuff.DyeData`, the guarantee count fills to the configured number, and the next dye resets it and yields the selected entry | `go test ./internal/game -run TestOutfitDyeTableDrivenColors -count=1` |
| `TestOutfitDyeUnlockFollowsGlobalConfig` | Unlock item and unit price come from `GlobalConfig`; after two deductions the balance is zero, and exceeding the cap is rejected | `go test ./internal/game -run TestOutfitDyeUnlockFollowsGlobalConfig -count=1` |
| `TestOutfitDyeUnlockDefaultSchemeFree` | When the config is effective, scheme 0 deducts no items and still writes the unlock flag | `go test ./internal/game -run TestOutfitDyeUnlockDefaultSchemeFree -count=1` |
| `TestOutfitDyeUnlockFallbackWithoutTables` | Without the table, item 401 is charged by index; after unlocking index 3 the balance is 17, and index 14 is rejected | `go test ./internal/game -run TestOutfitDyeUnlockFallbackWithoutTables -count=1` |
| `TestOutfitDyeUnlockFallbackOnMissingKeys` | When the table exists but both keys are deleted, it likewise falls back to charging item 401 by index, and index 14 is rejected | `go test ./internal/game -run TestOutfitDyeUnlockFallbackOnMissingKeys -count=1` |
| `TestOutfitDyeFixedColorantDeterministic` | Fixed colorants 402/403/404 return their row color in both 1653 and 1647 without `specifyColor` | `go test ./internal/game -run TestOutfitDyeFixedColorantDeterministic -count=1` |
| `TestOutfitDyeSpecifiedColorOverridesRandomAndPity` | A specified color (pure black included) wins over random and pity, and the guaranteed dye still returns it while resetting the counter | `go test ./internal/game -run TestOutfitDyeSpecifiedColorOverridesRandomAndPity -count=1` |
| `TestOutfitDyeGuaranteeUsesConfiguredThreshold` | The pity count comes from `Fashion_DyeStuff_Num`, and with 3 the fourth dye triggers pity | `go test ./internal/game -run TestOutfitDyeGuaranteeUsesConfiguredThreshold -count=1` |
| `TestOutfitDyeGuaranteeFallsBackWithoutKey` | A missing config key falls back to 5 pity dyes, matching the client gauge default | `go test ./internal/game -run TestOutfitDyeGuaranteeFallsBackWithoutKey -count=1` |
| `TestOutfitDyeReplyNeverExceedsThreshold` | A legacy out-of-range counter never pushes `totalGuaranteeDyeNum` in a 1648 reply past the threshold | `go test ./internal/game -run TestOutfitDyeReplyNeverExceedsThreshold -count=1` |
| `TestMigrateDyePityOnLoginResetsOutOfRange` | Legacy counters 6, 9, and 10 migrate to 0 while 0, 3, and 5 stay, and the change is persisted | `go test ./internal/game -run TestMigrateDyePityOnLoginResetsOutOfRange -count=1` |
| `TestMigrateDyePityOnLoginIdempotent` | A repeated migration leaves the converged counter untouched, and an in-range value is not reset | `go test ./internal/game -run TestMigrateDyePityOnLoginIdempotent -count=1` |
| `TestDyePityDownloadStaysWithinThreshold` | The `totalGuaranteeDyeNum` sent by 1006 never exceeds the threshold for any legacy value | `go test ./internal/game -run TestDyePityDownloadStaysWithinThreshold -count=1` |
| `TestRepairPlayerDataOnLoginMigratesDyePity` | The login self-check entry `repairPlayerDataOnLogin` really wires the pity migration | `go test ./internal/game -run TestRepairPlayerDataOnLoginMigratesDyePity -count=1` |
| `TestPlayerMainData1006MigratesLegacyDyePity` | A legacy 9 goes through the 1005 login migration, and the 1006 `totalGuaranteeDyeNum` is 0 or omitted instead of out of range | `go test ./internal/game -run TestPlayerMainData1006MigratesLegacyDyePity -count=1` |
| `TestOutfitDyeRandomColorantKeepsPaletteDraw` | An ordinary colorant still draws from the real palette when `specifyColor` is absent | `go test ./internal/game -run TestOutfitDyeRandomColorantKeepsPaletteDraw -count=1` |
| `TestOutfitDyeBoundaryInputs` | Out-of-range components clamp to 255, an empty `specifyColor` means pure black, and an unknown colorant without tables falls back to a deterministic value | `go test ./internal/game -run TestOutfitDyeBoundaryInputs -count=1` |

The cross-file chains in sections 5.4 and 5.5 have the following additional acceptance points:

| Test function | Verification | Command |
| --- | --- | --- |
| `TestWorldExtInscriptionLevelUsesPersistedAndConfig` | Inscription level is clamped by the persisted value and configured tier | `go test ./internal/game -run TestWorldExtInscriptionLevelUsesPersistedAndConfig -count=1` |
| `TestEquipDisassembleRemovesInstancesAndBlocksReplay` | 1957 actually removes instances, and repeated requests grant no further rewards | `go test ./internal/game -run TestEquipDisassembleRemovesInstancesAndBlocksReplay -count=1` |
| `TestEquipDisassembleRejectsLockedInstance` | A locked instance causes the whole disassemble order to be rejected | `go test ./internal/game -run TestEquipDisassembleRejectsLockedInstance -count=1` |
| `TestEquipDisassembleGrantsConfiguredWeaponRewards` | Weapon disassemble grants rewards according to `WeaponDisassemble` config | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredWeaponRewards -count=1` |
| `TestEquipDisassembleGrantsConfiguredArmorRewards` | Armor/module disassemble grants rewards according to `ArmorDisassemble` config | `go test ./internal/game -run TestEquipDisassembleGrantsConfiguredArmorRewards -count=1` |
| `TestEquipDisassembleClearsInscription` | Disassembling a weapon clears its inscription records | `go test ./internal/game -run TestEquipDisassembleClearsInscription -count=1` |
| `TestEquipDisassembleWornWeaponDoesNotResurrect` | After disassembling an equipped weapon, character preset and appearance references do not resurrect | `go test ./internal/game -run TestEquipDisassembleWornWeaponDoesNotResurrect -count=1` |
| `TestEquipDisassembleRejectsLockedInstanceWithTables` | With real tables loaded, a locked instance still causes disassemble to be rejected | `go test ./internal/game -run TestEquipDisassembleRejectsLockedInstanceWithTables -count=1` |
| `TestRepairPlayerDataOnLoginAlignsWeaponReferences` | A preset pointing to a missing or foreign instance is rewritten to the character's worn weapon, an unclaimed instance gains a `wearer_id`, and instances claimed by others stay untouched | `go test ./internal/game -run TestRepairPlayerDataOnLoginAlignsWeaponReferences -count=1` |
| `TestSceneWeaponSnapshotUsesEquippedConfig` | `char1.weaponId` / `weaponStar` in 1016 and 1208 ENTER reflect the real equipped weapon instead of the starter weapon (`scene_weapon_sync_test.go:107-144`) | `go test ./internal/game -run TestSceneWeaponSnapshotUsesEquippedConfig -count=1` |
| `TestEquipUpdateBroadcastsEquippedWeapon` | After a 1417 weapon change, channel peers receive the new config ID, star, and `SceneActionType_UPDATE_EQUIP`, and the wearer relation is persisted (`scene_weapon_sync_test.go:146-187`) | `go test ./internal/game -run TestEquipUpdateBroadcastsEquippedWeapon -count=1` |
| `TestEquipPresetSwitchBroadcastsEquippedWeapon` | After a 1419 preset switch, the new weapon is broadcast and `wearer_id` moves to the new preset instance (`scene_weapon_sync_test.go:189-229`) | `go test ./internal/game -run TestEquipPresetSwitchBroadcastsEquippedWeapon -count=1` |
| `TestEquipUpdateSkipsNonActiveCharacterBroadcast` | Updating a non-active character replies only with 1418 and broadcasts no scene appearance change (`scene_weapon_sync_test.go:231-249`) | `go test ./internal/game -run TestEquipUpdateSkipsNonActiveCharacterBroadcast -count=1` |
