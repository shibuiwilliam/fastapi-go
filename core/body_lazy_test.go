package core

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// A body that is decoded straight from its text (no tree) is still the parsed body in
// RequestValidationError.Body when another parameter is what failed.
func TestValidationErrorBodyIsParsedLazily(t *testing.T) {
	t.Parallel()
	type item struct {
		Title string `json:"title" min_length:"1"`
		Size  int    `json:"size"`
	}
	a := New()
	post(a, "/items/", func(_ context.Context, in struct {
		N    int  `query:"n"`
		Body item `body:""`
	}) (item, error) {
		return in.Body, nil
	})
	var gotBody any
	ExceptionHandler(a, func(ctx context.Context, r *Request, err *exceptions.RequestValidationError) (responses.Responder, error) {
		gotBody = err.Body
		return responses.NewPlainTextResponse(400, "bad"), nil
	})
	for _, target := range []string{"/items/?n=x", "/items/?n=1"} {
		gotBody = nil
		req := httptest.NewRequest("POST", target, strings.NewReader(`{"title":"towel","size":3}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if target == "/items/?n=1" {
			if rec.Code != 200 || gotBody != nil {
				t.Errorf("%s: %d %q, body %#v", target, rec.Code, body(rec), gotBody)
			}
			continue
		}
		if rec.Code != 400 {
			t.Fatalf("%s: %d %q", target, rec.Code, body(rec))
		}
		obj, ok := gotBody.(*schema.Object)
		if !ok {
			t.Fatalf("exc.Body = %#v, want the parsed JSON body", gotBody)
		}
		if v, _ := obj.Get("size"); v != int64(3) {
			t.Errorf("exc.Body = %#v", gotBody)
		}
	}
}

type (
	blPart1 string
	blPart2 string
	blItem  struct {
		N int `json:"n" ge:"1"`
	}
)

// Two dependencies that bind body parameters run in parallel and share the one
// request body: whichever needs the parsed tree first builds it, and the other must
// not race with it (go test -race). Run with a body that the straight decoder takes
// (embedded parameters read the tree), one it refuses (a string for an int, a
// constraint), and one that is not valid JSON.
func TestParallelBodyDependenciesShareTheBody(t *testing.T) {
	t.Parallel()
	a := New(ParallelDependencies(true))
	started := make(chan struct{}, 2)
	rendezvous := func(ctx context.Context) {
		// let both providers be inside at the same time, but never hang a request
		started <- struct{}{}
		for range 200 {
			if len(started) >= 2 {
				break
			}
			time.Sleep(50 * time.Microsecond)
		}
		select {
		case <-started:
		default:
		}
	}
	Provide(a, func(ctx context.Context, in struct {
		X blItem `body:"x"`
	}) (blPart1, error) {
		rendezvous(ctx)
		return blPart1(fmt.Sprint(in.X.N)), nil
	})
	Provide(a, func(ctx context.Context, in struct {
		Y blItem `body:"y"`
	}) (blPart2, error) {
		rendezvous(ctx)
		return blPart2(fmt.Sprint(in.Y.N)), nil
	})
	Post(a, "/p", func(ctx context.Context, in struct {
		A blPart1 `depends:""`
		B blPart2 `depends:""`
	}) (string, error) {
		return string(in.A) + "," + string(in.B), nil
	}, Name("p"))
	for _, tc := range []struct {
		name, body string
		status     int
		contains   string
	}{
		{"valid", `{"x":{"n":1},"y":{"n":2}}`, 200, `"1,2"`},
		{"string for an int", `{"x":{"n":"1"},"y":{"n":2}}`, 200, `"1,2"`},
		{"constraint", `{"x":{"n":0},"y":{"n":0}}`, 422, `greater_than_equal`},
		{"missing", `{"x":{"n":1}}`, 422, `missing`},
		{"not json", `{`, 422, `json_invalid`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range 20 {
				rec, _ := plDo(a, "POST", "/p", tc.body, "Content-Type", "application/json")
				if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.contains) {
					t.Fatalf("%d %q, want %d containing %q", rec.Code, rec.Body.String(), tc.status, tc.contains)
				}
			}
		})
	}
}
