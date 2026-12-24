package grpcx

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Every method of every service goes through the wrapper (docs/design/grpc.md §9.10): the
// interceptors of the server, then the method, and outside them the recovery of panics and the
// mapping of the error to a status (§9.8). The wrapped ServiceDescs are what both transports
// serve, so the standard mode and the code-first mode, the same port and the dedicated port,
// behave the same.

// wrapDesc returns a ServiceDesc whose handlers are desc's inside the wrapper.
func (s *Server) wrapDesc(desc *grpc.ServiceDesc) *grpc.ServiceDesc {
	w := *desc
	// The chain of the interceptors of the server is made once, here (Build), and not per call.
	unaryChain := chainUnary(s.cfg.unaryInts)
	w.Methods = make([]grpc.MethodDesc, len(desc.Methods))
	for i, md := range desc.Methods {
		w.Methods[i] = grpc.MethodDesc{MethodName: md.MethodName, Handler: s.wrapUnary(md.Handler, "/"+desc.ServiceName+"/"+md.MethodName, unaryChain)}
	}
	w.Streams = make([]grpc.StreamDesc, len(desc.Streams))
	for i, sd := range desc.Streams {
		full := "/" + desc.ServiceName + "/" + sd.StreamName
		w.Streams[i] = grpc.StreamDesc{
			StreamName: sd.StreamName, ClientStreams: sd.ClientStreams, ServerStreams: sd.ServerStreams,
			Handler: s.wrapStream(sd.Handler, &grpc.StreamServerInfo{
				FullMethod: full, IsClientStream: sd.ClientStreams, IsServerStream: sd.ServerStreams,
			}),
		}
	}
	return &w
}

type unaryHandler = func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error)

func (s *Server) wrapUnary(h unaryHandler, full string, chain grpc.UnaryServerInterceptor) unaryHandler {
	return func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (reply any, err error) {
		selectRoute(ctx, full)
		cl := s.startLog(full)
		defer cl.finish(ctx, &err) // outside the recovery: it logs the status that the client gets
		defer func() {
			if v := recover(); v != nil {
				abort, perr := panicStatus(ctx, v)
				if abort {
					err = status.Error(codes.Aborted, "the response was aborted")
					panic(v)
				}
				if cl != nil {
					cl.cause = panicError(v)
				}
				reply, err = nil, perr
			}
		}()
		// grpc-go's own interceptors (a dedicated port's grpc.UnaryInterceptor) are outside, the
		// interceptors of the server inside them.
		if ic != nil {
			reply, err = h(srv, ctx, dec, outerUnary(ic, chain))
		} else {
			reply, err = h(srv, ctx, dec, chain)
		}
		if cl != nil {
			cl.cause = err
		}
		return reply, s.statusError(ctx, err)
	}
}

func (s *Server) wrapStream(h grpc.StreamHandler, info *grpc.StreamServerInfo) grpc.StreamHandler {
	chained := chainStream(s.cfg.streamInts, info, h) // once, here (Build), and not per call
	return func(srv any, ss grpc.ServerStream) (err error) {
		ctx := ss.Context()
		selectRoute(ctx, info.FullMethod)
		cl := s.startLog(info.FullMethod)
		defer cl.finish(ctx, &err)
		defer func() {
			if v := recover(); v != nil {
				abort, perr := panicStatus(ctx, v)
				if abort {
					err = status.Error(codes.Aborted, "the response was aborted")
					panic(v)
				}
				if cl != nil {
					cl.cause = panicError(v)
				}
				err = perr
			}
		}()
		err = chained(srv, ss)
		if cl != nil {
			cl.cause = err
		}
		return s.statusError(ctx, err)
	}
}

// chainUnary makes one interceptor of ints, the first one the outermost. It returns nil when
// there is none.
func chainUnary(ints []grpc.UnaryServerInterceptor) grpc.UnaryServerInterceptor {
	switch len(ints) {
	case 0:
		return nil
	case 1:
		return ints[0]
	}
	ints = append([]grpc.UnaryServerInterceptor(nil), ints...)
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		return ints[0](ctx, req, info, unaryLink(ints, 1, info, h))
	}
}

// unaryLink is the handler that calls the interceptor i of ints (and, through it, the ones after
// it), and h at the end.
func unaryLink(ints []grpc.UnaryServerInterceptor, i int, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) grpc.UnaryHandler {
	if i == len(ints) {
		return h
	}
	return func(ctx context.Context, req any) (any, error) {
		return ints[i](ctx, req, info, unaryLink(ints, i+1, info, h))
	}
}

// outerUnary puts outer (the interceptor of grpc-go's own server, on the dedicated port) outside
// inner (which may be nil).
func outerUnary(outer, inner grpc.UnaryServerInterceptor) grpc.UnaryServerInterceptor {
	if inner == nil {
		return outer
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		return outer(ctx, req, info, func(ctx context.Context, req any) (any, error) { return inner(ctx, req, info, h) })
	}
}

// chainStream wraps h in the interceptors, the first one outermost.
func chainStream(ints []grpc.StreamServerInterceptor, info *grpc.StreamServerInfo, h grpc.StreamHandler) grpc.StreamHandler {
	for i := len(ints) - 1; i >= 0; i-- {
		ic, next := ints[i], h
		h = func(srv any, ss grpc.ServerStream) error { return ic(srv, ss, info, next) }
	}
	return h
}
