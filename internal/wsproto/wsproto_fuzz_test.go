package wsproto

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzHeaderRoundTrip: appendHeader and readHeader are inverses for every
// length class, and the minimal-length encoding is the only one produced.
func FuzzHeaderRoundTrip(f *testing.F) {
	f.Add(uint32(0), true, byte(0), byte(1), true, uint32(1))
	f.Add(uint32(125), false, byte(0x40), byte(2), false, uint32(2))
	f.Add(uint32(126), true, byte(0x70), byte(0), true, uint32(3))
	f.Add(uint32(65535), true, byte(0), byte(9), false, uint32(4))
	f.Add(uint32(65536), true, byte(0), byte(8), true, uint32(5))
	f.Add(uint32(1<<31), true, byte(0x20), byte(10), true, uint32(6))
	f.Fuzz(func(t *testing.T, n uint32, fin bool, rsv, op byte, masked bool, keyBits uint32) {
		rsv &= 0x70
		o := Opcode(op & 0x0f)
		var key *[4]byte
		if masked {
			key = &[4]byte{byte(keyBits >> 24), byte(keyBits >> 16), byte(keyBits >> 8), byte(keyBits)}
		}
		b := appendHeader(nil, fin, rsv, o, int(n), key)
		wantLen := 2
		switch {
		case n > 0xffff:
			wantLen += 8
		case n > 125:
			wantLen += 2
		}
		if masked {
			wantLen += 4
		}
		if len(b) != wantLen {
			t.Fatalf("header of %d bytes for length %d, want %d", len(b), n, wantLen)
		}
		var h frameHeader
		br := bufio.NewReader(bytes.NewReader(append(b, 0xAA)))
		if err := readHeader(br, &h); err != nil {
			t.Fatalf("readHeader(%x): %v", b, err)
		}
		if h.fin != fin || h.rsv != rsv || h.op != o || h.masked != masked || h.length != uint64(n) || (masked && h.key != *key) {
			t.Fatalf("round trip: %+v from %x", h, b)
		}
		if br.Buffered() != 1 {
			t.Fatalf("readHeader consumed %d extra bytes", 1-br.Buffered())
		}
	})
}

// FuzzFragmentRoundTrip splits one message into frames at arbitrary points,
// optionally interleaves a ping, and expects the decoder to reassemble it.
func FuzzFragmentRoundTrip(f *testing.F) {
	f.Add([]byte("Hello, WebSocket"), true, []byte{3, 5}, true)
	f.Add([]byte("héllo wörld \xf0\x9f\x98\x80"), true, []byte{2, 1, 1, 1}, false)
	f.Add([]byte{0xff, 0xfe, 0xfd}, true, []byte{1}, true)
	f.Add(bytes.Repeat([]byte("x"), 70000), false, []byte{200, 255}, true)
	f.Add([]byte{}, false, []byte{}, false)
	f.Fuzz(func(t *testing.T, payload []byte, text bool, splits []byte, withPing bool) {
		if len(payload) > 1<<18 {
			return
		}
		op := OpBinary
		if text {
			op = OpText
		}
		var stream []byte
		rest, first, pinged := payload, true, false
		for {
			n := len(rest)
			if len(splits) > 0 {
				if s := int(splits[0]) + 1; s < n {
					n = s
				}
				splits = splits[1:]
			}
			fin := n == len(rest)
			o := OpContinuation
			if first {
				o = op
			}
			stream = append(stream, wire(fin, 0, o, rest[:n], true)...)
			rest, first = rest[n:], false
			if withPing && !pinged && !fin {
				stream = append(stream, wire(true, 0, OpPing, []byte("hi"), true)...)
				pinged = true
			}
			if fin {
				break
			}
		}
		d := newDecoder(stream, true, int64(len(payload))+1, 0)
		var got []byte
		var gotMsg, gotPing bool
		for {
			ev, err := d.next()
			if err != nil {
				var ce *CloseError
				if errors.As(err, &ce) {
					if text && !utf8.Valid(payload) && ce.Code == CloseInvalidPayload {
						return // invalid UTF-8 must be refused with 1007
					}
					t.Fatalf("unexpected close %d %q for valid input", ce.Code, ce.Reason)
				}
				if err.Error() != "EOF" {
					t.Fatalf("unexpected error: %v", err)
				}
				break
			}
			switch ev.kind {
			case evMessage:
				got, gotMsg = ev.data, true
				if ev.op != op {
					t.Fatalf("op %v, want %v", ev.op, op)
				}
			case evPing:
				gotPing = string(ev.data) == "hi"
			}
		}
		if text && !utf8.Valid(payload) {
			t.Fatalf("invalid UTF-8 text message was delivered")
		}
		if !gotMsg || !bytes.Equal(got, payload) {
			t.Fatalf("message lost or changed: got %d bytes (delivered=%v), want %d", len(got), gotMsg, len(payload))
		}
		if pinged && !gotPing {
			t.Fatal("interleaved ping was lost")
		}
	})
}

