// Command docsref generates the API index of the reference pages of the public
// documentation site (site/docs/en/reference/<package>.md) from the doc
// comments of the Go packages (development only, standard library only).
//
// For each package it writes, between the markers <!-- docsref:start --> and
// <!-- docsref:end -->, a table of the types (with their fields and methods
// under the type), functions, constants and variables: the identifier, the
// declaration on one line and the first sentence of the doc comment. The root
// package fastapi re-exports the implementation packages as type aliases; the
// members of an alias are listed from the target type. The text outside the
// markers is hand-written and never touched. A page that is still a stub loses
// its "stub: true" and gets the region.
//
// Usage, from the module root:
//
//	go run ./tools/docsref          # rewrite the pages (make docs-ref)
//	go run ./tools/docsref -check   # fail when a page is out of date; write nothing
//
// docs/design/public-docs.md section 5.2 (C14) checks that the identifiers are
// listed; this tool keeps the listing current.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Page is one reference page: the package it documents and its directory
// relative to the module root. The page is <RefDir>/<Name>.md.
type Page struct {
	Name string
	Dir  string
}

// Config is the input of Build.
type Config struct {
	Root   string // module root
	RefDir string // directory of the pages, relative to Root
	Pages  []Page
}

// Result is a page and what Build would write to it.
type Result struct {
	Rel  string // path relative to the module root, with slashes
	Path string // path on disk
	Old  string
	New  string
}

// Changed reports whether the page is out of date.
func (r Result) Changed() bool { return r.Old != r.New }

const defaultPages = "fastapi=.,schema=schema,openapi=openapi,security=security,middleware=middleware,staticfiles=staticfiles,templating=templating,fastapitest=fastapitest,settings=settings,uvicorn=uvicorn,graphql=graphql,grpcx=grpcx,telemetry=telemetry"

// Build computes the new text of every page.
func Build(cfg Config) ([]Result, error) {
	l, err := newLoader(cfg.Root)
	if err != nil {
		return nil, err
	}
	var out []Result
	for _, pg := range cfg.Pages {
		pd, err := l.document(pg.Name, pg.Dir)
		if err != nil {
			return nil, err
		}
		rel := path.Join(cfg.RefDir, pg.Name+".md")
		file := filepath.Join(cfg.Root, filepath.FromSlash(rel))
		old, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		updated, err := updatePage(string(old), pg.Name+" Package", renderBody(pd))
		if err != nil {
			return nil, pageError(rel, err)
		}
		out = append(out, Result{Rel: rel, Path: file, Old: string(old), New: updated})
	}
	return out, nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process exit. It returns 0 on success, 1 when a page
// is out of date in -check mode or generation fails, and 2 for usage errors.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("docsref", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "module root")
	ref := fs.String("ref", "site/docs/en/reference", "directory of the reference pages, relative to -root")
	pages := fs.String("pages", defaultPages, "pages to generate: name=dir pairs separated by commas (dir relative to -root)")
	check := fs.Bool("check", false, "fail when a page is out of date; write nothing")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	cfg := Config{Root: *root, RefDir: *ref}
	for _, pair := range strings.Split(*pages, ",") {
		name, dir, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || name == "" || dir == "" {
			fmt.Fprintf(stderr, "docsref: bad -pages entry %q (want name=dir)\n", pair)
			return 2
		}
		cfg.Pages = append(cfg.Pages, Page{Name: name, Dir: dir})
	}

	results, err := Build(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "docsref: %v\n", err)
		return 1
	}
	stale := 0
	for _, r := range results {
		if !r.Changed() {
			continue
		}
		stale++
		if *check {
			fmt.Fprintf(stderr, "docsref: %s is out of date (first difference at line %d); run \"make docs-ref\"\n", r.Rel, firstDifference(r.Old, r.New))
			continue
		}
		if err := os.WriteFile(r.Path, []byte(r.New), 0o644); err != nil {
			fmt.Fprintf(stderr, "docsref: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "docsref: wrote %s\n", r.Rel)
	}
	if *check && stale > 0 {
		return 1
	}
	return 0
}
