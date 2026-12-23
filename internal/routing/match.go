package routing

import (
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// The work budget of one Match call. Backtracking over several parameters can
// be polynomial in the length of the path, and Python's re has no cap, so a
// hostile path could hold a CPU for a long time (CPU DoS). A call may spend
// budgetFloor + budgetPerByte*len(s) units, where a unit is one candidate end
// tried, 4 bytes scanned (digit runs, str/path extents) or a quarter of a byte
// handed to a custom convertor's regexp (regexCost units per byte); so one Match is O(len(s)) however hostile the
// pattern and path are. Exhausting the budget makes the pattern NOT match,
// which differs from Python, where a slow match still succeeds. Ordinary
// patterns use a handful of units; real traffic never gets near the limit.
const (
	budgetFloor   = 4096
	budgetPerByte = 32
)

// maxRegexParam is the longest text a custom convertor's regexp is given for
// one parameter. Longer parameters never match (it keeps the quadratic
// "try every end" search of a custom convertor small and its cost easy to
// bound). The built-in convertors are not subject to it.
const maxRegexParam = 8 << 10

// regexCost is the budget charged per byte given to a custom convertor's regexp,
// which is far slower than the hand-written matchers.
const regexCost = 4

// Match matches s against the whole pattern (the regex anchors are ^ and \Z)
// and, on success, appends the parameter values to params in pattern order
// and returns true. On failure params is left as it was.
//
// The values are substrings of s; nothing is allocated when params has room.
// For a host pattern the match is ASCII case-insensitive; s is expected to be
// lower-cased already (see [Pattern.MatchHost]).
//
// Match does a bounded amount of work, proportional to len(s); if the budget
// (see the constants above) runs out the pattern does not match, which
// differs from Python, where a slow match still succeeds.
func (p *Pattern) Match(s string, params *Params) bool {
	if len(s) < p.minLen {
		return false
	}
	if len(p.names) == 0 {
		if len(p.steps) == 0 {
			return s == ""
		}
		lit := p.steps[0].lit
		if len(s) != len(lit) {
			return false
		}
		return s == lit || (p.fold && equalFoldASCII(s, lit))
	}
	base := params.grow(len(p.names))
	budget := p.budget // tests lower it; zero means the default
	if budget == 0 {
		budget = budgetFloor + budgetPerByte*len(s)
	}
	m := matcher{s: s, steps: p.steps, vals: params.values[base:], fold: p.fold, budget: budget}
	if !m.run(0, 0) {
		params.Truncate(base)
		return false
	}
	copy(params.names[base:], p.names)
	return true
}

// MatchHost matches a Host header against a host pattern (Host.matches): the
// header must be valid, its port is ignored, and the host is lower-cased
// before matching. It reports false for a path pattern.
func (p *Pattern) MatchHost(header string, params *Params) bool {
	if !p.isHost {
		return false
	}
	authority, ok := urlx.ParseHostHeader(header)
	if !ok {
		return false
	}
	host := authority
	if rb := strings.LastIndexByte(authority, ']'); rb >= 0 {
		host = authority[:rb+1]
	} else if c := strings.LastIndexByte(authority, ':'); c >= 0 {
		host = authority[:c]
	}
	return p.Match(strings.ToLower(host), params)
}

// matcher is the backtracking matcher state. It lives on the stack.
type matcher struct {
	s      string
	steps  []step
	vals   []string
	fold   bool
	budget int
}

// run matches steps[si:] against s[pos:] and requires the match to end at
// len(s). Parameter values are stored in m.vals as they are chosen; a failed
// branch leaves stale values behind, which later branches overwrite.
func (m *matcher) run(si, pos int) bool {
	if m.budget <= 0 {
		return false
	}
	s, steps := m.s, m.steps
	for si < len(steps) && steps[si].kind == stepLit {
		lit := steps[si].lit
		if !m.hasPrefixAt(pos, lit) {
			return false
		}
		pos += len(lit)
		si++
	}
	if si == len(steps) {
		return pos == len(s)
	}
	st := &steps[si]
	last := si+1 == len(steps) // nothing follows: the parameter must reach the end

	switch st.kind {
	case stepStr:
		if st.bound == boundSegment && st.lit == "" {
			// [^/]: exactly one character.
			if pos >= len(s) || s[pos] == '/' {
				return false
			}
			e := pos + runeLen(s, pos)
			m.vals[st.idx] = s[pos:e]
			return m.run(si+1, e)
		}
		hi := m.scanEnd(pos, '/', st)
		return m.tryRange(si, pos, pos+1, hi, last, st.idx)

	case stepPath:
		if st.bound == boundPath && st.lit == "" {
			// The empty expression: the parameter is "".
			m.vals[st.idx] = ""
			return m.run(si+1, pos)
		}
		hi := m.scanEnd(pos, '\n', st)
		return m.tryRange(si, pos, pos, hi, last, st.idx)

	case stepInt:
		d := m.digitsAt(pos)
		return m.tryRange(si, pos, pos+1, pos+d, last, st.idx)

	case stepFloat:
		d := m.digitsAt(pos)
		if d == 0 {
			return false
		}
		ie := pos + d
		if ie < len(s) && s[ie] == '.' {
			if fd := m.digitsAt(ie + 1); fd > 0 {
				if m.tryRange(si, pos, ie+2, ie+1+fd, last, st.idx) {
					return true
				}
			}
		}
		return m.tryRange(si, pos, pos+1, ie, last, st.idx)

	case stepUUID:
		e, ok := uuidEnd(s, pos)
		if !ok {
			return false
		}
		m.vals[st.idx] = s[pos:e]
		return m.run(si+1, e)

	case stepRegex:
		return m.runRegex(si, pos, st)
	}
	return false
}

// tryRange tries the candidate ends hi, hi-1, ..., lo (greedy order) for the
// parameter of step si that starts at pos.
func (m *matcher) tryRange(si, pos, lo, hi int, last bool, idx int) bool {
	s := m.s
	if hi < lo {
		return false
	}
	if last {
		// Only an end at len(s) can finish the match.
		if hi != len(s) {
			return false
		}
		m.vals[idx] = s[pos:hi]
		return true
	}
	var next string
	if nx := &m.steps[si+1]; nx.kind == stepLit {
		next = nx.lit
	}
	for e := hi; e >= lo; e-- {
		m.budget--
		if m.budget <= 0 {
			return false
		}
		if e < len(s) && s[e]&0xC0 == 0x80 {
			continue // inside a multi-byte character
		}
		if next != "" && !m.hasPrefixAt(e, next) {
			continue
		}
		m.vals[idx] = s[pos:e]
		if m.run(si+1, e) {
			return true
		}
	}
	return false
}

// scanEnd returns the largest end for a str ('/'-bounded) or path ('\n'-bounded)
// parameter that starts at pos: the first position at or after pos where the
// stop byte occurs, or, for a bounded parameter, where its lookahead literal
// starts.
func (m *matcher) scanEnd(pos int, stop byte, st *step) int {
	s := m.s
	lit := ""
	if st.bound != boundNone {
		lit = st.lit
	}
	end := len(s)
	if lit == "" {
		if k := strings.IndexByte(s[pos:], stop); k >= 0 {
			end = pos + k
		}
	} else {
		for q := pos; q < len(s); q++ {
			if s[q] == stop || m.hasPrefixAt(q, lit) {
				end = q
				break
			}
		}
	}
	m.budget -= (end - pos) >> 2 // scanning is work too
	return end
}

// runRegex matches a parameter with a user-registered convertor. Candidate
// ends are tried longest first; a candidate qualifies when the convertor's
// regex matches the text between pos and it in full. At most maxRegexParam
// bytes are considered, and every regexp run is charged to the budget.
func (m *matcher) runRegex(si, pos int, st *step) bool {
	s := m.s
	hi := len(s)
	if hi-pos > maxRegexParam {
		if si+1 == len(m.steps) {
			return false // it would have to reach the end
		}
		hi = pos + maxRegexParam
	}
	if si+1 == len(m.steps) {
		m.budget -= (hi-pos)*regexCost + 1
		if !st.re.MatchString(s[pos:]) {
			return false
		}
		m.vals[st.idx] = s[pos:]
		return true
	}
	var next string
	if nx := &m.steps[si+1]; nx.kind == stepLit {
		next = nx.lit
	}
	for e := hi; e >= pos; e-- {
		m.budget--
		if m.budget <= 0 {
			return false
		}
		if e < len(s) && s[e]&0xC0 == 0x80 {
			continue
		}
		if next != "" && !m.hasPrefixAt(e, next) {
			continue
		}
		m.budget -= (e - pos) * regexCost
		if !st.re.MatchString(s[pos:e]) {
			continue
		}
		m.vals[st.idx] = s[pos:e]
		if m.run(si+1, e) {
			return true
		}
	}
	return false
}

// hasPrefixAt reports whether lit occurs in s at pos.
func (m *matcher) hasPrefixAt(pos int, lit string) bool {
	if len(m.s)-pos < len(lit) {
		return false
	}
	seg := m.s[pos : pos+len(lit)]
	return seg == lit || (m.fold && equalFoldASCII(seg, lit))
}

// equalFoldASCII compares two strings of equal length, folding ASCII letters
// only (re.IGNORECASE on the ASCII-only host names that pass the Host
// header check).
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x == y {
			continue
		}
		if x >= 'A' && x <= 'Z' {
			x += 'a' - 'A'
		}
		if y >= 'A' && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// digitsAt returns the length of the run of ASCII digits at pos and charges it.
func (m *matcher) digitsAt(pos int) int {
	s := m.s
	n := 0
	for pos+n < len(s) && s[pos+n] >= '0' && s[pos+n] <= '9' {
		n++
	}
	m.budget -= n >> 2
	return n
}

// runeLen returns the byte length of the character at s[pos]. Stray
// continuation bytes count as one byte each.
func runeLen(s string, pos int) int {
	n := 1
	for pos+n < len(s) && s[pos+n]&0xC0 == 0x80 {
		n++
	}
	return n
}

// uuidEnd matches 8-4-4-4-12 hex digits with optional dashes after the first
// four groups, starting at pos.
func uuidEnd(s string, pos int) (int, bool) {
	groups := [5]int{8, 4, 4, 4, 12}
	q := pos
	for g, n := range groups {
		for k := 0; k < n; k++ {
			if q >= len(s) || !isHex(s[q]) {
				return 0, false
			}
			q++
		}
		if g < 4 && q < len(s) && s[q] == '-' {
			q++
		}
	}
	return q, true
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
