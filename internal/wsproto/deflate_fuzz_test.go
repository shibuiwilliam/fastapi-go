package wsproto

import (
	"bytes"
	"testing"
)

// FuzzDeflateDecode feeds arbitrary bytes to the decompressor. It must never
// panic, never produce more than the limit, and succeed on its own output.
func FuzzDeflateDecode(f *testing.F) {
	f.Add([]byte{0xf2, 0x48, 0xcd, 0xc9, 0xc9, 0x07, 0x00}, uint16(100), false)
	f.Add([]byte{0xf2, 0x00, 0x11, 0x00, 0x00}, uint16(100), true)
	f.Add([]byte{0xf3, 0x48, 0xcd, 0xc9, 0xc9, 0x07, 0x00, 0x00}, uint16(5), false)
	f.Add([]byte{0x00}, uint16(0), false)
	f.Add([]byte{0x00, 0x05, 0x00, 0xfa, 0xff, 0x48, 0x65, 0x6c, 0x6c, 0x6f, 0x00}, uint16(10), true)
	f.Add([]byte{0x07, 0xff, 0xff}, uint16(10), false)
	f.Add(bytes.Repeat([]byte{0xff}, 100), uint16(1000), false)
	f.Fuzz(func(t *testing.T, data []byte, limit uint16, takeover bool) {
		ext := newDeflateExt(deflateParams{recvNoTakeover: !takeover})
		defer ext.Close()
		// Two rounds so that the sliding window carries over.
		for range 2 {
			out, err := ext.Decode(rsv1, data, int64(limit))
			if err != nil {
				continue
			}
			if len(out) > int(limit) {
				t.Fatalf("output %d exceeds limit %d", len(out), limit)
			}
		}
		// Round trip: whatever we compress must decompress to the same bytes.
		enc := newDeflateExt(deflateParams{sendNoTakeover: !takeover})
		defer enc.Close()
		p, rsv, err := enc.Encode(OpBinary, data)
		if err != nil {
			t.Fatal(err)
		}
		dec := newDeflateExt(deflateParams{recvNoTakeover: !takeover})
		defer dec.Close()
		got, err := dec.Decode(rsv|rsv1, append([]byte(nil), p...), -1)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("round trip failed: %v", err)
		}
	})
}

// FuzzDeflateNegotiate checks that arbitrary offers never panic and that an
// accepted offer yields a header we would accept back.
func FuzzDeflateNegotiate(f *testing.F) {
	f.Add("permessage-deflate; client_max_window_bits")
	f.Add("permessage-deflate; server_max_window_bits=10, permessage-deflate")
	f.Add(`x-foo; a="b, c", permessage-deflate;server_max_window_bits="9"`)
	f.Add("")
	f.Add(";;;,,,==\"")
	f.Fuzz(func(t *testing.T, offer string) {
		ext, hdr, err := DeflateNegotiator(DeflateOptions{})([]string{offer})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ext == nil {
			if hdr != "" {
				t.Fatalf("declined with header %q", hdr)
			}
			return
		}
		defer ext.(*deflateExt).Close()
		if hdr == "" || hdr[:len("permessage-deflate")] != "permessage-deflate" {
			t.Fatalf("bad header %q", hdr)
		}
		// The response must itself parse as a valid single offer.
		ext2, _, _ := DeflateNegotiator(DeflateOptions{})([]string{hdr})
		if ext2 == nil {
			t.Fatalf("response %q not acceptable", hdr)
		}
		ext2.(*deflateExt).Close()
	})
}
