# Main Server Startup and Shutdown Messages

> Source files: `cmd/openfield/main.go`, `cmd/openfield/messages.go`
> Baseline commit: `04f2f6f`
> Last verified: 2026-12-10

## 1. Module Positioning

`cmd/openfield` is the main server entrypoint, and its startup banner, log directory, protocol data container versions, and shutdown notices are rendered from the four tables in `messages.go`
Operator-facing status lines follow `console.language` as a single language, while protocol parsing, storage connection, and permission bootstrap diagnostics stay in English

## 2. Message Tables and Alignment Constraints

| Key | Trigger | Description |
| --- | --- | --- |
| `logging_to` | `cmd/openfield/main.go:84` | Log file path |
| `starting` | `cmd/openfield/main.go:126` | Startup banner with the program version, opcode count, and table sizes |
| `shutting_down` | `cmd/openfield/main.go:179` | Shutdown notice after a quit signal, reading the switched runtime language |
| `stopped` | `cmd/openfield/main.go:181` | Stop notice after every service has exited, reading the switched runtime language |
| `container_info` | `cmd/openfield/main.go:212` | OFPD container path, target version, actual version, and producer |
| `unknown_value` | `cmd/openfield/messages.go:25` | Placeholder when the container records no version |
| `protocol_data_load_failed` | `cmd/openfield/main.go:207` | Guidance when protocol data is missing or unreadable |
| `container_unsupported` | `cmd/openfield/main.go:210` | Guidance when the container version does not match the target |

The Simplified Chinese, Traditional Chinese, Japanese, and English tables share one key set, and unit tests compare keys, non-empty entries, and placeholders one by one

## 3. Language, Fallback, and Runtime Synchronization

After loading configuration, `main` creates the shared `i18n.Runtime`, and startup notices render with the value present at creation
`netx.SetLanguageRuntime` and `dispatch.SetLanguageRuntime` receive the same instance, and readiness notices read it when they are actually printed
After updating the in-memory language, the console `language` command pushes it into that instance through the `SetLanguageListener` callback, so shutdown notices use the switched language (`internal/console/language_listener.go:15`, `cmd/openfield/main.go:172`)
Empty, whitespace, unsupported values, and legacy values such as `bilingual`, `both`, and `dual` fall back to `en-US`, with alias rules in `internal/i18n/i18n.go`
A version mismatch notice carries the actual container version and `protocoldata.ContainerFormat`, with the underlying English reason appended for troubleshooting

## 4. Content Kept in English

| Content | Basis |
| --- | --- |
| Configuration read and parse failures | `cmd/openfield/main.go:54` |
| Storage connection failure | `cmd/openfield/main.go:116` |
| Permission bootstrap failure | `cmd/openfield/main.go:122` |
| Abnormal service goroutine exit | `cmd/openfield/main.go:159` |
| Protocol descriptor and static table load failures | `cmd/openfield/main.go:215`, `cmd/openfield/main.go:219` |
| Log directory creation failure | `cmd/openfield/main.go:74` |

## 5. Associated Tests and Acceptance Commands

| Test Function | What It Verifies | Command |
| --- | --- | --- |
| `TestStartupMessagesAligned` | Matching keys, non-empty entries, and placeholders across all four tables | `go test ./cmd/openfield -run TestStartupMessagesAligned -count=1` |
| `TestStartupMessagesRenderLanguage` | The startup banner renders only the matching language in each mode | `go test ./cmd/openfield -run TestStartupMessagesRenderLanguage -count=1` |
| `TestStartupMessagesFallbackToEnglish` | Empty and unsupported values fall back to English | `go test ./cmd/openfield -run TestStartupMessagesFallbackToEnglish -count=1` |
| `TestContainerNoticesUseTargetAndActualVersions` | The mismatch notice carries the actual and target versions | `go test ./cmd/openfield -run TestContainerNoticesUseTargetAndActualVersions -count=1` |
| `TestUnknownValuePlaceholderFollowsLanguage` | The placeholder follows the language when the container has no version | `go test ./cmd/openfield -run TestUnknownValuePlaceholderFollowsLanguage -count=1` |
| `TestConsoleSwitchUpdatesShutdownMessages` | After a `lang` switch the runtime state and shutdown notices use the new language immediately, even when the save fails | `go test ./cmd/openfield -run TestConsoleSwitchUpdatesShutdownMessages -count=1` |
