# Configuration Loading

> Source files: `internal/config/config.go`, `internal/config/config_save.go`, `internal/config/messages.go`
> Baseline commit: `4295a17`
> Last verified: 2026-12-07

## 1. Module Positioning and Scope of Responsibilities

`internal/config` defines the server configuration schema, the local default configuration, and the YAML loading entry point; it is not responsible for loading static game tables, establishing external connections, or starting listeners

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Strongly typed configuration schema | `internal/config/config.go:19-28` | `Config` contains 9 section fields |
| Definitions of each section and nested structure | `internal/config/config.go:38-205`, `internal/config/config.go:345-348` | `UpdateCheckConfig`, `CommerceConfig`, `RewardGrant`, `GameplayConfig`, `LogConfig`, `ServerConfig`, `NoticeContentItem`, `NoticeEntry`, `LoginURLEntry`, `DispatchConfig`, `GatewayConfig`, `StorageConfig`, `ConsoleConfig` |
| Local default configuration | `internal/config/config.go:215-275` | `Default()` returns `*Config` and assigns values field by field |
| YAML loading | `internal/config/config.go:307-325` | `Load(path)` returns `(*Config, error)` |
| Culling parameter validation | `internal/config/config.go:286-300` | `Validate()` checks a positive radius and `scene_sync_cull_max_peers` in `1-128` |
| Language write-back | `internal/config/config_save.go:30-56` | `SaveConsoleLanguage(path, language)` updates only `console.language` |
| Version string assembly | `internal/config/config.go:331-336` | `(*ServerConfig).CurrentVersion()` |

### 1.2 Out-of-Scope Items

| Out-of-Scope Item | Basis |
| --- | --- |
| Does not load static protocol descriptions or game tables | `loadStaticData(tablesPath)` only receives a resolved path, while `protocoldata.LoadFrom(path)`, `protocol.LoadRegistryBytes`, and `gamedata.LoadProtocolData` perform the data loading (`cmd/openfield/main.go:175-198`) |
| Does not establish persistent connections | `store.Open` is driven by `store.Config` (`cmd/openfield/main.go:72-78`); the `config` package only supplies field values |
| Does not start HTTP / OAuth / TCP listeners | Listeners are started at `cmd/openfield/main.go:100-100` and `cmd/openfield/main.go:109-113` |
| Does not write log files or toggle full-packet debugging | Log output is configured at `cmd/openfield/main.go:44-65`; the debug switch is passed to `netx.SetDebug` from `cfg.Log.Debug` and the `-debug` command-line flag (`cmd/openfield/main.go:44-46`) |
| Validates culling parameters only, not the whole schema | `Load` calls `Validate` after `yaml.Unmarshal` to check the culling radius and cap (`internal/config/config.go:307-325`, `internal/config/config.go:286-300`); `SceneSyncTPS` is still clamped by `NewEngine` (`internal/game/engine.go:133-152`) |
| Does not hot-reload | `Load` is called once at `cmd/openfield/main.go:48`, and after startup only the `language` command writes back `console.language` through `SaveConsoleLanguage` (`internal/config/config_save.go:30`) |
| Does not issue version update check requests | `UpdateCheckConfig` only stores the switch; requests are issued after startup by `internal/updatecheck` with built-in endpoints (`cmd/openfield/main.go:96-99`); the unknown-version prompt does not depend on this configuration |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Evidence |
| --- | --- | --- |
| `cmd/openfield` | The `-config` command-line flag supplies the path; on a loading error, `log.Fatalf` terminates startup, and `Server.TablesPath` together with `-tables` selects the data source | `cmd/openfield/main.go:42`, `cmd/openfield/main.go:47-50`, `cmd/openfield/main.go:82-86` |
| `internal/dispatch` | Receives an injected `*config.Config` and reads the `Dispatch` and `Server` sections | `cmd/openfield/main.go:100`, `internal/dispatch/server.go:327`, `internal/dispatch/server.go:336` |
| `internal/game` | Receives an injected `*config.Config` and reads the `Gateway`, `Dispatch`, `Server`, `Gameplay`, and `Commerce` sections | `cmd/openfield/main.go:89`, `internal/game/engine.go:133-152` |
| `internal/netx` | Receives the gateway listen address, compression threshold, and read timeout via `main` | `cmd/openfield/main.go:100-100` |
| `internal/store` | Passes the `Storage` section through `store.Config` | `cmd/openfield/main.go:72-78` |
| `gopkg.in/yaml.v3` | `Load` parses YAML bytes with `yaml.Unmarshal` | `internal/config/config.go:15`, `internal/config/config.go:311` |
| `internal/updatecheck` | `cmd/openfield` reads `UpdateCheck.Enabled` and `UpdateCheck.URL` to decide whether to start a check; the config package does not depend on updatecheck | `cmd/openfield/main.go:100-100`, `internal/config/config.go:30` |

## 2. Core Data Structures and Persistence

`Config` defaults are assigned by `Default()` (`config.go:215-275`), and fields not assigned in that function take their Go zero values

