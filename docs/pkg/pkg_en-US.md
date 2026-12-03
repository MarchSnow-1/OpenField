# Shared Packages

> Source files: `pkg/il2cppproto/extract.go`, `pkg/pcapreader/pcap.go`, `pkg/unityfs/unityfs.go`, `pkg/unityfs/yooasset.go`
> Baseline commit: `61f2604`
> Last verified: 2026-12-03

Line numbers are relative to the corresponding files at the repository root; the line-count convention follows the non-empty-line convention in `docs/internal/netx-and-dispatch/netx_en-US.md`, and the physical total line counts of the four Go files are 360, 363, 508, and 314, respectively

## 1. Module Positioning and Responsibility Boundaries

### 1.1 The Four Responsibilities of `pkg/`

| Subpackage / File | Scope of responsibility | Implementation location | Out-of-scope areas and basis |
| --- | --- | --- | --- |
| `pkg/il2cppproto` (`extract.go`) | Extracts the C#-embedded `FileDescriptorProto` from `global-metadata.dat` and `GameAssembly.dll` of a local IL2CPP client, exposing only `ExtractNetworkDescriptorSet` as its external entry point | `pkg/il2cppproto/extract.go:1-5`, `pkg/il2cppproto/extract.go:40-176` | Does not handle MsgID routing and does not load static game tables; the source only performs literal location, PE section scanning, and Protobuf validation (`pkg/il2cppproto/extract.go:44-175`) |
| `pkg/pcapreader` (`pcap.go`) | Recognizes `.pcapng` and classic `.pcap` magic numbers, extracts IPv4 TCP segments carrying payloads, and reassembles unidirectional streams by relative sequence number | `pkg/pcapreader/pcap.go:1-5`, `pkg/pcapreader/pcap.go:54-78`, `pkg/pcapreader/pcap.go:324-363` | Does not handle frame header parsing, Snappy decompression, or Protobuf decoding, which live in the caller `cmd/ofdecode/main.go:157-230`; the package imports do not include `internal/protocol` (`pkg/pcapreader/pcap.go:8-17`) |
| `pkg/unityfs` (`unityfs.go`) | Read-only parsing of the UnityFS container header, block table, and directory nodes; after decompressing blocks, filters TextAssets with classID 49 from the SerializedFile | `pkg/unityfs/unityfs.go:1-5`, `pkg/unityfs/unityfs.go:133-289`, `pkg/unityfs/unityfs.go:370-508` | Does not write back to the Bundle and does not implement the LZMA branch; `compLZMA` returns an error directly (`pkg/unityfs/unityfs.go:121-122`) |
| `pkg/unityfs` (`yooasset.go`) | Parses the YooAsset 2.0.0 binary manifest and locates Bundle paths on disk by hash | `pkg/unityfs/yooasset.go:1-5`, `pkg/unityfs/yooasset.go:160-266`, `pkg/unityfs/yooasset.go:272-314` | Does not download assets and does not verify the consistency of `FileHash` and `FileCRC`; during parsing it only reads fields into the structure (`pkg/unityfs/yooasset.go:241-261`) |

### 1.2 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `cmd/ofextract` | Calls `unityfs`'s `FindLatestManifest`, `ParseYooManifest`, `ResolveBundleFile`, `ExtractTextAssets` and `il2cppproto`'s `ExtractNetworkDescriptorSet`; path filtering, temporary directories, and container construction remain with the caller | `cmd/ofextract/main.go:105-168`, `cmd/ofextract/main.go:200-245` |
| `cmd/ofdecode` | Calls `pcapreader`'s `ReadTCPSegments` and `ReassembleStream`; grouping by port and host, frame splitting, and JSONL output remain with the caller | `cmd/ofdecode/main.go:91-155`, `cmd/ofdecode/main.go:157-230` |
| `internal/protocol` | Frame header and payload decoding are performed by the caller through `reg.DecodePacketHead` and `reg.DecodeBody`; `pkg/pcapreader` does not depend on this package | `cmd/ofdecode/main.go:187`, `cmd/ofdecode/main.go:198`, `pkg/pcapreader/pcap.go:8-17` |

## 2. Core Data Structures and Persistence

### 2.1 pcap Packet Record Structures

`TCPSegment` (`pkg/pcapreader/pcap.go:22-31`)

