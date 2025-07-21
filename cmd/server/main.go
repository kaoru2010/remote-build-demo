package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	grpcstatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/genproto/googleapis/longrunning"
	"google.golang.org/protobuf/types/known/anypb"
	
	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	"github.com/bazelbuild/remote-apis/build/bazel/semver"
)

// Server implements the remote execution services
type server struct {
	remoteexecution.UnimplementedCapabilitiesServer
	remoteexecution.UnimplementedContentAddressableStorageServer
	remoteexecution.UnimplementedExecutionServer
}

func (s *server) GetCapabilities(ctx context.Context, req *remoteexecution.GetCapabilitiesRequest) (*remoteexecution.ServerCapabilities, error) {
	log.Printf("GetCapabilities called with instance_name: %s", req.InstanceName)
	
	// Hello World的なレスポンスを返す
	capabilities := &remoteexecution.ServerCapabilities{
		CacheCapabilities: &remoteexecution.CacheCapabilities{
			DigestFunctions: []remoteexecution.DigestFunction_Value{
				remoteexecution.DigestFunction_SHA256,
			},
			ActionCacheUpdateCapabilities: &remoteexecution.ActionCacheUpdateCapabilities{
				UpdateEnabled: true,
			},
			CachePriorityCapabilities: &remoteexecution.PriorityCapabilities{
				Priorities: []*remoteexecution.PriorityCapabilities_PriorityRange{
					{
						MinPriority: 0,
						MaxPriority: 100,
					},
				},
			},
			MaxBatchTotalSizeBytes:      1024 * 1024, // 1MB
			SymlinkAbsolutePathStrategy: remoteexecution.SymlinkAbsolutePathStrategy_ALLOWED,
		},
		ExecutionCapabilities: &remoteexecution.ExecutionCapabilities{
			DigestFunction: remoteexecution.DigestFunction_SHA256,
			ExecEnabled:    true,
			ExecutionPriorityCapabilities: &remoteexecution.PriorityCapabilities{
				Priorities: []*remoteexecution.PriorityCapabilities_PriorityRange{
					{
						MinPriority: 0,
						MaxPriority: 100,
					},
				},
			},
		},
		DeprecatedApiVersion: &semver.SemVer{
			Major: 2,
			Minor: 0,
			Patch: 0,
		},
		LowApiVersion: &semver.SemVer{
			Major: 2,
			Minor: 0,
			Patch: 0,
		},
		HighApiVersion: &semver.SemVer{
			Major: 2,
			Minor: 0,
			Patch: 0,
		},
	}
	
	return capabilities, nil
}

// ContentAddressableStorage サービスの実装

func (s *server) FindMissingBlobs(ctx context.Context, req *remoteexecution.FindMissingBlobsRequest) (*remoteexecution.FindMissingBlobsResponse, error) {
	log.Printf("FindMissingBlobs called with instance_name: %s, blob count: %d", req.InstanceName, len(req.BlobDigests))
	
	// Hello World実装: すべてのblobが見つからないと返す
	return &remoteexecution.FindMissingBlobsResponse{
		MissingBlobDigests: req.BlobDigests,
	}, nil
}

func (s *server) BatchUpdateBlobs(ctx context.Context, req *remoteexecution.BatchUpdateBlobsRequest) (*remoteexecution.BatchUpdateBlobsResponse, error) {
	log.Printf("BatchUpdateBlobs called with instance_name: %s, request count: %d", req.InstanceName, len(req.Requests))
	
	// Hello World実装: すべて成功したと返す
	responses := make([]*remoteexecution.BatchUpdateBlobsResponse_Response, len(req.Requests))
	for i, blobReq := range req.Requests {
		responses[i] = &remoteexecution.BatchUpdateBlobsResponse_Response{
			Digest: blobReq.Digest,
			Status: &grpcstatus.Status{
				Code: int32(codes.OK),
			},
		}
	}
	
	return &remoteexecution.BatchUpdateBlobsResponse{
		Responses: responses,
	}, nil
}

func (s *server) BatchReadBlobs(ctx context.Context, req *remoteexecution.BatchReadBlobsRequest) (*remoteexecution.BatchReadBlobsResponse, error) {
	log.Printf("BatchReadBlobs called with instance_name: %s, digest count: %d", req.InstanceName, len(req.Digests))
	
	// Hello World実装: 空のデータを返す
	responses := make([]*remoteexecution.BatchReadBlobsResponse_Response, len(req.Digests))
	for i, digest := range req.Digests {
		responses[i] = &remoteexecution.BatchReadBlobsResponse_Response{
			Digest: digest,
			Data:   []byte("Hello World from CAS!"),
			Status: &grpcstatus.Status{
				Code: int32(codes.OK),
			},
		}
	}
	
	return &remoteexecution.BatchReadBlobsResponse{
		Responses: responses,
	}, nil
}

