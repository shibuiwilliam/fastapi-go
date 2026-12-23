package core

import (
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The analysis of an input struct lives in internal/params (params_test.go there).
// The tests here need the types of this package (*Request, *WebSocket,
// HTTPConnection), which that package cannot import.

type ppItem struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

// dependantOfT analyses T and fails the test on errors.
func dependantOfT[T any](t *testing.T) *params.Dependant {
	t.Helper()
	d, err := params.DependantOf(reflect.TypeFor[T]())
	if err != nil {
		t.Fatalf("DependantOf(%v): %v", reflect.TypeFor[T](), err)
	}
	return d
}

type ppInject struct {
	R    *Request
	WS   *WebSocket
	C    HTTPConnection
	Resp *responses.Response
	BG   *responses.BackgroundTasks
	S    di.SecurityScopes
	Q    string `query:"q"`
}

func TestAnalyzeInjection(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppInject](t)
	want := []struct {
		goName string
		kind   reflectx.InjectKind
	}{
		{"R", reflectx.InjectRequest},
		{"WS", reflectx.InjectWebSocket},
		{"C", reflectx.InjectHTTPConnection},
		{"Resp", reflectx.InjectResponse},
		{"BG", reflectx.InjectBackgroundTasks},
		{"S", reflectx.InjectSecurityScopes},
	}
	if len(d.Injects) != len(want) {
		t.Fatalf("injects = %d, want %d", len(d.Injects), len(want))
	}
	for i, w := range want {
		if d.Injects[i].GoName != w.goName || d.Injects[i].Kind != w.kind {
			t.Errorf("injects[%d] = %s/%v, want %s/%v", i, d.Injects[i].GoName, d.Injects[i].Kind, w.goName, w.kind)
		}
	}
	if len(d.Query) != 1 {
		t.Errorf("query = %d, want 1: injected fields are not parameters", len(d.Query))
	}
}
