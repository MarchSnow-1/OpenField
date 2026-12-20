# 完整設定指南

OpenField 的設定集中於單一 YAML 檔案，共十個區塊：`server`、`dispatch`、`gateway`、`storage`、`gameplay`、`commerce`、`log`、`console`、`update_check` 與 `permission`

預設值足以進行本機體驗；對外部署前，請檢查監聽位址、公開位址、憑證與回呼白名單

第一次啟動請見[快速上手](getting-started_zh-Hant.md)，用戶端連線請見[用戶端連線與多人遊玩](client-connection_zh-Hant.md)，主控台操作請見[主控台指令手冊](console-commands_zh-Hant.md)，排錯請見[常見問題與排錯](faq-troubleshooting_zh-Hant.md)

> [!IMPORTANT]
> OpenField 不附帶協定資料，第一次啟動前必須備妥 `tables.ofpd`，否則伺服器會拒絕啟動
>
> 設定中的相對路徑以啟動伺服器的工作目錄為基準

## 1. 設定檔與載入

### 1.1 從範例檔複製

儲存庫提供附註解的範例設定；請先複製再修改，不要直接編輯範例檔

Windows PowerShell：

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux 與 macOS：

```bash
cp ./configs/config.example.yaml ./configs/config.yaml
```

伺服器預設讀取 `./configs/config.yaml`

```bash
./openfield
./openfield -config ./configs/my-server.yaml
```

### 1.2 載入規則

| 情況 | 伺服器行為 |
| --- | --- |
| 未指定 `-config` | 讀取目前工作目錄的 `./configs/config.yaml` |
| 指定的檔案不存在 | 以內建本機預設值啟動，不報錯 |
| 檔案存在但 YAML 語法錯誤 | 啟動失敗並回報解析失敗位置 |
| 只提供部分設定鍵 | 有提供的鍵覆蓋預設值，其餘保留內建預設值 |
| 明確寫入零值 | 零值生效，例如 `enabled: false` 會停用該功能 |

> [!NOTE]
> 能在沒有設定檔的情況下啟動，不代表執行環境可以省略<br>
> 協定資料、資料庫目錄等資源仍必須存在或可建立，否則會在後續步驟啟動失敗

### 1.3 撰寫規則

每一層縮排使用兩個空格，不要使用 Tab，冒號後保留一個空格

字串請使用雙引號，尤其是包含 `:`、`#` 或 `&` 時

除主控台 `language` 指令外，修改設定後請重新啟動伺服器

## 2. `server`：區域與協定資料

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `region` | `"jp_global_prod"` | 區域識別碼，會顯示於用戶端區域資訊與啟動日誌 |
| `server_id` | `"31000"` | 伺服器編號，隨登入與區域資訊傳送給用戶端 |
| `program_version` | `"2026-10-24-12-00-58"` | 程式版本，應與用戶端版本相符 |
| `patch_version` | `"2026-11-25-17-28-12"` | 資源與熱更新版本，應與用戶端資源版本相符 |
| `tables_path` | 空 | OFPD 協定資料容器路徑；為空時仍會檢查 `./tables.ofpd` |
| `memorial_mode` | `true` | 紀念伺服器模式；本機體驗建議開啟，對外多人伺服器請依營運需求決定 |
| `open_gm` | `false` | 是否對用戶端送出 GM 開關並啟用伺服器 GM 指令；一般伺服器建議關閉 |

協定資料的查找順序為：命令列 `-tables` > `server.tables_path` > 目前工作目錄的 `./tables.ofpd`，例如 `./openfield -tables ./data/tables.ofpd`

> [!WARNING]
> 若三個位置都找不到可用的協定資料，伺服器會結束。`tables_path` 是檔案路徑，不是目錄

## 3. `dispatch`：登入、公告與公開位址

