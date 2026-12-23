//go:build unix

package responses

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// test_file_response_fifo_raises_error and
// test_file_response_non_regular_opened_file_raises_error: opening a FIFO must
// not block, and a device is not a file.
func TestFileResponseNotRegularFile(t *testing.T) {
	t.Parallel()
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	for _, path := range []string{fifo, os.DevNull} {
		done := make(chan error, 1)
		go func() {
			_, err := fileDo(t, &FileResponse{Path: path}, http.MethodGet)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "is not a file") {
				t.Errorf("%s: err = %v", path, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: WriteResponse blocked", path)
		}
		if _, err := fileDo(t, &FileResponse{Path: path}, http.MethodHead); err == nil || !strings.Contains(err.Error(), "is not a file") {
			t.Errorf("HEAD %s: err = %v", path, err)
		}
	}
}

// test_file_response_unreadable_file_raises_permission_error
func TestFileResponseUnreadable(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	path := writeTemp(t, "secret.txt", "secret")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o600)
	rec, err := fileDo(t, NewFileResponse(path), http.MethodGet)
	if !errors.Is(err, fs.ErrPermission) || len(rec.Header()) != 0 {
		t.Errorf("err = %v, headers %v", err, rec.Header())
	}
}

// test_file_response_stats_opened_file_descriptor: the headers describe the
// file that was opened, even when the path was replaced meanwhile. Here the
// replacement happens before WriteResponse, so the check is that the size and
// the body agree.
func TestFileResponseSizeMatchesOpenedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "target.txt")
	other := filepath.Join(dir, "other.txt")
	os.WriteFile(path, []byte("original"), 0o644)
	os.WriteFile(other, []byte("replaced-with-longer-content"), 0o644)
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	rec := fileDoMust(t, NewFileResponse(path), http.MethodGet)
	if rec.Body.String() != "replaced-with-longer-content" || rec.Header().Get("Content-Length") != "28" {
		t.Errorf("body %q, headers %v", rec.Body, rec.Header())
	}
}
