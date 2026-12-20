# 配置全指南

OpenField 的配置集中在一个 YAML 文件里，共 `server`、`dispatch`、`gateway`、`storage`、`gameplay`、`commerce`、`log`、`console`、`update_check`、`permission` 十个区块

默认值可以跑通本机体验；联机部署前，重点核对监听地址、对外地址、证书与回调白名单

第一次启动见 [快速上手](getting-started_zh-Hans.md)，客户端连接见 [客户端接入与联机](client-connection_zh-Hans.md)，控制台操作见 [控制台命令手册](console-commands_zh-Hans.md)，报错排查见 [常见问题与排错](faq-troubleshooting_zh-Hans.md)

> [!IMPORTANT]
> OpenField 不内置协议数据，首次启动前必须准备 `tables.ofpd`，否则服务端拒绝启动
>
> 配置中的相对路径按启动服务端时的当前工作目录解析

## 1. 配置文件与加载方式

### 1.1 从示例文件复制

仓库提供带注释的示例配置，推荐复制后再改，不要直接改示例文件

Windows PowerShell：

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux、macOS：

```bash
cp ./configs/config.example.yaml ./configs/config.yaml
```

服务端默认读取 `./configs/config.yaml`

```bash
./openfield
./openfield -config ./configs/my-server.yaml
```

### 1.2 加载规则

| 情况 | 服务端行为 |
| --- | --- |
| 未指定 `-config` | 读取当前工作目录下的 `./configs/config.yaml` |
| 指定的文件不存在 | 不报错，改用内置的本地默认配置启动 |
| 文件存在但 YAML 语法错误 | 启动失败，并提示解析错误的位置 |
| 只写了一部分配置项 | 写出的项覆盖默认值，其余继续使用内置默认值 |
| 显式写了零值 | 零值同样生效，例如 `enabled: false` 会关闭对应功能 |

> [!NOTE]
> 配置文件不存在也能启动，不代表运行环境可以省略<br>
> 协议数据、数据库目录等仍须存在或可创建，否则启动会在后续步骤失败

### 1.3 书写规则

每层缩进用两个空格，不要用制表符，冒号后保留一个空格

字符串建议加双引号，包含 `:`、`#`、`&` 时尤其需要

除控制台的 `language` 命令外，修改配置后都要重启服务端

## 2. `server`：区服与协议数据

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `region` | `"jp_global_prod"` | 区服标识，会出现在客户端区服信息和启动日志中 |
| `server_id` | `"31000"` | 区服编号，随登录与区服信息下发给客户端 |
| `program_version` | `"2026-10-24-12-00-58"` | 程序版本号，应与客户端版本匹配 |
| `patch_version` | `"2026-11-25-17-28-12"` | 资源与热更版本号，应与客户端资源版本匹配 |
| `tables_path` | 空 | OFPD 协议数据容器路径，留空时继续查找 `./tables.ofpd` |
| `memorial_mode` | `true` | 纪念服模式，本机体验可保持开启，正式多人服按运营需要决定 |
| `open_gm` | `false` | 是否向客户端下发 GM 开关并启用服务端 GM 指令，普通服保持关闭 |

协议数据的查找顺序为：命令行 `-tables` > `server.tables_path` > 当前工作目录的 `./tables.ofpd`，例如 `./openfield -tables ./data/tables.ofpd`

> [!WARNING]
> 三个位置都找不到可用的协议数据时，服务端直接退出。`tables_path` 写的是文件路径，不是目录

## 3. `dispatch`：登录、公告与对外地址

