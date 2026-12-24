package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The mapping of errors to statuses (docs/design/grpc.md §9.8). The service em.v1.Errs has a
// method for each kind of error; requests that carry an int64 are Int64Value messages.

type emItem struct {
	Price float64 `json:"price" pb:"1" gt:"0"`
	Name  string  `json:"name" pb:"2" min_length:"2"`
}

type emValidIn struct {
	Items  []emItem          `pb:"1"`
	Single *emItem           `pb:"2"`
	Attrs  map[string]emItem `pb:"3"`
}

type emHdrIn struct {
	Token string `header:"x-token"`
}

// emSecretIn has fields that a client may fill with what must not come back in an error.
type emSecretIn struct {
	Name  string   `pb:"1" max_length:"3"`
	Code  string   `pb:"2" pattern:"^[0-9]+$"`
	Score float64  `pb:"3" lt:"1"`
	Count int64    `pb:"4" le:"5"`
	Tags  []string `pb:"5" max_length:"1"`
}

type emToken string

type quotaErr struct{ Limit int }

func (e *quotaErr) Error() string { return fmt.Sprint("quota of ", e.Limit) }

type emWorld struct {
	app *fastapi.App
	srv *grpcx.Server
}

// newEMWorld makes an App with the service em.v1.Errs. configure runs before the service is
// mounted (the place for ErrorHandler and providers).
func newEMWorld(t testing.TB, sopts []grpcx.ServerOption, configure func(w *emWorld)) *emWorld {
	t.Helper()
	w := &emWorld{app: fastapi.New()}
	w.srv = grpcx.Of(w.app, sopts...)
	fastapi.ProvideSecurity[emToken](w.app, security.OAuth2PasswordBearer[emToken]{TokenURL: "token"})
	if configure != nil {
		configure(w)
	}
	svc := grpcx.NewService("em.v1.Errs")
	type nIn struct {
		N int64 `pb:"1"`
	}
	unary := func(name string, h func(ctx context.Context, n int64) (*cfItem, error)) {
		grpcx.Unary(svc, name, func(ctx context.Context, in nIn) (*cfItem, error) { return h(ctx, in.N) })
	}
	unary("HTTP", func(_ context.Context, n int64) (*cfItem, error) {
		return nil, &fastapi.HTTPException{StatusCode: int(n)}
	})
	unary("HTTPDetail", func(context.Context, int64) (*cfItem, error) {
		return nil, fastapi.NewHTTPException(404, "no such thing")
	})
	unary("HTTPMap", func(context.Context, int64) (*cfItem, error) {
		return nil, &fastapi.HTTPException{StatusCode: 400, Detail: map[string]any{"field": "x", "n": 1}}
	})
	unary("HTTPHeaders", func(context.Context, int64) (*cfItem, error) {
		return nil, &fastapi.HTTPException{StatusCode: 401, Detail: "who are you", Headers: map[string]string{
			"WWW-Authenticate": "Bearer", "X-Custom": "v", "Grpc-Status": "5", "Content-Type": "text/plain",
		}}
	})
	unary("Wrapped", func(context.Context, int64) (*cfItem, error) {
		return nil, fmt.Errorf("while loading: %w", fastapi.NewHTTPException(404, "gone"))
	})
	unary("WrappedStatus", func(context.Context, int64) (*cfItem, error) {
		return nil, fmt.Errorf("get item %d from db-1: %w", 7, status.Error(codes.NotFound, "no item"))
	})
	unary("WrappedDisconnect", func(context.Context, int64) (*cfItem, error) {
		return nil, fmt.Errorf("sending chunk 3 to 10.0.0.5: %w", fastapi.ErrClientDisconnect)
	})
	unary("HTTPBadHeaders", func(context.Context, int64) (*cfItem, error) {
		return nil, &fastapi.HTTPException{StatusCode: 401, Detail: "who are you", Headers: map[string]string{
			// sent
			"WWW-Authenticate": "Bearer", "X-Custom": "v", "X-Data-Bin": "\x00\x01\xff",
			// not valid as metadata: the key, a CR LF in the value, a byte that is not ASCII
			"Bad Key": "v", "X-Crlf": "a\r\nSet-Cookie: s=1", "X-Accent": "caf\u00e9", "": "empty",
			// what an HTTP/2 response does not carry as a header (Trailers-Only is one)
			"Content-Length": "99", "Date": "Mon, 01 Jan 2001 00:00:00 GMT", "Transfer-Encoding": "chunked", "Connection": "close", "Trailer": "x",
			"Set-Cookie": "sid=secret-cookie-value", "TE": "trailers", "Upgrade": "h2c", "Keep-Alive": "1",
			"Proxy-Authenticate": "Basic", "Proxy-Authorization": "x", "Proxy-Connection": "x",
		}}
	})
	unary("Plain", func(context.Context, int64) (*cfItem, error) { return nil, errors.New("boom") })
	unary("Custom", func(context.Context, int64) (*cfItem, error) { return nil, &quotaErr{Limit: 5} })
	unary("CustomWrapped", func(context.Context, int64) (*cfItem, error) {
		return nil, fmt.Errorf("outer: %w", &quotaErr{Limit: 6})
	})
	unary("Status", func(context.Context, int64) (*cfItem, error) {
		return nil, status.Error(codes.AlreadyExists, "already there")
	})
	unary("Canceled", func(context.Context, int64) (*cfItem, error) { return nil, context.Canceled })
	unary("Deadline", func(context.Context, int64) (*cfItem, error) { return nil, context.DeadlineExceeded })
	unary("Disconnect", func(context.Context, int64) (*cfItem, error) { return nil, fastapi.ErrClientDisconnect })
	unary("Panic", func(context.Context, int64) (*cfItem, error) { panic("kaboom: secret detail") })
	unary("PanicErr", func(context.Context, int64) (*cfItem, error) { panic(&quotaErr{Limit: 9}) })
	unary("Abort", func(context.Context, int64) (*cfItem, error) { panic(http.ErrAbortHandler) })
	unary("BadResponse", func(context.Context, int64) (*cfItem, error) {
		return nil, fastapi.NewResponseValidationError(nil, nil)
	})
	unary("Remaining", func(ctx context.Context, _ int64) (*cfItem, error) {
		dl, ok := ctx.Deadline()
		if !ok {
			return &cfItem{Name: "none"}, nil
		}
		return &cfItem{Name: fmt.Sprint(time.Until(dl).Milliseconds())}, nil
	})
	grpcx.Unary(svc, "Valid", func(context.Context, emValidIn) (*cfItem, error) { return &cfItem{Name: "ok"}, nil })
	grpcx.Unary(svc, "Secrets", func(context.Context, emSecretIn) (*cfItem, error) { return &cfItem{Name: "ok"}, nil })
	grpcx.Unary(svc, "Header", func(_ context.Context, in emHdrIn) (*cfItem, error) { return &cfItem{Name: in.Token}, nil })
	grpcx.Unary(svc, "Secret", func(_ context.Context, in struct {
		T emToken `security:""`
	}) (*cfItem, error) {
		return &cfItem{Name: string(in.T)}, nil
	})
	w.srv.Mount(svc)
	return w
}

