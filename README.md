# Remote Build Demo

このプロジェクトは、Bazel Remote Execution APIを使用したgRPCサーバーのHello Worldデモです。

## プロジェクト構成

```
remote-build-demo/
├── cmd/
│   ├── server/       # gRPCサーバー
│   ├── client/       # CLIクライアント（Capabilities）
│   └── cas-test/     # CLIクライアント（ContentAddressableStorage）
├── docs/             # ドキュメント
├── remote-apis/      # Bazel Remote Execution API定義
├── bin/              # ビルド済みバイナリ
├── go.mod            # Go modules設定
└── mise.toml         # 開発環境設定（Go 1.24.2）
```

## 前提条件

- Go 1.24.2 (mise.tomlで設定済み)
- Node.js 22.13.1 (mise.tomlで設定済み)
- pnpm 10.11.1 (mise.tomlで設定済み)
- mise ([mise-en-place](https://mise.jdx.dev/))

mise環境でGoの設定：

```bash
mise install
```

## ビルド

```bash
# 依存関係のダウンロード
go mod tidy
pnpm install

# サーバーとクライアントをビルド
go build -o bin/server ./cmd/server
go build -o bin/client ./cmd/client
go build -o bin/cas-test ./cmd/cas-test
```

## 使用方法

### 1. サーバーの起動

```bash
./bin/server
# または
./bin/server -port 50051
```

サーバーが起動すると以下のようなメッセージが表示されます：

```
Remote execution gRPC server listening at [::]:50051
Services: Capabilities, ContentAddressableStorage
```

### 2. クライアントでのテスト

#### Capabilitiesサービスのテスト

```bash
./bin/client
```

#### ContentAddressableStorageサービスのテスト

```bash
./bin/cas-test
```

#### grpcurlでのテスト

`grpcurl`がインストールされている場合、コマンドラインから直接テストできます：

```bash
# Capabilitiesサービス
grpcurl -d '{"instance_name":"test"}' -plaintext '[::1]:50051' \
  build.bazel.remote.execution.v2.Capabilities/GetCapabilities

# ContentAddressableStorage - FindMissingBlobs
grpcurl -d '{"instance_name":"test", "blob_digests":[{"hash":"abc123","size_bytes":10}]}' \
  -plaintext '[::1]:50051' \
  build.bazel.remote.execution.v2.ContentAddressableStorage/FindMissingBlobs

# ContentAddressableStorage - BatchUpdateBlobs
grpcurl -d '{"instance_name":"test", "requests":[{"digest":{"hash":"abc123","size_bytes":5}, "data":"aGVsbG8="}]}' \
  -plaintext '[::1]:50051' \
  build.bazel.remote.execution.v2.ContentAddressableStorage/BatchUpdateBlobs
```

### 実行例

#### サーバー側：

```
Remote execution gRPC server listening at [::]:50051
Services: Capabilities, ContentAddressableStorage
GetCapabilities called with instance_name: test
FindMissingBlobs called with instance_name: test, blob count: 1
```

#### クライアント側（./bin/client）：

```
Calling GetCapabilities with instance_name:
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

#### grpcurl結果例：

```json
{
  "missingBlobDigests": [
    {
      "hash": "abc123",
      "sizeBytes": "10"
    }
  ]
}
```

## 開発環境

### コード品質管理

このプロジェクトはPrettierとsimple-git-hooksでコード品質を自動管理しています：

```bash
# ファイルの整形
pnpm format

# 整形チェック（CI用）
pnpm format:check
```

**pre-commitフック**: コミット前に自動で`pnpm lint:all`を実行し、フォーマットエラーがある場合はコミットをブロックします。

### セットアップ詳細

詳細なセットアップ手順については以下のドキュメントを参照してください：

- **[pnpm セットアップガイド](docs/pnpm-setup.md)** - approve-buildsの使用方法とトラブルシューティング

## 実装されているAPI

### Capabilities Service ✅

- `GetCapabilities` - サーバーの能力（対応するダイジェスト関数、キャッシュサイズ上限など）を返す

### ContentAddressableStorage Service ✅

- `FindMissingBlobs` - 指定されたblobが存在するかチェック（Hello World実装では全て「見つからない」と返す）
- `BatchUpdateBlobs` - 複数blobの一括アップロード（Hello World実装では全て「成功」と返す）
- `BatchReadBlobs` - 複数blobの一括ダウンロード（Hello World実装では固定データを返す）
- `GetTree` - ディレクトリツリーの取得（Hello World実装では「見つからない」と返す）

### 対応予定のサービス

- **Execution Service**: アクションの実行
- **ActionCache Service**: アクション結果のキャッシュ

## 開発環境

このプロジェクトはmiseで以下のツールを管理しています：

```toml
[tools]
go = "1.24.2"
node = "22.13.1"
pnpm = "10.11.1"
```

## 依存関係

### Go Dependencies

- `github.com/bazelbuild/remote-apis`: Bazel Remote Execution API定義
- `google.golang.org/grpc`: gRPCライブラリ
- `google.golang.org/protobuf`: Protocol Buffersライブラリ

### Node.js Dependencies

- `prettier`: コードフォーマッター
- `prettier-plugin-toml`: TOMLファイル対応
- `simple-git-hooks`: Gitフック管理
