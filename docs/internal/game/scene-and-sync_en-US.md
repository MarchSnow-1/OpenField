# Scene and Movement Synchronization

> Source files: `internal/game/scene.go`, `internal/game/engine.go`, `internal/config/config.go`
> Baseline commit: `cfe74e9`
> Last verified: 2026-12-06

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation location | Description |
| --- | --- | --- |
| Scene channel session index | `scene.go:105-112`, `scene.go:132-215` | `SceneManager.channels` buckets `*netx.Session` by `SceneKey{SceneID, ChannelID}`; `Join` / `Leave` maintain the buckets and return other sessions in the same channel |
| Live real-time state cache | `scene.go:71-84`, `scene.go:316-387` | `PlayerLiveState` caches coordinates, orientation, character ID, musical item state, and the most recent sync frame; `UpdateLiveState` / `SetMusicalItem` / `SetPlayingMusicNote` write to it |
| Movement sync pending-broadcast batch | `scene.go:389-431`, `scene.go:438-491` | `EnqueueSyncRecord` writes to `pendingSync`, `DrainPendingSync` swaps out the whole batch, and `SuppressSync` / `ClearSyncSuppression` / `IsSyncSuppressed` manage the guard window |
| Multi-player actions and persistent posture | `scene.go:217-288`, `scene.go:493-535` | `keptActionStatus` caches the 1016.status and the posture needed for 1922 re-send, while `multiAction` records the participant group |
| Channel queries and snapshot construction | `scene.go:550-609`, `scene.go:616-788` | `PeerSnapshots` / `Peers` / `ActiveChannels`; `ResolveDefaultSpawn` / `BuildScenePlayerAt` / `BuildStarterCharacter` provide spawn points and character snapshots |
| Per-recipient 1206 distance culling | `scene.go:98-119`, `scene.go:611-714`, `engine.go:324-377` | `planSceneSyncCull` buckets movers on an XZ grid whose cell size equals the radius and checks only the 3x3 neighbourhood, then returns the nearest `topN` peers inside each recipient's radius; the grid is built once per channel per tick |
| 1208 scene action broadcast | `scene.go:643-671` | `BroadcastSceneAction` assembles `ServerSceneSyncDataNotice` and sends it session by session following the peers list |

### 1.2 Out-of-Scope Items

