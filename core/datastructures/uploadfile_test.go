package datastructures

import (
	"bytes"
	"errors"
	"io"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Behaviour taken from Starlette's UploadFile tests (test_upload_file_file_input,
// test_uploadfile_rolling) and SpooledTemporaryFile semantics.

func readAllString(t *testing.T, f *UploadFile) string {
	t.Helper()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUploadFileReadWriteSeek(t *testing.T) {
	t.Parallel()
	f := NewUploadFile("file", nil)
	if f.Filename != "file" {
		t.Errorf("Filename = %q", f.Filename)
	}
	if got := readAllString(t, f); got != "" {
		t.Errorf("empty file read %q", got)
	}
	if n, err := f.Write([]byte("data")); n != 4 || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if f.Size != 4 {
		t.Errorf("Size = %d", f.Size)
	}
	if got := readAllString(t, f); got != "" {
		t.Errorf("read at EOF = %q", got)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if got := readAllString(t, f); got != "data" {
		t.Errorf("read = %q", got)
	}
	f.Write([]byte(" and more data!"))
	if f.Size != 19 {
		t.Errorf("Size = %d, want 19", f.Size)
	}
	if got := readAllString(t, f); got != "" {
		t.Errorf("read at EOF = %q", got)
	}
	f.Seek(0, io.SeekStart)
	if got := readAllString(t, f); got != "data and more data!" {
		t.Errorf("read = %q", got)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Errorf("second Close = %v", err)
	}
	if _, err := f.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Read after Close = %v, want os.ErrClosed", err)
	}
	if _, err := f.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Write after Close = %v, want os.ErrClosed", err)
	}
	if _, err := f.Seek(0, io.SeekStart); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Seek after Close = %v, want os.ErrClosed", err)
	}
}

func TestUploadFileOverwriteKeepsSize(t *testing.T) {
	t.Parallel()
	f := NewUploadFile("f", nil)
	defer f.Close()
	f.Write([]byte("hello"))
	f.Seek(1, io.SeekStart)
	f.Write([]byte("EL"))
	if f.Size != 5 {
		t.Errorf("Size = %d, want 5 (overwrite does not grow the file)", f.Size)
	}
	b, err := f.ReadAll()
	if err != nil || string(b) != "hELlo" {
		t.Errorf("ReadAll = %q, %v", b, err)
	}
}

func TestUploadFileSeekBounds(t *testing.T) {
	t.Parallel()
	f := NewUploadFile("f", nil)
	defer f.Close()
	f.Write([]byte("0123456789"))
	for _, tt := range []struct {
		off    int64
		whence int
		want   int64
		err    bool
	}{
		{3, io.SeekStart, 3, false},
		{2, io.SeekCurrent, 5, false},
		{-1, io.SeekEnd, 9, false},
		{0, io.SeekEnd, 10, false},
		{-1, io.SeekStart, 0, true},
		{0, 99, 0, true},
	} {
		got, err := f.Seek(tt.off, tt.whence)
		if (err != nil) != tt.err || (err == nil && got != tt.want) {
			t.Errorf("Seek(%d, %d) = %d, %v", tt.off, tt.whence, got, err)
		}
	}
}

func TestUploadFileRolling(t *testing.T) {
	for _, tt := range []struct {
		name    string
		maxMem  int64
		rolled1 bool // after the first write ("data")
	}{
		{"rolled", 1, true},
		{"unrolled", 1024, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TMPDIR", t.TempDir())
			f := NewUploadFile("file", nil, UploadSpoolMax(tt.maxMem))
			if got := readAllString(t, f); got != "" {
				t.Errorf("read = %q", got)
			}
			f.Write([]byte("data"))
			if f.InMemory() == tt.rolled1 {
				t.Errorf("InMemory = %v after first write", f.InMemory())
			}
			if f.Size != 4 {
				t.Errorf("Size = %d", f.Size)
			}
			if got := readAllString(t, f); got != "" {
				t.Errorf("read = %q", got)
			}
			f.Seek(0, io.SeekStart)
			if got := readAllString(t, f); got != "data" {
				t.Errorf("read = %q", got)
			}
			f.Write([]byte(" more"))
			if f.Size != 9 {
				t.Errorf("Size = %d", f.Size)
			}
			f.Seek(0, io.SeekStart)
			if got := readAllString(t, f); got != "data more" {
				t.Errorf("read = %q", got)
			}
			path := f.tmpPath()
			if tt.rolled1 {
				if path == "" {
					t.Fatal("rolled file has no temporary file")
				}
				if _, err := os.Stat(path); err != nil {
					t.Errorf("temporary file missing: %v", err)
				}
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if path != "" {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("temporary file %s must be removed on Close (stat err = %v)", path, err)
				}
			}
		})
	}
}

func TestUploadFileDefaultThreshold(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	f := NewUploadFile("big", nil)
	defer f.Close()
	chunk := bytes.Repeat([]byte("x"), 1<<20)
	f.Write(chunk) // exactly 1 MiB stays in memory (SpooledTemporaryFile rolls when tell() > max_size)
	if !f.InMemory() {
		t.Error("1 MiB must stay in memory")
	}
	f.Write([]byte("y"))
	if f.InMemory() {
		t.Error("more than 1 MiB must be spooled to disk")
	}
	if f.Size != 1<<20+1 {
		t.Errorf("Size = %d", f.Size)
	}
	b, err := f.ReadAll()
	if err != nil || len(b) != 1<<20+1 || b[len(b)-1] != 'y' || !strings.HasPrefix(string(b), "xxx") {
		t.Errorf("ReadAll len=%d err=%v", len(b), err)
	}
}

