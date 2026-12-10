# コンソールコマンドマニュアル

OpenField は起動後にインタラクティブコンソールを開きます
アカウント、付与、テレポート、静的テーブルの検索、状態確認はすべてここで行います
コマンド名とサブコマンドは大文字小文字を区別せず、UID、ID、メールアドレス、パスワード、キーワードは入力どおりに解析されます

> [!NOTE]
> 例に登場する UID、アイテム ID、キャラクター ID、ワールド ID はすべてプレースホルダーです。まず `online`、`ls item`、`ls char`、`ls scene` で確認してください

## コンソールを開く

プロンプトが表示されれば、コンソールは準備完了です：

```text
[console] Interactive console ready. Type 'help' to list available commands.
openfield> 
```

まず `help` で一覧を表示します。`?` は別名で、`help <コマンド>` は個別のヘルプを表示します
起動後も英語のままの場合は、`language zh-Hans`、`language zh-Hant`、`language ja-JP` を実行して言語を切り替えてください

行編集モードでは `Tab` でコマンド、サブコマンド、引数を補完し、`↑` / `↓` で直近 128 件の履歴を参照できます

## コマンド早見表

| コマンド | 別名 | 用途 | 最短例 |
| --- | --- | --- | --- |
| `help [コマンド]` | `?` | 一覧または個別ヘルプを表示 | `help give` |
| `ping` | なし | コンソールがオンラインか確認し pong を返す | `ping` |
| `online` | `list` | オンラインプレイヤー、ワールド、チャネル、アドレスを表示 | `online` |
| `give <uid\|all> item <item_id\|all> [count]` | なし | アイテムまたは全アイテムを付与 | `give 100001 item 101 10` |
| `give <uid\|all> <item_id\|all> [count]` | なし | 旧形式の数値アイテム付与 | `give 100001 101 10` |
| `give <uid> char <char_id> [char_id...]` | なし | 1 つのアカウントにキャラクターを追加 | `give 100001 char 101001` |
| `ls <scene\|char\|item> [キーワード] [ページ]` | なし | 静的テーブルをページ単位で検索 | `ls item currency` |
| `tp world <uid\|all> <ワールドID\|ワールド名>` | サブコマンド `w` | ワールドだけを切り替え | `tp world 100001 9999` |
| `tp channel <uid\|all> <チャネル番号>` | サブコマンド `ch` | チャネルだけを切り替え | `tp channel 100001 2` |
| `tp <uid\|all> <ワールドID\|ワールド名> [チャネル番号]` | なし | ワールドとチャネルをまとめて移動 | `tp 100001 9999 2` |
| `tp list [キーワード]` | サブコマンド `worlds`、`scenes` | 移動可能なワールドを一覧表示 | `tp list` |
| `photo reset <uid\|all>` | `photoreset` | フォトウォールの 1 日あたりのアップロード上限をリセット | `photo reset all` |
| `tps` | `status` | TPS、tick 時間、パケットレート、メモリを表示 | `tps` |
| `debug [on\|off]` | なし | 全パケットログを切り替え | `debug on` |
| `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | `lang` | コンソール言語を表示または切り替え | `language zh-Hant` |
| `op <uid>` | なし | 組み込みの管理者ノードを付与 | `op 100001` |
| `deop <uid>` | なし | 組み込みの管理者ノードを剥奪 | `deop 100001` |
| `perm` | `perms`、`permissions` | 権限ヘルプを表示（呼び出し元の権限でフィルタ） | `perm help` |
| `perm ls` | なし | 権限ツリーだけを表示 | `perm ls` |
| `perm check [uid]` | なし | 自身または照会権限のあるプレイヤーの有効な権限を表示 | `perm check 100001` |
| `perm node add <uid> <node> [duration]` | なし | ノードを付与し、任意で有効期限を指定 | `perm node add 100001 admin.chat.mute 1d1h1m1s` |
| `perm node del\|remove <uid> <node>` | なし | プレイヤーのノードを剥奪 | `perm node del 100001 admin.chat.mute` |
| `perm group add <uid> <group> [duration]` | なし | プレイヤーを権限グループへ追加し、任意で有効期限を指定 | `perm group add 100001 example 7d` |
| `perm group del\|remove <uid> <group>` | なし | プレイヤーを権限グループから削除 | `perm group del 100001 example` |
| `perm group list\|show\|create\|delete\|node` | なし | 権限グループ定義と概要を表示・管理 | `perm group list` |
| `mute <uid> [time]` | なし | プレイヤーをミュートし、時間を省略すると 1h | `mute 100001 1h` |
| `unmute <uid>` | なし | プレイヤーのミュートを解除 | `unmute 100001` |
| `quit` | `exit`、`stop` | サーバーを正常終了 | `quit` |

## アカウント管理

アカウントはログインページで使うメールアドレスとパスワードです。ゲーム内のニックネームはクライアント側で変更します

### アカウントを作成する

```text
account create <email> <password>
```

例：`account create owner@example.com StrongPass123`

- メールアドレスは 1〜128 バイトで、既存のアカウントと重複できません
- パスワードは 4〜128 文字です
- 新しいアカウントには数値の UID が割り当てられ、`online`、`give`、`tp`、`account` で使用します
- `account add` は `account create` と同じです

> [!WARNING]
> 本番環境の実際のパスワードやログイントークンを、スクリーンショットや Issue に書き込まないでください

### アカウントを表示する

```text
account list
```

`account ls` は別名です
一覧には UID、ログインメールアドレス、パスワード設定の有無、オンライン状態が表示されます

### パスワードを変更する

```text
account change <uid> <new_password>
```

例：`account change 100001 NewStrongPass456`

パスワードを変更すると古いログイントークンは無効になり、オンラインのアカウントは切断されます
`account passwd` と `account pwd` は別名です

### アカウントを削除する

```text
account del <uid>
```

アカウントを削除すると、オンラインセッションも同時に切断されます
`account delete` と `account rm` は別名です

> [!WARNING]
> コンソールにごみ箱はありません。実行前に UID を確認し、データベースをバックアップしてください

## 静的テーブルを検索する

`ls` はシーン、キャラクター、アイテムをまとめて検索します。1 ページ 20 件で、現在のコンソール言語で名前を表示します

```text
ls <scene|char|item> [キーワード] [ページ]
```

| 種類 | 使用できる表記 | 表示内容 |
| --- | --- | --- |
| シーン | `scene`、`scenes` | シーン ID、表示名、内部シーン名 |
| キャラクター | `char`、`chars`、`character`、`characters` | キャラクター ID と名前 |
| アイテム | `item`、`items` | アイテム ID、名前、タグ |

旧来の `scenes`、`items`、`worlds`、`find` ルートコマンドは削除されており、未知のコマンドとして表示されます
`ls scene`、`ls item` などの形式に統一してください

ページ送りの規則：

- キーワードもページも省略した場合は 1 ページ目から始まります
- 2 番目の引数が正の整数ならページ番号として扱われ、この場合はキーワードを指定できません
- 2 番目の引数が正の整数でなければキーワードとして扱われ、3 番目の正の整数がページ番号になります
- ページ番号が範囲外の場合は、現在の総ページ数が表示されます

```text
ls scene
ls scene 9999
ls scene 罗塔
ls item
ls item currency
ls item 武器
ls item 抽卡 2
ls char
ls char 菲
```

シーンは数値 ID、現在の言語の名前、内部シーン名をサポートします
キャラクターは設定で表示対象になっているものだけが一覧に現れます
アイテムの分類には `currency`、`weapon`、`armor`、`fashion`、`material`、`furniture`、`food`、`poster`、`pet`、`head`、`dyestuff`、`expbook` があります

> [!TIP]
> 特定の言語の名前で検索する前に、その言語へ切り替えてください。`ls` は名前の列とヘッダーも同時に切り替えます

## アイテムを付与する

```text
give <uid|all> item <item_id|all> [count]
```

- `uid` は対象プレイヤーの数値 UID です
- `all` はオンラインの全プレイヤーを意味します
- `item_id` はアイテムの数値 ID で、先に `ls item` で検索できます
- `item` の位置の `all` は、設定テーブル内の全アイテムを付与することを意味します
- `count` は正の整数で、省略時は 1 です

```text
openfield> give 100001 item 101 500
Granted item 101 x500 to uid=100001 (new total=500, online (pushed 1400 PackNotice))
```

プレイヤーがオフラインでもキャラクターのセーブデータがある場合、応答には `offline (saved to db)` と表示されます
アイテムはデータベースへ書き込まれ、次回ログイン時にも保持されます

実際の種類数は使用する OFPD コンテナによって異なります

旧形式の数値だけの書き方も引き続き使用できます：

```text
give <uid|all> <item_id|all> [count]
give 100001 101 2
```

これは `give 100001 item 101 2` と同じです

> [!WARNING]
> `item all` は設定テーブル内のすべてのアイテムを書き込むため、データベース容量を大幅に増やし、経済バランスに影響する可能性があります。本番サーバーでは、まずサブアカウントで影響を確認してください

単品付与でアイテムがキャラクターに関連付けられている場合、対応するキャラクターも同時に解放されます
オンラインのプレイヤーには、インベントリ更新の通知が直ちに届きます
全アイテム付与はデータベースへの保存結果が基準で、インスタンスデータに依存する一部の装備は即時通知に含まれません

## キャラクターを付与する

```text
give <uid> char <char_id> [char_id...]
```

キャラクター付与は単一アカウントの UID だけを受け付け、`give all char` には対応していません

```text
openfield> give 100001 char 101001 101002
Account 100001 character grant complete: added 101001 (Example Character A), 101002 (Example Character B); skipped none (new characters appear after relogin)
```

- 複数のキャラクター ID を一度に指定でき、重複した ID は事前に除去されます
- すべての ID が検証を通過してから書き込まれ、未知の ID が 1 つでもあるとバッチ全体が書き込まれません
- UID が存在しない場合は、どのキャラクターも書き込まれません
- 所持済みのキャラクターはスキップされ、レベル、星数、突破、スキルは変更されません
- 応答では、名前を取得できる場合に現在の言語の括弧付き名称が添えられます
- 新しく追加されたキャラクターは即時通知されず、対象プレイヤーが再ログインすると表示されます

## シーンテレポート

テレポート先はすべてオンラインである必要があります
`all` は現在のオンラインプレイヤー全員を意味し、単一の UID がオンラインでない場合は失敗理由が返されます

### ワールドだけを切り替える

```text
tp world <uid|all> <scene_id|ワールド名>
tp world 100001 9999
```

`tp w` は短縮形です
ワールド ID が存在しない場合は、`ls scene` で有効なワールドを確認するよう表示されます

### チャネルだけを切り替える

```text
tp channel <uid|all> <channel_id>
tp channel 100001 2
```

`tp ch` は短縮形です。チャネル番号は正の整数である必要があり、切り替え時は現在のワールドを維持します

### まとめて切り替える

```text
tp <uid|all> <scene_id|ワールド名> [channel_id]
tp 100001 9999 2
```

チャネル番号を省略した場合はワールドだけを切り替え、現在のチャネルを維持します
対象が `all` の場合は、オンラインの全プレイヤーを 1 人ずつ処理します

### ワールドを一覧表示する

```text
tp list
tp list 罗塔
tp worlds
tp scenes
```

`tp list` と `ls scene` は同じワールドデータを使用します。すべてのワールドをページ単位で確認する場合は `ls scene` を優先してください

> [!TIP]
> 短いキーワードは複数のワールドに一致することがあります。正確に指定したい場合は、先に数値 ID を確認してください

## フォトウォールの上限をリセットする

```text
photo reset <uid|all>
photoreset <uid|all>
```

`photoreset 100001` と `photo reset 100001` は同じです
`uid` は正の整数である必要があり、`all` は全サーバーのプレイヤーの当日のアップロード枠をリセットします

## オンライン状態と実行状態

### オンラインプレイヤー

```text
online
list
```

出力には UID、ニックネーム、ワールド ID、チャネル番号、接続アドレスが含まれます
オンラインのプレイヤーがいない場合は、その旨が明示されます

### 実行状態

```text
tps
status
```

```text
Scene Sync TPS : 20.0 / 20  (avg=0.123ms max=0.456ms)
Packet Rate : total=12.5 pkt/s  1203_in=8.0/s  1206_out=8.0/s
Runtime : online=1  channels=1  goroutines=32  heap=18.50MB  uptime=1h2m3s
```

3 行はそれぞれ、シーン同期 TPS と tick 時間、全体および 1203/1206 のパケットレート、オンライン人数とプロセス状態を表します

### 全パケットログ

```text
debug
debug on
debug off
```

引数を省略すると状態を切り替えます
`on`、`true`、`1`、`enable` で有効になり、`off`、`false`、`0`、`disable` で無効になります
有効にすると、ハートビート、移動同期、シーン放送、ログサーバーの送受信パケットがすべて出力されます
このスイッチは現在のプロセスにだけ影響し、設定ファイルには書き戻されません
起動時に既定で有効にする場合は、`-debug` を使用するか `log.debug` を設定してください

## コンソール言語

```text
language
language zh-Hans
language zh-Hant
language ja-JP
language en-US
lang zh-Hans
```

引数を省略すると現在の言語を表示します
切り替えに成功すると、今回の起動で `-config` が指す設定ファイルへ書き戻されます：

```text
Language switched to zh-Hans and saved to the config file
```

`zh-Hans`、`zh-Hant`、`ja-JP`、`en-US` をサポートします
設定値が空または認識できない場合は `en-US` にフォールバックし、実行時の切り替えは `console.language` より優先されます
切り替えは再起動なしで、現在のセッションのコンソール出力と以降のシャットダウン通知に反映されます

書き戻しに失敗した場合は、今回のセッションでは新しい言語を維持し、警告を表示します：

```text
Language switched to zh-Hans, but saving to the config file failed: <reason>; this session keeps the new language
```

一般的な原因は、ファイルが読み取り専用、ディレクトリに書き込み権限がない、YAML が壊れている、などです
対処方法は [よくある問題とトラブルシューティング](faq-troubleshooting_ja-JP.md) を参照してください

## 権限管理

権限ツリーには `admin`、`help`、`ping`、`perm.check` の 4 つのルートがあり、登録ノードは 22 個です
`admin` の下に `admin.perm`、`admin.chat` と各機能ノードが続き、完全なツリーは下の例に示します
動的ノード `admin.perm.check.<uid>` は登録されず、対象 UID ごとに暗黙に存在し、単独で付与できます

### 管理者の付与と剥奪

```text
op <uid>
op 100001
deop <uid>
```

同じアカウントへ重複して付与しても追加の書き込みは発生せず、`admin` を剥奪しても個別に付与した子ノードには影響しません
`op` と `deop` はどちらもノード `admin.op` に対応します

### 権限ツリー、権限グループ、有効な権限を表示する

```text
perm
perm help
help perm
perm ls
perm check
perm check 100001
perm group list
```

引数なしの `perm` は複数行の権限ヘルプを表示し、`perm help`、`help perm` と完全に同じで、ローカルコンソールでは全項目を表示します
チャットコンソールの `perm`、`perm help`、`help perm` は呼び出し元の権限でフィルタされ、既定グループでは `perm check` と `perm help` だけが表示され、ノードとグループの項目は対応するノードを持つ呼び出し元にだけ表示されます
`perm ls` は権限ツリーだけを表示し、権限グループの概要は含みません。チャットコンソールでは `admin.perm` が必要で、このノードがない場合は拒否されます
`perm group list` は権限グループの概要を表示します。`perm check` は呼び出し元自身の有効な権限を表示し、`perm check <uid>` で他人を照会する場合は `admin.perm.check.all` または動的ノード `admin.perm.check.<uid>` が必要です
ローカルサーバーコンソールは最高権限として扱われ、他人の照会で上記 2 ノードの制限を受けません。`[直接付与]`、`[グループ付与（default）]`、`[親ノードから継承]`、`[経路のみ]` はそれぞれ直接付与、所属グループによる付与、親ノードからの継承、祖先経路のみを表します

`perm`、`perm help`、`help perm` の複数行ヘルプ（ローカルコンソール）:
```text
使い方: perm <サブコマンド>
  perm ls                                  権限ツリーを表示します
  perm check [uid]                        自身または照会権限のあるプレイヤーの有効な権限を表示します
  perm node add <uid> <node> [duration]   ノードを付与します。duration は d/h/m/s の組み合わせで、省略時は永久です
  perm node del|remove <uid> <node>       プレイヤーのノードを剥奪します
  perm group add <uid> <group> [duration] プレイヤーを権限グループへ追加します。duration 省略時は永久です
  perm group del|remove <uid> <group>            プレイヤーを権限グループから削除します
  perm group list|show|create|delete|node 権限グループ定義を表示・管理します
  perm help                                このヘルプを表示します
