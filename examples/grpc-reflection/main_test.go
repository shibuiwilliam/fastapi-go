package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

func listServices(t *testing.T, conn *grpc.ClientConn) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{ListServices: "*"},
	}); err != nil {
		t.Fatal(err)
	}
	resp, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.CloseSend()
	var names []string
	for _, s := range resp.GetListServicesResponse().GetService() {
		names = append(names, s.GetName())
	}
	return names
}

// grpcurl list: the services that the server has, from the server.
func TestReflectionListsTheServices(t *testing.T) {
	app, _ := newApp()
	got := listServices(t, grpcxtest.NewClient(t, app))
	for _, want := range []string{"hello.v1.Greeter", "grpc.health.v1.Health", "grpc.reflection.v1.ServerReflection"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q is not listed: %v", want, got)
		}
	}
}

// grpcurl describe: the file of the service, with the comments of the Go declarations.
func TestReflectionDescribesTheService(t *testing.T) {
	app, _ := newApp()
	conn := grpcxtest.NewClient(t, app)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: "hello.v1.Greeter"},
	})
	resp, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(resp.GetFileDescriptorResponse().GetFileDescriptorProto()); n == 0 {
		t.Fatalf("no file: %v", resp)
	}
}

// The standard health service: SERVING at the start, and what the application sets after.
func TestHealth(t *testing.T) {
	for name, dial := range map[string]func(t *testing.T) (*grpc.ClientConn, func(string, grpc_health_v1.HealthCheckResponse_ServingStatus)){
		"same-port": func(t *testing.T) (*grpc.ClientConn, func(string, grpc_health_v1.HealthCheckResponse_ServingStatus)) {
			app, srv := newApp()
			return grpcxtest.NewClient(t, app), srv.Health().SetServingStatus
		},
		"dedicated-port": func(t *testing.T) (*grpc.ClientConn, func(string, grpc_health_v1.HealthCheckResponse_ServingStatus)) {
			app, srv := newApp()
			return grpcxtest.NewNativeClient(t, app, nil), srv.Health().SetServingStatus
		},
	} {
		t.Run(name, func(t *testing.T) {
			conn, set := dial(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			client := grpc_health_v1.NewHealthClient(conn)
			check := func(service string) grpc_health_v1.HealthCheckResponse_ServingStatus {
				t.Helper()
				r, err := client.Check(ctx, &grpc_health_v1.HealthCheckRequest{Service: service})
				if err != nil {
					t.Fatal(err)
				}
				return r.GetStatus()
			}
			if got := check(""); got != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Errorf("server: %v", got)
			}
			if got := check("hello.v1.Greeter"); got != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Errorf("service: %v", got)
			}
			set("hello.v1.Greeter", grpc_health_v1.HealthCheckResponse_NOT_SERVING)
			if got := check("hello.v1.Greeter"); got != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
				t.Errorf("service after SetServingStatus: %v", got)
			}
		})
	}
}

// ProtoURL: the .proto files on the HTTP port.
func TestProtoFilesOverHTTP(t *testing.T) {
	app, _ := newApp()
	c := fastapitest.New(t, app)

	var index struct {
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(c.Get("/protos").AssertStatus(200).Body, &index); err != nil {
		t.Fatal(err)
	}
	if len(index.Files) != 1 {
		t.Fatalf("files = %v", index.Files)
	}
	text := c.Get("/protos/" + index.Files[0]).AssertStatus(200).Body
	for _, want := range []string{"service Greeter {", "// Greets one person.", "rpc SayHello(SayHelloRequest) returns (HelloReply);"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the file has no %q:\n%s", want, text)
		}
	}
	c.Get("/protos/nope.proto").AssertStatus(404)
}
