# Permission System

> Source files: `internal/permission/permission.go`, `internal/permission/groups.go`, `internal/console/console_permission.go`, `internal/console/console_permission_groups.go`, `internal/console/console_permission_tree.go`, `internal/console/console_chat.go`, `internal/console/console.go`, `internal/console/i18n.go`, `internal/game/mute.go`, `internal/config/config.go`, `cmd/openfield/main.go`
> Baseline commit: `99683af` (current working tree)
> Last verified: 2026-12-11

This package provides tree-node permission checks for the server console and the in-game chat console; a check needs only a uid and a node ID, and it merges direct grants with group grants

## 1. Module Positioning and Responsibility Boundaries

`internal/permission` defines the unified `admin.*` tree and root nodes, node registration, timed grants and revokes, permission groups and membership; grants and group relations reuse the unified key-value archive

### 1.1 Scope of Responsibilities

| Responsibility | Implementation location | Notes |
| --- | --- | --- |
| Node ID constants and built-in tree | `permission.go:24-120`, `permission.go:137-160` | The `admin.*` subtree plus root nodes `help`, `ping`, and `perm.check`, with `Builtin` marking packaged nodes |
| Manager and node registration | `permission.go:165-223` | `Manager`, `New`, `Register`, `Nodes` |
| Checks, grants, and revokes | `permission.go:234-387` | `Has`, `Grant`, `GrantUntil`, `Revoke`, `ListGrants`, `GrantExpiries` |
| Archive reads and writes | `permission.go:392-526` | `graph`, `load`, `loadFrom`, expiry-table reads (`loadExpiries`), and `saveLocked` |
| Permission groups and membership | `groups.go:22-390` | Group definitions, group nodes, timed membership joins and removals, `PlayerGroups`, `PlayerGroupExpiries`, and `effectiveGrants` |
| Server console commands | `console_permission.go:62-538`, `console_permission_groups.go:19-170` | `op`, `deop`, the full `perm` family, and help rendered through the i18n lookup |

### 1.2 Out-of-Scope Items

| Out-of-scope item | Basis |
| --- | --- |
| Does not handle in-game chat protocols | The package has no MsgID or netx session reference, and the chat console lives in `internal/game` and `internal/console` |
| Does not check the server console caller | The local console is treated as privileged so the first administrator can be granted from it |
| Does not add a database table | Grants, expiries, and group relations go under the `permission` namespace of `player_kv` |
| Does not perform login or account authentication | The uid is supplied by the caller, and the package only reads and writes node grants and group relations |

### 1.3 Boundaries with Adjacent Modules

| Adjacent module | Boundary | Source basis |
| --- | --- | --- |
| `internal/store` | Depends only on `ArchiveKVStore` with `GetArchiveKV` / `SetArchiveKV` | `permission.go:405-526`, `groups.go:450-608` |
| `internal/console` | Calls grants, revokes, queries, group management, and node definitions through `PermissionService` | `console_permission.go:24-42` |
| `internal/config` | Bootstrap uids come from `Permission.BootstrapAdminUIDs` | `cmd/openfield/main.go:121-125` |
| `internal/game` | Permission commands reuse the mute duration parser, see the duration note in section 3.2 | `mute.go:68-152` |

## 2. Core Data Structures and Persistence

### 2.1 `Node` (`permission.go:125-130`)

| Field | Type | Notes |
| --- | --- | --- |
| `ID` | `string` | Stable identifier used by checks and the archive |
| `Name` | `string` | English identifier name; the console renders the localized display name from the node ID through the i18n tables |
| `Parent` | `string` | Parent node ID, empty for the root node |
| `Builtin` | `bool` | Marks a packaged node; extension nodes added by `Register` take the caller's value |

Built-in nodes are defined in parent-first order at `permission.go:137-160`, registering 22 nodes (19 in the `admin` subtree including `admin` itself, plus the root nodes `help`, `ping`, and `perm.check`); `admin.perm.check.<uid>` is an additional dynamic namespace generated per target uid and is not registered

