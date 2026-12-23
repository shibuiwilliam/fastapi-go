package schema

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// maxEncodeDepth bounds the nesting of a value. A value that refers to itself
// through pointers, slices or maps ends in a SerializationError at this depth
// instead of exhausting the stack (pydantic: "Circular reference detected").
const maxEncodeDepth = 1000

// SerializationError is returned when a value cannot be written as JSON: invalid
// UTF-8 in a []byte, a NaN where the output format has none, a time outside the
// years Python's datetime holds, a failing MarshalJSON, a self-referencing value
// (pydantic: PydanticSerializationError). FastAPI turns it into a 500.
type SerializationError struct {
	// Loc is the location of the failing value inside the dumped value: struct
	// member names (the written names), list indexes and map keys. It is empty when
	// the value itself is at fault.
	Loc Loc
	// Err is the cause.
	Err error
}

// Error implements error.
func (e *SerializationError) Error() string {
	if len(e.Loc) == 0 {
		return "schema: serializing: " + e.Err.Error()
	}
	var b strings.Builder
	b.WriteString("schema: serializing ")
	for i, s := range e.Loc {
		if i > 0 {
			b.WriteByte('.')
		}
		fmt.Fprint(&b, s)
	}
	b.WriteString(": ")
	b.WriteString(e.Err.Error())
	return b.String()
}

// Unwrap returns the cause.
func (e *SerializationError) Unwrap() error { return e.Err }

// at prepends one location element while an error unwinds. It never allocates on
// the success path.
func at(err error, seg any) error {
	var se *SerializationError
	if errors.As(err, &se) && se == err {
		if se.Err == errCircular && len(se.Loc) >= 7 {
			// A cycle unwinds through 1000 levels; keep the outermost and innermost
			// few so that neither the work nor the message grows with the depth.
			n := len(se.Loc)
			se.Loc = Loc{seg, se.Loc[0], se.Loc[1], "...", se.Loc[n-3], se.Loc[n-2], se.Loc[n-1]}
			return se
		}
		se.Loc = append(Loc{seg}, se.Loc...)
		return se
	}
	return &SerializationError{Loc: Loc{seg}, Err: err}
}

// encState is the per-call state of an encode: the options and the buffers the
// map encoder reuses. States are pooled; a state is used by one goroutine.
type encState struct {
	excludeNone, excludeUnset, excludeDefaults bool
	noAlias                                    bool
	pyFloat                                    bool // floats as json.dumps writes them
	forValidation                              bool // ForValidation(): omitempty and omitzero are ignored
	jsonable                                   bool // jsonable_encoder semantics outside models
	inc, exc                                   *pathSet

	inModel int // struct nesting: inside a model pydantic's rules apply
	depth   int

	scratch []byte
	spans   []mapSpan
}

const maxPooled = 64 << 10

var statePool = sync.Pool{New: func() any { return new(encState) }}

func (st *encState) release() {
	scratch, spans := st.scratch, st.spans
	if cap(scratch) > maxPooled {
		scratch = nil
	}
	if cap(spans) > 1024 {
		spans = nil
	}
	*st = encState{scratch: scratch[:0], spans: spans[:0]}
	statePool.Put(st)
}

// newState resolves opts into a pooled state.
func newState(opts []DumpOption, jsonable bool) *encState {
	st := statePool.Get().(*encState)
	st.jsonable = jsonable
	st.pyFloat = jsonable
	switch {
	case len(opts) == 0:
	case len(opts) == 1 && isSettings(opts[0]):
		s := opts[0].(*DumpSettings)
		st.apply(&s.cfg)
		st.inc, st.exc = s.inc, s.exc
	default:
		var c dumpConfig
		for _, o := range opts {
			if o != nil { // a nil *DumpSettings is skipped by its applyDump
				o.applyDump(&c)
			}
		}
		st.apply(&c)
		if p := c.pre; p != nil && len(c.include) == len(p.cfg.include) && len(c.exclude) == len(p.cfg.exclude) {
			st.inc, st.exc = p.inc, p.exc
		} else {
			st.inc, st.exc = parsePaths(c.include), parsePaths(c.exclude)
		}
	}
	return st
}

func isSettings(o DumpOption) bool {
	s, ok := o.(*DumpSettings)
	return ok && s != nil
}

func (st *encState) apply(c *dumpConfig) {
	st.excludeNone, st.excludeUnset, st.excludeDefaults = c.excludeNone, c.excludeUnset, c.excludeDefaults
	st.noAlias = c.noAlias
	st.pyFloat = st.pyFloat || c.pyFloat
	st.forValidation = c.forValidation
}

// stateMark is the part of an encState that an aborted encode leaves dirty.
type stateMark struct{ inModel, depth, spans int }

func (st *encState) snapshot() stateMark {
	return stateMark{st.inModel, st.depth, len(st.spans)}
}

