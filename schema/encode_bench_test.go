package schema

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

// The encoding/json cases are here for orientation only. They are not a like
// for like comparison and must not be quoted as a performance claim: the output
// differs ("Z" times, float format, [] for nil slices) and the shapes differ
// (Encoder.Append into a reused buffer against json.Marshal, which allocates its
// result). The hot path also still goes through reflect (see the Performance
// section of AppendJSON).
//
// benchUser is a typical response model: scalars, a nested struct, a list of
// structs, a pointer, a time and a map.
type benchUser struct {
	ID      int               `json:"id"`
	Name    string            `json:"name"`
	Email   string            `json:"email"`
	Active  bool              `json:"active"`
	Score   float64           `json:"score"`
	Created time.Time         `json:"created"`
	Address *benchAddress     `json:"address"`
	Orders  []benchOrder      `json:"orders"`
	Labels  map[string]string `json:"labels"`
}

type benchAddress struct {
	Street string `json:"street"`
	City   string `json:"city"`
	Zip    string `json:"zip"`
}

type benchOrder struct {
	ID    int      `json:"id"`
	Total float64  `json:"total"`
	Tags  []string `json:"tags"`
}

func newBenchUser() benchUser {
	u := benchUser{
		ID: 42, Name: "Ada Lovelace", Email: "ada@example.com", Active: true, Score: 98.6,
		Created: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
		Address: &benchAddress{"1 Analytical Way", "London", "N1 9GU"},
		Labels:  map[string]string{"tier": "gold", "region": "eu", "beta": "yes"},
	}
	for i := range 10 {
		u.Orders = append(u.Orders, benchOrder{ID: i, Total: float64(i) * 9.99, Tags: []string{"a", "b"}})
	}
	return u
}

func BenchmarkEncodeStruct(b *testing.B) {
	u := newBenchUser()
	enc, err := NewEncoder[benchUser]()
	if err != nil {
		b.Fatal(err)
	}
	buf := make([]byte, 0, 4096)

	b.Run("schema.Encoder", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var err error
			if buf, err = enc.Append(buf[:0], u); err != nil {
				b.Fatal(err)
			}
		}
		b.SetBytes(int64(len(buf)))
	})
	b.Run("schema.AppendJSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var err error
			if buf, err = AppendJSON(buf[:0], u); err != nil {
				b.Fatal(err)
			}
		}
		b.SetBytes(int64(len(buf)))
	})
	b.Run("schema.AppendJSONable", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var err error
			if buf, err = AppendJSONable(buf[:0], u); err != nil {
				b.Fatal(err)
			}
		}
		b.SetBytes(int64(len(buf)))
	})
	b.Run("encoding/json", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			out, err := json.Marshal(u)
			if err != nil {
				b.Fatal(err)
			}
			buf = out
		}
		b.SetBytes(int64(len(buf)))
	})
}

func BenchmarkEncodeScalars(b *testing.B) {
	v := gScalars{true, -7, -128, 255, 1 << 40, -1 << 40, 2.5, "scalars"}
	enc, err := NewEncoder[gScalars]()
	if err != nil {
		b.Fatal(err)
	}
	buf := make([]byte, 0, 512)
	b.Run("schema.Encoder", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf, _ = enc.Append(buf[:0], v)
		}
	})
	b.Run("encoding/json", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf, _ = json.Marshal(v)
		}
	})
}

func BenchmarkEncodeMapAny(b *testing.B) {
	m := map[string]any{}
	for i := range 20 {
		m["key"+strconv.Itoa(i)] = []any{i, "v" + strconv.Itoa(i), float64(i) / 3, nil, true}
	}
	buf := make([]byte, 0, 4096)
	b.Run("schema.AppendJSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf, _ = AppendJSON(buf[:0], m)
		}
	})
	b.Run("encoding/json", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf, _ = json.Marshal(m)
		}
	})
}

func BenchmarkEncodeFloats(b *testing.B) {
	fs := make([]float64, 100)
	for i := range fs {
		fs[i] = float64(i)*1.37 + 0.001
	}
	buf := make([]byte, 0, 4096)
	b.Run("schema.AppendJSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf, _ = AppendJSON(buf[:0], fs)
		}
	})
	b.Run("encoding/json", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf, _ = json.Marshal(fs)
		}
	})
}

func BenchmarkEncodeExclude(b *testing.B) {
	u := newBenchUser()
	s := NewDumpSettings(Exclude("orders", "labels"), ExcludeNone(true))
	enc, _ := NewEncoder[benchUser]()
	buf := make([]byte, 0, 4096)
	b.ReportAllocs()
	for b.Loop() {
		buf, _ = enc.Append(buf[:0], u, s)
	}
}
