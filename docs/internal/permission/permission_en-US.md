# Permission System

> Source files: `internal/permission/permission.go`, `internal/console/console_permission.go`, `internal/console/console.go`, `internal/console/i18n.go`, `internal/console/console_complete.go`, `internal/config/config.go`, `cmd/openfield/main.go`
> Baseline commit: `b1de720`
> Last verified: 2026-12-07

This package provides reusable tree-based permission checks for the server console and the future in-game chat console; a check only needs a uid and a node ID

## 1. Module Positioning and Responsibility Boundaries

`internal/permission` defines the permission tree, node registration, grants and revokes, and checks; grants reuse the unified key-value archive

### 1.1 Scope of Responsibilities

| Responsibility | Implementation location | Notes |
| --- | --- | --- |
| Node definitions and built-in tree | `permission.go:22-64` | Root `admin` plus chat child nodes, with `Builtin` marking packaged nodes |
| Manager and node registration | `permission.go:69-127` | `Manager`, `New`, `Register`, `Nodes` |
| Checks, grants, and revokes | `permission.go:136-232` | `Has`, `Grant`, `Revoke`, `ListGrants` |
| Archive reads and writes | `permission.go:237-311` | `graph`, `load`, `loadLocked`, `loadFrom`, `saveLocked` |
| Server console commands | `console_permission.go:20-175` | `op`, `deop`, `perm`, and single-language help through the i18n lookup |

### 1.2 Out-of-Scope Items

