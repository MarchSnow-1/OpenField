# 场景与移动同步

> 覆盖源码：`internal/game/scene.go`、`internal/game/engine.go`、`internal/config/config.go`
> 核对基线：`cfe74e9`
> 最后核对：2026-12-06

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 场景频道会话索引 | `scene.go:105-112`、`scene.go:132-215` | `SceneManager.channels` 按 `SceneKey{SceneID, ChannelID}` 分桶存放 `*netx.Session`，`Join` / `Leave` 维护分桶并返回同频道其他会话 |
| 在线实时状态缓存 | `scene.go:71-84`、`scene.go:316-387` | `PlayerLiveState` 缓存坐标、朝向、角色 ID、乐器状态与最近一帧同步消息，`UpdateLiveState` / `SetMusicalItem` / `SetPlayingMusicNote` 写入 |
| 移动同步待广播批次 | `scene.go:389-431`、`scene.go:438-491` | `EnqueueSyncRecord` 写入 `pendingSync`，`DrainPendingSync` 整体换出，`SuppressSync` / `ClearSyncSuppression` / `IsSyncSuppressed` 管理保护窗口 |
| 多人动作与持久姿态 | `scene.go:217-288`、`scene.go:493-535` | `keptActionStatus` 缓存 1016.status 与 1922 补发所需姿态，`multiAction` 记录参与组 |
| 频道查询与快照构造 | `scene.go:550-609`、`scene.go:616-788` | `PeerSnapshots` / `Peers` / `ActiveChannels`；`ResolveDefaultSpawn` / `BuildScenePlayerAt` / `BuildStarterCharacter` 提供出生点与角色快照 |
| 1206 按收件人距离裁剪 | `scene.go:98-119`、`scene.go:611-714`、`engine.go:324-377` | `planSceneSyncCull` 用边长等于半径的 XZ 网格分桶，只查 3x3 邻格，按收件人取半径内最近 `topN` 人；网格每频道每次 tick 只构建一次 |
| 1208 场景动作广播 | `scene.go:643-671` | `BroadcastSceneAction` 组装 `ServerSceneSyncDataNotice` 并按 peers 列表逐会话发送 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不解析 1201 / 1203 报文 | 分派在 `OnPacket`（`engine.go:437-473`），处理在 `handleChangeSceneChannel`（`engine.go:1774`）与 `handlePlayerSceneRecord`（`engine.go:2070`） |
| 不驱动同步节拍，不直接发出批量 1206 | 全局 ticker 在 `runSceneSyncLoop`（`engine.go:243-314`），批量组包在 `buildSceneSyncNoticeBatch`（`engine.go:2188`），发送在 `engine.go:344` 与 `engine.go:1805` |
| 不负责 TCP 帧、压缩与 `flag` 位掩码 | 由 `internal/netx/session.go` 完成（`session.go:157-227`、`session.go:397-418`） |
| 不负责玩家主档持久化 | `SceneManager` 的五张 map 在 `NewSceneManager` 中初始化（`scene.go:117-125`）；场景与频道写盘在 `handleChangeSceneChannel`（`engine.go:1900-1906`） |
| 不加载运行时静态游戏表 | `SceneManager` 不读表；场景出生点由 `Engine.resolveSceneSpawn` 优先查容器行（`engine.go:1830-1837`），再回退 `ResolveDefaultSpawn` 内置常量（`scene.go:616-641`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/game/engine.go` | `Engine` 持有 `scenes *SceneManager`，在业务链路中调用 `Join` / `Leave` / `EnqueueSyncRecord` | `engine.go:77`、`engine.go:1631`、`engine.go:2119` |
| `internal/netx` | `SceneManager` 把 `*netx.Session` 作为索引值，经 `SendJSON` / `SendRaw` 发出通知，不接触帧头与压缩 | `scene.go:107`、`scene.go:669`、`engine.go:203` |
| `internal/game/world_dungeon.go` | 1871 / 1872 场景进度列表由 `handleSceneProcessList` 处理，与 `SceneManager` 的五张 map 无读写关系 | `world_dungeon.go:1219-1256` |
| `internal/config` | 同步节拍与裁剪开关、半径、上限由 `Gateway` 段注入 `NewEngine`，`scene.go` 不读配置 | `config.go:176-195`、`engine.go:133-152` |

## 2. 核心数据结构与持久化

### 2.1 核心类型

| 类型 | 关键字段 | 单位与含义 | 位置 |
| --- | --- | --- | --- |
| `SceneKey` | `SceneID uint32`、`ChannelID uint32` | 场景编号与频道编号，作为 `channels` / `pendingSync` / `keptActionStatus` 三张 map 的复合键 | `scene.go:45-48` |
| `ScenePos` | `X int32`、`Y int32`、`Z int32` | 三维定点坐标，单位 1/100 米，与客户端 Vector3 线格式一致 | `scene.go:50-57` |
| `SceneRot` | `X int32`、`Y int32`、`Z int32` | 三维欧拉角，与客户端 Vector3 线格式一致 | `scene.go:59-66` |
| `PlayerLiveState` | `HasPos` / `Pos`、`HasRot` / `Rot`、`CharID`、`LastRecord` | 最新坐标与朝向、角色编号、最近一帧原始 PlayerRecorderData | `scene.go:71-84` |
| `PlayerLiveState` | `MusicalItemID`、`MusicalItemInstID`、`MusicalItemSource`、`PlayingNoteID`、`PlayingNoteStartMs` | 乐器物品号、实例号（int64）、来源、音符编号、起始毫秒时间戳 | `scene.go:77-81` |
| `PlayerLiveState` | `SuppressSyncUntil time.Time` | 多人动作入场保护窗口的截止时间 | `scene.go:82` |
| `PeerSnapshot` | `PlayerID uint32`、`Record *dynamicpb.Message` | 玩家编号与最近一帧原始移动同步消息，供晚入场 1206 补推 | `scene.go:89-92` |
| `sceneSyncCullPlan` | `PIDs []uint32` | 单个收件人按距离升序截断到 top-N 后的玩家顺序 | `scene.go:98-101` |
| `sceneSyncCullMover` | `PID uint32`、`Pos ScenePos` | 进入网格分桶的移动玩家与最新坐标 | `scene.go:105-109` |
| `sceneSyncGridCell` | `X int64`、`Z int64` | 水平 XZ 平面的网格单元坐标 | `scene.go:113-117` |
| `KeptActionStatus` | `Status map[string]any`、`PushType any` | 持久交互姿态与推送类型，供 1016.status 与 1922 补发 | `scene.go:97-100` |
| `SceneManager` | `mu sync.RWMutex`、`channels`、`live`、`pendingSync`、`multiAction`、`keptActionStatus` | 单把读写锁保护五张内存表 | `scene.go:105-112` |

`SceneManager` 共 6 个字段，其中 5 个是 map

### 2.2 五张 map 的键与值

| 字段 | 键 | 值 | 写入入口 | 位置 |
| --- | --- | --- | --- | --- |
| `channels` | `SceneKey` | `map[uint64]*netx.Session`，会话 ID 到会话 | `Join` / `Leave` | `scene.go:107`、`scene.go:166-179`、`scene.go:201-214` |
| `live` | 会话 ID `uint64` | `*PlayerLiveState` | `UpdateLiveState` / `SetMusicalItem` / `SetPlayingMusicNote` / `SuppressSync` | `scene.go:108`、`scene.go:321-387`、`scene.go:453-458` |
| `pendingSync` | `SceneKey` → 玩家编号 `uint32` | `[]*dynamicpb.Message`，待广播移动帧 | `EnqueueSyncRecord` / `SuppressSync` | `scene.go:109`、`scene.go:405-415`、`scene.go:460-467` |
| `multiAction` | 玩家编号 `uint32` | `[]uint32`，同一动作的参与组 | `SetMultiActionGroup` | `scene.go:110`、`scene.go:496-512` |
| `keptActionStatus` | `SceneKey` → 玩家编号 `uint32` | `KeptActionStatus` | `SetKeptActionStatus` | `scene.go:111`、`scene.go:234-241` |

### 2.3 常量

| 常量 | 值 | 用途 | 位置 |
| --- | --- | --- | --- |
| `DefaultGuideSceneID` | `100` | 新手创角与引导场景 | `scene.go:22` |
| `DefaultHubSceneID` | `9999` | 罗塔广场主大厅，默认出生点与未知场景回退 | `scene.go:27`、`scene.go:638-639` |
| `DefaultStarterCharID` | `101001` | 默认初始探索员角色 | `scene.go:32` |
| `DefaultStarterClothesID` | `4011013` | 初始角色默认服装 | `scene.go:37` |
| `DefaultStarterHairID` | `4011012` | 初始角色默认发型 | `scene.go:38` |
| `DefaultStarterWeaponID` | `1403401` | 初始角色默认武器 | `scene.go:39` |

### 2.4 持久化

**不持久化**

| 事实 | 依据 |
| --- | --- |
| 五张 map 由 `NewSceneManager` 在内存中构造，进程重启后为空 | `scene.go:117-125` |
| `SceneManager` 无文件或数据库读写路径 | `scene.go` 全文未导入 `database/sql`、`os` 或 store 包（`scene.go:8-16`） |
| 场景与频道的落库由上层 `handleChangeSceneChannel` 写 `profile.SceneID` / `profile.ChannelID` 完成 | `engine.go:1900-1906` |
| 玩家 KV 存档（1211 / 1213）由 `store.Store` 的 `GetArchiveKV` / `SetArchiveKV` 承担 | `engine.go:2430-2455`、`store.go:86-88` |

## 3. 协议与入口清单

### 3.1 协议清单

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 1007 | PlayerPingReq | 客户端→服务端 | `e.handlePlayerPing`（`engine.go:1701`） | `client_time_ms`：毫秒时间戳，JSON 中按字符串读取（`engine.go:1704-1706`） |
| 1008 | PlayerPingRsp | 服务端→客户端 | `e.handlePlayerPing`（`engine.go:1707`） | `client_time_ms` / `server_time_ms`：毫秒时间戳，均取 `time.Now().UnixMilli()`（`engine.go:1703-1710`） |
| 1016 | SceneDataNotice | 服务端→客户端 | `e.enterSceneAndBroadcastAt`（`engine.go:1668`） | `status`、`data`；`BuildScenePlayerAt` 提供 `char1.weaponId` / `weaponStar`、`Pos` / `Rot`，武器参数由 `sceneWeaponForCharacter` 解析（`scene.go:688-749`、`equipment.go:1157`） |
| 1201 | ChangeSceneChannelReq | 客户端→服务端 | `e.handleChangeSceneChannel`（`engine.go:466`、`engine.go:1774`） | `scene_id`、`channel_label` / `channel_id`、`pos` / `rot`（定点坐标，单位 1/100 米）、`target_player_label`（`engine.go:1778-1787`、`engine.go:1868-1887`） |
| 1202 | ChangeSceneChannelRsp | 服务端→客户端 | `e.handleChangeSceneChannel`（`engine.go:1794`、`engine.go:1807`、`engine.go:1899`） | `status`、`scene_id`、`channel_id`、`channel_label`，跟随失败时带 `target_player_id` |
| 1203 | PlayerSceneRecordReq | 客户端→服务端 | `e.handlePlayerSceneRecord`（`engine.go:468`、`engine.go:2070`） | `data` 为 `PlayerRecorderData`；`ping` 为毫秒值，超过 `100` 写回 `100`（`engine.go:2088-2108`） |
| 1206 | PlayerSceneSyncDataNotice | 服务端→客户端 | `e.buildSceneSyncNoticeBatch`（`engine.go:2188`）/ `e.buildSceneSyncNoticeBatchOrdered`（`engine.go:2199`）/ `e.buildSceneSyncNoticeBytes`（`engine.go:2155`） | `status`、`data[].player_id`、`data[].data[]`（PlayerRecorderData，含钳制后的 `ping`）；批量发送排除接收者本人（`engine.go:2224-2228`） |
| 1208 | ServerSceneSyncDataNotice | 服务端→客户端 | `(*SceneManager).BroadcastSceneAction`（`scene.go:648`）/ `e.broadcastScenePlayerUpdate`（`characters.go:1480`）/ `e.broadcastScenePlayerUpdateIfCharacter`（`characters.go:1492`）/ `e.broadcastSceneTimeSync`（`engine.go:2615`） | `data[].player_id`、`serverData[].action_type`；`SceneActionType_ENTER` / `SceneActionType_LEAVE` / `SceneActionType_UPDATE_EQUIP` / `SceneActionType_TOD_UPDATE`；`tod_time` 为 UTC+8 当日秒数（`world_interact.go:998-1000`） |
| 1213 | GetArchiveInfoReq | 客户端→服务端 | `e.handleGetArchiveInfo`（`engine.go:472`、`engine.go:2430`） | `key`：字符串，KV 存档键（`engine.go:2433`） |
| 1214 | GetArchiveInfoRsp | 服务端→客户端 | `e.handleGetArchiveInfo`（`engine.go:2451`） | `status`、`key`、`value`；教学类键在空值时默认回填（`engine.go:2443-2449`） |
| 1352 | PlayerTimeOffsetNotice | 服务端→客户端 | `e.broadcastTimeSync`（`engine.go:2660`）/ `e.notifyPlayerTimeOffset`（`engine.go:2680`） | `server_real_time`：Unix 毫秒时间戳；`player_time_offset`：秒级偏差，取 `0`（`engine.go:2667-2670`） |
| 1871 | SceneProcessListReq | 客户端→服务端 | `e.handleSceneProcessList`（`world_dungeon.go:1219`） | 处理器不读取请求字段（`world_dungeon.go:1219-1221`） |
| 1872 | SceneProcessListRsp | 服务端→客户端 | `e.handleSceneProcessList`（`world_dungeon.go:1252`） | `sceneProcessList[]{sceneId, process}`；`process` 为探索点数，MemorialMode 回填值 `10000`（`world_dungeon.go:1233-1237`） |
| 1922 | SceneInterActionPlayStatusNotice | 服务端→客户端 | `e.enterSceneAndBroadcastAt`（`engine.go:1661`） | `actionStatus`、`pushType`、`playerId`；每位有持久姿态的同频道玩家一帧，仅单播给新进玩家 |
| 1938 | ChatMsgRecordInitNotice | 服务端→客户端 | `e.enterSceneAndBroadcastAt`（`engine.go:1686`） | `msg`：场景频道近期聊天记录，来自 `e.sceneChatHist[SceneKey]`（`engine.go:1682-1689`） |

1204 `PlayerSceneRecordRsp` 存在于描述符，但 `handlePlayerSceneRecord` 明确不回发（`engine.go:2072-2074`）

### 3.2 `SceneManager` 公开入口

| 方法 | 位置 | 作用 |
| --- | --- | --- |
| `NewSceneManager` | `scene.go:117` | 初始化五张空 map |
| `Join` | `scene.go:132` | 按玩家编号清理旧条目后加入频道，返回其他会话 |
| `Leave` | `scene.go:185` | 移除会话、清理 live 与 pending 条目，返回剩余会话 |
| `SetKeptActionStatus` / `ClearKeptActionStatus` / `GetKeptActionStatus` | `scene.go:220` / `scene.go:247` / `scene.go:256` | 持久交互姿态的写、删、读 |
| `UpdateLiveState` | `scene.go:321` | 写坐标、朝向、角色与原始同步快照 |
| `SetMusicalItem` / `SetPlayingMusicNote` | `scene.go:351` / `scene.go:374` | 写乐器状态与演奏音符起始毫秒时间 |
| `EnqueueSyncRecord` / `DrainPendingSync` | `scene.go:392` / `scene.go:422` | 入队移动帧、整体换出待广播批次 |
| `SuppressSync` / `ClearSyncSuppression` / `IsSyncSuppressed` | `scene.go:438` / `scene.go:473` / `scene.go:486` | 设置、清除、查询同步保护窗口 |
| `SetMultiActionGroup` / `DissolveMultiActionGroup` | `scene.go:496` / `scene.go:517` | 记录与解散多人动作参与组 |
| `GetLiveState` / `PeerSnapshots` / `Peers` / `ActiveChannels` | `scene.go:540` / `scene.go:553` / `scene.go:592` / `scene.go:583` | 读取缓存、快照、会话列表与活跃频道数 |
| `planSceneSyncCull` | `scene.go:611` | 每频道构建一次网格，为一批收件人返回半径内按距离升序截断的 `topN` 列表 |
| `ResolveDefaultSpawn` | `scene.go:616` | 按场景编号返回内置出生点，容器缺失或未命中时由 `Engine.resolveSceneSpawn` 调用（`engine.go:1830-1837`） |
| `BroadcastSceneAction` | `scene.go:648` | 向 peers 广播 1208 |
| `BuildScenePlayer` / `BuildScenePlayerAt` / `BuildStarterCharacter` | `scene.go:678` / `scene.go:688` / `scene.go:754` | 构造 1016 / 1208 玩家快照与 1006 初始角色；`BuildScenePlayerAt` 显式接收武器配置 ID 与星级，避免底层回退覆盖调用方解析结果 |

## 4. 配置表依赖

### 4.1 静态表

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `ScenesConfigAsset.json`（容器场景行与 `ResolveDefaultSpawn` 内置副本） | `sceneID` | 按场景返回 `Born[0]×100` 定点出生坐标与朝向；`Engine.resolveSceneSpawn` 先查容器再回退内置表（`engine.go:1830-1837`、`scene.go:616-641`） | 容器与内置表都未命中时走 `default` 分支，返回场景 9999 的 `ScenePos{X:2415, Y:-1, Z:960}` / `SceneRot{Y:4436}`（`scene.go:638-639`） |

`scene.go` 不调用 `protocoldata.LoadFrom`，也不直接读取 OFPD 容器（`scene.go:8-16` 的导入列表）

### 4.2 运行参数

| 参数 | 来源 | 生效点 |
| --- | --- | --- |
| `cfg.Gateway.SceneSyncTPS` | 配置字段 `scene_sync_tps`（`config.go:181`），默认值 `5`（`config.go:246`） | `NewEngine` 取 `>0` 的值，再按 `>60` 钳到 `60`（`engine.go:139-145`）；`runSceneSyncLoop` 内 `<=0` 兜底 `5`（`engine.go:244-246`）；tick 间隔为 `time.Second / targetTPS`（`engine.go:248`） |
| `cfg.Gateway.SceneSyncCullEnabled` | 配置字段 `scene_sync_cull_enabled`（`config.go:185`），默认 `true`（`config.go:247`） | 关闭时 `sceneSyncCullPlans` 直接返回 nil，不建网格并回退遍历完整 `byPID`（`engine.go:356-359`） |
| `cfg.Gateway.SceneSyncCullRadiusM` / `SceneSyncCullMaxPeers` | `scene_sync_cull_radius_m` 默认 `80`（`config.go:248`），`scene_sync_cull_max_peers` 默认 `30`（`config.go:249`） | 半径乘 100 转定点单位；`planSceneSyncCull` 用半径作 XZ 网格边长并截断到 top-N（`engine.go:149-151`、`scene.go:611-714`）；非法值由 `Validate` 拒绝（`config.go:286-300`） |
| `cfg.Server.MemorialMode` | 配置项 `memorial_mode`，示例值 `true`（`configs/config.example.yaml:12`） | `handleSceneProcessList` 仅在响应列表里把 8 个探索场景的 `process` 补到 `10000`，不写回 `st.SceneProgressMap`（`world_dungeon.go:1222-1239`） |

`configs/config.example.yaml` 已写入 `scene_sync_tps: 5`、`scene_sync_cull_enabled: true`、`scene_sync_cull_radius_m: 80` 与 `scene_sync_cull_max_peers: 30`（`configs/config.example.yaml:57-79`）

该半径是 LOD 末级距离的近似值，不是客户端硬性剔除；关闭裁剪后不建网格，行为与改动前一致

## 5. 关键调用链与状态机

### 5.1 1203 → 缓存 → tick 批量 1206

上行 1203 经 `handlePlayerSceneRecord` 单次处理后不再回包：先 `recv1203.Add(1)`，解码 `data` 字段，按 `ping` 字段类型（字符串、int64、int32）把超过 `100` 的值写回 `100`，再依次检查保护窗口、写 live 缓存、入队（`engine.go:2254-2304`）。入队数据经 `proto.Clone` 复制，每个玩家在当前频道最多保留 4 帧（`scene.go:416-440`）

全局 ticker 每个 tick 调 `DrainPendingSync` 换出全部批次，按 `SceneKey` 取 `Peers`。裁剪开启时 `sceneSyncCullPlans` 为整个频道构建一次网格，逐收件人查询 3x3 邻格，按平方距离升序截断到 `topN`；`buildSceneSyncNoticeBatchOrdered` 只编码裁剪后的顺序，空顺序返回 false 而不发空 1206（`engine.go:324-348`、`engine.go:2199-2250`）

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as SceneManager
    participant T as Ticker
    participant P as Peer
    C->>E: 1203 PlayerSceneRecordReq
    E->>E: handlePlayerSceneRecord 钳制 ping 到 100
    E->>S: UpdateLiveState 写 live
    E->>S: EnqueueSyncRecord 写 pendingSync
    T->>S: DrainPendingSync
    S-->>T: 按 SceneKey 的待广播批次
    T->>E: planSceneSyncCull 裁剪并排序
    E->>E: buildSceneSyncNoticeBatchOrdered 排除本人
    E->>P: SendRaw 1206 PlayerSceneSyncDataNotice
```

