//go:build unix

package uvicorn

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// minReloadPoll bounds the interval of the poller from below: --reload-delay 0 would walk
// the tree in a loop.
const minReloadPoll = 10 * time.Millisecond

// reloadRun is Reload for a prepared Config (uvicorn: ChangeReload(config, target, sockets).run()
// after config.bind_socket()). It returns nil after a signal, and an *ExitError with Code 3
// when the reloader cannot start.
func reloadRun(cfg, prepared Config, plogs []logLine, t ReloadTarget) (os.Signal, error) {
	b, err := bindForChildren(cfg, prepared, plogs, "--reload", "Reload")
	if err != nil {
		return nil, err
	}
	defer b.close()
	lg := b.lg
	cwd, err := os.Getwd()
	if err != nil {
		lg.errorf("%v", err)
		return nil, &ExitError{Code: exitStartupFailure, Err: err}
	}
	plan := planReload(prepared, cwd)
	if plan.warning != "" {
		lg.warnf("%s", plan.warning)
	}
	dirs := slices.Clone(plan.dirs)
	sort.Strings(dirs)
	lg.infof("Will watch for changes in these directories: %s", pyList(dirs))
	b.announce()

	tmp, err := os.MkdirTemp("", "fastapi-go-reload-")
	if err != nil {
		lg.errorf("%v", err)
		return nil, &ExitError{Code: exitStartupFailure, Err: err}
	}
	defer os.RemoveAll(tmp)

	if t.Build == nil {
		t.Build = GoBuild(".")
	}
	path := t.Path
	if path == "" {
		path = b.exe
	}
	args := t.Args
	if args == nil && len(os.Args) > 1 {
		args = os.Args[1:]
	}
	argv0 := path
	if len(os.Args) > 0 && t.Path == "" {
		argv0 = os.Args[0]
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sv := &supervisor{
		lg:        lg,
		exe:       b.exe,
		files:     b.files,
		num:       1,
		healthTO:  prepared.TimeoutWorkerHealthcheck,
		killAfter: shutdownLimit(prepared),
		tick:      supervisorTick,
		exitCh:    make(chan struct{}),
		queue:     make(chan os.Signal, 64),
		pen:       map[int]*penalty{},
	}
	r := &reloader{
		sv:      sv,
		build:   t.Build,
		tmp:     tmp,
		cur:     path,
		argv:    append([]string{argv0}, args...),
		ctx:     ctx,
		cwd:     cwd,
		watcher: newPollWatcher(plan.dirs, plan.excludeDirs, plan.filter),
		delay:   max(prepared.ReloadDelay, minReloadPoll),
	}
	sv.startProc = func() (*workerProc, error) { return sv.spawnProgram(r.cur, r.argv) }

	sigs := cfg.Signals
	if sigs == nil {
		ch := make(chan os.Signal, 64)
		signal.Notify(ch, supervisorSignals...)
		defer signal.Stop(ch)
		sigs = ch
	}
	return nil, r.run(sigs, cancel)
}

// reloader is uvicorn's BaseReload over a supervisor with one worker: the supervisor
// provides the signals, the logging and the stopping of the child.
type reloader struct {
	sv      *supervisor
	build   func(ctx context.Context, out string) error
	tmp     string   // the directory of the builds
	cur     string   // the program that the child runs, or runs next
	argv    []string // its argv
	gen     int      // the number of builds
	ctx     context.Context
	cwd     string
	watcher *pollWatcher
	delay   time.Duration
}

// current is the child, nil when there is none.
func (r *reloader) current() *workerProc {
	if ps := r.sv.procsSnapshot(); len(ps) > 0 {
		return ps[0]
	}
	return nil
}

func (r *reloader) setChild(p *workerProc) {
	r.sv.setProcs(func([]*workerProc) []*workerProc { return []*workerProc{p} })
}

// run is BaseReload.run. sigs delivers the signals; cancelBuild cancels the context of the
// builds once the reloader is asked to stop.
func (r *reloader) run(sigs <-chan os.Signal, cancelBuild context.CancelFunc) error {
	sv := r.sv
	pid := os.Getpid()
	sv.lg.infoc(fmt.Sprintf("Started reloader process [%d] using StatReload", pid),
		fmt.Sprintf("Started reloader process [%s] using %s", ansiStyle(strconv.Itoa(pid), 36, true), ansiStyle("StatReload", 36, true)))

	stopSignals := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { // the signals take effect at once, also while a build runs
		for {
			select {
			case <-stopSignals:
				return
			case sig := <-sigs:
				sv.dispatch(sig)
			}
		}
	})
	wg.Go(func() {
		select {
		case <-sv.exitCh:
			cancelBuild()
		case <-stopSignals:
		}
	})
	defer func() {
		close(stopSignals)
		wg.Wait()
	}()

	r.watcher.poll() // the baseline
	p, err := sv.start()
	if err != nil {
		sv.lg.errorf("Could not start the program: %v", err)
		return &ExitError{Code: exitStartupFailure, Err: err}
	}
	r.setChild(p)

	tick := time.NewTicker(r.delay)
	defer tick.Stop()
	var (
		pending  []string // what changed, until the files are quiet
		reported *workerProc
	)
loop:
	for !sv.shouldExit.Load() {
		var childExit <-chan struct{}
		child := r.current()
		if child != nil && child != reported {
			childExit = child.done
		}
		select {
		case <-sv.exitCh:
			break loop
		case sig := <-sv.queue:
			if sig == syscall.SIGHUP {
				sv.lg.infof("Received SIGHUP, reloading.")
				pending = nil
				r.reload(nil)
			} else {
				sv.lg.debugf("Received signal %s, but no handler is defined for it.", signalName(sig))
			}
		case <-childExit:
			reported = child
			if child.exitCode >= 0 {
				sv.lg.warnf("Child process [%d] exited with code %d; it is started again when a file changes.", child.pid, child.exitCode)
			} else {
				sv.lg.warnf("Child process [%d] was ended by a signal; it is started again when a file changes.", child.pid)
			}
		case <-tick.C:
			// A change is acted on once a poll sees none after it: an editor or a
			// formatter that writes many files makes one restart, not many.
			if changes := r.watcher.poll(); len(changes) > 0 {
				pending = mergeSorted(pending, changes)
			} else if len(pending) > 0 {
				changed := pending
				pending = nil
				r.reload(changed)
			}
		}
	}

	sv.terminateAll()
	sv.joinAll()
	sv.lg.infoc(fmt.Sprintf("Stopping reloader process [%d]", pid),
		fmt.Sprintf("Stopping reloader process [%s]", ansiStyle(strconv.Itoa(pid), 36, true)))
	return nil
}