`dispatch` 负责启动器访问的 HTTP 接口和 OAuth 登录页，同时决定客户端拿到的游戏网关、日志网关地址；复制示例配置后，其中的联机预填值仍要按实际环境替换

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `listen_addr` | `"0.0.0.0:18881"` | HTTP Dispatch 监听地址；客户端固定访问 18881 |
| `oauth_listen_addr` | `"0.0.0.0:443"` | OAuth 登录页的 HTTPS 监听地址；留空则不启动 443 |
| `tls_cert_file` | `"./data/tls/server.crt"` | HTTPS 证书路径；证书或私钥缺失时在该路径生成自签证书 |
| `tls_key_file` | `"./data/tls/server.key"` | HTTPS 私钥路径，与证书配套生成或替换 |
| `tls_extra_hosts` | 空列表 | 自签证书额外包含的主机名或 IP，填客户端实际访问登录页的地址 |
| `oauth_callback_hosts` | 空列表 | 允许接收登录凭证回调的外部主机；官方 SDK 回调域名必须列在这里 |
| `public_gate_ip` | `"127.0.0.1"` | 下发给客户端的游戏 TCP 地址，必须让客户端能访问 |
| `public_gate_port` | `11001` | 下发给客户端的游戏 TCP 端口 |
| `public_log_ip` | `"127.0.0.1"` | 下发给客户端的日志上报地址 |
| `public_log_port` | `21001` | 下发给客户端的日志上报端口 |
| `resource_base_urls` | `["http://127.0.0.1:18881/Resources"]` | 资源下载地址列表，可配置多个 |
| `photo_share_cdn_url` | `"http://127.0.0.1:18881/photo"` | 照片分享 CDN 地址，下发给客户端 |
| `resources_dir` | `"./data/resources"` | 本地资源目录，挂载到 `/Resources/`；留空且未开启回源时不挂载 |
| `resource_fallback_redirect` | `false` | 本地缺少资源文件时是否以 302 跳转到 `resource_fallback_base_url` 下的相同路径；默认关闭 |
| `resource_fallback_base_url` | `"https://cdn-of-global.inutan.com/Resources"` | 302 回源的资源根地址；开关开启时必须是绝对 HTTP(S) 地址且不含查询串或片段 |
| `photo_dir` | `"./data/photo"` | 照片墙静态目录；留空则不提供照片文件访问 |
| `notices` | 空列表 | 客户端公告列表；留空时公告接口返回空列表 |
| `login_urls` | 空列表 | 登录页地址列表，每项包含 `login_url` 与 `name` |
| `mobile_default_account` | 空 | 移动端 SDK 登录默认账号；留空时使用 `ios_visitor` 或 `ios_player` |

`notices` 的每一项支持 `notice_id`、`title`、`content`（内含 `order_id`、`text`）、`start_time`、`end_time`、`last_upd_time`、`order_id`、`before_login_popup`、`after_login_popup`、`is_popup`、`is_maintenance`、`image_url`、`image_height`、`jump_type`、`jump_value`、`channel`、`ori_notice_id`、`language`、`condition`、`priority`、`refresh_red_point`、`today_once_notice`

- 两个端口都写在客户端请求地址里，通常保持默认；必须改端口时，要在客户端前做同端口转发
- Linux 监听 443 可能需要 root 或端口绑定权限；暂时不需要 HTTPS 登录页时，把 `oauth_listen_addr` 留空
- 清空 `oauth_listen_addr` 只关闭 443 的 OAuth 服务，不影响 18881 的 HTTP Dispatch
- 证书或私钥任一缺失时，服务端生成新自签证书，并把 `tls_extra_hosts` 中的域名或 IP 写进证书；改 hosts 后不会自动续签，要删除旧证书与私钥再重启
- 客户端访问的主机不在证书里会因名称不匹配失败；自签证书还要安装到客户端受信任根证书，续签后要重装到所有客户端
- `oauth_callback_hosts` 决定哪些外部主机能收到登录凭证。客户端传入的 SDK 回调域名没列入时，登录页可能返回 `400 untrusted redirect url`
- `tls_extra_hosts` 只影响证书内容，不能代替 `oauth_callback_hosts`；官方 SDK 回调域名通常要同时出现在两处
- `public_gate_ip`、`public_log_ip` 是告诉客户端去哪里连接和上传日志的地址，不是监听地址；公网 NAT 场景要显式填写公网地址
- 对外端口与内部监听端口不同时，`public_gate_port`、`public_log_port` 要填客户端实际连接的端口；默认回环地址在局域网访问时会被替换为本机可用地址
- `resource_base_urls` 要改成客户端能访问的 `http://<地址>:18881/Resources`；默认的回环地址会在局域网访问时按实际接口地址改写
- `resources_dir` 挂载到 `/Resources/`（留空且未开启回源时关闭该静态服务），`photo_dir` 挂载到照片墙；`photo_dir` 非空且不存在时会自动创建
- 开启 `resource_fallback_redirect` 后，GET/HEAD 请求 `/Resources/` 下不存在的本地文件会收到 302，跳转到 `resource_fallback_base_url` 下的相同相对路径；本地已有文件仍直接返回，关闭开关时缺失文件保持 404。`resources_dir` 留空时回源仍可独立工作，`resource_fallback_base_url` 不允许带查询串或片段
- `notices` 留空时客户端不会收到自定义公告；`login_urls` 的每一项形如 `{ login_url: "...", name: "..." }`；`mobile_default_account` 只影响移动端 SDK 兼容登录端点

