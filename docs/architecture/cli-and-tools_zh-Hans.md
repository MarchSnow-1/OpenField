# 命令行入口与工具

[English](cli-and-tools_en-US.md) | [简体中文](cli-and-tools_zh-Hans.md)

`cmd/openfield` 是主服务端入口，其余工具围绕协议数据容器、抓包解码与性能压测工作

游戏业务规则放在 `internal/`，入口层主要负责参数解析、装配与退出处理

四件工具共用一份数据契约：`ofpack` 生成 OFPD 容器，供其余三者读取

容器格式细节见 [protocol-and-ofpd_zh-Hans.md](protocol-and-ofpd_zh-Hans.md)

## 入口一览

| 入口 | 定位 | 输入 | 输出 |
| --- | --- | --- | --- |
| `cmd/openfield` | 主服务端，用户日常运行的程序 | 配置文件、OFPD 容器 | 监听端口、游戏会话、控制台 |
| `cmd/ofpack` | 中立打包器，把自备数据组装为容器 | 描述符文件、行集 JSON | OFPD 容器文件 |
| `cmd/ofdecode` | 离线解码器，排查协议问题时查看抓包 | 抓包文件、容器或裸描述符 | JSONL 记录或标准输出摘要 |
| `cmd/ofbench` | 可复现压测工具，用自身协议栈模拟客户端 | 被测地址、容器、服务端配置路径 | 双向结构化 JSON 报告 |

下例按打包、启动、解码、压测的顺序串联四件工具的常用参数

压测地址需要与被测服务端配置中的非默认端口保持一致

```powershell
# 1) 打包容器：-descriptors / -source-version / -out 必填
go run ./cmd/ofpack -descriptors ./net-descriptors.bin -cfg-descriptors ./cfg-descriptors.bin -rows ./rows -source-version example -out ./tables.ofpd
# 2) 启动主服务端：-tables 优先于配置，缺省回落 ./tables.ofpd
go run ./cmd/openfield -config ./configs/config.yaml -tables ./tables.ofpd -debug
# 3) 离线查看编号映射，或解码抓包（非列表模式必填 -pcap）
go run ./cmd/ofdecode -desc ./tables.ofpd -list-opcodes
go run ./cmd/ofdecode -desc ./tables.ofpd -pcap ./capture.pcapng -port 11001 -redact -out ./decoded.jsonl
# 4) 压测须显式给出全部必填参数，目标端口须避开源码列出的默认端口
go run ./cmd/ofbench -addr http://127.0.0.1:18882 -gate 127.0.0.1:11002 -config ./configs/config.yaml -tables ./tables.ofpd -password example-password -c 10 -duration 20s -profile capture -out ./bench-out.json
```

## `openfield` 主服务端

启动流程依次为：

1. 加载配置
2. 确定容器来源并校验版本
3. 解码容器，编译注册表与静态表
4. 打开存储并预置管理员
5. 装配各组件
6. 并发启动 HTTP Dispatch、游戏 TCP、日志 TCP（配置了独立日志端口时）与控制台

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-config` | `./configs/config.yaml` | YAML 配置路径，控制台语言写回也以该路径为准 |
| `-debug` | 关闭 | 打开全量报文收发日志，与配置中的调试开关效果一致 |
| `-tables` | 空 | 外部容器路径，优先级高于配置，缺省回落工作目录下的 `./tables.ofpd` |

容器解析按参数、配置、默认路径的顺序回落

三处均未命中时启动失败；解码或版本校验不通过时也会退出，不回退内置数据

管理员预置在打开存储后立即执行：按配置中的预置 UID 逐个授予根节点，单项失败只记录日志，不中断启动

标准库日志经有界异步队列写入控制台与滚动日志文件

队列满时阻塞，退出信号到来时排空后关闭

全部组件由共享上下文托管，任一服务异常退出会带动其余组件一并关闭

更新检查在独立协程执行，失败时记一行日志

以 `bench` 构建标签编译时，会额外启动独立 pprof 监听并打开互斥锁采样

默认构建不包含此监听

部署细节见 [快速上手与部署](../guide/getting-started_zh-Hans.md)

```powershell
go run ./cmd/openfield -config ./configs/config.yaml -tables ./tables.ofpd
```

## `ofdecode` 离线解码

加 `-list-opcodes` 时，工具打印编号与消息名映射后退出

其余情况下读取抓包并逐条还原报文；非列表模式下 `-pcap` 必填

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-desc` | 必填 | OFPD 容器或裸描述符集，由文件头魔数区分来源 |
| `-port` | 11001 | 目标游戏 TCP 端口，填 0 表示不过滤端口 |
| `-host` | 空 | 可选目标主机过滤，与端口条件取交集 |
| `-out` | 空 | JSONL 输出路径，留空时改为标准输出摘要 |
| `-redact` | 关闭 | 递归脱敏令牌、密码与内部上报字段后输出 |

