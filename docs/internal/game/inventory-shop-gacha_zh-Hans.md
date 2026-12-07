# 背包、商店与抽卡

> 覆盖源码：`internal/game/inventory.go`、`internal/game/shop.go`、`internal/game/gacha.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 背包余额持久化与查询 | `inventory.go:211-247` | `loadInventory` / `saveInventory` 读写 `player_kv` 的 `inventory/items_json` |
| 背包道具详情构造 | `inventory.go:249-398`、`inventory.go:540-607` | 按 `ItemTagForID` 分 oneof 分支，区分无实例上下文与玩家感知两种构造器 |
| 道具发放与扣除 | `inventory.go:612-644`、`inventory.go:649-698`、`inventory.go:703-757` | `ConsumeItem`、`GrantItem`、`GrantItemsBatch` / `grantItemsBatchFiltered` |
| 1400 分片推送 | `inventory.go:764-777` | `pushPackNoticeItems` 每帧最多 250 件 |
| 自选箱、扫荡与传送 | `inventory.go:833-974`、`inventory.go:1118-1195` | `handleItemSweep`、`handleItemUse`、`itemUseChoiceCandidates`、`TeleportWorld` / `TeleportChannel` / `TeleportPlayer` |
| 在线会话与账号摘要 | `inventory.go:50-209` | `registerOnlineSession`、`kickSession`、`KickPlayer`、`OnlinePlayers`、`ListAccounts` |
| 商店初始化与货架查询 | `shop.go:152-246` | `buildShopGridsProto`、`buildShopInitNoticePayload`、`handleShopInfo` |
| 商店购买 | `shop.go:248-424` | `handleShopBuy` 在玩家锁内完成限购校验、扣货币、发货、回包与刷新通知 |
| 抽卡列表、抽取与自选 | `gacha.go:221-252`、`gacha.go:427-490`、`gacha.go:586-644`、`gacha.go:690-767` | `handleGachaList`、`handleGacha`、`handleGachaFullPick`、`handleOptionalUpPoolItem`、`handleChooseGacha` |
| 抽卡历史分页 | `gacha.go:646-688` | `handleGachaRecord` 倒序过滤后按每页 5 条切片 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责 TCP 帧拆包、压缩与连接生命周期 | 三文件只接收 `netx.Packet` 并调用 `sess.SendJSON`；拆包与写回见 `internal/netx/session.go:363-427`、`internal/netx/session.go:326-356` |
| 不负责静态表加载 | 三文件只读取已构造的 `e.tables`，`Gacha.*` / `Shop.*` 表加载见 `internal/gamedata/gamedata.go:950-1110` |
| 不负责玩家锁与去重窗口的实现 | `lockPlayer` / `unlockPlayer` 定义在 `lock_seq.go:88-103`，三文件只调用 |
| 不负责账号令牌注册与密码校验 | `CreateAccount`、`DeleteAccount`、`ChangeAccountPassword` 只转调 `e.tokens`（`inventory.go:115-145`） |
| 不负责 2301-2308 的 Generic 通道 | 这 8 个 opcode 由 `engine.go:812-819` 路由到 `HandleGeneric`（`commerce_generic.go`），不在三文件内 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/netx` | 通过 `*netx.Session` 发通知，不感知帧头与序列号 | `inventory.go:635`、`inventory.go:691`、`inventory.go:771`、`shop.go:243`、`gacha.go:248` |
| `internal/gamedata` | 读取 `Tables` 的 `Gachas`、`Shops`、`ShopGrids`、`ShopPools`、`Items`、`Characters` 等索引 | `shop.go:153-164`、`shop.go:197`、`gacha.go:444`、`gacha.go:329` |
| `internal/store` | 通过 `store.Store` 的 `GetArchiveKV` / `SetArchiveKV` 持久化，`e.store == nil` 时不落库 | `inventory.go:216`、`inventory.go:246`、`shop.go:71`、`shop.go:149`、`gacha.go:114`、`gacha.go:168` |
| `internal/game` 的 `characters.go`、`progression.go`、`equipment.go` | 角色解锁、付费标记与装备实例由这些文件提供，三文件只调用 | `inventory.go:678`、`inventory.go:685`、`shop.go:337-338`、`shop.go:352`、`gacha.go:312` |

## 2. 核心数据结构与持久化

### 2.1 存储键与值形态

| 数据 | namespace | key | 值形态 | 读写函数 | 依据 |
| --- | --- | --- | --- | --- | --- |
| 背包余额 | `inventory` | `items_json` | `map[string]int64` JSON，键为十进制道具 ID；内存转为 `map[uint32]int64`，仅 `num > 0` 写入 | `loadInventory` / `saveInventory` | `inventory.go:23-26`、`inventory.go:211-247` |
| 商店已购次数 | `shop` | `buy_counts_json` | `map[string]uint32` JSON，永久货架键为 `shop:grid`，周期货架键追加 `d`/`w`/`m` 周期标识 | `loadShopBuyCounts` / `saveShopBuyCounts` | `shop.go:21-24`、`shop.go:66-150` |
| 卡池进度 | `gacha` | `state_v2_json` | `[]GachaBannerState` JSON，读入后按 `GachaID` 建索引 | `loadGachaStates` / `saveGachaStates` | `gacha.go:21-22`、`gacha.go:109-142` |
| 抽卡历史 | `gacha` | `history_json` | `[]GachaRecordEntry` JSON，保存时截断到末尾 500 条 | `loadGachaHistory` / `saveGachaHistory` | `gacha.go:23`、`gacha.go:144-169` |
| 跨性别时装药水 | `buffs` | `cross_gender_fashion_json` | `fashionPhialState` JSON，`Buffs[]` 含 `itemId`、`buffId`、`targetSex`、`expiresAt` 毫秒时间戳 | `loadFashionPhialBuffs` / `saveFashionPhialBuffsLocked` | `fashion_phial.go:20-39` |