func (st *encState) restore(m stateMark) {
	st.inModel, st.depth, st.spans = m.inModel, m.depth, st.spans[:m.spans]
}

// outside reports whether the value is outside every model in a jsonable_encoder
// run: dicts and lists are handled by jsonable_encoder itself there.
func (st *encState) outside() bool { return st.jsonable && st.inModel == 0 }

// AppendJSON appends the JSON of v to dst, serialized by the Go type of v the way
// pydantic's TypeAdapter(T).dump_json(v) does, which is what FastAPI writes for a
// response model (FastAPI: serialize_response with dump_json). On error dst is
// returned unchanged.
//
// The rules, per type:
//
//   - struct: an object with the members in declaration order, named by the json
//     tag or snake_case (ByAlias). Members tagged omitempty or omitzero follow
//     encoding/json. Embedded structs are flattened. A Validate or other method
//     is never called.
//   - json.Marshaler and encoding.TextMarshaler are used for types that have them
//     (json.Marshaler first, output compacted); the built-in types (time.Time,
//     time.Duration, UUID, netip.Addr, netip.Prefix, url.URL) and Enum types are
//     written by the rules below.
//   - bool, integers: as they are. Floats: pydantic-core's format ("1.0", "1e+16",
//     "0.00001", "1e-6"), null for NaN and Inf; see PythonFloats.
//   - string: as json.dumps writes it with ensure_ascii=False; invalid UTF-8 is
//     replaced with U+FFFD. []byte: a string; invalid UTF-8 is an error.
//   - time.Time: ISO 8601 with "Z" for offset 0, six fractional digits when not
//     zero (pydantic datetime). time.Duration: an ISO 8601 duration ("PT1M30S").
//   - Enum types: their value. UUID, netip.Addr, netip.Prefix, url.URL: strings.
//   - pointer: null when nil. Opt[T]: null when unset or null, else the value;
//     ExcludeUnset omits a member that is unset.
//   - slice and array: a list; a nil slice is [], not null (the Go type is
//     list[T], which has no None). map: an object whose entries are sorted by key
//     (Go maps have no order; Python dicts keep insertion order); non-string keys
//     are written as the string pydantic writes for them (numbers in decimal,
//     bool as true / false, floats as repr()). A nil map is {}.
//   - any: written by the dynamic type of the value, with the same rules.
//
// A value nested deeper than 1000 levels, which includes a value that refers to
// itself, is a *SerializationError. Include and Exclude take dotted paths of the
// written names; a list element is selected by its index or by "*", or "__all__".
// A map key type's MarshalJSON is ignored, as in encoding/json: keys are written
// from encoding.TextMarshaler, or as strings, integers, floats and bools. Distinct
// string keys that are written alike (invalid UTF-8 becomes U+FFFD) give
// duplicate JSON keys; the order of such entries is deterministic (by raw key).
//
// Which function to call (FastAPI: serialize_response):
//
//	response_model, no response_class set    AppendJSON               (pydantic-core float format)
//	no response_model                        AppendJSONable           (jsonable_encoder + JSONResponse)
//	response_model + explicit response_class AppendJSON(..., PythonFloats())
//	                                         (field.serialize, rendered by json.dumps)
//
// # Performance
//
// A type is analysed once, when its encoder is built; a call does no type
// analysis and allocates about once (the value is boxed so that it is
// addressable; maps with string keys are ranged over without allocation). The hot
// path still goes through reflect.Value for struct members, list elements and
// map entries. Compiling an unsafe-offset plan per type would remove most of that
// and is a candidate for later; it is not done because it would be the first
// unsafe code in the module. The benchmarks in encode_bench_test.go compare with
// encoding/json for orientation only, not as a performance claim: the output is
// not the same ("Z" times, float format, [] for nil slices) and the call shapes
// differ (Append into a reused buffer against json.Marshal).
func AppendJSON(dst []byte, v any, opts ...DumpOption) ([]byte, error) {
	return appendTop(dst, v, opts, false)
}

// DumpJSON is AppendJSON into a new slice (pydantic: TypeAdapter.dump_json).
func DumpJSON(v any, opts ...DumpOption) ([]byte, error) {
	return AppendJSON(nil, v, opts...)
}

// AppendJSONable appends the JSON that FastAPI sends for a value returned without
// a response model: jsonable_encoder(v, ...) rendered by JSONResponse
// (json.dumps with compact separators, ensure_ascii=False, allow_nan=False). On
// error dst is returned unchanged.
//
// It differs from AppendJSON where jsonable_encoder differs from pydantic:
//
//   - floats are written like Python's repr (PythonFloats); NaN and Inf are errors;
//   - outside a struct, a time.Duration is its seconds as a float (90.0) and a
//     time.Time is datetime.isoformat() ("+00:00" instead of "Z"); the same values
//     inside a struct are pydantic's (ISO 8601 duration, "Z");
//   - ExcludeNone drops null values of maps too, at every depth;
//   - outside a struct, Include and Exclude name the first level of a map and apply
//     to every item of a list; only a struct is filtered by a nested path;
//   - map entries whose string key starts with "_sa" are dropped (sqlalchemy_safe=True),
//     and so are struct members with such a name.
func AppendJSONable(dst []byte, v any, opts ...DumpOption) ([]byte, error) {
	return appendTop(dst, v, opts, true)
}

