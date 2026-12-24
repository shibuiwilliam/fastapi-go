package graphql

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type lim struct {
	Name string `json:"name"`
}

func limitsSchema() *Schema {
	s := NewSchema()
	Query(s, "items", func(ctx context.Context, in struct {
		First int `arg:"first" default:"10"`
	}) ([]lim, error) {
		return []lim{{"a"}}, nil
	}, ListSizeArg("first"))
	Query(s, "noDefault", func(ctx context.Context, in struct {
		First *int `arg:"first"`
	}) ([]lim, error) {
		return []lim{{"a"}}, nil
	}, ListSizeArg("first"))
	Query(s, "one", func(ctx context.Context, in struct{}) (lim, error) { return lim{"x"}, nil })
	Field[lim](s, "sub", func(ctx context.Context, src *lim, in struct{}) ([]lim, error) { return nil, nil })
	Field[lim](s, "pricey", func(ctx context.Context, src *lim, in struct{}) (string, error) { return "", nil }, Cost(5))
	return s
}

func TestQueryLimits(t *testing.T) {
	t.Parallel()
	validation := func(msg string) string {
		return `{"errors":[{"message":` + show(msg) + `,"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`
	}
	t.Run("depth", func(t *testing.T) {
		e := engineOf(t, limitsSchema(), func(c *exec.Config) { c.Limits.MaxDepth = 2 })
		checkCases(t, e, []execCase{
			{"within", `{ one { name } }`, "", `{"data":{"one":{"name":"x"}}}`},
			{"exceeded", `{ one { sub { name } } }`, "", validation("Query depth 3 exceeds the maximum allowed depth of 2.")},
			{"fragments are expanded", `{ one { ...F } } fragment F on lim { sub { name } }`, "", validation("Query depth 3 exceeds the maximum allowed depth of 2.")},
			{"__typename does not count", `{ one { __typename name } }`, "", `{"data":{"one":{"__typename":"lim","name":"x"}}}`},
		})
	})
	t.Run("complexity", func(t *testing.T) {
		e := engineOf(t, limitsSchema(), func(c *exec.Config) { c.Limits.MaxComplexity = 10 })
		checkCases(t, e, []execCase{
			// items 1 + (name 1 + sub (1 + name 1 x 1)) x first(5) = 1 + 3 x 5 = 16
			{"list size from an argument", `{ items(first: 5) { name sub { name } } }`, "", validation("Query complexity 16 exceeds the maximum allowed complexity of 10.")},
			{"list size from a variable", `query ($n: Int) { items(first: $n) { name sub { name } } }`, `{"n": 5}`, validation("Query complexity 16 exceeds the maximum allowed complexity of 10.")},
			{"within", `{ items(first: 2) { name } }`, "", `{"data":{"items":[{"name":"a"}]}}`}, // 1 + 1 x 2 = 3
			{"@skip is applied", `query ($s: Boolean!) { items(first: 5) { name sub @skip(if: $s) { name } } }`, `{"s": true}`, `{"data":{"items":[{"name":"a"}]}}`},
			{"fragments are expanded", `{ items(first: 5) { ...F } } fragment F on lim { name sub { name } }`, "", validation("Query complexity 16 exceeds the maximum allowed complexity of 10.")},
			{"inline fragments are expanded", `{ items(first: 5) { ... on lim { name sub { ... { name } } } } }`, "", validation("Query complexity 16 exceeds the maximum allowed complexity of 10.")},
			{"a skipped fragment costs nothing", `{ items(first: 5) { ...F @skip(if: true) name } } fragment F on lim { sub { name } sub2: sub { name } }`, "", `{"data":{"items":[{"name":"a"}]}}`},
			{"introspection is free", `{ __typename one { __typename } }`, "", `{"data":{"__typename":"Query","one":{"__typename":"lim"}}}`},
			{"Cost", `{ one { pricey a: pricey } }`, "", validation("Query complexity 11 exceeds the maximum allowed complexity of 10.")},
		})
		e2 := engineOf(t, limitsSchema(), func(c *exec.Config) { c.Limits.MaxComplexity = 10; c.Limits.DefaultListSize = 20 })
		if got := run(t, e2, `{ items(first: 1) { name } }`, ""); strings.Contains(got, "complexity") {
			t.Errorf("an argument that is given wins over the default list size: %s", got)
		}
		if got := run(t, e2, `{ items { name } }`, ""); !strings.Contains(got, "complexity 11") {
			t.Errorf("an argument that is not given uses its own default (first is 10): %s", got)
		}
		if got := run(t, e2, `query ($n: Int) { items(first: $n) { name } }`, ""); !strings.Contains(got, "complexity 11") {
			t.Errorf("a variable without a value leaves the default of the argument: %s", got)
		}
		if got := run(t, e2, `{ noDefault { name } }`, ""); !strings.Contains(got, "complexity 21") {
			t.Errorf("an argument that is not given and has no default uses the default list size: %s", got)
		}
		if got := run(t, e2, `{ one { sub { name } } }`, ""); !strings.Contains(got, "complexity 22") {
			t.Errorf("a list without a ListSizeArg uses the default size: %s", got)
		}
	})
	t.Run("tokens", func(t *testing.T) {
		e := engineOf(t, limitsSchema(), func(c *exec.Config) { c.Limits.MaxTokens = 4 })
		got := run(t, e, `{ one { name } }`, "")
		if !strings.Contains(got, `"message":"exceeded token limit of 4"`) || !strings.Contains(got, `"code":"GRAPHQL_PARSE_FAILED"`) {
			t.Errorf("got %s", got)
		}
		if got := run(t, e, `{ one }`, ""); strings.Contains(got, "token limit") {
			t.Errorf("a short query must pass: %s", got)
		}
	})
	t.Run("defaults are unlimited", func(t *testing.T) {
		e := engineOf(t, limitsSchema())
		if got := run(t, e, `{ one { sub { sub { sub { name } } } } }`, ""); strings.Contains(got, "exceeds") {
			t.Errorf("got %s", got)
		}
	})
	t.Run("SafeLimits", func(t *testing.T) {
		l := exec.SafeLimits()
		if l.MaxTokens != 15000 || l.MaxDepth != 12 || l.MaxComplexity != 5000 || l.DefaultListSize != 10 {
			t.Errorf("%+v", l)
		}
	})
}