| Field | Type | Line | Meaning |
| --- | --- | --- | --- |
| `Timestamp` | `time.Time` | 23 | Timestamp read from `.pcapng` / `.pcap` files, converted separately for classic pcap and pcapng (`pkg/pcapreader/pcap.go:120-125`, `pkg/pcapreader/pcap.go:221-223`) |
| `SrcIP` / `DstIP` | `string` | 24-25 | Converted from IPv4 header bytes 12:16 and 16:20 (`pkg/pcapreader/pcap.go:286-287`) |
| `SrcPort` / `DstPort` | `uint16` | 26-27 | TCP header bytes 0:2 and 2:4, read in big-endian order (`pkg/pcapreader/pcap.go:293-294`) |
| `Seq` | `uint32` | 28 | TCP sequence number, taken from TCP header bytes 4:8 (`pkg/pcapreader/pcap.go:295`) |
| `Flags` | `uint8` | 29 | TCP flags byte, taken from TCP header index 13 (`pkg/pcapreader/pcap.go:297`) |
| `Payload` | `[]byte` | 30 | A copy of the payload, produced by `copy` (`pkg/pcapreader/pcap.go:305-306`) |

| Structure | Fields | Line | Purpose |
| --- | --- | --- | --- |
| `StreamKey` | `SrcIP`, `SrcPort`, `DstIP`, `DstPort` | `pkg/pcapreader/pcap.go:36-41` | Uniquely identifies a unidirectional TCP stream; the caller uses it as a grouping key (`cmd/ofdecode/main.go:100-113`) |
| `StreamChunk` | `Timestamp`, `Data` | `pkg/pcapreader/pcap.go:46-49` | A contiguous run of bytes after reassembly and its corresponding capture timestamp |

### 2.2 UnityFS File Header and Block Table Structures

The file header is read in byte-cursor order inside `ExtractTextAssets`; the source does not define a named structure for it (`pkg/unityfs/unityfs.go:138-171`)

| Read order | Field | Read method | Line |
| --- | --- | --- | --- |
| 1 | Signature | `cstr()`, must equal `UnityFS` | `pkg/unityfs/unityfs.go:139-142` |
| 2 | `version` | `u32()` | `pkg/unityfs/unityfs.go:143-146` |
| 3 | First cstring | `cstr()`, unnamed in the source | `pkg/unityfs/unityfs.go:147-149` |
| 4 | Second cstring | `cstr()`, unnamed in the source | `pkg/unityfs/unityfs.go:150-152` |
| 5 | `totalSize` | `i64()` | `pkg/unityfs/unityfs.go:153-156` |
| 6 | `compInfoSize` | `u32()` | `pkg/unityfs/unityfs.go:157-160` |
| 7 | `uncompInfoSize` | `u32()` | `pkg/unityfs/unityfs.go:161-164` |
| 8 | `flags` | `u32()` | `pkg/unityfs/unityfs.go:165-168` |
| 9 | Alignment | `align(16)` when `version >= 7` | `pkg/unityfs/unityfs.go:169-171` |

| Structure / Field | Type | Line | Meaning |
| --- | --- | --- | --- |
| `blockInfo.uncompressedSize` | `uint32` | `pkg/unityfs/unityfs.go:36` | Block length after decompression, accumulated into `totalUncomp` (`pkg/unityfs/unityfs.go:225`) |
| `blockInfo.compressedSize` | `uint32` | `pkg/unityfs/unityfs.go:37` | Block length in the Bundle, used to advance the cursor (`pkg/unityfs/unityfs.go:267`) |
| `blockInfo.flags` | `uint16` | `pkg/unityfs/unityfs.go:38` | The low 6 bits give the compression type (`pkg/unityfs/unityfs.go:262`) |
| `dirNode.offset` / `dirNode.size` | `int64` / `int64` | `pkg/unityfs/unityfs.go:42-43` | The node's slice range in the decompressed contiguous stream (`pkg/unityfs/unityfs.go:278-281`) |
| `dirNode.flags` | `uint32` | `pkg/unityfs/unityfs.go:44` | Parsed as a SerializedFile only when bit 2 (`0x04`) is set (`pkg/unityfs/unityfs.go:275`) |
| `dirNode.path` | `string` | `pkg/unityfs/unityfs.go:45` | Node path, used in error messages (`pkg/unityfs/unityfs.go:284`) |
| `TextAsset.Name` / `TextAsset.Data` | `string` / `[]byte` | `pkg/unityfs/unityfs.go:31-32` | The TextAsset's `m_Name` and the raw `m_Script` bytes (`pkg/unityfs/unityfs.go:502-505`) |

