package graphql

import (
	"context"
	"errors"
	"iter"
	"reflect"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Fixtures of the registration tests.

type CurrentUser struct{ Name string }

type getItemIn struct {
	ItemID int         `path:"item_id" ge:"1" description:"The item to get"`
	User   CurrentUser `depends:""`
	Conn   fastapi.HTTPConnection
	Scopes fastapi.SecurityScopes
	Token  string `header:"x-token"`
	Trace  string `cookie:"trace"`
	Skip   string `query:"skip" arg:"-"`
	Note   string // untagged: never set
}

type listIn struct {
	First  int                `arg:"first" default:"10" le:"100" description:"Page size"`
	After  *string            `arg:"after"`
	Order  string             `arg:"order" default:"price" enum:"price,name"`
	Filter *ItemFilter        `body:"filter"`
	Old    *string            `arg:"old" deprecated:"" description:"Do not use"`
	Q      string             `query:"search_text" arg:"q" min_length:"2"`
	Patch  schema.Opt[string] `arg:"patch"`
	Tags   []string           `arg:"tags" items_min_length:"1"`
	Need   *int               `arg:"need" required:""`
}

type embeddedArgs struct {
	Limit int `arg:"limit" default:"5"`
}

type withEmbedded struct {
	embeddedArgs
	Offset int `query:"offset_by" default:"0"`
}

type Book struct {
	ID    ID     `json:"id"`
	Title string `json:"title"`
}

func (b *Book) Author(ctx context.Context) (*Seller, error) {
	return &Seller{Name: "a-" + b.Title}, nil
}

type pagesIn struct {
	From int `arg:"from" default:"1"`
}

func (b Book) Pages(ctx context.Context, in pagesIn) ([]string, error) {
	return []string{b.Title, "p" + string(rune('0'+in.From))}, nil
}

func getItem(ctx context.Context, in getItemIn) (*Item, error) {
	return &Item{Name: "item" + string(rune('0'+in.ItemID))}, nil
}

func registerAll(s *Schema) {
	Query(s, "item", getItem, Description("Get an item"))
	Query(s, "items", func(ctx context.Context, in listIn) ([]Item, error) { return nil, nil })
	Query(s, "ping", func(ctx context.Context, in struct{}) (string, error) { return "pong", nil })
	Query(s, "withEmbedded", func(ctx context.Context, in withEmbedded) (int, error) { return in.Limit + in.Offset, nil })
	Mutation(s, "createItem", func(ctx context.Context, in struct {
		Item NewItem `body:"item"`
	}) (*Item, error) {
		return &Item{Name: in.Item.Name}, nil
	}, Deprecated("Use something else"))
	Mutation(s, "upload", func(ctx context.Context, in struct {
		Doc  *fastapi.UploadFile   `file:"doc"`
		More []*fastapi.UploadFile `file:"more,optional"`
	}) (bool, error) {
		return true, nil
	})
	Subscription(s, "itemAdded", func(ctx context.Context, in struct {
		Category Category `arg:"category" default:"TOYS"`
	}) (iter.Seq2[*Item, error], error) {
		return func(yield func(*Item, error) bool) {
			_ = yield(&Item{Name: string(in.Category)}, nil)
		}, nil
	})
	Field[Item](s, "reviews", func(ctx context.Context, it *Item, in struct {
		First int `arg:"first" default:"10" le:"100"`
	}) ([]*Review, error) {
		return []*Review{{Stars: in.First}}, nil
	}, ListSizeArg("first"), Cost(2), Description("Reviews of the item"))
	Method(s, "author", (*Book).Author)
	MethodArgs(s, "pages", (*Book).Pages, Deprecated(""))
	Query(s, "book", func(ctx context.Context, in struct{}) (Book, error) { return Book{}, nil })
}

func TestRegisteredResolversSDLGolden(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	registerAll(s)
	sdl := mustSDL(t, s)
	golden(t, "resolvers.graphql", sdl)

	// Key lines are asserted by hand so that the golden file is not the only witness.
	for _, want := range []string{
		"  \"\"\"Get an item\"\"\"\n  item(\n    \"\"\"The item to get\"\"\"\n    itemId: Int!\n  ): Item\n",
		"  ping: String!\n",
		"  withEmbedded(limit: Int! = 5, offsetBy: Int! = 0): Int!\n",
		"createItem(item: NewItemInput!): Item @deprecated(reason: \"Use something else\")",
		"upload(doc: Upload, more: [Upload!]!): Boolean!",
		"itemAdded(category: Category! = TOYS): Item",
		"reviews(first: Int! = 10): [Review]!",
		"author: Seller",
		"pages(from: Int! = 1): [String!]! @deprecated",
	} {
		if !strings.Contains(sdl, want) {
			t.Errorf("SDL does not contain %q", want)
		}
	}
	for _, bad := range []string{"xToken", "trace:", "skip", "conn", "scopes", "user"} {
		if strings.Contains(sdl, bad) {
			t.Errorf("SDL must not mention %q (not an argument):\n%s", bad, sdl)
		}
	}
}

func fieldOf(t *testing.T, s *Schema, typ, name string) *model.Field {
	t.Helper()
	m := s.model()
	if m == nil {
		t.Fatalf("Build: %v", s.Build())
	}
	d := m.Def(typ)
	if d == nil {
		t.Fatalf("no type %s", typ)
	}
	f := d.Field(name)
	if f == nil {
		t.Fatalf("no field %s.%s", typ, name)
	}
	return f
}

func implOf(t *testing.T, s *Schema, typ, name string) *resolverImpl {
	t.Helper()
	f := fieldOf(t, s, typ, name)
	impl, ok := f.Impl.(*resolverImpl)
	if !ok {
		t.Fatalf("%s.%s: Impl is %T", typ, name, f.Impl)
	}
	return impl
}

func TestResolverImplAnalysis(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	registerAll(s)

	item := implOf(t, s, "Query", "item")
	if item.in != reflect.TypeFor[getItemIn]() || item.out != reflect.TypeFor[*Item]() {
		t.Errorf("types: in %v out %v", item.in, item.out)
	}
	if got := argNames(item); !reflect.DeepEqual(got, []string{"itemId"}) {
		t.Errorf("args = %v", got)
	}
	if len(item.deps) != 1 || item.deps[0].typ != reflect.TypeFor[CurrentUser]() {
		t.Errorf("deps = %+v", item.deps)
	}
	if len(item.injects) != 2 {
		t.Errorf("injects = %+v", item.injects)
	}
	if !item.needsSolve {
		t.Error("an input with depends, header, cookie or injections needs the DI solver")
	}
	if impl := implOf(t, s, "Query", "ping"); impl.needsSolve || len(impl.args) != 0 {
		t.Errorf("ping needs nothing: %+v", impl)
	}
	if impl := implOf(t, s, "Query", "items"); impl.needsSolve {
		t.Error("only arguments: no solver (the fast path)")
	}

	items := implOf(t, s, "Query", "items")
	if got, want := argNames(items), []string{"first", "after", "order", "filter", "old", "q", "patch", "tags", "need"}; !reflect.DeepEqual(got, want) {
		t.Errorf("items args = %v, want %v", got, want)
	}
	// The old argument is deprecated and described; the SDL shows both.
	f := fieldOf(t, s, "Query", "items")
	if a := argOf(f, "old"); a == nil || a.Deprecated == nil || a.Description != "Do not use" {
		t.Errorf("old = %+v", a)
	}
	if a := argOf(f, "need"); a == nil || !a.Required {
		t.Errorf("need should be required: %+v", a)
	}
	if a := argOf(f, "first"); a == nil || !a.HasDefault || a.Default != "10" || a.Type.String() != "Int!" {
		t.Errorf("first = %+v", a)
	}

	if embedded := implOf(t, s, "Query", "withEmbedded"); !reflect.DeepEqual(argNames(embedded), []string{"limit", "offsetBy"}) {
		t.Errorf("embedded args = %v", argNames(embedded))
	} else if !reflect.DeepEqual(embedded.args[0].index, []int{0, 0}) {
		t.Errorf("an embedded field has the path through the embedded struct: %v", embedded.args[0].index)
	}

	sub := implOf(t, s, "Subscription", "itemAdded")
	if sub.kind != kindSubscription || sub.stream == nil || sub.call != nil {
		t.Errorf("subscription impl: %+v", sub)
	}
	if rev := implOf(t, s, "Item", "reviews"); rev.kind != kindField || rev.src != reflect.TypeFor[Item]() {
		t.Errorf("reviews: %+v", rev)
	} else if f := fieldOf(t, s, "Item", "reviews"); f.Cost != 2 || f.ListSizeArg != "first" || !f.Resolver {
		t.Errorf("reviews field: %+v", f)
	}
	if m := implOf(t, s, "Book", "author"); m.kind != kindMethod || m.src != reflect.TypeFor[Book]() {
		t.Errorf("author: %+v", m)
	}
}

func argNames(i *resolverImpl) []string {
	var out []string
	for _, a := range i.args {
		out = append(out, a.spec.Name)
	}
	return out
}

func argOf(f *model.Field, name string) *model.Arg {
	for _, a := range f.Args {
		if a.Name == name {
			return a
		}
	}
	return nil
}

func TestResolverCalls(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	registerAll(s)
	ctx := t.Context()

	in := &getItemIn{ItemID: 3}
	got, err := implOf(t, s, "Query", "item").call(ctx, nil, in)
	if err != nil || got.(*Item).Name != "item3" {
		t.Errorf("item = %v, %v", got, err)
	}

	got, err = implOf(t, s, "Query", "ping").call(ctx, nil, &struct{}{})
	if err != nil || got != "pong" {
		t.Errorf("ping = %v, %v", got, err)
	}

	got, err = implOf(t, s, "Item", "reviews").call(ctx, &Item{}, &struct {
		First int `arg:"first" default:"10" le:"100"`
	}{First: 4})
	if err != nil || got.([]*Review)[0].Stars != 4 {
		t.Errorf("reviews = %v, %v", got, err)
	}

	got, err = implOf(t, s, "Book", "author").call(ctx, &Book{Title: "T"}, nil)
	if err != nil || got.(*Seller).Name != "a-T" {
		t.Errorf("author = %v, %v", got, err)
	}
	got, err = implOf(t, s, "Book", "pages").call(ctx, &Book{Title: "T"}, &pagesIn{From: 2})
	if err != nil || !reflect.DeepEqual(got, []string{"T", "p2"}) {
		t.Errorf("pages = %v, %v", got, err)
	}

	seq, err := implOf(t, s, "Subscription", "itemAdded").stream(ctx, &struct {
		Category Category `arg:"category" default:"TOYS"`
	}{Category: "BOOKS"})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for v, err := range seq {
		n++
		if err != nil || v.(*Item).Name != "BOOKS" {
			t.Errorf("event = %v, %v", v, err)
		}
	}
	if n != 1 {
		t.Errorf("events = %d", n)
	}
}

func TestResolverErrorsAreReturned(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct{}) (*Item, error) { return nil, boom })
	Subscription(s, "b", func(ctx context.Context, in struct{}) (iter.Seq2[int, error], error) { return nil, boom })
	if _, err := implOf(t, s, "Query", "a").call(t.Context(), nil, &struct{}{}); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	if _, err := implOf(t, s, "Subscription", "b").stream(t.Context(), &struct{}{}); !errors.Is(err, boom) {
		t.Errorf("start err = %v", err)
	}
}

