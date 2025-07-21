package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

func main() {
	// サーバーに接続
	conn, err := grpc.Dial("localhost:50051", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	// Executionクライアントを作成
	client := remoteexecution.NewExecutionClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()

	fmt.Println("Testing Execution service...")

	// テスト用のAction digestを作成（実際のActionではないがHello World実装なので問題なし）
	testAction := "test-action-content"
	hash := sha256.Sum256([]byte(testAction))
	
	actionDigest := &remoteexecution.Digest{
		Hash:      fmt.Sprintf("%x", hash),
		SizeBytes: int64(len(testAction)),
	}

	fmt.Printf("Test Action digest: %s (%d bytes)\n", actionDigest.Hash, actionDigest.SizeBytes)

	// 1. Execute をテスト
	fmt.Println("\n=== Testing Execute ===")
	executeReq := &remoteexecution.ExecuteRequest{
		InstanceName:  "",
		ActionDigest:  actionDigest,
		SkipCacheLookup: false,
	}

	stream, err := client.Execute(ctx, executeReq)
	if err != nil {
		log.Fatalf("Execute failed: %v", err)
	}

	fmt.Println("Waiting for execution results...")
	for {
		operation, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("Failed to receive operation: %v", err)
		}

		fmt.Printf("Operation: %s, Done: %t\n", operation.Name, operation.Done)
		
		// メタデータの表示
		if metadata := operation.GetMetadata(); metadata != nil {
			var execMetadata remoteexecution.ExecuteOperationMetadata
			if err := metadata.UnmarshalTo(&execMetadata); err == nil {
				fmt.Printf("Metadata - Stage: %v, Action Hash: %s\n", 
					execMetadata.Stage, execMetadata.ActionDigest.Hash)
			}
		}
		
		if operation.Done {
			// レスポンスの詳細を表示
			if response := operation.GetResponse(); response != nil {
				var executeResp remoteexecution.ExecuteResponse
				if err := response.UnmarshalTo(&executeResp); err == nil {
					fmt.Printf("Exit Code: %d\n", executeResp.Result.ExitCode)
					fmt.Printf("Stdout: %s\n", string(executeResp.Result.StdoutRaw))
					fmt.Printf("Stderr: %s\n", string(executeResp.Result.StderrRaw))
					fmt.Printf("Cached: %t\n", executeResp.CachedResult)
					fmt.Printf("Message: %s\n", executeResp.Message)
					fmt.Printf("Status Code: %d\n", executeResp.Status.Code)
				}
			}
			break
		}
	}

	// 2. WaitExecution をテスト
	fmt.Println("\n=== Testing WaitExecution ===")
	waitReq := &remoteexecution.WaitExecutionRequest{
		Name: "operations/test-wait-execution",
	}

	waitStream, err := client.WaitExecution(ctx, waitReq)
	if err != nil {
		log.Fatalf("WaitExecution failed: %v", err)
	}

	fmt.Println("Waiting for wait execution results...")
	for {
		operation, err := waitStream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("Failed to receive wait operation: %v", err)
		}

		fmt.Printf("Wait Operation: %s, Done: %t\n", operation.Name, operation.Done)
		
		// Wait Executionのメタデータ表示
		if metadata := operation.GetMetadata(); metadata != nil {
			var execMetadata remoteexecution.ExecuteOperationMetadata
			if err := metadata.UnmarshalTo(&execMetadata); err == nil {
				fmt.Printf("Wait Metadata - Stage: %v, Action Hash: %s\n", 
					execMetadata.Stage, execMetadata.ActionDigest.Hash)
			}
		}
		
		if operation.Done {
			if response := operation.GetResponse(); response != nil {
				var executeResp remoteexecution.ExecuteResponse
				if err := response.UnmarshalTo(&executeResp); err == nil {
					fmt.Printf("Wait Exit Code: %d\n", executeResp.Result.ExitCode)
					fmt.Printf("Wait Stdout: %s\n", string(executeResp.Result.StdoutRaw))
					fmt.Printf("Wait Message: %s\n", executeResp.Message)
				}
			}
			break
		}
	}

	fmt.Println("\n✅ Execution service is working!")
} 