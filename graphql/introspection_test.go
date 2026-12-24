package graphql

// Tests of introspection (P10-07, docs/design/graphql.md 8.4.12). The expectations are
// the output of graphql-core 3.2.7 (graphql-js v16) for the SDL goldens of the schema
// tests: testdata/gen_introspection.py builds each schema with build_schema and runs the
// standard introspection query and a set of smaller queries against it.
//
// One difference from graphql-core is on purpose and removed before the comparison
// (normalize): the directive location DIRECTIVE_DEFINITION (also in the locations of
// @deprecated), which gqlparser's validator accepts (it follows the newer specification)
// and graphql-core 3.2.7 does not know. The order
// of "types" and "directives" is not compared (graphql-core orders them by when it
// meets them; the executor uses the order of the SDL, docs/design/graphql.md 8.4.12).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

func readTestdata(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func schemaByName(t testing.TB, name string) *Schema {
	t.Helper()
	switch name {
	case "shop":
		return shopSchema()
	case "abstract":
		return abstractSchema()
	case "resolvers":
		s := NewSchema()
		registerAll(s)
		return s
	}
	t.Fatalf("unknown schema %q", name)
	return nil
}

// decodeData parses a response and returns its "data", failing when there are errors.
func decodeData(t testing.TB, resp string) map[string]any {
	t.Helper()
	var r struct {
		Data   map[string]any `json:"data"`
		Errors []any          `json:"errors"`
	}
	if err := json.Unmarshal([]byte(resp), &r); err != nil {
		t.Fatalf("response is not JSON: %v\n%s", err, resp)
	}
	if len(r.Errors) > 0 {
		t.Fatalf("response has errors: %s", resp)
	}
	return r.Data
}

// normalize applies the documented differences from graphql-core and sorts "types" and
// "directives" by name.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if types, ok := x["types"].([]any); ok {
			for _, ty := range types {
				if m, ok := ty.(map[string]any); ok && m["name"] == "__DirectiveLocation" {
					m["enumValues"] = dropNamed(m["enumValues"], "DIRECTIVE_DEFINITION")
				}
			}
			sortByName(types)
		}
		if ds, ok := x["directives"].([]any); ok {
			sortByName(ds)
			for _, d := range ds {
				if m, ok := d.(map[string]any); ok && m["name"] == "deprecated" {
					m["locations"] = dropString(m["locations"], "DIRECTIVE_DEFINITION")
				}
			}
		}
		if x["kind"] == "ENUM" && x["name"] == "__DirectiveLocation" {
			x["enumValues"] = dropNamed(x["enumValues"], "DIRECTIVE_DEFINITION")
		}
		for k, e := range x {
			x[k] = normalize(e)
		}
	case []any:
		for i, e := range x {
			x[i] = normalize(e)
		}
	}
	return v
}

func dropNamed(list any, name string) any {
	l, ok := list.([]any)
	if !ok {
		return list
	}
	out := make([]any, 0, len(l))
	for _, e := range l {
		if m, ok := e.(map[string]any); ok && m["name"] == name {
			continue
		}
		out = append(out, e)
	}
	return out
}

func dropString(list any, s string) any {
	l, ok := list.([]any)
	if !ok {
		return list
	}
	out := make([]any, 0, len(l))
	for _, e := range l {
		if e != s {
			out = append(out, e)
		}
	}
	return out
}

func sortByName(l []any) {
	sort.SliceStable(l, func(i, j int) bool {
		a, _ := l[i].(map[string]any)["name"].(string)
		b, _ := l[j].(map[string]any)["name"].(string)
		return a < b
	})
}

