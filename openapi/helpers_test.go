package openapi

import (
	"math"
	"math/big"
	"testing"
)

func bigInt(t testing.TB, s string) *big.Int {
	t.Helper()
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		t.Fatalf("bad integer %q", s)
	}
	return n
}

func negZero() float64 { return math.Copysign(0, -1) }
