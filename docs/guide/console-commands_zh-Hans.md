# 控制台命令手册

OpenField 启动后会打开交互式控制台
账号、发放、传送、静态表查询和状态检查都在这里完成
命令名和子命令不区分大小写，UID、ID、邮箱、密码和关键词按原样解析

> [!NOTE]
> 示例中的 UID、道具 ID、角色 ID 和世界 ID 都是占位值，请先用 `online`、`ls item`、`ls char` 和 `ls scene` 查询

## 进入控制台

看到提示符即表示控制台已就绪：

```text
[console] 交互式控制台已就绪，输入 'help' 查看可用命令
openfield> 
```

先输入 `help` 查看总览，`?` 是别名，`help <命令>` 查看单条帮助
启动后仍是英文时，执行 `language zh-Hans`、`language zh-Hant` 或 `language ja-JP` 切换语言

逐行编辑模式下按 `Tab` 补全命令、子命令和参数，`↑` / `↓` 翻看最近 128 条历史

## 命令速查

| 命令 | 别名 | 用途 | 最简示例 |
| --- | --- | --- | --- |
| `help [命令]` | `?` | 查看总览或单条帮助 | `help give` |
| `ping` | 无 | 检测控制台是否在线并返回 pong | `ping` |
| `online` | `list` | 查看在线玩家、世界、频道和地址 | `online` |
| `give <uid\|all> item <item_id\|all> [count]` | 无 | 发放道具或全部道具 | `give 100001 item 101 10` |
| `give <uid\|all> <item_id\|all> [count]` | 无 | 旧式纯数字道具发放 | `give 100001 101 10` |
| `give <uid> char <char_id> [char_id...]` | 无 | 给单个账号添加角色 | `give 100001 char 101001` |
| `ls <scene\|char\|item> [关键词] [页码]` | 无 | 分页查询静态表 | `ls item currency` |
| `tp world <uid\|all> <世界ID\|世界名>` | 子命令 `w` | 只切换世界 | `tp world 100001 9999` |
| `tp channel <uid\|all> <频道号>` | 子命令 `ch` | 只切换频道 | `tp channel 100001 2` |
| `tp <uid\|all> <世界ID\|世界名> [频道号]` | 无 | 世界与频道一起传送 | `tp 100001 9999 2` |
| `tp list [关键词]` | 子命令 `worlds`、`scenes` | 列出可传送世界 | `tp list` |
| `photo reset <uid\|all>` | `photoreset` | 重置照片墙每日上传限额 | `photo reset all` |
| `tps` | `status` | 查看 TPS、tick 耗时、包速率和内存 | `tps` |
| `debug [on\|off]` | 无 | 开关全量报文日志 | `debug on` |
| `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | `lang` | 查看或切换控制台语言 | `language zh-Hant` |
| `op <uid>` | 无 | 授予内置管理员节点 | `op 100001` |
| `deop <uid>` | 无 | 撤销内置管理员节点 | `deop 100001` |
| `perm` | `perms`、`permissions` | 显示权限帮助（按调用者权限过滤） | `perm help` |
| `perm ls` | 无 | 只显示完整权限树 | `perm ls` |
| `perm check [uid]` | 无 | 查看自己或有权查询玩家的有效权限 | `perm check 100001` |
| `perm node add <uid> <node> [duration]` | 无 | 授予节点，可指定到期时长 | `perm node add 100001 admin.chat.mute 1d1h1m1s` |
| `perm node del\|remove <uid> <node>` | 无 | 撤销节点 | `perm node del 100001 admin.chat.mute` |
| `perm group add <uid> <group> [duration]` | 无 | 把玩家加入权限组，可指定到期时长 | `perm group add 100001 example 7d` |
| `perm group del\|remove <uid> <group>` | 无 | 把玩家移出权限组 | `perm group del 100001 example` |
| `perm group list\|show\|create\|delete\|node` | 无 | 查看与管理权限组定义与概览 | `perm group list` |
| `mute <uid> [time]` | 无 | 禁言玩家，省略时长为 1h | `mute 100001 1h` |
| `unmute <uid>` | 无 | 解除玩家禁言 | `unmute 100001` |
| `quit` | `exit`、`stop` | 优雅关闭服务端 | `quit` |

## 账号管理

账号是登录页使用的邮箱与密码，游戏内昵称在客户端修改

### 创建账号

```text
account create <email> <password>
```

示例：`account create owner@example.com StrongPass123`

- 邮箱按字节计为 1–128，不能与已有账号重复
- 密码为 4–128 个字符
- 新账号会分配数字 UID，`online`、`give`、`tp` 和 `account` 都使用它
- `account add` 与 `account create` 等价

> [!WARNING]
> 不要把真实生产密码或登录令牌写进截图和 Issue

### 查看账号

```text
account list
```

`account ls` 是别名
列表显示 UID、登录邮箱、密码是否已设置，以及是否在线

### 修改密码

```text
account change <uid> <new_password>
```

示例：`account change 100001 NewStrongPass456`

修改密码会作废旧登录令牌，在线账号会被踢下线
`account passwd` 和 `account pwd` 是别名

### 删除账号

```text
account del <uid>
```

删除账号会同时踢下在线会话
`account delete` 和 `account rm` 是别名

> [!WARNING]
> 控制台不提供回收站，执行前请确认 UID 并备份数据库

## 查询静态表

`ls` 统一查询场景、角色和道具，每页 20 条，按当前控制台语言显示名称

```text
ls <scene|char|item> [关键词] [页码]
```

| 类型 | 可用写法 | 显示内容 |
| --- | --- | --- |
| 场景 | `scene`、`scenes` | 场景 ID、显示名称、内部场景名 |
| 角色 | `char`、`chars`、`character`、`characters` | 角色 ID 与名称 |
| 道具 | `item`、`items` | 道具 ID、名称与标签 |

旧的 `scenes`、`items`、`worlds`、`find` 根命令已移除，会提示未知命令
请统一写成 `ls scene`、`ls item` 等

翻页规则：

- 不写关键词和页码时从第 1 页开始
- 第二个参数是正整数时视为页码，此时不能再写关键词
- 第二个参数不是正整数时视为关键词，第三个正整数才是页码
- 页码超出范围时会提示当前总页数

```text
ls scene
ls scene 9999
ls scene 罗塔
ls item
ls item currency
ls item 武器
ls item 抽卡 2
ls char
ls char 菲
```

场景支持数字 ID、当前语言名称和内部场景名
角色只列出配置中标记为展示的角色
道具分类包括 `currency`、`weapon`、`armor`、`fashion`、`material`、`furniture`、`food`、`poster`、`pet`、`head`、`dyestuff` 和 `expbook`

> [!TIP]
> 按某种语言的名称搜索前，先切到对应语言，`ls` 会同步更换名称列和表头

## 发放道具

```text
give <uid|all> item <item_id|all> [count]
```

- `uid` 是目标玩家的数字 UID
- `all` 表示全部在线玩家
- `item_id` 是道具数字 ID，可先用 `ls item` 查找
- `item` 位置的 `all` 表示发放配置表中的全部道具
- `count` 是正整数，省略时默认为 1

```text
openfield> give 100001 item 101 500
已发放道具 101 x500 给 uid=100001 (new total=500, 在线，已推送 1400 PackNotice)
```

玩家离线但已有角色存档时，回执会显示“离线，已入库”
道具写入数据库，下次登录仍然保留

实际种类数取决于你的 OFPD 容器

旧式纯数字写法仍然兼容：

```text
give <uid|all> <item_id|all> [count]
give 100001 101 2
```

它与 `give 100001 item 101 2` 等价

> [!WARNING]
> `item all` 会写入配置表中的每一种道具，可能明显增加数据库体积并影响经济平衡，正式服请先在小号确认影响

单件发放时，如果道具关联了角色，会同步解锁对应角色
在线玩家会立即收到背包更新提示
全道具发放以落库结果为准，部分依赖实例数据的装备不会进入即时推送

## 发放角色

```text
give <uid> char <char_id> [char_id...]
```

角色发放只接受单个账号 UID，不支持 `give all char`

```text
openfield> give 100001 char 101001 101002
账号 100001 角色发放完成：新增 101001 (示例角色甲), 101002 (示例角色乙)，跳过 无（新增角色需重新登录后可见）
```

- 可以一次写多个角色 ID，重复 ID 会先去重
- 所有 ID 都通过校验后才会写入，只要有一个未知 ID，整批都不会写入
- UID 不存在时不会写入任何角色
- 已拥有的角色会跳过，等级、星级、突破和技能保持不变
- 回执会在能查到名称时附上当前语言的括号名称
- 新增角色不会即时推送，目标玩家需要重新登录才能看到

## 场景传送

所有传送目标都必须在线
`all` 表示当前全部在线玩家，单个 UID 不在线时会返回失败原因

### 只切换世界

```text
tp world <uid|all> <scene_id|世界名>
tp world 100001 9999
```

`tp w` 是简写
世界 ID 不存在时会提示用 `ls scene` 查看合法世界

### 只切换频道

```text
tp channel <uid|all> <channel_id>
tp channel 100001 2
```

`tp ch` 是简写，频道号必须是正整数，切换时保持当前世界

### 一起切换

```text
tp <uid|all> <scene_id|世界名> [channel_id]
tp 100001 9999 2
```

省略频道号时只切换世界，并保持当前频道
目标为 `all` 时逐个处理全部在线玩家

### 列出世界

```text
tp list
tp list 罗塔
tp worlds
tp scenes
```

`tp list` 与 `ls scene` 使用同一份世界数据，翻页查看全部世界时优先用 `ls scene`

> [!TIP]
> 短关键词可能命中多个世界，需要精确控制时先查数字 ID

## 重置照片墙限额

```text
photo reset <uid|all>
photoreset <uid|all>
```

`photoreset 100001` 与 `photo reset 100001` 等价
`uid` 必须是正整数，`all` 会重置全服玩家当天的上传配额

## 在线与状态

### 在线玩家

```text
online
list
```

输出包含 UID、昵称、世界 ID、频道号和连接地址
没有在线玩家时会明确提示

### 运行状态

```text
tps
status
```

```text
场景同步 TPS : 20.0 / 20  (avg=0.123ms max=0.456ms)
包速率 : total=12.5 pkt/s  1203_in=8.0/s  1206_out=8.0/s
运行状态 : online=1  channels=1  goroutines=32  heap=18.50MB  uptime=1h2m3s
```

三行依次表示场景同步 TPS 与 tick 耗时、总包与 1203/1206 包速率、在线人数与进程状态

### 全量报文日志

```text
debug
debug on
debug off
```

不带参数时切换状态
`on`、`true`、`1`、`enable` 开启，`off`、`false`、`0`、`disable` 关闭
开启后会输出心跳、移动同步、场景广播和日志服的完整收发报文
该开关只影响当前进程，不写回配置
启动时默认开启请使用 `-debug` 或配置 `log.debug`

## 控制台语言

```text
language
language zh-Hans
language zh-Hant
language ja-JP
language en-US
lang zh-Hans
```

不带参数时查看当前语言
切换成功会写回本次启动 `-config` 指向的配置文件：

```text
语言已切换为 zh-Hans，并已写回配置文件
```

支持 `zh-Hans`、`zh-Hant`、`ja-JP` 和 `en-US`
配置值留空或无法识别时回落到 `en-US`，运行时切换优先于 `console.language`
切换同时作用于当前会话的控制台输出与后续关服提示，无需重启

写回失败时保留本次会话的新语言并给出警告：

```text
语言已切换为 zh-Hans，但写回配置文件失败: <原因>；当前会话继续使用新语言
```

常见原因是文件只读、目录无写权限或 YAML 损坏
处理方式见[常见问题与排错](faq-troubleshooting_zh-Hans.md)

## 权限管理

权限树有四个根节点 `admin`、`help`、`ping` 与 `perm.check`，共注册 22 个节点
`admin` 下挂 `admin.perm`、`admin.chat` 与各功能节点，完整树形见下方示例
动态节点 `admin.perm.check.<uid>` 不在注册列表中，按目标 UID 隐式存在，可单独授予查询某位玩家的权限

### 授予与撤销管理员

```text
op <uid>
op 100001
deop <uid>
```

重复授予同一账号不会产生额外写入，撤销 `admin` 不影响单独授予的子节点
`op` 与 `deop` 都对应节点 `admin.op`

### 查看权限树、权限组与有效权限

```text
perm
perm help
help perm
perm ls
perm check
perm check 100001
perm group list
```

`perm` 不带参数时输出多行权限帮助，与 `perm help`、`help perm` 完全相同，本地控制台显示全部条目
聊天控制台的 `perm`、`perm help` 与 `help perm` 按调用者权限过滤，默认组只显示 `perm check` 与 `perm help`，节点与组条目只对持有对应节点的调用者显示
`perm ls` 只输出权限树，不带权限组概览，在聊天控制台需要 `admin.perm`，无此节点时拒绝执行
`perm group list` 输出权限组概览；`perm check` 查看调用者自身的有效权限，`perm check <uid>` 查询他人时需要 `admin.perm.check.all` 或动态节点 `admin.perm.check.<uid>`
本地服务端控制台为最高权限，查询他人时不受上述两个节点限制；标记 `[直接授予]`、`[组授予（default）]`、`[沿父节点继承]` 与 `[仅路径]` 分别表示直接授予、所属组授予、沿父节点继承与仅祖先路径

`perm`、`perm help` 与 `help perm` 输出的多行帮助（本地控制台）:
```text
用法: perm <子命令>
  perm ls                                  以树形展示完整权限树
  perm check [uid]                        查看自己或有权查询的玩家的有效权限
  perm node add <uid> <node> [duration]   授予节点，duration 支持 d/h/m/s 组合，省略为永久
  perm node del|remove <uid> <node>       撤销玩家节点
  perm group add <uid> <group> [duration] 把玩家加入权限组，duration 省略为永久
  perm group del|remove <uid> <group>            把玩家移出权限组
  perm group list|show|create|delete|node 查看与管理权限组定义
  perm help                                显示本帮助