`shopCountKey(shopID, gridID, period)` 对永久货架返回 `fmt.Sprintf("%d:%d", shopID, gridID)`，周期货架追加 `shopPeriodKey` 生成的服务端日历键；读取旧版无周期键时迁入当前周期并立即落库，下一个周期不再命中旧计数（`shop.go:26-54`、`shop.go:66-115`）

### 2.2 关键字段

| 结构 | 关键字段 | 持久化 | 依据 |
| --- | --- | --- | --- |
| `GachaBannerState` | `GachaID`、`GachaTimes`、`Guarantee`、`HasFullPick`、`OptionalUp`、`OptionalValue`、`ChoosePoolID`，均带 `json` 标签 | `state_v2_json`，按 `GachaID` 索引 | `gacha.go:52-60`、`gacha.go:120-123` |
| `GachaRecordEntry` | `GachaID`、`ItemID`、`GachaTime`（`time.Now().Unix()` 的 10 位 Unix 秒） | `history_json`，最多 500 条 | `gacha.go:65-69`、`gacha.go:467-477`、`gacha.go:161-163` |
| `GachaDef` | `MaxTimes`、`Method1ID`、`Method1Count`、`ConsumeItem1ID/Num`、`Method2Count`、`ConsumeItem2ID/Num`、`OpeningTime`、`ClosingTime`、`OptionalNum`、`OptionalPoolID`、`BigGuaranteePoolID`、`CharacterID1/2/3` | 静态表，不写 `player_kv` | `gamedata/gamedata.go:124-145`、`gamedata/gamedata.go:951-981` |
| `ShopDef` | `ID`、`GridID`、`ShopType`，其中 `ShopType` 由 `NewShopType` 装入 | 静态表，不写 `player_kv` | `gamedata/gamedata.go:158-162`、`gamedata/gamedata.go:1044-1048` |
| `ShopGridDef` | `GridID`、`Index`、`FirstBuyShopPool`、`ShopPoolID`、`BuyMaxCount`（负数不限购）、`RefreshType`（2 日、3 周、4 月） | 静态表，不写 `player_kv` | `gamedata/gamedata.go:167-179`、`shop.go:282-286` |
| `ShopPoolItemDef` | `ItemID`、`ItemNum`、`Index`、`AddItemID`、`AddItemNum`、`CurrencyID`、`Price`（0 为免费） | 静态表，不写 `player_kv` | `gamedata/gamedata.go:184-192`、`shop.go:365-404` |
| `OnlinePlayerInfo` | `SessionID`、`PlayerID`、`PlayerName`、`SceneID`、`ChannelID`、`RemoteAddr` | 不持久化，取自在线会话 | `inventory.go:31-38`、`inventory.go:191-209` |
| `AccountSummary` | `UID`、`Username`、`HasPassword`、`Online` | 不持久化，在线态由 `onlineByPID` 查得 | `inventory.go:43-48`、`inventory.go:150-168` |
| `SceneSummary` / `ItemSummary` | `ID`、`SceneName`、`DisplayName`、`AreaID` / `ID`、`Name`、`Tag`、`Quality` | 不持久化，来自静态表或内置兜底 | `inventory.go:979-994`、`inventory.go:999-1116` |

### 2.3 空值与不落库边界

| 条件 | 行为 | 依据 |
| --- | --- | --- |
| `e.store == nil` 或 `pid == 0` | 背包返回空 map、商店计数返回空 map、卡池进度返回空 map、历史返回 nil，写入函数返回 nil | `inventory.go:213-215`、`inventory.go:233-235`、`shop.go:31-33`、`shop.go:43-45`、`gacha.go:111-113`、`gacha.go:130-132`、`gacha.go:145-147`、`gacha.go:158-160` |
| `json.Unmarshal` 失败 | 背包与卡池进度返回空集合，商店计数丢弃损坏 JSON 并返回空 map，下一次购买写回合法格式 | `inventory.go:221-223`、`shop.go:77-80`、`gacha.go:119-126` |
| `GrantItem` 的 `playerID == 0`、`itemID == 0`、`count <= 0` | 返回错误，不落库 | `inventory.go:650-658` |
| `ConsumeItem` 的 `count > cur` | 返回 `false`，背包 map 不变 | `inventory.go:619-622` |

## 3. 协议与入口清单

### 3.1 背包 opcode

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1355 | ItemSweepReq | 客户端→服务端 | `e.handleItemSweep(sess, pkt)`（`engine.go:750`） | `item_id:uint32`、`count:uint32`，`count == 0` 或 `> 9999` 回 `StatusCode_BAD_REQ`（`inventory.go:841-847`、`inventory.go:831`） |
| 1356 | ItemSweepRsp | 服务端→客户端 | `handleItemSweep`（`inventory.go:886-889`） | `status:enum`、`rewards:ItemDetail[]` |
| 1400 | PackNotice | 服务端→客户端 | `pushPackNoticeItems` / `GrantItem` / `ConsumeItem`（`inventory.go:764-777`、`inventory.go:691-696`、`inventory.go:635-642`） | `items:ItemDetail[]` 每帧最多 250 件，`tempPackMaxSize` 固定为 `50` |
| 1959 | ItemUseReq | 客户端→服务端 | `e.handleItemUse(sess, pkt)`（`engine.go:760`） | `itemId:uint32`、`num:uint32`，`num == 0` 按 1 处理；`chooseItemId:uint32`（`inventory.go:895-900`） |
| 1960 | ItemUseRsp | 服务端→客户端 | `handleItemUse`（`inventory.go:909-941`） | `status:enum`、`items:ItemDetail[]` |
| 1880 | PlayerBuffNotice | 服务端→客户端 | `notifyFashionPhialUpdate` / `expireFashionPhials`（`fashion_phial.go:257-279`、`fashion_phial.go:434-446`） | `status:enum`、`player_buffs:PlayerBuff[]`，`GLOBAL` 条目的 `buffLst[]` 含 `buffId:uint32` 与 `endTime:int64` Unix 秒 |
| 1010 | PlayerOfflineRsp | 服务端→客户端 | `kickSession`（`inventory.go:82-85`） | `status:StatusCode_OK`、`reason:string` |
| 1202 | ChangeSceneChannelRsp | 服务端→客户端 | `TeleportPlayer`（`inventory.go:1187-1192`） | `scene_id:uint32`、`channel_id:uint32`、`channel_label:uint32` |
| 1208 | ServerSceneSyncDataNotice | 服务端→客户端 | `scenes.BroadcastSceneAction`（`scene.go:648`，由 `inventory.go:79-81`、`inventory.go:1175-1177` 调用） | `data[].serverData[].action_type` 为 `SceneActionType_LEAVE` |

