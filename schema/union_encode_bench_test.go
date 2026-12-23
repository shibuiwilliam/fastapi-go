package schema

import "testing"

type beScalar struct {
	V Union2[int, string] `json:"v"`
}

type beModels struct {
	V Union2[ugItem, []ugItem] `json:"v"`
}

type bePlain struct {
	V int `json:"v"`
}

// BenchmarkEncodeUnion measures writing a union against the same shape without one.
func BenchmarkEncodeUnion(b *testing.B) {
	var sc beScalar
	sc.V.Set2("abc")
	var md beModels
	md.V.Set1(ugItem{Name: "n", Price: 1.5})
	var ml beModels
	ml.V.Set2([]ugItem{{Name: "a", Price: 1}, {Name: "b", Price: 2}})
	for _, c := range []struct {
		name string
		v    any
	}{
		{"plain", bePlain{V: 1}},
		{"scalar", sc},
		{"model", md},
		{"list_of_models", ml},
	} {
		b.Run(c.name, func(b *testing.B) {
			buf := make([]byte, 0, 256)
			if _, err := AppendJSON(buf, c.v); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				AppendJSON(buf[:0], c.v)
			}
		})
	}
}
