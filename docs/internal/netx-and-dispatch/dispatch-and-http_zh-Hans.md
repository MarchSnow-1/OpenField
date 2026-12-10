# HTTP Dispatch、控制台与协议注册表

> 覆盖源码：`internal/dispatch/server.go`、`internal/dispatch/tls.go`、`internal/console/console.go`、`internal/protocol/registry.go`
> 核对基线：`b1de720`
> 最后核对：2026-12-07

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| HTTP Dispatch 兼容路由 | `internal/dispatch/server.go:411-459` | `registerRoutes` 注册 30 条 `mux.HandleFunc` 与 1 条 `mux.Handle`，覆盖启动校验、公告、HTTPDNS、静态资源与照片路径 |
| PC SDK OAuth 登录页与回跳校验 | `internal/dispatch/server.go:716-826`、`internal/dispatch/server.go:1112-1200` | `handleOAuthPage` 校验 `successUrl` / `cancelUrl`，页面脚本调用 `/api/login`，失败时在页面显示消息，取消需点击按钮 |
| 移动端 QuickSDK v2 兼容路由 | `internal/dispatch/server.go:436-447`、`internal/dispatch/server.go:961-1083` | 6 条登录注册路由、初始化、在线上报与 `/v2/` 兜底 |
| 账号与会话令牌 | `internal/dispatch/server.go:45-323` | `TokenStore` 管理 `UID`、`Username`、`Token`，注入 `store.AccountStore` 时走统一存储 |
| 本地 443 HTTPS 证书 | `internal/dispatch/tls.go:25-94` | 已有证书文件则加载，否则生成自签名 ECDSA 证书并落盘 |
| 交互式控制台 | `internal/console/console.go:164-215` | `Console.Execute` 分派 help、give、online、tp、ls、account、photo、tps、debug、language 与权限命令等入口 |
| 权限树判定 | `internal/permission/permission.go:1-311`、`internal/console/console_permission.go:1-175` | 节点沿父链接继承，`op` / `deop` 把管理员授予写入归档，服务端控制台自身不做权限校验 |
| 动态协议注册表 | `internal/protocol/registry.go:48-377` | 加载 FileDescriptorSet、建立 MsgID 双向索引、编解码 `PacketHead` 与业务载荷 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不负责 TCP 帧拆包、Snappy 读侧解压与会话关闭 | 由 `internal/netx/session.go` 承担，见 `docs/internal/netx-and-dispatch/netx_zh-Hans.md` |
| 不负责 `1001 VerifyLoginTokenReq` 及后续业务逻辑 | TCP 入口在 `internal/game/engine.go:438-439`，令牌校验在 `internal/game/engine.go:1109-1119`，本模块只提供 `ResolveByToken`（`internal/dispatch/server.go:123-140`） |
| 不负责游戏 TCP 与日志 TCP 的监听 | `cmd/openfield/main.go:94-95` 构造 `netx.NewServer`，`cmd/openfield/main.go:110-113` 启动它们 |
| 不负责静态表解析 | `cmd/openfield/main.go:124-143` 的 `loadStaticData` 解码 外部 OFPD 容器，本模块不读取表文件 |
| 不负责账号密码的交互输入 | `Console.Run` 只从 `io.Reader` 读行（`internal/console/console.go:111-122`），`AccountSession` 的签发由 HTTP OAuth 与 `TokenStore` 完成 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/store` | `TokenStore` 通过 `store.AccountStore` 接口读写账号与令牌，不直接打开数据库 | `internal/dispatch/server.go:58`、`internal/dispatch/server.go:86-101`、`cmd/openfield/main.go:72-88` |
| `internal/game` | 控制台通过 18 个方法的 `Target` 接口调用引擎，引擎同时作为 `TokenStore` 的持有者 | `internal/console/console.go:29-50`、`cmd/openfield/main.go:88-89`、`cmd/openfield/main.go:115-116` |
| `internal/permission` | 控制台通过 `PermissionService` 调用授予、撤销与节点列举，服务端控制台自身不做权限校验 | `internal/console/console_permission.go:21-29`、`cmd/openfield/main.go:113-118` |
| `internal/netx` | 控制台的 `debug` 命令调用 `netx.SetDebug` / `netx.DebugEnabled` 切换全局报文日志开关 | `internal/console/console.go:22-23`、`internal/console/console.go:330-349` |
| `internal/protocol` | 注册表由 `cmd/openfield/main.go:135` 构造并注入引擎与两个 TCP 服务，HTTP 路由不直接调用注册表 | `cmd/openfield/main.go:88-95` |
| `protocoldata` | 描述符字节来自 `protocoldata.LoadFrom(tablesPath)` 的 `NetDescriptors()`，注册表不自己解析容器格式 | `cmd/openfield/main.go:175-198` |

## 2. 核心数据结构与持久化

### 2.1 `TokenStore` 与 `AccountSession`

`AccountSession` 定义见 `internal/dispatch/server.go:48-52`，`TokenStore` 定义见 `internal/dispatch/server.go:57-63`

| 结构 | 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- | --- |
| `AccountSession` | `UID` | `uint32` | 49 | 玩家编号；有账号存储时取自 `store.Account`，无存储时由 `nextUID.Add(1)` 分配 |
| `AccountSession` | `Username` | `string` | 50 | 登录名，`IssueOrGet` / `Register` 入参经 `strings.TrimSpace` 处理（`server.go:82`、`server.go:235`） |
| `AccountSession` | `Token` | `string` | 51 | 登录令牌，`randomHex(16)` 生成 32 位十六进制串（`server.go:317-321`） |
| `TokenStore` | `accounts` | `store.AccountStore` | 58 | 非 nil 时优先走统一存储，nil 时只操作内存映射 |
| `TokenStore` | `mu` | `sync.RWMutex` | 59 | 保护 `byUser` 与 `byToken` |
| `TokenStore` | `byUser` | `map[string]*AccountSession` | 60 | 用户名到会话的映射，仅无账号存储路径写入（`server.go:103-117`、`server.go:257-266`） |
| `TokenStore` | `byToken` | `map[string]*AccountSession` | 61 | 令牌到会话的映射，`ResolveByToken` 在存储未命中后读此表（`server.go:133-135`） |
| `TokenStore` | `nextUID` | `atomic.Uint32` | 62 | `NewTokenStore` 置为 `1000000`（`server.go:74`），首次分配得到 `1000001` |

`TokenStore` 共 5 个字段，对外方法为 `IssueOrGet`、`ResolveByToken`、`ResolveByTokenOrSDKUID`、`DeleteAccountByUID`、`AccountExistsByUID`、`ChangePasswordByUID`、`ListAccounts`、`Register`、`Authenticate`（`internal/dispatch/server.go:81-323`）

### 2.2 `Server` 与 `Console`

| 结构 | 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- | --- |
| `Server` | `cfg` | `*config.Config` | 327 | 传入 `NewServer`，供各处理器读取运行配置 |
| `Server` | `tokens` | `*TokenStore` | 328 | 供 OAuth 登录、令牌校验与移动端登录使用 |
| `Server` | `srv` | `*http.Server` | 329 | HTTP 监听实例，地址为 `cfg.Dispatch.ListenAddr`（`server.go:345`） |
| `Server` | `tlsSrv` | `*http.Server` | 330 | 仅当 `cfg.Dispatch.OAuthListenAddr` 非空时构造（`server.go:352-361`） |
| `Console` | `target` | `Target` | 54 | `New(target)` 注入（`console.go:66-77`），18 个方法定义见 `internal/console/console.go:29-50` |
| `Console` | `permissions` | `PermissionService` | 56 | 由 `NewWithLanguageAndPermissions(target, rawLanguage, permissions)` 注入（`console_permission.go:46-48`），4 个方法定义见 `internal/console/console_permission.go:21-29` |

`Console` 的 `Target` 方法：`OnlinePlayers`、`GrantItem`、`GrantAllItems`、`TeleportPlayer`、`TeleportWorld`、`TeleportChannel`、`ListScenes`、`ListCharacters`、`ListItems`、`ResolveScene`、`SearchItems`、`CreateAccount`、`DeleteAccount`、`ChangeAccountPassword`、`ListAccounts`、`GrantCharacters`、`ServerStats`、`ResetPhotoQuota`（`internal/console/console.go:29-50`）

### 2.3 `protocol.Registry` 核心类型

| 类型 | 字段/成员 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- | --- |
| `Registry` | `Files` | `*protoregistry.Files` | 42 | 多轮拓扑注册后的文件描述符集合（`registry.go:91-125`） |
| `Registry` | `ByMsgID` | `map[uint32]protoreflect.MessageDescriptor` | 43 | MsgID 到消息描述符的正向索引 |
| `Registry` | `ByFullName` | `map[protoreflect.FullName]uint32` | 44 | 消息全名到 MsgID 的反向索引 |
| `Registry` | `PacketHeadD` | `protoreflect.MessageDescriptor` | 45 | 名为 `PacketHead` 的帧头描述符，缺失时加载失败（`registry.go:160-162`） |
| `PacketHead` | 6 个 `uint32` 字段 | 见 2.4 | 29-36 | 解码后的 TCP 帧头 |
| `OpcodeEntry` | `MsgID`、`Name`、`FullName` | `uint32`、`string`、`string` | 357-361 | `SortedOpcodes` 返回的排序条目 |

MsgID 索引方式

| 步骤 | 动作 | 源码依据 |
| --- | --- | --- |
| 1 | 遍历 `FileDescriptorSet` 的扩展定义，找名为 `msg_id` 且扩展目标为 `google.protobuf.MessageOptions` 的字段号 | `internal/protocol/registry.go:79-86` |
| 2 | 预注册标准 `descriptor.proto`，再按最多 16 轮拓扑顺序注册其余文件 | `internal/protocol/registry.go:91-125` |
| 3 | 递归遍历全部消息描述符，名为 `PacketHead` 的写入 `PacketHeadD` | `internal/protocol/registry.go:136-158` |
| 4 | 从 `MessageOptions` 的未知字段中按扩展号读 varint，值非 0 时同时写 `ByMsgID[id]` 与 `ByFullName[FullName]` | `internal/protocol/registry.go:143-150`、`internal/protocol/registry.go:166-188` |
| 5 | `SortedOpcodes` 复制 `ByMsgID` 后按 `MsgID` 升序排序，不改动原映射 | `internal/protocol/registry.go:366-377` |

`LoadRegistry(descriptorSetPath)` 读文件后转调 `LoadRegistryBytes`（`registry.go:53-63`）；`LoadRegistryBytes(raw)` 直接解析内存字节（`registry.go:70-164`）

### 2.4 `PacketHead` 字段

字段定义见 `internal/protocol/registry.go:29-36`，解码映射见 `internal/protocol/registry.go:213-220`，编码映射见 `internal/protocol/registry.go:280-285`

| 字段 | 类型 | 描述符字段名 | 含义 | 取值说明 |
| --- | --- | --- | --- | --- |
| `MsgID` | `uint32` | `msg_id` | 消息编号 | 解码后供 `ByMsgID` 查表（`registry.go:239`） |
| `Flag` | `uint32` | `flag` | 载荷形态标志 | 读路径按 `flag&1` 决定是否 Snappy 解压（`registry.go:232`） |
| `BodyLen` | `uint32` | `body_len` | 载荷字节数 | 由 TCP 读侧用于校验与分配，见 `docs/internal/netx-and-dispatch/netx_zh-Hans.md:125` |
| `SeqID` | `uint32` | `seq_id` | 序列号 | 帧头字段之一，本包未对其做递增处理 |
| `PacketID` | `uint32` | `packet_id` | 包编号 | 帧头字段之一，用于请求与响应配对 |
| `TotalPackCount` | `uint32` | `total_pack_count` | 总包数 | `DecodePacketHead` 会填充（`registry.go:219`），编码侧写入该字段（`registry.go:285`） |

`EncodePacketHead` 的 `setU32` 在值为 0 时跳过写入（`registry.go:265-268`），字段类型支持 `Uint32Kind` / `Fixed32Kind` 与 `Int32Kind` / `Sint32Kind` / `Sfixed32Kind`，其余类型不写（`registry.go:273-278`）

### 2.5 持久化

| 对象 | 持久化位置 | 依据 |
| --- | --- | --- |
| `TokenStore`（`accounts != nil`） | `store.AccountStore` 背后的数据库，账号与令牌经 `CreateAccount` / `UpdateAccountToken` / `UpdateAccountPasswordByUID` / `DeleteAccountByUID` 写入 | `internal/dispatch/server.go:86-101`、`internal/dispatch/server.go:196-200`、`internal/dispatch/server.go:245-255` |
| `TokenStore`（`accounts == nil`） | 仅内存映射 `byUser` / `byToken`，进程重启后为空 | `internal/dispatch/server.go:103-117`、`internal/dispatch/server.go:257-266` |
| `Server` / `Console` / `Registry` | 纯内存结构，由构造函数或 `New` 在启动时装配 | `internal/dispatch/server.go:336-363`、`internal/console/console.go:56-61`、`internal/protocol/registry.go:127-131` |
| TLS 证书与私钥 | `cfg.Dispatch.TLSCertFile` / `TLSKeyFile` 均非空且两个文件都存在时加载；否则生成，两个路径均非空时写回文件 | `internal/dispatch/tls.go:26-32`、`internal/dispatch/tls.go:86-91` |
| 照片文件 | `cfg.Dispatch.PhotoDir` 目录，启动 `MkdirAll` | `internal/dispatch/server.go:453-458` |

密码哈希：`hashPassword` 生成 16 字节盐，存为 `salt$hex(sha256(salt + ":" + password))`，`verifyPassword` 用 `subtle.ConstantTimeCompare` 比对（`internal/dispatch/server.go:301-315`）

## 3. 协议与入口清单

### 3.1 HTTP 路由表

`registerRoutes` 共注册 31 条路由，其中 30 条 `mux.HandleFunc`、1 条 `mux.Handle`（`internal/dispatch/server.go:411-459`）；仅 `/api/register` 与 `/api/login` 在处理器首行检查 `r.Method`，其余处理函数未读取 `r.Method`（`internal/dispatch/server.go:829`、`internal/dispatch/server.go:853`）

| Method | Path | 请求字段 | 响应字段 | 用途 |
| --- | --- | --- | --- | --- |
| 未校验 | `/` | 无 | 文本 `OpenField Dispatch OK`，`Content-Type: text/plain; charset=utf-8` | 根路径探活；`r.URL.Path != "/"` 时返回 404（`server.go:461-468`） |
| 未校验 | `/dispatch/client_hot_update` | 表单/查询 `version`、`version2`、`os`、`accountType`；`version` 与 `os` 参与 `resolveClientVersion` | `status`、`message`、`hotOssUrl`、`currentVersion`、`server`、`ssAppId`、`ssServerUrl`、`open_gm`、`open_error_log`、`open_netConnecting_log`、`ipAddress`、`payUrl`、`isTestServer`、`error_log_level`、`server_id`、`open_cs`、`serverTime`（Unix 毫秒） | 热更与区服信息下发（`server.go:470-499`、`server.go:527-551`） |
| 未校验 | `/dispatch/region_info` | 表单/查询 `version`、`os`、`accountType`（用于日志与版本计算） | `status`、`message`、`gate_tcp_ip`、`gate_tcp_port`、`is_server_open`、`text`、`client_log_tcp_ip`、`client_log_tcp_port`、`currentVersion`、`photo_share_cdn_url` | 网关地址与开服状态下发（`server.go:501-520`） |
| 未校验 | `/dispatch/get_login_url_list` | 无 | `data`，元素字段 `loginUrl`、`name` | 登录入口列表；`LoginURLs` 为 nil 时输出空数组（`server.go:603-611`） |
| 未校验 | `/dispatch/get_notice_list` | 无 | `data`（公告条目数组）、`serverTime`（Unix 毫秒） | 公告列表；`Notices` 为 nil 时输出空数组（`server.go:613-622`） |
| 未校验 | `/dispatch/get_notice_url_list` | 无 | `data`（空字符串数组） | 公告图片列表，只含 `data` 键（`server.go:624-628`） |
| 未校验 | `/Packages/ForceUpdateConfig.json` | 无 | `ChannelForceUpdateConfigs`（空数组） | 强更配置兜底，避免 404 触发客户端强更提示（`server.go:630-637`） |
| 未校验 | `/resolve` | 查询 `domain`，为空时用 `example.com` | `host`、`ttl`（`60`）、`ips`、`cip`、`cl`（`[3]`） | HTTPDNS 离线兜底，回显 `domain` 到 `host`（`server.go:639-666`） |
| 未校验 | `/openapi/oauth` | 查询 `successUrl`、`cancelUrl` | HTML 页面，占位符 `__SUCCESS_URL__`、`__CANCEL_URL__`、`__CANCEL_BUTTON__`、`__ALLOW_SUFFIX__` 被替换 | PC SDK OAuth 登录页，失败不自动跳转（`server.go:723-766`） |
| 未校验 | `/open/oauth` | 同 `/openapi/oauth` | 同 `/openapi/oauth` | OAuth 登录页别名，共用 `handleOAuthPage`（`server.go:424-425`） |
| POST，其他方法 405 | `/api/register` | JSON 请求体 `username`、`password` | `success`、`successUrl`；失败时 `success`、`msg` | 创建带密码哈希的账号并下发登录成功 URL（`server.go:828-850`） |
| POST，其他方法 405 | `/api/login` | JSON 请求体 `email`、`username`、`password`；`email` 为空时取 `username` | `success`、`successUrl`；失败时 `success`、`msg` | 校验密码并签发新令牌（`server.go:852-879`） |
| 未校验 | `/loginSuccess.html` | 无 | HTTP 200，空响应体 | 登录成功回调落地页（`server.go:891-893`） |
| 未校验 | `/loginCancel.html` | 无 | HTTP 200，空响应体 | 登录取消回调落地页（`server.go:891-893`） |
| 未校验 | `/userCenter/onlineHeartbeat` | 无 | `status`、`data.needLogout`、`data.needLogoutTip`、`message` | PC SDK 在线心跳（`server.go:895-904`） |
| 未校验 | `/onlineHeartbeat` | 无 | 同 `/userCenter/onlineHeartbeat` | 心跳端点别名（`server.go:430-431`） |
| 未校验 | `/openCenter/checkToken` | 查询 `token`、`userToken`、`authToken`，按顺序取首个非空值 | `status`、`data.valid`、`message`；缺令牌为 `missing token`，未知令牌为 `invalid token` | 令牌有效性查询（`server.go:906-935`） |
| 未校验 | `/openCenter/setGameRoleInfo` | 无（处理器未读取参数） | `code`（`0`） | 角色信息上报确认（`server.go:937-939`） |
| 未校验 | `/sync` | 无 | `status`、`data`（null）、`message`（`role up success`） | 角色信息同步确认（`server.go:941-947`） |
| 未校验 | `/config` | 无 | `code`、`data.server_timestamp`（Unix 毫秒）、`data.sync_batch_size`（`100`）、`data.sync_interval`（`90`）、`msg` | SDK 配置下发（`server.go:949-959`） |
| 未校验 | `/v2/system/init` | 无 | `result`、`data.countryCode`、`data.first_install`、`data.pt_ver.*`、`data.log_tps`、`data.pt_config.trashTime`、`data.reqt_ip`、`error.id`、`error.message` | QuickSDK v2 初始化（`server.go:961-990`） |
| 未校验 | `/v2/user/registerVisitor` | 无（处理器未读取请求字段） | `result`、`data.checkRealName`、`data.auth_token`、`data.user_data.*`、`data.user_data.bindInfo.*`、`error.id`、`error.message`；`isGuest` 为 `"1"`，`bem.isBind` 为 `0` | 游客注册并签发本地令牌，走 `handleMobileSDKLogin(true)`（`server.go:997-1067`） |
| 未校验 | `/v2/user/loginByName` | 无 | 同 `/v2/user/registerVisitor`；`isGuest` 为 `"0"`，`bem.isBind` 为 `1` | 按名登录，走 `handleMobileSDKLogin(false)`（`server.go:441`） |
| 未校验 | `/v2/user/registerByName` | 无 | 同 `/v2/user/loginByName` | 按名注册，共用同一处理函数（`server.go:442`） |
| 未校验 | `/v2/user/register` | 无 | 同 `/v2/user/loginByName` | 注册端点，共用同一处理函数（`server.go:443`） |
| 未校验 | `/v2/user/autoLogin` | 无 | 同 `/v2/user/loginByName` | 自动登录，共用同一处理函数（`server.go:444`） |
| 未校验 | `/v2/user/loginByToken` | 无 | 同 `/v2/user/loginByName` | 令牌登录，共用同一处理函数（`server.go:445`） |
| 未校验 | `/v2/auth/asyUonline` | 无 | `result`、`data`（空数组）、`error.id`、`error.message` | 移动端在线上报确认（`server.go:1069-1078`） |
| 未校验 | `/v2/` | 未被上面精确路由匹配的子路径 | 同 `/v2/auth/asyUonline` | 其余 v2 端点兜底，记日志后返回成功（`server.go:1080-1083`） |
| 未校验 | `/Resources/` | 路径后缀，`http.StripPrefix("/Resources/", fs)` 后交给文件服务 | 静态文件字节 | 资源文件服务；仅 `cfg.Dispatch.ResourcesDir` 非空时挂载（`server.go:449-452`） |
| 未校验 | `/photo/` | 路径后缀；去 `/photo/` 与 `thumb/` 前缀后须为纯数字或数字加 `.webp` | `image/webp` 文件字节；非法文件名 404 | 照片文件服务；仅 `cfg.Dispatch.PhotoDir` 非空时挂载（`server.go:453-458`、`server.go:673-714`） |

两条中间件对所有路由生效：`loggingMiddleware` 记录 method、path 与耗时（`server.go:1090-1096`），`limitRequestBodyMiddleware` 用 `http.MaxBytesReader` 将请求体限制为 `maxRequestBodyBytes = 8 << 20`（`server.go:42`、`server.go:1098-1110`）

`client_hot_update` 与 `region_info` 的 `currentVersion` 由 `resolveClientVersion` 按 `os` 分派：程序版本回显客户端上报的 `version`，patch 版本只在配置值为 `2026-11-25-17-28-12` 时按平台替换，PC 的 `os=0` 与 `accountType=16666` 保留该配置值（`internal/dispatch/server.go:527-551`）

| 平台 | `os` | `accountType` | 程序版本 | 清单 patch 版本 | `currentVersion` |
| --- | --- | --- | --- | --- | --- |
| PC | `0` | `16666` | `2026-10-24-12-00-58` | `2026-11-25-17-28-12` | `2026-10-24-12-00-58_2026-11-25-17-28-12` |
| Android | `1` | `17777` | `2026-10-24-14-26-45` | `2026-11-25-17-28-15` | `2026-10-24-14-26-45_2026-11-25-17-28-15` |
| iOS | `2` | `18888` | `2026-10-24-14-25-51` | `2026-11-25-17-28-26` | `2026-10-24-14-25-51_2026-11-25-17-28-26` |

客户端上报的 `version` 已带下划线时原样返回；未上报 `version` 时走 `cfg.Server.CurrentVersion()`；`os` 不匹配分支或配置 patch 值变化时沿用配置 patch（`internal/dispatch/server.go:527-551`）

`http.Server` 超时设置：`ReadHeaderTimeout = 10s`、`ReadTimeout = 30s`、`WriteTimeout = 60s`、`IdleTimeout = 120s`（`server.go:38-43`、`server.go:344-360`）

### 3.2 OAuth 回调链路与白名单

| 步骤 | 动作 | 源码依据 |
| --- | --- | --- |
| 1 | 客户端访问 `/openapi/oauth`，带查询参数 `successUrl` / `cancelUrl` | `server.go:723-731` |
| 2 | `handleOAuthPage` 对两个参数分别调用 `isTrustedRedirect`，未通过返回 400 `untrusted redirect url` | `server.go:727-735`、`server.go:775-807` |
| 3 | 仅当键为 `successUrl` 且 `isOAuthCallbackHost(raw)` 为真时置 `allowSuffix = "true"` | `server.go:741-743`、`server.go:814-826` |
| 4 | 合法值经 `json.Marshal` 转义后替换页面模板占位符，响应头 `Cache-Control: no-store` | `server.go:744-765` |
| 5 | 页面脚本 `POST /api/login`，请求体为 `{"email": ..., "password": ...}` | `server.go:1166-1171` |
| 6 | `buildLoginSuccessURL` 生成 `/loginSuccess.html?uid=...&username=...&userToken=...&authToken=...&timeleft=-1` | `server.go:881-889` |
| 7 | 成功时页面跳转 `(customSuccess || data.successUrl) + ((isRelative || allowSuffix) ? suffix : '')`；失败时只显示双语化的 `data.msg`，取消跳转只由取消按钮触发 | `server.go:1172-1184` |
| 8 | `cancelUrl` 合法时 `cancelButtonHTML` 渲染取消按钮，点击 `doCancel` 才跳转；未传 `cancelUrl` 时不渲染按钮 | `server.go:1143-1146`、`server.go:1190-1199` |

`successUrl` / `cancelUrl` 白名单规则

| 参数 | 取值形态 | 判定条件 | 处理结果 | 依据 |
| --- | --- | --- | --- | --- |
| 两者 | `strings.TrimSpace` 后为空 | 直接跳过 | 页面占位符取 `""` | `server.go:728-731`、`server.go:751-758` |
| 两者 | 含 `\`、`\r`、`\n`、`\x00` | `isTrustedRedirect` 返回 false | HTTP 400 | `server.go:776-778`、`server.go:732-735` |
| 两者 | 无 scheme 且无 host 的相对路径，且不以 `//` 开头 | 视为本机回调 | 放行；页面按 `isRelative` 追加凭证查询串 | `server.go:783-787`、`server.go:1175-1179` |
| 两者 | 以 `//` 开头的协议相对地址 | `isTrustedRedirect` 返回 false | HTTP 400 | `server.go:784-786` |
| 两者 | 绝对 URL 的 scheme 不是 `http` / `https` | `isTrustedRedirect` 返回 false | HTTP 400 | `server.go:789-791` |
| 两者 | URL 带 `u.User`（userinfo） | `isTrustedRedirect` 返回 false | HTTP 400 | `server.go:792-794` |
| 两者 | 主机为 `localhost`、`127.0.0.1`、`::1` | 主机名小写后精确匹配 | 放行 | `server.go:795-798` |
| 两者 | 主机命中 `TLSExtraHosts` 或 `OAuthCallbackHosts` | `strings.EqualFold(strings.TrimSpace(h), host)` | 放行 | `server.go:799-805` |
| 两者 | 其他主机 | 上述分支均未命中 | HTTP 400 | `server.go:806`、`server.go:732-735` |
| `successUrl` | 主机命中 `OAuthCallbackHosts` | `isOAuthCallbackHost` 为真 | `allowSuffix = "true"`，页面追加密钥查询串 | `server.go:741-743`、`server.go:814-826` |
| `successUrl` | 放行的绝对地址但主机不在 `OAuthCallbackHosts`（例如只在 `TLSExtraHosts`） | `isOAuthCallbackHost` 为假 | `allowSuffix = "false"`，页面丢弃 `data.successUrl` 的 `?` 之后内容 | `server.go:741-743`、`server.go:1173-1179` |
| `cancelUrl` | 任意合法值 | 条件 `key == "successUrl"` 不成立 | 不参与 `allowSuffix` 置位；只用于渲染取消按钮，点击后才跳转 | `server.go:741`、`server.go:1143-1146`、`server.go:1190-1199` |
| 两者 | 任意合法值 | `json.Marshal(raw)` 成功 | 转义后注入页面脚本，按字符串解析 | `server.go:744-750`、`server.go:760-761` |

