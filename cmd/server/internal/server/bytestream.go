package server

import (
	"context"
	"io"
	"log"
	"regexp"
	"strconv"

	"remote-build-demo/cmd/server/internal/casstore"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	"google.golang.org/genproto/googleapis/bytestream"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ByteStreamService implements the Google ByteStream service
type ByteStreamService struct {
	bytestream.UnimplementedByteStreamServer
	casStore *casstore.CASStore
}

// NewByteStreamService creates a new ByteStreamService instance
func NewByteStreamService(casStore *casstore.CASStore) *ByteStreamService {
	return &ByteStreamService{
		casStore: casStore,
	}
}

// parseReadResource parses ByteStream read resource name
// Format: instance/{instance}/blobs/{hash}/{size}
func (s *ByteStreamService) parseReadResource(resourceName string) (hash string, size int64, err error) {
	pattern := `^instance/[^/]+/blobs/([a-f0-9]+)/(\d+)$`
	re := regexp.MustCompile(pattern)
	matches := re.FindStringSubmatch(resourceName)

	if len(matches) != 3 {
		return "", 0, status.Errorf(codes.InvalidArgument, "invalid resource name format: %s", resourceName)
	}

	hash = matches[1]
	size, err = strconv.ParseInt(matches[2], 10, 64)
	if err != nil {
		return "", 0, status.Errorf(codes.InvalidArgument, "invalid size in resource name: %s", matches[2])
	}

	return hash, size, nil
}

// parseWriteResource parses ByteStream write resource name
// Format: instance/{instance}/uploads/{uuid}/blobs/{hash}/{size}
func (s *ByteStreamService) parseWriteResource(resourceName string) (hash string, size int64, err error) {
	pattern := `^instance/[^/]+/uploads/[^/]+/blobs/([a-f0-9]+)/(\d+)$`
	re := regexp.MustCompile(pattern)
	matches := re.FindStringSubmatch(resourceName)

	if len(matches) != 3 {
		return "", 0, status.Errorf(codes.InvalidArgument, "invalid write resource name format: %s", resourceName)
	}

	hash = matches[1]
	size, err = strconv.ParseInt(matches[2], 10, 64)
	if err != nil {
		return "", 0, status.Errorf(codes.InvalidArgument, "invalid size in resource name: %s", matches[2])
	}

	return hash, size, nil
}

// Read implements the ByteStream Read RPC method
func (s *ByteStreamService) Read(req *bytestream.ReadRequest, stream bytestream.ByteStream_ReadServer) error {
	log.Printf("ByteStream Read called: resource=%s, offset=%d, limit=%d",
		req.ResourceName, req.ReadOffset, req.ReadLimit)

	// Parse resource name to extract hash and size
	hash, expectedSize, err := s.parseReadResource(req.ResourceName)
	if err != nil {
		log.Printf("❌ Failed to parse read resource: %v", err)
		return err
	}

	// Create digest for CAS lookup
	digest := &remoteexecution.Digest{
		Hash:      hash,
		SizeBytes: expectedSize,
	}

	// Check if blob exists
	if !s.casStore.HasBlob(digest) {
		log.Printf("❌ Blob not found: %s", hash[:8])
		return status.Errorf(codes.NotFound, "blob not found: %s", hash)
	}

	// Read blob data from CAS
	data, err := s.casStore.ReadBlob(digest)
	if err != nil {
		log.Printf("❌ Failed to read blob from CAS: %v", err)
		return status.Errorf(codes.Internal, "failed to read blob: %v", err)
	}

	// Apply offset and limit
	dataSize := int64(len(data))
	offset := req.ReadOffset
	if offset > dataSize {
		offset = dataSize
	}

	data = data[offset:]
	if req.ReadLimit > 0 && int64(len(data)) > req.ReadLimit {
		data = data[:req.ReadLimit]
	}

	// Stream the data in chunks
	const chunkSize = 64 * 1024 // 64KB chunks
	for i := 0; i < len(data); i += chunkSize {
		end := i + chunkSize
		if end > len(data) {
			end = len(data)
		}

		response := &bytestream.ReadResponse{
			Data: data[i:end],
		}

		if err := stream.Send(response); err != nil {
			log.Printf("❌ Failed to send read response chunk: %v", err)
			return status.Errorf(codes.Internal, "failed to send data: %v", err)
		}
	}

	log.Printf("✅ ByteStream Read completed: %s (%d bytes)", hash[:8], len(data))
	return nil
}

// Write implements the ByteStream Write RPC method
func (s *ByteStreamService) Write(stream bytestream.ByteStream_WriteServer) error {
	log.Printf("ByteStream Write called")

	var resourceName string
	var expectedHash string
	var expectedSize int64
	var writeOffset int64
	var buffer []byte
	var finishWrite bool

	// Read all write requests from the stream
	for {
		req, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Printf("❌ Failed to receive write request: %v", err)
			return status.Errorf(codes.Internal, "failed to receive write request: %v", err)
		}

		// Process first request
		if resourceName == "" {
			resourceName = req.ResourceName
			writeOffset = req.WriteOffset

			// Parse resource name
			var parseErr error
			expectedHash, expectedSize, parseErr = s.parseWriteResource(resourceName)
			if parseErr != nil {
				log.Printf("❌ Failed to parse write resource: %v", parseErr)
				return parseErr
			}

			log.Printf("🔄 Starting write: hash=%s, size=%d, offset=%d",
				expectedHash[:8], expectedSize, writeOffset)

			// Initialize buffer
			buffer = make([]byte, 0, expectedSize)
		}

		// Verify resource name consistency
		if req.ResourceName != resourceName {
			return status.Errorf(codes.InvalidArgument, "resource name changed during write")
		}

		// Verify write offset
		if req.WriteOffset != writeOffset {
			return status.Errorf(codes.InvalidArgument, "unexpected write offset: expected %d, got %d",
				writeOffset, req.WriteOffset)
		}

		// Append data to buffer
		buffer = append(buffer, req.Data...)
		writeOffset += int64(len(req.Data))

		// Check if this is the final write
		finishWrite = req.FinishWrite

		if finishWrite {
			break
		}
	}

	// Verify final size
	if int64(len(buffer)) != expectedSize {
		return status.Errorf(codes.InvalidArgument, "size mismatch: expected %d, got %d",
			expectedSize, len(buffer))
	}

	// Store blob in CAS
	digest, err := s.casStore.StoreBlob(buffer)
	if err != nil {
		log.Printf("❌ Failed to store blob in CAS: %v", err)
		return status.Errorf(codes.Internal, "failed to store blob: %v", err)
	}

	// Verify hash matches
	if digest.Hash != expectedHash {
		return status.Errorf(codes.InvalidArgument, "hash mismatch: expected %s, got %s",
			expectedHash, digest.Hash)
	}

	// Send write response
	response := &bytestream.WriteResponse{
		CommittedSize: int64(len(buffer)),
	}

	if err := stream.SendAndClose(response); err != nil {
		log.Printf("❌ Failed to send write response: %v", err)
		return status.Errorf(codes.Internal, "failed to send write response: %v", err)
	}

	log.Printf("✅ ByteStream Write completed: %s (%d bytes)", expectedHash[:8], len(buffer))
	return nil
}