func pretty(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// firstDiff returns the path and the two values of the first difference, in the order
// of the lists.
func firstDiff(path string, got, want any) (string, any, any, bool) {
	switch g := got.(type) {
	case map[string]any:
		w, ok := want.(map[string]any)
		if !ok {
			return path, got, want, true
		}
		keys := make([]string, 0, len(g)+len(w))
		for k := range g {
			keys = append(keys, k)
		}
		for k := range w {
			if _, ok := g[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			gv, gok := g[k]
			wv, wok := w[k]
			if gok != wok {
				return path + "." + k, gv, wv, true
			}
			if p, a, b, d := firstDiff(path+"."+k, gv, wv); d {
				return p, a, b, true
			}
		}
		return "", nil, nil, false
	case []any:
		w, ok := want.([]any)
		if !ok {
			return path, got, want, true
		}
		for i := 0; i < len(g) && i < len(w); i++ {
			name := ""
			if m, ok := w[i].(map[string]any); ok {
				name, _ = m["name"].(string)
			}
			if p, a, b, d := firstDiff(path+"["+strconv.Itoa(i)+"]"+name, g[i], w[i]); d {
				return p, a, b, true
			}
		}
		if len(g) != len(w) {
			return path + ".len", len(g), len(w), true
		}
		return "", nil, nil, false
	}
	if !reflect.DeepEqual(got, want) {
		return path, got, want, true
	}
	return "", nil, nil, false
}

func compareJSON(t *testing.T, got, want any) {
	t.Helper()
	got, want = normalize(got), normalize(want)
	if p, a, b, differs := firstDiff("data", got, want); differs {
		t.Fatalf("first difference at %s\n got  %s\n want %s", p, pretty(a), pretty(b))
	}
}

// TestIntrospectionQueryGolden runs the standard IntrospectionQuery of graphql-core
// (every option on) and compares the whole result with graphql-core's.
func TestIntrospectionQueryGolden(t *testing.T) {
	t.Parallel()
	leakCheck(t)
	query := string(readTestdata(t, "introspection_query.graphql"))
	for _, name := range []string{"shop", "abstract", "resolvers"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var want struct {
				Data any `json:"data"`
			}
			if err := json.Unmarshal(readTestdata(t, "introspection_"+name+".json"), &want); err != nil {
				t.Fatal(err)
			}
			e := engineOf(t, schemaByName(t, name))
			got := decodeData(t, run(t, e, query, ""))
			compareJSON(t, got, want.Data)
		})
	}
}

