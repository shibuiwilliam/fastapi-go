package middleware_test

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// These tests run the middleware in a fastapi.App, where the other layers are: the
// exception handlers inside (so their responses, 404 and 422 included, pass through the
// middleware), a body limit outside, and other middleware next to it.

type none struct{}

type itemIn struct {
	ID int `query:"id"`
}

func newCORSApp(opts ...middleware.CORSOption) *fastapi.App {
	app := fastapi.New(fastapi.MaxBodySize(64))
	fastapi.Get(app, "/", func(context.Context, none) (map[string]string, error) {
		return map[string]string{"message": "Hello World"}, nil
	}, fastapi.Name("root"))
	fastapi.Get(app, "/items", func(_ context.Context, in itemIn) (map[string]int, error) {
		return map[string]int{"id": in.ID}, nil
	}, fastapi.Name("items"))
	fastapi.Get(app, "/teapot", func(context.Context, none) (map[string]string, error) {
		return nil, fastapi.NewHTTPException(418, "I'm a teapot")
	}, fastapi.Name("teapot"))
	fastapi.Post(app, "/echo", func(_ context.Context, in struct{ Req *fastapi.Request }) (string, error) {
		b, err := in.Req.BodyBytes()
		return string(b), err
	}, fastapi.Name("echo"))
	app.AddMiddleware(middleware.CORS(opts...))
	return app
}

// docs_src/cors/tutorial001.py, the test of test_tutorial/test_cors.
func TestCORSTutorial(t *testing.T) {
	app := fastapi.New()
	fastapi.Get(app, "/", func(context.Context, none) (map[string]string, error) {
		return map[string]string{"message": "Hello World"}, nil
	}, fastapi.Name("main"))
	app.AddMiddleware(middleware.CORS(
		middleware.CORSAllowOrigins("http://localhost.tiangolo.com", "https://localhost.tiangolo.com", "http://localhost", "http://localhost:8080"),
		middleware.CORSAllowCredentials(true),
		middleware.CORSAllowMethods("*"),
		middleware.CORSAllowHeaders("*"),
	))
	c := fastapitest.New(t, app)

	c.Options("/", fastapitest.Header("Origin", "https://localhost.tiangolo.com"),
		fastapitest.Header("Access-Control-Request-Method", "GET"),
		fastapitest.Header("Access-Control-Request-Headers", "X-Example")).
		AssertStatus(200).AssertText("OK").
		AssertHeader("Access-Control-Allow-Origin", "https://localhost.tiangolo.com").
		AssertHeader("Access-Control-Allow-Headers", "X-Example")

	c.Get("/", fastapitest.Header("Origin", "https://localhost.tiangolo.com")).
		AssertStatus(200).AssertJSON(`{"message":"Hello World"}`).
		AssertHeader("Access-Control-Allow-Origin", "https://localhost.tiangolo.com")

	r := c.Get("/").AssertStatus(200).AssertJSON(`{"message":"Hello World"}`)
	if v := r.Header.Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("a request without Origin got Access-Control-Allow-Origin %q", v)
	}
}

// Starlette's CORSMiddleware is outside the exception middleware, so the answers to errors
// carry the headers too: a browser could otherwise not read them.
func TestCORSOnErrorResponses(t *testing.T) {
	c := fastapitest.New(t, newCORSApp(middleware.CORSAllowOrigins("https://example.org"), middleware.CORSExposeHeaders("X-Id")))
	origin := fastapitest.Header("Origin", "https://example.org")
	for _, tc := range []struct {
		name   string
		path   string
		status int
	}{
		{"ok", "/", 200},
		{"404", "/nope", 404},
		{"422", "/items?id=abc", 422},
		{"handled exception", "/teapot", 418},
	} {
		r := c.Get(tc.path, origin).AssertStatus(tc.status)
		if got := r.Header.Get("Access-Control-Allow-Origin"); got != "https://example.org" {
			t.Errorf("%s: Access-Control-Allow-Origin = %q", tc.name, got)
		}
		if got := r.Header.Get("Access-Control-Expose-Headers"); got != "X-Id" {
			t.Errorf("%s: Access-Control-Expose-Headers = %q", tc.name, got)
		}
		if got := r.Header.Get("Vary"); got != "Origin" {
			t.Errorf("%s: Vary = %q", tc.name, got)
		}
	}
	// 405: the router answers with the Allow header, which stays.
	r := c.Post("/", origin).AssertStatus(405)
	if r.Header.Get("Allow") == "" || r.Header.Get("Access-Control-Allow-Origin") != "https://example.org" {
		t.Errorf("405 headers: %v", r.Header)
	}
	// A request from another origin gets no Access-Control-Allow-Origin, but Vary.
	r = c.Get("/", fastapitest.Header("Origin", "https://evil.example")).AssertStatus(200)
	if r.Header.Get("Access-Control-Allow-Origin") != "" || r.Header.Get("Vary") != "Origin" {
		t.Errorf("disallowed origin: %v", r.Header)
	}
}

