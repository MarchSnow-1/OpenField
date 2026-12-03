# Protocol Data Container

> Source files: `protocoldata/protocoldata.go`, `protocoldata/build.go`, `protocoldata/rowjson.go`, `protocoldata/sceneasset.go`, `protocoldata/descriptors.go`, `protocoldata/inspect.go`, `protocoldata/meta.go`
> Baseline commit: `61f2604`
> Last verified: 2026-12-03

## 1. Module Positioning and Responsibility Boundaries

This module defines the OFPD container format and read-only access interface for the protocol data bundled in the repository. The data is parsed from a local client by `cmd/ofextract`, written out, and distributed with the repository (`protocoldata.go:1-5`, `build.go:1-5`). At runtime, only this pre-parsed data is decoded (`protocoldata.go:104-111`, `cmd/openfield/main.go:124-144`).

### 1.1 Scope of Responsibilities

| Responsibility | Implementation Location | Description |
| --- | --- | --- |
| OFPD container definition and encoding/decoding | `protocoldata.go:20-95`, `protocoldata.go:245-369` | Constants, section names, `Encode` and `Decode` |
| Compile-time embedding and read-only access | `protocoldata.go:101-102`, `protocoldata.go:109-111`, `protocoldata.go:144-229` | `//go:embed tables.gz`; `Load` calls `Decode(payload)`; `Data` provides 8 access methods |
| Generate container from an extracted directory | `build.go:51-95` | Read descriptors, build three kinds of row-set sections, self-check after encoding |
| Bidirectional conversion between config table rows and JSON row objects | `rowjson.go:25-32`, `rowjson.go:84-90` | `MessageToRow` and `RowToMessage` |
| Descriptor set compilation | `descriptors.go:23-63` | `DescriptorFiles` resolves dependencies in rounds |
| Scene and mini-game config parsing | `sceneasset.go:108-161`, `sceneasset.go:168-207` | `ParseSceneAsset` and `SceneAssetRows` |
| Read-only container export | `inspect.go:47-86` | `Inspect` outputs indented JSON |
| Client asset version reading | `meta.go:18-33` | `ClientDataVersion` reads the `version=` line |

### 1.2 Scope of Non-Responsibilities

| Non-responsibility | Basis |
| --- | --- |
| Does not extract files from client asset bundles | Extraction is done by the `unityfs` and `il2cppproto` paths in `cmd/ofextract` (`cmd/ofextract/main.go:105-168`, `cmd/ofextract/main.go:200-223`) |
| Does not write the container to disk | `os.WriteFile` is in `cmd/ofextract/main.go:241-244` |
| Does not hold or query runtime static indexes | Done by `internal/gamedata.Tables` (`internal/gamedata/gamedata.go:597-614`, `internal/gamedata/gamedata.go:676-755`) |
| Does not unpack network protocol frames or encode/decode payloads | Done by `internal/protocol` and `internal/netx` (`internal/protocol/registry.go:70`, `internal/protocol/registry.go:230`) |
| Does not persist player business state | No database or save-file write path is seen in this package's source (`protocoldata/*.go` in full) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `cmd/ofextract` | Calls `Build`, `Inspect`, `ClientDataVersion` | `cmd/ofextract/main.go:65`, `cmd/ofextract/main.go:229`, `cmd/ofextract/main.go:232` |
| `cmd/openfield` | Calls `Load`, then uses `NetDescriptors` and the entire `*Data` to construct the registry and the static indexes respectively | `cmd/openfield/main.go:130-142` |
| `cmd/ofdecode` | Distinguishes container from bare descriptor set by magic number, then takes `NetDescriptors` after `Decode` | `cmd/ofdecode/main.go:48-61` |
| `internal/gamedata` | Consumes `CfgDescriptors`, `TableRows`, `Texts`, `SceneRows`, `MiniGameRows`, and reuses `DescriptorFiles` and `RowToMessage` | `internal/gamedata/gamedata.go:602-612`, `internal/gamedata/gamedata.go:733-745`, `internal/gamedata/gamedata.go:2178-2180`, `internal/gamedata/scenes.go:20-30` |

## 2. Core Data Structures and Persistence

### 2.1 OFPD Container Format

The container layout is listed field by field in write order. All multi-byte integers are little-endian, and variable-length strings are a LEB128 unsigned length prefix followed by raw UTF-8 bytes (`protocoldata.go:20-34`, `protocoldata.go:447-452`).

