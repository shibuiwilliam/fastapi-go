package grpcx_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

// What grpcx reports to the RequestObserver of a call (docs/design/grpc.md §9.12). The tests
// use an Instrumentation of their own (grpcx does not import OpenTelemetry) that writes down
// what the observer is told, in order; the spans themselves are checked by the tests of the
// telemetry package.

// recObserver is a RequestObserver that lists what it is told.
type recObserver struct {
	mu        sync.Mutex
	events    []string
	errs      []error // the errors of Exception, in order
	valErrs   []error // the errors of ValidationFailed
	stacks    [][]byte
	functions map[string]bool
}

var _ fastapi.RequestObserver = (*recObserver)(nil)

func (o *recObserver) add(format string, args ...any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, fmt.Sprintf(format, args...))
}

func (o *recObserver) Operation(ctx context.Context, op fastapi.TelemetryOperation, function string) (context.Context, func(error)) {
	o.mu.Lock()
	if o.functions == nil {
		o.functions = map[string]bool{}
	}
	o.functions[function] = true
	o.mu.Unlock()
	o.add("op+ %s", op)
	return ctx, func(err error) {
		if err != nil {
			var ve fastapi.ValidationException
			kind := "err"
			if errors.As(err, &ve) {
				kind = "validation"
			}
			o.add("op- %s %s", op, kind)
			return
		}
		o.add("op- %s ok", op)
	}
}

func (o *recObserver) RouteSelected(route string, mount bool) {
	o.add("route %s mount=%v", route, mount)
}

func (o *recObserver) ValidationFailed(_ context.Context, err error) {
	o.mu.Lock()
	o.valErrs = append(o.valErrs, err)
	o.mu.Unlock()
	o.add("validation %T", err)
}

func (o *recObserver) Exception(_ context.Context, err error, stack []byte) {
	o.mu.Lock()
	o.errs = append(o.errs, err)
	o.stacks = append(o.stacks, stack)
	o.mu.Unlock()
	o.add("exception %v", err)
}

func (o *recObserver) Data() *fastapi.TelemetryData { return nil }

func (o *recObserver) take() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	ev := o.events
	o.events = nil
	return ev
}

// recInstrumentation observes every request with one recObserver.
type recInstrumentation struct{ obs *recObserver }

func (i recInstrumentation) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fastapi.IsObserved(r) {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, fastapi.ObserveRequest(r, i.obs))
	})
}
func (recInstrumentation) Startup(context.Context)  {}
func (recInstrumentation) Shutdown(context.Context) {}

func obsGet(_ context.Context, in cfGetIn) (*cfItem, error) {
	switch in.ID {
	case 404:
		return nil, status.Error(codes.NotFound, "no such item")
	case 500:
		return nil, errors.New("boom")
	case 666:
		panic("kaboom")
	case 777:
		return nil, &fastapi.HTTPException{StatusCode: 403, Detail: "no"}
	}
	return &cfItem{Name: fmt.Sprint("item-", in.ID)}, nil
}

func obsBad(context.Context, struct{}) (*cfPos, error) { return &cfPos{N: 0}, nil }

func obsCount(_ context.Context, in cfCountIn) (iter.Seq2[*cfCount, error], error) {
	return func(yield func(*cfCount, error) bool) {
		for i := int64(0); i < in.N; i++ {
			if !yield(&cfCount{N: i}, nil) {
				return
			}
		}
	}, nil
}

func obsSum(_ context.Context, _ struct{}, reqs iter.Seq2[*cfNum, error]) (*cfCount, error) {
	var sum int64
	for r, err := range reqs {
		if err != nil {
			return nil, err
		}
		sum += r.N
	}
	return &cfCount{N: sum}, nil
}

func obsEcho(_ context.Context, _ struct{}, st *grpcx.Stream[*cfItem, *cfItem]) error {
	for req, err := range st.All() {
		if err != nil {
			return err
		}
		if err := st.Send(&cfItem{Name: "echo:" + req.Name}); err != nil {
			return err
		}
	}
	return nil
}

func newObsApp(t testing.TB, opts ...grpcx.ServerOption) (*fastapi.App, *recObserver) {
	t.Helper()
	obs := &recObserver{}
	app := fastapi.New(fastapi.Telemetry(recInstrumentation{obs}))
	srv := grpcx.Of(app, opts...)
	svc := grpcx.NewService("obs.v1.Svc")
	grpcx.Unary(svc, "Get", obsGet)
	grpcx.Unary(svc, "Bad", obsBad)
	grpcx.ServerStream(svc, "Count", obsCount)
	grpcx.ClientStream(svc, "Sum", obsSum)
	grpcx.BidiStream(svc, "Echo", obsEcho)
	srv.Mount(svc)
	return app, obs
}

