# 控制台交互与行编辑

> 覆盖源码：`internal/console/console.go`、`internal/console/console_chat.go`、`internal/console/console_permission.go`、`internal/console/console_permission_groups.go`、`internal/console/console_permission_tree.go`、`internal/console/console_complete.go`、`internal/console/console_history.go`、`internal/console/console_line.go`、`internal/console/console_tty.go`、`internal/console/console_ansi_windows.go`、`internal/console/console_ansi_other.go`、`internal/console/i18n.go`、`internal/console/i18n_permission.go`、`internal/game/messages.go`
> 核对基线：`99683af`（当前工作树）
> 最后核对：2026-12-11

本页覆盖控制台命令清单、统一的 `give` 参数语义、权限命令与聊天控制台映射、交互能力与降级边界，协议与报文入口另见 `docs/internal/netx-and-dispatch/dispatch-and-http_zh-Hans.md`

## 1. 模块定位与职责边界

| 职责 | 行为 | 源码依据 |
| --- | --- | --- |
| 命令分派 | `Console.execute` 分派 help、ping、give、online、tp、ls、account、photo、tps、debug、language 与 quit，其中 `ls` 按当前控制台语言显示与搜索静态表名称，输出文案经 `c.t` 查表 | `internal/console/console.go:176-229` |
| 本地最高权限 | `Execute` 以操作者 0 分派，本地控制台不做权限校验，聊天侧由 `ExecuteAs` 先校验节点 | `internal/console/console.go:167-169`、`internal/console/console_chat.go:99-132` |
| 非 TTY 输入 | 管道与重定向输入使用 `bufio.Scanner` 逐行读取，不输出任何控制序列 | `internal/console/console.go:129-162` |
| TTY 输入 | 直接来自 `*os.File` 的终端输入进入原始终端模式与行编辑器 | `internal/console/console.go:117-124`、`internal/console/console_tty.go:29` |
| 纯逻辑分层 | 补全、历史与编辑状态不持有终端或引擎依赖，可由单测直接调用 | `internal/console/console_complete.go:190-317`、`internal/console/console_history.go:25-33`、`internal/console/console_line.go:28-35` |

## 2. 核心数据结构与持久化

| 结构 | 字段与上限 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Completion` | `Word`、`Start`、`Matches`、`CommonPrefix`、`Suggestion` | 描述一次 Tab 补全的输入区间与结果 | `internal/console/console_complete.go:190-201` |
| `History` | 默认 128 条，单条最多 4096 rune | 空行与重复末条不入库，超长行截断，游标位于条目数时表示新行 | `internal/console/console_history.go:13-33` |
| `LineEditor` | `buf`、`caret`、`history` | 光标按 rune 下标维护，插入上限 4096 rune | `internal/console/console_line.go:28-35` |

历史只存在于内存，进程退出后不写盘，也不改变 `player_kv` 等持久化命名空间

## 3. 命令清单与参数

| 命令 | 别名 | 参数形式 | 行为 | 源码依据 |
| --- | --- | --- | --- | --- |
| `help` | `?` | `help [cmd]` | 列出全部命令或某个命令的详细参数与合法值，本地控制台展示全量条目 | `console.go:185-191`、`console.go:231-334` |
| `ping` | 无 | 无参数 | 返回存活回复 `ping_pong`，本地与聊天控制台共用 | `console.go:216-217`、`console.go:385-387` |
| `online` | `list` | 无参数 | 列出在线玩家的 UID、昵称、世界、频道与连接地址 | `console.go:402-416` |
| `give` | 无 | 旧版道具、类型化道具或类型化角色形式 | 发放道具或角色并输出处理结果 | `console.go:590-740` |
| `tp` | 无 | `tp world/channel/list ...` | 解析世界后切换世界、频道或二者 | `console.go:758-813` |
| `ls` | 无 | `ls <scene\|char\|item> [关键词] [页码]` | 按当前控制台语言分页查询场景、角色与道具静态表（每页 20 条） | `console.go:442-527` |
| `account` | `acc` | `create` / `del` / `change` / `list` 子命令 | 管理账号与密码 | `console.go:876-958` |
| `photo` | 无 | `photo reset <uid\|all>` | 重置照片墙每日上传限额 | `console.go:341-359` |
| `photoreset` | 无 | `photoreset <uid\|all>` | 前置 `reset` 后转 `cmdPhoto` | `console.go:214-215` |
| `tps` | `status` | 无参数 | 输出同步 TPS、tick 耗时、包速率与运行时指标 | `console.go:389-400` |
| `debug` | 无 | `debug [on\|off]` | 无参切换全量报文调试日志 | `console.go:361-380` |
| `language` | `lang` | `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | 查看或切换控制台语言，运行时值优先于配置 | `console.go:848-867` |
| `op` / `deop` / `perm` | `perm` 另有 `perms`、`permissions` | 见权限命令条目 | 授予撤销管理员、权限帮助与权限树、节点与权限组管理，详见权限文档 | `console.go:204-209`、`console_permission.go:62-538` |
| `quit` | `exit`、`stop` | 无参数 | 返回退出标志并由 `Run` 调用 `onQuit` | `console.go:224-225` |

