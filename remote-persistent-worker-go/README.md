# Remote Persistent Worker (Go実装)

このプロジェクトは、Buck2のRemote Persistent WorkerをGo言語でシンプルに実装したものです。Bazel Worker Protocolに準拠し、Buck2に依存しない独立したワーカーとして動作します。

## 概要

Remote Persistent Workerは、リモート実行環境で長時間実行されるワーカープロセスです：

- **プロトコル**: Bazel Worker Protocol (length-prefixed protobuf over stdin/stdout)
- **通信方式**: 標準入出力を使用したprotobufメッセージ交換
- **並行処理**: request_idベースのマルチプレックス対応
- **引数処理**: `@argfile`、`-flagfile=`、`--flagfile=`形式をサポート

## Local vs Remote Persistent Workerの違い

### Local Persistent Worker

- Buck2独自のgRPCプロトコル
- Unix domain socket通信
- Buck2が直接プロセス管理

### Remote Persistent Worker

- Bazel標準のworker protocol
- stdin/stdout通信
- リモート実行システムがプロセス管理

## 使用方法

### ワーカーの起動

```bash
# Persistent Workerモードで起動
./worker --persistent_worker

# ワンショットモードで起動（テスト用）
./worker output.txt
```

### Buck2での設定例

```python
# BUCK ファイル
worker(
    name = "go_worker",
    exe = ":worker_binary",
    remote = True,  # Remote Persistent Worker として使用
)

rule_with_worker(
    name = "build_task",
    worker = ":go_worker",
    args = ["@argfile"],  # 引数ファイル使用
)
```

## プロジェクト構造

```
remote-persistent-worker-go/
├── cmd/worker/main.go          # メインエントリーポイント
├── internal/
│   ├── protocol/               # Bazel Worker Protocol実装
│   ├── worker/                 # ワーカー実装
│   └── argfile/                # 引数ファイルパーサー
├── proto/                      # プロトコルバッファー定義
├── examples/                   # 使用例
├── go.mod
├── go.sum
└── README.md
```

## ビルド方法

```bash
# 依存関係の取得
go mod tidy

# プロトコルバッファーの生成
go generate ./...

# ビルド
go build -o worker ./cmd/worker

# テスト実行
go test ./...

# 包括的機能テスト
./examples/test_worker.sh

# グレースフルシャットダウンテスト
./examples/test_graceful_shutdown.sh
```

## プロトコル仕様

### WorkRequest

```protobuf
message WorkRequest {
  repeated string arguments = 1;        # コマンドライン引数
  repeated Input inputs = 2;           # 入力ファイル情報
  int32 request_id = 3;               # リクエストID（マルチプレックス用）
  bool cancel = 4;                    # キャンセル要求
  int32 verbosity = 5;                # デバッグレベル
  string sandbox_dir = 6;             # サンドボックスディレクトリ
}
```

### WorkResponse

```protobuf
message WorkResponse {
  int32 exit_code = 1;                # 終了コード
  string output = 2;                  # 出力メッセージ
  int32 request_id = 3;               # 対応するリクエストID
  bool was_cancelled = 4;             # キャンセル済みフラグ
}
```

## 実装の特徴

- **並行処理**: request_idを使用したマルチプレックス対応
- **引数ファイル**: `@argfile`、`-flagfile=`、`--flagfile=`形式の自動解析
- **グレースフルシャットダウン**: SIGINT/SIGTERMシグナルによる正常終了対応
- **Context対応**: stdin読み取りがcontextキャンセレーションに即座に反応
- **エラーハンドリング**: 適切な終了コードとエラーメッセージ
- **ログ出力**: デバッグ用のstderr出力（stdoutは通信専用）
- **シンプル設計**: 外部依存を最小限に抑えた実装

## 開発とテスト

```bash
# 開発モードでの実行
go run ./cmd/worker --persistent_worker

# カバレッジ付きテスト
go test -cover ./...

# ベンチマーク
go test -bench=. ./...
```

## ライセンス

MIT License
