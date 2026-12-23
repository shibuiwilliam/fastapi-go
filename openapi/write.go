package openapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// maxDepth bounds the nesting of models, maps and values while encoding. A
// document is a tree; a cycle (s.Items = s) hits the bound and gives
// [ErrTooDeep] instead of a stack overflow. Python's json raises RecursionError
// at about the same depth.
const maxDepth = 1000

// ErrTooDeep is returned when encoding a document that nests deeper than 1000
// levels, which in practice means a reference cycle in the Go values.
var ErrTooDeep = errors.New("openapi: document nesting too deep (cyclic reference?)")

// appender is implemented by every model: it appends the compact JSON form
// (declared members in FastAPI order, then the extras, nulls removed). A nil
// receiver appends null.
type appender interface {
	appendJSON(dst []byte, depth int) ([]byte, error)
}

// objW writes the members of one JSON object. Errors are sticky: after the
// first one the output is garbage and done reports the error.
type objW struct {
	depth int
	b     []byte
	start int // offset of the opening brace in b
	n     int // members written so far
	err   error
}

func newObjW(dst []byte, depth int) objW {
	w := objW{depth: depth, start: len(dst), b: append(dst, '{')}
	if depth > maxDepth {
		w.err = ErrTooDeep
	}
	return w
}

func (w *objW) done() ([]byte, error) { return append(w.b, '}'), w.err }

func (w *objW) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

// begin writes the separator and the key. mark is the length before the
// member, vstart the offset where the value will start.
func (w *objW) begin(k string) (mark, vstart int) {
	mark = len(w.b)
	if w.n > 0 {
		w.b = append(w.b, ',')
	}
	w.b = jsonx.AppendString(w.b, k)
	w.b = append(w.b, ':')
	return mark, len(w.b)
}

// finish keeps the member, or drops it when the value turned out to be null
// (pydantic exclude_none).
func (w *objW) finish(mark, vstart int) {
	if isNull(w.b[vstart:]) {
		w.b = w.b[:mark]
		return
	}
	w.n++
}

func isNull(b []byte) bool { return len(b) == 4 && string(b) == "null" }

// str writes a string member unless s is empty.
func (w *objW) str(k, s string) {
	if s == "" {
		return
	}
	w.reqStr(k, s)
}

// strp writes an optional string member that distinguishes nil (omitted) from
// the empty string (written).
func (w *objW) strp(k string, p *string) {
	if p != nil {
		w.reqStr(k, *p)
	}
}

// reqStr writes a required string member (empty strings included).
func (w *objW) reqStr(k, s string) {
	w.begin(k)
	w.b = jsonx.AppendString(w.b, s)
	w.n++
}

// url writes an AnyUrl member: see normalizeAnyURL.
func (w *objW) url(k, s string) {
	if s != "" {
		w.reqStr(k, normalizeAnyURL(s))
	}
}

func (w *objW) boolp(k string, p *bool) {
	if p == nil {
		return
	}
	w.begin(k)
	w.b = strconv.AppendBool(w.b, *p)
	w.n++
}

func (w *objW) intp(k string, p *int) {
	if p == nil {
		return
	}
	w.begin(k)
	w.b = strconv.AppendInt(w.b, int64(*p), 10)
	w.n++
}

// floatp writes a float member in Python's repr form (1.0, 1e+16).
func (w *objW) floatp(k string, p *float64) {
	if p == nil {
		return
	}
	w.begin(k)
	var err error
	if w.b, err = jsonx.AppendPyFloat(w.b, *p); err != nil {
		w.fail(err)
	}
	w.n++
}

// anyv writes an Any-typed member with nulls removed; nil is omitted.
func (w *objW) anyv(k string, v any) {
	if v == nil {
		return
	}
	mark, vs := w.begin(k)
	var err error
	if w.b, err = appendAny(w.b, v, w.depth+1); err != nil {
		w.fail(err)
	}
	w.finish(mark, vs)
}

// strs writes a list of strings; nil is omitted, empty is [].
func (w *objW) strs(k string, ss []string) {
	if ss == nil {
		return
	}
	w.begin(k)
	w.b = appendStrings(w.b, ss)
	w.n++
}

