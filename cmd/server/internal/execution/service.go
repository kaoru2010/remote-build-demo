package execution

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"remote-build-demo/cmd/server/internal/casstore"
	"remote-build-demo/cmd/server/internal/executor"

	"google.golang.org/genproto/googleapis/longrunning"
	grpcstatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

// ExecutionService implements the remote execution Execution service
type ExecutionService struct {
	remoteexecution.UnimplementedExecutionServer
	casStore         *casstore.CASStore
	executorFactory  *executor.ExecutorFactory
	workdirManager   *WorkdirManager
	outputsCollector *OutputsCollector
}

// NewExecutionService creates a new ExecutionService instance with ExecutorFactory
func NewExecutionService(casStore *casstore.CASStore, executorFactory *executor.ExecutorFactory) *ExecutionService {
	return &ExecutionService{
		casStore:         casStore,
		executorFactory:  executorFactory,
		workdirManager:   NewWorkdirManager(casStore),
		outputsCollector: NewOutputsCollector(casStore),
	}
}

// classifyExecutionError classifies execution errors into appropriate gRPC status codes
func (s *ExecutionService) classifyExecutionError(ctx context.Context, err error) (codes.Code, string) {
	if err == nil {
		return codes.OK, "Execution completed successfully"
	}

	// Context関連エラーを最優先でチェック
	if ctx.Err() == context.Canceled {
		return codes.Canceled, "Execution was cancelled by client"
	}
	if ctx.Err() == context.DeadlineExceeded {
		return codes.DeadlineExceeded, "Execution timeout"
	}

	// エラーメッセージに基づく分類
	errStr := strings.ToLower(err.Error())

	// リソース関連エラー
	if strings.Contains(errStr, "no space left") ||
		strings.Contains(errStr, "disk full") ||
		strings.Contains(errStr, "insufficient space") {
		return codes.ResourceExhausted, fmt.Sprintf("Insufficient disk space: %v", err)
	}

	if strings.Contains(errStr, "cannot allocate memory") ||
		strings.Contains(errStr, "out of memory") ||
		strings.Contains(errStr, "memory limit exceeded") {
		return codes.ResourceExhausted, fmt.Sprintf("Insufficient memory: %v", err)
	}

	// Permission関連エラー
	if strings.Contains(errStr, "permission denied") ||
		strings.Contains(errStr, "access denied") ||
		strings.Contains(errStr, "operation not permitted") {
		return codes.PermissionDenied, fmt.Sprintf("Permission denied: %v", err)
	}

	// Not Found エラー
	if strings.Contains(errStr, "no such file") ||
		strings.Contains(errStr, "file not found") ||
		strings.Contains(errStr, "command not found") {
		return codes.NotFound, fmt.Sprintf("File or command not found: %v", err)
	}

	// Invalid Argument エラー
	if strings.Contains(errStr, "invalid argument") ||
		strings.Contains(errStr, "bad argument") ||
		strings.Contains(errStr, "illegal argument") {
		return codes.InvalidArgument, fmt.Sprintf("Invalid argument: %v", err)
	}

	// Temporary/Transient エラー (リトライ可能)
	if strings.Contains(errStr, "temporary failure") ||
		strings.Contains(errStr, "service unavailable") ||
		strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "network unreachable") {
		return codes.Unavailable, fmt.Sprintf("Temporary failure (retryable): %v", err)
	}

	// Docker関連の特定エラー
	if strings.Contains(errStr, "docker: command not found") {
		return codes.FailedPrecondition, "Docker is not available on this system"
	}

	if strings.Contains(errStr, "docker daemon") ||
		strings.Contains(errStr, "cannot connect to docker") {
		return codes.Unavailable, "Docker daemon is not running or accessible"
	}

	// デフォルトはInternal Server Error
	return codes.Internal, fmt.Sprintf("Execution failed: %v", err)
}

