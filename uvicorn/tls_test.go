package uvicorn

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startTLS is startRun for a TLS server: the URL is https.
func startTLS(t *testing.T, h http.Handler, cfg Config) *running {
	t.Helper()
	r := startRun(t, h, cfg)
	r.url = "https://" + r.addr
	return r
}

func stop(t *testing.T, r *running) {
	t.Helper()
	closeClients(t)
	r.sigs <- os.Interrupt
	if err := r.wait(10 * time.Second); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func echoTLSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := "none"
		if r.TLS != nil {
			state = fmt.Sprintf("%s %s", tlsVersionName(r.TLS.Version), tls.CipherSuiteName(r.TLS.CipherSuite))
			if len(r.TLS.PeerCertificates) > 0 {
				state += " client=" + r.TLS.PeerCertificates[0].Subject.CommonName
			}
		}
		fmt.Fprintf(w, "%s %s", r.Proto, state)
	})
}

func tlsVersionName(v uint16) string { return tls.VersionName(v) }

func getBody(t *testing.T, c *http.Client, url string) (*http.Response, string) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the body: %v", err)
	}
	return resp, string(b)
}

func TestTLSServesHTTPS(t *testing.T) {
	pki := newTestPKI(t)
	r := startTLS(t, echoTLSHandler(), pki.config())
	resp, body := getBody(t, httpsClient(t, pki, true, nil), r.url+"/")
	if resp.StatusCode != 200 || !strings.HasPrefix(body, "HTTP/1.1 TLS 1.3") {
		t.Errorf("got %d %q, want HTTP/1.1 over TLS 1.3 (no --http2: no h2 in ALPN)", resp.StatusCode, body)
	}
	if resp.TLS == nil || resp.TLS.NegotiatedProtocol != "http/1.1" && resp.TLS.NegotiatedProtocol != "" {
		t.Errorf("ALPN = %+v", resp.TLS)
	}
	if !strings.Contains(r.logs.String(), "Uvicorn running on https://"+r.addr) {
		t.Errorf("log lacks the https URL:\n%s", r.logs.String())
	}

	// A client that does not trust the CA is refused.
	if _, err := (&http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}).Get(r.url + "/"); err == nil {
		t.Error("a client that does not know the CA connected")
	}
	// Plain HTTP to the TLS port: net/http answers 400.
	plain, err := http.Get("http://" + r.addr + "/")
	if err != nil {
		t.Fatalf("plain request: %v", err)
	}
	plain.Body.Close()
	if plain.StatusCode != http.StatusBadRequest {
		t.Errorf("plain HTTP to the TLS port: %d", plain.StatusCode)
	}
	stop(t, r)
}

func TestTLSCertfileOnly(t *testing.T) {
	// uvicorn's test_run_chain: the key is in the certificate file.
	pki := newTestPKI(t)
	r := startTLS(t, echoTLSHandler(), Config{SSLCertfile: pki.CombinedFile})
	if resp, _ := getBody(t, httpsClient(t, pki, false, nil), r.url+"/"); resp.StatusCode != 200 {
		t.Errorf("status %d", resp.StatusCode)
	}
	stop(t, r)
}

func TestTLSEncryptedKeys(t *testing.T) {
	pki := newTestPKI(t)
	for _, tt := range []struct {
		name string
		key  string
	}{
		{"legacy PEM encryption", pki.legacyEncryptedKey("uvicorn password for the win")},
		{"PKCS#8 PBES2", pki.pbes2Key("uvicorn password for the win", pbes2Params{prfOID: oidHMACSHA25})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := startTLS(t, echoTLSHandler(), Config{SSLCertfile: pki.CertFile, SSLKeyfile: tt.key,
				SSLKeyfilePassword: "uvicorn password for the win"})
			if resp, _ := getBody(t, httpsClient(t, pki, false, nil), r.url+"/"); resp.StatusCode != 200 {
				t.Errorf("status %d", resp.StatusCode)
			}
			stop(t, r)
		})
	}
	t.Run("wrong password is a startup error", func(t *testing.T) {
		err := Run(plainHandler(), Config{SSLCertfile: pki.CertFile, SSLKeyfile: pki.legacyEncryptedKey("a"),
			SSLKeyfilePassword: "b", Listener: mustListen(t), LogWriter: io.Discard})
		var ce *ConfigError
		if !errors.As(err, &ce) || ce.Option != "--ssl-keyfile" {
			t.Errorf("err = %v, want a *ConfigError for --ssl-keyfile", err)
		}
	})
}

