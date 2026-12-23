package docsfmt

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// FMEntry is one "key: value" line of a front matter block.
type FMEntry struct {
	Key, Value string
	Line       int
}

// FrontMatter is the "---" block at the top of a Markdown file. Only flat
// "key: value" lines are understood (the site's keys are stub, source_hash,
// description, search and hide).
type FrontMatter struct {
	Entries   []FMEntry
	StartLine int // 1: front matter always starts on the first line
	EndLine   int // line of the closing "---"; 0 when it is missing
	// Problems are malformed lines, as (line, message).
	Problems []FMProblem
	// Second reports a second "---" block directly after the first.
	Second bool
}

// FMProblem is a malformed front matter line.
type FMProblem struct {
	Line int
	Msg  string
}

var fmKeyRE = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_-]*)\s*:\s*(.*?)\s*$`)

func parseFront(lines []string) *FrontMatter {
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil
	}
	fm := &FrontMatter{StartLine: 1}
	for i := 1; i < len(lines); i++ {
		t := strings.TrimRight(lines[i], " \t")
		if t == "---" || t == "..." {
			fm.EndLine = i + 1
			break
		}
		if strings.TrimSpace(t) == "" || strings.HasPrefix(strings.TrimSpace(t), "#") {
			continue
		}
		m := fmKeyRE.FindStringSubmatch(t)
		if m == nil {
			fm.Problems = append(fm.Problems, FMProblem{Line: i + 1, Msg: fmt.Sprintf("cannot parse %q (use flat \"key: value\" lines)", t)})
			continue
		}
		fm.Entries = append(fm.Entries, FMEntry{Key: m[1], Value: unquote(m[2]), Line: i + 1})
	}
	if fm.EndLine == 0 {
		fm.Problems = append(fm.Problems, FMProblem{Line: 1, Msg: "front matter is not closed with \"---\""})
		return fm
	}
	for i := fm.EndLine; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		if strings.TrimRight(lines[i], " \t") == "---" {
			fm.Second = true
		}
		break
	}
	return fm
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

// Get returns the value of the first entry with the key.
func (f *FrontMatter) Get(key string) (string, bool) {
	if f == nil {
		return "", false
	}
	for _, e := range f.Entries {
		if e.Key == key {
			return e.Value, true
		}
	}
	return "", false
}

// SourceHash returns the source_hash of an English page: the first 12 hex
// digits of the SHA-256 of its normalized source (docs/design/public-docs.md
// section 2.6). Normalization drops the front matter, converts line endings to
// LF, removes trailing spaces and tabs of every line and removes leading and
// trailing blank lines, so that only changes to the content change the hash.
func SourceHash(src string) string {
	lines := SplitLines(src)
	if fm := parseFront(lines); fm != nil && fm.EndLine > 0 {
		lines = lines[fm.EndLine:]
	}
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

// SetFrontMatterKey returns src with "key: value" set in its front matter: an
// existing entry is replaced, otherwise the entry is added at the end of the
// block. A file without front matter gets a new block. Other lines are kept as
// they are.
func SetFrontMatterKey(src, key, value string) string {
	crlf := strings.Contains(src, "\r\n")
	lines := SplitLines(src)
	entry := key + ": " + value
	var out []string
	if fm := parseFront(lines); fm != nil && fm.EndLine > 0 {
		replaced := false
		for i, l := range lines[:fm.EndLine-1] {
			if i == 0 {
				out = append(out, l)
				continue
			}
			if m := fmKeyRE.FindStringSubmatch(strings.TrimRight(l, " \t")); len(m) == 3 && m[1] == key {
				if !replaced {
					out = append(out, entry)
					replaced = true
				}
				continue
			}
			out = append(out, l)
		}
		if !replaced {
			out = append(out, entry)
		}
		out = append(out, lines[fm.EndLine-1:]...)
	} else {
		out = append([]string{"---", entry, "---", ""}, lines...)
	}
	sep := "\n"
	if crlf {
		sep = "\r\n"
	}
	return strings.Join(out, sep) + sep
}
