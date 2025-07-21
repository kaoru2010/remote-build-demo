# ExecuteOperationMetadata ガイド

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

1. **"The execution metadata are not defined"**
   - `operation.Metadata`フィールドが設定されていない
   - `ExecuteOperationMetadata`をanypb.Newで変換し忘れ

2. **"Invalid execution stage"**
   - `ExecutionStage_UNKNOWN`を設定している
   - 適切なステージ（COMPLETED等）を設定する

3. **"Action digest missing"**
   - `ActionDigest`フィールドが`nil`
   - リクエストの`ActionDigest`を正しく設定する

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
