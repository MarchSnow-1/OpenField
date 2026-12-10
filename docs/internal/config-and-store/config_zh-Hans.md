# 配置加载

> 覆盖源码：`internal/config/config.go`、`internal/config/config_save.go`、`internal/config/messages.go`
> 核对基线：`4295a17`
> 最后核对：2026-12-07

## 1. 模块定位与职责边界

`internal/config` 定义服务端配置结构、本地默认配置与 YAML 加载入口，不负责加载静态游戏表、建立外部连接或启动监听

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 强类型配置结构 | `internal/config/config.go:19-28` | `Config` 含 9 个段字段 |
| 各段与嵌套结构定义 | `internal/config/config.go:38-205`、`internal/config/config.go:345-348` | `UpdateCheckConfig`、`CommerceConfig`、`RewardGrant`、`GameplayConfig`、`LogConfig`、`ServerConfig`、`NoticeContentItem`、`NoticeEntry`、`LoginURLEntry`、`DispatchConfig`、`GatewayConfig`、`StorageConfig`、`ConsoleConfig` |
| 本地默认配置 | `internal/config/config.go:215-275` | `Default()` 返回 `*Config`，逐字段赋值 |
| YAML 加载 | `internal/config/config.go:307-325` | `Load(path)` 返回 `(*Config, error)` |
| 裁剪参数校验 | `internal/config/config.go:286-300` | `Validate()` 检查正半径与 `1-128` 的 `scene_sync_cull_max_peers` |
| 语言写回 | `internal/config/config_save.go:30-56` | `SaveConsoleLanguage(path, language)` 只更新 `console.language` |
| 版本字符串拼接 | `internal/config/config.go:331-336` | `(*ServerConfig).CurrentVersion()` |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不加载静态协议描述与游戏表 | `loadStaticData(tablesPath)` 只接收已解析的路径，数据读取由 `protocoldata.LoadFrom(path)`、`protocol.LoadRegistryBytes`、`gamedata.LoadProtocolData` 完成（`cmd/openfield/main.go:175-198`） |
| 不建立持久化连接 | `store.Open` 由 `store.Config` 驱动（`cmd/openfield/main.go:72-78`），`config` 包只提供字段值 |
| 不启动 HTTP / OAuth / TCP 监听 | 监听在 `cmd/openfield/main.go:100-100` 与 `cmd/openfield/main.go:109-113` 启动 |
| 不写日志文件、不切换全量报文调试 | 日志输出配置在 `cmd/openfield/main.go:44-65`，调试开关由 `cfg.Log.Debug` 与命令行 `-debug` 传入 `netx.SetDebug`（`cmd/openfield/main.go:44-46`） |
| 只做裁剪参数校验，不做全量语义校验 | `Load` 在 `yaml.Unmarshal` 后调用 `Validate` 检查裁剪半径与上限（`internal/config/config.go:307-325`、`internal/config/config.go:286-300`）；`SceneSyncTPS` 仍由 `NewEngine` 钳制（`internal/game/engine.go:133-152`） |
| 不热重载 | `Load` 在 `cmd/openfield/main.go:48` 调用一次，启动后只有 `language` 命令经 `SaveConsoleLanguage` 写回 `console.language`（`internal/config/config_save.go:30`） |
| 不发起版本更新检查请求 | `UpdateCheckConfig` 只保存开关，请求由 `internal/updatecheck` 用内置地址在启动后发起（`cmd/openfield/main.go:96-99`）；版本未知的提示不依赖此配置 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `cmd/openfield` | 命令行 `-config` 给出路径，加载出错时 `log.Fatalf` 终止启动；`Server.TablesPath` 与 `-tables` 共同决定数据源 | `cmd/openfield/main.go:42`、`cmd/openfield/main.go:47-50`、`cmd/openfield/main.go:82-86` |
| `internal/dispatch` | 注入 `*config.Config`，读取 `Dispatch` 与 `Server` 段 | `cmd/openfield/main.go:100`、`internal/dispatch/server.go:327`、`internal/dispatch/server.go:336` |
| `internal/game` | 注入 `*config.Config`，读取 `Gateway`、`Dispatch`、`Server`、`Gameplay` 与 `Commerce` 段 | `cmd/openfield/main.go:89`、`internal/game/engine.go:133-152` |
| `internal/netx` | 经 `main` 传入网关监听地址、压缩阈值与读超时 | `cmd/openfield/main.go:100-100` |
| `internal/store` | 经 `store.Config` 中转 `Storage` 段 | `cmd/openfield/main.go:72-78` |
| `gopkg.in/yaml.v3` | `Load` 用 `yaml.Unmarshal` 解析 YAML 字节 | `internal/config/config.go:15`、`internal/config/config.go:311` |
| `internal/updatecheck` | `cmd/openfield` 读取 `UpdateCheck.Enabled` 与 `UpdateCheck.URL` 决定是否启动检查，config 包不依赖 updatecheck | `cmd/openfield/main.go:100-100`、`internal/config/config.go:30` |

## 2. 核心数据结构与持久化

`Config` 的默认值由 `Default()`（`config.go:215-275`）赋值，未在该函数中赋值的字段取 Go 零值

