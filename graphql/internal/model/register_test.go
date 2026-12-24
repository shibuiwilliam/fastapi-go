package model

import (
	"strings"
	"testing"
	"time"
)

type tItem struct {
	_       struct{} `description:"An item in the catalog"`
	ID      testID   `json:"id"`
	Name    string   `json:"name" description:"The name"`
	OldName string   `json:"old_name" deprecated:""`
	Legacy  string   `json:"legacy" graphql:",deprecated=Use name"`
	Renamed string   `json:"renamed" graphql:"shortName"`
	Skipped string   `json:"skipped" graphql:"-"`
	Price   float64  `json:"price" gt:"0"`
	Tax     *float64 `json:"tax"`
	Created time.Time
	owner   int //nolint:unused
}

func TestObjectFieldsAndDescriptions(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "item", typeOf[*tItem](), nil, FieldMeta{Description: "Get an item"})
	b.Root(OpQuery, "old", typeOf[int](), nil, FieldMeta{Deprecated: strPtr("")})
	b.Root(OpQuery, "older", typeOf[int](), []ArgSpec{{Name: "id", Type: typeOf[int](), Description: "The id"}, {Name: "n", Type: typeOf[*int]()}}, FieldMeta{Deprecated: strPtr("Use item")})
	s := mustBuild(t, b)
	want := `type Query {
  """Get an item"""
  item: tItem
  old: Int! @deprecated
  older(
    """The id"""
    id: Int!
    n: Int
  ): Int! @deprecated(reason: "Use item")
}

"""An item in the catalog"""
type tItem {
  id: ID!

  """The name"""
  name: String!
  oldName: String! @deprecated
  legacy: String! @deprecated(reason: "Use name")
  shortName: String!
  price: Float!
  tax: Float
  created: DateTime!
}

scalar DateTime @specifiedBy(url: "https://scalars.graphql.org/andimarek/date-time")
`
	if s.SDL != want {
		t.Errorf("SDL mismatch\n--- got ---\n%s\n--- want ---\n%s", s.SDL, want)
	}
}

func TestAutoCamelCaseOff(t *testing.T) {
	t.Parallel()
	c := cfg()
	c.AutoCamelCase = false
	b := NewBuilder(c)
	b.Root(OpQuery, "item", typeOf[tBook](), nil, FieldMeta{})
	s := mustBuild(t, b)
	if !strings.Contains(s.SDL, "  page_count: Int!\n") || !strings.Contains(s.SDL, "  published_at: DateTime!\n") {
		t.Errorf("fields keep the REST names:\n%s", s.SDL)
	}
}

func TestSchemaDescription(t *testing.T) {
	t.Parallel()
	c := cfg()
	c.Description = "The shop API"
	b := NewBuilder(c)
	b.Root(OpQuery, "a", typeOf[int](), nil, FieldMeta{})
	b.Root(OpMutation, "b", typeOf[int](), nil, FieldMeta{})
	s := mustBuild(t, b)
	want := `"""The shop API"""
schema {
  query: Query
  mutation: Mutation
}

type Query {
  a: Int!
}

type Mutation {
  b: Int!
}
`
	if s.SDL != want {
		t.Errorf("SDL mismatch\n--- got ---\n%s\n--- want ---\n%s", s.SDL, want)
	}
}

func TestResolverFields(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "author", typeOf[tAuthor](), nil, FieldMeta{})
	b.Resolver(typeOf[tAuthor](), "bookCount", typeOf[int](), []ArgSpec{{Name: "genre", Type: typeOf[*tGenre]()}}, FieldMeta{Description: "How many books"})
	b.Resolver(typeOf[tAuthor](), "latest", typeOf[*tBook](), nil, FieldMeta{})
	s := mustBuild(t, b)
	d := s.Def("tAuthor")
	if d == nil {
		t.Fatalf("no tAuthor:\n%s", s.SDL)
	}
	var got []string
	for _, f := range d.Fields {
		got = append(got, f.Name)
	}
	if want := "name books bookCount latest"; strings.Join(got, " ") != want {
		t.Errorf("fields = %v, want %s (struct fields first, then resolvers in registration order)", got, want)
	}
	if !strings.Contains(s.SDL, "\n\n  \"\"\"How many books\"\"\"\n  bookCount(genre: tGenre): Int!\n") {
		t.Errorf("resolver field not printed as expected:\n%s", s.SDL)
	}
}

func TestResolverOnEmbeddedStructIsInherited(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "user", typeOf[tUser](), nil, FieldMeta{})
	b.Resolver(typeOf[tNodeFields](), "kind", typeOf[string](), nil, FieldMeta{})
	s := mustBuild(t, b)
	if !strings.Contains(s.SDL, "type tUser {\n  id: ID!\n  name: String!\n  kind: String!\n}") {
		t.Errorf("tUser should inherit the resolver of the embedded struct:\n%s", s.SDL)
	}
}

