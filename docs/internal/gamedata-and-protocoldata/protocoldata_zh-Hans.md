# 协议数据容器

> 覆盖源码：`protocoldata/protocoldata.go`、`protocoldata/build.go`、`protocoldata/rowjson.go`、`protocoldata/sceneasset.go`、`protocoldata/descriptors.go`、`protocoldata/inspect.go`、`protocoldata/meta.go`
> 核对基线：`61f2604`
> 最后核对：2026-12-03

## 1. 模块定位与职责边界

本模块定义仓库内置协议数据的 OFPD 容器格式与只读访问接口，数据由 `cmd/ofextract` 从本地客户端解析后写出并随仓库分发（`protocoldata.go:1-5`、`build.go:1-5`）。运行期只解码这份预解析数据（`protocoldata.go:104-111`、`cmd/openfield/main.go:124-144`）。

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| OFPD 容器定义与编解码 | `protocoldata.go:20-95`、`protocoldata.go:245-369` | 常量、段名、`Encode` 与 `Decode` |
| 编译期嵌入与只读访问 | `protocoldata.go:101-102`、`protocoldata.go:109-111`、`protocoldata.go:144-229` | `//go:embed tables.gz`；`Load` 调 `Decode(payload)`；`Data` 提供 8 个访问方法 |
| 从已提取目录生成容器 | `build.go:51-95` | 读描述符、构建三类行集段、编码后自检 |
| 配置表行与 JSON 行对象双向转换 | `rowjson.go:25-32`、`rowjson.go:84-90` | `MessageToRow` 与 `RowToMessage` |
| 描述符集编译 | `descriptors.go:23-63` | `DescriptorFiles` 分轮解析依赖 |
| 场景与小游戏配置解析 | `sceneasset.go:108-161`、`sceneasset.go:168-207` | `ParseSceneAsset` 与 `SceneAssetRows` |
| 容器只读导出 | `inspect.go:47-86` | `Inspect` 输出缩进 JSON |
| 客户端资源版本读取 | `meta.go:18-33` | `ClientDataVersion` 读取 `version=` 行 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责从客户端资源包提取文件 | 提取由 `cmd/ofextract` 的 `unityfs` 与 `il2cppproto` 路径完成（`cmd/ofextract/main.go:105-168`、`cmd/ofextract/main.go:200-223`） |
| 不负责把容器写入磁盘 | `os.WriteFile` 位于 `cmd/ofextract/main.go:241-244` |
| 不负责运行期静态索引的持有与查询 | 由 `internal/gamedata.Tables` 完成（`internal/gamedata/gamedata.go:597-614`、`internal/gamedata/gamedata.go:676-755`） |
| 不负责网络协议帧的拆包与载荷编解码 | 由 `internal/protocol` 与 `internal/netx` 完成（`internal/protocol/registry.go:70`、`internal/protocol/registry.go:230`） |
| 不负责玩家业务状态持久化 | 本包源码中未见数据库或存档写入路径（`protocoldata/*.go` 全文） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `cmd/ofextract` | 调用 `Build`、`Inspect`、`ClientDataVersion` | `cmd/ofextract/main.go:65`、`cmd/ofextract/main.go:229`、`cmd/ofextract/main.go:232` |
| `cmd/openfield` | 调用 `Load`，再用 `NetDescriptors` 与整个 `*Data` 分别构造注册表和静态索引 | `cmd/openfield/main.go:130-142` |
| `cmd/ofdecode` | 按魔数区分容器与裸描述符集，`Decode` 后取 `NetDescriptors` | `cmd/ofdecode/main.go:48-61` |
| `internal/gamedata` | 消费 `CfgDescriptors`、`TableRows`、`Texts`、`SceneRows`、`MiniGameRows`，复用 `DescriptorFiles` 与 `RowToMessage` | `internal/gamedata/gamedata.go:602-612`、`internal/gamedata/gamedata.go:733-745`、`internal/gamedata/gamedata.go:2178-2180`、`internal/gamedata/scenes.go:20-30` |

## 2. 核心数据结构与持久化

### 2.1 OFPD 容器格式

容器布局按写入顺序逐字段列出，所有多字节整数为小端序，变长字符串为 LEB128 无符号长度前缀加原始 UTF-8 字节（`protocoldata.go:20-34`、`protocoldata.go:447-452`）。

