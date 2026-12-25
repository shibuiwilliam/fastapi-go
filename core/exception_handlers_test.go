package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Expectations come from starlette/middleware/exceptions.py (ExceptionMiddleware),
// starlette/_exception_handler.py, fastapi/exception_handlers.py,
// fastapi/applications.py (build_middleware_stack) and the tests
// fastapi/tests/test_exception_handlers.py, test_starlette_exception.py and
// test_tutorial/test_handling_errors.

type unicornError struct{ Name string }

func (e *unicornError) Error() string { return "unicorn " + e.Name }

// UnicornName makes *unicornError satisfy an interface that is not error itself.
func (e *unicornError) UnicornName() string { return e.Name }

type none struct{}

// raising registers GET path, which returns err (or panics with it when panics is set).
func raising(a *App, path string, err error, panics bool) {
	get(a, path, func(context.Context, none) (none, error) {
		if panics {
			panic(err)
		}
		return none{}, err
	})
}

// withExceptions wraps h, which raises errors the way the router does, in the
// exception layer of a.
func withExceptions(a *App, h http.Handler) http.Handler {
	return a.exceptionLayer(a.excSnapshot())(h)
}

func withReporterCtx(c *collector) context.Context {
	return srverr.WithReporter(context.Background(), c.report)
}

var nameRe = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// get and post register a route named after its path (closures have no name of
// their own).
func get[In, Out any](r Registrar, path string, h func(context.Context, In) (Out, error), opts ...RouteOption) {
	Get(r, path, h, append([]RouteOption{Name("get" + nameRe.ReplaceAllString(path, "_"))}, opts...)...)
}

func post[In, Out any](r Registrar, path string, h func(context.Context, In) (Out, error), opts ...RouteOption) {
	Post(r, path, h, append([]RouteOption{Name("post" + nameRe.ReplaceAllString(path, "_"))}, opts...)...)
}

func body(rec *httptest.ResponseRecorder) string { return rec.Body.String() }

func TestDefaultHTTPExceptionHandler(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantHeader map[string]string
		noBody     bool
	}{
		{"detail", exceptions.NewHTTPException(404, "Item not found"), 404, `{"detail":"Item not found"}`, nil, false},
		{"default detail", exceptions.NewHTTPException(404, nil), 404, `{"detail":"Not Found"}`, nil, false},
		{"headers", &exceptions.HTTPException{StatusCode: 404, Detail: "Item not found", Headers: map[string]string{"X-Error": "There goes my error"}},
			404, `{"detail":"Item not found"}`, map[string]string{"X-Error": "There goes my error"}, false},
		{"www-authenticate", &exceptions.HTTPException{StatusCode: 401, Detail: "Not authenticated", Headers: map[string]string{"WWW-Authenticate": "Bearer"}},
			401, `{"detail":"Not authenticated"}`, map[string]string{"Www-Authenticate": "Bearer"}, false},
		{"detail dict", exceptions.NewHTTPException(400, map[string]any{"a": 1, "b": []any{"x", nil}}), 400, `{"detail":{"a":1,"b":["x",null]}}`, nil, false},
		{"detail list", exceptions.NewHTTPException(400, []string{"x", "y"}), 400, `{"detail":["x","y"]}`, nil, false},
		{"empty detail", exceptions.NewHTTPException(400, ""), 400, `{"detail":""}`, nil, false},
		{"teapot phrase", exceptions.NewHTTPException(418, nil), 418, `{"detail":"I'm a Teapot"}`, nil, false},
		{"unknown status phrase", exceptions.NewHTTPException(499, nil), 499, `{"detail":""}`, nil, false},
		{"204 has no body", exceptions.NewHTTPException(204, nil), 204, ``, nil, true},
		{"204 detail disappears", exceptions.NewHTTPException(204, "I should just disappear!"), 204, ``, nil, true},
		{"304 has no body", &exceptions.HTTPException{StatusCode: 304, Headers: map[string]string{"X-A": "b"}}, 304, ``, map[string]string{"X-A": "b"}, true},
		{"wrapped", fmt.Errorf("while loading: %w", exceptions.NewHTTPException(403, "no")), 403, `{"detail":"no"}`, nil, false},
		{"joined", errors.Join(errors.New("x"), exceptions.NewHTTPException(403, "no")), 403, `{"detail":"no"}`, nil, false},
		{"max bytes", &http.MaxBytesError{Limit: 10}, 413, `{"detail":"Content Too Large"}`, nil, false},
	}
	for _, tc := range tests {
		for _, panics := range []bool{false, true} {
			if panics && tc.name == "max bytes" {
				continue // only the pipeline turns the error of the body reader into a 413
			}
			t.Run(fmt.Sprintf("%s/panic=%v", tc.name, panics), func(t *testing.T) {
				t.Parallel()
				a := New()
				raising(a, "/x", tc.err, panics)
				c := &collector{}
				rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
				if rec.Code != tc.wantStatus || body(rec) != tc.wantBody {
					t.Fatalf("got %d %q, want %d %q", rec.Code, body(rec), tc.wantStatus, tc.wantBody)
				}
				for k, v := range tc.wantHeader {
					if got := rec.Header().Get(k); got != v {
						t.Errorf("header %s = %q, want %q", k, got, v)
					}
				}
				if tc.noBody {
					if ct := rec.Header().Get("Content-Type"); ct != "" {
						t.Errorf("Content-Type = %q on a response without a body", ct)
					}
				} else if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type = %q", ct)
				}
				if len(c.errs) != 0 {
					t.Errorf("a handled exception was reported: %v", c.errs)
				}
			})
		}
	}
}

func TestHTTPExceptionWithoutStatusIsAServerError(t *testing.T) {
	t.Parallel()
	a := New()
	raising(a, "/x", &exceptions.HTTPException{Detail: "x"}, false)
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 || body(rec) != "Internal Server Error" || len(c.errs) != 1 {
		t.Fatalf("got %d %q, reported %v", rec.Code, body(rec), c.errs)
	}
}

