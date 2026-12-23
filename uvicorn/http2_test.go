package uvicorn

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// mode is one way to reach the server: HTTP/1.1 or HTTP/2, in cleartext or over
// TLS.
type mode struct {
	name  string
	tls   bool
	http2 bool // --http2
	major int  // the protocol version the client ends up with
}

var allModes = []mode{
	{"h1", false, false, 1},
	{"h2c", false, true, 2},
	{"tls-h1", true, false, 1},
	{"tls-h2", true, true, 2},
}

var http2Modes = []mode{allModes[1], allModes[3]}

// h2cClient speaks HTTP/2 with prior knowledge, which is all that --http2 serves
// in cleartext.
func h2cClient(t *testing.T) *http.Client {
	t.Helper()
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	tr := &http.Transport{Protocols: &p}
	t.Cleanup(tr.CloseIdleConnections)
	return trackClient(t, &http.Client{Transport: tr, Timeout: 10 * time.Second})
}

func h1Client(t *testing.T) *http.Client {
	t.Helper()
	tr := &http.Transport{}
	t.Cleanup(tr.CloseIdleConnections)
	return trackClient(t, &http.Client{Transport: tr, Timeout: 10 * time.Second})
}

// startMode starts the server in mode m and returns it with a client of the
// matching kind.
func startMode(t *testing.T, m mode, h http.Handler, cfg Config) (*running, *http.Client) {
	t.Helper()
	cfg.HTTP2 = m.http2
	if !m.tls {
		r := startRun(t, h, cfg)
		if m.http2 {
			return r, h2cClient(t)
		}
		return r, h1Client(t)
	}
	pki := newTestPKI(t)
	c := pki.config()
	cfg.SSLCertfile, cfg.SSLKeyfile = c.SSLCertfile, c.SSLKeyfile
	return startTLS(t, h, cfg), httpsClient(t, pki, true, nil)
}

func TestHTTP2Protocols(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		tls, h2    bool
		h1, h2tls  bool
		h2cleartxt bool
	}{
		{"cleartext http/1.1 only", false, false, true, false, false},
		{"cleartext with --http2 is prior-knowledge h2c", false, true, true, true, true},
		{"tls without --http2 does not offer h2", true, false, true, false, false},
		{"tls with --http2 offers h2", true, true, true, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newHTTPServer(Config{}, plainHandler())
			setProtocols(srv, tt.tls, tt.h2)
			p := srv.Protocols
			if p == nil {
				t.Fatal("Protocols is nil: net/http would offer h2 over TLS by default")
			}
			if p.HTTP1() != tt.h1 || p.HTTP2() != tt.h2tls || p.UnencryptedHTTP2() != tt.h2cleartxt {
				t.Errorf("HTTP1=%v HTTP2=%v UnencryptedHTTP2=%v, want %v %v %v",
					p.HTTP1(), p.HTTP2(), p.UnencryptedHTTP2(), tt.h1, tt.h2tls, tt.h2cleartxt)
			}
		})
	}
}

func TestHTTP2Settings(t *testing.T) {
	t.Parallel()
	srv := newHTTPServer(Config{}, plainHandler())
	c := srv.HTTP2
	if c == nil {
		t.Fatal("HTTP2 config is nil")
	}
	if c.MaxConcurrentStreams != 250 || c.MaxReadFrameSize != 1<<20 {
		t.Errorf("MaxConcurrentStreams=%d MaxReadFrameSize=%d", c.MaxConcurrentStreams, c.MaxReadFrameSize)
	}
	if c.SendPingTimeout != 30*time.Second || c.PingTimeout != 15*time.Second {
		t.Errorf("SendPingTimeout=%v PingTimeout=%v", c.SendPingTimeout, c.PingTimeout)
	}
}

type requirer struct {
	http.Handler
	need bool
}

func (r requirer) RequiresHTTP2() bool { return r.need }