### 5.2 1208 场景动作通知

1201 切频道先向旧频道发 LEAVE，再 `Join` 新频道并补发快照，最后向新频道其他会话发 ENTER（`engine.go:1842-1858`、`engine.go:1631-1698`）。`BroadcastSceneAction` 组装 `status` / `data` 后跳过 `player_id` 与 `actorPID` 相等的会话（`scene.go:652-669`）。TOD 对时由 ticker 的 30 秒分支驱动，只处理频道内至少 2 人的分组，每帧填同频道另一位玩家的编号作为见证（`engine.go:2631-2645`）

```mermaid
graph TD
    req_1201[1201 ChangeSceneChannelReq] --> act_leave[handleChangeSceneChannel 旧频道 Leave]
    act_leave --> notice_leave[1208 SceneActionType_LEAVE 给 oldPeers]
    notice_leave --> mgr_join[enterSceneAndBroadcastAt scenes.Join]
    mgr_join --> notice_1016[1016 SceneDataNotice]
    notice_1016 --> snap_1206[1206 PeerSnapshots 姿态补发]
    snap_1206 --> notice_enter[1208 SceneActionType_ENTER 给 peers]
    sync_loop[runSceneSyncLoop 30 秒分支] --> sync_tod[broadcastSceneTimeSync]
    sync_tod --> notice_tod[1208 SceneActionType_TOD_UPDATE]
```

