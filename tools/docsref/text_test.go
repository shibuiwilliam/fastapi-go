package main

import (
	"strings"
	"testing"
)

func TestFirstSentence(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Foo does x. It also does y.", "Foo does x."},
		{"Foo (e.g. a b) does x. Next.", "Foo (e.g. a b) does x."},
		{"Foo, i.e. bar, does x. Next.", "Foo, i.e. bar, does x."},
		{"Foo does a, b, etc. and more. Next sentence.", "Foo does a, b, etc. and more."},
		{"Foo covers a, b, etc. Next sentence.", "Foo covers a, b, etc."},
		{"Foo vs. Bar compares. Next.", "Foo vs. Bar compares."},
		{"Targets FastAPI 0.168.4 and Pydantic 2.14. Next.", "Targets FastAPI 0.168.4 and Pydantic 2.14."},
		{"No final period", "No final period"},
		{"Wrapped\nover two lines. Second.", "Wrapped over two lines."},
		{"Uses `a. b` in code. Next.", "Uses `a. b` in code."},
		{"Ends with a question? Next.", "Ends with a question?"},
		{"See http://example.com/a.b. Next.", "See http://example.com/a.b."},
		{"Version 1.0 is the target.\n\nSecond paragraph. Nope.", "Version 1.0 is the target."},
		{"Introduces a list of things:\n\n - a\n - b", "Introduces a list of things."},
		{"Fails with 'Directory '...' missing' text. Next.", "Fails with 'Directory '...' missing' text."},
		{"Quote \"Directory '...' does not exist\" ends here. Next.", "Quote \"Directory '...' does not exist\" ends here."},
		{"", ""},
		{"Done.", "Done."},
		{"Foo (FastAPI: fastapi.Depends). Next.", "Foo (FastAPI: fastapi.Depends)."},
	}
	for _, tt := range tests {
		if got := firstSentence(tt.in); got != tt.want {
			t.Errorf("firstSentence(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMDText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"a | b", `a \| b`},
		{"*x* and <T>", `\*x\* and &lt;T&gt;`},
		{"snake_case _lead trail_", `snake_case \_lead trail\_`},
		{"see [Foo] and [pkg.Foo.Bar] now", "see `Foo` and `pkg.Foo.Bar` now"},
		{"a []byte and x[i] and [2]int", `a \[\]byte and x\[i\] and \[2\]int`},
		{"`code | with *pipe*` and *x*", "`code | with *pipe*` and \\*x\\*"},
		{"curly {* x *} text", `curly \{\* x \*\} text`},
		{"back\\slash", `back\\slash`},
		{"unbalanced ` tick", "unbalanced \\` tick"},
	}
	for _, tt := range tests {
		if got := mdText(tt.in); got != tt.want {
			t.Errorf("mdText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func FuzzText(f *testing.F) {
	for _, s := range []string{"Foo does x. Next.", "a | b `c | d` [Foo] [x", "e.g. etc. i.e.", "`` ` ``", "[", "\\", "x.\n\ny."} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		first := firstSentence(s)
		if len(first) > len(s)+1 {
			t.Fatalf("firstSentence(%q) = %q is longer than its input", s, first)
		}
		if got := mdText(first); strings.Contains(strings.ReplaceAll(got, "\\|", ""), "\n") {
			t.Fatalf("mdText(%q) contains a line break: %q", first, got)
		}
	})
}
