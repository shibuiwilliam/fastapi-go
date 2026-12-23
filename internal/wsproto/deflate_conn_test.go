package wsproto

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// hookDeflate runs a hook at the start of Encode (for instance to end the
// caller's context "while compressing"). It keeps deflateExt's state
// tracking.
type hookDeflate struct {
	*deflateExt
	onEncode func()
}

func (h *hookDeflate) Encode(op Opcode, data []byte) ([]byte, byte, error) {
	if h.onEncode != nil {
		h.onEncode()
	}
	return h.deflateExt.Encode(op, data)
}

// hookExt hides the state tracking of the extension it wraps, like a foreign
// Extension implementation would.
type hookExt struct {
	Extension
	onEncode func()
}

func (h *hookExt) Encode(op Opcode, data []byte) ([]byte, byte, error) {
	if h.onEncode != nil {
		h.onEncode()
	}
	return h.Extension.Encode(op, data)
}

func TestWriteContextEndsDuringEncode(t *testing.T) {
	tests := []struct {
		name     string
		srvExt   func(onEncode func()) Extension
		cliExt   Extension
		keepConn bool
	}{
		{"no takeover keeps the connection",
			func(f func()) Extension {
				return &hookDeflate{newDeflateExt(deflateParams{sendNoTakeover: true}), f}
			},
			newDeflateExt(deflateParams{recvNoTakeover: true}), true},
		{"below threshold keeps the connection",
			func(f func()) Extension {
				return &hookDeflate{newDeflateExt(deflateParams{threshold: 10000}), f}
			},
			newDeflateExt(deflateParams{}), true},
		{"context takeover fails the connection",
			func(f func()) Extension { return &hookDeflate{newDeflateExt(deflateParams{}), f} },
			newDeflateExt(deflateParams{}), false},
		{"unknown extension fails the connection",
			func(f func()) Extension { return &hookExt{xorExt{}, f} },
			xorExt{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defer leakCheck(t)()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var armed atomic.Bool
			armed.Store(true)
			srv, cli := pipePair(t, Options{Extension: tc.srvExt(func() {
				if armed.Swap(false) {
					cancel()
				}
			})}, Options{Extension: tc.cliExt})
			defer srv.CloseNow()
			defer cli.CloseNow()

			err := srv.WriteMessage(ctx, MessageText, []byte(strings.Repeat("first ", 400)))
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("write error = %v, want context.Canceled", err)
			}
			err = srv.WriteMessage(context.Background(), MessageText, []byte("second"))
			if !tc.keepConn {
				if !errors.Is(err, ErrClosed) {
					t.Fatalf("write after failed encode: %v, want ErrClosed", err)
				}
				rctx, rcancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer rcancel()
				if _, _, err := cli.ReadMessage(rctx); closeCode(err) != CloseAbnormal {
					t.Fatalf("peer saw %v, want 1006", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("connection should have survived: %v", err)
			}
			// Nothing of the abandoned message reached the wire: the first
			// message the peer sees is the second one.
			if _, got := mustRead(t, cli); string(got) != "second" {
				t.Fatalf("peer received %q", got)
			}
		})
	}
}

// dropExt is an Extension whose first Decode reports ErrClosed, as an
// extension closed while the connection is ending would.
type dropExt struct {
	xorExt
	calls atomic.Int32
}

func (d *dropExt) Decode(rsv byte, data []byte, maxSize int64) ([]byte, error) {
	if d.calls.Add(1) == 1 {
		return nil, ErrClosed
	}
	return d.xorExt.Decode(rsv, data, maxSize)
}

func TestDecodeErrClosedDropsMessageWithoutFailing(t *testing.T) {
	defer leakCheck(t)()
	srv, raw := rawPair(t, &dropExt{}, Options{})
	defer srv.CloseNow()
	defer raw.Close()

	var mu sync.Mutex
	var seen []Opcode
	go func() {
		br := newBufReader(raw)
		for {
			f, err := readRawErr(br)
			if err != nil {
				return
			}
			mu.Lock()
			seen = append(seen, f.op)
			mu.Unlock()
		}
	}()
	go func() {
		raw.Write(wire(true, rsv1, OpText, []byte("dropped"), true))
		raw.Write(wire(true, rsv1, OpText, []byte{'o' ^ 0x5a, 'k' ^ 0x5a}, true))
	}()
	if _, got := mustRead(t, srv); string(got) != "ok" {
		t.Fatalf("got %q, want the message after the dropped one", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 0 {
		t.Fatalf("server wrote frames %v; a dropped message must not fail the connection", seen)
	}
}

func TestDeflateLevelsRoundTrip(t *testing.T) {
	levels := map[string]int{
		"default":     0,
		"flate.-1":    flate.DefaultCompression,
		"best speed":  flate.BestSpeed,
		"huffman":     flate.HuffmanOnly,
		"best":        flate.BestCompression,
		"mid level 5": 5,
	}
	for name, level := range levels {
		t.Run(name, func(t *testing.T) {
			defer leakCheck(t)()
			o := DeflateOptions{Level: level}
			// Context takeover on in both directions (no parameters offered).
			srv, cli, hdr := deflatePair(t, o, "permessage-deflate", Options{}, Options{})
			defer srv.CloseNow()
			defer cli.CloseNow()
			if hdr != "permessage-deflate" {
				t.Fatalf("header %q", hdr)
			}
			payloads := testPayloads()
			for round := range 3 {
				for _, n := range []string{"text", "hello", "random", "zeros", "text", "empty"} {
					for _, dir := range []struct{ from, to *Conn }{{srv, cli}, {cli, srv}} {
						data := payloads[n]
						errc := make(chan error, 1)
						go func() { errc <- dir.from.WriteMessage(context.Background(), MessageBinary, data) }()
						_, got := mustRead(t, dir.to)
						if err := <-errc; err != nil {
							t.Fatalf("round %d %s: %v", round, n, err)
						}
						if !bytes.Equal(got, data) {
							t.Fatalf("round %d %s: mismatch", round, n)
						}
					}
				}
			}
		})
	}
}

func TestDeflateInvalidLevelPanics(t *testing.T) {
	t.Parallel()
	for _, level := range []int{-3, 10, 100} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("level %d did not panic", level)
				}
			}()
			DeflateNegotiator(DeflateOptions{Level: level})
		}()
	}
}

