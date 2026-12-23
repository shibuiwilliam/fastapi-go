//go:build unix

package uvicorn

import (
	"os"
	"syscall"
)

// exeID identifies a file: device, inode and modification time.
type exeID struct {
	dev, ino uint64
	mtime    int64 // UnixNano
	missing  bool  // the file could not be examined (a marker, not an identity)
}

// statExe returns the identity of the file at path.
func statExe(path string) (exeID, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return exeID{}, err
	}
	id := exeID{mtime: fi.ModTime().UnixNano()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		id.dev, id.ino = uint64(st.Dev), uint64(st.Ino) //nolint:unconvert // the types differ by platform
	}
	return id, nil
}