| Order | Field | Encoding and Length | Write Call | Read Call |
| --- | --- | --- | --- | --- |
| 1 | Magic number `magic` | Fixed 4-byte string `"OFPD"` (`protocoldata.go:39`) | `buf.WriteString(magic)`, `protocoldata.go:250` | `string(payload[:len(magic)]) != magic`, `protocoldata.go:291` |
| 2 | Container version `containerVersion` | `uint16` little-endian, value `1` (`protocoldata.go:44`) | `binary.LittleEndian.PutUint16(fixed[:2], containerVersion)`, `protocoldata.go:252` | `cur.u16()` → `binary.LittleEndian.Uint16(raw)`, `protocoldata.go:295`, `protocoldata.go:484` |
| 3 | Source version `sourceVersion` | Variable-length string: `PutUvarint` length prefix + raw bytes | `writeVarBytes(&buf, []byte(sourceVersion))`, `protocoldata.go:254`, `protocoldata.go:447-452` | `cur.varBytes()` → `binary.Uvarint`, `protocoldata.go:302`, `protocoldata.go:495-505` |
| 4 | Section count `count` | `uint16` little-endian | `binary.LittleEndian.PutUint16(fixed[:2], uint16(len(sections)))`, `protocoldata.go:255` | `cur.u16()`, `protocoldata.go:306` |
| 5.1 | Section name `name` | Variable-length string, encoded as field 3 | `writeVarBytes(&buf, []byte(s.Name))`, `protocoldata.go:271` | `cur.varBytes()`, `protocoldata.go:317` |
| 5.2 | Section type `Type` | `uint8`, a single byte via `buf.WriteByte` | `buf.WriteByte(s.Type)`, `protocoldata.go:272` | `cur.u8()` → `raw[0]`, `protocoldata.go:321`, `protocoldata.go:471-477` |
| 5.3 | Uncompressed length `raw_len` | `uint64` little-endian, value `len(s.Payload)` | `binary.LittleEndian.PutUint64(fixed[:8], uint64(len(s.Payload)))`, `protocoldata.go:273` | `cur.u64()` → `binary.LittleEndian.Uint64(raw)`, `protocoldata.go:325`, `protocoldata.go:487-493` |
| 5.4 | Compressed length `comp_len` | `uint64` little-endian, value `len(comp)` | `binary.LittleEndian.PutUint64(fixed[:8], uint64(len(comp)))`, `protocoldata.go:275` | `cur.u64()`, `protocoldata.go:329` |
| 5.5 | Section payload | `comp_len` bytes, a block compressed with `gzip.BestCompression` | `buf.Write(comp)`, `protocoldata.go:267-277`, `protocoldata.go:416-429` | `cur.take(int(compLen))`, `protocoldata.go:336`, `protocoldata.go:462-469` |

Fields 5.1 through 5.5 repeat according to the `count` of field 4, in the same write order as the 5 `Section` values passed to `Build` (`build.go:78-84`). No `binary.Write` / `binary.Read` calls appear in the source; integers are written with `binary.LittleEndian.PutUint16` / `PutUint64`, read with `binary.LittleEndian.Uint16` / `Uint64`, and length prefixes use `binary.PutUvarint` / `binary.Uvarint` (`protocoldata.go:252-276`, `protocoldata.go:449`, `protocoldata.go:484-496`).

### 2.2 Section Types and the Contents of the 5 Sections

`SectionRaw = 1`, `SectionJSONRows = 2` (`protocoldata.go:59`, `protocoldata.go:64`); `Build` writes the 5 sections in the order shown in the table (`build.go:78-84`).

