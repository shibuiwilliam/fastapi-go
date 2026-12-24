// Command grpc-reflection serves a gRPC service with server reflection, the standard health
// service and the .proto files over HTTP (docs/design/grpc.md 9.11). FastAPI has no
// counterpart.
//
//	go run ./examples/grpc-reflection --port 8000
//
// With reflection on, tools such as grpcurl and Postman learn the service from the server,
// without the .proto file:
//
//	grpcurl -plaintext localhost:8000 list
//	grpcurl -plaintext localhost:8000 describe hello.v1.Greeter
//	grpcurl -plaintext -d '{"name": "Ada"}' localhost:8000 hello.v1.Greeter/SayHello
//	grpcurl -plaintext localhost:8000 grpc.health.v1.Health/Check
//
// The files are also served by the App's own HTTP port, for tools that want the text:
//
//	curl localhost:8000/protos
//	curl localhost:8000/protos/hello/v1/hello.proto
//
//docs:start imports
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// HelloIn is the request of SayHello.
type HelloIn struct {
	Name string `pb:"1" min_length:"1"`
}

// HelloReply is its response.
type HelloReply struct {
	Message string `json:"message" pb:"1"`
}

func sayHello(_ context.Context, in HelloIn) (*HelloReply, error) {
	return &HelloReply{Message: "Hello, " + in.Name + "!"}, nil
}

// newApp turns the three features on with options of grpcx.Of: Reflection registers the
// reflection service, Health the health service (every service starts as SERVING) and
// ProtoURL serves the .proto files over HTTP. The comments of the service are in the
// descriptors and in the files.
//
//docs:start app
func newApp() (*fastapi.App, *grpcx.Server) {
	app := fastapi.New()
	srv := grpcx.Of(app, grpcx.Reflection(true), grpcx.Health(true), grpcx.ProtoURL("/protos"))

	svc := grpcx.NewService("hello.v1.Greeter", grpcx.Description("Says hello."))
	grpcx.Unary(svc, "SayHello", sayHello, grpcx.Description("Greets one person."))
	srv.Mount(svc)
	return app, srv
}

//docs:end app

//docs:start main
func main() {
	app, _ := newApp()
	// srv.Health().SetServingStatus("hello.v1.Greeter", ...) tells load balancers to drain
	// the server, as srv.Health().Shutdown() does for all services at once.
	uvicorn.Main(app)
}

//docs:end main
