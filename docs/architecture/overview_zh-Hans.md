# OpenField 架构总览

OpenField 是不修改原客户端的 OverField 兼容服务端，单进程内同时运行启动器兼容层与游戏网关
本文主要介绍分层边界、启停主干与请求数据流。协议号与处理器清单见协议索引，锁与持久化的硬约束见[并发与不变量](concurrency-and-invariants_zh-Hans.md)

## 设计目标

- 不改客户端本体，通过外置 HTTP Dispatch、OAuth 兼容层与 TCP 网关三条入口对接原版客户端
- 传输层与业务层解耦：`internal/netx` 负责拆包、解压与连接生命周期，`internal/game` 负责业务状态机，中间以 `netx.Handler` 接口相接
- 静态游戏表在启动时从外部 OFPD 容器解为只读内存索引，运行期无锁并发读，不回写容器文件
- 持久化收口在 `internal/store` 的 `Store` 接口，业务层不写 SQL 方言，SQLite 与 MySQL 可同构切换
- 高频同步路径不走全局粗锁：场景状态按频道分组，玩家写操作按分片加锁，日志走有界异步队列
- 锁与队列细则见[并发与不变量](concurrency-and-invariants_zh-Hans.md)

## 分层边界

| 层 | 目录 | 负责 | 不负责 |
| --- | --- | --- | --- |
| 命令行装配 | `cmd/openfield` | 解析参数、加载配置、装配各层、并发启动服务、信号退出 | 任何游戏业务逻辑 |
| HTTP Dispatch 与 OAuth | `internal/dispatch` | 启动器接口、登录页回跳白名单、令牌存储、TLS 监听 | TCP 拆包与游戏会话状态 |
| TCP 传输 | `internal/netx` | 长度前缀拆包、Snappy 解压、序号维护、出站队列与连接生命周期 | MsgID 业务路由与静态表加载 |
| 协议注册 | `internal/protocol` | 描述符映射、包头与包体编解码、JSON 与兜底状态回包 | 业务状态机 |
| 游戏业务 | `internal/game` | 登录握手、心跳、场景同步与各业务域处理器 | 帧编解码、SQL 方言、容器解析 |
| 持久化 | `internal/store` | 账号、玩家档案与键值存档的接口与双驱动实现 | 业务时序与密码哈希口径 |
| 静态数据 | `protocoldata`、`internal/gamedata` | 容器只读解码、内存索引构建与查询 | 运行期写回 |
| 配置、权限与控制台 | `internal/config`、`internal/permission`、`internal/console` | 强类型配置、权限树判定与本地及游戏内命令 | 登录认证与协议编解码 |

边界判断口诀：看不出归属时先问状态由谁持有——连接归 `netx`、规则归 `game`、落盘归 `store`、只读表归 `gamedata`

## 组件关系

```mermaid
graph TD
    MAIN[cmd/openfield 装配层] --> DISPATCH[dispatch HTTP 与 OAuth]
    MAIN --> NETX[netx TCP 网关]
    MAIN --> ENGINE[game Engine]
    MAIN --> STORE[store Store 接口]
    DISPATCH --> STORE
    NETX --> PROTOCOL[protocol 注册表]
    NETX --> ENGINE
    ENGINE --> STORE
    ENGINE --> TABLES[gamedata 只读索引]
    CONTAINER[外部 OFPD 容器] --> PROTOCOL
    CONTAINER --> TABLES
```

- 装配层集中持有全部具体实现的引用，其余各层主要依赖接口或只读数据
- `netx` 不反向依赖 `game` 包。`Engine` 以三个回调实现 `netx.Handler` 后注入网关
- 工具链入口 `cmd/ofdecode`、`cmd/ofpack`、`cmd/ofbench` 与主服务端共用协议与容器代码，但不参与运行期链路

## 启动与优雅退出主干

入口为 `cmd/openfield/main.go` 中的 `main` 与 `loadStaticData`，主干分六步：

1. 配置与日志：`config.Load` 读 YAML 并保留默认值。日志经有界异步队列同时写控制台与滚动文件，队列满时阻塞而非丢弃
2. 静态数据预热：`protocoldata.LoadFrom` 解容器，`protocol.LoadRegistryBytes` 建注册表，`gamedata.LoadProtocolData` 建只读索引。任一步失败即退出进程，不回退到空表
3. 存储初始化：`store.Open` 按驱动打开数据库，`permission.New` 建权限管理器并按配置预置初始管理员
4. 引擎装配：`game.NewEngine` 构造引擎并启动场景同步节拍，`engine.SetTables` 注入索引。控制台与游戏内聊天共用同一命令实现
5. 服务并发启动：Dispatch、游戏 TCP 与日志 TCP 经 `startService` 各起一个协程。任一服务报错即触发共享上下文取消，牵连全体退出
6. 信号退出：`signal.NotifyContext` 捕获中断信号。等待全部服务收尾后排空异步日志队列再返回，存储句柄随主函数返回关闭

