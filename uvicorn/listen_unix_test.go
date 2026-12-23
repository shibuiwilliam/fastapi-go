//go:build unix

package uvicorn

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// shortTempDir returns a directory whose path is short enough for a socket
// address (sun_path is 104 bytes on macOS, 108 on Linux; t.TempDir() embeds the
// test name and can exceed that).
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "uv")
	if err != nil {
		dir, err = os.MkdirTemp("", "uv")
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// getUnix issues GET /path over the Unix socket at sock.
func getUnix(t *testing.T, sock, path string) (int, string) {
	t.Helper()
	c := &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
	resp, err := c.Get("http://unix" + path)
	if err != nil {
		t.Fatalf("GET over %s: %v", sock, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// dupListenerFD returns a new file descriptor for the socket of ln.
func dupListenerFD(t *testing.T, ln net.Listener) int {
	t.Helper()
	sc, err := ln.(syscall.Conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	fd := -1
	var derr error
	if err := sc.Control(func(f uintptr) { fd, derr = syscall.Dup(int(f)) }); err != nil || derr != nil {
		t.Fatalf("dup: %v %v", err, derr)
	}
	syscall.CloseOnExec(fd)
	return fd
}

func fdIsOpen(fd int) bool {
	_, err := syscall.Getsockname(fd)
	return !errors.Is(err, syscall.EBADF)
}

func TestRunUDS(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), "app.sock")
	r, what := startServe(t, Config{UDS: sock})
	if what != "unix socket "+sock {
		t.Fatalf("log says %q", what)
	}
	if code, body := getUnix(t, sock, "/"); code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	st, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0o666 {
		t.Errorf("mode = %v, want a socket with 0666 (uvicorn chmods it)", st.Mode())
	}
	r.stop()
	if _, err := os.Lstat(sock); !os.IsNotExist(err) {
		t.Errorf("the socket file must be removed on exit: %v", err)
	}
}

func TestRunUDSModeIgnoresUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	sock := filepath.Join(shortTempDir(t), "app.sock")
	r, _ := startServe(t, Config{UDS: sock})
	st, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o666 {
		t.Errorf("perm = %v, want 0666 whatever the umask", st.Mode().Perm())
	}
	r.stop()
}

func TestRunUDSReplacesStaleSocketAndKeepsItsMode(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), "app.sock")
	stale, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	stale.Close() // leaves the file behind, as a crashed server does
	if err := os.Chmod(sock, 0o600); err != nil {
		t.Fatal(err)
	}
	r, _ := startServe(t, Config{UDS: sock})
	if code, _ := getUnix(t, sock, "/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	// uvicorn: "In single-process mode an existing file's mode is preserved".
	if st, err := os.Stat(sock); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v; want 0600", st.Mode(), err)
	}
	r.stop()
	if _, err := os.Lstat(sock); !os.IsNotExist(err) {
		t.Errorf("not removed on exit: %v", err)
	}
}

func TestRunUDSStartupFailures(t *testing.T) {
	dir := shortTempDir(t)
	regular := filepath.Join(dir, "file")
	if err := os.WriteFile(regular, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, path string
	}{
		{"a regular file is not replaced", regular},
		{"missing directory", filepath.Join(dir, "nope", "app.sock")},
		{"path too long", filepath.Join(dir, strings.Repeat("x", 200))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &lifecycleHandler{}
			logs := &syncBuf{}
			err := Run(h, Config{UDS: tt.path, LogWriter: logs, Signals: make(chan os.Signal)})
			if c := exitCode(t, err); c != 3 {
				t.Fatalf("code = %d (%v)", c, err)
			}
			if !strings.Contains(logs.String(), "ERROR:") || strings.Contains(logs.String(), "Uvicorn running on") {
				t.Errorf("log:\n%s", logs.String())
			}
			// As for a bind failure of host and port, the lifespan is shut down.
			if got := h.Events(); len(got) != 2 || got[1] != "shutdown" {
				t.Errorf("events = %v", got)
			}
		})
	}
	if b, err := os.ReadFile(regular); err != nil || string(b) != "keep" {
		t.Errorf("the regular file was touched: %q %v", b, err)
	}
}

func TestRunUDSWinsOverHostAndPort(t *testing.T) {
	busy := mustListen(t)
	_, port, _ := net.SplitHostPort(busy.Addr().String())
	sock := filepath.Join(shortTempDir(t), "app.sock")
	n, _ := strconv.Atoi(port)
	r, what := startServe(t, Config{UDS: sock, Host: "127.0.0.1", Port: n})
	if what != "unix socket "+sock {
		t.Fatalf("log says %q", what)
	}
	r.stop()
}