func emRPC(conn *grpc.ClientConn, method string, in any, opts ...grpc.CallOption) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return conn.Invoke(ctx, "/em.v1.Errs/"+method, in, new(wrapperspb.StringValue), opts...)
}

func TestCodeFromHTTPStatus(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]codes.Code{
		400: codes.InvalidArgument, 401: codes.Unauthenticated, 403: codes.PermissionDenied,
		404: codes.NotFound, 405: codes.Unimplemented, 408: codes.DeadlineExceeded,
		409: codes.AlreadyExists, 410: codes.NotFound, 412: codes.FailedPrecondition,
		413: codes.ResourceExhausted, 415: codes.InvalidArgument, 416: codes.OutOfRange,
		422: codes.InvalidArgument, 429: codes.ResourceExhausted, 499: codes.Canceled,
		500: codes.Internal, 501: codes.Unimplemented, 502: codes.Unavailable,
		503: codes.Unavailable, 504: codes.DeadlineExceeded,
		// the other 4xx and 5xx
		402: codes.FailedPrecondition, 418: codes.FailedPrecondition, 451: codes.FailedPrecondition,
		507: codes.Internal, 599: codes.Internal,
		// not errors
		100: codes.Unknown, 200: codes.Unknown, 204: codes.Unknown, 301: codes.Unknown, 307: codes.Unknown,
		0: codes.Unknown, 600: codes.Unknown,
	} {
		if got := grpcx.CodeFromHTTPStatus(status); got != want {
			t.Errorf("CodeFromHTTPStatus(%d) = %v, want %v", status, got, want)
		}
	}
}

