package transport

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

var defaultCfg = Config{MaxRecvMsgSize: 4 << 20, MaxSendMsgSize: 1<<31 - 1}

// newReq builds an HTTP/2 gRPC request with the given frames as its body.
func newReq(path string, body []byte, hdr ...string) *http.Request {
	r := httptest.NewRequest("POST", path, bytes.NewReader(body))
	r.Proto, r.ProtoMajor, r.ProtoMinor = "HTTP/2.0", 2, 0
	r.Header.Set("Content-Type", "application/grpc")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Add(hdr[i], hdr[i+1])
	}
	return r
}

func msgFrame(t testing.TB, s string) []byte {
	t.Helper()
	b, err := proto.Marshal(wrapperspb.String(s))
	if err != nil {
		t.Fatal(err)
	}
	return frame(0, string(b))
}

func gz(t testing.TB, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

func gunzip(t testing.TB, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func accept(t *testing.T, r *http.Request) (*Call, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	c := Accept(rec, r, defaultCfg)
	if c == nil {
		t.Fatalf("Accept refused the request: %d %q", rec.Code, rec.Body.String())
	}
	t.Cleanup(c.Close)
	return c, rec
}

func trailer(rec *httptest.ResponseRecorder, k string) string {
	return rec.Result().Trailer.Get(k)
}

func TestUnaryRoundTrip(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/Method", msgFrame(t, "ping")))
	in := new(wrapperspb.StringValue)
	if err := c.Recv(in); err != nil || in.Value != "ping" {
		t.Fatalf("Recv = %q, %v", in.Value, err)
	}
	if err := c.Recv(in); err != io.EOF {
		t.Fatalf("second Recv = %v, want io.EOF", err)
	}
	if err := c.Send(wrapperspb.String("pong")); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))

	res := rec.Result()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/grpc" {
		t.Errorf("status %d, content-type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if got, want := rec.Body.Bytes(), msgFrame(t, "pong"); !bytes.Equal(got, want) {
		t.Errorf("body = %x, want %x", got, want)
	}
	if got := trailer(rec, "Grpc-Status"); got != "0" {
		t.Errorf("Grpc-Status = %q, want 0", got)
	}
	if got := res.Header.Values("Trailer"); len(got) != 3 {
		t.Errorf("declared trailers = %v", got)
	}
}

func TestContentTypeIsMirrored(t *testing.T) {
	t.Parallel()
	r := newReq("/svc/Method", nil)
	r.Header.Set("Content-Type", "application/grpc+proto")
	c, rec := accept(t, r)
	c.Finish(status.New(codes.OK, ""))
	if got := rec.Result().Header.Get("Content-Type"); got != "application/grpc+proto" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestTrailersOnly(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/Nope", nil))
	_ = c.SetTrailer(metadata.Pairs("x-extra", "1"))
	c.Finish(status.New(codes.Unimplemented, "unknown service svc"))

	res := rec.Result()
	if res.StatusCode != 200 {
		t.Errorf("HTTP status = %d", res.StatusCode)
	}
	if res.Header.Get("Grpc-Status") != "12" || res.Header.Get("Grpc-Message") != "unknown service svc" {
		t.Errorf("headers = %v", res.Header)
	}
	if res.Header.Get("X-Extra") != "1" {
		t.Errorf("the trailing metadata belongs to the Trailers-Only headers: %v", res.Header)
	}
	if len(res.Header.Values("Trailer")) != 0 || rec.Body.Len() != 0 || len(res.Trailer) != 0 {
		t.Errorf("a Trailers-Only response has no trailers and no body: %v %q %v", res.Header, rec.Body.String(), res.Trailer)
	}
}

func TestStatusMessageIsPercentEncoded(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/M", nil))
	c.Finish(status.New(codes.Unknown, "100%\n☺"))
	if got := rec.Result().Header.Get("Grpc-Message"); got != "100%25%0A%E2%98%BA" {
		t.Errorf("Grpc-Message = %q", got)
	}
}

func TestStatusDetails(t *testing.T) {
	t.Parallel()
	st, err := status.New(codes.InvalidArgument, "bad").WithDetails(wrapperspb.String("why"))
	if err != nil {
		t.Fatal(err)
	}
	c, rec := accept(t, newReq("/svc/M", nil))
	c.Finish(st)
	raw, err := DecodeBinHeader(rec.Result().Header.Get("Grpc-Status-Details-Bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("why")) {
		t.Errorf("details = %q", raw)
	}
}

func TestHeadersAndTrailers(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/M", nil))
	if err := c.SetHeader(metadata.Pairs("x-h1", "a")); err != nil {
		t.Fatal(err)
	}
	if err := c.SendHeader(metadata.Pairs("x-h2", "b")); err != nil {
		t.Fatal(err)
	}
	if err := c.SendHeader(nil); err == nil {
		t.Error("a second SendHeader must fail")
	}
	if err := c.SetHeader(metadata.Pairs("x-late", "c")); err == nil {
		t.Error("SetHeader after the headers were sent must fail")
	}
	if err := c.SetTrailer(metadata.Pairs("x-t-bin", "\x00\x01\xfe", "x-t", "v")); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))

	res := rec.Result()
	if res.Header.Get("X-H1") != "a" || res.Header.Get("X-H2") != "b" || res.Header.Get("X-Late") != "" {
		t.Errorf("headers = %v", res.Header)
	}
	if res.Trailer.Get("X-T-Bin") != "AAH+" || res.Trailer.Get("X-T") != "v" || res.Trailer.Get("Grpc-Status") != "0" {
		t.Errorf("trailers = %v", res.Trailer)
	}
	if err := c.SetTrailer(metadata.Pairs("x-after", "1")); err == nil {
		t.Error("SetTrailer after Finish must fail")
	}
}

