# 公共库

> 覆盖源码：`pkg/il2cppproto/extract.go`、`pkg/pcapreader/pcap.go`、`pkg/unityfs/unityfs.go`、`pkg/unityfs/yooasset.go`
> 核对基线：`61f2604`
> 最后核对：2026-12-03

行号均相对仓库根目录的对应文件；行数沿用 `docs/internal/netx-and-dispatch/netx_zh-Hans.md` 的非空行口径，四个 Go 文件的物理总行数分别为 360、363、508、314

## 1. 模块定位与职责边界

### 1.1 `pkg/` 的四块职责

| 子包 / 文件 | 负责的范围 | 实现位置 | 不负责的范围与依据 |
| --- | --- | --- | --- |
| `pkg/il2cppproto`（`extract.go`） | 从本地 IL2CPP 客户端的 `global-metadata.dat` 与 `GameAssembly.dll` 提取 C# 内嵌 `FileDescriptorProto`，对外只暴露 `ExtractNetworkDescriptorSet` 一个入口 | `pkg/il2cppproto/extract.go:1-5`、`pkg/il2cppproto/extract.go:40-176` | 不负责 MsgID 路由，不加载静态游戏表；源码只做字面量定位、PE 段扫描与 Protobuf 校验（`pkg/il2cppproto/extract.go:44-175`） |
| `pkg/pcapreader`（`pcap.go`） | 识别 `.pcapng` 与经典 `.pcap` 魔数，提取带载荷的 IPv4 TCP 分段，按相对序列号重组单向流 | `pkg/pcapreader/pcap.go:1-5`、`pkg/pcapreader/pcap.go:54-78`、`pkg/pcapreader/pcap.go:324-363` | 不负责帧头解析、Snappy 解压与 Protobuf 解码，这部分在调用方 `cmd/ofdecode/main.go:157-230`；包内 import 无 `internal/protocol`（`pkg/pcapreader/pcap.go:8-17`） |
| `pkg/unityfs`（`unityfs.go`） | 只读解析 UnityFS 容器头、块表与目录节点，解压块后在 SerializedFile 中筛出 classID 49 的 TextAsset | `pkg/unityfs/unityfs.go:1-5`、`pkg/unityfs/unityfs.go:133-289`、`pkg/unityfs/unityfs.go:370-508` | 不写回 Bundle，不实现 LZMA 分支；`compLZMA` 直接返回错误（`pkg/unityfs/unityfs.go:121-122`） |
| `pkg/unityfs`（`yooasset.go`） | 解析 YooAsset 2.0.0 二进制清单，按哈希定位 Bundle 磁盘路径 | `pkg/unityfs/yooasset.go:1-5`、`pkg/unityfs/yooasset.go:160-266`、`pkg/unityfs/yooasset.go:272-314` | 不下载资源，不校验 `FileHash` 与 `FileCRC` 的一致性；解析时只把字段读入结构（`pkg/unityfs/yooasset.go:241-261`） |

### 1.2 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `cmd/ofextract` | 调用 `unityfs` 的 `FindLatestManifest`、`ParseYooManifest`、`ResolveBundleFile`、`ExtractTextAssets` 与 `il2cppproto` 的 `ExtractNetworkDescriptorSet`；路径筛选、临时目录与容器构造留在调用方 | `cmd/ofextract/main.go:105-168`、`cmd/ofextract/main.go:200-245` |
| `cmd/ofdecode` | 调用 `pcapreader` 的 `ReadTCPSegments` 与 `ReassembleStream`；按端口与主机分组、帧拆分与 JSONL 输出留在调用方 | `cmd/ofdecode/main.go:91-155`、`cmd/ofdecode/main.go:157-230` |
| `internal/protocol` | 帧头与载荷解码由调用方调用 `reg.DecodePacketHead` 与 `reg.DecodeBody`；`pkg/pcapreader` 不依赖该包 | `cmd/ofdecode/main.go:187`、`cmd/ofdecode/main.go:198`、`pkg/pcapreader/pcap.go:8-17` |

## 2. 核心数据结构与持久化

### 2.1 pcap 的包记录结构

`TCPSegment`（`pkg/pcapreader/pcap.go:22-31`）

