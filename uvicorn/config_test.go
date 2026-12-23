package uvicorn

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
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

func TestConfigResolveDefaults(t *testing.T) {
	t.Parallel()
	c, level, err := Config{}.resolve()
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "127.0.0.1" || c.Port != 8000 || c.Lifespan != "auto" || c.LogLevel != "info" {
		t.Errorf("defaults = %+v", c)
	}
	if level != levelInfo {
		t.Errorf("level = %d", level)
	}
	if c.TimeoutKeepAlive != 5*time.Second {
		t.Errorf("keep-alive = %v", c.TimeoutKeepAlive)
	}
	if c.ReadHeaderTimeout <= 0 {
		t.Errorf("ReadHeaderTimeout must default to a positive value, got %v", c.ReadHeaderTimeout)
	}
}

func TestConfigResolveErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{"port", Config{Port: 70000}, "port"},
		{"negative port", Config{Port: -1}, "port"},
		{"log level", Config{LogLevel: "loud"}, "log level"},
		{"lifespan", Config{Lifespan: "x"}, "lifespan"},
		{"workers", Config{Workers: 2}, "workers"},
		{"negative workers", Config{Workers: -1}, "workers"},
		{"uds", Config{UDS: "/tmp/x.sock"}, "uds"},
		{"fd", Config{FD: 3}, "fd"},
		{"http2", Config{HTTP2: true}, "http2"},
		{"tls", Config{SSLCertfile: "c.pem", SSLKeyfile: "k.pem"}, "ssl"},
		{"limit concurrency", Config{LimitConcurrency: 10}, "limit"},
		{"limit max requests", Config{LimitMaxRequests: 10}, "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := tt.cfg.resolve()
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), tt.want) {
				t.Errorf("err = %v, want mention of %q", err, tt.want)
			}
		})
	}
}

func TestNewHTTPServerTimeouts(t *testing.T) {
	t.Parallel()
	c, _, _ := Config{}.resolve()
	srv := newHTTPServer(c, plainHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.IdleTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout=%v IdleTimeout=%v", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
	c, _, _ = Config{ReadHeaderTimeout: -1, TimeoutKeepAlive: 9 * time.Second}.resolve()
	srv = newHTTPServer(c, plainHandler())
	if srv.ReadHeaderTimeout != 0 || srv.IdleTimeout != 9*time.Second {
		t.Errorf("ReadHeaderTimeout=%v IdleTimeout=%v", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
}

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

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want Config
		err  string
	}{
		{name: "defaults", want: Config{}},
		{name: "flags", args: []string{"--host", "0.0.0.0", "--port", "9000", "--log-level", "debug"},
			want: Config{Host: "0.0.0.0", Port: 9000, LogLevel: "debug"}},
		{name: "equals form", args: []string{"--host=::", "--port=1"}, want: Config{Host: "::", Port: 1}},
		{name: "lifespan and timeouts", args: []string{"--lifespan", "off", "--timeout-graceful-shutdown", "30", "--timeout-keep-alive", "2"},
			want: Config{Lifespan: "off", TimeoutGracefulShutdown: 30 * time.Second, TimeoutKeepAlive: 2 * time.Second}},
		{name: "env", env: map[string]string{"UVICORN_HOST": "10.0.0.1", "UVICORN_PORT": "81", "UVICORN_LOG_LEVEL": "error"},
			want: Config{Host: "10.0.0.1", Port: 81, LogLevel: "error"}},
		{name: "flag beats env", args: []string{"--port", "82"}, env: map[string]string{"UVICORN_PORT": "81"},
			want: Config{Port: 82}},
		{name: "workers flag", args: []string{"--workers", "4"}, want: Config{Workers: 4}},
		{name: "WEB_CONCURRENCY fallback", env: map[string]string{"WEB_CONCURRENCY": "3"}, want: Config{Workers: 3}},
		{name: "UVICORN_WORKERS beats WEB_CONCURRENCY", env: map[string]string{"UVICORN_WORKERS": "2", "WEB_CONCURRENCY": "3"}, want: Config{Workers: 2}},
		{name: "help", args: []string{"--help"}, err: flag.ErrHelp.Error()},
		{name: "short help", args: []string{"-h"}, err: flag.ErrHelp.Error()},
		{name: "unknown flag", args: []string{"--nope"}, err: "nope"},
		{name: "bad port", args: []string{"--port", "abc"}, err: "port"},
		{name: "port out of range", args: []string{"--port", "65536"}, err: "port"},
		{name: "port zero", args: []string{"--port", "0"}, err: "port"},
		{name: "bad env port", env: map[string]string{"UVICORN_PORT": "x"}, err: "UVICORN_PORT"},
		{name: "bad log level", args: []string{"--log-level", "loud"}, err: "log-level"},
		{name: "bad lifespan", args: []string{"--lifespan", "x"}, err: "lifespan"},
		{name: "bad workers", args: []string{"--workers", "0"}, err: "workers"},
		{name: "positional", args: []string{"main:app"}, err: "main:app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"UVICORN_HOST", "UVICORN_PORT", "UVICORN_LOG_LEVEL", "UVICORN_WORKERS", "UVICORN_LIFESPAN",
				"UVICORN_TIMEOUT_GRACEFUL_SHUTDOWN", "UVICORN_TIMEOUT_KEEP_ALIVE", "WEB_CONCURRENCY"} {
				t.Setenv(k, "")
				os.Unsetenv(k)
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			got, err := ParseFlags(tt.args)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want mention of %q", err, tt.err)
				}
				if tt.err == flag.ErrHelp.Error() && !errors.Is(err, flag.ErrHelp) {
					t.Errorf("help must be flag.ErrHelp, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Host != tt.want.Host || got.Port != tt.want.Port || got.LogLevel != tt.want.LogLevel ||
				got.Workers != tt.want.Workers || got.Lifespan != tt.want.Lifespan ||
				got.TimeoutGracefulShutdown != tt.want.TimeoutGracefulShutdown || got.TimeoutKeepAlive != tt.want.TimeoutKeepAlive {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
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

var _ = http.StatusOK
