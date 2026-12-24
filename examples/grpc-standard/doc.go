// Command grpc-standard serves a gRPC service that protoc generated, on the same port as the
// REST routes of the App (docs/design/grpc.md 9.3, the standard mode). FastAPI has no
// counterpart.
//
//	go run ./examples/grpc-standard --port 8000
//
// The service is greeterpb.Greeter. grpcx.Of(app) is the grpc.ServiceRegistrar that the
// generated Register function takes, and uvicorn answers the requests whose Content-Type is
// application/grpc itself, turning HTTP/2 (h2c) on. Any gRPC client works:
//
//	grpcurl -plaintext -d '{"name": "Ada"}' localhost:8000 greeter.v1.Greeter/SayHello
//
// The files greeterpb/greeter.pb.go and greeterpb/greeter_grpc.pb.go are generated from
// greeterpb/greeter.proto by protoc 29.3 with protoc-gen-go v1.36.12 and protoc-gen-go-grpc
// v1.6.2 (the tools are not dependencies of the module; install them with go install).
// Regenerate them with go generate.
package main

//go:generate protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative greeterpb/greeter.proto
