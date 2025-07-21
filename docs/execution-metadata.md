# ExecuteOperationMetadata & ExecutedActionMetadata ガイド

## 概要

このガイドでは、Remote Execution APIにおける以下の2つの重要なメタデータについて説明します：

1. **ExecuteOperationMetadata** - Operation進行状況の基本情報
2. **ExecutedActionMetadata** - アクション実行の詳細なライフサイクル情報

## ExecuteOperationMetadataとは

`ExecuteOperationMetadata`は、Remote Execution APIの`Execute`および`WaitExecution`メソッドが返す`google.longrunning.Operation`の`metadata`フィールドに設定される必須の情報です。

### なぜ必要？

Remote Execution APIの仕様では、Executionサービスが返すOperationに以下の情報を含める必要があります：

- **実行ステージ**: 現在の実行状態（QUEUED, EXECUTING, COMPLETED等）
- **Action digest**: 実行されるActionの識別子
- **実行メタデータ**: 実行に関する詳細情報

この情報が不足していると以下のエラーが発生します：

```
Error: (Error was returned on the stream by RE: The execution metadata are not defined.)
```

## 構造

```protobuf
message ExecuteOperationMetadata {
  ExecutionStage.Value stage = 1;           // 実行ステージ
  Digest action_digest = 2;                 // Actionのdigest
  string stdout_stream_name = 3;            // stdout stream名（オプション）
  string stderr_stream_name = 4;            // stderr stream名（オプション）
  ExecutedActionMetadata partial_execution_metadata = 5; // 実行メタデータ（オプション）
  DigestFunction.Value digest_function = 6; // digest関数（オプション）
}
```

### ExecutionStage

実行の現在のステージを示します：

```protobuf
enum ExecutionStage {
  UNKNOWN = 0;      // 無効な値
  CACHE_CHECK = 1;  // キャッシュチェック中
  QUEUED = 2;       // 実行待ちキューに入っている
  EXECUTING = 3;    // 実行中
  COMPLETED = 4;    // 実行完了
}
```

## ExecutedActionMetadataとは

`ExecutedActionMetadata`は、アクション実行の詳細なライフサイクル情報を提供する重要なメタデータです。Buck2などの高度なクライアントが期待する詳細な実行統計を含みます。

### 重要性

- **Buck2互換性**: Buck2クライアントは`ExecutedActionMetadata`が含まれることを期待
- **実行分析**: 詳細なタイムスタンプにより実行フェーズごとの分析が可能
- **パフォーマンス監視**: 各段階の所要時間を把握

### 構造

```protobuf
message ExecutedActionMetadata {
  string worker = 1;                                     // ワーカー識別子
  google.protobuf.Timestamp queued_timestamp = 2;       // キュー登録時刻
  google.protobuf.Timestamp worker_start_timestamp = 3; // ワーカー開始時刻
  google.protobuf.Timestamp worker_completed_timestamp = 4; // ワーカー完了時刻
  google.protobuf.Timestamp input_fetch_start_timestamp = 5; // 入力取得開始
  google.protobuf.Timestamp input_fetch_completed_timestamp = 6; // 入力取得完了
  google.protobuf.Timestamp execution_start_timestamp = 7; // 実行開始時刻
  google.protobuf.Timestamp execution_completed_timestamp = 8; // 実行完了時刻
  google.protobuf.Timestamp output_upload_start_timestamp = 9; // 出力アップロード開始
  google.protobuf.Timestamp output_upload_completed_timestamp = 10; // 出力アップロード完了
  // その他のフィールド...
}
```

### 統合方法

ExecutedActionMetadataは以下の2箇所で使用されます：

1. **ActionResult.execution_metadata** - 最終結果の詳細情報
2. **ExecuteOperationMetadata.partial_execution_metadata** - 進行中の詳細情報

## サーバー側実装

### 基本実装

```go
// ExecuteOperationMetadataを作成
metadata := &remoteexecution.ExecuteOperationMetadata{
    Stage:        remoteexecution.ExecutionStage_COMPLETED,
    ActionDigest: req.ActionDigest, // リクエストから取得
}

// Operationを作成
operation := &longrunning.Operation{
    Name: operationName,
    Done: true,
}

// メタデータをOperationにセット
if metadataAny, err := anypb.New(metadata); err == nil {
    operation.Metadata = metadataAny
}
```

### より詳細な実装例

