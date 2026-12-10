# 权限系统

> 覆盖源码：`internal/permission/permission.go`、`internal/permission/groups.go`、`internal/console/console_permission.go`、`internal/console/console_permission_groups.go`、`internal/console/console_permission_tree.go`、`internal/console/console_chat.go`、`internal/console/console.go`、`internal/console/i18n.go`、`internal/game/mute.go`、`internal/config/config.go`、`cmd/openfield/main.go`
> 核对基线：`99683af`（当前工作树）
> 最后核对：2026-12-11

本包为服务端控制台与游戏内聊天控制台提供树节点权限判定，判定只依赖 uid 与节点标识，并合并直接授予与权限组授予

## 1. 模块定位与职责边界

`internal/permission` 定义统一 `admin.*` 权限树与根节点、节点注册、限时授予撤销、权限组与成员管理，授予与组关系复用统一存储的键值存档

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 节点标识常量与内置树 | `permission.go:24-120`、`permission.go:137-160` | `admin.*` 子树与根节点 `help`、`ping`、`perm.check`，`Builtin` 标记随包节点 |
| 管理器与节点注册 | `permission.go:165-223` | `Manager`、`New`、`Register`、`Nodes` |
| 判定、授予与撤销 | `permission.go:234-387` | `Has`、`Grant`、`GrantUntil`、`Revoke`、`ListGrants`、`GrantExpiries` |
| 存档读取与写入 | `permission.go:392-526` | `graph`、`load`、`loadFrom`、到期表读取（`loadExpiries`）与 `saveLocked` |
| 权限组与成员 | `groups.go:22-390` | 组定义、组节点、成员限时加入移出、`PlayerGroups`、`PlayerGroupExpiries` 与 `effectiveGrants` |
| 服务端控制台命令 | `console_permission.go:62-538`、`console_permission_groups.go:19-170` | `op`、`deop`、`perm` 全家族命令与经 i18n 查表渲染的帮助 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不处理游戏内聊天协议 | 本包没有 MsgID 与 netx 会话引用，聊天控制台在 `internal/game` 与 `internal/console` 中实现 |
| 不校验服务端控制台调用者 | 本地控制台视为最高权限，避免无人可授予管理员 |
| 不新增数据库表 | 授予、到期与组关系写入 `player_kv` 的 `permission` 命名空间 |
| 不做登录与账号认证 | uid 由调用方传入，本包只读写节点授予与组关系 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/store` | 只依赖 `ArchiveKVStore` 的 `GetArchiveKV` / `SetArchiveKV` | `permission.go:405-526`、`groups.go:450-608` |
| `internal/console` | 经 `PermissionService` 调用授予、撤销、查询、组管理与节点定义 | `console_permission.go:24-42` |
| `internal/config` | 启动预置 UID 来自 `Permission.BootstrapAdminUIDs` | `cmd/openfield/main.go:121-125` |
| `internal/game` | 禁言时长解析器被权限命令复用，见第 3.2 节时长说明 | `mute.go:68-152` |

## 2. 核心数据结构与持久化

### 2.1 `Node`（`permission.go:125-130`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `ID` | `string` | 稳定标识，判定与存档都用它 |
| `Name` | `string` | 英文标识名，面向用户的本地化显示名由控制台按节点标识查 i18n 表渲染 |
| `Parent` | `string` | 父节点标识，根节点的父节点为空串 |
| `Builtin` | `bool` | 标记随包内置节点，`Register` 添加的扩展节点默认由调用方给出 |

内置节点按父节点在前的顺序定义于 `permission.go:137-160`，共注册 22 个节点（`admin` 子树 19 个含 `admin` 本身，另加 `help`、`ping`、`perm.check` 三个根节点），`admin.perm.check.<uid>` 是按目标 uid 动态生成的命名空间，不在注册表内

```text
admin
├── admin.perm
│   ├── admin.perm.node.add
│   ├── admin.perm.node.del
│   ├── admin.perm.group.add
│   ├── admin.perm.group.del
│   ├── admin.perm.check.all
│   └── admin.perm.check.<uid>（动态）
├── admin.chat
│   ├── admin.chat.mute
│   └── admin.chat.unmute
├── admin.give
├── admin.tp
├── admin.account
├── admin.photo
├── admin.debug
├── admin.op
├── admin.online
├── admin.ls
└── admin.tps
help
ping
perm.check
```

`admin.perm.check` 本身不单独注册，它是 `admin.perm.check.all` 与动态节点的点分中间层（`permission.go:144`）

`Has` 按点分层级从目标节点向上逐级查找祖先，因此授予任一祖先即覆盖其全部 `P.*` 后代，例如 `admin.perm.check.<uid>` 依次命中 `admin.perm.check.<uid>`、`admin.perm.check`、`admin.perm` 与 `admin`（`permission.go:234-249`、`permission.go:547-561`）

授予时只写入被授予的那个父节点标识，不展开写入其子节点，子节点覆盖完全靠判定时的祖先链（`permission.go:265-290`）

历史别名 `chat` 归一为 `admin.chat`（聊天管理，覆盖禁言与解禁），`chat.mute` 归一为 `admin.chat.mute`，在读取与写入时统一折算到 `admin.*` 命名；需要更多聊天命令时须显式授予对应的 `admin.*` 节点，旧 `chat` 授予不再覆盖全部 `admin.*`（`permission.go:528-545`、`permission.go:459`、`permission.go:269`）

内置节点的 `Name` 只保留英文，控制台把节点标识映射到 `perm_node_*` 显示名与 `perm_desc_*` 说明，没有表项时分别回落到 `Name` 与 `perm_desc_missing`（`console_permission.go:434-443`、`console_permission.go:448-457`）

### 2.2 `Manager`（`permission.go:165-170`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `kv` | `store.ArchiveKVStore` | 统一存储接口，由 `New` 注入 |
| `mu` | `sync.RWMutex` | 保护节点表、注册顺序与同进程内授予、撤销、组变更的读改写 |
| `nodes` | `map[string]Node` | 节点标识到节点定义的映射 |
| `order` | `[]string` | 注册顺序，供 `Nodes` 与 `ListGrants` 稳定输出 |

### 2.3 授予记录的持久化

| 项 | 取值 | 依据 |
| --- | --- | --- |
| 命名空间 | `permission` | `permission.go:117` |
| 直接授予 key | `grants_json` | `permission.go:118` |
| 授予到期 key | `grants_expiry_json`，值为节点到 Unix 到期秒的映射 | `permission.go:119`、`permission.go:361-387`、`permission.go:474-494` |
| playerID | 调用方传入的 uid，零值不参与授予与判定 | `permission.go:266-268`、`permission.go:236-238` |
| value | 已排序节点标识数组的 JSON，例如 `["admin","admin.chat.mute"]` | `permission.go:499-511` |
| 读取 | `GetArchiveKV`，`ErrNotFound` 与空串都表示没有授予 | `permission.go:405-469` |
| 写入 | `SetArchiveKV`，撤销到空集合时写入 `[]` | `permission.go:496-526` |

### 2.4 限时授予

| 事实 | 依据 |
| --- | --- |
| `GrantUntil(ctx, uid, node, untilUnix)` 写入到期时间，`untilUnix` 为 0 表示无到期限制 | `permission.go:258-290` |
| `Grant` 等价于 `untilUnix` 为 0 的 `GrantUntil` | `permission.go:251-256` |
| 读取时先归一标识再按到期过滤，到期小于等于当前秒视为失效 | `permission.go:440-469` |
| 写回时只保留仍被授予且未过期的到期条目，过期残留条目一并丢弃 | `permission.go:496-526` |
| 重复授予同一节点会覆盖其到期时间，改为永久时删除到期条目 | `permission.go:283-288` |

示例值中的节点标识来自内置树，不写入真实玩家数据

### 2.5 权限组（`groups.go:58-63`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `ID` | `string` | 组标识，1 到 64 位小写字母、数字、点、下划线与连字符（`groups.go:80-96`） |
| `Name` | `string` | 展示名，为空时回落到组标识 |
| `Nodes` | `[]string` | 组内节点标识列表，写入时归一去重排序（`groups.go:613-626`） |
| `Builtin` | `bool` | 内置组标记，内置组不能删除 |

| 项 | 取值 | 依据 |
| --- | --- | --- |
| 组定义命名空间与 key | `permission` / `groups_json` | `groups.go:27`、`groups.go:450-462` |
| 组定义 playerID | `0`（保留值，该行不属于任何账号，`player_kv` 无外键约束） | `groups.go:29-32`、`groups.go:451` |
| 成员命名空间与 key | 同为 `permission` / `groups_json`，写在玩家自己的行上 | `groups.go:525`、`groups.go:591` |
| 成员到期 key | `groups_expiry_json`，值为组标识到 Unix 到期秒的映射 | `groups.go:28`、`groups.go:557-576` |
| 内置 `default` 组节点 | `help`、`ping`、`perm.check` | `groups.go:68-75` |

内置 `default` 组对全体玩家隐式生效：`PlayerGroups` 把它固定排在最前且不写入玩家存档，其余显式组按标识升序排列，已删除组的残留成员记录被忽略（`groups.go:299-328`）

加入 `default` 组不产生额外写入，移除 `default` 成员返回 `ErrDefaultMembership`（`groups.go:236-237`、`groups.go:259-268`、`groups.go:49-52`）

删除内置组返回 `ErrBuiltinGroup`，自定义组删除后其成员节点不再因该组生效（`groups.go:139-167`、`groups.go:45-48`）

`effectiveGrants` 把直接授予与所属组节点合并为一个集合供 `Has` 沿祖先链判定，并无条件并入 `default` 组（`groups.go:361-390`）

成员到期与授予到期同样处理：读取时过滤已过期成员，下一次写回时丢弃过期残留（`groups.go:524-552`、`groups.go:581-608`）；`PlayerGroupExpiries` 返回当前有效成员的到期表，不含隐式 `default` 组，该组在 `perm check` 中按永久显示（`groups.go:335-356`）

## 3. 协议与入口清单

### 3.1 对外接口

| 接口 | 签名 | 行为 | 源码 |
| --- | --- | --- | --- |
| `New` | `(kv store.ArchiveKVStore) *Manager` | 构造管理器并注册内置节点 | `permission.go:175-185` |
| `Register` | `(node Node) error` | 追加扩展节点，父节点须已注册且标识不重复 | `permission.go:192-211` |
| `Nodes` | `() []Node` | 按注册顺序返回节点定义副本 | `permission.go:216-223` |
| `Has` | `(ctx context.Context, uid uint32, nodeID string) (bool, error)` | 合并直接与组授予后沿点分祖先查找，命中任一返回 true | `permission.go:234-249` |
| `Grant` / `GrantUntil` | `(ctx, uid, nodeID[, untilUnix]) error` | 授予节点，可带到期时间，只存被授予标识 | `permission.go:254-290` |
| `Revoke` | `(ctx context.Context, uid uint32, nodeID string) error` | 撤销直接授予并删除其到期条目，其他节点保留 | `permission.go:297-322` |
| `ListGrants` | `(ctx context.Context, uid uint32) ([]Node, error)` | 按注册顺序列出当前有效的直接授予，动态节点升序追加其后 | `permission.go:331-359` |
| `GrantExpiries` | `(ctx context.Context, uid uint32) (map[string]int64, error)` | 返回当前有效直接授予的到期表，永久授予为 0，已过期或已撤销条目不出现 | `permission.go:366-387` |
| `Groups` / `CreateGroup` / `DeleteGroup` | 组定义查询、创建与删除 | 默认组固定在前，内置组不可删 | `groups.go:101-171` |
| `GrantGroupNode` / `RevokeGroupNode` | 组节点增删 | 节点须可授予，缺失节点撤销视为成功 | `groups.go:172-208` |
| `AddGroupMemberUntil` / `RemoveGroupMember` | `(ctx, uid, groupID[, untilUnix]) error` | 成员限时加入与移出，默认组成员不可移出 | `groups.go:218-298` |
| `PlayerGroups` | `(ctx context.Context, uid uint32) ([]string, error)` | 默认组在前，其余显式组升序，忽略已删组 | `groups.go:299-328` |
| `PlayerGroupExpiries` | `(ctx context.Context, uid uint32) (map[string]int64, error)` | 返回当前有效显式成员的到期表，永久成员为 0，不含隐式 `default` 组 | `groups.go:335-356` |

### 3.2 控制台命令入口

| 命令 | 别名 | 参数形式 | 分派目标 | 依据 |
| --- | --- | --- | --- | --- |
| `op` | 无 | `op <uid>` | `cmdOp` → `Grant` 授予 `admin` | `console.go:204-205`、`console_permission.go:65-77` |
| `deop` | 无 | `deop <uid>` | `cmdDeop` → `Revoke` 撤销 `admin` | `console.go:206-207`、`console_permission.go:82-94` |
| `perm` | `perms`、`permissions` | `perm`、`perm help`（`help perm` 相同） | 多行权限帮助按调用者权限过滤（`chatPermHelp`），本地控制台显示全部条目 | `console.go:208-209`、`console_permission.go:99-120`、`console_permission.go:507-538` |
| `perm ls` | 无 | `perm ls` | 只输出完整权限树，不含权限组概览；聊天侧需要 `admin.perm`，无此节点时拒绝 | `console_permission.go:99-120`、`console_permission.go:127-156` |
| `perm check` | 无 | `perm check [uid]` | 先输出直接授予与权限组两段（含永久或剩余时长）再渲染目标玩家有效权限树，他人查询按三级节点校验 | `console_permission.go:161-209`、`console_permission_tree.go:164-174` |
| `perm node add` | 无 | `perm node add <uid> <node> [duration]` | `GrantUntil` 授予节点，可带到期时长 | `console_permission.go:214-260` |
| `perm node del\|remove` | 无 | `perm node del\|remove <uid> <node>` | `Revoke` 撤销一个直接授予节点，不接受到期时长 | `console_permission.go:214-260` |
| `perm group add` | 无 | `perm group add <uid> <group> [duration]` | `AddGroupMemberUntil` 加入权限组，可带到期时长 | `console_permission.go:340-387` |
| `perm group del\|remove` | 无 | `perm group del\|remove <uid> <group>` | `RemoveGroupMember` 移出权限组，不接受到期时长 | `console_permission.go:340-387` |
| `perm group list\|show\|create\|delete` | 无 | 组管理子命令 | 组概览、组详情、创建与删除自定义组 | `console_permission.go:267-303`、`console_permission_groups.go:19-77` |
| `perm group node add\|del` | 无 | `perm group node add\|del <group> <node>` | 组节点增删，不接受到期时长 | `console_permission.go:308-335` |
| `mute` / `unmute` | 无 | `mute <uid> [time]`、`unmute <uid>` | 归档禁言接口，聊天侧带操作者校验 | `console.go:210-213` |

聊天侧 `perm check <uid>` 查询他人需要 `admin.perm.check.all` 或动态 `admin.perm.check.<uid>`，持有 `admin.perm` 或 `admin` 时同样通过祖先继承（`console_permission.go:176-186`）
聊天侧 `perm`、`perm help` 与 `help perm` 共用 `chatPermHelp` 按调用者权限过滤，默认组只显示 `perm check` 与 `perm help`；`perm ls` 需要 `admin.perm`（`console_permission.go:127-156`、`console_permission.go:507-538`）

时长参数只接受 `d/h/m/s` 组合（不接受月与年），省略表示无到期限制，`forever` 同样表示无到期限制，解析复用禁言解析器 `game.ParseMuteDuration`（`console_permission.go:410-429`、`mute.go:73-122`、`mute.go:139-152`）

服务端控制台没有玩家身份，查询自身权限由游戏内聊天控制台传入自己的 uid

### 3.3 协议入口

本包无 MsgID 处理入口，判定接口由游戏内聊天控制台消费，本包不引入协议与会话依赖

## 4. 配置表依赖

**无静态游戏表依赖**

| 事实 | 依据 |
| --- | --- |
| 节点定义来自源码内置列表、常量与 `Register` 调用，不读取配置表 | `permission.go:137-160`、`permission.go:192-211` |
| 启动预置管理员来自 YAML，缺省为空列表 | `internal/config/config.go:44-49`、`cmd/openfield/main.go:121-125` |
| 授予、到期与组关系落盘后由存储配置决定后端，本包不区分 SQLite 与 MySQL | `permission.go:405-526`、`groups.go:450-608` |

配置缺省时不会放行：空预置列表不产生授予，`Has` 遇到缺失记录返回 false，未配置存储时返回错误

## 5. 关键调用链与状态机

### 5.1 判定链路

```mermaid
graph TD
    check[Has uid nodeID] --> valid{uid 与节点合法}
    valid -->|否| deny[返回 false]
    valid -->|是| load[effectiveGrants 读取 grants_json]
    load -->|记录缺失或空串| empty[空直接授予集合]
    load -->|JSON 合法| set[合并直接与组节点]
    load -->|读取或解析失败| err[返回 false 与错误]
    empty --> group[并入 default 组节点]
    set --> group
    group --> walk[沿点分祖先逐级向上查找]
    walk -->|命中| allow[返回 true]
    walk -->|到根未命中| deny
