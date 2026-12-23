package jsonx

import (
	"errors"
	"math"
	"strconv"
)

// errNonFinite is returned for NaN and +/-Inf, mirroring Python's
// json.dumps(allow_nan=False) which raises ValueError.
var errNonFinite = errors.New("jsonx: out of range float values are not JSON compliant")

// AppendPyFloat appends f formatted like Python's repr(float), which is what
// json.dumps emits for a float: the shortest round-trip digits, always with a
// fractional part ("1.0"), and exponent notation ("1e+16", "1e-05") only when
// the decimal exponent is below -4 or at least 16.
//
// It returns an error and leaves dst unchanged for NaN and +/-Inf
// (json.dumps with allow_nan=False). FastAPI uses this format for numbers that
// pass through jsonable_encoder and JSONResponse, e.g. "minimum": 1.0 in
// OpenAPI documents.
func AppendPyFloat(dst []byte, f float64) ([]byte, error) {
	return appendPyFloat(dst, f, 64)
}

func appendPyFloat(dst []byte, f float64, bits int) ([]byte, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return dst, errNonFinite
	}
	var scratch [32]byte
	// Shortest representation in the form d.ddde+XX, which is cheap to take apart.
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

	if neg {
		dst = append(dst, '-')
	}
	if exp >= 16 || exp < -4 {
		dst = append(dst, ds[0])
		if n > 1 {
			dst = append(dst, '.')
			dst = append(dst, ds[1:]...)
		}
		dst = append(dst, 'e')
		if exp < 0 {
			dst = append(dst, '-')
			exp = -exp
		} else {
			dst = append(dst, '+')
		}
		if exp < 10 {
			dst = append(dst, '0')
		}
		return strconv.AppendInt(dst, int64(exp), 10), nil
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
	return dst, nil
}
