package wsproto

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"
)

// leakCheck fails the test if goroutines started by a Conn are still alive
// shortly after the returned function runs. Use as: defer leakCheck(t)().
func leakCheck(t testing.TB) func() {
	t.Helper()
	return func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		var leaked string
		for {
			leaked = connGoroutines()
			if leaked == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if leaked != "" {
			t.Errorf("leaked wsproto goroutines:\n%s", leaked)
		}
	}
}

func connGoroutines() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "wsproto.(*Conn).") && !strings.Contains(g, "testing.tRunner") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// pipePair returns a server Conn and a client Conn connected by net.Pipe.
func pipePair(t testing.TB, so, co Options) (srv, cli *Conn) {
	t.Helper()
	a, b := net.Pipe()
	srv = NewConn(a, bufio.NewReader(a), RoleServer, so)
	cli = NewConn(b, bufio.NewReader(b), RoleClient, co)
	return srv, cli
}

var testKey = [4]byte{0x37, 0xfa, 0x21, 0x3d}

// wire builds one frame. When masked is true the payload is masked with
// testKey.
func wire(fin bool, rsv byte, op Opcode, payload []byte, masked bool) []byte {
	var key *[4]byte
	if masked {
		k := testKey
		key = &k
	}
	b := appendHeader(nil, fin, rsv, op, len(payload), key)
	if masked {
		p := append([]byte(nil), payload...)
		maskBytes(testKey, 0, p)
		return append(b, p...)
	}
	return append(b, payload...)
}

func closePayload(code int, reason string) []byte {
	return append([]byte{byte(code >> 8), byte(code)}, reason...)
}

// rawFrame is a frame read by readRaw.
type rawFrame struct {
	fin     bool
	rsv     byte
	op      Opcode
	payload []byte
}

// readRaw reads one (server -> client, unmasked) frame from r.
func readRaw(t testing.TB, r io.Reader) rawFrame {
	t.Helper()
	f, err := readRawErr(r)
	if err != nil {
		t.Fatalf("readRaw: %v", err)
	}
	return f
}

// readRawErr is readRaw for use outside the test goroutine.
func readRawErr(r io.Reader) (rawFrame, error) {
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	var h frameHeader
	if err := readHeader(br, &h); err != nil {
		return rawFrame{}, err
	}
	p := make([]byte, h.length)
	if _, err := io.ReadFull(br, p); err != nil {
		return rawFrame{}, err
	}
	if h.masked {
		maskBytes(h.key, 0, p)
	}
	return rawFrame{h.fin, h.rsv, h.op, p}, nil
}

func mustRead(t testing.TB, c *Conn) (MessageType, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := c.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	return typ, data
}

func mustWrite(t testing.TB, c *Conn, typ MessageType, data []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.WriteMessage(ctx, typ, data); err != nil {
		t.Fatalf("WriteMessage: %v", err)
	}
}

func closeCode(err error) int {
	var ce *CloseError
	if errors.As(err, &ce) {
		return ce.Code
	}
	return -1
}

func newDecoder(data []byte, server bool, maxSize int64, rsvMask byte) *decoder {
	return newFrameDecoder(bufio.NewReader(bytes.NewReader(data)), server, maxSize, rsvMask)
}

func newBufReader(r io.Reader) *bufio.Reader { return bufio.NewReader(r) }
