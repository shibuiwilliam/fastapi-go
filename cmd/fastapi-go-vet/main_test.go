package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const demoGoMod = `module demo

go 1.25

require github.com/shibuiwilliam/fastapi-go v0.0.0

replace github.com/shibuiwilliam/fastapi-go => %s
`

const demoMain = `package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

type In struct {
	ItemID int    ` + "`path:\"item_id\" gt:\"0\"`" + `
	Name   string ` + "`query:\"name\" maxlength:\"3\"`" + `
}

type Out struct{}

func h(ctx context.Context, in In) (Out, error) { return Out{}, nil }

func main() {
	app := fastapi.New()
	fastapi.Get(app, "/items/{id}", h)
}
`

// TestBinary builds the command and runs it both on its own and as a go vet
// tool, on a small module that has two mistakes.
func TestBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the command and a module")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "fastapi-go-vet")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	demo := filepath.Join(dir, "demo")
	if err := os.Mkdir(demo, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"go.mod":  strings.Replace(demoGoMod, "%s", root, 1),
		"main.go": demoMain,
	} {
		if err := os.WriteFile(filepath.Join(demo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		`unknown tag "maxlength"; did you mean "max_length"`,
		`path parameter "item_id" (In.ItemID) has no {item_id} placeholder in "/items/{id}"`,
	}
	for name, argv := range map[string][]string{
		"single":  {bin, "./..."},
		"vettool": {"go", "vet", "-vettool=" + bin, "./..."},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Dir = demo
			cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("exit status 0, want a failure\n%s", out)
			}
			for _, w := range want {
				if !strings.Contains(string(out), w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
		})
	}
}