```go
func (s *server) Execute(req *remoteexecution.ExecuteRequest, stream remoteexecution.Execution_ExecuteServer) error {
    log.Printf("Execute called with action_digest: %s", req.ActionDigest.Hash)

    // 段階的にステージを更新する実装例

    // 1. CACHE_CHECK ステージ
    metadata := &remoteexecution.ExecuteOperationMetadata{
        Stage:        remoteexecution.ExecutionStage_CACHE_CHECK,
        ActionDigest: req.ActionDigest,
    }
    operation := createOperation("operations/check-"+generateID(), false, metadata, nil)
    stream.Send(operation)

    // 2. QUEUED ステージ
    metadata.Stage = remoteexecution.ExecutionStage_QUEUED
    operation = createOperation(operation.Name, false, metadata, nil)
    stream.Send(operation)

    // 3. EXECUTING ステージ
    metadata.Stage = remoteexecution.ExecutionStage_EXECUTING
    operation = createOperation(operation.Name, false, metadata, nil)
    stream.Send(operation)

    // 4. COMPLETED ステージ（結果付き）
    executeResp := &remoteexecution.ExecuteResponse{
        Result: &remoteexecution.ActionResult{
            ExitCode: 0,
            StdoutRaw: []byte("実行結果"),
        },
        Status: &grpcstatus.Status{Code: int32(codes.OK)},
    }

    metadata.Stage = remoteexecution.ExecutionStage_COMPLETED
    operation = createOperation(operation.Name, true, metadata, executeResp)
    stream.Send(operation)

    return nil
}

func createOperation(name string, done bool, metadata *remoteexecution.ExecuteOperationMetadata, response *remoteexecution.ExecuteResponse) *longrunning.Operation {
    op := &longrunning.Operation{
        Name: name,
        Done: done,
    }

    // メタデータ設定
    if metadataAny, err := anypb.New(metadata); err == nil {
        op.Metadata = metadataAny
    }

    // レスポンス設定（完了時のみ）
    if done && response != nil {
        if responseAny, err := anypb.New(response); err == nil {
            op.Result = &longrunning.Operation_Response{
                Response: responseAny,
            }
        }
    }

    return op
}
```

### ExecutedActionMetadata実装例

以下は、実際のBuck2クライアント互換性を考慮したExecutedActionMetadata実装例です：

```go
func (s *server) Execute(req *remoteexecution.ExecuteRequest, stream remoteexecution.Execution_ExecuteServer) error {
    log.Printf("Execute called with action_digest: %s", req.ActionDigest.Hash)

    // 実行時刻の設定（リアルな実行ライフサイクルをシミュレート）
    now := time.Now()
    queuedTime := now.Add(-5 * time.Second)      // 5秒前にキューイング
    workerStartTime := now.Add(-4 * time.Second) // 4秒前にワーカー開始
    inputFetchStart := now.Add(-3 * time.Second) // 3秒前に入力取得開始
    inputFetchEnd := now.Add(-2 * time.Second)   // 2秒前に入力取得完了
    executionStart := now.Add(-2 * time.Second)  // 2秒前に実行開始
    executionEnd := now.Add(-1 * time.Second)    // 1秒前に実行完了
    outputUploadStart := now.Add(-1 * time.Second) // 1秒前に出力アップロード開始
    workerEndTime := now                         // 現在時刻でワーカー完了

    // ExecutedActionMetadataを作成
    executedActionMetadata := &remoteexecution.ExecutedActionMetadata{
        Worker:                          "hello-world-worker-1",
        QueuedTimestamp:                 timestamppb.New(queuedTime),
        WorkerStartTimestamp:            timestamppb.New(workerStartTime),
        WorkerCompletedTimestamp:        timestamppb.New(workerEndTime),
        InputFetchStartTimestamp:        timestamppb.New(inputFetchStart),
        InputFetchCompletedTimestamp:    timestamppb.New(inputFetchEnd),
        ExecutionStartTimestamp:         timestamppb.New(executionStart),
        ExecutionCompletedTimestamp:     timestamppb.New(executionEnd),
        OutputUploadStartTimestamp:      timestamppb.New(outputUploadStart),
        OutputUploadCompletedTimestamp:  timestamppb.New(now),
    }

    // ExecuteResponseを作成
    executeResp := &remoteexecution.ExecuteResponse{
        Result: &remoteexecution.ActionResult{
            ExitCode:          0,
            StdoutRaw:         []byte("Hello World from Remote Execution!"),
            StderrRaw:         []byte(""),
            ExecutionMetadata: executedActionMetadata, // 🎯 重要: ExecutedActionMetadataを設定
        },
        CachedResult: false,
        Status: &grpcstatus.Status{Code: int32(codes.OK)},
        Message: "Hello World execution completed successfully",
    }

    // ExecuteOperationMetadataを作成（partial_execution_metadataも含む）
    metadata := &remoteexecution.ExecuteOperationMetadata{
        Stage:                     remoteexecution.ExecutionStage_COMPLETED,
        ActionDigest:              req.ActionDigest,
        PartialExecutionMetadata:  executedActionMetadata, // 🎯 重要: 進行状況でも詳細情報を提供
    }

    // Operationを作成
    operation := &longrunning.Operation{
        Name: fmt.Sprintf("operations/hello-world-%d", time.Now().Unix()),
        Done: true,
    }

    // メタデータとレスポンスを設定
    if metadataAny, err := anypb.New(metadata); err == nil {
        operation.Metadata = metadataAny
    }
    if responseAny, err := anypb.New(executeResp); err == nil {
        operation.Result = &longrunning.Operation_Response{Response: responseAny}
    }

    // ストリームに送信
    if err := stream.Send(operation); err != nil {
        return err
    }

    log.Printf("Execute completed with ExecutedActionMetadata")
    return nil
}
```