// TestTLSStartupErrors: the problems of the ssl_* options end Run before anything
// is served, with a ConfigError naming the option, and the listener is closed.
func TestTLSStartupErrors(t *testing.T) {
	pki := newTestPKI(t)
	dir := t.TempDir()
	garbage := filepath.Join(dir, "garbage.pem")
	writeBytes(t, garbage, []byte("not pem\n"))
	for _, tt := range []struct {
		name string
		cfg  Config
		opt  string
		msg  string
	}{
		{"missing certfile", Config{SSLCertfile: filepath.Join(dir, "nope.pem"), SSLKeyfile: pki.KeyFile}, "--ssl-certfile", "nope.pem"},
		{"missing keyfile", Config{SSLCertfile: pki.CertFile, SSLKeyfile: filepath.Join(dir, "nope.key")}, "--ssl-keyfile", "nope.key"},
		{"garbage certfile", Config{SSLCertfile: garbage}, "--ssl-certfile", "no certificate"},
		{"missing ca", Config{SSLCertfile: pki.CertFile, SSLKeyfile: pki.KeyFile, SSLCACerts: filepath.Join(dir, "nope-ca.pem")}, "--ssl-ca-certs", "nope-ca.pem"},
		{"garbage ca", Config{SSLCertfile: pki.CertFile, SSLKeyfile: pki.KeyFile, SSLCACerts: garbage}, "--ssl-ca-certs", "no certificate"},
		{"no usable cipher", Config{SSLCertfile: pki.CertFile, SSLKeyfile: pki.KeyFile, SSLCiphers: "FOO"}, "--ssl-ciphers", "no cipher"},
		{"version 16 with CERT_NONE", Config{SSLCertfile: pki.CertFile, SSLKeyfile: pki.KeyFile, SSLVersion: 16}, "--ssl-version", "PROTOCOL_TLS_CLIENT"},
		{"version 16 with CERT_REQUIRED", Config{SSLCertfile: pki.CertFile, SSLKeyfile: pki.KeyFile, SSLVersion: 16, SSLCertReqs: 2, SSLCACerts: pki.CAFile}, "--ssl-version", "PROTOCOL_TLS_CLIENT"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ln := mustListen(t)
			addr := ln.Addr().String()
			tt.cfg.Listener = ln
			tt.cfg.LogWriter = io.Discard
			err := Run(plainHandler(), tt.cfg)
			var ce *ConfigError
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v (%T), want a *ConfigError", err, err)
			}
			if ce.Option != tt.opt || !strings.Contains(ce.Msg, tt.msg) {
				t.Errorf("err = %v, want option %q mentioning %q", err, tt.opt, tt.msg)
			}
			if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
				c.Close()
				t.Error("the listener was left open")
			}
		})
	}
}