### 3.1 `give` 类型化形式

`give` 保留旧版纯数字道具语法，并新增显式道具与角色形式；只有第二个参数位置的 `item` 与 `char` 会被识别为类型词，因此数字道具 ID 仍保持原有含义

| 形式 | 行为 | 源码依据 |
| --- | --- | --- |
| `give <uid\|all> <item_id\|all> [amount]` | 旧版道具形式，继续兼容 | `console.go:607-615` |
| `give <uid\|all> item <item_id\|all> [amount]` | 类型化道具形式，复用同一套道具解析与在线/离线分支 | `console.go:590-605`、`console.go:617-694` |
| `give <uid> char <char_id> [char_id...]` | 为单个账号添加一个或多个角色，不接受数量参数 | `console.go:590-605`、`console.go:696-740` |
| `give all char ...` | 角色发放必须指定单个 UID，因此返回专用本地化提示 | `console.go:696-740` |

角色发放复用 `GrantCharacters` 完成账号与角色编号校验

| 项 | 行为 | 源码依据 |
| --- | --- | --- |
| 账号解析 | 未注册 UID 在读取或写入角色列表前即被拒绝 | `dispatch/server.go:186-205` |
| 角色校验 | 每个编号都必须存在于从外部 OFPD 容器解码出的 `Characters` 表，任一未知编号即整体拒绝 | `characters.go:465-481` |
| 已拥有角色 | 跳过且保留等级、最大等级、经验、星级、技能与时装预设 | `characters.go:483-492` |
| 持久化 | 通过 `saveCharacters` 写入 `characters` 命名空间下的 `roster_json`，不新增存储键 | `characters.go:408-422`、`characters.go:493-500` |
| 在线目标 | 不向在线客户端推送角色列表，新增角色在下次登录的 1006 中随完整角色列表下发 | `characters.go:449-509`、`engine.go:1379-1406` |
| 汇总输出 | 一行输出新增与跳过的角色编号，并在有新增时提示需重新登录，空列表渲染为本地化占位词 | `console.go:696-740` |

角色编号先去重并按升序处理，保证写入与汇总顺序稳定；命令不改变在线会话的客户端角色列表

### 3.2 权限命令入口

| 命令 | 参数形式 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `perm` | 无参数、`perm help` | 输出多行权限帮助（`chatPermHelp` 按调用者权限过滤），与 `help perm` 相同，本地控制台显示全部条目 | `console_permission.go:99-120`、`console_permission.go:507-538` |
| `perm ls` | 无参数 | 只输出完整权限树，不含权限组概览；聊天侧需要 `admin.perm` | `console_permission.go:99-120`、`console_permission.go:127-156` |
| `perm check` | `perm check [uid]` | 先输出直接授予与权限组两段（含永久或剩余时长）再输出有效权限树，本地控制台不校验调用者 | `console_permission.go:161-209`、`console_permission_tree.go:164-174` |
| `perm node add` | `perm node add <uid> <node> [duration]` | 授予一个节点，可带仅 `d/h/m/s` 的时长，省略或 `forever` 表示无到期 | `console_permission.go:214-260`、`console_permission.go:410-429` |
| `perm node del\|remove` | `perm node del\|remove <uid> <node>` | 撤销一个直接授予节点，`remove` 与 `del` 等价且不接受时长 | `console_permission.go:214-260` |
| `perm group add` / `perm group del\|remove` | `perm group add <uid> <group> [duration]`、`perm group del\|remove <uid> <group>` | 限时加入或移出权限组成员，`remove` 与 `del` 等价且移出不接受时长 | `console_permission.go:340-387` |
| `perm group list\|show\|create\|delete` | 组管理子命令 | 查看组概览与详情、创建自定义组、删除自定义组 | `console_permission.go:267-303`、`console_permission_groups.go:19-77` |
| `perm group node add\|del` | `perm group node add\|del <group> <node>` | 向组增删节点，不接受时长参数 | `console_permission.go:308-335` |

