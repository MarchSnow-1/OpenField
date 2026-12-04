# 配置加载

> 覆盖源码：`internal/config/config.go`
> 核对基线：`61f2604`
> 最后核对：2026-12-04

## 1. 模块定位与职责边界

`internal/config` 定义服务端配置结构、本地默认配置与 YAML 加载入口，不负责加载静态游戏表、建立外部连接或启动监听

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 强类型配置结构 | `internal/config/config.go:19-28` | `Config` 含 8 个段字段 |
| 各段与嵌套结构定义 | `internal/config/config.go:37-176`、`internal/config/config.go:284-286` | `CommerceConfig`、`RewardGrant`、`GameplayConfig`、`LogConfig`、`ServerConfig`、`NoticeContentItem`、`NoticeEntry`、`LoginURLEntry`、`DispatchConfig`、`GatewayConfig`、`StorageConfig`、`ConsoleConfig` |
| 本地默认配置 | `internal/config/config.go:182-242` | `Default()` 返回 `*Config`，逐字段赋值 |
| YAML 加载 | `internal/config/config.go:249-265` | `Load(path)` 返回 `(*Config, error)` |
| 版本字符串拼接 | `internal/config/config.go:270-275` | `(*ServerConfig).CurrentVersion()` |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不加载静态协议描述与游戏表 | `loadStaticData()` 无配置参数，数据来自 `protocoldata.Load()`、`protocol.LoadRegistryBytes`、`gamedata.LoadProtocolData`（`cmd/openfield/main.go:129-143`） |
| 不建立持久化连接 | `store.Open` 由 `store.Config` 驱动（`cmd/openfield/main.go:72-78`），`config` 包只提供字段值 |
| 不启动 HTTP / OAuth / TCP 监听 | 监听在 `cmd/openfield/main.go:93-95` 与 `cmd/openfield/main.go:109-113` 启动 |
| 不写日志文件、不切换全量报文调试 | 日志输出配置在 `cmd/openfield/main.go:44-65`，调试开关由 `cfg.Log.Debug` 与命令行 `-debug` 传入 `netx.SetDebug`（`cmd/openfield/main.go:44-46`） |
| 不做语义校验与范围钳制 | `Load` 中只有路径判断、`os.ReadFile` 与 `yaml.Unmarshal` 三条路径（`internal/config/config.go:249-265`）；`SceneSyncTPS` 的范围处理在 `internal/game/engine.go:103-109` |
| 不写配置文件、不热重载 | 源码中只调用 `os.ReadFile`（`internal/config/config.go:254`），`Load` 在 `cmd/openfield/main.go:40` 调用一次 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `cmd/openfield` | 命令行 `-config` 给出路径，加载出错时 `log.Fatalf` 终止启动 | `cmd/openfield/main.go:36`、`cmd/openfield/main.go:40-43` |
| `internal/dispatch` | 注入 `*config.Config`，读取 `Dispatch` 与 `Server` 段 | `cmd/openfield/main.go:93`、`internal/dispatch/server.go:327`、`internal/dispatch/server.go:336` |
| `internal/game` | 注入 `*config.Config`，读取 `Gateway`、`Dispatch`、`Server`、`Gameplay` 与 `Commerce` 段 | `cmd/openfield/main.go:89`、`internal/game/engine.go:102-115` |
| `internal/netx` | 经 `main` 传入网关监听地址、压缩阈值与读超时 | `cmd/openfield/main.go:92-95` |
| `internal/store` | 经 `store.Config` 中转 `Storage` 段 | `cmd/openfield/main.go:72-78` |
| `gopkg.in/yaml.v3` | `Load` 用 `yaml.Unmarshal` 解析 YAML 字节 | `internal/config/config.go:13`、`internal/config/config.go:261` |

## 2. 核心数据结构与持久化

`Config` 的默认值由 `Default()`（`config.go:182-242`）赋值，未在该函数中赋值的字段取 Go 零值