| Out-of-scope item | Basis |
| --- | --- |
| Does not handle in-game chat protocols | The package has no MsgID or netx session reference, and the chat console is not implemented yet |
| Does not check the server console caller | The local console is treated as privileged so the first administrator can be granted from it |
| Does not add a database table | Grants are written under the `permission` namespace of `player_kv` |
| Does not perform login or account authentication | The uid is supplied by the caller, and the package only reads and writes node grants |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/store` | Depends only on `ArchiveKVStore` with `GetArchiveKV` / `SetArchiveKV` | `permission.go:273-311` |
| `internal/console` | Calls grant, revoke, listing, and node definitions through `PermissionService` | `console_permission.go:20-28` |
| `internal/config` | Bootstrap uids come from `Permission.BootstrapAdminUIDs` | `cmd/openfield/main.go:113-118` |

## 2. Core Data Structures and Persistence

### 2.1 `Node` (`permission.go:47-52`)

| Field | Type | Notes |
| --- | --- | --- |
| `ID` | `string` | Stable identifier used by checks and the archive |
| `Name` | `string` | English identifier name; the console renders the localized display name from the node ID through the i18n tables |
| `Parent` | `string` | Parent node ID, empty for the root node |
| `Builtin` | `bool` | Marks a packaged node; extension nodes added by `Register` take the caller's value |

Built-in nodes are defined in parent-first order at `permission.go:59-64`, with IDs `admin`, `chat`, `chat.mute`, and `chat.kick`

Built-in `Name` values stay English only, and the console maps each node ID to `perm_node_admin`, `perm_node_chat`, `perm_node_chat_mute`, or `perm_node_chat_kick`, falling back to `Name` for nodes without a table entry

### 2.2 `Manager` (`permission.go:69-74`)

| Field | Type | Notes |
| --- | --- | --- |
| `kv` | `store.ArchiveKVStore` | Unified storage interface injected by `New` |
| `mu` | `sync.RWMutex` | Guards the node table, registration order, and read-modify-write of grants within one process |
| `nodes` | `map[string]Node` | Map from node ID to node definition |
| `order` | `[]string` | Registration order for stable output from `Nodes` and `ListGrants` |

### 2.3 Persistence of Grant Records

| Item | Value | Basis |
| --- | --- | --- |
| Namespace | `permission` | `permission.go:40-41` |
| Key | `grants_json` | `permission.go:41` |
| playerID | The caller's uid; zero is excluded from grants and checks | `permission.go:136-137`, `permission.go:166-168` |
| Value | JSON array of sorted node IDs, for example `["admin","chat.mute"]` | `permission.go:297-311` |
| Read | `GetArchiveKV`, with `ErrNotFound` and an empty string both meaning no grants | `permission.go:273-292` |
| Write | `SetArchiveKV`, writing `[]` when a revoke leaves no grants | `permission.go:297-311` |

The node IDs in the example come from the built-in tree and do not write real player data

## 3. Protocol and Entry-Point Inventory

### 3.1 Public Interfaces

| Interface | Signature | Behavior | Source |
| --- | --- | --- | --- |
| `New` | `(kv store.ArchiveKVStore) *Manager` | Constructs a manager and registers built-in nodes | `permission.go:79-89` |
| `Register` | `(node Node) error` | Appends an extension node whose parent must exist and whose ID must be unique | `permission.go:96-115` |
| `Nodes` | `() []Node` | Returns node definition copies in registration order | `permission.go:120-127` |
| `Has` | `(ctx context.Context, uid uint32, nodeID string) (bool, error)` | Walks parent links for any granted node and returns false when none matches | `permission.go:136-159` |
| `Grant` | `(ctx context.Context, uid uint32, nodeID string) error` | Grants a node; a duplicate grant performs no extra write | `permission.go:166-184` |
| `Revoke` | `(ctx context.Context, uid uint32, nodeID string) error` | Revokes a node and keeps other nodes | `permission.go:191-209` |
| `ListGrants` | `(ctx context.Context, uid uint32) ([]Node, error)` | Lists directly granted nodes, excluding inherited ones | `permission.go:216-232` |

### 3.2 Console Command Entry Points

| Command | Aliases | Argument form | Dispatch target | Basis |
| --- | --- | --- | --- | --- |
| `op` | None | `op <uid>` | `cmdOp` → `Grant` grants `admin` | `console.go:189-190`, `console_permission.go:53-65` |
| `deop` | None | `deop <uid>` | `cmdDeop` → `Revoke` revokes `admin` | `console.go:191-192`, `console_permission.go:70-82` |
| `perm` | `perms`, `permissions` | `perm [uid]` | `cmdPerm` → `Nodes` or `ListGrants` | `console.go:193-194`, `console_permission.go:89-131` |

The server console has no player identity, so the future in-game chat console passes its own uid to check itself

### 3.3 Protocol Entry Points

This package has no MsgID handler; the check interfaces are consumed by the future in-game chat console, and this round adds no protocol or session dependency

## 4. Configuration Table Dependencies

**No static game table dependencies**

| Fact | Basis |
| --- | --- |
| Node definitions come from the packaged list and `Register` calls, not configuration tables | `permission.go:59-64`, `permission.go:96-115` |
| Bootstrap administrators come from YAML and default to an empty list | `internal/config/config.go:43-49`, `cmd/openfield/main.go:113-118` |
| Grant records are persisted through the configured backend, with no SQLite/MySQL branch in this package | `permission.go:273-311` |

Missing configuration does not grant access: an empty bootstrap list creates no grant, and `Has` returns false for a missing record

## 5. Key Call Chains and State Machines

### 5.1 Check Chain

```mermaid
graph TD
    check[Has uid nodeID] --> valid{uid and node valid}
    valid -->|no| deny[return false]
    valid -->|yes| load[loadFrom reads grants_json]
    load -->|missing or empty| empty[empty grant set]
    load -->|valid JSON| set[node ID set]
    load -->|read or parse failure| err[return false with error]
    empty --> deny
    set --> walk[walk parents from target node]
    walk -->|found| allow[return true]
    walk -->|root reached without match| deny
