package execution

import (
	"log"
	"os"
	"path/filepath"

	"remote-build-demo/cmd/server/internal/casstore"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

// OutputsCollector handles collection of execution outputs
type OutputsCollector struct {
	casStore *casstore.CASStore
}

// NewOutputsCollector creates a new OutputsCollector instance
func NewOutputsCollector(casStore *casstore.CASStore) *OutputsCollector {
	return &OutputsCollector{
		casStore: casStore,
	}
}

// OutputsResult contains the collected outputs
type OutputsResult struct {
	OutputFiles       []*remoteexecution.OutputFile
	OutputDirectories []*remoteexecution.OutputDirectory
}

// CollectOutputs collects outputs from the working directory based on command specifications
func (o *OutputsCollector) CollectOutputs(workDir string, cmd *remoteexecution.Command) (*OutputsResult, error) {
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

	// Legacy OutputFiles/OutputDirectories + 新しいOutputPaths両方に対応
	outputFiles, outputDirectories, err := o.casStore.CollectOutputsWithPaths(
		workDir,
		cmd.OutputFiles,
		cmd.OutputDirectories,
		cmd.OutputPaths, // OutputPathsも追加
	)
	if err != nil {
		log.Printf("⚠️  Failed to collect outputs: %v", err)
		// Output収集の失敗は実行失敗とはしない
		return &OutputsResult{}, nil
	}

	log.Printf("✅ Collected %d output files and %d output directories",
		len(outputFiles), len(outputDirectories))

	return &OutputsResult{
		OutputFiles:       outputFiles,
		OutputDirectories: outputDirectories,
	}, nil
}
