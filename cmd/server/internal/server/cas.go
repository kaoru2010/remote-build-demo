package server

import (
	"context"
	"log"
	"strconv"

	"remote-build-demo/cmd/server/internal/casstore"

	grpcstatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

// CASService implements the remote execution ContentAddressableStorage service
type CASService struct {
	remoteexecution.UnimplementedContentAddressableStorageServer
	casStore *casstore.CASStore
}

// NewCASService creates a new CASService instance
func NewCASService(casStore *casstore.CASStore) *CASService {
	return &CASService{
		casStore: casStore,
	}
}

// FindMissingBlobs implements the FindMissingBlobs RPC method
func (s *CASService) FindMissingBlobs(ctx context.Context, req *remoteexecution.FindMissingBlobsRequest) (*remoteexecution.FindMissingBlobsResponse, error) {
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

// BatchUpdateBlobs implements the BatchUpdateBlobs RPC method
func (s *CASService) BatchUpdateBlobs(ctx context.Context, req *remoteexecution.BatchUpdateBlobsRequest) (*remoteexecution.BatchUpdateBlobsResponse, error) {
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

// BatchReadBlobs implements the BatchReadBlobs RPC method
func (s *CASService) BatchReadBlobs(ctx context.Context, req *remoteexecution.BatchReadBlobsRequest) (*remoteexecution.BatchReadBlobsResponse, error) {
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

// GetTree implements the GetTree RPC method
// This API fetches the entire directory tree rooted at a given digest.
//
// Note: Buck2 (as of Nov 2022) does not use this API and instead relies on
// BatchReadBlobs for directory retrieval. However, this implementation provides
// full Remote Execution API compliance and may be used by other clients.
func (s *CASService) GetTree(req *remoteexecution.GetTreeRequest, stream remoteexecution.ContentAddressableStorage_GetTreeServer) error {
	log.Printf("GetTree called: instance=%s, root_digest=%s, page_size=%d, page_token=%s",
		req.InstanceName, req.RootDigest.Hash[:8], req.PageSize, req.PageToken)

	// Validate root digest
	if req.RootDigest == nil || req.RootDigest.Hash == "" {
		return status.Errorf(codes.InvalidArgument, "root_digest is required")
	}

	// Check if root directory exists
	if !s.casStore.HasBlob(req.RootDigest) {
		log.Printf("❌ Root directory not found: %s", req.RootDigest.Hash[:8])
		return status.Errorf(codes.NotFound, "root directory not found: %s", req.RootDigest.Hash)
	}

	// Collect all directories in the tree
	allDirectories, err := s.collectDirectoryTree(req.RootDigest)
	if err != nil {
		log.Printf("❌ Failed to collect directory tree: %v", err)
		return status.Errorf(codes.Internal, "failed to collect directory tree: %v", err)
	}

	log.Printf("📁 Collected %d directories in tree from root %s", len(allDirectories), req.RootDigest.Hash[:8])

	// Apply pagination
	directories, nextPageToken := s.applyPagination(allDirectories, req.PageSize, req.PageToken)

	// Stream directories to client
	for i, directory := range directories {
		response := &remoteexecution.GetTreeResponse{
			Directories: []*remoteexecution.Directory{directory},
		}

		// Set next_page_token only on the last response if there are more pages
		if i == len(directories)-1 && nextPageToken != "" {
			response.NextPageToken = nextPageToken
		}

		if err := stream.Send(response); err != nil {
			log.Printf("❌ Failed to send GetTree response: %v", err)
			return status.Errorf(codes.Internal, "failed to send response: %v", err)
		}
	}

	log.Printf("✅ GetTree completed: sent %d directories for root %s", len(directories), req.RootDigest.Hash[:8])
	return nil
}

// collectDirectoryTree recursively collects all directories in a tree
// Returns directories in breadth-first order with duplicate elimination
func (s *CASService) collectDirectoryTree(rootDigest *remoteexecution.Digest) ([]*remoteexecution.Directory, error) {
	var allDirectories []*remoteexecution.Directory
	visited := make(map[string]bool) // Track visited digests to avoid duplicates
	queue := []*remoteexecution.Digest{rootDigest}

	for len(queue) > 0 {
		currentDigest := queue[0]
		queue = queue[1:]

		// Skip if already visited (handles cycles and duplicates)
		digestKey := currentDigest.Hash
		if visited[digestKey] {
			continue
		}
		visited[digestKey] = true

		// Get directory from CAS
		directory, err := s.casStore.GetDirectory(currentDigest)
		if err != nil {
			log.Printf("⚠️  Failed to get directory %s: %v (skipping)", currentDigest.Hash[:8], err)
			continue // Skip missing directories as per spec
		}

		allDirectories = append(allDirectories, directory)

		// Add subdirectories to queue for traversal
		for _, dirNode := range directory.Directories {
			queue = append(queue, dirNode.Digest)
		}
	}

	return allDirectories, nil
}

// applyPagination applies page_size and page_token to directory list
// Returns the requested page and next_page_token if more pages exist
func (s *CASService) applyPagination(allDirectories []*remoteexecution.Directory, pageSize int32, pageToken string) ([]*remoteexecution.Directory, string) {
	totalCount := len(allDirectories)

	// Determine start index from page token
	startIndex := 0
	if pageToken != "" {
		// Simple pagination: page_token is the start index as string
		if parsed, err := strconv.Atoi(pageToken); err == nil && parsed >= 0 && parsed < totalCount {
			startIndex = parsed
		}
	}

	// Apply default page size if not specified
	if pageSize <= 0 {
		pageSize = 1000 // Default page size
	}

	// Calculate end index
	endIndex := startIndex + int(pageSize)
	if endIndex > totalCount {
		endIndex = totalCount
	}

	// Extract the page
	pageDirectories := allDirectories[startIndex:endIndex]

	// Generate next page token if there are more results
	var nextPageToken string
	if endIndex < totalCount {
		nextPageToken = strconv.Itoa(endIndex)
	}

	log.Printf("📄 Pagination: start=%d, end=%d, total=%d, next_token=%s",
		startIndex, endIndex, totalCount, nextPageToken)

	return pageDirectories, nextPageToken
}
