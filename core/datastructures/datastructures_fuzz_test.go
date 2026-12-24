package datastructures

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// FuzzQueryParamsRoundTrip: parsing never yields invalid UTF-8 (Python decodes
// with errors="replace"), String() re-encodes to a query that parses back to
// the same pairs, and the accessors agree with the pair list.
func FuzzQueryParamsRoundTrip(f *testing.F) {
	for _, s := range []string{"", "a=1&b=2&a=3", "a&b=&=c", "a=%zz&b=%e3%81%82", "a=b%3Dc&d=e+f", "%ff=%fe", ";a=1;b=2", "a=1&&&b=2", "==&&=", "a%00b=1", "k=%F0%9F%98%80"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		// The request path hands over the raw query decoded as latin-1 (conninfo),
		// which is what makes every byte string a valid Python str.
		query := urlx.Latin1(raw)
		q := ParseQueryParams(query)
		items := q.MultiItems()
		for _, it := range items {
			if !utf8.ValidString(it.Key) || !utf8.ValidString(it.Value) {
				t.Fatalf("invalid UTF-8 in %q from %q", it, query)
			}
		}
		again := ParseQueryParams(q.String())
		if !slices.Equal(again.MultiItems(), items) {
			t.Fatalf("round trip of %q via %q: %q vs %q", query, q.String(), again.MultiItems(), items)
		}
		if !q.Equal(again) {
			t.Fatalf("Equal false after round trip of %q", query)
		}
		seen := map[string]bool{}
		for _, it := range items {
			list := q.GetList(it.Key)
			last, ok := q.Get(it.Key)
			if !ok || len(list) == 0 || list[len(list)-1] != last || !q.Has(it.Key) {
				t.Fatalf("Get/GetList disagree for %q in %q", it.Key, query)
			}
			seen[it.Key] = true
		}
		if keys := q.Keys(); len(keys) != len(seen) || q.Len() != len(seen) {
			t.Fatalf("Keys %q, Len %d, distinct %d", keys, q.Len(), len(seen))
		}
		if _, ok := q.Get("\x00absent"); ok && !seen["\x00absent"] {
			t.Fatal("Get found a key that is not there")
		}
		// url.Values keeps every value of every key.
		total := 0
		for _, vs := range q.URLValues() {
			total += len(vs)
		}
		if total != len(items) {
			t.Fatalf("URLValues has %d values, want %d", total, len(items))
		}
	})
}