func TestHTTPExceptionMapping(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		for _, n := range []int{400, 401, 403, 404, 405, 409, 413, 422, 429, 500, 503, 504, 418} {
			err := emRPC(conn, "HTTP", wrapperspb.Int64(int64(n)))
			st := wantCode(t, err, grpcx.CodeFromHTTPStatus(n))
			// the detail is nil: the message is the phrase of the status
			if st.Message() != fastapi.StatusPhrase(n) {
				t.Errorf("%d: message = %q, want %q", n, st.Message(), fastapi.StatusPhrase(n))
			}
		}
		// a status that is not an error still ends the call with an error status
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(302)), codes.Unknown)
	})
}

func TestHTTPExceptionDetailAndHeaders(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)

		st := wantCode(t, emRPC(conn, "HTTPDetail", wrapperspb.Int64(0)), codes.NotFound)
		if st.Message() != "no such thing" {
			t.Errorf("message = %q", st.Message())
		}
		// a detail that is not a string is its JSON
		st = wantCode(t, emRPC(conn, "HTTPMap", wrapperspb.Int64(0)), codes.InvalidArgument)
		if st.Message() != `{"field":"x","n":1}` {
			t.Errorf("message = %q", st.Message())
		}
		// the exception is found through the chain of the error
		st = wantCode(t, emRPC(conn, "Wrapped", wrapperspb.Int64(0)), codes.NotFound)
		if st.Message() != "gone" {
			t.Errorf("message = %q", st.Message())
		}
		// the headers are trailers, in lower case; the reserved ones are dropped
		var trailer metadata.MD
		st = wantCode(t, emRPC(conn, "HTTPHeaders", wrapperspb.Int64(0), grpc.Trailer(&trailer)), codes.Unauthenticated)
		if st.Message() != "who are you" {
			t.Errorf("message = %q", st.Message())
		}
		if got := trailer.Get("www-authenticate"); len(got) != 1 || got[0] != "Bearer" {
			t.Errorf("www-authenticate = %v (trailers %v)", got, trailer)
		}
		if got := trailer.Get("x-custom"); len(got) != 1 || got[0] != "v" {
			t.Errorf("x-custom = %v", got)
		}
		if got := trailer.Get("content-type"); len(got) != 1 || got[0] != "application/grpc" {
			t.Errorf("the reserved content-type came through: %v", got)
		}
	})
}

func TestOtherErrorsMapping(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		zero := wrapperspb.Int64(0)

		st := wantCode(t, emRPC(conn, "Status", zero), codes.AlreadyExists)
		if st.Message() != "already there" {
			t.Errorf("message = %q", st.Message())
		}
		// the error that nothing handles is Unknown with its text
		st = wantCode(t, emRPC(conn, "Plain", zero), codes.Unknown)
		if st.Message() != "boom" {
			t.Errorf("message = %q", st.Message())
		}
		wantCode(t, emRPC(conn, "Canceled", zero), codes.Canceled)
		wantCode(t, emRPC(conn, "Disconnect", zero), codes.Canceled)
		wantCode(t, emRPC(conn, "Deadline", zero), codes.DeadlineExceeded)
		// a panic says nothing of what happened
		st = wantCode(t, emRPC(conn, "Panic", zero), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		st = wantCode(t, emRPC(conn, "PanicErr", zero), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		st = wantCode(t, emRPC(conn, "BadResponse", zero), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		// the server goes on
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(404)), codes.NotFound)
	})
}

// http.ErrAbortHandler is net/http's way to abort a response: on the same port it stays that
// (the stream is reset). On the dedicated port nothing recovers the panic, so it would kill the
// process: grpcx answers Internal like for any other panic.
func TestAbortHandlerPanic(t *testing.T) {
	leakCheck(t)
	t.Run("dedicated-port", func(t *testing.T) {
		conn := grpcxtest.NewNativeClient(t, newEMWorld(t, nil, nil).app, nil)
		st := wantCode(t, emRPC(conn, "Abort", wrapperspb.Int64(0)), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(404)), codes.NotFound)
	})
	t.Run("same-port", func(t *testing.T) {
		conn := grpcxtest.NewClient(t, newEMWorld(t, nil, nil).app)
		if err := emRPC(conn, "Abort", wrapperspb.Int64(0)); err == nil {
			t.Error("the aborted call succeeded")
		}
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(404)), codes.NotFound)
	})
}

