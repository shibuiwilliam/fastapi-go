//go:build unix

package uvicorn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// The tests of the supervisor start real processes (so none of them is parallel: they
// share the machine's clock-sensitive timing of health checks and the parent's signals, and
// each takes a second or two anyway): the test binary runs again as a
// program whose main is uvicorn.Main (see TestMain), which is what a worker is. They
// are the process-level integration tests of P8-10. Windows has no supervisor.

// workersHelperHandler is the app of the programs that these tests start.
func workersHelperHandler() http.Handler { return &workersApp{} }

type workersApp struct{}

func (*workersApp) Startup(context.Context) error {
	if os.Getenv("UVICORN_TEST_FAIL_START") == "1" {
		return errors.New("the app cannot start")
	}
	return nil
}

func (*workersApp) Shutdown(context.Context) error { return nil }

func (*workersApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/pid":
		fmt.Fprint(w, os.Getpid())
	case "/ppid":
		fmt.Fprint(w, os.Getppid())
	case "/exit":
		code, _ := strconv.Atoi(r.URL.Query().Get("code"))
		os.Exit(code)
	case "/fds":
		// The descriptors from 3 up that are open, and whether each is close-on-exec.
		out := map[string]bool{}
		for fd := 3; fd < 256; fd++ {
			flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
			if errno != 0 {
				continue
			}
			out[strconv.Itoa(fd)] = flags&syscall.FD_CLOEXEC != 0
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/env":
		fmt.Fprint(w, os.Getenv(workerEnvVar))
	default:
		fmt.Fprint(w, "ok")
	}
}

// supervised is a program (the supervisor and its workers) started by a test.
type supervised struct {
	t    *testing.T
	cmd  *exec.Cmd
	logs *syncBuf
	addr string
	url  string
	w    *waiter
	exe  string // the program to run; "" is this test binary
	// helper is the value of helperEnv that the program gets; "" is helperWorkers.
	helper string
}

// startSupervisor starts the supervisor with --workers n and the extra arguments on a
// free port, and waits until n workers are serving. env is added to the environment
// (KEY=VALUE).
func startSupervisor(t *testing.T, n int, env []string, args ...string) *supervised {
	t.Helper()
	host, port := freeAddr(t)
	s := &supervised{t: t, logs: &syncBuf{}, addr: net.JoinHostPort(host, port)}
	s.url = "http://" + s.addr
	full := append([]string{"--host", host, "--port", port, "--workers", strconv.Itoa(n)}, args...)
	s.start(env, full)
	s.waitCount("Application startup complete.", n)
	return s
}

func (s *supervised) start(env, args []string) {
	s.t.Helper()
	exe := s.exe
	if exe == "" {
		exe = os.Args[0]
	}
	s.cmd = exec.Command(exe, args...)
	helper := s.helper
	if helper == "" {
		helper = helperWorkers
	}
	s.cmd.Env = append(append(os.Environ(), helperEnv+"="+helper), env...)
	s.cmd.Stderr = s.logs
	if err := s.cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	s.w = waiterOf(s.cmd)
	s.t.Cleanup(func() {
		// Whatever the test left running goes: the workers that are still alive are the
		// ones that the logs name.
		select {
		case <-s.w.done:
		default:
			_ = s.cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-s.w.done:
			case <-time.After(10 * time.Second):
				_ = s.cmd.Process.Kill()
				<-s.w.done
			}
		}
		for _, pid := range s.loggedPIDs() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
}

var startedPID = regexp.MustCompile(`Started server process \[(\d+)\]`)

// loggedPIDs are the pids of every worker that logged that it started.
func (s *supervised) loggedPIDs() []int {
	var out []int
	for _, m := range startedPID.FindAllStringSubmatch(s.logs.String(), -1) {
		pid, _ := strconv.Atoi(m[1])
		out = append(out, pid)
	}
	return out
}

func (s *supervised) waitCount(substr string, n int) {
	s.t.Helper()
	eventually(s.t, 20*time.Second, fmt.Sprintf("%d x %q in the log", n, substr), func() bool {
		return strings.Count(s.logs.String(), substr) >= n
	}, s.logs)
}

func eventually(t *testing.T, d time.Duration, what string, cond func() bool, logs *syncBuf) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			l := ""
			if logs != nil {
				l = "\nlog:\n" + logs.String()
			}
			t.Fatalf("timed out waiting for %s%s", what, l)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

var workerClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}

