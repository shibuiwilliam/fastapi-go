//go:build unix

package uvicorn

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// raiseSignal ends the process with sig's default action, as uvicorn's
// signal.raise_signal does after the shutdown: the parent then sees a process
// that was killed by the signal. It returns only when the signal did not end
// the process (it is ignored, e.g. inherited as SIG_IGN).
func raiseSignal(sig os.Signal) {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return
	}
	signal.Reset(s)
	_ = syscall.Kill(os.Getpid(), s)
	// The signal is delivered to any thread of the process, so it may arrive a
	// moment after kill returns; wait for it rather than exit first.
	time.Sleep(500 * time.Millisecond)
}
