package datastructures

import (
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
)

// uploadSpoolMax is the number of bytes an UploadFile keeps in memory before it
// moves to a temporary file (Starlette: MultiPartParser.spool_max_size, 1 MiB).
const uploadSpoolMax = 1024 * 1024

// UploadFile is an uploaded file (FastAPI: UploadFile, Starlette's UploadFile on
// a SpooledTemporaryFile). Contents up to 1 MiB are kept in memory; once more
// has been written the contents move to a temporary file that is removed by
// Close. It implements io.Reader, io.Writer, io.Seeker and io.Closer, with a
// single read/write position shared by all of them, as for a file. In an input
// struct, use it with the file tag: `file:"upload"`.
//
// An UploadFile is not safe for concurrent use. Close it when done; the
// framework closes the files of a request's form when the request finishes
// (after the background tasks, if any).
//
// Resource budget: a form is parsed before the route's dependencies run, security
// dependencies included, so an unauthenticated client can make the server spool
// uploads (memory up to 1 MiB per file, then a temporary file and an open
// descriptor each) and hold up to MaxFormFiles descriptors until the request ends.
// The defaults (1000 files, 1000 fields, 1 MiB per text part) are Starlette's.
// For routes that take uploads, lower MaxFormFiles and MaxFormFields and bound the
// whole request with MaxBodySize.
type UploadFile struct {
	// Filename is the client-supplied file name (may be empty). It is untrusted
	// input: it can contain "../", path separators (either kind), NUL and other
	// control characters. Never pass it to filepath.Join, os.Create and the like as
	// it is: take filepath.Base of it (after rejecting "", "." and ".."), or better
	// generate your own name and keep this one as metadata.
	Filename string
	// Size is the size in bytes (Starlette: size). It grows with Write.
	Size int64
	// Header holds the part headers.
	Header textproto.MIMEHeader

	maxMem  int64
	spoolIn string // directory of the temporary file; "" means os.TempDir
	mem     []byte
	pos     int64 // read/write position, tracked in both modes
	file    *os.File
	closed  bool
	// unlinked: the temporary file has no name any more (the parser unlinked it at
	// creation), so Close has nothing to remove.
	unlinked bool
}

// UploadFileOption configures [NewUploadFile].
type UploadFileOption func(*UploadFile)

// UploadSpoolMax sets how many bytes stay in memory before the contents move to a
// temporary file (default 1 MiB, Starlette: spool_max_size). A value of 0 or less
// keeps everything in memory.
func UploadSpoolMax(n int64) UploadFileOption { return func(f *UploadFile) { f.maxMem = n } }

// UploadSpoolDir sets the directory for the temporary file (default os.TempDir()).
func UploadSpoolDir(dir string) UploadFileOption { return func(f *UploadFile) { f.spoolIn = dir } }

// NewUploadFile returns an empty, writable UploadFile (Starlette:
// UploadFile(SpooledTemporaryFile(max_size=1 MiB), filename=, headers=)). The
// multipart parser fills it with Write.
func NewUploadFile(filename string, header textproto.MIMEHeader, opts ...UploadFileOption) *UploadFile {
	f := &UploadFile{Filename: filename, Header: header, maxMem: uploadSpoolMax}
	for _, o := range opts {
		o(f)
	}
	return f
}

// ContentType returns the part's Content-Type (FastAPI: content_type).
func (f *UploadFile) ContentType() string { return f.Header.Get("Content-Type") }

// InMemory reports whether the contents are still held in memory (Starlette:
// UploadFile._in_memory).
func (f *UploadFile) InMemory() bool { return f.file == nil }

// tmpPath returns the name of the backing temporary file, or "" while the
// contents are in memory.
func (f *UploadFile) tmpPath() string {
	if f.file == nil {
		return ""
	}
	return f.file.Name()
}

// Read implements io.Reader.
func (f *UploadFile) Read(p []byte) (int, error) {
	if f.closed {
		return 0, fmt.Errorf("fastapi: read of closed UploadFile: %w", os.ErrClosed)
	}
	if f.file != nil {
		n, err := f.file.Read(p)
		f.pos += int64(n)
		return n, err
	}
	if f.pos >= int64(len(f.mem)) {
		if len(p) == 0 {
			return 0, nil
		}
		return 0, io.EOF
	}
	n := copy(p, f.mem[f.pos:])
	f.pos += int64(n)
	return n, nil
}

