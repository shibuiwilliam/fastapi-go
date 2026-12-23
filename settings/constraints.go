package settings

import (
	"math"
	"reflect"
	"regexp"
	"sync"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// checkConstraints checks the constraint tags carried by t (gt, ge, lt, le,
// multiple_of, min_length, max_length, pattern) against the converted value v
// and the text it came from. It returns the first violation, like pydantic's
// constrained validators (which check multiple_of, le, lt, ge, gt for numbers
// and min_length, max_length, pattern for strings), with the error types and
// ctx of pydantic-core. enum is checked by the conversion itself (a Literal).
//
// This covers the types a setting is made of: integers, floats, strings (and
// Secret), slices and maps. Constraints on time.Time and time.Duration are
// accepted by schema.Compile but not checked here yet.
//
// TODO(P1-05): replace by the validation of the schema package when it can
// check one value, so that the rules live in one place.
func checkConstraints(t *schema.Type, v reflect.Value, node any) *schema.ErrorDetail {
	cs := t.Constraints
	text, _ := scalarText(t, node)
	switch t.Kind {
	case schema.KindInt, schema.KindUint, schema.KindFloat:
		return checkNumber(t.Kind, cs, v, text)
	case schema.KindString, schema.KindText:
		return checkString(cs, text)
	case schema.KindSlice:
		return checkLength(cs, v.Len(), "List", v.Interface())
	case schema.KindMap:
		return checkLength(cs, v.Len(), "Dict", v.Interface())
	}
	return nil
}

func newErr(typ string, input any, kv ...any) *schema.ErrorDetail {
	var ctx map[string]any
	if len(kv) > 0 {
		ctx = make(map[string]any, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			ctx[kv[i].(string)] = kv[i+1]
		}
	}
	d := schema.NewErrorDetail(typ, input, ctx)
	return &d
}

func boundValue(n *reflectx.Number) any {
	if n.IsInt {
		return n.Int
	}
	return n.Float
}

// cmpBound returns the sign of v - b, and false when v is NaN.
func cmpBound(k schema.Kind, v reflect.Value, b *reflectx.Number) (int, bool) {
	switch k {
	case schema.KindInt:
		x := v.Int()
		if b.IsInt {
			return cmp3(x < b.Int, x > b.Int), true
		}
		return cmpFloat(float64(x), b.Float)
	case schema.KindUint:
		x := v.Uint()
		if b.IsInt {
			if b.Int < 0 {
				return 1, true
			}
			return cmp3(x < uint64(b.Int), x > uint64(b.Int)), true
		}
		return cmpFloat(float64(x), b.Float)
	}
	return cmpFloat(v.Float(), b.Float)
}

func cmpFloat(x, y float64) (int, bool) {
	if math.IsNaN(x) {
		return 0, false
	}
	return cmp3(x < y, x > y), true
}

func cmp3(less, greater bool) int {
	switch {
	case less:
		return -1
	case greater:
		return 1
	}
	return 0
}

func checkNumber(k schema.Kind, cs *reflectx.Constraints, v reflect.Value, text string) *schema.ErrorDetail {
	if m := cs.MultipleOf; m != nil {
		var ok bool
		switch {
		case k == schema.KindInt && m.IsInt:
			ok = v.Int()%m.Int == 0
		case k == schema.KindUint && m.IsInt:
			ok = v.Uint()%uint64(m.Int) == 0
		default:
			// pydantic-core (float.rs): |x - round(x / m) * m| <= 1e-9. A float
			// bound on an integer field is not valid in pydantic; it is
			// treated the same way.
			var x float64
			switch k {
			case schema.KindInt:
				x = float64(v.Int())
			case schema.KindUint:
				x = float64(v.Uint())
			default:
				x = v.Float()
			}
			// The explicit conversion keeps the compiler from fusing the multiply
			// and the subtract (FMA on arm64), which changes the last bit.
			prod := float64(math.Round(x/m.Float) * m.Float)
			ok = !(math.Abs(x-prod) > 1e-9)
		}
		if !ok {
			return newErr("multiple_of", text, "multiple_of", boundValue(m))
		}
	}
	for _, c := range [...]struct {
		b    *reflectx.Number
		typ  string
		key  string
		fail func(int) bool
	}{
		{cs.Le, "less_than_equal", "le", func(c int) bool { return c > 0 }},
		{cs.Lt, "less_than", "lt", func(c int) bool { return c >= 0 }},
		{cs.Ge, "greater_than_equal", "ge", func(c int) bool { return c < 0 }},
		{cs.Gt, "greater_than", "gt", func(c int) bool { return c <= 0 }},
	} {
		if c.b == nil {
			continue
		}
		if r, ok := cmpBound(k, v, c.b); !ok || c.fail(r) {
			return newErr(c.typ, text, c.key, boundValue(c.b))
		}
	}
	return nil
}

var patternCache sync.Map // string -> *regexp.Regexp

func checkString(cs *reflectx.Constraints, s string) *schema.ErrorDetail {
	if cs.MinLength != nil || cs.MaxLength != nil {
		n := utf8.RuneCountInString(s)
		if cs.MinLength != nil && n < *cs.MinLength {
			return newErr("string_too_short", s, "min_length", *cs.MinLength)
		}
		if cs.MaxLength != nil && n > *cs.MaxLength {
			return newErr("string_too_long", s, "max_length", *cs.MaxLength)
		}
	}
	if cs.Pattern != nil {
		re, ok := patternCache.Load(*cs.Pattern)
		if !ok {
			// The tag was validated as an RE2 expression by the tag parser.
			re, _ = patternCache.LoadOrStore(*cs.Pattern, regexp.MustCompile(*cs.Pattern))
		}
		if !re.(*regexp.Regexp).MatchString(s) {
			return newErr("string_pattern_mismatch", s, "pattern", *cs.Pattern)
		}
	}
	return nil
}

func checkLength(cs *reflectx.Constraints, n int, fieldType string, input any) *schema.ErrorDetail {
	if cs.MinLength != nil && n < *cs.MinLength {
		return newErr("too_short", input, "field_type", fieldType, "min_length", *cs.MinLength, "actual_length", n)
	}
	if cs.MaxLength != nil && n > *cs.MaxLength {
		return newErr("too_long", input, "field_type", fieldType, "max_length", *cs.MaxLength, "actual_length", n)
	}
	return nil
}
