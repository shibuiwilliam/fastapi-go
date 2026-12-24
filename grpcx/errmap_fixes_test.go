package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Fixes of the review of the error mapping (P11-13): what the client is told by a wrapped
// error, the headers of an HTTPException, what is reported, and what a validation error
// contains.

// --- a wrapped status error -------------------------------------------------------------------

// The client is told what the status says, not what the code around it added: the text of a
// wrapper names the places of the server (a host, a query) and is not for the client.
func TestWrappedStatusErrorShowsTheInnerMessageOnly(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		st := wantCode(t, emRPC(conn, "WrappedStatus", wrapperspb.Int64(0)), codes.NotFound)
		if st.Message() != "no item" {
			t.Errorf("message = %q, want the message of the inner status only", st.Message())
		}
		// the client was gone: the text says that, not where
		st = wantCode(t, emRPC(conn, "WrappedDisconnect", wrapperspb.Int64(0)), codes.Canceled)
		if strings.Contains(st.Message(), "10.0.0.5") || strings.Contains(st.Message(), "chunk") {
			t.Errorf("message = %q leaks the text of the wrapper", st.Message())
		}
		if st.Message() != "client disconnected" {
			t.Errorf("message = %q", st.Message())
		}
		st = wantCode(t, emRPC(conn, "Disconnect", wrapperspb.Int64(0)), codes.Canceled)
		if st.Message() != "client disconnected" {
			t.Errorf("message = %q", st.Message())
		}
	})
}

// The details of the inner status are kept with its message.
func TestWrappedStatusErrorKeepsTheDetails(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		svc := grpcx.NewService("em.v1.Details")
		grpcx.Unary(svc, "Do", func(context.Context, struct{}) (struct{}, error) {
			st, err := status.New(codes.FailedPrecondition, "inner").WithDetails(wrapperspb.String("detail"))
			if err != nil {
				return struct{}{}, err
			}
			return struct{}{}, fmt.Errorf("outer text: %w", st.Err())
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		err := conn.Invoke(context.Background(), "/em.v1.Details/Do", &emptypb.Empty{}, &emptypb.Empty{})
		st := wantCode(t, err, codes.FailedPrecondition)
		if st.Message() != "inner" {
			t.Errorf("message = %q", st.Message())
		}
		if d := st.Details(); len(d) != 1 || d[0].(*wrapperspb.StringValue).GetValue() != "detail" {
			t.Errorf("details = %v", d)
		}
	})
}

// --- the headers of an HTTPException ----------------------------------------------------------

// textSink collects the records of slog, for the reports that go to the log of the server.
type textSink struct {
	mu   sync.Mutex
	recs []string
}

func (s *textSink) Enabled(context.Context, slog.Level) bool { return true }
func (s *textSink) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value.Any())
		return true
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recs = append(s.recs, b.String())
	return nil
}
func (s *textSink) WithAttrs([]slog.Attr) slog.Handler { return s }
func (s *textSink) WithGroup(string) slog.Handler      { return s }
func (s *textSink) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.recs, "\n")
}

// captureSlog makes the default logger of slog write to the returned sink until the test ends
// (the test must not be parallel).
func captureSlog(t testing.TB) *textSink {
	t.Helper()
	old := slog.Default()
	s := &textSink{}
	slog.SetDefault(slog.New(s))
	t.Cleanup(func() { slog.SetDefault(old) })
	return s
}

