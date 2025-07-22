package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"remote-build-demo/cmd/server/internal/actioncache"
	"remote-build-demo/cmd/server/internal/casstore"
	"remote-build-demo/cmd/server/internal/utils"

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

// prepareWorkingDirectory creates a working directory and expands input files
func (s *server) prepareWorkingDirectory(action *remoteexecution.Action) (string, error) {
	// Create unique working directory
	workDir, err := os.MkdirTemp("", "remote-exec-work-")
	if err != nil {
		return "", fmt.Errorf("failed to create working directory: %v", err)
	}

	log.Printf("📂 Created working directory: %s", workDir)

	// Expand input root directory if specified
	if action.InputRootDigest != nil && action.InputRootDigest.Hash != "" {
		log.Printf("📦 Expanding input root digest: %s", action.InputRootDigest.Hash[:8])

		if err := s.casStore.ExpandDirectory(action.InputRootDigest, workDir); err != nil {
			// Clean up on failure
			os.RemoveAll(workDir)
			return "", fmt.Errorf("failed to expand input root: %v", err)
		}

		log.Printf("✅ Input files expanded to working directory")
	} else {
		log.Printf("⚠️  No input root digest specified, using empty working directory")
	}

	return workDir, nil
}

// Server implements the remote execution services
type server struct {
	remoteexecution.UnimplementedCapabilitiesServer
	remoteexecution.UnimplementedContentAddressableStorageServer
	remoteexecution.UnimplementedExecutionServer
	casStore *casstore.CASStore
}

