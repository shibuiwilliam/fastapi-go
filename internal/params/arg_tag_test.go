package params

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// The arg tag (docs/design/graphql.md §8.2.6, P10-12). A field with arg and no source tag
// is an argument of a GraphQL resolver or a gRPC method. DependantOf accepts it (the
// extension bridge solves such input structs); it is not a REST parameter, the binder
// never touches it, and ArgFieldsError is how a caller where an argument has no meaning
// (a REST route, a provider, a struct dependency) rejects it.

type argIn struct {
	ID    int    `arg:"id" ge:"1"`
	Name  string `arg:"name" max_length:"10"`
	Token string `header:"x-token"`
	Both  int    `query:"both" arg:"b" ge:"0"`
}

func TestDependantOfAcceptsArgFields(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[argIn]())
	if err != nil {
		t.Fatalf("DependantOf: %v", err)
	}
	if err := dep.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	// Only the fields without a source tag are arguments; Both is a REST parameter.
	if len(dep.ArgFields) != 2 || dep.ArgFields[0].GoName != "ID" || dep.ArgFields[1].GoName != "Name" {
		t.Errorf("ArgFields = %+v", dep.ArgFields)
	}
	if len(dep.Query) != 1 || len(dep.Header) != 1 {
		t.Errorf("Query = %d, Header = %d", len(dep.Query), len(dep.Header))
	}
}

func TestArgFieldsErrorNamesEveryField(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[argIn]())
	if err != nil {
		t.Fatal(err)
	}
	err = dep.ArgFieldsError()
	if err == nil {
		t.Fatal("ArgFieldsError = nil")
	}
	msg := err.Error()
	for _, want := range []string{"argIn.ID", `arg:"id"`, "argIn.Name", `arg:"name"`, "only valid in GraphQL and gRPC inputs"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not contain %q", msg, want)
		}
	}
	if n := len(FlattenErrors(nil, err)); n != 2 {
		t.Errorf("%d errors, want one per field", n)
	}

	type plain struct {
		Q int `query:"q" arg:"q"`
	}
	d2, err := DependantOf(reflect.TypeFor[plain]())
	if err != nil {
		t.Fatal(err)
	}
	if err := d2.ArgFieldsError(); err != nil {
		t.Errorf("an arg tag next to a source tag is fine in REST: %v", err)
	}
}

// The binder never reads or reports an argument field, with or without SkipArgs.
func TestBinderIgnoresArgFields(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[argIn]())
	if err != nil {
		t.Fatal(err)
	}
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	req := skipRequest(http.Header{"X-Token": {"abc"}})
	for _, skip := range []bool{false, true} {
		res := BindInputWith(req, dep, nil, BindOptions{SkipArgs: skip})
		// Both is a required query parameter: reported without SkipArgs only.
		if skip && len(res.Errs) != 0 {
			t.Errorf("SkipArgs: %+v", res.Errs)
		}
		if !skip && len(res.Errs) != 1 {
			t.Errorf("without SkipArgs: %+v", res.Errs)
		}
		in := res.In.Interface().(argIn)
		if in.ID != 0 || in.Name != "" || in.Token != "abc" {
			t.Errorf("skip=%v: %+v", skip, in)
		}
	}
}
