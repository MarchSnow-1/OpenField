# Console Internationalization

> Source files: `internal/console/console.go`, `internal/console/i18n.go`, `internal/console/console_permission.go`, `internal/config/config_save.go`
> Baseline commit: `b1de720`
> Last verified: 2026-12-07

## 1. Module Positioning

`internal/console` provides the interactive server command line, and all command output is rendered through the lookup tables in `internal/console/i18n.go`

Lookup decouples message text from command implementations, so command functions pass only keys and arguments while the current language decides the rendering

`Console` hands language persistence to its caller through an optional callback, and the package itself does not read or write configuration files directly

## 2. Message Tables and Alignment Constraints

| Fact | Source Evidence |
| --- | --- |
| The Simplified Chinese table `zhHansMessages`, the Traditional Chinese table `zhHantMessages`, the Japanese table `jaJPMessages`, and the English table `enUSMessages` hold 220 entries each | `internal/console/i18n.go:115`, `internal/console/i18n_zh_hant.go:8`, `internal/console/i18n_ja_jp.go:8`, `internal/console/i18n.go:364` |
| All four tables share one key set, and a missing key fails a test | `internal/console/i18n_internal_test.go:22` |
| Format-verb sequences are compared entry by entry, so machine-parseable fields such as `uid=` are rendered per language | `internal/console/i18n_internal_test.go:16`, `internal/console/console_language_test.go:129` |
| `Console.t` renders in the current language and formats only the matching entry per call | `internal/console/console.go:106`, `internal/console/i18n.go:68` |
| The startup banner, help, usage, errors, `ls` pagination, `give char` summaries, permission and mute receipts, and node names all come from the tables | `internal/console/console.go:115`, `internal/console/console.go:210-920`, `internal/console/console_permission.go:197-207`, `internal/console/console_moderation.go:21-67` |
| Successful and failed persistence use separate keys, and both keys keep identical placeholders across the four tables | `internal/console/i18n.go:123-124`, `internal/console/i18n.go:372-373` |
| A switch updates the in-memory state and fires the notification callback before the config write-back, so the main program can synchronize the runtime language | `internal/console/console.go:833-843`, `internal/console/language_listener.go:15` |

Adding or removing a message requires edits to all four tables with matching keys and placeholders

## 3. Languages and Priority

| Language | Value | Output |
| --- | --- | --- |
| Simplified Chinese | `zh-Hans` | Simplified Chinese entries only |
| Traditional Chinese | `zh-Hant` | Traditional Chinese entries only |
| Japanese | `ja-JP` | Japanese entries only |
| English | `en-US` | English entries only |

`ResolveLanguage` accepts case-insensitive official values, and `zh-Hant` and `ja-JP` are recognized only in hyphenated form; aliases such as `zh-TW`, `zh_TW`, `tw`, `cht`, `ja`, `jp`, and `ja_jp` are unsupported and fall back to `en-US` along with empty and other unknown values (`internal/console/i18n.go:48`)

`bilingual`, `both`, and `dual` are now unsupported values and fall back to `en-US` through `ResolveLanguage`

The language priority is the runtime `language` command > the `console.language` configuration > the `en-US` default

`NewWithLanguage` constructs the console from the configured value, while the server entry point calls `NewWithLanguageAndPermissions` with `cfg.Console.Language` and the permission manager at `cmd/openfield/main.go:171`

`New` constructs the console with the `en-US` default for tests and callers that do not read configuration (`internal/console/console.go:70`)

Runtime language state is guarded by a read/write lock, so switching and concurrent command calls do not overwrite each other (`internal/console/i18n.go:79`)

The server entry point then injects a write-back function through `SetLanguageSaver`, targeting the `-config` file actually used for this start (`cmd/openfield/main.go:173-175`)

The server entry point also pushes each switch into the shared `i18n.Runtime` through `SetLanguageListener`, and `Language()` returns the current session language, so shutdown and readiness notices follow the new value immediately (`internal/console/language_listener.go:15`, `cmd/openfield/main.go:172`)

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

The command alias is `lang`, and its dispatch branch is added after `debug` without reordering existing cases (`internal/console/console.go:209`)

`help language` documents the values, write-back behavior, and priority, and the root help list includes the command as well (`internal/console/console.go:292-316`)

Completion candidates reuse the same language constants: the first word includes `language` and `lang`, while the argument position offers `zh-Hans`/`zh-Hant`/`ja-JP`/`en-US` (`internal/console/console_complete.go:43`, `internal/console/console_complete.go:59`)

`cmdLanguage` normalizes and updates the in-memory language first, then reads the optional saver; with a nil saver it keeps the original switch receipt for callers that do not read configuration

When the saver returns an error, the language just switched to is retained, the `language_save_failed` message carries the new language and the original error, the command returns `quit=false`, and the console keeps reading input (`internal/console/console.go:825-843`)

## 5. Associated Tests and Acceptance Commands

| Test Function | What It Verifies | Command |
| --- | --- | --- |
| `TestI18nMessageKeysAligned` | Matching key sets, non-empty entries, and placeholder sequences across all four tables | `go test ./internal/console -run TestI18nMessageKeysAligned -count=1` |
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
