package wsproto

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// unwrapOnly is a middleware style ResponseWriter wrapper: it implements Unwrap
// only, not http.Hijacker.
type unwrapOnly struct{ http.ResponseWriter }

func (w unwrapOnly) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Upgrade must find the Hijacker behind wrappers (http.ResponseController).
func TestUpgradeThroughUnwrapWrapper(t *testing.T) {
	defer leakCheck(t)()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		echoHandler(func(*http.Request) Options { return Options{} }).ServeHTTP(unwrapOnly{w}, r)
	}))
	defer srv.Close()
	nc, br, resp := handshake(t, srv, "GET", goodHeaders())
	if resp.StatusCode != 101 {
		t.Fatalf("status %d, want 101", resp.StatusCode)
	}
	cli := NewConn(nc, br, RoleClient, Options{})
	mustWrite(t, cli, MessageText, []byte("hi"))
	if typ, data := mustRead(t, cli); typ != MessageText || string(data) != "hi" {
		t.Fatalf("echo: %v %q", typ, data)
	}
	if err := cli.Close(CloseNormal, ""); err != nil {
		t.Fatalf("close: %v", err)
	}
}
