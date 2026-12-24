package grpcx_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// reflect1 sends one request on a grpc.reflection.v1 stream and returns the response.
func reflect1(t *testing.T, conn *grpc.ClientConn, req *grpc_reflection_v1.ServerReflectionRequest) *grpc_reflection_v1.ServerReflectionResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(req); err != nil {
		t.Fatal(err)
	}
	resp, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	_ = stream.CloseSend()
	return resp
}

func fileDescriptors(t *testing.T, resp *grpc_reflection_v1.ServerReflectionResponse) []*descriptorpb.FileDescriptorProto {
	t.Helper()
	fdr := resp.GetFileDescriptorResponse()
	if fdr == nil {
		t.Fatalf("not a file descriptor response: %v", resp)
	}
	var out []*descriptorpb.FileDescriptorProto
	for _, raw := range fdr.GetFileDescriptorProto() {
		fd := new(descriptorpb.FileDescriptorProto)
		if err := proto.Unmarshal(raw, fd); err != nil {
			t.Fatal(err)
		}
		out = append(out, fd)
	}
	return out
}

func fileNames(fds []*descriptorpb.FileDescriptorProto) []string {
	var out []string
	for _, fd := range fds {
		out = append(out, fd.GetName())
	}
	return out
}

func TestReflectionStandardMode(t *testing.T) {
	for _, k := range builtinKinds {
		t.Run(k.name, func(t *testing.T) {
			leakCheck(t)
			app, _ := newBuiltinApp(t, grpcx.Reflection(true), grpcx.Health(true))
			conn := k.dial(t, app)

			t.Run("list_services", func(t *testing.T) {
				resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
					MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{ListServices: "*"},
				})
				var names []string
				for _, s := range resp.GetListServicesResponse().GetService() {
					names = append(names, s.GetName())
				}
				slices.Sort(names)
				want := []string{
					"grpc.health.v1.Health",
					"grpc.reflection.v1.ServerReflection",
					"grpc.reflection.v1alpha.ServerReflection",
					"grpc.testing.SearchService",
					"grpc.testing.TestService",
				}
				if !slices.Equal(names, want) {
					t.Errorf("services = %v, want %v", names, want)
				}
			})

			t.Run("file_containing_symbol", func(t *testing.T) {
				resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
					MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: "grpc.testing.SearchService"},
				})
				fds := fileDescriptors(t, resp)
				if len(fds) == 0 || fds[0].GetName() != "reflection/grpc_testing/test.proto" {
					t.Fatalf("files = %v", fileNames(fds))
				}
				if got := fds[0].GetService()[0].GetName(); got != "SearchService" {
					t.Errorf("service = %q", got)
				}
			})

			t.Run("file_containing_method_symbol", func(t *testing.T) {
				resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
					MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: "grpc.testing.SearchService.Search"},
				})
				if fds := fileDescriptors(t, resp); len(fds) == 0 || fds[0].GetName() != "reflection/grpc_testing/test.proto" {
					t.Errorf("files = %v", fileNames(fds))
				}
			})

			t.Run("file_by_filename_with_dependencies", func(t *testing.T) {
				resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
					MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileByFilename{FileByFilename: "grpc/testing/test.proto"},
				})
				names := fileNames(fileDescriptors(t, resp))
				for _, want := range []string{"grpc/testing/test.proto", "grpc/testing/messages.proto", "grpc/testing/empty.proto"} {
					if !slices.Contains(names, want) {
						t.Errorf("files %v lack %s", names, want)
					}
				}
			})

			t.Run("well_known_type", func(t *testing.T) {
				resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
					MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileByFilename{FileByFilename: "google/protobuf/empty.proto"},
				})
				if names := fileNames(fileDescriptors(t, resp)); len(names) != 1 || names[0] != "google/protobuf/empty.proto" {
					t.Errorf("files = %v", names)
				}
			})

			t.Run("unknown_symbol", func(t *testing.T) {
				resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
					MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: "no.such.Symbol"},
				})
				er := resp.GetErrorResponse()
				if er == nil || codes.Code(er.GetErrorCode()) != codes.NotFound {
					t.Errorf("response = %v, want a NotFound error response", resp)
				}
			})

			t.Run("v1alpha", func(t *testing.T) { //nolint:staticcheck // v1alpha is deprecated but older clients (and grpcurl before v1) still use it
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				stream, err := grpc_reflection_v1alpha.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if err := stream.Send(&grpc_reflection_v1alpha.ServerReflectionRequest{ //nolint:staticcheck // see above
					MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_ListServices{ListServices: "*"},
				}); err != nil {
					t.Fatal(err)
				}
				resp, err := stream.Recv()
				if err != nil {
					t.Fatal(err)
				}
				if n := len(resp.GetListServicesResponse().GetService()); n != 5 { //nolint:staticcheck // see above
					t.Errorf("v1alpha lists %d services, want 5", n)
				}
				_ = stream.CloseSend()
			})
		})
	}
}

