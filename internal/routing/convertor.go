package routing

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The regex strings of the built-in convertors (starlette/convertors.py). The
// matcher recognises the built-ins by these strings, as compile_path does.
const (
	regexStr   = "[^/]+"
	regexPath  = ".*"
	regexInt   = "[0-9]+"
	regexFloat = `[0-9]+(\.[0-9]+)?`
	regexUUID  = "[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}"
)

// Convertor is Starlette's Convertor: it says what a path parameter looks
// like and converts between its text and a Go value.
type Convertor interface {
	// Regex returns the RE2 expression the parameter text must match in full.
	// The expressions of the built-in convertors get Starlette's special
	// treatment (greedy backtracking, in-segment lookahead); any other
	// expression is tried against candidate texts, longest first.
	Regex() string
	// Convert turns matched text into a value (Convertor.convert).
	Convert(s string) (any, error)
	// ToString turns a value into path text and validates it
	// (Convertor.to_string), for reverse URL generation.
	ToString(v any) (string, error)
}

// StringConvertor is the "str" convertor: any non-empty text without "/".
type StringConvertor struct{}

// Regex implements [Convertor].
func (StringConvertor) Regex() string { return regexStr }

// Convert implements [Convertor]; the value is the text itself.
func (StringConvertor) Convert(s string) (any, error) { return s, nil }

// ToString implements [Convertor]: str(value), which must be non-empty and
// must not contain "/".
func (StringConvertor) ToString(v any) (string, error) {
	s := pyStr(v)
	if strings.Contains(s, "/") {
		return "", pyError("May not contain path separators")
	}
	if s == "" {
		return "", pyError("Must not be empty")
	}
	return s, nil
}

// PathConvertor is the "path" convertor: any text, "/" included.
type PathConvertor struct{}

// Regex implements [Convertor].
func (PathConvertor) Regex() string { return regexPath }

// Convert implements [Convertor]; the value is the text itself.
func (PathConvertor) Convert(s string) (any, error) { return s, nil }

// ToString implements [Convertor]: str(value).
func (PathConvertor) ToString(v any) (string, error) { return pyStr(v), nil }

// IntegerConvertor is the "int" convertor: unsigned decimal integers.
type IntegerConvertor struct{}

// Regex implements [Convertor].
func (IntegerConvertor) Regex() string { return regexInt }

// Convert implements [Convertor]. The value is an int64, or a *big.Int when
// the number does not fit (Python integers are unbounded).
func (IntegerConvertor) Convert(s string) (any, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	b, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, fmt.Errorf("invalid literal for int() with base 10: '%s'", s)
	}
	return b, nil
}

// ToString implements [Convertor]: int(value), which must not be negative.
func (IntegerConvertor) ToString(v any) (string, error) {
	b, err := pyInt(v)
	if err != nil {
		return "", err
	}
	if b.Sign() < 0 {
		return "", pyError("Negative integers are not supported")
	}
	return b.String(), nil
}

// FloatConvertor is the "float" convertor: digits with an optional fraction.
type FloatConvertor struct{}

// Regex implements [Convertor].
func (FloatConvertor) Regex() string { return regexFloat }

// Convert implements [Convertor]; the value is a float64. Text beyond the
// float64 range becomes +Inf, as float("9" * 400) does in Python.
func (FloatConvertor) Convert(s string) (any, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return nil, fmt.Errorf("could not convert string to float: '%s'", s)
	}
	return f, nil
}

// ToString implements [Convertor]: float(value), which must be finite and not
// negative, formatted like ("%0.20f" % value).rstrip("0").rstrip(".").
func (FloatConvertor) ToString(v any) (string, error) {
	f, err := pyFloat(v)
	if err != nil {
		return "", err
	}
	switch {
	case math.IsNaN(f):
		return "", pyError("NaN values are not supported")
	case math.IsInf(f, 0):
		return "", pyError("Infinite values are not supported")
	case f < 0:
		return "", pyError("Negative floats are not supported")
	}
	s := strconv.FormatFloat(f, 'f', 20, 64)
	return strings.TrimRight(strings.TrimRight(s, "0"), "."), nil
}

