package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startServe starts Run(h, cfg) without a Listener (the server binds the
// socket itself), waits for the "running on" line and returns the run and
// what follows "Uvicorn running on " in the log.
func startServe(t *testing.T, cfg Config) (*running, string) {
	t.Helper()
	r := &running{
		t:    t,
		sigs: make(chan os.Signal, 4),
		logs: &syncBuf{},
		done: make(chan error, 1),
	}
	cfg.Signals = r.sigs
	cfg.LogWriter = r.logs
	go func() { r.done <- Run(plainHandler(), cfg) }()
	t.Cleanup(func() {
		select {
		case <-r.done:
		default:
			r.sigs <- os.Interrupt
			r.sigs <- os.Interrupt
			select {
			case <-r.done:
			case <-time.After(5 * time.Second):
			}
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if m := runningRE.FindStringSubmatch(r.logs.String()); m != nil {
			return r, m[1]
		}
		select {
		case err := <-r.done:
			r.done <- err
			t.Fatalf("Run returned before serving (err=%v); log:\n%s", err, r.logs.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the server; log:\n%s", r.logs.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var runningRE = regexp.MustCompile(`Uvicorn running on (.*) \(Press CTRL\+C to quit\)`)

func (r *running) stop() {
	r.t.Helper()
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		r.t.Fatalf("Run: %v", err)
	}
}

func TestRunEphemeralPort(t *testing.T) {
	r, what := startServe(t, Config{EphemeralPort: true})
	m := regexp.MustCompile(`^http://127\.0\.0\.1:(\d+)$`).FindStringSubmatch(what)
	if m == nil {
		t.Fatalf("log says %q", what)
	}
	if port, _ := strconv.Atoi(m[1]); port == 0 || port == 8000 {
		t.Errorf("port %d is not the ephemeral one that was chosen", port)
	}
	if code, body := get(t, "http://127.0.0.1:"+m[1]+"/"); code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	r.stop()
	// The listener is closed once Run has returned.
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+m[1], time.Second); err == nil {
		c.Close()
		t.Error("the port still accepts connections after shutdown")
	}
}

func TestRunIPv4OnlyForIPv4Host(t *testing.T) {
	if !hasIPv6(t) {
		t.Skip("no IPv6 loopback")
	}
	// uvicorn binds an AF_INET socket for a host without ":", so an IPv4
	// wildcard must not answer on IPv6 even though Go's "tcp" would be dual-stack.
	r, what := startServe(t, Config{Host: "0.0.0.0", EphemeralPort: true})
	_, port, err := net.SplitHostPort(strings.TrimPrefix(what, "http://"))
	if err != nil || !strings.HasPrefix(what, "http://0.0.0.0:") {
		t.Fatalf("log says %q", what)
	}
	if code, _ := get(t, "http://127.0.0.1:"+port+"/"); code != 200 {
		t.Errorf("IPv4: status %d", code)
	}
	if c, err := net.DialTimeout("tcp", "[::1]:"+port, time.Second); err == nil {
		c.Close()
		t.Error("an IPv4 host must not serve IPv6")
	}
	r.stop()
}

func hasIPv6(t *testing.T) bool {
	t.Helper()
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

func TestRunIPv6Loopback(t *testing.T) {
	if !hasIPv6(t) {
		t.Skip("no IPv6 loopback")
	}
	r, what := startServe(t, Config{Host: "::1", EphemeralPort: true})
	m := regexp.MustCompile(`^http://\[::1\]:(\d+)$`).FindStringSubmatch(what)
	if m == nil {
		t.Fatalf("log says %q, want http://[::1]:PORT", what)
	}
	if code, body := get(t, "http://[::1]:"+m[1]+"/"); code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	r.stop()
}

func TestRunIPv6HostInBrackets(t *testing.T) {
	if !hasIPv6(t) {
		t.Skip("no IPv6 loopback")
	}
	r, what := startServe(t, Config{Host: "[::1]", EphemeralPort: true})
	if !strings.HasPrefix(what, "http://[::1]:") {
		t.Fatalf("log says %q", what)
	}
	r.stop()
}

func TestRunIPv6WildcardIsDualStack(t *testing.T) {
	if !hasIPv6(t) {
		t.Skip("no IPv6 loopback")
	}
	r, what := startServe(t, Config{Host: "::", EphemeralPort: true})
	m := regexp.MustCompile(`^http://\[::\]:(\d+)$`).FindStringSubmatch(what)
	if m == nil {
		t.Fatalf("log says %q, want http://[::]:PORT", what)
	}
	if code, _ := get(t, "http://[::1]:"+m[1]+"/"); code != 200 {
		t.Errorf("IPv6: status %d", code)
	}
	// Like uvicorn (AF_INET6 with the OS default for IPV6_V6ONLY) the socket
	// takes IPv4 too where the OS makes it dual-stack; Linux with
	// net.ipv6.bindv6only=1 does not, so that half is informational.
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+m[1], time.Second); err != nil {
		t.Logf("IPv4 on a '::' socket is refused (IPV6_V6ONLY is on): %v", err)
	} else {
		c.Close()
	}
	r.stop()
}

func TestRunBacklog(t *testing.T) {
	for _, backlog := range []int{1, 128, 100000} {
		t.Run(strconv.Itoa(backlog), func(t *testing.T) {
			r, _ := startServe(t, Config{EphemeralPort: true, Backlog: backlog})
			if !strings.Contains(r.logs.String(), "Uvicorn running on") {
				t.Fatal("not running")
			}
			r.stop()
		})
	}
}

func TestSetBacklogOnListeners(t *testing.T) {
	ln := mustListen(t)
	for _, n := range []int{1, 2048, math.MaxInt} { // MaxInt is clamped, not an error
		if err := setBacklog(ln, n); err != nil {
			t.Errorf("setBacklog(%d): %v", n, err)
		}
	}
	// The listener still accepts.
	go func() {
		if c, err := net.Dial("tcp", ln.Addr().String()); err == nil {
			c.Close()
		}
	}()
	ln.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
	c, err := ln.Accept()
	if err != nil {
		t.Fatalf("Accept after setBacklog: %v", err)
	}
	c.Close()
}

func TestListenNetwork(t *testing.T) {
	t.Parallel()
	tests := []struct {
		host        string
		port        int
		network, ad string
	}{
		{"127.0.0.1", 8000, "tcp4", "127.0.0.1:8000"},
		{"0.0.0.0", 0, "tcp4", "0.0.0.0:0"},
		{"::1", 8000, "tcp", "[::1]:8000"},
		{"[::1]", 8000, "tcp", "[::1]:8000"},
		{"::", 80, "tcp", "[::]:80"},
		{"fe80::1%lo0", 80, "tcp", "[fe80::1%lo0]:80"},
		{"localhost", 8000, "tcp", "localhost:8000"},
		{"example.internal", 1, "tcp", "example.internal:1"},
	}
	for _, tt := range tests {
		network, addr := listenNetwork(tt.host, tt.port)
		if network != tt.network || addr != tt.ad {
			t.Errorf("listenNetwork(%q, %d) = %q, %q; want %q, %q", tt.host, tt.port, network, addr, tt.network, tt.ad)
		}
	}
}

func TestPySockName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		addr net.Addr
		want string
	}{
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8000}, "('127.0.0.1', 8000)"},
		{&net.TCPAddr{IP: net.ParseIP("::1"), Port: 80}, "('::1', 80, 0, 0)"},
		{&net.TCPAddr{IP: net.ParseIP("0.0.0.0"), Port: 80}, "('0.0.0.0', 80)"},
		{&net.UnixAddr{Name: "/run/app.sock", Net: "unix"}, "/run/app.sock"},
		{&net.UnixAddr{Name: "", Net: "unix"}, ""},
	}
	for _, tt := range tests {
		if got := pySockName(tt.addr); got != tt.want {
			t.Errorf("pySockName(%v) = %q, want %q", tt.addr, got, tt.want)
		}
	}
}

func TestSystemdParse(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	tests := []struct {
		name  string
		env   map[string]string
		pid   int
		n     int
		names []string
		err   string
	}{
		{"one socket", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "1"}, 42, 1, nil, ""},
		{"three with names", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "3", "LISTEN_FDNAMES": "http:https:admin"}, 42, 3, []string{"http", "https", "admin"}, ""},
		{"not activated", map[string]string{}, 42, 0, nil, "LISTEN_PID"},
		{"pid of another process", map[string]string{"LISTEN_PID": "7", "LISTEN_FDS": "1"}, 42, 0, nil, "not for this process"},
		{"pid not a number", map[string]string{"LISTEN_PID": "x", "LISTEN_FDS": "1"}, 42, 0, nil, "LISTEN_PID"},
		{"no fds variable", map[string]string{"LISTEN_PID": "42"}, 42, 0, nil, "LISTEN_FDS"},
		{"zero sockets", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "0"}, 42, 0, nil, "no sockets"},
		{"negative", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "-1"}, 42, 0, nil, "LISTEN_FDS"},
		{"huge", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "99999999999"}, 42, 0, nil, "LISTEN_FDS"},
		{"names mismatch", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "2", "LISTEN_FDNAMES": "a"}, 42, 0, nil, "LISTEN_FDNAMES"},
		{"empty names ignored", map[string]string{"LISTEN_PID": "42", "LISTEN_FDS": "1", "LISTEN_FDNAMES": ""}, 42, 1, nil, ""},
		{"spaces tolerated", map[string]string{"LISTEN_PID": " 42 ", "LISTEN_FDS": " 1"}, 42, 1, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n, names, err := parseListenFDs(env(tt.env), tt.pid)
			switch {
			case tt.err != "":
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.err)
				}
			case err != nil:
				t.Fatal(err)
			case n != tt.n || fmt.Sprint(names) != fmt.Sprint(tt.names):
				t.Errorf("got %d %v, want %d %v", n, names, tt.n, tt.names)
			}
		})
	}
}

