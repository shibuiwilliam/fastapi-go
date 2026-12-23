package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// Starlette: StaticFiles.get_response raises HTTPException(404); the handler of the
// app (FastAPI: http_exception_handler) answers it.

func raiser(exc *exceptions.HTTPException) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		RaiseHTTPException(w, r, exc)
	})
}

func serveApp(a *App, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestRaiseHTTPExceptionOutsideApp(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		exc    *exceptions.HTTPException
		status int
		body   string
		allow  string
	}{
		{"not found", exceptions.NewHTTPException(404, "Not Found"), 404, "Not Found", ""},
		{"nil detail is the phrase", exceptions.NewHTTPException(404, nil), 404, "Not Found", ""},
		{"headers", &exceptions.HTTPException{StatusCode: 405, Detail: "Method Not Allowed", Headers: map[string]string{"Allow": "GET, HEAD"}}, 405, "Method Not Allowed", "GET, HEAD"},
		{"non-string detail", exceptions.NewHTTPException(400, 42), 400, "42", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			raiser(tc.exc).ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, tc.status, tc.body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
				t.Errorf("Content-Type = %q", ct)
			}
			if got := rec.Header().Get("Allow"); got != tc.allow {
				t.Errorf("Allow = %q, want %q", got, tc.allow)
			}
		})
	}
	t.Run("bodyless status", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		raiser(exceptions.NewHTTPException(304, nil)).ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
		if rec.Code != 304 || rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
			t.Errorf("got %d %q %v", rec.Code, rec.Body, rec.Header())
		}
	})
}

// A request whose Info has no App (uvicorn's proxy support installs such an Info) is
// still outside an App.
func TestRaiseHTTPExceptionInfoWithoutApp(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	r := conninfo.With(httptest.NewRequest("GET", "/x", nil), &conninfo.Info{})
	raiser(exceptions.NewHTTPException(404, "Not Found")).ServeHTTP(rec, r)
	if rec.Code != 404 || rec.Body.String() != "Not Found" {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
}

func TestRaiseHTTPExceptionInApp(t *testing.T) {
	t.Parallel()
	a := New()
	a.Mount("/m", raiser(&exceptions.HTTPException{StatusCode: 405, Detail: "Method Not Allowed", Headers: map[string]string{"Allow": "GET, HEAD"}}))
	rec := serveApp(a, "POST", "/m/x")
	if rec.Code != 405 || rec.Body.String() != `{"detail":"Method Not Allowed"}` {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
	if rec.Header().Get("Allow") != "GET, HEAD" || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestRaiseHTTPExceptionCustomHandler(t *testing.T) {
	t.Parallel()
	a := New()
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(err.StatusCode, "custom: "+err.Error()), nil
	})
	a.Mount("/m", raiser(exceptions.NewHTTPException(404, "Not Found")))
	rec := serveApp(a, "GET", "/m/x")
	if rec.Code != 404 || rec.Body.String() != "custom: 404: Not Found" {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}

	b := New()
	StatusExceptionHandler(b, 404, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(404, "status handler"), nil
	})
	b.Mount("/m", raiser(exceptions.NewHTTPException(404, "Not Found")))
	if rec := serveApp(b, "GET", "/m/x"); rec.Body.String() != "status handler" {
		t.Errorf("status handler: got %d %q", rec.Code, rec.Body)
	}
}

// User middleware is outside the exception layer: it adds its headers to the response
// of the handler (CORS, for one).
func TestRaiseHTTPExceptionMiddlewareSeesResponse(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Outer", "yes")
			next.ServeHTTP(w, r)
		})
	})
	a.Mount("/m", raiser(exceptions.NewHTTPException(404, "Not Found")))
	rec := serveApp(a, "GET", "/m/x")
	if rec.Code != 404 || rec.Header().Get("X-Outer") != "yes" || rec.Body.String() != `{"detail":"Not Found"}` {
		t.Errorf("got %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

// A sub-application answers with its own handlers (Starlette: the ExceptionMiddleware
// of the innermost app).
func TestRaiseHTTPExceptionSubApp(t *testing.T) {
	t.Parallel()
	sub := New()
	ExceptionHandler(sub, func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(err.StatusCode, "sub"), nil
	})
	sub.Mount("/m", raiser(exceptions.NewHTTPException(404, "Not Found")))
	a := New()
	a.Mount("/sub", sub)
	if rec := serveApp(a, "GET", "/sub/m/x"); rec.Body.String() != "sub" {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
}

// Once the response has started the app cannot answer with the exception: the
// server-error layer takes it (Starlette: "Caught handled exception, but response
// already started.").
func TestRaiseHTTPExceptionAfterResponseStarted(t *testing.T) {
	t.Parallel()
	a := New()
	a.Mount("/m", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		RaiseHTTPException(w, r, exceptions.NewHTTPException(404, "Not Found"))
	}))
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			// The server-error layer aborts the connection of a response that is on
			// the wire already (net/http's way: http.ErrAbortHandler).
			if v := recover(); v != http.ErrAbortHandler {
				t.Errorf("recovered %v, want http.ErrAbortHandler", v)
			}
		}()
		a.ServeHTTP(rec, httptest.NewRequest("GET", "/m/x", nil))
	}()
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "partial") || strings.Contains(rec.Body.String(), "detail") {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
}

// A zero status is a programming error, in or out of an app.
func TestRaiseHTTPExceptionNoStatus(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	raiser(&exceptions.HTTPException{}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
}

func TestRaiseHTTPExceptionNil(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	RaiseHTTPException(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil), nil)
}