func TestDependenciesOptionIsKept(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	d := fastapi.Dep[CurrentUser]()
	Query(s, "a", func(ctx context.Context, in struct{}) (int, error) { return 1, nil }, Dependencies(d, fastapi.Dep[Book]()))
	Query(s, "b", func(ctx context.Context, in struct{}) (int, error) { return 1, nil }, Dependencies(d), Dependencies(fastapi.Dep[Seller]()))
	if impl := implOf(t, s, "Query", "a"); len(impl.dependencies) != 2 || !impl.needsSolve {
		t.Errorf("a: %+v", impl)
	}
	if impl := implOf(t, s, "Query", "b"); len(impl.dependencies) != 2 {
		t.Errorf("repeated options accumulate: %+v", impl)
	}
}

// Registration errors are reported by Build, all together.

type reqIn struct {
	R *fastapi.Request `` // injected by type, forbidden
}

func TestRegistrationErrors(t *testing.T) {
	t.Parallel()
	type tc struct {
		name string
		reg  func(s *Schema)
		want []string
	}
	cases := []tc{
		{"in is not a struct", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in int) (int, error) { return 0, nil })
		}, []string{"Query.bad", "input type int must be a struct", "struct{}"}},
		{"in is a pointer", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in *getItemIn) (int, error) { return 0, nil })
		}, []string{"Query.bad", "must be a struct"}},
		{"out is a Responder", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) (fastapi.Responder, error) { return nil, nil })
		}, []string{"Query.bad", "Responder"}},
		{"out implements Responder", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) (*fastapi.JSONResponse, error) { return nil, nil })
		}, []string{"Query.bad", "Responder"}},
		{"out is a func", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) (func(), error) { return nil, nil })
		}, []string{"Query.bad", "func()", "Subscription"}},
		{"out is an iterator", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) (iter.Seq[int], error) { return nil, nil })
		}, []string{"Query.bad", "iter.Seq", "Subscription"}},
		{"out is a chan", func(s *Schema) {
			Mutation(s, "bad", func(ctx context.Context, in struct{}) (<-chan int, error) { return nil, nil })
		}, []string{"Mutation.bad", "chan"}},
		{"out is error", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) (error, error) { return nil, nil })
		}, []string{"Query.bad"}},
		{"subscription out is a func", func(s *Schema) {
			Subscription(s, "bad", func(ctx context.Context, in struct{}) (iter.Seq2[func(), error], error) { return nil, nil })
		}, []string{"Subscription.bad", "func()"}},
		{"request injection", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in reqIn) (int, error) { return 0, nil })
		}, []string{"graphql field Query.bad", "reqIn.R", "*fastapi.Request is not available in GraphQL; use fastapi.HTTPConnection"}},
		{"websocket injection", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{ W *fastapi.WebSocket }) (int, error) { return 0, nil })
		}, []string{"*fastapi.WebSocket is not available in GraphQL; use fastapi.HTTPConnection"}},
		{"response injection", func(s *Schema) {
			Mutation(s, "bad", func(ctx context.Context, in struct{ R *fastapi.Response }) (int, error) { return 0, nil })
		}, []string{"Mutation.bad", "*fastapi.Response is not available in GraphQL"}},
		{"background tasks injection", func(s *Schema) {
			Mutation(s, "bad", func(ctx context.Context, in struct{ B *fastapi.BackgroundTasks }) (int, error) { return 0, nil })
		}, []string{"*fastapi.BackgroundTasks is not available in GraphQL"}},
		{"injection in an embedded struct", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{ reqIn }) (int, error) { return 0, nil })
		}, []string{"*fastapi.Request is not available in GraphQL"}},
		{"param model", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				P pagesIn `query:""`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "param model", "individually"}},
		{"arg with depends", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				U CurrentUser `depends:"" arg:"u"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "arg tag", "depends"}},
		{"arg with header", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				H string `header:"x-h" arg:"h"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "arg tag", "header"}},
		{"arg on an injected field", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				C fastapi.HTTPConnection `arg:"c"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "arg tag"}},
		{"empty arg name", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				N int `arg:""`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "empty", `arg:"-"`}},
		{"unexported arg", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				n int `arg:"n"` //nolint:unused
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "unexported"}},
		{"bad constraint for the type", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				N int `arg:"n" max_length:"3"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", "max_length"}},
		{"constraint without a source", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				N int `ge:"1"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", `"ge"`, "arg"}},
		{"invalid argument name", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				N int `arg:"1n"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", `invalid argument name "1n"`}},
		{"duplicate argument", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				A int `arg:"x"`
				B int `arg:"x"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", `duplicate argument "x"`}},
		{"duplicate argument after camel case", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				A int `path:"item_id"`
				B int `arg:"itemId"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad", `duplicate argument "itemId"`}},
		{"unsupported argument type", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				C chan int `arg:"c"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad(c)", "chan"}},
		{"union argument", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				P schema.Union2[Cat, Dog] `arg:"p"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad(p)"}},
		{"invalid default", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				N int `arg:"n" default:"abc"`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad(n)"}},
		{"required deprecated argument", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				N int `arg:"n" deprecated:""`
			}) (int, error) {
				return 0, nil
			})
		}, []string{"Query.bad(n)", "deprecated"}},
		{"duplicate root field", func(s *Schema) {
			Query(s, "dup", func(ctx context.Context, in struct{}) (int, error) { return 0, nil })
			Query(s, "dup", func(ctx context.Context, in struct{}) (int, error) { return 0, nil })
		}, []string{`duplicate field "dup"`}},
		{"resolver and struct field of the same name", func(s *Schema) {
			Field[Item](s, "name", func(ctx context.Context, it *Item, in struct{}) (string, error) { return "", nil })
			Query(s, "bad", func(ctx context.Context, in struct{}) (Item, error) { return Item{}, nil })
		}, []string{`duplicate field "name"`}},
		{"field src is not a struct", func(s *Schema) {
			Field[int](s, "bad", func(ctx context.Context, n *int, in struct{}) (string, error) { return "", nil })
		}, []string{"Field", "bad", "must be a struct"}},
		{"method src is not a struct", func(s *Schema) {
			Method(s, "bad", func(n *int, ctx context.Context) (string, error) { return "", nil })
		}, []string{"Method", "bad", "must be a struct"}},
		{"field in is not a struct", func(s *Schema) {
			Field[Item](s, "bad", func(ctx context.Context, it *Item, in string) (string, error) { return "", nil })
		}, []string{"Item.bad", "must be a struct"}},
		{"list size arg does not exist", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) ([]int, error) { return nil, nil }, ListSizeArg("first"))
		}, []string{"Query.bad", `ListSizeArg("first")`, "no such argument"}},
		{"list size arg is not an int", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct {
				First string `arg:"first"`
			}) ([]int, error) {
				return nil, nil
			}, ListSizeArg("first"))
		}, []string{"Query.bad", `ListSizeArg("first")`, "integer"}},
		{"negative cost", func(s *Schema) {
			Query(s, "bad", func(ctx context.Context, in struct{}) (int, error) { return 0, nil }, Cost(-1))
		}, []string{"Query.bad", "Cost", "negative"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := NewSchema()
			Query(s, "ok", func(ctx context.Context, in struct{}) (int, error) { return 1, nil })
			c.reg(s)
			err := s.Build()
			if err == nil {
				t.Fatal("Build should fail")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error does not contain %q:\n%v", w, err)
				}
			}
		})
	}
}

