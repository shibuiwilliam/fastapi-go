package wsproto

import (
	"bytes"
	"strings"
	"testing"
)

func benchPayloads() map[string][]byte {
	return map[string][]byte{
		"1KiB-json": []byte(strings.Repeat(`{"id":12345,"name":"item","tags":["a","b"]},`, 24)),
		"64KiB":     bytes.Repeat([]byte("The quick brown fox jumps over the lazy dog. "), 1500),
	}
}

func BenchmarkDeflateEncode(b *testing.B) {
	for name, data := range benchPayloads() {
		for _, takeover := range []bool{true, false} {
			label := name + "/takeover"
			if !takeover {
				label = name + "/no-takeover"
			}
			b.Run(label, func(b *testing.B) {
				ext := newDeflateExt(deflateParams{sendNoTakeover: !takeover})
				defer ext.Close()
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				for b.Loop() {
					if _, _, err := ext.Encode(OpText, data); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkDeflateDecode(b *testing.B) {
	for name, data := range benchPayloads() {
		for _, takeover := range []bool{true, false} {
			label := name + "/takeover"
			if !takeover {
				label = name + "/no-takeover"
			}
			b.Run(label, func(b *testing.B) {
				enc := newDeflateExt(deflateParams{sendNoTakeover: true})
				p, _, _ := enc.Encode(OpText, data)
				p = append([]byte(nil), p...)
				enc.Close()
				ext := newDeflateExt(deflateParams{recvNoTakeover: !takeover})
				defer ext.Close()
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				for b.Loop() {
					if _, err := ext.Decode(rsv1, p, -1); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkDeflateNewClose measures the per-connection cost of setting up and
// releasing the extension (the buffers come from pools).
func BenchmarkDeflateNewClose(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		ext, _, _ := DeflateNegotiator(DeflateOptions{})([]string{"permessage-deflate"})
		d := ext.(*deflateExt)
		d.Encode(OpText, []byte("hello"))
		d.Decode(rsv1, []byte{0xf2, 0x48, 0xcd, 0xc9, 0xc9, 0x07, 0x00}, -1)
		d.Close()
	}
}
