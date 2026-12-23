package core

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The security part of the generated document (P6-01 and P4-02): the `security` of every
// operation and components.securitySchemes of App.OpenAPIJSON are compared with what
// FastAPI 0.168.4 wrote for the same 15 dependency shapes
// (testdata/security_graph_golden.json, see security_graph_golden_test.go).

func oaParse(t *testing.T, b []byte) *jsonx.Object {
	t.Helper()
	v, err := jsonx.ParseOrdered(b)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Object)
}

func oaObjectAt(t *testing.T, o *jsonx.Object, keys ...string) *jsonx.Object {
	t.Helper()
	for _, k := range keys {
		v, ok := o.Get(k)
		if !ok {
			t.Fatalf("no %q (path %v)", k, keys)
		}
		o = v.(*jsonx.Object)
	}
	return o
}

func checkSecurityDocument(t *testing.T, a *App) {
	t.Helper()
	d := sgLoad(t)
	b, err := a.OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	doc := oaParse(t, b)
	paths := oaObjectAt(t, doc, "paths")
	if got := slices.Collect(paths.Keys()); !slices.Equal(got, d.PathOrder) {
		t.Fatalf("paths = %v, want %v", got, d.PathOrder)
	}
	for _, path := range d.PathOrder {
		op := oaObjectAt(t, doc, "paths", path, "get")
		var got []map[string][]string
		if v, ok := op.Get("security"); ok {
			raw, _ := json.Marshal(v)
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
		}
		if want := d.Operations[path]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: security = %v, FastAPI %v", path, got, want)
		}
	}
	ss := oaObjectAt(t, doc, "components", "securitySchemes")
	if got := slices.Collect(ss.Keys()); !slices.Equal(got, d.SchemeOrder) {
		t.Errorf("securitySchemes order = %v, FastAPI %v", got, d.SchemeOrder)
	}
	for name, v := range ss.All() {
		got, _ := json.Marshal(v)
		if string(got) != d.Schemes[name] {
			t.Errorf("securitySchemes.%s = %s, FastAPI %s", name, got, d.Schemes[name])
		}
	}
}

func TestOpenAPISecurityGolden(t *testing.T) {
	t.Parallel()
	checkSecurityDocument(t, sgApp())
}

// The document ignores the overrides, whenever they are set.
func TestOpenAPISecurityIgnoresOverrides(t *testing.T) {
	t.Parallel()
	a := sgApp()
	OverrideValue[sg1](a, "fake")
	Override[sgAX](a, func(context.Context, struct{}) (sgAX, error) { return "fake", nil })
	checkSecurityDocument(t, a)
}
