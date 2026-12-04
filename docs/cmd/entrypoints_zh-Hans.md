# 命令行入口

> 覆盖源码：`cmd/openfield/main.go`、`cmd/ofdecode/main.go`、`cmd/ofextract/main.go`
> 核对基线：`18c18a2`
> 最后核对：2026-12-05

openfield 启动服务端，ofdecode 读取 pcap 文件并输出解码记录，ofextract 读取客户端目录并生成协议数据容器

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 二进制 | 职责 | 实现位置 |
| --- | --- | --- |
| `openfield` | 解析 `-config` 与 `-debug`，加载 YAML 配置 | `openfield/main.go:37-47` |
| `openfield` | 配置控制台与按大小滚动的文件日志 | `openfield/main.go:49-66` |
| `openfield` | 从内置容器加载协议注册表与静态表 | `openfield/main.go:68`、`openfield/main.go:140-160` |
| `openfield` | 打开存储、构造 Engine 与三个服务并启动 | `openfield/main.go:74-137` |
| `openfield` | 捕获中断信号并等待服务协程退出 | `openfield/main.go:71-72`、`openfield/main.go:134-137` |
| `openfield` | 配置允许时异步检查版本更新并按结果写一条日志 | `openfield/main.go:102-102` |
| `ofdecode` | 列出全部 `MsgID` 到 ProtoName 的映射 | `ofdecode/main.go:80-87` |
| `ofdecode` | 按端口与主机筛选 pcap 中的 TCP 流，重组并解码为 `DecodedRecord` | `ofdecode/main.go:97-138`、`ofdecode/main.go:163-235` |
| `ofdecode` | 输出 JSONL 或控制台摘要，按需脱敏 | `ofdecode/main.go:140-160`、`ofdecode/main.go:238-272` |
| `ofextract` | 只读检查已有协议数据容器 | `ofextract/main.go:65-71` |
| `ofextract` | 从客户端目录提取资源与网络描述符，生成单个协议数据容器 | `ofextract/main.go:73-106`、`ofextract/main.go:111-252` |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| `openfield` 不解析客户端资源，不从客户端目录生成协议数据 | 启动期只调用 `protocoldata.Load()` 解码内置容器（`openfield/main.go:140-160`），生成由 `ofextract` 完成（`ofextract/main.go:88-106`） |
| `openfield` 不实现 HTTP 与 TCP 监听本身 | 只把 `dispatchSrv.Start`、`gameTCP.Start`、`logTCP.Start` 交给 `startService`（`openfield/main.go:113-129`） |
| `openfield` 不直接按静态表名读取游戏表 | 只调用 `gamedata.LoadProtocolData(data)` 整体加载（`openfield/main.go:155`） |
| `ofdecode` 不读取实时网络数据，也不解码非 OverField 帧格式的流 | 只调用 `pcapreader.ReadTCPSegments` 读已有文件（`ofdecode/main.go:97`），按固定帧格式推进 `pos`（`ofdecode/main.go:188-233`） |
| `ofextract` 不写入客户端目录 | 客户端目录只作为输入（`ofextract/main.go:2-6`），写出目标只有临时目录与 `-protocoldata` 路径（`ofextract/main.go:93-97`、`ofextract/main.go:242-249`） |
| 三个入口都不处理游戏业务逻辑 | 业务回调由 `game.NewEngine` 构造并注入 `netx.NewServer`（`openfield/main.go:105-111`），`cmd/` 目录只有三个 `main.go` |
| `openfield` 不在主线程检查版本更新 | 启动后总在独立协程调用 `updatecheck.Check`，开关只决定传入的地址是否可联网，检查失败不改变启动流程（`openfield/main.go:102-102`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/config` | 由 `config.Load` 提供 `*config.Config` | `openfield/main.go:41`、`internal/config/config.go:260-276` |
| `internal/store` | `store.Open` 按 `cfg.Storage` 打开句柄，主函数退出时关闭 | `openfield/main.go:74-84` |
| `internal/game` | `game.NewEngine` 构造引擎，`engine.SetTables` 注入静态表 | `openfield/main.go:105-106` |
| `internal/dispatch` | `NewTokenStore` 与 `NewServer` 构造 HTTP Dispatch | `openfield/main.go:104`、`openfield/main.go:109` |
| `internal/netx` | `NewServer` 构造两个 TCP 网关，`SetDebug` 切换全量报文日志 | `openfield/main.go:46`、`openfield/main.go:110-111` |
| `internal/console` | `console.NewWithLanguage` 按 `cfg.Console.Language` 构造控制台，与 `cons.Run` 在同一上下文内运行 | `openfield/main.go:131-132` |
| `internal/updatecheck` | 把由开关决定的地址与注入版本传给 `updatecheck.Check` | `openfield/main.go:102-102`、`internal/config/config.go:36-39` |
| `protocoldata` | `Load` / `Decode` / `Inspect` / `Build` / `ClientDataVersion` 分别对应读取、解码、审阅、生成与版本摘要 | `openfield/main.go:146`、`ofdecode/main.go:55`、`ofextract/main.go:66`、`ofextract/main.go:235`、`ofextract/main.go:238` |
| `pkg/pcapreader` | `ReadTCPSegments` 与 `ReassembleStream` 提供分段与流重组 | `ofdecode/main.go:97`、`ofdecode/main.go:131` |
| `pkg/unityfs`、`pkg/il2cppproto` | 清单解析、资源包读取与 C# 网络描述符提取 | `ofextract/main.go:112-161`、`ofextract/main.go:210` |
| `internal/protocol` | `LoadRegistryBytes` / `LoadRegistry` / `DecodePacketHead` / `DecodeBody` / `MarshalJSON` | `openfield/main.go:151`、`ofdecode/main.go:59`、`ofdecode/main.go:61`、`ofdecode/main.go:193`、`ofdecode/main.go:204`、`ofdecode/main.go:220` |

## 2. 核心数据结构与持久化

### 2.1 `openfield` 运行期对象

| 变量 | 类型 | 用途 | 行号 |
| --- | --- | --- | --- |
| `cfgPath` | `*string` | `-config` 的取值，传给 `config.Load` | 36、40 |
| `debugFlag` | `*bool` | `-debug` 的取值，与 `cfg.Log.Debug` 取或 | 37、44 |
| `cfg` | `*config.Config` | 全部运行时配置 | 40 |
| `reg` | `*protocol.Registry` | 协议注册表，注入 Engine 与两个网关 | 67、89、94-95 |
| `tables` | `*gamedata.Tables` | 静态表，注入 `engine.SetTables` | 67、90 |
| `st` | `Store`（`internal/store/store.go:126`） | 存储句柄，主函数退出时 `Close` | 72、82 |
| `engine` | `*game.Engine` | 业务引擎，同时作为两个 `netx.Server` 的 Handler | 89、94-95 |
| `readTimeout` | `time.Duration` | 由 `cfg.Gateway.ReadTimeoutSeconds` 乘 `time.Second` 得到 | 92 |
| `wg` | `sync.WaitGroup` | 计数三个服务协程 | 97、99、101 |
| `startService` | `func(string, func(context.Context) error)` | 统一启动服务并在出错时调用 `stop()` | 98-107 |
| `updatecheck.Check` | `func(context.Context, string, string, Logger)` | 在独立协程中按传入地址检查一次更新，只写日志 | 96-100 |

### 2.2 `ofdecode` 运行期对象

`DecodedRecord` 定义于 `ofdecode/main.go:29-42`

| 字段 | 类型 | JSON 键 | 行号 |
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

其他运行期对象

| 变量 | 类型 | 用途 | 行号 |
| --- | --- | --- | --- |
| `streams` | `map[pcapreader.StreamKey][]pcapreader.TCPSegment` | 按四元组分组的单向流 | 100-113 |
| `allRecords` | `[]DecodedRecord` | 跨流汇总并按 `Timestamp` 排序 | 116、127、130-132 |
| `tsMap` | `[]struct{ endOff int; ts time.Time }` | 由分段累计偏移查分段时间戳 | 159-169、171-178 |
| `buf` | `[]byte` | 单流重组后的连续字节 | 158、164 |
| `pos` | `int` | 当前帧起点，成功解码后推进到 `bodyEnd` | 181、182、227 |

### 2.3 `ofextract` 运行期对象

`bundleSpec` 定义于 `ofextract/main.go:27-30`，字段为 `subdir string` 与 `match func(assetPath string) bool`

`targetSpecs` 定义于 `ofextract/main.go:35-54`

| `subdir` | 匹配前缀 | 行号 |
| --- | --- | --- |
| `pb` | `Assets/ResBundle/XLuaScripts/` | 35-39 |
| `config` | `Assets/ResBundle/Config/` | 41-45 |
| `tables` | `Assets/Development/Excel/Scripts/PBStaticConfigure/ResBundle/PBStaticConfigure/` | 47-51 |

其他运行期对象

| 变量 | 类型 | 用途 | 行号 |
| --- | --- | --- | --- |
| `rawDir` | `string` | `os.MkdirTemp("", "ofextract-")` 返回的临时目录 | 87 |
| `seenBundles` | `map[int32]string` | `BundleID` 到目标 `subdir` 的映射 | 119-127 |
| `total` | `int` | 写出的 TextAsset 计数，写入 `extract_meta.txt` | 129、153、161-163 |
| `meta` | `string` | 包版本与清单版本摘要 | 161-163 |

### 2.4 持久化

| 事实 | 依据 |
| --- | --- |
| 三个入口的 flag、配置、注册表、静态表、流分段与记录均为进程内变量 | `openfield/main.go:37-41`、`openfield/main.go:68`、`ofdecode/main.go:106`、`ofdecode/main.go:122`、`ofextract/main.go:93` |
| `ofdecode` 的 `-out` 把 `[]DecodedRecord` 逐条写为 JSONL 文件 | `ofdecode/main.go:140-153` |
| `ofextract` 的 `-protocoldata` 把容器写到目标路径，中间目录在 `run` 返回时删除 | `ofextract/main.go:88-106`、`ofextract/main.go:234-251` |
| `openfield` 在 `cfg.Log.Dir` 非空时写 `openfield.log`，滚动参数来自 `cfg.Log` | `openfield/main.go:52-66` |
| `openfield` 的存储句柄来自 `store.Open`，后端由 `cfg.Storage.DSN` 指定 | `openfield/main.go:74-84`、`internal/config/config.go:225-231` |
| 内置协议数据容器是只读输入，启动期只解码不生成 | `openfield/main.go:146-158`、`ofdecode/main.go:54-61` |

## 3. 协议与入口清单

### 3.1 `openfield` 命令行参数

| flag | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-config` | `string` | `./configs/config.yaml` | YAML 配置路径，传给 `config.Load`（`main.go:37`、`main.go:41`） |
| `-debug` | `bool` | `false` | 与 `cfg.Log.Debug` 取或，为真时调用 `netx.SetDebug(true)`（`main.go:38`、`main.go:45-47`） |

