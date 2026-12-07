# Inventory, Shop, and Gacha

> Source files: `internal/game/inventory.go`, `internal/game/shop.go`, `internal/game/gacha.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Inventory balance persistence and query | `inventory.go:211-247` | `loadInventory` / `saveInventory` read and write `player_kv`'s `inventory/items_json` |
| Inventory item detail construction | `inventory.go:249-398`, `inventory.go:540-607` | branch into oneof cases by `ItemTagForID`, distinguishing two constructors: one without instance context and one player-aware |
| Item grant and consume | `inventory.go:612-644`, `inventory.go:649-698`, `inventory.go:703-757` | `ConsumeItem`, `GrantItem`, `GrantItemsBatch` / `grantItemsBatchFiltered` |
| 1400 chunked push | `inventory.go:764-777` | `pushPackNoticeItems`, at most 250 items per frame |
| Selective box, sweep, and teleport | `inventory.go:833-974`, `inventory.go:1118-1195` | `handleItemSweep`, `handleItemUse`, `itemUseChoiceCandidates`, `TeleportWorld` / `TeleportChannel` / `TeleportPlayer` |
| Online sessions and account summaries | `inventory.go:50-209` | `registerOnlineSession`, `kickSession`, `KickPlayer`, `OnlinePlayers`, `ListAccounts` |
| Shop initialization and shelf query | `shop.go:152-246` | `buildShopGridsProto`, `buildShopInitNoticePayload`, `handleShopInfo` |
| Shop purchase | `shop.go:248-424` | `handleShopBuy` performs the purchase-limit check, currency deduction, item delivery, reply, and refresh notification inside the player lock |
| Gacha list, draw, and selective pick | `gacha.go:221-252`, `gacha.go:427-490`, `gacha.go:586-644`, `gacha.go:690-767` | `handleGachaList`, `handleGacha`, `handleGachaFullPick`, `handleOptionalUpPoolItem`, `handleChooseGacha` |
| Gacha history pagination | `gacha.go:646-688` | `handleGachaRecord` filters in reverse order and then slices into pages of 5 entries |

### 1.2 Out of Scope

| Out-of-Scope Item | Basis |
| --- | --- |
| TCP frame unpacking, compression, and connection lifecycle | the three files only receive `netx.Packet` and call `sess.SendJSON`; for unpacking and write-back see `internal/netx/session.go:363-427`, `internal/netx/session.go:326-356` |
| Static table loading | the three files only read the already-constructed `e.tables`; `Gacha.*` / `Shop.*` table loading is in `internal/gamedata/gamedata.go:950-1110` |
| Player-lock and deduplication-window implementation | `lockPlayer` / `unlockPlayer` are defined in `lock_seq.go:88-103`; the three files only call them |
| Account token registration and password verification | `CreateAccount`, `DeleteAccount`, `ChangeAccountPassword` only forward to `e.tokens` (`inventory.go:115-145`) |
| The Generic channel for 2301-2308 | these 8 opcodes are routed by `engine.go:812-819` to `HandleGeneric` (`commerce_generic.go`), outside the three files |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/netx` | sends notifications through `*netx.Session`, without awareness of frame headers or sequence numbers | `inventory.go:635`, `inventory.go:691`, `inventory.go:771`, `shop.go:243`, `gacha.go:248` |
| `internal/gamedata` | reads indexes of `Tables` such as `Gachas`, `Shops`, `ShopGrids`, `ShopPools`, `Items`, `Characters` | `shop.go:153-164`, `shop.go:197`, `gacha.go:444`, `gacha.go:329` |
| `internal/store` | persists through `store.Store`'s `GetArchiveKV` / `SetArchiveKV`; when `e.store == nil`, nothing is persisted | `inventory.go:216`, `inventory.go:246`, `shop.go:71`, `shop.go:149`, `gacha.go:114`, `gacha.go:168` |
| `internal/game`'s `characters.go`, `progression.go`, `equipment.go` | character unlocks, payment markers, and equipment instances are provided by these files; the three files only call them | `inventory.go:678`, `inventory.go:685`, `shop.go:337-338`, `shop.go:352`, `gacha.go:312` |

## 2. Core Data Structures and Persistence

### 2.1 Storage Keys and Value Shapes

| Data | namespace | key | Value Shape | Read/Write Functions | Basis |
| --- | --- | --- | --- | --- | --- |
| Inventory balance | `inventory` | `items_json` | `map[string]int64` JSON with decimal item IDs as keys; converted in memory to `map[uint32]int64`; only entries with `num > 0` are written | `loadInventory` / `saveInventory` | `inventory.go:23-26`, `inventory.go:211-247` |
| Shop purchase counts | `shop` | `buy_counts_json` | `map[string]uint32` JSON; permanent grids use `shop:grid`, while periodic grids append a `d`/`w`/`m` cycle marker | `loadShopBuyCounts` / `saveShopBuyCounts` | `shop.go:21-24`, `shop.go:66-150` |
| Banner progress | `gacha` | `state_v2_json` | `[]GachaBannerState` JSON, indexed by `GachaID` after loading | `loadGachaStates` / `saveGachaStates` | `gacha.go:21-22`, `gacha.go:109-142` |
| Gacha history | `gacha` | `history_json` | `[]GachaRecordEntry` JSON, truncated to the last 500 entries on save | `loadGachaHistory` / `saveGachaHistory` | `gacha.go:23`, `gacha.go:144-169` |
| Cross-gender fashion phial | `buffs` | `cross_gender_fashion_json` | `fashionPhialState` JSON whose `Buffs[]` carries `itemId`, `buffId`, `targetSex`, and an `expiresAt` millisecond timestamp | `loadFashionPhialBuffs` / `saveFashionPhialBuffsLocked` | `fashion_phial.go:20-39` |

