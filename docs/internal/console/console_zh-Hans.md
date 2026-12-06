# 控制台交互与行编辑

> 覆盖源码：`internal/console/console.go`、`internal/console/console_complete.go`、`internal/console/console_history.go`、`internal/console/console_line.go`、`internal/console/console_tty.go`、`internal/console/console_ansi_windows.go`、`internal/console/console_ansi_other.go`
> 核对基线：`303bbe1`
> 最后核对：2026-12-07

本页只说明新增的交互能力与降级边界，命令清单与参数语义仍以 `docs/internal/netx-and-dispatch/dispatch-and-http_zh-Hans.md` 第 3.3 节为准

## 1. 模块定位与职责边界

| 职责 | 行为 | 源码依据 |
| --- | --- | --- |
| 命令分派 | `Console.Execute` 签名与 `cmd*` 输出文案保持原样，不受交互改造影响 | `internal/console/console.go:131-169` |
| 非 TTY 输入 | 管道与重定向输入继续使用 `bufio.Scanner` 逐行读取，不输出任何控制序列 | `internal/console/console.go:93-126` |
| TTY 输入 | 直接来自 `*os.File` 的终端输入进入原始终端模式与行编辑器 | `internal/console/console.go:81-88`、`internal/console/console_tty.go:34-49` |
| 纯逻辑分层 | 补全、历史与编辑状态不持有终端或引擎依赖，可由单测直接调用 | `internal/console/console_complete.go:112-121`、`internal/console/console_history.go:25-33`、`internal/console/console_line.go:28-35` |

## 2. 核心数据结构与持久化

| 结构 | 字段与上限 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Completion` | `Word`、`Start`、`Matches`、`CommonPrefix`、`Suggestion` | 描述一次 Tab 补全的输入区间与结果 | `internal/console/console_complete.go:112-121` |
| `History` | 默认 128 条，单条最多 4096 rune | 空行与重复末条不入库，超长行截断，游标位于条目数时表示新行 | `internal/console/console_history.go:13-33` |
| `LineEditor` | `buf`、`caret`、`history` | 光标按 rune 下标维护，插入上限 4096 rune | `internal/console/console_line.go:18-35` |

历史只存在于内存，进程退出后不写盘，也不改变 `player_kv` 等持久化命名空间

## 3. 协议与入口清单

| 入口 | 触发条件 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Run` | 任意输入 | 先通过 `c.t("console_ready")` 打印一次就绪横幅，再按输入是否为终端文件分派路径 | `internal/console/console.go:81-88` |
| `runLines` | 非 TTY | 扫描每行交给 `Execute`，输出与退出回调沿用原逻辑 | `internal/console/console.go:93-126` |
| `runRaw` | TTY 且 `MakeRaw` 成功 | 逐键驱动编辑器，`MakeRaw` 失败时回落到 `runLines` | `internal/console/console_tty.go:70-76` |
| `CompleteAtLocalized` | Tab | 按当前语言附加 items 分类词后生成候选并匹配前缀 | `internal/console/console_complete.go:103-110` |
| `ApplyCompletion` | Tab | 唯一匹配补空格，多匹配补公共前缀，无匹配只保留建议 | `internal/console/console_complete.go:179-210` |
| `History.Up` / `History.Down` | 上/下方向键 | 到达最早或最新条目后保持边界，返回新行时恢复草稿 | `internal/console/console_history.go:74-107` |

## 4. 配置表依赖

本交互不读取 YAML 配置，也不访问静态表，补全候选来自 `completionCatalog` 的固定词表、`internal/i18n` 的 `LangZhHans`/`LangEnUS` 常量与 `complete_item_keyword` 的本地化分类词

新增 `golang.org/x/term v0.48.0` 作为直接依赖，其 `golang.org/x/sys v0.50.0` 要求与现有间接依赖版本一致，未引起其他模块升级

## 5. 关键调用链与状态机

| 步骤 | 输入 | 动作 | 源码依据 |
| --- | --- | --- | --- |
| 1 | 普通按键 | 解码 UTF-8 rune 后插入缓冲区并整行重绘 | `internal/console/console_tty.go:181-199`、`internal/console/console_line.go:98-114` |
| 2 | Tab | 生成候选、应用补全、按当前语言显示提示或最近建议 | `internal/console/console_tty.go:132-141`、`internal/console/i18n.go:264-266` |
| 3 | 上/下方向键 | 读取 ESC 序列后切换历史条目并整行重绘 | `internal/console/console_tty.go:163-180`、`internal/console/console_tty.go:208-227` |
| 4 | 回车 | 记录历史、提交 `Execute`、打印输出并重新显示提示符 | `internal/console/console_tty.go:142-158` |
| 5 | 重绘时机 | 只在按键处理后调用一次 `draw()`，不设定时器，无按键时不写屏幕 | `internal/console/console_tty.go:100-199` |
| 6 | Ctrl+C / Ctrl+D / ctx 取消 | 结束循环并恢复终端模式，Ctrl+C 触发 `onQuit` | `internal/console/console_tty.go:103-129` |

## 6. 并发、锁顺序与不变量

| 项 | 说明 | 源码依据 |
| --- | --- | --- |
| 读写线程 | 按键读取在单独协程，重绘与 `Execute` 都在 `runRaw` 主协程，编辑器状态无跨协程访问 | `internal/console/console_tty.go:86-107` |
| 日志交错 | 日志由其他 goroutine 直接写 stderr，可能把提示符顶到上方，不做定时补救 | `internal/console/console_tty.go:100-199` |
| 不变量 | 就绪横幅只打印一次；非 TTY 路径不发 ANSI；空行不进入历史 | `internal/console/console.go:81-88`、`internal/console/console.go:93-126`、`internal/console/console_history.go:45-72` |

降级边界：`TERM=dumb` 与虚拟终端模式打开失败的 Windows 控制台不输出清行和光标序列，改为换行重绘，输入仍可编辑但旧提示会留在屏幕上

输入被包装为非 `*os.File` 的 reader 时走行扫描路径，Tab 与方向键保持普通字节输入，组合字符与东亚宽字符可能让光标列估算出现偏差

## 7. 关联测试与验收命令

新增 `internal/console/console_complete_test.go`、`internal/console/console_history_test.go` 与 `internal/console/console_line_test.go`，覆盖候选生成、前缀匹配、`language` 命令与语言参数补全、`scenes` 双语标题与空结果、按语言输出建议、历史翻页边界、空输入与超长输入以及渲染降级

| 命令 | 用途 |
| --- | --- |
| `go vet ./...` | 静态检查全部包 |
| `go test -p=1 ./...` | 串行运行全部测试 |
| `$env:GOMEMLIMIT="2GiB"` | 测试前限制 Go 堆上限 |
