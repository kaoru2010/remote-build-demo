package worker

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"remote-persistent-worker-go/internal/argfile"
	"remote-persistent-worker-go/internal/protocol"
	pb "remote-persistent-worker-go/proto/bazel"
)

// RemoteWorker implements a remote persistent worker using Bazel Worker Protocol
type RemoteWorker struct {
	reader    *protocol.MessageReader
	writer    *protocol.MessageWriter
	processor RequestProcessor

	// For handling concurrent requests (multiplexing)
	activeRequests sync.Map
	requestCounter int64
	mu             sync.Mutex
}

// RequestProcessor defines the interface for processing work requests
type RequestProcessor interface {
	Process(ctx context.Context, request *Request) *Response
}

// Request represents a processed work request with expanded arguments
type Request struct {
	Arguments  []string
	Inputs     []*pb.Input
	RequestID  int32
	Verbosity  int32
	SandboxDir string
}

// Response represents the result of processing a work request
type Response struct {
	ExitCode int32
	Output   string
}

// NewRemoteWorker creates a new remote persistent worker
func NewRemoteWorker(reader io.Reader, writer io.Writer, processor RequestProcessor) *RemoteWorker {
	return &RemoteWorker{
		reader:    protocol.NewMessageReader(reader),
		writer:    protocol.NewMessageWriter(writer),
		processor: processor,
	}
}

// Run starts the worker loop, processing incoming work requests
func (w *RemoteWorker) Run(ctx context.Context) error {
	log.Printf("Remote persistent worker started (PID: %d)", os.Getpid())

	for {
		// Process next request with context-aware reading
		if err := w.processNextRequestWithContext(ctx); err != nil {
			if err == context.Canceled || err == context.DeadlineExceeded {
				log.Printf("Worker shutting down: %v", err)
				return nil
			}
			if err == io.EOF {
				log.Printf("Worker input stream closed, shutting down")
				return nil
			}
			log.Printf("Error processing request: %v", err)
			return err
		}
	}
}

// processNextRequestWithContext reads and processes a single work request with context cancellation support
func (w *RemoteWorker) processNextRequestWithContext(ctx context.Context) error {
	// Create channels for coordinating the read operation with context cancellation
	workRequestChan := make(chan *pb.WorkRequest, 1)
	errorChan := make(chan error, 1)

	// Start reading in a separate goroutine
	go func() {
		workRequest := &pb.WorkRequest{}
		if err := w.reader.ReadMessage(workRequest); err != nil {
			errorChan <- fmt.Errorf("failed to read work request: %w", err)
			return
		}
		workRequestChan <- workRequest
	}()

	// Wait for either the read to complete or context cancellation
	select {
	case <-ctx.Done():
		// Context was cancelled - return the cancellation error
		return ctx.Err()
	case err := <-errorChan:
		// Read operation failed
		return err
	case workRequest := <-workRequestChan:
		// Successfully read a work request
		log.Printf("Received WorkRequest: ID=%d, Args=%v", workRequest.RequestId, workRequest.Arguments)

		// Handle cancel requests
		if workRequest.Cancel {
			return w.handleCancelRequest(workRequest)
		}

		// Process the request (potentially in parallel for multiplex workers)
		go w.processWorkRequest(ctx, workRequest)
		return nil
	}
}

// processNextRequest reads and processes a single work request (legacy method, kept for compatibility)
func (w *RemoteWorker) processNextRequest(ctx context.Context) error {
	// Read the work request
	workRequest := &pb.WorkRequest{}
	if err := w.reader.ReadMessage(workRequest); err != nil {
		return fmt.Errorf("failed to read work request: %w", err)
	}

	log.Printf("Received WorkRequest: ID=%d, Args=%v", workRequest.RequestId, workRequest.Arguments)

	// Handle cancel requests
	if workRequest.Cancel {
		return w.handleCancelRequest(workRequest)
	}

	// Process the request (potentially in parallel for multiplex workers)
	go w.processWorkRequest(ctx, workRequest)

	return nil
}