字段合计 79 个：顶层 8 + `ServerConfig` 6 + `DispatchConfig` 17 + `GatewayConfig` 5 + `StorageConfig` 5 + `GameplayConfig` 1 + `CommerceConfig` 3 + `RewardGrant` 2 + `LogConfig` 6 + `NoticeEntry` 22 + `NoticeContentItem` 2 + `LoginURLEntry` 2 + `ConsoleConfig` 1

### 2.1 `Config` 顶层段（`config.go:19-28`，8 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `server` | `Server` | `ServerConfig` | `ServerConfig{...}`（`config.go:184-191`） | 定义 `config.go:20` |
| `dispatch` | `Dispatch` | `DispatchConfig` | `DispatchConfig{...}`（`config.go:192-207`） | 定义 `config.go:21` |
| `gateway` | `Gateway` | `GatewayConfig` | `GatewayConfig{...}`（`config.go:208-214`） | 定义 `config.go:22` |
| `storage` | `Storage` | `StorageConfig` | `StorageConfig{...}`（`config.go:215-221`） | 定义 `config.go:23` |
| `gameplay` | `Gameplay` | `GameplayConfig` | `GameplayConfig{...}`（`config.go:222-224`） | 定义 `config.go:24` |
| `commerce` | `Commerce` | `CommerceConfig` | `CommerceConfig{...}`（`config.go:228-232`） | 定义 `config.go:25` |
| `log` | `Log` | `LogConfig` | `LogConfig{...}`（`config.go:233-239`） | 定义 `config.go:26` |
| `console` | `Console` | `ConsoleConfig` | `ConsoleConfig{Language: "en-US"}`（`config.go:240`） | 定义 `config.go:27`，结构定义 `config.go:284-286` |

### 2.2 `ServerConfig`（`config.go:77-84`，6 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `server.region` | `Region` | `string` | `"jp_global_prod"` | 定义 `config.go:78`，默认 `config.go:185` |
| `server.server_id` | `ServerID` | `string` | `"31000"` | 定义 `config.go:79`，默认 `config.go:186` |
| `server.program_version` | `ProgramVersion` | `string` | `"2026-10-24-12-00-58"` | 定义 `config.go:80`，默认 `config.go:187` |
| `server.patch_version` | `PatchVersion` | `string` | `"2026-11-25-17-28-12"` | 定义 `config.go:81`，默认 `config.go:188` |
| `server.memorial_mode` | `MemorialMode` | `bool` | `true` | 定义 `config.go:82`，默认 `config.go:189` |
| `server.open_gm` | `OpenGM` | `bool` | `false` | 定义 `config.go:83`，默认 `config.go:190` |

