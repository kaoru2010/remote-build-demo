package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"

	grpcstatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	"github.com/bazelbuild/remote-apis/build/bazel/semver"
)

// Server implements the remote execution capabilities service
type server struct {
	remoteexecution.UnimplementedCapabilitiesServer
	remoteexecution.UnimplementedContentAddressableStorageServer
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

	// gRPCリフレクションを有効にする（grpc_cliなどで使用可能）
	reflection.Register(s)

	log.Printf("Remote execution gRPC server listening at %v", lis.Addr())
	log.Printf("Services: Capabilities, ContentAddressableStorage")
	if err := s.Serve(lis); err != nil {
		log.Fatalf("failed to serve: %v", err)
	}
}