func TestInvalidMetadataIsRefused(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, newReq("/svc/M", nil))
	err := c.SetHeader(metadata.MD{"Bad Key": {"v"}})
	if st, _ := status.FromError(err); st.Code() != codes.Internal {
		t.Errorf("err = %v", err)
	}
}

func TestFinishIsIdempotent(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/M", nil))
	c.Finish(status.New(codes.NotFound, "first"))
	c.Finish(status.New(codes.Internal, "second"))
	if got := rec.Result().Header.Get("Grpc-Status"); got != "5" {
		t.Errorf("Grpc-Status = %q", got)
	}
	if err := c.Send(wrapperspb.String("late")); err == nil {
		t.Error("Send after Finish must fail")
	}
}

func TestAcceptRejectsNonPOST(t *testing.T) {
	t.Parallel()
	r := newReq("/svc/M", nil)
	r.Method = "GET"
	rec := httptest.NewRecorder()
	if Accept(rec, r, defaultCfg) != nil {
		t.Fatal("GET accepted")
	}
	if rec.Code != 405 || rec.Header().Get("Allow") != "POST" || !strings.Contains(rec.Body.String(), `invalid gRPC request method "GET"`) {
		t.Errorf("got %d %v %q", rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestAcceptRequiresHTTP2(t *testing.T) {
	t.Parallel()
	r := newReq("/svc/M", nil)
	r.Proto, r.ProtoMajor, r.ProtoMinor = "HTTP/1.1", 1, 1
	rec := httptest.NewRecorder()
	if Accept(rec, r, defaultCfg) != nil {
		t.Fatal("HTTP/1.1 accepted")
	}
	if rec.Code != 505 || !strings.Contains(rec.Body.String(), "gRPC requires HTTP/2") {
		t.Errorf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestAcceptRefusesOtherContentSubtypes(t *testing.T) {
	t.Parallel()
	r := newReq("/svc/M", nil)
	r.Header.Set("Content-Type", "application/grpc+json")
	rec := httptest.NewRecorder()
	if Accept(rec, r, defaultCfg) != nil {
		t.Fatal("+json accepted")
	}
	if rec.Header().Get("Grpc-Status") != "12" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestTimeout(t *testing.T) {
	t.Parallel()
	t.Run("sets a deadline", func(t *testing.T) {
		t.Parallel()
		start := time.Now()
		c, _ := accept(t, newReq("/svc/M", nil, "Grpc-Timeout", "2S"))
		dl, ok := c.Context().Deadline()
		if !ok || dl.Before(start.Add(1500*time.Millisecond)) || dl.After(start.Add(3*time.Second)) {
			t.Errorf("deadline = %v (ok %v)", time.Until(dl), ok)
		}
	})
	t.Run("none without the header", func(t *testing.T) {
		t.Parallel()
		c, _ := accept(t, newReq("/svc/M", nil))
		if _, ok := c.Context().Deadline(); ok {
			t.Error("unexpected deadline")
		}
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		if Accept(rec, newReq("/svc/M", nil, "Grpc-Timeout", "10x"), defaultCfg) != nil {
			t.Fatal("accepted")
		}
		if rec.Header().Get("Grpc-Status") != "13" || !strings.Contains(rec.Header().Get("Grpc-Message"), "malformed grpc-timeout") {
			t.Errorf("headers = %v", rec.Header())
		}
	})
}

func TestContextCarriesTheCall(t *testing.T) {
	t.Parallel()
	r := newReq("/pkg.Svc/Method", nil, "X-Token", "abc")
	r.RemoteAddr = "192.0.2.7:4321"
	c, _ := accept(t, r)
	ctx := c.Context()
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok || md.Get("x-token")[0] != "abc" {
		t.Errorf("metadata = %v", md)
	}
	if p, ok := peer.FromContext(ctx); !ok || p.Addr.String() != "192.0.2.7:4321" {
		t.Errorf("peer = %v", p)
	}
	if m, ok := grpc.Method(ctx); !ok || m != "/pkg.Svc/Method" {
		t.Errorf("Method = %q, %v", m, ok)
	}
	ts := grpc.ServerTransportStreamFromContext(ctx)
	if ts == nil {
		t.Fatal("no ServerTransportStream")
	}
	if err := grpc.SetTrailer(ctx, metadata.Pairs("x-t", "1")); err != nil {
		t.Error(err)
	}
}

func TestContextEndsWithTheCall(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	c := Accept(rec, newReq("/svc/M", nil), defaultCfg)
	ctx := c.Context()
	c.Close()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("the context outlives the call")
	}
}

func TestCompressedRequestAndResponse(t *testing.T) {
	t.Parallel()
	msg, _ := proto.Marshal(wrapperspb.String(strings.Repeat("abc", 100)))
	body := frame(1, string(gz(t, msg)))
	c, rec := accept(t, newReq("/svc/M", body, "Grpc-Encoding", "gzip"))
	in := new(wrapperspb.StringValue)
	if err := c.Recv(in); err != nil || in.Value != strings.Repeat("abc", 100) {
		t.Fatalf("Recv = %q, %v", in.Value, err)
	}
	if err := c.Send(wrapperspb.String(strings.Repeat("xyz", 100))); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))
	res := rec.Result()
	if res.Header.Get("Grpc-Encoding") != "gzip" {
		t.Errorf("Grpc-Encoding = %q", res.Header.Get("Grpc-Encoding"))
	}
	b := rec.Body.Bytes()
	if b[0] != 1 {
		t.Fatalf("compressed flag = %d", b[0])
	}
	want, _ := proto.Marshal(wrapperspb.String(strings.Repeat("xyz", 100)))
	if got := gunzip(t, b[5:]); !bytes.Equal(got, want) {
		t.Errorf("response = %x", got)
	}
}

func TestIdentityEncodingIsAccepted(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/M", msgFrame(t, "x"), "Grpc-Encoding", "identity"))
	if err := c.Recv(new(wrapperspb.StringValue)); err != nil {
		t.Fatal(err)
	}
	c.Send(wrapperspb.String("y"))
	c.Finish(status.New(codes.OK, ""))
	if rec.Result().Header.Get("Grpc-Encoding") != "" || rec.Body.Bytes()[0] != 0 {
		t.Errorf("identity requests get uncompressed answers: %v", rec.Result().Header)
	}
}

func TestUnknownEncoding(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	if Accept(rec, newReq("/svc/M", nil, "Grpc-Encoding", "br"), defaultCfg) != nil {
		t.Fatal("accepted")
	}
	h := rec.Header()
	if h.Get("Grpc-Status") != "12" || h.Get("Grpc-Message") != `grpc: Decompressor is not installed for grpc-encoding "br"` || h.Get("Grpc-Accept-Encoding") != "gzip" {
		t.Errorf("headers = %v", h)
	}
}

func TestCompressedFlagWithoutEncoding(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, newReq("/svc/M", frame(1, "xx")))
	err := c.Recv(new(wrapperspb.StringValue))
	if st, _ := status.FromError(err); st.Code() != codes.Internal || st.Message() != "grpc: compressed flag set with identity or empty encoding" {
		t.Errorf("err = %v", err)
	}
}

func TestDecompressionBombIsLimited(t *testing.T) {
	t.Parallel()
	big := make([]byte, 1<<20)
	body := frame(1, string(gz(t, big)))
	rec := httptest.NewRecorder()
	c := Accept(rec, newReq("/svc/M", body, "Grpc-Encoding", "gzip"), Config{MaxRecvMsgSize: 2000, MaxSendMsgSize: 1 << 20})
	defer c.Close()
	err := c.Recv(new(wrapperspb.StringValue))
	st, _ := status.FromError(err)
	if st.Code() != codes.ResourceExhausted || !strings.HasPrefix(st.Message(), "grpc: message after decompression larger than max (") {
		t.Errorf("err = %v", err)
	}
}

func TestBadGzip(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, newReq("/svc/M", frame(1, "not gzip"), "Grpc-Encoding", "gzip"))
	st, _ := status.FromError(c.Recv(new(wrapperspb.StringValue)))
	if st.Code() != codes.Internal || !strings.HasPrefix(st.Message(), "grpc: failed to decompress the received message") {
		t.Errorf("status = %v", st)
	}
}

func TestRecvErrors(t *testing.T) {
	t.Parallel()
	t.Run("message over the limit", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		c := Accept(rec, newReq("/svc/M", msgFrame(t, strings.Repeat("a", 100))), Config{MaxRecvMsgSize: 10, MaxSendMsgSize: 100})
		defer c.Close()
		st, _ := status.FromError(c.Recv(new(wrapperspb.StringValue)))
		if st.Code() != codes.ResourceExhausted || !strings.HasPrefix(st.Message(), "grpc: received message larger than max (102 vs. 10)") {
			t.Errorf("status = %v", st)
		}
	})
	t.Run("cut in the middle of a message", func(t *testing.T) {
		t.Parallel()
		c, _ := accept(t, newReq("/svc/M", msgFrame(t, "hello")[:7]))
		st, _ := status.FromError(c.Recv(new(wrapperspb.StringValue)))
		if st.Code() != codes.Internal || st.Message() != "unexpected EOF" {
			t.Errorf("status = %v", st)
		}
	})
	t.Run("undecodable message", func(t *testing.T) {
		t.Parallel()
		c, _ := accept(t, newReq("/svc/M", frame(0, "\xff\xff\xff")))
		st, _ := status.FromError(c.Recv(new(wrapperspb.StringValue)))
		if st.Code() != codes.Internal || !strings.HasPrefix(st.Message(), "grpc: failed to unmarshal the received message: ") {
			t.Errorf("status = %v", st)
		}
	})
	t.Run("not a protobuf message", func(t *testing.T) {
		t.Parallel()
		c, _ := accept(t, newReq("/svc/M", msgFrame(t, "x")))
		st, _ := status.FromError(c.Recv(new(struct{})))
		if st.Code() != codes.Internal {
			t.Errorf("status = %v", st)
		}
	})
}

