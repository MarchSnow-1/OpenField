# Console Internationalization

> Source files: `internal/console/console.go`, `internal/console/console_chat.go`, `internal/console/i18n.go`, `internal/console/i18n_zh_hant.go`, `internal/console/i18n_ja_jp.go`, `internal/console/i18n_permission.go`, `internal/console/console_permission.go`, `internal/console/console_permission_tree.go`, `internal/console/console_permission_groups.go`, `internal/game/messages.go`, `internal/config/config_save.go`
> Baseline commit: `99683af` (current working tree)
> Last verified: 2026-12-11

## 1. Module Positioning

`internal/console` provides the interactive server command line, and all command output is rendered through the lookup tables in `internal/console/i18n.go`

Lookup decouples message text from command implementations, so command functions pass only keys and arguments while the current language decides the rendering

`Console` hands language persistence to its caller through an optional callback, and the package itself does not read or write configuration files directly

## 2. Message Tables and Alignment Constraints

| Fact | Source Evidence |
| --- | --- |
| The Simplified Chinese table `zhHansMessages`, the Traditional Chinese table `zhHantMessages`, the Japanese table `jaJPMessages`, and the English table `enUSMessages` currently hold 318 entries each (`aligned entries: zh=318 hant=318 ja=318 en=318`); the permission keys are registered centrally in the four permission tables of `i18n_permission.go` and merged into the four main tables by `init()` through `mergeMessages`; the `perm` help layout removed `help_perm_tree` and added `help_perm_ls` and `help_perm_help`, `perm_usage` is now `Usage: perm <ls|check|node|group|help>`, and the `help_perm` root line now mentions both `perm ls` and `perm check`; `perm check` added the four keys `perm_check_direct_header`, `perm_check_entry_line`, `perm_expiry_permanent`, and `perm_expiry_remaining` and removed `perm_granted_groups`, and 34 obsolete intermediate keys have been removed from the four tables | `internal/console/i18n.go:115`, `internal/console/i18n_zh_hant.go:8`, `internal/console/i18n_ja_jp.go:8`, `internal/console/i18n.go:361`, `internal/console/i18n_permission.go:8-22`, `internal/console/i18n_permission.go:24`, `internal/console/i18n_permission.go:512-521`, `internal/console/i18n_internal_test.go:115` |
| All four tables share one key set, and a missing key fails a test | `internal/console/i18n_internal_test.go:22` |
| Format-verb sequences are compared entry by entry, so machine-parseable fields such as `uid=` are rendered per language | `internal/console/i18n_internal_test.go:16` |
| `Console.t` renders in the current language and formats only the matching entry per call | `internal/console/console.go:108-110`, `internal/console/i18n.go:68-90` |
| The startup banner, help, usage, errors, `ls` pagination, `give char` summaries, permission and mute receipts, node names and descriptions, and permission-tree line templates all come from the tables | `internal/console/console.go:117-124`, `internal/console/console.go:176-229`, `internal/console/console.go:231-334` |
| The in-game chat console uses the `chat_permission_denied`, `chat_permission_error`, and `chat_command_unavailable` keys for denials, permission-read failures, and unavailable commands | `internal/console/console_chat.go:105-120` |
| The permission tree uses the `perm_tree_line` and `perm_tree_grant_line` row templates, `perm_desc_*` for descriptions, and `perm_grant_*` for grant sources (including the group source `perm_grant_group`); the direct-grants and groups sections of `perm check` use `perm_check_direct_header`, `perm_check_entry_line`, and `perm_group_header`, each entry's validity uses `perm_expiry_permanent` or `perm_expiry_remaining`, and the old key `perm_granted_groups` is removed | `internal/console/console_permission_tree.go:186-198`, `internal/console/console_permission_tree.go:98-123`, `internal/console/console_permission_tree.go:164-174`, `internal/console/console_permission_tree.go:303-341` |
| Node names and descriptions look up `perm_node_*` / `perm_desc_*` built from the node ID, dynamic check nodes use `perm_node_dynamic` / `perm_desc_dynamic`, and a missing description falls back to `perm_desc_missing` | `internal/console/console_permission.go:434-443`, `internal/console/console_permission.go:448-457` |
| Node edits and timed receipts use `perm_node_add_ok`, `perm_node_add_ok_until`, `perm_node_del_ok`, and their failure keys, with `perm_duration_invalid` for an invalid duration; the `perm` help layout uses `help_perm_usage`, `help_perm_ls`, `help_perm_check`, `help_perm_node_add`, `help_perm_node_del`, `help_perm_group_add`, `help_perm_group_del`, `help_perm_group_view`, and `help_perm_help`, the root line `help_perm` mentions both `perm ls` and `perm check`, and the old key `help_perm_tree` is removed | `internal/console/console_permission.go:214-260` |
| The group overview, detail, and edits use `perm_group_header`, `perm_group_line`, `perm_group_nodes_header`, `perm_group_default`, and the `perm_group_*` usage and failure keys | `internal/console/console_permission_tree.go:282-301`, `internal/console/console_permission_groups.go:19-90` |
| The chat help title uses `chat_help_title`, and `ping` help and replies use `help_ping`, `help_ping_usage`, `help_ping_desc`, and `ping_pong` | `internal/console/console_chat.go:141`, `internal/console/console.go:317-333`, `internal/console/console.go:385-387` |
| Successful and failed persistence use separate keys, and both keys keep identical placeholders across the four tables | `internal/console/i18n.go:123-124`, `internal/console/i18n.go:369-370` |
| A switch updates the in-memory state and fires the notification callback before the config write-back, so the main program can synchronize the runtime language | `internal/console/console.go:848-867`, `internal/console/language_listener.go:15` |
| The startup entry injects the same runtime language handle into netx, dispatch, and game, so in-game notices follow console switches in the same pattern as the first two | `internal/game/messages.go:104-119`, `cmd/openfield/main.go:57-59` |

