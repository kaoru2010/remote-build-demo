# 開発者向けガイド

Remote Build Demoプロジェクトの開発・メンテナンスを行う方向けのドキュメントです。

## 概要

このプロジェクトは、Bazel Remote Execution APIを使用したgRPCサーバーのデモ実装です。

**🎯 Buck2互換性**: Buck2クライアントとの互換性を重視し、`ExecutedActionMetadata`を含む包括的な実行メタデータを提供します。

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

## 開発環境セットアップ

### 前提条件

- Go 1.24.2 (mise.tomlで設定済み)
- Node.js 22.13.1 (mise.tomlで設定済み)
- pnpm 10.11.1 (mise.tomlで設定済み)
- mise ([mise-en-place](https://mise.jdx.dev/))

### フルセットアップ

```bash
# 1. 開発環境のインストール
mise install

# 2. 依存関係のダウンロード
go mod tidy
pnpm install

# 3. サーバーとクライアントをビルド
go build -o bin/server ./cmd/server
go build -o bin/client ./cmd/client
go build -o bin/cas-test ./cmd/cas-test
go build -o bin/exec-test ./cmd/exec-test
```

### 開発ツールセットアップ

詳細は **[pnpmセットアップガイド](docs/development/pnpm-setup.md)** を参照してください。

## コード品質管理

このプロジェクトはPrettierとsimple-git-hooksでコード品質を自動管理しています：

```bash
# ファイルの整形
pnpm format

# 整形チェック（CI用）
pnpm format:check
```

**pre-commitフック**: コミット前に自動で`pnpm lint:all`を実行し、フォーマットエラーがある場合はコミットをブロックします。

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

## アーキテクチャ・設計ドキュメント

### 実装詳細

- **[Remote Execution API実装](docs/development/remote-execution-api.md)** - API仕様と実装詳細
- **[CAS実装設計](docs/development/cas-implementation.md)** - Content Addressable Storageの設計思想
- **[実行メタデータガイド](docs/development/execution-metadata.md)** - ExecuteOperationMetadataの実装詳細

### 実行環境設計

- **[Nix実行環境](docs/development/nix-execution.md)** - Docker + Nixの実行環境設計
- **[ワークスペース戦略](docs/development/workspace-copy-strategy.md)** - ファイルコピー戦略の記録

### 統合・テスト

- **[Buck2統合](docs/development/buck2-integration.md)** - Buck2クライアントとの統合知見

## 高度なテスト

### grpcurlでのテスト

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

### 実行例とログ出力

詳細なテスト実行例とログ出力については、各API実装ドキュメントを参照してください。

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

## 開発環境ツール

このプロジェクトはmiseで以下のツールを管理しています：

```toml
[tools]
go = "1.24.2"
node = "22.13.1"
pnpm = "10.11.1"
```
