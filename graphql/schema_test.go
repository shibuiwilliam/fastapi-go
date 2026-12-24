package graphql

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func typeOf[T any]() reflect.Type { return reflect.TypeFor[T]() }

func mustSDL(t *testing.T, s *Schema) string {
	t.Helper()
	sdl, err := s.SDL()
	if err != nil {
		t.Fatalf("SDL: %v", err)
	}
	return sdl
}

// Fixtures: a small shop.

type Category string

func (Category) EnumValues() []any { return []any{"BOOKS", "TOYS", "GARDEN"} }

type Rating int

func (Rating) EnumValues() []any          { return []any{1, 2, 3} }
func (Rating) GraphQLEnumNames() []string { return []string{"BAD", "OK", "GOOD"} }

type Slug struct{ v string }

func (s Slug) MarshalText() ([]byte, error)  { return []byte(s.v), nil }
func (s *Slug) UnmarshalText(b []byte) error { s.v = string(b); return nil }

type Seller struct {
	_    struct{} `description:"Someone who sells"`
	ID   ID       `json:"id"`
	Name string   `json:"name"`
}

type Item struct {
	_        struct{}  `description:"An item in the catalog"`
	ID       ID        `json:"id"`
	Name     string    `json:"name" max_length:"50" description:"The display name"`
	Price    float64   `json:"price" gt:"0"`
	Tax      *float64  `json:"tax"`
	Tags     []string  `json:"tags"`
	Category Category  `json:"category"`
	Rating   *Rating   `json:"rating"`
	Slug     Slug      `json:"slug"`
	Created  time.Time `json:"created_at"`
	Seller   *Seller   `json:"seller"`
	Legacy   string    `json:"legacy_code" deprecated:""`
	Old      string    `json:"old" graphql:",deprecated=Use name"`
	Internal string    `json:"internal" graphql:"-"`
	Meta     any       `json:"meta"`
}

type ItemFilter struct {
	Category *Category `json:"category"`
	MaxPrice float64   `json:"max_price" default:"100.5"`
	Tags     []string  `json:"tags" default:"[\"a\", \"b\"]"`
	Rating   Rating    `json:"rating" default:"2"`
}

type NewItem struct {
	Name  string  `json:"name" description:"The display name"`
	Price float64 `json:"price"`
	Note  *string `json:"note" default:"null"`
}

func strp(s string) *string { return &s }

func shopSchema() *Schema {
	s := NewSchema()
	s.addRoot(model.OpQuery, "item", typeOf[*Item](), []model.ArgSpec{
		{Name: "itemId", Type: typeOf[int](), Description: "The item to get"},
	}, []FieldOption{Description("Get an item")})
	s.addRoot(model.OpQuery, "items", typeOf[[]Item](), []model.ArgSpec{
		{Name: "filter", Type: typeOf[*ItemFilter]()},
		{Name: "first", Type: typeOf[int](), Default: strp("10")},
		{Name: "after", Type: typeOf[*string]()},
		{Name: "order", Type: typeOf[string](), Default: strp(`price "asc"`), Deprecated: nil},
	}, nil)
	s.addRoot(model.OpQuery, "oldItems", typeOf[[]Item](), nil, []FieldOption{Deprecated("Use items")})
	s.addRoot(model.OpMutation, "createItem", typeOf[Item](), []model.ArgSpec{
		{Name: "item", Type: typeOf[NewItem]()},
	}, nil)
	s.addRoot(model.OpMutation, "deleteItem", typeOf[bool](), []model.ArgSpec{
		{Name: "itemId", Type: typeOf[ID]()},
	}, []FieldOption{Deprecated("")})
	s.addRoot(model.OpSubscription, "itemAdded", typeOf[*Item](), []model.ArgSpec{
		{Name: "category", Type: typeOf[Category](), Default: strp("TOYS")},
	}, nil)
	s.addResolver(typeOf[Item](), "reviews", typeOf[[]*Review](), []model.ArgSpec{
		{Name: "first", Type: typeOf[int](), Default: strp("10")},
	}, []FieldOption{Description("Reviews of the item.\nNewest first.")})
	s.addResolver(typeOf[Item](), "owner", typeOf[Seller](), nil, nil)
	return s
}