func TestTLSVersions(t *testing.T) {
	pki := newTestPKI(t)
	type clientRange struct{ min, max uint16 }
	tests := []struct {
		name       string
		sslVersion int
		client     clientRange
		want       uint16 // 0: the handshake must fail
	}{
		{"default accepts 1.3", 0, clientRange{tls.VersionTLS10, tls.VersionTLS13}, tls.VersionTLS13},
		{"default accepts 1.2", 0, clientRange{tls.VersionTLS10, tls.VersionTLS12}, tls.VersionTLS12},
		{"default refuses 1.1", 0, clientRange{tls.VersionTLS10, tls.VersionTLS11}, 0},
		{"PROTOCOL_TLS_SERVER (17) is the default", 17, clientRange{tls.VersionTLS10, tls.VersionTLS11}, 0},
		{"PROTOCOL_TLS (2) accepts 1.3", 2, clientRange{tls.VersionTLS10, tls.VersionTLS13}, tls.VersionTLS13},
		{"PROTOCOL_TLSv1_2 (5) is exactly 1.2", 5, clientRange{tls.VersionTLS10, tls.VersionTLS13}, tls.VersionTLS12},
		{"PROTOCOL_TLSv1_2 (5) refuses 1.1", 5, clientRange{tls.VersionTLS10, tls.VersionTLS11}, 0},
		{"PROTOCOL_TLSv1_1 (4) is exactly 1.1", 4, clientRange{tls.VersionTLS10, tls.VersionTLS13}, tls.VersionTLS11},
		{"PROTOCOL_TLSv1_1 (4) refuses 1.0", 4, clientRange{tls.VersionTLS10, tls.VersionTLS10}, 0},
		{"PROTOCOL_TLSv1 (3) is exactly 1.0", 3, clientRange{tls.VersionTLS10, tls.VersionTLS13}, tls.VersionTLS10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := pki.config()
			cfg.SSLVersion = tt.sslVersion
			r := startTLS(t, echoTLSHandler(), cfg)
			c := httpsClient(t, pki, false, func(cc *tls.Config) {
				cc.MinVersion, cc.MaxVersion = tt.client.min, tt.client.max
			})
			resp, err := c.Get(r.url + "/")
			if tt.want == 0 {
				if err == nil {
					resp.Body.Close()
					t.Fatalf("handshake succeeded with TLS %s, want a failure", tls.VersionName(resp.TLS.Version))
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.TLS.Version != tt.want {
					t.Errorf("negotiated %s, want %s", tls.VersionName(resp.TLS.Version), tls.VersionName(tt.want))
				}
			}
			stop(t, r)
		})
	}
}

func TestTLSClientCertificates(t *testing.T) {
	pki := newTestPKI(t)
	cfgFor := func(reqs int, ca string) Config {
		c := pki.config()
		c.SSLCertReqs, c.SSLCACerts = reqs, ca
		return c
	}
	withCert := func(cc *tls.Config) { cc.Certificates = []tls.Certificate{pki.clientCert()} }
	withRogue := func(cc *tls.Config) { cc.Certificates = []tls.Certificate{pki.rogueClient()} }

	tests := []struct {
		name    string
		cfg     Config
		client  func(*tls.Config)
		wantErr bool
		want    string // substring of the body
	}{
		{"CERT_NONE: no certificate asked", cfgFor(0, pki.CAFile), nil, false, "TLS 1.3"},
		{"CERT_NONE: a certificate sent is not looked at", cfgFor(0, pki.CAFile), withCert, false, "TLS 1.3"},
		{"CERT_OPTIONAL: none is fine", cfgFor(1, pki.CAFile), nil, false, "TLS 1.3"},
		{"CERT_OPTIONAL: a good one is verified and visible", cfgFor(1, pki.CAFile), withCert, false, "client=client-1"},
		{"CERT_OPTIONAL: one from another CA is refused", cfgFor(1, pki.CAFile), withRogue, true, ""},
		{"CERT_REQUIRED: none is refused", cfgFor(2, pki.CAFile), nil, true, ""},
		{"CERT_REQUIRED: a good one is accepted", cfgFor(2, pki.CAFile), withCert, false, "client=client-1"},
		{"CERT_REQUIRED: one from another CA is refused", cfgFor(2, pki.CAFile), withRogue, true, ""},
		// Like a Python server context that loaded no CA: nothing is trusted.
		{"CERT_REQUIRED without a CA trusts nothing", cfgFor(2, ""), withCert, true, ""},
		{"CERT_OPTIONAL without a CA trusts nothing", cfgFor(1, ""), withCert, true, ""},
		{"CERT_OPTIONAL without a CA still allows no certificate", cfgFor(1, ""), nil, false, "TLS 1.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := startTLS(t, echoTLSHandler(), tt.cfg)
			resp, err := httpsClient(t, pki, false, tt.client).Get(r.url + "/")
			if tt.wantErr {
				if err == nil {
					resp.Body.Close()
					t.Fatal("the request succeeded, want a TLS failure")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if !strings.Contains(string(b), tt.want) {
					t.Errorf("body = %q, want it to contain %q", b, tt.want)
				}
			}
			stop(t, r)
		})
	}
}