### 必要なimport

```go
import (
    "time"
    "google.golang.org/protobuf/types/known/timestamppb"
    "google.golang.org/protobuf/types/known/anypb"
    // その他のimport...
)
```

### Buck2互換性の確認

実装後、以下のような出力が確認できれば成功です：

```json
{
  "name": "operations/hello-world-1753131245",
  "metadata": {
    "@type": "type.googleapis.com/build.bazel.remote.execution.v2.ExecuteOperationMetadata",
    "actionDigest": { "hash": "test-hash", "sizeBytes": "100" },
    "partialExecutionMetadata": {
      "worker": "hello-world-worker-1",
      "queuedTimestamp": "2025-07-21T20:54:00.250322Z",
      "workerStartTimestamp": "2025-07-21T20:54:01.250322Z",
      "executionStartTimestamp": "2025-07-21T20:54:03.250322Z",
      "executionCompletedTimestamp": "2025-07-21T20:54:04.250322Z"
      // その他のタイムスタンプ...
    },
    "stage": "COMPLETED"
  },
  "response": {
    "result": {
      "executionMetadata": {
        "worker": "hello-world-worker-1",
        "queuedTimestamp": "2025-07-21T20:54:00.250322Z"
        // 同じタイムスタンプ情報...
      }
    }
  }
}
```

## クライアント側実装

### 基本的なメタデータ取得

```go
func testExecution() {
    // gRPC接続とクライアント作成
    conn, _ := grpc.Dial("localhost:50051", grpc.WithTransportCredentials(insecure.NewCredentials()))
    client := remoteexecution.NewExecutionClient(conn)

    // Execute呼び出し
    stream, err := client.Execute(ctx, &remoteexecution.ExecuteRequest{
        ActionDigest: actionDigest,
    })

    // ストリームからOperationを受信
    for {
        operation, err := stream.Recv()
        if err == io.EOF {
            break
        }
        if err != nil {
            log.Fatalf("Stream error: %v", err)
        }

        // メタデータの解析
        if metadata := operation.GetMetadata(); metadata != nil {
            var execMetadata remoteexecution.ExecuteOperationMetadata
            if err := metadata.UnmarshalTo(&execMetadata); err == nil {
                fmt.Printf("Stage: %v\n", execMetadata.Stage)
                fmt.Printf("Action Hash: %s\n", execMetadata.ActionDigest.Hash)

                // ステージごとの処理
                switch execMetadata.Stage {
                case remoteexecution.ExecutionStage_CACHE_CHECK:
                    fmt.Println("キャッシュをチェック中...")
                case remoteexecution.ExecutionStage_QUEUED:
                    fmt.Println("実行キューに登録されました")
                case remoteexecution.ExecutionStage_EXECUTING:
                    fmt.Println("実行中...")
                case remoteexecution.ExecutionStage_COMPLETED:
                    fmt.Println("実行完了")
                }
            }
        }

        // 完了時の結果処理
        if operation.Done {
            if response := operation.GetResponse(); response != nil {
                var executeResp remoteexecution.ExecuteResponse
                if err := response.UnmarshalTo(&executeResp); err == nil {
                    fmt.Printf("Exit Code: %d\n", executeResp.Result.ExitCode)
                    fmt.Printf("Stdout: %s\n", executeResp.Result.StdoutRaw)
                }
            }
            break
        }
    }
}
```