| 字段 | 类型 | 行号 | 含义 |
| --- | --- | --- | --- |
| `Timestamp` | `time.Time` | 23 | 从 `.pcapng` / `.pcap` 读取的时间戳，经典 pcap 与 pcapng 各自换算（`pkg/pcapreader/pcap.go:120-125`、`pkg/pcapreader/pcap.go:221-223`） |
| `SrcIP` / `DstIP` | `string` | 24-25 | IPv4 首部 12:16 与 16:20 转换所得（`pkg/pcapreader/pcap.go:286-287`） |
| `SrcPort` / `DstPort` | `uint16` | 26-27 | TCP 首部 0:2 与 2:4，大端读取（`pkg/pcapreader/pcap.go:293-294`） |
| `Seq` | `uint32` | 28 | TCP 序列号，取 TCP 首部 4:8（`pkg/pcapreader/pcap.go:295`） |
| `Flags` | `uint8` | 29 | TCP 标志字节，取 TCP 首部下标 13（`pkg/pcapreader/pcap.go:297`） |
| `Payload` | `[]byte` | 30 | 载荷副本，由 `copy` 生成（`pkg/pcapreader/pcap.go:305-306`） |

| 结构 | 字段 | 行号 | 用途 |
| --- | --- | --- | --- |
| `StreamKey` | `SrcIP`、`SrcPort`、`DstIP`、`DstPort` | `pkg/pcapreader/pcap.go:36-41` | 唯一标识一条单向 TCP 流，调用方用它作分组键（`cmd/ofdecode/main.go:100-113`） |
| `StreamChunk` | `Timestamp`、`Data` | `pkg/pcapreader/pcap.go:46-49` | 重组后的一段连续字节与对应捕获时间戳 |

### 2.2 UnityFS 的文件头与块表结构

文件头在 `ExtractTextAssets` 内按字节游标顺序读取，源码未定义命名结构（`pkg/unityfs/unityfs.go:138-171`）

| 读取顺序 | 字段 | 读取方式 | 行号 |
| --- | --- | --- | --- |
| 1 | 签名 | `cstr()`，必须等于 `UnityFS` | `pkg/unityfs/unityfs.go:139-142` |
| 2 | `version` | `u32()` | `pkg/unityfs/unityfs.go:143-146` |
| 3 | 第一个 cstring | `cstr()`，源码未命名 | `pkg/unityfs/unityfs.go:147-149` |
| 4 | 第二个 cstring | `cstr()`，源码未命名 | `pkg/unityfs/unityfs.go:150-152` |
| 5 | `totalSize` | `i64()` | `pkg/unityfs/unityfs.go:153-156` |
| 6 | `compInfoSize` | `u32()` | `pkg/unityfs/unityfs.go:157-160` |
| 7 | `uncompInfoSize` | `u32()` | `pkg/unityfs/unityfs.go:161-164` |
| 8 | `flags` | `u32()` | `pkg/unityfs/unityfs.go:165-168` |
| 9 | 对齐 | `version >= 7` 时 `align(16)` | `pkg/unityfs/unityfs.go:169-171` |

| 结构 / 字段 | 类型 | 行号 | 含义 |
| --- | --- | --- | --- |
| `blockInfo.uncompressedSize` | `uint32` | `pkg/unityfs/unityfs.go:36` | 块解压后长度，累加得 `totalUncomp`（`pkg/unityfs/unityfs.go:225`） |
| `blockInfo.compressedSize` | `uint32` | `pkg/unityfs/unityfs.go:37` | 块在 Bundle 中的长度，用于推进游标（`pkg/unityfs/unityfs.go:267`） |
| `blockInfo.flags` | `uint16` | `pkg/unityfs/unityfs.go:38` | 低 6 位作压缩类型（`pkg/unityfs/unityfs.go:262`） |
| `dirNode.offset` / `dirNode.size` | `int64` / `int64` | `pkg/unityfs/unityfs.go:42-43` | 节点在解压后连续流中的切片范围（`pkg/unityfs/unityfs.go:278-281`） |
| `dirNode.flags` | `uint32` | `pkg/unityfs/unityfs.go:44` | bit 2（`0x04`）置位才按 SerializedFile 解析（`pkg/unityfs/unityfs.go:275`） |
| `dirNode.path` | `string` | `pkg/unityfs/unityfs.go:45` | 节点路径，用于错误信息（`pkg/unityfs/unityfs.go:284`） |
| `TextAsset.Name` / `TextAsset.Data` | `string` / `[]byte` | `pkg/unityfs/unityfs.go:31-32` | TextAsset 的 `m_Name` 与原始 `m_Script` 字节（`pkg/unityfs/unityfs.go:502-505`） |

