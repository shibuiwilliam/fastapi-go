package schema

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

var errNonFiniteFloat = errors.New("out of range float values are not JSON compliant")

// appendFloat appends f the way the two Python writers do, picked by py.
//
// Both write the shortest digits that round-trip and always a fractional part
// ("1.0"); they differ in where the exponent form starts and how it is padded
// (checked against pydantic-core 2.50.5 and CPython 3.13):
//
//	value   pydantic-core (py=false)   json.dumps (py=true)
//	1e15    1000000000000000.0         1000000000000000.0
//	1e16    1e+16                      1e+16
//	1e-5    0.00001                    1e-05
//	1.5e-5  0.000015                   1.5e-05
//	1e-6    1e-6                       1e-06
//	1e-10   1e-10                      1e-10
//
// For NaN and +/-Inf the pydantic-core writer produces null
// (ser_json_inf_nan="null") and json.dumps(allow_nan=False) fails.
func appendFloat(dst []byte, f float64, bits int, py bool) ([]byte, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		if py {
			return dst, errNonFiniteFloat
		}
		return append(dst, "null"...), nil
	}
	return appendFloatDigits(dst, f, bits, py), nil
}

// appendFloatDigits formats a finite float; see appendFloat.
func appendFloatDigits(dst []byte, f float64, bits int, py bool) []byte {
	if bits == 64 {
		// Fast path: in [lo, 1e16) the shortest digits are written positionally,
		// which strconv does directly (zero needs no check: it is positional too).
		lo := 1e-5 // pydantic-core
		if py {
			lo = 1e-4
		}
		if a := math.Abs(f); a == 0 || (a >= lo && a < 1e16) {
			n := len(dst)
			dst = strconv.AppendFloat(dst, f, 'f', -1, 64)
			for _, c := range dst[n:] {
				if c == '.' {
					return dst
				}
			}
			return append(dst, '.', '0')
		}
	}
	if py && bits == 64 {
		// The exponent form of repr(): jsonx has it.
		dst, _ = jsonx.AppendPyFloat(dst, f)
		return dst
	}
	// Left here: float32 (jsonx formats float64 only) and the pydantic-core variant
	// of the exponent rules (it starts at 1e-6 and does not pad), which jsonx does
	// not have. Shortest representation as d.ddde+XX, which is cheap to take apart.
	var scratch [32]byte
	e := strconv.AppendFloat(scratch[:0], f, 'e', -1, bits)
	neg := e[0] == '-'
	if neg {
		e = e[1:]
	}
	epos := 1
	for e[epos] != 'e' {
		epos++
	}
	exp, _ := strconv.Atoi(string(e[epos+1:]))
	var digits [24]byte
	n := copy(digits[:], e[:1])
	if epos > 1 { // skip the '.'
		n += copy(digits[n:], e[2:epos])
	}
	ds := digits[:n]

	low := -5 // pydantic-core: the exponent form starts at 1e-6
	if py {
		low = -4 // repr(): it starts at 1e-5
	}
	if neg {
		dst = append(dst, '-')
	}
	if exp >= 16 || exp < low {
		dst = append(dst, ds[0])
		if n > 1 {
			dst = append(dst, '.')
			dst = append(dst, ds[1:]...)
		}
		dst = append(dst, 'e')
		if exp < 0 {
			dst = append(dst, '-')
			exp = -exp
			if py && exp < 10 {
				dst = append(dst, '0')
			}
		} else {
			dst = append(dst, '+')
		}
		return strconv.AppendInt(dst, int64(exp), 10)
	}
	decpt := exp + 1
	switch {
	case decpt <= 0:
		dst = append(dst, '0', '.')
		for range -decpt {
			dst = append(dst, '0')
		}
		dst = append(dst, ds...)
	case decpt >= n:
		dst = append(dst, ds...)
		for range decpt - n {
			dst = append(dst, '0')
		}
		dst = append(dst, '.', '0')
	default:
		dst = append(dst, ds[:decpt]...)
		dst = append(dst, '.')
		dst = append(dst, ds[decpt:]...)
	}
	return dst
}