// TestIntrospectionCases runs the smaller queries of testdata/introspection_cases.json:
// __type(name:), __typename in every place, includeDeprecated with a literal and with a
// variable, fragments, aliases and @skip / @include on introspection fields.
func TestIntrospectionCases(t *testing.T) {
	t.Parallel()
	var cases []struct {
		Schema    string         `json:"schema"`
		Name      string         `json:"name"`
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
		Data      any            `json:"data"`
	}
	if err := json.Unmarshal(readTestdata(t, "introspection_cases.json"), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 15 {
		t.Fatalf("only %d cases", len(cases))
	}
	engines := map[string]*exec.Engine{}
	for _, name := range []string{"shop", "abstract", "resolvers"} {
		engines[name] = engineOf(t, schemaByName(t, name))
	}
	for _, c := range cases {
		t.Run(c.Schema+"/"+c.Name, func(t *testing.T) {
			t.Parallel()
			vars := ""
			if c.Variables != nil {
				b, _ := json.Marshal(c.Variables)
				vars = string(b)
			}
			got := decodeData(t, run(t, engines[c.Schema], c.Query, vars))
			compareJSON(t, got, c.Data)
		})
	}
}

// The hand-written expectations that do not depend on graphql-core: the exact bytes of a
// response, in the order of the selection.
func TestIntrospectionExactResponses(t *testing.T) {
	t.Parallel()
	e := engineOf(t, shopSchema())
	checkCases(t, e, []execCase{
		{"roots", `{ __schema { queryType { name } mutationType { name } subscriptionType { name } } }`, "",
			`{"data":{"__schema":{"queryType":{"name":"Query"},"mutationType":{"name":"Mutation"},"subscriptionType":{"name":"Subscription"}}}}`},
		{"unknown type", `{ __type(name: "Nope") { name } }`, "", `{"data":{"__type":null}}`},
		{"type with typename", `{ __type(name: "Review") { __typename kind name } }`, "",
			`{"data":{"__type":{"__typename":"__Type","kind":"OBJECT","name":"Review"}}}`},
		{"typename of the root", `{ __typename }`, "", `{"data":{"__typename":"Query"}}`},
		{"deprecated hidden by default", `{ __type(name: "Item") { fields { name } } }`, "",
			`{"data":{"__type":{"fields":[{"name":"id"},{"name":"name"},{"name":"price"},{"name":"tax"},{"name":"tags"},{"name":"category"},{"name":"rating"},{"name":"slug"},{"name":"createdAt"},{"name":"seller"},{"name":"meta"},{"name":"reviews"},{"name":"owner"}]}}}`},
		{"enum value", `{ __type(name: "Rating") { enumValues { name } } }`, "",
			`{"data":{"__type":{"enumValues":[{"name":"BAD"},{"name":"OK"},{"name":"GOOD"}]}}}`},
		{"wrapped type", `{ __type(name: "Query") { fields { name type { kind name ofType { kind name } } } } }`, "",
			`{"data":{"__type":{"fields":[{"name":"item","type":{"kind":"OBJECT","name":"Item","ofType":null}},{"name":"items","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"LIST","name":null}}}]}}}`},
		{"is one of", `{ a: __type(name: "ItemFilterInput") { isOneOf } b: __type(name: "Item") { isOneOf } }`, "",
			`{"data":{"a":{"isOneOf":false},"b":{"isOneOf":null}}}`},
	})
}

func TestIntrospectionArgumentValidation(t *testing.T) {
	t.Parallel()
	e := engineOf(t, shopSchema())
	for name, q := range map[string]string{
		"missing name":      `{ __type { name } }`,
		"null name":         `{ __type(name: null) { name } }`,
		"wrong include":     `{ __type(name: "Item") { fields(includeDeprecated: "yes") { name } } }`,
		"unknown field":     `{ __schema { nope } }`,
		"leaf selection":    `{ __schema { queryType { name { x } } } }`,
		"object no select":  `{ __schema }`,
		"unknown arg":       `{ __type(name: "Item", x: 1) { name } }`,
		"mutation schema":   `mutation { __schema { queryType { name } } }`,
		"subscription type": `subscription { __type(name: "Item") { name } }`,
	} {
		t.Run(name, func(t *testing.T) {
			got := run(t, e, q, "")
			if !strings.HasPrefix(got, `{"errors":[`) || strings.Contains(got, `"data"`) && !strings.Contains(got, `"data":null`) {
				t.Errorf("want a request error, got %s", got)
			}
		})
	}
}

func TestIntrospectionDisabledIsARequestError(t *testing.T) {
	t.Parallel()
	e := engineOf(t, shopSchema(), func(c *exec.Config) { c.DisableIntrospection = true })
	for _, q := range []string{
		`{ __schema { queryType { name } } }`,
		`{ __type(name: "Item") { name } }`,
		`query { a: __schema { types { name } } }`,
		`{ ...F } fragment F on Query { __type(name: "X") { name } }`,
	} {
		got := run(t, e, q, "")
		if !strings.Contains(got, `"code":"GRAPHQL_VALIDATION_FAILED"`) || strings.Contains(got, `"data"`) {
			t.Errorf("%s: want a GRAPHQL_VALIDATION_FAILED request error, got %s", q, got)
		}
	}
	// __typename is not introspection of the schema.
	if got := run(t, e, `{ __typename }`, ""); got != `{"data":{"__typename":"Query"}}` {
		t.Errorf("__typename: %s", got)
	}
}

// Many requests at once read the same introspection data.
func TestIntrospectionConcurrent(t *testing.T) {
	t.Parallel()
	leakCheck(t)
	query := string(readTestdata(t, "introspection_query.graphql"))
	e := engineOf(t, shopSchema())
	ctx := srverr.WithReporter(context.Background(), func(error) {})
	want := string(e.Execute(ctx, exec.Request{Query: query}).JSON())
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 5 {
				if got := string(e.Execute(ctx, exec.Request{Query: query}).JSON()); got != want {
					t.Error("the result changed between requests")
					return
				}
			}
		})
	}
	wg.Wait()
}

