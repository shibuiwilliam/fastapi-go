package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// The interceptors of the Server (UnaryInterceptors, StreamInterceptors): the first one given is
// the outermost, as with grpc.ChainUnaryInterceptor. They apply to both transports and to both
// modes.

func tracing(ev *cfEvents, name string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		ev.add(name + "-in")
		resp, err := next(ctx, req)
		ev.add(name + "-out")
		return resp, err
	}
}

func TestUnaryInterceptorChain(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var ev cfEvents
		var seenReq any
		var seenErr error
		spy := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			seenReq = req
			resp, err := next(ctx, req)
			seenErr = err
			return resp, err
		}
		w := newCFWorld(t, grpcx.UnaryInterceptors(tracing(&ev, "a"), tracing(&ev, "b")), grpcx.UnaryInterceptors(spy))
		conn := tr.dial(t, w.app)

		var out wrapperspb.StringValue
		if err := rpc(t, conn, "Get", wrapperspb.Int64(5), &out); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(ev.all()); got != "[a-in b-in b-out a-out]" {
			t.Errorf("order = %s", got)
		}
		// the interceptor gets the request as the In struct, before the validation
		if in, ok := seenReq.(*cfGetIn); !ok || in.ID != 5 {
			t.Errorf("the interceptor saw %#v", seenReq)
		}
		// and the error of the handler as it is, before the mapping to a status
		wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(500), &out), codes.Unknown)
		if seenErr == nil || seenErr.Error() != "boom" {
			t.Errorf("the interceptor saw the error %v", seenErr)
		}
		var ve fastapi.ValidationException
		wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(0), &out), codes.InvalidArgument)
		if !errors.As(seenErr, &ve) {
			t.Errorf("the interceptor saw %T for an invalid request", seenErr)
		}
	})
}

func TestUnaryInterceptorSeesHTTPException(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var seen error
		ic := func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			resp, err := next(ctx, req)
			seen = err
			return resp, err
		}
		w := newEMWorld(t, []grpcx.ServerOption{grpcx.UnaryInterceptors(ic)}, nil)
		conn := tr.dial(t, w.app)
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(404)), codes.NotFound)
		var he *fastapi.HTTPException
		if !errors.As(seen, &he) || he.StatusCode != 404 {
			t.Errorf("the interceptor saw %v (%T)", seen, seen)
		}
	})
}

// An interceptor runs before the validation and the dependencies: it can refuse a call, change
// the context the handler gets, and the provider does not run for a refused call.
func TestUnaryInterceptorRefusesAndChangesContext(t *testing.T) {
	type key struct{}
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var provided, handled int
		ic := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			md, _ := metadata.FromIncomingContext(ctx)
			if len(md.Get("x-deny")) > 0 {
				return nil, status.Error(codes.PermissionDenied, "denied by the interceptor")
			}
			return next(context.WithValue(ctx, key{}, "from the interceptor"), req)
		}
		app := fastapi.New()
		type dep struct{ v string }
		fastapi.Provide(app, func(ctx context.Context, _ struct{}) (dep, error) {
			provided++
			s, _ := ctx.Value(key{}).(string)
			return dep{v: s}, nil
		})
		svc := grpcx.NewService("ic.v1.Svc")
		grpcx.Unary(svc, "Do", func(ctx context.Context, in struct {
			D dep `depends:""`
		}) (*cfItem, error) {
			handled++
			s, _ := ctx.Value(key{}).(string)
			return &cfItem{Name: s + "/" + in.D.v}, nil
		})
		grpcx.Of(app, grpcx.UnaryInterceptors(ic)).Mount(svc)
		conn := tr.dial(t, app)

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var out wrapperspb.StringValue
		if err := conn.Invoke(ctx, "/ic.v1.Svc/Do", &emptypb.Empty{}, &out); err != nil {
			t.Fatal(err)
		}
		if out.GetValue() != "from the interceptor/from the interceptor" {
			t.Errorf("out = %q", out.GetValue())
		}
		denied := metadata.AppendToOutgoingContext(ctx, "x-deny", "1")
		st := wantCode(t, conn.Invoke(denied, "/ic.v1.Svc/Do", &emptypb.Empty{}, &out), codes.PermissionDenied)
		if st.Message() != "denied by the interceptor" {
			t.Errorf("message = %q", st.Message())
		}
		if provided != 1 || handled != 1 {
			t.Errorf("provided %d, handled %d; want 1 and 1", provided, handled)
		}
	})
}

