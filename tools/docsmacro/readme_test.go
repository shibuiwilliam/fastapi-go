package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const readmeBegin = "<!-- docsmacro:begin {* examples/body/main.go region[item] *} -->"
const readmeEnd = "<!-- docsmacro:end -->"
const readmeBlock = "```go\ntype Item struct{}\n```"

func runReadme(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(context.Background(), append([]string{"readme", "-root", root}, args...), &out, &errb)
	return code, out.String(), errb.String()
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReadmeWithoutMarkersOrFileSucceeds(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	if code, _, errb := runReadme(t, root); code != 0 {
		t.Fatalf("no README: %d %s", code, errb)
	}
	src := "# Title\n\nNothing to embed.\n"
	root = writeRepo(t, map[string]string{"README.md": src})
	for _, args := range [][]string{nil, {"-check"}} {
		if code, _, errb := runReadme(t, root, args...); code != 0 {
			t.Fatalf("%v: %d %s", args, code, errb)
		}
	}
	if got := readFile(t, root, "README.md"); got != src {
		t.Fatalf("README changed: %q", got)
	}
}

func TestReadmeWritesTheBlockAndIsIdempotent(t *testing.T) {
	t.Parallel()
	src := "# T\n\n" + readmeBegin + "\n```go\nstale\n```\n" + readmeEnd + "\n\ntail\n"
	root := writeRepo(t, map[string]string{"README.md": src})
	want := "# T\n\n" + readmeBegin + "\n" + readmeBlock + "\n" + readmeEnd + "\n\ntail\n"

	// -check fails and does not write
	code, _, errb := runReadme(t, root, "-check")
	if code != 1 || !strings.Contains(errb, "README.md:3:") || !strings.Contains(errb, "docsmacro readme") {
		t.Fatalf("-check: %d %q", code, errb)
	}
	if got := readFile(t, root, "README.md"); got != src {
		t.Fatalf("-check wrote the README: %q", got)
	}

	code, out, errb := runReadme(t, root)
	if code != 0 {
		t.Fatalf("write: %d %s", code, errb)
	}
	if !strings.Contains(out, "README.md") {
		t.Errorf("no message: %q", out)
	}
	if got := readFile(t, root, "README.md"); got != want {
		t.Fatalf("README:\n%q\nwant\n%q", got, want)
	}
	if code, _, errb := runReadme(t, root, "-check"); code != 0 {
		t.Fatalf("-check after write: %d %s", code, errb)
	}
	// a second run changes nothing, not even the modification time
	before, _ := os.Stat(filepath.Join(root, "README.md"))
	if code, _, _ := runReadme(t, root); code != 0 {
		t.Fatal("second run failed")
	}
	after, _ := os.Stat(filepath.Join(root, "README.md"))
	if !before.ModTime().Equal(after.ModTime()) {
		t.Error("a second run rewrote an up-to-date README")
	}
}

func TestReadmeProblemsFailWithoutWriting(t *testing.T) {
	t.Parallel()
	src := "# T\n\n" + readmeBegin + "\nx\n" + readmeEnd + "\n\n<!-- docsmacro:begin {* examples/none/x.go *} -->\n" + readmeEnd + "\n"
	root := writeRepo(t, map[string]string{"README.md": src})
	for _, args := range [][]string{nil, {"-check"}} {
		code, _, errb := runReadme(t, root, args...)
		if code != 1 || !strings.Contains(errb, "README.md:7:") || !strings.Contains(errb, "does not exist") {
			t.Fatalf("%v: %d %q", args, code, errb)
		}
	}
	if got := readFile(t, root, "README.md"); got != src {
		t.Fatalf("README written despite a problem: %q", got)
	}
}

func TestReadmeUsage(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	if code, _, _ := runReadme(t, root, "extra"); code != 2 {
		t.Errorf("extra argument: %d", code)
	}
}
