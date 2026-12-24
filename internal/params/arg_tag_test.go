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

type pbIn struct {
	ID    int    `pb:"1" ge:"1"`
	Name  string `pb:"2" max_length:"10"`
	Both  int    `arg:"b" pb:"3" ge:"0"`
	Token string `header:"x-token"`
	Skip  int    `pb:"-"`
}

// pb is an argument tag like arg (P11-11): DependantOf accepts the fields, the binder
// ignores them, and ArgFieldsError rejects them where an argument has no meaning, naming the
// pb tag.
func TestPBFieldsAreArguments(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[pbIn]())
	if err != nil {
		t.Fatalf("DependantOf: %v", err)
	}
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	if len(dep.ArgFields) != 3 || len(dep.Header) != 1 {
		t.Fatalf("ArgFields = %+v, Header = %d", dep.ArgFields, len(dep.Header))
	}
	err = dep.ArgFieldsError()
	if err == nil {
		t.Fatal("ArgFieldsError = nil")
	}
	msg := err.Error()
	for _, want := range []string{
		`pbIn.ID (pb:"1")`, `pbIn.Name (pb:"2")`, `pbIn.Both (arg:"b" pb:"3")`,
		"the pb tag is only valid in GraphQL and gRPC inputs", "the arg and pb tags are only valid in GraphQL and gRPC inputs",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not contain %q", msg, want)
		}
	}
	if n := len(FlattenErrors(nil, err)); n != 3 {
		t.Errorf("%d errors, want one per field", n)
	}
	// The binder never reads them.
	res := BindInputWith(skipRequest(http.Header{"X-Token": {"abc"}}), dep, nil, BindOptions{})
	if in := res.In.Interface().(pbIn); len(res.Errs) != 0 || in.ID != 0 || in.Token != "abc" {
		t.Errorf("bind: %+v %+v", res.Errs, in)
	}
}

// BindInputInto binds into a struct the caller made: its fields stay as they are, and the
// result is that struct.
func TestBindIntoKeepsTheCallersFields(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[pbIn]())
	if err != nil {
		t.Fatal(err)
	}
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	into := reflect.New(dep.Typ)
	into.Elem().FieldByName("ID").SetInt(7)
	res := BindInputInto(skipRequest(http.Header{"X-Token": {"abc"}}), dep, nil, BindOptions{}, into.Elem())
	in := into.Elem().Interface().(pbIn)
	if in.ID != 7 || in.Token != "abc" || res.In.Interface().(pbIn) != in {
		t.Errorf("into %+v, result %+v", in, res.In.Interface())
	}
}

type ownIn struct {
	A int    `query:"a" pb:"1"`
	B string `header:"x-b" pb:"2"`
	C string `header:"x-c"`
	D int    `query:"d"`
	E *int   `depends:""`
}

// Without drops the parameters of the top-level fields that the predicate selects: they are
// not bound and not reported, the others are, and the original is unchanged.
func TestDependantWithout(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[ownIn]())
	if err != nil {
		t.Fatal(err)
	}
	pb := func(f reflect.StructField) bool { _, ok := f.Tag.Lookup("pb"); return ok }
	cut, err := dep.Without(pb)
	if err != nil {
		t.Fatal(err)
	}
	if len(cut.Query) != 1 || cut.Query[0].Alias != "d" || len(cut.Header) != 1 || cut.Header[0].Alias != "x-c" || len(cut.Deps) != 1 {
		t.Errorf("Query %d Header %d Deps %d", len(cut.Query), len(cut.Header), len(cut.Deps))
	}
	if len(dep.Query) != 2 || len(dep.Header) != 2 {
		t.Errorf("the original was changed: Query %d Header %d", len(dep.Query), len(dep.Header))
	}
	// Bound: C and D are required, A and B are not looked at.
	res := BindInputWith(skipRequest(http.Header{}), cut, nil, BindOptions{})
	if len(res.Errs) != 2 {
		t.Errorf("errors: %+v", res.Errs)
	}
	res = BindInputWith(skipRequest(http.Header{}), dep, nil, BindOptions{})
	if len(res.Errs) != 4 {
		t.Errorf("errors of the original: %+v", res.Errs)
	}
	// Nothing selected: the same analysis is returned.
	same, err := dep.Without(func(reflect.StructField) bool { return false })
	if err != nil || same != dep {
		t.Errorf("Without(none) = %p, %v; want the receiver", same, err)
	}
}
