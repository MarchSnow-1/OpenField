# OpenField 全局架构

> 覆盖源码：全仓（`cmd/`、`pkg/`、`protocoldata/`、`internal/`）
> 核对基线：`61f2604`
> 最后核对：2026-12-03

## 1. 设计目标

1. 面向 Go 高并发模型设计，采用连接会话层（Session）、场景/频道分片 Actor（Scene Shard）与异步持久层的分层边界，避免全局粗粒度锁竞争
2. 网络传输层与领域逻辑解耦：`internal/netx` 只处理 TCP 帧拆包、Snappy 编解码、序列号与连接生命周期，`internal/protocol` 负责 MsgID 到描述符的映射与 Protobuf 编解码，`internal/game` 按业务域划分并通过显式接口协作
3. 在不修改原版客户端的前提下通过外置 HTTP Dispatch、OAuth 兼容层和 TCP 网关对接，静态游戏表在启动时由仓库内置的 `protocoldata/tables.gz` 解析为只读内存索引以支持无锁并发读取

`internal/protocol` 持有描述符映射与编解码入口（`protocol/registry.go:43`、`registry.go:70`、`registry.go:230`），`switch msgID` 路由表在 `internal/game/engine.go:437-1048`

## 2. 分层边界全景图

| 层 | 目录 / 入口 | 职责 | 不负责 |
| --- | --- | --- | --- |
| 命令行装配 | `cmd/openfield/main.go:35-122`、`cmd/ofdecode`、`cmd/ofextract` | 解析 flag、加载配置、装配各层、并发启动服务、信号退出；三个入口都不处理游戏业务逻辑（`entrypoints_zh-Hans.md:35`、`main.go:22-30`） | 业务处理器、静态表内容生成 |
| HTTP Dispatch / OAuth | `internal/dispatch/server.go` | 31 条 HTTP 路由、OAuth 回跳白名单、`TokenStore`、TLS 证书与本地 443 监听（`dispatch-and-http_zh-Hans.md:126-166`、`:168-198`、`:250-251`） | TCP 帧拆包、读侧 Snappy 解压、会话关闭（`dispatch-and-http_zh-Hans.md:27`） |
| TCP 传输 | `internal/netx/session.go`、`server.go` | 帧头/长度校验、`flag&1` 解压、序列号、会话生命周期、出站队列（`netx_zh-Hans.md:15-17`、`:99-137`、`:250-280`） | MsgID→业务路由、HTTP Dispatch、静态表加载（`netx_zh-Hans.md:27`、`:30-31`） |
| 协议注册 | `internal/protocol/registry.go` | `ByMsgID` 描述符映射、`DecodePacketHead`/`DecodeBody`、`EncodeJSON`/`EncodeStatusOK` 系列（`dispatch-and-http_zh-Hans.md:218-231`） | 业务状态机；`switch msgID` 在 `engine.go:437-1048` |
| 游戏业务 | `internal/game/engine.go` 及各域处理器 | 登录握手、心跳、场景同步与各业务域状态机；`Engine` 实现 `netx.Handler` 三个回调（`engine.go:269`、`:335`、`:366`） | 帧编解码、SQL 方言、静态表加载 |
| 持久化 | `internal/store` | `Store` 接口与 SQLite/MySQL 方言、4 张 SQL 表；上层只依赖接口（`store_zh-Hans.md:11`、`:34-40`） | 业务时序、密码哈希、静态表、玩家状态（`store_zh-Hans.md:24-32`） |
| 静态数据 | `protocoldata`、`internal/gamedata` | 内置容器只读解码、`Tables` 内存索引与 `warm` 预热；`game` 经查询函数读索引（`gamedata-core_zh-Hans.md:34`、`gamedata-world-life_zh-Hans.md:36`） | 运行期写回容器或索引文件（`protocoldata_zh-Hans.md:83`、`:101`） |