字段合计 88 个：顶层 10 + `ServerConfig` 7 + `DispatchConfig` 17 + `GatewayConfig` 8 + `StorageConfig` 5 + `GameplayConfig` 1 + `CommerceConfig` 3 + `RewardGrant` 2 + `LogConfig` 6 + `PermissionConfig` 1 + `NoticeEntry` 22 + `NoticeContentItem` 2 + `LoginURLEntry` 2 + `ConsoleConfig` 1 + `UpdateCheckConfig` 1

### 2.1 `Config` 顶层段（`config.go:19-31`，10 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `server` | `Server` | `ServerConfig` | `ServerConfig{...}`（`config.go:195-202`） | 定义 `config.go:22` |
| `dispatch` | `Dispatch` | `DispatchConfig` | `DispatchConfig{...}`（`config.go:203-218`） | 定义 `config.go:23` |
| `gateway` | `Gateway` | `GatewayConfig` | `GatewayConfig{...}`（`config.go:219-225`） | 定义 `config.go:24` |
| `storage` | `Storage` | `StorageConfig` | `StorageConfig{...}`（`config.go:226-232`） | 定义 `config.go:25` |
| `gameplay` | `Gameplay` | `GameplayConfig` | `GameplayConfig{...}`（`config.go:233-235`） | 定义 `config.go:26` |
| `commerce` | `Commerce` | `CommerceConfig` | `CommerceConfig{...}`（`config.go:239-243`） | 定义 `config.go:27` |
| `log` | `Log` | `LogConfig` | `LogConfig{...}`（`config.go:244-250`） | 定义 `config.go:28` |
| `console` | `Console` | `ConsoleConfig` | `ConsoleConfig{Language: "en-US"}`（`config.go:256`） | 定义 `config.go:29`，结构定义 `config.go:303-305` |
| `update_check` | `UpdateCheck` | `UpdateCheckConfig` | `UpdateCheckConfig{Enabled: true}`（`config.go:252-254`） | 定义 `config.go:30`，结构定义 `config.go:36-40` |
| `permission` | `Permission` | `PermissionConfig` | `PermissionConfig{BootstrapAdminUIDs: nil}`（`config.go:270`） | 定义 `config.go:29`，结构定义 `config.go:48-50` |

### 2.2 `ServerConfig`（`config.go:89-100`，7 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `server.region` | `Region` | `string` | `"jp_global_prod"` | 定义 `config.go:90`，默认 `config.go:201` |
| `server.server_id` | `ServerID` | `string` | `"31000"` | 定义 `config.go:91`，默认 `config.go:202` |
| `server.program_version` | `ProgramVersion` | `string` | `"2026-10-24-12-00-58"` | 定义 `config.go:92`，默认 `config.go:203` |
| `server.patch_version` | `PatchVersion` | `string` | `"2026-11-25-17-28-12"` | 定义 `config.go:93`，默认 `config.go:204` |
| `server.tables_path` | `TablesPath` | `string` | `""` | 定义 `config.go:97`，未在 `Default()` 中赋值，与 `-tables` 同为空时服务端拒绝启动 |
| `server.memorial_mode` | `MemorialMode` | `bool` | `true` | 定义 `config.go:98`，默认 `config.go:205` |
| `server.open_gm` | `OpenGM` | `bool` | `false` | 定义 `config.go:99`，默认 `config.go:206` |

### 2.3 `DispatchConfig`（`config.go:148-166`，17 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:18881"` | 定义 `config.go:149`，默认 `config.go:204` |
| `dispatch.oauth_listen_addr` | `OAuthListenAddr` | `string` | `"0.0.0.0:443"` | 定义 `config.go:150`，默认 `config.go:205` |
| `dispatch.tls_cert_file` | `TLSCertFile` | `string` | `"./data/tls/server.crt"` | 定义 `config.go:151`，默认 `config.go:206` |
| `dispatch.tls_key_file` | `TLSKeyFile` | `string` | `"./data/tls/server.key"` | 定义 `config.go:152`，默认 `config.go:207` |
| `dispatch.tls_extra_hosts` | `TLSExtraHosts` | `[]string` | `nil` | 定义 `config.go:153`，`Default()` 字面量 `config.go:203-218` 未列该字段 |
| `dispatch.oauth_callback_hosts` | `OAuthCallbackHosts` | `[]string` | `nil` | 定义 `config.go:154`，`Default()` 字面量 `config.go:203-218` 未列该字段 |
| `dispatch.public_gate_ip` | `PublicGateIP` | `string` | `"127.0.0.1"` | 定义 `config.go:155`，默认 `config.go:208` |
| `dispatch.public_gate_port` | `PublicGatePort` | `int` | `11001` | 定义 `config.go:156`，默认 `config.go:209` |
| `dispatch.public_log_ip` | `PublicLogIP` | `string` | `"127.0.0.1"` | 定义 `config.go:157`，默认 `config.go:210` |
| `dispatch.public_log_port` | `PublicLogPort` | `int` | `21001` | 定义 `config.go:158`，默认 `config.go:211` |
| `dispatch.resource_base_urls` | `ResourceBaseURLs` | `[]string` | `[]string{"http://127.0.0.1:18881/Resources"}` | 定义 `config.go:159`，默认 `config.go:212` |
| `dispatch.photo_share_cdn_url` | `PhotoShareCDNURL` | `string` | `"http://127.0.0.1:18881/photo"` | 定义 `config.go:160`，默认 `config.go:213` |
| `dispatch.resources_dir` | `ResourcesDir` | `string` | `"./data/resources"` | 定义 `config.go:161`，默认 `config.go:214` |
| `dispatch.photo_dir` | `PhotoDir` | `string` | `"./data/photo"` | 定义 `config.go:162`，默认 `config.go:215` |
| `dispatch.notices` | `Notices` | `[]NoticeEntry` | `nil` | 定义 `config.go:163`，显式置 `nil` 于 `config.go:216` |
| `dispatch.login_urls` | `LoginURLs` | `[]LoginURLEntry` | `nil` | 定义 `config.go:164`，显式置 `nil` 于 `config.go:217` |
| `dispatch.mobile_default_account` | `MobileDefaultAccount` | `string` | `""` | 定义 `config.go:165`，`Default()` 字面量 `config.go:203-218` 未列该字段 |

