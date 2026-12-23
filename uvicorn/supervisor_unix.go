//go:build unix

package uvicorn

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The multi-process supervisor (uvicorn: supervisors/multiprocess.py, _subprocess.py).
//
// uvicorn spawns its workers with multiprocessing's "spawn" start method: a new
// interpreter that imports the app again and gets the listening socket by
// descriptor duplication. A Go program has no import string to load, so a worker
// is the program itself, started again with the same arguments and environment:
// its main builds the app as the parent's did and calls Run or Main, which
// recognises a worker (see takeWorker) and serves the listeners that the parent
// bound instead of binding its own.
//
//	parent                                      worker (the same binary, the same arguments)
//	bind the listeners
//	exec self, ExtraFiles:   fd 3..2+n   listeners ──▶ serve them (accept in parallel)
//	                         fd 3+n      ping pipe  ──▶ answer each byte with started (0/1)
//	                         fd 4+n      pong pipe  ◀──
//	                         FASTAPI_GO_WORKER=<parent pid>:<n>
//
// All workers accept on the same listening sockets (no SO_REUSEPORT), as in
// uvicorn. The parent never accepts and never runs the app's lifespan.
//
// What a worker inherits, and what it does not:
//   - The descriptors are exactly the standard ones and the ExtraFiles above;
//     every other descriptor of the parent is close-on-exec (Go opens them so), so
//     nothing else leaks. The worker marks the inherited ones close-on-exec again
//     as soon as it has taken them, so that the processes the app starts do not
//     get them.
//   - The environment is the parent's, as it is for any child process (and as it is
//     for uvicorn's spawned workers): it can hold secrets, and the worker is the
//     same program of the same user, so it is no more exposed than the parent. The
//     parameters of the protocol are not secret and are removed from the
//     environment by the worker as soon as it has read them, so that the processes
//     it starts are not taken for workers. The worker rejects them unless its parent
//     is the pid they name (a copy of the variable in a shell does not make a
//     program a worker, and a worker whose parent died at once does not serve).
//   - The arguments are the parent's; nothing that is secret is added to them.
//
// The worker stops when the parent goes away, however it goes (even SIGKILL): the
// ping pipe is closed then, and the worker begins its graceful shutdown. There are no
// orphans, and nothing but the pipe is needed for that (no Linux-only PDEATHSIG).
// The parent reaps every worker it starts (one Wait per child) and never returns
// before they have all exited.

const (
	// workerEnvVar is the environment variable that makes a process a worker.
	workerEnvVar = "FASTAPI_GO_WORKER"

	// workerFirstFD is the first descriptor of ExtraFiles in a child (os/exec: 3).
	workerFirstFD = 3

	// maxWorkerListeners bounds the number of listeners a worker takes.
	maxWorkerListeners = 64

	// supervisorTick is uvicorn's interval of keep_subprocess_alive (should_exit.wait(0.5)).
	supervisorTick = 500 * time.Millisecond
)

// workersSupported says that --workers works on this platform.
const workersSupported = true

// ---------------------------------------------------------------------------
// The worker side.

// workerLink is what a worker process holds of its supervisor.
type workerLink struct {
	listeners []net.Listener
	ping      *os.File // read: one byte per health check
	pong      *os.File // write: one byte per answer, 1 once the server is serving
	done      chan struct{}
}

