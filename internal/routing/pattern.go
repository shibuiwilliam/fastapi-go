package routing

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// stepKind says how a step of a compiled pattern matches.
type stepKind uint8

const (
	stepLit   stepKind = iota // literal text
	stepStr                   // [^/]+
	stepPath                  // .*
	stepInt                   // [0-9]+
	stepFloat                 // [0-9]+(\.[0-9]+)?
	stepUUID                  // 8-4-4-4-12 hex, dashes optional
	stepRegex                 // any other convertor regex
)

// Bounded forms of a str / path parameter that follows another one in the same
// segment (see the comment in compile).
const (
	boundNone uint8 = iota
	// boundSegment is (?:(?!lit)[^/])+, or [^/] when lit is empty.
	boundSegment
	// boundPath is (?:(?!lit).)*, or the empty string when lit is empty.
	boundPath
)

// step is one element of a compiled pattern.
type step struct {
	kind  stepKind
	lit   string // stepLit: the text. Parameters: the literal right before them.
	bound uint8
	idx   int            // parameter index
	re    *regexp.Regexp // stepRegex
}

// Pattern is a compiled path or host pattern (the (regex, format,
// convertors) triple compile_path returns). A Pattern is immutable and safe
// for concurrent use.
type Pattern struct {
	path    string
	format  string
	isHost  bool
	isMount bool
	prefix  string // mounts: the path without the trailing "/{path:path}"
	fold    bool   // host patterns match ASCII case-insensitively
	steps   []step
	minLen  int
	budget  int // work budget override for tests; zero means the default

	names []string
	convs []Convertor
	lits  []string // format literals around the parameters; len(names)+1 entries

	static []string // literal leading segments, for the route table
}

// maxStaticDepth bounds the trie depth of the route table.
const maxStaticDepth = 8

// Compile compiles a path pattern ("/users/{id:int}") or a host pattern
// ("{sub}.example.org") with the [Default] registry (compile_path).
func Compile(path string) (*Pattern, error) { return Default.Compile(path) }

// CompileMount compiles the pattern of a Mount: path with trailing "/"
// removed, plus "/{path:path}" (Mount.__init__). path must be "" or start
// with "/".
func CompileMount(path string) (*Pattern, error) { return Default.CompileMount(path) }

// CompileMount is [CompileMount] with this registry.
func (r *Registry) CompileMount(path string) (*Pattern, error) {
	if path != "" && !strings.HasPrefix(path, "/") {
		return nil, pyError("Routed paths must start with '/'")
	}
	prefix := strings.TrimRight(path, "/")
	p, err := r.Compile(prefix + "/{path:path}")
	if err != nil {
		return nil, err
	}
	p.isMount = true
	p.prefix = prefix
	return p, nil
}

// Compile is [Compile] with this registry.
func (r *Registry) Compile(path string) (*Pattern, error) {
	p := &Pattern{path: path, isHost: !strings.HasPrefix(path, "/")}
	p.fold = p.isHost

	var (
		idx           int
		prevInSegment bool
		prevWasPath   bool
		seen          = map[string]bool{}
		duplicated    []string
	)
	var format strings.Builder
	i := 0
	for i < len(path) {
		j := strings.IndexByte(path[i:], '{')
		if j < 0 {
			break
		}
		j += i
		name, ctype, end, ok := parseParam(path, j)
		if !ok {
			i = j + 1 // not a parameter: the "{" is literal text
			continue
		}
		reg, found := r.lookup(ctype)
		if !found {
			return nil, pyError(fmt.Sprintf("Unknown path convertor '%s'", ctype))
		}
		literal := path[idx:j]
		if strings.Contains(literal, "/") {
			prevInSegment = false
		}
		// A second str parameter in a segment may not swallow the literal that
		// follows the first, and likewise a second path parameter; Starlette
		// expresses this with a negative lookahead on that literal.
		convRegex := reg.c.Regex()
		bound := boundNone
		if prevInSegment && convRegex == regexStr {
			bound = boundSegment
		} else if prevWasPath && convRegex == regexPath {
			bound = boundPath
		}
		if literal != "" {
			p.steps = append(p.steps, step{kind: stepLit, lit: literal})
		}
		p.steps = append(p.steps, step{kind: reg.kind, lit: literal, bound: bound, idx: len(p.names), re: reg.re})
		p.lits = append(p.lits, literal)
		format.WriteString(literal)
		format.WriteString("{" + name + "}")

		if seen[name] {
			duplicated = append(duplicated, name)
		}
		seen[name] = true
		p.names = append(p.names, name)
		p.convs = append(p.convs, reg.c)

		prevInSegment = convRegex == regexStr || convRegex == regexPath
		prevWasPath = convRegex == regexPath
		idx = end
		i = end
	}
	if len(duplicated) > 0 {
		sort.Strings(duplicated)
		duplicated = dedupSorted(duplicated)
		ending := ""
		if len(duplicated) > 1 {
			ending = "s"
		}
		return nil, pyError(fmt.Sprintf("Duplicated param name%s %s at path %s", ending, strings.Join(duplicated, ", "), path))
	}

	tail := path[idx:]
	p.lits = append(p.lits, tail)
	format.WriteString(tail)
	p.format = format.String()
	matchTail := tail
	if p.isHost && !strings.HasSuffix(tail, "]") {
		// Align with Host.matches, which ignores the port.
		if k := strings.LastIndexByte(tail, ':'); k >= 0 {
			matchTail = tail[:k]
		}
	}
	if matchTail != "" {
		p.steps = append(p.steps, step{kind: stepLit, lit: matchTail})
	}

	for _, s := range p.steps {
		switch s.kind {
		case stepLit:
			p.minLen += len(s.lit)
		case stepStr, stepInt, stepFloat:
			p.minLen++
		case stepUUID:
			p.minLen += 32
		}
	}
	if !p.isHost {
		p.static = staticSegments(p)
	}
	return p, nil
}

