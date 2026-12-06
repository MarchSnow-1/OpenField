# Console Internationalization

> Source files: `internal/console/console.go`, `internal/console/i18n.go`
> Baseline: `303bbe1`
> Last verified: 2026-12-07

## 1. Module Positioning

`internal/console` provides the interactive server command line, and all command output is rendered through the lookup tables in `internal/console/i18n.go`

Lookup decouples message text from command implementations, so command functions pass only keys and arguments while the current language decides the rendering

## 2. Message Tables and Alignment Constraints

| Fact | Source Evidence |
| --- | --- |
| The Chinese table `zhHansMessages` and the English table `enUSMessages` hold 144 entries each | `internal/console/i18n.go:99`, `internal/console/i18n.go:272` |
| Both tables share one key set, and a missing key fails a test | `internal/console/i18n_internal_test.go:22` |
| Format-verb sequences are compared entry by entry, so machine-parseable fields such as `uid=` are rendered per language | `internal/console/i18n_internal_test.go:16`, `internal/console/console_language_test.go:123` |
| `Console.t` renders in the current language and formats only the matching entry per call | `internal/console/console.go:72`, `internal/console/i18n.go:68` |
| The startup banner, help, usage, errors, and success receipts all come from the tables | `internal/console/console.go:81`, `internal/console/console.go:140-644` |

Adding or removing a message requires edits to both tables with matching keys and placeholders

## 3. Languages and Priority

| Language | Value | Output |
| --- | --- | --- |
| Chinese | `zh-Hans` | Chinese entries only |
| English | `en-US` | English entries only |

`ResolveLanguage` accepts case-insensitive aliases, maps common abbreviations to their languages, and falls back to `en-US` for an empty or unsupported value (`internal/console/i18n.go:33-42`)

`bilingual`, `both`, and `dual` are now unsupported values and fall back to `en-US` through `ResolveLanguage`

The language priority is the runtime `language` command > the `console.language` configuration > the `en-US` default

`NewWithLanguage` constructs the console from the configured value, and the server entry point passes `cfg.Console.Language` at `cmd/openfield/main.go:115`

`New` constructs the console with the `en-US` default for tests and callers that do not read configuration (`internal/console/console.go:56`)

Runtime language state is guarded by a read/write lock, so switching and concurrent command calls do not overwrite each other (`internal/console/i18n.go:79-94`)

## 4. `language` Command

| Form | Behavior |
| --- | --- |
| `language` | Prints usage hints and the current language |
| `language zh-Hans` | Switches to Chinese-only output |
| `language en-US` | Switches to English-only output |
| `language <other>` | Returns an unsupported-value hint and keeps the current language |

The command alias is `lang`, and its dispatch branch is added after `debug` without reordering existing cases (`internal/console/console.go:162`)

`help language` documents the values and the priority, and the root help list includes the command as well (`internal/console/console.go:258-264`)

Completion candidates reuse the same language constants: the first word includes `language` and `lang`, while the argument position offers `zh-Hans`/`en-US` (`internal/console/console_complete.go:35-53`)

## 5. Associated Tests and Acceptance Commands

| Test Function | What It Verifies | Command |
| --- | --- | --- |
| `TestI18nMessageKeysAligned` | Matching key sets, non-empty entries, and placeholder sequences | `go test ./internal/console -run TestI18nMessageKeysAligned -count=1` |
| `TestConfiguredLanguageSelectsOutput` | Output language of the same command under two initial values | `go test ./internal/console -run TestConfiguredLanguageSelectsOutput -count=1` |
| `TestRuntimeLanguageOverridesConfiguredValue` | Runtime command overriding the configured initial value | `go test ./internal/console -run TestRuntimeLanguageOverridesConfiguredValue -count=1` |
| `TestLanguageSwitchAppliesToEveryCommandFamily` | Consistent output language across command families after a switch | `go test ./internal/console -run TestLanguageSwitchAppliesToEveryCommandFamily -count=1` |
| `TestEmptyAndUnsupportedLanguageFallback` | Safe fallback for empty and unsupported values | `go test ./internal/console -run TestEmptyAndUnsupportedLanguageFallback -count=1` |
| `TestResolveLanguageFallback` | `bilingual` and similar values fall back to `en-US` | `go test ./internal/console -run TestResolveLanguageFallback -count=1` |
| `TestCompletionLanguageCommandAndValues` | `language`/`lang` command names and language argument completion | `go test ./internal/console -run TestCompletionLanguageCommandAndValues -count=1` |
| `TestScenesOutputFollowsLanguage` | `scenes` titles, column headers, and empty results following the current language | `go test ./internal/console -run TestScenesOutputFollowsLanguage -count=1` |
| `TestConsoleLanguageDefault` | Configuration default set to `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |

See `docs/internal/config-and-store/config_en-US.md` for configuration details and `docs/internal/netx-and-dispatch/dispatch-and-http_en-US.md` for command entry points
