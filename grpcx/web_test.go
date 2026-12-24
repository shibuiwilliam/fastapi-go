package grpcx_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// These tests are a gRPC-Web client (PROTOCOL-WEB.md) against the same-port transport
// (docs/design/grpc.md §9.16): what a browser sends and reads, over HTTP/1.1 and HTTP/2.

// webClient makes gRPC-Web calls the way grpc-web's JavaScript client does.
type webClient struct {
	t    testing.TB
	base string
	c    *http.Client
	ct   string // application/grpc-web+proto, application/grpc-web-text+proto...
}

type webResult struct {
	*http.Response
	Msgs     [][]byte
	Trailers map[string][]string // the trailer frame, with lower case names
	Raw      []byte              // the body as it came
}

func (r webResult) Code() codes.Code {
	n, err := strconv.Atoi(first(r.Trailers["grpc-status"]))
	if err != nil {
		return codes.Code(1000)
	}
	return codes.Code(n)
}

func (r webResult) Message() string {
	return transport.DecodeMessage(first(r.Trailers["grpc-message"]))
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func (w webClient) text() bool { return strings.Contains(w.ct, "-text") }

func (w webClient) call(path string, req proto.Message, hdr ...string) webResult {
	w.t.Helper()
	b, err := proto.Marshal(req)
	if err != nil {
		w.t.Fatal(err)
	}
	body := make([]byte, 5, 5+len(b))
	binary.BigEndian.PutUint32(body[1:], uint32(len(b)))
	body = append(body, b...)
	return w.raw(path, body, hdr...)
}

func (w webClient) raw(path string, body []byte, hdr ...string) webResult {
	w.t.Helper()
	if w.text() {
		body = []byte(base64.StdEncoding.EncodeToString(body))
	}
	req, err := http.NewRequest("POST", w.base+path, bytes.NewReader(body))
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.ct)
	req.Header.Set("X-Grpc-Web", "1")
	req.Header.Set("X-User-Agent", "grpc-web-javascript/0.1")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := w.c.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw := readAll(w.t, resp.Body)
	res := webResult{Response: resp, Raw: raw}
	data := raw
	if w.text() {
		data = decodeWebText(w.t, raw)
	}
	for len(data) > 0 {
		if len(data) < 5 || len(data) < 5+int(binary.BigEndian.Uint32(data[1:5])) {
			w.t.Fatalf("truncated frame: %x", data)
		}
		n := int(binary.BigEndian.Uint32(data[1:5]))
		payload := data[5 : 5+n]
		switch data[0] {
		case 0:
			res.Msgs = append(res.Msgs, payload)
		case 0x80:
			if res.Trailers != nil || len(data) != 5+n {
				w.t.Fatalf("the trailer frame must be the last one, once: %x", data)
			}
			res.Trailers = map[string][]string{}
			for _, line := range strings.Split(string(payload), "\r\n") {
				if line == "" {
					continue
				}
				k, v, _ := strings.Cut(line, ": ")
				res.Trailers[k] = append(res.Trailers[k], v)
			}
		default:
			w.t.Fatalf("unexpected frame flag %x", data[0])
		}
		data = data[5+n:]
	}
	if res.Trailers == nil {
		w.t.Fatalf("no trailer frame in %x", data)
	}
	return res
}

// decodeWebText decodes a text body: the base64 pieces that the server writes (one after each
// flush, each with its own padding) follow one another.
func decodeWebText(t testing.TB, raw []byte) []byte {
	t.Helper()
	if len(raw)%4 != 0 {
		t.Fatalf("the body is not made of groups of 4 characters: %d bytes", len(raw))
	}
	var out []byte
	for i := 0; i < len(raw); i += 4 {
		dec, err := base64.StdEncoding.DecodeString(string(raw[i : i+4]))
		if err != nil {
			t.Fatalf("the body is not base64: %v\n%q", err, raw)
		}
		out = append(out, dec...)
	}
	return out
}

