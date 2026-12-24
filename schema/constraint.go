package schema

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// This file builds the checks of the constraint tags (P1-05): gt, ge, lt, le,
// multiple_of, min_length, max_length and pattern. A constraintPlan is compiled
// once per type node that carries constraints (Type.Constraints) from the tags
// and the node's kind, and holds everything a check needs, so that the check of
// a value that passes is a few comparisons and allocates nothing.
//
// The rules are those of pydantic-core's constrained validators (int.rs,
// float.rs, string.rs, bytes.rs, datetime.rs, timedelta.rs, list.rs, dict.rs),
// including the order of the checks (docs/reference/pydantic.md 3.18):
//
//	int:       multiple_of, le, lt, ge, gt
//	float:     multiple_of, le, lt, ge, gt
//	str:       min_length, max_length, pattern
//	bytes:     min_length, max_length
//	datetime:  le, lt, ge, gt
//	timedelta: multiple_of, le, lt, ge, gt
//	list/dict: see decodeSlice and decodeMap (max_length first, while iterating)
//
// The range of a fixed-width Go number is part of the check (decision D-027 D1):
// the bounds of int8 are an le and a ge, merged with the user's by taking the
// tighter, so a field `int8 ge:"1"` that gets -200 is "greater than or equal to 1"
// and one that gets 200 is "less than or equal to 127", as pydantic reports for
// Annotated[int, Field(ge=1, le=127)].

// constraintPlan is the compiled constraints of one node.
type constraintPlan struct {
	kind Kind

	// integers (KindInt, KindUint): the type's range is folded into le and ge
	mult           ibound
	le, lt, ge, gt ibound

	// floats (KindFloat)
	fmult              fbound
	fle, flt, fge, fgt fbound
	f32                bool // float32: a finite value beyond +-MaxFloat32 is out of range

	// lengths: the characters of a string (and of KindText), the bytes of a
	// []byte, the items of a slice or map, the characters of a URL
	minLen, maxLen int // -1: not set
	re             *regexp.Regexp
	pattern        string

	// time.Time (instants) and time.Duration (microseconds)
	tle, tlt, tge, tgt tbound
	dmult              int64
	dle, dlt, dge, dgt dbound
}

// ibound is a bound of an integer check, as a sign and a magnitude (so that the
// bounds of both int64 and uint64 fit). A bound beyond the uint64 magnitudes (valid
// for pydantic, whose ints are unbounded) is held in big and mag is meaningless.
type ibound struct {
	set bool
	neg bool
	mag uint64
	big *big.Int
}

// asBig returns the bound as a big integer.
func (b ibound) asBig() *big.Int {
	if b.big != nil {
		return b.big
	}
	x := new(big.Int).SetUint64(b.mag)
	if b.neg {
		x.Neg(x)
	}
	return x
}

// ctx is the bound as the ctx value of an error: int64, uint64 above MaxInt64, or
// *big.Int beyond that.
func (b ibound) ctx() any {
	if b.big != nil {
		return b.big
	}
	if b.neg {
		return -int64(b.mag)
	}
	if b.mag > math.MaxInt64 {
		return b.mag
	}
	return int64(b.mag)
}

func mkBound(v int64) ibound {
	if v < 0 {
		return ibound{set: true, neg: true, mag: -uint64(v)}
	}
	return ibound{set: true, mag: uint64(v)}
}

// boundOfBig converts a big integer to a bound.
func boundOfBig(b *big.Int) ibound {
	abs := new(big.Int).Abs(b)
	if abs.IsUint64() {
		return ibound{set: true, neg: b.Sign() < 0, mag: abs.Uint64()}
	}
	return ibound{set: true, neg: b.Sign() < 0, big: b}
}

// cmpBound compares two set bounds.
func cmpBound(a, b ibound) int {
	if a.big != nil || b.big != nil {
		return a.asBig().Cmp(b.asBig())
	}
	switch {
	case a.neg && !b.neg:
		return -1
	case !a.neg && b.neg:
		return 1
	case a.mag == b.mag:
		return 0
	case a.neg == (a.mag > b.mag):
		return -1
	}
	return 1
}

