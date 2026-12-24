package transport

import (
	"errors"
	"io"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// rawIn is a receiving value that reads the bytes itself (Unmarshaler).
type rawIn struct {
	got []byte
	err error
}

func (r *rawIn) UnmarshalWire(b []byte) error {
	r.got = append([]byte(nil), b...)
	return r.err
}

// rawOut is a value that writes its own bytes (Marshaler).
type rawOut struct {
	b   []byte
	err error
}

func (r rawOut) AppendWire(dst []byte) ([]byte, error) {
	if r.err != nil {
		return dst, r.err
	}
	return append(dst, r.b...), nil
}

func TestRecvIntoAnUnmarshaler(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, newReq("/svc/M", append(frame(0, "abc"), frame(0, "de")...)))
	var in rawIn
	if err := c.Recv(&in); err != nil || string(in.got) != "abc" {
		t.Fatalf("Recv = %q, %v", in.got, err)
	}
	if err := c.Recv(&in); err != nil || string(in.got) != "de" {
		t.Fatalf("second Recv = %q, %v", in.got, err)
	}
	if err := c.Recv(&in); err != io.EOF {
		t.Fatalf("third Recv = %v, want io.EOF", err)
	}
}

// The error of UnmarshalWire fails the call with Internal and the grpc-go text.
func TestRecvWrapsTheErrorOfAnUnmarshaler(t *testing.T) {
	t.Parallel()
	c, _ := accept(t, newReq("/svc/M", frame(0, "abc")))
	err := c.Recv(&rawIn{err: errors.New("bad bytes")})
	st, _ := status.FromError(err)
	if st.Code() != codes.Internal || st.Message() != "grpc: failed to unmarshal the received message: bad bytes" {
		t.Errorf("status = %v", st)
	}
}

func TestSendAMarshaler(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/M", nil))
	if err := c.Send(rawOut{b: []byte("xyz")}); err != nil {
		t.Fatal(err)
	}
	c.Finish(status.New(codes.OK, ""))
	if got, want := rec.Body.Bytes(), frame(0, "xyz"); string(got) != string(want) {
		t.Errorf("body = %x, want %x", got, want)
	}
}

// The error of AppendWire fails the Send with Internal, and nothing is written.
func TestSendWrapsTheErrorOfAMarshaler(t *testing.T) {
	t.Parallel()
	c, rec := accept(t, newReq("/svc/M", nil))
	err := c.Send(rawOut{err: errors.New("no wire form")})
	st, _ := status.FromError(err)
	if st.Code() != codes.Internal || st.Message() != "grpc: error while marshaling: no wire form" {
		t.Errorf("status = %v", st)
	}
	if rec.Body.Len() != 0 {
		t.Error("nothing may be written for a message that failed to marshal")
	}
}

// The limit of the send size counts the bytes that the Marshaler wrote.
func TestSendMarshalerOverTheLimit(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	c := Accept(rec, newReq("/svc/M", nil), Config{MaxRecvMsgSize: 100, MaxSendMsgSize: 4})
	defer c.Close()
	st, _ := status.FromError(c.Send(rawOut{b: []byte("12345678")}))
	if st.Code() != codes.ResourceExhausted {
		t.Errorf("status = %v", st)
	}
}
