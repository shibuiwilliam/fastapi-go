package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// The JSON that the docs pages embed in a <script> element.
//
// FastAPI writes the values of swagger_ui_parameters and swagger_ui_init_oauth with
// json.dumps (the default separators ", " and ": ", ensure_ascii=True, NaN and
// Infinity allowed) and then replaces "<", ">" and "&" with <, > and &
// (docs.py: _html_safe_json). The result is a JavaScript expression in which no string
// can close the <script> element or start an HTML comment, and U+2028 and U+2029 are
// escaped too (they are not ASCII). appendDocsJSON writes exactly these bytes.
//
// A Go map has no order: map[string]any members are written in sorted key order.
// *openapi.Map[any] and *jsonx.Object keep their order.

// maxDocsJSONDepth stops a value that contains itself.
const maxDocsJSONDepth = 100

var errDocsJSONDepth = errors.New("the value is nested too deeply (does it contain itself?)")

// appendDocsJSON appends v as html-safe JSON (see above).
func appendDocsJSON(dst []byte, v any) ([]byte, error) { return appendDocsValue(dst, v, 0) }

func appendDocsValue(dst []byte, v any, depth int) ([]byte, error) {
	if depth > maxDocsJSONDepth {
		return dst, errDocsJSONDepth
	}
	switch x := v.(type) {
	case nil:
		return append(dst, "null"...), nil
	case bool:
		return strconv.AppendBool(dst, x), nil
	case string:
		return appendDocsString(dst, x), nil
	case int:
		return strconv.AppendInt(dst, int64(x), 10), nil
	case int8:
		return strconv.AppendInt(dst, int64(x), 10), nil
	case int16:
		return strconv.AppendInt(dst, int64(x), 10), nil
	case int32:
		return strconv.AppendInt(dst, int64(x), 10), nil
	case int64:
		return strconv.AppendInt(dst, x, 10), nil
	case uint:
		return strconv.AppendUint(dst, uint64(x), 10), nil
	case uint8:
		return strconv.AppendUint(dst, uint64(x), 10), nil
	case uint16:
		return strconv.AppendUint(dst, uint64(x), 10), nil
	case uint32:
		return strconv.AppendUint(dst, uint64(x), 10), nil
	case uint64:
		return strconv.AppendUint(dst, x, 10), nil
	case float64:
		return appendDocsFloat(dst, x), nil
	case float32:
		return appendDocsFloat(dst, float64(x)), nil
	case *big.Int:
		if x == nil {
			return append(dst, "null"...), nil
		}
		return x.Append(dst, 10), nil
	case json.Number:
		if !validJSONNumber(string(x)) {
			return dst, fmt.Errorf("invalid number %q", string(x))
		}
		return append(dst, x...), nil
	case []any:
		if x == nil {
			return append(dst, "null"...), nil
		}
		return appendDocsList(dst, len(x), func(i int) any { return x[i] }, depth)
	case []string:
		if x == nil {
			return append(dst, "null"...), nil
		}
		return appendDocsList(dst, len(x), func(i int) any { return x[i] }, depth)
	case map[string]any:
		if x == nil {
			return append(dst, "null"...), nil
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		dst = append(dst, '{')
		var err error
		for i, k := range keys {
			if i > 0 {
				dst = append(dst, ", "...)
			}
			dst = appendDocsString(dst, k)
			dst = append(dst, ": "...)
			if dst, err = appendDocsValue(dst, x[k], depth+1); err != nil {
				return dst, err
			}
		}
		return append(dst, '}'), nil
	case *openapi.Map[any]:
		if x == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '{')
		var err error
		first := true
		for k, e := range x.All() {
			if !first {
				dst = append(dst, ", "...)
			}
			first = false
			dst = appendDocsString(dst, k)
			dst = append(dst, ": "...)
			if dst, err = appendDocsValue(dst, e, depth+1); err != nil {
				return dst, err
			}
		}
		return append(dst, '}'), nil
	case *jsonx.Object:
		if x == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '{')
		var err error
		first := true
		for k, e := range x.All() {
			if !first {
				dst = append(dst, ", "...)
			}
			first = false
			dst = appendDocsString(dst, k)
			dst = append(dst, ": "...)
			if dst, err = appendDocsValue(dst, e, depth+1); err != nil {
				return dst, err
			}
		}
		return append(dst, '}'), nil
	}
	// Anything else (structs, typed maps and slices, json.Marshaler) is converted by
	// encoding/json to a tree that keeps the order of the members, and written as above.
	raw, err := json.Marshal(v)
	if err != nil {
		return dst, err
	}
	tree, err := jsonx.ParseOrdered(raw)
	if err != nil {
		return dst, err
	}
	return appendDocsValue(dst, tree, depth+1)
}

// validJSONNumber reports whether s is exactly one number of the JSON grammar. (The Go
// parser of floats also accepts "Inf", "nan", "infinity" and hexadecimal floats, which
// would be written into the page as something that is not a number.)
func validJSONNumber(s string) bool {
	if s == "" {
		return false
	}
	first, last := s[0], s[len(s)-1]
	if first != '-' && (first < '0' || first > '9') || last < '0' || last > '9' {
		return false
	}
	return json.Valid([]byte(s))
}

func appendDocsList(dst []byte, n int, at func(int) any, depth int) ([]byte, error) {
	dst = append(dst, '[')
	var err error
	for i := range n {
		if i > 0 {
			dst = append(dst, ", "...)
		}
		if dst, err = appendDocsValue(dst, at(i), depth+1); err != nil {
			return dst, err
		}
	}
	return append(dst, ']'), nil
}

// appendDocsFloat writes f as Python's json.dumps does: repr(f), and NaN, Infinity and
// -Infinity for the values that JSON has no literal for (JavaScript reads them).
func appendDocsFloat(dst []byte, f float64) []byte {
	switch {
	case math.IsNaN(f):
		return append(dst, "NaN"...)
	case math.IsInf(f, 1):
		return append(dst, "Infinity"...)
	case math.IsInf(f, -1):
		return append(dst, "-Infinity"...)
	}
	out, _ := jsonx.AppendPyFloat(dst, f)
	return out
}

const docsHex = "0123456789abcdef"

func appendDocsU(dst []byte, c rune) []byte {
	return append(dst, '\\', 'u', docsHex[c>>12&0xF], docsHex[c>>8&0xF], docsHex[c>>4&0xF], docsHex[c&0xF])
}

// appendDocsString writes s as a JSON string literal of json.dumps(ensure_ascii=True)
// whose "<", ">" and "&" are <, > and &. Everything outside printable
// ASCII is a \uXXXX escape (a surrogate pair beyond the BMP); invalid UTF-8 bytes are
// U+FFFD.
func appendDocsString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			i++
			switch {
			case c == '"' || c == '\\':
				dst = append(dst, '\\', c)
			case c == '\n':
				dst = append(dst, '\\', 'n')
			case c == '\r':
				dst = append(dst, '\\', 'r')
			case c == '\t':
				dst = append(dst, '\\', 't')
			case c == '\b':
				dst = append(dst, '\\', 'b')
			case c == '\f':
				dst = append(dst, '\\', 'f')
			case c == '<' || c == '>' || c == '&' || c < 0x20 || c == 0x7f:
				dst = appendDocsU(dst, rune(c))
			default:
				dst = append(dst, c)
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r >= 0x10000 {
			r -= 0x10000
			dst = appendDocsU(dst, 0xD800|r>>10)
			dst = appendDocsU(dst, 0xDC00|r&0x3FF)
			continue
		}
		dst = appendDocsU(dst, r)
	}
	return append(dst, '"')
}
