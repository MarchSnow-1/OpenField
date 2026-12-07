# OpenField 文件總入口

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md)

> 涵蓋原始碼：全倉文件索引（涵蓋 `cmd/`、`pkg/`、`protocoldata/`、`internal/`）
> 核對基準：`b1de720`
> 最後核對：2026-12-07

本目錄是對應程式結構的繁體中文文件：21 篇分片文件 + 3 篇總覽文件（架構、全域慣例、協定索引），本文件是總入口

## 1. 閱讀順序建議

| 讀者 / 情境 | 建議順序 |
| --- | --- |
| 服主 / 一般使用者 | [使用者指南](guide/README_zh-Hant.md)（快速上手、設定、用戶端連線、主控台指令、排錯） |
| 第一次閱讀 | `00-overview/architecture.md` → `internal/netx-and-dispatch/netx.md` → `internal/game/engine-and-login.md` → 依任務需要深入對應分片 |
| 修改某個模組前 | 直接查 `docs/` 下對應分片，路徑與程式目錄一一對應（見第 2 節） |
| 排查協定問題 | `00-overview/protocol-index.md` |
| 撰寫或維護文件 | 本文第 3、4 節 → `.dev/docgen/template.md` → `.dev/docgen/glossary.md` → `00-overview/conventions-and-gotchas.md` |

## 2. 完整目錄樹

### 2.1 總覽

| 路徑 | 涵蓋內容 |
| --- | --- |
| `00-overview/architecture.md` | 設計目標、分層邊界、啟動鏈路、連接埠與資料流、模組依賴矩陣及閱讀索引 |
| `00-overview/conventions-and-gotchas.md` | 全域鎖定順序、冪等去重、持久化、紀念伺服器差異的慣例彙總與跨文件口徑約定 |
| `00-overview/protocol-index.md` | 全量 opcode 協定索引入口（由協定索引負責人維護） |
| `00-overview/acknowledgements.md` | 致謝 |

### 2.2 命令列入口與公用程式庫

| 路徑 | 涵蓋內容 |
| --- | --- |
| `cmd/entrypoints.md` | `openfield` 的 19 步啟動與退出鏈路、`ofdecode` 封包解碼、`ofpack` 容器打包 |
| `pkg/pkg.md` | `pkg/` 的職責劃分（目前為 `pcapreader`） |

### 2.3 設定、儲存、傳輸與協定基礎

| 路徑 | 涵蓋內容 |
| --- | --- |
| `internal/config-and-store/config.md` | `Config` 結構、預設值、YAML 載入與驗證、4 個連接埠及關鍵設定項 |
| `internal/config-and-store/store.md` | `Store` 介面、SQLite/MySQL 方言、4 張 SQL 表與 `player_kv` 命名空間/key 約定 |
| `internal/permission/permission.md` | 權限樹節點、父鏈繼承判定、授予撤銷與鍵值存檔持久化、主控台指令 |
| `internal/netx-and-dispatch/netx.md` | TCP 幀格式、`PacketHead` 的 `flag` 位元遮罩、Snappy、序號、工作階段與出站佇列 |
| `internal/netx-and-dispatch/dispatch-and-http.md` | 31 條 HTTP Dispatch 路由、OAuth 回跳白名單、主控台與 `protocol.Registry` 編解碼入口 |
| `internal/console/console_i18n.md` | 主控台文案查表、簡繁中文與英文條目對齊、語言優先順序與 `language` 指令 |

### 2.4 靜態資料

| 路徑 | 涵蓋內容 |
| --- | --- |
| `internal/gamedata-and-protocoldata/protocoldata.md` | OFPD 容器格式、建置與解碼鏈、段與列集讀寫、唯讀匯出與驗收 |
| `internal/gamedata-and-protocoldata/gamedata-core.md` | `Tables` 記憶體索引、`warm` 的 28 步載入順序、缺表降級與取值器約定 |
| `internal/gamedata-and-protocoldata/gamedata-world-life.md` | 活動、生活職業、星雲樹節點獎勵與場景出生點四塊靜態表索引 |

### 2.5 遊戲業務