// DumpJSONable is AppendJSONable into a new slice.
func DumpJSONable(v any, opts ...DumpOption) ([]byte, error) {
	return AppendJSONable(nil, v, opts...)
}

// JSONable converts v into a value made of nil, bool, string, int64, *big.Int
// (integers beyond int64), float64, []any and map[string]any (FastAPI:
// fastapi.encoders.jsonable_encoder). It is AppendJSONable followed by a parse, so
// the two agree exactly; the key order of an object is lost (use AppendJSONable
// when the order of the written members matters) and NaN and Inf are errors,
// because a JSONResponse could not render them.
func JSONable(v any, opts ...DumpOption) (any, error) {
	b, err := AppendJSONable(nil, v, opts...)
	if err != nil {
		return nil, err
	}
	return jsonx.Parse(b)
}

func appendTop(dst []byte, v any, opts []DumpOption, jsonable bool) ([]byte, error) {
	if v == nil {
		return append(dst, "null"...), nil
	}
	rv := reflect.ValueOf(v)
	enc, err := dynamicEncoder(rv.Type())
	if err != nil {
		return dst, err
	}
	rv = addressable(rv)
	return run(dst, enc, rv, opts, jsonable)
}

func run(dst []byte, enc *encoder, rv reflect.Value, opts []DumpOption, jsonable bool) ([]byte, error) {
	st := newState(opts, jsonable)
	defer st.release()
	n := len(dst)
	out, err := enc.append(st, dst, rv, st.inc, st.exc)
	if err != nil {
		return dst[:n], err
	}
	return out, nil
}

// addressable returns v, or an addressable copy of it when it is a struct or an
// array: the members of an addressable struct can be handed to pointer-receiver
// methods (MarshalJSON, IsZero) and read without further copies.
func addressable(v reflect.Value) reflect.Value {
	if v.CanAddr() || (v.Kind() != reflect.Struct && v.Kind() != reflect.Array) {
		return v
	}
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	return c
}

// Encoder serializes values of one Go type T (pydantic: the serializer of a
// TypeAdapter[T]). It is built once, so a call does no type analysis, and is safe
// for concurrent use.
type Encoder[T any] struct {
	enc *encoder
}