| 顺序 | 字段 | 编码与长度 | 写入调用 | 读取调用 |
| --- | --- | --- | --- | --- |
| 1 | 魔数 `magic` | 固定 4 字节字符串 `"OFPD"`（`protocoldata.go:39`） | `buf.WriteString(magic)`，`protocoldata.go:250` | `string(payload[:len(magic)]) != magic`，`protocoldata.go:291` |
| 2 | 容器版本 `containerVersion` | `uint16` 小端，值为 `1`（`protocoldata.go:44`） | `binary.LittleEndian.PutUint16(fixed[:2], containerVersion)`，`protocoldata.go:252` | `cur.u16()` → `binary.LittleEndian.Uint16(raw)`，`protocoldata.go:295`、`protocoldata.go:484` |
| 3 | 来源版本 `sourceVersion` | 变长字符串：`PutUvarint` 长度前缀 + 原始字节 | `writeVarBytes(&buf, []byte(sourceVersion))`，`protocoldata.go:254`、`protocoldata.go:447-452` | `cur.varBytes()` → `binary.Uvarint`，`protocoldata.go:302`、`protocoldata.go:495-505` |
| 4 | 段数量 `count` | `uint16` 小端 | `binary.LittleEndian.PutUint16(fixed[:2], uint16(len(sections)))`，`protocoldata.go:255` | `cur.u16()`，`protocoldata.go:306` |
| 5.1 | 段名 `name` | 变长字符串，同字段 3 的编码 | `writeVarBytes(&buf, []byte(s.Name))`，`protocoldata.go:271` | `cur.varBytes()`，`protocoldata.go:317` |
| 5.2 | 段类型 `Type` | `uint8`，`buf.WriteByte` 单字节 | `buf.WriteByte(s.Type)`，`protocoldata.go:272` | `cur.u8()` → `raw[0]`，`protocoldata.go:321`、`protocoldata.go:471-477` |
| 5.3 | 未压缩长度 `raw_len` | `uint64` 小端，值为 `len(s.Payload)` | `binary.LittleEndian.PutUint64(fixed[:8], uint64(len(s.Payload)))`，`protocoldata.go:273` | `cur.u64()` → `binary.LittleEndian.Uint64(raw)`，`protocoldata.go:325`、`protocoldata.go:487-493` |
| 5.4 | 压缩长度 `comp_len` | `uint64` 小端，值为 `len(comp)` | `binary.LittleEndian.PutUint64(fixed[:8], uint64(len(comp)))`，`protocoldata.go:275` | `cur.u64()`，`protocoldata.go:329` |
| 5.5 | 段载荷 | `comp_len` 字节，`gzip.BestCompression` 压缩块 | `buf.Write(comp)`，`protocoldata.go:267-277`、`protocoldata.go:416-429` | `cur.take(int(compLen))`，`protocoldata.go:336`、`protocoldata.go:462-469` |

字段 5.1 至 5.5 按字段 4 的 `count` 重复，写入顺序与 `Build` 传入的 5 个 `Section` 一致（`build.go:78-84`）。源码未出现 `binary.Write` / `binary.Read` 调用，整数写入使用 `binary.LittleEndian.PutUint16` / `PutUint64`，读取使用 `binary.LittleEndian.Uint16` / `Uint64`，长度前缀使用 `binary.PutUvarint` / `binary.Uvarint`（`protocoldata.go:252-276`、`protocoldata.go:449`、`protocoldata.go:484-496`）。

### 2.2 段类型与 5 个段的内容

`SectionRaw = 1`、`SectionJSONRows = 2`（`protocoldata.go:59`、`protocoldata.go:64`）；`Build` 按表中顺序写入 5 个段（`build.go:78-84`）。

| 段名常量 | 字符串 | 类型 | 装载内容 | 读取端归类 |
| --- | --- | --- | --- | --- |
| `SectionNetDescriptors` | `net_descriptors` | `SectionRaw` | 协议 `FileDescriptorSet` 原始字节，供 `protocol.LoadRegistryBytes` 使用（`protocoldata.go:71-74`） | `d.raw`（`protocoldata.go:347-352`） |
| `SectionCfgDescriptors` | `cfg_descriptors` | `SectionRaw` | 配置表 `FileDescriptorSet` 原始字节，供 `LoadSheet` 构造动态消息（`protocoldata.go:76-79`） | `d.raw`（`protocoldata.go:347-352`） |
| `SectionTables` | `tables` | `SectionJSONRows` | 按 `表名.子表名` 分组的配置表行集，如 `Item.Item`、`Shop.Pool`（`protocoldata.go:81-84`、`build.go:142`） | `d.rows`（`protocoldata.go:354-361`） |
| `SectionTexts` | `texts` | `SectionJSONRows` | 文本子表，写入端只含 `StringItemText` 与 `StringScene`（`protocoldata.go:86-89`、`build.go:42`） | `d.rows`（`protocoldata.go:354-361`） |
| `SectionSceneAssets` | `scene_assets` | `SectionJSONRows` | 场景与副本出生点索引 `SceneConfig`、小游戏索引 `MiniGame`（`protocoldata.go:91-94`、`build.go:216-219`） | `d.rows`（`protocoldata.go:354-361`） |

