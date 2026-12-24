//go:build unix

package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// The reloader (uvicorn: supervisors/basereload.py). Its decisions are tested on fake
// workers; the process-level tests start real programs, as those of the supervisor do (see
// supervisor_unix_test.go), and are the integration tests of P8-11: the test binary is the
// program (see reloadHelperMain), its builder copies the test binary instead of running
// "go build", and the files that it watches are *.txt files in a temporary directory.

// ---------------------------------------------------------------------------
// Decisions, on fake workers.

func testReloader(t *testing.T, build func(ctx context.Context, out string) error) (*reloader, *supervisor, *syncBuf) {
	t.Helper()
	s, logs := testSupervisor(t)
	r := &reloader{sv: s, build: build, tmp: t.TempDir(), cur: "/initial", ctx: context.Background(), cwd: mustGetwd(t)}
	return r, s, logs
}

func TestReloadBuildsThenReplacesTheChild(t *testing.T) {
	var order []string
	r, s, logs := testReloader(t, func(_ context.Context, out string) error {
		order = append(order, "build")
		return os.WriteFile(out, []byte("binary"), 0o755)
	})
	old := fakeWorker(10, 0, 0)
	s.procs = []*workerProc{old}
	var started []string
	s.startProc = func() (*workerProc, error) {
		order = append(order, "start")
		started = append(started, r.cur)
		return fakeWorker(11, 0, 0), nil
	}
	r.reload([]string{filepath.Join(mustGetwd(t), "a", "main.go"), "/elsewhere/b.go"})

	if fmt.Sprint(order) != "[build start]" {
		t.Errorf("order = %v: the new program is built before the old one is stopped, and started after", order)
	}
	if len(started) != 1 || started[0] == "/initial" || !strings.HasPrefix(started[0], r.tmp) {
		t.Errorf("the child was started from %v, want a file built in %s", started, r.tmp)
	}
	if s.procs[0] == old || s.procs[0].pid != 11 {
		t.Errorf("procs = %v", s.procs)
	}
	got := logs.String()
	want := "StatReload detected changes in 'a/main.go', '/elsewhere/b.go'. Reloading..."
	if !strings.Contains(got, want) {
		t.Errorf("log lacks %q:\n%s", want, got)
	}
	if !strings.Contains(got, "WARNING") {
		t.Errorf("the change is logged at WARNING (uvicorn):\n%s", got)
	}
}