```mermaid
graph TD
    cmd_openfield[cmd/openfield main.go 装配] --> dispatch_srv[internal/dispatch HTTP 与 OAuth]
    cmd_openfield --> netx_srv[internal/netx TCP 网关]
    cmd_openfield --> game_engine[internal/game Engine]
    dispatch_srv --> store_pkg[internal/store Store 接口]
    netx_srv --> protocol_reg[internal/protocol Registry]
    netx_srv --> game_engine
    game_engine --> store_pkg
    game_engine --> gamedata_tables[internal/gamedata Tables]
    protocoldata_pkg[protocoldata/tables.gz] --> protocol_reg
    protocoldata_pkg --> gamedata_tables
```

## 3. 进程启动链路

`openfield` 的完整 19 步见 `cmd/entrypoints.md:223-245`。按阶段归并为：

| 阶段 | 动作与源码位置 | 依据 |
| --- | --- | --- |
| 配置加载（步骤 1–4） | `flag.Parse()` → `config.Load(*cfgPath)` → `netx.SetDebug(true)`（条件）→ `log.SetOutput(io.MultiWriter(...))` | `entrypoints_zh-Hans.md:227-230`；`main.go:36-65` |
| 静态表预热（步骤 5） | `loadStaticData()`：`protocoldata.Load()` → `protocol.LoadRegistryBytes(data.NetDescriptors())` → `gamedata.LoadProtocolData(data)`；启动期只解码，数据先由 `cmd/ofextract` 写入 `protocoldata/tables.gz` | `entrypoints_zh-Hans.md:231`；`main.go:67`、`:124-144`；`protocoldata_zh-Hans.md:98-101` |
| Engine 构造（步骤 6–10） | `signal.NotifyContext` → `store.Open` → 打印版本与计数 → `dispatch.NewTokenStore(st)` → `game.NewEngine(cfg, reg, tokens, st)` → `engine.SetTables(tables)` | `entrypoints_zh-Hans.md:232-236`；`main.go:69-90` |
| 监听启动（步骤 11–18） | 计算 `readTimeout`；构造 `dispatchSrv`、`gameTCP`、`logTCP`；`startService` 启动 dispatch / game-tcp，日志 TCP 在地址非空且不同于游戏地址时启动；`console.NewWithLanguage(engine, cfg.Console.Language)` 启动控制台 | `entrypoints_zh-Hans.md:237-244`；`main.go:92-116` |
| 退出（步骤 19） | `<-ctx.Done()` → 关闭日志 → `wg.Wait()` → 完成日志；`defer st.Close()` 先于 `defer stop()` | `entrypoints_zh-Hans.md:245`、`:264-272`；`main.go:118-121` |

## 4. 端口与配置总览

| 端口 | 服务 | 配置项 | 默认值 | 启动位置 | 依据 |
| --- | --- | --- | --- | --- | --- |
| `18881` | HTTP Dispatch | `dispatch.listen_addr` | `0.0.0.0:18881` | `dispatchSrv.Start`（`main.go:109`） | `config_zh-Hans.md:78`；`dispatch-and-http_zh-Hans.md:250` |
| `443` | OAuth HTTPS | `dispatch.oauth_listen_addr` | `0.0.0.0:443` | `dispatchSrv.Start` 内的 `tlsSrv`（`server.go:352-360`、`:387`） | `config_zh-Hans.md:79`；`dispatch-and-http_zh-Hans.md:251` |
| `11001` | 游戏 TCP 网关 | `gateway.listen_addr` | `0.0.0.0:11001` | `netx.NewServer("game-tcp", ...)`（`main.go:94`、`:110`） | `config_zh-Hans.md:100`；`entrypoints_zh-Hans.md:239` |
| `21001` | 日志 TCP 通道 | `gateway.log_listen_addr` | `0.0.0.0:21001` | `netx.NewServer("log-tcp", ...)`，条件启动（`main.go:95`、`:111-113`） | `config_zh-Hans.md:101`；`entrypoints_zh-Hans.md:240`、`:243` |

