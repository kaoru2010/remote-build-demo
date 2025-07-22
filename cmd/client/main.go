package main

import (
	"context"
	"flag"
	"io"
	"log"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

func main() {
	serverAddr := flag.String("server", "localhost:50051", "The server address in the format of host:port")
	command := flag.String("command", "echo Hello Docker + Nix!", "Command to execute in Docker + Nix environment")
	flag.Parse()

	// サーバーに接続
	conn, err := grpc.Dial(*serverAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	// Execution クライアントを作成
	execClient := remoteexecution.NewExecutionClient(conn)

	log.Printf("🚀 Testing Docker + Nix execution with command: %s", *command)

	// ExecuteRequest を作成（プロトタイプ用にHashにコマンドを設定）
	req := &remoteexecution.ExecuteRequest{
		InstanceName: "docker-nix-test",
		ActionDigest: &remoteexecution.Digest{
			Hash:      *command, // プロトタイプ用: コマンドをハッシュとして渡す
			SizeBytes: int64(len(*command)),
		},
		SkipCacheLookup: true,
	}

	// Execute を実行
	log.Printf("📡 Calling Execute...")
	stream, err := execClient.Execute(context.Background(), req)
	if err != nil {
		log.Fatalf("Execute failed: %v", err)
	}

	// レスポンスを受信
	for {
		operation, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("Stream error: %v", err)
		}

		log.Printf("📨 Received operation: %s (done: %t)", operation.Name, operation.Done)

		// メタデータの解析
		if operation.Metadata != nil {
			var metadata remoteexecution.ExecuteOperationMetadata
			if err := operation.Metadata.UnmarshalTo(&metadata); err == nil {
				log.Printf("🔍 Stage: %s", metadata.Stage)
				if metadata.ActionDigest != nil {
					log.Printf("🔍 ActionDigest: %s", metadata.ActionDigest.Hash)
				}
			}
		}

		// 完了時のレスポンス処理
		if operation.Done {
			if result := operation.GetResponse(); result != nil {
				var executeResp remoteexecution.ExecuteResponse
				if err := result.UnmarshalTo(&executeResp); err == nil {
					log.Printf("✅ Execution completed!")
					log.Printf("📊 Exit code: %d", executeResp.Result.ExitCode)
					log.Printf("📄 Stdout: %s", string(executeResp.Result.StdoutRaw))
					if len(executeResp.Result.StderrRaw) > 0 {
						log.Printf("⚠️  Stderr: %s", string(executeResp.Result.StderrRaw))
					}
					log.Printf("💬 Message: %s", executeResp.Message)

					// 実行メタデータの表示
					if executeResp.Result.ExecutionMetadata != nil {
						metadata := executeResp.Result.ExecutionMetadata
						log.Printf("🤖 Worker: %s", metadata.Worker)
						if metadata.ExecutionStartTimestamp != nil && metadata.ExecutionCompletedTimestamp != nil {
							duration := metadata.ExecutionCompletedTimestamp.AsTime().Sub(metadata.ExecutionStartTimestamp.AsTime())
							log.Printf("⏱️  Execution duration: %v", duration)
						}
					}
				}
			}

			if errorResult := operation.GetError(); errorResult != nil {
				log.Printf("❌ Operation failed: %s", errorResult.Message)
			}
		}
	}

	log.Printf("🏁 Client test completed")
}
