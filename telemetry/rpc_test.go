package telemetry_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// The gRPC side of the server span and the metrics (docs/design/grpc.md section 9.12): a request
// whose Content-Type is application/grpc is recorded with the semantic conventions of RPC (the
// ones of schema 1.44.0: rpc.system.name, rpc.method, rpc.response.status_code, the span name
// is the method, the metric is rpc.server.call.duration), not those of HTTP. These tests stand
// in for the gRPC server with a handler that does what grpcx does on the wire (the status is
// the Grpc-Status trailer, or a header in a Trailers-Only response, and the route is told to
// the observer); the end to end tests with grpcx are in rpc_grpcx_test.go.

const method = "/pkg.v1.Svc/Do"

// grpcRequest is a unary call of method with the metadata a client sends.
func grpcRequest(path string, extra ...string) *http.Request {
	req := httptest.NewRequest("POST", path, strings.NewReader("\x00\x00\x00\x00\x00"))
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Te", "trailers")
	for i := 0; i+1 < len(extra); i += 2 {
		req.Header.Add(extra[i], extra[i+1])
	}
	return req
}

// grpcReply answers like a gRPC server: the status is in the trailers when there was a
// message, in the headers (Trailers-Only) when there was not.
func grpcReply(w http.ResponseWriter, code string, withMessage bool) {
	w.Header().Set("Content-Type", "application/grpc")
	if !withMessage {
		w.Header().Set("Grpc-Status", code)
		w.WriteHeader(200)
		return
	}
	w.Header().Add("Trailer", "Grpc-Status")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("\x00\x00\x00\x00\x00"))
	w.Header().Set("Grpc-Status", code)
}

// rpcServe serves req with the server that handler stands for, in front of a Wrap layer.
func rpcServe(h *harness, handler http.HandlerFunc, req *http.Request, extra ...telemetry.Option) *httptest.ResponseRecorder {
	tel := telemetry.New(h.options(extra...)...)
	return serve(tel.Wrap(handler), req)
}

func selectMethod(r *http.Request, full string) fastapi.RequestObserver {
	obs := fastapi.RequestObserverFromContext(r.Context())
	obs.RouteSelected(full, false)
	return obs
}

func TestRPCServerSpan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rec := rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
		selectMethod(r, method)
		grpcReply(w, "0", true)
	}, grpcRequest(method, "traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"))
	if rec.Code != 200 {
		t.Fatalf("code = %d", rec.Code)
	}
	span := h.server(t)
	if span.Name != "pkg.v1.Svc/Do" {
		t.Fatalf("name = %q", span.Name)
	}
	got := attrMap(span.Attributes)
	want := map[string]any{
		"rpc.system.name":          "grpc",
		"rpc.method":               "pkg.v1.Svc/Do",
		"rpc.response.status_code": "OK",
		"server.address":           "example.com",
		"server.port":              int64(80),
		"network.peer.address":     "192.0.2.1",
		"network.peer.port":        int64(1234),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("attribute %s = %v (%T), want %v", k, got[k], got[k], v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected attribute %s = %v", k, got[k])
		}
		if strings.HasPrefix(k, "http.") || strings.HasPrefix(k, "url.") {
			t.Errorf("an HTTP attribute on an RPC span: %s", k)
		}
	}
	if span.Status.Code != codes.Unset {
		t.Fatalf("status = %v", span.Status)
	}
	// the trace context of the metadata is the parent
	if span.Parent.TraceID().String() != "0af7651916cd43dd8448eb211c80319c" || span.Parent.SpanID().String() != "b7ad6b7169203331" {
		t.Fatalf("parent = %v", span.Parent)
	}
}

func TestRPCStatusCodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code string
		name string
		fail bool // the span has the status Error and error.type
	}{
		{"0", "OK", false},
		{"1", "CANCELLED", false},
		{"2", "UNKNOWN", true},
		{"3", "INVALID_ARGUMENT", false},
		{"4", "DEADLINE_EXCEEDED", true},
		{"5", "NOT_FOUND", false},
		{"6", "ALREADY_EXISTS", false},
		{"7", "PERMISSION_DENIED", false},
		{"8", "RESOURCE_EXHAUSTED", false},
		{"9", "FAILED_PRECONDITION", false},
		{"10", "ABORTED", false},
		{"11", "OUT_OF_RANGE", false},
		{"12", "UNIMPLEMENTED", true},
		{"13", "INTERNAL", true},
		{"14", "UNAVAILABLE", true},
		{"15", "DATA_LOSS", true},
		{"16", "UNAUTHENTICATED", false},
	} {
		for _, onlyHeaders := range []bool{false, true} {
			name := tc.name
			if onlyHeaders {
				name += "/trailers-only"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
					selectMethod(r, method)
					grpcReply(w, tc.code, !onlyHeaders)
				}, grpcRequest(method))
				span := h.server(t)
				a := attrMap(span.Attributes)
				if a["rpc.response.status_code"] != tc.name {
					t.Fatalf("rpc.response.status_code = %v, want %s", a["rpc.response.status_code"], tc.name)
				}
				if tc.fail {
					if span.Status.Code != codes.Error || a["error.type"] != tc.name {
						t.Fatalf("status = %v, error.type = %v", span.Status, a["error.type"])
					}
				} else if span.Status.Code != codes.Unset || a["error.type"] != nil {
					t.Fatalf("status = %v, error.type = %v", span.Status, a["error.type"])
				}
				// the metric has the same code
				dur := h.metrics(t)["rpc.server.call.duration"].Data.(metricdata.Histogram[float64])
				if len(dur.DataPoints) != 1 {
					t.Fatalf("data points = %v", dur.DataPoints)
				}
				ma := attrSet(dur.DataPoints[0].Attributes)
				if ma["rpc.response.status_code"] != tc.name || (tc.fail && ma["error.type"] != tc.name) || (!tc.fail && ma["error.type"] != nil) {
					t.Fatalf("metric attributes = %v", ma)
				}
			})
		}
	}
}

func TestRPCWithoutAStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		handle http.HandlerFunc
		want   string
	}{
		// a response that was not completed: the server went away between the message and
		// the trailers (gRPC: UNKNOWN)
		{"no trailer", func(w http.ResponseWriter, r *http.Request) {
			selectMethod(r, method)
			w.Header().Set("Content-Type", "application/grpc")
			w.WriteHeader(200)
		}, "UNKNOWN"},
		// not served as gRPC at all (the App has no such route): HTTP 404 is UNIMPLEMENTED in
		// the mapping of the gRPC specification (doc/http-grpc-status-mapping.md)
		{"http 404", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) }, "UNIMPLEMENTED"},
		{"http 503", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }, "UNAVAILABLE"},
		{"http 400", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(400) }, "INTERNAL"},
		{"http 401", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }, "UNAUTHENTICATED"},
		{"http 403", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }, "PERMISSION_DENIED"},
		{"http 500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, "UNKNOWN"},
		{"garbage", func(w http.ResponseWriter, r *http.Request) {
			selectMethod(r, method)
			grpcReply(w, "banana", true)
		}, "UNKNOWN"},
		{"out of range", func(w http.ResponseWriter, r *http.Request) {
			selectMethod(r, method)
			grpcReply(w, "99", true)
		}, "UNKNOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			rpcServe(h, tc.handle, grpcRequest(method))
			a := attrMap(h.server(t).Attributes)
			if a["rpc.response.status_code"] != tc.want {
				t.Fatalf("rpc.response.status_code = %v, want %s", a["rpc.response.status_code"], tc.want)
			}
		})
	}
}

func TestRPCUnknownMethodIsOther(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rpcServe(h, func(w http.ResponseWriter, _ *http.Request) {
		// the route is not selected: grpcx answers UNIMPLEMENTED for a method it does not have
		grpcReply(w, "12", false)
	}, grpcRequest("/pkg.v1.Svc/Nope"))
	span := h.server(t)
	a := attrMap(span.Attributes)
	if a["rpc.method"] != "_OTHER" || a["rpc.method_original"] != "pkg.v1.Svc/Nope" {
		t.Fatalf("attributes = %v", a)
	}
	if span.Name != "grpc" {
		t.Fatalf("name = %q", span.Name)
	}
	// the metric does not take the unbounded name
	dur := h.metrics(t)["rpc.server.call.duration"].Data.(metricdata.Histogram[float64])
	if m := attrSet(dur.DataPoints[0].Attributes); m["rpc.method"] != "_OTHER" || m["rpc.method_original"] != nil {
		t.Fatalf("metric attributes = %v", m)
	}
}