Block table read order: skip the 16-byte `uncompressedDataHash` (`pkg/unityfs/unityfs.go:201-204`), read `blockCount` (`pkg/unityfs/unityfs.go:205`), read `u32`, `u32`, `u16` for each block (`pkg/unityfs/unityfs.go:211-226`), then read `nodeCount` and, for each node, `i64`, `i64`, `u32`, `cstr` (`pkg/unityfs/unityfs.go:228-251`)

### 2.3 YooAsset Packaging Index Structures

| Structure | Fields | Line | Meaning |
| --- | --- | --- | --- |
| `YooManifest` | `FileVersion`, `EnableAddressable`, `LocationToLower`, `IncludeAssetGUID` | `pkg/unityfs/yooasset.go:20-23` | File version and three `u8` boolean flags (`pkg/unityfs/yooasset.go:171-188`) |
| `YooManifest` | `OutputNameStyle`, `BuildPipeline`, `PackageName`, `PackageVersion` | `pkg/unityfs/yooasset.go:24-27` | Reads `i32`, `str`, `str`, `str` in order (`pkg/unityfs/yooasset.go:190-201`) |
| `YooManifest` | `Assets`, `Bundles` | `pkg/unityfs/yooasset.go:28-29` | Slices of logical asset entries and physical Bundle entries (`pkg/unityfs/yooasset.go:203-262`) |
| `YooAssetEntry` | `Address`, `AssetPath`, `AssetGUID`, `Tags`, `BundleID` | `pkg/unityfs/yooasset.go:36-40` | Reads `str`, `str`, `str`, `strArray`, `i32` per entry (`pkg/unityfs/yooasset.go:209-225`) |
| `YooBundleEntry` | `BundleName`, `UnityCRC`, `FileHash`, `FileCRC`, `FileSize` | `pkg/unityfs/yooasset.go:47-51` | Reads `str`, `u32`, `str`, `str`, `i64` per entry (`pkg/unityfs/yooasset.go:235-249`) |
| `YooBundleEntry` | `Encrypted`, `Tags`, `DependIDs` | `pkg/unityfs/yooasset.go:52-54` | Reads a `u8` converted to boolean, then `strArray` and `i32Array` (`pkg/unityfs/yooasset.go:250-260`) |

### 2.4 Other Structures and Persistence

| Structure / Constant group | Location | Description |
| --- | --- | --- |
| `pdataFunc` | `pkg/il2cppproto/extract.go:30-33` | `.pdata` function boundaries `{begin, end}`, constructed by `parsePData` (`pkg/il2cppproto/extract.go:209-222`) |
| `metadataSanity`, `usageTypeStringLit`, `defaultB64ChunkWidth` | `pkg/il2cppproto/extract.go:24-28` | Values are `0xFAB11BAF`, `5`, and `60`, respectively |
| `beReader` / `endianReader` / `leReader` | `pkg/unityfs/unityfs.go:48-51`, `pkg/unityfs/unityfs.go:291-295`, `pkg/unityfs/yooasset.go:57-60` | All are local cursor readers of the form `{data, off}` or `{data, off, bo}` |

| Object | Persistence | Basis |
| --- | --- | --- |
| `TCPSegment`, `StreamChunk`, `YooManifest`, `TextAsset`, `FileDescriptorSet` | Not persisted; all are constructed inside functions and handed to the caller through return values, and are empty after a process restart | `pkg/pcapreader/pcap.go:54-78`, `pkg/unityfs/yooasset.go:160-265`, `pkg/unityfs/unityfs.go:133-289`, `pkg/il2cppproto/extract.go:159-176` |
| Extracted TextAsset bytes | `pkg/unityfs` does not write them to disk; the caller writes them to a temporary directory | `cmd/ofextract/main.go:148-154` |

## 3. Protocol and Entry Point Inventory

### 3.1 Exported Go Functions

