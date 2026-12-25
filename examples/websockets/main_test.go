package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// The tests of FastAPI's tests/test_tutorial/test_websockets (test_tutorial001 to 003)
// replayed over a real connection: a uvicorn.Server and the client side of
// internal/wsproto. The TestClient of FastAPI (websocket_connect) comes with
// fastapitest.WebSocketConnect (P9-06), so there is no golden file for this page.

// serve starts app on a uvicorn server and returns its address.
func serve(t *testing.T, app *fastapi.App) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := uvicorn.Config{Listener: ln, LogWriter: io.Discard, AccessLogWriter: io.Discard}
	s := uvicorn.NewServer(app, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the server did not stop")
		}
	})
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := s.WaitStarted(wctx); err != nil {
		t.Fatal(err)
	}
	return ln.Addr().String()
}

// dial performs the handshake; the Conn is nil when the server did not answer 101.
func dial(t *testing.T, addr, path string, header http.Header) (*wsproto.Conn, *http.Response) {
	t.Helper()
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n", path, addr)
	sb.WriteString("Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n")
	for k, vs := range header {
		for _, v := range vs {
			sb.WriteString(k + ": " + v + "\r\n")
		}
	}
	sb.WriteString("\r\n")
	_ = nc.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := nc.Write([]byte(sb.String())); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
	if err != nil {
		nc.Close()
		t.Fatalf("handshake response: %v", err)
	}
	_ = nc.SetDeadline(time.Time{})
	if resp.StatusCode != http.StatusSwitchingProtocols {
		nc.Close()
		return nil, resp
	}
	c := wsproto.NewConn(nc, br, wsproto.RoleClient, wsproto.Options{})
	t.Cleanup(c.CloseNow)
	return c, resp
}

func connect(t *testing.T, addr, path string, header http.Header) *wsproto.Conn {
	t.Helper()
	c, resp := dial(t, addr, path, header)
	if c == nil {
		t.Fatalf("handshake status %d, want 101", resp.StatusCode)
	}
	return c
}

func send(t *testing.T, c *wsproto.Conn, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.WriteMessage(ctx, wsproto.MessageText, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

func receive(t *testing.T, c *wsproto.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	typ, data, err := c.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	if typ != wsproto.MessageText {
		t.Fatalf("got a %v message, want text", typ)
	}
	return string(data)
}

// closedWith reads until the connection ends and returns the close code.
func closedWith(t *testing.T, c *wsproto.Conn) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		_, _, err := c.ReadMessage(ctx)
		if err == nil {
			continue
		}
		var ce *wsproto.CloseError
		if !errors.As(err, &ce) {
			t.Fatalf("receive: %v, want a close error", err)
		}
		return ce.Code, ce.Reason
	}
}

// pageHTML is the html of the Python tutorial, to compare the page with (when the
// reference sources are available).
func pageHTML(t *testing.T, n string) string {
	t.Helper()
	b, err := os.ReadFile("../../.ref/fastapi/docs_src/websockets_/tutorial" + n + ".py")
	if err != nil {
		t.Skipf("reference source not available: %v", err)
	}
	s := string(b)
	i := strings.Index(s, `html = """`)
	if i < 0 {
		t.Fatal("no html in the source")
	}
	s = s[i+len(`html = """`):]
	return s[:strings.Index(s, `"""`)]
}

func TestPages(t *testing.T) {
	t.Parallel()
	for n, mk := range tutorials {
		t.Run(n, func(t *testing.T) {
			t.Parallel()
			addr := serve(t, mk())
			resp, err := http.Get("http://" + addr + "/")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
				t.Fatalf("status %d, Content-Type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
			}
			if want := pageHTML(t, n); string(body) != want {
				t.Fatalf("the page differs from the one of FastAPI:\n%s", body)
			}
		})
	}
}

func TestTutorial001(t *testing.T) {
	t.Parallel()
	addr := serve(t, tutorial001())
	c := connect(t, addr, "/ws", nil)
	for _, m := range []string{"Message one", "Message two", ""} {
		send(t, c, m)
		if got := receive(t, c); got != "Message text was: "+m {
			t.Fatalf("got %q", got)
		}
	}
}