// Write implements io.Writer (Starlette: await file.write(data)). It writes at
// the current position, grows Size when the file grows, and moves the contents to
// a temporary file when they would exceed the spool limit (1 MiB by default). A
// write that crosses the limit goes straight to the file, so one huge Write does
// not allocate its size in memory.
func (f *UploadFile) Write(p []byte) (int, error) {
	if f.closed {
		return 0, fmt.Errorf("fastapi: write to closed UploadFile: %w", os.ErrClosed)
	}
	end := f.pos + int64(len(p))
	if f.file == nil && f.maxMem > 0 && end > f.maxMem {
		if err := f.rollover(); err != nil {
			return 0, err
		}
	}
	if f.file != nil {
		n, err := f.file.Write(p)
		f.pos += int64(n)
		f.growTo(f.pos)
		return n, err
	}
	if end > int64(len(f.mem)) {
		if end > int64(cap(f.mem)) {
			grown := make([]byte, len(f.mem), max(end, int64(cap(f.mem))*2))
			copy(grown, f.mem)
			f.mem = grown
		}
		f.mem = f.mem[:end]
	}
	copy(f.mem[f.pos:end], p)
	f.pos = end
	f.growTo(end)
	return len(p), nil
}

// growTo keeps Size at the file size.
func (f *UploadFile) growTo(pos int64) {
	if pos > f.Size {
		f.Size = pos
	}
}

// rollover moves the in-memory contents into a temporary file, keeping the
// position (SpooledTemporaryFile.rollover).
func (f *UploadFile) rollover() error {
	tmp, err := os.CreateTemp(f.spoolIn, "fastapi-upload-*")
	if err != nil {
		return fmt.Errorf("fastapi: spool upload to disk: %w", err)
	}
	if _, err := tmp.Write(f.mem); err != nil {
		name := tmp.Name()
		tmp.Close()
		os.Remove(name)
		return fmt.Errorf("fastapi: spool upload to disk: %w", err)
	}
	if _, err := tmp.Seek(f.pos, io.SeekStart); err != nil {
		name := tmp.Name()
		tmp.Close()
		os.Remove(name)
		return fmt.Errorf("fastapi: spool upload to disk: %w", err)
	}
	f.file, f.mem = tmp, nil
	return nil
}

// Seek implements io.Seeker (Starlette: await file.seek(offset)).
func (f *UploadFile) Seek(offset int64, whence int) (int64, error) {
	if f.closed {
		return 0, fmt.Errorf("fastapi: seek on closed UploadFile: %w", os.ErrClosed)
	}
	if f.file != nil {
		pos, err := f.file.Seek(offset, whence)
		if err == nil {
			f.pos = pos
		}
		return pos, err
	}
	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = f.pos
	case io.SeekEnd:
		base = int64(len(f.mem))
	default:
		return 0, errors.New("fastapi: UploadFile.Seek: invalid whence")
	}
	if base+offset < 0 {
		return 0, errors.New("fastapi: UploadFile.Seek: negative position")
	}
	f.pos = base + offset
	return f.pos, nil
}

// Close implements io.Closer (Starlette: await file.close()). It releases the
// memory and removes the temporary file. Closing twice is not an error.
func (f *UploadFile) Close() error {
	if f.closed {
		return nil
	}
	f.closed = true
	f.mem = nil
	if f.file == nil {
		return nil
	}
	name := f.file.Name()
	err := f.file.Close()
	if f.unlinked {
		return err
	}
	if rmErr := os.Remove(name); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && err == nil {
		err = rmErr
	}
	return err
}

// ReadAll reads the whole file from the start and restores the position.
func (f *UploadFile) ReadAll() ([]byte, error) {
	if f.closed {
		return nil, fmt.Errorf("fastapi: read of closed UploadFile: %w", os.ErrClosed)
	}
	cur, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	if _, serr := f.Seek(cur, io.SeekStart); err == nil {
		err = serr
	}
	return b, err
}
