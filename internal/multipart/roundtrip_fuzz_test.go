package multipart

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
)

// plainName keeps what a form-data name or filename can hold without any
// quoting rule coming into play: no quote, backslash, semicolon, control
// character or invalid UTF-8.
func plainName(s string) (string, bool) {
	if !utf8.ValidString(s) || len(s) > 100 {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == ';' || r == '�' {
			return "", false
		}
	}
	return s, true
}

// FuzzMultipartRoundTrip writes a multipart/form-data body the way a browser
// does (a boundary that no part contains, CRLF framing) and expects the parser
// to return the same fields and files in the same order, whatever the chunking.
func FuzzMultipartRoundTrip(f *testing.F) {
	f.Add("a", "1", "b", "x y\r\nz", "up", "f.txt", []byte("file\r\ncontent\r\n--boundary-like"), uint8(0), uint8(7))
	f.Add("", "", "k", "é", "f", "", []byte{}, uint8(3), uint8(1))
	f.Add("a", "", "a", "dup", "a", "a.bin", []byte{0, 1, 2, 0xff, '\r', '\n', '-', '-'}, uint8(7), uint8(255))
	f.Fuzz(func(t *testing.T, n1, v1, n2, v2, n3, fname string, content []byte, mask, chunk uint8) {
		var parts []struct {
			name, value, filename string
			content               []byte
			isFile                bool
		}
		add := func(name, value, filename string, content []byte, file bool) {
			parts = append(parts, struct {
				name, value, filename string
				content               []byte
				isFile                bool
			}{name, value, filename, content, file})
		}
		if mask&1 != 0 {
			if n, ok := plainName(n1); ok && utf8.ValidString(v1) {
				add(n, v1, "", nil, false)
			}
		}
		if mask&2 != 0 {
			if n, ok := plainName(n2); ok && utf8.ValidString(v2) {
				add(n, v2, "", nil, false)
			}
		}
		if mask&4 != 0 {
			if n, ok := plainName(n3); ok {
				if fn, ok := plainName(fname); ok && fn != "" && len(content) < 1<<16 {
					add(n, "", fn, content, true)
				}
			}
		}
		if len(parts) == 0 {
			return
		}
		contains := func(b string) bool {
			for _, p := range parts {
				if strings.Contains(p.value, b) || bytes.Contains(p.content, []byte(b)) || strings.Contains(p.name, b) || strings.Contains(p.filename, b) {
					return true
				}
			}
			return false
		}
		boundary := "----fuzzboundary"
		for i := 0; contains(boundary); i++ {
			boundary += fmt.Sprintf("%x", i)
		}
		var body bytes.Buffer
		for _, p := range parts {
			body.WriteString("--" + boundary + "\r\n")
			if p.isFile {
				fmt.Fprintf(&body, "Content-Disposition: form-data; name=\"%s\"; filename=\"%s\"\r\nContent-Type: application/octet-stream\r\n\r\n", p.name, p.filename)
				body.Write(p.content)
			} else {
				fmt.Fprintf(&body, "Content-Disposition: form-data; name=\"%s\"\r\n\r\n", p.name)
				body.WriteString(p.value)
			}
			body.WriteString("\r\n")
		}
		body.WriteString("--" + boundary + "--\r\n")

		form, err := Parse(context.Background(), "multipart/form-data; boundary="+boundary, chunked(body.Bytes(), int(chunk%97)+1),
			WithTempDir(t.TempDir()), WithSpoolMaxSize(32))
		if err != nil {
			t.Fatalf("Parse rejected a well-formed body: %v\n%q", err, body.Bytes())
		}
		defer form.Close()
		if len(form.Items) != len(parts) {
			t.Fatalf("%d items, want %d\n%q", len(form.Items), len(parts), body.Bytes())
		}
		for i, it := range form.Items {
			p := parts[i]
			if it.Name != p.name || (it.File != nil) != p.isFile {
				t.Fatalf("item %d = %q (file=%v), want %q (file=%v)", i, it.Name, it.File != nil, p.name, p.isFile)
			}
			if !p.isFile {
				if it.Value != p.value {
					t.Fatalf("item %d value %q, want %q", i, it.Value, p.value)
				}
				continue
			}
			if it.File.Filename != p.filename {
				t.Fatalf("item %d filename %q, want %q", i, it.File.Filename, p.filename)
			}
			if _, err := it.File.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(it.File)
			if err != nil || !bytes.Equal(got, p.content) || it.File.Size() != int64(len(p.content)) {
				t.Fatalf("item %d content differs: %d bytes (size %d), want %d (%v)", i, len(got), it.File.Size(), len(p.content), err)
			}
		}
	})
}