Adding or removing a message requires edits to all four tables with matching keys and placeholders, and a new key already referenced by code but missing from the tables surfaces through the alignment test and through output falling back to the key name

## 3. Languages and Priority

| Language | Value | Output |
| --- | --- | --- |
| Simplified Chinese | `zh-Hans` | Simplified Chinese entries only |
| Traditional Chinese | `zh-Hant` | Traditional Chinese entries only |
| Japanese | `ja-JP` | Japanese entries only |
| English | `en-US` | English entries only |

`ResolveLanguage` accepts case-insensitive official values, and `zh-Hant` and `ja-JP` are recognized only in hyphenated form; aliases such as `zh-TW`, `zh_TW`, `tw`, `cht`, `ja`, `jp`, and `ja_jp` are unsupported and fall back to `en-US` along with empty and other unknown values (`internal/console/i18n.go:48-50`)

`bilingual`, `both`, and `dual` are now unsupported values and fall back to `en-US` through `ResolveLanguage`

The language priority is the runtime `language` command > the `console.language` configuration > the `en-US` default

`NewWithLanguage` constructs the console from the configured value, while the server entry point calls `NewWithLanguageAndPermissions` with `cfg.Console.Language` and the permission manager at `cmd/openfield/main.go:172`

`New` constructs the console with the `en-US` default for tests and callers that do not read configuration (`internal/console/console.go:72-74`)

Runtime language state is guarded by a read/write lock, so switching and concurrent command calls do not overwrite each other (`internal/console/i18n.go:95-110`)

The server entry point then injects a write-back function through `SetLanguageSaver`, targeting the `-config` file actually used for this start (`cmd/openfield/main.go:178-180`)

The server entry point also pushes each switch into the shared `i18n.Runtime` through `SetLanguageListener`, and `Language()` returns the current session language, so shutdown and readiness notices follow the new value immediately (`internal/console/language_listener.go:15`, `internal/console/language_listener.go:42`, `cmd/openfield/main.go:173`)

The same runtime handle is also injected through `game.SetLanguageRuntime`, so chat-console and in-game notice messages render in the language switched to on the console (`internal/game/messages.go:107-119`, `cmd/openfield/main.go:59`)

A successful write applies the new language to both the current session and the next start, while a failed write keeps the new language in the current session and prints a warning with the cause

File reading, node completion, comment preservation, and temporary-file renaming are handled by `config.SaveConsoleLanguage`, with details in `docs/internal/config-and-store/config_en-US.md`

## 4. `language` Command

| Form | Behavior |
| --- | --- |
| `language` | Prints usage hints and the current language |
| `language zh-Hans` | Switches to Simplified Chinese-only output and attempts to write back the configuration |
| `language zh-Hant` | Switches to Traditional Chinese-only output and attempts to write back the configuration |
| `language ja-JP` | Switches to Japanese-only output and attempts to write back the configuration |
| `language en-US` | Switches to English-only output and attempts to write back the configuration |
| `language <other>` | Returns an unsupported-value hint, keeps the current language, and does not invoke the saver |

