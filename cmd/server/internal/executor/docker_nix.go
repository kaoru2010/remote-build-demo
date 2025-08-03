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

// DockerNixExecutor implements Executor interface using Docker + Nix environment
type DockerNixExecutor struct {
	projectRoot string
	nixRootPath string
}

// NewDockerNixExecutor creates a new DockerNixExecutor instance
func NewDockerNixExecutor() (*DockerNixExecutor, error) {
	// プロジェクトルートを取得（go.modファイルを基準に検索）
	projectRoot, err := utils.FindProjectRoot()
	if err != nil {
		return nil, fmt.Errorf("failed to find project root: %v", err)
	}

	// nix_root ディレクトリの絶対パス
	nixRootPath := filepath.Join(projectRoot, "nix_root")
	if _, err := os.Stat(nixRootPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("nix_root directory not found: %s", nixRootPath)
	}

	return &DockerNixExecutor{
		projectRoot: projectRoot,
		nixRootPath: nixRootPath,
	}, nil
}

// Name returns the name of this executor implementation
func (e *DockerNixExecutor) Name() string {
	return "docker-nix"
}

// SupportsEnvironment checks if this executor supports the given environment setup
func (e *DockerNixExecutor) SupportsEnvironment() bool {
	// Docker availability check
	if err := exec.Command("docker", "version").Run(); err != nil {
		return false
	}

	// nix_root directory check
	if _, err := os.Stat(e.nixRootPath); os.IsNotExist(err) {
		return false
	}

	return true
}