`shopCountKey(shopID, gridID, period)` returns `fmt.Sprintf("%d:%d", shopID, gridID)` for a permanent grid and appends the server-calendar key from `shopPeriodKey` for a periodic grid; reading a legacy count with no cycle migrates it into the current cycle and persists immediately, so the next cycle no longer matches the old count (`shop.go:26-54`, `shop.go:66-115`)

### 2.2 Key Fields

| Structure | Key Fields | Persistence | Basis |
| --- | --- | --- | --- |
| `GachaBannerState` | `GachaID`, `GachaTimes`, `Guarantee`, `HasFullPick`, `OptionalUp`, `OptionalValue`, `ChoosePoolID`, all with `json` tags | `state_v2_json`, indexed by `GachaID` | `gacha.go:52-60`, `gacha.go:120-123` |
| `GachaRecordEntry` | `GachaID`, `ItemID`, `GachaTime` (a 10-digit Unix timestamp in seconds from `time.Now().Unix()`) | `history_json`, at most 500 entries | `gacha.go:65-69`, `gacha.go:467-477`, `gacha.go:161-163` |
| `GachaDef` | `MaxTimes`, `Method1ID`, `Method1Count`, `ConsumeItem1ID/Num`, `Method2Count`, `ConsumeItem2ID/Num`, `OpeningTime`, `ClosingTime`, `OptionalNum`, `OptionalPoolID`, `BigGuaranteePoolID`, `CharacterID1/2/3` | static table, not written to `player_kv` | `gamedata/gamedata.go:124-145`, `gamedata/gamedata.go:951-981` |
| `ShopDef` | `ID`, `GridID`, `ShopType`, where `ShopType` is loaded by `NewShopType` | static table, not written to `player_kv` | `gamedata/gamedata.go:158-162`, `gamedata/gamedata.go:1044-1048` |
| `ShopGridDef` | `GridID`, `Index`, `FirstBuyShopPool`, `ShopPoolID`, `BuyMaxCount` (a negative value means no purchase limit), `RefreshType` (2 daily, 3 weekly, 4 monthly) | static table, not written to `player_kv` | `gamedata/gamedata.go:167-179`, `shop.go:282-286` |
| `ShopPoolItemDef` | `ItemID`, `ItemNum`, `Index`, `AddItemID`, `AddItemNum`, `CurrencyID`, `Price` (0 means free) | static table, not written to `player_kv` | `gamedata/gamedata.go:184-192`, `shop.go:365-404` |
| `OnlinePlayerInfo` | `SessionID`, `PlayerID`, `PlayerName`, `SceneID`, `ChannelID`, `RemoteAddr` | not persisted, taken from online sessions | `inventory.go:31-38`, `inventory.go:191-209` |
| `AccountSummary` | `UID`, `Username`, `HasPassword`, `Online` | not persisted; online state is looked up via `onlineByPID` | `inventory.go:43-48`, `inventory.go:150-168` |
| `SceneSummary` / `ItemSummary` | `ID`, `SceneName`, `DisplayName`, `AreaID` / `ID`, `Name`, `Tag`, `Quality` | not persisted, from static tables or built-in fallbacks | `inventory.go:979-994`, `inventory.go:999-1116` |

### 2.3 Null Values and Non-Persistence Boundaries

| Condition | Behavior | Basis |
| --- | --- | --- |
| `e.store == nil` or `pid == 0` | inventory returns an empty map, shop counts return an empty map, banner progress returns an empty map, gacha history returns nil, and write functions return nil | `inventory.go:213-215`, `inventory.go:233-235`, `shop.go:31-33`, `shop.go:43-45`, `gacha.go:111-113`, `gacha.go:130-132`, `gacha.go:145-147`, `gacha.go:158-160` |
| `json.Unmarshal` failure | inventory and banner progress return empty collections; shop counts discard the corrupt JSON and return an empty map, with the next purchase writing a valid shape | `inventory.go:221-223`, `shop.go:77-80`, `gacha.go:119-126` |
| for `GrantItem`, `playerID == 0`, `itemID == 0`, or `count <= 0` | returns an error; nothing is persisted | `inventory.go:650-658` |
| for `ConsumeItem`, `count > cur` | returns `false`; the inventory map is unchanged | `inventory.go:619-622` |

## 3. Protocol and Entry Point List

### 3.1 Inventory Opcodes

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1355 | ItemSweepReq | Client → Server | `e.handleItemSweep(sess, pkt)` (`engine.go:750`) | `item_id:uint32`, `count:uint32`; `count == 0` or `> 9999` returns `StatusCode_BAD_REQ` (`inventory.go:841-847`, `inventory.go:831`) |
| 1356 | ItemSweepRsp | Server → Client | `handleItemSweep` (`inventory.go:886-889`) | `status:enum`, `rewards:ItemDetail[]` |
| 1400 | PackNotice | Server → Client | `pushPackNoticeItems` / `GrantItem` / `ConsumeItem` (`inventory.go:764-777`, `inventory.go:691-696`, `inventory.go:635-642`) | `items:ItemDetail[]`, at most 250 items per frame, with `tempPackMaxSize` fixed at `50` |
| 1959 | ItemUseReq | Client → Server | `e.handleItemUse(sess, pkt)` (`engine.go:760`) | `itemId:uint32`, `num:uint32`; `num == 0` is treated as 1; `chooseItemId:uint32` (`inventory.go:895-900`) |
| 1960 | ItemUseRsp | Server → Client | `handleItemUse` (`inventory.go:909-941`) | `status:enum`, `items:ItemDetail[]` |
| 1880 | PlayerBuffNotice | Server → Client | `notifyFashionPhialUpdate` / `expireFashionPhials` (`fashion_phial.go:257-279`, `fashion_phial.go:434-446`) | `status:enum`, `player_buffs:PlayerBuff[]`; the `GLOBAL` entry's `buffLst[]` carries `buffId:uint32` and `endTime:int64` as Unix seconds |
| 1010 | PlayerOfflineRsp | Server → Client | `kickSession` (`inventory.go:82-85`) | `status:StatusCode_OK`, `reason:string` |
| 1202 | ChangeSceneChannelRsp | Server → Client | `TeleportPlayer` (`inventory.go:1187-1192`) | `scene_id:uint32`, `channel_id:uint32`, `channel_label:uint32` |
| 1208 | ServerSceneSyncDataNotice | Server → Client | `scenes.BroadcastSceneAction` (`scene.go:648`, called by `inventory.go:79-81`, `inventory.go:1175-1177`) | `data[].serverData[].action_type` is `SceneActionType_LEAVE` |

