// Package datastructures is a fixture implementation package below core.
package datastructures

// Headers is a case-insensitive header map.
type Headers struct {
	items [][2]string
}

// Get returns the first value of name.
func (h Headers) Get(name string) string { return "" }

// URL is a parsed URL.
type URL struct{ s string }

// String returns the URL text.
func (u URL) String() string { return u.s }

// HeaderItems returns the raw header pairs for the framework's own packages.
// It is not part of the public API.
//
//fastapi:internal
func HeaderItems(h Headers) [][2]string { return h.items }
