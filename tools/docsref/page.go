package main

import (
	"fmt"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// updatePage replaces the generated region of a reference page with body and
// leaves every other line alone. A page without a region gets one at its end;
// a page without an H1 gets title as its H1; a stub page loses "stub: true"
// (and its front matter when that was all it held), because the index makes it
// a page with content.
func updatePage(src, title, body string) (string, error) {
	lines := docsfmt.SplitLines(src)
	lines = dropStub(src, lines)

	bodyLines := docsfmt.SplitLines(body)
	start, end, err := docsfmt.FindRefRegion(lines)
	if err != nil {
		return "", err
	}
	if start >= 0 {
		out := append([]string(nil), lines[:start+1]...)
		out = append(out, bodyLines...)
		out = append(out, lines[end:]...)
		return strings.Join(out, "\n") + "\n", nil
	}

	if !hasH1(lines) {
		at := frontMatterEnd(lines)
		lines = append(lines[:at:at], append([]string{"# " + title, ""}, lines[at:]...)...)
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	lines = append(lines, "", docsfmt.RefStartMarker)
	lines = append(lines, bodyLines...)
	lines = append(lines, docsfmt.RefEndMarker)
	return strings.Join(lines, "\n") + "\n", nil
}

// dropStub removes "stub: true" from the front matter, and the whole front
// matter when nothing else is left in it.
func dropStub(src string, lines []string) []string {
	fm := docsfmt.Parse(src).Front
	if fm == nil || fm.EndLine == 0 {
		return lines
	}
	stub := 0
	for _, e := range fm.Entries {
		if e.Key == "stub" && e.Value == "true" {
			stub = e.Line
		}
	}
	if stub == 0 {
		return lines
	}
	lines = append(lines[:stub-1:stub-1], lines[stub:]...)
	end := fm.EndLine - 2 // index of the closing "---", which moved up by one line
	for _, l := range lines[1:end] {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			return lines
		}
	}
	lines = lines[end+1:]
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	return lines
}

// frontMatterEnd is the index of the first line after the front matter.
func frontMatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			i++
			for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
				i++
			}
			return i
		}
	}
	return 0
}

// hasH1 reports whether the page has a "# " heading outside code fences.
func hasH1(lines []string) bool {
	for _, l := range docsfmt.Parse(strings.Join(lines, "\n")).Lines {
		if l.Kind == docsfmt.LineText && strings.HasPrefix(l.Text, "# ") {
			return true
		}
	}
	return false
}

// firstDifference is the 1-based number of the first line where a and b differ.
func firstDifference(a, b string) int {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) && i < len(bl); i++ {
		if al[i] != bl[i] {
			return i + 1
		}
	}
	return min(len(al), len(bl)) + 1
}

func pageError(rel string, err error) error { return fmt.Errorf("%s: %w", rel, err) }