func TestTLSCiphers(t *testing.T) {
	pki := newTestPKI(t)
	cfg := pki.config()
	cfg.SSLCiphers = "ECDHE-ECDSA-AES128-SHA"
	r := startTLS(t, echoTLSHandler(), cfg)

	// TLS 1.2 is limited to the one suite.
	c := httpsClient(t, pki, false, func(cc *tls.Config) { cc.MaxVersion = tls.VersionTLS12 })
	resp, _ := getBody(t, c, r.url+"/")
	if got := tls.CipherSuiteName(resp.TLS.CipherSuite); got != "TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA" {
		t.Errorf("suite = %s", got)
	}
	// A client that offers other suites only cannot connect over TLS 1.2.
	c = httpsClient(t, pki, false, func(cc *tls.Config) {
		cc.MaxVersion = tls.VersionTLS12
		cc.CipherSuites = []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}
	})
	if resp, err := c.Get(r.url + "/"); err == nil {
		resp.Body.Close()
		t.Errorf("connected with %s", tls.CipherSuiteName(resp.TLS.CipherSuite))
	}
	// TLS 1.3 suites cannot be configured: 1.3 is still served.
	resp, _ = getBody(t, httpsClient(t, pki, false, nil), r.url+"/")
	if resp.TLS.Version != tls.VersionTLS13 {
		t.Errorf("version = %s, want TLS 1.3 (its suites are not configurable)", tls.VersionName(resp.TLS.Version))
	}
	stop(t, r)
}

func TestTLSCiphersIgnoredNamesAreWarned(t *testing.T) {
	pki := newTestPKI(t)
	cfg := pki.config()
	cfg.SSLCiphers = "ECDHE-ECDSA-AES128-GCM-SHA256:DHE-RSA-AES256-SHA:TLS_AES_128_GCM_SHA256"
	r := startTLS(t, echoTLSHandler(), cfg)
	stop(t, r)
	logs := r.logs.String()
	for _, want := range []string{
		`WARNING:  --ssl-ciphers: "DHE-RSA-AES256-SHA" selects no cipher suite that Go can serve; ignored`,
		`WARNING:  --ssl-ciphers: "TLS_AES_128_GCM_SHA256" is a TLS 1.3 suite, which cannot be configured; ignored`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
}

func TestTLSConfigFactory(t *testing.T) {
	pki := newTestPKI(t)
	t.Run("default delegates to the options", func(t *testing.T) {
		called := false
		cfg := pki.config()
		cfg.TLSConfigFactory = func(c *Config, def func() (*tls.Config, error)) (*tls.Config, error) {
			called = true
			if c.SSLCertfile != pki.CertFile {
				t.Errorf("factory got SSLCertfile %q", c.SSLCertfile)
			}
			return def()
		}
		r := startTLS(t, echoTLSHandler(), cfg)
		if resp, _ := getBody(t, httpsClient(t, pki, false, nil), r.url+"/"); resp.StatusCode != 200 {
			t.Errorf("status %d", resp.StatusCode)
		}
		stop(t, r)
		if !called {
			t.Error("the factory was not called")
		}
	})
	t.Run("custom without the options", func(t *testing.T) {
		cert, err := tls.LoadX509KeyPair(pki.CertFile, pki.KeyFile)
		if err != nil {
			t.Fatal(err)
		}
		r := startTLS(t, echoTLSHandler(), Config{TLSConfigFactory: func(*Config, func() (*tls.Config, error)) (*tls.Config, error) {
			return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}, nil
		}})
		resp, _ := getBody(t, httpsClient(t, pki, false, nil), r.url+"/")
		if resp.TLS.Version != tls.VersionTLS13 {
			t.Errorf("version %x", resp.TLS.Version)
		}
		// The factory's configuration wins: it is served as returned.
		c := httpsClient(t, pki, false, func(cc *tls.Config) { cc.MaxVersion = tls.VersionTLS12 })
		if resp, err := c.Get(r.url + "/"); err == nil {
			resp.Body.Close()
			t.Error("a TLS 1.2 client connected to a TLS 1.3-only factory configuration")
		}
		stop(t, r)
	})
	for _, tt := range []struct {
		name string
		cfg  Config
		want string
	}{
		{"error", Config{TLSConfigFactory: func(*Config, func() (*tls.Config, error)) (*tls.Config, error) {
			return nil, errors.New("boom")
		}}, "boom"},
		{"nil result", Config{TLSConfigFactory: func(*Config, func() (*tls.Config, error)) (*tls.Config, error) {
			return nil, nil
		}}, "nil"},
		{"default without a certificate", Config{TLSConfigFactory: func(_ *Config, def func() (*tls.Config, error)) (*tls.Config, error) {
			return def()
		}}, "ssl_certfile"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.Listener, tt.cfg.LogWriter = mustListen(t), io.Discard
			err := Run(plainHandler(), tt.cfg)
			var ce *ConfigError
			if !errors.As(err, &ce) || !strings.Contains(strings.ToLower(ce.Msg), strings.ToLower(tt.want)) {
				t.Errorf("err = %v, want a *ConfigError mentioning %q", err, tt.want)
			}
		})
	}
}

