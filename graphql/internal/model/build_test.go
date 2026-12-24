package model

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Fixture types.

type tGenre string

func (tGenre) EnumValues() []any { return []any{"FICTION", "POETRY"} }

type tPrio int

func (tPrio) EnumValues() []any          { return []any{1, 2, 3} }
func (tPrio) GraphQLEnumNames() []string { return []string{"LOW", "MEDIUM", "HIGH"} }

type tBadEnum int

func (tBadEnum) EnumValues() []any { return []any{1, 2} }

type tSlug struct{ s string }

func (s tSlug) MarshalText() ([]byte, error)  { return []byte(s.s), nil }
func (s *tSlug) UnmarshalText(b []byte) error { s.s = string(b); return nil }

type tAuthor struct {
	Name  string   `json:"name"`
	Books []*tBook `json:"books"`
}

type tBook struct {
	Title  string    `json:"title"`
	Author *tAuthor  `json:"author"`
	Genre  tGenre    `json:"genre"`
	Pages  int       `json:"page_count"`
	Tags   []string  `json:"tags"`
	Hidden string    `json:"-"`
	secret string    //nolint:unused
	Slug   tSlug     `json:"slug"`
	When   time.Time `json:"published_at"`
}

type tBookFilter struct {
	Genre    *tGenre `json:"genre"`
	MinPages int     `json:"min_pages" default:"0"`
}

func cfg() Config {
	return Config{AutoCamelCase: true, IDType: typeOf[testID](), UploadType: typeOf[uploadFileLike]()}
}

func mustBuild(t *testing.T, b *Builder) *Schema {
	t.Helper()
	s, err := b.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return s
}

func rootField(t *testing.T, s *Schema, name string) *Field {
	t.Helper()
	d := s.Def("Query")
	if d == nil {
		t.Fatalf("no Query type in\n%s", s.SDL)
	}
	for _, f := range d.Fields {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no field %s in Query", name)
	return nil
}

func TestSDLOrderAndFormat(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "books", typeOf[[]tBook](), []ArgSpec{{Name: "filter", Type: typeOf[*tBookFilter]()}}, FieldMeta{})
	s := mustBuild(t, b)
	want := `type Query {
  books(filter: tBookFilterInput): [tBook!]!
}

type tBook {
  title: String!
  author: tAuthor
  genre: tGenre!
  pageCount: Int!
  tags: [String!]!
  slug: tSlug!
  publishedAt: DateTime!
}

type tAuthor {
  name: String!
  books: [tBook]!
}

enum tGenre {
  FICTION
  POETRY
}

scalar tSlug

scalar DateTime @specifiedBy(url: "https://scalars.graphql.org/andimarek/date-time")

input tBookFilterInput {
  genre: tGenre
  minPages: Int! = 0
}
`
	if s.SDL != want {
		t.Errorf("SDL mismatch\n--- got ---\n%s\n--- want ---\n%s", s.SDL, want)
	}
}

