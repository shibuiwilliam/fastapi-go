package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/mem"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
)

// The message types of the tests are wire-compatible with the well-known wrappers, so the
// client side needs no generated code: cfItem is a StringValue, cfCount and the request types
// are Int64Values.

type cfGetIn struct {
	ID int64 `pb:"1" ge:"1"`
}

type cfItem struct {
	Name string `json:"name" pb:"1"`
}

type cfCount struct {
	N int64 `json:"n" pb:"1"`
}

type cfCountIn struct {
	N int64 `pb:"1"`
}

// cfNum is a streamed request: negative numbers are invalid.
type cfNum struct {
	N int64 `json:"n" pb:"1" ge:"0"`
}

// cfPos is a response that must be positive.
type cfPos struct {
	N int64 `json:"n" pb:"1" ge:"1"`
}

type cfStarIn struct {
	Body cfItem `pb:"*"`
}

type cfEvents struct {
	mu  sync.Mutex
	log []string
}

func (e *cfEvents) add(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.log = append(e.log, s)
}

func (e *cfEvents) all() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.log...)
}

// cfWorld is an App with the code-first service cf.v1.Items and what its handlers recorded.
type cfWorld struct {
	app *fastapi.App
	srv *grpcx.Server
	// streamEnded receives when the sequence of Count ended, with the reason.
	streamEnded chan string
	// bidiEnded receives when Echo returned.
	bidiEnded chan error
	events    cfEvents
}

func newCFWorld(t testing.TB, opts ...grpcx.ServerOption) *cfWorld {
	t.Helper()
	w := &cfWorld{app: fastapi.New(), streamEnded: make(chan string, 8), bidiEnded: make(chan error, 8)}
	w.srv = grpcx.Of(w.app, opts...)
	svc := grpcx.NewService("cf.v1.Items", grpcx.Description("The items."))

	grpcx.Unary(svc, "Get", func(_ context.Context, in cfGetIn) (*cfItem, error) {
		switch in.ID {
		case 404:
			return nil, status.Error(codes.NotFound, "no such item")
		case 500:
			return nil, errors.New("boom")
		case 666:
			panic("kaboom")
		case 777:
			return nil, nil
		}
		return &cfItem{Name: fmt.Sprint("item-", in.ID)}, nil
	}, grpcx.Description("Get an item."))
	grpcx.Unary(svc, "Ping", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil })
	grpcx.Unary(svc, "Star", func(_ context.Context, in cfStarIn) (cfItem, error) {
		return cfItem{Name: "star:" + in.Body.Name}, nil
	})
	grpcx.Unary(svc, "Bad", func(context.Context, struct{}) (*cfPos, error) { return &cfPos{N: 0}, nil })

	grpcx.ServerStream(svc, "Count", func(ctx context.Context, in cfCountIn) (iter.Seq2[*cfCount, error], error) {
		if in.N < 0 {
			return nil, status.Error(codes.OutOfRange, "negative")
		}
		return func(yield func(*cfCount, error) bool) {
			for i := int64(0); i < in.N; i++ {
				if ctx.Err() != nil {
					w.streamEnded <- "ctx:" + ctx.Err().Error()
					return
				}
				if i == 3 && in.N == 100 { // an error in the middle
					yield(nil, status.Error(codes.DataLoss, "lost"))
					w.streamEnded <- "error"
					return
				}
				if !yield(&cfCount{N: i}, nil) {
					w.streamEnded <- "stopped"
					return
				}
			}
			w.streamEnded <- "done"
		}, nil
	})

	grpcx.ClientStream(svc, "Sum", func(_ context.Context, _ struct{}, reqs iter.Seq2[*cfNum, error]) (*cfCount, error) {
		var sum int64
		for r, err := range reqs {
			if err != nil {
				return nil, err
			}
			sum += r.N
		}
		return &cfCount{N: sum}, nil
	})
	grpcx.ClientStream(svc, "SumSkipInvalid", func(_ context.Context, _ struct{}, reqs iter.Seq2[*cfNum, error]) (*cfCount, error) {
		var sum, bad int64
		for r, err := range reqs {
			if err != nil {
				var ve fastapi.ValidationException
				if !errors.As(err, &ve) {
					return nil, err
				}
				bad++
				continue
			}
			sum += r.N
		}
		return &cfCount{N: sum*1000 + bad}, nil
	})

	grpcx.BidiStream(svc, "Echo", func(_ context.Context, _ struct{}, st *grpcx.Stream[*cfItem, *cfItem]) (err error) {
		defer func() { w.bidiEnded <- err }()
		for req, err := range st.All() {
			if err != nil {
				return err
			}
			if err := st.Send(&cfItem{Name: "echo:" + req.Name}); err != nil {
				return err
			}
		}
		return nil
	})
	grpcx.BidiStream(svc, "Recv", func(_ context.Context, _ struct{}, st *grpcx.Stream[*cfItem, *cfItem]) error {
		for {
			req, err := st.Recv()
			if errors.Is(err, io.EOF) {
				return st.Send(&cfItem{Name: "eof"})
			}
			if err != nil {
				return err
			}
			if req.Name == "stop" {
				return status.Error(codes.Aborted, "stopped by the client")
			}
		}
	})

	grpcx.BidiStream(svc, "BadSend", func(_ context.Context, _ struct{}, st *grpcx.Stream[*cfItem, *cfPos]) error {
		err := st.Send(&cfPos{N: 0}) // breaks ge:"1": not sent
		var rve *fastapi.ResponseValidationError
		if !errors.As(err, &rve) {
			return fmt.Errorf("Send = %v, want a ResponseValidationError", err)
		}
		return st.Send(&cfPos{N: 1})
	})
	// Pump sends from its own goroutine while the handler receives: the two directions do not
	// wait for each other.
	grpcx.BidiStream(svc, "Pump", func(_ context.Context, _ struct{}, st *grpcx.Stream[*cfItem, *cfItem]) error {
		var wg sync.WaitGroup
		var sendErr error
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 20 {
				if sendErr = st.Send(&cfItem{Name: fmt.Sprint("out", i)}); sendErr != nil {
					return
				}
			}
		}()
		got := 0
		for _, err := range st.All() {
			if err != nil {
				return err
			}
			got++
		}
		wg.Wait()
		if sendErr != nil {
			return sendErr
		}
		return st.Send(&cfItem{Name: fmt.Sprint("received ", got)})
	})

	w.srv.Mount(svc)
	return w
}

