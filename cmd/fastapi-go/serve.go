package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// dev and run (fastapi-cli: "fastapi dev" and "fastapi run"; docs/design/cli.md section 2).
//
// Both build the package and start the program with uvicorn's flags (the program calls
// uvicorn.Main). dev also turns on the development aids and runs the program under
// uvicorn.Reload, which builds it again and restarts it when a source file changes.

const devHelp = `Usage: fastapi-go dev [OPTIONS] [PKG] [-- UVICORN_OPTIONS...]

Build the program and run it in development mode (FastAPI: fastapi dev): debug mode on
(FASTAPI_GO_DEBUG=1), FASTAPI_ENV=development (kept if already set), listening on 127.0.0.1,
and rebuilt and restarted when a .go file, go.mod or go.sum changes. A build that fails
keeps the running program and shows the compiler's output.

PKG is the main package to build, as for go build (default ".").

Options:
  --host TEXT                  Bind to this host. [default: 127.0.0.1]
  --port INTEGER               Bind to this port. [default: 8000]
  --reload / --no-reload       Rebuild and restart on a change. [default: reload]
  --reload-dir PATH            Watch this directory (repeatable). [default: the current directory]
  --root-path TEXT             The root path of an app behind a proxy (uvicorn --root-path).
  --proxy-headers / --no-proxy-headers
                               Trust X-Forwarded-* headers from --forwarded-allow-ips.
  --forwarded-allow-ips TEXT   Proxies to trust (uvicorn --forwarded-allow-ips).
  --debug / --no-debug         Turn the app's debug mode on or off. [default: debug]
                               Debug pages show tracebacks: with a --host that is not
                               loopback, dev warns about it.
  --help                       Show this message and exit.

Everything after "--" is passed to the program, which reads it as uvicorn's flags
(for example: fastapi-go dev -- --reload-delay 1 --log-level debug).
Unix only, unless --no-reload.
`

const runHelp = `Usage: fastapi-go run [OPTIONS] [PKG] [-- UVICORN_OPTIONS...]

Build the program and run it in production mode (FastAPI: fastapi run): no reload,
listening on 0.0.0.0. Debug mode stays as the program sets it: FASTAPI_GO_DEBUG is not
passed on to the program.

PKG is the main package to build, as for go build (default ".").

Options:
  --host TEXT                  Bind to this host. [default: 0.0.0.0]
  --port INTEGER               Bind to this port. [default: 8000]
  --workers INTEGER            Number of worker processes (uvicorn --workers).
  --root-path TEXT             The root path of an app behind a proxy (uvicorn --root-path).
  --proxy-headers / --no-proxy-headers
                               Trust X-Forwarded-* headers from --forwarded-allow-ips.
  --forwarded-allow-ips TEXT   Proxies to trust (uvicorn --forwarded-allow-ips).
  --help                       Show this message and exit.

Everything after "--" is passed to the program, which reads it as uvicorn's flags
(for example: fastapi-go run --workers 4 -- --timeout-graceful-shutdown 30).
`

// servePlan is what dev and run were asked for.
type servePlan struct {
	pkg        string
	host       string
	port       int
	reload     bool     // dev only
	reloadDirs []string // dev only
	debug      *bool    // dev only: nil keeps the default
	uvArgs     []string // the flags of the program (uvicorn.Main)
}

func serveDefs(cmd string) []optDef {
	defs := []optDef{
		{name: "host", kind: optString},
		{name: "port", kind: optInt},
		{name: "root-path", kind: optString},
		{name: "proxy-headers", kind: optToggle},
		{name: "forwarded-allow-ips", kind: optString},
	}
	if cmd == "dev" {
		return append(defs,
			optDef{name: "reload", kind: optToggle},
			optDef{name: "reload-dir", kind: optMulti},
			optDef{name: "debug", kind: optToggle},
		)
	}
	return append(defs, optDef{name: "workers", kind: optInt})
}

