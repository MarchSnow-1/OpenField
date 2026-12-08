# Console Interaction and Line Editing

> Source files: `internal/console/console.go`, `internal/console/console_complete.go`, `internal/console/console_history.go`, `internal/console/console_line.go`, `internal/console/console_tty.go`, `internal/console/console_ansi_windows.go`, `internal/console/console_ansi_other.go`, `internal/console/i18n.go`
> Baseline commit: `d31ec23`
> Last verified: 2026-12-07

This page covers the console command list, unified `give` parameter semantics, interactions, and fallback boundaries; protocol and packet entry points stay in `docs/internal/netx-and-dispatch/dispatch-and-http_en-US.md`

## 1. Module Purpose and Responsibility Boundaries

| Responsibility | Behavior | Source |
| --- | --- | --- |
| Command dispatch | `Console.Execute` dispatches help, give, online, tp, ls, account, photo, tps, debug, language, and quit, where `ls` displays and searches static-table names in the current console language and output is rendered through `c.t` | `internal/console/console.go:135-171` |
| Non-TTY input | Piped and redirected input uses `bufio.Scanner` line by line and emits no control sequences | `internal/console/console.go:97-130` |
| TTY input | Input directly from `*os.File` enters terminal raw mode and the line editor | `internal/console/console.go:85-92`, `internal/console/console_tty.go:34-49` |
| Layered pure logic | Completion, history, and editor state hold no terminal or engine dependency and can be called directly by tests | `internal/console/console_complete.go:110-218`, `internal/console/console_history.go:25-33`, `internal/console/console_line.go:28-35` |

## 2. Core Data Structures and Persistence

| Structure | Fields and limits | Behavior | Source |
| --- | --- | --- | --- |
| `Completion` | `Word`, `Start`, `Matches`, `CommonPrefix`, `Suggestion` | Describes the input range and result of one Tab completion | `internal/console/console_complete.go:117-123` |
| `History` | 128 entries by default, at most 4096 runes each | Blank lines and repeats of the last entry are skipped, overlong lines are truncated, and a cursor at the entry count means a fresh line | `internal/console/console_history.go:13-33` |
| `LineEditor` | `buf`, `caret`, `history` | The caret is a rune index and insertion stops at 4096 runes | `internal/console/console_line.go:18-35` |

History lives only in memory, is not written to disk at process exit, and does not change persistence namespaces such as `player_kv`

## 3. Command List and Parameters