| 路徑 | 涵蓋內容 |
| --- | --- |
| `internal/game/engine-and-login.md` | `Engine` 路由總表、登入握手與頂號、登入推送序列、心跳離線與去重 |
| `internal/game/scene-and-sync.md` | `SceneManager` 頻道記憶體狀態、1203→1206 同步、1208 TOD 與時間同步、場景快照補充 |
| `internal/game/world-interact.md` | 椅子/載具座位/營火/月影點/天氣等記憶體互動物件、區域裝置存檔與 1016 種子化快照 |
| `internal/game/world-dungeon-explore.md` | 收集/寶箱/派遣與間隙探索、副本進入結算、祈願樹、挑戰與深淵/BossRush |
| `internal/game/characters-and-equip.md` | 角色養成與編隊、裝備實例、映象、時裝染色 1645–1656 與鎖定順序 |
| `internal/game/inventory-shop-gacha.md` | 背包 `items_json` 與 1400 分片、商店限購、抽卡保底/歷史/自選與 UP |
| `internal/game/progression-and-quest.md` | 任務、成就分組、手冊旗標、補給箱、角色紀念章、簽到與戰令的進度及領獎帳本 |
| `internal/game/activity-and-commerce.md` | 活動登入初始化、Generic 四通道、商業化狀態流、郵件與體力/活力購買 |
| `internal/game/garden-life-pet.md` | 家園傢俱擺放與方案、生活技能與釣魚、寵物/好友/名片與場景社交 |
| `internal/game/mp-and-photo.md` | MP 隊伍/信標/房間狀態機、局內結算與斷線清理、攝影分享 2551–2564 |
| `internal/game/social-minigame-and-ability.md` | 樂器演奏、五子棋、`lock_seq.go` 鎖表與去重器、委託、能力與能力徽章 |

## 3. 文件維護公約

| 編號 | 約定 |
| --- | --- |
| 1 | 修改前必讀：動某個模組程式前，先讀 `docs/` 下對應分片 |
| 2 | 改碼同步改文件：凡新增或修改 opcode、欄位、設定表依賴、狀態機、鎖定順序或 `MemorialMode` 行為，必須在同一次變更中同步更新對應文件 |
| 3 | 核實與糾錯義務：讀程式時發現文件與原始碼有出入，有義務順手修正並在匯報中註明「已順手糾錯 docs/...」；不屬本次可改範圍的出入只上報，不越權修改 |

## 4. 文件撰寫規範

### 4.1 章節範本

分片文件固定 7 章，標題照抄、不增不刪不換序：`1. 模組定位與職責邊界`、`2. 核心資料結構與持久化`、`3. 協定與入口清單`、`4. 設定表依賴`、`5. 關鍵呼叫鏈與狀態機`、`6. 並行、鎖定順序與不變量`、`7. 關聯測試與驗收指令`

### 4.2 術語約定

識別碼、狀態碼、列舉、欄位名、設定表名、訊息名、函式名、檔案路徑與 MsgID 依 `.dev/docgen/glossary.md` A 節原樣保留；遊戲概念依 B 節固定譯法；該表的正式化口徑見 `00-overview/conventions-and-gotchas.md` 第 5 節

### 4.3 引用格式

| 物件 | 寫法 | 範例 |
| --- | --- | --- |
| 原始碼位置 | `檔名:行號`，區間用連字號，首次給倉庫相對路徑 | `internal/game/engine.go:366`、`engine.go:366-1049` |
| 設定表 | `命名空間.子表`，資料檔單獨寫 `.bytes`，原始碼裸名照抄 | `MoonStone.StoneUnlockData`、`Gacha.bytes` |
| opcode | 正文首次「數字 + 訊息全名」，後續純數字 | `1203 PlayerSceneSyncDataReq`、`1206` |
| 方向欄 | 只寫「用戶端→伺服器」或「伺服器→用戶端」 | 見 `00-overview/conventions-and-gotchas.md` 第 5 節 |

本目錄三篇總覽是索引與提煉，細節回查對應分片；表格引用的是分片文件自身的實體行號

## 5. 目前狀態說明

| 項目 | 狀態 |
| --- | --- |
| 繁體中文版 | 入口、使用指南與致謝已完成；其餘分片文件暫以簡體中文版為準 |
| 英文版 | 待中文定稿後按範本逐段對應補 `*_en-US.md` |
| 頭部三行中繼資訊 | 「涵蓋原始碼 / 核對基準 / 最後核對」的值留空，待 git 重置後按實際行數與新 commit 統一填回，參考 `.dev/docgen/header_original.md` |
| 正文行號 | git 重置後需重新對帳，參考 `.dev/docgen/header_original.md` |
