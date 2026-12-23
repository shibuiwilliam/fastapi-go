package wsproto

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// hx decodes a hex string (spaces allowed).
func hx(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// negotiated runs the server negotiation and returns the extension and the
// response header.
func negotiated(t testing.TB, o DeflateOptions, offers ...string) (*deflateExt, string) {
	t.Helper()
	ext, hdr, err := DeflateNegotiator(o)(offers)
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if ext == nil {
		if hdr != "" {
			t.Fatalf("declined but header %q", hdr)
		}
		return nil, ""
	}
	return ext.(*deflateExt), hdr
}

// clientExt builds the client side extension from a server response header,
// mirroring what a client does after the handshake.
func clientExt(t testing.TB, hdr string, o DeflateOptions) *deflateExt {
	t.Helper()
	var p deflateParams
	p.level = o.Level
	for i, part := range strings.Split(hdr, ";") {
		part = strings.TrimSpace(part)
		switch {
		case i == 0 && part == "permessage-deflate":
		case part == "server_no_context_takeover":
			p.recvNoTakeover = true
		case part == "client_no_context_takeover":
			p.sendNoTakeover = true
		case strings.HasPrefix(part, "server_max_window_bits="):
		default:
			t.Fatalf("unexpected response part %q in %q", part, hdr)
		}
	}
	return newDeflateExt(p)
}

func TestDeflateRFC7692Decode(t *testing.T) {
	t.Parallel()
	// Vectors from RFC 7692 section 7.2.3 (checked against zlib).
	tests := []struct {
		name string
		msgs []string // hex payloads, decoded in order by one extension
		want []string
	}{
		{"stored block", []string{"00 05 00 fa ff 48 65 6c 6c 6f 00"}, []string{"Hello"}},
		{"lz77", []string{"f2 48 cd c9 c9 07 00"}, []string{"Hello"}},
		{"sliding window", []string{"f2 48 cd c9 c9 07 00", "f2 00 11 00 00"}, []string{"Hello", "Hello"}},
		{"bfinal", []string{"f3 48 cd c9 c9 07 00 00"}, []string{"Hello"}},
		{"bfinal then window", []string{"f3 48 cd c9 c9 07 00 00", "f2 00 11 00 00"}, []string{"Hello", "Hello"}},
		{"empty", []string{"00"}, []string{""}},
		{"two blocks", []string{"f2 48 05 00 00 00 ff ff ca c9 c9 07 00"}, []string{"Hello"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ext := newDeflateExt(deflateParams{})
			defer ext.Close()
			for i, m := range tc.msgs {
				got, err := ext.Decode(rsv1, hx(t, m), -1)
				if err != nil {
					t.Fatalf("msg %d: %v", i, err)
				}
				if string(got) != tc.want[i] {
					t.Fatalf("msg %d: got %q want %q", i, got, tc.want[i])
				}
			}
		})
	}
}

func TestDeflateNoTakeoverRejectsWindowReference(t *testing.T) {
	t.Parallel()
	// With context takeover off on the receiving side the second message
	// cannot reference the first one.
	ext := newDeflateExt(deflateParams{recvNoTakeover: true})
	defer ext.Close()
	if got, err := ext.Decode(rsv1, hx(t, "f2 48 cd c9 c9 07 00"), -1); err != nil || string(got) != "Hello" {
		t.Fatalf("first: %q %v", got, err)
	}
	if got, err := ext.Decode(rsv1, hx(t, "f2 00 11 00 00"), -1); err == nil {
		t.Fatalf("window reference accepted without context: %q", got)
	}
}

func TestDeflateEncodeKnownVectors(t *testing.T) {
	t.Parallel()
	ext := newDeflateExt(deflateParams{level: flate.BestCompression})
	defer ext.Close()
	// The first message matches the RFC vector byte for byte. Go encodes the
	// repeat of the second message with a different (equally valid) match
	// than the RFC example, so check that it is shorter and decodes.
	dec := newDeflateExt(deflateParams{})
	defer dec.Close()
	var first int
	for i := range 2 {
		got, rsv, err := ext.Encode(OpText, []byte("Hello"))
		if err != nil || rsv != rsv1 {
			t.Fatalf("rsv=%#x err=%v", rsv, err)
		}
		if i == 0 {
			first = len(got)
			if hex.EncodeToString(got) != "f248cdc9c90700" {
				t.Fatalf("got %x", got)
			}
		} else if len(got) >= first {
			t.Fatalf("repeat not compressed against the window: %x", got)
		}
		out, err := dec.Decode(rsv1, append([]byte(nil), got...), -1)
		if err != nil || string(out) != "Hello" {
			t.Fatalf("msg %d: %q %v", i, out, err)
		}
	}
	ext2 := newDeflateExt(deflateParams{sendNoTakeover: true})
	defer ext2.Close()
	for range 2 {
		got, _, _ := ext2.Encode(OpBinary, []byte("Hello"))
		if hex.EncodeToString(got) != "f248cdc9c90700" {
			t.Fatalf("no takeover: got %x", got)
		}
	}
	got, rsv, _ := ext2.Encode(OpText, nil)
	if rsv != rsv1 || hex.EncodeToString(got) != "00" {
		t.Fatalf("empty message: rsv=%#x %x", rsv, got)
	}
}

func TestDeflateNegotiate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		o      DeflateOptions
		offers []string
		want   string // "" = declined
		maxLen int    // expected sendMaxLen
	}{
		{name: "plain", offers: []string{"permessage-deflate"}, want: "permessage-deflate"},
		{name: "case", offers: []string{"Permessage-Deflate"}, want: "permessage-deflate"},
		{name: "client bits no value", offers: []string{"permessage-deflate; client_max_window_bits"}, want: "permessage-deflate"},
		{name: "client bits value", offers: []string{"permessage-deflate; client_max_window_bits=10"}, want: "permessage-deflate"},
		{name: "client bits 8", offers: []string{"permessage-deflate; client_max_window_bits=8"}, want: "permessage-deflate"},
		{name: "server nct", offers: []string{"permessage-deflate; server_no_context_takeover"},
			want: "permessage-deflate; server_no_context_takeover"},
		{name: "client nct", offers: []string{"permessage-deflate; client_no_context_takeover"},
			want: "permessage-deflate; client_no_context_takeover"},
		{name: "both nct", offers: []string{"permessage-deflate; client_no_context_takeover; server_no_context_takeover"},
			want: "permessage-deflate; server_no_context_takeover; client_no_context_takeover"},
		{name: "server bits 15", offers: []string{"permessage-deflate; server_max_window_bits=15"}, want: "permessage-deflate"},
		{name: "server bits 10", offers: []string{"permessage-deflate; server_max_window_bits=10"},
			want: "permessage-deflate; server_no_context_takeover; server_max_window_bits=10", maxLen: 1024},
		{name: "server bits 8", offers: []string{"permessage-deflate; server_max_window_bits=8; client_max_window_bits"},
			want: "permessage-deflate; server_no_context_takeover; server_max_window_bits=8", maxLen: 256},
		{name: "quoted", offers: []string{`permessage-deflate; server_max_window_bits="9"`},
			want: "permessage-deflate; server_no_context_takeover; server_max_window_bits=9", maxLen: 512},
		{name: "spacing", offers: []string{"permessage-deflate ;server_no_context_takeover"},
			want: "permessage-deflate; server_no_context_takeover"},
		{name: "option server nct", o: DeflateOptions{ServerNoContextTakeover: true},
			offers: []string{"permessage-deflate"}, want: "permessage-deflate; server_no_context_takeover"},
		{name: "option client nct", o: DeflateOptions{ClientNoContextTakeover: true},
			offers: []string{"permessage-deflate"}, want: "permessage-deflate; client_no_context_takeover"},

		{name: "bits 7", offers: []string{"permessage-deflate; server_max_window_bits=7"}},
		{name: "bits 16", offers: []string{"permessage-deflate; server_max_window_bits=16"}},
		{name: "bits leading zero", offers: []string{"permessage-deflate; server_max_window_bits=08"}},
		{name: "bits text", offers: []string{"permessage-deflate; server_max_window_bits=abc"}},
		{name: "bits plus", offers: []string{"permessage-deflate; server_max_window_bits=+9"}},
		{name: "server bits no value", offers: []string{"permessage-deflate; server_max_window_bits"}},
		{name: "client bits empty value", offers: []string{"permessage-deflate; client_max_window_bits="}},
		{name: "client bits 7", offers: []string{"permessage-deflate; client_max_window_bits=7"}},
		{name: "unknown param", offers: []string{"permessage-deflate; foo"}},
		{name: "duplicate param", offers: []string{"permessage-deflate; server_no_context_takeover; server_no_context_takeover"}},
		{name: "value on flag", offers: []string{"permessage-deflate; server_no_context_takeover=1"}},
		{name: "no offers"},
		{name: "other extension", offers: []string{"x-webkit-deflate-frame"}},

		{name: "second offer wins", offers: []string{"permessage-deflate; server_max_window_bits=7, permessage-deflate; client_no_context_takeover"},
			want: "permessage-deflate; client_no_context_takeover"},
		{name: "second header wins", offers: []string{"permessage-deflate; foo", "permessage-deflate; server_no_context_takeover"},
			want: "permessage-deflate; server_no_context_takeover"},
		{name: "first acceptable offer wins", offers: []string{"permessage-deflate; server_no_context_takeover, permessage-deflate"},
			want: "permessage-deflate; server_no_context_takeover"},
		{name: "after other extension", offers: []string{"x-foo; a=b, permessage-deflate"}, want: "permessage-deflate"},
		{name: "other extension header", offers: []string{"x-foo", "permessage-deflate"}, want: "permessage-deflate"},
		{name: "quoted comma", offers: []string{`x-foo; a="b, permessage-deflate"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ext, hdr := negotiated(t, tc.o, tc.offers...)
			if tc.want == "" {
				if ext != nil {
					t.Fatalf("accepted: %q", hdr)
				}
				return
			}
			if ext == nil {
				t.Fatalf("declined, want %q", tc.want)
			}
			defer ext.Close()
			if hdr != tc.want {
				t.Fatalf("header %q, want %q", hdr, tc.want)
			}
			if ext.p.sendMaxLen != tc.maxLen {
				t.Fatalf("sendMaxLen %d, want %d", ext.p.sendMaxLen, tc.maxLen)
			}
			if ext.RSVMask() != rsv1 {
				t.Fatalf("RSVMask %#x", ext.RSVMask())
			}
		})
	}
}

func TestDeflateNegotiateParams(t *testing.T) {
	t.Parallel()
	ext, _ := negotiated(t, DeflateOptions{Level: flate.BestSpeed, Threshold: 10},
		"permessage-deflate; client_no_context_takeover; server_no_context_takeover")
	defer ext.Close()
	want := deflateParams{level: flate.BestSpeed, threshold: 10, sendNoTakeover: true, recvNoTakeover: true}
	if ext.p != want {
		t.Fatalf("params %+v, want %+v", ext.p, want)
	}
}

func TestDeflateMaxWindowSendsLargeMessagesUncompressed(t *testing.T) {
	t.Parallel()
	ext, _ := negotiated(t, DeflateOptions{}, "permessage-deflate; server_max_window_bits=10")
	defer ext.Close()
	small := bytes.Repeat([]byte("a"), 1024)
	p, rsv, err := ext.Encode(OpBinary, small)
	if err != nil || rsv != rsv1 || len(p) >= len(small) {
		t.Fatalf("1024 bytes: rsv=%#x len=%d err=%v", rsv, len(p), err)
	}
	big := bytes.Repeat([]byte("a"), 1025)
	p, rsv, err = ext.Encode(OpBinary, big)
	if err != nil || rsv != 0 || !bytes.Equal(p, big) {
		t.Fatalf("1025 bytes: rsv=%#x len=%d err=%v", rsv, len(p), err)
	}
}

// TestDeflateMaxWindowMessagesAreSelfContained checks the server_max_window_bits
// strategy: every message that is compressed under a window limit must decode
// with a brand-new decoder that has no history, so its back references stay
// inside the message and therefore within 2^N bytes.
func TestDeflateMaxWindowMessagesAreSelfContained(t *testing.T) {
	t.Parallel()
	ext, _ := negotiated(t, DeflateOptions{}, "permessage-deflate; server_max_window_bits=9")
	defer ext.Close()
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 200 {
		n := rng.IntN(513)
		msg := make([]byte, n)
		for j := range msg {
			msg[j] = byte('a' + rng.IntN(3))
		}
		p, rsv, err := ext.Encode(OpBinary, msg)
		if err != nil || rsv != rsv1 {
			t.Fatalf("%d: rsv=%#x err=%v", i, rsv, err)
		}
		p = append([]byte(nil), p...)
		// A brand-new decoder (no history) must succeed.
		dec := newDeflateExt(deflateParams{})
		got, err := dec.Decode(rsv1, p, -1)
		dec.Close()
		if err != nil || !bytes.Equal(got, msg) {
			t.Fatalf("%d: fresh decoder failed: %v", i, err)
		}
	}
}

func TestDeflateThreshold(t *testing.T) {
	t.Parallel()
	ext := newDeflateExt(deflateParams{threshold: 100})
	defer ext.Close()
	p, rsv, err := ext.Encode(OpText, []byte("short"))
	if err != nil || rsv != 0 || string(p) != "short" {
		t.Fatalf("below threshold: %q rsv=%#x %v", p, rsv, err)
	}
	// A skipped message must not disturb the compression context.
	long := bytes.Repeat([]byte("x"), 100)
	p, rsv, err = ext.Encode(OpText, long)
	if err != nil || rsv != rsv1 {
		t.Fatalf("at threshold: rsv=%#x %v", rsv, err)
	}
	dec := newDeflateExt(deflateParams{})
	defer dec.Close()
	got, err := dec.Decode(rsv1, append([]byte(nil), p...), -1)
	if err != nil || !bytes.Equal(got, long) {
		t.Fatalf("decode: %v", err)
	}
}

func TestDeflateDecodeLimits(t *testing.T) {
	t.Parallel()
	compress := func(n int) []byte {
		e := newDeflateExt(deflateParams{sendNoTakeover: true})
		defer e.Close()
		p, _, err := e.Encode(OpBinary, make([]byte, n))
		if err != nil {
			t.Fatal(err)
		}
		return append([]byte(nil), p...)
	}
	zeros := compress(1 << 20)
	if len(zeros) > 4096 {
		t.Fatalf("1 MiB of zeros compressed to %d bytes", len(zeros))
	}
	tests := []struct {
		name    string
		max     int64
		wantErr error
	}{
		{"exact", 1 << 20, nil},
		{"unlimited", -1, nil},
		{"one over", 1<<20 - 1, ErrMessageTooBig},
		{"far over", 1000, ErrMessageTooBig},
		{"zero limit", 0, ErrMessageTooBig},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ext := newDeflateExt(deflateParams{})
			defer ext.Close()
			got, err := ext.Decode(rsv1, zeros, tc.max)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if err == nil && len(got) != 1<<20 {
				t.Fatalf("len %d", len(got))
			}
		})
	}
}

func TestDeflateZipBombIsStopped(t *testing.T) {
	t.Parallel()
	var bomb bytes.Buffer
	w, _ := flate.NewWriter(&bomb, flate.BestCompression)
	chunk := make([]byte, 1<<20)
	for range 32 { // 32 MiB of zeros
		w.Write(chunk)
	}
	w.Flush()
	payload := bytes.TrimSuffix(bomb.Bytes(), []byte{0, 0, 0xff, 0xff})
	if len(payload) > 2<<20 {
		t.Fatalf("bomb is %d bytes", len(payload))
	}
	ext := newDeflateExt(deflateParams{})
	defer ext.Close()
	start := time.Now()
	_, err := ext.Decode(rsv1, payload, 1<<20)
	if !errors.Is(err, ErrMessageTooBig) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestDeflateDecodeInvalid(t *testing.T) {
	t.Parallel()
	for _, in := range [][]byte{
		{0x07},                   // BTYPE 11 (reserved)
		{0x01, 0x05, 0x00, 0x00}, // stored block with bad NLEN
		bytes.Repeat([]byte{0xff}, 64),
	} {
		ext := newDeflateExt(deflateParams{})
		_, err := ext.Decode(rsv1, in, 1<<20)
		ext.Close()
		if err == nil {
			t.Errorf("%x: accepted", in)
		} else if errors.Is(err, ErrMessageTooBig) {
			t.Errorf("%x: too big?", in)
		}
	}
}

func TestDeflateClosedExtension(t *testing.T) {
	t.Parallel()
	ext := newDeflateExt(deflateParams{})
	if _, _, err := ext.Encode(OpText, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := ext.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ext.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, _, err := ext.Encode(OpText, []byte("a")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Encode after Close: %v", err)
	}
	if _, err := ext.Decode(rsv1, hx(t, "f2 48 cd c9 c9 07 00"), -1); !errors.Is(err, ErrClosed) {
		t.Fatalf("Decode after Close: %v", err)
	}
}

// deflatePair returns a server and a client Conn with permessage-deflate
// negotiated from the given client offer.
func deflatePair(t testing.TB, so DeflateOptions, offer string, srvOpts, cliOpts Options) (srv, cli *Conn, hdr string) {
	t.Helper()
	sext, hdr := negotiated(t, so, offer)
	if sext == nil {
		t.Fatalf("offer %q declined", offer)
	}
	cext := clientExt(t, hdr, so)
	srvOpts.Extension = sext
	cliOpts.Extension = cext
	srv, cli = pipePair(t, srvOpts, cliOpts)
	return srv, cli, hdr
}

func testPayloads() map[string][]byte {
	rng := rand.New(rand.NewPCG(7, 9))
	random := make([]byte, 70000)
	for i := range random {
		random[i] = byte(rng.Uint32())
	}
	text := []byte(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 3000))
	return map[string][]byte{
		"empty":  {},
		"hello":  []byte("Hello"),
		"text":   text,
		"random": random,
		"zeros":  make([]byte, 200000),
	}
}

func TestDeflateRoundTrip(t *testing.T) {
	t.Parallel()
	offers := []string{
		"permessage-deflate",
		"permessage-deflate; server_no_context_takeover",
		"permessage-deflate; client_no_context_takeover",
		"permessage-deflate; server_no_context_takeover; client_no_context_takeover",
		"permessage-deflate; server_max_window_bits=10; client_max_window_bits",
	}
	for _, offer := range offers {
		t.Run(offer, func(t *testing.T) {
			defer leakCheck(t)()
			srv, cli, _ := deflatePair(t, DeflateOptions{}, offer, Options{}, Options{})
			defer srv.CloseNow()
			defer cli.CloseNow()
			payloads := testPayloads()
			names := []string{"hello", "empty", "text", "hello", "random", "zeros", "text", "empty", "hello"}
			for round := range 2 {
				for _, n := range names {
					for _, dir := range []struct{ from, to *Conn }{{srv, cli}, {cli, srv}} {
						typ := MessageBinary
						data := payloads[n]
						if n == "hello" || n == "text" || n == "empty" {
							typ = MessageText
						}
						errc := make(chan error, 1)
						go func() { errc <- dir.from.WriteMessage(context.Background(), typ, data) }()
						gt, got := mustRead(t, dir.to)
						if err := <-errc; err != nil {
							t.Fatalf("round %d %s: write: %v", round, n, err)
						}
						if gt != typ || !bytes.Equal(got, data) {
							t.Fatalf("round %d %s: mismatch (type %v, %d bytes, want %d)", round, n, gt, len(got), len(data))
						}
					}
				}
			}
		})
	}
}

// TestDeflateWireFormat checks what actually goes on the wire: RSV1 on data
// frames, the 00 00 ff ff tail removed, and RSV1 never on control frames.
func TestDeflateWireFormat(t *testing.T) {
	defer leakCheck(t)()
	ext, _ := negotiated(t, DeflateOptions{}, "permessage-deflate")
	a, b := net.Pipe()
	srv := NewConn(a, nil, RoleServer, Options{Extension: ext})
	defer srv.CloseNow()
	defer b.Close()

	go func() {
		mustWriteBg(srv, MessageText, []byte("Hello"))
		srv.Ping(context.Background(), []byte("x"))
	}()
	br := newBufReader(b)
	f := readRaw(t, br)
	if !f.fin || f.rsv != rsv1 || f.op != OpText || hex.EncodeToString(f.payload) != "f248cdc9c90700" {
		t.Fatalf("data frame: %+v (%x)", f, f.payload)
	}
	f = readRaw(t, br)
	if f.op != OpPing || f.rsv != 0 {
		t.Fatalf("ping frame: %+v", f)
	}
}

func mustWriteBg(c *Conn, typ MessageType, data []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.WriteMessage(ctx, typ, data)
}

func rawPair(t testing.TB, ext Extension, opts Options) (srv *Conn, raw net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	opts.Extension = ext
	return NewConn(a, nil, RoleServer, opts), b
}

func TestDeflateReceiveFragmented(t *testing.T) {
	defer leakCheck(t)()
	ext, _ := negotiated(t, DeflateOptions{}, "permessage-deflate")
	srv, raw := rawPair(t, ext, Options{})
	defer srv.CloseNow()
	defer raw.Close()
	comp := hx(t, "f2 48 cd c9 c9 07 00")
	go func() {
		// RSV1 only on the first frame; the continuation frames carry none.
		raw.Write(wire(false, rsv1, OpText, comp[:3], true))
		raw.Write(wire(false, 0, OpContinuation, comp[3:5], true))
		raw.Write(wire(true, 0, OpContinuation, comp[5:], true))
	}()
	typ, got := mustRead(t, srv)
	if typ != MessageText || string(got) != "Hello" {
		t.Fatalf("got %v %q", typ, got)
	}
}

func TestDeflateReceiveProtocolErrors(t *testing.T) {
	t.Parallel()
	comp := hx(t, "f2 48 cd c9 c9 07 00")
	tests := []struct {
		name   string
		frames [][]byte
		code   int
	}{
		{"rsv1 on continuation", [][]byte{
			wire(false, rsv1, OpText, comp[:3], true), wire(true, rsv1, OpContinuation, comp[3:], true)}, CloseProtocolError},
		{"rsv1 on ping", [][]byte{wire(true, rsv1, OpPing, nil, true)}, CloseProtocolError},
		{"rsv1 on close", [][]byte{wire(true, rsv1, OpClose, nil, true)}, CloseProtocolError},
		{"rsv2", [][]byte{wire(true, rsv2, OpText, comp, true)}, CloseProtocolError},
		{"rsv1|rsv2", [][]byte{wire(true, rsv1|rsv2, OpText, comp, true)}, CloseProtocolError},
		{"garbage deflate", [][]byte{wire(true, rsv1, OpBinary, []byte{0x07, 0x00}, true)}, CloseProtocolError},
		{"invalid utf-8 after inflate", [][]byte{wire(true, rsv1, OpText, deflateBytes(t, []byte{0xff, 0xfe}), true)}, CloseInvalidPayload},
		{"too big after inflate", [][]byte{wire(true, rsv1, OpBinary, deflateBytes(t, make([]byte, 5000)), true)}, CloseMessageTooBig},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defer leakCheck(t)()
			ext, _ := negotiated(t, DeflateOptions{}, "permessage-deflate")
			srv, raw := rawPair(t, ext, Options{MaxMessageSize: 4096})
			defer srv.CloseNow()
			defer raw.Close()
			go func() {
				for _, f := range tc.frames {
					if _, err := raw.Write(f); err != nil {
						return
					}
				}
			}()
			go drainConn(raw)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _, err := srv.ReadMessage(ctx)
			if got := closeCode(err); got != tc.code {
				t.Fatalf("close code %d (%v), want %d", got, err, tc.code)
			}
		})
	}
}

func drainConn(c net.Conn) {
	buf := make([]byte, 512)
	for {
		if _, err := c.Read(buf); err != nil {
			return
		}
	}
}

// deflateBytes compresses data into one sync-flushed message payload without
// the tail, using a fresh context.
func deflateBytes(t testing.TB, data []byte) []byte {
	t.Helper()
	e := newDeflateExt(deflateParams{sendNoTakeover: true})
	defer e.Close()
	p, _, err := e.Encode(OpBinary, data)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), p...)
}

func TestDeflateConcurrentWritersKeepContextOrder(t *testing.T) {
	defer leakCheck(t)()
	srv, cli, _ := deflatePair(t, DeflateOptions{}, "permessage-deflate", Options{MaxQueue: 64}, Options{MaxQueue: 64})
	defer srv.CloseNow()
	defer cli.CloseNow()
	const writers, perWriter = 8, 40
	want := make(map[string]int)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perWriter {
				msg := fmt.Sprintf("writer %d message %d %s", w, i, strings.Repeat("padding ", 50+i))
				mu.Lock()
				want[msg]++
				mu.Unlock()
				if err := srv.WriteMessage(context.Background(), MessageText, []byte(msg)); err != nil {
					t.Errorf("write: %v", err)
					return
				}
			}
		}()
	}
	got := make(map[string]int)
	for range writers * perWriter {
		_, data := mustRead(t, cli)
		got[string(data)]++
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(want) {
		t.Fatalf("got %d distinct messages, want %d", len(got), len(want))
	}
	for k, n := range want {
		if got[k] != n {
			t.Fatalf("message %q: %d, want %d", k[:20], got[k], n)
		}
	}
}

func TestDeflateCancelledWriteKeepsContext(t *testing.T) {
	defer leakCheck(t)()
	srv, cli, _ := deflatePair(t, DeflateOptions{}, "permessage-deflate", Options{}, Options{})
	defer srv.CloseNow()
	defer cli.CloseNow()
	mustWriteAsync := func(msg string) {
		go mustWriteBg(srv, MessageText, []byte(msg))
	}
	mustWriteAsync("one one one one one")
	if _, d := mustRead(t, cli); string(d) != "one one one one one" {
		t.Fatalf("got %q", d)
	}
	// A write whose context is already cancelled must not advance the
	// compression context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := srv.WriteMessage(ctx, MessageText, []byte("one one one one one")); err == nil {
		t.Fatal("cancelled write succeeded")
	}
	mustWriteAsync("one one one one one")
	if _, d := mustRead(t, cli); string(d) != "one one one one one" {
		t.Fatalf("after cancelled write: got %q", d)
	}
}

func TestDeflateConnCloseReleasesExtension(t *testing.T) {
	defer leakCheck(t)()
	srv, cli, _ := deflatePair(t, DeflateOptions{}, "permessage-deflate", Options{}, Options{})
	sext := srv.ext.(*deflateExt)
	defer cli.CloseNow()
	srv.CloseNow()
	if _, _, err := sext.Encode(OpText, []byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("extension not released: %v", err)
	}
	if err := srv.WriteMessage(context.Background(), MessageText, []byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("write after close: %v", err)
	}
}

func TestDeflateUpgradeEndToEnd(t *testing.T) {
	defer leakCheck(t)()
	srv := httptest.NewServer(echoHandler(func(r *http.Request) Options {
		return Options{Negotiate: DeflateNegotiator(DeflateOptions{})}
	}))
	defer srv.Close()
	h := goodHeaders()
	h.Set("Sec-WebSocket-Extensions", "permessage-deflate; client_max_window_bits")
	nc, br, resp := handshake(t, srv, "GET", h)
	if resp.StatusCode != 101 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Sec-WebSocket-Extensions"); got != "permessage-deflate" {
		t.Fatalf("response extensions %q", got)
	}
	cli := NewConn(nc, br, RoleClient, Options{Extension: clientExt(t, "permessage-deflate", DeflateOptions{})})
	defer cli.CloseNow()
	msg := []byte(strings.Repeat("echo ", 1000))
	mustWrite(t, cli, MessageText, msg)
	if _, got := mustRead(t, cli); !bytes.Equal(got, msg) {
		t.Fatalf("echo mismatch (%d bytes)", len(got))
	}
	cli.Close(CloseNormal, "")
}

func TestDeflateUpgradeDeclined(t *testing.T) {
	defer leakCheck(t)()
	srv := httptest.NewServer(echoHandler(func(r *http.Request) Options {
		return Options{Negotiate: DeflateNegotiator(DeflateOptions{})}
	}))
	defer srv.Close()
	h := goodHeaders()
	h.Set("Sec-WebSocket-Extensions", "permessage-deflate; server_max_window_bits=7")
	nc, br, resp := handshake(t, srv, "GET", h)
	if resp.StatusCode != 101 || resp.Header.Get("Sec-WebSocket-Extensions") != "" {
		t.Fatalf("status=%d headers=%v", resp.StatusCode, resp.Header)
	}
	cli := NewConn(nc, br, RoleClient, Options{})
	mustWrite(t, cli, MessageText, []byte("plain"))
	if _, got := mustRead(t, cli); string(got) != "plain" {
		t.Fatalf("got %q", got)
	}
	cli.Close(CloseNormal, "")
}
