package docsfmt

import (
	"strings"
	"testing"
)

const quickstartMain = `package main

//docs:start app
func main() {
	println("hi")
}

//docs:end app
`

const quickstartBlock = "```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```"

func readmeEnv(t *testing.T) *Env {
	t.Helper()
	repo := mkRepo(t, map[string]string{"examples/quickstart/main.go": quickstartMain})
	return &Env{Repo: repo, Lang: "en", Page: "README.md", Strings: DefaultStrings()}
}

const readmeBegin = "<!-- docsmacro:begin {* examples/quickstart/main.go region[app] *} -->"
const readmeEnd = "<!-- docsmacro:end -->"

func TestExpandReadmeWithoutMarkersIsANoOp(t *testing.T) {
	t.Parallel()
	src := "# Title\r\n\r\nNo markers.\n```go\n// <!-- docsmacro:begin {* x *} -->\n```\nlast line without newline"
	r := ExpandReadme(readmeEnv(t), src)
	if r.Out != src || len(r.Blocks) != 0 || len(r.Problems) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestExpandReadmeFillsAndRefreshesABlock(t *testing.T) {
	t.Parallel()
	env := readmeEnv(t)
	for name, inside := range map[string]string{
		"empty": "",
		"stale": "```go\nold\n```\n",
	} {
		src := "# T\n\nbefore  \n" + readmeBegin + "\n" + inside + readmeEnd + "\nafter\n"
		r := ExpandReadme(env, src)
		want := "# T\n\nbefore  \n" + readmeBegin + "\n" + quickstartBlock + "\n" + readmeEnd + "\nafter\n"
		if len(r.Problems) != 0 || r.Out != want {
			t.Fatalf("%s: problems %v\ngot  %q\nwant %q", name, r.Problems, r.Out, want)
		}
		if len(r.Blocks) != 1 || !r.Blocks[0].Changed || r.Blocks[0].Line != 4 || r.Blocks[0].Directive != "{* examples/quickstart/main.go region[app] *}" {
			t.Fatalf("%s: blocks %+v", name, r.Blocks)
		}
		again := ExpandReadme(env, r.Out)
		if again.Out != r.Out || again.Blocks[0].Changed {
			t.Fatalf("%s: second run changed the text: %+v", name, again.Blocks)
		}
	}
}

func TestExpandReadmeKeepsEverythingOutsideTheBlocks(t *testing.T) {
	t.Parallel()
	src := "a\r\n" + readmeBegin + "\r\nx\r\n" + readmeEnd + "\r\n\r\n\r\ntail  "
	r := ExpandReadme(readmeEnv(t), src)
	if len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if !strings.HasPrefix(r.Out, "a\r\n"+readmeBegin) || !strings.HasSuffix(r.Out, readmeEnd+"\r\n\r\n\r\ntail  ") {
		t.Fatalf("outside text changed: %q", r.Out)
	}
}

func TestExpandReadmeTwoBlocks(t *testing.T) {
	t.Parallel()
	src := readmeBegin + "\n" + readmeEnd + "\ntext\n" + readmeBegin + "\n" + quickstartBlock + "\n" + readmeEnd + "\n"
	r := ExpandReadme(readmeEnv(t), src)
	if len(r.Blocks) != 2 || !r.Blocks[0].Changed || r.Blocks[1].Changed || r.Blocks[1].Line != 4 {
		t.Fatalf("%+v", r.Blocks)
	}
}

func TestExpandReadmeProblems(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src string
		line      int
		msg       string
	}{
		{"end without begin", "a\n" + readmeEnd + "\n", 2, "without a docsmacro:begin"},
		{"begin without end", "a\n" + readmeBegin + "\ncode\n", 2, "never closed"},
		{"nested", readmeBegin + "\n" + readmeBegin + "\n" + readmeEnd + "\n", 2, "nested"},
		{"malformed marker", "<!-- docsmacro:begin examples/quickstart/main.go -->\n" + readmeEnd + "\n", 1, "malformed"},
		{"typo", "<!-- docsmacro:stat {* x *} -->\n", 1, "malformed"},
		{"bad directive", "<!-- docsmacro:begin {* examples/quickstart/main.go region[nope] *} -->\n" + readmeEnd + "\n", 1, "nope"},
		{"missing file", "<!-- docsmacro:begin {* examples/none/main.go *} -->\n" + readmeEnd + "\n", 1, "does not exist"},
		{"outside the roots", "<!-- docsmacro:begin {* cmd/main.go *} -->\n" + readmeEnd + "\n", 1, "path must be under"},
		{"builtin", "<!-- docsmacro:begin {* @fastapi *} -->\n" + readmeEnd + "\n", 1, "@fastapi"},
	}
	for _, tc := range cases {
		r := ExpandReadme(readmeEnv(t), tc.src)
		if len(r.Problems) == 0 || r.Out != tc.src {
			t.Errorf("%s: problems %v, text left unchanged: %v", tc.name, r.Problems, r.Out == tc.src)
			continue
		}
		p := r.Problems[0]
		if p.Line != tc.line || !strings.Contains(p.Msg, tc.msg) {
			t.Errorf("%s: got line %d %q, want line %d containing %q", tc.name, p.Line, p.Msg, tc.line, tc.msg)
		}
	}
}

func FuzzExpandReadme(f *testing.F) {
	for _, s := range []string{
		"", "# T\n", readmeBegin + "\n" + readmeEnd + "\n", readmeBegin + "\nx\n", readmeEnd, "<!-- docsmacro:",
		"```\n" + readmeBegin + "\n```\n", readmeBegin + "\r\n" + readmeEnd + "\r\ntail",
	} {
		f.Add(s)
	}
	repo := NewRepo(f.TempDir())
	env := &Env{Repo: repo, Lang: "en", Page: "README.md", Strings: DefaultStrings()}
	f.Fuzz(func(t *testing.T, s string) {
		r := ExpandReadme(env, s)
		if len(r.Problems) > 0 && r.Out != s {
			t.Fatalf("problems but the text changed: %q", s)
		}
		if len(r.Problems) == 0 {
			// without problems the output expands to itself
			again := ExpandReadme(env, r.Out)
			if again.Out != r.Out {
				t.Fatalf("not idempotent for %q", s)
			}
		}
	})
}
