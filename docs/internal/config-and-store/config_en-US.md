# Configuration Loading

> Source files: `internal/config/config.go`
> Baseline commit: `61f2604`
> Last verified: 2026-12-04

## 1. Module Positioning and Scope of Responsibilities

`internal/config` defines the server configuration schema, the local default configuration, and the YAML loading entry point; it is not responsible for loading static game tables, establishing external connections, or starting listeners

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Strongly typed configuration schema | `internal/config/config.go:19-28` | `Config` contains 8 section fields |
| Definitions of each section and nested structure | `internal/config/config.go:37-176`, `internal/config/config.go:284-286` | `CommerceConfig`, `RewardGrant`, `GameplayConfig`, `LogConfig`, `ServerConfig`, `NoticeContentItem`, `NoticeEntry`, `LoginURLEntry`, `DispatchConfig`, `GatewayConfig`, `StorageConfig`, `ConsoleConfig` |
| Local default configuration | `internal/config/config.go:182-242` | `Default()` returns `*Config` and assigns values field by field |
| YAML loading | `internal/config/config.go:249-265` | `Load(path)` returns `(*Config, error)` |
| Version string assembly | `internal/config/config.go:270-275` | `(*ServerConfig).CurrentVersion()` |

### 1.2 Out-of-Scope Items

| Out-of-Scope Item | Basis |
| --- | --- |
| Does not load static protocol descriptions or game tables | `loadStaticData()` takes no configuration parameter; data comes from `protocoldata.Load()`, `protocol.LoadRegistryBytes`, and `gamedata.LoadProtocolData` (`cmd/openfield/main.go:129-143`) |
| Does not establish persistent connections | `store.Open` is driven by `store.Config` (`cmd/openfield/main.go:72-78`); the `config` package only supplies field values |
| Does not start HTTP / OAuth / TCP listeners | Listeners are started at `cmd/openfield/main.go:93-95` and `cmd/openfield/main.go:109-113` |
| Does not write log files or toggle full-packet debugging | Log output is configured at `cmd/openfield/main.go:44-65`; the debug switch is passed to `netx.SetDebug` from `cfg.Log.Debug` and the `-debug` command-line flag (`cmd/openfield/main.go:44-46`) |
| Performs no semantic validation or range clamping | `Load` has only three paths: path checking, `os.ReadFile`, and `yaml.Unmarshal` (`internal/config/config.go:249-265`); range handling for `SceneSyncTPS` is at `internal/game/engine.go:103-109` |
| Does not write configuration files or hot-reload | The source only calls `os.ReadFile` (`internal/config/config.go:254`), and `Load` is called once at `cmd/openfield/main.go:40` |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Evidence |
| --- | --- | --- |
| `cmd/openfield` | The `-config` command-line flag supplies the path; on a loading error, `log.Fatalf` terminates startup | `cmd/openfield/main.go:36`, `cmd/openfield/main.go:40-43` |
| `internal/dispatch` | Receives an injected `*config.Config` and reads the `Dispatch` and `Server` sections | `cmd/openfield/main.go:93`, `internal/dispatch/server.go:327`, `internal/dispatch/server.go:336` |
| `internal/game` | Receives an injected `*config.Config` and reads the `Gateway`, `Dispatch`, `Server`, `Gameplay`, and `Commerce` sections | `cmd/openfield/main.go:89`, `internal/game/engine.go:102-115` |
| `internal/netx` | Receives the gateway listen address, compression threshold, and read timeout via `main` | `cmd/openfield/main.go:92-95` |
| `internal/store` | Passes the `Storage` section through `store.Config` | `cmd/openfield/main.go:72-78` |
| `gopkg.in/yaml.v3` | `Load` parses YAML bytes with `yaml.Unmarshal` | `internal/config/config.go:13`, `internal/config/config.go:261` |

## 2. Core Data Structures and Persistence

