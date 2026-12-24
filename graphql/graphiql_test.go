package graphql

// Tests of the GraphiQL page (P10-07, docs/design/graphql.md 8.6.7).

import (
	"crypto/sha512"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const htmlAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

func TestGraphiQLPageGolden(t *testing.T) {
	e := tpMount(t)
	r := e.get(nil, "Accept", htmlAccept)
	wantBody(t, r, 200, "")
	wantHeader(t, r, "Content-Type", "text/html; charset=utf-8")
	golden(t, "graphiql.html", r.Text())
}

func TestGraphiQLPageGoldenWithoutWebSocket(t *testing.T) {
	e := tpMount(t, WebSocketTransport(false))
	r := e.get(nil, "Accept", htmlAccept)
	wantBody(t, r, 200, "")
	golden(t, "graphiql_nows.html", r.Text())
}

var (
	reScriptSrc = regexp.MustCompile(`<script\b[^>]*\bsrc="([^"]*)"[^>]*>`)
	reLinkHref  = regexp.MustCompile(`<link\b[^>]*\bhref="([^"]*)"[^>]*>`)
	reIntegrity = regexp.MustCompile(`\bintegrity="(sha384-[A-Za-z0-9+/]{64})"`)
	reVersioned = regexp.MustCompile(`^https://cdn\.jsdelivr\.net/npm/[a-z@/-]+@\d+\.\d+\.\d+/`)
)

// Every file the page loads from the CDN has an exact version, a Subresource Integrity
// hash and crossorigin="anonymous" (which SRI needs for a file of another origin).
func TestGraphiQLAssetsArePinnedWithSRI(t *testing.T) {
	e := tpMount(t)
	page := e.get(nil, "Accept", htmlAccept).Text()
	tags := append(reScriptSrc.FindAllString(page, -1), reLinkHref.FindAllString(page, -1)...)
	if len(tags) != 4 {
		t.Fatalf("want 4 external files (react, react-dom, graphiql, its css), got %d:\n%v", len(tags), tags)
	}
	for _, tag := range tags {
		url := reScriptSrc.FindStringSubmatch(tag)
		if url == nil {
			url = reLinkHref.FindStringSubmatch(tag)
		}
		if !reVersioned.MatchString(url[1]) {
			t.Errorf("%s: not an exactly versioned jsdelivr URL", url[1])
		}
		if !reIntegrity.MatchString(tag) {
			t.Errorf("%s: no sha384 integrity", tag)
		}
		if !strings.Contains(tag, `crossorigin="anonymous"`) {
			t.Errorf("%s: no crossorigin=\"anonymous\"", tag)
		}
	}
	// The table that the page is made from is what the page says.
	if len(graphiqlAssets) != 4 {
		t.Fatalf("graphiqlAssets has %d entries", len(graphiqlAssets))
	}
	for _, a := range graphiqlAssets {
		if !strings.Contains(page, `"`+a.url+`"`) || !strings.Contains(page, `"`+a.integrity+`"`) {
			t.Errorf("%s is not in the page with its hash", a.url)
		}
	}
}

// The integrity values were computed from the files on the CDN. This test downloads them
// again; it runs only when GRAPHQL_CDN_CHECK=1 (it needs the network).
func TestGraphiQLIntegrityMatchesTheCDN(t *testing.T) {
	if os.Getenv("GRAPHQL_CDN_CHECK") != "1" {
		t.Skip("set GRAPHQL_CDN_CHECK=1 to download the files and check their hashes")
	}
	client := &http.Client{Timeout: 60 * time.Second}
	for _, a := range graphiqlAssets {
		resp, err := client.Get(a.url)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %d", a.url, err, resp.StatusCode)
		}
		sum := sha512.Sum384(body)
		if got := "sha384-" + base64.StdEncoding.EncodeToString(sum[:]); got != a.integrity {
			t.Errorf("%s: integrity = %s, the file hashes to %s", a.url, a.integrity, got)
		}
	}
}