块表读取顺序：跳过 16 字节 `uncompressedDataHash`（`pkg/unityfs/unityfs.go:201-204`），读 `blockCount`（`pkg/unityfs/unityfs.go:205`），逐块读 `u32`、`u32`、`u16`（`pkg/unityfs/unityfs.go:211-226`），随后读 `nodeCount` 与逐节点 `i64`、`i64`、`u32`、`cstr`（`pkg/unityfs/unityfs.go:228-251`）

### 2.3 YooAsset 的打包索引结构

| 结构 | 字段 | 行号 | 含义 |
| --- | --- | --- | --- |
| `YooManifest` | `FileVersion`、`EnableAddressable`、`LocationToLower`、`IncludeAssetGUID` | `pkg/unityfs/yooasset.go:20-23` | 文件版本与三个 `u8` 布尔标志（`pkg/unityfs/yooasset.go:171-188`） |
| `YooManifest` | `OutputNameStyle`、`BuildPipeline`、`PackageName`、`PackageVersion` | `pkg/unityfs/yooasset.go:24-27` | 依次读 `i32`、`str`、`str`、`str`（`pkg/unityfs/yooasset.go:190-201`） |
| `YooManifest` | `Assets`、`Bundles` | `pkg/unityfs/yooasset.go:28-29` | 逻辑资源条目与物理 Bundle 条目切片（`pkg/unityfs/yooasset.go:203-262`） |
| `YooAssetEntry` | `Address`、`AssetPath`、`AssetGUID`、`Tags`、`BundleID` | `pkg/unityfs/yooasset.go:36-40` | 逐条读 `str`、`str`、`str`、`strArray`、`i32`（`pkg/unityfs/yooasset.go:209-225`） |
| `YooBundleEntry` | `BundleName`、`UnityCRC`、`FileHash`、`FileCRC`、`FileSize` | `pkg/unityfs/yooasset.go:47-51` | 逐条读 `str`、`u32`、`str`、`str`、`i64`（`pkg/unityfs/yooasset.go:235-249`） |
| `YooBundleEntry` | `Encrypted`、`Tags`、`DependIDs` | `pkg/unityfs/yooasset.go:52-54` | 读 `u8` 转布尔、`strArray`、`i32Array`（`pkg/unityfs/yooasset.go:250-260`） |

### 2.4 其余结构与持久化

| 结构 / 常量组 | 位置 | 说明 |
| --- | --- | --- |
| `pdataFunc` | `pkg/il2cppproto/extract.go:30-33` | `.pdata` 函数边界 `{begin, end}`，由 `parsePData` 构造（`pkg/il2cppproto/extract.go:209-222`） |
| `metadataSanity`、`usageTypeStringLit`、`defaultB64ChunkWidth` | `pkg/il2cppproto/extract.go:24-28` | 值分别为 `0xFAB11BAF`、`5`、`60` |
| `beReader` / `endianReader` / `leReader` | `pkg/unityfs/unityfs.go:48-51`、`pkg/unityfs/unityfs.go:291-295`、`pkg/unityfs/yooasset.go:57-60` | 均为 `{data, off}` 或 `{data, off, bo}` 的局部游标读取器 |

| 对象 | 持久化 | 依据 |
| --- | --- | --- |
| `TCPSegment`、`StreamChunk`、`YooManifest`、`TextAsset`、`FileDescriptorSet` | 不持久化，均为函数内构造并由返回值交给调用方，进程重启后为空 | `pkg/pcapreader/pcap.go:54-78`、`pkg/unityfs/yooasset.go:160-265`、`pkg/unityfs/unityfs.go:133-289`、`pkg/il2cppproto/extract.go:159-176` |
| 提取出的 TextAsset 字节 | `pkg/unityfs` 不落盘，由调用方写入临时目录 | `cmd/ofextract/main.go:148-154` |

## 3. 协议与入口清单

### 3.1 Go 导出函数