共 2 个 `flag` 调用，分别位于 `main.go:37` 与 `main.go:38`，`flag.Parse()` 位于 `main.go:39`

### 3.2 `ofdecode` 命令行参数

| flag | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-desc` | `string` | `./protocoldata/tables.gz` | 协议数据容器或裸 `net_full_descriptor_set.bytes` 路径，传给 `loadRegistry`（`main.go:65`、`main.go:75`） |
| `-list-opcodes` | `bool` | `false` | 打印全部 `MsgID` 到 ProtoName 的映射后返回（`main.go:66`、`main.go:80-87`） |
| `-pcap` | `string` | `""` | Wireshark `.pcapng` 或 `.pcap` 路径；为空且未指定 `-list-opcodes` 时终止（`main.go:67`、`main.go:93-95`） |
| `-port` | `int` | `11001` | 目标游戏 TCP 端口，`0` 表示按端口不筛选（`main.go:68`、`main.go:108-110`） |
| `-host` | `string` | `""` | 目标游戏 TCP 的 IP 过滤条件，空串表示按 IP 不筛选（`main.go:69`、`main.go:111-113`） |
| `-out` | `string` | `""` | JSONL 输出路径；空串时输出控制台摘要（`main.go:71`、`main.go:140-160`） |
| `-redact` | `bool` | `false` | 解码结果中对认证令牌、密码与反作弊字段脱敏（`main.go:72`、`main.go:224-226`） |

共 7 个 `flag` 调用，分别位于 `main.go:65`、`main.go:66`、`main.go:67`、`main.go:68`、`main.go:69`、`main.go:71`、`main.go:72`，`flag.Parse()` 位于 `main.go:73`

### 3.3 `ofextract` 命令行参数

| flag | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-client` | `string` | `""` | 含 `launcher_Data` 的本地客户端目录；非 inspect 模式下为空时终止（`main.go:57`、`main.go:73-75`） |
| `-protocoldata` | `string` | `./protocoldata/tables.gz` | 协议数据容器的写出路径；为空时终止（`main.go:58`、`main.go:76-78`） |
| `-inspect` | `string` | `""` | 以只读 JSON 形式打印已有容器后返回，不读取客户端目录（`main.go:59`、`main.go:62-71`） |

