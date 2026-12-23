package schema

import (
	"strconv"
	"strings"
	"unicode"
)

// laxDecimal reads a str the way pydantic builds a Decimal from it
// (Decimal(str)): optional space, sign, digits with an optional fraction and
// exponent, with underscores anywhere and any Unicode decimal digit
// accepted. The result is the text Python's str(Decimal) prints. The Go standard
// library has no decimal type, so the schema package has no Kind for it; this
// converter is what a decimal type would use (decimal_parsing; "inf" and "nan" are
// finite_number errors because allow_inf_nan is off for Decimal).
func laxDecimal(s string) (string, *ErrorDetail) {
	body, neg := decimalNormalize(s), false
	switch {
	case strings.HasPrefix(body, "+"):
		body = body[1:]
	case strings.HasPrefix(body, "-"):
		body, neg = body[1:], true
	}
	lower := strings.ToLower(body)
	switch {
	case lower == "inf" || lower == "infinity":
		return "", errDetail("finite_number", s)
	case strings.HasPrefix(lower, "nan") || strings.HasPrefix(lower, "snan"):
		if asciiDigits(strings.TrimPrefix(strings.TrimPrefix(lower, "s"), "nan")) {
			return "", errDetail("finite_number", s)
		}
		return "", errDetail("decimal_parsing", s)
	}
	// digits [. digits] [e [+-] digits]
	mant, exp := body, 0
	if i := strings.IndexAny(body, "eE"); i >= 0 {
		mant = body[:i]
		e := body[i+1:]
		sign := 1
		if strings.HasPrefix(e, "+") {
			e = e[1:]
		} else if strings.HasPrefix(e, "-") {
			e, sign = e[1:], -1
		}
		if e == "" || len(e) > 9 || !asciiDigits(e) {
			return "", errDetail("decimal_parsing", s)
		}
		n, _ := strconv.Atoi(e)
		exp = n * sign
	}
	intPart, frac, _ := strings.Cut(mant, ".")
	if (intPart == "" && frac == "") || !asciiDigits(intPart) || !asciiDigits(frac) {
		return "", errDetail("decimal_parsing", s)
	}
	coef := strings.TrimLeft(intPart+frac, "0")
	if coef == "" {
		coef = "0"
	}
	return decimalString(neg, coef, exp-len(frac)), nil
}

func asciiDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDig(s[i]) {
			return false
		}
	}
	return true
}

// decimalNormalize trims space, maps Unicode decimal digits to ASCII and removes
// every underscore (Python's Decimal ignores them wherever they are).
func decimalNormalize(s string) string {
	s = trimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '_':
		case unicode.IsDigit(r):
			b.WriteByte('0' + byte(unicodeDigitValue(r)))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// unicodeDigitValue is the value of a Unicode decimal digit (category Nd). The
// decimal digits come in blocks of ten that start at zero; blocks can be adjacent
// (the mathematical digits U+1D7CE..U+1D7FF are five of them), so the value is the
// distance from the start of the run of Nd runes modulo ten.
func unicodeDigitValue(r rune) int {
	n := 0
	for unicode.IsDigit(r - 1) {
		r--
		n++
	}
	return n % 10
}

// decimalString is Decimal.__str__ (the to-scientific-string conversion).
func decimalString(neg bool, coef string, exp int) string {
	adjusted := exp + len(coef) - 1
	var out string
	if exp <= 0 && adjusted >= -6 {
		switch {
		case exp == 0:
			out = coef
		case len(coef) > -exp:
			out = coef[:len(coef)+exp] + "." + coef[len(coef)+exp:]
		default:
			out = "0." + strings.Repeat("0", -exp-len(coef)) + coef
		}
	} else {
		out = coef[:1]
		if len(coef) > 1 {
			out += "." + coef[1:]
		}
		sign := "+"
		if adjusted < 0 {
			sign, adjusted = "-", -adjusted
		}
		out += "E" + sign + strconv.Itoa(adjusted)
	}
	if neg {
		out = "-" + out
	}
	return out
}
