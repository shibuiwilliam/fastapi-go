package core

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// P5-11: SafeLimits is an opt-in App option that sets MaxBodySize (100 MiB),
// MaxFormFiles (100), MaxFormFields (1000) and MaxFormPartSize (1 MiB) for what the App
// does not set itself. Without it nothing changes (FastAPI's limits: none for the body,
// Starlette's 1000 / 1000 / 1 MiB for forms). An over-limit request is answered exactly as
// with the same limits set one by one.

type slForm struct {
	Files []*upl   `file:"files"`
	Tags  []string `form:"tags"`
}

func slApp(opts ...AppOption) *App {
	a := New(opts...)
	Post(a, "/upload", func(_ context.Context, in slForm) (map[string]int, error) {
		return map[string]int{"files": len(in.Files), "tags": len(in.Tags)}, nil
	}, Name("upload"))
	Post(a, "/raw", func(_ context.Context, in struct {
		Item map[string]any `body:""`
	}) (map[string]any, error) {
		return in.Item, nil
	}, Name("raw"))
	return a
}

func slMultipart(files, tags int, fileSize int) (body []byte, contentType string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for i := range files {
		w, _ := mw.CreateFormFile("files", fmt.Sprintf("f%d.txt", i))
		_, _ = w.Write(bytes.Repeat([]byte("x"), fileSize))
	}
	for i := range tags {
		_ = mw.WriteField("tags", fmt.Sprintf("t%d", i))
	}
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

func slPost(a *App, path string, body []byte, contentType string, contentLength int64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if contentLength >= 0 {
		req.ContentLength = contentLength
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

func TestSafeLimitsValues(t *testing.T) {
	t.Parallel()
	a := New(SafeLimits())
	c := a.cfg.common
	if c.maxBodySize == nil || *c.maxBodySize != 100<<20 {
		t.Errorf("MaxBodySize = %v, want 100 MiB", c.maxBodySize)
	}
	if c.maxFormFiles == nil || *c.maxFormFiles != 100 {
		t.Errorf("MaxFormFiles = %v, want 100", c.maxFormFiles)
	}
	if c.maxFormFields == nil || *c.maxFormFields != 1000 {
		t.Errorf("MaxFormFields = %v, want 1000", c.maxFormFields)
	}
	if c.maxFormPartSize == nil || *c.maxFormPartSize != 1<<20 {
		t.Errorf("MaxFormPartSize = %v, want 1 MiB", c.maxFormPartSize)
	}
}

// Without SafeLimits nothing is set: the defaults stay FastAPI's.
func TestSafeLimitsAreOptIn(t *testing.T) {
	t.Parallel()
	c := New().cfg.common
	if c.maxBodySize != nil || c.maxFormFiles != nil || c.maxFormFields != nil || c.maxFormPartSize != nil {
		t.Fatalf("New() sets a limit: %+v", c)
	}
	a := slApp()
	body, ct := slMultipart(150, 1, 1)
	rec := slPost(a, "/upload", body, ct, -1)
	if rec.Code != 200 || rec.Body.String() != `{"files":150,"tags":1}` {
		t.Fatalf("150 files without SafeLimits = %d %s", rec.Code, rec.Body)
	}
}

// The limits an App sets itself win, whatever the order of the options.
func TestSafeLimitsDoNotOverrideExplicitLimits(t *testing.T) {
	t.Parallel()
	for name, opts := range map[string][]AppOption{
		"before": {SafeLimits(), MaxBodySize(10), MaxFormFiles(5), MaxFormFields(7), MaxFormPartSize(9)},
		"after":  {MaxBodySize(10), MaxFormFiles(5), MaxFormFields(7), MaxFormPartSize(9), SafeLimits()},
	} {
		c := New(opts...).cfg.common
		if *c.maxBodySize != 10 || *c.maxFormFiles != 5 || *c.maxFormFields != 7 || *c.maxFormPartSize != 9 {
			t.Errorf("%s: %d %d %d %d", name, *c.maxBodySize, *c.maxFormFiles, *c.maxFormFields, *c.maxFormPartSize)
		}
	}
	// An explicit 0 (no file, only an empty body) is a setting too.
	c := New(SafeLimits(), MaxFormFiles(0), MaxBodySize(0)).cfg.common
	if *c.maxFormFiles != 0 || *c.maxBodySize != 0 {
		t.Errorf("explicit zeros were replaced: files %d body %d", *c.maxFormFiles, *c.maxBodySize)
	}
}

// The answers are those of the limits set one by one.
func TestSafeLimitsAnswerLikeTheSingleLimits(t *testing.T) {
	t.Parallel()
	explicit := []AppOption{MaxBodySize(100 << 20), MaxFormFiles(100), MaxFormFields(1000), MaxFormPartSize(1 << 20)}
	tooManyFiles, ctFiles := slMultipart(101, 0, 1)
	tooManyFields, ctFields := slMultipart(0, 1001, 0)
	var partBuf bytes.Buffer
	mw := multipart.NewWriter(&partBuf)
	_ = mw.WriteField("tags", strings.Repeat("a", 1<<20+1))
	_ = mw.Close()
	ctPart := mw.FormDataContentType()
	for _, tc := range []struct {
		name   string
		path   string
		body   []byte
		ct     string
		cl     int64
		status int
		detail string
	}{
		{"101 files", "/upload", tooManyFiles, ctFiles, -1, 400, `{"detail":"Too many files. Maximum number of files is 100."}`},
		{"1001 fields", "/upload", tooManyFields, ctFields, -1, 400, `{"detail":"Too many fields. Maximum number of fields is 1000."}`},
		{"a text part over 1 MiB", "/upload", partBuf.Bytes(), ctPart, -1, 400, `{"detail":"Part exceeded maximum size of 1024KB."}`},
		{"a Content-Length over 100 MiB", "/raw", []byte(`{"a":1}`), "application/json", 100<<20 + 1, 413, "Content Too Large"},
	} {
		safe, want := slApp(SafeLimits()), slApp(explicit...)
		got, ref := slPost(safe, tc.path, tc.body, tc.ct, tc.cl), slPost(want, tc.path, tc.body, tc.ct, tc.cl)
		if got.Code != tc.status || strings.TrimSpace(got.Body.String()) != tc.detail {
			t.Errorf("%s: SafeLimits answers %d %q, want %d %q", tc.name, got.Code, got.Body, tc.status, tc.detail)
		}
		if got.Code != ref.Code || got.Body.String() != ref.Body.String() || got.Header().Get("Content-Type") != ref.Header().Get("Content-Type") {
			t.Errorf("%s: SafeLimits %d %q, explicit limits %d %q", tc.name, got.Code, got.Body, ref.Code, ref.Body)
		}
	}
	// Exactly at the limits is accepted.
	body, ct := slMultipart(100, 1000, 1)
	if rec := slPost(slApp(SafeLimits()), "/upload", body, ct, -1); rec.Code != 200 || rec.Body.String() != `{"files":100,"tags":1000}` {
		t.Errorf("100 files and 1000 fields = %d %s", rec.Code, rec.Body)
	}
}

// A body that grows over 100 MiB without a Content-Length (chunked) is stopped as it is
// read, with the JSON 413 of the exception layer.
func TestSafeLimitsStopAChunkedBody(t *testing.T) {
	t.Parallel()
	a := slApp(SafeLimits())
	r := &repeatReader{b: 'x', n: 100<<20 + 10}
	rec := postChunked(a, "/raw", r, "Content-Type", "application/json")
	if rec.Code != 413 || strings.TrimSpace(rec.Body.String()) != `{"detail":"Content Too Large"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if r.read > 100<<20+64<<10 {
		t.Errorf("read %d bytes of a body over the limit", r.read)
	}
}

type repeatReader struct {
	b    byte
	n    int
	read int
}

func (r *repeatReader) Read(p []byte) (int, error) {
	if r.read >= r.n {
		return 0, io.EOF
	}
	n := min(len(p), r.n-r.read)
	for i := range n {
		p[i] = r.b
	}
	r.read += n
	return n, nil
}

// A route can raise the limit of the App: its own MaxBodySize wins and the request is
// served (200), not only "not 413".
func TestSafeLimitsRouteCanRaiseTheLimit(t *testing.T) {
	t.Parallel()
	a := New(SafeLimits())
	Post(a, "/big", func(_ context.Context, in struct {
		Item map[string]any `body:""`
	}) (map[string]any, error) {
		return in.Item, nil
	}, Name("big"), MaxBodySize(1<<30))
	Post(a, "/default", func(_ context.Context, in struct {
		Item map[string]any `body:""`
	}) (map[string]any, error) {
		return in.Item, nil
	}, Name("default"))
	for _, tc := range []struct {
		path   string
		status int
	}{{"/big", 200}, {"/default", 413}} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"a":1}`))
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = 200 << 20 // declared, not sent
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: %d %q, want %d", tc.path, rec.Code, rec.Body, tc.status)
		}
		if tc.status == 200 && rec.Body.String() != `{"a":1}` {
			t.Errorf("%s: body %q", tc.path, rec.Body)
		}
	}
}

