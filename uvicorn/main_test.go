package uvicorn

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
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
	t.Run("workers > 1 is not implemented", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runMain(plainHandler(), []string{"--workers", "2"}, &out, &errOut)
		if code == 0 || !strings.Contains(errOut.String(), "workers") {
			t.Errorf("code = %d, stderr = %q", code, errOut.String())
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
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return cmd, logs
}

func freeAddr(t *testing.T) (host, port string) {
	t.Helper()
	ln := mustListen(t)
	host, port, _ = net.SplitHostPort(ln.Addr().String())
	ln.Close()
	return
}

func TestMainProcess(t *testing.T) {
	for _, tt := range []struct {
		name     string
		sig      syscall.Signal
		wantCode int
	}{
		{"SIGINT exits 0", syscall.SIGINT, 0},
		{"SIGTERM re-raised (143)", syscall.SIGTERM, 143},
	} {
		t.Run(tt.name, func(t *testing.T) {
			host, port := freeAddr(t)
			cmd, logs := startHelperProcess(t, "--host", host, "--port", port)
			logs.waitFor(t, "Uvicorn running on http://"+host+":"+port+" (Press CTRL+C to quit)")
			resp, err := noKeepAlive.Get("http://" + host + ":" + port + "/")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(b) != "hello" {
				t.Errorf("body = %q", b)
			}
			if err := cmd.Process.Signal(tt.sig); err != nil {
				t.Fatal(err)
			}
			waitErr := make(chan error, 1)
			go func() { waitErr <- cmd.Wait() }()
			select {
			case err := <-waitErr:
				code := 0
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					code = ee.ExitCode()
				} else if err != nil {
					t.Fatal(err)
				}
				if code != tt.wantCode {
					t.Errorf("exit code = %d, want %d; log:\n%s", code, tt.wantCode, logs.String())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("process did not exit")
			}
			sc := bufio.NewScanner(strings.NewReader(logs.String()))
			var lines []string
			for sc.Scan() {
				lines = append(lines, sc.Text())
			}
			if len(lines) < 2 || !strings.HasPrefix(lines[0], "INFO:     Started server process [") ||
				!strings.HasPrefix(lines[len(lines)-1], "INFO:     Finished server process [") {
				t.Errorf("unexpected log:\n%s", logs.String())
			}
		})
	}
}

func TestMainProcessEnv(t *testing.T) {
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
