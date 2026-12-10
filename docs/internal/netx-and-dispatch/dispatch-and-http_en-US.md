# HTTP Dispatch, Console, and Protocol Registry

> Source files: `internal/dispatch/server.go`, `internal/dispatch/tls.go`, `internal/console/console.go`, `internal/protocol/registry.go`
> Baseline commit: `b1de720`
> Last verified: 2026-12-07

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Description |
| --- | --- | --- |
| HTTP Dispatch compatibility routes | `internal/dispatch/server.go:411-459` | `registerRoutes` registers 30 `mux.HandleFunc` entries and 1 `mux.Handle` entry, covering startup validation, notices, HTTPDNS, static resources, and photo paths |
| PC SDK OAuth login page and redirect validation | `internal/dispatch/server.go:716-826`, `internal/dispatch/server.go:1112-1200` | `handleOAuthPage` validates `successUrl` / `cancelUrl`; the page script calls `/api/login`, displays failures in place, and requires a button click to cancel |
| Mobile QuickSDK v2 compatibility routes | `internal/dispatch/server.go:436-447`, `internal/dispatch/server.go:961-1083` | 6 login and registration routes, initialization, online reporting, and the `/v2/` fallback |
| Accounts and session tokens | `internal/dispatch/server.go:45-323` | `TokenStore` manages `UID`, `Username`, and `Token`; when `store.AccountStore` is injected, unified storage is used |
| Local 443 HTTPS certificate | `internal/dispatch/tls.go:25-94` | Loads existing certificate files when present; otherwise generates a self-signed ECDSA certificate and writes it to disk |
| Interactive console | `internal/console/console.go:164-215` | `Console.Execute` dispatches help, give, online, tp, ls, account, photo, tps, debug, language, and permission commands |
| Permission tree checks | `internal/permission/permission.go:1-311`, `internal/console/console_permission.go:1-175` | Nodes inherit through parent links, `op` / `deop` persist the admin grant in the archive, and the server console needs no permission check |
| Dynamic protocol registry | `internal/protocol/registry.go:48-377` | Loads FileDescriptorSet, builds bidirectional MsgID indexes, and encodes and decodes `PacketHead` and business payloads |

### 1.2 Scope of Non-Responsibility

