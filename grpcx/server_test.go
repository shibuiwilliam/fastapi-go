package grpcx_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// hookServer is a TestService whose methods are the functions a test sets; the others are
// Unimplemented.
type hookServer struct {
	testpb.UnimplementedTestServiceServer
	emptyCall           func(context.Context, *testpb.Empty) (*testpb.Empty, error)
	unaryCall           func(context.Context, *testpb.SimpleRequest) (*testpb.SimpleResponse, error)
	streamingOutputCall func(*testpb.StreamingOutputCallRequest, testpb.TestService_StreamingOutputCallServer) error
	streamingInputCall  func(testpb.TestService_StreamingInputCallServer) error
	fullDuplexCall      func(testpb.TestService_FullDuplexCallServer) error
}

func (h *hookServer) EmptyCall(ctx context.Context, in *testpb.Empty) (*testpb.Empty, error) {
	if h.emptyCall == nil {
		return h.UnimplementedTestServiceServer.EmptyCall(ctx, in)
	}
	return h.emptyCall(ctx, in)
}

func (h *hookServer) UnaryCall(ctx context.Context, in *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
	if h.unaryCall == nil {
		return h.UnimplementedTestServiceServer.UnaryCall(ctx, in)
	}
	return h.unaryCall(ctx, in)
}

func (h *hookServer) StreamingOutputCall(in *testpb.StreamingOutputCallRequest, s testpb.TestService_StreamingOutputCallServer) error {
	if h.streamingOutputCall == nil {
		return h.UnimplementedTestServiceServer.StreamingOutputCall(in, s)
	}
	return h.streamingOutputCall(in, s)
}

func (h *hookServer) StreamingInputCall(s testpb.TestService_StreamingInputCallServer) error {
	if h.streamingInputCall == nil {
		return h.UnimplementedTestServiceServer.StreamingInputCall(s)
	}
	return h.streamingInputCall(s)
}

func (h *hookServer) FullDuplexCall(s testpb.TestService_FullDuplexCallServer) error {
	if h.fullDuplexCall == nil {
		return h.UnimplementedTestServiceServer.FullDuplexCall(s)
	}
	return h.fullDuplexCall(s)
}

func hookApp(t testing.TB, h *hookServer, opts ...grpcx.ServerOption) *fastapi.App {
	t.Helper()
	app := newApp(t, opts...)
	testpb.RegisterTestServiceServer(grpcx.Of(app), h)
	return app
}

func TestOfReturnsTheServerOfTheApp(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	s := grpcx.Of(app, grpcx.MaxRecvMsgSize(1<<20))
	if s == nil || grpcx.Of(app) != s {
		t.Fatal("Of must return the same Server for an App")
	}
	if other := grpcx.Of(fastapi.New()); other == s {
		t.Fatal("two Apps share a Server")
	}
	// A second Of with options would be silently ignored: it panics.
	assertPanics(t, "options at the second Of", func() { grpcx.Of(app, grpcx.MaxSendMsgSize(1)) })
	assertPanics(t, "nil App", func() { grpcx.Of(nil) })
}

func TestOfAfterBuildPanics(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	assertPanics(t, "Of after Build", func() { grpcx.Of(app) })
}

func TestRegisterServiceChecks(t *testing.T) {
	t.Parallel()
	t.Run("an implementation that is not the handler type", func(t *testing.T) {
		t.Parallel()
		assertPanics(t, "bad impl", func() {
			grpcx.Of(fastapi.New()).RegisterService(&testpb.TestService_ServiceDesc, struct{}{})
		})
	})
	t.Run("a nil description", func(t *testing.T) {
		t.Parallel()
		assertPanics(t, "nil desc", func() { grpcx.Of(fastapi.New()).RegisterService(nil, &testServer{}) })
	})
	t.Run("after Build", func(t *testing.T) {
		t.Parallel()
		app := fastapi.New()
		s := grpcx.Of(app)
		if err := app.Build(); err == nil {
			// Of after Build panics, so the Server was created before it; registering is too late.
			assertPanics(t, "RegisterService after Build", func() { s.RegisterService(&testpb.TestService_ServiceDesc, &testServer{}) })
		} else {
			t.Fatal(err)
		}
	})
}