func rpc(t testing.TB, conn *grpc.ClientConn, method string, in, out proto.Message, opts ...grpc.CallOption) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return conn.Invoke(ctx, "/cf.v1.Items/"+method, in, out, opts...)
}

func wantCode(t testing.TB, err error, code codes.Code) *status.Status {
	t.Helper()
	st, _ := status.FromError(err)
	if st.Code() != code {
		t.Fatalf("code = %v (%v), want %v", st.Code(), err, code)
	}
	return st
}

func forEachTransport(t *testing.T, fn func(t *testing.T, tr transportKind)) {
	t.Helper()
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			fn(t, tr)
		})
	}
}

func TestCodeFirstUnary(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)

		var item wrapperspb.StringValue
		if err := rpc(t, conn, "Get", wrapperspb.Int64(7), &item); err != nil {
			t.Fatal(err)
		}
		if item.GetValue() != "item-7" {
			t.Errorf("Get = %q", item.GetValue())
		}

		var empty emptypb.Empty
		if err := rpc(t, conn, "Ping", &emptypb.Empty{}, &empty); err != nil {
			t.Errorf("Ping: %v", err)
		}

		// pb:"*" makes the type of the field the request message; the response is a value
		var star wrapperspb.StringValue
		if err := rpc(t, conn, "Star", wrapperspb.String("x"), &star); err != nil {
			t.Fatal(err)
		}
		if star.GetValue() != "star:x" {
			t.Errorf("Star = %q", star.GetValue())
		}
	})
}

func TestCodeFirstUnaryErrors(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		var item wrapperspb.StringValue

		// a status error passes as it is
		st := wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(404), &item), codes.NotFound)
		if st.Message() != "no such item" {
			t.Errorf("message = %q", st.Message())
		}
		// any other error is Unknown with its text (grpc-go's rule)
		st = wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(500), &item), codes.Unknown)
		if st.Message() != "boom" {
			t.Errorf("message = %q", st.Message())
		}
		// a panic is recovered: Internal, and the server goes on
		st = wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(666), &item), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		// a nil response message is a server error
		wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(777), &item), codes.Internal)
		// a response that breaks its constraints is a server error, and says nothing of it
		st = wantCode(t, rpc(t, conn, "Bad", &emptypb.Empty{}, &wrapperspb.Int64Value{}), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		// the request is validated: ge:"1"
		st = wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(0), &item), codes.InvalidArgument)
		if !strings.Contains(st.Message(), "greater than or equal to 1") {
			t.Errorf("message = %q", st.Message())
		}
		// and the server still answers
		if err := rpc(t, conn, "Get", wrapperspb.Int64(1), &item); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCodeFirstUnknownMethod(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		wantCode(t, rpc(t, conn, "Nope", &emptypb.Empty{}, &emptypb.Empty{}), codes.Unimplemented)
	})
}

func newStream(ctx context.Context, t testing.TB, conn *grpc.ClientConn, method string, desc *grpc.StreamDesc) grpc.ClientStream {
	t.Helper()
	cs, err := conn.NewStream(ctx, desc, "/cf.v1.Items/"+method)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestCodeFirstServerStream(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t)
		conn := tr.dial(t, w.app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		cs := newStream(ctx, t, conn, "Count", &grpc.StreamDesc{ServerStreams: true})
		if err := cs.SendMsg(wrapperspb.Int64(5)); err != nil {
			t.Fatal(err)
		}
		if err := cs.CloseSend(); err != nil {
			t.Fatal(err)
		}
		var got []int64
		for {
			var m wrapperspb.Int64Value
			err := cs.RecvMsg(&m)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, m.GetValue())
		}
		if fmt.Sprint(got) != "[0 1 2 3 4]" {
			t.Errorf("got %v", got)
		}
		if r := <-w.streamEnded; r != "done" {
			t.Errorf("sequence ended with %q", r)
		}
	})
}

func TestCodeFirstServerStreamErrors(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t)
		conn := tr.dial(t, w.app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		recvAll := func(n int64) (count int, err error) {
			cs := newStream(ctx, t, conn, "Count", &grpc.StreamDesc{ServerStreams: true})
			if err := cs.SendMsg(wrapperspb.Int64(n)); err != nil {
				t.Fatal(err)
			}
			_ = cs.CloseSend()
			for {
				var m wrapperspb.Int64Value
				if err := cs.RecvMsg(&m); err != nil {
					if errors.Is(err, io.EOF) {
						return count, nil
					}
					return count, err
				}
				count++
			}
		}

		// the handler fails before it returns a sequence
		_, err := recvAll(-1)
		wantCode(t, err, codes.OutOfRange)
		// the sequence yields an error after three elements
		count, err := recvAll(100)
		st := wantCode(t, err, codes.DataLoss)
		if count != 3 || st.Message() != "lost" {
			t.Errorf("count = %d, message = %q", count, st.Message())
		}
		if r := <-w.streamEnded; r != "error" {
			t.Errorf("sequence ended with %q", r)
		}
	})
}