func TestRunUDSLog(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), "app.sock")
	r, _ := startServe(t, Config{UDS: sock})
	r.stop()
	golden(t, "listen_uds.golden.log", strings.ReplaceAll(normalizeLog(r.logs.String(), ""), sock, "UDS_PATH"))
}

func TestRunFDTCP(t *testing.T) {
	ln := mustListen(t)
	addr := ln.Addr().String()
	fd := dupListenerFD(t, ln)
	ln.Close() // the dup keeps the socket alive
	r, what := startServe(t, Config{FD: &fd})
	_, port, _ := net.SplitHostPort(addr)
	if want := "socket ('127.0.0.1', " + port + ")"; what != want {
		t.Fatalf("log says %q, want %q", what, want)
	}
	if code, body := get(t, "http://"+addr+"/"); code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	r.stop()
	if fdIsOpen(fd) {
		t.Error("the descriptor that was passed must be closed (dup and close)")
	}
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Error("the socket still accepts after shutdown")
	}
}

func TestRunFDWinsOverUDSAndHost(t *testing.T) {
	ln := mustListen(t)
	addr := ln.Addr().String()
	fd := dupListenerFD(t, ln)
	ln.Close()
	r, what := startServe(t, Config{FD: &fd, UDS: "/nonexistent/dir/x.sock", Host: "127.0.0.1", Port: 1})
	if !strings.HasPrefix(what, "socket ") {
		t.Fatalf("log says %q", what)
	}
	if code, _ := get(t, "http://"+addr+"/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	r.stop()
}

func TestRunFDUnixSocketNotYetListening(t *testing.T) {
	// asyncio's create_server(sock=) calls listen(backlog) itself, so a socket
	// that is bound but not listening works, and so does ours.
	sock := filepath.Join(shortTempDir(t), "fd.sock")
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: sock}); err != nil {
		syscall.Close(fd)
		t.Fatal(err)
	}
	r, what := startServe(t, Config{FD: &fd})
	if what != "socket "+sock {
		t.Fatalf("log says %q", what)
	}
	if code, body := getUnix(t, sock, "/"); code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	r.stop()
	// Only --uds removes its file; a socket that was passed in is the caller's.
	if _, err := os.Lstat(sock); err != nil {
		t.Errorf("the socket file of an inherited descriptor must stay: %v", err)
	}
}

func TestRunFDInvalid(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	notSocket, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	syscall.CloseOnExec(notSocket)
	closed, err := syscall.Dup(notSocket)
	if err != nil {
		t.Fatal(err)
	}
	syscall.Close(closed)

	for name, fd := range map[string]int{"not a socket": notSocket, "closed": closed} {
		t.Run(name, func(t *testing.T) {
			h := &lifecycleHandler{}
			logs := &syncBuf{}
			err := Run(h, Config{FD: &fd, LogWriter: logs, Signals: make(chan os.Signal)})
			if c := exitCode(t, err); c != 3 {
				t.Fatalf("code = %d (%v)", c, err)
			}
			if !strings.Contains(logs.String(), "ERROR:") {
				t.Errorf("log:\n%s", logs.String())
			}
		})
	}
}

func TestAdoptFDKeepsStandardDescriptors(t *testing.T) {
	ln := mustListen(t)
	fd := dupListenerFD(t, ln)
	defer syscall.Close(fd)
	got, err := adoptFD(fd, 16, false)
	if err != nil {
		t.Fatal(err)
	}
	got.Close()
	if !fdIsOpen(fd) {
		t.Error("with closeOriginal=false the descriptor must stay open (fds 0-2 under supervisord)")
	}
	// And the default closes it.
	fd2 := dupListenerFD(t, ln)
	got, err = adoptFD(fd2, 16, true)
	if err != nil {
		syscall.Close(fd2)
		t.Fatal(err)
	}
	got.Close()
	if fdIsOpen(fd2) {
		t.Error("closeOriginal=true must close the descriptor")
	}
}

func TestRunFDLog(t *testing.T) {
	ln := mustListen(t)
	addr := ln.Addr().String()
	fd := dupListenerFD(t, ln)
	ln.Close()
	r, _ := startServe(t, Config{FD: &fd})
	r.stop()
	_, port, _ := net.SplitHostPort(addr)
	golden(t, "listen_fd.golden.log", strings.ReplaceAll(normalizeLog(r.logs.String(), ""), port, "PORT"))
}