共 3 个 `flag` 调用，分别位于 `main.go:57`、`main.go:58`、`main.go:59`，`flag.Parse()` 位于 `main.go:60`

### 3.4 调用形式与退出行为

| 二进制 | 调用形式 | 正常结束 | 提前终止或返回 |
| --- | --- | --- | --- |
| `openfield` | `go run ./cmd/openfield [-config <path>] [-debug]` | `<-ctx.Done()` 后 `wg.Wait()`（`openfield/main.go:134-137`） | `config.Load`、`store.Open` 或 `loadStaticData` 失败时 `log.Fatalf`（`openfield/main.go:41-44`、`openfield/main.go:81-83`、`openfield/main.go:146-158`） |
| `ofdecode` | `go run ./cmd/ofdecode [-list-opcodes] [-pcap <path>] [-desc <path>] [-port <n>] [-host <ip>] [-out <path>] [-redact]` | `-list-opcodes` 打印后 `return`（`ofdecode/main.go:86`）；解码后输出结果（`ofdecode/main.go:140-160`） | `loadRegistry` 失败时 `log.Fatalf`（`ofdecode/main.go:75-78`）；未给出 `-pcap` 时 `log.Fatal`（`ofdecode/main.go:93-95`） |
| `ofextract` | `go run ./cmd/ofextract [-inspect <path>]`，或 `go run ./cmd/ofextract -client <dir> -protocoldata <path>` | `-inspect` 打印后 `return`（`ofextract/main.go:65-71`）；`run` 成功返回（`ofextract/main.go:80-83`） | 缺 `-client` 或 `-protocoldata` 时 `log.Fatal`（`ofextract/main.go:73-78`）；`run` 出错时 `log.Fatalf`（`ofextract/main.go:80-83`） |

### 3.5 协议入口

| 二进制 | 协议入口 | 依据 |
| --- | --- | --- |
| `openfield` | 无硬编码 `MsgID`；`reg` 注入 `game.NewEngine` 与两个 `netx.NewServer`，启动日志打印 `len(reg.ByMsgID)` | `openfield/main.go:86-88`、`openfield/main.go:105`、`openfield/main.go:110-111` |
| `ofdecode` | 无硬编码 `MsgID`；`reg.SortedOpcodes()` 列出映射，`DecodePacketHead` 与 `DecodeBody` 按帧解析 | `ofdecode/main.go:81-85`、`ofdecode/main.go:193`、`ofdecode/main.go:204` |
| `ofextract` | 无协议入口；只提取 `net_full_descriptor_set.bytes` 供容器使用 | `ofextract/main.go:203-229` |