// The subtree of __schema / __type is not counted by the depth and the complexity limits
// (8.4.11): the full introspection query of a tool passes limits that a user query of the
// same shape would not.
func TestIntrospectionAndLimits(t *testing.T) {
	t.Parallel()
	query := string(readTestdata(t, "introspection_query.graphql"))
	e := engineOf(t, shopSchema(), func(c *exec.Config) {
		c.Limits = exec.Limits{MaxDepth: 1, MaxComplexity: 1000}
	})
	decodeData(t, run(t, e, query, ""))
	// A user field beside it is counted as before.
	if got := run(t, e, `{ __typename items { name } }`, ""); !strings.Contains(got, "exceeds the maximum allowed depth") {
		t.Errorf("depth limit: %s", got)
	}
}

// aliased returns a query that asks for the root introspection field n times.
func aliased(n int, field string) string {
	sel := "name"
	if field == "__schema" {
		sel = "queryType { name }"
	}
	var b strings.Builder
	b.WriteString("{")
	for i := range n {
		fmt.Fprintf(&b, " a%d: %s { %s }", i, field, sel)
	}
	b.WriteString(" }")
	return b.String()
}

// The cost of a request that repeats __schema under aliases is bounded by the complexity
// limit (8.4.11): each root introspection field costs as many as the schema has types,
// because a client can ask for all of them (and graphql-js, which counts nothing, lets
// ~1000 of them through a token limit). Without a complexity limit nothing is counted.
func TestIntrospectionRootFieldsCostComplexity(t *testing.T) {
	t.Parallel()
	limited := engineOf(t, shopSchema(), func(c *exec.Config) {
		c.Limits = exec.Limits{MaxComplexity: 1000}
	})
	decodeData(t, run(t, limited, `{ __schema { queryType { name } } }`, ""))
	decodeData(t, run(t, limited, `{ __type(name: "Item") { name } }`, ""))
	decodeData(t, run(t, limited, aliased(10, `__type(name: "Item")`), ""))
	for _, field := range []string{`__type(name: "Item")`, "__schema"} {
		got := run(t, limited, aliased(100, field), "")
		if !strings.Contains(got, "exceeds the maximum allowed complexity of 1000") || strings.Contains(got, `"data"`) {
			t.Errorf("100 x %s: %.200s", field, got)
		}
	}
	// Through fragments, and the @skip of a repeated root field is not counted.
	frag := "query { ...F ...F ...F } fragment F on Query { " + strings.Repeat("__type(name: \"Item\") { name } ", 100) + "}"
	if got := run(t, limited, frag, ""); !strings.Contains(got, "exceeds the maximum allowed complexity") {
		t.Errorf("fragments: %.200s", got)
	}
	skipped := "query($no: Boolean!) {" + strings.Repeat(" __type(name: \"Item\") @skip(if: $no) { name }", 200) + " __typename }"
	decodeData(t, run(t, limited, skipped, `{"no":true}`))
	// __typename is free.
	decodeData(t, run(t, limited, "{"+strings.Repeat(" __typename", 1000)+" }", ""))
	// No limit, no count.
	open := engineOf(t, shopSchema())
	decodeData(t, run(t, open, aliased(100, `__type(name: "Item")`), ""))
}

