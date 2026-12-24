package transport

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// These tests are the gRPC-Web side of the transport (docs/design/grpc.md §9.16, PROTOCOL-WEB.md):
// the same frames as gRPC, the status in a trailer frame at the end of the body, base64 for the
// -text variants, HTTP/1.1 allowed.

func TestIsWebContentType(t *testing.T) {
	t.Parallel()
	for ct, want := range map[string]bool{
		"application/grpc-web":                 true,
		"application/grpc-web+proto":           true,
		"application/grpc-web-text":            true,
		"application/grpc-web-text+proto":      true,
		"Application/GRPC-Web-Text+Proto":      true,
		"application/grpc-web;charset=utf-8":   true,
		"application/grpc-web-text;x=y":        true,
		"application/grpc-web+json":            true, // a web type; Accept refuses the subtype
		"application/grpc":                     false,
		"application/grpc+proto":               false,
		"application/grpc-websocket":           false,
		"application/grpc-web-textual":         false,
		"application/grpc-webb":                false,
		"application/grpc-web-text-x":          false,
		"application/json":                     false,
		"":                                     false,
		"application/grpc-we":                  false,
		"text/application/grpc-web":            false,
		"application/grpc-web-text+proto+more": true,
	} {
		if got := IsWebContentType(ct); got != want {
			t.Errorf("IsWebContentType(%q) = %v, want %v", ct, got, want)
		}
	}
}

// webReq is a gRPC-Web request over HTTP/1.1.
func webReq(path, ct string, body []byte, hdr ...string) *http.Request {
	r := httptest.NewRequest("POST", path, bytes.NewReader(body))
	r.Header.Set("Content-Type", ct)
	r.Header.Set("X-Grpc-Web", "1")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Add(hdr[i], hdr[i+1])
	}
	return r
}

// readWebBody splits what a client receives into the message frames and the trailer frame.
func readWebBody(t testing.TB, body []byte) (msgs [][]byte, trailers map[string][]string) {
	t.Helper()
	for len(body) > 0 {
		if len(body) < 5 {
			t.Fatalf("truncated frame header: %x", body)
		}
		n := int(binary.BigEndian.Uint32(body[1:5]))
		if len(body) < 5+n {
			t.Fatalf("truncated frame: %x", body)
		}
		payload := body[5 : 5+n]
		switch body[0] {
		case 0:
			msgs = append(msgs, payload)
		case 0x80:
			if trailers != nil {
				t.Fatal("two trailer frames")
			}
			trailers = map[string][]string{}
			for _, line := range strings.Split(string(payload), "\r\n") {
				if line == "" {
					continue
				}
				k, v, ok := strings.Cut(line, ": ")
				if !ok {
					t.Fatalf("malformed trailer line %q", line)
				}
				trailers[k] = append(trailers[k], v)
			}
			if len(body) != 5+n {
				t.Fatalf("bytes after the trailer frame: %x", body[5+n:])
			}
		default:
			t.Fatalf("unexpected frame flag %x", body[0])
		}
		body = body[5+n:]
	}
	if trailers == nil {
		t.Fatal("no trailer frame")
	}
	return msgs, trailers
}

func TestWebAcceptsHTTP1(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, webReq("/svc/M", "application/grpc-web+proto", frame(0, "x")))
	if c.Method() != "/svc/M" {
		t.Errorf("method %q", c.Method())
	}
	// The same request as plain gRPC over HTTP/1.1 is refused.
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/svc/M", nil)
	r.Header.Set("Content-Type", "application/grpc")
	if Accept(rec, r, defaultCfg) != nil || rec.Code != http.StatusHTTPVersionNotSupported {
		t.Errorf("plain gRPC over HTTP/1.1: %d", rec.Code)
	}
}

func TestWebMethodMustBePost(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	r := webReq("/svc/M", "application/grpc-web", nil)
	r.Method = "GET"
	if Accept(rec, r, defaultCfg) != nil || rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
		t.Errorf("GET: %d %v", rec.Code, rec.Header())
	}
}