```text
admin
├── admin.perm
│   ├── admin.perm.node.add
│   ├── admin.perm.node.del
│   ├── admin.perm.group.add
│   ├── admin.perm.group.del
│   ├── admin.perm.check.all
│   └── admin.perm.check.<uid> (dynamic)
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

`admin.perm.check` itself is not registered separately; it is the dotted intermediate layer for `admin.perm.check.all` and the dynamic nodes (`permission.go:144`)

`Has` walks dotted ancestors upward from the target, so granting any ancestor covers every `P.*` descendant, for example `admin.perm.check.<uid>` matches `admin.perm.check.<uid>`, `admin.perm.check`, `admin.perm`, and `admin` in turn (`permission.go:234-249`, `permission.go:547-561`)

A grant stores only the granted parent ID and does not expand-write its children, so descendant coverage comes entirely from the ancestor walk at check time (`permission.go:265-290`)

Legacy aliases `chat` → `admin.chat` (chat administration, covering mute and unmute) and `chat.mute` → `admin.chat.mute` canonicalize on both read and write into the unified `admin.*` naming; grant the specific `admin.*` nodes explicitly when more chat commands are needed, and a legacy `chat` grant no longer covers every `admin.*` (`permission.go:528-545`, `permission.go:459`, `permission.go:269`)

Built-in `Name` values stay English only, and the console maps each node ID to a `perm_node_*` display name and a `perm_desc_*` description, falling back to `Name` and `perm_desc_missing` for nodes without a table entry (`console_permission.go:434-443`, `console_permission.go:448-457`)

### 2.2 `Manager` (`permission.go:165-170`)

| Field | Type | Notes |
| --- | --- | --- |
| `kv` | `store.ArchiveKVStore` | Unified storage interface injected by `New` |
| `mu` | `sync.RWMutex` | Guards the node table, registration order, and read-modify-write of grants, revokes, and group changes within one process |
| `nodes` | `map[string]Node` | Map from node ID to node definition |
| `order` | `[]string` | Registration order for stable output from `Nodes` and `ListGrants` |

### 2.3 Persistence of Grant Records

| Item | Value | Basis |
| --- | --- | --- |
| Namespace | `permission` | `permission.go:117` |
| Direct-grant key | `grants_json` | `permission.go:118` |
| Grant-expiry key | `grants_expiry_json`, a map from node to Unix expiry seconds | `permission.go:119`, `permission.go:361-387`, `permission.go:474-494` |
| playerID | The caller's uid; zero is excluded from grants and checks | `permission.go:266-268`, `permission.go:236-238` |
| Value | JSON array of sorted node IDs, for example `["admin","admin.chat.mute"]` | `permission.go:499-511` |
| Read | `GetArchiveKV`, with `ErrNotFound` and an empty string both meaning no grants | `permission.go:405-469` |
| Write | `SetArchiveKV`, writing `[]` when a revoke leaves no grants | `permission.go:496-526` |

### 2.4 Timed Grants

| Fact | Basis |
| --- | --- |
| `GrantUntil(ctx, uid, node, untilUnix)` stores an expiry, where `untilUnix` 0 means no expiry | `permission.go:258-290` |
| `Grant` is equivalent to `GrantUntil` with a zero `untilUnix` | `permission.go:251-256` |
| Reads canonicalize IDs first, then filter by expiry, treating an expiry at or before the current second as expired | `permission.go:440-469` |
| Writes keep only expiry entries whose node is still granted and unexpired, dropping stale entries | `permission.go:496-526` |
| Re-granting a node replaces its expiry, and switching to permanent deletes the expiry entry | `permission.go:283-288` |

The node IDs in the examples come from the built-in tree and do not write real player data

### 2.5 Permission Groups (`groups.go:58-63`)

| Field | Type | Notes |
| --- | --- | --- |
| `ID` | `string` | Group ID, 1 to 64 lowercase letters, digits, dots, underscores, or hyphens (`groups.go:80-96`) |
| `Name` | `string` | Display name, falling back to the group ID when empty |
| `Nodes` | `[]string` | Node IDs in the group, canonicalized, deduplicated, and sorted on write (`groups.go:613-626`) |
| `Builtin` | `bool` | Built-in group marker; a built-in group cannot be deleted |

| Item | Value | Basis |
| --- | --- | --- |
| Definition namespace and key | `permission` / `groups_json` | `groups.go:27`, `groups.go:450-462` |
| Definition playerID | `0` (reserved; the row belongs to no account because `player_kv` has no foreign keys) | `groups.go:29-32`, `groups.go:451` |
| Membership namespace and key | Also `permission` / `groups_json`, written on the player's own row | `groups.go:525`, `groups.go:591` |
| Membership-expiry key | `groups_expiry_json`, a map from group ID to Unix expiry seconds | `groups.go:28`, `groups.go:557-576` |
| Built-in `default` group nodes | `help`, `ping`, `perm.check` | `groups.go:68-75` |

The built-in `default` group applies implicitly to every player: `PlayerGroups` pins it first without writing it to the player archive, sorts other explicit groups by ID, and ignores lingering memberships of deleted groups (`groups.go:299-328`)

Joining `default` performs no extra write, and removing a `default` membership returns `ErrDefaultMembership` (`groups.go:236-237`, `groups.go:259-268`, `groups.go:49-52`)

Deleting a built-in group returns `ErrBuiltinGroup`, and after a custom group is deleted its nodes no longer take effect through that group (`groups.go:139-167`, `groups.go:45-48`)

`effectiveGrants` merges direct grants with joined-group nodes into one set for `Has` to walk, always including the `default` group (`groups.go:361-390`)

Membership expiry works like grant expiry: reads filter expired memberships and the next write drops stale entries (`groups.go:524-552`, `groups.go:581-608`); `PlayerGroupExpiries` returns the expiry map of currently effective memberships without the implicit `default` group, which `perm check` displays as permanent (`groups.go:335-356`)

## 3. Protocol and Entry-Point Inventory

### 3.1 Public Interfaces

| Interface | Signature | Behavior | Source |
| --- | --- | --- | --- |
| `New` | `(kv store.ArchiveKVStore) *Manager` | Constructs a manager and registers built-in nodes | `permission.go:175-185` |
| `Register` | `(node Node) error` | Appends an extension node whose parent must exist and whose ID must be unique | `permission.go:192-211` |
| `Nodes` | `() []Node` | Returns node definition copies in registration order | `permission.go:216-223` |
| `Has` | `(ctx context.Context, uid uint32, nodeID string) (bool, error)` | Merges direct and group grants, then walks dotted ancestors for any match | `permission.go:234-249` |
| `Grant` / `GrantUntil` | `(ctx, uid, nodeID[, untilUnix]) error` | Grants a node, optionally with expiry, storing only the granted ID | `permission.go:254-290` |
| `Revoke` | `(ctx context.Context, uid uint32, nodeID string) error` | Revokes a direct grant and its expiry entry, keeping other nodes | `permission.go:297-322` |
| `ListGrants` | `(ctx context.Context, uid uint32) ([]Node, error)` | Lists currently effective direct grants in registration order, appending dynamic nodes sorted | `permission.go:331-359` |
| `GrantExpiries` | `(ctx context.Context, uid uint32) (map[string]int64, error)` | Returns expiries of currently effective direct grants, where permanent grants are 0 and expired or revoked entries are absent | `permission.go:366-387` |
| `Groups` / `CreateGroup` / `DeleteGroup` | Group-definition query, creation, and deletion | The default group stays first and a built-in group cannot be deleted | `groups.go:101-171` |
| `GrantGroupNode` / `RevokeGroupNode` | Group-node add and remove | The node must be grantable; revoking an absent node succeeds | `groups.go:172-208` |
| `AddGroupMemberUntil` / `RemoveGroupMember` | `(ctx, uid, groupID[, untilUnix]) error` | Timed membership join and removal; default membership cannot be removed | `groups.go:218-298` |
| `PlayerGroups` | `(ctx context.Context, uid uint32) ([]string, error)` | Default group first, other explicit groups sorted, deleted groups ignored | `groups.go:299-328` |
| `PlayerGroupExpiries` | `(ctx context.Context, uid uint32) (map[string]int64, error)` | Returns expiries of currently effective explicit memberships, where permanent memberships are 0; the implicit `default` group is absent | `groups.go:335-356` |

### 3.2 Console Command Entry Points

| Command | Aliases | Argument form | Dispatch target | Basis |
| --- | --- | --- | --- | --- |
| `op` | None | `op <uid>` | `cmdOp` → `Grant` grants `admin` | `console.go:204-205`, `console_permission.go:65-77` |
| `deop` | None | `deop <uid>` | `cmdDeop` → `Revoke` revokes `admin` | `console.go:206-207`, `console_permission.go:82-94` |
| `perm` | `perms`, `permissions` | `perm`, `perm help` (same via `help perm`) | Multiline permission help filtered by the caller (`chatPermHelp`); the local console shows every entry | `console.go:208-209`, `console_permission.go:99-120`, `console_permission.go:507-538` |
| `perm ls` | None | `perm ls` | Prints only the full permission tree without the group overview; chat requires `admin.perm` and denies callers without it | `console_permission.go:99-120`, `console_permission.go:127-156` |
| `perm check` | None | `perm check [uid]` | Prints the direct-grants and groups sections (Permanent or remaining validity) before rendering the target's effective-permission tree, with a three-level check for other players | `console_permission.go:161-209`, `console_permission_tree.go:164-174` |
| `perm node add` | None | `perm node add <uid> <node> [duration]` | `GrantUntil` grants a node, optionally with expiry | `console_permission.go:214-260` |
| `perm node del\|remove` | None | `perm node del\|remove <uid> <node>` | `Revoke` revokes one direct grant, accepting no duration | `console_permission.go:214-260` |
| `perm group add` | None | `perm group add <uid> <group> [duration]` | `AddGroupMemberUntil` joins a group, optionally with expiry | `console_permission.go:340-387` |
| `perm group del\|remove` | None | `perm group del\|remove <uid> <group>` | `RemoveGroupMember` leaves a group, accepting no duration | `console_permission.go:340-387` |
| `perm group list\|show\|create\|delete` | None | Group management subcommands | Group overview, group detail, and custom-group creation and deletion | `console_permission.go:267-303`, `console_permission_groups.go:19-77` |
| `perm group node add\|del` | None | `perm group node add\|del <group> <node>` | Group-node edits, accepting no duration | `console_permission.go:308-335` |
| `mute` / `unmute` | None | `mute <uid> [time]`, `unmute <uid>` | Archived mute interfaces, actor-checked from chat | `console.go:210-213` |

From chat, `perm check <uid>` on another player needs `admin.perm.check.all` or the dynamic `admin.perm.check.<uid>`, and holding `admin.perm` or `admin` also passes through ancestor inheritance (`console_permission.go:176-186`)
From chat, `perm`, `perm help`, and `help perm` share `chatPermHelp` filtered by the caller, so the default group sees only `perm check` and `perm help`; `perm ls` requires `admin.perm` (`console_permission.go:127-156`, `console_permission.go:507-538`)

The duration argument accepts only `d/h/m/s` combinations (no months or years), omission means no expiry, `forever` also means no expiry, and parsing reuses `game.ParseMuteDuration` (`console_permission.go:410-429`, `mute.go:73-122`, `mute.go:139-152`)

The server console has no player identity, so the in-game chat console passes its own uid to check itself

### 3.3 Protocol Entry Points

This package has no MsgID handler; the check interfaces are consumed by the in-game chat console, and this package adds no protocol or session dependency

## 4. Configuration Table Dependencies

**No static game table dependencies**

| Fact | Basis |
| --- | --- |
| Node definitions come from the packaged list, constants, and `Register` calls, not configuration tables | `permission.go:137-160`, `permission.go:192-211` |
| Bootstrap administrators come from YAML and default to an empty list | `internal/config/config.go:44-49`, `cmd/openfield/main.go:121-125` |
| Grants, expiries, and group relations are persisted through the configured backend, with no SQLite/MySQL branch in this package | `permission.go:405-526`, `groups.go:450-608` |

Missing configuration does not grant access: an empty bootstrap list creates no grant, `Has` returns false for a missing record, and an unconfigured store returns an error

## 5. Key Call Chains and State Machines

### 5.1 Check Chain

```mermaid
graph TD
    check[Has uid nodeID] --> valid{uid and node valid}
    valid -->|no| deny[return false]
    valid -->|yes| load[effectiveGrants reads grants_json]
    load -->|missing or empty| empty[empty direct-grant set]
    load -->|valid JSON| set[merge direct and group nodes]
    load -->|read or parse failure| err[return false with error]
    empty --> group[merge default group nodes]
    set --> group
    group --> walk[walk dotted ancestors upward]
    walk -->|found| allow[return true]
    walk -->|root reached without match| deny