// fbound is a bound of a float check.
type fbound struct {
	set bool
	v   float64
}

// tbound is a bound of a datetime check: the instant and how pydantic writes it.
type tbound struct {
	set  bool
	t    time.Time
	text string
}

// dbound is a bound of a timedelta check: microseconds and how pydantic writes it.
type dbound struct {
	set  bool
	us   int64
	text string
}

// constraintError is a definition mistake in the constraint tags of a node.
type constraintError struct{ err error }

func (e *constraintError) Error() string { return e.err.Error() }
func (e *constraintError) Unwrap() error { return e.err }

// consPlan returns the plan used to check values of t: the one built when the
// constraint tags were applied to the node (constrain.go), nil when t has none.
func (t *Type) consPlan() *constraintPlan { return t.cons }

// hasLengths reports whether the plan checks the length of a slice or map.
func (p *constraintPlan) hasLengths() bool { return p.minLen >= 0 || p.maxLen >= 0 }

func buildPlan(t *Type) (*constraintPlan, error) {
	cs := t.Constraints
	p := &constraintPlan{kind: t.Kind, minLen: -1, maxLen: -1}
	var errs []string
	fail := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	if cs.MinLength != nil {
		p.minLen = *cs.MinLength
	}
	if cs.MaxLength != nil {
		p.maxLen = *cs.MaxLength
	}
	switch t.Kind {
	case KindInt, KindUint:
		buildIntPlan(t, p, cs, fail)
	case KindFloat:
		buildFloatPlan(t, p, cs, fail)
	case KindString, KindText:
		if cs.Pattern != nil {
			re, err := compilePattern(*cs.Pattern)
			if err != nil {
				fail("tag \"pattern\": %v", err)
			}
			p.re, p.pattern = re, *cs.Pattern
		}
	case KindTime:
		buildTimePlan(p, cs, fail)
	case KindDuration:
		buildDurationPlan(p, cs, fail)
	}
	if len(errs) > 0 {
		return nil, &constraintError{err: fmt.Errorf("%s", strings.Join(errs, "; "))}
	}
	return p, nil
}

// intBoundOf converts a tag number to an integer bound the way pydantic's
// validate_as_int does for an int schema: an integer of any size, or a float with no
// fractional part ("'gt' must be coercible to an integer" otherwise). A bound beyond
// the Go type is fine: the type's own range is the tighter one.
func intBoundOf(tag string, n *reflectx.Number) (ibound, error) {
	if n.IsInt {
		return mkBound(n.Int), nil
	}
	if b, ok := new(big.Int).SetString(n.Raw, 10); ok { // an integer beyond int64
		return boundOfBig(b), nil
	}
	f := n.Float
	if f != math.Trunc(f) {
		return ibound{}, fmt.Errorf("tag %q: %s is not an integer (pydantic: '%s' must be coercible to an integer)", tag, n.Raw, tag)
	}
	b, _ := new(big.Float).SetFloat64(f).Int(nil)
	return boundOfBig(b), nil
}

func buildIntPlan(t *Type, p *constraintPlan, cs *reflectx.Constraints, fail func(string, ...any)) {
	var typeLo, typeHi ibound
	if t.Kind == KindInt {
		typeLo, typeHi = mkBound(minInt64(t.Bits)), mkBound(maxInt64(t.Bits))
	} else {
		typeLo, typeHi = ibound{set: true}, ibound{set: true, mag: maxUint64(t.Bits)}
	}
	conv := func(tag string, n *reflectx.Number) ibound {
		if n == nil {
			return ibound{}
		}
		b, err := intBoundOf(tag, n)
		if err != nil {
			fail("%v", err)
		}
		return b
	}
	le, ge := conv("le", cs.Le), conv("ge", cs.Ge)
	p.lt, p.gt = conv("lt", cs.Lt), conv("gt", cs.Gt)
	p.le, p.ge = typeHi, typeLo
	if le.set && cmpBound(le, typeHi) <= 0 {
		p.le = le
	}
	if ge.set && cmpBound(ge, typeLo) >= 0 {
		p.ge = ge
	}
	if cs.MultipleOf != nil {
		m := conv("multiple_of", cs.MultipleOf)
		if m.set && (m.neg || (m.big == nil && m.mag == 0)) {
			fail("tag \"multiple_of\": %s must be greater than 0", cs.MultipleOf.Raw)
		} else if m.set {
			p.mult = m
		}
	}
}

