package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// --- cleanup and max_concurrency on every path (decision D-098) -------------------------------

type ldConn struct{ id int }
type ldNext struct{}

// ldWorld has a limited provider (one unit at a time) with a cleanup, and methods that leave
// in every way there is. After each way out the unit has to be back: a call that needs it
// would wait forever (until its deadline) if it was not.
type ldWorld struct {
	app            *fastapi.App
	opened, closed atomic.Int32
	// failClose makes the cleanup of the limited provider fail.
	failClose atomic.Bool
}

// ldNum is a streamed request that must be positive.
type ldNum struct {
	N int64 `pb:"1" ge:"1"`
}

// ldAfter is the failure that the interceptors of the world make after the handler succeeded,
// as the metadata x-after says: "panic" or "error".
func ldAfter(ctx context.Context) string {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-after"); len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

func ldFail(ctx context.Context, err error) error {
	switch ldAfter(ctx) {
	case "panic":
		panic("the interceptor broke after the handler")
	case "error":
		return errors.New("the interceptor failed after the handler")
	}
	return err
}

func newLDWorld(t testing.TB, scope fastapi.Scope) *ldWorld {
	t.Helper()
	w := &ldWorld{app: fastapi.New()}
	fastapi.ProvideWithCleanup(w.app, func(context.Context, struct{}) (ldConn, fastapi.Cleanup, error) {
		w.opened.Add(1)
		return ldConn{}, func(context.Context, error) error {
			w.closed.Add(1)
			if w.failClose.Load() {
				return errors.New("the cleanup failed")
			}
			return nil
		}, nil
	}, fastapi.ProvideMaxConcurrency(1), fastapi.ProvideScope(scope))
	// a dependency that comes after the limited one and may fail (an error of SolveInto)
	fastapi.Provide(w.app, func(_ context.Context, in struct {
		C    ldConn  `depends:""`
		Fail *string `header:"x-fail"`
	}) (ldNext, error) {
		if in.Fail != nil {
			return ldNext{}, errors.New("next failed")
		}
		return ldNext{}, nil
	})
	type depsIn struct {
		N ldNext `depends:""`
	}
	svc := grpcx.NewService("ld.v1.Limits")
	grpcx.Unary(svc, "Fine", func(context.Context, depsIn) (struct{}, error) { return struct{}{}, nil })
	grpcx.Unary(svc, "Panic", func(context.Context, depsIn) (struct{}, error) { panic("boom") })
	grpcx.Unary(svc, "Abort", func(context.Context, depsIn) (struct{}, error) { panic(http.ErrAbortHandler) })
	grpcx.Unary(svc, "Error", func(context.Context, depsIn) (struct{}, error) { return struct{}{}, errors.New("handler failed") })
	grpcx.Unary(svc, "BadResponse", func(context.Context, depsIn) (*cfPos, error) { return &cfPos{N: 0}, nil })
	grpcx.Unary(svc, "Validated", func(context.Context, struct {
		N ldNext `depends:""`
		V int64  `pb:"1" ge:"1"`
	}) (struct{}, error) {
		return struct{}{}, nil
	})
	grpcx.ServerStream(svc, "Forever", func(ctx context.Context, _ depsIn) (iter.Seq2[*cfCount, error], error) {
		return func(yield func(*cfCount, error) bool) {
			for i := int64(0); ctx.Err() == nil; i++ {
				if !yield(&cfCount{N: i}, nil) {
					return
				}
			}
		}, nil
	})
	grpcx.ServerStream(svc, "StreamErr", func(context.Context, depsIn) (iter.Seq2[*cfCount, error], error) {
		return nil, errors.New("setup failed")
	})
	grpcx.ServerStream(svc, "Finite", func(context.Context, depsIn) (iter.Seq2[*cfCount, error], error) {
		return func(yield func(*cfCount, error) bool) {
			_ = yield(&cfCount{N: 1}, nil) && yield(&cfCount{N: 2}, nil)
		}, nil
	})
	grpcx.ClientStream(svc, "ClientBad", func(_ context.Context, _ depsIn, reqs iter.Seq2[*ldNum, error]) (*cfCount, error) {
		for _, err := range reqs {
			if err != nil {
				return nil, err // the validation error of a streamed message
			}
		}
		return &cfCount{}, nil
	})
	grpcx.ServerStream(svc, "Seqpanic", func(context.Context, depsIn) (iter.Seq2[*cfCount, error], error) {
		return func(yield func(*cfCount, error) bool) {
			yield(&cfCount{N: 1}, nil)
			panic("sequence broke")
		}, nil
	})
	grpcx.ClientStream(svc, "EarlyReturn", func(_ context.Context, _ depsIn, reqs iter.Seq2[*cfNum, error]) (*cfCount, error) {
		for range reqs {
			break // returns in the middle of the request
		}
		return &cfCount{}, nil
	})
	grpcx.BidiStream(svc, "Quit", func(_ context.Context, _ depsIn, st *grpcx.Stream[*cfItem, *cfItem]) error {
		_, err := st.Recv()
		return err
	})
	grpcx.BidiStream(svc, "BidiPanic", func(_ context.Context, _ depsIn, st *grpcx.Stream[*cfItem, *cfItem]) error {
		_, _ = st.Recv()
		panic("bidi broke")
	})
	// interceptors that fail after the handler has succeeded (and its dependencies are done)
	grpcx.Of(w.app, grpcx.UnaryInterceptors(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		reply, err := h(ctx, req)
		return reply, ldFail(ctx, err)
	}), grpcx.StreamInterceptors(func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, h grpc.StreamHandler) error {
		return ldFail(ss.Context(), h(srv, ss))
	})).Mount(svc)
	return w
}

