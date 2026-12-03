# OpenField 全局约定

> 覆盖源码：全仓（`cmd/`、`pkg/`、`protocoldata/`、`internal/`）
> 核对基线：`61f2604`
> 最后核对：2026-12-03

## 1. 锁顺序规则

| 编号 | 规则 | 范围 / 例外 | 依据 |
| --- | --- | --- | --- |
| L1 | `PlayerLockTable` 按 `pid&63` 索引 64 把 `sync.Mutex`，同一玩家共用一把，不同玩家按低 6 位分片并发 | 锁表零值初始化，不持久化；`playerLocks == nil` 时 `lockPlayer` 跳过 | `docs/internal/game/social-minigame-and-ability_zh-Hans.md:238`、`:243`；`docs/internal/game/engine-and-login_zh-Hans.md:53` |
| L2 | `LockPair(a,b)` 先取 `sa=a&63`、`sb=b&63`，按分片序号升序获取，`sa==sb` 只加一次；`UnlockPair` 逆序释放 | 跨玩家双人操作，如家园家具摆放 | `docs/internal/game/social-minigame-and-ability_zh-Hans.md:239-242`；`docs/internal/game/garden-life-pet_zh-Hans.md:399` |
| L3 | `lockPlayer(pid)` 先于 `invMu`，释放顺序相反 | 商店、抽卡、进度兑换路径；文中未见反向先取 `invMu` 再取玩家锁的路径 | `docs/internal/game/inventory-shop-gacha_zh-Hans.md:254`；`docs/internal/game/progression-and-quest_zh-Hans.md:296` |
| L4 | `lockGardenPlayers(pid, ownerPID)` 先于 `invMu`，释放后广播 | 1681 摆放、1683 收回、2507 手持、离场清理；1693 点赞用 `lockPlayer` → `invMu` | `docs/internal/game/garden-life-pet_zh-Hans.md:391-395` |
| L5 | 会自取 `invMu` 的函数（`ConsumeItem`、`GrantItem`）不放在已持 `invMu` 的临界区；已持锁时用 `consumeItemLocked`、`claimOnceLocked`、`claimMarkedLocked` | `advanceAchievements`、`ensureDefaultEquipment`、`ensureDefaultWeapon` 要求调用方进入前不持 `invMu` | `docs/internal/game/world-dungeon-explore_zh-Hans.md:376-378`；`docs/internal/game/characters-and-equip_zh-Hans.md:322`；`docs/internal/game/progression-and-quest_zh-Hans.md:294` |
| L6 | 1833/1837 两段式扣费：检查并释放 `invMu` → `ConsumeItem` → 重新加锁复核间隙状态 → 状态已变则 `GrantItem` 退还 | 仅用于该组扣费链路 | `docs/internal/game/world-dungeon-explore_zh-Hans.md:379` |
| L7 | 不走 `lockPlayer` 的路径：装备与染色只用 `invMu`（是否有意待确认）；1051/1621 查询无锁；1803、成就回填等只在 `invMu` 内 | 与 L3 的差异需按具体 handler 区分 | `docs/internal/game/characters-and-equip_zh-Hans.md:311`、`:338`；`docs/internal/game/activity-and-commerce_zh-Hans.md:420`；`docs/internal/game/progression-and-quest_zh-Hans.md:294` |
| L8 | 五子棋扣注在 `GomokuManager.mu` 之外执行，扣费后重新取棋盘锁复核，不通过则退还 | 避免持棋盘锁调用自锁 `invMu` 的 `ConsumeItem` 造成锁序倒置 | `docs/internal/game/social-minigame-and-ability_zh-Hans.md:269` |
| L9 | 网络发送与广播在解锁后执行 | 区域状态、通知、1016 座位变更、离场清理均按此顺序 | `docs/internal/game/world-interact_zh-Hans.md:245`、`:284`；`docs/internal/game/world-dungeon-explore_zh-Hans.md:380` |

## 2. 幂等与去重规则

