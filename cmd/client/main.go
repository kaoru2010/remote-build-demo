package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

func main() {
	serverAddr := flag.String("server", "localhost:50051", "The server address in the format of host:port")
	instanceName := flag.String("instance", "", "The instance name for the remote execution server")
	flag.Parse()

	// サーバーに接続
	conn, err := grpc.Dial(*serverAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("did not connect: %v", err)
	}
	defer conn.Close()

	// Capabilitiesクライアントを作成
	client := remoteexecution.NewCapabilitiesClient(conn)

	// Context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()

	// GetCapabilitiesを呼び出し
	fmt.Printf("Calling GetCapabilities with instance_name: %s\n", *instanceName)
	req := &remoteexecution.GetCapabilitiesRequest{
		InstanceName: *instanceName,
	}

	resp, err := client.GetCapabilities(ctx, req)
	if err != nil {
		log.Fatalf("GetCapabilities failed: %v", err)
	}

	// レスポンスを表示
	fmt.Println("Server Capabilities:")
	fmt.Printf("  API Version - Low: %d.%d.%d, High: %d.%d.%d\n",
		resp.LowApiVersion.Major, resp.LowApiVersion.Minor, resp.LowApiVersion.Patch,
		resp.HighApiVersion.Major, resp.HighApiVersion.Minor, resp.HighApiVersion.Patch)

	if resp.CacheCapabilities != nil {
		fmt.Println("  Cache Capabilities:")
		fmt.Printf("    Digest Functions: %v\n", resp.CacheCapabilities.DigestFunctions)
		fmt.Printf("    Max Batch Total Size: %d bytes\n", resp.CacheCapabilities.MaxBatchTotalSizeBytes)
		fmt.Printf("    Action Cache Update Enabled: %t\n", resp.CacheCapabilities.ActionCacheUpdateCapabilities.UpdateEnabled)
	}

	if resp.ExecutionCapabilities != nil {
		fmt.Println("  Execution Capabilities:")
		fmt.Printf("    Digest Function: %v\n", resp.ExecutionCapabilities.DigestFunction)
		fmt.Printf("    Execution Enabled: %t\n", resp.ExecutionCapabilities.ExecEnabled)
	}

	fmt.Println("Successfully connected to remote execution server!")
} 