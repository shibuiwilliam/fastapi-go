//go:build !unix

package uvicorn

import (
	"net"
	"os"
	"runtime"
)

// workersSupported says that --workers works on this platform: it does not where
// a process cannot hand a listening socket to another one the way Unix does.
const workersSupported = false

// workerLink is never made here.
type workerLink struct{}

func inWorker() bool                                      { return false }
func takeWorker() (*workerLink, error)                    { return nil, nil }
func (w *workerLink) listener() net.Listener              { return nil }
func (w *workerLink) close()                              {}
func (w *workerLink) serveHealth(<-chan struct{}, func()) {}

func superviseRun(cfg, prepared Config, plogs []logLine) (os.Signal, error) {
	return nil, &ConfigError{Option: "--workers", Msg: "Workers > 1 is not supported on " + runtime.GOOS + "."}
}
