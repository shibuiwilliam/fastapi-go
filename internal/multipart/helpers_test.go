package multipart

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

// chunkReader returns data in pieces of at most n bytes (n <= 0 means all at once).
type chunkReader struct {
	data []byte
	n    int
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := len(r.data)
	if r.n > 0 && n > r.n {
		n = r.n
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func chunked(data []byte, n int) io.Reader {
	return &chunkReader{data: append([]byte(nil), data...), n: n}
}

// render converts a parsed form into the JSON shape produced by testdata/gen_golden.py.
func render(t testing.TB, f *Form) []any {
	t.Helper()
	out := []any{}
	for _, it := range f.Items {
		if it.File == nil {
			out = append(out, []any{it.Name, map[string]any{"value": it.Value}})
			continue
		}
		if _, err := it.File.Seek(0, io.SeekStart); err != nil {
			t.Fatalf("seek: %v", err)
		}
		content, err := io.ReadAll(it.File)
		if err != nil {
			t.Fatalf("read file: %v", err)
		}
		hs := []any{}
		for _, h := range it.File.Headers() {
			hs = append(hs, []any{h.Name, h.Value})
		}
		var ct any
		if v := it.File.ContentType(); v != "" {
			ct = v
		}
		out = append(out, []any{it.Name, map[string]any{"file": map[string]any{
			"filename":     it.File.Filename,
			"size":         it.File.Size(),
			"content_b64":  base64.StdEncoding.EncodeToString(content),
			"headers":      hs,
			"content_type": ct,
		}}})
	}
	return out
}

func mustJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func parseAll(t testing.TB, ct string, body []byte, chunk int, opts ...Option) (*Form, error) {
	t.Helper()
	return Parse(context.Background(), ct, chunked(body, chunk), opts...)
}

func wantMessage(t testing.TB, err error, msg string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("error = %T %v, want *multipart.Error", err, err)
	}
	if e.Message != msg {
		t.Fatalf("message = %q, want %q", e.Message, msg)
	}
}

func repeat(s string, n int) string { return strings.Repeat(s, n) }

func join(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