```

| 步骤 | 动作 | 源码 |
| --- | --- | --- |
| 1 | 归一标识后校验 uid 非零且标识非空，否则返回 false | `permission.go:235-238` |
| 2 | `effectiveGrants` 合并直接授予、显式组成员节点与隐式 `default` 组 | `groups.go:361-390` |
| 3 | 对目标生成点分祖先序列，含自身到最短根段 | `permission.go:547-561` |
| 4 | 任意祖先命中合并集合则返回 true，走到根未命中返回 false | `permission.go:243-248` |

### 5.2 授予、撤销与组变更链路

| 操作 | 动作 | 源码 |
| --- | --- | --- |
| `GrantUntil` | 取写锁 → 校验可授予 → 读取授予与到期 → 只写入目标标识 → 写回 | `permission.go:265-290` |
| `Revoke` | 取写锁 → 校验节点 → 删除目标与到期条目 → 写回，未授予时不额外写入 | `permission.go:297-322` |
| 组节点增删 | 校验节点可授予 → 更新组节点列表 → 归一去重排序写回 | `groups.go:172-208`、`groups.go:417-445` |
| 成员加入移出 | 校验组存在 → 写成员与到期表，默认组加入不写、移出报错 | `groups.go:218-298` |
| 控制台 `op` | 解析 uid → `Grant(admin)` → 输出本地化回执 | `console_permission.go:65-77` |
| 启动预置 | 遍历配置 UID → `Grant(admin)` → 失败只记录日志 | `cmd/openfield/main.go:121-125` |

授予 `admin` 的玩家沿祖先链覆盖全部 `admin.*`，但不覆盖根节点 `help`、`ping` 与 `perm.check`，这三者由 `default` 组提供

### 5.3 存档状态

| 状态 | 值 | `Has` 结果 |
| --- | --- | --- |
| 无记录 | `store.ErrNotFound` | 直接授予为空集，仅 `default` 组节点可命中 |
| 空数组 | `[]` | 同上 |
| 有节点 | `["admin"]` | 该节点全部 `admin.*` 后代为 true |
| 已过期 | 到期小于等于当前秒 | 该条目按不存在处理，`default` 组不受到期影响 |
| 内容损坏 | 非 JSON 字符串 | false 并携带解析错误 |

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 对象 | 事实 | 依据 |
| --- | --- | --- |
| 节点注册 | `Register` 与授予撤销、组变更共用写锁，判定与列表读取用读锁复制节点表 | `permission.go:192-223`、`groups.go:392-412` |
| 存档读改写 | 授予、撤销与成员变更在写锁内完成读取与写回，同一进程内串行 | `permission.go:265-322`、`groups.go:218-298` |
| 跨进程写入 | 两个进程各自持有管理器时没有共享锁，本包不协调跨进程并发 | `permission.go:165-170` |

### 6.2 锁顺序

写锁内调用 `loadLocked`、`loadExpiriesLocked` 与 `saveLocked`，读锁只用于复制节点表与 kv 接口，不存在读锁内再取写锁的路径

### 6.3 不变量

| 不变量 | 实现方式 | 源码 |
| --- | --- | --- |
| 未授权 uid 判定为 false | 缺少记录、未知节点、uid 为零与损坏内容都不返回 true | `permission.go:234-249`、`permission.go:405-469` |
| 父节点必须先于子节点注册 | `Register` 检查父节点已存在 | `permission.go:202-206` |
| 存档只保留已排序的标识与仍有效到期条目 | `saveLocked` 排序并过滤过期残留后写回 | `permission.go:496-526` |
| 默认组成员不可移除、内置组不可删除 | 分别以 `ErrDefaultMembership`、`ErrBuiltinGroup` 拒绝 | `groups.go:266-267`、`groups.go:159-161` |
| 服务端控制台不校验调用者 | 本地命令直接调用授予、撤销与组管理接口 | `console_permission.go:65-94` |

## 7. 关联测试与验收命令

测试文件：`internal/permission/permission_test.go`、`internal/permission/groups_test.go`、`internal/console/console_permission_test.go`、`internal/console/console_permission_tree_test.go` 与 `internal/console/console_chat_test.go`，使用临时 SQLite 数据库与 `example` 占位标识

### 7.1 测试函数

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestBuiltinPermissionTree` | 内置注册表含 22 个节点（`admin` 子树 19 个含 `admin` 本身，另加 `help`、`ping`、`perm.check`），按父节点在前顺序注册，动态命名空间不注册 | `go test ./internal/permission/ -run TestBuiltinPermissionTree -count=1` |
| `TestPermissionDottedInheritance` | 点分祖先继承：授予父层覆盖全部 `P.*` 后代，子授予不反推父层 | `go test ./internal/permission/ -run TestPermissionDottedInheritance -count=1` |
| `TestPermissionLegacyAliases` | 历史别名 `chat` 归一为 `admin.chat`、`chat.mute` 归一为 `admin.chat.mute`，旧 `chat` 授予不再覆盖全部 `admin.*` | `go test ./internal/permission/ -run TestPermissionLegacyAliases -count=1` |
| `TestPermissionLegacyArchiveCompatibility` | 旧存档只有 `grants_json` 时旧标识归一、缺失到期按永久、缺失组记录由默认组补足 | `go test ./internal/permission/ -run TestPermissionLegacyArchiveCompatibility -count=1` |
| `TestPermissionEmptyArchiveDefaultGroup` | 无任何权限记录的旧账号仍通过默认组获得 `help`、`ping` 与 `perm.check` | `go test ./internal/permission/ -run TestPermissionEmptyArchiveDefaultGroup -count=1` |
| `TestPermissionTimedGrantExpiry` | `GrantUntil` 在到期前后生效切换，过期条目读取过滤并在写回时丢弃，并校验 `GrantExpiries` 返回到期秒、过期后为空、永久授予为 0 | `go test ./internal/permission/ -run TestPermissionTimedGrantExpiry -count=1` |
| `TestPermissionUnauthorizedFailSafe` | 未授权、uid 为零、未知节点、损坏内容与无存储接口都返回 false | `go test ./internal/permission/ -run TestPermissionUnauthorizedFailSafe -count=1` |
| `TestPermissionGrantRevokeRoundtrip` | 授予撤销往返、重复操作与空集合写回 `[]` | `go test ./internal/permission/ -run TestPermissionGrantRevokeRoundtrip -count=1` |
| `TestPermissionPersistenceReload` | 关闭并重新打开数据库后授予仍然生效 | `go test ./internal/permission/ -run TestPermissionPersistenceReload -count=1` |
| `TestGroupsDefaultAppliesToEveryone` | `default` 组隐式覆盖全体玩家，`PlayerGroups` 把它排在最前 | `go test ./internal/permission/ -run TestGroupsDefaultAppliesToEveryone -count=1` |
| `TestGroupManagementRoundtrip` | 组创建、组节点增删与成员加入移出往返 | `go test ./internal/permission/ -run TestGroupManagementRoundtrip -count=1` |
| `TestDefaultGroupNodeExtension` | 向 `default` 组追加节点后全体玩家据此生效 | `go test ./internal/permission/ -run TestDefaultGroupNodeExtension -count=1` |
| `TestGroupMembershipExpiry` | 限时成员在到期前后生效切换，并校验 `PlayerGroupExpiries` 返回到期秒与过期后为空 | `go test ./internal/permission/ -run TestGroupMembershipExpiry -count=1` |
| `TestGroupProtectionAndValidation` | 内置组不可删、默认组成员不可移出、非法组标识被拒绝 | `go test ./internal/permission/ -run TestGroupProtectionAndValidation -count=1` |
| `TestGroupsPersistenceReload` | 重开数据库后组定义与成员关系仍生效 | `go test ./internal/permission/ -run TestGroupsPersistenceReload -count=1` |
| `TestPermissionTreeRendering` | `perm ls` 只输出树枝缩进层级与稳定的子节点顺序，不含权限组概览 | `go test ./internal/console/ -run TestPermissionTreeRendering -count=1` |
| `TestPermissionTreeLocalized` | 权限树在四语下只输出对应语言的名称与说明 | `go test ./internal/console/ -run TestPermissionTreeLocalized -count=1` |
| `TestPermissionEffectiveTreeMarkers` | `perm check` 标注直接、组、继承与仅路径四种来源并裁剪无关分支 | `go test ./internal/console/ -run TestPermissionEffectiveTreeMarkers -count=1` |
| `TestPermissionDynamicCheckNodeDisplay` | 动态检查节点挂到最近注册祖先之下并正确渲染 | `go test ./internal/console/ -run TestPermissionDynamicCheckNodeDisplay -count=1` |
| `TestPermissionGroupOverviewLocalized` | `perm group list` 的权限组概览在四语下只输出对应语言 | `go test ./internal/console/ -run TestPermissionGroupOverviewLocalized -count=1` |
| `TestConsolePermissionCommands` | 控制台 `op` / `deop` / `perm` 的参数校验与往返 | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionNodeCommands` | `perm node add/del` 含时长参数、重复单位与非法时长校验，覆盖 `remove` 别名、`1h1d1m1s` 乱序组合、拒绝 `1y`/`1mo` 与 `perm check` 到期显示 | `go test ./internal/console/ -run TestConsolePermissionNodeCommands -count=1` |
| `TestConsolePermissionGroupCommands` | `perm group` 成员增删与组定义、组节点命令 | `go test ./internal/console/ -run TestConsolePermissionGroupCommands -count=1` |
| `TestConsolePermissionTreeAndHelp` | `perm ls` 只输出权限树，`perm`/`perm help`/`help perm` 三形式帮助一致且不含旧节点增删条目，本地化帮助不变 | `go test ./internal/console/ -run TestConsolePermissionTreeAndHelp -count=1` |
| `TestConsolePermissionLocalized` | 切换语言后权限命令只输出对应语言，节点名不中英并排 | `go test ./internal/console/ -run TestConsolePermissionLocalized -count=1` |
| `TestConsolePermissionDisabled` | 未注入管理器时返回未启用提示 | `go test ./internal/console/ -run TestConsolePermissionDisabled -count=1` |
| `TestConsolePermissionCompletion` | Tab 补全给出 `perm` 子命令、节点标识与权限组标识位置候选 | `go test ./internal/console/ -run TestConsolePermissionCompletion -count=1` |
| `TestChatCommandNodeMapping` | 聊天命令到新节点映射，含 `ping`、`perm` 特殊分派与运维命令阻断 | `go test ./internal/console/ -run TestChatCommandNodeMapping -count=1` |
| `TestExecuteAsDefaultGroupCommands` | `help`、`ping`、自身 `perm check` 与过滤后的 `perm` 帮助无额外授予可用，`perm ls` 被拒绝 | `go test ./internal/console/ -run TestExecuteAsDefaultGroupCommands -count=1` |
| `TestExecuteAsPermissionGating` | 聊天侧各命令按节点放行或拒绝 | `go test ./internal/console/ -run TestExecuteAsPermissionGating -count=1` |
| `TestPermCheckAuthorization` | 查询他人权限需要 `check.all` 或动态节点，自查走默认组 | `go test ./internal/console/ -run TestPermCheckAuthorization -count=1` |
| `TestChatHelpFiltersByPermission` | 聊天 `help` 与 `help <cmd>` 只列出可执行条目，`perm`/`perm help`/`help perm` 输出一致 | `go test ./internal/console/ -run TestChatHelpFiltersByPermission -count=1` |
| `TestExecuteAsBlocksServerControlCommands` | 退出与语言命令在聊天侧被阻断 | `go test ./internal/console/ -run TestExecuteAsBlocksServerControlCommands -count=1` |
| `TestExecuteAsLocalizedDenials` | 聊天拒绝提示按当前语言渲染 | `go test ./internal/console/ -run TestExecuteAsLocalizedDenials -count=1` |
| `TestExecuteAsPermissionStorageFailure` | 权限存档读取失败时回发错误提示 | `go test ./internal/console/ -run TestExecuteAsPermissionStorageFailure -count=1` |
| `TestExecuteAsEmptyLine` | 空行在聊天控制台无输出且不报错 | `go test ./internal/console/ -run TestExecuteAsEmptyLine -count=1` |

### 7.2 验收命令

| 命令 | 用途 |
| --- | --- |
| `go vet ./...` | 全仓静态检查 |
| `go test -p=1 ./...` | 全包串行测试 |
| `go test ./internal/permission/ -v` | 权限包全部测试 |
| `go test ./internal/console/ -v` | 控制台全部测试 |

测试不依赖外部数据库服务，SQLite 用例使用 `t.TempDir()`
