package executor

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"remote-build-demo/cmd/server/internal/utils"
)

// DirectExecutor implements Executor interface using direct command execution in sandbox
type DirectExecutor struct {
	projectRoot    string
	sandboxRoot    string
	allowedEnvVars map[string]bool
}

// NewDirectExecutor creates a new DirectExecutor instance
func NewDirectExecutor() (*DirectExecutor, error) {
	// プロジェクトルートを取得（go.modファイルを基準に検索）
	projectRoot, err := utils.FindProjectRoot()
	if err != nil {
		return nil, fmt.Errorf("failed to find project root: %v", err)
	}

	// sandbox ディレクトリの絶対パス
	sandboxRoot := filepath.Join(projectRoot, "sandbox")

	// sandboxディレクトリが存在しない場合は作成
	if err := os.MkdirAll(sandboxRoot, 0755); err != nil {
		return nil, fmt.Errorf("failed to create sandbox directory: %v", err)
	}

	// デフォルトの許可された環境変数
	allowedEnvVars := map[string]bool{
		"PATH":       true,
		"HOME":       true,
		"USER":       true,
		"LANG":       true,
		"LC_ALL":     true,
		"TMPDIR":     true,
		"SHELL":      true,
		"TERM":       true,
		"PWD":        true,
		"GOPATH":     true,
		"GOROOT":     true,
		"GOCACHE":    true,
		"GOMODCACHE": true,
	}

	return &DirectExecutor{
		projectRoot:    projectRoot,
		sandboxRoot:    sandboxRoot,
		allowedEnvVars: allowedEnvVars,
	}, nil
}

// Name returns the name of this executor implementation
func (e *DirectExecutor) Name() string {
	return "direct"
}

// SupportsEnvironment checks if this executor supports the given environment setup
func (e *DirectExecutor) SupportsEnvironment() bool {
	// 直接実行は常にサポート（ホストOS上で実行）
	return true
}

// Execute runs a command with the given context and returns the result
func (e *DirectExecutor) Execute(ctx context.Context, execCtx *ExecutionContext) (*ExecutionResult, error) {
	log.Printf("🚀 [%s] Executing: %v", e.Name(), execCtx.Command)
	if len(execCtx.Environment) > 0 {
		log.Printf("🌍 [%s] With environment: %v", e.Name(), execCtx.Environment)
	}
	if execCtx.WorkingDir != "" {
		log.Printf("📂 [%s] Working directory: %s", e.Name(), execCtx.WorkingDir)
	}

	startTime := time.Now()

	// Context の早期チェック
	if ctx.Err() != nil {
		// 早期チェックでもresultを初期化して返す
		result := &ExecutionResult{
			Duration: 0,
			ExitCode: 1,
			Stderr:   []byte("Context error before execution"),
		}
		return result, ctx.Err()
	}

	// ワークスペースディレクトリを準備
	workspaceDir, cleanup, err := e.prepareWorkspace(execCtx.WorkingDir)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare workspace: %v", err)
	}
	defer cleanup()

	// Context の再チェック（ワークスペース準備後）
	if ctx.Err() != nil {
		// ワークスペース準備後でもresultを初期化して返す
		result := &ExecutionResult{
			Duration: time.Since(startTime),
			ExitCode: 1,
			Stderr:   []byte("Context error after workspace preparation"),
		}
		return result, ctx.Err()
	}

	// サンドボックス化された環境変数を構築
	sandboxEnv := e.buildSandboxEnvironment(execCtx.Environment, workspaceDir)

	// コマンドを構築
	if len(execCtx.Command) == 0 {
		return nil, fmt.Errorf("command is empty")
	}

	cmd := exec.CommandContext(ctx, execCtx.Command[0], execCtx.Command[1:]...)
	cmd.Dir = workspaceDir
	cmd.Env = sandboxEnv

	// タイムアウト処理
	if execCtx.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, execCtx.Timeout)
		defer cancel()
		// コマンドのcontextも更新
		cmd = exec.CommandContext(ctx, execCtx.Command[0], execCtx.Command[1:]...)
		cmd.Dir = workspaceDir
		cmd.Env = sandboxEnv
	}

	// 実行
	output, err := cmd.CombinedOutput()
	duration := time.Since(startTime)

	log.Printf("⏱️ [%s] Execution completed in %v", e.Name(), duration)

	result := &ExecutionResult{
		Duration: duration,
	}

	// Context エラーの詳細チェック
	if err != nil {
		// Context関連エラーを最初にチェック
		if ctx.Err() == context.Canceled {
			log.Printf("🚫 [%s] Execution was cancelled", e.Name())
			result.ExitCode = 1
			result.Stderr = []byte("Execution cancelled")
			return result, context.Canceled
		}
		if ctx.Err() == context.DeadlineExceeded {
			log.Printf("⏰ [%s] Execution timed out", e.Name())
			result.ExitCode = 1
			result.Stderr = []byte("Execution timed out")
			return result, context.DeadlineExceeded
		}
	}

	// 結果をワーキングディレクトリにコピーバック
	if execCtx.WorkingDir != "" {
		if copyErr := utils.CopyDirectory(workspaceDir, execCtx.WorkingDir); copyErr != nil {
			log.Printf("⚠️ [%s] Failed to copy back results: %v", e.Name(), copyErr)
		} else {
			log.Printf("📂 [%s] Copied back results to working directory", e.Name())
		}
	}

	if err != nil {
		log.Printf("❌ [%s] Command failed: %v", e.Name(), err)

		if exitError, ok := err.(*exec.ExitError); ok {
			result.Stderr = output
			result.ExitCode = exitError.ExitCode()
			return result, nil
		}
		result.Stderr = output
		result.ExitCode = 1
		return result, nil
	}

	log.Printf("✅ [%s] Command succeeded", e.Name())
	result.Stdout = output
	result.ExitCode = 0
	return result, nil
}

