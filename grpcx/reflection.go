package grpcx

import (
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// descriptorResolver is what the reflection service of an App looks descriptors up in
// (docs/design/grpc.md section 9.11): first the files that the App generated for its code-first
// services, which are in no global registry, then the linked-in files (the generated code of
// the standard mode, and the well-known types). It implements protodesc.Resolver. Nothing is
// registered globally, so two Apps in one process do not see each other's services.
type descriptorResolver struct{ ext *serverExt }

func (r descriptorResolver) FindFileByPath(path string) (protoreflect.FileDescriptor, error) {
	if reg, _ := r.ext.codeFirst(); reg != nil {
		if fd, err := reg.FindFileByPath(path); err == nil {
			return fd, nil
		}
	}
	return protoregistry.GlobalFiles.FindFileByPath(path)
}

func (r descriptorResolver) FindDescriptorByName(name protoreflect.FullName) (protoreflect.Descriptor, error) {
	if reg, _ := r.ext.codeFirst(); reg != nil {
		if d, err := reg.FindDescriptorByName(name); err == nil {
			return d, nil
		}
	}
	return protoregistry.GlobalFiles.FindDescriptorByName(name)
}

// registerReflection registers grpc.reflection.v1 and v1alpha (Reflection(true)).
func (s *Server) registerReflection() {
	opts := reflection.ServerOptions{Services: s, DescriptorResolver: descriptorResolver{ext: s.cfg.ext}}
	grpc_reflection_v1alpha.RegisterServerReflectionServer(s, reflection.NewServer(opts))
	grpc_reflection_v1.RegisterServerReflectionServer(s, reflection.NewServerV1(opts))
	s.cfg.ext.markBuiltin("grpc.reflection.v1.ServerReflection", "grpc.reflection.v1alpha.ServerReflection")
}
