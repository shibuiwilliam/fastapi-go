package multipart

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
)

func benchMultipart(b *testing.B, body []byte, opts ...Option) {
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		f, err := Parse(context.Background(), "multipart/form-data; boundary=B", bytes.NewReader(body), opts...)
		if err != nil {
			b.Fatal(err)
		}
		f.Close()
	}
}

func BenchmarkMultipartFile8MiB(b *testing.B) {
	body := []byte("--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f.bin\"\r\n\r\n" + strings.Repeat("0123456789abcdef", 8<<16) + "\r\n--B--\r\n")
	benchMultipart(b, body, WithTempDir(b.TempDir()))
}

func BenchmarkMultipartFile512KiBInMemory(b *testing.B) {
	body := []byte("--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f.bin\"\r\n\r\n" + strings.Repeat("0123456789abcdef", 32<<10) + "\r\n--B--\r\n")
	benchMultipart(b, body)
}

func BenchmarkMultipart1000SmallFields(b *testing.B) {
	var sb strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&sb, "--B\r\nContent-Disposition: form-data; name=\"field%d\"\r\n\r\nvalue %d\r\n", i, i)
	}
	sb.WriteString("--B--\r\n")
	benchMultipart(b, []byte(sb.String()))
}

func BenchmarkMultipartOneField(b *testing.B) {
	benchMultipart(b, []byte("--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\nvalue\r\n--B--\r\n"))
}

func BenchmarkURLEncoded1000Fields(b *testing.B) {
	var sb strings.Builder
	for i := range 1000 {
		if i > 0 {
			sb.WriteByte('&')
		}
		fmt.Fprintf(&sb, "field%d=value+%d%%20x", i, i)
	}
	body := []byte(sb.String())
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ParseURLEncoded(context.Background(), bytes.NewReader(body)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkHeaderDribble: one 4224-byte header line delivered a byte at a time
// must cost O(n), not O(n^2), CPU.
func BenchmarkHeaderDribble(b *testing.B) {
	body := []byte("--B\r\nContent-Disposition: form-data; name=\"a\"\r\n" + strings.Repeat("N", 4221) + ": v\r\n\r\nx\r\n--B--\r\n")
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		p, err := newMPParser("B", newConfig(nil))
		if err != nil {
			b.Fatal(err)
		}
		for i := range body {
			if err := p.write(body[i : i+1]); err != nil {
				b.Fatal(err)
			}
		}
		if err := p.finish(); err != nil {
			b.Fatal(err)
		}
	}
}