// A client that goes away ends the sequence: the handler is not left running.
func TestCodeFirstServerStreamClientCancels(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t)
		conn := tr.dial(t, w.app)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		cs := newStream(ctx, t, conn, "Count", &grpc.StreamDesc{ServerStreams: true})
		if err := cs.SendMsg(wrapperspb.Int64(1 << 40)); err != nil {
			t.Fatal(err)
		}
		_ = cs.CloseSend()
		var m wrapperspb.Int64Value
		if err := cs.RecvMsg(&m); err != nil {
			t.Fatal(err)
		}
		cancel()
		select {
		case r := <-w.streamEnded:
			if r == "done" {
				t.Errorf("the sequence ran to the end")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the sequence was not stopped when the client went away")
		}
	})
}

// sendInts sends the numbers and closes the send side. A server that has already ended the
// call (a validation error of an earlier message) makes SendMsg return io.EOF: the status
// is then in the result of RecvMsg, and the caller reads it there. How fast the server
// answers is up to the machine, so a test cannot assume that every message goes out.
func sendInts(t testing.TB, cs grpc.ClientStream, ns ...int64) {
	t.Helper()
	for _, n := range ns {
		if err := cs.SendMsg(wrapperspb.Int64(n)); err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			t.Fatal(err)
		}
	}
	if err := cs.CloseSend(); err != nil {
		t.Fatal(err)
	}
}

func TestCodeFirstClientStream(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		desc := &grpc.StreamDesc{ClientStreams: true}

		cs := newStream(ctx, t, conn, "Sum", desc)
		sendInts(t, cs, 1, 2, 3, 4)
		var sum wrapperspb.Int64Value
		if err := cs.RecvMsg(&sum); err != nil {
			t.Fatal(err)
		}
		if sum.GetValue() != 10 {
			t.Errorf("sum = %d", sum.GetValue())
		}

		// no message at all is a valid client stream
		cs = newStream(ctx, t, conn, "Sum", desc)
		sendInts(t, cs)
		if err := cs.RecvMsg(&sum); err != nil || sum.GetValue() != 0 {
			t.Errorf("empty: %d, %v", sum.GetValue(), err)
		}

		// an invalid message ends it with InvalidArgument when the handler returns the error
		cs = newStream(ctx, t, conn, "Sum", desc)
		sendInts(t, cs, 1, -2, 3)
		st := wantCode(t, cs.RecvMsg(&sum), codes.InvalidArgument)
		if !strings.Contains(st.Message(), "greater than or equal to 0") {
			t.Errorf("message = %q", st.Message())
		}

		// the handler may go on after a validation error: the next messages are read
		cs = newStream(ctx, t, conn, "SumSkipInvalid", desc)
		sendInts(t, cs, 1, -2, 3, -4)
		if err := cs.RecvMsg(&sum); err != nil || sum.GetValue() != 4*1000+2 {
			t.Errorf("skip invalid: %d, %v", sum.GetValue(), err)
		}
	})
}

func TestCodeFirstBidiSend(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		// a response that breaks its tags is not sent, and the handler sees the error
		cs := newStream(ctx, t, conn, "BadSend", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true})
		_ = cs.CloseSend()
		var n wrapperspb.Int64Value
		if err := cs.RecvMsg(&n); err != nil || n.GetValue() != 1 {
			t.Fatalf("first message = %d, %v; want the valid one", n.GetValue(), err)
		}
		if err := cs.RecvMsg(&n); !errors.Is(err, io.EOF) {
			t.Fatalf("after it: %v, want io.EOF (a handler that got the validation error ends with OK)", err)
		}

		// Send and Recv from different goroutines
		cs = newStream(ctx, t, conn, "Pump", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true})
		var sendWG sync.WaitGroup
		sendWG.Add(1)
		go func() {
			defer sendWG.Done()
			for i := range 20 {
				if err := cs.SendMsg(wrapperspb.String(fmt.Sprint("in", i))); err != nil {
					t.Errorf("SendMsg: %v", err)
					return
				}
			}
			_ = cs.CloseSend()
		}()
		var last string
		count := 0
		for {
			var m wrapperspb.StringValue
			if err := cs.RecvMsg(&m); err != nil {
				if !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				break
			}
			last = m.GetValue()
			count++
		}
		sendWG.Wait()
		if count != 21 || last != "received 20" {
			t.Errorf("got %d messages, last %q", count, last)
		}
	})
}

func TestCodeFirstBidi(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t)
		conn := tr.dial(t, w.app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		desc := &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}

		cs := newStream(ctx, t, conn, "Echo", desc)
		for i := range 5 { // ping-pong: each answer before the next question
			if err := cs.SendMsg(wrapperspb.String(fmt.Sprint("m", i))); err != nil {
				t.Fatal(err)
			}
			var got wrapperspb.StringValue
			if err := cs.RecvMsg(&got); err != nil {
				t.Fatal(err)
			}
			if got.GetValue() != fmt.Sprint("echo:m", i) {
				t.Errorf("answer %d = %q", i, got.GetValue())
			}
		}
		_ = cs.CloseSend()
		if err := cs.RecvMsg(&wrapperspb.StringValue{}); !errors.Is(err, io.EOF) {
			t.Errorf("after CloseSend: %v, want io.EOF", err)
		}
		if err := <-w.bidiEnded; err != nil {
			t.Errorf("the handler returned %v", err)
		}

		// the handler ends the call with a status while the client could still send
		cs = newStream(ctx, t, conn, "Recv", desc)
		_ = cs.SendMsg(wrapperspb.String("a"))
		_ = cs.SendMsg(wrapperspb.String("stop"))
		var got wrapperspb.StringValue
		for {
			if err := cs.RecvMsg(&got); err != nil {
				wantCode(t, err, codes.Aborted)
				break
			}
		}

		// Recv returns io.EOF at half-close, and Send may follow
		cs = newStream(ctx, t, conn, "Recv", desc)
		_ = cs.SendMsg(wrapperspb.String("a"))
		_ = cs.CloseSend()
		if err := cs.RecvMsg(&got); err != nil || got.GetValue() != "eof" {
			t.Errorf("eof: %q, %v", got.GetValue(), err)
		}
	})
}