// The introspection data answers for the schema it was made from, with the typed lists
// of every kind.
func TestIntrospectionListsAreNullOnlyWhereTheSpecSaysSo(t *testing.T) {
	t.Parallel()
	e := engineOf(t, abstractSchema())
	got := run(t, e, `{
	  o: __type(name: "User") { fields { name } interfaces { name } possibleTypes { name } enumValues { name } inputFields { name } }
	  i: __type(name: "Node") { fields { name } interfaces { name } possibleTypes { name } enumValues { name } inputFields { name } }
	  u: __type(name: "SearchResult") { fields { name } interfaces { name } possibleTypes { name } }
	  s: __type(name: "JSON") { fields { name } interfaces { name } possibleTypes { name } enumValues { name } inputFields { name } }
	}`, "")
	want := `{"data":{"o":{"fields":[{"name":"id"},{"name":"name"}],"interfaces":[{"name":"Node"}],"possibleTypes":null,"enumValues":null,"inputFields":null},` +
		`"i":{"fields":[{"name":"id"}],"interfaces":[],"possibleTypes":[{"name":"User"},{"name":"Post"}],"enumValues":null,"inputFields":null},` +
		`"u":{"fields":null,"interfaces":null,"possibleTypes":[{"name":"User"},{"name":"Post"},{"name":"Ad"}]},` +
		`"s":{"fields":null,"interfaces":null,"possibleTypes":null,"enumValues":null,"inputFields":null}}}`
	if got != want {
		t.Errorf("\n got  %s\n want %s", got, want)
	}
}

// ---- over HTTP ------------------------------------------------------------------

func TestIntrospectionOverHTTP(t *testing.T) {
	e := tpMount(t)
	r := e.post(`{"query":"{ __schema { queryType { name } } __type(name: \"tpUser\") { fields { name } } }"}`)
	wantBody(t, r, 200, `{"data":{"__schema":{"queryType":{"name":"Query"}},"__type":{"fields":[{"name":"name"},{"name":"age"}]}}}`)
	// A GET query is fine too (introspection is a query).
	r = e.get([]string{"query", "{ __schema { mutationType { name } } }"})
	wantBody(t, r, 200, `{"data":{"__schema":{"mutationType":{"name":"Mutation"}}}}`)
}

func TestIntrospectionOffOverHTTP(t *testing.T) {
	e := tpMount(t, Introspection(false))
	r := e.post(`{"query":"{ __schema { queryType { name } } }"}`, "Accept", mtGR)
	if r.StatusCode != 400 || !strings.Contains(r.Text(), `"code":"GRAPHQL_VALIDATION_FAILED"`) ||
		!strings.Contains(r.Text(), "GraphQL introspection has been disabled") {
		t.Errorf("%d %s", r.StatusCode, r.Text())
	}
	// With application/json the request error is a 200, as for every request error.
	r = e.post(`{"query":"{ __type(name: \"X\") { name } }"}`)
	if r.StatusCode != 200 || !strings.Contains(r.Text(), `"code":"GRAPHQL_VALIDATION_FAILED"`) {
		t.Errorf("%d %s", r.StatusCode, r.Text())
	}
	// Ordinary queries and __typename are not affected.
	wantBody(t, e.post(`{"query":"{ __typename hello }"}`), 200, `{"data":{"__typename":"Query","hello":"hello world"}}`)
}

// ---- fuzz -----------------------------------------------------------------------

