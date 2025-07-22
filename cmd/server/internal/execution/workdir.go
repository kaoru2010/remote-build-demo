package execution

import (
	"fmt"
	"log"
	"os"

	"remote-build-demo/cmd/server/internal/casstore"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

// WorkdirManager handles working directory preparation and cleanup
type WorkdirManager struct {
	casStore *casstore.CASStore
}

// NewWorkdirManager creates a new WorkdirManager instance
func NewWorkdirManager(casStore *casstore.CASStore) *WorkdirManager {
	return &WorkdirManager{
		casStore: casStore,
	}
}

// WorkdirResult contains the result of working directory preparation
type WorkdirResult struct {
	Path    string
	Cleanup func() error
}

// PrepareWorkingDirectory creates a working directory and expands input files
func (w *WorkdirManager) PrepareWorkingDirectory(action *remoteexecution.Action) (*WorkdirResult, error) {
	// Create unique working directory
	workDir, err := os.MkdirTemp("", "remote-exec-work-")
	if err != nil {
		return nil, fmt.Errorf("failed to create working directory: %v", err)
	}

	log.Printf("📂 Created working directory: %s", workDir)

	// Create cleanup function
	cleanup := func() error {
		if cleanupErr := os.RemoveAll(workDir); cleanupErr != nil {
			log.Printf("⚠️  Failed to cleanup working directory: %v", cleanupErr)
			return cleanupErr
		}
		log.Printf("🧹 Cleaned up working directory: %s", workDir)
		return nil
	}

	// Expand input root directory if specified
	if action.InputRootDigest != nil && action.InputRootDigest.Hash != "" {
		log.Printf("📦 Expanding input root digest: %s", action.InputRootDigest.Hash[:8])

		if err := w.casStore.ExpandDirectory(action.InputRootDigest, workDir); err != nil {
			// Clean up on failure
			cleanup()
			return nil, fmt.Errorf("failed to expand input root: %v", err)
		}

		log.Printf("✅ Input files expanded to working directory")
	} else {
		log.Printf("⚠️  No input root digest specified, using empty working directory")
	}

	return &WorkdirResult{
		Path:    workDir,
		Cleanup: cleanup,
	}, nil
}