func TestOutputTypeMapping(t *testing.T) {
	t.Parallel()
	type unionA struct{ A int }
	type unionB struct{ B int }
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"bool", typeOf[bool](), "Boolean!"},
		{"int", typeOf[int](), "Int!"},
		{"int64", typeOf[int64](), "Int!"},
		{"uint8", typeOf[uint8](), "Int!"},
		{"float32", typeOf[float32](), "Float!"},
		{"float64", typeOf[float64](), "Float!"},
		{"string", typeOf[string](), "String!"},
		{"named string", typeOf[testID](), "ID!"},
		{"time", typeOf[time.Time](), "DateTime!"},
		{"duration", typeOf[time.Duration](), "Duration!"},
		{"date", typeOf[schema.Date](), "Date!"},
		{"time of day", typeOf[schema.TimeOfDay](), "Time!"},
		{"uuid", typeOf[schema.UUID](), "UUID!"},
		{"addr", typeOf[netip.Addr](), "IPAddress!"},
		{"prefix", typeOf[netip.Prefix](), "IPNetwork!"},
		{"url", typeOf[url.URL](), "URL!"},
		{"http url", typeOf[schema.HTTPURL](), "URL!"},
		{"any url", typeOf[schema.AnyURL](), "URL!"},
		{"email", typeOf[schema.Email](), "String!"},
		{"any", typeOf[any](), "JSON"},
		{"raw message", typeOf[json.RawMessage](), "JSON"},
		{"map", typeOf[map[string]int](), "JSON"},
		{"void", typeOf[struct{}](), "Void"},
		{"pointer", typeOf[*int](), "Int"},
		{"pointer to pointer", typeOf[**int](), "Int"},
		{"opt", typeOf[schema.Opt[int]](), "Int"},
		{"opt of list", typeOf[schema.Opt[[]int]](), "[Int!]"},
		{"slice", typeOf[[]int](), "[Int!]!"},
		{"pointer to slice", typeOf[*[]int](), "[Int!]"},
		{"slice of pointers", typeOf[[]*int](), "[Int]!"},
		{"nested slice", typeOf[[][]int](), "[[Int!]!]!"},
		{"array", typeOf[[3]int](), "[Int!]!"},
		{"set", typeOf[schema.Set[string]](), "[String!]!"},
		{"object", typeOf[tAuthor](), "tAuthor!"},
		{"object pointer", typeOf[*tAuthor](), "tAuthor"},
		{"object list", typeOf[[]tAuthor](), "[tAuthor!]!"},
		{"enum", typeOf[tGenre](), "tGenre!"},
		{"int enum", typeOf[tPrio](), "tPrio!"},
		{"text scalar", typeOf[tSlug](), "tSlug!"},
		{"generic", typeOf[Page[tAuthor]](), "tAuthorPage!"},
		{"auto union", typeOf[schema.Union2[unionA, unionB]](), "unionAunionB!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(cfg())
			b.Root(OpQuery, "f", tt.typ, nil, FieldMeta{})
			s := mustBuild(t, b)
			if got := rootField(t, s, "f").Type.String(); got != tt.want {
				t.Errorf("got %s, want %s\n%s", got, tt.want, s.SDL)
			}
		})
	}
}

