//go:build unix

package responses

import (
	"os"
	"syscall"
)

// openOSFile opens path for reading without blocking on a FIFO (Starlette's
// _open_regular_file passes O_NONBLOCK for the same reason); the caller
// checks that the file is regular.
func openOSFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
