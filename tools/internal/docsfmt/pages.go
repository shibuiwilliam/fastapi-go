package docsfmt

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PageRow is a row of a page table of docs/design/public-docs.md appendix A.
type PageRow struct {
	Line        int
	ID          string
	Path        string
	FastAPI     string // an ID (matrix pages), a FastAPI path, or "—"
	Examples    []string
	Facts       string
	Differences string // "—" when the page has no "Differences from FastAPI" section
	Depends     string
	Task        string
}

// Dash is the "none" value of the appendix tables.
const Dash = "—"

// PageTableProblem is a malformed table row.
type PageTableProblem struct {
	Line int
	Msg  string
}

const (
	pagesBegin = "<!-- docscheck:pages:begin -->"
	pagesEnd   = "<!-- docscheck:pages:end -->"
)

var (
	pageIDRE    = regexp.MustCompile(`^(?:[TAH]\d\d|(?:ST|LN|GQ|GR|CL|DP|RF|MG|CP|AB|CT)-\d\d)$`)
	exampleRE   = regexp.MustCompile(`examples/[A-Za-z0-9_-]+`)
	pageHeaders = []string{"ID", "Path", "FastAPI", "Examples", "Facts", "Differences", "Depends", "Task"}
)

// ValidPageID reports whether id has the format of appendix A section A.0.
func ValidPageID(id string) bool { return pageIDRE.MatchString(id) }

// ParsePageTables reads every table between "<!-- docscheck:pages:begin -->"
// and "<!-- docscheck:pages:end -->" (public-docs.md section A.0). Cells are
// separated by "|" (a "|" never appears inside a cell).
func ParsePageTables(src string) ([]PageRow, []PageTableProblem) {
	var (
		rows     []PageRow
		problems []PageTableProblem
		in       bool
	)
	for i, l := range SplitLines(src) {
		n := i + 1
		t := strings.TrimSpace(l)
		switch {
		case t == pagesBegin:
			in = true
			continue
		case t == pagesEnd:
			in = false
			continue
		case !in || !strings.HasPrefix(t, "|"):
			continue
		}
		cells := splitRow(t)
		if len(cells) != len(pageHeaders) {
			problems = append(problems, PageTableProblem{n, fmt.Sprintf("a row has %d columns, want %d (a \"|\" inside a cell?)", len(cells), len(pageHeaders))})
			continue
		}
		if cells[0] == "ID" {
			for j, h := range pageHeaders {
				if cells[j] != h {
					problems = append(problems, PageTableProblem{n, fmt.Sprintf("column %d is %q, want %q", j+1, cells[j], h)})
				}
			}
			continue
		}
		if strings.Trim(cells[0], "-: ") == "" {
			continue
		}
		r := PageRow{Line: n, ID: cells[0], Path: strings.Trim(cells[1], "` "), FastAPI: strings.Trim(cells[2], "` "),
			Facts: cells[4], Differences: cells[5], Depends: cells[6], Task: cells[7]}
		if cells[3] != Dash {
			r.Examples = exampleRE.FindAllString(cells[3], -1)
		}
		rows = append(rows, r)
	}
	return rows, problems
}

func splitRow(t string) []string {
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	cells := strings.Split(t, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// CompatRow is a row of the compatibility matrix, docs/compat.md section 3.
type CompatRow struct {
	Line   int
	ID     string // T01..T51, A01..A36, H01..H12
	No     int
	Path   string // FastAPI's page, which is also the path of the page of this site
	Status string // as written in compat.md
	Tasks  string
}

var (
	compatSectionRE = regexp.MustCompile(`^###\s+3\.(\d)\s+(tutorial|advanced|how-to)\b`)
	compatRowRE     = regexp.MustCompile(`^\|\s*(\d+)\s*\|\s*` + "`" + `([^` + "`" + `]+)` + "`" + `\s*\|`)
)

// ParseCompat reads the three tables of docs/compat.md section 3.
func ParseCompat(src string) []CompatRow {
	var (
		rows   []CompatRow
		prefix string
	)
	for i, l := range SplitLines(src) {
		if strings.HasPrefix(l, "## ") || strings.HasPrefix(l, "### ") {
			prefix = ""
		}
		if m := compatSectionRE.FindStringSubmatch(l); m != nil {
			switch m[2] {
			case "tutorial":
				prefix = "T"
			case "advanced":
				prefix = "A"
			default:
				prefix = "H"
			}
			continue
		}
		if prefix == "" {
			continue
		}
		m := compatRowRE.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		no, _ := strconv.Atoi(m[1])
		cells := strings.SplitN(l, "|", 7) // "", No, Page, Tasks, Status, Note...
		r := CompatRow{Line: i + 1, No: no, ID: fmt.Sprintf("%s%02d", prefix, no), Path: m[2]}
		if len(cells) >= 5 {
			r.Tasks = strings.TrimSpace(cells[3])
			r.Status = strings.TrimSpace(cells[4])
		}
		rows = append(rows, r)
	}
	return rows
}

// Status keys, used with the "status.<key>" strings.
const (
	StatusCompatible   = "compatible"
	StatusApprox       = "approx"
	StatusPartial      = "partial"
	StatusAlternative  = "alternative"
	StatusUnsupported  = "unsupported"
	StatusUnverified   = "unverified"
	statusUnknownValue = ""
)

// StatusKey maps the state written in docs/compat.md to a status key (the
// table of docs/design/public-docs.md section 4.5). The words are Compatible,
// Done, Approximate, Partial, Alternative, Unsupported (optionally followed by
// a parenthesized reason) and Not started. Case and runs of white space do not
// matter. It returns "" for a value that is not in the table.
func StatusKey(state string) string {
	s := strings.ToLower(strings.Join(strings.Fields(state), " "))
	if rest, ok := strings.CutPrefix(s, "unsupported"); ok {
		rest = strings.TrimSpace(rest)
		if rest == "" || (strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")")) {
			return StatusUnsupported
		}
		return statusUnknownValue
	}
	switch s {
	case "compatible", "done":
		return StatusCompatible
	case "approximate":
		return StatusApprox
	case "partial":
		return StatusPartial
	case "alternative":
		return StatusAlternative
	case "not started":
		return StatusUnverified
	}
	return statusUnknownValue
}