LEAVE 还有两条触发路径：`OnDisconnect` 仅在 `!rejected` 时走 `Leave` 与 LEAVE 广播（`engine.go:353-359`）；`handlePlayerOffline` 先 `markSessionRejected` 并关闭连接，再在同一路径里 `Leave` 并广播 LEAVE（`engine.go:1722-1731`）

### 5.3 1213 → 1214 键值存档读取

`handleGetArchiveInfo` 读 `key`，在 `store != nil`、`pid != 0` 且 `key != ""` 时调 `GetArchiveKV`；空值时按教学类键回默认字符串，最后用 `SendJSON(1214, pkt.Head.PacketID, ...)` 回包（`engine.go:2430-2455`）

### 5.4 缓存状态迁移

| 状态 | 写入点 | 读取或清除点 | 作用 |
| --- | --- | --- | --- |
| `pendingSync[SceneKey][pid]` 最多 4 帧 | `EnqueueSyncRecord`（`scene.go:411-415`） | `DrainPendingSync` 整体换出（`scene.go:422-430`） | tick 之间累积移动帧 |
| `PlayerLiveState.SuppressSyncUntil` | `SuppressSync`（`scene.go:453-459`） | `ClearSyncSuppression`（`scene.go:478`）；入队与上行处理读取（`scene.go:398`、`engine.go:2110`） | 保护窗口内丢弃旧帧 |
| `multiAction[pid]` | `SetMultiActionGroup`（`scene.go:499-511`） | `DissolveMultiActionGroup`（`scene.go:523-534`） | 多人动作参与组 |
| `keptActionStatus` | `SetKeptActionStatus`（`scene.go:234-241`） | `GetKeptActionStatus`（`scene.go:256-265`） | 1016.status 与 1922 补发 |

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 方法 / 协程 | 运行位置 | 并发说明 |
| --- | --- | --- |
| `runSceneSyncLoop` | `NewEngine` 起的单个 goroutine（`engine.go:136`） | 单个 `time.NewTicker`（`engine.go:176`），串行处理每次 tick |
| `EnqueueSyncRecord` / `IsSyncSuppressed` / `UpdateLiveState` | 1203 处理协程（`engine.go:2110-2119`） | 多条 TCP 会话的 `OnPacket` 可并发调用，靠 `SceneManager.mu` 互斥 |
| `DrainPendingSync` / `Peers` / `PeerSnapshots` | tick 协程或登录协程 | 读方法用 `RLock`，写方法用 `Lock` |
| `BroadcastSceneAction` | 调用方协程（如 `engine.go:1693`、`engine.go:355`） | 逐 peer 调 `SendJSON`，不持有 `SceneManager.mu` |
| `Engine.metrics` 统计写入 | tick 协程的秒级窗口分支（`engine.go:214-252`） | 用 `metrics.mu` 与 `atomic.Uint64` 计数，与 `SceneManager.mu` 分开 |