## 4. `gateway`：游戏连接与日志通道

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `listen_addr` | `"0.0.0.0:11001"` | 游戏主连接监听地址 |
| `log_listen_addr` | `"0.0.0.0:21001"` | 客户端日志上传监听地址；留空或与游戏监听地址相同时不启动日志通道 |
| `snappy_threshold_bytes` | `1024` | 发送数据超过该字节数时启用压缩 |
| `read_timeout_seconds` | `300` | 读取超时秒数；示例配置写的是 `60`，过小会增加空闲断线概率 |
| `scene_sync_tps` | `5` | 场景同步目标 TPS；大于 0 时生效，超过 60 按 60 处理 |
| `scene_sync_cull_enabled` | `true` | 按收件人裁剪 1206 场景同步；关闭后每个 tick 携带同频道全部移动玩家，便于排障 |
| `scene_sync_cull_radius_m` | `80` | 裁剪半径，单位为米，按水平 XZ 平面计算；更远玩家不进入该收件人的 1206 |
| `scene_sync_cull_max_peers` | `30` | 每个收件人单条 1206 最多保留的最近同伴数，取值 1 到 128 |

`gateway.listen_addr` 决定服务端在哪里监听，`dispatch.public_gate_ip` 与 `public_gate_port` 决定客户端去哪里连接；公网部署时，如果路由器把公网 11001 转发到内网 11001，两边都保持 `11001`，对外使用其他端口时让 `public_gate_port` 与对外端口一致

距离裁剪会按收件人缩小 1206 的内容；关闭后同步开销随同频道移动人数上升，适合临时排障

## 5. `storage`：存档数据库

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `driver` | `"sqlite"` | 存储后端，可填 `sqlite` 或 `mysql` |
| `dsn` | `"./data/openfield.db"` | SQLite 为数据库文件路径，MySQL 为连接串 |
| `max_open_conns` | `0` | 最大打开连接数；`0` 时 SQLite 使用 1，MySQL 使用 32 |
| `max_idle_conns` | `0` | 最大空闲连接数；`0` 时 SQLite 使用 1，MySQL 使用 16 |
| `conn_max_lifetime_seconds` | `3600` | 连接最长复用时间，单位秒 |

SQLite 适合本机体验和小型固定人数联机，不需要额外数据库服务；文件与父目录不存在时会自动创建，备份时直接复制数据库文件即可，建议先停止服务端

```yaml
storage:
  driver: "mysql"
  dsn: "openfield:password@tcp(127.0.0.1:3306)/openfield?charset=utf8mb4"
```

> [!WARNING]
> 服务端会自动创建数据表，但不会创建 MySQL 数据库本身<br>
> 请先创建数据库与账号，并确认账号有建表和读写权限；修改密码或地址后必须同步修改 `dsn`

## 6. `gameplay`：玩法开关

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `memorial_supply_mail` | `true` | 纪念服首次进入时是否发送全物品补给邮件 |

本机测试、纪念服体验建议保持 `true`；它与 `server.memorial_mode` 是两个独立配置，可以分别控制

## 7. `commerce`：兑换码奖励

```yaml
commerce:
  redemption_code_reward:
    - item_id: 101
      count: 100
```

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `redemption_code_reward` | 物品 `101` 数量 `100` | 兑换码奖励列表 |
| `inherit_code_reward` | 物品 `101` 数量 `100` | 传承码奖励列表，格式相同 |
| `recall_code_reward` | 物品 `101` 数量 `100` | 回归码奖励列表，格式相同 |