| Non-Responsibility Item | Basis |
| --- | --- |
| Not responsible for TCP frame splitting, Snappy decompression on the read side, or session closure | Handled by `internal/netx/session.go`; see `docs/internal/netx-and-dispatch/netx_en-US.md` |
| Not responsible for `1001 VerifyLoginTokenReq` or subsequent business logic | The TCP entry point is at `internal/game/engine.go:438-439`, token validation is at `internal/game/engine.go:1109-1119`, and this module only provides `ResolveByToken` (`internal/dispatch/server.go:123-140`) |
| Not responsible for listening on the game TCP and log TCP ports | `cmd/openfield/main.go:94-95` constructs `netx.NewServer`, and `cmd/openfield/main.go:110-113` starts them |
| Not responsible for static table parsing | `loadStaticData` at `cmd/openfield/main.go:124-143` decodes the external OFPD container; this module does not read table files |
| Not responsible for interactive input of account credentials | `Console.Run` only reads lines from `io.Reader` (`internal/console/console.go:111-122`); issuance of `AccountSession` is handled by HTTP OAuth and `TokenStore` |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/store` | `TokenStore` reads and writes accounts and tokens through the `store.AccountStore` interface without opening the database directly | `internal/dispatch/server.go:58`, `internal/dispatch/server.go:86-101`, `cmd/openfield/main.go:72-88` |
| `internal/game` | The console calls the engine through an 18-method `Target` interface; the engine is also the holder of `TokenStore` | `internal/console/console.go:29-50`, `cmd/openfield/main.go:88-89`, `cmd/openfield/main.go:115-116` |
| `internal/permission` | The console calls grant, revoke, and node listing through `PermissionService`; the server console itself needs no permission check | `internal/console/console_permission.go:21-29`, `cmd/openfield/main.go:113-118` |
| `internal/netx` | The console's `debug` command calls `netx.SetDebug` / `netx.DebugEnabled` to toggle the global packet logging switch | `internal/console/console.go:22-23`, `internal/console/console.go:330-349` |
| `internal/protocol` | The registry is constructed at `cmd/openfield/main.go:135` and injected into the engine and the two TCP services; HTTP routes do not call the registry directly | `cmd/openfield/main.go:88-95` |
| `protocoldata` | Descriptor bytes come from `NetDescriptors()` of `protocoldata.LoadFrom(tablesPath)`; the registry does not parse the container format itself | `cmd/openfield/main.go:175-198` |

## 2. Core Data Structures and Persistence

### 2.1 `TokenStore` and `AccountSession`

The `AccountSession` definition is at `internal/dispatch/server.go:48-52`, and the `TokenStore` definition is at `internal/dispatch/server.go:57-63`

| Structure | Field | Type | Line | Description |
| --- | --- | --- | --- | --- |
| `AccountSession` | `UID` | `uint32` | 49 | Player ID; taken from `store.Account` when an account store is present, otherwise assigned by `nextUID.Add(1)` |
| `AccountSession` | `Username` | `string` | 50 | Login name; inputs to `IssueOrGet` / `Register` are processed with `strings.TrimSpace` (`server.go:82`, `server.go:235`) |
| `AccountSession` | `Token` | `string` | 51 | Login token; `randomHex(16)` generates a 32-character hexadecimal string (`server.go:317-321`) |
| `TokenStore` | `accounts` | `store.AccountStore` | 58 | When non-nil, unified storage takes precedence; when nil, only the in-memory maps are used |
| `TokenStore` | `mu` | `sync.RWMutex` | 59 | Protects `byUser` and `byToken` |
| `TokenStore` | `byUser` | `map[string]*AccountSession` | 60 | Map from username to session, written only on the no-account-store path (`server.go:103-117`, `server.go:257-266`) |
| `TokenStore` | `byToken` | `map[string]*AccountSession` | 61 | Map from token to session; `ResolveByToken` reads this map after a storage miss (`server.go:133-135`) |
| `TokenStore` | `nextUID` | `atomic.Uint32` | 62 | Set to `1000000` by `NewTokenStore` (`server.go:74`); the first allocation yields `1000001` |

`TokenStore` has 5 fields; its public methods are `IssueOrGet`, `ResolveByToken`, `ResolveByTokenOrSDKUID`, `DeleteAccountByUID`, `AccountExistsByUID`, `ChangePasswordByUID`, `ListAccounts`, `Register`, and `Authenticate` (`internal/dispatch/server.go:81-323`)

### 2.2 `Server` and `Console`

| Structure | Field | Type | Line | Description |
| --- | --- | --- | --- | --- |
| `Server` | `cfg` | `*config.Config` | 327 | Passed to `NewServer` so handlers can read runtime configuration |
| `Server` | `tokens` | `*TokenStore` | 328 | Used by OAuth login, token validation, and mobile login |
| `Server` | `srv` | `*http.Server` | 329 | HTTP listener instance, with address `cfg.Dispatch.ListenAddr` (`server.go:345`) |
| `Server` | `tlsSrv` | `*http.Server` | 330 | Constructed only when `cfg.Dispatch.OAuthListenAddr` is non-empty (`server.go:352-361`) |
| `Console` | `target` | `Target` | 54 | Injected via `New(target)` (`console.go:66-77`); the 18 methods are defined at `internal/console/console.go:29-50` |
| `Console` | `permissions` | `PermissionService` | 56 | Injected via `NewWithLanguageAndPermissions(target, rawLanguage, permissions)` (`console_permission.go:46-48`); the 4 methods are defined at `internal/console/console_permission.go:21-29` |

`Console`'s `Target` methods: `OnlinePlayers`, `GrantItem`, `GrantAllItems`, `TeleportPlayer`, `TeleportWorld`, `TeleportChannel`, `ListScenes`, `ListCharacters`, `ListItems`, `ResolveScene`, `SearchItems`, `CreateAccount`, `DeleteAccount`, `ChangeAccountPassword`, `ListAccounts`, `GrantCharacters`, `ServerStats`, and `ResetPhotoQuota` (`internal/console/console.go:29-50`)

### 2.3 Core Types of `protocol.Registry`

| Type | Field/Member | Type | Line | Description |
| --- | --- | --- | --- | --- |
| `Registry` | `Files` | `*protoregistry.Files` | 42 | Set of file descriptors after multiple rounds of topological registration (`registry.go:91-125`) |
| `Registry` | `ByMsgID` | `map[uint32]protoreflect.MessageDescriptor` | 43 | Forward index from MsgID to message descriptors |
| `Registry` | `ByFullName` | `map[protoreflect.FullName]uint32` | 44 | Reverse index from full message names to MsgID |
| `Registry` | `PacketHeadD` | `protoreflect.MessageDescriptor` | 45 | Frame-header descriptor named `PacketHead`; loading fails if it is missing (`registry.go:160-162`) |
| `PacketHead` | 6 `uint32` fields | See 2.4 | 29-36 | Decoded TCP frame header |
| `OpcodeEntry` | `MsgID`, `Name`, `FullName` | `uint32`, `string`, `string` | 357-361 | The sorted entries returned by `SortedOpcodes` |

MsgID Indexing Method

| Step | Action | Source Basis |
| --- | --- | --- |
| 1 | Traverse the extension definitions of `FileDescriptorSet` to find the field number named `msg_id` whose extension target is `google.protobuf.MessageOptions` | `internal/protocol/registry.go:79-86` |
| 2 | Pre-register the standard `descriptor.proto`, then register the remaining files in at most 16 rounds of topological order | `internal/protocol/registry.go:91-125` |
| 3 | Recursively traverse all message descriptors, writing the one named `PacketHead` into `PacketHeadD` | `internal/protocol/registry.go:136-158` |
| 4 | Read a varint by extension number from the unknown fields of `MessageOptions`; when the value is non-zero, write both `ByMsgID[id]` and `ByFullName[FullName]` | `internal/protocol/registry.go:143-150`, `internal/protocol/registry.go:166-188` |
| 5 | `SortedOpcodes` copies `ByMsgID` and sorts it in ascending `MsgID` order, leaving the original map unchanged | `internal/protocol/registry.go:366-377` |

`LoadRegistry(descriptorSetPath)` reads a file and then calls `LoadRegistryBytes` (`registry.go:53-63`); `LoadRegistryBytes(raw)` parses in-memory bytes directly (`registry.go:70-164`)

### 2.4 `PacketHead` Fields

Field definitions are at `internal/protocol/registry.go:29-36`, the decode mapping at `internal/protocol/registry.go:213-220`, and the encode mapping at `internal/protocol/registry.go:280-285`

| Field | Type | Descriptor Field Name | Meaning | Value Notes |
| --- | --- | --- | --- | --- |
| `MsgID` | `uint32` | `msg_id` | Message number | After decoding, used for `ByMsgID` lookup (`registry.go:239`) |
| `Flag` | `uint32` | `flag` | Payload format flag | The read path decides whether to Snappy-decompress based on `flag&1` (`registry.go:232`) |
| `BodyLen` | `uint32` | `body_len` | Payload byte count | Used by the TCP read side for validation and allocation; see `docs/internal/netx-and-dispatch/netx_en-US.md:125` |
| `SeqID` | `uint32` | `seq_id` | Sequence number | One of the frame-header fields; this package does not increment it |
| `PacketID` | `uint32` | `packet_id` | Packet number | One of the frame-header fields; used to pair requests with responses |
| `TotalPackCount` | `uint32` | `total_pack_count` | Total packet count | Filled by `DecodePacketHead` (`registry.go:219`); the encode side writes this field (`registry.go:285`) |

The `setU32` of `EncodePacketHead` skips writing when the value is 0 (`registry.go:265-268`); supported field types are `Uint32Kind` / `Fixed32Kind` and `Int32Kind` / `Sint32Kind` / `Sfixed32Kind`, and the remaining types are not written (`registry.go:273-278`)

### 2.5 Persistence

| Object | Persistence Location | Basis |
| --- | --- | --- |
| `TokenStore` (`accounts != nil`) | The database behind `store.AccountStore`; accounts and tokens are written via `CreateAccount` / `UpdateAccountToken` / `UpdateAccountPasswordByUID` / `DeleteAccountByUID` | `internal/dispatch/server.go:86-101`, `internal/dispatch/server.go:196-200`, `internal/dispatch/server.go:245-255` |
| `TokenStore` (`accounts == nil`) | Only the in-memory maps `byUser` / `byToken`; empty after a process restart | `internal/dispatch/server.go:103-117`, `internal/dispatch/server.go:257-266` |
| `Server` / `Console` / `Registry` | Purely in-memory structures, assembled at startup by constructors or `New` | `internal/dispatch/server.go:336-363`, `internal/console/console.go:56-61`, `internal/protocol/registry.go:127-131` |
| TLS certificate and private key | Loaded when `cfg.Dispatch.TLSCertFile` / `TLSKeyFile` are both non-empty and both files exist; otherwise generated, and written back to the files when both paths are non-empty | `internal/dispatch/tls.go:26-32`, `internal/dispatch/tls.go:86-91` |
| Photo files | The `cfg.Dispatch.PhotoDir` directory, created with `MkdirAll` at startup | `internal/dispatch/server.go:453-458` |

Password hashing: `hashPassword` generates a 16-byte salt and stores `salt$hex(sha256(salt + ":" + password))`; `verifyPassword` compares with `subtle.ConstantTimeCompare` (`internal/dispatch/server.go:301-315`)

## 3. Protocol and Entry Point Inventory

### 3.1 HTTP Route Table

`registerRoutes` registers 31 routes in total: 30 `mux.HandleFunc` entries and 1 `mux.Handle` entry (`internal/dispatch/server.go:411-459`); only `/api/register` and `/api/login` check `r.Method` on the first line of their handlers, while the other handler functions do not read `r.Method` (`internal/dispatch/server.go:829`, `internal/dispatch/server.go:853`)

| Method | Path | Request Fields | Response Fields | Purpose |
| --- | --- | --- | --- | --- |
| Not validated | `/` | None | Text `OpenField Dispatch OK`, `Content-Type: text/plain; charset=utf-8` | Root-path health check; returns 404 when `r.URL.Path != "/"` (`server.go:461-468`) |
| Not validated | `/dispatch/client_hot_update` | Form/query `version`, `version2`, `os`, `accountType`; `version` and `os` participate in `resolveClientVersion` | `status`, `message`, `hotOssUrl`, `currentVersion`, `server`, `ssAppId`, `ssServerUrl`, `open_gm`, `open_error_log`, `open_netConnecting_log`, `ipAddress`, `payUrl`, `isTestServer`, `error_log_level`, `server_id`, `open_cs`, `serverTime` (Unix milliseconds) | Delivers hot-update and server/region information (`server.go:470-499`, `server.go:527-551`) |
| Not validated | `/dispatch/region_info` | Form/query `version`, `os`, `accountType` (used for logging and version calculation) | `status`, `message`, `gate_tcp_ip`, `gate_tcp_port`, `is_server_open`, `text`, `client_log_tcp_ip`, `client_log_tcp_port`, `currentVersion`, `photo_share_cdn_url` | Delivers gateway address and server-open status (`server.go:501-520`) |
| Not validated | `/dispatch/get_login_url_list` | None | `data`, with element fields `loginUrl` and `name` | Login entry list; outputs an empty array when `LoginURLs` is nil (`server.go:603-611`) |
| Not validated | `/dispatch/get_notice_list` | None | `data` (array of notice entries), `serverTime` (Unix milliseconds) | Notice list; outputs an empty array when `Notices` is nil (`server.go:613-622`) |
| Not validated | `/dispatch/get_notice_url_list` | None | `data` (empty array of strings) | Notice image list, containing only the `data` key (`server.go:624-628`) |
| Not validated | `/Packages/ForceUpdateConfig.json` | None | `ChannelForceUpdateConfigs` (empty array) | Fallback for forced-update configuration, avoiding a 404 that would trigger the client's forced-update prompt (`server.go:630-637`) |
| Not validated | `/resolve` | Query `domain`; uses `example.com` when empty | `host`, `ttl` (`60`), `ips`, `cip`, `cl` (`[3]`) | Offline HTTPDNS fallback, echoing `domain` into `host` (`server.go:639-666`) |
| Not validated | `/openapi/oauth` | Query `successUrl`, `cancelUrl` | HTML page with placeholders `__SUCCESS_URL__`, `__CANCEL_URL__`, `__CANCEL_BUTTON__`, and `__ALLOW_SUFFIX__` replaced | PC SDK OAuth login page with no redirect on failure (`server.go:723-766`) |
| Not validated | `/open/oauth` | Same as `/openapi/oauth` | Same as `/openapi/oauth` | Alias of the OAuth login page, sharing `handleOAuthPage` (`server.go:424-425`) |
| POST; other methods 405 | `/api/register` | JSON request body `username`, `password` | `success`, `successUrl`; on failure `success`, `msg` | Creates an account with a password hash and delivers the login-success URL (`server.go:828-850`) |
| POST; other methods 405 | `/api/login` | JSON request body `email`, `username`, `password`; uses `username` when `email` is empty | `success`, `successUrl`; on failure `success`, `msg` | Validates the password and issues a new token (`server.go:852-879`) |
| Not validated | `/loginSuccess.html` | None | HTTP 200 with an empty response body | Login-success callback landing page (`server.go:891-893`) |
| Not validated | `/loginCancel.html` | None | HTTP 200 with an empty response body | Login-cancel callback landing page (`server.go:891-893`) |
| Not validated | `/userCenter/onlineHeartbeat` | None | `status`, `data.needLogout`, `data.needLogoutTip`, `message` | PC SDK online heartbeat (`server.go:895-904`) |
| Not validated | `/onlineHeartbeat` | None | Same as `/userCenter/onlineHeartbeat` | Alias of the heartbeat endpoint (`server.go:430-431`) |
| Not validated | `/openCenter/checkToken` | Query `token`, `userToken`, `authToken`; takes the first non-empty value in order | `status`, `data.valid`, `message`; missing token is `missing token`, unknown token is `invalid token` | Token validity check (`server.go:906-935`) |
| Not validated | `/openCenter/setGameRoleInfo` | None (the handler does not read parameters) | `code` (`0`) | Acknowledgment of role information reporting (`server.go:937-939`) |
| Not validated | `/sync` | None | `status`, `data` (null), `message` (`role up success`) | Acknowledgment of role information synchronization (`server.go:941-947`) |
| Not validated | `/config` | None | `code`, `data.server_timestamp` (Unix milliseconds), `data.sync_batch_size` (`100`), `data.sync_interval` (`90`), `msg` | SDK configuration delivery (`server.go:949-959`) |
| Not validated | `/v2/system/init` | None | `result`, `data.countryCode`, `data.first_install`, `data.pt_ver.*`, `data.log_tps`, `data.pt_config.trashTime`, `data.reqt_ip`, `error.id`, `error.message` | QuickSDK v2 initialization (`server.go:961-990`) |
| Not validated | `/v2/user/registerVisitor` | None (the handler does not read request fields) | `result`, `data.checkRealName`, `data.auth_token`, `data.user_data.*`, `data.user_data.bindInfo.*`, `error.id`, `error.message`; `isGuest` is `"1"`, `bem.isBind` is `0` | Registers a guest and issues a local token via `handleMobileSDKLogin(true)` (`server.go:997-1067`) |
| Not validated | `/v2/user/loginByName` | None | Same as `/v2/user/registerVisitor`; `isGuest` is `"0"`, `bem.isBind` is `1` | Login by name via `handleMobileSDKLogin(false)` (`server.go:441`) |
| Not validated | `/v2/user/registerByName` | None | Same as `/v2/user/loginByName` | Registration by name, sharing the same handler function (`server.go:442`) |
| Not validated | `/v2/user/register` | None | Same as `/v2/user/loginByName` | Registration endpoint, sharing the same handler function (`server.go:443`) |
| Not validated | `/v2/user/autoLogin` | None | Same as `/v2/user/loginByName` | Automatic login, sharing the same handler function (`server.go:444`) |
| Not validated | `/v2/user/loginByToken` | None | Same as `/v2/user/loginByName` | Token login, sharing the same handler function (`server.go:445`) |
| Not validated | `/v2/auth/asyUonline` | None | `result`, `data` (empty array), `error.id`, `error.message` | Acknowledgment of mobile online reporting (`server.go:1069-1078`) |
| Not validated | `/v2/` | Subpaths not matched by the exact routes above | Same as `/v2/auth/asyUonline` | Fallback for the remaining v2 endpoints; logs and then returns success (`server.go:1080-1083`) |
| Not validated | `/Resources/` | Path suffix; after `http.StripPrefix("/Resources/", fs)`, handed to the file server | Static file bytes | Resource file service; mounted only when `cfg.Dispatch.ResourcesDir` is non-empty (`server.go:449-452`) |
| Not validated | `/photo/` | Path suffix; after removing the `/photo/` and `thumb/` prefixes, the remainder must be digits only or digits plus `.webp` | `image/webp` file bytes; 404 for invalid filenames | Photo file service; mounted only when `cfg.Dispatch.PhotoDir` is non-empty (`server.go:453-458`, `server.go:673-714`) |

Two middleware functions apply to all routes: `loggingMiddleware` records the method, path, and duration (`server.go:1090-1096`), while `limitRequestBodyMiddleware` uses `http.MaxBytesReader` to limit the request body to `maxRequestBodyBytes = 8 << 20` (`server.go:42`, `server.go:1098-1110`)

The `currentVersion` of `client_hot_update` and `region_info` is dispatched by `os` in `resolveClientVersion`: the program version echoes the client's reported `version`, and the patch version is replaced per platform only when the configured value is `2026-11-25-17-28-12`; PC with `os=0` and `accountType=16666` keeps the configured value (`internal/dispatch/server.go:527-551`)

| Platform | `os` | `accountType` | Program version | Manifest patch version | `currentVersion` |
| --- | --- | --- | --- | --- | --- |
| PC | `0` | `16666` | `2026-10-24-12-00-58` | `2026-11-25-17-28-12` | `2026-10-24-12-00-58_2026-11-25-17-28-12` |
| Android | `1` | `17777` | `2026-10-24-14-26-45` | `2026-11-25-17-28-15` | `2026-10-24-14-26-45_2026-11-25-17-28-15` |
| iOS | `2` | `18888` | `2026-10-24-14-25-51` | `2026-11-25-17-28-26` | `2026-10-24-14-25-51_2026-11-25-17-28-26` |

A reported `version` already containing an underscore is returned as-is; when no `version` is reported, `cfg.Server.CurrentVersion()` is used; an unmatched `os` or a changed configured patch value keeps the configured patch (`internal/dispatch/server.go:527-551`)

`http.Server` timeout settings: `ReadHeaderTimeout = 10s`, `ReadTimeout = 30s`, `WriteTimeout = 60s`, `IdleTimeout = 120s` (`server.go:38-43`, `server.go:344-360`)

### 3.2 OAuth Callback Chain and Whitelist

| Step | Action | Source Basis |
| --- | --- | --- |
| 1 | The client visits `/openapi/oauth` with query parameters `successUrl` / `cancelUrl` | `server.go:723-731` |
| 2 | `handleOAuthPage` calls `isTrustedRedirect` on each of the two parameters; failure returns 400 `untrusted redirect url` | `server.go:727-735`, `server.go:775-807` |
| 3 | Sets `allowSuffix = "true"` only when the key is `successUrl` and `isOAuthCallbackHost(raw)` is true | `server.go:741-743`, `server.go:814-826` |
| 4 | Valid values are escaped with `json.Marshal` and then replace the page template placeholders; the response header is `Cache-Control: no-store` | `server.go:744-765` |
| 5 | The page script does `POST /api/login` with a request body of `{"email": ..., "password": ...}` | `server.go:1166-1171` |
| 6 | `buildLoginSuccessURL` generates `/loginSuccess.html?uid=...&username=...&userToken=...&authToken=...&timeleft=-1` | `server.go:881-889` |
| 7 | On success, the page redirects to `(customSuccess || data.successUrl) + ((isRelative || allowSuffix) ? suffix : '')`; on failure, it only displays the bilingual `data.msg`, and cancel redirects require a button click | `server.go:1172-1184` |
| 8 | With a valid `cancelUrl`, `cancelButtonHTML` renders the cancel button and clicking `doCancel` is the only cancel redirect; without `cancelUrl`, no button is rendered | `server.go:1143-1146`, `server.go:1190-1199` |

`successUrl` / `cancelUrl` Whitelist Rules

| Parameter | Value Form | Condition | Result | Basis |
| --- | --- | --- | --- | --- |
| Both | Empty after `strings.TrimSpace` | Skipped directly | Page placeholder takes `""` | `server.go:728-731`, `server.go:751-758` |
| Both | Contains `\`, `\r`, `\n`, or `\x00` | `isTrustedRedirect` returns false | HTTP 400 | `server.go:776-778`, `server.go:732-735` |
| Both | A relative path with no scheme and no host, not starting with `//` | Treated as a local callback | Allowed; the page appends the credential query string according to `isRelative` | `server.go:783-787`, `server.go:1175-1179` |
| Both | A protocol-relative address starting with `//` | `isTrustedRedirect` returns false | HTTP 400 | `server.go:784-786` |
| Both | An absolute URL whose scheme is not `http` / `https` | `isTrustedRedirect` returns false | HTTP 400 | `server.go:789-791` |
| Both | URL with `u.User` (userinfo) | `isTrustedRedirect` returns false | HTTP 400 | `server.go:792-794` |
| Both | Host is `localhost`, `127.0.0.1`, or `::1` | Exact match after lowercasing the hostname | Allowed | `server.go:795-798` |
| Both | Host matches `TLSExtraHosts` or `OAuthCallbackHosts` | `strings.EqualFold(strings.TrimSpace(h), host)` | Allowed | `server.go:799-805` |
| Both | Other hosts | None of the above branches match | HTTP 400 | `server.go:806`, `server.go:732-735` |
| `successUrl` | Host matches `OAuthCallbackHosts` | `isOAuthCallbackHost` is true | `allowSuffix = "true"`; the page appends the credential query string | `server.go:741-743`, `server.go:814-826` |
| `successUrl` | An allowed absolute address whose host is not in `OAuthCallbackHosts` (for example, only in `TLSExtraHosts`) | `isOAuthCallbackHost` is false | `allowSuffix = "false"`; the page discards everything after `?` in `data.successUrl` | `server.go:741-743`, `server.go:1173-1179` |
| `cancelUrl` | Any valid value | The condition `key == "successUrl"` does not hold | Does not participate in setting `allowSuffix`; it only renders the cancel button, which redirects on click | `server.go:741`, `server.go:1143-1146`, `server.go:1190-1199` |
| Both | Any valid value | `json.Marshal(raw)` succeeds | Injected into the page script after escaping and parsed as a string | `server.go:744-750`, `server.go:760-761` |

