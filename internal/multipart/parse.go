package multipart

import (
	"context"
	"io"
	"sync"
)

const readBufSize = 32 * 1024

var readBufs = sync.Pool{New: func() any { b := make([]byte, readBufSize); return &b }}

// maxEmptyReads bounds consecutive (0, nil) reads, like bufio.
const maxEmptyReads = 100

// feed reads body until EOF, passing each chunk to write. ctx is checked
// before every read; a blocked Read is only interrupted by the reader itself
// (for an HTTP body, by the request context or a closed connection).
func feed(ctx context.Context, body io.Reader, write func([]byte) error) error {
	bp := readBufs.Get().(*[]byte)
	defer readBufs.Put(bp)
	buf := *bp
	empty := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := body.Read(buf)
		if n > 0 {
			empty = 0
			if werr := write(buf[:n]); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if n == 0 {
			empty++
			if empty >= maxEmptyReads {
				return io.ErrNoProgress
			}
		}
	}
}

// Parse parses a form body according to its Content-Type header, like
// Starlette's Request._get_form: multipart/form-data and
// application/x-www-form-urlencoded are parsed; any other (or missing)
// content type yields an empty form without reading the body.
//
// A multipart content type without a boundary parameter returns
// *Error{"Missing boundary in multipart."}.
func Parse(ctx context.Context, contentType string, body io.Reader, opts ...Option) (*Form, error) {
	mediaType, params := ParseOptionsHeader(contentType)
	switch mediaType {
	case "multipart/form-data":
		boundary, ok := params["boundary"]
		if !ok {
			return nil, &Error{Message: "Missing boundary in multipart."}
		}
		return ParseMultipart(ctx, boundary, body, opts...)
	case "application/x-www-form-urlencoded":
		return ParseURLEncoded(ctx, body, opts...)
	}
	return &Form{}, nil
}

// ParseMultipart parses a multipart/form-data body with the given boundary
// (MultiPartParser.parse). Limits and spool settings come from opts.
func ParseMultipart(ctx context.Context, boundary string, body io.Reader, opts ...Option) (*Form, error) {
	p, err := newMPParser(boundary, newConfig(opts))
	if err != nil {
		return nil, err
	}
	if err := feed(ctx, body, p.write); err != nil {
		p.abort()
		return nil, err
	}
	if err := p.finish(); err != nil {
		p.abort()
		return nil, err
	}
	return &Form{Items: p.items}, nil
}

// ParseURLEncoded parses an application/x-www-form-urlencoded body
// (FormParser.parse). Names and values are decoded like Starlette does:
// urllib's unquote_plus applied to the latin-1 reading of the bytes.
func ParseURLEncoded(ctx context.Context, body io.Reader, opts ...Option) (*Form, error) {
	p := newQSParser(newConfig(opts))
	if err := feed(ctx, body, p.write); err != nil {
		return nil, err
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return &Form{Items: p.items}, nil
}