`Config` defaults are assigned by `Default()` (`config.go:182-242`), and fields not assigned in that function take their Go zero values

There are 79 fields in total: 8 top-level + 6 in `ServerConfig` + 17 in `DispatchConfig` + 5 in `GatewayConfig` + 5 in `StorageConfig` + 1 in `GameplayConfig` + 3 in `CommerceConfig` + 2 in `RewardGrant` + 6 in `LogConfig` + 22 in `NoticeEntry` + 2 in `NoticeContentItem` + 2 in `LoginURLEntry` + 1 in `ConsoleConfig`

### 2.1 `Config` Top-Level Sections (`config.go:19-28`, 8 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `server` | `Server` | `ServerConfig` | `ServerConfig{...}` (`config.go:184-191`) | Defined at `config.go:20` |
| `dispatch` | `Dispatch` | `DispatchConfig` | `DispatchConfig{...}` (`config.go:192-207`) | Defined at `config.go:21` |
| `gateway` | `Gateway` | `GatewayConfig` | `GatewayConfig{...}` (`config.go:208-214`) | Defined at `config.go:22` |
| `storage` | `Storage` | `StorageConfig` | `StorageConfig{...}` (`config.go:215-221`) | Defined at `config.go:23` |
| `gameplay` | `Gameplay` | `GameplayConfig` | `GameplayConfig{...}` (`config.go:222-224`) | Defined at `config.go:24` |
| `commerce` | `Commerce` | `CommerceConfig` | `CommerceConfig{...}` (`config.go:228-232`) | Defined at `config.go:25` |
| `log` | `Log` | `LogConfig` | `LogConfig{...}` (`config.go:233-239`) | Defined at `config.go:26` |
| `console` | `Console` | `ConsoleConfig` | `ConsoleConfig{Language: "en-US"}` (`config.go:240`) | Defined at `config.go:27`, structure at `config.go:284-286` |

### 2.2 `ServerConfig` (`config.go:77-84`, 6 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `server.region` | `Region` | `string` | `"jp_global_prod"` | Defined at `config.go:78`, default at `config.go:185` |
| `server.server_id` | `ServerID` | `string` | `"31000"` | Defined at `config.go:79`, default at `config.go:186` |
| `server.program_version` | `ProgramVersion` | `string` | `"2026-10-24-12-00-58"` | Defined at `config.go:80`, default at `config.go:187` |
| `server.patch_version` | `PatchVersion` | `string` | `"2026-11-25-17-28-12"` | Defined at `config.go:81`, default at `config.go:188` |
| `server.memorial_mode` | `MemorialMode` | `bool` | `true` | Defined at `config.go:82`, default at `config.go:189` |
| `server.open_gm` | `OpenGM` | `bool` | `false` | Defined at `config.go:83`, default at `config.go:190` |

