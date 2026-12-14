# CLI Entrypoints and Tools

[English](cli-and-tools_en-US.md) | [简体中文](cli-and-tools_zh-Hans.md)

`cmd/openfield` is the main server entrypoint, and the other tools cover the protocol data container, offline capture decoding, and performance benchmarking

Game rules live in `internal/`, while the entrypoint layer focuses on argument parsing, component assembly, and shutdown handling

All four tools share one data contract: `ofpack` produces the OFPD container that the other three read

The container format is detailed in [protocol-and-ofpd_en-US.md](protocol-and-ofpd_en-US.md)

## Entrypoint Overview

| Entrypoint | Role | Input | Output |
| --- | --- | --- | --- |
| `cmd/openfield` | Main server, the program users run day to day | Config file, OFPD container | Listening ports, game sessions, console |
| `cmd/ofpack` | Neutral packer that assembles caller-provided data into a container | Descriptor files, row-set JSON | OFPD container file |
| `cmd/ofdecode` | Offline decoder for inspecting captures while debugging protocols | Capture file, container or raw descriptors | JSONL records or a stdout summary |
| `cmd/ofbench` | Reproducible benchmark tool that emulates clients with the project's own protocol stack | Target address, container, server config path | Bidirectional structured JSON report |

The sequence below chains the common flags of all four tools in pack, serve, decode, and benchmark order

Users should keep the benchmark addresses in step with the non-default ports in the benchmarked server config

```powershell
# 1) Pack a container: -descriptors / -source-version / -out are required
go run ./cmd/ofpack -descriptors ./net-descriptors.bin -cfg-descriptors ./cfg-descriptors.bin -rows ./rows -source-version example -out ./tables.ofpd
# 2) Start the server: -tables beats the config and falls back to ./tables.ofpd
go run ./cmd/openfield -config ./configs/config.yaml -tables ./tables.ofpd -debug
# 3) List opcodes, or decode a capture (-pcap is required outside list mode)
go run ./cmd/ofdecode -desc ./tables.ofpd -list-opcodes
go run ./cmd/ofdecode -desc ./tables.ofpd -pcap ./capture.pcapng -port 11001 -redact -out ./decoded.jsonl
# 4) Benchmark flags are all explicit, and target ports should avoid the default ports listed in the source
go run ./cmd/ofbench -addr http://127.0.0.1:18882 -gate 127.0.0.1:11002 -config ./configs/config.yaml -tables ./tables.ofpd -password example-password -c 10 -duration 20s -profile capture -out ./bench-out.json
```

## The `openfield` Main Server

The startup sequence is:

1. Load the config
2. Resolve and version-check the container source
3. Decode the container to build the registry and static tables
4. Open storage and bootstrap administrators
5. Assemble every component
6. Run HTTP Dispatch, the game TCP gateway, the log TCP gateway (when a separate log port is configured), and the console concurrently

| Flag | Default | Description |
| --- | --- | --- |
| `-config` | `./configs/config.yaml` | YAML config path, also used as the target for console language write-back |
| `-debug` | off | Enables full packet send/receive logging, matching the config debug switch |
| `-tables` | empty | External container path, taking precedence over the config and falling back to `./tables.ofpd` in the working directory |

Container resolution falls back in the order flag, config, then default path

Startup fails when none of the three is set; a decode failure or a format-version mismatch also exits without falling back to any built-in data

Administrator bootstrap runs immediately after storage opens, granting the root node to each configured bootstrap UID

A single failure is logged and does not abort startup

Standard library logging goes through a bounded asynchronous queue to the console and the size-rotated log file

The queue blocks when full and drains on shutdown

A shared context supervises all components, so an abnormal service exit takes the rest down with it

The update check runs in its own goroutine, and a failure is reduced to one log line

Building with the `bench` build tag additionally starts a separate pprof listener with mutex sampling enabled; default builds exclude this listener

Deployment details are in [Getting Started and Deployment](../guide/getting-started_en-US.md)

```powershell
go run ./cmd/openfield -config ./configs/config.yaml -tables ./tables.ofpd
```

## `ofdecode` Offline Decoding

With `-list-opcodes`, the tool prints the ID-to-message-name mapping and exits

Otherwise it reads a capture and reconstructs every game packet; `-pcap` is required outside list mode

| Flag | Default | Description |
| --- | --- | --- |
| `-desc` | required | OFPD container or raw descriptor set, distinguished by the leading magic bytes |
| `-port` | 11001 | Target game TCP port, where 0 disables port filtering |
| `-host` | empty | Optional target host filter, intersected with the port condition |
| `-out` | empty | JSONL output path, falling back to a stdout summary when empty |
| `-redact` | off | Recursively mask token, password, and internal report fields before output |