func TestHTTP2Negotiation(t *testing.T) {
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			r, c := startMode(t, m, echoTLSHandler(), Config{})
			resp, body := getBody(t, c, r.url+"/")
			if resp.ProtoMajor != m.major {
				t.Errorf("client protocol HTTP/%d, want HTTP/%d (body %q)", resp.ProtoMajor, m.major, body)
			}
			if want := fmt.Sprintf("HTTP/%d.", m.major); !strings.HasPrefix(body, want) {
				t.Errorf("the handler saw %q, want %s", body, want)
			}
			if m.tls && m.http2 && resp.TLS.NegotiatedProtocol != "h2" {
				t.Errorf("ALPN = %q, want h2", resp.TLS.NegotiatedProtocol)
			}
			stop(t, r)
		})
	}
}

func TestHTTP2CleartextAlsoServesHTTP1(t *testing.T) {
	// Prior knowledge means the connection preface decides; an HTTP/1.1 client on
	// the same port is served as usual (uvicorn: "Upgrade: h2c" is not supported,
	// the request is served as HTTP/1.1).
	r, _ := startMode(t, allModes[1], echoTLSHandler(), Config{})
	resp, body := getBody(t, h1Client(t), r.url+"/")
	if resp.ProtoMajor != 1 || !strings.HasPrefix(body, "HTTP/1.1") {
		t.Errorf("got HTTP/%d %q", resp.ProtoMajor, body)
	}
	// "Upgrade: h2c" is ignored.
	req, _ := http.NewRequest("GET", r.url+"/", nil)
	req.Header.Set("Connection", "Upgrade, HTTP2-Settings")
	req.Header.Set("Upgrade", "h2c")
	req.Header.Set("HTTP2-Settings", "AAMAAABkAAQAoAAAAAIAAAAA")
	up, err := h1Client(t).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(up.Body)
	up.Body.Close()
	if up.StatusCode != 200 || up.ProtoMajor != 1 || !strings.HasPrefix(string(b), "HTTP/1.1") {
		t.Errorf("Upgrade: h2c answered HTTP/%d %d %q", up.ProtoMajor, up.StatusCode, b)
	}
	stop(t, r)
}

func TestHTTP2CleartextNeedsTheFlag(t *testing.T) {
	r := startRun(t, plainHandler(), Config{})
	if resp, err := h2cClient(t).Get(r.url + "/"); err == nil {
		resp.Body.Close()
		t.Errorf("a prior-knowledge h2c client got HTTP/%d %d without --http2", resp.ProtoMajor, resp.StatusCode)
	}
	stop(t, r)
}

func TestHTTP2RequiredByTheHandler(t *testing.T) {
	t.Run("cleartext", func(t *testing.T) {
		r := startRun(t, requirer{echoTLSHandler(), true}, Config{})
		resp, body := getBody(t, h2cClient(t), r.url+"/")
		if resp.ProtoMajor != 2 || !strings.HasPrefix(body, "HTTP/2.0") {
			t.Errorf("got HTTP/%d %q", resp.ProtoMajor, body)
		}
		stop(t, r)
		if !strings.Contains(r.logs.String(), "HTTP/2 enabled: the application requires it") {
			t.Errorf("log lacks the automatic enabling:\n%s", r.logs.String())
		}
	})
	t.Run("tls", func(t *testing.T) {
		pki := newTestPKI(t)
		r := startTLS(t, requirer{echoTLSHandler(), true}, pki.config())
		resp, _ := getBody(t, httpsClient(t, pki, true, nil), r.url+"/")
		if resp.ProtoMajor != 2 {
			t.Errorf("HTTP/%d", resp.ProtoMajor)
		}
		stop(t, r)
	})
	t.Run("false is not a requirement", func(t *testing.T) {
		r := startRun(t, requirer{plainHandler(), false}, Config{})
		if resp, err := h2cClient(t).Get(r.url + "/"); err == nil {
			resp.Body.Close()
			t.Errorf("h2c enabled for a handler that does not require it")
		}
		stop(t, r)
	})
	t.Run("Build runs first", func(t *testing.T) {
		// The marker may depend on what Build registered (gRPC services).
		built := false
		h := &buildRequirer{Handler: plainHandler(), built: &built}
		r := startRun(t, h, Config{})
		resp, _ := getBody(t, h2cClient(t), r.url+"/")
		if resp.ProtoMajor != 2 {
			t.Errorf("HTTP/%d", resp.ProtoMajor)
		}
		stop(t, r)
	})
	t.Run("an incompatible TLS configuration is a startup error", func(t *testing.T) {
		pki := newTestPKI(t)
		cfg := pki.config()
		cfg.SSLCiphers = "AES128-SHA" // no ECDHE AEAD suite: HTTP/2 cannot run
		cfg.Listener, cfg.LogWriter = mustListen(t), io.Discard
		err := Run(requirer{plainHandler(), true}, cfg)
		if err == nil || !strings.Contains(err.Error(), "HTTP/2") {
			t.Errorf("err = %v, want a message about HTTP/2", err)
		}
	})
}