`dispatch` 提供啟動器使用的 HTTP 端點與 OAuth 登入頁，並決定傳送給用戶端的遊戲閘道與日誌閘道位址；複製範例設定後，仍需依實際環境替換多人相關的預留值

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `listen_addr` | `"0.0.0.0:18881"` | HTTP Dispatch 監聽位址；用戶端固定使用 18881 |
| `oauth_listen_addr` | `"0.0.0.0:443"` | OAuth 登入頁的 HTTPS 監聽位址；留空可略過 443 連接埠 |
| `tls_cert_file` | `"./data/tls/server.crt"` | HTTPS 憑證路徑；憑證或金鑰缺少時會於此產生自簽憑證 |
| `tls_key_file` | `"./data/tls/server.key"` | HTTPS 私鑰路徑，會與憑證一同產生或替換 |
| `tls_extra_hosts` | 空清單 | 自簽憑證的額外主機名稱或 IP；請填用戶端實際用於登入頁的位址 |
| `oauth_callback_hosts` | 空清單 | 允許接收登入憑證回呼的外部主機；官方 SDK 回呼網域必須列於此 |
| `public_gate_ip` | `"127.0.0.1"` | 傳送給用戶端的遊戲 TCP 位址，必須讓用戶端可連線 |
| `public_gate_port` | `11001` | 傳送給用戶端的遊戲 TCP 連接埠 |
| `public_log_ip` | `"127.0.0.1"` | 傳送給用戶端的日誌上傳位址 |
| `public_log_port` | `21001` | 傳送給用戶端的日誌上傳連接埠 |
| `resource_base_urls` | `["http://127.0.0.1:18881/Resources"]` | 資源下載網址，可設定多筆 |
| `photo_share_cdn_url` | `"http://127.0.0.1:18881/photo"` | 傳送給用戶端的照片分享 CDN 網址 |
| `resources_dir` | `"./data/resources"` | 掛載於 `/Resources/` 的本機資源目錄；留空且未開啟回源時不掛載 |
| `resource_fallback_redirect` | `false` | 本機缺少資源檔案時是否以 302 重新導向到 `resource_fallback_base_url` 下的相同路徑；預設關閉 |
| `resource_fallback_base_url` | `"https://cdn-of-global.inutan.com/Resources"` | 302 回源的資源根位址；開關開啟時必須是絕對 HTTP(S) 網址且不含查詢字串或片段 |
| `photo_dir` | `"./data/photo"` | 照片牆靜態目錄；留空則停止提供照片檔案 |
| `notices` | 空清單 | 用戶端公告清單；為空時公告端點回傳空清單 |
| `login_urls` | 空清單 | 登入頁網址清單，每筆包含 `login_url` 與 `name` |
| `mobile_default_account` | 空 | 行動 SDK 登入的預設帳號；為空時使用 `ios_visitor` 或 `ios_player` |

每筆 `notices` 支援 `notice_id`、`title`、`content`（含 `order_id` 與 `text`）、`start_time`、`end_time`、`last_upd_time`、`order_id`、`before_login_popup`、`after_login_popup`、`is_popup`、`is_maintenance`、`image_url`、`image_height`、`jump_type`、`jump_value`、`channel`、`ori_notice_id`、`language`、`condition`、`priority`、`refresh_red_point` 與 `today_once_notice`

- 兩個連接埠都會出現在用戶端請求位址中，多數情況下請保留預設值；若必須變更連接埠，請在用戶端前方轉送相同連接埠
- 在 Linux 上監聽 443 可能需要 root 或連接埠綁定權限；若暫時不需要 HTTPS 登入頁，可將 `oauth_listen_addr` 留空
- 清空 `oauth_listen_addr` 只會停止 443 上的 OAuth，不影響 18881 的 HTTP Dispatch
- 憑證或金鑰任一缺少時，伺服器會產生新的自簽憑證，並將 `tls_extra_hosts` 中的網域或 IP 加入；變更主機後不會自動續簽，請刪除舊憑證與金鑰後重新啟動
- 若用戶端使用的主機不在憑證中，連線會因名稱不符而失敗；自簽憑證也必須安裝為用戶端的受信任根憑證，續簽後需重新安裝到每台用戶端
- `oauth_callback_hosts` 決定哪些外部主機可以接收登入憑證。若用戶端送出的 SDK 回呼網域未列出，登入頁可能回傳 `400 untrusted redirect url`
- `tls_extra_hosts` 只影響憑證內容，不能取代 `oauth_callback_hosts`；官方 SDK 回呼網域通常需要同時出現在兩處
- `public_gate_ip` 與 `public_log_ip` 是告訴用戶端連線與上傳日誌的位址，不是監聽位址。公開 NAT 環境請明確填寫公開位址
- 公開連接埠與內部監聽連接埠不同時，請將 `public_gate_port` 與 `public_log_port` 設為用戶端實際使用的連接埠；區域網路存取時，預設回環位址會替換為可用的本機位址
- 請將 `resource_base_urls` 改為用戶端可連線的 `http://<address>:18881/Resources`；區域網路存取時，預設回環位址會改寫為實際網路介面位址
- `resources_dir` 掛載於 `/Resources/`（留空且未開啟回源時停用該靜態服務），`photo_dir` 掛載於照片牆；非空的 `photo_dir` 不存在時會自動建立
- 開啟 `resource_fallback_redirect` 後，GET/HEAD 請求 `/Resources/` 下不存在的本機檔案會收到 302，重新導向至 `resource_fallback_base_url` 下的相同相對路徑；本機已有檔案仍直接回傳，關閉開關時缺失檔案維持 404。`resources_dir` 留空時回源仍可獨立運作，`resource_fallback_base_url` 不得包含查詢字串或片段
- `notices` 為空時，用戶端不會收到自訂公告；每筆 `login_urls` 形如 `{ login_url: "...", name: "..." }`；`mobile_default_account` 只影響行動 SDK 相容登入端點

