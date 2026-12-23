package multipart

import (
	"io"
	"os"
	"runtime"
	"testing"
)

func TestFileSpoolAndClose(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := newConfig([]Option{WithSpoolMaxSize(8), WithTempDir(dir)})
	f := newFile("x.bin", nil, cfg)
	if _, err := f.Write([]byte("12345")); err != nil || !f.InMemory() {
		t.Fatalf("first write: %v inMemory=%v", err, f.InMemory())
	}
	if _, err := f.Write([]byte("678")); err != nil || !f.InMemory() {
		t.Fatalf("second write: %v inMemory=%v", err, f.InMemory())
	}
	if _, err := f.Write([]byte("9")); err != nil || f.InMemory() {
		t.Fatalf("third write: %v inMemory=%v", err, f.InMemory())
	}
	if f.Size() != 9 {
		t.Errorf("size = %d", f.Size())
	}
	if _, err := f.Seek(2, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	if string(b) != "3456789" {
		t.Errorf("read = %q", b)
	}
	if off, err := f.Seek(-3, io.SeekEnd); err != nil || off != 6 {
		t.Errorf("seek end = %d %v", off, err)
	}
	if off, err := f.Seek(1, io.SeekCurrent); err != nil || off != 7 {
		t.Errorf("seek cur = %d %v", off, err)
	}
	if _, err := f.Seek(-1, io.SeekStart); err == nil {
		t.Error("negative seek accepted")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if _, err := f.Read(make([]byte, 1)); err == nil {
		t.Error("read after close succeeded")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("temp files left: %d", len(ents))
	}
}

// Write appends; the read offset is independent and starts at 0, so a parsed
// file can be read without seeking (Starlette seeks to 0 after parsing).
func TestFileWriteDoesNotMoveReadOffset(t *testing.T) {
	t.Parallel()
	f := newFile("", nil, newConfig(nil))
	f.Write([]byte("hello"))
	f.Write([]byte(" world"))
	b, err := io.ReadAll(f)
	if err != nil || string(b) != "hello world" {
		t.Errorf("read = %q %v", b, err)
	}
	if n, err := f.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Errorf("read at end = %d %v", n, err)
	}
}

func TestFileHeadersAndContentType(t *testing.T) {
	t.Parallel()
	f := newFile("a", []Header{{"x", "1"}, {"content-type", "text/plain"}, {"content-type", "other"}}, newConfig(nil))
	if f.ContentType() != "text/plain" {
		t.Errorf("content type = %q", f.ContentType())
	}
}

// The in-memory buffer never grows past the spool size (growth is doubled but
// clamped), so a file near the limit does not allocate up to 2x the limit.
func TestFileMemoryGrowthClamped(t *testing.T) {
	t.Parallel()
	f := newFile("", nil, newConfig([]Option{WithSpoolMaxSize(1000)}))
	for _, n := range []int{600, 300, 100} {
		if _, err := f.Write(make([]byte, n)); err != nil {
			t.Fatal(err)
		}
		if cap(f.mem) > 1000 {
			t.Fatalf("after write of %d: cap = %d > spool size 1000", n, cap(f.mem))
		}
	}
	if !f.InMemory() || f.Size() != 1000 {
		t.Errorf("inMemory=%v size=%d", f.InMemory(), f.Size())
	}
}

// A failed rollover leaves the file intact and in memory.
func TestFileRolloverFailureKeepsState(t *testing.T) {
	t.Parallel()
	f := newFile("", nil, newConfig([]Option{WithSpoolMaxSize(4), WithTempDir("/nonexistent-dir-for-multipart-test/x")}))
	if _, err := f.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("defgh")); err == nil {
		t.Fatal("rollover into a missing directory succeeded")
	}
	if !f.InMemory() || f.Size() != 3 {
		t.Fatalf("state after failure: inMemory=%v size=%d", f.InMemory(), f.Size())
	}
	b, _ := io.ReadAll(f)
	if string(b) != "abc" {
		t.Errorf("content = %q", b)
	}
	if err := f.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}

// Like SpooledTemporaryFile(max_size=0), a spool size of zero or less never spills.
func TestSpoolSizeZeroNeverSpills(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, -1} {
		f := newFile("", nil, newConfig([]Option{WithSpoolMaxSize(n), WithTempDir("/nonexistent-dir-for-multipart-test/x")}))
		if _, err := f.Write(make([]byte, 3<<20)); err != nil || !f.InMemory() {
			t.Errorf("spool %d: err=%v inMemory=%v", n, err, f.InMemory())
		}
	}
}

// Detach hands the content (memory or the temporary file) to the caller and
// leaves the File closed, so Form.Close afterwards neither frees it twice nor
// removes what the caller now owns.
func TestFileDetach(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := newConfig([]Option{WithSpoolMaxSize(4), WithTempDir(dir)})

	mem := newFile("m", nil, cfg)
	mem.Write([]byte("abc"))
	data, f, _, ok := mem.Detach()
	if !ok || f != nil || string(data) != "abc" {
		t.Fatalf("memory Detach = %q, %v, %v", data, f, ok)
	}
	if _, _, _, ok := mem.Detach(); ok {
		t.Error("second Detach succeeded")
	}
	if err := mem.Close(); err != nil {
		t.Errorf("Close after Detach: %v", err)
	}

	spilled := newFile("s", nil, cfg)
	spilled.Write([]byte("0123456789"))
	if spilled.InMemory() {
		t.Fatal("did not spill")
	}
	data, f, unlinked, ok := spilled.Detach()
	if !ok || data != nil || f == nil || unlinked != (runtime.GOOS != "windows") {
		t.Fatalf("spilled Detach = %q, %v, %v", data, f, ok)
	}
	if err := spilled.Close(); err != nil {
		t.Errorf("Close after Detach: %v", err)
	}
	// The file is still open and holds the content, readable from the start.
	b, err := io.ReadAll(f)
	if err != nil || string(b) != "0123456789" {
		t.Errorf("detached file = %q, %v", b, err)
	}
	if err := f.Close(); err != nil {
		t.Error(err)
	}

	closed := newFile("c", nil, cfg)
	closed.Close()
	if _, _, _, ok := closed.Detach(); ok {
		t.Error("Detach of a closed file succeeded")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("temp files left: %d", len(ents))
	}
}
