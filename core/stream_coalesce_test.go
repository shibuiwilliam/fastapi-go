package core

import "bytes"

// The response writer flushes when the producer has nothing ready or when enough
// bytes are waiting, not after every chunk, so the flushes of a fast stream are
// fewer than its chunks (FastAPI's golden files record one ASGI message per chunk).
// Neighbouring chunks may therefore arrive in one flush; what must not change is the
// byte stream and that no flush splits a chunk. coalescedEqual reports whether got is
// want with neighbouring chunks merged; coalescedPrefix whether want's bytes are the
// beginning of got's, with the same condition on the boundaries inside them.

func boundaries(chunks [][]byte) map[int]bool {
	m := map[int]bool{}
	n := 0
	for _, c := range chunks {
		n += len(c)
		m[n] = true
	}
	return m
}

func coalescedEqual(got, want [][]byte) bool {
	if !bytes.Equal(bytes.Join(got, nil), bytes.Join(want, nil)) {
		return false
	}
	wb := boundaries(want)
	n := 0
	for _, c := range got {
		n += len(c)
		if !wb[n] {
			return false
		}
	}
	return true
}

func coalescedPrefix(got, want [][]byte) bool {
	g, w := bytes.Join(got, nil), bytes.Join(want, nil)
	if !bytes.HasPrefix(g, w) {
		return false
	}
	wb := boundaries(want)
	n := 0
	for _, c := range got {
		n += len(c)
		if n <= len(w) && !wb[n] {
			return false
		}
	}
	return true
}
