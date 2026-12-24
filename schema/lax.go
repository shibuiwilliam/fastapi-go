package schema

import (
	"encoding"
	"math"
	"math/big"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// This file is the entry point of the lax string conversion (P1-03): it turns
// the strings of path, query, header, cookie and form values into Go values with
// pydantic's lax rules for a Python str input (FastAPI validates in Python
// mode: decision D-025). The messages are those of pydantic-core 2.50.5; the
// golden file testdata/lax_golden.json records what real pydantic does.
//
// The conversions of a node are plain function calls on its Kind: reflection is
// only used to store the result, with Set* calls that do not allocate (bool,
// int, uint, float, string, duration). The converters keep no state, so they
// are safe for concurrent use.

// SetFromString converts the string s to the type t describes and stores the
// result in dst, which must be settable and have type t.GoType (a field or an
// element reached through an addressable value; for a type implementing
// encoding.TextUnmarshaler a new value is unmarshaled and stored). It follows pydantic's lax
// rules for a str input:
//
//   - bool: true, 1, yes, on, t, y and false, 0, no, off, f, n in any ASCII case
//     (bool_parsing otherwise; no surrounding space);
//   - integers: optional space and sign, digits with single underscores between
//     them, leading zeros and a zero fraction ("1.0") accepted; "1e3" is not
//     (int_parsing; more than 4300 digits is int_parsing_size). A value outside
//     the range of the Go type is less_than_equal / greater_than_equal with the
//     bound of the type in ctx;
//   - float: Rust's f64 syntax with surrounding space, inf / infinity / nan in any
//     case, "1e400" is +Inf; underscores like integers (float_parsing). A float32
//     is range-checked like an integer: a finite value beyond +-MaxFloat32 is
//     less_than_equal / greater_than_equal; NaN and Inf are accepted (a float32 holds them);
//   - string: unchanged, []byte: its UTF-8 bytes;
//   - time.Time: pydantic's datetime from a str (speedate): RFC 3339 with a space,
//     "t" or "_" as separator, a date alone, or a Unix timestamp in seconds (or
//     milliseconds above 2e10). A string without a zone (and a date alone) is
//     naive: a time.Time in NaiveLocation holding the wall clock; "Z" is time.UTC,
//     an offset a fixed zone, and a numeric timestamp is UTC;
//   - time.Duration: pydantic's timedelta from a str: ISO 8601 ("P1DT2H"),
//     "1 day, 02:03:04" or "HH:MM:SS"; a value Go cannot hold is less_than_equal /
//     greater_than_equal with the bound described as pydantic describes a timedelta;
//   - UUID: the simple, hyphenated, braced and urn:uuid: forms (uuid_parsing);
//   - netip.Addr, netip.Prefix: ip_any_address / ip_any_network;
//   - an Enum type: the member whose value matches (a string by equality, an
//     integer or float after the lax number conversion); otherwise an "enum" error;
//   - a field with an enum tag (Literal): a string member by equality. A Literal
//     of integers, floats or bools never matches a string, as in pydantic
//     (Literal[1] rejects "1"): literal_error;
//   - *T and Opt[T]: T. The empty string and "null" are not nil: they are
//     converted as T (Optional[int] given "null" is int_parsing);
//   - a type with encoding.TextUnmarshaler: UnmarshalText; its error is a
//     value_error;
//   - any: the string itself;
//   - a struct, map, slice or array cannot come from one string: model_attributes_type,
//     dict_type, list_type and tuple_type (use SetFromStrings for a slice or array).
//
// The constraint tags of the node (gt, ge, lt, le, multiple_of, min_length,
// max_length, pattern) are checked on the converted value, in pydantic's
// order, and a violation is the error pydantic reports with the string as its
// Input (a Literal has none: see above). The range of a fixed-width integer or
// float32 is one of the bounds, so an `int8` with `ge:"1"` given "-200" is
// greater_than_equal with ge 1. A definition mistake in the tags is reported by
// (*Type).Decoder, not here. The Validate hook is not called: use ValidateHook or
// ValidateValue for that. SetFromStringUnchecked converts without the checks.
//
// It returns nil on success. On failure the error has an empty Loc, the string
// as Input and pydantic's type, message and ctx. dst is not modified on failure.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) SetFromString(dst reflect.Value, s string) *ErrorDetail {
	return t.setString(dst, s)
}

