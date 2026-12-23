package jsonx

import (
	"math"
	"testing"
)

func TestAppendPyFloat(t *testing.T) {
	t.Parallel()
	// Expected values are Python 3 repr(float) outputs, which json.dumps uses.
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{1, "1.0"},
		{-1, "-1.0"},
		{0.1, "0.1"},
		{0.5, "0.5"},
		{100, "100.0"},
		{12345.678, "12345.678"},
		{1e15, "1000000000000000.0"},
		{1e16, "1e+16"},
		{1.2345678901234568e17, "1.2345678901234568e+17"},
		{1e22, "1e+22"},
		{1.5e300, "1.5e+300"},
		{0.0001, "0.0001"},
		{0.00001, "1e-05"},
		{0.000123, "0.000123"},
		{1.5e-7, "1.5e-07"},
		{5e-324, "5e-324"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
		{123456789012345.0, "123456789012345.0"},
		{9007199254740993, "9007199254740992.0"},
	}
	for _, tt := range tests {
		got, err := AppendPyFloat(nil, tt.in)
		if err != nil {
			t.Fatalf("AppendPyFloat(%v): %v", tt.in, err)
		}
		if string(got) != tt.want {
			t.Errorf("AppendPyFloat(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestAppendPyFloatNonFinite(t *testing.T) {
	t.Parallel()
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := AppendPyFloat([]byte("x"), f); err == nil {
			t.Errorf("AppendPyFloat(%v): want error", f)
		}
	}
}

func TestAppendPyFloat_KeepsDstOnError(t *testing.T) {
	t.Parallel()
	got, err := AppendPyFloat([]byte("ab"), math.NaN())
	if err == nil || string(got) != "ab" {
		t.Fatalf("got %q, %v", got, err)
	}
}
