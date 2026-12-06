# ofbench 性能压测工具

> 覆盖源码：`cmd/ofbench/main.go`，`cmd/openfield/pprof_bench.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-06

ofbench 是 OpenField 的可复现压测工具，与 `ofdecode` 同属开发工具；它使用项目自身的协议注册表与 TCP 帧格式模拟真实客户端，按近似真实玩家行为分布驱动流量

## 1. 链路与行为画像

每个虚拟玩家先调用 HTTP `/api/register` 准备账号，再调用 `/api/login` 从 `successUrl` 取 `userToken` 与 `uid`，随后建立 TCP 连接发送 `1001 VerifyLoginTokenReq` 并等待 `1002`，发送 `1003 PlayerLoginReq` 并等待 `1004`
登录完成后按画像节拍持续发送上行包，后台读协程持续读取全部下行帧并按 opcode 统计包数与字节数
`capture` 画像按近似真实玩家上行占比采样，`active` 画像把 `1203` 中 `syncType:2` 移动帧比例提高到 60% 至 70% 以测量高活跃广播扇出

## 2. 命令行参数

| 参数 | 默认值 | 含义 |
| --- | --- | --- |
| `-addr` | `http://127.0.0.1:<dispatch-port>` | HTTP Dispatch 基地址 |
| `-gate` | `127.0.0.1:<gate-port>` | 游戏 TCP 网关地址 |
| `-c` | `10` | 并发虚拟玩家数 |
| `-duration` | `30s` | 观测窗口时长 |
| `-profile` | `capture` | 行为画像，取 `capture` 或 `active` |
| `-interval` | `0` | 行为节拍覆盖，0 表示沿用画像的 247ms |
| `-rounds` | `1073741824` | 每连接最大行为轮数 |
| `-prefix` | `bench` | 账号前缀，实际用户名为 `前缀序号@example.com` |
| `-password` | `<example-password>` | 所有压测账号的密码 |
| `-reuse` | `true` | 保留登录状态跨行为轮次 |
| `-prepare` | `true` | 运行前用 HTTP 注册账号 |
| `-seed` | `20261205` | 行为采样随机种子 |
| `-timeout` | `10s` | HTTP 与拨号超时 |
| `-pair` | `false` | 双客户端配对模式 测 1203→1206 移动可见延迟 |
| `-seed` | `20261205` | 行为采样随机种子 |
| `-out` | 空 | JSON 报告输出路径，空则打印到标准输出 |

## 3. 输出字段

| 字段 | 含义 |
| --- | --- |
| `config` | 本次运行参数，含 `profile`、`concurrency`、`seed` |
| `prepare` / `http_login` | 账号准备与 HTTP 登录的成功失败数 |
| `verify` / `player_login` | TCP `1001` 与 `1003` 的成功失败数 |
| `errors` | 认证 网络 拨号 校验 登录 超时 读 编码八类失败计数 |
| `throughput` | 登录每秒与总包每秒 |
| `bidirectional.up_packets_per_sec` | 上行包速率 |
| `bidirectional.down_packets_per_sec` | 下行包速率 |
| `bidirectional.up_bytes_per_sec` | 上行字节速率 |
| `bidirectional.down_bytes_per_sec` | 下行字节速率 |
| `bidirectional.down_packets_per_player_sec` | 每玩家每秒收到的下行包数 |
| `up_opcodes` / `down_opcodes` | 按 opcode 的包数与字节数矩阵 |
| `unsupported_response` | 响应映射不确定而记为不支持的次数 |
| `latency_ms` | 验证 玩家登录 心跳 状态推送 表情的 p50 p95 p99 |
| `latency_ms.movement_visibility` | 双客户端 1203→1206 移动可见延迟分位数 |
| `latency_ms.shop_info` / `treasure_box` | 商店与宝箱请求的往返延迟分位数 |
| `self_resource` | 压测进程自身的 Goroutine 数 堆占用与 GC 次数 |

## 4. 典型用法

```bash
go build -o .dev/perf/ofbench ./cmd/ofbench
.dev/perf/ofbench -c 100 -duration 20s -profile capture -out .dev/perf/runs/capture-100.json
.dev/perf/ofbench -c 100 -duration 20s -profile active -out .dev/perf/runs/active-100.json
```

服务端需以非 `-debug` 模式运行，且配置中 `log.dir` 留空以把日志限制在控制台，避免全量报文日志干扰结果
每档之间停止服务端并删除 `bench.db*` 以保证可比性

## 5. 相关测试与验收命令

| 命令 | 用途 |
| --- | --- |
| `go vet ./cmd/ofbench` | 静态检查 |
| `go build ./cmd/ofbench` | 构建压测工具 |
| `go test -p=1 -count=1 ./...` | 全量测试 |

压测工具自身没有 `_test.go`，其正确性通过真实服务端链路的冒烟运行与报告字段核对验证