// webVariants is every content type of gRPC-Web over both HTTP versions.
func webVariants(t *testing.T, base string, h2 *http.Client, fn func(t *testing.T, w webClient)) {
	for _, ct := range []string{"application/grpc-web", "application/grpc-web+proto", "application/grpc-web-text", "application/grpc-web-text+proto"} {
		for _, hv := range []struct {
			name string
			c    *http.Client
		}{{"http1", http1Client(t)}, {"h2c", h2}} {
			t.Run(strings.TrimPrefix(ct, "application/grpc-web")+"/"+hv.name, func(t *testing.T) {
				fn(t, webClient{t: t, base: base, c: hv.c, ct: ct})
			})
		}
	}
}

func webApp(t testing.TB, opts ...grpcx.ServerOption) *fastapi.App {
	app := newApp(t, opts...)
	testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
	return app
}

func TestWebUnary(t *testing.T) {
	leakCheck(t)
	base, h2 := rawServer(t, webApp(t))
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call(unaryCall, &testpb.SimpleRequest{ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseSize: 7})
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != w.ct {
			t.Fatalf("HTTP %d, Content-Type %q", res.StatusCode, res.Header.Get("Content-Type"))
		}
		if res.Code() != codes.OK || len(res.Trailers) != 1 || len(res.Msgs) != 1 {
			t.Fatalf("code %v, trailers %v, %d messages", res.Code(), res.Trailers, len(res.Msgs))
		}
		var out testpb.SimpleResponse
		if err := proto.Unmarshal(res.Msgs[0], &out); err != nil || len(out.GetPayload().GetBody()) != 7 {
			t.Errorf("reply %v, %v", &out, err)
		}
	})
}

func TestWebServerStream(t *testing.T) {
	leakCheck(t)
	base, h2 := rawServer(t, webApp(t))
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call("/grpc.testing.TestService/StreamingOutputCall", &testpb.StreamingOutputCallRequest{
			ResponseType:       testpb.PayloadType_COMPRESSABLE,
			ResponseParameters: []*testpb.ResponseParameters{{Size: 1}, {Size: 2}, {Size: 3}, {Size: 0}, {Size: 1000}},
		})
		if res.Code() != codes.OK || len(res.Msgs) != 5 {
			t.Fatalf("code %v, %d messages", res.Code(), len(res.Msgs))
		}
		for i, want := range []int{1, 2, 3, 0, 1000} {
			var out testpb.StreamingOutputCallResponse
			if err := proto.Unmarshal(res.Msgs[i], &out); err != nil || len(out.GetPayload().GetBody()) != want {
				t.Errorf("message %d: %d bytes, %v; want %d", i, len(out.GetPayload().GetBody()), err, want)
			}
		}
	})
}

func TestWebErrors(t *testing.T) {
	leakCheck(t)
	base, h2 := rawServer(t, webApp(t))
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		// An error of the method: HTTP 200, the status in the trailer frame, no message.
		res := w.call(unaryCall, &testpb.SimpleRequest{ResponseStatus: &testpb.EchoStatus{Code: int32(codes.NotFound), Message: "no such item: 100% é"}})
		if res.StatusCode != 200 || res.Code() != codes.NotFound || res.Message() != "no such item: 100% é" || len(res.Msgs) != 0 {
			t.Errorf("HTTP %d, code %v, message %q, %d messages", res.StatusCode, res.Code(), res.Message(), len(res.Msgs))
		}
		if res.Header.Get("Grpc-Status") != "" {
			t.Error("the status is in the body, not in the headers")
		}
		// A method that does not exist.
		res = w.call("/grpc.testing.TestService/Nope", &testpb.Empty{})
		if res.Code() != codes.Unimplemented || !strings.Contains(res.Message(), "unknown method Nope") {
			t.Errorf("unknown method: %v %q", res.Code(), res.Message())
		}
		res = w.call("/nope.Service/Method", &testpb.Empty{})
		if res.Code() != codes.Unimplemented || !strings.Contains(res.Message(), "unknown service nope.Service") {
			t.Errorf("unknown service: %v %q", res.Code(), res.Message())
		}
		// A body that is not a message.
		res = w.raw(emptyCall, []byte{0, 0, 0, 0, 3, 0xff, 0xff, 0xff})
		if c := res.Code(); c != codes.Internal && c != codes.Unknown {
			t.Errorf("garbage: %v %q", c, res.Message())
		}
	})
}

