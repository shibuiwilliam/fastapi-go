package main

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The limits of tutorial001: 1 MiB for POST /items, 100 MiB for POST /uploads/ and
// 10 MiB for POST /uploads/small.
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
