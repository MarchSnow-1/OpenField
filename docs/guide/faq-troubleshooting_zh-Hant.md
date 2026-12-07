# 常見問題與排錯

本文以「症狀 → 原因 → 解決方式」整理常見問題
每次只變更一項，變更後重新啟動，並保留最新日誌

> [!TIP]
> 請先記錄完整的 `[openfield]`、`[dispatch]` 或 `[game-tcp]` 日誌行，再附上主控台輸出、用戶端截圖與重現步驟

## 容器

### 找不到 `tables.ofpd`

**症狀**
啟動後立即結束，日誌包含：

```text
[openfield] load protocol data (./tables.ofpd): protocoldata: read ./tables.ofpd: ...
```

**原因**
OpenField 不附帶協定資料，容器缺少、檔名錯誤或工作目錄不同都會導致啟動失敗

**解決方式**
使用 OFPD-Parser 從本機用戶端產生容器，然後放到執行目錄：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

也可以明確指定路徑：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

或寫入 `server.tables_path`
讀取優先順序為 `-tables` > `server.tables_path` > 目前目錄的 `./tables.ofpd`
使用 Release 時，請確認工作目錄為解壓縮後的目錄

### OFPD 容器版本不相容

**症狀**
啟動後結束，日誌回報 `container version ... is incompatible` 或 `... is below this build target ...`

**原因**
目前建置需要較新的容器格式
不同主版本不相容，同一主版本內較低的版本則過舊

**解決方式**
查看目前 Release 所需的 OFPD 版本，下載相符的 OFPD-Parser 重新產生容器，替換後重新啟動
比對日誌中的 `target` 與 `format`，不要混用版本

## 登入與憑證

### 登入頁回傳 `400 untrusted redirect url`

**症狀**

```text
400 Bad Request
untrusted redirect url
```

**原因**
用戶端登入會帶上 `successUrl` 或 `cancelUrl`
伺服器只接受相對路徑、本機位址、`tls_extra_hosts` 中的主機，以及 `oauth_callback_hosts` 中明確列出的外部主機
預設設定不允許官方 SDK 回呼網域

**解決方式**
將用戶端實際使用的網域加入 `configs/config.yaml` 的 `dispatch` 區塊並重新啟動：

```yaml
dispatch:
  tls_extra_hosts:
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts:
    - "sdkapi-of-global.inutan.com"
```

`oauth_callback_hosts` 允許外部回呼並附加憑證
`tls_extra_hosts` 會將主機加入憑證 SAN，這些主機也會被視為受信任的回呼主機
使用反向代理或替代網域時，請填寫用戶端最終請求的網域

> [!WARNING]
> 登入回呼可能攜帶憑證；請勿將來源不明的第三方網域加入白名單

### HTTPS 登入頁憑證錯誤或連線失敗

**症狀**
瀏覽器回報憑證不受信任或 `NET::ERR_CERT_AUTHORITY_INVALID`
18881 的 HTTP 端點正常，只有登入視窗無法開啟

**原因**
第一次啟動會在 `dispatch.tls_cert_file` 與 `dispatch.tls_key_file` 產生自簽憑證
若用戶端不信任憑證，或憑證 SAN 缺少存取網域，WebView 會拒絕連線
預設憑證只包含 `localhost`、`127.0.0.1` 與 `::1`

**解決方式**
確認 `dispatch.tls_extra_hosts` 包含用戶端實際存取的網域
變更後請刪除 `./data/tls/server.crt` 與 `./data/tls/server.key`，重新啟動以重新簽發
將新的 `server.crt` 安裝到受信任的根憑證存放區，然後完全重新啟動用戶端
Windows 請選擇「本機電腦」，並放入「受信任的根憑證授權單位」
可用瀏覽器確認憑證主體、SAN 與有效期間

### 443 連接埠已被占用

**症狀**
18881 可連線，但日誌回報：

```text
[dispatch] warning: HTTPS listener 0.0.0.0:443 failed: listen tcp 0.0.0.0:443: bind: ...
```

**原因**
`dispatch.oauth_listen_addr` 預設監聽 `0.0.0.0:443`
IIS、Nginx、另一個 OpenField 執行個體或 VPN 占用 443 時，HTTPS 登入監聽會啟動失敗
18881 的 HTTP 服務不受影響

**解決方式**
找出並停止占用連接埠的程序：

```pwsh
Get-NetTCPConnection -LocalPort 443 -State Listen
```

> [!NOTE]
> 用戶端請求的 Dispatch 與 SDK 連接埠通常是固定的；只改伺服器連接埠而沒有轉送，仍無法恢復登入

## 多人連線與進入遊戲

### 可以登入但無法連接遊戲

**症狀**
登入成功，但用戶端卡在進入場景，或回報連線遊戲伺服器失敗
伺服器可能沒有 `[game-tcp]` 連線日誌