// prepareWorkspace creates a sandboxed workspace directory and copies the working directory content
func (e *DirectExecutor) prepareWorkspace(workDir string) (string, func(), error) {
	// ユニークなワークスペースディレクトリを作成
	workspaceDir := filepath.Join(e.sandboxRoot, fmt.Sprintf("workspace-%d", time.Now().UnixNano()))

	if err := os.MkdirAll(workspaceDir, 0755); err != nil {
		return "", nil, fmt.Errorf("failed to create workspace directory: %v", err)
	}

	// ワーキングディレクトリの内容をworkspaceにコピー
	if workDir != "" {
		if err := utils.CopyDirectory(workDir, workspaceDir); err != nil {
			os.RemoveAll(workspaceDir) // エラー時はクリーンアップ
			return "", nil, fmt.Errorf("failed to copy working directory: %v", err)
		}
	}

	log.Printf("📂 [%s] Created workspace: %s", e.Name(), workspaceDir)

	// クリーンアップ関数を返す
	cleanup := func() {
		if err := os.RemoveAll(workspaceDir); err != nil {
			log.Printf("⚠️ [%s] Failed to cleanup workspace: %v", e.Name(), err)
		} else {
			log.Printf("🧹 [%s] Cleaned up workspace: %s", e.Name(), workspaceDir)
		}
	}

	return workspaceDir, cleanup, nil
}

// buildSandboxEnvironment creates a sandboxed environment with only allowed variables
func (e *DirectExecutor) buildSandboxEnvironment(execEnv map[string]string, workspaceDir string) []string {
	sandboxEnv := make([]string, 0)

	// システム環境変数から許可されたもののみを追加
	for _, envVar := range os.Environ() {
		parts := strings.SplitN(envVar, "=", 2)
		if len(parts) == 2 {
			key := parts[0]
			if e.allowedEnvVars[key] {
				sandboxEnv = append(sandboxEnv, envVar)
			}
		}
	}

	// 実行固有の環境変数を追加（上書き）
	for key, value := range execEnv {
		sandboxEnv = append(sandboxEnv, fmt.Sprintf("%s=%s", key, value))
	}

	// ワークスペース固有の環境変数を設定
	sandboxEnv = append(sandboxEnv, fmt.Sprintf("PWD=%s", workspaceDir))

	log.Printf("🌍 [%s] Sandbox environment variables: %d total", e.Name(), len(sandboxEnv))
	return sandboxEnv
}

// SetAllowedEnvVars updates the list of allowed environment variables
func (e *DirectExecutor) SetAllowedEnvVars(allowedVars map[string]bool) {
	e.allowedEnvVars = allowedVars
}

// AddAllowedEnvVar adds a single environment variable to the allowed list
func (e *DirectExecutor) AddAllowedEnvVar(varName string) {
	e.allowedEnvVars[varName] = true
}
