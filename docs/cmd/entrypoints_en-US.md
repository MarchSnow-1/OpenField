# Command-Line Entrypoints

> Source files: `cmd/openfield/main.go`, `cmd/ofdecode/main.go`, `cmd/ofextract/main.go`
> Baseline commit: `61f2604`
> Last verified: 2026-12-03

openfield starts the server, ofdecode reads pcap files and outputs decoded records, and ofextract reads the client directory and generates a protocol data container

## 1. Module Positioning and Scope of Responsibility

### 1.1 Scope of Responsibility

| Binary | Responsibility | Implementation location |
| --- | --- | --- |
| `openfield` | Parse `-config` and `-debug`, load the YAML configuration | `openfield/main.go:36-46` |
| `openfield` | Configure the console and size-based rotating file logging | `openfield/main.go:48-65` |
| `openfield` | Load the protocol registry and static tables from the built-in container | `openfield/main.go:67`, `openfield/main.go:124-144` |
| `openfield` | Open storage, construct the Engine and three services, and start them | `openfield/main.go:72-121` |
| `openfield` | Capture interrupt signals and wait for service goroutines to exit | `openfield/main.go:69-70`, `openfield/main.go:118-121` |
| `ofdecode` | List all `MsgID` to ProtoName mappings | `ofdecode/main.go:78-85` |
| `ofdecode` | Filter TCP streams in the pcap by port and host, then reassemble and decode them into `DecodedRecord` | `ofdecode/main.go:91-132`, `ofdecode/main.go:157-229` |
| `ofdecode` | Output JSONL or a console summary, redacting as needed | `ofdecode/main.go:134-154`, `ofdecode/main.go:232-266` |
| `ofextract` | Inspect an existing protocol data container in read-only mode | `ofextract/main.go:64-69` |
| `ofextract` | Extract assets and network descriptors from the client directory and produce a single protocol data container | `ofextract/main.go:71-100`, `ofextract/main.go:105-246` |

### 1.2 Scope of Exclusions

