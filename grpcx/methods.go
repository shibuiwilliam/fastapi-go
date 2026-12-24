package grpcx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"reflect"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// methodDef is one registered method of a code-first service, with the function that runs it
// (made by the generic registration functions, so the types of the handler are known there and
// the per-call code needs no type switches).
type methodDef struct {
	name                       string
	clientStream, serverStream bool
	// in is the input struct type of the handler. req is the type of the streamed request
	// messages of a client-streaming or bidirectional method. out is the response message
	// (the element type of a server-streaming or bidirectional method).
	in, req, out reflect.Type
	cfg          methodConfig
	// symbol is the symbol of the handler (for the operation spans).
	symbol string

	// unary runs a unary method: the arguments are those of grpc.MethodDesc.Handler plus the
	// compiled method. stream runs the others: those of grpc.StreamDesc.Handler.
	unary  func(rt *methodRT, srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error)
	stream func(rt *methodRT, ss grpc.ServerStream) error
}

// newMethodDef checks what can be checked where the registration is written and returns the
// definition (docs/design/grpc.md §9.3.7: a syntax error in a pb tag, a bad name or a nil
// handler panics, the rest is reported by Build).
func newMethodDef(svc *Service, name string, client, server bool, in, req, out reflect.Type, opts []MethodOption) *methodDef {
	if svc == nil {
		panic("grpcx: registering a method on a nil Service")
	}
	where := svc.full + "/" + name
	if !isIdent(name) {
		panic(fmt.Sprintf("grpcx: %s: %q is not a protobuf identifier (letters, digits and underscores, not starting with a digit)", where, name))
	}
	d := &methodDef{name: name, clientStream: client, serverStream: server, in: in, req: req, out: out}
	d.cfg.deps = append(d.cfg.deps, svc.cfg.deps...)
	d.cfg.parallel = svc.cfg.parallel
	for _, o := range opts {
		if o == nil {
			panic(fmt.Sprintf("grpcx: %s: nil option", where))
		}
		o.applyMethod(&d.cfg)
	}
	if st := derefType(in); st.Kind() == reflect.Struct {
		checkTagSyntax(where, protogen.CheckInput(st))
	}
	for _, t := range []reflect.Type{req, out} {
		if t == nil {
			continue
		}
		if st := derefType(t); st.Kind() == reflect.Struct {
			checkTagSyntax(where, protogen.CheckModel(st))
		}
	}
	return d
}

// checkTagSyntax panics when err holds a pb tag that cannot be parsed. Other problems of the
// tags (a missing one, a number used twice, a type that has no protobuf form) need the whole
// message and are reported by Build.
func checkTagSyntax(where string, err error) {
	if bad := tagSyntaxErrors(err); len(bad) > 0 {
		panic(fmt.Sprintf("grpcx: %s: %v", where, errors.Join(bad...)))
	}
}

func tagSyntaxErrors(err error) []error {
	switch e := err.(type) { //nolint:errorlint // walking the tree of joined errors by hand
	case nil:
		return nil
	case interface{ Unwrap() []error }:
		var out []error
		for _, c := range e.Unwrap() {
			out = append(out, tagSyntaxErrors(c)...)
		}
		return out
	}
	var te *protogen.TagError
	if errors.As(err, &te) && te.Syntax {
		return []error{err}
	}
	return nil
}

// Unary registers a unary method: one request message, one response message. In is the input
// struct: the fields that have a `pb:"N"` tag are the request message (none: the request is
// google.protobuf.Empty; a field tagged `pb:"*"` makes the type of that field the message),
// and the other fields are filled in by dependency injection (depends, header and cookie
// parameters, metadata). Out is the response message: a struct or a pointer to a struct (an
// unnamed struct{} is google.protobuf.Empty). It has no FastAPI counterpart; the handler has
// the shape of a FastAPI route function (fastapi.Get).
//
// The request is decoded and validated against the constraint tags before the dependencies
// run, and the response is validated against its own tags before it is sent (a response that
// breaks them is Internal). A handler that returns a *status.Status error (status.Error)
// answers with that status. It panics for a nil handler, a method name that is not a protobuf
// identifier, a name used twice in the service and a syntax error in a pb tag; the other
// definition errors are reported by App.Build.
func Unary[In, Out any](svc *Service, method string, h func(ctx context.Context, in In) (Out, error), opts ...MethodOption) {
	if h == nil {
		panic(fmt.Sprintf("grpcx: Unary(%s): nil handler", method))
	}
	d := newMethodDef(svc, method, false, false, reflect.TypeFor[In](), nil, reflect.TypeFor[Out](), opts)
	d.symbol = symbolOf(h)
	d.unary = func(rt *methodRT, srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
		return handleUnary(ctx, rt, srv, dec, ic, h)
	}
	svc.add(d)
}

