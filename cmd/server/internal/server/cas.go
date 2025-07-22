package server

import (
	"context"
	"log"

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
func (s *CASService) GetTree(req *remoteexecution.GetTreeRequest, stream remoteexecution.ContentAddressableStorage_GetTreeServer) error {
	log.Printf("GetTree called with instance_name: %s", req.InstanceName)

	// Hello World実装: 空のディレクトリを返す
	return status.Errorf(codes.NotFound, "tree not found")
}