| Section Name Constant | String | Type | Loaded Content | Read-Side Classification |
| --- | --- | --- | --- | --- |
| `SectionNetDescriptors` | `net_descriptors` | `SectionRaw` | Raw bytes of the protocol `FileDescriptorSet`, for use by `protocol.LoadRegistryBytes` (`protocoldata.go:71-74`) | `d.raw` (`protocoldata.go:347-352`) |
| `SectionCfgDescriptors` | `cfg_descriptors` | `SectionRaw` | Raw bytes of the config table `FileDescriptorSet`, for `LoadSheet` to construct dynamic messages (`protocoldata.go:76-79`) | `d.raw` (`protocoldata.go:347-352`) |
| `SectionTables` | `tables` | `SectionJSONRows` | Config table row sets grouped by `table name.subtable name`, such as `Item.Item` and `Shop.Pool` (`protocoldata.go:81-84`, `build.go:142`) | `d.rows` (`protocoldata.go:354-361`) |
| `SectionTexts` | `texts` | `SectionJSONRows` | Text subtables; the write side contains only `StringItemText` and `StringScene` (`protocoldata.go:86-89`, `build.go:42`) | `d.rows` (`protocoldata.go:354-361`) |
| `SectionSceneAssets` | `scene_assets` | `SectionJSONRows` | Scene and dungeon spawn-point index `SceneConfig`, mini-game index `MiniGame` (`protocoldata.go:91-94`, `build.go:216-219`) | `d.rows` (`protocoldata.go:354-361`) |

`knownRawSection` recognizes only the first two section names, and `knownRowsSection` only the last three (`protocoldata.go:374-383`). `SectionInfo.Raw` is filled for any decompressed `SectionRaw` section and `SectionInfo.Rows` for any parsed `SectionJSONRows` section, regardless of whether the section name is known; only known section names are written into `Data.raw` / `Data.rows` (`protocoldata.go:340-363`).

### 2.3 In-Memory Structures

| Structure | Fields | Line Number | Persistence |
| --- | --- | --- | --- |
| `Data` | `sourceVersion string`, `raw map[string][]byte`, `rows map[string]map[string][]map[string]any`, `sections []SectionInfo`, 4 fields in total | `protocoldata.go:134-139` | Not persisted; assigned only in `Decode` (`protocoldata.go:310-363`) |
| `SectionInfo` | `Name`, `Type`, `RawLen`, `CompLen`, `Raw`, `Rows`, 6 fields in total | `protocoldata.go:116-129` | Not persisted; constructed along with `Decode` |
| `Section` | `Name string`, `Type uint8`, `Payload []byte`, 3 fields in total | `protocoldata.go:234-238` | Write parameter, not persisted |
| `inspectDoc` | `Format`, `ContainerVersion`, `SourceVersion`, `Sections`, 4 fields in total | `inspect.go:35-40` | Not persisted; output only to `io.Writer` |
| `inspectSection` | `Name`, `Type`, `UncompressedBytes`, `CompressedBytes`, `Entries`, `RowCount`, `SHA256`, `Rows`, 8 fields in total | `inspect.go:21-30` | Not persisted |
| `SceneBornPoint` | `PosX`, `PosY`, `PosZ`, `RotX`, `RotY`, `RotZ`, 6 `int32` fields in total | `sceneasset.go:19-22` | Written into the `scene_assets` section as fixed-point integers scaled by 100 (`build.go:200-204`) |
| `SceneConfigEntry` | `ID uint32`, `Borns []SceneBornPoint` | `sceneasset.go:27-30` | Written into the `SceneConfig` row set |
| `MiniGameConfigEntry` | `ID uint32`, `SceneID uint32` | `sceneasset.go:35-38` | Written into the `MiniGame` row set |

The 8 access methods of `Data` are `SourceVersion`, `NetDescriptors`, `CfgDescriptors`, `TableRows`, `Texts`, `SceneRows`, `MiniGameRows`, `Sections`; `SceneRows` and `MiniGameRows` obtain `SceneConfig` and `MiniGame` respectively via `assetRows` (`protocoldata.go:144-229`). These 8 methods return zero values on a `nil` receiver, `TableRows` returns `(nil, false)`, and `Texts` returns an empty map (`protocoldata.go:144-219`).

### 2.4 Persistence

| Fact | Basis |
| --- | --- |
| `tables.gz` is embedded into `payload` at compile time by `//go:embed tables.gz` | `protocoldata.go:101-102` |
| `Load()` directly calls `Decode(payload)` and does not read external files | `protocoldata.go:109-111` |
| The container file is written to the target path by `cmd/ofextract`, defaulting to `./protocoldata/tables.gz` | `cmd/ofextract/main.go:57`, `cmd/ofextract/main.go:241-244` |
| `Data` fields are assigned only in `Decode`; the source provides no method to write back to the container | `protocoldata.go:310-363`, `protocoldata.go:144-229` |
| The generated intermediate directory is removed before `run` returns | `cmd/ofextract/main.go:87-99` |