// A router's and an include's MaxBodySize win over SafeLimits' (the innermost wins), in
// both directions.
func TestSafeLimitsRouterAndIncludeWin(t *testing.T) {
	t.Parallel()
	a := New(SafeLimits())
	handler := func(_ context.Context, in struct {
		Item map[string]any `body:""`
	}) (map[string]any, error) {
		return in.Item, nil
	}
	small := NewRouter(MaxBodySize(10))
	Post(small, "/small", handler, Name("small"))
	a.IncludeRouter(small)
	plain := NewRouter()
	Post(plain, "/included-small", handler, Name("included_small"))
	a.IncludeRouter(plain, MaxBodySize(10))
	raised := NewRouter(MaxBodySize(1 << 30))
	Post(raised, "/raised", handler, Name("raised"))
	a.IncludeRouter(raised)

	body := `{"a":"0123456789"}` // 18 bytes
	for _, tc := range []struct {
		path   string
		status int
	}{{"/small", 413}, {"/included-small", 413}, {"/raised", 200}} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: %d %q, want %d", tc.path, rec.Code, rec.Body, tc.status)
		}
	}
	// The raised router also lifts the declared Content-Length check of the App.
	req := httptest.NewRequest(http.MethodPost, "/raised", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = 200 << 20
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("/raised with a large Content-Length: %d %q", rec.Code, rec.Body)
	}
}