`knownRawSection` 只认前两个段名，`knownRowsSection` 只认后三个段名（`protocoldata.go:374-383`）。`SectionInfo.Raw` 对任意已解压的 `SectionRaw` 段填充，`SectionInfo.Rows` 对任意已解析的 `SectionJSONRows` 段填充，与段名是否已知无关；只有已知段名才写入 `Data.raw` / `Data.rows`（`protocoldata.go:340-363`）。

### 2.3 内存结构

| 结构 | 字段 | 行号 | 持久化 |
| --- | --- | --- | --- |
| `Data` | `sourceVersion string`、`raw map[string][]byte`、`rows map[string]map[string][]map[string]any`、`sections []SectionInfo`，共 4 个字段 | `protocoldata.go:134-139` | 不落库，只在 `Decode` 中赋值（`protocoldata.go:310-363`） |
| `SectionInfo` | `Name`、`Type`、`RawLen`、`CompLen`、`Raw`、`Rows`，共 6 个字段 | `protocoldata.go:116-129` | 不持久化，随 `Decode` 构造 |
| `Section` | `Name string`、`Type uint8`、`Payload []byte`，共 3 个字段 | `protocoldata.go:234-238` | 写入参数，不持久化 |
| `inspectDoc` | `Format`、`ContainerVersion`、`SourceVersion`、`Sections`，共 4 个字段 | `inspect.go:35-40` | 不持久化，只输出到 `io.Writer` |
| `inspectSection` | `Name`、`Type`、`UncompressedBytes`、`CompressedBytes`、`Entries`、`RowCount`、`SHA256`、`Rows`，共 8 个字段 | `inspect.go:21-30` | 不持久化 |
| `SceneBornPoint` | `PosX`、`PosY`、`PosZ`、`RotX`、`RotY`、`RotZ`，共 6 个 `int32` 字段 | `sceneasset.go:19-22` | 按 100 倍定点整数写入 `scene_assets` 段（`build.go:200-204`） |
| `SceneConfigEntry` | `ID uint32`、`Borns []SceneBornPoint` | `sceneasset.go:27-30` | 写入 `SceneConfig` 行集 |
| `MiniGameConfigEntry` | `ID uint32`、`SceneID uint32` | `sceneasset.go:35-38` | 写入 `MiniGame` 行集 |

`Data` 的 8 个访问方法为 `SourceVersion`、`NetDescriptors`、`CfgDescriptors`、`TableRows`、`Texts`、`SceneRows`、`MiniGameRows`、`Sections`；`SceneRows` 与 `MiniGameRows` 经 `assetRows` 分别取 `SceneConfig` 与 `MiniGame`（`protocoldata.go:144-229`）。这 8 个方法在 `nil` 接收者上返回零值，`TableRows` 返回 `(nil, false)`，`Texts` 返回空 map（`protocoldata.go:144-219`）。

### 2.4 持久化

| 事实 | 依据 |
| --- | --- |
| `tables.gz` 由 `//go:embed tables.gz` 在编译期嵌入 `payload` | `protocoldata.go:101-102` |
| `Load()` 直接调用 `Decode(payload)`，不读外部文件 | `protocoldata.go:109-111` |
| 容器文件由 `cmd/ofextract` 写入目标路径，默认 `./protocoldata/tables.gz` | `cmd/ofextract/main.go:57`、`cmd/ofextract/main.go:241-244` |
| `Data` 的字段只在 `Decode` 中赋值，源码未提供写回容器的方法 | `protocoldata.go:310-363`、`protocoldata.go:144-229` |
| 生成的中间目录在 `run` 返回前删除 | `cmd/ofextract/main.go:87-99` |

## 3. 协议与入口清单

