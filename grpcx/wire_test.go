package grpcx_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/protobuf/proto"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// These tests speak HTTP/2 to the same-port transport themselves, to see what a gRPC client
// hides: the status codes of HTTP, the headers and trailers, and the framing
// (docs/design/grpc.md §9.9).

const (
	emptyCall = "/grpc.testing.TestService/EmptyCall"
	unaryCall = "/grpc.testing.TestService/UnaryCall"
)

func grpcFrame(t testing.TB, compressed bool, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if compressed {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		zw.Write(b)
		zw.Close()
		b = buf.Bytes()
	}
	f := make([]byte, 5, 5+len(b))
	if compressed {
		f[0] = 1
	}
	binary.BigEndian.PutUint32(f[1:], uint32(len(b)))
	return append(f, b...)
}

type wireResp struct {
	*http.Response
	body []byte
}

func (r wireResp) grpcStatus() string { // Trailers-Only puts it in the headers
	if s := r.Header.Get("Grpc-Status"); s != "" {
		return s
	}
	return r.Trailer.Get("Grpc-Status")
}

func (r wireResp) grpcMessage() string {
	m := r.Header.Get("Grpc-Message")
	if m == "" {
		m = r.Trailer.Get("Grpc-Message")
	}
	return transport.DecodeMessage(m)
}

func wirePost(t testing.TB, c *http.Client, base, path string, body []byte, hdr ...string) wireResp {
	t.Helper()
	req, err := http.NewRequest("POST", base+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Te", "trailers")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b := readAll(t, resp.Body) // the trailers are there after the body
	return wireResp{resp, b}
}

func wireServer(t *testing.T) (string, *http.Client) {
	t.Helper()
	leakCheck(t)
	app := hookApp(t, &hookServer{
		emptyCall: func(context.Context, *testpb.Empty) (*testpb.Empty, error) { return &testpb.Empty{}, nil },
		unaryCall: func(_ context.Context, in *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
			return &testpb.SimpleResponse{Payload: in.GetPayload()}, nil
		},
	})
	return rawServer(t, app)
}

func TestWireUnary(t *testing.T) {
	base, c := wireServer(t)
	r := wirePost(t, c, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}))
	if r.StatusCode != 200 || r.ProtoMajor != 2 {
		t.Fatalf("HTTP %d %s", r.StatusCode, r.Proto)
	}
	if r.Header.Get("Content-Type") != "application/grpc" {
		t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
	}
	if !bytes.Equal(r.body, []byte{0, 0, 0, 0, 0}) {
		t.Errorf("body = %x, want one empty message", r.body)
	}
	if r.Trailer.Get("Grpc-Status") != "0" {
		t.Errorf("trailers = %v", r.Trailer)
	}
}

func TestWireContentTypeIsMirrored(t *testing.T) {
	base, c := wireServer(t)
	r := wirePost(t, c, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}), "Content-Type", "application/grpc+proto")
	if got := r.Header.Get("Content-Type"); got != "application/grpc+proto" || r.grpcStatus() != "0" {
		t.Errorf("Content-Type %q, status %q", got, r.grpcStatus())
	}
}