```

```text
権限ツリー（22 ノード）:
admin  権限管理者（すべてのノードを管理し、権限の付与と剥奪を含みます）
├── admin.perm  権限管理（ノードとグループの増減および全量照会）
│   ├── admin.perm.node.add  ノード付与（プレイヤーへノードを付与し、任意で有効期限を指定します）
│   ├── admin.perm.node.del  ノード剥奪（プレイヤーから付与済みノードを剥奪します）
│   ├── admin.perm.group.add  グループ追加（プレイヤーをグループへ追加し、任意で有効期限を指定します）
│   ├── admin.perm.group.del  グループ削除（プレイヤーをグループから削除します）
│   └── admin.perm.check.all  任意権限の照会（任意のプレイヤーの有効な権限を照会します）
├── admin.chat  チャット管理（チャットコンソールの管理ノード）
│   ├── admin.chat.mute  チャットミュート（チャットコンソールからプレイヤーをミュートします）
│   └── admin.chat.unmute  ミュート解除（チャットコンソールからミュートを解除します）
├── admin.give  アイテムとキャラクターの付与（アイテムまたはキャラクターを付与します）
├── admin.tp  プレイヤー転送（プレイヤーを指定のワールドやチャンネルへ転送します）
├── admin.account  アカウント管理（アカウントとパスワードを管理します）
├── admin.photo  写真上限リセット（写真壁の 1 日のアップロード上限をリセットします）
├── admin.debug  パケットデバッグ（全パケットのデバッグログを切り替えます）
├── admin.op  管理者の付与と剥奪（管理者を付与または剥奪します）
├── admin.online  オンライン照会（オンラインプレイヤーを照会します）
├── admin.ls  静的テーブル照会（静的テーブルをページ単位で照会します）
└── admin.tps  実行状態照会（実行状態とパケットレートを照会します）
help  ヘルプ（利用できるコマンドと使い方を表示します）
ping  疎通確認（コンソールがオンラインか確認します）
perm.check  自身の権限照会（自身の有効な権限と所属グループを照会します）
```

`perm group list` の権限グループ概要:
```text
権限グループ（1）:
default  既定の権限グループ（全員に自動適用）（3 ノード）
    ├── help  ヘルプ（利用できるコマンドと使い方を表示します）
    ├── ping  疎通確認（コンソールがオンラインか確認します）
    └── perm.check  自身の権限照会（自身の有効な権限と所属グループを照会します）