// --- ErrorHandler --------------------------------------------------------------------------

func TestErrorHandlerByType(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var seen *quotaErr
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(_ context.Context, err *quotaErr) error {
				seen = err
				return status.Errorf(codes.ResourceExhausted, "quota %d exceeded", err.Limit)
			})
		})
		conn := tr.dial(t, w.app)
		st := wantCode(t, emRPC(conn, "Custom", wrapperspb.Int64(0)), codes.ResourceExhausted)
		if st.Message() != "quota 5 exceeded" || seen == nil || seen.Limit != 5 {
			t.Errorf("message = %q, seen %v", st.Message(), seen)
		}
		// found through the chain of the error, from the outside in
		st = wantCode(t, emRPC(conn, "CustomWrapped", wrapperspb.Int64(0)), codes.ResourceExhausted)
		if st.Message() != "quota 6 exceeded" {
			t.Errorf("message = %q", st.Message())
		}
		// a status error is the first row of the table: no handler is asked
		seen = nil
		wantCode(t, emRPC(conn, "Status", wrapperspb.Int64(0)), codes.AlreadyExists)
		if seen != nil {
			t.Error("a handler was asked about a status error")
		}
	})
}

// The handler of *HTTPException wins over the table's own row for it; what it returns is
// mapped again by the table, and a handler is not asked twice.
func TestErrorHandlerResultIsMapped(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		var calls int
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(_ context.Context, err *fastapi.HTTPException) error {
				calls++
				if err.StatusCode == 404 {
					return fastapi.NewHTTPException(400, "was 404") // mapped by the table: InvalidArgument
				}
				return err // the same handler is not asked again: the table maps it
			})
			grpcx.ErrorHandler(w.srv, func(_ context.Context, err *quotaErr) error {
				return errors.New("a plain error") // Unknown, with its text
			})
		})
		conn := tr.dial(t, w.app)
		st := wantCode(t, emRPC(conn, "HTTPDetail", wrapperspb.Int64(0)), codes.InvalidArgument)
		if st.Message() != "was 404" {
			t.Errorf("message = %q", st.Message())
		}
		st = wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(403)), codes.PermissionDenied)
		if st.Message() != fastapi.StatusPhrase(403) || calls != 2 {
			t.Errorf("message = %q, calls = %d", st.Message(), calls)
		}
		st = wantCode(t, emRPC(conn, "Custom", wrapperspb.Int64(0)), codes.Unknown)
		if st.Message() != "a plain error" {
			t.Errorf("message = %q", st.Message())
		}
	})
}

// ErrorHandler[error] is the last resort: only for what no row of the table matched.
func TestErrorHandlerForAnyError(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(_ context.Context, err error) error {
				return status.Error(codes.Internal, "internal error") // hides the text
			})
		})
		conn := tr.dial(t, w.app)
		st := wantCode(t, emRPC(conn, "Plain", wrapperspb.Int64(0)), codes.Internal)
		if st.Message() != "internal error" {
			t.Errorf("message = %q", st.Message())
		}
		// the rows of the table come first
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(404)), codes.NotFound)
		wantCode(t, emRPC(conn, "Status", wrapperspb.Int64(0)), codes.AlreadyExists)
		wantCode(t, emRPC(conn, "Canceled", wrapperspb.Int64(0)), codes.Canceled)
		wantCode(t, emRPC(conn, "Header", &emptypb.Empty{}), codes.InvalidArgument)
	})
}

func TestErrorHandlerThatPanics(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(context.Context, *quotaErr) error { panic("the handler broke") })
		})
		conn := tr.dial(t, w.app)
		st := wantCode(t, emRPC(conn, "Custom", wrapperspb.Int64(0)), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
	})
}