### 2.3 `DispatchConfig`（`config.go:137-155`，17 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:18881"` | 定义 `config.go:138`，默认 `config.go:193` |
| `dispatch.oauth_listen_addr` | `OAuthListenAddr` | `string` | `"0.0.0.0:443"` | 定义 `config.go:139`，默认 `config.go:194` |
| `dispatch.tls_cert_file` | `TLSCertFile` | `string` | `"./data/tls/server.crt"` | 定义 `config.go:140`，默认 `config.go:195` |
| `dispatch.tls_key_file` | `TLSKeyFile` | `string` | `"./data/tls/server.key"` | 定义 `config.go:141`，默认 `config.go:196` |
| `dispatch.tls_extra_hosts` | `TLSExtraHosts` | `[]string` | `nil` | 定义 `config.go:142`，`Default()` 字面量 `config.go:192-207` 未列该字段 |
| `dispatch.oauth_callback_hosts` | `OAuthCallbackHosts` | `[]string` | `nil` | 定义 `config.go:143`，`Default()` 字面量 `config.go:192-207` 未列该字段 |
| `dispatch.public_gate_ip` | `PublicGateIP` | `string` | `"127.0.0.1"` | 定义 `config.go:144`，默认 `config.go:197` |
| `dispatch.public_gate_port` | `PublicGatePort` | `int` | `11001` | 定义 `config.go:145`，默认 `config.go:198` |
| `dispatch.public_log_ip` | `PublicLogIP` | `string` | `"127.0.0.1"` | 定义 `config.go:146`，默认 `config.go:199` |
| `dispatch.public_log_port` | `PublicLogPort` | `int` | `21001` | 定义 `config.go:147`，默认 `config.go:200` |
| `dispatch.resource_base_urls` | `ResourceBaseURLs` | `[]string` | `[]string{"http://127.0.0.1:18881/Resources"}` | 定义 `config.go:148`，默认 `config.go:201` |
| `dispatch.photo_share_cdn_url` | `PhotoShareCDNURL` | `string` | `"http://127.0.0.1:18881/photo"` | 定义 `config.go:149`，默认 `config.go:202` |
| `dispatch.resources_dir` | `ResourcesDir` | `string` | `"./data/resources"` | 定义 `config.go:150`，默认 `config.go:203` |
| `dispatch.photo_dir` | `PhotoDir` | `string` | `"./data/photo"` | 定义 `config.go:151`，默认 `config.go:204` |
| `dispatch.notices` | `Notices` | `[]NoticeEntry` | `nil` | 定义 `config.go:152`，显式置 `nil` 于 `config.go:205` |
| `dispatch.login_urls` | `LoginURLs` | `[]LoginURLEntry` | `nil` | 定义 `config.go:153`，显式置 `nil` 于 `config.go:206` |
| `dispatch.mobile_default_account` | `MobileDefaultAccount` | `string` | `""` | 定义 `config.go:154`，`Default()` 字面量 `config.go:192-207` 未列该字段 |

### 2.4 `GatewayConfig`（`config.go:160-166`，5 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `gateway.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:11001"` | 定义 `config.go:161`，默认 `config.go:209` |
| `gateway.log_listen_addr` | `LogListenAddr` | `string` | `"0.0.0.0:21001"` | 定义 `config.go:162`，默认 `config.go:210` |
| `gateway.snappy_threshold_bytes` | `SnappyThresholdBytes` | `int` | `1024` | 定义 `config.go:163`，默认 `config.go:211` |
| `gateway.read_timeout_seconds` | `ReadTimeoutSeconds` | `int` | `300` | 定义 `config.go:164`，默认 `config.go:212` |
| `gateway.scene_sync_tps` | `SceneSyncTPS` | `int` | `20` | 定义 `config.go:165`，默认 `config.go:213` |

### 2.5 `StorageConfig`（`config.go:171-177`，5 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `storage.driver` | `Driver` | `string` | `"sqlite"` | 定义 `config.go:172`，默认 `config.go:216` |
| `storage.dsn` | `DSN` | `string` | `"./data/openfield.db"` | 定义 `config.go:173`，默认 `config.go:217` |
| `storage.max_open_conns` | `MaxOpenConns` | `int` | `0` | 定义 `config.go:174`，默认 `config.go:218` |
| `storage.max_idle_conns` | `MaxIdleConns` | `int` | `0` | 定义 `config.go:175`，默认 `config.go:219` |
| `storage.conn_max_lifetime_seconds` | `ConnMaxLifetimeSeconds` | `int` | `3600` | 定义 `config.go:176`，默认 `config.go:220` |

### 2.6 `GameplayConfig`（`config.go:56-58`，1 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `gameplay.memorial_supply_mail` | `MemorialSupplyMail` | `bool` | `true` | 定义 `config.go:57`，默认 `config.go:223` |

### 2.7 `CommerceConfig`（`config.go:37-41`，3 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward` | `RedemptionCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | 定义 `config.go:38`，默认 `config.go:229` |
| `commerce.inherit_code_reward` | `InheritCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | 定义 `config.go:39`，默认 `config.go:230` |
| `commerce.recall_code_reward` | `RecallCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | 定义 `config.go:40`，默认 `config.go:231` |

