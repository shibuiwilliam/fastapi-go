//go:build unix

package uvicorn

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Process-level tests: the test binary runs as a program whose main is Main
// (see TestMain), and the tests send it real signals.

// outcome is how a helper process ended.
type outcome struct {
	code int            // exit code; -1 when a signal killed it
	sig  syscall.Signal // the signal that killed it, 0 otherwise
}

func waitOutcome(t *testing.T, cmd *exec.Cmd, logs *syncBuf) outcome {
	t.Helper()
	w := waiterOf(cmd)
	select {
	case <-w.done:
		err := w.err
		var ee *exec.ExitError
		if err != nil && !errors.As(err, &ee) {
			t.Fatal(err)
		}
		ws := cmd.ProcessState.Sys().(syscall.WaitStatus)
		if ws.Signaled() {
			return outcome{code: -1, sig: ws.Signal()}
		}
		return outcome{code: ws.ExitStatus()}
	case <-time.After(10 * time.Second):
		t.Fatalf("process did not exit; log:\n%s", logs.String())
	}
	return outcome{}
}

func logLines(s string) []string {
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

func TestMainProcess(t *testing.T) {
	for _, tt := range []struct {
		name string
		sig  syscall.Signal
		want outcome
	}{
		// uvicorn: KeyboardInterrupt is swallowed by run(), exit status 0.
		{"SIGINT exits 0", syscall.SIGINT, outcome{code: 0}},
		// uvicorn re-raises SIGTERM after the shutdown: the process dies of it, so
		// the parent sees a signal rather than an exit code.
		{"SIGTERM is re-raised", syscall.SIGTERM, outcome{code: -1, sig: syscall.SIGTERM}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			host, port := freeAddr(t)
			cmd, logs := startHelperProcess(t, "--host", host, "--port", port)
			logs.waitFor(t, "Uvicorn running on http://"+host+":"+port+" (Press CTRL+C to quit)")
			if code, body := get(t, "http://"+host+":"+port+"/"); code != 200 || body != "hello" {
				t.Errorf("got %d %q", code, body)
			}
			if err := cmd.Process.Signal(tt.sig); err != nil {
				t.Fatal(err)
			}
			if got := waitOutcome(t, cmd, logs); got != tt.want {
				t.Errorf("outcome = %+v, want %+v; log:\n%s", got, tt.want, logs.String())
			}
			lines := logLines(logs.String())
			if len(lines) < 2 || !strings.HasPrefix(lines[0], "INFO:     Started server process [") ||
				!strings.HasPrefix(lines[len(lines)-1], "INFO:     Finished server process [") {
				t.Errorf("unexpected log:\n%s", logs.String())
			}
		})
	}
}

// startHang starts the helper with a request stuck in its /hang handler.
func startHang(t *testing.T) (*exec.Cmd, *syncBuf) {
	t.Helper()
	host, port := freeAddr(t)
	cmd, logs := startHelperProcess(t, "--host", host, "--port", port)
	logs.waitFor(t, "Uvicorn running on")
	go func() {
		if resp, err := noKeepAlive.Get("http://" + host + ":" + port + "/hang"); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	logs.waitFor(t, helperHandlerStarted)
	return cmd, logs
}

func TestMainProcessSecondSIGINTForcesExit(t *testing.T) {
	cmd, logs := startHang(t)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	logs.waitFor(t, "Waiting for connections to close. (CTRL+C to force quit)")
	time.Sleep(200 * time.Millisecond)
	if hasExited(cmd) {
		t.Fatalf("the process exited on the first SIGINT with a request in flight:\n%s", logs.String())
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	// SIGINT is not re-raised (uvicorn: exit status 0).
	if got := waitOutcome(t, cmd, logs); got != (outcome{code: 0}) {
		t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
	}
	if !strings.Contains(logs.String(), "Finished server process [") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestMainProcessSIGTERMThenSIGINTForcesAndExits0(t *testing.T) {
	cmd, logs := startHang(t)
	cmd.Process.Signal(syscall.SIGTERM)
	logs.waitFor(t, "Waiting for connections to close.")
	time.Sleep(100 * time.Millisecond)
	cmd.Process.Signal(syscall.SIGINT)
	// uvicorn re-raises the captured signals last in, first out. The last one
	// is SIGINT, which Python turns into a KeyboardInterrupt that run()
	// swallows before the SIGTERM is raised: exit status 0.
	if got := waitOutcome(t, cmd, logs); got != (outcome{code: 0}) {
		t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
	}
}

func TestMainProcessSIGTERMDoesNotForce(t *testing.T) {
	cmd, logs := startHang(t)
	cmd.Process.Signal(syscall.SIGTERM)
	logs.waitFor(t, "Waiting for connections to close.")
	cmd.Process.Signal(syscall.SIGTERM) // uvicorn: only SIGINT forces
	time.Sleep(300 * time.Millisecond)
	if hasExited(cmd) {
		t.Fatalf("a second SIGTERM must not force the exit:\n%s", logs.String())
	}
	if strings.Contains(logs.String(), "Cancel") {
		t.Errorf("nothing was cancelled by the second SIGTERM:\n%s", logs.String())
	}
	cmd.Process.Signal(syscall.SIGINT) // the one that forces
	// SIGTERM, SIGTERM, SIGINT: the last captured signal is SIGINT, which uvicorn
	// raises first and Python turns into a swallowed KeyboardInterrupt (exit 0).
	if got := waitOutcome(t, cmd, logs); got != (outcome{code: 0}) {
		t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
	}
}

func TestMainProcessStartupFailureExitsWith3(t *testing.T) {
	host, port := freeAddr(t)
	cmd, logs := startHelperProcess(t, "--host", host, "--port", port, "--lifespan", "on")
	// The helper's handler has no lifespan, so "on" cannot start.
	if got := waitOutcome(t, cmd, logs); got != (outcome{code: 3}) {
		t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
	}
	for _, want := range []string{"Waiting for application startup.", "Application startup failed. Exiting."} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "Uvicorn running") {
		t.Errorf("a failed startup must not listen:\n%s", logs.String())
	}
}

func TestMainProcessTimeoutGracefulShutdown(t *testing.T) {
	host, port := freeAddr(t)
	cmd, logs := startHelperProcess(t, "--host", host, "--port", port, "--timeout-graceful-shutdown", "1")
	logs.waitFor(t, "Uvicorn running on")
	go func() {
		if resp, err := noKeepAlive.Get("http://" + host + ":" + port + "/hang"); err == nil {
			resp.Body.Close()
		}
	}()
	logs.waitFor(t, helperHandlerStarted)
	begin := time.Now()
	cmd.Process.Signal(syscall.SIGINT)
	if got := waitOutcome(t, cmd, logs); got != (outcome{code: 0}) {
		t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
	}
	if d := time.Since(begin); d < 900*time.Millisecond {
		t.Errorf("exited after %v, before the 1s timeout", d)
	}
	if !strings.Contains(logs.String(), "ERROR:    Cancel 1 running task(s), timeout graceful shutdown exceeded") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestRaiseSignalKillsTheProcess(t *testing.T) {
	// raiseSignal is what Main does for a SIGTERM: Run's caller dies of it.
	if os.Getenv("UVICORN_TEST_RAISE") != "" {
		raiseSignal(syscall.SIGTERM)
		os.Exit(7) // not reached when the signal works
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRaiseSignalKillsTheProcess$")
	cmd.Env = append(os.Environ(), "UVICORN_TEST_RAISE=1")
	_ = cmd.Run()
	ws := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Errorf("status = %v, want killed by SIGTERM", ws)
	}
}