func TestGraphiQLWhenItIsServed(t *testing.T) {
	tests := []struct {
		name   string
		opts   []MountOption
		accept string
		query  []string
		status int
		html   bool
	}{
		{"default, browser", nil, htmlAccept, nil, 200, true},
		{"default, html only", nil, "text/html", nil, 200, true},
		{"default, json client", nil, "application/json", nil, 400, false},
		{"default, no accept", nil, "", nil, 400, false},
		{"query wins over html", nil, htmlAccept, []string{"query", "{ hello }"}, 200, false},
		{"explicit off", []MountOption{GraphiQL(false)}, htmlAccept, nil, 400, false},
		{"introspection off turns it off", []MountOption{Introspection(false)}, htmlAccept, nil, 400, false},
		{"explicit on survives introspection off", []MountOption{Introspection(false), GraphiQL(true)}, htmlAccept, nil, 200, true},
		{"explicit on, other order", []MountOption{GraphiQL(true), Introspection(false)}, htmlAccept, nil, 200, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := tpMount(t, tc.opts...)
			var hdr []string
			if tc.accept != "" {
				hdr = []string{"Accept", tc.accept}
			}
			r := e.get(tc.query, hdr...)
			if r.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d: %s", r.StatusCode, tc.status, r.Text())
			}
			isHTML := strings.HasPrefix(r.Header.Get("Content-Type"), "text/html")
			if isHTML != tc.html {
				t.Errorf("Content-Type = %q, html = %v", r.Header.Get("Content-Type"), tc.html)
			}
			if tc.html && !strings.Contains(r.Text(), "GraphiQL") {
				t.Errorf("not the GraphiQL page: %.200s", r.Text())
			}
		})
	}
}

func TestGraphiQLGETDisabledStill404WhenOff(t *testing.T) {
	e := tpMount(t, AllowGET(false), GraphiQL(false))
	wantBody(t, e.get(nil, "Accept", htmlAccept), 404, `{"detail":"Not Found"}`)
	// GraphiQL on, GET queries off: the page is served, queries are not.
	e = tpMount(t, AllowGET(false))
	wantBody(t, e.get(nil, "Accept", htmlAccept), 200, "")
	wantBody(t, e.get([]string{"query", "{ hello }"}), 404, `{"detail":"Not Found"}`)
}

