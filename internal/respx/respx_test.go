package respx

import (
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// TestQuoteGolden compares Quote with CPython urllib.parse.quote.
func TestQuoteGolden(t *testing.T) {
	t.Parallel()
	for _, tc := range pyQuoteGolden {
		if got := Quote(tc.in, tc.safe); got != tc.want {
			t.Errorf("Quote(%q, %q) = %q, want %q", tc.in, tc.safe, got, tc.want)
		}
		if tc.safe == LocationSafe {
			if got := QuoteLocation(tc.in); got != tc.want {
				t.Errorf("QuoteLocation(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	}
}

// TestQuoteStarlette holds the expectation of Starlette's
// test_quoting_redirect_response.
func TestQuoteStarlette(t *testing.T) {
	t.Parallel()
	if got := QuoteLocation("/I ♥ Starlette/"); got != "/I%20%E2%99%A5%20Starlette/" {
		t.Errorf("got %q", got)
	}
}

func TestQuoteInvalidUTF8(t *testing.T) {
	t.Parallel()
	// Python cannot hold invalid UTF-8 in a str; bytes are percent-encoded as is.
	if got := Quote("a\xffb", ""); got != "a%FFb" {
		t.Errorf("got %q", got)
	}
}

func TestCookieGolden(t *testing.T) {
	t.Parallel()
	for _, tc := range pyCookieGolden {
		c := Cookie{
			Key: tc.key, Value: tc.value,
			Expires: deref(tc.expires), Path: deref(tc.path), Domain: deref(tc.domain),
			Secure: tc.secure, HTTPOnly: tc.httpOnly, SameSite: deref(tc.sameSite),
			Partitioned: tc.partitioned,
		}
		if tc.maxAge != nil {
			c.MaxAge, c.HasMaxAge = *tc.maxAge, true
		}
		got, err := c.AppendHeader(nil)
		if err != nil {
			t.Errorf("%+v: %v", tc, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("%q=%q\n got %s\nwant %s", tc.key, tc.value, got, tc.want)
		}
	}
}

func TestCookieKeys(t *testing.T) {
	t.Parallel()
	for _, k := range pyBadKeyGolden {
		c := Cookie{Key: k, Value: "v"}
		if _, err := c.AppendHeader(nil); err == nil {
			t.Errorf("key %q: want error", k)
		}
	}
	for _, k := range pyGoodKeyGolden {
		c := Cookie{Key: k, Value: "v"}
		if _, err := c.AppendHeader(nil); err != nil {
			t.Errorf("key %q: %v", k, err)
		}
	}
}

func TestValidKey(t *testing.T) {
	t.Parallel()
	for _, k := range pyBadKeyGolden {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true", k)
		}
	}
	for _, k := range pyGoodKeyGolden {
		if !ValidKey(k) {
			t.Errorf("ValidKey(%q) = false", k)
		}
	}
}

// TestCookieErrorKeepsDst checks that dst is returned unchanged on error.
func TestCookieErrorKeepsDst(t *testing.T) {
	t.Parallel()
	dst := []byte("x")
	got, err := (&Cookie{Key: "a b"}).AppendHeader(dst)
	if err == nil || string(got) != "x" {
		t.Errorf("got %q, %v", got, err)
	}
}

// TestCookieNonLatin1 documents the one deviation: Starlette fails with
// UnicodeEncodeError on characters above U+00FF (latin-1 header encoding), we
// pass them through as UTF-8.
func TestCookieNonLatin1(t *testing.T) {
	t.Parallel()
	got, err := (&Cookie{Key: "k", Value: "日本"}).AppendHeader(nil)
	if err != nil || string(got) != `k="日本"` {
		t.Errorf("got %q, %v", got, err)
	}
}

func FuzzQuote(f *testing.F) {
	for _, tc := range pyQuoteGolden {
		f.Add(tc.in, tc.safe)
	}
	f.Fuzz(func(t *testing.T, s, safe string) {
		got := Quote(s, safe)
		for i := 0; i < len(got); i++ {
			c := got[i]
			if c >= 0x80 || (c < 0x21 || c == 0x7f) && strings.IndexByte(safe, c) < 0 {
				t.Fatalf("Quote(%q, %q) = %q: unescaped byte %#x", s, safe, got, c)
			}
		}
		// Quote never shortens the input and leaves safe-only input unchanged.
		if len(got) < len(s) {
			t.Fatalf("Quote shortened %q to %q", s, got)
		}
	})
}

func FuzzCookie(f *testing.F) {
	for _, tc := range pyCookieGolden {
		f.Add(tc.key, tc.value)
	}
	f.Add("k", "a\"b\\c;d\xff\x00")
	f.Fuzz(func(t *testing.T, key, value string) {
		c := Cookie{Key: key, Value: value, Path: "/", SameSite: "lax"}
		got, err := c.AppendHeader(nil)
		if err != nil {
			return
		}
		s := string(got)
		if !strings.HasPrefix(s, key+"=") {
			t.Fatalf("missing key prefix: %q", s)
		}
		if strings.ContainsAny(s, "\r\n") {
			t.Fatalf("header splitting: %q", s)
		}
		if !strings.HasSuffix(s, "; Path=/; SameSite=lax") {
			t.Fatalf("attribute tail broken: %q", s)
		}
		// The value part must be a legal token or a closed quoted string
		// without an unescaped quote in the middle.
		v := strings.TrimSuffix(strings.TrimPrefix(s, key+"="), "; Path=/; SameSite=lax")
		if len(v) > 0 && v[0] == '"' {
			if len(v) < 2 || v[len(v)-1] != '"' {
				t.Fatalf("unterminated quote: %q", v)
			}
			inner := v[1 : len(v)-1]
			for i := 0; i < len(inner); i++ {
				switch inner[i] {
				case '\\':
					i++
				case '"', ';', ',':
					t.Fatalf("unescaped %q in %q", inner[i], v)
				}
			}
		} else if strings.ContainsAny(v, " \";,\\") || v == "" {
			t.Fatalf("unquoted illegal value %q", v)
		}
	})
}

func BenchmarkQuoteLocation(b *testing.B) {
	for b.Loop() {
		_ = QuoteLocation("/I ♥ Starlette/items?q=a b&x=1")
	}
}

func BenchmarkCookieAppend(b *testing.B) {
	c := Cookie{Key: "session", Value: "abc def", MaxAge: 3600, HasMaxAge: true, Path: "/", HTTPOnly: true, SameSite: "lax"}
	var buf []byte
	b.ReportAllocs()
	for b.Loop() {
		buf, _ = c.AppendHeader(buf[:0])
	}
}
