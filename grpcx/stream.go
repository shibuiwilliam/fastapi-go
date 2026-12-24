package grpcx

import (
	"errors"
	"io"
	"iter"
	"reflect"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Stream is the stream of a bidirectional method (BidiStream): the handler receives the
// request messages with Recv or All and sends responses with Send. Recv and Send may be called
// from different goroutines at the same time; two goroutines may not call Send at once, nor
// Recv (the rule of grpc.ServerStream). It has no FastAPI counterpart.
type Stream[Req, Res any] struct {
	ss  grpc.ServerStream
	req *wire.Message
	out *wire.Message
	// recv is the state of the receiving side (only the goroutine that receives touches it).
	recv recvState
}

// recvState counts the messages received so far (a validation error says which message it is)
// and keeps the failure that ended the stream: after the wire failed (a message that is not
// protobuf, a closed connection) every later receive returns that failure, and does not read on.
type recvState struct {
	n      int
	failed error
}

// Recv returns the next request message. At the end of the request (the client closed its
// side) the error is io.EOF. A message that fails validation comes as the error, a
// fastapi.ValidationException (a *fastapi.RequestValidationError by errors.As), and the next
// call reads the next message. A failure of the wire (the client went away, a message that is
// not protobuf) is a status error, and the stream is over: every later call returns the same
// error without reading on.
func (s *Stream[Req, Res]) Recv() (Req, error) { return recvMessage[Req](s.ss, s.req, &s.recv) }

// All is the sequence of the request messages: it calls Recv until the end of the request
// (io.EOF ends the sequence without an error). An invalid message comes as (zero, error) and
// the sequence goes on when the loop does; a failure of the wire ends it after its error.
func (s *Stream[Req, Res]) All() iter.Seq2[Req, error] {
	return func(yield func(Req, error) bool) {
		for {
			v, err := s.Recv()
			if err == io.EOF { //nolint:errorlint // the end of the stream, by value as grpc-go returns it
				return
			}
			if err != nil {
				if !yield(v, err) || !isValidationError(err) {
					return
				}
				continue
			}
			if !yield(v, nil) {
				return
			}
		}
	}
}

// Send validates m against the tags of its type and sends it as one response message. A
// message that breaks its constraints is not sent: the error is a
// *fastapi.ResponseValidationError (returned from the handler it is Internal). An error of the
// transport (the client is gone) is a status error.
func (s *Stream[Req, Res]) Send(m Res) error {
	return sendMessage(s.ss, s.out, reflect.ValueOf(&m).Elem())
}

// receiver is the value that the transport reads a request message into: it decodes the bytes
// itself with the compiled plan (transport.Unmarshaler), so no protobuf message type is
// involved. The decoding failures are kept here and not returned, so that the handler maps them
// the same way on both transports (grpc-go's own transport would wrap an error of the codec).
type receiver struct {
	plan   *wire.Message
	target reflect.Value
	errs   []schema.ErrorDetail
	err    error
}

var _ transport.Unmarshaler = (*receiver)(nil)

// UnmarshalWire implements transport.Unmarshaler.
func (r *receiver) UnmarshalWire(b []byte) error {
	r.errs, r.err = r.plan.Decode(b, r.target)
	return nil
}

// encoded is a response message that is encoded already, to be written by the transport.
type encoded struct{ b []byte }

var _ transport.Marshaler = (*encoded)(nil)

// AppendWire implements transport.Marshaler.
func (e *encoded) AppendWire(dst []byte) ([]byte, error) { return append(dst, e.b...), nil }

// decodeStatus is the status of a request message that is not valid protobuf: Internal with the
// text of grpc-go's own failure, or ResourceExhausted for a message that would take too much
// memory to decode.
func decodeStatus(err error) error {
	if errors.Is(err, wire.ErrExpansion) {
		return status.Error(codes.ResourceExhausted, "grpc: "+wire.ErrExpansion.Error())
	}
	return status.Errorf(codes.Internal, "grpc: failed to unmarshal the received message: %v", err)
}

// recvMessage reads and decodes the next request message of a stream into a new T. A failure
// of the wire is kept in st and returned by every later call (the stream is over; a message
// that fails validation is not a failure of the wire). The validation error knows which message
// of the call it is.
func recvMessage[T any](ss grpc.ServerStream, plan *wire.Message, st *recvState) (T, error) {
	var zero T
	if st.failed != nil {
		return zero, st.failed
	}
	var v T
	target := reflect.ValueOf(&v).Elem()
	if target.Kind() == reflect.Pointer {
		target.Set(reflect.New(target.Type().Elem()))
	}
	rx := &receiver{plan: plan, target: target}
	if err := ss.RecvMsg(rx); err != nil {
		if err != io.EOF { //nolint:errorlint // the end of the stream, by value as grpc-go returns it
			st.failed = err
		}
		return zero, err
	}
	st.n++
	if rx.err != nil {
		st.failed = decodeStatus(rx.err)
		return zero, st.failed
	}
	if len(rx.errs) > 0 {
		return zero, newInputError(plan.Descriptor(), rx.errs, st.n, len(rx.errs))
	}
	return v, nil
}

// responseLoc is the location that the errors of a response start with (REST: "response").
var responseLoc = schema.Loc{"response"}

// encodeMessage validates the response message v (a struct, or a pointer to one) against its
// plan and encodes it. A nil pointer, a value that breaks a constraint and a value that has no
// wire form are *fastapi.ResponseValidationError, as for a REST response.
func encodeMessage(plan *wire.Message, v reflect.Value) (*encoded, error) {
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return nil, fastapi.NewResponseValidationError([]schema.ErrorDetail{{
			Type: "missing", Loc: responseLoc, Msg: "Field required",
		}}, nil)
	}
	if errs := plan.Check(v, responseLoc); len(errs) > 0 {
		return nil, fastapi.NewResponseValidationError(errs, nil)
	}
	b, err := plan.Append(make([]byte, 0, 64), v)
	if err != nil {
		var ee *wire.EncodeError
		msg := err.Error()
		if errors.As(err, &ee) {
			msg = ee.Msg
		}
		return nil, fastapi.NewResponseValidationError([]schema.ErrorDetail{{
			Type: "value_error", Loc: responseLoc, Msg: msg,
		}}, nil)
	}
	return &encoded{b: b}, nil
}

// sendMessage validates, encodes and sends one message of a stream.
func sendMessage(ss grpc.ServerStream, plan *wire.Message, v reflect.Value) error {
	enc, err := encodeMessage(plan, v)
	if err != nil {
		return err
	}
	return ss.SendMsg(enc)
}
