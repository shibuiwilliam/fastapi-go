package grpcx_test

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"google.golang.org/grpc"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	rtpb "google.golang.org/grpc/reflection/grpc_testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/*.proto")

// builtinKinds are the two transports, for the tests of the built-in services.
var builtinKinds = []struct {
	name string
	dial func(t testing.TB, app *fastapi.App) *grpc.ClientConn
}{
	{"same-port", func(t testing.TB, app *fastapi.App) *grpc.ClientConn { return grpcxtest.NewClient(t, app) }},
	{"dedicated-port", func(t testing.TB, app *fastapi.App) *grpc.ClientConn {
		return grpcxtest.NewNativeClient(t, app, nil)
	}},
}

type searchServer struct {
	rtpb.UnimplementedSearchServiceServer
}

// newBuiltinApp makes an App with the options, a standard-mode TestService and the
// SearchService, and installs what the options ask for.
func newBuiltinApp(t testing.TB, opts ...grpcx.ServerOption) (*fastapi.App, *grpcx.Server) {
	t.Helper()
	app := fastapi.New()
	srv := grpcx.Of(app, opts...)
	grpcx.InstallBuiltinsForTest(srv)
	testpb.RegisterTestServiceServer(srv, &testServer{})
	rtpb.RegisterSearchServiceServer(srv, &searchServer{})
	return app, srv
}

// Code-first test service: items.v1.Greeter, built with protogen.

type greetIn struct {
	Name string `pb:"1"`
}

type greetOut struct {
	Message string   `pb:"1"`
	Tags    []string `pb:"2"`
}

func greeterDef() protogen.ServiceDef {
	return protogen.ServiceDef{
		FullName:    "cf.v1.Greeter",
		Description: "Greets people.",
		Methods: []protogen.MethodDef{
			{Name: "Greet", In: reflect.TypeFor[greetIn](), Out: reflect.TypeFor[greetOut](), Description: "Say hello."},
			{Name: "Watch", In: reflect.TypeFor[greetIn](), Out: reflect.TypeFor[greetOut](), ServerStream: true},
		},
	}
}

func buildGreeter(t testing.TB) *protogen.Result {
	t.Helper()
	res, err := protogen.Build([]protogen.ServiceDef{greeterDef()})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// codeFirstServiceDesc is the grpc.ServiceDesc of a method-less stand-in for a code-first
// service: the registration that P11-05 does for the services of protogen.
func codeFirstServiceDesc() *grpc.ServiceDesc {
	return &grpc.ServiceDesc{ServiceName: "cf.v1.Greeter", HandlerType: (*any)(nil), Metadata: "cf/v1/cf.proto"}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs (run with -update to accept):\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// grpcxNewClient serves app on the same port and dials it.
func grpcxNewClient(t testing.TB, app *fastapi.App) *grpc.ClientConn {
	t.Helper()
	return grpcxtest.NewClient(t, app)
}

func rtRegister(s *grpcx.Server) { rtpb.RegisterSearchServiceServer(s, &searchServer{}) }

// grpcDesc returns a method-less ServiceDesc: a service that exists only for its name and file.
func grpcDesc(name, meta string) *grpc.ServiceDesc {
	return &grpc.ServiceDesc{ServiceName: name, HandlerType: (*any)(nil), Metadata: meta}
}