### 3.1 协议入口

本模块不处理 MsgID，源码中未见协议收发函数。它是被其他模块调用的容器读写与转换工具，调用方如下。

| 调用方 | 调用的入口 | 用途 | 位置 |
| --- | --- | --- | --- |
| `cmd/openfield` 的 `loadStaticData` | `protocoldata.Load()` | 取内置数据，再交给 `protocol.LoadRegistryBytes` 与 `gamedata.LoadProtocolData` | `cmd/openfield/main.go:130-142` |
| `cmd/ofextract` 的 `-inspect` 分支 | `protocoldata.Inspect` | 只读导出容器为 JSON | `cmd/ofextract/main.go:64-69` |
| `cmd/ofextract` 的 `writeContainer` | `protocoldata.Build`、`protocoldata.ClientDataVersion` | 生成并写出容器，记录来源版本 | `cmd/ofextract/main.go:228-244` |
| `cmd/ofdecode` 的 `loadRegistry` | `protocoldata.Decode`、`Data.NetDescriptors` | 容器作为描述符来源 | `cmd/ofdecode/main.go:48-61` |
| `internal/gamedata` 的 `LoadProtocolData` / `LoadSheet` | `Data.CfgDescriptors`、`DescriptorFiles`、`Data.TableRows`、`RowToMessage` | 构造并预热静态索引 | `internal/gamedata/gamedata.go:602-612`、`internal/gamedata/gamedata.go:733-745` |
| `internal/gamedata` 的 `protocolDataTextMap` / `loadSceneConfigs` | `Data.Texts`、`Data.SceneRows`、`Data.MiniGameRows` | 文本名与场景索引 | `internal/gamedata/gamedata.go:2180`、`internal/gamedata/scenes.go:45-51` |
| `internal/game` 的 `world_dungeon.go` | `protocoldata.Load()` | 运行期取内置数据 | `internal/game/world_dungeon.go:234` |

### 3.2 公开函数清单

| 函数 | 位置 | 职责 |
| --- | --- | --- |
| `Encode` | `protocoldata.go:245` | 按 OFPD 布局序列化并逐段 gzip 压缩，段数超过 `0xFFFF` 时报错（`protocoldata.go:246-248`） |
| `Decode` | `protocoldata.go:287` | 解析容器，跳过未知段名与未知段类型，缺 `tables` 段时报错（`protocoldata.go:365-367`） |
| `Load` | `protocoldata.go:109` | 解码编译期嵌入的 `payload` |
| `Data.SourceVersion` | `protocoldata.go:144` | 返回来源版本字符串 |
| `Data.NetDescriptors` / `Data.CfgDescriptors` | `protocoldata.go:154` / `protocoldata.go:164` | 返回两类描述符原始字节 |
| `Data.TableRows` | `protocoldata.go:176` | 按 `表名.子表名` 返回行集，不存在返回 `false` |
| `Data.Texts` | `protocoldata.go:190` | 返回文本段全部子表 |
| `Data.SceneRows` / `Data.MiniGameRows` | `protocoldata.go:203` / `protocoldata.go:210` | 返回场景与小游戏行集 |
| `Data.Sections` | `protocoldata.go:224` | 按容器顺序返回段描述 |
| `Build` | `build.go:51` | 从已提取客户端目录生成容器字节并自检 |
| `MessageToRow` / `RowToMessage` | `rowjson.go:25` / `rowjson.go:84` | 动态消息与 JSON 行对象双向转换 |
| `DescriptorFiles` | `descriptors.go:23` | 把 `FileDescriptorSet` 编译为 `*protoregistry.Files` |
| `ParseSceneAsset` | `sceneasset.go:108` | 解析 `ScenesConfigAsset.json` |
| `SceneAssetRows` | `sceneasset.go:168` | 把场景与小游戏索引转成按 ID 升序的行集 |
| `Inspect` | `inspect.go:47` | 导出容器为可读 JSON |
| `ClientDataVersion` | `meta.go:18` | 从 `extract_meta.txt` 读取 `version=` 行 |

## 4. 配置表依赖

### 4.1 构建期读取的客户端文件