func TestSendOverTheLimit(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	c := Accept(rec, newReq("/svc/M", nil), Config{MaxRecvMsgSize: 100, MaxSendMsgSize: 10})
	defer c.Close()
	st, _ := status.FromError(c.Send(wrapperspb.String(strings.Repeat("a", 100))))
	if st.Code() != codes.ResourceExhausted || st.Message() != "trying to send message larger than max (102 vs. 10)" {
		t.Errorf("status = %v", st)
	}
	if rec.Body.Len() != 0 {
		t.Error("nothing may be written for a message that is too large")
	}
}

func TestSendRejectsNonProto(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, newReq("/svc/M", nil))
	st, _ := status.FromError(c.Send(struct{}{}))
	if st.Code() != codes.Internal {
		t.Errorf("status = %v", st)
	}
}

// Reading the body returns an error when the context ends: a handler that waits in Recv is woken up
// by the deadline or the cancellation, and the error is the status of the context.
func TestRecvWakesUpWithTheContext(t *testing.T) {
	t.Parallel()
	pr, pw := io.Pipe()
	defer pw.Close()
	r := httptest.NewRequest("POST", "/svc/M", pr)
	r.Proto, r.ProtoMajor = "HTTP/2.0", 2
	r.Header.Set("Content-Type", "application/grpc")
	r.Header.Set("Grpc-Timeout", "30m")
	rec := httptest.NewRecorder()
	c := Accept(rec, r, defaultCfg)
	defer c.Close()
	errc := make(chan error, 1)
	go func() { errc <- c.Recv(new(wrapperspb.StringValue)) }()
	select {
	case err := <-errc:
		if got := status.Code(err); got != codes.DeadlineExceeded {
			t.Errorf("err = %v (code %v), want DeadlineExceeded", err, got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Recv did not return after the deadline")
	}
}

func TestRecvAfterClientCancel(t *testing.T) {
	t.Parallel()
	pr, pw := io.Pipe()
	defer pw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("POST", "/svc/M", pr).WithContext(ctx)
	r.Proto, r.ProtoMajor = "HTTP/2.0", 2
	r.Header.Set("Content-Type", "application/grpc")
	rec := httptest.NewRecorder()
	c := Accept(rec, r, defaultCfg)
	defer c.Close()
	errc := make(chan error, 1)
	go func() { errc <- c.Recv(new(wrapperspb.StringValue)) }()
	cancel()
	select {
	case err := <-errc:
		if got := status.Code(err); got != codes.Canceled {
			t.Errorf("err = %v (code %v), want Canceled", err, got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Recv did not return after the cancellation")
	}
}