### 3.2 Shop Opcodes

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1675 | ShopInfoReq | Client → Server | `e.handleShopInfo(sess, pkt)` (`engine.go:823`) | `shopId:uint32` (`shop.go:235`) |
| 1676 | ShopInfoRsp | Server → Client | `handleShopInfo` (`shop.go:241-245`) | `status:enum`, `shopId:uint32`, `grids:ShopGrid[]` |
| 1677 | ShopBuyReq | Client → Server | `e.handleShopBuy(sess, pkt)` (`engine.go:825`) | `shopId:uint32`, `gridId:uint32`, `buyTimes:uint32`; `buyTimes == 0` is treated as 1 (`shop.go:255-260`) |
| 1678 | ShopBuyRsp | Server → Client | `handleShopBuy` (`shop.go:340-352`, `shop.go:408-421`) | `status:enum`, `shopId:uint32`, `grids:ShopGrid`, `items:ItemDetail[]` |
| 1680 | ShopRefreshNotice | Server → Client | `handleShopBuy` (`shop.go:353`, `shop.go:423`) | `status:StatusCode_OK`, `shopId:uint32[]` |
| 1706 | ShopInitNotice | Server → Client | `buildShopInitNoticePayload` (`shop.go:207-230`, called by the login burst) | `status:enum`, `playerShop:Shop[]`; this field is omitted when the table is empty (`shop.go:209-211`) |
| 2128 | CharacterBpBuyNotice | Server → Client | `notifyCharacterUnlockPayment` (`characters.go:333`, called by `shop.go:352`) | `characterId:uint32`; emitted only on the `ShopType == 7` branch |