待确认：`server.go:770` 的注释提到 SDK 回调域名上的白名单路径，但 `isTrustedRedirect`（`server.go:775-807`）只校验主机，未校验路径段

### 3.3 控制台命令入口

| 命令 | 别名 | 参数形式 | 分派目标 | 依据 |
| --- | --- | --- | --- | --- |
| `help` | `?` | `help [cmd]` | 先查 `permissionHelp`，再回落到 `cmdHelp`；子命令查询 `ListScenes` / `ListCharacters` / `ListItems` | `console.go:170-176`、`console.go:210-309` |
| `online` | `list` | 无参数 | `cmdOnline` → `OnlinePlayers` | `console.go:177-178`、`console.go:364-377` |
| `give` | 无 | 旧版道具、类型化道具或类型化角色形式 | `cmdGive` → `GrantItem` / `GrantAllItems` / `OnlinePlayers` / `GrantCharacters` | `console.go:179-180`、`console.go:552-568` |
| `tp` | 无 | `tp world/channel/list ...` | `cmdTeleport` → `ResolveScene`、`TeleportWorld`、`TeleportChannel`、`TeleportPlayer`、`OnlinePlayers` | `console.go:181-182`、`console.go:720-775` |
| `ls` | 无 | `ls <scene\|char\|item> [关键词] [页码]` | `cmdLS` → `ListScenes` / `ListCharacters` / `ListItems`，传入当前控制台语言，每页 20 条 | `console.go:183-184`、`console.go:404-529` |
| `account` | `acc` | `create` / `del` / `change` / `list` 子命令 | `cmdAccount` → `CreateAccount`、`DeleteAccount`、`ChangeAccountPassword`、`ListAccounts` | `console.go:185-186`、`console.go:837-920` |
| `photo` | 无 | `photo reset <uid\|all>` | `cmdPhoto` → `ResetPhotoQuota` | `console.go:187-188`、`console.go:310-328` |
| `op` | 无 | `op <uid>` | `cmdOp` → `Grant` 授予 `admin` 根节点，服务端控制台自身不做权限校验 | `console.go:192-193`、`console_permission.go:53-65` |
| `deop` | 无 | `deop <uid>` | `cmdDeop` → `Revoke` 撤销 `admin` 根节点 | `console.go:194-195`、`console_permission.go:70-82` |
| `perm` | `perms`、`permissions` | `perm [uid]` | `cmdPerm` → 无 uid 时用 `Nodes` 列出树，带 uid 时用 `ListGrants` 列出授予 | `console.go:196-197`、`console_permission.go:89-131` |
| `perm grant` / `perm revoke` | 无 | `perm grant\|revoke <uid> <node>` | `cmdPermNode` → 授予或撤销指定权限节点 | `console_permission.go:142-172` |
| `mute` | 无 | `mute <uid> [time]` | `cmdMute` → 归档禁言，默认 1h，支持 forever | `console.go:198-199`、`console_moderation.go:21-50` |
| `unmute` | 无 | `unmute <uid>` | `cmdUnmute` → 解除归档禁言 | `console.go:200-201`、`console_moderation.go:51-67` |
| `photoreset` | 无 | `photoreset <uid\|all>` | 前置 `reset` 后转 `cmdPhoto` | `console.go:202-203` |
| `tps` | `status` | 无参数 | `cmdTPS` → `ServerStats` | `console.go:204-205`、`console.go:351-362` |
| `debug` | 无 | `debug [on\|off]`，无参切换 | `cmdDebug` → `netx.DebugEnabled` / `netx.SetDebug` | `console.go:206-207`、`console.go:330-349` |
| `language` | `lang` | `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | `cmdLanguage` → 读写 `Console.lang`，成功后经 saver 写回配置，未识别时回落到默认 `en-US` | `console.go:208-209`、`console.go:824-842`、`i18n.go:48` |
| `quit` | `exit`、`stop` | 无参数 | 返回退出标志，由 `Run` 调用 `onQuit` | `console.go:210-211`、`console.go:111-122` |
| 未匹配 | 无 | 任意其他首词 | 返回未知命令提示，退出标志为 false | `console.go:212-213` |

`ls` 的类型别名在 `normalizeLSKind` 中归一，支持 scene/scenes、char/chars/character/characters 与 item/items（`console.go:449-464`）

### 3.4 注册表公开入口

| 方法 | 用途 | 源码依据 |
| --- | --- | --- |
| `LoadRegistry(descriptorSetPath string)` | 从文件读取 `FileDescriptorSet` 后转调 `LoadRegistryBytes` | `registry.go:53-63` |
| `LoadRegistryBytes(raw []byte)` | 解析字节、注册描述符、建立 MsgID 索引并找 `PacketHeadD` | `registry.go:70-164` |
| `(*Registry).DecodePacketHead(headBytes []byte)` | 用动态描述符解出 `PacketHead` 六个字段 | `registry.go:193-221` |
| `(*Registry).EncodePacketHead(head PacketHead)` | 按描述符把 `PacketHead` 编为 Protobuf 字节 | `registry.go:263-287` |
| `(*Registry).DecodeBody(msgID, flag uint32, raw []byte)` | 按 `flag&1` 解压后按 MsgID 解码；未登记 MsgID 返回 `Unknown_<id>` 与解压后原始字节 | `registry.go:230-248` |
| `(*Registry).EncodeJSON(msgID uint32, jsonBytes []byte)` | 按 MsgID 的描述符编码 JSON，使用 `DiscardUnknown` | `registry.go:294-309` |
| `(*Registry).EncodeStatusOK(msgID uint32)` | 为消息构造仅含 `status = StatusCode_OK` 的载荷 | `registry.go:316-333` |
| `(*Registry).EncodeStatusOKRspOnly(reqMsgID uint32)` | 请求名以 `Req` 结尾且相邻 MsgID 以 `Rsp` 结尾时返回响应编号与最小 OK 载荷 | `registry.go:340-352` |
| `(*Registry).SortedOpcodes()` | 返回按 MsgID 升序的 `OpcodeEntry` 列表 | `registry.go:366-377` |
| `MarshalJSON(msg proto.Message)` | 使用原始 proto 字段名、省略未填充字段的紧凑 JSON | `registry.go:253-258` |

## 4. 配置表依赖

### 4.1 静态数据与表

| 表名/文件 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| 外部 OFPD 容器的 `NetDescriptors()` | 无主键，内容为 `FileDescriptorSet` | `protocol.LoadRegistryBytes` 构造 `ByMsgID`、`ByFullName`、`PacketHeadD` | `protocoldata.LoadFrom(tablesPath)` 失败时 `cmd/openfield/main.go:180` 调 `fatalStartup` 退出；缺 `PacketHead` 描述符时 `registry.go:160-162` 返回错误，启动同样终止 |
| 外部 OFPD 容器的 `Item` 表 | 道具 ID | 控制台 `ls item` / `help give` 按当前语言显示与搜索合法道具 | `ListItems` 使用 `LocalizedItemName` 并回退默认名称；`give` 道具形式不查表，直接把 ID 交给 `GrantItem`（`console.go:425-442`、`console.go:541-615`） |
| 场景与角色配置 | 场景或角色 ID | 控制台 `ls scene` / `ls char` 按当前语言显示与搜索，`tp` 经 `ResolveScene` 解析，`give char` 按 `Characters` 表校验角色编号 | `ListScenes` 与 `ListCharacters` 使用本地化查询方法并回退默认名称；`Characters` 表为空时 `give char` 拒绝任一请求编号（`console.go:366-446`、`console.go:620-663`） |
| 照片目录 `PhotoDir` | 文件名（纯数字或数字加 `.webp`） | `/photo/` 路由提供静态图片 | 配置为空时不注册该路由（`server.go:453-458`）；文件名非法或文件不存在返回 404（`server.go:673-694`） |

### 4.2 运行配置字段

默认值取自 `internal/config/config.go:181-206`，读取方为 `internal/dispatch/server.go` 与 `internal/dispatch/tls.go`

| 配置字段 | 默认值 | 读取位置 | 用途 | 为空时行为 |
| --- | --- | --- | --- | --- |
| `Dispatch.ListenAddr` | `0.0.0.0:18881` | `server.go:345` | HTTP 监听地址 | 源码未对空值做分支，直接传给 `http.Server.Addr` |
| `Dispatch.OAuthListenAddr` | `0.0.0.0:443` | `server.go:352-361` | HTTPS OAuth 监听地址 | 空字符串时不构造 `tlsSrv`，不启动 HTTPS |
| `Dispatch.TLSCertFile` / `TLSKeyFile` | `./data/tls/server.crt` / `./data/tls/server.key` | `tls.go:26-32`、`tls.go:86-91` | 证书加载与落盘路径 | 两字段均为空时不落盘，仅在内存生成证书 |
| `Dispatch.TLSExtraHosts` | 未设置 | `tls.go:46-56`、`server.go:799-805` | 证书 SAN 与回跳白名单主机 | 空切片时不追加额外主机 |
| `Dispatch.OAuthCallbackHosts` | 未设置 | `server.go:741-743`、`server.go:820-824` | 决定是否追加密钥查询串 | 空切片时 `allowSuffix` 保持 `false` |
| `Dispatch.PublicGateIP` / `PublicGatePort` | `127.0.0.1` / `11001` | `server.go:472`、`server.go:503`、`server.go:651-654` | 下发网关地址与 HTTPDNS 应答 | `PublicGateIP` 为空时 `/resolve` 回退 `127.0.0.1` |
| `Dispatch.PublicLogIP` / `PublicLogPort` | `127.0.0.1` / `21001` | `server.go:504`、`server.go:515-516` | 下发客户端日志通道地址 | 源码未对空值做分支，原样下发 |
| `Dispatch.ResourceBaseURLs` | `http://127.0.0.1:18881/Resources` | `server.go:473-477` | 组装 `hotOssUrl`，`;` 分隔 | 空切片时 `hotOssUrl` 为空串 |
| `Dispatch.PhotoShareCDNURL` | `http://127.0.0.1:18881/photo` | `server.go:505` | 组装 `photo_share_cdn_url` | 空串时原样下发 |
| `Dispatch.ResourcesDir` | `./data/resources` | `server.go:449-452` | `/Resources/` 静态目录 | 空串时不注册该路由 |
| `Dispatch.PhotoDir` | `./data/photo` | `server.go:453-458` | `/photo/` 静态目录 | 空串时不注册该路由 |
| `Dispatch.Notices` | nil | `server.go:614-617` | `/dispatch/get_notice_list` 的 `data` | nil 时输出空数组 |
| `Dispatch.LoginURLs` | nil | `server.go:604-607` | `/dispatch/get_login_url_list` 的 `data` | nil 时输出空数组 |
| `Dispatch.MobileDefaultAccount` | 未设置 | `server.go:999-1006` | 移动端登录默认账号 | 空串时游客走 `ios_visitor`，其余走 `ios_player` |
| `Server.Region` / `ServerID` / `OpenGM` | `jp_global_prod` / `31000` / `false` | `server.go:485`、`server.go:488`、`server.go:495` | `client_hot_update` 下发字段 | 源码未对空值做分支，原样下发 |
| `Server.ProgramVersion` / `PatchVersion` | `2026-10-24-12-00-58` / `2026-11-25-17-28-12` | `server.go:527-551`、`config.go:181-190` | 计算 `currentVersion` | 客户端未上报 `version` 时走 `cfg.Server.CurrentVersion()` |

