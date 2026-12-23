package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Expectations come from the reference implementation:
//
//   - .ref/fastapi/fastapi/dependencies/utils.py: analyze_param ("Cannot use
//     `Query` for path param"), get_dependant, get_flat_params
//   - .ref/fastapi/fastapi/routing.py: APIRoute.__init__ (path_param_names, the
//     flat dependant), APIWebSocketRoute
//   - .ref/fastapi/tests/test_path.py, test_infer_param_optionality.py
//
// FastAPI finds a path parameter by the *name* of the endpoint parameter and
// reports a mismatch only at request time (a missing path value) or not at all;
// the Go version declares path parameters with a tag, so it reports a tag that
// names no {placeholder} of the route when the app is built.

type (
	rpItemIn struct {
		ItemID int `path:"item_id"`
	}
	rpTwoIn struct {
		UserID int    `path:"user_id"`
		ItemID int    `path:"item_id"`
		Q      string `query:"q"`
	}
	rpQueryNamedLikePath struct {
		ItemID int `query:"item_id"`
	}
	rpBodyNamedLikePath struct {
		ItemID ppItem `body:"item_id"`
	}
	rpHeaderOK struct {
		// The Go name differs from the placeholder: not a conflict.
		Token string `header:"item_id"`
	}
	rpFormNamedLikePath struct {
		Name string `form:"item_id"`
	}
	// Go names carry no meaning: UserID is not a placeholder reference.
	rpUserHeaderIn struct {
		UserID string `header:"x-user-id"`
		Cookie string `cookie:"user_id"`
	}
	rpQueryOtherIn struct {
		ItemID int `query:"id"`
	}
	rpBodyIn struct {
		Item ppItem `body:""`
	}
	rpFormIn struct {
		Name string `form:"name"`
	}
	rpWSBody struct {
		Item ppItem `body:""`
	}
	rpWSRequest struct {
		R *Request
	}
	rpWSHTTP struct {
		WS *WebSocket
		ID int `path:"id"`
	}
	rpWSOK struct {
		ID int `path:"id"`
		C  HTTPConnection
		BG *responses.BackgroundTasks
	}
	rpBroken struct {
		IDs []int `path:"item_id"`
	}
)

func rpItem(_ context.Context, _ rpItemIn) (rtItem, error)                  { return rtItem{}, nil }
func rpTwo(_ context.Context, _ rpTwoIn) (rtItem, error)                    { return rtItem{}, nil }
func rpQueryLike(_ context.Context, _ rpQueryNamedLikePath) (rtItem, error) { return rtItem{}, nil }
func rpBodyLike(_ context.Context, _ rpBodyNamedLikePath) (rtItem, error)   { return rtItem{}, nil }
func rpHdr(_ context.Context, _ rpHeaderOK) (rtItem, error)                 { return rtItem{}, nil }
func rpFormLike(_ context.Context, _ rpFormNamedLikePath) (rtItem, error)   { return rtItem{}, nil }
func rpUserHeader(_ context.Context, _ rpUserHeaderIn) (rtItem, error)      { return rtItem{}, nil }
func rpQueryOther(_ context.Context, _ rpQueryOtherIn) (rtItem, error)      { return rtItem{}, nil }
func rpBody(_ context.Context, _ rpBodyIn) (rtItem, error)                  { return rtItem{}, nil }
func rpForm(_ context.Context, _ rpFormIn) (rtItem, error)                  { return rtItem{}, nil }
func rpNoInput(_ context.Context, _ struct{}) (rtItem, error)               { return rtItem{}, nil }
func rpBrokenH(_ context.Context, _ rpBroken) (rtItem, error)               { return rtItem{}, nil }
func rpWSBodyH(_ context.Context, _ *WebSocket, _ rpWSBody) error           { return nil }
func rpWSRequestH(_ context.Context, _ *WebSocket, _ rpWSRequest) error     { return nil }
func rpWSHTTPH(_ context.Context, _ *WebSocket, _ rpWSHTTP) error           { return nil }
func rpWSOKH(_ context.Context, _ *WebSocket, _ rpWSOK) error               { return nil }

func buildErrors(t *testing.T, a *App) []error {
	t.Helper()
	err := a.Build()
	var be *exceptions.BuildError
	if err == nil {
		return nil
	}
	if !errors.As(err, &be) {
		t.Fatalf("Build error is %T, want *BuildError", err)
	}
	return be.Errs
}

func TestPathTagsMustAppearInTheRoutePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		reg    func(r Registrar)
		prefix string // IncludeRouter-like prefix, applied through resolve
		path   string
		want   []string // substrings of the single error; nil means no error
	}{
		{name: "match", reg: func(r Registrar) { Get(r, "/items/{item_id}", rpItem) }},
		{name: "match with a convertor", reg: func(r Registrar) { Get(r, "/items/{item_id:int}", rpItem) }},
		{name: "path convertor", reg: func(r Registrar) { Get(r, "/files/{item_id:path}", rpItem) }},
		{name: "two params, both declared", reg: func(r Registrar) { Get(r, "/u/{user_id}/i/{item_id}", rpTwo) }},
		{
			name: "tag names no placeholder",
			reg:  func(r Registrar) { Get(r, "/items/{id}", rpItem) },
			want: []string{"GET /items/{id}", "rpItemIn.ItemID", `path "item_id"`, "{id}", "item_id"},
		},
		{
			name: "no placeholder at all",
			reg:  func(r Registrar) { Get(r, "/items", rpItem) },
			want: []string{"GET /items", "rpItemIn.ItemID", `path "item_id"`, "no path parameters"},
		},
		{
			name: "one of two is missing",
			reg:  func(r Registrar) { Get(r, "/u/{user_id}", rpTwo) },
			want: []string{"rpTwoIn.ItemID", `path "item_id"`, "user_id"},
		},
		{
			// FastAPI does not require every placeholder to be declared: the
			// value is simply not passed to the endpoint.
			name: "placeholder without a field is fine",
			reg:  func(r Registrar) { Get(r, "/items/{item_id}/{other}", rpItem) },
		},
		{
			name: "no input at all is fine",
			reg:  func(r Registrar) { Get(r, "/items/{item_id}", rpNoInput) },
		},
		{
			// The include prefix may carry path parameters (FastAPI's prefix).
			name: "placeholder in the include prefix", prefix: "/users/{user_id}",
			reg: func(r Registrar) { Get(r, "/items/{item_id}", rpTwo) },
		},
		{
			name: "prefix does not help", prefix: "/users/{uid}",
			reg:  func(r Registrar) { Get(r, "/items/{item_id}", rpTwo) },
			want: []string{"/users/{uid}/items/{item_id}", "rpTwoIn.UserID", `path "user_id"`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.reg(a)
			e := rtOnly(t, a)
			rr, errs := e.resolve(tc.prefix)
			if tc.want == nil {
				if len(errs) != 0 || rr == nil {
					t.Fatalf("unexpected errors: %v (route %v)", errs, rr)
				}
				if rr.dep == nil {
					t.Fatal("a resolved route has its dependant")
				}
				return
			}
			if len(errs) != 1 {
				t.Fatalf("errors = %v, want exactly 1", errs)
			}
			for _, w := range tc.want {
				if !strings.Contains(errs[0].Error(), w) {
					t.Errorf("error does not contain %q:\n%v", w, errs[0])
				}
			}
		})
	}
}

func TestBuildReportsParameterErrorsTogether(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/items/{id}", rpItem)          // path tag mismatch
	Get(a, "/broken/{item_id}", rpBrokenH) // path parameter is a list
	Get(a, "/ok/{item_id}", rpItem)        // fine
	WebSocketRoute(a, "/ws", rpWSBodyH)    // body in a WebSocket
	errs := buildErrors(t, a)
	if len(errs) != 3 {
		t.Fatalf("errors = %d, want 3:\n%v", len(errs), errs)
	}
	text := a.Build().Error()
	for _, w := range []string{"GET /items/{id}", "rpItemIn.ItemID", "GET /broken/{item_id}", "rpBroken.IDs", "WEBSOCKET /ws", "rpWSBody.Item"} {
		if !strings.Contains(text, w) {
			t.Errorf("Build error does not contain %q:\n%s", w, text)
		}
	}
}

func TestNonPathFieldNamedLikeAPlaceholder(t *testing.T) {
	t.Parallel()
	// analyze_param: "Cannot use `Query` for path param 'item_id'". The Go field
	// name means nothing, so the external name of a query, form, file or body
	// parameter is what is compared; a header or cookie has its own namespace.
	for _, tc := range []struct {
		name string
		reg  func(r Registrar)
		want []string
	}{
		{"query", func(r Registrar) { Get(r, "/items/{item_id}", rpQueryLike) }, []string{"rpQueryNamedLikePath.ItemID", "query", "path parameter", "item_id"}},
		{"body", func(r Registrar) { Post(r, "/items/{item_id}", rpBodyLike) }, []string{"rpBodyNamedLikePath.ItemID", "body", "path parameter"}},
		{"form", func(r Registrar) { Post(r, "/items/{item_id}", rpFormLike) }, []string{"rpFormNamedLikePath.Name", "form", "path parameter"}},
		{"a field named like the placeholder with another external name is fine", func(r Registrar) { Get(r, "/users/{user_id}", rpUserHeader) }, nil},
		{"query under another name is fine", func(r Registrar) { Get(r, "/items/{item_id}", rpQueryOther) }, nil},
		{"another name is fine", func(r Registrar) { Get(r, "/items/{item_id}", rpHdr) }, nil},
		{"no placeholder is fine", func(r Registrar) { Get(r, "/items", rpQueryLike) }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.reg(a)
			_, errs := rtOnly(t, a).resolve("")
			if tc.want == nil {
				if len(errs) != 0 {
					t.Fatalf("unexpected errors: %v", errs)
				}
				return
			}
			if len(errs) != 1 {
				t.Fatalf("errors = %v", errs)
			}
			for _, w := range tc.want {
				if !strings.Contains(errs[0].Error(), w) {
					t.Errorf("error does not contain %q:\n%v", w, errs[0])
				}
			}
		})
	}
}

func TestWebSocketParameterRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		reg  func(r Registrar)
		want []string
	}{
		{"body", func(r Registrar) { WebSocketRoute(r, "/ws", rpWSBodyH) }, []string{"WEBSOCKET /ws", "rpWSBody.Item", "body", "WebSocket"}},
		{"*Request", func(r Registrar) { WebSocketRoute(r, "/ws", rpWSRequestH) }, []string{"rpWSRequest.R", "*fastapi.Request", "WebSocket"}},
		{"*WebSocket in an HTTP route", func(r Registrar) { Get(r, "/x/{id}", rpHTTPWithWS) }, []string{"rpWSHTTP.WS", "*fastapi.WebSocket", "HTTP"}},
		{"allowed injections", func(r Registrar) { WebSocketRoute(r, "/ws/{id}", rpWSOKH) }, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.reg(a)
			_, errs := rtOnly(t, a).resolve("")
			if tc.want == nil {
				if len(errs) != 0 {
					t.Fatalf("unexpected errors: %v", errs)
				}
				return
			}
			if len(errs) == 0 {
				t.Fatal("no error")
			}
			joined := errors.Join(errs...).Error()
			for _, w := range tc.want {
				if !strings.Contains(joined, w) {
					t.Errorf("error does not contain %q:\n%s", w, joined)
				}
			}
		})
	}
}

func rpHTTPWithWS(_ context.Context, _ rpWSHTTP) (rtItem, error) { return rtItem{}, nil }

// FastAPI silently allows a body on GET and HEAD, so does the Build.
func TestBodyOnGETIsAllowed(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/search", rpBody)
	Head(a, "/search-head", rpBody)
	Get(a, "/form", rpForm)
	if err := a.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
}

type rpShared struct {
	IDs []int          `path:"ids"`
	M   map[string]int `query:"m"`
}

func rpSharedH(_ context.Context, _ rpShared) (rtItem, error) { return rtItem{}, nil }

// A broken input struct used by many routes is reported once, with the routes.
func TestSharedInputTypeErrorIsReportedOnce(t *testing.T) {
	t.Parallel()
	a := New()
	for i := range 30 {
		Get(a, fmt.Sprintf("/r%d/{ids}", i), rpSharedH)
	}
	Get(a, "/other/{id}", rpItem) // an unrelated error stays separate
	errs := buildErrors(t, a)
	if len(errs) != 3 {
		t.Fatalf("errors = %d, want 3 (two for rpShared, one for rpItem):\n%v", len(errs), errs)
	}
	text := a.Build().Error()
	if n := strings.Count(text, "rpShared.IDs"); n != 1 {
		t.Errorf("rpShared.IDs reported %d times:\n%s", n, text)
	}
	for _, w := range []string{"used by 30 routes", "GET /r0/{ids}", "and 25 more", "rpShared.M", "rpItemIn.ItemID"} {
		if !strings.Contains(text, w) {
			t.Errorf("Build error does not contain %q:\n%s", w, text)
		}
	}
	// One route keeps the plain message.
	b := New()
	Get(b, "/one/{ids}", rpSharedH)
	if text := b.Build().Error(); strings.Contains(text, "used by") {
		t.Errorf("a single route needs no list:\n%s", text)
	}
}

func TestResolvedRouteCarriesTheDependant(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/u/{user_id}/i/{item_id}", rpTwo)
	rr := rtResolve(t, rtOnly(t, a), "")
	if rr.dep == nil || len(rr.dep.path) != 2 || len(rr.dep.query) != 1 {
		t.Fatalf("dep = %+v", rr.dep)
	}
	// Resolving the same entry again in another App reuses the analysis.
	rr2 := rtResolve(t, rtOnly(t, a), "")
	if rr.dep != rr2.dep {
		t.Error("the dependant is analysed once per type")
	}
}

func TestDocRoutesSkipThePathCheck(t *testing.T) {
	t.Parallel()
	// A webhook "path" is a name and a callback path is an expression; their
	// input is only documented, so no placeholder is required.
	a := New()
	Post(a.Webhooks(), "new-subscription", rpItem)
	if errs := buildErrors(t, a); len(errs) != 0 {
		t.Fatalf("webhook: %v", errs)
	}
}
