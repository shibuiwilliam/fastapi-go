package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

var update = flag.Bool("update", false, "rewrite testdata/calc.proto")

// The messages have one field with the number 1, so they are what protobuf has for a
// single value on the wire: the well-known wrappers stand in for the generated client
// messages (an Int64Value is field 1 as an int64).

func ctx10(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func wantCode(t *testing.T, err error, code codes.Code) *status.Status {
	t.Helper()
	st, ok := status.FromError(err)
	if !ok || st.Code() != code {
		t.Fatalf("error = %v, want %v", err, code)
	}
	return st
}

// both runs a test on the same port and on a port of its own.
func both(t *testing.T, f func(t *testing.T, conn *grpc.ClientConn)) {
	t.Run("same-port", func(t *testing.T) { f(t, grpcxtest.NewClient(t, newApp())) })
	t.Run("dedicated-port", func(t *testing.T) { f(t, grpcxtest.NewNativeClient(t, newApp(), nil)) })
}

func TestUnary(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		var out wrapperspb.Int64Value
		if err := conn.Invoke(ctx10(t), "/calc.v1.Calculator/Square", wrapperspb.Int64(7), &out); err != nil {
			t.Fatal(err)
		}
		if out.GetValue() != 49 {
			t.Errorf("Square(7) = %d", out.GetValue())
		}
	})
}

func TestServerStream(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		cs, err := conn.NewStream(ctx10(t), &grpc.StreamDesc{ServerStreams: true}, "/calc.v1.Calculator/Count")
		if err != nil {
			t.Fatal(err)
		}
		if err := cs.SendMsg(wrapperspb.Int64(4)); err != nil {
			t.Fatal(err)
		}
		_ = cs.CloseSend()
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
		if len(got) != 4 || got[0] != 1 || got[3] != 4 {
			t.Errorf("Count(4) = %v", got)
		}
	})
}

func TestClientStream(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		cs, err := conn.NewStream(ctx10(t), &grpc.StreamDesc{ClientStreams: true}, "/calc.v1.Calculator/Sum")
		if err != nil {
			t.Fatal(err)
		}
		// -5 breaks ge:"0": the handler skips it
		for _, n := range []int64{1, 2, -5, 3} {
			if err := cs.SendMsg(wrapperspb.Int64(n)); err != nil {
				t.Fatal(err)
			}
		}
		_ = cs.CloseSend()
		var out wrapperspb.Int64Value
		if err := cs.RecvMsg(&out); err != nil {
			t.Fatal(err)
		}
		if out.GetValue() != 6 {
			t.Errorf("Sum = %d, want 6", out.GetValue())
		}
	})
}

func TestBidiStream(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		cs, err := conn.NewStream(ctx10(t), &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/calc.v1.Calculator/Running")
		if err != nil {
			t.Fatal(err)
		}
		var total int64
		for _, n := range []int64{3, 4, 5} {
			total += n
			if err := cs.SendMsg(wrapperspb.Int64(n)); err != nil {
				t.Fatal(err)
			}
			var out wrapperspb.Int64Value
			if err := cs.RecvMsg(&out); err != nil {
				t.Fatal(err)
			}
			if out.GetValue() != total {
				t.Errorf("after %d: %d, want %d", n, out.GetValue(), total)
			}
		}
		_ = cs.CloseSend()
		var out wrapperspb.Int64Value
		if err := cs.RecvMsg(&out); !errors.Is(err, io.EOF) {
			t.Errorf("after CloseSend: %v", err)
		}
	})
}

// The constraint tags are checked before the handler runs.
func TestValidation(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		cs, err := conn.NewStream(ctx10(t), &grpc.StreamDesc{ServerStreams: true}, "/calc.v1.Calculator/Count")
		if err != nil {
			t.Fatal(err)
		}
		_ = cs.SendMsg(wrapperspb.Int64(5000))
		_ = cs.CloseSend()
		var m wrapperspb.Int64Value
		st := wantCode(t, cs.RecvMsg(&m), codes.InvalidArgument)
		if st.Message() == "" {
			t.Error("no message")
		}
	})
}

// The .proto that the Go types describe is the golden file testdata/calc.proto (go test
// -update rewrites it). A change of a type that changes the wire format shows up here.
func TestProtoFile(t *testing.T) {
	files, err := grpcx.Of(newApp()).ProtoFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("%d files", len(files))
	}
	path := filepath.Join("testdata", "calc.proto")
	if *update {
		if err := os.WriteFile(path, []byte(files[0].Source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if files[0].Source != string(want) {
		t.Errorf("the .proto differs from testdata/calc.proto (run with -update):\n%s", files[0].Source)
	}
}