func TestDuplicateServiceIsABuildError(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "grpc.testing.TestService") || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("Build error = %v, want one that names the service and says twice", err)
	}
}

func TestGetServiceInfo(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	s := grpcx.Of(app)
	testpb.RegisterTestServiceServer(s, &testServer{})
	info, ok := s.GetServiceInfo()["grpc.testing.TestService"]
	if !ok {
		t.Fatalf("services = %v", s.GetServiceInfo())
	}
	want := map[string][2]bool{ // client stream, server stream
		"EmptyCall": {false, false}, "UnaryCall": {false, false}, "StreamingOutputCall": {false, true},
		"StreamingInputCall": {true, false}, "FullDuplexCall": {true, true}, "HalfDuplexCall": {true, true},
	}
	got := map[string][2]bool{}
	for _, m := range info.Methods {
		got[m.Name] = [2]bool{m.IsClientStream, m.IsServerStream}
	}
	for name, flags := range want {
		if got[name] != flags {
			t.Errorf("method %s = %v, want %v", name, got[name], flags)
		}
	}
	if info.Metadata != "grpc/testing/test.proto" {
		t.Errorf("Metadata = %v", info.Metadata)
	}
}

func TestRequiresHTTP2(t *testing.T) {
	t.Parallel()
	withGRPC := fastapi.New()
	grpcx.Of(withGRPC)
	dedicatedOnly := fastapi.New()
	grpcx.Of(dedicatedOnly, grpcx.SamePort(false))
	for _, tt := range []struct {
		name string
		app  *fastapi.App
		want bool
	}{
		{"an App that serves gRPC", withGRPC, true},
		{"an App without gRPC", fastapi.New(), false},
		{"gRPC on a dedicated port only", dedicatedOnly, false},
	} {
		if err := tt.app.Build(); err != nil {
			t.Fatal(err)
		}
		if got := tt.app.RequiresHTTP2(); got != tt.want {
			t.Errorf("%s: RequiresHTTP2 = %v, want %v", tt.name, got, tt.want)
		}
	}
	var _ uvicorn.HTTP2Requirer = withGRPC
}

func TestOptionsAreChecked(t *testing.T) {
	t.Parallel()
	assertPanics(t, "negative MaxRecvMsgSize", func() { grpcx.MaxRecvMsgSize(-1) })
	assertPanics(t, "negative MaxSendMsgSize", func() { grpcx.MaxSendMsgSize(-1) })
}

