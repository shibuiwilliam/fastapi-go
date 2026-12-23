package schema

import (
	"reflect"
	"testing"
)

// BenchmarkCompileUnion measures a cold compile of union types: a struct with
// scalar, struct and tagged members. Each iteration compiles fresh types, since
// Compile caches per reflect.Type.
func BenchmarkCompileUnion(b *testing.B) {
	type (
		in1 struct {
			A Union2[int, string]         `json:"a"`
			B Union2[unCat, unDog]        `json:"b" discriminator:"pet_type"`
			C []Union3[int, bool, string] `json:"c"`
		}
	)
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			// Reset the caches so that every iteration compiles from scratch.
			resetCompileCaches()
			if _, err := Compile(reflect.TypeFor[in1]()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cached", func(b *testing.B) {
		if _, err := Compile(reflect.TypeFor[in1]()); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Compile(reflect.TypeFor[in1]()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func resetCompileCaches() {
	compileMu.Lock()
	defer compileMu.Unlock()
	compiled.Clear()
	compiledSrc.Clear()
}

func BenchmarkUnionAccessors(b *testing.B) {
	var u Union2[int, string]
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		u.Set1(i)
		if v, ok := u.Get1(); !ok || v != i {
			b.Fatal("Get1")
		}
		_ = u.Value()
	}
}