// appendTimeISO appends t as a quoted ISO 8601 string. pydanticStyle selects
// pydantic's datetime serializer (offset 0 is "Z", the offset is cut to minutes)
// over datetime.isoformat() (offset 0 is "+00:00", seconds of the offset are
// kept). Both write the fractional seconds as six digits, and only when they are
// not zero; nanoseconds are cut to the microseconds Python's datetime holds. A
// naive time (Location() == NaiveLocation) is written without an offset.
func appendTimeISO(dst []byte, t time.Time, pydanticStyle bool) ([]byte, error) {
	y := t.Year()
	if y < 1 || y > 9999 {
		return dst, fmt.Errorf("year %d is out of range for a datetime (1..9999)", y)
	}
	dst = append(dst, '"')
	dst = t.AppendFormat(dst, "2006-01-02T15:04:05")
	if us := t.Nanosecond() / 1000; us != 0 {
		dst = append(dst, '.')
		for div := 100000; div > 0; div /= 10 {
			dst = append(dst, byte('0'+us/div%10))
		}
	}
	_, off := t.Zone()
	switch {
	case t.Location() == NaiveLocation:
		// a datetime without tzinfo has no offset (lax.go: NaiveLocation)
	case off == 0 && pydanticStyle:
		dst = append(dst, 'Z')
	default:
		sign := byte('+')
		if off < 0 {
			sign, off = '-', -off
		}
		dst = append(dst, sign, byte('0'+off/36000), byte('0'+off/3600%10), ':', byte('0'+off%3600/600), byte('0'+off%600/60))
		if s := off % 60; s != 0 && !pydanticStyle {
			dst = append(dst, ':', byte('0'+s/10), byte('0'+s%10))
		}
	}
	return append(dst, '"'), nil
}

// appendDurationISO appends d as a quoted ISO 8601 duration the way pydantic
// (speedate) writes a timedelta: "PT1M30S", "P1D", "P1Y35D" (a year is 365 days),
// "-PT0.001S", "PT0S". The fraction is written in microseconds without trailing
// zeros; anything below a microsecond is cut.
func appendDurationISO(dst []byte, d time.Duration) []byte {
	neg := d < 0
	// uint64(-d) is exact for math.MinInt64 too.
	abs := uint64(d)
	if neg {
		abs = -abs
	}
	us := abs / 1000
	days := us / (86400 * 1e6)
	us %= 86400 * 1e6
	years := days / 365
	days %= 365
	secs, frac := us/1e6, us%1e6

	dst = append(dst, '"')
	if neg && (years != 0 || days != 0 || secs != 0 || frac != 0) {
		dst = append(dst, '-')
	}
	dst = append(dst, 'P')
	if years == 0 && days == 0 && secs == 0 && frac == 0 {
		return append(dst, "T0S\""...)
	}
	if years != 0 {
		dst = strconv.AppendUint(dst, years, 10)
		dst = append(dst, 'Y')
	}
	if days != 0 {
		dst = strconv.AppendUint(dst, days, 10)
		dst = append(dst, 'D')
	}
	if secs != 0 || frac != 0 {
		dst = append(dst, 'T')
		if h := secs / 3600; h != 0 {
			dst = strconv.AppendUint(dst, h, 10)
			dst = append(dst, 'H')
		}
		if m := secs % 3600 / 60; m != 0 {
			dst = strconv.AppendUint(dst, m, 10)
			dst = append(dst, 'M')
		}
		if s := secs % 60; s != 0 || frac != 0 {
			dst = strconv.AppendUint(dst, s, 10)
			if frac != 0 {
				dst = append(dst, '.')
				var f [6]byte
				for i := 5; i >= 0; i-- {
					f[i] = byte('0' + frac%10)
					frac /= 10
				}
				end := 6
				for f[end-1] == '0' {
					end--
				}
				dst = append(dst, f[:end]...)
			}
			dst = append(dst, 'S')
		}
	}
	return append(dst, '"')
}

// durationSeconds is timedelta.total_seconds(): the microseconds divided by 10**6
// (correctly rounded), with the sub-microsecond part cut.
func durationSeconds(d time.Duration) float64 {
	return float64(int64(d)/1000) / 1e6
}

// validJSONNumber reports whether s is exactly one JSON number literal.
func validJSONNumber(s string) bool {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	switch {
	case i < len(s) && s[i] == '0':
		i++
	case i < len(s) && s[i] >= '1' && s[i] <= '9':
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	default:
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		if i >= len(s) || s[i] < '0' || s[i] > '9' {
			return false
		}
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if i >= len(s) || s[i] < '0' || s[i] > '9' {
			return false
		}
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	}
	return i == len(s)
}