## 3. Protocol and Entry Point List

### 3.1 Protocol Entry Points

This module does not handle MsgIDs, and no protocol send/receive functions are seen in the source. It is a container read/write and conversion utility called by other modules; the callers are as follows.

| Caller | Entry Point Called | Purpose | Location |
| --- | --- | --- | --- |
| `loadStaticData` in `cmd/openfield` | `protocoldata.Load()` | Obtain the bundled data, then pass it to `protocol.LoadRegistryBytes` and `gamedata.LoadProtocolData` | `cmd/openfield/main.go:130-142` |
| The `-inspect` branch of `cmd/ofextract` | `protocoldata.Inspect` | Read-only export of the container as JSON | `cmd/ofextract/main.go:64-69` |
| `writeContainer` in `cmd/ofextract` | `protocoldata.Build`, `protocoldata.ClientDataVersion` | Generate and write the container, recording the source version | `cmd/ofextract/main.go:228-244` |
| `loadRegistry` in `cmd/ofdecode` | `protocoldata.Decode`, `Data.NetDescriptors` | The container as a descriptor source | `cmd/ofdecode/main.go:48-61` |
| `LoadProtocolData` / `LoadSheet` in `internal/gamedata` | `Data.CfgDescriptors`, `DescriptorFiles`, `Data.TableRows`, `RowToMessage` | Construct and warm up static indexes | `internal/gamedata/gamedata.go:602-612`, `internal/gamedata/gamedata.go:733-745` |
| `protocolDataTextMap` / `loadSceneConfigs` in `internal/gamedata` | `Data.Texts`, `Data.SceneRows`, `Data.MiniGameRows` | Text names and scene indexes | `internal/gamedata/gamedata.go:2180`, `internal/gamedata/scenes.go:45-51` |
| `world_dungeon.go` in `internal/game` | `protocoldata.Load()` | Obtain the bundled data at runtime | `internal/game/world_dungeon.go:234` |

### 3.2 Public Function List

| Function | Location | Responsibility |
| --- | --- | --- |
| `Encode` | `protocoldata.go:245` | Serializes in the OFPD layout and gzip-compresses each section; reports an error when the section count exceeds `0xFFFF` (`protocoldata.go:246-248`) |
| `Decode` | `protocoldata.go:287` | Parses the container, skips unknown section names and unknown section types, and reports an error when the `tables` section is missing (`protocoldata.go:365-367`) |
| `Load` | `protocoldata.go:109` | Decodes the compile-time embedded `payload` |
| `Data.SourceVersion` | `protocoldata.go:144` | Returns the source version string |
| `Data.NetDescriptors` / `Data.CfgDescriptors` | `protocoldata.go:154` / `protocoldata.go:164` | Returns the raw bytes of the two descriptor sets |
| `Data.TableRows` | `protocoldata.go:176` | Returns the row set by `table name.subtable name`; returns `false` when absent |
| `Data.Texts` | `protocoldata.go:190` | Returns all subtables of the text section |
| `Data.SceneRows` / `Data.MiniGameRows` | `protocoldata.go:203` / `protocoldata.go:210` | Returns the scene and mini-game row sets |
| `Data.Sections` | `protocoldata.go:224` | Returns section descriptions in container order |
| `Build` | `build.go:51` | Generates container bytes from an extracted client directory and self-checks them |
| `MessageToRow` / `RowToMessage` | `rowjson.go:25` / `rowjson.go:84` | Bidirectional conversion between dynamic messages and JSON row objects |
| `DescriptorFiles` | `descriptors.go:23` | Compiles a `FileDescriptorSet` into `*protoregistry.Files` |
| `ParseSceneAsset` | `sceneasset.go:108` | Parses `ScenesConfigAsset.json` |
| `SceneAssetRows` | `sceneasset.go:168` | Converts scene and mini-game indexes into row sets in ascending ID order |
| `Inspect` | `inspect.go:47` | Exports the container as readable JSON |
| `ClientDataVersion` | `meta.go:18` | Reads the `version=` line from `extract_meta.txt` |

## 4. Config Table Dependencies

### 4.1 Client Files Read at Build Time

