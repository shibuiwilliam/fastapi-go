package schema

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var classEscapeRange = regexp.MustCompile(`\\[dDwWsS]-`)

// FuzzUnicodeClasses checks the \d \w \s rewrite (lax_pattern.go) on arbitrary
// patterns and subjects:
//
//   - a pattern RE2 accepts still compiles after the rewrite;
//   - on ASCII subjects without a vertical tab (the one ASCII character where
//     Rust's \s and RE2's \s differ) the rewritten pattern matches exactly what
//     the original does, because the Unicode classes only add non-ASCII members;
//   - for the (pattern, subject) pairs of the pydantic golden the answer is the
//     one pydantic-core gave.
func FuzzUnicodeClasses(f *testing.F) {
	golden := map[[2]string]bool{}
	var raw struct {
		Pattern struct {
			Patterns []string `json:"patterns"`
			Inputs   []string `json:"inputs"`
			Matches  [][]bool `json:"matches"`
		} `json:"pattern"`
	}
	if err := json.Unmarshal(goldenBytes(f), &raw); err != nil {
		f.Fatal(err)
	}
	for i, p := range raw.Pattern.Patterns {
		for j, s := range raw.Pattern.Inputs {
			golden[[2]string{p, s}] = raw.Pattern.Matches[i][j]
			f.Add(p, s)
		}
	}
	for _, c := range [][2]string{{`^\d+$`, "123"}, {`\w+@\w+`, "a@b"}, {`[\s,]+`, "a, b"}, {`\W`, "a b"}, {`[^\S]`, " "}, {`(?i)\wX`, "ax"},
		{`\\d`, `\d`}, {`[\d-z]`, "-"}, {`[]\d]`, "]"}, {`\p{L}\d`, "a1"}, {`a\`, "a"}, {`\b\w+\b`, "hello world"}} {
		f.Add(c[0], c[1])
	}
	f.Add(`\é`, "é") // an escaped multi-byte character (RE2 rejects it, as Rust does)
	f.Fuzz(func(t *testing.T, pattern, subject string) {
		if len(pattern) > 200 || len(subject) > 200 {
			return
		}
		// \Q...\E quoting exists in RE2 but not in Rust's regex: Build rejects it
		// (rejectQuoting), so the rewrite is never applied to it.
		if rejectQuoting(pattern) != nil {
			return
		}
		orig, err := regexp.Compile(pattern)
		if err != nil {
			return
		}
		rewritten, err := regexp.Compile(unicodeClasses(pattern))
		if err != nil {
			// "[\s-0]": RE2 reads the "-" after a class escape as a literal, Rust's regex
			// rejects a class as a range end ("invalid range boundary, must be a literal"),
			// and the rewrite, which spells \s out as a range list, ends up rejected too.
			// Failing at schema build is what pydantic does for such a pattern.
			if classEscapeRange.MatchString(pattern) {
				return
			}
			t.Fatalf("%q compiles but its rewrite %q does not: %v", pattern, unicodeClasses(pattern), err)
		}
		got := rewritten.MatchString(subject)
		if want, ok := golden[[2]string{pattern, subject}]; ok && got != want {
			t.Fatalf("pattern %q on %q: Go matches %v, pydantic %v", pattern, subject, got, want)
		}
		ascii := true
		for i := 0; i < len(subject); i++ {
			if subject[i] >= 0x80 || subject[i] == '\v' {
				ascii = false
				break
			}
		}
		// Patterns that spell classes the rewrite leaves alone (\W or \S in a
		// bracket expression) and word boundaries stay ASCII on both sides, so
		// the comparison holds for them too.
		if ascii && !strings.Contains(pattern, `\p`) && !strings.Contains(pattern, `\P`) {
			if want := orig.MatchString(subject); got != want {
				t.Fatalf("pattern %q (rewritten %q) on ASCII %q: %v, original %v", pattern, unicodeClasses(pattern), subject, got, want)
			}
		}
	})
}

// TestUnicodeClassesKeepsEscapedBytes is the regression test of a bug the fuzzer
// found: the byte after a backslash was converted with string(byte), which turns
// 0xC8 (the first byte of "Ƚ") into "È".
func TestUnicodeClassesKeepsEscapedBytes(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"\\Ƚ", "[\\é]", "\\😀"} {
		got := unicodeClasses(p)
		if got != p {
			t.Errorf("unicodeClasses(%q) = %q, want it unchanged", p, got)
		}
		if !utf8.ValidString(got) {
			t.Errorf("unicodeClasses(%q) is not valid UTF-8: %q", p, got)
		}
	}
}

// TestPatternQuotingIsRejected: pydantic-core's Rust regex has no \Q...\E, so a pattern
// that uses it fails the build instead of being read by RE2 (P13-09).
func TestPatternQuotingIsRejected(t *testing.T) {
	t.Parallel()
	for _, p := range []string{`\Qa.b\E`, `x\Q`, `^\Q\d\E+$`, `[\Q]`} {
		if _, err := compilePattern(p); err == nil || !strings.Contains(err.Error(), "does not compile") {
			t.Errorf("compilePattern(%q): err = %v, want a compile error", p, err)
		}
	}
	// an escaped backslash followed by Q is not the quoting
	re, err := compilePattern(`\\Q`)
	if err != nil || !re.MatchString(`\Q`) {
		t.Errorf(`\\Q: %v`, err)
	}
	type M struct {
		S string `json:"s" pattern:"\\Qa.b\\E"`
	}
	if _, err := Compile(reflect.TypeFor[M]()); err == nil || !strings.Contains(err.Error(), `tag "pattern"`) {
		t.Errorf("Compile: err = %v, want the pattern tag to be rejected", err)
	}
}
