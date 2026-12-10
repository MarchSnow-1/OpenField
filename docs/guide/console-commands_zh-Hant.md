# 主控台指令手冊

OpenField 啟動後會開啟互動式主控台
帳號、發放、傳送、靜態表查詢與狀態檢查都在這裡處理
指令名稱與子指令不分大小寫，UID、ID、電子郵件、密碼與關鍵字則依原樣解析

> [!NOTE]
> 範例中的 UID、道具 ID、角色 ID 與世界 ID 都是預留值；請先用 `online`、`ls item`、`ls char` 與 `ls scene` 查詢

## 進入主控台

看到提示字元表示主控台已就緒：

```text
[console] Interactive console ready. Type 'help' to list available commands.
openfield> 
```

輸入 `help` 查看總覽，`?` 是別名，`help <command>` 可顯示單一指令說明
若啟動後仍為英文，執行 `language zh-Hant` 切換為繁體中文（或執行 `language zh-Hans` 切換為簡體中文，`language ja-JP` 切換為日文）

在行編輯模式下，按 `Tab` 可補全指令、子指令與參數，按 `↑` / `↓` 可瀏覽最近 128 筆歷史紀錄

## 指令一覽

| 指令 | 別名 | 用途 | 最小範例 |
| --- | --- | --- | --- |
| `help [command]` | `?` | 顯示總覽或單一指令說明 | `help give` |
| `ping` | 無 | 偵測主控台連線並回傳 pong | `ping` |
| `online` | `list` | 顯示線上玩家、世界、頻道與位址 | `online` |
| `give <uid\|all> item <item_id\|all> [count]` | 無 | 發放道具或全部道具 | `give 100001 item 101 10` |
| `give <uid\|all> <item_id\|all> [count]` | 無 | 原有純數字道具發放 | `give 100001 101 10` |
| `give <uid> char <char_id> [char_id...]` | 無 | 為單一帳號新增角色 | `give 100001 char 101001` |
| `ls <scene\|char\|item> [keyword] [page]` | 無 | 分頁查詢靜態表 | `ls item currency` |
| `tp world <uid\|all> <world_id\|world_name>` | 子指令 `w` | 僅切換世界 | `tp world 100001 9999` |
| `tp channel <uid\|all> <channel_id>` | 子指令 `ch` | 僅切換頻道 | `tp channel 100001 2` |
| `tp <uid\|all> <world_id\|world_name> [channel_id]` | 無 | 同時傳送到指定世界與頻道 | `tp 100001 9999 2` |
| `tp list [keyword]` | 子指令 `worlds`、`scenes` | 列出可傳送世界 | `tp list` |
| `photo reset <uid\|all>` | `photoreset` | 重設照片牆每日上傳額度 | `photo reset all` |
| `tps` | `status` | 顯示 TPS、tick 耗時、封包速率與記憶體 | `tps` |
| `debug [on\|off]` | 無 | 開關完整封包記錄 | `debug on` |
| `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | `lang` | 查看或切換主控台語言 | `language zh-Hant` |
| `op <uid>` | 無 | 授予內建管理員節點 | `op 100001` |
| `deop <uid>` | 無 | 撤銷內建管理員節點 | `deop 100001` |
| `perm` | `perms`、`permissions` | 顯示權限說明（依呼叫者權限過濾） | `perm help` |
| `perm ls` | 無 | 只顯示完整權限樹 | `perm ls` |
| `perm check [uid]` | 無 | 查看自己或有權查詢的玩家的有效權限 | `perm check 100001` |
| `perm node add <uid> <node> [duration]` | 無 | 授予節點，可指定到期時長 | `perm node add 100001 admin.chat.mute 1d1h1m1s` |
| `perm node del\|remove <uid> <node>` | 無 | 撤銷節點 | `perm node del 100001 admin.chat.mute` |
| `perm group add <uid> <group> [duration]` | 無 | 把玩家加入權限組，可指定到期時長 | `perm group add 100001 example 7d` |
| `perm group del\|remove <uid> <group>` | 無 | 把玩家移出權限組 | `perm group del 100001 example` |
| `perm group list\|show\|create\|delete\|node` | 無 | 查看與管理權限組定義與概覽 | `perm group list` |
| `mute <uid> [time]` | 無 | 禁言玩家，預設 1h | `mute 100001 1h` |
| `unmute <uid>` | 無 | 解除玩家禁言 | `unmute 100001` |
| `quit` | `exit`、`stop` | 正常關閉伺服器 | `quit` |

## 帳號管理

帳號是登入頁使用的電子郵件與密碼；遊戲內暱稱在用戶端修改

### 建立帳號

```text
account create <email> <password>
```

範例：`account create owner@example.com StrongPass123`

- 電子郵件長度為 1–128 位元組，且不能與既有帳號重複
- 密碼長度為 4–128 個字元
- 新帳號會指派數字 UID，供 `online`、`give`、`tp` 與 `account` 使用
- `account add` 等同於 `account create`

> [!WARNING]
> 請勿在截圖或 Issue 中放入真實的正式密碼或登入權杖

### 查看帳號

```text
account list
```

`account ls` 是別名
清單會顯示 UID、登入電子郵件、是否已設定密碼，以及帳號是否線上

### 修改密碼

```text
account change <uid> <new_password>
```

範例：`account change 100001 NewStrongPass456`

修改密碼會作廢舊登入權杖，並踢下線上的帳號
`account passwd` 與 `account pwd` 是別名

### 刪除帳號

```text
account del <uid>
```

刪除帳號也會踢下其線上工作階段
`account delete` 與 `account rm` 是別名

> [!WARNING]
> 主控台沒有資源回收筒；刪除前請確認 UID 並備份資料庫

## 查詢靜態表

`ls` 可一次查詢場景、角色與道具，每頁 20 筆，名稱以目前主控台語言顯示

```text
ls <scene|char|item> [keyword] [page]
```

| 類型 | 可接受形式 | 顯示欄位 |
| --- | --- | --- |
| 場景 | `scene`、`scenes` | 場景 ID、顯示名稱、內部場景名 |
| 角色 | `char`、`chars`、`character`、`characters` | 角色 ID 與名稱 |
| 道具 | `item`、`items` | 道具 ID、名稱與標籤 |

舊的根指令 `scenes`、`items`、`worlds` 與 `find` 已移除，會回報未知指令
請統一使用 `ls scene`、`ls item` 等形式

分頁規則：

- 沒有關鍵字或頁碼時，從第 1 頁開始
- 第二個參數為正整數時視為頁碼，不能與關鍵字併用
- 第二個參數不是正整數時視為關鍵字，第三個正整數視為頁碼
- 頁碼超出範圍時會回報目前總頁數

```text
ls scene
ls scene 9999
ls scene Lotta
ls item
ls item currency
ls item weapon
ls item gacha 2
ls char
ls char Fei
```

場景可接受數字 ID、目前語言名稱或內部場景名
角色只會列出設定中標記為顯示的項目
道具分類包含 `currency`、`weapon`、`armor`、`fashion`、`material`、`furniture`、`food`、`poster`、`pet`、`head`、`dyestuff` 與 `expbook`

> [!TIP]
> 以某種語言搜尋名稱前，請先切換到該語言；`ls` 會同時更新名稱欄與表頭

## 發放道具

```text
give <uid|all> item <item_id|all> [count]
```

- `uid` 是目標玩家的數字 UID
- `all` 表示所有線上玩家
- `item_id` 是數字道具 ID，可用 `ls item` 查詢
- 道具位置填 `all` 會發放設定表中的全部道具
- `count` 是正整數，省略時預設為 1

```text
openfield> give 100001 item 101 500
Granted item 101 x500 to uid=100001 (new total=500, online (pushed 1400 PackNotice))
```

若玩家離線但已有角色存檔，回執會顯示「offline (saved to db)」
道具會寫入資料庫，下次登入後仍然存在

實際道具種類數量取決於你的 OFPD 容器

仍支援原有純數字形式：

```text
give <uid|all> <item_id|all> [count]
give 100001 101 2
```

等同於 `give 100001 item 101 2`

> [!WARNING]
> `item all` 會寫入設定表中的所有道具，可能明顯增加資料庫大小並影響經濟；對外伺服器請先在測試帳號確認影響

發放單一道具時，若道具對應角色，會同時解鎖該角色
線上玩家會立即收到背包更新通知
全道具發放依資料庫結果為準，部分依賴實例資料的裝備不會包含在即時推送中

## 發放角色

```text
give <uid> char <char_id> [char_id...]
```

角色發放只接受單一帳號 UID，不支援 `give all char`

```text
openfield> give 100001 char 101001 101002
Account 100001 character grant complete: added 101001 (Example Character A), 101002 (Example Character B); skipped none (new characters appear after relogin)
```

- 可一次列出多個角色 ID，重複的 ID 會先去除
- 所有 ID 都驗證通過後才會寫入；只要有一個未知 ID，整批都會拒絕
- UID 不存在時不會寫入任何角色
- 已擁有的角色會略過，並保留其等級、星級、突破與技能
- 能找到名稱時，回執會在括號中附上目前語言的名稱
- 新角色不會立即推送；目標玩家必須重新登入才可看見

## 場景傳送

每個傳送目標都必須在線上
`all` 表示目前所有線上玩家；單一 UID 離線時會回傳失敗原因

### 僅切換世界

```text
tp world <uid|all> <scene_id|world_name>
tp world 100001 9999
```

`tp w` 是簡寫
若世界 ID 不存在，主控台會建議使用 `ls scene` 查詢合法世界

### 僅切換頻道

```text
tp channel <uid|all> <channel_id>
tp channel 100001 2
```

`tp ch` 是簡寫；頻道必須是正整數，且會保留目前世界

### 同時切換

```text
tp <uid|all> <scene_id|world_name> [channel_id]
tp 100001 9999 2
```

省略頻道時只切換世界並保留目前頻道
使用 `all` 時會逐一處理每位線上玩家

### 列出世界

```text
tp list
tp list Lotta
tp worlds
tp scenes
```

`tp list` 與 `ls scene` 使用相同的世界資料；需要分頁瀏覽全部世界時，建議使用 `ls scene`

> [!TIP]
> 較短的關鍵字可能符合多個世界；需要精確操作時，請先查詢數字 ID

## 重設照片牆額度

```text
photo reset <uid|all>
photoreset <uid|all>
```

`photoreset 100001` 等同於 `photo reset 100001`
`uid` 必須是正整數，`all` 會重設全伺服器玩家今日的上傳額度

## 線上與狀態

### 線上玩家

```text
online
list
```

輸出包含 UID、暱稱、世界 ID、頻道 ID 與連線位址
沒有玩家線上時會明確顯示

### 執行狀態

```text
tps
status
```

```text
Scene Sync TPS : 20.0 / 20  (avg=0.123ms max=0.456ms)
Packet Rate : total=12.5 pkt/s  1203_in=8.0/s  1206_out=8.0/s
Runtime : online=1  channels=1  goroutines=32  heap=18.50MB  uptime=1h2m3s
```

三行分別顯示場景同步 TPS 與 tick 耗時、總封包與 1203/1206 封包速率，以及線上人數與程序狀態

### 完整封包記錄

```text
debug
debug on
debug off
```

不帶參數時切換目前狀態
`on`、`true`、`1` 與 `enable` 會開啟；`off`、`false`、`0` 與 `disable` 會關閉
開啟後會輸出心跳、移動同步、場景廣播與日誌伺服器的完整收發封包
此開關只影響目前程序，不會寫回設定檔
若要在啟動時開啟，請使用 `-debug` 或設定 `log.debug`

## 主控台語言

```text
language
language zh-Hans
language zh-Hant
language ja-JP
language en-US
lang zh-Hant
```

不帶參數時顯示目前語言
切換成功後會寫回本次啟動 `-config` 指定的設定檔：

```text
Language switched to zh-Hant and saved to the config file
```

支援 `zh-Hans`、`zh-Hant`、`ja-JP` 與 `en-US`
設定值為空或無法識別時回落到 `en-US`，執行期切換優先於 `console.language`
切換同時作用於目前工作階段的主控台輸出與後續關服提示，無需重新啟動

若寫回失敗，新語言仍會保留於本次工作階段，並顯示警告：

```text
Language switched to zh-Hant, but saving to the config file failed: <reason>; this session keeps the new language
```

常見原因包括檔案唯讀、目錄沒有寫入權限或 YAML 格式錯誤
處理方式請見[常見問題與排錯](faq-troubleshooting_zh-Hant.md)

## 權限管理

權限樹有四個根節點 `admin`、`help`、`ping` 與 `perm.check`，共註冊 22 個節點
`admin` 下掛 `admin.perm`、`admin.chat` 與各功能節點，完整樹形見下方範例
動態節點 `admin.perm.check.<uid>` 不在註冊清單中，按目標 UID 隱式存在，可單獨授予查詢某位玩家的權限

### 授予與撤銷管理員

```text
op <uid>
op 100001
deop <uid>
```

重複授予同一帳號不會產生額外寫入，撤銷 `admin` 不影響單獨授予的子節點
`op` 與 `deop` 都對應節點 `admin.op`

### 查看權限樹、權限組與有效權限

```text
perm
perm help
help perm
perm ls
perm check
perm check 100001
perm group list
```

不帶參數的 `perm` 會輸出多行權限說明，與 `perm help`、`help perm` 完全相同，本地主控台會顯示全部條目
聊天主控台的 `perm`、`perm help` 與 `help perm` 依呼叫者權限過濾，預設組只會顯示 `perm check` 與 `perm help`，節點與組條目只對持有對應節點的呼叫者顯示
`perm ls` 只輸出權限樹，不帶權限組概覽；在聊天主控台需要 `admin.perm`，沒有此節點時會拒絕執行
`perm group list` 會輸出權限組概覽；`perm check` 查看呼叫者自身的有效權限，`perm check <uid>` 查詢他人時需要 `admin.perm.check.all` 或動態節點 `admin.perm.check.<uid>`
本地伺服器主控台為最高權限，查詢他人時不受上述兩個節點限制；標記 `[直接授予]`、`[組授予（default）]`、`[沿父節點繼承]` 與 `[僅路徑]` 分別表示直接授予、所屬組授予、沿父節點繼承與僅祖先路徑

`perm`、`perm help` 與 `help perm` 輸出的多行說明（本地主控台）:
```text
用法: perm <子命令>
  perm ls                                  以樹形展示完整權限樹
  perm check [uid]                        查看自己或有權查詢的玩家的有效權限
  perm node add <uid> <node> [duration]   授予節點，duration 支援 d/h/m/s 組合，省略為永久
  perm node del|remove <uid> <node>       撤銷玩家節點
  perm group add <uid> <group> [duration] 把玩家加入權限組，duration 省略為永久
  perm group del|remove <uid> <group>            把玩家移出權限組
  perm group list|show|create|delete|node 查看與管理權限組定義
  perm help                                顯示本說明
