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
| `perm [uid]` | `perms`、`permissions` | 権限ツリーまたは指定アカウントへの直接付与を表示 | `perm 100001` |
| `perm grant <uid> <node>` | なし | 指定した権限ノードを付与 | `perm grant 100001 chat.mute` |
| `perm revoke <uid> <node>` | なし | 指定した権限ノードを剥奪 | `perm revoke 100001 chat.mute` |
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

権限ツリーは組み込みの `admin` ノードをルートとし、今後のチャットコンソールから子ノードを追加できます
サーバーコンソール自体は権限チェックを行わず、判定はゲーム内の呼び出し元を対象にします

### 管理者を付与する

```text
op <uid>
op 100001
```

同じアカウントへ重複して付与しても追加の書き込みは発生しません

### 管理者を剥奪する

```text
deop <uid>
deop 100001
```

`admin` を剥奪しても、個別に付与した子ノードは削除されません

### 権限を表示する

```text
perm
perm 100001
perms 100001
permissions 100001
```

UID を省略するとノード、親ノード、名前を一覧表示します
UID を指定すると、そのアカウントへ直接付与したノードだけを表示します
`perms` と `permissions` は `perm` の別名です

### 細かい権限の付与

```text
perm grant 100001 chat.mute
perm revoke 100001 chat.mute
```

`node` には `perm` が表示するノード識別子を指定します
付与と剥奪は指定したノードだけに作用します

### ミュートと解除

```text
mute 100001
mute 100001 10m
mute 100001 2d12h30m
mute 100001 forever
unmute 100001
```

`mute` は時間を省略すると 1h です
時間は s、m、h、d を任意の順序で組み合わせられ、`forever` は永久です
ミュート中のチャットは失敗状態を返し、履歴への書き込みもブロードキャストも行いません
ミュートされたアカウントは再ログイン後も有効で、期限が切れると自動的に解除されます
`unmute` を実行すると直ちにチャットできます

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