| Item not handled | Basis |
| --- | --- |
| `openfield` does not parse client assets or generate protocol data from the client directory | At startup it only calls `protocoldata.Load()` to decode the built-in container (`openfield/main.go:124-144`); generation is done by `ofextract` (`ofextract/main.go:86-100`) |
| `openfield` does not implement HTTP or TCP listening itself | It only hands `dispatchSrv.Start`, `gameTCP.Start`, and `logTCP.Start` to `startService` (`openfield/main.go:97-113`) |
| `openfield` does not read game tables directly by static table name | It only calls `gamedata.LoadProtocolData(data)` to load them as a whole (`openfield/main.go:139`) |
| `ofdecode` does not read live network data, nor decode streams that are not in the OverField frame format | It only calls `pcapreader.ReadTCPSegments` to read existing files (`ofdecode/main.go:91`) and advances `pos` by the fixed frame format (`ofdecode/main.go:182-227`) |
| `ofextract` does not write to the client directory | The client directory is used only as input (`ofextract/main.go:1-5`), and the only write targets are the temporary directory and the `-protocoldata` path (`ofextract/main.go:87-91`, `ofextract/main.go:236-243`) |
| The three entrypoints do not handle game business logic | Business callbacks are constructed by `game.NewEngine` and injected into `netx.NewServer` (`openfield/main.go:89-95`); the `cmd/` directory contains only three `main.go` files |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/config` | `*config.Config` is provided by `config.Load` | `openfield/main.go:40`, `internal/config/config.go:247-263` |
| `internal/store` | `store.Open` opens a handle based on `cfg.Storage`, closed when main returns | `openfield/main.go:72-82` |
| `internal/game` | `game.NewEngine` constructs the engine, `engine.SetTables` injects static tables | `openfield/main.go:89-90` |
| `internal/dispatch` | `NewTokenStore` and `NewServer` construct the HTTP Dispatch | `openfield/main.go:88`, `openfield/main.go:93` |
| `internal/netx` | `NewServer` constructs the two TCP gateways, `SetDebug` toggles full packet logging | `openfield/main.go:45`, `openfield/main.go:94-95` |
| `internal/console` | `console.NewWithLanguage` builds the console from `cfg.Console.Language`, and `cons.Run` runs it in the same context | `openfield/main.go:115-116` |
| `protocoldata` | `Load` / `Decode` / `Inspect` / `Build` / `ClientDataVersion` correspond to reading, decoding, reviewing, building, and version summarization respectively | `openfield/main.go:130`, `ofdecode/main.go:54`, `ofextract/main.go:65`, `ofextract/main.go:229`, `ofextract/main.go:232` |
| `pkg/pcapreader` | `ReadTCPSegments` and `ReassembleStream` provide segmentation and stream reassembly | `ofdecode/main.go:91`, `ofdecode/main.go:125` |
| `pkg/unityfs`, `pkg/il2cppproto` | Manifest parsing, asset bundle reading, and C# network descriptor extraction | `ofextract/main.go:106-155`, `ofextract/main.go:204` |
| `internal/protocol` | `LoadRegistryBytes` / `LoadRegistry` / `DecodePacketHead` / `DecodeBody` / `MarshalJSON` | `openfield/main.go:135`, `ofdecode/main.go:58`, `ofdecode/main.go:60`, `ofdecode/main.go:187`, `ofdecode/main.go:198`, `ofdecode/main.go:214` |

## 2. Core Data Structures and Persistence

### 2.1 `openfield` Runtime Objects

| Variable | Type | Purpose | Line(s) |
| --- | --- | --- | --- |
| `cfgPath` | `*string` | Value of `-config`, passed to `config.Load` | 36, 40 |
| `debugFlag` | `*bool` | Value of `-debug`, OR-ed with `cfg.Log.Debug` | 37, 44 |
| `cfg` | `*config.Config` | All runtime configuration | 40 |
| `reg` | `*protocol.Registry` | Protocol registry, injected into the Engine and both gateways | 67, 89, 94-95 |
| `tables` | `*gamedata.Tables` | Static tables, injected via `engine.SetTables` | 67, 90 |
| `st` | `Store` (`internal/store/store.go:126`) | Storage handle, `Close`d when main returns | 72, 82 |
| `engine` | `*game.Engine` | Business engine, also serving as the Handler for both `netx.Server` instances | 89, 94-95 |
| `readTimeout` | `time.Duration` | Derived from `cfg.Gateway.ReadTimeoutSeconds` multiplied by `time.Second` | 92 |
| `wg` | `sync.WaitGroup` | Counts the three service goroutines | 97, 99, 101 |
| `startService` | `func(string, func(context.Context) error)` | Starts services uniformly and calls `stop()` on error | 98-107 |

### 2.2 `ofdecode` Runtime Objects

`DecodedRecord` is defined at `ofdecode/main.go:28-41`

| Field | Type | JSON key | Line(s) |
| --- | --- | --- | --- |
| `Timestamp` | `string` | `timestamp` | 29 |
| `Direction` | `string` | `direction` | 30 |
| `Stream` | `string` | `stream` | 31 |
| `MsgID` | `uint32` | `msg_id` | 32 |
| `MsgName` | `string` | `msg_name` | 33 |
| `SeqID` | `uint32` | `seq_id` | 34 |
| `PacketID` | `uint32` | `packet_id` | 35 |
| `Flag` | `uint32` | `flag` | 36 |
| `BodyLen` | `uint32` | `body_len` | 37 |
| `Body` | `json.RawMessage` | `body,omitempty` | 38 |
| `RawHex` | `string` | `raw_hex,omitempty` | 39 |
| `Error` | `string` | `error,omitempty` | 40 |

Other runtime objects

| Variable | Type | Purpose | Line(s) |
| --- | --- | --- | --- |
| `streams` | `map[pcapreader.StreamKey][]pcapreader.TCPSegment` | Unidirectional streams grouped by 4-tuple | 100-113 |
| `allRecords` | `[]DecodedRecord` | Aggregated across streams and sorted by `Timestamp` | 116, 127, 130-132 |
| `tsMap` | `[]struct{ endOff int; ts time.Time }` | Looks up segment timestamps from cumulative segment offsets | 159-169, 171-178 |
| `buf` | `[]byte` | Contiguous bytes of a reassembled single stream | 158, 164 |
| `pos` | `int` | Start offset of the current frame; advances to `bodyEnd` after a successful decode | 181, 182, 227 |

### 2.3 `ofextract` Runtime Objects

`bundleSpec` is defined at `ofextract/main.go:26-29`, with fields `subdir string` and `match func(assetPath string) bool`

`targetSpecs` is defined at `ofextract/main.go:34-53`

| `subdir` | Matching prefix | Line(s) |
| --- | --- | --- |
| `pb` | `Assets/ResBundle/XLuaScripts/` | 35-39 |
| `config` | `Assets/ResBundle/Config/` | 41-45 |
| `tables` | `Assets/Development/Excel/Scripts/PBStaticConfigure/ResBundle/PBStaticConfigure/` | 47-51 |

Other runtime objects

| Variable | Type | Purpose | Line(s) |
| --- | --- | --- | --- |
| `rawDir` | `string` | Temporary directory returned by `os.MkdirTemp("", "ofextract-")` | 87 |
| `seenBundles` | `map[int32]string` | Mapping from `BundleID` to the target `subdir` | 119-127 |
| `total` | `int` | Count of TextAssets written, recorded in `extract_meta.txt` | 129, 153, 161-163 |
| `meta` | `string` | Summary of bundle and manifest versions | 161-163 |

### 2.4 Persistence

| Fact | Basis |
| --- | --- |
| The flags, configuration, registry, static tables, stream segments, and records of the three entrypoints are all in-process variables | `openfield/main.go:36-40`, `openfield/main.go:67`, `ofdecode/main.go:100`, `ofdecode/main.go:116`, `ofextract/main.go:87` |
| `-out` of `ofdecode` writes `[]DecodedRecord` into a JSONL file, one record per line | `ofdecode/main.go:134-147` |
| `-protocoldata` of `ofextract` writes the container to the target path, and the intermediate directory is removed when `run` returns | `ofextract/main.go:86-100`, `ofextract/main.go:228-245` |
| `openfield` writes `openfield.log` when `cfg.Log.Dir` is non-empty, with rotation parameters taken from `cfg.Log` | `openfield/main.go:51-65` |
| The storage handle of `openfield` comes from `store.Open`, with the backend specified by `cfg.Storage.DSN` | `openfield/main.go:72-82`, `internal/config/config.go:214-220` |
| The built-in protocol data container is a read-only input: at startup it is only decoded, not generated | `openfield/main.go:130-142`, `ofdecode/main.go:53-60` |

## 3. Protocol and Entrypoint Inventory

### 3.1 `openfield` Command-Line Flags

| flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-config` | `string` | `./configs/config.yaml` | YAML configuration path, passed to `config.Load` (`main.go:36`, `main.go:40`) |
| `-debug` | `bool` | `false` | OR-ed with `cfg.Log.Debug`; when true, calls `netx.SetDebug(true)` (`main.go:37`, `main.go:44-46`) |