```

```text
权限树（22 个节点）:
admin  授权管理员（管理全部节点，包含权限授予与撤销）
├── admin.perm  权限管理（节点与权限组的增删及全量查询）
│   ├── admin.perm.node.add  授予节点（向玩家授予节点，可指定到期时长）
│   ├── admin.perm.node.del  撤销节点（撤销玩家已授予的节点）
│   ├── admin.perm.group.add  加入权限组（把玩家加入权限组，可指定到期时长）
│   ├── admin.perm.group.del  移出权限组（把玩家移出权限组）
│   └── admin.perm.check.all  查询任意权限（查询任意玩家的有效权限）
├── admin.chat  聊天管理（聊天控制台的管理节点）
│   ├── admin.chat.mute  聊天禁言（在聊天控制台禁言玩家）
│   └── admin.chat.unmute  解除禁言（在聊天控制台解除禁言）
├── admin.give  发放道具与角色（发放道具或角色）
├── admin.tp  传送玩家（传送玩家到指定世界或频道）
├── admin.account  管理账号（管理账号与密码）
├── admin.photo  重置照片限额（重置照片墙每日上传限额）
├── admin.debug  报文调试开关（开关全量报文调试日志）
├── admin.op  管理员授予与撤销（授予或撤销管理员）
├── admin.online  查询在线玩家（查询在线玩家）
├── admin.ls  查询静态表（分页查询静态表）
└── admin.tps  查询运行状态（查询运行状态与包速率）
help  帮助（查看可用命令与用法）
ping  连通检测（检测控制台是否在线）
perm.check  查询自身权限（查询自己的有效权限与所属组）
```

`perm group list` 输出的权限组概览:
```text
权限组（1）:
default  默认权限组（全员自动生效）（3 个节点）
    ├── help  帮助（查看可用命令与用法）
    ├── ping  连通检测（检测控制台是否在线）
    └── perm.check  查询自身权限（查询自己的有效权限与所属组）
