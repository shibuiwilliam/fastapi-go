package graphql

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The coercion of variables and arguments and the executor must not panic and must
// always answer with valid JSON, whatever the values are (the parser of the query is
// gqlparser's and is not what is fuzzed here).

var fuzzQueries = []string{
	`query ($v: tObjInput) { object(input: $v) }`,
	`query ($v: tNestedInput) { nested(input: $v) }`,
	`query ($v: String) { nullable(input: $v) }`,
	`query ($v: String!) { nonNull(input: $v) }`,
	`query ($v: String = "d") { withDefault(input: $v) }`,
	`query ($v: [String]) { list(input: $v) }`,
	`query ($v: [String!]) { listNN(input: $v) }`,
	`query ($v: [String]!) { nnList(input: $v) }`,
	`query ($v: [String!]!) { nnListNN(input: $v) }`,
	`query ($v: tColor) { color(color: $v) }`,
	`query ($v: Int) { number(n: $v) }`,
	`query ($v: Float) { float(x: $v) }`,
	`query ($v: Boolean) { flag(b: $v) }`,
	`query ($v: ID) { ident(id: $v) }`,
	`query ($v: JSON) { json(v: $v) }`,
	`query ($v: Date) { when(at: $v) }`,
	`query ($v: Boolean!) { nullable @include(if: $v) nonNull(input: "x") @skip(if: $v) }`,
}

func fuzzEngine(tb testing.TB) *exec.Engine {
	tb.Helper()
	return engineOf(tb, variablesSchema())
}

func FuzzVariableCoercion(f *testing.F) {
	for _, v := range []string{
		`{"v": {"a": "x", "b": ["y", null], "c": "z"}}`, `{"v": {"name": "n", "inner": {"c": "q"}}}`, `{"v": null}`, `{"v": 1}`,
		`{"v": 1.5}`, `{"v": 3000000000}`, `{"v": 123456789012345678901234567890}`, `{"v": "RED"}`, `{"v": [1, "a", null, [2]]}`,
		`{"v": true}`, `{"v": "2024-02-29"}`, `{"v": {"x": {"y": [{}]}}}`, `{}`, `{"v": ""}`, `{"v": -0}`, `{"v": 1e999}`, `[]`, `"x"`,
	} {
		for i := range fuzzQueries {
			f.Add(i, v)
		}
	}
	e := fuzzEngine(f)
	ctx := srverr.WithReporter(context.Background(), func(error) {})
	f.Fuzz(func(t *testing.T, which int, vars string) {
		q := fuzzQueries[((which%len(fuzzQueries))+len(fuzzQueries))%len(fuzzQueries)]
		v, err := jsonx.ParseOrdered([]byte(vars))
		if err != nil {
			return
		}
		resp := e.Execute(ctx, exec.Request{Query: q, Variables: v})
		out := resp.JSON()
		if !json.Valid(out) {
			t.Fatalf("invalid JSON %q for %q with %q", out, q, vars)
		}
		if again := e.Execute(ctx, exec.Request{Query: q, Variables: v}).JSON(); string(again) != string(out) {
			t.Fatalf("not deterministic: %s vs %s", out, again)
		}
	})
}

// FuzzLiteralArguments puts a fuzzed value in the argument of a field.
func FuzzLiteralArguments(f *testing.F) {
	for _, v := range []string{`{a: "x", c: "y"}`, `null`, `[1, 2]`, `"s"`, `1.5`, `RED`, `{c: 1}`, `[[]]`, `{b: ["x", null], c: ""}`, `3000000000`, `$v`, `{a: $v, c: "x"}`} {
		for i := 0; i < 8; i++ {
			f.Add(i, v)
		}
	}
	e := fuzzEngine(f)
	ctx := srverr.WithReporter(context.Background(), func(error) {})
	fields := []string{"object(input: %s)", "nullable(input: %s)", "list(input: %s)", "color(color: %s)", "number(n: %s)", "float(x: %s)", "json(v: %s)", "nnListNN(input: %s)"}
	f.Fuzz(func(t *testing.T, which int, lit string) {
		field := fields[((which%len(fields))+len(fields)-0)%len(fields)]
		q := "query ($v: String) { " + sprintfLit(field, lit) + " }"
		resp := e.Execute(ctx, exec.Request{Query: q, Variables: map[string]any{"v": "var"}})
		if out := resp.JSON(); !json.Valid(out) {
			t.Fatalf("invalid JSON %q for %q", out, q)
		}
	})
}

func sprintfLit(format, lit string) string {
	for i := 0; i+1 < len(format); i++ {
		if format[i] == '%' && format[i+1] == 's' {
			return format[:i] + lit + format[i+2:]
		}
	}
	return format
}
