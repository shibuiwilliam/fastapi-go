package main

import (
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// apiEntry is one identifier of the public API list: the package directory
// (relative to the module root, slash separated) that defines it, and its name.
type apiEntry struct {
	Dir  string
	Name string
	Line int
}

// apiSection is one "[file.go]" section: the root file to generate and the
// identifiers it holds, in the order they are listed.
type apiSection struct {
	Name    string
	Line    int
	Entries []apiEntry
}

// apiList is the parsed tools/facadegen/api.txt.
type apiList struct {
	Files []apiSection
}

// count returns the number of listed identifiers.
func (l *apiList) count() int {
	n := 0
	for _, f := range l.Files {
		n += len(f.Entries)
	}
	return n
}

// parseAPI parses the list of the root package's public API (layout.md §2.4).
//
// The format is line based. Blank lines and lines whose first character is '#'
// are ignored. "[file.go]" starts a generated root file. Every other line is
// "<package directory> <Name> <Name> ...". A name may be listed once in the
// whole file, because every name becomes an identifier of the root package.
// Errors are prefixed with "<file>:<line>:".
func parseAPI(file string, data []byte) (*apiList, error) {
	var (
		list    apiList
		cur     *apiSection
		seen    = map[string]int{}  // root name -> line
		headers = map[string]bool{} // file name -> seen
	)
	errorf := func(line int, format string, args ...any) error {
		return fmt.Errorf("%s:%d: %s", file, line, fmt.Sprintf(format, args...))
	}
	for i, raw := range strings.Split(string(data), "\n") {
		lineNo := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			name, ok := strings.CutSuffix(strings.TrimPrefix(line, "["), "]")
			if !ok {
				return nil, errorf(lineNo, "malformed section header %q (want [file.go])", line)
			}
			if err := checkFileName(name); err != nil {
				return nil, errorf(lineNo, "%v", err)
			}
			if headers[name] {
				return nil, errorf(lineNo, "section [%s] appears twice", name)
			}
			headers[name] = true
			list.Files = append(list.Files, apiSection{Name: name, Line: lineNo})
			cur = &list.Files[len(list.Files)-1]
			continue
		}
		if cur == nil {
			return nil, errorf(lineNo, "entry before the first [file.go] header")
		}
		fields := strings.Fields(line)
		dir, names := fields[0], fields[1:]
		if err := checkDir(dir); err != nil {
			return nil, errorf(lineNo, "%v", err)
		}
		if len(names) == 0 {
			return nil, errorf(lineNo, "package %s needs at least one name", dir)
		}
		for _, n := range names {
			if !isExportedIdent(n) {
				return nil, errorf(lineNo, "%q is not an exported Go identifier", n)
			}
			if first, dup := seen[n]; dup {
				return nil, errorf(lineNo, "%s is listed twice (first on line %d); every name becomes one identifier of the root package", n, first)
			}
			seen[n] = lineNo
			cur.Entries = append(cur.Entries, apiEntry{Dir: dir, Name: n, Line: lineNo})
		}
	}
	return &list, nil
}

// checkFileName validates the name of a generated root file.
func checkFileName(name string) error {
	switch {
	case !strings.HasSuffix(name, ".go") || len(name) <= len(".go"):
		return fmt.Errorf("invalid file name %q: want a base name ending in .go", name)
	case name == "doc.go":
		return fmt.Errorf("doc.go is hand-written and cannot be a generated file")
	case strings.HasSuffix(name, "_test.go"):
		return fmt.Errorf("invalid file name %q: the root package has no _test.go files", name)
	}
	for _, r := range strings.TrimSuffix(name, ".go") {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return fmt.Errorf("invalid file name %q: use lower-case letters, digits and '_'", name)
		}
	}
	return nil
}

// checkDir validates a package directory: relative, clean, below the root.
func checkDir(dir string) error {
	if !utf8.ValidString(dir) || dir == "." || path.IsAbs(dir) || path.Clean(dir) != dir ||
		dir == ".." || strings.HasPrefix(dir, "../") || strings.ContainsAny(dir, "\\:\x00") {
		return fmt.Errorf("invalid package directory %q: want a clean path relative to the module root, such as core/di", dir)
	}
	return nil
}

// isExportedIdent reports whether s is an exported Go identifier.
func isExportedIdent(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for i, r := range s {
		switch {
		case i == 0 && !unicode.IsUpper(r):
			return false
		case !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_':
			return false
		}
	}
	return true
}
