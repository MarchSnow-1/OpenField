# TCP 传输与会话层

> 覆盖源码：`internal/netx/session.go`、`internal/netx/server.go`、`internal/netx/outlog.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-06

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| TCP 帧拆包 | `internal/netx/session.go:358-396` | `readLoop` 先读 2 字节大端 `headLen`，再读 `PacketHead` 与指定长度的载荷 |
| `PacketHead` 编解码 | `internal/netx/session.go:194`、`internal/netx/session.go:382` | 调用 `protocol.Registry.EncodePacketHead` / `DecodePacketHead` |
| Snappy 编解码 | `internal/netx/session.go:179-184`、`internal/netx/session.go:398-418` | 发送侧按阈值压缩，读侧按 `flag` 最低位解压 |
| 序列号 | `internal/netx/session.go:73`、`internal/netx/session.go:186-192` | `seq atomic.Uint32`，递增用 `Add(1)` |
| 连接生命周期 | `internal/netx/session.go:266-324` | `Run`、`Close`、`FlushAndClose` |
| 异步写缓冲 | `internal/netx/session.go:29`、`internal/netx/session.go:67`、`internal/netx/session.go:326-356` | 容量 256 的 `sendCh` 与独立 `writeLoop` 协程 |
| 监听与接入 | `internal/netx/server.go:55-86` | `Server.Start` 接收连接，`serveSession` 复用 `Session.Run` |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责 MsgID 到业务逻辑的路由 | `Session` 只把 `Packet{Head, MsgName, Payload}` 交给 `Handler.OnPacket`（`internal/netx/session.go:423-427`、`internal/netx/server.go:21`） |
| 不负责业务 Protobuf 载荷的生成与解析 | 由 `protocol.Registry.EncodeJSON` / `DecodeBody` 完成（`internal/protocol/registry.go:230-248`、`internal/protocol/registry.go:294-304`），`netx` 仅调用它们（`internal/netx/session.go:172`、`internal/netx/session.go:238`） |
| 不负责玩家业务状态、场景分片与持久化 | `Session` 只保存 `playerID`、`username`、`sceneID`、`channel` 等连接态字段（`internal/netx/session.go:75-79`），读写这些方法见 `internal/netx/session.go:117-150` |
| 不负责 HTTP / OAuth Dispatch | 监听服务在 `internal/netx/server.go:55-79` 只处理 TCP；HTTP 与 OAuth 端口由其他模块提供 |
| 不负责静态游戏表加载 | `Server` 与 `Session` 只接收已构造好的 `*protocol.Registry`（`internal/netx/server.go:31`、`internal/netx/session.go:63`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/protocol` | `netx` 通过注册表取 `ByMsgID` 映射、帧头编解码与载荷编解码；注册表的描述符加载与 MsgID 索引不在此包 | `internal/protocol/registry.go:41-46`、`internal/protocol/registry.go:193-221`、`internal/protocol/registry.go:263-287` |
| `internal/game` | 通过 `Handler` 接口的三个回调解耦；上层把引擎作为 `Handler` 传入 `NewServer` | `internal/netx/server.go:19-23`、`cmd/openfield/main.go:94-95` |

## 2. 核心数据结构与持久化

### 2.1 `Packet`（`internal/netx/session.go:51-55`）

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `Head` | `protocol.PacketHead` | 已解码的帧头 |
| `MsgName` | `string` | 由 `ByMsgID` 查到的消息名，未找到时为 `Unknown_<MsgID>`（`internal/netx/session.go:419-422`） |
| `Payload` | `[]byte` | 解压后的载荷字节 |

### 2.2 `Session`（`internal/netx/session.go:60-80`）