**原因**
登入使用 18881/443，進入遊戲預設使用 11001
用戶端使用 `dispatch.public_gate_ip` 與 `public_gate_port`，兩者不必等於監聽位址
常見原因包括 `public_gate_ip` 仍是 `127.0.0.1`、`gateway.listen_addr` 只監聽回環、防火牆未放行 11001，或 NAT 未轉送公開 11001

**解決方式**
修改對外位址與監聽位址：

```yaml
dispatch:
  public_gate_ip: "192.0.2.10"
  public_gate_port: 11001

gateway:
  listen_addr: "0.0.0.0:11001"
```

允許 inbound TCP 11001；雲端伺服器請一併檢查安全群組
確認日誌包含 `[game-tcp] TCP server listening`，再從另一台機器測試連接埠
透過公開 NAT 暴露時，請將公開 11001 轉送到內部 11001
日誌連接埠 21001 是選用通道，無法連線時通常不會阻擋進入遊戲

> [!TIP]
> 若登入頁正常但進入遊戲卡住，請先檢查 `public_gate_ip`、11001 與防火牆
> 若登入頁打不開，請先檢查 18881/443、憑證與回呼白名單

## 主控台與玩法

### 如何查詢道具、角色與場景 ID

不要猜測 ID，請使用 `ls`：

```text
ls item
ls item currency
ls char
ls scene
```

每頁 20 筆，頁碼接在關鍵字之後：

```text
ls item 2
ls item weapon 2
ls char 3
```

場景名稱可直接用於傳送，但可能符合多個世界
需要精確操作時，請先用 `ls scene` 查詢數字 ID
完整參數請見[主控台指令手冊](console-commands_zh-Hant.md)

### 用戶端沒有顯示已發放的角色

**症狀**
主控台回執顯示成功，但玩家目前角色清單沒有新角色

**原因**
`give ... char` 只寫入帳號角色資料，不會推送角色清單更新
新角色會在下一次登入時送出

**解決方式**
請玩家完全回到登入畫面後重新登入，而不是只切換場景或返回主選單
若仍未出現，請確認發放的 UID 是目前帳號，且回執中的「added」不是空的
已擁有的角色會保留原本的等級、星級、突破與技能

### 切換語言時設定寫回失敗

**症狀**
```text
Language switched to zh-Hant, but saving to the config file failed: ...; this session keeps the new language
```

**原因**
主控台會嘗試將新語言寫回目前 `-config` 指定的 YAML
檔案唯讀、目錄沒有寫入權限、YAML 格式錯誤或 `console` 節點型別異常都會導致失敗
本次工作階段仍會使用新語言，但重新啟動後可能恢復舊值

**解決方式**
依警告修正檔案權限或 YAML 語法，並確認伺服器可以寫入設定目錄
確認你編輯的是啟動指令實際使用的設定檔
也可以手動將 `console.language` 改為 `zh-Hant` 後重新啟動

### 紀念伺服器寄送全物品郵件

**症狀**
新玩家或首次初始化信箱的玩家會收到數封「全物品補給」郵件，每封數量為 10000

**原因**
`gameplay.memorial_supply_mail` 預設啟用
初始化玩家信箱時，伺服器會依此開關產生全物品補給；關閉時只會產生一般歡迎郵件

**解決方式**
將 `gameplay.memorial_supply_mail` 設為 `false` 並重新啟動
尚未初始化信箱的玩家將不再收到補給
已寫入的歷史郵件不會自動刪除；需要時請備份並處理受影響的玩家資料

> [!WARNING]
> 全物品補給只適合測試環境；對外伺服器請保持關閉

## 日誌與意見回饋

### 如何查看完整封包

預設只記錄關鍵業務封包；心跳、移動同步、用戶端日誌上傳與高頻唯讀請求不會逐一輸出
以 `-debug` 啟動，或將 `log.debug` 設為 `true`：

```bash
go run ./cmd/openfield -debug -tables ./tables.ofpd
```

也可以在主控台暫時執行 `debug on`
完整封包會明顯增加日誌大小，排錯後請執行 `debug off` 或移除啟動參數
日誌預設寫入 `logs/openfield.log`，並依大小、備份數量與天數輪替與壓縮
`log.dir` 為空時只保留主控台輸出

### 如何提交有用的 Issue

請附上 OpenField 版本或 Release 標籤、作業系統與啟動指令、相關設定片段、完整錯誤日誌、用戶端截圖或錄影，以及已嘗試的修正
提交前請遮蔽登入電子郵件、密碼、權杖與公開 IP
不要只寫「進不去」，也不要貼上整份正式環境設定

> [!TIP]
> 最小重現步驟比長篇描述更有用，例如「全新資料庫 → 建立帳號 → 登入 → 選擇角色 → 卡在 30% 載入」，並附上日誌與截圖

## 相關文件

- [快速上手](getting-started_zh-Hant.md)
- [主控台指令手冊](console-commands_zh-Hant.md)
- [完整設定指南](configuration_zh-Hant.md)
- [用戶端連線與多人遊玩](client-connection_zh-Hant.md)