| 文件 | 读取位置 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `pb/net_full_descriptor_set.bytes` | `readRequired`，`build.go:52-55` | 写入 `net_descriptors` 段 | 返回错误并附 `Hint`，不返回容器 |
| `pb/cfg_descriptor_set.bytes` | `readRequired`，`build.go:56-59` | 写入 `cfg_descriptors` 段，并交给 `DescriptorFiles`（`build.go:60-63`） | 返回错误并附 `Hint` |
| `tables/<Excel>.bytes` | `os.ReadFile`，`build.go:106-113` | `buildTables` 按 `protocolTables` 清单解码为行集 | `os.ErrNotExist` 记入 `missing`，循环结束后汇总返回错误（`build.go:145-147`） |
| `tables/String_Simplified.bytes` | `os.ReadFile`，`build.go:167-171` | `buildTexts` 提取 `StringItemText` 与 `StringScene` | 返回错误并附 `Hint` |
| `config/ScenesConfigAsset.json` | `os.ReadFile`，`build.go:206-210` | `buildSceneAssets` 生成场景与小游戏行集 | 返回错误并附 `Hint` |
| `extract_meta.txt` | `os.ReadFile`，`meta.go:22-25` | 提供容器的 `sourceVersion` | 返回空字符串，`cmd/ofextract/main.go:229-231` 记录告警 |

`protocolTables` 列出 61 个表名（`build.go:28-37`），新增 `AchieveQuest` 供成就领奖读取，`textSheets` 列出 2 个子表名（`build.go:42`）。待确认：`build.go:23-27` 的注释提到「解锁列表与生活职业按变量名加载的十一张表」，注释未逐一列出这 11 张表名。

### 4.2 运行期消费的容器段

| 段名 | 键 | 消费者 | 缺失时行为 |
| --- | --- | --- | --- |
| `net_descriptors` | 描述符集本身 | `cmd/openfield/main.go:135-138`、`cmd/ofdecode/main.go:58` | 启动路径取到空字节时 `LoadRegistryBytes` 返回 `PacketHead message descriptor not found in the descriptor set`（`internal/protocol/registry.go:160-162`），随后 `log.Fatalf`；解码工具返回错误 |
| `cfg_descriptors` | 描述符集本身 | `gamedata.LoadProtocolData` → `loadDescriptorFiles`（`internal/gamedata/gamedata.go:602-609`） | 返回 `bundled data has no cfg_descriptors section` |
| `tables` | `表名.子表名` | `Tables.LoadSheet` → `loadProtocolDataSheet`（`internal/gamedata/gamedata.go:733`） | 返回 `os.ErrNotExist`，按需查询阶段静默降级 |
| `texts` | `StringItemText`、`StringScene` | `protocolDataTextMap` → `Data.Texts`（`internal/gamedata/gamedata.go:2180`） | `Data.Texts` 返回空 map（`protocoldata.go:190-198`） |
| `scene_assets` | `SceneConfig`、`MiniGame` | `loadSceneConfigs` → `protocolDataSceneAsset`（`internal/gamedata/scenes.go:45-72`） | 保持已有索引不变（`internal/gamedata/scenes.go:40-44`） |

## 5. 关键调用链与状态机

### 5.1 构建链路：客户端 `.bytes` 到 `tables.gz`

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `main` 解析 `-client` / `-protocoldata` / `-inspect`，非 inspect 模式进入 `run` | `cmd/ofextract/main.go:55-81` |
| 2 | `extractAssets` 用 `unityfs.FindLatestManifest` 与 `ParseYooManifest` 筛选 `targetSpecs` 的资源包，`ExtractTextAssets` 写出到临时目录的 `pb` / `config` / `tables` 子目录 | `cmd/ofextract/main.go:105-168`、`cmd/ofextract/main.go:34-53` |
| 3 | `extractNetworkDescriptors` 从 `GameAssembly.dll` 与 `global-metadata.dat` 提取网络描述符集，`proto.Marshal` 后写 `pb/net_full_descriptor_set.bytes` | `cmd/ofextract/main.go:200-223` |
| 4 | `extractAssets` 写 `extract_meta.txt`，含 `package=` / `version=` / `manifest=` / `extracted_assets=` 四行 | `cmd/ofextract/main.go:161-165` |
| 5 | `writeContainer` 调 `protocoldata.Build(rawDir)` | `cmd/ofextract/main.go:228-235` |
| 6 | `Build` 读两份描述符字节，调 `DescriptorFiles(cfgRaw)` 编译配置表描述符 | `build.go:52-63` |
| 7 | `buildTables` 逐表读 `tables/<Excel>.bytes`，用 `protocol.All<Excel>Datas` 描述符 `proto.Unmarshal`，遍历每个子表的 `datas` 列表，`MessageToRow` 后以 `Excel.子表名` 为键，最后 `json.Marshal` | `build.go:102-153` |
| 8 | `buildTexts` 读 `String_Simplified.bytes`，用 `protocol.AllStringDatas` 取 `textSheets` 两张子表，同样经 `MessageToRow` 与 `json.Marshal` | `build.go:158-198` |
| 9 | `buildSceneAssets` 读 `config/ScenesConfigAsset.json`，`ParseSceneAsset` → `SceneAssetRows`，键为 `SceneConfig` 与 `MiniGame` | `build.go:205-224` |
| 10 | `Encode(ClientDataVersion(clientDataDir), []Section{...})` 按 5 段顺序写容器，随后 `Decode(container)` 自检，最后 `os.WriteFile` | `build.go:78-94`、`cmd/ofextract/main.go:241-244` |