| 分组 | 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- | --- |
| 连接与配置 | `id` | `uint64` | 61 | 由 `Server.nextSessID.Add(1)` 分配（`internal/netx/server.go:75`） |
| 连接与配置 | `conn` | `net.Conn` | 62 | 底层 TCP 连接 |
| 连接与配置 | `reg` | `*protocol.Registry` | 63 | 协议注册表 |
| 连接与配置 | `snappyThreshold` | `int` | 64 | 压缩阈值，`>0` 且载荷长度超过阈值才压缩（`internal/netx/session.go:181`） |
| 连接与配置 | `readTimeout` | `time.Duration` | 65 | `>0` 时每轮读前设置读截止时间（`internal/netx/session.go:364-366`） |
| 写队列与关闭 | `sendCh` | `chan []byte` | 67 | 容量 `sendChanSize = 256`（`internal/netx/session.go:29`、`internal/netx/session.go:97`） |
| 写队列与关闭 | `sendMu` | `sync.RWMutex` | 68 | 入队与关闭通道互斥 |
| 写队列与关闭 | `writeDone` | `chan struct{}` | 69 | 写协程退出信号（`internal/netx/session.go:331`） |
| 写队列与关闭 | `writeStarted` | `atomic.Bool` | 70 | 在 `writeLoop` 内置位（`internal/netx/session.go:330`） |
| 写队列与关闭 | `closeOnce` | `sync.Once` | 71 | 底层关闭动作只执行一次 |
| 写队列与关闭 | `closed` | `atomic.Bool` | 72 | 关闭状态标志 |
| 写队列与关闭 | `seq` | `atomic.Uint32` | 73 | 出站序列号 |
| 绑定状态 | `mu` | `sync.RWMutex` | 75 | 保护以下四个绑定字段 |
| 绑定状态 | `playerID` | `uint32` | 76 | 由 `BindPlayer` 写入（`internal/netx/session.go:117-122`） |
| 绑定状态 | `username` | `string` | 77 | 由 `BindPlayer` 写入 |
| 绑定状态 | `sceneID` | `uint32` | 78 | `NewSession` 初始化为 `9999`（`internal/netx/session.go:99`） |
| 绑定状态 | `channel` | `uint32` | 79 | `NewSession` 初始化为 `1`（`internal/netx/session.go:100`） |

`Session` 共 17 个字段

### 2.3 `Server`（`internal/netx/server.go:28-36`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `tag` | `string` | 29 | 日志标签，见 `internal/netx/server.go:64` |
| `addr` | `string` | 30 | 监听地址 |
| `reg` | `*protocol.Registry` | 31 | 协议注册表 |
| `handler` | `Handler` | 32 | 上层回调 |
| `snappyThreshold` | `int` | 33 | 传给 `NewSession`（`internal/netx/server.go:76`） |
| `readTimeout` | `time.Duration` | 34 | 传给 `NewSession` |
| `nextSessID` | `atomic.Uint64` | 35 | 会话编号分配器（`internal/netx/server.go:75`） |

### 2.4 持久化

**不持久化**

| 事实 | 依据 |
| --- | --- |
| `Session` 由 `NewSession` 在内存中构造 | `internal/netx/session.go:85-102` |
| `Server` 由 `NewServer` 在内存中构造 | `internal/netx/server.go:41-50` |
| 会话内字段的写入入口只有 `BindPlayer`、`SetLocation` 与 `seq` 递增 | `internal/netx/session.go:117-141`、`internal/netx/session.go:191` |
| 源码中未见把会话字段序列化到文件或数据库的路径 | `internal/netx/session.go` 与 `internal/netx/server.go` 全文 |

## 3. 协议与入口清单

### 3.1 帧格式

| 偏移 | 长度 | 内容 | 源码依据 |
| --- | --- | --- | --- |
| `0..1` | 2 字节 | `headLen`，`uint16` 大端，值为 `PacketHead` 字节数 | 写入见 `internal/netx/session.go:206`，读取见 `internal/netx/session.go:367-373` |
| `2 .. 2+headLen-1` | `headLen` 字节 | `PacketHead`，Protobuf 编码 | 写入见 `internal/netx/session.go:194-207`，读取见 `internal/netx/session.go:378-386` |
| 尾部 | `head.BodyLen` 字节 | `Payload`，原始 Protobuf 字节或 Snappy 块 | 写入见 `internal/netx/session.go:205-208`，读取见 `internal/netx/session.go:391-418` |

