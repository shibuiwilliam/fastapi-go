package fastapitest_test

import (
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// settle waits for goroutines that are on their way out and returns the count.
func settle(want int) int {
	n := runtime.NumGoroutine()
	for i := 0; i < 200 && n > want; i++ {
		time.Sleep(5 * time.Millisecond)
		n = runtime.NumGoroutine()
	}
	return n
}

// Every request, however it ends, leaves no goroutine behind. This test does not
// call t.Parallel, so it runs while no other test of the package does.
func TestNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/panic":
			panic("leak test")
		case "/stream":
			for range 100 {
				if _, err := w.Write([]byte("chunk\n")); err != nil {
					return
				}
				w.(http.Flusher).Flush()
			}
		case "/hang":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	})
	func() {
		c := fastapitest.New(t, h, fastapitest.RaiseServerExceptions(false))
		for range 20 {
			c.Get("/")
			c.Get("/panic")
			c.Get("/stream")
			c.Post("/", fastapitest.JSON(map[string]int{"a": 1}))
		}
		s := c.Stream("GET", "/stream") // closed before the end
		for range s.Lines() {
			break
		}
		s.Close()
		_ = c.Stream("GET", "/hang") // never closed: Client.Close ends it
		unread := c.Stream("GET", "/stream")
		_ = unread
		c.Close()
	}()
	if after := settle(before); after > before {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines: %d before, %d after\n%s", before, after, buf[:runtime.Stack(buf, true)])
	}
}

// WebSocket sessions, however they end, leave no goroutine behind: closed by the test,
// closed by the server, dropped by the handler, refused, or left to the cleanup.
func TestNoGoroutineLeakWebSockets(t *testing.T) {
	before := runtime.NumGoroutine()
	func() {
		c := fastapitest.New(t, wsApp(nil), fastapitest.RaiseServerExceptions(false))
		for range 10 {
			ws := c.WebSocketConnect("/echo")
			ws.SendText("x")
			ws.ReceiveText()
			ws.Close()
			c.WebSocketConnect("/closes").ReceiveText() // closed by the server
			c.WebSocketConnect("/returns").ReceiveText()
			_, _ = c.TryWebSocketConnect("/refuse")
			_, _ = c.TryWebSocketConnect("/deny")
			_, _ = c.TryWebSocketConnect("/nothing")
			p := c.WebSocketConnect("/panic")
			p.SendText("go")
		}
		_ = c.WebSocketConnect("/hang") // never closed: Client.Close ends it
		c.Close()
	}()
	if after := settle(before); after > before {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines: %d before, %d after\n%s", before, after, buf[:runtime.Stack(buf, true)])
	}
}