| 文件 | 导出函数 | 签名 | 行号 | 返回内容 |
| --- | --- | --- | --- | --- |
| `pkg/il2cppproto/extract.go` | `ExtractNetworkDescriptorSet` | `(clientDir string, targetNames []string) (*descriptorpb.FileDescriptorSet, error)` | 40 | 按 `targetNames` 顺序追加的 `FileDescriptorProto` 集合（`pkg/il2cppproto/extract.go:159-175`） |
| `pkg/pcapreader/pcap.go` | `ReadTCPSegments` | `(path string) ([]TCPSegment, error)` | 54 | 自动识别魔数后分派到 `readPcapNG` 或 `readPcap`（`pkg/pcapreader/pcap.go:69-77`） |
| `pkg/pcapreader/pcap.go` | `ReassembleStream` | `(segs []TCPSegment) []StreamChunk` | 324 | 按相对序列号排序并去掉重传重叠后的字节块（`pkg/pcapreader/pcap.go:338-362`） |
| `pkg/unityfs/unityfs.go` | `ExtractTextAssets` | `(bundlePath string) ([]TextAsset, error)` | 133 | 全部 SerializedFile 节点中的 TextAsset（`pkg/unityfs/unityfs.go:270-288`） |
| `pkg/unityfs/yooasset.go` | `ParseYooManifest` | `(path string) (*YooManifest, error)` | 160 | 解析后的二进制清单（`pkg/unityfs/yooasset.go:168-264`） |
| `pkg/unityfs/yooasset.go` | `FindLatestManifest` | `(clientDir string) (string, error)` | 272 | 版本文件指向的 `PackageManifest_DefaultPackage_*.bytes` 路径（`pkg/unityfs/yooasset.go:273-295`） |
| `pkg/unityfs/yooasset.go` | `ResolveBundleFile` | `(clientDir string, b YooBundleEntry) (string, error)` | 301 | 热更缓存或 StreamingAssets 中的 Bundle 路径（`pkg/unityfs/yooasset.go:302-313`） |

共 7 个导出函数；四个文件内其余函数均为小写开头的包内函数

### 3.2 Go 导出类型

| 类型 | 文件与行号 |
| --- | --- |
| `TCPSegment` | `pkg/pcapreader/pcap.go:22` |
| `StreamKey` | `pkg/pcapreader/pcap.go:36` |
| `StreamChunk` | `pkg/pcapreader/pcap.go:46` |
| `TextAsset` | `pkg/unityfs/unityfs.go:30` |
| `YooManifest` | `pkg/unityfs/yooasset.go:19` |
| `YooAssetEntry` | `pkg/unityfs/yooasset.go:35` |
| `YooBundleEntry` | `pkg/unityfs/yooasset.go:46` |

共 7 个导出类型

### 3.3 魔数、标记与分支取值

| 对象 | 取值 | 分支 | 依据 |
| --- | --- | --- | --- |
| pcapng Section Header Block | `0x0A0D0D0A` | 走 `readPcapNG`，遇到新块时重置接口表与时间戳精度表 | `pkg/pcapreader/pcap.go:71-72`、`pkg/pcapreader/pcap.go:162-167` |
| 经典 pcap 魔数 | `0xA1B2C3D4`、`0xD4C3B2A1`、`0xA1B23C4D`、`0x4D3CB2A1` | 走 `readPcap`，后两个按纳秒解析 `tsSub` | `pkg/pcapreader/pcap.go:73-74`、`pkg/pcapreader/pcap.go:89-99`、`pkg/pcapreader/pcap.go:121-125` |
| pcapng 块类型 | `0x00000001`（IDB）、`0x00000006`（EPB） | 分别记录链路类型 / 时间戳精度与提取链路帧 | `pkg/pcapreader/pcap.go:168-200`、`pkg/pcapreader/pcap.go:201-227` |
| 链路类型 | `1`、`0`、`108`、`101`、`113`、`276` | 各自跳过不同长度的链路层头后交给 IPv4 解析 | `pkg/pcapreader/pcap.go:234-268` |
| metadata 魔数 | `0xFAB11BAF` | 不匹配时返回 sanity 错误 | `pkg/il2cppproto/extract.go:25`、`pkg/il2cppproto/extract.go:186-189` |
| metadataUsage token | `usageTypeStringLit << 29 \| litIdx << 1 \| 1` | 在 `.data` 中按 8 字节小端 needle 定位槽位 | `pkg/il2cppproto/extract.go:118-125`、`pkg/il2cppproto/extract.go:273-276` |
| UnityFS 签名与标志位 | `UnityFS`；`0x80`、`0x200`、`0x3F` | 分别控制块表在文件尾、数据起点 16 字节对齐与压缩类型掩码 | `pkg/unityfs/unityfs.go:140`、`pkg/unityfs/unityfs.go:173-195`、`pkg/unityfs/unityfs.go:262` |
| TextAsset classID | `49` | 对象 `typeID` 指向的 `typeClassIDs` 等于 49 才提取 | `pkg/unityfs/unityfs.go:24`、`pkg/unityfs/unityfs.go:484-486` |
| 压缩类型 | `0`、`1`、`2`、`3` | 分别对应 `compNone`、`compLZMA`、`compLZ4`、`compLZ4HC`；LZMA 返回未实现 | `pkg/unityfs/unityfs.go:19-22`、`pkg/unityfs/unityfs.go:102-125` |
| YooAsset 清单魔数 | `OOY\x00` | 不匹配时返回 magic 错误 | `pkg/unityfs/yooasset.go:165-167` |