### 3.2 长度与缓冲边界

| 常量 | 值 | 位置 | 生效点 |
| --- | --- | --- | --- |
| `maxHeadLen` | `4096` | `internal/netx/session.go:27` | `headLen == 0` 或 `> maxHeadLen` 时读循环返回（`internal/netx/session.go:374-377`） |
| `maxBodyLen` | `2 * 1024 * 1024` | `internal/netx/session.go:28` | 读侧校验 `BodyLen`（`internal/netx/session.go:387-390`）、Snappy 声明长度（`internal/netx/session.go:404-408`）与解压后长度（`internal/netx/session.go:414-417`） |
| `sendChanSize` | `256` | `internal/netx/session.go:29` | `sendCh` 容量（`internal/netx/session.go:97`） |
| 写缓冲大小 | `64*1024` | `internal/netx/session.go:332`、`internal/netx/session.go:360` | `bufio.NewWriterSize` / `bufio.NewReaderSize` |
| 批量排空上限 | `32` | `internal/netx/session.go:341` | 写协程每帧后合并写出的队列帧数上限 |

### 3.3 `PacketHead` 字段

字段定义见 `internal/protocol/registry.go:29-36`，读取映射见 `internal/protocol/registry.go:213-220`，写入映射见 `internal/protocol/registry.go:280-286`

| 字段 | 类型 | 单位与含义 | `netx` 中的用法 |
| --- | --- | --- | --- |
| `MsgID` | `uint32` | 消息编号 | 写入来自 `SendRaw` / `SendJSON` 入参（`internal/netx/session.go:157`、`internal/netx/session.go:232`）；读取后查 `ByMsgID` 得 `MsgName`（`internal/netx/session.go:420-422`） |
| `Flag` | `uint32` | 压缩标志位，`flag == 0` 为原始 Protobuf，`flag == 1` 为 Snappy 压缩 | 发送侧阈值触发时置 `1`（`internal/netx/session.go:179-184`）；读侧按 `head.Flag&1 == 1` 判断解压（`internal/netx/session.go:398`） |
| `BodyLen` | `uint32` | 载荷字节数，写入侧取压缩后长度 | 写入取 `uint32(len(wireBody))`（`internal/netx/session.go:197`）；读侧用于分配与读取字节数（`internal/netx/session.go:387-396`） |
| `SeqID` | `uint32` | 出站序列号，无单位 | `1002`、`1004`、`1006`、`1008` 置 `0`，其余取 `s.seq.Add(1)`（`internal/netx/session.go:186-192`） |
| `PacketID` | `uint32` | 包编号，由调用方指定 | 由 `SendRaw` / `SendJSON` 的 `packetID` 入参传入（`internal/netx/session.go:199`、`internal/netx/session.go:232`） |
| `TotalPackCount` | `uint32` | 总包数字段 | 注册表字段存在（`internal/protocol/registry.go:35`），`DecodePacketHead` 会填充（`internal/protocol/registry.go:219`），`netx` 的发送路径未赋值 |

### 3.4 `flag` 取值与读侧分支

| `head.Flag` | 最低位 | 读循环行为 | 依据 |
| --- | --- | --- | --- |
| `0`、`2` | `0` | `plain = bodyBytes` 原样透传 | `internal/netx/session.go:397-398` |
| `1`、`3` | `1` | 先 `snappy.DecodedLen` 预检，再 `snappy.Decode` 并复核长度 | `internal/netx/session.go:398-418`，测试 `internal/netx/session_test.go:154-164` |

`protocol.Registry.DecodeBody` 同样按 `flag&1` 决定是否解压（`internal/protocol/registry.go:232-238`）

### 3.5 公开入口清单