| 关键配置项 | 值 / 行为 | 依据 |
| --- | --- | --- |
| `gateway.snappy_threshold_bytes` | `1024`，超过阈值时出站置 `flag=1` | `config_zh-Hans.md:102`；`entrypoints_zh-Hans.md:202` |
| `gateway.read_timeout_seconds` | 源码默认 `300`，`configs/config.yaml:44` 与 `config.example.yaml:53` 写 `60`，YAML 覆盖默认值 | `config_zh-Hans.md:103`、`:338` |
| `gateway.scene_sync_tps` | 默认 `20`；`NewEngine` 中 `<=0` 取 `20`、`>60` 钳到 `60` | `config_zh-Hans.md:104`、`:259`、`:342` |
| `storage.driver` / `storage.dsn` | `sqlite` / `./data/openfield.db` | `config_zh-Hans.md:110-114`；`entrypoints_zh-Hans.md:195-199` |
| `server.region` / `server.memorial_mode` | `jp_global_prod` / `true` | `config_zh-Hans.md:67`、`:71` |
| `gameplay.memorial_supply_mail` | 默认 `true`，关闭时不注入全物品补给邮件 | `config_zh-Hans.md:120`、`:258` |

配置字段全集与校验分支见 `internal/config-and-store/config.md`

## 5. 数据流总览

```mermaid
sequenceDiagram
    participant C as Client
    participant N as netx.Session
    participant P as protocol.Registry
    participant E as Engine.OnPacket
    participant S as store.Store
    C->>N: TCP 帧 headLen + PacketHead + Payload
    N->>N: readLoop 长度校验, flag&1 解压
    N->>P: DecodePacketHead 与 ByMsgID 取名
    N->>E: Handler.OnPacket(pkt)
    E->>E: 拒收闸, 认证闸, seqDedup, switch msgID
    E->>S: GetArchiveKV / SetArchiveKV
    S-->>E: QueryRowContext / UPSERT 结果
    E->>N: SendRaw / SendJSON
    N->>N: 编码, 阈值压缩, 非阻塞入 sendCh
    N-->>C: writeLoop 排空并 Flush
```

| 步骤 | 关键函数与行为 | 依据 |
| --- | --- | --- |
| 接入 | `Server.Accept` → `nextSessID.Add(1)` → `NewSession` → `go serveSession` → `sess.Run` | `netx_zh-Hans.md:185-189` |
| 拆包 | 2 字节大端 `headLen`；`maxHeadLen = 4096`、`maxBodyLen = 2*1024*1024`；越界即停止该流解析 | `netx_zh-Hans.md:15`、`:109-115`；`entrypoints_zh-Hans.md:293-294` |
| 解压 | `head.Flag&1 == 1` → `snappy.DecodedLen` 预检 → `snappy.Decode` → 长度复核；`Registry.DecodeBody` 同口径 | `netx_zh-Hans.md:17`、`:130-137`；`dispatch-and-http_zh-Hans.md:226` |
| 路由前置 | `ByMsgID` 未命中记 `Unknown_<MsgID>`；`onPacket` 调 `handler.OnPacket`；`Engine.OnPacket` 依次过拒收闸、认证闸、`CheckAndMark` 去重，再进 `switch msgID` | `netx_zh-Hans.md:47`、`:191`；`engine.go:377-393`、`:423-435` |
| 分派 | 299 个 `case` 覆盖 301 个 opcode，含 `case 1901, 1903, 1905`；委托给 `worldInteract`、`mp`、`photos`、`gomoku` 等子处理器 | `engine.go:437-1048`；`engine-and-login_zh-Hans.md:89` |
| 存储 | `handleSetArchiveInfo` / `handleGetArchiveInfo` 经 `SetArchiveKV` / `GetArchiveKV` 落到单方言 UPSERT 与 `QueryRowContext` | `store_zh-Hans.md:183`、`:249`、`:272-302` |
| 回包 | `SendRaw` / `SendJSON` → `sendRawInternal` 编码、按阈值压缩、组帧；`1002/1004/1006/1008` 的 `seq_id=0`，其余 `seq.Add(1)` | `netx_zh-Hans.md:155-157`、`:192`、`:126` |
| 出站队列 | `sendMu.RLock()` 内非阻塞入 `sendCh`（容量 `256`），满则 `Close()`；`writeLoop` 每轮最多排空 32 帧再 `Flush`；`FlushAndClose` 供顶号/下线使用 | `netx_zh-Hans.md:20`、`:59`、`:113`、`:193`、`:212-223` |

