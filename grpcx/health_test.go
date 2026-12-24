package grpcx_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

type healthStatus = grpc_health_v1.HealthCheckResponse_ServingStatus

func check(t *testing.T, c grpc_health_v1.HealthClient, service string) (healthStatus, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := c.Check(ctx, &grpc_health_v1.HealthCheckRequest{Service: service})
	return resp.GetStatus(), err
}

func recvStatus(t *testing.T, w grpc_health_v1.Health_WatchClient) healthStatus {
	t.Helper()
	resp, err := w.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	return resp.GetStatus()
}

func TestHealthCheck(t *testing.T) {
	for _, k := range builtinKinds {
		t.Run(k.name, func(t *testing.T) {
			leakCheck(t)
			app, srv := newBuiltinApp(t, grpcx.Health(true))
			c := grpc_health_v1.NewHealthClient(k.dial(t, app))

			for _, svc := range []string{"", "grpc.testing.TestService", "grpc.testing.SearchService"} {
				if st, err := check(t, c, svc); err != nil || st != grpc_health_v1.HealthCheckResponse_SERVING {
					t.Errorf("Check(%q) = %v, %v; want SERVING", svc, st, err)
				}
			}
			if _, err := check(t, c, "no.such.Service"); status.Code(err) != codes.NotFound {
				t.Errorf("Check(unknown) err = %v, want NotFound", err)
			}

			srv.Health().SetServingStatus("grpc.testing.TestService", grpc_health_v1.HealthCheckResponse_NOT_SERVING)
			if st, err := check(t, c, "grpc.testing.TestService"); err != nil || st != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
				t.Errorf("after SetServingStatus: %v, %v", st, err)
			}
			if st, _ := check(t, c, "grpc.testing.SearchService"); st != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Errorf("other service changed: %v", st)
			}

			srv.Health().Shutdown()
			if st, _ := check(t, c, ""); st != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
				t.Errorf("after Shutdown: %v", st)
			}
			srv.Health().Resume()
			if st, _ := check(t, c, ""); st != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Errorf("after Resume: %v", st)
			}
		})
	}
}

// A status set before the first call stays: seeding does not overwrite it.
func TestHealthExplicitStatusWinsOverSeed(t *testing.T) {
	leakCheck(t)
	app, srv := newBuiltinApp(t, grpcx.Health(true))
	srv.Health().SetServingStatus("grpc.testing.TestService", grpc_health_v1.HealthCheckResponse_NOT_SERVING)
	c := grpc_health_v1.NewHealthClient(grpcxNewClient(t, app))
	if st, err := check(t, c, "grpc.testing.TestService"); err != nil || st != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
		t.Errorf("Check = %v, %v; want NOT_SERVING", st, err)
	}
	if st, err := check(t, c, "grpc.testing.SearchService"); err != nil || st != grpc_health_v1.HealthCheckResponse_SERVING {
		t.Errorf("Check(other) = %v, %v; want SERVING", st, err)
	}
}

func TestHealthWatch(t *testing.T) {
	for _, k := range builtinKinds {
		t.Run(k.name, func(t *testing.T) {
			leakCheck(t)
			app, srv := newBuiltinApp(t, grpcx.Health(true))
			c := grpc_health_v1.NewHealthClient(k.dial(t, app))

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			w, err := c.Watch(ctx, &grpc_health_v1.HealthCheckRequest{Service: "grpc.testing.TestService"})
			if err != nil {
				t.Fatal(err)
			}
			if st := recvStatus(t, w); st != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Errorf("first status = %v, want SERVING", st)
			}
			srv.Health().SetServingStatus("grpc.testing.TestService", grpc_health_v1.HealthCheckResponse_NOT_SERVING)
			if st := recvStatus(t, w); st != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
				t.Errorf("status after the change = %v, want NOT_SERVING", st)
			}
			srv.Health().SetServingStatus("grpc.testing.TestService", grpc_health_v1.HealthCheckResponse_SERVING)
			if st := recvStatus(t, w); st != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Errorf("status after resuming = %v, want SERVING", st)
			}

			// A service that is unknown is reported as SERVICE_UNKNOWN, not as an error.
			w2, err := c.Watch(ctx, &grpc_health_v1.HealthCheckRequest{Service: "no.such.Service"})
			if err != nil {
				t.Fatal(err)
			}
			if st := recvStatus(t, w2); st != grpc_health_v1.HealthCheckResponse_SERVICE_UNKNOWN {
				t.Errorf("unknown service = %v, want SERVICE_UNKNOWN", st)
			}

			// Cancelling the client's context ends the call, and the server's goroutine with it
			// (leakCheck sees it).
			cancel()
			if _, err := w.Recv(); status.Code(err) != codes.Canceled {
				t.Errorf("Recv after cancel: err = %v, want Canceled", err)
			}
		})
	}
}

func TestHealthIsOffByDefault(t *testing.T) {
	leakCheck(t)
	app, srv := newBuiltinApp(t)
	if srv.Health() != nil {
		t.Error("Health() is not nil without the option")
	}
	c := grpc_health_v1.NewHealthClient(grpcxNewClient(t, app))
	if _, err := check(t, c, ""); status.Code(err) != codes.Unimplemented {
		t.Errorf("err = %v, want Unimplemented", err)
	}
}