// planServe reads the command line of dev ("dev") or run ("run").
func planServe(cmd string, args []string) (*servePlan, error) {
	p, err := parse(serveDefs(cmd), args)
	if err != nil {
		return nil, err
	}
	if len(p.pos) > 1 {
		return nil, usagef("Got unexpected extra arguments: give one package (got %s).", strings.Join(p.pos, " "))
	}
	plan := &servePlan{pkg: ".", port: 8000}
	if len(p.pos) == 1 {
		plan.pkg = p.pos[0]
	}
	plan.host = p.str("host", map[string]string{"dev": "127.0.0.1", "run": "0.0.0.0"}[cmd])
	if v, ok := p.strs["port"]; ok {
		plan.port, _ = strconv.Atoi(v)
	}
	plan.uvArgs = []string{"--host", plan.host, "--port", strconv.Itoa(plan.port)}
	if v, ok := p.strs["root-path"]; ok {
		plan.uvArgs = append(plan.uvArgs, "--root-path", v)
	}
	if v, ok := p.bools["proxy-headers"]; ok {
		plan.uvArgs = append(plan.uvArgs, map[bool]string{true: "--proxy-headers", false: "--no-proxy-headers"}[v])
	}
	if v, ok := p.strs["forwarded-allow-ips"]; ok {
		plan.uvArgs = append(plan.uvArgs, "--forwarded-allow-ips", v)
	}
	if v, ok := p.strs["workers"]; ok {
		plan.uvArgs = append(plan.uvArgs, "--workers", v)
	}
	plan.uvArgs = append(plan.uvArgs, p.rest...)
	if cmd == "dev" {
		plan.reload = p.bools["reload"] || !p.has("reload")
		plan.reloadDirs = p.multi["reload-dir"]
		if v, ok := p.bools["debug"]; ok {
			plan.debug = &v
		}
	}
	return plan, nil
}

// exportMarkerEnv is the variable that tells a program started by "fastapi-go openapi|proto|sdl"
// that the hidden export flag is meant (uvicorn.Main answers the flag only when it is set,
// "1"). The commands that serve never pass it on.
const exportMarkerEnv = "FASTAPI_GO_EXPORT"

// serveEnv is the environment of the program: the environment of this process with what the
// command changes.
//
//   - dev sets FASTAPI_ENV=development and FASTAPI_GO_DEBUG=1 unless the user already set
//     them (the user's value wins); --debug and --no-debug set FASTAPI_GO_DEBUG themselves.
//   - run takes FASTAPI_GO_DEBUG out: a variable that a developer left in the shell does
//     not turn the traceback pages on in production (an explicit Debug(true) in the
//     program's code is the program's own choice and is not affected).
//   - neither passes on the marker of the export flag (see exportMarkerEnv): a flag after
//     "--" must not make the program write the schema.
//
// environ is not changed.
func serveEnv(cmd string, plan *servePlan, environ []string) []string {
	drop := func(env []string, name string) []string {
		return slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
	}
	env := drop(slices.Clone(environ), exportMarkerEnv)
	has := func(name string) bool {
		return slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
	}
	set := func(name, value string) {
		env = append(drop(env, name), name+"="+value)
	}
	if cmd != "dev" {
		return drop(env, "FASTAPI_GO_DEBUG")
	}
	if !has("FASTAPI_ENV") {
		set("FASTAPI_ENV", "development")
	}
	switch {
	case plan.debug != nil && *plan.debug:
		set("FASTAPI_GO_DEBUG", "1")
	case plan.debug != nil:
		set("FASTAPI_GO_DEBUG", "0")
	case !has("FASTAPI_GO_DEBUG"):
		set("FASTAPI_GO_DEBUG", "1")
	}
	return env
}

// serveWarnings are the warnings to print before the program starts: dev with the debug
// pages on (env is what serveEnv returned) listening on an address other than loopback
// shows tracebacks and the route list to whoever can reach it.
func serveWarnings(cmd string, plan *servePlan, env []string) []string {
	if cmd != "dev" || isLoopback(plan.host) {
		return nil
	}
	if v, _ := envOf(env, "FASTAPI_GO_DEBUG"); !truthy(v) {
		return nil
	}
	return []string{fmt.Sprintf("Warning: debug pages are exposed on a non-loopback address (%s): anyone who can reach it sees tracebacks and the route list. Use --host 127.0.0.1 or --no-debug.", plan.host)}
}

