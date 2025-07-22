package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"log"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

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

	// ContentAddressableStorage クライアントを作成
	casClient := remoteexecution.NewContentAddressableStorageClient(conn)

	log.Printf("🧪 Testing CAS operations...")

	// テストデータ
	testData := []byte("Hello, Content Addressable Storage!")

	// 正しいハッシュを計算
	hash := sha256.Sum256(testData)
	digest := &remoteexecution.Digest{
		Hash:      hex.EncodeToString(hash[:]),
		SizeBytes: int64(len(testData)),
	}

	log.Printf("📝 Test data: %s", string(testData))
	log.Printf("🔑 SHA256: %s (%d bytes)", digest.Hash[:8], digest.SizeBytes)

	// 1. BatchUpdateBlobs でデータを保存
	log.Printf("1️⃣  Testing BatchUpdateBlobs...")
	updateReq := &remoteexecution.BatchUpdateBlobsRequest{
		InstanceName: "cas-test",
		Requests: []*remoteexecution.BatchUpdateBlobsRequest_Request{
			{
				Digest: digest,
				Data:   testData,
			},
		},
	}

	updateResp, err := casClient.BatchUpdateBlobs(context.Background(), updateReq)
	if err != nil {
		log.Fatalf("BatchUpdateBlobs failed: %v", err)
	}

	if len(updateResp.Responses) == 0 {
		log.Fatalf("No response from BatchUpdateBlobs")
	}

	storedDigest := updateResp.Responses[0].Digest
	log.Printf("✅ Stored blob with digest: %s", storedDigest.Hash[:8])

	// 2. FindMissingBlobs で存在確認
	log.Printf("2️⃣  Testing FindMissingBlobs...")
	findReq := &remoteexecution.FindMissingBlobsRequest{
		InstanceName: "cas-test",
		BlobDigests: []*remoteexecution.Digest{
			storedDigest,
			// 存在しないダミーdigest
			{
				Hash:      "0000000000000000000000000000000000000000000000000000000000000000",
				SizeBytes: 999,
			},
		},
	}

	findResp, err := casClient.FindMissingBlobs(context.Background(), findReq)
	if err != nil {
		log.Fatalf("FindMissingBlobs failed: %v", err)
	}

	log.Printf("📊 Missing blobs: %d/%d", len(findResp.MissingBlobDigests), len(findReq.BlobDigests))
	for _, missing := range findResp.MissingBlobDigests {
		log.Printf("📭 Missing: %s", missing.Hash[:8])
	}

	// 3. BatchReadBlobs でデータを読み込み
	log.Printf("3️⃣  Testing BatchReadBlobs...")
	readReq := &remoteexecution.BatchReadBlobsRequest{
		InstanceName: "cas-test",
		Digests: []*remoteexecution.Digest{
			storedDigest,
		},
	}

	readResp, err := casClient.BatchReadBlobs(context.Background(), readReq)
	if err != nil {
		log.Fatalf("BatchReadBlobs failed: %v", err)
	}

	if len(readResp.Responses) == 0 {
		log.Fatalf("No response from BatchReadBlobs")
	}

	readData := readResp.Responses[0].Data
	log.Printf("📖 Read data: %s", string(readData))

	// データ検証
	if string(readData) == string(testData) {
		log.Printf("🎉 CAS test PASSED! Data integrity verified.")
	} else {
		log.Printf("❌ CAS test FAILED! Data mismatch.")
		log.Printf("   Expected: %s", string(testData))
		log.Printf("   Got:      %s", string(readData))
	}

	log.Printf("🏁 CAS test completed")
}
