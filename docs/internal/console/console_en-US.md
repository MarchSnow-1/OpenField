# Console Interaction and Line Editing

> Source files: `internal/console/console.go`, `internal/console/console_complete.go`, `internal/console/console_history.go`, `internal/console/console_line.go`, `internal/console/console_tty.go`, `internal/console/console_ansi_windows.go`, `internal/console/console_ansi_other.go`
> Baseline commit: `303bbe1`
> Last verified: 2026-12-07

This page covers only the new interactions and their fallback boundaries, while the command list and parameter semantics stay in section 3.3 of `docs/internal/netx-and-dispatch/dispatch-and-http_en-US.md`

## 1. Module Purpose and Responsibility Boundaries

| Responsibility | Behavior | Source |
| --- | --- | --- |
| Command dispatch | The `Console.Execute` signature and all `cmd*` output text remain unchanged | `internal/console/console.go:131-169` |
| Non-TTY input | Piped and redirected input still uses `bufio.Scanner` line by line and emits no control sequences | `internal/console/console.go:93-126` |
| TTY input | Input directly from `*os.File` enters terminal raw mode and the line editor | `internal/console/console.go:81-88`, `internal/console/console_tty.go:34-49` |
| Layered pure logic | Completion, history, and editor state hold no terminal or engine dependency and can be called directly by tests | `internal/console/console_complete.go:112-121`, `internal/console/console_history.go:25-33`, `internal/console/console_line.go:28-35` |

## 2. Core Data Structures and Persistence

| Structure | Fields and limits | Behavior | Source |
| --- | --- | --- | --- |
| `Completion` | `Word`, `Start`, `Matches`, `CommonPrefix`, `Suggestion` | Describes the input range and result of one Tab completion | `internal/console/console_complete.go:112-121` |
| `History` | 128 entries by default, at most 4096 runes each | Blank lines and repeats of the last entry are skipped, overlong lines are truncated, and a cursor at the entry count means a fresh line | `internal/console/console_history.go:13-33` |
| `LineEditor` | `buf`, `caret`, `history` | The caret is a rune index and insertion stops at 4096 runes | `internal/console/console_line.go:18-35` |

History lives only in memory, is not written to disk at process exit, and does not change persistence namespaces such as `player_kv`

## 3. Protocol and Entry Point List

| Entry point | Trigger | Behavior | Source |
| --- | --- | --- | --- |
| `Run` | Any input | Prints the readiness banner once via `c.t("console_ready")`, then picks a path based on whether input is a terminal file | `internal/console/console.go:81-88` |
| `runLines` | Non-TTY | Scans each line into `Execute` and keeps the original output and quit callback | `internal/console/console.go:93-126` |
| `runRaw` | TTY with a successful `MakeRaw` | Drives the editor key by key and falls back to `runLines` when `MakeRaw` fails | `internal/console/console_tty.go:70-76` |
| `CompleteAtLocalized` | Tab | Appends the localized items category, then builds candidates from the word before the caret and matches prefixes | `internal/console/console_complete.go:103-110` |
| `ApplyCompletion` | Tab | Adds a trailing space for one match, extends a shared prefix for several, and keeps only a suggestion when none match | `internal/console/console_complete.go:179-210` |
| `History.Up` / `History.Down` | Up and down arrows | Holds at the oldest or newest entry and restores the draft on return to a fresh line | `internal/console/console_history.go:74-107` |

## 4. Configuration Table Dependencies

This interaction reads no YAML configuration and touches no static table, since completion candidates come from the fixed `completionCatalog` word list, the `LangZhHans`/`LangEnUS` constants from `internal/i18n`, and the localized `complete_item_keyword`

The added `golang.org/x/term v0.48.0` direct dependency requires `golang.org/x/sys v0.50.0`, which matches the existing indirect version and caused no other module upgrade

## 5. Key Call Chains and State Machines

| Step | Input | Action | Source |
| --- | --- | --- | --- |
| 1 | Regular key | Decodes a UTF-8 rune, inserts it into the buffer, and redraws the whole line | `internal/console/console_tty.go:181-199`, `internal/console/console_line.go:98-114` |
| 2 | Tab | Generates candidates, applies completion, and shows a hint or nearest suggestion in the current language | `internal/console/console_tty.go:132-141`, `internal/console/i18n.go:436-439` |
| 3 | Up and down arrows | Reads an escape sequence, switches the history entry, and redraws the whole line | `internal/console/console_tty.go:163-180`, `internal/console/console_tty.go:208-227` |
| 4 | Enter | Records history, submits `Execute`, prints output, and shows the prompt again | `internal/console/console_tty.go:142-158` |
| 5 | Redraw timing | Calls `draw()` once after each key event with no ticker, so no screen writes happen without a key | `internal/console/console_tty.go:100-199` |
| 6 | Ctrl+C, Ctrl+D, or context cancellation | Ends the loop and restores terminal mode, with Ctrl+C calling `onQuit` | `internal/console/console_tty.go:103-129` |

## 6. Concurrency, Lock Ordering, and Invariants

| Item | Description | Source |
| --- | --- | --- |
| Threads | Key reading runs in a separate goroutine while redraw and `Execute` stay on the `runRaw` goroutine, so editor state has no cross-goroutine access | `internal/console/console_tty.go:86-107` |
| Log interleaving | Logs are written to stderr by other goroutines and may push the prompt upward, with no timed recovery | `internal/console/console_tty.go:100-199` |
| Invariants | The readiness banner is printed once, the non-TTY path emits no ANSI, and blank lines are kept out of history | `internal/console/console.go:81-88`, `internal/console/console.go:93-126`, `internal/console/console_history.go:45-72` |

Fallback boundaries: `TERM=dumb` and Windows consoles where virtual terminal mode fails emit no clear-line or cursor sequences and switch to newline redraw, so input stays editable while older prompts remain on screen

A reader wrapped outside `*os.File` uses the line scanner path, Tab and arrow keys stay as plain bytes, and combining marks or East Asian wide runes may skew the caret column estimate

## 7. Related Tests and Acceptance Commands

Added `internal/console/console_complete_test.go`, `internal/console/console_history_test.go`, and `internal/console/console_line_test.go` cover candidate generation, prefix matching, `language` command and language argument completion, bilingual `scenes` titles and empty results, language-specific suggestions, history paging boundaries, blank and overlong input, and render fallback

| Command | Purpose |
| --- | --- |
| `go vet ./...` | Static checks across all packages |
| `go test -p=1 ./...` | Serial run of the full test suite |
| `$env:GOMEMLIMIT="2GiB"` | Caps the Go heap before tests |