### 2.3 `DispatchConfig` (`config.go:137-155`, 17 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:18881"` | Defined at `config.go:138`, default at `config.go:193` |
| `dispatch.oauth_listen_addr` | `OAuthListenAddr` | `string` | `"0.0.0.0:443"` | Defined at `config.go:139`, default at `config.go:194` |
| `dispatch.tls_cert_file` | `TLSCertFile` | `string` | `"./data/tls/server.crt"` | Defined at `config.go:140`, default at `config.go:195` |
| `dispatch.tls_key_file` | `TLSKeyFile` | `string` | `"./data/tls/server.key"` | Defined at `config.go:141`, default at `config.go:196` |
| `dispatch.tls_extra_hosts` | `TLSExtraHosts` | `[]string` | `nil` | Defined at `config.go:142`; not listed in the `Default()` literal at `config.go:192-207` |
| `dispatch.oauth_callback_hosts` | `OAuthCallbackHosts` | `[]string` | `nil` | Defined at `config.go:143`; not listed in the `Default()` literal at `config.go:192-207` |
| `dispatch.public_gate_ip` | `PublicGateIP` | `string` | `"127.0.0.1"` | Defined at `config.go:144`, default at `config.go:197` |
| `dispatch.public_gate_port` | `PublicGatePort` | `int` | `11001` | Defined at `config.go:145`, default at `config.go:198` |
| `dispatch.public_log_ip` | `PublicLogIP` | `string` | `"127.0.0.1"` | Defined at `config.go:146`, default at `config.go:199` |
| `dispatch.public_log_port` | `PublicLogPort` | `int` | `21001` | Defined at `config.go:147`, default at `config.go:200` |
| `dispatch.resource_base_urls` | `ResourceBaseURLs` | `[]string` | `[]string{"http://127.0.0.1:18881/Resources"}` | Defined at `config.go:148`, default at `config.go:201` |
| `dispatch.photo_share_cdn_url` | `PhotoShareCDNURL` | `string` | `"http://127.0.0.1:18881/photo"` | Defined at `config.go:149`, default at `config.go:202` |
| `dispatch.resources_dir` | `ResourcesDir` | `string` | `"./data/resources"` | Defined at `config.go:150`, default at `config.go:203` |
| `dispatch.photo_dir` | `PhotoDir` | `string` | `"./data/photo"` | Defined at `config.go:151`, default at `config.go:204` |
| `dispatch.notices` | `Notices` | `[]NoticeEntry` | `nil` | Defined at `config.go:152`; explicitly set to `nil` at `config.go:205` |
| `dispatch.login_urls` | `LoginURLs` | `[]LoginURLEntry` | `nil` | Defined at `config.go:153`; explicitly set to `nil` at `config.go:206` |
| `dispatch.mobile_default_account` | `MobileDefaultAccount` | `string` | `""` | Defined at `config.go:154`; not listed in the `Default()` literal at `config.go:192-207` |

### 2.4 `GatewayConfig` (`config.go:160-166`, 5 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `gateway.listen_addr` | `ListenAddr` | `string` | `"0.0.0.0:11001"` | Defined at `config.go:161`, default at `config.go:209` |
| `gateway.log_listen_addr` | `LogListenAddr` | `string` | `"0.0.0.0:21001"` | Defined at `config.go:162`, default at `config.go:210` |
| `gateway.snappy_threshold_bytes` | `SnappyThresholdBytes` | `int` | `1024` | Defined at `config.go:163`, default at `config.go:211` |
| `gateway.read_timeout_seconds` | `ReadTimeoutSeconds` | `int` | `300` | Defined at `config.go:164`, default at `config.go:212` |
| `gateway.scene_sync_tps` | `SceneSyncTPS` | `int` | `20` | Defined at `config.go:165`, default at `config.go:213` |

### 2.5 `StorageConfig` (`config.go:171-177`, 5 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `storage.driver` | `Driver` | `string` | `"sqlite"` | Defined at `config.go:172`, default at `config.go:216` |
| `storage.dsn` | `DSN` | `string` | `"./data/openfield.db"` | Defined at `config.go:173`, default at `config.go:217` |
| `storage.max_open_conns` | `MaxOpenConns` | `int` | `0` | Defined at `config.go:174`, default at `config.go:218` |
| `storage.max_idle_conns` | `MaxIdleConns` | `int` | `0` | Defined at `config.go:175`, default at `config.go:219` |
| `storage.conn_max_lifetime_seconds` | `ConnMaxLifetimeSeconds` | `int` | `3600` | Defined at `config.go:176`, default at `config.go:220` |

### 2.6 `GameplayConfig` (`config.go:56-58`, 1 field)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `gameplay.memorial_supply_mail` | `MemorialSupplyMail` | `bool` | `true` | Defined at `config.go:57`, default at `config.go:223` |