func TestWebUnaryBinary(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web+proto", frame(0, "req")))
	var in rawIn
	if err := c.RecvSingle(&in); err != nil || string(in.got) != "req" {
		t.Fatalf("RecvSingle = %q, %v", in.got, err)
	}
	if err := c.Send(rawOut{b: []byte("reply")}); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))

	res := rec.Result()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/grpc-web+proto" {
		t.Errorf("%d %v", res.StatusCode, res.Header)
	}
	if len(res.Header.Values("Trailer")) != 0 {
		t.Errorf("a gRPC-Web response declares no HTTP trailers: %v", res.Header.Values("Trailer"))
	}
	msgs, tr := readWebBody(t, rec.Body.Bytes())
	if len(msgs) != 1 || string(msgs[0]) != "reply" {
		t.Errorf("messages = %q", msgs)
	}
	if tr["grpc-status"][0] != "0" || len(tr["grpc-message"]) != 0 || len(tr) != 1 {
		t.Errorf("trailers = %v", tr)
	}
}

// The response's Content-Type is the request's.
func TestWebContentTypeIsMirrored(t *testing.T) {
	t.Parallel()
	for _, ct := range []string{"application/grpc-web", "application/grpc-web+proto", "application/grpc-web-text", "application/grpc-web-text+proto"} {
		body := frame(0, "")
		if strings.Contains(ct, "-text") {
			body = []byte(base64.StdEncoding.EncodeToString(body))
		}
		c, rec := accept(t, webReq("/svc/M", ct, body))
		c.Finish(status.New(codes.OK, ""))
		if got := rec.Result().Header.Get("Content-Type"); got != ct {
			t.Errorf("Content-Type %q, want %q", got, ct)
		}
	}
}

func TestWebStatusIsInTheTrailerFrame(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web", frame(0, "x")))
	c.Finish(status.New(codes.NotFound, "item 100% gone: é\n"))

	res := rec.Result()
	// Not Trailers-Only: the status is in the body, and the HTTP status is 200.
	if res.StatusCode != 200 || res.Header.Get("Grpc-Status") != "" {
		t.Errorf("%d %v", res.StatusCode, res.Header)
	}
	msgs, tr := readWebBody(t, rec.Body.Bytes())
	if len(msgs) != 0 {
		t.Errorf("messages = %q", msgs)
	}
	if tr["grpc-status"][0] != "5" {
		t.Errorf("grpc-status = %v", tr["grpc-status"])
	}
	if got := DecodeMessage(tr["grpc-message"][0]); got != "item 100% gone: é\n" {
		t.Errorf("grpc-message = %q (%q)", got, tr["grpc-message"][0])
	}
	if strings.ContainsAny(tr["grpc-message"][0], "\r\n") {
		t.Error("the message must be percent-encoded: a line break would end the trailer line")
	}
}

func TestWebStatusDetails(t *testing.T) {
	t.Parallel()
	st, err := status.New(codes.InvalidArgument, "bad").WithDetails(wrapperspb.String("d"))
	if err != nil {
		t.Skip("no details available:", err)
	}
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web", frame(0, "x")))
	c.Finish(st)
	_, tr := readWebBody(t, rec.Body.Bytes())
	b, err := DecodeBinHeader(tr["grpc-status-details-bin"][0])
	if err != nil || len(b) == 0 {
		t.Errorf("grpc-status-details-bin = %v, %v", tr["grpc-status-details-bin"], err)
	}
}

func TestWebMetadata(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web", frame(0, "x")))
	if err := c.SetHeader(metadata.Pairs("x-head", "h1", "bin-head-bin", "\x00\x01")); err != nil {
		t.Fatal(err)
	}
	if err := c.SetTrailer(metadata.Pairs("x-tail", "t1", "x-tail", "t2", "blob-bin", "\xff\x00")); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(rawOut{b: []byte("r")}); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))

	res := rec.Result()
	if res.Header.Get("X-Head") != "h1" || res.Header.Get("Bin-Head-Bin") != EncodeBinHeader([]byte{0, 1}) {
		t.Errorf("headers = %v", res.Header)
	}
	_, tr := readWebBody(t, rec.Body.Bytes())
	if got := tr["x-tail"]; len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Errorf("x-tail = %v", got)
	}
	if got := tr["blob-bin"]; len(got) != 1 || got[0] != EncodeBinHeader([]byte{0xff, 0}) {
		t.Errorf("blob-bin = %v", got)
	}
}