// A custom host for the files replaces the GraphiQL script and style sheet; what is
// written into the page is escaped.
func TestGraphiQLAssetsCustom(t *testing.T) {
	e := tpMount(t, GraphiQLAssets("/static/graphiql.js", "/static/graphiql.css"))
	page := e.get(nil, "Accept", htmlAccept).Text()
	for _, want := range []string{`src="/static/graphiql.js"`, `href="/static/graphiql.css"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if strings.Contains(page, "graphiql.min.js") || strings.Contains(page, "graphiql.min.css") {
		t.Error("the CDN files of GraphiQL are still in the page")
	}
	// A file that we cannot know has no hash; the others keep theirs.
	for _, tag := range reScriptSrc.FindAllString(page, -1) {
		if strings.Contains(tag, "/static/") && strings.Contains(tag, "integrity") {
			t.Errorf("%s: an integrity for a file we have not seen", tag)
		}
	}
	if n := len(reIntegrity.FindAllString(page, -1)); n != 2 {
		t.Errorf("%d hashes; the two React files keep theirs", n)
	}

	// Only one of the two replaced.
	e = tpMount(t, GraphiQLAssets("", "/c.css"))
	page = e.get(nil, "Accept", htmlAccept).Text()
	if !strings.Contains(page, `href="/c.css"`) || !strings.Contains(page, "graphiql.min.js") {
		t.Errorf("partial replacement is wrong:\n%s", page)
	}
}

func TestGraphiQLEscapesWhatItWrites(t *testing.T) {
	evil := `/x"><script>alert(1)</script>&a=<b>`
	e := tpMount(t, GraphiQLAssets(evil, evil))
	page := e.get(nil, "Accept", htmlAccept).Text()
	if strings.Contains(page, "<script>alert(1)") || strings.Contains(page, `"><script>`) {
		t.Errorf("an asset URL got into the page unescaped:\n%s", page)
	}
	if !strings.Contains(page, "%3cscript%3ealert") {
		t.Errorf("the escaped URL is not in the page:\n%s", page)
	}
}

// The page is the same whatever the request says: nothing of the request (the Host
// header, the query string, X-Forwarded-*, the path) is written into it, so no request
// can inject script. The URLs the page talks to are built in the browser from
// window.location.
func TestGraphiQLPageIgnoresTheRequest(t *testing.T) {
	e := tpMount(t)
	base := e.get(nil, "Accept", htmlAccept).Text()
	for _, tc := range []struct {
		params []string
		hdr    []string
	}{
		{[]string{"variables", `{"a":"</script><script>alert(1)</script>"}`}, nil},
		{[]string{"operationName", `"><script>alert(1)</script>`}, nil},
		{nil, []string{"Host", `evil"><script>alert(1)</script>`}},
		{nil, []string{"X-Forwarded-Host", "evil.example", "X-Forwarded-Proto", "javascript", "X-Forwarded-Prefix", `"><img src=x onerror=alert(1)>`}},
		{nil, []string{"Referer", "http://evil.example/\"><script>"}},
	} {
		hdr := append([]string{"Accept", htmlAccept}, tc.hdr...)
		got := e.get(tc.params, hdr...)
		if got.StatusCode == 200 && got.Text() != base {
			t.Errorf("the page differs for %v %v", tc.params, tc.hdr)
		}
		if strings.Contains(got.Text(), "alert(1)") {
			t.Errorf("request data reached the page for %v %v", tc.params, tc.hdr)
		}
	}
	if strings.Contains(base, "evil") {
		t.Error("unexpected content")
	}
}

// The endpoint and the subscription URL come from the browser's location, so the page
// works under a root path or a reverse proxy prefix without being told.
func TestGraphiQLPageBuildsURLsInTheBrowser(t *testing.T) {
	e := tpMount(t)
	page := e.get(nil, "Accept", htmlAccept).Text()
	for _, want := range []string{"window.location", "GraphiQL.createFetcher", "subscriptionUrl", "wss://", "createRoot"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	e = tpMount(t, WebSocketTransport(false))
	if page := e.get(nil, "Accept", htmlAccept).Text(); strings.Contains(page, "subscriptionUrl") && !strings.Contains(page, "var subscriptions = false;") {
		t.Error("the page opens a WebSocket although the transport is off")
	}
}

// The page is not meant to be framed (GraphiQL itself is not embedded): a page that
// another origin frames could be used to click through (clickjacking) the mutations that
// the user's session may run.
func TestGraphiQLPageIsNotFramable(t *testing.T) {
	e := tpMount(t)
	r := e.get(nil, "Accept", htmlAccept)
	wantBody(t, r, 200, "")
	wantHeader(t, r, "X-Frame-Options", "DENY")
	wantHeader(t, r, "Content-Security-Policy", "frame-ancestors 'none'")
	// The JSON answers are not pages: they carry neither header.
	r = e.get([]string{"query", "{ hello }"})
	wantBody(t, r, 200, "")
	if r.Header.Get("X-Frame-Options") != "" || r.Header.Get("Content-Security-Policy") != "" {
		t.Errorf("a JSON answer got the framing headers: %v", r.Header)
	}
}

// A javascript: URL for the self-hosted files never reaches the page: html/template
// replaces it with #ZgotmplZ (which the browser does not run).
func TestGraphiQLAssetsRefuseJavascriptURLs(t *testing.T) {
	e := tpMount(t, GraphiQLAssets("javascript:alert(1)", " JaVaScRiPt:alert(2)"))
	page := e.get(nil, "Accept", htmlAccept).Text()
	if strings.Contains(strings.ToLower(page), "javascript:") {
		t.Errorf("a javascript: URL is in the page:\n%s", page)
	}
	if n := strings.Count(page, "#ZgotmplZ"); n != 2 {
		t.Errorf("%d replaced URLs, want 2:\n%s", n, page)
	}
}