| File | Exported function | Signature | Line | Return value |
| --- | --- | --- | --- | --- |
| `pkg/il2cppproto/extract.go` | `ExtractNetworkDescriptorSet` | `(clientDir string, targetNames []string) (*descriptorpb.FileDescriptorSet, error)` | 40 | A collection of `FileDescriptorProto` appended in the order of `targetNames` (`pkg/il2cppproto/extract.go:159-175`) |
| `pkg/pcapreader/pcap.go` | `ReadTCPSegments` | `(path string) ([]TCPSegment, error)` | 54 | Detects the magic number automatically, then dispatches to `readPcapNG` or `readPcap` (`pkg/pcapreader/pcap.go:69-77`) |
| `pkg/pcapreader/pcap.go` | `ReassembleStream` | `(segs []TCPSegment) []StreamChunk` | 324 | Byte chunks sorted by relative sequence number with retransmission overlaps removed (`pkg/pcapreader/pcap.go:338-362`) |
| `pkg/unityfs/unityfs.go` | `ExtractTextAssets` | `(bundlePath string) ([]TextAsset, error)` | 133 | TextAssets from all SerializedFile nodes (`pkg/unityfs/unityfs.go:270-288`) |
| `pkg/unityfs/yooasset.go` | `ParseYooManifest` | `(path string) (*YooManifest, error)` | 160 | The parsed binary manifest (`pkg/unityfs/yooasset.go:168-264`) |
| `pkg/unityfs/yooasset.go` | `FindLatestManifest` | `(clientDir string) (string, error)` | 272 | The `PackageManifest_DefaultPackage_*.bytes` path pointed to by the version file (`pkg/unityfs/yooasset.go:273-295`) |
| `pkg/unityfs/yooasset.go` | `ResolveBundleFile` | `(clientDir string, b YooBundleEntry) (string, error)` | 301 | The Bundle path in the update cache or in StreamingAssets (`pkg/unityfs/yooasset.go:302-313`) |

There are 7 exported functions in total; the remaining functions in the four files are package-internal functions whose names start with a lowercase letter

### 3.2 Exported Go Types

| Type | File and line |
| --- | --- |
| `TCPSegment` | `pkg/pcapreader/pcap.go:22` |
| `StreamKey` | `pkg/pcapreader/pcap.go:36` |
| `StreamChunk` | `pkg/pcapreader/pcap.go:46` |
| `TextAsset` | `pkg/unityfs/unityfs.go:30` |
| `YooManifest` | `pkg/unityfs/yooasset.go:19` |
| `YooAssetEntry` | `pkg/unityfs/yooasset.go:35` |
| `YooBundleEntry` | `pkg/unityfs/yooasset.go:46` |

There are 7 exported types in total

### 3.3 Magic Numbers, Markers, and Branch Values

| Object | Value | Branch | Basis |
| --- | --- | --- | --- |
| pcapng Section Header Block | `0x0A0D0D0A` | Takes the `readPcapNG` path; on encountering a new block, resets the interface table and the timestamp-resolution table | `pkg/pcapreader/pcap.go:71-72`, `pkg/pcapreader/pcap.go:162-167` |
| Classic pcap magic numbers | `0xA1B2C3D4`, `0xD4C3B2A1`, `0xA1B23C4D`, `0x4D3CB2A1` | Takes the `readPcap` path; the latter two parse `tsSub` in nanoseconds | `pkg/pcapreader/pcap.go:73-74`, `pkg/pcapreader/pcap.go:89-99`, `pkg/pcapreader/pcap.go:121-125` |
| pcapng block types | `0x00000001` (IDB), `0x00000006` (EPB) | Records the link type / timestamp resolution and extracts the link frame, respectively | `pkg/pcapreader/pcap.go:168-200`, `pkg/pcapreader/pcap.go:201-227` |
| Link types | `1`, `0`, `108`, `101`, `113`, `276` | Each skips a link-layer header of a different length before handing off to IPv4 parsing | `pkg/pcapreader/pcap.go:234-268` |
| metadata magic number | `0xFAB11BAF` | Returns a sanity error on mismatch | `pkg/il2cppproto/extract.go:25`, `pkg/il2cppproto/extract.go:186-189` |
| metadataUsage token | `usageTypeStringLit << 29 \| litIdx << 1 \| 1` | Locates the slot in `.data` with an 8-byte little-endian needle | `pkg/il2cppproto/extract.go:118-125`, `pkg/il2cppproto/extract.go:273-276` |
| UnityFS signature and flags | `UnityFS`; `0x80`, `0x200`, `0x3F` | Control, respectively, whether the block table is at the end of the file, 16-byte alignment of the data start, and the compression-type mask | `pkg/unityfs/unityfs.go:140`, `pkg/unityfs/unityfs.go:173-195`, `pkg/unityfs/unityfs.go:262` |
| TextAsset classID | `49` | Extracted only when the `typeClassIDs` pointed to by the object's `typeID` equals 49 | `pkg/unityfs/unityfs.go:24`, `pkg/unityfs/unityfs.go:484-486` |
| Compression types | `0`, `1`, `2`, `3` | Correspond to `compNone`, `compLZMA`, `compLZ4`, `compLZ4HC`, respectively; LZMA returns a not-implemented error | `pkg/unityfs/unityfs.go:19-22`, `pkg/unityfs/unityfs.go:102-125` |
| YooAsset manifest magic number | `OOY\x00` | Returns a magic error on mismatch | `pkg/unityfs/yooasset.go:165-167` |