| File | Read Location | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `pb/net_full_descriptor_set.bytes` | `readRequired`, `build.go:52-55` | Written into the `net_descriptors` section | Returns an error with a `Hint`; does not return a container |
| `pb/cfg_descriptor_set.bytes` | `readRequired`, `build.go:56-59` | Written into the `cfg_descriptors` section and passed to `DescriptorFiles` (`build.go:60-63`) | Returns an error with a `Hint` |
| `tables/<Excel>.bytes` | `os.ReadFile`, `build.go:106-113` | `buildTables` decodes them into row sets according to the `protocolTables` list | `os.ErrNotExist` is recorded in `missing`, and an aggregated error is returned after the loop (`build.go:145-147`) |
| `tables/String_Simplified.bytes` | `os.ReadFile`, `build.go:167-171` | `buildTexts` extracts `StringItemText` and `StringScene` | Returns an error with a `Hint` |
| `config/ScenesConfigAsset.json` | `os.ReadFile`, `build.go:206-210` | `buildSceneAssets` generates scene and mini-game row sets | Returns an error with a `Hint` |
| `extract_meta.txt` | `os.ReadFile`, `meta.go:22-25` | Provides the container's `sourceVersion` | Returns an empty string; `cmd/ofextract/main.go:229-231` records a warning |

`protocolTables` lists 61 table names (`build.go:28-37`), with `AchieveQuest` added for achievement reward lookups, and `textSheets` lists 2 subtable names (`build.go:42`). To be confirmed: the comment at `build.go:23-27` mentions "eleven tables loaded by variable name for unlock lists and life professions", but the comment does not enumerate these 11 table names.

### 4.2 Container Sections Consumed at Runtime

| Section Name | Key | Consumer | Behavior When Missing |
| --- | --- | --- | --- |
| `net_descriptors` | The descriptor set itself | `cmd/openfield/main.go:135-138`, `cmd/ofdecode/main.go:58` | When the startup path gets empty bytes, `LoadRegistryBytes` returns `PacketHead message descriptor not found in the descriptor set` (`internal/protocol/registry.go:160-162`), followed by `log.Fatalf`; the decode tool returns an error |
| `cfg_descriptors` | The descriptor set itself | `gamedata.LoadProtocolData` → `loadDescriptorFiles` (`internal/gamedata/gamedata.go:602-609`) | Returns `bundled data has no cfg_descriptors section` |
| `tables` | `table name.subtable name` | `Tables.LoadSheet` → `loadProtocolDataSheet` (`internal/gamedata/gamedata.go:733`) | Returns `os.ErrNotExist`; degrades silently during the on-demand query phase |
| `texts` | `StringItemText`, `StringScene` | `protocolDataTextMap` → `Data.Texts` (`internal/gamedata/gamedata.go:2180`) | `Data.Texts` returns an empty map (`protocoldata.go:190-198`) |
| `scene_assets` | `SceneConfig`, `MiniGame` | `loadSceneConfigs` → `protocolDataSceneAsset` (`internal/gamedata/scenes.go:45-72`) | Leaves existing indexes unchanged (`internal/gamedata/scenes.go:40-44`) |

## 5. Key Call Chains and State Machine

### 5.1 Build Chain: Client `.bytes` to `tables.gz`

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `main` parses `-client` / `-protocoldata` / `-inspect`; non-inspect mode enters `run` | `cmd/ofextract/main.go:55-81` |
| 2 | `extractAssets` uses `unityfs.FindLatestManifest` and `ParseYooManifest` to filter asset bundles for `targetSpecs`; `ExtractTextAssets` writes to the `pb` / `config` / `tables` subdirectories of a temporary directory | `cmd/ofextract/main.go:105-168`, `cmd/ofextract/main.go:34-53` |
| 3 | `extractNetworkDescriptors` extracts the network descriptor set from `GameAssembly.dll` and `global-metadata.dat`, then writes `pb/net_full_descriptor_set.bytes` after `proto.Marshal` | `cmd/ofextract/main.go:200-223` |
| 4 | `extractAssets` writes `extract_meta.txt` with four lines: `package=` / `version=` / `manifest=` / `extracted_assets=` | `cmd/ofextract/main.go:161-165` |
| 5 | `writeContainer` calls `protocoldata.Build(rawDir)` | `cmd/ofextract/main.go:228-235` |
| 6 | `Build` reads the two descriptor byte slices and calls `DescriptorFiles(cfgRaw)` to compile config table descriptors | `build.go:52-63` |
| 7 | `buildTables` reads `tables/<Excel>.bytes` table by table, calls `proto.Unmarshal` with the `protocol.All<Excel>Datas` descriptor, iterates each subtable's `datas` list, keys by `Excel.subtable name` after `MessageToRow`, and finally calls `json.Marshal` | `build.go:102-153` |
| 8 | `buildTexts` reads `String_Simplified.bytes`, takes the two `textSheets` subtables via `protocol.AllStringDatas`, and likewise goes through `MessageToRow` and `json.Marshal` | `build.go:158-198` |
| 9 | `buildSceneAssets` reads `config/ScenesConfigAsset.json`, then `ParseSceneAsset` → `SceneAssetRows`, keyed by `SceneConfig` and `MiniGame` | `build.go:205-224` |
| 10 | `Encode(ClientDataVersion(clientDataDir), []Section{...})` writes the container in the 5-section order, then self-checks with `Decode(container)`, and finally calls `os.WriteFile` | `build.go:78-94`, `cmd/ofextract/main.go:241-244` |