// ServerStream registers a server-streaming method: one request message and any number of
// responses. The handler returns a sequence; each element is validated and sent as one
// message, in order, and an error in the sequence ends the call with the status that the
// error maps to. The sequence stops being read (yield returns false) when a send fails, for
// example because the client went away, so a long sequence should also watch ctx. The shape
// is that of the streaming responses of REST routes, so one function can be registered with
// both. The rules of In and Out are those of Unary. It has no FastAPI counterpart.
func ServerStream[In, Out any](svc *Service, method string, h func(ctx context.Context, in In) (iter.Seq2[Out, error], error), opts ...MethodOption) {
	if h == nil {
		panic(fmt.Sprintf("grpcx: ServerStream(%s): nil handler", method))
	}
	d := newMethodDef(svc, method, false, true, reflect.TypeFor[In](), nil, reflect.TypeFor[Out](), opts)
	d.symbol = symbolOf(h)
	d.stream = func(rt *methodRT, ss grpc.ServerStream) error { return handleServerStream(rt, ss, h) }
	svc.add(d)
}

// ClientStream registers a client-streaming method: any number of request messages and one
// response. The handler reads the requests from the sequence reqs and returns the response.
// An element of reqs that fails validation comes as (zero, error) where the error is a
// fastapi.ValidationException; the handler may skip it and go on, or return it (InvalidArgument).
// A failure of the transport ends the sequence after its error. In has no pb fields here
// (the messages come from the stream): it holds the dependencies and the metadata. Req and Out
// are structs or pointers to structs. It has no FastAPI counterpart.
func ClientStream[In, Req, Out any](svc *Service, method string, h func(ctx context.Context, in In, reqs iter.Seq2[Req, error]) (Out, error), opts ...MethodOption) {
	if h == nil {
		panic(fmt.Sprintf("grpcx: ClientStream(%s): nil handler", method))
	}
	d := newMethodDef(svc, method, true, false, reflect.TypeFor[In](), reflect.TypeFor[Req](), reflect.TypeFor[Out](), opts)
	d.symbol = symbolOf(h)
	d.stream = func(rt *methodRT, ss grpc.ServerStream) error { return handleClientStream(rt, ss, h) }
	svc.add(d)
}

// BidiStream registers a bidirectional streaming method: the handler reads and writes the
// stream (Stream.Recv, Stream.All, Stream.Send) until it returns; its error is the status of
// the call. The two directions are independent: Recv and Send may be called from different
// goroutines at the same time. In, Req and Res follow the rules of ClientStream. It has no
// FastAPI counterpart (compare the WebSocket endpoints).
func BidiStream[In, Req, Res any](svc *Service, method string, h func(ctx context.Context, in In, stream *Stream[Req, Res]) error, opts ...MethodOption) {
	if h == nil {
		panic(fmt.Sprintf("grpcx: BidiStream(%s): nil handler", method))
	}
	d := newMethodDef(svc, method, true, true, reflect.TypeFor[In](), reflect.TypeFor[Req](), reflect.TypeFor[Res](), opts)
	d.symbol = symbolOf(h)
	d.stream = func(rt *methodRT, ss grpc.ServerStream) error { return handleBidi(rt, ss, h) }
	svc.add(d)
}

// --- the runtime of the four kinds -------------------------------------------------------

func handleUnary[In, Out any](ctx context.Context, rt *methodRT, srv any, dec func(any) error, ic grpc.UnaryServerInterceptor, h func(context.Context, In) (Out, error)) (any, error) {
	in := new(In)
	rx := &receiver{plan: rt.in, target: reflect.ValueOf(in)}
	if err := dec(rx); err != nil {
		return nil, err // the framing and the transport: already a status
	}
	if rx.err != nil {
		return nil, decodeStatus(rx.err)
	}
	run := func(ctx context.Context, in *In) (any, error) {
		return invokeUnary(ctx, rt, in, rx.errs, h)
	}
	if ic == nil {
		return run(ctx, in)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: rt.full}
	reply, err := ic(ctx, in, info, func(ctx context.Context, req any) (any, error) {
		p, ok := req.(*In)
		if !ok {
			return nil, status.Errorf(codes.Internal, "grpcx: an interceptor passed a %T to %s, want a %T", req, rt.full, in)
		}
		return run(ctx, p)
	})
	return reply, err
}

