//go:build unix

package uvicorn

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// confHelperEnv makes the test binary a program that serves a small handler
// through Main. It is handled in init, which runs before TestMain.
const confHelperEnv = "UVICORN_CONFORMANCE_HELPER"

func init() {
	if os.Getenv(confHelperEnv) != "" {
		Main(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/slow":
				time.Sleep(300 * time.Millisecond)
				fmt.Fprint(w, "slow done")
			case "/hang":
				fmt.Fprintln(os.Stderr, helperHandlerStarted)
				<-r.Context().Done()
			default:
				fmt.Fprint(w, "hello")
			}
		}))
	}
}

func startConfProcess(t *testing.T, args ...string) (cmd *exec.Cmd, logs *syncBuf, addr string) {
	t.Helper()
	host, port := freeAddr(t)
	cmd = exec.Command(os.Args[0], append([]string{"--host", host, "--port", port}, args...)...)
	cmd.Env = append(os.Environ(), confHelperEnv+"=1")
	logs = &syncBuf{}
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); <-waiterOf(cmd).done })
	logs.waitFor(t, "Uvicorn running on")
	return cmd, logs, host + ":" + port
}

// TestConformanceProcessSIGTERMUnderLoad: a real process receives a real SIGTERM
// while clients are mid-request. Every request that the process had accepted is
// answered in full, the process then dies of SIGTERM (uvicorn re-raises it), and
// the port refuses new connections.
func TestConformanceProcessSIGTERMUnderLoad(t *testing.T) {
	skipShort(t)
	cmd, logs, addr := startConfProcess(t, "--timeout-graceful-shutdown", "5")
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 64}, Timeout: 10 * time.Second}
	t.Cleanup(client.CloseIdleConnections)

	var ok, notDelivered, broken atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 48 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				resp, err := client.Get("http://" + addr + "/slow")
				if err != nil {
					// Refused at connect, or written to a connection that the
					// server closed while it was idle: never reached a handler.
					notDelivered.Add(1)
					return
				}
				b, rerr := io.ReadAll(resp.Body)
				resp.Body.Close()
				if rerr != nil || resp.StatusCode != 200 || string(b) != "slow done" {
					broken.Add(1)
					t.Errorf("a response was cut off: status=%d body=%q err=%v", resp.StatusCode, b, rerr)
					return
				}
				ok.Add(1)
			}
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for ok.Load() < 200 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if ok.Load() < 200 {
		t.Fatalf("the load did not build up: %d responses", ok.Load())
	}
	begin := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	got := waitOutcome(t, cmd, logs)
	took := time.Since(begin)
	close(stop)
	wg.Wait()
	if got != (outcome{code: -1, sig: syscall.SIGTERM}) {
		t.Errorf("outcome = %+v, want death by SIGTERM; log:\n%s", got, logs.String())
	}
	if took > 3*time.Second {
		t.Errorf("the process took %v to stop with 300ms requests", took)
	}
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Error("the port still accepts connections after the process died")
	}
	for _, want := range []string{"Shutting down", "Finished server process ["} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "Cancel") {
		t.Errorf("nothing should have been cancelled:\n%s", logs.String())
	}
	t.Logf("%d answered in full, %d workers stopped by a refused or undelivered request, %d broken; the process stopped in %v",
		ok.Load(), notDelivered.Load(), broken.Load(), took)
}

// TestConformanceProcessGracefulTimeoutUnderLoad: --timeout-graceful-shutdown
// ends the wait for requests that never finish, in a real process under SIGTERM.
func TestConformanceProcessGracefulTimeoutUnderLoad(t *testing.T) {
	skipShort(t)
	const stuck = 50
	cmd, logs, addr := startConfProcess(t, "--timeout-graceful-shutdown", "1")
	var wg sync.WaitGroup
	for range stuck {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := noKeepAlive.Get("http://" + addr + "/hang")
			if err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(logs.String(), helperHandlerStarted) < stuck {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d requests reached the handler", strings.Count(logs.String(), helperHandlerStarted), stuck)
		}
		time.Sleep(10 * time.Millisecond)
	}
	begin := time.Now()
	cmd.Process.Signal(syscall.SIGTERM)
	logs.waitFor(t, "Waiting for connections to close")
	time.Sleep(500 * time.Millisecond)
	if hasExited(cmd) {
		t.Fatalf("exited before the 1s timeout:\n%s", logs.String())
	}
	got := waitOutcome(t, cmd, logs)
	took := time.Since(begin)
	wg.Wait()
	if got != (outcome{code: -1, sig: syscall.SIGTERM}) {
		t.Errorf("outcome = %+v; log:\n%s", got, logs.String())
	}
	if took < 900*time.Millisecond || took > 4*time.Second {
		t.Errorf("stopped after %v, want about the 1s timeout", took)
	}
	if want := fmt.Sprintf("ERROR:    Cancel %d running task(s), timeout graceful shutdown exceeded", stuck); !strings.Contains(logs.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, logs.String())
	}
	t.Logf("%d stuck requests cancelled; the process stopped %v after SIGTERM (timeout 1s)", stuck, took)
}