### 3.4 Command-Line Entry Points

| Tool | Arguments | Line | Role |
| --- | --- | --- | --- |
| `cmd/ofextract` | `-client`, `-protocoldata`, `-inspect` | `cmd/ofextract/main.go:56-58` | Specifies the client directory, the output container path, or performs a read-only inspection of an existing container |
| `cmd/ofdecode` | `-desc`, `-list-opcodes`, `-pcap`, `-port`, `-host`, `-out`, `-redact` | `cmd/ofdecode/main.go:64-70` | Specifies protocol data, lists opcodes, the `.pcapng` / `.pcap` file path, port and host filters, the output path, and the redaction switch |

## 4. Configuration Table Dependencies

**No static game configuration table dependencies**

| Fact | Basis |
| --- | --- |
| The four Go files do not read `protocoldata/tables.gz` and do not reference the table-loading code in `internal/gamedata` | Import lists, see `pkg/il2cppproto/extract.go:8-22`, `pkg/pcapreader/pcap.go:8-17`, `pkg/unityfs/unityfs.go:8-16`, `pkg/unityfs/yooasset.go:8-14` |
| The names of the proto files to extract are passed in by the caller | `cmd/ofextract/main.go:201` |
| Static table content is extracted from Bundles as TextAsset bytes and passed by the caller to `protocoldata.Build` | `cmd/ofextract/main.go:139`, `cmd/ofextract/main.go:232` |

The packages read client file paths, not game configuration tables

| Dependency | Value / key | Purpose | Behavior when missing | Basis |
| --- | --- | --- | --- | --- |
| IL2CPP metadata path | `launcher_Data/il2cpp_data/Metadata/global-metadata.dat` | Reads the string-literal table | `os.ReadFile` errors are wrapped as `load metadata literals` | `pkg/il2cppproto/extract.go:41-47`, `pkg/il2cppproto/extract.go:178-182` |
| IL2CPP assembly path | `GameAssembly.dll` | `pe.Open` and reads the `il2cpp`, `.data`, `.pdata` sections | Returns an error when opening fails or any section is missing | `pkg/il2cppproto/extract.go:42`, `pkg/il2cppproto/extract.go:85-96` |
| YooAsset manifest directory | Update `launcher_Data/yoo/DefaultPackage/ManifestFiles` takes priority, falling back to `launcher_Data/StreamingAssets/yoo/DefaultPackage` | Reads the version file to compose the `.bytes` path | Returns `cannot locate PackageManifest version file` when the version file cannot be read in either location | `pkg/unityfs/yooasset.go:273-295` |
| Bundle file | Update `CacheFiles/<first-two>/<FileHash>/__data` takes priority, falling back to `StreamingAssets/<FileHash>.bundle` | Handed to `ExtractTextAssets` | Returns `bundle file not found` when neither location exists | `pkg/unityfs/yooasset.go:301-313` |

## 5. Key Call Chains and State Machines

### 5.1 Parsing UnityFS Bundles → YooAsset Indexing → Asset Extraction

