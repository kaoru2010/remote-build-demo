# Remote Build Demo

このプロジェクトは、Bazel Remote Execution APIを使用したgRPCサーバーのHello Worldデモです。

**🎯 Buck2互換性**: 本実装は**Buck2クライアント**との互換性を重視し、`ExecutedActionMetadata`を含む包括的な実行メタデータを提供します。

## プロジェクト構成

```
remote-build-demo/
├── cmd/
│   ├── server/       # gRPCサーバー
│   ├── client/       # CLIクライアント（Capabilities）
│   ├── cas-test/     # CLIクライアント（ContentAddressableStorage）
│   └── exec-test/    # CLIクライアント（Execution）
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
go build -o bin/exec-test ./cmd/exec-test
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
Services: Capabilities, ContentAddressableStorage, Execution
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

#### Executionサービスのテスト

```bash
./bin/exec-test
```

実行例（ExecuteOperationMetadata付き）：

```
Operation: operations/hello-world-1753100900, Done: true
Metadata - Stage: COMPLETED, Action Hash: 1e231c2104f5b5a9d70a1d65dacfd74c08a2ec69c35e55adb744576e279f2e87
Exit Code: 0
Stdout: Hello World from Remote Execution!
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

# Execution - Execute
grpcurl -d '{"instance_name":"test", "action_digest":{"hash":"abc123","size_bytes":10}}' \
  -plaintext '[::1]:50051' \
  build.bazel.remote.execution.v2.Execution/Execute
```

### 実行例

#### サーバー側：

```
Remote execution gRPC server listening at [::]:50051
Services: Capabilities, ContentAddressableStorage, Execution
GetCapabilities called with instance_name: test
FindMissingBlobs called with instance_name: test, blob count: 1
Execute called with instance_name: test, action_digest: abc123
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
- **[ExecuteOperationMetadata ガイド](docs/execution-metadata.md)** - Execution APIの実装とトラブルシューティング

## 実装されているAPI

### Capabilities Service ✅

- `GetCapabilities` - サーバーの能力（対応するダイジェスト関数、キャッシュサイズ上限など）を返す

### ContentAddressableStorage Service ✅

- `FindMissingBlobs` - 指定されたblobが存在するかチェック（Hello World実装では全て「見つからない」と返す）
- `BatchUpdateBlobs` - 複数blobの一括アップロード（Hello World実装では全て「成功」と返す）
- `BatchReadBlobs` - 複数blobの一括ダウンロード（Hello World実装では固定データを返す）
- `GetTree` - ディレクトリツリーの取得（完全実装：再帰的探索、ページネーション、重複排除対応）

### Execution Service ✅

- `Execute` - アクションの実行（Hello World実装、**ExecutedActionMetadata付き**）
- `WaitExecution` - 実行完了の待機（Hello World実装、**ExecutedActionMetadata付き**）

**🚀 新機能**:

- **完全なExecutedActionMetadata実装** - 実行ライフサイクルの詳細なタイムスタンプ情報
- **ExecuteOperationMetadata.partial_execution_metadata** - 進行状況の詳細メタデータ
- **Buck2クライアント互換性** - 実際のBuck2クライアント動作確認済み

**✅ 解決済みエラー**: `"The execution metadata are not defined"`エラーを完全解消

### 対応予定のサービス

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
- `google.golang.org/genproto/googleapis/longrunning`: Long Running Operations

### Node.js Dependencies

- `prettier`: コードフォーマッター
- `prettier-plugin-toml`: TOMLファイル対応
- `simple-git-hooks`: Gitフック管理