func TestOutputTypeErrors(t *testing.T) {
	t.Parallel()
	type unionA struct{ A int }
	type withIface struct{ S fmt.Stringer }
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"bytes", typeOf[[]byte](), "[]byte"},
		{"chan", typeOf[chan int](), "chan"},
		{"func", typeOf[func()](), "func"},
		{"error", typeOf[error](), "interface"},
		{"unregistered interface", typeOf[fmt.Stringer](), "graphql.Union or graphql.Interface"},
		{"anonymous struct", typeOf[struct{ X int }](), "anonymous struct"},
		{"upload", typeOf[*uploadFileLike](), "input-only"},
		{"union with scalar", typeOf[schema.Union2[unionA, int]](), "JSON"},
		{"interface field", typeOf[withIface](), "graphql.Union or graphql.Interface"},
		{"enum without names", typeOf[tBadEnum](), "GraphQLEnumNames"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(cfg())
			b.Root(OpQuery, "f", tt.typ, nil, FieldMeta{})
			_, err := b.Build()
			if err == nil {
				t.Fatal("want a Build error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestInputTypeMapping(t *testing.T) {
	t.Parallel()
	s := func(v string) *string { return &v }
	type nested struct {
		A int `json:"a"`
	}
	tests := []struct {
		name string
		arg  ArgSpec
		want string // the argument as printed in the SDL
	}{
		{"int", ArgSpec{Name: "a", Type: typeOf[int]()}, "a: Int!"},
		{"pointer", ArgSpec{Name: "a", Type: typeOf[*int]()}, "a: Int"},
		{"pointer required", ArgSpec{Name: "a", Type: typeOf[*int](), Required: true}, "a: Int"},
		{"pointer default", ArgSpec{Name: "a", Type: typeOf[*int](), Default: s("5")}, "a: Int = 5"},
		{"value default", ArgSpec{Name: "a", Type: typeOf[int](), Default: s("10")}, "a: Int! = 10"},
		{"opt", ArgSpec{Name: "a", Type: typeOf[schema.Opt[int]]()}, "a: Int"},
		{"opt default is not nullable", ArgSpec{Name: "a", Type: typeOf[schema.Opt[int]](), Default: s("5")}, "a: Int! = 5"},
		{"null default", ArgSpec{Name: "a", Type: typeOf[*int](), Default: s("null")}, "a: Int = null"},
		{"slice", ArgSpec{Name: "a", Type: typeOf[[]string]()}, "a: [String!]!"},
		{"slice of pointers", ArgSpec{Name: "a", Type: typeOf[[]*string]()}, "a: [String]!"},
		{"list default", ArgSpec{Name: "a", Type: typeOf[[]int](), Default: s("[1, 2]")}, "a: [Int!]! = [1, 2]"},
		{"string default", ArgSpec{Name: "a", Type: typeOf[string](), Default: s(`he said "hi"`)}, `a: String! = "he said \"hi\""`},
		{"float default", ArgSpec{Name: "a", Type: typeOf[float64](), Default: s("1.0")}, "a: Float! = 1"},
		{"float default fraction", ArgSpec{Name: "a", Type: typeOf[float64](), Default: s("2.5")}, "a: Float! = 2.5"},
		{"bool default", ArgSpec{Name: "a", Type: typeOf[bool](), Default: s("true")}, "a: Boolean! = true"},
		{"enum default", ArgSpec{Name: "a", Type: typeOf[tGenre](), Default: s("POETRY")}, "a: tGenre! = POETRY"},
		{"int enum default", ArgSpec{Name: "a", Type: typeOf[tPrio](), Default: s("2")}, "a: tPrio! = MEDIUM"},
		{"id default integer-like is an Int literal", ArgSpec{Name: "a", Type: typeOf[testID](), Default: s("5")}, "a: ID! = 5"},
		{"id default string", ArgSpec{Name: "a", Type: typeOf[testID](), Default: s("x1")}, `a: ID! = "x1"`},
		{"json default", ArgSpec{Name: "a", Type: typeOf[map[string]any](), Default: s(`{"b": [1, "x"], "a": null}`)}, `a: JSON! = {b: [1, "x"], a: null}`},
		{"input object", ArgSpec{Name: "a", Type: typeOf[nested]()}, "a: nestedInput!"},
		{"input object default", ArgSpec{Name: "a", Type: typeOf[nested](), Default: s(`{"a": 3}`)}, "a: nestedInput! = {a: 3}"},
		{"description", ArgSpec{Name: "a", Type: typeOf[int](), Description: "An arg"}, "a: Int!"},
		{"deprecated optional", ArgSpec{Name: "a", Type: typeOf[*int](), Deprecated: s("")}, "a: Int @deprecated"},
		{"deprecated with reason", ArgSpec{Name: "a", Type: typeOf[*int](), Deprecated: s("Use b")}, `a: Int @deprecated(reason: "Use b")`},
		{"deprecated with the default reason", ArgSpec{Name: "a", Type: typeOf[*int](), Deprecated: s("No longer supported")}, "a: Int @deprecated"},
		{"upload", ArgSpec{Name: "a", Type: typeOf[*uploadFileLike]()}, "a: Upload"},
		{"upload list", ArgSpec{Name: "a", Type: typeOf[[]*uploadFileLike]()}, "a: [Upload!]!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(cfg())
			b.Root(OpQuery, "f", typeOf[int](), []ArgSpec{tt.arg}, FieldMeta{})
			s := mustBuild(t, b)
			if !strings.Contains(s.SDL, tt.want) {
				t.Errorf("SDL does not contain %q:\n%s", tt.want, s.SDL)
			}
		})
	}
}

func TestInputTypeErrors(t *testing.T) {
	t.Parallel()
	s := func(v string) *string { return &v }
	type withIface struct{ S fmt.Stringer }
	type unionA struct{ A int }
	type unionB struct{ B int }
	tests := []struct {
		name string
		arg  ArgSpec
		want string
	}{
		{"interface", ArgSpec{Name: "a", Type: typeOf[fmt.Stringer]()}, "input"},
		{"union", ArgSpec{Name: "a", Type: typeOf[schema.Union2[unionA, unionB]]()}, "input"},
		{"bytes", ArgSpec{Name: "a", Type: typeOf[[]byte]()}, "[]byte"},
		{"object with an interface field", ArgSpec{Name: "a", Type: typeOf[withIface]()}, "input"},
		{"deprecated required", ArgSpec{Name: "a", Type: typeOf[int](), Deprecated: s("")}, "required"},
		{"bad default", ArgSpec{Name: "a", Type: typeOf[int](), Default: s("x")}, "default"},
		{"unknown enum default", ArgSpec{Name: "a", Type: typeOf[tGenre](), Default: s("NOPE")}, "default"},
		{"invalid name", ArgSpec{Name: "1a", Type: typeOf[int]()}, "invalid"},
		{"upload default", ArgSpec{Name: "a", Type: typeOf[*uploadFileLike](), Default: s("x")}, "default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(cfg())
			b.Root(OpQuery, "f", typeOf[int](), []ArgSpec{tt.arg}, FieldMeta{})
			_, err := b.Build()
			if err == nil {
				t.Fatal("want a Build error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

// uploadFileLike stands in for core/datastructures.UploadFile; Config.UploadType
// names it (the public package does not import the root package).
type uploadFileLike struct{}