// A client that cancels ends the receiving of the handler.
func TestCodeFirstBidiClientCancels(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t)
		conn := tr.dial(t, w.app)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cs := newStream(ctx, t, conn, "Echo", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true})
		_ = cs.SendMsg(wrapperspb.String("a"))
		if err := cs.RecvMsg(&wrapperspb.StringValue{}); err != nil {
			t.Fatal(err)
		}
		cancel()
		select {
		case err := <-w.bidiEnded:
			if err == nil {
				t.Error("the handler saw a clean end, want the cancellation")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the handler is still running after the client went away")
		}
	})
}

// rawCodec sends and receives bytes as they are, to send what no message type would write.
type rawCodec struct{}

func (rawCodec) Marshal(v any) (mem.BufferSlice, error) {
	return mem.BufferSlice{mem.SliceBuffer(*(v.(*[]byte)))}, nil
}
func (rawCodec) Unmarshal(d mem.BufferSlice, v any) error {
	*(v.(*[]byte)) = d.Materialize()
	return nil
}
func (rawCodec) Name() string { return "proto" }

// A message that is not protobuf is Internal with grpc-go's text, in every kind of method.
func TestCodeFirstWireFailure(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		garbage := []byte{0x0a, 0xff, 0x01} // field 1, length 255, no data
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		const prefix = "grpc: failed to unmarshal the received message"

		var out []byte
		err := conn.Invoke(ctx, "/cf.v1.Items/Get", &garbage, &out, grpc.ForceCodecV2(rawCodec{}))
		if st := wantCode(t, err, codes.Internal); !strings.HasPrefix(st.Message(), prefix) {
			t.Errorf("unary: %q", st.Message())
		}

		for _, m := range []struct {
			name string
			desc *grpc.StreamDesc
		}{
			{"Count", &grpc.StreamDesc{ServerStreams: true}},
			{"Sum", &grpc.StreamDesc{ClientStreams: true}},
			{"Echo", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}},
		} {
			cs, err := conn.NewStream(ctx, m.desc, "/cf.v1.Items/"+m.name, grpc.ForceCodecV2(rawCodec{}))
			if err != nil {
				t.Fatal(err)
			}
			_ = cs.SendMsg(&garbage)
			_ = cs.CloseSend()
			err = cs.RecvMsg(&out)
			if st := wantCode(t, err, codes.Internal); !strings.HasPrefix(st.Message(), prefix) {
				t.Errorf("%s: %q", m.name, st.Message())
			}
		}
	})
}

// Streams that the handler leaves early, in the middle of the request, do not hang the call.
func TestCodeFirstHandlerReturnsBeforeEndOfRequest(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cs := newStream(ctx, t, conn, "Sum", &grpc.StreamDesc{ClientStreams: true})
		_ = cs.SendMsg(wrapperspb.Int64(1))
		_ = cs.SendMsg(wrapperspb.Int64(-1))
		// the handler returned the validation error at the second message; the client has
		// not half-closed, and still gets the status
		wantCode(t, cs.RecvMsg(&wrapperspb.Int64Value{}), codes.InvalidArgument)
	})
}

func TestCodeFirstReflectionAndProtoFiles(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t, grpcx.Reflection(true))
		conn := tr.dial(t, w.app)

		resp := reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
			MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{ListServices: "*"},
		})
		var names []string
		for _, s := range resp.GetListServicesResponse().GetService() {
			names = append(names, s.GetName())
		}
		if !contains(names, "cf.v1.Items") {
			t.Errorf("ListServices = %v", names)
		}

		resp = reflect1(t, conn, &grpc_reflection_v1.ServerReflectionRequest{
			MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: "cf.v1.Items"},
		})
		fds := fileDescriptors(t, resp)
		if len(fds) == 0 || fds[0].GetPackage() != "cf.v1" {
			t.Fatalf("files = %v", fileNames(fds))
		}
		var seen = map[string]string{}
		for _, m := range fds[0].GetService()[0].GetMethod() {
			seen[m.GetName()] = fmt.Sprintf("%v/%v", m.GetClientStreaming(), m.GetServerStreaming())
		}
		for name, want := range map[string]string{"Get": "false/false", "Count": "false/true", "Sum": "true/false", "Echo": "true/true"} {
			if seen[name] != want {
				t.Errorf("method %s streaming = %q, want %q", name, seen[name], want)
			}
		}

		files, err := grpcx.Of(w.app).ProtoFiles()
		if err != nil {
			t.Fatal(err)
		}
		var src string
		for _, f := range files {
			if strings.HasSuffix(f.Path, ".proto") && strings.Contains(f.Source, "service Items") {
				src = f.Source
			}
		}
		for _, want := range []string{"package cf.v1;", "service Items {", "rpc Count(", "returns (stream ", "rpc Sum(stream ", "rpc Echo(stream "} {
			if !strings.Contains(src, want) {
				t.Errorf("the .proto lacks %q:\n%s", want, src)
			}
		}
	})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestCodeFirstGetServiceInfo(t *testing.T) {
	w := newCFWorld(t)
	info := w.srv.GetServiceInfo()["cf.v1.Items"]
	got := map[string][2]bool{}
	for _, m := range info.Methods {
		got[m.Name] = [2]bool{m.IsClientStream, m.IsServerStream}
	}
	want := map[string][2]bool{
		"Get": {false, false}, "Ping": {false, false}, "Star": {false, false}, "Bad": {false, false},
		"Count": {false, true}, "Sum": {true, false}, "SumSkipInvalid": {true, false},
		"Echo": {true, true}, "Recv": {true, true}, "BadSend": {true, true}, "Pump": {true, true},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("methods = %v, want %v", got, want)
	}
}

