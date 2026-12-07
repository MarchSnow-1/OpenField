# OpenField 使用ドキュメント

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

このドキュメントディレクトリでは、サーバーの構築、設定、クライアントの接続、コンソールでの運用、一般的なトラブルシューティングを順に扱います

コード構成、プロトコル表、テストの受け入れ基準については、[開発ドキュメント総索引](../README_en-US.md) を参照してください

## ドキュメントナビゲーション

| ドキュメント | 用途 | 内容の概要 |
| --- | --- | --- |
| [クイックスタートとデプロイ](getting-started_ja-JP.md) | 初めてサーバーを起動する | Release またはソースからの起動、`tables.ofpd` の準備、待ち受けポートの確認、最初のアカウント作成、よく使う起動パラメータ |
| [設定ガイド](configuration_ja-JP.md) | サーバー設定を調整する | `configs/config.yaml` の全ブロック（ネットワーク、データベース、ゲームプレイ、引き換えコード、ログ、言語、更新確認、権限の事前登録）とシングル/マルチプレイのテンプレート |
| [クライアント接続とマルチプレイ](client-connection_ja-JP.md) | クライアントをサーバーに接続する | ドメインのリダイレクト、自己署名 HTTPS 証明書のインストールと再署名、`tls_extra_hosts` / `oauth_callback_hosts`、ポートの開放 |
| [コンソールコマンドマニュアル](console-commands_ja-JP.md) | 日々の管理とアイテム配布 | Tab 補完、言語切り替えと設定ファイルへの書き戻し、アカウント管理、`ls` のページング検索、`give` によるアイテムとキャラクターの付与、`tp`、`online` / `tps` / `debug`、`op` / `deop` / `perm` / `perm grant` / `perm revoke` による権限管理、`mute` / `unmute` によるミュート |
| [よくある質問とトラブルシューティング](faq-troubleshooting_ja-JP.md) | エラー発生時の自己解決 | コンテナの不足とバージョン非互換、`400 untrusted redirect url`、証明書と 443 ポート、キャラクター再ログイン後の反映、ログとフィードバック |

## 推奨の閲覧順

1. 初めてサーバーを構築する場合：まず [クイックスタートとデプロイ](getting-started_ja-JP.md) を読み、起動とアカウント作成まで完了します
2. クライアントを接続する場合：次に [クライアント接続とマルチプレイ](client-connection_ja-JP.md) を読み、ドメインのリダイレクトと証明書の信頼を設定します
3. 必要に応じてカスタマイズする場合：[設定ガイド](configuration_ja-JP.md) と [コンソールコマンドマニュアル](console-commands_ja-JP.md) を参照します
4. 問題が発生した場合：まず [よくある質問とトラブルシューティング](faq-troubleshooting_ja-JP.md) で自己確認します。解決しない場合は、コンソールログとクライアントのスクリーンショットを添えて Issue を送信してください