type buildRequirer struct {
	http.Handler
	built *bool
}

func (b *buildRequirer) Build() error        { *b.built = true; return nil }
func (b *buildRequirer) RequiresHTTP2() bool { return *b.built }

func TestHTTP2TLSWithoutAEADCiphersFallsBack(t *testing.T) {
	// --http2 over TLS with a cipher list that HTTP/2 forbids: net/http would fail
	// to start; the server serves HTTP/1.1 and says why.
	pki := newTestPKI(t)
	cfg := pki.config()
	cfg.HTTP2 = true
	cfg.SSLCiphers = "ECDHE-ECDSA-AES128-SHA"
	r := startTLS(t, echoTLSHandler(), cfg)
	c := httpsClient(t, pki, true, func(cc *tls.Config) { cc.MaxVersion = tls.VersionTLS12 })
	resp, _ := getBody(t, c, r.url+"/")
	if resp.ProtoMajor != 1 {
		t.Errorf("HTTP/%d, want HTTP/1.1", resp.ProtoMajor)
	}
	stop(t, r)
	if !strings.Contains(r.logs.String(), "WARNING:  HTTP/2 over TLS is disabled") {
		t.Errorf("log lacks the warning:\n%s", r.logs.String())
	}
}

func TestHTTP2TLSOldVersionFallsBack(t *testing.T) {
	pki := newTestPKI(t)
	cfg := pki.config()
	cfg.HTTP2, cfg.SSLVersion = true, 4 // PROTOCOL_TLSv1_1: HTTP/2 needs 1.2
	r := startTLS(t, echoTLSHandler(), cfg)
	c := httpsClient(t, pki, true, func(cc *tls.Config) { cc.MinVersion, cc.MaxVersion = tls.VersionTLS11, tls.VersionTLS11 })
	resp, _ := getBody(t, c, r.url+"/")
	if resp.ProtoMajor != 1 || resp.TLS.Version != tls.VersionTLS11 {
		t.Errorf("HTTP/%d over %s", resp.ProtoMajor, tls.VersionName(resp.TLS.Version))
	}
	stop(t, r)
}

// TestHTTP2ConcurrentStreams: streams of one connection run at the same time.
func TestHTTP2ConcurrentStreams(t *testing.T) {
	const n = 8
	for _, m := range http2Modes {
		t.Run(m.name, func(t *testing.T) {
			var (
				mu      sync.Mutex
				arrived int
				all     = make(chan struct{})
			)
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				arrived++
				if arrived == n {
					close(all)
				}
				mu.Unlock()
				select {
				case <-all:
					fmt.Fprint(w, "together")
				case <-time.After(10 * time.Second):
					http.Error(w, "streams did not overlap", http.StatusGatewayTimeout)
				}
			})
			r, c := startMode(t, m, h, Config{})
			var wg sync.WaitGroup
			conns := map[string]bool{}
			var cmu sync.Mutex
			for range n {
				wg.Go(func() {
					trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
						cmu.Lock()
						conns[i.Conn.LocalAddr().String()] = true
						cmu.Unlock()
					}}
					req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "GET", r.url+"/", nil)
					resp, err := c.Do(req)
					if err != nil {
						t.Error(err)
						return
					}
					b, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					if string(b) != "together" {
						t.Errorf("body %q", b)
					}
				})
			}
			wg.Wait()
			if len(conns) != 1 {
				t.Errorf("%d connections, want the streams to share one", len(conns))
			}
			stop(t, r)
		})
	}
}