func TestDefaultRequestValidationHandler(t *testing.T) {
	t.Parallel()
	a := New()
	type in struct {
		ItemID int `path:"item_id"`
	}
	get(a, "/items/{item_id}", func(_ context.Context, in in) (none, error) { return none{}, nil })
	rec := do(a, "GET", "/items/foo")
	want := `{"detail":[{"type":"int_parsing","loc":["path","item_id"],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"foo"}]}`
	if rec.Code != 422 || body(rec) != want {
		t.Fatalf("got %d %q", rec.Code, body(rec))
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestCustomExceptionHandler(t *testing.T) {
	t.Parallel()
	// fastapi docs: handling_errors/tutorial003.
	a := New()
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *unicornError) (responses.Responder, error) {
		return responses.NewJSONResponse(418, map[string]string{"message": "Oops! " + err.Name + " did something. There goes a rainbow..."}), nil
	})
	raising(a, "/u", &unicornError{Name: "yolo"}, false)
	raising(a, "/p", &unicornError{Name: "pan"}, true)
	raising(a, "/w", fmt.Errorf("ctx: %w", &unicornError{Name: "wrapped"}), false)
	for path, want := range map[string]string{
		"/u": `{"message":"Oops! yolo did something. There goes a rainbow..."}`,
		"/p": `{"message":"Oops! pan did something. There goes a rainbow..."}`,
		"/w": `{"message":"Oops! wrapped did something. There goes a rainbow..."}`,
	} {
		rec := do(a, "GET", path)
		if rec.Code != 418 || body(rec) != want {
			t.Errorf("%s: got %d %q", path, rec.Code, body(rec))
		}
	}
}

func TestExceptionHandlerSeesTheRequest(t *testing.T) {
	t.Parallel()
	a := New()
	var path, method string
	var ctxHasRequest bool
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *unicornError) (responses.Responder, error) {
		path, method = r.HTTPRequest().URL.Path, r.HTTPRequest().Method
		ctxHasRequest = ctx == r.HTTPRequest().Context()
		return responses.NewPlainTextResponse(200, "ok"), nil
	})
	raising(a, "/seen", &unicornError{}, false)
	do(a, "GET", "/seen")
	if path != "/seen" || method != "GET" || !ctxHasRequest {
		t.Errorf("path=%q method=%q ctx=%v", path, method, ctxHasRequest)
	}
}

func TestOverrideHTTPExceptionHandler(t *testing.T) {
	t.Parallel()
	// test_exception_handlers.py: the HTTPException handler is replaced, and the
	// 404 of the router goes through it too (handling_errors/tutorial004).
	a := New()
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(err.StatusCode, fmt.Sprint(err.Detail)), nil
	})
	raising(a, "/nope", exceptions.NewHTTPException(418, "Nope! I don't like 3."), false)
	if rec := do(a, "GET", "/nope"); rec.Code != 418 || body(rec) != "Nope! I don't like 3." {
		t.Errorf("got %d %q", rec.Code, body(rec))
	}
	rec := do(a, "GET", "/missing")
	if rec.Code != 404 || body(rec) != "Not Found" {
		// The router raises HTTPException(404) with no detail, which the constructor
		// fills with the phrase: the handler sees what Starlette's handler sees.
		t.Errorf("404: got %d %q", rec.Code, body(rec))
	}
	rec = do(a, "POST", "/nope")
	if rec.Code != 405 {
		// The handler decides what to send; the Allow header is in err.Headers.
		t.Errorf("405: got %d", rec.Code)
	}
}

