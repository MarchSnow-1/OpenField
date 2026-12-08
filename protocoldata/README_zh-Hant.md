# protocoldata/ — OFPD 容器格式與打包工具

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

本目錄定義 OFPD 容器格式、其唯讀存取器與中立的 `ofpack` 打包器，儲存庫不附帶任何資料檔

## 本目錄提供什麼

| 內容 | 位置 |
| --- | --- |
| 容器格式與讀寫 API | `protocoldata.go` |
| 容器內容傾印 | `inspect.go` |
| 描述子註冊表 | `descriptors.go` |
| 列與訊息轉換 | `rowjson.go` |
| 中立打包器 | `cmd/ofpack` |

## 資料來源

伺服器需要 OFPD 容器，而容器由使用者從自己持有的資料產生

本儲存庫不附帶、不提供任何第三方遊戲資料；你可以使用獨立的 [OFPD-Parser](https://github.com/MarchSnow-1/OFPD-Parser) 工具在本機產生容器（見其 [Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) 頁面），或以 `cmd/ofpack` 從通用輸入組裝

抽取作業由使用者自行負責，相關權利均歸權利人所有

## 如何打包

`ofpack` 只接受通用輸入：描述子位元組、列集 JSON，以及選用的文字與場景列集

```bash
go run ./cmd/ofpack -descriptors ./net_descriptors.bin -rows ./rows -source-version example -out ./tables.ofpd
```

| 參數 | 意義 |
| --- | --- |
| `-descriptors` | 網路協定 FileDescriptorSet，必填 |
| `-cfg-descriptors` | 設定 FileDescriptorSet，選用 |
| `-rows` | 列集目錄，去掉副檔名的檔名會成為段索引鍵 |
| `-texts` / `-scene-assets` | 選用的文字與場景列集 JSON |
| `-source-version` | 來源資料版本，必填 |
| `-producer-version` | 產生工具版本，省略時為 `unknown` |
| `-out` | 容器輸出路徑，必填 |

## 容器格式

```
magic           4 bytes    fixed to "OFPD"
format version  varbytes   semantic version, this build writes 1.3.0
source version  varbytes   data source version
producer version varbytes  the producing tool version
section count   uint16     number of following section entries
──── per section ────
section name    varbytes   for example net_descriptors / tables
section type    uint8      1 raw bytes, 2 JSON row set
raw length      uint64     payload bytes after decompression
stored length   uint64     payload bytes as stored
payload                    gzip-compressed bytes
```

慣例：

- 多位元組整數為小端序，可變長值（varbytes）是 LEB128 長度前綴加上原始 UTF-8 位元組
- `JSON 列集` 的內容是「名稱 → 列陣列」的物件，每一列將欄位名稱對應到值
- `tables` 段的索引鍵形如 `Table.Sheet`，例如 `Item.Item`
- 讀取端會略過未知的段名稱與段型別，列中的未知欄位也會被忽略
- 讀取端接受同一主版本內 1.3.0 以上的版本，其他主版本會被拒絕

## 版本策略

伺服器版本要求容器達到或高於其目標格式，較舊的容器會被拒絕並提示重新產生

產生工具版本只會出現在啟動日誌與傾印中，不參與拒絕判定；較高的次版本增加能力，較高的修補版本修正行為

## 使用注意

請勿手動編輯容器；內容需要變更時請重新打包

容器與中間檔案請放在儲存庫外或 `.dev/` 下，不要提交
