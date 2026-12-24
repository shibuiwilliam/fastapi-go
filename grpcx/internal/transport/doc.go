// Package transport is the gRPC-over-HTTP/2 transport that grpcx serves from a net/http
// handler (docs/design/grpc.md §9.9): the message framing, gzip, the grpc-timeout, the
// metadata and status headers, and the Call of one RPC. It is used instead of grpc-go's
// ServeHTTP, which reads the body in a goroutine and hands every write to the handler's own
// goroutine over a channel; here the handler goroutine reads and writes directly.
//
// The package knows nothing about services or the App. Its types come from grpc-go and
// protobuf-go only where they are the types of the API that applications see (status,
// metadata, peer, proto.Message).
package transport