// TestEarlyHints: a 103 written by the handler reaches the client before the
// final response and does not start the response for httpguard.
func TestEarlyHints(t *testing.T) {
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Add("Link", `</style.css>; rel=preload; as=style`)
				w.Header().Add("Link", `</app.js>; rel=preload; as=script`)
				w.WriteHeader(http.StatusEarlyHints)
				w.Header().Del("Link")
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Content-Length", "5")
				_, _ = io.WriteString(w, "final")
			})
			r, c := startMode(t, m, h, Config{})
			var (
				mu    sync.Mutex
				codes []int
				links []string
			)
			trace := &httptrace.ClientTrace{Got1xxResponse: func(code int, hdr textproto.MIMEHeader) error {
				mu.Lock()
				defer mu.Unlock()
				codes = append(codes, code)
				links = append(links, hdr["Link"]...)
				return nil
			}}
			req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "GET", r.url+"/", nil)
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			mu.Lock()
			defer mu.Unlock()
			if resp.StatusCode != 200 || string(b) != "final" || resp.ProtoMajor != m.major {
				t.Errorf("final response: HTTP/%d %d %q", resp.ProtoMajor, resp.StatusCode, b)
			}
			if len(codes) != 1 || codes[0] != 103 {
				t.Errorf("informational responses = %v, want [103]", codes)
			}
			if want := []string{`</style.css>; rel=preload; as=style`, `</app.js>; rel=preload; as=script`}; fmt.Sprint(links) != fmt.Sprint(want) {
				t.Errorf("Link of the 103 = %q, want %q", links, want)
			}
			if resp.Header.Get("Server") == "" {
				t.Error("the default Server header is missing from the final response")
			}
			stop(t, r)
			if strings.Contains(r.logs.String(), "ERROR") {
				t.Errorf("unexpected errors:\n%s", r.logs.String())
			}
		})
	}
}

// TestEarlyHintsAreNotAResponse: a handler that sends a 103 and returns has not
// answered; it gets the 500, as with no output at all.
func TestEarlyHintsAreNotAResponse(t *testing.T) {
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Link", `</a.css>; rel=preload`)
				w.WriteHeader(http.StatusEarlyHints)
			})
			r, c := startMode(t, m, h, Config{})
			resp, body := getBody(t, c, r.url+"/")
			if resp.StatusCode != 500 || body != "Internal Server Error" {
				t.Errorf("got %d %q, want the 500", resp.StatusCode, body)
			}
			stop(t, r)
			if !strings.Contains(r.logs.String(), "Handler returned without writing a response.") {
				t.Errorf("log:\n%s", r.logs.String())
			}
		})
	}
}

// TestEarlyHintsThenContentLength: the Content-Length check still applies to the
// final response after a 103 (a 103 is not a body).
func TestEarlyHintsThenContentLength(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Set("Content-Length", "3")
		_, _ = io.WriteString(w, "abc")
		if _, err := io.WriteString(w, "def"); !errors.Is(err, http.ErrContentLength) {
			t.Errorf("writing more than Content-Length: err = %v, want http.ErrContentLength", err)
		}
	})
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			r, c := startMode(t, m, h, Config{})
			resp, err := c.Get(r.url + "/")
			if err == nil {
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if string(b) != "abc" {
					t.Errorf("body = %q", b)
				}
			}
			stop(t, r)
			if !strings.Contains(r.logs.String(), "Response content longer than Content-Length") {
				t.Errorf("log:\n%s", r.logs.String())
			}
		})
	}
}

// TestTrailers: trailers declared with Trailer and written with TrailerPrefix
// reach the client in HTTP/1.1 (chunked) and HTTP/2.
func TestTrailers(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "X-Checksum")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "payload")
		w.Header().Set("X-Checksum", "abc123")
		w.Header().Set(http.TrailerPrefix+"X-Undeclared", "late")
	})
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			r, c := startMode(t, m, h, Config{})
			resp, err := c.Get(r.url + "/")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(b) != "payload" || resp.ProtoMajor != m.major {
				t.Errorf("HTTP/%d %q", resp.ProtoMajor, b)
			}
			if got := resp.Trailer.Get("X-Checksum"); got != "abc123" {
				t.Errorf("declared trailer = %q (all: %v)", got, resp.Trailer)
			}
			if got := resp.Trailer.Get("X-Undeclared"); got != "late" {
				t.Errorf("undeclared trailer = %q (all: %v)", got, resp.Trailer)
			}
			if resp.Header.Get("Server") == "" {
				t.Error("default Server header missing")
			}
			stop(t, r)
		})
	}
}

