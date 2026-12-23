package schema

import (
	"math"
	"math/big"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// The checks of a constraintPlan. Each returns nil for a value that passes (without
// allocating) or the first violation in pydantic's order, as an *ErrorDetail with an
// empty Loc and no Input: the caller sets the input, so that a value that passes
// does not box it.

// checkInt checks an integer (an exact Python int, whatever the Go type can hold).
func (p *constraintPlan) checkInt(v pyInt) *ErrorDetail {
	if p.mult.set && !v.multipleOf(p.mult) {
		return errDetail("multiple_of", nil, "multiple_of", p.mult.ctx())
	}
	if p.le.set && v.cmp(p.le) > 0 {
		return errDetail("less_than_equal", nil, "le", p.le.ctx())
	}
	if p.lt.set && v.cmp(p.lt) >= 0 {
		return errDetail("less_than", nil, "lt", p.lt.ctx())
	}
	if p.ge.set && v.cmp(p.ge) < 0 {
		return errDetail("greater_than_equal", nil, "ge", p.ge.ctx())
	}
	if p.gt.set && v.cmp(p.gt) <= 0 {
		return errDetail("greater_than", nil, "gt", p.gt.ctx())
	}
	return nil
}

func (v pyInt) multipleOf(m ibound) bool {
	if m.big != nil {
		if !v.huge {
			return v.mag == 0 // only zero is a multiple of a bound larger than any uint64
		}
		return new(big.Int).Rem(v.bv, m.big).Sign() == 0
	}
	if v.huge {
		return new(big.Int).Rem(v.bv, new(big.Int).SetUint64(m.mag)).Sign() == 0
	}
	return v.mag%m.mag == 0
}

// checkFloat checks a float: pydantic-core's ConstrainedFloatValidator. multiple_of
// tolerates 1e-9 (|x - round(x/m)*m| > 1e-9 is the error) and every comparison is
// false for NaN, so NaN violates any bound. A float32 also has its range as
// the type's le and ge, for finite values only.
func (p *constraintPlan) checkFloat(f float64) *ErrorDetail {
	if p.fmult.set {
		m := p.fmult.v
		// The explicit conversion keeps the compiler from fusing the multiply and
		// the subtract (FMA on arm64), which changes the last bit.
		diff := math.Abs(f - float64(math.Round(f/m)*m))
		if diff > 1e-9 {
			return errDetail("multiple_of", nil, "multiple_of", m)
		}
	}
	if p.fle.set && !(f <= p.fle.v) {
		return errDetail("less_than_equal", nil, "le", p.fle.v)
	}
	if p.f32 && f > math.MaxFloat32 && !math.IsInf(f, 1) {
		return errDetail("less_than_equal", nil, "le", float64(math.MaxFloat32))
	}
	if p.flt.set && !(f < p.flt.v) {
		return errDetail("less_than", nil, "lt", p.flt.v)
	}
	if p.fge.set && !(f >= p.fge.v) {
		return errDetail("greater_than_equal", nil, "ge", p.fge.v)
	}
	if p.f32 && f < -math.MaxFloat32 && !math.IsInf(f, -1) {
		return errDetail("greater_than_equal", nil, "ge", -float64(math.MaxFloat32))
	}
	if p.fgt.set && !(f > p.fgt.v) {
		return errDetail("greater_than", nil, "gt", p.fgt.v)
	}
	return nil
}

// checkString checks the length (in characters) and the pattern of a string.
func (p *constraintPlan) checkString(s string) *ErrorDetail {
	if p.minLen >= 0 || p.maxLen >= 0 {
		n := utf8.RuneCountInString(s)
		if p.minLen >= 0 && n < p.minLen {
			return errDetail("string_too_short", nil, "min_length", p.minLen)
		}
		if p.maxLen >= 0 && n > p.maxLen {
			return errDetail("string_too_long", nil, "max_length", p.maxLen)
		}
	}
	if p.re != nil && !p.re.MatchString(s) {
		return errDetail("string_pattern_mismatch", nil, "pattern", p.pattern)
	}
	return nil
}

// checkBytes checks the length in bytes of a []byte.
func (p *constraintPlan) checkBytes(n int) *ErrorDetail {
	if p.minLen >= 0 && n < p.minLen {
		return errDetail("bytes_too_short", nil, "min_length", p.minLen)
	}
	if p.maxLen >= 0 && n > p.maxLen {
		return errDetail("bytes_too_long", nil, "max_length", p.maxLen)
	}
	return nil
}

// checkTime checks a datetime. An instant is compared (a naive datetime is read as
// UTC, which is what speedate does for a naive value against an aware bound).
func (p *constraintPlan) checkTime(t time.Time) *ErrorDetail {
	if p.tle.set && t.Compare(p.tle.t) > 0 {
		return errDetail("less_than_equal", nil, "le", p.tle.text)
	}
	if p.tlt.set && t.Compare(p.tlt.t) >= 0 {
		return errDetail("less_than", nil, "lt", p.tlt.text)
	}
	if p.tge.set && t.Compare(p.tge.t) < 0 {
		return errDetail("greater_than_equal", nil, "ge", p.tge.text)
	}
	if p.tgt.set && t.Compare(p.tgt.t) <= 0 {
		return errDetail("greater_than", nil, "gt", p.tgt.text)
	}
	return nil
}

// checkDuration checks a timedelta, in microseconds. pydantic reports the timedelta
// object as the input of these errors, which FastAPI writes as its seconds (a
// float: 4.0), whatever the timedelta was read from; so the error carries that
// float and the caller's input does not replace it (see setInput).
func (p *constraintPlan) checkDuration(d time.Duration) *ErrorDetail {
	us := int64(d / time.Microsecond)
	fail := func(typ, key, text string) *ErrorDetail {
		e := errDetail(typ, durationSeconds(d), key, text)
		return e
	}
	if p.dmult > 0 && us%p.dmult != 0 {
		return fail("multiple_of", "multiple_of", humanTimedelta(p.dmult))
	}
	if p.dle.set && us > p.dle.us {
		return fail("less_than_equal", "le", p.dle.text)
	}
	if p.dlt.set && us >= p.dlt.us {
		return fail("less_than", "lt", p.dlt.text)
	}
	if p.dge.set && us < p.dge.us {
		return fail("greater_than_equal", "ge", p.dge.text)
	}
	if p.dgt.set && us <= p.dgt.us {
		return fail("greater_than", "gt", p.dgt.text)
	}
	return nil
}

// setInput records the input of an error from a check, unless the check chose one
// (a duration's seconds).
func (e *ErrorDetail) setInput(in any) {
	if e.Input == nil {
		e.Input = in
	}
}

// checkURL checks the length of a URL. pydantic applies Field(max_length=N) to an
// AnyUrl with a function validator, so the error is too_long with field_type
// "Value" and the length of the URL as pydantic writes it (str(url)).
func (p *constraintPlan) checkURL(u *url.URL) *ErrorDetail {
	if p.maxLen < 0 {
		return nil
	}
	if n := urlLength(u); n > p.maxLen {
		return errDetail("too_long", nil, "field_type", "Value", "max_length", p.maxLen, "actual_length", n)
	}
	return nil
}

// specialSchemes maps the WHATWG special schemes to their default ports.
var specialSchemes = map[string]string{"http": "80", "https": "443", "ftp": "21", "ws": "80", "wss": "443", "file": ""}

// urlLength is the length in characters of the URL as pydantic's AnyUrl writes it,
// approximately: net/url does not normalize, so the two normalizations that change
// the length of a plain URL are applied (a special scheme with an empty path gets
// "/", a default port is dropped). A non-ASCII host is not converted to punycode.
func urlLength(u *url.URL) int {
	c := *u
	scheme := strings.ToLower(c.Scheme)
	if def, special := specialSchemes[scheme]; special {
		if c.Path == "" && c.Opaque == "" && c.Host != "" {
			c.Path = "/"
		}
		if def != "" && c.Port() == def {
			host := c.Hostname()
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			c.Host = host
		}
	}
	return utf8.RuneCountInString(c.String())
}

// tooShort is the error of a list or dict with fewer than min_length items.
func (p *constraintPlan) tooShort(fieldType string, n int) *ErrorDetail {
	return errDetail("too_short", nil, "field_type", fieldType, "min_length", p.minLen, "actual_length", n)
}

// tooLong is the error of a list or dict with more than max_length items; a dict's
// actual_length is unknown (pydantic stops counting at the first excess item), n < 0.
func (p *constraintPlan) tooLong(fieldType string, n int) *ErrorDetail {
	var actual any
	if n >= 0 {
		actual = n
	}
	return errDetail("too_long", nil, "field_type", fieldType, "max_length", p.maxLen, "actual_length", actual)
}