### 2.7 `CommerceConfig` (`config.go:37-41`, 3 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward` | `RedemptionCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | Defined at `config.go:38`, default at `config.go:229` |
| `commerce.inherit_code_reward` | `InheritCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | Defined at `config.go:39`, default at `config.go:230` |
| `commerce.recall_code_reward` | `RecallCodeReward` | `[]RewardGrant` | `[]RewardGrant{{ItemID: 101, Count: 100}}` | Defined at `config.go:40`, default at `config.go:231` |

### 2.8 `RewardGrant` (`config.go:46-49`, 2 fields; shared by all three code-reward types)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `commerce.redemption_code_reward[].item_id` (also inherit / recall) | `ItemID` | `uint32` | `101` | Defined at `config.go:47`; see `config.go:229-231` for the three default elements |
| `commerce.redemption_code_reward[].count` (also inherit / recall) | `Count` | `int64` | `100` | Defined at `config.go:48`; see `config.go:229-231` for the three default elements |

### 2.9 `LogConfig` (`config.go:63-70`, 6 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `log.dir` | `Dir` | `string` | `"./logs"` | Defined at `config.go:64`, default at `config.go:234` |
| `log.max_size_mb` | `MaxSizeMB` | `int` | `20` | Defined at `config.go:65`, default at `config.go:235` |
| `log.max_backups` | `MaxBackups` | `int` | `10` | Defined at `config.go:66`, default at `config.go:236` |
| `log.max_age_days` | `MaxAgeDays` | `int` | `14` | Defined at `config.go:67`, default at `config.go:237` |
| `log.compress` | `Compress` | `bool` | `true` | Defined at `config.go:68`, default at `config.go:238` |
| `log.debug` | `Debug` | `bool` | `false` | Defined at `config.go:69`; not listed in the `Default()` literal at `config.go:233-239` |

### 2.10 `NoticeEntry` (`config.go:99-122`, 22 fields)

`Notices` defaults to `nil` (`config.go:205`), so the fields below have no per-entry default values

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].notice_id` | `NoticeID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:100` |
| `dispatch.notices[].title` | `Title` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:101` |
| `dispatch.notices[].content` | `Content` | `[]NoticeContentItem` | Not applicable (parent is `nil`) | Defined at `config.go:102` |
| `dispatch.notices[].start_time` | `StartTime` | `int64` | Not applicable (parent is `nil`) | Defined at `config.go:103`; the comment marks it as a second-granularity Unix timestamp (`config.go:95`) |
| `dispatch.notices[].end_time` | `EndTime` | `int64` | Not applicable (parent is `nil`) | Defined at `config.go:104` |
| `dispatch.notices[].last_upd_time` | `LastUpdTime` | `int64` | Not applicable (parent is `nil`) | Defined at `config.go:105` |
| `dispatch.notices[].order_id` | `OrderID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:106`; it belongs to a different level from the `order_id` of the content entries |
| `dispatch.notices[].before_login_popup` | `BeforeLoginPopup` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:107` |
| `dispatch.notices[].after_login_popup` | `AfterLoginPopup` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:108` |
| `dispatch.notices[].is_popup` | `IsPopup` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:109` |
| `dispatch.notices[].is_maintenance` | `IsMaintenance` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:110` |
| `dispatch.notices[].image_url` | `ImageURL` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:111` |
| `dispatch.notices[].image_height` | `ImageHeight` | `int32` | Not applicable (parent is `nil`) | Defined at `config.go:112` |
| `dispatch.notices[].jump_type` | `JumpType` | `int32` | Not applicable (parent is `nil`) | Defined at `config.go:113` |
| `dispatch.notices[].jump_value` | `JumpValue` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:114` |
| `dispatch.notices[].channel` | `Channel` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:115` |
| `dispatch.notices[].ori_notice_id` | `OriNoticeID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:116` |
| `dispatch.notices[].language` | `Language` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:117` |
| `dispatch.notices[].condition` | `Condition` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:118` |
| `dispatch.notices[].priority` | `Priority` | `int32` | Not applicable (parent is `nil`) | Defined at `config.go:119` |
| `dispatch.notices[].refresh_red_point` | `RefreshRedPoint` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:120` |
| `dispatch.notices[].today_once_notice` | `TodayOnceNotice` | `bool` | Not applicable (parent is `nil`) | Defined at `config.go:121` |

### 2.11 `NoticeContentItem` (`config.go:89-92`, 2 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.notices[].content[].order_id` | `OrderID` | `uint32` | Not applicable (parent is `nil`) | Defined at `config.go:90` |
| `dispatch.notices[].content[].text` | `Text` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:91` |

### 2.12 `LoginURLEntry` (`config.go:127-130`, 2 fields)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `dispatch.login_urls[].login_url` | `LoginURL` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:128` |
| `dispatch.login_urls[].name` | `Name` | `string` | Not applicable (parent is `nil`) | Defined at `config.go:129` |

