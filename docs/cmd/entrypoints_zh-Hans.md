# 命令行入口

> 覆盖源码：`cmd/openfield/main.go`、`cmd/ofdecode/main.go`、`cmd/ofpack/main.go`、`cmd/ofbench/main.go`、`internal/permission/permission.go`、`internal/console/console_permission.go`
> 核对基线：`b1de720`
> 最后核对：2026-12-07

## 1. 模块定位与职责边界

`cmd/` 下的四个入口各做一件事：`openfield` 启动服务端，`ofdecode` 解码抓包，`ofpack` 打包容器，`ofbench` 压测

四个入口都不处理游戏业务规则，业务逻辑放在 `internal/`

### 1.1 入口一览

| 入口 | 职责 |
| --- | --- |
| `openfield` | 读配置、加载容器、装配各层、启动监听、处理信号退出 |
| `ofdecode` | 读 pcap 抓包，用容器或裸描述符解码为 JSONL |
| `ofpack` | 把描述符与行集 JSON 打包成 OFPD 容器 |
| `ofbench` | 用协议注册表模拟客户端做压测 |

### 1.2 边界

| 入口 | 不负责 |
| --- | --- |
| `openfield` | 不解析客户端资源，不生成容器 |
| `ofdecode` | 不修改抓包文件，不写库 |
| `ofpack` | 不读取客户端目录，不认识任何游戏路径 |
| `ofbench` | 不改服务端配置，不校验业务正确性 |

## 2. `openfield` 启动链路

| 步骤 | 动作 | 位置 |
| --- | --- | --- |
| 1 | 解析 `-config`、`-debug`、`-tables` | `main.go` |
| 2 | 加载 YAML 配置并校验 | `internal/config` |
| 3 | 打开存储、初始化权限管理器与日志异步写入 | `internal/store`、`internal/permission`、`internal/asynclog` |
| 4 | 解析容器来源：`-tables` > `server.tables_path` | `main.go` |
| 5 | `protocoldata.LoadFrom(path)` 解码容器 | `protocoldata` |
| 6 | 校验容器格式版本不低于 `MinSupportedFormat` | `main.go` |
| 7 | 编译协议注册表、构建静态表 | `internal/protocol`、`internal/gamedata` |
| 8 | 记录共享协议数据，供无引擎上下文的路径使用 | `internal/game` |
| 9 | 启动 Dispatch HTTP、OAuth HTTPS、游戏 TCP、日志 TCP | `internal/dispatch`、`internal/netx` |
| 10 | 启动控制台、等待信号退出 | `internal/console` |

存储打开后立即调用 `permission.New(st)`，遍历 `cfg.Permission.BootstrapAdminUIDs` 授予 `admin`，单项失败只记录日志（`main.go:113-118`）；控制台经 `NewWithLanguageAndPermissions` 注入该管理器（`main.go:164-168`）

### 2.1 启动失败的行为

| 情况 | 行为 |
| --- | --- |
| 未提供容器 | 单行报错并退出，写明 `-tables` 与 `server.tables_path` |
| 容器不存在或损坏 | 报错包含路径与失败环节 |
| 容器格式低于最低要求 | 拒绝启动并写明最低版本 |
| 描述符或静态表解析失败 | 报错并退出，不回退到任何内置数据 |

启动期错误直接写标准错误后退出，因为异步日志在退出前来不及刷新

## 3. `ofdecode` 用法

| 参数 | 说明 |
| --- | --- |
| `-desc` | 必填，OFPD 容器或裸 `net_full_descriptor_set.bytes` |
| `-pcap` | 抓包文件 |
| `-port` / `-host` | 目标端口与主机过滤 |
| `-out` | 输出 JSONL 路径 |
| `-list-opcodes` | 只打印 MsgID 与消息名映射 |
| `-redact` | 脱敏认证字段 |

## 4. `ofpack` 用法

| 参数 | 说明 |
| --- | --- |
| `-descriptors` | 必填，网络协议 FileDescriptorSet |
| `-cfg-descriptors` | 可选，配置表 FileDescriptorSet |
| `-rows` | 行集目录，文件名即段内表名 |
| `-texts` / `-scene-assets` | 可选行集 JSON |
| `-source-version` | 必填，数据来源版本 |
| `-producer-version` | 生产者版本，缺省 `unknown` |
| `-out` | 必填，容器输出路径 |

## 5. `ofbench` 用法

`ofbench` 需要 `-tables` 指向容器、`-config` 指向被测服务端配置，避免误连默认端口

## 6. 共享约定

| 约定 | 说明 |
| --- | --- |
| 容器来源 | 一律由使用者自备，仓库不提供任何数据 |
| 版本信息 | 容器记录格式版本、生产者版本与来源版本 |
| 退出码 | 启动失败为 1，正常退出为 0 |
| 临时文件 | 放 `.dev/`，不提交 |

## 7. 验收命令

```powershell
$env:GOMEMLIMIT="2GiB"
go vet ./...
go build ./...
go run ./cmd/ofpack -descriptors ./example.bin -rows ./rows -source-version example -out ./example.ofpd
```
