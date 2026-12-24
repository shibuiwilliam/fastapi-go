package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// buildProgram builds the package pkg (a package pattern for go build, in the working
// directory) into dir and returns the path of the executable. The error carries the
// compiler's output.
func buildProgram(ctx context.Context, pkg, dir string) (string, error) {
	exe := filepath.Join(dir, "app")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := uvicorn.GoBuild(pkg)(ctx, exe); err != nil {
		return "", err
	}
	return exe, nil
}

// runProgram runs exe with args and the environment env (os.Environ() plus the additions),
// connects its output to out and waits. SIGINT, SIGTERM and SIGHUP that reach this process
// are passed on once: the program is in a process group of its own (Unix), so that a Ctrl+C
// of the terminal does not reach it twice, which uvicorn takes for "force quit". The result
// is the exit code of the program, 128+n after a signal n.
func runProgram(exe string, args, env []string, out streams) int {
	// Pdeathsig (Linux) is tied to the thread that starts the program: keep this goroutine on
	// its thread until the program has ended, so the thread does not end first.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd := exec.Command(exe, args...)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = out.stdout, out.stderr
	cmd.Stdin = os.Stdin
	ownProcessGroup(cmd)
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(out.stderr, "Error: %v\n", err)
		return 1
	}
	done := make(chan struct{})
	forwarded := make(chan struct{})
	go func() { // ends when the program has ended
		defer close(forwarded)
		for {
			select {
			case sig := <-sigs:
				_ = cmd.Process.Signal(sig)
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	<-forwarded
	return exitCode(cmd, err)
}