### 2.13 Persistence

| Fact | Basis |
| --- | --- |
| `Config` is allocated in memory by `Default()`, and the load result is returned as a pointer | `config.go:182-183`, `config.go:264` |
| `Load` only reads YAML files; no file-writing path appears in the source | `config.go:254` |
| The load result is injected into each module in `main` and is not written to a file or database | `cmd/openfield/main.go:72-95` |
| On process restart, `Load` runs again: a new `Default()` is constructed first and then overridden by the YAML | `config.go:250`, `config.go:261` |

### 2.14 `ConsoleConfig` (`config.go:284-286`, 1 field)

| YAML Key | Go Field | Type | Default Value | Notes |
| --- | --- | --- | --- | --- |
| `console.language` | `Language` | `string` | `"en-US"` | Defined at `config.go:285`, default at `config.go:240` |

`console.language` accepts only `zh-Hans` and `en-US`, and every console message renders in one of those languages

`main` passes the value to the console through `console.NewWithLanguage(engine, cfg.Console.Language)` (`cmd/openfield/main.go:115`)

The language priority is the runtime `language` command > the `console.language` configuration > the `en-US` default

An empty or unsupported value falls back to `en-US` in the console, and the command is documented at `docs/internal/console/console_i18n_en-US.md`

## 3. Protocol and Entry-Point Inventory

The configuration module does not handle MsgIDs, and protocol entry points are provided by `internal/dispatch` and `internal/netx`

### 3.1 Entry-Point Inventory

| Entry Point | Call Site | Behavior | Source |
| --- | --- | --- | --- |
| `-config` command-line flag | `cmd/openfield/main.go:36` | Default path `./configs/config.yaml` | `cmd/openfield/main.go:36`, `cmd/openfield/main.go:38` |
| `config.Load(path string) (*Config, error)` | `cmd/openfield/main.go:40` | Loads the configuration; on error, `log.Fatalf` terminates startup | `cmd/openfield/main.go:40-43`, `config.go:249-265` |
| `config.Default() *Config` | `config.go:182` | Constructs the local default configuration; called directly inside `Load` and in tests | `config.go:182-242`, `config.go:250` |
| `(*ServerConfig).CurrentVersion() string` | `cmd/openfield/main.go:86` | Assembles the version string used for client hot-update validation | `config.go:270-275`, `internal/dispatch/server.go:531` |

### 3.2 `Load` Branches (`config.go:249-265`)

| Condition | Return Value | Source |
| --- | --- | --- |
| `path == ""` | `cfg, nil`, where `cfg` is `Default()` | `config.go:251-253` |
| File does not exist (`errors.Is(err, os.ErrNotExist)`) | `cfg, nil`, where `cfg` is `Default()` | `config.go:254-258` |
| Other file-read error | `nil, fmt.Errorf("read config %s: %w", path, err)` | `config.go:259` |
| YAML parsing error | `nil, fmt.Errorf("parse yaml %s: %w", path, err)` | `config.go:261-263` |
| Parsing succeeds | `cfg, nil` after YAML overrides | `config.go:264` |