type Review struct {
	Stars int    `json:"stars"`
	Text  string `json:"text"`
}

func TestShopSDLGolden(t *testing.T) {
	t.Parallel()
	golden(t, "shop.graphql", mustSDL(t, shopSchema()))
}

// Union / interface / generics / JSON / Void / Upload.

type Node interface{ NodeID() ID }

type NodeFields struct {
	ID ID `json:"id"`
}

type User struct {
	NodeFields
	Name string `json:"name"`
}

func (u User) NodeID() ID { return u.ID }

type Post struct {
	NodeFields
	Title string `json:"title"`
}

func (p Post) NodeID() ID { return p.ID }

type Ad struct{ Text string }

type SearchResult interface{}

type Page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type Edge[T any] struct {
	Node   T      `json:"node"`
	Cursor string `json:"cursor"`
}

type Mixed struct {
	Pet  schema.Union2[Cat, Dog] `json:"pet"`
	Pet2 schema.Union2[Cat, Dog] `json:"pet_again"`
	Alt  schema.Union2[Cat, Dog] `json:"alt" graphql:",union=Animal"`
	Raw  map[string]int          `json:"raw"`
	Void struct{}                `json:"void"`
}

type Cat struct {
	Lives int `json:"lives"`
}
type Dog struct {
	Good bool `json:"good"`
}

func abstractSchema() *Schema {
	s := NewSchema(Description("Everything"))
	Interface[Node, NodeFields](s, Member[User](), Member[Post](), Description("An object with an ID"))
	Union[SearchResult](s, Member[User](), Member[Post](), Member[Ad](), TypeName("SearchResult"))
	s.addRoot(model.OpQuery, "node", typeOf[*Node](), []model.ArgSpec{{Name: "id", Type: typeOf[ID]()}}, nil)
	s.addRoot(model.OpQuery, "search", typeOf[[]SearchResult](), []model.ArgSpec{{Name: "text", Type: typeOf[string]()}}, nil)
	s.addRoot(model.OpQuery, "users", typeOf[Page[User]](), nil, nil)
	s.addRoot(model.OpQuery, "userEdges", typeOf[[]Edge[*User]](), nil, nil)
	s.addRoot(model.OpQuery, "counts", typeOf[Edge[int]](), nil, nil)
	s.addRoot(model.OpQuery, "mixed", typeOf[Mixed](), nil, nil)
	s.addRoot(model.OpMutation, "uploadAvatar", typeOf[bool](), []model.ArgSpec{
		{Name: "file", Type: typeOf[*fastapi.UploadFile]()},
		{Name: "more", Type: typeOf[[]*fastapi.UploadFile]()},
		{Name: "extra", Type: typeOf[any]()},
		{Name: "meta", Type: typeOf[map[string]any]()},
	}, nil)
	return s
}

func TestAbstractSDLGolden(t *testing.T) {
	t.Parallel()
	golden(t, "abstract.graphql", mustSDL(t, abstractSchema()))
}

func TestSDLIsStableAndRepeatable(t *testing.T) {
	t.Parallel()
	a := mustSDL(t, shopSchema())
	for range 5 {
		if b := mustSDL(t, shopSchema()); a != b {
			t.Fatal("SDL differs between builds of the same schema")
		}
	}
}

func TestRegisterAfterBuildPanics(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	s.addRoot(model.OpQuery, "a", typeOf[int](), nil, nil)
	if err := s.Build(); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(){
		"root":     func() { s.addRoot(model.OpQuery, "b", typeOf[int](), nil, nil) },
		"resolver": func() { s.addResolver(typeOf[Item](), "b", typeOf[int](), nil, nil) },
		"object":   func() { Object[Item](s) },
		"input":    func() { Input[Item](s) },
		"enum":     func() { Enum[Category](s) },
		"scalar":   func() { Scalar[Slug](s, "Slug") },
		"union":    func() { Union[SearchResult](s) },
		"iface":    func() { Interface[Node, NodeFields](s) },
	} {
		func() {
			defer func() {
				r := recover()
				if r == nil {
					t.Errorf("%s: want a panic", name)
				} else if msg, _ := r.(string); msg != "graphql: schema is already built" {
					t.Errorf("%s: panic %v", name, r)
				}
			}()
			f()
		}()
	}
}

