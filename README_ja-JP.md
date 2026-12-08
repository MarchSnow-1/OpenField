<div align="center">
  <h1 align="center">
    <!-- <img src="icons/icon.png" width="256" alt="icon"/><br/> -->
    OpenField
  </h1>

  <p>
    <strong>Go</strong> で実装した高性能な <strong>OverField</strong> サーバー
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

## 免責事項

> [!IMPORTANT]
> This project is not affiliated with or endorsed by OverField / INUTAN / NEKOTAN / Sichuan Xingqiling Information Technology Co., Ltd.

ご注意ください：

- 本プロジェクトは OverField のネットワークプロトコルを対象とし、ゲーム本体を変更せずに互換性のある外部サーバーを提供します
- 本プロジェクトは個人学習のみを目的としており、商用運用や収益化を目的としたプライベートサーバーの運用には使用できません
- 本プロジェクトはサードパーティのゲームデータを同梱・提供しておらず、すべての権利は権利者に帰属します
- 本プロジェクトは「現状のまま」提供され、開発者および貢献者は一切の保証を行いません。本プロジェクトの使用によって生じた結果は、すべて利用者の責任となります

**本プロジェクトを使用した時点で、上記の内容を読み、理解し、同意したものとみなされます**

## 概要

OpenField は OverField のネットワークプロトコルを扱う **スタンドアロンサーバー** です

OverField Global Steam クライアントのネットワークプロトコルに対して独自に開発されており、クライアントには変更を加えません

### 現在の互換対象

- ゲームバージョン `2026-10-24-12-00-58`
- リソースバージョン `2026-11-25-17-28-12`

## 機能の実装状況

### 🛠️ 一部実装済み（WIP）

キャラクター育成、装備育成、ガチャとルーレット、ショップとギフトパック、ダンジョンと深淵、オープンワールド探索と採集、生活スキル、ハウジングと家具配置、庭園へのいいね、テキストチャット、スタンプ、シングルプレイおよびマルチプレイのアクション

### ✅ 実装済み

ログイン、キャラクター選択、チーム編成、シーン入場、シーン内移動、インベントリと倉庫、メール、フォトウォール、祝福の樹

### ❌ 未実装

過去のイベント、サインインとイベント、デイリー・ウィークリークエスト、メインストーリーと依頼クエスト、ペット、マルチプレイミニゲーム

> [!NOTE]
> この一覧はすべてを網羅していません。不足部分を補う Issue や Pull Request を歓迎します

## サーバーの起動

### 0. 外部 OFPD コンテナを用意する

OpenField はプロトコルデータを同梱しておらず、外部の OFPD コンテナがない場合は起動を拒否します