// NewEncoder compiles the serializer of T. It reports types that cannot be
// serialized (channels, functions, a struct member without a JSON form).
func NewEncoder[T any]() (*Encoder[T], error) {
	t, err := Compile(reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	enc, err := encoders.Build(t)
	if err != nil {
		return nil, err
	}
	return &Encoder[T]{enc: enc}, nil
}

// Append appends the JSON of v in the way of AppendJSON. On error dst is returned
// unchanged.
func (e *Encoder[T]) Append(dst []byte, v T, opts ...DumpOption) ([]byte, error) {
	return run(dst, e.enc, reflect.ValueOf(&v).Elem(), opts, false)
}

// Dump is Append into a new slice.
func (e *Encoder[T]) Dump(v T, opts ...DumpOption) ([]byte, error) {
	return e.Append(nil, v, opts...)
}

// anyEntry is the cached result of building the encoder of a dynamic type.
type anyEntry struct {
	enc *encoder
	err error
}

var dynamic sync.Map // reflect.Type -> *anyEntry

// dynamicEncoder returns the encoder of the Go type of a value held in an
// interface. Types are compiled on first sight and cached, failures included.
func dynamicEncoder(t reflect.Type) (*encoder, error) {
	if e, ok := dynamic.Load(t); ok {
		en := e.(*anyEntry)
		return en.enc, en.err
	}
	en := &anyEntry{}
	if node, err := Compile(t); err != nil {
		en.err = &SerializationError{Err: err}
	} else if enc, err := encoders.Build(node); err != nil {
		en.err = &SerializationError{Err: err}
	} else {
		en.enc = enc
	}
	dynamic.Store(t, en)
	return en.enc, en.err
}

// append writes the value v, which has the encoder's Go type. inc and exc are the
// include and exclude sets that apply inside v (nil: no filtering).
func (e *encoder) append(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	switch e.op {
	case opBool:
		return strconv.AppendBool(dst, v.Bool()), nil
	case opInt:
		return strconv.AppendInt(dst, v.Int(), 10), nil
	case opUint:
		return strconv.AppendUint(dst, v.Uint(), 10), nil
	case opFloat:
		return appendFloat(dst, v.Float(), e.bits, st.pyFloat)
	case opString:
		return jsonx.AppendString(dst, v.String()), nil
	case opBytes:
		b := v.Bytes()
		if i := firstInvalidUTF8(b); i >= 0 {
			return dst, fmt.Errorf("invalid utf-8 sequence of 1 bytes from index %d", i)
		}
		return jsonx.AppendString(dst, string(b)), nil
	case opBytesBase64:
		return appendBytesJSON(dst, v.Bytes(), BytesBase64), nil
	case opBytesHex:
		return appendBytesJSON(dst, v.Bytes(), BytesHex), nil
	case opTime:
		return appendTimeISO(dst, *ptrOf[time.Time](v), st.inModel > 0 || !st.jsonable)
	case opDate:
		d := ptrOf[Date](v)
		if err := d.check(); err != nil {
			return dst, err
		}
		return jsonx.AppendString(dst, d.String()), nil
	case opTimeOfDay:
		t := ptrOf[TimeOfDay](v)
		if err := t.check(); err != nil {
			return dst, err
		}
		return jsonx.AppendString(dst, t.String()), nil
	case opDuration:
		d := time.Duration(v.Int())
		if st.outside() {
			return appendFloat(dst, durationSeconds(d), 64, true)
		}
		return appendDurationISO(dst, d), nil
	case opUUID:
		return jsonx.AppendString(dst, ptrOf[UUID](v).String()), nil
	case opIP:
		a := ptrOf[netip.Addr](v)
		if !a.IsValid() {
			return dst, errors.New("invalid IP address")
		}
		return jsonx.AppendString(dst, a.String()), nil
	case opPrefix:
		p := ptrOf[netip.Prefix](v)
		if !p.IsValid() {
			return dst, errors.New("invalid IP network")
		}
		return jsonx.AppendString(dst, p.String()), nil
	case opURL:
		return jsonx.AppendString(dst, ptrOf[url.URL](v).String()), nil
	case opText:
		b, err := hookOf[encoding.TextMarshaler](v).MarshalText()
		if err != nil {
			return dst, err
		}
		return jsonx.AppendString(dst, string(b)), nil
	case opJSON:
		b, err := hookOf[json.Marshaler](v).MarshalJSON()
		if err != nil {
			return dst, err
		}
		return appendCompact(dst, b)
	case opNumber:
		s := v.String()
		if s == "" {
			return append(dst, '0'), nil
		}
		if !validJSONNumber(s) {
			return dst, fmt.Errorf("invalid number literal %q", s)
		}
		return append(dst, s...), nil
	case opRaw:
		b := v.Bytes()
		if len(b) == 0 {
			return append(dst, "null"...), nil
		}
		return appendCompact(dst, b)
	case opAny:
		return e.appendAny(st, dst, v, inc, exc)
	case opPtr:
		if v.IsNil() {
			return append(dst, "null"...), nil
		}
		return e.elem.append(st, dst, v.Elem(), inc, exc)
	case opOpt:
		a, ok := optAccess(v)
		if !ok {
			a, _ = optAccess(addressable(v))
		}
		if !a.optHasValue() {
			return append(dst, "null"...), nil
		}
		return e.elem.append(st, dst, reflect.ValueOf(a.optValuePtr()).Elem(), inc, exc)
	case opSlice, opArray:
		return e.appendList(st, dst, v, inc, exc)
	case opSet:
		return e.appendSet(st, dst, v)
	case opMap:
		return e.appendMap(st, dst, v, inc, exc)
	case opStruct:
		return e.appendStruct(st, dst, v, inc, exc)
	case opUnion:
		return e.appendUnion(st, dst, v, inc, exc)
	case opObject:
		return appendObject(st, dst, ptrOf[Object](v), inc, exc)
	}
	return dst, fmt.Errorf("unknown encoder operation %d", e.op)
}

func firstInvalidUTF8(b []byte) int {
	for i := 0; i < len(b); {
		if b[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return -1
}

// ptrOf returns a pointer to the T held in v (a value of type T).
func ptrOf[T any](v reflect.Value) *T {
	if v.CanAddr() {
		return v.Addr().Interface().(*T)
	}
	x := v.Interface().(T)
	return &x
}

// hookOf returns v as the interface H, through the pointer when the method has a
// pointer receiver. A value that is not addressable is copied.
func hookOf[H any](v reflect.Value) H {
	if !v.CanAddr() {
		c := reflect.New(v.Type())
		c.Elem().Set(v)
		v = c.Elem()
	}
	return v.Addr().Interface().(H)
}

// appendCompact appends the JSON document b with insignificant whitespace removed
// and without HTML escaping, and fails when b is not valid JSON.
func appendCompact(dst, b []byte) ([]byte, error) {
	buf := bytes.NewBuffer(dst)
	if err := json.Compact(buf, b); err != nil {
		return dst, err
	}
	return buf.Bytes(), nil
}

// isNull reports whether the value is written as null: a nil pointer, an Opt that
// is unset or null, a nil any (pydantic: the field is None).
func (e *encoder) isNull(v reflect.Value) bool {
	switch e.op {
	case opPtr:
		return v.IsNil()
	case opOpt:
		a, ok := optAccess(v)
		return ok && !a.optHasValue()
	case opAny:
		if v.IsNil() {
			return true
		}
		r := v.Elem()
		return r.Kind() == reflect.Pointer && r.IsNil()
	}
	return false
}

// errEmptyUnion is the error of serializing a union that holds no member (the zero
// value): decoding never produces one, and there is nothing to write.
var errEmptyUnion = errors.New("the union holds no value")

// appendUnion writes the member a union holds with that member's own encoder. The
// member is picked by the held value's position, so no candidate is tried
// (pydantic's union serializer tries each member's type check; a Go union knows its
// member). include and exclude, exclude_none and the rest pass through: a union
// is not a level of the value.
func (e *encoder) appendUnion(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	var u unionValue
	if v.CanAddr() {
		u = v.Addr().Interface().(unionValue)
	} else {
		u = v.Interface().(unionValue)
	}
	i, held := u.unionGet()
	if i == 0 {
		return dst, errEmptyUnion
	}
	return e.members[i-1].append(st, dst, addressable(reflect.ValueOf(held)), inc, exc)
}

// appendObject writes an ordered object: the members in insertion order (a
// Python dict keeps it; a Go map has none), each value by the rules of its
// dynamic type, which are the rules of map[string]any in the same call (so
// jsonable_encoder converts a time.Time to isoformat() and a time.Duration to
// seconds in a result that is an Object). Include, exclude and exclude_none
// apply to the keys like those of a map.
func appendObject(st *encState, dst []byte, o *Object, inc, exc *pathSet) ([]byte, error) {
	if o == nil {
		return append(dst, "null"...), nil
	}
	if o.Len() == 0 {
		return append(dst, "{}"...), nil
	}
	st.depth++
	if st.depth > maxEncodeDepth {
		return dst, errCircular
	}
	first := true
	dst = append(dst, '{')
	for k, val := range o.All() {
		entryStart := len(dst)
		if !first {
			dst = append(dst, ',')
		}
		dst = jsonx.AppendString(dst, k)
		ci, ce, ok := st.entryFilter(inc, exc, k, true, st.jsonable && st.excludeNone && isNilAny(val))
		if !ok {
			dst = dst[:entryStart]
			continue
		}
		dst = append(dst, ':')
		var err error
		if dst, err = appendAnyValue(st, dst, val, ci, ce); err != nil {
			return dst, at(err, k)
		}
		first = false
	}
	st.depth--
	return append(dst, '}'), nil
}

func (e *encoder) appendAny(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	if v.IsNil() {
		return append(dst, "null"...), nil
	}
	rv := v.Elem()
	enc, err := dynamicEncoder(rv.Type())
	if err != nil {
		return dst, err
	}
	return enc.append(st, dst, addressable(rv), inc, exc)
}

func (e *encoder) appendList(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	st.depth++
	if st.depth > maxEncodeDepth {
		return dst, errCircular
	}
	n := v.Len()
	dst = append(dst, '[')
	nav := !st.outside() && (inc != nil || exc != nil)
	first := true
	for i := range n {
		ci, ce := inc, exc
		if nav {
			var ok bool
			if ci, ce, ok = element(inc, exc, i); !ok {
				continue
			}
		}
		if !first {
			dst = append(dst, ',')
		}
		first = false
		var err error
		if dst, err = e.elem.append(st, dst, v.Index(i), ci, ce); err != nil {
			return dst, at(err, i)
		}
	}
	st.depth--
	return append(dst, ']'), nil
}

var errCircular = fmt.Errorf("circular reference, or nesting deeper than %d levels", maxEncodeDepth)

// fieldValue returns the value of a struct member, following embedded pointers.
// ok is false when an embedded pointer on the way is nil.
func fieldValue(v reflect.Value, idx []int) (reflect.Value, bool) {
	if len(idx) == 1 {
		return v.Field(idx[0]), true
	}
	for i, x := range idx {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}, false
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, true
}

func (e *encoder) appendStruct(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	st.depth++
	if st.depth > maxEncodeDepth {
		return dst, errCircular
	}
	st.inModel++
	dst = append(dst, '{')
	first := true
	for i := range e.fields {
		f := &e.fields[i]
		fv, ok := fieldValue(v, f.idx)
		if !ok {
			continue
		}
		if st.forValidation {
			if f.enc.op == opOpt && f.enc.isUnset(fv) {
				continue
			}
		} else if f.omitZero && f.isZero(fv) || f.omitEmpty && isEmptyValue(fv) {
			continue
		}
		name, key, sa := f.name, f.key, f.sa
		if st.noAlias {
			name, key, sa = f.pyName, f.pyKey, f.pySa
		}
		if sa && st.jsonable {
			continue
		}
		ci, ce, ok := member(inc, exc, name)
		if !ok {
			continue
		}
		if st.excludeUnset && f.enc.op == opOpt && f.enc.isUnset(fv) {
			continue
		}
		if f.def == defValue && f.enc.op == opOpt && f.enc.isPlainUnset(fv) {
			// pydantic: a member that was not given has its default, which a Go
			// value built by hand does not hold: Item{Name: Some("x")} dumps the
			// tax and tags of Item(name="x")
			fv = f.defVal
		}
		if st.excludeNone && f.enc.isNull(fv) {
			continue
		}
		if st.excludeDefaults && f.def == defNull && f.enc.isNull(fv) {
			continue
		}
		mark := len(dst)
		if !first {
			dst = append(dst, ',')
		}
		dst = append(dst, key...)
		valStart := len(dst)
		var err error
		switch {
		case f.quoted:
			dst, err = f.appendQuoted(st, dst, fv, ci, ce)
		case f.ctxOf:
			dst, err = appendErrorCtx(st, dst, v, fv)
		default:
			dst, err = f.enc.append(st, dst, fv, ci, ce)
		}
		if err != nil {
			return dst, at(err, name)
		}
		if st.excludeDefaults && f.def == defValue {
			// An encode that fails leaves the counters and the span stack as the
			// failure found them: put them back, and treat the default as unequal.
			snap := st.snapshot()
			def, derr := f.enc.append(st, nil, f.defVal, ci, ce)
			if derr != nil {
				st.restore(snap)
			} else if bytes.Equal(dst[valStart:], def) {
				dst = dst[:mark]
				continue
			}
		}
		first = false
	}
	st.inModel--
	st.depth--
	return append(dst, '}'), nil
}

// appendErrorCtx writes the ctx of an ErrorDetail (v is the ErrorDetail, ctx its Ctx
// member): the keys that pydantic puts in the ctx of the error's type come first in
// its declaration order (ErrorCtxKeys; json.dumps writes a dict in insertion order),
// then any other key, sorted.
func appendErrorCtx(st *encState, dst []byte, v, ctx reflect.Value) ([]byte, error) {
	m, _ := ctx.Interface().(map[string]any)
	if len(m) == 0 {
		return append(dst, "{}"...), nil
	}
	order := ErrorCtxKeys(v.FieldByName("Type").String())
	keys := make([]string, 0, len(m))
	for _, k := range order {
		if _, ok := m[k]; ok {
			keys = append(keys, k)
		}
	}
	if len(keys) < len(m) {
		var rest []string
		for k := range m {
			if !slices.Contains(keys, k) {
				rest = append(rest, k)
			}
		}
		slices.Sort(rest)
		keys = append(keys, rest...)
	}
	dst = append(dst, '{')
	for i, k := range keys {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = jsonx.AppendString(dst, k)
		dst = append(dst, ':')
		var err error
		if dst, err = appendAnyValue(st, dst, m[k], nil, nil); err != nil {
			return dst, at(err, k)
		}
	}
	return append(dst, '}'), nil
}

// appendQuoted writes a number, bool or string member as a JSON string (the
// `string` option of the json tag).
func (f *encField) appendQuoted(st *encState, dst []byte, fv reflect.Value, ci, ce *pathSet) ([]byte, error) {
	if f.enc.op == opString {
		return jsonx.AppendString(dst, string(jsonx.AppendString(nil, fv.String()))), nil
	}
	dst = append(dst, '"')
	dst, err := f.enc.append(st, dst, fv, ci, ce)
	if err != nil {
		return dst, err
	}
	return append(dst, '"'), nil
}

func (f *encField) isZero(v reflect.Value) bool {
	if f.zeroer {
		if v.Kind() == reflect.Pointer && v.IsNil() {
			return true
		}
		return hookOf[zeroer](v).IsZero()
	}
	return v.IsZero()
}

func (e *encoder) isUnset(v reflect.Value) bool {
	a, ok := optAccess(v)
	if !ok {
		return false
	}
	st := a.optStateOf()
	return st == optUnset || st == optDefault
}

// isPlainUnset reports whether the Opt is unset and holds no default.
func (e *encoder) isPlainUnset(v reflect.Value) bool {
	a, ok := optAccess(v)
	return ok && a.optStateOf() == optUnset
}

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	}
	return false
}

// mapSpan locates one written entry of a map, to sort the entries by key.
type mapSpan struct {
	start, keyEnd, end int // the entry is dst[start:end]; its key is dst[start:keyEnd]
	i                  int64
	u                  uint64
	f                  float64
	raw                string // the key of a string-keyed map, before escaping
}

// entryFilter decides whether the entry of a map with the given key is written
// (include / exclude, jsonable_encoder's "_sa" rule and exclude_none) and which
// sets apply inside its value. null says the value is null.
func (st *encState) entryFilter(inc, exc *pathSet, name string, stringKey, null bool) (ci, ce *pathSet, ok bool) {
	ci, ce = inc, exc
	switch {
	case st.outside():
		// jsonable_encoder: include / exclude name the keys of this dict only.
		if (inc != nil && inc.kids[name] == nil) || (exc != nil && exc.kids[name] != nil) {
			return nil, nil, false
		}
		ci, ce = nil, nil
	case inc != nil || exc != nil:
		if ci, ce, ok = member(inc, exc, name); !ok {
			return nil, nil, false
		}
	}
	if st.jsonable {
		// jsonable_encoder drops "_sa" keys and, with exclude_none, null values of
		// every dict it reaches (a model's dump is recursed into as a dict).
		if (stringKey && strings.HasPrefix(name, "_sa")) || (st.excludeNone && null) {
			return nil, nil, false
		}
	}
	return ci, ce, true
}

func (e *encoder) appendMap(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	if v.Len() == 0 {
		return append(dst, "{}"...), nil
	}
	st.depth++
	if st.depth > maxEncodeDepth {
		return dst, errCircular
	}
	var err error
	// map[string]string and map[string]any are ranged over directly, which spares
	// the reflect iterator.
	switch e.goType {
	case typeMapStringString:
		dst, err = appendStringMap(e, st, dst, v.Interface().(map[string]string), inc, exc,
			func(string) bool { return false }, appendStringValue)
	case typeMapStringAny:
		dst, err = appendStringMap(e, st, dst, v.Interface().(map[string]any), inc, exc, isNilAny, appendAnyValue)
	default:
		dst, err = e.appendReflectMap(st, dst, v, inc, exc)
	}
	st.depth--
	return dst, err
}

var (
	typeMapStringString = reflect.TypeFor[map[string]string]()
	typeMapStringAny    = reflect.TypeFor[map[string]any]()
)

func appendStringValue(_ *encState, dst []byte, s string, _, _ *pathSet) ([]byte, error) {
	return jsonx.AppendString(dst, s), nil
}

func appendAnyValue(st *encState, dst []byte, v any, inc, exc *pathSet) ([]byte, error) {
	if v == nil {
		return append(dst, "null"...), nil
	}
	rv := reflect.ValueOf(v)
	enc, err := dynamicEncoder(rv.Type())
	if err != nil {
		return dst, err
	}
	return enc.append(st, dst, addressable(rv), inc, exc)
}

func isNilAny(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// appendStringMap writes a map with string keys, the entries sorted by key.
func appendStringMap[V any](e *encoder, st *encState, dst []byte, m map[string]V, inc, exc *pathSet,
	isNull func(V) bool, write func(*encState, []byte, V, *pathSet, *pathSet) ([]byte, error)) ([]byte, error) {
	spanBase := len(st.spans)
	bodyStart := len(dst) + 1
	dst = append(dst, '{')
	for k, val := range m {
		entryStart := len(dst)
		if len(st.spans) > spanBase {
			dst = append(dst, ',')
		}
		sp := mapSpan{start: len(dst), raw: k}
		dst = jsonx.AppendString(dst, k)
		sp.keyEnd = len(dst)
		ci, ce, ok := st.entryFilter(inc, exc, k, true, st.jsonable && st.excludeNone && isNull(val))
		if !ok {
			dst = dst[:entryStart]
			continue
		}
		dst = append(dst, ':')
		var err error
		if dst, err = write(st, dst, val, ci, ce); err != nil {
			return dst, at(err, k)
		}
		sp.end = len(dst)
		st.spans = append(st.spans, sp)
	}
	if entries := st.spans[spanBase:]; len(entries) > 1 {
		dst = e.sortEntries(st, dst, bodyStart, entries)
	}
	st.spans = st.spans[:spanBase]
	return append(dst, '}'), nil
}

// appendReflectMap writes a map of any key and value type.
func (e *encoder) appendReflectMap(st *encState, dst []byte, v reflect.Value, inc, exc *pathSet) ([]byte, error) {
	needName := inc != nil || exc != nil || st.jsonable
	stringKey := e.key.op == opString
	kv := reflect.New(e.goType.Key()).Elem()
	ev := reflect.New(e.goType.Elem()).Elem()
	spanBase := len(st.spans)
	bodyStart := len(dst) + 1
	dst = append(dst, '{')
	for it := v.MapRange(); it.Next(); {
		kv.SetIterKey(it)
		ev.SetIterValue(it)
		entryStart := len(dst)
		if len(st.spans) > spanBase {
			dst = append(dst, ',')
		}
		keyStart := len(dst)
		var sp mapSpan
		var err error
		if dst, sp, err = e.appendKey(st, dst, kv); err != nil {
			return dst, at(err, keyName(e, kv, dst[keyStart:]))
		}
		sp.start = keyStart
		var name string
		if needName {
			name = keyName(e, kv, dst[keyStart:sp.keyEnd])
		}
		ci, ce, ok := st.entryFilter(inc, exc, name, stringKey, st.jsonable && st.excludeNone && e.elem.isNull(ev))
		if !ok {
			dst = dst[:entryStart]
			continue
		}
		dst = append(dst, ':')
		if dst, err = e.elem.append(st, dst, ev, ci, ce); err != nil {
			return dst, at(err, keyName(e, kv, dst[keyStart:sp.keyEnd]))
		}
		sp.end = len(dst)
		st.spans = append(st.spans, sp)
	}
	if entries := st.spans[spanBase:]; len(entries) > 1 {
		dst = e.sortEntries(st, dst, bodyStart, entries)
	}
	st.spans = st.spans[:spanBase]
	return append(dst, '}'), nil
}

// keyName is the text a map key is matched by include / exclude and the "_sa"
// rule with: the string itself, or the written text of other key types.
func keyName(e *encoder, kv reflect.Value, written []byte) string {
	if e.key.op == opString {
		return kv.String()
	}
	if len(written) >= 2 && written[0] == '"' {
		written = written[1 : len(written)-1]
	}
	return string(written)
}

// sortEntries rewrites the entries of a map in key order. The entries are
// contiguous in dst, separated by commas, starting at bodyStart.
func (e *encoder) sortEntries(st *encState, dst []byte, bodyStart int, entries []mapSpan) []byte {
	cmp := func(a, b *mapSpan) int {
		switch e.keyClass {
		case keyInt, keyBool:
			return compareOrdered(a.i, b.i)
		case keyUint:
			return compareOrdered(a.u, b.u)
		case keyFloat:
			return compareOrdered(a.f, b.f)
		}
		if e.key.op == opString {
			// Distinct keys can be written alike (invalid UTF-8 becomes U+FFFD); the
			// raw key keeps the order, and with it the output, deterministic.
			return strings.Compare(a.raw, b.raw)
		}
		if c := bytes.Compare(unquoted(dst[a.start:a.keyEnd]), unquoted(dst[b.start:b.keyEnd])); c != 0 {
			return c
		}
		return compareOrdered(a.i, b.i)
	}
	if slices.IsSortedFunc(entries, func(a, b mapSpan) int { return cmp(&a, &b) }) {
		return dst
	}
	slices.SortFunc(entries, func(a, b mapSpan) int { return cmp(&a, &b) })
	tmp := st.scratch[:0]
	for i := range entries {
		if i > 0 {
			tmp = append(tmp, ',')
		}
		tmp = append(tmp, dst[entries[i].start:entries[i].end]...)
	}
	dst = append(dst[:bodyStart], tmp...)
	st.scratch = tmp[:0]
	return dst
}

// unquoted returns a written key without its quotes, so that a key that is a
// prefix of another sorts first whatever character follows it.
func unquoted(k []byte) []byte {
	if len(k) >= 2 && k[0] == '"' {
		return k[1 : len(k)-1]
	}
	return k
}

func compareOrdered[T int64 | uint64 | float64](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// appendKey writes a map key as a JSON string and records what the entries are
// sorted by. Numbers and bools are quoted; floats are written as repr() writes
// them whatever the output mode; other types are written as they are as values
// (a time, a UUID ...) and quoted when that gives a number.
func (e *encoder) appendKey(st *encState, dst []byte, kv reflect.Value) ([]byte, mapSpan, error) {
	var sp mapSpan
	k := e.key
	switch k.op {
	case opString:
		sp.raw = kv.String()
		dst = jsonx.AppendString(dst, sp.raw)
	case opInt:
		sp.i = kv.Int()
		dst = append(dst, '"')
		dst = strconv.AppendInt(dst, sp.i, 10)
		dst = append(dst, '"')
	case opUint:
		sp.u = kv.Uint()
		dst = append(dst, '"')
		dst = strconv.AppendUint(dst, sp.u, 10)
		dst = append(dst, '"')
	case opBool:
		if kv.Bool() {
			sp.i = 1
		}
		dst = append(dst, '"')
		dst = strconv.AppendBool(dst, sp.i == 1)
		dst = append(dst, '"')
	case opFloat:
		sp.f = kv.Float()
		var err error
		dst = append(dst, '"')
		if dst, err = appendFloat(dst, sp.f, k.bits, true); err != nil {
			return dst, sp, err
		}
		dst = append(dst, '"')
	default:
		start := len(dst)
		var err error
		if dst, err = k.append(st, dst, kv, nil, nil); err != nil {
			return dst, sp, err
		}
		switch k.op { // keys that are written alike are told apart by their value
		case opDuration:
			sp.i = kv.Int()
		case opTime:
			sp.i = ptrOf[time.Time](kv).UnixNano()
		}
		if dst[start] != '"' {
			dst = append(dst, 0)
			copy(dst[start+1:], dst[start:])
			dst[start] = '"'
			dst = append(dst, '"')
		}
	}
	sp.keyEnd = len(dst)
	return dst, sp, nil
}