| Command | Alias | Parameter Form | Behavior | Source |
| --- | --- | --- | --- | --- |
| `help` | `?` | `help [cmd]` | Lists all commands or the detailed parameters and valid values of one command | `console.go:173-270` |
| `online` | `list` | No parameters | Lists online players with UID, nickname, world, channel, and address | `console.go:326-340` |
| `give` | None | Legacy item, typed item, or typed character form | Grants items or characters and reports the resulting state | `console.go:514-663` |
| `tp` | None | `tp world/channel/list ...` | Resolves a world and switches world, channel, or both | `console.go:681-767` |
| `ls` | None | `ls <scene\|char\|item> [keyword] [page]` | Paginates scenes, characters, and items from static tables in the current console language (20 entries per page) | `console.go:366-512` |
| `account` | `acc` | `create` / `del` / `change` / `list` subcommands | Manages accounts and passwords | `console.go:789-871` |
| `photo` | None | `photo reset <uid\|all>` | Resets the photo wall daily upload quota | `console.go:272-290` |
| `photoreset` | None | `photoreset <uid\|all>` | Prepends `reset` and delegates to `cmdPhoto` | `console.go:158-159` |
| `tps` | `status` | No parameters | Prints sync TPS, tick time, packet rates, and runtime metrics | `console.go:313-324` |
| `debug` | None | `debug [on\|off]` | Toggles full packet logging when no argument is given | `console.go:292-311` |
| `language` | `lang` | `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | Shows or switches the console language, with the runtime value over the configuration | `console.go:824-842` |
| `quit` | `exit`, `stop` | No parameters | Returns the quit flag, and `Run` calls `onQuit` | `console.go:166-167` |

### 3.1 `give` typed forms

`give` keeps the legacy numeric item form and adds explicit item and character forms; `item` and `char` are recognized only in the second argument position, so numeric item IDs keep their old meaning

| Form | Behavior | Source |
| --- | --- | --- |
| `give <uid\|all> <item_id\|all> [amount]` | Legacy item form, still accepted without changes | `console.go:531-539`, `console.go:541-615` |
| `give <uid\|all> item <item_id\|all> [amount]` | Typed item form, routed to the same item parser and online/offline branches | `console.go:514-529`, `console.go:541-615` |
| `give <uid> char <char_id> [char_id...]` | Adds one or more characters to one account, with no amount argument | `console.go:514-529`, `console.go:620-663` |
| `give all char ...` | Rejected with a dedicated localized hint because character grants require one UID | `console.go:621-623`, `i18n.go:246` |

Character grants reuse `GrantCharacters` for account and character ID checks

| Item | Behavior | Source |
| --- | --- | --- |
| Account lookup | Rejects an unregistered UID before reading or writing the roster | `dispatch/server.go:186-205` |
| Character validation | Every ID must exist in the `Characters` table decoded from the external OFPD container, and any unknown ID rejects the whole request | `characters.go:465-481` |
| Owned characters | Skipped with level, max level, experience, star, skills, and outfit presets preserved | `characters.go:483-492` |
| Persistence | `saveCharacters` writes `roster_json` under the `characters` namespace without adding a storage key | `characters.go:408-422`, `characters.go:493-500` |
| Online target | No roster push goes to an online client, so added characters appear in the full 1006 roster on the next login | `characters.go:449-509`, `engine.go:1379-1406` |
| Summary output | One line reports added and skipped character IDs and notes the relogin requirement when something was added, with empty lists rendered through a localized placeholder | `console.go:640-657`, `console.go:873-882`, `i18n.go:246-254` |

Character IDs are deduplicated and processed in ascending order for stable writes and summaries; the command does not change the online session's client roster

## 4. Protocol and Entry Point List

| Entry point | Trigger | Behavior | Source |
| --- | --- | --- | --- |
| `Run` | Any input | Prints the readiness banner once via `c.t("console_ready")`, then picks a path based on whether input is a terminal file | `internal/console/console.go:85-92` |
| `runLines` | Non-TTY | Scans each line into `Execute` and keeps the original output and quit callback | `internal/console/console.go:97-130` |
| `runRaw` | TTY with a successful `MakeRaw` | Drives the editor key by key and falls back to `runLines` when `MakeRaw` fails | `internal/console/console_tty.go:79-85` |
| `CompleteAt` | Tab | Builds command, `ls` type, or subcommand candidates from the word before the caret and matches prefixes | `internal/console/console_complete.go:130-185` |
| `CompleteAtWithGiveItems` | Tab after `give <uid> item ` | Appends common item IDs from `SearchItems` to the `all` candidate at the item position | `internal/console/console_complete.go:110-112`, `console.go:665-679` |
| `ApplyCompletion` | Tab | Adds a trailing space for one match, extends a shared prefix for several, and keeps only a suggestion when none match | `internal/console/console_complete.go:192-218` |
| `History.Up` / `History.Down` | Up and down arrows | Holds at the oldest or newest entry and restores the draft on return to a fresh line | `internal/console/console_history.go:74-107` |

## 5. Configuration Table Dependencies

The console reads no YAML configuration, and completion candidates come from the fixed `completionCatalog` word list plus the common item IDs appended at the `give <uid> item ` position (`internal/console/console_complete.go:39-52`, `console.go:665-679`)

The `give char` form validates character IDs against the `Characters` table decoded from the external OFPD container, and a missing container path leaves the table empty so every requested ID is rejected as unknown

The added `golang.org/x/term v0.48.0` direct dependency requires `golang.org/x/sys v0.50.0`, which matches the existing indirect version and caused no other module upgrade

## 6. Key Call Chains and State Machines

| Step | Input | Action | Source |
| --- | --- | --- | --- |
| 1 | Regular key | Decodes a UTF-8 rune, inserts it into the buffer, and redraws the whole line | `internal/console/console_tty.go:181-199`, `internal/console/console_line.go:98-114` |
| 2 | Tab | Generates candidates, applies completion, and shows a hint or nearest suggestion in the current language | `internal/console/console_tty.go:147-160`, `internal/console/i18n.go:284-286` |
| 3 | Up and down arrows | Reads an escape sequence, switches the history entry, and redraws the whole line | `internal/console/console_tty.go:163-180`, `internal/console/console_tty.go:208-227` |
| 4 | Enter | Records history, submits `Execute`, prints output, and shows the prompt again | `internal/console/console_tty.go:161-177` |
| 5 | Redraw timing | Calls `draw()` once after each key event with no ticker, so no screen writes happen without a key | `internal/console/console_tty.go:100-199` |
| 6 | Ctrl+C, Ctrl+D, or context cancellation | Ends the loop and restores terminal mode, with Ctrl+C calling `onQuit` | `internal/console/console_tty.go:118-138` |

## 7. Concurrency, Lock Ordering, and Invariants

| Item | Description | Source |
| --- | --- | --- |
| Threads | Key reading runs in a separate goroutine while redraw and `Execute` stay on the `runRaw` goroutine, so editor state has no cross-goroutine access | `internal/console/console_tty.go:96-114` |
| Log interleaving | Logs are written to stderr by other goroutines and may push the prompt upward, with no timed recovery | `internal/console/console_tty.go:100-199` |
| Invariants | The readiness banner is printed once, the non-TTY path emits no ANSI, and blank lines are kept out of history | `internal/console/console.go:85-92`, `internal/console/console.go:97-130`, `internal/console/console_history.go:45-72` |
| Character writes | `GrantCharacters` checks the account before locking `invMu`, and the roster read, update, and save happen under that one lock | `characters.go:457-497` |

Fallback boundaries: `TERM=dumb` and Windows consoles where virtual terminal mode fails emit no clear-line or cursor sequences and switch to newline redraw, so input stays editable while older prompts remain on screen

A reader wrapped outside `*os.File` uses the line scanner path, Tab and arrow keys stay as plain bytes, and combining marks or East Asian wide runes may skew the caret column estimate

## 8. Related Tests and Acceptance Commands

Added `internal/console/console_complete_test.go`, `internal/console/console_history_test.go`, `internal/console/console_line_test.go`, `internal/console/console_ls_test.go`, and `internal/console/console_grant_char_test.go` cover candidate generation, `ls` pagination and language-specific search, prefix matching, language-specific suggestions, history paging boundaries, blank and overlong input, unified `give` parsing, `give char` validation, and single-language rendering

| Command | Purpose |
| --- | --- |
| `go vet ./...` | Static checks across all packages |
| `go test -p=1 ./...` | Serial run of the full test suite |
| `$env:GOMEMLIMIT="2GiB"` | Caps the Go heap before tests |
