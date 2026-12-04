# Command-Line Entrypoints

> Source files: `cmd/openfield/main.go`, `cmd/ofdecode/main.go`, `cmd/ofextract/main.go`
> Baseline commit: `18c18a2`
> Last verified: 2026-12-05

openfield starts the server, ofdecode reads pcap files and outputs decoded records, and ofextract reads the client directory and generates a protocol data container

## 1. Module Positioning and Scope of Responsibility

### 1.1 Scope of Responsibility

| Binary | Responsibility | Implementation location |
| --- | --- | --- |
| `openfield` | Parse `-config` and `-debug`, load the YAML configuration | `openfield/main.go:37-47` |
| `openfield` | Configure the console and size-based rotating file logging | `openfield/main.go:49-66` |
| `openfield` | Load the protocol registry and static tables from the built-in container | `openfield/main.go:68`, `openfield/main.go:140-160` |
| `openfield` | Open storage, construct the Engine and three services, and start them | `openfield/main.go:74-137` |
| `openfield` | Capture interrupt signals and wait for service goroutines to exit | `openfield/main.go:71-72`, `openfield/main.go:134-137` |
| `openfield` | Start one asynchronous update check and log its result when enabled | `openfield/main.go:102-102` |
| `ofdecode` | List all `MsgID` to ProtoName mappings | `ofdecode/main.go:80-87` |
| `ofdecode` | Filter TCP streams in the pcap by port and host, then reassemble and decode them into `DecodedRecord` | `ofdecode/main.go:97-138`, `ofdecode/main.go:163-235` |
| `ofdecode` | Output JSONL or a console summary, redacting as needed | `ofdecode/main.go:140-160`, `ofdecode/main.go:238-272` |
| `ofextract` | Inspect an existing protocol data container in read-only mode | `ofextract/main.go:65-71` |
| `ofextract` | Extract assets and network descriptors from the client directory and produce a single protocol data container | `ofextract/main.go:73-106`, `ofextract/main.go:111-252` |

### 1.2 Scope of Exclusions