## 5. 关键调用链与状态机

### 5.1 Dispatch 阶段

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `main` 打开存储并构造 `TokenStore`，再构造 `dispatch.NewServer(cfg, tokens)` | `cmd/openfield/main.go:72-93` |
| 2 | `NewServer` 建 `http.ServeMux`，调用 `registerRoutes`，再套 `loggingMiddleware` 与 `limitRequestBodyMiddleware` | `internal/dispatch/server.go:336-351` |
| 3 | `startService("dispatch", dispatchSrv.Start)` 起服务协程 | `cmd/openfield/main.go:98-109` |
| 4 | `Start` 先按需启动 HTTPS 监听，再启动 HTTP `ListenAndServe` | `internal/dispatch/server.go:375-409` |
| 5 | 客户端请求命中路由，`loggingMiddleware` 与 `limitRequestBodyMiddleware` 前后包住处理器 | `internal/dispatch/server.go:1090-1110` |
| 6 | 处理器读配置或调用 `TokenStore`，经 `writeJSON` 输出 `application/json; charset=utf-8` | `internal/dispatch/server.go:1085-1088` |
| 7 | `ctx` 取消时起 5 秒超时上下文，依次 `Shutdown` HTTP 与可选 HTTPS 服务 | `internal/dispatch/server.go:394-402` |

