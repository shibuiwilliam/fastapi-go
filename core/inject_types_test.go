package core

import (
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The input-struct compiler injects these six types by the package path and the
// name that internal/reflectx knows. If a type moves to another package (see
// docs/design/layout.md), reflectx's table must follow, or the field would be
// treated as an ordinary input (layout.md §3.5 T6).
func TestInjectedTypesAreRecognisedByReflectx(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		typ  reflect.Type
		want reflectx.InjectKind
	}{
		{"*Request", reflect.TypeFor[*Request](), reflectx.InjectRequest},
		{"*WebSocket", reflect.TypeFor[*WebSocket](), reflectx.InjectWebSocket},
		{"HTTPConnection", reflect.TypeFor[HTTPConnection](), reflectx.InjectHTTPConnection},
		{"*Response", reflect.TypeFor[*responses.Response](), reflectx.InjectResponse},
		{"*BackgroundTasks", reflect.TypeFor[*responses.BackgroundTasks](), reflectx.InjectBackgroundTasks},
		{"SecurityScopes", reflect.TypeFor[di.SecurityScopes](), reflectx.InjectSecurityScopes},
	}
	for _, c := range tests {
		if got := reflectx.DefaultInject(c.typ); got != c.want {
			t.Errorf("DefaultInject(%s) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMessageTypeNamesUseThePublicPackageName(t *testing.T) {
	t.Parallel()
	for typ, want := range map[reflect.Type]string{
		reflect.TypeFor[di.Cleanup]():                        "fastapi.Cleanup",
		reflect.TypeFor[*Request]():                          "*fastapi.Request",
		reflect.TypeFor[[]*datastructures.UploadFile]():      "[]*fastapi.UploadFile",
		reflect.TypeFor[map[string]datastructures.Headers](): "map[string]fastapi.Headers",
	} {
		if got := reflectx.TypeString(typ); got != want {
			t.Errorf("TypeString(%v) = %q, want %q", typ, got, want)
		}
	}
}
