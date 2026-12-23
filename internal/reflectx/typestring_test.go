package reflectx

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

// userType lives in internal/reflectx, so it is spelled like a framework type.
type userType struct{}

func TestTypeString(t *testing.T) {
	t.Parallel()
	// Field and Plan live in internal/reflectx, a framework package, so they are
	// spelled like the public fastapi names; everything else keeps reflect's form.
	tests := []struct {
		typ  reflect.Type
		want string
	}{
		{reflect.TypeFor[Field](), "fastapi.Field"},
		{reflect.TypeFor[*Field](), "*fastapi.Field"},
		{reflect.TypeFor[[]*Field](), "[]*fastapi.Field"},
		{reflect.TypeFor[[3]Field](), "[3]fastapi.Field"},
		{reflect.TypeFor[map[string][]Field](), "map[string][]fastapi.Field"},
		{reflect.TypeFor[func(context.Context, *Field) (Field, error)](), "func(context.Context, *fastapi.Field) (fastapi.Field, error)"},
		{reflect.TypeFor[func(...Field)](), "func(...fastapi.Field)"},
		{reflect.TypeFor[func() error](), "func() error"},
		{reflect.TypeFor[string](), "string"},
		{reflect.TypeFor[error](), "error"},
		{reflect.TypeFor[[]byte](), "[]uint8"},
		{reflect.TypeFor[time.Time](), "time.Time"},
		{reflect.TypeFor[*time.Time](), "*time.Time"},
		{reflect.TypeFor[userType](), "fastapi.userType"}, // defined in a framework package
		{reflect.TypeFor[strings.Builder](), "strings.Builder"},
		{reflect.TypeFor[struct{ A int }](), "struct { A int }"},
		{reflect.TypeFor[any](), "interface {}"},
		{nil, "<nil>"},
	}
	for _, c := range tests {
		if got := TypeString(c.typ); got != c.want {
			t.Errorf("TypeString(%v) = %q, want %q", c.typ, got, c.want)
		}
	}
}

func TestIsFrameworkPkg(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		RootPkg + "/core":                  true,
		RootPkg + "/core/responses":        true,
		RootPkg + "/internal/params":       true,
		RootPkg:                            false,
		RootPkg + "/corex":                 false,
		RootPkg + "/schema":                false,
		RootPkg + "/security":              false,
		"github.com/someone/else/core":     false,
		"github.com/someone/else/internal": false,
		"":                                 false,
	} {
		if got := isFrameworkPkg(path); got != want {
			t.Errorf("isFrameworkPkg(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestInjectPkgTable(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"Request":         CorePkg,
		"WebSocket":       CorePkg,
		"HTTPConnection":  CorePkg,
		"Response":        CorePkg + "/responses",
		"BackgroundTasks": CorePkg + "/responses",
		"SecurityScopes":  CorePkg + "/di",
	} {
		if got := injectPkg(name); got != want {
			t.Errorf("injectPkg(%q) = %q, want %q", name, got, want)
		}
	}
	if got := injectPkg("Other"); got != "" {
		t.Errorf("injectPkg(Other) = %q", got)
	}
}
