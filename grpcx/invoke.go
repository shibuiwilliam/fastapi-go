package grpcx

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/protobuf/reflect/protoreflect"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// methodRT is a compiled method of a code-first service: the plans that read and write its
// messages and the position of its input among the entries of the dependency engine.
type methodRT struct {
	srv  *Server
	full string // "/package.Service/Method"
	// in is the plan of the request message of a unary or server-streaming method (read into
	// the In struct); req is the plan of the streamed request message of a client-streaming or
	// bidirectional method; out is the plan of the response message.
	in, req, out *wire.Message
	// entry is the index of the input among the entries of the dependency engine, -1 when the
	// method needs none (docs/design/grpc.md §9.7: such a method skips the session).
	entry int
	// md reads the fields with a metadata tag (nil when the In struct has none); inMD is the
	// descriptor of the request message of a unary or server-streaming method, for the paths
	// of the fields in the errors (nil for the other kinds).
	md   *mdPlan
	inMD protoreflect.MessageDescriptor
	// symbol is the symbol of the handler, which the operation spans name (observe.go).
	symbol string
}

// callEnv is what the same-port transport hands to a code-first method through the context: the
// real HTTP request (the connection that the dependencies see) and the work to do after the
// status has been written.
type callEnv struct {
	r     *http.Request
	after []func()
}

type envKey struct{}

func withEnv(ctx context.Context, env *callEnv) context.Context {
	return context.WithValue(ctx, envKey{}, env)
}

// runAfter runs the work that waited for the status to be written (the request scoped cleanups).
func (e *callEnv) runAfter() {
	for _, fn := range e.after {
		fn()
	}
	e.after = nil
}

// frame is the state of one call of a method: the dependency session, if the method has one,
// and what is left to do for it. Every call has a guard deferred, so that the session ends
// whatever the handler does (docs/plan decision D-098): a panic, a return in the middle of a
// stream and a failure of the dependencies do not leave cleanups undone.
type frame struct {
	rt   *methodRT
	ctx  context.Context
	env  *callEnv
	sess *session
	// obs is the observer of the request (the Instrumentation's), nil when there is none.
	obs fastapi.RequestObserver
	// done: the request scoped cleanups have been arranged for (scheduleEnd), so the guard has
	// nothing to end.
	done bool
}

func (rt *methodRT) newFrame(ctx context.Context) *frame {
	env, _ := ctx.Value(envKey{}).(*callEnv)
	return &frame{rt: rt, ctx: ctx, env: env, obs: fastapi.RequestObserverFromContext(ctx)}
}

// open starts the dependency session when the method has one.
func (f *frame) open() error {
	if f.rt.entry < 0 {
		return nil
	}
	conn := fastapi.NewRequest(requestOf(f.ctx, f.rt.full))
	s, err := f.rt.srv.bridge.begin(f.ctx, conn)
	if err != nil {
		return err
	}
	f.sess = s
	return nil
}

// solve binds the metadata fields, then validates the request message (inputErrs) and runs the
// dependencies on in (a pointer to the In struct), with ctx (the context of the call, or the one
// of the operation span of the dependencies). The error is a *fastapi.RequestValidationError
// (an *inputError, which knows the message) for invalid input, and the error of a failing
// dependency otherwise.
func (f *frame) solve(ctx context.Context, in reflect.Value, inputErrs []schema.ErrorDetail) error {
	decoded := len(inputErrs) // the errors of the decoder: it stops at wire.MaxErrors
	if f.rt.md != nil {
		inputErrs = append(inputErrs[:len(inputErrs):len(inputErrs)], f.rt.md.bind(ctx, in)...)
	}
	if f.sess == nil {
		if len(inputErrs) > 0 {
			return newInputError(f.rt.inMD, inputErrs, 0, decoded)
		}
		return nil
	}
	errs, err := f.sess.solveInto(ctx, f.rt.entry, in, inputErrs)
	if err != nil {
		return err
	}
	if len(errs) > 0 {
		return newInputError(f.rt.inMD, errs, 0, decoded)
	}
	return nil
}

