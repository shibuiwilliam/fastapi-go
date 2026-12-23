package multipart

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
)

// Item is one entry of a parsed form: a text field (File == nil) or an
// uploaded file.
type Item struct {
	Name  string
	Value string
	File  *File
}

// Form is the parsed body: Starlette's FormData. Items keep body order and may
// repeat a name.
type Form struct {
	Items []Item
}

// Get returns the last item named name (Starlette's FormData.get / [] return
// the last value of a repeated key).
func (f *Form) Get(name string) (Item, bool) {
	for i := len(f.Items) - 1; i >= 0; i-- {
		if f.Items[i].Name == name {
			return f.Items[i], true
		}
	}
	return Item{}, false
}

// GetAll returns every item named name in body order (FormData.getlist).
func (f *Form) GetAll(name string) []Item {
	var out []Item
	for _, it := range f.Items {
		if it.Name == name {
			out = append(out, it)
		}
	}
	return out
}

// Close closes every file in the form (FormData.close). It is safe to call
// more than once.
func (f *Form) Close() error {
	var errs []error
	for _, it := range f.Items {
		if it.File != nil {
			if err := it.File.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Header is a raw part header. Name is lower-cased; Value is the header value
// decoded as latin-1, like Starlette's Headers(raw=...).
type Header struct {
	Name  string
	Value string
}

// File is an uploaded file (Starlette's UploadFile over a
// SpooledTemporaryFile). Up to the spool size (1 MiB by default) the content
// is held in memory; beyond that it moves to a temporary file created with
// os.CreateTemp. On Unix the temporary file is unlinked immediately, so it
// vanishes even if the process dies; elsewhere (Windows) it is removed by
// Close.
//
// A spilled file keeps one open file descriptor until Close, so a form that
// holds N spilled files holds up to N descriptors (at most max_files, 1000 by
// default) until Form.Close; callers that raise max_files should size the
// process descriptor limit accordingly.
//
// Write appends at the end. Read and Seek use an independent read offset that
// starts at 0, so a parsed file can be read from the beginning without
// seeking. A File is not safe for concurrent use. Close it when done
// (Form.Close does so for every file of a form).
type File struct {
	// Filename is the client-supplied filename (UTF-8, or latin-1 as a
	// fallback). It is untrusted input: it can be empty, contain NUL bytes,
	// "../" or backslash path components (only the IE6 "C:\dir\f.txt" form is
	// reduced to its last component) and control characters. Never use it as a
	// filesystem path without sanitising it.
	Filename string

	headers []Header
	size    int64
	off     int64
	mem     []byte
	f       *os.File
	path    string // temp file still to be removed by Close
	maxMem  int
	tempDir string
	closed  bool
}

// NewFile creates an empty File using the spool settings in opts.
func NewFile(filename string, headers []Header, opts ...Option) *File {
	return newFile(filename, headers, newConfig(opts))
}

func newFile(filename string, headers []Header, c *config) *File {
	return &File{Filename: filename, headers: headers, maxMem: c.spoolMax, tempDir: c.tempDir}
}

// Headers returns the part headers in body order.
func (f *File) Headers() []Header { return f.headers }

// ContentType returns the first Content-Type header, or "" when there is none
// (UploadFile.content_type is None).
func (f *File) ContentType() string {
	for _, h := range f.headers {
		if h.Name == "content-type" {
			return h.Value
		}
	}
	return ""
}

// Size returns the number of bytes written (UploadFile.size).
func (f *File) Size() int64 { return f.size }

// InMemory reports whether the content has not spilled to a temporary file.
func (f *File) InMemory() bool { return f.f == nil }

// Write appends p to the file, spilling to a temporary file when the spool
// size is exceeded. If creating or filling the temporary file fails, the error
// is returned and the file stays intact and in memory.
func (f *File) Write(p []byte) (int, error) {
	if f.closed {
		return 0, os.ErrClosed
	}
	if f.f == nil {
		if f.maxMem <= 0 || len(f.mem)+len(p) <= f.maxMem {
			if need := len(f.mem) + len(p); need > cap(f.mem) {
				// Double instead of append's 1.25x growth (files up to the spool
				// size are common), but never reserve more than the spool size.
				grow := max(2*cap(f.mem), 4096)
				if f.maxMem > 0 {
					grow = min(grow, f.maxMem)
				}
				grown := make([]byte, len(f.mem), max(need, grow))
				copy(grown, f.mem)
				f.mem = grown
			}
			f.mem = append(f.mem, p...)
			f.size += int64(len(p))
			return len(p), nil
		}
		if err := f.rollover(); err != nil {
			return 0, err
		}
	}
	n, err := f.f.WriteAt(p, f.size)
	f.size += int64(n)
	return n, err
}

// rollover moves the in-memory content to a temporary file. On failure the
// file is left exactly as it was (still in memory, nothing leaked).
func (f *File) rollover() error {
	tmp, err := os.CreateTemp(f.tempDir, "fastapi-go-upload-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	unlinked := runtime.GOOS != "windows" && os.Remove(name) == nil
	if len(f.mem) > 0 {
		if _, err := tmp.WriteAt(f.mem, 0); err != nil {
			_ = tmp.Close()
			if !unlinked {
				_ = os.Remove(name)
			}
			return err
		}
	}
	f.f = tmp
	if !unlinked {
		f.path = name
	}
	f.mem = nil
	return nil
}

// Read implements io.Reader from the read offset.
func (f *File) Read(p []byte) (int, error) {
	if f.closed {
		return 0, os.ErrClosed
	}
	if f.off >= f.size {
		return 0, io.EOF
	}
	if f.f == nil {
		n := copy(p, f.mem[f.off:])
		f.off += int64(n)
		return n, nil
	}
	n, err := f.f.ReadAt(p, f.off)
	f.off += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

// Seek implements io.Seeker on the read offset.
func (f *File) Seek(offset int64, whence int) (int64, error) {
	if f.closed {
		return 0, os.ErrClosed
	}
	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = f.off
	case io.SeekEnd:
		base = f.size
	default:
		return 0, fmt.Errorf("multipart: invalid whence %d", whence)
	}
	if base+offset < 0 {
		return 0, errors.New("multipart: negative seek position")
	}
	f.off = base + offset
	return f.off, nil
}

// Detach hands the content over to the caller and leaves f closed: it returns
// the in-memory bytes, or the open temporary file when the content spilled
// (exactly one of them is non-nil; both are empty for an empty file). The file's
// offset is at the start of the content. The caller now owns the descriptor and
// must close it. unlinked is true when the temporary file has no name any more
// (the usual case on Unix); when false (Windows, or an unlink that failed) the
// caller must remove it by name (os.File.Name) after closing it. ok is false when
// f is already closed or detached.
//
// It lets the HTTP layer adopt a parsed file without copying it.
func (f *File) Detach() (mem []byte, file *os.File, unlinked, ok bool) {
	if f.closed {
		return nil, nil, false, false
	}
	f.closed = true
	mem, file, unlinked = f.mem, f.f, f.path == ""
	f.mem, f.f, f.path = nil, nil, ""
	return mem, file, unlinked, true
}

// Close releases the content and removes any temporary file. It is idempotent.
func (f *File) Close() error {
	if f.closed {
		return nil
	}
	f.closed = true
	f.mem = nil
	var err error
	if f.f != nil {
		err = f.f.Close()
		if f.path != "" {
			if rerr := os.Remove(f.path); rerr != nil && !errors.Is(rerr, os.ErrNotExist) && err == nil {
				err = rerr
			}
		}
	}
	return err
}
