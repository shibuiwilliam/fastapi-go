//go:build windows

package uvicorn

import (
	"os"
	"syscall"
)

// isTerminal reports whether f is a console. Like uvicorn, it does not enable
// virtual terminal processing: an old console that does not understand ANSI
// escapes needs --no-use-colors.
func isTerminal(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
