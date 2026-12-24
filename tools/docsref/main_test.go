package main

import (
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden pages under testdata/golden")

const fixtureDir = "testdata/fx"

// copyTree copies the fixture into a fresh temporary directory.
func copyTree(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func fxConfig(root string) Config {
	return Config{Root: root, RefDir: "site/docs/en/reference", Pages: []Page{{Name: "fx", Dir: "."}, {Name: "lib", Dir: "lib"}}}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// compareGolden compares got with testdata/golden/<name>; -update rewrites it.
func compareGolden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", "golden", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want := readFile(t, p)
	if got != want {
		t.Errorf("%s differs from the golden file (run go test ./tools/docsref -update after checking the diff)\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestGoldenPages(t *testing.T) {
	root := copyTree(t, fixtureDir)
	results, err := Build(fxConfig(root))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	for _, r := range results {
		compareGolden(t, filepath.Base(r.Rel)+".golden", r.New)
	}
}

func TestDeterministic(t *testing.T) {
	root := copyTree(t, fixtureDir)
	a, err := Build(fxConfig(root))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(fxConfig(root))
	if err != nil {
		t.Fatal(err)
	}
	for i := range a {
		if a[i].New != b[i].New {
			t.Errorf("%s: two runs differ", a[i].Rel)
		}
	}
}

// pageOf returns the generated page for a package of the fixture.
func pageOf(t *testing.T, name string) string {
	t.Helper()
	results, err := Build(fxConfig(copyTree(t, fixtureDir)))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if filepath.Base(r.Rel) == name+".md" {
			return r.New
		}
	}
	t.Fatalf("no page for %s", name)
	return ""
}

func TestRowsOfSubPackage(t *testing.T) {
	page := pageOf(t, "lib")
	for _, want := range []string{
		// types, with members under the type
		"| `lib.Mode` | `type Mode uint8` | Mode selects a mode (e.g. fast or slow). |",
		"| `lib.Config` | `type Config struct` | Config configures things. |",
		"| `lib.Config.Name` | `Name string` | Name is the name. |",
		"| `lib.Config.Port` | `Port int` | Port is the port; zero means the default. |",
		"| `lib.Config.Base` | `Base` | ",
		"| `lib.Config.Tags` | `Tags map[string]string` | ",
		"| `lib.Config.Inline` | `Inline struct{ ... }` | ",
		"| `lib.Config.Run` | `func (c *Config) Run(ctx context.Context, opts ...Option) error` | Run runs c (FastAPI: run). |",
		"| `lib.Config.String` | `func (c Config) String() string` | String implements fmt.Stringer. |",
		"| `lib.Store.Get` | `Get(key string) (string, bool)` | Get returns the value for key. |",
		"| `lib.Store.Put` | `Put(key, value string)` | ",
		"| `lib.Alias` | `type Alias = Config` | Alias is another name for Config. |",
		"| `lib.Set` | `type Set[T comparable] map[T]struct{}` | ",
		"| `lib.Num` | `type Num interface` | Num constrains numbers. |",
		"| `lib.Option` | `type Option func(*Config)` | Option is a functional option. |",
		// functions, constructors included, one line each
		"| `lib.New` | `func New[T any](x T) *Config` | New creates a Config. |",
		"| `lib.Convert` | `func Convert(a, b int, c func(int) error, d ...string) (int, error)` | **Unstable.** Convert converts a value with a callback. |",
		"| `lib.Old` | `func Old()` | **Deprecated.** Old does the old thing. Use New instead. |",
		"| `lib.Sum` | `func Sum[T ~int | ~float64](xs ...T) T` | Sum adds the numbers (a pipe \\| in prose). |",
		// constants and variables
		"| `lib.ModeFast` | `const ModeFast Mode = iota` | ModeFast is the fast mode. |",
		"| `lib.ModeSlow` | `const ModeSlow Mode` | The modes. |",
		"| `lib.Version` | `const Version = \"1.0\"` | ",
		"| `lib.ErrNope` | `var ErrNope = errors.New(\"nope\")` | ErrNope is returned for nothing. |",
		"| `lib.Timeout` | `var Timeout = 30` | Timeout is a variable without a documented type. |",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks the row\n%s\nin:\n%s", want, page)
		}
	}
	for _, bad := range []string{"unexported", "hidden", "modeHidden", "private", "lib.Store.String"} {
		if strings.Contains(page, bad) {
			t.Errorf("page lists %q, which is not exported", bad)
		}
	}
	for _, want := range []string{"## Types { #types }", "## Functions { #functions }", "## Constants { #constants }", "## Variables { #variables }"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks the heading %q", want)
		}
	}
	if strings.Contains(page, "The second sentence is not shown") {
		t.Error("the description is longer than the first sentence")
	}
}

func TestMarkdownHostileDescription(t *testing.T) {
	page := pageOf(t, "lib")
	var row string
	for _, l := range strings.Split(page, "\n") {
		if strings.HasPrefix(l, "| `lib.Both` |") {
			row = l
		}
	}
	if row == "" {
		t.Fatal("no row for lib.Both")
	}
	for _, want := range []string{`\*stars\*`, `&lt;angle&gt;`, `a_b`, `\_lead`, "`Config`", "`Config.Run`"} {
		if !strings.Contains(row, want) {
			t.Errorf("row %q lacks %q", row, want)
		}
	}
	for _, l := range strings.Split(page, "\n") {
		if strings.HasPrefix(l, "| ") && cellSeparators(l) != 4 {
			t.Errorf("row has %d cell separators, want 4: %s", cellSeparators(l), l)
		}
	}
}

// cellSeparators counts the pipes of a table row that separate cells: not the
// escaped ones and not the ones inside a code span.
func cellSeparators(row string) int {
	n, inCode := 0, false
	for i := 0; i < len(row); i++ {
		switch row[i] {
		case '`':
			inCode = !inCode
		case '\\':
			if !inCode {
				i++
			}
		case '|':
			if !inCode {
				n++
			}
		}
	}
	return n
}

func TestRootAliasMembersComeFromCore(t *testing.T) {
	page := pageOf(t, "fx")
	for _, want := range []string{
		"| `fx.Server` | `type Server = core.Server` | Server is a server (Go: core.Server). |",
		"| `fx.Server.Addr` | `Addr string` | Addr is the listen address, for example \":8000\". |",
		"| `fx.Server.Port` | `Port int` | Port is the port. |",
		"| `fx.Server.Close` | `func (s *Server) Close() error` | Close stops the server. |",
		"| `fx.Server.Serve` | `func (s *Server) Serve(ctx context.Context) error` | Serve serves until ctx ends. |",
		"| `fx.Handler` | `type Handler = core.Handler` | Handler handles a request (e.g. a GET). |",
		"| `fx.Handler.Handle` | `Handle(r string) error` | Handle handles r. |",
		"| `fx.Opt` | `type Opt[T any] = core.Opt[T]` | Opt is an optional value, e.g. a patch field. |",
		"| `fx.Opt.Value` | `Value T` | ",
		"| `fx.Start` | `func Start(ctx context.Context, s *Server) error` | Start starts s. |",
		"| `fx.DefaultPort` | `const DefaultPort = core.DefaultPort` | ",
		"| `fx.ErrClosed` | `var ErrClosed = core.ErrClosed` | ErrClosed is returned by a closed Server. |",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks the row\n%s\nin:\n%s", want, page)
		}
	}
	if strings.Contains(page, "hidden") || strings.Contains(page, "unexported") {
		t.Error("page lists an unexported member")
	}
}

