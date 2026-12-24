package telemetry_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
)

// The layer outside the server-error layer is a response writer wrapper: over a real
// server it must keep what the writers below it can do (Flush, sendfile through ReadFrom,
// the abort of a response that has started).

func TestOverARealServer(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	app.AddRoute("/stream", []string{"GET"}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush: %v", err)
		}
		_, _ = io.WriteString(w, "second")
	}))
	app.AddRoute("/copy", []string{"GET"}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, ok := w.(io.ReaderFrom); !ok {
			t.Error("the wrapper hides ReadFrom of the real writer")
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.Copy(w, strings.NewReader("copied"))
	}))
	srv := httptest.NewServer(app)
	defer srv.Close()

	for _, tc := range []struct {
		path, body string
		status     int
	}{{"/stream", "firstsecond", 200}, {"/copy", "copied", 202}} {
		h.spans.Reset()
		resp, err := http.Get(srv.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.status || string(b) != tc.body {
			t.Fatalf("%s = %d %q", tc.path, resp.StatusCode, b)
		}
		// The span ends when the handler returns, which can be after the client has the body.
		waitFor(t, func() bool { return len(h.finished()) == 1 })
		span := h.server(t)
		if got := attrMap(span.Attributes)["http.response.status_code"]; got != int64(tc.status) {
			t.Fatalf("%s: status attribute = %v", tc.path, got)
		}
		if span.Status.Code == codes.Error {
			t.Fatalf("%s: %v", tc.path, span.Status)
		}
	}
}

func TestAnErrorAfterTheResponseStartedAbortsAndFailsTheSpan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	app.AddRoute("/half-raw", []string{"GET"}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "partial")
		_ = http.NewResponseController(w).Flush()
		panic("died halfway")
	}))
	srv := httptest.NewServer(app)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/half-raw")
	if err == nil {
		_, err = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatal("the client saw a complete response")
	}
	waitFor(t, func() bool { return len(h.finished()) == 1 })
	span := h.server(t)
	a := attrMap(span.Attributes)
	if span.Status.Code != codes.Error || a["http.response.status_code"] != int64(200) || a["error.type"] == nil {
		t.Fatalf("span = %v %v", span.Status, a)
	}
	if n := len(h.logs.byEvent("http.server.request.exception")); n != 1 {
		t.Fatalf("%d exception logs", n)
	}
}