// SetFromStrings converts the values of a repeated parameter (a query string
// "?a=1&a=2", repeated headers) to a slice or array type, element by element with
// SetFromString. The errors of the elements are all returned, in order, with the
// element index as Loc (pydantic: loc (1,)). For an array [N]T (a Python
// tuple of N items) a missing element is a "missing" error at its index and
// more than N values is "too_long" (field_type "Tuple") with Input the list.
//
// For a type that is not a slice or array (a scalar parameter that came with
// several values) the last value is converted, which is what Starlette's
// QueryParams.get and FastAPI's form and query parameters do. A header is the
// exception: FastAPI takes the first value, so the caller passes ss[:1]. The
// caller also decides whether a parameter is absent (and uses its default or
// reports "missing"); for an empty ss on a scalar type this returns a "missing"
// error. dst is not modified when there are errors.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) SetFromStrings(dst reflect.Value, ss []string) []ErrorDetail {
	return t.setStrings(dst, ss)
}

// LiteralNeverMatchesString reports whether t is a field with an enum tag
// (pydantic: Literal) on a non-string type: integers, floats and bools. A value
// that comes from a string source (path, query, header, cookie, form) is a str
// for pydantic, and Literal[1] does not accept "1", so such a field always fails
// with literal_error when it is filled from a string. The parameter compiler
// uses it to report the definition at Build time. Pointers and Opt are
// looked through, and so are the elements of a slice or array: a repeated query
// parameter `[]int` with `items_enum:"1,2"` (pydantic: list[Literal[1, 2]]) gets
// strings as its items and always fails.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) LiteralNeverMatchesString() bool {
	for {
		switch t.Kind {
		case KindPtr, KindOpt, KindSlice, KindArray, KindSet:
			t = t.Elem
			continue
		}
		return t.Literal != nil && t.Kind != KindString
	}
}

func (t *Type) setStrings(dst reflect.Value, ss []string) []ErrorDetail {
	switch t.Kind {
	case KindPtr:
		return t.setPtrStrings(dst, ss)
	case KindOpt:
		acc, ok := optAccess(dst)
		if !ok {
			return []ErrorDetail{*errDetail("model_attributes_type", ss)}
		}
		tmp := reflect.New(t.Elem.GoType).Elem()
		if errs := t.Elem.setStrings(tmp, ss); errs != nil {
			return errs
		}
		acc.optSetState(optValue)
		reflect.ValueOf(acc.optValuePtr()).Elem().Set(tmp)
		return nil
	case KindSlice:
		n := len(ss)
		p := t.consPlan()
		if p != nil && p.maxLen >= 0 && n > p.maxLen {
			// too_long is the only error: pydantic stops at the first item beyond it
			e := p.tooLong("List", n)
			e.setInput(ss)
			return []ErrorDetail{*e}
		}
		out := reflect.MakeSlice(t.GoType, n, n)
		var errs []ErrorDetail
		for i, s := range ss {
			if e := t.Elem.setString(out.Index(i), s); e != nil {
				e.Loc = append(Loc{i}, e.Loc...)
				errs = append(errs, *e)
			}
		}
		if errs != nil {
			return errs
		}
		if p != nil && p.minLen >= 0 && n < p.minLen {
			e := p.tooShort("List", n)
			e.setInput(ss)
			return []ErrorDetail{*e}
		}
		dst.Set(out)
		return nil
	case KindSet:
		return t.setStringSet(dst, ss)
	case KindArray:
		if len(ss) > t.Len {
			// pydantic checks the length of a fixed tuple before its items
			return []ErrorDetail{*errDetail("too_long", ss, "field_type", "Tuple", "max_length", t.Len, "actual_length", len(ss))}
		}
		var errs []ErrorDetail
		out := reflect.New(t.GoType).Elem()
		for i := 0; i < t.Len; i++ {
			if i >= len(ss) {
				d := errDetail("missing", ss)
				d.Loc = Loc{i}
				errs = append(errs, *d)
				continue
			}
			if e := t.Elem.setString(out.Index(i), ss[i]); e != nil {
				e.Loc = append(Loc{i}, e.Loc...)
				errs = append(errs, *e)
			}
		}
		if errs != nil {
			return errs
		}
		dst.Set(out)
		return nil
	}
	if len(ss) == 0 {
		return []ErrorDetail{*errDetail("missing", nil)}
	}
	if t.Kind == KindUnion {
		// A union is validated as a whole: a list of the strings when a member takes a
		// sequence (FastAPI hands a list parameter of that shape all the values), the
		// last string otherwise. Every error of every member is returned.
		if t.unionTakesList() {
			in := make([]any, len(ss))
			for i, s := range ss {
				in[i] = s
			}
			return t.decodeUnionInput(dst, in)
		}
		return t.decodeUnionInput(dst, ss[len(ss)-1])
	}
	if e := t.setString(dst, ss[len(ss)-1]); e != nil {
		return []ErrorDetail{*e}
	}
	return nil
}

