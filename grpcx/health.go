package grpcx

import (
	"context"
	"sync"

	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
)

// HealthServer is the state of the grpc.health.v1.Health service that Health(true) registers
// (Server.Health). Every registered service starts as SERVING, and so does the empty name,
// which stands for the server as a whole; SetServingStatus changes one. It is grpc-go's
// health.Server (Check, Watch and List are its) with the statuses of the services filled in
// when the services are known, since the services are registered after the options are read.
// FastAPI has no counterpart.
type HealthServer struct {
	srv   *Server
	inner *health.Server

	mu     sync.Mutex
	known  map[string]bool // names that inner has a status for
	seeded int             // the number of registered services at the last seeding
}

// SetServingStatus sets the status of service ("" is the server as a whole). Watchers are
// notified. A status that is set wins over the default of SERVING, whenever it is set. After
// Shutdown it has no effect until Resume (grpc-go's health.Server).
func (h *HealthServer) SetServingStatus(service string, status grpc_health_v1.HealthCheckResponse_ServingStatus) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seedLocked()
	h.known[service] = true
	h.inner.SetServingStatus(service, status)
}

// Shutdown sets every service to NOT_SERVING and ignores later SetServingStatus calls until
// Resume (grpc-go: health.Server.Shutdown). grpcx does not call it by itself when the server
// stops: call it first in the shutdown, so that load balancers drain the server.
func (h *HealthServer) Shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seedLocked()
	h.inner.Shutdown()
}

// Resume sets every service to SERVING and accepts SetServingStatus again (grpc-go:
// health.Server.Resume).
func (h *HealthServer) Resume() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seedLocked()
	h.inner.Resume()
}

// seed makes sure that every registered service has a status.
func (h *HealthServer) seed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seedLocked()
}

// seedLocked gives the services that have no status yet SERVING. It does nothing when the
// number of registered services is what it was at the last seeding (services can only be
// added, and only before the App is built).
func (h *HealthServer) seedLocked() {
	n := h.srv.serviceCount()
	if n == h.seeded && h.known != nil {
		return
	}
	if h.known == nil {
		h.known = map[string]bool{"": true}
		h.inner.SetServingStatus("", grpc_health_v1.HealthCheckResponse_SERVING)
	}
	h.seeded = n
	for name := range h.srv.GetServiceInfo() {
		if !h.known[name] {
			h.known[name] = true
			h.inner.SetServingStatus(name, grpc_health_v1.HealthCheckResponse_SERVING)
		}
	}
}

// healthService is the grpc.health.v1.Health implementation: it seeds, then lets inner answer.
type healthService struct {
	grpc_health_v1.UnimplementedHealthServer
	h *HealthServer
}

func (s *healthService) Check(ctx context.Context, in *grpc_health_v1.HealthCheckRequest) (*grpc_health_v1.HealthCheckResponse, error) {
	s.h.seed()
	return s.h.inner.Check(ctx, in)
}

func (s *healthService) List(ctx context.Context, in *grpc_health_v1.HealthListRequest) (*grpc_health_v1.HealthListResponse, error) {
	s.h.seed()
	return s.h.inner.List(ctx, in)
}

func (s *healthService) Watch(in *grpc_health_v1.HealthCheckRequest, stream grpc_health_v1.Health_WatchServer) error {
	s.h.seed()
	return s.h.inner.Watch(in, stream)
}

// registerHealth registers grpc.health.v1.Health (Health(true)).
func (s *Server) registerHealth() {
	h := &HealthServer{srv: s, inner: health.NewServer()}
	s.cfg.ext.mu.Lock()
	s.cfg.ext.health = h
	s.cfg.ext.mu.Unlock()
	grpc_health_v1.RegisterHealthServer(s, &healthService{h: h})
	s.cfg.ext.markBuiltin("grpc.health.v1.Health")
}

// Health returns the state of the health service, or nil when the Server was made without
// Health(true). Use it to change a service's status (docs/design/grpc.md section 9.11).
func (s *Server) Health() *HealthServer {
	s.cfg.ext.mu.Lock()
	defer s.cfg.ext.mu.Unlock()
	return s.cfg.ext.health
}

// serviceCount is the number of registered services.
func (s *Server) serviceCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.services)
}
