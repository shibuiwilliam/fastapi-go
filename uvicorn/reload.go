package uvicorn

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Reload (uvicorn: --reload, supervisors/basereload.py).
//
// uvicorn's reloader is a parent process that binds the sockets once, runs the server in a
// child process and, when a source file changes, stops the child and starts another. A
// compiled Go program has to be built again for that, so the parent here also rebuilds:
//
//	reloader (the parent)                         child (the program, built)
//	bind the listeners, watch the files
//	start the program ─────────────────────────▶ serve the sockets (as a --workers worker)
//	a file changed:
//	  build the new program      (the old one keeps serving)
//	  stop the old child, gracefully
//	  start the new program ─────────────────────▶ serve the same sockets
//
// The reloader holds the listening sockets all the time and never accepts, so a connection
// made while the program is being replaced is queued by the kernel and answered by the next
// one: it is not refused. A build that fails leaves the running program in place, with the
// compiler's output in the log. A program that exits is not started again until the next
// change (as in uvicorn). The children are workers in the sense of Config.Workers: see
// supervisor_unix.go for what they inherit and how they are told.

// ReloadTarget says what the reloader runs and how it builds it. The zero value is the
// running program, built with "go build ." in the working directory, and started with the
// arguments of the running program: what Run does for Config.Reload.
type ReloadTarget struct {
	// Build builds the program into the file out. nil is GoBuild("."). The context is
	// cancelled when the reloader stops. An error is logged, and the program that runs
	// is kept.
	Build func(ctx context.Context, out string) error
	// Path is the program that is started first, before any change was built. "" is the
	// running program (os.Executable).
	Path string
	// Args are the arguments of the program after the program name. nil is the
	// arguments of the running program (os.Args[1:]).
	Args []string
}

// Reload runs the reloader for cfg (the process that "fastapi-go dev" is): it binds the
// listeners that cfg describes, starts the program that t names, rebuilds and restarts it
// when a watched file changes, and returns after SIGINT or SIGTERM, once the program has
// stopped. cfg.Reload need not be set; ReloadDirs, ReloadIncludes, ReloadExcludes and
// ReloadDelay choose what is watched and how often (see Config), and the rest of cfg is the
// reloader's own (the listener, the log) or, through the command line that the program is
// started with, the program's. cfg.Listener is an error: the program cannot inherit a
// listener that this process made. So is a call from a worker (a process that a reloader
// or a supervisor started): the program would reload itself in a chain.
//
// Run calls it for a Config with Reload set, with the zero ReloadTarget; call Reload to
// build another way. It is an error where a descriptor cannot be passed to another process
// (Windows).
func Reload(cfg Config, t ReloadTarget) error {
	if inWorker() {
		// A reloader started by a reloader would build and restart the program again and
		// again from a program that is itself being replaced.
		return &ConfigError{Option: "--reload", Msg: "Reload cannot run in a worker process: this process was started by a reloader or a supervisor (call Run for a worker)."}
	}
	cfg.Reload = true // the options and the warnings of prepare are those of a reloader
	pc, _, plogs, err := cfg.prepare(osEnv())
	if err != nil {
		return err
	}
	_, err = reloadRun(cfg, pc, plogs, t)
	return err
}

// GoBuild returns a build function for ReloadTarget that runs "go build" with args, for the
// package pkg ("." or "./cmd/app"), in the working directory. The compiler's output is the
// error message when the build fails, and a cancelled context stops the build.
func GoBuild(pkg string, args ...string) func(ctx context.Context, out string) error {
	return func(ctx context.Context, out string) error {
		a := append([]string{"build"}, args...)
		a = append(a, "-o", out, pkg)
		cmd := exec.CommandContext(ctx, "go", a...)
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		cmd.WaitDelay = 5 * time.Second // go build's own children may hold the pipes after it is killed
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("go build failed: %w\n%s", err, strings.TrimSpace(buf.String()))
		}
		return nil
	}
}
