package uvicorn

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// failAfterListener accepts n connections and then, once gate is closed (nil:
// at once), fails Accept with err, as a listener does when its file descriptor
// is gone.
type failAfterListener struct {
	net.Listener
	n    atomic.Int64
	gate chan struct{}
	err  error
}

func (l *failAfterListener) Accept() (net.Conn, error) {
	if l.n.Add(-1) < 0 {
		if l.gate != nil {
			<-l.gate
		}
		return nil, l.err
	}
	return l.Listener.Accept()
}

func TestListenerFailureShutsDownGracefully(t *testing.T) {
	errBoom := errors.New("accept boom")
	entered := make(chan struct{})
	var notified, finished atomic.Bool
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		// A hijacked-style handler: it has to be told, and the server has to
		// wait for it.
		<-ShuttingDown(r.Context())
		notified.Store(true)
		time.Sleep(150 * time.Millisecond)
		finished.Store(true)
		w.Write([]byte("bye"))
	})
	// The failure comes once the request is being handled: net/http drops a
	// connection that was accepted but whose request it has not read when the
	// shutdown starts.
	gate := make(chan struct{})
	ln := &failAfterListener{Listener: mustListen(t), err: errBoom, gate: gate}
	ln.n.Store(1)
	logs := &syncBuf{}
	s := NewServer(h, Config{Listener: ln, LogWriter: logs})
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.Background()) }()
	resp := make(chan int, 1)
	go func() {
		r, err := noKeepAlive.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			resp <- -1
			return
		}
		r.Body.Close()
		resp <- r.StatusCode
	}()
	select {
	case <-entered:
		close(gate)
	case err := <-done:
		t.Fatalf("Serve returned %v before the handler was entered; log:\n%s", err, logs.String())
	case <-time.After(5 * time.Second):
		t.Fatalf("handler not entered; log:\n%s", logs.String())
	}

	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("Serve did not return; log:\n%s", logs.String())
	}
	if !notified.Load() || !finished.Load() {
		t.Errorf("the handler was not notified (%v) or not waited for (%v)", notified.Load(), finished.Load())
	}
	if code := <-resp; code != 200 {
		t.Errorf("the request in progress got %d", code)
	}
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != exitListenerFailure || !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want an *ExitError (code 1) wrapping the failure", err)
	}
	log := logs.String()
	if strings.Count(log, "accept boom") != 1 {
		t.Errorf("the failure is logged once:\n%s", log)
	}
	for _, want := range []string{"ERROR:    accept boom", "Shutting down", "Finished server process ["} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if strings.Index(log, "accept boom") > strings.Index(log, "Finished server process") {
		t.Errorf("order:\n%s", log)
	}
}

func TestListenerFailureRunsTheLifespanShutdown(t *testing.T) {
	lh := &lifecycleHandler{}
	ln := &failAfterListener{Listener: mustListen(t), err: errors.New("gone")}
	s := NewServer(lh, Config{Listener: ln, LogWriter: &syncBuf{}})
	err := s.Serve(context.Background())
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != exitListenerFailure {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(lh.Events(), ","); got != "startup,shutdown" {
		t.Errorf("events = %s", got)
	}
}

func TestRunReturnsAnExitErrorForAListenerFailure(t *testing.T) {
	// runMain prints an error that is not an ExitError as "Error: ..." after
	// it was logged; the ExitError path prints nothing more.
	ln := &failAfterListener{Listener: mustListen(t), err: errors.New("gone")}
	cfg := Config{Listener: ln, LogWriter: &syncBuf{}}
	_, err := run(plainHandler(), cfg)
	var ee *ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitStarted(t *testing.T) {
	t.Run("started", func(t *testing.T) {
		s := NewServer(plainHandler(), Config{Listener: mustListen(t), LogWriter: &syncBuf{}})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- s.Serve(ctx) }()
		if err := s.WaitStarted(context.Background()); err != nil {
			t.Fatal(err)
		}
		if s.Addr() == nil {
			t.Error("Addr is set once WaitStarted returned")
		}
		cancel()
		<-done
		if err := s.WaitStarted(context.Background()); err != nil {
			t.Errorf("a server that started and stopped did start: %v", err)
		}
	})
	t.Run("startup failure", func(t *testing.T) {
		h := &lifecycleHandler{startupErr: errors.New("boom")}
		s := NewServer(h, Config{Listener: mustListen(t), LogWriter: &syncBuf{}})
		go s.Serve(context.Background())
		err := s.WaitStarted(context.Background())
		var ee *ExitError
		if !errors.As(err, &ee) || ee.Code != exitStartupFailure {
			t.Errorf("err = %v, want the startup failure", err)
		}
	})
	t.Run("stopped without error before listening", func(t *testing.T) {
		s := NewServer(plainHandler(), Config{Listener: mustListen(t), LogWriter: &syncBuf{}})
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Serve still starts: the signal waits for the startup
		go s.Serve(ctx)
		if err := s.WaitStarted(context.Background()); err != nil {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("context", func(t *testing.T) {
		s := NewServer(plainHandler(), Config{LogWriter: &syncBuf{}})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if err := s.WaitStarted(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a bad config", func(t *testing.T) {
		s := NewServer(plainHandler(), Config{Port: -1})
		go s.Serve(context.Background())
		var ce *ConfigError
		if err := s.WaitStarted(context.Background()); !errors.As(err, &ce) {
			t.Errorf("err = %v", err)
		}
	})
}

// A handler may set Connection itself. net/http's HTTP/2 server answers only an
// exact "close" with a GOAWAY, so during a lame duck (and for a connection past
// its age) the header is normalised to "close".
func TestConnectionHeaderIsNormalisedToCloseOnHTTP2(t *testing.T) {
	for _, spelling := range []string{"Close", "keep-alive, close", " CLOSE ", "keep-alive"} {
		t.Run(spelling, func(t *testing.T) {
			var peers syncList
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				peers.add(r.RemoteAddr)
				w.Header().Set("Connection", spelling)
				w.Write([]byte("ok"))
			})
			r, c := startMode(t, allModes[1], h, Config{TimeoutLameDuck: 3 * time.Second})
			getBody(t, c, r.url+"/") // before the lame duck: the handler's header is dropped by net/http for h2
			r.sigs <- os.Interrupt
			r.logs.waitFor(t, "Lame duck for")
			for range 2 {
				if resp, _ := getBody(t, c, r.url+"/"); resp.StatusCode != 200 {
					t.Fatalf("status %d", resp.StatusCode)
				}
			}
			got := peers.list()
			if len(got) != 3 {
				t.Fatalf("peers = %v", got)
			}
			// The first request of the lame duck is answered and closes the
			// connection (GOAWAY): the next one is on another.
			if got[1] == got[2] {
				t.Errorf("the connection was reused after a lame duck response: %v", got)
			}
		})
	}
}

func TestConnectionHeaderIsNormalisedOnHTTP1(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "keep-alive, Close")
		w.Write([]byte("ok"))
	})
	r := startRun(t, h, Config{LimitConnectionMaxAge: -1})
	raw := rawGet(t, r.addr, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if strings.Count(strings.ToLower(raw), "connection:") != 1 || !strings.Contains(raw, "Connection: close\r\n") {
		t.Errorf("%s", raw)
	}
}

type syncList struct {
	mu sync.Mutex
	l  []string
}

func (s *syncList) add(v string) { s.mu.Lock(); s.l = append(s.l, v); s.mu.Unlock() }
func (s *syncList) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.l...)
}