| MsgID | 方法名 | 用途 |
| --- | --- | --- |
| 不限定 | `SetDebug(enabled bool)` | 切换全量报文调试日志（`internal/netx/session.go:37-39`） |
| 不限定 | `DebugEnabled() bool` | 返回调试开关状态（`internal/netx/session.go:44-46`） |
| 不限定 | `NewSession(id, conn, reg, snappyThreshold, readTimeout)` | 构造会话，设置 TCP 保活并初始化队列（`internal/netx/session.go:85-102`） |
| 不限定 | `NewServer(tag, addr, reg, handler, snappyThreshold, readTimeout)` | 构造监听服务（`internal/netx/server.go:41-50`） |
| 不限定 | `SetLanguageRuntime(runtime *i18n.Runtime)` | 注入就绪提示读取的共享运行时语言，传 nil 时回落到 `en-US`（`internal/netx/messages.go:57`） |
| 不限定 | `(*Server).Start(ctx)` | 监听、接收连接并派生会话协程（`internal/netx/server.go:55-79`） |
| 不限定 | `(*Session).Run(handler)` | 启动写协程并执行读循环，回调 `OnConnect` / `OnDisconnect`（`internal/netx/session.go:311-324`） |
| 不限定 | `(*Session).ID()` | 返回连接编号（`internal/netx/session.go:107`） |
| 不限定 | `(*Session).RemoteAddr()` | 返回对端地址字符串（`internal/netx/session.go:112`） |
| 不限定 | `(*Session).BindPlayer(playerID, username)` | 绑定玩家编号与名称（`internal/netx/session.go:117-122`） |
| 不限定 | `(*Session).PlayerInfo()` | 返回玩家编号与名称（`internal/netx/session.go:127-131`） |
| 不限定 | `(*Session).SetLocation(sceneID, channel)` | 更新场景与频道（`internal/netx/session.go:136-141`） |
| 不限定 | `(*Session).Location()` | 返回场景与频道（`internal/netx/session.go:146-150`） |
| 由调用方传入 | `(*Session).SendRaw(msgID, packetID, body)` | 封装原始 Protobuf 帧并异步入队（`internal/netx/session.go:157-159`） |
| `1002`、`1004`、`1006`、`1008` | `(*Session).SendRaw` | 这四类消息的 `seq_id` 置 `0`（`internal/netx/session.go:186-192`） |
| 由调用方传入 | `(*Session).SendJSON(msgID, packetID, v)` | JSON 经描述符编码为 Protobuf 后入队（`internal/netx/session.go:232-261`） |
| `1008`、`1204`、`1206`、`1208`、`2204` | `(*Session).SendJSON` | 非调试模式下跳过业务日志输出（`internal/netx/session.go:244-259`） |
| 不限定 | `(*Session).Close()` | 幂等关闭连接并通知写协程退出（`internal/netx/session.go:266-277`） |
| 不限定 | `(*Session).FlushAndClose(timeout)` | 停止入队并等待已入队帧写出后关闭（`internal/netx/session.go:286-306`） |
| 不限定 | `Handler` 接口 | `OnConnect` / `OnPacket` / `OnDisconnect` 三个回调（`internal/netx/server.go:19-23`） |

## 4. 配置表依赖

**无静态表依赖**

| 事实 | 依据 |
| --- | --- |
| `netx` 不加载静态游戏表，也不读取 外部 OFPD 容器 | `internal/netx` 目录只含三个文件，无表加载代码 |
| MsgID 索引与帧头描述符由 `*protocol.Registry` 提供，经构造函数注入 | `internal/netx/server.go:31`、`internal/netx/server.go:76`、`internal/netx/session.go:63`、`internal/netx/session.go:85` |

运行参数由上层传入，不属于静态表

