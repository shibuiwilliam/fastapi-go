package grpcx

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"google.golang.org/grpc"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
)

// Service is a code-first gRPC service: its methods are Go functions whose input and output
// types are structs with `pb:"N"` tags, and the protobuf descriptors are generated from them
// (docs/design/grpc.md §9.3.3). Create it with NewService, add the methods with Unary,
// ServerStream, ClientStream and BidiStream, and register it with Server.Mount. FastAPI has no
// counterpart.
type Service struct {
	full string
	cfg  serviceConfig

	mu      sync.Mutex
	methods []*methodDef
	// frozen is set when a Server compiled the service: no more methods.
	frozen bool
	// file is the path of the .proto file the compile generated for the service.
	file string
}

// NewService returns a code-first service. fullName is "package.Service" (the package is
// required, as in "items.v1.ItemService"); the path of its methods on the wire is
// "/package.Service/Method". It panics when fullName is not a protobuf package and service
// name.
func NewService(fullName string, opts ...ServiceOption) *Service {
	if err := checkServiceName(fullName); err != nil {
		panic("grpcx: NewService: " + err.Error())
	}
	s := &Service{full: fullName}
	for _, o := range opts {
		if o == nil {
			panic("grpcx: NewService: nil option")
		}
		o.applyService(&s.cfg)
	}
	return s
}

// Name returns the full name of the service.
func (s *Service) Name() string { return s.full }

// checkServiceName checks "package.Service": identifiers separated by dots, at least two.
func checkServiceName(full string) error {
	parts := strings.Split(full, ".")
	if len(parts) < 2 {
		return fmt.Errorf("the service name %q has no package; write \"package.Service\", for example \"items.v1.ItemService\"", full)
	}
	for _, p := range parts {
		if !isIdent(p) {
			return fmt.Errorf("the service name %q is not a protobuf name (identifiers separated by dots: %q is not one)", full, p)
		}
	}
	return nil
}

// isIdent reports whether s is a protobuf identifier: [A-Za-z_][A-Za-z0-9_]*.
func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// info is the grpc.ServiceInfo of the service (reflection reads it).
func (s *Service) info() grpc.ServiceInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	si := grpc.ServiceInfo{}
	if s.file != "" {
		si.Metadata = s.file
	}
	for _, m := range s.methods {
		si.Methods = append(si.Methods, grpc.MethodInfo{Name: m.name, IsClientStream: m.clientStream, IsServerStream: m.serverStream})
	}
	return si
}

// snapshot returns the methods registered so far and freezes the service.
func (s *Service) snapshot() []*methodDef {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frozen = true
	return append([]*methodDef(nil), s.methods...)
}

// add registers a method (the generic functions call it).
func (s *Service) add(m *methodDef) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frozen {
		panic(fmt.Sprintf("grpcx: %s: the service %s has been compiled with the App; add the methods before the first Build", m.name, s.full))
	}
	for _, o := range s.methods {
		if o.name == m.name {
			panic(fmt.Sprintf("grpcx: the method %s of %s is registered twice", m.name, s.full))
		}
	}
	s.methods = append(s.methods, m)
}

// Mount registers the code-first services with the server. It panics for a nil service and,
// like RegisterService, when the App has been built. The services are generated and checked
// when the App is built: a definition error (a field without a pb tag, a duplicate field
// number, a service name used twice) is a Build error. FastAPI has no counterpart.
func (s *Server) Mount(svcs ...*Service) {
	for _, svc := range svcs {
		if svc == nil {
			panic("grpcx: Mount: nil Service")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.built {
		panic("grpcx: Mount: the App has been built; mount services before the first Build")
	}
	s.codeFirst = append(s.codeFirst, svcs...)
	if s.bridge == nil {
		s.bridge = newCodeFirstBridge(s.app, s.entriesForBridge)
	}
}

// --- options -----------------------------------------------------------------------------

type serviceConfig struct {
	description string
	deprecated  bool
	fileOptions []protogen.FileOption
	deps        []fastapi.Dependency
	parallel    *bool
}

type methodConfig struct {
	description string
	deprecated  bool
	requestName string
	deps        []fastapi.Dependency
	parallel    *bool
}

// ServiceOption configures a Service (NewService). It is a closed set: the options of this
// package are the only implementations.
type ServiceOption interface{ applyService(*serviceConfig) }

// MethodOption configures one method (Unary, ServerStream, ClientStream, BidiStream). It is a
// closed set.
type MethodOption interface{ applyMethod(*methodConfig) }

// Option is an option that works for a service and for a method.
type Option interface {
	ServiceOption
	MethodOption
}

type commonOption struct {
	svc  func(*serviceConfig)
	meth func(*methodConfig)
}

func (o commonOption) applyService(c *serviceConfig) { o.svc(c) }
func (o commonOption) applyMethod(c *methodConfig)   { o.meth(c) }

type methodOption func(*methodConfig)

func (f methodOption) applyMethod(c *methodConfig) { f(c) }

type serviceOption func(*serviceConfig)

func (f serviceOption) applyService(c *serviceConfig) { f(c) }

// Description sets the comment of the service or the method in the generated .proto (and so in
// what reflection-based tools show).
func Description(text string) Option {
	return commonOption{
		svc:  func(c *serviceConfig) { c.description = text },
		meth: func(c *methodConfig) { c.description = text },
	}
}

// Deprecated marks the service or the method as deprecated (option deprecated = true).
func Deprecated(on bool) Option {
	return commonOption{
		svc:  func(c *serviceConfig) { c.deprecated = on },
		meth: func(c *methodConfig) { c.deprecated = on },
	}
}

// Dependencies adds dependencies that run for their side effects only before the method
// (fastapi.Dependencies; the ones of the service first, then the method's). The dependencies
// of the App and its routers are not inherited by gRPC methods. The providers are the ones
// registered on the App (fastapi.Provide).
func Dependencies(deps ...fastapi.Dependency) Option {
	return commonOption{
		svc:  func(c *serviceConfig) { c.deps = append(c.deps, deps...) },
		meth: func(c *methodConfig) { c.deps = append(c.deps, deps...) },
	}
}

// ParallelDependencies resolves the independent dependencies of a method concurrently, each
// in a goroutine of its own that ends with the call (api.md §5.2.6; the option of the same
// name of a route). The default is the order of declaration. On a service it is the default of
// its methods and the option of a method wins. FastAPI has no counterpart.
func ParallelDependencies(enabled bool) Option {
	return commonOption{
		svc:  func(c *serviceConfig) { c.parallel = &enabled },
		meth: func(c *methodConfig) { c.parallel = &enabled },
	}
}

// RequestName names the request message of a unary or server-streaming method (the default is
// "<Method>Request"). It is ignored when the input has a pb:"*" field, which is the request.
func RequestName(name string) MethodOption {
	if !isIdent(name) {
		panic(fmt.Sprintf("grpcx: RequestName: %q is not a protobuf identifier", name))
	}
	return methodOption(func(c *methodConfig) { c.requestName = name })
}

// FileOption sets a string option of the generated .proto file, such as go_package. The
// services of one package are written to one file, so they must agree on the options they
// set (a disagreement is a Build error).
func FileOption(name, value string) ServiceOption {
	if name == "" {
		panic("grpcx: FileOption: empty option name")
	}
	return serviceOption(func(c *serviceConfig) {
		c.fileOptions = append(c.fileOptions, protogen.FileOption{Name: name, Value: value})
	})
}

// derefType returns the dereferenced type of T for the checks at registration.
func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}