```mermaid
graph TD
    ofextract_cli[cmd/ofextract main] --> run[run temp directory]
    run --> extract_assets[extractAssets writes pb config tables]
    run --> extract_net_desc[extractNetworkDescriptors writes net_full_descriptor_set.bytes]
    extract_assets --> write_meta[extract_meta.txt records version]
    extract_assets --> build_container[Build]
    extract_net_desc --> build_container
    write_meta --> build_container
    build_container --> build_tables[buildTables reads tables dir Excel.bytes]
    build_container --> build_texts[buildTexts reads String_Simplified.bytes]
    build_container --> build_scene[buildSceneAssets reads ScenesConfigAsset.json]
    build_tables --> encode_container[Encode five-section OFPD]
    build_texts --> encode_container
    build_scene --> encode_container
    encode_container --> verify_decode[Decode self-check]
    verify_decode --> write_file[os.WriteFile tables.gz]
```

### 5.2 Runtime Reading Chain: `.gz` to In-Memory Indexes

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `//go:embed tables.gz` embeds the container bytes into `payload` | `protocoldata.go:101-102` |
| 2 | `loadStaticData` calls `Load()` → `Decode(payload)` | `cmd/openfield/main.go:130`, `protocoldata.go:109-111` |
| 3 | `Decode` validates the magic number and version, reads the source version and section count, reads `name/type/raw_len/comp_len` per section, rejects oversized sections via `rawLen > maxSectionBytes`, and takes the compressed block with `take(compLen)` | `protocoldata.go:287-336`, `protocoldata.go:49` |
| 4 | `decompress` uses `gzip.NewReader` and `io.LimitReader(zr, int64(rawLen)+1)`, and checks that the decompressed byte count equals `rawLen` | `protocoldata.go:431-445` |
| 5 | Writes into `Data.raw` / `Data.rows` by section type and name and appends `SectionInfo`; at the end, requires the `tables` section to exist | `protocoldata.go:340-367` |
| 6 | `protocol.LoadRegistryBytes(data.NetDescriptors())` constructs the network protocol registry | `cmd/openfield/main.go:135-138`, `internal/protocol/registry.go:70` |
| 7 | `gamedata.LoadProtocolData` takes `CfgDescriptors` → `loadDescriptorFiles` → `DescriptorFiles`, sets `t.files` / `t.protocolData`, and calls `warmWithWarnings` → `warm` | `internal/gamedata/gamedata.go:597-614`, `internal/gamedata/gamedata.go:619-660` |
| 8 | `warm` executes 28 `loadXxx` / `buildXxx` calls in a fixed order, including `loadSceneConfigs` and `loadLocalizedNames` | `internal/gamedata/gamedata.go:631-660` |
| 9 | `LoadSheet` → `loadProtocolDataSheet`: checks `sheetCache`, gets rows via `TableRows(cacheKey)`, gets the descriptor via `sheetSchema`, restores the dynamic message via `RowToMessage`, and writes to the cache indexed by `ID` | `internal/gamedata/gamedata.go:676-755` |
| 10 | `protocolDataSceneAsset` restores indexes from `SceneRows` / `MiniGameRows`; `applySceneAsset` writes to `Tables.SceneConfigs` / `Tables.MiniGames` | `internal/gamedata/scenes.go:45-90` |

