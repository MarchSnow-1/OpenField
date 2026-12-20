# Complete Configuration Guide

OpenField's configuration lives in a single YAML file with ten sections: `server`, `dispatch`, `gateway`, `storage`, `gameplay`, `commerce`, `log`, `console`, `update_check`, and `permission`

The defaults are enough for a local experience; before deploying online, check the listen addresses, public addresses, certificates, and callback allowlist

For first startup see [Getting Started](getting-started_en-US.md), for client connections see [Client Connection and Multiplayer](client-connection_en-US.md), for console operations see [Console Commands Guide](console-commands_en-US.md), and for troubleshooting see [FAQ and Troubleshooting](faq-troubleshooting_en-US.md)

> [!IMPORTANT]
> OpenField does not bundle protocol data, so `tables.ofpd` must be ready before the first start; otherwise the server refuses to start
>
> Relative paths in the configuration resolve against the working directory where the server is started

## 1. Configuration File and Loading

### 1.1 Copy from the Example File

The repository provides a commented example configuration; copy it before editing rather than editing the example directly

Windows PowerShell:

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux and macOS:

```bash
cp ./configs/config.example.yaml ./configs/config.yaml
```

The server reads `./configs/config.yaml` by default

```bash
./openfield
./openfield -config ./configs/my-server.yaml
```

### 1.2 Loading Rules

| Case | Server behavior |
| --- | --- |
| `-config` not specified | Reads `./configs/config.yaml` in the current working directory |
| Specified file does not exist | Starts with the built-in local defaults without an error |
| File exists but has a YAML syntax error | Startup fails and reports where parsing failed |
| Only some configuration keys are present | Present keys override defaults and the rest keep built-in defaults |
| A zero value is written explicitly | The zero value takes effect, for example `enabled: false` disables the feature |

> [!NOTE]
> Being able to start without a configuration file does not mean the runtime environment is optional<br>
> Protocol data, the database directory, and similar resources must still exist or be creatable, or startup fails at a later step

### 1.3 Writing Rules

Indent each level with two spaces, not tabs, and keep one space after a colon

Quote strings with double quotes, especially when they contain `:`, `#`, or `&`

Except for the console `language` command, restart the server after changing the configuration

## 2. `server`: Region and Protocol Data

| Key | Default | Description and advice |
| --- | --- | --- |
| `region` | `"jp_global_prod"` | Region identifier, shown in client region info and startup logs |
| `server_id` | `"31000"` | Server number, sent to the client with login and region info |
| `program_version` | `"2026-10-24-12-00-58"` | Program version, which should match the client version |
| `patch_version` | `"2026-11-25-17-28-12"` | Resource and hot-update version, which should match the client resource version |
| `tables_path` | empty | Path to the OFPD protocol data container; when empty, `./tables.ofpd` is still checked |
| `memorial_mode` | `true` | Memorial server mode; keep it on for a local experience and decide by operating needs for a public multiplayer server |
| `open_gm` | `false` | Whether to send the GM switch to clients and enable server GM commands; keep it off for normal servers |

Protocol data is searched in this order: command-line `-tables` > `server.tables_path` > `./tables.ofpd` in the current working directory, for example `./openfield -tables ./data/tables.ofpd`

> [!WARNING]
> If no usable protocol data is found in any of the three locations, the server exits. `tables_path` is a file path, not a directory

## 3. `dispatch`: Login, Notices, and Public Addresses

`dispatch` provides the HTTP endpoints and OAuth login page used by the launcher, and decides the game gateway and log gateway addresses sent to clients; after copying the example configuration, still replace its multiplayer placeholders for the actual environment