### 2.4 `GatewayConfig`（`config.go:176-195`，8 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `gateway.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:11001"` | 定义 `config.go:172`，默认 `config.go:220` |
| `gateway.log_listen_addr` | `LogListenAddr` | `string` | `"0.0.0.0:21001"` | 定义 `config.go:173`，默认 `config.go:221` |
| `gateway.snappy_threshold_bytes` | `SnappyThresholdBytes` | `int` | `1024` | 定义 `config.go:174`，默认 `config.go:222` |
| `gateway.read_timeout_seconds` | `ReadTimeoutSeconds` | `int` | `300` | 定义 `config.go:175`，默认 `config.go:223` |
| `gateway.scene_sync_tps` | `SceneSyncTPS` | `int` | `5` | 定义 `config.go:181`，默认 `config.go:246` |
| `gateway.scene_sync_cull_enabled` | `SceneSyncCullEnabled` | `bool` | `true` | 定义 `config.go:185`，默认 `config.go:247` |
| `gateway.scene_sync_cull_radius_m` | `SceneSyncCullRadiusM` | `int` | `80` | 定义 `config.go:189`，默认 `config.go:248` |
| `gateway.scene_sync_cull_max_peers` | `SceneSyncCullMaxPeers` | `int` | `30` | 定义 `config.go:193`，默认 `config.go:249`，上限 `MaxSceneSyncCullPeers = 128`（`config.go:199`） |

裁剪半径取角色 LODGroup 末级距离的近似值，按水平 XZ 平面计算；关闭 `scene_sync_cull_enabled` 时不建网格，恢复未裁剪行为

### 2.5 `StorageConfig`（`config.go:182-188`，5 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `storage.driver` | `Driver` | `string` | `"sqlite"` | 定义 `config.go:183`，默认 `config.go:227` |
| `storage.dsn` | `DSN` | `string` | `"./data/openfield.db"` | 定义 `config.go:184`，默认 `config.go:228` |
| `storage.max_open_conns` | `MaxOpenConns` | `int` | `0` | 定义 `config.go:185`，默认 `config.go:229` |
| `storage.max_idle_conns` | `MaxIdleConns` | `int` | `0` | 定义 `config.go:186`，默认 `config.go:230` |
| `storage.conn_max_lifetime_seconds` | `ConnMaxLifetimeSeconds` | `int` | `3600` | 定义 `config.go:187`，默认 `config.go:231` |

### 2.6 `GameplayConfig`（`config.go:67-69`，1 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `gameplay.memorial_supply_mail` | `MemorialSupplyMail` | `bool` | `true` | 定义 `config.go:68`，默认 `config.go:234` |

### 2.7 `CommerceConfig`（`config.go:48-52`，3 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward` | `RedemptionCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | 定义 `config.go:49`，默认 `config.go:240` |
| `commerce.inherit_code_reward` | `InheritCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | 定义 `config.go:50`，默认 `config.go:241` |
| `commerce.recall_code_reward` | `RecallCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | 定义 `config.go:51`，默认 `config.go:242` |

### 2.8 `RewardGrant`（`config.go:57-60`，2 个字段；三类码奖励共用）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward[].item_id`（另含 inherit / recall） | `ItemID` | `uint32` | `101` | 定义 `config.go:58`，三个默认元素见 `config.go:240-242` |
| `commerce.redemption_code_reward[].count`（另含 inherit / recall） | `Count` | `int64` | `100` | 定义 `config.go:59`，三个默认元素见 `config.go:240-242` |