// The trailer frame is the place that a CR LF in a value could forge another line: what the
// application sets is checked, and a reserved key is dropped.
func TestWebTrailerFrameIsNotForgeable(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web", frame(0, "x")))
	if err := c.SetTrailer(metadata.Pairs("x-evil", "a\r\ngrpc-status: 0")); err == nil {
		t.Error("a value with CR LF was accepted")
	}
	if err := c.SetTrailer(metadata.Pairs("x-key\r\n", "v")); err == nil {
		t.Error("a key with CR LF was accepted")
	}
	// Reserved keys that are set directly on the map (not through SetTrailer) are dropped.
	c.trailer = metadata.Pairs("grpc-status", "0", "grpc-message", "forged", "content-type", "x", "x-ok", "1")
	c.Finish(status.New(codes.Internal, "real"))
	_, tr := readWebBody(t, rec.Body.Bytes())
	if tr["grpc-status"][0] != "13" || len(tr["grpc-status"]) != 1 || tr["grpc-message"][0] != "real" || len(tr["content-type"]) != 0 || tr["x-ok"][0] != "1" {
		t.Errorf("trailers = %v", tr)
	}
}

// What a hop-by-hop header of HTTP/1.1 carries is not metadata.
func TestWebHopByHopHeadersAreNotMetadata(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, webReq("/svc/M", "application/grpc-web", frame(0, "x"),
		"Connection", "keep-alive, X-Private", "Keep-Alive", "timeout=5", "X-Private", "secret",
		"Proxy-Connection", "keep-alive", "Proxy-Authorization", "Basic x", "Upgrade", "h2c",
		"Transfer-Encoding", "chunked", "Trailer", "X-T", "X-Visible", "yes", "X-User-Agent", "grpc-web-javascript/0.1"))
	md, _ := metadata.FromIncomingContext(c.Context())
	for _, k := range []string{"connection", "keep-alive", "x-private", "proxy-connection", "proxy-authorization", "upgrade", "transfer-encoding", "trailer"} {
		if _, ok := md[k]; ok {
			t.Errorf("metadata has the hop-by-hop header %q", k)
		}
	}
	if md.Get("x-visible")[0] != "yes" || md.Get("x-user-agent")[0] != "grpc-web-javascript/0.1" || md.Get("x-grpc-web")[0] != "1" {
		t.Errorf("metadata = %v", md)
	}
}

func TestWebTrailersOnlyIsAFrameToo(t *testing.T) {
	t.Parallel()
	// A request that is refused in Accept (a bad grpc-timeout) also gets the frame.
	rec := httptest.NewRecorder()
	if Accept(rec, webReq("/svc/M", "application/grpc-web", nil, "Grpc-Timeout", "bogus"), defaultCfg) != nil {
		t.Fatal("accepted a bad grpc-timeout")
	}
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/grpc-web" {
		t.Errorf("%d %v", rec.Code, rec.Header())
	}
	_, tr := readWebBody(t, rec.Body.Bytes())
	if tr["grpc-status"][0] != "13" || !strings.Contains(DecodeMessage(tr["grpc-message"][0]), "malformed grpc-timeout") {
		t.Errorf("trailers = %v", tr)
	}
}

func TestWebUnsupportedSubtype(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	if Accept(rec, webReq("/svc/M", "application/grpc-web+json", nil), defaultCfg) != nil {
		t.Fatal("accepted +json")
	}
	_, tr := readWebBody(t, rec.Body.Bytes())
	if tr["grpc-status"][0] != "12" || !strings.Contains(DecodeMessage(tr["grpc-message"][0]), `unsupported content-subtype "json"`) {
		t.Errorf("trailers = %v", tr)
	}
}

