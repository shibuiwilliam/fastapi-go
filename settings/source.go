package settings

import (
	"slices"
	"strings"
)

// source is one set of name -> value pairs (the environment, or the merged .env
// files). Lookups are case-insensitive unless the config is case sensitive.
type source struct {
	raw    map[string]string
	folded map[string]foldedEntry // nil when case sensitive
}

type foldedEntry struct{ key, val string }

func newSource(m map[string]string, caseSensitive bool) *source {
	s := &source{raw: m}
	if caseSensitive || len(m) == 0 {
		return s
	}
	s.folded = make(map[string]foldedEntry, len(m))
	for k, v := range m {
		fk := strings.ToLower(k)
		// Several spellings of one name: the smallest raw key wins, so the
		// result does not depend on map iteration order.
		if old, ok := s.folded[fk]; !ok || k < old.key {
			s.folded[fk] = foldedEntry{k, v}
		}
	}
	return s
}

// get returns the value of name: the exact spelling first, then any spelling.
func (s *source) get(name string) (string, bool) {
	if v, ok := s.raw[name]; ok {
		return v, true
	}
	if s.folded != nil {
		if e, ok := s.folded[strings.ToLower(name)]; ok {
			return e.val, true
		}
	}
	return "", false
}

// sortedKeys returns the raw keys in byte order.
func (s *source) sortedKeys() []string {
	keys := make([]string, 0, len(s.raw))
	for k := range s.raw {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