// TestHTTPGuardOverHTTP2: the default headers, the 500 and the Content-Length
// checks behave on every protocol.
func TestHTTPGuardOverHTTP2(t *testing.T) {
	for _, m := range http2Modes {
		t.Run(m.name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/ok":
					fmt.Fprint(w, "ok")
				case "/panic":
					w.Header().Set("X-Leak", "must not survive")
					panic("boom")
				case "/silent":
				case "/panic-after-write":
					_, _ = io.WriteString(w, "partial")
					w.(http.Flusher).Flush()
					panic("late boom")
				case "/hijack":
					_, ok := w.(http.Hijacker)
					fmt.Fprintf(w, "%v", ok)
				case "/flush-error":
					if err := http.NewResponseController(w).Flush(); err != nil {
						fmt.Fprint(w, err.Error())
						return
					}
					fmt.Fprint(w, "flushed")
				}
			})
			r, c := startMode(t, m, h, Config{Headers: [][2]string{{"X-Custom", "1"}}})

			resp, body := getBody(t, c, r.url+"/ok")
			if resp.ProtoMajor != 2 || body != "ok" || resp.Header.Get("Server") != "fastapi-go" ||
				resp.Header.Get("X-Custom") != "1" || resp.Header.Get("Date") == "" {
				t.Errorf("defaults: HTTP/%d %q %v", resp.ProtoMajor, body, resp.Header)
			}

			// The 500 does not close the connection: the next request reuses it.
			resp, body = getBody(t, c, r.url+"/panic")
			if resp.StatusCode != 500 || body != "Internal Server Error" ||
				resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" || resp.Header.Get("X-Leak") != "" ||
				resp.Header.Get("Server") != "fastapi-go" {
				t.Errorf("panic: %d %q %v", resp.StatusCode, body, resp.Header)
			}
			reused := false
			trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }}
			req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "GET", r.url+"/silent", nil)
			sresp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			sb, _ := io.ReadAll(sresp.Body)
			sresp.Body.Close()
			if sresp.StatusCode != 500 || string(sb) != "Internal Server Error" {
				t.Errorf("no response: %d %q", sresp.StatusCode, sb)
			}
			if !reused {
				t.Error("the connection was not reused after the 500 (HTTP/2 must not send Connection: close)")
			}

			// A panic after the response started resets the stream, not the connection.
			resp, err = c.Get(r.url + "/panic-after-write")
			if err == nil {
				_, err = io.ReadAll(resp.Body)
				resp.Body.Close()
			}
			if err == nil {
				t.Error("a response that panicked after it started ended cleanly")
			}
			_, body = getBody(t, c, r.url+"/ok")
			if body != "ok" {
				t.Errorf("after the reset: %q", body)
			}

			if _, body = getBody(t, c, r.url+"/hijack"); body != "false" {
				t.Errorf("Hijacker offered over HTTP/2: %q", body)
			}
			if _, body = getBody(t, c, r.url+"/flush-error"); body != "flushed" {
				t.Errorf("flush: %q", body)
			}
			stop(t, r)
			logs := r.logs.String()
			for _, want := range []string{"Exception in ASGI application", "Handler returned without writing a response."} {
				if !strings.Contains(logs, want) {
					t.Errorf("log lacks %q", want)
				}
			}
		})
	}
}

// TestHTTP2GracefulShutdown: GOAWAY, in-flight streams finish, then Run returns.
func TestHTTP2GracefulShutdown(t *testing.T) {
	for _, m := range http2Modes {
		t.Run(m.name, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/slow" {
					close(started)
					<-release
				}
				fmt.Fprint(w, "done")
			})
			r, c := startMode(t, m, h, Config{})
			if _, body := getBody(t, c, r.url+"/"); body != "done" { // an open, idle connection
				t.Fatalf("body %q", body)
			}
			type result struct {
				body string
				err  error
			}
			res := make(chan result, 1)
			go func() {
				resp, err := c.Get(r.url + "/slow")
				if err != nil {
					res <- result{err: err}
					return
				}
				defer resp.Body.Close()
				b, err := io.ReadAll(resp.Body)
				res <- result{string(b), err}
			}()
			<-started
			r.sigs <- os.Interrupt
			r.logs.waitFor(t, "Waiting for connections to close")
			r.notDone(50 * time.Millisecond)
			close(release)
			if got := <-res; got.err != nil || got.body != "done" {
				t.Errorf("in-flight stream: %q, %v", got.body, got.err)
			}
			if err := r.wait(10 * time.Second); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// wrapper is a middleware-like handler that exposes what it wraps.