## 4. 配置表依赖

### 4.1 `openfield` 的 YAML 配置

`config.Load` 从 `Default()` 起步：路径为空或文件不存在时返回默认配置；YAML 解析错误返回错误，由 `openfield/main.go:41-44` 的 `log.Fatalf` 终止（`internal/config/config.go:260-276`）

| 配置项 | 默认值 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `log.debug` | `false` | 与 `-debug` 取或后调用 `netx.SetDebug(true)`（`openfield/main.go:45-47`） | 回退 `Default()`（`internal/config/config.go:243-249`） |
| `log.dir` | `./logs` | 非空时创建目录并写 `openfield.log`（`openfield/main.go:52-66`） | 空串时不写文件（`openfield/main.go:52`）；`MkdirAll` 失败只告警（`openfield/main.go:53-55`） |
| `log.max_size_mb` | `20` | `lumberjack.Logger.MaxSize`（`openfield/main.go:58`） | 回退 `Default()`（`internal/config/config.go:245`） |
| `log.max_backups` | `10` | `MaxBackups`（`openfield/main.go:59`） | 回退 `Default()`（`internal/config/config.go:246`） |
| `log.max_age_days` | `14` | `MaxAge`（`openfield/main.go:60`） | 回退 `Default()`（`internal/config/config.go:247`） |
| `log.compress` | `true` | `Compress`（`openfield/main.go:61`） | 回退 `Default()`（`internal/config/config.go:248`） |
| `storage.driver` | `sqlite` | `store.Open` 的 `Driver`（`openfield/main.go:75`） | 回退 `Default()`（`internal/config/config.go:226`）；`Open` 失败时终止（`openfield/main.go:81-83`） |
| `storage.dsn` | `./data/openfield.db` | `store.Open` 的 `DSN`（`openfield/main.go:76`） | 回退 `Default()`（`internal/config/config.go:227`） |
| `storage.max_open_conns` | `0` | `MaxOpenConns`（`openfield/main.go:77`） | 回退 `Default()`（`internal/config/config.go:228`） |
| `storage.max_idle_conns` | `0` | `MaxIdleConns`（`openfield/main.go:78`） | 回退 `Default()`（`internal/config/config.go:229`） |
| `storage.conn_max_lifetime_seconds` | `3600` | 乘 `time.Second` 得 `ConnMaxLifetime`（`openfield/main.go:79`） | 回退 `Default()`（`internal/config/config.go:230`） |
| `gateway.listen_addr` | `0.0.0.0:11001` | `netx.NewServer("game-tcp", ...)` 的地址（`openfield/main.go:110`） | 回退 `Default()`（`internal/config/config.go:219`） |
| `gateway.log_listen_addr` | `0.0.0.0:21001` | `netx.NewServer("log-tcp", ...)` 的地址（`openfield/main.go:111`）；非空且不等于 `ListenAddr` 时才启动（`openfield/main.go:127-129`） | 空串时跳过 `log-tcp` 启动（`openfield/main.go:127`） |
| `gateway.snappy_threshold_bytes` | `1024` | 传给两个 `netx.NewServer`（`openfield/main.go:110-111`） | 回退 `Default()`（`internal/config/config.go:221`） |
| `gateway.read_timeout_seconds` | `300` | 乘 `time.Second` 得 `readTimeout`（`openfield/main.go:108`） | 回退 `Default()`（`internal/config/config.go:222`） |
| `server.region` | `jp_global_prod` | 启动日志（`openfield/main.go:88`） | 回退 `Default()`（`internal/config/config.go:195`） |
| `server.program_version` / `server.patch_version` | `2026-10-24-12-00-58` / `2026-11-25-17-28-12` | `CurrentVersion()` 拼入启动日志（`openfield/main.go:88`、`internal/config/config.go:281-286`） | `PatchVersion` 为空时 `CurrentVersion()` 只返回 `ProgramVersion`（`internal/config/config.go:282-285`） |
| `dispatch.*` | 见 `internal/config/config.go:202-217` | `cfg` 整体传给 `dispatch.NewServer`（`openfield/main.go:109`） | 回退 `Default()` 的对应字段（`internal/config/config.go:202-217`） |
| `update_check.enabled` | `true` | 默认开启，为真时用内置地址调用 `updatecheck.CheckDefault`（`openfield/main.go:100`） | 显式写 `false` 时用空地址调用 `Check` 并保持静默（`internal/config/config.go:253`） |

版本更新检查在启动日志之后由独立协程执行，日志语种跟随 `console.language`，由 `internal/i18n` 归一化后从 `internal/updatecheck` 自己的中英表中选一侧输出单语：两个检查地址内置在 `internal/updatecheck`，不接受配置；版本未知（`dev` 或空）时无论开关如何都输出一条提示且不发请求；开关关闭且版本已知时保持静默且零外联；开关开启时 `CheckDefault` 先请求内置 API 地址，非 2xx、限流、超时、解析失败或空 tag 都回退到内置发布页地址一次，从最终 URL 的 `/releases/tag/` 段取 tag 且不读正文，最终主机与配置不符或无 tag 段则报错；只取版本号不读 release 内容，回退成功不记中间日志，最终失败只写一条且不影响启动；版本比较用 `golang.org/x/mod/semver` 做语义化版本判定，核心版本按数字比较，预发布段按 semver 规则比较；两个 commit 构建的先后按预发布段字典序判定，不代表真实提交时间，只在核心版本与 beta 计数相同时影响结果

