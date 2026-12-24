package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/shibuiwilliam/fastapi-go/examples/grpc-standard/greeterpb"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// The dedicated-port server answers the generated client.
func TestSayHelloOnTheDedicatedPort(t *testing.T) {
	conn := grpcxtest.NewNativeClient(t, newApp(), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reply, err := greeterpb.NewGreeterClient(conn).SayHello(ctx, &greeterpb.HelloRequest{Name: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if reply.GetMessage() != "Hello, Ada!" {
		t.Errorf("message = %q", reply.GetMessage())
	}
}

func TestRESTRoute(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/").AssertStatus(200).AssertJSON(`{"message": "Hello World"}`)
}

// serve: REST on the HTTP port, gRPC on the other, and both stop with the context.
func TestServe(t *testing.T) {
	app := newApp()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := uvicorn.DefaultConfig()
	cfg.Host, cfg.Port, cfg.EphemeralPort = "127.0.0.1", 0, true
	srv := uvicorn.NewServer(app, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, app, srv, lis) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("serve did not return")
		}
	}()
	if err := srv.WaitStarted(ctx); err != nil {
		t.Fatal(err)
	}

	// REST on the HTTP port
	res, err := http.Get("http://" + srv.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Errorf("REST status = %d", res.StatusCode)
	}

	// gRPC on its own port (a plain grpc-go client)
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	cctx, ccancel := context.WithTimeout(ctx, 10*time.Second)
	defer ccancel()
	reply, err := greeterpb.NewGreeterClient(conn).SayHello(cctx, &greeterpb.HelloRequest{Name: "Grace"})
	if err != nil {
		t.Fatal(err)
	}
	if reply.GetMessage() != "Hello, Grace!" {
		t.Errorf("message = %q", reply.GetMessage())
	}

	// the HTTP port does not speak gRPC (SamePort(false)): the route does not exist
	req, _ := http.NewRequest("POST", "http://"+srv.Addr().String()+"/greeter.v1.Greeter/SayHello", nil)
	req.Header.Set("Content-Type", "application/grpc")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 404 && res.StatusCode != 405 {
		t.Errorf("gRPC on the HTTP port: status %d", res.StatusCode)
	}
}
