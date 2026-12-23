package reflectx_test

import (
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

func TestRootPkgMatchesModule(t *testing.T) {
	t.Parallel()
	if got := reflect.TypeFor[fastapi.SecurityScopes]().PkgPath(); got != reflectx.RootPkg {
		t.Errorf("RootPkg = %q, but fastapi.SecurityScopes lives in %q", reflectx.RootPkg, got)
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