### 3.4 命令行入口

| 工具 | 参数 | 行号 | 作用 |
| --- | --- | --- | --- |
| `cmd/ofextract` | `-client`、`-protocoldata`、`-inspect` | `cmd/ofextract/main.go:56-58` | 指定客户端目录、输出容器路径或只读检查已有容器 |
| `cmd/ofdecode` | `-desc`、`-list-opcodes`、`-pcap`、`-port`、`-host`、`-out`、`-redact` | `cmd/ofdecode/main.go:64-70` | 指定协议数据、列出 opcode、`.pcapng` / `.pcap` 文件路径、端口与主机过滤、输出路径与脱敏开关 |

## 4. 配置表依赖

**无静态游戏配置表依赖**

| 事实 | 依据 |
| --- | --- |
| 四个 Go 文件不读取 `protocoldata/tables.gz`，也不引用 `internal/gamedata` 的表加载代码 | import 列表见 `pkg/il2cppproto/extract.go:8-22`、`pkg/pcapreader/pcap.go:8-17`、`pkg/unityfs/unityfs.go:8-16`、`pkg/unityfs/yooasset.go:8-14` |
| 要提取的 proto 文件名由调用方传入 | `cmd/ofextract/main.go:201` |
| 静态表内容以 TextAsset 字节形式从 Bundle 提取，由调用方交给 `protocoldata.Build` | `cmd/ofextract/main.go:139`、`cmd/ofextract/main.go:232` |

包读取的是客户端文件路径，不是游戏配置表

| 依赖项 | 取值 / 键 | 用途 | 缺失时行为 | 依据 |
| --- | --- | --- | --- | --- |
| IL2CPP metadata 路径 | `launcher_Data/il2cpp_data/Metadata/global-metadata.dat` | 读取字符串字面量表 | `os.ReadFile` 错误被包装为 `load metadata literals` | `pkg/il2cppproto/extract.go:41-47`、`pkg/il2cppproto/extract.go:178-182` |
| IL2CPP 程序集路径 | `GameAssembly.dll` | `pe.Open` 并读取 `il2cpp`、`.data`、`.pdata` 段 | 打开失败或任一段缺失时返回错误 | `pkg/il2cppproto/extract.go:42`、`pkg/il2cppproto/extract.go:85-96` |
| YooAsset 清单目录 | 热更 `launcher_Data/yoo/DefaultPackage/ManifestFiles` 优先，回退 `launcher_Data/StreamingAssets/yoo/DefaultPackage` | 读版本文件拼出 `.bytes` 路径 | 两处版本文件都读不到时返回 `cannot locate PackageManifest version file` | `pkg/unityfs/yooasset.go:273-295` |
| Bundle 文件 | 热更 `CacheFiles/<前两位>/<FileHash>/__data` 优先，回退 `StreamingAssets/<FileHash>.bundle` | 交给 `ExtractTextAssets` | 两处都不存在时返回 `bundle file not found` | `pkg/unityfs/yooasset.go:301-313` |

## 5. 关键调用链与状态机

### 5.1 解析 UnityFS 资源包 → YooAsset 索引 → 资源提取

