package jsonx

import "bytes"

// StripNulls returns data as compact JSON with every object member whose value
// is null removed, recursively. Array elements are never removed, so
// [null,{"a":null}] becomes [null,{}], and an object whose members all vanish
// stays as {}. This matches jsonable_encoder(exclude_none=True), which FastAPI
// applies to the OpenAPI document. Numbers and strings are copied verbatim.
//
// Repeated keys follow Python dict semantics: the first position and the last
// value win, so {"a":1,"a":null} becomes {} and {"a":null,"a":1} becomes
// {"a":1}.
//
// data must be well-formed; otherwise the same errors as [Parse] are returned.
// The result never aliases data.
func StripNulls(data []byte) ([]byte, error) {
	p, err := newParser(data, false, true)
	if err != nil {
		return nil, err
	}
	p.members = make([]member, 0, 32)
	p.skipWS()
	out, err := p.strip(make([]byte, 0, len(p.data)), 0)
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.pos != len(p.data) {
		return nil, p.fail("Extra data", p.pos)
	}
	return out, nil
}

var nullLit = []byte("null")

// strip parses the value at p.pos (the parser is in skip mode) and appends its
// compact form, minus null members, to dst.
func (p *parser) strip(dst []byte, depth int) ([]byte, error) {
	if p.pos >= len(p.data) {
		return dst, p.fail(msgValue, p.pos)
	}
	switch p.data[p.pos] {
	case '{':
		return p.stripObject(dst, depth)
	case '[':
		return p.stripArray(dst, depth)
	}
	start := p.pos
	if _, err := p.value(depth); err != nil {
		return dst, err
	}
	return append(dst, p.data[start:p.pos]...), nil
}

// member records one object member while stripping: the raw key span in the
// input and, for non-null values, the span of the already written value in dst.
type member struct {
	kstart, kend int // raw key including quotes, in p.data
	vstart, vend int // stripped value, in dst
	null         bool
}

// dupScanLimit is the member count up to which duplicate detection compares
// keys pairwise instead of using a map.
const dupScanLimit = 32

func (p *parser) stripObject(dst []byte, depth int) ([]byte, error) {
	depth++
	if depth > MaxDepth {
		return dst, ErrMaxDepth
	}
	data := p.data
	objStart := len(dst)
	base := len(p.members) // members of enclosing objects stay below base
	dst = append(dst, '{')
	written := 0
	p.pos++
	p.skipWS()
	if p.pos >= len(data) || data[p.pos] != '}' {
		for {
			if p.pos >= len(data) || data[p.pos] != '"' {
				return dst, p.fail(msgKey, p.pos)
			}
			kstart := p.pos
			if _, err := p.str(); err != nil {
				return dst, err
			}
			kend := p.pos
			p.skipWS()
			if p.pos >= len(data) || data[p.pos] != ':' {
				return dst, p.fail(msgColon, p.pos)
			}
			p.pos++
			p.skipWS()
			m := member{kstart: kstart, kend: kend}
			if bytes.HasPrefix(data[p.pos:], nullLit) {
				p.pos += len(nullLit) // dropped member
				m.null = true
			} else {
				if written > 0 {
					dst = append(dst, ',')
				}
				written++
				dst = append(dst, data[kstart:kend]...)
				dst = append(dst, ':')
				m.vstart = len(dst)
				var err error
				if dst, err = p.strip(dst, depth); err != nil {
					return dst, err
				}
				m.vend = len(dst)
			}
			p.members = append(p.members, m)
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == '}' {
				break
			}
			if p.pos >= len(data) || data[p.pos] != ',' {
				return dst, p.fail(msgComma, p.pos)
			}
			comma := p.pos
			p.pos++
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == '}' {
				return dst, p.fail(msgTrailObj, comma)
			}
		}
	}
	p.pos++
	ms := p.members[base:]
	if len(ms) > 1 && p.hasDuplicateKeys(ms) {
		dst = p.dedupe(dst, objStart, ms)
	} else {
		dst = append(dst, '}')
	}
	p.members = p.members[:base]
	return dst, nil
}

// keyString returns the decoded key of m (escapes resolved).
func (p *parser) keyString(m member) string {
	raw := p.data[m.kstart+1 : m.kend-1]
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw)
	}
	q := parser{data: p.data, pos: m.kstart}
	k, _ := q.str() // already validated
	return k.(string)
}

func (p *parser) sameKey(a, b member) bool {
	ra, rb := p.data[a.kstart+1:a.kend-1], p.data[b.kstart+1:b.kend-1]
	if bytes.IndexByte(ra, '\\') < 0 && bytes.IndexByte(rb, '\\') < 0 {
		return bytes.Equal(ra, rb)
	}
	return p.keyString(a) == p.keyString(b)
}

func (p *parser) hasDuplicateKeys(ms []member) bool {
	if len(ms) <= dupScanLimit {
		for i := 1; i < len(ms); i++ {
			for j := range i {
				if p.sameKey(ms[i], ms[j]) {
					return true
				}
			}
		}
		return false
	}
	seen := make(map[string]struct{}, len(ms))
	for _, m := range ms {
		k := p.keyString(m)
		if _, ok := seen[k]; ok {
			return true
		}
		seen[k] = struct{}{}
	}
	return false
}

// dedupe rewrites the object that starts at dst[objStart] so that repeated keys
// follow Python dict semantics (first position, last value), then drops the
// members whose final value is null, and closes the object.
func (p *parser) dedupe(dst []byte, objStart int, ms []member) []byte {
	pos := make(map[string]int, len(ms))
	var first, last []int // per distinct key, in first-seen order: first and last member index
	for i, m := range ms {
		k := p.keyString(m)
		if j, ok := pos[k]; ok {
			last[j] = i
		} else {
			pos[k] = len(last)
			first = append(first, i)
			last = append(last, i)
		}
	}
	out := make([]byte, 0, len(dst)-objStart)
	out = append(out, '{')
	n := 0
	for j, i := range last {
		m := ms[i]
		if m.null {
			continue
		}
		if n > 0 {
			out = append(out, ',')
		}
		n++
		kf := ms[first[j]] // the key text of the first occurrence, like the dict
		out = append(out, p.data[kf.kstart:kf.kend]...)
		out = append(out, ':')
		out = append(out, dst[m.vstart:m.vend]...)
	}
	out = append(out, '}')
	return append(dst[:objStart], out...)
}

func (p *parser) stripArray(dst []byte, depth int) ([]byte, error) {
	depth++
	if depth > MaxDepth {
		return dst, ErrMaxDepth
	}
	data := p.data
	dst = append(dst, '[')
	p.pos++
	p.skipWS()
	if p.pos >= len(data) || data[p.pos] != ']' {
		first := true
		for {
			if !first {
				dst = append(dst, ',')
			}
			first = false
			var err error
			if dst, err = p.strip(dst, depth); err != nil {
				return dst, err
			}
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == ']' {
				break
			}
			if p.pos >= len(data) || data[p.pos] != ',' {
				return dst, p.fail(msgComma, p.pos)
			}
			comma := p.pos
			p.pos++
			p.skipWS()
			if p.pos < len(data) && data[p.pos] == ']' {
				return dst, p.fail(msgTrailArr, comma)
			}
		}
	}
	p.pos++
	return append(dst, ']'), nil
}