### 2.9 `LogConfig`（`config.go:74-81`，6 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `log.dir` | `Dir` | `string` | `"./logs"` | 定义 `config.go:75`，默认 `config.go:245` |
| `log.max_size_mb` | `MaxSizeMB` | `int` | `20` | 定义 `config.go:76`，默认 `config.go:246` |
| `log.max_backups` | `MaxBackups` | `int` | `10` | 定义 `config.go:77`，默认 `config.go:247` |
| `log.max_age_days` | `MaxAgeDays` | `int` | `14` | 定义 `config.go:78`，默认 `config.go:248` |
| `log.compress` | `Compress` | `bool` | `true` | 定义 `config.go:79`，默认 `config.go:255` |
| `log.debug` | `Debug` | `bool` | `false` | 定义 `config.go:80`，`Default()` 字面量 `config.go:244-250` 未列该字段 |

### 2.10 `NoticeEntry`（`config.go:110-133`，22 个字段）

`Notices` 默认 `nil`（`config.go:216`），因此下表各字段没有逐条默认值

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].notice_id` | `NoticeID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:111` |
| `dispatch.notices[].title` | `Title` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:112` |
| `dispatch.notices[].content` | `Content` | `[]NoticeContentItem` | 不适用（父级为 `nil`） | 定义 `config.go:113` |
| `dispatch.notices[].start_time` | `StartTime` | `int64` | 不适用（父级为 `nil`） | 定义 `config.go:114`，注释标明秒级 Unix 时间戳（`config.go:106`） |
| `dispatch.notices[].end_time` | `EndTime` | `int64` | 不适用（父级为 `nil`） | 定义 `config.go:115` |
| `dispatch.notices[].last_upd_time` | `LastUpdTime` | `int64` | 不适用（父级为 `nil`） | 定义 `config.go:116` |
| `dispatch.notices[].order_id` | `OrderID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:117`，与正文条目的 `order_id` 分属两层 |
| `dispatch.notices[].before_login_popup` | `BeforeLoginPopup` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:118` |
| `dispatch.notices[].after_login_popup` | `AfterLoginPopup` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:119` |
| `dispatch.notices[].is_popup` | `IsPopup` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:120` |
| `dispatch.notices[].is_maintenance` | `IsMaintenance` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:121` |
| `dispatch.notices[].image_url` | `ImageURL` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:122` |
| `dispatch.notices[].image_height` | `ImageHeight` | `int32` | 不适用（父级为 `nil`） | 定义 `config.go:123` |
| `dispatch.notices[].jump_type` | `JumpType` | `int32` | 不适用（父级为 `nil`） | 定义 `config.go:124` |
| `dispatch.notices[].jump_value` | `JumpValue` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:125` |
| `dispatch.notices[].channel` | `Channel` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:126` |
| `dispatch.notices[].ori_notice_id` | `OriNoticeID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:127` |
| `dispatch.notices[].language` | `Language` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:128` |
| `dispatch.notices[].condition` | `Condition` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:129` |
| `dispatch.notices[].priority` | `Priority` | `int32` | 不适用（父级为 `nil`） | 定义 `config.go:130` |
| `dispatch.notices[].refresh_red_point` | `RefreshRedPoint` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:131` |
| `dispatch.notices[].today_once_notice` | `TodayOnceNotice` | `bool` | 不适用（父级为 `nil`） | 定义 `config.go:132` |

### 2.11 `NoticeContentItem`（`config.go:100-103`，2 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].content[].order_id` | `OrderID` | `uint32` | 不适用（父级为 `nil`） | 定义 `config.go:101` |
| `dispatch.notices[].content[].text` | `Text` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:102` |

### 2.12 `LoginURLEntry`（`config.go:138-141`，2 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `dispatch.login_urls[].login_url` | `LoginURL` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:139` |
| `dispatch.login_urls[].name` | `Name` | `string` | 不适用（父级为 `nil`） | 定义 `config.go:140` |

### 2.13 持久化

| 事实 | 依据 |
| --- | --- |
| `Config` 由 `Default()` 在内存中分配，加载结果以指针返回 | `config.go:198-199`、`config.go:283` |
| `Load` 只读取 YAML 文件，不承担写文件职责 | `config.go:273`、`config.go:280` |
| `SaveConsoleLanguage` 在路径、解析与节点类型检查通过后只改写 `console.language` | `config_save.go:30-56` |
| 写回基于 `yaml.Node`，保留原注释、字段顺序与其他配置项 | `config_save.go:115-198` |
| 目标文件不存在或为空时创建最小 `console` 配置，缺少段或键时自动补齐 | `config_save.go:65-112`、`config_save.go:115-156` |
| 落盘使用同目录临时文件、`Sync` 与 `Rename`，目标存在时沿用原权限位 | `config_save.go:203-237` |
| 读取、解析、编码或落盘失败都返回错误，调用方保留当前会话语言 | `config_save.go:30-56`、`config_save.go:184-237` |
| `main` 把实际使用的 `*cfgPath` 注册为控制台语言 saver | `cmd/openfield/main.go:171-175` |
| 进程重启时重新执行 `Load`，先构造新的 `Default()` 再按 YAML 覆盖 | `config.go:268-284` |

### 2.14 `ConsoleConfig`（`config.go:297-299`，1 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `console.language` | `Language` | `string` | `"en-US"` | 定义 `config.go:304`，默认 `config.go:256` |

### 2.15 `UpdateCheckConfig`（`config.go:36-40`，1 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `update_check.enabled` | `Enabled` | `bool` | `true` | 定义 `config.go:37`，默认 `config.go:253`；默认开启，设为 `false` 可关闭，检查地址内置不接受配置 |

