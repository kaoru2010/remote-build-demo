package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

func computeDigest(data []byte) *remoteexecution.Digest {
	hash := sha256.Sum256(data)
	return &remoteexecution.Digest{
		Hash:      hex.EncodeToString(hash[:]),
		SizeBytes: int64(len(data)),
	}
}

func uploadBlob(client remoteexecution.ContentAddressableStorageClient, data []byte, digest *remoteexecution.Digest) error {
	req := &remoteexecution.BatchUpdateBlobsRequest{
		InstanceName: "test-input-output",
		Requests: []*remoteexecution.BatchUpdateBlobsRequest_Request{
			{
				Digest: digest,
				Data:   data,
			},
		},
	}

	resp, err := client.BatchUpdateBlobs(context.Background(), req)
	if err != nil {
		return fmt.Errorf("failed to upload blob: %v", err)
	}

	if len(resp.Responses) > 0 && resp.Responses[0].Status.Code != 0 {
		return fmt.Errorf("upload failed: %s", resp.Responses[0].Status.Message)
	}

	log.Printf("✅ Uploaded blob: %s (%d bytes)", digest.Hash[:8], len(data))
	return nil
}

func createTestInputDirectory(casClient remoteexecution.ContentAddressableStorageClient) (*remoteexecution.Digest, error) {
	// テストファイル1: hello.txt
	helloContent := []byte("Hello, World from input file!")
	helloDigest := computeDigest(helloContent)
	if err := uploadBlob(casClient, helloContent, helloDigest); err != nil {
		return nil, fmt.Errorf("failed to upload hello.txt: %v", err)
	}

	// テストファイル2: script.sh (実行可能)
	scriptContent := []byte("#!/bin/bash\necho 'Script executed!' > output.txt\necho 'Done'\n")
	scriptDigest := computeDigest(scriptContent)
	if err := uploadBlob(casClient, scriptContent, scriptDigest); err != nil {
		return nil, fmt.Errorf("failed to upload script.sh: %v", err)
	}

	// Directoryを作成
	directory := &remoteexecution.Directory{
		Files: []*remoteexecution.FileNode{
			{
				Name:         "hello.txt",
				Digest:       helloDigest,
				IsExecutable: false,
			},
			{
				Name:         "script.sh",
				Digest:       scriptDigest,
				IsExecutable: true,
			},
		},
	}

	// Directoryをシリアライズしてアップロード
	dirData, err := proto.Marshal(directory)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal directory: %v", err)
	}

	dirDigest := computeDigest(dirData)
	if err := uploadBlob(casClient, dirData, dirDigest); err != nil {
		return nil, fmt.Errorf("failed to upload directory: %v", err)
	}

	log.Printf("📁 Created test input directory: %s", dirDigest.Hash[:8])
	return dirDigest, nil
}

func createTestCommand(casClient remoteexecution.ContentAddressableStorageClient) (*remoteexecution.Digest, error) {
	// コマンドを作成: script.shを実行して output.txt を生成
	command := &remoteexecution.Command{
		Arguments: []string{"bash", "script.sh"},
		EnvironmentVariables: []*remoteexecution.Command_EnvironmentVariable{
			{
				Name:  "TEST_ENV",
				Value: "input-output-test",
			},
		},
		OutputFiles: []string{"output.txt"},
	}

	// Commandをシリアライズしてアップロード
	cmdData, err := proto.Marshal(command)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal command: %v", err)
	}

	cmdDigest := computeDigest(cmdData)
	if err := uploadBlob(casClient, cmdData, cmdDigest); err != nil {
		return nil, fmt.Errorf("failed to upload command: %v", err)
	}

	log.Printf("📝 Created test command: %s", cmdDigest.Hash[:8])
	return cmdDigest, nil
}

func createTestAction(casClient remoteexecution.ContentAddressableStorageClient, commandDigest, inputRootDigest *remoteexecution.Digest) (*remoteexecution.Digest, error) {
	// Actionを作成
	action := &remoteexecution.Action{
		CommandDigest:   commandDigest,
		InputRootDigest: inputRootDigest,
	}

	// Actionをシリアライズしてアップロード
	actionData, err := proto.Marshal(action)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal action: %v", err)
	}

	actionDigest := computeDigest(actionData)
	if err := uploadBlob(casClient, actionData, actionDigest); err != nil {
		return nil, fmt.Errorf("failed to upload action: %v", err)
	}

	log.Printf("📋 Created test action: %s", actionDigest.Hash[:8])
	return actionDigest, nil
}

func main() {
	serverAddr := flag.String("server", "localhost:50051", "The server address in the format of host:port")
	flag.Parse()

	log.Printf("🚀 Testing Input/Output processing with server: %s", *serverAddr)

	// サーバーに接続
	conn, err := grpc.Dial(*serverAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	// クライアント作成
	casClient := remoteexecution.NewContentAddressableStorageClient(conn)
	execClient := remoteexecution.NewExecutionClient(conn)

	// 1. テスト用のInput Directoryを作成
	log.Printf("📦 Step 1: Creating test input directory...")
	inputRootDigest, err := createTestInputDirectory(casClient)
	if err != nil {
		log.Fatalf("Failed to create input directory: %v", err)
	}

	// 2. テスト用のCommandを作成
	log.Printf("📝 Step 2: Creating test command...")
	commandDigest, err := createTestCommand(casClient)
	if err != nil {
		log.Fatalf("Failed to create command: %v", err)
	}

	// 3. テスト用のActionを作成
	log.Printf("📋 Step 3: Creating test action...")
	actionDigest, err := createTestAction(casClient, commandDigest, inputRootDigest)
	if err != nil {
		log.Fatalf("Failed to create action: %v", err)
	}

	// 4. Executeを実行
	log.Printf("🚀 Step 4: Executing action with input/output processing...")
	req := &remoteexecution.ExecuteRequest{
		InstanceName:    "test-input-output",
		ActionDigest:    actionDigest,
		SkipCacheLookup: true,
	}

	stream, err := execClient.Execute(context.Background(), req)
	if err != nil {
		log.Fatalf("Execute failed: %v", err)
	}

	// 5. レスポンスを受信して結果を確認
	for {
		operation, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("Stream error: %v", err)
		}

		log.Printf("📨 Received operation: %s (done: %t)", operation.Name, operation.Done)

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

					// Output filesを確認
					if len(executeResp.Result.OutputFiles) > 0 {
						log.Printf("📁 Output files:")
						for _, outputFile := range executeResp.Result.OutputFiles {
							log.Printf("  - %s (digest: %s, executable: %t)",
								outputFile.Path, outputFile.Digest.Hash[:8], outputFile.IsExecutable)
						}
					}

					// Output directoriesを確認
					if len(executeResp.Result.OutputDirectories) > 0 {
						log.Printf("📁 Output directories:")
						for _, outputDir := range executeResp.Result.OutputDirectories {
							log.Printf("  - %s (tree digest: %s)",
								outputDir.Path, outputDir.TreeDigest.Hash[:8])
						}
					}
				}
			}

			if errorResult := operation.GetError(); errorResult != nil {
				log.Printf("❌ Operation failed: %s", errorResult.Message)
			}
		}
	}

	log.Printf("🏁 Input/Output test completed!")
}