func TestUnitsAndCleanupsComeBackOnEveryPath(t *testing.T) {
	for _, scope := range []fastapi.Scope{fastapi.ScopeRequest, fastapi.ScopeFunction} {
		t.Run(string(scope), func(t *testing.T) {
			forEachTransport(t, func(t *testing.T, tr transportKind) {
				w := newLDWorld(t, scope)
				conn := tr.dial(t, w.app)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				unary := func(m string, in proto.Message, pairs ...string) error {
					cctx, c := context.WithTimeout(metadata.AppendToOutgoingContext(ctx, pairs...), 5*time.Second)
					defer c()
					return conn.Invoke(cctx, "/ld.v1.Limits/"+m, in, new(emptypb.Empty))
				}
				stream := func(m string, desc *grpc.StreamDesc, pairs ...string) (grpc.ClientStream, context.CancelFunc) {
					sctx, c := context.WithCancel(ctx)
					if len(pairs) > 0 {
						sctx = metadata.AppendToOutgoingContext(sctx, pairs...)
					}
					cs, err := conn.NewStream(sctx, desc, "/ld.v1.Limits/"+m)
					if err != nil {
						t.Fatal(err)
					}
					return cs, c
				}
				fine := func(step string) {
					t.Helper()
					if err := unary("Fine", &emptypb.Empty{}); err != nil {
						t.Fatalf("after %s the next call failed (a unit or a cleanup was not given back): %v", step, err)
					}
				}

				fine("start")
				wantCode(t, unary("Panic", &emptypb.Empty{}), codes.Internal)
				fine("a panic")
				wantCode(t, unary("Error", &emptypb.Empty{}), codes.Unknown)
				fine("an error of the handler")
				// http.ErrAbortHandler: aborted on the same port (the stream is reset), Internal on
				// the dedicated one (nothing would recover it there)
				if err := unary("Abort", &emptypb.Empty{}); tr.name == "dedicated-port" {
					wantCode(t, err, codes.Internal)
				} else if err == nil {
					t.Error("an aborted call succeeded")
				}
				fine("an aborted response")
				// an interceptor that fails after the handler succeeded and its dependencies ended
				wantCode(t, unary("Fine", &emptypb.Empty{}, "x-after", "panic"), codes.Internal)
				fine("an interceptor that panicked after the handler")
				wantCode(t, unary("Fine", &emptypb.Empty{}, "x-after", "error"), codes.Unknown)
				fine("an interceptor that failed after the handler")
				wantCode(t, unary("BadResponse", &emptypb.Empty{}), codes.Internal)
				fine("a response that is not valid")
				// the error of SolveInto: the second dependency fails after the limited one ran
				wantCode(t, unary("Fine", &emptypb.Empty{}, "x-fail", "1"), codes.Unknown)
				fine("a failing dependency")
				// a request that is not valid: the dependencies still ran
				wantCode(t, unary("Validated", wrapperspb.Int64(0)), codes.InvalidArgument)
				fine("a request that is not valid")

				// a handler that returns (nil, err) instead of a sequence
				cs, c := stream("StreamErr", &grpc.StreamDesc{ServerStreams: true})
				_ = cs.SendMsg(&emptypb.Empty{})
				_ = cs.CloseSend()
				wantCode(t, cs.RecvMsg(&wrapperspb.Int64Value{}), codes.Unknown)
				c()
				fine("a server stream that returned an error")

				// a stream interceptor that fails after the stream ended
				cs, c = stream("Finite", &grpc.StreamDesc{ServerStreams: true}, "x-after", "panic")
				_ = cs.SendMsg(&emptypb.Empty{})
				_ = cs.CloseSend()
				var serr error
				for serr == nil {
					serr = cs.RecvMsg(&wrapperspb.Int64Value{})
				}
				wantCode(t, serr, codes.Internal)
				c()
				fine("a stream interceptor that panicked")

				// a cleanup that fails: at the end of the handler for the function scope (before
				// the first element of a stream), after the status for the request scope
				w.failClose.Store(true)
				if err := unary("Fine", &emptypb.Empty{}); scope == fastapi.ScopeFunction {
					wantCode(t, err, codes.Unknown)
				} else if err != nil {
					t.Errorf("a cleanup of the request scope failed the call: %v", err)
				}
				cs, c = stream("Finite", &grpc.StreamDesc{ServerStreams: true})
				_ = cs.SendMsg(&emptypb.Empty{})
				_ = cs.CloseSend()
				serr = nil
				for serr == nil {
					serr = cs.RecvMsg(&wrapperspb.Int64Value{})
				}
				if scope == fastapi.ScopeFunction {
					wantCode(t, serr, codes.Unknown)
				} else if !errors.Is(serr, io.EOF) {
					t.Errorf("a cleanup of the request scope failed the stream: %v", serr)
				}
				c()
				if err := w.app.WaitBackground(ctx); err != nil {
					t.Fatal(err)
				}
				w.failClose.Store(false)
				fine("a cleanup that failed")

				// a streamed message that is not valid, returned by the handler
				cs, c = stream("ClientBad", &grpc.StreamDesc{ClientStreams: true})
				sendInts(t, cs, 1, 0)
				st := wantCode(t, cs.RecvMsg(&wrapperspb.Int64Value{}), codes.InvalidArgument)
				if !strings.Contains(st.Message(), "validation error in message 2") {
					t.Errorf("message = %q", st.Message())
				}
				c()
				fine("a client stream that returned a validation error")

				cs, c = stream("Forever", &grpc.StreamDesc{ServerStreams: true})
				_ = cs.SendMsg(&emptypb.Empty{})
				_ = cs.CloseSend()
				if err := cs.RecvMsg(&wrapperspb.Int64Value{}); err != nil {
					t.Fatal(err)
				}
				c() // the client abandons the stream
				fine("a stream that the client abandoned")

				cs, c = stream("Seqpanic", &grpc.StreamDesc{ServerStreams: true})
				_ = cs.SendMsg(&emptypb.Empty{})
				_ = cs.CloseSend()
				for cs.RecvMsg(&wrapperspb.Int64Value{}) == nil {
				}
				c()
				fine("a sequence that panicked")

				cs, c = stream("EarlyReturn", &grpc.StreamDesc{ClientStreams: true})
				_ = cs.SendMsg(wrapperspb.Int64(1))
				_ = cs.SendMsg(wrapperspb.Int64(2))
				_ = cs.RecvMsg(&wrapperspb.Int64Value{})
				c()
				fine("a client stream that returned early")

				cs, c = stream("Quit", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true})
				_ = cs.SendMsg(wrapperspb.String("a"))
				if err := cs.RecvMsg(&wrapperspb.StringValue{}); !errors.Is(err, io.EOF) {
					t.Fatalf("Quit: %v", err)
				}
				c()
				fine("a bidi stream that returned early")

				cs, c = stream("BidiPanic", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true})
				_ = cs.SendMsg(wrapperspb.String("a"))
				wantCode(t, cs.RecvMsg(&wrapperspb.StringValue{}), codes.Internal)
				c()
				fine("a bidi stream that panicked")

				if err := w.app.WaitBackground(ctx); err != nil {
					t.Fatal(err)
				}
				deadline := time.Now().Add(5 * time.Second)
				for w.closed.Load() < w.opened.Load() && time.Now().Before(deadline) {
					time.Sleep(5 * time.Millisecond)
				}
				if w.opened.Load() != w.closed.Load() || w.opened.Load() < 10 {
					t.Errorf("opened %d, closed %d", w.opened.Load(), w.closed.Load())
				}
			})
		})
	}
}