`update_check` 只有开关字段，两个检查地址由 `internal/updatecheck` 包内置且不接受配置；版本未知时无论开关如何都输出提示，关闭且版本已知时保持静默

`console.language` 支持 `zh-Hans`、`zh-Hant`、`ja-JP` 与 `en-US` 四种取值，控制台任意一条消息只输出其中一种语言；`zh-Hant` 与 `ja-JP` 仅按连字符形式解析，其他繁中或日文写法按未支持值回落到 `en-US`

`main` 通过 `console.NewWithLanguageAndPermissions(engine, cfg.Console.Language, permManager)` 把该值传给控制台（`cmd/openfield/main.go:171`）

语言选择优先级为运行时 `language` 命令 > `console.language` 配置 > 默认值 `en-US`

空值或未支持的值在控制台内回落到 `en-US`，命令详见 `docs/internal/console/console_i18n_zh-Hans.md`

`language` 命令先更新当前会话语言，再调用 saver 写回本次启动的 `-config` 文件

写回成功时新语言同时用于当前会话和下次启动，写回失败时当前会话继续使用新语言并输出含错误原因的警告

写回路径由 `cmd/openfield/main.go:171-175` 注册，文件处理由 `internal/config/config_save.go` 完成，控制台包不直接访问文件系统

### 2.16 `PermissionConfig`（`config.go:43-50`，1 个字段）

| YAML 键 | Go 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `permission.bootstrap_admin_uids` | `BootstrapAdminUIDs` | `[]uint32` | `nil` | 定义 `config.go:49`，默认 `config.go:270`；列表为空时不预置管理员，控制台 `op <uid>` 仍可授予 |

`permission` 只有预置列表字段，`cmd/openfield` 在存储打开后为每个 UID 授予 `permission.RootNodeID`，失败只记日志（`cmd/openfield/main.go:113-118`）

## 3. 协议与入口清单

配置模块不处理 MsgID，协议入口由 `internal/dispatch` 与 `internal/netx` 提供

### 3.1 入口清单

| 入口 | 调用点 | 行为 | 源码 |
| --- | --- | --- | --- |
| `-config` 命令行 flag | `cmd/openfield/main.go:43` | 默认路径 `./configs/config.yaml` | `cmd/openfield/main.go:43` |
| `config.Load(path string) (*Config, error)` | `cmd/openfield/main.go:48` | 加载配置；出错时 `log.Fatalf` 终止启动 | `cmd/openfield/main.go:48-51`、`config.go:268-284` |
| `config.Default() *Config` | `config.go:198` | 构造本地默认配置；`Load` 内与测试中直接调用 | `config.go:198-261`、`config.go:269` |
| `config.SaveConsoleLanguage(path, language string) error` | `cmd/openfield/main.go:171-175` | 供控制台 saver 调用，只写回 `console.language` | `config_save.go:30-56` |
| `(*ServerConfig).CurrentVersion() string` | `cmd/openfield/main.go:114` | 拼接客户端热更校验版本字符串 | `config.go:289-294`、`internal/dispatch/server.go:531` |

### 3.2 `Load` 分支（`config.go:307-325`）

| 条件 | 返回值 | 源码 |
| --- | --- | --- |
| `path == ""` | `cfg, nil`，其中 `cfg` 为 `Default()` | `config.go:264-266` |
| 文件不存在（`errors.Is(err, os.ErrNotExist)`） | `cfg, nil`，其中 `cfg` 为 `Default()` | `config.go:267-271` |
| 其他读文件错误 | `nil, fmt.Errorf("read config %s: %w", path, err)` | `config.go:272` |
| YAML 解析出错 | `nil, fmt.Errorf("parse yaml %s: %w", path, err)` | `config.go:274-276` |
| 解析成功 | YAML 覆盖后的 `cfg, nil` | `config.go:316` |
| 裁剪参数非法 | `nil, fmt.Errorf("validate yaml %s: %w", path, err)` | `config.go:317-319` |

### 3.3 校验规则

| 规则 | 源码事实 | 依据 |
| --- | --- | --- |
| 缺省键保留默认值 | 先 `cfg := Default()`，再 `yaml.Unmarshal(raw, cfg)`，YAML 未出现的键保留默认值 | `config.go:308`、`config.go:311` |
| 显式零值覆盖默认值 | YAML 写 `memorial_supply_mail: false` 得到 `false` | `config.go:311`、`internal/dispatch/server_test.go:544-555` |
| 未知键 | `Load` 调用 `yaml.Unmarshal`，未使用带 `KnownFields` 的解码器，源码中未见拒绝未知键的分支 | `config.go:311` |
| 裁剪范围与必填 | `Validate` 要求 `scene_sync_cull_radius_m > 0`，`scene_sync_cull_max_peers` 在 `1-128`；非法值返回错误而不回落默认值 | `config.go:286-300` |
| 语法错误 | `yaml.Unmarshal` 返回的错误被包装为 `parse yaml %s: %w` | `config.go:311-313` |

### 3.4 配置文件