### 2.8 `RewardGrant`（`config.go:46-49`，2 个字段；三类码奖励共用）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward[].item_id`（另含 inherit / recall） | `ItemID` | `uint32` | `101` | 定义 `config.go:47`，三个默认元素见 `config.go:229-231` |
| `commerce.redemption_code_reward[].count`（另含 inherit / recall） | `Count` | `int64` | `100` | 定义 `config.go:48`，三个默认元素见 `config.go:229-231` |

### 2.9 `LogConfig`（`config.go:63-70`，6 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `log.dir` | `Dir` | `string` | `"./logs"` | 定义 `config.go:64`，默认 `config.go:234` |
| `log.max_size_mb` | `MaxSizeMB` | `int` | `20` | 定义 `config.go:65`，默认 `config.go:235` |
| `log.max_backups` | `MaxBackups` | `int` | `10` | 定义 `config.go:66`，默认 `config.go:236` |
| `log.max_age_days` | `MaxAgeDays` | `int` | `14` | 定义 `config.go:67`，默认 `config.go:237` |
| `log.compress` | `Compress` | `bool` | `true` | 定义 `config.go:68`，默认 `config.go:238` |
| `log.debug` | `Debug` | `bool` | `false` | 定义 `config.go:69`，`Default()` 字面量 `config.go:233-239` 未列该字段 |

### 2.10 `NoticeEntry`（`config.go:99-122`，22 个字段）

`Notices` 默认 `nil`（`config.go:205`），因此下表各字段没有逐条默认值

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].notice_id` | `NoticeID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:100` |
| `dispatch.notices[].title` | `Title` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:101` |
| `dispatch.notices[].content` | `Content` | `[]NoticeContentItem` | 不适用（父级为 `nil`） | 定义 `config.go:102` |
| `dispatch.notices[].start_time` | `StartTime` | `int64` | 不适用（父级为 `nil`） | 定义 `config.go:103`，注释标明秒级 Unix 时间戳（`config.go:95`） |
| `dispatch.notices[].end_time` | `EndTime` | `int64` | 不适用（父级为 `nil`） | 定义 `config.go:104` |
| `dispatch.notices[].last_upd_time` | `LastUpdTime` | `int64` | 不适用（父级为 `nil`） | 定义 `config.go:105` |
| `dispatch.notices[].order_id` | `OrderID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:106`，与正文条目的 `order_id` 分属两层 |
| `dispatch.notices[].before_login_popup` | `BeforeLoginPopup` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:107` |
| `dispatch.notices[].after_login_popup` | `AfterLoginPopup` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:108` |
| `dispatch.notices[].is_popup` | `IsPopup` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:109` |
| `dispatch.notices[].is_maintenance` | `IsMaintenance` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:110` |
| `dispatch.notices[].image_url` | `ImageURL` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:111` |
| `dispatch.notices[].image_height` | `ImageHeight` | `int32` | 不适用（父级为 `nil`） | 定义 `config.go:112` |
| `dispatch.notices[].jump_type` | `JumpType` | `int32` | 不适用（父级为 `nil`） | 定义 `config.go:113` |
| `dispatch.notices[].jump_value` | `JumpValue` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:114` |
| `dispatch.notices[].channel` | `Channel` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:115` |
| `dispatch.notices[].ori_notice_id` | `OriNoticeID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:116` |
| `dispatch.notices[].language` | `Language` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:117` |
| `dispatch.notices[].condition` | `Condition` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:118` |
| `dispatch.notices[].priority` | `Priority` | `int32` | 不适用（父级为 `nil`） | 定义 `config.go:119` |
| `dispatch.notices[].refresh_red_point` | `RefreshRedPoint` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:120` |
| `dispatch.notices[].today_once_notice` | `TodayOnceNotice` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:121` |

### 2.11 `NoticeContentItem`（`config.go:89-92`，2 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].content[].order_id` | `OrderID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:90` |
| `dispatch.notices[].content[].text` | `Text` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:91` |

### 2.12 `LoginURLEntry`（`config.go:127-130`，2 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.login_urls[].login_url` | `LoginURL` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:128` |
| `dispatch.login_urls[].name` | `Name` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:129` |

