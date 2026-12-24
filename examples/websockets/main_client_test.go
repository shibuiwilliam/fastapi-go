package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tests of FastAPI's tests/test_tutorial/test_websockets (test_tutorial001 to 003)
// replayed with the in-memory client, fastapitest.WebSocketConnect (Starlette's
// TestClient.websocket_connect). main_test.go replays them over a real connection.
//
// In Python the tests end with "pytest.raises(WebSocketDisconnect)": the app's receive
// raises it when the "with" block closes the session. A Go handler returns the error
// and the route ends the connection silently, so the tests just end.

//docs:start client-echo
func TestClientTutorial001(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial001())
	if got := c.Get("/").AssertStatus(200).Text(); !strings.Contains(got, "<!DOCTYPE html>") {
		t.Fatalf("body = %q", got)
	}
	ws := c.WebSocketConnect("/ws")
	for _, m := range []string{"Message one", "Message two"} {
		ws.SendText(m)
		if got := ws.ReceiveText(); got != "Message text was: "+m {
			t.Fatalf("got %q", got)
		}
	}
}

//docs:end client-echo

func TestClientTutorial002(t *testing.T) {
	t.Parallel()
	talk := func(t *testing.T, c *fastapitest.Client, path string, first ...string) {
		t.Helper()
		ws := c.WithT(t).WebSocketConnect(path)
		for _, m := range []string{"Message one", "Message two"} {
			ws.SendText(m)
			for _, want := range first {
				if got := ws.ReceiveText(); got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
			}
			item := strings.Split(strings.Split(path, "/")[2], "?")[0]
			if got, want := ws.ReceiveText(), "Message text was: "+m+", for item ID: "+item; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
	}
	t.Run("cookie", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, tutorial002(), fastapitest.Cookie("session", "fakesession"))
		talk(t, c, "/items/foo/ws", "Session cookie or query token value is: fakesession")
	})
	t.Run("token", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, tutorial002())
		talk(t, c, "/items/bar/ws?token=some-token", "Session cookie or query token value is: some-token")
	})
	t.Run("token and query", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, tutorial002())
		talk(t, c, "/items/2/ws?q=3&token=some-token",
			"Session cookie or query token value is: some-token", "Query parameter q is: 3")
	})
	// test_websocket_no_credentials and test_websocket_invalid_data: the handshake is
	// refused (WebSocketDisconnect from __enter__). The dependency raises
	// WebSocketException(1008); a query that is not an int is a validation error, 1008 as well.
	//docs:start client-denied
	for name, path := range map[string]string{
		"no credentials": "/items/foo/ws",
		"invalid data":   "/items/foo/ws?q=bar&token=some-token",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := fastapitest.New(t, tutorial002())
			_, err := c.TryWebSocketConnect(path)
			var d *fastapitest.WebSocketDenialError
			if !errors.As(err, &d) || !d.Closed || d.Code != 1008 {
				t.Fatalf("err = %v, want a close with 1008 before the accept", err)
			}
		})
	}
	//docs:end client-denied
}

func TestClientTutorial003(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial003())
	c.Get("/").AssertStatus(200)
	connection := c.WebSocketConnect("/ws/1234")
	connectionTwo := c.WebSocketConnect("/ws/5678")

	connection.SendText("Hello from 1234")
	if got := connection.ReceiveText(); got != "You wrote: Hello from 1234" {
		t.Fatalf("got %q", got)
	}
	const says = "Client #1234 says: Hello from 1234"
	if got := connectionTwo.ReceiveText(); got != says {
		t.Fatalf("got %q", got)
	}
	if got := connection.ReceiveText(); got != says {
		t.Fatalf("got %q", got)
	}
	connectionTwo.Close()
	if got := connection.ReceiveText(); got != "Client #5678 left the chat" {
		t.Fatalf("got %q", got)
	}
}

// TestClientOriginChecked is not a test of FastAPI: it shows the Origin check that the page
// "WebSockets" of this documentation recommends (WebSocketConfig.CheckOrigin).
//
//docs:start client-origin
func TestClientOriginChecked(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, originChecked())

	ws := c.WebSocketConnect("/ws", fastapitest.Header("Origin", "https://app.example.com"))
	ws.SendText("hi")
	if got := ws.ReceiveText(); got != "Message text was: hi" {
		t.Fatalf("got %q", got)
	}

	_, err := c.TryWebSocketConnect("/ws", fastapitest.Header("Origin", "https://evil.example"))
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || d.Response.StatusCode != 403 {
		t.Fatalf("err = %v, want a 403 for the other origin", err)
	}
}

//docs:end client-origin
