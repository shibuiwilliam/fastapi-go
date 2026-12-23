package reflectx

import (
	"net/http"
	"strings"
	"testing"
)

func TestParseFuncSymbol(t *testing.T) {
	t.Parallel()
	tests := []struct {
		sym  string
		want FuncInfo
	}{
		{"main.readItem", FuncInfo{Pkg: "main", Name: "readItem"}},
		{"github.com/foo/bar.readItem", FuncInfo{Pkg: "github.com/foo/bar", Name: "readItem"}},
		{"net/http.NotFound", FuncInfo{Pkg: "net/http", Name: "NotFound"}},
		{"gopkg.in/yaml%2ev3.Marshal", FuncInfo{Pkg: "gopkg.in/yaml.v3", Name: "Marshal"}},
		{"github.com/foo/bar.(*H).readItem-fm", FuncInfo{Pkg: "github.com/foo/bar", Recv: "*H", Name: "readItem", Method: true}},
		{"github.com/foo/bar.H.readItem-fm", FuncInfo{Pkg: "github.com/foo/bar", Recv: "H", Name: "readItem", Method: true}},
		{"main.H.readItem", FuncInfo{Pkg: "main", Recv: "H", Name: "readItem", Method: true}},
		{"main.(*H).readItem", FuncInfo{Pkg: "main", Recv: "*H", Name: "readItem", Method: true}},
		{"main.handle[...]", FuncInfo{Pkg: "main", Name: "handle"}},
		{"main.(*G[...]).get-fm", FuncInfo{Pkg: "main", Recv: "*G", Name: "get", Method: true}},
		{"main.G[...].get-fm", FuncInfo{Pkg: "main", Recv: "G", Name: "get", Method: true}},
		{"main.main.func1", FuncInfo{Pkg: "main", Closure: true, Enclosing: "main"}},
		{"main.main.func1.2", FuncInfo{Pkg: "main", Closure: true, Enclosing: "main"}},
		{"main.main.func1.func2", FuncInfo{Pkg: "main", Closure: true, Enclosing: "main"}},
		{"main.readItem.func3", FuncInfo{Pkg: "main", Closure: true, Enclosing: "readItem"}},
		{"main.glob..func1", FuncInfo{Pkg: "main", Closure: true, Enclosing: "init"}},
		{"main.init.func1", FuncInfo{Pkg: "main", Closure: true, Enclosing: "init"}},
		{"main.init.0.func1", FuncInfo{Pkg: "main", Closure: true, Enclosing: "init"}},
		{"main.(*H).readItem.func1", FuncInfo{Pkg: "main", Recv: "*H", Closure: true, Enclosing: "readItem"}},
		{"main.TestFuncOf.withClosure.func3", FuncInfo{Pkg: "main", Closure: true, Enclosing: "withClosure"}},
		{"main.main.gowrap1", FuncInfo{Pkg: "main", Closure: true, Enclosing: "main"}},
		{"main.main-range1", FuncInfo{Pkg: "main", Closure: true, Enclosing: "main"}},
		{"github.com/a/b.New[...].func1", FuncInfo{Pkg: "github.com/a/b", Closure: true, Enclosing: "New"}},
	}
	for _, c := range tests {
		got := parseFuncSymbol(c.sym)
		c.want.Symbol = c.sym
		if got != c.want {
			t.Errorf("parseFuncSymbol(%q)\n got  %+v\n want %+v", c.sym, got, c.want)
		}
	}
}

// Fixtures for FuncOf, defined at package level so that the compiler produces
// the symbol shapes seen in real programs.

func readItem()           {}
func listItems()          {}
func getHTTPResponse()    {}
func generic[T any]()     {}
func withClosure() func() { return func() {} }

type holder struct{}

func (holder) valueMethod()    {}
func (*holder) pointerMethod() {}

var globalClosure = func() {}