There are 2 `flag` calls, located at `main.go:36` and `main.go:37` respectively; `flag.Parse()` is at `main.go:38`

### 3.2 `ofdecode` Command-Line Flags

| flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-desc` | `string` | `./protocoldata/tables.gz` | Path to a protocol data container or a bare `net_full_descriptor_set.bytes` file, passed to `loadRegistry` (`main.go:64`, `main.go:73`) |
| `-list-opcodes` | `bool` | `false` | Print all `MsgID` to ProtoName mappings and return (`main.go:65`, `main.go:78-85`) |
| `-pcap` | `string` | `""` | Path to a Wireshark `.pcapng` or `.pcap` file; terminates when empty and `-list-opcodes` is not set (`main.go:66`, `main.go:87-89`) |
| `-port` | `int` | `11001` | Target game TCP port; `0` means no filtering by port (`main.go:67`, `main.go:102-104`) |
| `-host` | `string` | `""` | IP filter for the target game TCP; an empty string means no filtering by IP (`main.go:68`, `main.go:105-107`) |
| `-out` | `string` | `""` | JSONL output path; when empty, a console summary is printed (`main.go:69`, `main.go:134-154`) |
| `-redact` | `bool` | `false` | Redact authentication tokens, passwords, and anti-cheat fields in decoded results (`main.go:70`, `main.go:218-220`) |

There are 7 `flag` calls, located at `main.go:64`, `main.go:65`, `main.go:66`, `main.go:67`, `main.go:68`, `main.go:69`, and `main.go:70` respectively; `flag.Parse()` is at `main.go:71`

### 3.3 `ofextract` Command-Line Flags

| flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-client` | `string` | `""` | Local client directory containing `launcher_Data`; terminates when empty outside inspect mode (`main.go:56`, `main.go:71-73`) |
| `-protocoldata` | `string` | `./protocoldata/tables.gz` | Output path for the protocol data container; terminates when empty (`main.go:57`, `main.go:74-76`) |
| `-inspect` | `string` | `""` | Print an existing container as read-only JSON and return, without reading the client directory (`main.go:58`, `main.go:61-69`) |

There are 3 `flag` calls, located at `main.go:56`, `main.go:57`, and `main.go:58` respectively; `flag.Parse()` is at `main.go:59`

### 3.4 Invocation Forms and Exit Behavior

| Binary | Invocation form | Normal termination | Early termination or return |
| --- | --- | --- | --- |
| `openfield` | `go run ./cmd/openfield [-config <path>] [-debug]` | `wg.Wait()` after `<-ctx.Done()` (`openfield/main.go:118-121`) | `log.Fatalf` when `config.Load`, `store.Open`, or `loadStaticData` fails (`openfield/main.go:40-43`, `openfield/main.go:79-81`, `openfield/main.go:130-142`) |
| `ofdecode` | `go run ./cmd/ofdecode [-list-opcodes] [-pcap <path>] [-desc <path>] [-port <n>] [-host <ip>] [-out <path>] [-redact]` | `return` after `-list-opcodes` printing (`ofdecode/main.go:84`); output the results after decoding (`ofdecode/main.go:134-154`) | `log.Fatalf` when `loadRegistry` fails (`ofdecode/main.go:73-76`); `log.Fatal` when `-pcap` is not given (`ofdecode/main.go:87-89`) |
| `ofextract` | `go run ./cmd/ofextract [-inspect <path>]`, or `go run ./cmd/ofextract -client <dir> -protocoldata <path>` | `return` after `-inspect` printing (`ofextract/main.go:64-69`); `run` returns successfully (`ofextract/main.go:78-81`) | `log.Fatal` when `-client` or `-protocoldata` is missing (`ofextract/main.go:71-76`); `log.Fatalf` when `run` fails (`ofextract/main.go:78-81`) |