处理管线依次为：

1. 读段
2. 按单向流分组
3. 重组字节流
4. 逐帧解析报文头并还原消息体
5. 按捕获时间排序输出

每条记录含时间、方向、流标识、编号、消息名、序号与正文

单条报文解码失败时，保留错误原因与正文十六进制前缀，不中断整批

帧头损坏或长度越界时停止当前流，其余流继续

抓包文件只读；分享结果前建议开启 `-redact`

```powershell
go run ./cmd/ofdecode -desc ./tables.ofpd -list-opcodes
go run ./cmd/ofdecode -desc ./tables.ofpd -pcap ./capture.pcapng -port 11001 -redact -out ./decoded.jsonl
```

## `ofpack` 打包容器

`ofpack` 的职责限定在容器分段格式，不涉及具体游戏的目录结构、表名或资源路径

数据由使用者自备，工具负责组装与编码

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-descriptors` | 必填 | 网络协议 FileDescriptorSet 文件 |
| `-cfg-descriptors` | 空 | 可选的配置表 FileDescriptorSet 文件 |
| `-rows` | 空 | 行集目录，每个 JSON 须为行数组，文件名去扩展名即段内表名 |
| `-texts`、`-scene-assets` | 空 | 可选文本与场景段 JSON，内容为名字到行数组的对象 |
| `-source-version` | 必填 | 容器头记录的数据来源版本字符串 |
| `-producer-version` | `unknown` | 容器头记录的生产者版本字符串 |
| `-out` | 必填 | 输出路径，父目录不存在时自动创建 |

行集目录无 JSON 文件，或任一文件不是行数组时，打包直接失败，不会静默跳过问题文件

主服务端负责解码容器，生成容器不属于其职责；格式版本与目标不匹配时拒绝启动

```powershell
go run ./cmd/ofpack -descriptors ./net-descriptors.bin -cfg-descriptors ./cfg-descriptors.bin -rows ./rows -source-version example -out ./tables.ofpd
```

## `ofbench` 性能压测

`ofbench` 用自身协议注册表与帧格式模拟真实客户端

流程分三步：先经 HTTP 准备账号并登录，再建 TCP 连接完成校验与玩家登录，然后按行为画像持续发送上行包

后台协程统计全部下行帧，并按编号汇总

账号按前缀加四位序号生成，如 `bench0001@example.com`，与真实用户隔离

为避免经默认端口误连到无关服务，`-addr`、`-gate`、`-password`、`-tables` 与 `-config` 全部必填，不设默认

启动时会按服务端配置核对目标端口

服务端建议以非调试模式运行，并关闭文件日志

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | 必填 | HTTP Dispatch 基地址，如 `http://127.0.0.1:18881` |
| `-gate` | 必填 | 游戏 TCP 网关地址，如 `127.0.0.1:11001` |
| `-password` | 必填 | 压测账号密码，示例统一用 `example-password` |
| `-config` | 必填 | 被测服务端配置路径，用于证明实际在用端口 |
| `-tables` | 必填 | 容器路径，工具本身不内置任何协议数据 |
| `-c` | 10 | 并发虚拟玩家数，另有 `-duration` 时长、`-seed` 种子、`-interval` 节拍覆盖与 `-prepare-only` 只备账号模式 |
| `-profile` | `capture` | 行为画像，`capture` 近似真实分布，`active` 提高移动帧占比测广播扇出 |
| `-pair` | 关闭 | 双客户端配对模式，测移动消息对另一客户端的可见延迟 |
| `-out` | 空 | JSON 报告路径，留空时打印到标准输出 |

报告包含各阶段成败计数、八类错误、登录与双向包及字节速率、按编号流量矩阵和延迟分位数

配对模式另含移动可见延迟

```powershell
go build -o ./ofbench ./cmd/ofbench
./ofbench -addr http://127.0.0.1:18881 -gate 127.0.0.1:11001 -config ./configs/config.yaml -tables ./tables.ofpd -password example-password -c 100 -duration 20s -profile capture -out ./bench-out.json
./ofbench -addr http://127.0.0.1:18881 -gate 127.0.0.1:11001 -config ./configs/config.yaml -tables ./tables.ofpd -password example-password -c 100 -duration 20s -profile active -out ./bench-active.json
```

## `pcapreader` 公共库

这是一个纯 Go 实现的抓包读取与 TCP 流重组包

它不依赖 CGO、libpcap 或本机开发头文件，仅产出字节流、不解析协议

`ofdecode` 建立在这个包之上