// UUID is the value of the "uuid" convertor (Python's uuid.UUID).
type UUID [16]byte

// String returns the canonical 8-4-4-4-12 lower-case form.
func (u UUID) String() string {
	var buf [36]byte
	hex.Encode(buf[0:8], u[0:4])
	buf[8] = '-'
	hex.Encode(buf[9:13], u[4:6])
	buf[13] = '-'
	hex.Encode(buf[14:18], u[6:8])
	buf[18] = '-'
	hex.Encode(buf[19:23], u[8:10])
	buf[23] = '-'
	hex.Encode(buf[24:], u[10:])
	return string(buf[:])
}

// UUIDConvertor is the "uuid" convertor: 32 hex digits, with optional dashes
// between the groups.
type UUIDConvertor struct{}

// Regex implements [Convertor].
func (UUIDConvertor) Regex() string { return regexUUID }

// Convert implements [Convertor]; the value is a [UUID].
func (UUIDConvertor) Convert(s string) (any, error) {
	var u UUID
	h := strings.ReplaceAll(s, "-", "")
	if len(h) != 32 {
		return nil, errors.New("badly formed hexadecimal UUID string")
	}
	if _, err := hex.Decode(u[:], []byte(h)); err != nil {
		return nil, errors.New("badly formed hexadecimal UUID string")
	}
	return u, nil
}

// ToString implements [Convertor]: str(value). A [UUID] gives its canonical
// form; anything else is used as is, unvalidated, like Starlette does.
func (UUIDConvertor) ToString(v any) (string, error) { return pyStr(v), nil }

// pyError is an error whose text is a Python exception message, reproduced
// verbatim from Starlette (so it starts with a capital letter).
type pyError string

func (e pyError) Error() string { return string(e) }

// pyStr is Python's str(v) for the values a URL parameter can reasonably be:
// True/False, None, floats as repr() (including inf and nan), and the usual
// text of strings, integers, big integers and UUIDs.
func pyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		return pyFloatRepr(x)
	case float32:
		// Shortest digits that identify the float32, as Python would show a
		// value that started life as a short decimal literal.
		f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(x), 'g', -1, 32), 64)
		return pyFloatRepr(f)
	case fmt.Stringer:
		return x.String()
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}

// pyFloatRepr is repr(float).
func pyFloatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	b, _ := jsonx.AppendPyFloat(nil, f) // finite: no error
	return string(b)
}

// pyInt is Python's int(v).
func pyInt(v any) (*big.Int, error) {
	switch x := v.(type) {
	case int:
		return big.NewInt(int64(x)), nil
	case int8:
		return big.NewInt(int64(x)), nil
	case int16:
		return big.NewInt(int64(x)), nil
	case int32:
		return big.NewInt(int64(x)), nil
	case int64:
		return big.NewInt(x), nil
	case uint:
		return new(big.Int).SetUint64(uint64(x)), nil
	case uint8:
		return big.NewInt(int64(x)), nil
	case uint16:
		return big.NewInt(int64(x)), nil
	case uint32:
		return big.NewInt(int64(x)), nil
	case uint64:
		return new(big.Int).SetUint64(x), nil
	case uintptr:
		return new(big.Int).SetUint64(uint64(x)), nil
	case bool:
		if x {
			return big.NewInt(1), nil
		}
		return big.NewInt(0), nil
	case *big.Int:
		if x == nil {
			break
		}
		return x, nil
	case big.Int:
		return &x, nil
	case float32:
		return floatToInt(float64(x))
	case float64:
		return floatToInt(x)
	case string:
		if b, ok := parsePyInt(x); ok {
			return b, nil
		}
		return nil, fmt.Errorf("invalid literal for int() with base 10: '%s'", x)
	}
	return nil, fmt.Errorf("int() argument must be a string, a bytes-like object or a real number, not '%T'", v)
}