// introFields lists the fields of the introspection types and the type each returns
// ("" for a leaf), to make queries that select a random subset of them.
var introFields = map[string][][2]string{
	"__Schema": {{"description", ""}, {"types", "__Type"}, {"queryType", "__Type"}, {"mutationType", "__Type"}, {"subscriptionType", "__Type"}, {"directives", "__Directive"}},
	"__Type": {{"kind", ""}, {"name", ""}, {"description", ""}, {"specifiedByURL", ""}, {"fields", "__Field"}, {"interfaces", "__Type"}, {"possibleTypes", "__Type"},
		{"enumValues", "__EnumValue"}, {"inputFields", "__InputValue"}, {"ofType", "__Type"}, {"isOneOf", ""}},
	"__Field":      {{"name", ""}, {"description", ""}, {"args", "__InputValue"}, {"type", "__Type"}, {"isDeprecated", ""}, {"deprecationReason", ""}},
	"__InputValue": {{"name", ""}, {"description", ""}, {"type", "__Type"}, {"defaultValue", ""}, {"isDeprecated", ""}, {"deprecationReason", ""}},
	"__EnumValue":  {{"name", ""}, {"description", ""}, {"isDeprecated", ""}, {"deprecationReason", ""}},
	"__Directive":  {{"name", ""}, {"description", ""}, {"isRepeatable", ""}, {"locations", ""}, {"args", "__InputValue"}},
}

type introGen struct {
	state uint64
	b     strings.Builder
}

func (g *introGen) next(n int) int {
	g.state = g.state*6364136223846793005 + 1442695040888963407
	return int((g.state >> 33) % uint64(n))
}

func (g *introGen) selection(typ string, depth int) {
	g.b.WriteString("{ __typename")
	for _, f := range introFields[typ] {
		if g.next(3) == 0 {
			continue
		}
		g.b.WriteString(" ")
		if g.next(5) == 0 {
			g.b.WriteString("alias" + f[0] + ": ")
		}
		g.b.WriteString(f[0])
		if (f[0] == "fields" || f[0] == "args" || f[0] == "enumValues" || f[0] == "inputFields") && g.next(2) == 0 {
			g.b.WriteString([]string{"(includeDeprecated: true)", "(includeDeprecated: false)", "(includeDeprecated: $d)"}[g.next(3)])
		}
		switch g.next(8) {
		case 0:
			g.b.WriteString(" @skip(if: true)")
		case 1:
			g.b.WriteString(" @include(if: $d)")
		}
		if f[1] != "" {
			if depth <= 0 {
				g.b.WriteString(" { name }")
			} else {
				g.b.WriteString(" ")
				g.selection(f[1], depth-1)
			}
		}
	}
	g.b.WriteString(" }")
}

// FuzzIntrospectionSubsets selects a random subset of the introspection fields, with
// random arguments and directives, and runs it: the executor must not panic and must
// answer with valid JSON.
func FuzzIntrospectionSubsets(f *testing.F) {
	for _, seed := range []uint64{0, 1, 2, 42, 1 << 40, 987654321} {
		f.Add(seed, true)
		f.Add(seed, false)
	}
	engines := []*exec.Engine{engineOf(f, shopSchema()), engineOf(f, abstractSchema())}
	ctx := srverr.WithReporter(context.Background(), func(error) {})
	f.Fuzz(func(t *testing.T, seed uint64, d bool) {
		g := &introGen{state: seed}
		g.b.WriteString("query($d: Boolean = true) { ")
		if g.next(2) == 0 {
			g.b.WriteString("__schema ")
			g.selection("__Schema", 2)
		}
		g.b.WriteString(" t: __type(name: \"")
		g.b.WriteString([]string{"Query", "Item", "Node", "__Type", "Nope", "Int"}[g.next(6)])
		g.b.WriteString("\") ")
		g.selection("__Type", 2)
		g.b.WriteString(" }")
		query := g.b.String()
		for _, e := range engines {
			vars, _ := jsonx.ParseOrdered([]byte(`{"d": ` + map[bool]string{true: "true", false: "false"}[d] + `}`))
			resp := e.Execute(ctx, exec.Request{Query: query, Variables: vars})
			out := resp.JSON()
			if !json.Valid(out) {
				t.Fatalf("invalid JSON for %s: %s", query, out)
			}
			// A generated query may break the nesting limit of the validator; nothing
			// else may be wrong with it.
			for _, re := range resp.Errors {
				if re.Extensions["code"] != exec.CodeValidationFailed {
					t.Fatalf("query %s: %s", query, out)
				}
			}
		}
	})
}
