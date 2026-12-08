# 控制台交互与行编辑

> 覆盖源码：`internal/console/console.go`、`internal/console/console_complete.go`、`internal/console/console_history.go`、`internal/console/console_line.go`、`internal/console/console_tty.go`、`internal/console/console_ansi_windows.go`、`internal/console/console_ansi_other.go`、`internal/console/i18n.go`
> 核对基线：`d31ec23`
> 最后核对：2026-12-07

本页覆盖控制台命令清单、统一的 `give` 参数语义、交互能力与降级边界，协议与报文入口另见 `docs/internal/netx-and-dispatch/dispatch-and-http_zh-Hans.md`

## 1. 模块定位与职责边界

| 职责 | 行为 | 源码依据 |
| --- | --- | --- |
| 命令分派 | `Console.Execute` 分派 help、give、online、tp、ls、account、photo、tps、debug、language 与 quit，其中 `ls` 按当前控制台语言显示与搜索静态表名称，输出文案经 `c.t` 查表 | `internal/console/console.go:135-171` |
| 非 TTY 输入 | 管道与重定向输入使用 `bufio.Scanner` 逐行读取，不输出任何控制序列 | `internal/console/console.go:97-130` |
| TTY 输入 | 直接来自 `*os.File` 的终端输入进入原始终端模式与行编辑器 | `internal/console/console.go:85-92`、`internal/console/console_tty.go:34-49` |
| 纯逻辑分层 | 补全、历史与编辑状态不持有终端或引擎依赖，可由单测直接调用 | `internal/console/console_complete.go:110-218`、`internal/console/console_history.go:25-33`、`internal/console/console_line.go:28-35` |

## 2. 核心数据结构与持久化

| 结构 | 字段与上限 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Completion` | `Word`、`Start`、`Matches`、`CommonPrefix`、`Suggestion` | 描述一次 Tab 补全的输入区间与结果 | `internal/console/console_complete.go:117-123` |
| `History` | 默认 128 条，单条最多 4096 rune | 空行与重复末条不入库，超长行截断，游标位于条目数时表示新行 | `internal/console/console_history.go:13-33` |
| `LineEditor` | `buf`、`caret`、`history` | 光标按 rune 下标维护，插入上限 4096 rune | `internal/console/console_line.go:18-35` |

历史只存在于内存，进程退出后不写盘，也不改变 `player_kv` 等持久化命名空间

## 3. 命令清单与参数

| 命令 | 别名 | 参数形式 | 行为 | 源码依据 |
| --- | --- | --- | --- | --- |
| `help` | `?` | `help [cmd]` | 列出全部命令或某个命令的详细参数与合法值 | `console.go:173-270` |
| `online` | `list` | 无参数 | 列出在线玩家的 UID、昵称、世界、频道与连接地址 | `console.go:326-340` |
| `give` | 无 | 旧版道具、类型化道具或类型化角色形式 | 发放道具或角色并输出处理结果 | `console.go:514-663` |
| `tp` | 无 | `tp world/channel/list ...` | 解析世界后切换世界、频道或二者 | `console.go:681-767` |
| `ls` | 无 | `ls <scene\|char\|item> [关键词] [页码]` | 按当前控制台语言分页查询场景、角色与道具静态表（每页 20 条） | `console.go:366-512` |
| `account` | `acc` | `create` / `del` / `change` / `list` 子命令 | 管理账号与密码 | `console.go:789-871` |
| `photo` | 无 | `photo reset <uid\|all>` | 重置照片墙每日上传限额 | `console.go:272-290` |
| `photoreset` | 无 | `photoreset <uid\|all>` | 前置 `reset` 后转 `cmdPhoto` | `console.go:158-159` |
| `tps` | `status` | 无参数 | 输出同步 TPS、tick 耗时、包速率与运行时指标 | `console.go:313-324` |
| `debug` | 无 | `debug [on\|off]` | 无参切换全量报文调试日志 | `console.go:292-311` |
| `language` | `lang` | `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | 查看或切换控制台语言，运行时值优先于配置 | `console.go:824-842` |
| `quit` | `exit`、`stop` | 无参数 | 返回退出标志并由 `Run` 调用 `onQuit` | `console.go:166-167` |