// TestTLSGracefulShutdown: a request in flight over TLS finishes, and Run returns
// after it.
func TestTLSGracefulShutdown(t *testing.T) {
	pki := newTestPKI(t)
	started, release := make(chan struct{}), make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		fmt.Fprint(w, "done")
	})
	r := startTLS(t, h, pki.config())
	type result struct {
		body string
		err  error
	}
	res := make(chan result, 1)
	c := httpsClient(t, pki, false, nil)
	go func() {
		resp, err := c.Get(r.url + "/")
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
	got := <-res
	if got.err != nil || got.body != "done" {
		t.Errorf("in-flight request: %q, %v", got.body, got.err)
	}
	if err := r.wait(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.logs.String(), "Finished server process") {
		t.Errorf("log:\n%s", r.logs.String())
	}
}

// TestTLSHijackOnHTTP1: a TLS connection of HTTP/1.1 can still be taken over (the
// WebSocket upgrade), and Hijack is not offered where HTTP/2 cannot do it.
func TestTLSHijackOnHTTP1(t *testing.T) {
	pki := newTestPKI(t)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			fmt.Fprint(w, "no hijacker")
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, isTLS := conn.(*tls.Conn)
		fmt.Fprintf(rw, "HTTP/1.1 200 OK\r\nContent-Length: 8\r\nConnection: close\r\n\r\ntls=%v", isTLS)
		rw.Flush()
	})
	r := startTLS(t, h, pki.config())
	_, body := getBody(t, httpsClient(t, pki, false, nil), r.url+"/")
	if body != "tls=true" {
		t.Errorf("body = %q, want the hijacked connection to be the *tls.Conn", body)
	}
	stop(t, r)
}

func TestTLSHandshakeErrorsAreLogged(t *testing.T) {
	pki := newTestPKI(t)
	r := startTLS(t, plainHandler(), pki.config())
	conn, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(conn, "this is not a TLS handshake\r\n\r\n")
	conn.Close()
	r.logs.waitFor(t, "TLS handshake error")
	stop(t, r)
}

func TestTLSServerContextCancel(t *testing.T) {
	// Server.Serve (not Run) with TLS: cancelling the context shuts it down.
	pki := newTestPKI(t)
	ln := mustListen(t)
	cfg := pki.config()
	cfg.Listener, cfg.LogWriter = ln, io.Discard
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- NewServer(plainHandler(), cfg).Serve(ctx) }()
	c := httpsClient(t, pki, false, nil)
	// The listener is open already, so the request waits in its backlog until
	// the server is up.
	if resp, _ := getBody(t, c, "https://"+ln.Addr().String()+"/"); resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
	}
}