func TestErrorHandlerRegistrationPanics(t *testing.T) {
	t.Parallel()
	assertPanics(t, "nil handler", func() {
		grpcx.ErrorHandler[*quotaErr](grpcx.Of(fastapi.New()), nil)
	})
	assertPanics(t, "nil server", func() {
		grpcx.ErrorHandler(nil, func(context.Context, *quotaErr) error { return nil })
	})
	assertPanics(t, "after Build", func() {
		app := fastapi.New()
		s := grpcx.Of(app)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		grpcx.ErrorHandler(s, func(context.Context, *quotaErr) error { return nil })
	})
}

// The standard mode (protoc's code) gets the same mapping, an ErrorHandler included.
func TestStandardModeErrorMapping(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		h := &hookServer{}
		app := hookApp(t, h)
		grpcx.ErrorHandler(grpcx.Of(app), func(_ context.Context, err *quotaErr) error {
			return status.Error(codes.ResourceExhausted, "quota")
		})
		conn := tr.dial(t, app)
		call := func(err error) error {
			h.emptyCall = func(context.Context, *testpb.Empty) (*testpb.Empty, error) { return nil, err }
			return conn.Invoke(context.Background(), "/grpc.testing.TestService/EmptyCall", &testpb.Empty{}, &testpb.Empty{})
		}
		st := wantCode(t, call(fastapi.NewHTTPException(404, "missing")), codes.NotFound)
		if st.Message() != "missing" {
			t.Errorf("message = %q", st.Message())
		}
		wantCode(t, call(&quotaErr{}), codes.ResourceExhausted)
		wantCode(t, call(errors.New("x")), codes.Unknown)
		wantCode(t, call(context.DeadlineExceeded), codes.DeadlineExceeded)
		wantCode(t, call(fastapi.NewRequestValidationError(nil, nil)), codes.InvalidArgument)
		// a panic of protoc's handler is recovered too
		h.emptyCall = func(context.Context, *testpb.Empty) (*testpb.Empty, error) { panic("oops") }
		st = wantCode(t, conn.Invoke(context.Background(), "/grpc.testing.TestService/EmptyCall", &testpb.Empty{}, &testpb.Empty{}), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
	})
}

// --- validation errors -----------------------------------------------------------------------

type violation struct{ field, reason, desc string }

func badRequest(t testing.TB, st *status.Status) []violation {
	t.Helper()
	var out []violation
	found := false
	for _, d := range st.Details() {
		br, ok := d.(*errdetails.BadRequest)
		if !ok {
			t.Errorf("unexpected detail %T", d)
			continue
		}
		if found {
			t.Error("more than one BadRequest")
		}
		found = true
		for _, v := range br.GetFieldViolations() {
			out = append(out, violation{v.GetField(), v.GetReason(), v.GetDescription()})
		}
	}
	if !found {
		t.Fatalf("no BadRequest in the details of %v", st)
	}
	return out
}

func itemBytes(price float64, name string) []byte {
	b := protowire.AppendTag(nil, 1, protowire.Fixed64Type)
	b = protowire.AppendFixed64(b, math.Float64bits(price))
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	return protowire.AppendString(b, name)
}

func validRequest() []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendBytes(b, itemBytes(0, "x"))
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendBytes(b, itemBytes(-1, "ok"))
	var entry []byte
	entry = protowire.AppendTag(entry, 1, protowire.BytesType)
	entry = protowire.AppendString(entry, "color")
	entry = protowire.AppendTag(entry, 2, protowire.BytesType)
	entry = protowire.AppendBytes(entry, itemBytes(0, "ok"))
	b = protowire.AppendTag(b, 3, protowire.BytesType)
	return protowire.AppendBytes(b, entry)
}

func TestValidationErrorIsInvalidArgumentWithBadRequest(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		req := validRequest()
		var out []byte
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := conn.Invoke(ctx, "/em.v1.Errs/Valid", &req, &out, grpc.ForceCodecV2(rawCodec{}))
		st := wantCode(t, err, codes.InvalidArgument)

		want := []violation{
			{"items[0].price", "GREATER_THAN", "Input should be greater than 0"},
			{"items[0].name", "STRING_TOO_SHORT", "String should have at least 2 characters"},
			{"single.price", "GREATER_THAN", "Input should be greater than 0"},
			{`attrs["color"].price`, "GREATER_THAN", "Input should be greater than 0"},
		}
		got := badRequest(t, st)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("violations:\n got %v\nwant %v", got, want)
		}
		wantMsg := "validation error: items[0].price: Input should be greater than 0; " +
			"items[0].name: String should have at least 2 characters; " +
			"single.price: Input should be greater than 0; " +
			`attrs["color"].price: Input should be greater than 0`
		if st.Message() != wantMsg {
			t.Errorf("message = %q\nwant      %q", st.Message(), wantMsg)
		}

		// a valid message passes
		var ok []byte
		if err := conn.Invoke(ctx, "/em.v1.Errs/Valid", &ok, &out, grpc.ForceCodecV2(rawCodec{})); err != nil {
			t.Errorf("an empty message: %v", err)
		}
	})
}

