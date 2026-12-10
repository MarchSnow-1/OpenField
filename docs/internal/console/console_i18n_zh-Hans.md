# 控制台国际化

> 覆盖源码：`internal/console/console.go`、`internal/console/i18n.go`、`internal/console/console_permission.go`、`internal/config/config_save.go`
> 核对基线：`b1de720`
> 最后核对：2026-12-07

## 1. 模块定位

`internal/console` 提供交互式服务端命令行，命令输出文案统一经 `internal/console/i18n.go` 查表渲染

查表把文案与命令实现解耦，命令函数只传键名与参数，渲染由当前语言决定

`Console` 通过可选回调把语言切换交给调用方持久化，包本身不直接读写配置文件

## 2. 文案表与对齐约束

| 事实 | 源码依据 |
| --- | --- |
| 简体中文表 `zhHansMessages`、繁体中文表 `zhHantMessages`、日文表 `jaJPMessages` 与英文表 `enUSMessages` 各有 220 条 | `internal/console/i18n.go:115`、`internal/console/i18n_zh_hant.go:8`、`internal/console/i18n_ja_jp.go:8`、`internal/console/i18n.go:364` |
| 四张表共用同一套键名，缺失键在单测中报错 | `internal/console/i18n_internal_test.go:22` |
| 四语条目的格式占位符序列逐一比对，`uid=` 等机器可解析字段按语言各自渲染 | `internal/console/i18n_internal_test.go:16`、`internal/console/console_language_test.go:129` |
| `Console.t` 按当前语言渲染，每次调用只格式化对应一侧 | `internal/console/console.go:106`、`internal/console/i18n.go:68` |
| 启动横幅、帮助、用法、错误、`ls` 分页、`give char` 汇总、权限与禁言回执及节点名均来自查表 | `internal/console/console.go:115`、`internal/console/console.go:210-920`、`internal/console/console_permission.go:197-207`、`internal/console/console_moderation.go:21-67` |
| 语言写回成功与失败分别使用独立键，两键在四张表中保持相同占位符 | `internal/console/i18n.go:123-124`、`internal/console/i18n.go:372-373` |
| 切换语言后先更新内存状态并触发通知回调，再写回配置，主程序据此同步运行时语言 | `internal/console/console.go:833-843`、`internal/console/language_listener.go:15` |

新增或删除文案时必须同时修改四张表，并保持键名与占位符一致

## 3. 语言与优先级

| 语言 | 取值 | 输出 |
| --- | --- | --- |
| 简体中文 | `zh-Hans` | 仅简体中文条目 |
| 繁体中文 | `zh-Hant` | 仅繁体中文条目 |
| 日文 | `ja-JP` | 仅日文条目 |
| 英文 | `en-US` | 仅英文条目 |

`ResolveLanguage` 接受大小写不敏感的正式值，`zh-Hant` 与 `ja-JP` 仅按连字符形式解析；`zh-TW`、`zh_TW`、`tw`、`cht`、`ja`、`jp`、`ja_jp` 等别名不支持，与空串及其他未支持值一同回落到 `en-US`（`internal/console/i18n.go:48`）

`bilingual`、`both`、`dual` 现在都属于未支持值，由 `ResolveLanguage` 回落到 `en-US`

语言选择优先级为运行时 `language` 命令 > 配置文件 `console.language` > 默认值 `en-US`

`NewWithLanguage` 按配置值构造控制台，服务端入口在 `cmd/openfield/main.go:171` 调用 `NewWithLanguageAndPermissions` 并同时传入 `cfg.Console.Language` 与权限管理器

`New` 按默认的 `en-US` 构造控制台，供不读取配置的测试与调用方使用（`internal/console/console.go:70`）

运行时语言状态由读写锁保护，切换与并发命令调用不会相互覆盖（`internal/console/i18n.go:79`）

服务端入口随后通过 `SetLanguageSaver` 注入写回函数，目标路径是本次启动实际使用的 `-config` 文件（`cmd/openfield/main.go:173-175`）

服务端入口同时通过 `SetLanguageListener` 把切换写入共享的 `i18n.Runtime`，`Language()` 返回当前会话语言，关服与就绪提示因此立即跟随新取值（`internal/console/language_listener.go:15`、`cmd/openfield/main.go:172`）

写回成功时新语言同时用于当前会话和下次启动，写回失败时当前会话继续使用新语言并输出含原因的警告

文件读取、节点补齐、注释保留与临时文件重命名由 `config.SaveConsoleLanguage` 负责，细节见 `docs/internal/config-and-store/config_zh-Hans.md`

## 4. `language` 命令