```mermaid
sequenceDiagram
    participant C as cmd/openfield
    participant P as protocoldata
    participant R as protocol.Registry
    participant G as gamedata.Tables
    C->>P: Load
    P->>P: Decode payload decompress and classify section by section
    P-->>C: Data
    C->>R: LoadRegistryBytes NetDescriptors
    C->>G: LoadProtocolData CfgDescriptors
    G->>P: DescriptorFiles
    G->>G: warmWithWarnings and warm
    G->>P: TableRows and RowToMessage
    G-->>C: Tables in-memory indexes
```

### 5.3 Read-Only Export and Decode Tool Entry Points

| Chain | Steps | Source Location |
| --- | --- | --- |
| `ofextract -inspect` | `Inspect(path, out)` → `os.ReadFile` → `Decode` → assemble `inspectDoc`, write `SHA256` for raw byte sections, write `Rows` / `Entries` / `RowCount` for row-set sections → output via `json.Encoder.SetIndent("", "  ")` | `inspect.go:47-86`, `cmd/ofextract/main.go:64-69` |
| `ofdecode -desc` | `loadRegistry` checks whether the first 4 bytes are `OFPD`; if so, it takes `NetDescriptors` after `Decode` and passes them to `protocol.LoadRegistryBytes`, otherwise it goes through `protocol.LoadRegistry(path)` | `cmd/ofdecode/main.go:48-61` |
| `ofdecode -list-opcodes` | After calling `SortedOpcodes()` on the registry, prints by `MsgID` / `Name` / `FullName` | `cmd/ofdecode/main.go:78-85` |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Status of This Package

| Fact | Basis |
| --- | --- |
| No `go` statements, `sync` or `sync/atomic` imports are seen in this package's source; encoding, decoding and conversion are synchronous calls | `protocoldata/*.go` in full |
| The 4 fields of `Data` are assigned only in `Decode`; access methods only read maps and slices | `protocoldata.go:310-363`, `protocoldata.go:144-229` |
| `Encode` produces identical bytes for identical input, making it possible to compare two generations in version control | `protocoldata.go:240-244`, `protocoldata_test.go:77-90` |
| `cursor`'s `take` / `u8` / `u16` / `u64` / `varBytes` return `io.ErrUnexpectedEOF` on out-of-bounds access, without triggering `panic` | `protocoldata.go:454-505` |

### 6.2 Locks on the Consumer Side

| Lock Object | Protected Content | Order and Conditions | Location |
| --- | --- | --- | --- |
| `gamedata.Tables.mu` | `sheetCache` and subtable decoding | First `RLock` to check the cache; on a miss, `Lock`, then decode and write to the cache after a second check under the write lock | `internal/gamedata/gamedata.go:716-754` |
| `gamedata.Tables.loading` | Startup warm-up flag | `warmWithWarnings` sets it to `true`, and `defer` sets it to `false`; loading warnings are recorded only during the warm-up phase | `internal/gamedata/gamedata.go:619-626` |

The use of these two locks is not seen in this package's source; the locks reside in the consumer, `internal/gamedata`.

### 6.3 Invariants

| Invariant | Implementation |
| --- | --- |
| Section count does not exceed `0xFFFF` | `Encode` checks `len(sections) > 0xFFFF` before writing the magic number (`protocoldata.go:246-248`) |
| Section name is non-empty and type is non-zero | `Encode` returns an error for an empty name and `Type == 0` (`protocoldata.go:257-266`) |
| Decompressed bytes of a single section do not exceed `512 << 20` | `Decode` compares `rawLen` with `maxSectionBytes` before `take` (`protocoldata.go:49`, `protocoldata.go:333-335`) |
| Decompressed length matches the declared length | The `LimitReader` upper bound is `rawLen+1`, followed by a comparison `uint64(len(plain)) != rawLen` (`protocoldata.go:437-443`) |
| Container must contain the `tables` section | `Decode` checks `d.rows[SectionTables]` at the end (`protocoldata.go:365-367`) |
| Unknown section names and unknown section types do not enter indexes | `knownRawSection` / `knownRowsSection` filter so that only `SectionInfo` is written; unmatched types in the `switch` are not decompressed (`protocoldata.go:341-363`, `protocoldata.go:374-383`) |
| Row-set values must be arrays of objects | `parseRowSections` returns an error for values that are not `[]any` and rows that are not `map[string]any` (`protocoldata.go:390-414`) |
| Unknown fields in JSON rows are not written into messages | `fillMessage` looks up via `fields.ByName` and calls `continue` when not found (`rowjson.go:92-103`) |
| Integer conversion does not silently truncate fractional parts | `toInt64` / `toUint64` return an error for `json.Number` values with a fractional part (`rowjson.go:313-392`) |
| When scenes and dungeons share an index, scenes take precedence and zero IDs are skipped | `ParseSceneAsset` writes `Scenes` first, then for `Dungeons` skips entries whose `scenes[id]` already exists; both sections skip entries with ID 0 (`sceneasset.go:113-152`) |
| Scene and mini-game rows are output in ascending ID order | `SceneAssetRows` applies `sort.Slice` to both `sceneIDs` and `miniIDs` (`sceneasset.go:168-206`) |
| Generated result matches the read-side format | `Build` calls `Decode` once more on the freshly generated bytes before returning (`build.go:88-93`) |