func TestWebMetadata(t *testing.T) {
	leakCheck(t)
	base, h2 := rawServer(t, webApp(t))
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call(unaryCall, &testpb.SimpleRequest{ResponseSize: 1},
			"X-Grpc-Test-Echo-Initial", "head", "X-Grpc-Test-Echo-Trailing-Bin", base64.RawStdEncoding.EncodeToString([]byte{0xab, 0xcd}))
		if res.Header.Get("X-Grpc-Test-Echo-Initial") != "head" {
			t.Errorf("headers = %v", res.Header)
		}
		if got := first(res.Trailers["x-grpc-test-echo-trailing-bin"]); got != base64.RawStdEncoding.EncodeToString([]byte{0xab, 0xcd}) {
			t.Errorf("trailers = %v", res.Trailers)
		}
		if res.Code() != codes.OK {
			t.Errorf("code %v", res.Code())
		}
	})
}

func TestWebDeadline(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{unaryCall: func(ctx context.Context, _ *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	base, h2 := rawServer(t, app)
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call(unaryCall, &testpb.SimpleRequest{}, "Grpc-Timeout", "50m")
		if res.Code() != codes.DeadlineExceeded {
			t.Errorf("code %v (%q)", res.Code(), res.Message())
		}
	})
}

func TestWebPanic(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{unaryCall: func(context.Context, *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
		panic("boom")
	}})
	base, h2 := rawServer(t, app)
	w := webClient{t: t, base: base, c: h2, ct: "application/grpc-web+proto"}
	res := w.call(unaryCall, &testpb.SimpleRequest{})
	if res.Code() != codes.Internal || strings.Contains(res.Message(), "boom") {
		t.Errorf("code %v, message %q", res.Code(), res.Message())
	}
}

func TestWebMessageLimit(t *testing.T) {
	leakCheck(t)
	base, h2 := rawServer(t, webApp(t, grpcx.MaxRecvMsgSize(64)))
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call(unaryCall, &testpb.SimpleRequest{Payload: &testpb.Payload{Body: make([]byte, 1000)}})
		if res.Code() != codes.ResourceExhausted {
			t.Errorf("code %v (%q)", res.Code(), res.Message())
		}
	})
}

// A request that is not POST, or whose subtype is not proto, is answered the way gRPC does.
func TestWebRequestChecks(t *testing.T) {
	leakCheck(t)
	base, h2 := rawServer(t, webApp(t))
	w := webClient{t: t, base: base, c: h2, ct: "application/grpc-web+json"}
	res := w.call(emptyCall, &testpb.Empty{})
	if res.Code() != codes.Unimplemented || !strings.Contains(res.Message(), `unsupported content-subtype "json"`) {
		t.Errorf("+json: %v %q", res.Code(), res.Message())
	}
	req, _ := http.NewRequest("GET", base+emptyCall, nil)
	req.Header.Set("Content-Type", "application/grpc-web")
	resp, err := h2.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 405 || resp.Header.Get("Allow") != "POST" {
		t.Errorf("GET: %d %v", resp.StatusCode, resp.Header)
	}
}

// gRPC and gRPC-Web share the port and the services.
func TestWebAndGRPCOnOnePort(t *testing.T) {
	leakCheck(t)
	app := webApp(t)
	fastapi.Get(app, "/ping", func(context.Context, struct{}) (map[string]string, error) {
		return map[string]string{"pong": "yes"}, nil
	}, fastapi.Name("ping"))
	base, h2 := rawServer(t, app)
	res := webClient{t: t, base: base, c: h2, ct: "application/grpc-web"}.call(emptyCall, &testpb.Empty{})
	if res.Code() != codes.OK {
		t.Errorf("web: %v", res.Code())
	}
	gr := wirePost(t, h2, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}))
	if gr.grpcStatus() != "0" || gr.Header.Get("Content-Type") != "application/grpc" {
		t.Errorf("gRPC: %q %v", gr.grpcStatus(), gr.Header)
	}
	resp, err := h2.Get(base + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "pong") {
		t.Errorf("REST: %d %s", resp.StatusCode, body)
	}
	// The same over a gRPC client library: the web routes did not break it.
	conn := transports[0].dial(t, webApp(t))
	if _, err := testpb.NewTestServiceClient(conn).EmptyCall(context.Background(), &testpb.Empty{}); err != nil {
		t.Errorf("grpc-go client: %v", err)
	}
}

