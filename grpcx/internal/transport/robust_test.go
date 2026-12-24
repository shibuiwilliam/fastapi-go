package transport

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// gunzipLimited must cope with a limit of math.MaxInt (maxLen+1 overflows).
func TestGunzipLimitedWithMaxInt(t *testing.T) {
	t.Parallel()
	want := []byte(strings.Repeat("abc", 1000))
	got, err := gunzipLimited(nil, gz(t, want), math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("got %d bytes, want %d", len(got), len(want))
	}
}

func TestGunzipLimitedExactLimit(t *testing.T) {
	t.Parallel()
	data := make([]byte, 100)
	if _, err := gunzipLimited(nil, gz(t, data), 100); err != nil {
		t.Errorf("a message of exactly the limit: %v", err)
	}
	st, _ := status.FromError(func() error { _, err := gunzipLimited(nil, gz(t, data), 99); return err }())
	if st.Code() != codes.ResourceExhausted {
		t.Errorf("one over the limit: %v", st)
	}
}

func TestRecvWithMaxIntLimit(t *testing.T) {
	t.Parallel()
	msg, _ := protoMarshal(t, "hello")
	body := frame(1, string(gz(t, msg)))
	rec := httptest.NewRecorder()
	c := Accept(rec, newReq("/svc/M", body, "Grpc-Encoding", "gzip"), Config{MaxRecvMsgSize: math.MaxInt, MaxSendMsgSize: math.MaxInt})
	defer c.Close()
	in := new(wrapperspb.StringValue)
	if err := c.Recv(in); err != nil || in.Value != "hello" {
		t.Fatalf("Recv = %q, %v", in.Value, err)
	}
}

// The frame header holds the length in 32 bits: a longer message is refused whatever
// MaxSendMsgSize says.
func TestTooLargeToFrame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		n    int64
		max  int
		want bool
	}{
		{10, 100, false},
		{100, 100, false},
		{101, 100, true},
		{math.MaxUint32, math.MaxInt, false},
		{math.MaxUint32 + 1, math.MaxInt, true},
		{math.MaxUint32 + 1, math.MaxUint32, true},
		{math.MaxUint32, math.MaxUint32, false},
	}
	for _, tt := range tests {
		if got := tooLargeToSend(tt.n, tt.max); got != tt.want {
			t.Errorf("tooLargeToSend(%d, %d) = %v, want %v", tt.n, tt.max, got, tt.want)
		}
	}
}

func TestSendLimitMessage(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		n    int64
		max  int
		want string
	}{
		{math.MaxUint32 + 1, math.MaxInt, "grpc: message too large (4294967296 bytes)"},
		{101, 100, "trying to send message larger than max (101 vs. 100)"},
	} {
		st, _ := status.FromError(sendLimitError(tt.n, tt.max))
		if st.Code() != codes.ResourceExhausted || st.Message() != tt.want {
			t.Errorf("sendLimitError(%d, %d) = %v, want %q", tt.n, tt.max, st, tt.want)
		}
	}
}

func protoMarshal(t testing.TB, s string) ([]byte, error) {
	t.Helper()
	f := msgFrame(t, s)
	return f[headerLen:], nil
}

// h2cServer serves h with HTTP/2 prior knowledge on a free port and returns a client for it.
func h2cServer(t *testing.T, h http.Handler) (base string, client *http.Client) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var sp http.Protocols
	sp.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: h, Protocols: &sp}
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
		_ = srv.Close()
		<-done
	})
	return "http://" + lis.Addr().String(), &http.Client{Transport: tr}
}

