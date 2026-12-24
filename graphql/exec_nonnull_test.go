package graphql

import (
	"context"
	"errors"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

type nnData struct {
	Name string `json:"name"`
}

type nnA struct {
	A string `json:"a"`
}
type nnB struct {
	B string `json:"b"`
}

func nonNullSchema() *Schema {
	s := NewSchema()
	Field[nnData](s, "fail", func(ctx context.Context, src *nnData, in struct{}) (string, error) {
		return "", errors.New("fail " + src.Name)
	})
	Field[nnData](s, "failN", func(ctx context.Context, src *nnData, in struct{}) (*string, error) {
		return nil, errors.New("failN " + src.Name)
	})
	Field[nnData](s, "ok", func(ctx context.Context, src *nnData, in struct{}) (string, error) {
		return "ok " + src.Name, nil
	})
	Field[nnData](s, "nest", func(ctx context.Context, src *nnData, in struct{}) (*nnData, error) {
		return &nnData{"nested"}, nil
	})
	Field[nnData](s, "nestNN", func(ctx context.Context, src *nnData, in struct{}) (nnData, error) {
		return nnData{"nestedNN"}, nil
	})
	Query(s, "nest", func(ctx context.Context, in struct{}) (*nnData, error) { return &nnData{"n"}, nil })
	Query(s, "nestNN", func(ctx context.Context, in struct{}) (nnData, error) { return nnData{"nn"}, nil })
	Query(s, "list", func(ctx context.Context, in struct{}) ([]nnData, error) { return []nnData{{"0"}, {"1"}}, nil })
	Query(s, "listN", func(ctx context.Context, in struct{}) ([]*nnData, error) { return []*nnData{{"0"}, nil, {"2"}}, nil })
	Query(s, "listNull", func(ctx context.Context, in struct{}) (*[]nnData, error) {
		l := []nnData{{"0"}, {"1"}}
		return &l, nil
	})
	Query(s, "other", func(ctx context.Context, in struct{}) (string, error) { return "other", nil })
	Query(s, "mustFail", func(ctx context.Context, in struct{}) (string, error) { return "", errors.New("must fail") })
	Query(s, "empty", func(ctx context.Context, in struct{}) (schema.Union2[nnA, nnB], error) {
		return schema.Union2[nnA, nnB]{}, nil
	})
	Query(s, "emptyN", func(ctx context.Context, in struct{}) (*schema.Union2[nnA, nnB], error) {
		return &schema.Union2[nnA, nnB]{}, nil
	})
	return s
}

func errAt(msg, locs, path string) string {
	return `{"message":"` + msg + `","locations":[` + locs + `],"path":` + path + `,"extensions":{"code":"INTERNAL_SERVER_ERROR"}}`
}

// nonnull-test.ts: a Non-Null failure nulls the nearest nullable parent, errors are
// reported in the order of the response, and the errors of a subtree that was
// discarded are kept.
func TestNullPropagation(t *testing.T) {
	t.Parallel()
	e := engineOf(t, nonNullSchema())
	checkCases(t, e, []execCase{
		{"nullable field error", `{ nest { failN } }`, "",
			`{"errors":[` + errAt("failN n", `{"line":1,"column":10}`, `["nest","failN"]`) + `],"data":{"nest":{"failN":null}}}`},
		{"Non-Null field error nulls the nullable parent", `{ nest { fail } }`, "",
			`{"errors":[` + errAt("fail n", `{"line":1,"column":10}`, `["nest","fail"]`) + `],"data":{"nest":null}}`},
		{"Non-Null all the way to the root makes data null", `{ nestNN { fail } }`, "",
			`{"errors":[` + errAt("fail nn", `{"line":1,"column":12}`, `["nestNN","fail"]`) + `],"data":null}`},
		{"stops at the first nullable parent", `{ nest { nestNN { fail } } }`, "",
			`{"errors":[` + errAt("fail nestedNN", `{"line":1,"column":19}`, `["nest","nestNN","fail"]`) + `],"data":{"nest":null}}`},
		{"siblings continue", `{ nest { fail } other }`, "",
			`{"errors":[` + errAt("fail n", `{"line":1,"column":10}`, `["nest","fail"]`) + `],"data":{"nest":null,"other":"other"}}`},
		{"errors of a discarded subtree are kept, in the order of the response", `{ nestNN { fail } a: nest { failN } }`, "",
			`{"errors":[` + errAt("fail nn", `{"line":1,"column":12}`, `["nestNN","fail"]`) + `,` +
				errAt("failN n", `{"line":1,"column":29}`, `["a","failN"]`) + `],"data":null}`},
		{"a failing Non-Null root field", `{ mustFail other }`, "",
			`{"errors":[` + errAt("must fail", `{"line":1,"column":3}`, `["mustFail"]`) + `],"data":null}`},
		{"the first error of two that propagate is first", `{ nest { fail ok } mustFail }`, "",
			`{"errors":[` + errAt("fail n", `{"line":1,"column":10}`, `["nest","fail"]`) + `,` +
				errAt("must fail", `{"line":1,"column":20}`, `["mustFail"]`) + `],"data":null}`},
		{"null for a Non-Null union is an error of its own", `{ empty { __typename } }`, "",
			`{"errors":[{"message":"Cannot return null for non-nullable field Query.empty.","locations":[{"line":1,"column":3}],"path":["empty"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":null}`},
		{"null for a nullable union is null", `{ emptyN { __typename } }`, "", `{"data":{"emptyN":null}}`},
	})
}

// lists-test.ts and nonnull-test.ts (the list cases).
func TestListNullability(t *testing.T) {
	t.Parallel()
	e := engineOf(t, nonNullSchema())
	checkCases(t, e, []execCase{
		{"list of Non-Null items: one failing item nulls the list and the field", `{ list { fail } }`, "",
			`{"errors":[` + errAt("fail 0", `{"line":1,"column":10}`, `["list",0,"fail"]`) + `,` +
				errAt("fail 1", `{"line":1,"column":10}`, `["list",1,"fail"]`) + `],"data":null}`},
		{"list of nullable items keeps the list", `{ listN { name } }`, "", `{"data":{"listN":[{"name":"0"},null,{"name":"2"}]}}`},
		{"nullable list of Non-Null items becomes null", `{ listNull { fail } other }`, "",
			`{"errors":[` + errAt("fail 0", `{"line":1,"column":14}`, `["listNull",0,"fail"]`) + `,` +
				errAt("fail 1", `{"line":1,"column":14}`, `["listNull",1,"fail"]`) + `],"data":{"listNull":null,"other":"other"}}`},
		{"a nullable item that fails inside a nullable item", `{ listN { failN } }`, "",
			`{"errors":[` + errAt("failN 0", `{"line":1,"column":11}`, `["listN",0,"failN"]`) + `,` +
				errAt("failN 2", `{"line":1,"column":11}`, `["listN",2,"failN"]`) + `],"data":{"listN":[{"failN":null},null,{"failN":null}]}}`},
	})
}

func TestListValues(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "strs", func(ctx context.Context, in struct{}) ([]string, error) { return []string{"a", "b"}, nil })
	Query(s, "nilSlice", func(ctx context.Context, in struct{}) ([]string, error) { return nil, nil })
	Query(s, "nilPtrSlice", func(ctx context.Context, in struct{}) (*[]string, error) { return nil, nil })
	Query(s, "nested", func(ctx context.Context, in struct{}) ([][]int, error) { return [][]int{{1, 2}, {}, {3}}, nil })
	Query(s, "arr", func(ctx context.Context, in struct{}) ([2]string, error) { return [2]string{"x", "y"}, nil })
	Query(s, "set", func(ctx context.Context, in struct{}) (schema.Set[string], error) {
		return schema.Set[string]{"b": {}, "a": {}, "c": {}}, nil
	})
	Query(s, "ptrs", func(ctx context.Context, in struct{}) ([]*string, error) { return []*string{strPtr("a"), nil}, nil })
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"list", `{ strs }`, "", `{"data":{"strs":["a","b"]}}`},
		{"nil slice is an empty list", `{ nilSlice }`, "", `{"data":{"nilSlice":[]}}`},
		{"nil pointer to a slice is null", `{ nilPtrSlice }`, "", `{"data":{"nilPtrSlice":null}}`},
		{"nested lists", `{ nested }`, "", `{"data":{"nested":[[1,2],[],[3]]}}`},
		{"array", `{ arr }`, "", `{"data":{"arr":["x","y"]}}`},
		{"set is sorted", `{ set }`, "", `{"data":{"set":["a","b","c"]}}`},
		{"nullable items", `{ ptrs }`, "", `{"data":{"ptrs":["a",null]}}`},
	})
}