// get fetches path from a worker (any of them).
func (s *supervised) get(path string) (string, error) {
	resp, err := workerClient.Get(s.url + path)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// pids asks until it has heard from n different workers, and returns their pids.
func (s *supervised) pids(n int) []int {
	s.t.Helper()
	seen := map[int]bool{}
	deadline := time.Now().Add(20 * time.Second)
	for len(seen) < n {
		if time.Now().After(deadline) {
			s.t.Fatalf("heard from %d workers, want %d: %v\nlog:\n%s", len(seen), n, seen, s.logs.String())
		}
		body, err := s.get("/pid")
		if err != nil {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		pid, _ := strconv.Atoi(body)
		seen[pid] = true
	}
	out := make([]int, 0, len(seen))
	for pid := range seen {
		out = append(out, pid)
	}
	slices.Sort(out)
	return out
}

// workersNow is the pids that the workers serving at the moment have, found by asking
// until n have answered and no more than n exist.
func (s *supervised) workersNow(n int) []int { return s.pids(n) }

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func (s *supervised) stop(sig syscall.Signal) error {
	s.t.Helper()
	if err := s.cmd.Process.Signal(sig); err != nil {
		s.t.Fatal(err)
	}
	return s.waitExit(20 * time.Second)
}

func (s *supervised) waitExit(d time.Duration) error {
	s.t.Helper()
	select {
	case <-s.w.done:
		return s.w.err
	case <-time.After(d):
		s.t.Fatalf("the supervisor did not exit within %v\nlog:\n%s", d, s.logs.String())
		return nil
	}
}

func exitStatus(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -2
}

// All workers share the sockets that the supervisor bound; a SIGTERM to the supervisor
// stops them all, gracefully, and none is left (no orphan, no zombie).
func TestSupervisorServesFromEveryWorkerAndStopsThemAll(t *testing.T) {
	s := startSupervisor(t, 3, nil)
	pids := s.pids(3)
	if slices.Contains(pids, s.cmd.Process.Pid) {
		t.Errorf("the supervisor served a request: %v", pids)
	}
	logs := s.logs.String()
	if strings.Count(logs, "Uvicorn running on http://"+s.addr) != 1 {
		t.Errorf("the address is logged once, by the supervisor:\n%s", logs)
	}
	if !strings.Contains(logs, fmt.Sprintf("Started parent process [%d]", s.cmd.Process.Pid)) {
		t.Errorf("no parent line:\n%s", logs)
	}
	// The workers' parent is the supervisor.
	if body, _ := s.get("/ppid"); body != strconv.Itoa(s.cmd.Process.Pid) {
		t.Errorf("ppid = %q, want %d", body, s.cmd.Process.Pid)
	}

	if err := s.stop(syscall.SIGTERM); err != nil {
		t.Errorf("exit: %v", err) // a supervisor that is stopped by a signal exits 0 (uvicorn)
	}
	logs = s.logs.String()
	for _, want := range []string{"Received SIGTERM, exiting.", "Terminated child process [", "Waiting for child process [",
		fmt.Sprintf("Stopping parent process [%d]", s.cmd.Process.Pid), "Finished server process ["} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	for _, pid := range pids {
		if alive(pid) { // a zombie answers signal 0 as well: this also tells that it was waited for
			t.Errorf("worker %d is still there", pid)
		}
	}
}

func TestSupervisorStopsOnSIGINT(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	pids := s.pids(2)
	if err := s.stop(syscall.SIGINT); err != nil {
		t.Errorf("exit: %v", err)
	}
	if !strings.Contains(s.logs.String(), "Received SIGINT, exiting.") {
		t.Errorf("log:\n%s", s.logs.String())
	}
	for _, pid := range pids {
		if alive(pid) {
			t.Errorf("worker %d is still there", pid)
		}
	}
}

// A worker that dies is replaced (uvicorn: keep_subprocess_alive), and the dead one is
// reaped, not left as a zombie.
func TestSupervisorReplacesAWorkerThatDied(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	old := s.pids(2)
	victim := old[0]
	if err := syscall.Kill(victim, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	s.waitCount(fmt.Sprintf("Child process [%d] died", victim), 1)
	s.waitCount("Application startup complete.", 3)
	now := s.pids(2)
	if slices.Contains(now, victim) {
		t.Errorf("the dead worker still answers: %v", now)
	}
	if !slices.Contains(now, old[1]) {
		t.Errorf("the other worker was replaced as well: %v -> %v", old, now)
	}
	eventually(t, 5*time.Second, "the dead worker to be reaped", func() bool { return !alive(victim) }, s.logs)
}

// A worker that exits with 0 (--limit-max-requests does) is started again.
func TestSupervisorRestartsAWorkerThatExitedCleanly(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	old := s.pids(2)
	_, _ = s.get("/exit?code=0")
	eventually(t, 10*time.Second, "a worker to be reported dead", func() bool {
		return strings.Contains(s.logs.String(), "] died")
	}, s.logs)
	s.waitCount("Application startup complete.", 3)
	now := s.pids(2)
	if slices.Equal(old, now) {
		t.Errorf("no worker was replaced: %v", now)
	}
}

// A worker that exits with 3 failed to start: the app, the TLS files or the bind are
// wrong and would be on every restart, so the supervisor stops, with that code.
func TestSupervisorStopsWhenAWorkerFailsToStart(t *testing.T) {
	host, port := freeAddr(t)
	logs := &syncBuf{}
	s := &supervised{t: t, logs: logs}
	s.start([]string{"UVICORN_TEST_FAIL_START=1"}, []string{"--host", host, "--port", port, "--workers", "2"})
	err := s.waitExit(20 * time.Second)
	if exitStatus(err) != 3 {
		t.Errorf("exit = %v, want 3\n%s", err, logs.String())
	}
	if !strings.Contains(logs.String(), "failed to start, stopping the parent process.") {
		t.Errorf("log:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "Stopping parent process") {
		t.Errorf("the parent did not stop in order:\n%s", logs.String())
	}
}

// SIGHUP replaces the workers one at a time, each replacement serving before the old one
// is retired: requests made all the time never fail.
func TestSupervisorRollingRestartLosesNoRequest(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	old := s.pids(2)

	var (
		stop     = make(chan struct{})
		wg       sync.WaitGroup
		failures atomic.Int64
		total    atomic.Int64
		first    atomic.Value
	)
	// The load must stop on every path out of the test, a failed wait included: workers that
	// keep receiving requests would hold the graceful shutdown of the supervisor open, and
	// the cleanup that stops it would hang until the test binary times out.
	var stopOnce sync.Once
	stopLoad := func() { stopOnce.Do(func() { close(stop) }) }
	t.Cleanup(stopLoad)
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				total.Add(1)
				if _, err := s.get("/pid"); err != nil {
					failures.Add(1)
					first.CompareAndSwap(nil, err.Error())
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
	if err := s.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	s.waitCount("Application startup complete.", 4)
	eventually(t, 30*time.Second, "every worker to be replaced", func() bool {
		now := s.pids(2)
		for _, p := range now {
			if slices.Contains(old, p) {
				return false
			}
		}
		return true
	}, s.logs)
	stopLoad()
	wg.Wait()
	if n := failures.Load(); n != 0 {
		t.Errorf("%d of %d requests failed during the restart; first: %v", n, total.Load(), first.Load())
	}
	if !strings.Contains(s.logs.String(), "Received SIGHUP, restarting processes.") {
		t.Errorf("log:\n%s", s.logs.String())
	}
	for _, pid := range old {
		eventually(t, 10*time.Second, "an old worker to be gone", func() bool { return !alive(pid) }, s.logs)
	}
}

func TestSupervisorTTINAndTTOUChangeTheNumberOfWorkers(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	s.pids(2)
	if err := s.cmd.Process.Signal(syscall.SIGTTIN); err != nil {
		t.Fatal(err)
	}
	s.waitCount("Application startup complete.", 3)
	three := s.pids(3)

	gone := func(of []int) int {
		n := 0
		for _, p := range of {
			if !alive(p) {
				n++
			}
		}
		return n
	}
	for want := 1; want <= 2; want++ { // 3 -> 2 -> 1
		if err := s.cmd.Process.Signal(syscall.SIGTTOU); err != nil {
			t.Fatal(err)
		}
		eventually(t, 10*time.Second, fmt.Sprintf("%d worker(s) to be gone", want), func() bool { return gone(three) == want }, s.logs)
	}
	s.pids(1)
	// Down to one: the next SIGTTOU is refused.
	if err := s.cmd.Process.Signal(syscall.SIGTTOU); err != nil {
		t.Fatal(err)
	}
	s.waitCount("Already reached one process, cannot decrease the number of processes anymore.", 1)
	if gone(three) != 2 {
		t.Errorf("the last worker was stopped: %v", three)
	}
	s.pids(1)
	for _, want := range []string{"Received SIGTTIN, increasing the number of processes.", "Received SIGTTOU, decreasing number of processes."} {
		if !strings.Contains(s.logs.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, s.logs.String())
		}
	}
}

// The signals that uvicorn takes and ignores (QUIT, USR1, USR2, WINCH) must not stop
// the supervisor, as Go's default for SIGQUIT would.
func TestSupervisorIgnoresTheOtherSignals(t *testing.T) {
	s := startSupervisor(t, 2, nil, "--log-level", "debug")
	pids := s.pids(2)
	for _, sig := range []syscall.Signal{syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGWINCH} {
		if err := s.cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
	}
	s.waitCount("but no handler is defined for it.", 4)
	if got := s.pids(2); !slices.Equal(got, pids) {
		t.Errorf("the workers changed: %v -> %v", pids, got)
	}
}

// A worker that stops answering (here: stopped) is killed and replaced after
// --timeout-worker-healthcheck, as one that is hung is in uvicorn.
func TestSupervisorKillsAWorkerThatDoesNotAnswer(t *testing.T) {
	s := startSupervisor(t, 2, nil, "--timeout-worker-healthcheck", "1")
	old := s.pids(2)[0]
	if err := syscall.Kill(old, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	s.waitCount(fmt.Sprintf("Child process [%d] died", old), 1)
	s.waitCount("Application startup complete.", 3)
	if now := s.pids(2); slices.Contains(now, old) {
		t.Errorf("the hung worker still answers: %v", now)
	}
	eventually(t, 5*time.Second, "the hung worker to be gone", func() bool { return !alive(old) }, s.logs)
}

// The workers stop when the supervisor goes away, however it goes: the ping pipe closes.
func TestWorkersStopWhenTheSupervisorIsKilled(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	pids := s.pids(2)
	if err := s.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	for _, pid := range pids {
		eventually(t, 15*time.Second, fmt.Sprintf("orphan %d to stop", pid), func() bool { return !alive(pid) }, s.logs)
	}
	<-s.w.done
	if !strings.Contains(s.logs.String(), "Finished server process [") {
		t.Errorf("the workers did not shut down gracefully:\n%s", s.logs.String())
	}
}

// A worker has the sockets and the pipes of the supervisor and nothing else that is
// inheritable: whatever it starts must not get any descriptor. Nor does the variable of
// the protocol stay in its environment.
func TestWorkerDescriptorsAreCloseOnExecAndTheVariableIsGone(t *testing.T) {
	// A descriptor that the launcher left inheritable must not reach the workers.
	leaked, err := syscall.Dup(2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(leaked) })
	s := startSupervisor(t, 2, nil)
	if body, _ := s.get("/ppid"); body != strconv.Itoa(s.cmd.Process.Pid) {
		t.Fatalf("this is not a worker: ppid %q, supervisor %d", body, s.cmd.Process.Pid)
	}
	body, err := s.get("/fds")
	if err != nil {
		t.Fatal(err)
	}
	var fds map[string]bool
	if err := json.Unmarshal([]byte(body), &fds); err != nil {
		t.Fatal(err)
	}
	if len(fds) < 3 {
		t.Errorf("a worker has the listener, the two pipes and the runtime's descriptors, got %v", fds)
	}
	for fd, cloexec := range fds {
		if !cloexec {
			t.Errorf("descriptor %s is open without close-on-exec: a process of the app would get it (%v)", fd, fds)
		}
	}
	if env, _ := s.get("/env"); env != "" {
		t.Errorf("the worker still has %s=%q", workerEnvVar, env)
	}
}

// With a Unix socket the supervisor binds it and the workers share it; a worker that
// ends does not take the file away.
func TestSupervisorWithAUnixSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "uvw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	logs := &syncBuf{}
	s := &supervised{t: t, logs: logs}
	s.start(nil, []string{"--uds", path, "--workers", "2"})
	s.waitCount("Application startup complete.", 2)
	uds := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		},
	}}
	pid := func() string {
		resp, err := uds.Get("http://unix/pid")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	first := pid()
	pidNum, _ := strconv.Atoi(first)
	_ = syscall.Kill(pidNum, syscall.SIGKILL)
	s.waitCount("Child process ["+first+"] died", 1)
	s.waitCount("Application startup complete.", 3)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the socket file is gone after a worker ended: %v", err)
	}
	for range 10 {
		if p := pid(); p == first {
			t.Errorf("the dead worker answered")
		}
	}
	if err := s.stop(syscall.SIGTERM); err != nil {
		t.Errorf("exit: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the supervisor left the socket file behind: %v", err)
	}
}