func TestTutorial002(t *testing.T) {
	t.Parallel()
	addr := serve(t, tutorial002())
	for _, tc := range []struct {
		name, path string
		header     http.Header
		want       []string // the messages for one message sent, "%s" the text
	}{
		{"cookie", "/items/foo/ws", http.Header{"Cookie": {"session=fakesession"}},
			[]string{"Session cookie or query token value is: fakesession", "Message text was: %s, for item ID: foo"}},
		{"token", "/items/bar/ws?token=some-token", nil,
			[]string{"Session cookie or query token value is: some-token", "Message text was: %s, for item ID: bar"}},
		{"token and q", "/items/2/ws?q=3&token=some-token", nil,
			[]string{"Session cookie or query token value is: some-token", "Query parameter q is: 3", "Message text was: %s, for item ID: 2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := connect(t, addr, tc.path, tc.header)
			for _, m := range []string{"Message one", "Message two"} {
				send(t, c, m)
				for _, w := range tc.want {
					if got := receive(t, c); got != strings.ReplaceAll(w, "%s", m) {
						t.Fatalf("got %q, want %q", got, strings.ReplaceAll(w, "%s", m))
					}
				}
			}
		})
	}
	// The cookie before the token (session or token).
	c := connect(t, addr, "/items/x/ws?token=t", http.Header{"Cookie": {"session=s"}})
	send(t, c, "m")
	if got := receive(t, c); got != "Session cookie or query token value is: s" {
		t.Fatalf("got %q", got)
	}
}

// test_websocket_no_credentials, test_websocket_invalid_data: the TestClient shows the
// refusal as a disconnect; a server answers 403, as it does when the application closes
// the connection before accepting it.
func TestTutorial002Refused(t *testing.T) {
	t.Parallel()
	addr := serve(t, tutorial002())
	for _, path := range []string{
		"/items/foo/ws",                        // no credentials: WebSocketException(1008)
		"/items/foo/ws?q=bar&token=some-token", // q is not an int: WebSocketRequestValidationError
	} {
		c, resp := dial(t, addr, path, nil)
		if c != nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: handshake answered %d, want 403", path, resp.StatusCode)
		}
	}
}

func TestTutorial003(t *testing.T) {
	t.Parallel()
	addr := serve(t, tutorial003())
	// The server registers a connection after it accepted it: let each be registered by
	// a round trip before the next one connects (a connection that is not registered yet
	// would miss a broadcast).
	c1 := connect(t, addr, "/ws/1234", nil)
	send(t, c1, "ready")
	if got := receive(t, c1); got != "You wrote: ready" {
		t.Fatalf("got %q", got)
	}
	if got := receive(t, c1); got != "Client #1234 says: ready" {
		t.Fatalf("got %q", got)
	}
	c2 := connect(t, addr, "/ws/5678", nil)
	send(t, c2, "hello")
	if got := receive(t, c2); got != "You wrote: hello" {
		t.Fatalf("got %q", got)
	}
	if got := receive(t, c2); got != "Client #5678 says: hello" {
		t.Fatalf("got %q", got)
	}
	if got := receive(t, c1); got != "Client #5678 says: hello" {
		t.Fatalf("got %q", got)
	}

	send(t, c1, "Hello from 1234")
	if got := receive(t, c1); got != "You wrote: Hello from 1234" {
		t.Fatalf("got %q", got)
	}
	said := "Client #1234 says: Hello from 1234"
	if got := receive(t, c2); got != said {
		t.Fatalf("got %q", got)
	}
	if got := receive(t, c1); got != said {
		t.Fatalf("got %q", got)
	}

	// test_websocket_handle_disconnection: the other client is told.
	if err := c2.Close(1000, ""); err != nil {
		t.Logf("close: %v", err)
	}
	if got := receive(t, c1); got != "Client #5678 left the chat" {
		t.Fatalf("got %q", got)
	}
	_ = c1.Close(1000, "")
}

// A client_id that is not an int is refused before the handler runs.
func TestTutorial003InvalidClientID(t *testing.T) {
	t.Parallel()
	addr := serve(t, tutorial003())
	if c, resp := dial(t, addr, "/ws/abc", nil); c != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("handshake answered %d, want 403", resp.StatusCode)
	}
}
