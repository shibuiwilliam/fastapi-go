package uvicorn

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// freshConns and freshGrace (the wait of the graceful shutdown for the connections that
// have not sent a byte yet), on fake connections and a fake clock.

type fakeConn struct{ net.Conn }

func newFresh() *freshConns { return &freshConns{set: map[net.Conn]struct{}{}} }

func TestFreshConnsWaitReturnsAtOnceWhenNoConnectionIsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFresh()
		t0 := time.Now()
		f.wait(freshGrace, nil)
		if d := time.Since(t0); d != 0 {
			t.Errorf("waited %v with no fresh connection", d)
		}
		// A connection that has been through its first request is not fresh any more.
		c := &fakeConn{}
		f.state(c, http.StateNew)
		f.state(c, http.StateActive)
		f.wait(freshGrace, nil)
		if d := time.Since(t0); d != 0 {
			t.Errorf("waited %v after the connection became active", d)
		}
	})
}

func TestFreshConnsWaitIsBoundedByTheGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFresh()
		f.state(&fakeConn{}, http.StateNew) // never sends anything
		t0 := time.Now()
		f.wait(freshGrace, nil)
		if d := time.Since(t0); d != freshGrace {
			t.Errorf("waited %v, want exactly the grace %v", d, freshGrace)
		}
		if freshGrace != 250*time.Millisecond {
			t.Errorf("freshGrace = %v: docs/compat.md says 250 ms", freshGrace)
		}
	})
}

func TestFreshConnsWaitEndsWhenTheConnectionSendsItsRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFresh()
		a, b := &fakeConn{}, &fakeConn{}
		f.state(a, http.StateNew)
		f.state(b, http.StateNew)
		go func() {
			time.Sleep(50 * time.Millisecond)
			f.state(a, http.StateActive)
			time.Sleep(50 * time.Millisecond)
			f.state(b, http.StateClosed) // a connection that closes without a request is not waited for either
		}()
		t0 := time.Now()
		f.wait(freshGrace, nil)
		d := time.Since(t0)
		if d < 100*time.Millisecond || d > 102*time.Millisecond {
			t.Errorf("waited %v, want 100 ms (the poll is every 2 ms)", d)
		}
	})
}

func TestFreshConnsWaitIsAbortedByForce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFresh()
		f.state(&fakeConn{}, http.StateNew)
		force := make(chan struct{})
		go func() {
			time.Sleep(30 * time.Millisecond)
			close(force)
		}()
		t0 := time.Now()
		f.wait(freshGrace, force)
		if d := time.Since(t0); d != 30*time.Millisecond {
			t.Errorf("waited %v, want it to end at the forced exit (30 ms)", d)
		}
		// Already forced: it does not wait at all.
		t1 := time.Now()
		f.wait(freshGrace, force)
		if d := time.Since(t1); d != 0 {
			t.Errorf("waited %v after the force was closed", d)
		}
	})
}

// An HTTP/1 connection that has sent nothing stays in StateNew in net/http, which is what
// makes it fresh; a complete request head makes it active.
func TestFreshConnsSeesAnHTTP1ConnectionThatSendsNothing(t *testing.T) {
	f := newFresh()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Config.ConnState = f.state
	srv.Start()
	defer srv.Close()

	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	deadline := time.Now().Add(5 * time.Second)
	for f.n.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("the connection is not fresh: n = %d", f.n.Load())
		}
		time.Sleep(time.Millisecond)
	}
	// Nothing sent: it stays fresh, and the wait is bounded by the grace.
	t0 := time.Now()
	f.wait(50*time.Millisecond, nil)
	if d := time.Since(t0); d < 50*time.Millisecond {
		t.Errorf("wait returned after %v with a silent connection", d)
	}
	if f.n.Load() != 1 {
		t.Errorf("n = %d, want 1: the connection is still silent", f.n.Load())
	}
	// net/http marks the connection active once the request head has been read, so a head
	// that is half sent is still fresh.
	if _, err := c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n")); err != nil {
		t.Fatal(err)
	}
	f.wait(50*time.Millisecond, nil)
	if f.n.Load() != 1 {
		t.Errorf("n = %d, want 1: the head is not complete", f.n.Load())
	}
	if _, err := c.Write([]byte("\r\n")); err != nil {
		t.Fatal(err)
	}
	f.wait(5*time.Second, nil)
	if f.n.Load() != 0 {
		t.Errorf("n = %d after the request head", f.n.Load())
	}
}