// TestDefaultTLSConfigMapping checks the *tls.Config that the ssl_* options
// produce, without a handshake.
func TestDefaultTLSConfigMapping(t *testing.T) {
	t.Parallel()
	pki := newTestPKI(t)
	for _, tt := range []struct {
		name       string
		mod        func(*Config)
		min, max   uint16
		clientAuth tls.ClientAuthType
		hasCAs     bool
		suites     int
	}{
		{"defaults: TLS 1.2 and up, no client certificates", func(*Config) {}, tls.VersionTLS12, 0, tls.NoClientCert, false, 0},
		{"ssl-version 17", func(c *Config) { c.SSLVersion = 17 }, tls.VersionTLS12, 0, tls.NoClientCert, false, 0},
		{"ssl-version 2 (PROTOCOL_TLS)", func(c *Config) { c.SSLVersion = 2 }, tls.VersionTLS12, 0, tls.NoClientCert, false, 0},
		{"ssl-version 3 (TLSv1)", func(c *Config) { c.SSLVersion = 3 }, tls.VersionTLS10, tls.VersionTLS10, tls.NoClientCert, false, 0},
		{"ssl-version 4 (TLSv1_1)", func(c *Config) { c.SSLVersion = 4 }, tls.VersionTLS11, tls.VersionTLS11, tls.NoClientCert, false, 0},
		{"ssl-version 5 (TLSv1_2)", func(c *Config) { c.SSLVersion = 5 }, tls.VersionTLS12, tls.VersionTLS12, tls.NoClientCert, false, 0},
		{"CERT_OPTIONAL", func(c *Config) { c.SSLCertReqs = 1; c.SSLCACerts = pki.CAFile }, tls.VersionTLS12, 0, tls.VerifyClientCertIfGiven, true, 0},
		{"CERT_REQUIRED", func(c *Config) { c.SSLCertReqs = 2; c.SSLCACerts = pki.CAFile }, tls.VersionTLS12, 0, tls.RequireAndVerifyClientCert, true, 0},
		{"CA without client authentication", func(c *Config) { c.SSLCACerts = pki.CAFile }, tls.VersionTLS12, 0, tls.NoClientCert, true, 0},
		{"CERT_REQUIRED without a CA gets an empty pool", func(c *Config) { c.SSLCertReqs = 2 }, tls.VersionTLS12, 0, tls.RequireAndVerifyClientCert, true, 0},
		{"ciphers", func(c *Config) { c.SSLCiphers = "ECDHE+AESGCM" }, tls.VersionTLS12, 0, tls.NoClientCert, false, 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := pki.config()
			tt.mod(&c)
			cfg, err := c.buildTLS(nil)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.MinVersion != tt.min || cfg.MaxVersion != tt.max || cfg.ClientAuth != tt.clientAuth ||
				(cfg.ClientCAs != nil) != tt.hasCAs || len(cfg.CipherSuites) != tt.suites || len(cfg.Certificates) != 1 {
				t.Errorf("min=%x max=%x auth=%v cas=%v suites=%d certs=%d", cfg.MinVersion, cfg.MaxVersion,
					cfg.ClientAuth, cfg.ClientCAs != nil, len(cfg.CipherSuites), len(cfg.Certificates))
			}
		})
	}
	if cfg, err := (Config{}).buildTLS(nil); cfg != nil || err != nil {
		t.Errorf("no ssl options: %v, %v", cfg, err)
	}
}

// logOf starts the server, stops it and returns what it logged.
func logOf(t *testing.T, cfg Config) string {
	t.Helper()
	r := startTLS(t, plainHandler(), cfg)
	stop(t, r)
	return r.logs.String()
}

func TestTLSOldVersionsWarn(t *testing.T) {
	pki := newTestPKI(t)
	for _, tt := range []struct {
		version int
		want    string
	}{
		{3, `WARNING:  --ssl-version 3 allows only TLS 1.0, which is deprecated and insecure`},
		{4, `WARNING:  --ssl-version 4 allows only TLS 1.1, which is deprecated and insecure`},
	} {
		cfg := pki.config()
		cfg.SSLVersion = tt.version
		if logs := logOf(t, cfg); !strings.Contains(logs, tt.want) {
			t.Errorf("version %d: log lacks %q:\n%s", tt.version, tt.want, logs)
		}
	}
	for _, v := range []int{0, 2, 5, 17} {
		cfg := pki.config()
		cfg.SSLVersion = v
		if logs := logOf(t, cfg); strings.Contains(logs, "insecure") {
			t.Errorf("version %d warned:\n%s", v, logs)
		}
	}
}