### 6.2 锁顺序与临界区

| 顺序 | 操作 | 位置 |
| --- | --- | --- |
| 1 | `m.mu.Lock()` → 检查 `SuppressSyncUntil` → `proto.Clone` → 截断到 4 帧 → 写 `pendingSync` → `Unlock()` | `scene.go:396-416` |
| 2 | `m.mu.Lock()` → `drained := m.pendingSync` → `m.pendingSync = make(...)` → `Unlock()` | `scene.go:423-430` |
| 3 | `m.mu.Lock()` → `liveEntryForSessionLocked` 校验频道归属 → 写 `live` → `Unlock()` | `scene.go:295-314`、`scene.go:321-387` |
| 4 | `m.mu.RLock()` → 遍历 `channels` 取 peers 或 `live.LastRecord` → `RUnlock()` | `scene.go:553-577`、`scene.go:592-609` |
| 5 | `m.mu.RLock()` → 遍历频道 bucket 建立候选与收件人坐标 → 组网格 → 逐收件人查 9 格 → `RUnlock()` | `scene.go:611-714` |

tick 路径中 `m.mu` 在 `DrainPendingSync` 与 `Peers` 返回前释放，之后才调用 `buildSceneSyncNoticeBatch` 与 `peer.SendRaw`（`engine.go:191-206`）；源码中未见 `m.mu` 与 `metrics.mu` 或 netx `sendMu` 嵌套持有的路径