```

`perm check` 在有效权限树之前先输出直接授予与权限组两段，每条标注永久或剩余时长:
```text
uid=100002 的有效权限（3 个节点）:
直接授予（0）:
权限组（1）:
  default  永久
help  帮助（查看可用命令与用法）[组授予（default）]
ping  连通检测（检测控制台是否在线）[组授予（default）]
perm.check  查询自身权限（查询自己的有效权限与所属组）[组授予（default）]
```

### 授予节点与权限组

```text
perm node add <uid> <node> [duration]
perm node del|remove <uid> <node>
perm group add <uid> <group> [duration]
perm group del|remove <uid> <group>
perm group list|show|create|delete|node add|del
```

历史节点标识 `chat` 归一为 `admin.chat`（聊天管理，含禁言与解禁），`chat.mute` 归一为 `admin.chat.mute`；需要更多聊天命令时请显式授予对应的 `admin.*` 节点，节点写为新标识如 `admin.chat.mute`
`[duration]` 支持 d、h、m、s 组合（如 `1d1h1m1s`），不支持月与年，省略或写 `forever` 时无到期时间
到期时间会写入存档并在到期后自动失效，无需手动撤销；`perm check` 两段的剩余时长按读取时刻计算，只输出非零的 d/h/m/s 单位，已过期条目不显示

```text
直接授予（1）:
  admin.give  剩余 1h 30m