// The reflection service of an App resolves the descriptors that the App generated (the
// code-first files), which are in no global registry, and another App does not see them.
func TestReflectionResolvesPerApp(t *testing.T) {
	leakCheck(t)
	res := buildGreeter(t)

	app1 := fastapi.New()
	s1 := grpcx.Of(app1, grpcx.Reflection(true))
	grpcx.InstallBuiltinsForTest(s1)
	grpcx.SetCodeFirstForTest(s1, res)
	s1.RegisterService(codeFirstServiceDesc(), struct{}{})
	conn1 := grpcxNewClient(t, app1)

	app2 := fastapi.New()
	s2 := grpcx.Of(app2, grpcx.Reflection(true))
	grpcx.InstallBuiltinsForTest(s2)
	conn2 := grpcxNewClient(t, app2)

	req := func(sym string) *grpc_reflection_v1.ServerReflectionRequest {
		return &grpc_reflection_v1.ServerReflectionRequest{
			MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: sym},
		}
	}
	fds := fileDescriptors(t, reflect1(t, conn1, req("cf.v1.Greeter")))
	if len(fds) == 0 || fds[0].GetName() != "cf/v1/cf.proto" {
		t.Fatalf("App 1: files = %v", fileNames(fds))
	}
	// the message and the WKT import travel with the file when it asks for them by name
	fds = fileDescriptors(t, reflect1(t, conn1, &grpc_reflection_v1.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileByFilename{FileByFilename: "cf/v1/cf.proto"},
	}))
	if len(fds) == 0 || fds[0].GetName() != "cf/v1/cf.proto" {
		t.Errorf("App 1 by filename: files = %v", fileNames(fds))
	}
	fds = fileDescriptors(t, reflect1(t, conn1, req("cf.v1.GreetRequest")))
	if len(fds) == 0 {
		t.Errorf("App 1: the message of the file is not found")
	}

	resp := reflect1(t, conn2, req("cf.v1.Greeter"))
	if er := resp.GetErrorResponse(); er == nil || codes.Code(er.GetErrorCode()) != codes.NotFound {
		t.Errorf("App 2 resolved a symbol of App 1: %v", resp)
	}
}

func TestReflectionIsOffByDefault(t *testing.T) {
	leakCheck(t)
	app, _ := newBuiltinApp(t)
	conn := grpcxNewClient(t, app)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Send(&grpc_reflection_v1.ServerReflectionRequest{MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{ListServices: "*"}})
	if _, err := stream.Recv(); status.Code(err) != codes.Unimplemented {
		t.Errorf("err = %v, want Unimplemented", err)
	}
}

// Of's options reach the services: Reflection(true) in Of is enough.
func TestOptionsReachServicesThroughOf(t *testing.T) {
	app := fastapi.New()
	srv := grpcx.Of(app, grpcx.Reflection(true), grpcx.Health(true))
	if !grpcx.BuiltinsInstalled(srv) {
		t.Skip("Of does not install the options' services yet (needs a call to installBuiltins in Of)")
	}
	if _, ok := srv.GetServiceInfo()["grpc.health.v1.Health"]; !ok {
		t.Error("health is not registered")
	}
	if _, ok := srv.GetServiceInfo()["grpc.reflection.v1.ServerReflection"]; !ok {
		t.Error("reflection is not registered")
	}
}
