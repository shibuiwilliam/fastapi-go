// Command docscheck checks the sources of the documentation site: the include
// directives and the golden output they show, links, the nav, the page design
// of docs/design/public-docs.md appendix A, the compatibility matrix of
// docs/compat.md, headings, code blocks, the glossary, style, images, front
// matter, the reference pages, translations, the site configuration, the code
// blocks of README.md, internal IDs in public texts and the make targets that
// the pages name (development only, standard library only;
// docs/design/public-docs.md section 5 and docs/design/contributing-docs.md
// section 10, checks C01 to C20).
//
// Usage, from the repository root (make docs-check):
//
//	go run ./tools/docscheck [-root .] [-release] [-strict] [-lang en,ja] [-json] [-v] [page ...]
//
// Each finding is one line, "path:line: severity: [Cxx] message", followed by a
// summary. The exit code is 0 without errors, 1 with errors and 2 for a usage
// error or an unreadable repository. Page arguments (paths below site/docs/en/)
// limit the output to those pages; every check still runs on the whole
// repository. -release turns stubs and matrix rows that are "not verified" into
// errors (before the public release). -strict turns warnings into errors.
// Info findings are printed only with -v.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process exit, for tests.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("docscheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root")
	release := fs.Bool("release", false, "pre-release mode: stubs and matrix rows that are not verified are errors")
	strict := fs.Bool("strict", false, "warnings fail the run too")
	langs := fs.String("lang", "", "comma-separated languages to check besides en (default: every translation tree and every enabled language)")
	asJSON := fs.Bool("json", false, "print the findings as a JSON array")
	verbose := fs.Bool("v", false, "also print info findings")
	only := fs.String("only", "", "comma-separated check ids to run, for example C01,C03 (default: all)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	opts := Options{Root: *root, Release: *release}
	if *langs != "" {
		opts.Langs = strings.Split(*langs, ",")
	}
	if *only != "" {
		opts.Only = strings.Split(*only, ",")
	}
	findings, err := Run(opts)
	if err != nil {
		fmt.Fprintf(stderr, "docscheck: %v\n", err)
		return 2
	}
	findings = selectPages(findings, fs.Args())

	var errs, warns, infos int
	var shown []Finding
	for _, f := range findings {
		switch f.Severity {
		case SevError:
			errs++
		case SevWarning:
			warns++
		default:
			infos++
		}
		if f.Severity == SevInfo && !*verbose {
			continue
		}
		shown = append(shown, f)
	}
	if *asJSON {
		if shown == nil {
			shown = []Finding{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(shown); err != nil {
			fmt.Fprintf(stderr, "docscheck: %v\n", err)
			return 2
		}
	} else {
		for _, f := range shown {
			fmt.Fprintln(stdout, f)
		}
		fmt.Fprintf(stdout, "docscheck: %d errors, %d warnings, %d info\n", errs, warns, infos)
	}
	if errs > 0 || (*strict && warns > 0) {
		return 1
	}
	return 0
}

// selectPages keeps the findings about the given pages (paths below
// site/docs/en/, or complete repository paths). Findings of the other files
// that mention a page, such as appendix A rows, are not kept.
func selectPages(fs []Finding, pages []string) []Finding {
	if len(pages) == 0 {
		return fs
	}
	var out []Finding
	for _, f := range fs {
		for _, p := range pages {
			p = strings.TrimPrefix(p, "./")
			if f.Path == p || strings.HasSuffix(f.Path, "/"+p) && strings.HasPrefix(f.Path, "site/docs/") {
				out = append(out, f)
				break
			}
		}
	}
	return out
}