// With the option off, or without the same port, a gRPC-Web request is an ordinary HTTP request
// that no route serves.
func TestWebCanBeTurnedOff(t *testing.T) {
	leakCheck(t)
	for name, opts := range map[string][]grpcx.ServerOption{
		"GRPCWeb(false)":  {grpcx.GRPCWeb(false)},
		"SamePort(false)": {grpcx.SamePort(false)},
	} {
		t.Run(name, func(t *testing.T) {
			base, h2 := rawServer(t, webApp(t, opts...))
			req, _ := http.NewRequest("POST", base+emptyCall, bytes.NewReader([]byte{0, 0, 0, 0, 0}))
			req.Header.Set("Content-Type", "application/grpc-web+proto")
			resp, err := h2.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body := readAll(t, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 404 || !strings.Contains(string(body), "Not Found") {
				t.Errorf("%d %s", resp.StatusCode, body)
			}
		})
	}
	// gRPC itself is not affected by GRPCWeb(false).
	base, h2 := rawServer(t, webApp(t, grpcx.GRPCWeb(false)))
	if gr := wirePost(t, h2, base, emptyCall, grpcFrame(t, false, &testpb.Empty{})); gr.grpcStatus() != "0" {
		t.Errorf("gRPC: %q", gr.grpcStatus())
	}
}

// RequiresHTTP2 stays true for the same port: it is the gRPC that needs it, and gRPC-Web works
// either way.
func TestWebDoesNotChangeRequiresHTTP2(t *testing.T) {
	app := webApp(t)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	if !app.RequiresHTTP2() {
		t.Error("an App with gRPC requires HTTP/2")
	}
}

const corsOrigin = "https://app.example.org"

func corsOptions() []middleware.CORSOption {
	return []middleware.CORSOption{
		middleware.CORSAllowOrigins(corsOrigin),
		middleware.CORSAllowMethods("POST"),
		middleware.CORSAllowHeaders("content-type", "x-grpc-web", "x-user-agent", "grpc-timeout"),
		middleware.CORSExposeHeaders("grpc-status", "grpc-message", "grpc-status-details-bin"),
	}
}

// A browser sends a preflight request (OPTIONS, no Content-Type, so the REST side answers it:
// the CORS middleware of the App), then the POST (which gRPC-Web serves in front of the
// middleware: WebMiddleware applies CORS to it).
func TestWebCORS(t *testing.T) {
	leakCheck(t)
	app := webApp(t, grpcx.WebMiddleware(middleware.CORS(corsOptions()...)))
	app.AddMiddleware(middleware.CORS(corsOptions()...))
	base, h2 := rawServer(t, app)

	for _, c := range []*http.Client{http1Client(t), h2} {
		req, _ := http.NewRequest("OPTIONS", base+emptyCall, nil)
		req.Header.Set("Origin", corsOrigin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "content-type,x-grpc-web,x-user-agent,grpc-timeout")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		h := resp.Header
		if resp.StatusCode != 200 || h.Get("Access-Control-Allow-Origin") != corsOrigin ||
			!strings.Contains(h.Get("Access-Control-Allow-Methods"), "POST") ||
			!strings.Contains(strings.ToLower(h.Get("Access-Control-Allow-Headers")), "x-grpc-web") {
			t.Errorf("preflight: %d %v", resp.StatusCode, h)
		}

		w := webClient{t: t, base: base, c: c, ct: "application/grpc-web+proto"}
		res := w.call(emptyCall, &testpb.Empty{}, "Origin", corsOrigin)
		if res.Code() != codes.OK || res.Header.Get("Access-Control-Allow-Origin") != corsOrigin ||
			!strings.Contains(strings.ToLower(res.Header.Get("Access-Control-Expose-Headers")), "grpc-status") {
			t.Errorf("POST: %v %v", res.Code(), res.Header)
		}
		// A request from another origin gets no CORS headers (the browser refuses it).
		res = w.call(emptyCall, &testpb.Empty{}, "Origin", "https://evil.example.com")
		if res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("a foreign origin was allowed: %v", res.Header)
		}
	}
}