1. [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) からお使いのプラットフォーム向けのビルド済みバイナリをダウンロードします（[OFPD-Parser](https://github.com/MarchSnow-1/OFPD-Parser) も参照）
2. ローカルのクライアントディレクトリを指定して実行し、`tables.ofpd` を生成します：

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

3. `tables.ofpd` を OpenField の作業ディレクトリに配置するか、カスタムパスを指定します。参照の優先順位は `-tables` > `server.tables_path`（`configs/config.yaml`）> `./tables.ofpd` です

> [!NOTE]
> 必要な OFPD バージョンは対応する [Release](https://github.com/MarchSnow-1/OpenField/releases) ノートを確認してください<br>
> ソースからビルドする場合は [protocoldata/protocoldata.go](protocoldata/protocoldata.go#L51) の `ContainerFormat` を参照してください<br>
> 形式の詳細と `cmd/ofpack` は [protocoldata/README_ja-JP.md](protocoldata/README_ja-JP.md) を参照してください

### 1. 起動

Go がインストールされた任意のマシンで実行します：

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

Release ビルドを使用する場合は、ダウンロードしたバイナリを実行してください

例（Windows）：

```pwsh
.\bin\openfield.exe -tables .\tables.ofpd
```

次のような出力が表示されれば、サーバーが対応するポートで待ち受けています：

```
2026/11/30 00:52:04.123456 [dispatch] HTTP server listening on 0.0.0.0:18881
2026/11/30 00:52:04.123456 [dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
2026/11/30 00:52:04.123456 [log-tcp] TCP server listening on [::]:21001
2026/11/30 00:52:04.123456 [game-tcp] TCP server listening on [::]:11001
```

`dispatch` の `18881` 番ポートは HTTP インターフェースで、`client_hot_update` や `get_login_url_list` などのエンドポイントをゲームランチャーに提供します

`443` 番の HTTPS OAuth ポートは同じルートを TLS 経由で提供し、主に WebView のログインウィンドウから呼び出されます。このポートは任意で、証明書の読み込みに失敗した場合は無効化されますが、`18881` 番には影響しません

`21001` 番の `log-tcp` はクライアントのログアップロード用チャネルで、必須ではありません

`11001` 番の `game-tcp` はゲーム通信を担うメイン接続です

### 2. アカウントを作成する

起動するとサーバーは対話型コンソールを開きます。次を入力してください：

```
account create
```

メールアドレスとパスワードを入力するよう求められます。この認証情報が OAuth ウィンドウでのサインインに使用されます

### 3. 接続

クライアントの Dispatch ドメイン（`dsp-global-of.inutan.com`）と SDK ログインドメイン（`sdkapi-of-global.inutan.com`）を、サーバーを実行しているマシンの IP アドレスに向けてください

どちらのポートもクライアントのリクエスト URL にハードコードされているため、サーバーは `18881` と `443` を維持する必要があります。ポートを変更する場合は、手前に追加の転送レイヤーが必要です

> [!TIP]
> クライアント側でプロセスレベルのプロキシを実行し、信頼されたルート証明書をインポートして通信を中継・リダイレクトできます

次に、以下の設定をサーバー設定に追加して再起動します：

```yaml
dispatch:
  listen_addr: "0.0.0.0:18881" # ログインやお知らせ向けの HTTP インターフェース
  oauth_listen_addr: "0.0.0.0:443" # ログインウィンドウが使用する HTTPS ポート
  public_gate_ip: "サーバーを実行しているマシンの IP" # クライアントに渡すゲーム接続先
  public_log_ip: "サーバーを実行しているマシンの IP" # クライアントに渡すログアップロード先
  tls_extra_hosts: # 自己署名証明書の SAN に追加するホストと IP。クライアントが実際にアクセスするドメインを指定してください。未指定の場合、証明書には既定の SAN のみが含まれ、未改変のクライアントはホスト名の不一致により接続を拒否します
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts: # コールバックと認証情報の受信を許可するドメイン
    - "sdkapi-of-global.inutan.com"

gateway:
  listen_addr: "0.0.0.0:11001"      # ゲームのメイン接続
  log_listen_addr: "0.0.0.0:21001"  # ログアップロードポート
```

初回起動時、サーバーは `./data/tls/server.crt` に自己署名証明書を生成します。クライアント端末の「信頼されたルート証明機関」ストアにインストールしてください。インストールしない場合、HTTPS ログインウィンドウは接続を拒否します

後から `tls_extra_hosts` を変更した場合は、`./data/tls/` 配下の古いファイルを削除してサーバーを再起動し、証明書を再生成してください

## 設定

リポジトリルートの `/configs/config.example.yaml` にある設定例を参照してください

### `oauth_callback_hosts` について

クライアントランチャーがログインページを開くと、公式 SDK ドメインを指すコールバック URL が付与されます

サーバーは既定でループバックアドレスのみを許可するため、**このドメインの設定が必須です**。設定しない場合、ログインページは `400 untrusted redirect url` を返します

### 引き換えコード

引き換えコードの報酬はサーバー側で設定します。以下をサーバー設定に追加してください：

```yaml
commerce:
  redemption_code_reward:
    - { item_id: 101, count: 100 }
```

必要に応じてアイテム ID と個数を直接変更してください

## 開発・トラブルシューティングツール

### パケットログの範囲

サーバーは既定で主要な業務パケットのみを記録します。対象はログインとログアウト、シーンとワールドの切り替え、チャット、宝箱の開封と採集、ショップ購入とガチャ、クエストと報酬の受け取り、フレンドの書き込み操作です

ハートビート、移動同期、クライアントのログアップロード、高頻度の読み取り要求は既定モードでは記録されません

完全なパケットトレースが必要な場合は `-debug` を付けて起動してください

### Wireshark キャプチャのデコード

TCP ストリームを再構築し、パケットのフレーム解除、伸張、デシリアライズを自動で行い、構造化 JSONL を出力します：

```bash
go run ./cmd/ofdecode \
  -pcap "./data/captures/example.pcapng" \
  -out "./data/captures/example.jsonl"
```

`-desc` は必須で、OFPD コンテナまたは任意の `net_full_descriptor_set.bytes` を指定できます。そのため、別バージョンのキャプチャもそのバージョンの記述子でデコードできます

`-redact` を指定すると認証情報フィールドがマスクされ、デバッグ中でもキャプチャを安全に共有できます

## プロジェクトドキュメント

- **ユーザーガイド**（クイックスタート、設定ガイド、クライアント接続、コンソールコマンド、トラブルシューティング）：[docs/guide/README_ja-JP.md](docs/guide/README_ja-JP.md)
- **開発者ドキュメント**（コード構成に対応したアーキテクチャ・プロトコル索引・モジュール仕様）：[docs/README_en-US.md](docs/README_en-US.md)

## フィードバック

Issue によるフィードバックを歓迎します

[Discord](https://discord.gg/vY23XCEcK5) に参加して意見を交換することもできます

問題を報告する際は、**サーバーコンソールの出力** と **クライアントのスクリーンショット** を添えてください

## 謝辞

[謝辞](docs/00-overview/acknowledgements_en-US.md) を参照してください