| Key | Default | Description and advice |
| --- | --- | --- |
| `listen_addr` | `"0.0.0.0:18881"` | HTTP Dispatch listen address; clients always use 18881 |
| `oauth_listen_addr` | `"0.0.0.0:443"` | HTTPS listen address for the OAuth login page; leave empty to skip port 443 |
| `tls_cert_file` | `"./data/tls/server.crt"` | HTTPS certificate path; if the certificate or key is missing, a self-signed certificate is generated there |
| `tls_key_file` | `"./data/tls/server.key"` | HTTPS private key path, generated or replaced together with the certificate |
| `tls_extra_hosts` | empty list | Extra host names or IPs for the self-signed certificate; use the address clients actually use for the login page |
| `oauth_callback_hosts` | empty list | External hosts allowed to receive login credential callbacks; the official SDK callback domain must be listed here |
| `public_gate_ip` | `"127.0.0.1"` | Game TCP address sent to clients, which must be reachable by clients |
| `public_gate_port` | `11001` | Game TCP port sent to clients |
| `public_log_ip` | `"127.0.0.1"` | Log upload address sent to clients |
| `public_log_port` | `21001` | Log upload port sent to clients |
| `resource_base_urls` | `["http://127.0.0.1:18881/Resources"]` | Resource download URLs; multiple entries are allowed |
| `photo_share_cdn_url` | `"http://127.0.0.1:18881/photo"` | Photo sharing CDN URL sent to clients |
| `resources_dir` | `"./data/resources"` | Local resource directory mounted at `/Resources/`; leave empty to skip the mount unless fallback redirection is enabled |
| `resource_fallback_redirect` | `false` | Redirect missing local resource files to the same path under `resource_fallback_base_url` with HTTP 302; disabled by default |
| `resource_fallback_base_url` | `"https://cdn-of-global.inutan.com/Resources"` | Resource root for the 302 fallback; when the switch is enabled it must be an absolute HTTP(S) URL without query or fragment |
| `photo_dir` | `"./data/photo"` | Static photo wall directory; leave empty to stop serving photo files |
| `notices` | empty list | Client notice list; when empty, the notice endpoint returns an empty list |
| `login_urls` | empty list | Login page URL list; each entry has `login_url` and `name` |
| `mobile_default_account` | empty | Default account for mobile SDK login; when empty, `ios_visitor` or `ios_player` is used |

Each `notices` entry supports `notice_id`, `title`, `content` (with `order_id` and `text`), `start_time`, `end_time`, `last_upd_time`, `order_id`, `before_login_popup`, `after_login_popup`, `is_popup`, `is_maintenance`, `image_url`, `image_height`, `jump_type`, `jump_value`, `channel`, `ori_notice_id`, `language`, `condition`, `priority`, `refresh_red_point`, and `today_once_notice`

- Both ports appear in client request addresses, so keep the defaults in most cases; if a port must change, forward the same port in front of the client
- Listening on 443 on Linux may require root or port-binding permission; if the HTTPS login page is not needed yet, leave `oauth_listen_addr` empty
- Clearing `oauth_listen_addr` only stops OAuth on port 443 and does not affect HTTP Dispatch on 18881
- If either the certificate or key is missing, the server generates a new self-signed certificate and adds the domains or IPs in `tls_extra_hosts` to it; after changing hosts it does not renew automatically, so delete the old certificate and key and restart
- If the host clients use is not in the certificate, the connection fails with a name mismatch; the self-signed certificate must also be installed as a trusted root on clients, and after renewal it must be reinstalled on every client
- `oauth_callback_hosts` decides which external hosts can receive login credentials. If the SDK callback domain sent by the client is not listed, the login page may return `400 untrusted redirect url`
- `tls_extra_hosts` only affects certificate contents and cannot replace `oauth_callback_hosts`; the official SDK callback domain usually needs to appear in both places
- `public_gate_ip` and `public_log_ip` tell clients where to connect and upload logs; they are not listen addresses. In a public NAT setup, enter the public address explicitly
- When public ports differ from internal listen ports, set `public_gate_port` and `public_log_port` to the ports clients actually use; the default loopback address is replaced with a usable local address for LAN access
- Change `resource_base_urls` to `http://<address>:18881/Resources` that clients can reach; the default loopback address is rewritten to the actual interface address for LAN access
- `resources_dir` is mounted at `/Resources/` (leaving it empty disables this static service unless fallback redirection is enabled), and `photo_dir` is mounted at the photo wall; a non-empty `photo_dir` is created if missing
- With `resource_fallback_redirect` enabled, GET/HEAD requests for files absent under `/Resources/` return 302 to the same relative path under `resource_fallback_base_url`; existing local files are still served directly, and missing files keep returning 404 while the switch is off. The fallback works with an empty `resources_dir`, and `resource_fallback_base_url` must not contain a query or fragment
- When `notices` is empty, clients receive no custom notices; each `login_urls` entry looks like `{ login_url: "...", name: "..." }`; `mobile_default_account` only affects the mobile SDK compatibility login endpoint