// What the middleware does to a gRPC request does not apply: it does not see one. It sees the
// gRPC-Web ones (a refusal of the middleware is a refusal of the call).
func TestWebMiddlewareSeesOnlyWebRequests(t *testing.T) {
	leakCheck(t)
	var saw []string
	mw := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			saw = append(saw, r.Header.Get("Content-Type"))
			if r.Header.Get("X-Deny") != "" {
				http.Error(w, "denied", http.StatusForbidden)
				return
			}
			w.Header().Set("X-Seen", "1")
			next.ServeHTTP(w, r)
		})
	}
	base, h2 := rawServer(t, webApp(t, grpcx.WebMiddleware(mw)))
	w := webClient{t: t, base: base, c: h2, ct: "application/grpc-web"}
	if res := w.call(emptyCall, &testpb.Empty{}); res.Code() != codes.OK || res.Header.Get("X-Seen") != "1" {
		t.Errorf("web: %v %v", res.Code(), res.Header)
	}
	if gr := wirePost(t, h2, base, emptyCall, grpcFrame(t, false, &testpb.Empty{})); gr.grpcStatus() != "0" || gr.Header.Get("X-Seen") != "" {
		t.Errorf("gRPC went through the web middleware: %q %v", gr.grpcStatus(), gr.Header)
	}
	req, _ := http.NewRequest("POST", base+emptyCall, bytes.NewReader([]byte{0, 0, 0, 0, 0}))
	req.Header.Set("Content-Type", "application/grpc-web")
	req.Header.Set("X-Deny", "1")
	resp, err := h2.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("a refusal of the middleware: %d", resp.StatusCode)
	}
	if len(saw) != 2 || saw[0] != "application/grpc-web" {
		t.Errorf("middleware saw %v", saw)
	}
}

func TestWebMiddlewareChecksItsArguments(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a nil middleware did not panic")
		}
	}()
	grpcx.WebMiddleware(nil)
}

// Over HTTP/1.1 a server-stream is delivered as it is produced, not at the end.
func TestWebServerStreamIsFlushed(t *testing.T) {
	leakCheck(t)
	release := make(chan struct{})
	app := hookApp(t, &hookServer{streamingOutputCall: func(_ *testpb.StreamingOutputCallRequest, s testpb.TestService_StreamingOutputCallServer) error {
		if err := s.Send(&testpb.StreamingOutputCallResponse{Payload: &testpb.Payload{Body: []byte("first")}}); err != nil {
			return err
		}
		select {
		case <-release:
		case <-s.Context().Done():
		case <-time.After(10 * time.Second):
		}
		return s.Send(&testpb.StreamingOutputCallResponse{Payload: &testpb.Payload{Body: []byte("second")}})
	}})
	base, _ := rawServer(t, app)
	b, _ := proto.Marshal(&testpb.StreamingOutputCallRequest{})
	body := append([]byte{0, 0, 0, 0, byte(len(b))}, b...)
	req, _ := http.NewRequest("POST", base+"/grpc.testing.TestService/StreamingOutputCall", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/grpc-web+proto")
	resp, err := http1Client(t).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	hdr := make([]byte, 5)
	if _, err := readFull(resp.Body, hdr); err != nil {
		t.Fatalf("the first message did not arrive before the second was produced: %v", err)
	}
	close(release)
	rest := readAll(t, resp.Body)
	if !bytes.Contains(rest, []byte("second")) || !bytes.Contains(rest, []byte("grpc-status: 0")) {
		t.Errorf("rest = %q", rest)
	}
}

func readFull(r interface{ Read([]byte) (int, error) }, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := r.Read(b[n:])
		n += m
		if err != nil && n < len(b) {
			return n, err // the data may come with the error that ends the body
		}
	}
	return n, nil
}

// An error after some messages: they are delivered, then the frame has the status.
func TestWebErrorAfterMessages(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{streamingOutputCall: func(_ *testpb.StreamingOutputCallRequest, s testpb.TestService_StreamingOutputCallServer) error {
		for range 2 {
			if err := s.Send(&testpb.StreamingOutputCallResponse{}); err != nil {
				return err
			}
		}
		return status.Error(codes.FailedPrecondition, "stopped")
	}})
	base, h2 := rawServer(t, app)
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call("/grpc.testing.TestService/StreamingOutputCall", &testpb.StreamingOutputCallRequest{})
		if len(res.Msgs) != 2 || res.Code() != codes.FailedPrecondition || res.Message() != "stopped" {
			t.Errorf("%d messages, %v %q", len(res.Msgs), res.Code(), res.Message())
		}
	})
}

