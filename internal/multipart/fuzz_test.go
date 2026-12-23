package multipart

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func seedFromGolden(f *testing.F) {
	for i, c := range loadGolden(f).Cases {
		if i%7 != 0 && !strings.HasPrefix(c.Name, "mp_") && !strings.HasPrefix(c.Name, "ue_") {
			continue
		}
		body, _ := base64.StdEncoding.DecodeString(c.BodyB64)
		if len(body) > 4096 {
			continue
		}
		f.Add(c.ContentType, body, uint8(i))
	}
}

// FuzzParse checks the invariants that do not need a reference: no panics,
// bounded behaviour, chunking-independence, and file consistency.
func FuzzParse(f *testing.F) {
	seedFromGolden(f)
	dir := f.TempDir() // shared: spilled files are unlinked/removed on Close
	f.Fuzz(func(t *testing.T, ct string, body []byte, chunk uint8) {
		opts := []Option{WithTempDir(dir), WithSpoolMaxSize(64), WithMaxFields(50), WithMaxFiles(50), WithMaxPartSize(4096)}
		whole, err1 := Parse(context.Background(), ct, chunked(body, 0), opts...)
		step := int(chunk%64) + 1
		split, err2 := Parse(context.Background(), ct, chunked(body, step), opts...)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("chunking changed success: whole=%v chunk(%d)=%v", err1, step, err2)
		}
		if err1 != nil {
			if err1.Error() != err2.Error() {
				t.Fatalf("chunking changed error: %q vs %q", err1, err2)
			}
			return
		}
		defer whole.Close()
		defer split.Close()
		a, b := mustJSON(t, render(t, whole)), mustJSON(t, render(t, split))
		if a != b {
			t.Fatalf("chunking changed result (chunk %d):\n%s\n%s", step, a, b)
		}
		for _, it := range whole.Items {
			if it.File != nil && int64(len(fileOf(t, it))) != it.File.Size() {
				t.Fatalf("size mismatch for %q", it.Name)
			}
		}
	})
}

// FuzzURLEncoded additionally compares against a straightforward
// non-streaming reference of the python-multipart QuerystringParser rules.
func FuzzURLEncoded(f *testing.F) {
	for _, s := range []string{"", "a=1&b=2", "a&&b=&=c", "x=%C3%A9+y&z=%zz%4&w=%", "a=b=c&d", "%E3%81%82=%ff%fe"} {
		f.Add([]byte(s), uint8(3))
	}
	f.Fuzz(func(t *testing.T, body []byte, chunk uint8) {
		got, err := ParseURLEncoded(context.Background(), chunked(body, int(chunk%16)+1), WithMaxPartSize(Unlimited), WithMaxFields(Unlimited))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var want [][2]string
		for _, field := range strings.Split(string(body), "&") {
			if field == "" {
				continue
			}
			name, value, _ := strings.Cut(field, "=")
			want = append(want, [2]string{unquotePlus([]byte(name)), unquotePlus([]byte(value))})
		}
		if len(got.Items) != len(want) {
			t.Fatalf("got %d fields, want %d for %q", len(got.Items), len(want), body)
		}
		for i, it := range got.Items {
			if it.Name != want[i][0] || it.Value != want[i][1] {
				t.Fatalf("field %d = %q=%q, want %q=%q", i, it.Name, it.Value, want[i][0], want[i][1])
			}
		}
	})
}

// FuzzParseOptionsHeader must never panic and must fold ASCII case in the main value.
func FuzzParseOptionsHeader(f *testing.F) {
	for _, s := range []string{"", "a/b; c=d", `form-data; name="a\"b"; filename="C:\x\y"`, ";;;", `a;"`, "a; b=\"", `a; \="`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		typ, params := ParseOptionsHeader(s)
		for i := 0; i < len(typ); i++ {
			if typ[i] >= 'A' && typ[i] <= 'Z' {
				t.Fatalf("type %q not lower-cased", typ)
			}
		}
		_ = params
	})
}
