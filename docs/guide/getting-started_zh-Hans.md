# 快速上手与部署

此指南按顺序说明首次运行 OpenField 所需的准备：获取程序、生成 `tables.ofpd`、启动服务端并创建第一个账号

服务端跑通后，请继续阅读 [客户端接入与联机](client-connection_zh-Hans.md) 完成客户端连接

## 1. 运行前准备

### 1.1 选择运行方式

| 方式 | 适合场景 | 需要准备 |
| --- | --- | --- |
| Release 预编译包 | 直接开服，不想装开发环境 | 从 [OpenField Releases](https://github.com/MarchSnow-1/OpenField/releases) 下载对应平台压缩包并解压 |
| 从源码运行 | 修改代码或跟进最新提交 | Go（版本以 `go.mod` 为准）、Git 与仓库源码 |

> [!NOTE]
> Release 压缩包里只包含服务端二进制；如需自定义配置，请从仓库获取 `configs/config.example.yaml`

### 1.2 准备外部 `tables.ofpd`

OpenField 不内置协议数据，未提供可用的外部 OFPD 容器时会直接报错退出

1. 前往 [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) 下载对应平台的解析器
2. 指向本地游戏客户端目录生成 `tables.ofpd`：

Windows（PowerShell）：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

Linux / macOS：

```bash
./ofpd-parser -client "/path/to/OverField" -out ./tables.ofpd
```

3. 把生成的 `tables.ofpd` 放到启动服务端的工作目录，或通过参数/配置指定路径

容器路径按以下优先级读取：

| 优先级 | 来源 | 说明 |
| --- | --- | --- |
| 1 | `-tables <路径>` | 启动参数优先级最高 |
| 2 | `server.tables_path` | 写在 `configs/config.yaml` 中 |
| 3 | `./tables.ofpd` | 前两项均为空时读取当前工作目录默认文件 |

相对路径以“启动命令所在的当前目录”为准，建议固定在服务端根目录执行启动命令

> [!NOTE]
> 所需 OFPD 版本请见对应 [Release](https://github.com/MarchSnow-1/OpenField/releases) 说明<br>
> 自行构建可查看 `protocoldata/protocoldata.go` 中的 `ContainerFormat`

### 1.3 准备配置（可选）

不建配置文件也能用内置默认值启动，需要改端口、联机地址、数据库或控制台语言时再复制示例配置：

Windows（PowerShell）：

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux / macOS：

```bash
cp configs/config.example.yaml configs/config.yaml
```

控制台默认使用英文（`en-US`）；如需简体中文输出，把 `console.language` 改为 `"zh-Hans"`，或在启动后执行 `language zh-Hans`；如需繁体中文输出，改为 `"zh-Hant"` 或执行 `language zh-Hant`；如需日文输出，改为 `"ja-JP"` 或执行 `language ja-JP`（每次切换都会自动写回配置）

## 2. 首次启动

### 2.1 启动命令

Windows（Release 二进制示例，文件名以实际下载为准）：

```pwsh
.\OpenField-vX.Y.Z-windows-amd64.exe -tables .\tables.ofpd
```

Linux / macOS：

```bash
./OpenField-vX.Y.Z-linux-amd64 -tables ./tables.ofpd
```

从源码直接运行：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

若 `tables.ofpd` 已放在当前工作目录根目录，可直接省略 `-tables` 参数

### 2.2 确认启动成功

以默认 en-US 为例，看到以下四行监听日志，表示服务端已就绪：

```text
[dispatch] HTTP server listening on 0.0.0.0:18881
[dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
[log-tcp] TCP server listening on [::]:21001
[game-tcp] TCP server listening on [::]:11001
```

### 2.3 四个端口的作用

| 端口 | 协议 | 用途 | 说明 |
| --- | --- | --- | --- |
| 18881 | TCP / HTTP | 启动器版本检查、区服信息、公告和登录入口 | 客户端接入必需 |
| 443 | TCP / HTTPS | HTTPS 登录窗口与回调 | 登录窗口必需；证书加载失败时停用且不影响其余端口 |
| 11001 | TCP | 游戏主连接 | 登录后进入游戏必需 |
| 21001 | TCP | 客户端日志上传 | 可选，不开放通常不影响游玩 |

> [!WARNING]
> Linux / macOS 下普通用户通常无法直接绑定 443 端口，请使用具备权限的方式运行或为二进制授予低端口绑定能力

需要停止服务端时，在控制台输入 `quit` 或按 `Ctrl+C` 优雅退出

## 3. 创建第一个账号

服务端启动并进入交互式控制台后，输入：

```text
account create example@example.com ExamplePassword123
```

- `example@example.com`：登录邮箱，供客户端登录窗口使用
- `ExamplePassword123`：登录密码，长度 4 到 128 个字符，请勿包含空格（控制台按空白拆参数，也不会剥离引号）

创建成功后会返回分配到的 UID：

```text
已创建账号 email="example@example.com" (uid=1000001)
```

常用账号命令速查：

| 命令 | 用途 |
| --- | --- |
| `account create <email> <password>` | 创建账号并分配 UID |
| `account list` | 查看已注册账号与在线状态 |
| `account change <uid> <new_password>` | 修改密码并踢下在线会话 |
| `account del <uid>` | 删除账号并踢下在线会话 |

默认使用 SQLite 时，账号与存档保存在 `./data/openfield.db`，请定期备份

> [!TIP]
> 登录邮箱只用于登录验证，进入游戏后可单独设置角色昵称

## 4. 常用启动参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-config <路径>` | `./configs/config.yaml` | 指定配置文件路径 |
| `-tables <路径>` | 空 | 指定外部 `tables.ofpd`，优先级高于配置项 |
| `-debug` | 关闭 | 输出完整收发报文日志，排查完成后建议关闭 |
| `-h` | - | 查看全部启动参数 |

## 5. 相关文档

- [客户端接入与联机](client-connection_zh-Hans.md)：域名解析、证书安装与联机端口
- [配置全指南](configuration_zh-Hans.md)：全部配置项与单人/联机模板
- [控制台命令手册](console-commands_zh-Hans.md)：查询、发道具/角色、传送与日常维护
- [常见问题与排错](faq-troubleshooting_zh-Hans.md)：启动失败、登录报错与连接超时排查