### 3.5 Protocol Entrypoints

| Binary | Protocol entrypoint | Basis |
| --- | --- | --- |
| `openfield` | No hardcoded `MsgID`; `reg` is injected into `game.NewEngine` and both `netx.NewServer` instances, and the startup log prints `len(reg.ByMsgID)` | `openfield/main.go:84-86`, `openfield/main.go:89`, `openfield/main.go:94-95` |
| `ofdecode` | No hardcoded `MsgID`; `reg.SortedOpcodes()` lists the mappings, and `DecodePacketHead` and `DecodeBody` parse by frame | `ofdecode/main.go:79-83`, `ofdecode/main.go:187`, `ofdecode/main.go:198` |
| `ofextract` | No protocol entrypoint; it only extracts `net_full_descriptor_set.bytes` for use by the container | `ofextract/main.go:197-223` |

## 4. Configuration Table Dependencies

### 4.1 YAML Configuration of `openfield`

`config.Load` starts from `Default()`: it returns the default configuration when the path is empty or the file does not exist; a YAML parse error is returned as an error and terminated by `log.Fatalf` at `openfield/main.go:40-43` (`internal/config/config.go:247-263`)

| Configuration item | Default | Purpose | Behavior when missing |
| --- | --- | --- | --- |
| `log.debug` | `false` | OR-ed with `-debug` before calling `netx.SetDebug(true)` (`openfield/main.go:44-46`) | Falls back to `Default()` (`internal/config/config.go:232-238`) |
| `log.dir` | `./logs` | When non-empty, creates the directory and writes `openfield.log` (`openfield/main.go:51-65`) | When empty, no file is written (`openfield/main.go:51`); a `MkdirAll` failure only logs a warning (`openfield/main.go:52-54`) |
| `log.max_size_mb` | `20` | `lumberjack.Logger.MaxSize` (`openfield/main.go:57`) | Falls back to `Default()` (`internal/config/config.go:234`) |
| `log.max_backups` | `10` | `MaxBackups` (`openfield/main.go:58`) | Falls back to `Default()` (`internal/config/config.go:235`) |
| `log.max_age_days` | `14` | `MaxAge` (`openfield/main.go:59`) | Falls back to `Default()` (`internal/config/config.go:236`) |
| `log.compress` | `true` | `Compress` (`openfield/main.go:60`) | Falls back to `Default()` (`internal/config/config.go:237`) |
| `storage.driver` | `sqlite` | The `Driver` for `store.Open` (`openfield/main.go:73`) | Falls back to `Default()` (`internal/config/config.go:215`); terminates if `Open` fails (`openfield/main.go:79-81`) |
| `storage.dsn` | `./data/openfield.db` | The `DSN` for `store.Open` (`openfield/main.go:74`) | Falls back to `Default()` (`internal/config/config.go:216`) |
| `storage.max_open_conns` | `0` | `MaxOpenConns` (`openfield/main.go:75`) | Falls back to `Default()` (`internal/config/config.go:217`) |
| `storage.max_idle_conns` | `0` | `MaxIdleConns` (`openfield/main.go:76`) | Falls back to `Default()` (`internal/config/config.go:218`) |
| `storage.conn_max_lifetime_seconds` | `3600` | Multiplied by `time.Second` to obtain `ConnMaxLifetime` (`openfield/main.go:77`) | Falls back to `Default()` (`internal/config/config.go:219`) |
| `gateway.listen_addr` | `0.0.0.0:11001` | Address for `netx.NewServer("game-tcp", ...)` (`openfield/main.go:94`) | Falls back to `Default()` (`internal/config/config.go:208`) |
| `gateway.log_listen_addr` | `0.0.0.0:21001` | Address for `netx.NewServer("log-tcp", ...)` (`openfield/main.go:95`); started only when non-empty and different from `ListenAddr` (`openfield/main.go:111-113`) | When empty, `log-tcp` startup is skipped (`openfield/main.go:111`) |
| `gateway.snappy_threshold_bytes` | `1024` | Passed to both `netx.NewServer` instances (`openfield/main.go:94-95`) | Falls back to `Default()` (`internal/config/config.go:210`) |
| `gateway.read_timeout_seconds` | `300` | Multiplied by `time.Second` to obtain `readTimeout` (`openfield/main.go:92`) | Falls back to `Default()` (`internal/config/config.go:211`) |
| `server.region` | `jp_global_prod` | Startup log (`openfield/main.go:86`) | Falls back to `Default()` (`internal/config/config.go:184`) |
| `server.program_version` / `server.patch_version` | `2026-10-24-12-00-58` / `2026-11-25-17-28-12` | `CurrentVersion()` is included in the startup log (`openfield/main.go:86`, `internal/config/config.go:268-273`) | When `PatchVersion` is empty, `CurrentVersion()` returns only `ProgramVersion` (`internal/config/config.go:269-272`) |
| `dispatch.*` | See `internal/config/config.go:191-206` | `cfg` is passed in full to `dispatch.NewServer` (`openfield/main.go:93`) | Falls back to the corresponding fields of `Default()` (`internal/config/config.go:191-206`) |