func TestReloadKeepsTheRunningChildWhenTheBuildFails(t *testing.T) {
	r, s, logs := testReloader(t, func(context.Context, string) error {
		return errors.New("go build failed\nmain.go:3:1: syntax error")
	})
	old := &workerProc{pid: 10, done: make(chan struct{})} // running
	s.procs = []*workerProc{old}
	s.startProc = func() (*workerProc, error) { t.Error("a child was started"); return nil, nil }
	r.reload([]string{"/x/main.go"})
	if s.procs[0] != old || r.cur != "/initial" {
		t.Errorf("the running child was replaced: %v, %s", s.procs, r.cur)
	}
	got := logs.String()
	for _, want := range []string{"Build failed", "syntax error", "keeping the running version"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
}

func TestReloadAfterAFailedStartWaitsForTheNextChange(t *testing.T) {
	r, s, logs := testReloader(t, func(_ context.Context, out string) error { return os.WriteFile(out, nil, 0o755) })
	s.procs = []*workerProc{fakeWorker(10, 0, 0)}
	s.startProc = func() (*workerProc, error) { return nil, errors.New("exec format error") }
	r.reload([]string{"/x/main.go"})
	if s.procs[0] != nil {
		t.Errorf("procs = %v, want an empty slot", s.procs)
	}
	if !strings.Contains(logs.String(), "Could not start the new program") {
		t.Errorf("log:\n%s", logs.String())
	}
	// The next change builds and starts again.
	s.startProc = func() (*workerProc, error) { return fakeWorker(12, 0, 0), nil }
	r.reload([]string{"/x/main.go"})
	if s.procs[0] == nil || s.procs[0].pid != 12 {
		t.Errorf("procs = %v", s.procs)
	}
}

func TestReloadRemovesTheBinaryOfTheChildItReplaces(t *testing.T) {
	r, s, _ := testReloader(t, func(_ context.Context, out string) error { return os.WriteFile(out, []byte("x"), 0o755) })
	s.procs = []*workerProc{fakeWorker(10, 0, 0)}
	n := 0
	s.startProc = func() (*workerProc, error) { n++; return fakeWorker(10+n, 0, 0), nil }
	r.reload([]string{"/x/a.go"})
	first := r.cur
	r.reload([]string{"/x/a.go"})
	if first == r.cur {
		t.Fatal("the same file twice")
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Errorf("the first binary is still there: %v", err)
	}
	if _, err := os.Stat(r.cur); err != nil {
		t.Errorf("the running binary is gone: %v", err)
	}
	if _, err := os.Stat("/initial"); err == nil {
		t.Error("what the reloader started from must not be removed")
	}
}

func TestReloadDoesNothingOnceTheReloaderStops(t *testing.T) {
	built := false
	r, s, _ := testReloader(t, func(context.Context, string) error { built = true; return nil })
	s.procs = []*workerProc{fakeWorker(10, 0, 0)}
	s.requestExit()
	r.reload([]string{"/x/a.go"})
	if built {
		t.Error("built while stopping")
	}
}

func TestGoBuildBuildsAndReportsTheCompilerOutput(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	dir := t.TempDir()
	write := func(src string) {
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module reloadprobe\n\ngo 1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	out := filepath.Join(t.TempDir(), "prog")

	write("package main\n\nfunc main() {}\n")
	if err := GoBuild(".")(context.Background(), out); err != nil {
		t.Fatalf("a valid program: %v", err)
	}
	if fi, err := os.Stat(out); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("no executable at %s: %v", out, err)
	}

	write("package main\n\nfunc main() { undefinedName() }\n")
	err := GoBuild(".")(context.Background(), out+"2")
	if err == nil || !strings.Contains(err.Error(), "undefinedName") {
		t.Errorf("a broken program: err = %v, want the compiler's message in it", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := GoBuild(".")(ctx, out+"3"); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled build: err = %v", err)
	}
}

func TestDisplayPath(t *testing.T) {
	cwd := mustGetwd(t)
	for in, want := range map[string]string{
		filepath.Join(cwd, "a.go"):          "'a.go'",
		filepath.Join(cwd, "sub", "b.go"):   "'sub/b.go'",
		"/nowhere/else.go":                  "'/nowhere/else.go'",
		filepath.Dir(cwd) + "/sibling/c.go": "'" + filepath.Dir(cwd) + "/sibling/c.go'",
	} {
		if got := displayPath(in, cwd); got != want {
			t.Errorf("displayPath(%q) = %s, want %s", in, got, want)
		}
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestReloadRefusesWhatCannotBeInherited(t *testing.T) {
	ln := mustListen(t)
	defer ln.Close()
	err := Reload(Config{Reload: true, Listener: ln}, ReloadTarget{})
	var ce *ConfigError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "Config.Listener") {
		t.Errorf("err = %v, want a ConfigError about Config.Listener", err)
	}
}

// ---------------------------------------------------------------------------
// Processes.

// reloadHelperMain is the main of the programs that the reload tests start. The
// reloader (the program that is not a worker) builds with reloadHelperBuild, which copies
// the test binary, so that "building" takes no time and needs no toolchain; a worker serves.
// UVICORN_TEST_RELOAD_DIR is the directory with the files that the program reads:
// version.txt is what /version answers (read once, when the program starts), and
// fail.flag makes the build fail.
func reloadHelperMain() {
	cfg, err := ParseFlags(os.Args[1:])
	if err == nil {
		err = cfg.Validate()
	}
	if err == nil {
		dir := os.Getenv("UVICORN_TEST_RELOAD_DIR")
		version, _ := os.ReadFile(filepath.Join(dir, "version.txt"))
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/version":
				_, _ = w.Write(version)
			case "/pid":
				fmt.Fprint(w, os.Getpid())
			case "/exit":
				code, _ := strconv.Atoi(r.URL.Query().Get("code"))
				os.Exit(code)
			default:
				fmt.Fprint(w, "ok")
			}
		})
		if _, worker := os.LookupEnv(workerEnvVar); worker {
			err = Run(h, cfg)
		} else {
			err = Reload(cfg, ReloadTarget{Build: func(_ context.Context, out string) error {
				if _, err := os.Stat(filepath.Join(dir, "fail.flag")); err == nil {
					return errors.New("go build failed: main.go:1:1: expected 'package'")
				}
				return copyFile(os.Args[0], out)
			}})
		}
	}
	var ee *ExitError
	switch {
	case err == nil:
		os.Exit(0)
	case errors.As(err, &ee):
		os.Exit(ee.Code)
	default:
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// reloading is a reloader program started by a test.
type reloading struct {
	*supervised
	dir string
}

// startReloader starts the program with --reload on a free port, watching *.txt files in a
// new directory that has version.txt = "v1", and waits until its child is serving.
func startReloader(t *testing.T, args ...string) *reloading {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "version.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	host, port := freeAddr(t)
	s := &supervised{t: t, logs: &syncBuf{}, addr: net.JoinHostPort(host, port), helper: helperReload}
	s.url = "http://" + s.addr
	full := append([]string{"--host", host, "--port", port, "--reload", "--reload-dir", dir,
		"--reload-include", "*.txt", "--reload-delay", "0.05"}, args...)
	s.start([]string{"UVICORN_TEST_RELOAD_DIR=" + dir}, full)
	r := &reloading{supervised: s, dir: dir}
	s.waitCount("Application startup complete.", 1)
	if v, err := s.get("/version"); err != nil || v != "v1" {
		t.Fatalf("/version = %q, %v", v, err)
	}
	return r
}

// setVersion changes version.txt (and so what the next child answers). The length changes
// every time, so the change is seen whatever the resolution of the clock.
func (r *reloading) setVersion(v string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "version.txt"), []byte(v), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// waitVersion waits until a request is answered with version v.
func (r *reloading) waitVersion(v string) {
	r.t.Helper()
	eventually(r.t, 20*time.Second, "version "+v, func() bool {
		got, err := r.get("/version")
		return err == nil && got == v
	}, r.logs)
}

func (r *reloading) pid() int {
	r.t.Helper()
	body, err := r.get("/pid")
	if err != nil {
		r.t.Fatal(err)
	}
	pid, _ := strconv.Atoi(body)
	return pid
}

// The DoD: a change in a watched file rebuilds and restarts the program, and the
// requests that are made all the time, before, during and after, are all answered: the
// reloader holds the listening socket, so a connection made while there is no program is
// queued and not refused.
func TestReloadRestartsOnChangeAndRefusesNoConnection(t *testing.T) {
	r := startReloader(t)
	oldPID := r.pid()
	if oldPID == r.cmd.Process.Pid {
		t.Fatalf("the reloader served the request itself")
	}

	var (
		stop     = make(chan struct{})
		wg       sync.WaitGroup
		failures atomic.Int64
		total    atomic.Int64
		first    atomic.Value
	)
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				total.Add(1)
				if _, err := r.get("/pid"); err != nil {
					failures.Add(1)
					first.CompareAndSwap(nil, err.Error())
				}
				time.Sleep(2 * time.Millisecond)
			}
		})
	}
	time.Sleep(100 * time.Millisecond)
	r.setVersion("version two")
	r.waitVersion("version two")
	time.Sleep(100 * time.Millisecond)
	close(stop)
	wg.Wait()

	if n := failures.Load(); n != 0 {
		t.Errorf("%d of %d requests failed while the program was restarted; first: %v\nlog:\n%s", n, total.Load(), first.Load(), r.logs.String())
	}
	if newPID := r.pid(); newPID == oldPID {
		t.Errorf("the child was not replaced: pid %d", newPID)
	}
	eventually(t, 10*time.Second, "the old child to be gone", func() bool { return !alive(oldPID) }, r.logs)
	logs := r.logs.String()
	for _, want := range []string{
		"Started reloader process [" + strconv.Itoa(r.cmd.Process.Pid) + "] using StatReload",
		"Will watch for changes in these directories: [",
		"StatReload detected changes in ",
		"version.txt'. Reloading...",
		"Terminated child process [" + strconv.Itoa(oldPID) + "]",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	if n := strings.Count(logs, "Uvicorn running on http://"+r.addr); n != 1 {
		t.Errorf("the address is logged %d times, once by the reloader: \n%s", n, logs)
	}
	// The child's parent is the reloader, and it is the only one that reloads.
	if body, _ := r.get("/version"); body != "version two" {
		t.Errorf("version = %q", body)
	}
}