func (t *Type) setPtrStrings(dst reflect.Value, ss []string) []ErrorDetail {
	tmp := reflect.New(t.Elem.GoType).Elem()
	if errs := t.Elem.setStrings(tmp, ss); errs != nil {
		return errs
	}
	p := reflect.New(t.Elem.GoType)
	p.Elem().Set(tmp)
	dst.Set(p)
	return nil
}

// setString converts s and checks the constraint tags of the node and of what it
// points to (P1-05), in the order pydantic does (constraint_lax.go).
func (t *Type) setString(dst reflect.Value, s string) *ErrorDetail {
	switch {
	case t.Kind == KindPtr:
		tmp := reflect.New(t.Elem.GoType)
		if e := t.Elem.setString(tmp.Elem(), s); e != nil {
			return e
		}
		dst.Set(tmp)
		return nil
	case t.Kind == KindOpt:
		acc, ok := optAccess(dst)
		if !ok {
			return errDetail("model_attributes_type", s)
		}
		tmp := reflect.New(t.Elem.GoType).Elem()
		if e := t.Elem.setString(tmp, s); e != nil {
			return e
		}
		acc.optSetState(optValue)
		reflect.ValueOf(acc.optValuePtr()).Elem().Set(tmp)
		return nil
	case t.Constraints == nil || t.Literal != nil:
		return t.convertString(dst, s)
	}
	return t.setStringChecked(dst, s)
}

// SetFromStringUnchecked is SetFromString without the constraint tags: it converts s
// and stores it, whatever gt, ge, lt, le, multiple_of, min_length, max_length and
// pattern say about the value. It is for what pydantic does not validate: a default
// value is used as it is. The conversion errors (int_parsing and the like) are the
// same as SetFromString's.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) SetFromStringUnchecked(dst reflect.Value, s string) *ErrorDetail {
	return t.convertString(dst, s)
}