| 参数 | 来源 | `netx` 内用途 |
| --- | --- | --- |
| `snappyThreshold` | `cmd/openfield/main.go:94-95` 取自 `cfg.Gateway.SnappyThresholdBytes`；配置项见 `internal/config/config.go:162`，默认值 `1024` 见 `internal/config/config.go:210`，示例值见 `configs/config.example.yaml:52` | `>0` 且 `len(body)` 超过阈值时压缩（`internal/netx/session.go:181-184`） |
| `readTimeout` | `cmd/openfield/main.go:92` 由 `cfg.Gateway.ReadTimeoutSeconds` 转为 `time.Duration`；配置项见 `internal/config/config.go:163`，默认值 `300` 见 `internal/config/config.go:211`，示例值见 `configs/config.example.yaml:53` | `>0` 时每轮读前调用 `SetReadDeadline`（`internal/netx/session.go:364-366`） |

## 5. 关键调用链与状态机

### 5.1 连接建立到发送

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `Server.Start` 调用 `net.Listen("tcp", s.addr)`，并起协程等待 `ctx.Done` 后关闭监听器 | `internal/netx/server.go:56-64` |
| 2 | `Accept` 得到连接；`ctx.Err() != nil` 时返回 `nil`，其他错误记日志后继续 | `internal/netx/server.go:67-74` |
| 3 | `nextSessID.Add(1)` 分配编号，`NewSession` 构造会话，`go s.serveSession(sess)` | `internal/netx/server.go:75-77` |
| 4 | `serveSession` 调用 `sess.Run(s.handler)` | `internal/netx/server.go:81-86` |
| 5 | `Run` 回调 `handler.OnConnect`，启动 `writeLoop`，进入 `readLoop`，读循环结束后回调 `OnDisconnect` | `internal/netx/session.go:311-324` |
| 6 | `readLoop` 每轮设置读截止时间，读完 `headLen`、`PacketHead`、`body`，按需解压后调用 `onPacket` | `internal/netx/session.go:363-427` |
| 7 | `onPacket` 闭包调用 `handler.OnPacket(cs, pkt)` | `internal/netx/session.go:316-320` |
| 8 | 上层调用 `SendRaw` / `SendJSON`，经 `sendRawInternal` 编码、压缩、组帧后非阻塞投递到 `sendCh` | `internal/netx/session.go:157-261`、`internal/netx/session.go:161-227` |
| 9 | `writeLoop` 从 `sendCh` 取帧写入 64 KiB 缓冲，附带批量排空最多 32 帧后 `Flush` | `internal/netx/session.go:326-356` |

```mermaid
sequenceDiagram
    participant C as 客户端
    participant S as Server
    participant R as Session 读循环
    participant H as Handler
    participant W as Session 写协程
    C->>S: TCP 连接
    S->>R: Accept 后派生 serveSession 并调用 Run
    R->>H: OnConnect
    C->>R: headLen + PacketHead + Payload
    R->>R: 拆包、长度校验、按 flag 解压
    R->>H: OnPacket(Packet)
    H->>W: SendRaw / SendJSON 投递 sendCh
    W->>C: bw.Write 与 Flush
```

### 5.2 关闭流程

| 触发条件 | 入口 | 行为 |
| --- | --- | --- |
| 读循环正常结束或出错 | `readLoop` 的 `defer s.Close()`（`internal/netx/session.go:359`） | `closeOnce.Do` 内置 `closed`，关闭 `sendCh`，再关闭 `conn`（`internal/netx/session.go:266-277`） |
| 写失败 | `writeLoop` 中 `bw.Write` 或 `bw.Flush` 返回错误（`internal/netx/session.go:334-354`） | 调用 `s.Close()` 后从写协程返回 |
| 上层主动关闭 | `(*Session).Close()` | 同上，`closeOnce` 使重复调用只生效一次 |
| 顶号式优雅关闭 | `(*Session).FlushAndClose(timeout)`（`internal/netx/session.go:286-306`） | 置 `closed` 并关闭 `sendCh`，若 `writeStarted` 为真则等 `writeDone` 或 `timeout`，最后关闭 `conn` |
| 发送队列满 | `sendRawInternal` 的 `select default` 分支（`internal/netx/session.go:222-226`） | 调用 `s.Close()`，返回 `session send queue overflow` |
| 监听器上下文取消 | `Server.Start` 中 `<-ctx.Done()`（`internal/netx/server.go:60-63`） | 关闭监听器，`Accept` 返回错误且 `ctx.Err() != nil` 时 `Start` 返回 `nil`（`internal/netx/server.go:68-71`） |

