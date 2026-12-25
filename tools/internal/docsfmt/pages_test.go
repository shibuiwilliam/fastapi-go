package docsfmt

import (
	"reflect"
	"strings"
	"testing"
)

const appendixSample = `# doc

### A.1

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| ST-01 | index.md | index.md | examples/quickstart, examples/a-b | x; y | z | P14-31 | P14-04 |
| T07 | tutorial/body.md | T07 | — | api.md §4 | — | P2-15 | P14-06 |
| bad | only | three |
<!-- docscheck:pages:end -->

| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
| T99 | outside.md | — | — | — | — | — | P14-01 |
`

func TestParsePageTables(t *testing.T) {
	t.Parallel()
	rows, problems := ParsePageTables(appendixSample)
	if len(rows) != 2 || len(problems) != 1 || problems[0].Line != 10 {
		t.Fatalf("rows = %d, problems = %v", len(rows), problems)
	}
	r := rows[0]
	if r.ID != "ST-01" || r.Path != "index.md" || r.Task != "P14-04" || !reflect.DeepEqual(r.Examples, []string{"examples/quickstart", "examples/a-b"}) {
		t.Errorf("row = %+v", r)
	}
	if rows[1].Examples != nil || rows[1].Differences != Dash {
		t.Errorf("row 2 = %+v", rows[1])
	}
}

func TestParsePageTablesHeaderMismatch(t *testing.T) {
	t.Parallel()
	_, problems := ParsePageTables("<!-- docscheck:pages:begin -->\n| ID | Path | FastAPI | Examples | Facts | Diffs | Depends | Task |\n<!-- docscheck:pages:end -->\n")
	if len(problems) != 1 || !strings.Contains(problems[0].Msg, `"Diffs", want "Differences"`) {
		t.Errorf("problems = %v", problems)
	}
}

func TestValidPageID(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"T01", "A36", "H12", "ST-01", "LN-03", "CT-28", "RF-18", "AB-09"} {
		if !ValidPageID(ok) {
			t.Errorf("%s must be valid", ok)
		}
	}
	for _, bad := range []string{"", "T1", "T001", "X01", "ST01", "ST-1", "st-01", "T01 "} {
		if ValidPageID(bad) {
			t.Errorf("%q must be invalid", bad)
		}
	}
}

func TestParseCompat(t *testing.T) {
	t.Parallel()
	rows := ParseCompat(compatMD + "\n| 1 | `ignored.md` | x | Done | |\n")
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].ID != "T01" || rows[0].Path != "tutorial/body.md" || rows[0].Status != "Done" || rows[0].Tasks != "P2-15" {
		t.Errorf("row 0 = %+v", rows[0])
	}
	if rows[2].ID != "A01" || rows[2].Path != "advanced/odd.md" {
		t.Errorf("row 2 = %+v", rows[2])
	}
}

func TestStatusKey(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"Compatible": StatusCompatible, "Done": StatusCompatible, "Approximate": StatusApprox, "Partial": StatusPartial, "Alternative": StatusAlternative,
		"Unsupported": StatusUnsupported, "Unsupported (reason)": StatusUnsupported, "unsupported(because of X)": StatusUnsupported, "Not started": StatusUnverified,
		" dOnE ": StatusCompatible, "NOT   started": StatusUnverified, "  not\tstarted ": StatusUnverified, "Unsupported  (a b)": StatusUnsupported,
		"": "", "Mystery": "", "finished": "", "Unsupportedish": "", "Not": "", "未着手": "", "完了": "", "互換": "",
	}
	for in, want := range cases {
		if got := StatusKey(in); got != want {
			t.Errorf("StatusKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFastAPIURLAndRelLink(t *testing.T) {
	t.Parallel()
	for page, want := range map[string][2]string{
		"tutorial/body.md":  {"https://fastapi.tiangolo.com/tutorial/body/", "tutorial/body"},
		"tutorial/index.md": {"https://fastapi.tiangolo.com/tutorial/", "tutorial"},
		"index.md":          {"https://fastapi.tiangolo.com/", "index"},
	} {
		if u, n := FastAPIURL(page); u != want[0] || n != want[1] {
			t.Errorf("FastAPIURL(%q) = %q, %q", page, u, n)
		}
	}
	for _, c := range [][3]string{
		{"index.md", "compatibility/index.md", "compatibility/index.md"},
		{"tutorial/body.md", "compatibility/index.md", "../compatibility/index.md"},
		{"tutorial/security/x.md", "tutorial/body.md", "../../tutorial/body.md"},
	} {
		if got := RelLink(c[0], c[1]); got != c[2] {
			t.Errorf("RelLink(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