To be confirmed: the comment at `server.go:770` mentions a whitelist path on the SDK callback domain, but `isTrustedRedirect` (`server.go:775-807`) validates only the host, not the path segment

### 3.3 Console Command Entry Points

| Command | Alias | Parameter Form | Dispatch Target | Basis |
| --- | --- | --- | --- | --- |
| `help` | `?` | `help [cmd]` | `permissionHelp` first, then `cmdHelp`; subcommand queries `ListScenes` / `ListCharacters` / `ListItems` | `console.go:170-176`, `console.go:210-309` |
| `online` | `list` | No parameters | `cmdOnline` → `OnlinePlayers` | `console.go:177-178`, `console.go:364-377` |
| `give` | None | Legacy item, typed item, or typed character form | `cmdGive` → `GrantItem` / `GrantAllItems` / `OnlinePlayers` / `GrantCharacters` | `console.go:179-180`, `console.go:552-568` |
| `tp` | None | `tp world/channel/list ...` | `cmdTeleport` → `ResolveScene`, `TeleportWorld`, `TeleportChannel`, `TeleportPlayer`, `OnlinePlayers` | `console.go:181-182`, `console.go:720-775` |
| `ls` | None | `ls <scene\|char\|item> [keyword] [page]` | `cmdLS` → `ListScenes` / `ListCharacters` / `ListItems`, passing the current console language, with 20 entries per page | `console.go:183-184`, `console.go:404-529` |
| `account` | `acc` | `create` / `del` / `change` / `list` subcommands | `cmdAccount` → `CreateAccount`, `DeleteAccount`, `ChangeAccountPassword`, `ListAccounts` | `console.go:185-186`, `console.go:837-920` |
| `photo` | None | `photo reset <uid\|all>` | `cmdPhoto` → `ResetPhotoQuota` | `console.go:187-188`, `console.go:310-328` |
| `op` | None | `op <uid>` | `cmdOp` → `Grant` grants the `admin` root; the server console needs no permission check | `console.go:192-193`, `console_permission.go:53-65` |
| `deop` | None | `deop <uid>` | `cmdDeop` → `Revoke` revokes the `admin` root | `console.go:194-195`, `console_permission.go:70-82` |
| `perm` | `perms`, `permissions` | `perm [uid]` | `cmdPerm` → `Nodes` lists the tree without a uid and `ListGrants` lists grants with a uid | `console.go:196-197`, `console_permission.go:89-131` |
| `perm grant` / `perm revoke` | None | `perm grant\|revoke <uid> <node>` | `cmdPermNode` → grant or revoke one permission node | `console_permission.go:142-172` |
| `mute` | None | `mute <uid> [time]` | `cmdMute` → archived mute, defaulting to 1h and accepting forever | `console.go:198-199`, `console_moderation.go:21-50` |
| `unmute` | None | `unmute <uid>` | `cmdUnmute` → lift the archived mute | `console.go:200-201`, `console_moderation.go:51-67` |
| `photoreset` | None | `photoreset <uid\|all>` | After a preceding `reset`, delegates to `cmdPhoto` | `console.go:202-203` |
| `tps` | `status` | No parameters | `cmdTPS` → `ServerStats` | `console.go:204-205`, `console.go:351-362` |
| `debug` | None | `debug [on\|off]`, toggles when no argument is given | `cmdDebug` → `netx.DebugEnabled` / `netx.SetDebug` | `console.go:206-207`, `console.go:330-349` |
| `language` | `lang` | `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | `cmdLanguage` → reads and writes `Console.lang`, writes the value back through its saver after success, and falls back to the `en-US` default when unrecognized | `console.go:208-209`, `console.go:824-842`, `i18n.go:48` |
| `quit` | `exit`, `stop` | No parameters | Returns the quit flag; `Run` calls `onQuit` | `console.go:210-211`, `console.go:111-122` |
| Unmatched | None | Any other first word | Returns an unknown-command prompt with the quit flag set to false | `console.go:212-213` |

`ls` type aliases are normalized in `normalizeLSKind`, accepting scene/scenes, char/chars/character/characters, and item/items (`console.go:449-464`)

### 3.4 Public Registry Entry Points

| Method | Purpose | Source Basis |
| --- | --- | --- |
| `LoadRegistry(descriptorSetPath string)` | Reads a `FileDescriptorSet` from a file and then calls `LoadRegistryBytes` | `registry.go:53-63` |
| `LoadRegistryBytes(raw []byte)` | Parses bytes, registers descriptors, builds the MsgID index, and finds `PacketHeadD` | `registry.go:70-164` |
| `(*Registry).DecodePacketHead(headBytes []byte)` | Decodes the six `PacketHead` fields using dynamic descriptors | `registry.go:193-221` |
| `(*Registry).EncodePacketHead(head PacketHead)` | Encodes `PacketHead` into Protobuf bytes according to the descriptor | `registry.go:263-287` |
| `(*Registry).DecodeBody(msgID, flag uint32, raw []byte)` | Decompresses according to `flag&1` and then decodes by MsgID; an unregistered MsgID returns `Unknown_<id>` and the decompressed raw bytes | `registry.go:230-248` |
| `(*Registry).EncodeJSON(msgID uint32, jsonBytes []byte)` | Encodes JSON according to the descriptor for MsgID, using `DiscardUnknown` | `registry.go:294-309` |
| `(*Registry).EncodeStatusOK(msgID uint32)` | Builds a payload containing only `status = StatusCode_OK` for the message | `registry.go:316-333` |
| `(*Registry).EncodeStatusOKRspOnly(reqMsgID uint32)` | When the request name ends with `Req` and the adjacent MsgID ends with `Rsp`, returns the response number and a minimal OK payload | `registry.go:340-352` |
| `(*Registry).SortedOpcodes()` | Returns an `OpcodeEntry` list sorted in ascending MsgID order | `registry.go:366-377` |
| `MarshalJSON(msg proto.Message)` | Compact JSON using original proto field names, omitting unset fields | `registry.go:253-258` |

## 4. Configuration Table Dependencies

### 4.1 Static Data and Tables

| Table Name / File | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `NetDescriptors()` of the external OFPD container | No primary key; content is a `FileDescriptorSet` | `protocol.LoadRegistryBytes` constructs `ByMsgID`, `ByFullName`, and `PacketHeadD` | When `protocoldata.LoadFrom(tablesPath)` fails, `cmd/openfield/main.go:180` calls `fatalStartup` to exit; when the `PacketHead` descriptor is missing, `registry.go:160-162` returns an error and startup terminates as well |
| `Item` table of the external OFPD container | Item ID | The console's `ls item` / `help give` commands display and search valid items in the current language | `ListItems` uses `LocalizedItemName` and falls back to the default name; the `give` item form does not consult the table and passes the ID directly to `GrantItem` (`console.go:425-442`, `console.go:541-615`) |
| Scene and character configuration | Scene or character ID | The console's `ls scene` / `ls char` commands display and search in the current language, `tp` resolves through `ResolveScene`, and `give char` validates character IDs against the `Characters` table | `ListScenes` and `ListCharacters` use the localized lookups and fall back to default names; when the `Characters` table is empty, `give char` rejects any requested ID (`console.go:366-446`, `console.go:620-663`) |
| Photo directory `PhotoDir` | Filenames (digits only or digits plus `.webp`) | The `/photo/` route serves static images | When the configuration is empty, the route is not registered (`server.go:453-458`); an invalid filename or missing file returns 404 (`server.go:673-694`) |

### 4.2 Runtime Configuration Fields

Default values come from `internal/config/config.go:181-206`; the readers are `internal/dispatch/server.go` and `internal/dispatch/tls.go`

| Configuration Field | Default Value | Read Location | Purpose | Behavior When Empty |
| --- | --- | --- | --- | --- |
| `Dispatch.ListenAddr` | `0.0.0.0:18881` | `server.go:345` | HTTP listen address | The source has no branch for an empty value; it is passed directly to `http.Server.Addr` |
| `Dispatch.OAuthListenAddr` | `0.0.0.0:443` | `server.go:352-361` | HTTPS OAuth listen address | When empty, `tlsSrv` is not constructed and HTTPS is not started |
| `Dispatch.TLSCertFile` / `TLSKeyFile` | `./data/tls/server.crt` / `./data/tls/server.key` | `tls.go:26-32`, `tls.go:86-91` | Certificate loading and write-back paths | When both fields are empty, no file is written and the certificate is generated in memory only |
| `Dispatch.TLSExtraHosts` | Not set | `tls.go:46-56`, `server.go:799-805` | Certificate SAN and redirect whitelist hosts | When the slice is empty, no extra hosts are appended |
| `Dispatch.OAuthCallbackHosts` | Not set | `server.go:741-743`, `server.go:820-824` | Determines whether to append the credential query string | When the slice is empty, `allowSuffix` remains `false` |
| `Dispatch.PublicGateIP` / `PublicGatePort` | `127.0.0.1` / `11001` | `server.go:472`, `server.go:503`, `server.go:651-654` | Delivered gateway address and HTTPDNS response | When `PublicGateIP` is empty, `/resolve` falls back to `127.0.0.1` |
| `Dispatch.PublicLogIP` / `PublicLogPort` | `127.0.0.1` / `21001` | `server.go:504`, `server.go:515-516` | Delivered client log channel address | The source has no branch for an empty value and delivers it as-is |
| `Dispatch.ResourceBaseURLs` | `http://127.0.0.1:18881/Resources` | `server.go:473-477` | Assembles `hotOssUrl`, separated by `;` | When the slice is empty, `hotOssUrl` is an empty string |
| `Dispatch.PhotoShareCDNURL` | `http://127.0.0.1:18881/photo` | `server.go:505` | Assembles `photo_share_cdn_url` | When empty, delivered as-is |
| `Dispatch.ResourcesDir` | `./data/resources` | `server.go:449-452` | Static directory for `/Resources/` | When empty, the route is not registered |
| `Dispatch.PhotoDir` | `./data/photo` | `server.go:453-458` | Static directory for `/photo/` | When empty, the route is not registered |
| `Dispatch.Notices` | nil | `server.go:614-617` | `data` of `/dispatch/get_notice_list` | When nil, an empty array is output |
| `Dispatch.LoginURLs` | nil | `server.go:604-607` | `data` of `/dispatch/get_login_url_list` | When nil, an empty array is output |
| `Dispatch.MobileDefaultAccount` | Not set | `server.go:999-1006` | Default account for mobile login | When empty, guests use `ios_visitor` and others use `ios_player` |
| `Server.Region` / `ServerID` / `OpenGM` | `jp_global_prod` / `31000` / `false` | `server.go:485`, `server.go:488`, `server.go:495` | Fields delivered by `client_hot_update` | The source has no branch for an empty value and delivers it as-is |
| `Server.ProgramVersion` / `PatchVersion` | `2026-10-24-12-00-58` / `2026-11-25-17-28-12` | `server.go:527-551`, `config.go:181-190` | Computes `currentVersion` | When the client does not report `version`, `cfg.Server.CurrentVersion()` is used |

