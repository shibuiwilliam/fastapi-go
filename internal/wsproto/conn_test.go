package wsproto

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// xorExt is a toy extension that uses RSV1 and XORs the payload with 0x5a.
type xorExt struct{}

func (xorExt) RSVMask() byte { return rsv1 }
func (xorExt) Decode(rsv byte, data []byte, maxSize int64) ([]byte, error) {
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ 0x5a
	}
	if maxSize >= 0 && int64(len(out)) > maxSize {
		return nil, ErrMessageTooBig
	}
	return out, nil
}
func (xorExt) Encode(op Opcode, data []byte) ([]byte, byte, error) {
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ 0x5a
	}
	return out, rsv1, nil
}

func TestEchoRoundTrip(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	go func() {
		for {
			typ, data, err := srv.ReadMessage(context.Background())
			if err != nil {
				return
			}
			if srv.WriteMessage(context.Background(), typ, data) != nil {
				return
			}
		}
	}()
	big := bytes.Repeat([]byte("0123456789abcdef"), 5000) // 80000 bytes -> 64-bit length form
	for _, tc := range []struct {
		typ  MessageType
		data []byte
	}{
		{MessageText, []byte("hello")},
		{MessageText, []byte("")},
		{MessageBinary, []byte{0, 1, 2, 0xff}},
		{MessageText, []byte("日本語 😀")},
		{MessageBinary, bytes.Repeat([]byte{7}, 125)},
		{MessageBinary, bytes.Repeat([]byte{7}, 126)},
		{MessageBinary, big},
	} {
		mustWrite(t, cli, tc.typ, tc.data)
		typ, data := mustRead(t, cli)
		if typ != tc.typ || !bytes.Equal(data, tc.data) {
			t.Fatalf("mismatch for %d bytes: typ=%v len=%d", len(tc.data), typ, len(data))
		}
	}
	if err := cli.Close(CloseNormal, "bye"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, _, err := cli.ReadMessage(context.Background())
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != CloseNormal {
		t.Fatalf("after close: %v", err)
	}
	_, _, err = srv.ReadMessage(context.Background())
	if !errors.As(err, &ce) || ce.Code != CloseNormal || ce.Reason != "bye" {
		t.Fatalf("server saw: %v", err)
	}
}

func TestWriteAfterClose(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	go srv.ReadMessage(context.Background())
	if err := cli.Close(CloseNormal, ""); err != nil {
		t.Fatal(err)
	}
	if err := cli.WriteMessage(context.Background(), MessageText, []byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v", err)
	}
	if err := cli.Close(CloseNormal, ""); err != nil {
		t.Fatalf("second Close must be a no-op: %v", err)
	}
}

func TestCloseValidatesCode(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	defer srv.CloseNow()
	defer cli.CloseNow()
	for _, code := range []int{0, 999, 1004, 1005, 1006, 1015, 2999, 5000} {
		if err := cli.Close(code, ""); !errors.Is(err, ErrInvalidCloseCode) {
			t.Errorf("code %d: %v", code, err)
		}
	}
	if err := cli.Close(CloseNormal, string(bytes.Repeat([]byte{'a'}, 124))); !errors.Is(err, ErrCloseReasonTooLong) {
		t.Errorf("long reason: %v", err)
	}
}

func TestPeerInitiatedCloseEchoed(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, Options{})
	go func() {
		b.Write(wire(true, 0, OpClose, closePayload(1001, "going"), true))
	}()
	// ReadMessage reports the close only after the echo was written, so
	// the peer must read it concurrently (net.Pipe is synchronous).
	echo := make(chan rawFrame, 1)
	go func() { f, _ := readRawErr(b); echo <- f }()
	_, _, err := srv.ReadMessage(context.Background())
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != 1001 || ce.Reason != "going" {
		t.Fatalf("got %v", err)
	}
	select {
	case f := <-echo:
		if f.op != OpClose || !bytes.Equal(f.payload, closePayload(1001, "going")) {
			t.Fatalf("echo must carry code and reason: %+v", f)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the echo was not written")
	}
	// Server closes the transport after echoing.
	b.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := b.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF, got %v", err)
	}
}

// TestCloseNowAfterReadErrorKeepsHandshake is the common handler shape:
// defer CloseNow, return when ReadMessage fails. The client must still see
// a complete close handshake (its Close observes the echoed status, not 1006).
func TestCloseNowAfterReadErrorKeepsHandshake(t *testing.T) {
	defer leakCheck(t)()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, Options{})
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			if _, _, err := c.ReadMessage(context.Background()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	for i := 0; i < 50; i++ {
		nc, br, resp := handshake(t, srv, "GET", goodHeaders())
		if resp.StatusCode != 101 {
			t.Fatalf("status %d", resp.StatusCode)
		}
		cli := NewConn(nc, br, RoleClient, Options{})
		if err := cli.Close(CloseNormal, "bye"); err != nil {
			t.Fatalf("iteration %d: Close: %v", i, err)
		}
		_, _, err := cli.ReadMessage(context.Background())
		var ce *CloseError
		if !errors.As(err, &ce) || ce.Code != CloseNormal || ce.Reason != "bye" || ce.Err != nil {
			t.Fatalf("iteration %d: client saw %v, want the echoed close frame", i, err)
		}
	}
}

