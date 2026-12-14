# OpenField Architecture Overview

OpenField is an OverField-compatible server that leaves the original client untouched, running the launcher compatibility layer and the game gateway in a single process
This document covers layer boundaries, the startup and shutdown backbone, and request data flow. The protocol index lists message IDs and handlers, and [Concurrency and Invariants](concurrency-and-invariants_en-US.md) states the hard locking and persistence constraints

## Design Goals

- Leave the client binary untouched, integrating with it through three external entries: HTTP Dispatch, the OAuth compatibility layer, and the TCP gateway
- Decouple transport from gameplay: `internal/netx` handles framing, decompression, and connection lifecycle, `internal/game` handles business state machines, and the `netx.Handler` interface sits between them
- Decode static game tables from an external OFPD container into read-only in-memory indexes at startup, so runtime reads stay lock-free and the container is not written back
- Funnel persistence through the `Store` interface in `internal/store`, keeping SQL dialects out of the business layer so SQLite and MySQL stay interchangeable
- Keep hot sync paths off coarse global locks: scene state is grouped by channel, player writes lock by shard, and logs flow through a bounded async queue
- Locking and queue details appear in [Concurrency and Invariants](concurrency-and-invariants_en-US.md)

## Layer Boundaries

| Layer | Directory | Owns | Does not own |
| --- | --- | --- | --- |
| CLI wiring | `cmd/openfield` | Flag parsing, config loading, layer assembly, concurrent service startup, signal shutdown | Any gameplay logic |
| HTTP Dispatch and OAuth | `internal/dispatch` | Launcher endpoints, login callback allowlist, token store, TLS listeners | TCP framing and game session state |
| TCP transport | `internal/netx` | Length-prefixed framing, Snappy decompression, sequence numbers, outbound queue, connection lifecycle | MsgID routing and static table loading |
| Protocol registry | `internal/protocol` | Descriptor mapping, packet head and body codecs, JSON and fallback status replies | Business state machines |
| Gameplay | `internal/game` | Login handshake, heartbeats, scene sync, and per-domain handlers | Frame codecs, SQL dialects, container parsing |
| Persistence | `internal/store` | Account, player profile, and key-value archive interfaces with both drivers | Business sequencing and password-hash rules |
| Static data | `protocoldata`, `internal/gamedata` | Read-only container decoding, in-memory index building and lookup | Runtime write-back |
| Config, permissions, console | `internal/config`, `internal/permission`, `internal/console` | Strongly typed config, permission-tree checks, local and in-game commands | Login auth and protocol codecs |

Ownership heuristic: ask who holds the state first — connections belong to `netx`, rules to `game`, durable data to `store`, read-only tables to `gamedata`

## Component Diagram

```mermaid
graph TD
    MAIN[cmd/openfield wiring] --> DISPATCH[dispatch HTTP and OAuth]
    MAIN --> NETX[netx TCP gateway]
    MAIN --> ENGINE[game Engine]
    MAIN --> STORE[store Store interface]
    DISPATCH --> STORE
    NETX --> PROTOCOL[protocol registry]
    NETX --> ENGINE
    ENGINE --> STORE
    ENGINE --> TABLES[gamedata read-only indexes]
    CONTAINER[External OFPD container] --> PROTOCOL
    CONTAINER --> TABLES
```

- The wiring layer centrally holds references to every concrete implementation, while other layers depend mainly on interfaces or read-only data
- `netx` does not depend back on the `game` package. `Engine` implements `netx.Handler` through three callbacks and is injected into the gateway
- The tool entrypoints `cmd/ofdecode`, `cmd/ofpack`, and `cmd/ofbench` share protocol and container code with the main server but stay outside the runtime path

## Startup and Graceful Shutdown Backbone

The entrypoint is `main` and `loadStaticData` in `cmd/openfield/main.go`, and the backbone runs in six steps:

1. Config and logging: `config.Load` reads YAML over built-in defaults. Logs flow through a bounded async queue to both console and rotated files, blocking when full instead of dropping
2. Static data warm-up: `protocoldata.LoadFrom` decodes the container, `protocol.LoadRegistryBytes` builds the registry, and `gamedata.LoadProtocolData` builds the read-only indexes. Any failure exits the process instead of falling back to empty tables
3. Storage init: `store.Open` opens the database by driver, and `permission.New` builds the permission manager plus any configured bootstrap administrators
4. Engine wiring: `game.NewEngine` constructs the engine and starts the scene-sync ticker, and `engine.SetTables` injects the indexes. Local console and in-game chat share one command implementation
5. Concurrent services: Dispatch, game TCP, and log TCP each run in their own goroutine via `startService`. Any service error cancels the shared context so every component exits together
6. Signal shutdown: `signal.NotifyContext` captures termination signals. After all services finish, the async log queue drains and then the function returns, so the deferred store close runs last

