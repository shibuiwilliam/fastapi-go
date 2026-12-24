package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tests of the tutorial page "Testing" (docs_src/app_testing/tutorial001.py,
// tutorial003_py*.py and app_b/test_main.py). Python's TestClient is
// fastapitest.New(t, app); pytest is go test.

// test_read_main of tutorial001.py:
//
//	client = TestClient(app)
//
//	def test_read_main():
//	    response = client.get("/")
//	    assert response.status_code == 200
//	    assert response.json() == {"msg": "Hello World"}
//
//docs:start test-read-main
func TestReadMain(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial001())
	c.Get("/").AssertStatus(http.StatusOK).AssertJSON(`{"msg":"Hello World"}`)
}

//docs:end test-read-main

// The same test for the app of the "separating tests" part (app_a/main.py).
//
//docs:start test-app-a
func TestReadMainOfAppA(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, appA())
	c.Get("/").AssertStatus(http.StatusOK).AssertJSON(`{"msg":"Hello World"}`)
}

//docs:end test-app-a

// test_read_item and test_read_item_bad_token and test_read_nonexistent_item of
// app_b/test_main.py, as one table. The client is made once, and each subtest uses a
// view of it that reports to its own t.
//
//docs:start test-read-item
func TestReadItem(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, appB())
	tests := []struct {
		name   string
		path   string
		token  string
		status int
		body   string
	}{
		{"found", "/items/foo", "coneofsilence", 200, `{"id":"foo","title":"Foo","description":"There goes my hero"}`},
		{"bad token", "/items/foo", "hailhydra", 400, `{"detail":"Invalid X-Token header"}`},
		{"not found", "/items/baz", "coneofsilence", 404, `{"detail":"Item not found"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := c.WithT(t)
			c.Get(tc.path, fastapitest.Header("X-Token", tc.token)).
				AssertStatus(tc.status).
				AssertJSON(tc.body)
		})
	}
}

//docs:end test-read-item

// test_create_item: the body is sent as JSON, and the answer is decoded into a struct.
//
//docs:start test-create-item
func TestCreateItem(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, appB())
	description := "The Foo Barters"
	sent := Item{ID: "foobar", Title: "Foo Bar", Description: &description}

	resp := c.Post("/items/", fastapitest.Header("X-Token", fakeSecretToken), fastapitest.JSON(sent))
	resp.AssertStatus(http.StatusOK)

	var got Item
	resp.JSON(&got)
	if got.ID != sent.ID || got.Title != sent.Title || got.Description == nil || *got.Description != description {
		t.Fatalf("got %+v, want %+v", got, sent)
	}
}

//docs:end test-create-item

// test_create_existing_item.
//
//docs:start test-create-existing-item
func TestCreateExistingItem(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, appB())
	c.Post("/items/",
		fastapitest.Header("X-Token", fakeSecretToken),
		fastapitest.JSON(map[string]any{"id": "foo", "title": "The Foo ID Stealers", "description": "There goes my stealer"}),
	).AssertStatus(http.StatusConflict).AssertJSON(`{"detail":"Item already exists"}`)
}

//docs:end test-create-existing-item

// The items of tutorial003 and tutorial004 are filled by the lifespan, which
// fastapitest.New runs (the TestClient context manager in FastAPI).
//
//docs:start test-lifespan
func TestItemsFromTheLifespan(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial004())
	c.Get("/items/foo").AssertStatus(http.StatusOK).AssertJSON(`{"name":"Fighters"}`)
}

//docs:end test-lifespan

// An error that no handler answers fails the test, as TestClient does with
// raise_server_exceptions=True. With RaiseServerExceptions(false) the test sees the 500
// that a client would get, and the error.
//
//docs:start test-server-error
func TestUnknownItemIsAServerError(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial004(), fastapitest.RaiseServerExceptions(false))
	resp := c.Get("/items/baz").AssertStatus(http.StatusInternalServerError)
	if len(resp.ServerErrors) != 1 {
		t.Fatalf("server errors = %v, want one", resp.ServerErrors)
	}
}

//docs:end test-server-error