时长解析复用 `game.ParseMuteDuration`，因此单位、重复单位与溢出校验与禁言命令共享（`mute.go:73-122`、`console_permission.go:410-429`）

Tab 补全：`perm ` 给出 `ls`、`check`、`node`、`group`、`help`，`perm node ` 给出 `add`、`del`、`remove`，`perm node add <uid> `（含 `del`/`remove` 位置）给出节点标识；`perm group add|del|remove|show|create|delete` 后给出权限组标识，`perm group node add|del` 后先给出权限组标识、再给出节点标识（`console_complete.go:54`、`console_complete.go:92-114`、`console_complete.go:238-258`）

## 4. 协议与入口清单

| 入口 | 触发条件 | 行为 | 源码依据 |
| --- | --- | --- | --- |
| `Run` | 任意输入 | 先通过 `c.t("console_ready")` 打印一次就绪横幅，再按输入是否为终端文件分派路径 | `internal/console/console.go:117-124` |
| `runLines` | 非 TTY | 扫描每行交给 `Execute`，输出与退出回调沿用原逻辑 | `internal/console/console.go:129-162` |
| `runRaw` | TTY 且 `MakeRaw` 成功 | 逐键驱动编辑器，`MakeRaw` 失败时回落到 `runLines` | `internal/console/console_tty.go:79-85` |
| `CompleteAt` | Tab | 按光标前文本生成命令、`ls` 类型或子命令候选并匹配前缀 | `internal/console/console_complete.go:203-284` |
| `CompleteAtWithGiveItems` | `give <uid> item ` 后按 Tab | 在 item 位置把 `SearchItems` 返回的常用道具 ID 追加到 `all` 候选之后 | `internal/console/console_complete.go:174-181`、`console.go:742-756` |
| `ApplyCompletion` | Tab | 唯一匹配补空格，多匹配补公共前缀，无匹配只保留建议 | `internal/console/console_complete.go:285-317` |
| `History.Up` / `History.Down` | 上/下方向键 | 到达最早或最新条目后保持边界，返回新行时恢复草稿 | `internal/console/console_history.go:74-107` |

## 5. 配置表依赖

控制台不读取 YAML 配置，补全候选来自固定词表以及 `give <uid> item ` 位置追加的常用道具 ID（`internal/console/console_complete.go:131-165`、`console.go:742-756`）

`give char` 形式按从外部 OFPD 容器解码出的 `Characters` 表校验角色编号，容器路径缺失时该表为空，因此任一请求编号都会按未知编号整体拒绝

新增 `golang.org/x/term v0.48.0` 作为直接依赖，其 `golang.org/x/sys v0.50.0` 要求与现有间接依赖版本一致，未引起其他模块升级

## 6. 关键调用链与状态机

| 步骤 | 输入 | 动作 | 源码依据 |
| --- | --- | --- | --- |
| 1 | 普通按键 | 解码 UTF-8 rune 后插入缓冲区并整行重绘 | `internal/console/console_tty.go:181-199`、`internal/console/console_line.go:98-115` |
| 2 | Tab | 生成候选、应用补全、按当前语言显示提示或最近建议 | `internal/console/console_tty.go:147-160` |
| 3 | 上/下方向键 | 读取 ESC 序列后切换历史条目并整行重绘 | `internal/console/console_tty.go:163-180`、`internal/console/console_tty.go:208-227` |
| 4 | 回车 | 记录历史、提交 `Execute`、打印输出并重新显示提示符 | `internal/console/console_tty.go:161-177` |
| 5 | 重绘时机 | 只在按键处理后调用一次 `draw()`，不设定时器，无按键时不写屏幕 | `internal/console/console_tty.go:100-199` |
| 6 | Ctrl+C / Ctrl+D / ctx 取消 | 结束循环并恢复终端模式，Ctrl+C 触发 `onQuit` | `internal/console/console_tty.go:118-138` |