### 2.13 持久化

| 事实 | 依据 |
| --- | --- |
| `Config` 由 `Default()` 在内存中分配，加载结果以指针返回 | `config.go:182-183`、`config.go:264` |
| `Load` 只读取 YAML 文件，源码中未见写文件路径 | `config.go:254` |
| 加载结果在 `main` 中注入各模块，未写入文件或数据库 | `cmd/openfield/main.go:72-95` |
| 进程重启时重新执行 `Load`，先构造新的 `Default()` 再按 YAML 覆盖 | `config.go:250`、`config.go:261` |

### 2.14 `ConsoleConfig`（`config.go:284-286`，1 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `console.language` | `Language` | `string` | `"en-US"` | 定义 `config.go:285`，默认 `config.go:240` |

`console.language` 只支持 `zh-Hans` 与 `en-US` 两种取值，控制台任意一条消息只输出其中一种语言

`main` 通过 `console.NewWithLanguage(engine, cfg.Console.Language)` 把该值传给控制台（`cmd/openfield/main.go:115`）

语言选择优先级为运行时 `language` 命令 > `console.language` 配置 > 默认值 `en-US`

空值或未支持的值在控制台内回落到 `en-US`，命令详见 `docs/internal/console/console_i18n_zh-Hans.md`

## 3. 协议与入口清单

配置模块不处理 MsgID，协议入口由 `internal/dispatch` 与 `internal/netx` 提供

### 3.1 入口清单

| 入口 | 调用点 | 行为 | 源码 |
| --- | --- | --- | --- |
| `-config` 命令行 flag | `cmd/openfield/main.go:36` | 默认路径 `./configs/config.yaml` | `cmd/openfield/main.go:36`、`cmd/openfield/main.go:38` |
| `config.Load(path string) (*Config, error)` | `cmd/openfield/main.go:40` | 加载配置；出错时 `log.Fatalf` 终止启动 | `cmd/openfield/main.go:40-43`、`config.go:249-265` |
| `config.Default() *Config` | `config.go:182` | 构造本地默认配置；`Load` 内与测试中直接调用 | `config.go:182-242`、`config.go:250` |
| `(*ServerConfig).CurrentVersion() string` | `cmd/openfield/main.go:86` | 拼接客户端热更校验版本字符串 | `config.go:270-275`、`internal/dispatch/server.go:531` |

### 3.2 `Load` 分支（`config.go:249-265`）

| 条件 | 返回值 | 源码 |
| --- | --- | --- |
| `path == ""` | `cfg, nil`，其中 `cfg` 为 `Default()` | `config.go:251-253` |
| 文件不存在（`errors.Is(err, os.ErrNotExist)`） | `cfg, nil`，其中 `cfg` 为 `Default()` | `config.go:254-258` |
| 其他读文件错误 | `nil, fmt.Errorf("read config %s: %w", path, err)` | `config.go:259` |
| YAML 解析出错 | `nil, fmt.Errorf("parse yaml %s: %w", path, err)` | `config.go:261-263` |
| 解析成功 | YAML 覆盖后的 `cfg, nil` | `config.go:264` |

### 3.3 校验规则

