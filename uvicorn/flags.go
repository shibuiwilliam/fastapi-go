package uvicorn

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// Main parses uvicorn's command-line flags and UVICORN_* environment variables,
// runs h and exits the process with uvicorn's exit code (uvicorn: the CLI).
// Typical use: func main() { uvicorn.Main(newApp()) }.
//
// Every option of uvicorn's command line is accepted (--help lists them); see
// Config for what each one maps to and docs/compat.md for the Python-only
// options that are accepted and ignored (--loop, --http, --interface, ...). All
// the options that matter to a Go server are implemented: --workers, --reload,
// the limits, the timeouts, TLS, HTTP/2 and the WebSocket options.
//
// The hidden flag --fastapi-go-export=KIND (not in --help) makes Main write an export of h
// to stdout instead of serving, and exit: the command "fastapi-go openapi|proto|sdl" runs the
// program like that. h must be an Exporter (*fastapi.App is). It takes no other flag
// into account and starts nothing (no lifespan).
//
// Exit codes: 0 after a graceful shutdown (also --help and --version), 2 for a
// usage error (click's code), 3 for a startup failure, 1 for any other error.
//
// After a SIGTERM (as the last signal received) Main re-raises it once the
// shutdown is done, with the default action, so that the parent sees that the
// process was ended by SIGTERM (uvicorn: capture_signals). SIGINT is not
// re-raised: uvicorn turns it into a KeyboardInterrupt that run() swallows, and
// the exit status is 0. Where signals cannot be raised (Windows) the exit code
// is 143.
//
// As the process with PID 1 (a container's only process, without docker run --init
// or tini) the signal is not raised and the exit status is 0, because the kernel does
// not deliver a signal that has the default action to PID 1. uvicorn does the same
// (its raise_signal returns), so "docker stop" shows 0 after a graceful shutdown
// (with an init process in front it shows 143). The Go runtime would otherwise end
// such a process with status 2.
func Main(h http.Handler) {
	code, sig := runMainSignal(h, os.Args[1:], os.Stdout, os.Stderr)
	code, sig = mainExit(code, sig, isPID1())
	if sig != nil {
		raiseSignal(sig)
	}
	os.Exit(code)
}

// isPID1 says whether this process is the init process of its PID namespace (the only
// process of a container). It is a variable so that tests can pose as PID 1.
var isPID1 = func() bool { return os.Getpid() == 1 }

// mainExit decides how Main ends from what runMainSignal returned: the exit code and
// the signal to raise (nil: none). PID 1 never raises: the kernel drops a signal that
// has the default action there, so the process would continue as if nothing happened
// (and the Go runtime, which handles the signal itself, would exit with 2).
func mainExit(code int, sig os.Signal, pid1 bool) (int, os.Signal) {
	if sig != nil && pid1 {
		return 0, nil
	}
	return code, sig
}

// progName is the name of the program in usage messages.
func progName() string {
	if len(os.Args) == 0 {
		return "uvicorn"
	}
	return filepath.Base(os.Args[0])
}

// runMain is Main without os.Exit and without the re-raise.
func runMain(h http.Handler, args []string, stdout, stderr io.Writer) int {
	code, _ := runMainSignal(h, args, stdout, stderr)
	return code
}

// runMainSignal is runMain that also returns the signal to re-raise (nil: none).
func runMainSignal(h http.Handler, args []string, stdout, stderr io.Writer) (int, os.Signal) {
	if spec, ok := takeExportFlag(args); ok {
		return runExport(h, spec, stdout, stderr), nil
	}
	cfg, err := parseFlags(args, os.Getenv)
	if err == nil {
		err = cfg.Validate()
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, helpText(progName()))
		return 0, nil
	case errors.Is(err, errVersion):
		fmt.Fprintf(stdout, "Running uvicorn %s with Go %s on %s\n", Version, strings.TrimPrefix(runtime.Version(), "go"), osName())
		return 0, nil
	case err != nil:
		// click prints the usage block with an error that has a context. The
		// parser raises "requires an argument" and "does not take a value"
		// without one, so for those there is only the error line.
		var ce *ConfigError
		if !errors.As(err, &ce) || !ce.noUsage {
			prog := progName()
			fmt.Fprintf(stderr, "Usage: %s [OPTIONS]\nTry '%s --help' for help.\n\n", prog, prog)
		}
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 2, nil
	}
	sig, err := run(h, cfg)
	var ee *ExitError
	switch {
	case errors.As(err, &ee):
		return ee.Code, nil // already logged
	case err != nil:
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1, nil
	case sig == syscall.SIGTERM:
		return 128 + int(syscall.SIGTERM), sig // the exit code is for when raising is not possible
	}
	return 0, nil
}

// Version is the uvicorn release whose behaviour this package follows.
const Version = "0.54"

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "Darwin"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	}
	return runtime.GOOS
}

// errVersion is what parseFlags returns for --version.
var errVersion = errors.New("version requested")

