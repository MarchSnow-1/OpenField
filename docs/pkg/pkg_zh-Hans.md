# 公共库

> 覆盖源码：`pkg/pcapreader/pcap.go`、`cmd/ofdecode/main.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-06

## 1. 模块定位与职责边界

`pkg/` 存放可被命令行工具复用的离线处理代码，与 `internal/` 的区别是它不依赖服务端运行时

当前只有 `pcapreader` 一个包

### 1.1 职责划分

| 包 | 职责 |
| --- | --- |
| `pkg/pcapreader` | 读取 pcap / pcapng 抓包，抽出 TCP 段并按连接重组为连续字节块 |

### 1.2 与相邻模块的边界

| 不负责项 | 依据 |
| --- | --- |
| 不解析协议消息 | 解码由 `cmd/ofdecode` 调用 `internal/protocol` 完成 |
| 不识别游戏目录与资源包 | 本仓库不含任何提取客户端资源的代码 |
| 不写回抓包文件 | 只读输入，输出交给调用方 |

## 2. 核心数据结构

### 2.1 抓包记录

| 类型 | 说明 |
| --- | --- |
| `TCPSegment` | 单个 TCP 段的序号、确认号、载荷与端口信息 |
| `StreamKey` | 四元组标识一条连接 |
| `StreamChunk` | 重组后的连续字节块，带有方向与起始序号 |

### 2.2 重建规则

- 段按序号排序后拼接，缺口处切分新块，避免把不连续数据拼成一条流
- 重传与重叠段以先到者为准，重复载荷不会重复输出
- 只处理 TCP，其他协议忽略

## 3. 导出接口

| 函数 | 说明 |
| --- | --- |
| `ReadTCPSegments(path)` | 读取抓包文件并返回全部 TCP 段 |
| `ReassembleStream(segs)` | 把段按连接与方向重组为连续块 |

## 4. 命令行入口

`pkg/` 自身没有入口，由 `cmd/ofdecode` 调用

## 5. 典型调用链

```
ofdecode -pcap capture.pcapng -desc tables.ofpd
  ReadTCPSegments     读出 TCP 段
  ReassembleStream    重组为连续块
  protocol.Registry   按报文头解码
  输出 JSONL
```

## 6. 并发与不变量

- 两个导出函数都是纯函数式的：不共享全局状态，不修改入参
- `ReassembleStream` 对同一输入产生确定输出，便于比对两次结果

## 7. 测试与验收

```powershell
$env:GOMEMLIMIT="2GiB"
go vet ./pkg/...
go build ./...
```

`pcapreader` 当前没有单元测试，改动时用真实抓包做一次解码验证，并确认重组块数与预期一致
