# TCP Transport and Session Layer

> Source files: `internal/netx/session.go`, `internal/netx/server.go`, `internal/netx/outlog.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-06

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation location | Description |
| --- | --- | --- |
| TCP frame unpacking | `internal/netx/session.go:358-396` | `readLoop` first reads the 2-byte big-endian `headLen`, then reads `PacketHead` and the payload of the specified length |
| `PacketHead` encoding / decoding | `internal/netx/session.go:194`, `internal/netx/session.go:382` | Calls `protocol.Registry.EncodePacketHead` / `DecodePacketHead` |
| Snappy encoding / decoding | `internal/netx/session.go:179-184`, `internal/netx/session.go:398-418` | The send side compresses above the threshold; the read side decompresses according to the lowest bit of `flag` |
| Sequence numbers | `internal/netx/session.go:73`, `internal/netx/session.go:186-192` | `seq atomic.Uint32`, incremented with `Add(1)` |
| Connection lifecycle | `internal/netx/session.go:266-324` | `Run`, `Close`, `FlushAndClose` |
| Asynchronous write buffering | `internal/netx/session.go:29`, `internal/netx/session.go:67`, `internal/netx/session.go:326-356` | A `sendCh` with capacity 256 and a separate `writeLoop` goroutine |
| Listening and acceptance | `internal/netx/server.go:55-86` | `Server.Start` accepts connections; `serveSession` reuses `Session.Run` |

### 1.2 Out-of-Scope Items

| Out-of-scope item | Basis |
| --- | --- |
| Routing from MsgID to business logic | `Session` only hands `Packet{Head, MsgName, Payload}` to `Handler.OnPacket` (`internal/netx/session.go:423-427`, `internal/netx/server.go:21`) |
| Generating and parsing business Protobuf payloads | Handled by `protocol.Registry.EncodeJSON` / `DecodeBody` (`internal/protocol/registry.go:230-248`, `internal/protocol/registry.go:294-304`); `netx` merely calls them (`internal/netx/session.go:172`, `internal/netx/session.go:238`) |
| Player business state, scene sharding, and persistence | `Session` stores only connection-state fields such as `playerID`, `username`, `sceneID`, and `channel` (`internal/netx/session.go:75-79`); see `internal/netx/session.go:117-150` for the methods that read and write them |
| HTTP / OAuth Dispatch | The listening service at `internal/netx/server.go:55-79` handles TCP only; the HTTP and OAuth ports are provided by other modules |
| Static game table loading | `Server` and `Session` receive an already-constructed `*protocol.Registry` (`internal/netx/server.go:31`, `internal/netx/session.go:63`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/protocol` | `netx` obtains the `ByMsgID` mapping, frame-head encoding / decoding, and payload encoding / decoding from the registry; descriptor loading and MsgID indexing of the registry lie outside this package | `internal/protocol/registry.go:41-46`, `internal/protocol/registry.go:193-221`, `internal/protocol/registry.go:263-287` |
| `internal/game` | Decoupled through the three callbacks of the `Handler` interface; the upper layer passes the engine to `NewServer` as a `Handler` | `internal/netx/server.go:19-23`, `cmd/openfield/main.go:94-95` |

## 2. Core Data Structures and Persistence

### 2.1 `Packet` (`internal/netx/session.go:51-55`)

| Field | Type | Meaning |
| --- | --- | --- |
| `Head` | `protocol.PacketHead` | The decoded frame head |
| `MsgName` | `string` | The message name looked up by `ByMsgID`, or `Unknown_<MsgID>` when not found (`internal/netx/session.go:419-422`) |
| `Payload` | `[]byte` | Decompressed payload bytes |

### 2.2 `Session` (`internal/netx/session.go:60-80`)

