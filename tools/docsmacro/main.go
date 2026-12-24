// Command docsmacro prepares the documentation site for mkdocs (development
// only, standard library only; docs/design/public-docs.md sections 2, 4 and
// 4.6).
//
// The site's sources are Markdown pages that contain include directives
// ({* examples/body/main.go region[item] hl[2] *}) and one directory per
// language. mkdocs does not know either, so docsmacro builds, for each language,
// a directory with plain Markdown and a mkdocs.yml that inherits the base
// configuration of site/mkdocs.yml.
//
// Usage, from the repository root:
//
//	docsmacro stage [-lang all|en|ja] [-out site/build/stage] [-watch] [-interval 500ms]
//	docsmacro langs
//	docsmacro show <path> [region[a,b]]
//	docsmacro stamp <site/docs/ja/...md>
//	docsmacro readme [-check]
//
// stage writes site/build/stage/<lang>/ (docs/ and mkdocs.yml). With -watch it
// stages again whenever a source changes. langs prints the enabled languages,
// one per line, English first. show prints the lines that a directive would
// show, numbered the way hl[...] counts them. stamp writes the current
// source_hash of the English page into the front matter of a translation.
// readme replaces what is between "<!-- docsmacro:begin {* examples/... *} -->"
// and "<!-- docsmacro:end -->" in README.md with the code of the directive (a
// README without such markers is left alone); -check writes nothing and fails
// when a block differs (docs/design/contributing-docs.md section 9.2).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

func main() {
	os.Exit(realMain())
}

func realMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

// run is main without the process exit, for tests. It returns the exit code: 0
// on success, 1 when the work fails and 2 for a usage error.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "stage":
		err = cmdStage(ctx, rest, stdout, stderr)
	case "langs":
		err = cmdLangs(rest, stdout, stderr)
	case "show":
		err = cmdShow(rest, stdout, stderr)
	case "stamp":
		err = cmdStamp(rest, stdout, stderr)
	case "readme":
		err = cmdReadme(rest, stdout, stderr)
	case "-h", "-help", "--help", "help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "docsmacro: unknown command %q\n", cmd)
		usage(stderr)
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, new(*usageError)):
		fmt.Fprintf(stderr, "docsmacro %s: %v\n", cmd, err)
		return 2
	default:
		fmt.Fprintf(stderr, "docsmacro %s: %v\n", cmd, err)
		return 1
	}
}

type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usageErr(format string, args ...any) error { return &usageError{fmt.Sprintf(format, args...)} }

func usage(w io.Writer) {
	fmt.Fprint(w, `usage: docsmacro <command> [flags]

commands:
  stage [-root .] [-lang all|en|ja] [-out site/build/stage] [-watch] [-interval 500ms]
  langs [-root .]
  show  [-root .] <path> [region[a,b]]
  stamp [-root .] <site/docs/<lang>/page.md>
  readme [-root .] [-check]
`)
}

func newFlags(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet("docsmacro "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root")
	return fs, root
}

func cmdStage(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs, root := newFlags("stage", stderr)
	lang := fs.String("lang", "all", "language to stage: all, en or a language code of site/i18n/languages.tsv")
	out := fs.String("out", "site/build/stage", "output directory (relative to -root)")
	watch := fs.Bool("watch", false, "stage again when a source changes")
	interval := fs.Duration("interval", 500*time.Millisecond, "polling interval of -watch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return usageErr("unexpected argument %q", fs.Arg(0))
	}
	outDir := *out
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(*root, outDir)
	}
	opts := StageOptions{Root: *root, Out: outDir, Lang: *lang}
	if !*watch {
		return Stage(opts, stdout)
	}
	return Watch(ctx, opts, *interval, stdout, stderr)
}

func cmdLangs(args []string, stdout, stderr io.Writer) error {
	fs, root := newFlags("langs", stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	codes, err := EnabledLanguages(*root)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, strings.Join(codes, "\n"))
	return nil
}

func cmdShow(args []string, stdout, stderr io.Writer) error {
	fs, root := newFlags("show", stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return usageErr("want <path> [region[a,b]]")
	}
	var regions []string
	if fs.NArg() == 2 {
		arg := fs.Arg(1)
		inner, ok := strings.CutPrefix(arg, "region[")
		if !ok || !strings.HasSuffix(inner, "]") {
			return usageErr("the second argument is region[a,b], got %q", arg)
		}
		regions = docsfmt.List(strings.TrimSuffix(inner, "]"))
	}
	return Show(*root, fs.Arg(0), regions, stdout)
}

func cmdStamp(args []string, stdout, stderr io.Writer) error {
	fs, root := newFlags("stamp", stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return usageErr("want exactly one translated page")
	}
	return Stamp(*root, fs.Arg(0), stdout)
}