// Several writes in a row (an editor saving many files, a formatter) are one restart.
func TestReloadSettlesBeforeRestarting(t *testing.T) {
	r := startReloader(t, "--reload-delay", "0.2")
	for i := range 6 {
		r.setVersion("burst " + strings.Repeat("x", i))
		time.Sleep(60 * time.Millisecond)
	}
	r.waitVersion("burst xxxxx")
	time.Sleep(600 * time.Millisecond)
	if n := strings.Count(r.logs.String(), "Reloading..."); n != 1 {
		t.Errorf("%d reloads for one burst of writes:\n%s", n, r.logs.String())
	}
}

// A build that fails leaves the running program serving, with the compiler's output in the
// log; the next change that builds replaces it.
func TestReloadKeepsServingWhenTheBuildFails(t *testing.T) {
	r := startReloader(t)
	pid := r.pid()
	flag := filepath.Join(r.dir, "fail.flag")
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.setVersion("broken")
	eventually(t, 20*time.Second, "the build to fail", func() bool {
		return strings.Contains(r.logs.String(), "expected 'package'")
	}, r.logs)
	if got := r.pid(); got != pid {
		t.Errorf("the child changed to %d although the build failed", got)
	}
	if v, _ := r.get("/version"); v != "v1" {
		t.Errorf("version = %q: the old program must keep serving", v)
	}
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	r.setVersion("fixed!!")
	r.waitVersion("fixed!!")
}

