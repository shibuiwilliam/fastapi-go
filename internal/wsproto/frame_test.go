package wsproto

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAppendHeaderLengths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		n    int
		want []byte
	}{
		{0, []byte{0x82, 0x00}},
		{125, []byte{0x82, 125}},
		{126, []byte{0x82, 126, 0, 126}},
		{256, []byte{0x82, 126, 0x01, 0x00}},
		{65535, []byte{0x82, 126, 0xff, 0xff}},
		{65536, []byte{0x82, 127, 0, 0, 0, 0, 0, 1, 0, 0}},
	}
	for _, c := range cases {
		got := appendHeader(nil, true, 0, OpBinary, c.n, nil)
		if !bytes.Equal(got, c.want) {
			t.Errorf("n=%d: got % x want % x", c.n, got, c.want)
		}
		var h frameHeader
		if err := readHeader(bufio.NewReader(bytes.NewReader(got)), &h); err != nil {
			t.Fatalf("n=%d: %v", c.n, err)
		}
		if h.length != uint64(c.n) || !h.fin || h.op != OpBinary || h.masked {
			t.Errorf("n=%d: header %+v", c.n, h)
		}
	}
}

func TestRFC6455FrameExamples(t *testing.T) {
	t.Parallel()
	// RFC 6455 section 5.7.
	type ex struct {
		name   string
		wire   []byte
		server bool
		kind   eventKind
		data   string
	}
	cases := []ex{
		{"unmasked text", []byte{0x81, 0x05, 0x48, 0x65, 0x6c, 0x6c, 0x6f}, false, evMessage, "Hello"},
		{"masked text", []byte{0x81, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58}, true, evMessage, "Hello"},
		{"fragmented", []byte{0x01, 0x03, 0x48, 0x65, 0x6c, 0x80, 0x02, 0x6c, 0x6f}, false, evMessage, "Hello"},
		{"unmasked ping", []byte{0x89, 0x05, 0x48, 0x65, 0x6c, 0x6c, 0x6f}, false, evPing, "Hello"},
		{"masked pong", []byte{0x8a, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58}, true, evPong, "Hello"},
	}
	for _, c := range cases {
		d := newDecoder(c.wire, c.server, -1, 0)
		ev, err := d.next()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if ev.kind != c.kind || string(ev.data) != c.data {
			t.Errorf("%s: got kind=%v data=%q", c.name, ev.kind, ev.data)
		}
	}
	// 256 byte binary message and 64 KiB message.
	for _, n := range []int{256, 65536} {
		p := bytes.Repeat([]byte{0xab}, n)
		d := newDecoder(wire(true, 0, OpBinary, p, false), false, -1, 0)
		ev, err := d.next()
		if err != nil || ev.op != OpBinary || !bytes.Equal(ev.data, p) {
			t.Errorf("n=%d: ev=%v err=%v", n, ev.kind, err)
		}
	}
}

func TestMaskBytes(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(1, 2))
	for n := 0; n < 100; n++ {
		for pos := 0; pos < 4; pos++ {
			key := [4]byte{byte(rng.Uint32()), byte(rng.Uint32()), byte(rng.Uint32()), byte(rng.Uint32())}
			src := make([]byte, n)
			for i := range src {
				src[i] = byte(rng.Uint32())
			}
			want := make([]byte, n)
			for i := range src {
				want[i] = src[i] ^ key[(pos+i)&3]
			}
			got := append([]byte(nil), src...)
			next := maskBytes(key, pos, got)
			if !bytes.Equal(got, want) {
				t.Fatalf("n=%d pos=%d mismatch", n, pos)
			}
			if next != (pos+n)&3 {
				t.Fatalf("n=%d pos=%d: next=%d", n, pos, next)
			}
		}
	}
}

