# Shared Packages

> Sources covered: `pkg/pcapreader/pcap.go`, `cmd/ofdecode/main.go`
> Verified against: `fbe8751`
> Last verified: 2026-12-06

## 1. Module Positioning and Responsibility Boundaries

`pkg/` holds offline processing code that command-line tools reuse, and it differs from `internal/` by not depending on the server runtime

Only `pcapreader` currently lives here

### 1.1 Responsibility Split

| Package | Responsibility |
| --- | --- |
| `pkg/pcapreader` | Read pcap and pcapng captures, extract TCP segments and reassemble them into contiguous byte chunks per connection |

### 1.2 Boundaries with Adjacent Modules

| Not responsible for | Evidence |
| --- | --- |
| Parsing protocol messages | Decoding is done by `cmd/ofdecode` through `internal/protocol` |
| Recognizing game directories or asset bundles | This repository carries no code that extracts client resources |
| Writing back to the capture file | The input is read-only and the output is left to the caller |

## 2. Core Data Structures

### 2.1 Capture Records

| Type | Meaning |
| --- | --- |
| `TCPSegment` | Sequence number, acknowledgement number, payload and ports of one TCP segment |
| `StreamKey` | Four-tuple identifying one connection |
| `StreamChunk` | Contiguous byte chunk after reassembly, with direction and starting sequence |

### 2.2 Reassembly Rules

- Segments are sorted by sequence number and concatenated, and a gap starts a new chunk so discontinuous data is never merged into one stream
- Retransmitted and overlapping segments keep the first arrival, so duplicated payload is never emitted twice
- Only TCP is handled and other protocols are ignored

## 3. Exported Interface

| Function | Meaning |
| --- | --- |
| `ReadTCPSegments(path)` | Read a capture file and return every TCP segment |
| `ReassembleStream(segs)` | Reassemble segments into contiguous chunks per connection and direction |

## 4. Command-Line Entry Points

`pkg/` has no entry point of its own and is called by `cmd/ofdecode`

## 5. Typical Call Chain

```
ofdecode -pcap capture.pcapng -desc tables.ofpd
  ReadTCPSegments     read the TCP segments
  ReassembleStream    reassemble into contiguous chunks
  protocol.Registry   decode by packet head
  emit JSONL
```

## 6. Concurrency and Invariants

- Both exported functions are pure: they share no global state and never mutate their input
- `ReassembleStream` produces a deterministic result for the same input, which keeps two runs comparable

## 7. Tests and Acceptance

```powershell
$env:GOMEMLIMIT="2GiB"
go vet ./pkg/...
go build ./...
```

`pcapreader` currently has no unit tests, so a change needs one decode run over a real capture plus a check that the chunk count matches expectation