The trigger is the invocation of `run` in `cmd/ofextract` (`cmd/ofextract/main.go:86-100`). The chain first locates and parses the manifest, then collects BundleIDs by `AssetPath`, and only then parses the UnityFS Bundles; it ends with the `pb`, `config`, `tables` subdirectories and `extract_meta.txt` under the temporary directory

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `FindLatestManifest(clientDir)` checks the update version file first, then falls back to StreamingAssets, returning the manifest path | `cmd/ofextract/main.go:106`, `pkg/unityfs/yooasset.go:272-295` |
| 2 | `ParseYooManifest(manifestPath)` reads out `Assets` and `Bundles` | `cmd/ofextract/main.go:112`, `pkg/unityfs/yooasset.go:160-265` |
| 3 | Collects `seenBundles[BundleID]` by prefix-matching the `AssetPath` in `targetSpecs` | `cmd/ofextract/main.go:34-53`, `cmd/ofextract/main.go:119-127` |
| 4 | `ResolveBundleFile(clientDir, manifest.Bundles[bid])` locates the file on disk | `cmd/ofextract/main.go:131-132`, `pkg/unityfs/yooasset.go:301-313` |
| 5 | `ExtractTextAssets(bPath)` decompresses blocks and extracts TextAssets by node slices | `cmd/ofextract/main.go:139`, `pkg/unityfs/unityfs.go:133-289` |
| 6 | After `assetFileName` adds an extension, `os.WriteFile` writes to the temporary directory | `cmd/ofextract/main.go:148-154`, `cmd/ofextract/main.go:173-195` |
| 7 | Another branch: after `extractAssets` returns, calls `ExtractNetworkDescriptorSet(clientDir, targets)` to generate `net_full_descriptor_set.bytes` | `cmd/ofextract/main.go:93-98`, `cmd/ofextract/main.go:200-222`, `pkg/il2cppproto/extract.go:40-176` |
| 8 | `protocoldata.Build(rawDir)` generates the container and writes it to the `-protocoldata` path | `cmd/ofextract/main.go:228-245` |

```mermaid
graph TD
    A[ofextract run creates temporary directory] -->|FindLatestManifest| B[Locate PackageManifest bytes file]
    B -->|ParseYooManifest| C[YooManifest Assets and Bundles]
    C -->|AssetPath matches targetSpecs| D[seenBundles BundleID set]
    D -->|ResolveBundleFile| E[Bundle path on disk]
    E -->|ExtractTextAssets| F[TextAsset list]
    F -->|os.WriteFile| G[Temporary directories pb config tables]
    A -->|ExtractNetworkDescriptorSet| H[net_full_descriptor_set.bytes]
    G -->|protocoldata.Build| I[tables.gz container]
    H -->|protocoldata.Build| I
```

### 5.2 pcapng → TCP Reassembly → Protocol Decoding

The trigger is starting `cmd/ofdecode` with `-pcap` (`cmd/ofdecode/main.go:87-94`). The chain first loads the registry, then groups by `StreamKey` for unidirectional stream reassembly, and finally the caller splits by frame header and decodes; it ends with a `DecodedRecord` list and JSONL output

| Step | Action | Source location |
| --- | --- | --- |
| 1 | `loadRegistry` distinguishes the container from a bare descriptor set by the `OFPD` magic number, yielding a `*protocol.Registry` | `cmd/ofdecode/main.go:48-61`, `cmd/ofdecode/main.go:73-76` |
| 2 | `ReadTCPSegments(*pcapPath)` dispatches by magic number and extracts segments carrying payloads | `cmd/ofdecode/main.go:91`, `pkg/pcapreader/pcap.go:54-78` |
| 3 | Filters by `-port` and `-host`, grouping by `StreamKey` into unidirectional streams | `cmd/ofdecode/main.go:100-114` |
| 4 | `ReassembleStream(segList)` sorts and removes retransmission overlaps | `cmd/ofdecode/main.go:125`, `pkg/pcapreader/pcap.go:324-363` |
| 5 | `decodeOverFieldStream` concatenates `chunks` into `buf`, recording each chunk's end offset and timestamp | `cmd/ofdecode/main.go:157-169` |
| 6 | Reads a 2-byte big-endian `headLen`, validates `0`, `4096`, and out-of-bounds values, then calls `reg.DecodePacketHead` | `cmd/ofdecode/main.go:182-190` |
| 7 | `reg.DecodeBody(head.MsgID, head.Flag, buf[bodyStart:bodyEnd])` yields the message name, message, plaintext, or error | `cmd/ofdecode/main.go:198` |
| 8 | On success, `protocol.MarshalJSON` and redaction as needed; on failure, records `Error` and `RawHex` | `cmd/ofdecode/main.go:210-225` |
| 9 | Records are stably sorted by `Timestamp`, then written as JSONL or printed as a summary | `cmd/ofdecode/main.go:130-154` |