```mermaid
graph TD
    ofextract_cli[cmd/ofextract main] --> run[run 临时目录]
    run --> extract_assets[extractAssets 写出 pb config tables]
    run --> extract_net_desc[extractNetworkDescriptors 写 net_full_descriptor_set.bytes]
    extract_assets --> write_meta[extract_meta.txt 记录 version]
    extract_assets --> build_container[Build]
    extract_net_desc --> build_container
    write_meta --> build_container
    build_container --> build_tables[buildTables 读 tables 目录 Excel.bytes]
    build_container --> build_texts[buildTexts 读 String_Simplified.bytes]
    build_container --> build_scene[buildSceneAssets 读 ScenesConfigAsset.json]
    build_tables --> encode_container[Encode 五段 OFPD]
    build_texts --> encode_container
    build_scene --> encode_container
    encode_container --> verify_decode[Decode 自检]
    verify_decode --> write_file[os.WriteFile tables.gz]
```

### 5.2 运行时读取链路：`.gz` 到内存索引

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `//go:embed tables.gz` 把容器字节嵌入 `payload` | `protocoldata.go:101-102` |
| 2 | `loadStaticData` 调 `Load()` → `Decode(payload)` | `cmd/openfield/main.go:130`、`protocoldata.go:109-111` |
| 3 | `Decode` 校验魔数与版本，读来源版本和段数量，逐段读 `name/type/raw_len/comp_len`，按 `rawLen > maxSectionBytes` 拒绝超限段，`take(compLen)` 取压缩块 | `protocoldata.go:287-336`、`protocoldata.go:49` |
| 4 | `decompress` 用 `gzip.NewReader` 与 `io.LimitReader(zr, int64(rawLen)+1)`，并核对解压字节数等于 `rawLen` | `protocoldata.go:431-445` |
| 5 | 按段类型与段名写入 `Data.raw` / `Data.rows` 并追加 `SectionInfo`，结尾要求 `tables` 段存在 | `protocoldata.go:340-367` |
| 6 | `protocol.LoadRegistryBytes(data.NetDescriptors())` 构造网络协议注册表 | `cmd/openfield/main.go:135-138`、`internal/protocol/registry.go:70` |
| 7 | `gamedata.LoadProtocolData` 取 `CfgDescriptors` → `loadDescriptorFiles` → `DescriptorFiles`，设置 `t.files` / `t.protocolData` 并调 `warmWithWarnings` → `warm` | `internal/gamedata/gamedata.go:597-614`、`internal/gamedata/gamedata.go:619-660` |
| 8 | `warm` 按固定顺序执行 28 个 `loadXxx` / `buildXxx`，其中包含 `loadSceneConfigs` 与 `loadLocalizedNames` | `internal/gamedata/gamedata.go:631-660` |
| 9 | `LoadSheet` → `loadProtocolDataSheet`：查 `sheetCache`，`TableRows(cacheKey)` 取行，`sheetSchema` 取描述符，`RowToMessage` 还原动态消息，按 `ID` 索引写入缓存 | `internal/gamedata/gamedata.go:676-755` |
| 10 | `protocolDataSceneAsset` 从 `SceneRows` / `MiniGameRows` 还原索引，`applySceneAsset` 写入 `Tables.SceneConfigs` / `Tables.MiniGames` | `internal/gamedata/scenes.go:45-90` |