There are 88 fields in total: 10 top-level + 7 in `ServerConfig` + 17 in `DispatchConfig` + 8 in `GatewayConfig` + 5 in `StorageConfig` + 1 in `GameplayConfig` + 3 in `CommerceConfig` + 2 in `RewardGrant` + 6 in `LogConfig` + 1 in `PermissionConfig` + 22 in `NoticeEntry` + 2 in `NoticeContentItem` + 2 in `LoginURLEntry` + 1 in `ConsoleConfig` + 1 in `UpdateCheckConfig`

### 2.1 `Config` Top-Level Sections (`config.go:19-31`, 10 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `server` | `Server` | `ServerConfig` | `ServerConfig{...}` (`config.go:195-202`) | Defined at `config.go:22` |
| `dispatch` | `Dispatch` | `DispatchConfig` | `DispatchConfig{...}` (`config.go:203-218`) | Defined at `config.go:23` |
| `gateway` | `Gateway` | `GatewayConfig` | `GatewayConfig{...}` (`config.go:219-225`) | Defined at `config.go:24` |
| `storage` | `Storage` | `StorageConfig` | `StorageConfig{...}` (`config.go:226-232`) | Defined at `config.go:25` |
| `gameplay` | `Gameplay` | `GameplayConfig` | `GameplayConfig{...}` (`config.go:233-235`) | Defined at `config.go:26` |
| `commerce` | `Commerce` | `CommerceConfig` | `CommerceConfig{...}` (`config.go:239-243`) | Defined at `config.go:27` |
| `log` | `Log` | `LogConfig` | `LogConfig{...}` (`config.go:244-250`) | Defined at `config.go:28` |
| `console` | `Console` | `ConsoleConfig` | `ConsoleConfig{Language: "en-US"}` (`config.go:256`) | Defined at `config.go:29`, structure at `config.go:303-305` |
| `update_check` | `UpdateCheck` | `UpdateCheckConfig` | `UpdateCheckConfig{Enabled: true}` (`config.go:252-254`) | Defined at `config.go:30`, structure at `config.go:36-40` |
| `permission` | `Permission` | `PermissionConfig` | `PermissionConfig{BootstrapAdminUIDs: nil}` (`config.go:270`) | Defined at `config.go:29`, structure at `config.go:48-50` |

### 2.2 `ServerConfig` (`config.go:89-100`, 7 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `server.region` | `Region` | `string` | `"jp_global_prod"` | Defined at `config.go:90`, default at `config.go:201` |
| `server.server_id` | `ServerID` | `string` | `"31000"` | Defined at `config.go:91`, default at `config.go:202` |
| `server.program_version` | `ProgramVersion` | `string` | `"2026-10-24-12-00-58"` | Defined at `config.go:92`, default at `config.go:203` |
| `server.patch_version` | `PatchVersion` | `string` | `"2026-11-25-17-28-12"` | Defined at `config.go:93`, default at `config.go:204` |
| `server.tables_path` | `TablesPath` | `string` | `""` | Defined at `config.go:97`; not assigned in `Default()`, and the server refuses to start when both it and `-tables` are empty |
| `server.memorial_mode` | `MemorialMode` | `bool` | `true` | Defined at `config.go:98`, default at `config.go:205` |
| `server.open_gm` | `OpenGM` | `bool` | `false` | Defined at `config.go:99`, default at `config.go:206` |

### 2.3 `DispatchConfig` (`config.go:148-166`, 17 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:18881"` | Defined at `config.go:149`, default at `config.go:204` |
| `dispatch.oauth_listen_addr` | `OAuthListenAddr` | `string` | `"0.0.0.0:443"` | Defined at `config.go:150`, default at `config.go:205` |
| `dispatch.tls_cert_file` | `TLSCertFile` | `string` | `"./data/tls/server.crt"` | Defined at `config.go:151`, default at `config.go:206` |
| `dispatch.tls_key_file` | `TLSKeyFile` | `string` | `"./data/tls/server.key"` | Defined at `config.go:152`, default at `config.go:207` |
| `dispatch.tls_extra_hosts` | `TLSExtraHosts` | `[]string` | `nil` | Defined at `config.go:153`; not listed in the `Default()` literal at `config.go:203-218` |
| `dispatch.oauth_callback_hosts` | `OAuthCallbackHosts` | `[]string` | `nil` | Defined at `config.go:154`; not listed in the `Default()` literal at `config.go:203-218` |
| `dispatch.public_gate_ip` | `PublicGateIP` | `string` | `"127.0.0.1"` | Defined at `config.go:155`, default at `config.go:208` |
| `dispatch.public_gate_port` | `PublicGatePort` | `int` | `11001` | Defined at `config.go:156`, default at `config.go:209` |
| `dispatch.public_log_ip` | `PublicLogIP` | `string` | `"127.0.0.1"` | Defined at `config.go:157`, default at `config.go:210` |
| `dispatch.public_log_port` | `PublicLogPort` | `int` | `21001` | Defined at `config.go:158`, default at `config.go:211` |
| `dispatch.resource_base_urls` | `ResourceBaseURLs` | `[]string` | `[]string{"http://127.0.0.1:18881/Resources"}` | Defined at `config.go:159`, default at `config.go:212` |
| `dispatch.photo_share_cdn_url` | `PhotoShareCDNURL` | `string` | `"http://127.0.0.1:18881/photo"` | Defined at `config.go:160`, default at `config.go:213` |
| `dispatch.resources_dir` | `ResourcesDir` | `string` | `"./data/resources"` | Defined at `config.go:161`, default at `config.go:214` |
| `dispatch.photo_dir` | `PhotoDir` | `string` | `"./data/photo"` | Defined at `config.go:162`, default at `config.go:215` |
| `dispatch.notices` | `Notices` | `[]NoticeEntry` | `nil` | Defined at `config.go:163`; explicitly set to `nil` at `config.go:216` |
| `dispatch.login_urls` | `LoginURLs` | `[]LoginURLEntry` | `nil` | Defined at `config.go:164`; explicitly set to `nil` at `config.go:217` |
| `dispatch.mobile_default_account` | `MobileDefaultAccount` | `string` | `""` | Defined at `config.go:165`; not listed in the `Default()` literal at `config.go:203-218` |