// The headers of an HTTPException become trailers (Trailers-Only is an HTTP header block), and
// both transports send the same ones: the keys that are not valid metadata, the values that
// are not (a CR LF, a byte that is not ASCII) and the headers that an HTTP/2 response must not
// carry are dropped one by one, and the valid ones still go. A dropped header that is not valid
// is reported (its key, never its value); the reserved ones are dropped quietly.
func TestHTTPExceptionHeadersAreValidated(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		sink := captureSlog(t)
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		var trailer metadata.MD
		st := wantCode(t, emRPC(conn, "HTTPBadHeaders", wrapperspb.Int64(0), grpc.Trailer(&trailer)), codes.Unauthenticated)
		if st.Message() != "who are you" {
			t.Errorf("message = %q", st.Message())
		}
		// (net/http itself adds a content-length and a date to a Trailers-Only response)
		var keys []string
		for k := range trailer {
			if k != "content-length" && k != "date" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		if want := "content-type www-authenticate x-custom x-data-bin"; strings.Join(keys, " ") != want {
			t.Errorf("trailer keys = %v, want %q", keys, want)
		}
		if got := trailer.Get("content-length"); len(got) > 0 && got[0] == "99" {
			t.Errorf("the content-length of the exception was sent")
		}
		if got := trailer.Get("date"); len(got) > 0 && strings.Contains(got[0], "2001") {
			t.Errorf("the date of the exception was sent")
		}
		if got := trailer.Get("www-authenticate"); len(got) != 1 || got[0] != "Bearer" {
			t.Errorf("www-authenticate = %v", got)
		}
		if got := trailer.Get("x-data-bin"); len(got) != 1 || got[0] != "\x00\x01\xff" {
			t.Errorf("x-data-bin = %q", got)
		}

		logs := sink.text()
		for _, want := range []string{`"bad key"`, `"x-crlf"`, `"x-accent"`} {
			if !strings.Contains(logs, want) {
				t.Errorf("the header %s is not reported; log:\n%s", want, logs)
			}
		}
		for _, secret := range []string{"secret-cookie-value", "Set-Cookie: s=1", "caf"} {
			if strings.Contains(logs, secret) {
				t.Errorf("the log has the value %q of a header:\n%s", secret, logs)
			}
		}
		for _, quiet := range []string{"content-length", "set-cookie", "transfer-encoding", "keep-alive"} {
			if strings.Contains(logs, `"`+quiet+`"`) {
				t.Errorf("the reserved header %s is reported:\n%s", quiet, logs)
			}
		}
	})
}

// --- reporting --------------------------------------------------------------------------------

type reports struct {
	mu   sync.Mutex
	errs []error
}

func (r *reports) all() []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]error(nil), r.errs...)
}

// reportingConn serves app on the same port with a reporter of errors in the context of the
// requests (what uvicorn and the test client do), and dials it.
func reportingConn(t testing.TB, app *fastapi.App) (*grpc.ClientConn, *reports) {
	t.Helper()
	r := &reports{}
	ctx := srverr.WithReporter(context.Background(), func(err error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.errs = append(r.errs, err)
	})
	base, _ := rawServerCtx(ctx, t, app)
	conn, err := dialInsecure(strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, r
}

// An error that the last resort handler answers is reported once (the answer of the handler is
// not reported again), but a failure that happens later, while the answer is mapped (a handler
// of a type that panics), is reported too.
func TestReportingIsNotDoubledAndNotDropped(t *testing.T) {
	leakCheck(t)
	t.Run("the answer of the handler is not reported again", func(t *testing.T) {
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(_ context.Context, err error) error {
				return fmt.Errorf("hidden: %w", err) // an error that falls to the last rule again
			})
		})
		conn, rep := reportingConn(t, w.app)
		st := wantCode(t, emRPC(conn, "Plain", wrapperspb.Int64(0)), codes.Unknown)
		if st.Message() != "hidden: boom" {
			t.Errorf("message = %q", st.Message())
		}
		if got := rep.all(); len(got) != 1 || got[0].Error() != "boom" {
			t.Errorf("reported %v, want the original error once", got)
		}
	})
	t.Run("a later failure is reported", func(t *testing.T) {
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(context.Context, error) error { return &quotaErr{Limit: 1} })
			grpcx.ErrorHandler(w.srv, func(context.Context, *quotaErr) error { panic("the second handler broke") })
		})
		conn, rep := reportingConn(t, w.app)
		st := wantCode(t, emRPC(conn, "Plain", wrapperspb.Int64(0)), codes.Internal)
		if st.Message() != "Internal Server Error" {
			t.Errorf("message = %q", st.Message())
		}
		got := rep.all()
		if len(got) != 2 || got[0].Error() != "boom" {
			t.Fatalf("reported %v, want the original error and the panic of the second handler", got)
		}
		var pe *srverr.PanicError
		if !errors.As(got[1], &pe) || pe.Value != "the second handler broke" {
			t.Errorf("the second report is %v, want the panic of the second handler", got[1])
		}
	})
	t.Run("a new error that is not the original is reported", func(t *testing.T) {
		w := newEMWorld(t, nil, func(w *emWorld) {
			grpcx.ErrorHandler(w.srv, func(context.Context, error) error { return errors.New("a different failure") })
		})
		conn, rep := reportingConn(t, w.app)
		wantCode(t, emRPC(conn, "Plain", wrapperspb.Int64(0)), codes.Unknown)
		got := rep.all()
		if len(got) != 2 || got[0].Error() != "boom" || got[1].Error() != "a different failure" {
			t.Errorf("reported %v", got)
		}
	})
}