// The preflight request never reaches the application: not even a route that does not exist
// (or does not take OPTIONS) matters.
func TestCORSPreflightAnsweredByMiddleware(t *testing.T) {
	c := fastapitest.New(t, newCORSApp(middleware.CORSAllowOrigins("*"), middleware.CORSAllowMethods("*")))
	for _, path := range []string{"/", "/nope", "/echo"} {
		c.Options(path, fastapitest.Header("Origin", "https://example.org"), fastapitest.Header("Access-Control-Request-Method", "PUT")).
			AssertStatus(200).AssertText("OK").AssertHeader("Access-Control-Allow-Origin", "*")
	}
	// Without Access-Control-Request-Method it is an ordinary OPTIONS request: the router's 405.
	c.Options("/", fastapitest.Header("Origin", "https://example.org")).AssertStatus(405)
}

// The body limit of the app is outside the user middleware (CLAUDE.md section 4.3, FastAPI's
// AppBodyLimitMiddleware), so the 413 it answers is not seen by CORS: it has no CORS headers,
// as in FastAPI (where the replacement happens in the outermost send, below CORS's own).
func TestCORSAndBodyLimit(t *testing.T) {
	app := fastapi.New(fastapi.MaxBodySize(64))
	fastapi.Post(app, "/echo", func(_ context.Context, in struct{ Req *fastapi.Request }) (string, error) {
		b, err := in.Req.BodyBytes()
		return string(b), err
	}, fastapi.Name("echo"))
	fastapi.Post(app, "/small", func(_ context.Context, in struct{ Req *fastapi.Request }) (string, error) {
		b, err := in.Req.BodyBytes()
		return string(b), err
	}, fastapi.Name("small"), fastapi.MaxBodySize(8))
	app.AddMiddleware(middleware.CORS(middleware.CORSAllowOrigins("https://example.org")))
	c := fastapitest.New(t, app)
	origin := fastapitest.Header("Origin", "https://example.org")

	r := c.Post("/echo", fastapitest.Body([]byte(strings.Repeat("x", 200)), "text/plain"), origin).AssertStatus(413)
	if got := r.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("the app's 413 has Access-Control-Allow-Origin %q; FastAPI's has none", got)
	}
	// Under the limit of the app, over the one of the route: the same layer answers (the limit
	// of a route lowers the one of the app), so the same applies.
	r = c.Post("/small", fastapitest.Body([]byte(strings.Repeat("x", 20)), "text/plain"), origin).AssertStatus(413)
	if got := r.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("the route's 413 has Access-Control-Allow-Origin %q", got)
	}
	c.Post("/echo", fastapitest.Body([]byte("hi"), "text/plain"), origin).AssertStatus(200).
		AssertHeader("Access-Control-Allow-Origin", "https://example.org")
}

