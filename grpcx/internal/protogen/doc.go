// Package protogen is the descriptor generator of the code-first gRPC mode of
// grpcx (docs/design/grpc.md section 9.5). From Go struct types and their pb
// tags it builds proto3 FileDescriptorProto values, validates them with
// protodesc, and prints them as .proto text.
//
// It has no FastAPI counterpart. The input is a list of ServiceDef values (the
// services and their methods, each with the Go types of its request and
// response); the output is one File per proto package. Go types are read from
// the *schema.Type that schema.Compile and schema.CompileField produce, so the
// constraint tags, the embedded-struct flattening, the JSON names, the Opt and
// UnionN shapes and the Enum members are the ones the REST side uses.
//
// The generated descriptors are not registered in the global registries; each
// Build returns its own protoregistry.Files, so Apps do not share state.
package protogen
