package uvicorn

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestSlowHeadersAreCutOff(t *testing.T) {
	r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: 100 * time.Millisecond})
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n")) // never finishes the header block
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatalf("server did not close the slow connection: %v", err)
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestRunMainOutcomes(t *testing.T) {
	t.Run("help prints usage and exits 0", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := runMain(plainHandler(), []string{"--help"}, &out, &errOut); code != 0 {
			t.Errorf("code = %d", code)
		}
		for _, f := range []string{"--host", "--port", "--log-level", "--workers", "--lifespan"} {
			if !strings.Contains(out.String(), f) {
				t.Errorf("usage lacks %s:\n%s", f, out.String())
			}
		}
	})
	t.Run("usage error exits 2", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := runMain(plainHandler(), []string{"--nope"}, &out, &errOut); code != 2 {
			t.Errorf("code = %d", code)
		}
		if !strings.Contains(errOut.String(), "nope") {
			t.Errorf("stderr = %q", errOut.String())
		}
	})
	t.Run("workers > 1 cannot use a listener the program made", func(t *testing.T) {
		// The workers run the program again: they cannot get this listener.
		err := Run(plainHandler(), Config{Workers: 2, Listener: mustListen(t)})
		var ce *ConfigError
		if !errors.As(err, &ce) || ce.Option != "--workers" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a Server does not supervise workers", func(t *testing.T) {
		err := NewServer(plainHandler(), Config{Workers: 2, Listener: mustListen(t)}).Serve(context.Background())
		var ce *ConfigError
		if !errors.As(err, &ce) || ce.Option != "--workers" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("bind failure exits 3", func(t *testing.T) {
		busy := mustListen(t)
		host, port, _ := net.SplitHostPort(busy.Addr().String())
		var out, errOut bytes.Buffer
		if code := runMain(plainHandler(), []string{"--host", host, "--port", port}, &out, &errOut); code != 3 {
			t.Errorf("code = %d, stderr = %q", code, errOut.String())
		}
	})
}

// startHelperProcess runs this test binary as a program whose main is
// uvicorn.Main (see TestMain). It returns the command and its stderr reader.
func startHelperProcess(t *testing.T, args ...string) (*exec.Cmd, *syncBuf) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), helperEnv+"=1")
	logs := &syncBuf{}
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); <-waiterOf(cmd).done })
	return cmd, logs
}

// waiter is a goroutine that waits for a process, so that a test can ask
// whether it has exited (a process that is not waited for stays a zombie, which
// answers signal 0 and has no ProcessState).
type waiter struct {
	done chan struct{}
	err  error
}

var waiters sync.Map // *exec.Cmd -> *waiter

// waiterOf returns the waiter of cmd, starting it on the first call. Do not
// call cmd.Wait for a cmd that has one.
func waiterOf(cmd *exec.Cmd) *waiter {
	w := &waiter{done: make(chan struct{})}
	if old, loaded := waiters.LoadOrStore(cmd, w); loaded {
		return old.(*waiter)
	}
	go func() {
		w.err = cmd.Wait()
		close(w.done)
	}()
	return w
}

func hasExited(cmd *exec.Cmd) bool {
	select {
	case <-waiterOf(cmd).done:
		return true
	default:
		return false
	}
}

func freeAddr(t *testing.T) (host, port string) {
	t.Helper()
	ln := mustListen(t)
	host, port, _ = net.SplitHostPort(ln.Addr().String())
	ln.Close()
	return
}

func TestMainProcessEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot be sent SIGINT on Windows")
	}
	host, port := freeAddr(t)
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), helperEnv+"=1", "UVICORN_HOST="+host, "UVICORN_PORT="+port)
	logs := &syncBuf{}
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	logs.waitFor(t, "http://"+host+":"+port)
	cmd.Process.Signal(syscall.SIGINT)
	if err := cmd.Wait(); err != nil {
		t.Errorf("wait: %v\n%s", err, logs.String())
	}
}

func TestRunNegativeGracefulTimeoutDoesNotWait(t *testing.T) {
	// --timeout-graceful-shutdown 0 is uvicorn's asyncio.timeout(0): requests
	// that are still running are cancelled at once. (Config: negative = 0s.)
	started := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}}
	r := startRun(t, h, Config{TimeoutGracefulShutdown: -1})
	errc := make(chan error, 1)
	go func() {
		resp, err := noKeepAlive.Get(r.url + "/hang")
		if err == nil {
			resp.Body.Close()
		}
		errc <- err
	}()
	<-started
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	<-errc
	if !strings.Contains(r.logs.String(), "Cancel 1 running task(s), timeout graceful shutdown exceeded") {
		t.Errorf("log:\n%s", r.logs.String())
	}
}

func TestRunNegativeKeepAliveClosesAfterTheResponse(t *testing.T) {
	// --timeout-keep-alive 0: the connection does not stay open.
	r := startRun(t, plainHandler(), Config{TimeoutKeepAlive: -1})
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	b, err := io.ReadAll(c) // returns only if the server closes the connection
	if err != nil {
		t.Fatalf("connection stayed open: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(b)), "connection: close") {
		t.Errorf("response = %q", b)
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestRunRejectsInvalidConfigBeforeStarting(t *testing.T) {
	ln := mustListen(t)
	logs := &syncBuf{}
	err := Run(plainHandler(), Config{Listener: ln, LogWriter: logs, LogLevel: "loud"})
	var ce *ConfigError
	if !errors.As(err, &ce) || ce.Option != "--log-level" {
		t.Fatalf("err = %v", err)
	}
	if logs.String() != "" {
		t.Errorf("nothing may be logged for an invalid config: %q", logs.String())
	}
	if _, err := ln.Accept(); err == nil {
		t.Error("the listener must have been closed")
	}
}

func TestMainHelpMatchesHelpText(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runMain(plainHandler(), []string{"--help"}, &out, &errOut); code != 0 || out.String() != helpText(progName()) {
		t.Errorf("code = %d, help differs from helpText", code)
	}
}
