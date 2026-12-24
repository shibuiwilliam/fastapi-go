package schema

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"reflect"
	"sort"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// This file holds the input side of the decoder (P1-04): the value domain the
// decoder reads, the parsing of a JSON body, and the conversion of the values to
// plain Go values for fields of type any.
//
// The decoder validates a tree of Python-like values, the result of json.loads:
// nil (None), bool, string, int64 and *big.Int (Python ints are unbounded),
// float64, []any (list), map[string]any or *jsonx.Object (dict; the ordered
// *jsonx.Object is what ParseJSON produces, so that errors come in input order)
// and []byte (bytes). Go values a caller may build by hand are accepted and
// converted on the fly: the other integer and float types, []string, typed slices
// and arrays, maps with string keys, pointers and json.Number.

// JSONParseError is returned by ParseJSON and TypeAdapter.ValidateJSON for a body
// that Python's json.loads rejects with an exception other than JSONDecodeError:
// bytes that are not valid UTF-8, nesting deeper than jsonx.MaxDepth, or an
// integer with more than 4300 digits. FastAPI answers these with HTTP 400 "There
// was an error parsing the body" instead of a 422.
type JSONParseError struct {
	// Err is the cause (*jsonx.UnicodeError, jsonx.ErrMaxDepth or jsonx.ErrIntTooLarge).
	Err error
}

// Error implements error.
func (e *JSONParseError) Error() string { return "schema: parsing the JSON body: " + e.Err.Error() }

// Unwrap returns the cause.
func (e *JSONParseError) Unwrap() error { return e.Err }

// ParseJSON parses a JSON document the way FastAPI parses a request body
// (json.loads). Objects become *jsonx.Object (input order kept) and integers
// int64 or *big.Int, so the result is what Decoder.Decode and TypeAdapter.Validate
// validate. Differences from Python are those of the parser:
// NaN, Infinity and -Infinity are rejected.
//
// Malformed JSON is a *ValidationError with the one error FastAPI builds from a
// JSONDecodeError, in Loc(loc..., position) where position counts characters, not
// bytes:
//
//	{"type": "json_invalid", "loc": ["body", 6], "msg": "JSON decode error",
//	 "input": {}, "ctx": {"error": "Expecting value"}}
//
// Input that json.loads rejects in another way is a *JSONParseError.
func ParseJSON(data []byte, loc ...any) (any, error) {
	v, err := jsonx.ParseOrdered(data)
	if err == nil {
		return v, nil
	}
	return nil, jsonError(err, loc)
}

// CheckJSON checks that data is a JSON document that ParseJSON accepts, without
// building the value, and returns the error that ParseJSON would return (it is
// ParseJSON for a caller that decodes the document some other way, see
// Decoder.DecodeJSON).
func CheckJSON(data []byte, loc ...any) error {
	if err := jsonx.Valid(data); err != nil {
		return jsonError(err, loc)
	}
	return nil
}

// jsonError turns the error of the parser into the error of ParseJSON.
func jsonError(err error, loc []any) error {
	var se *jsonx.SyntaxError
	if errors.As(err, &se) {
		l := make(Loc, 0, len(loc)+1)
		l = append(l, loc...)
		l = append(l, se.Pos)
		return NewValidationError(ErrorDetail{
			Type: "json_invalid", Loc: l, Msg: "JSON decode error",
			Input: map[string]any{}, Ctx: map[string]any{"error": se.Msg},
		})
	}
	return &JSONParseError{Err: err}
}

// canon returns the canonical form of an input value: one of the types listed at
// the top of this file. The common cases cost one type switch.
func canon(in any) any {
	switch x := in.(type) {
	case nil, bool, string, int64, float64, []any, map[string]any, *jsonx.Object, []byte:
		return in
	case *big.Int:
		// a big integer that fits an int64 is an int64 (every decoder reads small
		// ints as int64; *big.Int is for the values beyond it)
		if x != nil && x.IsInt64() {
			return x.Int64()
		}
		return in
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint:
		return canonUint(uint64(x))
	case uint64:
		return canonUint(x)
	case float32:
		return float64(x)
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if b, ok := new(big.Int).SetString(string(x), 10); ok {
			return b
		}
		f, _ := x.Float64()
		return f
	}
	return canonReflect(in)
}

func canonUint(u uint64) any {
	if u <= math.MaxInt64 {
		return int64(u)
	}
	return new(big.Int).SetUint64(u)
}

// canonReflect converts typed slices, arrays, maps with string keys and pointers.
// Anything else is returned as it is; the decoders report it as a value of the
// wrong type.
func canonReflect(in any) any {
	rv := reflect.ValueOf(in)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return canon(rv.Elem().Interface())
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return []any{}
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = rv.Index(i).Interface()
		}
		return out
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return in
		}
		out := make(map[string]any, rv.Len())
		it := rv.MapRange()
		for it.Next() {
			out[it.Key().String()] = it.Value().Interface()
		}
		return out
	case reflect.Bool:
		return rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return canonUint(rv.Uint())
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	case reflect.String:
		return rv.String()
	}
	return in
}

// dictView reads a dict input: an ordered *jsonx.Object or a plain map.
type dictView struct {
	o *jsonx.Object
	m map[string]any
}

func dictOf(in any) (dictView, bool) {
	switch x := in.(type) {
	case *jsonx.Object:
		return dictView{o: x}, x != nil
	case map[string]any:
		return dictView{m: x}, true
	}
	return dictView{}, false
}

func (d dictView) get(k string) (any, bool) {
	if d.o != nil {
		return d.o.Get(k)
	}
	v, ok := d.m[k]
	return v, ok
}

func (d dictView) len() int {
	if d.o != nil {
		return d.o.Len()
	}
	return len(d.m)
}

// each calls fn for every entry in input order; the entries of a plain map come
// in sorted key order, which makes the errors deterministic.
func (d dictView) each(fn func(k string, v any)) {
	if d.o != nil {
		for k, v := range d.o.All() {
			fn(k, v)
		}
		return
	}
	if len(d.m) == 0 {
		return
	}
	keys := make([]string, 0, len(d.m))
	for k := range d.m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fn(k, d.m[k])
	}
}

// errTooDeep is returned by plainValue for input nested deeper than the decoder
// accepts (or cyclic).
var errTooDeep = errors.New("schema: input is nested too deeply")

// maxDecodeDepth bounds the nesting of the input the decoder walks. It equals the
// parser's limit, so that every parsed body can be decoded, while a cyclic or
// absurdly deep tree built by the caller is an error instead of a stack overflow.
const maxDecodeDepth = jsonx.MaxDepth

// plainValue converts an input value to the value stored in a field of type any:
// containers are copied, objects become map[string]any; numbers keep the kind
// Python gives them (int64 / *big.Int for ints, float64 for floats).
func plainValue(in any, depth int) (any, error) {
	if depth > maxDecodeDepth {
		return nil, errTooDeep
	}
	switch x := canon(in).(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			v, err := plainValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			v, err := plainValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = v
		}
		return out, nil
	case *jsonx.Object:
		out := make(map[string]any, x.Len())
		for k, e := range x.All() {
			v, err := plainValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = v
		}
		return out, nil
	case []byte:
		return append([]byte(nil), x...), nil
	default:
		return x, nil
	}
}
