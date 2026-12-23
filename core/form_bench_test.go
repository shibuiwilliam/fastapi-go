package core

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type benchFormIn struct {
	Username string `form:"username"`
	Password string `form:"password"`
}

type benchUploadIn struct {
	File  *upl   `file:"file"`
	Token string `form:"token"`
}

// BenchmarkURLEncodedForm is the login form of the tutorial.
func BenchmarkURLEncodedForm(b *testing.B) {
	a := New()
	Post(a, "/login", func(_ context.Context, in benchFormIn) (map[string]string, error) {
		return map[string]string{"username": in.Username}, nil
	}, Name("login"))
	payload := []byte("username=johndoe&password=secret")
	benchServe(b, a, func() *http.Request {
		req := httptest.NewRequest("POST", "/login", io.NopCloser(bytes.NewReader(payload)))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req
	})
}

// BenchmarkMultipartSmall is one small file and one text field.
func BenchmarkMultipartSmall(b *testing.B) {
	a := New()
	Post(a, "/up", func(_ context.Context, in benchUploadIn) (map[string]any, error) {
		return map[string]any{"filename": in.File.Filename, "size": in.File.Size}, nil
	}, Name("up"))
	payload := []byte(rfBody(rfFile("file", "notes.txt", "hello world, this is a small file", "text/plain"), rfText("token", "tok")))
	benchServe(b, a, func() *http.Request {
		req := httptest.NewRequest("POST", "/up", io.NopCloser(bytes.NewReader(payload)))
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+rfBoundary)
		return req
	})
}

// BenchmarkMultipartLarge is a 4 MiB upload, which spills to a temporary file.
func BenchmarkMultipartLarge(b *testing.B) {
	a := New()
	Post(a, "/up", func(_ context.Context, in benchUploadIn) (map[string]any, error) {
		return map[string]any{"size": in.File.Size}, nil
	}, Name("up"))
	payload := []byte(rfBody(rfFile("file", "big.bin", string(make([]byte, 4<<20)), ""), rfText("token", "tok")))
	b.SetBytes(int64(len(payload)))
	benchServe(b, a, func() *http.Request {
		req := httptest.NewRequest("POST", "/up", io.NopCloser(bytes.NewReader(payload)))
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+rfBoundary)
		return req
	})
}
