# Remote Execution API の仕組み

## 概要

Remote Execution API は、クライアントがリモートサーバーでコマンドを実行するためのgRPCベースのAPIです。ビルドシステム（Bazel、Buck2など）が大規模な分散ビルドを行う際に使用されます。

## 基本的なデータフロー

```mermaid
sequenceDiagram
    participant C as Client
    participant CAS as ContentAddressableStorage
    participant E as ExecutionService

    Note over C: 1. 準備フェーズ
    C->>CAS: 入力ファイルをアップロード
    C->>CAS: Command をアップロード
    C->>CAS: Action をアップロード

    Note over C: 2. 実行フェーズ
    C->>E: ExecuteRequest (action_digest のみ)
    E->>CAS: Action を取得 (action_digest)
    E->>CAS: Command を取得 (command_digest)
    E->>CAS: 入力ファイルを取得 (input_root_digest)

    Note over E: 3. サンドボックス実行
    E->>E: コマンドをサンドボックスで実行

    Note over E: 4. 結果アップロード
    E->>CAS: 出力ファイルをアップロード
    E->>C: ActionResult を返す
```

## 主要なデータ構造

### 1. Command

実際に実行するコマンドの詳細を定義します：

```protobuf
message Command {
  repeated string arguments = 1;                    // コマンドライン引数
  repeated EnvironmentVariable environment_variables = 2; // 環境変数
  repeated string output_files = 3;                 // 出力ファイルパス
  repeated string output_directories = 4;           // 出力ディレクトリパス
  Platform platform = 5;                           // 実行プラットフォーム
  string working_directory = 6;                     // 作業ディレクトリ
  google.protobuf.Duration timeout = 7;            // タイムアウト
}
```

**例**:

```json
{
  "arguments": ["gcc", "-o", "hello", "hello.c"],
  "environment_variables": [{ "name": "PATH", "value": "/usr/bin:/bin" }],
  "output_files": ["hello"],
  "working_directory": "/workspace",
  "timeout": "300s"
}
```

### 2. Action

実行するアクションの全体像を定義します：

```protobuf
message Action {
  Digest command_digest = 1;        // Command の digest
  Digest input_root_digest = 2;     // 入力ファイルツリーの digest
  google.protobuf.Duration timeout = 6; // タイムアウト
  bool do_not_cache = 7;            // キャッシュしない
  string salt = 9;                  // キャッシュキー用のソルト
  Platform platform = 10;          // 実行プラットフォーム
}
```

**例**:

```json
{
  "command_digest": {
    "hash": "abc123...",
    "size_bytes": 150
  },
  "input_root_digest": {
    "hash": "def456...",
    "size_bytes": 2048
  },
  "timeout": "300s",
  "do_not_cache": false
}
```

### 3. ExecuteRequest

クライアントが送信する実行要求：

```protobuf
message ExecuteRequest {
  string instance_name = 1;                    // インスタンス名
  Digest action_digest = 2;                    // Action の digest
  bool skip_cache_lookup = 3;                  // キャッシュルックアップをスキップ
  ExecutionPolicy execution_policy = 4;        // 実行ポリシー
  ResultsCachePolicy results_cache_policy = 5; // 結果キャッシュポリシー
}
```

### 4. ActionResult

実行結果：

```protobuf
message ActionResult {
  repeated OutputFile output_files = 1;           // 出力ファイル
  repeated OutputDirectory output_directories = 2; // 出力ディレクトリ
  int32 exit_code = 3;                            // 終了コード
  bytes stdout_raw = 4;                           // 標準出力（生データ）
  Digest stdout_digest = 5;                       // 標準出力（CAS digest）
  bytes stderr_raw = 6;                           // 標準エラー（生データ）
  Digest stderr_digest = 7;                       // 標準エラー（CAS digest）
  ExecutedActionMetadata execution_metadata = 9;   // 実行メタデータ
}
```

## 詳細な実行フロー

### フェーズ 1: 準備（クライアント側）