## 7. 并发、锁顺序与不变量

| 项 | 说明 | 源码依据 |
| --- | --- | --- |
| 读写线程 | 按键读取在单独协程，重绘与 `Execute` 都在 `runRaw` 主协程，编辑器状态无跨协程访问 | `internal/console/console_tty.go:96-114` |
| 日志交错 | 日志由其他 goroutine 直接写 stderr，可能把提示符顶到上方，不做定时补救 | `internal/console/console_tty.go:100-199` |
| 不变量 | 就绪横幅只打印一次；非 TTY 路径不发 ANSI；空行不进入历史 | `internal/console/console.go:117-124`、`internal/console/console.go:129-162`、`internal/console/console_history.go:45-72` |
| 角色写入 | `GrantCharacters` 先在加锁前校验账号，角色列表的读取、更新与保存在同一把 `invMu` 内完成 | `characters.go:457-497` |

降级边界：`TERM=dumb` 与虚拟终端模式打开失败的 Windows 控制台不输出清行和光标序列，改为换行重绘，输入仍可编辑但旧提示会留在屏幕上

输入被包装为非 `*os.File` 的 reader 时走行扫描路径，Tab 与方向键保持普通字节输入，组合字符与东亚宽字符可能让光标列估算出现偏差

## 8. 游戏内聊天控制台

好友列表固定注入编号 `1000000000` 的虚拟好友；读取好友列表与名片不会创建玩家档案，删除与拉黑请求返回 `StatusCode_BAD_REQ` 并回发一条本地化说明，好友存档中不出现该编号

玩家发往该编号的私聊文本由 `Console.ExecuteAs` 交给命令分派器，输出以虚拟好友名义分段回发（每段最多 200 字符、最多 8 段，超出追加截断提示）；单条命令超过 512 字符直接拒绝

`ChatCommandNode` 把每行命令映射到统一节点，空节点表示由命令处理器自行校验（`internal/console/console_chat.go:53-92`）

| 命令 | 需要节点 | 行为 |
| --- | --- | --- |
| `help` | `help` | 按调用者实际权限过滤的帮助，见本节后文 |
| `ping` | `ping` | 返回存活回复，默认组已授予，无需额外授权 |
| `online`、`list` | `admin.online` | 查询在线玩家 |
| `ls` | `admin.ls` | 分页查询静态表 |
| `tps`、`status` | `admin.tps` | 查询运行状态 |
| `mute` | `admin.chat.mute` | 走引擎带操作者校验的禁言接口 |
| `unmute` | `admin.chat.unmute` | 走引擎带操作者校验的解禁接口 |
| `give` | `admin.give` | 发放道具或角色 |
| `tp` | `admin.tp` | 传送玩家 |
| `account`、`acc` | `admin.account` | 管理账号与密码 |
| `photo`、`photoreset` | `admin.photo` | 重置照片墙上传限额 |
| `op`、`deop` | `admin.op` | 授予或撤销管理员节点 |
| `debug` | `admin.debug` | 开关全量报文调试日志 |
| `perm`、`perms`、`permissions` | 特殊分派 | `perm` 不走单节点门禁，由处理器按查询、管理与组操作分别校验 |
| `quit`、`exit`、`stop`、`language`、`lang` | 不可用 | 在映射层直接阻断，聊天控制台不提供关闭服务端或改写本地配置的入口 |

`perm` 自身查询由默认组的 `perm.check` 授权，查询他人需要 `admin.perm.check.all` 或动态 `admin.perm.check.<uid>`，节点增删与组增删分别按 `admin.perm.node.*` 与 `admin.perm.group.*` 校验，持有 `admin.perm` 或 `admin` 时经祖先继承同样通过（`console_permission.go:127-156`、`console_permission.go:176-186`）
`perm`、`perm help` 与 `help perm` 在聊天侧共用 `chatPermHelp` 过滤输出，默认组仅显示 `perm check` 与 `perm help`，节点与组条目只对持有对应节点的调用者显示；`perm ls` 需要 `admin.perm`，无此节点时拒绝（`console_permission.go:507-538`）

`help` 与 `help <cmd>` 在聊天侧按执行者权限过滤：无参只列出可执行命令并以 `chat_help_title` 为标题，带主题时只展开有权限的详情，无权限与未知主题统一返回未知帮助（`console_chat.go:134-161`、`console_chat.go:30-46`）

