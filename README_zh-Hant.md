<div align="center">
  <h1 align="center">
    <!-- <img src="icons/icon.png" width="256" alt="icon"/><br/> -->
    OpenField
  </h1>

  <p>
    以 <strong>Go</strong> 撰寫的高效能 <strong>OverField</strong> 伺服器實作
  </p>

<!-- Badges -->

![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-blue?style=for-the-badge)
[![License](https://img.shields.io/github/license/MarchSnow-1/OpenField?style=for-the-badge)](LICENSE)
[![GitHub Last Commit](https://img.shields.io/github/last-commit/MarchSnow-1/OpenField?style=for-the-badge)](https://github.com/MarchSnow-1/OpenField/commits/main/)
![GitHub Repo stars](https://img.shields.io/github/stars/MarchSnow-1/OpenField?style=for-the-badge)

[English](README.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

</div>

---

## 免責聲明

> [!IMPORTANT]
> This project is not affiliated with or endorsed by OverField / INUTAN / NEKOTAN / Sichuan Xingqiling Information Technology Co., Ltd.

請注意：

- 本專案針對 OverField 的網路協定提供相容的外部伺服器，不修改遊戲本體
- 本專案僅供個人學習使用，不得用於商業營運或架設營利性私服
- 本專案不附帶、不提供任何第三方遊戲資料，相關權利均歸權利人所有
- 本專案以「現狀」提供，開發者與貢獻者不提供任何形式的保證；使用本專案所產生的後果由使用者自行承擔

**使用本專案即表示你已閱讀、理解並接受上述聲明**

## 關於

OpenField 是一個支援 OverField 網路協定的**獨立伺服器**

本專案獨立依據 OverField 全球 Steam 用戶端的網路協定開發，不會修改用戶端

### 目前相容目標

- 遊戲版本 `2026-10-24-12-00-58`
- 資源版本 `2026-11-25-17-28-12`

## 功能涵蓋範圍

### 🛠️ 部分實作（WIP）

角色養成、裝備養成、抽卡與轉盤、商店與禮包、副本與深淵、開放世界探索與採集、生活技能、家園與傢俱擺放、花園按讚、文字聊天、貼圖、單人與多人動作

### ✅ 完整實作

登入、角色選擇、組隊、進入場景、場景內移動、背包與倉庫、郵件、照片牆、祝福樹

### ❌ 尚未實作

過往活動、簽到與活動、每日與每週任務、主線與委託任務、寵物、多人小遊戲

> [!NOTE]
> 這份清單並不完整，歡迎透過 Issue 與 Pull Request 補足缺口

## 執行伺服器

### 0. 準備外部 OFPD 容器

OpenField 不附帶協定資料，缺少外部 OFPD 容器時會拒絕啟動

1. 從 [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) 下載對應平台的預編譯執行檔（見 [OFPD-Parser](https://github.com/MarchSnow-1/OFPD-Parser)）
2. 在本機對用戶端目錄執行，產生 `tables.ofpd`：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

3. 將 `tables.ofpd` 放到 OpenField 工作目錄，或指定自訂路徑；查找優先順序為 `-tables` > `server.tables_path`（`configs/config.yaml`）> `./tables.ofpd`

> [!NOTE]
> 所需的 OFPD 版本請查看對應的 [Release](https://github.com/MarchSnow-1/OpenField/releases) 說明<br>
> 若從原始碼建置，請見 [protocoldata/protocoldata.go](protocoldata/protocoldata.go#L51) 中的 `ContainerFormat`<br>
> 容器格式與 `cmd/ofpack` 用法見 [protocoldata/README_zh-Hant.md](protocoldata/README_zh-Hant.md)

### 1. 啟動

在已安裝 Go 的機器上：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

若使用 Release 版本，改為執行下載的執行檔

範例（Windows）：

```pwsh
.\bin\openfield.exe -tables .\tables.ofpd
```

看到類似以下輸出，表示伺服器已在對應連接埠監聽：

```
2026/11/30 00:52:04.123456 [dispatch] HTTP server listening on 0.0.0.0:18881
2026/11/30 00:52:04.123456 [dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
2026/11/30 00:52:04.123456 [log-tcp] TCP server listening on [::]:21001
2026/11/30 00:52:04.123456 [game-tcp] TCP server listening on [::]:11001
```

`18881` 的 `dispatch` HTTP 介面供遊戲啟動器使用，提供 `client_hot_update`、`get_login_url_list` 等端點

`443` 的 HTTPS OAuth 連接埠以 TLS 提供相同路由，主要供 WebView 登入視窗呼叫；此連接埠為選用，憑證載入失敗時會停用，不影響 `18881`

`21001` 的 `log-tcp` 是用戶端日誌上傳通道，並非必要

`11001` 的 `game-tcp` 承載遊戲流量，是主要連線

### 2. 建立帳號

伺服器啟動後會開啟互動式主控台，輸入：

```
account create
```

依提示輸入電子郵件與密碼，這就是 OAuth 視窗登入時使用的憑證

### 3. 連線

將用戶端的 Dispatch 網域（`dsp-global-of.inutan.com`）與 SDK 登入網域（`sdkapi-of-global.inutan.com`）指向執行伺服器的機器 IP

這兩個連接埠寫死在用戶端請求網址中，因此伺服器必須保留 `18881` 與 `443`；若要變更連接埠，需要在前面增加一層轉送

> [!TIP]
> 可以在用戶端執行程序級代理，匯入受信任的根憑證並攔截流量進行重新導向

接著在伺服器設定中加入以下內容並重新啟動：

```yaml
dispatch:
  listen_addr: "0.0.0.0:18881" # HTTP interface for login and notices
  oauth_listen_addr: "0.0.0.0:443" # HTTPS port used by the login window
  public_gate_ip: "IP of the machine running the server" # game address handed to the client
  public_log_ip: "IP of the machine running the server" # log upload address handed to the client
  tls_extra_hosts: # extra hosts and IPs appended to the self-signed certificate SAN; use the domain the client actually visits, otherwise the certificate keeps only its default SANs and an unpatched client refuses to connect on a hostname mismatch
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts: # domains allowed to receive the callback and its credentials
    - "sdkapi-of-global.inutan.com"

gateway:
  listen_addr: "0.0.0.0:11001"      # main game connection
  log_listen_addr: "0.0.0.0:21001"  # log upload port
```

首次啟動時，伺服器會在 `./data/tls/server.crt` 產生自簽憑證。請將其安裝到用戶端裝置的「受信任的根憑證授權單位」存放區，否則 HTTPS 登入視窗會拒絕連線

若日後變更 `tls_extra_hosts`，請刪除 `./data/tls/` 下的舊檔案並重新啟動伺服器，讓憑證重新產生

## 設定

範例設定檔位於儲存庫根目錄的 `/configs/config.example.yaml`

### 關於 `oauth_callback_hosts`

用戶端啟動器開啟登入頁面時，會帶上指向官方 SDK 網域的回呼網址

伺服器預設只允許回環位址，**因此必須設定此網域**；否則登入頁面會回傳 `400 untrusted redirect url`

### 兌換碼

兌換碼獎勵在伺服器端設定，於伺服器設定中加入：

```yaml
commerce:
  redemption_code_reward:
    - { item_id: 101, count: 100 }
```

依需求直接修改道具 ID 與數量

## 開發與排錯工具

### 封包記錄範圍

伺服器預設只記錄關鍵業務封包，涵蓋登入與登出、場景與世界切換、聊天、開箱與採集、商店購買與抽卡、任務與獎勵領取，以及好友寫入操作

心跳、移動同步、用戶端日誌上傳與高頻唯讀請求在預設模式下不會輸出

需要完整封包追蹤時，以 `-debug` 啟動

### 解碼 Wireshark 擷取檔

自動重組 TCP 串流、拆解封包、解壓與反序列化，然後輸出結構化 JSONL：

```bash
go run ./cmd/ofdecode \
  -pcap "./data/captures/example.pcapng" \
  -out "./data/captures/example.jsonl"
```

`-desc` 為必填，可接受 OFPD 容器或任意 `net_full_descriptor_set.bytes`，因此可用其他版本的描述符解碼該版本的擷取檔

加上 `-redact` 會遮蔽憑證欄位，方便在除錯時安全分享擷取檔

## 專案文件

- **使用指南**（安裝、設定、用戶端連線、主控台指令、疑難排解）：[docs/guide/README_zh-Hant.md](docs/guide/README_zh-Hant.md)
- **開發文件**（對應程式結構的架構、協定索引與模組規格）：[docs/README_zh-Hant.md](docs/README_zh-Hant.md)

## 意見回饋

歡迎提交 Issue

也可以加入 [Discord](https://discord.gg/vY23XCEcK5) 交流

回報問題時，請附上**伺服器主控台輸出**與**用戶端截圖**

## 致謝

請見[致謝名單](docs/00-overview/acknowledgements_zh-Hant.md)
