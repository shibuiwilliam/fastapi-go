package protogen

import (
	"fmt"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Render returns the .proto text of a file descriptor that was not generated here: the
// descriptor of a service that protoc generated (standard mode of grpcx). It prints with the
// printer of the generated files, so both kinds of file read the same. A descriptor carries no
// comments, so the output has none; reserved ranges and custom options are not printed
// either.
//
// Only proto3 files are supported (the printer writes the proto3 forms of fields). A proto2
// or edition file is an error.
func Render(fd protoreflect.FileDescriptor) (string, error) {
	if fd.Syntax() != protoreflect.Proto3 {
		return "", fmt.Errorf("grpcx: %s: only proto3 files can be printed (it is %v)", fd.Path(), fd.Syntax())
	}
	return printFile(protodesc.ToFileDescriptorProto(fd), nil), nil
}
