package wire

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
)

// MaxDepth is the deepest nesting of messages (and of google.protobuf.Value)
// that Decode accepts by default (see Limits.MaxDepth) and that Append accepts; it
// is protobuf-go's default recursion limit.
const MaxDepth = protowire.DefaultRecursionLimit

// The default limit on the Go memory a Decode call may make: MemoryFloor plus
// MaxExpansion times the size of the message (see Limits). A message whose elements
// take a few bytes on the wire (an empty message is two) but a lot of memory as Go
// values would otherwise turn a 4 MiB request into gigabytes. The sizes are those of
// the Go values of lists, maps and pointers, of the positions and errors that are
// kept, and of the pieces of a Value, not of strings and bytes (which are as long as
// the message).
const (
	MemoryFloor  = 4 << 20
	MaxExpansion = 64
)

// ErrExpansion is the cause of the DecodeError that Decode returns for a message that
// would take more Go memory than the limit allows.
var ErrExpansion = errors.New("the decoded message would take too much memory")

var errExpansion error = &DecodeError{Detail: ErrExpansion.Error(), Err: ErrExpansion}

// Overheads (bytes) of a map entry and a set element beyond the sizes of their
// key and value, and of the pieces of a google.protobuf.Value, measured with
// runtime.MemStats on messages of 50000 elements of each shape (the sizes of Go
// 1.25 and 1.26 on 64-bit platforms): a Value is a slot of 16 bytes in its list or
// map and a boxed number, string header or map or slice header (8 to 24); a Struct
// is a map header (48 bytes) and, for its first entry, a group of eight slots
// (264); a ListValue is a boxed slice header.
const (
	mapEntryOverhead = 48
	setEntryOverhead = 32
	valueOverhead    = 48
	structOverhead   = 48
	mapGroupCost     = 264
	listOverhead     = 24
)

// LocPrefix is the first element of the location of every validation error that
// Decode reports (REST uses "body").
const LocPrefix = "message"

// DecodeError is a failure to read the wire format: the data is not a valid
// protobuf message (or it is more than the decoder may build). grpcx answers a
// DecodeError of Decode with codes.Internal and the text "grpc: failed to unmarshal
// the received message: " followed by Error (the code and the prefix of grpc-go's
// own codec failure).
type DecodeError struct {
	// Detail says what is wrong, for example "unexpected EOF" or "invalid UTF-8
	// in the string field items.name".
	Detail string
	// Err is the cause, if there is one.
	Err error
}

// Error implements error. It starts with the text protobuf-go uses for the same
// failure.
func (e *DecodeError) Error() string {
	if e.Detail == "" {
		return "proto: cannot parse invalid wire-format data"
	}
	return "proto: cannot parse invalid wire-format data: " + e.Detail
}

// Unwrap returns the cause.
func (e *DecodeError) Unwrap() error { return e.Err }

// IsDecodeError reports whether err is (or wraps) a *DecodeError.
func IsDecodeError(err error) bool {
	var we *DecodeError
	return errors.As(err, &we)
}

// parseError turns the negative result of a protowire Consume function into a
// DecodeError.
func parseError(n int) error {
	err := protowire.ParseError(n)
	return &DecodeError{Detail: err.Error(), Err: err}
}

func decodeErrorf(format string, args ...any) error {
	return &DecodeError{Detail: fmt.Sprintf(format, args...)}
}

// EncodeError is a failure to write a value as a message: a nil element of a
// list, a string that is not UTF-8, a timestamp out of range, nesting that is too
// deep. grpcx reports it as a response that does not match its model.
type EncodeError struct {
	// Msg says what is wrong.
	Msg string
}

// Error implements error.
func (e *EncodeError) Error() string { return "grpcx: cannot encode the message: " + e.Msg }

func encodeErrorf(format string, args ...any) error {
	return &EncodeError{Msg: fmt.Sprintf(format, args...)}
}
