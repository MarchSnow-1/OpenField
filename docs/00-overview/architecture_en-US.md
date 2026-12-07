# OpenField Global Architecture

> Source files: Entire repository (`cmd/`, `pkg/`, `protocoldata/`, `internal/`)
> Baseline commit: `4295a17`
> Last verified: 2026-12-07

## 1. Design Goals

1. Designed around Go's high-concurrency model, it adopts layered boundaries among the connection session layer (Session), the scene/channel-sharded Actor (Scene Shard), and an asynchronous persistence layer, avoiding coarse-grained global lock contention
2. The network transport layer is decoupled from domain logic: `internal/netx` handles only TCP frame unpacking, Snappy encoding/decoding, sequence numbers, and connection lifecycle; `internal/protocol` handles MsgID-to-descriptor mapping and Protobuf encoding/decoding; `internal/game` is split by business domain and collaborates through explicit interfaces
3. Without modifying the original client, integration is achieved through an external HTTP Dispatch, an OAuth compatibility layer, and a TCP gateway; static game tables are parsed at startup from an external OFPD protocol data container into a read-only in-memory index, enabling lock-free concurrent reads

`internal/protocol` holds the descriptor mapping and encoding/decoding entry points (`protocol/registry.go:43`, `registry.go:70`, `registry.go:230`); the `switch msgID` routing table is at `internal/game/engine.go:562-1173`

## 2. Layered Boundary Overview

| Layer | Directory / Entry Point | Responsibilities | Not Responsible For |
| --- | --- | --- | --- |
| Command-line assembly | `cmd/openfield/main.go`, `cmd/ofdecode`, `cmd/ofpack`, `cmd/ofbench` | Parse flags, load configuration, assemble the layers, start services concurrently, and exit on signals; none of these entry points handle game business logic | Business handlers, static table content |
| HTTP Dispatch / OAuth | `internal/dispatch/server.go` | 31 HTTP routes, OAuth callback whitelist, `TokenStore`, TLS certificates, and local port 443 listening (`dispatch-and-http_en-US.md:126-166`, `:168-198`, `:250-251`) | TCP frame unpacking, read-side Snappy decompression, session closure (`dispatch-and-http_en-US.md:27`) |
| TCP transport | `internal/netx/session.go`, `server.go` | Frame header/length validation, `flag&1` decompression, sequence numbers, session lifecycle, outbound queue (`netx_en-US.md:15-17`, `:99-137`, `:250-280`) | MsgID→business routing, HTTP Dispatch, static table loading (`netx_en-US.md:27`, `:30-31`) |
| Protocol registry | `internal/protocol/registry.go` | `ByMsgID` descriptor mapping, `DecodePacketHead`/`DecodeBody`, the `EncodeJSON`/`EncodeStatusOK` family (`dispatch-and-http_en-US.md:218-231`) | Business state machines; `switch msgID` is in `engine.go:562-1173` |
| Game business logic | `internal/game/engine.go` and per-domain handlers | Login handshake, heartbeat, scene synchronization, and business-domain state machines; `Engine` implements the three `netx.Handler` callbacks (`engine.go:391`, `:488`, `:202`) | Frame encoding/decoding, SQL dialects, static table loading |
| Persistence | `internal/store` | The `Store` interface with SQLite/MySQL dialects and 4 SQL tables; upper layers depend only on the interface (`store_en-US.md:11`, `:34-40`) | Business sequencing, password hashing, static tables, player state (`store_en-US.md:24-32`) |
| Permissions | `internal/permission`, `internal/console` | Tree nodes, parent-chain checks, grant and revoke, and the `op` / `deop` / `perm` console commands (`permission_en-US.md:9-20`) | Login authentication, chat protocols, database tables |
| Static data | `protocoldata`, `internal/gamedata` | Read-only decoding of the external OFPD container, the `Tables` in-memory index, and `warm` warm-up; `game` reads the index through query functions (`gamedata-core_en-US.md:34`, `gamedata-world-life_en-US.md:36`) | Writing back to the container or index files at runtime (`protocoldata_en-US.md:83`, `:101`) |