func TestRegistrationErrorsAreJoined(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in reqIn) (int, error) { return 0, nil })
	Query(s, "b", func(ctx context.Context, in int) (int, error) { return 0, nil })
	Mutation(s, "c", func(ctx context.Context, in struct {
		N int `ge:"1"`
	}) (int, error) {
		return 0, nil
	})
	err := s.Build()
	if err == nil {
		t.Fatal("want errors")
	}
	for _, w := range []string{"Query.a", "Query.b", "Mutation.c"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("missing %q in\n%v", w, err)
		}
	}
	if s.Build().Error() != err.Error() {
		t.Error("the error is sticky")
	}
	if strings.Contains(err.Error(), "no Query fields") {
		t.Errorf("a field with a bad input is still registered, so there is a Query:\n%v", err)
	}
}

func TestRegistrationPanics(t *testing.T) {
	t.Parallel()
	ok := func(ctx context.Context, in struct{}) (int, error) { return 0, nil }
	cases := map[string]func(){
		"invalid name":     func() { Query(NewSchema(), "a b", ok) },
		"reserved name":    func() { Mutation(NewSchema(), "__x", ok) },
		"empty name":       func() { Query(NewSchema(), "", ok) },
		"nil query":        func() { Query[struct{}, int](NewSchema(), "a", nil) },
		"nil mutation":     func() { Mutation[struct{}, int](NewSchema(), "a", nil) },
		"nil subscription": func() { Subscription[struct{}, int](NewSchema(), "a", nil) },
		"nil field":        func() { Field[Item, struct{}, int](NewSchema(), "a", nil) },
		"nil method":       func() { Method[Item, int](NewSchema(), "a", nil) },
		"nil method args":  func() { MethodArgs[Item, struct{}, int](NewSchema(), "a", nil) },
		"invalid field name": func() {
			Field[Item](NewSchema(), "1", func(ctx context.Context, it *Item, in struct{}) (int, error) { return 0, nil })
		},
		"after build": func() {
			s := NewSchema()
			Query(s, "a", ok)
			if err := s.Build(); err != nil {
				t.Fatal(err)
			}
			Query(s, "b", ok)
		},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if recover() == nil {
					t.Error("want a panic")
				}
			}()
			f()
		})
	}
}