`FlushAndClose` 的等待细节：`timeout <= 0` 时按 `500 * time.Millisecond` 处理（`internal/netx/session.go:296-298`）；`writeStarted` 未置位时跳过等待（`internal/netx/session.go:299-305`）；写协程通过 `defer close(s.writeDone)` 发出退出信号（`internal/netx/session.go:331`）

```mermaid
stateDiagram-v2
    [*] --> 已连接: NewSession 与 Run
    已连接 --> 读写中: OnConnect 且 writeLoop 启动
    读写中 --> 冲刷中: FlushAndClose
    冲刷中 --> 已关闭: writeDone 或 timeout 到期
    读写中 --> 已关闭: Close（读循环结束 / 写失败 / 队列溢出 / 上层调用）
    已关闭 --> [*]: conn.Close
```

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 方法 | 运行协程 | 并发说明 |
| --- | --- | --- |
| `Server.Start` | 启动方协程 | 单协程 `Accept`，每连接起一个 `serveSession` 协程（`internal/netx/server.go:77`） |
| `Run` / `readLoop` | `serveSession` 协程 | 单会话内读帧按顺序处理 |
| `writeLoop` | `Run` 启动的独立协程（`internal/netx/session.go:315`） | 串行写 `sendCh` 中的帧 |
| `SendRaw` / `SendJSON` | 上层调用方 | 可从多个 goroutine 调用；测试用 8 个发送协程并发验证（`internal/netx/session_test.go:359-380`） |
| `BindPlayer` / `SetLocation` | 上层调用方 | 写锁保护绑定字段（`internal/netx/session.go:118`、`internal/netx/session.go:137`） |
| `PlayerInfo` / `Location` | 上层调用方 | 读锁保护绑定字段（`internal/netx/session.go:128`、`internal/netx/session.go:147`） |
| `Close` / `FlushAndClose` | 上层调用方 | `closeOnce.Do` 包裹关闭动作（`internal/netx/session.go:267`、`internal/netx/session.go:287`） |
| `SetDebug` / `DebugEnabled` | 上层调用方 | `atomic.Bool` 读写（`internal/netx/session.go:32`、`internal/netx/session.go:37-46`） |

### 6.2 锁顺序

| 顺序 | 操作 | 位置 |
| --- | --- | --- |
| 1 | `sendMu.RLock()` → 检查 `closed` → 非阻塞 `select` 投递 `sendCh` → `RUnlock()` | `internal/netx/session.go:213-226` |
| 2 | `sendMu.Lock()` → `closed.Store(true)` → `close(sendCh)` → `Unlock()` | `internal/netx/session.go:271-274`、`internal/netx/session.go:291-294` |
| 3 | `mu.Lock()` / `mu.RLock()` → 读写 `playerID`、`username`、`sceneID`、`channel` → 解锁 | `internal/netx/session.go:117-150` |

`sendMu` 与 `mu` 分别保护写队列与绑定字段，源码中未见两者嵌套持有的路径

### 6.3 标志与原子性

