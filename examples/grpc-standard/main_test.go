package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/shibuiwilliam/fastapi-go/examples/grpc-standard/greeterpb"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

func TestRESTRouteIsServedNextToGRPC(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/").AssertStatus(200).AssertJSON(`{"message": "Hello World"}`)
}

// The generated client talks to the service on the port of the App.
func TestSayHello(t *testing.T) {
	conn := grpcxtest.NewClient(t, newApp())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := greeterpb.NewGreeterClient(conn)

	reply, err := client.SayHello(ctx, &greeterpb.HelloRequest{Name: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if reply.GetMessage() != "Hello, Ada!" {
		t.Errorf("message = %q", reply.GetMessage())
	}
}

func TestSayHelloMany(t *testing.T) {
	conn := grpcxtest.NewClient(t, newApp())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := greeterpb.NewGreeterClient(conn).SayHelloMany(ctx, &greeterpb.HelloManyRequest{Name: "Ada", Count: 3})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for {
		reply, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, reply.GetMessage())
	}
	want := []string{"Hello, Ada! (1)", "Hello, Ada! (2)", "Hello, Ada! (3)"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("messages = %q", got)
	}
}

// A method that the service does not implement answers Unimplemented, as in grpc-go.
func TestUnknownMethod(t *testing.T) {
	conn := grpcxtest.NewClient(t, newApp())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := conn.Invoke(ctx, "/greeter.v1.Greeter/Nope", &greeterpb.HelloRequest{}, &greeterpb.HelloReply{})
	if st, _ := status.FromError(err); st.Code() != codes.Unimplemented {
		t.Errorf("error = %v", err)
	}
}

// A gRPC request is not an HTTP request for the REST router: a plain GET of the method path
// is a 404 or 405 of the App, not a crash.
func TestPlainHTTPRequestToTheMethod(t *testing.T) {
	r := fastapitest.New(t, newApp()).Get("/greeter.v1.Greeter/SayHello")
	if r.StatusCode != http.StatusNotFound && r.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d", r.StatusCode)
	}
}