// ---------------------------------------------------------------------------
// In-process units.

func TestWorkerEnvDropsTheParametersOfOtherProtocols(t *testing.T) {
	t.Parallel()
	got := workerEnv([]string{"A=1", workerEnvVar + "=9:9", "LISTEN_PID=5", "LISTEN_FDS=1", "LISTEN_FDNAMES=x", "B=2=3"}, 42, 2)
	want := []string{"A=1", "B=2=3", workerEnvVar + "=42:2"}
	if !slices.Equal(got, want) {
		t.Errorf("env = %q, want %q", got, want)
	}
}

// A process that has the variable but is not the child of the pid it names is not a
// worker, and must not use the descriptors 3 and up.
func TestTakeWorkerRejectsAForeignParent(t *testing.T) {
	for _, v := range []string{
		fmt.Sprintf("%d:1", os.Getppid()+1), // not our parent
		"x:1", "1", "", fmt.Sprintf("%d:0", os.Getppid()), fmt.Sprintf("%d:%d", os.Getppid(), maxWorkerListeners+1),
	} {
		t.Setenv(workerEnvVar, v)
		w, err := takeWorker()
		if w != nil || err == nil {
			t.Errorf("%q: worker %v, err %v", v, w, err)
		}
		if _, ok := os.LookupEnv(workerEnvVar); ok {
			t.Errorf("%q: the variable stays", v)
		}
	}
	os.Unsetenv(workerEnvVar)
	if w, err := takeWorker(); w != nil || err != nil {
		t.Errorf("no variable: %v, %v", w, err)
	}
}