func TestUploadFileReadAllRestoresPosition(t *testing.T) {
	t.Parallel()
	f := NewUploadFile("f", nil)
	defer f.Close()
	f.Write([]byte("abcdef"))
	f.Seek(2, io.SeekStart)
	b, err := f.ReadAll()
	if err != nil || string(b) != "abcdef" {
		t.Fatalf("ReadAll = %q, %v", b, err)
	}
	rest := make([]byte, 10)
	n, _ := f.Read(rest)
	if string(rest[:n]) != "cdef" {
		t.Errorf("position not restored: read %q", rest[:n])
	}
}

func TestUploadFileContentType(t *testing.T) {
	t.Parallel()
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "text/plain")
	f := NewUploadFile("a.txt", h)
	if f.ContentType() != "text/plain" {
		t.Errorf("ContentType = %q", f.ContentType())
	}
	if NewUploadFile("x", nil).ContentType() != "" {
		t.Error("nil header must give an empty content type")
	}
}

func BenchmarkUploadFileWriteMemory(b *testing.B) {
	data := bytes.Repeat([]byte("x"), 4096)
	b.ReportAllocs()
	for b.Loop() {
		f := NewUploadFile("f", nil)
		for range 16 {
			f.Write(data)
		}
		f.Close()
	}
}

// One huge Write must go straight to the temporary file instead of first
// growing the in-memory buffer to the full size.
func TestUploadFileHugeWriteSkipsMemory(t *testing.T) {
	dir := t.TempDir()
	f := NewUploadFile("big", nil, UploadSpoolDir(dir))
	defer f.Close()
	if _, err := f.Write(bytes.Repeat([]byte("z"), 8<<20)); err != nil {
		t.Fatal(err)
	}
	if f.InMemory() {
		t.Fatal("8 MiB must be spooled to disk")
	}
	if cap(f.mem) != 0 {
		t.Errorf("in-memory buffer of %d bytes was allocated", cap(f.mem))
	}
	if f.Size != 8<<20 {
		t.Errorf("Size = %d", f.Size)
	}
	if got, _ := f.ReadAll(); len(got) != 8<<20 {
		t.Errorf("ReadAll = %d bytes", len(got))
	}
}

func TestUploadFileSpoolDir(t *testing.T) {
	dir := t.TempDir()
	f := NewUploadFile("f", nil, UploadSpoolDir(dir), UploadSpoolMax(4))
	f.Write([]byte("0123456789"))
	path := f.tmpPath()
	if filepath.Dir(path) != dir {
		t.Errorf("temporary file %q is not in %q", path, dir)
	}
	f.Close()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("leftover files: %v", entries)
	}
}

// In file mode the position and size are tracked without extra syscalls; they
// must still agree with the file.
func TestUploadFileFileModePositions(t *testing.T) {
	t.Parallel()
	f := NewUploadFile("f", nil, UploadSpoolMax(1), UploadSpoolDir(t.TempDir()))
	defer f.Close()
	f.Write([]byte("0123456789"))
	if f.InMemory() {
		t.Fatal("must be on disk")
	}
	if pos, _ := f.Seek(0, io.SeekCurrent); pos != 10 {
		t.Errorf("pos = %d", pos)
	}
	f.Seek(2, io.SeekStart)
	buf := make([]byte, 3)
	io.ReadFull(f, buf)
	if string(buf) != "234" {
		t.Errorf("read %q", buf)
	}
	f.Write([]byte("XY")) // at position 5, overwrites "56"
	if f.Size != 10 {
		t.Errorf("Size = %d after overwrite", f.Size)
	}
	f.Seek(0, io.SeekEnd)
	f.Write([]byte("!!"))
	if f.Size != 12 {
		t.Errorf("Size = %d after append", f.Size)
	}
	if got, _ := f.ReadAll(); string(got) != "01234XY789!!" {
		t.Errorf("content %q", got)
	}
}

func TestAdoptUploadFile(t *testing.T) {
	t.Parallel()
	h := textproto.MIMEHeader{"Content-Type": {"text/plain"}}

	m := AdoptUploadFile("a.txt", h, 5, []byte("hello"), nil, false)
	if m.Filename != "a.txt" || m.Size != 5 || m.ContentType() != "text/plain" || !m.InMemory() {
		t.Fatalf("memory upload = %+v", m)
	}
	if got := readAllString(t, m); got != "hello" {
		t.Errorf("read = %q", got)
	}
	// Writing goes at the position (the end after a read), growing Size.
	m.Write([]byte("!"))
	if m.Size != 6 {
		t.Errorf("Size after write = %d", m.Size)
	}

	tmp, err := os.CreateTemp(t.TempDir(), "adopt-*")
	if err != nil {
		t.Fatal(err)
	}
	tmp.WriteAt([]byte("spilled content"), 0)
	s := AdoptUploadFile("b.bin", nil, 15, nil, tmp, false)
	if s.InMemory() || s.Size != 15 {
		t.Fatalf("spilled upload: inMemory=%v size=%d", s.InMemory(), s.Size)
	}
	if got := readAllString(t, s); got != "spilled content" {
		t.Errorf("read = %q", got)
	}
	if b, err := s.ReadAll(); err != nil || string(b) != "spilled content" {
		t.Errorf("ReadAll = %q, %v", b, err)
	}
	name := tmp.Name()
	if err := s.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Errorf("temporary file still exists: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

// A file the parser has unlinked has no name to remove: Close must not touch
// whatever file has that name by now.
func TestAdoptedUnlinkedUploadFileDoesNotRemoveByName(t *testing.T) {
	t.Parallel()
	tmp, err := os.CreateTemp(t.TempDir(), "adopt-*")
	if err != nil {
		t.Fatal(err)
	}
	f := AdoptUploadFile("x", nil, 0, nil, tmp, true)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp.Name()); err != nil {
		t.Errorf("Close removed a name it did not own: %v", err)
	}
}