## 5. Key Call Chains and State Machines

### 5.1 Dispatch Phase

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `main` opens storage and constructs `TokenStore`, then constructs `dispatch.NewServer(cfg, tokens)` | `cmd/openfield/main.go:72-93` |
| 2 | `NewServer` creates an `http.ServeMux`, calls `registerRoutes`, then wraps it with `loggingMiddleware` and `limitRequestBodyMiddleware` | `internal/dispatch/server.go:336-351` |
| 3 | `startService("dispatch", dispatchSrv.Start)` starts the service goroutine | `cmd/openfield/main.go:98-109` |
| 4 | `Start` first starts the HTTPS listener if needed, then starts the HTTP `ListenAndServe` | `internal/dispatch/server.go:375-409` |
| 5 | A client request hits a route, with `loggingMiddleware` and `limitRequestBodyMiddleware` wrapping the handler | `internal/dispatch/server.go:1090-1110` |
| 6 | The handler reads configuration or calls `TokenStore`, then outputs `application/json; charset=utf-8` via `writeJSON` | `internal/dispatch/server.go:1085-1088` |
| 7 | When `ctx` is canceled, a 5-second timeout context is created and `Shutdown` is called on the HTTP and optional HTTPS services in order | `internal/dispatch/server.go:394-402` |