```

```text
權限樹（22 個節點）:
admin  授權管理員（管理全部節點，包含權限授予與撤銷）
├── admin.perm  權限管理（節點與權限組的增刪及全量查詢）
│   ├── admin.perm.node.add  授予節點（向玩家授予節點，可指定到期時長）
│   ├── admin.perm.node.del  撤銷節點（撤銷玩家已授予的節點）
│   ├── admin.perm.group.add  加入權限組（把玩家加入權限組，可指定到期時長）
│   ├── admin.perm.group.del  移出權限組（把玩家移出權限組）
│   └── admin.perm.check.all  查詢任意權限（查詢任意玩家的有效權限）
├── admin.chat  聊天管理（聊天主控台的管理節點）
│   ├── admin.chat.mute  聊天禁言（在聊天主控台禁言玩家）
│   └── admin.chat.unmute  解除禁言（在聊天主控台解除禁言）
├── admin.give  發放道具與角色（發放道具或角色）
├── admin.tp  傳送玩家（傳送玩家到指定世界或頻道）
├── admin.account  管理帳號（管理帳號與密碼）
├── admin.photo  重設照片額度（重設照片牆每日上傳額度）
├── admin.debug  封包偵錯開關（開關完整封包偵錯記錄）
├── admin.op  管理員授予與撤銷（授予或撤銷管理員）
├── admin.online  查詢線上玩家（查詢線上玩家）
├── admin.ls  查詢靜態表（分頁查詢靜態表）
└── admin.tps  查詢執行狀態（查詢執行狀態與封包速率）
help  說明（查看可用指令與用法）
ping  連線檢測（偵測主控台是否在線）
perm.check  查詢自身權限（查詢自己的有效權限與所屬組）
```

`perm group list` 輸出的權限組概覽:
```text
權限組（1）:
default  預設權限組（全員自動生效）（3 個節點）
    ├── help  說明（查看可用指令與用法）
    ├── ping  連線檢測（偵測主控台是否在線）
    └── perm.check  查詢自身權限（查詢自己的有效權限與所屬組）
