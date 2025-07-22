package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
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

// Action/Command helper functions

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

// Directory/File processing functions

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
	casStore *CASStore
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

// copyDirectory recursively copies a directory from src to dst
func copyDirectory(src, dst string) error {
	// Create destination directory
	if err := os.MkdirAll(dst, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %v", err)
	}

	// Read source directory
	entries, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("failed to read source directory: %v", err)
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		if entry.IsDir() {
			// Recursively copy subdirectory
			if err := copyDirectory(srcPath, dstPath); err != nil {
				return fmt.Errorf("failed to copy subdirectory %s: %v", entry.Name(), err)
			}
		} else if entry.Type()&os.ModeSymlink != 0 {
			// Copy symlink
			linkTarget, err := os.Readlink(srcPath)
			if err != nil {
				return fmt.Errorf("failed to read symlink %s: %v", entry.Name(), err)
			}
			if err := os.Symlink(linkTarget, dstPath); err != nil {
				return fmt.Errorf("failed to create symlink %s: %v", entry.Name(), err)
			}
		} else {
			// Copy regular file
			if err := copyFile(srcPath, dstPath); err != nil {
				return fmt.Errorf("failed to copy file %s: %v", entry.Name(), err)
			}
		}
	}

	return nil
}

// copyFile copies a single file from src to dst, preserving permissions
func copyFile(src, dst string) error {
	// Open source file
	srcFile, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("failed to open source file: %v", err)
	}
	defer srcFile.Close()

	// Get source file info
	srcInfo, err := srcFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat source file: %v", err)
	}

	// Create destination file
	dstFile, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, srcInfo.Mode())
	if err != nil {
		return fmt.Errorf("failed to create destination file: %v", err)
	}
	defer dstFile.Close()

	// Copy file content
	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return fmt.Errorf("failed to copy file content: %v", err)
	}

	return nil
}

// findProjectRoot finds the project root directory by looking for go.mod file
func findProjectRoot() (string, error) {
	// 現在の実行可能ファイルのディレクトリから開始
	execPath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("failed to get executable path: %v", err)
	}

	currentDir := filepath.Dir(execPath)

	// 上位ディレクトリを順次検索してgo.modファイルを探す
	for {
		goModPath := filepath.Join(currentDir, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			log.Printf("📍 Found project root: %s", currentDir)
			return currentDir, nil
		}

		parentDir := filepath.Dir(currentDir)
		if parentDir == currentDir {
			// ルートディレクトリに到達した
			break
		}
		currentDir = parentDir
	}

	// go.modが見つからない場合は、ワーキングディレクトリから検索
	workingDir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("failed to get working directory: %v", err)
	}

	currentDir = workingDir
	for {
		goModPath := filepath.Join(currentDir, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			log.Printf("📍 Found project root: %s", currentDir)
			return currentDir, nil
		}

		parentDir := filepath.Dir(currentDir)
		if parentDir == currentDir {
			break
		}
		currentDir = parentDir
	}

	return "", fmt.Errorf("could not find go.mod file in any parent directory")
}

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
	projectRoot, err := findProjectRoot()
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
		if err := copyDirectory(workDir, workspaceDir); err != nil {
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
			if copyErr := copyDirectory(workspaceDir, workDir); copyErr != nil {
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
		if err := copyDirectory(workspaceDir, workDir); err != nil {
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