// The errors of the parameters that are not in the message keep their source in the field.
func TestValidationErrorOfAHeader(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		st := wantCode(t, emRPC(conn, "Header", &emptypb.Empty{}), codes.InvalidArgument)
		got := badRequest(t, st)
		want := []violation{{"header.x-token", "MISSING", "Field required"}}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("violations = %v, want %v", got, want)
		}
		if st.Message() != "validation error: header.x-token: Field required" {
			t.Errorf("message = %q", st.Message())
		}
	})
}

// The message lists the first ten errors and counts the rest; the details have all of them.
func TestValidationErrorMessageIsShortened(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		var req []byte
		for range 13 {
			req = protowire.AppendTag(req, 1, protowire.BytesType)
			req = protowire.AppendBytes(req, itemBytes(1, "x")) // name is too short
		}
		var out []byte
		err := conn.Invoke(context.Background(), "/em.v1.Errs/Valid", &req, &out, grpc.ForceCodecV2(rawCodec{}))
		st := wantCode(t, err, codes.InvalidArgument)
		if !strings.HasSuffix(st.Message(), "; and 3 more") || strings.Count(st.Message(), "items[") != 10 {
			t.Errorf("message = %q", st.Message())
		}
		if n := len(badRequest(t, st)); n != 13 {
			t.Errorf("%d violations, want 13", n)
		}
	})
}

// Unlike a validation error, what the handler does with the error is up to it: the error of
// the validation is a ValidationException for ErrorHandler too.
func TestErrorHandlerSeesValidationErrors(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(_ context.Context, err fastapi.ValidationException) error {
				return status.Errorf(codes.FailedPrecondition, "%d errors", len(err.Errors()))
			})
		})
		conn := tr.dial(t, w.app)
		st := wantCode(t, emRPC(conn, "Header", &emptypb.Empty{}), codes.FailedPrecondition)
		if st.Message() != "1 errors" {
			t.Errorf("message = %q", st.Message())
		}
	})
}

// --- security --------------------------------------------------------------------------------

func TestSecurityFailuresAreUnauthenticatedAndPermissionDenied(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		var trailer metadata.MD
		st := wantCode(t, emRPC(conn, "Secret", &emptypb.Empty{}, grpc.Trailer(&trailer)), codes.Unauthenticated)
		if st.Message() != "Not authenticated" {
			t.Errorf("message = %q", st.Message())
		}
		if got := trailer.Get("www-authenticate"); len(got) != 1 || got[0] != "Bearer" {
			t.Errorf("www-authenticate = %v", got)
		}
		ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer abc")
		var out wrapperspb.StringValue
		if err := conn.Invoke(ctx, "/em.v1.Errs/Secret", &emptypb.Empty{}, &out); err != nil {
			t.Fatal(err)
		}
		if out.GetValue() != "abc" {
			t.Errorf("token = %q", out.GetValue())
		}
		wantCode(t, emRPC(conn, "HTTP", wrapperspb.Int64(403)), codes.PermissionDenied)
	})
}

// --- deadline and cancellation ---------------------------------------------------------------

func TestCodeFirstDeadlineReachesTheHandler(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var out wrapperspb.StringValue
		if err := conn.Invoke(ctx, "/em.v1.Errs/Remaining", wrapperspb.Int64(0), &out); err != nil {
			t.Fatal(err)
		}
		var ms int64
		if _, err := fmt.Sscan(out.GetValue(), &ms); err != nil || ms <= 0 || ms > 5000 {
			t.Errorf("remaining = %q", out.GetValue())
		}
		if err := conn.Invoke(context.Background(), "/em.v1.Errs/Remaining", wrapperspb.Int64(0), &out); err != nil || out.GetValue() != "none" {
			t.Errorf("without a deadline: %q, %v", out.GetValue(), err)
		}
	})
}