`item_id` 是游戏内物品编号，`count` 是发放数量，可以写多项奖励并逐项发放；`item_id` 为 `0` 或 `count` 小于等于 `0` 的条目不生效，全部条目无效时兑换被拒绝

三个列表互相独立，不需要时可以省略对应字段

## 8. `log`：日志文件

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `dir` | `"./logs"` | 日志目录；留空则只输出到控制台 |
| `max_size_mb` | `20` | 单个日志文件达到多少 MB 后滚动 |
| `max_backups` | `10` | 最多保留多少个历史日志文件 |
| `max_age_days` | `14` | 历史日志最长保留天数 |
| `compress` | `true` | 是否压缩历史日志 |
| `debug` | `false` | 是否打印收发的数据包，效果与启动参数 `-debug` 相同 |

日志文件名为 `openfield.log`，位于 `dir` 指定的目录中；把 `dir` 改成 `""` 只输出到控制台，不影响服务端运行

日志可能包含账号、IP 与连接信息，公开粘贴前先删除敏感内容

## 9. `console`：控制台语言

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `language` | `"en-US"` | 控制台语言，支持 `zh-Hans`、`zh-Hant`、`ja-JP` 与 `en-US` |

`zh-Hans` 输出简体中文，`zh-Hant` 输出繁体中文，`ja-JP` 输出日文，`en-US` 输出英文；留空或填写其他值时回落到 `en-US`

优先级为：运行时 `language` 命令 > `console.language` > 默认值 `en-US`；执行 `language zh-Hans`、`language zh-Hant`、`language ja-JP` 或 `language en-US` 后立即切换，并写回本次启动使用的配置文件

> [!NOTE]
> 自动写回只改 `console.language`，不会打乱字段顺序和注释，也不会重置其他配置项<br>
> 完整说明见 [控制台命令手册](console-commands_zh-Hans.md)

## 10. `permission`：预置管理员

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `bootstrap_admin_uids` | 空列表 | 启动时预置为授权管理员的 UID 列表 |

服务端打开存储后会逐项授予内置管理员节点，重复启动不会重复写入
列表留空时不预置管理员，启动后可用控制台 `op <uid>` 授予
预置失败只记录日志，不阻断服务端启动

> [!NOTE]
> `op`、`deop` 与 `perm` 的完整用法见 [控制台命令手册](console-commands_zh-Hans.md)

## 11. `update_check`：启动时检查更新

| 配置键 | 默认值 | 说明与建议 |
| --- | --- | --- |
| `enabled` | `true` | 启动后是否检查新版本 |

设为 `true` 时启动后联网检查一次新版本；设为 `false` 时不发起自动检查，版本已知时保持静默，版本未知时仍可能提示手动检查

服务器不能访问外网时，保持开启只会在日志里产生一条检查失败信息，不会阻止启动

## 12. 常见配置问题速查

| 现象 | 优先检查 |
| --- | --- |
| 启动即退出，提示找不到协议数据 | `tables_path`、`-tables` 与 `./tables.ofpd` 是否有一个有效 |
| 登录页返回 `400 untrusted redirect url` | `oauth_callback_hosts` 是否包含实际使用的 SDK 回调域名 |
| HTTPS 提示证书名称不匹配 | `tls_extra_hosts` 是否包含实际访问域名或 IP；改后是否删了旧证书并重启 |
| 能登录但进不了游戏 | `public_gate_ip`、`public_gate_port` 是否能访问，防火墙与端口转发是否放行 |
| 手机或另一台电脑无法连接 | 是否仍在使用 `127.0.0.1`；改成局域网 IP，并确认监听在 `0.0.0.0` |
| 公网能打开登录页但资源加载失败 | `resource_base_urls` 是否是客户端能访问的地址，公网端口是否放行 |
| MySQL 启动失败 | 数据库是否已创建、账号权限是否足够、`dsn` 的地址、密码和库名是否正确 |

## 13. 相关文档

- [快速上手](getting-started_zh-Hans.md)
- [客户端接入与联机](client-connection_zh-Hans.md)
- [控制台命令手册](console-commands_zh-Hans.md)
- [常见问题与排错](faq-troubleshooting_zh-Hans.md)
