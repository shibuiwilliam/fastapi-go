package routing

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
)

// This file reproduces how CPython parses numbers from text: int(str) and
// float(str) accept surrounding whitespace, a sign, any Unicode decimal digit
// (category Nd) and single underscores between digits.

// isPySpace is str.isspace for one rune.
func isPySpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// decimalValue returns the value of a Unicode decimal digit (category Nd).
// The digits of Nd come in runs of ten starting at zero, so the value is the
// offset from the start of the table range modulo ten.
func decimalValue(r rune) (int, bool) {
	if r >= '0' && r <= '9' {
		return int(r - '0'), true
	}
	if r < 0x80 || !unicode.Is(unicode.Nd, r) {
		return 0, false
	}
	for _, rg := range unicode.Nd.R16 {
		if r >= rune(rg.Lo) && r <= rune(rg.Hi) {
			return int(r-rune(rg.Lo)) % 10, true
		}
	}
	for _, rg := range unicode.Nd.R32 {
		if r >= rune(rg.Lo) && r <= rune(rg.Hi) {
			return int(r-rune(rg.Lo)) % 10, true
		}
	}
	return 0, false
}

// digitPart reads digit ("_"? digit)* at s[i:] and appends the digits as ASCII
// to out. It reports the new offset and whether at least one digit was read;
// a stray or trailing underscore ends the part before it (the caller then
// fails on the leftover).
func digitPart(s []rune, i int, out []byte) (int, []byte, bool) {
	n := 0
	for i < len(s) {
		if d, ok := decimalValue(s[i]); ok {
			out = append(out, byte('0'+d))
			i++
			n++
			continue
		}
		if s[i] == '_' && n > 0 && i+1 < len(s) {
			if _, ok := decimalValue(s[i+1]); ok {
				i++
				continue
			}
		}
		break
	}
	return i, out, n > 0
}

func trimPy(s string) []rune {
	return []rune(strings.TrimFunc(s, isPySpace))
}

// parsePyInt is int(s) for a str: sign, Unicode digits, underscores.
func parsePyInt(s string) (*big.Int, bool) {
	r := trimPy(s)
	i := 0
	neg := false
	if i < len(r) && (r[i] == '+' || r[i] == '-') {
		neg = r[i] == '-'
		i++
	}
	digits, out, ok := digitPart(r, i, nil)
	if !ok || digits != len(r) {
		return nil, false
	}
	b, ok := new(big.Int).SetString(string(out), 10)
	if !ok {
		return nil, false
	}
	if neg {
		b.Neg(b)
	}
	return b, true
}

// parsePyFloat is float(s) for a str: whitespace, sign, inf / infinity / nan
// in any case, or a decimal with optional fraction and exponent whose digits
// may be any Unicode decimal digits with underscores between them. Values out
// of range become +/-Inf like in Python.
func parsePyFloat(s string) (float64, bool) {
	r := trimPy(s)
	i := 0
	neg := false
	if i < len(r) && (r[i] == '+' || r[i] == '-') {
		neg = r[i] == '-'
		i++
	}
	switch strings.ToLower(string(r[i:])) {
	case "inf", "infinity":
		if neg {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	case "nan":
		return math.NaN(), true
	}
	var out []byte
	if neg {
		out = append(out, '-')
	}
	var ok bool
	var intOK, fracOK bool
	i, out, intOK = digitPart(r, i, out)
	if i < len(r) && r[i] == '.' {
		out = append(out, '.')
		i++
		i, out, fracOK = digitPart(r, i, out)
	}
	if !intOK && !fracOK {
		return 0, false
	}
	if i < len(r) && (r[i] == 'e' || r[i] == 'E') {
		out = append(out, 'e')
		i++
		if i < len(r) && (r[i] == '+' || r[i] == '-') {
			out = append(out, byte(r[i]))
			i++
		}
		i, out, ok = digitPart(r, i, out)
		if !ok {
			return 0, false
		}
	}
	if i != len(r) {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(out), 64)
	if err != nil && f == 0 {
		return 0, false
	}
	return f, true
}