func TestWireTrailersOnlyErrors(t *testing.T) {
	base, c := wireServer(t)
	tests := []struct {
		name, path, hdr string
		body            []byte
		code            codes.Code
		msg             string
	}{
		{"unknown service", "/foo.Bar/Baz", "", nil, codes.Unimplemented, "unknown service foo.Bar"},
		{"unknown method", "/grpc.testing.TestService/Nope", "", nil, codes.Unimplemented, "unknown method Nope for service grpc.testing.TestService"},
		{"no slash", "/justone", "", nil, codes.Unimplemented, `malformed method name: "/justone"`},
		{"the root path", "/", "", nil, codes.Unimplemented, `malformed method name: "/"`},
		{"zero messages for a unary call", emptyCall, "", nil, codes.Internal, "cardinality violation: received no request message from non-client-streaming RPC"},
		{"two messages for a unary call", emptyCall, "", append(grpcFrame(t, false, &testpb.Empty{}), grpcFrame(t, false, &testpb.Empty{})...), codes.Internal, "cardinality violation: received multiple request messages for non-client-streaming RPC"},
		{"a message that is cut", emptyCall, "", []byte{0, 0, 0, 0, 9, 1}, codes.Internal, "unexpected EOF"},
		{"a message that does not decode", unaryCall, "", append([]byte{0, 0, 0, 0, 3}, 0xff, 0xff, 0xff), codes.Internal, "grpc: failed to unmarshal the received message: "},
		{"malformed timeout", emptyCall, "10x", grpcFrame(t, false, &testpb.Empty{}), codes.Internal, "malformed grpc-timeout"},
		{"unknown encoding", emptyCall, "", grpcFrame(t, false, &testpb.Empty{}), codes.Unimplemented, `grpc: Decompressor is not installed for grpc-encoding "br"`},
		{"compressed flag without an encoding", emptyCall, "", []byte{1, 0, 0, 0, 0}, codes.Internal, "grpc: compressed flag set with identity or empty encoding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hdr []string
			switch tt.name {
			case "malformed timeout":
				hdr = []string{"Grpc-Timeout", tt.hdr}
			case "unknown encoding":
				hdr = []string{"Grpc-Encoding", "br"}
			}
			r := wirePost(t, c, base, tt.path, tt.body, hdr...)
			if r.StatusCode != 200 {
				t.Fatalf("HTTP status = %d, want 200 (gRPC errors are in the status)", r.StatusCode)
			}
			if got := r.grpcStatus(); got != itoa(int(tt.code)) {
				t.Errorf("Grpc-Status = %q, want %d", got, tt.code)
			}
			if got := r.grpcMessage(); !strings.HasPrefix(got, tt.msg) {
				t.Errorf("Grpc-Message = %q, want prefix %q", got, tt.msg)
			}
			if len(r.body) != 0 {
				t.Errorf("body = %x", r.body)
			}
		})
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestWireTrailersOnlyIsOneHeadersFrame(t *testing.T) {
	base, c := wireServer(t)
	r := wirePost(t, c, base, "/foo.Bar/Baz", nil)
	if r.Header.Get("Grpc-Status") != "12" {
		t.Errorf("Grpc-Status is not in the headers: %v %v", r.Header, r.Trailer)
	}
	if len(r.Trailer) != 0 {
		t.Errorf("a Trailers-Only response has no trailers: %v", r.Trailer)
	}
}

func TestWireMethodAndProtocol(t *testing.T) {
	base, c := wireServer(t)
	t.Run("GET is refused", func(t *testing.T) {
		req, _ := http.NewRequest("GET", base+emptyCall, nil)
		req.Header.Set("Content-Type", "application/grpc")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body := readAll(t, resp.Body)
		if resp.StatusCode != 405 || resp.Header.Get("Allow") != "POST" || !strings.Contains(string(body), `invalid gRPC request method "GET"`) {
			t.Errorf("%d %v %q", resp.StatusCode, resp.Header, body)
		}
	})
	t.Run("HTTP/1.1 is refused", func(t *testing.T) {
		req, _ := http.NewRequest("POST", base+emptyCall, bytes.NewReader(grpcFrame(t, false, &testpb.Empty{})))
		req.Header.Set("Content-Type", "application/grpc")
		resp, err := http1Client(t).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body := readAll(t, resp.Body)
		if resp.ProtoMajor != 1 || resp.StatusCode != 505 || !strings.Contains(string(body), "gRPC requires HTTP/2") {
			t.Errorf("%d %s %q", resp.StatusCode, resp.Proto, body)
		}
	})
	t.Run("another content type is REST", func(t *testing.T) {
		req, _ := http.NewRequest("POST", base+emptyCall, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body := readAll(t, resp.Body)
		if resp.StatusCode != 404 || !strings.Contains(string(body), "Not Found") {
			t.Errorf("%d %q", resp.StatusCode, body)
		}
	})
	t.Run("a content type that only starts like gRPC is REST", func(t *testing.T) {
		// application/grpc-web is gRPC-Web (web_test.go); these are neither
		for _, ct := range []string{"application/grpc-websocket", "application/grpc-webtext", "application/grpcweb"} {
			r := wirePost(t, c, base, emptyCall, nil, "Content-Type", ct)
			if r.StatusCode != 404 {
				t.Errorf("%s: %d", ct, r.StatusCode)
			}
		}
	})
	t.Run("an unsupported content-subtype", func(t *testing.T) {
		r := wirePost(t, c, base, emptyCall, nil, "Content-Type", "application/grpc+json")
		if r.grpcStatus() != "12" {
			t.Errorf("Grpc-Status = %q", r.grpcStatus())
		}
	})
}

func TestWireCompression(t *testing.T) {
	base, c := wireServer(t)
	payload := &testpb.Payload{Body: bytes.Repeat([]byte("abc"), 1000)}
	r := wirePost(t, c, base, unaryCall, grpcFrame(t, true, &testpb.SimpleRequest{Payload: payload}), "Grpc-Encoding", "gzip")
	if r.grpcStatus() != "0" {
		t.Fatalf("Grpc-Status = %q: %s", r.grpcStatus(), r.grpcMessage())
	}
	if r.Header.Get("Grpc-Encoding") != "gzip" || len(r.body) < 5 || r.body[0] != 1 {
		t.Fatalf("the reply is not compressed: Grpc-Encoding %q, %d bytes, flag %d", r.Header.Get("Grpc-Encoding"), len(r.body), r.body[0])
	}
	zr, err := gzip.NewReader(bytes.NewReader(r.body[5:]))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	var reply testpb.SimpleResponse
	if err := proto.Unmarshal(raw, &reply); err != nil || !proto.Equal(reply.GetPayload(), payload) {
		t.Errorf("reply = %v, %v", &reply, err)
	}
	if len(r.body) >= 3000 {
		t.Errorf("the reply of %d bytes is not smaller than its content", len(r.body))
	}
	// An uncompressed request gets an uncompressed reply, as in grpc-go.
	r = wirePost(t, c, base, unaryCall, grpcFrame(t, false, &testpb.SimpleRequest{Payload: payload}))
	if r.Header.Get("Grpc-Encoding") != "" || r.body[0] != 0 {
		t.Errorf("Grpc-Encoding %q, flag %d", r.Header.Get("Grpc-Encoding"), r.body[0])
	}
}

// A message that is small compressed and large when decompressed is held to the limit.
func TestWireDecompressionBomb(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{unaryCall: func(context.Context, *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
		return &testpb.SimpleResponse{}, nil
	}}, withMaxRecv(10_000))
	base, c := rawServer(t, app)
	bomb := &testpb.SimpleRequest{Payload: &testpb.Payload{Body: make([]byte, 5<<20)}}
	r := wirePost(t, c, base, unaryCall, grpcFrame(t, true, bomb), "Grpc-Encoding", "gzip")
	if r.grpcStatus() != "8" || !strings.HasPrefix(r.grpcMessage(), "grpc: message after decompression larger than max (") {
		t.Errorf("status %q %q", r.grpcStatus(), r.grpcMessage())
	}
}

func TestWireStatusMessageIsEncoded(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{emptyCall: func(context.Context, *testpb.Empty) (*testpb.Empty, error) {
		return nil, errWithMessage("100% ☺\n")
	}})
	base, c := rawServer(t, app)
	r := wirePost(t, c, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}))
	if got := r.Header.Get("Grpc-Message"); got != "100%25 %E2%98%BA%0A" {
		t.Errorf("Grpc-Message = %q", got)
	}
	if r.grpcStatus() != "2" {
		t.Errorf("Grpc-Status = %q", r.grpcStatus())
	}
}