装配顺序的精简骨架如下，错误处理与共享上下文取消的细节按上文六步执行：

```go
cfg, err := config.Load(*cfgPath)
data, err := protocoldata.LoadFrom(tablesPath)
reg, err := protocol.LoadRegistryBytes(data.NetDescriptors())
tables, err := gamedata.LoadProtocolData(data)
st, err := store.Open(ctx, store.Config{Driver: cfg.Storage.Driver, DSN: cfg.Storage.DSN})
tokens := dispatch.NewTokenStore(st)
engine := game.NewEngine(cfg, reg, tokens, st)
engine.SetTables(tables)
dispatchSrv := dispatch.NewServer(cfg, tokens)
readTimeout := time.Duration(cfg.Gateway.ReadTimeoutSeconds) * time.Second
gameTCP := netx.NewServer("game-tcp", cfg.Gateway.ListenAddr, reg, engine, cfg.Gateway.SnappyThresholdBytes, readTimeout)
go dispatchSrv.Start(ctx)
go gameTCP.Start(ctx)
```

容器路径优先级为命令行参数、配置项、当前目录默认路径
容器缺失时拒绝启动，本地测试需自备与客户端版本匹配的容器

## 四个端口

| 端口 | 服务 | 配置项 | 说明 |
| --- | --- | --- | --- |
| `18881` | HTTP Dispatch | `dispatch.listen_addr` | 启动器登录与公告接口，客户端写死此端口，换端口需前置转发 |
| `443` | OAuth HTTPS | `dispatch.oauth_listen_addr` | WebView 登录窗口回调通道，证书加载失败时仅停用此监听，不影响其余服务 |
| `11001` | 游戏 TCP 网关 | `gateway.listen_addr` | 客户端主连接入口，承载登录与全部业务报文 |
| `21001` | 客户端日志通道 | `gateway.log_listen_addr` | 日志上报入口，配置非空且与主端口不同才启动，为空时整体不监听 |

其余关键配置包括 Snappy 压缩阈值、读超时、场景同步节拍与同屏裁剪半径
默认值在 `internal/config/config.go` 中的 `Default` 定义，YAML 写出的字段覆盖默认值

## 请求数据流

```mermaid
sequenceDiagram
    participant C as 客户端
    participant N as netx 会话
    participant E as Engine
    participant S as Store
    C->>N: TCP 帧
    N->>N: 拆包 校验解压
    N->>E: OnPacket
    E->>E: 拒收闸 认证闸 去重
    E->>S: 读写存档
    S-->>E: 结果
    E->>N: SendRaw 或 SendJSON
    N->>N: 编码 压缩 入队
    N-->>C: 批量刷出
```

- 接入：网关接受连接后，为每条会话起独立读协程。写侧共用一条带缓冲出站队列，慢连接的阻塞限于自身会话，不拖慢场景广播
- 拆包与解压：按大端长度前缀切帧。包头声明需要解压时，先验长度再解码；包头或包体越界即停止该流解析
- 路由前置：`Engine.OnPacket` 依次过会话拒收闸、未认证闸与重放去重闸。登录握手与心跳报文不参与去重
- 分派：通过三道闸后，按消息号进入对应业务处理器。未登记的请求回兜底成功状态，避免客户端界面卡死
- 回包：编码后按阈值决定是否压缩，再非阻塞入队。队列满则关闭该连接。写协程批量刷出，降低系统调用次数
- 例外：移动同步类报文进入场景待同步队列而非立即回包，由节拍循环统一排空。个别通知类报文为只发不回，见模块文档

## 阅读路径

- 进程启停、命令行工具与权限控制台见[命令行与工具](cli-and-tools_zh-Hans.md)
- 配置加载、SQL 表与 `player_kv` 约定见[存储与配置](storage-and-config_zh-Hans.md)
- TCP 帧拆包、HTTP Dispatch/OAuth 与 OFPD 容器见[协议与容器](protocol-and-ofpd_zh-Hans.md)
- 登录握手、引擎分派与场景同屏同步见[核心引擎与同步](game-core_zh-Hans.md)
- 业务子域状态机与设计取舍见[游戏子系统](game-systems_zh-Hans.md)
- 锁顺序与落盘边界见[并发与不变量](concurrency-and-invariants_zh-Hans.md)