// QueryWriteStatus implements the ByteStream QueryWriteStatus RPC method
func (s *ByteStreamService) QueryWriteStatus(ctx context.Context, req *bytestream.QueryWriteStatusRequest) (*bytestream.QueryWriteStatusResponse, error) {
	log.Printf("ByteStream QueryWriteStatus called: resource=%s", req.ResourceName)

	// Parse resource name to extract hash and size
	hash, expectedSize, err := s.parseWriteResource(req.ResourceName)
	if err != nil {
		log.Printf("❌ Failed to parse write resource: %v", err)
		return nil, err
	}

	// Create digest for CAS lookup
	digest := &remoteexecution.Digest{
		Hash:      hash,
		SizeBytes: expectedSize,
	}

	// Check if blob already exists (write is complete)
	var committedSize int64
	var complete bool

	if s.casStore.HasBlob(digest) {
		committedSize = expectedSize
		complete = true
		log.Printf("✅ Write already complete: %s (%d bytes)", hash[:8], expectedSize)
	} else {
		// In a more sophisticated implementation, we would track partial uploads
		// For now, we assume no partial uploads are tracked
		committedSize = 0
		complete = false
		log.Printf("📝 Write not complete: %s", hash[:8])
	}

	return &bytestream.QueryWriteStatusResponse{
		CommittedSize: committedSize,
		Complete:      complete,
	}, nil
}