The HTTP and HTTPS readiness notices inside `Start` prefer the shared `i18n.Runtime` injected through `SetLanguageRuntime`, fall back to `console.language` and then `en-US` when none is injected, while certificate and static-directory errors stay in English (`internal/dispatch/messages.go:55-83`, `internal/dispatch/server.go:399-429`)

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

### 5.2 OAuth Phase

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | The login window visits the OAuth page, carrying `successUrl` / `cancelUrl` | `internal/dispatch/server.go:723-731` |
| 2 | `isTrustedRedirect` validates each item; failure returns 400, and on success the host determines whether to set `allowSuffix` | `internal/dispatch/server.go:732-765`, `internal/dispatch/server.go:775-826` |
| 3 | The page submits email and password to `/api/login`; `Authenticate` validates the password hash and updates the token | `internal/dispatch/server.go:1166-1171`, `internal/dispatch/server.go:852-879`, `internal/dispatch/server.go:272-299` |
| 4 | `buildLoginSuccessURL` builds a relative URL containing `uid`, `username`, `userToken`, `authToken`, and `timeleft=-1` | `internal/dispatch/server.go:881-889` |
| 5 | The page decides based on `isRelative` and `allowSuffix` whether to append the credential string after `?` to the target URL | `internal/dispatch/server.go:1173-1179` |
| 6 | On failure, the page only shows a bilingual hint from the server message; without `cancelUrl` no cancel button is rendered, and clicking the button is the only cancel redirect | `internal/dispatch/server.go:1143-1146`, `internal/dispatch/server.go:1180-1184`, `internal/dispatch/server.go:1190-1199` |
| 7 | When TCP `1001` arrives, `Engine.handleVerifyLoginToken` calls `ResolveByToken` with the request field `login_token` | `internal/game/engine.go:1109-1119` |
| 8 | On validation failure, it returns `1002`, sets `StatusCode_INVALID_TOKEN`, and closes the session; on success, it continues with login binding | `internal/game/engine.go:1120-1129`, `internal/game/engine.go:1132-1182` |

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