| 编号 | 规则 | 依据 |
| --- | --- | --- |
| D1 | `SeqDeduper` 保留最近 100 个 `seq_id`，与客户端 `MAX_CLIENT_RESEND_NUM` 一致；`pid==0` 或 `seqID==0` 不参与；1001/1003/1005/1007 不走去重；`OnPacket` 在路由前 `CheckAndMark`，命中即丢弃 | `docs/internal/game/social-minigame-and-ability_zh-Hans.md:249-257`、`:281`；`docs/internal/game/engine-and-login_zh-Hans.md:579-586` |
| D2 | 顶号判定为 `HasSession(pid) && (clientSeq > 0 \|\| serverSeq > 0)`，不成立时 `Clear` 窗口并让客户端重走 1005；新会话只在 `onlineByPID` 归属当前会话或无在线会话时 `Clear` | `docs/internal/game/social-minigame-and-ability_zh-Hans.md:255`；`docs/internal/game/engine-and-login_zh-Hans.md:582-584` |
| D3 | 领奖账本 `claims` 下按业务键写 `true`，日键为 `<key>:<YYYY-MM-DD>`；重复领取回 `StatusCode_REPEAT_GET_REWARD` | `docs/internal/game/activity-and-commerce_zh-Hans.md:91`、`:442`、`:529`；`docs/internal/game/progression-and-quest_zh-Hans.md:387` |
| D4 | 一次性账本 `ClaimedBoxes`、`DungeonTaskClaimed`、`AbyssClaimed`、`BossRushClaimed` 的检查与写入置于同一 `invMu` 临界区；重复请求不再发奖 | `docs/internal/game/world-dungeon-explore_zh-Hans.md:398`、`:337` |
| D5 | MP 结算以 `room.Settled` 与 `team.settledRooms[room.RoomID]` 双重拦截；`Room` / `SettledRoom` 未清空时拒绝再次开局 | `docs/internal/game/mp-and-photo_zh-Hans.md:392`、`:403`、`:416` |
| D6 | 发货与写账顺序按流程区分：1125 先 `saveMails` 再 `GrantItemsBatch`；2602 先写计数再发货、失败回滚；`claimProgressionGrantLocked` 为 `grant()` → `mark()` → `saveProgression` | `docs/internal/game/activity-and-commerce_zh-Hans.md:405`、`:446`；`docs/internal/game/progression-and-quest_zh-Hans.md:339`、`:352`、`:303-305` |
| D7 | 扣费失败即返回，不发货、不推进已购次数或保底；会话关闭由 `closeOnce` 保证 `conn.Close()` 与 `writeDone` 只执行一次 | `docs/internal/game/inventory-shop-gacha_zh-Hans.md:258-259`；`docs/internal/netx-and-dispatch/netx_zh-Hans.md:159`、`:277-278` |

## 3. 持久化原则

| 编号 | 规则 | 依据 |
| --- | --- | --- |
| S1 | `player_kv` 主键为 `(player_id, namespace, k)`，命名空间与 key 用 `namespace/key` 形式标注；`GetArchiveKV` / `SetArchiveKV` 是业务侧统一入口 | `docs/internal/config-and-store/store_zh-Hans.md:187-212`；`docs/internal/game/engine-and-login_zh-Hans.md:75` |
| S2 | 落库清单：`progression/state_json`、`inventory/items_json`、`shop/buy_counts_json`、`gacha/state_v2_json` 与 `gacha/history_json`（截断至末 500）、`world/state_json`、`world_ext/state_json`、`abyss_bossrush/state_json`、`garden` / `life` / `life_social` / `social_ext` 的 `state_json`、`mail/mails_v2_json`、`energy_vitality/buy_state_json` | `docs/internal/game/progression-and-quest_zh-Hans.md:84-89`；`docs/internal/game/inventory-shop-gacha_zh-Hans.md:51-54`；`docs/internal/game/world-dungeon-explore_zh-Hans.md:103-105`；`docs/internal/game/garden-life-pet_zh-Hans.md:107-115`；`docs/internal/game/activity-and-commerce_zh-Hans.md:103-115` |
| S3 | 只在内存、无持久键：在线会话与拒收表、去重窗口、`SceneManager` 五张 map、`WorldInteractManager` 的座位/篝火/月影点/天气、`MPManager` 的队伍与房间、五子棋盘 | `docs/internal/game/engine-and-login_zh-Hans.md:66`；`docs/internal/game/scene-and-sync_zh-Hans.md:86-87`；`docs/internal/game/world-interact_zh-Hans.md:52`、`:70`；`docs/internal/game/mp-and-photo_zh-Hans.md:159`；`docs/internal/game/social-minigame-and-ability_zh-Hans.md:49` |
| S4 | 「先存盘后发货」按流程落实：1125 在 `saveMails` 成功后才 `GrantItemsBatch`，写盘失败回 `StatusCode_SYS_ERR`；2602 先写计数再发货；月卡与码兑换为发货成功后写账，不合并成单一顺序 | `docs/internal/game/activity-and-commerce_zh-Hans.md:405`、`:446`、`:384`、`:386-388`；`docs/internal/game/progression-and-quest_zh-Hans.md:339` |
| S5 | store 不可用或 `pid==0` 时的降级：`commerceLoad` 读 `commerceFallback`、`extRouteLoadState` 返回空映射、世界状态写入直接返回 | `docs/internal/game/activity-and-commerce_zh-Hans.md:78`、`:94`；`docs/internal/game/world-dungeon-explore_zh-Hans.md:107` |
| S6 | 照片元数据存 `player_kv` 的 `photo_share/all` 单个 JSON，二进制写 `photoDir/<code>.webp` | `docs/internal/game/mp-and-photo_zh-Hans.md:160-161` |