// A method that waits for its context ends with the status of the context, and says so to the
// client: the code the client sees is the one of the deadline or of the cancellation.
func TestContextEndsTheCall(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		svc := grpcx.NewService("em.v1.Wait")
		started := make(chan struct{}, 4)
		grpcx.Unary(svc, "Wait", func(ctx context.Context, _ struct{}) (struct{}, error) {
			started <- struct{}{}
			<-ctx.Done()
			return struct{}{}, ctx.Err()
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)

		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		wantCode(t, conn.Invoke(ctx, "/em.v1.Wait/Wait", &emptypb.Empty{}, &emptypb.Empty{}), codes.DeadlineExceeded)

		ctx2, cancel2 := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Add(1)
		var err error
		go func() {
			defer wg.Done()
			err = conn.Invoke(ctx2, "/em.v1.Wait/Wait", &emptypb.Empty{}, &emptypb.Empty{})
		}()
		<-started
		<-started
		cancel2()
		wg.Wait()
		wantCode(t, err, codes.Canceled)
	})
}

// --- reporting -------------------------------------------------------------------------------

// A panic, a response that is not valid and an error that nothing handles are reported like the
// 500 of a REST route; the errors that the client is told about are not.
func TestReporting(t *testing.T) {
	leakCheck(t)
	var mu sync.Mutex
	var reported []error
	ctx := srverr.WithReporter(context.Background(), func(err error) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, err)
	})
	base, _ := rawServerCtx(ctx, t, newEMWorld(t, nil, nil).app)
	conn, err := dialInsecure(strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	zero := wrapperspb.Int64(0)
	for _, m := range []string{"HTTP", "HTTPDetail", "Status", "Canceled", "Deadline"} {
		_ = emRPC(conn, m, wrapperspb.Int64(500))
	}
	_ = emRPC(conn, "Header", &emptypb.Empty{})
	mu.Lock()
	if len(reported) != 0 {
		t.Errorf("reported %v for errors the client is told about", reported)
	}
	mu.Unlock()

	_ = emRPC(conn, "Panic", zero)
	_ = emRPC(conn, "BadResponse", zero)
	_ = emRPC(conn, "Plain", zero)
	mu.Lock()
	defer mu.Unlock()
	if len(reported) != 3 {
		t.Fatalf("reported %d errors, want 3: %v", len(reported), reported)
	}
	var pe *srverr.PanicError
	if !errors.As(reported[0], &pe) {
		t.Errorf("the first is %T, want a *srverr.PanicError", reported[0])
	}
	var rve *fastapi.ResponseValidationError
	if !errors.As(reported[1], &rve) {
		t.Errorf("the second is %T, want a ResponseValidationError", reported[1])
	}
	if reported[2].Error() != "boom" {
		t.Errorf("the third is %v", reported[2])
	}
}

// The decoder stops at MaxErrors (100), so a list that long may be a part of more: the message
// says "or more" and the details have the 100 that were found.
func TestValidationErrorsAtTheLimit(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		var req []byte
		for range 120 {
			req = protowire.AppendTag(req, 1, protowire.BytesType)
			req = protowire.AppendBytes(req, itemBytes(1, "x"))
		}
		var out []byte
		err := conn.Invoke(context.Background(), "/em.v1.Errs/Valid", &req, &out, grpc.ForceCodecV2(rawCodec{}))
		st := wantCode(t, err, codes.InvalidArgument)
		if !strings.HasSuffix(st.Message(), "; and 90 or more") {
			t.Errorf("message = %q", st.Message())
		}
		if n := len(badRequest(t, st)); n != 100 {
			t.Errorf("%d violations, want 100", n)
		}
	})
}

// The memory that a message may use while it is decoded follows MaxRecvMsgSize.
func TestDecodeLimitsFollowMaxRecvMsgSize(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1 << 10, 4 << 20, 64 << 20} {
		s := grpcx.Of(fastapi.New(), grpcx.MaxRecvMsgSize(n))
		if got := grpcx.LimitsForTest(s).MemoryFloor; got != int64(n) {
			t.Errorf("MaxRecvMsgSize(%d): MemoryFloor = %d", n, got)
		}
	}
}