### 5.3 Console Phase

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | `main` constructs `console.NewWithLanguageAndPermissions(engine, cfg.Console.Language, permManager)` with the engine, configured language, and permission manager, then starts the goroutine `cons.Run(ctx, os.Stdin, os.Stdout, stop)` | `cmd/openfield/main.go:164-168` |
| 2 | `Run` prints the readiness message in the current language and starts another goroutine that feeds input lines into the unbuffered channel `lines` using `bufio.Scanner` | `internal/console/console.go:79-96` |
| 3 | The main loop `select`s on `ctx.Done()` or `lines`; it returns on EOF / channel closure | `internal/console/console.go:92-100` |
| 4 | Each line is passed to `Execute`, tokenized with `strings.Fields`, and dispatched by a `switch` after lowercasing the first word | `internal/console/console.go:118-156` |
| 5 | Each `cmd*` method validates arguments, calls `Target` methods, and formats output; empty output is not printed | `internal/console/console.go:100-110`, `internal/console/console.go:158-631` |
| 6 | `quit` / `exit` / `stop` return `quit = true`, and `Run` calls `onQuit` to trigger the main program's `stop()` | `internal/console/console.go:104-109`, `internal/console/console.go:151-152`, `cmd/openfield/main.go:69-70` |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Object | Concurrency Approach | Source Basis |
| --- | --- | --- |
| HTTP service | `net/http` calls handlers concurrently; handlers only reference `cfg` and `tokens` and hold no mutable state across requests | `internal/dispatch/server.go:326-331`, `internal/dispatch/server.go:461-1083` |
| `TokenStore` in-memory path | The `mu` write lock wraps map writes in `IssueOrGet` / `Register` / `DeleteAccountByUID` / `ChangePasswordByUID`, and the read lock wraps `ResolveByToken` / `ListAccounts` | `internal/dispatch/server.go:103-104`, `internal/dispatch/server.go:133-135`, `internal/dispatch/server.go:171-172`, `internal/dispatch/server.go:202-203`, `internal/dispatch/server.go:222-223`, `internal/dispatch/server.go:257-258` |
| `TokenStore` storage path | Account and token reads and writes are delegated to `store.AccountStore`, bypassing `mu` | `internal/dispatch/server.go:86-101`, `internal/dispatch/server.go:128-131`, `internal/dispatch/server.go:218-221` |
| `nextUID` | `atomic.Uint32`, allocated with `Add(1)` | `internal/dispatch/server.go:62`, `internal/dispatch/server.go:74`, `internal/dispatch/server.go:108`, `internal/dispatch/server.go:262` |
| `Registry` | Read-only after construction at startup; `ByMsgID` / `ByFullName` are unlocked, and `SortedOpcodes` sorts a copy | `internal/protocol/registry.go:127-131`, `internal/protocol/registry.go:366-377` |
| `Console.Run` | The input goroutine produces `lines` and the main loop consumes them serially; `Execute` may be called concurrently by tests, and the method itself has no shared write state | `internal/console/console.go:84-117`, `internal/console/console.go:118-156` |
| `debug` command | Read and written through `netx`'s `atomic.Bool` switch, with no console-side lock | `internal/console/console.go:279-299` |
| Service shutdown | After `ctx.Done()`, `Start` shuts down both `http.Server` instances with a 5-second timeout context | `internal/dispatch/server.go:394-402` |