// HTTPMiddleware (BaseHTTPMiddleware) next to CORS, on either side: the headers of both are
// on the response.
func TestCORSWithHTTPMiddleware(t *testing.T) {
	for _, corsOutside := range []bool{true, false} {
		app := fastapi.New()
		fastapi.Get(app, "/", func(context.Context, none) (map[string]string, error) { return map[string]string{"a": "b"}, nil }, fastapi.Name("root"))
		cors := middleware.CORS(middleware.CORSAllowOrigins("https://example.org"))
		stamp := fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
			resp, err := next(ctx, r)
			if err != nil {
				return nil, err
			}
			resp.Headers.Set("X-Stamp", "1")
			resp.Headers.Add("Vary", "Accept-Language")
			return resp, nil
		})
		if corsOutside {
			app.AddMiddleware(stamp)
			app.AddMiddleware(cors)
		} else {
			app.AddMiddleware(cors)
			app.AddMiddleware(stamp)
		}
		r := fastapitest.New(t, app).Get("/", fastapitest.Header("Origin", "https://example.org")).AssertStatus(200)
		if r.Header.Get("X-Stamp") != "1" || r.Header.Get("Access-Control-Allow-Origin") != "https://example.org" {
			t.Errorf("corsOutside=%v: %v", corsOutside, r.Header)
		}
		// What is outside adds to what is inside: CORS outside makes one value of the two,
		// CORS inside leaves its own value, and the function's is added after it.
		want := []string{"Origin", "Accept-Language"}
		if corsOutside {
			want = []string{"Accept-Language, Origin"}
		}
		if got := r.Header.Values("Vary"); !slices.Equal(got, want) {
			t.Errorf("corsOutside=%v: Vary = %q, want %q", corsOutside, got, want)
		}
	}
}

func TestGZipInApp(t *testing.T) {
	big := strings.Repeat("x", 4000)
	app := fastapi.New()
	fastapi.Get(app, "/large", func(context.Context, none) (*fastapi.PlainTextResponse, error) {
		return fastapi.NewPlainTextResponse(200, big), nil
	}, fastapi.Name("large"))
	fastapi.Get(app, "/json", func(context.Context, none) (map[string]string, error) {
		return map[string]string{"data": big}, nil
	}, fastapi.Name("json"))
	fastapi.Get(app, "/small", func(context.Context, none) (map[string]string, error) {
		return map[string]string{"a": "b"}, nil
	}, fastapi.Name("small"))
	fastapi.Get(app, "/stream", func(context.Context, none) (*fastapi.StreamingResponse, error) {
		return &fastapi.StreamingResponse{Content: func(yield func([]byte, error) bool) {
			for range 10 {
				if !yield([]byte(strings.Repeat("y", 400)), nil) {
					return
				}
			}
		}, MediaType: "text/plain"}, nil
	}, fastapi.Name("stream"))
	fastapi.Get(app, "/missing422", func(_ context.Context, in itemIn) (string, error) { return "", nil }, fastapi.Name("m422"))
	app.AddMiddleware(middleware.GZip(middleware.GZipMinimumSize(1000), middleware.GZipCompressLevel(5)))
	// A raw http client: the test client of fastapitest decodes gzip, which hides the headers.
	srv := rawServer(t, app)

	get := func(path, accept string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Header.Set("Accept-Encoding", accept)
		resp, err := srv.Client().Transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	for _, path := range []string{"/large", "/json", "/stream"} {
		resp, b := get(path, "gzip")
		if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Vary") != "Accept-Encoding" {
			t.Fatalf("%s: headers %v", path, resp.Header)
		}
		zr, err := gzip.NewReader(strings.NewReader(string(b)))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		plain, err := io.ReadAll(zr)
		if err != nil || len(plain) < 1000 {
			t.Fatalf("%s: %d bytes, %v", path, len(plain), err)
		}
		if path != "/stream" && resp.Header.Get("Content-Length") == "" {
			t.Errorf("%s: no Content-Length", path)
		}
		if path == "/stream" && resp.Header.Get("Content-Length") != "" {
			t.Errorf("%s: Content-Length %s on a stream", path, resp.Header.Get("Content-Length"))
		}
	}
	resp, b := get("/small", "gzip")
	if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Vary") != "" || string(b) != `{"a":"b"}` {
		t.Errorf("small: %v %q", resp.Header, b)
	}
	// An error answer is compressed like any other once it is big enough; 422 here is not.
	resp, _ = get("/missing422?id=x", "gzip")
	if resp.StatusCode != 422 {
		t.Errorf("status %d", resp.StatusCode)
	}
	resp, _ = get("/large", "identity")
	if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Vary") != "Accept-Encoding" {
		t.Errorf("identity: %v", resp.Header)
	}
}