The pipeline is:

1. Read segments
2. Group them by unidirectional stream
3. Reassemble contiguous byte blocks
4. Parse packet heads and reconstruct message bodies frame by frame
5. Sort the output by capture time

Each record carries time, direction, stream label, ID, message name, sequence, and body

A packet that fails to decode keeps its error and a hex prefix of the body instead of aborting the batch

A corrupt head or out-of-range length stops only the current stream

Capture files are read-only; enable `-redact` before sharing results

```powershell
go run ./cmd/ofdecode -desc ./tables.ofpd -list-opcodes
go run ./cmd/ofdecode -desc ./tables.ofpd -pcap ./capture.pcapng -port 11001 -redact -out ./decoded.jsonl
```

## `ofpack` Container Packing

`ofpack` covers the container section format and leaves game-specific directory layouts, table names, and asset paths out of scope

Callers provide the data, and the tool assembles and encodes it

| Flag | Default | Description |
| --- | --- | --- |
| `-descriptors` | required | Network protocol FileDescriptorSet file |
| `-cfg-descriptors` | empty | Optional config-table FileDescriptorSet file |
| `-rows` | empty | Row-set directory where every JSON file must be a row array and the file name without extension becomes the section name |
| `-texts`, `-scene-assets` | empty | Optional texts and scene-asset section JSON holding a name-to-row-array object |
| `-source-version` | required | Data source version string recorded in the container header |
| `-producer-version` | `unknown` | Producer version string recorded in the container header |
| `-out` | required | Output path, with missing parent directories created automatically |

Packing fails directly when the row directory holds no JSON file or any file is not a row array, and a bad file is not skipped silently

The main server decodes containers, while generating them is outside its scope; it refuses to start when the container format version does not match its target

```powershell
go run ./cmd/ofpack -descriptors ./net-descriptors.bin -cfg-descriptors ./cfg-descriptors.bin -rows ./rows -source-version example -out ./tables.ofpd
```

## `ofbench` Benchmarking

`ofbench` emulates real clients using the project's own protocol registry and framing

The flow has three steps: provision and log in accounts over HTTP, open TCP connections for token verification and player login, then drive uplink traffic from a weighted behavior profile

A reader goroutine tallies every downlink frame by ID

Accounts are generated as a prefix plus a four-digit index, such as `bench0001@example.com`, and kept separate from real users

To avoid accidentally hitting an unrelated service through default ports, `-addr`, `-gate`, `-password`, `-tables`, and `-config` are all required without defaults

Startup cross-checks target ports against the server config

The server is best run without debug mode and with file logging disabled

| Flag | Default | Description |
| --- | --- | --- |
| `-addr` | required | HTTP Dispatch base URL, for example `http://127.0.0.1:18881` |
| `-gate` | required | Game TCP gateway address, for example `127.0.0.1:11001` |
| `-password` | required | Benchmark account password, with examples written as `example-password` |
| `-config` | required | Benchmarked server config path, proving which ports are actually in use |
| `-tables` | required | Container path, since the tool ships no protocol data of its own |
| `-c` | 10 | Concurrent virtual players, alongside `-duration`, `-seed`, a `-interval` tick override, and `-prepare-only` account provisioning mode |
| `-profile` | `capture` | Behavior profile, where `capture` approximates real traffic and `active` raises the movement-frame share to measure broadcast fan-out |
| `-pair` | off | Paired two-client mode measuring how long a movement message takes to become visible to the other client |
| `-out` | empty | JSON report path, falling back to stdout when empty |

The report aggregates per-stage success and failure counts, eight error classes, login and bidirectional packet and byte rates, a per-ID traffic matrix, and latency percentiles

Pair mode additionally reports movement-visibility latency

```powershell
go build -o ./ofbench ./cmd/ofbench
./ofbench -addr http://127.0.0.1:18881 -gate 127.0.0.1:11001 -config ./configs/config.yaml -tables ./tables.ofpd -password example-password -c 100 -duration 20s -profile capture -out ./bench-out.json
./ofbench -addr http://127.0.0.1:18881 -gate 127.0.0.1:11001 -config ./configs/config.yaml -tables ./tables.ofpd -password example-password -c 100 -duration 20s -profile active -out ./bench-active.json
```

## The `pcapreader` Package

This is a pure-Go capture reader and TCP stream reassembler

It has no CGO, libpcap, or native header dependency, produces byte streams, and parses no protocol

`ofdecode` is built on top of this package

