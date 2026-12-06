# ofbench Benchmark Tool

> Source files: `cmd/ofbench/main.go`, `cmd/openfield/pprof_bench.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-06

ofbench is the reproducible OpenField benchmark tool, a development tool alongside `ofdecode`; it uses the project protocol registry and TCP framing to emulate real clients and drives traffic from an approximate real-player behavior distribution

## 1. Chain and Behavior Profiles

Each virtual player first prepares an account through HTTP `/api/register`, calls `/api/login` to take `userToken` and `uid` from `successUrl`, then opens a TCP connection, sends `1001 VerifyLoginTokenReq` and waits for `1002`, and sends `1003 PlayerLoginReq` and waits for `1004`
After login the client sends outbound packets at the profile cadence while a background reader continuously consumes all downlink frames and counts packets and bytes by opcode
The `capture` profile samples outbound behavior by approximate weights of real-player traffic, while `active` raises the `syncType:2` movement share in `1203` to 60% to 70% to measure high-activity broadcast fan-out

## 2. Command-Line Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `http://127.0.0.1:<dispatch-port>` | HTTP Dispatch base URL |
| `-gate` | `127.0.0.1:<gate-port>` | Game TCP gateway address |
| `-c` | `10` | Number of concurrent virtual players |
| `-duration` | `30s` | Observation window duration |
| `-profile` | `capture` | Behavior profile, `capture` or `active` |
| `-interval` | `0` | Behavior tick override, 0 keeps the profile 247ms |
| `-rounds` | `1073741824` | Maximum behavior rounds per connection |
| `-prefix` | `bench` | Account prefix, actual user name is `prefixindex@example.com` |
| `-password` | `<example-password>` | Password for all benchmark accounts |
| `-reuse` | `true` | Keep login state across behavior rounds |
| `-prepare` | `true` | Register accounts over HTTP before the run |
| `-seed` | `20261205` | Random seed for behavior sampling |
| `-timeout` | `10s` | HTTP and dial timeout |
| `-pair` | `false` | Paired-client mode measuring 1203 to 1206 movement visibility latency |
| `-seed` | `20261205` | Random seed for behavior sampling |
| `-out` | empty | JSON report path, empty prints to stdout |

## 3. Output Fields

| Field | Meaning |
| --- | --- |
| `config` | Run parameters including `profile`, `concurrency`, and `seed` |
| `prepare` / `http_login` | Success and failure counts of account preparation and HTTP login |
| `verify` / `player_login` | Success and failure counts of TCP `1001` and `1003` |
| `errors` | Eight failure categories: auth, network, dial, verify, login, timeout, read, and encode |
| `throughput` | Logins per second and total packets per second |
| `bidirectional.up_packets_per_sec` | Outbound packet rate |
| `bidirectional.down_packets_per_sec` | Inbound packet rate |
| `bidirectional.up_bytes_per_sec` | Outbound byte rate |
| `bidirectional.down_bytes_per_sec` | Inbound byte rate |
| `bidirectional.down_packets_per_player_sec` | Downlink packets per player per second |
| `up_opcodes` / `down_opcodes` | Packet and byte counts keyed by opcode |
| `unsupported_response` | Count of responses with uncertain mapping recorded as unsupported |
| `latency_ms` | p50 p95 p99 of verification, player login, heartbeat, status push, and emote |
| `latency_ms.movement_visibility` | Paired-client 1203 to 1206 movement visibility latency quantiles |
| `latency_ms.shop_info` / `treasure_box` | Shop and treasure box request round trip quantiles |
| `self_resource` | Benchmark process goroutine count, heap usage, and GC count |

## 4. Typical Usage

```bash
go build -o .dev/perf/ofbench ./cmd/ofbench
.dev/perf/ofbench -c 100 -duration 20s -profile capture -out .dev/perf/runs/capture-100.json
.dev/perf/ofbench -c 100 -duration 20s -profile active -out .dev/perf/runs/active-100.json
```

The server must run without `-debug` and with an empty `log.dir` so full-packet logs cannot skew the result
Between tiers, stop the server and delete `bench.db*` to keep results comparable

## 5. Related Tests and Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go vet ./cmd/ofbench` | Static check |
| `go build ./cmd/ofbench` | Build the benchmark tool |
| `go test -p=1 -count=1 ./...` | Full test suite |

The tool has no `_test.go`; its correctness is verified by smoke runs against a real server and by checking report fields