| Group | Field | Type | Line | Description |
| --- | --- | --- | --- | --- |
| Connection and configuration | `id` | `uint64` | 61 | Assigned by `Server.nextSessID.Add(1)` (`internal/netx/server.go:75`) |
| Connection and configuration | `conn` | `net.Conn` | 62 | Underlying TCP connection |
| Connection and configuration | `reg` | `*protocol.Registry` | 63 | Protocol registry |
| Connection and configuration | `snappyThreshold` | `int` | 64 | Compression threshold; compression applies when `>0` and the payload length exceeds it (`internal/netx/session.go:181`) |
| Connection and configuration | `readTimeout` | `time.Duration` | 65 | When `>0`, a read deadline is set before each read iteration (`internal/netx/session.go:364-366`) |
| Write queue and shutdown | `sendCh` | `chan []byte` | 67 | Capacity `sendChanSize = 256` (`internal/netx/session.go:29`, `internal/netx/session.go:97`) |
| Write queue and shutdown | `sendMu` | `sync.RWMutex` | 68 | Mutex for enqueueing and closing the channel |
| Write queue and shutdown | `writeDone` | `chan struct{}` | 69 | Exit signal from the write goroutine (`internal/netx/session.go:331`) |
| Write queue and shutdown | `writeStarted` | `atomic.Bool` | 70 | Set inside `writeLoop` (`internal/netx/session.go:330`) |
| Write queue and shutdown | `closeOnce` | `sync.Once` | 71 | Guards the underlying close so that it runs once |
| Write queue and shutdown | `closed` | `atomic.Bool` | 72 | Closed-state flag |
| Write queue and shutdown | `seq` | `atomic.Uint32` | 73 | Outbound sequence number |
| Binding state | `mu` | `sync.RWMutex` | 75 | Protects the four binding fields below |
| Binding state | `playerID` | `uint32` | 76 | Written by `BindPlayer` (`internal/netx/session.go:117-122`) |
| Binding state | `username` | `string` | 77 | Written by `BindPlayer` |
| Binding state | `sceneID` | `uint32` | 78 | Initialized by `NewSession` to `9999` (`internal/netx/session.go:99`) |
| Binding state | `channel` | `uint32` | 79 | Initialized by `NewSession` to `1` (`internal/netx/session.go:100`) |

`Session` has 17 fields in total

### 2.3 `Server` (`internal/netx/server.go:28-36`)

| Field | Type | Line | Description |
| --- | --- | --- | --- |
| `tag` | `string` | 29 | Log tag, see `internal/netx/server.go:64` |
| `addr` | `string` | 30 | Listening address |
| `reg` | `*protocol.Registry` | 31 | Protocol registry |
| `handler` | `Handler` | 32 | Upper-layer callback |
| `snappyThreshold` | `int` | 33 | Passed to `NewSession` (`internal/netx/server.go:76`) |
| `readTimeout` | `time.Duration` | 34 | Passed to `NewSession` |
| `nextSessID` | `atomic.Uint64` | 35 | Session ID allocator (`internal/netx/server.go:75`) |

### 2.4 Persistence

**Not persisted**

| Fact | Basis |
| --- | --- |
| `Session` is constructed in memory by `NewSession` | `internal/netx/session.go:85-102` |
| `Server` is constructed in memory by `NewServer` | `internal/netx/server.go:41-50` |
| Write entry points for fields inside a session are limited to `BindPlayer`, `SetLocation`, and `seq` increments | `internal/netx/session.go:117-141`, `internal/netx/session.go:191` |
| No path that serializes session fields to a file or database was found in the source | `internal/netx/session.go` and `internal/netx/server.go` in full |

## 3. Protocol and Entry Point Inventory

### 3.1 Frame Format