func TestStreamInterceptorChain(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var ev cfEvents
		mk := func(name string) grpc.StreamServerInterceptor {
			return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
				ev.add(fmt.Sprintf("%s-in %s client=%t server=%t", name, info.FullMethod, info.IsClientStream, info.IsServerStream))
				err := next(srv, ss)
				ev.add(name + "-out")
				return err
			}
		}
		w := newCFWorld(t, grpcx.StreamInterceptors(mk("a"), mk("b")))
		conn := tr.dial(t, w.app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		cs := newStream(ctx, t, conn, "Count", &grpc.StreamDesc{ServerStreams: true})
		_ = cs.SendMsg(wrapperspb.Int64(2))
		_ = cs.CloseSend()
		var out wrapperspb.Int64Value
		for {
			if err := cs.RecvMsg(&out); err != nil {
				if !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				break
			}
		}
		want := "[a-in /cf.v1.Items/Count client=false server=true b-in /cf.v1.Items/Count client=false server=true b-out a-out]"
		deadline := time.Now().Add(5 * time.Second)
		for fmt.Sprint(ev.all()) != want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if got := fmt.Sprint(ev.all()); got != want {
			t.Errorf("events = %s\nwant      %s", got, want)
		}

		// a client stream and a bidi stream go through the chain as well
		cs = newStream(ctx, t, conn, "Sum", &grpc.StreamDesc{ClientStreams: true})
		sendInts(t, cs, 1, 2)
		if err := cs.RecvMsg(&out); err != nil || out.GetValue() != 3 {
			t.Errorf("Sum = %d, %v", out.GetValue(), err)
		}
		// an interceptor that refuses ends the call with its status
		w2 := newCFWorld(t, grpcx.StreamInterceptors(func(any, grpc.ServerStream, *grpc.StreamServerInfo, grpc.StreamHandler) error {
			return status.Error(codes.Unauthenticated, "no")
		}))
		conn2 := tr.dial(t, w2.app)
		cs = newStream(ctx, t, conn2, "Count", &grpc.StreamDesc{ServerStreams: true})
		_ = cs.SendMsg(wrapperspb.Int64(2))
		_ = cs.CloseSend()
		wantCode(t, cs.RecvMsg(&out), codes.Unauthenticated)
	})
}

// A stream interceptor sees the error of the method as it is too (HTTPException), and the
// client gets the mapped status.
func TestStreamInterceptorSeesRawError(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var seen error
		ic := func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, next grpc.StreamHandler) error {
			seen = next(srv, ss)
			return seen
		}
		app := fastapi.New()
		svc := grpcx.NewService("ic.v1.Stream")
		grpcx.ClientStream(svc, "Fail", func(context.Context, struct{}, iter.Seq2[*cfNum, error]) (*cfItem, error) {
			return nil, fastapi.NewHTTPException(409, "conflict")
		})
		grpcx.Of(app, grpcx.StreamInterceptors(ic)).Mount(svc)
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/ic.v1.Stream/Fail")
		if err != nil {
			t.Fatal(err)
		}
		_ = cs.CloseSend()
		st := wantCode(t, cs.RecvMsg(&wrapperspb.StringValue{}), codes.AlreadyExists)
		if st.Message() != "conflict" {
			t.Errorf("message = %q", st.Message())
		}
		var he *fastapi.HTTPException
		if !errors.As(seen, &he) {
			t.Errorf("the interceptor saw %v (%T)", seen, seen)
		}
	})
}

// The standard mode: the interceptors apply to the services that protoc generated.
func TestInterceptorsOnStandardMode(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var ev cfEvents
		h := &hookServer{
			emptyCall: func(context.Context, *testpb.Empty) (*testpb.Empty, error) {
				ev.add("handler")
				return &testpb.Empty{}, nil
			},
			streamingInputCall: func(s testpb.TestService_StreamingInputCallServer) error {
				ev.add("stream handler")
				for {
					if _, err := s.Recv(); err != nil {
						break
					}
				}
				return s.SendAndClose(&testpb.StreamingInputCallResponse{})
			},
		}
		app := hookApp(t, h,
			grpcx.UnaryInterceptors(tracing(&ev, "u")),
			grpcx.StreamInterceptors(func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
				ev.add("s-in " + info.FullMethod)
				return next(srv, ss)
			}))
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c := testpb.NewTestServiceClient(conn)
		if _, err := c.EmptyCall(ctx, &testpb.Empty{}); err != nil {
			t.Fatal(err)
		}
		cs, err := c.StreamingInputCall(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cs.CloseAndRecv(); err != nil {
			t.Fatal(err)
		}
		want := "[u-in handler u-out s-in /grpc.testing.TestService/StreamingInputCall stream handler]"
		if got := fmt.Sprint(ev.all()); got != want {
			t.Errorf("events = %s\nwant      %s", got, want)
		}
	})
}

func TestInterceptorOptionPanics(t *testing.T) {
	t.Parallel()
	assertPanics(t, "nil unary", func() { grpcx.UnaryInterceptors(nil) })
	assertPanics(t, "nil stream", func() { grpcx.StreamInterceptors(nil) })
}