1203 为 fire-and-forget，不回 1204（`scene-and-sync_zh-Hans.md:158`；`engine.go:2072-2074`）；未登记路由的 `Req` 由 `EncodeStatusOKRspOnly` 回相邻 `Rsp`（`engine.go:1036-1047`）

## 6. 模块依赖矩阵

| 模块 | 依赖 | 调用方 / 被依赖 | 依据 |
| --- | --- | --- | --- |
| `cmd/openfield` | `config`、`console`、`dispatch`、`game`、`gamedata`、`netx`、`protocol`、`store`、`protocoldata` | 命令行启动 | `main.go:22-30`；`entrypoints_zh-Hans.md:37-50` |
| `cmd/ofdecode` / `cmd/ofextract` | `pcapreader`、`protocol`、`unityfs`、`il2cppproto`、`protocoldata` | 离线提取与解码 | `entrypoints_zh-Hans.md:37-50`；`pkg_zh-Hans.md:27-34` |
| `internal/config` | `gopkg.in/yaml.v3` | 注入 `dispatch`、`game`、`netx`、`store` | `config_zh-Hans.md:11`、`:34-43` |
| `internal/store` | `config.StorageConfig`；驱动以空白导入注册 | `dispatch`、`game` 只依赖 `Store` 接口 | `store_zh-Hans.md:11`、`:34-40` |
| `internal/protocol` | `protocoldata` 的描述符数据 | `netx` 用于编解码，`game` 用于兜底回包 | `dispatch-and-http_zh-Hans.md:218-231`；`protocoldata_zh-Hans.md:112` |
| `internal/netx` | `internal/protocol` | `game.Engine` 作为 `Handler` 注入；不反向依赖 `game` 包 | `netx_zh-Hans.md:33-38`；`engine.go:269`、`engine.go:335`、`engine.go:366` |
| `internal/dispatch` | `config`、`store.AccountStore` | 由 `main.go` 的 `startService` 启动；控制台调用 `Engine` 的 15 方法接口 | `dispatch-and-http_zh-Hans.md:33-41`；`main.go:109` |
| `internal/game` | `config`、`dispatch`、`gamedata`、`netx`、`protocol`、`store` | `netx.NewServer` 以 `Handler` 持有 `Engine` | `engine.go:27-32`、`:71-97` |
| `internal/gamedata` / `protocoldata` | `protocoldata` 容器 → `gamedata.Tables` → `game` 查询 | `game` 不直接读配置表 | `gamedata-core_zh-Hans.md:34`；`gamedata-world-life_zh-Hans.md:36` |

## 7. 阅读索引

| 架构层 | 分片文档 |
| --- | --- |
| 命令行入口与工具链 | `cmd/entrypoints.md`、`pkg/pkg.md` |
| 配置与持久化 | `internal/config-and-store/config.md`、`internal/config-and-store/store.md` |
| 传输与 HTTP | `internal/netx-and-dispatch/netx.md`、`internal/netx-and-dispatch/dispatch-and-http.md` |
| 静态数据 | `internal/gamedata-and-protocoldata/protocoldata.md`、`gamedata-core_zh-Hans.md`、`gamedata-world-life_zh-Hans.md` |
| 引擎、场景与世界 | `internal/game/engine-and-login.md`、`scene-and-sync_zh-Hans.md`、`world-interact_zh-Hans.md`、`world-dungeon-explore_zh-Hans.md` |
| 角色、经济与成长 | `internal/game/characters-and-equip.md`、`inventory-shop-gacha_zh-Hans.md`、`progression-and-quest_zh-Hans.md`、`activity-and-commerce_zh-Hans.md` |
| 生活、联机与社交 | `internal/game/garden-life-pet.md`、`mp-and-photo_zh-Hans.md`、`social-minigame-and-ability_zh-Hans.md` |
| 协议索引与全局约定 | `00-overview/protocol-index.md`、`00-overview/conventions-and-gotchas.md` |