| Offset | Length | Content | Source basis |
| --- | --- | --- | --- |
| `0..1` | 2 bytes | `headLen`, `uint16` big-endian, whose value is the byte count of `PacketHead` | Written at `internal/netx/session.go:206`, read at `internal/netx/session.go:367-373` |
| `2 .. 2+headLen-1` | `headLen` bytes | `PacketHead`, Protobuf-encoded | Written at `internal/netx/session.go:194-207`, read at `internal/netx/session.go:378-386` |
| Tail | `head.BodyLen` bytes | `Payload`, raw Protobuf bytes or a Snappy block | Written at `internal/netx/session.go:205-208`, read at `internal/netx/session.go:391-418` |

### 3.2 Length and Buffer Limits

| Constant | Value | Location | Effective point |
| --- | --- | --- | --- |
| `maxHeadLen` | `4096` | `internal/netx/session.go:27` | When `headLen == 0` or `> maxHeadLen`, the read loop returns (`internal/netx/session.go:374-377`) |
| `maxBodyLen` | `2 * 1024 * 1024` | `internal/netx/session.go:28` | The read side validates `BodyLen` (`internal/netx/session.go:387-390`), the Snappy declared length (`internal/netx/session.go:404-408`), and the length after decompression (`internal/netx/session.go:414-417`) |
| `sendChanSize` | `256` | `internal/netx/session.go:29` | `sendCh` capacity (`internal/netx/session.go:97`) |
| Write buffer size | `64*1024` | `internal/netx/session.go:332`, `internal/netx/session.go:360` | `bufio.NewWriterSize` / `bufio.NewReaderSize` |
| Batch drain limit | `32` | `internal/netx/session.go:341` | Upper bound on queued frames the write goroutine flushes together after each frame |

### 3.3 `PacketHead` Fields

Field definitions are at `internal/protocol/registry.go:29-36`, read mappings at `internal/protocol/registry.go:213-220`, and write mappings at `internal/protocol/registry.go:280-286`

| Field | Type | Unit and meaning | Use in `netx` |
| --- | --- | --- | --- |
| `MsgID` | `uint32` | Message ID | Written from `SendRaw` / `SendJSON` arguments (`internal/netx/session.go:157`, `internal/netx/session.go:232`); after reading, `ByMsgID` is looked up to obtain `MsgName` (`internal/netx/session.go:420-422`) |
| `Flag` | `uint32` | Compression flag: `flag == 0` for raw Protobuf and `flag == 1` for Snappy-compressed data | Set to `1` on the send side when the threshold triggers (`internal/netx/session.go:179-184`); the read side decides whether to decompress via `head.Flag&1 == 1` (`internal/netx/session.go:398`) |
| `BodyLen` | `uint32` | Payload byte count; the write side uses the post-compression length | Written as `uint32(len(wireBody))` (`internal/netx/session.go:197`); used on the read side for allocation and for the number of bytes to read (`internal/netx/session.go:387-396`) |
| `SeqID` | `uint32` | Outbound sequence number, unitless | Set to `0` for `1002`, `1004`, `1006`, and `1008`; the rest use `s.seq.Add(1)` (`internal/netx/session.go:186-192`) |
| `PacketID` | `uint32` | Packet ID, specified by the caller | Passed in through the `packetID` argument of `SendRaw` / `SendJSON` (`internal/netx/session.go:199`, `internal/netx/session.go:232`) |
| `TotalPackCount` | `uint32` | Total packet count field | The registry field exists (`internal/protocol/registry.go:35`) and `DecodePacketHead` populates it (`internal/protocol/registry.go:219`); the `netx` send path does not assign it |

### 3.4 `flag` Values and Read-Side Branches

| `head.Flag` | Lowest bit | Read loop behavior | Basis |
| --- | --- | --- | --- |
| `0`, `2` | `0` | `plain = bodyBytes` passed through as-is | `internal/netx/session.go:397-398` |
| `1`, `3` | `1` | First a `snappy.DecodedLen` pre-check, then `snappy.Decode` with a length re-check | `internal/netx/session.go:398-418`, test `internal/netx/session_test.go:154-164` |