本地控制台的 `help` 仍展示全量条目，不按任何玩家权限过滤（`console.go:231-334`）

授予父节点覆盖其全部后代，例如授予 `admin` 覆盖全部 `admin.*` 命令，授予 `admin.chat` 覆盖禁言与解禁，单独授予叶子只覆盖对应命令

未授予节点时回发 `chat_permission_denied`，权限存档读取失败时回发 `chat_permission_error`，命令不可用时回发 `chat_command_unavailable`，三者均由四语表渲染（`internal/console/console_chat.go:105-120`）

切换控制台语言时，启动入口把同一运行时语言句柄依次注入 netx、dispatch 与 game，游戏内提示因此跟随控制台当前语言（`internal/game/messages.go:104-119`、`cmd/openfield/main.go:57-59`）

`cmdMute` 与 `cmdUnmute` 在操作者非零时改用 `MutePlayerAs` / `UnmutePlayerAs`，本地控制台仍走无校验的 `MutePlayer` / `UnmutePlayer`（`mute.go:171-203`）

## 9. 权限树展示

`perm ls` 只按注册顺序渲染完整权限树，不输出权限组概览，每行包含节点标识、本地化名称与本地化说明，多个根节点逐行列出，子节点用 `├──`、`└──` 与 `│` 表示层级（`console_permission_tree.go:76-89`、`console_permission.go:110-111`）

```text
权限树（22 个节点）:
admin  授权管理员（管理全部节点，包含权限授予与撤销）
├── admin.perm  权限管理（权限管理子树的根，覆盖节点与组增删及全量查询）
│   ├── admin.perm.node.add  授予节点（向玩家授予节点）
│   ├── admin.perm.node.del  撤销节点（撤销玩家节点）
│   ├── admin.perm.group.add  加入权限组（把玩家加入权限组）
│   ├── admin.perm.group.del  移出权限组（把玩家移出权限组）
│   └── admin.perm.check.all  查询任意玩家权限（查询任意玩家权限）
├── admin.chat  聊天管理（聊天控制台管理子树的根）
│   ├── admin.chat.mute  聊天禁言（在聊天控制台禁言）
│   └── admin.chat.unmute  聊天解禁（在聊天控制台解除禁言）
├── admin.give  发放道具与角色（发放道具或角色）
├── admin.tp  传送玩家（传送玩家）
├── admin.account  账号管理（管理账号与密码）
├── admin.photo  重置照片限额（重置照片墙每日上传限额）
├── admin.debug  调试开关（开关全量报文调试日志）
├── admin.op  管理员授予撤销（授予与撤销管理员）
├── admin.online  在线查询（查询在线玩家）
├── admin.ls  静态表查询（查询静态表）
└── admin.tps  运行状态查询（查询运行状态）
help  帮助（全员可用的帮助命令）
ping  连通检测（全员可用的连通检测）
perm.check  查询自身权限（查询自身权限）
```

`perm group list` 输出的权限组概览:
```text
权限组（1 个组）:
default  默认组（3 个节点）
    ├── help  帮助（全员可用的帮助命令）
    ├── ping  连通检测（全员可用的连通检测）
    └── perm.check  查询自身权限（查询自身权限）
```

`perm group list` 的组概览由 `permissionGroupsOverview` 渲染，默认组在前，其余组按标识升序，每组下方以树枝缩进列出节点（`console_permission_tree.go:282-301`、`console_permission_groups.go:92-114`）

`perm check <uid>` 先输出直接授予与权限组两段，每条给出永久或按读取时刻计算的剩余时长（只含非零 d/h/m/s 单位，已过期条目不显示），再以同一树形展示该玩家的有效权限，方括号标注四种来源：`[直接授予]`、`[组授予（<组名>）]`、`[沿父节点继承]` 与 `[仅路径]`，并裁剪无关分支（`console_permission_tree.go:91-184`、`console_permission_tree.go:303-341`）

动态节点（如某玩家的 `admin.perm.check.<uid>` 授予）挂到最近的一个已注册祖先之下，多个根同样逐行输出（`console_permission_tree.go:124-138`、`console_permission_tree.go:269-280`）