### 3.2 商店 opcode

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1675 | ShopInfoReq | 客户端→服务端 | `e.handleShopInfo(sess, pkt)`（`engine.go:823`） | `shopId:uint32`（`shop.go:235`） |
| 1676 | ShopInfoRsp | 服务端→客户端 | `handleShopInfo`（`shop.go:241-245`） | `status:enum`、`shopId:uint32`、`grids:ShopGrid[]` |
| 1677 | ShopBuyReq | 客户端→服务端 | `e.handleShopBuy(sess, pkt)`（`engine.go:825`） | `shopId:uint32`、`gridId:uint32`、`buyTimes:uint32`，`buyTimes == 0` 按 1 处理（`shop.go:255-260`） |
| 1678 | ShopBuyRsp | 服务端→客户端 | `handleShopBuy`（`shop.go:340-352`、`shop.go:408-421`） | `status:enum`、`shopId:uint32`、`grids:ShopGrid`、`items:ItemDetail[]` |
| 1680 | ShopRefreshNotice | 服务端→客户端 | `handleShopBuy`（`shop.go:353`、`shop.go:423`） | `status:StatusCode_OK`、`shopId:uint32[]` |
| 1706 | ShopInitNotice | 服务端→客户端 | `buildShopInitNoticePayload`（`shop.go:207-230`，由登录 burst 调用） | `status:enum`、`playerShop:Shop[]`，表为空时省略该字段（`shop.go:209-211`） |
| 2128 | CharacterBpBuyNotice | 服务端→客户端 | `notifyCharacterUnlockPayment`（`characters.go:333`，由 `shop.go:352` 调用） | `characterId:uint32`，仅 `ShopType == 7` 分支发出 |

2301-2308 为下列 4 组请求/响应，由 `engine.go:812-819` 的 `HandleGeneric` 处理，源码位置为 `commerce_generic.go`，不属于三文件的商店购买链路

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 2301 | GenericGameAReq | 客户端→服务端 | `HandleGeneric`（`engine.go:812-813`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2302 | GenericGameARsp | 服务端→客户端 | `HandleGeneric`（`engine.go:812-813`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2303 | GenericGameBReq | 客户端→服务端 | `HandleGeneric`（`engine.go:814-815`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2304 | GenericGameBRsp | 服务端→客户端 | `HandleGeneric`（`engine.go:814-815`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2305 | GenericSceneAReq | 客户端→服务端 | `HandleGeneric`（`engine.go:816-817`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2306 | GenericSceneARsp | 服务端→客户端 | `HandleGeneric`（`engine.go:816-817`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2307 | GenericSceneBReq | 客户端→服务端 | `HandleGeneric`（`engine.go:818-819`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |
| 2308 | GenericSceneBRsp | 服务端→客户端 | `HandleGeneric`（`engine.go:818-819`） | `generic_msg_id:uint32`、`params:CommonParam[]`、`param_map:message` |