type pxA struct{}
type pxB struct{}

// A panic of a provider that ParallelDependencies runs in its own goroutine is wrapped by the
// core with the stack of that goroutine; grpcx reports that error as it is and does not wrap it
// a second time (the stack would be the one of the place where it was re-raised).
func TestParallelPanicIsReportedWithItsOwnStack(t *testing.T) {
	leakCheck(t)
	app := fastapi.New()
	fastapi.Provide(app, func(context.Context, struct{}) (pxA, error) { panic("provider A broke") })
	fastapi.Provide(app, func(context.Context, struct{}) (pxB, error) { return pxB{}, nil })
	svc := grpcx.NewService("px.v1.Par", grpcx.ParallelDependencies(true))
	grpcx.Unary(svc, "Do", func(context.Context, struct {
		A pxA `depends:""`
		B pxB `depends:""`
	}) (struct{}, error) {
		return struct{}{}, nil
	})
	grpcx.Of(app).Mount(svc)
	conn, rep := reportingConn(t, app)
	st := wantCode(t, conn.Invoke(context.Background(), "/px.v1.Par/Do", &emptypb.Empty{}, &emptypb.Empty{}), codes.Internal)
	if st.Message() != "Internal Server Error" {
		t.Errorf("message = %q", st.Message())
	}
	got := rep.all()
	if len(got) != 1 {
		t.Fatalf("reported %v, want one panic", got)
	}
	var pe *srverr.PanicError
	if !errors.As(got[0], &pe) {
		t.Fatalf("reported %T", got[0])
	}
	if pe.Value != "provider A broke" {
		t.Errorf("the panic value is %#v: the panic was wrapped twice", pe.Value)
	}
	if !strings.Contains(string(pe.Stack), "provider") && !strings.Contains(string(pe.Stack), "TestParallelPanic") {
		t.Errorf("the stack does not reach the provider:\n%s", pe.Stack)
	}
}

// --- the location of an error -----------------------------------------------------------------

// A key of a map is a place in the location of an error, and the client chooses it: it is
// cut, so that one request cannot make the status as big as the message.
func TestMapKeyInTheLocationIsBounded(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		for name, key := range map[string]string{
			"long":      strings.Repeat("k", 100_000),
			"multibyte": strings.Repeat("\u3042", 50_000),
		} {
			var entry []byte
			entry = protowire.AppendTag(entry, 1, protowire.BytesType)
			entry = protowire.AppendString(entry, key)
			entry = protowire.AppendTag(entry, 2, protowire.BytesType)
			entry = protowire.AppendBytes(entry, itemBytes(0, "ok"))
			var req []byte
			req = protowire.AppendTag(req, 3, protowire.BytesType)
			req = protowire.AppendBytes(req, entry)
			var out []byte
			err := conn.Invoke(context.Background(), "/em.v1.Errs/Valid", &req, &out, grpc.ForceCodecV2(rawCodec{}))
			st := wantCode(t, err, codes.InvalidArgument)
			got := badRequest(t, st)
			if len(got) != 1 || !strings.HasPrefix(got[0].field, `attrs["`) || !strings.HasSuffix(got[0].field, `…"].price`) {
				t.Fatalf("%s: %d violations, the first is %d bytes", name, len(got), len(got[0].field))
			}
			if len(got[0].field) > 1200 || len(st.Message()) > 1500 {
				t.Errorf("%s: the field is %d bytes and the message %d bytes", name, len(got[0].field), len(st.Message()))
			}
			if !utf8Valid(st.Message()) || !utf8Valid(got[0].field) {
				t.Errorf("%s: the key was cut in the middle of a character", name)
			}
		}
		// a key that fits is shown as it is
		var entry []byte
		entry = protowire.AppendTag(entry, 1, protowire.BytesType)
		entry = protowire.AppendString(entry, "color")
		entry = protowire.AppendTag(entry, 2, protowire.BytesType)
		entry = protowire.AppendBytes(entry, itemBytes(0, "ok"))
		var req []byte
		req = protowire.AppendTag(req, 3, protowire.BytesType)
		req = protowire.AppendBytes(req, entry)
		var out []byte
		err := conn.Invoke(context.Background(), "/em.v1.Errs/Valid", &req, &out, grpc.ForceCodecV2(rawCodec{}))
		if got := badRequest(t, wantCode(t, err, codes.InvalidArgument)); got[0].field != `attrs["color"].price` {
			t.Errorf("field = %q", got[0].field)
		}
	})
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "\uFFFD") == s }