```mermaid
sequenceDiagram
    participant C as cmd/openfield
    participant P as protocoldata
    participant R as protocol.Registry
    participant G as gamedata.Tables
    C->>P: Load
    P->>P: Decode payload 逐段解压并归类
    P-->>C: Data
    C->>R: LoadRegistryBytes NetDescriptors
    C->>G: LoadProtocolData CfgDescriptors
    G->>P: DescriptorFiles
    G->>G: warmWithWarnings 与 warm
    G->>P: TableRows 与 RowToMessage
    G-->>C: Tables 内存索引
```

### 5.3 只读导出与解码工具入口

| 链路 | 步骤 | 源码位置 |
| --- | --- | --- |
| `ofextract -inspect` | `Inspect(path, out)` → `os.ReadFile` → `Decode` → 组装 `inspectDoc`，原始字节段写 `SHA256`，行集段写 `Rows` / `Entries` / `RowCount` → `json.Encoder.SetIndent("", "  ")` 输出 | `inspect.go:47-86`、`cmd/ofextract/main.go:64-69` |
| `ofdecode -desc` | `loadRegistry` 检查前 4 字节是否为 `OFPD`，是则 `Decode` 后取 `NetDescriptors` 交 `protocol.LoadRegistryBytes`，否则走 `protocol.LoadRegistry(path)` | `cmd/ofdecode/main.go:48-61` |
| `ofdecode -list-opcodes` | 注册表 `SortedOpcodes()` 后按 `MsgID` / `Name` / `FullName` 打印 | `cmd/ofdecode/main.go:78-85` |

## 6. 并发、锁顺序与不变量

### 6.1 本包的并发状况

| 事实 | 依据 |
| --- | --- |
| 本包源码中未见 `go` 语句、`sync` 或 `sync/atomic` 导入，编解码与转换为同步调用 | `protocoldata/*.go` 全文 |
| `Data` 的 4 个字段只在 `Decode` 中赋值，访问方法只读取 map 与切片 | `protocoldata.go:310-363`、`protocoldata.go:144-229` |
| `Encode` 对同一输入产生相同字节，便于版本库中比较两次生成 | `protocoldata.go:240-244`、`protocoldata_test.go:77-90` |
| `cursor` 的 `take` / `u8` / `u16` / `u64` / `varBytes` 越界返回 `io.ErrUnexpectedEOF`，不触发 `panic` | `protocoldata.go:454-505` |

### 6.2 消费侧的锁

| 锁对象 | 保护内容 | 顺序与条件 | 位置 |
| --- | --- | --- | --- |
| `gamedata.Tables.mu` | `sheetCache` 与子表解码 | 先 `RLock` 查缓存，未命中再 `Lock`，写锁内二次复查后解码并写缓存 | `internal/gamedata/gamedata.go:716-754` |
| `gamedata.Tables.loading` | 启动预热标记 | `warmWithWarnings` 内置 `true`，`defer` 置 `false`；仅在预热阶段记录加载告警 | `internal/gamedata/gamedata.go:619-626` |

本包源码中未见上述两把锁的使用，锁位于消费方 `internal/gamedata`。

### 6.3 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 段数不超过 `0xFFFF` | `Encode` 在写魔数前检查 `len(sections) > 0xFFFF`（`protocoldata.go:246-248`） |
| 段名非空且类型非 0 | `Encode` 对空名字与 `Type == 0` 返回错误（`protocoldata.go:257-266`） |
| 单段解压字节数不超过 `512 << 20` | `Decode` 在 `take` 之前比较 `rawLen` 与 `maxSectionBytes`（`protocoldata.go:49`、`protocoldata.go:333-335`） |
| 解压长度与声明一致 | `LimitReader` 上限为 `rawLen+1`，随后比较 `uint64(len(plain)) != rawLen`（`protocoldata.go:437-443`） |
| 容器必须含 `tables` 段 | `Decode` 结尾检查 `d.rows[SectionTables]`（`protocoldata.go:365-367`） |
| 未知段名与未知段类型不进入索引 | `knownRawSection` / `knownRowsSection` 过滤后只写入 `SectionInfo`，`switch` 未匹配的类型不解压（`protocoldata.go:341-363`、`protocoldata.go:374-383`） |
| 行集值必须是对象数组 | `parseRowSections` 对非 `[]any` 的值与非 `map[string]any` 的行返回错误（`protocoldata.go:390-414`） |
| JSON 行中未知字段不写入消息 | `fillMessage` 用 `fields.ByName` 查找，查不到即 `continue`（`rowjson.go:92-103`） |
| 整数转换不静默截断小数 | `toInt64` / `toUint64` 对带小数部分的 `json.Number` 返回错误（`rowjson.go:313-392`） |
| 场景与副本共用索引时场景优先，零 ID 跳过 | `ParseSceneAsset` 先写 `Scenes`，再对 `Dungeons` 检查 `scenes[id]` 已存在则跳过；两段都跳过 ID 为 0 的条目（`sceneasset.go:113-152`） |
| 场景与小游戏行按 ID 升序输出 | `SceneAssetRows` 对 `sceneIDs` 与 `miniIDs` 各做 `sort.Slice`（`sceneasset.go:168-206`） |
| 生成结果与读取端格式一致 | `Build` 在返回前对刚生成的字节再调一次 `Decode`（`build.go:88-93`） |