func TestWorkerAnswersPingsWithItsStateAndNoticesTheParentGoing(t *testing.T) {
	t.Parallel()
	pingR, pingW, _ := os.Pipe()
	pongR, pongW, _ := os.Pipe()
	w := &workerLink{ping: pingR, pong: pongW, done: make(chan struct{})}
	started := make(chan struct{})
	gone := make(chan struct{})
	go w.serveHealth(started, func() { close(gone) })

	ask := func() byte {
		t.Helper()
		if _, err := pingW.Write([]byte{1}); err != nil {
			t.Fatal(err)
		}
		var b [1]byte
		_ = pongR.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.ReadFull(pongR, b[:]); err != nil {
			t.Fatal(err)
		}
		return b[0]
	}
	if got := ask(); got != 0 {
		t.Errorf("before the server started: %d", got)
	}
	close(started)
	if got := ask(); got != 1 {
		t.Errorf("after the server started: %d", got)
	}
	select {
	case <-gone:
		t.Fatal("parentGone before the parent went")
	default:
	}
	pingW.Close() // the supervisor ends
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not notice")
	}
	<-w.done
	w.ping.Close()
	w.pong.Close()
	pongR.Close()
}

// close ends serveHealth without calling parentGone (it is not the supervisor's end).
func TestWorkerLinkCloseEndsTheHealthGoroutine(t *testing.T) {
	t.Parallel()
	pingR, pingW, _ := os.Pipe()
	pongR, pongW, _ := os.Pipe()
	defer pingW.Close()
	defer pongR.Close()
	nonblock(t, pingR)
	w := &workerLink{ping: pingR, pong: pongW, done: make(chan struct{})}
	go w.serveHealth(make(chan struct{}), func() { t.Error("parentGone after close") })
	time.Sleep(20 * time.Millisecond)
	w.close()
}