```

`perm check` 在有效權限樹之前先輸出直接授予與權限組兩段，每條標注永久或剩餘時長:
```text
uid=100002 的有效權限（3 個節點）:
直接授予（0）:
權限組（1）:
  default  永久
help  說明（查看可用指令與用法）[組授予（default）]
ping  連線檢測（偵測主控台是否在線）[組授予（default）]
perm.check  查詢自身權限（查詢自己的有效權限與所屬組）[組授予（default）]
```

### 授予節點與權限組

```text
perm node add <uid> <node> [duration]
perm node del|remove <uid> <node>
perm group add <uid> <group> [duration]
perm group del|remove <uid> <group>
perm group list|show|create|delete|node add|del
```

歷史節點標識 `chat` 已歸一為 `admin.chat`（聊天管理，含禁言與解禁），`chat.mute` 歸一為 `admin.chat.mute`；需要更多聊天指令時請顯式授予對應的 `admin.*` 節點，節點寫為新標識如 `admin.chat.mute`
`[duration]` 支援 d、h、m、s 組合（如 `1d1h1m1s`），不支援月與年，省略或寫 `forever` 時無到期時間
到期時間會寫入存檔並在到期後自動失效，無需手動撤銷；`perm check` 兩段的剩餘時長按讀取時刻計算，只輸出非零的 d/h/m/s 單位，已過期條目不顯示

```text
直接授予（1）:
  admin.give  剩餘 1h 30m