## 7. 关联测试与验收命令

测试文件为 `protocoldata/protocoldata_test.go`（197 行），包名 `protocoldata_test`，覆盖容器读写、损坏拒绝、内置数据段齐全与索引构造。

### 7.1 测试函数

| 测试函数 | 行号 | 验证内容 |
| --- | --- | --- |
| `TestContainerRoundTrip` | 20-91 | 往返读写、未知段名与未知段类型跳过、未知行字段保留、`SourceVersion` 与 `TableRows`、`Sections` 长度为 6、重复 `Encode` 字节一致 |
| `TestDecodeRejectsCorruption` | 96-139 | 空载荷、坏魔数、截断载荷、版本号改为 2、缺少 `tables` 段均返回错误 |
| `TestBundledDataContainsRequiredSections` | 144-174 | 内置 `tables.gz` 的 `NetDescriptors`、`CfgDescriptors`、来源版本、`Item.Item` 行、两张文本子表、场景与小游戏行非空 |
| `TestLoadProtocolDataBuildsIndexes` | 179-197 | 内置数据可构造 `Tables`，含道具 10、非空的场景/任务/成就与主城 9999 出生点 |

共 4 个顶层测试函数

### 7.2 包测试命令

| 命令 | 用途 |
| --- | --- |
| `go test ./protocoldata/ -run TestContainerRoundTrip -count=1` | 验证容器读写与确定性输出 |
| `go test ./protocoldata/ -run TestDecodeRejectsCorruption -count=1` | 验证损坏与缺段拒绝 |
| `go test ./protocoldata/ -run TestBundledDataContainsRequiredSections -count=1` | 验证内置容器段齐全 |
| `go test ./protocoldata/ -run TestLoadProtocolDataBuildsIndexes -count=1` | 验证运行期索引构造 |
| `go test ./protocoldata/ -count=1` | 运行该包全部测试 |
| `go test ./protocoldata/ -race -count=1` | 在竞态检测下运行该包全部测试 |

### 7.3 `cmd/ofextract` 验收命令

| 命令 | 用途 |
| --- | --- |
| `go run ./cmd/ofextract -inspect "./protocoldata/tables.gz"` | 只读导出容器为缩进 JSON，不写文件（`cmd/ofextract/main.go:64-69`） |
| `go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"` | 从本地客户端重新生成容器（`cmd/ofextract/main.go:55-81`、`cmd/ofextract/main.go:228-246`） |

把两次 `-inspect` 输出保存后 diff，可对照段体积、`SHA256` 与行数据变化（`protocoldata/README_zh-Hans.md:21-27`）。

### 7.4 `cmd/ofdecode` 验收命令

| 命令 | 用途 |
| --- | --- |
| `go run ./cmd/ofdecode -desc "./protocoldata/tables.gz" -list-opcodes` | 从容器的 `net_descriptors` 段列出全部 opcode，不需要 `-pcap`（`cmd/ofdecode/main.go:64-85`） |
| `go run ./cmd/ofdecode -desc "./protocoldata/tables.gz" -pcap "example.pcapng" -port 11001 -out "example.jsonl"` | 按容器描述符读取 `.pcapng` 文件并写出 JSONL（`cmd/ofdecode/main.go:87-153`） |
| `go run ./cmd/ofdecode -desc "./protocoldata/tables.gz" -pcap "example.pcapng" -redact` | 解码时脱敏 token、password、secret 与 `fg_info` 字段（`cmd/ofdecode/main.go:235-265`） |

`-desc` 默认值即 `./protocoldata/tables.gz`，`-port` 默认值为 `11001`（`cmd/ofdecode/main.go:64`、`cmd/ofdecode/main.go:67`）。
