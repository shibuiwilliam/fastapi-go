//go:build linux

package uvicorn

import "os"

// ownImage returns what to execute to run the supervisor's own image again and whether
// that is certain. On Linux /proc/self/exe is the running image even after the file was
// replaced or deleted by a deploy (os.Executable would then name "path (deleted)" or the
// new file), so a respawn or a SIGHUP makes a worker of the same version as the
// supervisor.
func ownImage(exe string) (path string, own bool) {
	if _, err := os.Stat("/proc/self/exe"); err == nil {
		return "/proc/self/exe", true
	}
	return exe, false // /proc is not mounted
}
