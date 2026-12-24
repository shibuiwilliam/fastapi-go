package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// openapi, proto and sdl (docs/design/cli.md section 4): build the package, start the program
// with the hidden flag --fastapi-go-export=SPEC, which uvicorn.Main answers by writing the
// export to stdout and exiting (App.Export), and put the output where the user asked.

const exportFlag = "--fastapi-go-export"

const openapiHelp = `Usage: fastapi-go openapi [OPTIONS] [PKG]

Write the OpenAPI document of the app, exactly as GET /openapi.json serves it (also when
OpenAPIURL("") turned the endpoint off). The app is built, but its lifespan does not run.

PKG is the main package to build, as for go build (default "."). Its main function must
call uvicorn.Main with the *fastapi.App, and must not write to stdout before that.

Options:
  -o, --output PATH      Write to this file instead of stdout.
  --indent INTEGER       Indent the JSON by this many spaces (the key order is kept).
  --timeout DURATION     Give up on the program after this long. [default: 1m]
  --help                 Show this message and exit.
`

const protoHelp = `Usage: fastapi-go proto [OPTIONS] [PKG]

Write the .proto files of the app's gRPC services (the code-first ones that grpcx generates
and the ones that protoc generated, without the well-known types).

PKG is the main package to build, as for go build (default "."). Its main function must
call uvicorn.Main with the *fastapi.App, and must not write to stdout before that.

Options:
  -o, --output DIR       Write the files under this directory (items/v1/items.proto ...).
                         Without it, the files are written to stdout, one after the other,
                         each after a "// file: PATH" line when there are several.
  --timeout DURATION     Give up on the program after this long. [default: 1m]
  --help                 Show this message and exit.
`

const sdlHelp = `Usage: fastapi-go sdl [OPTIONS] [PKG]

Write the GraphQL schema of the app in SDL, whatever Introspection says and whether or not
SDLEndpoint registered the route.

PKG is the main package to build, as for go build (default "."). Its main function must
call uvicorn.Main with the *fastapi.App, and must not write to stdout before that.

Options:
  -o, --output PATH      Write to this file instead of stdout.
  --schema PATH          The mount path of the schema, when the app mounts several
                         (for example /graphql, with the include prefixes).
  --timeout DURATION     Give up on the program after this long. [default: 1m]
  --help                 Show this message and exit.
`

var exportDefs = []optDef{
	{name: "output", short: "o", kind: optString},
	{name: "indent", kind: optInt},
	{name: "schema", kind: optString},
	{name: "timeout", kind: optString},
}

// exportRequest is what a command asks of the program.
type exportRequest struct {
	pkg     string
	spec    string
	timeout time.Duration
	output  string
	indent  int
}

func readExport(cmd string, args []string) (*exportRequest, error) {
	p, err := parse(exportDefs, args)
	if err != nil {
		return nil, err
	}
	for _, o := range map[string][]string{"openapi": {"schema"}, "proto": {"indent", "schema"}, "sdl": {"indent"}}[cmd] {
		if p.has(o) {
			return nil, usagef("No such option: --%s", o)
		}
	}
	if len(p.pos) > 1 {
		return nil, usagef("Got unexpected extra arguments: give one package (got %s).", strings.Join(p.pos, " "))
	}
	r := &exportRequest{pkg: ".", spec: cmd, timeout: time.Minute, output: p.str("output", "")}
	if len(p.pos) == 1 {
		r.pkg = p.pos[0]
	}
	if v, ok := p.strs["indent"]; ok {
		r.indent, _ = strconv.Atoi(v)
	}
	if v, ok := p.strs["timeout"]; ok {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, usagef("Invalid value for '--timeout': %q is not a valid positive duration (for example 30s).", v)
		}
		r.timeout = d
	}
	if v, ok := p.strs["schema"]; ok {
		r.spec += ":" + v
	}
	return r, nil
}

func runOpenAPI(ctx context.Context, st streams, args []string) int {
	return export(ctx, st, "openapi", openapiHelp, args, func(out []byte, r *exportRequest, st streams) error {
		if r.indent > 0 {
			var b bytes.Buffer
			if err := json.Indent(&b, bytes.TrimSpace(out), "", strings.Repeat(" ", r.indent)); err != nil {
				return fmt.Errorf("the program wrote something that is not JSON: %w", err)
			}
			out = b.Bytes()
		}
		return writeText(st, r.output, out)
	})
}

