package actioncache

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"remote-build-demo/cmd/server/internal/casstore"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// ActionCacheService implements the ActionCache service for Remote Execution API
type ActionCacheService struct {
	remoteexecution.UnimplementedActionCacheServer
	casStore  *casstore.CASStore
	cachePath string
}

// NewActionCacheService creates a new ActionCache service
func NewActionCacheService(casStore *casstore.CASStore, cachePath string) (*ActionCacheService, error) {
	service := &ActionCacheService{
		casStore:  casStore,
		cachePath: cachePath,
	}

	// Ensure cache directory exists
	if err := os.MkdirAll(cachePath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create action cache directory: %v", err)
	}

	log.Printf("🎯 ActionCache service initialized at: %s", cachePath)
	return service, nil
}

// GetActionResult retrieves a cached ActionResult for the given Action digest
func (s *ActionCacheService) GetActionResult(ctx context.Context, req *remoteexecution.GetActionResultRequest) (*remoteexecution.ActionResult, error) {
	log.Printf("🔍 GetActionResult called - InstanceName: %s, ActionDigest: %s",
		req.InstanceName, req.ActionDigest.Hash[:8])

	// Check if we have this action result cached
	cacheFile := s.getCacheFilePath(req.ActionDigest)

	// Check if cache file exists
	if _, err := os.Stat(cacheFile); os.IsNotExist(err) {
		log.Printf("❌ ActionResult not found in cache: %s", req.ActionDigest.Hash[:8])
		return nil, status.Errorf(codes.NotFound, "ActionResult not found in cache")
	}

	// Read cached result
	data, err := os.ReadFile(cacheFile)
	if err != nil {
		log.Printf("❌ Failed to read cached ActionResult: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to read cached result: %v", err)
	}

	// Unmarshal ActionResult
	actionResult := &remoteexecution.ActionResult{}
	if err := proto.Unmarshal(data, actionResult); err != nil {
		log.Printf("❌ Failed to unmarshal cached ActionResult: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to unmarshal cached result: %v", err)
	}

	log.Printf("✅ Retrieved cached ActionResult: %s (exitCode: %d, %d output files, %d output dirs)",
		req.ActionDigest.Hash[:8], actionResult.ExitCode,
		len(actionResult.OutputFiles), len(actionResult.OutputDirectories))

	return actionResult, nil
}

// UpdateActionResult stores an ActionResult in the cache
func (s *ActionCacheService) UpdateActionResult(ctx context.Context, req *remoteexecution.UpdateActionResultRequest) (*remoteexecution.ActionResult, error) {
	log.Printf("💾 UpdateActionResult called - InstanceName: %s, ActionDigest: %s",
		req.InstanceName, req.ActionDigest.Hash[:8])

	if req.ActionResult == nil {
		return nil, status.Errorf(codes.InvalidArgument, "ActionResult is required")
	}

	// Marshal ActionResult
	data, err := proto.Marshal(req.ActionResult)
	if err != nil {
		log.Printf("❌ Failed to marshal ActionResult: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to marshal ActionResult: %v", err)
	}

	// Write to cache file
	cacheFile := s.getCacheFilePath(req.ActionDigest)
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0755); err != nil {
		log.Printf("❌ Failed to create cache directory: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to create cache directory: %v", err)
	}

	if err := os.WriteFile(cacheFile, data, 0644); err != nil {
		log.Printf("❌ Failed to write ActionResult to cache: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to write to cache: %v", err)
	}

	log.Printf("✅ Cached ActionResult: %s (exitCode: %d, %d output files, %d output dirs)",
		req.ActionDigest.Hash[:8], req.ActionResult.ExitCode,
		len(req.ActionResult.OutputFiles), len(req.ActionResult.OutputDirectories))

	return req.ActionResult, nil
}

// getCacheFilePath returns the filesystem path for caching an action result
func (s *ActionCacheService) getCacheFilePath(digest *remoteexecution.Digest) string {
	// Use similar structure as CAS: split hash into directory structure
	hash := digest.Hash
	if len(hash) < 2 {
		return filepath.Join(s.cachePath, "actions", hash)
	}
	dir := hash[:2]
	return filepath.Join(s.cachePath, "actions", dir, hash)
}