type wrapper struct{ next http.Handler }

func (w wrapper) ServeHTTP(rw http.ResponseWriter, r *http.Request) { w.next.ServeHTTP(rw, r) }
func (w wrapper) Unwrap() http.Handler                              { return w.next }

// opaque wraps without Unwrap.
type opaque struct{ next http.Handler }

func (o opaque) ServeHTTP(rw http.ResponseWriter, r *http.Request) { o.next.ServeHTTP(rw, r) }

// loop's Unwrap returns itself.
type loop struct{}

func (l *loop) ServeHTTP(http.ResponseWriter, *http.Request) {}
func (l *loop) Unwrap() http.Handler                         { return l }

type nilUnwrap struct{}

func (nilUnwrap) ServeHTTP(http.ResponseWriter, *http.Request) {}
func (nilUnwrap) Unwrap() http.Handler                         { return nil }

func TestRequiresHTTP2ThroughWrappers(t *testing.T) {
	t.Parallel()
	need := requirer{plainHandler(), true}
	no := requirer{plainHandler(), false}
	deep := http.Handler(need)
	for range 5 {
		deep = wrapper{deep}
	}
	tooDeep := http.Handler(need)
	for range maxUnwrapDepth + 1 {
		tooDeep = wrapper{tooDeep}
	}
	for _, tt := range []struct {
		name string
		h    http.Handler
		want bool
	}{
		{"direct", need, true},
		{"direct false", no, false},
		{"plain handler", plainHandler(), false},
		{"wrapped once", wrapper{need}, true},
		{"wrapped five times", deep, true},
		{"wrapped, false", wrapper{no}, false},
		{"outer false, inner true", requirerWrapper{false, need}, true},
		{"wrapper without Unwrap hides it", opaque{need}, false},
		{"beyond the depth limit", tooDeep, false},
		{"Unwrap returns itself", &loop{}, false},
		{"Unwrap returns nil", nilUnwrap{}, false},
	} {
		if got := requiresHTTP2(tt.h); got != tt.want {
			t.Errorf("%s: requiresHTTP2 = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// requirerWrapper is a wrapper that is itself a HTTP2Requirer.
type requirerWrapper struct {
	need bool
	next http.Handler
}

func (r requirerWrapper) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.next.ServeHTTP(w, req)
}
func (r requirerWrapper) RequiresHTTP2() bool  { return r.need }
func (r requirerWrapper) Unwrap() http.Handler { return r.next }

func TestHTTP2RequiredThroughAWrapperServes(t *testing.T) {
	r := startRun(t, wrapper{wrapper{requirer{echoTLSHandler(), true}}}, Config{})
	resp, _ := getBody(t, h2cClient(t), r.url+"/")
	if resp.ProtoMajor != 2 {
		t.Errorf("HTTP/%d through the wrappers, want HTTP/2", resp.ProtoMajor)
	}
	stop(t, r)

	// A wrapper that hides the marker leaves HTTP/1.1, unless --http2 is given.
	r = startRun(t, opaque{requirer{echoTLSHandler(), true}}, Config{})
	if resp, err := h2cClient(t).Get(r.url + "/"); err == nil {
		resp.Body.Close()
		t.Error("h2c enabled for a handler hidden behind a wrapper without Unwrap")
	}
	stop(t, r)
	r = startRun(t, opaque{requirer{echoTLSHandler(), true}}, Config{HTTP2: true})
	if resp, _ := getBody(t, h2cClient(t), r.url+"/"); resp.ProtoMajor != 2 {
		t.Errorf("HTTP/%d with Config.HTTP2", resp.ProtoMajor)
	}
	stop(t, r)
}
