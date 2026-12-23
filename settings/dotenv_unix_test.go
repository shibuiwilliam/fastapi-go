//go:build unix

package settings

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestEnvFileOnlyRegularFiles(t *testing.T) {
	t.Parallel()
	type S struct {
		A string `default:"dflt"`
	}
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo.env")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo:", err)
	}
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	notDir := filepath.Join(dir, "file")
	if err := os.WriteFile(notDir, []byte("A=file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.env")
	if err := os.Symlink(notDir, link); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// a FIFO must not block Load (opening one for reading would)
		s, err := Load[S](EnvFile(fifo, loop, filepath.Join(notDir, "child")), Environ(nil))
		if err != nil || s.A != "dflt" {
			t.Errorf("irregular files: %+v, %v", s, err)
		}
		// a symbolic link to a regular file is followed
		s, err = Load[S](EnvFile(link), Environ(nil))
		if err != nil || s.A != "file" {
			t.Errorf("symlink: %+v, %v", s, err)
		}
	}()
	<-done
}