```mermaid
graph TD
    cmd_openfield[cmd/openfield main.go assembly] --> dispatch_srv[internal/dispatch HTTP and OAuth]
    cmd_openfield --> netx_srv[internal/netx TCP gateway]
    cmd_openfield --> game_engine[internal/game Engine]
    dispatch_srv --> store_pkg[internal/store Store interface]
    netx_srv --> protocol_reg[internal/protocol Registry]
    netx_srv --> game_engine
    game_engine --> store_pkg
    game_engine --> gamedata_tables[internal/gamedata Tables]
    protocoldata_pkg[External OFPD Container] --> protocol_reg
    protocoldata_pkg --> gamedata_tables
```

## 3. Process Startup Chain

The main startup chain of `openfield` is in Section 2 of `cmd/entrypoints_en-US.md`. Grouped by stage:

| Stage | Actions and Source Locations | Reference |
| --- | --- | --- |
| Configuration and logging | `flag.Parse()` → `config.Load(*cfgPath)` → `netx.SetDebug(true)` (conditional) → assemble standard output and asynchronous logging | `entrypoints_en-US.md:35-37`; `main.go:43-80` |
| Static table warm-up | `loadStaticData()`: `protocoldata.LoadFrom(path)` → `protocol.LoadRegistryBytes(data.NetDescriptors())` → `gamedata.LoadProtocolData(data)`; the user supplies the container through `-tables` or `server.tables_path` | `entrypoints_en-US.md:38-42`; `main.go:82-92` |
| Storage and permission bootstrap | `signal.NotifyContext` → `store.Open` → `permission.New(st)` → grant `admin` for each `cfg.Permission.BootstrapAdminUIDs` | `entrypoints_en-US.md:37`; `main.go:94-118`; `permission_en-US.md:105-115` |
| Engine construction and listener startup | Print version and counts → asynchronous update check → `dispatch.NewTokenStore(st)` → `game.NewEngine(cfg, reg, tokens, st)` → `engine.SetTables(tables)` → construct and start dispatch / game-tcp / conditional log-tcp | `entrypoints_en-US.md:43`; `main.go:120-162` |
| Console and exit | `console.NewWithLanguageAndPermissions(engine, cfg.Console.Language, permManager)` → `<-ctx.Done()` → close logs → `wg.Wait()`; `defer st.Close()` precedes `defer stop()` | `entrypoints_en-US.md:44`; `main.go:164-175` |

## 4. Ports and Configuration Overview

| Port | Service | Configuration Item | Default Value | Startup Location | Reference |
| --- | --- | --- | --- | --- | --- |
| `18881` | HTTP Dispatch | `dispatch.listen_addr` | `0.0.0.0:18881` | `dispatchSrv.Start` (`main.go:109`) | `config_en-US.md:78`; `dispatch-and-http_en-US.md:250` |
| `443` | OAuth HTTPS | `dispatch.oauth_listen_addr` | `0.0.0.0:443` | `tlsSrv` inside `dispatchSrv.Start` (`server.go:352-360`, `:387`) | `config_en-US.md:79`; `dispatch-and-http_en-US.md:251` |
| `11001` | Game TCP gateway | `gateway.listen_addr` | `0.0.0.0:11001` | `netx.NewServer("game-tcp", ...)` (`main.go:94`, `:110`) | `config_en-US.md:100`; `entrypoints_en-US.md:239` |
| `21001` | Log TCP channel | `gateway.log_listen_addr` | `0.0.0.0:21001` | `netx.NewServer("log-tcp", ...)`, started conditionally (`main.go:95`, `:111-113`) | `config_en-US.md:101`; `entrypoints_en-US.md:240`, `:243` |