func TestDecoderViolations(t *testing.T) {
	t.Parallel()
	long := bytes.Repeat([]byte{'x'}, 126)
	cases := []struct {
		name    string
		wire    []byte
		rsvMask byte
		max     int64
		code    int
	}{
		{"unmasked client frame", wire(true, 0, OpText, []byte("a"), false), 0, -1, 1002},
		{"rsv1 without extension", wire(true, 0x40, OpText, []byte("a"), true), 0, -1, 1002},
		{"rsv2", wire(true, 0x20, OpText, []byte("a"), true), 0x40, -1, 1002},
		{"rsv3", wire(true, 0x10, OpText, []byte("a"), true), 0x40, -1, 1002},
		{"rsv on control", wire(true, 0x40, OpPing, nil, true), 0x40, -1, 1002},
		{"rsv on continuation", append(wire(false, 0, OpText, []byte("a"), true), wire(true, 0x40, OpContinuation, []byte("b"), true)...), 0x40, -1, 1002},
		{"reserved opcode 3", wire(true, 0, 3, nil, true), 0, -1, 1002},
		{"reserved opcode 7", wire(true, 0, 7, nil, true), 0, -1, 1002},
		{"reserved control 0xb", wire(true, 0, 0xb, nil, true), 0, -1, 1002},
		{"reserved control 0xf", wire(true, 0, 0xf, nil, true), 0, -1, 1002},
		{"fragmented ping", wire(false, 0, OpPing, nil, true), 0, -1, 1002},
		{"fragmented close", wire(false, 0, OpClose, nil, true), 0, -1, 1002},
		{"ping 126 bytes", wire(true, 0, OpPing, long, true), 0, -1, 1002},
		{"close 126 bytes", wire(true, 0, OpClose, long, true), 0, -1, 1002},
		{"continuation without start", wire(true, 0, OpContinuation, []byte("a"), true), 0, -1, 1002},
		{"new data inside fragmented", append(wire(false, 0, OpText, []byte("a"), true), wire(true, 0, OpText, []byte("b"), true)...), 0, -1, 1002},
		{"close 1 byte payload", wire(true, 0, OpClose, []byte{0x03}, true), 0, -1, 1002},
		{"close code 1005", wire(true, 0, OpClose, closePayload(1005, ""), true), 0, -1, 1002},
		{"close code 1006", wire(true, 0, OpClose, closePayload(1006, ""), true), 0, -1, 1002},
		{"close code 1004", wire(true, 0, OpClose, closePayload(1004, ""), true), 0, -1, 1002},
		{"close code 999", wire(true, 0, OpClose, closePayload(999, ""), true), 0, -1, 1002},
		{"close code 2999", wire(true, 0, OpClose, closePayload(2999, ""), true), 0, -1, 1002},
		{"close code 5000", wire(true, 0, OpClose, closePayload(5000, ""), true), 0, -1, 1002},
		{"close code 0", wire(true, 0, OpClose, closePayload(0, ""), true), 0, -1, 1002},
		{"close invalid utf8 reason", wire(true, 0, OpClose, closePayload(1000, "\xff"), true), 0, -1, 1007},
		{"text invalid utf8", wire(true, 0, OpText, []byte{0xff}, true), 0, -1, 1007},
		{"text truncated rune", wire(true, 0, OpText, []byte{0xe2, 0x82}, true), 0, -1, 1007},
		{"text overlong", wire(true, 0, OpText, []byte{0xc0, 0x80}, true), 0, -1, 1007},
		{"text surrogate", wire(true, 0, OpText, []byte{0xed, 0xa0, 0x80}, true), 0, -1, 1007},
		{"text invalid in first fragment", append(wire(false, 0, OpText, []byte{0xff}, true), wire(true, 0, OpContinuation, []byte("ok"), true)...), 0, -1, 1007},
		{"text rune split then invalid", append(wire(false, 0, OpText, []byte{0xe2, 0x82}, true), wire(true, 0, OpContinuation, []byte{0x41}, true)...), 0, -1, 1007},
		{"too big single", wire(true, 0, OpBinary, []byte("123456"), true), 0, 5, 1009},
		{"too big fragments", append(wire(false, 0, OpBinary, []byte("123"), true), wire(true, 0, OpContinuation, []byte("456"), true)...), 0, 5, 1009},
		{"too big by header only", append([]byte{0x82, 0xff, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, testKey[:]...), 0, 1 << 20, 1009},
		{"msb set in 64-bit length", append([]byte{0x82, 0xff, 0x80, 0, 0, 0, 0, 0, 0, 0}, testKey[:]...), 0, -1, 1002},
		{"non-minimal 16-bit length", append([]byte{0x82, 0xfe, 0, 5}, append(testKey[:], 1, 2, 3, 4, 5)...), 0, -1, 1002},
		{"non-minimal 64-bit length", append([]byte{0x82, 0xff, 0, 0, 0, 0, 0, 0, 0, 5}, append(testKey[:], 1, 2, 3, 4, 5)...), 0, -1, 1002},
	}
	for _, c := range cases {
		d := newDecoder(c.wire, true, c.max, c.rsvMask)
		var err error
		for err == nil {
			_, err = d.next()
		}
		var ce *CloseError
		if !errors.As(err, &ce) || ce.Code != c.code {
			t.Errorf("%s: got err %v, want close code %d", c.name, err, c.code)
		}
	}
}

func TestDecoderFragmentationWithInterleavedControl(t *testing.T) {
	t.Parallel()
	var w []byte
	w = append(w, wire(false, 0, OpText, []byte("Hel"), true)...)
	w = append(w, wire(true, 0, OpPing, []byte("p"), true)...)
	w = append(w, wire(false, 0, OpContinuation, []byte("lo, "), true)...)
	w = append(w, wire(true, 0, OpContinuation, []byte("世界"), true)...)
	w = append(w, wire(true, 0, OpClose, closePayload(1001, "bye"), true)...)
	d := newDecoder(w, true, -1, 0)
	ev, err := d.next()
	if err != nil || ev.kind != evPing || string(ev.data) != "p" {
		t.Fatalf("ping: %+v %v", ev, err)
	}
	ev, err = d.next()
	if err != nil || ev.kind != evMessage || ev.op != OpText || string(ev.data) != "Hello, 世界" {
		t.Fatalf("message: %+v %v", ev, err)
	}
	ev, err = d.next()
	if err != nil || ev.kind != evClose || ev.code != 1001 || ev.reason != "bye" {
		t.Fatalf("close: %+v %v", ev, err)
	}
}

func TestDecoderCloseNoPayload(t *testing.T) {
	t.Parallel()
	d := newDecoder(wire(true, 0, OpClose, nil, true), true, -1, 0)
	ev, err := d.next()
	if err != nil || ev.kind != evClose || ev.code != CloseNoStatus {
		t.Fatalf("got %+v %v", ev, err)
	}
}

func TestDecoderValidCloseCodes(t *testing.T) {
	t.Parallel()
	for _, code := range []int{1000, 1001, 1002, 1003, 1007, 1008, 1009, 1010, 1011, 1012, 1013, 1014, 3000, 3999, 4000, 4999} {
		d := newDecoder(wire(true, 0, OpClose, closePayload(code, "r"), true), true, -1, 0)
		ev, err := d.next()
		if err != nil || ev.code != code {
			t.Errorf("code %d: %+v %v", code, ev, err)
		}
	}
}

func TestDecoderTruncated(t *testing.T) {
	t.Parallel()
	full := wire(true, 0, OpText, []byte("hello world"), true)
	for i := 0; i < len(full); i++ {
		d := newDecoder(full[:i], true, -1, 0)
		_, err := d.next()
		if i == 0 {
			if !errors.Is(err, io.EOF) {
				t.Errorf("i=0: %v", err)
			}
			continue
		}
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("i=%d: %v", i, err)
		}
	}
}