### 2.4 `GatewayConfig` (`config.go:176-195`, 8 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `gateway.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:11001"` | Defined at `config.go:172`, default at `config.go:220` |
| `gateway.log_listen_addr` | `LogListenAddr` | `string` | `"0.0.0.0:21001"` | Defined at `config.go:173`, default at `config.go:221` |
| `gateway.snappy_threshold_bytes` | `SnappyThresholdBytes` | `int` | `1024` | Defined at `config.go:174`, default at `config.go:222` |
| `gateway.read_timeout_seconds` | `ReadTimeoutSeconds` | `int` | `300` | Defined at `config.go:175`, default at `config.go:223` |
| `gateway.scene_sync_tps` | `SceneSyncTPS` | `int` | `5` | Defined at `config.go:181`, default at `config.go:246` |
| `gateway.scene_sync_cull_enabled` | `SceneSyncCullEnabled` | `bool` | `true` | Defined at `config.go:185`, default at `config.go:247` |
| `gateway.scene_sync_cull_radius_m` | `SceneSyncCullRadiusM` | `int` | `80` | Defined at `config.go:189`, default at `config.go:248` |
| `gateway.scene_sync_cull_max_peers` | `SceneSyncCullMaxPeers` | `int` | `30` | Defined at `config.go:193`, default at `config.go:249`, upper bound `MaxSceneSyncCullPeers = 128` (`config.go:199`) |

The culling radius approximates the character LODGroup last-stage distance on the horizontal XZ plane; disabling `scene_sync_cull_enabled` builds no grid and restores the unculled behaviour

### 2.5 `StorageConfig` (`config.go:182-188`, 5 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `storage.driver` | `Driver` | `string` | `"sqlite"` | Defined at `config.go:183`, default at `config.go:227` |
| `storage.dsn` | `DSN` | `string` | `"./data/openfield.db"` | Defined at `config.go:184`, default at `config.go:228` |
| `storage.max_open_conns` | `MaxOpenConns` | `int` | `0` | Defined at `config.go:185`, default at `config.go:229` |
| `storage.max_idle_conns` | `MaxIdleConns` | `int` | `0` | Defined at `config.go:186`, default at `config.go:230` |
| `storage.conn_max_lifetime_seconds` | `ConnMaxLifetimeSeconds` | `int` | `3600` | Defined at `config.go:187`, default at `config.go:231` |

### 2.6 `GameplayConfig` (`config.go:67-69`, 1 field)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `gameplay.memorial_supply_mail` | `MemorialSupplyMail` | `bool` | `true` | Defined at `config.go:68`, default at `config.go:234` |

### 2.7 `CommerceConfig` (`config.go:48-52`, 3 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward` | `RedemptionCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | Defined at `config.go:49`, default at `config.go:240` |
| `commerce.inherit_code_reward` | `InheritCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | Defined at `config.go:50`, default at `config.go:241` |
| `commerce.recall_code_reward` | `RecallCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | Defined at `config.go:51`, default at `config.go:242` |

### 2.8 `RewardGrant` (`config.go:57-60`, 2 fields; shared by all three code-reward types)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward[].item_id` (also inherit / recall) | `ItemID` | `uint32` | `101` | Defined at `config.go:58`; see `config.go:240-242` for the three default elements |
| `commerce.redemption_code_reward[].count` (also inherit / recall) | `Count` | `int64` | `100` | Defined at `config.go:59`; see `config.go:240-242` for the three default elements |

