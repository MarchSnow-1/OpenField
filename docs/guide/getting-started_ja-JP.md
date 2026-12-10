# クイックスタートとデプロイ

このガイドでは、OpenField を初めて実行するために必要な準備を順に説明します。プログラムの取得、`tables.ofpd` の生成、サーバーの起動、最初のアカウント作成です

サーバーが正常に起動したら、続いて [クライアント接続とマルチプレイ](client-connection_ja-JP.md) を読んでクライアント接続を完了してください

## 1. 実行前の準備

### 1.1 実行方法を選択する

| 方法 | 適した場面 | 必要な準備 |
| --- | --- | --- |
| Release ビルド済みパッケージ | 開発環境を用意せずにすぐサーバーを開設する | [OpenField Releases](https://github.com/MarchSnow-1/OpenField/releases) から対象プラットフォームのアーカイブをダウンロードして解凍する |
| ソースから実行 | コードを変更する、または最新のコミットを追う | Go（バージョンは `go.mod` に準拠）、Git、リポジトリのソース |

> [!NOTE]
> Release アーカイブにはサーバーのバイナリのみが含まれます。設定をカスタマイズする場合は、リポジトリから `configs/config.example.yaml` を取得してください

### 1.2 外部 `tables.ofpd` を準備する

OpenField はプロトコルデータを内蔵しておらず、利用可能な外部 OFPD コンテナが提供されていない場合はエラーで直接終了します

1. [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) から対象プラットフォームのパーサーをダウンロードします
2. ローカルのゲームクライアントディレクトリを指定して `tables.ofpd` を生成します：

Windows（PowerShell）：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

Linux / macOS：

```bash
./ofpd-parser -client "/path/to/OverField" -out ./tables.ofpd
```

3. 生成した `tables.ofpd` をサーバー起動時の作業ディレクトリに配置するか、パラメータまたは設定でパスを指定します

コンテナパスの読み取り優先順位は次のとおりです：

| 優先順位 | 取得元 | 説明 |
| --- | --- | --- |
| 1 | `-tables <パス>` | 起動パラメータが最優先 |
| 2 | `server.tables_path` | `configs/config.yaml` に記述 |
| 3 | `./tables.ofpd` | 上記 2 つが空の場合、カレント作業ディレクトリの既定ファイルを読み取る |

相対パスは「起動コマンドを実行したカレントディレクトリ」を基準とするため、サーバーのルートディレクトリで起動コマンドを実行することを推奨します

> [!NOTE]
> 必要な OFPD バージョンは対応する [Release](https://github.com/MarchSnow-1/OpenField/releases) の説明を確認してください<br>
> 自身でビルドする場合は `protocoldata/protocoldata.go` の `ContainerFormat` を参照してください

### 1.3 設定を準備する（任意）

設定ファイルを作成しなくても組み込みの既定値で起動できます。ポート、マルチプレイアドレス、データベース、コンソール言語を変更する場合にサンプル設定をコピーしてください：

Windows（PowerShell）：

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux / macOS：

```bash
cp configs/config.example.yaml configs/config.yaml
```

コンソールは既定で英語（`en-US`）を使用します。簡体字中国語で出力する場合は `console.language` を `"zh-Hans"` に変更するか起動後に `language zh-Hans` を実行し、繁体字中国語で出力する場合は `"zh-Hant"` に変更するか `language zh-Hant` を実行し、日本語で出力する場合は `"ja-JP"` に変更するか `language ja-JP` を実行します（いずれも設定ファイルへ自動的に書き戻されます）

## 2. 初回起動

### 2.1 起動コマンド

Windows（Release バイナリの例。ファイル名は実際にダウンロードしたものに合わせてください）：

```pwsh
.\OpenField-vX.Y.Z-windows-amd64.exe -tables .\tables.ofpd
```

Linux / macOS：

```bash
./OpenField-vX.Y.Z-linux-amd64 -tables ./tables.ofpd
```

ソースから直接実行する場合：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

`tables.ofpd` をカレント作業ディレクトリのルートに配置している場合は、`-tables` パラメータを省略できます

### 2.2 起動成功を確認する

既定の en-US では、次の 4 行の待ち受けログが表示されれば、サーバーは準備完了です：

```text
[dispatch] HTTP server listening on 0.0.0.0:18881
[dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
[log-tcp] TCP server listening on [::]:21001
[game-tcp] TCP server listening on [::]:11001
```

### 2.3 4 つのポートの役割

| ポート | プロトコル | 用途 | 説明 |
| --- | --- | --- | --- |
| 18881 | TCP / HTTP | 起動ツールのバージョン確認、サーバー情報、お知らせ、ログイン入口 | クライアント接続に必須 |
| 443 | TCP / HTTPS | HTTPS ログインウィンドウとコールバック | ログインウィンドウに必須。証明書の読み込みに失敗した場合は無効化され、他のポートには影響しません |
| 11001 | TCP | ゲームのメイン接続 | ログイン後にゲームへ入るために必須 |
| 21001 | TCP | クライアントログのアップロード | 任意。開放しなくても通常はプレイに影響しません |

> [!WARNING]
> Linux / macOS では通常のユーザーが 443 ポートを直接バインドできないことが多いため、権限を持つ方法で実行するか、バイナリに低ポートのバインド権限を付与してください

サーバーを停止する場合は、コンソールで `quit` を入力するか、`Ctrl+C` を押して正常終了します

## 3. 最初のアカウントを作成する

サーバーが起動し、対話型コンソールに入ったら、次を入力します：

```text
account create example@example.com ExamplePassword123
```

- `example@example.com`：ログイン用メールアドレス。クライアントのログインウィンドウで使用します
- `ExamplePassword123`：ログインパスワード。長さは 4〜128 文字で、空白を含めないでください（コンソールは空白で引数を分割し、引用符も除去しません）

作成に成功すると、割り当てられた UID が返されます：

```text
アカウントを作成しました email="example@example.com" (uid=1000001)
```

よく使うアカウントコマンドの早見表：

| コマンド | 用途 |
| --- | --- |
| `account create <email> <password>` | アカウントを作成し、UID を割り当てる |
| `account list` | 登録済みアカウントとオンライン状態を確認する |
| `account change <uid> <new_password>` | パスワードを変更し、オンラインセッションを切断する |
| `account del <uid>` | アカウントを削除し、オンラインセッションを切断する |

既定の SQLite を使用する場合、アカウントとセーブデータは `./data/openfield.db` に保存されます。定期的にバックアップしてください

> [!TIP]
> ログイン用メールアドレスは認証にのみ使用します。ゲームに入った後、キャラクターのニックネームは別途設定できます

## 4. よく使う起動パラメータ

| パラメータ | 既定値 | 説明 |
| --- | --- | --- |
| `-config <パス>` | `./configs/config.yaml` | 設定ファイルのパスを指定する |
| `-tables <パス>` | 空 | 外部 `tables.ofpd` を指定する。設定項目より優先される |
| `-debug` | 無効 | 送受信パケットの完全なログを出力する。調査完了後は無効化を推奨 |
| `-h` | - | すべての起動パラメータを表示する |

## 5. 関連ドキュメント

- [クライアント接続とマルチプレイ](client-connection_ja-JP.md)：ドメイン解決、証明書のインストール、マルチプレイポート
- [設定ガイド](configuration_ja-JP.md)：すべての設定項目とシングル/マルチプレイのテンプレート
- [コンソールコマンドマニュアル](console-commands_ja-JP.md)：検索、アイテム/キャラクターの付与、テレポート、日々のメンテナンス
- [よくある質問とトラブルシューティング](faq-troubleshooting_ja-JP.md)：起動失敗、ログインエラー、接続タイムアウトの調査