// invokeUnary runs the steps 4 to 8 of docs/design/grpc.md §9.7 for a unary method: the
// validation and the dependencies, the handler, the validation and encoding of the response,
// the function scoped cleanups, and the arrangement for the request scoped ones. It returns the
// error as it is (the mapping to a status is the wrapper's, outside the interceptors).
func invokeUnary[In, Out any](ctx context.Context, rt *methodRT, in *In, inputErrs []schema.ErrorDetail, h func(context.Context, In) (Out, error)) (reply any, err error) {
	f := rt.newFrame(ctx)
	defer f.guard(&err)
	if err = f.dependencies(reflect.ValueOf(in), inputErrs); err != nil {
		return nil, f.complete(err)
	}
	out, err := observe(f, fastapi.TelemetryOperationEndpoint, func(ctx context.Context) (Out, error) { return h(ctx, *in) })
	var enc *encoded
	if err == nil {
		enc, err = observe(f, fastapi.TelemetryOperationSerialization, func(context.Context) (*encoded, error) {
			return encodeMessage(rt.out, reflect.ValueOf(&out).Elem())
		})
	}
	err = f.complete(err)
	if err != nil {
		return nil, err
	}
	return enc, nil
}

func handleServerStream[In, Out any](rt *methodRT, ss grpc.ServerStream, h func(context.Context, In) (iter.Seq2[Out, error], error)) (err error) {
	ctx := ss.Context()
	f := rt.newFrame(ctx)
	defer f.guard(&err)
	in := new(In)
	rx := &receiver{plan: rt.in, target: reflect.ValueOf(in)}
	if err := ss.RecvMsg(rx); err != nil {
		return err
	}
	if rx.err != nil {
		return decodeStatus(rx.err)
	}
	if err = f.dependencies(reflect.ValueOf(in), rx.errs); err != nil {
		return f.complete(err)
	}
	seq, err := observe(f, fastapi.TelemetryOperationEndpoint, func(ctx context.Context) (iter.Seq2[Out, error], error) { return h(ctx, *in) })
	// The function scoped cleanups run once the handler has returned its sequence, before the
	// first element is sent (as for the streaming responses of REST routes).
	if err = f.endFunction(err); err != nil {
		f.scheduleEnd(err)
		return err
	}
	if seq != nil {
		// one serialization operation for the whole sequence, not one per element
		err = f.operation(fastapi.TelemetryOperationSerialization, func(context.Context) error {
			for out, e := range seq {
				if e != nil {
					return e
				}
				if serr := sendMessage(ss, rt.out, reflect.ValueOf(&out).Elem()); serr != nil {
					return serr
				}
			}
			return nil
		})
	}
	f.scheduleEnd(err)
	return err
}

func handleClientStream[In, Req, Out any](rt *methodRT, ss grpc.ServerStream, h func(context.Context, In, iter.Seq2[Req, error]) (Out, error)) (err error) {
	ctx := ss.Context()
	f := rt.newFrame(ctx)
	defer f.guard(&err)
	in := new(In)
	if err = f.dependencies(reflect.ValueOf(in), nil); err != nil {
		return f.complete(err)
	}
	out, err := observe(f, fastapi.TelemetryOperationEndpoint, func(ctx context.Context) (Out, error) {
		return h(ctx, *in, recvSeq[Req](ss, rt.req))
	})
	var enc *encoded
	if err == nil {
		enc, err = observe(f, fastapi.TelemetryOperationSerialization, func(context.Context) (*encoded, error) {
			return encodeMessage(rt.out, reflect.ValueOf(&out).Elem())
		})
	}
	if err = f.endFunction(err); err == nil {
		err = ss.SendMsg(enc)
	}
	f.scheduleEnd(err)
	return err
}

func handleBidi[In, Req, Res any](rt *methodRT, ss grpc.ServerStream, h func(context.Context, In, *Stream[Req, Res]) error) (err error) {
	ctx := ss.Context()
	f := rt.newFrame(ctx)
	defer f.guard(&err)
	in := new(In)
	if err = f.dependencies(reflect.ValueOf(in), nil); err != nil {
		return f.complete(err)
	}
	err = f.operation(fastapi.TelemetryOperationEndpoint, func(ctx context.Context) error {
		return h(ctx, *in, &Stream[Req, Res]{ss: ss, req: rt.req, out: rt.out})
	})
	err = f.endFunction(err)
	f.scheduleEnd(err)
	return err
}

// recvSeq is the sequence of the request messages of a client-streaming method.
func recvSeq[Req any](ss grpc.ServerStream, plan *wire.Message) iter.Seq2[Req, error] {
	var st recvState
	return func(yield func(Req, error) bool) {
		for {
			v, err := recvMessage[Req](ss, plan, &st)
			if err == io.EOF { //nolint:errorlint // the end of the stream, by value as grpc-go returns it
				return
			}
			if err != nil {
				if !yield(v, err) || !isValidationError(err) {
					return
				}
				continue
			}
			if !yield(v, nil) {
				return
			}
		}
	}
}

// isValidationError reports whether err is a request validation error (the stream goes on
// after one) and not a failure of the transport.
func isValidationError(err error) bool {
	var ve fastapi.ValidationException
	return errors.As(err, &ve)
}