```mermaid
graph TD
    A[ofdecode main loads registry] -->|ReadTCPSegments| B[TCPSegment list]
    B -->|Filter and group by StreamKey| C[Unidirectional stream segList]
    C -->|ReassembleStream| D[StreamChunk sequence]
    D -->|decodeOverFieldStream concatenates buf| E[Split frames by headLen]
    E -->|DecodePacketHead| F[PacketHead]
    F -->|DecodeBody| G[DecodedRecord list]
    G -->|json.Encoder| H[JSONL output]
```

## 6. Concurrency, Lock Ordering, and Invariants

| Fact | Basis |
| --- | --- |
| The four Go files use no `goroutine`, `chan`, `sync`, or `atomic`, and the packages contain no mutable global variables | Import lists, see `pkg/il2cppproto/extract.go:8-22`, `pkg/pcapreader/pcap.go:8-17`, `pkg/unityfs/unityfs.go:8-16`, `pkg/unityfs/yooasset.go:8-14`; constant groups, see `pkg/il2cppproto/extract.go:24-28` and `pkg/unityfs/unityfs.go:18-25` |
| The cursors of `beReader`, `endianReader`, and `leReader` advance only within the same function; bounds are checked before reads, and out-of-bounds reads return an error | `pkg/unityfs/unityfs.go:53-100`, `pkg/unityfs/unityfs.go:297-368`, `pkg/unityfs/yooasset.go:62-153` |
| `parseLinkTCP` copies the payload into a new slice and returns it; the returned value does not share the underlying array with the buffer used when reading `.pcapng` / `.pcap` files | `pkg/pcapreader/pcap.go:305-316` |
| `ReassembleStream` sorts with `sort.SliceStable`, placing longer payloads first when relative sequence numbers are equal; the cursor moves only forward and does not move backward, so covered retransmission fragments do not enter the result | `pkg/pcapreader/pcap.go:335-361` |
| Relative sequence numbers are computed with `int32` differences; the source comment limits this approach to 32-bit wraparound scenarios in a single stream of less than 2 GiB | `pkg/pcapreader/pcap.go:319-323`, `pkg/pcapreader/pcap.go:335` |

## 7. Related Tests and Acceptance Commands

There are no `*_test.go` files under `pkg/` (a search for `pkg/**/*_test.go` returned no results)

| Verification target | Verification content | Command |
| --- | --- | --- |
| Four Go packages | The packages compile | `go build ./pkg/...` |
| Go exported entry points | 7 exported functions and 7 exported types are accessible from outside the packages | `go doc openfield/pkg/pcapreader` |
| Go exported entry points | The signature and comment of `ExtractNetworkDescriptorSet` are visible | `go doc openfield/pkg/il2cppproto.ExtractNetworkDescriptorSet` |
| Go exported entry points | The fields of `YooManifest` and `YooBundleEntry` are visible | `go doc openfield/pkg/unityfs.YooManifest` |
| In-package tests | There are no test files in the source; this command is used to confirm `no test files` | `go test ./pkg/... -count=1` |
| Static checks | The packages pass the `go vet` check | `go vet ./pkg/...` |
| Asset extraction chain | The `Parsing UnityFS Bundles → YooAsset indexing → asset extraction` chain produces the protocol data container | `go run ./cmd/ofextract -client <example-client-dir> -protocoldata ./protocoldata/tables.gz` |
| `.pcapng` decoding chain | The `pcapng → TCP reassembly → protocol decoding` chain produces JSONL | `go run ./cmd/ofdecode -desc ./protocoldata/tables.gz -pcap <example.pcapng> -out <example.jsonl>` |
| opcode list | The registry can list all MsgID mappings | `go run ./cmd/ofdecode -list-opcodes` |

`<example-client-dir>`, `<example.pcapng>`, and `<example.jsonl>` in the commands are placeholders; the source example for `-client` is at `cmd/ofextract/main.go:72`, and the source example for `-pcap` is at `cmd/ofdecode/main.go:88`