func TestAutoCamelCaseOffKeepsArgumentNames(t *testing.T) {
	t.Parallel()
	s := NewSchema(AutoCamelCase(false))
	Query(s, "item", func(ctx context.Context, in struct {
		ItemID int `path:"item_id"`
		Other  int `arg:"other_name"`
	}) (int, error) {
		return 0, nil
	})
	sdl := mustSDL(t, s)
	if !strings.Contains(sdl, "item(item_id: Int!, other_name: Int!): Int!") {
		t.Errorf("SDL:\n%s", sdl)
	}
	s2 := NewSchema()
	Query(s2, "item", func(ctx context.Context, in struct {
		Other int `arg:"other_name"`
	}) (int, error) {
		return 0, nil
	})
	if sdl := mustSDL(t, s2); !strings.Contains(sdl, "item(other_name: Int!): Int!") {
		t.Errorf("an arg tag name is never converted:\n%s", sdl)
	}
}

func TestOptionalArgumentShapes(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "q", func(ctx context.Context, in struct {
		A int                `arg:"a"`
		B *int               `arg:"b"`
		C schema.Opt[int]    `arg:"c"`
		D int                `arg:"d" default:"3"`
		E *int               `arg:"e" default:"3"`
		F []int              `arg:"f"`
		G [][]string         `arg:"g" default:"[[\"x\"]]"`
		H map[string]any     `arg:"h"`
		J schema.Opt[string] `arg:"j" default:"z"`
	}) (int, error) {
		return 0, nil
	})
	want := "q(a: Int!, b: Int, c: Int, d: Int! = 3, e: Int = 3, f: [Int!]!, g: [[String!]!]! = [[\"x\"]], h: JSON!, j: String! = \"z\"): Int!"
	if sdl := mustSDL(t, s); !strings.Contains(sdl, want) {
		t.Errorf("SDL:\n%s\nwant %s", sdl, want)
	}
}