// takeWorker reports whether this process was started by a supervisor, and takes
// what it passed (see the comment at the top). The environment variable is removed
// whatever the outcome. A process that has the variable but is not the child of the
// pid it names is not a worker: that is an error, not a silent standalone start, so
// that a stray or inherited variable can never make the program use descriptors that
// are not the supervisor's (or serve as an orphan).
func takeWorker() (*workerLink, error) {
	v, ok := os.LookupEnv(workerEnvVar)
	if !ok {
		return nil, nil
	}
	_ = os.Unsetenv(workerEnvVar)
	pidStr, nStr, ok := strings.Cut(v, ":")
	ppid, err1 := strconv.Atoi(pidStr)
	n, err2 := strconv.Atoi(nStr)
	if !ok || err1 != nil || err2 != nil || n < 1 || n > maxWorkerListeners {
		return nil, fmt.Errorf("uvicorn: invalid %s=%q", workerEnvVar, v)
	}
	if os.Getppid() != ppid {
		return nil, fmt.Errorf("uvicorn: %s names the parent process %d, but the parent is %d: this process was not started by that supervisor", workerEnvVar, ppid, os.Getppid())
	}
	// Close-on-exec first, before anything can start a process: the descriptors
	// are the parent's pipes and sockets, not for the app's own children.
	syscall.ForkLock.RLock()
	for fd := workerFirstFD; fd < workerFirstFD+n+2; fd++ {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()

	w := &workerLink{done: make(chan struct{})}
	for fd := workerFirstFD + n; fd < workerFirstFD+n+2; fd++ {
		var st syscall.Stat_t
		if err := syscall.Fstat(fd, &st); err != nil || (st.Mode&syscall.S_IFMT != syscall.S_IFIFO && st.Mode&syscall.S_IFMT != syscall.S_IFSOCK) {
			return nil, fmt.Errorf("uvicorn: file descriptor %d of the supervisor is not a pipe", fd)
		}
	}
	for i := range n {
		// adoptFD duplicates (close-on-exec) and closes the descriptor we were given.
		ln, err := adoptFD(workerFirstFD+i, 0, true)
		if err != nil {
			w.closeListeners()
			return nil, err
		}
		w.listeners = append(w.listeners, ln)
	}
	// Non-blocking, so that the files are pollable: Close then unblocks a Read.
	for i, p := range []**os.File{&w.ping, &w.pong} {
		fd := workerFirstFD + n + i
		if err := syscall.SetNonblock(fd, true); err != nil {
			w.closeListeners()
			return nil, fmt.Errorf("uvicorn: file descriptor %d: %w", fd, err)
		}
		*p = os.NewFile(uintptr(fd), "supervisor-pipe")
	}
	return w, nil
}

func (w *workerLink) closeListeners() {
	for _, l := range w.listeners {
		l.Close()
	}
}

// listener is the listener that a worker serves: the supervisor's sockets as one.
func (w *workerLink) listener() net.Listener {
	if len(w.listeners) == 1 {
		return w.listeners[0]
	}
	return newMultiListener(w.listeners)
}

// serveHealth answers the supervisor's pings until the pipe closes (uvicorn:
// Process.always_pong): each byte read is a ping, and the answer is one byte, 1 once
// started is closed. It calls parentGone when the supervisor has gone (the ping pipe
// is at its end, or the answer cannot be written). It returns when the pipe is
// closed, by the other side or by close.
func (w *workerLink) serveHealth(started <-chan struct{}, parentGone func()) {
	defer close(w.done)
	var b [1]byte
	for {
		if _, err := io.ReadFull(w.ping, b[:]); err != nil {
			if !errors.Is(err, os.ErrClosed) {
				parentGone()
			}
			return
		}
		b[0] = 0
		select {
		case <-started:
			b[0] = 1
		default:
		}
		if _, err := w.pong.Write(b[:]); err != nil {
			if !errors.Is(err, os.ErrClosed) {
				parentGone()
			}
			return
		}
	}
}

// close ends serveHealth and waits for it.
func (w *workerLink) close() {
	w.ping.Close()
	w.pong.Close()
	<-w.done
}

// ---------------------------------------------------------------------------
// The supervisor.

// supervisorSignals are the signals that the supervisor takes (uvicorn: SIGNALS).
var supervisorSignals = []os.Signal{
	syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT,
	syscall.SIGTTIN, syscall.SIGTTOU, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGWINCH,
}

// superviseRun is what Run does for Workers > 1 (uvicorn: Multiprocess(config, sockets).run()
// after config.bind_socket()). cfg is the Config as given and prepared the resolved
// one, with the lines to log. It returns an *ExitError with Code 3 when a worker
// could not start (uvicorn stops the supervisor and exits with 0 then; the exit
// code is the Go addition, so that the failure is visible to whatever runs the
// program), and nil after a signal.
func superviseRun(cfg, prepared Config, plogs []logLine) (os.Signal, error) {
	if cfg.Listener != nil {
		return nil, &ConfigError{Option: "--workers", Msg: "Workers > 1 cannot use Config.Listener: the workers run the program again and cannot get a listener that the program made; use Host and Port, UDS, FD or SystemdActivation."}
	}
	closeOnExecAll()
	lg, err := newRunLogger(prepared, nil)
	if err != nil {
		return nil, err
	}
	defer lg.Close()
	for _, l := range plogs {
		lg.logf(l.level, "%s", l.msg)
	}
	exe, err := os.Executable()
	if err != nil {
		lg.errorf("%v", err)
		return nil, &ExitError{Code: exitStartupFailure, Err: err}
	}

	// config.bind_socket(): bind once, in the parent, and say where.
	lns, what, err := prepared.openListeners(osListenEnv(), lg)
	if err != nil {
		lg.errorf("%v", err)
		return nil, &ExitError{Code: exitStartupFailure, Err: err}
	}
	var files []*os.File
	closeAll := func() {
		for _, f := range files {
			f.Close()
		}
		for _, l := range lns {
			l.Close()
		}
	}
	for _, l := range lns {
		fl, ok := l.(interface{ File() (*os.File, error) })
		if !ok {
			closeAll()
			err := errors.New("uvicorn: the listener has no file descriptor that workers could inherit")
			lg.errorf("%v", err)
			return nil, &ExitError{Code: exitStartupFailure, Err: err}
		}
		f, err := fl.File()
		if err != nil {
			closeAll()
			lg.errorf("%v", err)
			return nil, &ExitError{Code: exitStartupFailure, Err: err}
		}
		files = append(files, f)
	}
	defer closeAll()
	if tlsOn(prepared) && strings.HasPrefix(what, "http://") {
		what = "https://" + strings.TrimPrefix(what, "http://") // uvicorn: protocol_name
	}
	if strings.HasPrefix(what, "http") {
		lg.infoc(fmt.Sprintf("Uvicorn running on %s (Press CTRL+C to quit)", what),
			fmt.Sprintf("Uvicorn running on %s (Press CTRL+C to quit)", ansiStyle(what, 0, true)))
	} else {
		lg.infof("Uvicorn running on %s (Press CTRL+C to quit)", what)
	}

	sv := &supervisor{
		lg:       lg,
		exe:      exe,
		files:    files,
		num:      prepared.Workers,
		healthTO: prepared.TimeoutWorkerHealthcheck,
		tick:     supervisorTick,
		exitCh:   make(chan struct{}),
		queue:    make(chan os.Signal, 64),
	}
	if sv.healthTO <= 0 {
		sv.healthTO = 5 * time.Second
	}
	sv.startProc = sv.spawn
	sigs := cfg.Signals
	if sigs == nil {
		ch := make(chan os.Signal, 64)
		signal.Notify(ch, supervisorSignals...)
		defer signal.Stop(ch)
		sigs = ch
	}
	return nil, sv.run(sigs)
}

// maxSweepFDs bounds the descriptors that closeOnExecAll looks at.
const maxSweepFDs = 4096

// closeOnExecAll marks every descriptor from 3 up that this process inherited as
// close-on-exec. Go opens its own descriptors that way, but one that the launcher left
// inheritable (a shell, a test, a container runtime) would otherwise be passed on to
// every worker, which have to get the sockets and pipes of ExtraFiles and nothing else.
// The workers' own descriptors are made after this, and ExtraFiles are passed on whatever
// their flag.
func closeOnExecAll() {
	n := maxSweepFDs
	var lim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim); err == nil && uint64(lim.Cur) < uint64(n) {
		n = int(lim.Cur)
	}
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	for fd := workerFirstFD; fd < n; fd++ {
		syscall.CloseOnExec(fd) // fails for a descriptor that is not open: nothing to do
	}
}