func TestCloseNowAfterReadErrorKeepsHandshakePipe(t *testing.T) {
	defer leakCheck(t)()
	for i := 0; i < 50; i++ {
		srv, cli := pipePair(t, Options{}, Options{})
		go func() {
			defer srv.CloseNow()
			srv.ReadMessage(context.Background())
		}()
		if err := cli.Close(CloseNormal, "bye"); err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		_, _, err := cli.ReadMessage(context.Background())
		var ce *CloseError
		if !errors.As(err, &ce) || ce.Code != CloseNormal || ce.Reason != "bye" || ce.Err != nil {
			t.Fatalf("iteration %d: client saw %v", i, err)
		}
	}
}

func TestWriteWithDoneContextWritesNothingAndKeepsConn(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	defer srv.CloseNow()
	defer cli.CloseNow()

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel2()
	for i := 0; i < 20; i++ { // select between ready cases is random; try often
		if err := srv.WriteMessage(canceled, MessageText, []byte("x")); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled: %v", err)
		}
		if err := srv.WriteMessage(expired, MessageText, []byte("x")); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expired: %v", err)
		}
	}
	// Nothing was put on the wire, and the connection still works both ways.
	mustWrite(t, srv, MessageText, []byte("first"))
	if _, data := mustRead(t, cli); string(data) != "first" {
		t.Fatalf("client got %q", data)
	}
	mustWrite(t, cli, MessageText, []byte("back"))
	if _, data := mustRead(t, srv); string(data) != "back" {
		t.Fatalf("server got %q", data)
	}
}

func TestPingPong(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, Options{})
	defer srv.CloseNow()
	go srv.ReadMessage(context.Background())
	go b.Write(wire(true, 0, OpPing, []byte("Hello"), true))
	f := readRaw(t, b)
	if f.op != OpPong || string(f.payload) != "Hello" || !f.fin {
		t.Fatalf("got %+v", f)
	}
	b.Close()
}

func TestPingAPI(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	defer srv.CloseNow()
	defer cli.CloseNow()
	go srv.ReadMessage(context.Background())
	go cli.ReadMessage(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Ping(ctx, []byte("abc")); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := srv.Ping(ctx, bytes.Repeat([]byte{1}, 126)); !errors.Is(err, ErrControlTooLong) {
		t.Fatalf("long ping: %v", err)
	}
}

func TestConcurrentWriters(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	defer srv.CloseNow()
	defer cli.CloseNow()
	const writers, per = 8, 50
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < per; i++ {
				msg := []byte(fmt.Sprintf("%d-%d-%s", w, i, bytes.Repeat([]byte{'z'}, 100*i)))
				if err := srv.WriteMessage(context.Background(), MessageText, msg); err != nil {
					t.Errorf("write: %v", err)
					return
				}
			}
		}()
	}
	seen := map[string]bool{}
	for i := 0; i < writers*per; i++ {
		_, data := mustRead(t, cli)
		var w, n int
		if _, err := fmt.Sscanf(string(data), "%d-%d-", &w, &n); err != nil {
			t.Fatalf("garbled frame %q: %v", data[:min(len(data), 20)], err)
		}
		if len(data) < 100*n {
			t.Fatalf("short message")
		}
		seen[fmt.Sprint(w, "-", n)] = true
	}
	wg.Wait()
	if len(seen) != writers*per {
		t.Fatalf("got %d distinct messages", len(seen))
	}
}

func TestConnectionLostIs1006(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, Options{})
	b.Close()
	_, _, err := srv.ReadMessage(context.Background())
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != CloseAbnormal || ce.Err == nil {
		t.Fatalf("got %v", err)
	}
	if err := srv.WriteMessage(context.Background(), MessageText, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("write: %v", err)
	}
}

// protocolFailure sends raw bytes to a server Conn and checks that it reports
// the given local failure and sends a close frame with the same code.
func protocolFailure(t *testing.T, opts Options, raw []byte, want int) {
	t.Helper()
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, opts)
	go b.Write(raw)
	f := readRaw(t, b)
	if f.op != OpClose || len(f.payload) < 2 || int(f.payload[0])<<8|int(f.payload[1]) != want {
		t.Fatalf("close frame: %+v want code %d", f, want)
	}
	_, _, err := srv.ReadMessage(context.Background())
	if closeCode(err) != want {
		t.Fatalf("ReadMessage: %v want code %d", err, want)
	}
	var ce *CloseError
	if !errors.As(err, &ce) || !ce.Local {
		t.Fatalf("expected Local close error: %v", err)
	}
	b.Close()
}

func TestProtocolFailuresCloseWithCode(t *testing.T) {
	defer leakCheck(t)()
	protocolFailure(t, Options{}, wire(true, 0x40, OpText, []byte("x"), true), 1002)
	protocolFailure(t, Options{}, wire(true, 0, OpText, []byte("x"), false), 1002)
	protocolFailure(t, Options{}, wire(true, 0, OpText, []byte{0xff}, true), 1007)
	protocolFailure(t, Options{MaxMessageSize: 4}, wire(true, 0, OpBinary, []byte("12345"), true), 1009)
	protocolFailure(t, Options{}, wire(true, 0, OpPing, bytes.Repeat([]byte{1}, 126), true), 1002)
}

