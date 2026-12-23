//go:build unix && !linux

package uvicorn

// ownImage returns the path of the supervisor's executable: only Linux can run the image
// that is running when its file has been replaced, so elsewhere a worker is whatever the
// path names when it is started (spawn warns when the file is not the one the supervisor
// started from).
func ownImage(exe string) (path string, own bool) { return exe, false }
