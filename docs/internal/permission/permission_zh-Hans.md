# 权限系统

> 覆盖源码：`internal/permission/permission.go`、`internal/console/console_permission.go`、`internal/console/console_moderation.go`、`internal/console/console.go`、`internal/console/i18n.go`、`internal/console/console_complete.go`、`internal/config/config.go`、`cmd/openfield/main.go`
> 核对基线：`b1de720`
> 最后核对：2026-12-07

本包为服务端控制台与后续游戏内聊天控制台提供可复用的树节点权限判定，判定只依赖 uid 与节点标识

## 1. 模块定位与职责边界

`internal/permission` 定义权限树、节点注册、授予撤销与判定，授予关系复用统一存储的键值存档

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 节点定义与内置树 | `permission.go:22-58` | 根 `admin` 与聊天子节点，`Builtin` 标记随包节点 |
| 管理器与节点注册 | `permission.go:63-129` | `Manager`、`New`、`Register`、`Nodes` |
| 判定、授予与撤销 | `permission.go:130-230` | `Has`、`Grant`、`Revoke`、`ListGrants` |
| 存档读取与写入 | `permission.go:231-305` | `graph`、`load`、`loadLocked`、`loadFrom`、`saveLocked` |
| 服务端控制台命令 | `console_permission.go:1-217`、`console_moderation.go:1-75` | `op`、`deop`、`perm grant/revoke`、`mute`、`unmute` 与经 i18n 查表渲染的单语帮助 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不处理游戏内聊天协议 | 本包没有 MsgID 与 netx 会话引用，聊天控制台尚未实现 |
| 不校验服务端控制台调用者 | 本地控制台视为最高权限，避免无人可授予管理员 |
| 不新增数据库表 | 授予写入 `player_kv` 的 `permission` 命名空间 |
| 不做登录与账号认证 | uid 由调用方传入，本包只读写节点授予关系 |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/store` | 只依赖 `ArchiveKVStore` 的 `GetArchiveKV` / `SetArchiveKV` | `permission.go:267-305` |
| `internal/console` | 经 `PermissionService` 调用授予、撤销、列表与节点定义 | `console_permission.go:20-28` |
| `internal/config` | 启动预置 UID 来自 `Permission.BootstrapAdminUIDs` | `cmd/openfield/main.go:113-118` |

## 2. 核心数据结构与持久化

### 2.1 `Node`（`permission.go:42-47`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `ID` | `string` | 稳定标识，判定与存档都用它 |
| `Name` | `string` | 英文标识名，面向用户的本地化显示名由控制台按节点标识查 i18n 表渲染 |
| `Parent` | `string` | 父节点标识，根节点的父节点为空串 |
| `Builtin` | `bool` | 标记随包内置节点，`Register` 添加的扩展节点默认由调用方给出 |

内置节点按父节点在前的顺序定义于 `permission.go:54-58`，节点标识为 `admin`、`chat` 与 `chat.mute`

内置节点的 `Name` 只保留英文，控制台把节点标识映射到 `perm_node_admin`、`perm_node_chat`、`perm_node_chat_mute` 或 `perm_node_chat_kick`，没有表项时回落到 `Name`

### 2.2 `Manager`（`permission.go:63-68`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `kv` | `store.ArchiveKVStore` | 统一存储接口，由 `New` 注入 |
| `mu` | `sync.RWMutex` | 保护节点表、注册顺序与同进程内授予撤销的读改写 |
| `nodes` | `map[string]Node` | 节点标识到节点定义的映射 |
| `order` | `[]string` | 注册顺序，供 `Nodes` 与 `ListGrants` 稳定输出 |

### 2.3 授予记录的持久化

| 项 | 取值 | 依据 |
| --- | --- | --- |
| 命名空间 | `permission` | `permission.go:40-41` |
| key | `grants_json` | `permission.go:41` |
| playerID | 调用方传入的 uid，零值不参与授予与判定 | `permission.go:130-131`、`permission.go:160-162` |
| value | 已排序节点标识数组的 JSON，例如 `["admin","chat.mute"]` | `permission.go:291-305` |
| 读取 | `GetArchiveKV`，`ErrNotFound` 与空串都表示没有授予 | `permission.go:267-290` |
| 写入 | `SetArchiveKV`，撤销到空集合时写入 `[]` | `permission.go:291-305` |

示例值中的节点标识来自内置树，不写入真实玩家数据

## 3. 协议与入口清单

### 3.1 对外接口

| 接口 | 签名 | 行为 | 源码 |
| --- | --- | --- | --- |
| `New` | `(kv store.ArchiveKVStore) *Manager` | 构造管理器并注册内置节点 | `permission.go:73-89` |
| `Register` | `(node Node) error` | 追加扩展节点，父节点须已注册且标识不重复 | `permission.go:90-113` |
| `Nodes` | `() []Node` | 按注册顺序返回节点定义副本 | `permission.go:114-129` |
| `Has` | `(ctx context.Context, uid uint32, nodeID string) (bool, error)` | 沿父链查找任意已授予节点，找不到返回 false | `permission.go:130-159` |
| `Grant` | `(ctx context.Context, uid uint32, nodeID string) error` | 授予节点，重复授予不额外写入 | `permission.go:160-184` |
| `Revoke` | `(ctx context.Context, uid uint32, nodeID string) error` | 撤销节点，其他节点保留 | `permission.go:185-209` |
| `ListGrants` | `(ctx context.Context, uid uint32) ([]Node, error)` | 列出直接授予的节点，继承节点不在结果中 | `permission.go:210-230` |

### 3.2 控制台命令入口

| 命令 | 别名 | 参数形式 | 分派目标 | 依据 |
| --- | --- | --- | --- | --- |
| `op` | 无 | `op <uid>` | `cmdOp` → `Grant` 授予 `admin` | `console.go:192-193`、`console_permission.go:53-69` |
| `deop` | 无 | `deop <uid>` | `cmdDeop` → `Revoke` 撤销 `admin` | `console.go:194-195`、`console_permission.go:70-88` |
| `perm` | `perms`、`permissions` | `perm [uid]` | `cmdPerm` → `Nodes` 或 `ListGrants` | `console.go:196-197`、`console_permission.go:89-141` |
| `perm grant` / `perm revoke` | 无 | `perm grant\|revoke <uid> <node>` | `cmdPermNode` → `Grant` / `Revoke` 指定节点 | `console_permission.go:142-172` |
| `mute` / `unmute` | 无 | `mute <uid> [time]`、`unmute <uid>` | `cmdMute` / `cmdUnmute` → 归档禁言接口 | `console.go:198-201`、`console_moderation.go:21-67` |

服务端控制台没有玩家身份，查询自身权限由后续游戏内聊天控制台传入自己的 uid

### 3.3 协议入口

本包无 MsgID 处理入口，判定接口由后续游戏内聊天控制台消费，本轮不引入协议与会话依赖

## 4. 配置表依赖

**无静态游戏表依赖**

| 事实 | 依据 |
| --- | --- |
| 节点定义来自源码内置列表与 `Register` 调用，不读取配置表 | `permission.go:54-58`、`permission.go:90-113` |
| 启动预置管理员来自 YAML，缺省为空列表 | `internal/config/config.go:43-49`、`cmd/openfield/main.go:113-118` |
| 授予关系落盘后由存储配置决定后端，本包不区分 SQLite 与 MySQL | `permission.go:267-305` |

配置缺省时不会放行：空预置列表不产生授予，`Has` 遇到缺失记录返回 false

## 5. 关键调用链与状态机

### 5.1 判定链路

```mermaid
graph TD
    check[Has uid nodeID] --> valid{uid 与节点合法}
    valid -->|否| deny[返回 false]
    valid -->|是| load[loadFrom 读取 grants_json]
    load -->|记录缺失或空串| empty[空授予集合]
    load -->|JSON 合法| set[节点标识集合]
    load -->|读取或解析失败| err[返回 false 与错误]
    empty --> deny
    set --> walk[从目标节点沿 Parent 向上查找]
    walk -->|命中| allow[返回 true]
    walk -->|到根未命中| deny