func nonblock(t *testing.T, f *os.File) {
	t.Helper()
	// os.Pipe's files are pollable already; this documents that the worker relies on it.
	if err := syscall.SetNonblock(int(f.Fd()), true); err != nil {
		t.Fatal(err)
	}
}

// An answer that came too late to a ping is read and dropped by the next health check, so
// that a check never takes the state of an earlier moment for the present one.
func TestHealthDropsLateAnswers(t *testing.T) {
	t.Parallel()
	pingR, pingW, _ := os.Pipe()
	pongR, pongW, _ := os.Pipe()
	defer pingR.Close()
	defer pongW.Close()
	p := &workerProc{pingW: pingW, pongR: pongR, done: make(chan struct{})}
	defer p.closePipes()

	if _, ok := p.health(50 * time.Millisecond); ok {
		t.Fatal("answered by nobody")
	}
	if p.outstanding != 1 {
		t.Fatalf("outstanding = %d", p.outstanding)
	}
	// The worker catches up: it answers both pings, the first "not started" (0) and the
	// second "started" (1).
	go func() {
		buf := make([]byte, 2)
		_, _ = io.ReadFull(pingR, buf[:1]) // the first ping
		_, _ = pongW.Write([]byte{0})
		_, _ = io.ReadFull(pingR, buf[1:]) // the second
		_, _ = pongW.Write([]byte{1})
	}()
	started, ok := p.health(5 * time.Second)
	if !ok || !started || p.outstanding != 0 {
		t.Errorf("started=%v ok=%v outstanding=%d", started, ok, p.outstanding)
	}
}

