// Command grpc-dedicated-port serves the gRPC service of examples/grpc-standard on a port of
// its own, with grpc-go's server, while uvicorn serves the REST routes of the same App on
// the HTTP port (docs/design/grpc.md 9.10). FastAPI has no counterpart.
//
//	go run ./examples/grpc-dedicated-port --port 8000
//
// REST is on :8000 and gRPC on :50051. Use this form to get what grpc-go's transport has and
// the same-port one does not: keepalive, credentials, a StatsHandler and the best
// throughput.
//
//	grpcurl -plaintext -d '{"name": "Ada"}' localhost:50051 greeter.v1.Greeter/SayHello
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/examples/grpc-standard/greeterpb"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// greeter implements the generated greeterpb.GreeterServer (the one of examples/grpc-standard).
type greeter struct {
	greeterpb.UnimplementedGreeterServer
}

func (greeter) SayHello(_ context.Context, in *greeterpb.HelloRequest) (*greeterpb.HelloReply, error) {
	return &greeterpb.HelloReply{Message: "Hello, " + in.GetName() + "!"}, nil
}

func root(context.Context, struct{}) (map[string]string, error) {
	return map[string]string{"message": "Hello World"}, nil
}

// newApp registers the service and turns the gRPC of the App's own port off: gRPC is
// answered by the server that NativeServer makes.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", root)
	greeterpb.RegisterGreeterServer(grpcx.Of(app, grpcx.SamePort(false)), greeter{})
	return app
}

//docs:end app

// serve serves the REST routes of app with srv and its gRPC services with a grpc-go server
// on lis, until ctx ends, and then stops both (gRPC first, so that its calls finish while
// the App is still up). It returns when both have stopped.
//
// The lifespan of the App runs when uvicorn starts, so the gRPC server starts after it
// (WaitStarted): the dependencies of a code-first method may use what the startup made.
//
//docs:start serve
func serve(ctx context.Context, app *fastapi.App, srv *uvicorn.Server, lis net.Listener) error {
	ctx, cancel := context.WithCancel(ctx) // ends the REST server when the gRPC one fails
	defer cancel()
	rest := make(chan error, 1)
	go func() { rest <- srv.Serve(ctx) }()
	if err := srv.WaitStarted(ctx); err != nil {
		return err
	}

	kp := grpc.KeepaliveParams(keepalive.ServerParameters{Time: time.Minute, Timeout: 20 * time.Second})
	gs, err := grpcx.Of(app).NativeServer(kp)
	if err != nil {
		return err
	}
	grpcDone := make(chan error, 1)
	go func() { grpcDone <- gs.Serve(lis) }()

	// Whichever ends first (the context, or a server that failed), both are stopped.
	var first error
	select {
	case <-ctx.Done():
	case first = <-rest:
		rest = nil
	case first = <-grpcDone:
		grpcDone = nil
	}
	gs.GracefulStop()
	if grpcDone != nil {
		if err := <-grpcDone; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			first = errors.Join(first, err)
		}
	}
	if rest != nil {
		cancel()
		first = errors.Join(first, <-rest)
	}
	return first
}

//docs:end serve

//docs:start main
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	lis, err := net.Listen("tcp", ":50051")
	if err != nil {
		return err
	}
	cfg, err := uvicorn.ParseFlags(args)
	if err != nil {
		return err
	}
	app := newApp()
	return serve(ctx, app, uvicorn.NewServer(app, cfg), lis)
}

//docs:end main
