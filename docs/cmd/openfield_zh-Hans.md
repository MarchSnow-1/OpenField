# 主服务端启动与退出文案

> 覆盖源码：`cmd/openfield/main.go`、`cmd/openfield/messages.go`
> 核对基线：`04f2f6f`
> 最后核对：2026-12-10

## 1. 模块定位

`cmd/openfield` 是主服务端入口，启动横幅、日志目录、协议数据容器版本与退出提示由 `messages.go` 的四张文案表渲染
面向服主的状态播报按 `console.language` 输出单语，协议解析、存储连接与权限预置等排错日志继续用英文

## 2. 文案表与对齐约束

| 键名 | 触发位置 | 说明 |
| --- | --- | --- |
| `logging_to` | `cmd/openfield/main.go:84` | 日志文件写入路径 |
| `starting` | `cmd/openfield/main.go:126` | 启动横幅，含程序版本、协议数与静态表规模 |
| `shutting_down` | `cmd/openfield/main.go:179` | 收到退出信号后的关闭提示，读取切换后的运行时语言 |
| `stopped` | `cmd/openfield/main.go:181` | 各服务退出完成后的停止提示，读取切换后的运行时语言 |
| `container_info` | `cmd/openfield/main.go:212` | OFPD 容器路径、目标版本、实际版本与生成工具 |
| `unknown_value` | `cmd/openfield/messages.go:25` | 容器未记录版本时的占位文本 |
| `protocol_data_load_failed` | `cmd/openfield/main.go:207` | 协议数据缺失或读取失败时的处理提示 |
| `container_unsupported` | `cmd/openfield/main.go:210` | 容器版本与目标版本不匹配时的处理提示 |

简体、繁体、日文与英文四张表共用同一套键名，键集、非空条目与格式占位符由单测逐一比对

## 3. 语言、回落与运行时同步

`main` 在读取配置后创建共享的 `i18n.Runtime`，启动提示按创建时的取值渲染
`netx.SetLanguageRuntime` 与 `dispatch.SetLanguageRuntime` 接收同一实例，就绪提示在真正打印时读取它
控制台 `language` 命令更新内存语言后经 `SetLanguageListener` 回调写入该实例，因此关服提示使用切换后的语言（`internal/console/language_listener.go:15`、`cmd/openfield/main.go:172`）
空串、空白、未支持值与 `bilingual`、`both`、`dual` 等旧取值回落到 `en-US`，别名规则见 `internal/i18n/i18n.go`
版本不匹配时提示带上容器实际版本与 `protocoldata.ContainerFormat`，底层英文原因原样附在末尾便于排错

## 4. 保持英文的内容

| 内容 | 依据 |
| --- | --- |
| 配置读取与解析失败 | `cmd/openfield/main.go:54` |
| 存储连接失败 | `cmd/openfield/main.go:116` |
| 权限预置失败 | `cmd/openfield/main.go:122` |
| 服务协程异常退出 | `cmd/openfield/main.go:159` |
| 协议描述符与静态表加载失败 | `cmd/openfield/main.go:215`、`cmd/openfield/main.go:219` |
| 日志目录创建失败 | `cmd/openfield/main.go:74` |

## 5. 关联测试与验收命令

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestStartupMessagesAligned` | 四表键集、非空条目与占位符一致 | `go test ./cmd/openfield -run TestStartupMessagesAligned -count=1` |
| `TestStartupMessagesRenderLanguage` | 启动横幅四种语言只输出对应一侧 | `go test ./cmd/openfield -run TestStartupMessagesRenderLanguage -count=1` |
| `TestStartupMessagesFallbackToEnglish` | 空值与未支持取值回落到英文 | `go test ./cmd/openfield -run TestStartupMessagesFallbackToEnglish -count=1` |
| `TestContainerNoticesUseTargetAndActualVersions` | 版本不匹配提示带实际与目标版本 | `go test ./cmd/openfield -run TestContainerNoticesUseTargetAndActualVersions -count=1` |
| `TestUnknownValuePlaceholderFollowsLanguage` | 容器没有版本时占位文本跟随语言 | `go test ./cmd/openfield -run TestUnknownValuePlaceholderFollowsLanguage -count=1` |
| `TestConsoleSwitchUpdatesShutdownMessages` | `lang` 切换后运行时状态与关服提示立即使用新语言，写回失败也保持 | `go test ./cmd/openfield -run TestConsoleSwitchUpdatesShutdownMessages -count=1` |
