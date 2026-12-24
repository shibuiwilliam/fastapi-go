package grpcx

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// The log of the calls (the Logger option; docs/design/grpc.md section 9.12). It is written by
// the wrapper of every method (wrap.go), outside the mapping of the error to a status, so the
// record has the code that the client got.

// callLog is the log of one call, made when the call starts. A nil *callLog does nothing, which
// is what a server without a Logger has: no allocation, no clock.
type callLog struct {
	s     *Server
	full  string
	start time.Time
	// cause is the error as the method returned it, for the debug level.
	cause error
}

// startLog returns the log of a call that is starting, nil when there is no Logger.
func (s *Server) startLog(full string) *callLog {
	if s.cfg.logger == nil {
		return nil
	}
	return &callLog{s: s, full: full, start: time.Now()}
}

// finish writes the record of the call that ended with err, the status error as the client
// gets it (nil for OK). It is called by defer, with the address of the result.
func (c *callLog) finish(ctx context.Context, err *error) { //nolint:gocritic // deferred: it reads the named result of the call
	if c == nil {
		return
	}
	c.s.logCall(ctx, c.full, c.start, status.Code(*err), c.cause)
}

// logCall writes one record: INFO for OK, ERROR for Unknown, Internal and DataLoss, WARN for the
// other codes.
func (s *Server) logCall(ctx context.Context, full string, start time.Time, code codes.Code, cause error) {
	l := s.cfg.logger
	if l == nil {
		return
	}
	level := slog.LevelWarn
	switch code {
	case codes.OK:
		level = slog.LevelInfo
	case codes.Unknown, codes.Internal, codes.DataLoss:
		level = slog.LevelError
	}
	if !l.Enabled(ctx, level) {
		return
	}
	service, method := splitMethod(full)
	attrs := make([]slog.Attr, 0, 6)
	attrs = append(attrs,
		slog.String("service", service),
		slog.String("method", method),
		slog.String("code", code.String()),
		slog.Duration("duration", time.Since(start)),
		slog.String("peer", peerOf(ctx)))
	if cause != nil && l.Enabled(ctx, slog.LevelDebug) {
		attrs = append(attrs, slog.String("error", cause.Error()))
	}
	l.LogAttrs(ctx, level, "gRPC call", attrs...)
}

// splitMethod splits "/package.Service/Method" into the service and the method.
func splitMethod(full string) (service, method string) {
	full = strings.TrimPrefix(full, "/")
	if i := strings.LastIndexByte(full, '/'); i >= 0 {
		return full[:i], full[i+1:]
	}
	return "", full
}

// peerOf is the address of the client of the call, "" when it is not known.
func peerOf(ctx context.Context) string {
	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		return p.Addr.String()
	}
	return ""
}