// A program that dies is not started again by itself (uvicorn's reloader does not): the
// reloader waits for a change. Connections are still accepted meanwhile, since the reloader
// holds the socket, and served by the next program.
func TestReloadWaitsForAChangeAfterTheChildDies(t *testing.T) {
	r := startReloader(t)
	pid := r.pid()
	_, _ = r.get("/exit?code=1")
	eventually(t, 10*time.Second, "the death to be logged", func() bool {
		return strings.Contains(r.logs.String(), fmt.Sprintf("Child process [%d] exited with code 1", pid))
	}, r.logs)
	time.Sleep(500 * time.Millisecond)
	if n := strings.Count(r.logs.String(), "Application startup complete."); n != 1 {
		t.Errorf("the child was started again without a change (%d starts):\n%s", n, r.logs.String())
	}
	// The socket is open: a connection is accepted by the kernel although nothing serves.
	c, err := net.DialTimeout("tcp", r.addr, time.Second)
	if err != nil {
		t.Fatalf("connection refused while the program is down: %v", err)
	}
	c.Close()
	r.setVersion("alive again")
	r.waitVersion("alive again")
}

// SIGTERM stops the child gracefully and the reloader exits 0; nothing is left.
func TestReloadStopsOnSIGTERM(t *testing.T) {
	r := startReloader(t)
	r.setVersion("second")
	r.waitVersion("second")
	pid := r.pid()
	if err := r.stop(syscall.SIGTERM); err != nil {
		t.Errorf("exit: %v", err)
	}
	logs := r.logs.String()
	for _, want := range []string{"Received SIGTERM, exiting.", "Stopping reloader process [" + strconv.Itoa(r.cmd.Process.Pid) + "]", "Finished server process ["} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	if alive(pid) {
		t.Errorf("the child %d is still there", pid)
	}
	if _, err := r.get("/pid"); err == nil {
		t.Error("something still answers")
	}
}

