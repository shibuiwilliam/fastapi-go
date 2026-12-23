package jsonx

import (
	"bytes"
	"encoding/json"
	"sync"
)

// Codec is the JSON encoding abstraction used across the framework. The rest
// of the code base never calls encoding/json directly, so the implementation
// can be replaced in one place.
//
// Implementations must be safe for concurrent use. Marshal and AppendMarshal
// follow Starlette's JSONResponse (json.dumps with ensure_ascii=False,
// allow_nan=False and compact separators): compact output, no HTML escaping,
// raw U+2028 / U+2029 and an error for NaN / Infinity.
//
// Number formatting is NOT Python's. Typed Go values (structs, maps, slices of
// float64) are formatted by encoding/json, so float64(1) is written as 1, not
// 1.0. Only floats stored inside an [Object] and [AppendPyFloat] use the Python
// repr format. Which format typed model output needs is decided by the schema
// serializer (P1-08), which may format floats itself before calling the codec.
type Codec interface {
	// Marshal returns the JSON encoding of v (Python json.dumps with
	// ensure_ascii=False, allow_nan=False, separators=(",", ":")). The result
	// is owned by the caller.
	Marshal(v any) ([]byte, error)
	// AppendMarshal appends the JSON encoding of v to dst. On error dst is
	// returned unchanged.
	AppendMarshal(dst []byte, v any) ([]byte, error)
	// Unmarshal decodes JSON data into v (typed decoding, Go semantics). To
	// decode into untyped values with Python json.loads semantics and error
	// positions use [Parse].
	Unmarshal(data []byte, v any) error
}

// Default returns the default [Codec], implemented on encoding/json.
func Default() Codec { return stdCodec{} }

// Marshal encodes v with the [Default] codec. See [Codec.Marshal].
func Marshal(v any) ([]byte, error) { return stdCodec{}.Marshal(v) }

// AppendMarshal encodes v onto dst with the [Default] codec. See [Codec.AppendMarshal].
func AppendMarshal(dst []byte, v any) ([]byte, error) { return stdCodec{}.AppendMarshal(dst, v) }

// Unmarshal decodes data into v with the [Default] codec. See [Codec.Unmarshal].
func Unmarshal(data []byte, v any) error { return stdCodec{}.Unmarshal(data, v) }

// MarshalOmitNull encodes v like [Marshal] and then removes every object
// member whose value is null, recursively. Array elements are kept, so
// [null,{"a":null}] becomes [null,{}]. This is jsonable_encoder(exclude_none=True)
// applied to the JSON value; FastAPI uses it to build the OpenAPI document.
func MarshalOmitNull(v any) ([]byte, error) {
	b, err := Marshal(v)
	if err != nil {
		return nil, err
	}
	return StripNulls(b)
}

type stdCodec struct{}

// maxPooledEncoder bounds the buffer size kept in the pool.
const maxPooledEncoder = 64 << 10

type encoder struct {
	buf bytes.Buffer
	enc *json.Encoder
}

var encoderPool = sync.Pool{New: func() any {
	e := new(encoder)
	e.enc = json.NewEncoder(&e.buf)
	e.enc.SetEscapeHTML(false)
	return e
}}

// encode runs the encoder and returns the encoded bytes without the trailing
// newline. The slice is only valid until release is called.
func (stdCodec) encode(v any) (*encoder, []byte, error) {
	e := encoderPool.Get().(*encoder)
	e.buf.Reset()
	if err := e.enc.Encode(v); err != nil {
		release(e)
		return nil, nil, err
	}
	b := e.buf.Bytes()
	return e, b[:len(b)-1], nil
}

func release(e *encoder) {
	if e.buf.Cap() <= maxPooledEncoder {
		encoderPool.Put(e)
	}
}

func (c stdCodec) Marshal(v any) ([]byte, error) {
	e, b, err := c.encode(v)
	if err != nil {
		return nil, err
	}
	out := appendRawSeparators(make([]byte, 0, len(b)), b)
	release(e)
	return out, nil
}

func (c stdCodec) AppendMarshal(dst []byte, v any) ([]byte, error) {
	e, b, err := c.encode(v)
	if err != nil {
		return dst, err
	}
	dst = appendRawSeparators(dst, b)
	release(e)
	return dst, nil
}

func (stdCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

var (
	esc2028 = []byte(`\u2028`)
	esc2029 = []byte(`\u2029`)
	raw2028 = []byte("\u2028")
	raw2029 = []byte("\u2029")
	escPfx  = []byte(`\u202`)
)

// appendRawSeparators appends b to dst, replacing the \u2028 and \u2029
// escapes that encoding/json always emits with the raw characters, which is
// what Python's json.dumps(ensure_ascii=False) writes. Only escapes produced
// by the encoder are touched: an escaped backslash ("\\u2028") is skipped.
func appendRawSeparators(dst, b []byte) []byte {
	if !bytes.Contains(b, escPfx) {
		return append(dst, b...)
	}
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		if i+6 <= len(b) {
			switch {
			case bytes.Equal(b[i:i+6], esc2028):
				dst = append(dst, b[start:i]...)
				dst = append(dst, raw2028...)
				i += 5
				start = i + 1
				continue
			case bytes.Equal(b[i:i+6], esc2029):
				dst = append(dst, b[start:i]...)
				dst = append(dst, raw2029...)
				i += 5
				start = i + 1
				continue
			}
		}
		i++ // skip the escaped character
	}
	return append(dst, b[start:]...)
}
