package casstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	"google.golang.org/protobuf/proto"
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

// CreateCommand creates a Command protobuf message and stores it in CAS
func (c *CASStore) CreateCommand(arguments []string, envVars map[string]string) (*remoteexecution.Command, *remoteexecution.Digest, error) {
	command := &remoteexecution.Command{
		Arguments: arguments,
	}

	// Add environment variables
	for name, value := range envVars {
		command.EnvironmentVariables = append(command.EnvironmentVariables,
			&remoteexecution.Command_EnvironmentVariable{
				Name:  name,
				Value: value,
			})
	}

	// Serialize command
	data, err := proto.Marshal(command)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal command: %v", err)
	}

	// Store in CAS
	digest, err := c.StoreBlob(data)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to store command: %v", err)
	}

	log.Printf("📝 Created command: %v -> %s", arguments, digest.Hash[:8])
	return command, digest, nil
}

// GetCommand retrieves and parses a Command from CAS
func (c *CASStore) GetCommand(digest *remoteexecution.Digest) (*remoteexecution.Command, error) {
	data, err := c.ReadBlob(digest)
	if err != nil {
		return nil, fmt.Errorf("failed to read command blob: %v", err)
	}

	command := &remoteexecution.Command{}
	if err := proto.Unmarshal(data, command); err != nil {
		return nil, fmt.Errorf("failed to unmarshal command: %v", err)
	}

	log.Printf("📖 Retrieved command: %v (from %s)", command.Arguments, digest.Hash[:8])
	return command, nil
}

// CreateAction creates an Action protobuf message and stores it in CAS
func (c *CASStore) CreateAction(commandDigest *remoteexecution.Digest, inputRootDigest *remoteexecution.Digest) (*remoteexecution.Action, *remoteexecution.Digest, error) {
	action := &remoteexecution.Action{
		CommandDigest:   commandDigest,
		InputRootDigest: inputRootDigest,
	}

	// Serialize action
	data, err := proto.Marshal(action)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal action: %v", err)
	}

	// Store in CAS
	digest, err := c.StoreBlob(data)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to store action: %v", err)
	}

	log.Printf("📋 Created action: cmd=%s input=%s -> %s",
		commandDigest.Hash[:8], inputRootDigest.Hash[:8], digest.Hash[:8])
	return action, digest, nil
}

// GetAction retrieves and parses an Action from CAS
func (c *CASStore) GetAction(digest *remoteexecution.Digest) (*remoteexecution.Action, error) {
	data, err := c.ReadBlob(digest)
	if err != nil {
		return nil, fmt.Errorf("failed to read action blob: %v", err)
	}

	action := &remoteexecution.Action{}
	if err := proto.Unmarshal(data, action); err != nil {
		return nil, fmt.Errorf("failed to unmarshal action: %v", err)
	}

	log.Printf("📋 Retrieved action: cmd=%s input=%s (from %s)",
		action.CommandDigest.Hash[:8], action.InputRootDigest.Hash[:8], digest.Hash[:8])
	return action, nil
}

// GetDirectory retrieves and parses a Directory from CAS
func (c *CASStore) GetDirectory(digest *remoteexecution.Digest) (*remoteexecution.Directory, error) {
	data, err := c.ReadBlob(digest)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory blob: %v", err)
	}

	directory := &remoteexecution.Directory{}
	if err := proto.Unmarshal(data, directory); err != nil {
		return nil, fmt.Errorf("failed to unmarshal directory: %v", err)
	}

	log.Printf("📁 Retrieved directory: %d files, %d dirs, %d symlinks (from %s)",
		len(directory.Files), len(directory.Directories), len(directory.Symlinks), digest.Hash[:8])
	return directory, nil
}

// StoreDirectory creates a Directory protobuf message and stores it in CAS
func (c *CASStore) StoreDirectory(directory *remoteexecution.Directory) (*remoteexecution.Digest, error) {
	// Serialize directory
	data, err := proto.Marshal(directory)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal directory: %v", err)
	}

	// Store in CAS
	digest, err := c.StoreBlob(data)
	if err != nil {
		return nil, fmt.Errorf("failed to store directory: %v", err)
	}

	log.Printf("📁 Stored directory: %d files, %d dirs, %d symlinks -> %s",
		len(directory.Files), len(directory.Directories), len(directory.Symlinks), digest.Hash[:8])
	return digest, nil
}