### 4.2 静态数据来源

三个入口源码中没有按静态表名读取的逻辑

| 来源 | 用途 | 缺失时行为 |
| --- | --- | --- |
| 内置容器 `protocoldata/tables.gz` | `protocoldata.Load()` 后取 `NetDescriptors()`，再分别构造注册表与静态表（`openfield/main.go:146-158`） | `Load` 失败时 `log.Fatalf` 并提示运行 `cmd/ofextract`（`openfield/main.go:147-149`）；描述符或表加载失败同样终止（`openfield/main.go:152-158`） |
| 容器中的网络描述符 | `protocol.LoadRegistryBytes(data.NetDescriptors())`（`openfield/main.go:151`）；`ofdecode` 对 `OFPD` 容器走同一路径（`ofdecode/main.go:54-60`） | 解码失败时 `log.Fatalf`（`openfield/main.go:152-154`）；裸描述符走 `protocol.LoadRegistry(path)`（`ofdecode/main.go:61`） |
| `ofextract` 的 `targetSpecs` 资源路径前缀 | 筛选 `pb` / `config` / `tables` 三类 TextAsset（`ofextract/main.go:35-54`、`ofextract/main.go:125-133`） | 单个 bundle 的 `ResolveBundleFile` 失败时打印 WARN 并跳过（`ofextract/main.go:138-142`） |
| `ofextract` 的 `extract_meta.txt` | 记录包版本、清单版本与提取数量，供容器记录来源版本（`ofextract/main.go:164-172`） | `ClientDataVersion(rawDir)` 为空时打印 WARN，容器记录空来源版本（`ofextract/main.go:235-237`） |

`ofdecode` 与 `ofextract` 不读取 YAML 配置：前者只依赖 `-desc` 指向的容器或裸描述符（`ofdecode/main.go:65`、`ofdecode/main.go:75`），后者只依赖 `-client` 与 `-protocoldata`（`ofextract/main.go:57-58`、`ofextract/main.go:73-78`）

## 5. 关键调用链与状态机

### 5.1 `openfield` 启动链路：配置加载 → 建 Engine → 起 TCP/HTTP 监听

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `flag.Parse()` 解析 `-config` 与 `-debug` | `openfield/main.go:37-39` |
| 2 | `config.Load(*cfgPath)`，失败则 `log.Fatalf` | `openfield/main.go:41-44` |
| 3 | `cfg.Log.Debug` 与 `*debugFlag` 取或为真时调用 `netx.SetDebug(true)` | `openfield/main.go:45-47` |
| 4 | `cfg.Log.Dir` 非空时 `os.MkdirAll`，随后 `log.SetOutput(io.MultiWriter(os.Stderr, &lumberjack.Logger{...}))` | `openfield/main.go:52-66` |
| 5 | `loadStaticData()`：`protocoldata.Load()` → `protocol.LoadRegistryBytes(data.NetDescriptors())` → `gamedata.LoadProtocolData(data)` | `openfield/main.go:68`、`openfield/main.go:145-160` |
| 6 | `signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`，`defer stop()` | `openfield/main.go:71-72` |
| 7 | `store.Open(ctx, store.Config{...})`，`defer st.Close()` | `openfield/main.go:74-84` |
| 8 | 打印版本与静态数据计数 | `openfield/main.go:86-88` |
| 9 | 按开关算出 `checkURL`，再 `go updatecheck.Check(ctx, checkURL, version, log.Printf)` | `openfield/main.go:102-102` |
| 10 | `tokens := dispatch.NewTokenStore(st)` | `openfield/main.go:104` |
| 11 | `engine := game.NewEngine(cfg, reg, tokens, st)`，`engine.SetTables(tables)` | `openfield/main.go:105-106` |
| 12 | `readTimeout := time.Duration(cfg.Gateway.ReadTimeoutSeconds) * time.Second` | `openfield/main.go:108` |
| 13 | `dispatchSrv := dispatch.NewServer(cfg, tokens)`，构造 HTTP Dispatch | `openfield/main.go:109` |
| 14 | `gameTCP := netx.NewServer("game-tcp", cfg.Gateway.ListenAddr, reg, engine, ...)` | `openfield/main.go:110` |
| 15 | `logTCP := netx.NewServer("log-tcp", cfg.Gateway.LogListenAddr, reg, engine, ...)` | `openfield/main.go:111` |
| 16 | 定义 `wg` 与 `startService`：先 `wg.Add(1)`，再起 goroutine 调用 `fn(ctx)` | `openfield/main.go:113-123` |
| 17 | `startService("dispatch", dispatchSrv.Start)` 与 `startService("game-tcp", gameTCP.Start)` | `openfield/main.go:126-127` |
| 18 | `cfg.Gateway.LogListenAddr != "" && cfg.Gateway.LogListenAddr != cfg.Gateway.ListenAddr` 时启动 `logTCP.Start` | `openfield/main.go:128-130` |
| 19 | `console.NewWithLanguage(engine, cfg.Console.Language)`，`go cons.Run(ctx, os.Stdin, os.Stdout, stop)` | `openfield/main.go:132-133` |
| 20 | `<-ctx.Done()` → 打印关闭日志 → `wg.Wait()` → 打印完成日志 | `openfield/main.go:135-138` |