```

`perm check` は有効な権限ツリーの前に直接付与と権限グループの2セクションを出力し、各項目に無期限または残り時間を表示します:
```text
uid=100002 の有効な権限（3 ノード）:
直接付与（0）:
権限グループ（1）:
  default  無期限
help  ヘルプ（利用できるコマンドと使い方を表示します）[グループ付与（default）]
ping  疎通確認（コンソールがオンラインか確認します）[グループ付与（default）]
perm.check  自身の権限照会（自身の有効な権限と所属グループを照会します）[グループ付与（default）]
```

### ノードと権限グループを付与する

```text
perm node add <uid> <node> [duration]
perm node del|remove <uid> <node>
perm group add <uid> <group> [duration]
perm group del|remove <uid> <group>
perm group list|show|create|delete|node add|del
```

旧ノード識別子 `chat` は `admin.chat`（チャット管理。ミュートと解除を含む）に正規化され、`chat.mute` は `admin.chat.mute` に正規化されます。その他のチャットコマンドが必要な場合は、対応する `admin.*` ノードを明示的に付与してください。ノードは `admin.chat.mute` のような新しい識別子で指定します
`[duration]` は d、h、m、s の組み合わせ（例: `1d1h1m1s`）に対応し、月と年には対応していません。省略するか `forever` を指定すると有効期限はありません
有効期限は保存され、期限が切れると自動的に無効になります。手動で剥奪する必要はありません。`perm check` の両セクションの残り時間は読み取り時点に計算され、非ゼロの d/h/m/s 単位だけを表示し、期限切れの項目は表示されません

```text
直接付与（1）:
  admin.give  残り 1h 30m