### 4.2 Static Data Sources

The source of the three entrypoints contains no logic that reads by static table name

| Source | Purpose | Behavior when missing |
| --- | --- | --- |
| Built-in container `protocoldata/tables.gz` | After `protocoldata.Load()`, obtain `NetDescriptors()`, then construct the registry and static tables separately (`openfield/main.go:130-142`) | When `Load` fails, `log.Fatalf` suggests running `cmd/ofextract` (`openfield/main.go:131-133`); descriptor or table load failures also terminate (`openfield/main.go:136-142`) |
| Network descriptors in the container | `protocol.LoadRegistryBytes(data.NetDescriptors())` (`openfield/main.go:135`); `ofdecode` takes the same path for `OFPD` containers (`ofdecode/main.go:53-59`) | `log.Fatalf` on decode failure (`openfield/main.go:136-138`); bare descriptors use `protocol.LoadRegistry(path)` (`ofdecode/main.go:60`) |
| Resource path prefixes of `ofextract`'s `targetSpecs` | Filter the three TextAsset categories `pb` / `config` / `tables` (`ofextract/main.go:34-53`, `ofextract/main.go:119-127`) | When `ResolveBundleFile` fails for a single bundle, print a WARN and skip it (`ofextract/main.go:132-136`) |
| `ofextract`'s `extract_meta.txt` | Records the bundle version, manifest version, and extraction count so the container can record its source version (`ofextract/main.go:158-166`) | When `ClientDataVersion(rawDir)` is empty, print a WARN and the container records an empty source version (`ofextract/main.go:229-231`) |

`ofdecode` and `ofextract` do not read YAML configuration: the former depends only on the container or bare descriptor pointed to by `-desc` (`ofdecode/main.go:64`, `ofdecode/main.go:73`), and the latter only on `-client` and `-protocoldata` (`ofextract/main.go:56-57`, `ofextract/main.go:71-76`)

## 5. Key Call Chains and State Machines

### 5.1 `openfield` Startup Chain: Configuration Load → Build Engine → Start TCP/HTTP Listeners

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `flag.Parse()` parses `-config` and `-debug` | `openfield/main.go:36-38` |
| 2 | `config.Load(*cfgPath)`; `log.Fatalf` on failure | `openfield/main.go:40-43` |
| 3 | Call `netx.SetDebug(true)` when the OR of `cfg.Log.Debug` and `*debugFlag` is true | `openfield/main.go:44-46` |
| 4 | When `cfg.Log.Dir` is non-empty, `os.MkdirAll`, then `log.SetOutput(io.MultiWriter(os.Stderr, &lumberjack.Logger{...}))` | `openfield/main.go:51-65` |
| 5 | `loadStaticData()`: `protocoldata.Load()` → `protocol.LoadRegistryBytes(data.NetDescriptors())` → `gamedata.LoadProtocolData(data)` | `openfield/main.go:67`, `openfield/main.go:129-144` |
| 6 | `signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`, `defer stop()` | `openfield/main.go:69-70` |
| 7 | `store.Open(ctx, store.Config{...})`, `defer st.Close()` | `openfield/main.go:72-82` |
| 8 | Print version and static data counts | `openfield/main.go:84-86` |
| 9 | `tokens := dispatch.NewTokenStore(st)` | `openfield/main.go:88` |
| 10 | `engine := game.NewEngine(cfg, reg, tokens, st)`, `engine.SetTables(tables)` | `openfield/main.go:89-90` |
| 11 | `readTimeout := time.Duration(cfg.Gateway.ReadTimeoutSeconds) * time.Second` | `openfield/main.go:92` |
| 12 | `dispatchSrv := dispatch.NewServer(cfg, tokens)`, constructing the HTTP Dispatch | `openfield/main.go:93` |
| 13 | `gameTCP := netx.NewServer("game-tcp", cfg.Gateway.ListenAddr, reg, engine, ...)` | `openfield/main.go:94` |
| 14 | `logTCP := netx.NewServer("log-tcp", cfg.Gateway.LogListenAddr, reg, engine, ...)` | `openfield/main.go:95` |
| 15 | Define `wg` and `startService`: call `wg.Add(1)` first, then start a goroutine that calls `fn(ctx)` | `openfield/main.go:97-107` |
| 16 | `startService("dispatch", dispatchSrv.Start)` and `startService("game-tcp", gameTCP.Start)` | `openfield/main.go:109-110` |
| 17 | Start `logTCP.Start` when `cfg.Gateway.LogListenAddr != "" && cfg.Gateway.LogListenAddr != cfg.Gateway.ListenAddr` | `openfield/main.go:111-113` |
| 18 | `console.NewWithLanguage(engine, cfg.Console.Language)`, `go cons.Run(ctx, os.Stdin, os.Stdout, stop)` | `openfield/main.go:115-116` |
| 19 | `<-ctx.Done()` → print shutdown log → `wg.Wait()` → print completion log | `openfield/main.go:118-121` |

