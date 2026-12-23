package schema

import (
	"slices"
	"strconv"
	"strings"
)

// ByAlias selects the names written for struct members (pydantic: by_alias,
// default True). With true (the default) the external name is used: the json tag
// name, or snake_case of the Go name. With false the member is written under
// snake_case of its Go name, which is the pydantic attribute name a json tag
// plays the alias of. Include and Exclude paths use the names that are written.
func ByAlias(on bool) DumpOption {
	return dumpOption(func(c *dumpConfig) { c.noAlias = !on })
}

// PythonFloats formats floats like Python's json.dumps, which is what FastAPI
// uses when a response class (JSONResponse) renders a value: repr() digits with
// the exponent form below 1e-4 ("1e-05"). The default is pydantic-core's JSON
// writer, used by TypeAdapter.dump_json and FastAPI's response_model fast path:
// the same digits, but the exponent form starts at 1e-6 and is not padded
// ("0.00001", "1e-6"). Non-finite floats are written as null by default and are an
// error with PythonFloats (json.dumps(allow_nan=False)). AppendJSONable and
// JSONable always use the Python format.
func PythonFloats() DumpOption {
	return dumpOption(func(c *dumpConfig) { c.pyFloat = true })
}

// ForValidation writes the value for a validator that will read it back, not for a
// client: every member is written, whatever its omitempty and omitzero options, so
// that a required member that holds its zero value is present (pydantic validates
// the attributes of a model, which always exist). An Opt that is unset is left out,
// as exclude_unset does, so that it reads back as unset. The other options are
// independent: Include, Exclude and the Exclude* options still apply, and ByAlias
// and PythonFloats are honoured.
func ForValidation() DumpOption {
	return dumpOption(func(c *dumpConfig) { c.forValidation = true })
}

// DumpSettings is a set of DumpOptions compiled once, for a route that dumps with
// the same options on every request (FastAPI: response_model_include,
// response_model_exclude, response_model_exclude_unset ...). Passing it as the
// only option makes the per-call option handling allocation-free; it can be
// combined with other options, which are applied after it. A DumpSettings is
// immutable and safe for concurrent use. It implements DumpOption.
type DumpSettings struct {
	cfg      dumpConfig
	inc, exc *pathSet
}

// NewDumpSettings compiles opts.
func NewDumpSettings(opts ...DumpOption) *DumpSettings {
	var c dumpConfig
	for _, o := range opts {
		if o != nil {
			o.applyDump(&c)
		}
	}
	c.include = slices.Clip(c.include)
	c.exclude = slices.Clip(c.exclude)
	c.pre = nil
	s := &DumpSettings{cfg: c, inc: parsePaths(c.include), exc: parsePaths(c.exclude)}
	s.cfg.pre = s
	return s
}

func (s *DumpSettings) applyDump(c *dumpConfig) {
	if s == nil {
		return
	}
	fresh := c.pre == nil && len(c.include) == 0 && len(c.exclude) == 0
	c.excludeUnset = c.excludeUnset || s.cfg.excludeUnset
	c.excludeDefaults = c.excludeDefaults || s.cfg.excludeDefaults
	c.excludeNone = c.excludeNone || s.cfg.excludeNone
	c.noAlias = c.noAlias || s.cfg.noAlias
	c.pyFloat = c.pyFloat || s.cfg.pyFloat
	c.forValidation = c.forValidation || s.cfg.forValidation
	if fresh {
		// Share the (clipped) lists: a later Include / Exclude appends to a copy.
		c.include, c.exclude, c.pre = s.cfg.include, s.cfg.exclude, s
		return
	}
	c.include = append(slices.Clip(c.include), s.cfg.include...)
	c.exclude = append(slices.Clip(c.exclude), s.cfg.exclude...)
}

// pathSet is a trie of dotted field paths ("items.*.name"), the form pydantic's
// include / exclude take as nested dicts. A node reached at the end of a path is
// a leaf ("all": the whole value); nodes with children select inside the value.
type pathSet struct {
	all  bool
	kids map[string]*pathSet // struct members and map keys by name
	nums map[int]*pathSet    // list indexes
	wild *pathSet            // "*" / "__all__": every element of a list
}

// parsePaths builds the trie of paths; it returns nil when there are none, which
// means "no filtering".
func parsePaths(paths []string) *pathSet {
	if len(paths) == 0 {
		return nil
	}
	root := &pathSet{}
	for _, p := range paths {
		n := root
		for seg := range strings.SplitSeq(p, ".") {
			n = n.child(seg)
		}
		n.all = true
	}
	return root
}

func (p *pathSet) child(seg string) *pathSet {
	if seg == "*" || seg == "__all__" {
		if p.wild == nil {
			p.wild = &pathSet{}
		}
		return p.wild
	}
	if c := p.kids[seg]; c != nil {
		return c
	}
	c := &pathSet{}
	if p.kids == nil {
		p.kids = map[string]*pathSet{}
	}
	p.kids[seg] = c
	if i, err := strconv.Atoi(seg); err == nil && i >= 0 && strconv.Itoa(i) == seg {
		if p.nums == nil {
			p.nums = map[int]*pathSet{}
		}
		p.nums[i] = c
	}
	return c
}

// member returns the children for a struct member or map key: the include set and
// the exclude set to hand down, and whether the member is written at all.
func member(inc, exc *pathSet, name string) (ci, ce *pathSet, ok bool) {
	if inc != nil {
		n := inc.kids[name]
		if n == nil {
			return nil, nil, false
		}
		if !n.all {
			ci = n
		}
	}
	if exc != nil {
		if n := exc.kids[name]; n != nil {
			if n.all {
				return nil, nil, false
			}
			ce = n
		}
	}
	return ci, ce, true
}

// element is member for the i-th element of a list: an index and the wildcard
// both apply, and their children are merged.
func element(inc, exc *pathSet, i int) (ci, ce *pathSet, ok bool) {
	if inc != nil {
		n := mergeNodes(inc.nums[i], inc.wild)
		if n == nil {
			return nil, nil, false
		}
		if !n.all {
			ci = n
		}
	}
	if exc != nil {
		if n := mergeNodes(exc.nums[i], exc.wild); n != nil {
			if n.all {
				return nil, nil, false
			}
			ce = n
		}
	}
	return ci, ce, true
}

// mergeNodes returns the union of two nodes (either may be nil).
func mergeNodes(a, b *pathSet) *pathSet {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case a == b:
		return a
	}
	m := &pathSet{all: a.all || b.all, wild: mergeNodes(a.wild, b.wild)}
	for _, src := range [...]*pathSet{a, b} {
		for k, c := range src.kids {
			if m.kids == nil {
				m.kids = map[string]*pathSet{}
			}
			m.kids[k] = mergeNodes(m.kids[k], c)
		}
		for i, c := range src.nums {
			if m.nums == nil {
				m.nums = map[int]*pathSet{}
			}
			m.nums[i] = mergeNodes(m.nums[i], c)
		}
	}
	return m
}