## 4. `gateway`: Game Connection and Log Channel

| Key | Default | Description and advice |
| --- | --- | --- |
| `listen_addr` | `"0.0.0.0:11001"` | Game main connection listen address |
| `log_listen_addr` | `"0.0.0.0:21001"` | Client log upload listen address; when empty or equal to the game listen address, the log channel does not start |
| `snappy_threshold_bytes` | `1024` | Enable compression when outgoing data exceeds this many bytes |
| `read_timeout_seconds` | `300` | Read timeout in seconds; the example configuration uses `60`, and a smaller value increases idle disconnects |
| `scene_sync_tps` | `5` | Target scene sync TPS; effective when greater than 0, and values above 60 are treated as 60 |
| `scene_sync_cull_enabled` | `true` | Cull 1206 scene sync per recipient; when disabled, each tick carries every mover in the channel for troubleshooting |
| `scene_sync_cull_radius_m` | `80` | Culling radius in meters on the horizontal XZ plane; peers farther away are left out of that recipient's 1206 |
| `scene_sync_cull_max_peers` | `30` | Maximum nearest peers kept in one 1206 per recipient, from 1 to 128 |

`gateway.listen_addr` decides where the server listens, while `dispatch.public_gate_ip` and `public_gate_port` decide where clients connect; in a public deployment, if the router forwards public 11001 to internal 11001, keep `11001` on both sides, and if a different public port is used, make `public_gate_port` match it

Culling narrows each recipient's 1206 by distance; when disabled, sync cost grows with the number of movers in the channel and is better for temporary troubleshooting

## 5. `storage`: Save Database

| Key | Default | Description and advice |
| --- | --- | --- |
| `driver` | `"sqlite"` | Storage backend, either `sqlite` or `mysql` |
| `dsn` | `"./data/openfield.db"` | Database file path for SQLite or connection string for MySQL |
| `max_open_conns` | `0` | Maximum open connections; `0` means 1 for SQLite and 32 for MySQL |
| `max_idle_conns` | `0` | Maximum idle connections; `0` means 1 for SQLite and 16 for MySQL |
| `conn_max_lifetime_seconds` | `3600` | Maximum connection reuse time in seconds |

SQLite suits a local experience and small fixed-size multiplayer sessions and needs no separate database service; the file and parent directory are created if missing, and backups can copy the database file directly, preferably after stopping the server

```yaml
storage:
  driver: "mysql"
  dsn: "openfield:password@tcp(127.0.0.1:3306)/openfield?charset=utf8mb4"
```

> [!WARNING]
> The server creates data tables automatically but does not create the MySQL database itself<br>
> Create the database and account first and confirm the account can create tables and read and write; after changing the password or address, update `dsn` accordingly

## 6. `gameplay`: Gameplay Switches

| Key | Default | Description and advice |
| --- | --- | --- |
| `memorial_supply_mail` | `true` | Whether to send the all-items supply mail when a player first enters a memorial server |

Keep `true` for local testing and a memorial server experience; it is independent of `server.memorial_mode` and the two can be controlled separately

## 7. `commerce`: Redemption Code Rewards

```yaml
commerce:
  redemption_code_reward:
    - item_id: 101
      count: 100
```

| Key | Default | Description and advice |
| --- | --- | --- |
| `redemption_code_reward` | item `101`, count `100` | Redemption code reward list |
| `inherit_code_reward` | item `101`, count `100` | Inheritance code reward list, same format |
| `recall_code_reward` | item `101`, count `100` | Return code reward list, same format |

