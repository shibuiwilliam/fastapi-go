package schema

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// This file holds the few Python value formatters that error messages need:
// repr() for the "expected" text of enum and literal errors and for the
// input_value of str(ValidationError), str() for custom error templates and the
// Python type name of an input value.

// pyFloatRepr is Python's repr(float): "1.0", "1e+16", "inf", "nan".
func pyFloatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	b, _ := jsonx.AppendPyFloat(make([]byte, 0, 24), f)
	return string(b)
}

// pyStrRepr is Python's repr(str): single quotes, unless the text has a single
// quote and no double quote; backslash, quote, \n, \r, \t and non-printable
// characters are escaped.
func pyStrRepr(s string) string {
	quote := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		quote = '"'
	}
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < ' ' || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x7f:
			b.WriteRune(r)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// pyRepr is Python's repr() of a value that can appear as the input of a
// validation error: str, bool, ints, floats, None, lists and dicts. Other Go
// values are written with %v.
func pyRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return pyStrRepr(x)
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		return pyFloatRepr(x)
	case float32:
		return pyFloatRepr(float64(x))
	case []byte:
		return "b" + pyStrRepr(string(x))
	case []string:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = pyStrRepr(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = pyRepr(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = pyStrRepr(k) + ": " + pyRepr(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	if n, ok := ctxInt(v); ok {
		return strconv.FormatInt(n, 10)
	}
	if u, ok := v.(uint64); ok {
		return strconv.FormatUint(u, 10)
	}
	return fmt.Sprintf("%v", v)
}

// pyStr is Python's str(): like repr except that a str is its own text.
func pyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case error:
		return x.Error()
	}
	return pyRepr(v)
}

// pyTypeName is the Python type name (type(v).__qualname__) of an input value.
func pyTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case string:
		return "str"
	case bool:
		return "bool"
	case float64, float32:
		return "float"
	case []byte:
		return "bytes"
	case []any, []string:
		return "list"
	case map[string]any:
		return "dict"
	}
	if _, ok := ctxInt(v); ok {
		return "int"
	}
	if _, ok := v.(uint64); ok {
		return "int"
	}
	return fmt.Sprintf("%T", v)
}

// expectedRepr formats the members of an enum or literal like pydantic-core's
// expected_repr: the repr of every value joined by ", ", the last one joined by
// " or " ('a', 'b' or 'c'; 1 or 2; 'x').
func expectedRepr(values []any) string {
	reprs := make([]string, len(values))
	for i, v := range values {
		reprs[i] = pyRepr(v)
	}
	switch len(reprs) {
	case 0:
		return ""
	case 1:
		return reprs[0]
	}
	return strings.Join(reprs[:len(reprs)-1], ", ") + " or " + reprs[len(reprs)-1]
}
