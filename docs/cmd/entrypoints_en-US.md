# Command-Line Entry Points

> Sources covered: `cmd/openfield/main.go`, `cmd/ofdecode/main.go`, `cmd/ofpack/main.go`, `cmd/ofbench/main.go`, `internal/permission/permission.go`, `internal/console/console_permission.go`
> Verified against: `b1de720`
> Last verified: 2026-12-07

## 1. Module Positioning and Responsibility Boundaries

The four entry points under `cmd/` each do one job: `openfield` starts the server, `ofdecode` decodes captures, `ofpack` packs containers and `ofbench` runs load tests

None of them implements game business rules, which live under `internal/`

### 1.1 Entry Point Summary

| Entry point | Responsibility |
| --- | --- |
| `openfield` | Read configuration, load the container, assemble the layers, start listeners and handle signal shutdown |
| `ofdecode` | Read a pcap capture and decode it to JSONL with a container or raw descriptors |
| `ofpack` | Pack descriptors and row-set JSON into an OFPD container |
| `ofbench` | Drive load tests by emulating clients with the protocol registry |

### 1.2 Boundaries

| Entry point | Not responsible for |
| --- | --- |
| `openfield` | Parsing client resources or generating containers |
| `ofdecode` | Modifying the capture file or writing to storage |
| `ofpack` | Reading a client directory or recognizing any game path |
| `ofbench` | Changing server configuration or validating business correctness |

## 2. `openfield` Startup Chain

| Step | Action | Location |
| --- | --- | --- |
| 1 | Parse `-config`, `-debug` and `-tables` | `main.go` |
| 2 | Load and validate the YAML configuration | `internal/config` |
| 3 | Open storage, initialize the permission manager, and start logging and the async logger | `internal/store`, `internal/permission`, `internal/asynclog` |
| 4 | Resolve the container source: `-tables` then `server.tables_path` | `main.go` |
| 5 | Decode the container with `protocoldata.LoadFrom(path)` | `protocoldata` |
| 6 | Check the container format against `MinSupportedFormat` | `main.go` |
| 7 | Compile the protocol registry and build static tables | `internal/protocol`, `internal/gamedata` |
| 8 | Record the shared protocol data for paths without an engine context | `internal/game` |
| 9 | Start Dispatch HTTP, OAuth HTTPS, game TCP and log TCP | `internal/dispatch`, `internal/netx` |
| 10 | Start the console and wait for a shutdown signal | `internal/console` |

After storage opens, `permission.New(st)` runs and grants `admin` for each `cfg.Permission.BootstrapAdminUIDs`; a single failure is logged only (`main.go:113-118`), and the console receives the manager through `NewWithLanguageAndPermissions` (`main.go:164-168`)

### 2.1 Startup Failure Behavior

| Situation | Behavior |
| --- | --- |
| No container provided | One line naming `-tables` and `server.tables_path`, then exit |
| Container missing or corrupt | The error names the path and the failing step |
| Container format below the minimum | Refuse to start and state the required minimum |
| Descriptor or static table failure | Report and exit without falling back to any built-in data |

Startup errors go straight to standard error and exit, because the asynchronous logger cannot flush before the process ends

## 3. `ofdecode` Usage

| Flag | Meaning |
| --- | --- |
| `-desc` | Required, an OFPD container or a raw `net_full_descriptor_set.bytes` |
| `-pcap` | Capture file |
| `-port` / `-host` | Target port and host filters |
| `-out` | JSONL output path |
| `-list-opcodes` | Print only the MsgID to message name mapping |
| `-redact` | Redact authentication fields |

## 4. `ofpack` Usage

| Flag | Meaning |
| --- | --- |
| `-descriptors` | Required, the network protocol FileDescriptorSet |
| `-cfg-descriptors` | Optional config FileDescriptorSet |
| `-rows` | Row-set directory whose file names become section keys |
| `-texts` / `-scene-assets` | Optional row-set JSON |
| `-source-version` | Required, the data source version |
| `-producer-version` | Producer version, default `unknown` |
| `-out` | Required, the container output path |

## 5. `ofbench` Usage

`ofbench` needs `-tables` pointing at a container and `-config` pointing at the benchmarked server configuration, which keeps it from touching default ports

## 6. Shared Conventions

| Convention | Meaning |
| --- | --- |
| Container source | Always provided by the user, and the repository ships no data |
| Version information | A container records its format, producer and source versions |
| Exit code | 1 for startup failure and 0 for a normal exit |
| Temporary files | Under `.dev/`, not tracked by git |

## 7. Acceptance Commands

```powershell
$env:GOMEMLIMIT="2GiB"
go vet ./...
go build ./...
go run ./cmd/ofpack -descriptors ./example.bin -rows ./rows -source-version example -out ./example.ofpd
```
