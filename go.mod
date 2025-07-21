module remote-build-demo

go 1.24

require (
	github.com/bazelbuild/remote-apis v0.0.0
	google.golang.org/grpc v1.65.0
)

replace github.com/bazelbuild/remote-apis => ./remote-apis

require (
	cloud.google.com/go/longrunning v0.5.12 // indirect
	golang.org/x/net v0.28.0 // indirect
	golang.org/x/sys v0.24.0 // indirect
	golang.org/x/text v0.17.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20240812133136-8ffd90a71988 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20240812133136-8ffd90a71988 // indirect
	google.golang.org/protobuf v1.34.2 // indirect
)