func dedupSorted(s []string) []string {
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// parseParam parses "{name}" or "{name:convertor}" at path[at] (PARAM_REGEX).
func parseParam(path string, at int) (name, convertor string, end int, ok bool) {
	i := at + 1
	start := i
	if i >= len(path) || !isIdentStart(path[i]) {
		return "", "", 0, false
	}
	for i < len(path) && (isIdentStart(path[i]) || (path[i] >= '0' && path[i] <= '9')) {
		i++
	}
	name = path[start:i]
	convertor = "str"
	if i < len(path) && path[i] == ':' {
		i++
		cs := i
		if i >= len(path) || !isIdentStart(path[i]) {
			return "", "", 0, false
		}
		for i < len(path) && (isIdentStart(path[i]) || (path[i] >= '0' && path[i] <= '9')) {
			i++
		}
		convertor = path[cs:i]
	}
	if i >= len(path) || path[i] != '}' {
		return "", "", 0, false
	}
	return name, convertor, i + 1, true
}

// staticSegments returns the complete literal segments a path pattern starts
// with ("/users/me/{id}" gives users, me). A pattern without parameters is all
// static. The route table files patterns under them.
func staticSegments(p *Pattern) []string {
	if len(p.steps) == 0 || p.steps[0].kind != stepLit {
		return nil
	}
	segs := strings.Split(p.steps[0].lit[1:], "/")
	if len(p.names) > 0 {
		segs = segs[:len(segs)-1] // the last one runs into the first parameter
	}
	if len(segs) > maxStaticDepth {
		segs = segs[:maxStaticDepth]
	}
	return segs
}

// Path returns the pattern as given. For a mount it is the compiled form,
// prefix + "/{path:path}".
func (p *Pattern) Path() string { return p.path }

// Format returns the path_format of compile_path: the pattern with every
// parameter written as "{name}" and the convertors dropped. For a host
// pattern it keeps the port.
func (p *Pattern) Format() string { return p.format }

// IsHost reports whether the pattern is a host pattern (it does not start
// with "/").
func (p *Pattern) IsHost() bool { return p.isHost }

// IsMount reports whether the pattern came from [CompileMount].
func (p *Pattern) IsMount() bool { return p.isMount }

// Prefix returns the mount path without the trailing "/" (Mount.path).
func (p *Pattern) Prefix() string { return p.prefix }

// NumParams returns the number of parameters.
func (p *Pattern) NumParams() int { return len(p.names) }

// ParamNames returns the parameter names in pattern order. The slice is
// shared; do not modify it.
func (p *Pattern) ParamNames() []string { return p.names }

// ConvertorAt returns the convertor of the i-th parameter.
func (p *Pattern) ConvertorAt(i int) Convertor { return p.convs[i] }

// Convertor returns the convertor of the named parameter
// (Route.param_convertors[name]).
func (p *Pattern) Convertor(name string) (Convertor, bool) {
	for i, n := range p.names {
		if n == name {
			return p.convs[i], true
		}
	}
	return nil, false
}