func TestPageKeepsTextOutsideTheRegion(t *testing.T) {
	page := pageOf(t, "fx")
	for _, want := range []string{
		"---\ndescription: The fx fixture\n---\n",
		"# fx Package\n\nHand-written introduction that the generator must keep.\n\n<!-- docsref:start -->\n",
		"<!-- docsref:end -->\n\n## Notes { #notes }\n\nHand-written text after the region.\n",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lost %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "old generated text") {
		t.Error("the old generated text is still there")
	}
}

func TestStubPageLosesStubAndGetsRegion(t *testing.T) {
	page := pageOf(t, "lib")
	if strings.Contains(page, "stub") || strings.HasPrefix(page, "---") {
		t.Errorf("stub front matter is still there:\n%s", page[:60])
	}
	if !strings.HasPrefix(page, "# lib Package\n\n<!-- docsref:start -->\n") || !strings.HasSuffix(page, "<!-- docsref:end -->\n") {
		t.Errorf("unexpected layout:\n%s", page)
	}
}

func TestUpdatePage(t *testing.T) {
	const body = "<!-- generated -->\nBODY\n"
	tests := []struct {
		name, src, want string
		wantErr         string
	}{
		{
			name: "stub only: front matter dropped, region appended",
			src:  "---\nstub: true\n---\n\n# schema Package\n",
			want: "# schema Package\n\n<!-- docsref:start -->\n" + body + "<!-- docsref:end -->\n",
		},
		{
			name: "stub with another key keeps the key",
			src:  "---\nstub: true\ndescription: d\n---\n\n# T\n",
			want: "---\ndescription: d\n---\n\n# T\n\n<!-- docsref:start -->\n" + body + "<!-- docsref:end -->\n",
		},
		{
			name: "no H1: one is created",
			src:  "Some text.\n",
			want: "# x Package\n\nSome text.\n\n<!-- docsref:start -->\n" + body + "<!-- docsref:end -->\n",
		},
		{
			name: "region replaced, rest untouched",
			src:  "# T\n\nintro\n<!-- docsref:start -->\nold\nold2\n<!-- docsref:end -->\ntail\n",
			want: "# T\n\nintro\n<!-- docsref:start -->\n" + body + "<!-- docsref:end -->\ntail\n",
		},
		{
			name:    "end without start",
			src:     "# T\n<!-- docsref:end -->\n",
			wantErr: "docsref:end",
		},
		{
			name:    "start without end",
			src:     "# T\n<!-- docsref:start -->\n",
			wantErr: "docsref:start",
		},
		{
			name:    "two regions",
			src:     "# T\n<!-- docsref:start -->\n<!-- docsref:end -->\n<!-- docsref:start -->\n<!-- docsref:end -->\n",
			wantErr: "more than one",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := updatePage(tt.src, "x Package", body)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tt.want)
			}
			again, err := updatePage(got, "x Package", body)
			if err != nil || again != got {
				t.Errorf("not idempotent: %v\n%q", err, again)
			}
		})
	}
}