// FuzzHeaders: names are lower-cased, lookup ignores case, Get is the first
// value and GetList keeps the order of the lines.
func FuzzHeaders(f *testing.F) {
	f.Add("Content-Type", "text/html", "X-A", "1", "x-a", "2", "X-A")
	f.Add("", "", "É", "ü", "é", "x", "É")
	f.Add("Host", "a", "HOST", "b", "host", "c", "hOsT")
	f.Fuzz(func(t *testing.T, k1, v1, k2, v2, k3, v3, probe string) {
		pairs := []KeyValue{{k1, v1}, {k2, v2}, {k3, v3}}
		h := NewHeaders(pairs...)
		if h.Len() != 3 {
			t.Fatalf("Len %d", h.Len())
		}
		for i, it := range h.Items() {
			if it.Key != strings.ToLower(pairs[i].Key) || it.Value != pairs[i].Value {
				t.Fatalf("line %d = %q, from %q", i, it, pairs[i])
			}
		}
		var want []string
		for _, p := range pairs {
			if strings.EqualFold(p.Key, probe) {
				want = append(want, p.Value)
			}
		}
		// Python lower-cases ASCII only for header names in practice; a name whose
		// Unicode folding differs is not part of this invariant.
		if isASCIIString(probe) && isASCIIString(k1+k2+k3) {
			got := h.GetList(probe)
			if !slices.Equal(got, want) {
				t.Fatalf("GetList(%q) = %q, want %q", probe, got, want)
			}
			v, ok := h.Get(probe)
			if ok != (len(want) > 0) || (ok && v != want[0]) {
				t.Fatalf("Get(%q) = %q %v, want first of %q", probe, v, ok, want)
			}
			if h.Has(probe) != ok || h.Has(strings.ToUpper(probe)) != ok {
				t.Fatalf("Has is case sensitive for %q", probe)
			}
			if m, in := h.Map()[strings.ToLower(probe)]; in != ok || (in && m != want[0]) {
				t.Fatalf("Map()[%q] = %q %v", probe, m, in)
			}
		}
		if !h.Equal(NewHeaders(slices.Clone(pairs)...)) || !h.Equal(NewHeaders(pairs[2], pairs[0], pairs[1])) {
			t.Fatal("Equal must ignore the order of lines")
		}
	})
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// FuzzHeadersFromHTTP: whatever net/http hands over becomes lower-case names
// with every value kept, in the order of net/http's per-name value list.
func FuzzHeadersFromHTTP(f *testing.F) {
	f.Add("Content-Type", "a", "b", "X-Y", "é")
	f.Add("", "", "", "\xff", "\x00")
	f.Fuzz(func(t *testing.T, k1, a, b, k2, c string) {
		in := http.Header{k1: {a, b}, k2: {c}}
		h := HeadersFromHTTP(in)
		total := 0
		for _, vs := range in {
			total += len(vs)
		}
		if h.Len() != total {
			t.Fatalf("Len %d, want %d", h.Len(), total)
		}
		for _, it := range h.Items() {
			if it.Key != strings.ToLower(it.Key) && isASCIIString(it.Key) {
				t.Fatalf("name %q is not lower case", it.Key)
			}
		}
	})
}

// FuzzFormDataIndex compares FormData with a naive multidict model, across the
// size where it switches to an index map.
func FuzzFormDataIndex(f *testing.F) {
	f.Add([]byte("abcabcabcabcabcabcabcabcabc"), uint8(3))
	f.Add([]byte{1, 2, 3}, uint8(0))
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, uint8(255))
	f.Fuzz(func(t *testing.T, data []byte, alpha uint8) {
		if len(data) > 200 {
			return
		}
		mod := int(alpha%8) + 1
		var items []FormItem
		for i, b := range data {
			items = append(items, FormItem{Key: string(rune('a' + int(b)%mod)), Value: string(rune('A' + i%26))})
		}
		fd := FormDataOf(items)
		var order []string
		last := map[string]string{}
		lists := map[string][]string{}
		for _, it := range items {
			if _, ok := last[it.Key]; !ok {
				order = append(order, it.Key)
			}
			last[it.Key] = it.Value
			lists[it.Key] = append(lists[it.Key], it.Value)
		}
		if !slices.Equal(fd.Keys(), order) || fd.Len() != len(order) {
			t.Fatalf("Keys %q Len %d, want %q", fd.Keys(), fd.Len(), order)
		}
		for c := 0; c < 9; c++ {
			k := string(rune('a' + c))
			v, ok := fd.Value(k)
			if wv, wok := last[k]; ok != wok || v != wv || fd.Has(k) != wok {
				t.Fatalf("Value(%q) = %q %v, want %q %v", k, v, ok, wv, wok)
			}
			if got := fd.Values(k); !slices.Equal(got, lists[k]) {
				t.Fatalf("Values(%q) = %q, want %q", k, got, lists[k])
			}
			if len(fd.Files(k)) != 0 {
				t.Fatal("no files were added")
			}
		}
		if !fd.Equal(FormDataOf(slices.Clone(items))) || len(fd.Items()) != len(items) {
			t.Fatal("Equal or Items broken")
		}
		var nilForm *FormData
		if nilForm.Len() != 0 || nilForm.Has("a") {
			t.Fatal("nil FormData must be empty")
		}
	})
}

// FuzzURLNoPanic runs every URL accessor and mutator over an arbitrary string.
// URL never rejects its input, so none of them may panic, String() is the
// input, and a replace with nothing selected is stable after one pass
// (Starlette goes through urlsplit and geturl).
func FuzzURLNoPanic(f *testing.F) {
	for _, s := range []string{"http://user:pw@example.org:8080/a/b?x=1&y=2#frag", "//host/path", "/just/a/path?q", "http://[::1]:80/", "", "mailto:a@b.c",
		"http://a b/\x00", "HTTPS://EXAMPLE.org:99999/", "http://:@/", "http://a@b@c/", "?", "#", "//", "http://[::1", "ws://h:0/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		u := NewURL(raw)
		if u.String() != raw {
			t.Fatalf("String() = %q", u.String())
		}
		_ = u.Scheme() + u.Netloc() + u.Path() + u.Query() + u.Fragment() + u.Hostname() + u.Redacted()
		_, _ = u.Username()
		_, _ = u.Password()
		_, _ = u.Port()
		_ = u.IsSecure()
		_, _ = u.Std()
		s1 := u.Replace(URLReplace{}).String()
		s2 := NewURL(s1).Replace(URLReplace{}).String()
		if s1 != s2 {
			t.Fatalf("Replace({}) not stable: %q -> %q -> %q", raw, s1, s2)
		}
		port := 8080
		for _, v := range []URL{u.WithScheme("https"), u.WithPath("/p"), u.WithQuery("a=1"), u.WithFragment("f"), u.WithHostname("h.example"),
			u.WithHostname("::1"), u.WithPort(port), u.WithoutPort(), u.WithUsername("u"), u.WithPassword("p"),
			u.AppendQueryParams(KeyValue{"k", "v w"}), u.IncludeQueryParams(KeyValue{"a", "b"}), u.ReplaceQueryParams(KeyValue{"é", "ü"}),
			u.RemoveQueryParams("a", "x")} {
			_ = v.String()
			_ = v.Redacted()
		}
		if p, ok := u.WithPort(port).Port(); u.Hostname() != "" && !strings.ContainsAny(raw, "[]") && ok && p != port {
			t.Fatalf("WithPort(%d).Port() = %d for %q", port, p, raw)
		}
	})
}

