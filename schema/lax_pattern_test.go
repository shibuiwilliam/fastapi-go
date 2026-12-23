package schema

import (
	"encoding/json"
	"regexp"
	"testing"
)

func TestUnicodeClassesRewrite(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{`abc`, `abc`},
		{`^\d+$`, `^\p{Nd}+$`},
		{`\D`, `\P{Nd}`},
		{`\\d`, `\\d`},         // an escaped backslash, then d
		{`\.\d`, `\.\p{Nd}`},   // other escapes stay
		{`[\d_]`, `[\p{Nd}_]`}, // inside a bracket expression
		{`[^\d]`, `[^\p{Nd}]`},
		{`[]\d]`, `[]\p{Nd}]`}, // a leading ] is a literal
		{`[[:alpha:]\d]`, `[[:alpha:]\p{Nd}]`},
		{`[\W]`, `[\W]`}, // not expressible inside a class in RE2: left alone
		{`\p{L}+\x41`, `\p{L}+\x41`},
		{`a\`, `a\`},
		{`\d[`, `\p{Nd}[`},
	} {
		if got := unicodeClasses(c.in); got != c.want {
			t.Errorf("unicodeClasses(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, p := range []string{`\w`, `\W`, `\s`, `\S`, `[\w.-]`, `[\s,]`, `^\w+@\w+\.\w+$`, `(\d{3})-\s*\d`} {
		if _, err := regexp.Compile(unicodeClasses(p)); err != nil {
			t.Errorf("unicodeClasses(%q) = %q does not compile: %v", p, unicodeClasses(p), err)
		}
	}
}

// TestUnicodeClassesGolden compares Go's regexp on the rewritten pattern with
// what pydantic (the Rust regex engine) matches for the same pattern and string.
func TestUnicodeClassesGolden(t *testing.T) {
	var raw struct {
		Pattern struct {
			Patterns []string `json:"patterns"`
			Inputs   []string `json:"inputs"`
			Matches  [][]bool `json:"matches"`
		} `json:"pattern"`
	}
	data := goldenBytes(t)
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	pc := raw.Pattern
	if len(pc.Patterns) == 0 {
		t.Fatal("no pattern cases")
	}
	for i, p := range pc.Patterns {
		re, err := regexp.Compile(unicodeClasses(p))
		if err != nil {
			t.Errorf("%q -> %q: %v", p, unicodeClasses(p), err)
			continue
		}
		for j, s := range pc.Inputs {
			if got := re.MatchString(s); got != pc.Matches[i][j] {
				t.Errorf("pattern %q on %q: Go matches %v, pydantic %v", p, s, got, pc.Matches[i][j])
			}
		}
	}
	// the point of the rewrite, stated directly
	if !regexp.MustCompile(unicodeClasses(`^\d+$`)).MatchString("٣") || regexp.MustCompile(`^\d+$`).MatchString("٣") {
		t.Error(`^\d+$ must match "٣" only after the rewrite`)
	}
}