func TestRPCPanic(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()
		rpcServe(h, func(_ http.ResponseWriter, r *http.Request) {
			selectMethod(r, method)
			panic("kaboom")
		}, grpcRequest(method))
	}()
	span := h.server(t)
	a := attrMap(span.Attributes)
	if span.Status.Code != codes.Error || a["rpc.response.status_code"] != "INTERNAL" || a["error.type"] == nil {
		t.Fatalf("status = %v, attributes = %v", span.Status, a)
	}
}

func TestRPCMetrics(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tel := telemetry.New(h.options()...)
	handler := tel.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selectMethod(r, method)
		grpcReply(w, "0", true)
	}))
	for range 3 {
		serve(handler, grpcRequest(method))
	}
	m := h.metrics(t)
	dur, ok := m["rpc.server.call.duration"]
	if !ok {
		t.Fatalf("metrics = %v", m)
	}
	if dur.Unit != "s" {
		t.Fatalf("unit = %q", dur.Unit)
	}
	hist := dur.Data.(metricdata.Histogram[float64])
	if len(hist.DataPoints) != 1 || hist.DataPoints[0].Count != 3 {
		t.Fatalf("data points = %+v", hist.DataPoints)
	}
	a := attrSet(hist.DataPoints[0].Attributes)
	want := map[string]any{"rpc.system.name": "grpc", "rpc.method": "pkg.v1.Svc/Do", "rpc.response.status_code": "OK"}
	if len(a) != len(want) {
		t.Fatalf("attributes = %v", a)
	}
	for k, v := range want {
		if a[k] != v {
			t.Errorf("attribute %s = %v, want %v", k, a[k], v)
		}
	}
	// it is not an HTTP request: no HTTP metrics
	for name := range m {
		if strings.HasPrefix(name, "http.") {
			t.Errorf("an HTTP metric %s for a gRPC call", name)
		}
	}
}

func TestRPCOperationSpansAndLogs(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
		obs := selectMethod(r, method)
		_, end := obs.Operation(r.Context(), fastapi.TelemetryOperationDependencies, "pkg.handler")
		end(nil)
		_, end = obs.Operation(r.Context(), fastapi.TelemetryOperationEndpoint, "pkg.handler")
		end(errors.New("db is down"))
		obs.Exception(r.Context(), errors.New("db is down"), []byte("stack"))
		grpcReply(w, "2", false)
	}, grpcRequest(method))

	server := h.server(t)
	var ops []tracetest.SpanStub
	for _, s := range h.finished() {
		if s.SpanKind.String() == "internal" {
			ops = append(ops, s)
		}
	}
	if len(ops) != 2 || ops[0].Name != "fastapi.dependencies" || ops[1].Name != "fastapi.endpoint" {
		t.Fatalf("spans = %v", spanNames(h.finished()))
	}
	for _, op := range ops {
		if op.Parent.SpanID() != server.SpanContext.SpanID() {
			t.Errorf("%s is not a child of the server span", op.Name)
		}
	}
	if ops[0].Status.Code != codes.Unset || ops[1].Status.Code != codes.Error {
		t.Errorf("statuses = %v, %v", ops[0].Status, ops[1].Status)
	}
	// the exception log says which method, not which HTTP route
	recs := h.logs.byEvent("rpc.server.call.exception")
	if len(recs) != 1 {
		t.Fatalf("%d exception logs", len(recs))
	}
	attrs := recordAttrs(recs[0])
	if attrs["rpc.method"] != "pkg.v1.Svc/Do" || attrs["http.route"] != nil || attrs["exception.message"] != "db is down" {
		t.Fatalf("attributes = %v", attrs)
	}
	if recs[0].Body().AsString() != "Unhandled exception in FastAPI gRPC call" {
		t.Fatalf("body = %v", recs[0].Body())
	}
}

func TestRPCValidationFailureLog(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
		obs := selectMethod(r, method)
		obs.ValidationFailed(r.Context(), fastapi.NewRequestValidationError(nil, nil))
		grpcReply(w, "3", false)
	}, grpcRequest(method))
	recs := h.logs.byEvent("fastapi.validation.failed")
	if len(recs) != 1 {
		t.Fatalf("%d logs", len(recs))
	}
	attrs := recordAttrs(recs[0])
	if attrs["rpc.method"] != "pkg.v1.Svc/Do" || attrs["http.route"] != nil || attrs["fastapi.validation.error_count"] != int64(0) {
		t.Fatalf("attributes = %v", attrs)
	}
}

