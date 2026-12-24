package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const vetHelp = `Usage: fastapi-go vet [ARGS...]

Check a package for mistakes in the declarations that FastAPI finds when it starts: misspelled
struct tags, malformed or misplaced constraint tags, path parameters that do not match the
path and missing or invalid pb tags. It runs the program fastapi-go-vet (found next to this
command or on the PATH) with the arguments, "./..." by default, and exits with its code.

Install it with the version of your choice:
  go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@VERSION

It also works as a go vet tool:
  go vet -vettool=$(which fastapi-go-vet) ./...
`

const vetBinary = "fastapi-go-vet"

// vetInstallHint is the command that installs fastapi-go-vet. The analyzer is a module of
// its own (D-093) with its own tags, so no version is derived from this command's: the hint
// names @latest with a comment that asks for a pinned version in CI.
func vetInstallHint() string {
	return "go install github.com/shibuiwilliam/fastapi-go/cmd/" + vetBinary + "@latest  # pin a version (@vX.Y.Z) in CI"
}

// runVet calls fastapi-go-vet (the analyzer is a separate module, D-093, so that this command
// keeps to the standard library).
func runVet(_ context.Context, st streams, args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(st.stdout, vetHelp)
		return 0
	}
	path, err := findVet()
	if err != nil {
		fmt.Fprintf(st.stderr, "Error: %s not found: install it with\n\n\t%s\n", vetBinary, vetInstallHint())
		return 1
	}
	if len(args) == 0 {
		args = []string{"./..."}
	}
	cmd := exec.Command(path, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = st.stdout, st.stderr, os.Stdin
	err = cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.ExitCode()
	}
	fmt.Fprintf(st.stderr, "Error: %v\n", err)
	return 1
}

// findVet looks for fastapi-go-vet next to this executable, then on the PATH.
func findVet() (string, error) {
	name := vetBinary
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if self, err := os.Executable(); err == nil {
		next := filepath.Join(filepath.Dir(self), name)
		if st, err := os.Stat(next); err == nil && !st.IsDir() {
			return next, nil
		}
	}
	return exec.LookPath(vetBinary)
}