`protocol.Registry.DecodeBody` likewise decides whether to decompress by `flag&1` (`internal/protocol/registry.go:232-238`)

### 3.5 Public Entry Point Inventory

| MsgID | Method | Purpose |
| --- | --- | --- |
| Unrestricted | `SetDebug(enabled bool)` | Toggles full-message debug logging (`internal/netx/session.go:37-39`) |
| Unrestricted | `DebugEnabled() bool` | Returns the state of the debug switch (`internal/netx/session.go:44-46`) |
| Unrestricted | `NewSession(id, conn, reg, snappyThreshold, readTimeout)` | Constructs a session, configures TCP keep-alive, and initializes the queues (`internal/netx/session.go:85-102`) |
| Unrestricted | `NewServer(tag, addr, reg, handler, snappyThreshold, readTimeout)` | Constructs the listening service (`internal/netx/server.go:41-50`) |
| Unrestricted | `SetLanguageRuntime(runtime *i18n.Runtime)` | Injects the shared runtime language read by the readiness notice, falling back to `en-US` when it is nil (`internal/netx/messages.go:57`) |
| Unrestricted | `(*Server).Start(ctx)` | Listens, accepts connections, and spawns session goroutines (`internal/netx/server.go:55-79`) |
| Unrestricted | `(*Session).Run(handler)` | Starts the write goroutine and enters the read loop, calling back `OnConnect` / `OnDisconnect` (`internal/netx/session.go:311-324`) |
| Unrestricted | `(*Session).ID()` | Returns the connection ID (`internal/netx/session.go:107`) |
| Unrestricted | `(*Session).RemoteAddr()` | Returns the peer address as a string (`internal/netx/session.go:112`) |
| Unrestricted | `(*Session).BindPlayer(playerID, username)` | Binds the player ID and name (`internal/netx/session.go:117-122`) |
| Unrestricted | `(*Session).PlayerInfo()` | Returns the player ID and name (`internal/netx/session.go:127-131`) |
| Unrestricted | `(*Session).SetLocation(sceneID, channel)` | Updates the scene and channel (`internal/netx/session.go:136-141`) |
| Unrestricted | `(*Session).Location()` | Returns the scene and channel (`internal/netx/session.go:146-150`) |
| Supplied by the caller | `(*Session).SendRaw(msgID, packetID, body)` | Frames raw Protobuf and enqueues it asynchronously (`internal/netx/session.go:157-159`) |
| `1002`, `1004`, `1006`, `1008` | `(*Session).SendRaw` | These four message types set `seq_id` to `0` (`internal/netx/session.go:186-192`) |
| Supplied by the caller | `(*Session).SendJSON(msgID, packetID, v)` | Encodes JSON to Protobuf via descriptors and enqueues it (`internal/netx/session.go:232-261`) |
| `1008`, `1204`, `1206`, `1208`, `2204` | `(*Session).SendJSON` | Skips business log output outside debug mode (`internal/netx/session.go:244-259`) |
| Unrestricted | `(*Session).Close()` | Closes the connection idempotently and signals the write goroutine to exit (`internal/netx/session.go:266-277`) |
| Unrestricted | `(*Session).FlushAndClose(timeout)` | Stops enqueueing, waits for enqueued frames to be written, then closes (`internal/netx/session.go:286-306`) |
| Unrestricted | `Handler` interface | The three callbacks `OnConnect` / `OnPacket` / `OnDisconnect` (`internal/netx/server.go:19-23`) |

## 4. Configuration Table Dependencies

**No static table dependencies**

| Fact | Basis |
| --- | --- |
| `netx` does not load static game tables and does not read the external OFPD container | The `internal/netx` directory contains only three files and no table-loading code |
| MsgID indexing and frame-head descriptors are supplied by `*protocol.Registry` through constructor injection | `internal/netx/server.go:31`, `internal/netx/server.go:76`, `internal/netx/session.go:63`, `internal/netx/session.go:85` |

