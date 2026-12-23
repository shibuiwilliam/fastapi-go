package schema

import (
	"reflect"
	"strconv"
	"testing"
	"time"
)

func parseInt64Plain(s string) (int64, error) {
	// plain: an optional sign and ASCII digits only (strconv also takes underscores
	// and prefixes with base 0, but not with base 10)
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < '0' || c > '9') && (i != 0 || (c != '-' && c != '+')) {
			return 0, strconv.ErrSyntax
		}
	}
	return strconv.ParseInt(s, 10, 64)
}

func formatInt64(v int64) string { return strconv.FormatInt(v, 10) }

// TestLaxSuccessDoesNotAllocate pins the zero-allocation promise for the common
// scalar conversions: a request that is valid must not pay for the conversion.
func TestLaxSuccessDoesNotAllocate(t *testing.T) {
	for _, c := range []struct {
		name string
		node *Type
		s    string
	}{
		{"bool", laxNode[bool](t), "true"},
		{"int", laxNode[int](t), "12345"},
		{"int64 underscores-free negative", laxNode[int64](t), "-9223372036854775808"},
		{"int8", laxNode[int8](t), "  42"},
		{"uint32", laxNode[uint32](t), "4294967295"},
		{"float64", laxNode[float64](t), "3.14159"},
		{"float64 exponent", laxNode[float64](t), "1e-7"},
		{"float32", laxNode[float32](t), "0.5"},
		{"string", laxNode[string](t), "hello"},
		{"duration", laxNode[time.Duration](t), "PT1H30M"},
	} {
		dst := reflect.New(c.node.GoType).Elem()
		if e := c.node.SetFromString(dst, c.s); e != nil {
			t.Fatalf("%s(%q): %v", c.name, c.s, e)
		}
		if n := testing.AllocsPerRun(100, func() { c.node.SetFromString(dst, c.s) }); n != 0 {
			t.Errorf("%s(%q): %v allocs per conversion, want 0", c.name, c.s, n)
		}
	}
}

func benchLax(b *testing.B, n *Type, s string) {
	b.Helper()
	dst := reflect.New(n.GoType).Elem()
	b.ReportAllocs()
	for b.Loop() {
		if e := n.SetFromString(dst, s); e != nil {
			b.Fatal(e)
		}
	}
}

func BenchmarkLaxInt(b *testing.B)      { benchLax(b, laxNode[int](b), "12345") }
func BenchmarkLaxIntClean(b *testing.B) { benchLax(b, laxNode[int](b), " +1_234.0 ") }
func BenchmarkLaxBool(b *testing.B)     { benchLax(b, laxNode[bool](b), "True") }
func BenchmarkLaxFloat64(b *testing.B)  { benchLax(b, laxNode[float64](b), "3.14159") }
func BenchmarkLaxUUID(b *testing.B) {
	benchLax(b, laxNode[UUID](b), "12345678-1234-5678-1234-567812345678")
}
func BenchmarkLaxDateTime(b *testing.B) {
	benchLax(b, laxNode[time.Time](b), "2032-04-23T10:20:30+05:30")
}
func BenchmarkLaxDuration(b *testing.B) { benchLax(b, laxNode[time.Duration](b), "P1DT2H3M4S") }
func BenchmarkLaxString(b *testing.B)   { benchLax(b, laxNode[string](b), "hello") }
func BenchmarkLaxIntError(b *testing.B) {
	n := laxNode[int](b)
	dst := reflect.New(n.GoType).Elem()
	b.ReportAllocs()
	for b.Loop() {
		_ = n.SetFromString(dst, "abc")
	}
}

func BenchmarkLaxSlice(b *testing.B) {
	n := laxNode[[]int32](b)
	dst := reflect.New(n.GoType).Elem()
	vals := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	b.ReportAllocs()
	for b.Loop() {
		if errs := n.SetFromStrings(dst, vals); errs != nil {
			b.Fatal(errs)
		}
	}
}