// anys writes a list of Any values (elements keep their nulls); nil is omitted.
func (w *objW) anys(k string, l []any) {
	if l == nil {
		return
	}
	w.begin(k)
	var err error
	if w.b, err = appendAny(w.b, l, w.depth+1); err != nil {
		w.fail(err)
	}
	w.n++
}

// extra writes the members of an Extra object, nulls removed.
func (w *objW) extra(o *Map[any]) {
	if o == nil {
		return
	}
	for k, v := range o.All() {
		if w.hasKey(k) {
			continue // an extra never repeats a declared member
		}
		w.anyv(k, v)
	}
}

// hasKey reports whether the object being written already has a top-level
// member named k. It scans the output, so it costs nothing unless Extra is set.
func (w *objW) hasKey(k string) bool {
	if w.n == 0 {
		return false
	}
	q := jsonx.AppendString(nil, k)
	b := w.b[w.start+1:] // after the opening brace
	for i := 0; i < len(b); {
		// i is at a key
		end := skipJSONString(b, i)
		if string(b[i:end]) == string(q) {
			return true
		}
		i = skipJSONValue(b, end+1) // end is at the colon
		i++                         // comma
	}
	return false
}

// skipJSONString returns the index after the string literal that starts at i.
func skipJSONString(b []byte, i int) int {
	i++ // opening quote
	for b[i] != '"' {
		if b[i] == '\\' {
			i++
		}
		i++
	}
	return i + 1
}

// skipJSONValue returns the index after the value that starts at i, in
// well-formed output produced by this package.
func skipJSONValue(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '"':
			i = skipJSONString(b, i)
			if depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth <= 0 {
				return i + 1
			}
		case ',':
			if depth == 0 {
				return i
			}
		default:
			if depth == 0 && (b[i] == ':' || b[i] == '}') {
				return i
			}
		}
		i++
	}
	return i
}

// refExtra writes a "$ref" kept as an unknown key, then the extras.
func (w *objW) refExtra(ref string, o *Map[any]) {
	w.str("$ref", ref)
	w.extra(o)
}

// putPtr writes a nested model; nil is omitted.
func putPtr[T any, P interface {
	*T
	appender
}](w *objW, k string, p P) {
	if p == nil || w.err != nil {
		return
	}
	w.begin(k)
	var err error
	if w.b, err = p.appendJSON(w.b, w.depth+1); err != nil {
		w.fail(err)
	}
	w.n++
}

// putList writes a list of models; nil is omitted, empty is [].
func putList[T any, P interface {
	*T
	appender
}](w *objW, k string, l []P) {
	if l == nil || w.err != nil {
		return
	}
	w.begin(k)
	w.b = append(w.b, '[')
	for i, p := range l {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		var err error
		if w.b, err = p.appendJSON(w.b, w.depth+1); err != nil {
			w.fail(err)
		}
	}
	w.b = append(w.b, ']')
	w.n++
}

// putMap writes an ordered map; a nil map is omitted, an empty one is {}.
func putMap[V any](w *objW, k string, m *Map[V]) {
	if m == nil || w.err != nil {
		return
	}
	w.putMapAlways(k, m)
}

// putMapAlways writes a map member that is required: nil is written as {}.
func putMapAlways[V any](w *objW, k string, m *Map[V]) { w.putMapAlways(k, m) }

func (w *objW) putMapAlways(k string, m any) {
	if w.err != nil {
		return
	}
	w.begin(k)
	var err error
	if w.b, err = appendAny(w.b, m, w.depth+1); err != nil {
		w.fail(err)
	}
	w.n++
}

// putSecurity writes a list of security requirements.
func putSecurity(w *objW, k string, l []SecurityRequirement) {
	if l == nil || w.err != nil {
		return
	}
	w.begin(k)
	w.b = append(w.b, '[')
	for i, m := range l {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		var err error
		if w.b, err = appendMap(w.b, m, w.depth+1); err != nil {
			w.fail(err)
		}
	}
	w.b = append(w.b, ']')
	w.n++
}

func appendStrings(dst []byte, ss []string) []byte {
	dst = append(dst, '[')
	for i, s := range ss {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = jsonx.AppendString(dst, s)
	}
	return append(dst, ']')
}

