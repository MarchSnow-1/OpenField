# 常见问题与排错

本文按“现象 → 原因 → 处理”整理高频问题
排查时一次只改一项，改完重启并保留最新日志

> [!TIP]
> 先记录完整的 `[openfield]`、`[dispatch]` 或 `[game-tcp]` 日志行，再附上控制台输出、客户端截图和复现步骤

## 容器

### 找不到 `tables.ofpd`

**现象**
启动直接退出，日志包含：

```text
[openfield] load protocol data (./tables.ofpd): protocoldata: read ./tables.ofpd: ...
```

**原因**
OpenField 不内置协议数据，容器缺失、文件名不对或工作目录不一致都会导致启动失败

**处理**
用 OFPD-Parser 从本地客户端生成容器，再放到运行目录：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

也可以显式指定路径：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

或写入 `server.tables_path`
读取优先级为 `-tables` > `server.tables_path` > 当前目录下的 `./tables.ofpd`
使用 Release 时，确认工作目录就是解压目录

### OFPD 容器版本不兼容

**现象**
启动退出，日志提示 `container version ... is incompatible` 或 `... is below this build target ...`

**原因**
当前构建要求容器为更新的格式
主版本不同视为不兼容，同主版本内低于目标版本视为过旧

**处理**
查看当前 Release 要求的 OFPD 版本，下载匹配的 OFPD-Parser 重新生成容器，替换后重启
对比日志中的 `target` 和 `format`，不要混用多个版本

## 登录与证书

### 登录页返回 `400 untrusted redirect url`

**现象**

```text
400 Bad Request
untrusted redirect url
```

**原因**
客户端登录会携带 `successUrl` 或 `cancelUrl`
服务端只接受相对路径、本机地址、`tls_extra_hosts` 中的主机，以及 `oauth_callback_hosts` 明确列出的外部主机
默认配置没有放行官方 SDK 回调域名

**处理**
在 `configs/config.yaml` 的 `dispatch` 段补上客户端实际使用的域名并重启：

```yaml
dispatch:
  tls_extra_hosts:
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts:
    - "sdkapi-of-global.inutan.com"
```

`oauth_callback_hosts` 允许外部回调并附加凭证
`tls_extra_hosts` 把主机写入证书 SAN，也会被视为可信回调主机
使用反向代理或替换域名时，填写客户端最终请求的域名

> [!WARNING]
> 登录回调可能携带凭证，不要把来源不明的第三方域名加入白名单

### HTTPS 登录页证书报错或无法连接

**现象**
浏览器提示证书不受信任或 `NET::ERR_CERT_AUTHORITY_INVALID`
18881 的 HTTP 接口正常，只有登录窗口打不开

**原因**
首次启动会在 `dispatch.tls_cert_file` 与 `dispatch.tls_key_file` 指定位置生成自签证书
客户端不信任证书，或证书 SAN 不含访问域名时，WebView 会拒绝连接
默认证书只包含 `localhost`、`127.0.0.1` 和 `::1`

**处理**
确认 `dispatch.tls_extra_hosts` 包含客户端实际访问的域名
修改后删除 `./data/tls/server.crt` 和 `./data/tls/server.key`，重启重新签发
把新 `server.crt` 安装到受信任根证书存储，再完全重启客户端
Windows 选择“本地计算机”并放入“受信任的根证书颁发机构”
可以用浏览器确认证书的颁发对象、SAN 和有效期

### 443 端口被占用

**现象**
18881 可以访问，但日志提示：

```text
[dispatch] warning: HTTPS listener 0.0.0.0:443 failed: listen tcp 0.0.0.0:443: bind: ...
```

**原因**
`dispatch.oauth_listen_addr` 默认监听 `0.0.0.0:443`
IIS、Nginx、其他 OpenField 实例或 VPN 占用 443 时，HTTPS 登录监听启动失败
18881 的 HTTP 服务不受影响

**处理**
查找并停止占用进程：

```pwsh
Get-NetTCPConnection -LocalPort 443 -State Listen
```

> [!NOTE]
> 客户端请求的 Dispatch 与 SDK 端口通常写死，只改服务端端口而不做转发，登录仍不会恢复

## 联机与进图

### 能登录但连不上游戏

**现象**
登录成功后卡在进入场景，或提示连接游戏服务器失败
服务端可能没有 `[game-tcp]` 连接日志