權限組（2）:
  default  永久
  moderators  剩餘 2h
```

`perm ` 的 Tab 補全給出 `ls`、`check`、`node`、`group` 與 `help`，`perm node ` 給出 `add`、`del`、`remove`，`perm node add <uid> ` 給出節點標識，`perm group add|del|remove|show|create|delete` 後給出權限組標識，`perm group node add|del` 後先給出權限組標識再給出節點標識
判定時沿父鏈查找授予，授予父節點即涵蓋其全部子節點，存檔中只保存實際授予的父節點，不展開子節點
例如授予 `admin` 涵蓋全部 `admin.*`，授予 `admin.perm` 涵蓋節點與組的增刪及全量查詢

### 內建預設組

內建組 `default` 對所有玩家自動生效，包含 `help`、`ping` 與 `perm.check`
因此未額外授權的玩家也能在遊戲內聊天主控台執行 `help`、`ping`、`perm check`，以及只顯示 `perm check` 與 `perm help` 的 `perm` 說明
`default` 不能刪除，也無需手動加入或移出成員

### 禁言與解除

```text
mute 100001
mute 100001 10m
mute 100001 2d12h30m
mute 100001 forever
unmute 100001
```

省略時間時，`mute` 預設為 1h
時間接受 s、m、h、d 任意順序的組合，`forever` 表示無到期時間
禁言期間送出的聊天會回傳失敗狀態，不會寫入歷史或廣播
被禁言的帳號重新登入後仍保持禁言，到期後會自動恢復
`unmute` 會立即恢復聊天

## 遊戲內聊天主控台

好友清單會出現名為「主控台」的內建好友，清單與名片固定顯示為上線，內建預設組保證所有玩家都能使用公開指令

向該好友傳送私聊即為執行主控台指令，輸出會以該好友的私聊分段回覆

```text
help
ping
perm check
online
give 100001 101
```

| 指令 | 需要節點 |
| --- | --- |
| `help` | `help` |
| `ping` | `ping` |
| `perm check`（自己） | `perm.check` |
| `perm check <uid>`（他人） | `admin.perm.check.all` 或動態節點 `admin.perm.check.<uid>` |
| `perm`、`perm help`、`help perm` | 依條目對應節點過濾，預設組僅見 `perm check` 與 `perm help` |
| `perm ls` | `admin.perm` |
| `online` | `admin.online` |
| `ls` | `admin.ls` |
| `tps` | `admin.tps` |
| `mute` | `admin.chat.mute` |
| `unmute` | `admin.chat.unmute` |
| `give` | `admin.give` |
| `tp` | `admin.tp` |
| `account` | `admin.account` |
| `photo` | `admin.photo` |
| `debug` | `admin.debug` |
| `op`、`deop` | `admin.op` |

`quit`、`exit`、`stop`、`language` 與 `lang` 在遊戲內不可用
聊天主控台的 `help` 與 `help <指令>` 只顯示呼叫者有權執行的指令，本地伺服器主控台的 `help` 則顯示完整未過濾的清單；`perm`、`perm help` 與 `help perm` 在聊天側同樣依呼叫者權限過濾
輸入 `ping` 會回傳 `pong（主控台在線）`，可用於確認主控台是否在線
該好友無法刪除或封鎖，相關要求會回傳失敗並附說明；單次輸出最多回覆 8 段、每段 200 字元，超出部分會截斷

## 關閉伺服器

```text
quit
exit
stop
```

三者都會要求正常關閉，並釋放監聽連接埠與資料庫連線
情況允許時請以指令關閉，讓正在寫入的資料能落到磁碟

## 相關文件

- [快速上手](getting-started_zh-Hant.md)
- [完整設定指南](configuration_zh-Hant.md)
- [用戶端連線與多人遊玩](client-connection_zh-Hant.md)
- [常見問題與排錯](faq-troubleshooting_zh-Hant.md)