func eq(t testing.TB, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const route = "route /obs.v1.Svc/"

func TestObserveUnary(t *testing.T) {
	leakCheck(t)
	app, obs := newObsApp(t)
	conn := grpcxtest.NewClient(t, app)

	var out wrapperspb.StringValue
	ctx := context.Background()
	call := func(m string, in any) error { return conn.Invoke(ctx, "/obs.v1.Svc/"+m, in, &out) }

	// a call that works: the route, then the three operations of a route
	if err := call("Get", wrapperspb.Int64(5)); err != nil {
		t.Fatal(err)
	}
	eq(t, obs.take(), []string{
		route + "Get mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint ok",
		"op+ serialization", "op- serialization ok",
	})
	// the operations carry the symbol of the handler
	found := false
	for f := range obs.functions {
		found = found || strings.Contains(f, "obsGet")
	}
	if !found {
		t.Errorf("functions = %v, want the symbol of obsGet", obs.functions)
	}

	// a status error is an answer, not a failure: the operation ends without an error and
	// nothing is reported as an exception
	if err := call("Get", wrapperspb.Int64(404)); status.Code(err) != codes.NotFound {
		t.Fatalf("err = %v", err)
	}
	eq(t, obs.take(), []string{
		route + "Get mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint ok",
	})

	// an *HTTPException too: the operation is told (the telemetry knows it is an answer), and
	// it is not an exception
	if err := call("Get", wrapperspb.Int64(777)); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("err = %v", err)
	}
	eq(t, obs.take(), []string{
		route + "Get mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint err",
	})

	// an error that nothing answers: the operation fails and the exception is reported once
	if err := call("Get", wrapperspb.Int64(500)); status.Code(err) != codes.Unknown {
		t.Fatalf("err = %v", err)
	}
	eq(t, obs.take(), []string{
		route + "Get mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint err",
		"exception boom",
	})

	// a panic: the operation fails with it, the exception has the stack
	if err := call("Get", wrapperspb.Int64(666)); status.Code(err) != codes.Internal {
		t.Fatalf("err = %v", err)
	}
	ev := obs.take()
	if len(ev) != 6 || ev[3] != "op+ endpoint" || ev[4] != "op- endpoint err" || !strings.HasPrefix(ev[5], "exception ") || !strings.Contains(ev[5], "kaboom") {
		t.Errorf("events = %q", ev)
	}
	if n := len(obs.stacks); n == 0 || len(obs.stacks[n-1]) == 0 {
		t.Errorf("the exception of the panic has no stack: %q", obs.stacks)
	}

	// a response that is not valid: the serialization fails and the exception is reported
	if err := conn.Invoke(ctx, "/obs.v1.Svc/Bad", &emptypb.Empty{}, &out); status.Code(err) != codes.Internal {
		t.Fatalf("err = %v", err)
	}
	ev = obs.take()
	if len(ev) < 2 || ev[len(ev)-2] != "op- serialization validation" || !strings.HasPrefix(ev[len(ev)-1], "exception ") {
		t.Errorf("events = %q", ev)
	}

	// a request that is not valid: ValidationFailed, once; the dependencies operation fails
	// with the validation error and the endpoint is not run; it is not an exception
	if err := call("Get", wrapperspb.Int64(0)); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("err = %v", err)
	}
	eq(t, obs.take(), []string{
		route + "Get mount=false",
		"op+ dependencies", "op- dependencies validation",
		"validation *exceptions.RequestValidationError",
	})
	if len(obs.valErrs) != 1 {
		t.Fatalf("ValidationFailed called %d times", len(obs.valErrs))
	}
	if _, ok := obs.valErrs[0].(*fastapi.RequestValidationError); !ok {
		t.Errorf("ValidationFailed got a %T, want a *fastapi.RequestValidationError", obs.valErrs[0])
	}

	// a method that does not exist is not a route
	err := conn.Invoke(ctx, "/obs.v1.Svc/Nope", &emptypb.Empty{}, &out)
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("err = %v", err)
	}
	eq(t, obs.take(), nil)
}

