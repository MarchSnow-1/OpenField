# Console Interaction and Line Editing

> Source files: `internal/console/console.go`, `internal/console/console_chat.go`, `internal/console/console_permission.go`, `internal/console/console_permission_groups.go`, `internal/console/console_permission_tree.go`, `internal/console/console_complete.go`, `internal/console/console_history.go`, `internal/console/console_line.go`, `internal/console/console_tty.go`, `internal/console/console_ansi_windows.go`, `internal/console/console_ansi_other.go`, `internal/console/i18n.go`, `internal/console/i18n_permission.go`, `internal/game/messages.go`
> Baseline commit: `99683af` (current working tree)
> Last verified: 2026-12-11

This page covers the console command list, unified `give` parameter semantics, permission commands and chat-console mapping, interactions, and fallback boundaries; protocol and packet entry points stay in `docs/internal/netx-and-dispatch/dispatch-and-http_en-US.md`

## 1. Module Purpose and Responsibility Boundaries

| Responsibility | Behavior | Source |
| --- | --- | --- |
| Command dispatch | `Console.execute` dispatches help, ping, give, online, tp, ls, account, photo, tps, debug, language, and quit, where `ls` displays and searches static-table names in the current console language and output is rendered through `c.t` | `internal/console/console.go:176-229` |
| Local privilege | `Execute` dispatches with actor 0 and the local console performs no permission check, while chat first checks the required node in `ExecuteAs` | `internal/console/console.go:167-169`, `internal/console/console_chat.go:99-132` |
| Non-TTY input | Piped and redirected input uses `bufio.Scanner` line by line and emits no control sequences | `internal/console/console.go:129-162` |
| TTY input | Input directly from `*os.File` enters terminal raw mode and the line editor | `internal/console/console.go:117-124`, `internal/console/console_tty.go:29` |
| Layered pure logic | Completion, history, and editor state hold no terminal or engine dependency and can be called directly by tests | `internal/console/console_complete.go:190-317`, `internal/console/console_history.go:25-33`, `internal/console/console_line.go:28-35` |

## 2. Core Data Structures and Persistence

| Structure | Fields and limits | Behavior | Source |
| --- | --- | --- | --- |
| `Completion` | `Word`, `Start`, `Matches`, `CommonPrefix`, `Suggestion` | Describes the input range and result of one Tab completion | `internal/console/console_complete.go:190-201` |
| `History` | 128 entries by default, at most 4096 runes each | Blank lines and repeats of the last entry are skipped, overlong lines are truncated, and a cursor at the entry count means a fresh line | `internal/console/console_history.go:13-33` |
| `LineEditor` | `buf`, `caret`, `history` | The caret is a rune index and insertion stops at 4096 runes | `internal/console/console_line.go:28-35` |

History lives only in memory, is not written to disk at process exit, and does not change persistence namespaces such as `player_kv`

## 3. Command List and Parameters

