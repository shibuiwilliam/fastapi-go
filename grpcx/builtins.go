package grpcx

import (
	"sync"

	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
)

// serverExt is the state of a Server that the services of this package share: the options'
// services (reflection, health, the .proto routes) and the descriptors of the code-first
// services. It is created with the options, so the Server (which another file owns) does not
// need a field for each.
type serverExt struct {
	mu        sync.Mutex
	installed bool

	// health is the Health(true) service, nil without it.
	health *HealthServer
	// builtin is the set of service names that installBuiltins registered. They are not
	// part of ProtoFiles.
	builtin map[string]bool

	// registry and files are what the code-first compile generated (setCodeFirst). The
	// registry is the App's own: nothing is registered in the global one.
	registry *protoregistry.Files
	files    []*protogen.File

	// protoCache is the result of protoFiles once it has been computed.
	protoCache []ProtoFile
}

func (e *serverExt) isInstalled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.installed
}

// setCodeFirst records the files that the compile of the code-first services generated. The
// descriptors go to the reflection service (and its file lookups) and the sources to the
// .proto routes.
func (e *serverExt) setCodeFirst(res *protogen.Result) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.registry = res.Registry
	e.files = res.Files
	e.protoCache = nil
}

// codeFirst returns the code-first registry and files (nil when there are none).
func (e *serverExt) codeFirst() (*protoregistry.Files, []*protogen.File) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.registry, e.files
}

// installBuiltins registers the services and routes that the options of Of ask for:
// Reflection, Health and ProtoURL. Of calls it once, right after it created the Server;
// calling it again does nothing. It must run before the App is built, like every
// registration.
func (s *Server) installBuiltins() {
	e := s.cfg.ext
	e.mu.Lock()
	if e.installed {
		e.mu.Unlock()
		return
	}
	e.installed = true
	e.builtin = map[string]bool{}
	e.mu.Unlock()

	if s.cfg.reflection {
		s.registerReflection()
	}
	if s.cfg.health {
		s.registerHealth()
	}
	if s.cfg.protoURL != "" {
		s.addProtoRoutes(s.cfg.protoURL)
	}
}

// markBuiltin records that name is a service of this package (not the application's).
func (e *serverExt) markBuiltin(names ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, n := range names {
		e.builtin[n] = true
	}
}

func (e *serverExt) isBuiltin(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.builtin[name]
}