// convertString converts s to the type of the node and stores it, without checking
// any constraint tag, of the node or of what it points to.
func (t *Type) convertString(dst reflect.Value, s string) *ErrorDetail {
	if t.Literal != nil {
		return t.setLiteral(dst, s)
	}
	switch t.Kind {
	case KindBool:
		v, ok := laxParseBool(s)
		if !ok {
			return errDetail("bool_parsing", s)
		}
		dst.SetBool(v)
	case KindInt:
		v, st := laxParseInt(s)
		if st != intOK {
			return intError(s, st)
		}
		bits := t.Bits
		i, ok := v.int64()
		if lo, hi := minInt64(bits), maxInt64(bits); !ok || i < lo || i > hi {
			if v.neg {
				return errDetail("greater_than_equal", s, "ge", lo)
			}
			return errDetail("less_than_equal", s, "le", hi)
		}
		dst.SetInt(i)
	case KindUint:
		v, st := laxParseInt(s)
		if st != intOK {
			return intError(s, st)
		}
		if v.neg && (v.big || v.mag != 0) {
			return errDetail("greater_than_equal", s, "ge", int64(0))
		}
		hi := maxUint64(t.Bits)
		if v.big || v.mag > hi {
			if hi > math.MaxInt64 {
				return errDetail("less_than_equal", s, "le", hi)
			}
			return errDetail("less_than_equal", s, "le", int64(hi))
		}
		dst.SetUint(v.mag)
	case KindFloat:
		f, ok := laxParseFloat(s)
		if !ok {
			return errDetail("float_parsing", s)
		}
		if t.Bits == 32 && !math.IsNaN(f) && !math.IsInf(f, 0) {
			// a float32 holds NaN and Inf, so only a finite value that does not fit is out of range
			if f > math.MaxFloat32 {
				return errDetail("less_than_equal", s, "le", float64(math.MaxFloat32))
			}
			if f < -math.MaxFloat32 {
				return errDetail("greater_than_equal", s, "ge", -float64(math.MaxFloat32))
			}
		}
		dst.SetFloat(f)
	case KindString:
		dst.SetString(s)
	case KindBytes:
		b, e := t.bytesString(s)
		if e != nil {
			return e
		}
		dst.SetBytes(b)
	case KindTime:
		tm, e := laxDateTime(s)
		if e != nil {
			return e
		}
		setValue(dst, tm)
	case KindDuration:
		d, e := laxTimedelta(s)
		if e != nil {
			return e
		}
		dst.SetInt(int64(d))
	case KindDate:
		d, e := laxDate(s)
		if e != nil {
			return e
		}
		dst.Set(reflect.ValueOf(Date{d.year, time.Month(d.month), d.day}))
	case KindWebURL:
		out, e := validateWebURL(s, t.GoType == typeHTTPURL)
		if e != nil {
			return e
		}
		dst.SetString(out)
	case KindEmail:
		out, reason := validateEmail(s)
		if reason != "" {
			return emailError(s, reason)
		}
		dst.SetString(out)
	case KindTimeOfDay:
		v, e := laxTime(s)
		if e != nil {
			return e
		}
		dst.Set(reflect.ValueOf(timeOfDayOf(v)))
	case KindUUID:
		u, err := ParseUUID(s)
		if err != nil {
			return errDetail("uuid_parsing", s, "error", uuidParseError(s))
		}
		setValue(dst, u)
	case KindIP:
		a, ok := pyIPAddress(s)
		if !ok {
			return errDetail("ip_any_address", s)
		}
		setValue(dst, a)
	case KindPrefix:
		p, ok := pyIPNetwork(s)
		if !ok {
			return errDetail("ip_any_network", s)
		}
		setValue(dst, p)
	case KindURL:
		u, e := laxURL(s)
		if e != nil {
			return e
		}
		setValue(dst, *u)
	case KindText:
		// unmarshal into a fresh value so that dst stays as it was on failure
		tmp := reflect.New(t.GoType)
		um, ok := tmp.Interface().(encoding.TextUnmarshaler)
		if !ok {
			return errDetail("model_attributes_type", s)
		}
		if err := um.UnmarshalText([]byte(s)); err != nil {
			return errDetail("value_error", s, "error", err)
		}
		dst.Set(tmp.Elem())
	case KindEnum:
		return t.setEnum(dst, s)
	case KindPtr:
		tmp := reflect.New(t.Elem.GoType)
		if e := t.Elem.convertString(tmp.Elem(), s); e != nil {
			return e
		}
		dst.Set(tmp)
	case KindOpt:
		acc, ok := optAccess(dst)
		if !ok {
			return errDetail("model_attributes_type", s)
		}
		tmp := reflect.New(t.Elem.GoType).Elem()
		if e := t.Elem.convertString(tmp, s); e != nil {
			return e
		}
		acc.optSetState(optValue)
		reflect.ValueOf(acc.optValuePtr()).Elem().Set(tmp)
	case KindAny:
		switch dst.Kind() {
		case reflect.Interface:
			dst.Set(reflect.ValueOf(s))
		default: // json.RawMessage
			dst.SetBytes(jsonx.AppendString(nil, s))
		}
	case KindUnion:
		if errs := t.decodeUnionInput(dst, s); errs != nil {
			e := errs[0]
			return &e
		}
	case KindStruct:
		return errDetail("model_attributes_type", s)
	case KindMap:
		return errDetail("dict_type", s)
	case KindSlice:
		return errDetail("list_type", s)
	case KindArray:
		return errDetail("tuple_type", s)
	default:
		return errDetail("model_attributes_type", s)
	}
	return nil
}

