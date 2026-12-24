package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type exportItem struct {
	Name string `json:"name"`
}

func exportApp(t *testing.T, opts ...AppOption) *App {
	t.Helper()
	a := New(append([]AppOption{Title("Export")}, opts...)...)
	Get(a, "/items", exportList)
	return a
}

func exportList(_ context.Context, _ struct{}) (exportItem, error) { return exportItem{Name: "x"}, nil }

// Export("openapi") writes the bytes of GET /openapi.json, also when the endpoint is off.
func TestExportOpenAPI(t *testing.T) {
	a := exportApp(t)
	var out bytes.Buffer
	if err := a.Export("openapi", &out); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if !bytes.Equal(out.Bytes(), rec.Body.Bytes()) {
		t.Errorf("export differs from /openapi.json:\n%s\n%s", out.Bytes(), rec.Body.Bytes())
	}

	off := exportApp(t, OpenAPIURL(""))
	out.Reset()
	if err := off.Export("openapi", &out); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc["openapi"] == nil {
		t.Errorf("export with the endpoint off = %q, %v", out.Bytes(), err)
	}
}

func TestExportErrors(t *testing.T) {
	a := exportApp(t)
	err := a.Export("nope", io.Discard)
	if err == nil || !strings.Contains(err.Error(), `"nope"`) || !strings.Contains(err.Error(), "openapi") {
		t.Errorf("unknown kind: err = %v", err)
	}
	// "openapi" is a known kind: a label is what is wrong, and the message says so.
	err = a.Export("openapi:x", io.Discard)
	if err == nil || strings.Contains(err.Error(), "unknown kind") || !strings.Contains(err.Error(), `"openapi"`) || !strings.Contains(err.Error(), "label") || !strings.Contains(err.Error(), `"x"`) {
		t.Errorf("openapi with a label: err = %v", err)
	}
	// A label on an unknown kind names the kind, not the whole spec.
	err = a.Export("nope:x", io.Discard)
	if err == nil || !strings.Contains(err.Error(), `unknown kind "nope"`) {
		t.Errorf("unknown kind with a label: err = %v", err)
	}
	bad := New()
	Get(bad, "/x", exportBad)
	if err := bad.Export("openapi", io.Discard); err == nil {
		t.Error("an app that does not build exported its document")
	}
}

// Extension packages add kinds; several with one kind are told apart by the label.
func TestExportRegisteredKinds(t *testing.T) {
	a := exportApp(t)
	AddExporter(a, "sdl", "/graphql", func(w io.Writer) error { _, err := io.WriteString(w, "type Query\n"); return err })
	var out bytes.Buffer
	if err := a.Export("sdl", &out); err != nil || out.String() != "type Query\n" {
		t.Fatalf("Export(sdl) = %q, %v", out.String(), err)
	}
	out.Reset()
	if err := a.Export("sdl:/graphql", &out); err != nil || out.String() != "type Query\n" {
		t.Fatalf("Export(sdl:/graphql) = %q, %v", out.String(), err)
	}

	AddExporter(a, "sdl", "/admin", func(w io.Writer) error { _, err := io.WriteString(w, "type Admin\n"); return err })
	err := a.Export("sdl", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "/graphql") || !strings.Contains(err.Error(), "/admin") {
		t.Errorf("ambiguous kind: err = %v", err)
	}
	out.Reset()
	if err := a.Export("sdl:/admin", &out); err != nil || out.String() != "type Admin\n" {
		t.Errorf("Export(sdl:/admin) = %q, %v", out.String(), err)
	}
	if err := a.Export("sdl:/none", io.Discard); err == nil {
		t.Error("unknown label accepted")
	}

	want := errors.New("boom")
	AddExporter(a, "proto", "", func(io.Writer) error { return want })
	if err := a.Export("proto", io.Discard); !errors.Is(err, want) {
		t.Errorf("exporter error = %v", err)
	}
	if got := a.ExportKinds(); strings.Join(got, ",") != "openapi,proto,sdl" {
		t.Errorf("ExportKinds = %v", got)
	}
}

func TestDebugFromEnvironment(t *testing.T) {
	t.Setenv("FASTAPI_GO_DEBUG", "1")
	if !New().Debug() {
		t.Error("FASTAPI_GO_DEBUG=1 did not turn debug on")
	}
	if New(Debug(false)).Debug() {
		t.Error("an explicit Debug(false) lost against the environment")
	}
	t.Setenv("FASTAPI_GO_DEBUG", "0")
	if New().Debug() {
		t.Error("FASTAPI_GO_DEBUG=0 turned debug on")
	}
	t.Setenv("FASTAPI_GO_DEBUG", "")
	if New().Debug() {
		t.Error("an empty FASTAPI_GO_DEBUG turned debug on")
	}
}

type exportBadIn struct {
	ID int `path:"id"`
}

func exportBad(_ context.Context, _ exportBadIn) (exportItem, error) { return exportItem{}, nil }

func exportExt(text string) *ExtInputs {
	x := NewExtInputs(ExtSpec{Prepare: func() ([]ExtEntry, error) { return nil, nil }})
	x.AddExport("sdl", func(w io.Writer) error { _, err := io.WriteString(w, text); return err })
	return x
}

// An extension that attaches its ExtInputs to routes (graphql) adds an exporter with
// AddExport: the label is the path of the first route that has it, with the include
// prefixes; several routes with the same ExtInputs are one exporter.
func TestExportFromExtInputs(t *testing.T) {
	a := New()
	x := exportExt("type Query\n")
	Get(a, "/gql", exportList, WithExtInputs(x), Name("get"))
	Post(a, "/gql", exportList, WithExtInputs(x), Name("post"))
	var out bytes.Buffer
	if err := a.Export("sdl", &out); err != nil || out.String() != "type Query\n" {
		t.Fatalf("Export(sdl) = %q, %v", out.String(), err)
	}

	r := NewRouter()
	Get(r, "/g", exportList, WithExtInputs(exportExt("type Admin\n")), Name("admin"))
	a.IncludeRouter(r, Prefix("/api"))
	err := a.Export("sdl", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "sdl:/gql") || !strings.Contains(err.Error(), "sdl:/api/g") {
		t.Fatalf("two mounts: err = %v", err)
	}
	out.Reset()
	if err := a.Export("sdl:/api/g", &out); err != nil || out.String() != "type Admin\n" {
		t.Errorf("Export(sdl:/api/g) = %q, %v", out.String(), err)
	}
}