// A client that does not read leaves a server stream blocked in Send (flow control). The
// deadline of grpc-timeout has to wake it up: the stream is reset and Send fails.
func TestSendIsWokenUpByTheDeadline(t *testing.T) {
	t.Parallel()
	type result struct {
		err     error
		elapsed time.Duration
		sent    int
	}
	results := make(chan result, 1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := Accept(w, r, defaultCfg)
		if c == nil {
			return
		}
		defer c.Close()
		c.FlushEachMessage(true)
		start := time.Now()
		big := wrapperspb.String(strings.Repeat("x", 1<<20))
		var res result
		for res.err == nil && time.Since(start) < 30*time.Second {
			if res.err = c.Send(big); res.err == nil {
				res.sent++
			}
		}
		res.elapsed = time.Since(start)
		c.Finish(status.Convert(res.err))
		results <- res
	})
	base, client := h2cServer(t, h)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // lets a stuck handler go, so that the test does not hang on it
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/svc/Stream", bytes.NewReader(msgFrame(t, "go")))
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Grpc-Timeout", "300m")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() // and the body is never read

	select {
	case res := <-results:
		if st, _ := status.FromError(res.err); st.Code() != codes.DeadlineExceeded {
			t.Errorf("Send after %d messages failed with %v, want DeadlineExceeded", res.sent, res.err)
		}
		if res.elapsed > 10*time.Second {
			t.Errorf("handler returned after %v", res.elapsed)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the handler is still blocked in Send long after the deadline")
	}
}

// A healthy stream is not touched by the write deadline: messages sent in time all arrive, and
// the status comes after them.
func TestWriteDeadlineDoesNotDisturbAHealthyStream(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := Accept(w, r, defaultCfg)
		if c == nil {
			return
		}
		defer c.Close()
		c.FlushEachMessage(true)
		for range 5 {
			if err := c.Send(wrapperspb.String("m")); err != nil {
				c.Finish(status.Convert(err))
				return
			}
		}
		c.Finish(status.New(codes.OK, ""))
	})
	base, client := h2cServer(t, h)
	req, _ := http.NewRequest("POST", base+"/svc/Stream", bytes.NewReader(msgFrame(t, "go")))
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Grpc-Timeout", "30S")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if want := 5 * len(msgFrame(t, "m")); len(b) != want {
		t.Errorf("body is %d bytes, want %d", len(b), want)
	}
	if resp.Trailer.Get("Grpc-Status") != "0" {
		t.Errorf("trailers = %v", resp.Trailer)
	}
}

// A request that is not served with HTTP/2 flushing (no http.Flusher) is a server error, as in
// grpc-go's NewServerHandlerTransport.
type noFlusher struct{ http.ResponseWriter }

func TestAcceptRequiresAFlusher(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	if c := Accept(noFlusher{rec}, newReq("/svc/M", nil), defaultCfg); c != nil {
		c.Close()
		t.Fatal("accepted a ResponseWriter that cannot flush")
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("HTTP status = %d, want 500", rec.Code)
	}
}

// selfSigned returns a TLS certificate for 127.0.0.1 and a pool that trusts it.
func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "grpcx test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}, pool
}

// Over TLS the connection is negotiated as h2 by ALPN, and the peer carries the TLS state
// (as in grpc-go's ServeHTTP).
func TestPeerOfTLS(t *testing.T) {
	t.Parallel()
	cert, pool := selfSigned(t)
	got := make(chan *peer.Peer, 1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := Accept(w, r, defaultCfg)
		if c == nil {
			return
		}
		defer c.Close()
		p, _ := peer.FromContext(c.Context())
		got <- p
		in := new(wrapperspb.StringValue)
		if err := c.Recv(in); err != nil {
			c.Finish(status.Convert(err))
			return
		}
		_ = c.Send(in)
		c.Finish(status.New(codes.OK, ""))
	})
	lis, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2"}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(lis)
	}()
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}, ForceAttemptHTTP2: true}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		_ = srv.Close()
		<-done
	})
	client := &http.Client{Transport: tr}

	req, _ := http.NewRequest("POST", "https://"+lis.Addr().String()+"/svc/M", bytes.NewReader(msgFrame(t, "hi")))
	req.Header.Set("Content-Type", "application/grpc")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.ProtoMajor != 2 || resp.TLS == nil || resp.TLS.NegotiatedProtocol != "h2" {
		t.Fatalf("not HTTP/2 over TLS: %s %+v", resp.Proto, resp.TLS)
	}
	if !bytes.Equal(b, msgFrame(t, "hi")) || resp.Trailer.Get("Grpc-Status") != "0" {
		t.Errorf("body %x, trailers %v", b, resp.Trailer)
	}
	p := <-got
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok {
		t.Fatalf("AuthInfo = %T, want credentials.TLSInfo", p.AuthInfo)
	}
	if ti.State.NegotiatedProtocol != "h2" || ti.AuthType() != "tls" {
		t.Errorf("TLS state: protocol %q, auth type %q", ti.State.NegotiatedProtocol, ti.AuthType())
	}
	if ti.SecurityLevel != credentials.PrivacyAndIntegrity {
		t.Errorf("security level = %v", ti.SecurityLevel)
	}
	if p.LocalAddr == nil || p.Addr == nil {
		t.Errorf("peer = %+v", p)
	}
}