// --- what a validation error contains ---------------------------------------------------------

// The values that the client sent are not in the status that tells it what is wrong with them:
// a value may be a password, a card number or a token, and the status ends up in logs and
// traces. (The REST 422 has the input; a gRPC status does not: the client knows what it sent.)
func TestValidationStatusDoesNotContainTheInput(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newEMWorld(t, nil, nil).app)
		const secret = "s3cr3t-token-4242"
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.BytesType)
		req = protowire.AppendString(req, secret) // Name: max_length 3
		req = protowire.AppendTag(req, 2, protowire.BytesType)
		req = protowire.AppendString(req, secret) // Code: pattern ^[0-9]+$
		req = protowire.AppendTag(req, 3, protowire.Fixed64Type)
		req = protowire.AppendFixed64(req, 0x4093_4a45_0000_0000) // Score: lt 1, a big number
		req = protowire.AppendTag(req, 4, protowire.VarintType)
		req = protowire.AppendVarint(req, 987654321) // Count: le 5
		req = protowire.AppendTag(req, 5, protowire.BytesType)
		req = protowire.AppendString(req, secret)
		req = protowire.AppendTag(req, 5, protowire.BytesType)
		req = protowire.AppendString(req, secret) // Tags: max_length 1

		var out []byte
		err := conn.Invoke(context.Background(), "/em.v1.Errs/Secrets", &req, &out, grpc.ForceCodecV2(rawCodec{}))
		st := wantCode(t, err, codes.InvalidArgument)
		if n := len(badRequest(t, st)); n != 5 {
			t.Errorf("%d violations, want 5 (Name, Code, Score, Count, Tags)", n)
		}
		raw, merr := proto.Marshal(st.Proto())
		if merr != nil {
			t.Fatal(merr)
		}
		for _, v := range []string{secret, "987654321", "4242", "s3cr3t"} {
			if strings.Contains(string(raw), v) {
				t.Errorf("the status holds the input %q:\n%v", v, st)
			}
		}
	})
}

// "or more" says that the decoder stopped at its limit. A list of errors that is complete, as
// long as it is, is "more".
func TestOrMoreIsSaidOnlyWhenTheDecoderStopped(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		app := fastapi.New()
		svc := grpcx.NewService("em.v1.Many")
		grpcx.Unary(svc, "Do", func(context.Context, struct{}) (struct{}, error) {
			var errs []schema.ErrorDetail
			for i := range 120 {
				errs = append(errs, schema.ErrorDetail{Type: "missing", Loc: schema.Loc{"query", fmt.Sprint("p", i)}, Msg: "Field required"})
			}
			return struct{}{}, fastapi.NewRequestValidationError(errs, nil)
		})
		grpcx.Of(app).Mount(svc)
		conn := tr.dial(t, app)
		err := conn.Invoke(context.Background(), "/em.v1.Many/Do", &emptypb.Empty{}, &emptypb.Empty{})
		st := wantCode(t, err, codes.InvalidArgument)
		if !strings.HasSuffix(st.Message(), "; and 110 more") {
			t.Errorf("message = %q", st.Message()[len(st.Message())-40:])
		}
	})
}
