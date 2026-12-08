# OpenField 使用指南

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

本文件集依序涵蓋伺服器部署、設定、用戶端連線、主控台維運與常見疑難排解

若需查看程式結構、協定表與測試驗收說明，請前往[開發文件總索引](../README_zh-Hant.md)

## 文件導覽

| 文件 | 適用時機 | 內容涵蓋 |
| --- | --- | --- |
| [快速上手與部署](getting-started_zh-Hant.md) | 第一次執行伺服器 | 下載 Release 或從原始碼啟動、準備 `tables.ofpd`、確認啟動連接埠、建立第一個帳號與常用啟動參數 |
| [設定指南](configuration_zh-Hant.md) | 調整伺服器設定 | `configs/config.yaml` 各區塊說明（網路、資料庫、玩法、兌換碼、日誌、語言、更新檢查、權限預設）與單人/多人範本 |
| [用戶端連線與多人遊玩](client-connection_zh-Hant.md) | 讓用戶端連上伺服器 | 網域重新導向、自簽 HTTPS 憑證安裝與重簽、`tls_extra_hosts` / `oauth_callback_hosts`、連接埠開放 |
| [主控台指令手冊](console-commands_zh-Hant.md) | 日常管理與發放物資 | Tab 補全、語言切換與寫回、帳號管理、`ls` 分頁查詢、`give` 發放道具與角色、`tp`、`online` / `tps` / `debug`、權限管理 `op` / `deop` / `perm` / `perm grant` / `perm revoke`、禁言 `mute` / `unmute` |
| [常見問題與排錯](faq-troubleshooting_zh-Hant.md) | 遇到錯誤時自助排查 | 容器缺少與版本不相容、`400 untrusted redirect url`、憑證與 443 連接埠、角色重新登入後生效、日誌與意見回饋 |

## 建議閱讀順序

1. 第一次架設：先看[快速上手與部署](getting-started_zh-Hant.md)，完成啟動與建立帳號
2. 連上用戶端：再看[用戶端連線與多人遊玩](client-connection_zh-Hant.md)，完成網域重新導向與憑證信任
3. 依需求自訂：查閱[設定指南](configuration_zh-Hant.md)與[主控台指令手冊](console-commands_zh-Hant.md)
4. 遇到問題：先對照[常見問題與排錯](faq-troubleshooting_zh-Hant.md)自行檢查；仍未解決時，附上主控台日誌與用戶端截圖提交 Issue