### 3.1 `give` 类型化形式

`give` 保留旧版纯数字道具语法，并新增显式道具与角色形式；只有第二个参数位置的 `item` 与 `char` 会被识别为类型词，因此数字道具 ID 仍保持原有含义

| 形式 | 行为 | 源码依据 |
| --- | --- | --- |
| `give <uid\|all> <item_id\|all> [amount]` | 旧版道具形式，继续兼容 | `console.go:531-539`、`console.go:541-615` |
| `give <uid\|all> item <item_id\|all> [amount]` | 类型化道具形式，复用同一套道具解析与在线/离线分支 | `console.go:514-529`、`console.go:541-615` |
| `give <uid> char <char_id> [char_id...]` | 为单个账号添加一个或多个角色，不接受数量参数 | `console.go:514-529`、`console.go:620-663` |
| `give all char ...` | 角色发放必须指定单个 UID，因此返回专用本地化提示 | `console.go:621-623`、`i18n.go:246` |

角色发放复用 `GrantCharacters` 完成账号与角色编号校验

| 项 | 行为 | 源码依据 |
| --- | --- | --- |
| 账号解析 | 未注册 UID 在读取或写入角色列表前即被拒绝 | `dispatch/server.go:186-205` |
| 角色校验 | 每个编号都必须存在于从外部 OFPD 容器解码出的 `Characters` 表，任一未知编号即整体拒绝 | `characters.go:465-481` |
| 已拥有角色 | 跳过且保留等级、最大等级、经验、星级、技能与时装预设 | `characters.go:483-492` |
| 持久化 | 通过 `saveCharacters` 写入 `characters` 命名空间下的 `roster_json`，不新增存储键 | `characters.go:408-422`、`characters.go:493-500` |
| 在线目标 | 不向在线客户端推送角色列表，新增角色在下次登录的 1006 中随完整角色列表下发 | `characters.go:449-509`、`engine.go:1379-1406` |
| 汇总输出 | 一行输出新增与跳过的角色编号，并在有新增时提示需重新登录，空列表渲染为本地化占位词 | `console.go:640-657`、`console.go:873-882`、`i18n.go:246-254` |

角色编号先去重并按升序处理，保证写入与汇总顺序稳定；命令不改变在线会话的客户端角色列表

## 4. 协议与入口清单