### 2.9 `LogConfig` (`config.go:74-81`, 6 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `log.dir` | `Dir` | `string` | `"./logs"` | Defined at `config.go:75`, default at `config.go:245` |
| `log.max_size_mb` | `MaxSizeMB` | `int` | `20` | Defined at `config.go:76`, default at `config.go:246` |
| `log.max_backups` | `MaxBackups` | `int` | `10` | Defined at `config.go:77`, default at `config.go:247` |
| `log.max_age_days` | `MaxAgeDays` | `int` | `14` | Defined at `config.go:78`, default at `config.go:248` |
| `log.compress` | `Compress` | `bool` | `true` | Defined at `config.go:79`, default at `config.go:255` |
| `log.debug` | `Debug` | `bool` | `false` | Defined at `config.go:80`; not listed in the `Default()` literal at `config.go:244-250` |

### 2.10 `NoticeEntry` (`config.go:110-133`, 22 fields)

`Notices` defaults to `nil` (`config.go:216`), so the fields below have no per-entry default values

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].notice_id` | `NoticeID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:111` |
| `dispatch.notices[].title` | `Title` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:112` |
| `dispatch.notices[].content` | `Content` | `[]NoticeContentItem` | Not applicable (parent is `nil`) | Defined at `config.go:113` |
| `dispatch.notices[].start_time` | `StartTime` | `int64` | Not applicable (parent is `nil`) | Defined at `config.go:114`; the comment marks it as a second-granularity Unix timestamp (`config.go:106`) |
| `dispatch.notices[].end_time` | `EndTime` | `int64` | Not applicable (parent is `nil`) | Defined at `config.go:115` |
| `dispatch.notices[].last_upd_time` | `LastUpdTime` | `int64` | Not applicable (parent is `nil`) | Defined at `config.go:116` |
| `dispatch.notices[].order_id` | `OrderID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:117`; it belongs to a different level from the `order_id` of the content entries |
| `dispatch.notices[].before_login_popup` | `BeforeLoginPopup` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:118` |
| `dispatch.notices[].after_login_popup` | `AfterLoginPopup` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:119` |
| `dispatch.notices[].is_popup` | `IsPopup` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:120` |
| `dispatch.notices[].is_maintenance` | `IsMaintenance` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:121` |
| `dispatch.notices[].image_url` | `ImageURL` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:122` |
| `dispatch.notices[].image_height` | `ImageHeight` | `int32` | Not applicable (parent is `nil`) | Defined at `config.go:123` |
| `dispatch.notices[].jump_type` | `JumpType` | `int32` | Not applicable (parent is `nil`) | Defined at `config.go:124` |
| `dispatch.notices[].jump_value` | `JumpValue` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:125` |
| `dispatch.notices[].channel` | `Channel` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:126` |
| `dispatch.notices[].ori_notice_id` | `OriNoticeID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:127` |
| `dispatch.notices[].language` | `Language` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:128` |
| `dispatch.notices[].condition` | `Condition` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:129` |
| `dispatch.notices[].priority` | `Priority` | `int32` | Not applicable (parent is `nil`) | Defined at `config.go:130` |
| `dispatch.notices[].refresh_red_point` | `RefreshRedPoint` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:131` |
| `dispatch.notices[].today_once_notice` | `TodayOnceNotice` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:132` |

### 2.11 `NoticeContentItem` (`config.go:100-103`, 2 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].content[].order_id` | `OrderID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:101` |
| `dispatch.notices[].content[].text` | `Text` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:102` |

### 2.12 `LoginURLEntry` (`config.go:138-141`, 2 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.login_urls[].login_url` | `LoginURL` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:139` |
| `dispatch.login_urls[].name` | `Name` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:140` |

### 2.13 Persistence

| Fact | Basis |
| --- | --- |
| `Config` is allocated in memory by `Default()`, and the load result is returned as a pointer | `config.go:198-199`, `config.go:283` |
| `Load` only reads YAML files and does not take on file-writing responsibilities | `config.go:273`, `config.go:280` |
| `SaveConsoleLanguage` updates only `console.language` after path, parsing, and node-type checks pass | `config_save.go:30-56` |
| Write-back works on `yaml.Node` and preserves existing comments, field order, and other settings | `config_save.go:115-198` |
| A missing or empty target creates a minimal `console` configuration, and a missing section or key is filled in | `config_save.go:65-112`, `config_save.go:115-156` |
| Writing uses a temporary file in the same directory, `Sync`, and `Rename`, keeping the target permission bits when it exists | `config_save.go:203-237` |
| Read, parse, encode, or write failures return an error, and the caller keeps the current session language | `config_save.go:30-56`, `config_save.go:184-237` |
| `main` registers the actual `*cfgPath` as the console language saver | `cmd/openfield/main.go:171-175` |
| On process restart, `Load` runs again: a new `Default()` is constructed first and then overridden by the YAML | `config.go:268-284` |

### 2.14 `ConsoleConfig` (`config.go:297-299`, 1 field)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `console.language` | `Language` | `string` | `"en-US"` | Defined at `config.go:304`, default at `config.go:256` |

