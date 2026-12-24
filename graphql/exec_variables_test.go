package graphql

import (
	"context"
	"fmt"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type tColor string

func (tColor) EnumValues() []any { return []any{"RED", "GREEN", "BLUE"} }

type tObj struct {
	A *string    `json:"a"`
	B *[]*string `json:"b"`
	C string     `json:"c"`
}

type tNested struct {
	Name  string `json:"name"`
	Inner *tObj  `json:"inner"`
}

func show(v any) string {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func optState[T any](o schema.Opt[T]) string {
	switch {
	case o.IsNull():
		return "null"
	case o.IsSet():
		v, _ := o.Get()
		return "value:" + show(v)
	}
	return "unset"
}

func variablesSchema() *Schema {
	s := NewSchema()
	str := func(ctx context.Context, v any) (string, error) { return show(v), nil }
	Query(s, "object", func(ctx context.Context, in struct {
		Input *tObj `arg:"input"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "nested", func(ctx context.Context, in struct {
		Input *tNested `arg:"input"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "nullable", func(ctx context.Context, in struct {
		Input schema.Opt[string] `arg:"input"`
	}) (string, error) {
		return optState(in.Input), nil
	})
	Query(s, "nonNull", func(ctx context.Context, in struct {
		Input string `arg:"input"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "withDefault", func(ctx context.Context, in struct {
		Input string `arg:"input" default:"Hello World"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "list", func(ctx context.Context, in struct {
		Input schema.Opt[[]*string] `arg:"input"`
	}) (string, error) {
		return optState(in.Input), nil
	})
	Query(s, "listNN", func(ctx context.Context, in struct {
		Input *[]string `arg:"input"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "nnList", func(ctx context.Context, in struct {
		Input []*string `arg:"input"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "nnListNN", func(ctx context.Context, in struct {
		Input []string `arg:"input"`
	}) (string, error) {
		return str(ctx, in.Input)
	})
	Query(s, "color", func(ctx context.Context, in struct {
		Color *tColor `arg:"color"`
	}) (string, error) {
		return str(ctx, in.Color)
	})
	Query(s, "number", func(ctx context.Context, in struct {
		N *int `arg:"n"`
	}) (string, error) {
		return str(ctx, in.N)
	})
	Query(s, "float", func(ctx context.Context, in struct {
		X *float64 `arg:"x"`
	}) (string, error) {
		return str(ctx, in.X)
	})
	Query(s, "flag", func(ctx context.Context, in struct {
		B *bool `arg:"b"`
	}) (string, error) {
		return str(ctx, in.B)
	})
	Query(s, "ident", func(ctx context.Context, in struct {
		ID *ID `arg:"id"`
	}) (string, error) {
		return str(ctx, in.ID)
	})
	Query(s, "json", func(ctx context.Context, in struct {
		V any `arg:"v"`
	}) (string, error) {
		return str(ctx, in.V)
	})
	Query(s, "when", func(ctx context.Context, in struct {
		At *schema.Date `arg:"at"`
	}) (string, error) {
		return str(ctx, in.At)
	})
	return s
}

func varErr(msg, locs string) string {
	return `{"errors":[{"message":` + show(msg) + `,"locations":[` + locs + `],"extensions":{"code":"BAD_USER_INPUT"}}]}`
}

// variables-test.ts: coercion of the variables, the wording of the errors and the
// values that reach the resolver.
func TestVariablesAndLiterals(t *testing.T) {
	t.Parallel()
	e := engineOf(t, variablesSchema())
	const doc = `query ($input: tObjInput) { object(input: $input) }`
	checkCases(t, e, []execCase{
		// input objects: literals
		{"object literal", `{ object(input: {a: "foo", b: ["bar"], c: "baz"}) }`, "", `{"data":{"object":"{\"a\":\"foo\",\"b\":[\"bar\"],\"c\":\"baz\"}"}}`},
		{"single value becomes a list in a literal", `{ object(input: {a: "foo", b: "bar", c: "baz"}) }`, "", `{"data":{"object":"{\"a\":\"foo\",\"b\":[\"bar\"],\"c\":\"baz\"}"}}`},
		{"null in a nullable position", `{ object(input: {a: null, c: "baz"}) }`, "", `{"data":{"object":"{\"a\":null,\"b\":null,\"c\":\"baz\"}"}}`},
		// input objects: variables
		{"object variable", doc, `{"input": {"a": "foo", "b": ["bar"], "c": "baz"}}`, `{"data":{"object":"{\"a\":\"foo\",\"b\":[\"bar\"],\"c\":\"baz\"}"}}`},
		{"single value becomes a list in a variable", doc, `{"input": {"a": "foo", "b": "bar", "c": "baz"}}`, `{"data":{"object":"{\"a\":\"foo\",\"b\":[\"bar\"],\"c\":\"baz\"}"}}`},
		{"variable inside a literal object", `query ($a: String) { object(input: {a: $a, c: "x"}) }`, `{"a": "foo"}`, `{"data":{"object":"{\"a\":\"foo\",\"b\":null,\"c\":\"x\"}"}}`},
		{"absent variable inside a literal object is absent", `query ($a: String) { object(input: {a: $a, c: "x"}) }`, ``, `{"data":{"object":"{\"a\":null,\"b\":null,\"c\":\"x\"}"}}`},
		{"nested object", `{ nested(input: {name: "n", inner: {c: "z"}}) }`, "", `{"data":{"nested":"{\"name\":\"n\",\"inner\":{\"a\":null,\"b\":null,\"c\":\"z\"}}"}}`},
		// errors of input objects
		{"object is not an object", doc, `{"input": "foo bar"}`,
			varErr(`Variable "$input" got invalid value "foo bar"; Expected type "tObjInput" to be an object.`, `{"line":1,"column":8}`)},
		{"missing nested Non-Null", doc, `{"input": {"a": "foo", "b": "bar"}}`,
			varErr(`Variable "$input" got invalid value {"a":"foo","b":"bar"}; Field "c" of required type "String!" was not provided.`, `{"line":1,"column":8}`)},
		{"unknown field", doc, `{"input": {"a": "foo", "b": "bar", "c": "baz", "extra": "dog"}}`,
			varErr(`Variable "$input" got invalid value {"a":"foo","b":"bar","c":"baz","extra":"dog"}; Field "extra" is not defined by type "tObjInput".`, `{"line":1,"column":8}`)},
		{"unknown field with a suggestion", doc, `{"input": {"c": "x", "aa": "y"}}`,
			varErr(`Variable "$input" got invalid value {"c":"x","aa":"y"}; Field "aa" is not defined by type "tObjInput". Did you mean "a"?`, `{"line":1,"column":8}`)},
		{"error inside a field has the path", doc, `{"input": {"c": 1}}`,
			varErr(`Variable "$input" got invalid value 1 at "input.c"; String cannot represent a non string value: 1`, `{"line":1,"column":8}`)},
		{"error inside a list has the index", doc, `{"input": {"c": "x", "b": ["a", 2]}}`,
			varErr(`Variable "$input" got invalid value 2 at "input.b[1]"; String cannot represent a non string value: 2`, `{"line":1,"column":8}`)},
		{"several errors are all reported, in the order of the fields", doc, `{"input": {"b": [1, 2]}}`,
			`{"errors":[` +
				`{"message":"Variable \"$input\" got invalid value 1 at \"input.b[0]\"; String cannot represent a non string value: 1","locations":[{"line":1,"column":8}],"extensions":{"code":"BAD_USER_INPUT"}},` +
				`{"message":"Variable \"$input\" got invalid value 2 at \"input.b[1]\"; String cannot represent a non string value: 2","locations":[{"line":1,"column":8}],"extensions":{"code":"BAD_USER_INPUT"}},` +
				`{"message":"Variable \"$input\" got invalid value {\"b\":[1,2]}; Field \"c\" of required type \"String!\" was not provided.","locations":[{"line":1,"column":8}],"extensions":{"code":"BAD_USER_INPUT"}}]}`},
		// Non-Null variables
		{"Non-Null variable provided", `query ($v: String!) { nonNull(input: $v) }`, `{"v": "x"}`, `{"data":{"nonNull":"\"x\""}}`},
		{"Non-Null variable not provided", `query ($v: String!) { nonNull(input: $v) }`, ``,
			varErr(`Variable "$v" of required type "String!" was not provided.`, `{"line":1,"column":8}`)},
		{"Non-Null variable is null", `query ($v: String!) { nonNull(input: $v) }`, `{"v": null}`,
			varErr(`Variable "$v" of non-null type "String!" must not be null.`, `{"line":1,"column":8}`)},
		{"Non-Null variable with a default and no value", `query ($v: String! = "d") { nonNull(input: $v) }`, ``, `{"data":{"nonNull":"\"d\""}}`},
		{"Non-Null argument with a nullable variable", `query ($v: String) { nonNull(input: $v) }`, `{"v": "x"}`,
			`{"errors":[{"message":"Variable \"$v\" of type \"String\" used in position expecting type \"String!\".","locations":[{"line":1,"column":37}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`},
		// nullable and absent
		{"absent is unset", `{ nullable }`, "", `{"data":{"nullable":"unset"}}`},
		{"literal null is null", `{ nullable(input: null) }`, "", `{"data":{"nullable":"null"}}`},
		{"literal value", `{ nullable(input: "x") }`, "", `{"data":{"nullable":"value:\"x\""}}`},
		{"variable not provided is unset", `query ($v: String) { nullable(input: $v) }`, "", `{"data":{"nullable":"unset"}}`},
		{"variable null is null", `query ($v: String) { nullable(input: $v) }`, `{"v": null}`, `{"data":{"nullable":"null"}}`},
		{"variable value", `query ($v: String) { nullable(input: $v) }`, `{"v": "x"}`, `{"data":{"nullable":"value:\"x\""}}`},
		{"variable default is used when absent", `query ($v: String = "d") { nullable(input: $v) }`, "", `{"data":{"nullable":"value:\"d\""}}`},
		{"variable default is not used for null", `query ($v: String = "d") { nullable(input: $v) }`, `{"v": null}`, `{"data":{"nullable":"null"}}`},
		// defaults of arguments (stage two)
		{"argument default", `{ withDefault }`, "", `{"data":{"withDefault":"\"Hello World\""}}`},
		{"argument default is replaced", `{ withDefault(input: "x") }`, "", `{"data":{"withDefault":"\"x\""}}`},
		{"argument default and a variable that is not provided", `query ($v: String) { withDefault(input: $v) }`, "", `{"data":{"withDefault":"\"Hello World\""}}`},
		// lists
		{"list variable", `query ($l: [String]) { list(input: $l) }`, `{"l": ["A", null, "B"]}`, `{"data":{"list":"value:[\"A\",null,\"B\"]"}}`},
		{"list variable null", `query ($l: [String]) { list(input: $l) }`, `{"l": null}`, `{"data":{"list":"null"}}`},
		{"single value for a list variable", `query ($l: [String]) { list(input: $l) }`, `{"l": "A"}`, `{"data":{"list":"value:[\"A\"]"}}`},
		{"list literal", `{ list(input: ["A", null, "B"]) }`, "", `{"data":{"list":"value:[\"A\",null,\"B\"]"}}`},
		{"Non-Null items reject null", `query ($l: [String!]) { listNN(input: $l) }`, `{"l": ["A", null, "B"]}`,
			varErr(`Variable "$l" got invalid value null at "l[1]"; Expected non-nullable type "String!" not to be null.`, `{"line":1,"column":8}`)},
		{"Non-Null list not provided", `query ($l: [String]!) { nnList(input: $l) }`, "",
			varErr(`Variable "$l" of required type "[String]!" was not provided.`, `{"line":1,"column":8}`)},
		{"Non-Null list and items", `query ($l: [String!]!) { nnListNN(input: $l) }`, `{"l": ["A"]}`, `{"data":{"nnListNN":"[\"A\"]"}}`},
		// scalars
		{"Int", `query ($n: Int) { number(n: $n) }`, `{"n": 5}`, `{"data":{"number":"5"}}`},
		{"Int given as a whole float", `query ($n: Int) { number(n: $n) }`, `{"n": 5.0}`, `{"data":{"number":"5"}}`},
		{"Int not an integer", `query ($n: Int) { number(n: $n) }`, `{"n": 1.5}`, varErr(`Variable "$n" got invalid value 1.5; Int cannot represent non-integer value: 1.5`, `{"line":1,"column":8}`)},
		{"Int given a string", `query ($n: Int) { number(n: $n) }`, `{"n": "1"}`, varErr(`Variable "$n" got invalid value "1"; Int cannot represent non-integer value: "1"`, `{"line":1,"column":8}`)},
		{"Int given a bool", `query ($n: Int) { number(n: $n) }`, `{"n": true}`, varErr(`Variable "$n" got invalid value true; Int cannot represent non-integer value: true`, `{"line":1,"column":8}`)},
		{"Int beyond 32 bits", `query ($n: Int) { number(n: $n) }`, `{"n": 3000000000}`, varErr(`Variable "$n" got invalid value 3000000000; Int cannot represent non 32-bit signed integer value: 3000000000`, `{"line":1,"column":8}`)},
		{"Int beyond 64 bits", `query ($n: Int) { number(n: $n) }`, `{"n": 123456789012345678901234567890}`, varErr(`Variable "$n" got invalid value 123456789012345678901234567890; Int cannot represent non 32-bit signed integer value: 123456789012345678901234567890`, `{"line":1,"column":8}`)},
		{"Float given an int", `query ($x: Float) { float(x: $x) }`, `{"x": 2}`, `{"data":{"float":"2"}}`},
		{"Float", `query ($x: Float) { float(x: $x) }`, `{"x": 2.5}`, `{"data":{"float":"2.5"}}`},
		{"Float given a string", `query ($x: Float) { float(x: $x) }`, `{"x": "x"}`, varErr(`Variable "$x" got invalid value "x"; Float cannot represent non numeric value: "x"`, `{"line":1,"column":8}`)},
		{"Boolean given an int", `query ($b: Boolean) { flag(b: $b) }`, `{"b": 1}`, varErr(`Variable "$b" got invalid value 1; Boolean cannot represent a non boolean value: 1`, `{"line":1,"column":8}`)},
		{"Boolean", `query ($b: Boolean) { flag(b: $b) }`, `{"b": false}`, `{"data":{"flag":"false"}}`},
		{"String given an int", `query ($v: String) { nullable(input: $v) }`, `{"v": 1}`, varErr(`Variable "$v" got invalid value 1; String cannot represent a non string value: 1`, `{"line":1,"column":8}`)},
		{"ID given a string", `query ($i: ID) { ident(id: $i) }`, `{"i": "abc"}`, `{"data":{"ident":"\"abc\""}}`},
		{"ID given an int", `query ($i: ID) { ident(id: $i) }`, `{"i": 42}`, `{"data":{"ident":"\"42\""}}`},
		{"ID given a bool", `query ($i: ID) { ident(id: $i) }`, `{"i": true}`, varErr(`Variable "$i" got invalid value true; ID cannot represent value: true`, `{"line":1,"column":8}`)},
		{"ID literal int", `{ ident(id: 7) }`, "", `{"data":{"ident":"\"7\""}}`},
		// enums
		{"enum literal", `{ color(color: GREEN) }`, "", `{"data":{"color":"\"GREEN\""}}`},
		{"enum variable", `query ($c: tColor) { color(color: $c) }`, `{"c": "BLUE"}`, `{"data":{"color":"\"BLUE\""}}`},
		{"enum unknown value", `query ($c: tColor) { color(color: $c) }`, `{"c": "PURPLE"}`, varErr(`Variable "$c" got invalid value "PURPLE"; Value "PURPLE" does not exist in "tColor" enum.`, `{"line":1,"column":8}`)},
		{"enum with a suggestion", `query ($c: tColor) { color(color: $c) }`, `{"c": "red"}`, varErr(`Variable "$c" got invalid value "red"; Value "red" does not exist in "tColor" enum. Did you mean the enum value "RED"?`, `{"line":1,"column":8}`)},
		{"enum not a string", `query ($c: tColor) { color(color: $c) }`, `{"c": 1}`, varErr(`Variable "$c" got invalid value 1; Enum "tColor" cannot represent non-string value: 1.`, `{"line":1,"column":8}`)},
		// JSON and custom scalars
		{"JSON variable", `query ($v: JSON) { json(v: $v) }`, `{"v": {"a": [1, "x", null], "b": 1.5}}`, `{"data":{"json":"{\"a\":[1,\"x\",null],\"b\":1.5}"}}`},
		{"JSON literal", `{ json(v: {a: [1, "x", null, true, ENUM], b: 2.5}) }`, "", `{"data":{"json":"{\"a\":[1,\"x\",null,true,\"ENUM\"],\"b\":2.5}"}}`},
		{"custom scalar", `query ($d: Date) { when(at: $d) }`, `{"d": "2024-02-29"}`, `{"data":{"when":"\"2024-02-29\""}}`},
		{"custom scalar given a number", `query ($d: Date) { when(at: $d) }`, `{"d": 5}`, varErr(`Variable "$d" got invalid value 5; Date cannot represent a non string value: 5`, `{"line":1,"column":8}`)},
		// unprovided variables map entries that are not variables are ignored
		{"extra variables are ignored", `query ($v: String) { nullable(input: $v) }`, `{"v": "a", "other": 1}`, `{"data":{"nullable":"value:\"a\""}}`},
	})
}

// The second stage: the REST decoder checks what GraphQL types cannot say, and the
// error is a field error that carries the 422 detail.
func TestArgumentValidationErrors(t *testing.T) {
	t.Parallel()
	type pageIn struct {
		First int          `arg:"first" ge:"1" le:"100"`
		Name  string       `arg:"name" min_length:"2" default:"ab"`
		Day   *schema.Date `arg:"day"`
	}
	s := NewSchema()
	Query(s, "page", func(ctx context.Context, in pageIn) (string, error) { return fmt.Sprint(in.First, in.Name), nil })
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"valid", `{ page(first: 5) }`, "", `{"data":{"page":"5ab"}}`},
		{"ge", `{ page(first: 0) }`, "",
			`{"errors":[{"message":"args.first: Input should be greater than or equal to 1","locations":[{"line":1,"column":3}],"path":["page"],"extensions":{"code":"BAD_USER_INPUT","detail":[{"type":"greater_than_equal","loc":["args","first"],"msg":"Input should be greater than or equal to 1","input":0,"ctx":{"ge":1}}]}}],"data":null}`},
		{"two errors", `{ page(first: 500, name: "x") }`, "",
			`{"errors":[{"message":"args.first: Input should be less than or equal to 100 (and 1 more errors)","locations":[{"line":1,"column":3}],"path":["page"],"extensions":{"code":"BAD_USER_INPUT","detail":[` +
				`{"type":"less_than_equal","loc":["args","first"],"msg":"Input should be less than or equal to 100","input":500,"ctx":{"le":100}},` +
				`{"type":"string_too_short","loc":["args","name"],"msg":"String should have at least 2 characters","input":"x","ctx":{"min_length":2}}]}}],"data":null}`},
		{"format of a custom scalar", `{ page(first: 1, day: "not a date") }`, "",
			`{"errors":[{"message":"args.day: Input should be a valid date or datetime, invalid character in year","locations":[{"line":1,"column":3}],"path":["page"],"extensions":{"code":"BAD_USER_INPUT","detail":[{"type":"date_from_datetime_parsing","loc":["args","day"],"msg":"Input should be a valid date or datetime, invalid character in year","input":"not a date","ctx":{"error":"invalid character in year"}}]}}],"data":null}`},
	})
}
