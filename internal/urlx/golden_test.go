package urlx

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"unicode/utf8"
)

// The golden file is produced by testdata/gen_golden.py from the real Python
// code (Starlette's cookie_parser, urllib.parse). Regenerate it with the
// command at the top of that script.
type golden struct {
	Python  string `json:"python"`
	Cookies []struct {
		In  string      `json:"in"`
		Out [][2]string `json:"out"`
	} `json:"cookies"`
	QSL []struct {
		In          string      `json:"in"`
		QSL         [][2]string `json:"qsl"`
		Unquote     string      `json:"unquote"`
		UnquotePlus string      `json:"unquote_plus"`
	} `json:"qsl"`
	URLs []struct {
		In       string `json:"in"`
		Error    string `json:"error"`
		Scheme   string `json:"scheme"`
		Netloc   string `json:"netloc"`
		Path     string `json:"path"`
		Query    string `json:"query"`
		Fragment string `json:"fragment"`
		GetURL   string `json:"geturl"`
	} `json:"urls"`
}

func loadGolden(t testing.TB) *golden {
	t.Helper()
	b, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// cookieDict applies cookie_parser's dict semantics to the callback sequence:
// the first occurrence of a name fixes its position, the last one its value.
func cookieDict(s string) [][2]string {
	var out [][2]string
	CookieParse(s, func(name, value string) {
		for i := range out {
			if out[i][0] == name {
				out[i][1] = value
				return
			}
		}
		out = append(out, [2]string{name, value})
	})
	return out
}

func TestCookieParseGolden(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	bad := 0
	for _, c := range g.Cookies {
		got := cookieDict(c.In)
		if !slices.Equal(got, c.Out) && (len(got) != 0 || len(c.Out) != 0) {
			if bad++; bad <= 10 {
				t.Errorf("cookie_parser(%q):\n got  %q\n want %q", c.In, got, c.Out)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d cookie cases differ from Python %s", bad, len(g.Cookies), g.Python)
	}
}

func TestQueryStringGolden(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	bad := 0
	for _, c := range g.QSL {
		var got [][2]string
		ParseQSL(c.In, true, func(k, v string) { got = append(got, [2]string{k, v}) })
		if !slices.Equal(got, c.QSL) && (len(got) != 0 || len(c.QSL) != 0) {
			if bad++; bad <= 10 {
				t.Errorf("parse_qsl(%q):\n got  %q\n want %q", c.In, got, c.QSL)
			}
		}
		if got := Unquote(c.In, false); got != c.Unquote {
			if bad++; bad <= 10 {
				t.Errorf("unquote(%q) = %q, want %q", c.In, got, c.Unquote)
			}
		}
		if got := Unquote(c.In, true); got != c.UnquotePlus {
			if bad++; bad <= 10 {
				t.Errorf("unquote_plus(%q) = %q, want %q", c.In, got, c.UnquotePlus)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d differences from Python %s over %d cases", bad, g.Python, len(g.QSL))
	}
}

func TestSplitGolden(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	bad, skipped := 0, 0
	for _, c := range g.URLs {
		if c.Error != "" {
			skipped++ // urlsplit raises ValueError; Starlette's URL(...) would fail there
			continue
		}
		p := Split(c.In)
		want := Parts{c.Scheme, c.Netloc, c.Path, c.Query, c.Fragment}
		if p != want {
			if bad++; bad <= 10 {
				t.Errorf("urlsplit(%q):\n got  %+v\n want %+v", c.In, p, want)
			}
			continue
		}
		if got := Unsplit(p); got != c.GetURL {
			if bad++; bad <= 10 {
				t.Errorf("urlunsplit(urlsplit(%q)) = %q, want %q", c.In, got, c.GetURL)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d differences from Python %s over %d cases (%d skipped)", bad, g.Python, len(g.URLs), skipped)
	}
}

// FuzzGolden mutates the golden inputs. The golden answer is checked when the input is
// one of the recorded cases; for any input the parsers must give valid UTF-8 (they work
// on Python str) and Split/Unsplit must be stable after one pass.
func FuzzGolden(f *testing.F) {
	g := loadGolden(f)
	cookie := map[string][][2]string{}
	qsl := map[string][][2]string{}
	for _, c := range g.Cookies {
		cookie[c.In] = c.Out
		f.Add(c.In)
	}
	for _, c := range g.QSL {
		qsl[c.In] = c.QSL
		f.Add(c.In)
	}
	for _, c := range g.URLs {
		f.Add(c.In)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		got := cookieDict(s)
		if want, ok := cookie[s]; ok && !slices.Equal(got, want) && len(got)+len(want) > 0 {
			t.Fatalf("cookie_parser(%q) = %q, Python %q", s, got, want)
		}
		for _, kv := range got {
			if !utf8.ValidString(kv[0]) || !utf8.ValidString(kv[1]) {
				t.Fatalf("cookie_parser(%q) produced invalid UTF-8: %q", s, kv)
			}
		}
		var pairs [][2]string
		ParseQSL(s, true, func(k, v string) { pairs = append(pairs, [2]string{k, v}) })
		if want, ok := qsl[s]; ok && !slices.Equal(pairs, want) && len(pairs)+len(want) > 0 {
			t.Fatalf("parse_qsl(%q) = %q, Python %q", s, pairs, want)
		}
		for _, kv := range pairs {
			if !utf8.ValidString(kv[0]) || !utf8.ValidString(kv[1]) {
				t.Fatalf("parse_qsl(%q) produced invalid UTF-8: %q", s, kv)
			}
		}
		u1 := Unsplit(Split(s))
		if u2 := Unsplit(Split(u1)); u1 != u2 {
			t.Fatalf("Split/Unsplit unstable for %q: %q -> %q", s, u1, u2)
		}
	})
}