### 2.15 `UpdateCheckConfig` (`config.go:36-40`, 1 field)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `update_check.enabled` | `Enabled` | `bool` | `true` | Defined at `config.go:37`, default at `config.go:253`; on by default and set to `false` to turn off, with built-in endpoints that are not configurable |

`update_check` has only the switch field; both check endpoints are built into `internal/updatecheck` and are not configurable; an unknown version always prints a prompt regardless of the switch, and a known version with the switch off stays silent

`console.language` accepts `zh-Hans`, `zh-Hant`, `ja-JP`, and `en-US`, and every console message renders in one of those languages; `zh-Hant` and `ja-JP` are recognized only in hyphenated form, and other Traditional Chinese or Japanese spellings fall back to `en-US` as unsupported values

`main` passes the value to the console through `console.NewWithLanguageAndPermissions(engine, cfg.Console.Language, permManager)` (`cmd/openfield/main.go:171`)

The language priority is the runtime `language` command > the `console.language` configuration > the `en-US` default

An empty or unsupported value falls back to `en-US` in the console, and the command is documented at `docs/internal/console/console_i18n_en-US.md`

The `language` command updates the current session language first, then calls the saver to write back the `-config` file used for this start

A successful write applies the new language to both the current session and the next start, while a failed write keeps the new language in the current session and prints a warning with the cause

The write-back path is registered at `cmd/openfield/main.go:171-175` and file handling lives in `internal/config/config_save.go`, so the console package does not access the file system directly

### 2.16 `PermissionConfig` (`config.go:43-50`, 1 field)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `permission.bootstrap_admin_uids` | `BootstrapAdminUIDs` | `[]uint32` | `nil` | Defined at `config.go:49`, default at `config.go:270`; an empty list presets no administrator and the console `op <uid>` still grants one |

`permission` has only the bootstrap list; after storage opens, `cmd/openfield` grants `permission.RootNodeID` to each listed uid and only logs on failure (`cmd/openfield/main.go:113-118`)

## 3. Protocol and Entry-Point Inventory

The configuration module does not handle MsgIDs, and protocol entry points are provided by `internal/dispatch` and `internal/netx`

### 3.1 Entry-Point Inventory

| Entry Point | Call Site | Behavior | Source |
| --- | --- | --- | --- |
| `-config` command-line flag | `cmd/openfield/main.go:43` | Default path `./configs/config.yaml` | `cmd/openfield/main.go:43` |
| `config.Load(path string) (*Config, error)` | `cmd/openfield/main.go:48` | Loads the configuration; on error, `log.Fatalf` terminates startup | `cmd/openfield/main.go:48-51`, `config.go:268-284` |
| `config.Default() *Config` | `config.go:198` | Constructs the local default configuration; called directly inside `Load` and in tests | `config.go:198-261`, `config.go:269` |
| `config.SaveConsoleLanguage(path, language string) error` | `cmd/openfield/main.go:171-175` | Called by the console saver and writes back only `console.language` | `config_save.go:30-56` |
| `(*ServerConfig).CurrentVersion() string` | `cmd/openfield/main.go:114` | Assembles the version string used for client hot-update validation | `config.go:289-294`, `internal/dispatch/server.go:531` |

### 3.2 `Load` Branches (`config.go:307-325`)

| Condition | Return Value | Source |
| --- | --- | --- |
| `path == ""` | `cfg, nil`, where `cfg` is `Default()` | `config.go:264-266` |
| File does not exist (`errors.Is(err, os.ErrNotExist)`) | `cfg, nil`, where `cfg` is `Default()` | `config.go:267-271` |
| Other file-read error | `nil, fmt.Errorf("read config %s: %w", path, err)` | `config.go:272` |
| YAML parsing error | `nil, fmt.Errorf("parse yaml %s: %w", path, err)` | `config.go:274-276` |
| Parsing succeeds | `cfg, nil` after YAML overrides | `config.go:316` |
| Illegal culling configuration | `nil, fmt.Errorf("validate yaml %s: %w", path, err)` | `config.go:317-319` |

### 3.3 Validation Rules

| Rule | Source Fact | Basis |
| --- | --- | --- |
| Missing keys retain default values | `cfg := Default()` runs first, then `yaml.Unmarshal(raw, cfg)`; keys absent from the YAML retain their defaults | `config.go:308`, `config.go:311` |
| Explicit zero values override defaults | Writing `memorial_supply_mail: false` in YAML yields `false` | `config.go:311`, `internal/dispatch/server_test.go:544-555` |
| Unknown keys | `Load` calls `yaml.Unmarshal` and does not use a decoder with `KnownFields`; no branch rejecting unknown keys appears in the source | `config.go:311` |
| Culling range and required checks | `Validate` requires `scene_sync_cull_radius_m > 0` and `scene_sync_cull_max_peers` within `1-128`; invalid values return an error instead of falling back to defaults | `config.go:286-300` |
| Syntax errors | Errors returned by `yaml.Unmarshal` are wrapped as `parse yaml %s: %w` | `config.go:311-313` |

### 3.4 Configuration Files