```mermaid
graph TD
    cli_flags[flag.Parse 解析 config 与 debug] --> cfg_load[config.Load 加载 YAML]
    cfg_load --> static_load[loadStaticData 读取内置容器]
    static_load --> store_open[store.Open 打开存储]
    store_open --> engine_new[game.NewEngine 构造引擎]
    engine_new --> dispatch_new[dispatch.NewServer 构造 HTTP Dispatch]
    engine_new --> game_tcp_new[netx.NewServer game-tcp 构造游戏网关]
    engine_new --> log_tcp_new[netx.NewServer log-tcp 构造日志网关]
    dispatch_new --> dispatch_start[startService dispatchSrv.Start]
    game_tcp_new --> game_start[startService gameTCP.Start]
    log_tcp_new --> log_start[startService logTCP.Start 条件启动]
    dispatch_start --> shutdown_wait[ctx.Done 后 wg.Wait]
    game_start --> shutdown_wait
    log_start --> shutdown_wait
```

### 5.2 `openfield` 退出链路

| 触发条件 | 动作 | 源码位置 |
| --- | --- | --- |
| `os.Interrupt` 或 `syscall.SIGTERM` | `signal.NotifyContext` 取消 `ctx` | `openfield/main.go:71` |
| 任一服务的 `fn(ctx)` 返回错误 | 打印 `[%s] exited with error` 并调用 `stop()` | `openfield/main.go:118-121` |
| 控制台调用传入的 `stop` | 取消同一个 `ctx` | `openfield/main.go:131-132` |
| `ctx.Done()` 关闭 | 打印 `[openfield] shutting down...`，`wg.Wait()` 后打印 `[openfield] stopped cleanly` | `openfield/main.go:134-137` |
| 主函数返回 | `defer st.Close()` 先于 `defer stop()` 执行 | `openfield/main.go:72`、`openfield/main.go:84` |

### 5.3 `ofdecode` 解码链路

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `loadRegistry(*descPath)` 读文件；前 4 字节为 `OFPD` 时 `protocoldata.Decode` + `LoadRegistryBytes`，否则 `protocol.LoadRegistry(path)` | `ofdecode/main.go:49-62`、`ofdecode/main.go:75-78` |
| 2 | `-list-opcodes` 为真时 `reg.SortedOpcodes()` 打印映射并 `return` | `ofdecode/main.go:80-87` |
| 3 | `-pcap` 为空时 `log.Fatal` | `ofdecode/main.go:93-95` |
| 4 | `pcapreader.ReadTCPSegments(*pcapPath)` 读取载荷分段 | `ofdecode/main.go:97-101` |
| 5 | 按 `-port` 与 `-host` 过滤，按 `pcapreader.StreamKey` 分组 | `ofdecode/main.go:106-120` |
| 6 | 按源端口或源 IP 判定方向 `C->S` 或 `S->C` | `ofdecode/main.go:123-130` |
| 7 | `pcapreader.ReassembleStream(segList)` 后逐流调用 `decodeOverFieldStream` | `ofdecode/main.go:131-133` |
| 8 | 拼接 `buf` 与 `tsMap`，循环读 2 字节大端 `headLen`，解码帧头与载荷并构造记录 | `ofdecode/main.go:163-235` |
| 9 | `sort.SliceStable(allRecords, ...)` 按 `Timestamp` 排序 | `ofdecode/main.go:136-138` |
| 10 | `-out` 非空时 `os.Create` + `json.NewEncoder` 写 JSONL；否则逐条打印摘要 | `ofdecode/main.go:140-160` |

`decodeOverFieldStream` 的分支

| 条件 | 处理 | 源码位置 |
| --- | --- | --- |
| `headLen == 0`、`headLen > 4096` 或 `pos+2+headLen > len(buf)` | `break`，该流后续字节不再解析 | `ofdecode/main.go:189-192` |
| `reg.DecodePacketHead` 返回错误 | `break` | `ofdecode/main.go:193-196` |
| `bodyEnd > len(buf)` | `break` | `ofdecode/main.go:197-201` |
| `reg.DecodeBody` 返回 `decErr` | 填 `Error`，`RawHex` 取载荷前 128 字节 | `ofdecode/main.go:204`、`ofdecode/main.go:216-218` |
| 解码成功且 `msg != nil` | `protocol.MarshalJSON(msg)` 写入 `Body`，`-redact` 为真时再脱敏 | `ofdecode/main.go:219-228` |
| 解码成功且 `msg == nil` | `RawHex` 存 `plainBytes` 的十六进制 | `ofdecode/main.go:229-231` |

