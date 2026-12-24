package graphql

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

type exData struct {
	A string `json:"a"`
	B string `json:"b"`
	C string `json:"c"`
	D string `json:"d"`
	E string `json:"e"`
	F string `json:"f"`
}

type exDeep struct {
	A      string    `json:"a"`
	B      string    `json:"b"`
	C      []*string `json:"c"`
	Deeper []*exData `json:"deeper"`
}

type exSizeArg struct {
	Size *int `arg:"size"`
}

func strPtr(s string) *string { return &s }

// executorSchema is the schema of graphql-js executor-test "executes arbitrary
// code".
func executorSchema() *Schema {
	s := NewSchema()
	str := func(name, v string) {
		Query(s, name, func(ctx context.Context, in struct{}) (string, error) { return v, nil })
	}
	str("a", "Apple")
	str("b", "Banana")
	str("c", "Cookie")
	str("d", "Donut")
	str("e", "Egg")
	str("f", "Fish")
	Query(s, "pic", func(ctx context.Context, in exSizeArg) (string, error) {
		size := 50
		if in.Size != nil {
			size = *in.Size
		}
		return "Pic of size: " + itoa(size), nil
	})
	Query(s, "deep", func(ctx context.Context, in struct{}) (*exDeep, error) {
		d := &exData{A: "Apple", B: "Banana"}
		return &exDeep{
			A: "Already Been Done", B: "Boring",
			C:      []*string{strPtr("Contrived"), nil, strPtr("Confusing")},
			Deeper: []*exData{d, nil, d},
		}, nil
	})
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestExecutesArbitraryCode(t *testing.T) {
	t.Parallel()
	e := engineOf(t, executorSchema())
	got := run(t, e, `
      query ($size: Int) {
        a,
        b,
        x: c
        ...c
        f
        ...on Query {
          pic(size: $size)
        }
        deep {
          a
          b
          c
          deeper { a b }
        }
      }

      fragment c on Query {
        d
        e
      }`, `{"size": 100}`)
	want := `{"data":{"a":"Apple","b":"Banana","x":"Cookie","d":"Donut","e":"Egg","f":"Fish","pic":"Pic of size: 100",` +
		`"deep":{"a":"Already Been Done","b":"Boring","c":["Contrived",null,"Confusing"],"deeper":[{"a":"Apple","b":"Banana"},null,{"a":"Apple","b":"Banana"}]}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestExecutorBasics(t *testing.T) {
	t.Parallel()
	e := engineOf(t, executorSchema())
	checkCases(t, e, []execCase{
		{"aliases", `{ one: a two: a x: b }`, "", `{"data":{"one":"Apple","two":"Apple","x":"Banana"}}`},
		{"typename on the root", `{ __typename a }`, "", `{"data":{"__typename":"Query","a":"Apple"}}`},
		{"typename with alias", `{ t: __typename }`, "", `{"data":{"t":"Query"}}`},
		{"repeated field is merged", `{ a a ...F } fragment F on Query { a b }`, "", `{"data":{"a":"Apple","b":"Banana"}}`},
		{"variable default", `query ($s: Int = 7) { pic(size: $s) }`, "", `{"data":{"pic":"Pic of size: 7"}}`},
		{"variable beats default", `query ($s: Int = 7) { pic(size: $s) }`, `{"s": 9}`, `{"data":{"pic":"Pic of size: 9"}}`},
		{"null variable is null", `query ($s: Int) { pic(size: $s) }`, `{"s": null}`, `{"data":{"pic":"Pic of size: 50"}}`},
		{"arguments not set are not included", `{ pic }`, "", `{"data":{"pic":"Pic of size: 50"}}`},
		{"literal argument", `{ pic(size: 3) }`, "", `{"data":{"pic":"Pic of size: 3"}}`},
		{"fragment with type condition on the root type", `{ ...on Query { a } }`, "", `{"data":{"a":"Apple"}}`},
		{"inline fragment without type condition", `{ ... { a } ... @include(if: true) { b } }`, "", `{"data":{"a":"Apple","b":"Banana"}}`},
		{"a fragment is used once even when spread twice", `{ ...F ...F } fragment F on Query { a }`, "", `{"data":{"a":"Apple"}}`},
		{"nested merge of sub-selections", `{ deep { a } deep { b } }`, "", `{"data":{"deep":{"a":"Already Been Done","b":"Boring"}}}`},
	})
}

func TestMergedParallelFragments(t *testing.T) {
	t.Parallel()
	type deepB struct {
		B string `json:"b"`
		C string `json:"c"`
	}
	type deepT struct {
		B      string `json:"b"`
		C      string `json:"c"`
		Deeper deepB  `json:"deeper"`
	}
	type top struct {
		A    string `json:"a"`
		B    string `json:"b"`
		C    string `json:"c"`
		Deep deepT  `json:"deep"`
	}
	s := NewSchema()
	Query(s, "top", func(ctx context.Context, in struct{}) (top, error) {
		return top{A: "Apple", B: "Banana", C: "Cherry", Deep: deepT{B: "Banana", C: "Cherry", Deeper: deepB{B: "Banana", C: "Cherry"}}}, nil
	})
	e := engineOf(t, s)
	got := run(t, e, `
      { top { a, ...FragOne, ...FragTwo } }
      fragment FragOne on top { b deep { b, deeper: deeper { b } } }
      fragment FragTwo on top { c deep { c, deeper: deeper { c } } }`, "")
	want := `{"data":{"top":{"a":"Apple","b":"Banana","deep":{"b":"Banana","deeper":{"b":"Banana","c":"Cherry"},"c":"Cherry"},"c":"Cherry"}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestOperationSelection(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { return "q", nil })
	Mutation(s, "m", func(ctx context.Context, in struct{}) (string, error) { return "mut", nil })
	e := engineOf(t, s)
	two := `query Q { a } mutation M { m }`
	checks := []struct{ name, q, op, want string }{
		{"inline operation", `{ a }`, "", `{"data":{"a":"q"}}`},
		{"the only operation without a name", `query Example { a }`, "", `{"data":{"a":"q"}}`},
		{"named operation", two, "Q", `{"data":{"a":"q"}}`},
		{"named mutation", two, "M", `{"data":{"m":"mut"}}`},
		{"no operation", `# nothing here`, "", `{"errors":[{"message":"Must provide an operation.","extensions":{"code":"OPERATION_RESOLUTION_FAILURE"}}]}`},
		{"several operations need a name", two, "", `{"errors":[{"message":"Must provide operation name if query contains multiple operations.","extensions":{"code":"OPERATION_RESOLUTION_FAILURE"}}]}`},
		{"unknown operation name", two, "X", `{"errors":[{"message":"Unknown operation named \"X\".","extensions":{"code":"OPERATION_RESOLUTION_FAILURE"}}]}`},
		{"query is empty", ``, "", `{"errors":[{"message":"Must provide query string.","extensions":{"code":"BAD_REQUEST"}}]}`},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if got := runOp(t, e, c.q, c.op, ""); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestSchemaWithoutMutationRejectsIt(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { return "q", nil })
	e := engineOf(t, s)
	got := run(t, e, `mutation { a }`, "")
	want := `{"errors":[{"message":"Schema does not support operation type \"mutation\"","locations":[{"line":1,"column":1}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestParseAndValidationErrors(t *testing.T) {
	t.Parallel()
	e := engineOf(t, executorSchema())
	checkCases(t, e, []execCase{
		{"syntax error", `{ a `, "", `{"errors":[{"message":"Expected Name, found <EOF>","locations":[{"line":1,"column":5}],"extensions":{"code":"GRAPHQL_PARSE_FAILED"}}]}`},
		{"unknown field", `{ nope }`, "", `{"errors":[{"message":"Cannot query field \"nope\" on type \"Query\".","locations":[{"line":1,"column":3}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`},
		{"scalar with a selection", `{ a { x } }`, "", `{"errors":[{"message":"Cannot query field \"x\" on type \"String\".","locations":[{"line":1,"column":7}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}},{"message":"Field \"a\" must not have a selection since type \"String\" has no subfields.","locations":[{"line":1,"column":3}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`},
		{"int literal beyond 32 bits", `{ pic(size: 3000000000) }`, "", `{"errors":[{"message":"Int cannot represent non 32-bit signed integer value: 3000000000","locations":[{"line":1,"column":13}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`},
	})
}

// A resolver that fails nulls its subtree and the error carries the path and the
// location (executor-test "nulls out error subtrees", "Full response path is
// included for non-nullable fields").
func TestResolverErrorsHavePathAndLocations(t *testing.T) {
	t.Parallel()
	type thing struct {
		Name string `json:"name"`
	}
	s := NewSchema()
	Query(s, "boom", func(ctx context.Context, in struct{}) (*string, error) { return nil, errors.New("Oops") })
	Query(s, "things", func(ctx context.Context, in struct{}) ([]*thing, error) {
		return []*thing{{"a"}, {"b"}}, nil
	})
	Field[thing](s, "fail", func(ctx context.Context, src *thing, in struct{}) (string, error) {
		if src.Name == "b" {
			return "", errors.New("bad " + src.Name)
		}
		return "ok " + src.Name, nil
	})
	Field[thing](s, "soft", func(ctx context.Context, src *thing, in struct{}) (*string, error) {
		return nil, errors.New("soft " + src.Name)
	})
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"root", `{ boom }`, "", `{"errors":[{"message":"Oops","locations":[{"line":1,"column":3}],"path":["boom"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"boom":null}}`},
		{"aliases are in the path", "{\n  x: boom\n}", "", `{"errors":[{"message":"Oops","locations":[{"line":2,"column":3}],"path":["x"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"x":null}}`},
		{"list element field", `{ things { name soft } }`, "",
			`{"errors":[{"message":"soft a","locations":[{"line":1,"column":17}],"path":["things",0,"soft"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}},` +
				`{"message":"soft b","locations":[{"line":1,"column":17}],"path":["things",1,"soft"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],` +
				`"data":{"things":[{"name":"a","soft":null},{"name":"b","soft":null}]}}`},
		{"non-null failure nulls the element", `{ things { name fail } }`, "",
			`{"errors":[{"message":"bad b","locations":[{"line":1,"column":17}],"path":["things",1,"fail"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],` +
				`"data":{"things":[{"name":"a","fail":"ok a"},null]}}`},
		{"all locations of a merged field", "{ boom\n  boom }", "", `{"errors":[{"message":"Oops","locations":[{"line":1,"column":3},{"line":2,"column":3}],"path":["boom"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"boom":null}}`},
	})
}

func TestMaskedErrorsAndPresenter(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "boom", func(ctx context.Context, in struct{}) (*string, error) { return nil, errors.New("secret") })
	Query(s, "own", func(ctx context.Context, in struct{}) (*string, error) {
		return nil, &Error{Message: "denied", Extensions: map[string]any{"code": "FORBIDDEN", "zeta": 1, "alpha": true}}
	})
	Query(s, "wrapped", func(ctx context.Context, in struct{}) (*string, error) {
		return nil, errors.Join(errors.New("x"), &Error{Message: "inner", Extensions: map[string]any{"code": "TEAPOT"}})
	})
	Query(s, "panics", func(ctx context.Context, in struct{}) (*string, error) { panic("kaput") })
	masked := engineOf(t, s, func(c *exec.Config) { c.MaskErrors = true })
	ctx, rep := quiet()
	got := runCtx(t, ctx, masked, exec.Request{Query: `{ boom own wrapped panics }`})
	want := `{"errors":[` +
		`{"message":"Internal Server Error","locations":[{"line":1,"column":3}],"path":["boom"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}},` +
		`{"message":"denied","locations":[{"line":1,"column":8}],"path":["own"],"extensions":{"code":"FORBIDDEN","alpha":true,"zeta":1}},` +
		`{"message":"inner","locations":[{"line":1,"column":12}],"path":["wrapped"],"extensions":{"code":"TEAPOT"}},` +
		`{"message":"Internal Server Error","locations":[{"line":1,"column":20}],"path":["panics"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],` +
		`"data":{"boom":null,"own":null,"wrapped":null,"panics":null}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if rep.count() != 2 {
		t.Errorf("reported %d errors, want 2 (the unknown error and the panic): %v", rep.count(), rep.errs)
	}

	custom := engineOf(t, s, func(c *exec.Config) {
		c.Presenter = func(ctx context.Context, err error) *Error {
			if err.Error() == "secret" {
				return &Error{Message: "presented", Extensions: map[string]any{"code": "CUSTOM"}}
			}
			return nil
		}
	})
	got = runCtx(t, ctx, custom, exec.Request{Query: `{ boom own }`})
	want = `{"errors":[{"message":"presented","locations":[{"line":1,"column":3}],"path":["boom"],"extensions":{"code":"CUSTOM"}},` +
		`{"message":"denied","locations":[{"line":1,"column":8}],"path":["own"],"extensions":{"code":"FORBIDDEN","alpha":true,"zeta":1}}],"data":{"boom":null,"own":null}}`
	if got != want {
		t.Errorf("presenter: got  %s\nwant %s", got, want)
	}
}

// The info of a resolver (executor-test "provides info about current execution state").
func TestResolveInfo(t *testing.T) {
	t.Parallel()
	type leaf struct {
		Z string `json:"z"`
	}
	type node struct {
		X    string `json:"x"`
		Leaf leaf   `json:"leaf"`
	}
	var seen []*ResolveInfo
	s := NewSchema()
	Query(s, "n", func(ctx context.Context, in struct{}) (node, error) {
		seen = append(seen, InfoFromContext(ctx))
		return node{}, nil
	})
	Field[node](s, "list", func(ctx context.Context, src *node, in struct{}) ([]node, error) {
		seen = append(seen, InfoFromContext(ctx))
		return []node{{}}, nil
	})
	e := engineOf(t, s)
	run(t, e, `query Op { alias: n { x ...F list { x } } } fragment F on node { leaf { z } ... @skip(if: true) { skipped: x } }`, "")
	if len(seen) != 2 {
		t.Fatalf("resolvers ran %d times", len(seen))
	}
	root, list := seen[0], seen[1]
	if root.FieldName != "n" || root.Alias != "alias" || root.ParentType != "Query" || root.ReturnType != "node!" ||
		root.OperationName != "Op" || root.OperationType != "query" || !reflect.DeepEqual(root.Path, []any{"alias"}) {
		t.Errorf("root info %+v", root)
	}
	if got, want := root.SelectedFields(), []string{"x", "leaf", "list"}; !reflect.DeepEqual(got, want) {
		t.Errorf("SelectedFields = %v, want %v", got, want)
	}
	if list.FieldName != "list" || list.ParentType != "node" || list.ReturnType != "[node!]!" || !reflect.DeepEqual(list.Path, []any{"alias", "list"}) {
		t.Errorf("list info %+v", list)
	}
	if InfoFromContext(context.Background()) != nil {
		t.Error("InfoFromContext outside a resolver must be nil")
	}
}

func TestSkipAndInclude(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { return "a", nil })
	Query(s, "b", func(ctx context.Context, in struct{}) (string, error) { return "b", nil })
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		// directives-test.ts
		{"unmodified", `{ a b }`, "", `{"data":{"a":"a","b":"b"}}`},
		{"include true", `{ a, b @include(if: true) }`, "", `{"data":{"a":"a","b":"b"}}`},
		{"include false", `{ a, b @include(if: false) }`, "", `{"data":{"a":"a"}}`},
		{"skip false", `{ a, b @skip(if: false) }`, "", `{"data":{"a":"a","b":"b"}}`},
		{"skip true", `{ a, b @skip(if: true) }`, "", `{"data":{"a":"a"}}`},
		{"skip true include true", `{ a, b @include(if: true) @skip(if: true) }`, "", `{"data":{"a":"a"}}`},
		{"skip false include false", `{ a, b @include(if: false) @skip(if: false) }`, "", `{"data":{"a":"a"}}`},
		{"skip false include true", `{ a, b @include(if: true) @skip(if: false) }`, "", `{"data":{"a":"a","b":"b"}}`},
		{"include on inline fragment", `{ a ... on Query @include(if: false) { b } }`, "", `{"data":{"a":"a"}}`},
		{"skip on inline fragment", `{ a ... @skip(if: true) { b } }`, "", `{"data":{"a":"a"}}`},
		{"skip on a fragment spread", `{ a ...F @skip(if: true) } fragment F on Query { b }`, "", `{"data":{"a":"a"}}`},
		{"include on a fragment spread", `{ a ...F @include(if: true) } fragment F on Query { b }`, "", `{"data":{"a":"a","b":"b"}}`},
		{"variable", `query ($c: Boolean!) { a, b @include(if: $c) }`, `{"c": false}`, `{"data":{"a":"a"}}`},
		{"variable true", `query ($c: Boolean!) { a, b @include(if: $c) }`, `{"c": true}`, `{"data":{"a":"a","b":"b"}}`},
		{"variable with a default", `query ($c: Boolean = false) { a, b @include(if: $c) }`, "", `{"data":{"a":"a"}}`},
	})
}

func nanValue() float64 {
	zero := 0.0
	return zero / zero
}