// appendMap writes an ordered map as a JSON object. Members whose value is
// null are dropped. A nil map is {}.
func appendMap[V any](dst []byte, m *Map[V], depth int) ([]byte, error) {
	if depth > maxDepth {
		return dst, ErrTooDeep
	}
	dst = append(dst, '{')
	first := true
	if m != nil {
		for i, k := range m.keys {
			mark := len(dst)
			if !first {
				dst = append(dst, ',')
			}
			dst = jsonx.AppendString(dst, k)
			dst = append(dst, ':')
			vs := len(dst)
			var err error
			if dst, err = appendAny(dst, any(m.vals[i]), depth+1); err != nil {
				return dst, err
			}
			if isNull(dst[vs:]) {
				dst = dst[:mark]
				continue
			}
			first = false
		}
	}
	return append(dst, '}'), nil
}

// appendSlice appends a typed slice as a JSON array; a nil slice is null like
// []any.
func appendSlice[T any](dst []byte, l []T, depth int, f func([]byte, T) ([]byte, error)) ([]byte, error) {
	if l == nil {
		return append(dst, "null"...), nil
	}
	dst = append(dst, '[')
	for i, e := range l {
		if i > 0 {
			dst = append(dst, ',')
		}
		var err error
		if dst, err = f(dst, e); err != nil {
			return dst, err
		}
	}
	return append(dst, ']'), nil
}

// validNumber reports whether s is exactly one JSON number literal.
func validNumber(s string) bool {
	if s == "" || (s[0] != '-' && (s[0] < '0' || s[0] > '9')) {
		return false
	}
	return json.Valid([]byte(s))
}

// mapWriter lets appendAny write any *Map[V] without knowing V.
type mapWriter interface {
	appendMapJSON(dst []byte, depth int) ([]byte, error)
}

func (m *Map[V]) appendMapJSON(dst []byte, depth int) ([]byte, error) {
	return appendMap(dst, m, depth)
}

// appendAny appends an Any-typed value the way FastAPI serializes it:
// jsonable_encoder(exclude_none=True) plus json.dumps. Object members whose
// value is null are removed at any depth, array elements are kept, floats use
// Python's repr (1.0).
//
// Supported without reflection: nil, models of this package, *Map, string,
// bool, the integer and float types, *big.Int, json.Number (which must be a
// valid number), *jsonx.Object, []any, []string, []float64, []float32, []int,
// []int64, []bool, []*Map[any], []SecurityRequirement and map[string]any.
// Anything else is encoded with encoding/json (so floats inside such values,
// for example a map[string][]float64, use Go's format: 2 and not 2.0) and its
// nulls are then removed.
func appendAny(dst []byte, v any, depth int) ([]byte, error) {
	if depth > maxDepth {
		return dst, ErrTooDeep
	}
	var err error
	switch x := v.(type) {
	case nil:
		return append(dst, "null"...), nil
	case appender:
		return x.appendJSON(dst, depth)
	case mapWriter:
		return x.appendMapJSON(dst, depth)
	case string:
		return jsonx.AppendString(dst, x), nil
	case bool:
		return strconv.AppendBool(dst, x), nil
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
		return jsonx.AppendPyFloat(dst, x)
	case float32:
		f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(x), 'g', -1, 32), 64)
		return jsonx.AppendPyFloat(dst, f)
	case *big.Int:
		if x == nil {
			return append(dst, "null"...), nil
		}
		return x.Append(dst, 10), nil
	case json.Number:
		if !validNumber(string(x)) {
			return dst, fmt.Errorf("openapi: invalid json.Number %q", string(x))
		}
		return append(dst, x...), nil
	case []float64:
		return appendSlice(dst, x, depth, jsonx.AppendPyFloat)
	case []float32:
		return appendSlice(dst, x, depth, func(dst []byte, f float32) ([]byte, error) {
			g, _ := strconv.ParseFloat(strconv.FormatFloat(float64(f), 'g', -1, 32), 64)
			return jsonx.AppendPyFloat(dst, g)
		})
	case []int:
		return appendSlice(dst, x, depth, func(dst []byte, n int) ([]byte, error) { return strconv.AppendInt(dst, int64(n), 10), nil })
	case []int64:
		return appendSlice(dst, x, depth, func(dst []byte, n int64) ([]byte, error) { return strconv.AppendInt(dst, n, 10), nil })
	case []bool:
		return appendSlice(dst, x, depth, func(dst []byte, b bool) ([]byte, error) { return strconv.AppendBool(dst, b), nil })
	case *jsonx.Object:
		if x == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '{')
		first := true
		for k, e := range x.All() {
			dst, first, err = appendMember(dst, first, k, e, depth+1)
			if err != nil {
				return dst, err
			}
		}
		return append(dst, '}'), nil
	case []any:
		if x == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '[')
		for i, e := range x {
			if i > 0 {
				dst = append(dst, ',')
			}
			if dst, err = appendAny(dst, e, depth+1); err != nil {
				return dst, err
			}
		}
		return append(dst, ']'), nil
	case []string:
		return appendStrings(dst, x), nil
	case []*Map[any]:
		return appendSlice(dst, x, depth, func(dst []byte, m *Map[any]) ([]byte, error) { return appendMap(dst, m, depth+1) })
	case []*Map[[]string]: // []SecurityRequirement
		return appendSlice(dst, x, depth, func(dst []byte, m *Map[[]string]) ([]byte, error) { return appendMap(dst, m, depth+1) })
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
		first := true
		for _, k := range keys {
			dst, first, err = appendMember(dst, first, k, x[k], depth+1)
			if err != nil {
				return dst, err
			}
		}
		return append(dst, '}'), nil
	}
	b, err := jsonx.MarshalOmitNull(v)
	if err != nil {
		return dst, err
	}
	return append(dst, b...), nil
}

