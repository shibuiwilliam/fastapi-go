package jsonx

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"unicode/utf8"
)

// MaxDepth is the maximum nesting depth of arrays and objects accepted by the
// decoder. Deeper input fails with [ErrMaxDepth] (CPython raises RecursionError
// at a similar point, which FastAPI turns into a 400 response).
const MaxDepth = 10000

// ErrMaxDepth is returned when the input nests deeper than [MaxDepth].
var ErrMaxDepth = errors.New("jsonx: maximum recursion depth exceeded")

// MaxIntDigits is the largest number of decimal digits an integer literal may
// have. CPython 3.11+ refuses longer ones (sys.get_int_max_str_digits(), 4300
// by default) with ValueError, which FastAPI reports as a 400 response.
const MaxIntDigits = 4300

// ErrIntTooLarge is returned for an integer literal with more than
// [MaxIntDigits] digits (CPython: "Exceeds the limit (4300 digits) for integer
// string conversion"). It is not a *[SyntaxError]: map it to FastAPI's 400
// "There was an error parsing the body". The check counts digits before any
// big-integer conversion, so oversized input is rejected in linear time.
// Floats are not affected: 1e400 is still +Inf.
var ErrIntTooLarge = errors.New("jsonx: exceeds the limit (4300 digits) for integer string conversion")

// SyntaxError describes malformed JSON with the same message and position
// that CPython's json.JSONDecodeError carries. FastAPI reports them in its
// json_invalid error as {"loc": ["body", Pos], "ctx": {"error": Msg}}.
type SyntaxError struct {
	// Msg is the bare message, e.g. "Expecting value" (JSONDecodeError.msg).
	Msg string
	// Pos is the zero-based position in characters (Unicode code points),
	// not bytes (JSONDecodeError.pos).
	Pos int
	// Line is the one-based line number (JSONDecodeError.lineno).
	Line int
	// Col is the one-based column in characters (JSONDecodeError.colno).
	Col int
}

// Error formats like str(JSONDecodeError): "Expecting value: line 1 column 1 (char 0)".
func (e *SyntaxError) Error() string {
	return fmt.Sprintf("%s: line %d column %d (char %d)", e.Msg, e.Line, e.Col, e.Pos)
}

// UnicodeError reports input that is not valid UTF-8. Python's json.loads
// raises UnicodeDecodeError for such bytes, which FastAPI maps to a 400
// "There was an error parsing the body" response rather than a 422.
type UnicodeError struct {
	// Offset is the byte offset of the first invalid byte.
	Offset int
}

// Error implements error.
func (e *UnicodeError) Error() string {
	return fmt.Sprintf("jsonx: input is not valid UTF-8 (invalid byte at offset %d)", e.Offset)
}

// Parse decodes one JSON document with the semantics of Python's json.loads
// (CPython 3.13, strict mode), which is what FastAPI uses for request bodies.
//
// The result contains nil, bool, string, int64, *big.Int (integers outside the
// int64 range, Python ints are unbounded), float64, []any and map[string]any.
// Duplicate keys keep the last value. A leading UTF-8 BOM is skipped, as
// json.loads does for bytes. Differences from CPython:
//
//   - NaN, Infinity and -Infinity are rejected with "Expecting value" instead
//     of being accepted (decision D-027 D3).
//   - Numbers such as 1e400 become +/-Inf, like CPython. Integer literals
//     with more than [MaxIntDigits] digits fail with [ErrIntTooLarge], as in
//     CPython 3.11+.
//   - Lone surrogate escapes (\ud800) become U+FFFD because Go strings cannot
//     hold them.
//   - CPython decodes bytes with surrogatepass, so UTF-8 encoded surrogates
//     (ED A0 80) are accepted; here they are invalid UTF-8 and give a
//     *[UnicodeError].
//   - UTF-16 / UTF-32 encoded input is not detected; only UTF-8 is accepted.
//
// Errors are *[SyntaxError] (positions in characters), *[UnicodeError],
// [ErrIntTooLarge] or [ErrMaxDepth].
func Parse(data []byte) (any, error) { return parse(data, false, false) }