// The dependency engine of the REST routes runs for a code-first method: a provider reads the
// metadata of the call as a header, the function scoped cleanup runs before the response is
// sent, and the request scoped one after the status.
type cfUser struct{ Name string }

type cfWhoIn struct {
	ID   int64  `pb:"1"`
	User cfUser `depends:""`
}

func TestCodeFirstDependencies(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		var events cfEvents
		fastapi.ProvideWithCleanup(app, func(_ context.Context, in struct {
			Token string `header:"x-token"`
		}) (cfUser, fastapi.Cleanup, error) {
			events.add("provide")
			return cfUser{Name: "user:" + in.Token}, func(context.Context, error) error {
				events.add("cleanup")
				return nil
			}, nil
		}, fastapi.ProvideScope(fastapi.ScopeFunction))
		svc := grpcx.NewService("cf.v1.Who")
		grpcx.Unary(svc, "Who", func(_ context.Context, in cfWhoIn) (*cfItem, error) {
			events.add("handler")
			return &cfItem{Name: fmt.Sprintf("%s/%d", in.User.Name, in.ID)}, nil
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var item wrapperspb.StringValue
		err := conn.Invoke(metadata.AppendToOutgoingContext(ctx, "x-token", "abc"), "/cf.v1.Who/Who", wrapperspb.Int64(5), &item)
		if err != nil {
			t.Fatal(err)
		}
		if item.GetValue() != "user:abc/5" {
			t.Errorf("Who = %q", item.GetValue())
		}
		// the function scoped cleanup ran before the response was written
		if got := fmt.Sprint(events.all()); got != "[provide handler cleanup]" {
			t.Errorf("events = %s", got)
		}

		// the header is required: no metadata, a validation error, and no provider call
		before := len(events.all())
		err = conn.Invoke(ctx, "/cf.v1.Who/Who", wrapperspb.Int64(5), &item)
		st := wantCode(t, err, codes.InvalidArgument)
		if !strings.Contains(st.Message(), "x-token") && !strings.Contains(st.Message(), "Field required") {
			t.Errorf("message = %q", st.Message())
		}
		if n := len(events.all()); n != before {
			t.Errorf("the provider ran for an invalid call: %v", events.all())
		}
		if err := app.WaitBackground(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

// A request scoped cleanup runs after the status was sent, and the App waits for it.
func TestCodeFirstRequestScopeCleanup(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		var cleaned atomic.Int32
		fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (cfUser, fastapi.Cleanup, error) {
			return cfUser{Name: "u"}, func(context.Context, error) error { cleaned.Add(1); return nil }, nil
		})
		svc := grpcx.NewService("cf.v1.Who")
		grpcx.Unary(svc, "Who", func(_ context.Context, in cfWhoIn) (*cfItem, error) {
			return &cfItem{Name: in.User.Name}, nil
		})
		grpcx.ServerStream(svc, "Many", func(_ context.Context, in struct {
			User cfUser `depends:""`
		}) (iter.Seq2[*cfItem, error], error) {
			return func(yield func(*cfItem, error) bool) {
				for range 3 {
					if !yield(&cfItem{Name: in.User.Name}, nil) {
						return
					}
				}
			}, nil
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var item wrapperspb.StringValue
		if err := conn.Invoke(ctx, "/cf.v1.Who/Who", wrapperspb.Int64(1), &item); err != nil {
			t.Fatal(err)
		}
		cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/cf.v1.Who/Many")
		if err != nil {
			t.Fatal(err)
		}
		_ = cs.SendMsg(&emptypb.Empty{})
		_ = cs.CloseSend()
		for {
			if err := cs.RecvMsg(&item); err != nil {
				if !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				break
			}
		}
		if err := app.WaitBackground(ctx); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for cleaned.Load() < 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if n := cleaned.Load(); n != 2 {
			t.Errorf("cleanups = %d, want 2 (one per call)", n)
		}
	})
}

// Registration errors that are known where the call is written panic at once.
func TestCodeFirstRegistrationPanics(t *testing.T) {
	type badSyntaxIn struct {
		X int `pb:"abc"`
	}
	type badSyntaxOut struct {
		X int `pb:"0"`
	}
	type badUnionOut struct {
		X int `pb:"1,nosuchoption"`
	}
	ok := func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }
	for name, fn := range map[string]func(){
		"service name without a package": func() { grpcx.NewService("Items") },
		"empty service name":             func() { grpcx.NewService("") },
		"bad identifier in the package":  func() { grpcx.NewService("a-b.Items") },
		"method name":                    func() { grpcx.Unary(grpcx.NewService("a.B"), "get item", ok) },
		"empty method name":              func() { grpcx.Unary(grpcx.NewService("a.B"), "", ok) },
		"nil service":                    func() { grpcx.Unary(nil, "M", ok) },
		"nil handler": func() {
			grpcx.Unary[struct{}, struct{}](grpcx.NewService("a.B"), "M", nil)
		},
		"duplicate method": func() {
			s := grpcx.NewService("a.B")
			grpcx.Unary(s, "M", ok)
			grpcx.ServerStream(s, "M", func(context.Context, struct{}) (iter.Seq2[struct{}, error], error) { return nil, nil })
		},
		"pb tag not a number in In": func() {
			grpcx.Unary(grpcx.NewService("a.B"), "M", func(context.Context, badSyntaxIn) (struct{}, error) { return struct{}{}, nil })
		},
		"pb tag number 0 in Out": func() {
			grpcx.Unary(grpcx.NewService("a.B"), "M", func(context.Context, struct{}) (*badSyntaxOut, error) { return nil, nil })
		},
		"unknown pb option in a stream element": func() {
			grpcx.ServerStream(grpcx.NewService("a.B"), "M", func(context.Context, struct{}) (iter.Seq2[*badUnionOut, error], error) { return nil, nil })
		},
		"pb tag syntax in a client stream request": func() {
			grpcx.ClientStream(grpcx.NewService("a.B"), "M", func(context.Context, struct{}, iter.Seq2[*badSyntaxIn, error]) (struct{}, error) {
				return struct{}{}, nil
			})
		},
		"nil bidi handler": func() {
			grpcx.BidiStream[struct{}, struct{}, struct{}](grpcx.NewService("a.B"), "M", nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("no panic")
				}
			}()
			fn()
		})
	}

	// ... and what is right does not
	s := grpcx.NewService("a.v1.B")
	grpcx.Unary(s, "M", ok)
}