権限グループ（2）:
  default  無期限
  moderators  残り 2h
```

`perm ` の Tab 補完では `ls`、`check`、`node`、`group`、`help` が候補になり、`perm node ` では `add`、`del`、`remove` が候補になります。`perm node add <uid> ` ではノード ID が候補になります。`perm group add|del|remove|show|create|delete` の後では権限グループ ID が候補になり、`perm group node add|del` の後では先に権限グループ ID、続いてノード ID が候補になります
判定時は親チェーンをたどって付与を探すため、親ノードを付与するとその子ノードすべてを満たします。保存されるのは実際に付与した親ノードだけで、子ノードには展開されません
例えば `admin` を付与するとすべての `admin.*` を満たし、`admin.perm` を付与するとノードとグループの増減および全量照会を満たします

### 組み込みの既定グループ

組み込みグループ `default` はすべてのプレイヤーに自動で適用され、`help`、`ping`、`perm.check` を含みます
そのため、追加の授権がないプレイヤーでもゲーム内チャットコンソールで `help`、`ping`、`perm check` と、`perm check` と `perm help` だけを表示する `perm` ヘルプを実行できます
`default` は削除できず、手動で追加したりメンバーから外したりする必要もありません

### ミュートと解除

```text
mute 100001
mute 100001 10m
mute 100001 2d12h30m
mute 100001 forever
unmute 100001
```

`mute` は時間を省略すると 1h です
時間は s、m、h、d を任意の順序で組み合わせられ、`forever` は有効期限なしを表します
ミュート中のチャットは失敗状態を返し、履歴への書き込みもブロードキャストも行いません
ミュートされたアカウントは再ログイン後も有効で、期限が切れると自動的に解除されます
`unmute` を実行すると直ちにチャットできます

## ゲーム内チャットコンソール

フレンド一覧に「コンソール」という組み込みフレンドが表示され、一覧とカードではオンラインとして扱われます。組み込みの既定グループにより、すべてのプレイヤーが公開コマンドを利用できます

そのフレンドへプライベートメッセージを送るとコンソールコマンドとして実行され、出力は同じフレンドからの分割プライベートメッセージで返ります

```text
help
ping
perm check
online
give 100001 101
```

| コマンド | 必要なノード |
| --- | --- |
| `help` | `help` |
| `ping` | `ping` |
| `perm check`（自身） | `perm.check` |
| `perm check <uid>`（他人） | `admin.perm.check.all` または動的ノード `admin.perm.check.<uid>` |
| `perm`、`perm help`、`help perm` | 項目ごとの対応ノードでフィルタされ、既定グループでは `perm check` と `perm help` だけを表示 |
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

`quit`、`exit`、`stop`、`language`、`lang` はゲーム内では利用できません
チャットコンソールの `help` と `help <コマンド>` は、呼び出し元が実行できるコマンドだけを表示します。ローカルサーバーコンソールの `help` は、フィルタなしの完全な一覧を表示します。チャット側の `perm`、`perm help`、`help perm` も呼び出し元の権限でフィルタされます
`ping` を入力すると `pong（コンソールはオンライン）` が返り、コンソールがオンラインか確認できます
このフレンドは削除もブロックもできず、そのような要求は失敗し説明が返ります。1 回のコマンドにつき最大 8 分割・各 200 文字まで返信し、超過分は切り詰めます

## サーバーを終了する

```text
quit
exit
stop
```

いずれも正常終了を要求し、待受ポートとデータベース接続を解放します
書き込み中のデータが保存されずに失われることを避けるため、コマンドからの終了をおすすめします

## 関連ドキュメント

- [クイックスタート](getting-started_ja-JP.md)
- [設定ガイド](configuration_ja-JP.md)
- [クライアント接続とマルチプレイ](client-connection_ja-JP.md)
- [よくある問題とトラブルシューティング](faq-troubleshooting_ja-JP.md)