// SIGHUP rebuilds and restarts at once, without a change in the files.
func TestReloadSIGHUPRestarts(t *testing.T) {
	r := startReloader(t)
	pid := r.pid()
	if err := r.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "a new child", func() bool {
		body, err := r.get("/pid")
		return err == nil && body != strconv.Itoa(pid)
	}, r.logs)
	if !strings.Contains(r.logs.String(), "Received SIGHUP, reloading.") {
		t.Errorf("log:\n%s", r.logs.String())
	}
}

// The real thing, with "go build": a program is built, run with --reload, and a change to its
// source is built and served.
func TestReloadWithGoBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds with the go command")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mod := fmt.Sprintf("module reloadapp\n\ngo 1.25\n\nrequire github.com/shibuiwilliam/fastapi-go v0.0.0\n\nreplace github.com/shibuiwilliam/fastapi-go => %s\n", repo)
	const src = `package main

import (
	"fmt"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

const message = %q

func main() {
	uvicorn.Main(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, message) }))
}
`
	write := func(msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(fmt.Sprintf(src, msg)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	write("first")
	exe := filepath.Join(t.TempDir(), "reloadapp")
	build := exec.Command(goTool, "build", "-o", exe, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build the probe program offline: %v\n%s", err, out)
	}

	host, port := freeAddr(t)
	s := &supervised{t: t, logs: &syncBuf{}, addr: net.JoinHostPort(host, port), exe: exe, helper: "none"}
	s.url = "http://" + s.addr
	s.cmd = exec.Command(exe, "--host", host, "--port", port, "--reload", "--reload-delay", "0.1")
	s.cmd.Dir = dir
	s.cmd.Env = os.Environ()
	s.cmd.Stderr = s.logs
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s.w = waiterOf(s.cmd)
	t.Cleanup(func() {
		_ = s.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-s.w.done:
		case <-time.After(10 * time.Second):
			_ = s.cmd.Process.Kill()
			<-s.w.done
		}
		for _, pid := range s.loggedPIDs() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	eventually(t, 30*time.Second, "the first program", func() bool {
		got, err := s.get("/")
		return err == nil && got == "first"
	}, s.logs)

	write("second, rebuilt")
	eventually(t, 120*time.Second, "the rebuilt program", func() bool {
		got, err := s.get("/")
		return err == nil && got == "second, rebuilt"
	}, s.logs)
	if !strings.Contains(s.logs.String(), "main.go'. Reloading...") {
		t.Errorf("log:\n%s", s.logs.String())
	}

	// A source that does not compile: the compiler's message is logged, the program serves on.
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() { nope() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	eventually(t, 120*time.Second, "the build error", func() bool {
		return strings.Contains(s.logs.String(), "undefined: nope")
	}, s.logs)
	if got, err := s.get("/"); err != nil || got != "second, rebuilt" {
		t.Errorf("after a failed build: %q, %v", got, err)
	}
}

// ---------------------------------------------------------------------------
// Review fixes of P8-11.

// A child that has died by itself (a crash) is replaced at the next change: its pipes are
// closed all the same, and joining a process that is gone does not say that it is waited for.
func TestTerminateClosesThePipesOfAWorkerThatDiedOnItsOwn(t *testing.T) {
	s, logs := testSupervisor(t)
	spawnDead := func() *workerProc {
		p, err := s.spawnProgram("/bin/sh", []string{"sh", "-c", "exit 3"})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-p.done:
		case <-time.After(10 * time.Second):
			t.Fatal("the child did not exit")
		}
		return p
	}
	openFDs := func() int {
		ents, err := os.ReadDir("/dev/fd")
		if err != nil {
			t.Skipf("no /dev/fd: %v", err)
		}
		return len(ents)
	}
	p := spawnDead() // warms up what the runtime opens on first use
	s.terminate(p)
	s.join(p)

	before := openFDs()
	for range 20 {
		p := spawnDead()
		s.terminate(p)
		s.join(p)
		if _, err := p.pingW.Write([]byte{1}); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("the ping pipe of a dead child is still open: Write err = %v", err)
		}
		if _, err := p.pongR.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("the pong pipe of a dead child is still open: Read err = %v", err)
		}
	}
	if after := openFDs(); after > before {
		t.Errorf("open descriptors: %d before, %d after 20 dead children: the pipes leak", before, after)
	}
	if got := logs.String(); strings.Contains(got, "Waiting for child process") || strings.Contains(got, "Terminated child process") {
		t.Errorf("a child that was gone already is neither terminated nor waited for:\n%s", got)
	}
}

