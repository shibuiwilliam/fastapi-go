package grpcx

import (
	"context"
	"errors"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// An App without Instrumentation and a server without a Logger pay nothing for what
// observe.go and logger.go add to a call (docs/design/grpc.md section 9.12): not an allocation.
func TestObservabilityCostsNothingWhenOff(t *testing.T) {
	ctx := context.Background()
	s := &Server{cfg: defaultServerConfig()}
	rt := &methodRT{srv: s, full: "/p.S/M", symbol: "p.handler"}
	f := rt.newFrame(ctx)
	if f.obs != nil {
		t.Fatal("a context without an observer has one")
	}
	boom := errors.New("boom")
	var sink int

	for name, fn := range map[string]func(){
		"selectRoute": func() { selectRoute(ctx, "/p.S/M") },
		"startLog and finish": func() {
			var err error
			cl := s.startLog("/p.S/M")
			cl.finish(ctx, &err)
		},
		"observe": func() {
			v, err := observe(f, fastapi.TelemetryOperationEndpoint, func(context.Context) (int, error) { return 7, boom })
			sink += v
			_ = err
		},
		"operation": func() {
			_ = f.operation(fastapi.TelemetryOperationDependencies, func(context.Context) error { sink++; return nil })
		},
		"observeException":  func() { observeException(ctx, boom) },
		"observeValidation": func() { observeValidation(ctx, boom) },
	} {
		if n := testing.AllocsPerRun(100, fn); n != 0 {
			t.Errorf("%s: %v allocations, want 0", name, n)
		}
	}
	_ = sink
}