The condensed wiring skeleton runs in this order, with error handling and shared-context cancellation following the six steps above:

```go
cfg, err := config.Load(*cfgPath)
data, err := protocoldata.LoadFrom(tablesPath)
reg, err := protocol.LoadRegistryBytes(data.NetDescriptors())
tables, err := gamedata.LoadProtocolData(data)
st, err := store.Open(ctx, store.Config{Driver: cfg.Storage.Driver, DSN: cfg.Storage.DSN})
tokens := dispatch.NewTokenStore(st)
engine := game.NewEngine(cfg, reg, tokens, st)
engine.SetTables(tables)
dispatchSrv := dispatch.NewServer(cfg, tokens)
readTimeout := time.Duration(cfg.Gateway.ReadTimeoutSeconds) * time.Second
gameTCP := netx.NewServer("game-tcp", cfg.Gateway.ListenAddr, reg, engine, cfg.Gateway.SnappyThresholdBytes, readTimeout)
go dispatchSrv.Start(ctx)
go gameTCP.Start(ctx)
```

Container path resolution goes flag, then config, then the working-directory default
Startup refuses to run without a container, so local testing needs a container matching the client version

## The Four Ports

| Port | Service | Config key | Notes |
| --- | --- | --- | --- |
| `18881` | HTTP Dispatch | `dispatch.listen_addr` | Launcher login and notice endpoints, hardcoded in the client, so a change needs a forwarding layer |
| `443` | OAuth HTTPS | `dispatch.oauth_listen_addr` | WebView login callback channel; a certificate failure disables this listener only, leaving other services running |
| `11001` | Game TCP gateway | `gateway.listen_addr` | Main client connection carrying login and all gameplay packets |
| `21001` | Client log channel | `gateway.log_listen_addr` | Log upload entry that listens when set and different from the main port; empty config disables the whole listener |

Other key settings include the Snappy compression threshold, read timeout, scene-sync tick rate, and same-screen culling radius
Defaults are defined by `Default` in `internal/config/config.go`, and YAML fields overwrite the defaults they set

## Request Data Flow

```mermaid
sequenceDiagram
    participant C as Client
    participant N as netx session
    participant E as Engine
    participant S as Store
    C->>N: TCP frame
    N->>N: Frame, validate, decompress
    N->>E: OnPacket
    E->>E: Reject gate, auth gate, dedup
    E->>S: Read or write archive
    S-->>E: Result
    E->>N: SendRaw or SendJSON
    N->>N: Encode, compress, enqueue
    N-->>C: Batched flush
```

- Accept: the gateway spawns a dedicated reader goroutine per session, while writes share one buffered outbound queue, so a slow peer stalls its own session without stalling scene broadcasts
- Framing and decompression: big-endian length prefixes cut the stream. When a head flags compression, the length is checked before decoding; any out-of-range head or body stops parsing that stream
- Pre-routing gates: `Engine.OnPacket` passes the session-rejection gate, the unauthenticated gate, and the replay dedup gate in order. Login handshake and heartbeat packets are exempt from dedup
- Dispatch: packets that clear all three gates enter the handler for their message ID. Unregistered requests get a fallback success status so client UI does not stall
- Reply path: frames are encoded, compressed past the threshold, and enqueued non-blockingly. A full queue closes that connection. The writer goroutine flushes in batches to cut syscalls
- Exceptions: movement-sync packets enter the scene pending-sync queue instead of replying immediately, drained by the ticker. A few notification packets are fire-and-forget, see the module docs

## Reading Path

- Process lifecycle, CLI tools, console i18n, and permissions: [CLI and Tools](cli-and-tools_en-US.md)
- Configuration, SQL schema, and `player_kv` conventions: [Storage and Config](storage-and-config_en-US.md)
- TCP framing, HTTP Dispatch/OAuth, and OFPD container: [Protocol and OFPD](protocol-and-ofpd_en-US.md)
- Login handshake, engine dispatch, and scene sync: [Game Core](game-core_en-US.md)
- Domain state machines and design trade-offs: [Game Subsystems](game-systems_en-US.md)
- Lock order and durability boundaries: [Concurrency and Invariants](concurrency-and-invariants_en-US.md)