```mermaid
graph TD
    cli_flags[flag.Parse parses config and debug] --> cfg_load[config.Load loads YAML]
    cfg_load --> static_load[loadStaticData reads the built-in container]
    static_load --> store_open[store.Open opens storage]
    store_open --> engine_new[game.NewEngine constructs the engine]
    engine_new --> dispatch_new[dispatch.NewServer constructs the HTTP Dispatch]
    engine_new --> game_tcp_new[netx.NewServer game-tcp constructs the game gateway]
    engine_new --> log_tcp_new[netx.NewServer log-tcp constructs the log gateway]
    dispatch_new --> dispatch_start[startService dispatchSrv.Start]
    game_tcp_new --> game_start[startService gameTCP.Start]
    log_tcp_new --> log_start[startService logTCP.Start, conditional start]
    dispatch_start --> shutdown_wait[wg.Wait after ctx.Done]
    game_start --> shutdown_wait
    log_start --> shutdown_wait
```

### 5.2 `openfield` Shutdown Chain

| Trigger | Action | Source location |
| --- | --- | --- |
| `os.Interrupt` or `syscall.SIGTERM` | `signal.NotifyContext` cancels `ctx` | `openfield/main.go:69` |
| Any service's `fn(ctx)` returns an error | Print `[%s] exited with error` and call `stop()` | `openfield/main.go:102-105` |
| The console calls the passed-in `stop` | Cancels the same `ctx` | `openfield/main.go:115-116` |
| `ctx.Done()` closes | Print `[openfield] shutting down...`, then after `wg.Wait()` print `[openfield] stopped cleanly` | `openfield/main.go:118-121` |
| Main returns | `defer st.Close()` runs before `defer stop()` | `openfield/main.go:70`, `openfield/main.go:82` |

### 5.3 `ofdecode` Decode Chain

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `loadRegistry(*descPath)` reads the file; when the first 4 bytes are `OFPD`, use `protocoldata.Decode` + `LoadRegistryBytes`, otherwise `protocol.LoadRegistry(path)` | `ofdecode/main.go:48-61`, `ofdecode/main.go:73-76` |
| 2 | When `-list-opcodes` is true, `reg.SortedOpcodes()` prints the mappings and `return`s | `ofdecode/main.go:78-85` |
| 3 | `log.Fatal` when `-pcap` is empty | `ofdecode/main.go:87-89` |
| 4 | `pcapreader.ReadTCPSegments(*pcapPath)` reads payload segments | `ofdecode/main.go:91-95` |
| 5 | Filter by `-port` and `-host`, group by `pcapreader.StreamKey` | `ofdecode/main.go:100-114` |
| 6 | Determine direction `C->S` or `S->C` by source port or source IP | `ofdecode/main.go:117-124` |
| 7 | After `pcapreader.ReassembleStream(segList)`, call `decodeOverFieldStream` per stream | `ofdecode/main.go:125-127` |
| 8 | Assemble `buf` and `tsMap`, read a 2-byte big-endian `headLen` in a loop, decode the frame head and payload, and construct records | `ofdecode/main.go:157-229` |
| 9 | `sort.SliceStable(allRecords, ...)` sorts by `Timestamp` | `ofdecode/main.go:130-132` |
| 10 | When `-out` is non-empty, write JSONL with `os.Create` + `json.NewEncoder`; otherwise print a summary per record | `ofdecode/main.go:134-154` |

Branches of `decodeOverFieldStream`

