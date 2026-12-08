<div align="center">
  <h1 align="center">
    <!-- <img src="icons/icon.png" width="256" alt="icon"/><br/> -->
    OpenField
  </h1> 

  <p>
    使用 <strong>Go</strong> 编写的高性能 <strong>OverField</strong> 服务端实现
  </p>

<!-- Badges -->

![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-blue?style=for-the-badge)
[![License](https://img.shields.io/github/license/MarchSnow-1/OpenField?style=for-the-badge)](LICENSE)
[![GitHub Last Commit](https://img.shields.io/github/last-commit/MarchSnow-1/OpenField?style=for-the-badge)](https://github.com/MarchSnow-1/OpenField/commits/main/)
![GitHub Repo stars](https://img.shields.io/github/stars/MarchSnow-1/OpenField?style=for-the-badge)

[English](README.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

</div>

---

## 免责声明

> [!IMPORTANT]
> This project is not affiliated with or endorsed by OverField / INUTAN / NEKOTAN / Sichuan Xingqiling Information Technology Co., Ltd.

使用须知：

- 本项目基于 OverField 网络层协议, 在不对其本体进行修改的情况下为其提供一个兼容的外部服务端
- 本项目仅限个人学习, 不得用于任何商业运营或盈利性私服架设
- 本项目不内置、不提供任何第三方游戏数据, 相关权利归权利人所有
- 项目按“原样”提供, 开发者/贡献者不对项目作任何保证, 使用本项目产生的任何后果均由使用者自行承担

**使用本项目即表示您已阅读、理解并同意以上声明**

## 项目介绍

OpenField 是一个兼容 OverField 网络协议的 **独立服务端程序**

OpenField 基于 OverField Global Steam 客户端的网络协议进行独立开发, 不对客户端进行修改

### 当前兼容目标

- 游戏版本 2026-10-24-12-00-58
- 资源版本 2026-11-25-17-28-12

## 功能列表

### 🛠️ 部分实现（WIP）

角色养成、装备养成、抽卡与扭蛋、商店与礼包、副本与深渊、大世界探索与采集、生活技能、家园与家具摆放、花园点赞、文本聊天、表情包、单/多人动作

### ✅ 完整实现

登录、选角、编队、进入场景、场景内移动、背包与仓库、邮件系统、照片墙、祈愿树

### ❌ 尚未实现

过往活动、签到与活动、日常与周常任务、主线与委托任务、宠物、多人小游戏

> [!NOTE]
> 此部分内容不完整, 欢迎提出 Issue / Pull Request 进行补充！

## 启动服务端

### 0. 准备外部 OFPD 容器

OpenField 不内置协议数据, 未提供外部 OFPD 容器时服务端会拒绝启动

1. 前往 [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) 下载对应平台的预编译二进制文件（详见 [OFPD-Parser](https://github.com/MarchSnow-1/OFPD-Parser)）
2. 指向你的本地客户端目录生成 `tables.ofpd`：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

3. 将 `tables.ofpd` 放在 OpenField 运行根目录即可自动读取, 也可自定义路径; 读取优先级为 `-tables` > `server.tables_path`（`configs/config.yaml`）> `./tables.ofpd`

> [!NOTE]
> 所需 OFPD 版本请见对应 [Release](https://github.com/MarchSnow-1/OpenField/releases) 说明<br>
> 自行构建可查看 [protocoldata/protocoldata.go](protocoldata/protocoldata.go#L51) 中的 `ContainerFormat`<br>
> 容器格式与 `cmd/ofpack` 用法见 [protocoldata/README_zh-Hans.md](protocoldata/README_zh-Hans.md)

### 1. 启动

在任意装有 Go 的机器上, 运行:

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

如使用 Release, 则替换为运行所下载的二进制文件

示例(Windows环境):

```pwsh
.\bin\openfield.exe -tables .\tables.ofpd
```

看到如下几行, 代表服务端已成功启动在对应端口：

```
2026/11/30 00:52:04.123456 [dispatch] HTTP server listening on 0.0.0.0:18881
2026/11/30 00:52:04.123456 [dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
2026/11/30 00:52:04.123456 [log-tcp] TCP server listening on [::]:21001
2026/11/30 00:52:04.123456 [game-tcp] TCP server listening on [::]:11001
```

dispatch 所开启的 18881 端口用于向游戏启动器提供诸如 client_hot_update/get_login_url_list 等信息, 为 HTTP 接口

HTTPS OAuth 443 端口与 18881 端口的用法相同, 但使用 TLS, 主要被 WebView 登录窗口调用(可选, 证书加载失败时默认禁用且不影响 18881 端口)

log-tcp 的 21001 端口作为客户端日志上传通道, 非必须

game-tcp 启用的 11001 端口用于提供游戏数据传输服务(主连接)

### 2. 创建账号

服务端启动后会进入交互式控制台, 输入：

```
account create
```

按提示输入邮箱与密码即可, 所填写的邮箱与密码即为 Oauth 窗口使用的账号

### 3. 接入

将客户端的 Dispatch 域名(dsp-global-of.inutan.com) 与 SDK 登录域名(sdkapi-of-global.inutan.com) 代理至运行服务端的机器的IP

两个端口都写死在客户端的请求地址里, 服务端需保持 18881 与 443, 要换端口只能在前面加一层转发

> [!TIP]
> 可在客户端侧配置进程级代理, 通过导入受信任根并代理中间人的形式重定向客户端流量

随后为服务端新增这些配置并重启:

```yaml
dispatch:
  listen_addr: "0.0.0.0:18881" # 登录与公告等 HTTP 接口
  oauth_listen_addr: "0.0.0.0:443" # 登录窗口使用的 HTTPS 端口
  public_gate_ip: "运行服务端的设备的IP" # 下发给客户端的游戏连接地址
  public_log_ip: "运行服务端的设备的IP" # 下发给客户端的日志上传地址
  tls_extra_hosts: # 额外追加到自签证书 SAN 的主机与 IP，按客户端实际访问域名填写；不填时证书只有默认 SAN，客户端会因域名不匹配拒绝连接
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts: # 允许回调并附加登录凭证的域名
    - "sdkapi-of-global.inutan.com"

gateway:
  listen_addr: "0.0.0.0:11001"      # 游戏主连接端口
  log_listen_addr: "0.0.0.0:21001"  # 日志上报端口
```

首次启动会在 `./data/tls/server.crt` 自动生成自签证书, 请将其安装到客户端设备的「受信任的根证书颁发机构」, 否则 HTTPS 登录窗口会因证书不受信任而无法连接

若后续修改了 `tls_extra_hosts`, 请删除 `./data/tls/` 下的旧证书文件并重启服务端以重新签发

## 配置

可参考仓库根目录 /configs/config.example.yaml 的示例配置

### 关于 `oauth_callback_hosts`

客户端启动器打开登录页时, 会携带一个指向官方 SDK 域名的回调地址

服务端默认只放行本机地址, **所以此域名必须配置**, 否则登录页会返回 `400 untrusted redirect url`

### 兑换码

兑换码可在服务端中配置, 为服务端配置文件新增如下项：

```yaml
commerce:
  redemption_code_reward:
    - { item_id: 101, count: 100 }
```

直接修改对应的物品编号与数量即可

## 开发/排错工具

### 报文日志范围

服务端默认只记录关键业务报文，涵盖登录与退出、场景与世界切换、聊天、开箱与采集、商店与抽卡、任务与领奖、好友写操作

心跳、移动同步、客户端日志上报与高频只读请求在默认模式下不记录

需要完整报文时请使用 `-debug` 启动

### 解码 Wireshark 抓包

自动完成 TCP 流重组、拆包、解压与反序列化, 输出结构化 JSONL：

```bash
go run ./cmd/ofdecode \
  -pcap "./data/captures/example.pcapng" \
  -out "./data/captures/example.jsonl"
```

`-desc` 为必填项, 可以指向 OFPD 容器或任意版本的 `net_full_descriptor_set.bytes` 以解析对应版本的抓包

携带 `-redact` 参数可自动抹掉 Token 字段, 便于分享抓包内容以排查问题

### 项目文档

- **使用文档**（快速上手、配置全指南、客户端接入与联机、控制台命令手册、常见问题与排错）：[docs/guide/README_zh-Hans.md](docs/guide/README_zh-Hans.md)
- **开发文档**（镜像代码结构的架构、协议索引与模块文档）：[docs/README_zh-Hans.md](docs/README_zh-Hans.md)

## 反馈

欢迎提交 Issue 反馈问题

也可加入 [Discord](https://discord.gg/vY23XCEcK5) 交流

如发现问题, 请一并提供：**服务端控制台的输出** + **对应的客户端截图**

## 致谢

名单详见 [致谢](docs/00-overview/acknowledgements_zh-Hans.md)