// tlsOn reports whether the Config serves TLS (the parent only needs to know the
// scheme to log).
func tlsOn(c Config) bool {
	return c.SSLCertfile != "" || c.SSLKeyfile != "" || c.TLSConfigFactory != nil
}

type supervisor struct {
	lg       *logger
	exe      string
	files    []*os.File // the listeners, owned by superviseRun
	num      int        // the number of workers that there should be (processes_num)
	healthTO time.Duration
	tick     time.Duration

	// startProc starts a worker; tests replace it.
	startProc func() (*workerProc, error)

	procsMu sync.Mutex
	procs   []*workerProc // a nil entry is a slot whose worker could not be started; guarded by procsMu

	shouldExit atomic.Bool
	exitCh     chan struct{} // closed with shouldExit
	exitOnce   sync.Once
	queue      chan os.Signal // the signals that the main loop handles (HUP, TTIN, TTOU)
	startFail  bool           // a worker exited with the startup failure code
	exiting    int            // INT/TERM received
}

// requestExit is should_exit.set().
func (s *supervisor) requestExit() {
	s.shouldExit.Store(true)
	s.exitOnce.Do(func() { close(s.exitCh) })
}

// run is Multiprocess.run. sigs delivers the signals; it is read until run returns.
func (s *supervisor) run(sigs <-chan os.Signal) error {
	pid := os.Getpid()
	s.lg.infoc(fmt.Sprintf("Started parent process [%d]", pid),
		fmt.Sprintf("Started parent process [%s]", ansiStyle(strconv.Itoa(pid), 36, true)))

	stopSignals := make(chan struct{})
	var wg sync.WaitGroup
	// uvicorn only queues the signals and acts in the main loop; here INT and
	// TERM take effect at once (a restart that waits for a worker stops), and
	// the rest is queued for the loop.
	wg.Go(func() {
		for {
			select {
			case <-stopSignals:
				return
			case sig := <-sigs:
				s.dispatch(sig)
			}
		}
	})
	defer func() {
		close(stopSignals)
		wg.Wait()
	}()

	s.initProcesses()
	tick := time.NewTicker(s.tick)
	defer tick.Stop()
loop:
	for !s.shouldExit.Load() {
		select {
		case <-s.exitCh:
			break loop
		case sig := <-s.queue:
			s.handleQueued(sig)
		case <-tick.C:
			s.keepSubprocessAlive()
		}
	}

	s.terminateAll()
	s.joinAll()
	s.lg.infoc(fmt.Sprintf("Stopping parent process [%d]", pid),
		fmt.Sprintf("Stopping parent process [%s]", ansiStyle(strconv.Itoa(pid), 36, true)))
	if s.startFail {
		return &ExitError{Code: exitStartupFailure, Err: errors.New("a worker process failed to start")}
	}
	return nil
}