### 3.3 抽卡 opcode

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1443 | GachaListReq | 客户端→服务端 | `e.handleGachaList(sess, pkt)`（`engine.go:558`） | 处理器未读取请求字段（`gacha.go:221-224`） |
| 1444 | GachaListRsp | 服务端→客户端 | `handleGachaList`（`gacha.go:248-251`） | `status:enum`、`gachas:GachaInfo[]`，只含 `isBannerActive` 为真者 |
| 1445 | GachaReq | 客户端→服务端 | `e.handleGacha(sess, pkt)`（`engine.go:560`） | `gachaId:uint32`、`isSingle:bool`（`gacha.go:430-431`） |
| 1446 | GachaRsp | 服务端→客户端 | `handleGacha`（`gacha.go:485-489`、`gacha.go:441-462`） | `status:enum`、`items:ItemDetail[]`、`info:GachaInfo` |
| 1447 | GachaFullPickReq | 客户端→服务端 | `e.handleGachaFullPick(sess, pkt)`（`engine.go:562`） | `gachaId:uint32`、`itemId:uint32`（`gacha.go:589-590`） |
| 1448 | GachaFullPickRsp | 服务端→客户端 | `handleGachaFullPick`（`gacha.go:598-643`） | `status:enum`、`item:ItemDetail[]` |
| 1449 | GachaRecordReq | 客户端→服务端 | `e.handleGachaRecord(sess, pkt)`（`engine.go:564`） | `gachaId:uint32`，`page:uint32` 为 0 时按 1 处理（`gacha.go:649-653`） |
| 1450 | GachaRecordRsp | 服务端→客户端 | `handleGachaRecord`（`gacha.go:681-687`） | `status:enum`、`gachaId:uint32`、`page:uint32`、`totalPage:uint32`、`records:Record[]`，每页 5 条（`gacha.go:25`） |
| 2207 | OptionalUpPoolItemReq | 客户端→服务端 | `e.handleOptionalUpPoolItem(sess, pkt)`（`engine.go:808`） | `gacha_id:uint32`、`item_id:uint32`、`poo_id:uint32`（`gacha.go:693-695`） |
| 2208 | OptionalUpPoolItemRsp | 服务端→客户端 | `handleOptionalUpPoolItem`（`gacha.go:703-741`） | `status:enum`、`info:GachaInfo` |
| 4543 | ChooseGachaReq | 客户端→服务端 | `e.handleChooseGacha(sess, pkt)`（`engine.go:948`） | `gacha_id:uint32`、`choose_gacha_pool:uint32`（`gacha.go:747-748`） |
| 4544 | ChooseGachaRsp | 服务端→客户端 | `handleChooseGacha`（`gacha.go:762-766`） | `status:enum`、`gacha_id:uint32`、`choose_gacha_pool:uint32` |

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `Gacha.Info` | 行 `ID` | 装入 `GachaDef`，`handleGacha` 据此取 `MaxTimes`、`Method1ID`、`ConsumeItem1ID/Num`、`Method2Count`、`ConsumeItem2ID/Num`（`gamedata/gamedata.go:951-981`、`gacha.go:444-456`） | `e.tables == nil` 或 `Gachas[gachaID]` 不存在时 1446 回 `StatusCode_GACHA_TYPE_NOT_EXIST`，不扣费（`gacha.go:440-448`） |
| `Gacha.Pool` | 行 `ID`，子字段 `Items[].FreeGachaPoolID` | `GachaPoolLinks[Method1ID]`，供 `pickGachaItem` 取候选与 2207 校验 `poo_id`（`gamedata/gamedata.go:984-1005`、`gacha.go:408`、`gacha.go:715`） | 链接池为空时 `pickGachaItem` 返回常量 `107`、品质 `3`（`gacha.go:424`）；`poo_id` 不在链接集合内时 2208 回 `StatusCode_GACHA_TYPE_NOT_EXIST`（`gacha.go:721-724`） |
| `Gacha.RewardPool` | 行 `ID`，子字段 `Items[].ItemID` | `GachaRewardPools`，供 SSR 大保底池与非 SSR 候选及自选白名单（`gamedata/gamedata.go:1008-1034`、`gacha.go:329-340`、`gacha.go:394`、`gacha.go:411`） | 大保底池为空时回退 `CharacterID1` 的角色道具（`gacha.go:398-404`）；自选白名单未命中时 1448 回 `StatusCode_GACHA_ITEM_NOT_EXIST`（`gacha.go:618-623`） |
| `Shop.Info` | 行 `ID` | `Shops[shopID]` 提供 `GridID`、`ShopType`；`shopCurrencyID` 读 `ItemIDs` 列表首项（`gamedata/gamedata.go:1039-1052`、`shop.go:153`、`shop.go:297`、`shop.go:429-450`） | `Shops[shopID]` 不存在时 `buildShopGridsProto` 返回 nil（`shop.go:153-156`），`shopCurrencyID` 返回 0（`shop.go:430-432`） |
| `Shop.Grid` | 行 `ID`，子字段 `Items[].GridID` | `ShopGrids[shop.GridID]` 提供 `Index`、`FirstBuyShopPool`、`ShopPoolID`、`BuyMaxCount`、`RefreshType`（`gamedata/gamedata.go:1055-1092`、`shop.go:157-161`、`shop.go:269-275`） | `gridID` 未命中时 1678 回 `StatusCode_SHOP_GRID_BUY_NUM_LIMIT`（`shop.go:278-281`） |
| `Shop.Pool` | 行 `ID`，子字段 `Items[].Index` | `ShopPools[poolID]`，由 `shopPoolIndex` 与 `FindShopPoolItem` 取 `ItemID`、`Price`、`CurrencyID`、`AddItemID`，`Price == 0` 视为免费（`shop.go:189-205`、`shop.go:313`、`shop.go:358-365`） | 池或序号无匹配时 1678 回 `StatusCode_SHOP_GRID_BUY_NUM_LIMIT`（`shop.go:290-294`、`shop.go:358-363`） |
| `GlobalConfig.Config` | 字段 `Key` | `GlobalInts(key)` 读 `Gacha_Poster_Quality{q}_Reward` 等附加奖励（`gamedata/gamedata.go:1217-1227`、`gamedata/gamedata.go:1199-1215`、`gacha.go:267-276`） | 键缺失、值不是恰好 2 个正整数或超 `uint32` 范围时回退内置默认值（`gacha.go:267-275`、`gacha_bonus_test.go:125-153`） |
| `Item.Item` | 道具 `ID` | `ItemTagForID` 决定 1400 的 oneof 分支和登录推送过滤（`inventory.go:313`、`inventory.go:544`、`inventory.go:819`、`gacha.go:498`、`gamedata/gamedata.go:783`） | `e.tables == nil` 时 tag 为空走 `baseItem` 分支（`inventory.go:311-315`、`inventory.go:389-394`），`itemDetailPushSafe` 返回 false（`inventory.go:816-818`） |
| `GlobalBuff.GlobalBuff` | 全局 Buff `ID` | 按 `NewGlobalBuffDefineType` 定位换装 Buff：`FashionBecomeFemale(1)` 为 481、`FashionBecomeMale(2)` 为 491（`gamedata/fashion_phial.go:131-152`、`gamedata/fashion_phial.go:74-129`） | 表缺失时按客户端真实编号 481/491 兜底；两个定义都缺失时该药水不生效（`gamedata/fashion_phial.go:39-43`、`gamedata/fashion_phial.go:104-114`） |
| `Character.Character` | 角色 `ID` | `Characters` 用于角色解锁、自选白名单与满星判定（`inventory.go:468`、`inventory.go:676`、`gacha.go:299-306`、`gacha.go:345-351`） | 角色键未命中时 `gachaLegalItems` 直接使用 `charID` 作为道具 ID（`gacha.go:349-351`），`gachaCharacterIsFullStar` 返回 false（`gacha.go:305-307`） |
| `Character.LevelRule` | 角色 `ID` | `charStarCost` 取星级上限（`characters.go:824`、`gamedata/gamedata.go:1940-1960`） | `maxStar == 0` 时 `gachaCharacterIsFullStar` 返回 false（`gacha.go:312-314`） |
| `Weapon.Weapon`、`Armor.Armor`、`Poster.Poster`、`Inscription.Inscription`、`Treasure.Treasure`、`Pet.Pet` | 配置主键或 `ItemID` | `itemDetailWeaponID` 等解析详情，`itemDetailPushSafe` 过滤依赖实例的标签（`inventory.go:407-529`、`inventory.go:815-825`） | 解析失败时记录日志并只回 `mainItem`（`inventory.go:336-388`） |
| `QuickObtaining.QuickObtaining` | 道具 `ID`，档位 `PlayerLevel` | `QuickRewardNum` 供 1355 计算单次产出与体力消耗（`gamedata/gamedata.go:1528-1540`、`gamedata/gamedata.go:1543-1564`） | `ok == false` 或 `perSweep == 0` 时 1356 回 `StatusCode_CFG_NOT_FOUND`（`inventory.go:857-866`） |
| `GiftBag.GiftBag`、`TreasureBox.TreasureBox`、`Reward.RewardPool` | 道具 `ID` / 池 `ID` | `GiftBagRewards`、`TreasureBoxes`、`PoolRewards` 供 1959 开箱与候选池（`gamedata/gamedata.go:1885-1886`、`gamedata/gamedata.go:1330`、`gamedata/gamedata.go:1865-1866`、`inventory.go:920`、`inventory.go:964-969`） | 两处候选都为空时 `itemUseChoiceCandidates` 返回 `ok == false`，`chooseItemId != 0` 的请求回 `StatusCode_CFG_NOT_FOUND`（`inventory.go:905-914`、`inventory.go:970-973`） |