// A mounted App inherits the body limit of its parent (FastAPI: "other routes, including
// mounts, inherit"), and its own MaxBodySize replaces it.
func TestSafeLimitsMountedAppInherits(t *testing.T) {
	t.Parallel()
	sub := func(opts ...AppOption) *App {
		s := New(opts...)
		Post(s, "/raw", func(_ context.Context, in struct {
			Item map[string]any `body:""`
		}) (map[string]any, error) {
			return in.Item, nil
		}, Name("raw"))
		return s
	}
	a := New(SafeLimits())
	a.Mount("/inherits", sub())
	a.Mount("/own", sub(MaxBodySize(1<<30)))
	for _, tc := range []struct {
		path   string
		status int
	}{{"/inherits/raw", 413}, {"/own/raw", 200}} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"a":1}`))
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = 200 << 20
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: %d %q, want %d", tc.path, rec.Code, rec.Body, tc.status)
		}
	}
}

// MaxBodySize(math.MaxInt64) after SafeLimits is how an App goes back to "no practical
// limit"; 0 allows only an empty body, a negative value is a Build error.
func TestSafeLimitsThenUnlimited(t *testing.T) {
	t.Parallel()
	a := slApp(SafeLimits(), MaxBodySize(math.MaxInt64))
	req := httptest.NewRequest(http.MethodPost, "/raw", strings.NewReader(`{"a":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = 200 << 20
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("MaxInt64: %d %q", rec.Code, rec.Body)
	}
	z := slApp(SafeLimits(), MaxBodySize(0))
	if rec := slPost(z, "/raw", []byte(`{"a":1}`), "application/json", -1); rec.Code != 413 {
		t.Errorf("MaxBodySize(0): %d %q, want 413", rec.Code, rec.Body)
	}
	if err := slApp(SafeLimits(), MaxBodySize(-1)).Build(); err == nil {
		t.Error("a negative MaxBodySize is not a Build error")
	}
}