Runtime parameters come from the upper layer and are not static tables

| Parameter | Source | Use within `netx` |
| --- | --- | --- |
| `snappyThreshold` | `cmd/openfield/main.go:94-95` takes it from `cfg.Gateway.SnappyThresholdBytes`; the config item is at `internal/config/config.go:162`, its default `1024` at `internal/config/config.go:210`, and an example value at `configs/config.example.yaml:52` | Compresses when `>0` and `len(body)` exceeds the threshold (`internal/netx/session.go:181-184`) |
| `readTimeout` | `cmd/openfield/main.go:92` converts `cfg.Gateway.ReadTimeoutSeconds` to `time.Duration`; the config item is at `internal/config/config.go:163`, its default `300` at `internal/config/config.go:211`, and an example value at `configs/config.example.yaml:53` | When `>0`, calls `SetReadDeadline` before each read iteration (`internal/netx/session.go:364-366`) |

## 5. Key Call Chains and State Machine

### 5.1 From Connection Establishment to Sending

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `Server.Start` calls `net.Listen("tcp", s.addr)` and starts a goroutine that waits for `ctx.Done` before closing the listener | `internal/netx/server.go:56-64` |
| 2 | `Accept` obtains a connection; when `ctx.Err() != nil` it returns `nil`, and other errors are logged before continuing | `internal/netx/server.go:67-74` |
| 3 | `nextSessID.Add(1)` allocates an ID, `NewSession` constructs the session, and `go s.serveSession(sess)` starts it | `internal/netx/server.go:75-77` |
| 4 | `serveSession` calls `sess.Run(s.handler)` | `internal/netx/server.go:81-86` |
| 5 | `Run` calls back `handler.OnConnect`, starts `writeLoop`, enters `readLoop`, and calls back `OnDisconnect` after the read loop finishes | `internal/netx/session.go:311-324` |
| 6 | `readLoop` sets a read deadline each iteration, reads `headLen`, `PacketHead`, and `body`, and calls `onPacket` after decompressing as needed | `internal/netx/session.go:363-427` |
| 7 | The `onPacket` closure calls `handler.OnPacket(cs, pkt)` | `internal/netx/session.go:316-320` |
| 8 | The upper layer calls `SendRaw` / `SendJSON`; `sendRawInternal` encodes, compresses, and frames, then delivers to `sendCh` without blocking | `internal/netx/session.go:157-261`, `internal/netx/session.go:161-227` |
| 9 | `writeLoop` takes frames from `sendCh` into a 64 KiB buffer, drains up to 32 queued frames, then calls `Flush` | `internal/netx/session.go:326-356` |

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Server
    participant R as Session read loop
    participant H as Handler
    participant W as Session write goroutine
    C->>S: TCP connection
    S->>R: After Accept, spawn serveSession and call Run
    R->>H: OnConnect
    C->>R: headLen + PacketHead + Payload
    R->>R: Unframe, check lengths, decompress by flag
    R->>H: OnPacket(Packet)
    H->>W: SendRaw / SendJSON enqueues to sendCh
    W->>C: bw.Write and Flush