// setValue stores v in dst. A destination of exactly v's type is written through
// its address, which does not allocate; a named type with the same underlying
// type (type MyTime time.Time) goes through reflect's conversion.
func setValue[T any](dst reflect.Value, v T) {
	if dst.CanAddr() {
		if p, ok := dst.Addr().Interface().(*T); ok {
			*p = v
			return
		}
	}
	rv := reflect.ValueOf(v)
	if rv.Type() != dst.Type() {
		rv = rv.Convert(dst.Type())
	}
	dst.Set(rv)
}

func intError(s string, st intStatus) *ErrorDetail {
	if st == intTooLong {
		return errDetail("int_parsing_size", s)
	}
	return errDetail("int_parsing", s)
}

func minInt64(bits int) int64 { return -1 << (bits - 1) }
func maxInt64(bits int) int64 { return 1<<(bits-1) - 1 }

func maxUint64(bits int) uint64 {
	if bits >= 64 {
		return math.MaxUint64
	}
	return 1<<bits - 1
}

// setLiteral handles a node with an enum tag (pydantic: Literal). The input is a
// str, which pydantic matches exactly: only str members can match.
func (t *Type) setLiteral(dst reflect.Value, s string) *ErrorDetail {
	if t.Kind == KindString {
		for _, m := range t.Literal {
			if str, ok := m.(string); ok && str == s {
				dst.SetString(s)
				return nil
			}
		}
	}
	return errDetail("literal_error", s, "expected", expectedRepr(t.Literal))
}

// setEnum finds the member of an Enum type for s (pydantic-core enum_.rs): a
// string enum matches by equality, an integer enum after the lax integer
// conversion, a float enum after the lax float conversion. Whatever fails to
// convert is an "enum" error, never int_parsing / float_parsing.
func (t *Type) setEnum(dst reflect.Value, s string) *ErrorDetail {
	info := t.Enum
	switch info.Base {
	case KindString:
		for _, m := range info.Values {
			if m.Value.(string) == s {
				dst.Set(m.Go)
				return nil
			}
		}
	case KindInt, KindUint:
		// A string that is not an integer is just not a member, but an integer
		// beyond i64 is int_parsing_size: the lookup converts it with into_i64 and
		// propagates that error (validators/literal.rs LiteralLookup::validate_int).
		if v, st := laxParseInt(s); st == intOK {
			i, ok := v.int64()
			if !ok {
				// the input of this error is the integer, not the string
				txt := s
				if _, st := jiterInt(s); st != intOK {
					txt, _ = cleanIntStr(s)
				}
				n, _ := new(big.Int).SetString(txt, 10)
				return errDetail("int_parsing_size", n)
			}
			for _, m := range info.Values {
				switch x := m.Value.(type) {
				case int64:
					if x == i {
						dst.Set(m.Go)
						return nil
					}
				case uint64:
					if i >= 0 && x == uint64(i) {
						dst.Set(m.Go)
						return nil
					}
				}
			}
		}
	case KindFloat:
		if f, ok := laxParseFloat(s); ok {
			for _, m := range info.Values {
				if m.Value.(float64) == f {
					dst.Set(m.Go)
					return nil
				}
			}
		}
	}
	vals := make([]any, len(info.Values))
	for i, m := range info.Values {
		vals[i] = m.Value
	}
	return errDetail("enum", s, "expected", expectedRepr(vals))
}

