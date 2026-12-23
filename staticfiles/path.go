package staticfiles

import (
	"io/fs"
	"runtime"
	"strings"
	"unicode/utf8"
)

// cleanPath turns the URL path that reaches the handler into a name for fs.FS
// ("." for the root). It is the equivalent of StaticFiles.get_path, which
// removes "." components and collapses ".." with os.path.normpath and then
// relies on lookup_path to refuse names that leave the directory. Here the
// decision is made up front and is stricter: the path is refused (ok is false,
// and the caller answers as for a missing file) when it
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
func cleanPath(p string) (name string, ok bool) {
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
