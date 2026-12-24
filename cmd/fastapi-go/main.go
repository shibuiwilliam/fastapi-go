// Command fastapi-go is the development CLI of FastAPI Go (FastAPI: the fastapi command of
// fastapi-cli): dev, run, openapi, proto, sdl, vet and new.
//
//	fastapi-go new myapp          make a project
//	fastapi-go dev                build, run with debug on and reload on a change (127.0.0.1)
//	fastapi-go run                build and run for production (0.0.0.0)
//	fastapi-go openapi -o openapi.json
//	fastapi-go sdl     -o schema.graphql
//	fastapi-go proto   -o proto/
//	fastapi-go vet                check tags and parameters (fastapi-go-vet)
//
// The commands act on the main package of a Go module (the argument is a package pattern for
// go build, "." by default). openapi, proto and sdl start the program with a hidden flag,
// which uvicorn.Main answers by writing the export to stdout and exiting; see
// docs/design/cli.md. The tables of fastapi-cli's options and of what they map to are there too.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
)

// streams are the standard streams of a command.
type streams struct {
	stdout, stderr io.Writer
}

type command struct {
	name    string
	summary string
	help    string // the text of "help <name>"
	run     func(ctx context.Context, st streams, args []string) int
}

var commands []command

func init() {
	commands = []command{
		{"dev", "Build the program and run it for development: debug on, reload on a change, 127.0.0.1.", devHelp, runDev},
		{"run", "Build the program and run it for production: no reload, 0.0.0.0.", runHelp, runRun},
		{"openapi", "Write the OpenAPI document of the app.", openapiHelp, runOpenAPI},
		{"proto", "Write the .proto files of the app's gRPC services.", protoHelp, runProto},
		{"sdl", "Write the GraphQL schema of the app in SDL.", sdlHelp, runSDL},
		{"vet", "Check struct tags, path parameters and pb tags (runs fastapi-go-vet).", vetHelp, runVet},
		{"new", "Make a new project.", newHelp, runNew},
		{"version", "Print the version.", "Usage: fastapi-go version\n", runVersion},
	}
}

func main() {
	os.Exit(run(context.Background(), streams{os.Stdout, os.Stderr}, os.Args[1:]))
}

func find(name string) *command {
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func run(ctx context.Context, st streams, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(st.stderr, usageText())
		return 2
	}
	switch args[0] {
	case "-h", "--help":
		fmt.Fprint(st.stdout, usageText())
		return 0
	case "--version":
		return runVersion(ctx, st, nil)
	case "help":
		if len(args) == 1 {
			fmt.Fprint(st.stdout, usageText())
			return 0
		}
		c := find(args[1])
		if c == nil {
			return unknownCommand(st, args[1])
		}
		fmt.Fprint(st.stdout, c.help)
		return 0
	}
	c := find(args[0])
	if c == nil {
		return unknownCommand(st, args[0])
	}
	return c.run(ctx, st, args[1:])
}

func unknownCommand(st streams, name string) int {
	fmt.Fprintf(st.stderr, "Usage: fastapi-go COMMAND [ARGS]...\nTry 'fastapi-go --help' for help.\n\nError: No such command %q.\n", name)
	return 2
}

func usageText() string {
	var b strings.Builder
	b.WriteString("Usage: fastapi-go COMMAND [ARGS]...\n\nFastAPI Go development CLI.\n\nCommands:\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "  %-8s %s\n", c.name, c.summary)
	}
	b.WriteString("\nThe commands act on the main package of the Go module in the current directory;\nthe optional PKG argument is a package for go build (default \".\").\nRun 'fastapi-go help COMMAND' for the options of a command.\n")
	return b.String()
}

// fail prints the error of a command and returns its exit code: 2 for a usage error (click's
// code), 1 for any other.
func fail(st streams, cmd string, err error) int {
	if ue, ok := err.(*usageError); ok {
		fmt.Fprintf(st.stderr, "Usage: fastapi-go %s [OPTIONS]\nTry 'fastapi-go help %s' for help.\n\nError: %s\n", cmd, cmd, ue.msg)
		return 2
	}
	fmt.Fprintf(st.stderr, "Error: %v\n", err)
	return 1
}

// version is the module version of the CLI ("(devel)" when it was built in the repository).
func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

func runVersion(_ context.Context, st streams, _ []string) int {
	fmt.Fprintf(st.stdout, "fastapi-go %s\n", version())
	return 0
}