| File | YAML Sections Covered | Difference from Source Default Values |
| --- | --- | --- |
| `configs/config.example.yaml` | `server` (including `tables_path`), `dispatch`, `gateway`, `storage` (`driver` and `dsn` only), `gameplay`, `log`, `console`, `update_check`, `permission` | `server.tables_path: ""`, `gateway.read_timeout_seconds: 60` and the sync/culling keys (`configs/config.example.yaml:57-79`), `console.language: "en-US"`, `update_check.enabled: true`, and `bootstrap_admin_uids: []` matching the default |
| `configs/config.yaml` | `server`, `dispatch`, `gateway`; the file header states that it is a local deployment configuration excluded from version control (`configs/config.yaml:1-2`) | `gateway.read_timeout_seconds: 60` (`configs/config.yaml:44`) |
| Keys omitted by both files | The `commerce` section, `storage` connection-pool fields, `dispatch.photo_share_cdn_url`, `dispatch.resources_dir`, `dispatch.mobile_default_account`, and `log.debug` | See the corresponding default values in `config.go:231-255` |

## 4. Configuration Table Dependencies

**Configuration selects the static data source**

| Fact | Basis |
| --- | --- |
| Configuration is loaded at startup, then `tablesPath` is resolved by `-tables` > `server.tables_path` and passed to `loadStaticData` | `cmd/openfield/main.go:47`, `cmd/openfield/main.go:82-86` |
| `loadStaticData(tablesPath)` receives a resolved path; an empty path exits with an error, while a non-empty path reads only that file and does not fall back on failure | `cmd/openfield/main.go:174-198` |
| No static-table reading code appears in `internal/config`; the package imports only `errors`, `fmt`, `os`, and `gopkg.in/yaml.v3` | `internal/config/config.go:10-16` |

Configuration items can change where static data is loaded from and continue to affect how it is used

| Configuration Item | Affected Static Data or Use Site | Behavior | Source Evidence |
| --- | --- | --- | --- |
| `Server.Region` | Startup log and the `region_name` in the 1002 response packet | Reported as the server/region identifier; when the configuration value is empty, `region_name` takes `example` | `cmd/openfield/main.go:86`, `internal/game/engine.go:1306-1308` |
| `Server.TablesPath` | The protocol data source at `openfield` startup | When non-empty and `-tables` is absent, it reads that container; both empty refuses to start; a read or decode failure terminates startup | `cmd/openfield/main.go:82-86`, `cmd/openfield/main.go:184-188` |
| `Server.MemorialMode` | Memorial-server determination | When `e.cfg == nil || e.cfg.Server.MemorialMode` is true, the memorial-server branch is taken | `internal/game/engine.go:1212` |
| `Commerce.RedemptionCodeReward` / `InheritCodeReward` / `RecallCodeReward` | Code-type rewards do not come from client configuration tables (comment at `config.go:41-47`) | `commerceCodeRewards` selects the configuration by code type, skips entries with `ItemID == 0` or `Count <= 0`, and rejects redemption when there are no valid entries | `internal/game/commerce_generic.go:411-435` |
| `Gameplay.MemorialSupplyMail` | All-items supply mail on first entry | When `false`, this mail is not sent | `internal/game/mail_energy.go:284` |
| `Console.Language` | Interactive console output language | Passed to `console.NewWithLanguageAndPermissions` at startup, and the runtime `language` command writes the same item back through its saver and synchronizes the shared runtime language | `cmd/openfield/main.go:171`, `internal/console/console.go:825-843` |
| `Permission.BootstrapAdminUIDs` | Bootstrap administrators at startup | Grants `permission.RootNodeID` per entry and only logs a single failure | `cmd/openfield/main.go:113-118` |
| `Gateway.SceneSyncTPS` | Scene-sync loop rate | `<= 0` takes `5`; `> 60` is clamped to `60` | `internal/game/engine.go:139-145` |
| `Gateway.SceneSyncCullEnabled` / `SceneSyncCullRadiusM` / `SceneSyncCullMaxPeers` | Per-packet 1206 culling | Disabled sends every mover per 1206; enabled culls by radius and the per-packet peer cap | `internal/game/engine.go:133-152`, `internal/game/scene.go:611-714` |
| `Dispatch.ResourcesDir` / `PhotoDir` | Static file directories, not game static tables | When non-empty, the resource directory and photo directory are mounted respectively | `internal/dispatch/server.go:449-455` |
| `Dispatch.ResourceBaseURLs` | Client resource addresses | Rewrites the loopback host according to the request address | `internal/dispatch/server.go:472-485` |

## 5. Key Call Chains and State Machines

### 5.1 Startup Loading Chain

The trigger is the `-config` flag at `cmd/openfield/main.go:43`, and the endpoint is configuration injection at `cmd/openfield/main.go:101-160`; `log.Fatalf` terminates startup when loading fails (`cmd/openfield/main.go:48-51`)