// hijackWriter is a ResponseWriter whose connection is one end of a net.Pipe.
type hijackWriter struct {
	h    http.Header
	conn net.Conn
	code int
	body bytes.Buffer
}

func (w *hijackWriter) Header() http.Header         { return w.h }
func (w *hijackWriter) WriteHeader(code int)        { w.code = code }
func (w *hijackWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}

// FuzzUpgrade feeds arbitrary handshake requests to Upgrade. It must never
// panic; a refusal is one of the documented statuses; an accepted handshake
// answers 101 with the right accept key and cannot be made to inject headers
// through the subprotocol, the extension header or the extra headers.
func FuzzUpgrade(f *testing.F) {
	f.Add("GET", uint8(1), "Upgrade", "websocket", "13", "dGhlIHNhbXBsZSBub25jZQ==", "chat, superchat", "chat", "X-A", "1")
	f.Add("POST", uint8(1), "Upgrade", "websocket", "13", "dGhlIHNhbXBsZSBub25jZQ==", "", "", "", "")
	f.Add("GET", uint8(0), "keep-alive, Upgrade", "WebSocket", "13, 8", "dGhlIHNhbXBsZSBub25jZQ==", "", "", "", "")
	f.Add("GET", uint8(1), "upgrade", "websocket", "8", "bad", "", "", "", "")
	f.Add("GET", uint8(1), "Upgrade", "websocket", "13", "dGhlIHNhbXBsZSBub25jZQ==", "a", "a\r\nX-Evil: 1", "X-Evil\r\nY", "v\r\nX-Evil: 1")
	f.Fuzz(func(t *testing.T, method string, minor uint8, conn, upgrade, version, key, protos, sub, hname, hval string) {
		if len(key)+len(protos)+len(sub)+len(hname)+len(hval)+len(conn)+len(upgrade)+len(version) > 2000 {
			return
		}
		r := &http.Request{Method: method, ProtoMajor: 1, ProtoMinor: int(minor % 3), Header: http.Header{}}
		for k, v := range map[string]string{"Connection": conn, "Upgrade": upgrade, "Sec-WebSocket-Version": version,
			"Sec-WebSocket-Key": key, "Sec-WebSocket-Protocol": protos} {
			if v != "" {
				r.Header.Set(k, v)
			}
		}
		extra := http.Header{}
		// Header values read by net/http's server never hold control characters
		// (other than tab), so neither the client's offers nor a value the
		// application selects from them can. CR and LF are the exception that
		// matters: they are kept in the corpus to check that they cannot inject. The
		// values the application chooses (sub, the extra header) may have them: Upgrade
		// must then refuse the handshake (P13-09).
		for _, v := range []string{key, protos, conn, upgrade, version} {
			if strings.ContainsFunc(v, func(r rune) bool { return (r < 0x20 && r != '\r' && r != '\n' && r != '\t') || r == 0x7f }) {
				return
			}
		}
		if hname != "" {
			extra.Add(hname, hval)
		}
		chosenControl := hasControl(sub) || (hname != "" && (hasControl(hname) || hasControl(hval)))
		srvEnd, cliEnd := net.Pipe()
		defer cliEnd.Close()
		w := &hijackWriter{h: http.Header{}, conn: srvEnd}
		opts := Options{Subprotocol: sub, Header: extra, CloseTimeout: time.Second,
			Negotiate: func([]string) (Extension, string, error) { return nil, "", nil }}

		type result struct {
			c   *Conn
			err error
		}
		done := make(chan result, 1)
		go func() {
			c, err := Upgrade(w, r, opts)
			done <- result{c, err}
		}()
		// Read the 101 response, if there is one. The server side closes the pipe on refusal paths.
		respCh := make(chan *http.Response, 1)
		go func() {
			_ = cliEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
			resp, err := http.ReadResponse(bufio.NewReader(cliEnd), r)
			if err != nil {
				resp = nil
			}
			respCh <- resp
		}()
		var res result
		select {
		case res = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Upgrade did not return")
		}
		if res.err != nil {
			var he *HandshakeError
			if errors.As(res.err, &he) {
				switch he.Status {
				case 400, 403, 405, 426, 500:
				default:
					t.Fatalf("undocumented refusal status %d", he.Status)
				}
				if w.code != he.Status {
					t.Fatalf("wrote status %d, error says %d", w.code, he.Status)
				}
			}
			srvEnd.Close()
			<-respCh
			return
		}
		if res.c == nil {
			t.Fatal("nil Conn without error")
		}
		defer res.c.CloseNow()
		if chosenControl {
			t.Fatalf("the handshake with a control character in %q / %q: %q was accepted", sub, hname, hval)
		}
		resp := <-respCh
		if resp == nil {
			t.Fatal("accepted handshake produced no parseable response")
		}
		if resp.StatusCode != 101 {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if got, want := resp.Header.Get("Sec-WebSocket-Accept"), AcceptKey(r.Header.Get("Sec-WebSocket-Key")); got != want {
			t.Fatalf("accept key %q, want %q", got, want)
		}
		allowed := map[string]bool{"Upgrade": true, "Connection": true, "Sec-Websocket-Accept": true, "Sec-Websocket-Protocol": true,
			textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(hname)): true}
		for k := range resp.Header {
			if !allowed[k] {
				t.Fatalf("unexpected response header %q (injection?): %v", k, resp.Header)
			}
		}
		if sub != "" {
			if !hasToken(r.Header, "Sec-WebSocket-Protocol", sub) {
				t.Fatalf("selected subprotocol %q that was not offered", sub)
			}
		}
	})
}