## 5. 关键调用链与状态机

### 5.1 商店购买：校验限购 → 扣货币 → 发货 → 回包与通知

`handleShopBuy` 在 `lockPlayer` 内读已购次数，按 `shopCountKey` 定位当前周期计数项；`BuyMaxCount >= 0` 时检查 `prevBought + buyTimes` 是否超过上限（`shop.go:263-286`）。`shopPoolIndex` 优先匹配 `grid.Index`，其次取池内第一条非 0 序号（`shop.go:189-205`）。`Price == 0` 的商品跳过扣货币但仍发货并累计限购，`GrantItem` 内部发出 1400，因此 1400 早于 1678；1678 早于 1680，使客户端先关闭确认弹窗再刷新货架（`shop.go:365-421`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as Store
    C->>E: 1677 ShopBuyReq
    E->>S: loadShopBuyCounts
    E->>E: lockPlayer 内校验 BuyMaxCount 与 shopPoolIndex
    E->>S: ConsumeItem 扣货币
    E->>S: GrantItem 落库
    E-->>C: 1400 PackNotice
    E->>S: saveShopBuyCounts
    E-->>C: 1678 ShopBuyRsp
    E-->>C: 1680 ShopRefreshNotice
```

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `engine.go:825` 按 opcode 分发到 `handleShopBuy` | `engine.go:825-826` |
| 2 | `lockPlayer(pid)` 与 `defer unlockPlayer(pid)` | `shop.go:264-265` |
| 3 | `loadShopBuyCounts` 读 JSON 并迁移旧周期键，`shopBuyState` 取 `prevBought` | `shop.go:66-139`、`shop.go:280-281` |
| 4 | 查找 `gridDef`，校验 `BuyMaxCount` 与 `shopPoolIndex`，失败回 `shopStatusBuyLimit` | `shop.go:267-294` |
| 5 | `ShopType == 7` 时走纪念章解锁分支，否则 `FindShopPoolItem` 取商品 | `shop.go:296-358` |
| 6 | `Price > 0` 时 `ConsumeItem` 扣货币，失败回 `statusItemNotEnough` 且不发货、不改计数 | `shop.go:311-330`、`shop.go:365-386` |
| 7 | `GrantItem` 发货，`buildPackItemForPlayer` 按玩家实例构造 1678 的 `items` | `shop.go:387-404`、`inventory.go:540-607` |
| 8 | `saveShopBuyCounts` 后先回 1678，再回 1680 | `shop.go:404-423` |

### 5.2 抽卡：扣费、保底推进、发奖与历史落库

`handleGacha` 先在玩家锁内确认卡池存在且 `isBannerActive` 为真，再按 `gachaDrawCost` 扣费；扣费失败时不推进保底、不写历史、不发物品（`gacha.go:433-465`）。`pickGachaItem` 每次先递增 `GachaTimes` 并将 `Guarantee` 减 1，`Guarantee == 0` 或 `rand.Intn(100) < 3` 时按 SSR 分支取道具并重置 `Guarantee` 为 `gachaCap(def)`

```mermaid
graph TD
    A[1445 GachaReq] --> B[handleGacha 内 lockPlayer]
    B --> C{卡池存在且 isBannerActive}
    C -->|否| D[1446 StatusCode_GACHA_TYPE_NOT_EXIST]
    C -->|是| E[gachaDrawCost 与 ConsumeItem]
    E -->|失败| F[1446 StatusCode_ITEM_NOT_ENOUGH]
    E -->|成功| G[pickGachaItem]
    G --> H{Guarantee 为零或 rand.Intn 100 小于 3}
    H -->|是| I[重置 Guarantee 并按 OptionalUp 或大保底池或 CharacterID1 选道具]
    H -->|否| J[Method1ID 链接池候选取道具与品质]
    I --> K[grantAndBuildGachaResult]
    J --> K
    K --> L[saveGachaStates 与 saveGachaHistory 后回 1446]
