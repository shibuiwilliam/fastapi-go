//go:build unix

package uvicorn

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// execProc is a helper process that a test sends signals to.
type execProc struct {
	cmd  *exec.Cmd
	logs *syncBuf
}

func (p *execProc) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
}

func (p *execProc) wait(t *testing.T) outcome { t.Helper(); return waitOutcome(t, p.cmd, p.logs) }
func (p *execProc) exited() bool              { return hasExited(p.cmd) }

// startHelperProcessEnv is startHelperProcess for the helper mode mode, with extra
// environment variables.
func startHelperProcessEnv(t *testing.T, mode string, env []string, args ...string) (*exec.Cmd, *syncBuf) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(append(os.Environ(), helperEnv+"="+mode), env...)
	logs := &syncBuf{}
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); <-waiterOf(cmd).done })
	return cmd, logs
}

// startBackground starts the background helper with args, posts one task and waits
// until the task runs.
func startBackground(t *testing.T, mode string, ms int, args ...string) (*execProc, string) {
	t.Helper()
	host, port := freeAddr(t)
	args = append([]string{"--host", host, "--port", port}, args...)
	cmd, logs := startHelperProcessEnv(t, helperBackground, nil, args...)
	logs.waitFor(t, "Uvicorn running on")
	resp, err := noKeepAlive.Post(fmt.Sprintf("http://%s:%s/task/%s/%d", host, port, mode, ms), "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	logs.waitFor(t, "TASK-STARTED")
	return &execProc{cmd: cmd, logs: logs}, host + ":" + port
}

func TestBackgroundTaskCancelledByGracefulTimeout(t *testing.T) {
	// A 4 second task that looks at its context ends with the 1 second graceful timeout
	// (uvicorn: the ASGI task, which includes the background task, is cancelled).
	p, _ := startBackground(t, "ctx", 4000, "--timeout-graceful-shutdown", "1")
	begin := time.Now()
	p.signal(t, syscall.SIGINT)
	got := p.wait(t)
	d := time.Since(begin)
	if got.code != 0 {
		t.Errorf("outcome = %+v; log:\n%s", got, p.logs.String())
	}
	if d < 900*time.Millisecond || d > 4*time.Second {
		t.Errorf("shut down after %v, want about 1s; log:\n%s", d, p.logs.String())
	}
	log := p.logs.String()
	if !strings.Contains(log, `TASK-CANCELLED cause="uvicorn: graceful shutdown timeout exceeded"`) {
		t.Errorf("the task did not see the cancellation with its cause; log:\n%s", log)
	}
	if strings.Contains(log, "TASK-DONE") {
		t.Errorf("the task was not cut; log:\n%s", log)
	}
	if !strings.Contains(log, "Finished server process [") {
		t.Errorf("log:\n%s", log)
	}
}

func TestBackgroundTaskThatIgnoresItsContextDoesNotBlockExit(t *testing.T) {
	// A task that never returns for 30 s and ignores its context is given up after
	// the timeout and a short grace, and the process still ends (exit code 0).
	p, _ := startBackground(t, "ignore", 30000, "--timeout-graceful-shutdown", "1")
	begin := time.Now()
	p.signal(t, 2)
	got := p.wait(t)
	if got.code != 0 {
		t.Errorf("outcome = %+v; log:\n%s", got, p.logs.String())
	}
	if d := time.Since(begin); d > 7*time.Second {
		t.Errorf("shut down after %v; log:\n%s", d, p.logs.String())
	}
	log := p.logs.String()
	if !strings.Contains(log, "background task(s) did not return after the cancellation") {
		t.Errorf("the abandoned task is not reported; log:\n%s", log)
	}
	if !strings.Contains(log, "Finished server process [") {
		t.Errorf("log:\n%s", log)
	}
}

func TestBackgroundTaskThatFitsInTheTimeoutIsNotCut(t *testing.T) {
	// A 600 ms task and a 5 second timeout: the shutdown waits for the task, which
	// finishes on its own.
	p, _ := startBackground(t, "ctx", 600, "--timeout-graceful-shutdown", "5")
	p.signal(t, 2)
	got := p.wait(t)
	if got.code != 0 {
		t.Errorf("outcome = %+v; log:\n%s", got, p.logs.String())
	}
	log := p.logs.String()
	if !strings.Contains(log, "TASK-DONE") || strings.Contains(log, "TASK-CANCELLED") {
		t.Errorf("the task must complete; log:\n%s", log)
	}
	if strings.Index(log, "TASK-DONE") > strings.Index(log, "Application shutdown complete.") {
		t.Errorf("the lifespan shutdown ran before the task ended; log:\n%s", log)
	}
}

func TestBackgroundTaskSecondSIGINTCancelsIt(t *testing.T) {
	// Without a timeout the wait is unlimited; the second SIGINT forces the exit
	// and cancels the task.
	p, _ := startBackground(t, "ctx", 20000)
	p.signal(t, 2)
	p.logs.waitFor(t, "Waiting for")
	time.Sleep(200 * time.Millisecond)
	if p.exited() {
		t.Fatalf("the process exited on the first SIGINT with a task running:\n%s", p.logs.String())
	}
	p.signal(t, 2)
	got := p.wait(t)
	if got.code != 0 {
		t.Errorf("outcome = %+v; log:\n%s", got, p.logs.String())
	}
	if !strings.Contains(p.logs.String(), `TASK-CANCELLED cause="uvicorn: shutdown forced"`) {
		t.Errorf("the second SIGINT must cancel the task with ErrForcedExit; log:\n%s", p.logs.String())
	}
}

func TestMainProcessAsPID1(t *testing.T) {
	// The process with PID 1 of a container ignores a signal that has the default action, so
	// the re-raised SIGTERM does not end it (it is how Go ended it with status 2). uvicorn is
	// the same: raise_signal returns, and the process ends normally with status 0 (checked in a
	// container: `docker stop` of `python -m uvicorn` gives 0). A process that is not PID 1 is
	// killed by SIGTERM (TestMainProcess).
	for _, tt := range []struct {
		name string
		sig  syscall.Signal
	}{
		{"SIGTERM", syscall.SIGTERM},
		{"SIGINT", syscall.SIGINT},
	} {
		t.Run(tt.name, func(t *testing.T) {
			host, port := freeAddr(t)
			cmd, logs := startHelperProcessEnv(t, "1", []string{helperPID1Env + "=1"}, "--host", host, "--port", port)
			logs.waitFor(t, "Uvicorn running on")
			if err := cmd.Process.Signal(tt.sig); err != nil {
				t.Fatal(err)
			}
			if got := waitOutcome(t, cmd, logs); got != (outcome{code: 0}) {
				t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
			}
			if !strings.Contains(logs.String(), "Finished server process [") {
				t.Errorf("log:\n%s", logs.String())
			}
		})
	}
}

func TestMainExitCode(t *testing.T) {
	// The exit code of Main for the signal that ended the run, by the process it is.
	for _, tt := range []struct {
		name      string
		pid1      bool
		sig       os.Signal
		wantCode  int
		wantRaise bool
	}{
		{"no signal", false, nil, 0, false},
		{"SIGINT: runMainSignal returns no signal", false, nil, 0, false},
		{"SIGTERM is raised", false, syscall.SIGTERM, 143, true},
		{"PID 1: SIGTERM is not raised and the status is 0", true, syscall.SIGTERM, 0, false},
		{"PID 1: no signal", true, nil, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := 0
			if tt.sig == syscall.SIGTERM {
				in = 143 // what runMainSignal reports for it
			}
			code, raise := mainExit(in, tt.sig, tt.pid1)
			if code != tt.wantCode || (raise != nil) != tt.wantRaise {
				t.Errorf("mainExit = %d, %v; want %d, raise=%v", code, raise, tt.wantCode, tt.wantRaise)
			}
		})
	}
}