权限组（2）:
  default  永久
  moderators  剩余 2h
```

`perm ` 的 Tab 补全给出 `ls`、`check`、`node`、`group` 与 `help`，`perm node ` 给出 `add`、`del`、`remove`，`perm node add <uid> ` 给出节点标识，`perm group add|del|remove|show|create|delete` 后给出权限组标识，`perm group node add|del` 后先给出权限组标识再给出节点标识
判定时沿父链查找授予，授予父节点即覆盖其全部子节点，存档中只保存实际授予的父节点，不展开子节点
例如授予 `admin` 覆盖全部 `admin.*`，授予 `admin.perm` 覆盖节点与组的增删及全量查询

### 内置默认组

内置组 `default` 对所有玩家自动生效，包含 `help`、`ping` 与 `perm.check`
因此未额外授权的玩家也能在游戏内聊天控制台执行 `help`、`ping`、`perm check`，以及只显示 `perm check` 与 `perm help` 的 `perm` 帮助
`default` 不能删除，也无需手动加入或移出成员

### 禁言与解除

```text
mute 100001
mute 100001 10m
mute 100001 2d12h30m
mute 100001 forever
unmute 100001
```

`mute` 省略时长时默认 1h
时长支持 s、m、h、d 任意顺序组合，`forever` 表示无到期时间
禁言期间发送聊天会返回失败状态，且不会写入历史或广播
被禁言的账号重新登录后仍然生效，到期自动恢复
`unmute` 解除后可立即恢复聊天

## 游戏内聊天控制台

好友列表会出现名为「控制台」的内置好友，列表与名片固定显示为在线，内置默认组保证所有玩家都能使用公开命令

向该好友发送私聊即为执行控制台命令，输出会以该好友的私聊分段回复

```text
help
ping
perm check
online
give 100001 101
```

| 命令 | 需要节点 |
| --- | --- |
| `help` | `help` |
| `ping` | `ping` |
| `perm check`（自己） | `perm.check` |
| `perm check <uid>`（他人） | `admin.perm.check.all` 或动态节点 `admin.perm.check.<uid>` |
| `perm`、`perm help`、`help perm` | 按条目对应节点过滤，默认组仅见 `perm check` 与 `perm help` |
| `perm ls` | `admin.perm` |
| `online` | `admin.online` |
| `ls` | `admin.ls` |
| `tps` | `admin.tps` |
| `mute` | `admin.chat.mute` |
| `unmute` | `admin.chat.unmute` |
| `give` | `admin.give` |
| `tp` | `admin.tp` |
| `account` | `admin.account` |
| `photo` | `admin.photo` |
| `debug` | `admin.debug` |
| `op`、`deop` | `admin.op` |

`quit`、`exit`、`stop`、`language` 与 `lang` 在游戏内不可用
聊天控制台的 `help` 与 `help <命令>` 只显示调用者有权执行的命令，本地服务端控制台的 `help` 则显示完整未过滤的列表；`perm`、`perm help` 与 `help perm` 在聊天侧同样按调用者权限过滤
输入 `ping` 会返回 `pong（控制台在线）`，可用于确认控制台是否在线
该好友不能删除或拉黑，相关请求返回失败并附说明；单次输出最多回复 8 段、每段 200 字符，超出部分截断

## 关闭服务端

```text
quit
exit
stop
```

三者都会请求优雅关闭，释放监听端口和数据库连接
建议通过命令关闭，避免正在写入的数据来不及落盘

## 相关文档

- [快速上手](getting-started_zh-Hans.md)
- [配置全指南](configuration_zh-Hans.md)
- [客户端接入与联机](client-connection_zh-Hans.md)
- [常见问题与排错](faq-troubleshooting_zh-Hans.md)
