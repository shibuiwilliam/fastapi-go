package uvicorn

import (
	"io"
	"sync"
)

// syncWriter serialises the writes to one destination. Every handler that
// writes to the same io.Writer (Config.LogWriter and Config.AccessLogWriter
// given the same buffer, two StreamHandlers of a --log-config on
// ext://sys.stderr, the last-resort handler) shares one, so that concurrent
// log lines neither interleave nor race, whatever the writer is. A write is
// synchronous: a slow writer holds up the goroutine that logs, which is a
// request for the access log.
type syncWriter struct {
	mu     sync.Mutex
	w      io.Writer
	closer io.Closer // a file that this logger opened
	key    any       // the registry key; nil when not registered
	refs   int
}

func (s *syncWriter) writeString(line string) {
	s.mu.Lock()
	_, _ = io.WriteString(s.w, line)
	s.mu.Unlock()
}

// writers is the registry of the destinations that are in use. An entry lives
// until every logger that acquired it has released it, so the registry does not
// grow with the number of servers that a process runs one after the other.
var writers = struct {
	mu sync.Mutex
	m  map[any]*syncWriter
}{m: map[any]*syncWriter{}}

// acquireWriter returns the shared syncWriter of w. A writer whose dynamic
// type cannot be a map key (a struct with a slice field) cannot be recognised
// again: it gets a private one, which is as safe as it was.
func acquireWriter(w io.Writer) (s *syncWriter) {
	defer func() {
		if recover() != nil {
			s = &syncWriter{w: w}
		}
	}()
	writers.mu.Lock()
	defer writers.mu.Unlock()
	if s, ok := writers.m[w]; ok {
		s.refs++
		return s
	}
	s = &syncWriter{w: w, key: w, refs: 1}
	writers.m[w] = s
	return s
}

// fileWriter wraps a file that the logger opened and closes itself.
func fileWriter(f io.WriteCloser) *syncWriter { return &syncWriter{w: f, closer: f} }

// release gives the destination back; the last release removes it from the
// registry, or closes the file.
func (s *syncWriter) release() error {
	if s.closer != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.closer.Close()
	}
	if s.key == nil {
		return nil
	}
	writers.mu.Lock()
	defer writers.mu.Unlock()
	s.refs--
	if s.refs <= 0 {
		delete(writers.m, s.key)
	}
	return nil
}