### 6.2 Lock Ordering and Critical Sections

| Order | Operation | Location |
| --- | --- | --- |
| 1 | `mu.Lock()` → query `byUser` / traverse `byUser` → write `byUser` / `byToken` → `Unlock()` | `internal/dispatch/server.go:103-117`, `internal/dispatch/server.go:171-180`, `internal/dispatch/server.go:202-212`, `internal/dispatch/server.go:257-266` |
| 2 | `mu.RLock()` → read `byToken` or traverse `byUser` → `RUnlock()` | `internal/dispatch/server.go:133-135`, `internal/dispatch/server.go:222-228` |
| 3 | `nextUID.Add(1)` is called inside the write lock, in the same critical section as the map write | `internal/dispatch/server.go:108-116`, `internal/dispatch/server.go:262-265` |

`TokenStore` has only the single `mu` lock; no lock-nesting path with `Console` or `netx` is visible in the source

### 6.3 Invariants

| Invariant | Implementation |
| --- | --- |
| When an account store is present, the database is authoritative for tokens | `IssueOrGet`, `ResolveByToken`, `Register`, and `Authenticate` query `accounts` first and fall back to the in-memory maps only on failure or a miss (`server.go:86-101`, `server.go:128-139`, `server.go:245-255`, `server.go:280-299`) |
| Without an account store, password authentication does not create an account | `Authenticate` returns an error directly (`server.go:298`); the test `TestAuthenticateWithoutAccountStoreRejected` asserts that the list is empty |
| In-memory UIDs increment starting from `1000001` | After `nextUID.Store(1000000)`, `Add(1)` is used (`server.go:74`, `server.go:108`, `server.go:262`) |
| Request body overruns are turned into read errors | All handlers are wrapped uniformly with `http.MaxBytesReader` (`server.go:1103-1110`); the limit is at `server.go:42` |
| Only callback hosts declared in `oauth_callback_hosts` receive the credential query string | `allowSuffix` is determined by `isOAuthCallbackHost` (`server.go:741-743`, `server.go:814-826`); the page discards or appends `suffix` accordingly (`server.go:1173-1179`) |
| Login failures only display the server message, and cancel redirects require an explicit button click | `showLoginError` translates three common messages into bilingual hints and leaves other messages as-is in both `textContent` and `title` (`server.go:1147-1157`, `server.go:1180-1184`); the button is rendered only when `cancelUrl` is non-empty (`server.go:1190-1199`) |
| Photo paths stay within the configured directory | `validPhotoName` rejects `/`, `\`, `..`, an empty basename, and non-digit characters (`server.go:700-714`), followed by `filepath.Join(photoDir, name)` (`server.go:681`) |
| The login-entry and notice endpoints do not return JSON null | nil slices are replaced with empty slices before encoding (`server.go:604-607`, `server.go:614-617`) |
| Blank console lines produce no output, and `quit` triggers the callback once | `Execute` returns an empty string for empty fields (`console.go:119-122`); `quit` uses `return` in `Run` to end the loop (`console.go:104-109`) |

## 7. Related Tests and Acceptance Commands

### 7.1 Dispatch Tests

The test file `internal/dispatch/server_test.go` uses package `dispatch_test`, `httptest`, and temporary directories without binding fixed ports (`server_test.go:1-5`)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestDispatchAndOAuthRoutes` | `client_hot_update` / `region_info` fields and the `/api/register` / `/api/login` registration-login loop | `go test ./internal/dispatch/ -run TestDispatchAndOAuthRoutes -count=1` |
| `TestDispatchCompatibilityRoutes` | Empty login URL array, empty forced-update array, `/resolve` response, and notice image list fields | `go test ./internal/dispatch/ -run TestDispatchCompatibilityRoutes -count=1` |
| `TestConfiguredNoticeAndPhoto` | Configured notice reading and the `Content-Type: image/webp` of webp static files | `go test ./internal/dispatch/ -run TestConfiguredNoticeAndPhoto -count=1` |
| `TestPhotoURLVariants` | `/photo/123`, `/photo/123.webp`, `/photo/thumb/123`, and `/photo/thumb/123.webp` return the same image | `go test ./internal/dispatch/ -run TestPhotoURLVariants -count=1` |
| `TestPhotoPathTraversalRejected` | Encoded traversal, non-digit filenames, and non-encoded `..` segments do not return 200 | `go test ./internal/dispatch/ -run TestPhotoPathTraversalRejected -count=1` |
| `TestHotUpdateReflectsOpenGM` | `open_gm` changes with `cfg.Server.OpenGM` | `go test ./internal/dispatch/ -run TestHotUpdateReflectsOpenGM -count=1` |
| `TestOAuthRedirectWhitelist` | Relative paths, loopback, and configured hosts are allowed; external domains, protocol-relative addresses, `javascript:`, and userinfo return 400 | `go test ./internal/dispatch/ -run TestOAuthRedirectWhitelist -count=1` |
| `TestOAuthTokenSuffixNotLeaked` | An absolute redirect only in `tls_extra_hosts` gets `allowSuffix = false` | `go test ./internal/dispatch/ -run TestOAuthTokenSuffixNotLeaked -count=1` |
| `TestOAuthTokenSuffixAllowedForCallbackHost` | A host in `oauth_callback_hosts` gets `allowSuffix = true` | `go test ./internal/dispatch/ -run TestOAuthTokenSuffixAllowedForCallbackHost -count=1` |
| `TestOAuthLoginFailureStaysOnPage` | The failure branch does not redirect and shows three bilingual hints | `go test ./internal/dispatch/ -run TestOAuthLoginFailureStaysOnPage -count=1` |
| `TestOAuthCancelRequiresExplicitClick` | With `cancelUrl` injected, the only cancel redirect is inside `doCancel` | `go test ./internal/dispatch/ -run TestOAuthCancelRequiresExplicitClick -count=1` |
| `TestOAuthCancelButtonOmittedWithoutCancelURL` | No button without `cancelUrl`, and a button when it is present | `go test ./internal/dispatch/ -run TestOAuthCancelButtonOmittedWithoutCancelURL -count=1` |
| `TestOAuthCancelURLJSONEscaped` | Quotes in `cancelUrl` stay escaped on injection and the button renders | `go test ./internal/dispatch/ -run TestOAuthCancelURLJSONEscaped -count=1` |
| `TestNoticeListArrayShape` | Empty and non-empty notices both output arrays of objects and authoritative field key names | `go test ./internal/dispatch/ -run TestNoticeListArrayShape -count=1` |
| `TestLoginUrlListConfigured` | When `login_urls` is configured, `loginUrl` / `name` are output | `go test ./internal/dispatch/ -run TestLoginUrlListConfigured -count=1` |
| `TestMemorialSupplyMailDefault` | `gameplay.memorial_supply_mail` is enabled by default and can be overridden by YAML | `go test ./internal/dispatch/ -run TestMemorialSupplyMailDefault -count=1` |
| `TestCheckTokenRequiresToken` | When all three token parameters are missing, empty, or unknown, `data.valid` is false; a known token gives true | `go test ./internal/dispatch/ -run TestCheckTokenRequiresToken -count=1` |
| `TestAuthenticateWithoutAccountStoreRejected` | Without an account store, `Authenticate` returns an error and does not create an account | `go test ./internal/dispatch/ -run TestAuthenticateWithoutAccountStoreRejected -count=1` |
| `TestAPILoginWithoutAccountStoreRejected` | Without an account store, `/api/login` returns `success = false` and no `successUrl` | `go test ./internal/dispatch/ -run TestAPILoginWithoutAccountStoreRejected -count=1` |
| `TestDispatchMobileVersionAndLANHostAdaptation` | Version mapping for `os=2`, LAN IP rewriting, and the `/v2/system/init` response | `go test ./internal/dispatch/ -run TestDispatchMobileVersionAndLANHostAdaptation -count=1` |
| `TestDispatchAndroidVersionAndPCDefault` | Android version mapping for `os=1` and the unchanged PC default | `go test ./internal/dispatch/ -run TestDispatchAndroidVersionAndPCDefault -count=1` |
| `TestMobileSDKv2LoginAndVisitorFlow` | Guest and account logins issue tokens that can be resolved by `ResolveByToken` | `go test ./internal/dispatch/ -run TestMobileSDKv2LoginAndVisitorFlow -count=1` |