// dependencies is the operation of the dependencies of the call: the session is opened and the
// input is bound, validated and solved (TelemetryOperationDependencies).
func (f *frame) dependencies(in reflect.Value, inputErrs []schema.ErrorDetail) error {
	return f.operation(fastapi.TelemetryOperationDependencies, func(ctx context.Context) error {
		if err := f.open(); err != nil {
			return err
		}
		return f.solve(ctx, in, inputErrs)
	})
}

// endFunction runs the function scoped cleanups. The error is err, or the one that a cleanup
// put in its place.
func (f *frame) endFunction(err error) error {
	if f.sess == nil {
		return err
	}
	if r := f.sess.endFunction(err); r != nil {
		return r
	}
	return err
}

// scheduleEnd arranges for the request scoped cleanups to run once the status has been
// written (same-port transport) or at once (grpc-go's transport has no such moment for the
// handler). It is called once; later calls do nothing.
func (f *frame) scheduleEnd(err error) {
	if f.done {
		return
	}
	f.done = true
	s := f.sess
	if s == nil {
		return
	}
	if f.env != nil {
		f.env.after = append(f.env.after, func() { s.end(err) })
		return
	}
	s.end(err)
}

// complete is endFunction and scheduleEnd together, for a call that has nothing to send
// between them. It returns the error that the call ends with.
func (f *frame) complete(err error) error {
	err = f.endFunction(err)
	f.scheduleEnd(err)
	return err
}

// guard is deferred by every call (defer f.guard(&err)): it turns a panic into Internal and
// reports it, and ends a session that nobody ended. (The mapping of the error to a status is
// the wrapper's, outside the interceptors: wrap.go.)
func (f *frame) guard(err *error) { //nolint:gocritic // deferred: it sets the named result of the call
	if v := recover(); v != nil {
		abort, perr := panicStatus(f.ctx, v)
		if abort {
			if f.sess != nil && !f.done {
				_ = f.sess.finish(nil)
			}
			panic(v)
		}
		*err = perr
	}
	if f.sess != nil && !f.done {
		f.done = true
		_ = f.sess.finish(*err)
	}
}

// requestOf is the HTTP request that the dependencies see as the connection: the real one on
// the same port, and on grpc-go's transport one made from the metadata of the call and the
// peer (docs/design/grpc.md §9.10).
func requestOf(ctx context.Context, fullMethod string) *http.Request {
	if env, ok := ctx.Value(envKey{}).(*callEnv); ok {
		// the real request, with the context of the call (its deadline, metadata and peer) as
		// the dedicated port's request has
		return env.r.WithContext(ctx)
	}
	return synthRequest(ctx, fullMethod)
}

// synthRequest makes the request for a call of grpc-go's transport: POST of the method, HTTP/2,
// the metadata as headers (binary values in base64, as on the wire), :authority as Host, the
// peer as RemoteAddr and its TLS state.
func synthRequest(ctx context.Context, fullMethod string) *http.Request {
	r := (&http.Request{
		Method:     http.MethodPost,
		URL:        &url.URL{Path: fullMethod},
		Proto:      "HTTP/2.0",
		ProtoMajor: 2,
		Header:     http.Header{"Content-Type": {"application/grpc"}},
		Body:       http.NoBody,
	}).WithContext(ctx)
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		for k, vs := range md {
			if strings.HasPrefix(k, ":") {
				if k == ":authority" && len(vs) > 0 {
					r.Host = vs[0]
				}
				continue
			}
			key := http.CanonicalHeaderKey(k)
			for _, v := range vs {
				if strings.HasSuffix(k, "-bin") {
					v = transport.EncodeBinHeader([]byte(v))
				}
				r.Header.Add(key, v)
			}
		}
	}
	if p, ok := peer.FromContext(ctx); ok {
		if p.Addr != nil {
			r.RemoteAddr = p.Addr.String()
		}
		if ti, ok := p.AuthInfo.(credentials.TLSInfo); ok {
			st := ti.State
			r.TLS = &st
		}
	}
	return r
}