func TestOverrideRequestValidationHandler(t *testing.T) {
	t.Parallel()
	// handling_errors/tutorial004 and tutorial005.
	a := New()
	type in struct {
		ItemID int `path:"item_id"`
	}
	get(a, "/items/{item_id}", func(_ context.Context, in in) (none, error) { return none{}, nil })
	type item struct {
		Title string `json:"title"`
		Size  int    `json:"size"`
	}
	post(a, "/items/", func(_ context.Context, in struct {
		Body item `body:""`
	}) (item, error) {
		return in.Body, nil
	})
	var gotBody any
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.RequestValidationError) (responses.Responder, error) {
		gotBody = err.Body
		var msg strings.Builder
		msg.WriteString("Validation errors:")
		for _, e := range err.Errors() {
			fmt.Fprintf(&msg, "\nField: %v, Error: %s", e.Loc, e.Msg)
		}
		return responses.NewPlainTextResponse(400, msg.String()), nil
	})
	rec := do(a, "GET", "/items/foo")
	want := "Validation errors:\nField: [path item_id], Error: Input should be a valid integer, unable to parse string as an integer"
	if rec.Code != 400 || body(rec) != want {
		t.Fatalf("got %d %q", rec.Code, body(rec))
	}
	req := httptest.NewRequest("POST", "/items/", strings.NewReader(`{"title":"towel","size":"XL"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("got %d %q", rec.Code, body(rec))
	}
	obj, ok := gotBody.(*schema.Object)
	if !ok {
		t.Fatalf("exc.Body = %#v, want the parsed JSON body", gotBody)
	}
	if v, _ := obj.Get("title"); v != "towel" {
		t.Errorf("exc.Body = %#v", gotBody)
	}
}

func TestDelegateToDefaultHandlers(t *testing.T) {
	t.Parallel()
	// handling_errors/tutorial006.
	a := New()
	var seenHTTP, seenValidation atomic.Int32
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		seenHTTP.Add(1)
		return HTTPExceptionHandler(ctx, r, err)
	})
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.RequestValidationError) (responses.Responder, error) {
		seenValidation.Add(1)
		return RequestValidationExceptionHandler(ctx, r, err)
	})
	type in struct {
		ItemID int `path:"item_id"`
	}
	get(a, "/items/{item_id}", func(_ context.Context, in in) (none, error) {
		if in.ItemID == 3 {
			return none{}, exceptions.NewHTTPException(418, "Nope! I don't like 3.")
		}
		return none{}, nil
	})
	if rec := do(a, "GET", "/items/3"); rec.Code != 418 || body(rec) != `{"detail":"Nope! I don't like 3."}` {
		t.Errorf("got %d %q", rec.Code, body(rec))
	}
	if rec := do(a, "GET", "/items/x"); rec.Code != 422 || !strings.HasPrefix(body(rec), `{"detail":[{"type":"int_parsing"`) {
		t.Errorf("got %d %q", rec.Code, body(rec))
	}
	if seenHTTP.Load() != 1 || seenValidation.Load() != 1 {
		t.Errorf("handlers called %d, %d times", seenHTTP.Load(), seenValidation.Load())
	}
}

func TestStatusHandlersGoBeforeTypeHandlers(t *testing.T) {
	t.Parallel()
	// ExceptionMiddleware: status_handlers.get(exc.status_code) first.
	a := New()
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(err.StatusCode, "type"), nil
	})
	StatusExceptionHandler(a, 404, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(404, "status 404"), nil
	})
	raising(a, "/gone", exceptions.NewHTTPException(404, "x"), false)
	raising(a, "/other", exceptions.NewHTTPException(409, "x"), false)
	if rec := do(a, "GET", "/gone"); body(rec) != "status 404" {
		t.Errorf("/gone: %q", body(rec))
	}
	if rec := do(a, "GET", "/other"); body(rec) != "type" {
		t.Errorf("/other: %q", body(rec))
	}
	// The router's own 404 and 405 take the same way.
	if rec := do(a, "GET", "/missing"); rec.Code != 404 || body(rec) != "status 404" {
		t.Errorf("/missing: %d %q", rec.Code, body(rec))
	}
	if rec := do(a, "POST", "/other"); rec.Code != 405 || body(rec) != "type" {
		t.Errorf("405: %d %q", rec.Code, body(rec))
	}
}

func TestStatusHandlerFor405SeesAllowHeader(t *testing.T) {
	t.Parallel()
	a := New()
	StatusExceptionHandler(a, 405, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		resp := responses.NewJSONResponse(405, map[string]any{"error": "method", "allow": err.Headers["Allow"]})
		return resp, nil
	})
	raising(a, "/x", exceptions.NewHTTPException(400, nil), false)
	rec := do(a, "DELETE", "/x")
	if rec.Code != 405 || body(rec) != `{"allow":"GET","error":"method"}` {
		t.Errorf("got %d %q", rec.Code, body(rec))
	}
}

func TestRouterErrorsAreHTTPExceptions(t *testing.T) {
	t.Parallel()
	a := New()
	raising(a, "/x", exceptions.NewHTTPException(400, nil), false)
	rec := do(a, "GET", "/missing")
	if rec.Code != 404 || body(rec) != `{"detail":"Not Found"}` || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("404: got %d %q %q", rec.Code, body(rec), rec.Header().Get("Content-Type"))
	}
	rec = do(a, "POST", "/x")
	if rec.Code != 405 || body(rec) != `{"detail":"Method Not Allowed"}` || rec.Header().Get("Allow") != "GET" {
		t.Errorf("405: got %d %q Allow=%q", rec.Code, body(rec), rec.Header().Get("Allow"))
	}
	// redirect_slashes is a response, not an exception.
	rec = do(a, "GET", "/x/")
	if rec.Code != 307 {
		t.Errorf("redirect: got %d", rec.Code)
	}
}

func TestHandlerOrderIsRegistrationOrder(t *testing.T) {
	t.Parallel()
	// A wide interface that *unicornError satisfies, and the specific type: the first
	// registered wins, so registering the wide one first hides the other.
	type named interface {
		error
		UnicornName() string
	}
	wide := func(ctx context.Context, r *Request, err named) (responses.Responder, error) {
		return responses.NewPlainTextResponse(200, "wide "+err.UnicornName()), nil
	}
	specific := func(ctx context.Context, r *Request, err *unicornError) (responses.Responder, error) {
		return responses.NewPlainTextResponse(200, "specific"), nil
	}
	for name, tc := range map[string]struct {
		first, second func(*App)
		want          string
	}{
		"wide first": {
			func(a *App) { ExceptionHandler(a, wide) }, func(a *App) { ExceptionHandler(a, specific) }, "wide yolo",
		},
		"specific first": {
			func(a *App) { ExceptionHandler(a, specific) }, func(a *App) { ExceptionHandler(a, wide) }, "specific",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.first(a)
			tc.second(a)
			raising(a, "/u", &unicornError{Name: "yolo"}, false)
			if rec := do(a, "GET", "/u"); body(rec) != tc.want {
				t.Errorf("got %q, want %q", body(rec), tc.want)
			}
		})
	}
}

// apiError wraps an HTTPException, as an application error type would.
type apiError struct{ HTTP *exceptions.HTTPException }

func (e *apiError) Error() string { return "api: " + e.HTTP.Error() }
func (e *apiError) Unwrap() error { return e.HTTP }

func TestOuterTypeBeatsWhatItWraps(t *testing.T) {
	t.Parallel()
	// The chain is walked from the outside in; Starlette looks at the class of the
	// exception itself, so the handler of the outer type wins over the (default)
	// handler of the HTTPException inside.
	a := New()
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *apiError) (responses.Responder, error) {
		return responses.NewPlainTextResponse(err.HTTP.StatusCode, "api error handler"), nil
	})
	raising(a, "/outer", &apiError{HTTP: exceptions.NewHTTPException(409, "x")}, false)
	raising(a, "/wrapped", fmt.Errorf("ctx: %w", &apiError{HTTP: exceptions.NewHTTPException(409, "x")}), false)
	raising(a, "/joined", errors.Join(errors.New("a"), &apiError{HTTP: exceptions.NewHTTPException(409, "x")}), false)
	raising(a, "/plain", exceptions.NewHTTPException(409, "plain"), false)
	for path, want := range map[string]string{
		"/outer": "api error handler", "/wrapped": "api error handler", "/joined": "api error handler",
		"/plain": `{"detail":"plain"}`,
	} {
		if rec := do(a, "GET", path); rec.Code != 409 || body(rec) != want {
			t.Errorf("%s: got %d %q, want %q", path, rec.Code, body(rec), want)
		}
	}
	// Without a handler for the outer type, the HTTPException inside answers, also by
	// its status handler.
	b := New()
	StatusExceptionHandler(b, 409, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(409, "status 409"), nil
	})
	raising(b, "/outer", &apiError{HTTP: exceptions.NewHTTPException(409, "x")}, false)
	if rec := do(b, "GET", "/outer"); rec.Code != 409 || body(rec) != "status 409" {
		t.Errorf("inner status handler: got %d %q", rec.Code, body(rec))
	}
	// A status handler of an outer level goes before the type handlers of the next.
	c := New()
	ExceptionHandler(c, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(409, "type"), nil
	})
	StatusExceptionHandler(c, 409, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(409, "status"), nil
	})
	raising(c, "/x", fmt.Errorf("w: %w", exceptions.NewHTTPException(409, "x")), false)
	if rec := do(c, "GET", "/x"); body(rec) != "status" {
		t.Errorf("status before type: %q", body(rec))
	}
}

func TestStatus500IsAlsoTheServerErrorHandler(t *testing.T) {
	t.Parallel()
	// FastAPI.build_middleware_stack: the key 500 is the error handler of
	// ServerErrorMiddleware, like Exception.
	a := New()
	var seen []int
	StatusExceptionHandler(a, 500, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		seen = append(seen, err.StatusCode)
		return responses.NewJSONResponse(500, map[string]any{"handler": "500", "detail": err.Detail}), nil
	})
	raising(a, "/err", errors.New("oops"), false)
	Get(a, "/panic", func(context.Context, none) (none, error) { panic("p") }, Name("panic"))
	raising(a, "/http500", exceptions.NewHTTPException(500, "boom"), false)
	for path, want := range map[string]string{
		"/err":     `{"detail":"Internal Server Error","handler":"500"}`,
		"/panic":   `{"detail":"Internal Server Error","handler":"500"}`,
		"/http500": `{"detail":"boom","handler":"500"}`,
	} {
		c := &collector{}
		rec := serveWithReporter(a, c, httptest.NewRequest("GET", path, nil))
		if rec.Code != 500 || body(rec) != want {
			t.Errorf("%s: got %d %q, want %q", path, rec.Code, body(rec), want)
		}
		wantReports := 1
		if path == "/http500" {
			wantReports = 0 // a handled HTTPException is not a server error
		}
		if len(c.errs) != wantReports {
			t.Errorf("%s: reported %v", path, c.errs)
		}
	}
	// The last registration wins between the two ways to install the server handler.
	ExceptionHandler(a, func(ctx context.Context, r *Request, err error) (responses.Responder, error) {
		return responses.NewPlainTextResponse(500, "error handler"), nil
	})
	if rec := do(a, "GET", "/err"); body(rec) != "error handler" {
		t.Errorf("after ExceptionHandler[error]: %q", body(rec))
	}
	// Debug mode shows the page first.
	d := New(Debug(true))
	StatusExceptionHandler(d, 500, func(context.Context, *Request, *exceptions.HTTPException) (responses.Responder, error) {
		t.Error("debug mode must not call the 500 handler")
		return nil, nil
	})
	raising(d, "/err", errors.New("oops"), false)
	if rec := do(d, "GET", "/err"); rec.Code != 500 || !strings.Contains(body(rec), "oops") {
		t.Errorf("debug: %d %.60q", rec.Code, body(rec))
	}
}

func TestFastErrorsAnswerLikeTheDefaultHandler(t *testing.T) {
	t.Parallel()
	// The router answers its own 404 and 405 directly when nothing can see them; the
	// bytes are those of the default handler (which a delegating handler forces).
	fast := New()
	slow := New()
	ExceptionHandler(slow, HTTPExceptionHandler)
	for _, a := range []*App{fast, slow} {
		raising(a, "/x", exceptions.NewHTTPException(400, nil), false)
		get(a, "/y", func(context.Context, none) (none, error) { return none{}, nil })
		post(a, "/y", func(context.Context, none) (none, error) { return none{}, nil })
	}
	if err := fast.Build(); err != nil || !fast.dispatch.Load().FastErrors() {
		t.Fatalf("the plain app must take the fast path: %v", err)
	}
	if err := slow.Build(); err != nil || slow.dispatch.Load().FastErrors() {
		t.Fatalf("an *HTTPException handler must disable it: %v", err)
	}
	for _, tc := range []struct{ method, path string }{
		{"GET", "/missing"}, {"POST", "/x"}, {"DELETE", "/y"}, {"HEAD", "/x"}, {"PUT", "/y"},
	} {
		f, s := do(fast, tc.method, tc.path), do(slow, tc.method, tc.path)
		if f.Code != s.Code || body(f) != body(s) || f.Header().Get("Allow") != s.Header().Get("Allow") ||
			f.Header().Get("Content-Type") != s.Header().Get("Content-Type") || f.Header().Get("Content-Length") != s.Header().Get("Content-Length") {
			t.Errorf("%s %s: fast %d %q %v, slow %d %q %v", tc.method, tc.path, f.Code, body(f), f.Header(), s.Code, body(s), s.Header())
		}
	}
	if rec := do(fast, "DELETE", "/y"); rec.Header().Get("Allow") != "GET" {
		t.Errorf("Allow = %q", rec.Header().Get("Allow"))
	}
}

func TestFastErrorsConditions(t *testing.T) {
	t.Parallel()
	h := func(context.Context, *Request, *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(200, "x"), nil
	}
	for name, tc := range map[string]struct {
		setup func(*App)
		fast  bool
	}{
		"none":          {func(*App) {}, true},
		"other status":  {func(a *App) { StatusExceptionHandler(a, 418, h) }, true},
		"404":           {func(a *App) { StatusExceptionHandler(a, 404, h) }, false},
		"405":           {func(a *App) { StatusExceptionHandler(a, 405, h) }, false},
		"HTTPException": {func(a *App) { ExceptionHandler(a, h) }, false},
		"other type": {func(a *App) {
			ExceptionHandler(a, func(context.Context, *Request, *unicornError) (responses.Responder, error) { return nil, nil })
		}, true},
		"validation": {func(a *App) { ExceptionHandler(a, RequestValidationExceptionHandler) }, true},
		"server error": {func(a *App) {
			ExceptionHandler(a, func(context.Context, *Request, error) (responses.Responder, error) { return nil, nil })
		}, true},
		"500 is not a router": {func(a *App) { StatusExceptionHandler(a, 500, h) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.setup(a)
			raising(a, "/x", errors.New("x"), false)
			if err := a.Build(); err != nil {
				t.Fatal(err)
			}
			if got := a.dispatch.Load().FastErrors(); got != tc.fast {
				t.Errorf("fastErrors = %v, want %v", got, tc.fast)
			}
		})
	}
	// A registration after the build switches the path on the next build.
	a := New()
	raising(a, "/x", errors.New("x"), false)
	if rec := do(a, "GET", "/missing"); body(rec) != `{"detail":"Not Found"}` {
		t.Fatalf("fast: %q", body(rec))
	}
	StatusExceptionHandler(a, 404, func(context.Context, *Request, *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(404, "custom"), nil
	})
	if rec := do(a, "GET", "/missing"); body(rec) != "custom" {
		t.Errorf("after registering: %q", body(rec))
	}
}

func TestWebSocketCloseFallbacks(t *testing.T) {
	wsLeakCheck(t)
	long := strings.Repeat("é", 100) // 200 bytes
	a := New()
	for path, err := range map[string]error{
		"/long":    exceptions.NewWebSocketException(4000, long),
		"/badcode": exceptions.NewWebSocketException(1006, "reserved"),
		"/badutf":  exceptions.NewWebSocketException(4001, "a\xffb"),
	} {
		WebSocketRoute(a, path, func(ctx context.Context, ws *WebSocket, in none) error {
			if aerr := ws.Accept(ctx); aerr != nil {
				return aerr
			}
			return err
		}, Name("ws"+nameRe.ReplaceAllString(path, "_")))
	}
	s := &wsTestServer{Server: httptest.NewServer(a)}
	t.Cleanup(s.Close)

	c, _ := wsConnect(t, s, wsDialOpts{path: "/long"})
	code, reason := wsClientCloseCode(t, c)
	if code != 4000 || len(reason) > 123 || !utf8.ValidString(reason) || !strings.HasPrefix(long, reason) || len(reason) < 120 {
		t.Errorf("long: %d %d bytes %q", code, len(reason), reason)
	}
	c, _ = wsConnect(t, s, wsDialOpts{path: "/badcode"})
	if code, _ := wsClientCloseCode(t, c); code != 1011 {
		t.Errorf("a code that cannot be sent: %d, want 1011", code)
	}
	c, _ = wsConnect(t, s, wsDialOpts{path: "/badutf"})
	if code, reason := wsClientCloseCode(t, c); code != 4001 || !utf8.ValidString(reason) {
		t.Errorf("invalid UTF-8: %d %q", code, reason)
	}
}

func TestTruncateUTF8(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"abc", 5, "abc"}, {"abc", 2, "ab"}, {"éé", 3, "é"}, {"éé", 4, "éé"}, {"日本", 4, "日"}, {"", 3, ""}, {"é", 0, ""},
	} {
		if got := truncateUTF8(tc.in, tc.n); got != tc.want {
			t.Errorf("truncateUTF8(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
}

func TestRegisteringTheSameTypeTwiceReplaces(t *testing.T) {
	t.Parallel()
	a := New()
	for _, s := range []string{"one", "two"} {
		ExceptionHandler(a, func(ctx context.Context, r *Request, err *unicornError) (responses.Responder, error) {
			return responses.NewPlainTextResponse(200, s), nil
		})
	}
	raising(a, "/u", &unicornError{}, false)
	if rec := do(a, "GET", "/u"); body(rec) != "two" {
		t.Errorf("got %q", body(rec))
	}
}

func TestDefaultHandlersAreBeforeUserInterfaces(t *testing.T) {
	t.Parallel()
	// A handler for the ValidationException interface sees the validation errors
	// that nothing more specific handles (the response one), not the request one,
	// which has the default handler.
	a := New()
	ExceptionHandler(a, func(ctx context.Context, r *Request, err exceptions.ValidationException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(599, fmt.Sprintf("%T", err)), nil
	})
	raising(a, "/resp", exceptions.NewResponseValidationError(nil, nil), false)
	if rec := do(a, "GET", "/resp"); rec.Code != 599 || body(rec) != "*exceptions.ResponseValidationError" {
		t.Errorf("got %d %q", rec.Code, body(rec))
	}
	type in struct {
		N int `query:"n"`
	}
	get(a, "/req", func(_ context.Context, in in) (none, error) { return none{}, nil })
	if rec := do(a, "GET", "/req?n=x"); rec.Code != 422 {
		t.Errorf("request validation: got %d", rec.Code)
	}
}

func TestHandlerFailures(t *testing.T) {
	t.Parallel()
	tests := map[string]func(context.Context, *Request, *unicornError) (responses.Responder, error){
		"error": func(context.Context, *Request, *unicornError) (responses.Responder, error) {
			return nil, errors.New("handler failed")
		},
		"nil responder": func(context.Context, *Request, *unicornError) (responses.Responder, error) { return nil, nil },
		"panic":         func(context.Context, *Request, *unicornError) (responses.Responder, error) { panic("handler panicked") },
		"http exception is not handled again": func(context.Context, *Request, *unicornError) (responses.Responder, error) {
			return nil, exceptions.NewHTTPException(400, "from the handler")
		},
		"bad status": func(context.Context, *Request, *unicornError) (responses.Responder, error) {
			return responses.NewResponse(5, nil, ""), nil
		},
	}
	for name, h := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := New()
			ExceptionHandler(a, h)
			raising(a, "/u", &unicornError{}, false)
			c := &collector{}
			rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/u", nil))
			if rec.Code != 500 || body(rec) != "Internal Server Error" {
				t.Fatalf("got %d %q", rec.Code, body(rec))
			}
			if len(c.errs) != 1 {
				t.Fatalf("reported %v", c.errs)
			}
		})
	}
}

func TestHandlerFailureGoesToTheServerErrorHandler(t *testing.T) {
	t.Parallel()
	a := New()
	ExceptionHandler(a, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		return nil, exceptions.NewHTTPException(400, "from the handler")
	})
	var got error
	ExceptionHandler(a, func(ctx context.Context, r *Request, err error) (responses.Responder, error) {
		got = err
		return responses.NewJSONResponse(500, map[string]string{"exception": "server-error"}), nil
	})
	raising(a, "/u", &unicornError{}, false)
	rec := do(a, "GET", "/u")
	if rec.Code != 500 || body(rec) != `{"exception":"server-error"}` {
		t.Fatalf("got %d %q", rec.Code, body(rec))
	}
	var he *exceptions.HTTPException
	if !errors.As(got, &he) || he.Detail != "from the handler" {
		t.Errorf("server error handler got %v", got)
	}
}

func TestServerErrorHandlerRegistration(t *testing.T) {
	t.Parallel()
	// test_exception_handlers.py: Exception: server_error_exception_handler.
	a := New()
	var seen []error
	ExceptionHandler(a, func(ctx context.Context, r *Request, err error) (responses.Responder, error) {
		seen = append(seen, err)
		return responses.NewJSONResponse(500, map[string]string{"exception": "server-error"}), nil
	})
	raising(a, "/err", errors.New("oops"), false)
	raising(a, "/panic", errors.New("oops"), true)
	get(a, "/str", func(context.Context, none) (none, error) { panic("a string") })
	get(a, "/nil", func(context.Context, none) (none, error) {
		m := nilMap()
		m["x"] = 1
		return none{}, nil
	})
	for _, p := range []string{"/err", "/panic", "/str", "/nil"} {
		c := &collector{}
		rec := serveWithReporter(a, c, httptest.NewRequest("GET", p, nil))
		if rec.Code != 500 || body(rec) != `{"exception":"server-error"}` {
			t.Errorf("%s: got %d %q", p, rec.Code, body(rec))
		}
		if len(c.errs) != 1 {
			t.Errorf("%s: the error must still be reported (Starlette re-raises), got %v", p, c.errs)
		}
	}
	if len(seen) != 4 || seen[0].Error() != "oops" {
		t.Errorf("handler saw %v", seen)
	}
	var re interface{ RuntimeError() }
	if !errors.As(seen[3], &re) {
		t.Errorf("a runtime panic reaches the handler as its runtime.Error, got %T", seen[3])
	}
}

func TestHTTPException500IsAHandledException(t *testing.T) {
	t.Parallel()
	// An HTTPException(500) is a normal HTTPException (ExceptionMiddleware handles
	// it); it is not a server error and is not reported.
	a := New()
	raising(a, "/x", exceptions.NewHTTPException(500, "boom"), false)
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 || body(rec) != `{"detail":"boom"}` || len(c.errs) != 0 {
		t.Errorf("got %d %q, reported %v", rec.Code, body(rec), c.errs)
	}
}

func TestResponseValidationErrorIsAServerError(t *testing.T) {
	t.Parallel()
	a := New()
	type user struct {
		Name string `json:"name"`
	}
	get(a, "/bad", func(context.Context, none) (any, error) { return map[string]any{}, nil }, ResponseModel[user]())
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/bad", nil))
	if rec.Code != 500 || body(rec) != "Internal Server Error" || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("got %d %q %q", rec.Code, body(rec), rec.Header().Get("Content-Type"))
	}
	var rve *exceptions.ResponseValidationError
	if len(c.errs) != 1 || !errors.As(c.errs[0], &rve) || rve.Endpoint.Function == "" {
		t.Fatalf("reported %v", c.errs)
	}
	// A handler for it can be registered (it is a plain exception type).
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.ResponseValidationError) (responses.Responder, error) {
		return responses.NewJSONResponse(500, map[string]any{"n": len(err.Errors())}), nil
	})
	rec = do(a, "GET", "/bad")
	if rec.Code != 500 || body(rec) != `{"n":1}` {
		t.Errorf("custom: got %d %q", rec.Code, body(rec))
	}
}

func TestClientDisconnectIsSilent(t *testing.T) {
	t.Parallel()
	a := New()
	raising(a, "/x", fmt.Errorf("read: %w", responses.ErrClientDisconnect), false)
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
	if body(rec) != "" || len(c.errs) != 0 {
		t.Errorf("got %d %q, reported %v", rec.Code, body(rec), c.errs)
	}
}

func TestHandledExceptionAfterTheResponseStarted(t *testing.T) {
	t.Parallel()
	// _exception_handler.py: "Caught handled exception, but response already
	// started." is a RuntimeError, which the server-error layer cannot answer
	// either: the connection is aborted.
	a := New()
	called := false
	ExceptionHandler(a, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		called = true
		return responses.NewPlainTextResponse(200, "late"), nil
	})
	a.AddRoute("/start", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("partial"))
		panic(&unicornError{})
	}))
	c := &collector{}
	var recovered any
	rec := httptest.NewRecorder()
	func() {
		defer func() { recovered = recover() }()
		a.ServeHTTP(rec, httptest.NewRequest("GET", "/start", nil).WithContext(withReporterCtx(c)))
	}()
	if recovered != http.ErrAbortHandler {
		t.Errorf("recovered %v, want http.ErrAbortHandler", recovered)
	}
	if called {
		t.Error("the handler must not run after the response started")
	}
	if rec.Body.String() != "partial" {
		t.Errorf("body = %q", rec.Body.String())
	}
	if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "response already started") {
		t.Errorf("reported %v", c.errs)
	}
}

func TestUnhandledPanicsAreNotHandledAsExceptions(t *testing.T) {
	t.Parallel()
	a := New()
	called := false
	ExceptionHandler(a, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		called = true
		return responses.NewPlainTextResponse(200, "x"), nil
	})
	get(a, "/s", func(context.Context, none) (none, error) { panic("boom") })
	rec := do(a, "GET", "/s")
	if rec.Code != 500 || body(rec) != "Internal Server Error" || called {
		t.Errorf("got %d %q (handler called: %v)", rec.Code, body(rec), called)
	}
}

func TestErrAbortHandlerPassesThroughTheExceptionLayer(t *testing.T) {
	t.Parallel()
	a := New()
	get(a, "/s", func(context.Context, none) (none, error) { panic(http.ErrAbortHandler) })
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		do(a, "GET", "/s")
	}()
	if recovered != http.ErrAbortHandler {
		t.Errorf("recovered %v", recovered)
	}
}

func TestUserMiddlewareSitsOutsideTheExceptionLayer(t *testing.T) {
	t.Parallel()
	// FastAPI: user middleware wraps ExceptionMiddleware, so it sees the response
	// of a handled exception and never the exception.
	a := New()
	var status int
	a.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					t.Errorf("middleware saw a panic: %v", v)
					panic(v)
				}
			}()
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			status = rec.Code
			w.Header().Set("X-Mw", "1")
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
		})
	})
	raising(a, "/x", exceptions.NewHTTPException(404, "nope"), false)
	rec := do(a, "GET", "/x")
	if status != 404 || rec.Header().Get("X-Mw") != "1" || body(rec) != `{"detail":"nope"}` {
		t.Errorf("status=%d got %d %q", status, rec.Code, body(rec))
	}
	// An exception raised by the middleware itself is not handled: the
	// server-error layer is outside it, the exception layer is inside.
	b := New()
	b.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic(exceptions.NewHTTPException(403, "from middleware"))
		})
	})
	if rec := do(b, "GET", "/x"); rec.Code != 500 || body(rec) != "Internal Server Error" {
		t.Errorf("middleware panic: got %d %q", rec.Code, body(rec))
	}
}

func TestExceptionHandlersAfterBuildTakeEffect(t *testing.T) {
	t.Parallel()
	a := New()
	raising(a, "/u", &unicornError{}, false)
	if rec := do(a, "GET", "/u"); rec.Code != 500 {
		t.Fatalf("before: %d", rec.Code)
	}
	ExceptionHandler(a, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		return responses.NewPlainTextResponse(418, "late"), nil
	})
	if rec := do(a, "GET", "/u"); rec.Code != 418 {
		t.Errorf("after: %d", rec.Code)
	}
}

func TestMountedAppHasItsOwnHandlers(t *testing.T) {
	t.Parallel()
	// A Mount serves a separate application with its own ExceptionMiddleware: the
	// parent's handlers do not apply inside it (and the sub-app's do not apply
	// outside).
	parent := New()
	sub := New()
	ExceptionHandler(parent, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		return responses.NewPlainTextResponse(418, "parent"), nil
	})
	ExceptionHandler(sub, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		return responses.NewPlainTextResponse(418, "sub"), nil
	})
	StatusExceptionHandler(sub, 404, func(context.Context, *Request, *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(404, "sub 404"), nil
	})
	raising(parent, "/p", &unicornError{}, false)
	raising(sub, "/s", &unicornError{}, false)
	parent.Mount("/sub", sub)
	for path, want := range map[string]string{"/p": "parent", "/sub/s": "sub", "/sub/missing": "sub 404"} {
		if rec := do(parent, "GET", path); body(rec) != want {
			t.Errorf("%s: got %d %q, want %q", path, rec.Code, body(rec), want)
		}
	}
	if rec := do(parent, "GET", "/missing"); body(rec) != `{"detail":"Not Found"}` {
		t.Errorf("parent 404: %q", body(rec))
	}
}

func TestIncludedRouterErrorsUseTheAppHandlers(t *testing.T) {
	t.Parallel()
	app := New()
	r := NewRouter()
	raising2(r, "/u", &unicornError{})
	app.IncludeRouter(r, Prefix("/r"))
	ExceptionHandler(app, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
		return responses.NewPlainTextResponse(418, "app"), nil
	})
	if rec := do(app, "GET", "/r/u"); body(rec) != "app" {
		t.Errorf("got %d %q", rec.Code, body(rec))
	}
}

func raising2(r Registrar, path string, err error) {
	get(r, path, func(context.Context, none) (none, error) { return none{}, err })
}

func TestNilHandlerPanicsAtRegistration(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("a nil handler must panic at registration (a programming error)")
		}
	}()
	ExceptionHandler[*unicornError](New(), nil)
}

func TestStatusHandlerValidation(t *testing.T) {
	t.Parallel()
	for _, status := range []int{0, 99, 1000} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("status %d must panic", status)
				}
			}()
			StatusExceptionHandler(New(), status, func(context.Context, *Request, *exceptions.HTTPException) (responses.Responder, error) {
				return nil, nil
			})
		}()
	}
}

func TestWebSocketHandshakeErrorsSkipTheHTTPHandlers(t *testing.T) {
	t.Parallel()
	// ExceptionMiddleware gives a WebSocket connection to the handler, which an HTTP
	// handler cannot answer; here the errors of a handshake are not HTTP exceptions:
	// the route closes the connection itself (webSocketCloseFor) and anything else is a
	// server error.
	a := New()
	a.Mount("/m", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(exceptions.NewHTTPException(404, "nope"))
	}))
	if rec := do(a, "GET", "/m/x"); rec.Code != 404 || body(rec) != `{"detail":"nope"}` {
		t.Errorf("http: got %d %q", rec.Code, body(rec))
	}
	rec := do(a, "GET", "/m/x", "Connection", "Upgrade", "Upgrade", "websocket")
	if rec.Code != 500 {
		t.Errorf("handshake: got %d %q", rec.Code, body(rec))
	}
}

func TestWebSocketCloseFor(t *testing.T) {
	t.Parallel()
	// starlette ExceptionMiddleware.websocket_exception and fastapi
	// websocket_request_validation_exception_handler.
	code, reason, ok := webSocketCloseFor(fmt.Errorf("w: %w", exceptions.NewWebSocketException(1008, "denied")))
	if !ok || code != 1008 || reason != "denied" {
		t.Errorf("WebSocketException: %d %q %v", code, reason, ok)
	}
	ve := exceptions.NewWebSocketRequestValidationError([]schema.ErrorDetail{
		{Type: "missing", Loc: schema.Loc{"query", "token"}, Msg: "Field required", Input: nil},
	})
	code, reason, ok = webSocketCloseFor(ve)
	if !ok || code != 1008 || reason != `[{"type":"missing","loc":["query","token"],"msg":"Field required","input":null}]` {
		t.Errorf("WebSocketRequestValidationError: %d %q %v", code, reason, ok)
	}
	if _, _, ok := webSocketCloseFor(errors.New("x")); ok {
		t.Error("an ordinary error must not match")
	}
	if _, _, ok := webSocketCloseFor(exceptions.NewHTTPException(404, nil)); ok {
		t.Error("an HTTPException must not match")
	}
}

func TestWebSocketRouteExceptionsClose(t *testing.T) {
	wsLeakCheck(t)
	// WebSocketException closes with its code and reason; before Accept the handshake
	// is refused (403, as uvicorn does for a close before accept).
	a := New()
	WebSocketRoute(a, "/before", func(ctx context.Context, ws *WebSocket, in none) error {
		return exceptions.NewWebSocketException(1008, "denied")
	}, Name("ws_before"))
	WebSocketRoute(a, "/after", func(ctx context.Context, ws *WebSocket, in none) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return exceptions.NewWebSocketException(4001, "after accept")
	}, Name("ws_after"))
	WebSocketRoute(a, "/invalid", func(ctx context.Context, ws *WebSocket, in none) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return exceptions.NewWebSocketRequestValidationError([]schema.ErrorDetail{
			{Type: "missing", Loc: schema.Loc{"query", "token"}, Msg: "Field required"},
		})
	}, Name("ws_invalid"))
	s := &wsTestServer{Server: httptest.NewServer(a)}
	t.Cleanup(s.Close)

	_, resp, _, nc := wsDial(t, s, wsDialOpts{path: "/before"})
	nc.Close()
	if resp.StatusCode != 403 {
		t.Errorf("before accept: status %d, want 403", resp.StatusCode)
	}
	c, _ := wsConnect(t, s, wsDialOpts{path: "/after"})
	if code, reason := wsClientCloseCode(t, c); code != 4001 || reason != "after accept" {
		t.Errorf("after accept: %d %q", code, reason)
	}
	c, _ = wsConnect(t, s, wsDialOpts{path: "/invalid"})
	code, reason := wsClientCloseCode(t, c)
	if code != 1008 || !strings.Contains(reason, `"type":"missing"`) {
		t.Errorf("validation: %d %q", code, reason)
	}
}

func FuzzHTTPExceptionResponse(f *testing.F) {
	f.Add(404, "Item not found", "X-Error", "v", false)
	f.Add(204, "", "", "", true)
	f.Add(0, "x", "A", "b\r\nSet-Cookie: c=d", false)
	f.Add(-5, "\xff\xfe", "\x00", "\x7f", true)
	f.Add(1000, "é", "Content-Length", "99999", false)
	f.Fuzz(func(t *testing.T, status int, detail, key, val string, panics bool) {
		e := &exceptions.HTTPException{StatusCode: status, Detail: detail}
		if key != "" {
			e.Headers = map[string]string{key: val}
		}
		a := New()
		raising(a, "/x", e, panics)
		c := &collector{}
		rec := httptest.NewRecorder()
		func() {
			// The layers answer every error; nothing but a deliberate abort escapes.
			defer func() {
				if v := recover(); v != nil && v != http.ErrAbortHandler {
					t.Fatalf("a panic escaped the stack: %v", v)
				}
			}()
			a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil).WithContext(withReporterCtx(c)))
		}()
		valid := status >= 100 && status <= 999 && (status >= 200 || status == 101)
		switch {
		case valid && rec.Code != status && rec.Code != 500:
			t.Fatalf("status %d answered %d", status, rec.Code)
		case !valid && rec.Code != 500:
			t.Fatalf("invalid status %d answered %d", status, rec.Code)
		}
	})
}

func TestRegisterWhileServing(t *testing.T) {
	t.Parallel()
	// Registrations are guarded; a request sees either the old or the new build.
	a := New()
	raising(a, "/u", &unicornError{}, false)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			ExceptionHandler(a, func(context.Context, *Request, *unicornError) (responses.Responder, error) {
				return responses.NewPlainTextResponse(418, "x"), nil
			})
			StatusExceptionHandler(a, 404, func(context.Context, *Request, *exceptions.HTTPException) (responses.Responder, error) {
				return responses.NewPlainTextResponse(404, "x"), nil
			})
		}
	}()
	for range 200 {
		if rec := do(a, "GET", "/u"); rec.Code != 500 && rec.Code != 418 {
			t.Fatalf("got %d", rec.Code)
		}
	}
	<-done
	if rec := do(a, "GET", "/u"); rec.Code != 418 {
		t.Errorf("final: %d", rec.Code)
	}
}