func runSDL(ctx context.Context, st streams, args []string) int {
	return export(ctx, st, "sdl", sdlHelp, args, func(out []byte, r *exportRequest, st streams) error {
		return writeText(st, r.output, out)
	})
}

func runProto(ctx context.Context, st streams, args []string) int {
	return export(ctx, st, "proto", protoHelp, args, func(out []byte, r *exportRequest, st streams) error {
		var files []protoFile
		if err := json.Unmarshal(out, &files); err != nil {
			return fmt.Errorf("the program wrote something that is not a list of .proto files: %w", err)
		}
		if len(files) == 0 {
			return errors.New("the app has no gRPC services to export")
		}
		if r.output == "" {
			var b bytes.Buffer
			for i, f := range files {
				if len(files) > 1 {
					if i > 0 {
						b.WriteString("\n")
					}
					fmt.Fprintf(&b, "// file: %s\n", f.Path)
				}
				b.WriteString(f.Source)
			}
			_, err := st.stdout.Write(b.Bytes())
			return err
		}
		return writeProtoFiles(st, r.output, files)
	})
}

// protoFile is one file of the "proto" export.
type protoFile struct{ Path, Source string }

// writeProtoFiles writes the files under the directory dir (made if it does not exist) and
// lists them on stderr. A file is written only inside dir: a path that is absolute or has
// ".." is refused, and so is one that goes through a symbolic link that leads out of dir
// (os.Root resolves every step; the output directory itself may be a link, as the user
// named it). An existing symbolic link that is the file itself is not followed out either.
func writeProtoFiles(st streams, dir string, files []protoFile) error {
	for _, f := range files {
		if !filepath.IsLocal(filepath.FromSlash(f.Path)) {
			return fmt.Errorf("the file name %q is not inside the output directory", f.Path)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range files {
		local := filepath.FromSlash(f.Path)
		if d := filepath.Dir(local); d != "." {
			if err := root.MkdirAll(d, 0o755); err != nil {
				return fmt.Errorf("the file name %q is not inside the output directory: %w", f.Path, err)
			}
		}
		if err := root.WriteFile(local, []byte(f.Source), 0o644); err != nil {
			return fmt.Errorf("the file name %q is not inside the output directory: %w", f.Path, err)
		}
		fmt.Fprintf(st.stderr, "wrote %s\n", filepath.ToSlash(filepath.Join(dir, local)))
	}
	return nil
}

// export is the body of the three commands: parse, build, run the program with the hidden
// flag, and hand its output to emit.
func export(ctx context.Context, st streams, cmd, help string, args []string, emit func(out []byte, r *exportRequest, st streams) error) int {
	r, err := readExport(cmd, args)
	if errors.Is(err, errHelp) {
		fmt.Fprint(st.stdout, help)
		return 0
	}
	if err != nil {
		return fail(st, cmd, err)
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	out, err := exportFrom(ctx, st, r)
	if err != nil {
		if ctx.Err() != nil { // Ctrl+C or SIGTERM: not a failure of the program or of the build
			fmt.Fprintf(st.stderr, "Interrupted: the %s export was stopped.\n", cmd)
			return 128 + int(syscall.SIGINT)
		}
		return fail(st, cmd, err)
	}
	if err := emit(out, r, st); err != nil {
		return fail(st, cmd, err)
	}
	return 0
}

// exportFrom builds the package and returns what the program writes to stdout for the
// request. Its stderr goes to the user's.
func exportFrom(ctx context.Context, st streams, r *exportRequest) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "fastapi-go-export-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	exe, err := buildProgram(ctx, r.pkg, tmp)
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	cmd := exec.CommandContext(rctx, exe, exportFlag+"="+r.spec)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, st.stderr
	cmd.Env = append(without(os.Environ(), exportMarkerEnv), exportMarkerEnv+"=1")
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	switch {
	case rctx.Err() == context.DeadlineExceeded:
		return nil, fmt.Errorf("timed out after %s: the program did not answer %s (does main call uvicorn.Main with the *fastapi.App?)", r.timeout, exportFlag)
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		return nil, fmt.Errorf("the program failed: %w", err)
	}
	return out.Bytes(), nil
}

// without returns env without the variable name.
func without(env []string, name string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
}

// writeText writes out, with a final newline, to the file (and its directories) or stdout.
func writeText(st streams, path string, out []byte) error {
	out = append(bytes.TrimRight(out, "\n"), '\n')
	if path == "" {
		_, err := st.stdout.Write(out)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}