`item_id` is the in-game item number and `count` is the amount granted; multiple rewards can be listed and are granted one by one. Entries with `item_id` equal to `0` or `count` less than or equal to `0` have no effect, and redemption is rejected when every entry is invalid

The three lists are independent; omit a field when it is not needed

## 8. `log`: Log Files

| Key | Default | Description and advice |
| --- | --- | --- |
| `dir` | `"./logs"` | Log directory; when empty, logs go only to the console |
| `max_size_mb` | `20` | Size in MB at which a log file rolls over |
| `max_backups` | `10` | Maximum number of historical log files to keep |
| `max_age_days` | `14` | Maximum age of historical logs in days |
| `compress` | `true` | Whether to compress historical logs |
| `debug` | `false` | Whether to print sent and received packets, equivalent to the `-debug` startup flag |

Log files are named `openfield.log` and live in the directory given by `dir`; setting `dir` to `""` logs only to the console and does not affect server operation

Logs may contain account, IP, and connection information, so remove sensitive content before posting them publicly

## 9. `console`: Console Language

| Key | Default | Description and advice |
| --- | --- | --- |
| `language` | `"en-US"` | Console language; `zh-Hans`, `zh-Hant`, `ja-JP`, and `en-US` are supported |

`zh-Hans` outputs Simplified Chinese, `zh-Hant` outputs Traditional Chinese, `ja-JP` outputs Japanese, and `en-US` outputs English; an empty or unrecognized value falls back to `en-US`

Priority is: runtime `language` command > `console.language` > default `en-US`; running `language zh-Hans`, `language zh-Hant`, `language ja-JP`, or `language en-US` switches immediately and writes the value back to the configuration file used for this startup

> [!NOTE]
> Automatic write-back only changes `console.language`, without disturbing field order or comments or resetting other keys<br>
> See the [Console Commands Guide](console-commands_en-US.md) for details

## 10. `permission`: Bootstrap Administrators

| Key | Default | Description and advice |
| --- | --- | --- |
| `bootstrap_admin_uids` | Empty list | UIDs to grant the built-in administrator node at startup |

After opening storage, the server grants the built-in administrator node to each uid, and repeated startups do not write duplicates
When the list is empty, no administrator is granted, and the console `op <uid>` command can grant one after startup
A failed bootstrap only writes a log message and does not block startup

> [!NOTE]
> See the [Console Commands Guide](console-commands_en-US.md) for the full `op`, `deop`, and `perm` usage

## 11. `update_check`: Check for Updates at Startup

| Key | Default | Description and advice |
| --- | --- | --- |
| `enabled` | `true` | Whether to check for a new version after startup |

When set to `true`, the server checks for a new version once after startup; when `false`, no automatic check is made, and while a known version stays silent an unknown version may still prompt for a manual check

When the server cannot reach the internet, leaving it on only writes one check-failure message to the log and does not block startup

## 12. Common Configuration Issues

| Symptom | Check first |
| --- | --- |
| Exits immediately at startup, reporting missing protocol data | Whether any of `tables_path`, `-tables`, and `./tables.ofpd` is valid |
| Login page returns `400 untrusted redirect url` | Whether `oauth_callback_hosts` contains the SDK callback domain actually used |
| HTTPS reports a certificate name mismatch | Whether `tls_extra_hosts` contains the actual domain or IP and whether the old certificate was deleted before restart |
| Can log in but cannot enter the game | Whether `public_gate_ip` and `public_gate_port` are reachable and whether the firewall and port forwarding allow them |
| A phone or another computer cannot connect | Whether `127.0.0.1` is still in use; change it to a LAN IP and confirm the listener is on `0.0.0.0` |
| The login page opens publicly but resources fail to load | Whether `resource_base_urls` is reachable by clients and whether public ports are allowed |
| MySQL fails to start | Whether the database exists, the account has enough permission, and the address, password, and database name in `dsn` are correct |

## 13. Related Documents

- [Getting Started](getting-started_en-US.md)
- [Client Connection and Multiplayer](client-connection_en-US.md)
- [Console Commands Guide](console-commands_en-US.md)
- [FAQ and Troubleshooting](faq-troubleshooting_en-US.md)