### 7.2 Console Tests

The test files `internal/console/console_test.go`, `internal/console/console_language_test.go`, and `internal/console/console_permission_test.go` use the in-memory stub `stubTarget` and `example` placeholder values (`console_test.go:17-28`, `console_language_test.go:29-42`)

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestConsoleHelpGiveAndQuit` | help and give argument validation and granting, and the quit flag | `go test ./internal/console/ -run TestConsoleHelpGiveAndQuit -count=1` |
| `TestConsolePhotoQuotaReset` | The target UID of `photo reset` and the `all` branch calling `ResetPhotoQuota` | `go test ./internal/console/ -run TestConsolePhotoQuotaReset -count=1` |
| `TestConsoleSingleLanguageHelpAndLists` | Single-language output for help, give lists, and online/world/item lists under zh-Hans and en-US | `go test ./internal/console/ -run TestConsoleSingleLanguageHelpAndLists -count=1` |
| `TestConsoleSingleLanguageErrorsAndUsage` | Single-language output for error and usage prompts | `go test ./internal/console/ -run TestConsoleSingleLanguageErrorsAndUsage -count=1` |
| `TestConsoleSingleLanguageKeepsMachineFields` | Machine-parseable fields such as `uid=` and `new total=` remain present in both languages | `go test ./internal/console/ -run TestConsoleSingleLanguageKeepsMachineFields -count=1` |
| `TestConsoleSingleLanguageStartupBanner` | Single-language text of the startup banner in both languages | `go test ./internal/console/ -run TestConsoleSingleLanguageStartupBanner -count=1` |
| `TestI18nMessageKeysAligned` | Matching keys, non-empty entries, and placeholders in both lookup tables | `go test ./internal/console/ -run TestI18nMessageKeysAligned -count=1` |
| `TestRuntimeLanguageOverridesConfiguredValue` | Runtime `language` command overriding the configured initial value | `go test ./internal/console/ -run TestRuntimeLanguageOverridesConfiguredValue -count=1` |
| `TestConsolePermissionCommands` | Argument validation, admin round trip, and single-language output for `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionTreeAndHelp` | Permission tree listing and single-language help for the new commands | `go test ./internal/console/ -run TestConsolePermissionTreeAndHelp -count=1` |
| `TestConsolePermissionNodeNamesLocalized` | Node names in the tree and grant listings render only in the current language | `go test ./internal/console/ -run TestConsolePermissionNodeNamesLocalized -count=1` |
| `TestConsolePermissionOutputHasNoFormatArtifacts` | Permission output contains no `%!` formatting artifacts | `go test ./internal/console/ -run TestConsolePermissionOutputHasNoFormatArtifacts -count=1` |
| `TestConsolePermissionRootHelpListsCommands` | Root help lists `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionRootHelpListsCommands -count=1` |
| `TestConsoleMuteAndUnmute` | Default duration, permanent state, unmute, and argument validation | `go test ./internal/console/ -run TestConsoleMuteAndUnmute -count=1` |
| `TestMutedChatBlockedAtSendEntry` | A muted 1933 is rejected at the entry point and recovers after unmute | `go test ./internal/game/ -run TestMutedChatBlockedAtSendEntry -count=1` |
| `TestConsolePermissionCompletion` | Tab completion offers permission commands and their help topics | `go test ./internal/console/ -run TestConsolePermissionCompletion -count=1` |
| `TestConsolePermissionDisabledWithoutManager` | Commands report that permissions are disabled when no manager is injected | `go test ./internal/console/ -run TestConsolePermissionDisabledWithoutManager -count=1` |
| `TestConsolePermissionChineseLanguage` | Permission commands render Chinese only after switching the runtime language | `go test ./internal/console/ -run TestConsolePermissionChineseLanguage -count=1` |

### 7.3 Registry-Related Tests

There are no test files under `internal/protocol`; the registry is verified indirectly through tests in adjacent packages

| Test Function | Verification | Command |
| --- | --- | --- |
| `TestReadLoopFlagBitmask` | `flag` of `1` / `3` takes the decompression path, `0` / `2` pass through as-is, consistent with `DecodeBody`'s `flag&1` rule | `go test ./internal/netx/ -run TestReadLoopFlagBitmask -count=1` |
| `TestEncodeStatusOKRspOnly` | `1007` derives `1008` and generates a minimal OK payload; non-request messages return false | `go test ./internal/netx/ -run TestEncodeStatusOKRspOnly -count=1` |

### 7.4 Full-Package Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/dispatch/ -v` | Runs all Dispatch and OAuth tests |
| `go test ./internal/console/ -v` | Runs all console tests |
| `go test ./internal/dispatch/ ./internal/console/ -race -count=1` | Runs both packages' tests under the race detector |

Test configurations are constructed by `config.Default()`, temporary directories are allocated by `t.TempDir()`, and protocol descriptor tests use built-in data; no external service or fixed port is needed (`server_test.go:26-39`, `server_test.go:217-236`)
