package fspath

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"
)

func TestClean(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		name string
		ok   bool
	}{
		{"", ".", true},
		{"/", ".", true},
		{"a", "a", true},
		{"/a/b.txt", "a/b.txt", true},
		{"a/b/", "a/b", true},
		{"./a/./b", "a/b", true},
		{"..", "", false},
		{"/../a", "", false},
		{"a/../b", "", false},
		{"a//b", "", false},
		{"//a", "", false},
		{"a\\b", "", false},
		{"a\x00b", "", false},
		{"\xff", "", false},
	} {
		name, ok := Clean(tc.in)
		if name != tc.name || ok != tc.ok {
			t.Errorf("Clean(%q) = %q, %v; want %q, %v", tc.in, name, ok, tc.name, tc.ok)
		}
	}
}

func TestIsNotFound(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]bool{
		fs.ErrNotExist:       true,
		fs.ErrInvalid:        true,
		syscall.ENOTDIR:      true,
		syscall.ENAMETOOLONG: true,
		syscall.ELOOP:        true,
		errors.New("openat x: path escapes from parent"): true,
		errors.New("stat x: not a directory"):            true,
		fs.ErrPermission:                                 false,
		errors.New("input/output error"):                 false,
	} {
		if got := IsNotFound(err); got != want {
			t.Errorf("IsNotFound(%v) = %v, want %v", err, got, want)
		}
	}
}
