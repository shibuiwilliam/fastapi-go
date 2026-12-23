package fastapitest

import (
	"bufio"
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// refLines splits like httpx's iter_lines: "\n", "\r\n" and "\r" end a line, and
// a final line without a terminator counts.
func refLines(s string) []string {
	var out []string
	for len(s) > 0 {
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i])
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			i++
		}
		s = s[i+1:]
	}
	return out
}

func FuzzScanLines(f *testing.F) {
	for _, s := range []string{"", "a", "a\n", "a\r\nb", "a\rb", "\r", "\r\n", "\n\n", "a\r", "a\r\r\nb\n"} {
		f.Add(s, uint8(1))
	}
	f.Fuzz(func(t *testing.T, s string, chunk uint8) {
		// Feed the scanner in pieces of different sizes: the result must not depend
		// on how the data arrives.
		n := int(chunk)%7 + 1
		sc := bufio.NewScanner(&slowReader{data: []byte(s), n: n})
		sc.Split(scanLines)
		var got []string
		for sc.Scan() {
			got = append(got, sc.Text())
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		want := refLines(s)
		if len(got) != len(want) {
			t.Fatalf("lines of %q (chunk %d) = %q, want %q", s, n, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("lines of %q (chunk %d) = %q, want %q", s, n, got, want)
			}
		}
	})
}

type slowReader struct {
	data []byte
	n    int
}

func (r *slowReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := min(r.n, len(p), len(r.data))
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func FuzzMergeURL(f *testing.F) {
	for _, s := range []string{"/", "", "x", "/a b", "/a%2Fb", "/é", "/p?q=1&r=%zz", "http://h/x", "//h/x", "/%", "/%4", "?a", "/a#frag", "\x00", "/a\\b"} {
		f.Add(s, "/api/")
	}
	f.Fuzz(func(t *testing.T, p, basePath string) {
		if !utf8.ValidString(basePath) || strings.ContainsAny(basePath, "?#%\x00 ") {
			t.Skip()
		}
		base, err := parseBase("http://testserver/" + strings.TrimLeft(basePath, "/"))
		if err != nil {
			t.Skip()
		}
		u, err := mergeURL(base, p, []pair{{"k", p}})
		if err != nil {
			return // invalid input is an error, never a panic
		}
		if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			t.Fatalf("mergeURL(%q) = %v", p, u)
		}
		// What the client sends must be parseable the way a server parses it.
		if _, err := url.ParseRequestURI(u.RequestURI()); err != nil {
			t.Fatalf("mergeURL(%q).RequestURI() = %q: %v", p, u.RequestURI(), err)
		}
	})
}

func FuzzMultipartRoundTrip(f *testing.F) {
	f.Add("field", "value", "file", "a.txt", []byte("data"))
	f.Add("a\"b", "\r\n--x", "f\\", "we\"ird", []byte("--boundary\r\n"))
	f.Fuzz(func(t *testing.T, key, value, field, filename string, content []byte) {
		if !utf8.ValidString(key+value+field+filename) || strings.ContainsAny(key+field+filename, "\x00") {
			t.Skip()
		}
		b, err := encodeMultipart([]pair{{key, value}}, []filePart{{field, filename, content, "application/x-test"}})
		if err != nil {
			t.Fatal(err)
		}
		_, params, err := mime.ParseMediaType(b.contentType)
		if err != nil {
			t.Fatal(err)
		}
		mr := multipart.NewReader(bytes.NewReader(b.data), params["boundary"])
		var parts int
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("part %d: %v", parts, err)
			}
			data, _ := io.ReadAll(p)
			switch parts {
			case 0:
				if string(data) != value {
					t.Fatalf("field value = %q, want %q", data, value)
				}
			case 1:
				if !bytes.Equal(data, content) {
					t.Fatalf("file content = %q, want %q", data, content)
				}
			}
			parts++
		}
		if parts != 2 {
			t.Fatalf("parts = %d", parts)
		}
	})
}

func FuzzJSONEqual(f *testing.F) {
	for _, s := range []string{`1`, `1.0`, `{"a":[1,2,{"b":null}]}`, `"x"`, `[]`, `1e999999999`, `12345678901234567890`, `-0`, `0.1`} {
		f.Add(s, s)
	}
	f.Add(`1`, `1.0`)
	f.Fuzz(func(t *testing.T, a, b string) {
		av, aerr := decodeJSON([]byte(a))
		bv, berr := decodeJSON([]byte(b))
		if aerr != nil || berr != nil {
			return
		}
		if !jsonEqual(av, av) {
			t.Fatalf("jsonEqual is not reflexive for %q", a)
		}
		if jsonEqual(av, bv) != jsonEqual(bv, av) {
			t.Fatalf("jsonEqual is not symmetric for %q and %q", a, b)
		}
	})
}

func TestJSONEqualNumbers(t *testing.T) {
	t.Parallel()
	eq := func(a, b string) bool {
		av, _ := decodeJSON([]byte(a))
		bv, _ := decodeJSON([]byte(b))
		return jsonEqual(av, bv)
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1", "1.0", true},
		{"1", "1e0", true},
		{"0.1", "0.10", true},
		{"12345678901234567890", "12345678901234567890", true},
		{"12345678901234567890", "12345678901234567891", false},
		{"1", "true", false},
		{"[1,2]", "[1,2.0]", true},
		{"[1,2]", "[2,1]", false},
		{`{"a":1,"b":2}`, `{"b":2.0,"a":1}`, true},
		{`{"a":1}`, `{"a":1,"b":2}`, false},
		{`null`, `0`, false},
	} {
		if got := eq(c.a, c.b); got != c.want {
			t.Errorf("jsonEqual(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func FuzzSetCookie(f *testing.F) {
	for _, s := range []string{`a=b`, `k="a\073b"; Path=/; Secure`, `a=b; Domain=.example.com; Max-Age=5`, `=x`, `a`, `a=b; Expires=Wed, 21 Oct 2015 07:28:00 GMT`, `a=b;;;Path`, `a=b; Max-Age=`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, header string) {
		u, _ := url.Parse("http://testserver/a/b")
		j := newJar()
		j.extract(u, []string{header})
		// Whatever was accepted is sent back without failing, and a stored cookie
		// keeps the name and the raw value.
		for _, c := range j.matching(u) {
			if c.name == "" {
				t.Fatalf("stored a cookie without a name from %q", header)
			}
		}
		_ = j.all()
		_ = j.Cookies(u)
	})
}