// ExpandDirectory recursively expands a directory structure from CAS to filesystem
func (c *CASStore) ExpandDirectory(digest *remoteexecution.Digest, targetPath string) error {
	log.Printf("📂 Expanding directory %s to %s", digest.Hash[:8], targetPath)

	// Create target directory
	if err := os.MkdirAll(targetPath, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %v", targetPath, err)
	}

	// Get directory from CAS
	directory, err := c.GetDirectory(digest)
	if err != nil {
		return fmt.Errorf("failed to get directory: %v", err)
	}

	// Expand files
	for _, fileNode := range directory.Files {
		filePath := filepath.Join(targetPath, fileNode.Name)
		if err := c.expandFile(fileNode, filePath); err != nil {
			return fmt.Errorf("failed to expand file %s: %v", fileNode.Name, err)
		}
	}

	// Expand subdirectories
	for _, dirNode := range directory.Directories {
		subDirPath := filepath.Join(targetPath, dirNode.Name)
		if err := c.ExpandDirectory(dirNode.Digest, subDirPath); err != nil {
			return fmt.Errorf("failed to expand subdirectory %s: %v", dirNode.Name, err)
		}
	}

	// Expand symlinks
	for _, symlinkNode := range directory.Symlinks {
		symlinkPath := filepath.Join(targetPath, symlinkNode.Name)
		if err := c.expandSymlink(symlinkNode, symlinkPath); err != nil {
			return fmt.Errorf("failed to expand symlink %s: %v", symlinkNode.Name, err)
		}
	}

	log.Printf("✅ Expanded directory %s successfully", digest.Hash[:8])
	return nil
}

// expandFile expands a single file from CAS to filesystem
func (c *CASStore) expandFile(fileNode *remoteexecution.FileNode, targetPath string) error {
	log.Printf("📄 Expanding file %s (digest: %s, executable: %t)",
		fileNode.Name, fileNode.Digest.Hash[:8], fileNode.IsExecutable)

	// Read file data from CAS
	data, err := c.ReadBlob(fileNode.Digest)
	if err != nil {
		return fmt.Errorf("failed to read file blob: %v", err)
	}

	// Create parent directory if needed
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return fmt.Errorf("failed to create parent directory: %v", err)
	}

	// Write file
	mode := os.FileMode(0644)
	if fileNode.IsExecutable {
		mode = 0755
	}

	if err := os.WriteFile(targetPath, data, mode); err != nil {
		return fmt.Errorf("failed to write file: %v", err)
	}

	log.Printf("✅ Expanded file %s (%d bytes, mode: %o)", fileNode.Name, len(data), mode)
	return nil
}

// expandSymlink expands a single symlink to filesystem
func (c *CASStore) expandSymlink(symlinkNode *remoteexecution.SymlinkNode, targetPath string) error {
	log.Printf("🔗 Expanding symlink %s -> %s", symlinkNode.Name, symlinkNode.Target)

	// Create parent directory if needed
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return fmt.Errorf("failed to create parent directory: %v", err)
	}

	// Create symlink
	if err := os.Symlink(symlinkNode.Target, targetPath); err != nil {
		return fmt.Errorf("failed to create symlink: %v", err)
	}

	log.Printf("✅ Expanded symlink %s", symlinkNode.Name)
	return nil
}

// CollectOutputs collects output files and directories from filesystem and stores them in CAS
// (Legacy function for backward compatibility)
func (c *CASStore) CollectOutputs(workDir string, outputFiles []string, outputDirs []string) (
	[]*remoteexecution.OutputFile, []*remoteexecution.OutputDirectory, error) {

	// Delegate to the new function with empty OutputPaths
	return c.CollectOutputsWithPaths(workDir, outputFiles, outputDirs, []string{})
}

// collectOutputFile collects a single output file and stores it in CAS
func (c *CASStore) collectOutputFile(fullPath, relativePath string) (*remoteexecution.OutputFile, error) {
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read output file: %v", err)
	}

	// Store file content in CAS
	digest, err := c.StoreBlob(data)
	if err != nil {
		return nil, fmt.Errorf("failed to store output file: %v", err)
	}

	// Get file info
	info, err := os.Stat(fullPath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat output file: %v", err)
	}

	outputFile := &remoteexecution.OutputFile{
		Path:         relativePath,
		Digest:       digest,
		IsExecutable: info.Mode()&0111 != 0,
	}

	log.Printf("📄 Collected output file: %s (digest: %s, executable: %t)",
		relativePath, digest.Hash[:8], outputFile.IsExecutable)
	return outputFile, nil
}

// collectOutputDirectory collects a directory tree and stores it in CAS
func (c *CASStore) collectOutputDirectory(fullPath, relativePath string) (*remoteexecution.OutputDirectory, error) {
	// Build directory tree
	directory, err := c.buildDirectoryTree(fullPath)
	if err != nil {
		return nil, fmt.Errorf("failed to build directory tree: %v", err)
	}

	// Store directory in CAS
	treeDigest, err := c.StoreDirectory(directory)
	if err != nil {
		return nil, fmt.Errorf("failed to store directory tree: %v", err)
	}

	outputDir := &remoteexecution.OutputDirectory{
		Path:       relativePath,
		TreeDigest: treeDigest,
	}

	log.Printf("📁 Collected output directory: %s (tree digest: %s)",
		relativePath, treeDigest.Hash[:8])
	return outputDir, nil
}

