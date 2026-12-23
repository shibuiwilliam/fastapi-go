package uvicorn

import (
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
)

// Log levels, numbered like Python's logging (uvicorn adds TRACE = 5).
const (
	levelTrace    = 5
	levelDebug    = 10
	levelInfo     = 20
	levelWarning  = 30
	levelError    = 40
	levelCritical = 50
)

var logLevels = map[string]int{
	"trace":    levelTrace,
	"debug":    levelDebug,
	"info":     levelInfo,
	"warning":  levelWarning,
	"error":    levelError,
	"critical": levelCritical,
}

// logger writes uvicorn's default log format ("%(levelprefix)s %(message)s"):
// "LEVEL:" padded to 9 characters, a space, then the message. It has no
// colors (use_colors is a P8 item). Safe for concurrent use.
type logger struct {
	mu  sync.Mutex
	w   io.Writer
	min int
}

func (l *logger) logf(level int, name, format string, args ...any) {
	if level < l.min {
		return
	}
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.w, "%-9s %s\n", name+":", msg)
}

func levelName(level int) string {
	switch {
	case level >= levelCritical:
		return "CRITICAL"
	case level >= levelError:
		return "ERROR"
	case level >= levelWarning:
		return "WARNING"
	case level >= levelInfo:
		return "INFO"
	case level >= levelDebug:
		return "DEBUG"
	}
	return "TRACE"
}

func (l *logger) infof(format string, args ...any)  { l.logf(levelInfo, "INFO", format, args...) }
func (l *logger) warnf(format string, args ...any)  { l.logf(levelWarning, "WARNING", format, args...) }
func (l *logger) errorf(format string, args ...any) { l.logf(levelError, "ERROR", format, args...) }

// stdlog adapts the logger for http.Server.ErrorLog (connection-level errors
// such as TLS handshake failures), which uvicorn logs on uvicorn.error.
func (l *logger) stdlog() *log.Logger {
	return log.New(errorWriter{l}, "", 0)
}

type errorWriter struct{ l *logger }

func (e errorWriter) Write(p []byte) (int, error) {
	e.l.errorf("%s", strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