The command alias is `lang`, and its dispatch branch is added after `debug` without reordering existing cases (`internal/console/console.go:222-223`)

`help language` documents the values, write-back behavior, and priority, and the root help list includes the command as well (`internal/console/console.go:305-309`)

Completion candidates reuse the same language constants: the first word includes `language` and `lang`, while the argument position offers `zh-Hans`/`zh-Hant`/`ja-JP`/`en-US` (`internal/console/console_complete.go:131-165`)

`cmdLanguage` normalizes and updates the in-memory language first, then reads the optional saver; with a nil saver it keeps the original switch receipt for callers that do not read configuration

When the saver returns an error, the language just switched to is retained, the `language_save_failed` message carries the new language and the original error, the command returns `quit=false`, and the console keeps reading input (`internal/console/console.go:848-867`)

## 5. Associated Tests and Acceptance Commands

| Test Function | What It Verifies | Command |
| --- | --- | --- |
| `TestI18nMessageKeysAligned` | Matching key sets, non-empty entries, and placeholder sequences across all four tables, with all four counts logged | `go test ./internal/console -run TestI18nMessageKeysAligned -count=1 -v` |
| `TestConfiguredLanguageSelectsOutput` | Output language of the same command under all supported initial values | `go test ./internal/console -run TestConfiguredLanguageSelectsOutput -count=1` |
| `TestRuntimeLanguageOverridesConfiguredValue` | Runtime command overriding the configured initial value | `go test ./internal/console -run TestRuntimeLanguageOverridesConfiguredValue -count=1` |
| `TestLanguageSwitchInvokesSaverWithNormalizedValue` | The saver receives the normalized language and the successful receipt is returned | `go test ./internal/console -run TestLanguageSwitchInvokesSaverWithNormalizedValue -count=1` |
| `TestLanguageSaveFailureKeepsSessionLanguage` | The in-memory language is switched and the warning carries the cause after a save failure | `go test ./internal/console -run TestLanguageSaveFailureKeepsSessionLanguage -count=1` |
| `TestLanguageSwitchAppliesToEveryCommandFamily` | Consistent output language across command families after a switch | `go test ./internal/console -run TestLanguageSwitchAppliesToEveryCommandFamily -count=1` |
| `TestEmptyAndUnsupportedLanguageFallback` | Safe fallback for empty and unsupported values | `go test ./internal/console -run TestEmptyAndUnsupportedLanguageFallback -count=1` |
| `TestResolveLanguageFallback` | `bilingual` and similar values fall back to `en-US` | `go test ./internal/console -run TestResolveLanguageFallback -count=1` |
| `TestConsoleGiveCharRendersOneLanguage` | `give char` renders only the matching language in each supported mode | `go test ./internal/console -run TestConsoleGiveCharRendersOneLanguage -count=1` |
| `TestCompletionLanguageCommandAndValues` | `language`/`lang` command names and language argument completion | `go test ./internal/console -run TestCompletionLanguageCommandAndValues -count=1` |
| `TestScenesOutputFollowsLanguage` | `ls scene` titles, column headers, and empty results following the current language | `go test ./internal/console -run TestScenesOutputFollowsLanguage -count=1` |
| `TestLanguageListenerReceivesNormalizedSwitch` | A valid switch notifies the normalized language, an unsupported argument does not, and `Language()` returns the current language | `go test ./internal/console -run TestLanguageListenerReceivesNormalizedSwitch -count=1` |
| `TestLanguageListenerFiresBeforeSaveFailure` | The callback still receives the new language when the write-back fails | `go test ./internal/console -run TestLanguageListenerFiresBeforeSaveFailure -count=1` |
| `TestSaveConsoleLanguagePreservesExistingDocument` | Write-back keeps comments, other fields, and top-level order | `go test ./internal/config -run TestSaveConsoleLanguagePreservesExistingDocument -count=1` |
| `TestConsoleLanguageDefault` | Configuration default set to `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |

See `docs/internal/config-and-store/config_en-US.md` for configuration details and `docs/internal/netx-and-dispatch/dispatch-and-http_en-US.md` for command entry points
