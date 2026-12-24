package telemetry_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"iter"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// End to end: a gRPC call that grpcx serves on the same port as the REST routes, under the
// Instrumentation, spoken in HTTP/2 by hand (the telemetry package does not import grpc).

type e2eGetIn struct {
	ID int64 `pb:"1" ge:"1"`
}

type e2eItem struct {
	Name string `json:"name" pb:"1"`
}

type e2eCountIn struct {
	N int64 `pb:"1"`
}

type e2eCount struct {
	N int64 `json:"n" pb:"1"`
}

func e2eGet(_ context.Context, in e2eGetIn) (*e2eItem, error) {
	switch in.ID {
	case 404:
		return nil, &fastapi.HTTPException{StatusCode: 404, Detail: "no such item"}
	case 500:
		return nil, errors.New("database is down")
	case 666:
		panic("kaboom")
	}
	return &e2eItem{Name: "item"}, nil
}

func e2eCountItems(_ context.Context, in e2eCountIn) (iter.Seq2[*e2eCount, error], error) {
	return func(yield func(*e2eCount, error) bool) {
		for i := range in.N {
			if !yield(&e2eCount{N: i}, nil) {
				return
			}
		}
	}, nil
}

// e2eServer serves an App that has a REST route and the gRPC service e2e.v1.Svc, over h2c.
func e2eServer(t *testing.T, h *harness) (base string, client *http.Client) {
	t.Helper()
	app := h.app()
	fastapi.Get(app, "/hello", func(context.Context, struct{}) (string, error) { return "hello", nil }, fastapi.Name("hello"))
	svc := grpcx.NewService("e2e.v1.Svc")
	grpcx.Unary(svc, "Get", e2eGet)
	grpcx.ServerStream(svc, "Count", e2eCountItems)
	grpcx.Of(app).Mount(svc)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var sp http.Protocols
	sp.SetHTTP1(true)
	sp.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: app, Protocols: &sp}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(lis)
	}()
	var cp http.Protocols
	cp.SetUnencryptedHTTP2(true)
	tr := &http.Transport{Protocols: &cp}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			_ = srv.Close()
		}
		<-done
	})
	return "http://" + lis.Addr().String(), &http.Client{Transport: tr}
}

// grpcFrame is one message of a gRPC body: the compressed flag, the length and the message.
func grpcFrame(msg []byte) []byte {
	b := make([]byte, 5, 5+len(msg))
	binary.BigEndian.PutUint32(b[1:], uint32(len(msg)))
	return append(b, msg...)
}

// varintField is the message that has the varint n in its field 1.
func varintField(n int64) []byte {
	return append([]byte{0x08}, binary.AppendUvarint(nil, uint64(n))...)
}