func TestWebText(t *testing.T) {
	t.Parallel()
	req := []byte(base64.StdEncoding.EncodeToString(frame(0, "request!")))
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web-text", req))
	var in rawIn
	if err := c.RecvSingle(&in); err != nil || string(in.got) != "request!" {
		t.Fatalf("RecvSingle = %q, %v", in.got, err)
	}
	if err := c.Send(rawOut{b: []byte("reply")}); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.Aborted, "nope"))

	// The whole body is one base64 text with padding at its end only.
	body := rec.Body.String()
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("the body is not base64: %v\n%q", err, body)
	}
	msgs, tr := readWebBody(t, raw)
	if len(msgs) != 1 || string(msgs[0]) != "reply" || tr["grpc-status"][0] != "10" {
		t.Errorf("messages %q, trailers %v", msgs, tr)
	}
}

// capture is a ResponseWriter that remembers every Write and Flush.
type capture struct {
	h      http.Header
	code   int
	writes [][]byte
	// flushes[i] is the number of writes before the i-th flush.
	flushes []int
}

func (c *capture) Header() http.Header {
	if c.h == nil {
		c.h = http.Header{}
	}
	return c.h
}
func (c *capture) WriteHeader(code int) { c.code = code }
func (c *capture) Write(p []byte) (int, error) {
	c.writes = append(c.writes, append([]byte(nil), p...))
	return len(p), nil
}
func (c *capture) Flush() { c.flushes = append(c.flushes, len(c.writes)) }

// Every flush of a text stream ends on a 4-character boundary (the bytes that did not fill a
// group are written with padding), so that the client can decode the message it was just
// flushed; the pieces together are padded segments that decode one after the other.
func TestWebTextFlushCompletesTheFrame(t *testing.T) {
	t.Parallel()
	cw := &capture{}
	req := webReq("/svc/M", "application/grpc-web-text+proto", []byte(base64.StdEncoding.EncodeToString(frame(0, "x"))))
	c := Accept(cw, req, defaultCfg)
	if c == nil {
		t.Fatal("refused")
	}
	defer c.Close()
	c.FlushEachMessage(true)
	var sent []byte
	for n := 0; n <= 12; n++ {
		msg := strings.Repeat("m", n)
		if err := c.Send(rawOut{b: []byte(msg)}); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, frame(0, msg)...)
		// what the client has after this flush
		var got []byte
		for _, w := range cw.writes[:cw.flushes[len(cw.flushes)-1]] {
			got = append(got, w...)
		}
		if len(got)%4 != 0 {
			t.Fatalf("n=%d: after the flush the client has %d characters", n, len(got))
		}

		dec, err := io.ReadAll(newBase64Reader(strings.NewReader(string(got))))
		if err != nil || !bytes.Equal(dec, sent) {
			t.Fatalf("n=%d: the client decodes %x (%v), want the frames sent so far %x", n, dec, err, sent)
		}
	}
	if len(cw.flushes) != 13 {
		t.Errorf("flushes = %v, want one per message", cw.flushes)
	}
	c.Finish(status.New(codes.OK, ""))
	var all []byte
	for _, w := range cw.writes {
		all = append(all, w...)
	}
	dec, err := io.ReadAll(newBase64Reader(strings.NewReader(string(all))))
	if err != nil {
		t.Fatal(err)
	}
	msgs, tr := readWebBody(t, dec)
	if len(msgs) != 13 || tr["grpc-status"][0] != "0" {
		t.Errorf("messages %d, trailers %v", len(msgs), tr)
	}
}

// A request in text form may arrive as several padded pieces (what a client that encodes every
// message on its own sends).
func TestWebTextRequestInPaddedPieces(t *testing.T) {
	t.Parallel()
	f1, f2 := frame(0, "one"), frame(0, "second")
	body := base64.StdEncoding.EncodeToString(f1) + base64.StdEncoding.EncodeToString(f2)
	c, _ := accept(t, webReq("/svc/M", "application/grpc-web-text", []byte(body)))
	var in rawIn
	for _, want := range []string{"one", "second"} {
		if err := c.Recv(&in); err != nil || string(in.got) != want {
			t.Fatalf("Recv = %q, %v, want %q", in.got, err, want)
		}
	}
	if err := c.Recv(&in); err != io.EOF {
		t.Errorf("Recv = %v, want io.EOF", err)
	}
}