// Execute implements the Execute RPC method
func (s *ExecutionService) Execute(req *remoteexecution.ExecuteRequest, stream remoteexecution.Execution_ExecuteServer) error {
	// gRPCストリームからcontextを取得
	ctx := stream.Context()

	log.Printf("🚀 Execute called")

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

	// Platform情報を取得してExecutorを決定
	var platform *remoteexecution.Platform
	var currentExecutor executor.Executor
	var err error

	// CAS から Action と Command を取得
	var command []string
	var envVars map[string]string = make(map[string]string)
	var action *remoteexecution.Action
	var workDir string

	if req.ActionDigest != nil && req.ActionDigest.Hash != "" {
		// CAS から Action を取得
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
				return status.Errorf(codes.NotFound, "command not found: %v", err)
			}

			command = cmd.Arguments
			platform = cmd.Platform // Platform情報を取得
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
			workdirResult, err := s.workdirManager.PrepareWorkingDirectory(action)
			if err != nil {
				return status.Errorf(codes.Internal, "failed to prepare working directory: %v", err)
			}
			workDir = workdirResult.Path
			defer workdirResult.Cleanup()
			log.Printf("📂 Working directory prepared: %s", workDir)
		}
	} else {
		// デフォルトコマンド - Executorは後で決定
		command = []string{"echo", "Hello World from executor!"}
		log.Printf("🔧 Using default command: %v", command)
	}

	// Platform情報に基づいてExecutorを作成
	s.executorFactory.PrintPlatformProperties(platform)
	currentExecutor, err = s.executorFactory.CreateExecutor(platform)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to create executor: %v", err)
	}
	log.Printf("🎯 Using executor: %s", currentExecutor.Name())

	// デフォルトコマンドの場合はexecutor名を含める
	if len(command) == 2 && command[0] == "echo" && command[1] == "Hello World from executor!" {
		command[1] = fmt.Sprintf("Hello World from %s executor!", currentExecutor.Name())
	}

	// 実行時刻の設定
	now := time.Now()
	queuedTime := now
	workerStartTime := now
	inputFetchStart := now
	inputFetchEnd := now
	executionStart := now

	// Executorでコマンド実行 - 修正: gRPCのcontextを使用
	execCtx := &executor.ExecutionContext{
		Command:     command,
		Environment: envVars,
		WorkingDir:  workDir,
		Timeout:     30 * time.Second, // デフォルトタイムアウト
	}

	result, err := currentExecutor.Execute(ctx, execCtx)

	executionEnd := time.Now()
	outputUploadStart := executionEnd

	var executionError error
	var statusCode codes.Code = codes.OK
	var statusMessage string = "Execution completed successfully"

	if err != nil {
		log.Printf("❌ Execution failed: %v", err)

		// 新しいエラー分類関数を使用
		statusCode, statusMessage = s.classifyExecutionError(ctx, err)
		executionError = err
	}

	// Output収集処理
	var outputFiles []*remoteexecution.OutputFile
	var outputDirectories []*remoteexecution.OutputDirectory

	if workDir != "" && action != nil {
		// Commandから期待されるOutput pathsを取得
		cmd, err := s.casStore.GetCommand(action.CommandDigest)
		if err == nil {
			outputsResult, err := s.outputsCollector.CollectOutputs(workDir, cmd)
			if err == nil {
				outputFiles = outputsResult.OutputFiles
				outputDirectories = outputsResult.OutputDirectories
			}
		}
	}

	workerEndTime := time.Now()

	// ExecutedActionMetadataを作成
	executedActionMetadata := &remoteexecution.ExecutedActionMetadata{
		Worker:                         fmt.Sprintf("%s-worker-1", currentExecutor.Name()),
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
	// resultがnilの場合のデフォルト値を設定
	var exitCode int32 = 1
	var stdout []byte
	var stderr []byte
	
	if result != nil {
		exitCode = int32(result.ExitCode)
		stdout = result.Stdout
		stderr = result.Stderr
	} else {
		// resultがnilの場合は実行エラーとして扱う
		log.Printf("⚠️ ExecutionResult is nil, using default error values")
		if executionError != nil {
			stderr = []byte(executionError.Error())
		} else {
			stderr = []byte("Execution failed: unknown error")
		}
	}

	executeResp := &remoteexecution.ExecuteResponse{
		Result: &remoteexecution.ActionResult{
			ExitCode:          exitCode,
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
	operationName := fmt.Sprintf("operations/%s-%d", currentExecutor.Name(), time.Now().Unix())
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

	log.Printf("Execute completed: %s (exit code: %d)", operationName, result.ExitCode)
	return nil
}

// WaitExecution implements the WaitExecution RPC method
func (s *ExecutionService) WaitExecution(req *remoteexecution.WaitExecutionRequest, stream remoteexecution.Execution_WaitExecutionServer) error {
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

	// デフォルトexecutorでwait処理（実際にはどのexecutorかは分からないため）
	defaultExecutor, err := s.executorFactory.CreateExecutor(nil)
	if err != nil {
		log.Printf("⚠️ Failed to create default executor for WaitExecution: %v", err)
		defaultExecutor = nil
	}

	executorName := "unknown"
	if defaultExecutor != nil {
		executorName = defaultExecutor.Name()
	}

	// WaitExecution用のExecutedActionMetadataを作成
	waitExecutedActionMetadata := &remoteexecution.ExecutedActionMetadata{
		Worker:                         fmt.Sprintf("%s-worker-wait", executorName),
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
			StdoutRaw:         []byte(fmt.Sprintf("Hello World from %s WaitExecution!", executorName)),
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