// A child that is still running is terminated and waited for, as before.
func TestTerminateAndJoinOfARunningChildLogBoth(t *testing.T) {
	s, logs := testSupervisor(t)
	p := &workerProc{pid: 42, done: make(chan struct{})}
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(p.done)
	}()
	s.terminate(p)
	s.join(p)
	got := logs.String()
	for _, want := range []string{"Terminated child process [42]", "Waiting for child process [42]"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
}

// Reload watches what it is told to watch, so that the options are used: ReloadDirs
// without Reload is the warning "will not reload" for Run, and none for Reload.
func TestReloadSetsReloadBeforeItChecksTheConfig(t *testing.T) {
	logs := &syncBuf{}
	sigs := make(chan os.Signal)
	err := Reload(Config{
		ReloadDirs: []string{"."}, Workers: 3, Host: "127.0.0.1", EphemeralPort: true,
		LogWriter: logs, Signals: sigs,
	}, ReloadTarget{Path: "/nonexistent/fastapi-go-program"}) // does not start: Reload returns at once
	var ee *ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want the failure to start the program", err)
	}
	got := logs.String()
	if strings.Contains(got, "will not reload as not all conditions are met") {
		t.Errorf("a warning that the configuration does not reload, from Reload:\n%s", got)
	}
	if !strings.Contains(got, `"workers" flag is ignored when reloading is enabled.`) {
		t.Errorf("log lacks the warning about workers:\n%s", got)
	}
}

// A worker is a process that a reloader or a supervisor started: a reloader in it would
// start the program again from a program that is itself being reloaded.
func TestReloadRefusesToRunInAWorker(t *testing.T) {
	t.Setenv(workerEnvVar, "1:1")
	logs := &syncBuf{}
	err := Reload(Config{Host: "127.0.0.1", EphemeralPort: true, LogWriter: logs}, ReloadTarget{Path: "/nonexistent/fastapi-go-program"})
	var ce *ConfigError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "worker") {
		t.Fatalf("err = %v, want a ConfigError that says it is a worker", err)
	}
	if strings.Contains(logs.String(), "Will watch") {
		t.Errorf("the reloader started:\n%s", logs.String())
	}
	if _, ok := os.LookupEnv(workerEnvVar); !ok {
		t.Error("Reload took the worker variable: that is for Run")
	}
}

// The reloader is asked to stop while the old child is being stopped: the new program is not
// started.
func TestReloadDoesNotStartTheNewProgramOnceTheReloaderStopsDuringTheJoin(t *testing.T) {
	r, s, _ := testReloader(t, func(_ context.Context, out string) error { return os.WriteFile(out, []byte("x"), 0o755) })
	old := &workerProc{pid: 10, done: make(chan struct{})} // running until the test ends it
	s.procs = []*workerProc{old}
	s.startProc = func() (*workerProc, error) {
		t.Error("a program was started after the stop")
		return fakeWorker(11, 0, 0), nil
	}
	go func() {
		time.Sleep(30 * time.Millisecond) // the reload is in join by now
		s.requestExit()
		close(old.done)
	}()
	r.reload([]string{"/x/a.go"})
	if s.procs[0] != old {
		t.Errorf("procs = %v: the slot was replaced", s.procs)
	}
}