### 3.3 Validation Rules

| Rule | Source Fact | Basis |
| --- | --- | --- |
| Missing keys retain default values | `cfg := Default()` runs first, then `yaml.Unmarshal(raw, cfg)`; keys absent from the YAML retain their defaults | `config.go:250`, `config.go:261` |
| Explicit zero values override defaults | Writing `memorial_supply_mail: false` in YAML yields `false` | `config.go:261`, `internal/dispatch/server_test.go:544-555` |
| Unknown keys | `Load` calls `yaml.Unmarshal` and does not use a decoder with `KnownFields`; no branch rejecting unknown keys appears in the source | `config.go:261` |
| Range and required checks | No range checks or required-field checks appear in `Load`; clamping of `SceneSyncTPS` is at `internal/game/engine.go:103-109` | `config.go:249-265` |
| Syntax errors | Errors returned by `yaml.Unmarshal` are wrapped as `parse yaml %s: %w` | `config.go:261-263` |

### 3.4 Configuration Files

| File | YAML Sections Covered | Difference from Source Default Values |
| --- | --- | --- |
| `configs/config.example.yaml` | `server`, `dispatch`, `gateway`, `storage` (`driver` and `dsn` only), `gameplay`, `log`, `console` | `gateway.read_timeout_seconds: 60` (`configs/config.example.yaml:53`), `console.language: "en-US"` |
| `configs/config.yaml` | `server`, `dispatch`, `gateway`; the file header states that it is a local deployment configuration excluded from version control (`configs/config.yaml:1-2`) | `gateway.read_timeout_seconds: 60` (`configs/config.yaml:44`) |
| Keys omitted by both files | The `commerce` section, `storage` connection-pool fields, `dispatch.photo_share_cdn_url`, `dispatch.resources_dir`, `dispatch.mobile_default_account`, and `log.debug` | See the corresponding default values in `config.go:215-239` |

## 4. Configuration Table Dependencies

**No configuration-driven static table loading**

| Fact | Basis |
| --- | --- |
| Configuration is loaded at startup, then `loadStaticData()` is called, and `cfg` is not passed at the call site | `cmd/openfield/main.go:40`, `cmd/openfield/main.go:67` |
| `loadStaticData()` takes no parameters, and static data comes from containers bundled in the repository | `cmd/openfield/main.go:129-143`, `cmd/openfield/main.go:130` |
| No static-table reading code appears in `internal/config`; the package imports only `errors`, `fmt`, `os`, and `gopkg.in/yaml.v3` | `internal/config/config.go:8-14` |

Configuration items change how static data is used, not where it is loaded from

| Configuration Item | Affected Static Data or Use Site | Behavior | Source Evidence |
| --- | --- | --- | --- |
| `Server.Region` | Startup log and the `region_name` in the 1002 response packet | Reported as the server/region identifier; when the configuration value is empty, `region_name` takes `example` | `cmd/openfield/main.go:86`, `internal/game/engine.go:1306-1308` |
| `Server.MemorialMode` | Memorial-server determination | When `e.cfg == nil || e.cfg.Server.MemorialMode` is true, the memorial-server branch is taken | `internal/game/engine.go:1212` |
| `Commerce.RedemptionCodeReward` / `InheritCodeReward` / `RecallCodeReward` | Code-type rewards do not come from client configuration tables (comment at `config.go:30-36`) | `commerceCodeRewards` selects the configuration by code type, skips entries with `ItemID == 0` or `Count <= 0`, and rejects redemption when there are no valid entries | `internal/game/commerce_generic.go:411-435` |
| `Gameplay.MemorialSupplyMail` | All-items supply mail on first entry | When `false`, this mail is not sent | `internal/game/mail_energy.go:284` |
| `Console.Language` | Interactive console output language | Passed to `console.NewWithLanguage` at startup and overridable by the runtime `language` command | `cmd/openfield/main.go:115`, `internal/console/i18n.go:43` |
| `Gateway.SceneSyncTPS` | Scene-sync loop rate | `<= 0` takes `20`; `> 60` is clamped to `60` | `internal/game/engine.go:103-109` |
| `Dispatch.ResourcesDir` / `PhotoDir` | Static file directories, not game static tables | When non-empty, the resource directory and photo directory are mounted respectively | `internal/dispatch/server.go:449-455` |
| `Dispatch.ResourceBaseURLs` | Client resource addresses | Rewrites the loopback host according to the request address | `internal/dispatch/server.go:472-485` |