func TestScalarOutput(t *testing.T) {
	t.Parallel()
	type holder struct {
		Big   int64   `json:"big"`
		Small int8    `json:"small"`
		F     float64 `json:"f"`
		F32   float32 `json:"f32"`
		U     uint32  `json:"u"`
		Nope  *string `json:"nope"`
		ID    ID      `json:"id"`
		OK    bool    `json:"ok"`
		Any   any     `json:"any"`
	}
	s := NewSchema()
	Query(s, "h", func(ctx context.Context, in struct{}) (holder, error) {
		return holder{Big: 3_000_000_000, Small: -3, F: 1.5, F32: 2.5, U: 7, ID: "id-1", OK: true,
			Any: map[string]any{"k": []any{1, "x", nil}}}, nil
	})
	Query(s, "nan", func(ctx context.Context, in struct{}) (float64, error) { return nanValue(), nil })
	Query(s, "u64", func(ctx context.Context, in struct{}) (uint64, error) { return 1 << 40, nil })
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"scalars", `{ h { small f f32 u nope id ok any } }`, "", `{"data":{"h":{"small":-3,"f":1.5,"f32":2.5,"u":7,"nope":null,"id":"id-1","ok":true,"any":{"k":[1,"x",null]}}}}`},
		{"Int beyond 32 bits is an error of the field", `{ h { big } }`, "",
			`{"errors":[` + errAt("Int cannot represent non 32-bit signed integer value: 3000000000", `{"line":1,"column":7}`, `["h","big"]`) + `],"data":null}`},
		{"NaN", `{ nan }`, "", `{"errors":[` + errAt("Float cannot represent non numeric value: NaN", `{"line":1,"column":3}`, `["nan"]`) + `],"data":null}`},
		{"uint64 beyond 32 bits", `{ u64 }`, "", `{"errors":[` + errAt("Int cannot represent non 32-bit signed integer value: 1099511627776", `{"line":1,"column":3}`, `["u64"]`) + `],"data":null}`},
	})
}
