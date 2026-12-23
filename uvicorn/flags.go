package uvicorn

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Main parses uvicorn's command-line flags and UVICORN_* environment variables,
// runs h and exits the process with uvicorn's exit code (uvicorn: the CLI).
// Typical use: func main() { uvicorn.Main(newApp()) }.
//
// Exit codes: 0 after a graceful shutdown (also --help), 2 for a usage error
// (click's code), 3 for a startup failure, 143 after SIGTERM (uvicorn re-raises
// the signal), 1 for any other error.
//
// Only --host, --port, --log-level, --workers (> 1 is not implemented yet),
// --lifespan, --timeout-graceful-shutdown, --timeout-keep-alive and --help are
// supported so far; the remaining uvicorn flags arrive with P8.
func Main(h http.Handler) {
	os.Exit(runMain(h, os.Args[1:], os.Stdout, os.Stderr))
}

// runMain is Main without os.Exit.
func runMain(h http.Handler, args []string, stdout, stderr io.Writer) int {
	cfg, err := ParseFlags(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usageText())
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\nTry '--help' for help.\n", err)
		return 2
	}
	sig, err := run(h, cfg)
	var ee *ExitError
	switch {
	case errors.As(err, &ee):
		return ee.Code // already logged
	case err != nil:
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	case sig == syscall.SIGTERM:
		return 128 + int(syscall.SIGTERM)
	}
	return 0
}

// ParseFlags parses uvicorn's command-line flags and UVICORN_* environment
// variables into a Config, for programs that build their own command line.
// args excludes the program name. Flags take precedence over the environment.
// --help yields an error wrapping flag.ErrHelp.
//
// A port of 0 (ephemeral) is rejected because Config.Port 0 means the default
// 8000; set Config.Listener for an ephemeral port.
func ParseFlags(args []string) (Config, error) {
	return parseFlags(args, os.Getenv)
}

func parseFlags(args []string, getenv func(string) string) (Config, error) {
	fs, v := newFlagSet(getenv)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	var cfg Config
	cfg.Host = *v.host
	if *v.port != "" {
		p, err := strconv.Atoi(*v.port)
		if err != nil || p < 1 || p > 65535 {
			return Config{}, fmt.Errorf("invalid value %q for --port (UVICORN_PORT): want 1-65535", *v.port)
		}
		cfg.Port = p
	}
	if *v.logLevel != "" {
		if _, ok := logLevels[*v.logLevel]; !ok {
			return Config{}, fmt.Errorf("invalid value %q for --log-level (UVICORN_LOG_LEVEL): want critical, error, warning, info, debug or trace", *v.logLevel)
		}
		cfg.LogLevel = *v.logLevel
	}
	if *v.lifespan != "" {
		switch *v.lifespan {
		case "auto", "on", "off":
			cfg.Lifespan = *v.lifespan
		default:
			return Config{}, fmt.Errorf("invalid value %q for --lifespan (UVICORN_LIFESPAN): want auto, on or off", *v.lifespan)
		}
	}
	if *v.workers != "" {
		n, err := strconv.Atoi(*v.workers)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("invalid value %q for --workers (UVICORN_WORKERS): want an integer >= 1", *v.workers)
		}
		cfg.Workers = n
	}
	for _, d := range []struct {
		val, flag string
		dst       *time.Duration
	}{
		{*v.gracefulShutdown, "--timeout-graceful-shutdown (UVICORN_TIMEOUT_GRACEFUL_SHUTDOWN)", &cfg.TimeoutGracefulShutdown},
		{*v.keepAlive, "--timeout-keep-alive (UVICORN_TIMEOUT_KEEP_ALIVE)", &cfg.TimeoutKeepAlive},
	} {
		if d.val == "" {
			continue
		}
		n, err := strconv.Atoi(d.val)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("invalid value %q for %s: want a number of seconds", d.val, d.flag)
		}
		*d.dst = time.Duration(n) * time.Second
	}
	return cfg, nil
}

type flagValues struct {
	host, port, logLevel, lifespan, workers, gracefulShutdown, keepAlive *string
}

// newFlagSet declares the flags. Each default comes from its UVICORN_*
// variable (click: auto_envvar_prefix="UVICORN"); workers also falls back to
// WEB_CONCURRENCY. Values are validated by parseFlags.
func newFlagSet(getenv func(string) string) (*flag.FlagSet, flagValues) {
	fs := flag.NewFlagSet("uvicorn", flag.ContinueOnError)
	env := func(name string) string { return getenv("UVICORN_" + name) }
	workers := env("WORKERS")
	if workers == "" {
		workers = getenv("WEB_CONCURRENCY")
	}
	return fs, flagValues{
		host:             fs.String("host", env("HOST"), "Bind socket to this host."),
		port:             fs.String("port", env("PORT"), "Bind socket to this port."),
		logLevel:         fs.String("log-level", env("LOG_LEVEL"), "Log level: critical, error, warning, info, debug or trace."),
		lifespan:         fs.String("lifespan", env("LIFESPAN"), "Lifespan implementation: auto, on or off."),
		workers:          fs.String("workers", workers, "Number of worker processes (only 1 is implemented)."),
		gracefulShutdown: fs.String("timeout-graceful-shutdown", env("TIMEOUT_GRACEFUL_SHUTDOWN"), "Seconds to wait for connections to close on shutdown."),
		keepAlive:        fs.String("timeout-keep-alive", env("TIMEOUT_KEEP_ALIVE"), "Seconds to keep idle connections open."),
	}
}

func usageText() string {
	fs, _ := newFlagSet(func(string) string { return "" })
	var b strings.Builder
	b.WriteString("Usage: PROGRAM [OPTIONS]\n\nOptions (each also readable from UVICORN_<NAME>):\n")
	fs.SetOutput(&b)
	fs.VisitAll(func(f *flag.Flag) {
		fmt.Fprintf(&b, "  --%s TEXT\n      %s\n", f.Name, f.Usage)
	})
	b.WriteString("  --help\n      Show this message and exit.\n")
	return b.String()
}
