package routing

import (
	"testing"
)

func mustCompile(t testing.TB, path string) *Pattern {
	t.Helper()
	p, err := Compile(path)
	if err != nil {
		t.Fatalf("Compile(%q): %v", path, err)
	}
	return p
}

// matchMap runs p.Match and returns the parameters as a map.
func matchMap(p *Pattern, s string) (map[string]string, bool) {
	var ps Params
	if !p.Match(s, &ps) {
		if ps.Len() != 0 {
			panic("Match failure must leave params untouched")
		}
		return nil, false
	}
	return ps.Map(), true
}

func eqMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
