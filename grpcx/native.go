package grpcx

import (
	"google.golang.org/grpc"
)

// NativeServer returns a grpc-go server that serves the registered services on a port of its
// own (docs/design/grpc.md §9.10): where the same-port transport is built on net/http, this is
// grpc-go's own transport, with all that comes with it (keepalive, credentials, StatsHandler,
// ...). It builds the App first and returns its error. Every call returns a new
// *grpc.Server. Serve it on a listener after the App's startup (the lifespan runs when the
// App is served, or when the caller runs App.Startup), and stop it with GracefulStop.
//
// The message size limits of Of (MaxRecvMsgSize, MaxSendMsgSize) are set first and opts come
// after them, so an option of opts wins. Do not pass a codec option (grpc.ForceServerCodec,
// grpc.ForceServerCodecV2): the code-first services need the codec that grpcx adds last (it
// reads and writes their messages itself and leaves any other message to grpc-go's proto
// codec).
//
// The dependencies of a code-first method see a request made from the metadata and the peer of
// the call (method POST, the path of the method, HTTP/2, the metadata as headers, :authority
// as Host). Their request scoped cleanups run as soon as the method has returned, not after
// the response has been written (grpc-go's transport gives the handler no later moment), and
// asynchronously: ExtSession.End runs them on a goroutine that the App tracks, so the response
// can be on its way before they are done. Work that must be finished before the client sees
// the response (committing a transaction, say) belongs in a function scoped cleanup, which runs
// before the response is written on both transports.
//
// The interceptors of the server (UnaryInterceptors, StreamInterceptors), the recovery of
// panics and the mapping of errors to statuses (docs/design/grpc.md §9.8) are in place around
// every method, as on the same port. The grpc.UnaryInterceptor and grpc.StreamInterceptor
// options of opts are outside them: a unary one sees the error of the method as it is, a
// streaming one sees the status that it was mapped to.
func (s *Server) NativeServer(opts ...grpc.ServerOption) (*grpc.Server, error) {
	if err := s.app.Build(); err != nil {
		return nil, err
	}
	all := []grpc.ServerOption{grpc.MaxRecvMsgSize(s.cfg.maxRecv), grpc.MaxSendMsgSize(s.cfg.maxSend)}
	s.mu.Lock()
	defer s.mu.Unlock()
	all = append(all, opts...)
	if s.cf != nil && len(s.cf.services) > 0 {
		all = append(all, grpc.ForceServerCodecV2(newCodec()))
	}
	gs := grpc.NewServer(all...)
	for _, svc := range s.live {
		gs.RegisterService(svc.desc, svc.impl)
	}
	return gs, nil
}