func buildFloatPlan(t *Type, p *constraintPlan, cs *reflectx.Constraints, fail func(string, ...any)) {
	conv := func(n *reflectx.Number) fbound {
		if n == nil {
			return fbound{}
		}
		return fbound{set: true, v: n.Float}
	}
	p.fle, p.flt, p.fge, p.fgt = conv(cs.Le), conv(cs.Lt), conv(cs.Ge), conv(cs.Gt)
	p.f32 = t.Bits == 32
	if cs.MultipleOf != nil {
		p.fmult = conv(cs.MultipleOf)
		if m := p.fmult.v; math.IsNaN(m) || math.IsInf(m, 0) || m <= 0 {
			fail("tag \"multiple_of\": %s must be a finite number greater than 0", cs.MultipleOf.Raw)
		}
	}
}

// dateTimeBound reads a tag number as pydantic reads a number given as the bound
// of a datetime: a Unix timestamp in seconds (milliseconds above 2e10), UTC.
func dateTimeBound(tag string, n *reflectx.Number, fail func(string, ...any)) tbound {
	if n == nil {
		return tbound{}
	}
	var dt spDateTime
	var e spErr
	if n.IsInt {
		dt, e = spFromTimestamp(n.Int, 0, spInfer)
	} else {
		dt, e = spFromFloat(n.Float)
	}
	if e != spOK || dt.date.year == 0 {
		fail("tag %q: %s is not a valid Unix timestamp for a datetime bound", tag, n.Raw)
		return tbound{}
	}
	return tbound{set: true, t: dt.goTime(), text: dt.display()}
}

func buildTimePlan(p *constraintPlan, cs *reflectx.Constraints, fail func(string, ...any)) {
	p.tle = dateTimeBound("le", cs.Le, fail)
	p.tlt = dateTimeBound("lt", cs.Lt, fail)
	p.tge = dateTimeBound("ge", cs.Ge, fail)
	p.tgt = dateTimeBound("gt", cs.Gt, fail)
}

// display writes a datetime the way speedate's Display does for a UTC datetime:
// 2020-01-01T00:00:00Z, with ".ffffff" when there are microseconds.
func (dt spDateTime) display() string {
	s := fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d", dt.date.year, dt.date.month, dt.date.day,
		dt.time.hour, dt.time.minute, dt.time.second)
	if dt.time.micro != 0 {
		s += fmt.Sprintf(".%06d", dt.time.micro)
	}
	switch {
	case !dt.time.hasTZ:
	case dt.time.tz == 0:
		s += "Z"
	default:
		sign, off := '+', dt.time.tz
		if off < 0 {
			sign, off = '-', -off
		}
		s += fmt.Sprintf("%c%02d:%02d", sign, off/3600, off%3600/60)
	}
	return s
}

// durationBound reads a tag number as pydantic reads a number given as the bound
// of a timedelta: seconds.
func durationBound(tag string, n *reflectx.Number, fail func(string, ...any)) dbound {
	if n == nil {
		return dbound{}
	}
	var sd spDuration
	var e spErr
	if n.IsInt {
		sd, e = durationFromSeconds(n.Int)
	} else {
		sd, e = durationFromFloat(n.Float)
	}
	secs := uint64(sd.day)*86400 + uint64(sd.second)
	const maxSecs = math.MaxInt64/1_000_000 - 1
	if e != spOK || secs > maxSecs {
		fail("tag %q: %s seconds is out of the range supported for a duration bound", tag, n.Raw)
		return dbound{}
	}
	us := int64(secs*1_000_000 + uint64(sd.microus))
	if !sd.positive {
		us = -us
	}
	return dbound{set: true, us: us, text: humanTimedelta(us)}
}