```

### 5.2 Shutdown Flow

| Trigger condition | Entry point | Behavior |
| --- | --- | --- |
| Read loop ends normally or on error | `defer s.Close()` in `readLoop` (`internal/netx/session.go:359`) | `closeOnce.Do` sets `closed`, closes `sendCh`, then closes `conn` (`internal/netx/session.go:266-277`) |
| Write failure | `bw.Write` or `bw.Flush` in `writeLoop` returns an error (`internal/netx/session.go:334-354`) | Calls `s.Close()` and returns from the write goroutine |
| Proactive close from the upper layer | `(*Session).Close()` | Same as above; `closeOnce` makes repeated calls take effect once |
| Graceful close with session takeover | `(*Session).FlushAndClose(timeout)` (`internal/netx/session.go:286-306`) | Sets `closed` and closes `sendCh`; if `writeStarted` is true, waits for `writeDone` or `timeout`; finally closes `conn` |
| Send queue full | The `select default` branch of `sendRawInternal` (`internal/netx/session.go:222-226`) | Calls `s.Close()` and returns `session send queue overflow` |
| Listener context cancelled | `<-ctx.Done()` in `Server.Start` (`internal/netx/server.go:60-63`) | Closes the listener; when `Accept` returns an error and `ctx.Err() != nil`, `Start` returns `nil` (`internal/netx/server.go:68-71`) |

Waiting details of `FlushAndClose`: when `timeout <= 0`, `500 * time.Millisecond` is used (`internal/netx/session.go:296-298`); waiting is skipped when `writeStarted` has not been set (`internal/netx/session.go:299-305`); the write goroutine signals its exit through `defer close(s.writeDone)` (`internal/netx/session.go:331`)

```mermaid
stateDiagram-v2
    [*] --> Connected: NewSession and Run
    Connected --> ReadWrite: OnConnect and writeLoop started
    ReadWrite --> Flushing: FlushAndClose
    Flushing --> Closed: writeDone or timeout expires
    ReadWrite --> Closed: Close (read loop ends / write failure / queue overflow / upper-layer call)
    Closed --> [*]: conn.Close
