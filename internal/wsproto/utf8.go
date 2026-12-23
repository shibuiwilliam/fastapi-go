package wsproto

import "unicode/utf8"

// utf8Validator validates a UTF-8 stream that arrives in arbitrary chunks.
// It reports invalid input as early as the offending byte is seen, which RFC
// 6455 section 8.1 allows ("fail fast"). The zero value is ready to use.
type utf8Validator struct {
	pending [utf8.UTFMax]byte
	n       int // bytes of an incomplete sequence held in pending
}

// write consumes p and reports whether the stream is still valid.
func (v *utf8Validator) write(p []byte) bool {
	// Complete a sequence left over from the previous chunk.
	for v.n > 0 && len(p) > 0 {
		v.pending[v.n] = p[0]
		v.n++
		p = p[1:]
		if utf8.FullRune(v.pending[:v.n]) {
			r, size := utf8.DecodeRune(v.pending[:v.n])
			if r == utf8.RuneError && size <= 1 {
				return false
			}
			v.n = 0
		}
	}
	if len(p) == 0 {
		return true
	}
	// Hold back an incomplete sequence at the end of p.
	head := p
	for i := len(p) - 1; i >= 0 && i >= len(p)-(utf8.UTFMax-1); i-- {
		if !utf8.RuneStart(p[i]) {
			continue
		}
		if !utf8.FullRune(p[i:]) {
			v.n = copy(v.pending[:], p[i:])
			head = p[:i]
		}
		break
	}
	return utf8.Valid(head)
}

// complete reports whether the stream ended on a character boundary.
func (v *utf8Validator) complete() bool { return v.n == 0 }