| 文件 | 覆盖的 YAML 段 | 与源码默认值的差异 |
| --- | --- | --- |
| `configs/config.example.yaml` | `server`（含 `tables_path`）、`dispatch`、`gateway`、`storage`（仅 `driver` 与 `dsn`）、`gameplay`、`log`、`console`、`update_check`、`permission` | `server.tables_path: ""`，`gateway.read_timeout_seconds: 60`、同步与裁剪参数（`configs/config.example.yaml:57-79`），`console.language: "en-US"`，`update_check.enabled: true`，`bootstrap_admin_uids: []` 与默认值一致 |
| `configs/config.yaml` | `server`、`dispatch`、`gateway`；文件头注明为本地部署配置且被版本控制排除（`configs/config.yaml:1-2`） | `gateway.read_timeout_seconds: 60`（`configs/config.yaml:44`） |
| 两份文件共同未列的键 | `commerce` 段、`storage` 连接池字段、`dispatch.photo_share_cdn_url`、`dispatch.resources_dir`、`dispatch.mobile_default_account`、`log.debug` | 见 `config.go:231-255` 中对应的默认值 |

## 4. 配置表依赖

**配置可选择静态数据来源**

| 事实 | 依据 |
| --- | --- |
| 启动时先加载配置，随后按 `-tables` > `server.tables_path` 算出 `tablesPath` 并传给 `loadStaticData` | `cmd/openfield/main.go:47`、`cmd/openfield/main.go:82-86` |
| `loadStaticData(tablesPath)` 接收已解析的路径；空路径直接报错退出，非空路径只读该文件且失败不回退 | `cmd/openfield/main.go:174-198` |
| `internal/config` 中未见静态表读取代码，包导入只有 `errors`、`fmt`、`os`、`gopkg.in/yaml.v3` | `internal/config/config.go:10-16` |

配置项可改变静态数据的加载来源，也继续影响其使用方式

| 配置项 | 影响的静态数据或使用点 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Server.Region` | 启动日志与 1002 回包的 `region_name` | 作为区服标识上报；配置为空时 `region_name` 取 `example` | `cmd/openfield/main.go:86`、`internal/game/engine.go:1306-1308` |
| `Server.TablesPath` | `openfield` 启动时的协议数据来源 | 非空且未给 `-tables` 时读取该容器；两项都为空时拒绝启动；读取或解码失败直接终止 | `cmd/openfield/main.go:82-86`、`cmd/openfield/main.go:184-188` |
| `Server.MemorialMode` | 纪念服判定 | `e.cfg == nil || e.cfg.Server.MemorialMode` 为真时走纪念服分支 | `internal/game/engine.go:1212` |
| `Commerce.RedemptionCodeReward` / `InheritCodeReward` / `RecallCodeReward` | 码类奖励不来自客户端配置表（`config.go:41-47` 注释） | `commerceCodeRewards` 按码类型取配置，跳过 `ItemID == 0` 或 `Count <= 0` 的条目，无有效条目时拒绝兑换 | `internal/game/commerce_generic.go:411-435` |
| `Gameplay.MemorialSupplyMail` | 首次进入的全物品补给邮件 | 为 `false` 时不发该邮件 | `internal/game/mail_energy.go:284` |
| `Console.Language` | 交互式控制台输出语言 | 启动时传入 `console.NewWithLanguageAndPermissions`，运行时 `language` 命令通过 saver 写回同一配置项，并同步共享运行时语言 | `cmd/openfield/main.go:171`、`internal/console/console.go:825-843` |
| `Permission.BootstrapAdminUIDs` | 启动期预置管理员 | 逐项授予 `permission.RootNodeID`，单项失败只记录日志 | `cmd/openfield/main.go:113-118` |
| `Gateway.SceneSyncTPS` | 场景同步循环速率 | `<= 0` 取 `5`，`> 60` 钳到 `60` | `internal/game/engine.go:139-145` |
| `Gateway.SceneSyncCullEnabled` / `SceneSyncCullRadiusM` / `SceneSyncCullMaxPeers` | 1206 单包裁剪 | 关闭后每次 1206 携带该 tick 全部移动玩家；开启时按半径与单包人数上限裁剪 | `internal/game/engine.go:133-152`、`internal/game/scene.go:611-714` |
| `Dispatch.ResourcesDir` / `PhotoDir` | 静态文件目录，非游戏静态表 | 非空时分别挂载资源目录与照片目录 | `internal/dispatch/server.go:449-455` |
| `Dispatch.ResourceBaseURLs` | 客户端资源地址 | 依请求地址改写 loopback 主机 | `internal/dispatch/server.go:472-485` |

## 5. 关键调用链与状态机

### 5.1 启动加载链

触发点为 `cmd/openfield/main.go:43` 的 `-config` flag，终点为 `cmd/openfield/main.go:101-160` 的配置注入；`log.Fatalf` 在加载失败时终止启动（`cmd/openfield/main.go:48-51`）

```mermaid
graph TD
    cfg_flag[-config flag 默认路径 main.go:43] -->|config.Load| cfg_load[config.Load config.go:268]
    cfg_load -->|Default| cfg_default[Default config.go:198]
    cfg_load -->|os.ReadFile| cfg_read[ReadFile config.go:273]
    cfg_read -->|成功| cfg_unmarshal[yaml.Unmarshal config.go:280]
    cfg_read -->|os.ErrNotExist| cfg_return[返回 *Config]
    cfg_unmarshal --> cfg_return
    cfg_default --> cfg_return
    cfg_return -->|注入| cfg_consumers[store dispatch game netx main.go:101-160]
