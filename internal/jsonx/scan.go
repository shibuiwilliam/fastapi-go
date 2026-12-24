package jsonx

import (
	"bytes"
	"strconv"
	"unicode/utf8"
)

// Scanner reads a JSON document token by token, without building a value tree.
// It is for a decoder that fills a Go value straight from the bytes of a body
// (schema.Decoder.DecodeJSON): it follows the grammar and the string and number
// rules of [Parse], and it refuses (ok == false) whatever Parse would reject,
// but it does not say why. A caller that gets ok == false falls back to Parse,
// which reports the error.
//
// The Scanner also refuses what a straight decoder cannot represent the way
// Parse does: a document that starts with a byte order mark, and an integer
// that does not fit an int64 (Parse makes a *big.Int of it). Every method
// returns ok == false for input that is not the kind it was asked for, and none
// of them panics on malformed input.
//
// The Scanner counts the nesting of the arrays and objects it has entered, and
// refuses to go deeper than [MaxDepth], as Parse does (Skip reads the rest of a value
// from that depth). It is still meant for a document that the caller has already
// checked with [Valid]: on its own it does not check what it does not read (a
// member that is skipped is checked for syntax only as far as Skip reads it, and
// the end of the document is checked by AtEnd), and it never reports why it refuses.
//
// A Scanner is not safe for concurrent use.
type Scanner struct {
	p     parser
	depth int // arrays and objects entered and not yet closed
}

// NewScanner returns a Scanner for data, which must remain unchanged while it is
// used. ok is false for a document with a byte order mark and for one that is not
// valid UTF-8.
func NewScanner(data []byte) (s *Scanner, ok bool) {
	if bytes.HasPrefix(data, bom) || !utf8.Valid(data) {
		return nil, false
	}
	return &Scanner{p: parser{data: data}}, true
}

// NumKind says what Scanner.Number read.
type NumKind uint8

const (
	// NumInt is an integer literal that fits an int64.
	NumInt NumKind = iota
	// NumFloat is a literal with a fraction or an exponent.
	NumFloat
)

// Peek returns the next byte that is not white space, or 0 at the end of the
// data. It consumes only the white space.
func (s *Scanner) Peek() byte {
	p := &s.p
	p.skipWS()
	if p.pos >= len(p.data) {
		return 0
	}
	return p.data[p.pos]
}

// AtEnd reports whether only white space is left.
func (s *Scanner) AtEnd() bool {
	s.p.skipWS()
	return s.p.pos == len(s.p.data)
}

// BeginObject consumes the "{" that Peek reported.
func (s *Scanner) BeginObject() bool { return s.begin('{') }

// BeginArray consumes the "[" that Peek reported.
func (s *Scanner) BeginArray() bool { return s.begin('[') }

func (s *Scanner) begin(c byte) bool {
	if s.Peek() != c || s.depth >= MaxDepth {
		return false
	}
	s.p.pos++
	s.depth++
	return true
}

// ObjectNext moves to the next member of the object that BeginObject opened;
// pass first == true for the first call. When more is true, key is the member
// name, the Scanner is at its value, and the next call must read that value (or
// Skip it) first. When more is false the closing "}" was consumed. If escaped is
// true, key is the string literal with its quotes and escapes, to be decoded
// with UnescapeKey; otherwise it is the name's bytes, a slice of the data.
func (s *Scanner) ObjectNext(first bool) (key []byte, escaped, more, ok bool) {
	p := &s.p
	data := p.data
	p.skipWS()
	if p.pos >= len(data) {
		return nil, false, false, false
	}
	if first {
		if data[p.pos] == '}' {
			p.pos++
			s.depth--
			return nil, false, false, true
		}
	} else {
		switch data[p.pos] {
		case '}':
			p.pos++
			s.depth--
			return nil, false, false, true
		case ',':
			p.pos++
			p.skipWS()
		default:
			return nil, false, false, false
		}
	}
	if p.pos >= len(data) || data[p.pos] != '"' {
		return nil, false, false, false
	}
	begin := p.pos
	i, err := p.scanPlain(begin+1, begin)
	if err != nil {
		return nil, false, false, false
	}
	if data[i] == '"' {
		key = data[begin+1 : i]
		p.pos = i + 1
	} else {
		// A key with an escape: find its end by reading it, and give it back whole.
		p.pos = begin
		p.skip = true
		_, err := p.strString()
		p.skip = false
		if err != nil {
			return nil, false, false, false
		}
		key, escaped = data[begin:p.pos], true
	}
	p.skipWS()
	if p.pos >= len(data) || data[p.pos] != ':' {
		return nil, false, false, false
	}
	p.pos++
	p.skipWS()
	return key, escaped, true, true
}

