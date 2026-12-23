package core

import (
	str "strings"
)

// Split has grouped parameters and several unnamed results.
func Split(a, b string, n int) (string, error) { return a + b, nil }

// Divide has named results.
func Divide(num, den int) (q, r int, err error) { return 0, 0, nil }

// WithHook has nested func, map, slice, array and channel types.
func WithHook(fn func(a, b int) (ok bool), m map[string][]*Opt[int], arr [4]byte, ch chan<- struct{}) {
}

// Inline has anonymous interface and struct types in its signature.
func Inline(x interface{ Close() error }, y struct {
	A int
	B string
}) {
}

// Upper uses an import with an explicit alias.
func Upper(b *str.Builder) string { return str.ToUpper(b.String()) }

// Join has a parameter named like the aliased import it uses.
func Join(str string, b *str.Builder) string { return str + b.String() }

// Fixed takes an array whose length is a constant of the package.
func Fixed(a [FixedLen]int) {}

// FixedLen is the length used by Fixed.
const FixedLen = 3