// TestDeflateCloseDoesNotShareBufferWithLastPayload checks that a payload
// handed out by Encode is not overwritten after the extension was closed and
// its compressor went back to the pool and was reused by another extension.
func TestDeflateCloseDoesNotShareBufferWithLastPayload(t *testing.T) {
	t.Parallel()
	a := bytes.Repeat([]byte("alpha alpha alpha "), 200)
	b := bytes.Repeat([]byte("BRAVO bravo 12345 "), 200)
	for range 100 {
		e1 := newDeflateExt(deflateParams{})
		payload, _, err := e1.Encode(OpText, a)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := append([]byte(nil), payload...)
		e1.Close() // the payload may still be on its way to the socket
		e2 := newDeflateExt(deflateParams{})
		if _, _, err := e2.Encode(OpText, b); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(payload, snapshot) {
			t.Fatal("payload of a closed extension was overwritten through the pool")
		}
		e2.Close()
	}
}

// TestDeflateCloseRacesWithWrites closes connections while writers are in
// the middle of compressing and sending, then keeps using the pooled
// compressors on fresh connections. Run with -race.
func TestDeflateCloseRacesWithWrites(t *testing.T) {
	defer leakCheck(t)()
	big := []byte(strings.Repeat("some compressible text 0123456789 ", 1500))
	for i := range 40 {
		a, b := net.Pipe()
		sext := newDeflateExt(deflateParams{sendNoTakeover: i%2 == 0})
		srv := NewConn(a, nil, RoleServer, Options{Extension: sext, CloseTimeout: 100 * time.Millisecond})
		cli := NewConn(b, nil, RoleClient, Options{Extension: newDeflateExt(deflateParams{recvNoTakeover: i%2 == 0}), MaxQueue: 4})

		var wg sync.WaitGroup
		for range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					if err := srv.WriteMessage(context.Background(), MessageBinary, big); err != nil {
						return
					}
				}
			}()
		}
		wg.Add(1)
		go func() { // reader on the peer, ends when the transport closes
			defer wg.Done()
			for {
				if _, _, err := cli.ReadMessage(context.Background()); err != nil {
					return
				}
			}
		}()
		time.Sleep(time.Duration(i%5) * time.Millisecond)
		if i%3 == 0 {
			cli.CloseNow()
		} else {
			srv.CloseNow()
		}
		wg.Wait()
		srv.CloseNow()
		cli.CloseNow()

		// The pooled compressors must still work for a new connection.
		s2, c2, _ := deflatePair(t, DeflateOptions{}, "permessage-deflate", Options{}, Options{})
		msg := fmt.Sprintf("after close %d %s", i, strings.Repeat("x", 100))
		mustWrite(t, s2, MessageText, []byte(msg))
		if _, got := mustRead(t, c2); string(got) != msg {
			t.Fatalf("iteration %d: got %q", i, got)
		}
		s2.CloseNow()
		c2.CloseNow()
	}
}