// A handler that panics answers Internal, and the server goes on.
func TestWirePanic(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{emptyCall: func(context.Context, *testpb.Empty) (*testpb.Empty, error) { panic("boom") }})
	base, c := rawServer(t, app)
	for range 2 {
		r := wirePost(t, c, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}))
		if r.StatusCode != 200 || r.grpcStatus() != "13" || r.grpcMessage() != "Internal Server Error" {
			t.Errorf("HTTP %d, status %q %q", r.StatusCode, r.grpcStatus(), r.grpcMessage())
		}
	}
}

func TestWireDeadlineEndsTheHandler(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{emptyCall: func(ctx context.Context, _ *testpb.Empty) (*testpb.Empty, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	base, c := rawServer(t, app)
	r := wirePost(t, c, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}), "Grpc-Timeout", "50m")
	if r.grpcStatus() != "4" {
		t.Errorf("Grpc-Status = %q (%s), want 4 DeadlineExceeded", r.grpcStatus(), r.grpcMessage())
	}
}

func withMaxRecv(n int) grpcx.ServerOption { return grpcx.MaxRecvMsgSize(n) }

type errWithMessage string

func (e errWithMessage) Error() string { return string(e) }

// A panic of a method is reported to the reporter of the request (the server log of uvicorn, a
// failure in the tests of the framework), not only answered.
func TestWirePanicIsReported(t *testing.T) {
	leakCheck(t)
	app := hookApp(t, &hookServer{emptyCall: func(context.Context, *testpb.Empty) (*testpb.Empty, error) { panic("boom") }})
	reported := make(chan error, 1)
	ctx := srverr.WithReporter(context.Background(), func(err error) { reported <- err })
	base, c := rawServerCtx(ctx, t, app)
	wirePost(t, c, base, emptyCall, grpcFrame(t, false, &testpb.Empty{}))
	select {
	case err := <-reported:
		var pe *srverr.PanicError
		if !errors.As(err, &pe) || pe.Value != "boom" {
			t.Errorf("reported %v", err)
		}
	default:
		t.Error("the panic was not reported")
	}
}