## 5. Key Call Chains and State Machines

### 5.1 Startup Loading Chain

The trigger is the `-config` flag at `cmd/openfield/main.go:36`, and the endpoint is configuration injection at `cmd/openfield/main.go:72-95`; `log.Fatalf` terminates startup when loading fails (`cmd/openfield/main.go:41-43`)

```mermaid
graph TD
    cfg_flag[-config flag default path main.go:36] -->|config.Load| cfg_load[config.Load config.go:249]
    cfg_load -->|Default| cfg_default[Default config.go:182]
    cfg_load -->|os.ReadFile| cfg_read[ReadFile config.go:254]
    cfg_read -->|success| cfg_unmarshal[yaml.Unmarshal config.go:261]
    cfg_read -->|os.ErrNotExist| cfg_return[return *Config]
    cfg_unmarshal --> cfg_return
    cfg_default --> cfg_return
    cfg_return -->|inject| cfg_consumers[store dispatch game netx main.go:72-95]
```

| Step | Action | Source |
| --- | --- | --- |
| 1 | Parse the command-line flag and obtain the `-config` path | `cmd/openfield/main.go:36-38` |
| 2 | Call `config.Load(*cfgPath)` | `cmd/openfield/main.go:40` |
| 3 | `Load` constructs `Default()` first | `config.go:250` |
| 4 | When the path is non-empty, read the file; when the file does not exist, return the default configuration directly | `config.go:251-258` |
| 5 | Deserialize the YAML bytes into `cfg`, which already holds default values | `config.go:261` |
| 6 | Return `*Config`, which `main` injects into storage, the engine, Dispatch, the two TCP gateways, and the console language | `config.go:264`, `cmd/openfield/main.go:72-95`, `cmd/openfield/main.go:115` |

### 5.2 `Load` Result States

| State | Condition | Result | Source |
| --- | --- | --- | --- |
| Default path empty | `path == ""` | Returns the default configuration, `err == nil` | `config.go:251-253` |
| File missing | `os.ErrNotExist` | Returns the default configuration, `err == nil` | `config.go:256-258` |
| Read failure | A read error other than `os.ErrNotExist` | Returns `nil` and a wrapped error | `config.go:259` |
| Parsing failure | `yaml.Unmarshal` returns an error | Returns `nil` and a wrapped error | `config.go:261-263` |
| Success | Neither file reading nor parsing produces an error | Returns `cfg` after YAML overrides | `config.go:264` |

### 5.3 `CurrentVersion` Branches

| Condition | Return Value | Source |
| --- | --- | --- |
| `PatchVersion == ""` | `ProgramVersion` | `config.go:271-273` |
| `PatchVersion != ""` | `ProgramVersion + "_" + PatchVersion` | `config.go:274` |

The call sites are the startup log (`cmd/openfield/main.go:86`) and Dispatch's forced-update and registration endpoints (`internal/dispatch/server.go:531`)

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Object | Fact | Basis |
| --- | --- | --- |
| Package-level state | `internal/config` imports only `errors`, `fmt`, `os`, and `gopkg.in/yaml.v3`; `sync`, `atomic`, channels, and goroutines do not appear in the source | `config.go:8-14`, all of `config.go` |
| `Load` | Each call constructs a new `Default()` first, and no `Config` instance is shared between calls | `config.go:182-183`, `config.go:250` |
| Configuration injection | During startup, `*Config` is injected into `Engine` and `dispatch.Server` and held as a field | `cmd/openfield/main.go:89`, `cmd/openfield/main.go:93`, `internal/game/engine.go:72`, `internal/dispatch/server.go:327` |
| Test snapshots | Tests directly rewrite `*Config` fields to build snapshots | `internal/game/commerce_generic_test.go:426-429`, `internal/game/mail_energy_test.go:45` |

