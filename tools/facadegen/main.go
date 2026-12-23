// Command facadegen generates the root package's facade and checks that the
// implementation packages and the root stay consistent (development only,
// standard library only).
//
// The root package (github.com/shibuiwilliam/fastapi-go) holds no code of its
// own. It re-exports the public API of the implementation packages (core and
// core/...) as type aliases, function wrappers, constants and variables, in
// the files listed in tools/facadegen/api.txt. The doc comments are copied from
// the implementation, which stays the single source of truth. See
// docs/design/layout.md §2.4.
//
// Usage, from the module root:
//
//	go run ./tools/facadegen          # write the root files and surface.txt
//	go run ./tools/facadegen -check   # verify them without writing
//
// Check mode runs four checks: the generated files match the root, the root has
// no other Go files than doc.go and the generated ones, every exported
// identifier of the implementation packages is either listed in api.txt or
// marked //fastapi:internal (not both), and surface.txt is current.
// When api.txt has no entries, or the implementation tree does not exist yet,
// both modes report that and succeed.
//
// The API list is one "[file.go]" header per generated file, followed by lines
// "<package directory> <Name> <Name> ...". A type entry also brings the
// exported constants of the const blocks that belong to the type. A line
// "//fastapi:internal" in the doc comment of an exported identifier of an
// implementation package marks it as used only between the framework's own
// packages (on a const or var block, it marks every name in the block).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process exit, for tests. It returns the exit code:
// 0 on success, 1 when a check fails or generation fails, 2 for usage errors.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("facadegen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg Config
	fs.StringVar(&cfg.Root, "root", ".", "module root (the directory with go.mod and the root package)")
	fs.StringVar(&cfg.API, "api", "tools/facadegen/api.txt", "public API list, relative to -root")
	fs.StringVar(&cfg.Surface, "surface", "tools/facadegen/surface.txt", "surface snapshot, relative to -root")
	fs.StringVar(&cfg.Impl, "impl", "core", "implementation tree, relative to -root")
	fs.StringVar(&cfg.Pkg, "pkg", "fastapi", "name of the root package")
	check := fs.Bool("check", false, "verify the generated files, the root files, the classification and the surface; write nothing")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "facadegen: unexpected arguments %v\n", fs.Args())
		return 2
	}

	if *check {
		cr, err := Check(cfg)
		if err != nil {
			fmt.Fprintf(stderr, "facadegen: %v\n", err)
			return 1
		}
		if cr.Skip != "" {
			fmt.Fprintf(stdout, "facadegen: check skipped: %s\n", cr.Skip)
			return 0
		}
		for _, v := range cr.Violations {
			fmt.Fprintf(stderr, "facadegen: %v\n", v)
		}
		if len(cr.Violations) > 0 {
			return 1
		}
		fmt.Fprintln(stdout, "facadegen: ok")
		return 0
	}

	res, err := Generate(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "facadegen: %v\n", err)
		return 1
	}
	if res.Skip != "" {
		fmt.Fprintf(stdout, "facadegen: nothing to generate: %s\n", res.Skip)
		return 0
	}
	if err := res.Write(cfg.Root); err != nil {
		fmt.Fprintf(stderr, "facadegen: %v\n", err)
		return 1
	}
	for _, n := range res.Names() {
		fmt.Fprintf(stdout, "facadegen: wrote %s\n", n)
	}
	fmt.Fprintf(stdout, "facadegen: wrote %s\n", cfg.Surface)
	return 0
}