// UnescapeKey decodes the key that ObjectNext returned with escaped == true.
func (s *Scanner) UnescapeKey(literal []byte) (string, bool) {
	q := parser{data: literal}
	if len(literal) == 0 || literal[0] != '"' {
		return "", false
	}
	k, err := q.strString()
	if err != nil || q.pos != len(literal) {
		return "", false
	}
	return k, true
}

// ArrayNext moves to the next element of the array that BeginArray opened; pass
// first == true for the first call. When more is true the Scanner is at the
// element. When more is false the closing "]" was consumed.
func (s *Scanner) ArrayNext(first bool) (more, ok bool) {
	p := &s.p
	data := p.data
	p.skipWS()
	if p.pos >= len(data) {
		return false, false
	}
	if first {
		if data[p.pos] == ']' {
			p.pos++
			s.depth--
			return false, true
		}
		return true, true
	}
	switch data[p.pos] {
	case ']':
		p.pos++
		s.depth--
		return false, true
	case ',':
		p.pos++
		p.skipWS()
		if p.pos >= len(data) || data[p.pos] == ']' {
			return false, false // a trailing comma
		}
		return true, true
	}
	return false, false
}

// ArrayLen returns the number of elements of the array the Scanner is at,
// without consuming it. ok is false when the array is malformed.
func (s *Scanner) ArrayLen() (n int, ok bool) {
	p := &s.p
	p.skipWS()
	save, saveDepth := p.pos, s.depth
	defer func() { p.pos, s.depth = save, saveDepth }()
	if !s.BeginArray() {
		return 0, false
	}
	for first := true; ; first = false {
		more, ok := s.ArrayNext(first)
		if !ok {
			return 0, false
		}
		if !more {
			return n, true
		}
		if !s.Skip() {
			return 0, false
		}
		n++
	}
}

// Skip consumes one value of any kind, checking its syntax and its depth (counted
// from the depth the Scanner is at).
func (s *Scanner) Skip() bool {
	p := &s.p
	p.skipWS()
	p.skip = true
	_, err := p.value(s.depth)
	p.skip = false
	return err == nil
}

// String reads the string literal the Scanner is at and returns its value (the
// escapes decoded, a lone surrogate escape as U+FFFD, as Parse does).
func (s *Scanner) String() (string, bool) {
	p := &s.p
	p.skipWS()
	if p.pos >= len(p.data) || p.data[p.pos] != '"' {
		return "", false
	}
	str, err := p.strString()
	return str, err == nil
}

// Literal consumes the word (true, false or null) the Scanner is at.
func (s *Scanner) Literal(word string) bool {
	p := &s.p
	p.skipWS()
	if !bytes.HasPrefix(p.data[p.pos:], []byte(word)) {
		return false
	}
	p.pos += len(word)
	return true
}

// Number reads the number the Scanner is at. For NumInt the value is i; for
// NumFloat it is f (a literal outside the float64 range is +Inf or -Inf, as in
// Parse). An integer outside the int64 range is not read (ok is false).
func (s *Scanner) Number() (kind NumKind, i int64, f float64, ok bool) {
	p := &s.p
	p.skipWS()
	if p.pos >= len(p.data) {
		return 0, 0, 0, false
	}
	if c := p.data[p.pos]; c != '-' && (c < '0' || c > '9') {
		return 0, 0, 0, false
	}
	start, intEnd, end, isFloat, err := p.scanNumber()
	if err != nil {
		return 0, 0, 0, false
	}
	if isFloat {
		f, _ = strconv.ParseFloat(string(p.data[start:end]), 64)
		return NumFloat, 0, f, true
	}
	lit := p.data[start:intEnd]
	digits := lit
	if lit[0] == '-' {
		digits = lit[1:]
	}
	if len(digits) <= 18 {
		for _, c := range digits {
			i = i*10 + int64(c-'0')
		}
		if lit[0] == '-' {
			i = -i
		}
		return NumInt, i, 0, true
	}
	n, err := strconv.ParseInt(string(lit), 10, 64)
	if err != nil {
		return 0, 0, 0, false
	}
	return NumInt, n, 0, true
}