| 形式 | 行为 |
| --- | --- |
| `language` | 输出用法提示与当前语言 |
| `language zh-Hans` | 切换到仅简体中文输出，并尝试写回配置文件 |
| `language zh-Hant` | 切换到仅繁体中文输出，并尝试写回配置文件 |
| `language ja-JP` | 切换到仅日文输出，并尝试写回配置文件 |
| `language en-US` | 切换到仅英文输出，并尝试写回配置文件 |
| `language <其他>` | 返回未支持提示并保持当前语言不变，不调用写回回调 |

命令别名为 `lang`，分派分支加在 `debug` 之后且不重排既有 case（`internal/console/console.go:209`）

`help language` 给出取值、写回与优先级说明，根帮助列表同步加入该命令（`internal/console/console.go:292-316`）

补全候选复用同一组语言常量：首词包含 `language` 与 `lang`，参数位置给出 `zh-Hans`/`zh-Hant`/`ja-JP`/`en-US`（`internal/console/console_complete.go:43`、`internal/console/console_complete.go:59`）

`cmdLanguage` 先归一化并更新内存语言，再读取可选 saver；saver 为 nil 时保留原有切换回执，便于不读配置的调用方继续使用

saver 返回错误时不清空刚切换的语言，`language_save_failed` 文案带出新语言与原始错误，命令返回 `quit=false` 且控制台继续读取输入（`internal/console/console.go:825-843`）

## 5. 关联测试与验收命令

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestI18nMessageKeysAligned` | 简繁中文、日文与英文键集、非空条目与占位符序列一致 | `go test ./internal/console -run TestI18nMessageKeysAligned -count=1` |
| `TestConfiguredLanguageSelectsOutput` | 各支持初始取值下同一命令的输出语言 | `go test ./internal/console -run TestConfiguredLanguageSelectsOutput -count=1` |
| `TestRuntimeLanguageOverridesConfiguredValue` | 运行时命令覆盖配置初始值 | `go test ./internal/console -run TestRuntimeLanguageOverridesConfiguredValue -count=1` |
| `TestLanguageSwitchInvokesSaverWithNormalizedValue` | saver 收到归一化语言并返回写回成功回执 | `go test ./internal/console -run TestLanguageSwitchInvokesSaverWithNormalizedValue -count=1` |
| `TestLanguageSaveFailureKeepsSessionLanguage` | 写回失败后内存语言已切换且警告含原因 | `go test ./internal/console -run TestLanguageSaveFailureKeepsSessionLanguage -count=1` |
| `TestLanguageSwitchAppliesToEveryCommandFamily` | 切换后各命令族输出语言一致 | `go test ./internal/console -run TestLanguageSwitchAppliesToEveryCommandFamily -count=1` |
| `TestEmptyAndUnsupportedLanguageFallback` | 空值与未支持取值的安全回落 | `go test ./internal/console -run TestEmptyAndUnsupportedLanguageFallback -count=1` |
| `TestResolveLanguageFallback` | `bilingual` 等取值回落到 `en-US` | `go test ./internal/console -run TestResolveLanguageFallback -count=1` |
| `TestConsoleGiveCharRendersOneLanguage` | `give char` 在各支持语言下只输出对应语言 | `go test ./internal/console -run TestConsoleGiveCharRendersOneLanguage -count=1` |
| `TestCompletionLanguageCommandAndValues` | `language`/`lang` 命令名与语言参数补全 | `go test ./internal/console -run TestCompletionLanguageCommandAndValues -count=1` |
| `TestScenesOutputFollowsLanguage` | `ls scene` 标题、列头与空结果跟随当前语言 | `go test ./internal/console -run TestScenesOutputFollowsLanguage -count=1` |
| `TestLanguageListenerReceivesNormalizedSwitch` | 合法切换按归一化语言通知，非法参数不通知，`Language()` 返回当前语言 | `go test ./internal/console -run TestLanguageListenerReceivesNormalizedSwitch -count=1` |
| `TestLanguageListenerFiresBeforeSaveFailure` | 写回失败时通知回调仍收到新语言 | `go test ./internal/console -run TestLanguageListenerFiresBeforeSaveFailure -count=1` |
| `TestSaveConsoleLanguagePreservesExistingDocument` | 写回保留注释、其他字段与顶层顺序 | `go test ./internal/config -run TestSaveConsoleLanguagePreservesExistingDocument -count=1` |
| `TestConsoleLanguageDefault` | 配置默认值为 `en-US` | `go test ./internal/config -run TestConsoleLanguageDefault -count=1` |

配套配置说明见 `docs/internal/config-and-store/config_zh-Hans.md`，命令入口见 `docs/internal/netx-and-dispatch/dispatch-and-http_zh-Hans.md`