1. **入力ファイルの準備**

   ```bash
   # 例: hello.c をCASにアップロード
   echo 'int main(){printf("Hello\\n");return 0;}' > hello.c
   # Digest: sha256(hello.c) = "abc123..."
   ```

2. **Commandの作成とアップロード**

   ```json
   {
     "arguments": ["gcc", "-o", "hello", "hello.c"],
     "output_files": ["hello"]
   }
   # CASにアップロード → command_digest: "cmd123..."
   ```

3. **Actionの作成とアップロード**
   ```json
   {
     "command_digest": {"hash": "cmd123...", "size_bytes": 150},
     "input_root_digest": {"hash": "abc123...", "size_bytes": 50}
   }
   # CASにアップロード → action_digest: "act123..."
   ```

### フェーズ 2: 実行要求

```json
{
  "instance_name": "my-build-farm",
  "action_digest": { "hash": "act123...", "size_bytes": 200 }
}
```

### フェーズ 3: サーバー側処理

1. **Action取得**: `action_digest` でCASからActionを取得
2. **Command取得**: Action の `command_digest` でCommandを取得
3. **入力ファイル取得**: Action の `input_root_digest` で入力ファイルツリーを取得
4. **サンドボックス準備**: 作業ディレクトリに入力ファイルを展開
5. **コマンド実行**: Commandの `arguments` を実行
6. **出力収集**: `output_files` で指定されたファイルを収集
7. **結果アップロード**: 出力ファイルをCASにアップロード

### フェーズ 4: 結果返却

```json
{
  "output_files": [
    {
      "path": "hello",
      "digest": { "hash": "exe789...", "size_bytes": 8192 },
      "is_executable": true
    }
  ],
  "exit_code": 0,
  "stdout_raw": "SGVsbG8K", // base64("Hello\n")
  "execution_metadata": {
    "worker": "worker-1",
    "execution_start_timestamp": "2024-01-01T10:00:00Z",
    "execution_completed_timestamp": "2024-01-01T10:00:02Z"
  }
}
```

## Content Addressable Storage (CAS)

すべてのファイルとメタデータは **Content Addressable Storage** に保存されます：

- **Key**: SHA256ハッシュ + サイズ
- **Value**: ファイル内容またはメタデータ

```
CAS Storage:
├── abc123... → hello.c のファイル内容
├── cmd123... → Command のprotobuf
├── act123... → Action のprotobuf
└── exe789... → hello のバイナリ
```

## 実装計画（Dockerサンドボックス）

### 1. CASの実装

```go
type ContentStore interface {
    Store(data []byte) (Digest, error)
    Retrieve(digest Digest) ([]byte, error)
}
```

### 2. Dockerサンドボックス実行

```go
func executeInDocker(command *Command, inputRoot string) (*ActionResult, error) {
    // 1. 一時ディレクトリ作成
    // 2. 入力ファイル展開
    // 3. Dockerコンテナでコマンド実行
    // 4. 出力ファイル収集
    // 5. ActionResult作成
}
```

### 3. 統合フロー

```go
func (s *server) Execute(req *ExecuteRequest) (*Operation, error) {
    // 1. CASからAction取得
    action := s.cas.GetAction(req.ActionDigest)

    // 2. CASからCommand取得
    command := s.cas.GetCommand(action.CommandDigest)

    // 3. 入力ファイル準備
    inputRoot := s.cas.GetDirectory(action.InputRootDigest)

    // 4. Dockerで実行
    result := s.executeInDocker(command, inputRoot)

    // 5. 結果をCASに保存
    s.cas.StoreActionResult(result)

    return result, nil
}
```

## 次のステップ

1. **CASサービスの実装** - ファイル保存・取得の基盤
2. **Actionパーサーの実装** - CASからAction/Command取得
3. **Dockerサンドボックス実装** - 安全な実行環境
4. **統合テスト** - 実際のクライアントとの動作確認

この仕組みにより、クライアントは実行したいコマンドとファイルをサーバーに送信し、サーバーは隔離された環境で安全に実行して結果を返すことができます。