| 状态 | 类型 | 位置 | 置位/读取点 |
| --- | --- | --- | --- |
| `debugLogging` | `atomic.Bool` | `internal/netx/session.go:32` | `SetDebug` / `DebugEnabled`（`internal/netx/session.go:37-46`） |
| `writeStarted` | `atomic.Bool` | `internal/netx/session.go:70` | `writeLoop` 内置位（`internal/netx/session.go:330`），`FlushAndClose` 读取（`internal/netx/session.go:299`） |
| `closed` | `atomic.Bool` | `internal/netx/session.go:72` | 入口检查（`internal/netx/session.go:162`）、锁内二次检查（`internal/netx/session.go:214`）、关闭时置位（`internal/netx/session.go:272`、`internal/netx/session.go:292`） |
| `seq` | `atomic.Uint32` | `internal/netx/session.go:73` | `Add(1)`（`internal/netx/session.go:191`） |
| `nextSessID` | `atomic.Uint64` | `internal/netx/server.go:35` | `Add(1)`（`internal/netx/server.go:75`） |

### 6.4 不变量

| 不变量 | 实现方式 |
| --- | --- |
| `closed` 置位后被观察到的发送不再入队 | 入口检查返回 `net.ErrClosed`（`internal/netx/session.go:162-164`），入队前在 `sendMu.RLock` 内二次检查（`internal/netx/session.go:214-217`） |
| 不向已关闭的 `sendCh` 发送 | 入队与关闭共用 `sendMu`（`internal/netx/session.go:213-226`、`internal/netx/session.go:271-274`） |
| 队列满时不阻塞调用方 | `select default` 分支立即调用 `Close()` 并返回错误（`internal/netx/session.go:218-226`），队列容量见 `internal/netx/session.go:29` |
| 同一会话的 `conn.Close()` 只执行一次 | `closeOnce.Do`（`internal/netx/session.go:267`、`internal/netx/session.go:287`） |
| `writeDone` 只关闭一次 | `defer close(s.writeDone)` 位于唯一的 `writeLoop` 内（`internal/netx/session.go:331`） |
| 会话编号递增分配 | `nextSessID.Add(1)`（`internal/netx/server.go:75`） |
| 非心跳类消息序列号递增 | `s.seq.Add(1)`（`internal/netx/session.go:191`），四类消息例外见 `internal/netx/session.go:186-189` |

`seq` 类型为 `atomic.Uint32`（`internal/netx/session.go:73`），源码中未见针对 `Add(1)` 回绕的显式处理

## 7. 关联测试与验收命令

测试文件：`internal/netx/session_test.go`，包名为 `netx_test`，使用 `net.Pipe()` 构造全双工连接（`internal/netx/session_test.go:1-5`）

### 7.1 测试辅助函数

| 函数 | 行号 | 用途 |
| --- | --- | --- |
| `testRegistry` | 32-43 | 由 `protocoldata.LoadFromEnv()` 与 `protocol.LoadRegistryBytes` 构造注册表 |
| `readFrame` | 48-68 | 按帧格式读取一帧并返回帧头与载荷 |
| `writeFrame` | 73-92 | 按指定 `MsgID`、`flag` 与载荷写入一帧 |
| `collectHandler` / `newCollectHandler` | 97-115 | 收集 `OnConnect` / `OnDisconnect` / `OnPacket` 事件 |
| `serverSessionHandler` / `newServerSessionHandler` | 120-135 | 捕获 `Server` 路径创建的会话用于顶号冲刷断言 |

### 7.2 关键测试函数

| 测试函数 | 行号 | 验证内容 |
| --- | --- | --- |
| `TestReadLoopFlagBitmask` | 142-207 | `flag=1`、`flag=3` 走解压，`flag=0`、`flag=2` 原样透传，断言 `Head.Flag` 与 `Payload` |
| `TestFlushAndCloseDeliversQueuedFrames` | 214-291 | 64 条 `1010` 帧入队后调用 `FlushAndClose(500ms)`，对端按序读完整载荷后读到 `EOF`，并收到 `OnDisconnect` |
| `TestEncodeStatusOKRspOnly` | 298-318 | `EncodeStatusOKRspOnly(1007)` 返回 `1008` 且载荷等于 `EncodeStatusOK(1008)`；`1010`、`1008`、`1400`、`999999` 返回 `false` |
| `TestConcurrentSendAndCloseNoPanic` | 325-411 | 8 个发送协程各发 16 帧、20 轮、两种关闭模式，`recover` 捕获 panic；允许 `net.ErrClosed` 与 `session send queue overflow` |
| `TestServerFlushAndCloseDeliversQueuedFrames` | 418-520 | 真实 TCP 监听触发 `serveSession`，64 帧冲刷后对端读到 `EOF`，`ctx` 取消后 `Start` 返回 |
| `TestSnappyDecodedLengthBombRejected` | 529-602 | uvarint 声明 `0xffffffff` 解压长度的炸弹包导致断连且不投递，合法小压缩包仍可送达 |

