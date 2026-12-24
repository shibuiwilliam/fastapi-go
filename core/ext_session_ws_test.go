package core

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// An ExtSession on a WebSocket route (docs/design/graphql.md §8.5.4, graphql-transport-ws):
// the session must be owned, solves with the handshake's headers, and its cleanups run
// when the caller ends it, which here is when the connection's handler is done.

type (
	wxDB   struct{ id int }
	wxUser string
	wxIn   struct {
		DB   *wxDB  `depends:""`
		User string `header:"x-user"`
	}
)

func TestExtSessionOnAWebSocketRoute(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var log []string
	add := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*wxDB, di.Cleanup, error) {
		add("open")
		return &wxDB{7}, func(context.Context, error) error { add("close"); return nil }, nil
	}, di.ProvideScope(di.ScopeFunction))
	x := NewExtInputs(ExtSpec{RootArgs: true, Prepare: func() ([]ExtEntry, error) {
		return []ExtEntry{{Label: "ws entry", In: reflect.TypeFor[wxIn]()}}, nil
	}})
	var notOwnedErr error
	handlerDone := make(chan struct{})
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		defer close(handlerDone)
		if _, notOwnedErr = NewExtSession(ctx, ws, x, false); notOwnedErr == nil {
			t.Error("a WebSocket session without own must be refused")
		}
		s, err := NewExtSession(ctx, ws, x, true)
		if err != nil {
			return err
		}
		in, errs, err := s.Solve(ctx, 0, nil)
		if err != nil || len(errs) != 0 {
			return err
		}
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		e := in.Interface().(wxIn)
		serr := ws.SendText(ctx, e.User+"|"+itoa(e.DB.id))
		add("sent")
		if err := s.EndFunction(serr); err != nil {
			return err
		}
		s.End(nil)
		return serr
	}, Name("ws"), WithExtInputs(x))
	srv := appServer(t, a)
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/ws", extra: http.Header{"X-User": {"ann"}}})
	if got := wsMustReadText(t, c); got != "ann|7" {
		t.Fatalf("got %q", got)
	}
	c.CloseNow()
	srv.Close()
	srv.wg.Wait()
	// The client has the message before the handler has logged "sent" and ended its
	// session: a hijacked connection is not tracked by the test server, so wait for it.
	select {
	case <-handlerDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the handler did not return")
	}
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(log, ","); got != "open,sent,close" {
		t.Errorf("log = %s", got)
	}
	if !strings.Contains(notOwnedErr.Error(), "own") {
		t.Errorf("error = %v", notOwnedErr)
	}
}
