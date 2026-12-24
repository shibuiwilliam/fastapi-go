package main

import (
	"context"
	"fmt"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/examples/grpc-standard/greeterpb"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// greeter implements the generated greeterpb.GreeterServer. It is the code that one writes
// for grpc-go as well: nothing in it knows about grpcx.
//
//docs:start service
type greeter struct {
	greeterpb.UnimplementedGreeterServer
}

func (greeter) SayHello(_ context.Context, in *greeterpb.HelloRequest) (*greeterpb.HelloReply, error) {
	return &greeterpb.HelloReply{Message: "Hello, " + in.GetName() + "!"}, nil
}

func (greeter) SayHelloMany(in *greeterpb.HelloManyRequest, stream greeterpb.Greeter_SayHelloManyServer) error {
	for i := range in.GetCount() {
		reply := &greeterpb.HelloReply{Message: fmt.Sprintf("Hello, %s! (%d)", in.GetName(), i+1)}
		if err := stream.Send(reply); err != nil {
			return err
		}
	}
	return nil
}

//docs:end service

func root(context.Context, struct{}) (map[string]string, error) {
	return map[string]string{"message": "Hello World"}, nil
}

// newApp has a REST route and the gRPC service on one App.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", root)
	// The generated register function takes the gRPC server of the App as it takes a *grpc.Server.
	greeterpb.RegisterGreeterServer(grpcx.Of(app), greeter{})
	return app
}

//docs:end app

//docs:start main
func main() {
	uvicorn.Main(newApp()) // REST and gRPC on one port; h2c is turned on by itself
}

//docs:end main