// --- ParallelDependencies ---------------------------------------------------------------------

type pdA struct{}
type pdB struct{}

func pdApp(parallelSvc, parallelMethod *bool) (*fastapi.App, *atomic.Int32) {
	app := fastapi.New()
	var running, peak atomic.Int32
	work := func() {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		running.Add(-1)
	}
	fastapi.Provide(app, func(context.Context, struct{}) (pdA, error) { work(); return pdA{}, nil })
	fastapi.Provide(app, func(context.Context, struct{}) (pdB, error) { work(); return pdB{}, nil })
	var sopts []grpcx.ServiceOption
	if parallelSvc != nil {
		sopts = append(sopts, grpcx.ParallelDependencies(*parallelSvc))
	}
	var mopts []grpcx.MethodOption
	if parallelMethod != nil {
		mopts = append(mopts, grpcx.ParallelDependencies(*parallelMethod))
	}
	svc := grpcx.NewService("pd.v1.Par", sopts...)
	grpcx.Unary(svc, "Do", func(context.Context, struct {
		A pdA `depends:""`
		B pdB `depends:""`
	}) (struct{}, error) {
		return struct{}{}, nil
	}, mopts...)
	grpcx.Of(app).Mount(svc)
	return app, &peak
}

func TestParallelDependencies(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name          string
		svc, method   *bool
		wantParallel  bool
		wantPeakAtMax int32
	}{
		{"default is sequential", nil, nil, false, 1},
		{"service on", &yes, nil, true, 2},
		{"service off", &no, nil, false, 1},
		{"method on", nil, &yes, true, 2},
		{"method wins over the service", &yes, &no, false, 1},
		{"method on, service off", &no, &yes, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forEachTransport(t, func(t *testing.T, tr transportKind) {
				app, peak := pdApp(tc.svc, tc.method)
				conn := tr.dial(t, app)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := conn.Invoke(ctx, "/pd.v1.Par/Do", &emptypb.Empty{}, &emptypb.Empty{}); err != nil {
					t.Fatal(err)
				}
				if peak.Load() != tc.wantPeakAtMax {
					t.Errorf("peak = %d, want %d", peak.Load(), tc.wantPeakAtMax)
				}
			})
		})
	}
}