触发条件是 `cmd/ofextract` 的 `run` 被调用（`cmd/ofextract/main.go:86-100`）。链路先定位并解析清单，再按 `AssetPath` 收集 BundleID，最后才解析 UnityFS 资源包；终点是临时目录下的 `pb`、`config`、`tables` 三个子目录与 `extract_meta.txt`

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `FindLatestManifest(clientDir)` 先查热更版本文件再回退 StreamingAssets，返回清单路径 | `cmd/ofextract/main.go:106`、`pkg/unityfs/yooasset.go:272-295` |
| 2 | `ParseYooManifest(manifestPath)` 读出 `Assets` 与 `Bundles` | `cmd/ofextract/main.go:112`、`pkg/unityfs/yooasset.go:160-265` |
| 3 | 按 `targetSpecs` 的 `AssetPath` 前缀匹配收集 `seenBundles[BundleID]` | `cmd/ofextract/main.go:34-53`、`cmd/ofextract/main.go:119-127` |
| 4 | `ResolveBundleFile(clientDir, manifest.Bundles[bid])` 定位磁盘文件 | `cmd/ofextract/main.go:131-132`、`pkg/unityfs/yooasset.go:301-313` |
| 5 | `ExtractTextAssets(bPath)` 解块并按节点切片提取 TextAsset | `cmd/ofextract/main.go:139`、`pkg/unityfs/unityfs.go:133-289` |
| 6 | `assetFileName` 补扩展名后 `os.WriteFile` 写入临时目录 | `cmd/ofextract/main.go:148-154`、`cmd/ofextract/main.go:173-195` |
| 7 | 另一分支：`extractAssets` 返回后调用 `ExtractNetworkDescriptorSet(clientDir, targets)` 生成 `net_full_descriptor_set.bytes` | `cmd/ofextract/main.go:93-98`、`cmd/ofextract/main.go:200-222`、`pkg/il2cppproto/extract.go:40-176` |
| 8 | `protocoldata.Build(rawDir)` 生成容器并写到 `-protocoldata` 路径 | `cmd/ofextract/main.go:228-245` |

```mermaid
graph TD
    A[ofextract run 建临时目录] -->|FindLatestManifest| B[定位 PackageManifest 字节文件]
    B -->|ParseYooManifest| C[YooManifest 的 Assets 与 Bundles]
    C -->|AssetPath 匹配 targetSpecs| D[seenBundles 的 BundleID 集合]
    D -->|ResolveBundleFile| E[Bundle 磁盘路径]
    E -->|ExtractTextAssets| F[TextAsset 列表]
    F -->|os.WriteFile| G[临时目录 pb config tables]
    A -->|ExtractNetworkDescriptorSet| H[net_full_descriptor_set.bytes]
    G -->|protocoldata.Build| I[tables.gz 容器]
    H -->|protocoldata.Build| I
```

### 5.2 pcapng → TCP 重组 → 协议解码

触发条件是 `cmd/ofdecode` 带 `-pcap` 启动（`cmd/ofdecode/main.go:87-94`）。链路先载入注册表，再按 `StreamKey` 分组做单向流重组，最后由调用方按帧头拆分并解码；终点是 `DecodedRecord` 列表与 JSONL 输出

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `loadRegistry` 按 `OFPD` 魔数区分容器与裸描述符集，得到 `*protocol.Registry` | `cmd/ofdecode/main.go:48-61`、`cmd/ofdecode/main.go:73-76` |
| 2 | `ReadTCPSegments(*pcapPath)` 按魔数分派并提取带载荷分段 | `cmd/ofdecode/main.go:91`、`pkg/pcapreader/pcap.go:54-78` |
| 3 | 按 `-port` 与 `-host` 过滤，以 `StreamKey` 分组为单向流 | `cmd/ofdecode/main.go:100-114` |
| 4 | `ReassembleStream(segList)` 排序并去掉重传重叠 | `cmd/ofdecode/main.go:125`、`pkg/pcapreader/pcap.go:324-363` |
| 5 | `decodeOverFieldStream` 拼接 `chunks` 为 `buf`，同时记录每段末尾偏移与时间戳 | `cmd/ofdecode/main.go:157-169` |
| 6 | 读 2 字节大端 `headLen`，校验 `0`、`4096` 与越界后调用 `reg.DecodePacketHead` | `cmd/ofdecode/main.go:182-190` |
| 7 | `reg.DecodeBody(head.MsgID, head.Flag, buf[bodyStart:bodyEnd])` 得到消息名、消息、明文或错误 | `cmd/ofdecode/main.go:198` |
| 8 | 成功时 `protocol.MarshalJSON` 并按需脱敏，失败时记录 `Error` 与 `RawHex` | `cmd/ofdecode/main.go:210-225` |
| 9 | 记录按 `Timestamp` 稳定排序后写 JSONL 或打印摘要 | `cmd/ofdecode/main.go:130-154` |

