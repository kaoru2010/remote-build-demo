package main

import (
	"context"
	"crypto/sha256"
	"fmt"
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

	// CASクライアントを作成
	client := remoteexecution.NewContentAddressableStorageClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()

	fmt.Println("Testing ContentAddressableStorage service...")

	// テストデータ
	testData := []byte("Hello, Remote Execution!")
	hash := sha256.Sum256(testData)
	
	digest := &remoteexecution.Digest{
		Hash:      fmt.Sprintf("%x", hash),
		SizeBytes: int64(len(testData)),
	}

	fmt.Printf("Test data: %s\n", string(testData))
	fmt.Printf("SHA256 digest: %s (%d bytes)\n", digest.Hash, digest.SizeBytes)

	// 1. FindMissingBlobs をテスト
	fmt.Println("\n=== Testing FindMissingBlobs ===")
	findReq := &remoteexecution.FindMissingBlobsRequest{
		InstanceName: "",
		BlobDigests:  []*remoteexecution.Digest{digest},
	}

	findResp, err := client.FindMissingBlobs(ctx, findReq)
	if err != nil {
		log.Fatalf("FindMissingBlobs failed: %v", err)
	}
	fmt.Printf("Missing blobs: %d\n", len(findResp.MissingBlobDigests))

	// 2. BatchUpdateBlobs をテスト
	fmt.Println("\n=== Testing BatchUpdateBlobs ===")
	updateReq := &remoteexecution.BatchUpdateBlobsRequest{
		InstanceName: "",
		Requests: []*remoteexecution.BatchUpdateBlobsRequest_Request{
			{
				Digest: digest,
				Data:   testData,
			},
		},
	}

	updateResp, err := client.BatchUpdateBlobs(ctx, updateReq)
	if err != nil {
		log.Fatalf("BatchUpdateBlobs failed: %v", err)
	}
	fmt.Printf("Upload responses: %d\n", len(updateResp.Responses))
	for i, resp := range updateResp.Responses {
		fmt.Printf("  Response %d: status code %d\n", i, resp.Status.Code)
	}

	// 3. BatchReadBlobs をテスト
	fmt.Println("\n=== Testing BatchReadBlobs ===")
	readReq := &remoteexecution.BatchReadBlobsRequest{
		InstanceName: "",
		Digests:      []*remoteexecution.Digest{digest},
	}

	readResp, err := client.BatchReadBlobs(ctx, readReq)
	if err != nil {
		log.Fatalf("BatchReadBlobs failed: %v", err)
	}
	fmt.Printf("Read responses: %d\n", len(readResp.Responses))
	for i, resp := range readResp.Responses {
		fmt.Printf("  Response %d: status code %d, data: %s\n", 
			i, resp.Status.Code, string(resp.Data))
	}

	fmt.Println("\n✅ ContentAddressableStorage service is working!")
} 