// e2eCall makes a unary or server-streaming call and returns the status code (a header when the
// response is Trailers-Only, else the trailer) and the number of messages of the answer.
func e2eCall(t *testing.T, base string, client *http.Client, path string, body []byte, hdr ...string) (grpcStatus string, bodyLen int) {
	t.Helper()
	req, err := http.NewRequest("POST", base+path, bytes.NewReader(grpcFrame(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Te", "trailers")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if s := resp.Header.Get("Grpc-Status"); s != "" {
		return s, len(b)
	}
	return resp.Trailer.Get("Grpc-Status"), len(b)
}

func TestRPCEndToEnd(t *testing.T) {
	// Parallel, like every test that makes an SDK provider: the first one reads OTEL_SERVICE_NAME
	// for good (resource.Default), and TestAutoConfigureFromTheEnvironment needs to be before it.
	t.Parallel()
	h := newHarness(t)
	base, client := e2eServer(t, h)

	h.spans.Reset()

	t.Run("ok", func(t *testing.T) {
		if st, n := e2eCall(t, base, client, "/e2e.v1.Svc/Get", varintField(5)); st != "0" || n == 0 {
			t.Fatalf("status = %q, %d bytes", st, n)
		}
		server := h.server(t)
		if server.Name != "e2e.v1.Svc/Get" {
			t.Fatalf("name = %q", server.Name)
		}
		a := attrMap(server.Attributes)
		for k, v := range map[string]any{"rpc.system.name": "grpc", "rpc.method": "e2e.v1.Svc/Get", "rpc.response.status_code": "OK"} {
			if a[k] != v {
				t.Errorf("attribute %s = %v, want %v", k, a[k], v)
			}
		}
		if server.Status.Code != codes.Unset || a["error.type"] != nil {
			t.Errorf("status = %v, error.type = %v", server.Status, a["error.type"])
		}
		for k := range a {
			if strings.HasPrefix(k, "http.") || strings.HasPrefix(k, "url.") {
				t.Errorf("an HTTP attribute on a gRPC span: %s", k)
			}
		}
		// the operation spans of the method are below the server span, in order, and name the
		// handler
		var ops []tracetest.SpanStub
		for _, s := range h.finished() {
			if s.SpanKind.String() == "internal" {
				ops = append(ops, s)
			}
		}
		if got := spanNames(ops); len(got) != 3 || got[0] != "fastapi.dependencies" || got[1] != "fastapi.endpoint" || got[2] != "fastapi.serialization" {
			t.Fatalf("operation spans = %v", got)
		}
		for _, op := range ops {
			if op.Parent.SpanID() != server.SpanContext.SpanID() || op.Status.Code != codes.Unset {
				t.Errorf("%s: parent %v, status %v", op.Name, op.Parent.SpanID(), op.Status)
			}
			if fn := attrMap(op.Attributes)["code.function.name"]; fn == nil || !strings.Contains(fn.(string), "e2eGet") {
				t.Errorf("%s: code.function.name = %v", op.Name, fn)
			}
		}
		// the metric
		dur := h.metrics(t)["rpc.server.call.duration"].Data.(metricdata.Histogram[float64])
		if len(dur.DataPoints) != 1 || dur.DataPoints[0].Count != 1 {
			t.Fatalf("data points = %+v", dur.DataPoints)
		}
		if _, ok := h.metrics(t)["http.server.request.duration"]; ok {
			t.Error("an HTTP duration for a gRPC call")
		}
	})

	for _, tc := range []struct {
		name string
		path string
		body []byte
		grpc string // Grpc-Status
		code string
		fail bool
		op   string // the operation that fails ("" if none)
	}{
		{"http exception is NotFound", "/e2e.v1.Svc/Get", varintField(404), "5", "NOT_FOUND", false, ""},
		{"error is Unknown", "/e2e.v1.Svc/Get", varintField(500), "2", "UNKNOWN", true, "fastapi.endpoint"},
		{"panic is Internal", "/e2e.v1.Svc/Get", varintField(666), "13", "INTERNAL", true, "fastapi.endpoint"},
		{"invalid request", "/e2e.v1.Svc/Get", varintField(0), "3", "INVALID_ARGUMENT", false, ""},
		{"unknown method", "/e2e.v1.Svc/Nope", nil, "12", "UNIMPLEMENTED", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.spans.Reset()
			if st, _ := e2eCall(t, base, client, tc.path, tc.body); st != tc.grpc {
				t.Fatalf("Grpc-Status = %q, want %s", st, tc.grpc)
			}
			server := h.server(t)
			a := attrMap(server.Attributes)
			if a["rpc.response.status_code"] != tc.code {
				t.Fatalf("rpc.response.status_code = %v, want %s (%v)", a["rpc.response.status_code"], tc.code, a)
			}
			if tc.fail != (server.Status.Code == codes.Error) || tc.fail != (a["error.type"] == tc.code) {
				t.Errorf("status = %v, error.type = %v", server.Status, a["error.type"])
			}
			if tc.code == "UNIMPLEMENTED" {
				if a["rpc.method"] != "_OTHER" || a["rpc.method_original"] != "e2e.v1.Svc/Nope" {
					t.Errorf("attributes = %v", a)
				}
			}
			for _, s := range h.finished() {
				if s.Name == tc.op && s.Status.Code != codes.Error {
					t.Errorf("%s has the status %v", s.Name, s.Status)
				}
				if s.Name == "fastapi.endpoint" && tc.op == "" && s.Status.Code == codes.Error {
					t.Errorf("an answer made %s fail", s.Name)
				}
			}
		})
	}

	// what the logs have: the unhandled errors with the method, the validation failure
	// with the count
	exc := h.logs.byEvent("rpc.server.call.exception")
	if len(exc) != 2 { // the error and the panic; not the HTTPException, not the validation error
		t.Fatalf("%d exception logs", len(exc))
	}
	if a := recordAttrs(exc[0]); a["rpc.method"] != "e2e.v1.Svc/Get" || a["exception.message"] != "database is down" {
		t.Errorf("attributes = %v", a)
	}
	if a := recordAttrs(exc[1]); a["exception.stacktrace"] == nil {
		t.Errorf("attributes = %v", a)
	}
	val := h.logs.byEvent("fastapi.validation.failed")
	if len(val) != 1 || recordAttrs(val[0])["rpc.method"] != "e2e.v1.Svc/Get" || recordAttrs(val[0])["fastapi.validation.error_count"] != int64(1) {
		t.Fatalf("validation logs = %v", val)
	}

	t.Run("server stream", func(t *testing.T) {
		h.spans.Reset()
		if st, n := e2eCall(t, base, client, "/e2e.v1.Svc/Count", varintField(3)); st != "0" || n < 3*5 {
			t.Fatalf("status = %q, %d bytes", st, n)
		}
		server := h.server(t)
		if a := attrMap(server.Attributes); a["rpc.method"] != "e2e.v1.Svc/Count" || a["rpc.response.status_code"] != "OK" {
			t.Fatalf("attributes = %v", a)
		}
		var serialization int
		for _, s := range h.finished() {
			if s.Name == "fastapi.serialization" {
				serialization++
			}
		}
		if serialization != 1 {
			t.Fatalf("%d serialization spans for a stream, want one for the whole sequence", serialization)
		}
	})

	t.Run("the REST routes are still HTTP", func(t *testing.T) {
		h.spans.Reset()
		resp, err := client.Get(base + "/hello")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		span := h.server(t)
		if a := attrMap(span.Attributes); span.Name != "GET /hello" || a["http.route"] != "/hello" || a["rpc.system.name"] != nil {
			t.Fatalf("span = %q %v", span.Name, a)
		}
	})

	t.Run("metadata and messages are not recorded", func(t *testing.T) {
		h.spans.Reset()
		_, _ = e2eCall(t, base, client, "/e2e.v1.Svc/Get", varintField(500),
			"Authorization", "Bearer TOP-SECRET-TOKEN", "X-Api-Key", "TOP-SECRET-KEY", "Cookie", "sid=TOP-SECRET-COOKIE")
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
				all = append(all, k+"="+toString(v))
			}
		}
		if joined := strings.Join(all, "\n"); strings.Contains(joined, "SECRET") || strings.Contains(strings.ToLower(joined), "authorization") {
			t.Fatalf("the telemetry has data of the call:\n%s", joined)
		}
	})
}
