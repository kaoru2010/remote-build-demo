package executor

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDirectExecutor_ContextCancelledBeforeExecution(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	// Context を事前にキャンセル
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	execCtx := &ExecutionContext{
		Command:    []string{"echo", "test"},
		WorkingDir: "",
		Timeout:    30 * time.Second,
	}

	result, err := executor.Execute(ctx, execCtx)

	// エラーは context.Canceled であることを確認
	assert.Equal(t, context.Canceled, err)
	
	// 結果は nil ではなく、適切なデフォルト値を持っている
	assert.NotNil(t, result)
	assert.Equal(t, 1, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "Context error before execution")
	assert.Equal(t, time.Duration(0), result.Duration)
}

func TestDirectExecutor_ContextTimeout(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	// 非常に短いタイムアウトでコンテキストを作成
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Millisecond)
	defer cancel()

	// タイムアウトを確実に発生させるため少し待つ
	time.Sleep(5 * time.Millisecond)

	execCtx := &ExecutionContext{
		Command:    []string{"echo", "test"},
		WorkingDir: "",
		Timeout:    30 * time.Second,
	}

	result, err := executor.Execute(ctx, execCtx)

	// エラーは context.DeadlineExceeded またはその他のcontext error
	assert.True(t, err == context.DeadlineExceeded || err == context.Canceled)
	
	// 結果は nil ではなく、適切なデフォルト値を持っている
	assert.NotNil(t, result)
	assert.Equal(t, 1, result.ExitCode)
	assert.NotEmpty(t, result.Stderr)
}

func TestDirectExecutor_SuccessfulExecution(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	ctx := context.Background()
	execCtx := &ExecutionContext{
		Command:     []string{"echo", "hello world"},
		Environment: map[string]string{"TEST_VAR": "test_value"},
		WorkingDir:  "",
		Timeout:     30 * time.Second,
	}

	result, err := executor.Execute(ctx, execCtx)

	// 成功時は エラーなし
	assert.NoError(t, err)
	
	// 結果は適切に設定されている
	assert.NotNil(t, result)
	assert.Equal(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stdout), "hello world")
	assert.Empty(t, result.Stderr)
	assert.Greater(t, result.Duration, time.Duration(0))
}

func TestDirectExecutor_CommandFailure(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	ctx := context.Background()
	execCtx := &ExecutionContext{
		Command:    []string{"false"}, // 常に失敗するコマンド
		WorkingDir: "",
		Timeout:    30 * time.Second,
	}

	result, err := executor.Execute(ctx, execCtx)

	// コマンド失敗時はエラーなし（exit codeで表現）
	assert.NoError(t, err)
	
	// 結果は失敗を示している
	assert.NotNil(t, result)
	assert.Equal(t, 1, result.ExitCode)
	assert.Greater(t, result.Duration, time.Duration(0))
}

func TestDirectExecutor_InvalidCommand(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	ctx := context.Background()
	execCtx := &ExecutionContext{
		Command:    []string{}, // 空のコマンド
		WorkingDir: "",
		Timeout:    30 * time.Second,
	}

	result, err := executor.Execute(ctx, execCtx)

	// 無効なコマンドはエラーになる
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "command is empty")
	
	// result は返されない（エラーのため）
	_ = result
}

func TestDirectExecutor_ExecutionWithTimeout(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	ctx := context.Background()
	execCtx := &ExecutionContext{
		Command:    []string{"sleep", "0.1"}, // 短時間のsleep
		WorkingDir: "",
		Timeout:    1 * time.Second, // 十分なタイムアウト
	}

	result, err := executor.Execute(ctx, execCtx)

	// タイムアウト内で完了
	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 0, result.ExitCode)
}

func TestDirectExecutor_Name(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	assert.Equal(t, "direct", executor.Name())
}

func TestDirectExecutor_SupportsEnvironment(t *testing.T) {
	executor, err := NewDirectExecutor()
	require.NoError(t, err)

	assert.True(t, executor.SupportsEnvironment())
} 