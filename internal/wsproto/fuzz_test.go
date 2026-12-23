package wsproto

import (
	"errors"
	"io"
	"testing"
	"unicode/utf8"
)

func FuzzDecoder(f *testing.F) {
	f.Add(wire(true, 0, OpText, []byte("Hello"), true), true)
	f.Add([]byte{0x81, 0x05, 0x48, 0x65, 0x6c, 0x6c, 0x6f}, false)
	f.Add(append(wire(false, 0, OpText, []byte("Hel"), true), wire(true, 0, OpContinuation, []byte("lo"), true)...), true)
	f.Add(wire(true, 0, OpClose, closePayload(1000, "bye"), true), true)
	f.Add(wire(true, 0, OpPing, []byte("p"), true), true)
	f.Add(wire(true, 0x40, OpBinary, []byte{1, 2, 3}, true), true)
	f.Add([]byte{0x82, 0xff, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 2, 3, 4}, true)
	f.Fuzz(func(t *testing.T, data []byte, server bool) {
		const maxSize = 1 << 16
		d := newDecoder(data, server, maxSize, rsv1)
		for i := 0; i < len(data)+2; i++ {
			ev, err := d.next()
			if err != nil {
				var ce *CloseError
				if errors.As(err, &ce) {
					if !validCloseCode(ce.Code) {
						t.Fatalf("decoder produced unsendable code %d", ce.Code)
					}
					if len(ce.Reason) > 123 {
						t.Fatalf("reason too long")
					}
				} else if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("unexpected error type %T: %v", err, err)
				}
				return
			}
			switch ev.kind {
			case evMessage:
				if len(ev.data) > maxSize {
					t.Fatalf("message exceeds max: %d", len(ev.data))
				}
				if ev.op == OpText && ev.rsv == 0 && !utf8.Valid(ev.data) {
					t.Fatalf("invalid utf-8 text delivered")
				}
			case evPing, evPong:
				if len(ev.data) > 125 {
					t.Fatalf("control payload too long")
				}
			case evClose:
				if ev.code != CloseNoStatus && !validCloseCode(ev.code) {
					t.Fatalf("invalid close code %d delivered", ev.code)
				}
			}
		}
	})
}

func FuzzMaskBytes(f *testing.F) {
	f.Add([]byte("hello world, this is a test"), byte(1), byte(2), byte(3), byte(4), 0)
	f.Fuzz(func(t *testing.T, p []byte, k0, k1, k2, k3 byte, pos int) {
		key := [4]byte{k0, k1, k2, k3}
		pos &= 3
		want := make([]byte, len(p))
		for i := range p {
			want[i] = p[i] ^ key[(pos+i)&3]
		}
		got := append([]byte(nil), p...)
		maskBytes(key, pos, got)
		if string(got) != string(want) {
			t.Fatal("mismatch")
		}
		maskBytes(key, pos, got)
		if string(got) != string(p) {
			t.Fatal("not an involution")
		}
	})
}

func FuzzUTF8Validator(f *testing.F) {
	f.Add([]byte("héllo"), 2)
	f.Fuzz(func(t *testing.T, p []byte, split int) {
		if split < 0 {
			split = -split
		}
		if len(p) > 0 {
			split %= len(p) + 1
		} else {
			split = 0
		}
		var v utf8Validator
		ok := v.write(p[:split]) && v.write(p[split:]) && v.complete()
		if ok != utf8.Valid(p) {
			t.Fatalf("got %v want %v for %q split %d", ok, utf8.Valid(p), p, split)
		}
	})
}
