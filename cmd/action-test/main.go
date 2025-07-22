package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"log"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

func main() {
	serverAddr := flag.String("server", "localhost:50051", "The server address in the format of host:port")
	flag.Parse()

	// サーバーに接続
	conn, err := grpc.Dial(*serverAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	casClient := remoteexecution.NewContentAddressableStorageClient(conn)
	execClient := remoteexecution.NewExecutionClient(conn)

	log.Printf("🧪 Testing Action/Command workflow...")

	// 1. Command を作成
	command := &remoteexecution.Command{
		Arguments: []string{"echo", "Hello from Action/Command!", "&&", "env", "|", "grep", "CUSTOM"},
		EnvironmentVariables: []*remoteexecution.Command_EnvironmentVariable{
			{Name: "CUSTOM_VAR", Value: "action_test_value"},
			{Name: "TEST_ENV", Value: "protobuf_works"},
		},
	}

	// Command を CAS に保存
	commandData, err := proto.Marshal(command)
	if err != nil {
		log.Fatalf("Failed to marshal command: %v", err)
	}

	commandHash := sha256.Sum256(commandData)
	commandDigest := &remoteexecution.Digest{
		Hash:      hex.EncodeToString(commandHash[:]),
		SizeBytes: int64(len(commandData)),
	}

	log.Printf("📝 Command: %v", command.Arguments)
	log.Printf("🌍 Environment: %v", command.EnvironmentVariables)
	log.Printf("🔑 Command digest: %s", commandDigest.Hash[:8])

	// Command を CAS にアップロード
	updateReq := &remoteexecution.BatchUpdateBlobsRequest{
		InstanceName: "action-test",
		Requests: []*remoteexecution.BatchUpdateBlobsRequest_Request{
			{
				Digest: commandDigest,
				Data:   commandData,
			},
		},
	}

	updateResp, err := casClient.BatchUpdateBlobs(context.Background(), updateReq)
	if err != nil {
		log.Fatalf("Failed to upload command: %v", err)
	}

	if len(updateResp.Responses) == 0 || updateResp.Responses[0].Status.Code != 0 {
		log.Fatalf("Command upload failed")
	}

	log.Printf("✅ Command uploaded to CAS")

	// 2. ダミーの入力ルートダイジェストを作成（空のディレクトリ）
	emptyDirData := []byte{} // 実際は Directory protobuf だが、テスト用に簡略化
	emptyDirHash := sha256.Sum256(emptyDirData)
	inputRootDigest := &remoteexecution.Digest{
		Hash:      hex.EncodeToString(emptyDirHash[:]),
		SizeBytes: int64(len(emptyDirData)),
	}

	// 空のディレクトリもCASにアップロード
	updateReq2 := &remoteexecution.BatchUpdateBlobsRequest{
		InstanceName: "action-test",
		Requests: []*remoteexecution.BatchUpdateBlobsRequest_Request{
			{
				Digest: inputRootDigest,
				Data:   emptyDirData,
			},
		},
	}

	_, err = casClient.BatchUpdateBlobs(context.Background(), updateReq2)
	if err != nil {
		log.Fatalf("Failed to upload empty directory: %v", err)
	}

	// 3. Action を作成
	action := &remoteexecution.Action{
		CommandDigest:   commandDigest,
		InputRootDigest: inputRootDigest,
	}

	// Action を CAS に保存
	actionData, err := proto.Marshal(action)
	if err != nil {
		log.Fatalf("Failed to marshal action: %v", err)
	}

	actionHash := sha256.Sum256(actionData)
	actionDigest := &remoteexecution.Digest{
		Hash:      hex.EncodeToString(actionHash[:]),
		SizeBytes: int64(len(actionData)),
	}

	log.Printf("📋 Action digest: %s", actionDigest.Hash[:8])

	// Action を CAS にアップロード
	updateReq3 := &remoteexecution.BatchUpdateBlobsRequest{
		InstanceName: "action-test",
		Requests: []*remoteexecution.BatchUpdateBlobsRequest_Request{
			{
				Digest: actionDigest,
				Data:   actionData,
			},
		},
	}

	_, err = casClient.BatchUpdateBlobs(context.Background(), updateReq3)
	if err != nil {
		log.Fatalf("Failed to upload action: %v", err)
	}

	log.Printf("✅ Action uploaded to CAS")

	// 4. Execute を実行
	log.Printf("🚀 Executing action via CAS...")

	executeReq := &remoteexecution.ExecuteRequest{
		InstanceName:    "action-test",
		ActionDigest:    actionDigest,
		SkipCacheLookup: true,
	}

	stream, err := execClient.Execute(context.Background(), executeReq)
	if err != nil {
		log.Fatalf("Execute failed: %v", err)
	}

	// 結果を受信
	for {
		operation, err := stream.Recv()
		if err != nil {
			log.Fatalf("Stream error: %v", err)
		}

		log.Printf("📨 Operation: %s (done: %t)", operation.Name, operation.Done)

		if operation.Done {
			if result := operation.GetResponse(); result != nil {
				var executeResp remoteexecution.ExecuteResponse
				if err := result.UnmarshalTo(&executeResp); err == nil {
					log.Printf("🎉 Execution completed!")
					log.Printf("📊 Exit code: %d", executeResp.Result.ExitCode)
					log.Printf("📄 Stdout:\n%s", string(executeResp.Result.StdoutRaw))
					if len(executeResp.Result.StderrRaw) > 0 {
						log.Printf("⚠️  Stderr:\n%s", string(executeResp.Result.StderrRaw))
					}
				}
			}
			break
		}
	}

	log.Printf("🏁 Action/Command test completed")
}