// Execute runs a command with the given context and returns the result
func (e *DockerNixExecutor) Execute(ctx context.Context, execCtx *ExecutionContext) (*ExecutionResult, error) {
	log.Printf("🐳 [%s] Executing: %v", e.Name(), execCtx.Command)
	if len(execCtx.Environment) > 0 {
		log.Printf("🌍 [%s] With environment: %v", e.Name(), execCtx.Environment)
	}
	if execCtx.WorkingDir != "" {
		log.Printf("📂 [%s] Working directory: %s", e.Name(), execCtx.WorkingDir)
	}

	startTime := time.Now()

	// Context の早期チェック
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// Docker volume の存在確認と作成
	if err := e.ensureNixStoreVolume(); err != nil {
		return nil, fmt.Errorf("failed to ensure nix-store volume: %v", err)
	}

	// Context の再チェック（ボリューム作成後）
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// ワーキングディレクトリをnix_root内にコピー
	var workspaceDir string
	if execCtx.WorkingDir != "" {
		var err error
		workspaceDir, err = e.prepareWorkspace(execCtx.WorkingDir)
		if err != nil {
			return nil, fmt.Errorf("failed to prepare workspace: %v", err)
		}
		defer e.cleanupWorkspace(workspaceDir)
	}

	// Context の再チェック（ワークスペース準備後）
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// スクリプトを構築
	script := e.buildExecutionScript(execCtx, workspaceDir != "")

	// Docker Compose コマンドを実行 - Contextを考慮
	dockerCmd := e.buildDockerCommandWithContext(ctx, script, execCtx)
	dockerCmd.Dir = e.nixRootPath

	// タイムアウト処理の追加設定
	if execCtx.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, execCtx.Timeout)
		defer cancel()
		// コマンドのcontextも更新
		dockerCmd = e.buildDockerCommandWithContext(ctx, script, execCtx)
		dockerCmd.Dir = e.nixRootPath
	}

	// 実行 - Context対応のCombinedOutput()を使用
	output, err := dockerCmd.CombinedOutput()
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
			return result, context.Canceled
		}
		if ctx.Err() == context.DeadlineExceeded {
			log.Printf("⏰ [%s] Execution timed out", e.Name())
			return result, context.DeadlineExceeded
		}
	}

	// 結果をワーキングディレクトリにコピーバック
	if execCtx.WorkingDir != "" && workspaceDir != "" {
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

// ensureNixStoreVolume ensures that the nix-store Docker volume exists
func (e *DockerNixExecutor) ensureNixStoreVolume() error {
	checkVolumeCmd := exec.Command("docker", "volume", "inspect", "nix-store")
	if err := checkVolumeCmd.Run(); err != nil {
		log.Printf("📦 [%s] Creating nix-store volume...", e.Name())
		createVolumeCmd := exec.Command("docker", "volume", "create", "nix-store")
		if err := createVolumeCmd.Run(); err != nil {
			return fmt.Errorf("failed to create nix-store volume: %v", err)
		}
	}
	return nil
}

// prepareWorkspace copies the working directory to the nix_root workspace
func (e *DockerNixExecutor) prepareWorkspace(workDir string) (string, error) {
	workspaceDir := filepath.Join(e.nixRootPath, "workspace")

	// 既存のworkspaceディレクトリをクリーンアップ
	if err := os.RemoveAll(workspaceDir); err != nil {
		log.Printf("⚠️ [%s] Failed to clean workspace: %v", e.Name(), err)
	}

	// ワーキングディレクトリの内容をworkspaceにコピー
	if err := utils.CopyDirectory(workDir, workspaceDir); err != nil {
		return "", fmt.Errorf("failed to copy working directory: %v", err)
	}

	log.Printf("📂 [%s] Copied working directory to: %s", e.Name(), workspaceDir)
	return workspaceDir, nil
}

// cleanupWorkspace removes the workspace directory
func (e *DockerNixExecutor) cleanupWorkspace(workspaceDir string) {
	// Note: workspaceディレクトリは nix_root/workspace なので、
	// ここではクリーンアップしない（次回実行時にクリーンアップされる）
}

// buildExecutionScript constructs the shell script to execute
func (e *DockerNixExecutor) buildExecutionScript(execCtx *ExecutionContext, hasWorkspace bool) string {
	var scriptParts []string

	// 環境変数をエクスポート
	for name, value := range execCtx.Environment {
		scriptParts = append(scriptParts, fmt.Sprintf("export %s=%q", name, value))
	}

	// ワークスペースディレクトリに移動（必要な場合）
	if hasWorkspace {
		scriptParts = append(scriptParts, "cd workspace")
	}

	// コマンドを追加
	commandStr := strings.Join(execCtx.Command, " ")
	scriptParts = append(scriptParts, commandStr)

	fullScript := strings.Join(scriptParts, "; ")
	log.Printf("📜 [%s] Full script: %s", e.Name(), fullScript)

	return fullScript
}

// buildDockerCommand constructs the Docker Compose command
func (e *DockerNixExecutor) buildDockerCommand(script string) *exec.Cmd {
	dockerArgs := []string{
		"compose", "run", "--rm", "nix-shell",
		"nix", "develop", "--command", "bash", "-c", script,
	}
	return exec.Command("docker", dockerArgs...)
}

// buildDockerCommandWithContext constructs the Docker Compose command with context support
func (e *DockerNixExecutor) buildDockerCommandWithContext(ctx context.Context, script string, execCtx *ExecutionContext) *exec.Cmd {
	// NIX_DEVELOP 環境変数から nix develop のパラメータを取得
	nixDevelopTarget := execCtx.Environment["NIX_DEVELOP"]
	
	var dockerArgs []string
	if nixDevelopTarget != "" {
		// NIX_DEVELOP が指定されている場合は、そのパラメータを使用
		log.Printf("🔧 [%s] Using NIX_DEVELOP target: %s", e.Name(), nixDevelopTarget)
		dockerArgs = []string{
			"compose", "run", "--rm", "nix-shell",
			"nix", "develop", nixDevelopTarget, "--command", "bash", "-c", script,
		}
	} else {
		// デフォルトの nix develop を使用
		dockerArgs = []string{
			"compose", "run", "--rm", "nix-shell",
			"nix", "develop", "--command", "bash", "-c", script,
		}
	}
	return exec.CommandContext(ctx, "docker", dockerArgs...)
}