## 4. `gateway`：遊戲連線與日誌通道

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `listen_addr` | `"0.0.0.0:11001"` | 遊戲主連線監聽位址 |
| `log_listen_addr` | `"0.0.0.0:21001"` | 用戶端日誌上傳監聽位址；為空或與遊戲監聽位址相同時，日誌通道不會啟動 |
| `snappy_threshold_bytes` | `1024` | 出站資料超過此位元組數時啟用壓縮 |
| `read_timeout_seconds` | `300` | 讀取逾時秒數；範例設定使用 `60`，較小的值會增加閒置斷線 |
| `scene_sync_tps` | `5` | 目標場景同步 TPS；大於 0 時生效，超過 60 會視為 60 |
| `scene_sync_cull_enabled` | `true` | 依收件者裁剪 1206 場景同步；關閉時每個 tick 會攜帶頻道內所有移動玩家，供排錯使用 |
| `scene_sync_cull_radius_m` | `80` | 水平 XZ 平面的裁剪半徑（公尺）；較遠的玩家不會出現在該收件者的 1206 |
| `scene_sync_cull_max_peers` | `30` | 每個收件者單一 1206 保留的最近玩家上限，範圍為 1 到 128 |

`gateway.listen_addr` 決定伺服器監聽位置，`dispatch.public_gate_ip` 與 `public_gate_port` 決定用戶端連線位置；對外部署時，若路由器將公開 11001 轉送到內部 11001，兩側都保留 `11001`；若使用不同的公開連接埠，請讓 `public_gate_port` 與其一致

距離裁剪會依距離縮小每位收件者的 1206；關閉後同步成本會隨頻道內移動玩家數增加，較適合暫時排錯

## 5. `storage`：存檔資料庫

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `driver` | `"sqlite"` | 儲存後端，可為 `sqlite` 或 `mysql` |
| `dsn` | `"./data/openfield.db"` | SQLite 的資料庫檔案路徑，或 MySQL 的連線字串 |
| `max_open_conns` | `0` | 最大開啟連線數；`0` 表示 SQLite 為 1、MySQL 為 32 |
| `max_idle_conns` | `0` | 最大閒置連線數；`0` 表示 SQLite 為 1、MySQL 為 16 |
| `conn_max_lifetime_seconds` | `3600` | 連線最長重複使用時間（秒） |

SQLite 適合本機體驗與小型固定人數的多人遊戲，不需要另外的資料庫服務；檔案與上層目錄不存在時會自動建立，備份時可直接複製資料庫檔案，建議先停止伺服器

```yaml
storage:
  driver: "mysql"
  dsn: "openfield:password@tcp(127.0.0.1:3306)/openfield?charset=utf8mb4"
```

> [!WARNING]
> 伺服器會自動建立資料表，但不會建立 MySQL 資料庫本身<br>
> 請先建立資料庫與帳號，並確認帳號可以建表與讀寫；變更密碼或位址後，請同步更新 `dsn`

## 6. `gameplay`：玩法開關

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `memorial_supply_mail` | `true` | 玩家首次進入紀念伺服器時，是否寄送全物品補給郵件 |

本機測試與紀念伺服器體驗建議保持 `true`；此設定與 `server.memorial_mode` 相互獨立，可分別控制

## 7. `commerce`：兌換碼獎勵

```yaml
commerce:
  redemption_code_reward:
    - item_id: 101
      count: 100
```

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `redemption_code_reward` | 道具 `101`，數量 `100` | 兌換碼獎勵清單 |
| `inherit_code_reward` | 道具 `101`，數量 `100` | 繼承碼獎勵清單，格式相同 |
| `recall_code_reward` | 道具 `101`，數量 `100` | 回流碼獎勵清單，格式相同 |