func TestFuncOf(t *testing.T) {
	t.Parallel()
	h := &holder{}
	tests := []struct {
		name        string
		fn          any
		wantName    string
		wantClosure bool
		wantMethod  bool
		wantSnake   string
	}{
		{"plain", readItem, "readItem", false, false, "read_item"},
		{"plain acronym", getHTTPResponse, "getHTTPResponse", false, false, "get_http_response"},
		{"exported", ListItems, "ListItems", false, false, "list_items"},
		{"stdlib", http.NotFound, "NotFound", false, false, "not_found"},
		{"generic", generic[int], "generic", false, false, "generic"},
		{"method value", h.pointerMethod, "pointerMethod", false, true, "pointer_method"},
		{"value receiver method value", holder{}.valueMethod, "valueMethod", false, true, "value_method"},
		{"method expression", (*holder).pointerMethod, "pointerMethod", false, true, "pointer_method"},
		{"closure literal", func() {}, "", true, false, ""},
		{"closure returned", withClosure(), "", true, false, ""},
		{"package var closure", globalClosure, "", true, false, ""},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			fi, err := FuncOf(c.fn)
			if err != nil {
				t.Fatalf("FuncOf: %v", err)
			}
			if fi.Name != c.wantName || fi.Closure != c.wantClosure || fi.Method != c.wantMethod {
				t.Errorf("FuncOf = %+v, want name=%q closure=%v method=%v", fi, c.wantName, c.wantClosure, c.wantMethod)
			}
			if got := fi.SnakeName(); got != c.wantSnake {
				t.Errorf("SnakeName = %q, want %q", got, c.wantSnake)
			}
		})
	}
}

// ListItems is exported to cover exported names.
func ListItems() {}

func TestFuncOfErrors(t *testing.T) {
	t.Parallel()
	var nilFn func()
	for name, v := range map[string]any{"nil": nil, "nil func": nilFn, "not a func": 42, "struct": struct{}{}} {
		if _, err := FuncOf(v); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestFuncOfPackage(t *testing.T) {
	t.Parallel()
	fi, err := FuncOf(readItem)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(fi.Pkg, "/internal/reflectx") {
		t.Errorf("Pkg = %q", fi.Pkg)
	}
}

func BenchmarkFuncOf(b *testing.B) {
	for b.Loop() {
		_, _ = FuncOf(readItem)
	}
}

// Inlining fixtures. tinyLeaf is small enough to be inlined into callers;
// callsTiny consists of nothing but an inlined call, so the PC right after its
// entry belongs to the inlined body. The name must still be the physical
// function's.
func tinyLeaf() {}

//go:noinline
func noInlineLeaf() {}

func callsTiny() { tinyLeaf() }

func callsTinyTwice() {
	tinyLeaf()
	tinyLeaf()
}

type tinyRecv struct{}

func (tinyRecv) leafMethod() {}

func (r tinyRecv) callsLeaf() { r.leafMethod() }

func TestFuncOfInlining(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		fn   any
		want string
	}{
		{"inlinable leaf", tinyLeaf, "tinyLeaf"},
		{"noinline leaf", noInlineLeaf, "noInlineLeaf"},
		{"body is an inlined call", callsTiny, "callsTiny"},
		{"two inlined calls", callsTinyTwice, "callsTinyTwice"},
		{"method value, inlined body", tinyRecv{}.callsLeaf, "callsLeaf"},
		{"method value, leaf", tinyRecv{}.leafMethod, "leafMethod"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			fi, err := FuncOf(c.fn)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Name != c.want || fi.Closure {
				t.Errorf("FuncOf = %+v, want name %q", fi, c.want)
			}
		})
	}
}

func getItems()       {}
func createUserItem() {}
func readItem2x()     {}

// TestEndToEndNames goes from a Go function value to FastAPI's name, summary
// and operationId.
func TestEndToEndNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fn                      any
		path, method            string
		name, summary, uniqueID string
	}{
		{readItem, "/items/{item_id}", "GET", "read_item", "Read Item", "read_item_items__item_id__get"},
		{listItems, "/items/", "GET", "list_items", "List Items", "list_items_items__get"},
		{getHTTPResponse, "/", "GET", "get_http_response", "Get Http Response", "get_http_response__get"},
		{createUserItem, "/users/{user_id}/items", "POST", "create_user_item", "Create User Item", "create_user_item_users__user_id__items_post"},
		{readItem2x, "/a-b/{x}", "PUT", "read_item2x", "Read Item2X", "read_item2x_a_b__x__put"},
		{getItems, "/items", "DELETE", "get_items", "Get Items", "get_items_items_delete"},
		{(&holder{}).pointerMethod, "/p", "PATCH", "pointer_method", "Pointer Method", "pointer_method_p_patch"},
	}
	for _, c := range tests {
		fi, err := FuncOf(c.fn)
		if err != nil {
			t.Fatal(err)
		}
		name := fi.SnakeName()
		if name != c.name {
			t.Errorf("%s: name = %q, want %q", fi.Symbol, name, c.name)
		}
		if got := SummaryFromName(name); got != c.summary {
			t.Errorf("%s: summary = %q, want %q", name, got, c.summary)
		}
		if got := UniqueID(name, c.path, c.method); got != c.uniqueID {
			t.Errorf("%s: operationId = %q, want %q", name, got, c.uniqueID)
		}
	}
}