共 6 个顶层测试函数

### 7.3 验收命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/netx/ -run TestReadLoopFlagBitmask -v` | 验证 `flag` 位掩码分支 |
| `go test ./internal/netx/ -run TestFlushAndCloseDeliversQueuedFrames -v` | 验证优雅冲刷关闭 |
| `go test ./internal/netx/ -run TestEncodeStatusOKRspOnly -v` | 验证安全兜底范围 |
| `go test ./internal/netx/ -run TestConcurrentSendAndCloseNoPanic -v` | 验证并发发送与关闭 |
| `go test ./internal/netx/ -run TestServerFlushAndCloseDeliversQueuedFrames -v` | 验证 `Server` 路径冲刷 |
| `go test ./internal/netx/ -run TestSnappyDecodedLengthBombRejected -v` | 验证解压长度炸弹拦截 |
| `go test ./internal/netx/ -v` | 运行该包全部测试 |
| `go test ./internal/netx/ -race -v` | 在竞态检测下运行该包全部测试 |

测试用监听地址由系统分配（`internal/netx/session_test.go:425-433`），协议数据来自外部容器描述符（`internal/netx/session_test.go:32-43`），无需外部服务或固定端口

## 8. 默认出站日志范围

`Session.SendJSON` 的默认出站日志不再逐条输出全部响应与通知，规则集中在 `internal/netx/outlog.go`，与 `internal/game/keylog.go` 的入站白名单概念对齐但未引入跨包依赖（`internal/netx/session.go:243-268`、`internal/netx/outlog.go:1-5`）

默认只记录状态码不是 `StatusCode_OK` 的出站，状态码取自已序列化 JSON 的顶层 `status` 字段，不按字符串包含判断，因此嵌套消息里的 `status` 不会误触发日志；错误响应仍输出 body（`internal/netx/outlog.go:111-141`）

关键业务响应与入站 `keyLogMsgIDs` 一一对应，登录 1001/1003 对应 1002/1004，退出 1009 对应 1010，其余按请求编号加一推导；这类响应只输出 `msg` 与 `status` 一行，不拼接 body，避免 73 KB 级载荷重新引入格式化开销（`internal/netx/outlog.go:28-94`）

周期与高频报文显式排除：`1008` 心跳回包、`1016` 场景数据、`1204`/`1206`/`1208` 同步包、`1352` 十秒一次的时间偏移、`2204` 客户端日志回包与 `2308` 场景泛型回包默认不打（`internal/netx/outlog.go:10-26`）

排除规则优先于错误响应，错误响应优先于关键业务响应，例如 `1352` 即使带非 OK 状态也不产生日志；`-debug` 或 `log.debug` 开启时忽略全部规则，包括周期通知在内均输出完整 body（`internal/netx/session.go:245-268`）

相关测试位于 `internal/netx/outlog_test.go`，覆盖非关键正常响应不打、错误响应带状态码、关键业务响应不含 body、周期通知不打与 debug 全量输出

监听成功时的 `[tag] TCP server listening on addr` 就绪提示由 `readyListeningMessage` 在打印时读取 `SetLanguageRuntime` 注入的共享 `i18n.Runtime`，控制台切换语言后随之更新，未注入时回落 `en-US`（`internal/netx/messages.go:50-77`、`cmd/openfield/main.go:56-58`）；会话与协议解析日志保持英文