func floatToInt(f float64) (*big.Int, error) {
	switch {
	case math.IsNaN(f):
		return nil, errors.New("cannot convert float NaN to integer")
	case math.IsInf(f, 0):
		return nil, errors.New("cannot convert float infinity to integer")
	}
	b, _ := new(big.Float).SetFloat64(f).Int(nil)
	return b, nil
}

// pyFloat is Python's float(v).
func pyFloat(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case float32:
		return float64(x), nil
	case string:
		f, ok := parsePyFloat(x)
		if !ok {
			return 0, fmt.Errorf("could not convert string to float: '%s'", x)
		}
		return f, nil
	}
	b, err := pyInt(v)
	if err != nil {
		return 0, fmt.Errorf("float() argument must be a string or a real number, not '%T'", v)
	}
	f, _ := new(big.Float).SetInt(b).Float64()
	return f, nil
}

// registered is a convertor together with what the compiler derived from it.
type registered struct {
	c    Convertor
	kind stepKind
	re   *regexp.Regexp // anchored; only for kindRegex
}

// Registry is a set of named convertors (starlette.convertors.CONVERTOR_TYPES).
// It is safe for concurrent use. Patterns capture the convertors they use when
// they are compiled, so later registrations do not affect them.
type Registry struct {
	mu sync.RWMutex
	m  map[string]registered
}

// NewRegistry returns a registry holding the built-in convertors str, path,
// int, float and uuid.
func NewRegistry() *Registry {
	r := &Registry{m: make(map[string]registered, 8)}
	for k, c := range map[string]Convertor{
		"str": StringConvertor{}, "path": PathConvertor{}, "int": IntegerConvertor{},
		"float": FloatConvertor{}, "uuid": UUIDConvertor{},
	} {
		reg, err := newRegistered(c)
		if err != nil {
			panic(err) // the built-ins are valid
		}
		r.m[k] = reg
	}
	return r
}

// Default is the registry used by the package-level [Register], [Compile] and
// [CompileMount]. It is the one deliberate piece of shared mutable state of
// this package, protected by a mutex (Starlette's global CONVERTOR_TYPES).
var Default = NewRegistry()

func newRegistered(c Convertor) (registered, error) {
	expr := c.Regex()
	switch expr {
	case regexStr:
		return registered{c: c, kind: stepStr}, nil
	case regexPath:
		return registered{c: c, kind: stepPath}, nil
	case regexInt:
		return registered{c: c, kind: stepInt}, nil
	case regexFloat:
		return registered{c: c, kind: stepFloat}, nil
	case regexUUID:
		return registered{c: c, kind: stepUUID}, nil
	}
	re, err := regexp.Compile(`\A(?:` + expr + `)\z`)
	if err != nil {
		return registered{}, fmt.Errorf("routing: invalid convertor regex %q: %w", expr, err)
	}
	return registered{c: c, kind: stepRegex, re: re}, nil
}

// Register adds or replaces a convertor (register_url_convertor). The key must
// be usable in a pattern: [a-zA-Z_][a-zA-Z0-9_]*.
func (r *Registry) Register(key string, c Convertor) error {
	if !isIdent(key) {
		return fmt.Errorf("routing: invalid convertor name %q", key)
	}
	if c == nil {
		return fmt.Errorf("routing: nil convertor %q", key)
	}
	reg, err := newRegistered(c)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.m[key] = reg
	r.mu.Unlock()
	return nil
}

// Lookup returns the convertor registered under key.
func (r *Registry) Lookup(key string) (Convertor, bool) {
	r.mu.RLock()
	reg, ok := r.m[key]
	r.mu.RUnlock()
	return reg.c, ok
}

func (r *Registry) lookup(key string) (registered, bool) {
	r.mu.RLock()
	reg, ok := r.m[key]
	r.mu.RUnlock()
	return reg, ok
}

// Register adds a convertor to the [Default] registry.
func Register(key string, c Convertor) error { return Default.Register(key, c) }

// isIdent reports whether s matches [a-zA-Z_][a-zA-Z0-9_]*.
func isIdent(s string) bool {
	if s == "" || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentStart(s[i]) && (s[i] < '0' || s[i] > '9') {
			return false
		}
	}
	return true
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
