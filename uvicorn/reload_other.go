//go:build !unix

package uvicorn

import (
	"os"
	"runtime"
)

func reloadRun(cfg, prepared Config, plogs []logLine, t ReloadTarget) (os.Signal, error) {
	return nil, &ConfigError{Option: "--reload", Msg: "Reload is not supported on " + runtime.GOOS + ": a process cannot hand a listening socket to another one the way Unix does."}
}
