//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !windows

package uvicorn

import "os"

// isTerminal is false where there is no isatty implementation here: colors
// then need --use-colors.
func isTerminal(*os.File) bool { return false }