`item_id` 是遊戲內道具編號，`count` 是發放數量；可列出多筆獎勵並逐筆發放。`item_id` 為 `0` 或 `count` 小於等於 `0` 的項目不會生效，所有項目都無效時會拒絕兌換

三個清單彼此獨立；不需要的欄位可省略

## 8. `log`：日誌檔案

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `dir` | `"./logs"` | 日誌目錄；為空時只輸出到主控台 |
| `max_size_mb` | `20` | 日誌檔輪替的大小（MB） |
| `max_backups` | `10` | 保留的歷史日誌檔數量上限 |
| `max_age_days` | `14` | 歷史日誌保留天數上限 |
| `compress` | `true` | 是否壓縮歷史日誌 |
| `debug` | `false` | 是否輸出收發封包，等同 `-debug` 啟動參數 |

日誌檔名為 `openfield.log`，位於 `dir` 指定的目錄；將 `dir` 設為 `""` 只會輸出到主控台，不影響伺服器運作

日誌可能包含帳號、IP 與連線資訊，公開張貼前請移除敏感內容

## 9. `console`：主控台語言

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `language` | `"en-US"` | 主控台語言，支援 `zh-Hans`、`zh-Hant`、`ja-JP` 與 `en-US` |

`zh-Hans` 輸出簡體中文，`zh-Hant` 輸出繁體中文，`ja-JP` 輸出日文，`en-US` 輸出英文；空值或無法識別的值會回落到 `en-US`

優先順序為：執行期 `language` 指令 > `console.language` > 預設 `en-US`；執行 `language zh-Hans`、`language zh-Hant`、`language ja-JP` 或 `language en-US` 會立即切換，並將值寫回本次啟動使用的設定檔

> [!NOTE]
> 自動寫回只會變更 `console.language`，不會打亂欄位順序、註解或其他鍵<br>
> 詳情請見[主控台指令手冊](console-commands_zh-Hant.md)

## 10. `permission`：預設管理員

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `bootstrap_admin_uids` | 空清單 | 啟動時要授予內建管理員節點的 UID |

開啟儲存後，伺服器會為每個 uid 授予內建管理員節點，重複啟動不會重複寫入
清單為空時不會授予任何管理員，啟動後可用主控台 `op <uid>` 指令授予
預設授予失敗只會寫入一則日誌，不會阻擋啟動

> [!NOTE]
> `op`、`deop` 與 `perm` 的完整用法請見[主控台指令手冊](console-commands_zh-Hant.md)

## 11. `update_check`：啟動時檢查更新

| 鍵 | 預設值 | 說明與建議 |
| --- | --- | --- |
| `enabled` | `true` | 啟動後是否檢查新版本 |

設為 `true` 時，伺服器會在啟動後檢查一次新版本；設為 `false` 時不會自動檢查，已知版本會保持靜默，未知版本仍可能提示手動檢查

伺服器無法連上網際網路時，保持開啟只會在日誌寫入一則檢查失敗訊息，不會阻擋啟動

## 12. 常見設定問題

| 症狀 | 優先檢查 |
| --- | --- |
| 啟動後立即結束並回報缺少協定資料 | `tables_path`、`-tables` 與 `./tables.ofpd` 是否有任一有效 |
| 登入頁回傳 `400 untrusted redirect url` | `oauth_callback_hosts` 是否包含實際使用的 SDK 回呼網域 |
| HTTPS 回報憑證名稱不符 | `tls_extra_hosts` 是否包含實際網域或 IP，以及重新啟動前是否刪除舊憑證 |
| 可以登入但無法進入遊戲 | `public_gate_ip` 與 `public_gate_port` 是否可連線，防火牆與連接埠轉送是否放行 |
| 手機或另一台電腦無法連線 | 是否仍使用 `127.0.0.1`；請改為區域網路 IP，並確認監聽於 `0.0.0.0` |
| 登入頁可公開開啟但資源載入失敗 | `resource_base_urls` 是否為用戶端可連線的位址，公開連接埠是否放行 |
| MySQL 啟動失敗 | 資料庫是否存在、帳號權限是否足夠，以及 `dsn` 中的位址、密碼與資料庫名稱是否正確 |

## 13. 相關文件

- [快速上手](getting-started_zh-Hant.md)
- [用戶端連線與多人遊玩](client-connection_zh-Hant.md)
- [主控台指令手冊](console-commands_zh-Hant.md)
- [常見問題與排錯](faq-troubleshooting_zh-Hant.md)