## 4. 纪念服（`MemorialMode`）行为差异汇总

| 编号 | 模块 | 行为 | 依据 |
| --- | --- | --- | --- |
| M1 | 判定入口 | `e.cfg == nil \|\| e.cfg.Server.MemorialMode` 为真时走纪念服分支，配置为空也按纪念服处理 | `docs/internal/game/engine-and-login_zh-Hans.md:81`；`docs/internal/config-and-store/config_zh-Hans.md:256` |
| M2 | 登录 | 已有档案等级低于 `tables.MaxPlayerLevel` 时抬升并 `SavePlayer`；新档案 `initialLevel` 取上限；缺表回退 50；紧随 1006 发 1520 | `docs/internal/game/engine-and-login_zh-Hans.md:82-85`、`:407` |
| M3 | 场景进度 | 1872 响应把 8 个探索场景的 `process` 补到 `10000`，先复制真实进度再回填，不写 `SceneProgressMap` | `docs/internal/game/scene-and-sync_zh-Hans.md:150`、`:266` |
| M4 | 区域种子 | 未存档区域下发 `Unlock` / level 5，不写盘；已存档项覆盖种子；非纪念服保持 `Close` / level 0 | `docs/internal/game/world-interact_zh-Hans.md:213`、`:72` |
| M5 | 手册旗标 | 1861 把 `FlagIDs` 缺失项填为 `1` 到局部 `statuses`，不调用 `saveProgression` | `docs/internal/game/progression-and-quest_zh-Hans.md:250`、`:350` |
| M6 | 商业化 | 2102 直购下单模拟发货，开关关闭时回 `StatusCode_FAIL` | `docs/internal/game/activity-and-commerce_zh-Hans.md:294` |
| M7 | 补给邮件 | `gameplay.memorial_supply_mail` 默认 `true`，`false` 时回退单封欢迎邮件；`e.cfg == nil` 时仍按静态表构造补给邮件 | `docs/internal/game/activity-and-commerce_zh-Hans.md:296`、`:496`；`docs/internal/config-and-store/config_zh-Hans.md:258` |
| M8 | 商店 | `ShopType == 7` 走 MASTER 解锁分支，写入 `is_unlock_payment` 与 `char_achieve_paid`，1480 读取解锁状态 | `docs/internal/game/inventory-shop-gacha_zh-Hans.md:287`、`:328` |
| M9 | 术语边界 | 源码注释「纪念模式」与「纪念服」并存，文档统一写「纪念服（MemorialMode）」；三份静态表文档未出现该配置项，不据此推断其行为 | `docs/internal/game/activity-and-commerce_zh-Hans.md:516`；`.dev/docgen/glossary.md:217-221` |

## 5. 跨文档口径约定

| 编号 | 项 | 约定 | 依据 |
| --- | --- | --- | --- |
| K1 | 方向列 | 只写「客户端→服务端」或「服务端→客户端」，不写 `Req（上行）/Rsp（下行）` 代替方向 | `.dev/docgen/issues.md:22`；`.dev/docgen/template.md:282` |
| K2 | 行号引用 | `file.go:123`，区间 `file.go:123-130`，首次给完整仓库相对路径，不写 `L123` 或本机绝对路径 | `.dev/docgen/glossary.md:273-279` |
| K3 | 配置表引用 | `命名空间.子表`，点号两侧不加空格；数据文件写 `X.bytes`；源码裸名照抄 | `.dev/docgen/glossary.md:281-287` |
| K4 | opcode 写法 | 正文首次「数字 + 消息全名」，后续纯数字；协议清单 MsgID 列只写数字 | `.dev/docgen/glossary.md:288-297` |
| K5 | 术语与标识符 | 游戏概念按 `.dev/docgen/glossary.md` B 节固定译法；A 节标识符原样保留，不把 `item_i_d` 改成 `item_id`，不把状态码翻成中文替代原名 | `.dev/docgen/template.md:368-372`；`.dev/docgen/glossary.md:8-13` |
| K6 | 行数口径 | 头部覆盖源码用物理行数，差异列在待确认，本文不回改分片 | `.dev/docgen/issues.md:24`；`docs/internal/gamedata-and-protocoldata/gamedata-core_zh-Hans.md:9`；`docs/internal/game/activity-and-commerce_zh-Hans.md:503` |
| K7 | 文件后缀 | 当前分片文件无语言后缀；模板写 `*_zh-Hans.md`，英文阶段补 `*_en-US.md`，批量改名待统一处理 | `.dev/docgen/issues.md:23`；`.dev/docgen/template.md:4` |
| K8 | 纠错边界 | 发现文档与源码出入时，在本期可改文件内顺手修正并在汇报里注明「已顺手纠错 docs/...」；跨文件出入只上报 lead，不越权修改 | `docs/README_zh-Hans.md` 第 3 节；`.dev/docgen/issues.md:1-3` |
