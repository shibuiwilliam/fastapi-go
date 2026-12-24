package docsfmt

import (
	"fmt"
	"strings"
)

// The markers of the generated region of a reference page. tools/docsref
// writes the API index of a package between them (docs/design/public-docs.md
// section 3.4 and the reference pages RF-02, RF-07 to RF-18); everything
// outside the markers is hand-written text.
const (
	RefStartMarker = "<!-- docsref:start -->"
	RefEndMarker   = "<!-- docsref:end -->"
)

// FindRefRegion locates the generated region in the lines of a page. It
// returns the 0-based indexes of the start and the end marker line, or -1 and
// -1 when the page has no region. A marker without its partner, markers in the
// wrong order and more than one region are errors. A marker line is a line
// that equals the marker after trimming white space.
func FindRefRegion(lines []string) (start, end int, err error) {
	start, end = -1, -1
	for i, l := range lines {
		switch strings.TrimSpace(l) {
		case RefStartMarker:
			if start >= 0 {
				return -1, -1, fmt.Errorf("line %d: more than one %s region", i+1, RefStartMarker)
			}
			start = i + 1
		case RefEndMarker:
			if start < 0 {
				return -1, -1, fmt.Errorf("line %d: %s without a preceding %s", i+1, RefEndMarker, RefStartMarker)
			}
			if end >= 0 {
				return -1, -1, fmt.Errorf("line %d: more than one %s region", i+1, RefStartMarker)
			}
			end = i + 1
		}
	}
	switch {
	case start < 0:
		return -1, -1, nil
	case end < 0:
		return -1, -1, fmt.Errorf("line %d: %s is never closed with %s", start, RefStartMarker, RefEndMarker)
	}
	return start - 1, end - 1, nil
}