func TestTLSWeakCiphersWarn(t *testing.T) {
	pki := newTestPKI(t)
	cfg := pki.config()
	cfg.SSLCiphers = "ALL"
	logs := logOf(t, cfg)
	const prefix = "WARNING:  --ssl-ciphers selects cipher suites that crypto/tls disables by default"
	i := strings.Index(logs, prefix)
	if i < 0 {
		t.Fatalf("no warning:\n%s", logs)
	}
	line := logs[i : i+strings.IndexByte(logs[i:], '\n')]
	// Static RSA (no forward secrecy) and the CBC-SHA256 suites are named; the
	// ECDHE AEAD and ECDHE CBC-SHA1 suites are not.
	for _, name := range []string{"AES128-GCM-SHA256", "AES256-SHA", "AES128-SHA256", "ECDHE-RSA-AES128-SHA256", "ECDHE-ECDSA-AES128-SHA256"} {
		if !strings.Contains(line, name+",") && !strings.HasSuffix(line, name) {
			t.Errorf("warning does not name %s: %s", name, line)
		}
	}
	for _, name := range []string{"ECDHE-RSA-AES128-GCM-SHA256", "ECDHE-RSA-AES128-SHA,", "ECDHE-ECDSA-CHACHA20-POLY1305"} {
		if strings.Contains(line, name) {
			t.Errorf("warning names the sound suite %s: %s", name, line)
		}
	}
	for _, c := range []string{"ECDHE+AESGCM", "ECDHE-RSA-AES128-SHA", ""} {
		cfg.SSLCiphers = c
		if logs := logOf(t, cfg); strings.Contains(logs, "disables by default") {
			t.Errorf("%q warned:\n%s", c, logs)
		}
	}
}

// TestTLSOptionsWithoutCertificate: uvicorn's is_ssl is false without a key or
// certificate file and it would serve cleartext, ignoring the other ssl options.
func TestTLSOptionsWithoutCertificate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		cfg  Config
		opt  string
	}{
		{"cert reqs", Config{SSLCertReqs: 2}, "--ssl-cert-reqs"},
		{"ca certs", Config{SSLCACerts: "ca.pem"}, "--ssl-ca-certs"},
		{"ciphers", Config{SSLCiphers: "ECDHE"}, "--ssl-ciphers"},
		{"version", Config{SSLVersion: 5}, "--ssl-version"},
		{"password", Config{SSLKeyfilePassword: "pw"}, "--ssl-keyfile-password"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.cfg.Validate()
			var ce *ConfigError
			if !errors.As(err, &ce) || ce.Option != tt.opt || !strings.Contains(ce.Msg, "--ssl-certfile") {
				t.Fatalf("Validate = %v, want a *ConfigError for %s asking for --ssl-certfile", err, tt.opt)
			}
			// Run refuses it before it listens.
			ln := mustListen(t)
			tt.cfg.Listener, tt.cfg.LogWriter = ln, io.Discard
			if err := Run(plainHandler(), tt.cfg); !errors.As(err, &ce) || ce.Option != tt.opt {
				t.Errorf("Run = %v", err)
			}
		})
	}
	// The default version, a certificate, or a factory are fine.
	for _, c := range []Config{
		{SSLVersion: 17},
		{SSLCertfile: "c.pem", SSLCertReqs: 2},
		{SSLKeyfile: "k.pem", SSLCertfile: "c.pem", SSLCiphers: "ECDHE"},
		{TLSConfigFactory: func(*Config, func() (*tls.Config, error)) (*tls.Config, error) { return nil, nil }, SSLCertReqs: 2},
	} {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// The command line gets the same error.
	var out, errOut bytes.Buffer
	code := runMain(plainHandler(), []string{"--port", "0", "--ssl-cert-reqs", "2"}, &out, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "--ssl-certfile") {
		t.Errorf("code = %d, stderr = %q", code, errOut.String())
	}
}