// FuzzURLBuild assembles URLs from safe components and checks that every
// accessor and "with" helper sees exactly what was put in.
func FuzzURLBuild(f *testing.F) {
	f.Add(uint8(0), "example.org", uint16(8080), "user", "pw", "a/b", "x=1", "frag")
	f.Add(uint8(3), "h", uint16(0), "", "", "", "", "")
	f.Add(uint8(1), "a.b.c", uint16(65535), "u", "", "é", "k=v&k=w", "f")
	f.Fuzz(func(t *testing.T, sch uint8, host string, port uint16, user, pass, path, query, frag string) {
		safe := func(s string) string {
			return strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
					return r
				}
				return -1
			}, s)
		}
		scheme := []string{"http", "https", "ws", "wss"}[sch%4]
		host, user, pass = safe(host), safe(user), safe(pass)
		if host == "" {
			return
		}
		path = "/" + strings.Map(func(r rune) rune {
			if r == '?' || r == '#' || r == '\\' || r < 0x20 || r == ' ' || r == 0x7f {
				return -1
			}
			return r
		}, path)
		query = strings.Map(func(r rune) rune {
			if r == '#' || r < 0x21 || r == 0x7f {
				return -1
			}
			return r
		}, query)
		frag = strings.Map(func(r rune) rune {
			if r < 0x21 || r == 0x7f {
				return -1
			}
			return r
		}, frag)
		if strings.HasPrefix(path, "//") {
			path = "/x" + path
		}
		netloc := host
		if port != 0 {
			netloc += ":" + itoa(int(port))
		}
		if user != "" {
			ui := user
			if pass != "" {
				ui += ":" + pass
			}
			netloc = ui + "@" + netloc
		}
		raw := scheme + "://" + netloc + path
		if query != "" {
			raw += "?" + query
		}
		if frag != "" {
			raw += "#" + frag
		}
		u := NewURL(raw)
		if u.Scheme() != scheme || u.Netloc() != netloc || u.Path() != path || u.Query() != query || u.Fragment() != frag {
			t.Fatalf("components of %q: %q %q %q %q %q", raw, u.Scheme(), u.Netloc(), u.Path(), u.Query(), u.Fragment())
		}
		if u.Hostname() != strings.ToLower(host) {
			t.Fatalf("Hostname %q for %q", u.Hostname(), raw)
		}
		if p, ok := u.Port(); ok != (port != 0) || (ok && p != int(port)) {
			t.Fatalf("Port %d %v for %q", p, ok, raw)
		}
		if name, ok := u.Username(); ok != (user != "") || name != user {
			t.Fatalf("Username %q %v for %q", name, ok, raw)
		}
		if u.IsSecure() != (scheme == "https" || scheme == "wss") {
			t.Fatalf("IsSecure for %q", raw)
		}
		v := u.WithPath("/new").WithQuery("q=1").WithFragment("z")
		if v.Path() != "/new" || v.Query() != "q=1" || v.Fragment() != "z" || v.Netloc() != netloc || v.Scheme() != scheme {
			t.Fatalf("with-helpers changed too much: %q -> %q", raw, v)
		}
		if w := u.WithoutPort(); w.Netloc() != strings.TrimSuffix(netloc, ":"+itoa(int(port))) && port != 0 {
			t.Fatalf("WithoutPort: %q", w)
		}
		if got := u.WithPassword("secret").Redacted(); strings.Contains(got, "secret") {
			t.Fatalf("Redacted leaks the password: %q", got)
		}
		qp := u.IncludeQueryParams(KeyValue{"inc", "1 2"})
		if val, ok := ParseQueryParams(qp.Query()).Get("inc"); !ok || val != "1 2" {
			t.Fatalf("IncludeQueryParams lost its value: %q", qp)
		}
		if ParseQueryParams(u.RemoveQueryParams("inc").Query()).Has("inc") {
			t.Fatal("RemoveQueryParams kept the key")
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
