package transport

import (
	"bytes"
	"encoding/binary"
	"io"
	"runtime"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func frame(flag byte, payload string) []byte {
	b := make([]byte, 5, 5+len(payload))
	b[0] = flag
	binary.BigEndian.PutUint32(b[1:], uint32(len(payload)))
	return append(b, payload...)
}

func TestReadFrame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		in         []byte
		max        int
		wantFlag   bool
		wantBody   string
		wantErr    error // compared with ==
		wantCode   codes.Code
		wantMsg    string
		wantRemain int // bytes of the reader that must be left unread
	}{
		{name: "message", in: frame(0, "abc"), max: 100, wantBody: "abc"},
		{name: "compressed flag", in: frame(1, "abc"), max: 100, wantFlag: true, wantBody: "abc"},
		{name: "empty message", in: frame(0, ""), max: 100},
		{name: "clean end", in: nil, max: 100, wantErr: io.EOF},
		{name: "cut header", in: []byte{0, 0, 0}, max: 100, wantErr: io.ErrUnexpectedEOF},
		{name: "cut body", in: frame(0, "abcdef")[:8], max: 100, wantErr: io.ErrUnexpectedEOF},
		{
			name: "over the limit is rejected without reading the body", in: frame(0, "0123456789"), max: 4,
			wantCode: codes.ResourceExhausted, wantMsg: "grpc: received message larger than max (10 vs. 4)", wantRemain: 10,
		},
		{name: "exactly the limit", in: frame(0, "0123"), max: 4, wantBody: "0123"},
		{name: "unknown flag", in: frame(2, "x"), max: 100, wantCode: codes.Internal, wantMsg: "grpc: received unexpected payload format 2", wantRemain: 1},
		{name: "huge claim, tiny body", in: append([]byte{0, 0x7f, 0xff, 0xff, 0xff}, "tiny"...), max: 1<<31 - 1, wantErr: io.ErrUnexpectedEOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := bytes.NewReader(tt.in)
			var hdr [5]byte
			compressed, body, err := ReadFrame(r, &hdr, nil, tt.max)
			switch {
			case tt.wantErr != nil:
				if err != tt.wantErr {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			case tt.wantCode != codes.OK:
				st, _ := status.FromError(err)
				if st.Code() != tt.wantCode || st.Message() != tt.wantMsg {
					t.Fatalf("err = %v, want code %v message %q", err, tt.wantCode, tt.wantMsg)
				}
				if r.Len() != tt.wantRemain {
					t.Errorf("%d bytes left unread, want %d", r.Len(), tt.wantRemain)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if compressed != tt.wantFlag || string(body) != tt.wantBody {
				t.Errorf("got (%v, %q), want (%v, %q)", compressed, body, tt.wantFlag, tt.wantBody)
			}
		})
	}
}

// A client that claims a huge message must not make the server allocate it up front.
func TestReadFrameDoesNotTrustTheLength(t *testing.T) {
	in := append([]byte{0, 0x7f, 0xff, 0xff, 0xff}, strings.Repeat("x", 1000)...)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var hdr [5]byte
	_, _, err := ReadFrame(bytes.NewReader(in), &hdr, nil, 1<<31-1)
	runtime.ReadMemStats(&after)
	if err != io.ErrUnexpectedEOF {
		t.Fatalf("err = %v", err)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 4<<20 {
		t.Errorf("allocated %d bytes for a 1000 byte body", got)
	}
}

func TestReadFrameReusesTheBuffer(t *testing.T) {
	t.Parallel()
	var hdr [5]byte
	buf := make([]byte, 0, 64)
	_, body, err := ReadFrame(bytes.NewReader(frame(0, "hello")), &hdr, buf, 100)
	if err != nil {
		t.Fatal(err)
	}
	if &body[0] != &buf[:1][0] {
		t.Error("the supplied buffer was not used")
	}
}

func FuzzReadFrame(f *testing.F) {
	f.Add(frame(0, "abc"), uint16(100))
	f.Add(frame(1, ""), uint16(0))
	f.Add([]byte{0, 0xff, 0xff, 0xff, 0xff}, uint16(10))
	f.Add([]byte{9}, uint16(10))
	f.Add(append(frame(0, "one"), frame(0, "two")...), uint16(10))
	f.Fuzz(func(t *testing.T, in []byte, limit uint16) {
		r := bytes.NewReader(in)
		var hdr [5]byte
		var rest []byte
		for {
			compressed, body, err := ReadFrame(r, &hdr, nil, int(limit))
			if err != nil {
				return
			}
			if len(body) > int(limit) {
				t.Fatalf("a %d byte message passed a limit of %d", len(body), limit)
			}
			// What was read must be what the header says.
			if int(binary.BigEndian.Uint32(hdr[1:])) != len(body) {
				t.Fatalf("header says %d, body is %d", binary.BigEndian.Uint32(hdr[1:]), len(body))
			}
			_ = compressed
			rest = append(rest, body...)
			if len(rest) > len(in) {
				t.Fatal("read more than there was")
			}
		}
	})
}