`Start` 内的 HTTP 与 HTTPS 就绪提示优先读取 `SetLanguageRuntime` 注入的共享 `i18n.Runtime`，未注入时按 `console.language` 渲染并回落 `en-US`，证书错误与静态目录错误仍为英文（`internal/dispatch/messages.go:55-83`、`internal/dispatch/server.go:399-429`）

```mermaid
sequenceDiagram
    participant C as Client
    participant S as dispatch.Server
    participant H as Handler
    participant T as TokenStore
    C->>S: GET or POST dispatch route
    S->>S: loggingMiddleware and limitRequestBodyMiddleware
    S->>H: mux dispatch to handler
    H->>H: read cfg.Dispatch fields
    H-->>C: writeJSON response
    C->>S: POST /api/login
    S->>H: handleAPILogin
    H->>T: Authenticate
    T-->>H: AccountSession with Token
    H-->>C: successUrl to loginSuccess.html
```

### 5.2 OAuth 阶段

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 登录窗口访问 OAuth 页，携带 `successUrl` / `cancelUrl` | `internal/dispatch/server.go:723-731` |
| 2 | `isTrustedRedirect` 逐项校验；失败返回 400，成功后按主机决定是否置 `allowSuffix` | `internal/dispatch/server.go:732-765`、`internal/dispatch/server.go:775-826` |
| 3 | 页面提交邮箱与密码到 `/api/login`，`Authenticate` 校验密码哈希并更新令牌 | `internal/dispatch/server.go:1166-1171`、`internal/dispatch/server.go:852-879`、`internal/dispatch/server.go:272-299` |
| 4 | `buildLoginSuccessURL` 拼出含 `uid`、`username`、`userToken`、`authToken`、`timeleft=-1` 的相对 URL | `internal/dispatch/server.go:881-889` |
| 5 | 页面按 `isRelative` 与 `allowSuffix` 决定是否把 `?` 后的凭证串拼到目标 URL | `internal/dispatch/server.go:1173-1179` |
| 6 | 失败时页面只展示服务端消息的双语提示，未传 `cancelUrl` 时不渲染取消按钮，点击按钮才跳转 | `internal/dispatch/server.go:1143-1146`、`internal/dispatch/server.go:1180-1184`、`internal/dispatch/server.go:1190-1199` |
| 7 | TCP `1001` 到达时，`Engine.handleVerifyLoginToken` 用请求字段 `login_token` 调 `ResolveByToken` | `internal/game/engine.go:1109-1119` |
| 8 | 校验失败回 `1002` 并置 `StatusCode_INVALID_TOKEN` 后关闭会话；校验成功继续登录绑定 | `internal/game/engine.go:1120-1129`、`internal/game/engine.go:1132-1182` |