**原因**
登录走 18881/443，进入游戏走默认 11001
客户端使用 `dispatch.public_gate_ip` 与 `public_gate_port`，它们不必等于监听地址
常见原因是 `public_gate_ip` 仍为 `127.0.0.1`、`gateway.listen_addr` 只监听回环地址、防火墙没有放行 11001，或 NAT 没有转发公网 11001

**处理**
修改下发地址和监听地址：

```yaml
dispatch:
  public_gate_ip: "192.0.2.10"
  public_gate_port: 11001

gateway:
  listen_addr: "0.0.0.0:11001"
```

放行入站 TCP 11001，云服务器同时检查安全组
确认日志出现 `[game-tcp] TCP server listening`，再从另一台机器测试端口
通过公网 NAT 暴露时，把公网 11001 转发到内网 11001
日志端口 21001 是可选通道，不通一般不会阻止进入游戏

> [!TIP]
> 能到登录页但卡在进图，优先查 `public_gate_ip`、11001 和防火墙
> 登录页都打不开，先查 18881/443、证书和回调白名单

## 控制台与玩法

### 怎么查道具、角色和场景 ID

不要猜 ID，统一用 `ls`：

```text
ls item
ls item currency
ls char
ls scene
```

每页 20 条，页码接在关键词后面：

```text
ls item 2
ls item 武器 2
ls char 3
```

场景名可以直接用于传送，但可能匹配多个世界
需要精确操作时先用 `ls scene` 查数字 ID
完整参数见[控制台命令手册](console-commands_zh-Hans.md)

### 发放角色后客户端看不到

**现象**
控制台回执显示新增成功，但玩家当前角色列表没有新角色

**原因**
`give ... char` 只写入账号角色数据，不会推送角色列表更新
新增角色在下次登录时下发

**处理**
让玩家完全退出到登录界面并重新登录，不要只切场景或返回主界面
仍看不到时检查发放 UID 是否为当前账号，以及回执中的“新增”是否为空
已经拥有的角色会保留原等级、星级、突破和技能

### 切换语言时写回配置失败

**现象**
```text
语言已切换为 zh-Hans，但写回配置文件失败: ...；当前会话继续使用新语言
```

**原因**
控制台会尝试把新语言写回当前 `-config` 指向的 YAML
文件只读、目录无写权限、YAML 损坏或 `console` 节点类型异常都会失败
本次会话仍使用新语言，但重启后可能恢复旧值

**处理**
根据警告修复文件权限或 YAML 语法，确认服务端对配置目录有写权限
确认修改的是启动命令实际使用的配置文件
也可以把 `console.language` 手动改为 `zh-Hans` 后重启

### 纪念服收到全物品邮件

**现象**
新建或首次初始化邮箱的玩家收到多封“全物品补给”邮件，每项数量为 10000

**原因**
`gameplay.memorial_supply_mail` 默认开启
服务端初始化玩家邮箱时会按该开关生成全物品补给，关闭后只生成普通欢迎邮件

**处理**
把 `gameplay.memorial_supply_mail` 设为 `false` 并重启
尚未初始化邮箱的玩家不会再收到补给
已写入的历史邮件不会自动删除，需要时备份后处理对应玩家数据

> [!WARNING]
> 全物品补给只适合测试环境，正式服保持关闭

## 日志与反馈

### 如何看到完整报文

默认只记录关键业务报文，心跳、移动同步、客户端日志上报与高频只读请求不会逐条输出
用 `-debug` 启动，或把 `log.debug` 设为 `true`：

```bash
go run ./cmd/openfield -debug -tables ./tables.ofpd
```

也可以在控制台临时执行 `debug on`
完整报文会显著增加日志体积，排查完成后执行 `debug off` 或去掉启动参数
日志默认写入 `logs/openfield.log`，按大小、备份数和天数滚动压缩
`log.dir` 留空时只保留控制台输出

### 如何提交有效 Issue

请包含 OpenField 版本或 Release 标签、操作系统与启动命令、相关配置片段、完整报错日志、客户端截图或录屏，以及已尝试的修复
提交前遮挡登录邮箱、密码、令牌和公网 IP
不要只写“进不去”或直接贴出整份生产配置

> [!TIP]
> 最小复现步骤胜过大量描述，例如“全新数据库 → 创建账号 → 登录 → 选角 → 卡在加载 30%”，再附日志与截图

## 相关文档

- [快速上手](getting-started_zh-Hans.md)
- [控制台命令手册](console-commands_zh-Hans.md)
- [配置全指南](configuration_zh-Hans.md)
- [客户端接入与联机](client-connection_zh-Hans.md)