func TestCodeFirstMountPanics(t *testing.T) {
	t.Run("after Build", func(t *testing.T) {
		app := fastapi.New()
		srv := grpcx.Of(app)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		srv.Mount(grpcx.NewService("a.v1.B"))
	})
	t.Run("nil service", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		grpcx.Of(fastapi.New()).Mount(nil)
	})
	t.Run("method after Build", func(t *testing.T) {
		app := fastapi.New()
		svc := grpcx.NewService("a.v1.B")
		grpcx.Unary(svc, "M", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil })
		grpcx.Of(app).Mount(svc)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		grpcx.Unary(svc, "N", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil })
	})
}

type cfNoTag struct {
	Name string
}

type cfDupNumber struct {
	A string `pb:"1"`
	B string `pb:"1"`
}

type cfPathIn struct {
	ID int64 `path:"id"`
}

func TestCodeFirstBuildErrors(t *testing.T) {
	ok := func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }
	for name, tc := range map[string]struct {
		setup func(app *fastapi.App, srv *grpcx.Server)
		want  []string
	}{
		"a service name twice": {
			func(_ *fastapi.App, srv *grpcx.Server) {
				a, b := grpcx.NewService("dup.v1.S"), grpcx.NewService("dup.v1.S")
				grpcx.Unary(a, "M", ok)
				grpcx.Unary(b, "N", ok)
				srv.Mount(a, b)
			},
			[]string{"dup.v1.S"},
		},
		"a missing pb tag": {
			func(_ *fastapi.App, srv *grpcx.Server) {
				s := grpcx.NewService("tag.v1.S")
				grpcx.Unary(s, "M", func(context.Context, struct{}) (*cfNoTag, error) { return nil, nil })
				srv.Mount(s)
			},
			[]string{"cfNoTag", "Name", "pb"},
		},
		"a duplicate field number": {
			func(_ *fastapi.App, srv *grpcx.Server) {
				s := grpcx.NewService("num.v1.S")
				grpcx.Unary(s, "M", func(context.Context, struct{}) (*cfDupNumber, error) { return nil, nil })
				srv.Mount(s)
			},
			[]string{"cfDupNumber"},
		},
		"a path parameter without pb": {
			func(_ *fastapi.App, srv *grpcx.Server) {
				s := grpcx.NewService("path.v1.S")
				grpcx.Unary(s, "M", func(context.Context, cfPathIn) (struct{}, error) { return struct{}{}, nil })
				srv.Mount(s)
			},
			[]string{"ID", "pb"},
		},
		"errors of several services together": {
			func(_ *fastapi.App, srv *grpcx.Server) {
				s := grpcx.NewService("one.v1.S")
				grpcx.Unary(s, "M", func(context.Context, struct{}) (*cfNoTag, error) { return nil, nil })
				u := grpcx.NewService("two.v1.S")
				grpcx.Unary(u, "M", func(context.Context, struct{}) (*cfDupNumber, error) { return nil, nil })
				srv.Mount(s, u)
			},
			[]string{"cfNoTag", "cfDupNumber"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			app := fastapi.New()
			srv := grpcx.Of(app)
			tc.setup(app, srv)
			err := app.Build()
			if err == nil {
				t.Fatal("Build succeeded")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("the error lacks %q:\n%v", w, err)
				}
			}
		})
	}

	t.Run("a standard service with the same name", func(t *testing.T) {
		app := fastapi.New()
		srv := grpcx.Of(app)
		s := grpcx.NewService("grpc.health.v1.Health") // linked in by the health package of grpc-go
		grpcx.Unary(s, "Check", ok)
		srv.Mount(s)
		if err := app.Build(); err == nil {
			t.Fatal("Build succeeded")
		}
	})
}

// A service without a method is fine and answers Unimplemented.
func TestCodeFirstServiceWithoutMethods(t *testing.T) {
	app := fastapi.New()
	grpcx.Of(app).Mount(grpcx.NewService("empty.v1.S"))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
}

// The code-first and the standard mode share one server.
func TestCodeFirstWithStandardMode(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app, srv := newBuiltinApp(t)
		svc := grpcx.NewService("cf.v1.Items")
		grpcx.Unary(svc, "Get", func(_ context.Context, in cfGetIn) (*cfItem, error) {
			return &cfItem{Name: fmt.Sprint("item-", in.ID)}, nil
		})
		srv.Mount(svc)
		conn := tr.dial(t, app)
		var item wrapperspb.StringValue
		if err := rpc(t, conn, "Get", wrapperspb.Int64(3), &item); err != nil {
			t.Fatal(err)
		}
		if item.GetValue() != "item-3" {
			t.Errorf("Get = %q", item.GetValue())
		}
	})
}

