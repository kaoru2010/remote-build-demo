package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/genproto/googleapis/longrunning"
	grpcstatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	"github.com/bazelbuild/remote-apis/build/bazel/semver"
)

// CASStore implements a simple filesystem-based Content Addressable Storage
type CASStore struct {
	basePath string
}

// NewCASStore creates a new CAS store with the given base path
func NewCASStore(basePath string) (*CASStore, error) {
	store := &CASStore{basePath: basePath}

	// Ensure base directory exists
	if err := os.MkdirAll(basePath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create CAS directory: %v", err)
	}

	log.Printf("📦 CAS store initialized at: %s", basePath)
	return store, nil
}

// computeDigest calculates SHA256 hash and returns a Digest
func (c *CASStore) computeDigest(data []byte) *remoteexecution.Digest {
	hash := sha256.Sum256(data)
	return &remoteexecution.Digest{
		Hash:      hex.EncodeToString(hash[:]),
		SizeBytes: int64(len(data)),
	}
}

// blobPath returns the filesystem path for a given digest
func (c *CASStore) blobPath(digest *remoteexecution.Digest) string {
	// Split hash into directory structure: cas_store/ab/abcdef123...
	hash := digest.Hash
	if len(hash) < 2 {
		return filepath.Join(c.basePath, "blobs", hash)
	}
	dir := hash[:2]
	return filepath.Join(c.basePath, "blobs", dir, hash)
}

// StoreBlob stores data and returns its digest
func (c *CASStore) StoreBlob(data []byte) (*remoteexecution.Digest, error) {
	digest := c.computeDigest(data)
	path := c.blobPath(digest)

	// Create directory if it doesn't exist
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("failed to create blob directory: %v", err)
	}

	// Skip if already exists
	if _, err := os.Stat(path); err == nil {
		log.Printf("🔄 Blob already exists: %s", digest.Hash[:8])
		return digest, nil
	}

	// Write data to file
	if err := os.WriteFile(path, data, 0644); err != nil {
		return nil, fmt.Errorf("failed to write blob: %v", err)
	}

	log.Printf("💾 Stored blob: %s (%d bytes)", digest.Hash[:8], len(data))
	return digest, nil
}

// ReadBlob reads data for the given digest
func (c *CASStore) ReadBlob(digest *remoteexecution.Digest) ([]byte, error) {
	path := c.blobPath(digest)

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("blob not found: %s", digest.Hash[:8])
		}
		return nil, fmt.Errorf("failed to read blob: %v", err)
	}

	// Verify size matches
	if int64(len(data)) != digest.SizeBytes {
		return nil, fmt.Errorf("blob size mismatch: expected %d, got %d", digest.SizeBytes, len(data))
	}

	log.Printf("📖 Read blob: %s (%d bytes)", digest.Hash[:8], len(data))
	return data, nil
}

// HasBlob checks if a blob exists
func (c *CASStore) HasBlob(digest *remoteexecution.Digest) bool {
	path := c.blobPath(digest)
	_, err := os.Stat(path)
	return err == nil
}

// Server implements the remote execution services
type server struct {
	remoteexecution.UnimplementedCapabilitiesServer
	remoteexecution.UnimplementedContentAddressableStorageServer
	remoteexecution.UnimplementedExecutionServer
	casStore *CASStore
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

	var missingBlobs []*remoteexecution.Digest
	for _, digest := range req.BlobDigests {
		if !s.casStore.HasBlob(digest) {
			missingBlobs = append(missingBlobs, digest)
			log.Printf("📭 Missing blob: %s", digest.Hash[:8])
		} else {
			log.Printf("✅ Found blob: %s", digest.Hash[:8])
		}
	}

	log.Printf("📊 Missing: %d/%d blobs", len(missingBlobs), len(req.BlobDigests))
	return &remoteexecution.FindMissingBlobsResponse{
		MissingBlobDigests: missingBlobs,
	}, nil
}