```mermaid
graph TD
    cfg_flag[-config flag default path main.go:43] -->|config.Load| cfg_load[config.Load config.go:268]
    cfg_load -->|Default| cfg_default[Default config.go:198]
    cfg_load -->|os.ReadFile| cfg_read[ReadFile config.go:273]
    cfg_read -->|success| cfg_unmarshal[yaml.Unmarshal config.go:280]
    cfg_read -->|os.ErrNotExist| cfg_return[return *Config]
    cfg_unmarshal --> cfg_return
    cfg_default --> cfg_return
    cfg_return -->|inject| cfg_consumers[store dispatch game netx main.go:101-160]
```

| Step | Action | Source |
| --- | --- | --- |
| 1 | Parse the command-line flags and obtain the `-config` and `-tables` paths | `cmd/openfield/main.go:43-46` |
| 2 | Call `config.Load(*cfgPath)` | `cmd/openfield/main.go:48` |
| 3 | `Load` constructs `Default()` first | `config.go:308` |
| 4 | When the path is non-empty, read the file; when the file does not exist, return the default configuration directly | `config.go:309-316` |
| 5 | Deserialize the YAML bytes into `cfg`, which already holds default values | `config.go:311` |
| 6 | Call `Validate` to check the culling parameters; invalid values return an error | `config.go:317-319` |
| 7 | Return `*Config`, which `main` injects into storage, the engine, Dispatch, the two TCP gateways, and the console language, and read `Server.TablesPath` | `config.go:331`, `cmd/openfield/main.go:101-160` |

### 5.2 `Load` Result States

| State | Condition | Result | Source |
| --- | --- | --- | --- |
| Default path empty | `path == ""` | Returns the default configuration, `err == nil` | `config.go:308-310` |
| File missing | `os.ErrNotExist` | Returns the default configuration, `err == nil` | `config.go:309-316` |
| Read failure | A read error other than `os.ErrNotExist` | Returns `nil` and a wrapped error | `config.go:314` |
| Parsing failure | `yaml.Unmarshal` returns an error | Returns `nil` and a wrapped error | `config.go:311-313` |
| Illegal culling configuration | `Validate` returns an error | Returns `nil` and a wrapped error | `config.go:317-319` |
| Success | File reading, parsing, and validation all succeed | Returns `cfg` after YAML overrides | `config.go:320` |

### 5.3 `CurrentVersion` Branches

| Condition | Return Value | Source |
| --- | --- | --- |
| `PatchVersion == ""` | `ProgramVersion` | `config.go:290-292` |
| `PatchVersion != ""` | `ProgramVersion + "_" + PatchVersion` | `config.go:293` |

The call sites are the startup log (`cmd/openfield/main.go:114`) and Dispatch's forced-update and registration endpoints (`internal/dispatch/server.go:531`)

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Object | Fact | Basis |
| --- | --- | --- |
| Package-level state | `config.go` imports `errors`, `fmt`, `os`, and `gopkg.in/yaml.v3`, while `config_save.go` also imports `bytes`, `path/filepath`, and `strings`; neither file uses `sync`, `atomic`, channels, or goroutines | `config.go:10-14`, `config_save.go:16-24` |
| `Load` | Each call constructs a new `Default()` first, and no `Config` instance is shared between calls | `config.go:198-199`, `config.go:269` |
| Configuration injection | During startup, `*Config` is injected into `Engine` and `dispatch.Server` and held as a field | `cmd/openfield/main.go:131`, `cmd/openfield/main.go:135`, `internal/game/engine.go:72`, `internal/dispatch/server.go:327` |
| Test snapshots | Tests directly rewrite `*Config` fields to build snapshots | `internal/game/commerce_generic_test.go:426-429`, `internal/game/mail_energy_test.go:45` |

There are no locked objects or lock ordering; no lock protection or atomic replacement of `*Config` appears in the source

### 6.2 Invariants

| Invariant | Implementation | Source |
| --- | --- | --- |
| A loading failure does not return a partially filled configuration | Both `ReadFile` failures and `yaml.Unmarshal` failures return `nil, err` | `config.go:278`, `config.go:280-282` |
| Keys absent from YAML retain their defaults | The deserialization target is `cfg` already filled by `Default()` | `config.go:269`, `config.go:280` |
| Empty path and missing file follow the same default configuration | Both branches return `Default()` without an error | `config.go:270-272`, `config.go:273-279` |
| `CurrentVersion()` does not produce a trailing underscore for an empty `PatchVersion` | The empty-value branch returns `ProgramVersion` directly | `config.go:290-293` |
| The three code-reward types share the same default values | All three default elements have `ItemID: 101` and `Count: 100` | `config.go:245-247` |
| A missing `console.language` falls back to `en-US` | `Default()` assigns `en-US`, and `ResolveLanguage` maps empty or unknown values to the same language | `config.go:286`, `internal/console/i18n.go:48` |
| A failed write-back does not lose the current session language | `cmdLanguage` calls `lang.set` and the notification callback first and then the saver, so the error affects only the receipt | `internal/console/console.go:825-843` |
| `update_check` is on by default | `UpdateCheckConfig` defaults to `Enabled: true`, and only an explicit `false` calls `Check` with empty URLs to stay silent; an unknown version still prints a prompt | `config.go:257-259`, `cmd/openfield/main.go:124-128` |
| API failure falls back to the release page | When the built-in API fails, `internal/updatecheck` takes the tag directly from the `Location` path of a 3xx response without requesting the target HTML page; the API and fallback each have a 5-second timeout and write one result log line | `internal/updatecheck/check.go`, `internal/updatecheck/fetch.go` |