func FuzzParseListenFDs(f *testing.F) {
	for _, s := range [][4]string{
		{"42", "1", "", "42"},
		{"42", "3", "a:b:c", "42"},
		{"42", "2", "a", "42"},
		{"", "", "", "1"},
		{"1", "99999999999999999999", "", "1"},
		{"1", "-5", ":::", "1"},
		{"1", "0x10", "\x00", "1"},
	} {
		f.Add(s[0], s[1], s[2], s[3])
	}
	f.Fuzz(func(t *testing.T, pid, fds, names, mypid string) {
		me, _ := strconv.Atoi(mypid)
		env := map[string]string{"LISTEN_PID": pid, "LISTEN_FDS": fds, "LISTEN_FDNAMES": names}
		n, got, err := parseListenFDs(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, me)
		if err != nil {
			if n != 0 || got != nil {
				t.Fatalf("error with results: %d %v %v", n, got, err)
			}
			return
		}
		if n < 1 || n > maxListenFDs {
			t.Fatalf("n = %d out of range", n)
		}
		if got != nil && len(got) != n {
			t.Fatalf("%d names for %d sockets", len(got), n)
		}
	})
}

func TestValidateSystemdExclusive(t *testing.T) {
	t.Parallel()
	for _, c := range []Config{
		{SystemdActivation: true, UDS: "/tmp/x"},
		{SystemdActivation: true, FD: intp(3)},
	} {
		var ce *ConfigError
		if err := c.Validate(); !errors.As(err, &ce) || !strings.Contains(ce.Msg, "SystemdActivation") {
			t.Errorf("Validate(%+v) = %v", c, err)
		}
	}
	if err := (Config{SystemdActivation: true, Host: "0.0.0.0", Port: 80}).Validate(); err != nil {
		t.Errorf("host and port are ignored, not an error: %v", err)
	}
	if err := DefaultConfig().Validate(); err != nil {
		t.Error(err)
	}
}

func TestSystemdFDsNotSupportedWithoutEnv(t *testing.T) {
	// Not under systemd: Run fails to start with exit code 3 and a clear message.
	logs := &syncBuf{}
	err := Run(plainHandler(), Config{SystemdActivation: true, LogWriter: logs, Signals: make(chan os.Signal)})
	if c := exitCode(t, err); c != 3 {
		t.Fatalf("code = %d (%v)", c, err)
	}
	if !strings.Contains(logs.String(), "LISTEN_PID") {
		t.Errorf("log lacks the reason:\n%s", logs.String())
	}
}

func TestServerServeWithContextClosesListener(t *testing.T) {
	r := context.Background()
	ctx, cancel := context.WithCancel(r)
	logs := &syncBuf{}
	s := NewServer(plainHandler(), Config{EphemeralPort: true, LogWriter: logs})
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	logs.waitFor(t, "Uvicorn running on")
	m := runningRE.FindStringSubmatch(logs.String())
	addr := strings.TrimPrefix(m[1], "http://")
	if code, _ := get(t, "http://"+addr+"/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Error("the listener is still open after Serve returned")
	}
}