```

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `engine.go:560` 分发到 `handleGacha`，读取 `gachaId`、`isSingle` | `gacha.go:427-431` |
| 2 | `lockPlayer(pid)`，检查 `e.tables`、`Gachas[gachaID]`、`isBannerActive` | `gacha.go:435-454` |
| 3 | `gachaDrawCost` 取次数与消耗；`costItemID != 0 && costNum > 0` 时 `ConsumeItem` | `gacha.go:365-379`、`gacha.go:456-465` |
| 4 | 循环 `drawCount` 次调用 `pickGachaItem`，追加 `GachaRecordEntry` | `gacha.go:470-479` |
| 5 | `grantAndBuildGachaResult` 按标签构造主物品与 `extras` | `gacha.go:495-584` |
| 6 | `saveGachaStates`、`saveGachaHistory`，回 1446 | `gacha.go:481-489` |

`gachaCap(def)` 优先返回 `def.MaxTimes`，为 0 时返回 `gachaPityLimit = 60`（`gacha.go:24`、`gacha.go:174-179`）。`gachaStateFor` 对从未抽过的卡池把 `Guarantee` 初始化为 `gachaCap(def)`（`gacha.go:184-193`）。`isBannerActive` 在 `MaxTimes > 0 && GachaTimes >= MaxTimes` 时返回 false，`OpeningTime` / `ClosingTime` 用 `time.ParseInLocation(layout, ..., now.Location())` 判断（`gacha.go:200-219`）

### 5.3 1400 构造与分片

| 入口 | 行为 | 源码位置 |
| --- | --- | --- |
| `buildPackNoticeItems` / `buildPackNoticeItemsForPlayer` | 收集 `num > 0` 的 ID 升序排序，后者先 `loadDyeState` 再逐项构造 | `inventory.go:249-274`、`outfit_dye.go:74` |
| `buildSinglePackItemWithDye` | 时装走 `outfit` + `dyeSchemes`；武器/护甲/海报/铭文/藏宝图/宠物按 tag 解析详情，解析失败只回 `mainItem`；其余走 `baseItem` | `inventory.go:310-398` |
| `buildPackItemForPlayer` | 玩家已知时按 tag 倒序扫描已持久化实例，命中则带 `instanceId`；否则回退无实例构造器 | `inventory.go:540-607` |
| `ConsumeItem` | 扣费成功后若玩家在线，单帧 1400 回传该道具余额 `newTotal` | `inventory.go:634-642` |
| `GrantItem` | 落库后按需解锁角色与发放装备实例，在线时单帧 1400 | `inventory.go:665-697` |
| `grantItemsBatchFiltered` | 单次落库后按 `pushAllowed` 裁剪推送列表，在线时调用 `pushPackNoticeItems` | `inventory.go:712-757` |
| `pushPackNoticeItems` | `packNoticeChunk = 250`，按 `items[start:end]` 分片，每帧带相同 `status` 与 `tempPackMaxSize = 50` | `inventory.go:764-777` |

`items` 为空时 `pushPackNoticeItems` 不发送任何帧，需要维持登录时序的调用方自行补发空帧（`inventory.go:760-763`）

### 5.4 自选箱、满额自选与 UP 选择

| 请求 | 关键校验 | 成功后写入 | 源码位置 |
| --- | --- | --- | --- |
| 1959 `ItemUseReq` | `chooseItemId != 0` 时必须在 `itemUseChoiceCandidates` 集合内；`ConsumeItem` 成功才展开奖励 | 逐项 `GrantItem` 并回 1960 | `inventory.go:892-942` |
| 1447 `GachaFullPickReq` | `HasFullPick` 为真回 `gachaStatusAlreadyPick`；`GachaTimes == 0` 回 `gachaStatusFullPickAbsent`；`itemID` 不在 `gachaLegalItems(def, true)` 回 `gachaStatusItemNotExist`；`OptionalValue >= OptionalNum` 回 `gachaStatusAlreadyPick` | `HasFullPick = true`、`OptionalValue++`，回 1448 | `gacha.go:586-644` |
| 2207 `OptionalUpPoolItemReq` | `itemID` 必须在 `gachaLegalItems(def, false)` 内；`poo_id != 0` 时须在 `GachaPoolLinks[def.Method1ID]` 内 | `OptionalUp = itemID`、`OptionalValue++`、按需写 `ChoosePoolID`，回 2208 | `gacha.go:690-742` |
| 4543 `ChooseGachaReq` | 读取 `gacha_id` 与 `choose_gacha_pool` | `ChoosePoolID = choosePool`，回 4544 | `gacha.go:744-767` |

满额自选的白名单取 `OptionalPoolID`，未配置时退化为 `BigGuaranteePoolID` 与 `CharacterID1/2/3` 对应道具；UP 选择只取后者（`gacha.go:316-354`）

### 5.5 跨性别时装药水

跨性别药水按 `Item.Item.NewBagItemTag == 29` 与名称族通用识别，名称族给出目标性别，时长从本地化名称括号中的天数解析，1/3/7/15/30 天档位共用同一套逻辑（`gamedata/fashion_phial.go:74-129`）

1959 扣道具后按目标性别从 `GlobalBuff` 表取 `491`（FashionBecomeMale）或 `481`（FashionBecomeFemale），把 `itemId`、`buffId`、`targetSex` 与毫秒 `expiresAt` 写入 `buffs/cross_gender_fashion_json`，随后推送 1880；登录 1006 从同一状态重建 `player_buffs`，1016 通过 `globalBuffIds` 同步；加载旧存档时按 `ItemID` 重新解析真实 `buffId`，把历史 495 迁移为 491（`inventory.go:939-951`、`engine.go:1415`、`engine.go:1623-1625`、`fashion_phial.go:75-93`）

对应方向的药水生效期间 `fashionPresetAllowed` 放行该目标性别的服装与发型，未生效时 1657 保存请求返回 `StatusCode_CFG_NOT_FOUND`；到期扫描移除存档条目，并把预设中不再允许的异性服装与发型恢复为角色默认值（`characters.go:1264-1272`、`fashion_phial.go:208-317`）

## 6. 并发、锁顺序与不变量

| 锁对象 | 保护内容 | 获取位置 | 说明 |
| --- | --- | --- | --- |
| `e.playerLocks` 分片锁 | 同一玩家的商店读改写、抽卡扣费/保底/历史、自选发放与 UP 写入 | `lockPlayer`（`lock_seq.go:88-92`） | `handleShopBuy`（`shop.go:156-157`）、`handleGacha`（`gacha.go:435-436`）、`handleGachaFullPick`（`gacha.go:594-595`）、`handleOptionalUpPoolItem`（`gacha.go:699-700`）、`handleChooseGacha`（`gacha.go:752-753`）均配对 `defer unlockPlayer` |
| `e.invMu` | 背包 `map[uint32]int64` 的读改写与落库 | `inventory.go:616-630`、`inventory.go:665-670`、`inventory.go:716-731` | `ConsumeItem`、`GrantItem`、`grantItemsBatchFiltered` 在锁内完成 `loadInventory` 与 `saveInventory` |
| `e.invMu`（短临界区） | `buildPackItemForPlayer` 读取装备包与生活社交状态 | `inventory.go:551-553`、`inventory.go:566-568`、`inventory.go:581-583`、`inventory.go:595-597` | 只在 `loadEquipBag` / `loadLifeSocial` 调用期间持锁，实例扫描在锁外（`equipment.go:104`、`life_pet_social.go:241`） |
| `e.sessionsMu` | `onlineByPID` 的注册、删除与读取 | `inventory.go:54-57`、`inventory.go:99-104`、`inventory.go:174-178`、`inventory.go:182-185`、`inventory.go:192-206` | 写锁用于注册与删除，读锁用于查询与快照 |

锁顺序：商店与抽卡路径先取 `playerLocks` 默认分片，再在其临界区内调用 `ConsumeItem` / `GrantItem` 取 `invMu`（`shop.go:156`、`shop.go:225`、`shop.go:290`、`gacha.go:435`、`gacha.go:458`）；所列路径的取锁顺序均为先取 `playerLocks` 再取 `invMu`

| 不变量 | 实现方式 |
| --- | --- |
| 扣费失败不发货、不改已购次数 | `ConsumeItem` 返回 `false` 时立即回包并 return（`shop.go:226-229`、`shop.go:278-283`） |
| 扣费失败不推进保底、不写抽卡历史 | `gacha.go:459-464` 立即回包并 return，`loadGachaHistory` 在其后执行 |
| 空商品不占用限购次数 | `entry.ItemID == 0` 或池序号不匹配时拒绝（`shop.go:256-262`） |
| 自选道具只能来自候选池 | `itemUseChoiceCandidates` 与 `gachaLegalItems` 分别约束 1959 与 1448/2207（`inventory.go:905-914`、`gacha.go:618-623`、`gacha.go:707-711`） |
| 抽卡历史记录上限为 500 条 | `saveGachaHistory` 在写 JSON 前截断到末尾 500 条（`gacha.go:161-163`） |
| 1400 单帧最多 250 件 | `pushPackNoticeItems` 按 `packNoticeChunk = 250` 切片（`inventory.go:765-776`） |
| 同一账号重复登录时旧会话被踢下 | `registerOnlineSession` 发现 `prev != nil && prev != sess` 时调用 `kickSession`（`inventory.go:59-65`） |

`lockPlayer` 按 `playerLocks` 默认分片取锁（`lock_seq.go:88-92`）

## 7. 关联测试与验收命令

测试文件：`inventory_test.go`（包 `game`）、`shop_buy_reply_test.go`（包 `game_test`）、`shop_memorial_unlock_test.go`（包 `game_test`）、`shop_free_gift_test.go`（包 `game_test`）、`gacha_bonus_test.go`（包 `game`）、`gacha_shop_test.go`（包 `game_test`）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestItemUseRejectsIllegalChooseItem` | 非候选池的 `chooseItemId` 被 1960 拒绝，箱子与非法奖励余额均不变（`inventory_test.go:203-239`） | `go test ./internal/game/ -run TestItemUseRejectsIllegalChooseItem -count=1` |
| `TestItemUseInsufficientBalanceRejected` | 余额不足时 1959 不发货并返回 `StatusCode_ITEM_NOT_ENOUGH`（`inventory_test.go:244-261`） | `go test ./internal/game/ -run TestItemUseInsufficientBalanceRejected -count=1` |
| `TestFashionPhialUsePersistsAndRestoresOnLogin` | 使用 Roseheart 后扣道具、写药水状态、推 1880、1016 带 `globalBuffIds`，并在重登 1006 恢复生效状态（`fashion_phial_test.go:61-136`） | `go test ./internal/game/ -run TestFashionPhialUsePersistsAndRestoresOnLogin -count=1` |
| `TestFashionPhialExpiryRestoresDefaultOutfit` | 到期后移除药水、清空 `player_buffs` 并把异性服装与发型恢复为角色默认值（`fashion_phial_test.go:158-220`） | `go test ./internal/game/ -run TestFashionPhialExpiryRestoresDefaultOutfit -count=1` |
| `TestFashionPhialDirectionRestrictsPreset` | 相反方向药水不会放行异性服装与发型（`fashion_phial_test.go:222-250`） | `go test ./internal/game/ -run TestFashionPhialDirectionRestrictsPreset -count=1` |
| `TestKickSessionReleasesWorldInteractions` | `kickSession` 释放座位、广播 `SceneActionType_LEAVE`、下发 1010 后关闭会话（`inventory_test.go:298-350`） | `go test ./internal/game/ -run TestKickSessionReleasesWorldInteractions -count=1` |
| `TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh` | 武器购买的 1678 带真实 `instanceId`，且 1678 先于 1680（`shop_buy_reply_test.go:68-122`） | `go test ./internal/game/ -run TestShopBuyReplyCarriesFullWeaponDetailAndPrecedesRefresh -count=1` |
| `TestShopBuyReplyUsesFirstBuyPool` | 首购回包的 `poolId` 与真正发货的首购池一致（`shop_buy_reply_test.go:127-160`） | `go test ./internal/game/ -run TestShopBuyReplyUsesFirstBuyPool -count=1` |
| `TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice` | `ShopType == 7` 购买成功推 2128，`is_unlock_payment` 与 `char_achieve_paid` 落库，1480 读到已解锁（`shop_memorial_unlock_test.go:22-122`） | `go test ./internal/game/ -run TestShopBuyMemorialMasterUnlockPushesCharacterBpBuyNotice -count=1` |
| `TestGachaPosterBonusFollowsGlobalConfig` | 海报附加奖励按 `Gacha_Poster_Quality{q}_Reward` 档位发放，缺键与非法值回退默认值（`gacha_bonus_test.go:103-153`） | `go test ./internal/game/ -run TestGachaPosterBonusFollowsGlobalConfig -count=1` |
| `TestGachaCharacterBonusFollowsGlobalConfig` | 角色卡按品质档与满星档读不同键，品质 9 钳制到顶档（`gacha_bonus_test.go:155-222`） | `go test ./internal/game/ -run TestGachaCharacterBonusFollowsGlobalConfig -count=1` |
| `TestGachaInsufficientBalanceRejectsDraw` | 1445 余额不足回 1446 `StatusCode_ITEM_NOT_ENOUGH`，不扣费、不写历史（`gacha_shop_test.go:121-157`） | `go test ./internal/game/ -run TestGachaInsufficientBalanceRejectsDraw -count=1` |
| `TestGachaSingleDrawFreeBannerAndInsufficientPaidBanner` | 付费单抽余额不足被拒，零消耗道具 ID 的免费单抽成功（`gacha_shop_test.go:159-206`） | `go test ./internal/game/ -run TestGachaSingleDrawFreeBannerAndInsufficientPaidBanner -count=1` |
| `TestShopInsufficientBalanceRejectsPurchase` | 1677 余额不足回 1678 `StatusCode_ITEM_NOT_ENOUGH`，不发货也不写 `buy_counts_json`（`gacha_shop_test.go:208-282`） | `go test ./internal/game/ -run TestShopInsufficientBalanceRejectsPurchase -count=1` |
| `TestShopBuyMaxCountLimit` | `BuyMaxCount == 1` 的货架第二次购买回 `StatusCode_SHOP_GRID_BUY_NUM_LIMIT`（`gacha_shop_test.go:284-311`） | `go test ./internal/game/ -run TestShopBuyMaxCountLimit -count=1` |
| `TestDailyFreeGiftPurchaseAndCrossDayReset` | 每日免费礼包首次购买发礼包、同周期第二次拦截、跨日计数归零并可再次购买，礼包可开出配置内容（`shop_free_gift_test.go:95-160`） | `go test ./internal/game/ -run TestDailyFreeGiftPurchaseAndCrossDayReset -count=1` |
| `TestShopLegacyBuyCountsMigrateAndSelfHeal` | 旧版 `400:1` 周期计数迁入当前周期并保留合法当日记录，损坏 JSON 在购买后重写为合法计数（`shop_free_gift_test.go:165-252`） | `go test ./internal/game/ -run TestShopLegacyBuyCountsMigrateAndSelfHeal -count=1` |
| `TestShopWeeklyAndMonthlyLimitsReset` | 周与月限购分别按 ISO 周和自然月拦截与重置，不误伤其他周期类型（`shop_free_gift_test.go:270-315`） | `go test ./internal/game/ -run TestShopWeeklyAndMonthlyLimitsReset -count=1` |
| `TestGachaFullPickRejectsDuplicateAndInvalidItem` | 白名单外道具被拒，首次成功后再领回 `StatusCode_GACHA_ALREADY_FULL_PICK`（`gacha_shop_test.go:313-350`） | `go test ./internal/game/ -run TestGachaFullPickRejectsDuplicateAndInvalidItem -count=1` |
| `TestOptionalUpRejectsInvalidItem` | 2207 白名单外 `item_id` 被拒，白名单内成功（`gacha_shop_test.go:352-384`） | `go test ./internal/game/ -run TestOptionalUpRejectsInvalidItem -count=1` |

共 17 个顶层测试函数

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game/ -v` | 运行该包全部测试 |
| `go test ./internal/game/ -race -v` | 在竞态检测下运行该包全部测试 |

测试使用临时 SQLite 库与 `net.Pipe()` 会话（`gacha_shop_test.go:25-41`、`inventory_test.go:43-60`），无需外部服务或固定端口
