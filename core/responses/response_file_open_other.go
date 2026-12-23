//go:build !unix

package responses

import "os"

// openOSFile opens path for reading. Without O_NONBLOCK a FIFO could block
// the open, so anything that is not a regular file is rejected beforehand.
func openOSFile(path string) (*os.File, error) {
	if st, err := os.Stat(path); err == nil && !st.Mode().IsRegular() {
		return nil, errNotRegular
	}
	return os.Open(path)
}