### 6.3 频道内广播顺序

| 场景 | 顺序来源 | 依据 |
| --- | --- | --- |
| `Peers` 返回的 peers 列表 | 遍历 `m.channels[key]` 这个 map，源码未定义固定遍历顺序 | `scene.go:601-608` |
| `BroadcastSceneAction` | 按传入 peers 切片顺序逐项 `SendJSON(1208, 0, notice)`，跳过 nil 与 actorPID | `scene.go:661-670` |
| `Join` / `Leave` 返回的 peers 列表 | 遍历 bucket map 构造切片 | `scene.go:171-177`、`scene.go:207-213` |
| 1206 批量中的玩家条目 | 裁剪开启时按 `plan.PIDs` 的距离升序写入；关闭裁剪时遍历 `byPID` map，顺序未定义 | `engine.go:333-340`、`engine.go:2199-2250` |
| 1208 TOD 见证编号 | 按分组切片下标 `(i+1)%len(peers)` 取同频道下一位玩家 | `engine.go:2638-2643` |

`SendJSON` 经 netx 的 `sendCh` 异步入队，跨会话的到达顺序不由 `SceneManager` 决定（`scene.go:669`、`engine.go:203`）

### 6.4 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 离线或尚未入频的会话不留 live 僵尸条目 | `liveEntryForSessionLocked` 只在会话位于 `SceneID != 0` 的 bucket 内时才创建或复用条目（`scene.go:295-314`） |
| 重放 1005 不会让同一玩家跨频道累积多条会话 | `Join` 先按玩家编号删除所有频道中的旧会话与 live 条目（`scene.go:138-153`），并清 pending 与 kept 缓存（`scene.go:154-164`） |
| 一次 tick 内入队的帧留到下一 tick | `DrainPendingSync` 把整张 map 换出并新建空 map（`scene.go:428-429`） |
| 保护窗口内的在途旧帧不入队 | `EnqueueSyncRecord` 在锁内检查 `SuppressSyncUntil`（`scene.go:398-399`），`handlePlayerSceneRecord` 在入队前再查一次（`engine.go:2110-2112`） |
| 1206 不回送玩家自己的移动记录 | `buildSceneSyncNoticeBatch` 跳过 `pid == excludePID`（`engine.go:2224-2228`），`excludePID` 取接收者 `PlayerInfo()`（`engine.go:247`、`engine.go:248`） |
| 1206 只包含半径内最近的 top-N | `planSceneSyncCull` 跳过本人、过滤 `distSq > radiusSq`、按距离升序截断到 `topN`（`scene.go:611-714`） |
| 裁剪不增加编码开销 | 逐收件人先得到 `plan.PIDs`，`buildSceneSyncNoticeBatchOrdered` 只编码这些玩家；空顺序返回 false（`engine.go:324-348`、`engine.go:2199-2250`） |
| 关闭裁剪完全不建网格 | `sceneSyncCullPlans` 在 `!e.sceneCullOn` 时直接返回 nil，早于候选收集（`engine.go:356-359`） |
| 1208 动作通知不发给动作发起者 | `BroadcastSceneAction` 跳过 `peerPID == actorPID`（`scene.go:665-668`） |
| 装备外观更新只针对当前场景角色 | `broadcastScenePlayerUpdateIfCharacter` 构造实时快照后比对 `char1.char_id` 与变更角色，不一致时不发送 1208（`characters.go:1492-1509`） |
| 放下乐器时清空演奏音符 | `SetMusicalItem` 在 `instID == 0` 时把 `MusicalItemSource`、`PlayingNoteID`、`PlayingNoteStartMs` 归零（`scene.go:360-363`） |

