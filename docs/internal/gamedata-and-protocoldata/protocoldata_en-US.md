# Protocol Data Container

> Sources covered: `protocoldata/protocoldata.go`, `protocoldata/inspect.go`, `protocoldata/descriptors.go`, `protocoldata/rowjson.go`, `cmd/ofpack/main.go`
> Verified against: `5f1717e`
> Last verified: 2026-12-07

## 1. Module Positioning and Responsibility Boundaries

`protocoldata` defines the OFPD container format, its read and write paths and its dump tooling, and it carries no data files

It only decides how known bytes are parsed and how known sections are serialized, while the content of those sections is decided by the packer

### 1.1 Responsibilities

| Responsibility | Location |
| --- | --- |
| Container encoding | `Encode` and `EncodeWithProducer` in `protocoldata.go` |
| Container decoding | `Decode` and `LoadFrom` in `protocoldata.go` |
| Local container lookup | `LoadFromEnv`, checking `OPENFIELD_TABLES` then `./protocoldata/tables.gz` |
| Section dump | `Inspect` in `inspect.go` |
| Descriptor compilation | `DescriptorFiles` in `descriptors.go` |
| Row and message conversion | `MessageToRow` and `RowToMessage` in `rowjson.go` |

### 1.2 Out of Scope

| Not responsible for | Evidence |
| --- | --- |
| Extracting content from client asset bundles | This repository carries no extraction code |
| Producing row content | Rows come from the packer, and this package only encodes them |
| Choosing where a container is stored | Writing is done by callers such as `cmd/ofpack` |
| Interpreting business field meaning | Sections are parsed by type, and field semantics stay unknown |

## 2. Container Format

Version 2 lays out as follows, and multi-byte integers are little endian

```
magic           4 bytes    fixed to "OFPD"
container        uint16     written version is 2
source version   varbytes   data source version
producer version varbytes   present from v2
section count    uint16     number of following section entries
──── per section ────
section name     varbytes
section type     uint8      1 raw bytes, 2 JSON row set
raw length       uint64
stored length    uint64
payload                     gzip-compressed bytes
```

A varbytes value is a LEB128 length prefix followed by raw UTF-8 bytes

## 3. Section Types and Names

| Section | Type | Content |
| --- | --- | --- |
| `net_descriptors` | raw bytes | Network protocol FileDescriptorSet |
| `cfg_descriptors` | raw bytes | Config FileDescriptorSet |
| `tables` | JSON rows | Rows grouped by `Table.Sheet` |
| `texts` | JSON rows | Text sub-table rows |
| `scene_assets` | JSON rows | Scene and mini game rows |

The reader skips unknown section names and unknown section types, and unknown row fields are ignored as well

Keys in the `texts` section may carry a BCP-47 language prefix such as `zh-Hans.StringItemText`, while an unprefixed key provides the default text

## 4. Exported Interface

| Interface | Meaning |
| --- | --- |
| `LoadFrom(path)` | Read a file and decode it, and an empty path or a read failure returns an error |
| `LoadFromEnv()` | Look up a container by the development convention and return an error when absent |
| `Decode(payload)` | Parse container bytes already in memory |
| `Encode(source, sections)` | Write a v2 container with an empty producer version |
| `EncodeWithProducer(source, producer, sections)` | Write a v2 container and record the producer version |
| `Inspect(path, out)` | Dump a container as readable JSON |
| `DescriptorFiles(raw)` | Compile descriptor bytes into a registry |
| `MessageToRow` / `RowToMessage` | Convert between messages and row objects |

### 4.1 Data Accessors

| Method | Meaning |
| --- | --- |
| `FormatVersion()` | Container format version |
| `ProducerVersion()` | Producer version, empty for a v1 container |
| `SourceVersion()` | Data source version |
| `NetDescriptors()` / `CfgDescriptors()` | The two descriptor byte sets |
| `TableRows(name)` | Row set of one table name |
| `Texts()` / `SceneRows()` / `MiniGameRows()` | Text and scene row sets |
| `Sections()` | Section descriptions for dump tools |

## 5. Version Policy

| Version | Meaning |
| --- | --- |
| `ContainerFormat` | The target version this build writes and requires, which is 1.3.0 |
| `MinSupportedFormat` | The floor this build accepts, compatible only at or above it within the same major |
| Semantic version | A different major is incompatible, a higher minor adds capability and a higher patch fixes behaviour |

- A container below `MinSupportedFormat` is rejected with a message naming the build target and the container version
- A container with another major is rejected by the reader immediately
- A container with a higher minor or patch within the same major is treated as compatible, and unknown sections and fields are skipped

## 6. Relations with Adjacent Modules

| Module | Relation |
| --- | --- |
| `cmd/openfield` | Calls `LoadFrom` at startup, checks the format version and hands data to `protocol` and `gamedata` |
| `cmd/ofpack` | Calls `EncodeWithProducer` to write a container |
| `cmd/ofdecode` | Builds the protocol registry from a container or raw descriptors |
| `internal/gamedata` | Builds runtime indexes from `Data` |

## 7. Invariants

- Sections are written in caller order and the same input produces the same bytes
- Unknown sections never block parsing, while missing required sections are judged by the caller
- A failed decode returns no partial result, so callers never run on half the data

## 8. Tests and Acceptance

```powershell
$env:GOMEMLIMIT="2GiB"
go test -count=1 ./protocoldata/
go test -count=1 ./...   # set OPENFIELD_TABLES first when a test needs container content
```

Cases that depend on real container content skip when no container is available, and the skip message names `OPENFIELD_TABLES`