// Code-first services are served over gRPC-Web too: validation, errors and streams.
func TestWebCodeFirst(t *testing.T) {
	base, h2 := rawServer(t, newCFWorld(t).app)
	webVariants(t, base, h2, func(t *testing.T, w webClient) {
		res := w.call("/cf.v1.Items/Get", wrapperspb.Int64(7))
		var item wrapperspb.StringValue
		if res.Code() != codes.OK || len(res.Msgs) != 1 || proto.Unmarshal(res.Msgs[0], &item) != nil || item.GetValue() != "item-7" {
			t.Errorf("Get: %v %q", res.Code(), item.GetValue())
		}
		if res = w.call("/cf.v1.Items/Get", wrapperspb.Int64(404)); res.Code() != codes.NotFound || res.Message() != "no such item" {
			t.Errorf("NotFound: %v %q", res.Code(), res.Message())
		}
		if res = w.call("/cf.v1.Items/Get", wrapperspb.Int64(0)); res.Code() != codes.InvalidArgument || !strings.Contains(res.Message(), "greater than or equal to 1") {
			t.Errorf("validation: %v %q", res.Code(), res.Message())
		}
		if res = w.call("/cf.v1.Items/Count", wrapperspb.Int64(5)); res.Code() != codes.OK || len(res.Msgs) != 5 {
			t.Errorf("Count: %v, %d messages", res.Code(), len(res.Msgs))
		}
	})
}

// Over HTTP/1.1 the response can not be written while the request is read, so a method that
// reads a stream is refused; over HTTP/2 a gRPC-Web request with one message still works.
func TestWebClientStreamingOverHTTP1(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{
		streamingInputCall: func(s testpb.TestService_StreamingInputCallServer) error {
			var n int32
			for {
				in, err := s.Recv()
				if err != nil {
					return s.SendAndClose(&testpb.StreamingInputCallResponse{AggregatedPayloadSize: n})
				}
				n += int32(len(in.GetPayload().GetBody()))
			}
		},
		fullDuplexCall: func(s testpb.TestService_FullDuplexCallServer) error { return nil },
	})
	base, h2 := rawServer(t, app)
	req := &testpb.StreamingInputCallRequest{Payload: &testpb.Payload{Body: []byte("abc")}}
	for _, m := range []string{"StreamingInputCall", "FullDuplexCall"} {
		path := "/grpc.testing.TestService/" + m
		for _, ct := range []string{"application/grpc-web+proto", "application/grpc-web-text"} {
			res := webClient{t: t, base: base, c: http1Client(t), ct: ct}.call(path, req)
			if res.Code() != codes.Unimplemented || !strings.Contains(res.Message(), "HTTP/1.1 serves only unary and server-streaming") || len(res.Msgs) != 0 {
				t.Errorf("%s %s over HTTP/1.1: %v %q", m, ct, res.Code(), res.Message())
			}
		}
	}
	res := webClient{t: t, base: base, c: h2, ct: "application/grpc-web+proto"}.call("/grpc.testing.TestService/StreamingInputCall", req)
	var out testpb.StreamingInputCallResponse
	if res.Code() != codes.OK || len(res.Msgs) != 1 || proto.Unmarshal(res.Msgs[0], &out) != nil || out.GetAggregatedPayloadSize() != 3 {
		t.Errorf("over HTTP/2: %v %q, %d messages", res.Code(), res.Message(), len(res.Msgs))
	}
}

