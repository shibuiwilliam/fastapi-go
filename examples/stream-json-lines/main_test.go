package main

import (
	"bufio"
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/stream-json-lines/* (the requests of
// FastAPI's tests/test_tutorial/test_stream_json_lines plus edge cases) and
// compares status, headers, body and /openapi.json with what the real FastAPI
// answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "stream-json-lines", tutorials, nil)
}

// A stream that fails after the first item has sent its status line already: the
// client gets the first line and then a broken connection, never a 500.
func TestStreamBreaksAfterItsFirstItem(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	//docs:start seq2
	fastapi.Get(app, "/items/stream", func(ctx context.Context, in struct{}) (iter.Seq2[Item, error], error) {
		return func(yield func(Item, error) bool) {
			if yield(items[0], nil) {
				yield(Item{}, errors.New("database went away"))
			}
		}, nil
	}, fastapi.Name("stream_items"))
	//docs:end seq2
	srv := httptest.NewServer(app)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/items/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	//docs:start seq2-read
	br := bufio.NewReader(resp.Body)
	line, err := br.ReadString('\n')
	if err != nil || line != `{"name":"Plumbus","description":"A multi-purpose household device."}`+"\n" {
		t.Fatalf("first line = %q, %v", line, err)
	}
	if _, err := br.ReadString('\n'); err == nil {
		t.Fatal("the stream ended normally after an error")
	}
	//docs:end seq2-read
}
