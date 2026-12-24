package schema

import "testing"

// ExcludeUnset, ExcludeDefaults and ExcludeNone take a bool (like ByAlias): false
// leaves the default behaviour in place and the last one of the same option wins.
func TestExcludeOptionsTakeABool(t *testing.T) {
	t.Parallel()
	built := pItem{Name: Some("x")}
	const plain = `{"name":"x","description":null,"price":null,"tax":10.5,"tags":[]}`
	tests := []struct {
		name string
		opts []DumpOption
		want string
	}{
		{"unset false", []DumpOption{ExcludeUnset(false)}, plain},
		{"defaults false", []DumpOption{ExcludeDefaults(false)}, plain},
		{"none false", []DumpOption{ExcludeNone(false)}, plain},
		{"all false", []DumpOption{ExcludeUnset(false), ExcludeDefaults(false), ExcludeNone(false)}, plain},
		{"unset true then false", []DumpOption{ExcludeUnset(true), ExcludeUnset(false)}, plain},
		{"unset false then true", []DumpOption{ExcludeUnset(false), ExcludeUnset(true)}, `{"name":"x"}`},
		{"none true then false", []DumpOption{ExcludeNone(true), ExcludeNone(false)}, plain},
		{"defaults true then false", []DumpOption{ExcludeDefaults(true), ExcludeDefaults(false)}, plain},
	}
	for _, tt := range tests {
		got, err := DumpJSON(built, tt.opts...)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: %s %v, want %s", tt.name, got, err, tt.want)
		}
	}
}
