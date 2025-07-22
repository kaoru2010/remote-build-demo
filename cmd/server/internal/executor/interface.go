package executor

import (
	"context"
	"time"
)

// ExecutionResult represents the result of a command execution
type ExecutionResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	Duration time.Duration
}

// ExecutionContext contains all necessary information for command execution
type ExecutionContext struct {
	Command     []string
	Environment map[string]string
	WorkingDir  string
	Timeout     time.Duration
}

// Executor defines the interface for command execution
type Executor interface {
	// Execute runs a command with the given context and returns the result
	Execute(ctx context.Context, execCtx *ExecutionContext) (*ExecutionResult, error)

	// Name returns the name of this executor implementation
	Name() string

	// SupportsEnvironment checks if this executor supports the given environment setup
	SupportsEnvironment() bool
}
