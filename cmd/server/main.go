package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"path/filepath"

	"remote-build-demo/cmd/server/internal/actioncache"
	"remote-build-demo/cmd/server/internal/casstore"
	"remote-build-demo/cmd/server/internal/execution"
	"remote-build-demo/cmd/server/internal/executor"
	"remote-build-demo/cmd/server/internal/server"

	"google.golang.org/genproto/googleapis/bytestream"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

func main() {
	port := flag.Int("port", 50051, "The server port")
	casPath := flag.String("cas-path", "cas_store", "Path to CAS storage directory")
	flag.Parse()

	// Initialize CAS store
	casStore, err := casstore.NewCASStore(*casPath)
	if err != nil {
		log.Fatalf("failed to initialize CAS store: %v", err)
	}

	// Initialize ExecutorFactory with docker-nix as default
	executorFactory := executor.NewExecutorFactory(executor.ExecutorTypeDockerNix)
	log.Printf("ExecutorFactory initialized with default: %s", executorFactory.GetDefaultExecutorType())

	// Initialize services
	capabilitiesService := server.NewCapabilitiesService()
	casService := server.NewCASService(casStore)
	bytestreamService := server.NewByteStreamService(casStore)
	executionService := execution.NewExecutionService(casStore, executorFactory)

	// Initialize ActionCache service
	actionCachePath := filepath.Join(*casPath, "..", "action_cache")
	actionCacheService, err := actioncache.NewActionCacheService(casStore, actionCachePath)
	if err != nil {
		log.Fatalf("failed to initialize ActionCache service: %v", err)
	}

	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	s := grpc.NewServer()

	// Register all services
	remoteexecution.RegisterCapabilitiesServer(s, capabilitiesService)
	remoteexecution.RegisterContentAddressableStorageServer(s, casService)
	bytestream.RegisterByteStreamServer(s, bytestreamService)
	remoteexecution.RegisterExecutionServer(s, executionService)
	remoteexecution.RegisterActionCacheServer(s, actionCacheService)

	// Enable gRPC reflection (for grpc_cli and other tools)
	reflection.Register(s)

	log.Printf("Remote execution gRPC server listening at %v", lis.Addr())
	log.Printf("Services: Capabilities, ContentAddressableStorage, ByteStream, Execution, ActionCache")
	log.Printf("ExecutorFactory: default=%s, supported=%v", executorFactory.GetDefaultExecutorType(), executorFactory.GetSupportedExecutorTypes())
	log.Printf("CAS store: %s", *casPath)

	if err := s.Serve(lis); err != nil {
		log.Fatalf("failed to serve: %v", err)
	}
}