// dispatch takes a signal as it arrives.
func (s *supervisor) dispatch(sig os.Signal) {
	switch sig {
	case syscall.SIGINT, syscall.SIGTERM:
		name := "SIGINT"
		if sig == syscall.SIGTERM {
			name = "SIGTERM"
		}
		s.lg.infof("Received %s, exiting.", name)
		s.exiting++
		if s.exiting > 1 {
			// A second signal while the workers are shutting down: SIGINT is the
			// second signal that makes a worker force its exit (uvicorn: force_exit).
			s.signalAll(syscall.SIGINT)
		}
		s.requestExit()
	default:
		select {
		case s.queue <- sig:
		default:
			s.lg.debugf("Dropped signal %v: the queue is full.", sig)
		}
	}
}

// signalAll sends sig to every worker that is running.
func (s *supervisor) signalAll(sig syscall.Signal) {
	for _, p := range s.procsSnapshot() {
		if p != nil && !p.exited() {
			_ = p.cmd.Process.Signal(sig)
		}
	}
}

// procsSnapshot copies the slice of processes (the signal goroutine reads it while
// the loop changes it).
func (s *supervisor) procsSnapshot() []*workerProc {
	s.procsMu.Lock()
	defer s.procsMu.Unlock()
	return append([]*workerProc(nil), s.procs...)
}

func (s *supervisor) setProcs(f func(p []*workerProc) []*workerProc) {
	s.procsMu.Lock()
	s.procs = f(s.procs)
	s.procsMu.Unlock()
}

func (s *supervisor) initProcesses() {
	for range s.num {
		p, err := s.startProc()
		if err != nil {
			s.lg.errorf("Could not start a worker process: %v", err)
			s.startFail = true
			s.requestExit()
			return
		}
		s.setProcs(func(ps []*workerProc) []*workerProc { return append(ps, p) })
	}
}

func (s *supervisor) terminateAll() {
	for _, p := range s.procsSnapshot() {
		if p != nil {
			s.terminate(p)
		}
	}
}

func (s *supervisor) joinAll() {
	for _, p := range s.procsSnapshot() {
		if p != nil {
			s.join(p)
		}
	}
}

