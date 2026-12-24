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
//   - The descriptors are exactly the standard ones and the ExtraFiles above. The
//     supervisor first marks every descriptor it inherited itself (up to maxSweepFDs)
//     close-on-exec, and Go opens its own that way, so nothing else leaks. The worker marks
//     the inherited ones close-on-exec again as soon as it has taken them, so that the
//     processes the app starts do not get them.
//   - The environment is the parent's, as it is for any child process (and as it is
//     for uvicorn's spawned workers): it can hold secrets, and the worker is the
//     same program of the same user, so it is no more exposed than the parent. The
//     parameters of the protocol are not secret and are removed from the
//     environment by the worker as soon as it has read them, so that the processes
//     it starts are not taken for workers.
//   - The arguments are the parent's; nothing that is secret is added to them.
//
// What protects a program from taking a worker's role by mistake: takeWorker accepts the
// variable only when the parent of the process is the pid it names, checks with fstat that
// the two descriptors after the listeners are pipes (or sockets), and that each listener
// is a SOCK_STREAM socket that listens (SO_ACCEPTCONN, where the system answers it: Linux, not macOS) before it uses it. A copy of the
// variable in a shell, an orphan, or a process that was given other descriptors fail with
// an error instead. That is a guard against mistakes, not a boundary against a process of
// the same user that can set the environment and arrange its descriptors: such a process
// can do the same by itself.
//
// Which program a worker is: the supervisor's own image. On Linux that is /proc/self/exe,
// so a deploy that replaces (or deletes) the executable does not change what respawn and
// SIGHUP start: they make workers of the same version as the supervisor, and a new binary
// takes effect when the supervisor is restarted. Elsewhere the path that the supervisor
// started from is executed again, and spawn warns when the file there is another one (device,
// inode or modification time differ): the workers then run the new file, mixed with the
// old ones, until the supervisor is restarted.
//
// Startup time: a worker answers the supervisor's pings only once Run or Main has been
// called, so the work that main does before it (opening databases, building the app) must
// take less than --timeout-worker-healthcheck (5 s by default), or the supervisor kills
// the worker as a hung one.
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

// inWorker reports whether this process was started as a worker and has not taken the role
// yet (Run does that: takeWorker removes the variable).
func inWorker() bool {
	_, ok := os.LookupEnv(workerEnvVar)
	return ok
}

// takeWorker reports whether this process was started by a supervisor, and takes
// what it passed (see the comment at the top). The environment variable is removed
// whatever the outcome. A process that has the variable but is not the child of the
// pid it names is not a worker: that is an error, not a silent standalone start, so
// that a stray or inherited variable does not make the program use descriptors that
// are not the supervisor's, or serve as an orphan. The descriptors are checked before
// they are used: the pipes with fstat, the listeners with checkListenerFD.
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
		if err := checkListenerFD(workerFirstFD + i); err != nil {
			w.closeListeners()
			return nil, err
		}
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

// checkListenerFD verifies that fd is a stream socket that listens, which is what the
// supervisor passes (net.Listener.File of a TCP or Unix listener).
func checkListenerFD(fd int) error {
	typ, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if err != nil {
		return fmt.Errorf("uvicorn: file descriptor %d of the supervisor is not a socket: %w", fd, err)
	}
	if typ != syscall.SOCK_STREAM {
		return fmt.Errorf("uvicorn: file descriptor %d of the supervisor is not a stream socket", fd)
	}
	// macOS does not answer SO_ACCEPTCONN (ENOPROTOOPT): there the type is all that is checked.
	if v, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN); !errors.Is(err, syscall.ENOPROTOOPT) && (err != nil || v == 0) {
		return fmt.Errorf("uvicorn: file descriptor %d of the supervisor is not a listening socket", fd)
	}
	return nil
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

// boundSockets is what a process that runs children (the supervisor, the reloader) has
// before it starts any: the logger, the listeners that it bound and their descriptors.
type boundSockets struct {
	lg    *logger
	exe   string
	files []*os.File // what the children inherit
	what  string     // where the server listens, for the log
	lns   []net.Listener
	tls   bool
}

