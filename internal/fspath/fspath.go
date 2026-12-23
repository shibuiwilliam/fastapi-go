// Package fspath holds the path rules that the static file servers share
// (staticfiles.Handler and the frontend of package core): how a URL path becomes a
// name in an fs.FS, and which errors of a lookup mean "no such file".
package fspath

import (
	"errors"
	"io/fs"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Clean turns the URL path that reaches a static file server into a name for fs.FS
// ("." for the root). It is the equivalent of StaticFiles.get_path, which removes
// "." components and collapses ".." with os.path.normpath and then relies on
// lookup_path to refuse names that leave the directory. Here the decision is made
// up front and is stricter: the path is refused (ok is false, and the caller
// answers as for a missing file) when it
//
//   - has a ".." segment (also after percent-decoding, since net/http hands
//     over the decoded path);
//   - has an empty segment, that is "//" in the middle of the path (a trailing
//     "/" is allowed and ignored);
//   - is not valid UTF-8 (Starlette decodes the path as UTF-8; macOS file
//     systems refuse such names with EILSEQ);
//   - contains a NUL byte or a backslash (a Windows separator; a file whose
//     name contains one cannot be served);
//   - contains ":" on Windows (drive names and NTFS alternate data streams).
//
// "." segments are dropped, as os.path.normpath does. One leading "/" is
// removed; a path that still begins with "/" has an empty segment and is
// refused, so absolute paths ("//etc/passwd") never reach the file system.
func Clean(p string) (name string, ok bool) {
	if strings.ContainsAny(p, "\x00\\") || !utf8.ValidString(p) {
		return "", false
	}
	if runtime.GOOS == "windows" && strings.Contains(p, ":") {
		return "", false
	}
	p = strings.TrimPrefix(p, "/")
	if strings.HasPrefix(p, "/") {
		return "", false
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return ".", true
	}
	var segs []string
	for seg := range strings.SplitSeq(p, "/") {
		switch seg {
		case "":
			return "", false
		case ".":
		case "..":
			return "", false
		default:
			segs = append(segs, seg)
		}
	}
	if len(segs) == 0 {
		return ".", true
	}
	name = strings.Join(segs, "/")
	if !fs.ValidPath(name) {
		return "", false
	}
	return name, true
}

// IsNotFound reports whether err says the name does not lead to a file: it
// does not exist, a component is not a directory, the name or a link chain is
// too long, the name is not valid in the file system (EILSEQ: invalid UTF-8 on
// macOS), or (os.Root) a symlink points out of the directory.
func IsNotFound(err error) bool {
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrInvalid),
		errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ENAMETOOLONG), errors.Is(err, syscall.ELOOP),
		errors.Is(err, syscall.EILSEQ):
		return true
	}
	// os has no exported values for these errors of os.Root (the second one is
	// what platforms without openat report for a file in the middle of a path).
	msg := err.Error()
	return strings.Contains(msg, "path escapes from parent") || strings.HasSuffix(msg, "not a directory")
}