| Key Configuration Item | Value / Behavior | Reference |
| --- | --- | --- |
| `gateway.snappy_threshold_bytes` | `1024`; when the threshold is exceeded, outbound packets set `flag=1` | `config_en-US.md:102`; `entrypoints_en-US.md:202` |
| `gateway.read_timeout_seconds` | source default `300`, while `configs/config.yaml:44` and `config.example.yaml:53` set `60`; YAML overrides the default | `config_en-US.md:103`, `:338` |
| `gateway.scene_sync_tps` | default `5`; in `NewEngine`, `<=0` resolves to `5` and `>60` is clamped to `60`; culling defaults on with a `80` m radius and a `30` peer cap | `config_en-US.md:104`, `:259`, `:342` |
| `storage.driver` / `storage.dsn` | `sqlite` / `./data/openfield.db` | `config_en-US.md:110-114`; `entrypoints_en-US.md:195-199` |
| `server.region` / `server.memorial_mode` | `jp_global_prod` / `true` | `config_en-US.md:67`, `:71` |
| `gameplay.memorial_supply_mail` | default `true`; when disabled, the all-items supply mail is not injected | `config_en-US.md:120`, `:258` |

The full set of configuration fields and validation branches is in `internal/config-and-store/config.md`

## 5. Data Flow Overview

```mermaid
sequenceDiagram
    participant C as Client
    participant N as netx.Session
    participant P as protocol.Registry
    participant E as Engine.OnPacket
    participant S as store.Store
    C->>N: TCP frame headLen + PacketHead + Payload
    N->>N: readLoop length validation, flag&1 decompression
    N->>P: DecodePacketHead and name lookup via ByMsgID
    N->>E: Handler.OnPacket(pkt)
    E->>E: rejection gate, authentication gate, seqDedup, switch msgID
    E->>S: GetArchiveKV / SetArchiveKV
    S-->>E: QueryRowContext / UPSERT result
    E->>N: SendRaw / SendJSON
    N->>N: encode, threshold compression, non-blocking enqueue to sendCh
    N-->>C: writeLoop drains and Flushes
```

| Step | Key Functions and Behavior | Reference |
| --- | --- | --- |
| Acceptance | `Server.Accept` → `nextSessID.Add(1)` → `NewSession` → `go serveSession` → `sess.Run` | `netx_en-US.md:185-189` |
| Unpacking | 2-byte big-endian `headLen`; `maxHeadLen = 4096`, `maxBodyLen = 2*1024*1024`; out-of-range stops parsing that stream | `netx_en-US.md:15`, `:109-115`; `entrypoints_en-US.md:293-294` |
| Decompression | `head.Flag&1 == 1` → `snappy.DecodedLen` pre-check → `snappy.Decode` → length re-check; `Registry.DecodeBody` follows the same rule | `netx_en-US.md:17`, `:130-137`; `dispatch-and-http_en-US.md:226` |
| Pre-routing | `ByMsgID` misses are recorded as `Unknown_<MsgID>`; `onPacket` calls `handler.OnPacket`; `Engine.OnPacket` passes through the rejection gate, authentication gate, and `CheckAndMark` dedup in order, then enters `switch msgID` | `netx_en-US.md:47`, `:191`; `engine.go:377-393`, `:423-435` |
| Dispatch | 299 `case` clauses cover 301 opcodes, including `case 1901, 1903, 1905`; delegated to sub-handlers such as `worldInteract`, `mp`, `photos`, and `gomoku` | `engine.go:562-1173`; `engine-and-login_en-US.md:89` |
| Storage | `handleSetArchiveInfo` / `handleGetArchiveInfo` go through `SetArchiveKV` / `GetArchiveKV` down to a single-dialect UPSERT and `QueryRowContext` | `store_en-US.md:183`, `:249`, `:272-302` |
| Response | `SendRaw` / `SendJSON` → `sendRawInternal` encodes, compresses by threshold, and frames; `1002/1004/1006/1008` use `seq_id=0`, the rest use `seq.Add(1)` | `netx_en-US.md:155-157`, `:192`, `:126` |
| Outbound queue | non-blocking enqueue into `sendCh` (capacity `256`) under `sendMu.RLock()`, with `Close()` when full; `writeLoop` drains at most 32 frames per round before `Flush`; `FlushAndClose` is used for takeover / disconnect | `netx_en-US.md:20`, `:59`, `:113`, `:193`, `:212-223` |