func (s *server) GetTree(req *remoteexecution.GetTreeRequest, stream remoteexecution.ContentAddressableStorage_GetTreeServer) error {
	log.Printf("GetTree called with instance_name: %s", req.InstanceName)
	
	// Hello World実装: 空のディレクトリを返す
	return status.Errorf(codes.NotFound, "tree not found")
}

// Execution サービスの実装

func (s *server) Execute(req *remoteexecution.ExecuteRequest, stream remoteexecution.Execution_ExecuteServer) error {
	log.Printf("Execute called with instance_name: %s, action_digest: %s", 
		req.InstanceName, req.ActionDigest.Hash)
	
	// Hello World実装: 簡単な成功レスポンスを返す
	operationName := fmt.Sprintf("operations/hello-world-%d", time.Now().Unix())
	
	// ExecuteResponseを作成
	executeResp := &remoteexecution.ExecuteResponse{
		Result: &remoteexecution.ActionResult{
			ExitCode: 0,
			StdoutRaw: []byte("Hello World from Remote Execution!"),
			StderrRaw: []byte(""),
		},
		CachedResult: false,
		Status: &grpcstatus.Status{
			Code: int32(codes.OK),
		},
		Message: "Hello World execution completed successfully",
	}
	
	// ExecuteOperationMetadataを作成
	metadata := &remoteexecution.ExecuteOperationMetadata{
		Stage:        remoteexecution.ExecutionStage_COMPLETED,
		ActionDigest: req.ActionDigest,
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
	
	// レスポンスをOperationにセット
	if responseAny, err := anypb.New(executeResp); err == nil {
		operation.Result = &longrunning.Operation_Response{
			Response: responseAny,
		}
	}
	
	// ストリームに送信
	if err := stream.Send(operation); err != nil {
		return err
	}
	
	log.Printf("Execute completed: %s", operationName)
	return nil
}

func (s *server) WaitExecution(req *remoteexecution.WaitExecutionRequest, stream remoteexecution.Execution_WaitExecutionServer) error {
	log.Printf("WaitExecution called with operation name: %s", req.Name)
	
	// Hello World実装: すでに完了したOperationを返す
	executeResp := &remoteexecution.ExecuteResponse{
		Result: &remoteexecution.ActionResult{
			ExitCode: 0,
			StdoutRaw: []byte("Hello World from WaitExecution!"),
			StderrRaw: []byte(""),
		},
		CachedResult: false,
		Status: &grpcstatus.Status{
			Code: int32(codes.OK),
		},
		Message: "WaitExecution completed successfully",
	}
	
	// WaitExecutionのメタデータを作成（ダミーのaction_digest）
	waitMetadata := &remoteexecution.ExecuteOperationMetadata{
		Stage: remoteexecution.ExecutionStage_COMPLETED,
		ActionDigest: &remoteexecution.Digest{
			Hash:      "dummy-wait-execution-hash",
			SizeBytes: 1,
		},
	}
	
	operation := &longrunning.Operation{
		Name: req.Name,
		Done: true,
	}
	
	// メタデータをOperationにセット
	if metadataAny, err := anypb.New(waitMetadata); err == nil {
		operation.Metadata = metadataAny
	}
	
	if responseAny, err := anypb.New(executeResp); err == nil {
		operation.Result = &longrunning.Operation_Response{
			Response: responseAny,
		}
	}
	
	if err := stream.Send(operation); err != nil {
		return err
	}
	
	log.Printf("WaitExecution completed: %s", req.Name)
	return nil
}

func main() {
	port := flag.Int("port", 50051, "The server port")
	flag.Parse()

	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	s := grpc.NewServer()
	serverImpl := &server{}
	
	// 複数のサービスを登録
	remoteexecution.RegisterCapabilitiesServer(s, serverImpl)
	remoteexecution.RegisterContentAddressableStorageServer(s, serverImpl)
	remoteexecution.RegisterExecutionServer(s, serverImpl)
	
	// gRPCリフレクションを有効にする（grpc_cliなどで使用可能）
	reflection.Register(s)

	log.Printf("Remote execution gRPC server listening at %v", lis.Addr())
	log.Printf("Services: Capabilities, ContentAddressableStorage, Execution")
	if err := s.Serve(lis); err != nil {
		log.Fatalf("failed to serve: %v", err)
	}
}