func runTool(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestRunCheckAndGenerate(t *testing.T) {
	root := copyTree(t, fixtureDir)
	common := []string{"-root", root, "-ref", "site/docs/en/reference", "-pages", "fx=.,lib=lib"}
	lib := filepath.Join(root, "site/docs/en/reference/lib.md")
	before := readFile(t, lib)

	code, _, stderr := runTool(t, append([]string{"-check"}, common...)...)
	if code != 1 || !strings.Contains(stderr, "lib.md is out of date") {
		t.Fatalf("-check on stale pages: code %d, stderr %q", code, stderr)
	}
	if readFile(t, lib) != before {
		t.Fatal("-check wrote a page")
	}

	if code, _, stderr := runTool(t, common...); code != 0 {
		t.Fatalf("generate: code %d, stderr %q", code, stderr)
	}
	if readFile(t, lib) == before {
		t.Fatal("generate did not write the stub page")
	}
	if code, _, stderr := runTool(t, append([]string{"-check"}, common...)...); code != 0 {
		t.Fatalf("-check after generate: code %d, stderr %q", code, stderr)
	}

	// A change of a doc comment makes the pages stale again.
	src := filepath.Join(root, "lib/lib.go")
	changed := strings.Replace(readFile(t, src), "New creates a Config.", "New creates a fresh Config.", 1)
	if err := os.WriteFile(src, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runTool(t, append([]string{"-check"}, common...)...); code != 1 || !strings.Contains(stderr, "make docs-ref") {
		t.Fatalf("-check after a godoc change: code %d, stderr %q", code, stderr)
	}
}

func TestRunUsageAndErrors(t *testing.T) {
	if code, _, _ := runTool(t, "-nope"); code != 2 {
		t.Errorf("unknown flag: code %d, want 2", code)
	}
	if code, _, _ := runTool(t, "-pages", "broken"); code != 2 {
		t.Errorf("bad -pages: code %d, want 2", code)
	}
	root := copyTree(t, fixtureDir)
	code, _, stderr := runTool(t, "-root", root, "-pages", "missing=missing")
	if code != 1 || !strings.Contains(stderr, "missing") {
		t.Errorf("missing package: code %d, stderr %q", code, stderr)
	}
}