// appendMember appends one object member, dropping it when the value is null.
func appendMember(dst []byte, first bool, k string, v any, depth int) ([]byte, bool, error) {
	mark := len(dst)
	if !first {
		dst = append(dst, ',')
	}
	dst = jsonx.AppendString(dst, k)
	dst = append(dst, ':')
	vs := len(dst)
	dst, err := appendAny(dst, v, depth)
	if err != nil {
		return dst, first, err
	}
	if isNull(dst[vs:]) {
		return dst[:mark], first, nil
	}
	return dst, false, nil
}

// normalizeAnyURL approximates the normalization pydantic's AnyUrl applies
// (the Rust url crate, WHATWG URL): for http, https, ws, wss and ftp URLs the
// scheme and host are lowercased, a default port is dropped and an empty path
// becomes "/", and spaces after the host are percent-encoded. Everything else,
// including anything that does not look like a "scheme://host" URL, is returned
// unchanged. Not reproduced: dot-segment removal ("/a/../b"), IDNA conversion of
// non-ASCII hosts and the other percent-encoding rules of the WHATWG URL
// standard.
func normalizeAnyURL(s string) string {
	i := strings.Index(s, "://")
	if i <= 0 {
		return s
	}
	scheme := strings.ToLower(s[:i])
	var defPort string
	switch scheme {
	case "http", "ws":
		defPort = "80"
	case "https", "wss":
		defPort = "443"
	case "ftp":
		defPort = "21"
	default:
		return s
	}
	for _, r := range s[:i] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return s
		}
	}
	rest := s[i+3:]
	end := strings.IndexAny(rest, "/?#")
	auth, tail := rest, ""
	if end >= 0 {
		auth, tail = rest[:end], rest[end:]
	}
	if auth == "" || strings.ContainsAny(auth, " \t\r\n") {
		return s
	}
	userinfo := ""
	host := auth
	if at := strings.LastIndexByte(auth, '@'); at >= 0 {
		userinfo, host = auth[:at+1], auth[at+1:]
	}
	if host == "" {
		return s
	}
	host = strings.ToLower(host)
	if c := strings.LastIndexByte(host, ':'); c >= 0 && !strings.HasSuffix(host, "]") && host[c+1:] == defPort {
		host = host[:c]
	}
	if tail == "" || tail[0] == '?' || tail[0] == '#' {
		tail = "/" + tail
	}
	tail = strings.ReplaceAll(tail, " ", "%20")
	return scheme + "://" + userinfo + host + tail
}
