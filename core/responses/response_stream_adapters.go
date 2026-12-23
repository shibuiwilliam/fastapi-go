package responses

import (
	"bytes"
	"context"
	"io"
	"iter"
	"sync"
)

// streamReadSize is the size of one read of StreamReader (io.Copy's default).
const streamReadSize = 32 << 10

// StreamChunks adapts a sequence of string or []byte chunks to the content of a
// StreamingResponse: NewStreamingResponse(StreamChunks(seq), "text/plain").
// It corresponds to passing a generator to Starlette's StreamingResponse. Chunks
// are sent untouched; stopping the iteration stops seq.
func StreamChunks[T ~string | ~[]byte](seq iter.Seq[T]) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		for c := range seq {
			if !yield([]byte(c), nil) {
				return
			}
		}
	}
}

// StreamChunksErr is StreamChunks for a sequence that can fail: the first
// non-nil error ends the stream and is returned by WriteResponse.
func StreamChunksErr[T ~string | ~[]byte](seq iter.Seq2[T, error]) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		for c, err := range seq {
			if !yield([]byte(c), err) {
				return
			}
		}
	}
}

// StreamReaderOption configures StreamReader.
type StreamReaderOption func(*streamReaderConfig)

type streamReaderConfig struct{ keepOpen bool }

// StreamReaderKeepOpen makes StreamReader leave r alone: it is never closed,
// neither when the stream ends nor when ctx is cancelled. The caller owns r
// and closes it. A Read that blocks cannot then be interrupted by a
// cancellation; it must return on its own (a deadline on a net.Conn, for
// example), and the stream waits for it.
func StreamReaderKeepOpen() StreamReaderOption {
	return func(c *streamReaderConfig) { c.keepOpen = true }
}

// StreamReader adapts r to the content of a StreamingResponse, reading it in
// chunks of up to 32 KiB (FastAPI: streaming a file-like object, for example
// the iterfile() generator of the custom response tutorial). Every chunk has
// its own storage, so the response may keep it. Pass the request context: when
// it is cancelled the stream ends with the context's error.
//
// By default, when r implements io.Closer, StreamReader closes it when the
// stream ends for any reason (EOF, a read error, the consumer stopping the
// iteration, or ctx being cancelled). The close on cancellation happens from
// another goroutine while a Read may be in progress: that is how a Read that
// waits for data (an io.Pipe, a net.Conn, an *os.File on a pipe) is unblocked,
// so Close must be safe to call concurrently with Read. Readers that are not
// (a *gzip.Reader or a *bufio.Reader wrapped in io.NopCloser, for example) must
// be passed with StreamReaderKeepOpen, or wrapped so that they do not
// implement io.Closer, and closed by the caller. Close is called at most once.
// A read error other than io.EOF is yielded and ends the stream.
func StreamReader(ctx context.Context, r io.Reader, opts ...StreamReaderOption) iter.Seq2[[]byte, error] {
	var cfg streamReaderConfig
	for _, o := range opts {
		o(&cfg)
	}
	return func(yield func([]byte, error) bool) {
		if c, ok := r.(io.Closer); ok && !cfg.keepOpen {
			var once sync.Once
			closeOnce := func() { once.Do(func() { _ = c.Close() }) }
			stop := context.AfterFunc(ctx, closeOnce)
			defer closeOnce()
			defer stop()
		}
		buf := make([]byte, streamReadSize)
		for {
			if err := ctx.Err(); err != nil {
				yield(nil, err)
				return
			}
			n, err := r.Read(buf)
			if n > 0 && !yield(bytes.Clone(buf[:n]), nil) {
				return
			}
			if err != nil {
				if err == io.EOF {
					return
				}
				if cerr := ctx.Err(); cerr != nil {
					err = cerr // the read failed because the context closed r
				}
				yield(nil, err)
				return
			}
		}
	}
}

// StreamChan adapts a channel of chunks to the content of a StreamingResponse:
// the stream ends when ch is closed, or with the context's error when ctx is
// cancelled first. Whoever sends on ch must also watch ctx, or the sender
// blocks forever once the stream stopped reading.
func StreamChan[T ~string | ~[]byte](ctx context.Context, ch <-chan T) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		for {
			select {
			case c, ok := <-ch:
				if !ok {
					return
				}
				if !yield([]byte(c), nil) {
					return
				}
			case <-ctx.Done():
				yield(nil, ctx.Err())
				return
			}
		}
	}
}