func (s *server) BatchUpdateBlobs(ctx context.Context, req *remoteexecution.BatchUpdateBlobsRequest) (*remoteexecution.BatchUpdateBlobsResponse, error) {
	log.Printf("BatchUpdateBlobs called with instance_name: %s, request count: %d", req.InstanceName, len(req.Requests))

	responses := make([]*remoteexecution.BatchUpdateBlobsResponse_Response, len(req.Requests))
	for i, blobReq := range req.Requests {
		// Store the blob
		storedDigest, err := s.casStore.StoreBlob(blobReq.Data)

		if err != nil {
			log.Printf("❌ Failed to store blob: %v", err)
			responses[i] = &remoteexecution.BatchUpdateBlobsResponse_Response{
				Digest: blobReq.Digest,
				Status: &grpcstatus.Status{
					Code:    int32(codes.Internal),
					Message: err.Error(),
				},
			}
		} else {
			// Verify digest matches
			if storedDigest.Hash != blobReq.Digest.Hash {
				log.Printf("❌ Digest mismatch: expected %s, got %s", blobReq.Digest.Hash[:8], storedDigest.Hash[:8])
				responses[i] = &remoteexecution.BatchUpdateBlobsResponse_Response{
					Digest: blobReq.Digest,
					Status: &grpcstatus.Status{
						Code:    int32(codes.InvalidArgument),
						Message: "digest mismatch",
					},
				}
			} else {
				responses[i] = &remoteexecution.BatchUpdateBlobsResponse_Response{
					Digest: storedDigest,
					Status: &grpcstatus.Status{
						Code: int32(codes.OK),
					},
				}
			}
		}
	}

	return &remoteexecution.BatchUpdateBlobsResponse{
		Responses: responses,
	}, nil
}