func (s *server) GetCapabilities(ctx context.Context, req *remoteexecution.GetCapabilitiesRequest) (*remoteexecution.ServerCapabilities, error) {
	log.Printf("GetCapabilities called with instance_name: %s", req.InstanceName)

	// Hello Worldのなレスポンスを返す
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

// executeInDockerNix executes a command in Docker + Nix environment with working directory
func executeInDockerNix(command []string, envVars map[string]string, workDir string) (stdout []byte, stderr []byte, exitCode int, err error) {
	log.Printf("🐳 Executing in Docker + Nix: %v", command)
	if len(envVars) > 0 {
		log.Printf("🌍 With environment: %v", envVars)
	}
	if workDir != "" {
		log.Printf("📂 Working directory: %s", workDir)
	}

	// プロジェクトルートを取得（go.modファイルを基準に検索）
	projectRoot, err := utils.FindProjectRoot()
	if err != nil {
		return nil, nil, 1, fmt.Errorf("failed to find project root: %v", err)
	}

	// nix_root ディレクトリの絶対パス
	nixRootPath := filepath.Join(projectRoot, "nix_root")
	log.Printf("📁 Using nix_root path: %s", nixRootPath)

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

	// 環境変数をエクスポートするスクリプトを構築
	var scriptParts []string
	for name, value := range envVars {
		scriptParts = append(scriptParts, fmt.Sprintf("export %s=%q", name, value))
	}

	// コマンドを追加
	commandStr := strings.Join(command, " ")
	scriptParts = append(scriptParts, commandStr)

	fullScript := strings.Join(scriptParts, "; ")
	log.Printf("📜 Full script: %s", fullScript)

	// ワーキングディレクトリをnix_root内にコピー
	var workspaceDir string
	if workDir != "" {
		workspaceDir = filepath.Join(nixRootPath, "workspace")

		// 既存のworkspaceディレクトリをクリーンアップ
		if err := os.RemoveAll(workspaceDir); err != nil {
			log.Printf("⚠️  Failed to clean workspace: %v", err)
		}

		// ワーキングディレクトリの内容をworkspaceにコピー
		if err := utils.CopyDirectory(workDir, workspaceDir); err != nil {
			return nil, nil, 1, fmt.Errorf("failed to copy working directory: %v", err)
		}
		log.Printf("📂 Copied working directory to: %s", workspaceDir)

		// コマンドをworkspaceディレクトリで実行するように変更
		fullScript = fmt.Sprintf("cd workspace && %s", fullScript)
	}

	// Docker Compose コマンドを構築
	dockerArgs := []string{"compose", "run", "--rm", "nix-shell", "nix", "develop", "--command", "bash", "-c", fullScript}
	dockerCmd := exec.Command("docker", dockerArgs...)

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
		// 失敗した場合でも結果をコピーバック
		if workDir != "" && workspaceDir != "" {
			if copyErr := utils.CopyDirectory(workspaceDir, workDir); copyErr != nil {
				log.Printf("⚠️  Failed to copy back results: %v", copyErr)
			} else {
				log.Printf("📂 Copied back results to working directory")
			}
		}

		if exitError, ok := err.(*exec.ExitError); ok {
			return nil, output, exitError.ExitCode(), nil
		}
		return nil, output, 1, nil
	}

	log.Printf("✅ Command succeeded")

	// 成功した場合は結果をワーキングディレクトリにコピーバック
	if workDir != "" && workspaceDir != "" {
		if err := utils.CopyDirectory(workspaceDir, workDir); err != nil {
			log.Printf("⚠️  Failed to copy back results: %v", err)
		} else {
			log.Printf("📂 Copied back results to working directory")
		}
	}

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

	// CAS から Action と Command を取得
	var command []string
	var envVars map[string]string = make(map[string]string)
	var action *remoteexecution.Action
	var workDir string

	if req.ActionDigest != nil && req.ActionDigest.Hash != "" {
		// CAS から Action を取得
		var err error
		action, err = s.casStore.GetAction(req.ActionDigest)
		if err != nil {
			log.Printf("❌ Failed to get action: %v", err)
			// フォールバック: ハッシュをコマンドとして解釈（下位互換性）
			command = strings.Fields(req.ActionDigest.Hash)
			log.Printf("🔧 Fallback: interpreting hash as command: %v", command)
		} else {
			// CAS から Command を取得
			cmd, err := s.casStore.GetCommand(action.CommandDigest)
			if err != nil {
				return status.Errorf(codes.Internal, "failed to get command: %v", err)
			}

			command = cmd.Arguments
			log.Printf("✅ Retrieved command from CAS: %v", command)

			// 環境変数を設定
			for _, envVar := range cmd.EnvironmentVariables {
				envVars[envVar.Name] = envVar.Value
			}
			if len(envVars) > 0 {
				log.Printf("🌍 Environment variables: %v", envVars)
			}

			// Debug: CommandのOutput設定を詳しくログ出力
			log.Printf("📋 Command OutputFiles: %v", cmd.OutputFiles)
			log.Printf("📋 Command OutputDirectories: %v", cmd.OutputDirectories)
			log.Printf("📋 Command OutputPaths: %v", cmd.OutputPaths)

			// ワーキングディレクトリを準備してInput Root Digestを展開
			workDir, err = s.prepareWorkingDirectory(action)
			if err != nil {
				return status.Errorf(codes.Internal, "failed to prepare working directory: %v", err)
			}
			log.Printf("📂 Working directory prepared: %s", workDir)
		}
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
	stdout, stderr, exitCode, err := executeInDockerNix(command, envVars, workDir)

	executionEnd := time.Now()
	outputUploadStart := executionEnd

	var executionError error
	var statusCode codes.Code = codes.OK
	var statusMessage string = "Execution completed successfully"

	if err != nil {
		log.Printf("❌ Execution failed: %v", err)
		statusCode = codes.Internal
		statusMessage = fmt.Sprintf("Execution failed: %v", err)
		executionError = err
	}

	// Output収集処理
	var outputFiles []*remoteexecution.OutputFile
	var outputDirectories []*remoteexecution.OutputDirectory

	if workDir != "" && action != nil {
		log.Printf("📦 Collecting outputs from working directory...")

		// Debug: ワーキングディレクトリの内容を詳しく確認
		log.Printf("🔍 Debug: Listing all files in working directory...")
		if err := filepath.Walk(workDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			relPath, _ := filepath.Rel(workDir, path)
			if relPath != "." {
				log.Printf("🔍   Found: %s (size: %d, mode: %v)", relPath, info.Size(), info.Mode())
			}
			return nil
		}); err != nil {
			log.Printf("🔍 Debug: Failed to walk directory: %v", err)
		}

		// Commandから期待されるOutput pathsを取得
		cmd, err := s.casStore.GetCommand(action.CommandDigest)
		if err == nil {
			// Legacy OutputFiles/OutputDirectories + 新しいOutputPaths両方に対応
			outputFiles, outputDirectories, err = s.casStore.CollectOutputsWithPaths(
				workDir,
				cmd.OutputFiles,
				cmd.OutputDirectories,
				cmd.OutputPaths, // OutputPathsも追加
			)
			if err != nil {
				log.Printf("⚠️  Failed to collect outputs: %v", err)
				// Output収集の失敗は実行失敗とはしない
			}
		}

		// ワーキングディレクトリをクリーンアップ
		defer func() {
			if cleanupErr := os.RemoveAll(workDir); cleanupErr != nil {
				log.Printf("⚠️  Failed to cleanup working directory: %v", cleanupErr)
			} else {
				log.Printf("🧹 Cleaned up working directory: %s", workDir)
			}
		}()
	}

	workerEndTime := time.Now()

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
			OutputFiles:       outputFiles,
			OutputDirectories: outputDirectories,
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
	casStore, err := casstore.NewCASStore(*casPath)
	if err != nil {
		log.Fatalf("failed to initialize CAS store: %v", err)
	}

	// Initialize ActionCache service
	actionCachePath := filepath.Join(*casPath, "..", "action_cache")
	actionCacheService, err := actioncache.NewActionCacheService(casStore, actionCachePath)
	if err != nil {
		log.Fatalf("failed to initialize ActionCache service: %v", err)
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
	remoteexecution.RegisterActionCacheServer(s, actionCacheService)

	// gRPCリフレクションを有効にする（grpc_cliなどで使用可能）
	reflection.Register(s)

	log.Printf("Remote execution gRPC server listening at %v", lis.Addr())
	log.Printf("Services: Capabilities, ContentAddressableStorage, Execution, ActionCache")
	log.Printf("CAS store: %s", *casPath)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("failed to serve: %v", err)
	}
}