| Out-of-scope item | Basis |
| --- | --- |
| Does not parse 1201 / 1203 packets | Dispatch happens in `OnPacket` (`engine.go:437-473`); handling happens in `handleChangeSceneChannel` (`engine.go:1774`) and `handlePlayerSceneRecord` (`engine.go:2070`) |
| Does not drive the sync tick and does not directly send batched 1206 | The global ticker is in `runSceneSyncLoop` (`engine.go:243-314`), batch assembly is in `buildSceneSyncNoticeBatch` (`engine.go:2188`), and sending happens at `engine.go:344` and `engine.go:1805` |
| Does not handle TCP framing, compression, or the `flag` bitmask | Handled by `internal/netx/session.go` (`session.go:157-227`, `session.go:397-418`) |
| Does not persist the player's main profile | The five maps of `SceneManager` are initialized in `NewSceneManager` (`scene.go:117-125`); scene and channel are written to disk in `handleChangeSceneChannel` (`engine.go:1900-1906`) |
| Does not load runtime static game tables | `SceneManager` reads no tables; `Engine.resolveSceneSpawn` prefers the container row (`engine.go:1830-1837`) and then falls back to the built-in `ResolveDefaultSpawn` constants (`scene.go:616-641`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/game/engine.go` | `Engine` holds `scenes *SceneManager` and calls `Join` / `Leave` / `EnqueueSyncRecord` in the business flow | `engine.go:77`, `engine.go:1631`, `engine.go:2119` |
| `internal/netx` | `SceneManager` uses `*netx.Session` as the index value and sends notifications via `SendJSON` / `SendRaw` without touching frame headers or compression | `scene.go:107`, `scene.go:669`, `engine.go:203` |
| `internal/game/world_dungeon.go` | The 1871 / 1872 scene-progress list is handled by `handleSceneProcessList` and has no read/write relationship with the five maps of `SceneManager` | `world_dungeon.go:1219-1256` |
| `internal/config` | The sync tick plus the culling switch, radius, and cap are injected into `NewEngine` from the `Gateway` section; `scene.go` does not read configuration | `config.go:176-195`, `engine.go:133-152` |

## 2. Core Data Structures and Persistence

### 2.1 Core Types

| Type | Key fields | Units and meaning | Location |
| --- | --- | --- | --- |
| `SceneKey` | `SceneID uint32`, `ChannelID uint32` | Scene number and channel number, used as the composite key of the three maps `channels` / `pendingSync` / `keptActionStatus` | `scene.go:45-48` |
| `ScenePos` | `X int32`, `Y int32`, `Z int32` | Three-dimensional fixed-point coordinates in units of 1/100 meter, consistent with the client's Vector3 wire format | `scene.go:50-57` |
| `SceneRot` | `X int32`, `Y int32`, `Z int32` | Three-dimensional Euler angles, consistent with the client's Vector3 wire format | `scene.go:59-66` |
| `PlayerLiveState` | `HasPos` / `Pos`, `HasRot` / `Rot`, `CharID`, `LastRecord` | Latest coordinates and orientation, character ID, and the most recent raw frame of `PlayerRecorderData` | `scene.go:71-84` |
| `PlayerLiveState` | `MusicalItemID`, `MusicalItemInstID`, `MusicalItemSource`, `PlayingNoteID`, `PlayingNoteStartMs` | Musical item ID, instance ID (int64), source, note ID, and start timestamp in milliseconds | `scene.go:77-81` |
| `PlayerLiveState` | `SuppressSyncUntil time.Time` | Deadline of the guard window for entry into a multi-player action | `scene.go:82` |
| `PeerSnapshot` | `PlayerID uint32`, `Record *dynamicpb.Message` | Player ID and the most recent raw movement sync frame, used for 1206 catch-up for late joiners | `scene.go:89-92` |
| `sceneSyncCullPlan` | `PIDs []uint32` | One recipient's player order sorted by distance and truncated to top-N | `scene.go:98-101` |
| `sceneSyncCullMover` | `PID uint32`, `Pos ScenePos` | One moving player and its latest position for grid bucketing | `scene.go:105-109` |
| `sceneSyncGridCell` | `X int64`, `Z int64` | Grid cell coordinates on the horizontal XZ plane | `scene.go:113-117` |
| `KeptActionStatus` | `Status map[string]any`, `PushType any` | Persistent interaction posture and push type, used for 1016.status and 1922 re-send | `scene.go:97-100` |
| `SceneManager` | `mu sync.RWMutex`, `channels`, `live`, `pendingSync`, `multiAction`, `keptActionStatus` | A single read-write lock protects the five in-memory maps | `scene.go:105-112` |

`SceneManager` has 6 fields in total, 5 of which are maps

### 2.2 Keys and Values of the Five Maps

| Field | Key | Value | Write entry point | Location |
| --- | --- | --- | --- | --- |
| `channels` | `SceneKey` | `map[uint64]*netx.Session`, session ID to session | `Join` / `Leave` | `scene.go:107`, `scene.go:166-179`, `scene.go:201-214` |
| `live` | Session ID `uint64` | `*PlayerLiveState` | `UpdateLiveState` / `SetMusicalItem` / `SetPlayingMusicNote` / `SuppressSync` | `scene.go:108`, `scene.go:321-387`, `scene.go:453-458` |
| `pendingSync` | `SceneKey` → player ID `uint32` | `[]*dynamicpb.Message`, movement frames awaiting broadcast | `EnqueueSyncRecord` / `SuppressSync` | `scene.go:109`, `scene.go:405-415`, `scene.go:460-467` |
| `multiAction` | Player ID `uint32` | `[]uint32`, participant group of the same action | `SetMultiActionGroup` | `scene.go:110`, `scene.go:496-512` |
| `keptActionStatus` | `SceneKey` → player ID `uint32` | `KeptActionStatus` | `SetKeptActionStatus` | `scene.go:111`, `scene.go:234-241` |

### 2.3 Constants

| Constant | Value | Purpose | Location |
| --- | --- | --- | --- |
| `DefaultGuideSceneID` | `100` | New-character creation and tutorial scene | `scene.go:22` |
| `DefaultHubSceneID` | `9999` | Rota Plaza main hub, default spawn point and fallback for unknown scenes | `scene.go:27`, `scene.go:638-639` |
| `DefaultStarterCharID` | `101001` | Default starting Explorer character | `scene.go:32` |
| `DefaultStarterClothesID` | `4011013` | Default outfit of the starting character | `scene.go:37` |
| `DefaultStarterHairID` | `4011012` | Default hairstyle of the starting character | `scene.go:38` |
| `DefaultStarterWeaponID` | `1403401` | Default weapon of the starting character | `scene.go:39` |

### 2.4 Persistence

**Not persisted**

| Fact | Basis |
| --- | --- |
| The five maps are constructed in memory by `NewSceneManager` and are empty after a process restart | `scene.go:117-125` |
| `SceneManager` has no file or database read/write path | `scene.go` does not import `database/sql`, `os`, or a store package anywhere in the file (`scene.go:8-16`) |
| Scene and channel persistence is done by the upper layer `handleChangeSceneChannel` writing `profile.SceneID` / `profile.ChannelID` | `engine.go:1900-1906` |
| Player KV archives (1211 / 1213) are handled by `GetArchiveKV` / `SetArchiveKV` of `store.Store` | `engine.go:2430-2455`, `store.go:86-88` |

## 3. Protocol and Entry-Point Inventory

### 3.1 Protocol Inventory

| MsgID | Message name | Direction | Handler | Key fields and units |
| --- | --- | --- | --- | --- |
| 1007 | PlayerPingReq | Client → Server | `e.handlePlayerPing` (`engine.go:1701`) | `client_time_ms`: millisecond timestamp, read as a string in JSON (`engine.go:1704-1706`) |
| 1008 | PlayerPingRsp | Server → Client | `e.handlePlayerPing` (`engine.go:1707`) | `client_time_ms` / `server_time_ms`: millisecond timestamps, both taken from `time.Now().UnixMilli()` (`engine.go:1703-1710`) |
| 1016 | SceneDataNotice | Server → Client | `e.enterSceneAndBroadcastAt` (`engine.go:1668`) | `status`, `data`; `BuildScenePlayerAt` supplies `char1.weaponId` / `weaponStar`, `Pos` / `Rot`, and the weapon arguments come from `sceneWeaponForCharacter` (`scene.go:688-749`, `equipment.go:1157`) |
| 1201 | ChangeSceneChannelReq | Client → Server | `e.handleChangeSceneChannel` (`engine.go:466`, `engine.go:1774`) | `scene_id`, `channel_label` / `channel_id`, `pos` / `rot` (fixed-point coordinates, unit 1/100 meter), `target_player_label` (`engine.go:1778-1787`, `engine.go:1868-1887`) |
| 1202 | ChangeSceneChannelRsp | Server → Client | `e.handleChangeSceneChannel` (`engine.go:1794`, `engine.go:1807`, `engine.go:1899`) | `status`, `scene_id`, `channel_id`, `channel_label`; includes `target_player_id` when following fails |
| 1203 | PlayerSceneRecordReq | Client → Server | `e.handlePlayerSceneRecord` (`engine.go:468`, `engine.go:2070`) | `data` is `PlayerRecorderData`; `ping` is a millisecond value, and values above `100` are written back as `100` (`engine.go:2088-2108`) |
| 1206 | PlayerSceneSyncDataNotice | Server → Client | `e.buildSceneSyncNoticeBatch` (`engine.go:2188`)/ `e.buildSceneSyncNoticeBatchOrdered` (`engine.go:2199`)/ `e.buildSceneSyncNoticeBytes` (`engine.go:2155`) | `status`, `data[].player_id`, `data[].data[]` (`PlayerRecorderData`, including the clamped `ping`); batch sending excludes the recipient itself (`engine.go:2224-2228`) |
| 1208 | ServerSceneSyncDataNotice | Server → Client | `(*SceneManager).BroadcastSceneAction` (`scene.go:648`)/ `e.broadcastScenePlayerUpdate` (`characters.go:1480`)/ `e.broadcastScenePlayerUpdateIfCharacter` (`characters.go:1492`)/ `e.broadcastSceneTimeSync` (`engine.go:2615`) | `data[].player_id`, `serverData[].action_type`; `SceneActionType_ENTER` / `SceneActionType_LEAVE` / `SceneActionType_UPDATE_EQUIP` / `SceneActionType_TOD_UPDATE`; `tod_time` is the number of seconds into the current day in UTC+8 (`world_interact.go:998-1000`) |
| 1213 | GetArchiveInfoReq | Client → Server | `e.handleGetArchiveInfo` (`engine.go:472`, `engine.go:2430`) | `key`: string, KV archive key (`engine.go:2433`) |
| 1214 | GetArchiveInfoRsp | Server → Client | `e.handleGetArchiveInfo` (`engine.go:2451`) | `status`, `key`, `value`; tutorial keys are backfilled with defaults when empty (`engine.go:2443-2449`) |
| 1352 | PlayerTimeOffsetNotice | Server → Client | `e.broadcastTimeSync` (`engine.go:2660`)/ `e.notifyPlayerTimeOffset` (`engine.go:2680`) | `server_real_time`: Unix millisecond timestamp; `player_time_offset`: offset in seconds, set to `0` (`engine.go:2667-2670`) |
| 1871 | SceneProcessListReq | Client → Server | `e.handleSceneProcessList` (`world_dungeon.go:1219`) | The handler does not read request fields (`world_dungeon.go:1219-1221`) |
| 1872 | SceneProcessListRsp | Server → Client | `e.handleSceneProcessList` (`world_dungeon.go:1252`) | `sceneProcessList[]{sceneId, process}`; `process` is the exploration point count, backfilled to `10000` in MemorialMode (`world_dungeon.go:1233-1237`) |
| 1922 | SceneInterActionPlayStatusNotice | Server → Client | `e.enterSceneAndBroadcastAt` (`engine.go:1661`) | `actionStatus`, `pushType`, `playerId`; one frame per same-channel player with a persistent posture, unicast only to the newly joined player |
| 1938 | ChatMsgRecordInitNotice | Server → Client | `e.enterSceneAndBroadcastAt` (`engine.go:1686`) | `msg`: recent chat history of the scene channel, from `e.sceneChatHist[SceneKey]` (`engine.go:1682-1689`) |

1204 `PlayerSceneRecordRsp` exists in the descriptor, but `handlePlayerSceneRecord` explicitly does not send a reply (`engine.go:2072-2074`)

### 3.2 Public Entry Points of SceneManager

| Method | Location | Effect |
| --- | --- | --- |
| `NewSceneManager` | `scene.go:117` | Initializes the five empty maps |
| `Join` | `scene.go:132` | Removes old entries by player ID, then joins the channel and returns other sessions |
| `Leave` | `scene.go:185` | Removes the session, clears `live` and `pending` entries, and returns the remaining sessions |
| `SetKeptActionStatus` / `ClearKeptActionStatus` / `GetKeptActionStatus` | `scene.go:220` / `scene.go:247` / `scene.go:256` | Write, delete, and read of persistent interaction postures |
| `UpdateLiveState` | `scene.go:321` | Writes coordinates, orientation, character, and the raw sync snapshot |
| `SetMusicalItem` / `SetPlayingMusicNote` | `scene.go:351` / `scene.go:374` | Writes musical item state and the start time of the playing note in milliseconds |
| `EnqueueSyncRecord` / `DrainPendingSync` | `scene.go:392` / `scene.go:422` | Enqueues movement frames and swaps out the whole pending-broadcast batch |
| `SuppressSync` / `ClearSyncSuppression` / `IsSyncSuppressed` | `scene.go:438` / `scene.go:473` / `scene.go:486` | Sets, clears, and queries the sync guard window |
| `SetMultiActionGroup` / `DissolveMultiActionGroup` | `scene.go:496` / `scene.go:517` | Records and dissolves multi-player action participant groups |
| `GetLiveState` / `PeerSnapshots` / `Peers` / `ActiveChannels` | `scene.go:540` / `scene.go:553` / `scene.go:592` / `scene.go:583` | Reads caches, snapshots, session lists, and the active channel count |
| `planSceneSyncCull` | `scene.go:611` | Builds the channel grid once and returns each recipient's distance-sorted `topN` list inside the radius |
| `ResolveDefaultSpawn` | `scene.go:616` | Returns the built-in spawn point for a given scene ID and is used by `Engine.resolveSceneSpawn` when the container is absent or misses (`engine.go:1830-1837`) |
| `BroadcastSceneAction` | `scene.go:648` | Broadcasts 1208 to peers |
| `BuildScenePlayer` / `BuildScenePlayerAt` / `BuildStarterCharacter` | `scene.go:678` / `scene.go:688` / `scene.go:754` | Constructs 1016 / 1208 player snapshots and the 1006 starting character; `BuildScenePlayerAt` receives the weapon config ID and star explicitly so the base payload cannot overwrite the caller's resolution |

## 4. Configuration Table Dependencies

### 4.1 Static Tables

| Table name | Primary key | Purpose | Behavior when missing |
| --- | --- | --- | --- |
| `ScenesConfigAsset.json` (container scene rows and the built-in copy in `ResolveDefaultSpawn`) | `sceneID` | Returns `Born[0]×100` fixed-point spawn coordinates and orientation per scene; `Engine.resolveSceneSpawn` reads the container first and falls back to the built-in table (`engine.go:1830-1837`, `scene.go:616-641`) | When both the container and the built-in table miss, the `default` branch returns scene 9999's `ScenePos{X:2415, Y:-1, Z:960}` / `SceneRot{Y:4436}` (`scene.go:638-639`) |

`scene.go` does not call `protocoldata.LoadFrom` and does not read an OFPD container directly (see the import list at `scene.go:8-16`)

### 4.2 Runtime Parameters

| Parameter | Source | Point of effect |
| --- | --- | --- |
| `cfg.Gateway.SceneSyncTPS` | Config field `scene_sync_tps` (`config.go:181`), default value `5` (`config.go:246`) | `NewEngine` takes the `>0` value and clamps it to `60` when `>60` (`engine.go:139-145`); `runSceneSyncLoop` falls back to `5` when `<=0` (`engine.go:244-246`); the tick interval is `time.Second / targetTPS` (`engine.go:248`) |
| `cfg.Gateway.SceneSyncCullEnabled` | Config field `scene_sync_cull_enabled` (`config.go:185`), default `true` (`config.go:247`) | When disabled, `sceneSyncCullPlans` returns nil without building a grid and falls back to walking the full `byPID` (`engine.go:356-359`) |
| `cfg.Gateway.SceneSyncCullRadiusM` / `SceneSyncCullMaxPeers` | `scene_sync_cull_radius_m` defaults to `80` (`config.go:248`), `scene_sync_cull_max_peers` to `30` (`config.go:249`) | The radius is multiplied by 100 into fixed-point units; `planSceneSyncCull` uses it as the XZ cell size and truncates to top-N (`engine.go:149-151`, `scene.go:611-714`); `Validate` rejects illegal values (`config.go:286-300`) |
| `cfg.Server.MemorialMode` | Config item `memorial_mode`, example value `true` (`configs/config.example.yaml:12`) | `handleSceneProcessList` only backfills `process` to `10000` for the 8 exploration scenes in the response list and does not write back to `st.SceneProgressMap` (`world_dungeon.go:1222-1239`) |

`configs/config.example.yaml` contains `scene_sync_tps: 5`, `scene_sync_cull_enabled: true`, `scene_sync_cull_radius_m: 80`, and `scene_sync_cull_max_peers: 30` (`configs/config.example.yaml:57-79`)

The radius approximates the last-LOD distance rather than a hard client cull; disabling culling builds no grid and restores the pre-change behaviour

## 5. Key Call Chains and State Machines

### 5.1 1203 → Cache → tick-batched 1206

Uplink 1203 is processed once by `handlePlayerSceneRecord` and is not replied to: first `recv1203.Add(1)`, then the `data` field is decoded; depending on the `ping` field type (string, int64, int32), values above `100` are written back as `100`; then the guard window is checked, the `live` cache is written, and the frame is enqueued (`engine.go:2254-2304`). Enqueued data is copied via `proto.Clone`, and at most 4 frames are kept per player in the current channel (`scene.go:416-440`)

On every tick, the global ticker calls `DrainPendingSync` to swap out the entire batch and gets `Peers` by `SceneKey`. With culling on, `sceneSyncCullPlans` builds the channel grid once, queries the 3x3 neighbourhood per recipient, sorts by squared distance, and truncates to `topN`; `buildSceneSyncNoticeBatchOrdered` encodes only that order, and an empty order returns false so no empty 1206 is sent (`engine.go:324-348`, `engine.go:2199-2250`)

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant S as SceneManager
    participant T as Ticker
    participant P as Peer
    C->>E: 1203 PlayerSceneRecordReq
    E->>E: handlePlayerSceneRecord clamps ping to 100
    E->>S: UpdateLiveState writes live
    E->>S: EnqueueSyncRecord writes pendingSync
    T->>S: DrainPendingSync
    S-->>T: pending broadcast batch by SceneKey
    T->>E: planSceneSyncCull culls and sorts
    E->>E: buildSceneSyncNoticeBatchOrdered excludes self
    E->>P: SendRaw 1206 PlayerSceneSyncDataNotice
```

### 5.2 1208 Scene Action Notifications

A 1201 channel switch first sends LEAVE to the old channel, then joins the new channel and re-sends snapshots, and finally sends ENTER to the other sessions in the new channel (`engine.go:1842-1858`, `engine.go:1631-1698`). After assembling `status` / `data`, `BroadcastSceneAction` skips sessions whose `player_id` equals `actorPID` (`scene.go:652-669`). TOD time alignment is driven by the ticker's 30-second branch; it only processes groups with at least 2 players in the channel, and each frame fills in the ID of another player in the same channel as a witness (`engine.go:2631-2645`)

```mermaid
graph TD
    req_1201[1201 ChangeSceneChannelReq] --> act_leave[handleChangeSceneChannel Leave on old channel]
    act_leave --> notice_leave[1208 SceneActionType_LEAVE to oldPeers]
    notice_leave --> mgr_join[enterSceneAndBroadcastAt scenes.Join]
    mgr_join --> notice_1016[1016 SceneDataNotice]
    notice_1016 --> snap_1206[1206 PeerSnapshots posture re-send]
    snap_1206 --> notice_enter[1208 SceneActionType_ENTER to peers]
    sync_loop[runSceneSyncLoop 30-second branch] --> sync_tod[broadcastSceneTimeSync]
    sync_tod --> notice_tod[1208 SceneActionType_TOD_UPDATE]
```

LEAVE has two additional trigger paths: `OnDisconnect` goes through `Leave` and the LEAVE broadcast only when `!rejected` (`engine.go:353-359`); `handlePlayerOffline` first calls `markSessionRejected` and closes the connection, then leaves and broadcasts LEAVE in the same path (`engine.go:1722-1731`)

### 5.3 1213 → 1214 Key-Value Archive Read

`handleGetArchiveInfo` reads `key` and calls `GetArchiveKV` when `store != nil`, `pid != 0`, and `key != ""`; when the value is empty, it returns the default string for tutorial keys, and finally replies with `SendJSON(1214, pkt.Head.PacketID, ...)` (`engine.go:2430-2455`)

### 5.4 Cache State Transitions

| State | Write point | Read or clear point | Effect |
| --- | --- | --- | --- |
| `pendingSync[SceneKey][pid]`, at most 4 frames | `EnqueueSyncRecord` (`scene.go:411-415`) | `DrainPendingSync` swaps out the whole map (`scene.go:422-430`) | Accumulates movement frames between ticks |
| `PlayerLiveState.SuppressSyncUntil` | `SuppressSync` (`scene.go:453-459`) | `ClearSyncSuppression` (`scene.go:478`); read during enqueue and uplink processing (`scene.go:398`, `engine.go:2110`) | Discards old frames within the guard window |
| `multiAction[pid]` | `SetMultiActionGroup` (`scene.go:499-511`) | `DissolveMultiActionGroup` (`scene.go:523-534`) | Multi-player action participant group |
| `keptActionStatus` | `SetKeptActionStatus` (`scene.go:234-241`) | `GetKeptActionStatus` (`scene.go:256-265`) | 1016.status and 1922 re-send |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Method / goroutine | Execution location | Concurrency notes |
| --- | --- | --- |
| `runSceneSyncLoop` | A single goroutine started by `NewEngine` (`engine.go:136`) | A single `time.NewTicker` (`engine.go:176`); each tick is processed serially |
| `EnqueueSyncRecord` / `IsSyncSuppressed` / `UpdateLiveState` | 1203 processing goroutine (`engine.go:2110-2119`) | `OnPacket` from multiple TCP sessions may be called concurrently and are mutually excluded by `SceneManager.mu` |
| `DrainPendingSync` / `Peers` / `PeerSnapshots` | Tick goroutine or login goroutine | Read methods use `RLock` and write methods use `Lock` |
| `BroadcastSceneAction` | Caller's goroutine (e.g., `engine.go:1693`, `engine.go:355`) | Calls `SendJSON` for each peer without holding `SceneManager.mu` |
| `Engine.metrics` statistics writes | The tick goroutine's second-level window branch (`engine.go:214-252`) | Counts with `metrics.mu` and `atomic.Uint64`, separate from `SceneManager.mu` |

### 6.2 Lock Ordering and Critical Sections

| Order | Operation | Location |
| --- | --- | --- |
| 1 | `m.mu.Lock()` → check `SuppressSyncUntil` → `proto.Clone` → truncate to 4 frames → write `pendingSync` → `Unlock()` | `scene.go:396-416` |
| 2 | `m.mu.Lock()` → `drained := m.pendingSync` → `m.pendingSync = make(...)` → `Unlock()` | `scene.go:423-430` |
| 3 | `m.mu.Lock()` → `liveEntryForSessionLocked` verifies channel ownership → write `live` → `Unlock()` | `scene.go:295-314`, `scene.go:321-387` |
| 4 | `m.mu.RLock()` → iterate `channels` to get peers or `live.LastRecord` → `RUnlock()` | `scene.go:553-577`, `scene.go:592-609` |
| 5 | `m.mu.RLock()` → iterate the channel bucket to build candidates and recipient origins → build the grid → query 9 cells per recipient → `RUnlock()` | `scene.go:611-714` |

On the tick path, `m.mu` is released before `DrainPendingSync` and `Peers` return, and `buildSceneSyncNoticeBatch` and `peer.SendRaw` are called only afterwards (`engine.go:191-206`); the source shows no path where `m.mu` is held nested with `metrics.mu` or netx `sendMu`

### 6.3 In-Channel Broadcast Ordering

| Scenario | Source of ordering | Basis |
| --- | --- | --- |
| The peers list returned by `Peers` | Iterates the `m.channels[key]` map; the source does not define a fixed iteration order | `scene.go:601-608` |
| `BroadcastSceneAction` | Calls `SendJSON(1208, 0, notice)` item by item in the order of the supplied peers slice, skipping nil and `actorPID` | `scene.go:661-670` |
| The peers list returned by `Join` / `Leave` | Iterates the bucket map to construct the slice | `scene.go:171-177`, `scene.go:207-213` |
| Player entries in the 1206 batch | With culling on, writes in `plan.PIDs` distance order; with culling off, iterates the `byPID` map in an undefined order | `engine.go:333-340`, `engine.go:2199-2250` |
| 1208 TOD witness ID | Takes the next player in the same channel by group slice index `(i+1)%len(peers)` | `engine.go:2638-2643` |

`SendJSON` is enqueued asynchronously via netx's `sendCh`, so the arrival order across sessions is not determined by `SceneManager` (`scene.go:669`, `engine.go:203`)

### 6.4 Invariants

| Invariant | Implementation |
| --- | --- |
| Offline sessions or sessions not yet in a channel leave no zombie `live` entries | `liveEntryForSessionLocked` creates or reuses an entry only when the session is in a bucket with `SceneID != 0` (`scene.go:295-314`) |
| Replaying 1005 does not cause the same player to accumulate multiple sessions across channels | `Join` first deletes old sessions and `live` entries in all channels by player ID (`scene.go:138-153`) and clears the `pending` and `kept` caches (`scene.go:154-164`) |
| Frames enqueued within a tick are kept until the next tick | `DrainPendingSync` swaps out the entire map and creates a new empty map (`scene.go:428-429`) |
| In-flight old frames within the guard window are not enqueued | `EnqueueSyncRecord` checks `SuppressSyncUntil` under the lock (`scene.go:398-399`), and `handlePlayerSceneRecord` checks again before enqueueing (`engine.go:2110-2112`) |
| 1206 does not send a player's own movement record back | `buildSceneSyncNoticeBatch` skips `pid == excludePID` (`engine.go:2224-2228`), where `excludePID` is taken from the recipient's `PlayerInfo()` (`engine.go:247`, `engine.go:248`) |
| A 1206 contains only the nearest top-N peers inside the radius | `planSceneSyncCull` skips self, filters `distSq > radiusSq`, sorts by distance, and truncates to `topN` (`scene.go:611-714`) |
| Culling adds no encoding cost | Each recipient gets `plan.PIDs` first, and `buildSceneSyncNoticeBatchOrdered` encodes only those players; an empty order returns false (`engine.go:324-348`, `engine.go:2199-2250`) |
| Disabling culling builds no grid at all | `sceneSyncCullPlans` returns nil when `!e.sceneCullOn`, before candidate collection (`engine.go:356-359`) |
| 1208 action notifications are not sent to the action initiator | `BroadcastSceneAction` skips `peerPID == actorPID` (`scene.go:665-668`) |
| Equipment appearance updates target only the character currently shown in the scene | `broadcastScenePlayerUpdateIfCharacter` builds the live snapshot, compares `char1.char_id` with the changed character, and sends no 1208 when they differ (`characters.go:1492-1509`) |
| Putting down a musical item clears the playing note | When `instID == 0`, `SetMusicalItem` resets `MusicalItemSource`, `PlayingNoteID`, and `PlayingNoteStartMs` to zero (`scene.go:360-363`) |

## 7. Related Tests and Acceptance Commands

### 7.1 Test Inventory

| Test function | What it verifies | Command |
| --- | --- | --- |
| `TestSceneSyncPingClamp` | 1203 `ping` is clamped in channel snapshots and forwarded 1206: `950` → `100`, `45` → `45` (`scene_sync_ping_test.go:69-104`) | `go test ./internal/game -run TestSceneSyncPingClamp -count=1` |
| `TestSceneTimeSyncNoticeShape` | After the 1208 TOD frame is encoded and decoded via the authoritative descriptor, `action_type = SceneActionType_TOD_UPDATE` and `tod_time = 12345` (`r4_scene_time_test.go:16-75`) | `go test ./internal/game -run TestSceneTimeSyncNoticeShape -count=1` |
| `TestSceneProcessListMemorialBackfillsBigWorldScenes` | In MemorialMode, 1872 backfills `process=10000` for the 8 exploration scenes and `sceneId` is in ascending order (`scene_process_test.go:15-47`) | `go test ./internal/game -run TestSceneProcessListMemorialBackfillsBigWorldScenes -count=1` |
| `TestSceneProcessListNonMemorialDoesNotForge` | With an empty archive outside MemorialMode, the 1872 `sceneProcessList` is empty (`scene_process_test.go:52-62`) | `go test ./internal/game -run TestSceneProcessListNonMemorialDoesNotForge -count=1` |
| `TestDungeonEnterTimesUnaffectedBySceneProgress` | Dungeon IDs do not enter the 1872 list, and `DungeonEnterCounts` remains `1` (`scene_process_test.go:67-97`) | `go test ./internal/game -run TestDungeonEnterTimesUnaffectedBySceneProgress -count=1` |
| `TestBroadcastSceneActionSkipsActor` | `BroadcastSceneAction` does not send 1208 to the session whose `player_id` equals the initiator, while other sessions receive one (`world_interact_test.go:522-548`) | `go test ./internal/game -run TestBroadcastSceneActionSkipsActor -count=1` |
| `TestSceneSnapshotAndEnterBroadcast` | In the full 1016 snapshot, a late-joining player can see other players in the same channel, while ENTER 1208 is sent only to others (`engine_test.go:598-710`) | `go test ./internal/game -run TestSceneSnapshotAndEnterBroadcast -count=1` |
| `TestSceneWeaponSnapshotUsesEquippedConfig` | `char1.weaponId` / `weaponStar` in 1016 and 1208 ENTER use the real equipped weapon config and star (`scene_weapon_sync_test.go:107-144`) | `go test ./internal/game -run TestSceneWeaponSnapshotUsesEquippedConfig -count=1` |
| `TestEquipUpdateBroadcastsEquippedWeapon` | After a 1417 weapon change, channel peers receive `SceneActionType_UPDATE_EQUIP` with the new weapon config ID and star (`scene_weapon_sync_test.go:146-187`) | `go test ./internal/game -run TestEquipUpdateBroadcastsEquippedWeapon -count=1` |
| `TestSceneSyncCullTopNOrder` | With 35 peers inside the radius only the nearest 30 remain, 1206 entries are distance-sorted, and self is absent (`scene_sync_cull_test.go:116-159`) | `go test ./internal/game -run TestSceneSyncCullTopNOrder -count=1` |
| `TestSceneSyncCullExcludesOutsideRadius` | A 20 m radius keeps only the 10 m peer and excludes the 30 m peer from the plan (`scene_sync_cull_test.go:160-175`) | `go test ./internal/game -run TestSceneSyncCullExcludesOutsideRadius -count=1` |
| `TestSceneSyncCullDisabledKeepsLegacyBatch` | With culling off `sceneSyncCullPlans` returns nil and one 1206 still carries all 35 entries (`scene_sync_cull_test.go:176-200`) | `go test ./internal/game -run TestSceneSyncCullDisabledKeepsLegacyBatch -count=1` |
| `TestSceneSyncCullMatchesNaive` | With 79 random positions the grid result matches the brute-force all-pairs result entry by entry (`scene_sync_cull_test.go:201-272`) | `go test ./internal/game -run TestSceneSyncCullMatchesNaive -count=1` |
| `TestSceneSyncCullEmptyBatchOmits1206` | With no peer inside the radius the plan is empty and `buildSceneSyncNoticeBatchOrdered` returns false, so no empty 1206 is sent (`scene_sync_cull_test.go:273-291`) | `go test ./internal/game -run TestSceneSyncCullEmptyBatchOmits1206 -count=1` |
| `TestSceneSyncStartupMessagesBilingual` | The Chinese and English startup messages share keys and each line renders only the selected language (`scene_sync_cull_test.go:292-318`) | `go test ./internal/game -run TestSceneSyncStartupMessagesBilingual -count=1` |
| `TestSceneSyncMessagesAligned` | All four startup tables share keys, non-empty entries, and placeholders, and unsupported values fall back to `en-US` (`messages_internal_test.go:24-59`) | `go test ./internal/game -run TestSceneSyncMessagesAligned -count=1` |

### 7.2 Acceptance Record

The 16 tests above were run together with `go test ./internal/game -run 'TestSceneSync|TestSceneTimeSyncNoticeShape|TestSceneProcessList|TestDungeonEnterTimesUnaffectedBySceneProgress|TestBroadcastSceneActionSkipsActor|TestSceneSnapshotAndEnterBroadcast|TestSceneWeaponSnapshotUsesEquippedConfig|TestEquipUpdateBroadcastsEquippedWeapon' -count=1`, and the result was `ok openfield/internal/game`

Package-level commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/game -v` | Runs all tests in this package |
| `go test ./internal/game -race -v` | Runs all tests in this package with race detection enabled |

`r4_scene_time_test.go:31` obtains the registry with `sharedClientRegistry(t)`, and `scene_sync_ping_test.go:70` constructs the engine with `newR2EngineHarness`