| Item not handled | Basis |
| --- | --- |
| `openfield` does not parse client assets or generate protocol data from the client directory | At startup it only calls `protocoldata.Load()` to decode the built-in container (`openfield/main.go:140-160`); generation is done by `ofextract` (`ofextract/main.go:88-106`) |
| `openfield` does not implement HTTP or TCP listening itself | It only hands `dispatchSrv.Start`, `gameTCP.Start`, and `logTCP.Start` to `startService` (`openfield/main.go:113-129`) |
| `openfield` does not read game tables directly by static table name | It only calls `gamedata.LoadProtocolData(data)` to load them as a whole (`openfield/main.go:155`) |
| `ofdecode` does not read live network data, nor decode streams that are not in the OverField frame format | It only calls `pcapreader.ReadTCPSegments` to read existing files (`ofdecode/main.go:97`) and advances `pos` by the fixed frame format (`ofdecode/main.go:188-233`) |
| `ofextract` does not write to the client directory | The client directory is used only as input (`ofextract/main.go:2-6`), and the only write targets are the temporary directory and the `-protocoldata` path (`ofextract/main.go:93-97`, `ofextract/main.go:242-249`) |
| The three entrypoints do not handle game business logic | Business callbacks are constructed by `game.NewEngine` and injected into `netx.NewServer` (`openfield/main.go:105-111`); the `cmd/` directory contains only three `main.go` files |
| `openfield` does not check versions on the main thread | It always calls `updatecheck.Check` in a separate goroutine after startup, and the switch only decides whether the passed URL allows network access; a check failure does not change startup (`openfield/main.go:102-102`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/config` | `*config.Config` is provided by `config.Load` | `openfield/main.go:41`, `internal/config/config.go:260-276` |
| `internal/store` | `store.Open` opens a handle based on `cfg.Storage`, closed when main returns | `openfield/main.go:74-84` |
| `internal/game` | `game.NewEngine` constructs the engine, `engine.SetTables` injects static tables | `openfield/main.go:105-106` |
| `internal/dispatch` | `NewTokenStore` and `NewServer` construct the HTTP Dispatch | `openfield/main.go:104`, `openfield/main.go:109` |
| `internal/netx` | `NewServer` constructs the two TCP gateways, `SetDebug` toggles full packet logging | `openfield/main.go:46`, `openfield/main.go:110-111` |
| `internal/console` | `console.NewWithLanguage` builds the console from `cfg.Console.Language`, and `cons.Run` runs it in the same context | `openfield/main.go:131-132` |
| `internal/updatecheck` | The URL decided by the switch and the injected version are passed to `updatecheck.Check` | `openfield/main.go:102-102`, `internal/config/config.go:36-39` |
| `protocoldata` | `Load` / `Decode` / `Inspect` / `Build` / `ClientDataVersion` correspond to reading, decoding, reviewing, building, and version summarization respectively | `openfield/main.go:146`, `ofdecode/main.go:55`, `ofextract/main.go:66`, `ofextract/main.go:235`, `ofextract/main.go:238` |
| `pkg/pcapreader` | `ReadTCPSegments` and `ReassembleStream` provide segmentation and stream reassembly | `ofdecode/main.go:97`, `ofdecode/main.go:131` |
| `pkg/unityfs`, `pkg/il2cppproto` | Manifest parsing, asset bundle reading, and C# network descriptor extraction | `ofextract/main.go:112-161`, `ofextract/main.go:210` |
| `internal/protocol` | `LoadRegistryBytes` / `LoadRegistry` / `DecodePacketHead` / `DecodeBody` / `MarshalJSON` | `openfield/main.go:151`, `ofdecode/main.go:59`, `ofdecode/main.go:61`, `ofdecode/main.go:193`, `ofdecode/main.go:204`, `ofdecode/main.go:220` |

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
| `updatecheck.Check` | `func(context.Context, string, string, Logger)` | Checks once against the passed URL in a separate goroutine and only writes logs | 96-100 |

### 2.2 `ofdecode` Runtime Objects

`DecodedRecord` is defined at `ofdecode/main.go:29-42`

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

`bundleSpec` is defined at `ofextract/main.go:27-30`, with fields `subdir string` and `match func(assetPath string) bool`

`targetSpecs` is defined at `ofextract/main.go:35-54`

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
| The flags, configuration, registry, static tables, stream segments, and records of the three entrypoints are all in-process variables | `openfield/main.go:37-41`, `openfield/main.go:68`, `ofdecode/main.go:106`, `ofdecode/main.go:122`, `ofextract/main.go:93` |
| `-out` of `ofdecode` writes `[]DecodedRecord` into a JSONL file, one record per line | `ofdecode/main.go:140-153` |
| `-protocoldata` of `ofextract` writes the container to the target path, and the intermediate directory is removed when `run` returns | `ofextract/main.go:88-106`, `ofextract/main.go:234-251` |
| `openfield` writes `openfield.log` when `cfg.Log.Dir` is non-empty, with rotation parameters taken from `cfg.Log` | `openfield/main.go:52-66` |
| The storage handle of `openfield` comes from `store.Open`, with the backend specified by `cfg.Storage.DSN` | `openfield/main.go:74-84`, `internal/config/config.go:225-231` |
| The built-in protocol data container is a read-only input: at startup it is only decoded, not generated | `openfield/main.go:146-158`, `ofdecode/main.go:54-61` |

## 3. Protocol and Entrypoint Inventory

### 3.1 `openfield` Command-Line Flags

| flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-config` | `string` | `./configs/config.yaml` | YAML configuration path, passed to `config.Load` (`main.go:37`, `main.go:41`) |
| `-debug` | `bool` | `false` | OR-ed with `cfg.Log.Debug`; when true, calls `netx.SetDebug(true)` (`main.go:38`, `main.go:45-47`) |

There are 2 `flag` calls, located at `main.go:37` and `main.go:38` respectively; `flag.Parse()` is at `main.go:39`

### 3.2 `ofdecode` Command-Line Flags

| flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-desc` | `string` | `./protocoldata/tables.gz` | Path to a protocol data container or a bare `net_full_descriptor_set.bytes` file, passed to `loadRegistry` (`main.go:65`, `main.go:75`) |
| `-list-opcodes` | `bool` | `false` | Print all `MsgID` to ProtoName mappings and return (`main.go:66`, `main.go:80-87`) |
| `-pcap` | `string` | `""` | Path to a Wireshark `.pcapng` or `.pcap` file; terminates when empty and `-list-opcodes` is not set (`main.go:67`, `main.go:93-95`) |
| `-port` | `int` | `11001` | Target game TCP port; `0` means no filtering by port (`main.go:68`, `main.go:108-110`) |
| `-host` | `string` | `""` | IP filter for the target game TCP; an empty string means no filtering by IP (`main.go:69`, `main.go:111-113`) |
| `-out` | `string` | `""` | JSONL output path; when empty, a console summary is printed (`main.go:71`, `main.go:140-160`) |
| `-redact` | `bool` | `false` | Redact authentication tokens, passwords, and anti-cheat fields in decoded results (`main.go:72`, `main.go:224-226`) |

There are 7 `flag` calls, located at `main.go:65`, `main.go:66`, `main.go:67`, `main.go:68`, `main.go:69`, `main.go:71`, and `main.go:72` respectively; `flag.Parse()` is at `main.go:73`

### 3.3 `ofextract` Command-Line Flags

| flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-client` | `string` | `""` | Local client directory containing `launcher_Data`; terminates when empty outside inspect mode (`main.go:57`, `main.go:73-75`) |
| `-protocoldata` | `string` | `./protocoldata/tables.gz` | Output path for the protocol data container; terminates when empty (`main.go:58`, `main.go:76-78`) |
| `-inspect` | `string` | `""` | Print an existing container as read-only JSON and return, without reading the client directory (`main.go:59`, `main.go:62-71`) |

There are 3 `flag` calls, located at `main.go:57`, `main.go:58`, and `main.go:59` respectively; `flag.Parse()` is at `main.go:60`

### 3.4 Invocation Forms and Exit Behavior

| Binary | Invocation form | Normal termination | Early termination or return |
| --- | --- | --- | --- |
| `openfield` | `go run ./cmd/openfield [-config <path>] [-debug]` | `wg.Wait()` after `<-ctx.Done()` (`openfield/main.go:134-137`) | `log.Fatalf` when `config.Load`, `store.Open`, or `loadStaticData` fails (`openfield/main.go:41-44`, `openfield/main.go:81-83`, `openfield/main.go:146-158`) |
| `ofdecode` | `go run ./cmd/ofdecode [-list-opcodes] [-pcap <path>] [-desc <path>] [-port <n>] [-host <ip>] [-out <path>] [-redact]` | `return` after `-list-opcodes` printing (`ofdecode/main.go:86`); output the results after decoding (`ofdecode/main.go:140-160`) | `log.Fatalf` when `loadRegistry` fails (`ofdecode/main.go:75-78`); `log.Fatal` when `-pcap` is not given (`ofdecode/main.go:93-95`) |
| `ofextract` | `go run ./cmd/ofextract [-inspect <path>]`, or `go run ./cmd/ofextract -client <dir> -protocoldata <path>` | `return` after `-inspect` printing (`ofextract/main.go:65-71`); `run` returns successfully (`ofextract/main.go:80-83`) | `log.Fatal` when `-client` or `-protocoldata` is missing (`ofextract/main.go:73-78`); `log.Fatalf` when `run` fails (`ofextract/main.go:80-83`) |

### 3.5 Protocol Entrypoints

| Binary | Protocol entrypoint | Basis |
| --- | --- | --- |
| `openfield` | No hardcoded `MsgID`; `reg` is injected into `game.NewEngine` and both `netx.NewServer` instances, and the startup log prints `len(reg.ByMsgID)` | `openfield/main.go:86-88`, `openfield/main.go:105`, `openfield/main.go:110-111` |
| `ofdecode` | No hardcoded `MsgID`; `reg.SortedOpcodes()` lists the mappings, and `DecodePacketHead` and `DecodeBody` parse by frame | `ofdecode/main.go:81-85`, `ofdecode/main.go:193`, `ofdecode/main.go:204` |
| `ofextract` | No protocol entrypoint; it only extracts `net_full_descriptor_set.bytes` for use by the container | `ofextract/main.go:203-229` |

## 4. Configuration Table Dependencies

### 4.1 YAML Configuration of `openfield`

`config.Load` starts from `Default()`: it returns the default configuration when the path is empty or the file does not exist; a YAML parse error is returned as an error and terminated by `log.Fatalf` at `openfield/main.go:41-44` (`internal/config/config.go:260-276`)

| Configuration item | Default | Purpose | Behavior when missing |
| --- | --- | --- | --- |
| `log.debug` | `false` | OR-ed with `-debug` before calling `netx.SetDebug(true)` (`openfield/main.go:45-47`) | Falls back to `Default()` (`internal/config/config.go:243-249`) |
| `log.dir` | `./logs` | When non-empty, creates the directory and writes `openfield.log` (`openfield/main.go:52-66`) | When empty, no file is written (`openfield/main.go:52`); a `MkdirAll` failure only logs a warning (`openfield/main.go:53-55`) |
| `log.max_size_mb` | `20` | `lumberjack.Logger.MaxSize` (`openfield/main.go:58`) | Falls back to `Default()` (`internal/config/config.go:245`) |
| `log.max_backups` | `10` | `MaxBackups` (`openfield/main.go:59`) | Falls back to `Default()` (`internal/config/config.go:246`) |
| `log.max_age_days` | `14` | `MaxAge` (`openfield/main.go:60`) | Falls back to `Default()` (`internal/config/config.go:247`) |
| `log.compress` | `true` | `Compress` (`openfield/main.go:61`) | Falls back to `Default()` (`internal/config/config.go:248`) |
| `storage.driver` | `sqlite` | The `Driver` for `store.Open` (`openfield/main.go:75`) | Falls back to `Default()` (`internal/config/config.go:226`); terminates if `Open` fails (`openfield/main.go:81-83`) |
| `storage.dsn` | `./data/openfield.db` | The `DSN` for `store.Open` (`openfield/main.go:76`) | Falls back to `Default()` (`internal/config/config.go:227`) |
| `storage.max_open_conns` | `0` | `MaxOpenConns` (`openfield/main.go:77`) | Falls back to `Default()` (`internal/config/config.go:228`) |
| `storage.max_idle_conns` | `0` | `MaxIdleConns` (`openfield/main.go:78`) | Falls back to `Default()` (`internal/config/config.go:229`) |
| `storage.conn_max_lifetime_seconds` | `3600` | Multiplied by `time.Second` to obtain `ConnMaxLifetime` (`openfield/main.go:79`) | Falls back to `Default()` (`internal/config/config.go:230`) |
| `gateway.listen_addr` | `0.0.0.0:11001` | Address for `netx.NewServer("game-tcp", ...)` (`openfield/main.go:110`) | Falls back to `Default()` (`internal/config/config.go:219`) |
| `gateway.log_listen_addr` | `0.0.0.0:21001` | Address for `netx.NewServer("log-tcp", ...)` (`openfield/main.go:111`); started only when non-empty and different from `ListenAddr` (`openfield/main.go:127-129`) | When empty, `log-tcp` startup is skipped (`openfield/main.go:127`) |
| `gateway.snappy_threshold_bytes` | `1024` | Passed to both `netx.NewServer` instances (`openfield/main.go:110-111`) | Falls back to `Default()` (`internal/config/config.go:221`) |
| `gateway.read_timeout_seconds` | `300` | Multiplied by `time.Second` to obtain `readTimeout` (`openfield/main.go:108`) | Falls back to `Default()` (`internal/config/config.go:222`) |
| `server.region` | `jp_global_prod` | Startup log (`openfield/main.go:88`) | Falls back to `Default()` (`internal/config/config.go:195`) |
| `server.program_version` / `server.patch_version` | `2026-10-24-12-00-58` / `2026-11-25-17-28-12` | `CurrentVersion()` is included in the startup log (`openfield/main.go:88`, `internal/config/config.go:281-286`) | When `PatchVersion` is empty, `CurrentVersion()` returns only `ProgramVersion` (`internal/config/config.go:282-285`) |
| `dispatch.*` | See `internal/config/config.go:202-217` | `cfg` is passed in full to `dispatch.NewServer` (`openfield/main.go:109`) | Falls back to the corresponding fields of `Default()` (`internal/config/config.go:202-217`) |
| `update_check.enabled` | `true` | On by default; when true, `updatecheck.CheckDefault` is called with built-in endpoints (`openfield/main.go:100`) | An explicit `false` calls `Check` with empty URLs and stays silent (`internal/config/config.go:253`) |

The update check runs in a separate goroutine after the startup log, and its log language follows `console.language`: `internal/i18n` normalizes the value and `internal/updatecheck` selects one side of its own Chinese and English tables to render a single-language line; both check endpoints are built into `internal/updatecheck` and are not configurable; an unknown version (`dev` or empty) always prints one prompt regardless of the switch without making a request; with the switch off and a known version the check stays silent with zero outbound traffic; with the switch on, `CheckDefault` tries the built-in API endpoint first, and a non-2xx response, throttling, timeout, parse failure, or empty tag falls back once to the built-in release page endpoint, which takes the tag from `/releases/tag/` in the final URL without reading the body; a final host mismatch or missing tag segment is an error; only the version is taken and release notes are never read, a successful fallback writes no intermediate log, and a final failure writes one line without affecting startup; version comparison uses `golang.org/x/mod/semver`, comparing core parts numerically and prereleases by semver rules; two commit builds are ordered by the prerelease string rather than real commit time, which only matters when the core version and beta count match

### 4.2 Static Data Sources

The source of the three entrypoints contains no logic that reads by static table name

| Source | Purpose | Behavior when missing |
| --- | --- | --- |
| Built-in container `protocoldata/tables.gz` | After `protocoldata.Load()`, obtain `NetDescriptors()`, then construct the registry and static tables separately (`openfield/main.go:146-158`) | When `Load` fails, `log.Fatalf` suggests running `cmd/ofextract` (`openfield/main.go:147-149`); descriptor or table load failures also terminate (`openfield/main.go:152-158`) |
| Network descriptors in the container | `protocol.LoadRegistryBytes(data.NetDescriptors())` (`openfield/main.go:151`); `ofdecode` takes the same path for `OFPD` containers (`ofdecode/main.go:54-60`) | `log.Fatalf` on decode failure (`openfield/main.go:152-154`); bare descriptors use `protocol.LoadRegistry(path)` (`ofdecode/main.go:61`) |
| Resource path prefixes of `ofextract`'s `targetSpecs` | Filter the three TextAsset categories `pb` / `config` / `tables` (`ofextract/main.go:35-54`, `ofextract/main.go:125-133`) | When `ResolveBundleFile` fails for a single bundle, print a WARN and skip it (`ofextract/main.go:138-142`) |
| `ofextract`'s `extract_meta.txt` | Records the bundle version, manifest version, and extraction count so the container can record its source version (`ofextract/main.go:164-172`) | When `ClientDataVersion(rawDir)` is empty, print a WARN and the container records an empty source version (`ofextract/main.go:235-237`) |

`ofdecode` and `ofextract` do not read YAML configuration: the former depends only on the container or bare descriptor pointed to by `-desc` (`ofdecode/main.go:65`, `ofdecode/main.go:75`), and the latter only on `-client` and `-protocoldata` (`ofextract/main.go:57-58`, `ofextract/main.go:73-78`)

## 5. Key Call Chains and State Machines

### 5.1 `openfield` Startup Chain: Configuration Load → Build Engine → Start TCP/HTTP Listeners

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `flag.Parse()` parses `-config` and `-debug` | `openfield/main.go:37-39` |
| 2 | `config.Load(*cfgPath)`; `log.Fatalf` on failure | `openfield/main.go:41-44` |
| 3 | Call `netx.SetDebug(true)` when the OR of `cfg.Log.Debug` and `*debugFlag` is true | `openfield/main.go:45-47` |
| 4 | When `cfg.Log.Dir` is non-empty, `os.MkdirAll`, then `log.SetOutput(io.MultiWriter(os.Stderr, &lumberjack.Logger{...}))` | `openfield/main.go:52-66` |
| 5 | `loadStaticData()`: `protocoldata.Load()` → `protocol.LoadRegistryBytes(data.NetDescriptors())` → `gamedata.LoadProtocolData(data)` | `openfield/main.go:68`, `openfield/main.go:145-160` |
| 6 | `signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`, `defer stop()` | `openfield/main.go:71-72` |
| 7 | `store.Open(ctx, store.Config{...})`, `defer st.Close()` | `openfield/main.go:74-84` |
| 8 | Print version and static data counts | `openfield/main.go:86-88` |
| 9 | Derive `checkURL` from the switch, then `go updatecheck.Check(ctx, checkURL, version, log.Printf)` | `openfield/main.go:102-102` |
| 10 | `tokens := dispatch.NewTokenStore(st)` | `openfield/main.go:104` |
| 11 | `engine := game.NewEngine(cfg, reg, tokens, st)`, `engine.SetTables(tables)` | `openfield/main.go:105-106` |
| 12 | `readTimeout := time.Duration(cfg.Gateway.ReadTimeoutSeconds) * time.Second` | `openfield/main.go:108` |
| 13 | `dispatchSrv := dispatch.NewServer(cfg, tokens)`, constructing the HTTP Dispatch | `openfield/main.go:109` |
| 14 | `gameTCP := netx.NewServer("game-tcp", cfg.Gateway.ListenAddr, reg, engine, ...)` | `openfield/main.go:110` |
| 15 | `logTCP := netx.NewServer("log-tcp", cfg.Gateway.LogListenAddr, reg, engine, ...)` | `openfield/main.go:111` |
| 16 | Define `wg` and `startService`: call `wg.Add(1)` first, then start a goroutine that calls `fn(ctx)` | `openfield/main.go:113-123` |
| 17 | `startService("dispatch", dispatchSrv.Start)` and `startService("game-tcp", gameTCP.Start)` | `openfield/main.go:126-127` |
| 18 | Start `logTCP.Start` when `cfg.Gateway.LogListenAddr != "" && cfg.Gateway.LogListenAddr != cfg.Gateway.ListenAddr` | `openfield/main.go:128-130` |
| 19 | `console.NewWithLanguage(engine, cfg.Console.Language)`, `go cons.Run(ctx, os.Stdin, os.Stdout, stop)` | `openfield/main.go:132-133` |
| 20 | `<-ctx.Done()` → print shutdown log → `wg.Wait()` → print completion log | `openfield/main.go:135-138` |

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
| `os.Interrupt` or `syscall.SIGTERM` | `signal.NotifyContext` cancels `ctx` | `openfield/main.go:71` |
| Any service's `fn(ctx)` returns an error | Print `[%s] exited with error` and call `stop()` | `openfield/main.go:118-121` |
| The console calls the passed-in `stop` | Cancels the same `ctx` | `openfield/main.go:131-132` |
| `ctx.Done()` closes | Print `[openfield] shutting down...`, then after `wg.Wait()` print `[openfield] stopped cleanly` | `openfield/main.go:134-137` |
| Main returns | `defer st.Close()` runs before `defer stop()` | `openfield/main.go:72`, `openfield/main.go:84` |

### 5.3 `ofdecode` Decode Chain

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `loadRegistry(*descPath)` reads the file; when the first 4 bytes are `OFPD`, use `protocoldata.Decode` + `LoadRegistryBytes`, otherwise `protocol.LoadRegistry(path)` | `ofdecode/main.go:49-62`, `ofdecode/main.go:75-78` |
| 2 | When `-list-opcodes` is true, `reg.SortedOpcodes()` prints the mappings and `return`s | `ofdecode/main.go:80-87` |
| 3 | `log.Fatal` when `-pcap` is empty | `ofdecode/main.go:93-95` |
| 4 | `pcapreader.ReadTCPSegments(*pcapPath)` reads payload segments | `ofdecode/main.go:97-101` |
| 5 | Filter by `-port` and `-host`, group by `pcapreader.StreamKey` | `ofdecode/main.go:106-120` |
| 6 | Determine direction `C->S` or `S->C` by source port or source IP | `ofdecode/main.go:123-130` |
| 7 | After `pcapreader.ReassembleStream(segList)`, call `decodeOverFieldStream` per stream | `ofdecode/main.go:131-133` |
| 8 | Assemble `buf` and `tsMap`, read a 2-byte big-endian `headLen` in a loop, decode the frame head and payload, and construct records | `ofdecode/main.go:163-235` |
| 9 | `sort.SliceStable(allRecords, ...)` sorts by `Timestamp` | `ofdecode/main.go:136-138` |
| 10 | When `-out` is non-empty, write JSONL with `os.Create` + `json.NewEncoder`; otherwise print a summary per record | `ofdecode/main.go:140-160` |

Branches of `decodeOverFieldStream`

| Condition | Handling | Source location |
| --- | --- | --- |
| `headLen == 0`, `headLen > 4096`, or `pos+2+headLen > len(buf)` | `break`; remaining bytes of that stream are not parsed | `ofdecode/main.go:189-192` |
| `reg.DecodePacketHead` returns an error | `break` | `ofdecode/main.go:193-196` |
| `bodyEnd > len(buf)` | `break` | `ofdecode/main.go:197-201` |
| `reg.DecodeBody` returns `decErr` | Fill `Error`; `RawHex` takes the first 128 bytes of the payload | `ofdecode/main.go:204`, `ofdecode/main.go:216-218` |
| Decode succeeds and `msg != nil` | `protocol.MarshalJSON(msg)` is written to `Body`, with further redaction when `-redact` is true | `ofdecode/main.go:219-228` |
| Decode succeeds and `msg == nil` | `RawHex` stores the hex of `plainBytes` | `ofdecode/main.go:229-231` |

### 5.4 `ofextract` Generation Chain

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `flag.Parse()`; when `-inspect` is non-empty, `protocoldata.Inspect` prints and returns | `ofextract/main.go:56-71` |
| 2 | Validate that `-client` and `-protocoldata` are non-empty | `ofextract/main.go:73-78` |
| 3 | `run()` calls `os.MkdirTemp("", "ofextract-")` and `defer os.RemoveAll(rawDir)` | `ofextract/main.go:88-97` |
| 4 | `extractAssets()`: `unityfs.FindLatestManifest` → `ParseYooManifest` → fill `seenBundles` by `targetSpecs` | `ofextract/main.go:111-133` |
| 5 | Iterate `seenBundles`: `ResolveBundleFile` → `ExtractTextAssets` → `assetFileName` → `os.WriteFile` | `ofextract/main.go:135-162` |
| 6 | Write `extract_meta.txt` | `ofextract/main.go:164-172` |
| 7 | `extractNetworkDescriptors()`: `il2cppproto.ExtractNetworkDescriptorSet` → `proto.Marshal` → write `pb/net_full_descriptor_set.bytes` | `ofextract/main.go:203-229` |
| 8 | `writeContainer()`: `protocoldata.ClientDataVersion` check → `protocoldata.Build` → create the parent directory → `os.WriteFile(targetPath, ...)` | `ofextract/main.go:231-252` |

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
| `dispatchSrv.Start`, `gameTCP.Start`, `logTCP.Start` | `startService` starts one goroutine each | Each service does `wg.Add(1)` and `defer wg.Done()` on return | `openfield/main.go:113-129` |
| `cons.Run` | Independent goroutine | Shares `ctx` and `stop` | `openfield/main.go:132-133` |
| `updatecheck.Check` | Independent goroutine that always runs after startup | Shares `ctx`, writes only logs, and is not counted in `wg`; the switch disables network access by passing an empty URL | `openfield/main.go:102-102` |
| `signal.NotifyContext` | No goroutine details shown in source | Captures `os.Interrupt` and `syscall.SIGTERM`, returns `ctx` and `stop` | `openfield/main.go:71-72` |
| `decodeOverFieldStream` | Called per stream within the `main` goroutine | Processes bytes of a single stream in order, with `pos = bodyEnd` advancing monotonically | `ofdecode/main.go:123-133`, `ofdecode/main.go:187-233` |
| `run` and the extraction steps | Called sequentially within the `main` goroutine | `extractAssets`, `extractNetworkDescriptors`, and `writeContainer` return in order | `ofextract/main.go:99-105` |

No `sync.Mutex` or `sync.RWMutex` locking statements appear in the source of the three entrypoints; the synchronization primitives are only `sync.WaitGroup` (`openfield/main.go:113, 99, 101`) and the `stop` returned by `signal.NotifyContext` (`openfield/main.go:71`)

### 6.2 Lock Ordering

**None**: the source of the three entrypoints contains no paired lock acquisition paths, so there is no lock ordering

### 6.3 Invariants

| Invariant | Implementation | Source location |
| --- | --- | --- |
| Main does not exit before all service goroutines return | `wg.Wait()` after `<-ctx.Done()` | `openfield/main.go:134-137` |
| `log-tcp` starts only when its address is non-empty and differs from the `game-tcp` address | Two comparisons are made before starting | `openfield/main.go:127-129` |
| An error in any service cancels the context of all services | `stop()` is called within `startService` | `openfield/main.go:114-123` |
| Both TCP gateways share the same `engine` and `reg` | The same variables are passed at construction | `openfield/main.go:105-111` |
| Decoded records are stably sorted by the `Timestamp` string | `sort.SliceStable` | `ofdecode/main.go:136-138` |
| A stream stops advancing when frame parsing fails | All three `break` statements exit the loop directly | `ofdecode/main.go:191`, `ofdecode/main.go:195`, `ofdecode/main.go:200` |
| The parent directory exists before the container is written | `os.MkdirAll` when `dir` is non-empty and not `.` | `ofextract/main.go:242-246` |
| The temporary directory is removed when `run` returns | `defer os.RemoveAll(rawDir)` | `ofextract/main.go:93-97` |

To be confirmed: `streams` and `seenBundles` are both maps, and their iteration order is not fixed (`ofdecode/main.go:123`, `ofextract/main.go:136`); decoded results are stably sorted by `Timestamp` (`ofdecode/main.go:136-138`), and whether container bytes are affected by the `seenBundles` iteration order remains undetermined

To be confirmed: `lookupTS` returns `time.Time{}` when `off` is not less than any `endOff` (`ofdecode/main.go:177-184`); the reachability of that branch in a normal frame loop has not been verified

To be confirmed: `redactMap` recurses only into `map[string]any` and map elements within `[]any` (`ofdecode/main.go:261-270`); the redaction scope for other container types has not been verified

## 7. Related Tests and Acceptance Commands

`cmd/openfield`, `cmd/ofdecode`, and `cmd/ofextract` each have only one `main.go` and no `_test.go` file was found; the table below lists tests in adjacent packages that verify the inputs and outputs of the three entrypoints

| Test function | Verified content | Command |
| --- | --- | --- |
| `TestContainerRoundTrip` | Container build and decode round trip (`protocoldata/protocoldata_test.go:20`) | `go test ./protocoldata -run TestContainerRoundTrip -count=1` |
| `TestDecodeRejectsCorruption` | Corrupted containers are rejected (`protocoldata/protocoldata_test.go:96`) | `go test ./protocoldata -run TestDecodeRejectsCorruption -count=1` |
| `TestBundledDataContainsRequiredSections` | The built-in container contains the required sections (`protocoldata/protocoldata_test.go:144`) | `go test ./protocoldata -run TestBundledDataContainsRequiredSections -count=1` |
| `TestLoadProtocolDataBuildsIndexes` | `gamedata.LoadProtocolData` builds indexes (`protocoldata/protocoldata_test.go:179`) | `go test ./protocoldata -run TestLoadProtocolDataBuildsIndexes -count=1` |
| `TestConsoleHelpGiveAndQuit` | Console help / give / quit, corresponding to the exit path of `cons.Run` (`internal/console/console_test.go:138`, `openfield/main.go:131-132`) | `go test ./internal/console -run TestConsoleHelpGiveAndQuit -count=1` |
| `TestConsolePhotoQuotaReset` | Console photo quota reset command (`internal/console/console_test.go:230`) | `go test ./internal/console -run TestConsolePhotoQuotaReset -count=1` |
| `TestCompare` | Semantic version comparison of `0.1.4-beta5-gabc1234`, `0.1.0`, `1.0.9` vs `1.0.10`, and invalid inputs (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestCompare -count=1` |
| `TestFetchUsesOneRequestAndParsesTag` | A local `httptest` server verifies one request and `tag_name` parsing (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestFetchUsesOneRequestAndParsesTag -count=1` |
| `TestCheckSkipsRequestForDevVersion` | A `dev` version makes no request and only prompts a manual check (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestCheckSkipsRequestForDevVersion -count=1` |
| `TestFetchTagFromReleasePage` | A local server verifies tag extraction after a 302, redirects without a tag, and empty-tag errors (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestFetchTagFromReleasePage -count=1` |
| `TestFetchTagFromReleasePageRejectsDifferentHost` | A final URL host differing from the configured host is an error (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestFetchTagFromReleasePageRejectsDifferentHost -count=1` |
| `TestCheckFallsBackAfterAPIThrottled` | An API 403 falls back to the release page and writes one newer-version line (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestCheckFallsBackAfterAPIThrottled -count=1` |
| `TestCheckFallsBackAfterAPIConnectionFailure` | An API connection failure falls back to the release page (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestCheckFallsBackAfterAPIConnectionFailure -count=1` |
| `TestCheckBothEndpointsFailWritesOneLog` | When both endpoints fail, one log line is written and startup continues (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestCheckBothEndpointsFailWritesOneLog -count=1` |
| `TestCheckLogLanguage` | `zh-Hans` renders Chinese, `en-US` renders English, and unsupported values fall back to English (`internal/updatecheck/updatecheck_test.go`) | `go test ./internal/updatecheck -run TestCheckLogLanguage -count=1` |
| `TestResolveLanguage` | Language resolution in `internal/i18n` and fallback of legacy bilingual aliases (`internal/i18n/i18n_test.go`) | `go test ./internal/i18n -run TestResolveLanguage -count=1` |

Build and run commands

| Command | Purpose |
| --- | --- |
| `go build ./cmd/openfield` | Build the main server binary |
| `go build ./cmd/ofdecode` | Build the pcap file decoding tool |
| `go build ./cmd/ofextract` | Build the client asset extraction tool |
| `go run ./cmd/openfield` | Start with the default configuration; the startup command in the README (`README.md:94`) |
| `go run ./cmd/openfield -config ./configs/config.yaml -debug` | Specify a YAML configuration and enable packet logging (`-config` at `openfield/main.go:37`, `-debug` at `openfield/main.go:38`) |
| `go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"` | Generate a container from the client directory; the extraction command in the README (`README.md:86`) |
| `go run ./cmd/ofextract -inspect ./protocoldata/tables.gz` | Inspect a container in read-only mode (`ofextract/main.go:59`, `ofextract/main.go:65-71`) |
| `go run ./cmd/ofdecode -list-opcodes` | List `MsgID` to ProtoName mappings (`ofdecode/main.go:66`, `ofdecode/main.go:80-87`) |
| `go run ./cmd/ofdecode -pcap "./data/captures/example.pcapng" -out "./data/captures/example.jsonl"` | Decode a pcap file and write JSONL; the troubleshooting command in the README (`README.md:188-191`) |
| `go run ./cmd/ofdecode -desc ./protocoldata/tables.gz -pcap "./data/captures/example.pcapng" -redact` | Explicitly specify the container and redact the output (`-desc` at `ofdecode/main.go:65`, `-redact` at `ofdecode/main.go:72`) |
| `go test ./cmd/...` | The three entrypoint packages have no test files; this command confirms that state |