```mermaid
sequenceDiagram
    participant W as LoginPage
    participant O as handleOAuthPage
    participant A as handleAPILogin
    participant T as TokenStore
    participant E as Engine
    W->>O: successUrl and cancelUrl
    O->>O: isTrustedRedirect and isOAuthCallbackHost
    O-->>W: HTML with placeholders replaced
    W->>A: POST email and password
    A->>T: Authenticate
    T-->>A: UID and Token
    A-->>W: successUrl with credentials
    W->>W: redirect with suffix or plain target
    E->>T: ResolveByToken on 1001
```

### 5.3 Console 阶段

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | `main` 用引擎、配置语言与 `permManager` 构造 `console.NewWithLanguageAndPermissions(engine, cfg.Console.Language, permManager)`，并起协程 `cons.Run(ctx, os.Stdin, os.Stdout, stop)` | `cmd/openfield/main.go:164-168` |
| 2 | `Run` 按当前语言打印就绪提示，另起协程用 `bufio.Scanner` 把输入行送入无缓冲通道 `lines` | `internal/console/console.go:79-96` |
| 3 | 主循环 `select` 等待 `ctx.Done()` 或 `lines`；EOF / 通道关闭时返回 | `internal/console/console.go:92-100` |
| 4 | 每行交给 `Execute`，`strings.Fields` 分词，首词转小写后 `switch` 分派 | `internal/console/console.go:118-156` |
| 5 | 各 `cmd*` 方法校验参数并调用 `Target` 方法，格式化输出；空输出不打印 | `internal/console/console.go:100-110`、`internal/console/console.go:158-631` |
| 6 | `quit` / `exit` / `stop` 返回 `quit = true`，`Run` 调 `onQuit` 触发主程序 `stop()` | `internal/console/console.go:104-109`、`internal/console/console.go:151-152`、`cmd/openfield/main.go:69-70` |

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 对象 | 并发方式 | 源码依据 |
| --- | --- | --- |
| HTTP 服务 | `net/http` 并发调用处理器；处理器只引用 `cfg` 与 `tokens`，不持有请求间可变状态 | `internal/dispatch/server.go:326-331`、`internal/dispatch/server.go:461-1083` |
| `TokenStore` 内存路径 | `mu` 写锁包裹 `IssueOrGet` / `Register` / `DeleteAccountByUID` / `ChangePasswordByUID` 的映射写入，读锁包裹 `ResolveByToken` / `ListAccounts` | `internal/dispatch/server.go:103-104`、`internal/dispatch/server.go:133-135`、`internal/dispatch/server.go:171-172`、`internal/dispatch/server.go:202-203`、`internal/dispatch/server.go:222-223`、`internal/dispatch/server.go:257-258` |
| `TokenStore` 存储路径 | 账号与令牌读写委托 `store.AccountStore`，不经 `mu` | `internal/dispatch/server.go:86-101`、`internal/dispatch/server.go:128-131`、`internal/dispatch/server.go:218-221` |
| `nextUID` | `atomic.Uint32`，`Add(1)` 分配 | `internal/dispatch/server.go:62`、`internal/dispatch/server.go:74`、`internal/dispatch/server.go:108`、`internal/dispatch/server.go:262` |
| `Registry` | 启动期构造完成后只读；`ByMsgID` / `ByFullName` 未加锁，`SortedOpcodes` 在副本上排序 | `internal/protocol/registry.go:127-131`、`internal/protocol/registry.go:366-377` |
| `Console.Run` | 输入协程生产 `lines`，主循环串行消费；`Execute` 可由测试直接并发调用，方法本身无共享写状态 | `internal/console/console.go:84-117`、`internal/console/console.go:118-156` |
| `debug` 命令 | 通过 `netx` 的 `atomic.Bool` 开关读写，无控制台侧锁 | `internal/console/console.go:279-299` |
| 服务关闭 | `Start` 在 `ctx.Done()` 后以 5 秒超时上下文关闭两个 `http.Server` | `internal/dispatch/server.go:394-402` |