// grpcurl finds the code-first service by reflection and calls its methods with JSON.
func TestCodeFirstGrpcurl(t *testing.T) {
	requireGrpcurl(t)
	for _, k := range builtinKinds {
		t.Run(k.name, func(t *testing.T) {
			w := newCFWorld(t, grpcx.Reflection(true))
			addr := strings.TrimPrefix(k.dial(t, w.app).Target(), "passthrough:///")

			if out := grpcurl(t, addr, "list"); !strings.Contains(out, "cf.v1.Items\n") {
				t.Errorf("list:\n%s", out)
			}
			out := grpcurl(t, addr, "describe", "cf.v1.Items")
			for _, want := range []string{"rpc Get (", "rpc Count ( .cf.v1.CountRequest ) returns ( stream", "rpc Sum ( stream ", "rpc Echo ( stream "} {
				if !strings.Contains(out, want) {
					t.Errorf("describe lacks %q:\n%s", want, out)
				}
			}
			if out := grpcurl(t, addr, "-d", `{"id": 3}`, "cf.v1.Items/Get"); !strings.Contains(out, `"name": "item-3"`) {
				t.Errorf("unary:\n%s", out)
			}
			if out := grpcurl(t, addr, "-d", `{"n": 3}`, "cf.v1.Items/Count"); strings.Count(out, `"n"`) != 2 { // 0 is omitted in proto3 JSON
				t.Errorf("server stream:\n%s", out)
			}
			if out := grpcurl(t, addr, "-d", `{"n": 2} {"n": 5}`, "cf.v1.Items/Sum"); !strings.Contains(out, `"n": "7"`) {
				t.Errorf("client stream:\n%s", out)
			}
			if out := grpcurl(t, addr, "-d", `{"name": "a"} {"name": "b"}`, "cf.v1.Items/Echo"); !strings.Contains(out, `"name": "echo:a"`) || !strings.Contains(out, `"name": "echo:b"`) {
				t.Errorf("bidi:\n%s", out)
			}
		})
	}
}

// The limits of the message size apply to the messages of code-first methods.
func TestCodeFirstMessageSizeLimits(t *testing.T) {
	for _, tr := range []struct {
		name string
		dial func(t testing.TB, app *fastapi.App) *grpc.ClientConn
	}{
		{"same-port", func(t testing.TB, app *fastapi.App) *grpc.ClientConn { return grpcxtest.NewClient(t, app) }},
		{"dedicated-port", func(t testing.TB, app *fastapi.App) *grpc.ClientConn { return grpcxtest.NewNativeClient(t, app, nil) }},
	} {
		t.Run(tr.name, func(t *testing.T) {
			leakCheck(t)
			conn := tr.dial(t, newCFWorld(t, grpcx.MaxRecvMsgSize(100), grpcx.MaxSendMsgSize(100)).app)
			var out wrapperspb.StringValue
			// fits
			if err := rpc(t, conn, "Star", wrapperspb.String("short"), &out); err != nil {
				t.Fatal(err)
			}
			// the request is too large
			wantCode(t, rpc(t, conn, "Star", wrapperspb.String(strings.Repeat("x", 200)), &out), codes.ResourceExhausted)
			// the response is too large (the request is 90 bytes, the response 5 more)
			wantCode(t, rpc(t, conn, "Star", wrapperspb.String(strings.Repeat("y", 96)), &out), codes.ResourceExhausted)
		})
	}
}

// Compressed messages are decompressed before decoding and the response is compressed.
func TestCodeFirstGzip(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		var out wrapperspb.StringValue
		name := strings.Repeat("compress me ", 50)
		if err := rpc(t, conn, "Star", wrapperspb.String(name), &out, grpc.UseCompressor(gzip.Name)); err != nil {
			t.Fatal(err)
		}
		if out.GetValue() != "star:"+name {
			t.Errorf("Star = %q", out.GetValue())
		}
	})
}

// The interceptors of grpc-go's server see the decoded In struct and the raw error.
func TestCodeFirstNativeInterceptor(t *testing.T) {
	leakCheck(t)
	var gotReq any
	var gotMethod string
	var gotErr error
	ic := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		gotReq, gotMethod = req, info.FullMethod
		resp, err := next(ctx, req)
		gotErr = err
		return resp, err
	}
	conn := grpcxtest.NewNativeClient(t, newCFWorld(t).app, []grpc.ServerOption{grpc.UnaryInterceptor(ic)})
	var out wrapperspb.StringValue
	if err := rpc(t, conn, "Get", wrapperspb.Int64(9), &out); err != nil {
		t.Fatal(err)
	}
	if in, ok := gotReq.(*cfGetIn); !ok || in.ID != 9 {
		t.Errorf("the interceptor saw %#v, want a *cfGetIn with ID 9", gotReq)
	}
	if gotMethod != "/cf.v1.Items/Get" {
		t.Errorf("FullMethod = %q", gotMethod)
	}
	// the error the handler returned reaches the interceptor as it is; the status is made after
	wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(500), &out), codes.Unknown)
	if gotErr == nil || gotErr.Error() != "boom" {
		t.Errorf("the interceptor saw the error %v, want the handler's own", gotErr)
	}
	var ve fastapi.ValidationException
	wantCode(t, rpc(t, conn, "Get", wrapperspb.Int64(0), &out), codes.InvalidArgument)
	if !errors.As(gotErr, &ve) {
		t.Errorf("the interceptor saw %T for a validation failure", gotErr)
	}
}

// Dependencies(...) of a service run before each of its methods.
type cfGate struct{}

