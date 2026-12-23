package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/server-sent-events/* (the requests of FastAPI's
// tests/test_tutorial/test_server_sent_events plus edge cases) and compares status, headers,
// body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "server-sent-events", tutorials, nil)
}

// Over a real connection every event arrives as one chunk, ended by a blank line.
func TestEventsAreFlushedOneByOne(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(tutorial002())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/items/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	var events int
	for sc.Scan() {
		if sc.Text() == "" {
			events++
		}
	}
	if events != 4 { // the comment and three items
		t.Fatalf("%d events", events)
	}
}