### 6.2 锁顺序与临界区

| 顺序 | 操作 | 位置 |
| --- | --- | --- |
| 1 | `mu.Lock()` → 查 `byUser` / 遍历 `byUser` → 写 `byUser` / `byToken` → `Unlock()` | `internal/dispatch/server.go:103-117`、`internal/dispatch/server.go:171-180`、`internal/dispatch/server.go:202-212`、`internal/dispatch/server.go:257-266` |
| 2 | `mu.RLock()` → 读 `byToken` 或遍历 `byUser` → `RUnlock()` | `internal/dispatch/server.go:133-135`、`internal/dispatch/server.go:222-228` |
| 3 | `nextUID.Add(1)` 在写锁内调用，与映射写入同临界区 | `internal/dispatch/server.go:108-116`、`internal/dispatch/server.go:262-265` |

`TokenStore` 只有 `mu` 一把锁，源码中未见与 `Console` 或 `netx` 的锁嵌套路径

### 6.3 不变量

| 不变量 | 实现方式 |
| --- | --- |
| 有账号存储时令牌以数据库为准 | `IssueOrGet`、`ResolveByToken`、`Register`、`Authenticate` 先查 `accounts`，失败或未命中才走内存映射（`server.go:86-101`、`server.go:128-139`、`server.go:245-255`、`server.go:280-299`） |
| 无账号存储时密码认证不建号 | `Authenticate` 直接返回错误（`server.go:298`），测试 `TestAuthenticateWithoutAccountStoreRejected` 断言列表为空 |
| 内存 UID 从 `1000001` 起递增 | `nextUID.Store(1000000)` 后用 `Add(1)`（`server.go:74`、`server.go:108`、`server.go:262`） |
| 请求体超限转为读取错误 | 所有处理器外层统一 `http.MaxBytesReader`（`server.go:1103-1110`），上限见 `server.go:42` |
| 只有声明在 `oauth_callback_hosts` 的回调主机收到凭证查询串 | `allowSuffix` 由 `isOAuthCallbackHost` 决定（`server.go:741-743`、`server.go:814-826`），页面据此丢弃或追加 `suffix`（`server.go:1173-1179`） |
| 登录失败只展示服务端消息，取消跳转只由取消按钮点击触发 | `showLoginError` 把三类常见 msg 译为双语提示，其余原样显示并写入 `title`（`server.go:1147-1157`、`server.go:1180-1184`）；按钮仅在 `cancelUrl` 非空时渲染（`server.go:1190-1199`） |
| 照片路径不越出配置目录 | `validPhotoName` 拒绝 `/`、`\`、`..`、空基名与非数字字符（`server.go:700-714`），随后 `filepath.Join(photoDir, name)`（`server.go:681`） |
| 登录入口与公告接口不返回 JSON null | nil 切片被替换为空切片再编码（`server.go:604-607`、`server.go:614-617`） |
| 控制台空行不产生输出，`quit` 只触发一次回调 | `Execute` 空字段返回空串（`console.go:119-122`），`quit` 在 `Run` 中 `return` 结束循环（`console.go:104-109`） |

## 7. 关联测试与验收命令

### 7.1 Dispatch 测试

测试文件 `internal/dispatch/server_test.go`，包名 `dispatch_test`，用 `httptest` 与临时目录，不绑定固定端口（`server_test.go:1-5`）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestDispatchAndOAuthRoutes` | `client_hot_update` / `region_info` 字段与 `/api/register` / `/api/login` 注册登录闭环 | `go test ./internal/dispatch/ -run TestDispatchAndOAuthRoutes -count=1` |
| `TestDispatchCompatibilityRoutes` | 空登录 URL 数组、强更空数组、`/resolve` 应答与公告图片列表字段 | `go test ./internal/dispatch/ -run TestDispatchCompatibilityRoutes -count=1` |
| `TestConfiguredNoticeAndPhoto` | 配置公告读取与 webp 静态文件 `Content-Type: image/webp` | `go test ./internal/dispatch/ -run TestConfiguredNoticeAndPhoto -count=1` |
| `TestPhotoURLVariants` | `/photo/123`、`/photo/123.webp`、`/photo/thumb/123`、`/photo/thumb/123.webp` 返回同一图片 | `go test ./internal/dispatch/ -run TestPhotoURLVariants -count=1` |
| `TestPhotoPathTraversalRejected` | 编码穿越、非数字文件名与非编码 `..` 段不返回 200 | `go test ./internal/dispatch/ -run TestPhotoPathTraversalRejected -count=1` |
| `TestHotUpdateReflectsOpenGM` | `open_gm` 随 `cfg.Server.OpenGM` 变化 | `go test ./internal/dispatch/ -run TestHotUpdateReflectsOpenGM -count=1` |
| `TestOAuthRedirectWhitelist` | 相对路径、回环与配置主机放行；外部域名、协议相对地址、`javascript:` 与 userinfo 返回 400 | `go test ./internal/dispatch/ -run TestOAuthRedirectWhitelist -count=1` |
| `TestOAuthTokenSuffixNotLeaked` | 仅在 `tls_extra_hosts` 的绝对回跳得到 `allowSuffix = false` | `go test ./internal/dispatch/ -run TestOAuthTokenSuffixNotLeaked -count=1` |
| `TestOAuthTokenSuffixAllowedForCallbackHost` | `oauth_callback_hosts` 中的主机得到 `allowSuffix = true` | `go test ./internal/dispatch/ -run TestOAuthTokenSuffixAllowedForCallbackHost -count=1` |
| `TestOAuthLoginFailureStaysOnPage` | 失败分支不跳转且展示三类双语文案 | `go test ./internal/dispatch/ -run TestOAuthLoginFailureStaysOnPage -count=1` |
| `TestOAuthCancelRequiresExplicitClick` | `cancelUrl` 注入后只在 `doCancel` 点击函数里跳转 | `go test ./internal/dispatch/ -run TestOAuthCancelRequiresExplicitClick -count=1` |
| `TestOAuthCancelButtonOmittedWithoutCancelURL` | 无 `cancelUrl` 时不渲染按钮，传入时渲染 | `go test ./internal/dispatch/ -run TestOAuthCancelButtonOmittedWithoutCancelURL -count=1` |
| `TestOAuthCancelURLJSONEscaped` | `cancelUrl` 中的引号转义后注入并渲染按钮 | `go test ./internal/dispatch/ -run TestOAuthCancelURLJSONEscaped -count=1` |
| `TestNoticeListArrayShape` | 空与非空公告均输出对象数组及权威字段键名 | `go test ./internal/dispatch/ -run TestNoticeListArrayShape -count=1` |
| `TestLoginUrlListConfigured` | 已配置 `login_urls` 时输出 `loginUrl` / `name` | `go test ./internal/dispatch/ -run TestLoginUrlListConfigured -count=1` |
| `TestMemorialSupplyMailDefault` | `gameplay.memorial_supply_mail` 默认开启且可被 YAML 覆盖 | `go test ./internal/dispatch/ -run TestMemorialSupplyMailDefault -count=1` |
| `TestCheckTokenRequiresToken` | 三个令牌参数全缺、为空或未知时 `data.valid` 为 false，已知令牌为 true | `go test ./internal/dispatch/ -run TestCheckTokenRequiresToken -count=1` |
| `TestAuthenticateWithoutAccountStoreRejected` | 无账号存储时 `Authenticate` 返回错误且不建号 | `go test ./internal/dispatch/ -run TestAuthenticateWithoutAccountStoreRejected -count=1` |
| `TestAPILoginWithoutAccountStoreRejected` | 无账号存储时 `/api/login` 返回 `success = false` 且无 `successUrl` | `go test ./internal/dispatch/ -run TestAPILoginWithoutAccountStoreRejected -count=1` |
| `TestDispatchMobileVersionAndLANHostAdaptation` | `os=2` 的版本映射、局域网 IP 改写与 `/v2/system/init` 响应 | `go test ./internal/dispatch/ -run TestDispatchMobileVersionAndLANHostAdaptation -count=1` |
| `TestDispatchAndroidVersionAndPCDefault` | `os=1` 的安卓版本映射与 PC 缺省版本保持 | `go test ./internal/dispatch/ -run TestDispatchAndroidVersionAndPCDefault -count=1` |
| `TestMobileSDKv2LoginAndVisitorFlow` | 游客与账号登录签发令牌，且令牌可被 `ResolveByToken` 解析 | `go test ./internal/dispatch/ -run TestMobileSDKv2LoginAndVisitorFlow -count=1` |