func TestIntrospectionHandling(t *testing.T) {
	t.Parallel()
	off := engineOf(t, limitsSchema(), func(c *exec.Config) { c.DisableIntrospection = true })
	got := run(t, off, `{ __schema { types { name } } one { name } }`, "")
	want := `{"errors":[{"message":"GraphQL introspection has been disabled, but the requested query contained the field \"__schema\".","locations":[{"line":1,"column":3}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := run(t, off, `{ __typename one { __typename } }`, ""); got != `{"data":{"__typename":"Query","one":{"__typename":"lim"}}}` {
		t.Errorf("__typename must work with introspection off: %s", got)
	}
	// introspection is answered (introspection_test.go has the full checks)
	on := engineOf(t, limitsSchema())
	got = run(t, on, `{ __schema { types { name } } one { name } }`, "")
	want = `{"data":{"__schema":{"types":[{"name":"Query"},{"name":"lim"},{"name":"Int"},{"name":"String"},{"name":"Boolean"},` +
		`{"name":"__Schema"},{"name":"__Type"},{"name":"__TypeKind"},{"name":"__Field"},{"name":"__InputValue"},{"name":"__EnumValue"},{"name":"__Directive"},{"name":"__DirectiveLocation"}]},"one":{"name":"x"}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestRequestRestrictions(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { return "a", nil })
	Mutation(s, "m", func(ctx context.Context, in struct{}) (string, error) { return "m", nil })
	Subscription(s, "sub", func(ctx context.Context, in struct{}) (iter.Seq2[string, error], error) { return nil, nil })
	e := engineOf(t, s)
	ctx, _ := quiet()
	resp := e.Execute(ctx, exec.Request{Query: `mutation { m }`, AllowedOperations: []model.Op{model.OpQuery}})
	if got := string(resp.JSON()); !strings.Contains(got, `Operation type \"mutation\" is not allowed with this request.`) || resp.HasData {
		t.Errorf("got %s", got)
	}
	resp = e.Execute(ctx, exec.Request{Query: `query { a }`, AllowedOperations: []model.Op{model.OpQuery}})
	if got := string(resp.JSON()); got != `{"data":{"a":"a"}}` || resp.OperationType != "query" {
		t.Errorf("got %s", got)
	}
	resp = e.Execute(ctx, exec.Request{Query: `subscription { sub }`})
	if got := string(resp.JSON()); !strings.Contains(got, "streaming transport") {
		t.Errorf("got %s", got)
	}
}

type ExBase struct {
	ID int `json:"id"`
}

func (b *ExBase) Describe(ctx context.Context) (string, error) { return "base-" + itoa(b.ID), nil }

func TestResolversOfEmbeddedAndAddressableValues(t *testing.T) {
	t.Parallel()
	type child struct {
		ExBase
		Name string `json:"name"`
	}
	s := NewSchema()
	Method(s, "describe", (*ExBase).Describe)
	Field[ExBase](s, "double", func(ctx context.Context, src *ExBase, in struct{}) (int, error) { return src.ID * 2, nil })
	// returned by value: not addressable, the executor copies it once
	Query(s, "byValue", func(ctx context.Context, in struct{}) (child, error) { return child{ExBase{3}, "v"}, nil })
	Query(s, "byPointer", func(ctx context.Context, in struct{}) (*child, error) { return &child{ExBase{4}, "p"}, nil })
	Query(s, "many", func(ctx context.Context, in struct{}) ([]child, error) {
		return []child{{ExBase{5}, "x"}, {ExBase{6}, "y"}}, nil
	})
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"value", `{ byValue { id name describe double } }`, "", `{"data":{"byValue":{"id":3,"name":"v","describe":"base-3","double":6}}}`},
		{"pointer", `{ byPointer { describe double } }`, "", `{"data":{"byPointer":{"describe":"base-4","double":8}}}`},
		{"slice elements", `{ many { double } }`, "", `{"data":{"many":[{"double":10},{"double":12}]}}`},
	})
}

