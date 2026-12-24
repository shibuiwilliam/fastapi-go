package transport

import (
	"bytes"
	"compress/gzip"
	"io"
	"math"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The only compression grpcx speaks is gzip, with the standard library (grpc-go registers the
// same one under the same name).
const (
	encodingIdentity = "identity"
	encodingGzip     = "gzip"
	// AcceptEncoding is the value of grpc-accept-encoding that grpcx sends.
	AcceptEncoding = encodingGzip
)

var (
	gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}
	gzipReaders sync.Pool // *gzip.Reader
)

// gzipAppend compresses src and appends the result to dst.
func gzipAppend(dst, src []byte) ([]byte, error) {
	buf := bytes.NewBuffer(dst)
	zw := gzipWriters.Get().(*gzip.Writer)
	zw.Reset(buf)
	_, err := zw.Write(src)
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	zw.Reset(nil)
	gzipWriters.Put(zw)
	return buf.Bytes(), err
}

// gunzipLimited decompresses src into dst[:0] (grown as needed) and fails with ResourceExhausted
// when the result is longer than maxLen: a small input must not be able to make the server
// hold a huge one.
func gunzipLimited(dst, src []byte, maxLen int) ([]byte, error) {
	br := bytes.NewReader(src)
	zr, _ := gzipReaders.Get().(*gzip.Reader)
	var err error
	if zr == nil {
		zr, err = gzip.NewReader(br)
	} else {
		err = zr.Reset(br)
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "grpc: failed to decompress the received message: %v", err)
	}
	defer gzipReaders.Put(zr)

	// The most one Read may return is one byte more than maxLen, which is how an overlong
	// message shows. maxLen+1 would wrap around for math.MaxInt.
	limit := maxLen
	if limit < math.MaxInt {
		limit++
	}
	out := dst[:0]
	for {
		if len(out) == cap(out) {
			out = append(out, 0)[:len(out)] // grow geometrically
		}
		n, rerr := zr.Read(out[len(out):min(cap(out), limit)])
		out = out[:len(out)+n]
		if len(out) > maxLen {
			return nil, status.Errorf(codes.ResourceExhausted, "grpc: message after decompression larger than max (%d vs. %d)", len(out), maxLen)
		}
		if rerr == io.EOF {
			return out, nil
		}
		if rerr != nil {
			return nil, status.Errorf(codes.Internal, "grpc: failed to decompress the received message: %v", rerr)
		}
	}
}