| 规则 | 源码事实 | 依据 |
| --- | --- | --- |
| 缺省键保留默认值 | 先 `cfg := Default()`，再 `yaml.Unmarshal(raw, cfg)`，YAML 未出现的键保留默认值 | `config.go:250`、`config.go:261` |
| 显式零值覆盖默认值 | YAML 写 `memorial_supply_mail: false` 得到 `false` | `config.go:261`、`internal/dispatch/server_test.go:544-555` |
| 未知键 | `Load` 调用 `yaml.Unmarshal`，未使用带 `KnownFields` 的解码器，源码中未见拒绝未知键的分支 | `config.go:261` |
| 范围与必填 | `Load` 中未见范围检查或必填检查；`SceneSyncTPS` 的钳制在 `internal/game/engine.go:103-109` | `config.go:249-265` |
| 语法错误 | `yaml.Unmarshal` 返回的错误被包装为 `parse yaml %s: %w` | `config.go:261-263` |

### 3.4 配置文件

| 文件 | 覆盖的 YAML 段 | 与源码默认值的差异 |
| --- | --- | --- |
| `configs/config.example.yaml` | `server`、`dispatch`、`gateway`、`storage`（仅 `driver` 与 `dsn`）、`gameplay`、`log`、`console` | `gateway.read_timeout_seconds: 60`（`configs/config.example.yaml:53`），`console.language: "en-US"` |
| `configs/config.yaml` | `server`、`dispatch`、`gateway`；文件头注明为本地部署配置且被版本控制排除（`configs/config.yaml:1-2`） | `gateway.read_timeout_seconds: 60`（`configs/config.yaml:44`） |
| 两份文件共同未列的键 | `commerce` 段、`storage` 连接池字段、`dispatch.photo_share_cdn_url`、`dispatch.resources_dir`、`dispatch.mobile_default_account`、`log.debug` | 见 `config.go:215-239` 中对应的默认值 |

## 4. 配置表依赖

**无配置驱动的静态表加载**

| 事实 | 依据 |
| --- | --- |
| 启动时先加载配置，随后调用 `loadStaticData()`，调用点未传入 `cfg` | `cmd/openfield/main.go:40`、`cmd/openfield/main.go:67` |
| `loadStaticData()` 无参数，静态数据来自仓库内置容器 | `cmd/openfield/main.go:129-143`、`cmd/openfield/main.go:130` |
| `internal/config` 中未见静态表读取代码，包导入只有 `errors`、`fmt`、`os`、`gopkg.in/yaml.v3` | `internal/config/config.go:8-14` |

配置项改变静态数据的使用方式，不改变其加载来源

| 配置项 | 影响的静态数据或使用点 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Server.Region` | 启动日志与 1002 回包的 `region_name` | 作为区服标识上报；配置为空时 `region_name` 取 `example` | `cmd/openfield/main.go:86`、`internal/game/engine.go:1306-1308` |
| `Server.MemorialMode` | 纪念服判定 | `e.cfg == nil || e.cfg.Server.MemorialMode` 为真时走纪念服分支 | `internal/game/engine.go:1212` |
| `Commerce.RedemptionCodeReward` / `InheritCodeReward` / `RecallCodeReward` | 码类奖励不来自客户端配置表（`config.go:30-36` 注释） | `commerceCodeRewards` 按码类型取配置，跳过 `ItemID == 0` 或 `Count <= 0` 的条目，无有效条目时拒绝兑换 | `internal/game/commerce_generic.go:411-435` |
| `Gameplay.MemorialSupplyMail` | 首次进入的全物品补给邮件 | 为 `false` 时不发该邮件 | `internal/game/mail_energy.go:284` |
| `Console.Language` | 交互式控制台输出语言 | 启动时传入 `console.NewWithLanguage`，运行时 `language` 命令可覆盖 | `cmd/openfield/main.go:115`、`internal/console/i18n.go:43` |
| `Gateway.SceneSyncTPS` | 场景同步循环速率 | `<= 0` 取 `20`，`> 60` 钳到 `60` | `internal/game/engine.go:103-109` |
| `Dispatch.ResourcesDir` / `PhotoDir` | 静态文件目录，非游戏静态表 | 非空时分别挂载资源目录与照片目录 | `internal/dispatch/server.go:449-455` |
| `Dispatch.ResourceBaseURLs` | 客户端资源地址 | 依请求地址改写 loopback 主机 | `internal/dispatch/server.go:472-485` |

## 5. 关键调用链与状态机

### 5.1 启动加载链

触发点为 `cmd/openfield/main.go:36` 的 `-config` flag，终点为 `cmd/openfield/main.go:72-95` 的配置注入；`log.Fatalf` 在加载失败时终止启动（`cmd/openfield/main.go:41-43`）

```mermaid
graph TD
    cfg_flag[-config flag 默认路径 main.go:36] -->|config.Load| cfg_load[config.Load config.go:249]
    cfg_load -->|Default| cfg_default[Default config.go:182]
    cfg_load -->|os.ReadFile| cfg_read[ReadFile config.go:254]
    cfg_read -->|成功| cfg_unmarshal[yaml.Unmarshal config.go:261]
    cfg_read -->|os.ErrNotExist| cfg_return[返回 *Config]
    cfg_unmarshal --> cfg_return
    cfg_default --> cfg_return
    cfg_return -->|注入| cfg_consumers[store dispatch game netx main.go:72-95]