// ---------------------------------------------------------------------------
// date and time

func spErrorDetail(typ, s string, e spErr) *ErrorDetail {
	return errDetail(typ, s, "error", e.String())
}

// laxDateTime is the datetime validator for a str (validators/datetime.rs): the
// speedate datetime, or in lax mode a date alone (midnight).
func laxDateTime(s string) (time.Time, *ErrorDetail) {
	dt, e := spParseDateTimeStr(s)
	if e != spOK {
		d, e2 := spParseDateStr(s)
		if e2 != spOK {
			return time.Time{}, spErrorDetail("datetime_from_date_parsing", s, e2)
		}
		dt = spDateTime{date: d}
	}
	if dt.date.year == 0 {
		return time.Time{}, errDetail("datetime_parsing", s, "error", "year 0 is out of range")
	}
	return dt.goTime(), nil
}

// goTime converts to time.Time: a datetime without a zone is naive (NaiveLocation),
// "Z" and an offset of 0 are time.UTC, any other offset is a fixed zone.
func (dt spDateTime) goTime() time.Time {
	loc := NaiveLocation
	switch {
	case dt.time.hasTZ && dt.time.tz == 0:
		loc = time.UTC
	case dt.time.hasTZ:
		loc = time.FixedZone("", dt.time.tz)
	}
	t := dt.time
	return time.Date(dt.date.year, time.Month(dt.date.month), dt.date.day, t.hour, t.minute, t.second, t.micro*1000, loc)
}

// laxDate is the date validator for a str (validators/date.rs): YYYY-MM-DD, an
// exact-midnight Unix timestamp, or in lax mode a datetime at midnight.
func laxDate(s string) (spDate, *ErrorDetail) {
	d, e := spParseDateStr(s)
	if e != spOK {
		dt, e2 := spParseDateTimeStr(s)
		if e2 != spOK {
			return spDate{}, spErrorDetail("date_from_datetime_parsing", s, e2)
		}
		if t := dt.time; t.hour != 0 || t.minute != 0 || t.second != 0 || t.micro != 0 {
			return spDate{}, errDetail("date_from_datetime_inexact", s)
		}
		d = dt.date
	}
	if d.year == 0 {
		return spDate{}, errDetail("date_parsing", s, "error", "year 0 is out of range")
	}
	return d, nil
}

// laxTime is the time validator for a str (validators/time.rs).
func laxTime(s string) (spTime, *ErrorDetail) {
	t, e := spParseTime(s, 0)
	if e != spOK {
		return spTime{}, spErrorDetail("time_parsing", s, e)
	}
	return t, nil
}

// maxDurationMicro is the largest time.Duration in whole microseconds
// (math.MaxInt64 nanoseconds, truncated); the smallest is its negation.
const maxDurationMicro = math.MaxInt64 / 1000

