package reflectx_test

import (
	"context"
	"reflect"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// These tests use the real types of the root and schema packages (from an
// external test package, so a future import of reflectx by fastapi cannot
// create a cycle). If a type is renamed or moved, DefaultInject / DefaultIsOpt
// stop recognising it and these tests fail.

// The root package re-exports its types as aliases, so reflect reports the
// implementation package. If a type moves (layout.md S2), the table of
// injection packages in reflectx must follow, and this test fails until it does
// (layout.md §3.5 T6).
func TestInjectTypesLiveInImplementationPackage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		typ reflect.Type
		pkg string
	}{
		"Request":         {reflect.TypeFor[fastapi.Request](), reflectx.CorePkg},
		"WebSocket":       {reflect.TypeFor[fastapi.WebSocket](), reflectx.CorePkg},
		"HTTPConnection":  {reflect.TypeFor[fastapi.HTTPConnection](), reflectx.CorePkg},
		"Response":        {reflect.TypeFor[fastapi.Response](), reflectx.CorePkg + "/responses"},
		"BackgroundTasks": {reflect.TypeFor[fastapi.BackgroundTasks](), reflectx.CorePkg + "/responses"},
		"SecurityScopes":  {reflect.TypeFor[fastapi.SecurityScopes](), reflectx.CorePkg + "/di"},
	} {
		if c.typ.Name() != name {
			t.Errorf("fastapi.%s is the type %q", name, c.typ.Name())
		}
		if got := c.typ.PkgPath(); got != c.pkg {
			t.Errorf("fastapi.%s lives in %q, but reflectx expects %q", name, got, c.pkg)
		}
	}
	if reflectx.CorePkg != reflectx.RootPkg+"/core" {
		t.Errorf("CorePkg = %q", reflectx.CorePkg)
	}
}

func TestTypeStringRealTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  reflect.Type
		want string
	}{
		{reflect.TypeFor[fastapi.Cleanup](), "fastapi.Cleanup"},
		{reflect.TypeFor[fastapi.Headers](), "fastapi.Headers"},
		{reflect.TypeFor[*fastapi.BackgroundTasks](), "*fastapi.BackgroundTasks"},
		{reflect.TypeFor[fastapi.HTTPException](), "fastapi.HTTPException"},
		{reflect.TypeFor[map[string]fastapi.URL](), "map[string]fastapi.URL"},
		{reflect.TypeFor[*fastapi.Request](), "*fastapi.Request"},
		{reflect.TypeFor[fastapi.HTTPConnection](), "fastapi.HTTPConnection"},
		{reflect.TypeFor[[]*fastapi.UploadFile](), "[]*fastapi.UploadFile"},
		{reflect.TypeFor[schema.Opt[int]](), "schema.Opt[int]"},
		{reflect.TypeFor[func(context.Context, *fastapi.Request) error](), "func(context.Context, *fastapi.Request) error"},
	}
	for _, c := range tests {
		if got := reflectx.TypeString(c.typ); got != c.want {
			t.Errorf("TypeString(%v) = %q, want %q", c.typ, got, c.want)
		}
	}
}

func TestDefaultInjectRealTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		typ  reflect.Type
		want reflectx.InjectKind
	}{
		{"*Request", reflect.TypeFor[*fastapi.Request](), reflectx.InjectRequest},
		{"Request value", reflect.TypeFor[fastapi.Request](), reflectx.InjectNone},
		{"*WebSocket", reflect.TypeFor[*fastapi.WebSocket](), reflectx.InjectWebSocket},
		{"HTTPConnection", reflect.TypeFor[fastapi.HTTPConnection](), reflectx.InjectHTTPConnection},
		{"*Response", reflect.TypeFor[*fastapi.Response](), reflectx.InjectResponse},
		{"*BackgroundTasks", reflect.TypeFor[*fastapi.BackgroundTasks](), reflectx.InjectBackgroundTasks},
		{"SecurityScopes", reflect.TypeFor[fastapi.SecurityScopes](), reflectx.InjectSecurityScopes},
		{"*SecurityScopes", reflect.TypeFor[*fastapi.SecurityScopes](), reflectx.InjectNone},
		{"string", reflect.TypeFor[string](), reflectx.InjectNone},
	}
	for _, c := range tests {
		if got := reflectx.DefaultInject(c.typ); got != c.want {
			t.Errorf("DefaultInject(%s) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDefaultIsOptRealTypes(t *testing.T) {
	t.Parallel()
	if !reflectx.DefaultIsOpt(reflect.TypeFor[schema.Opt[int]]()) ||
		!reflectx.DefaultIsOpt(reflect.TypeFor[schema.Opt[string]]()) ||
		!reflectx.DefaultIsOpt(reflect.TypeFor[schema.Opt[[]string]]()) {
		t.Error("schema.Opt[T] not recognised")
	}
	if reflectx.DefaultIsOpt(reflect.TypeFor[*schema.Opt[int]]()) || reflectx.DefaultIsOpt(reflect.TypeFor[int]()) {
		t.Error("non-Opt recognised")
	}
}

func TestPlanWithRealTypes(t *testing.T) {
	t.Parallel()
	type in struct {
		ID    int                `path:"id"`
		Q     schema.Opt[string] `query:"q"`
		Req   *fastapi.Request
		Resp  *fastapi.Response
		WS    *fastapi.WebSocket
		BG    *fastapi.BackgroundTasks
		Sc    fastapi.SecurityScopes
		Conn  fastapi.HTTPConnection
		Other string
	}
	p, err := reflectx.PlanOf(reflect.TypeFor[in]())
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]reflectx.InjectKind{}
	var q *reflectx.Field
	for i := range p.Fields {
		f := &p.Fields[i]
		kinds[f.GoName] = f.Inject
		if f.GoName == "Q" {
			q = f
		}
	}
	want := map[string]reflectx.InjectKind{
		"ID": reflectx.InjectNone, "Q": reflectx.InjectNone,
		"Req": reflectx.InjectRequest, "Resp": reflectx.InjectResponse, "WS": reflectx.InjectWebSocket,
		"BG": reflectx.InjectBackgroundTasks, "Sc": reflectx.InjectSecurityScopes, "Conn": reflectx.InjectHTTPConnection,
	}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("fields = %v, want %v", kinds, want)
	}
	if q == nil || !q.IsOpt || q.IsModel || q.Required {
		t.Errorf("Q = %+v", q)
	}
}