2301-2308 are the following 4 request/response pairs, handled by `HandleGeneric` at `engine.go:812-819`, located in `commerce_generic.go`; they are not part of the shop purchase chain in the three files

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 2301 | GenericGameAReq | Client → Server | `HandleGeneric` (`engine.go:812-813`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2302 | GenericGameARsp | Server → Client | `HandleGeneric` (`engine.go:812-813`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2303 | GenericGameBReq | Client → Server | `HandleGeneric` (`engine.go:814-815`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2304 | GenericGameBRsp | Server → Client | `HandleGeneric` (`engine.go:814-815`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2305 | GenericSceneAReq | Client → Server | `HandleGeneric` (`engine.go:816-817`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2306 | GenericSceneARsp | Server → Client | `HandleGeneric` (`engine.go:816-817`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2307 | GenericSceneBReq | Client → Server | `HandleGeneric` (`engine.go:818-819`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |
| 2308 | GenericSceneBRsp | Server → Client | `HandleGeneric` (`engine.go:818-819`) | `generic_msg_id:uint32`, `params:CommonParam[]`, `param_map:message` |

### 3.3 Gacha Opcodes

| MsgID | Message Name | Direction | Handler | Key Fields and Units |
| --- | --- | --- | --- | --- |
| 1443 | GachaListReq | Client → Server | `e.handleGachaList(sess, pkt)` (`engine.go:558`) | the handler does not read request fields (`gacha.go:221-224`) |
| 1444 | GachaListRsp | Server → Client | `handleGachaList` (`gacha.go:248-251`) | `status:enum`, `gachas:GachaInfo[]`, including only those with `isBannerActive` true |
| 1445 | GachaReq | Client → Server | `e.handleGacha(sess, pkt)` (`engine.go:560`) | `gachaId:uint32`, `isSingle:bool` (`gacha.go:430-431`) |
| 1446 | GachaRsp | Server → Client | `handleGacha` (`gacha.go:485-489`, `gacha.go:441-462`) | `status:enum`, `items:ItemDetail[]`, `info:GachaInfo` |
| 1447 | GachaFullPickReq | Client → Server | `e.handleGachaFullPick(sess, pkt)` (`engine.go:562`) | `gachaId:uint32`, `itemId:uint32` (`gacha.go:589-590`) |
| 1448 | GachaFullPickRsp | Server → Client | `handleGachaFullPick` (`gacha.go:598-643`) | `status:enum`, `item:ItemDetail[]` |
| 1449 | GachaRecordReq | Client → Server | `e.handleGachaRecord(sess, pkt)` (`engine.go:564`) | `gachaId:uint32`; `page:uint32` equal to 0 is treated as 1 (`gacha.go:649-653`) |
| 1450 | GachaRecordRsp | Server → Client | `handleGachaRecord` (`gacha.go:681-687`) | `status:enum`, `gachaId:uint32`, `page:uint32`, `totalPage:uint32`, `records:Record[]`, 5 entries per page (`gacha.go:25`) |
| 2207 | OptionalUpPoolItemReq | Client → Server | `e.handleOptionalUpPoolItem(sess, pkt)` (`engine.go:808`) | `gacha_id:uint32`, `item_id:uint32`, `poo_id:uint32` (`gacha.go:693-695`) |
| 2208 | OptionalUpPoolItemRsp | Server → Client | `handleOptionalUpPoolItem` (`gacha.go:703-741`) | `status:enum`, `info:GachaInfo` |
| 4543 | ChooseGachaReq | Client → Server | `e.handleChooseGacha(sess, pkt)` (`engine.go:948`) | `gacha_id:uint32`, `choose_gacha_pool:uint32` (`gacha.go:747-748`) |
| 4544 | ChooseGachaRsp | Server → Client | `handleChooseGacha` (`gacha.go:762-766`) | `status:enum`, `gacha_id:uint32`, `choose_gacha_pool:uint32` |

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `Gacha.Info` | row `ID` | loads `GachaDef`; `handleGacha` reads `MaxTimes`, `Method1ID`, `ConsumeItem1ID/Num`, `Method2Count`, `ConsumeItem2ID/Num` from it (`gamedata/gamedata.go:951-981`, `gacha.go:444-456`) | when `e.tables == nil` or `Gachas[gachaID]` does not exist, 1446 returns `StatusCode_GACHA_TYPE_NOT_EXIST` with no charge (`gacha.go:440-448`) |
| `Gacha.Pool` | row `ID`, subfield `Items[].FreeGachaPoolID` | `GachaPoolLinks[Method1ID]`, used by `pickGachaItem` to get candidates and by 2207 to validate `poo_id` (`gamedata/gamedata.go:984-1005`, `gacha.go:408`, `gacha.go:715`) | when the linked pool is empty, `pickGachaItem` returns constant `107` and quality `3` (`gacha.go:424`); when `poo_id` is not in the link set, 2208 returns `StatusCode_GACHA_TYPE_NOT_EXIST` (`gacha.go:721-724`) |
| `Gacha.RewardPool` | row `ID`, subfield `Items[].ItemID` | `GachaRewardPools`, used for the SSR big pity pool, non-SSR candidates, and the selective whitelist (`gamedata/gamedata.go:1008-1034`, `gacha.go:329-340`, `gacha.go:394`, `gacha.go:411`) | when the big pity pool is empty, fall back to the character item of `CharacterID1` (`gacha.go:398-404`); when the selective whitelist has no match, 1448 returns `StatusCode_GACHA_ITEM_NOT_EXIST` (`gacha.go:618-623`) |
| `Shop.Info` | row `ID` | `Shops[shopID]` provides `GridID` and `ShopType`; `shopCurrencyID` reads the first entry of the `ItemIDs` list (`gamedata/gamedata.go:1039-1052`, `shop.go:153`, `shop.go:297`, `shop.go:429-450`) | when `Shops[shopID]` does not exist, `buildShopGridsProto` returns nil (`shop.go:153-156`) and `shopCurrencyID` returns 0 (`shop.go:430-432`) |
| `Shop.Grid` | row `ID`, subfield `Items[].GridID` | `ShopGrids[shop.GridID]` provides `Index`, `FirstBuyShopPool`, `ShopPoolID`, `BuyMaxCount`, `RefreshType` (`gamedata/gamedata.go:1055-1092`, `shop.go:157-161`, `shop.go:269-275`) | when `gridID` has no match, 1678 returns `StatusCode_SHOP_GRID_BUY_NUM_LIMIT` (`shop.go:278-281`) |
| `Shop.Pool` | row `ID`, subfield `Items[].Index` | `ShopPools[poolID]`; `shopPoolIndex` and `FindShopPoolItem` get `ItemID`, `Price`, `CurrencyID`, `AddItemID`, and `Price == 0` means free (`shop.go:189-205`, `shop.go:313`, `shop.go:358-365`) | when the pool or index has no match, 1678 returns `StatusCode_SHOP_GRID_BUY_NUM_LIMIT` (`shop.go:290-294`, `shop.go:358-363`) |
| `GlobalConfig.Config` | field `Key` | `GlobalInts(key)` reads additional rewards such as `Gacha_Poster_Quality{q}_Reward` (`gamedata/gamedata.go:1217-1227`, `gamedata/gamedata.go:1199-1215`, `gacha.go:267-276`) | when the key is missing, the value is not exactly 2 positive integers, or it exceeds the `uint32` range, fall back to the built-in default (`gacha.go:267-275`, `gacha_bonus_test.go:125-153`) |
| `Item.Item` | item `ID` | `ItemTagForID` determines the oneof branch of 1400 and the login push filter (`inventory.go:313`, `inventory.go:544`, `inventory.go:819`, `gacha.go:498`, `gamedata/gamedata.go:783`) | when `e.tables == nil`, an empty tag takes the `baseItem` branch (`inventory.go:311-315`, `inventory.go:389-394`), and `itemDetailPushSafe` returns false (`inventory.go:816-818`) |
| `GlobalBuff.GlobalBuff` | global buff `ID` | resolves the fashion buff by `NewGlobalBuffDefineType`: `FashionBecomeFemale(1)` is 481 and `FashionBecomeMale(2)` is 491 (`gamedata/fashion_phial.go:131-152`, `gamedata/fashion_phial.go:74-129`) | when the sheet is absent, the client-confirmed 481/491 IDs are used as fallback; when both definitions are absent the phial takes no effect (`gamedata/fashion_phial.go:39-43`, `gamedata/fashion_phial.go:104-114`) |
| `Character.Character` | character `ID` | `Characters` is used for character unlocks, the selective whitelist, and full-star determination (`inventory.go:468`, `inventory.go:676`, `gacha.go:299-306`, `gacha.go:345-351`) | when the character key has no match, `gachaLegalItems` uses `charID` directly as the item ID (`gacha.go:349-351`), and `gachaCharacterIsFullStar` returns false (`gacha.go:305-307`) |
| `Character.LevelRule` | character `ID` | `charStarCost` reads the star-level cap (`characters.go:824`, `gamedata/gamedata.go:1940-1960`) | when `maxStar == 0`, `gachaCharacterIsFullStar` returns false (`gacha.go:312-314`) |
| `Weapon.Weapon`, `Armor.Armor`, `Poster.Poster`, `Inscription.Inscription`, `Treasure.Treasure`, `Pet.Pet` | config primary key or `ItemID` | `itemDetailWeaponID` and similar resolve details; `itemDetailPushSafe` filters instance-dependent tags (`inventory.go:407-529`, `inventory.go:815-825`) | on resolution failure, log and return only `mainItem` (`inventory.go:336-388`) |
| `QuickObtaining.QuickObtaining` | item `ID`, tier `PlayerLevel` | `QuickRewardNum` is used by 1355 to compute per-sweep output and stamina cost (`gamedata/gamedata.go:1528-1540`, `gamedata/gamedata.go:1543-1564`) | when `ok == false` or `perSweep == 0`, 1356 returns `StatusCode_CFG_NOT_FOUND` (`inventory.go:857-866`) |
| `GiftBag.GiftBag`, `TreasureBox.TreasureBox`, `Reward.RewardPool` | item `ID` / pool `ID` | `GiftBagRewards`, `TreasureBoxes`, `PoolRewards` are used by 1959 for box opening and candidate pools (`gamedata/gamedata.go:1885-1886`, `gamedata/gamedata.go:1330`, `gamedata/gamedata.go:1865-1866`, `inventory.go:920`, `inventory.go:964-969`) | when both candidate sets are empty, `itemUseChoiceCandidates` returns `ok == false`, and requests with `chooseItemId != 0` return `StatusCode_CFG_NOT_FOUND` (`inventory.go:905-914`, `inventory.go:970-973`) |

## 5. Key Call Chains and State Machines

### 5.1 Shop Purchase: Check Purchase Limit → Deduct Currency → Deliver Items → Reply and Notify

Inside `lockPlayer`, `handleShopBuy` reads the purchase counts and locates the current-cycle count entry by `shopCountKey`; when `BuyMaxCount >= 0`, it checks whether `prevBought + buyTimes` exceeds the limit (`shop.go:263-286`). `shopPoolIndex` first tries to match `grid.Index`, then falls back to the first non-zero index in the pool (`shop.go:189-205`). An item with `Price == 0` skips currency deduction but is still delivered and counted against the limit; `GrantItem` emits 1400 internally, so 1400 precedes 1678; 1678 precedes 1680, so the client closes the confirmation dialog before refreshing the shelf (`shop.go:365-421`)

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as Store
    C->>E: 1677 ShopBuyReq
    E->>S: loadShopBuyCounts
    E->>E: Check BuyMaxCount and shopPoolIndex inside lockPlayer
    E->>S: ConsumeItem deducts currency
    E->>S: GrantItem persists
    E-->>C: 1400 PackNotice
    E->>S: saveShopBuyCounts
    E-->>C: 1678 ShopBuyRsp
    E-->>C: 1680 ShopRefreshNotice
```

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `engine.go:825` dispatches to `handleShopBuy` by opcode | `engine.go:825-826` |
| 2 | `lockPlayer(pid)` and `defer unlockPlayer(pid)` | `shop.go:264-265` |
| 3 | `loadShopBuyCounts` reads JSON and migrates legacy cycle keys; `shopBuyState` gets `prevBought` | `shop.go:66-139`, `shop.go:280-281` |
| 4 | look up `gridDef`, check `BuyMaxCount` and `shopPoolIndex`; on failure return `shopStatusBuyLimit` | `shop.go:267-294` |
| 5 | when `ShopType == 7`, take the MASTER unlock branch; otherwise `FindShopPoolItem` gets the product | `shop.go:296-358` |
| 6 | when `Price > 0`, `ConsumeItem` deducts currency; on failure return `statusItemNotEnough` with no delivery and no count change | `shop.go:311-330`, `shop.go:365-386` |
| 7 | `GrantItem` delivers items; `buildPackItemForPlayer` constructs 1678's `items` from player instances | `shop.go:387-404`, `inventory.go:540-607` |
| 8 | after `saveShopBuyCounts`, send 1678 first, then 1680 | `shop.go:404-423` |

### 5.2 Gacha: Charge, Pity Progression, Reward Delivery, and Gacha History Persistence

`handleGacha` first confirms inside the player lock that the banner exists and `isBannerActive` is true, then charges according to `gachaDrawCost`; on charge failure it does not advance pity, write gacha history, or deliver items (`gacha.go:433-465`). Each `pickGachaItem` call first increments `GachaTimes` and decrements `Guarantee` by 1; when `Guarantee == 0` or `rand.Intn(100) < 3`, it takes the SSR branch to pick an item and resets `Guarantee` to `gachaCap(def)`

```mermaid
graph TD
    A[1445 GachaReq] --> B[lockPlayer inside handleGacha]
    B --> C{banner exists and isBannerActive}
    C -->|No| D[1446 StatusCode_GACHA_TYPE_NOT_EXIST]
    C -->|Yes| E[gachaDrawCost and ConsumeItem]
    E -->|Failure| F[1446 StatusCode_ITEM_NOT_ENOUGH]
    E -->|Success| G[pickGachaItem]
    G --> H{Guarantee is zero or rand.Intn 100 is less than 3}
    H -->|Yes| I[Reset Guarantee and pick item by OptionalUp, big pity pool, or CharacterID1]
    H -->|No| J[Pick item and quality from Method1ID linked-pool candidates]
    I --> K[grantAndBuildGachaResult]
    J --> K
    K --> L[Reply 1446 after saveGachaStates and saveGachaHistory]
```

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `engine.go:560` dispatches to `handleGacha`; reads `gachaId` and `isSingle` | `gacha.go:427-431` |
| 2 | `lockPlayer(pid)`, checks `e.tables`, `Gachas[gachaID]`, `isBannerActive` | `gacha.go:435-454` |
| 3 | `gachaDrawCost` gets the draw count and cost; `ConsumeItem` when `costItemID != 0 && costNum > 0` | `gacha.go:365-379`, `gacha.go:456-465` |
| 4 | call `pickGachaItem` `drawCount` times in a loop, appending `GachaRecordEntry` | `gacha.go:470-479` |
| 5 | `grantAndBuildGachaResult` constructs the main item and `extras` by tag | `gacha.go:495-584` |
| 6 | `saveGachaStates`, `saveGachaHistory`, reply 1446 | `gacha.go:481-489` |

`gachaCap(def)` returns `def.MaxTimes` preferentially, or `gachaPityLimit = 60` when it is 0 (`gacha.go:24`, `gacha.go:174-179`). `gachaStateFor` initializes `Guarantee` to `gachaCap(def)` for a banner with no prior draws (`gacha.go:184-193`). `isBannerActive` returns false when `MaxTimes > 0 && GachaTimes >= MaxTimes`; `OpeningTime` / `ClosingTime` are evaluated with `time.ParseInLocation(layout, ..., now.Location())` (`gacha.go:200-219`)

### 5.3 1400 Construction and Chunking

| Entry Point | Behavior | Source Location |
| --- | --- | --- |
| `buildPackNoticeItems` / `buildPackNoticeItemsForPlayer` | collect IDs with `num > 0` and sort ascending; the latter first calls `loadDyeState` and then constructs each item | `inventory.go:249-274`, `outfit_dye.go:74` |
| `buildSinglePackItemWithDye` | outfits use `outfit` + `dyeSchemes`; weapons/armor/posters/inscriptions/treasure maps/pets resolve details by tag, returning only `mainItem` on resolution failure; the rest use `baseItem` | `inventory.go:310-398` |
| `buildPackItemForPlayer` | when the player is known, scan persisted instances in reverse tag order and include `instanceId` on a match; otherwise fall back to the constructor without instance context | `inventory.go:540-607` |
| `ConsumeItem` | after a successful deduction, if the player is online, send a single 1400 frame carrying the item's new balance `newTotal` | `inventory.go:634-642` |
| `GrantItem` | after persistence, unlock characters and grant equipment instances as needed; single 1400 frame when online | `inventory.go:665-697` |
| `grantItemsBatchFiltered` | after a single persistence pass, trim the push list by `pushAllowed`; call `pushPackNoticeItems` when online | `inventory.go:712-757` |
| `pushPackNoticeItems` | `packNoticeChunk = 250`; chunk by `items[start:end]`, with the same `status` and `tempPackMaxSize = 50` in every frame | `inventory.go:764-777` |

When `items` is empty, `pushPackNoticeItems` sends no frames; callers that need to preserve the login sequence send an empty frame themselves (`inventory.go:760-763`)

### 5.4 Selective Box, Full Pick, and UP Selection

| Request | Key Checks | Writes on Success | Source Location |
| --- | --- | --- | --- |
| 1959 `ItemUseReq` | when `chooseItemId != 0`, it must be in the `itemUseChoiceCandidates` set; rewards are expanded only after `ConsumeItem` succeeds | `GrantItem` each item and reply 1960 | `inventory.go:892-942` |
| 1447 `GachaFullPickReq` | when `HasFullPick` is true, return `gachaStatusAlreadyPick`; when `GachaTimes == 0`, return `gachaStatusFullPickAbsent`; when `itemID` is not in `gachaLegalItems(def, true)`, return `gachaStatusItemNotExist`; when `OptionalValue >= OptionalNum`, return `gachaStatusAlreadyPick` | `HasFullPick = true`, `OptionalValue++`, reply 1448 | `gacha.go:586-644` |
| 2207 `OptionalUpPoolItemReq` | `itemID` must be in `gachaLegalItems(def, false)`; when `poo_id != 0`, it must be in `GachaPoolLinks[def.Method1ID]` | `OptionalUp = itemID`, `OptionalValue++`, write `ChoosePoolID` as needed, reply 2208 | `gacha.go:690-742` |
| 4543 `ChooseGachaReq` | reads `gacha_id` and `choose_gacha_pool` | `ChoosePoolID = choosePool`, reply 4544 | `gacha.go:744-767` |

The full-pick whitelist uses `OptionalPoolID`, falling back to `BigGuaranteePoolID` and the items corresponding to `CharacterID1/2/3` when unconfigured; UP selection uses only the latter (`gacha.go:316-354`)

### 5.5 Cross-Gender Fashion Phials

Cross-gender phials are recognized generically by `Item.Item.NewBagItemTag == 29` plus the name family, the family determines the target sex, and the duration comes from the day count in the localized parenthesized suffix, so the 1/3/7/15/30-day tiers share one path (`gamedata/fashion_phial.go:74-129`)

After 1959 deducts the item, the target sex selects `491` (FashionBecomeMale) or `481` (FashionBecomeFemale) from the `GlobalBuff` table, and `itemId`, `buffId`, `targetSex`, and the millisecond `expiresAt` are written to `buffs/cross_gender_fashion_json` before 1880 is pushed; login 1006 rebuilds `player_buffs` from the same state and 1016 mirrors it through `globalBuffIds`; loading an older save re-resolves the real `buffId` from `ItemID`, migrating historical 495 entries to 491 (`inventory.go:939-951`, `engine.go:1415`, `engine.go:1623-1625`, `fashion_phial.go:75-93`)

While a phial for the target direction is effective, `fashionPresetAllowed` permits clothes and hair of that sex; without one, a 1657 save returns `StatusCode_CFG_NOT_FOUND`; the expiry scan removes the stored entry and restores no-longer-allowed opposite-gender clothes and hair to character defaults (`characters.go:1264-1272`, `fashion_phial.go:208-317`)

## 6. Concurrency, Lock Order, and Invariants

| Lock Object | Protected Content | Acquisition Site | Notes |
| --- | --- | --- | --- |
| `e.playerLocks` sharded lock | the same player's shop read-modify-write, gacha charge/pity/history, selective delivery, and UP writes | `lockPlayer` (`lock_seq.go:88-92`) | `handleShopBuy` (`shop.go:156-157`), `handleGacha` (`gacha.go:435-436`), `handleGachaFullPick` (`gacha.go:594-595`), `handleOptionalUpPoolItem` (`gacha.go:699-700`), `handleChooseGacha` (`gacha.go:752-753`), all paired with `defer unlockPlayer` |
| `e.invMu` | read-modify-write and persistence of the inventory `map[uint32]int64` | `inventory.go:616-630`, `inventory.go:665-670`, `inventory.go:716-731` | `ConsumeItem`, `GrantItem`, `grantItemsBatchFiltered` perform `loadInventory` and `saveInventory` inside the lock |
| `e.invMu` (short critical section) | `buildPackItemForPlayer` reads the equipment bag and life/social state | `inventory.go:551-553`, `inventory.go:566-568`, `inventory.go:581-583`, `inventory.go:595-597` | the lock is held only during the `loadEquipBag` / `loadLifeSocial` calls; instance scanning happens outside the lock (`equipment.go:104`, `life_pet_social.go:241`) |
| `e.sessionsMu` | registration, deletion, and lookup of `onlineByPID` | `inventory.go:54-57`, `inventory.go:99-104`, `inventory.go:174-178`, `inventory.go:182-185`, `inventory.go:192-206` | write locks are used for registration and deletion; read locks for lookup and snapshots |

Lock order: the shop and gacha paths first take the default `playerLocks` shard, then call `ConsumeItem` / `GrantItem` within its critical section to take `invMu` (`shop.go:156`, `shop.go:225`, `shop.go:290`, `gacha.go:435`, `gacha.go:458`); the listed paths take `playerLocks` before `invMu`

| Invariant | Implementation |
| --- | --- |
| A failed charge delivers no items and does not change purchase counts | when `ConsumeItem` returns `false`, reply immediately and return (`shop.go:226-229`, `shop.go:278-283`) |
| A failed charge does not advance pity or write gacha history | `gacha.go:459-464` replies immediately and returns; `loadGachaHistory` runs after it |
| An empty product does not consume a purchase-limit slot | reject when `entry.ItemID == 0` or the pool index does not match (`shop.go:256-262`) |
| Selective items can only come from the candidate pools | `itemUseChoiceCandidates` and `gachaLegalItems` constrain 1959 and 1448/2207 respectively (`inventory.go:905-914`, `gacha.go:618-623`, `gacha.go:707-711`) |
| Gacha history is capped at 500 entries | `saveGachaHistory` truncates to the last 500 entries before writing JSON (`gacha.go:161-163`) |
| 1400 carries at most 250 items per frame | `pushPackNoticeItems` slices by `packNoticeChunk = 250` (`inventory.go:765-776`) |
| On a repeated login for the same account, the old session is kicked | `registerOnlineSession` calls `kickSession` when `prev != nil && prev != sess` (`inventory.go:59-65`) |

`lockPlayer` takes the lock on the default `playerLocks` shard (`lock_seq.go:88-92`)

## 7. Related Tests and Acceptance Commands

Test files: `inventory_test.go` (package `game`), `shop_buy_reply_test.go` (package `game_test`), `shop_memorial_unlock_test.go` (package `game_test`), `shop_free_gift_test.go` (package `game_test`), `gacha_bonus_test.go` (package `game`), `gacha_shop_test.go` (package `game_test`)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestItemUseRejectsIllegalChooseItem` | a `chooseItemId` outside the candidate pool is rejected by 1960; the box and the illegal reward balance remain unchanged (`inventory_test.go:203-239`) | `go test ./internal/game/ -run TestItemUseRejectsIllegalChooseItem -count=1` |
| `TestItemUseInsufficientBalanceRejected` | with insufficient balance, 1959 delivers nothing and returns `StatusCode_ITEM_NOT_ENOUGH` (`inventory_test.go:244-261`) | `go test ./internal/game/ -run TestItemUseInsufficientBalanceRejected -count=1` |
| `TestFashionPhialUsePersistsAndRestoresOnLogin` | Roseheart use deducts the item, persists phial state, pushes 1880 and 1016 `globalBuffIds`, and restores the effective state through 1006 after relogin (`fashion_phial_test.go:61-136`) | `go test ./internal/game/ -run TestFashionPhialUsePersistsAndRestoresOnLogin -count=1` |
| `TestFashionPhialExpiryRestoresDefaultOutfit` | expiry removes the phial, clears `player_buffs`, and restores opposite-gender clothes and hair to character defaults (`fashion_phial_test.go:158-220`) | `go test ./internal/game/ -run TestFashionPhialExpiryRestoresDefaultOutfit -count=1` |
| `TestFashionPhialDirectionRestrictsPreset` | a phial for the opposite direction does not permit cross-gender clothes or hair (`fashion_phial_test.go:222-250`) | `go test ./internal/game/ -run TestFashionPhialDirectionRestrictsPreset -count=1` |
| `TestKickSessionReleasesWorldInteractions` | `kickSession` releases the seat, broadcasts `SceneActionType_LEAVE`, sends 1010, and then closes the session (`inventory_test.go:298-350`) | `go test ./internal/game/ -run TestKickSessionReleasesWorldInteractions -count=1` |
| `TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh` | for a weapon purchase, 1678 carries a real `instanceId`, and 1678 precedes 1680 (`shop_buy_reply_test.go:68-122`) | `go test ./internal/game/ -run TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh -count=1` |
| `TestShopBuyReplyUsesFirstBuyPool` | the first-purchase reply's `poolId` matches the first-buy pool that actually delivered the items (`shop_buy_reply_test.go:127-160`) | `go test ./internal/game/ -run TestShopBuyReplyUsesFirstBuyPool -count=1` |
| `TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice` | a successful `ShopType == 7` purchase pushes 2128, persists `is_unlock_payment` and `char_achieve_paid`, and 1480 reads the unlock state (`shop_memorial_unlock_test.go:22-122`) | `go test ./internal/game/ -run TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice -count=1` |
| `TestGachaPosterBonusFollowsGlobalConfig` | poster bonus rewards are granted by the `Gacha_Poster_Quality{q}_Reward` tier; missing keys and invalid values fall back to defaults (`gacha_bonus_test.go:103-153`) | `go test ./internal/game/ -run TestGachaPosterBonusFollowsGlobalConfig -count=1` |
| `TestGachaCharacterBonusFollowsGlobalConfig` | character banners read different keys by quality tier and full-star tier; quality 9 is clamped to the top tier (`gacha_bonus_test.go:155-222`) | `go test ./internal/game/ -run TestGachaCharacterBonusFollowsGlobalConfig -count=1` |
| `TestGachaInsufficientBalanceRejectsDraw` | with insufficient balance, 1445 returns 1446 `StatusCode_ITEM_NOT_ENOUGH`, with no charge and no gacha-history write (`gacha_shop_test.go:121-157`) | `go test ./internal/game/ -run TestGachaInsufficientBalanceRejectsDraw -count=1` |
| `TestGachaSingleDrawFreeBannerAndInsufficientPaidBanner` | a paid single draw with insufficient balance is rejected; a free single draw with a zero-cost item ID succeeds (`gacha_shop_test.go:159-206`) | `go test ./internal/game/ -run TestGachaSingleDrawFreeBannerAndInsufficientPaidBanner -count=1` |
| `TestShopInsufficientBalanceRejectsPurchase` | with insufficient balance, 1677 returns 1678 `StatusCode_ITEM_NOT_ENOUGH`, with no delivery and no `buy_counts_json` write (`gacha_shop_test.go:208-282`) | `go test ./internal/game/ -run TestShopInsufficientBalanceRejectsPurchase -count=1` |
| `TestShopBuyMaxCountLimit` | the second purchase of a shelf with `BuyMaxCount == 1` returns `StatusCode_SHOP_GRID_BUY_NUM_LIMIT` (`gacha_shop_test.go:284-311`) | `go test ./internal/game/ -run TestShopBuyMaxCountLimit -count=1` |
| `TestDailyFreeGiftPurchaseAndCrossDayReset` | the first daily free gift purchase delivers the bag, the second purchase in the same cycle is rejected, the next day resets the count, and the bag opens into the configured rewards (`shop_free_gift_test.go:95-160`) | `go test ./internal/game/ -run TestDailyFreeGiftPurchaseAndCrossDayReset -count=1` |
| `TestShopLegacyBuyCountsMigrateAndSelfHeal` | a legacy `400:1` periodic count migrates into the current cycle while preserving a legitimate same-day record, and corrupt JSON is rewritten as valid counts after a purchase (`shop_free_gift_test.go:165-252`) | `go test ./internal/game/ -run TestShopLegacyBuyCountsMigrateAndSelfHeal -count=1` |
| `TestShopWeeklyAndMonthlyLimitsReset` | weekly and monthly limits block and reset on the ISO week and natural month respectively without affecting other cycle types (`shop_free_gift_test.go:270-315`) | `go test ./internal/game/ -run TestShopWeeklyAndMonthlyLimitsReset -count=1` |
| `TestGachaFullPickRejectsDuplicateAndInvalidItem` | items outside the whitelist are rejected; claiming again after the first success returns `StatusCode_GACHA_ALREADY_FULL_PICK` (`gacha_shop_test.go:313-350`) | `go test ./internal/game/ -run TestGachaFullPickRejectsDuplicateAndInvalidItem -count=1` |
| `TestOptionalUpRejectsInvalidItem` | 2207 rejects an `item_id` outside the whitelist and accepts one inside it (`gacha_shop_test.go:352-384`) | `go test ./internal/game/ -run TestOptionalUpRejectsInvalidItem -count=1` |

There are 17 top-level test functions

| Command | Purpose |
| --- | --- |
| `go test ./internal/game/ -v` | run all tests in the package |
| `go test ./internal/game/ -race -v` | run all tests in the package with race detection |

The tests use a temporary SQLite database and `net.Pipe()` sessions (`gacha_shop_test.go:25-41`, `inventory_test.go:43-60`), with no external service or fixed port required