```

| 步骤 | 动作 | 源码 |
| --- | --- | --- |
| 1 | 解析命令行 flag，取 `-config` 路径 | `cmd/openfield/main.go:36-38` |
| 2 | 调用 `config.Load(*cfgPath)` | `cmd/openfield/main.go:40` |
| 3 | `Load` 先构造 `Default()` | `config.go:250` |
| 4 | 路径非空时读取文件，文件不存在时直接返回默认配置 | `config.go:251-258` |
| 5 | YAML 字节反序列化到已含默认值的 `cfg` | `config.go:261` |
| 6 | 返回 `*Config`，由 `main` 注入存储、引擎、Dispatch、两个 TCP 网关与控制台语言 | `config.go:264`、`cmd/openfield/main.go:72-95`、`cmd/openfield/main.go:115` |

### 5.2 `Load` 结果状态

| 状态 | 条件 | 结果 | 源码 |
| --- | --- | --- | --- |
| 默认路径空 | `path == ""` | 返回默认配置，`err == nil` | `config.go:251-253` |
| 文件缺失 | `os.ErrNotExist` | 返回默认配置，`err == nil` | `config.go:256-258` |
| 读取失败 | 非 `os.ErrNotExist` 的读错误 | 返回 `nil` 与包装后的错误 | `config.go:259` |
| 解析失败 | `yaml.Unmarshal` 返回错误 | 返回 `nil` 与包装后的错误 | `config.go:261-263` |
| 成功 | 文件读取与解析均无错误 | 返回被 YAML 覆盖的 `cfg` | `config.go:264` |

### 5.3 `CurrentVersion` 分支

| 条件 | 返回值 | 源码 |
| --- | --- | --- |
| `PatchVersion == ""` | `ProgramVersion` | `config.go:271-273` |
| `PatchVersion != ""` | `ProgramVersion + "_" + PatchVersion` | `config.go:274` |

调用点为启动日志（`cmd/openfield/main.go:86`）与 Dispatch 的强更及注册接口（`internal/dispatch/server.go:531`）

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 对象 | 事实 | 依据 |
| --- | --- | --- |
| 包级状态 | `internal/config` 的导入只有 `errors`、`fmt`、`os`、`gopkg.in/yaml.v3`，源码中未出现 `sync`、`atomic`、channel 或 goroutine | `config.go:8-14`、`config.go` 全文 |
| `Load` | 每次调用先构造新的 `Default()`，两次调用之间不共用 `Config` 实例 | `config.go:182-183`、`config.go:250` |
| 配置注入 | `*Config` 在启动阶段注入 `Engine` 与 `dispatch.Server` 并作为字段持有 | `cmd/openfield/main.go:89`、`cmd/openfield/main.go:93`、`internal/game/engine.go:72`、`internal/dispatch/server.go:327` |
| 测试快照 | 测试直接改写 `*Config` 字段构造快照 | `internal/game/commerce_generic_test.go:426-429`、`internal/game/mail_energy_test.go:45` |

无锁对象与加锁顺序，源码中未见对 `*Config` 的锁保护或原子替换

### 6.2 不变量

| 不变量 | 实现方式 | 源码 |
| --- | --- | --- |
| 加载失败不返回半填充配置 | `ReadFile` 失败与 `yaml.Unmarshal` 失败都返回 `nil, err` | `config.go:259`、`config.go:261-263` |
| YAML 未列出的键保留默认值 | 反序列化目标是已由 `Default()` 填充的 `cfg` | `config.go:250`、`config.go:261` |
| 空路径与文件缺失走同一默认配置 | 两个分支都返回 `Default()` 且不报错 | `config.go:251-253`、`config.go:256-258` |
| `CurrentVersion()` 对空 `PatchVersion` 不产生尾部下划线 | 空值分支直接返回 `ProgramVersion` | `config.go:271-274` |
| 三类码奖励的默认值一致 | 三个默认元素均为 `ItemID: 101`、`Count: 100` | `config.go:229-231` |
| `console.language` 缺省回落到 `en-US` | `Default()` 显式赋值 `en-US`，空值与未支持的值由 `ResolveLanguage` 回落到同一语言 | `config.go:240`、`internal/console/i18n.go:43` |

## 7. 关联测试与验收命令

`internal/config/` 目录只有 `config.go`，未见该包的测试文件；其他包中有直接调用 `config.Load` / `config.Default` 或读取配置字段的测试函数

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestMemorialSupplyMailDefault` | `Default()` 的 `MemorialSupplyMail` 为 `true`，YAML 显式写 `false` 后加载得到 `false` | `go test ./internal/dispatch -run TestMemorialSupplyMailDefault -count=1` |
| `TestDispatchCompatibilityRoutes` | 由 `config.Default()` 驱动的热更与注册字段，包括 `currentVersion`、`server_id`、`open_gm` | `go test ./internal/dispatch -run TestDispatchCompatibilityRoutes -count=1` |
| `TestConfiguredNoticeAndPhoto` | `NoticeEntry` 配置驱动公告接口，`PhotoDir` 配置驱动照片文件读取 | `go test ./internal/dispatch -run TestConfiguredNoticeAndPhoto -count=1` |
| `TestOAuthRedirectWhitelist` | `TLSExtraHosts` 与 `OAuthCallbackHosts` 决定回调主机白名单 | `go test ./internal/dispatch -run TestOAuthRedirectWhitelist -count=1` |
| `TestRedemptionCodesGrantItems` | 三类码奖励按 `Commerce` 配置快照累加发放 | `go test ./internal/game -run TestRedemptionCodesGrantItems -count=1` |
| `TestMemorialSupplyMailDisabledSendsNoAllItemsMail` | `MemorialSupplyMail` 为 `false` 时不发全物品补给邮件 | `go test ./internal/game -run TestMemorialSupplyMailDisabledSendsNoAllItemsMail -count=1` |
| `TestMemorialSupplyMailEnabledKeepsAllItemsMail` | `MemorialSupplyMail` 为 `true` 时保留全物品补给邮件 | `go test ./internal/game -run TestMemorialSupplyMailEnabledKeepsAllItemsMail -count=1` |
| `TestConsoleLanguageDefault` | `Default()` 的 `Console.Language` 为 `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |
| `TestConsoleLanguageFromYAML` | YAML 显式配置、缺省段与空值的加载结果 | `go test ./internal/config -run TestConsoleLanguageFromYAML -count=1` |