// reload builds the program again and, when that works, replaces the child with one that
// runs it (BaseReload.restart; uvicorn has nothing to build). changed are the files that
// triggered it, logged like uvicorn does; nil after SIGHUP.
func (r *reloader) reload(changed []string) {
	sv := r.sv
	if sv.shouldExit.Load() {
		return
	}
	if len(changed) > 0 {
		shown := make([]string, len(changed))
		for i, p := range changed {
			shown[i] = displayPath(p, r.cwd)
		}
		sv.lg.warnf("StatReload detected changes in %s. Reloading...", strings.Join(shown, ", "))
	}
	// A new file for every build: the file of a running program cannot be written to
	// (ETXTBSY), and the old one is needed until its child has stopped.
	r.gen++
	out := filepath.Join(r.tmp, "app-"+strconv.Itoa(r.gen))
	if err := r.build(r.ctx, out); err != nil {
		_ = os.Remove(out)
		if r.ctx.Err() != nil || sv.shouldExit.Load() {
			return
		}
		if c := r.current(); c != nil && !c.exited() {
			sv.lg.errorf("Build failed, keeping the running version:\n%v", err)
		} else {
			sv.lg.errorf("Build failed, waiting for the next change:\n%v", err)
		}
		return
	}
	if old := r.current(); old != nil {
		sv.terminate(old)
		sv.join(old)
	}
	if sv.shouldExit.Load() {
		return // asked to stop while the old child was stopping: the stop starts nothing new
	}
	prev := r.cur
	r.cur = out
	if filepath.Dir(prev) == r.tmp {
		_ = os.Remove(prev)
	}
	p, err := sv.start()
	if err != nil {
		sv.lg.errorf("Could not start the new program: %v", err)
		r.setChild(nil)
		return
	}
	r.setChild(p)
}

// displayPath is basereload._display_path: the path relative to the working directory when
// it is inside it, quoted.
func displayPath(p, cwd string) string {
	if rel, err := filepath.Rel(cwd, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "'" + rel + "'"
	}
	return "'" + p + "'"
}

// mergeSorted is the union of two sorted lists of paths, sorted.
func mergeSorted(a, b []string) []string {
	out := slices.Concat(a, b)
	sort.Strings(out)
	return slices.Compact(out)
}