```

| Step | Action | Source |
| --- | --- | --- |
| 1 | Validate a non-zero uid and a registered node, returning false otherwise | `permission.go:136-141` |
| 2 | Read the archive, treating `ErrNotFound` and an empty string as an empty set | `permission.go:273-292` |
| 3 | Walk parent links from the target node with a visited set to avoid cycles | `permission.go:147-159` |
| 4 | Return true on the first granted node; return false after reaching the root without a match | `permission.go:150-159` |

### 5.2 Grant and Revoke Chain

| Operation | Action | Source |
| --- | --- | --- |
| `Grant` | Take the write lock → validate node → read set → add ID → write back sorted | `permission.go:166-184` |
| `Revoke` | Take the write lock → validate node → read set → delete ID → write back sorted | `permission.go:191-209` |
| Console `op` | Parse uid → `Grant(admin)` → print a single-language receipt | `console_permission.go:53-65` |
| Console `deop` | Parse uid → `Revoke(admin)` → print a single-language receipt | `console_permission.go:70-82` |
| Startup bootstrap | Iterate configured uids → `Grant(admin)` → log failures only | `cmd/openfield/main.go:113-118` |

Granting the root node inherits all descendants through parent links, while revoking the root leaves separately granted child nodes intact

### 5.3 Archive States

| State | Value | `Has` result |
| --- | --- | --- |
| No record | `store.ErrNotFound` | false with a nil error |
| Empty set | `[]` | false |
| Has nodes | `["admin"]` | true for that node and its descendants |
| Malformed content | Non-JSON string | false with a parse error |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Object | Fact | Basis |
| --- | --- | --- |
| Node registration | `Register`, grants, and revokes share the write lock; checks and listings take the read lock | `permission.go:96-115`, `permission.go:166-209` |
| Archive read-modify-write | `Grant` / `Revoke` read and write under the write lock and are serialized within one process | `permission.go:166-209` |
| Cross-process writes | Two processes holding separate managers have no shared lock, and cross-process concurrency is not coordinated here | `permission.go:69-74` |

### 6.2 Lock Ordering

The write lock covers `loadLocked` and `saveLocked`, while the read lock only copies the node table and kv interface; no path takes the write lock while holding the read lock

### 6.3 Invariants

| Invariant | Implementation | Source |
| --- | --- | --- |
| Unauthorized uid checks return false | A missing record, unknown node, zero uid, or malformed content each returns false | `permission.go:136-159`, `permission.go:273-292` |
| Parents are registered before children | `Register` checks that the parent already exists | `permission.go:101-110` |
| The archive holds only a sorted ID array | `saveLocked` sorts before `json.Marshal` | `permission.go:297-311` |
| The server console does not check its caller | Console commands call `Grant` / `Revoke` directly | `console_permission.go:53-65` |

## 7. Related Tests and Acceptance Commands

Test files: `internal/permission/permission_test.go` and `internal/console/console_permission_test.go`, using a temporary SQLite database and `example` placeholder IDs

### 7.1 Test Functions

| Test function | Verification | Command |
| --- | --- | --- |
| `TestPermissionInheritanceChain` | A child grant does not imply its parent, and a parent grant enables descendants | `go test ./internal/permission/ -run TestPermissionInheritanceChain -count=1` |
| `TestPermissionUnauthorizedFailSafe` | Unauthorized, zero uid, unknown node, malformed content, and no store all return false | `go test ./internal/permission/ -run TestPermissionUnauthorizedFailSafe -count=1` |
| `TestPermissionGrantRevokeRoundtrip` | Grant/revoke round trips, repeated operations, and an empty array write | `go test ./internal/permission/ -run TestPermissionGrantRevokeRoundtrip -count=1` |
| `TestPermissionPersistenceReload` | Grants remain effective after closing and reopening the database | `go test ./internal/permission/ -run TestPermissionPersistenceReload -count=1` |
| `TestConsolePermissionCommands` | Argument validation and round trips for console `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionTreeAndHelp` | Tree listing and single-language help, and unchanged existing help entries | `go test ./internal/console/ -run TestConsolePermissionTreeAndHelp -count=1` |
| `TestConsolePermissionDisabledWithoutManager` | Commands report that permissions are disabled without a manager | `go test ./internal/console/ -run TestConsolePermissionDisabledWithoutManager -count=1` |
| `TestConsolePermissionNodeNamesLocalized` | Node names in the tree and grant listings render in one language and are not slash-joined | `go test ./internal/console/ -run TestConsolePermissionNodeNamesLocalized -count=1` |
| `TestConsolePermissionOutputHasNoFormatArtifacts` | Permission output contains no `%!` formatting artifacts | `go test ./internal/console/ -run TestConsolePermissionOutputHasNoFormatArtifacts -count=1` |
| `TestConsolePermissionRootHelpListsCommands` | Root help lists `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionRootHelpListsCommands -count=1` |
| `TestConsolePermissionCompletion` | Tab completion offers `op` / `deop` / `perm` and their help topics | `go test ./internal/console/ -run TestConsolePermissionCompletion -count=1` |
| `TestConsolePermissionChineseLanguage` | Permission commands render Chinese only after switching to zh-Hans | `go test ./internal/console/ -run TestConsolePermissionChineseLanguage -count=1` |

### 7.2 Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go vet ./...` | Static checks across the repository |
| `go test -p=1 ./...` | Serial tests across all packages |
| `go test ./internal/permission/ -v` | All permission package tests |
| `go test ./internal/console/ -v` | All console tests |

Tests do not depend on an external database service; SQLite cases use `t.TempDir()`