// laxTimedelta is the timedelta validator for a str, converted to time.Duration.
func laxTimedelta(s string) (time.Duration, *ErrorDetail) {
	d, e := spParseDuration(s)
	if e != spOK {
		return 0, spErrorDetail("time_delta_parsing", s, e)
	}
	secs := uint64(d.day)*86400 + uint64(d.second)
	if secs > maxDurationMicro/1_000_000 || secs*1_000_000+uint64(d.microus) > maxDurationMicro {
		if d.positive {
			return 0, errDetail("less_than_equal", s, "le", humanTimedelta(maxDurationMicro))
		}
		return 0, errDetail("greater_than_equal", s, "ge", humanTimedelta(-maxDurationMicro))
	}
	us := int64(secs*1_000_000 + uint64(d.microus))
	if !d.positive {
		us = -us
	}
	return time.Duration(us) * time.Microsecond, nil
}

// humanTimedelta is pydelta_to_human_readable of a Python timedelta of us
// microseconds ("1 day and 2 hours"); days may be negative, the other parts are
// not (Python normalizes a timedelta that way).
func humanTimedelta(us int64) string {
	const perDay = 86400 * 1_000_000
	days := us / perDay
	rem := us % perDay
	if rem < 0 {
		days--
		rem += perDay
	}
	secs, micro := rem/1_000_000, rem%1_000_000
	var parts []string
	add := func(n int64, unit string) {
		if n == 0 {
			return
		}
		p := strconv.FormatInt(n, 10) + " " + unit
		if n != 1 {
			p += "s"
		}
		parts = append(parts, p)
	}
	add(days, "day")
	add(secs/3600, "hour")
	add(secs%3600/60, "minute")
	add(secs%60, "second")
	add(micro, "microsecond")
	if len(parts) == 0 {
		return "0 seconds"
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += " and " + p
	}
	return out
}

// laxURL is an approximation of pydantic's AnyUrl for a str, which uses the Rust
// url crate (WHATWG URL parsing): it needs a scheme, a special scheme (http,
// https, ws, wss, ftp) needs a host and a port that fits 16 bits, and a dotted
// host that ends in a number must be an IPv4 address. The messages are the url
// crate's for these mistakes. Everything else net/url accepts with a scheme is
// accepted; the value is not normalized the way WHATWG URL does it.
func laxURL(s string) (*url.URL, *ErrorDetail) {
	fail := func(msg string) (*url.URL, *ErrorDetail) {
		return nil, errDetail("url_parsing", s, "error", msg)
	}
	if s == "" {
		return fail("input is empty")
	}
	u, err := url.Parse(s)
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "invalid port"):
			return fail("invalid port number")
		case strings.Contains(err.Error(), "in host name"):
			return fail("invalid international domain name")
		}
		return fail("relative URL without a base")
	}
	if u.Scheme == "" {
		return fail("relative URL without a base")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ws", "wss", "ftp":
		if u.Host == "" && u.Opaque == "" {
			// WHATWG: "http:/x" and "http:x" mean "http://x"
			rest := strings.TrimLeft(s[len(u.Scheme)+1:], `/\`)
			if rest != "" {
				if u2, err := url.Parse(u.Scheme + "://" + rest); err == nil {
					u = u2
				}
			}
		}
		if u.Hostname() == "" {
			return fail("empty host")
		}
		if p := u.Port(); p != "" {
			if n, err := strconv.Atoi(p); err != nil || n > 65535 {
				return fail("invalid port number")
			}
		}
		if h := u.Hostname(); !strings.Contains(h, ":") && !validIPv4Tail(h) {
			return fail("invalid IPv4 address")
		}
	}
	return u, nil
}

// validIPv4Tail reports whether a host whose last label is a number is a valid
// IPv4 address (WHATWG: such a host is parsed as one); other hosts are fine.
func validIPv4Tail(host string) bool {
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	last := labels[len(labels)-1]
	if last == "" || strings.Trim(last, "0123456789") != "" {
		return true
	}
	if len(labels) > 4 {
		return false
	}
	for _, l := range labels {
		if n, err := strconv.ParseUint(l, 10, 32); err != nil || n > 255 {
			return len(labels) < 4 && err == nil // fewer than four parts: the last may be larger
		}
	}
	return true
}