func TestFragmentedMessageDelivered(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, Options{})
	defer srv.CloseNow()
	go func() {
		b.Write(wire(false, 0, OpText, []byte("Hel"), true))
		b.Write(wire(true, 0, OpPing, []byte("p"), true))
		b.Write(wire(true, 0, OpContinuation, []byte("lo"), true))
	}()
	go func() {
		// Drain the pong.
		readRawErr(b)
	}()
	typ, data := mustRead(t, srv)
	if typ != MessageText || string(data) != "Hello" {
		t.Fatalf("got %v %q", typ, data)
	}
}

func TestExtensionHook(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{Extension: xorExt{}}, Options{Extension: xorExt{}})
	defer srv.CloseNow()
	defer cli.CloseNow()
	mustWrite(t, cli, MessageText, []byte("secret"))
	typ, data := mustRead(t, srv)
	if typ != MessageText || string(data) != "secret" {
		t.Fatalf("got %v %q", typ, data)
	}
}

func TestExtensionRSVOnWire(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, Options{Extension: xorExt{}})
	defer srv.CloseNow()
	go func() { srv.WriteMessage(context.Background(), MessageBinary, []byte{1, 2}) }()
	f := readRaw(t, b)
	if f.rsv != rsv1 || !bytes.Equal(f.payload, []byte{1 ^ 0x5a, 2 ^ 0x5a}) {
		t.Fatalf("got %+v", f)
	}
	b.Close()
}

func TestExtensionDecodeTooBig(t *testing.T) {
	defer leakCheck(t)()
	// Compressed size fits, decoded size does not.
	payload := []byte("12345")
	enc, _, _ := xorExt{}.Encode(OpBinary, payload)
	protocolFailure(t, Options{Extension: xorExt{}, MaxMessageSize: 5}, wire(true, rsv1, OpBinary, append(enc, enc...), true), 1009)
}

func TestExtensionTextValidatedAfterDecode(t *testing.T) {
	defer leakCheck(t)()
	enc, _, _ := xorExt{}.Encode(OpText, []byte{0xff})
	protocolFailure(t, Options{Extension: xorExt{}}, wire(true, rsv1, OpText, enc, true), 1007)
}

func TestClientRoleMasksFrames(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	cli := NewConn(a, nil, RoleClient, Options{})
	defer cli.CloseNow()
	go cli.WriteMessage(context.Background(), MessageText, []byte("Hello"))
	br := newBufReader(b)
	var h frameHeader
	if err := readHeader(br, &h); err != nil || !h.masked || h.length != 5 {
		t.Fatalf("header %+v %v", h, err)
	}
	p := make([]byte, 5)
	io.ReadFull(br, p)
	maskBytes(h.key, 0, p)
	if string(p) != "Hello" {
		t.Fatalf("got %q", p)
	}
	b.Close()
}

// Both sides closing at the same time over a synchronous pipe: the side whose
// transport is closed under its write (the reader of the peer's close frame ended the
// connection) is a connection that is already gone, so Close returns nil on both.
func TestCloseBothSidesAtOnce(t *testing.T) {
	defer leakCheck(t)()
	for range 200 {
		srv, cli := pipePair(t, Options{CloseTimeout: 5 * time.Second}, Options{CloseTimeout: 5 * time.Second})
		errs := make(chan error, 2)
		go func() { errs <- srv.Close(CloseNormal, "") }()
		go func() { errs <- cli.Close(CloseNormal, "") }()
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatalf("Close = %v", err)
			}
		}
	}
}

// A write that times out is still reported by Close.
func TestCloseReportsAWriteTimeout(t *testing.T) {
	defer leakCheck(t)()
	a, b := net.Pipe()
	defer b.Close()
	srv := NewConn(a, bufio.NewReader(a), RoleServer, Options{CloseTimeout: 50 * time.Millisecond})
	// Nobody reads b, so the close frame cannot be written.
	if err := srv.Close(CloseNormal, ""); err == nil {
		t.Fatal("Close = nil on a transport that cannot be written")
	}
}

// CloseContext sends the close frame even when ctx is already done; only the wait for the
// peer's answer is bounded by ctx.
func TestCloseContextSendsTheFrameWithADoneContext(t *testing.T) {
	defer leakCheck(t)()
	srv, cli := pipePair(t, Options{}, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := make(chan error, 1)
	go func() {
		_, _, err := cli.ReadMessage(context.Background())
		got <- err
	}()
	if err := srv.CloseContext(ctx, 1012, "restart"); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("CloseContext: %v, want nil or context.Canceled", err)
	}
	select {
	case err := <-got:
		var ce *CloseError
		if !errors.As(err, &ce) || ce.Code != 1012 || ce.Reason != "restart" {
			t.Fatalf("the peer saw %v, want a close frame 1012 \"restart\"", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the peer did not receive the close frame")
	}
}