// FuzzConnRoundTrip sends a message through a real client/server Conn pair,
// with and without permessage-deflate, in both directions.
func FuzzConnRoundTrip(f *testing.F) {
	f.Add([]byte("hello"), true, uint8(0))
	f.Add(bytes.Repeat([]byte("abc"), 5000), false, uint8(1))
	f.Add([]byte{}, false, uint8(2))
	f.Add([]byte("é😀"), true, uint8(3))
	f.Fuzz(func(t *testing.T, payload []byte, text bool, mode uint8) {
		if len(payload) > 1<<17 || (text && !utf8.Valid(payload)) {
			return
		}
		typ := MessageBinary
		if text {
			typ = MessageText
		}
		var so, co Options
		switch mode % 4 {
		case 1:
			so.Extension, co.Extension = newDeflateExt(deflateParams{}), newDeflateExt(deflateParams{})
		case 2:
			so.Extension = newDeflateExt(deflateParams{sendNoTakeover: true, recvNoTakeover: true})
			co.Extension = newDeflateExt(deflateParams{sendNoTakeover: true, recvNoTakeover: true})
		case 3:
			so.Extension, co.Extension = newDeflateExt(deflateParams{threshold: 8}), newDeflateExt(deflateParams{threshold: 8})
		}
		so.CloseTimeout, co.CloseTimeout = time.Second, time.Second
		srv, cli := pipePair(t, so, co)
		defer srv.CloseNow()
		defer cli.CloseNow()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, dir := range [][2]*Conn{{cli, srv}, {srv, cli}} {
			errc := make(chan error, 1)
			go func() { errc <- dir[0].WriteMessage(ctx, typ, payload) }()
			gt, got, err := dir[1].ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage: %v", err)
			}
			if werr := <-errc; werr != nil {
				t.Fatalf("WriteMessage: %v", werr)
			}
			if gt != typ || !bytes.Equal(got, payload) {
				t.Fatalf("got %v %d bytes, want %v %d bytes", gt, len(got), typ, len(payload))
			}
		}
	})
}