// buildDirectoryTree recursively builds a Directory structure from filesystem
func (c *CASStore) buildDirectoryTree(dirPath string) (*remoteexecution.Directory, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %v", err)
	}

	directory := &remoteexecution.Directory{}

	for _, entry := range entries {
		entryPath := filepath.Join(dirPath, entry.Name())

		if entry.IsDir() {
			// Handle subdirectory
			subDir, err := c.buildDirectoryTree(entryPath)
			if err != nil {
				return nil, fmt.Errorf("failed to build subdirectory %s: %v", entry.Name(), err)
			}

			subDirDigest, err := c.StoreDirectory(subDir)
			if err != nil {
				return nil, fmt.Errorf("failed to store subdirectory %s: %v", entry.Name(), err)
			}

			directory.Directories = append(directory.Directories, &remoteexecution.DirectoryNode{
				Name:   entry.Name(),
				Digest: subDirDigest,
			})

		} else if entry.Type()&os.ModeSymlink != 0 {
			// Handle symlink
			target, err := os.Readlink(entryPath)
			if err != nil {
				return nil, fmt.Errorf("failed to read symlink %s: %v", entry.Name(), err)
			}

			directory.Symlinks = append(directory.Symlinks, &remoteexecution.SymlinkNode{
				Name:   entry.Name(),
				Target: target,
			})

		} else {
			// Handle regular file
			data, err := os.ReadFile(entryPath)
			if err != nil {
				return nil, fmt.Errorf("failed to read file %s: %v", entry.Name(), err)
			}

			digest, err := c.StoreBlob(data)
			if err != nil {
				return nil, fmt.Errorf("failed to store file %s: %v", entry.Name(), err)
			}

			info, err := entry.Info()
			if err != nil {
				return nil, fmt.Errorf("failed to get file info %s: %v", entry.Name(), err)
			}

			directory.Files = append(directory.Files, &remoteexecution.FileNode{
				Name:         entry.Name(),
				Digest:       digest,
				IsExecutable: info.Mode()&0111 != 0,
			})
		}
	}

	return directory, nil
}

// CollectOutputsWithPaths collects output files and directories from filesystem and stores them in CAS,
// including OutputPaths.
func (c *CASStore) CollectOutputsWithPaths(workDir string, outputFiles []string, outputDirs []string, outputPaths []string) (
	[]*remoteexecution.OutputFile, []*remoteexecution.OutputDirectory, error) {

	log.Printf("🔍 Debug: Expected output files: %v", outputFiles)
	log.Printf("🔍 Debug: Expected output directories: %v", outputDirs)
	log.Printf("🔍 Debug: Expected output paths: %v", outputPaths)

	var outputFileResults []*remoteexecution.OutputFile
	var outputDirResults []*remoteexecution.OutputDirectory

	// Collect output files
	for _, outputPath := range outputFiles {
		fullPath := filepath.Join(workDir, outputPath)
		log.Printf("🔍 Debug: Looking for output file at: %s", fullPath)

		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			log.Printf("⚠️  Output file not found: %s", outputPath)

			// Debug: 似たようなファイルがないか確認
			baseDir := filepath.Dir(fullPath)
			baseName := filepath.Base(outputPath)
			log.Printf("🔍 Debug: Searching for similar files in %s with pattern *%s*", baseDir, baseName)

			if entries, err := os.ReadDir(baseDir); err == nil {
				for _, entry := range entries {
					if strings.Contains(entry.Name(), baseName) || strings.Contains(baseName, entry.Name()) {
						log.Printf("🔍 Debug: Found similar file: %s", entry.Name())
					}
				}
			}
			continue
		}

		outputFile, err := c.collectOutputFile(fullPath, outputPath)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to collect output file %s: %v", outputPath, err)
		}
		outputFileResults = append(outputFileResults, outputFile)
	}

	// Collect output directories
	for _, outputPath := range outputDirs {
		fullPath := filepath.Join(workDir, outputPath)
		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			log.Printf("⚠️  Output directory not found: %s", outputPath)
			continue
		}

		outputDir, err := c.collectOutputDirectory(fullPath, outputPath)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to collect output directory %s: %v", outputPath, err)
		}
		outputDirResults = append(outputDirResults, outputDir)
	}

	// Collect output paths (新しいAPI対応)
	for _, outputPath := range outputPaths {
		fullPath := filepath.Join(workDir, outputPath)
		log.Printf("🔍 Debug: Checking output path: %s", fullPath)

		stat, err := os.Stat(fullPath)
		if os.IsNotExist(err) {
			log.Printf("⚠️  Output path not found: %s", outputPath)
			continue
		}
		if err != nil {
			log.Printf("⚠️  Failed to stat output path %s: %v", outputPath, err)
			continue
		}

		if stat.IsDir() {
			log.Printf("🔍 Debug: Output path is directory: %s", outputPath)
			outputDir, err := c.collectOutputDirectory(fullPath, outputPath)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to collect output directory %s: %v", outputPath, err)
			}
			outputDirResults = append(outputDirResults, outputDir)
		} else {
			log.Printf("🔍 Debug: Output path is file: %s", outputPath)
			outputFile, err := c.collectOutputFile(fullPath, outputPath)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to collect output file %s: %v", outputPath, err)
			}
			outputFileResults = append(outputFileResults, outputFile)
		}
	}

	log.Printf("📦 Collected %d output files and %d output directories",
		len(outputFileResults), len(outputDirResults))
	return outputFileResults, outputDirResults, nil
}
