package grpcx_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

// leakCheck fails the test when a goroutine that runs grpcx code is still there after the
// test and its cleanups (the servers) are done. Register it before the servers, so that it
// runs after them. The tests that use it are not parallel: a goroutine of another test would
// look like a leak.
func leakCheck(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		for {
			leaked := grpcxGoroutines()
			if leaked == "" {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("leaked goroutines of grpcx:\n%s", leaked)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}

func grpcxGoroutines() string {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "testing.tRunner") || strings.Contains(g, "testing.(*F).Fuzz") {
			continue
		}
		if strings.Contains(g, "fastapi-go/grpcx") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// A transport that a test runs against: the same-port one that net/http serves and the
// dedicated-port one of grpc-go.
type transportKind struct {
	name string
	dial func(t testing.TB, app *fastapi.App, opts ...grpc.DialOption) *grpc.ClientConn
}

var transports = []transportKind{
	{"same-port", func(t testing.TB, app *fastapi.App, opts ...grpc.DialOption) *grpc.ClientConn {
		return grpcxtest.NewClient(t, app, opts...)
	}},
	{"dedicated-port", func(t testing.TB, app *fastapi.App, opts ...grpc.DialOption) *grpc.ClientConn {
		return grpcxtest.NewNativeClient(t, app, nil, opts...)
	}},
}

// rawServer serves app over h2c on a free port with net/http only (no grpcxtest), for the tests
// that speak HTTP/2 themselves. It returns the base URL and an HTTP/2 prior-knowledge client.
func rawServer(t testing.TB, app *fastapi.App) (base string, client *http.Client) {
	t.Helper()
	return rawServerCtx(context.Background(), t, app)
}

// rawServerCtx is rawServer with the base context of the requests (for a reporter of errors).
func rawServerCtx(baseCtx context.Context, t testing.TB, app *fastapi.App) (base string, client *http.Client) {
	t.Helper()
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var p http.Protocols
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: app, Protocols: &p, BaseContext: func(net.Listener) context.Context { return baseCtx }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(lis)
	}()

	var cp http.Protocols
	cp.SetUnencryptedHTTP2(true)
	tr := &http.Transport{Protocols: &cp}
	client = &http.Client{Transport: tr}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			_ = srv.Close()
		}
		<-done
	})
	return "http://" + lis.Addr().String(), client
}

// http1Client is a client that can only speak HTTP/1.1.
func http1Client(t testing.TB) *http.Client {
	var p http.Protocols
	p.SetHTTP1(true)
	tr := &http.Transport{Protocols: &p}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr}
}

func readAll(t testing.TB, r io.Reader) []byte {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newApp(t testing.TB, opts ...grpcx.ServerOption) *fastapi.App {
	t.Helper()
	app := fastapi.New()
	grpcx.Of(app, opts...) // the options go in at the first Of
	return app
}

func TestMain(m *testing.M) {
	// The panics that the tests provoke are logged by slog when no reporter is set; keep the
	// output of the run readable.
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

func dialInsecure(addr string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	return grpc.NewClient(addr, append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, opts...)...)
}