| 入口 | 触发条件 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Run` | 任意输入 | 先通过 `c.t("console_ready")` 打印一次就绪横幅，再按输入是否为终端文件分派路径 | `internal/console/console.go:85-92` |
| `runLines` | 非 TTY | 扫描每行交给 `Execute`，输出与退出回调沿用原逻辑 | `internal/console/console.go:97-130` |
| `runRaw` | TTY 且 `MakeRaw` 成功 | 逐键驱动编辑器，`MakeRaw` 失败时回落到 `runLines` | `internal/console/console_tty.go:79-85` |
| `CompleteAt` | Tab | 按光标前文本生成命令、`ls` 类型或子命令候选并匹配前缀 | `internal/console/console_complete.go:130-185` |
| `CompleteAtWithGiveItems` | `give <uid> item ` 后按 Tab | 在 item 位置把 `SearchItems` 返回的常用道具 ID 追加到 `all` 候选之后 | `internal/console/console_complete.go:110-112`、`console.go:665-679` |
| `ApplyCompletion` | Tab | 唯一匹配补空格，多匹配补公共前缀，无匹配只保留建议 | `internal/console/console_complete.go:192-218` |
| `History.Up` / `History.Down` | 上/下方向键 | 到达最早或最新条目后保持边界，返回新行时恢复草稿 | `internal/console/console_history.go:74-107` |

## 5. 配置表依赖

控制台不读取 YAML 配置，补全候选来自 `completionCatalog` 固定词表以及 `give <uid> item ` 位置追加的常用道具 ID（`internal/console/console_complete.go:39-52`、`console.go:665-679`）

`give char` 形式按从外部 OFPD 容器解码出的 `Characters` 表校验角色编号，容器路径缺失时该表为空，因此任一请求编号都会按未知编号整体拒绝

新增 `golang.org/x/term v0.48.0` 作为直接依赖，其 `golang.org/x/sys v0.50.0` 要求与现有间接依赖版本一致，未引起其他模块升级

## 6. 关键调用链与状态机

| 步骤 | 输入 | 动作 | 源码依据 |
| --- | --- | --- | --- |
| 1 | 普通按键 | 解码 UTF-8 rune 后插入缓冲区并整行重绘 | `internal/console/console_tty.go:181-199`、`internal/console/console_line.go:98-114` |
| 2 | Tab | 生成候选、应用补全、按当前语言显示提示或最近建议 | `internal/console/console_tty.go:147-160`、`internal/console/i18n.go:284-286` |
| 3 | 上/下方向键 | 读取 ESC 序列后切换历史条目并整行重绘 | `internal/console/console_tty.go:163-180`、`internal/console/console_tty.go:208-227` |
| 4 | 回车 | 记录历史、提交 `Execute`、打印输出并重新显示提示符 | `internal/console/console_tty.go:161-177` |
| 5 | 重绘时机 | 只在按键处理后调用一次 `draw()`，不设定时器，无按键时不写屏幕 | `internal/console/console_tty.go:100-199` |
| 6 | Ctrl+C / Ctrl+D / ctx 取消 | 结束循环并恢复终端模式，Ctrl+C 触发 `onQuit` | `internal/console/console_tty.go:118-138` |

## 7. 并发、锁顺序与不变量

| 项 | 说明 | 源码依据 |
| --- | --- | --- |
| 读写线程 | 按键读取在单独协程，重绘与 `Execute` 都在 `runRaw` 主协程，编辑器状态无跨协程访问 | `internal/console/console_tty.go:96-114` |
| 日志交错 | 日志由其他 goroutine 直接写 stderr，可能把提示符顶到上方，不做定时补救 | `internal/console/console_tty.go:100-199` |
| 不变量 | 就绪横幅只打印一次；非 TTY 路径不发 ANSI；空行不进入历史 | `internal/console/console.go:85-92`、`internal/console/console.go:97-130`、`internal/console/console_history.go:45-72` |
| 角色写入 | `GrantCharacters` 先在加锁前校验账号，角色列表的读取、更新与保存在同一把 `invMu` 内完成 | `characters.go:457-497` |

降级边界：`TERM=dumb` 与虚拟终端模式打开失败的 Windows 控制台不输出清行和光标序列，改为换行重绘，输入仍可编辑但旧提示会留在屏幕上

输入被包装为非 `*os.File` 的 reader 时走行扫描路径，Tab 与方向键保持普通字节输入，组合字符与东亚宽字符可能让光标列估算出现偏差

## 8. 关联测试与验收命令

新增 `internal/console/console_complete_test.go`、`internal/console/console_history_test.go`、`internal/console/console_line_test.go`、`internal/console/console_ls_test.go` 与 `internal/console/console_grant_char_test.go`，覆盖候选生成、`ls` 分页与按语言检索、前缀匹配、按语言输出建议、历史翻页边界、空输入与超长输入、统一 `give` 解析、`give char` 校验与单语渲染

| 命令 | 用途 |
| --- | --- |
| `go vet ./...` | 静态检查全部包 |
| `go test -p=1 ./...` | 串行运行全部测试 |
| `$env:GOMEMLIMIT="2GiB"` | 测试前限制 Go 堆上限 |