func TestUnexportedEmbeddedResolverSourceIsAnEngineError(t *testing.T) {
	t.Parallel()
	type inner struct {
		ID int `json:"id"`
	}
	type outer struct {
		inner
		Name string `json:"name"`
	}
	s := NewSchema()
	Field[inner](s, "x", func(ctx context.Context, src *inner, in struct{}) (int, error) { return 1, nil })
	Query(s, "o", func(ctx context.Context, in struct{}) (outer, error) { return outer{}, nil })
	_, err := s.engine(exec.Config{})
	if err == nil || !strings.Contains(err.Error(), "unexported name") {
		t.Errorf("err = %v", err)
	}
}

type camelIn struct {
	ItemID int        `json:"item_id" ge:"1"`
	Tags   []camelTag `json:"tag_list"`
}

type camelTag struct {
	TagName string `json:"tag_name" min_length:"2"`
}

// The location of an error from the REST decoder names the input fields by their
// GraphQL names (docs/design/graphql.md 8.4.4).
func TestArgumentErrorLocationsUseGraphQLNames(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "q", func(ctx context.Context, in struct {
		Input camelIn `arg:"input"`
	}) (string, error) {
		return "ok", nil
	})
	e := engineOf(t, s)
	got := run(t, e, `{ q(input: {itemId: 0, tagList: [{tagName: "ok"}, {tagName: "x"}]}) }`, "")
	for _, want := range []string{
		`"loc":["args","input","itemId"]`,
		`"loc":["args","input","tagList",1,"tagName"]`,
		`"message":"args.input.itemId: Input should be greater than or equal to 1 (and 1 more errors)"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

type fakeInputs struct {
	calls int
	err   error
	errs  []schema.ErrorDetail
}

func (f *fakeInputs) Solve(ctx context.Context, fld *model.Field, bind func(in reflect.Value) []schema.ErrorDetail) (reflect.Value, []schema.ErrorDetail, error) {
	f.calls++
	if f.err != nil {
		return reflect.Value{}, nil, f.err
	}
	impl := fld.Impl.(*resolverImpl)
	in := reflect.New(impl.in).Elem()
	in.FieldByName("Who").SetString("tester")
	if errs := bind(in); len(errs) > 0 {
		return reflect.Value{}, errs, nil
	}
	return in, f.errs, nil
}

func TestDependencyInjectionHook(t *testing.T) {
	t.Parallel()
	type whoIn struct {
		Who string `header:"x-who"`
		N   int    `arg:"n" default:"7"`
	}
	s := NewSchema()
	Query(s, "who", func(ctx context.Context, in whoIn) (string, error) { return in.Who + itoa(in.N), nil })
	Query(s, "plain", func(ctx context.Context, in struct{}) (string, error) { return "plain", nil })

	none := engineOf(t, s)
	got := run(t, none, `{ plain who }`, "")
	if !strings.Contains(got, `"message":"Dependency injection is not available for this schema."`) || !strings.Contains(got, `"path":["who"]`) {
		t.Errorf("without Inputs: %s", got)
	}

	fi := &fakeInputs{}
	e := engineOf(t, s, func(c *exec.Config) { c.Inputs = fi })
	if got := run(t, e, `{ plain who(n: 3) }`, ""); got != `{"data":{"plain":"plain","who":"tester3"}}` || fi.calls != 1 {
		t.Errorf("got %s calls=%d (the resolver without dependencies must not call Solve)", got, fi.calls)
	}
	if got := run(t, e, `{ who }`, ""); got != `{"data":{"who":"tester7"}}` {
		t.Errorf("default of the argument: %s", got)
	}
	fi.err = errors.New("provider failed")
	got = run(t, e, `{ who }`, "")
	if !strings.Contains(got, `"path":["who"]`) || !strings.Contains(got, `"code":"INTERNAL_SERVER_ERROR"`) {
		t.Errorf("provider error: %s", got)
	}
	fi.err = nil
	fi.errs = []schema.ErrorDetail{{Type: "missing", Loc: schema.Loc{"header", "x-who"}, Msg: "Field required"}}
	got = run(t, e, `{ who }`, "")
	if !strings.Contains(got, `"message":"header.x-who: Field required"`) || !strings.Contains(got, `"code":"BAD_USER_INPUT"`) {
		t.Errorf("validation error: %s", got)
	}
}

func TestAbortHandlerPanicEscapes(t *testing.T) {
	leakCheck(t)
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { panic(http.ErrAbortHandler) })
	Query(s, "b", func(ctx context.Context, in struct{}) (string, error) { return "b", nil })
	e := engineOf(t, s)
	defer func() {
		if r := recover(); r != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler", r)
		}
	}()
	ctx, _ := quiet()
	e.Execute(ctx, exec.Request{Query: `{ a b }`})
	t.Error("Execute returned")
}

// One engine serves any number of operations at the same time; the collected fields
// of a document that has variable directives are per execution.
func TestConcurrentExecutions(t *testing.T) {
	leakCheck(t)
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { return "a", nil })
	Query(s, "b", func(ctx context.Context, in struct{}) (string, error) { return "b", nil })
	e := engineOf(t, s)
	const q = `query ($on: Boolean!) { a b @include(if: $on) }`
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				on := (i+j)%2 == 0
				want, v := `{"data":{"a":"a"}}`, `{"on": false}`
				if on {
					want, v = `{"data":{"a":"a","b":"b"}}`, `{"on": true}`
				}
				if got := run(t, e, q, v); got != want {
					t.Errorf("on=%v got %s", on, got)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestResponseJSONShape(t *testing.T) {
	t.Parallel()
	r := &exec.Response{HasData: true, Data: []byte(`{"a":1}`), Errors: []*exec.ResponseError{{Message: "m"}}, Extensions: map[string]any{"z": 1, "code": "c", "a": 2}}
	if got, want := string(r.JSON()), `{"errors":[{"message":"m"}],"data":{"a":1},"extensions":{"code":"c","a":2,"z":1}}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	r = &exec.Response{Errors: []*exec.ResponseError{{Message: "x", Path: []any{"a", 0, "b"}, Locations: []exec.Location{{Line: 2, Column: 3}}}}}
	if got, want := string(r.JSON()), `{"errors":[{"message":"x","locations":[{"line":2,"column":3}],"path":["a",0,"b"]}]}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
}

func TestOtherSetAndEnumKinds(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "ints", func(ctx context.Context, in struct{}) (schema.Set[int], error) {
		return schema.Set[int]{3: {}, 1: {}, 2: {}}, nil
	})
	Query(s, "uints", func(ctx context.Context, in struct{}) (schema.Set[uint8], error) {
		return schema.Set[uint8]{9: {}, 7: {}}, nil
	})
	Query(s, "rating", func(ctx context.Context, in struct{}) (Rating, error) { return 2, nil })
	Query(s, "ratingArg", func(ctx context.Context, in struct {
		R Rating `arg:"r"`
	}) (Rating, error) {
		return in.R, nil
	})
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"set of ints", `{ ints uints }`, "", `{"data":{"ints":[1,2,3],"uints":[7,9]}}`},
		{"int enum by name", `{ rating }`, "", `{"data":{"rating":"OK"}}`},
		{"int enum argument", `{ ratingArg(r: GOOD) }`, "", `{"data":{"ratingArg":"GOOD"}}`},
		{"int enum variable", `query ($r: Rating!) { ratingArg(r: $r) }`, `{"r": "BAD"}`, `{"data":{"ratingArg":"BAD"}}`},
	})
}