func buildDurationPlan(p *constraintPlan, cs *reflectx.Constraints, fail func(string, ...any)) {
	p.dle = durationBound("le", cs.Le, fail)
	p.dlt = durationBound("lt", cs.Lt, fail)
	p.dge = durationBound("ge", cs.Ge, fail)
	p.dgt = durationBound("gt", cs.Gt, fail)
	if cs.MultipleOf != nil {
		m := durationBound("multiple_of", cs.MultipleOf, fail)
		if m.set && m.us <= 0 {
			fail("tag \"multiple_of\": %s must be greater than 0", cs.MultipleOf.Raw)
		}
		p.dmult = m.us
	}
}

var patternCache sync.Map // pattern text -> *patternEntry

type patternEntry struct {
	re  *regexp.Regexp
	err error
}

// compilePattern compiles a pattern tag with \d, \w and \s read as Unicode
// classes (lax_pattern.go). The result is cached by the text of the pattern.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	if e, ok := patternCache.Load(pattern); ok {
		pe := e.(*patternEntry)
		return pe.re, pe.err
	}
	var (
		re  *regexp.Regexp
		err = rejectQuoting(pattern)
	)
	if err == nil {
		re, err = regexp.Compile(unicodeClasses(pattern))
	}
	if err != nil {
		err = fmt.Errorf("pattern %q does not compile: %v", pattern, err)
		re = nil
	}
	e, _ := patternCache.LoadOrStore(pattern, &patternEntry{re: re, err: err})
	pe := e.(*patternEntry)
	return pe.re, pe.err
}

// pyInt is a Python int as the integer checks see it: a sign and a magnitude;
// huge means the magnitude does not fit a uint64 (bv then holds the value, when
// the check needs it: multiple_of).
type pyInt struct {
	neg, huge bool
	mag       uint64
	bv        *big.Int
}

func pyIntOfInt64(i int64) pyInt {
	if i < 0 {
		return pyInt{neg: true, mag: -uint64(i)}
	}
	return pyInt{mag: uint64(i)}
}

func pyIntOfUint64(u uint64) pyInt { return pyInt{mag: u} }

func pyIntOfBig(b *big.Int) pyInt {
	abs := new(big.Int).Abs(b)
	if abs.IsUint64() {
		return pyInt{neg: b.Sign() < 0, mag: abs.Uint64()}
	}
	return pyInt{neg: b.Sign() < 0, huge: true, bv: b}
}

// pyIntOfLax converts a parsed integer string; s is the string it came from.
func pyIntOfLax(v laxInt, s string) pyInt {
	if !v.big {
		return pyInt{neg: v.neg && v.mag != 0, mag: v.mag}
	}
	txt := s
	if _, st := jiterInt(s); st != intOK {
		txt, _ = cleanIntStr(s)
	}
	b, _ := new(big.Int).SetString(txt, 10)
	return pyInt{neg: v.neg, huge: true, bv: b}
}

// cmp compares v with a bound (-1, 0 or 1 for v less than, equal to, greater than b).
func (v pyInt) cmp(b ibound) int {
	if b.big != nil {
		if v.huge {
			return v.bv.Cmp(b.big)
		}
		if b.neg {
			return 1
		}
		return -1
	}
	if v.huge {
		if v.neg {
			return -1
		}
		return 1
	}
	switch {
	case v.neg && !b.neg:
		return -1
	case !v.neg && b.neg:
		return 1
	case v.mag == b.mag:
		return 0
	case v.neg == (v.mag > b.mag):
		return -1
	}
	return 1
}