| 类型或函数 | 说明 |
| --- | --- |
| `ReadTCPSegments(path)` | 按魔数自动识别 pcapng 与经典 pcap，返回全部带载荷的 IPv4 TCP 段 |
| `ReassembleStream(segs)` | 把同一单向流的段按序号重组为连续块，缺口处切分新块 |
| `TCPSegment` | 捕获时间、两端地址与端口、序号、标志位与载荷 |
| `StreamKey` | 四元组标识一条单向流，分组与方向判定以它为准 |
| `StreamChunk` | 重组后连续字节块及其起始捕获时间 |

重传与重叠段以先到者为准，不重复输出

两个导出函数不共享全局状态，也不修改入参，同一输入得到确定输出，便于比对

抓包只读，不写回；协议解码由调用方完成

## 控制台框架与国际化

命令执行与输入循环解耦：命令函数只收参数并返回文本，单元测试可直接调用执行入口验证行为

终端输入进入原始模式行编辑器，支持 Tab 补全与上下键翻内存历史（默认最多 128 条，退出时不写盘）

管道输入走逐行扫描，不输出控制序列

命令经最小接口操作游戏引擎，接口声明覆盖在线查询、发放、传送、账号、禁言与统计等操作，控制台不持有引擎实现细节

| 命令族 | 内容 |
| --- | --- |
| 观察与发放 | `help`、`ping`、`online`、`tps`、`ls` 分页查静态表、`give` 发放、`tp` 传送、`photo` 重置限额 |
| 账号、语言与权限 | `account` 账号管理、`debug` 报文日志开关、`language` 切语言、`op`、`deop` 与 `perm` 家族 |
| 退出 | `quit` 触发退出回调，聊天控制台中被阻断 |

本地控制台不校验调用者，直接执行命令

游戏内聊天控制台复用同一实例，但逐项校验权限节点

退出与改语言等会改动服务端状态的入口，在聊天侧不可用

聊天侧先由 ChatCommandNode 映射节点并拦截不可用命令，再经 ExecuteAs 在同一分发器上按节点校验后执行

```go
cons := console.NewWithLanguageAndPermissions(engine, rawLanguage, permManager)
node, available := console.ChatCommandNode(line)
if !available {
    return "", nil
}
out, _ := cons.ExecuteAs(ctx, actorUID, line)
fmt.Fprintln(w, out)
```

国际化采用四张同键表、单侧渲染

简体、繁体、日文、英文共用同一键集，占位符一致性由测试断言

渲染只格式化当前语言一侧；缺失键返回键名，以便暴露漏配

语言优先级为：运行时命令大于配置，配置大于回落英文；空串与未支持取值回落英文

切换先改内存并同步共享运行时，再写回启动时使用的配置文件，并保留原注释与其他字段

写回失败时，会话继续使用新语言并告警

同一运行时语言注入网络层、Dispatch 与游戏层

启动横幅与关服提示随切换立即跟随

协议日志与存储排错信息保持英文，便于检索

权限节点名与说明同样按节点标识拼键查表

## 树形权限系统

`internal/permission` 以点分标识成树管理节点

判定从目标节点沿祖先链向上查找，授予父节点即覆盖全部后代

存档只写被授予标识本身，不展开子节点

```text
admin
├── admin.perm（节点与组的增删、检查子树）
├── admin.chat（禁言与解禁）
├── admin.give / .tp / .account 等叶子
help / ping / perm.check（独立根）
```

| 机制 | 实现要点 |
| --- | --- |
| 判定合并 | 直接授予、组授予与隐式默认组先合并为一个集合，逐级命中任一祖先即通过 |
| 持久化 | 授予、到期与组关系写入统一键值存档，不新增表，空集合写空数组 |
| 限时 | 可带到期时间，到期条目读取时过滤、写回时丢弃，永久授予无到期条目 |
| 默认组 | 全体隐式生效，默认给帮助、连通与自查三节点，成员不可移除、组不可删除 |
| 预置根 | 配置预置 UID 启动时授予 `admin`，覆盖全部 `admin.*` 子树 |

历史聊天别名在读写时折算到聊天管理子树；扩展节点注册前，父节点需要先注册

进程内变更持写锁读改写，跨进程不在本包协调

无记录、零编号、未知节点与损坏存档均判定未授权

控制台的 `op` 与 `deop` 管根节点授予撤销

`perm` 家族管树查看、逐玩家检查、节点与组增删

限时参数只接受天时分秒组合，省略即永久

命令细节见 [控制台命令手册](../guide/console-commands_zh-Hans.md)

衔接关系如下：

- `ofpack` 产出容器，供其余三者消费
- `pcapreader` 服务于离线解码
- 控制台与权限系统同时被本地终端和聊天控制台复用

改代码后运行 `npm run check` 验证

存储键约定见 [storage-and-config_zh-Hans.md](storage-and-config_zh-Hans.md)
