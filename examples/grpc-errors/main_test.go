package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

// The request messages are Int64Values (OrderIn has one int64, field 1) or empty, and the
// responses are StringValues (Reply has one string, field 1): wire-compatible stand-ins for
// generated client messages.

type result struct {
	reply   string
	err     error
	st      *status.Status
	trailer metadata.MD
}

func call(t *testing.T, conn *grpc.ClientConn, method string, in *wrapperspb.Int64Value, md ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, md...)
	var out wrapperspb.StringValue
	var r result
	r.err = conn.Invoke(ctx, "/shop.v1.Shop/"+method, in, &out, grpc.Trailer(&r.trailer))
	r.reply = out.GetValue()
	r.st, _ = status.FromError(r.err)
	return r
}

func both(t *testing.T, f func(t *testing.T, conn *grpc.ClientConn)) {
	t.Run("same-port", func(t *testing.T) { f(t, grpcxtest.NewClient(t, newApp())) })
	t.Run("dedicated-port", func(t *testing.T) { f(t, grpcxtest.NewNativeClient(t, newApp(), nil)) })
}

func TestOK(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		if r := call(t, conn, "GetOrder", wrapperspb.Int64(7)); r.err != nil || r.reply != "order 7" {
			t.Errorf("%+v", r)
		}
	})
}

// An HTTPException becomes the code of its HTTP status, with its detail as the message.
func TestHTTPException(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		r := call(t, conn, "GetOrder", wrapperspb.Int64(404))
		if r.st.Code() != codes.NotFound || r.st.Message() != "Order not found" {
			t.Errorf("%v", r.err)
		}
		// the headers are trailers
		r = call(t, conn, "Limited", wrapperspb.Int64(1))
		if r.st.Code() != codes.ResourceExhausted || r.st.Message() != "Slow down" {
			t.Errorf("%v", r.err)
		}
		if got := r.trailer.Get("retry-after"); len(got) != 1 || got[0] != "30" {
			t.Errorf("retry-after = %v (%v)", got, r.trailer)
		}
	})
}

// A validation error is InvalidArgument with a BadRequest that names the field, and the
// description is the message that the REST API gives in its 422.
func TestValidation(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		r := call(t, conn, "GetOrder", wrapperspb.Int64(0))
		if r.st.Code() != codes.InvalidArgument {
			t.Fatalf("%v", r.err)
		}
		var br *errdetails.BadRequest
		for _, d := range r.st.Details() {
			if b, ok := d.(*errdetails.BadRequest); ok {
				br = b
			}
		}
		if br == nil || len(br.GetFieldViolations()) != 1 {
			t.Fatalf("details = %v", r.st.Details())
		}
		v := br.GetFieldViolations()[0]
		if v.GetField() != "id" || v.GetDescription() != "Input should be greater than or equal to 1" || v.GetReason() != "GREATER_THAN_EQUAL" {
			t.Errorf("violation = %v", v)
		}
		if !strings.HasPrefix(r.st.Message(), "validation error: id: ") {
			t.Errorf("message = %q", r.st.Message())
		}
	})
}

func TestErrorHandlers(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		r := call(t, conn, "Pay", wrapperspb.Int64(1))
		if r.st.Code() != codes.FailedPrecondition || r.st.Message() != "payment declined: insufficient funds" {
			t.Errorf("Pay: %v", r.err)
		}
		// the error that nothing matched: its text is hidden
		r = call(t, conn, "Explode", wrapperspb.Int64(1))
		if r.st.Code() != codes.Internal || r.st.Message() != "internal error" {
			t.Errorf("Explode: %v", r.err)
		}
		// a panic is Internal too, and the client learns nothing of it
		r = call(t, conn, "Crash", wrapperspb.Int64(1))
		if r.st.Code() != codes.Internal || strings.Contains(r.st.Message(), "secret detail") {
			t.Errorf("Crash: %v", r.err)
		}
	})
}

// A metadata parameter is validated like a header: missing, then too short.
func TestMetadataParameter(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var out wrapperspb.StringValue
		err := conn.Invoke(ctx, "/shop.v1.Shop/Whoami", &wrapperspb.Int64Value{}, &out)
		st, _ := status.FromError(err)
		if st.Code() != codes.InvalidArgument || !strings.Contains(st.Message(), "metadata.x-tenant") {
			t.Errorf("without: %v", err)
		}
		if r := call(t, conn, "Whoami", &wrapperspb.Int64Value{}, "x-tenant", "ab"); r.st.Code() != codes.InvalidArgument {
			t.Errorf("short: %v", r.err)
		}
		if r := call(t, conn, "Whoami", &wrapperspb.Int64Value{}, "x-tenant", "acme"); r.err != nil || r.reply != "tenant acme" {
			t.Errorf("ok: %+v", r)
		}
	})
}

// The security scheme: no token is Unauthenticated with www-authenticate, the wrong token
// is the 403 of the method (PermissionDenied).
func TestSecurity(t *testing.T) {
	both(t, func(t *testing.T, conn *grpc.ClientConn) {
		r := call(t, conn, "Secret", &wrapperspb.Int64Value{})
		if r.st.Code() != codes.Unauthenticated || r.st.Message() != "Not authenticated" {
			t.Errorf("without: %v", r.err)
		}
		if got := r.trailer.Get("www-authenticate"); len(got) != 1 || got[0] != "Bearer" {
			t.Errorf("www-authenticate = %v", got)
		}
		r = call(t, conn, "Secret", &wrapperspb.Int64Value{}, "authorization", "Bearer nope")
		if r.st.Code() != codes.PermissionDenied {
			t.Errorf("wrong: %v", r.err)
		}
		r = call(t, conn, "Secret", &wrapperspb.Int64Value{}, "authorization", "Bearer s3cret")
		if r.err != nil || r.reply != "the secret" {
			t.Errorf("right: %+v", r)
		}
	})
}