```

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Method | Goroutine | Concurrency notes |
| --- | --- | --- |
| `Server.Start` | The caller's goroutine | A single goroutine calls `Accept`, and each connection starts one `serveSession` goroutine (`internal/netx/server.go:77`) |
| `Run` / `readLoop` | The `serveSession` goroutine | Frames are processed in order within one session |
| `writeLoop` | A separate goroutine started by `Run` (`internal/netx/session.go:315`) | Writes frames from `sendCh` serially |
| `SendRaw` / `SendJSON` | Upper-layer caller | Can be called from multiple goroutines; tests verify this with 8 concurrent sender goroutines (`internal/netx/session_test.go:359-380`) |
| `BindPlayer` / `SetLocation` | Upper-layer caller | A write lock protects the binding fields (`internal/netx/session.go:118`, `internal/netx/session.go:137`) |
| `PlayerInfo` / `Location` | Upper-layer caller | A read lock protects the binding fields (`internal/netx/session.go:128`, `internal/netx/session.go:147`) |
| `Close` / `FlushAndClose` | Upper-layer caller | `closeOnce.Do` wraps the close action (`internal/netx/session.go:267`, `internal/netx/session.go:287`) |
| `SetDebug` / `DebugEnabled` | Upper-layer caller | `atomic.Bool` reads and writes (`internal/netx/session.go:32`, `internal/netx/session.go:37-46`) |

### 6.2 Lock Ordering

| Order | Operation | Location |
| --- | --- | --- |
| 1 | `sendMu.RLock()` → check `closed` → non-blocking `select` delivery to `sendCh` → `RUnlock()` | `internal/netx/session.go:213-226` |
| 2 | `sendMu.Lock()` → `closed.Store(true)` → `close(sendCh)` → `Unlock()` | `internal/netx/session.go:271-274`, `internal/netx/session.go:291-294` |
| 3 | `mu.Lock()` / `mu.RLock()` → read or write `playerID`, `username`, `sceneID`, `channel` → unlock | `internal/netx/session.go:117-150` |

`sendMu` and `mu` protect the write queue and the binding fields respectively; no path that holds both locks nested was found in the source

### 6.3 Flags and Atomicity

| State | Type | Location | Set / read points |
| --- | --- | --- | --- |
| `debugLogging` | `atomic.Bool` | `internal/netx/session.go:32` | `SetDebug` / `DebugEnabled` (`internal/netx/session.go:37-46`) |
| `writeStarted` | `atomic.Bool` | `internal/netx/session.go:70` | Set inside `writeLoop` (`internal/netx/session.go:330`), read by `FlushAndClose` (`internal/netx/session.go:299`) |
| `closed` | `atomic.Bool` | `internal/netx/session.go:72` | Entry check (`internal/netx/session.go:162`), second check under the lock (`internal/netx/session.go:214`), set on close (`internal/netx/session.go:272`, `internal/netx/session.go:292`) |
| `seq` | `atomic.Uint32` | `internal/netx/session.go:73` | `Add(1)` (`internal/netx/session.go:191`) |
| `nextSessID` | `atomic.Uint64` | `internal/netx/server.go:35` | `Add(1)` (`internal/netx/server.go:75`) |

### 6.4 Invariants

| Invariant | Implementation |
| --- | --- |
| Sends observed after `closed` is set are not enqueued | The entry check returns `net.ErrClosed` (`internal/netx/session.go:162-164`), and a second check takes place under `sendMu.RLock` before enqueueing (`internal/netx/session.go:214-217`) |
| No send to a closed `sendCh` | Enqueueing and closing share `sendMu` (`internal/netx/session.go:213-226`, `internal/netx/session.go:271-274`) |
| A full queue does not block the caller | The `select default` branch calls `Close()` and returns an error immediately (`internal/netx/session.go:218-226`); see `internal/netx/session.go:29` for the queue capacity |
| `conn.Close()` for one session runs once | `closeOnce.Do` (`internal/netx/session.go:267`, `internal/netx/session.go:287`) |
| `writeDone` is closed once | `defer close(s.writeDone)` sits inside the single `writeLoop` (`internal/netx/session.go:331`) |
| Session IDs are allocated in increasing order | `nextSessID.Add(1)` (`internal/netx/server.go:75`) |
| Sequence numbers increase for non-heartbeat messages | `s.seq.Add(1)` (`internal/netx/session.go:191`); the four-message exception is at `internal/netx/session.go:186-189` |

`seq` is of type `atomic.Uint32` (`internal/netx/session.go:73`); no explicit handling of `Add(1)` wraparound was found in the source

## 7. Related Tests and Acceptance Commands

Test file: `internal/netx/session_test.go`, package `netx_test`, using `net.Pipe()` to construct a full-duplex connection (`internal/netx/session_test.go:1-5`)

### 7.1 Test Helper Functions

| Function | Lines | Purpose |
| --- | --- | --- |
| `testRegistry` | 32-43 | Builds a registry from `protocoldata.LoadFromEnv()` and `protocol.LoadRegistryBytes` |
| `readFrame` | 48-68 | Reads one frame in the frame format and returns its head and payload |
| `writeFrame` | 73-92 | Writes one frame with the given `MsgID`, `flag`, and payload |
| `collectHandler` / `newCollectHandler` | 97-115 | Collects `OnConnect` / `OnDisconnect` / `OnPacket` events |
| `serverSessionHandler` / `newServerSessionHandler` | 120-135 | Captures the session created through the `Server` path for the takeover-flush assertion |

### 7.2 Key Test Functions

| Test function | Lines | Verified behavior |
| --- | --- | --- |
| `TestReadLoopFlagBitmask` | 142-207 | `flag=1` and `flag=3` take the decompression path while `flag=0` and `flag=2` pass through unchanged; asserts `Head.Flag` and `Payload` |
| `TestFlushAndCloseDeliversQueuedFrames` | 214-291 | 64 `1010` frames are enqueued and `FlushAndClose(500ms)` is called; the peer reads complete payloads in order, then reads `EOF` and receives `OnDisconnect` |
| `TestEncodeStatusOKRspOnly` | 298-318 | `EncodeStatusOKRspOnly(1007)` returns `1008` with a payload equal to `EncodeStatusOK(1008)`; `1010`, `1008`, `1400`, and `999999` return `false` |
| `TestConcurrentSendAndCloseNoPanic` | 325-411 | 8 sender goroutines each send 16 frames across 20 rounds under two close modes; `recover` catches panics; `net.ErrClosed` and `session send queue overflow` are accepted |
| `TestServerFlushAndCloseDeliversQueuedFrames` | 418-520 | A real TCP listener triggers `serveSession`; after 64 frames are flushed the peer reads `EOF`, and `Start` returns after `ctx` is cancelled |
| `TestSnappyDecodedLengthBombRejected` | 529-602 | A bomb packet whose uvarint declares a `0xffffffff` decompressed length causes disconnection without delivery, while a valid small compressed packet is still delivered |

6 top-level test functions in total

### 7.3 Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/netx/ -run TestReadLoopFlagBitmask -v` | Verifies the `flag` bitmask branches |
| `go test ./internal/netx/ -run TestFlushAndCloseDeliversQueuedFrames -v` | Verifies graceful flush-and-close |
| `go test ./internal/netx/ -run TestEncodeStatusOKRspOnly -v` | Verifies the scope of the safe fallback |
| `go test ./internal/netx/ -run TestConcurrentSendAndCloseNoPanic -v` | Verifies concurrent sends and close |
| `go test ./internal/netx/ -run TestServerFlushAndCloseDeliversQueuedFrames -v` | Verifies flushing on the `Server` path |
| `go test ./internal/netx/ -run TestSnappyDecodedLengthBombRejected -v` | Verifies rejection of decompressed-length bombs |
| `go test ./internal/netx/ -v` | Runs all tests in the package |
| `go test ./internal/netx/ -race -v` | Runs all tests in the package under the race detector |

