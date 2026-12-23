package schema

import (
	"encoding/json"
	"fmt"
	"testing"
)

// Encode benchmarks by response shape (P1-13): lists of response models of
// 10/100/1000 elements, and the parallel case. benchUser and newBenchUser come
// from encode_bench_test.go. The encoding/json cases are orientation only (see
// the note in that file).

func BenchmarkEncodeList(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		users := make([]benchUser, n)
		for i := range users {
			users[i] = newBenchUser()
		}
		enc, err := NewEncoder[[]benchUser]()
		if err != nil {
			b.Fatal(err)
		}
		buf := make([]byte, 0, 1<<20)
		b.Run(fmt.Sprintf("schema.Encoder/n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var err error
				if buf, err = enc.Append(buf[:0], users); err != nil {
					b.Fatal(err)
				}
			}
			b.SetBytes(int64(len(buf)))
		})
		b.Run(fmt.Sprintf("encoding-json/n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				out, err := json.Marshal(users)
				if err != nil {
					b.Fatal(err)
				}
				buf = out
			}
			b.SetBytes(int64(len(buf)))
		})
	}
}

// BenchmarkEncodeParallel encodes one user from GOMAXPROCS goroutines, each with
// its own buffer.
func BenchmarkEncodeParallel(b *testing.B) {
	u := newBenchUser()
	enc, err := NewEncoder[benchUser]()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		buf := make([]byte, 0, 4096)
		for pb.Next() {
			var err error
			if buf, err = enc.Append(buf[:0], u); err != nil {
				b.Error(err)
				return
			}
		}
	})
}