// Only POST with a gRPC Content-Type is a gRPC call; what the Content-Type of gRPC-Web and the
// subtypes look like is one as well.
func TestRPCDetection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		method, ct string
		rpc        bool
	}{
		{"POST", "application/grpc", true},
		{"POST", "application/grpc+proto", true},
		{"POST", "application/grpc; charset=utf-8", true},
		{"POST", "Application/GRPC", true},
		{"POST", "application/grpc-web", true},
		{"POST", "application/grpc-web+proto", true},
		{"POST", "application/grpc-web-text", true},
		{"POST", "application/grpcfoo", false},
		{"POST", "application/json", false},
		{"POST", "", false},
		{"GET", "application/grpc", false},
	} {
		t.Run(tc.method+" "+tc.ct, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			req := httptest.NewRequest(tc.method, method, nil)
			if tc.ct != "" {
				req.Header.Set("Content-Type", tc.ct)
			}
			rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
				if tc.rpc {
					selectMethod(r, method)
					grpcReply(w, "0", true)
				}
			}, req)
			span := h.server(t)
			isRPC := attrMap(span.Attributes)["rpc.system.name"] == "grpc"
			if isRPC != tc.rpc {
				t.Fatalf("rpc = %v (span %q, %v)", isRPC, span.Name, attrMap(span.Attributes))
			}
			_, hasHTTP := h.metrics(t)["http.server.request.duration"]
			if hasHTTP == tc.rpc {
				t.Fatalf("http metric = %v for rpc = %v", hasHTTP, tc.rpc)
			}
		})
	}
}

func TestRPCExcludeAndOff(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
		if fastapi.RequestObserverFromContext(r.Context()) == nil {
			t.Error("an excluded request has no observer, so that a mounted App does not observe it")
		}
		grpcReply(w, "0", true)
	}, grpcRequest(method), telemetry.Exclude(func(r *http.Request) bool { return r.URL.Path == method }))
	if n := len(h.finished()); n != 0 {
		t.Fatalf("spans = %v", spanNames(h.finished()))
	}
	if len(h.metrics(t)) != 0 {
		t.Fatalf("metrics = %v", h.metrics(t))
	}

	h2 := newHarness(t)
	rpcServe(h2, func(w http.ResponseWriter, r *http.Request) {
		selectMethod(r, method)
		grpcReply(w, "0", true)
	}, grpcRequest(method), telemetry.Tracing(false))
	if len(h2.finished()) != 0 {
		t.Fatalf("spans = %v", spanNames(h2.finished()))
	}
	if _, ok := h2.metrics(t)["rpc.server.call.duration"]; !ok {
		t.Fatal("no metric with tracing off")
	}
}

// What a call carries that must stay out of the telemetry: the metadata (the authorization
// header and the others) and the messages.
func TestRPCDoesNotRecordMetadataOrMessages(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rpcServe(h, func(w http.ResponseWriter, r *http.Request) {
		obs := selectMethod(r, method)
		obs.Exception(r.Context(), errors.New("failed"), nil)
		grpcReply(w, "13", true)
	}, grpcRequest(method, "Authorization", "Bearer TOP-SECRET-TOKEN", "X-Api-Key", "TOP-SECRET-KEY", "Cookie", "sid=TOP-SECRET-COOKIE", "Grpc-Timeout", "5S"))
	var all []string
	for _, s := range h.finished() {
		for _, kv := range s.Attributes {
			all = append(all, string(kv.Key)+"="+kv.Value.String())
		}
		for _, e := range s.Events {
			for _, kv := range e.Attributes {
				all = append(all, string(kv.Key)+"="+kv.Value.String())
			}
		}
	}
	for _, r := range h.logs.all() {
		for k, v := range recordAttrs(r) {
			all = append(all, k+"=", toString(v))
		}
	}
	dur := h.metrics(t)["rpc.server.call.duration"].Data.(metricdata.Histogram[float64])
	for _, dp := range dur.DataPoints {
		for k, v := range attrSet(dp.Attributes) {
			all = append(all, k+"="+toString(v))
		}
	}
	if joined := strings.Join(all, "\n"); strings.Contains(joined, "SECRET") || strings.Contains(strings.ToLower(joined), "authorization") {
		t.Fatalf("the telemetry has data of the metadata:\n%s", joined)
	}
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
