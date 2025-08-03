# Remote Build Demo

Buck2/Bazel用のRemote Execution APIサーバーです。

## 主な機能

- **複数のExecution Platform**: Direct実行 / Docker-Nix環境
- **Nix環境の柔軟な切り替え**: `NIX_DEVELOP`環境変数で異なるNix開発環境を指定可能
- **Content Addressable Storage (CAS)**: 効率的なアーティファクト管理
- **アクションキャッシュ**: ビルド結果の再利用による高速化

## クイックスタート

```bash
# 前提条件: Go 1.24.2以上
mise install go  # または go version で確認

# サーバー起動
go run ./cmd/server
```

サーバーが起動すると以下のメッセージが表示されます：

```
Remote execution gRPC server listening at [::]:50051
Services: Capabilities, ContentAddressableStorage, Execution
```

これで、Buck2/Bazelプロジェクトから`localhost:50051`に接続できます。

## 使用方法

### Buck2での設定

- **[Buck2セットアップガイド](docs/user/buck2-setup.md)**

### Bazelでの設定

- **[Bazelセットアップガイド](docs/user/bazel-setup.md)** （予定）

## 動作確認（オプション）

サーバーが正常に動作しているか確認したい場合：

```bash
# 別ターミナルで
go run ./cmd/client
```

成功すると以下のような出力が表示されます：

```
Server Capabilities:
  API Version - Low: 2.0.0, High: 2.0.0
  Cache Capabilities:
    Digest Functions: [SHA256]
    Max Batch Total Size: 1048576 bytes
    Action Cache Update Enabled: true
  Execution Capabilities:
    Digest Function: SHA256
    Execution Enabled: true
Successfully connected to remote execution server!
```

## サポート・トラブルシューティング

問題が発生した場合や、サーバーを改良・拡張したい場合：

→ **[開発者向けドキュメント](DEVELOPMENT.md)**