// In the text variant a flush completes the frame that was just sent, whatever its length: the
// client decodes it before the server sends the next one.
func TestWebTextServerStreamIsFlushed(t *testing.T) {
	leakCheck(t)
	const n = 12
	ack := make(chan struct{})
	app := hookApp(t, &hookServer{streamingOutputCall: func(_ *testpb.StreamingOutputCallRequest, s testpb.TestService_StreamingOutputCallServer) error {
		for i := 1; i <= n; i++ {
			if err := s.Send(&testpb.StreamingOutputCallResponse{Payload: &testpb.Payload{Body: bytes.Repeat([]byte{'x'}, i)}}); err != nil {
				return err
			}
			select { // the next one only after the client has decoded this one
			case <-ack:
			case <-s.Context().Done():
				return s.Context().Err()
			case <-time.After(10 * time.Second):
				return status.Error(codes.DeadlineExceeded, "the client did not decode the frame")
			}
		}
		return nil
	}})
	base, _ := rawServer(t, app)
	b, _ := proto.Marshal(&testpb.StreamingOutputCallRequest{})
	body := base64.StdEncoding.EncodeToString(append([]byte{0, 0, 0, 0, byte(len(b))}, b...))
	req, _ := http.NewRequest("POST", base+"/grpc.testing.TestService/StreamingOutputCall", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/grpc-web-text+proto")
	resp, err := http1Client(t).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stop := time.AfterFunc(10*time.Second, func() { resp.Body.Close() })
	defer stop.Stop()

	var pending []byte // decoded bytes that are not a whole frame yet
	next := func() []byte {
		for {
			if len(pending) >= 5 {
				if l := 5 + int(binary.BigEndian.Uint32(pending[1:5])); len(pending) >= l {
					f := pending[:l]
					pending = pending[l:]
					return f
				}
			}
			var quad [4]byte
			if _, err := readFull(resp.Body, quad[:]); err != nil {
				t.Fatalf("waiting for the next group of characters (%d decoded bytes pending %q): %v", len(pending), pending, err)
			}
			dec, err := base64.StdEncoding.DecodeString(string(quad[:]))
			if err != nil {
				t.Fatalf("group %q: %v", quad, err)
			}
			pending = append(pending, dec...)
		}
	}
	for i := 1; i <= n; i++ {
		f := next()
		var out testpb.StreamingOutputCallResponse
		if f[0] != 0 || proto.Unmarshal(f[5:], &out) != nil || len(out.GetPayload().GetBody()) != i {
			t.Fatalf("frame %d: %x", i, f)
		}
		ack <- struct{}{}
	}
	if f := next(); f[0] != 0x80 || !strings.Contains(string(f[5:]), "grpc-status: 0") {
		t.Errorf("last frame: %q", f)
	}
}

// Over HTTP/1.1 a client that stops in the middle of the body does not hold the call past its
// grpc-timeout.
func TestWebTimeoutEndsAStalledHTTP1Body(t *testing.T) {
	leakCheck(t)
	base, _ := rawServer(t, webApp(t))
	conn, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	// 100 bytes announced, 3 sent
	fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: application/grpc-web\r\nGrpc-Timeout: 1S\r\nContent-Length: 100\r\n\r\n\x00\x00\x00", emptyCall)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no response: %v", err)
	}
	defer resp.Body.Close()
	took := time.Since(start)
	body := readAll(t, resp.Body)
	if took < 800*time.Millisecond || took > 4*time.Second {
		t.Errorf("answered after %v, want about 1s", took)
	}
	if !bytes.Contains(body, []byte("grpc-status: 4")) {
		t.Errorf("body = %q, want DeadlineExceeded (4)", body)
	}
}

// A grpc-timeout that the client chooses does not extend the ReadTimeout of the server: a
// client that stalls in the body is cut at the earlier of the two.
func TestWebTimeoutDoesNotExtendReadTimeout(t *testing.T) {
	leakCheck(t)
	app := webApp(t)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var p http.Protocols
	p.SetHTTP1(true)
	srv := &http.Server{Handler: app, Protocols: &p, ReadTimeout: time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(lis)
	}()
	t.Cleanup(func() {
		_ = srv.Close()
		<-done
	})
	conn, err := net.Dial("tcp", lis.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: application/grpc-web\r\nGrpc-Timeout: 1H\r\nContent-Length: 100\r\n\r\n\x00\x00\x00", emptyCall)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.Copy(io.Discard, conn) // a response, or the connection closed: either ends it
	if took := time.Since(start); took < 800*time.Millisecond || took > 4*time.Second {
		t.Errorf("the stalled request ended after %v, want about the ReadTimeout (1s), not the 1h of grpc-timeout", took)
	}
}