```text
uid=100002 的有效权限（4 个节点）:
直接授予（1）:
  admin.give  剩余 1h 30m
权限组（1）:
  default  永久
admin  授权管理员（管理全部节点，包含权限授予与撤销）[仅路径]
└── admin.give  发放道具与角色（发放道具或角色）[直接授予]
help  帮助（全员可用的帮助命令）[组授予（default）]
ping  连通检测（全员可用的连通检测）[组授予（default）]
```

## 10. 关联测试与验收命令

新增 `internal/console/console_complete_test.go`、`internal/console/console_history_test.go`、`internal/console/console_line_test.go`、`internal/console/console_ls_test.go` 与 `internal/console/console_grant_char_test.go`，覆盖候选生成、`ls` 分页与按语言检索、前缀匹配、按语言输出建议、历史翻页边界、空输入与超长输入、统一 `give` 解析、`give char` 校验与单语渲染

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestPermissionTreeRendering` | `perm ls` 树的注册顺序与树枝缩进（不含权限组概览） | `go test ./internal/console/ -run TestPermissionTreeRendering -count=1` |
| `TestPermissionTreeLocalized` | 权限树四语只输出对应语言 | `go test ./internal/console/ -run TestPermissionTreeLocalized -count=1` |
| `TestPermissionEffectiveTreeMarkers` | 有效树的直接、组、继承、仅路径四标注与分支裁剪 | `go test ./internal/console/ -run TestPermissionEffectiveTreeMarkers -count=1` |
| `TestPermissionDynamicCheckNodeDisplay` | 动态检查节点挂接与渲染 | `go test ./internal/console/ -run TestPermissionDynamicCheckNodeDisplay -count=1` |
| `TestPermissionGroupOverviewLocalized` | `perm group list` 权限组概览四语本地化渲染 | `go test ./internal/console/ -run TestPermissionGroupOverviewLocalized -count=1` |
| `TestChatCommandNodeMapping` | 聊天命令到新节点映射与特殊分派 | `go test ./internal/console/ -run TestChatCommandNodeMapping -count=1` |
| `TestExecuteAsDefaultGroupCommands` | `help`、`ping`、自身 `perm check` 与过滤后的 `perm` 帮助无额外授予可用，`perm ls` 被拒绝 | `go test ./internal/console/ -run TestExecuteAsDefaultGroupCommands -count=1` |
| `TestExecuteAsPermissionGating` | 各聊天命令按节点放行或拒绝 | `go test ./internal/console/ -run TestExecuteAsPermissionGating -count=1` |
| `TestPermCheckAuthorization` | 查询他人需要全部检查或动态节点，自查走默认组 | `go test ./internal/console/ -run TestPermCheckAuthorization -count=1` |
| `TestChatHelpFiltersByPermission` | 聊天帮助只列出可执行条目，未知主题不展开，`perm`/`perm help`/`help perm` 输出一致 | `go test ./internal/console/ -run TestChatHelpFiltersByPermission -count=1` |
| `TestExecuteAsBlocksServerControlCommands` | 退出与语言命令在聊天侧被阻断 | `go test ./internal/console/ -run TestExecuteAsBlocksServerControlCommands -count=1` |
| `TestExecuteAsLocalizedDenials` | 拒绝提示按语言渲染 | `go test ./internal/console/ -run TestExecuteAsLocalizedDenials -count=1` |
| `TestExecuteAsPermissionStorageFailure` | 权限读取失败回发错误提示 | `go test ./internal/console/ -run TestExecuteAsPermissionStorageFailure -count=1` |
| `TestExecuteAsEmptyLine` | 空行无输出且不报错 | `go test ./internal/console/ -run TestExecuteAsEmptyLine -count=1` |
| `TestConsolePermissionCommands` | `op` / `deop` / `perm` 参数校验与往返 | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionNodeCommands` | 节点增删（含时长、`remove` 别名、`1h1d1m1s` 组合、拒绝 `1y`/`1mo` 与到期显示）参数校验 | `go test ./internal/console/ -run TestConsolePermissionNodeCommands -count=1` |
| `TestConsolePermissionGroupCommands` | 权限组成员与组定义命令往返 | `go test ./internal/console/ -run TestConsolePermissionGroupCommands -count=1` |

| 命令 | 用途 |
| --- | --- |
| `go vet ./...` | 静态检查全部包 |
| `go test -p=1 ./...` | 串行运行全部测试 |
| `$env:GOMEMLIMIT="2GiB"` | 测试前限制 Go 堆上限 |