| Command | Alias | Parameter Form | Behavior | Source |
| --- | --- | --- | --- | --- |
| `help` | `?` | `help [cmd]` | Lists all commands or the detailed parameters and valid values of one command; the local console shows every entry | `console.go:185-191`, `console.go:231-334` |
| `ping` | None | No parameters | Returns the liveness reply `ping_pong`, shared by the local and chat consoles | `console.go:216-217`, `console.go:385-387` |
| `online` | `list` | No parameters | Lists online players with UID, nickname, world, channel, and address | `console.go:402-416` |
| `give` | None | Legacy item, typed item, or typed character form | Grants items or characters and reports the resulting state | `console.go:590-740` |
| `tp` | None | `tp world/channel/list ...` | Resolves a world and switches world, channel, or both | `console.go:758-813` |
| `ls` | None | `ls <scene\|char\|item> [keyword] [page]` | Paginates scenes, characters, and items from static tables in the current console language (20 entries per page) | `console.go:442-527` |
| `account` | `acc` | `create` / `del` / `change` / `list` subcommands | Manages accounts and passwords | `console.go:876-958` |
| `photo` | None | `photo reset <uid\|all>` | Resets the photo wall daily upload quota | `console.go:341-359` |
| `photoreset` | None | `photoreset <uid\|all>` | Prepends `reset` and delegates to `cmdPhoto` | `console.go:214-215` |
| `tps` | `status` | No parameters | Prints sync TPS, tick time, packet rates, and runtime metrics | `console.go:389-400` |
| `debug` | None | `debug [on\|off]` | Toggles full packet logging when no argument is given | `console.go:361-380` |
| `language` | `lang` | `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | Shows or switches the console language, with the runtime value over the configuration | `console.go:848-867` |
| `op` / `deop` / `perm` | `perm` also has `perms`, `permissions` | See the permission-command entries | Grants and revokes administrators, shows permission help and the tree, and manages nodes and groups; see the permission document | `console.go:204-209`, `console_permission.go:62-538` |
| `quit` | `exit`, `stop` | No parameters | Returns the quit flag, and `Run` calls `onQuit` | `console.go:224-225` |

### 3.1 `give` typed forms

`give` keeps the legacy numeric item form and adds explicit item and character forms; `item` and `char` are recognized only in the second argument position, so numeric item IDs keep their old meaning

| Form | Behavior | Source |
| --- | --- | --- |
| `give <uid\|all> <item_id\|all> [amount]` | Legacy item form, still accepted without changes | `console.go:607-615` |
| `give <uid\|all> item <item_id\|all> [amount]` | Typed item form, routed to the same item parser and online/offline branches | `console.go:590-605`, `console.go:617-694` |
| `give <uid> char <char_id> [char_id...]` | Adds one or more characters to one account, with no amount argument | `console.go:590-605`, `console.go:696-740` |
| `give all char ...` | Rejected because character grants require one UID | `console.go:696-740` |

Character grants reuse `GrantCharacters` for account and character ID checks

| Item | Behavior | Source |
| --- | --- | --- |
| Account lookup | Rejects an unregistered UID before reading or writing the roster | `dispatch/server.go:186-205` |
| Character validation | Every ID must exist in the `Characters` table decoded from the external OFPD container, and any unknown ID rejects the whole request | `characters.go:465-481` |
| Owned characters | Skipped with level, max level, experience, star, skills, and outfit presets preserved | `characters.go:483-492` |
| Persistence | `saveCharacters` writes `roster_json` under the `characters` namespace without adding a storage key | `characters.go:408-422`, `characters.go:493-500` |
| Online target | No roster push goes to an online client, so added characters appear in the full 1006 roster on the next login | `characters.go:449-509`, `engine.go:1379-1406` |
| Summary output | One line reports added and skipped character IDs and notes the relogin requirement when something was added, with empty lists rendered through a localized placeholder | `console.go:696-740` |

Character IDs are deduplicated and processed in ascending order for stable writes and summaries; the command does not change the online session's client roster

### 3.2 Permission Command Entry Points

| Command | Parameter Form | Behavior | Source |
| --- | --- | --- | --- |
| `perm` | No parameters, `perm help` | Prints multiline permission help (`chatPermHelp`, filtered by the caller), identical to `help perm`; the local console shows every entry | `console_permission.go:99-120`, `console_permission.go:507-538` |
| `perm ls` | No parameters | Prints only the full permission tree without the group overview; chat requires `admin.perm` | `console_permission.go:99-120`, `console_permission.go:127-156` |
| `perm check` | `perm check [uid]` | Prints the direct-grants and groups sections (Permanent or remaining validity) before the effective-permission tree; the local console does not check its caller | `console_permission.go:161-209`, `console_permission_tree.go:164-174` |
| `perm node add` | `perm node add <uid> <node> [duration]` | Grants one node, optionally with a `d/h/m/s`-only duration, where omission or `forever` means no expiry | `console_permission.go:214-260`, `console_permission.go:410-429` |
| `perm node del\|remove` | `perm node del\|remove <uid> <node>` | Revokes one direct grant; `remove` equals `del` and accepts no duration | `console_permission.go:214-260` |
| `perm group add` / `perm group del\|remove` | `perm group add <uid> <group> [duration]`, `perm group del\|remove <uid> <group>` | Joins or leaves a group with an optional timed membership; `remove` equals `del` and leaving accepts no duration | `console_permission.go:340-387` |
| `perm group list\|show\|create\|delete` | Group management subcommands | Views the group overview and detail, creates a custom group, and deletes a custom group | `console_permission.go:267-303`, `console_permission_groups.go:19-77` |
| `perm group node add\|del` | `perm group node add\|del <group> <node>` | Adds or removes a group node, accepting no duration | `console_permission.go:308-335` |

Duration parsing reuses `game.ParseMuteDuration`, so units, repeated-unit, and overflow checks are shared with the mute command (`mute.go:73-122`, `console_permission.go:410-429`)

Tab completion: `perm ` offers `ls`, `check`, `node`, `group`, and `help`; `perm node ` offers `add`, `del`, and `remove`, and `perm node add <uid> ` (also the `del`/`remove` position) offers node IDs; after `perm group add|del|remove|show|create|delete` it offers group IDs, and after `perm group node add|del` it offers group IDs first and then node IDs (`console_complete.go:54`, `console_complete.go:92-114`, `console_complete.go:238-258`)

## 4. Protocol and Entry Point List

| Entry point | Trigger | Behavior | Source |
| --- | --- | --- | --- |
| `Run` | Any input | Prints the readiness banner once via `c.t("console_ready")`, then picks a path based on whether input is a terminal file | `internal/console/console.go:117-124` |
| `runLines` | Non-TTY | Scans each line into `Execute` and keeps the original output and quit callback | `internal/console/console.go:129-162` |
| `runRaw` | TTY with a successful `MakeRaw` | Drives the editor key by key and falls back to `runLines` when `MakeRaw` fails | `internal/console/console_tty.go:79-85` |
| `CompleteAt` | Tab | Builds command, `ls` type, or subcommand candidates from the word before the caret and matches prefixes | `internal/console/console_complete.go:203-284` |
| `CompleteAtWithGiveItems` | Tab after `give <uid> item ` | Appends common item IDs from `SearchItems` to the `all` candidate at the item position | `internal/console/console_complete.go:174-181`, `console.go:742-756` |
| `ApplyCompletion` | Tab | Adds a trailing space for one match, extends a shared prefix for several, and keeps only a suggestion when none match | `internal/console/console_complete.go:285-317` |
| `History.Up` / `History.Down` | Up and down arrows | Holds at the oldest or newest entry and restores the draft on return to a fresh line | `internal/console/console_history.go:74-107` |

## 5. Configuration Table Dependencies

The console reads no YAML configuration, and completion candidates come from the fixed word list plus the common item IDs appended at the `give <uid> item ` position (`internal/console/console_complete.go:131-165`, `console.go:742-756`)

The `give char` form validates character IDs against the `Characters` table decoded from the external OFPD container, and a missing container path leaves the table empty so every requested ID is rejected as unknown

The added `golang.org/x/term v0.48.0` direct dependency requires `golang.org/x/sys v0.50.0`, which matches the existing indirect version and caused no other module upgrade

## 6. Key Call Chains and State Machines

| Step | Input | Action | Source |
| --- | --- | --- | --- |
| 1 | Regular key | Decodes a UTF-8 rune, inserts it into the buffer, and redraws the whole line | `internal/console/console_tty.go:181-199`, `internal/console/console_line.go:98-115` |
| 2 | Tab | Generates candidates, applies completion, and shows a hint or nearest suggestion in the current language | `internal/console/console_tty.go:147-160` |
| 3 | Up and down arrows | Reads an escape sequence, switches the history entry, and redraws the whole line | `internal/console/console_tty.go:163-180`, `internal/console/console_tty.go:208-227` |
| 4 | Enter | Records history, submits `Execute`, prints output, and shows the prompt again | `internal/console/console_tty.go:161-177` |
| 5 | Redraw timing | Calls `draw()` once after each key event with no ticker, so no screen writes happen without a key | `internal/console/console_tty.go:100-199` |
| 6 | Ctrl+C, Ctrl+D, or context cancellation | Ends the loop and restores terminal mode, with Ctrl+C calling `onQuit` | `internal/console/console_tty.go:118-138` |

## 7. Concurrency, Lock Ordering, and Invariants

| Item | Description | Source |
| --- | --- | --- |
| Threads | Key reading runs in a separate goroutine while redraw and `Execute` stay on the `runRaw` goroutine, so editor state has no cross-goroutine access | `internal/console/console_tty.go:96-114` |
| Log interleaving | Logs are written to stderr by other goroutines and may push the prompt upward, with no timed recovery | `internal/console/console_tty.go:100-199` |
| Invariants | The readiness banner is printed once, the non-TTY path emits no ANSI, and blank lines are kept out of history | `internal/console/console.go:117-124`, `internal/console/console.go:129-162`, `internal/console/console_history.go:45-72` |
| Character writes | `GrantCharacters` checks the account before locking `invMu`, and the roster read, update, and save happen under that one lock | `characters.go:457-497` |

Fallback boundaries: `TERM=dumb` and Windows consoles where virtual terminal mode fails emit no clear-line or cursor sequences and switch to newline redraw, so input stays editable while older prompts remain on screen

A reader wrapped outside `*os.File` uses the line scanner path, Tab and arrow keys stay as plain bytes, and combining marks or East Asian wide runes may skew the caret column estimate

## 8. In-Game Chat Console

Friend lists always include a virtual friend with ID `1000000000`; reading the friend list or its card creates no player profile, delete and block requests return `StatusCode_BAD_REQ` with a localized notice, and the ID never enters the friend archive

A private message sent to that ID is handed to the command dispatcher by `Console.ExecuteAs`, and the output comes back under the virtual friend's name in segments (at most 200 runes and 8 messages, with a truncation notice beyond that); one command over 512 runes is rejected outright

`ChatCommandNode` maps each command line to a unified node, where an empty node means the command handler validates the caller itself (`internal/console/console_chat.go:53-92`)

| Command | Required node | Behavior |
| --- | --- | --- |
| `help` | `help` | Permission-filtered help, see the following text in this section |
| `ping` | `ping` | Returns the liveness reply; already granted by the default group, needing no extra grant |
| `online`, `list` | `admin.online` | Query online players |
| `ls` | `admin.ls` | Paginate static tables |
| `tps`, `status` | `admin.tps` | Query runtime status |
| `mute` | `admin.chat.mute` | Uses the engine's actor-checked mute entry |
| `unmute` | `admin.chat.unmute` | Uses the engine's actor-checked unmute entry |
| `give` | `admin.give` | Grant items or characters |
| `tp` | `admin.tp` | Teleport players |
| `account`, `acc` | `admin.account` | Manage accounts and passwords |
| `photo`, `photoreset` | `admin.photo` | Reset the photo wall upload quota |
| `op`, `deop` | `admin.op` | Grant or revoke the administrator node |
| `debug` | `admin.debug` | Toggle full packet logging |
| `perm`, `perms`, `permissions` | Special dispatch | `perm` skips the single-node gate and is checked per query, node, and group operation in its handler |
| `quit`, `exit`, `stop`, `language`, `lang` | Unavailable | Blocked at the mapping layer, so the chat console offers no server shutdown or local-config rewrite |

Self `perm` checks come from the default group's `perm.check`, checking others needs `admin.perm.check.all` or the dynamic `admin.perm.check.<uid>`, node and group edits check `admin.perm.node.*` and `admin.perm.group.*` respectively, and holding `admin.perm` or `admin` passes through ancestor inheritance (`console_permission.go:127-156`, `console_permission.go:176-186`)
In chat, `perm`, `perm help`, and `help perm` share the `chatPermHelp` filtered output, so the default group sees only `perm check` and `perm help`, and node and group lines appear only for callers holding their nodes; `perm ls` requires `admin.perm` and is denied without it (`console_permission.go:507-538`)

In chat, `help` and `help <cmd>` are filtered by the caller's actual permissions: without an argument only runnable commands are listed under `chat_help_title`, and with a topic only an authorized detail expands, while unauthorized and unknown topics both return the unknown-help hint (`console_chat.go:134-161`, `console_chat.go:30-46`)

Local-console `help` still shows every entry and is never filtered by any player's permissions (`console.go:231-334`)

Granting a parent covers every descendant, so granting `admin` covers all `admin.*` commands, granting `admin.chat` covers mute and unmute, and granting one leaf covers only its command

A missing grant replies with `chat_permission_denied`, a failed permission archive read replies with `chat_permission_error`, and an unavailable command replies with `chat_command_unavailable`, all rendered from the four-language tables (`internal/console/console_chat.go:105-120`)

On a console language switch, the startup entry injects the same runtime language handle into netx, dispatch, and game in turn, so in-game notices follow the current console language (`internal/game/messages.go:104-119`, `cmd/openfield/main.go:57-59`)

`cmdMute` and `cmdUnmute` switch to `MutePlayerAs` / `UnmutePlayerAs` for a non-zero actor, while the local console keeps the unchecked `MutePlayer` / `UnmutePlayer` (`mute.go:171-203`)

## 9. Permission Tree Rendering

`perm ls` renders only the full tree in registration order, without the group overview; each line carries the node ID, localized name, and localized description, multiple roots are printed line by line, and children use `├──`, `└──`, and `│` for depth (`console_permission_tree.go:76-89`, `console_permission.go:110-111`)

```text
Permission tree (22 nodes):
admin  Authorized administrator (Owns every node, including grants and revokes)
├── admin.perm  Permission management (Root of the permission-management subtree for node and group edits and full checks)
│   ├── admin.perm.node.add  Grant nodes (Grant a node to a player)
│   ├── admin.perm.node.del  Revoke nodes (Revoke a player's node)
│   ├── admin.perm.group.add  Add group members (Add a player to a group)
│   ├── admin.perm.group.del  Remove group members (Remove a player from a group)
│   └── admin.perm.check.all  Check any permissions (Check any player's permissions)
├── admin.chat  Chat administration (Root of the chat-console administration subtree)
│   ├── admin.chat.mute  Chat mute (Mute from the chat console)
│   └── admin.chat.unmute  Chat unmute (Unmute from the chat console)
├── admin.give  Grant items and characters (Grant items or characters)
├── admin.tp  Teleport players (Teleport players)
├── admin.account  Manage accounts (Manage accounts and passwords)
├── admin.photo  Reset photo quota (Reset the photo wall daily upload quota)
├── admin.debug  Toggle packet debugging (Toggle full packet logging)
├── admin.op  Grant and revoke administrators (Grant and revoke administrators)
├── admin.online  Query online players (Query online players)
├── admin.ls  Query static tables (Query static tables)
└── admin.tps  Query runtime status (Query runtime status)
help  Help (Help available to everyone)
ping  Ping (Connectivity check available to everyone)
perm.check  Check own permissions (Check your own permissions)
```

The group overview printed by `perm group list`:
```text
Permission groups (1 group):
default  Default group (3 nodes)
    ├── help  Help (Help available to everyone)
    ├── ping  Ping (Connectivity check available to everyone)
    └── perm.check  Check own permissions (Check your own permissions)
```

The `perm group list` overview is rendered by `permissionGroupsOverview`, with the default group first, the remaining groups sorted by ID, and each group's nodes indented beneath it (`console_permission_tree.go:282-301`, `console_permission_groups.go:92-114`)

`perm check <uid>` first prints the direct-grants and groups sections, each entry showing Permanent or a remaining validity computed at read time (non-zero `d`/`h`/`m`/`s` units only, expired entries never appear), then renders that player's effective permissions in the same tree shape, marks each line with one of four sources in brackets — `[Direct grant]`, `[Group grant (<group>)]`, `[Inherited from a parent]`, and `[Path only]` — and prunes unrelated branches (`console_permission_tree.go:91-184`, `console_permission_tree.go:303-341`)

Dynamic nodes (such as a granted `admin.perm.check.<uid>`) attach beneath the nearest registered ancestor, and multiple roots are still printed line by line (`console_permission_tree.go:124-138`, `console_permission_tree.go:269-280`)

```text
Effective permissions of uid=100002 (4):
Direct grants (1):
  admin.give  1h 30m remaining
Groups (1):
  default  Permanent
admin  Authorized administrator (Owns every node, including grants and revokes) [Path only]
└── admin.give  Grant items and characters (Grant items or characters) [Direct grant]
help  Help (Help available to everyone) [Group grant (default)]
ping  Ping (Connectivity check available to everyone) [Group grant (default)]
```

## 10. Related Tests and Acceptance Commands

Added `internal/console/console_complete_test.go`, `internal/console/console_history_test.go`, `internal/console/console_line_test.go`, `internal/console/console_ls_test.go`, and `internal/console/console_grant_char_test.go` cover candidate generation, `ls` pagination and language-specific search, prefix matching, language-specific suggestions, history paging boundaries, blank and overlong input, unified `give` parsing, `give char` validation, and single-language rendering

| Test function | Verification | Command |
| --- | --- | --- |
| `TestPermissionTreeRendering` | Registration order and branch indentation of the `perm ls` tree (without the group overview) | `go test ./internal/console/ -run TestPermissionTreeRendering -count=1` |
| `TestPermissionTreeLocalized` | The permission tree renders only the matching language in all four languages | `go test ./internal/console/ -run TestPermissionTreeLocalized -count=1` |
| `TestPermissionEffectiveTreeMarkers` | Direct, group, inherited, and path-only markers with branch pruning in the effective tree | `go test ./internal/console/ -run TestPermissionEffectiveTreeMarkers -count=1` |
| `TestPermissionDynamicCheckNodeDisplay` | Dynamic check-node attachment and rendering | `go test ./internal/console/ -run TestPermissionDynamicCheckNodeDisplay -count=1` |
| `TestPermissionGroupOverviewLocalized` | Group overview of `perm group list` rendering localized in all four languages | `go test ./internal/console/ -run TestPermissionGroupOverviewLocalized -count=1` |
| `TestChatCommandNodeMapping` | Chat command to new-node mapping and special dispatch | `go test ./internal/console/ -run TestChatCommandNodeMapping -count=1` |
| `TestExecuteAsDefaultGroupCommands` | `help`, `ping`, self `perm check`, and filtered `perm` help work without extra grants; `perm ls` is denied | `go test ./internal/console/ -run TestExecuteAsDefaultGroupCommands -count=1` |
| `TestExecuteAsPermissionGating` | Each chat command is allowed or denied by its node | `go test ./internal/console/ -run TestExecuteAsPermissionGating -count=1` |
| `TestPermCheckAuthorization` | Checking others needs check-all or the dynamic node, while self-checks use the default group | `go test ./internal/console/ -run TestPermCheckAuthorization -count=1` |
| `TestChatHelpFiltersByPermission` | Chat help lists only runnable entries, unknown topics stay unexpanded, and `perm`/`perm help`/`help perm` outputs match | `go test ./internal/console/ -run TestChatHelpFiltersByPermission -count=1` |
| `TestExecuteAsBlocksServerControlCommands` | Quit and language commands are blocked in chat | `go test ./internal/console/ -run TestExecuteAsBlocksServerControlCommands -count=1` |
| `TestExecuteAsLocalizedDenials` | Denial replies render in the current language | `go test ./internal/console/ -run TestExecuteAsLocalizedDenials -count=1` |
| `TestExecuteAsPermissionStorageFailure` | A permission-read failure replies with the error hint | `go test ./internal/console/ -run TestExecuteAsPermissionStorageFailure -count=1` |
| `TestExecuteAsEmptyLine` | An empty line produces no output and no error | `go test ./internal/console/ -run TestExecuteAsEmptyLine -count=1` |
| `TestConsolePermissionCommands` | Argument validation and round trips for `op` / `deop` / `perm` | `go test ./internal/console/ -run TestConsolePermissionCommands -count=1` |
| `TestConsolePermissionNodeCommands` | Argument validation for node add/remove including durations, the `remove` alias, the `1h1d1m1s` combination, rejection of `1y`/`1mo`, and expiry display in `perm check` | `go test ./internal/console/ -run TestConsolePermissionNodeCommands -count=1` |
| `TestConsolePermissionGroupCommands` | Round trips for group membership and group-definition commands | `go test ./internal/console/ -run TestConsolePermissionGroupCommands -count=1` |

| Command | Purpose |
| --- | --- |
| `go vet ./...` | Static checks across all packages |
| `go test -p=1 ./...` | Serial run of the full test suite |
| `$env:GOMEMLIMIT="2GiB"` | Caps the Go heap before tests |