func TestCodeFirstDependenciesOption(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		var ran atomic.Int32
		fastapi.Provide(app, func(_ context.Context, in struct {
			Key string `header:"x-key"`
		}) (cfGate, error) {
			ran.Add(1)
			if in.Key != "open" {
				return cfGate{}, status.Error(codes.PermissionDenied, "closed")
			}
			return cfGate{}, nil
		})
		svc := grpcx.NewService("cf.v1.Gated", grpcx.Dependencies(fastapi.Dep[cfGate]()))
		grpcx.Unary(svc, "Do", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil })
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		err := conn.Invoke(metadata.AppendToOutgoingContext(ctx, "x-key", "open"), "/cf.v1.Gated/Do", &emptypb.Empty{}, &emptypb.Empty{})
		if err != nil {
			t.Fatal(err)
		}
		// the dependency fails: its error is the status of the call, and the method is not called
		err = conn.Invoke(metadata.AppendToOutgoingContext(ctx, "x-key", "shut"), "/cf.v1.Gated/Do", &emptypb.Empty{}, &emptypb.Empty{})
		wantCode(t, err, codes.PermissionDenied)
		if ran.Load() != 2 {
			t.Errorf("the dependency ran %d times, want 2", ran.Load())
		}
	})
}

func TestCodeFirstWireErrorStatus(t *testing.T) {
	st := wantCode(t, grpcx.DecodeStatusForTest(&wire.DecodeError{Detail: "unexpected EOF"}), codes.Internal)
	if !strings.HasPrefix(st.Message(), "grpc: failed to unmarshal the received message: ") {
		t.Errorf("message = %q", st.Message())
	}
	wantCode(t, grpcx.DecodeStatusForTest(fmt.Errorf("decode: %w", wire.ErrExpansion)), codes.ResourceExhausted)
	wantCode(t, grpcx.StatusErrorForTest(context.DeadlineExceeded), codes.DeadlineExceeded)
	wantCode(t, grpcx.StatusErrorForTest(context.Canceled), codes.Canceled)
	wantCode(t, grpcx.StatusErrorForTest(fmt.Errorf("wrapped: %w", status.Error(codes.NotFound, "x"))), codes.NotFound)
	if grpcx.StatusErrorForTest(nil) != nil {
		t.Error("nil error is not nil")
	}
}

// Every call that opened a dependency session ends it, whatever the handler does: a panic, an
// error of a later dependency, a sequence that the client abandons (decision D-098).
type cfFirst struct{}
type cfSecond struct{}

func TestCodeFirstSessionEndsWhateverHappens(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		var opened, closed atomic.Int32
		fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (cfFirst, fastapi.Cleanup, error) {
			opened.Add(1)
			return cfFirst{}, func(context.Context, error) error { closed.Add(1); return nil }, nil
		})
		fastapi.Provide(app, func(_ context.Context, in struct {
			First cfFirst `depends:""`
			Fail  *string `header:"x-fail"`
		}) (cfSecond, error) {
			if in.Fail != nil {
				return cfSecond{}, errors.New("second failed")
			}
			return cfSecond{}, nil
		})
		type depsIn struct {
			Second cfSecond `depends:""`
		}
		svc := grpcx.NewService("cf.v1.Ends")
		grpcx.Unary(svc, "Panic", func(context.Context, depsIn) (struct{}, error) { panic("boom") })
		grpcx.Unary(svc, "Fine", func(context.Context, depsIn) (struct{}, error) { return struct{}{}, nil })
		grpcx.ServerStream(svc, "Forever", func(ctx context.Context, _ depsIn) (iter.Seq2[*cfCount, error], error) {
			return func(yield func(*cfCount, error) bool) {
				for i := int64(0); ctx.Err() == nil; i++ {
					if !yield(&cfCount{N: i}, nil) {
						return
					}
				}
			}, nil
		})
		grpcx.BidiStream(svc, "Quit", func(_ context.Context, _ depsIn, st *grpcx.Stream[*cfItem, *cfItem]) error {
			_, err := st.Recv() // returns after the first message, in the middle of the request
			return err
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		call := func(ctx context.Context, m string) error {
			return conn.Invoke(ctx, "/cf.v1.Ends/"+m, &emptypb.Empty{}, &emptypb.Empty{})
		}

		wantCode(t, call(ctx, "Panic"), codes.Internal)
		if err := call(ctx, "Fine"); err != nil {
			t.Fatal(err)
		}
		// the second dependency fails after the first has been opened
		wantCode(t, call(metadata.AppendToOutgoingContext(ctx, "x-fail", "yes"), "Fine"), codes.Unknown)

		sctx, scancel := context.WithCancel(ctx)
		cs, err := conn.NewStream(sctx, &grpc.StreamDesc{ServerStreams: true}, "/cf.v1.Ends/Forever")
		if err != nil {
			t.Fatal(err)
		}
		_ = cs.SendMsg(&emptypb.Empty{})
		_ = cs.CloseSend()
		if err := cs.RecvMsg(&wrapperspb.Int64Value{}); err != nil {
			t.Fatal(err)
		}
		scancel()

		cs, err = conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/cf.v1.Ends/Quit")
		if err != nil {
			t.Fatal(err)
		}
		_ = cs.SendMsg(wrapperspb.String("a"))
		if err := cs.RecvMsg(&wrapperspb.StringValue{}); !errors.Is(err, io.EOF) {
			t.Fatalf("Quit: %v", err)
		}

		deadline := time.Now().Add(5 * time.Second)
		for closed.Load() < opened.Load() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if err := app.WaitBackground(ctx); err != nil {
			t.Fatal(err)
		}
		if opened.Load() != 5 || closed.Load() != 5 {
			t.Errorf("opened %d, closed %d; want 5 and 5", opened.Load(), closed.Load())
		}
	})
}