## 7. 关联测试与验收命令

### 7.1 测试清单

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestSceneSyncPingClamp` | 1203 的 `ping` 在频道快照与转发 1206 中钳制：`950` → `100`，`45` → `45`（`scene_sync_ping_test.go:69-104`） | `go test ./internal/game -run TestSceneSyncPingClamp -count=1` |
| `TestSceneTimeSyncNoticeShape` | 1208 TOD 帧经权威描述符编解码后 `action_type = SceneActionType_TOD_UPDATE`、`tod_time = 12345`（`r4_scene_time_test.go:16-75`） | `go test ./internal/game -run TestSceneTimeSyncNoticeShape -count=1` |
| `TestSceneProcessListMemorialBackfillsBigWorldScenes` | MemorialMode 下 1872 对 8 个探索场景回填 `process=10000`，且 `sceneId` 升序（`scene_process_test.go:15-47`） | `go test ./internal/game -run TestSceneProcessListMemorialBackfillsBigWorldScenes -count=1` |
| `TestSceneProcessListNonMemorialDoesNotForge` | 非 MemorialMode 空存档时 1872 的 `sceneProcessList` 为空（`scene_process_test.go:52-62`） | `go test ./internal/game -run TestSceneProcessListNonMemorialDoesNotForge -count=1` |
| `TestDungeonEnterTimesUnaffectedBySceneProgress` | 副本编号不进 1872 列表，`DungeonEnterCounts` 仍为 1（`scene_process_test.go:67-97`） | `go test ./internal/game -run TestDungeonEnterTimesUnaffectedBySceneProgress -count=1` |
| `TestBroadcastSceneActionSkipsActor` | `BroadcastSceneAction` 不向 `player_id` 等于发起者的会话发 1208，其他会话收到一条（`world_interact_test.go:522-548`） | `go test ./internal/game -run TestBroadcastSceneActionSkipsActor -count=1` |
| `TestSceneSnapshotAndEnterBroadcast` | 1016 全量快照中晚入场玩家可见同频道玩家，ENTER 1208 只发给他人（`engine_test.go:598-710`） | `go test ./internal/game -run TestSceneSnapshotAndEnterBroadcast -count=1` |
| `TestSceneWeaponSnapshotUsesEquippedConfig` | 1016 与 1208 ENTER 的 `char1.weaponId` / `weaponStar` 使用真实穿戴武器配置与星级（`scene_weapon_sync_test.go:107-144`） | `go test ./internal/game -run TestSceneWeaponSnapshotUsesEquippedConfig -count=1` |
| `TestEquipUpdateBroadcastsEquippedWeapon` | 1417 换武器后同频道他人收到 `SceneActionType_UPDATE_EQUIP` 与新的武器配置 ID、星级（`scene_weapon_sync_test.go:146-187`） | `go test ./internal/game -run TestEquipUpdateBroadcastsEquippedWeapon -count=1` |
| `TestSceneSyncCullTopNOrder` | 35 名半径内同伴只保留最近 30 名，1206 条目按距离升序且不含本人（`scene_sync_cull_test.go:116-159`） | `go test ./internal/game -run TestSceneSyncCullTopNOrder -count=1` |
| `TestSceneSyncCullExcludesOutsideRadius` | 20 米半径内只保留 10 米同伴，30 米外同伴不进计划（`scene_sync_cull_test.go:160-175`） | `go test ./internal/game -run TestSceneSyncCullExcludesOutsideRadius -count=1` |
| `TestSceneSyncCullDisabledKeepsLegacyBatch` | 关闭裁剪时 `sceneSyncCullPlans` 返回 nil，单条 1206 仍含全部 35 条（`scene_sync_cull_test.go:176-200`） | `go test ./internal/game -run TestSceneSyncCullDisabledKeepsLegacyBatch -count=1` |
| `TestSceneSyncCullMatchesNaive` | 79 名随机坐标下网格结果与全量两两计算的朴素结果逐项一致（`scene_sync_cull_test.go:201-272`） | `go test ./internal/game -run TestSceneSyncCullMatchesNaive -count=1` |
| `TestSceneSyncCullEmptyBatchOmits1206` | 半径内无同伴时计划为空且 `buildSceneSyncNoticeBatchOrdered` 返回 false，不发空 1206（`scene_sync_cull_test.go:273-291`） | `go test ./internal/game -run TestSceneSyncCullEmptyBatchOmits1206 -count=1` |
| `TestSceneSyncStartupMessagesBilingual` | 启动提示中英文键集一致，单条只渲染所选语言（`scene_sync_cull_test.go:292-318`） | `go test ./internal/game -run TestSceneSyncStartupMessagesBilingual -count=1` |
| `TestSceneSyncMessagesAligned` | 四语启动提示键集、非空条目与占位符一致，未支持取值回落 `en-US`（`messages_internal_test.go:24-59`） | `go test ./internal/game -run TestSceneSyncMessagesAligned -count=1` |

### 7.2 验收记录

上述 16 个测试以 `go test ./internal/game -run 'TestSceneSync|TestSceneTimeSyncNoticeShape|TestSceneProcessList|TestDungeonEnterTimesUnaffectedBySceneProgress|TestBroadcastSceneActionSkipsActor|TestSceneSnapshotAndEnterBroadcast|TestSceneWeaponSnapshotUsesEquippedConfig|TestEquipUpdateBroadcastsEquippedWeapon' -count=1` 合并执行，结果为 `ok openfield/internal/game`

包级命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game -v` | 运行该包全部测试 |
| `go test ./internal/game -race -v` | 在竞态检测下运行该包全部测试 |

`r4_scene_time_test.go:31` 用 `sharedClientRegistry(t)` 取注册表，`scene_sync_ping_test.go:70` 用 `newR2EngineHarness` 构造引擎