### 5.4 `ofextract` 生成链路

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `flag.Parse()`；`-inspect` 非空时 `protocoldata.Inspect` 打印后返回 | `ofextract/main.go:56-71` |
| 2 | 校验 `-client` 与 `-protocoldata` 非空 | `ofextract/main.go:73-78` |
| 3 | `run()` 调 `os.MkdirTemp("", "ofextract-")`，`defer os.RemoveAll(rawDir)` | `ofextract/main.go:88-97` |
| 4 | `extractAssets()`：`unityfs.FindLatestManifest` → `ParseYooManifest` → 按 `targetSpecs` 填 `seenBundles` | `ofextract/main.go:111-133` |
| 5 | 遍历 `seenBundles`：`ResolveBundleFile` → `ExtractTextAssets` → `assetFileName` → `os.WriteFile` | `ofextract/main.go:135-162` |
| 6 | 写 `extract_meta.txt` | `ofextract/main.go:164-172` |
| 7 | `extractNetworkDescriptors()`：`il2cppproto.ExtractNetworkDescriptorSet` → `proto.Marshal` → 写 `pb/net_full_descriptor_set.bytes` | `ofextract/main.go:203-229` |
| 8 | `writeContainer()`：`protocoldata.ClientDataVersion` 检查 → `protocoldata.Build` → 建父目录 → `os.WriteFile(targetPath, ...)` | `ofextract/main.go:231-252` |

`assetFileName` 的扩展名规则

| `subdir` | 条件 | 结果 | 行号 |
| --- | --- | --- | --- |
| `tables` | 名字不以 `.bytes` 结尾 | 补 `.bytes` | 175-178 |
| `pb` | 名字无点且以 `_set` 结尾 | 补 `.bytes` | 179-183 |
| `pb` | 名字无点且不以 `_set` 结尾 | 补 `.lua.txt` | 179-185 |
| `config` | 名字无点且首字节为 `{` 或 `[` | 补 `.json` | 186-190 |
| `config` | 名字无点且首字节非 `{` / `[` | 补 `.bytes` | 186-192 |
| 其他 | 上述条件均不满足 | 原样返回 | 194 |

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 对象 | 运行协程 | 说明 | 源码位置 |
| --- | --- | --- | --- |
| `dispatchSrv.Start`、`gameTCP.Start`、`logTCP.Start` | `startService` 各起一个 goroutine | 每个服务 `wg.Add(1)` 并在返回时 `defer wg.Done()` | `openfield/main.go:113-129` |
| `cons.Run` | 独立 goroutine | 共享 `ctx` 与 `stop` | `openfield/main.go:132-133` |
| `updatecheck.Check` | 独立 goroutine，启动后总是运行 | 共享 `ctx`，只写日志且不计入 `wg`；开关通过传入空地址关闭联网 | `openfield/main.go:102-102` |
| `signal.NotifyContext` | 源码未显示协程细节 | 捕获 `os.Interrupt` 与 `syscall.SIGTERM`，返回 `ctx` 与 `stop` | `openfield/main.go:71-72` |
| `decodeOverFieldStream` | `main` 协程内逐流调用 | 单流字节顺序处理，`pos = bodyEnd` 单调推进 | `ofdecode/main.go:123-133`、`ofdecode/main.go:187-233` |
| `run` 及各提取步骤 | `main` 协程内顺序调用 | `extractAssets`、`extractNetworkDescriptors`、`writeContainer` 依次返回 | `ofextract/main.go:99-105` |

三个入口源码中未出现 `sync.Mutex` 或 `sync.RWMutex` 的加锁语句，同步原语只有 `sync.WaitGroup`（`openfield/main.go:113、99、101`）与 `signal.NotifyContext` 返回的 `stop`（`openfield/main.go:71`）

### 6.2 锁顺序

**无**：三个入口源码中没有成对加锁路径，因此不存在锁顺序

### 6.3 不变量

| 不变量 | 实现方式 | 源码位置 |
| --- | --- | --- |
| 服务协程全部返回前主函数不退出 | `<-ctx.Done()` 后 `wg.Wait()` | `openfield/main.go:134-137` |
| `log-tcp` 只在地址非空且不同于 `game-tcp` 地址时启动 | 启动前做两项比较 | `openfield/main.go:127-129` |
| 任一服务出错会取消全部服务的上下文 | `startService` 内调用 `stop()` | `openfield/main.go:114-123` |
| 两个 TCP 网关共享同一个 `engine` 与 `reg` | 构造时传入同一变量 | `openfield/main.go:105-111` |
| 解码记录按 `Timestamp` 字符串稳定排序 | `sort.SliceStable` | `ofdecode/main.go:136-138` |
| 帧解析失败时该流不再继续推进 | 三处 `break` 均直接退出循环 | `ofdecode/main.go:191`、`ofdecode/main.go:195`、`ofdecode/main.go:200` |
| 容器写出前父目录已存在 | `dir` 非空且不为 `.` 时 `os.MkdirAll` | `ofextract/main.go:242-246` |
| `run` 返回时临时目录已删除 | `defer os.RemoveAll(rawDir)` | `ofextract/main.go:93-97` |

待确认：`streams` 与 `seenBundles` 均为 map，遍历顺序未固定（`ofdecode/main.go:123`、`ofextract/main.go:136`）；解码结果已按 `Timestamp` 稳定排序（`ofdecode/main.go:136-138`），容器字节是否受 `seenBundles` 遍历顺序影响尚未确定

待确认：`lookupTS` 在 `off` 不小于任何 `endOff` 时返回 `time.Time{}`（`ofdecode/main.go:177-184`），该分支在正常帧循环中的可达性尚未核对

待确认：`redactMap` 只递归 `map[string]any` 与 `[]any` 中的 map 元素（`ofdecode/main.go:261-270`），其他容器类型的脱敏范围尚未核对