// terminate is Process.terminate: SIGTERM, and the pipes are closed (the worker
// is on its way out).
func (s *supervisor) terminate(p *workerProc) {
	if !p.exited() {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		s.lg.infof("Terminated child process [%d]", p.pid)
		p.closePipes()
	}
}

// kill is Process.kill: SIGKILL.
func (s *supervisor) kill(p *workerProc) {
	_ = p.cmd.Process.Kill()
	p.closePipes()
}

// join is Process.join: wait until the worker has exited (and been reaped).
func (s *supervisor) join(p *workerProc) {
	s.lg.infof("Waiting for child process [%d]", p.pid)
	<-p.done
}

// keepSubprocessAlive is Multiprocess.keep_subprocess_alive.
func (s *supervisor) keepSubprocessAlive() {
	if s.shouldExit.Load() {
		return
	}
	for idx, p := range s.procsSnapshot() {
		if p == nil {
			s.replace(idx) // an earlier start failed: try again
			continue
		}
		if p.isAlive(s.healthTO) {
			continue
		}
		s.kill(p) // the worker is hung, kill it
		s.join(p)
		if p.exitCode == exitStartupFailure {
			// The worker failed before it started serving, so the app, TLS or socket
			// bind is broken and would fail the same way on every restart.
			s.lg.errorf("Child process [%d] failed to start, stopping the parent process.", p.pid)
			s.startFail = true
			s.requestExit()
			return
		}
		if s.shouldExit.Load() {
			return
		}
		s.lg.infof("Child process [%d] died", p.pid)
		s.replace(idx)
	}
}

// replace starts a worker in slot idx.
func (s *supervisor) replace(idx int) {
	np, err := s.startProc()
	if err != nil {
		s.lg.errorf("Could not start a worker process: %v", err)
		np = nil
	}
	s.setProcs(func(ps []*workerProc) []*workerProc {
		if idx < len(ps) {
			ps[idx] = np
		}
		return ps
	})
}

func (s *supervisor) handleQueued(sig os.Signal) {
	switch sig {
	case syscall.SIGHUP:
		s.lg.infof("Received SIGHUP, restarting processes.")
		s.restartAll()
	case syscall.SIGTTIN:
		s.lg.infof("Received SIGTTIN, increasing the number of processes.")
		s.num++
		p, err := s.startProc()
		if err != nil {
			s.lg.errorf("Could not start a worker process: %v", err)
			p = nil
		}
		s.setProcs(func(ps []*workerProc) []*workerProc { return append(ps, p) })
	case syscall.SIGTTOU:
		s.lg.infof("Received SIGTTOU, decreasing number of processes.")
		if s.num <= 1 {
			s.lg.infof("Already reached one process, cannot decrease the number of processes anymore.")
			return
		}
		s.num--
		var last *workerProc
		s.setProcs(func(ps []*workerProc) []*workerProc {
			last = ps[len(ps)-1]
			return ps[:len(ps)-1]
		})
		if last != nil {
			s.terminate(last)
			s.join(last)
		}
	default:
		s.lg.debugf("Received signal %s, but no handler is defined for it.", signalName(sig))
	}
}

func signalName(sig os.Signal) string {
	return strings.TrimPrefix(strings.ToUpper(sig.String()), "SIG")
}

// restartAll is Multiprocess.restart_all, the rolling restart: each worker in turn is
// replaced by one that is serving before the old one is retired.
func (s *supervisor) restartAll() {
	for idx, old := range s.procsSnapshot() {
		if s.shouldExit.Load() {
			return
		}
		np, err := s.startProc()
		if err != nil {
			s.lg.errorf("Could not start a worker process: %v; aborting the restart.", err)
			return
		}
		if !s.waitUntilReady(np, s.healthTO) {
			s.kill(np)
			s.join(np)
			if !s.shouldExit.Load() {
				oldPID := 0
				if old != nil {
					oldPID = old.pid
				}
				s.lg.errorf("New child process [%d] was not ready in time; keeping worker [%d] and aborting the restart.", np.pid, oldPID)
			}
			return
		}
		if old != nil {
			s.terminate(old)
			s.join(old)
		}
		s.setProcs(func(ps []*workerProc) []*workerProc {
			if idx < len(ps) {
				ps[idx] = np
			}
			return ps
		})
	}
}

