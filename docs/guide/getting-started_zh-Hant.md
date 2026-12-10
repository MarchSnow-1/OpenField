# 快速上手與部署

本指南依序說明第一次執行 OpenField 所需的完整流程：取得程式、產生 `tables.ofpd`、啟動伺服器，以及建立第一個帳號

伺服器啟動後，請繼續閱讀[用戶端連線與多人遊玩](client-connection_zh-Hant.md)以連接用戶端

## 1. 開始之前

### 1.1 選擇執行方式

| 方式 | 適合情境 | 需求 |
| --- | --- | --- |
| 預先建置的 Release 套件 | 不架設開發環境，直接執行伺服器 | 從 [OpenField Releases](https://github.com/MarchSnow-1/OpenField/releases) 下載對應平台的壓縮檔並解壓縮 |
| 從原始碼執行 | 修改程式或追蹤最新提交 | Go（版本依 `go.mod`）、Git 與儲存庫原始碼 |

> [!NOTE]
> Release 壓縮檔只包含伺服器執行檔。若需自訂設定，請從儲存庫取得 `configs/config.example.yaml`

### 1.2 準備外部 `tables.ofpd`

OpenField 不附帶協定資料，找不到可用的外部 OFPD 容器時會直接結束並回報錯誤

1. 前往 [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) 下載對應平台的解析工具
2. 指向本機遊戲用戶端目錄，產生 `tables.ofpd`：

Windows（PowerShell）：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

Linux / macOS：

```bash
./ofpd-parser -client "/path/to/OverField" -out ./tables.ofpd
```

3. 將產生的 `tables.ofpd` 放到啟動伺服器的工作目錄，或透過啟動參數、設定值指定路徑

容器路徑的解析順序如下：

| 優先順序 | 來源 | 說明 |
| --- | --- | --- |
| 1 | `-tables <path>` | 優先順序最高的啟動參數 |
| 2 | `server.tables_path` | 於 `configs/config.yaml` 設定 |
| 3 | `./tables.ofpd` | 前兩者為空時，使用目前工作目錄的預設檔案 |

相對路徑以啟動指令的目前目錄為基準，建議在伺服器根目錄執行指令

> [!NOTE]
> 所需的 OFPD 版本請查看對應的 [Release](https://github.com/MarchSnow-1/OpenField/releases) 說明<br>
> 若自行建置，請見 `protocoldata/protocoldata.go` 中的 `ContainerFormat`

### 1.3 準備設定（選用）

伺服器可完全不使用設定檔，以內建預設值啟動。需要變更連接埠、公開位址、資料庫或主控台語言時，再複製範例設定：

Windows（PowerShell）：

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux / macOS：

```bash
cp configs/config.example.yaml configs/config.yaml
```

主控台預設使用英文（`en-US`）。若需要簡體中文輸出，將 `console.language` 設為 `"zh-Hans"`；若需要繁體中文輸出，設為 `"zh-Hant"`；若需要日文輸出，設為 `"ja-JP"`；也可在啟動後執行 `language zh-Hans`、`language zh-Hant` 或 `language ja-JP`，切換結果會寫回設定檔

## 2. 第一次啟動

### 2.1 啟動指令

Windows（Release 執行檔範例；實際檔名依下載的版本而定）：

```pwsh
.\OpenField-vX.Y.Z-windows-amd64.exe -tables .\tables.ofpd
```

Linux / macOS：

```bash
./OpenField-vX.Y.Z-linux-amd64 -tables ./tables.ofpd
```

直接從原始碼執行：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

若 `tables.ofpd` 已位於目前工作目錄根層，可省略 `-tables` 參數

### 2.2 確認啟動成功

以預設 en-US 為例，看到以下四行監聽日誌，表示伺服器已就緒：

```text
[dispatch] HTTP server listening on 0.0.0.0:18881
[dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
[log-tcp] TCP server listening on [::]:21001
[game-tcp] TCP server listening on [::]:11001
```

### 2.3 四個連接埠的用途

| 連接埠 | 協定 | 用途 | 備註 |
| --- | --- | --- | --- |
| 18881 | TCP / HTTP | 啟動器版本檢查、伺服器資訊、公告與登入端點 | 用戶端連線必要 |
| 443 | TCP / HTTPS | HTTPS 登入視窗與回呼 | 登入視窗必要；憑證載入失敗時停用，不影響其他連接埠 |
| 11001 | TCP | 遊戲主連線 | 登入後進入遊戲必要 |
| 21001 | TCP | 用戶端日誌上傳 | 選用；未開啟通常不影響遊玩 |

> [!WARNING]
> 在 Linux / macOS 上，一般使用者通常無法直接綁定 443 連接埠。請以足夠權限執行伺服器，或授予執行檔綁定低連接埠的權限

要停止伺服器，可在主控台輸入 `quit`，或按 `Ctrl+C` 正常關閉

## 3. 建立第一個帳號

伺服器啟動並進入互動式主控台後，輸入：

```text
account create example@example.com ExamplePassword123
```

- `example@example.com`：用戶端登入視窗使用的登入電子郵件
- `ExamplePassword123`：登入密碼，長度為 4 到 128 個字元。請勿包含空白，因為主控台以空白切割參數，且不會去除引號

成功後，伺服器會回傳指派的 UID：

```text
Created account email="example@example.com" (uid=1000001)
```

常用帳號指令一覽：

| 指令 | 用途 |
| --- | --- |
| `account create <email> <password>` | 建立帳號並指派 UID |
| `account list` | 列出已註冊帳號與線上狀態 |
| `account change <uid> <new_password>` | 修改密碼並中斷線上工作階段 |
| `account del <uid>` | 刪除帳號並中斷線上工作階段 |

使用預設的 SQLite 設定時，帳號與存檔會存放在 `./data/openfield.db`，請定期備份

> [!TIP]
> 登入電子郵件僅用於驗證；角色暱稱可在進入遊戲後另行設定

## 4. 常用啟動參數

| 參數 | 預設值 | 說明 |
| --- | --- | --- |
| `-config <path>` | `./configs/config.yaml` | 設定檔路徑 |
| `-tables <path>` | 無 | 外部 `tables.ofpd` 路徑，優先於設定值 |
| `-debug` | 關閉 | 記錄完整收發封包；排錯後請關閉 |
| `-h` | - | 顯示所有啟動參數 |

## 5. 相關文件

- [用戶端連線與多人遊玩](client-connection_zh-Hant.md)：網域解析、憑證安裝與連線連接埠
- [設定指南](configuration_zh-Hant.md)：完整設定選項與單人、多人範本
- [主控台指令手冊](console-commands_zh-Hant.md)：查詢、道具與角色發放、傳送與日常維運
- [常見問題與排錯](faq-troubleshooting_zh-Hant.md)：啟動失敗、登入錯誤與連線逾時排查