// fakeSystemd is a socket-activation environment for the current process.
type fakeSystemd struct {
	vars  map[string]string
	unset []string
}

func (f *fakeSystemd) env(firstFD int) *listenEnv {
	return &listenEnv{
		lookup:  func(k string) (string, bool) { v, ok := f.vars[k]; return v, ok },
		unset:   func(k string) { f.unset = append(f.unset, k); delete(f.vars, k) },
		pid:     os.Getpid(),
		firstFD: firstFD,
	}
}

func TestServeSystemdActivation(t *testing.T) {
	ln := mustListen(t)
	addr := ln.Addr().String()
	fd := dupListenerFD(t, ln)
	ln.Close()
	sd := &fakeSystemd{vars: map[string]string{
		"LISTEN_PID": strconv.Itoa(os.Getpid()), "LISTEN_FDS": "1", "LISTEN_FDNAMES": "http",
	}}
	logs := &syncBuf{}
	s := NewServer(plainHandler(), Config{SystemdActivation: true, Host: "10.9.9.9", Port: 1, LogWriter: logs})
	s.lenv = sd.env(fd)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	logs.waitFor(t, "Uvicorn running on http://"+addr+" (Press CTRL+C to quit)")
	if code, body := get(t, "http://"+addr+"/"); code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// sd_listen_fds(unset_environment=1): children must not inherit the variables.
	if got := strings.Join(sd.unset, ","); got != "LISTEN_PID,LISTEN_FDS,LISTEN_FDNAMES" {
		t.Errorf("unset = %q", got)
	}
	if fdIsOpen(fd) {
		t.Error("the inherited descriptor must be closed after it was adopted")
	}
}

func TestServeSystemdUnixSocket(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), "sd.sock")
	ul, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ul.(*net.UnixListener).SetUnlinkOnClose(false)
	fd := dupListenerFD(t, ul)
	ul.Close()
	sd := &fakeSystemd{vars: map[string]string{"LISTEN_PID": strconv.Itoa(os.Getpid()), "LISTEN_FDS": "1"}}
	logs := &syncBuf{}
	s := NewServer(plainHandler(), Config{SystemdActivation: true, LogWriter: logs})
	s.lenv = sd.env(fd)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	logs.waitFor(t, "Uvicorn running on unix socket "+sock+" (Press CTRL+C to quit)")
	if code, _ := getUnix(t, sock, "/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestServeSystemdSeveralSocketsIsAnError(t *testing.T) {
	sd := &fakeSystemd{vars: map[string]string{"LISTEN_PID": strconv.Itoa(os.Getpid()), "LISTEN_FDS": "2"}}
	logs := &syncBuf{}
	s := NewServer(plainHandler(), Config{SystemdActivation: true, LogWriter: logs})
	s.lenv = sd.env(1 << 20) // never touched
	err := s.Serve(context.Background())
	if c := exitCode(t, err); c != 3 {
		t.Fatalf("code = %d (%v)", c, err)
	}
	if !regexp.MustCompile(`exactly one`).MatchString(logs.String()) {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestListenUnixSocketNeverFollowsASymlink(t *testing.T) {
	dir := shortTempDir(t)
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "app.sock")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if ln, err := listenUnixSocket(link); err == nil {
		ln.Close()
		t.Fatal("a symlink is not a stale socket: the bind must fail")
	}
	if st, err := os.Stat(target); err != nil || st.Mode().Perm() != 0o640 {
		t.Errorf("the target of the link was changed: %v, %v", st, err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link was removed: %v", err)
	}
}

func TestAdoptSystemdUnsetsTheEnvironmentWhateverTheOutcome(t *testing.T) {
	sd := &fakeSystemd{vars: map[string]string{
		"LISTEN_PID": strconv.Itoa(os.Getpid() + 1), "LISTEN_FDS": "1",
	}}
	if _, err := adoptSystemd(sd.env(3)); err == nil {
		t.Fatal("a LISTEN_PID that is not ours must be an error")
	}
	if got := strings.Join(sd.unset, ","); got != "LISTEN_PID,LISTEN_FDS,LISTEN_FDNAMES" || len(sd.vars) != 0 {
		t.Errorf("unset = %q, left = %v", got, sd.vars)
	}
}
