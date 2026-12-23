//go:build unix

package uvicorn

import (
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// The decisions of the supervisor that do not need a process: the respawn backoff and
// the bounded join, on fake workers and the fake clock of testing/synctest.

func testSupervisor(t *testing.T) (*supervisor, *syncBuf) {
	t.Helper()
	logs := &syncBuf{}
	lg, err := newLogger(logSpec{}, logEnv{stderr: logs, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lg.Close() })
	return &supervisor{
		lg: lg, healthTO: time.Second, killAfter: 35 * time.Second, tick: supervisorTick,
		exitCh: make(chan struct{}), queue: make(chan os.Signal, 8), pen: map[int]*penalty{},
	}, logs
}

// fakeWorker is a worker that has exited already, with the given exit code, that was
// started age ago.
func fakeWorker(pid, code int, age time.Duration) *workerProc {
	p := &workerProc{pid: pid, exitCode: code, done: make(chan struct{}), startedAt: time.Now().Add(-age)}
	close(p.done)
	return p
}

// A slot whose worker dies young is started again after 500 ms, 1 s, 2 s ... at most 30 s.
func TestRespawnBackoffGrowsAndIsCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := testSupervisor(t)
		var starts []time.Time
		s.startProc = func() (*workerProc, error) {
			starts = append(starts, time.Now())
			return fakeWorker(len(starts), 1, 0), nil // dies at once
		}
		s.procs = []*workerProc{nil}
		t0 := time.Now()
		for time.Since(t0) < 3*time.Minute {
			s.keepSubprocessAlive()
			time.Sleep(100 * time.Millisecond)
		}
		// The worker started at one poll is seen dead at the next (100 ms later), and the
		// delay counts from then.
		delays := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second,
			8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
		if len(starts) < len(delays)+1 {
			t.Fatalf("only %d starts", len(starts))
		}
		for i, d := range delays {
			if gap, want := starts[i+1].Sub(starts[i]), d+100*time.Millisecond; gap != want {
				t.Errorf("gap %d = %v, want %v", i, gap, want)
			}
		}
	})
}

// A worker that lived for a minute, or that exited with 0 (--limit-max-requests), is
// replaced at once, and the delay is forgotten.
func TestRespawnIsImmediateAfterAStableOrCleanExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for name, w := range map[string]*workerProc{
			"stable":     fakeWorker(10, 1, 2*stableAfter),
			"clean exit": fakeWorker(11, 0, 0),
		} {
			s, _ := testSupervisor(t)
			s.pen[0] = &penalty{delay: 30 * time.Second}
			n := 0
			s.startProc = func() (*workerProc, error) { n++; return fakeWorker(100+n, 1, 0), nil }
			s.procs = []*workerProc{w}
			s.keepSubprocessAlive()
			if n != 1 || s.pen[0].delay != 0 {
				t.Errorf("%s: %d starts, delay %v: want a start at once and no delay", name, n, s.pen[0].delay)
			}
		}
	})
}

// A start that fails is retried with the backoff, and is logged for the first attempts
// and then every tenth, not on every try.
func TestFailedStartsAreRetriedAndLogsThinned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, logs := testSupervisor(t)
		attempts := 0
		s.startProc = func() (*workerProc, error) {
			attempts++
			return nil, fmt.Errorf("fork: resource temporarily unavailable")
		}
		s.procs = []*workerProc{nil}
		t0 := time.Now()
		for time.Since(t0) < 10*time.Minute {
			s.keepSubprocessAlive()
			time.Sleep(100 * time.Millisecond)
		}
		lines := strings.Count(logs.String(), "Could not start a worker process")
		if attempts < 20 || lines < 4 || lines > attempts/3 {
			t.Errorf("%d attempts, %d log lines", attempts, lines)
		}
		// The slot starts as soon as the system lets it.
		s.startProc = func() (*workerProc, error) { return fakeWorker(1, 1, 0), nil }
		time.Sleep(time.Minute)
		s.keepSubprocessAlive()
		if s.procs[0] == nil {
			t.Error("the slot stayed empty")
		}
	})
}

// A worker that does not exit after SIGTERM is killed after killAfter, and not before.
func TestJoinKillsAWorkerThatStaysAfterTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, logs := testSupervisor(t)
		p := &workerProc{pid: 7, done: make(chan struct{})}
		joined := make(chan struct{})
		start := time.Now()
		go func() { s.join(p); close(joined) }()
		time.Sleep(34 * time.Second)
		synctest.Wait()
		if strings.Contains(logs.String(), "killing it") {
			t.Fatal("killed before the limit")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !strings.Contains(logs.String(), "Child process [7] did not exit in 35s, killing it.") {
			t.Fatalf("not killed at the limit (%v):\n%s", time.Since(start), logs.String())
		}
		close(p.done) // the kill took effect
		<-joined
	})
}

func TestShutdownLimit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		grace time.Duration
		want  time.Duration
	}{
		{0, 35 * time.Second}, // no graceful timeout: 30 s
		{10 * time.Second, 15 * time.Second},
		{-time.Second, 5 * time.Second}, // "0 seconds"
	}
	for _, tt := range tests {
		if got := shutdownLimit(Config{TimeoutGracefulShutdown: tt.grace}); got != tt.want {
			t.Errorf("shutdownLimit(%v) = %v, want %v", tt.grace, got, tt.want)
		}
	}
}

func TestNextDelay(t *testing.T) {
	t.Parallel()
	d := time.Duration(0)
	var got []time.Duration
	for range 9 {
		d = nextDelay(d)
		got = append(got, d)
	}
	want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("step %d = %v, want %v", i, got[i], want[i])
		}
	}
}

// What a worker takes as a listener must be a stream socket that listens.
func TestCheckListenerFD(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := checkListenerFD(int(f.Fd())); err != nil {
		t.Errorf("a listening socket: %v", err)
	}
	// A pipe, a socket that does not listen, a datagram socket, and a closed descriptor.
	pr, pw, _ := os.Pipe()
	defer pr.Close()
	defer pw.Close()
	idle, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(idle)
	dgram, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(dgram)
	bad := map[string]int{"pipe": int(pr.Fd()), "datagram socket": dgram, "closed": 1 << 20}
	if _, err := syscall.GetsockoptInt(int(f.Fd()), syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN); err == nil {
		bad["idle stream socket"] = idle // only where the system tells whether a socket listens
	}
	for name, fd := range bad {
		if err := checkListenerFD(fd); err == nil {
			t.Errorf("%s was accepted as a listener", name)
		}
	}
}
