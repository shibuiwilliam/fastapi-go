package grpcx

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
)

// Server is the gRPC server of an App (see Of). It is a grpc.ServiceRegistrar, and provides
// the service information that grpc-go's reflection uses. There is no counterpart in FastAPI.
type Server struct {
	app *fastapi.App
	cfg serverConfig

	mu       sync.Mutex
	services []*service // in the order of registration
	built    bool       // the App has compiled: no more registrations

	// codeFirst are the mounted code-first services (service.go). cf is what the compile of
	// them made (compile.go), compiled it once, and cfErr what that returned. bridge is their
	// dependency engine, made by the first Mount (bridge_codefirst.go).
	codeFirst []*Service
	cf        *compiledCodeFirst
	compiled  bool
	cfErr     error
	bridge    *codeFirstBridge

	// errHandlers are the ErrorHandler registrations (errmap.go), in order. live are the
	// services as the transports serve them (wrapped: wrap.go), made by build.
	errHandlers []*errorHandler
	live        []*service

	// table is what the transport looks methods up in. It is replaced, never changed, by every
	// compilation of the App.
	table atomic.Pointer[callTable]

	// webHandler is serveCall behind the WebMiddleware of the config.
	webHandler http.Handler
}

func newServer(app *fastapi.App, cfg serverConfig) *Server {
	s := &Server{app: app, cfg: cfg}
	h := http.Handler(http.HandlerFunc(s.serveCall))
	for i := len(cfg.webMW) - 1; i >= 0; i-- { // the first is the outermost
		h = cfg.webMW[i](h)
	}
	s.webHandler = h
	return s
}

var _ grpc.ServiceRegistrar = (*Server)(nil)

// service is a registered service: the description that protoc generated and the
// implementation.
type service struct {
	desc *grpc.ServiceDesc
	impl any
	// codeFirst: made by the compile of a code-first Service (its handlers use the context to
	// find the request of the call).
	codeFirst bool
}

// Of returns the gRPC server of app (FastAPI has no counterpart). The first call attaches it
// to the App, with opts; later calls return the same Server and take no options (a second
// call with options panics, since they would be ignored). Calling Of for an App that has been
// built already panics: the App has to know before it compiles that it serves gRPC.
//
// WARNING: gRPC requests are answered before the middleware of the App, so the middleware
// (authentication, CORS, TrustedHost, MaxBodySize, ProxyHeaders and the like) and the
// Dependencies of the App and its routers do not apply to the services registered here. A
// service registered on an App that has a global authentication is therefore served WITHOUT
// authentication unless the server (UnaryInterceptors, StreamInterceptors) or the service
// authenticates the caller itself (in the method or in a dependency of it, with the metadata of
// the call). See the package documentation.
//
//	pb.RegisterGreeterServer(grpcx.Of(app), &greeter{})
func Of(app *fastapi.App, opts ...ServerOption) *Server {
	if app == nil {
		panic("grpcx: Of: nil App")
	}
	srv, mine := attach(app, func() *Server {
		cfg := defaultServerConfig()
		for _, o := range opts {
			o.applyServer(&cfg)
		}
		return newServer(app, cfg)
	})
	if !mine && len(opts) > 0 {
		panic("grpcx: Of: the App has a gRPC server already; options can only be given the first time")
	}
	if mine {
		// Reflection, health and the .proto routes are options of the first Of only.
		srv.installBuiltins()
		srv.addExport()
	}
	return srv
}