func (s *server) BatchReadBlobs(ctx context.Context, req *remoteexecution.BatchReadBlobsRequest) (*remoteexecution.BatchReadBlobsResponse, error) {
	log.Printf("BatchReadBlobs called with instance_name: %s, digest count: %d", req.InstanceName, len(req.Digests))

	responses := make([]*remoteexecution.BatchReadBlobsResponse_Response, len(req.Digests))
	for i, digest := range req.Digests {
		data, err := s.casStore.ReadBlob(digest)

		if err != nil {
			log.Printf("❌ Failed to read blob %s: %v", digest.Hash[:8], err)
			responses[i] = &remoteexecution.BatchReadBlobsResponse_Response{
				Digest: digest,
				Status: &grpcstatus.Status{
					Code:    int32(codes.NotFound),
					Message: err.Error(),
				},
			}
		} else {
			responses[i] = &remoteexecution.BatchReadBlobsResponse_Response{
				Digest: digest,
				Data:   data,
				Status: &grpcstatus.Status{
					Code: int32(codes.OK),
				},
			}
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

// executeInDockerNix executes a command in Docker + Nix environment
func executeInDockerNix(command []string) (stdout []byte, stderr []byte, exitCode int, err error) {
	log.Printf("🐳 Executing in Docker + Nix: %v", command)

	// nix_root ディレクトリの存在確認
	nixRootPath := "nix_root"
	if _, err := os.Stat(nixRootPath); os.IsNotExist(err) {
		return nil, nil, 1, fmt.Errorf("nix_root directory not found: %s", nixRootPath)
	}

	// Docker volume の存在確認と作成
	checkVolumeCmd := exec.Command("docker", "volume", "inspect", "nix-store")
	if err := checkVolumeCmd.Run(); err != nil {
		log.Printf("📦 Creating nix-store volume...")
		createVolumeCmd := exec.Command("docker", "volume", "create", "nix-store")
		if err := createVolumeCmd.Run(); err != nil {
			return nil, nil, 1, fmt.Errorf("failed to create nix-store volume: %v", err)
		}
	}

	// コマンドをシェルスクリプトとして結合
	commandStr := strings.Join(command, " ")

	// Docker Compose コマンドを構築
	dockerCmd := exec.Command(
		"docker", "compose", "run", "--rm", "nix-shell",
		"nix", "develop", "--command", "bash", "-c", commandStr,
	)

	// nix_root ディレクトリで実行
	dockerCmd.Dir = nixRootPath

	// 実行時間計測開始
	startTime := time.Now()

	// 実行
	output, err := dockerCmd.CombinedOutput()

	duration := time.Since(startTime)
	log.Printf("⏱️  Execution completed in %v", duration)

	if err != nil {
		log.Printf("❌ Command failed: %v", err)
		if exitError, ok := err.(*exec.ExitError); ok {
			return nil, output, exitError.ExitCode(), nil
		}
		return nil, output, 1, nil
	}

	log.Printf("✅ Command succeeded")
	return output, nil, 0, nil
}

func (s *server) Execute(req *remoteexecution.ExecuteRequest, stream remoteexecution.Execution_ExecuteServer) error {
	log.Printf("🚀 Execute called - Docker + Nix prototype")

	// ExecuteRequestの詳細な内容をdump
	log.Printf("📋 ExecuteRequest Details:")
	log.Printf("  InstanceName: '%s'", req.InstanceName)
	log.Printf("  SkipCacheLookup: %t", req.SkipCacheLookup)

	if req.ActionDigest != nil {
		log.Printf("  ActionDigest:")
		log.Printf("  Hash: %s", req.ActionDigest.Hash)
		log.Printf("  SizeBytes: %d", req.ActionDigest.SizeBytes)
	} else {
		log.Printf("  ActionDigest: nil")
	}

	// プロトタイプ実装: ActionDigest.Hash をコマンドとして解釈
	// 例: "echo hello world" のようなコマンドをハッシュとして渡す
	var command []string
	if req.ActionDigest != nil && req.ActionDigest.Hash != "" {
		// ハッシュをコマンドとして解釈（プロトタイプ用）
		commandStr := req.ActionDigest.Hash
		command = strings.Fields(commandStr)
		log.Printf("🔍 Interpreting hash as command: %v", command)
	} else {
		// デフォルトコマンド
		command = []string{"echo", "Hello World from Docker + Nix!"}
		log.Printf("🔧 Using default command: %v", command)
	}

	// 実行時刻の設定
	now := time.Now()
	queuedTime := now
	workerStartTime := now
	inputFetchStart := now
	inputFetchEnd := now
	executionStart := now

	// Docker + Nix環境でコマンド実行
	stdout, stderr, exitCode, err := executeInDockerNix(command)

	executionEnd := time.Now()
	outputUploadStart := executionEnd
	workerEndTime := executionEnd

	var executionError error
	var statusCode codes.Code = codes.OK
	var statusMessage string = "Execution completed successfully"

	if err != nil {
		log.Printf("❌ Execution failed: %v", err)
		statusCode = codes.Internal
		statusMessage = fmt.Sprintf("Execution failed: %v", err)
		executionError = err
	}

	// ExecutedActionMetadataを作成
	executedActionMetadata := &remoteexecution.ExecutedActionMetadata{
		Worker:                         "docker-nix-worker-1",
		QueuedTimestamp:                timestamppb.New(queuedTime),
		WorkerStartTimestamp:           timestamppb.New(workerStartTime),
		WorkerCompletedTimestamp:       timestamppb.New(workerEndTime),
		InputFetchStartTimestamp:       timestamppb.New(inputFetchStart),
		InputFetchCompletedTimestamp:   timestamppb.New(inputFetchEnd),
		ExecutionStartTimestamp:        timestamppb.New(executionStart),
		ExecutionCompletedTimestamp:    timestamppb.New(executionEnd),
		OutputUploadStartTimestamp:     timestamppb.New(outputUploadStart),
		OutputUploadCompletedTimestamp: timestamppb.New(workerEndTime),
	}

	// ExecuteResponseを作成
	executeResp := &remoteexecution.ExecuteResponse{
		Result: &remoteexecution.ActionResult{
			ExitCode:          int32(exitCode),
			StdoutRaw:         stdout,
			StderrRaw:         stderr,
			ExecutionMetadata: executedActionMetadata,
		},
		CachedResult: false,
		Status: &grpcstatus.Status{
			Code:    int32(statusCode),
			Message: statusMessage,
		},
		Message: statusMessage,
	}

	// エラーが発生した場合はExecuteResponseにもエラー情報を含める
	if executionError != nil {
		executeResp.Status.Message = executionError.Error()
	}

	// ExecuteOperationMetadataを作成
	metadata := &remoteexecution.ExecuteOperationMetadata{
		Stage:                    remoteexecution.ExecutionStage_COMPLETED,
		ActionDigest:             req.ActionDigest,
		PartialExecutionMetadata: executedActionMetadata,
	}

	// Operationを作成
	operationName := fmt.Sprintf("operations/docker-nix-%d", time.Now().Unix())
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

	log.Printf("Execute completed: %s (exit code: %d)", operationName, exitCode)
	return nil
}

func (s *server) WaitExecution(req *remoteexecution.WaitExecutionRequest, stream remoteexecution.Execution_WaitExecutionServer) error {
	log.Printf("WaitExecution called with operation name: %s", req.Name)

	// WaitExecutionの実行時刻設定
	now := time.Now()
	queuedTime := now.Add(-10 * time.Second)       // 10秒前にキューイング
	workerStartTime := now.Add(-8 * time.Second)   // 8秒前にワーカー開始
	inputFetchStart := now.Add(-6 * time.Second)   // 6秒前に入力取得開始
	inputFetchEnd := now.Add(-4 * time.Second)     // 4秒前に入力取得完了
	executionStart := now.Add(-4 * time.Second)    // 4秒前に実行開始
	executionEnd := now.Add(-2 * time.Second)      // 2秒前に実行完了
	outputUploadStart := now.Add(-2 * time.Second) // 2秒前に出力アップロード開始
	workerEndTime := now                           // 現在時刻でワーカー完了

	// WaitExecution用のExecutedActionMetadataを作成
	waitExecutedActionMetadata := &remoteexecution.ExecutedActionMetadata{
		Worker:                         "hello-world-worker-wait",
		QueuedTimestamp:                timestamppb.New(queuedTime),
		WorkerStartTimestamp:           timestamppb.New(workerStartTime),
		WorkerCompletedTimestamp:       timestamppb.New(workerEndTime),
		InputFetchStartTimestamp:       timestamppb.New(inputFetchStart),
		InputFetchCompletedTimestamp:   timestamppb.New(inputFetchEnd),
		ExecutionStartTimestamp:        timestamppb.New(executionStart),
		ExecutionCompletedTimestamp:    timestamppb.New(executionEnd),
		OutputUploadStartTimestamp:     timestamppb.New(outputUploadStart),
		OutputUploadCompletedTimestamp: timestamppb.New(now),
	}

	// Hello World実装: すでに完了したOperationを返す
	executeResp := &remoteexecution.ExecuteResponse{
		Result: &remoteexecution.ActionResult{
			ExitCode:          0,
			StdoutRaw:         []byte("Hello World from WaitExecution!"),
			StderrRaw:         []byte(""),
			ExecutionMetadata: waitExecutedActionMetadata, // ExecutedActionMetadataを追加
		},
		CachedResult: false,
		Status: &grpcstatus.Status{
			Code: int32(codes.OK),
		},
		Message: "WaitExecution completed successfully",
	}

	// WaitExecutionのメタデータを作成（partial_execution_metadataも含む）
	waitMetadata := &remoteexecution.ExecuteOperationMetadata{
		Stage: remoteexecution.ExecutionStage_COMPLETED,
		ActionDigest: &remoteexecution.Digest{
			Hash:      "dummy-wait-execution-hash",
			SizeBytes: 1,
		},
		PartialExecutionMetadata: waitExecutedActionMetadata, // 実行メタデータも含める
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
	casPath := flag.String("cas-path", "cas_store", "Path to CAS storage directory")
	flag.Parse()

	// Initialize CAS store
	casStore, err := NewCASStore(*casPath)
	if err != nil {
		log.Fatalf("failed to initialize CAS store: %v", err)
	}

	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	s := grpc.NewServer()
	serverImpl := &server{
		casStore: casStore,
	}

	// 複数のサービスを登録
	remoteexecution.RegisterCapabilitiesServer(s, serverImpl)
	remoteexecution.RegisterContentAddressableStorageServer(s, serverImpl)
	remoteexecution.RegisterExecutionServer(s, serverImpl)

	// gRPCリフレクションを有効にする（grpc_cliなどで使用可能）
	reflection.Register(s)

	log.Printf("Remote execution gRPC server listening at %v", lis.Addr())
	log.Printf("Services: Capabilities, ContentAddressableStorage, Execution")
	log.Printf("CAS store: %s", *casPath)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("failed to serve: %v", err)
	}
}