type tAuthorInput struct{ X int }

type clashing struct {
	A int `json:"item_id"`
	B int `json:"itemId"`
}

type badField struct {
	A int `json:"a" graphql:"bad-name"`
}

type otherPkgAuthor struct{ Z int }

func TestRegistrationErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func(b *Builder)
		want  string
	}{
		{"no query", func(b *Builder) {
			b.Root(OpMutation, "m", typeOf[int](), nil, FieldMeta{})
		}, "Query"},
		{"duplicate root field", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[int](), nil, FieldMeta{})
			b.Root(OpQuery, "a", typeOf[int](), nil, FieldMeta{})
		}, `duplicate field "a"`},
		{"resolver collides with a struct field", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[tAuthor](), nil, FieldMeta{})
			b.Resolver(typeOf[tAuthor](), "name", typeOf[string](), nil, FieldMeta{})
		}, `duplicate field "name"`},
		{"duplicate argument", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[int](), []ArgSpec{{Name: "x", Type: typeOf[int]()}, {Name: "x", Type: typeOf[int]()}}, FieldMeta{})
		}, `duplicate argument "x"`},
		{"two types with the same name", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[tAuthor](), nil, FieldMeta{})
			b.Root(OpQuery, "b", typeOf[otherPkgAuthor](), nil, FieldMeta{})
			b.Object(typeOf[otherPkgAuthor](), TypeMeta{Name: "tAuthor"})
		}, "TypeName"},
		{"input name collides with an object", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[tAuthorInput](), []ArgSpec{{Name: "x", Type: typeOf[tAuthor]()}}, FieldMeta{})
		}, "tAuthorInput"},
		{"invalid type name", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[tAuthor](), nil, FieldMeta{})
			b.Object(typeOf[tAuthor](), TypeMeta{Name: "bad-name"})
		}, "invalid"},
		{"type named like a root", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[tAuthor](), nil, FieldMeta{})
			b.Object(typeOf[tAuthor](), TypeMeta{Name: "Query"})
		}, "Query"},
		{"field name clash after camel case", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[clashing](), nil, FieldMeta{})
		}, `duplicate field "itemId"`},
		{"invalid field name", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[badField](), nil, FieldMeta{})
		}, "invalid"},
		{"anonymous struct as input", func(b *Builder) {
			b.Root(OpQuery, "a", typeOf[int](), []ArgSpec{{Name: "x", Type: typeOf[struct{ A int }]()}}, FieldMeta{})
		}, "anonymous"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(cfg())
			tt.build(b)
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

func TestRootFieldNamePanics(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "1a", "__x", "a-b"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Root(%q) should panic", name)
				}
			}()
			NewBuilder(cfg()).Root(OpQuery, name, typeOf[int](), nil, FieldMeta{})
		}()
	}
}

func TestEnumDefinitions(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "a", typeOf[tPrio](), nil, FieldMeta{})
	b.Enum(typeOf[tPrio](), TypeMeta{Name: "Priority", Description: "How urgent"})
	s := mustBuild(t, b)
	want := `type Query {
  a: Priority!
}

"""How urgent"""
enum Priority {
  LOW
  MEDIUM
  HIGH
}
`
	if s.SDL != want {
		t.Errorf("SDL mismatch\n--- got ---\n%s\n--- want ---\n%s", s.SDL, want)
	}
}

func TestExplicitTypeRegistrations(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "a", typeOf[int](), nil, FieldMeta{})
	b.Object(typeOf[tAuthor](), TypeMeta{Description: "Unreached but registered"})
	b.Input(typeOf[tBookFilter](), TypeMeta{Name: "Filter"})
	b.Scalar(typeOf[tSlug](), TypeMeta{Name: "Slug", Description: "A URL slug"})
	s := mustBuild(t, b)
	got := strings.Join(defNames(s), " ")
	if want := "Query tAuthor tBook tGenre Slug DateTime Filter"; got != want {
		t.Errorf("order = %q, want %q\n%s", got, want, s.SDL)
	}
}

func TestGenericObjectNameInSDL(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "page", typeOf[Page[tAuthor]](), nil, FieldMeta{})
	s := mustBuild(t, b)
	if !strings.Contains(s.SDL, "type tAuthorPage {\n  items: [tAuthor!]!\n}") {
		t.Errorf("generic name:\n%s", s.SDL)
	}
}

func TestBuildIsRepeatable(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "a", typeOf[int](), nil, FieldMeta{})
	s1 := mustBuild(t, b)
	s2 := mustBuild(t, b)
	if s1.SDL != s2.SDL {
		t.Error("Build must be deterministic")
	}
}

func strPtr(s string) *string { return &s }