| Condition | Handling | Source location |
| --- | --- | --- |
| `headLen == 0`, `headLen > 4096`, or `pos+2+headLen > len(buf)` | `break`; remaining bytes of that stream are not parsed | `ofdecode/main.go:183-186` |
| `reg.DecodePacketHead` returns an error | `break` | `ofdecode/main.go:187-190` |
| `bodyEnd > len(buf)` | `break` | `ofdecode/main.go:191-195` |
| `reg.DecodeBody` returns `decErr` | Fill `Error`; `RawHex` takes the first 128 bytes of the payload | `ofdecode/main.go:198`, `ofdecode/main.go:210-212` |
| Decode succeeds and `msg != nil` | `protocol.MarshalJSON(msg)` is written to `Body`, with further redaction when `-redact` is true | `ofdecode/main.go:213-222` |
| Decode succeeds and `msg == nil` | `RawHex` stores the hex of `plainBytes` | `ofdecode/main.go:223-225` |

### 5.4 `ofextract` Generation Chain

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `flag.Parse()`; when `-inspect` is non-empty, `protocoldata.Inspect` prints and returns | `ofextract/main.go:55-69` |
| 2 | Validate that `-client` and `-protocoldata` are non-empty | `ofextract/main.go:71-76` |
| 3 | `run()` calls `os.MkdirTemp("", "ofextract-")` and `defer os.RemoveAll(rawDir)` | `ofextract/main.go:86-91` |
| 4 | `extractAssets()`: `unityfs.FindLatestManifest` → `ParseYooManifest` → fill `seenBundles` by `targetSpecs` | `ofextract/main.go:105-127` |
| 5 | Iterate `seenBundles`: `ResolveBundleFile` → `ExtractTextAssets` → `assetFileName` → `os.WriteFile` | `ofextract/main.go:129-156` |
| 6 | Write `extract_meta.txt` | `ofextract/main.go:158-166` |
| 7 | `extractNetworkDescriptors()`: `il2cppproto.ExtractNetworkDescriptorSet` → `proto.Marshal` → write `pb/net_full_descriptor_set.bytes` | `ofextract/main.go:197-223` |
| 8 | `writeContainer()`: `protocoldata.ClientDataVersion` check → `protocoldata.Build` → create the parent directory → `os.WriteFile(targetPath, ...)` | `ofextract/main.go:225-246` |

Extension rules of `assetFileName`

| `subdir` | Condition | Result | Line(s) |
| --- | --- | --- | --- |
| `tables` | Name does not end with `.bytes` | Append `.bytes` | 175-178 |
| `pb` | Name has no dot and ends with `_set` | Append `.bytes` | 179-183 |
| `pb` | Name has no dot and does not end with `_set` | Append `.lua.txt` | 179-185 |
| `config` | Name has no dot and the first byte is `{` or `[` | Append `.json` | 186-190 |
| `config` | Name has no dot and the first byte is not `{` / `[` | Append `.bytes` | 186-192 |
| Other | None of the above conditions hold | Return unchanged | 194 |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Object | Running goroutine | Description | Source location |
| --- | --- | --- | --- |
| `dispatchSrv.Start`, `gameTCP.Start`, `logTCP.Start` | `startService` starts one goroutine each | Each service does `wg.Add(1)` and `defer wg.Done()` on return | `openfield/main.go:97-113` |
| `cons.Run` | Independent goroutine | Shares `ctx` and `stop` | `openfield/main.go:115-116` |
| `signal.NotifyContext` | No goroutine details shown in source | Captures `os.Interrupt` and `syscall.SIGTERM`, returns `ctx` and `stop` | `openfield/main.go:69-70` |
| `decodeOverFieldStream` | Called per stream within the `main` goroutine | Processes bytes of a single stream in order, with `pos = bodyEnd` advancing monotonically | `ofdecode/main.go:117-127`, `ofdecode/main.go:181-227` |
| `run` and the extraction steps | Called sequentially within the `main` goroutine | `extractAssets`, `extractNetworkDescriptors`, and `writeContainer` return in order | `ofextract/main.go:93-99` |

No `sync.Mutex` or `sync.RWMutex` locking statements appear in the source of the three entrypoints; the synchronization primitives are only `sync.WaitGroup` (`openfield/main.go:97, 99, 101`) and the `stop` returned by `signal.NotifyContext` (`openfield/main.go:69`)

### 6.2 Lock Ordering

**None**: the source of the three entrypoints contains no paired lock acquisition paths, so there is no lock ordering

### 6.3 Invariants

