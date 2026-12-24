package transport

import (
	"bytes"
	"math/rand"
	"testing"
	"unicode/utf8"
)

// The expected values are the ones grpc-go v1.84.1 produces (internal/transport.encodeGrpcMessage).
func TestEncodeMessage(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"", ""},
		{"plain text, 100 chars ~!", "plain text, 100 chars ~!"},
		{"100%", "100%25"},
		{"\t\ntest", "%09%0Atest"},
		{"smile ☺", "smile %E2%98%BA"},
		{"bad \U0001F608", "bad %F0%9F%98%88"},
		{"bad \xff byte", "bad %EF%BF%BD byte"},
		{"\x7f", "%7F"},
	}
	for _, tt := range tests {
		if got := EncodeMessage(tt.in); got != tt.want {
			t.Errorf("EncodeMessage(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMessageRoundTrip(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(1))
	for range 500 {
		b := make([]byte, rng.Intn(40))
		for i := range b {
			b[i] = byte(rng.Intn(256))
		}
		s := string(bytes.ToValidUTF8(b, []byte("�")))
		if !utf8.ValidString(s) {
			t.Fatal("test bug")
		}
		if got := DecodeMessage(EncodeMessage(s)); got != s {
			t.Fatalf("round trip of %q gave %q", s, got)
		}
	}
}

func TestBinHeader(t *testing.T) {
	t.Parallel()
	in := []byte{0x0a, 0x0b, 0x0a, 0x0b, 0x0a, 0x0b, 0xff}
	enc := EncodeBinHeader(in)
	if enc != "CgsKCwoL/w" {
		t.Fatalf("EncodeBinHeader = %q (want unpadded standard base64)", enc)
	}
	for _, s := range []string{enc, enc + "="} { // padded and unpadded are both accepted
		got, err := DecodeBinHeader(s)
		if err != nil || !bytes.Equal(got, in) {
			t.Errorf("DecodeBinHeader(%q) = %v, %v", s, got, err)
		}
	}
	if _, err := DecodeBinHeader("!!!"); err == nil {
		t.Error("DecodeBinHeader accepted garbage")
	}
}

func FuzzMessageRoundTrip(f *testing.F) {
	for _, s := range []string{"", "plain", "100%", "\t\n", "☺ \U0001F608", "%", "%%41", "%4"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		enc := EncodeMessage(s)
		for i := 0; i < len(enc); i++ {
			if enc[i] < ' ' || enc[i] > '~' {
				t.Fatalf("EncodeMessage(%q) = %q has a byte outside printable ASCII", s, enc)
			}
		}
		if utf8.ValidString(s) { // invalid bytes become U+FFFD per byte; only valid input must round-trip
			if got := DecodeMessage(enc); got != s {
				t.Fatalf("round trip of %q gave %q", s, got)
			}
		}
	})
}
