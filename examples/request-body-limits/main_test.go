package main

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The limits of tutorial001: 1 MiB for POST /items, 100 MiB for POST /uploads/ and
// 10 MiB for POST /uploads/small.
//
//docs:start test-limits
func TestLimits(t *testing.T) {
	const mib = 1 << 20
	c := fastapitest.New(t, tutorial001())
	big := func(n int) []byte { return bytes.Repeat([]byte("x"), n) }

	c.Post("/items", fastapitest.JSON(map[string]any{"a": 1})).AssertStatus(http.StatusOK)
	// A JSON body over 1 MiB is cut by the limit of the app.
	c.Post("/items", fastapitest.Body([]byte(`{"a":"`+string(big(mib))+`"}`), "application/json")).
		AssertStatus(http.StatusRequestEntityTooLarge)

	// 5 MiB: over the limit of the app, under the one of the router.
	c.Post("/uploads/", fastapitest.File("file", "a.bin", big(5*mib), "application/octet-stream")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"filename":"a.bin","size":5242880}`)
	// 5 MiB is also under the 10 MiB of the route; 11 MiB is not.
	c.Post("/uploads/small", fastapitest.File("file", "a.bin", big(5*mib), "application/octet-stream")).
		AssertStatus(http.StatusOK)
	c.Post("/uploads/small", fastapitest.File("file", "a.bin", big(11*mib), "application/octet-stream")).
		AssertStatus(http.StatusRequestEntityTooLarge).
		AssertText("Content Too Large")
}

//docs:end test-limits

// SafeLimits: 100 files are accepted and the 101st is a 400 with Starlette's message.
//
//docs:start test-safe-limits
func TestSafeLimits(t *testing.T) {
	c := fastapitest.New(t, safeLimits())
	files := func(n int) []fastapitest.RequestOption {
		var opts []fastapitest.RequestOption
		for i := range n {
			opts = append(opts, fastapitest.File("files", fmt.Sprintf("f%d.txt", i), []byte("x"), "text/plain"))
		}
		return opts
	}
	c.Post("/upload", files(100)...).AssertStatus(http.StatusOK).AssertJSON(`{"files":100}`)
	c.Post("/upload", files(101)...).
		AssertStatus(http.StatusBadRequest).
		AssertJSON(`{"detail":"Too many files. Maximum number of files is 100."}`)
	// The route that sets its own MaxBodySize still has the form limits of the app.
	c.Post("/archive", files(101)...).AssertStatus(http.StatusBadRequest)
}

//docs:end test-safe-limits

// TestGolden replays compat/cases/request-body-limits/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "request-body-limits", tutorials, nil)
}