## 7. Related Tests and Acceptance Commands

The test file is `protocoldata/protocoldata_test.go` (197 lines), with package name `protocoldata_test`, covering container read/write, corruption rejection, completeness of bundled data sections, and index construction.

### 7.1 Test Functions

| Test Function | Line Number | Verification Content |
| --- | --- | --- |
| `TestContainerRoundTrip` | 20-91 | Round-trip read/write, skipping unknown section names and types, preservation of unknown row fields, `SourceVersion` and `TableRows`, `Sections` length of 6, identical bytes from repeated `Encode` |
| `TestDecodeRejectsCorruption` | 96-139 | Empty payload, bad magic number, truncated payload, version changed to 2, and missing `tables` section all return errors |
| `TestBundledDataContainsRequiredSections` | 144-174 | The bundled `tables.gz` has non-empty `NetDescriptors`, `CfgDescriptors`, source version, `Item.Item` rows, two text subtables, and scene and mini-game rows |
| `TestLoadProtocolDataBuildsIndexes` | 179-197 | Bundled data can construct `Tables`, including item 10, non-empty scene/quest/achievement, and main-city spawn point 9999 |

4 top-level test functions in total

### 7.2 Package Test Commands

| Command | Purpose |
| --- | --- |
| `go test ./protocoldata/ -run TestContainerRoundTrip -count=1` | Verifies container read/write and deterministic output |
| `go test ./protocoldata/ -run TestDecodeRejectsCorruption -count=1` | Verifies rejection of corruption and missing sections |
| `go test ./protocoldata/ -run TestBundledDataContainsRequiredSections -count=1` | Verifies completeness of bundled container sections |
| `go test ./protocoldata/ -run TestLoadProtocolDataBuildsIndexes -count=1` | Verifies runtime index construction |
| `go test ./protocoldata/ -count=1` | Runs all tests in this package |
| `go test ./protocoldata/ -race -count=1` | Runs all tests in this package under race detection |

### 7.3 `cmd/ofextract` Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go run ./cmd/ofextract -inspect "./protocoldata/tables.gz"` | Read-only export of the container as indented JSON, without writing files (`cmd/ofextract/main.go:64-69`) |
| `go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"` | Regenerates the container from a local client (`cmd/ofextract/main.go:55-81`, `cmd/ofextract/main.go:228-246`) |

Saving two `-inspect` outputs and diffing them allows comparison of section sizes, `SHA256` and row data changes (`protocoldata/README_en-US.md:21-27`).

### 7.4 `cmd/ofdecode` Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go run ./cmd/ofdecode -desc "./protocoldata/tables.gz" -list-opcodes` | Lists all opcodes from the container's `net_descriptors` section, without needing `-pcap` (`cmd/ofdecode/main.go:64-85`) |
| `go run ./cmd/ofdecode -desc "./protocoldata/tables.gz" -pcap "example.pcapng" -port 11001 -out "example.jsonl"` | Reads the `.pcapng` file using the container descriptors and writes JSONL (`cmd/ofdecode/main.go:87-153`) |
| `go run ./cmd/ofdecode -desc "./protocoldata/tables.gz" -pcap "example.pcapng" -redact` | Redacts token, password, secret and `fg_info` fields when decoding (`cmd/ofdecode/main.go:235-265`) |

The default value of `-desc` is `./protocoldata/tables.gz`, and the default value of `-port` is `11001` (`cmd/ofdecode/main.go:64`, `cmd/ofdecode/main.go:67`).