// copyExe copies the test binary to dir/name (mode 0755) and returns the path.
func copyExe(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// A deploy replaces the executable while the supervisor runs. Respawn and SIGHUP must go
// on working: on Linux with the image that is running (/proc/self/exe), elsewhere with the
// file now at the path, and the supervisor says so.
func TestSupervisorSurvivesTheExecutableBeingReplaced(t *testing.T) {
	dir := t.TempDir()
	path := copyExe(t, dir, "app")
	host, port := freeAddr(t)
	s := &supervised{t: t, logs: &syncBuf{}, addr: net.JoinHostPort(host, port), exe: path}
	s.url = "http://" + s.addr
	s.start(nil, []string{"--host", host, "--port", port, "--workers", "2"})
	s.waitCount("Application startup complete.", 2)
	old := s.pids(2)

	// The deploy: a new file renamed over the old one (a new inode), and the old path
	// removed first on Linux, where a deleted executable is what os.Executable trips on.
	fresh := copyExe(t, dir, "app.new")
	if runtime.GOOS == "linux" {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(fresh, path); err != nil {
		t.Fatal(err)
	}

	if err := syscall.Kill(old[0], syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	s.waitCount("Application startup complete.", 3)
	if err := s.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	s.waitCount("Application startup complete.", 5)
	eventually(t, 30*time.Second, "every worker to be replaced", func() bool {
		for _, p := range s.pids(2) {
			if slices.Contains(old, p) {
				return false
			}
		}
		return true
	}, s.logs)
	warned := strings.Contains(s.logs.String(), "has been replaced since the supervisor started")
	if runtime.GOOS == "linux" && warned {
		t.Errorf("a warning on Linux, where the supervisor's own image is run:\n%s", s.logs.String())
	}
	if runtime.GOOS != "linux" && !warned {
		t.Errorf("no warning that the executable was replaced:\n%s", s.logs.String())
	}
	if strings.Contains(s.logs.String(), "Could not start a worker") {
		t.Errorf("a worker could not be started:\n%s", s.logs.String())
	}
}

// A worker that is stopped (SIGSTOP) cannot act on SIGTERM; the supervisor continues it
// and the shutdown does not wait for the kill limit.
func TestSupervisorStopsAStoppedWorker(t *testing.T) {
	s := startSupervisor(t, 2, nil)
	pids := s.pids(2)
	if err := syscall.Kill(pids[0], syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := s.stop(syscall.SIGTERM); err != nil {
		t.Errorf("exit: %v", err)
	}
	// The limit is 35 s; a worker that was continued stops within moments.
	if d := time.Since(start); d > 12*time.Second {
		t.Errorf("the shutdown took %v", d)
	}
	for _, pid := range pids {
		if alive(pid) {
			t.Errorf("worker %d is still there", pid)
		}
	}
}