// REST and gRPC are served by one App on one port; the HTTP middleware is for REST only.
func TestOnePortServesRESTAndGRPC(t *testing.T) {
	leakCheck(t)
	var mwSaw atomic.Int32
	app := fastapi.New()
	fastapi.Get(app, "/ping", func(context.Context, struct{}) (map[string]string, error) {
		return map[string]string{"pong": "yes"}, nil
	}, fastapi.Name("ping"))
	app.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mwSaw.Add(1)
			w.Header().Set("X-Middleware", "1")
			next.ServeHTTP(w, r)
		})
	})
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	base, client := rawServer(t, app)

	resp, err := client.Get(base + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"pong"`) || resp.Header.Get("X-Middleware") != "1" {
		t.Fatalf("REST: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if mwSaw.Load() != 1 {
		t.Fatalf("middleware saw %d requests", mwSaw.Load())
	}

	conn, err := dialInsecure(strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var hdr metadata.MD
	_, err = testpb.NewTestServiceClient(conn).EmptyCall(context.Background(), &testpb.Empty{}, grpc.Header(&hdr))
	if err != nil {
		t.Fatalf("EmptyCall: %v", err)
	}
	if mwSaw.Load() != 1 || len(hdr.Get("x-middleware")) != 0 {
		t.Errorf("gRPC went through the HTTP middleware (saw %d, header %v)", mwSaw.Load(), hdr)
	}
}

// uvicorn serves an App with gRPC over h2c without being asked for HTTP/2: the App says it
// requires it.
func TestUvicornEnablesH2C(t *testing.T) {
	leakCheck(t)
	app := newApp(t)
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	srv := uvicorn.NewServer(app, uvicorn.Config{Host: "127.0.0.1", EphemeralPort: true, LogLevel: "error", NoAccessLog: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := srv.WaitStarted(wctx); err != nil {
		t.Fatal(err)
	}
	conn, err := dialInsecure(srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tc := testpb.NewTestServiceClient(conn)
	for i := range 3 { // unary and a stream, over one connection
		if _, err := tc.EmptyCall(wctx, &testpb.Empty{}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	stream, err := tc.StreamingOutputCall(wctx, &testpb.StreamingOutputCallRequest{
		ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseParameters: []*testpb.ResponseParameters{{Size: 10}, {Size: 20}},
	})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for {
		if _, err := stream.Recv(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("got %d messages, want 2", n)
	}
}

func TestSamePortOff(t *testing.T) {
	leakCheck(t)
	app := newApp(t, grpcx.SamePort(false))
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	conn := transports[0].dial(t, app)
	_, err := testpb.NewTestServiceClient(conn).EmptyCall(context.Background(), &testpb.Empty{})
	// The REST side answers 404, which a gRPC client reports as Unimplemented.
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("EmptyCall = %v, want Unimplemented", err)
	}
	// The same service on its dedicated port works.
	conn2 := transports[1].dial(t, newDedicatedApp(t))
	if _, err := testpb.NewTestServiceClient(conn2).EmptyCall(context.Background(), &testpb.Empty{}); err != nil {
		t.Fatalf("dedicated EmptyCall: %v", err)
	}
}

func newDedicatedApp(t testing.TB) *fastapi.App {
	app := newApp(t, grpcx.SamePort(false))
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	return app
}

func TestMessageSizeLimits(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name+"/receive", func(t *testing.T) {
			leakCheck(t)
			app := hookApp(t, &hookServer{unaryCall: func(context.Context, *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
				return &testpb.SimpleResponse{}, nil
			}}, grpcx.MaxRecvMsgSize(1<<10))
			conn := tr.dial(t, app)
			tc := testpb.NewTestServiceClient(conn)
			if _, err := tc.UnaryCall(context.Background(), &testpb.SimpleRequest{Payload: &testpb.Payload{Body: make([]byte, 500)}}); err != nil {
				t.Fatalf("a message below the limit: %v", err)
			}
			_, err := tc.UnaryCall(context.Background(), &testpb.SimpleRequest{Payload: &testpb.Payload{Body: make([]byte, 2000)}})
			st, _ := status.FromError(err)
			if st.Code() != codes.ResourceExhausted || !strings.Contains(st.Message(), "received message larger than max") {
				t.Fatalf("a message over the limit: %v", err)
			}
		})
		t.Run(tr.name+"/send", func(t *testing.T) {
			leakCheck(t)
			app := hookApp(t, &hookServer{unaryCall: func(_ context.Context, in *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
				return &testpb.SimpleResponse{Payload: &testpb.Payload{Body: make([]byte, in.GetResponseSize())}}, nil
			}}, grpcx.MaxSendMsgSize(1<<10))
			conn := tr.dial(t, app)
			tc := testpb.NewTestServiceClient(conn)
			if _, err := tc.UnaryCall(context.Background(), &testpb.SimpleRequest{ResponseSize: 500}); err != nil {
				t.Fatalf("a reply below the limit: %v", err)
			}
			_, err := tc.UnaryCall(context.Background(), &testpb.SimpleRequest{ResponseSize: 2000})
			st, _ := status.FromError(err)
			if st.Code() != codes.ResourceExhausted || !strings.Contains(st.Message(), "trying to send message larger than max") {
				t.Fatalf("a reply over the limit: %v", err)
			}
		})
	}
}

func TestLargeMessageWithinTheDefaultLimit(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			app := hookApp(t, &hookServer{unaryCall: func(_ context.Context, in *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
				return &testpb.SimpleResponse{Payload: in.GetPayload()}, nil
			}})
			conn := tr.dial(t, app)
			body := make([]byte, 3<<20) // under 4 MiB, in both directions
			for i := range body {
				body[i] = byte(i)
			}
			got, err := testpb.NewTestServiceClient(conn).UnaryCall(context.Background(), &testpb.SimpleRequest{Payload: &testpb.Payload{Body: body}})
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got.GetPayload(), &testpb.Payload{Body: body}) {
				t.Error("the echoed payload differs")
			}
		})
	}
}

func TestHandlerErrors(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			var calls atomic.Int32
			app := hookApp(t, &hookServer{unaryCall: func(ctx context.Context, in *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
				calls.Add(1)
				switch in.GetPayload().GetBody()[0] {
				case 1:
					return nil, status.Error(codes.NotFound, "no such thing")
				case 2:
					return nil, io.ErrClosedPipe // a plain error: Unknown with its message
				case 3:
					return nil, context.DeadlineExceeded
				case 4:
					return nil, context.Canceled
				case 5:
					panic("handler bug")
				}
				return &testpb.SimpleResponse{}, nil
			}})
			conn := tr.dial(t, app)
			tc := testpb.NewTestServiceClient(conn)
			call := func(n byte) error {
				_, err := tc.UnaryCall(context.Background(), &testpb.SimpleRequest{Payload: &testpb.Payload{Body: []byte{n}}})
				return err
			}
			for _, tt := range []struct {
				n    byte
				code codes.Code
				msg  string
				skip bool // grpc-go does not recover a panic: the dedicated port can not be tested
			}{
				{1, codes.NotFound, "no such thing", false},
				{2, codes.Unknown, "io: read/write on closed pipe", false},
				{3, codes.DeadlineExceeded, "", false},
				{4, codes.Canceled, "", false},
				{5, codes.Internal, "Internal Server Error", tr.name == "dedicated-port"},
			} {
				if tt.skip {
					continue
				}
				st, _ := status.FromError(call(tt.n))
				if st.Code() != tt.code || (tt.msg != "" && st.Message() != tt.msg) {
					t.Errorf("handler case %d: %v, want %v %q", tt.n, st, tt.code, tt.msg)
				}
			}
			if err := call(0); err != nil { // the server survived the panic
				t.Errorf("after the errors: %v", err)
			}
		})
	}
}

// The deadline of the client (grpc-timeout) ends the context of the handler on the server.
func TestDeadlineReachesTheHandler(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			got := make(chan error, 1)
			app := hookApp(t, &hookServer{unaryCall: func(ctx context.Context, _ *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
				<-ctx.Done()
				got <- ctx.Err()
				return nil, ctx.Err()
			}})
			conn := tr.dial(t, app)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			_, err := testpb.NewTestServiceClient(conn).UnaryCall(ctx, &testpb.SimpleRequest{})
			if status.Code(err) != codes.DeadlineExceeded {
				t.Fatalf("UnaryCall = %v, want DeadlineExceeded", err)
			}
			select {
			case e := <-got:
				// The client resets the stream when its own deadline passes, which can win against the
				// server's timer; TestWireDeadlineEndsTheHandler has no client deadline.
				if e != context.DeadlineExceeded && e != context.Canceled {
					t.Errorf("handler context error = %v", e)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the handler never saw its deadline")
			}
		})
	}
}

// A handler blocked in Recv wakes up when the deadline passes.
func TestDeadlineWakesUpARecv(t *testing.T) {
	leakCheck(t)
	got := make(chan error, 1)
	app := hookApp(t, &hookServer{streamingInputCall: func(s testpb.TestService_StreamingInputCallServer) error {
		_, err := s.Recv() // the client sends nothing
		got <- err
		return err
	}})
	base, client := rawServer(t, app)
	req, _ := http.NewRequest("POST", base+"/grpc.testing.TestService/StreamingInputCall", &blockingBody{done: make(chan struct{})})
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Grpc-Timeout", "100m")
	req.Header.Set("Te", "trailers")
	go func() {
		resp, err := client.Do(req)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	select {
	case err := <-got:
		if status.Code(err) != codes.DeadlineExceeded {
			t.Errorf("Recv = %v, want DeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Recv was not woken up by the deadline")
	}
	req.Body.(*blockingBody).Close()
}

// blockingBody is a request body that has no data until it is closed.
type blockingBody struct {
	once sync.Once
	done chan struct{}
}

func (b *blockingBody) Read([]byte) (int, error) { <-b.done; return 0, io.EOF }
func (b *blockingBody) Close() error             { b.once.Do(func() { close(b.done) }); return nil }

// The handler sees the cancellation of the client, and its goroutine ends.
func TestClientCancelReachesTheHandler(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			seen := make(chan error, 1)
			started := make(chan struct{})
			app := hookApp(t, &hookServer{streamingOutputCall: func(_ *testpb.StreamingOutputCallRequest, s testpb.TestService_StreamingOutputCallServer) error {
				close(started)
				<-s.Context().Done()
				seen <- s.Context().Err()
				return s.Context().Err()
			}})
			conn := tr.dial(t, app)
			ctx, cancel := context.WithCancel(context.Background())
			stream, err := testpb.NewTestServiceClient(conn).StreamingOutputCall(ctx, &testpb.StreamingOutputCallRequest{})
			if err != nil {
				t.Fatal(err)
			}
			<-started
			cancel()
			select {
			case e := <-seen:
				if e != context.Canceled {
					t.Errorf("handler context error = %v", e)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the handler never saw the cancellation")
			}
			if _, err := stream.Recv(); status.Code(err) != codes.Canceled {
				t.Errorf("Recv = %v, want Canceled", err)
			}
		})
	}
}

func TestPeerAndMetadataReachTheHandler(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			type seen struct {
				md     metadata.MD
				peer   *peer.Peer
				method string
			}
			ch := make(chan seen, 1)
			app := hookApp(t, &hookServer{emptyCall: func(ctx context.Context, _ *testpb.Empty) (*testpb.Empty, error) {
				md, _ := metadata.FromIncomingContext(ctx)
				p, _ := peer.FromContext(ctx)
				m, _ := grpc.Method(ctx)
				ch <- seen{md, p, m}
				return &testpb.Empty{}, nil
			}})
			conn := tr.dial(t, app)
			ctx := metadata.AppendToOutgoingContext(context.Background(), "x-token", "abc", "x-blob-bin", "\x00\x01\xff")
			if _, err := testpb.NewTestServiceClient(conn).EmptyCall(ctx, &testpb.Empty{}); err != nil {
				t.Fatal(err)
			}
			s := <-ch
			if s.md.Get("x-token")[0] != "abc" || s.md.Get("x-blob-bin")[0] != "\x00\x01\xff" {
				t.Errorf("metadata = %v", s.md)
			}
			if s.method != "/grpc.testing.TestService/EmptyCall" {
				t.Errorf("method = %q", s.method)
			}
			if s.peer == nil || !strings.HasPrefix(s.peer.Addr.String(), "127.0.0.1:") {
				t.Errorf("peer = %v", s.peer)
			}
			if got := s.md.Get("user-agent"); len(got) != 1 || !strings.HasPrefix(got[0], "grpc-go/") {
				t.Errorf("user-agent = %v", got)
			}
		})
	}
}

// Many calls at once on a connection: unary and streams (run with -race).
func TestConcurrentCalls(t *testing.T) {
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			app := newApp(t)
			testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
			conn := tr.dial(t, app)
			tc := testpb.NewTestServiceClient(conn)
			var wg sync.WaitGroup
			for i := range 32 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					size := int32(100 + i)
					if i%2 == 0 {
						r, err := tc.UnaryCall(ctx, &testpb.SimpleRequest{ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseSize: size})
						if err != nil || len(r.GetPayload().GetBody()) != int(size) {
							t.Errorf("unary %d: %v", i, err)
						}
						return
					}
					st, err := tc.FullDuplexCall(ctx)
					if err != nil {
						t.Errorf("stream %d: %v", i, err)
						return
					}
					for range 5 {
						if err := st.Send(&testpb.StreamingOutputCallRequest{
							ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseParameters: []*testpb.ResponseParameters{{Size: size}},
						}); err != nil {
							t.Errorf("send %d: %v", i, err)
							return
						}
						r, err := st.Recv()
						if err != nil || len(r.GetPayload().GetBody()) != int(size) {
							t.Errorf("recv %d: %v", i, err)
							return
						}
					}
					_ = st.CloseSend()
					if _, err := st.Recv(); err != io.EOF {
						t.Errorf("end %d: %v", i, err)
					}
				}()
			}
			wg.Wait()
		})
	}
}

func assertPanics(t testing.TB, what string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s did not panic", what)
		}
	}()
	f()
}
