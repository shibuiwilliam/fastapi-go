package staticfiles

import "testing"

func TestCleanPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", ".", true},
		{"/", ".", true},
		{"/a.txt", "a.txt", true},
		{"a.txt", "a.txt", true},
		{"/a/b.txt", "a/b.txt", true},
		{"/dir/", "dir", true},
		{"/./a", "a", true},
		{"/a/./b", "a/b", true},
		{"/.", ".", true},
		{"/..hidden", "..hidden", true},
		{"/a..b/c", "a..b/c", true},
		{"/..", "", false},
		{"/../a", "", false},
		{"/a/..", "", false},
		{"/a/../b", "", false},
		{"//a", "", false},
		{"//", "", false},
		{"/a//b", "", false},
		{"/a/b//", "", false},
		{"/a\\b", "", false},
		{"/\\\\server\\share", "", false},
		{"/a\x00b", "", false},
		{"/etc/passwd", "etc/passwd", true}, // below the root, not absolute
	}
	for _, tt := range tests {
		got, ok := cleanPath(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("cleanPath(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
