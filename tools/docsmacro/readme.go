package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// readmeFile is the file that docsmacro readme keeps up to date.
const readmeFile = "README.md"

func cmdReadme(args []string, stdout, stderr io.Writer) error {
	fs, root := newFlags("readme", stderr)
	check := fs.Bool("check", false, "do not write; fail when a block differs from its directive")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return usageErr("unexpected argument %q", fs.Arg(0))
	}
	return Readme(*root, *check, stdout)
}

// Readme expands the docsmacro:begin/docsmacro:end blocks of README.md. A
// README without blocks (or none at all) is left alone and is not an error. With
// check, nothing is written and a block that differs is an error. A problem of
// a marker or a directive is an error and nothing is written.
func Readme(root string, check bool, stdout io.Writer) error {
	p := filepath.Join(root, readmeFile)
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stdout, "%s does not exist; nothing to do\n", readmeFile)
			return nil
		}
		return err
	}
	strs, err := docsfmt.LoadStrings(filepath.Join(root, "site", "i18n", "en", "strings.tsv"))
	if err != nil {
		return err
	}
	env := &docsfmt.Env{Repo: docsfmt.NewRepo(root), Lang: "en", Page: readmeFile, Strings: strs}
	res := docsfmt.ExpandReadme(env, string(data))
	if len(res.Problems) > 0 {
		var msgs []string
		for _, pr := range res.Problems {
			msgs = append(msgs, fmt.Sprintf("%s:%d: %s", readmeFile, pr.Line, pr.Msg))
		}
		return errors.New(strings.Join(msgs, "\n"))
	}
	var stale []string
	for _, b := range res.Blocks {
		if b.Changed {
			stale = append(stale, fmt.Sprintf("%s:%d: the block differs from %s; run \"go run ./tools/docsmacro readme\"", readmeFile, b.Line, b.Directive))
		}
	}
	if check {
		if len(stale) > 0 {
			return errors.New(strings.Join(stale, "\n"))
		}
		return nil
	}
	if res.Out == string(data) {
		return nil
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(res.Out), info.Mode().Perm()); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: updated %d block(s)\n", readmeFile, len(stale))
	return nil
}