func TestWebTextRequestIsMalformed(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"illegal character": "AAAA*AAA",
		"truncated quad":    base64.StdEncoding.EncodeToString(frame(0, "abc"))[:7],
		"cut message":       base64.StdEncoding.EncodeToString(frame(0, "abcdefgh"))[:12],
	} {
		c, _ := accept(t, webReq("/svc/M", "application/grpc-web-text", []byte(body)))
		var in rawIn
		err := c.Recv(&in)
		st, _ := status.FromError(err)
		if err == nil || err == io.EOF || st.Code() != codes.Internal {
			t.Errorf("%s: Recv = %v", name, err)
		}
	}
}

func TestWebGzipRequestAndResponse(t *testing.T) {
	t.Parallel()
	zframe := append([]byte{1, 0, 0, 0, byte(len(gz(t, []byte("zipped"))))}, gz(t, []byte("zipped"))...)
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web", zframe, "Grpc-Encoding", "gzip"))
	var in rawIn
	if err := c.RecvSingle(&in); err != nil || string(in.got) != "zipped" {
		t.Fatalf("RecvSingle = %q, %v", in.got, err)
	}
	if err := c.Send(rawOut{b: bytes.Repeat([]byte("z"), 100)}); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))
	if rec.Header().Get("Grpc-Encoding") != "gzip" {
		t.Errorf("headers %v", rec.Header())
	}
	body := rec.Body.Bytes()
	if body[0] != 1 {
		t.Fatalf("the reply is not compressed: %x", body[:5])
	}
}

// The limits are the same as the ones of gRPC.
func TestWebMessageLimits(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	c := Accept(rec, webReq("/svc/M", "application/grpc-web", frame(0, "0123456789")), Config{MaxRecvMsgSize: 4, MaxSendMsgSize: 4})
	defer c.Close()
	st, _ := status.FromError(c.RecvSingle(&rawIn{}))
	if st.Code() != codes.ResourceExhausted {
		t.Errorf("receive: %v", st)
	}
	st, _ = status.FromError(c.Send(rawOut{b: []byte("0123456789")}))
	if st.Code() != codes.ResourceExhausted {
		t.Errorf("send: %v", st)
	}
	// The text form is bounded by the same limit after decoding.
	rec = httptest.NewRecorder()
	big := []byte(base64.StdEncoding.EncodeToString(frame(0, strings.Repeat("a", 1000))))
	c2 := Accept(rec, webReq("/svc/M", "application/grpc-web-text", big), Config{MaxRecvMsgSize: 10, MaxSendMsgSize: 10})
	defer c2.Close()
	st, _ = status.FromError(c2.Recv(&rawIn{}))
	if st.Code() != codes.ResourceExhausted {
		t.Errorf("text receive: %v", st)
	}
}

// Without an http.Flusher (an HTTP/1.1 response behind a wrapper) a gRPC-Web call still works:
// there is nothing to flush.
func TestWebWithoutAFlusher(t *testing.T) {
	t.Parallel()
	type noFlush struct{ http.ResponseWriter }
	rec := httptest.NewRecorder()
	c := Accept(noFlush{rec}, webReq("/svc/M", "application/grpc-web", frame(0, "x")), defaultCfg)
	if c == nil {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body)
	}
	defer c.Close()
	c.FlushEachMessage(true)
	if err := c.Send(rawOut{b: []byte("a")}); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))
	msgs, _ := readWebBody(t, rec.Body.Bytes())
	if len(msgs) != 1 {
		t.Errorf("messages = %q", msgs)
	}
	// Plain gRPC still needs it.
	rec = httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/svc/M", nil)
	r.Proto, r.ProtoMajor = "HTTP/2.0", 2
	r.Header.Set("Content-Type", "application/grpc")
	if Accept(noFlush{rec}, r, defaultCfg) != nil || rec.Code != 500 {
		t.Errorf("plain gRPC without a Flusher: %d", rec.Code)
	}
}

// The status is also set as an HTTP trailer for what watches the response from outside
// (telemetry reads Grpc-Status there). The body is what a client reads.
func TestWebMirrorsTheStatusAsAnHTTPTrailer(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, webReq("/svc/M", "application/grpc-web", frame(0, "x")))
	c.Finish(status.New(codes.PermissionDenied, "no"))
	if got := rec.Header().Get(http.TrailerPrefix + "Grpc-Status"); got != "7" {
		t.Errorf("mirrored status = %q", got)
	}
}