// waitUntilReady is Process.wait_until_ready: true once the worker answers that its
// server is serving; false when it exits, the supervisor is stopping or the time is up.
func (s *supervisor) waitUntilReady(p *workerProc, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if s.shouldExit.Load() || p.exited() {
			return false
		}
		if p.isReady(time.Second) {
			return true
		}
		select {
		case <-s.exitCh:
			return false
		case <-p.done:
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// One worker process, seen from the supervisor.

type workerProc struct {
	cmd      *exec.Cmd
	pid      int
	pingW    *os.File      // pings to the worker
	pongR    *os.File      // its answers
	done     chan struct{} // closed once the process has exited and been waited for
	exitCode int           // after done is closed: the exit status, -1 for a signal

	outstanding int // pings sent that have not been answered (the supervisor goroutine only)
	closeOnce   sync.Once
}

// spawn starts a worker (uvicorn: get_subprocess and Process.start).
func (s *supervisor) spawn() (*workerProc, error) {
	pingR, pingW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	pongR, pongW, err := os.Pipe()
	if err != nil {
		pingR.Close()
		pingW.Close()
		return nil, err
	}
	// The child's ends are closed here once it has started; the other two are ours.
	childEnds := []*os.File{pingR, pongW}
	closeChildEnds := func() {
		for _, f := range childEnds {
			f.Close()
		}
	}
	fail := func(err error) (*workerProc, error) {
		closeChildEnds()
		pingW.Close()
		pongR.Close()
		return nil, err
	}

	args := os.Args
	if len(args) == 0 {
		args = []string{s.exe}
	}
	cmd := &exec.Cmd{
		Path:       s.exe,
		Args:       args,
		Env:        workerEnv(os.Environ(), os.Getpid(), len(s.files)),
		Stdin:      os.Stdin, // passed on as it is (uvicorn passes the stdin descriptor on)
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		ExtraFiles: append(append([]*os.File(nil), s.files...), pingR, pongW),
	}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	closeChildEnds()

	p := &workerProc{cmd: cmd, pid: cmd.Process.Pid, pingW: pingW, pongR: pongR, done: make(chan struct{})}
	go func() { // reaps the child; ends when it exits
		err := cmd.Wait()
		p.exitCode = cmd.ProcessState.ExitCode()
		_ = err
		close(p.done)
	}()
	return p, nil
}

// workerEnv is the environment of a worker: the parent's, without what is a
// parameter of another protocol (a worker's own socket activation, a supervisor's
// variable) and with the variable that makes it a worker.
func workerEnv(env []string, parent, listeners int) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case workerEnvVar, "LISTEN_PID", "LISTEN_FDS", "LISTEN_FDNAMES":
			continue
		}
		out = append(out, kv)
	}
	return append(out, workerEnvVar+"="+strconv.Itoa(parent)+":"+strconv.Itoa(listeners))
}

func (p *workerProc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *workerProc) closePipes() {
	p.closeOnce.Do(func() {
		p.pingW.Close()
		p.pongR.Close()
	})
}

// health sends a ping and reads the answer (uvicorn: Process._healthcheck). ok is
// false when there is no answer in time (or the pipe is broken); started is the
// answer. Answers to earlier pings that were late are read and dropped, so that an
// answer is always to the last ping.
func (p *workerProc) health(timeout time.Duration) (started, ok bool) {
	deadline := time.Now().Add(timeout)
	_ = p.pingW.SetWriteDeadline(deadline)
	if _, err := p.pingW.Write([]byte{1}); err != nil {
		return false, false
	}
	p.outstanding++
	_ = p.pongR.SetReadDeadline(deadline)
	var b [1]byte
	for p.outstanding > 0 {
		if _, err := io.ReadFull(p.pongR, b[:]); err != nil {
			return false, false
		}
		p.outstanding--
		started = b[0] == 1
	}
	return started, true
}

// isAlive is Process.is_alive: the process runs and answers.
func (p *workerProc) isAlive(timeout time.Duration) bool {
	if p.exited() {
		return false
	}
	_, ok := p.health(timeout)
	return ok
}

// isReady is Process.is_ready: it answers and its server is serving.
func (p *workerProc) isReady(timeout time.Duration) bool {
	started, ok := p.health(timeout)
	return ok && started
}