func TestBuildIsIdempotentAndConcurrent(t *testing.T) {
	t.Parallel()
	s := shopSchema()
	var wg sync.WaitGroup
	errs := make([]error, 16)
	for i := range errs {
		wg.Go(func() { errs[i] = s.Build() })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	a, _ := s.SDL()
	b, _ := s.SDL()
	if a != b || a == "" {
		t.Error("SDL must be the same on every call")
	}
}

func TestBuildErrorsAreReportedTogetherAndSticky(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	s.addRoot(model.OpQuery, "a", typeOf[chan int](), nil, nil)
	s.addRoot(model.OpQuery, "b", typeOf[func()](), nil, nil)
	err := s.Build()
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"chan int", "func()"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
	if err2 := s.Build(); err2 == nil || err2.Error() != err.Error() {
		t.Error("a failed Build must keep failing with the same error")
	}
	if _, err := s.SDL(); err == nil {
		t.Error("SDL of a broken schema must fail")
	}
}

func TestNoQueryIsABuildError(t *testing.T) {
	t.Parallel()
	err := NewSchema().Build()
	if err == nil || !strings.Contains(err.Error(), "Query") {
		t.Errorf("err = %v", err)
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()
	s := NewSchema(AutoCamelCase(false), Description("Desc"))
	Object[*Item](s, TypeName("Product"), Description("A product"))
	Enum[Category](s, TypeName("Kind"))
	Scalar[Slug](s, "UrlSlug", Description("A slug"))
	Input[NewItem](s, TypeName("ItemData"))
	s.addRoot(model.OpQuery, "item", typeOf[*Item](), []model.ArgSpec{{Name: "data", Type: typeOf[*NewItem]()}}, []FieldOption{Cost(5), ListSizeArg("x"), Description("D")})
	sdl := mustSDL(t, s)
	for _, want := range []string{
		"\"\"\"Desc\"\"\"\nschema {\n  query: Query\n}",
		"\"\"\"A product\"\"\"\ntype Product {",
		"  created_at: DateTime!",
		"  category: Kind!",
		"  slug: UrlSlug!",
		"enum Kind {",
		"\"\"\"A slug\"\"\"\nscalar UrlSlug",
		"input ItemData {",
		"item(data: ItemData): Product",
	} {
		if !strings.Contains(sdl, want) {
			t.Errorf("SDL does not contain %q:\n%s", want, sdl)
		}
	}
}

func TestDescriptionOptionBeatsTag(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Object[Seller](s, Description("From the option"))
	s.addRoot(model.OpQuery, "seller", typeOf[Seller](), nil, nil)
	if sdl := mustSDL(t, s); !strings.Contains(sdl, "\"\"\"From the option\"\"\"\ntype Seller") {
		t.Errorf("the Description option should win over the description tag:\n%s", sdl)
	}
}

func TestGenericsNamesInSDL(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	s.addRoot(model.OpQuery, "a", typeOf[Page[User]](), nil, nil)
	s.addRoot(model.OpQuery, "b", typeOf[Page[[]Ad]](), nil, nil)
	s.addRoot(model.OpQuery, "c", typeOf[Page[*Ad]](), nil, nil)
	s.addRoot(model.OpQuery, "d", typeOf[Edge[int]](), nil, nil)
	s.addRoot(model.OpQuery, "e", typeOf[Edge[ID]](), nil, nil)
	sdl := mustSDL(t, s)
	for _, want := range []string{"type UserPage {", "type AdListPage {", "type AdOptionalPage {", "type IntEdge {", "type IDEdge {"} {
		if !strings.Contains(sdl, want) {
			t.Errorf("SDL does not contain %q:\n%s", want, sdl)
		}
	}
}
