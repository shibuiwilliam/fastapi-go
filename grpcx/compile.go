package grpcx

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"google.golang.org/grpc"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

// compiledCodeFirst is what the compile of the code-first services made: the descriptors, the
// services in the form that both transports serve (grpc.ServiceDesc handlers over the compiled
// plans), and the inputs that go through the dependency engine.
type compiledCodeFirst struct {
	result   *protogen.Result
	services []*service
	entries  []engineEntry
}

// engineEntry is an input struct that the dependency engine solves (a core.ExtEntry, which the
// bridge file makes of it).
type engineEntry struct {
	label string
	in    reflect.Type
	deps  []fastapi.Dependency
	// parallel: resolve the independent dependencies concurrently.
	parallel bool
}

// compileCodeFirst generates the descriptors of the mounted services (protogen), compiles the
// codec plans of their messages (wire) and makes the services that the transports serve. Every
// problem that can be found is returned together (errors.Join). It runs in the BuildProtocol
// of the App, once.
func (s *Server) compileCodeFirst() (*compiledCodeFirst, error) {
	type svcMethods struct {
		svc     *Service
		methods []*methodDef
	}
	var defs []protogen.ServiceDef
	byName := map[string]svcMethods{}
	for _, svc := range s.codeFirst {
		methods := svc.snapshot()
		def := protogen.ServiceDef{
			FullName:    svc.full,
			Description: svc.cfg.description,
			Deprecated:  svc.cfg.deprecated,
			FileOptions: svc.cfg.fileOptions,
		}
		for _, m := range methods {
			def.Methods = append(def.Methods, protogen.MethodDef{
				Name:         m.name,
				ClientStream: m.clientStream,
				ServerStream: m.serverStream,
				In:           m.in,
				Req:          m.req,
				Out:          m.out,
				RequestName:  m.cfg.requestName,
				Description:  m.cfg.description,
				Deprecated:   m.cfg.deprecated,
			})
		}
		defs = append(defs, def)
		byName[svc.full] = svcMethods{svc, methods}
	}
	res, err := protogen.Build(defs)
	if err != nil {
		return nil, err
	}

	out := &compiledCodeFirst{result: res}
	comp := wire.NewCompiler()
	var errs []error
	for _, file := range res.Files {
		for _, si := range file.Services {
			sm := byName[si.FullName]
			sd := &grpc.ServiceDesc{ServiceName: si.FullName, HandlerType: (*any)(nil), Metadata: file.Path}
			for i, mi := range si.Methods {
				d := sm.methods[i]
				full := "/" + si.FullName + "/" + mi.Name
				rt, err := s.compileMethod(comp, d, mi, full, out)
				if err != nil {
					errs = append(errs, fmt.Errorf("grpcx: method %s: %w", full, err))
					continue
				}
				if d.unary != nil {
					sd.Methods = append(sd.Methods, grpc.MethodDesc{
						MethodName: mi.Name,
						Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
							return d.unary(rt, srv, ctx, dec, ic)
						},
					})
				} else {
					sd.Streams = append(sd.Streams, grpc.StreamDesc{
						StreamName:    mi.Name,
						ClientStreams: d.clientStream,
						ServerStreams: d.serverStream,
						Handler:       func(_ any, ss grpc.ServerStream) error { return d.stream(rt, ss) },
					})
				}
			}
			sm.svc.mu.Lock()
			sm.svc.file = file.Path
			sm.svc.mu.Unlock()
			out.services = append(out.services, &service{desc: sd, impl: codeFirstImpl{}, codeFirst: true})
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

// codeFirstImpl is the implementation that a code-first service is registered with: the
// handlers of its methods do not use it.
type codeFirstImpl struct{}

// compileMethod makes the plans of one method and decides whether it needs the dependency
// engine.
func (s *Server) compileMethod(comp *wire.Compiler, d *methodDef, mi protogen.MethodInfo, full string, out *compiledCodeFirst) (*methodRT, error) {
	rt := &methodRT{srv: s, full: full, entry: -1, symbol: d.symbol}
	var err error
	if d.clientStream {
		if rt.req, err = comp.Model(d.req, mi.Request); err != nil {
			return nil, err
		}
	} else if rt.in, err = comp.Input(d.in, mi.Request); err != nil {
		return nil, err
	}
	if rt.out, err = comp.Model(d.out, mi.Response); err != nil {
		return nil, err
	}
	if rt.in != nil {
		rt.inMD = rt.in.Descriptor()
		rt.in = rt.in.WithLimits(s.limits())
	}
	if rt.req != nil {
		rt.req = rt.req.WithLimits(s.limits())
	}
	if rt.md, err = compileMetadata(d.in); err != nil {
		return nil, err
	}
	needs, err := needsEngine(d.in, d.cfg.deps)
	if err != nil {
		return nil, err
	}
	if needs {
		rt.entry = len(out.entries)
		out.entries = append(out.entries, engineEntry{
			label: "gRPC method " + full, in: d.in, deps: d.cfg.deps,
			parallel: d.cfg.parallel != nil && *d.cfg.parallel,
		})
	}
	return rt, nil
}

// ownedField says which top-level fields of an In struct grpcx fills in itself (the dependency
// engine neither binds nor checks the parameters of such a field): the ones that have a pb tag,
// whatever it says (pb:"-" too: that field is for REST only). docs/design/grpc.md §9.4.
func ownedField(sf reflect.StructField) bool {
	_, ok := sf.Tag.Lookup("pb")
	return ok
}

// needsEngine reports whether a call of a method has anything for the dependency engine: a
// Dependencies option, or fields that are not the request message and are not skipped (depends,
// header, cookie, injected values) or that are not allowed (path, query, body, form, file
// parameters: the engine's check reports them).
func needsEngine(in reflect.Type, deps []fastapi.Dependency) (bool, error) {
	if len(deps) > 0 {
		return true, nil
	}
	d, err := params.DependantOf(in)
	if err != nil {
		return false, err
	}
	if d, err = d.Without(ownedField); err != nil {
		return false, err
	}
	n := len(d.Path) + len(d.Query) + len(d.Header) + len(d.Cookie) + len(d.Body) + len(d.Injects) + len(d.Deps)
	return n > 0, nil
}

// entriesForBridge returns the inputs of the engine (the Prepare of the bridge calls it
// after the BuildProtocol of the same Build).
func (s *Server) entriesForBridge() ([]engineEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cf == nil {
		return nil, nil
	}
	return s.cf.entries, nil
}

// limits are the limits of decoding the messages of a call: the memory that a message may use
// follows the receive size limit of the server, the one number that an operator sizes the
// memory of the process by (docs/design/grpc.md §9.6.2).
func (s *Server) limits() wire.Limits {
	return wire.Limits{MemoryFloor: int64(s.cfg.maxRecv)}
}
