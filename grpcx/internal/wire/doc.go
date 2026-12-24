// Package wire is the protobuf codec of the code-first gRPC mode of grpcx
// (docs/design/grpc.md section 9.6). It converts Go structs to and from the
// protobuf wire format directly, with protowire and a plan that is compiled once
// per message type from the *schema.Type of the struct and the message
// descriptor that grpcx/internal/protogen generated for it. The hot path uses
// reflect.Value.Field with precomputed indexes and typed setters; it never reads
// a tag, a name or an interface value of a scalar.
//
// It has no FastAPI counterpart (FastAPI has no gRPC). What it validates is what
// the REST side validates: the constraint tags, the enum and Literal members, the
// Validate hooks, required, defaults and the text types are checked through
// schema, so a violation has the same error type and message as the 422 of a
// request with the same value; only its location differs (it starts with
// "message" instead of "body", and names protobuf fields).
//
// Decoding fails in two different ways. A wire failure (a truncated message, a
// bad varint, a length beyond the data, a string that is not UTF-8, nesting that
// is too deep) stops decoding and is returned as a *DecodeError. A value that does
// not fit its Go type or breaks a constraint is a validation error: decoding
// goes on and the errors are returned, in declaration order, beside the decoded
// value.
//
// dynamicpb is not used here; the tests use it as the independent peer that
// checks the codec against proto.Marshal and proto.Unmarshal.
package wire