// bindForChildren is the start of superviseRun and Reload (uvicorn: config.bind_socket()):
// it opens the logger, logs what prepare collected, and binds once, in the parent. option
// and what name the feature for the message about Config.Listener. On error everything is
// closed and the error was logged.
func bindForChildren(cfg, prepared Config, plogs []logLine, option, feature string) (*boundSockets, error) {
	if cfg.Listener != nil {
		return nil, &ConfigError{Option: option, Msg: feature + " cannot use Config.Listener: the children run the program again and cannot get a listener that the program made; use Host and Port, UDS, FD or SystemdActivation."}
	}
	closeOnExecAll()
	lg, err := newRunLogger(prepared, nil)
	if err != nil {
		return nil, err
	}
	for _, l := range plogs {
		lg.logf(l.level, "%s", l.msg)
	}
	fail := func(err error) (*boundSockets, error) {
		lg.errorf("%v", err)
		lg.Close()
		return nil, &ExitError{Code: exitStartupFailure, Err: err}
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	b := &boundSockets{lg: lg, exe: exe}
	lns, what, err := prepared.openListeners(osListenEnv(), lg)
	if err != nil {
		return fail(err)
	}
	b.lns, b.what, b.tls = lns, what, tlsOn(prepared)
	for _, l := range lns {
		fl, ok := l.(interface{ File() (*os.File, error) })
		if !ok {
			b.closeSockets()
			return fail(errors.New("uvicorn: the listener has no file descriptor that workers could inherit"))
		}
		f, err := fl.File()
		if err != nil {
			b.closeSockets()
			return fail(err)
		}
		b.files = append(b.files, f)
	}
	return b, nil
}

func (b *boundSockets) closeSockets() {
	for _, f := range b.files {
		f.Close()
	}
	for _, l := range b.lns {
		l.Close()
	}
}

// close closes the sockets and the logger.
func (b *boundSockets) close() {
	b.closeSockets()
	b.lg.Close()
}

// announce logs where the server listens (uvicorn: "Uvicorn running on ...").
func (b *boundSockets) announce() {
	what := b.what
	if b.tls && strings.HasPrefix(what, "http://") {
		what = "https://" + strings.TrimPrefix(what, "http://") // uvicorn: protocol_name
	}
	if strings.HasPrefix(what, "http") {
		b.lg.infoc(fmt.Sprintf("Uvicorn running on %s (Press CTRL+C to quit)", what),
			fmt.Sprintf("Uvicorn running on %s (Press CTRL+C to quit)", ansiStyle(what, 0, true)))
	} else {
		b.lg.infof("Uvicorn running on %s (Press CTRL+C to quit)", what)
	}
}

// superviseRun is what Run does for Workers > 1 (uvicorn: Multiprocess(config, sockets).run()
// after config.bind_socket()). cfg is the Config as given and prepared the resolved
// one, with the lines to log. It returns an *ExitError with Code 3 when a worker
// could not start (uvicorn stops the supervisor and exits with 0 then; the exit
// code is the Go addition, so that the failure is visible to whatever runs the
// program), and nil after a signal.
func superviseRun(cfg, prepared Config, plogs []logLine) (os.Signal, error) {
	b, err := bindForChildren(cfg, prepared, plogs, "--workers", "Workers > 1")
	if err != nil {
		return nil, err
	}
	defer b.close()
	lg, exe, files := b.lg, b.exe, b.files
	b.announce()

	sv := &supervisor{
		lg:        lg,
		exe:       exe,
		files:     files,
		num:       prepared.Workers,
		healthTO:  prepared.TimeoutWorkerHealthcheck,
		killAfter: shutdownLimit(prepared),
		tick:      supervisorTick,
		exitCh:    make(chan struct{}),
		queue:     make(chan os.Signal, 64),
		pen:       map[int]*penalty{},
	}
	sv.exeID, _ = statExe(exe)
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

// maxSweepFDs bounds the descriptors that closeOnExecAll looks at: one that the launcher
// left inheritable above this (or above RLIMIT_NOFILE, if that is lower) is not swept and
// would be inherited by the workers. Launchers that do that are rare enough for the bound
// to keep the sweep to a few thousand cheap system calls.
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
	// killAfter is how long a worker may take to exit after SIGTERM before SIGKILL.
	killAfter time.Duration
	exeID     exeID // the identity of exe when the supervisor started
	exeWarned exeID // the replacement that spawn has warned about
	// pen is the respawn penalty of each slot (main loop only).
	pen map[int]*penalty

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
	// A health check that waits for an answer must not hold the shutdown back.
	for _, p := range s.procsSnapshot() {
		if p != nil {
			p.abortHealth()
		}
	}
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
			p.signal(sig)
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
		p, err := s.start()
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
// is on its way out). SIGCONT goes with it: a stopped worker only acts on the SIGTERM
// once it is continued. A worker that has exited on its own (a crash) is not signalled, but
// its pipes are closed all the same: they are descriptors of this process.
func (s *supervisor) terminate(p *workerProc) {
	if p.exited() {
		p.goneAlready.Store(true)
	} else {
		p.signal(syscall.SIGTERM)
		p.signal(syscall.SIGCONT)
		s.lg.infof("Terminated child process [%d]", p.pid)
	}
	p.closePipes()
}

// kill is Process.kill: SIGKILL.
func (s *supervisor) kill(p *workerProc) {
	if p.cmd != nil {
		_ = p.cmd.Process.Kill()
	}
	p.closePipes()
}

// join is Process.join: wait until the worker has exited (and been reaped). A worker
// that has not exited killAfter after the wait began is killed (uvicorn waits for ever).
func (s *supervisor) join(p *workerProc) {
	if p.goneAlready.Load() {
		return
	}
	s.lg.infof("Waiting for child process [%d]", p.pid)
	t := time.NewTimer(s.killAfter)
	defer t.Stop()
	select {
	case <-p.done:
		return
	case <-t.C:
	}
	s.lg.errorf("Child process [%d] did not exit in %s, killing it.", p.pid, s.killAfter)
	s.kill(p)
	<-p.done
}

// Respawn backoff (a Go addition): a slot whose worker keeps dying young is restarted
// after 500 ms, 1 s, 2 s ... at most 30 s, and the delay is forgotten once a worker has
// lived for stableAfter. A worker that exits with 0 (--limit-max-requests) is replaced at
// once: that is the normal end of its life, not a crash loop.
const (
	backoffMin  = 500 * time.Millisecond
	backoffMax  = 30 * time.Second
	stableAfter = 60 * time.Second
)

// penalty is the respawn state of one slot.
type penalty struct {
	delay   time.Duration // the delay before the next start; 0 when there is none
	retryAt time.Time     // a nil slot is started again at this time
	fails   int           // consecutive failures to start (for the log)
}

func (s *supervisor) penaltyOf(idx int) *penalty {
	p := s.pen[idx]
	if p == nil {
		p = &penalty{}
		s.pen[idx] = p
	}
	return p
}

// nextDelay doubles d, from backoffMin up to backoffMax.
func nextDelay(d time.Duration) time.Duration {
	if d < backoffMin {
		return backoffMin
	}
	return min(d*2, backoffMax)
}

// start is startProc that stamps the start time.
func (s *supervisor) start() (*workerProc, error) {
	p, err := s.startProc()
	if p != nil && p.startedAt.IsZero() {
		p.startedAt = time.Now()
	}
	return p, err
}

// keepSubprocessAlive is Multiprocess.keep_subprocess_alive.
func (s *supervisor) keepSubprocessAlive() {
	if s.shouldExit.Load() {
		return
	}
	for idx, p := range s.procsSnapshot() {
		if p == nil {
			s.startSlot(idx) // an earlier start failed, or the backoff is over
			continue
		}
		if p.isAlive(s.healthTO) {
			continue
		}
		if s.shouldExit.Load() {
			return // the check was aborted by the shutdown: the worker is not hung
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
		pen := s.penaltyOf(idx)
		if p.exitCode == 0 || time.Since(p.startedAt) >= stableAfter {
			pen.delay = 0
		} else {
			pen.delay = nextDelay(pen.delay)
			s.lg.infof("Starting the next worker of this slot in %s (it died after %s).", pen.delay, time.Since(p.startedAt).Round(time.Millisecond))
		}
		pen.retryAt = time.Now().Add(pen.delay)
		s.setProcs(func(ps []*workerProc) []*workerProc {
			if idx < len(ps) {
				ps[idx] = nil
			}
			return ps
		})
		s.startSlot(idx)
	}
}

// startSlot starts the worker of an empty slot once its backoff is over. A failure to
// start is retried with the same backoff, and logged for the first attempts and then
// every tenth.
func (s *supervisor) startSlot(idx int) {
	pen := s.penaltyOf(idx)
	if time.Now().Before(pen.retryAt) {
		return
	}
	np, err := s.start()
	if err != nil {
		pen.fails++
		pen.delay = nextDelay(pen.delay)
		pen.retryAt = time.Now().Add(pen.delay)
		if pen.fails <= 3 || pen.fails%10 == 0 {
			s.lg.errorf("Could not start a worker process (attempt %d, next in %s): %v", pen.fails, pen.delay, err)
		}
		return
	}
	pen.fails = 0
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
		var idx int
		s.setProcs(func(ps []*workerProc) []*workerProc { idx = len(ps); return append(ps, nil) })
		delete(s.pen, idx)
		s.startSlot(idx) // on failure the slot stays empty and is retried with a backoff
	case syscall.SIGTTOU:
		s.lg.infof("Received SIGTTOU, decreasing number of processes.")
		if s.num <= 1 {
			s.lg.infof("Already reached one process, cannot decrease the number of processes anymore.")
			return
		}
		s.num--
		var last *workerProc
		s.setProcs(func(ps []*workerProc) []*workerProc {
			delete(s.pen, len(ps)-1)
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
		np, err := s.start()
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
		delete(s.pen, idx) // a deliberate restart: the slot starts afresh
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

	startedAt time.Time // when the worker was started

	outstanding int // pings sent that have not been answered (the supervisor goroutine only)
	closeOnce   sync.Once
	goneAlready atomic.Bool // terminate found the process exited: there is nothing to wait for
}

// abortHealth makes a health check that is waiting return at once (it fails).
func (p *workerProc) abortHealth() {
	if p.pongR != nil {
		_ = p.pongR.SetReadDeadline(time.Now())
	}
	if p.pingW != nil {
		_ = p.pingW.SetWriteDeadline(time.Now())
	}
}

// signal sends sig to the process (nothing for a process that is not real: tests).
func (p *workerProc) signal(sig syscall.Signal) {
	if p.cmd != nil {
		_ = p.cmd.Process.Signal(sig)
	}
}

// spawn starts a worker (uvicorn: get_subprocess and Process.start): the supervisor's own
// image, with its arguments.
func (s *supervisor) spawn() (*workerProc, error) {
	args := os.Args
	if len(args) == 0 {
		args = []string{s.exe}
	}
	path, own := ownImage(s.exe)
	if !own {
		s.checkExe()
	}
	return s.spawnProgram(path, args)
}

// spawnProgram starts the program at path with args (argv, including argv[0]) as a worker:
// it gets the supervisor's listeners and the health pipes (see the top of this file).
func (s *supervisor) spawnProgram(path string, args []string) (*workerProc, error) {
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

	cmd := &exec.Cmd{
		Path:       path,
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

// checkExe warns, once per replacement, that the file the workers are started from is not
// the one the supervisor started from (where ownImage cannot run the old image).
func (s *supervisor) checkExe() {
	id, err := statExe(s.exe)
	switch {
	case err != nil:
		if s.exeWarned != (exeID{missing: true}) {
			s.exeWarned = exeID{missing: true}
			s.lg.warnf("The executable %s cannot be examined (%v): the workers may not start.", s.exe, err)
		}
	case id != s.exeID && id != s.exeWarned:
		s.exeWarned = id
		s.lg.warnf("The executable %s has been replaced since the supervisor started: the workers now run the new file, "+
			"and the supervisor keeps its own version until it is restarted.", s.exe)
	}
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