// --- the connection of the dependencies -------------------------------------------------------

type cxInfo struct {
	hasDeadline bool
	remaining   time.Duration
	host        string
	method      string
}

// The request that the dependencies see as the connection has the context of the call, the
// same on both transports: the deadline of grpc-timeout, and the path of the method.
func TestConnectionCarriesTheContextOfTheCall(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		fastapi.Provide(app, func(_ context.Context, in struct {
			Conn fastapi.HTTPConnection
		}) (cxInfo, error) {
			r := in.Conn.HTTPRequest()
			dl, ok := r.Context().Deadline()
			return cxInfo{hasDeadline: ok, remaining: time.Until(dl), host: r.Host, method: r.URL.Path}, nil
		})
		svc := grpcx.NewService("cx.v1.Conn")
		grpcx.Unary(svc, "Info", func(_ context.Context, in struct {
			I cxInfo `depends:""`
		}) (*cfItem, error) {
			return &cfItem{Name: fmt.Sprintf("%t|%t|%s|%t", in.I.hasDeadline, in.I.remaining > 0 && in.I.remaining <= 5*time.Second, in.I.method, in.I.host != "")}, nil
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var out wrapperspb.StringValue
		if err := conn.Invoke(ctx, "/cx.v1.Conn/Info", &emptypb.Empty{}, &out); err != nil {
			t.Fatal(err)
		}
		if want := "true|true|/cx.v1.Conn/Info|true"; out.GetValue() != want {
			t.Errorf("got %q, want %q", out.GetValue(), want)
		}
		if err := conn.Invoke(context.Background(), "/cx.v1.Conn/Info", &emptypb.Empty{}, &out); err != nil {
			t.Fatal(err)
		}
		if want := "false|false|/cx.v1.Conn/Info|true"; out.GetValue() != want {
			t.Errorf("without a deadline: got %q, want %q", out.GetValue(), want)
		}
	})
}

// --- many calls at once -----------------------------------------------------------------------

func TestManyConcurrentCalls(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		var opened, closed atomic.Int32
		type res struct{ n int64 }
		fastapi.ProvideWithCleanup(app, func(_ context.Context, in struct {
			N int64 `header:"x-n"`
		}) (res, fastapi.Cleanup, error) {
			opened.Add(1)
			return res{n: in.N}, func(context.Context, error) error { closed.Add(1); return nil }, nil
		}, fastapi.ProvideMaxConcurrency(4))
		svc := grpcx.NewService("cc.v1.Many")
		grpcx.Unary(svc, "Echo", func(_ context.Context, in struct {
			R res   `depends:""`
			V int64 `pb:"1" ge:"0"`
		}) (*cfCount, error) {
			time.Sleep(time.Millisecond)
			return &cfCount{N: in.R.n*1000 + in.V}, nil
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)

		var wg sync.WaitGroup
		errs := make(chan error, 32)
		for i := range 32 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(metadata.AppendToOutgoingContext(context.Background(), "x-n", fmt.Sprint(i)), 20*time.Second)
				defer cancel()
				var out wrapperspb.Int64Value
				if err := conn.Invoke(ctx, "/cc.v1.Many/Echo", wrapperspb.Int64(int64(i)), &out); err != nil {
					errs <- err
					return
				}
				if want := int64(i)*1000 + int64(i); out.GetValue() != want {
					errs <- fmt.Errorf("call %d: got %d, want %d", i, out.GetValue(), want)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		if err := app.WaitBackground(context.Background()); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for closed.Load() < 32 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if opened.Load() != 32 || closed.Load() != 32 {
			t.Errorf("opened %d, closed %d, want 32 each", opened.Load(), closed.Load())
		}
	})
}