// handleCancelRequest handles a cancel request
func (w *RemoteWorker) handleCancelRequest(workRequest *pb.WorkRequest) error {
	log.Printf("Received cancel request for ID=%d", workRequest.RequestId)

	// Check if the request is currently active
	if cancelFunc, ok := w.activeRequests.Load(workRequest.RequestId); ok {
		if cancel, ok := cancelFunc.(context.CancelFunc); ok {
			cancel()
		}
	}

	// Send cancel response
	response := &pb.WorkResponse{
		RequestId:    workRequest.RequestId,
		WasCancelled: true,
	}

	return w.sendResponse(response)
}

// processWorkRequest processes a single work request
func (w *RemoteWorker) processWorkRequest(ctx context.Context, workRequest *pb.WorkRequest) {
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Store cancel function for potential cancellation
	w.activeRequests.Store(workRequest.RequestId, cancel)
	defer w.activeRequests.Delete(workRequest.RequestId)

	// Expand arguments (handle @argfile, -flagfile=, --flagfile=)
	expandedArgs, err := argfile.ParseArgumentsRecursive(workRequest.Arguments)
	if err != nil {
		log.Printf("Error expanding arguments: %v", err)
		response := &pb.WorkResponse{
			RequestId: workRequest.RequestId,
			ExitCode:  2,
			Output:    fmt.Sprintf("Error expanding arguments: %v", err),
		}
		w.sendResponse(response)
		return
	}

	// Create processed request
	request := &Request{
		Arguments:  expandedArgs,
		Inputs:     workRequest.Inputs,
		RequestID:  workRequest.RequestId,
		Verbosity:  workRequest.Verbosity,
		SandboxDir: workRequest.SandboxDir,
	}

	// Process the request
	result := w.processor.Process(requestCtx, request)

	// Send response
	response := &pb.WorkResponse{
		RequestId: workRequest.RequestId,
		ExitCode:  result.ExitCode,
		Output:    result.Output,
	}

	if err := w.sendResponse(response); err != nil {
		log.Printf("Error sending response for request %d: %v", workRequest.RequestId, err)
	}
}

// sendResponse sends a work response
func (w *RemoteWorker) sendResponse(response *pb.WorkResponse) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	log.Printf("Sending WorkResponse: ID=%d, ExitCode=%d", response.RequestId, response.ExitCode)

	if err := w.writer.WriteMessage(response); err != nil {
		return fmt.Errorf("failed to write work response: %w", err)
	}

	return w.writer.Flush()
}

// SimpleProcessor is a basic implementation of RequestProcessor for demonstration
type SimpleProcessor struct{}

// Process implements RequestProcessor interface
func (p *SimpleProcessor) Process(ctx context.Context, request *Request) *Response {
	// Simple file writing task as demonstration
	if len(request.Arguments) < 1 {
		return &Response{
			ExitCode: 2,
			Output:   "Error: No output file specified",
		}
	}

	outputFile := request.Arguments[0]

	// Resolve path relative to sandbox directory if specified
	if request.SandboxDir != "" {
		outputFile = filepath.Join(request.SandboxDir, outputFile)
	}

	// Ensure output directory exists
	if err := os.MkdirAll(filepath.Dir(outputFile), 0755); err != nil {
		return &Response{
			ExitCode: 1,
			Output:   fmt.Sprintf("Error creating output directory: %v", err),
		}
	}

	// Write to output file
	content := fmt.Sprintf("Generated by Remote Persistent Worker\nTimestamp: %s\nRequest ID: %d\nArguments: %v\n",
		time.Now().Format(time.RFC3339),
		request.RequestID,
		request.Arguments,
	)

	if err := os.WriteFile(outputFile, []byte(content), 0644); err != nil {
		return &Response{
			ExitCode: 1,
			Output:   fmt.Sprintf("Error writing output file: %v", err),
		}
	}

	log.Printf("Successfully processed request %d, wrote to %s", request.RequestID, outputFile)

	return &Response{
		ExitCode: 0,
		Output:   fmt.Sprintf("Successfully wrote to %s", outputFile),
	}
}