// envOf returns the value of name in env (the last one wins) and whether it is there.
func envOf(env []string, name string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// truthy is the rule of core's FASTAPI_GO_DEBUG.
func truthy(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "t", "yes", "y", "on":
		return true
	}
	return false
}

// isLoopback reports whether host is "localhost" or a loopback address.
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func runDev(ctx context.Context, st streams, args []string) int { return serve(ctx, st, "dev", args) }
func runRun(ctx context.Context, st streams, args []string) int { return serve(ctx, st, "run", args) }

func serve(ctx context.Context, st streams, cmd string, args []string) int {
	plan, err := planServe(cmd, args)
	if errors.Is(err, errHelp) {
		fmt.Fprint(st.stdout, find(cmd).help)
		return 0
	}
	if err != nil {
		return fail(st, cmd, err)
	}
	tmp, err := os.MkdirTemp("", "fastapi-go-"+cmd+"-")
	if err != nil {
		return fail(st, cmd, err)
	}
	defer os.RemoveAll(tmp)

	fmt.Fprintf(st.stderr, "fastapi-go %s: building %s\n", cmd, plan.pkg)
	exe, err := buildProgram(ctx, plan.pkg, tmp)
	if err != nil {
		return fail(st, cmd, err)
	}
	env := serveEnv(cmd, plan, os.Environ())
	for _, w := range serveWarnings(cmd, plan, env) {
		fmt.Fprintln(st.stderr, w)
	}
	banner(st, cmd, plan)

	if cmd == "run" || !plan.reload {
		return runProgram(exe, plan.uvArgs, env, st)
	}

	// The reloader starts the program from this process: it takes the environment of
	// this process, which is set here and not restored (the process ends with the command).
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && os.Getenv(k) != v {
			os.Setenv(k, v)
		}
	}
	os.Unsetenv(exportMarkerEnv)
	cfgArgs := slices.Clone(plan.uvArgs)
	for _, d := range plan.reloadDirs {
		cfgArgs = append(cfgArgs, "--reload-dir", d)
	}
	cfg, err := uvicorn.ParseFlags(append(cfgArgs, "--reload"))
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		return fail(st, cmd, usageOf(err))
	}
	err = uvicorn.Reload(cfg, uvicorn.ReloadTarget{
		Build: uvicorn.GoBuild(plan.pkg),
		Path:  exe,
		Args:  plan.uvArgs,
	})
	var (
		exit *uvicorn.ExitError
		conf *uvicorn.ConfigError
	)
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.Code // already logged
	case errors.As(err, &conf):
		return fail(st, cmd, usageOf(err))
	}
	return fail(st, cmd, err)
}

// usageOf marks an error of the options as a usage error.
func usageOf(err error) error { return &usageError{err.Error()} }

// banner tells where the server is, in the manner of fastapi-cli's start-up message.
func banner(st streams, cmd string, plan *servePlan) {
	addr := "http://" + net.JoinHostPort(plan.host, strconv.Itoa(plan.port))
	if cmd == "dev" {
		fmt.Fprintf(st.stderr, "\n FastAPI Go  Starting development server\n\n")
	} else {
		fmt.Fprintf(st.stderr, "\n FastAPI Go  Starting production server\n\n")
	}
	fmt.Fprintf(st.stderr, "   package  %s\n", plan.pkg)
	fmt.Fprintf(st.stderr, "    server  Server started at %s\n", addr)
	fmt.Fprintf(st.stderr, "    server  Documentation at %s/docs\n", addr)
	if cmd == "dev" {
		fmt.Fprintf(st.stderr, "       tip  Running in development mode, for production use: fastapi-go run\n")
	}
	fmt.Fprintln(st.stderr)
}
