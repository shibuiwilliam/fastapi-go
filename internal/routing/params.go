package routing

// Params collects path parameters in match order. It plays the role of
// scope["path_params"], but as two parallel slices that a caller can reuse
// between requests so that lookups do not allocate.
//
// A later entry with the same name overrides an earlier one in [Params.Get],
// which is what dict.update does when a Mount, a Host and a Route each add to
// the parent's path_params.
//
// The zero value is ready to use. A Params must not be copied after first use
// and is not safe for concurrent use.
type Params struct {
	names  []string
	values []string
}

// Len returns the number of entries.
func (p *Params) Len() int { return len(p.values) }

// At returns the i-th entry (0 <= i < Len).
func (p *Params) At(i int) (name, value string) { return p.names[i], p.values[i] }

// Append adds an entry.
func (p *Params) Append(name, value string) {
	p.names = append(p.names, name)
	p.values = append(p.values, value)
}

// Get returns the value of the last entry called name.
func (p *Params) Get(name string) (string, bool) {
	for i := len(p.names) - 1; i >= 0; i-- {
		if p.names[i] == name {
			return p.values[i], true
		}
	}
	return "", false
}

// Pop removes the last entry called name and returns its value. Mount.matches
// uses it for the "path" parameter.
func (p *Params) Pop(name string) (string, bool) {
	for i := len(p.names) - 1; i >= 0; i-- {
		if p.names[i] == name {
			v := p.values[i]
			p.names = append(p.names[:i], p.names[i+1:]...)
			p.values = append(p.values[:i], p.values[i+1:]...)
			return v, true
		}
	}
	return "", false
}

// Truncate drops every entry from index n on. It is how a caller rolls back
// after a failed attempt.
func (p *Params) Truncate(n int) {
	if n < len(p.values) {
		p.names = p.names[:n]
		p.values = p.values[:n]
	}
}

// Reset empties p but keeps its capacity.
func (p *Params) Reset() { p.Truncate(0) }

// Map returns the entries as a map, later entries winning.
func (p *Params) Map() map[string]string {
	m := make(map[string]string, len(p.values))
	for i, n := range p.names {
		m[n] = p.values[i]
	}
	return m
}

// grow appends n empty entries and returns the index of the first one.
func (p *Params) grow(n int) int {
	base := len(p.values)
	for range n {
		p.names = append(p.names, "")
		p.values = append(p.values, "")
	}
	return base
}