```

| Step | Action | Source |
| --- | --- | --- |
| 1 | Canonicalize the ID, then require a non-zero uid and a non-empty ID, returning false otherwise | `permission.go:235-238` |
| 2 | `effectiveGrants` merges direct grants, explicit group nodes, and the implicit `default` group | `groups.go:361-390` |
| 3 | Build the dotted ancestor sequence from the target itself to the shortest root segment | `permission.go:547-561` |
| 4 | Return true on the first ancestor in the merged set; return false after reaching the root without a match | `permission.go:243-248` |

### 5.2 Grant, Revoke, and Group-Change Chains

| Operation | Action | Source |
| --- | --- | --- |
| `GrantUntil` | Take the write lock → validate grantable → read grants and expiries → store only the target ID → write back | `permission.go:265-290` |
| `Revoke` | Take the write lock → validate node → delete target and expiry entry → write back, with no extra write when absent | `permission.go:297-322` |
| Group-node edits | Validate the node → update the group node list → canonicalize, deduplicate, sort, and write back | `groups.go:172-208`, `groups.go:417-445` |
| Membership join and leave | Validate the group → write membership and expiry tables, with default joins skipped and leaves rejected | `groups.go:218-298` |
| Console `op` | Parse uid → `Grant(admin)` → print a localized receipt | `console_permission.go:65-77` |
| Startup bootstrap | Iterate configured uids → `Grant(admin)` → log failures only | `cmd/openfield/main.go:121-125` |

Granting `admin` covers every `admin.*` descendant through the ancestor chain, but not the root nodes `help`, `ping`, and `perm.check`, which come from the `default` group

### 5.3 Archive States

| State | Value | `Has` result |
| --- | --- | --- |
| No record | `store.ErrNotFound` | Direct grants are empty and only `default` group nodes can match |
| Empty array | `[]` | Same as above |
| Has nodes | `["admin"]` | true for every `admin.*` descendant of that node |
| Expired | Expiry at or before the current second | The entry counts as absent; the `default` group is unaffected by expiry |
| Malformed content | Non-JSON string | false with a parse error |

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Concurrency Model

| Object | Fact | Basis |
| --- | --- | --- |
| Node registration | `Register`, grants, revokes, and group changes share the write lock; checks and listings copy the node table under the read lock | `permission.go:192-223`, `groups.go:392-412` |
| Archive read-modify-write | Grants, revokes, and membership edits read and write under the write lock and are serialized within one process | `permission.go:265-322`, `groups.go:218-298` |
| Cross-process writes | Two processes holding separate managers have no shared lock, and cross-process concurrency is not coordinated here | `permission.go:165-170` |

### 6.2 Lock Ordering

The write lock covers `loadLocked`, `loadExpiriesLocked`, and `saveLocked`, while the read lock only copies the node table and kv interface; no path takes the write lock while holding the read lock

### 6.3 Invariants

| Invariant | Implementation | Source |
| --- | --- | --- |
| Unauthorized uid checks return false | A missing record, unknown node, zero uid, or malformed content each returns false | `permission.go:234-249`, `permission.go:405-469` |
| Parents are registered before children | `Register` checks that the parent already exists | `permission.go:202-206` |
| The archive holds only sorted IDs and still-effective expiries | `saveLocked` sorts and drops stale expiry entries before writing | `permission.go:496-526` |
| Default membership cannot be removed and built-in groups cannot be deleted | Rejected with `ErrDefaultMembership` and `ErrBuiltinGroup` respectively | `groups.go:266-267`, `groups.go:159-161` |
| The server console does not check its caller | Local commands call grant, revoke, and group-management interfaces directly | `console_permission.go:65-94` |

## 7. Related Tests and Acceptance Commands

Test files: `internal/permission/permission_test.go`, `internal/permission/groups_test.go`, `internal/console/console_permission_test.go`, `internal/console/console_permission_tree_test.go`, and `internal/console/console_chat_test.go`, using a temporary SQLite database and `example` placeholder IDs

### 7.1 Test Functions

| Test function | Verification | Command |
| --- | --- | --- |
| `TestBuiltinPermissionTree` | The built-in registry holds 22 nodes (19 in the `admin` subtree including `admin` itself, plus `help`, `ping`, and `perm.check`) registered parent-first; the dynamic namespace is not registered | `go test ./internal/permission/ -run TestBuiltinPermissionTree -count=1` |
| `TestPermissionDottedInheritance` | Dotted-ancestor inheritance: granting a parent layer covers every `P.*` descendant, and a child grant does not imply its parent | `go test ./internal/permission/ -run TestPermissionDottedInheritance -count=1` |
| `TestPermissionLegacyAliases` | Legacy alias `chat` canonicalizes to `admin.chat` and `chat.mute` to `admin.chat.mute`, so a legacy `chat` grant no longer covers every `admin.*` | `go test ./internal/permission/ -run TestPermissionLegacyAliases -count=1` |
| `TestPermissionLegacyArchiveCompatibility` | A legacy archive with only `grants_json`: legacy IDs canonicalize, missing expiries count as permanent, and the default group fills missing group records | `go test ./internal/permission/ -run TestPermissionLegacyArchiveCompatibility -count=1` |
| `TestPermissionEmptyArchiveDefaultGroup` | An old account with no permission records still gets `help`, `ping`, and `perm.check` through the default group | `go test ./internal/permission/ -run TestPermissionEmptyArchiveDefaultGroup -count=1` |
| `TestPermissionTimedGrantExpiry` | `GrantUntil` switches effectiveness around the deadline, with expired entries filtered on read and dropped on write, and `GrantExpiries` checked for the stored deadline, an empty map after expiry, and 0 for a permanent grant | `go test ./internal/permission/ -run TestPermissionTimedGrantExpiry -count=1` |
| `TestPermissionUnauthorizedFailSafe` | Unauthorized, zero uid, unknown node, malformed content, and no store all return false | `go test ./internal/permission/ -run TestPermissionUnauthorizedFailSafe -count=1` |
| `TestPermissionGrantRevokeRoundtrip` | Grant/revoke round trips, repeated operations, and an empty array write | `go test ./internal/permission/ -run TestPermissionGrantRevokeRoundtrip -count=1` |
| `TestPermissionPersistenceReload` | Grants remain effective after closing and reopening the database | `go test ./internal/permission/ -run TestPermissionPersistenceReload -count=1` |
| `TestGroupsDefaultAppliesToEveryone` | The `default` group applies implicitly to everyone and `PlayerGroups` pins it first | `go test ./internal/permission/ -run TestGroupsDefaultAppliesToEveryone -count=1` |
| `TestGroupManagementRoundtrip` | Group creation, group-node edits, and membership join/leave round trips | `go test ./internal/permission/ -run TestGroupManagementRoundtrip -count=1` |
| `TestDefaultGroupNodeExtension` | Nodes added to the `default` group take effect for every player | `go test ./internal/permission/ -run TestDefaultGroupNodeExtension -count=1` |
| `TestGroupMembershipExpiry` | Timed membership switches effectiveness around its deadline, with `PlayerGroupExpiries` checked for the stored deadline and an empty map after expiry | `go test ./internal/permission/ -run TestGroupMembershipExpiry -count=1` |
| `TestGroupProtectionAndValidation` | Built-in groups cannot be deleted, default membership cannot be removed, and invalid group IDs are rejected | `go test ./internal/permission/ -run TestGroupProtectionAndValidation -count=1` |
| `TestGroupsPersistenceReload` | Group definitions and memberships remain effective after reopening the database | `go test ./internal/permission/ -run TestGroupsPersistenceReload -count=1` |
| `TestPermissionTreeRendering` | `perm ls` renders branch-indented levels with a stable child order and no group overview | `go test ./internal/console/ -run TestPermissionTreeRendering -count=1` |
| `TestPermissionTreeLocalized` | The tree renders only the current language's names and descriptions in all four languages | `go test ./internal/console/ -run TestPermissionTreeLocalized -count=1` |
| `TestPermissionEffectiveTreeMarkers` | `perm check` marks direct, group, inherited, and path-only sources and prunes unrelated branches | `go test ./internal/console/ -run TestPermissionEffectiveTreeMarkers -count=1` |
| `TestPermissionDynamicCheckNodeDisplay` | Dynamic check nodes attach beneath the nearest registered ancestor and render correctly | `go test ./internal/console/ -run TestPermissionDynamicCheckNodeDisplay -count=1` |
| `TestPermissionGroupOverviewLocalized` | The `perm group list` group overview renders only the current language's text in all four languages | `go test ./internal/console/ -run TestPermissionGroupOverviewLocalized -count=1` |
| `TestConsolePermissionCommands` | Argument validation and round trips for console `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionNodeCommands` | `perm node add/del` including duration parsing, repeated-unit, and invalid-duration checks, covering the `remove` alias, the `1h1d1m1s` combination, rejection of `1y`/`1mo`, and expiry display in `perm check` | `go test ./internal/console/ -run TestConsolePermissionNodeCommands -count=1` |
| `TestConsolePermissionGroupCommands` | `perm group` membership edits plus group-definition and group-node commands | `go test ./internal/console/ -run TestConsolePermissionGroupCommands -count=1` |
| `TestConsolePermissionTreeAndHelp` | `perm ls` shows only the tree; `perm`/`perm help`/`help perm` produce identical help without the old node-edit entries, and localized help is unchanged | `go test ./internal/console/ -run TestConsolePermissionTreeAndHelp -count=1` |
| `TestConsolePermissionLocalized` | Permission commands render in one language after a switch, with no slash-joined node names | `go test ./internal/console/ -run TestConsolePermissionLocalized -count=1` |
| `TestConsolePermissionDisabled` | Commands report that permissions are disabled without a manager | `go test ./internal/console/ -run TestConsolePermissionDisabled -count=1` |
| `TestConsolePermissionCompletion` | Tab completion offers `perm` subcommands plus node-ID and group-ID position candidates | `go test ./internal/console/ -run TestConsolePermissionCompletion -count=1` |
| `TestChatCommandNodeMapping` | Chat command to new-node mapping, including `ping`, special `perm` dispatch, and server-command blocking | `go test ./internal/console/ -run TestChatCommandNodeMapping -count=1` |
| `TestExecuteAsDefaultGroupCommands` | `help`, `ping`, self `perm check`, and filtered `perm` help work without extra grants; `perm ls` is denied | `go test ./internal/console/ -run TestExecuteAsDefaultGroupCommands -count=1` |
| `TestExecuteAsPermissionGating` | Each chat command is allowed or denied by its node | `go test ./internal/console/ -run TestExecuteAsPermissionGating -count=1` |
| `TestPermCheckAuthorization` | Checking another player needs `check.all` or the dynamic node, while self-checks use the default group | `go test ./internal/console/ -run TestPermCheckAuthorization -count=1` |
| `TestChatHelpFiltersByPermission` | Chat `help` and `help <cmd>` list only runnable entries, and `perm`/`perm help`/`help perm` outputs match | `go test ./internal/console/ -run TestChatHelpFiltersByPermission -count=1` |
| `TestExecuteAsBlocksServerControlCommands` | Quit and language commands are blocked in chat | `go test ./internal/console/ -run TestExecuteAsBlocksServerControlCommands -count=1` |
| `TestExecuteAsLocalizedDenials` | Chat denial replies render in the current language | `go test ./internal/console/ -run TestExecuteAsLocalizedDenials -count=1` |
| `TestExecuteAsPermissionStorageFailure` | A permission-archive read failure replies with the error hint | `go test ./internal/console/ -run TestExecuteAsPermissionStorageFailure -count=1` |
| `TestExecuteAsEmptyLine` | An empty line produces no output and no error in the chat console | `go test ./internal/console/ -run TestExecuteAsEmptyLine -count=1` |

### 7.2 Acceptance Commands

| Command | Purpose |
| --- | --- |
| `go vet ./...` | Static checks across the repository |
| `go test -p=1 ./...` | Serial tests across all packages |
| `go test ./internal/permission/ -v` | All permission package tests |
| `go test ./internal/console/ -v` | All console tests |

Tests do not depend on an external database service; SQLite cases use `t.TempDir()`
