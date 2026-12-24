// Package grpcxtest is the test client of grpcx, the counterpart of fastapitest for gRPC
// (docs/design/grpc.md §9.3.6). It serves an App on a free local port, over the same-port
// transport or the dedicated-port one, and returns a grpc-go client connection to it, so that a
// test talks to the service the way a real client does.
package grpcxtest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// stopTimeout bounds how long the cleanup waits for the server to stop.
const stopTimeout = 10 * time.Second

// HTTP/2 settings, the same values as the uvicorn package uses (api.md §2.5).
const (
	maxConcurrentStreams = 250
	maxReadFrameSize     = 1 << 20
)

// NewClient serves app over cleartext HTTP/2 (h2c) on 127.0.0.1 at a free port, through the
// same-port transport of grpcx (the one that uvicorn.Run serves), runs the startup of the App,
// and returns a client connection to it. The connection, the server and the App (Shutdown) are
// closed with t.Cleanup. Dial options are added after the default insecure credentials, so
// they win. It fails the test when anything of that fails.
func NewClient(t testing.TB, app *fastapi.App, opts ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	if err := app.Build(); err != nil {
		t.Fatalf("grpcxtest: building the App: %v", err)
	}
	lis := listen(t)
	startup(t, app)

	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{
		Handler:   app,
		Protocols: &protocols,
		HTTP2: &http.HTTP2Config{
			MaxConcurrentStreams: maxConcurrentStreams,
			MaxReadFrameSize:     maxReadFrameSize,
		},
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := srv.Serve(lis); err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("grpcxtest: serving: %v", err)
		}
	})
	// The server is stopped even when the dial fails, so its cleanup is registered first (and
	// runs after the one of the connection).
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
		}
		wg.Wait()
	})
	return dial(t, lis, opts)
}

// NewNativeClient does the same through the dedicated-port transport: grpcx.Of(app).NativeServer
// with srvOpts serves the services on a *grpc.Server (grpc-go's own transport).
func NewNativeClient(t testing.TB, app *fastapi.App, srvOpts []grpc.ServerOption, opts ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	gs, err := grpcx.Of(app).NativeServer(srvOpts...)
	if err != nil {
		t.Fatalf("grpcxtest: NativeServer: %v", err)
	}
	lis := listen(t)
	startup(t, app)

	var wg sync.WaitGroup
	wg.Go(func() {
		// Stop may win the race with the start of Serve (a client that is never used): that is
		// ErrServerStopped, and not a failure.
		if err := gs.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("grpcxtest: serving: %v", err)
		}
	})
	t.Cleanup(func() {
		gs.Stop()
		wg.Wait()
	})
	return dial(t, lis, opts)
}

func listen(t testing.TB) net.Listener {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("grpcxtest: listen: %v", err)
	}
	t.Cleanup(func() { _ = lis.Close() }) // for a startup that fails before Serve takes it over
	return lis
}

// startup runs the lifespan startup of app and registers its shutdown for the end of the test.
func startup(t testing.TB, app *fastapi.App) {
	t.Helper()
	if err := app.Startup(context.Background()); err != nil {
		t.Fatalf("grpcxtest: startup: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		if err := app.Shutdown(ctx); err != nil {
			t.Errorf("grpcxtest: shutdown: %v", err)
		}
	})
}

func dial(t testing.TB, lis net.Listener, opts []grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	all := append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, opts...)
	conn, err := grpc.NewClient(lis.Addr().String(), all...)
	if err != nil {
		t.Fatalf("grpcxtest: dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}
