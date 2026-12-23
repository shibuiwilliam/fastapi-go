package main

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestTutorial001 is test_tutorial/test_advanced_middleware/test_tutorial001.py.
func TestTutorial001(t *testing.T) {
	fastapitest.New(t, tutorial001(), fastapitest.BaseURL("https://testserver")).Get("/").
		AssertStatus(http.StatusOK)

	fastapitest.New(t, tutorial001()).Get("/", fastapitest.FollowRedirects(false)).
		AssertStatus(http.StatusTemporaryRedirect).
		AssertHeader("Location", "https://testserver/")
}

// TestTutorial002 is test_tutorial002.py.
func TestTutorial002(t *testing.T) {
	for base, status := range map[string]int{
		"http://example.com":           http.StatusOK,
		"http://subdomain.example.com": http.StatusOK,
		"http://invalidhost":           http.StatusBadRequest,
	} {
		fastapitest.New(t, tutorial002(), fastapitest.BaseURL(base)).Get("/").AssertStatus(status)
	}
}

// TestTutorial003 is test_tutorial003.py: the test adds a route that returns 4000 bytes.
func TestTutorial003(t *testing.T) {
	app := tutorial003()
	fastapi.Get(app, "/large", func(context.Context, struct{}) (*fastapi.PlainTextResponse, error) {
		return fastapi.NewPlainTextResponse(http.StatusOK, strings.Repeat("x", 4000)), nil
	}, fastapi.Name("large"))
	c := fastapitest.New(t, app)

	r := c.Get("/large", fastapitest.Header("Accept-Encoding", "gzip")).AssertStatus(http.StatusOK)
	if r.Text() != strings.Repeat("x", 4000) {
		t.Fatalf("the decoded body is %d bytes", len(r.Body))
	}
	if got := r.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q", got)
	}
	if n, _ := strconv.Atoi(r.Header.Get("Content-Length")); n == 0 || n >= 4000 {
		t.Fatalf("Content-Length = %q, want the compressed size (under 4000)", r.Header.Get("Content-Length"))
	}
	if !slices.Equal(r.Header.Values("Vary"), []string{"Accept-Encoding"}) {
		t.Fatalf("Vary = %q", r.Header.Values("Vary"))
	}

	// "somebigcontent" is 16 bytes with the quotes: under minimum_size=1000, it is not compressed.
	c.Get("/").AssertStatus(http.StatusOK).AssertJSON(`"somebigcontent"`)
}

// TestGolden replays compat/cases/advanced-middleware/* against the real FastAPI's
// answers. A gzip body is compared decompressed (the compressors differ).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "advanced-middleware", tutorials, nil)
}