### 7.2 Console 测试

测试文件 `internal/console/console_test.go`、`internal/console/console_language_test.go` 与 `internal/console/console_permission_test.go`，使用内存桩 `stubTarget` 与 `example` 占位值（`console_test.go:17-28`、`console_language_test.go:29-42`）

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestConsoleHelpGiveAndQuit` | help、give 参数校验与发放、quit 退出标志 | `go test ./internal/console/ -run TestConsoleHelpGiveAndQuit -count=1` |
| `TestConsolePhotoQuotaReset` | `photo reset` 的目标 UID 与 `all` 分支调用 `ResetPhotoQuota` | `go test ./internal/console/ -run TestConsolePhotoQuotaReset -count=1` |
| `TestConsoleSingleLanguageHelpAndLists` | help、give 列表、在线/世界/道具列表在 zh-Hans 与 en-US 下各只输出一种语言 | `go test ./internal/console/ -run TestConsoleSingleLanguageHelpAndLists -count=1` |
| `TestConsoleSingleLanguageErrorsAndUsage` | 错误与用法提示的单语输出 | `go test ./internal/console/ -run TestConsoleSingleLanguageErrorsAndUsage -count=1` |
| `TestConsoleSingleLanguageKeepsMachineFields` | `uid=`、`new total=` 等机器可解析字段在两种语言下均保留 | `go test ./internal/console/ -run TestConsoleSingleLanguageKeepsMachineFields -count=1` |
| `TestConsoleSingleLanguageStartupBanner` | 启动横幅在两种语言下的单语文本 | `go test ./internal/console/ -run TestConsoleSingleLanguageStartupBanner -count=1` |
| `TestI18nMessageKeysAligned` | 中英查表的键集、非空条目与占位符一致 | `go test ./internal/console/ -run TestI18nMessageKeysAligned -count=1` |
| `TestRuntimeLanguageOverridesConfiguredValue` | 运行时 `language` 命令覆盖配置初始值 | `go test ./internal/console/ -run TestRuntimeLanguageOverridesConfiguredValue -count=1` |
| `TestConsolePermissionCommands` | `op` / `deop` / `perm` 的参数校验、管理员往返与单语输出 | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionTreeAndHelp` | 权限树列举与新增命令的单语帮助 | `go test ./internal/console/ -run TestConsolePermissionTreeAndHelp -count=1` |
| `TestConsolePermissionNodeNamesLocalized` | 权限树与授予列表的节点名只输出当前语言 | `go test ./internal/console/ -run TestConsolePermissionNodeNamesLocalized -count=1` |
| `TestConsolePermissionOutputHasNoFormatArtifacts` | 权限命令输出不出现 `%!` 格式化残片 | `go test ./internal/console/ -run TestConsolePermissionOutputHasNoFormatArtifacts -count=1` |
| `TestConsolePermissionRootHelpListsCommands` | 根帮助列出 `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionRootHelpListsCommands -count=1` |
| `TestConsoleMuteAndUnmute` | 禁言默认时长、永久状态、解除与参数校验 | `go test ./internal/console/ -run TestConsoleMuteAndUnmute -count=1` |
| `TestMutedChatBlockedAtSendEntry` | 禁言期 1933 在入口被拒，解除后恢复 OK | `go test ./internal/game/ -run TestMutedChatBlockedAtSendEntry -count=1` |
| `TestConsolePermissionCompletion` | Tab 补全补出权限命令及其帮助主题 | `go test ./internal/console/ -run TestConsolePermissionCompletion -count=1` |
| `TestConsolePermissionDisabledWithoutManager` | 未注入管理器时命令提示权限系统未启用 | `go test ./internal/console/ -run TestConsolePermissionDisabledWithoutManager -count=1` |
| `TestConsolePermissionChineseLanguage` | 切换语言后权限命令只输出中文 | `go test ./internal/console/ -run TestConsolePermissionChineseLanguage -count=1` |

### 7.3 注册表相关测试

`internal/protocol` 目录下无测试文件，注册表通过相邻包的测试间接验证

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestReadLoopFlagBitmask` | `flag` 为 `1` / `3` 走解压，`0` / `2` 原样透传，与 `DecodeBody` 的 `flag&1` 口径一致 | `go test ./internal/netx/ -run TestReadLoopFlagBitmask -count=1` |
| `TestEncodeStatusOKRspOnly` | `1007` 推导 `1008` 并生成最小 OK 载荷，非请求消息返回 false | `go test ./internal/netx/ -run TestEncodeStatusOKRspOnly -count=1` |

### 7.4 整包验收命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/dispatch/ -v` | 运行 Dispatch 与 OAuth 全部测试 |
| `go test ./internal/console/ -v` | 运行控制台全部测试 |
| `go test ./internal/dispatch/ ./internal/console/ -race -count=1` | 在竞态检测下运行两包测试 |

测试用配置由 `config.Default()` 构造，临时目录由 `t.TempDir()` 分配，协议描述符测试沿用内置数据，无需外部服务或固定端口（`server_test.go:26-39`、`server_test.go:217-236`）
