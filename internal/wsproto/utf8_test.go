package wsproto

import (
	"math/rand/v2"
	"testing"
	"unicode/utf8"
)

func TestUTF8ValidatorMatchesStdlib(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(7, 9))
	samples := [][]byte{
		[]byte("plain ascii"),
		[]byte("héllo wörld ✓ 世界 😀"),
		{0xff}, {0xc0, 0x80}, {0xe2, 0x82}, {0xe2, 0x82, 0xac}, {0xf4, 0x90, 0x80, 0x80},
		{0xed, 0xa0, 0x80}, {0xf0, 0x9f, 0x98}, {0xf0, 0x9f, 0x98, 0x80, 0x80},
	}
	for i := 0; i < 2000; i++ {
		b := make([]byte, rng.IntN(12))
		for j := range b {
			switch rng.IntN(3) {
			case 0:
				b[j] = byte(rng.Uint32())
			case 1:
				b[j] = "é世😀a"[rng.IntN(len("é世😀a"))]
			default:
				b[j] = 'a'
			}
		}
		samples = append(samples, b)
	}
	for _, s := range samples {
		want := utf8.Valid(s)
		for trial := 0; trial < 5; trial++ {
			var v utf8Validator
			ok := true
			rest := s
			for len(rest) > 0 && ok {
				n := rng.IntN(len(rest) + 1)
				ok = v.write(rest[:n])
				rest = rest[n:]
			}
			if ok {
				ok = v.complete()
			}
			if ok != want {
				t.Fatalf("%q: got %v want %v", s, ok, want)
			}
		}
	}
}

func TestUTF8ValidatorFailsEarly(t *testing.T) {
	t.Parallel()
	var v utf8Validator
	if v.write([]byte{0xff}) {
		t.Fatal("0xff must fail immediately")
	}
	v = utf8Validator{}
	if !v.write([]byte{0xe2}) || !v.write([]byte{0x82}) || v.write([]byte{'a'}) {
		t.Fatal("broken sequence must fail on the byte that breaks it")
	}
}