| Invariant | Implementation | Source location |
| --- | --- | --- |
| Main does not exit before all service goroutines return | `wg.Wait()` after `<-ctx.Done()` | `openfield/main.go:118-121` |
| `log-tcp` starts only when its address is non-empty and differs from the `game-tcp` address | Two comparisons are made before starting | `openfield/main.go:111-113` |
| An error in any service cancels the context of all services | `stop()` is called within `startService` | `openfield/main.go:98-107` |
| Both TCP gateways share the same `engine` and `reg` | The same variables are passed at construction | `openfield/main.go:89-95` |
| Decoded records are stably sorted by the `Timestamp` string | `sort.SliceStable` | `ofdecode/main.go:130-132` |
| A stream stops advancing when frame parsing fails | All three `break` statements exit the loop directly | `ofdecode/main.go:185`, `ofdecode/main.go:189`, `ofdecode/main.go:194` |
| The parent directory exists before the container is written | `os.MkdirAll` when `dir` is non-empty and not `.` | `ofextract/main.go:236-240` |
| The temporary directory is removed when `run` returns | `defer os.RemoveAll(rawDir)` | `ofextract/main.go:87-91` |

To be confirmed: `streams` and `seenBundles` are both maps, and their iteration order is not fixed (`ofdecode/main.go:117`, `ofextract/main.go:130`); decoded results are stably sorted by `Timestamp` (`ofdecode/main.go:130-132`), and whether container bytes are affected by the `seenBundles` iteration order remains undetermined

To be confirmed: `lookupTS` returns `time.Time{}` when `off` is not less than any `endOff` (`ofdecode/main.go:171-178`); the reachability of that branch in a normal frame loop has not been verified

To be confirmed: `redactMap` recurses only into `map[string]any` and map elements within `[]any` (`ofdecode/main.go:255-264`); the redaction scope for other container types has not been verified

## 7. Related Tests and Acceptance Commands

`cmd/openfield`, `cmd/ofdecode`, and `cmd/ofextract` each have only one `main.go` and no `_test.go` file was found; the table below lists tests in adjacent packages that verify the inputs and outputs of the three entrypoints

| Test function | Verified content | Command |
| --- | --- | --- |
| `TestContainerRoundTrip` | Container build and decode round trip (`protocoldata/protocoldata_test.go:20`) | `go test ./protocoldata -run TestContainerRoundTrip -count=1` |
| `TestDecodeRejectsCorruption` | Corrupted containers are rejected (`protocoldata/protocoldata_test.go:96`) | `go test ./protocoldata -run TestDecodeRejectsCorruption -count=1` |
| `TestBundledDataContainsRequiredSections` | The built-in container contains the required sections (`protocoldata/protocoldata_test.go:144`) | `go test ./protocoldata -run TestBundledDataContainsRequiredSections -count=1` |
| `TestLoadProtocolDataBuildsIndexes` | `gamedata.LoadProtocolData` builds indexes (`protocoldata/protocoldata_test.go:179`) | `go test ./protocoldata -run TestLoadProtocolDataBuildsIndexes -count=1` |
| `TestConsoleHelpGiveAndQuit` | Console help / give / quit, corresponding to the exit path of `cons.Run` (`internal/console/console_test.go:138`, `openfield/main.go:115-116`) | `go test ./internal/console -run TestConsoleHelpGiveAndQuit -count=1` |
| `TestConsolePhotoQuotaReset` | Console photo quota reset command (`internal/console/console_test.go:230`) | `go test ./internal/console -run TestConsolePhotoQuotaReset -count=1` |

Build and run commands

| Command | Purpose |
| --- | --- |
| `go build ./cmd/openfield` | Build the main server binary |
| `go build ./cmd/ofdecode` | Build the pcap file decoding tool |
| `go build ./cmd/ofextract` | Build the client asset extraction tool |
| `go run ./cmd/openfield` | Start with the default configuration; the startup command in the README (`README.md:94`) |
| `go run ./cmd/openfield -config ./configs/config.yaml -debug` | Specify a YAML configuration and enable packet logging (`-config` at `openfield/main.go:36`, `-debug` at `openfield/main.go:37`) |
| `go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"` | Generate a container from the client directory; the extraction command in the README (`README.md:86`) |
| `go run ./cmd/ofextract -inspect ./protocoldata/tables.gz` | Inspect a container in read-only mode (`ofextract/main.go:58`, `ofextract/main.go:64-69`) |
| `go run ./cmd/ofdecode -list-opcodes` | List `MsgID` to ProtoName mappings (`ofdecode/main.go:65`, `ofdecode/main.go:78-85`) |
| `go run ./cmd/ofdecode -pcap "./data/captures/example.pcapng" -out "./data/captures/example.jsonl"` | Decode a pcap file and write JSONL; the troubleshooting command in the README (`README.md:188-191`) |
| `go run ./cmd/ofdecode -desc ./protocoldata/tables.gz -pcap "./data/captures/example.pcapng" -redact` | Explicitly specify the container and redact the output (`-desc` at `ofdecode/main.go:64`, `-redact` at `ofdecode/main.go:70`) |
| `go test ./cmd/...` | The three entrypoint packages have no test files; this command confirms that state |
