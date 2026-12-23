package docsfmt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Strings are the texts that the tools generate (the status line of a page, the
// column titles of the compatibility matrix, the titles of the golden blocks).
// English defaults are built in; site/i18n/<lang>/strings.tsv overrides them
// (docs/design/public-docs.md sections 2.2 and 4.5).
type Strings map[string]string

// DefaultStrings returns the English texts.
func DefaultStrings() Strings {
	return Strings{
		"fastapi.line":       "Corresponding FastAPI page: [{page}]({url}) · Status: [**{status}**]({status_link})",
		"status.compatible":  "Compatible",
		"status.approx":      "Compatible with approximations",
		"status.partial":     "Partially supported",
		"status.alternative": "Alternative",
		"status.unsupported": "Not supported",
		"status.unverified":  "Not verified yet",
		"matrix.col.fastapi": "FastAPI page",
		"matrix.col.go":      "FastAPI Go page",
		"matrix.col.status":  "Status",
		keyRequestTitle:      "Request",
		keyResponseTitle:     "Response",
		keyBinaryBody:        "(binary body, {n} bytes)",
		"full.title":         "Full file",
		"site_description":   "FastAPI Go: typed REST APIs in Go with validation, dependency injection, and OpenAPI generated from your types.",
		"stub.title":         "This page is not written yet",
		"stub.body":          "The page is planned, but its text has not been written.",
	}
}

// Get returns the text for key ("" when unknown).
func (s Strings) Get(key string) string { return s[key] }

// LoadStrings returns the defaults overridden by the "key<TAB>value" lines of
// the file (a missing file is not an error).
func LoadStrings(file string) (Strings, error) {
	s := DefaultStrings()
	rows, err := ReadTSV(file)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	for _, r := range rows {
		if len(r.Fields) < 2 {
			return nil, fmt.Errorf("%s:%d: want key<TAB>value", file, r.Line)
		}
		s[r.Fields[0]] = strings.ReplaceAll(r.Fields[1], `\n`, "\n")
	}
	return s, nil
}

// Row is a tab-separated line.
type Row struct {
	Line   int
	Fields []string
}

// ReadTSV reads a tab-separated file; blank lines and lines starting with "#"
// are skipped.
func ReadTSV(file string) ([]Row, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return ParseTSV(string(b)), nil
}

// ParseTSV parses tab-separated text (see ReadTSV).
func ParseTSV(src string) []Row {
	var rows []Row
	for i, l := range SplitLines(src) {
		if strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		rows = append(rows, Row{Line: i + 1, Fields: strings.Split(l, "\t")})
	}
	return rows
}

// Language is a line of site/i18n/languages.tsv.
type Language struct {
	Code, Name string
	Enabled    bool
	SearchLang string // for the search plugin, e.g. "ja,en"
}

// LoadLanguages reads site/i18n/languages.tsv under root. English is the
// source language and is not listed in the file.
func LoadLanguages(root string) ([]Language, error) {
	file := filepath.Join(root, "site", "i18n", "languages.tsv")
	rows, err := ReadTSV(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var langs []Language
	for _, r := range rows {
		if len(r.Fields) < 3 {
			return nil, fmt.Errorf("%s:%d: want code<TAB>name<TAB>enabled<TAB>search_lang", file, r.Line)
		}
		l := Language{Code: r.Fields[0], Name: r.Fields[1], Enabled: r.Fields[2] == "true"}
		if r.Fields[2] != "true" && r.Fields[2] != "false" {
			return nil, fmt.Errorf("%s:%d: enabled must be true or false, got %q", file, r.Line, r.Fields[2])
		}
		if len(r.Fields) > 3 {
			l.SearchLang = r.Fields[3]
		}
		if l.Code == "" || l.Code == "en" {
			return nil, fmt.Errorf("%s:%d: language code %q is not allowed (English is the source language)", file, r.Line, l.Code)
		}
		langs = append(langs, l)
	}
	return langs, nil
}

// ConfigScalar returns the value of a top-level "key: value" line of
// site/mkdocs.yml. Only the plain scalar form is understood. The second result
// is the 1-based line number (0 when the key is absent).
func ConfigScalar(src, key string) (string, int) {
	for i, l := range SplitLines(src) {
		if strings.HasPrefix(l, key+":") {
			v := strings.TrimSpace(strings.TrimPrefix(l, key+":"))
			if j := strings.Index(v, " #"); j >= 0 {
				v = strings.TrimSpace(v[:j])
			}
			return unquote(v), i + 1
		}
	}
	return "", 0
}

// ConfigPlugins returns the plugin names listed under the top-level "plugins:"
// key ("- search" and "- search:" forms) with their line numbers.
func ConfigPlugins(src string) (names []string, lines []int, found bool) {
	in := false
	for i, l := range SplitLines(src) {
		if strings.HasPrefix(l, "plugins:") {
			in, found = true, true
			continue
		}
		if !in {
			continue
		}
		if l != "" && l[0] != ' ' && l[0] != '-' && l[0] != '#' {
			break
		}
		t := strings.TrimSpace(l)
		if after, ok := strings.CutPrefix(t, "- "); ok && (strings.HasPrefix(l, "  - ") || strings.HasPrefix(l, "- ")) {
			name := strings.TrimSuffix(strings.TrimSpace(after), ":")
			name, _, _ = strings.Cut(name, ":")
			names = append(names, strings.TrimSpace(name))
			lines = append(lines, i+1)
		}
	}
	return names, lines, found
}

// ConfigHasKey reports whether the config has the top-level key and returns
// its line number.
func ConfigHasKey(src, key string) (int, bool) {
	for i, l := range SplitLines(src) {
		if strings.HasPrefix(l, key+":") {
			return i + 1, true
		}
	}
	return 0, false
}

// ConfigHasNestedKey reports whether the top-level mapping parent has the key
// one indentation level down ("theme:" with "  custom_dir:") and returns its
// line number.
func ConfigHasNestedKey(src, parent, key string) (int, bool) {
	in := false
	for i, l := range SplitLines(src) {
		switch {
		case strings.HasPrefix(l, parent+":"):
			in = true
		case in && l != "" && l[0] != ' ' && l[0] != '#':
			in = false
		case in && strings.HasPrefix(l, "  "+key+":"):
			return i + 1, true
		}
	}
	return 0, false
}