### エラーハンドリング付き実装

```go
func robustExecutionClient() {
    stream, err := client.Execute(ctx, executeReq)
    if err != nil {
        log.Fatalf("Execute failed: %v", err)
    }

    for {
        operation, err := stream.Recv()
        if err == io.EOF {
            break
        }
        if err != nil {
            // ストリームエラーの処理
            log.Printf("Stream error: %v", err)
            break
        }

        // メタデータ確認
        if operation.GetMetadata() == nil {
            log.Println("Warning: Operation metadata is missing")
            continue
        }

        var execMetadata remoteexecution.ExecuteOperationMetadata
        if err := operation.GetMetadata().UnmarshalTo(&execMetadata); err != nil {
            log.Printf("Failed to unmarshal metadata: %v", err)
            continue
        }

        // ステージ確認
        if execMetadata.Stage == remoteexecution.ExecutionStage_UNKNOWN {
            log.Println("Warning: Unknown execution stage")
        }

        // ActionDigest確認
        if execMetadata.ActionDigest == nil {
            log.Println("Warning: Action digest is missing from metadata")
        }

        // 正常処理...
    }
}
```

## 動作確認方法

### 1. 基本テスト

```bash
# サーバー起動
./bin/server

# 別ターミナルでExecution APIテスト
./bin/exec-test
```

期待される出力：

```
Operation: operations/hello-world-1753100900, Done: true
Metadata - Stage: COMPLETED, Action Hash: 1e231c2104f5b5a9d70a1d65dacfd74c08a2ec69c35e55adb744576e279f2e87
Exit Code: 0
Stdout: Hello World from Remote Execution!
```

### 2. grpcurlでのテスト

```bash
# Execute APIの呼び出し
grpcurl -d '{
  "instance_name": "test",
  "action_digest": {
    "hash": "abc123",
    "size_bytes": 10
  }
}' -plaintext localhost:50051 \
build.bazel.remote.execution.v2.Execution/Execute
```

### 3. メタデータの詳細確認

カスタムクライアントでより詳細なメタデータを確認：

```go
// メタデータの全フィールド表示
if execMetadata.StdoutStreamName != "" {
    fmt.Printf("Stdout Stream: %s\n", execMetadata.StdoutStreamName)
}
if execMetadata.StderrStreamName != "" {
    fmt.Printf("Stderr Stream: %s\n", execMetadata.StderrStreamName)
}
if execMetadata.PartialExecutionMetadata != nil {
    fmt.Printf("Partial Metadata: %+v\n", execMetadata.PartialExecutionMetadata)
}
```

## トラブルシューティング

### よくあるエラー

1. **"The execution metadata are not defined"** ✅ **解決済み**
   - **原因**: `operation.Metadata`フィールドが設定されていない、または`ExecutedActionMetadata`が不足
   - **解決**: 完全な`ExecutedActionMetadata`実装により解消
   - **対策**: `ActionResult.execution_metadata`と`ExecuteOperationMetadata.partial_execution_metadata`の両方を設定

2. **"Invalid execution stage"**
   - **原因**: `ExecutionStage_UNKNOWN`を設定している
   - **対策**: 適切なステージ（COMPLETED等）を設定する

3. **"Action digest missing"**
   - **原因**: `ActionDigest`フィールドが`nil`
   - **対策**: リクエストの`ActionDigest`を正しく設定する

4. **Buck2クライアント互換性エラー** ✅ **解決済み**
   - **原因**: `ExecutedActionMetadata`の詳細フィールド不足
   - **解決**: 全タイムスタンプフィールドとワーカー情報の完全実装
   - **確認**: Buck2クライアントでの動作確認済み

### デバッグ方法

```go
// メタデータのデバッグ出力
log.Printf("Setting metadata: Stage=%v, ActionDigest=%s",
    metadata.Stage, metadata.ActionDigest.Hash)

// anypb変換の確認
if metadataAny, err := anypb.New(metadata); err != nil {
    log.Printf("Failed to create Any from metadata: %v", err)
} else {
    log.Printf("Metadata Any created successfully, TypeUrl: %s", metadataAny.TypeUrl)
}
```

## 参考リンク

- [Remote Execution API Specification](https://github.com/bazelbuild/remote-apis)
- [Google Long Running Operations](https://cloud.google.com/apis/design/standard_methods#long_running_operations)
- [Protocol Buffers Any Type](https://developers.google.com/protocol-buffers/docs/proto3#any)
