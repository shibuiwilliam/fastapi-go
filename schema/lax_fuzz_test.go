package schema

import (
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

// laxFuzzNodes are the nodes FuzzLax converts every input with.
func laxFuzzNodes(t testing.TB) []*Type {
	return []*Type{
		laxNode[bool](t), laxNode[int8](t), laxNode[int64](t), laxNode[uint16](t), laxNode[uint64](t),
		laxNode[float32](t), laxNode[float64](t), laxNode[string](t), laxNode[[]byte](t), laxNode[time.Time](t),
		laxNode[time.Duration](t), laxNode[UUID](t), laxNode[netip.Addr](t), laxNode[netip.Prefix](t),
		laxNode[laxColor](t), laxNode[laxLevel](t), laxNode[laxRatio](t), laxNode[*int32](t), laxNode[Opt[float64]](t),
		laxNode[laxText](t), laxNode[any](t),
	}
}

// FuzzLax feeds arbitrary strings to every converter: none may panic, the result
// must be the same when repeated, and an error must be a catalog error whose
// message is the rendering of its ctx and whose input is the string.
func FuzzLax(f *testing.F) {
	for _, s := range []string{"", "0", "-1", "1_000", "1e3", "١٢٣", "true", "yes", "nan", "-inf", "1.0", " 7 ", "+", "_", "--1",
		"2032-04-23T10:20:30+05:30", "2032-04-23", "1700000000.5", "20000000001", "P1DT2H", "1 day, 01:02:03", "-PT1.5S", "PT",
		"12345678-1234-5678-1234-567812345678", "{12345678123456781234567812345678}", "urn:uuid:", "::1", "10.0.0.0/8", "fe80::1%x",
		"red", "2", "1.5", "9999999999999999999999", strings.Repeat("9", 4301), "\x00", "\xff", "é", "1 ", "٣.٥"} {
		f.Add(s)
	}
	nodes := laxFuzzNodes(f)
	f.Fuzz(func(t *testing.T, s string) {
		for _, n := range nodes {
			d1 := reflect.New(n.GoType).Elem()
			d2 := reflect.New(n.GoType).Elem()
			e1 := n.SetFromString(d1, s)
			e2 := n.SetFromString(d2, s)
			if (e1 == nil) != (e2 == nil) {
				t.Fatalf("%v(%q): not deterministic", n.GoType, s)
			}
			if e1 != nil && !d1.IsZero() && !reflect.DeepEqual(d1.Interface(), reflect.Zero(n.GoType).Interface()) {
				t.Fatalf("%v(%q): dst changed on error: %v", n.GoType, s, d1)
			}
			if e1 == nil {
				if !laxSame(d1, d2) {
					t.Fatalf("%v(%q): %v then %v", n.GoType, s, d1, d2)
				}
				continue
			}
			if e1.Type != e2.Type || e1.Msg != e2.Msg {
				t.Fatalf("%v(%q): error %v then %v", n.GoType, s, e1, e2)
			}
			if lookupError(e1.Type) == nil {
				t.Fatalf("%v(%q): type %q is not in the catalog", n.GoType, s, e1.Type)
			}
			if msg, _ := ErrorMessage(e1.Type, e1.Ctx); msg != e1.Msg {
				t.Fatalf("%v(%q): msg %q, rendered %q", n.GoType, s, e1.Msg, msg)
			}
			if e1.Loc == nil {
				t.Fatalf("%v(%q): nil loc", n.GoType, s)
			}
			if in, ok := e1.Input.(string); ok && in != s {
				t.Fatalf("%v(%q): input %q", n.GoType, s, in)
			}
		}
	})
}

// laxSame compares two converted values; NaN equals NaN, which reflect.DeepEqual
// and == do not do (the text of the dereferenced values is compared).
func laxSame(a, b reflect.Value) bool {
	for a.Kind() == reflect.Pointer && !a.IsNil() {
		a = a.Elem()
	}
	for b.Kind() == reflect.Pointer && !b.IsNil() {
		b = b.Elem()
	}
	return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b)
}

// FuzzLaxInt compares the integer converter with strconv on what both accept:
// whatever strconv.ParseInt reads (plain digits with an optional sign) must give
// the same number, and the digits written back must give the number again.
func FuzzLaxInt(f *testing.F) {
	for _, s := range []string{"0", "-0", "123", "-9223372036854775808", "9223372036854775807", "007", "1_0", "+5", " 5 "} {
		f.Add(s)
	}
	n := laxNode[int64](f)
	f.Fuzz(func(t *testing.T, s string) {
		var v int64
		e := n.SetFromString(reflect.ValueOf(&v).Elem(), s)
		if want, err := parseInt64Plain(s); err == nil {
			if e != nil || v != want {
				t.Fatalf("%q = %d, %v; want %d", s, v, e, want)
			}
		}
		if e == nil {
			var w int64
			text := formatInt64(v)
			if e2 := n.SetFromString(reflect.ValueOf(&w).Elem(), text); e2 != nil || w != v {
				t.Fatalf("%q = %d does not round-trip through %q: %d, %v", s, v, text, w, e2)
			}
		}
	})
}

// FuzzLaxStrings does the same for SetFromStrings: the input is split at "|".
func FuzzLaxStrings(f *testing.F) {
	for _, s := range []string{"", "1|2|3", "1|x", "a|b|c|d", "|", "1e3|-1|", "9999999999|1", "true|no"} {
		f.Add(s)
	}
	nodes := []*Type{laxNode[[]int32](f), laxNode[[3]int8](f), laxNode[[]bool](f), laxNode[[]string](f), laxNode[[]*float64](f),
		laxNode[*[]uint8](f), laxNode[Opt[[]int]](f), laxNode[int](f), laxNode[time.Time](f), laxNode[[]laxLevel](f)}
	f.Fuzz(func(t *testing.T, s string) {
		ss := strings.Split(s, "|")
		for _, n := range nodes {
			dst := reflect.New(n.GoType).Elem()
			errs := n.SetFromStrings(dst, ss)
			again := n.SetFromStrings(reflect.New(n.GoType).Elem(), ss)
			if (errs == nil) != (again == nil) || len(errs) != len(again) {
				t.Fatalf("%v(%q): not deterministic", n.GoType, ss)
			}
			if errs != nil && !reflect.DeepEqual(dst.Interface(), reflect.Zero(n.GoType).Interface()) {
				t.Fatalf("%v(%q): dst changed on error: %v", n.GoType, ss, dst)
			}
			for _, e := range errs {
				if lookupError(e.Type) == nil || e.Loc == nil {
					t.Fatalf("%v(%q): bad error %+v", n.GoType, ss, e)
				}
				if msg, _ := ErrorMessage(e.Type, e.Ctx); msg != e.Msg {
					t.Fatalf("%v(%q): msg %q, rendered %q", n.GoType, ss, e.Msg, msg)
				}
			}
		}
	})
}