func TestDecoderRSVAllowedWithExtension(t *testing.T) {
	t.Parallel()
	d := newDecoder(wire(true, 0x40, OpBinary, []byte{1, 2, 3}, true), true, -1, 0x40)
	ev, err := d.next()
	if err != nil || ev.rsv != 0x40 || !bytes.Equal(ev.data, []byte{1, 2, 3}) {
		t.Fatalf("%+v %v", ev, err)
	}
	// Text with RSV1: UTF-8 validation is deferred to the extension layer.
	d = newDecoder(wire(true, 0x40, OpText, []byte{0xff}, true), true, -1, 0x40)
	if _, err := d.next(); err != nil {
		t.Fatalf("compressed text must not be validated by the decoder: %v", err)
	}
}

func TestDecoderClientRoleRejectsMasked(t *testing.T) {
	t.Parallel()
	d := newDecoder(wire(true, 0, OpText, []byte("a"), true), false, -1, 0)
	_, err := d.next()
	if closeCode(err) != 1002 {
		t.Fatalf("got %v", err)
	}
}

func TestLargeFrameChunkedRead(t *testing.T) {
	t.Parallel()
	p := []byte(strings.Repeat("0123456789", 300000)) // 3 MB
	d := newDecoder(wire(true, 0, OpBinary, p, true), true, -1, 0)
	ev, err := d.next()
	if err != nil || !bytes.Equal(ev.data, p) {
		t.Fatalf("err=%v len=%d", err, len(ev.data))
	}
}

// An invalid UTF-8 sequence fails the connection when its bytes have arrived,
// before the rest of the frame does (RFC 6455 section 8.1; Autobahn 6.4.3 and
// 6.4.4 send one frame in three chops and expect the second to be rejected).
func TestDecoderUTF8FailsFastInsideFrame(t *testing.T) {
	t.Parallel()
	part1 := []byte("\xce\xba\xe1\xbd\xb9\xcf\x83\xce\xbc\xce\xb5")
	part2 := []byte("\xf4\x90\x80\x80") // above U+10FFFF
	part3 := []byte("edited")
	payload := slices.Concat(part1, part2, part3)
	frame := wire(true, 0, OpText, payload, true)
	headerLen := len(frame) - len(payload)

	pr, pw := io.Pipe()
	defer pr.Close()
	d := newFrameDecoder(bufio.NewReader(pr), true, -1, 0)
	done := make(chan error, 1)
	go func() { _, err := d.next(); done <- err }()

	if _, err := pw.Write(frame[:headerLen+len(part1)]); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("a valid prefix ended the read: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := pw.Write(frame[headerLen+len(part1) : headerLen+len(part1)+len(part2)]); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if code := closeCode(err); code != CloseInvalidPayload {
			t.Fatalf("err = %v (code %d), want 1007", err, code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the invalid sequence was not rejected before the end of the frame")
	}
	_ = pw.Close()
}