func waitEvents(t testing.TB, obs *recObserver, n int) []string {
	t.Helper()
	var all []string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		all = append(all, obs.take()...)
		if len(all) >= n {
			return all
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("got %d events, want %d: %q", len(all), n, all)
	return nil
}

func TestObserveStreams(t *testing.T) {
	leakCheck(t)
	app, obs := newObsApp(t)
	conn := grpcxtest.NewClient(t, app)
	ctx := context.Background()

	// server stream: one serialization operation for the whole sequence
	cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/obs.v1.Svc/Count")
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.SendMsg(wrapperspb.Int64(3)); err != nil {
		t.Fatal(err)
	}
	_ = cs.CloseSend()
	n := 0
	for cs.RecvMsg(&wrapperspb.Int64Value{}) == nil {
		n++
	}
	if n != 3 {
		t.Fatalf("got %d messages", n)
	}
	eq(t, waitEvents(t, obs, 7), []string{
		route + "Count mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint ok",
		"op+ serialization", "op- serialization ok",
	})

	// client stream: the endpoint covers reading the requests, the response is serialized once
	ss, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/obs.v1.Svc/Sum")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []int64{1, 2} {
		if err := ss.SendMsg(wrapperspb.Int64(v)); err != nil {
			t.Fatal(err)
		}
	}
	_ = ss.CloseSend()
	var sum wrapperspb.Int64Value
	if err := ss.RecvMsg(&sum); err != nil || sum.Value != 3 {
		t.Fatalf("sum = %v, %v", sum.Value, err)
	}
	eq(t, waitEvents(t, obs, 7), []string{
		route + "Sum mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint ok",
		"op+ serialization", "op- serialization ok",
	})

	// bidirectional: the endpoint covers the whole call
	bs, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/obs.v1.Svc/Echo")
	if err != nil {
		t.Fatal(err)
	}
	if err := bs.SendMsg(wrapperspb.String("a")); err != nil {
		t.Fatal(err)
	}
	var m wrapperspb.StringValue
	if err := bs.RecvMsg(&m); err != nil {
		t.Fatal(err)
	}
	_ = bs.CloseSend()
	for bs.RecvMsg(&m) == nil {
	}
	eq(t, waitEvents(t, obs, 5), []string{
		route + "Echo mount=false",
		"op+ dependencies", "op- dependencies ok",
		"op+ endpoint", "op- endpoint ok",
	})
}

// A dedicated port has no Instrumentation.Wrap: nothing is observed, and calls work.
func TestObserveDedicatedPortIsQuiet(t *testing.T) {
	leakCheck(t)
	app, obs := newObsApp(t)
	conn := grpcxtest.NewNativeClient(t, app, nil)
	var out wrapperspb.StringValue
	if err := conn.Invoke(context.Background(), "/obs.v1.Svc/Get", wrapperspb.Int64(5), &out); err != nil {
		t.Fatal(err)
	}
	if err := conn.Invoke(context.Background(), "/obs.v1.Svc/Get", wrapperspb.Int64(500), &out); status.Code(err) != codes.Unknown {
		t.Fatal(err)
	}
	eq(t, obs.take(), nil)
}

// A service that protoc generated has no operations (no dependencies of its own), but its
// method is the route of the call, and what it returns is mapped and reported as for the others.
func TestObserveStandardMode(t *testing.T) {
	leakCheck(t)
	obs := &recObserver{}
	app := fastapi.New(fastapi.Telemetry(recInstrumentation{obs}))
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	conn := grpcxtest.NewClient(t, app)
	if err := conn.Invoke(context.Background(), "/grpc.testing.TestService/EmptyCall", &testpb.Empty{}, &testpb.Empty{}); err != nil {
		t.Fatal(err)
	}
	eq(t, obs.take(), []string{"route /grpc.testing.TestService/EmptyCall mount=false"})
}

// A ValidationException that an ErrorHandler answers is still reported as a validation failure
// (as in a REST route), and a handler that turns an error into another does not report twice.
func TestObserveValidationWithErrorHandler(t *testing.T) {
	leakCheck(t)
	app, obs := newObsApp(t)
	grpcx.ErrorHandler(grpcx.Of(app), func(context.Context, fastapi.ValidationException) error {
		return status.Error(codes.FailedPrecondition, "handled")
	})
	conn := grpcxtest.NewClient(t, app)
	var out wrapperspb.StringValue
	if err := conn.Invoke(context.Background(), "/obs.v1.Svc/Get", wrapperspb.Int64(0), &out); status.Code(err) != codes.FailedPrecondition {
		t.Fatal(err)
	}
	if len(obs.valErrs) != 1 {
		t.Fatalf("ValidationFailed called %d times", len(obs.valErrs))
	}
}
