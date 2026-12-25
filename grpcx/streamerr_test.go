package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// A validation error of a streamed message says which message it is (the second of the call).
func TestStreamValidationErrorNamesTheMessage(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cs := newStream(ctx, t, conn, "Sum", &grpc.StreamDesc{ClientStreams: true})
		sendInts(t, cs, 1, -5, 3)
		st := wantCode(t, cs.RecvMsg(&wrapperspb.Int64Value{}), codes.InvalidArgument)
		if want := "validation error in message 2: n: Input should be greater than or equal to 0"; st.Message() != want {
			t.Errorf("message = %q, want %q", st.Message(), want)
		}
		got := badRequest(t, st)
		if len(got) != 1 || got[0].field != "n" || got[0].reason != "GREATER_THAN_EQUAL" {
			t.Errorf("violations = %v", got)
		}

		// the same for the bidi stream (Recv)
		w := newEMStreamWorld(t)
		conn2 := tr.dial(t, w)
		cs = newEMStream(ctx, t, conn2, "Pass")
		_ = cs.SendMsg(wrapperspb.Int64(4))
		_ = cs.SendMsg(wrapperspb.Int64(-1))
		_ = cs.CloseSend()
		st = wantCode(t, cs.RecvMsg(&wrapperspb.Int64Value{}), codes.InvalidArgument)
		if !strings.HasPrefix(st.Message(), "validation error in message 2: ") {
			t.Errorf("message = %q", st.Message())
		}
	})
}

func newEMStreamWorld(t testing.TB) *fastapi.App {
	t.Helper()
	app := fastapi.New()
	svc := grpcx.NewService("em.v1.Streams")
	grpcx.BidiStream(svc, "Pass", func(_ context.Context, _ struct{}, st *grpcx.Stream[*cfNum, *cfNum]) error {
		for _, err := range st.All() {
			if err != nil {
				return err
			}
		}
		return nil
	})
	grpcx.Of(app).Mount(svc)
	return app
}

func newEMStream(ctx context.Context, t testing.TB, conn *grpc.ClientConn, method string) grpc.ClientStream {
	t.Helper()
	cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/em.v1.Streams/"+method)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// After a failure of the wire (a message that is not protobuf) the stream is over: the next
// Recv returns the same error and does not read on, and All ends after the error. A validation
// error does not end it.
func TestStreamWireFailureEndsTheStream(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		svc := grpcx.NewService("em.v1.Streams")
		results := make(chan string, 4)
		grpcx.BidiStream(svc, "Probe", func(_ context.Context, _ struct{}, st *grpcx.Stream[*cfItem, *cfItem]) error {
			var got []string
			for range 3 {
				m, err := st.Recv()
				if err != nil {
					got = append(got, fmt.Sprint("err:", status.Code(err)))
					continue
				}
				got = append(got, "msg:"+m.Name)
			}
			results <- strings.Join(got, ",")
			return nil
		})
		grpcx.ClientStream(svc, "Seq", func(_ context.Context, _ struct{}, reqs iter.Seq2[*cfItem, error]) (*cfCount, error) {
			var n, bad int64
			for m, err := range reqs {
				if err != nil {
					bad++
					continue
				}
				_ = m
				n++
			}
			return &cfCount{N: n*100 + bad}, nil
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		garbage := []byte{0x0a, 0xff, 0x01}
		item := func(s string) []byte { return append([]byte{0x0a, byte(len(s))}, s...) }

		cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/em.v1.Streams/Probe", grpc.ForceCodecV2(rawCodec{}))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range [][]byte{item("a"), garbage, item("b")} {
			m := m
			if err := cs.SendMsg(&m); err != nil {
				t.Fatal(err)
			}
		}
		_ = cs.CloseSend()
		select {
		case got := <-results:
			if want := "msg:a,err:Internal,err:Internal"; got != want {
				t.Errorf("Recv results = %s, want %s", got, want)
			}
		case <-ctx.Done():
			t.Fatal("the handler did not finish")
		}

		// the sequence of a client stream ends after the failure: the message after it is not read
		cs, err = conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/em.v1.Streams/Seq", grpc.ForceCodecV2(rawCodec{}))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range [][]byte{item("a"), item("b"), garbage, item("c")} {
			m := m
			_ = cs.SendMsg(&m)
		}
		_ = cs.CloseSend()
		var out []byte
		if err := cs.RecvMsg(&out); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		// two messages and one failure; the later message is not delivered
		if want := []byte{0x08, 0xc9, 0x01}; string(out) != string(want) {
			t.Errorf("Seq = %x, want N=201 (%x)", out, want)
		}
	})
}

// A client that keeps sending after the server ended the call (on the first invalid message)
// gets io.EOF from SendMsg and the status from RecvMsg, on every transport.
func TestStreamSendAfterValidationErrorReportsTheStatusOnRecv(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newCFWorld(t).app)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cs := newStream(ctx, t, conn, "Sum", &grpc.StreamDesc{ClientStreams: true})
		ns := make([]int64, 2000)
		ns[0] = -1
		sendInts(t, cs, ns...)
		st := wantCode(t, cs.RecvMsg(&wrapperspb.Int64Value{}), codes.InvalidArgument)
		if want := "validation error in message 1: "; !strings.HasPrefix(st.Message(), want) {
			t.Errorf("message = %q, want prefix %q", st.Message(), want)
		}
	})
}