// --- fuzz ---

func FuzzGunzipLimited(f *testing.F) {
	zw, _ := gzipAppend(nil, []byte("hello hello hello"))
	f.Add(zw, uint16(100))
	f.Add(zw, uint16(3))
	f.Add([]byte("not gzip"), uint16(10))
	f.Add([]byte{}, uint16(0))
	f.Fuzz(func(t *testing.T, in []byte, limit uint16) {
		out, err := gunzipLimited(nil, in, int(limit))
		if err == nil && len(out) > int(limit) {
			t.Fatalf("%d bytes passed a limit of %d", len(out), limit)
		}
		// With room to spare for the decompressed size, the same input must give the same answer
		// as an unlimited read.
		out2, err2 := gunzipLimited(out[:0:0], in, math.MaxInt)
		if err == nil && (err2 != nil || !bytes.Equal(out, out2)) {
			t.Fatalf("limit %d and no limit disagree: %v / %v", limit, err2, len(out2))
		}
	})
}

func FuzzMetadataFromRequest(f *testing.F) {
	f.Add("x-token", "abc")
	f.Add("x-data-bin", "aGVsbG8")
	f.Add("x-data-bin", "aGVsbG8=")
	f.Add("x-data-bin", "!!!")
	f.Add("grpc-timeout", "1S")
	f.Add("user-agent", "ua")
	f.Add("te", "trailers")
	f.Fuzz(func(t *testing.T, k, v string) {
		r := httptest.NewRequest("POST", "/svc/M", nil)
		r.Header[k] = []string{v} // a key that is not canonical, or not even a token, is fine for the map
		md, err := MetadataFromRequest(r)
		if err != nil {
			if md != nil {
				t.Fatal("an error with metadata")
			}
			return
		}
		for key := range md {
			if key != strings.ToLower(key) {
				t.Fatalf("key %q is not lower case", key)
			}
			if IsReserved(key) && key != "content-type" && key != "user-agent" && key != ":authority" {
				t.Fatalf("reserved key %q was passed on", key)
			}
		}
		// What AddMetadata writes can be read back as metadata (modulo the reserved keys).
		h := http.Header{}
		AddMetadata(h, md, "")
		for key := range h {
			if IsReserved(strings.ToLower(key)) {
				t.Fatalf("AddMetadata wrote the reserved key %q", key)
			}
		}
	})
}

func FuzzDecodeBinHeader(f *testing.F) {
	for _, s := range []string{"", "aGVsbG8", "aGVsbG8=", "aGVsbA==", "aGVsbA", "!!!", "=", "====", "YQ=a"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		b, err := DecodeBinHeader(s)
		if err != nil {
			return
		}
		// Whatever was accepted re-encodes to something that decodes to the same bytes.
		again, err := DecodeBinHeader(EncodeBinHeader(b))
		if err != nil || !bytes.Equal(again, b) {
			t.Fatalf("%q decoded to %x, which does not survive a round trip (%v)", s, b, err)
		}
	})
}