```

| 步骤 | 动作 | 源码 |
| --- | --- | --- |
| 1 | 解析命令行 flag，取 `-config` 与 `-tables` 路径 | `cmd/openfield/main.go:43-46` |
| 2 | 调用 `config.Load(*cfgPath)` | `cmd/openfield/main.go:48` |
| 3 | `Load` 先构造 `Default()` | `config.go:308` |
| 4 | 路径非空时读取文件，文件不存在时直接返回默认配置 | `config.go:309-316` |
| 5 | YAML 字节反序列化到已含默认值的 `cfg` | `config.go:311` |
| 6 | 调用 `Validate` 校验裁剪参数，非法值返回错误 | `config.go:317-319` |
| 7 | 返回 `*Config`，由 `main` 注入存储、引擎、Dispatch、两个 TCP 网关与控制台语言，并读取 `Server.TablesPath` | `config.go:331`、`cmd/openfield/main.go:101-160` |

### 5.2 `Load` 结果状态

| 状态 | 条件 | 结果 | 源码 |
| --- | --- | --- | --- |
| 默认路径空 | `path == ""` | 返回默认配置，`err == nil` | `config.go:308-310` |
| 文件缺失 | `os.ErrNotExist` | 返回默认配置，`err == nil` | `config.go:309-316` |
| 读取失败 | 非 `os.ErrNotExist` 的读错误 | 返回 `nil` 与包装后的错误 | `config.go:314` |
| 解析失败 | `yaml.Unmarshal` 返回错误 | 返回 `nil` 与包装后的错误 | `config.go:311-313` |
| 裁剪配置非法 | `Validate` 返回错误 | 返回 `nil` 与包装后的错误 | `config.go:317-319` |
| 成功 | 文件读取、解析与校验均无错误 | 返回被 YAML 覆盖的 `cfg` | `config.go:320` |

### 5.3 `CurrentVersion` 分支

| 条件 | 返回值 | 源码 |
| --- | --- | --- |
| `PatchVersion == ""` | `ProgramVersion` | `config.go:290-292` |
| `PatchVersion != ""` | `ProgramVersion + "_" + PatchVersion` | `config.go:293` |

调用点为启动日志（`cmd/openfield/main.go:114`）与 Dispatch 的强更及注册接口（`internal/dispatch/server.go:531`）

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 对象 | 事实 | 依据 |
| --- | --- | --- |
| 包级状态 | `config.go` 的导入为 `errors`、`fmt`、`os`、`gopkg.in/yaml.v3`，`config_save.go` 另导入 `bytes`、`path/filepath`、`strings`；两文件均未出现 `sync`、`atomic`、channel 或 goroutine | `config.go:10-14`、`config_save.go:16-24` |
| `Load` | 每次调用先构造新的 `Default()`，两次调用之间不共用 `Config` 实例 | `config.go:198-199`、`config.go:269` |
| 配置注入 | `*Config` 在启动阶段注入 `Engine` 与 `dispatch.Server` 并作为字段持有 | `cmd/openfield/main.go:131`、`cmd/openfield/main.go:135`、`internal/game/engine.go:72`、`internal/dispatch/server.go:327` |
| 测试快照 | 测试直接改写 `*Config` 字段构造快照 | `internal/game/commerce_generic_test.go:426-429`、`internal/game/mail_energy_test.go:45` |

无锁对象与加锁顺序，源码中未见对 `*Config` 的锁保护或原子替换

### 6.2 不变量

| 不变量 | 实现方式 | 源码 |
| --- | --- | --- |
| 加载失败不返回半填充配置 | `ReadFile` 失败与 `yaml.Unmarshal` 失败都返回 `nil, err` | `config.go:278`、`config.go:280-282` |
| YAML 未列出的键保留默认值 | 反序列化目标是已由 `Default()` 填充的 `cfg` | `config.go:269`、`config.go:280` |
| 空路径与文件缺失走同一默认配置 | 两个分支都返回 `Default()` 且不报错 | `config.go:270-272`、`config.go:273-279` |
| `CurrentVersion()` 对空 `PatchVersion` 不产生尾部下划线 | 空值分支直接返回 `ProgramVersion` | `config.go:290-293` |
| 三类码奖励的默认值一致 | 三个默认元素均为 `ItemID: 101`、`Count: 100` | `config.go:245-247` |
| `console.language` 缺省回落到 `en-US` | `Default()` 显式赋值 `en-US`，空值与未支持的值由 `ResolveLanguage` 回落到同一语言 | `config.go:286`、`internal/console/i18n.go:48` |
| 写回失败不丢当前会话语言 | `cmdLanguage` 先调用 `lang.set` 与通知回调，再调用 saver；错误只影响回执 | `internal/console/console.go:825-843` |
| `update_check` 缺省开启 | `UpdateCheckConfig` 的默认值为 `Enabled: true`，仅当显式写 `false` 时用空地址调用 `Check` 并保持静默；版本未知时仍输出提示 | `config.go:257-259`、`cmd/openfield/main.go:124-128` |
| API 失败可回退发布页 | 内置 API 失败时 `internal/updatecheck` 用内置发布页地址从 3xx 响应的 `Location` 路径直接取 tag，不请求目标 HTML 页；API 与回退各自有 5 秒超时，只写一条结果日志 | `internal/updatecheck/check.go`、`internal/updatecheck/fetch.go` |

## 7. 关联测试与验收命令

`internal/config/` 目录有 `config.go`、`config_save.go`、`messages.go` 与对应测试，覆盖 `server.tables_path`、`console.language`、`update_check` 的默认值、YAML 加载、语言写回、四语文案键集与裁剪校验；其他包中有直接调用 `config.Load` / `config.Default` 或读取配置字段的测试函数

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestMemorialSupplyMailDefault` | `Default()` 的 `MemorialSupplyMail` 为 `true`，YAML 显式写 `false` 后加载得到 `false` | `go test ./internal/dispatch -run TestMemorialSupplyMailDefault -count=1` |
| `TestTablesPathDefault` | `Default()` 的 `Server.TablesPath` 为空串 | `go test ./internal/config -run TestTablesPathDefault -count=1` |
| `TestTablesPathFromYAML` | YAML 显式配置的 `server.tables_path` 能被读到 | `go test ./internal/config -run TestTablesPathFromYAML -count=1` |
| `TestDispatchCompatibilityRoutes` | 由 `config.Default()` 驱动的热更与注册字段，包括 `currentVersion`、`server_id`、`open_gm` | `go test ./internal/dispatch -run TestDispatchCompatibilityRoutes -count=1` |
| `TestConfiguredNoticeAndPhoto` | `NoticeEntry` 配置驱动公告接口，`PhotoDir` 配置驱动照片文件读取 | `go test ./internal/dispatch -run TestConfiguredNoticeAndPhoto -count=1` |
| `TestOAuthRedirectWhitelist` | `TLSExtraHosts` 与 `OAuthCallbackHosts` 决定回调主机白名单 | `go test ./internal/dispatch -run TestOAuthRedirectWhitelist -count=1` |
| `TestRedemptionCodesGrantItems` | 三类码奖励按 `Commerce` 配置快照累加发放 | `go test ./internal/game -run TestRedemptionCodesGrantItems -count=1` |
| `TestMemorialSupplyMailDisabledSendsNoAllItemsMail` | `MemorialSupplyMail` 为 `false` 时不发全物品补给邮件 | `go test ./internal/game -run TestMemorialSupplyMailDisabledSendsNoAllItemsMail -count=1` |
| `TestMemorialSupplyMailEnabledKeepsAllItemsMail` | `MemorialSupplyMail` 为 `true` 时保留全物品补给邮件 | `go test ./internal/game -run TestMemorialSupplyMailEnabledKeepsAllItemsMail -count=1` |
| `TestConsoleLanguageDefault` | `Default()` 的 `Console.Language` 为 `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |
| `TestConsoleLanguageFromYAML` | YAML 显式配置、缺省段与空值的加载结果 | `go test ./internal/config -run TestConsoleLanguageFromYAML -count=1` |
| `TestSaveConsoleLanguagePreservesExistingDocument` | 写回更新 `console.language`，保留注释、其他字段与顶层顺序 | `go test ./internal/config -run TestSaveConsoleLanguagePreservesExistingDocument -count=1` |
| `TestSaveConsoleLanguageAddsMissingSectionAndKey` | 缺少 `console` 段或 `language` 键时自动补齐 | `go test ./internal/config -run TestSaveConsoleLanguageAddsMissingSectionAndKey -count=1` |
| `TestSaveConsoleLanguageHandlesMissingOrEmptyFile` | 目标文件缺失或为空时创建最小配置并可被 `Load` 读回 | `go test ./internal/config -run TestSaveConsoleLanguageHandlesMissingOrEmptyFile -count=1` |
| `TestUpdateCheckDefault` | `Default()` 的 `UpdateCheck.Enabled` 为 `true` | `go test ./internal/config -run TestUpdateCheckDefault -count=1` |
| `TestUpdateCheckFromYAML` | `update_check` 显式关闭、显式开启、缺省段与旧 URL 键被忽略的加载结果 | `go test ./internal/config -run TestUpdateCheckFromYAML -count=1` |
| `TestSceneSyncGatewayDefaults` | `scene_sync_tps` 为 `5`，裁剪默认开启，半径 `80`，上限 `30` | `go test ./internal/config -run TestSceneSyncGatewayDefaults -count=1` |
| `TestSceneSyncCullConfigValidation` | 非正半径、非正上限、超 `128` 上限均在 `Load` 时报错，显式关闭裁剪仍合法 | `go test ./internal/config -run TestSceneSyncCullConfigValidation -count=1` |