// RegisterService registers a service and its implementation (grpc.ServiceRegistrar): the
// register functions that protoc-gen-go-grpc generates call it. The services of an App are
// compiled with the App (a duplicate name is an error of Build). It panics when impl does not
// implement desc.HandlerType, as grpc-go does, and when the App has been built: gRPC services
// can not be added afterwards.
func (s *Server) RegisterService(desc *grpc.ServiceDesc, impl any) {
	if desc == nil {
		panic("grpcx: RegisterService: nil ServiceDesc")
	}
	if impl == nil {
		panic(fmt.Sprintf("grpcx: RegisterService(%s): nil implementation", desc.ServiceName))
	}
	if desc.HandlerType != nil {
		ht := reflect.TypeOf(desc.HandlerType).Elem()
		if st := reflect.TypeOf(impl); !st.Implements(ht) {
			panic(fmt.Sprintf("grpcx: RegisterService found the handler of type %v that does not satisfy %v", st, ht))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.built {
		panic(fmt.Sprintf("grpcx: RegisterService(%s): the App has been built; register services before the first Build", desc.ServiceName))
	}
	s.services = append(s.services, &service{desc: desc, impl: impl})
}

// GetServiceInfo returns the name, the methods and the metadata (the file) of every registered
// service (grpc.Server.GetServiceInfo; grpc-go's reflection service reads it).
func (s *Server) GetServiceInfo() map[string]grpc.ServiceInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := make(map[string]grpc.ServiceInfo, len(s.services))
	for _, svc := range s.services {
		si := grpc.ServiceInfo{Metadata: svc.desc.Metadata}
		for _, m := range svc.desc.Methods {
			si.Methods = append(si.Methods, grpc.MethodInfo{Name: m.MethodName})
		}
		for _, m := range svc.desc.Streams {
			si.Methods = append(si.Methods, grpc.MethodInfo{Name: m.StreamName, IsClientStream: m.ClientStreams, IsServerStream: m.ServerStreams})
		}
		info[svc.desc.ServiceName] = si
	}
	for _, svc := range s.codeFirst {
		info[svc.full] = svc.info()
	}
	return info
}

// callTable is the compiled services: a method by its full name ("/package.Service/Method").
type callTable struct {
	methods  map[string]*method
	services map[string]struct{}
}

// method is one method of a service: a unary one has unary set, a streaming one stream.
type method struct {
	svc    *service
	unary  *grpc.MethodDesc
	stream *grpc.StreamDesc
	// codeFirst: the method is a code-first one (the transport puts the request in its context).
	codeFirst bool
}

// build compiles the services (the BuildProtocol of the App). From now on RegisterService
// panics. Duplicate services are errors.
func (s *Server) build() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.built = true
	t := &callTable{methods: map[string]*method{}, services: map[string]struct{}{}}
	var errs []error
	if len(s.codeFirst) > 0 && !s.compiled {
		s.compiled = true
		s.cf, s.cfErr = s.compileCodeFirst()
		if s.cf != nil {
			s.cfg.ext.setCodeFirst(s.cf.result)
		}
	}
	if s.cfErr != nil {
		errs = append(errs, s.cfErr)
	}
	all := s.services
	if s.cf != nil {
		all = append(append([]*service(nil), s.services...), s.cf.services...)
	}
	var live []*service
	for _, svc := range all {
		name := svc.desc.ServiceName
		if _, dup := t.services[name]; dup {
			errs = append(errs, fmt.Errorf("grpcx: service %q is registered twice", name))
			continue
		}
		t.services[name] = struct{}{}
		// Both transports serve the wrapped description: the interceptors of the server, the
		// recovery of panics and the mapping of errors are around every method.
		ws := &service{desc: s.wrapDesc(svc.desc), impl: svc.impl, codeFirst: svc.codeFirst}
		live = append(live, ws)
		for i := range ws.desc.Methods {
			md := &ws.desc.Methods[i]
			t.methods["/"+name+"/"+md.MethodName] = &method{svc: ws, unary: md, codeFirst: ws.codeFirst}
		}
		for i := range ws.desc.Streams {
			sd := &ws.desc.Streams[i]
			t.methods["/"+name+"/"+sd.StreamName] = &method{svc: ws, stream: sd, codeFirst: ws.codeFirst}
		}
	}
	s.live = live
	s.table.Store(t)
	return errors.Join(errs...)
}

// unimplemented is the status of a method that does not exist, with the texts of grpc-go's
// handleStream.
func (t *callTable) unimplemented(path string) *status.Status {
	sm, ok := strings.CutPrefix(path, "/")
	pos := strings.LastIndex(sm, "/")
	if !ok || pos == -1 {
		return status.Newf(codes.Unimplemented, "malformed method name: %q", path)
	}
	service, method := sm[:pos], sm[pos+1:]
	if _, known := t.services[service]; !known {
		return status.Newf(codes.Unimplemented, "unknown service %v", service)
	}
	return status.Newf(codes.Unimplemented, "unknown method %v for service %v", method, service)
}

// match reports whether r is a gRPC request this server answers: the Content-Type is
// application/grpc, with an optional "+subtype" or ";parameters", or one of gRPC-Web
// (application/grpc-web and grpc-web-text, unless GRPCWeb(false)).
func (s *Server) match(r *http.Request) bool {
	if !s.cfg.samePort {
		return false
	}
	ct := r.Header.Get("Content-Type")
	if s.cfg.web && transport.IsWebContentType(ct) {
		return true
	}
	const base = "application/grpc"
	if len(ct) < len(base) || !strings.EqualFold(ct[:len(base)], base) {
		return false
	}
	return len(ct) == len(base) || ct[len(base)] == '+' || ct[len(base)] == ';'
}