// ParseOrdered is like [Parse] but returns objects as *[Object], which keeps
// the key order of the input (a Python dict does the same). A repeated key
// keeps its first position and the last value.
func ParseOrdered(data []byte) (any, error) { return parse(data, true, false) }

// Valid checks that data is one well-formed JSON document using the rules and
// errors of [Parse], without building the value.
func Valid(data []byte) error {
	_, err := parse(data, false, true)
	return err
}

var bom = []byte{0xEF, 0xBB, 0xBF}

func newParser(data []byte, ordered, skip bool) (*parser, error) {
	data = bytes.TrimPrefix(data, bom)
	if !utf8.Valid(data) {
		off := 0
		for off < len(data) {
			r, size := utf8.DecodeRune(data[off:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			off += size
		}
		return nil, &UnicodeError{Offset: off}
	}
	return &parser{data: data, ordered: ordered, skip: skip}, nil
}

func parse(data []byte, ordered, skip bool) (any, error) {
	p, err := newParser(data, ordered, skip)
	if err != nil {
		return nil, err
	}
	p.skipWS()
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.pos != len(p.data) {
		return nil, p.fail("Extra data", p.pos)
	}
	return v, nil
}

type parser struct {
	data    []byte
	pos     int
	ordered bool // build *Object instead of map[string]any
	skip    bool // validate only, do not build values

	members []member // scratch stack used by StripNulls
}

// fail builds a SyntaxError for the byte offset off.
func (p *parser) fail(msg string, off int) error {
	pos := utf8.RuneCount(p.data[:off])
	line := bytes.Count(p.data[:off], []byte{'\n'}) + 1
	col := pos + 1
	if nl := bytes.LastIndexByte(p.data[:off], '\n'); nl >= 0 {
		col = pos - utf8.RuneCount(p.data[:nl])
	}
	return &SyntaxError{Msg: msg, Pos: pos, Line: line, Col: col}
}

func (p *parser) skipWS() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

const (
	msgValue     = "Expecting value"
	msgKey       = "Expecting property name enclosed in double quotes"
	msgColon     = "Expecting ':' delimiter"
	msgComma     = "Expecting ',' delimiter"
	msgTrailObj  = "Illegal trailing comma before end of object"
	msgTrailArr  = "Illegal trailing comma before end of array"
	msgUnterm    = "Unterminated string starting at"
	msgControl   = "Invalid control character at"
	msgEscape    = "Invalid \\escape"
	msgUnicodeEs = "Invalid \\uXXXX escape"
)

func (p *parser) value(depth int) (any, error) {
	if p.pos >= len(p.data) {
		return nil, p.fail(msgValue, p.pos)
	}
	switch c := p.data[p.pos]; {
	case c == '"':
		return p.str()
	case c == '{':
		return p.object(depth)
	case c == '[':
		return p.array(depth)
	case c == 'n':
		if bytes.HasPrefix(p.data[p.pos:], []byte("null")) {
			p.pos += 4
			return nil, nil
		}
	case c == 't':
		if bytes.HasPrefix(p.data[p.pos:], []byte("true")) {
			p.pos += 4
			return true, nil
		}
	case c == 'f':
		if bytes.HasPrefix(p.data[p.pos:], []byte("false")) {
			p.pos += 5
			return false, nil
		}
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	}
	// Includes NaN / Infinity / -Infinity (decision D-027 D3).
	return nil, p.fail(msgValue, p.pos)
}

func (p *parser) object(depth int) (any, error) {
	depth++
	if depth > MaxDepth {
		return nil, ErrMaxDepth
	}
	var (
		obj *Object
		m   map[string]any
	)
	if !p.skip {
		if p.ordered {
			obj = &Object{}
		} else {
			m = map[string]any{}
		}
	}
	data := p.data
	p.pos++ // {
	p.skipWS()
	if p.pos >= len(data) || data[p.pos] != '}' {
		for {
			if p.pos >= len(data) || data[p.pos] != '"' {
				return nil, p.fail(msgKey, p.pos)
			}
			k, err := p.strString()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if p.pos >= len(data) || data[p.pos] != ':' {
				return nil, p.fail(msgColon, p.pos)
			}
			p.pos++
			p.skipWS()
			val, err := p.value(depth)
			if err != nil {
				return nil, err
			}
			if !p.skip {
				if p.ordered {
					obj.Set(k, val)
				} else {
					m[k] = val
				}
			}
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == '}' {
				break
			}
			if p.pos >= len(data) || data[p.pos] != ',' {
				return nil, p.fail(msgComma, p.pos)
			}
			comma := p.pos
			p.pos++
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == '}' {
				return nil, p.fail(msgTrailObj, comma)
			}
		}
	}
	p.pos++ // }
	switch {
	case p.skip:
		return nil, nil
	case p.ordered:
		return obj, nil
	}
	return m, nil
}

func (p *parser) array(depth int) (any, error) {
	depth++
	if depth > MaxDepth {
		return nil, ErrMaxDepth
	}
	var arr []any
	if !p.skip {
		arr = []any{}
	}
	data := p.data
	p.pos++ // [
	p.skipWS()
	if p.pos >= len(data) || data[p.pos] != ']' {
		for {
			val, err := p.value(depth)
			if err != nil {
				return nil, err
			}
			if !p.skip {
				arr = append(arr, val)
			}
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == ']' {
				break
			}
			if p.pos >= len(data) || data[p.pos] != ',' {
				return nil, p.fail(msgComma, p.pos)
			}
			comma := p.pos
			p.pos++
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == ']' {
				return nil, p.fail(msgTrailArr, comma)
			}
		}
	}
	p.pos++ // ]
	if p.skip {
		return nil, nil
	}
	return arr, nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// number scans the JSON number grammar the way CPython's scanner does: a
// trailing "." or exponent without digits is not part of the number.
func (p *parser) number() (any, error) {
	start, intEnd, end, isFloat, err := p.scanNumber()
	if err != nil {
		return nil, err
	}
	if p.skip {
		return nil, nil
	}
	data := p.data
	if isFloat {
		f, _ := strconv.ParseFloat(string(data[start:end]), 64) // range errors yield +/-Inf like CPython
		return f, nil
	}
	return parseInt(data[start:intEnd]), nil
}

// scanNumber scans the number at p.pos and moves p.pos behind it. The literal is
// data[start:end]; an integer's digits end at intEnd (the same as end for an
// integer); isFloat says that it has a fraction or an exponent.
func (p *parser) scanNumber() (start, intEnd, end int, isFloat bool, err error) {
	data := p.data
	start = p.pos
	i := start
	if data[i] == '-' {
		i++
	}
	switch {
	case i < len(data) && data[i] >= '1' && data[i] <= '9':
		for i < len(data) && isDigit(data[i]) {
			i++
		}
	case i < len(data) && data[i] == '0':
		i++
	default:
		return 0, 0, 0, false, p.fail(msgValue, start)
	}
	intEnd = i
	if i+1 < len(data) && data[i] == '.' && isDigit(data[i+1]) {
		i += 2
		for i < len(data) && isDigit(data[i]) {
			i++
		}
		isFloat = true
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		j := i + 1
		if j < len(data) && (data[j] == '+' || data[j] == '-') {
			j++
		}
		if j < len(data) && isDigit(data[j]) {
			for j < len(data) && isDigit(data[j]) {
				j++
			}
			i = j
			isFloat = true
		}
	}
	p.pos = i
	if !isFloat {
		digits := intEnd - start
		if data[start] == '-' {
			digits--
		}
		if digits > MaxIntDigits {
			return 0, 0, 0, false, ErrIntTooLarge
		}
	}
	return start, intEnd, i, isFloat, nil
}

// parseInt converts a validated integer literal. Python ints are unbounded, so
// values outside int64 become *big.Int.
func parseInt(b []byte) any {
	neg := b[0] == '-'
	digits := b
	if neg {
		digits = b[1:]
	}
	if len(digits) <= 18 {
		var n int64
		for _, c := range digits {
			n = n*10 + int64(c-'0')
		}
		if neg {
			n = -n
		}
		return n
	}
	if n, err := strconv.ParseInt(string(b), 10, 64); err == nil {
		return n
	}
	bi, _ := new(big.Int).SetString(string(b), 10)
	return bi
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// hex4 decodes four hex digits at b[i:i+4]; ok is false if they are missing or invalid.
func hex4(b []byte, i int) (r rune, ok bool) {
	if i+4 > len(b) {
		return 0, false
	}
	for _, c := range b[i : i+4] {
		v := hexVal(c)
		if v < 0 {
			return 0, false
		}
		r = r<<4 | rune(v)
	}
	return r, true
}

// hasRunes reports whether b holds at least n code points.
func hasRunes(b []byte, n int) bool {
	for range n {
		if len(b) == 0 {
			return false
		}
		_, size := utf8.DecodeRune(b)
		b = b[size:]
	}
	return true
}

// str is strString for a value: the string boxed, or nil in skip mode.
func (p *parser) str() (any, error) {
	s, err := p.strString()
	if err != nil || p.skip {
		return nil, err
	}
	return s, nil
}

// strString scans a string literal at p.pos (which must be the opening quote) and
// returns it (empty in skip mode). Error rules follow CPython's
// scanstring_unicode.
func (p *parser) strString() (string, error) {
	data := p.data
	begin := p.pos
	p.pos++
	start := p.pos
	i, err := p.scanPlain(start, begin)
	if err != nil {
		return "", err
	}
	if data[i] == '"' {
		p.pos = i + 1
		if p.skip {
			return "", nil
		}
		return string(data[start:i]), nil
	}
	var buf []byte
	if !p.skip {
		buf = append(buf, data[start:i]...)
	}
	for data[i] != '"' { // data[i] == '\\' here
		i++
		if i >= len(data) {
			return "", p.fail(msgUnterm, begin)
		}
		switch e := data[i]; e {
		case '"', '\\', '/':
			buf = append(buf, e)
			i++
		case 'b':
			buf = append(buf, '\b')
			i++
		case 'f':
			buf = append(buf, '\f')
			i++
		case 'n':
			buf = append(buf, '\n')
			i++
		case 'r':
			buf = append(buf, '\r')
			i++
		case 't':
			buf = append(buf, '\t')
			i++
		case 'u':
			u := i // offset of the 'u'
			if !hasRunes(data[u+1:], 5) {
				return "", p.fail(msgUnicodeEs, u) // CPython: end >= len
			}
			r, ok := hex4(data, u+1)
			if !ok {
				return "", p.fail(msgUnicodeEs, u)
			}
			i = u + 5
			if r >= 0xD800 && r <= 0xDBFF && i+6 < len(data) && data[i] == '\\' && data[i+1] == 'u' {
				r2, ok := hex4(data, i+2)
				if !ok {
					return "", p.fail(msgUnicodeEs, i+1)
				}
				if r2 >= 0xDC00 && r2 <= 0xDFFF {
					r = 0x10000 + (r-0xD800)<<10 + (r2 - 0xDC00)
					i += 6
				}
			}
			if r >= 0xD800 && r <= 0xDFFF {
				r = utf8.RuneError // Go strings cannot hold lone surrogates
			}
			buf = utf8.AppendRune(buf, r)
		default:
			return "", p.fail(msgEscape, i-1)
		}
		s := i
		if i, err = p.scanPlain(s, begin); err != nil {
			return "", err
		}
		if !p.skip {
			buf = append(buf, data[s:i]...)
		}
	}
	p.pos = i + 1
	if p.skip {
		return "", nil
	}
	return string(buf), nil
}

// scanPlain advances from i over ordinary string characters and returns the
// index of the next quote or backslash.
func (p *parser) scanPlain(i, begin int) (int, error) {
	data := p.data
	for i < len(data) {
		c := data[i]
		if c == '"' || c == '\\' {
			return i, nil
		}
		if c < 0x20 {
			return 0, p.fail(msgControl, i)
		}
		i++
	}
	return 0, p.fail(msgUnterm, begin)
}