```mermaid
graph TD
    A[ofdecode main 载入注册表] -->|ReadTCPSegments| B[TCPSegment 列表]
    B -->|按 StreamKey 过滤分组| C[单向流 segList]
    C -->|ReassembleStream| D[StreamChunk 序列]
    D -->|decodeOverFieldStream 拼接 buf| E[按 headLen 拆帧]
    E -->|DecodePacketHead| F[PacketHead]
    F -->|DecodeBody| G[DecodedRecord 列表]
    G -->|json.Encoder| H[JSONL 输出]
```

## 6. 并发、锁顺序与不变量

| 事实 | 依据 |
| --- | --- |
| 四个 Go 文件没有 `goroutine`、`chan`、`sync` 或 `atomic` 使用，包内也没有可变全局变量 | import 列表见 `pkg/il2cppproto/extract.go:8-22`、`pkg/pcapreader/pcap.go:8-17`、`pkg/unityfs/unityfs.go:8-16`、`pkg/unityfs/yooasset.go:8-14`；常量组见 `pkg/il2cppproto/extract.go:24-28` 与 `pkg/unityfs/unityfs.go:18-25` |
| `beReader`、`endianReader`、`leReader` 的游标只在同一函数内推进，读前检查边界，越界返回错误 | `pkg/unityfs/unityfs.go:53-100`、`pkg/unityfs/unityfs.go:297-368`、`pkg/unityfs/yooasset.go:62-153` |
| `parseLinkTCP` 把载荷 `copy` 到新切片后返回，返回值不与读取 `.pcapng` / `.pcap` 时的原缓冲区共享底层数组 | `pkg/pcapreader/pcap.go:305-316` |
| `ReassembleStream` 用 `sort.SliceStable` 排序，相同相对序号时较长载荷在前；游标只前进不回退，因此被覆盖的重传片段不进入结果 | `pkg/pcapreader/pcap.go:335-361` |
| 相对序号用 `int32` 差值计算，源码注释限定该做法覆盖单流小于 2 GiB 的 32 位回绕场景 | `pkg/pcapreader/pcap.go:319-323`、`pkg/pcapreader/pcap.go:335` |

## 7. 关联测试与验收命令

`pkg/` 下无 `*_test.go`（按 `pkg/**/*_test.go` 检索结果为空）

| 验证对象 | 验证内容 | 命令 |
| --- | --- | --- |
| 四个 Go 包 | 包可编译 | `go build ./pkg/...` |
| Go 导出入口 | 7 个导出函数与 7 个导出类型可从包外访问 | `go doc openfield/pkg/pcapreader` |
| Go 导出入口 | `ExtractNetworkDescriptorSet` 的签名与注释可见 | `go doc openfield/pkg/il2cppproto.ExtractNetworkDescriptorSet` |
| Go 导出入口 | `YooManifest` 与 `YooBundleEntry` 字段可见 | `go doc openfield/pkg/unityfs.YooManifest` |
| 包内测试 | 源码中无测试文件，该命令用于确认 `no test files` | `go test ./pkg/... -count=1` |
| 静态检查 | 包通过 `go vet` 检查 | `go vet ./pkg/...` |
| 资源提取链 | `解析 UnityFS 资源包 → YooAsset 索引 → 资源提取` 链路产出协议数据容器 | `go run ./cmd/ofextract -client <example-client-dir> -protocoldata ./protocoldata/tables.gz` |
| `.pcapng` 解码链 | `pcapng → TCP 重组 → 协议解码` 链路产出 JSONL | `go run ./cmd/ofdecode -desc ./protocoldata/tables.gz -pcap <example.pcapng> -out <example.jsonl>` |
| opcode 列表 | 注册表可列出全部 MsgID 映射 | `go run ./cmd/ofdecode -list-opcodes` |

命令中的 `<example-client-dir>`、`<example.pcapng>` 与 `<example.jsonl>` 为占位符；`-client` 的源码示例见 `cmd/ofextract/main.go:72`，`-pcap` 的源码示例见 `cmd/ofdecode/main.go:88`