## 7. Associated Tests and Acceptance Commands

The `internal/config/` directory contains `config.go`, `config_save.go`, `messages.go`, and their tests, covering defaults, YAML loading, language write-back, four-language message keys, and culling validation for `server.tables_path`, `console.language`, and `update_check`. Other packages contain test functions that call `config.Load` / `config.Default` directly or read configuration fields

| Test Function | What It Verifies | Command |
| --- | --- | --- |
| `TestMemorialSupplyMailDefault` | `MemorialSupplyMail` from `Default()` is `true`; after YAML explicitly writes `false`, loading yields `false` | `go test ./internal/dispatch -run TestMemorialSupplyMailDefault -count=1` |
| `TestTablesPathDefault` | `Server.TablesPath` from `Default()` is an empty string | `go test ./internal/config -run TestTablesPathDefault -count=1` |
| `TestTablesPathFromYAML` | An explicitly configured `server.tables_path` is loaded | `go test ./internal/config -run TestTablesPathFromYAML -count=1` |
| `TestDispatchCompatibilityRoutes` | Hot-update and registration fields driven by `config.Default()`, including `currentVersion`, `server_id`, and `open_gm` | `go test ./internal/dispatch -run TestDispatchCompatibilityRoutes -count=1` |
| `TestConfiguredNoticeAndPhoto` | `NoticeEntry` configuration drives the notice endpoints, and `PhotoDir` configuration drives photo file reading | `go test ./internal/dispatch -run TestConfiguredNoticeAndPhoto -count=1` |
| `TestOAuthRedirectWhitelist` | `TLSExtraHosts` and `OAuthCallbackHosts` determine the callback-host allowlist | `go test ./internal/dispatch -run TestOAuthRedirectWhitelist -count=1` |
| `TestRedemptionCodesGrantItems` | The three code-reward types are granted cumulatively according to a `Commerce` configuration snapshot | `go test ./internal/game -run TestRedemptionCodesGrantItems -count=1` |
| `TestMemorialSupplyMailDisabledSendsNoAllItemsMail` | When `MemorialSupplyMail` is `false`, the all-items supply mail is not sent | `go test ./internal/game -run TestMemorialSupplyMailDisabledSendsNoAllItemsMail -count=1` |
| `TestMemorialSupplyMailEnabledKeepsAllItemsMail` | When `MemorialSupplyMail` is `true`, the all-items supply mail is kept | `go test ./internal/game -run TestMemorialSupplyMailEnabledKeepsAllItemsMail -count=1` |
| `TestConsoleLanguageDefault` | `Default()` has `Console.Language` set to `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |
| `TestConsoleLanguageFromYAML` | Loading results for explicit YAML values, a missing section, and an empty value | `go test ./internal/config -run TestConsoleLanguageFromYAML -count=1` |
| `TestSaveConsoleLanguagePreservesExistingDocument` | Write-back updates `console.language` while keeping comments, other fields, and top-level order | `go test ./internal/config -run TestSaveConsoleLanguagePreservesExistingDocument -count=1` |
| `TestSaveConsoleLanguageAddsMissingSectionAndKey` | A missing `console` section or `language` key is filled in | `go test ./internal/config -run TestSaveConsoleLanguageAddsMissingSectionAndKey -count=1` |
| `TestSaveConsoleLanguageHandlesMissingOrEmptyFile` | A missing or empty target creates a minimal configuration that `Load` can read | `go test ./internal/config -run TestSaveConsoleLanguageHandlesMissingOrEmptyFile -count=1` |
| `TestUpdateCheckDefault` | `Default()` has `UpdateCheck.Enabled` set to `true` | `go test ./internal/config -run TestUpdateCheckDefault -count=1` |
| `TestUpdateCheckFromYAML` | Loading results for explicit `update_check` false and true values, a missing section, and ignored legacy URL keys | `go test ./internal/config -run TestUpdateCheckFromYAML -count=1` |
| `TestSceneSyncGatewayDefaults` | `scene_sync_tps` is `5`, culling is enabled by default, radius is `80`, and the cap is `30` | `go test ./internal/config -run TestSceneSyncGatewayDefaults -count=1` |
| `TestSceneSyncCullConfigValidation` | A non-positive radius, a non-positive cap, and a cap above `128` fail `Load`, while explicitly disabling culling stays valid | `go test ./internal/config -run TestSceneSyncCullConfigValidation -count=1` |