func TestLifespanShutdownIsNotBoundedByTheGracefulTimeout(t *testing.T) {
	// The graceful timeout is 2 s, the task ends at 1.5 s, and the shutdown function of the
	// lifespan needs 1 s more: it runs past the timeout and must still get a live context
	// (uvicorn: lifespan.shutdown is not under timeout_graceful_shutdown).
	p, _ := startBackground(t, "ctx", 1500, "--timeout-graceful-shutdown", "2")
	p.signal(t, syscall.SIGINT)
	got := p.wait(t)
	if got.code != 0 {
		t.Errorf("outcome = %+v; log:\n%s", got, p.logs.String())
	}
	log := p.logs.String()
	if !strings.Contains(log, "TASK-DONE") || !strings.Contains(log, "SHUTDOWN-OK") ||
		strings.Contains(log, "SHUTDOWN-CTX-ENDED") || strings.Contains(log, "Application shutdown failed") {
		t.Errorf("log:\n%s", log)
	}
}

func TestSecondSIGINTBeforeTheLifespanShutdownStillCancelsTheTask(t *testing.T) {
	// A request that never ends keeps the shutdown in its wait for requests, so the lifespan
	// shutdown has not started when the second SIGINT forces the exit. The task is cancelled
	// with ErrForcedExit anyway, and the shutdown functions are skipped (uvicorn skips
	// lifespan.shutdown when force_exit is set).
	p, addr := startBackground(t, "ctx", 20000)
	go func() {
		if resp, err := noKeepAlive.Get("http://" + addr + "/hang"); err == nil {
			resp.Body.Close()
		}
	}()
	time.Sleep(200 * time.Millisecond)
	p.signal(t, syscall.SIGINT)
	p.logs.waitFor(t, "Waiting for connections to close.")
	p.signal(t, syscall.SIGINT)
	got := p.wait(t)
	if got.code != 0 {
		t.Errorf("outcome = %+v; log:\n%s", got, p.logs.String())
	}
	log := p.logs.String()
	if !strings.Contains(log, `TASK-CANCELLED cause="uvicorn: shutdown forced"`) {
		t.Errorf("the task must see ErrForcedExit; log:\n%s", log)
	}
	if strings.Contains(log, "Waiting for application shutdown.") || strings.Contains(log, "SHUTDOWN-") {
		t.Errorf("the lifespan shutdown must be skipped; log:\n%s", log)
	}
}