// ParseFlags parses uvicorn's command-line flags and UVICORN_* environment
// variables into a Config, for programs that build their own command line.
// args excludes the program name.
//
// The command line follows click, as uvicorn does: "--name value" and
// "--name=value", "--flag/--no-flag" pairs, repeatable options
// (--header, --reload-dir, ...), a flag beats its UVICORN_<NAME> variable and
// the variable beats the default. The name of the variable is the click
// parameter of the option, not the flag: UVICORN_RELOAD_DIRS, UVICORN_HEADERS.
// An empty variable counts as unset, and variables that take several values are
// split on white space. Unknown flags and positional arguments are errors.
//
// --help yields an error wrapping flag.ErrHelp. Errors are *ConfigError
// values worded like click's ("Invalid value for '--port': 'x' is not a valid
// integer."). Options that Go does not need (--loop, --http, --interface,
// --app-dir, --factory, --reset-contextvars) are validated and ignored.
//
// Like uvicorn's API, ParseFlags leaves WEB_CONCURRENCY and
// FORWARDED_ALLOW_IPS to the Config (they are read when the server starts,
// after the env file), and it does not run Config.Validate.
func ParseFlags(args []string) (Config, error) {
	return parseFlags(args, os.Getenv)
}

// longOptionNames is every long name of the option table, which click's parser
// searches for the "Did you mean" hint (including the "--no-" names and --help).
func longOptionNames() []string {
	names := make([]string, 0, len(optionTable)+8)
	for _, o := range optionTable {
		names = append(names, o.flag)
		if o.neg != "" {
			names = append(names, o.neg)
		}
	}
	return names
}

func statPath(p string) (os.FileInfo, error) { return os.Stat(p) }

type parsedOption struct {
	o   *option
	raw string
	on  bool // for flags and toggles: true unless the "--no-" name was used
}

func parseFlags(args []string, getenv func(string) string) (Config, error) {
	byName := map[string]*option{}
	for _, o := range optionTable {
		byName[o.flag] = o
		if o.neg != "" {
			byName[o.neg] = o
		}
	}

	// Pass 1: split the command line (click's parser).
	var (
		given []parsedOption
		extra []string
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			extra = append(extra, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			extra = append(extra, a)
			continue
		}
		name, inline, hasInline := strings.Cut(a, "=")
		o := byName[name]
		if !strings.HasPrefix(a, "--") || o == nil {
			if !strings.HasPrefix(a, "--") && len(a) > 2 {
				name = a[:2] // click reports the first short option
			}
			msg := fmt.Sprintf("No such option '%s'.", name)
			if strings.HasPrefix(a, "--") { // click suggests only for long names
				if m := closeMatches(name, longOptionNames()); len(m) > 0 {
					msg += " " + didYouMean(m)
				}
			}
			return Config{}, &ConfigError{Msg: msg}
		}
		if !o.takesValue() {
			if hasInline {
				return Config{}, &ConfigError{Msg: fmt.Sprintf("Option '%s' does not take a value.", name), noUsage: true}
			}
			given = append(given, parsedOption{o: o, on: name != o.neg})
			continue
		}
		if !hasInline {
			if i+1 >= len(args) {
				return Config{}, &ConfigError{Msg: fmt.Sprintf("Option '%s' requires an argument.", name), noUsage: true}
			}
			i++
			inline = args[i]
		}
		given = append(given, parsedOption{o: o, raw: inline})
	}

	// --help and --version are eager: they are answered before any value is
	// converted, and the first of them wins.
	for _, g := range given {
		switch g.o.kind {
		case kHelp:
			return Config{}, fmt.Errorf("%w", flag.ErrHelp)
		case kVersion:
			return Config{}, errVersion
		}
	}

	// Pass 2: convert and store. The command line first, then the environment
	// for the options that were not given.
	var cfg Config
	seen := map[*option]bool{}
	apply := func(g parsedOption) error {
		o := g.o
		var v optValue
		if o.kind == kFlag || o.kind == kToggle {
			v = optValue{b: g.on}
		} else {
			var err error
			if v, err = o.convert(g.raw); err != nil {
				return err
			}
		}
		if o.apply == nil {
			return nil
		}
		return o.apply(&cfg, v)
	}
	for _, g := range given {
		seen[g.o] = true
		if err := apply(g); err != nil {
			return Config{}, err
		}
	}
	for _, o := range optionTable {
		if seen[o] || o.kind == kHelp || o.kind == kVersion {
			continue
		}
		raw := getenv(o.envName())
		if raw == "" {
			continue
		}
		if o.multi {
			for _, part := range strings.Fields(raw) {
				if err := apply(parsedOption{o: o, raw: part}); err != nil {
					return Config{}, err
				}
			}
			continue
		}
		g := parsedOption{o: o, raw: raw}
		if o.kind == kFlag || o.kind == kToggle {
			v, err := o.convert(raw)
			if err != nil {
				return Config{}, err
			}
			g = parsedOption{o: o, on: v.b}
		}
		if err := apply(g); err != nil {
			return Config{}, err
		}
	}
	if len(extra) > 0 {
		s := "s"
		if len(extra) == 1 {
			s = ""
		}
		return Config{}, &ConfigError{Msg: fmt.Sprintf("Got unexpected extra argument%s (%s)", s, strings.Join(extra, " "))}
	}
	return cfg, nil
}
