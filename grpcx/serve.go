package grpcx

import (
	"context"
	"errors"
	"net/http"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
)

// serveHTTP answers one gRPC request on the same port (docs/design/grpc.md §9.9). The App calls
// it in front of its middleware stack, so it handles its own panics and errors.
func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	call := transport.Accept(w, r, transport.Config{MaxRecvMsgSize: s.cfg.maxRecv, MaxSendMsgSize: s.cfg.maxSend})
	if call == nil {
		return // refused; the response is written
	}
	defer call.Close()
	defer func() {
		if v := recover(); v != nil {
			if v == http.ErrAbortHandler { //nolint:errorlint // http.ErrAbortHandler is compared by value on purpose
				panic(v)
			}
			reportPanic(r.Context(), v)
			call.Finish(status.New(codes.Internal, "Internal Server Error"))
		}
	}()

	t := s.table.Load()
	if t == nil { // not compiled: the App compiles before it serves
		call.Finish(status.New(codes.Unavailable, "gRPC services are not ready"))
		return
	}
	m := t.methods[call.Method()]
	switch {
	case m == nil:
		// not a method of the server: there is no wrapper, so it is logged here
		start := time.Now()
		st := t.unimplemented(call.Method())
		call.Finish(st)
		s.logCall(call.Context(), call.Method(), start, st.Code(), nil)
	case m.unary != nil:
		serveUnary(call, m, r)
	default:
		serveStream(call, m, r)
	}
}

// serveUnary runs a unary method of protoc's generated handler: the handler decodes the
// request through the function it is given, and returns the reply to send.
func serveUnary(call *transport.Call, m *method, r *http.Request) {
	ctx := call.Context()
	if m.codeFirst {
		// the request is the connection of the dependencies, and what waits for the status
		// (the request scoped cleanups) runs once it has been written
		env := &callEnv{r: r}
		defer env.runAfter()
		ctx = withEnv(ctx, env)
	}
	reply, err := m.unary.Handler(m.svc.impl, ctx, call.RecvSingle, nil)
	if err == nil {
		err = call.Send(reply)
	}
	call.Finish(statusOf(err))
}

// serveStream runs a streaming method (any of the three kinds). The generated handler reads and
// writes through the stream.
func serveStream(call *transport.Call, m *method, r *http.Request) {
	call.FlushEachMessage(m.stream.ServerStreams)
	var ss grpc.ServerStream = &transport.Stream{C: call, Single: !m.stream.ClientStreams}
	if m.codeFirst {
		env := &callEnv{r: r}
		defer env.runAfter()
		ss = &ctxStream{ServerStream: ss, ctx: withEnv(call.Context(), env)}
	}
	call.Finish(statusOf(m.stream.Handler(m.svc.impl, ss)))
}

// ctxStream is a grpc.ServerStream with another context (the one that carries the call's
// environment).
type ctxStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *ctxStream) Context() context.Context { return s.ctx }

// statusOf is the status of the error a method returned. The wrapper of the method has mapped
// it already (§9.8), so this only reads the status out of it; an error that is not a status (it
// does not come from a method: the transport's own) is the status of a context error, or
// Unknown with its text (grpc-go's mapping).
func statusOf(err error) *status.Status {
	if err == nil {
		return status.New(codes.OK, "")
	}
	if st, ok := status.FromError(err); ok {
		return st
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return status.FromContextError(err)
	}
	return status.New(codes.Unknown, err.Error())
}
