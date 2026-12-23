//go:build unix

package staticfiles_test

import (
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

// A FIFO (or any special file) is not a file: 404, and the request does not
// block opening it.
func TestSpecialFilesAre404(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if err := os.Symlink("pipe", filepath.Join(dir, "pipe_link")); err != nil {
		t.Skip(err)
	}
	for _, h := range []http.Handler{
		staticfiles.New(staticfiles.Dir(dir)),
		staticfiles.New(staticfiles.Dir(dir), staticfiles.FollowSymlinks(true)),
		staticfiles.New(staticfiles.Dir(dir), staticfiles.HTML(true)),
	} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			for _, p := range []string{"/pipe", "/pipe_link"} {
				for _, m := range []string{"GET", "HEAD"} {
					if res := do(t, h, m, p); res.StatusCode != 404 {
						t.Errorf("%s %s: status = %d", m, p, res.StatusCode)
					}
				}
			}
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("request for a FIFO blocks")
		}
	}
}
