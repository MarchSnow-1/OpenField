# OpenField 文件總入口

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md)

本文件依讀者分為三部分：使用者看使用指南，開發者看架構與設計文件，致謝獨立成頁

## 使用指南

入口為 [使用指南總覽](guide/README_zh-Hant.md)，請依序閱讀並依問題查閱對應分篇

| 文件 | 適合場景 | 內容概覽 |
| --- | --- | --- |
| [快速上手與部署](guide/getting-started_zh-Hant.md) | 第一次架設伺服器 | 下載與啟動伺服器、準備協定資料容器、建立第一個帳號 |
| [設定全指南](guide/configuration_zh-Hant.md) | 調整伺服器設定 | 設定檔全區塊說明與單人、連線範本 |
| [用戶端連線與連機](guide/client-connection_zh-Hant.md) | 用戶端連入伺服器 | 網域重導向、憑證信任與連接埠放行 |
| [主控台命令手冊](guide/console-commands_zh-Hant.md) | 日常管理與發放物資 | 補全、語言切換、帳號、發放、傳送與權限命令 |
| [常見問題與疑難排解](guide/faq-troubleshooting_zh-Hant.md) | 遇到錯誤自行排查 | 容器與版本、重導向、憑證與常見啟動問題 |

## 架構與設計文件

面向開發者與維護者，先讀總覽建立整體認識，再依任務深入對應分篇；架構文件目前以簡體中文與英文為準

| 文件 | 內容概覽 |
| --- | --- |
| [系統總覽](architecture/overview_zh-Hans.md) | 系統分層、啟動鏈路、連接埠與資料流 |
| [並行與不變式](architecture/concurrency-and-invariants_zh-Hans.md) | 全域鎖順序、並行模型、冪等去重與紀念服差異 |
| [儲存與設定](architecture/storage-and-config_zh-Hans.md) | 設定體系、`Store` 介面、SQL 資料表與 `player_kv` 約定 |
| [協定與 OFPD 容器](architecture/protocol-and-ofpd_zh-Hans.md) | TCP 訊框與 Snappy、HTTP Dispatch 與 OAuth、OFPD 容器與靜態表索引 |
| [遊戲核心引擎](architecture/game-core_zh-Hans.md) | `Engine` 路由與兜底、登入握手、大廳初始化、場景同屏同步 |
| [遊戲子系統](architecture/game-systems_zh-Hans.md) | 大世界與副本、角色裝備、背包抽卡、任務活動、商業化、家園與多人等核心狀態機 |
| [命令列入口與工具](architecture/cli-and-tools_zh-Hans.md) | 四個命令列入口、`pcapreader`、主控台國際化與樹形權限 |

## 致謝

[致謝](acknowledgements_zh-Hant.md) 獨立成頁，感謝每一位協助本專案進步的貢獻者
