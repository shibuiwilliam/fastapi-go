package main

import (
	"path"
	"strings"
)

// matchGlob reports whether the slash-separated relative path name matches
// pattern. Segments use path.Match syntax (*, ?, [...]); a "**" segment matches
// zero or more whole segments. A leading "./" or "/" is ignored.
//
// Directories: a pattern "dir" matches the path "dir" and everything below it,
// while "dir/" matches only what is below "dir" (not "dir" itself). "dir/**"
// behaves like "dir". A malformed pattern never matches.
func matchGlob(pattern, name string) bool {
	pattern = strings.TrimPrefix(strings.TrimPrefix(pattern, "./"), "/")
	name = strings.TrimPrefix(strings.TrimPrefix(name, "./"), "/")
	if dir, ok := strings.CutSuffix(pattern, "/"); ok {
		return dir != "" && matchStrictlyBelow(dir, name)
	}
	pat := strings.Split(pattern, "/")
	segs := strings.Split(name, "/")
	return matchSegments(pat, segs) || matchSegments(append(pat[:len(pat):len(pat)], "**"), segs)
}

// matchStrictlyBelow reports whether name is inside a directory matching dir.
func matchStrictlyBelow(dir, name string) bool {
	segs := strings.Split(name, "/")
	for i := 1; i < len(segs); i++ {
		if matchSegments(strings.Split(dir, "/"), segs[:i]) {
			return true
		}
	}
	return false
}

func matchSegments(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for len(pat) > 1 && pat[1] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 1 {
				return true // trailing ** matches the rest (including nothing)
			}
			for i := 0; i <= len(name); i++ {
				if matchSegments(pat[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], name[0])
		if err != nil || !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

// matchAny reports whether name matches any of the patterns.
func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if matchGlob(p, name) {
			return true
		}
	}
	return false
}