1203 is fire-and-forget and does not reply with 1204 (`scene-and-sync_en-US.md:158`; `engine.go:2256-2258`); an unregistered-route `Req` is replied to with the adjacent `Rsp` via `EncodeStatusOKRspOnly` (`engine.go:1165-1176`)

## 6. Module Dependency Matrix

| Module | Dependencies | Callers / Depended On By | Reference |
| --- | --- | --- | --- |
| `cmd/openfield` | `config`, `console`, `dispatch`, `game`, `gamedata`, `netx`, `permission`, `protocol`, `store`, `protocoldata` | Command-line startup | `main.go:22-37`; `entrypoints_en-US.md:31-44` |
| `cmd/ofdecode` / `cmd/ofpack` | `pcapreader`, `protocol`, `protocoldata` | Capture decoding and container packing | `entrypoints_en-US.md`; `pkg_en-US.md` |
| `internal/config` | `gopkg.in/yaml.v3` | injected into `dispatch`, `game`, `netx`, `store` | `config_en-US.md:11`, `:34-43` |
| `internal/store` | `config.StorageConfig`; drivers registered via blank imports | `dispatch` and `game` depend only on the `Store` interface | `store_en-US.md:11`, `:34-40` |
| `internal/protocol` | descriptor data from `protocoldata` | `netx` uses it for encoding/decoding; `game` uses it for fallback responses | `dispatch-and-http_en-US.md:218-231`; `protocoldata_en-US.md:112` |
| `internal/netx` | `internal/protocol` | `game.Engine` is injected as the `Handler`; no reverse dependency on the `game` package | `netx_en-US.md:33-38`; `engine.go:391`, `engine.go:488`, `engine.go:202` |
| `internal/dispatch` | `config`, `store.AccountStore` | started by `startService` in `main.go`; the console calls the 15-method interface of `Engine` | `dispatch-and-http_en-US.md:33-41`; `main.go:109` |
| `internal/game` | `config`, `dispatch`, `gamedata`, `netx`, `protocol`, `store` | `netx.NewServer` holds `Engine` as the `Handler` | `engine.go:27-32`, `:71-97` |
| `internal/permission` | `internal/store.ArchiveKVStore` | `cmd/openfield` bootstraps administrators at startup, and `internal/console` dispatches `op` / `deop` / `perm` through `PermissionService` | `permission_en-US.md:9-20`; `main.go:113-118`; `console_permission.go:21-29` |
| `internal/gamedata` / `protocoldata` | `protocoldata` container → `gamedata.Tables` → `game` queries | `game` does not read configuration tables directly | `gamedata-core_en-US.md:34`; `gamedata-world-life_en-US.md:36` |

## 7. Reading Index

| Architecture Layer | Shard Document |
| --- | --- |
| Command-line entry points and toolchain | `cmd/entrypoints.md`, `pkg/pkg.md` |
| Configuration and persistence | `internal/config-and-store/config.md`, `internal/config-and-store/store.md`, `internal/permission/permission.md` |
| Transport and HTTP | `internal/netx-and-dispatch/netx.md`, `internal/netx-and-dispatch/dispatch-and-http.md` |
| Static data | `internal/gamedata-and-protocoldata/protocoldata.md`, `gamedata-core_en-US.md`, `gamedata-world-life_en-US.md` |
| Engine, scene, and world | `internal/game/engine-and-login.md`, `scene-and-sync_en-US.md`, `world-interact_en-US.md`, `world-dungeon-explore_en-US.md` |
| Characters, economy, and progression | `internal/game/characters-and-equip.md`, `inventory-shop-gacha_en-US.md`, `progression-and-quest_en-US.md`, `activity-and-commerce_en-US.md` |
| Life, multiplayer, and social | `internal/game/garden-life-pet.md`, `mp-and-photo_en-US.md`, `social-minigame-and-ability_en-US.md` |
| Protocol index and global conventions | `00-overview/protocol-index.md`, `00-overview/conventions-and-gotchas.md` |