// --- the base64 stream reader ---

func TestBase64StreamReader(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"empty", "", "", false},
		{"one quad", "YWJj", "abc", false},
		{"padded", "YWJjZA==", "abcd", false},
		{"two segments", "YQ==YWI=YWJj", "aabab" + "c", false},
		{"line breaks are ignored", "YW\r\nJj\n", "abc", false},
		{"illegal", "YW*j", "", true},
		{"padding in the middle of a quad", "Y=Jj", "", true},
		{"truncated", "YWJjZA", "", true},
		{"truncated 1", "YWJjZ", "", true},
		{"data after padding in the quad", "YQ=a", "", true},
	}
	for _, tc := range tests {
		for _, mode := range []string{"all", "onebyte", "half"} {
			var src io.Reader = strings.NewReader(tc.in)
			switch mode {
			case "onebyte":
				src = iotest.OneByteReader(src)
			case "half":
				src = iotest.HalfReader(src)
			}
			got, err := io.ReadAll(newBase64Reader(src))
			if tc.wantErr {
				if err == nil {
					t.Errorf("%s/%s: no error (got %q)", tc.name, mode, got)
				}
				continue
			}
			if err != nil || string(got) != tc.want {
				t.Errorf("%s/%s: got %q, %v, want %q", tc.name, mode, got, err, tc.want)
			}
		}
	}
}

// The reader passes on what it has decoded before it reads more: a stream that is waiting for
// the next piece is not made to wait for the one it already has.
func TestBase64StreamReaderDoesNotWaitForMore(t *testing.T) {
	t.Parallel()
	pr, pw := io.Pipe()
	r := newBase64Reader(pr)
	go func() {
		pw.Write([]byte("YWJj")) // "abc"; nothing more until the test says so
	}()
	buf := make([]byte, 16)
	n, err := r.Read(buf)
	if err != nil || string(buf[:n]) != "abc" {
		t.Fatalf("Read = %q, %v", buf[:n], err)
	}
	pw.CloseWithError(io.ErrClosedPipe)
	if _, err := r.Read(buf); err != io.ErrClosedPipe {
		t.Errorf("the error of the source is passed on: %v", err)
	}
}

// refDecode is the model: decode a quad at a time.
func refDecode(in []byte) ([]byte, bool) {
	var clean []byte
	for _, c := range in {
		if c != '\r' && c != '\n' {
			clean = append(clean, c)
		}
	}
	if len(clean)%4 != 0 {
		return nil, false
	}
	var out []byte
	for i := 0; i < len(clean); i += 4 {
		var d [3]byte
		n, err := base64.StdEncoding.Decode(d[:], clean[i:i+4])
		if err != nil {
			return nil, false
		}
		out = append(out, d[:n]...)
	}
	return out, true
}

func FuzzBase64Reader(f *testing.F) {
	f.Add([]byte("YWJj"), uint8(1))
	f.Add([]byte("YQ==YWI=YWJj"), uint8(3))
	f.Add([]byte("YW\r\nJj"), uint8(2))
	f.Add([]byte("Y=Jj"), uint8(5))
	f.Add([]byte("YWJjZA"), uint8(7))
	f.Add([]byte{0, 255, '=', '=', '=', '='}, uint8(4))
	f.Fuzz(func(t *testing.T, in []byte, step uint8) {
		// However the bytes arrive, the result is the model's.
		want, ok := refDecode(in)
		var src io.Reader = &stepReader{b: in, step: int(step%9) + 1}
		got, err := io.ReadAll(newBase64Reader(src))
		if ok != (err == nil) {
			t.Fatalf("in %q: model ok=%v, reader err=%v", in, ok, err)
		}
		if ok && !bytes.Equal(got, want) {
			t.Fatalf("in %q: got %q, want %q", in, got, want)
		}
	})
}

// stepReader returns at most step bytes at a time.
type stepReader struct {
	b    []byte
	step int
}

func (s *stepReader) Read(p []byte) (int, error) {
	if len(s.b) == 0 {
		return 0, io.EOF
	}
	n := min(len(p), s.step, len(s.b))
	copy(p, s.b[:n])
	s.b = s.b[n:]
	return n, nil
}
