package jsonx

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Size-scaled Parse and Marshal benchmarks (P1-13). bench_test.go has one
// ~200-byte document; these show how the cost grows with the number of items.
// The encoding/json cases are orientation only: Parse here produces the
// framework's value tree and Marshal escapes and formats floats the way Python's
// json does, so the work is not identical.

func sizedDoc(items int) []byte {
	var b strings.Builder
	b.WriteString(`{"items":[`)
	for i := 0; i < items; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":%d,"name":"item %d","price":%d.25,"tags":["a","b","c"],"owner":null}`, i, i, i)
	}
	b.WriteString(`]}`)
	return []byte(b.String())
}

func BenchmarkParseSized(b *testing.B) {
	for _, n := range []int{1, 100, 1000} {
		data := sizedDoc(n)
		b.Run(fmt.Sprintf("items=%d/jsonx", n), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Parse(data); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("items=%d/ordered", n), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := ParseOrdered(data); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("items=%d/encoding-json", n), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				var v any
				if err := json.Unmarshal(data, &v); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkMarshalSized(b *testing.B) {
	for _, n := range []int{1, 100, 1000} {
		items := make([]benchItem, n)
		for i := range items {
			items[i] = benchValue
			items[i].ID = i
		}
		buf := make([]byte, 0, 1<<16)
		b.Run(fmt.Sprintf("items=%d/jsonx", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var err error
				if buf, err = AppendMarshal(buf[:0], &items); err != nil {
					b.Fatal(err)
				}
			}
			b.SetBytes(int64(len(buf)))
		})
		b.Run(fmt.Sprintf("items=%d/encoding-json", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				out, err := json.Marshal(&items)
				if err != nil {
					b.Fatal(err)
				}
				buf = out
			}
			b.SetBytes(int64(len(buf)))
		})
	}
}
