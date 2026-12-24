package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_read_items of docs_src/app_testing/tutorial004
// (tests/test_tutorial/test_testing/test_tutorial004.py, advanced/testing-events.md).
// Starlette needs "with TestClient(app) as client" to run the lifespan; fastapitest.New
// always runs it (use fastapitest.NoLifespan() to opt out) and Close, which t.Cleanup
// calls too, ends it.
//
//docs:start test-read-items
func TestReadItems(t *testing.T) {
	t.Parallel()
	items := NewItems()
	// Before the lifespan starts, "items" is still empty.
	if items.Len() != 0 {
		t.Fatalf("items = %d, want 0", items.Len())
	}
	c := fastapitest.New(t, newApp(items))
	// Inside the "with TestClient" block, the lifespan has started.
	if items.Len() != 2 {
		t.Fatalf("items = %d after the lifespan started, want 2", items.Len())
	}
	c.Get("/items/foo").AssertStatus(http.StatusOK).AssertJSON(`{"name":"Fighters"}`)
	// After the request is done, the items are still there.
	if items.Len() != 2 {
		t.Fatalf("items = %d after a request, want 2", items.Len())
	}
	// The end of the block simulates terminating the app: the lifespan ends and the
	// items are cleaned up.
	c.Close()
	if items.Len() != 0 {
		t.Fatalf("items = %d after the lifespan ended, want 0", items.Len())
	}
}

//docs:end test-read-items

// Without the lifespan the app has no items: asking for one is a 404 here (the
// Python tutorial would raise a KeyError).
//
//docs:start test-without
func TestWithoutLifespan(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(NewItems()), fastapitest.NoLifespan())
	c.Get("/items/foo").AssertStatus(http.StatusNotFound)
}

//docs:end test-without

// Two clients of one app share its lifespan: the first starts it, the last
// Close ends it.
//
//docs:start test-shared
func TestClientsShareTheLifespan(t *testing.T) {
	t.Parallel()
	items := NewItems()
	app := newApp(items)
	a := fastapitest.New(t, app)
	b := fastapitest.New(t, app)
	a.Close()
	if items.Len() != 2 {
		t.Fatalf("items = %d, the lifespan ended while a client was open", items.Len())
	}
	b.Close()
	if items.Len() != 0 {
		t.Fatalf("items = %d, the lifespan did not end", items.Len())
	}
}

//docs:end test-shared
