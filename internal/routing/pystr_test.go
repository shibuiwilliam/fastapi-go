package routing

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

// Expectations were generated with CPython (str(), int(), float()) and are
// confirmed by testdata/starlette/golden.json (TestStarletteGolden).

func TestPyStr(t *testing.T) {
	t.Parallel()
	u := UUID{0xec, 0x38, 0xdf, 0x32, 0xce, 0xda, 0x4c, 0xfa, 0x9b, 0x4a, 0x1a, 0xeb, 0x94, 0xad, 0x55, 0x1a}
	for _, tc := range []struct {
		in   any
		want string
	}{
		{true, "True"},
		{false, "False"},
		{nil, "None"},
		{"abc", "abc"},
		{42, "42"},
		{int64(-7), "-7"},
		{uint8(9), "9"},
		{big.NewInt(1 << 40), "1099511627776"},
		{u, "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a"},
		{0.0, "0.0"},
		{1.0, "1.0"},
		{25.5, "25.5"},
		{123456789.12345679, "123456789.12345679"},
		{1e16, "1e+16"},
		{1e15, "1000000000000000.0"},
		{1e-5, "1e-05"},
		{0.0001, "0.0001"},
		{math.Inf(1), "inf"},
		{math.Inf(-1), "-inf"},
		{math.NaN(), "nan"},
		{float32(0.1), "0.1"},
		{float32(2.5), "2.5"},
	} {
		if got := pyStr(tc.in); got != tc.want {
			t.Errorf("pyStr(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := pyStr(math.Copysign(0, -1)); got != "-0.0" {
		t.Errorf("negative zero: %q", got)
	}
}

func TestPyIntParsing(t *testing.T) {
	t.Parallel()
	ok := map[string]string{
		"٣":          "3",  // ARABIC-INDIC DIGIT THREE
		"１２":         "12", // fullwidth
		"१२३":        "123",
		"1_0":        "10",
		"٣_٣":        "33",
		" 7 ":        "7",
		"\t\n+5\r":   "5",
		" 5 ":        "5",
		"-0":         "0",
		"007":        "7",
		"1_000_000":  "1000000",
		"\U0001D7D8": "0", // MATHEMATICAL DOUBLE-STRUCK DIGIT ZERO
		"\U0001D7E1": "9", // ... NINE (block starts at the range start)
	}
	for in, want := range ok {
		b, err := pyInt(in)
		if err != nil || b.String() != want {
			t.Errorf("pyInt(%q) = %v, %v; want %s", in, b, err, want)
		}
	}
	for _, in := range []string{"", " ", "_1", "1_", "1__0", "1 0", "+", "-", "+-1", "0x10", "1.0", "1e3", "٣x", "-_1", "1_-1", "a"} {
		if b, err := pyInt(in); err == nil || !strings.Contains(err.Error(), "invalid literal for int() with base 10") {
			t.Errorf("pyInt(%q) = %v, %v; want ValueError", in, b, err)
		}
	}
	// int() of a negative number is fine; the convertor then rejects it.
	if _, err := (IntegerConvertor{}).ToString("-٣"); err == nil || !strings.Contains(err.Error(), "Negative integers") {
		t.Errorf("got %v", err)
	}
	if s, err := (IntegerConvertor{}).ToString("٣"); err != nil || s != "3" {
		t.Errorf("got %q %v", s, err)
	}
}

func TestPyFloatParsing(t *testing.T) {
	t.Parallel()
	ok := map[string]float64{
		"1":         1,
		"1.5":       1.5,
		".5":        0.5,
		"5.":        5,
		"1e3":       1000,
		"1E+3":      1000,
		"1e-2":      0.01,
		"1_0.5":     10.5,
		"1_0e1_0":   1e11,
		"٣.٥":       3.5,
		" 2.5 ":     2.5,
		"+2.5":      2.5,
		"-2.5":      -2.5,
		"inf":       math.Inf(1),
		"+Inf":      math.Inf(1),
		"-INFINITY": math.Inf(-1),
		"infinity":  math.Inf(1),
		"1e999":     math.Inf(1),
		"0_0":       0,
	}
	for in, want := range ok {
		got, err := pyFloat(in)
		if err != nil || got != want {
			t.Errorf("pyFloat(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"nan", "NaN", "-nan", "+NAN"} {
		got, err := pyFloat(in)
		if err != nil || !math.IsNaN(got) {
			t.Errorf("pyFloat(%q) = %v, %v; want NaN", in, got, err)
		}
	}
	for _, in := range []string{"", "e5", "1e", "1e+", "1_", "_1", "1__0", "1_.5", "1._5", "1e_5", "1_e5", "0x10", "0x1p-2", "1.5.5", "--1", "in", "infin", "nann", "1 2", ".", "+.", "1,5", "٣x"} {
		if got, err := pyFloat(in); err == nil || !strings.Contains(err.Error(), "could not convert string to float") {
			t.Errorf("pyFloat(%q) = %v, %v; want ValueError", in, got, err)
		}
	}
}

func TestToStringPythonValues(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "/{a}/{b:float}/{c:int}")
	cases := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"a": true, "b": "inf", "c": "٣"}, ""}, // inf is not supported by the float convertor
		{map[string]any{"a": true, "b": " 1_0.5e1 ", "c": " 1_0 "}, "/True/105/10"},
		{map[string]any{"a": nil, "b": 0.0, "c": false}, "/None/0/0"},
		{map[string]any{"a": 0.0, "b": 1, "c": 2.9}, "/0.0/1/2"},
		{map[string]any{"a": math.Inf(-1), "b": float32(0.5), "c": 1}, "/-inf/0.5/1"},
		{map[string]any{"a": math.NaN(), "b": 2, "c": 3}, "/nan/2/3"},
	}
	for _, tc := range cases {
		got, err := p.URLPath(tc.in)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%v: want an error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%v = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestReplaceErrorOrderFollowsPattern(t *testing.T) {
	t.Parallel()
	// replace_params walks the placeholders left to right and stops at the
	// first value its convertor rejects.
	p := mustCompile(t, "/{x:int}/{y:float}/{z}")
	_, _, err := p.Replace(map[string]any{"z": "", "y": "nope", "x": "bad"})
	pe, ok := err.(*ParamError)
	if !ok || pe.Param != "x" {
		t.Errorf("err = %#v, want the error of x", err)
	}
	_, _, err = p.Replace(map[string]any{"z": "", "y": "nope", "x": 1})
	if pe, ok = err.(*ParamError); !ok || pe.Param != "y" {
		t.Errorf("err = %#v, want the error of y", err)
	}
}

func TestIntConvertorRejectsUUID(t *testing.T) {
	t.Parallel()
	// Python's int(uuid.UUID(...)) succeeds (UUID defines __int__); Go has no
	// matching value, so a UUID given to the int or float convertor is an error.
	// Known difference, see the golden test's "uuid-as-int" cases.
	for _, conv := range []string{"int", "float"} {
		c, _ := Default.Lookup(conv)
		if _, err := c.ToString(UUID{1}); err == nil {
			t.Errorf("%s convertor accepted a UUID", conv)
		}
	}
}
