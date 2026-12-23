package uvicorn

import (
	"context"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// limitRuntime is what the limits take from the outside: a clock and random
// numbers. The zero value is the real ones; tests replace them.
type limitRuntime struct {
	now     func() time.Time
	uniform func() float64  // [0, 1): the jitter of a connection's age
	intn    func(n int) int // [0, n): the jitter of limit_max_requests
}

func (r limitRuntime) withDefaults() limitRuntime {
	if r.now == nil {
		r.now = time.Now
	}
	if r.uniform == nil {
		r.uniform = rand.Float64
	}
	if r.intn == nil {
		r.intn = rand.IntN
	}
	return r
}

// limits holds the three limits of uvicorn that the server enforces:
// limit_concurrency, limit_max_requests (with its jitter) and
// limit_connection_max_age. A nil *limits has none.
type limits struct {
	rt limitRuntime

	concurrency  int64
	active       atomic.Int64
	allowUpgrade bool // WebSocket upgrades are exempt from the concurrency limit

	maxRequests int64 // after the jitter; 0 is unlimited
	total       atomic.Int64
	reached     chan struct{}
	reachOnce   sync.Once

	maxAge    time.Duration
	hasMaxAge bool
}

// newLimits resolves the limits of a prepared Config; nil when none is set.
// limit_max_requests_jitter is added once, here (uvicorn: the cached_property
// Server.limit_max_requests).
func newLimits(c Config, rt limitRuntime) *limits {
	if c.LimitConcurrency == 0 && c.LimitMaxRequests == 0 && c.LimitConnectionMaxAge == 0 {
		return nil
	}
	rt = rt.withDefaults()
	l := &limits{
		rt:          rt,
		concurrency: int64(c.LimitConcurrency),
		reached:     make(chan struct{}),
	}
	if c.LimitMaxRequests > 0 {
		l.maxRequests = int64(c.LimitMaxRequests)
		if c.LimitMaxRequestsJitter > 0 {
			l.maxRequests += int64(rt.intn(c.LimitMaxRequestsJitter + 1))
		}
	}
	if c.LimitConnectionMaxAge != 0 {
		l.hasMaxAge = true
		l.maxAge = max(c.LimitConnectionMaxAge, 0) // a negative value is 0 seconds
	}
	return l
}

// admit takes a slot for a request, or reports that the concurrency limit is
// reached. A request that was admitted must call done when its handler
// returns. A nil receiver admits everything.
//
// The count is of the requests being handled, an HTTP/1.1 request or an HTTP/2
// stream, including a hijacked connection's handler until it returns. uvicorn
// counts connections (also idle ones) and tasks; counting requests is what
// "concurrency" means for a Go server, where an idle connection costs
// nothing (docs/compat.md).
//
// A WebSocket upgrade is counted and refused like any other request. uvicorn
// lets an upgrade through, but here the decision would rest on two request
// headers ("Connection: upgrade", "Upgrade: websocket") that any client can add
// to an ordinary route to get round the limit; the question is open for the
// WebSocket implementation (P9-04), which knows whether the upgrade happened.
func (l *limits) admit() (ok bool) {
	if l == nil || l.concurrency == 0 {
		return true
	}
	for {
		n := l.active.Load()
		if n >= l.concurrency {
			return false
		}
		if l.active.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (l *limits) done() {
	if l != nil && l.concurrency != 0 {
		l.active.Add(-1)
	}
}

// completed counts a finished response (uvicorn: total_requests, incremented
// by on_response_complete) and stops the server once the limit is reached.
func (l *limits) completed() {
	if l == nil || l.maxRequests == 0 {
		return
	}
	if l.total.Add(1) >= l.maxRequests {
		l.reachOnce.Do(func() { close(l.reached) })
	}
}

// reachedCh is closed when limit_max_requests is reached; nil (never) without it.
func (l *limits) reachedCh() <-chan struct{} {
	if l == nil || l.maxRequests == 0 {
		return nil
	}
	return l.reached
}

// connAge is the end of a connection's life (uvicorn: Protocol.deadline).
type connAge struct{ deadline time.Time }

type connAgeKey struct{}

// connContext is http.Server.ConnContext: it stamps a new connection with the
// time after which it is retired, now + age * uniform(0.9, 1).
func (l *limits) connContext(ctx context.Context, _ net.Conn) context.Context {
	if l == nil || !l.hasMaxAge {
		return ctx
	}
	age := time.Duration(float64(l.maxAge) * (0.9 + 0.1*l.rt.uniform()))
	return context.WithValue(ctx, connAgeKey{}, &connAge{deadline: l.rt.now().Add(age)})
}

// expired reports whether the connection of r has outlived its age, so that
// the response must close it (uvicorn: keep_alive = monotonic() < deadline).
func (l *limits) expired(r *http.Request) bool {
	if l == nil || !l.hasMaxAge {
		return false
	}
	c, ok := r.Context().Value(connAgeKey{}).(*connAge)
	return ok && !l.rt.now().Before(c.deadline)
}

const serviceUnavailableBody = "Service Unavailable"

// serviceUnavailable is flow_control.service_unavailable: 503, text/plain,
// Content-Length 19 and, on HTTP/1.1, Connection: close. Over HTTP/2 the header
// is left out, as in uvicorn, where the HTTP/2 implementation strips it: a
// refusal is no reason to end the connection, whose other streams are fine, and
// the GOAWAY that net/http would send (gracefully, after the streams in
// progress) would make the client reconnect for every refused request, which
// is the load that the limit is there to shed. When a lame duck or a
// connection that is past LimitConnectionMaxAge asks for the connection to
// close, the guard adds the header to this response as to any other.
func serviceUnavailable(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(serviceUnavailableBody)))
	if r.ProtoMajor < 2 {
		h.Set("Connection", "close")
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(serviceUnavailableBody))
}