There are no locked objects or lock ordering; no lock protection or atomic replacement of `*Config` appears in the source

### 6.2 Invariants

| Invariant | Implementation | Source |
| --- | --- | --- |
| A loading failure does not return a partially filled configuration | Both `ReadFile` failures and `yaml.Unmarshal` failures return `nil, err` | `config.go:259`, `config.go:261-263` |
| Keys absent from YAML retain their defaults | The deserialization target is `cfg` already filled by `Default()` | `config.go:250`, `config.go:261` |
| Empty path and missing file follow the same default configuration | Both branches return `Default()` without an error | `config.go:251-253`, `config.go:256-258` |
| `CurrentVersion()` does not produce a trailing underscore for an empty `PatchVersion` | The empty-value branch returns `ProgramVersion` directly | `config.go:271-274` |
| The three code-reward types share the same default values | All three default elements have `ItemID: 101` and `Count: 100` | `config.go:229-231` |
| A missing `console.language` falls back to `en-US` | `Default()` assigns `en-US`, and `ResolveLanguage` maps empty or unknown values to the same language | `config.go:240`, `internal/console/i18n.go:43` |

## 7. Associated Tests and Acceptance Commands

The `internal/config/` directory contains only `config.go`; no test file for this package appears. Other packages contain test functions that call `config.Load` / `config.Default` directly or read configuration fields

| Test Function | What It Verifies | Command |
| --- | --- | --- |
| `TestMemorialSupplyMailDefault` | `MemorialSupplyMail` from `Default()` is `true`; after YAML explicitly writes `false`, loading yields `false` | `go test ./internal/dispatch -run TestMemorialSupplyMailDefault -count=1` |
| `TestDispatchCompatibilityRoutes` | Hot-update and registration fields driven by `config.Default()`, including `currentVersion`, `server_id`, and `open_gm` | `go test ./internal/dispatch -run TestDispatchCompatibilityRoutes -count=1` |
| `TestConfiguredNoticeAndPhoto` | `NoticeEntry` configuration drives the notice endpoints, and `PhotoDir` configuration drives photo file reading | `go test ./internal/dispatch -run TestConfiguredNoticeAndPhoto -count=1` |
| `TestOAuthRedirectWhitelist` | `TLSExtraHosts` and `OAuthCallbackHosts` determine the callback-host allowlist | `go test ./internal/dispatch -run TestOAuthRedirectWhitelist -count=1` |
| `TestRedemptionCodesGrantItems` | The three code-reward types are granted cumulatively according to a `Commerce` configuration snapshot | `go test ./internal/game -run TestRedemptionCodesGrantItems -count=1` |
| `TestMemorialSupplyMailDisabledSendsNoAllItemsMail` | When `MemorialSupplyMail` is `false`, the all-items supply mail is not sent | `go test ./internal/game -run TestMemorialSupplyMailDisabledSendsNoAllItemsMail -count=1` |
| `TestMemorialSupplyMailEnabledKeepsAllItemsMail` | When `MemorialSupplyMail` is `true`, the all-items supply mail is kept | `go test ./internal/game -run TestMemorialSupplyMailEnabledKeepsAllItemsMail -count=1` |
| `TestConsoleLanguageDefault` | `Default()` has `Console.Language` set to `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |
| `TestConsoleLanguageFromYAML` | Loading results for explicit YAML values, a missing section, and an empty value | `go test ./internal/config -run TestConsoleLanguageFromYAML -count=1` |
