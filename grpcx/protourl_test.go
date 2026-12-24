package grpcx_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

func get(t *testing.T, app *fastapi.App, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestProtoURLIndexAndFile(t *testing.T) {
	app, _ := newBuiltinApp(t, grpcx.ProtoURL("/proto"))

	rec := get(t, app, "/proto")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("index: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var index struct {
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &index); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"grpc/testing/test.proto", "grpc/testing/messages.proto", "grpc/testing/empty.proto", "reflection/grpc_testing/test.proto"} {
		if !slices.Contains(index.Files, want) {
			t.Errorf("index %v lacks %s", index.Files, want)
		}
	}
	if !slices.IsSorted(index.Files) {
		t.Errorf("index is not sorted: %v", index.Files)
	}
	for _, f := range index.Files {
		if strings.HasPrefix(f, "google/protobuf/") {
			t.Errorf("index lists the well-known file %s", f)
		}
	}

	rec = get(t, app, "/proto/reflection/grpc_testing/test.proto")
	if rec.Code != 200 {
		t.Fatalf("file: %d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	golden(t, "search.proto", rec.Body.String())

	if rec = get(t, app, "/proto/no/such.proto"); rec.Code != 404 {
		t.Errorf("unknown file: %d, want 404", rec.Code)
	}
}

func TestProtoURLIsNotInOpenAPI(t *testing.T) {
	app, _ := newBuiltinApp(t, grpcx.ProtoURL("/proto"))
	rec := get(t, app, "/openapi.json")
	if rec.Code != 200 {
		t.Fatalf("openapi: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "/proto") {
		t.Errorf("openapi.json mentions the proto routes: %s", rec.Body)
	}
}

func TestProtoURLOffByDefault(t *testing.T) {
	app, _ := newBuiltinApp(t)
	if rec := get(t, app, "/proto"); rec.Code != 404 {
		t.Errorf("/proto: %d, want 404", rec.Code)
	}
}

func TestProtoURLValidation(t *testing.T) {
	for _, bad := range []string{"proto", "/proto/{x}"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("ProtoURL(%q) did not panic", bad)
				}
			}()
			grpcx.ProtoURL(bad)
		}()
	}
	grpcx.ProtoURL("") // off
}

func TestProtoURLServesCodeFirstFiles(t *testing.T) {
	app := fastapi.New()
	srv := grpcx.Of(app, grpcx.ProtoURL("/api/proto"))
	grpcx.InstallBuiltinsForTest(srv)
	grpcx.SetCodeFirstForTest(srv, buildGreeter(t))
	srv.RegisterService(codeFirstServiceDesc(), struct{}{})

	rec := get(t, app, "/api/proto/cf/v1/cf.proto")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got, want := rec.Body.String(), buildGreeter(t).Files[0].Source(); got != want {
		t.Errorf("served source differs:\n%s\n--- want ---\n%s", got, want)
	}
}

func TestProtoFiles(t *testing.T) {
	app := fastapi.New()
	srv := grpcx.Of(app)
	grpcx.InstallBuiltinsForTest(srv)
	grpcx.SetCodeFirstForTest(srv, buildGreeter(t))
	srv.RegisterService(codeFirstServiceDesc(), struct{}{})
	rtRegister(srv)

	files, err := srv.ProtoFiles()
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
		if f.Source == "" {
			t.Errorf("%s has no source", f.Path)
		}
	}
	want := []string{"cf/v1/cf.proto", "reflection/grpc_testing/test.proto"}
	if !slices.Equal(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}

// A service of a proto2 file cannot be printed (the printer is proto3 only): it is left out,
// not an error.
func TestProtoFilesSkipsUnprintableFiles(t *testing.T) {
	app := fastapi.New()
	srv := grpcx.Of(app)
	grpcx.InstallBuiltinsForTest(srv)
	rtRegister(srv)
	srv.RegisterService(grpcDesc("grpc.testing.Proto2Dummy", "reflection/grpc_testing/proto2.proto"), struct{}{})
	files, err := srv.ProtoFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.Contains(f.Path, "proto2") {
			t.Errorf("proto2 file %s was listed", f.Path)
		}
	}
}