## 7. 关联测试与验收命令

`cmd/openfield`、`cmd/ofdecode`、`cmd/ofextract` 各只有一个 `main.go`，未见 `_test.go` 文件；下表列出验证三个入口输入输出的相邻包测试

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestContainerRoundTrip` | 容器构建与解码往返（`protocoldata/protocoldata_test.go:20`） | `go test ./protocoldata -run TestContainerRoundTrip -count=1` |
| `TestDecodeRejectsCorruption` | 损坏容器被拒绝（`protocoldata/protocoldata_test.go:96`） | `go test ./protocoldata -run TestDecodeRejectsCorruption -count=1` |
| `TestBundledDataContainsRequiredSections` | 内置容器包含必需 section（`protocoldata/protocoldata_test.go:144`） | `go test ./protocoldata -run TestBundledDataContainsRequiredSections -count=1` |
| `TestLoadProtocolDataBuildsIndexes` | `gamedata.LoadProtocolData` 建索引（`protocoldata/protocoldata_test.go:179`） | `go test ./protocoldata -run TestLoadProtocolDataBuildsIndexes -count=1` |
| `TestConsoleHelpGiveAndQuit` | 控制台 help / give / quit，对应 `cons.Run` 的退出路径（`internal/console/console_test.go:138`、`openfield/main.go:131-132`） | `go test ./internal/console -run TestConsoleHelpGiveAndQuit -count=1` |
| `TestConsolePhotoQuotaReset` | 控制台照片配额重置命令（`internal/console/console_test.go:230`） | `go test ./internal/console -run TestConsolePhotoQuotaReset -count=1` |
| `TestCompare` | `0.1.4-beta5-gabc1234`、`0.1.0`、`1.0.9` vs `1.0.10` 等语义化版本比较与非法输入（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestCompare -count=1` |
| `TestFetchUsesOneRequestAndParsesTag` | `httptest` 本地假服务验证一次请求与 `tag_name` 解析（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestFetchUsesOneRequestAndParsesTag -count=1` |
| `TestCheckSkipsRequestForDevVersion` | `dev` 版本不发请求且只提示自行检查更新（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestCheckSkipsRequestForDevVersion -count=1` |
| `TestFetchTagFromReleasePage` | 本地假服务验证 302 后取 tag、无 tag 重定向与空 tag 报错（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestFetchTagFromReleasePage -count=1` |
| `TestFetchTagFromReleasePageRejectsDifferentHost` | 最终地址主机与配置不符时报错（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestFetchTagFromReleasePageRejectsDifferentHost -count=1` |
| `TestCheckFallsBackAfterAPIThrottled` | API 返回 403 后回退发布页且只写一条新版本日志（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestCheckFallsBackAfterAPIThrottled -count=1` |
| `TestCheckFallsBackAfterAPIConnectionFailure` | API 连接失败后回退发布页（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestCheckFallsBackAfterAPIConnectionFailure -count=1` |
| `TestCheckBothEndpointsFailWritesOneLog` | 两个地址都失败时只写一条日志且启动继续（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestCheckBothEndpointsFailWritesOneLog -count=1` |
| `TestCheckLogLanguage` | `zh-Hans` 输出中文、`en-US` 输出英文、未支持值回落英文（`internal/updatecheck/updatecheck_test.go`） | `go test ./internal/updatecheck -run TestCheckLogLanguage -count=1` |
| `TestResolveLanguage` | `internal/i18n` 的语言解析与旧双语别名回落（`internal/i18n/i18n_test.go`） | `go test ./internal/i18n -run TestResolveLanguage -count=1` |

构建与运行命令

| 命令 | 用途 |
| --- | --- |
| `go build ./cmd/openfield` | 构建主服务端二进制 |
| `go build ./cmd/ofdecode` | 构建 pcap 文件解码工具 |
| `go build ./cmd/ofextract` | 构建客户端资源提取工具 |
| `go run ./cmd/openfield` | 按默认配置启动，README 的启动命令（`README.md:94`） |
| `go run ./cmd/openfield -config ./configs/config.yaml -debug` | 指定 YAML 配置并打开报文日志（`-config` 见 `openfield/main.go:37`，`-debug` 见 `openfield/main.go:38`） |
| `go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"` | 从客户端目录生成容器，README 的提取命令（`README.md:86`） |
| `go run ./cmd/ofextract -inspect ./protocoldata/tables.gz` | 只读检查容器（`ofextract/main.go:59`、`ofextract/main.go:65-71`） |
| `go run ./cmd/ofdecode -list-opcodes` | 列出 `MsgID` 到 ProtoName 的映射（`ofdecode/main.go:66`、`ofdecode/main.go:80-87`） |
| `go run ./cmd/ofdecode -pcap "./data/captures/example.pcapng" -out "./data/captures/example.jsonl"` | 解码 pcap 文件并写 JSONL，README 的排障命令（`README.md:188-191`） |
| `go run ./cmd/ofdecode -desc ./protocoldata/tables.gz -pcap "./data/captures/example.pcapng" -redact` | 显式指定容器并脱敏输出（`-desc` 见 `ofdecode/main.go:65`，`-redact` 见 `ofdecode/main.go:72`） |
| `go test ./cmd/...` | 三个入口包无测试文件，命令用于确认该状态 |