The listening address used in tests is assigned by the system (`internal/netx/session_test.go:425-433`), and protocol data comes from built-in descriptors (`internal/netx/session_test.go:32-43`); no external service or fixed port is required

## 8. Default Outbound Log Scope

`Session.SendJSON` no longer prints every response and notice by default, and the rules are centralized in `internal/netx/outlog.go`, aligned in concept with the inbound allow-list in `internal/game/keylog.go` without adding a cross-package dependency (`internal/netx/session.go:243-268`, `internal/netx/outlog.go:1-5`)

By default only outbound frames whose status is not `StatusCode_OK` are logged, with the status read from the top-level `status` field of the serialized JSON rather than a substring check, so a nested `status` field cannot trigger a false positive; error responses still include the body (`internal/netx/outlog.go:111-141`)

Key business responses map one-to-one to the inbound `keyLogMsgIDs`: logins 1001/1003 map to 1002/1004, logout 1009 maps to 1010, and other requests map to request ID plus one; these responses emit one line with only `msg` and `status` and no body, so payloads tens of kilobytes wide do not reintroduce formatting cost (`internal/netx/outlog.go:28-94`)

Periodic and high-frequency frames are explicitly excluded: `1008` heartbeat replies, `1016` scene data, `1204`/`1206`/`1208` sync frames, `1352` ten-second time offsets, `2204` client-log replies, and `2308` generic scene replies are skipped in default mode (`internal/netx/outlog.go:10-26`)

Exclusions take precedence over error responses, and error responses take precedence over key business responses, so `1352` produces no log even with a non-OK status; with `-debug` or `log.debug` enabled all rules are ignored and every frame, including periodic notices, is logged with its full body (`internal/netx/session.go:245-268`)

Related tests are in `internal/netx/outlog_test.go`, covering silent normal non-key responses, error responses with a status code, key responses without a body, silent periodic notices, and full debug output

The `[tag] TCP server listening on addr` readiness notice is rendered by `readyListeningMessage`, which reads the shared `i18n.Runtime` injected through `SetLanguageRuntime` at print time, follows a console language switch, and falls back to `en-US` when nothing was injected (`internal/netx/messages.go:50-77`, `cmd/openfield/main.go:56-58`); session and protocol diagnostics stay in English