| Type or function | Description |
| --- | --- |
| `ReadTCPSegments(path)` | Auto-detects pcapng versus classic pcap by magic bytes and returns every IPv4 TCP payload segment |
| `ReassembleStream(segs)` | Reassembles one unidirectional stream by sequence number into contiguous blocks, splitting at gaps |
| `TCPSegment` | Capture time, both endpoint addresses and ports, sequence number, flags, and payload |
| `StreamKey` | Four-tuple identifying one unidirectional stream for grouping and direction checks |
| `StreamChunk` | One reassembled contiguous byte block with its starting capture time |

Retransmitted and overlapping segments keep the first arrival and emit no duplicate payload

The two exported functions share no global state and mutate no input, so identical input yields identical output for easy comparison

Captures are read-only, and protocol decoding belongs to the caller

## Console Framework and Internationalization

Command execution is decoupled from the input loop: command functions take arguments and return text, so unit tests can drive the execution entry directly

Terminal input enters a raw-mode line editor with Tab completion and in-memory history via the arrow keys (128 entries by default, not persisted on exit)

Piped input uses line scanning without any control sequences

Commands drive the game engine through a minimal interface covering online lookup, granting, teleport, account, mute, and stats operations, so the console holds no engine implementation details

| Command family | Contents |
| --- | --- |
| Observation and granting | `help`, `ping`, `online`, `tps`, paginated `ls` table lookup, `give` granting, `tp` teleporting, `photo` quota reset |
| Accounts, language, and permissions | `account` management, `debug` packet-log switch, `language` switching, `op`, `deop`, and the `perm` family |
| Exit | `quit` triggers the shutdown callback and is blocked in the chat console |

The local console executes commands without checking any caller

The in-game chat console reuses the same instance but validates each command against its permission node

Exit and language switching are unavailable there because they mutate server-side state

On the chat side, ChatCommandNode first maps the line to a node and rejects unavailable commands, then ExecuteAs validates that node before running the same dispatcher

```go
cons := console.NewWithLanguageAndPermissions(engine, rawLanguage, permManager)
node, available := console.ChatCommandNode(line)
if !available {
    return "", nil
}
out, _ := cons.ExecuteAs(ctx, actorUID, line)
fmt.Fprintln(w, out)
```

Internationalization uses four same-key tables with single-language rendering

Simplified Chinese, Traditional Chinese, Japanese, and English share one key set, with placeholder consistency asserted by tests

Rendering formats only the active language side; a missing key returns the key itself so gaps surface immediately

Language precedence runs runtime command above config above the English fallback; empty and unsupported values fall back to English

A switch first updates memory and syncs the shared runtime, then writes back to the config file used at startup while preserving its comments and other fields

A failed write-back keeps the session on the new language with a warning

The same runtime language is injected into the network layer, Dispatch, and the game layer

The startup banner and shutdown notices follow a switch immediately

Protocol and storage diagnostics stay in English for searchability

Permission node names and descriptions are likewise looked up by keys built from node IDs

## The Tree Permission System

`internal/permission` manages grantable nodes as a tree of dotted IDs

A check walks from the target node up its ancestor chain, so granting a parent covers every descendant

Storage records only the granted ID itself, without expanding children

```text
admin
├── admin.perm (node and group edits, check subtree)
├── admin.chat (mute and unmute)
├── admin.give / .tp / .account and other leaves
help / ping / perm.check (independent roots)
```

| Mechanism | Implementation notes |
| --- | --- |
| Merged check | Direct grants, group grants, and the implicit default group merge into one set that matches on any ancestor hit |
| Persistence | Grants, expiries, and group relations live in the unified key-value archive with no new tables, and an empty set is written back as an empty array |
| Timed grants | Grants may carry an expiry, with expired entries filtered on read and dropped on the next write and permanent grants carrying no expiry entry |
| Default group | Applies implicitly to everyone and grants the help, ping, and self-check nodes, with membership irremovable and the group undeletable |
| Bootstrap root | Configured bootstrap UIDs receive `admin` at startup, covering the whole `admin.*` subtree |

Historical chat aliases are normalized into the chat-management subtree on both read and write; an extension node registers after its parent

In-process changes perform read-modify-write under the write lock, with no cross-process coordination in this package

Missing records, a zero ID, unknown nodes, and corrupt archives all resolve to unauthorized

Console `op` and `deop` manage root-node granting and revocation

The `perm` family covers tree listing, per-player checks, and node and group edits

Timed arguments accept day/hour/minute/second combinations, and omission means permanent

Usage details are in the [Console Commands Manual](../guide/console-commands_en-US.md)

How the pieces connect:

- `ofpack` produces the container the other three tools consume
- `pcapreader` serves offline decoding
- The console plus permission system are shared by the local terminal and the chat console

Run `npm run check` to verify code changes

See [storage-and-config_en-US.md](storage-and-config_en-US.md) for storage key conventions
