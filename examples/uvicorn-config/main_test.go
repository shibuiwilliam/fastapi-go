package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

func TestConfig(t *testing.T) {
	cfg := config()
	if cfg.TimeoutGracefulShutdown != 20*time.Second || cfg.TimeoutLameDuck != 5*time.Second || cfg.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("config = %+v", cfg)
	}
	// What the example says: the shutdown ends before the stop timeout of the platform.
	if total := cfg.TimeoutLameDuck + cfg.TimeoutGracefulShutdown; total >= 30*time.Second {
		t.Errorf("lame duck + graceful timeout = %v, want less than 30s", total)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

// syncLog is a log sink that can be read while the server writes it.
type syncLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *syncLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *syncLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestGracefulTimeoutCancelsTheBackgroundTask(t *testing.T) {
	// config() with the times cut to fractions of a second and a loopback listener.
	cfg := config()
	cfg.TimeoutLameDuck = 100 * time.Millisecond
	cfg.TimeoutGracefulShutdown = 300 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncLog{}
	cfg.Listener, cfg.LogWriter, cfg.AccessLogWriter = ln, logs, io.Discard
	cfg.Host, cfg.Port = "", 0

	old := reportDuration
	reportDuration = time.Minute
	t.Cleanup(func() { reportDuration = old })

	// The task logs through slog; the default logger is put back at the end.
	appLog := &syncLog{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(appLog, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	s := uvicorn.NewServer(newApp(), cfg)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	if err := s.WaitStarted(ctx); err != nil {
		t.Fatal(err)
	}
	base := "http://" + s.Addr().String()

	resp, err := http.Post(base+"/reports", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 202 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	http.DefaultClient.CloseIdleConnections()

	begin := time.Now()
	stop() // the first SIGTERM
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the server did not stop; log:\n%s", logs.String())
	}
	// The lame duck and the timeout, not the minute that the task wanted.
	if d := time.Since(begin); d < 350*time.Millisecond || d > 5*time.Second {
		t.Errorf("stopped after %v", d)
	}
	if !strings.Contains(appLog.String(), "report abandoned") {
		t.Errorf("the task did not see the graceful timeout as the cause; app log:\n%s", appLog.String())
	}
	if !strings.Contains(logs.String(), "Application shutdown complete.") {
		t.Errorf("log:\n%s", logs.String())
	}
}