```

| 步骤 | 动作 | 源码 |
| --- | --- | --- |
| 1 | 校验 uid 非零且节点已注册，否则返回 false | `permission.go:130-135` |
| 2 | 读取存档，`ErrNotFound` 与空串按空集合处理 | `permission.go:267-290` |
| 3 | 从目标节点开始沿父链查找，带访问集合避免环 | `permission.go:141-153` |
| 4 | 任意节点命中已授予集合则返回 true，走到根未命中返回 false | `permission.go:144-153` |

### 5.2 授予与撤销链路

| 操作 | 动作 | 源码 |
| --- | --- | --- |
| `Grant` | 取写锁 → 校验节点 → 读取集合 → 加入标识 → 排序写回 | `permission.go:160-184` |
| `Revoke` | 取写锁 → 校验节点 → 读取集合 → 删除标识 → 排序写回 | `permission.go:185-209` |
| 控制台 `op` | 解析 uid → `Grant(admin)` → 输出单语回执 | `console_permission.go:53-69` |
| 控制台 `deop` | 解析 uid → `Revoke(admin)` → 输出单语回执 | `console_permission.go:70-88` |
| 启动预置 | 遍历配置 UID → `Grant(admin)` → 失败只记录日志 | `cmd/openfield/main.go:113-118` |

授予根节点的玩家沿父链继承全部子节点，撤销根节点不影响单独授予的子节点

### 5.3 存档状态

| 状态 | 值 | `Has` 结果 |
| --- | --- | --- |
| 无记录 | `store.ErrNotFound` | false，错误为 nil |
| 空集合 | `[]` | false |
| 有节点 | `["admin"]` | 该节点及其后代为 true |
| 内容损坏 | 非 JSON 字符串 | false 并携带解析错误 |

## 6. 并发、锁顺序与不变量

### 6.1 并发模型

| 对象 | 事实 | 依据 |
| --- | --- | --- |
| 节点注册 | `Register` 与授予撤销共用写锁，判定与列表读取用读锁 | `permission.go:90-113`、`permission.go:160-209` |
| 存档读改写 | `Grant` / `Revoke` 在写锁内完成读取与写回，同一进程内串行 | `permission.go:160-209` |
| 跨进程写入 | 两个进程各自持有管理器时没有共享锁，本包不协调跨进程并发 | `permission.go:63-68` |

### 6.2 锁顺序

写锁内调用 `loadLocked` 与 `saveLocked`，读锁只用于复制节点表与 kv 接口，不存在读锁内再取写锁的路径

### 6.3 不变量

| 不变量 | 实现方式 | 源码 |
| --- | --- | --- |
| 未授权 uid 判定为 false | 缺少记录、未知节点、uid 为零与损坏内容都不返回 true | `permission.go:130-159`、`permission.go:267-290` |
| 父节点必须先于子节点注册 | `Register` 检查父节点已存在 | `permission.go:95-104` |
| 存档只保留已排序的标识数组 | `saveLocked` 排序后 `json.Marshal` | `permission.go:291-305` |
| 服务端控制台不校验调用者 | 控制台命令直接调用 `Grant` / `Revoke` | `console_permission.go:53-69` |

## 7. 关联测试与验收命令

测试文件：`internal/permission/permission_test.go` 与 `internal/console/console_permission_test.go`，使用临时 SQLite 数据库与 `example` 占位标识

### 7.1 测试函数

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestPermissionInheritanceChain` | 子节点授予不影响父节点，父节点授予后后代可判定 | `go test ./internal/permission/ -run TestPermissionInheritanceChain -count=1` |
| `TestPermissionUnauthorizedFailSafe` | 未授权、uid 为零、未知节点、损坏内容与无存储接口都返回 false | `go test ./internal/permission/ -run TestPermissionUnauthorizedFailSafe -count=1` |
| `TestPermissionGrantRevokeRoundtrip` | 授予撤销往返、重复操作与空集合写回 `[]` | `go test ./internal/permission/ -run TestPermissionGrantRevokeRoundtrip -count=1` |
| `TestPermissionPersistenceReload` | 关闭并重新打开数据库后授予仍然生效 | `go test ./internal/permission/ -run TestPermissionPersistenceReload -count=1` |
| `TestConsolePermissionCommands` | 控制台 `op` / `deop` / `perm` 的参数校验与往返 | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionTreeAndHelp` | 权限树列表、单语帮助与原有帮助条目不变 | `go test ./internal/console/ -run TestConsolePermissionTreeAndHelp -count=1` |
| `TestConsolePermissionDisabledWithoutManager` | 未注入管理器时返回未启用提示 | `go test ./internal/console/ -run TestConsolePermissionDisabledWithoutManager -count=1` |
| `TestConsolePermissionNodeNamesLocalized` | 权限树与授予列表的节点名只输出当前语言，不出现中英并排 | `go test ./internal/console/ -run TestConsolePermissionNodeNamesLocalized -count=1` |
| `TestConsolePermissionOutputHasNoFormatArtifacts` | 权限命令输出不出现 `%!` 格式化残片 | `go test ./internal/console/ -run TestConsolePermissionOutputHasNoFormatArtifacts -count=1` |
| `TestConsolePermissionRootHelpListsCommands` | 根帮助列出 `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionRootHelpListsCommands -count=1` |
| `TestConsolePermissionCompletion` | Tab 补全能补出 `op` / `deop` / `perm` 及其 help 主题 | `go test ./internal/console/ -run TestConsolePermissionCompletion -count=1` |
| `TestConsolePermissionNodeGrantRevoke` | `perm grant/revoke` 对细粒度节点的授予与撤销 | `go test ./internal/console/ -run TestConsolePermissionNodeGrantRevoke -count=1` |
| `TestConsoleMuteAndUnmute` | `mute/unmute` 的默认时长、永久时长与参数校验 | `go test ./internal/console/ -run TestConsoleMuteAndUnmute -count=1` |
| `TestConsolePermissionChineseLanguage` | 切换 zh-Hans 后权限命令只输出中文 | `go test ./internal/console/ -run TestConsolePermissionChineseLanguage -count=1` |

### 7.2 验收命令

| 命令 | 用途 |
| --- | --- |
| `go vet ./...` | 全仓静态检查 |
| `go test -p=1 ./...` | 全包串行测试 |
| `go test ./internal/permission/ -v` | 权限包全部测试 |
| `go test ./internal/console/ -v` | 控制台全部测试 |

测试不依赖外部数据库服务，SQLite 用例使用 `t.TempDir()`
