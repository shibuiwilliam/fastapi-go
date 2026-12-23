package core

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FuzzFrontendAccept: the Accept parsers (parseAcceptItem, pyFloat, isNavigationRequest)
// never panic or loop, whatever the header (long runs of ";" and quotes included), and keep
// their invariants: a media type has exactly one "/", a navigation request is one that names
// one of the two media types.
func FuzzFrontendAccept(f *testing.F) {
	for _, s := range []string{
		"", "text/html", "text/html;q=0", "TEXT/HTML ; Q = 0.5", "*/*", "text/*;q=0.1, text/html;q=0",
		"text/html;q=\"0\"", "text/html;q=1_0", "text/html;q=0x1p-2", "text/html;q=nan", "text/html;q=-inf",
		"a/b/c", "bogus", ",,,", ";;;;", "text/html;q", "text/html;q=1e999", "text/html;q=" + strings.Repeat("9", 400),
		strings.Repeat(";", 10000), strings.Repeat("\"", 10000), "text/html" + strings.Repeat(";q=\"", 5000),
		strings.Repeat("text/html,", 3000), "application/xhtml+xml;q=0.000", "text/html;q=\xff",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, accept string) {
		nav := false
		for raw := range strings.SplitSeq(accept, ",") {
			media, q := parseAcceptItem(raw)
			if strings.Count(media, "/") != 1 {
				t.Fatalf("parseAcceptItem(%q) media %q has not exactly one /", raw, media)
			}
			if (media == "text/html" || media == "application/xhtml+xml") && q != 0 {
				nav = true
			}
		}
		if got := isNavigationRequest(accept); got != nav {
			t.Fatalf("isNavigationRequest(%q) = %v, want %v", accept, got, nav)
		}
		if v, ok := pyFloat(accept); ok && strings.ContainsAny(accept, "xXpP") {
			t.Fatalf("pyFloat(%q) = %v accepted a hexadecimal form", accept, v)
		}
	})
}

// FuzzFrontendNeverServesOutsideRoot: whatever the request path and Range, a frontend over a
// directory does not answer with anything of a file outside it (a sibling file, a symbolic
// link out of it, a link to the parent): frontendRest, fspath.Clean and os.Root together keep
// to the directory. Modelled on staticfiles.FuzzNeverServesOutsideRoot.
func FuzzFrontendNeverServesOutsideRoot(f *testing.F) {
	parent := f.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(parent, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			f.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			f.Fatal(err)
		}
	}
	write("outside.txt", "OUTSIDE-SECRET")
	write("pub2/x.txt", "OUTSIDE-SECRET-DIR")
	write("dist/index.html", "inside index")
	write("dist/a.txt", "inside a")
	write("dist/sub/b.txt", "inside b")
	dist := filepath.Join(parent, "dist")
	for name, target := range map[string]string{
		"link_out.txt": filepath.Join(parent, "outside.txt"),
		"rel_out.txt":  "../outside.txt",
		"up":           "..",
		"dir_out":      filepath.Join(parent, "pub2"),
	} {
		if err := os.Symlink(target, filepath.Join(dist, name)); err != nil {
			f.Skip("symlinks: ", err)
		}
	}
	a := New()
	a.Frontend("/", FrontendDir(dist), WithFrontendFallback(FallbackNone))
	b := New()
	b.Frontend("/app", FrontendDir(dist), WithFrontendFallback(FallbackIndexHTML))
	if err := a.Build(); err != nil {
		f.Fatal(err)
	}
	if err := b.Build(); err != nil {
		f.Fatal(err)
	}
	paths := []string{
		"/a.txt", "/sub/", "/sub", "/..%2foutside.txt", "/../outside.txt", "/%2e%2e/outside.txt",
		"/sub/../../outside.txt", "/link_out.txt", "/rel_out.txt", "/dir_out/x.txt", "/up/outside.txt",
		"/up/up/outside.txt", "//outside.txt", "/\\..\\outside.txt", "/..%5coutside.txt", "/%00",
		"/./../outside.txt", "/..;/outside.txt", "/....//outside.txt", "/%c0%ae%c0%ae/", "/.%2e/", "/a.txt/..",
		"/sub//", "/sub/.", "/app", "/app/", "/app/../outside.txt", "/app/up/outside.txt", "/app/link_out.txt",
		"/app//outside.txt", "/appx/outside.txt", "/dir_out", "/up", "//evil.example/sub",
	}
	for _, p := range paths {
		f.Add(p, "")
		f.Add(p, "bytes=0-")
	}
	f.Fuzz(func(t *testing.T, target, rng string) {
		u, err := url.ParseRequestURI(target)
		if err != nil || !strings.HasPrefix(target, "/") {
			t.Skip()
		}
		for _, app := range []*App{a, b} {
			for _, m := range []string{"GET", "HEAD", "POST"} {
				req := httptest.NewRequest(m, "/", nil)
				req.URL = u
				req.Header.Set("Accept", "text/html")
				if rng != "" {
					req.Header.Set("Range", rng)
				}
				rec, _ := plDoRequest(app, req)
				if strings.Contains(rec.Body.String(), "OUTSIDE") {
					t.Fatalf("%s %q served a file outside the directory: %q", m, target, rec.Body.String())
				}
				if loc := rec.Header().Get("Location"); loc != "" {
					lu, err := url.Parse(loc)
					if err != nil || lu.Host != "example.com" || lu.Path != u.Path+"/" {
						t.Fatalf("%s %q redirects to %q", m, target, loc)
					}
				}
			}
		}
	})
}
