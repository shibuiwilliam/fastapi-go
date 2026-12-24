package grpcxtest_test

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

func check(t *testing.T, conn *grpc.ClientConn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Errorf("status = %v", resp.GetStatus())
	}
}

func newApp() *fastapi.App {
	app := fastapi.New()
	hs := health.NewServer() // any generated service works, here grpc-go's health service
	healthpb.RegisterHealthServer(grpcx.Of(app), hs)
	return app
}

func TestNewClient(t *testing.T) { check(t, grpcxtest.NewClient(t, newApp())) }

func TestNewNativeClient(t *testing.T) { check(t, grpcxtest.NewNativeClient(t, newApp(), nil)) }

func TestDialOptionsAreApplied(t *testing.T) {
	conn := grpcxtest.NewClient(t, newApp(), grpc.WithUserAgent("grpcxtest-test"))
	check(t, conn)
}

// A client that is never used: the cleanup may stop the server before its goroutine began to
// serve, which is not an error.
func TestNativeClientUnusedIsClean(t *testing.T) {
	for i := range 200 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			_ = grpcxtest.NewNativeClient(t, newApp(), nil)
		})
	}
}

func TestClientUnusedIsClean(t *testing.T) {
	for i := range 50 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			_ = grpcxtest.NewClient(t, newApp())
		})
	}
}

// fakeT records what a testing.TB would have done, so that a failing helper can be run to its
// end: Fatalf stops the goroutine, as it does in a test.
type fakeT struct {
	testing.TB
	mu       sync.Mutex
	cleanups []func()
	fatal    string
}

func (f *fakeT) Helper() {}
func (f *fakeT) Cleanup(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleanups = append(f.cleanups, fn)
}
func (f *fakeT) Fatalf(format string, args ...any) {
	f.mu.Lock()
	f.fatal = fmt.Sprintf(format, args...)
	f.mu.Unlock()
	runtime.Goexit()
}
func (f *fakeT) Errorf(format string, args ...any) { f.Fatalf(format, args...) }

func (f *fakeT) runCleanups() {
	f.mu.Lock()
	cs := f.cleanups
	f.cleanups = nil
	f.mu.Unlock()
	for i := len(cs) - 1; i >= 0; i-- {
		cs[i]()
	}
}

func serverGoroutines() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "grpcxtest.NewClient.func") || strings.Contains(g, "grpcxtest.NewNativeClient.func") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// When dialing fails after the server started, the server is stopped all the same.
func TestServerStopsWhenDialFails(t *testing.T) {
	for name, run := range map[string]func(testing.TB){
		"same-port": func(tb testing.TB) {
			grpcxtest.NewClient(tb, newApp(), grpc.WithDefaultServiceConfig("not json"))
		},
		"dedicated-port": func(tb testing.TB) {
			grpcxtest.NewNativeClient(tb, newApp(), nil, grpc.WithDefaultServiceConfig("not json"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			ft := &fakeT{}
			done := make(chan struct{})
			go func() {
				defer close(done)
				run(ft)
			}()
			<-done
			if !strings.Contains(ft.fatal, "dial") {
				t.Fatalf("fatal = %q, want a dial failure", ft.fatal)
			}
			ft.runCleanups()
			deadline := time.Now().Add(5 * time.Second)
			for g := serverGoroutines(); g != ""; g = serverGoroutines() {
				if time.Now().After(deadline) {
					t.Fatalf("the server is still running after the failed dial:\n%s", g)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}
