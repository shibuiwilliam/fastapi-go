package uvicorn

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// rfRecorder is a recorder that also implements io.ReaderFrom, so that the
// guard's readFrom path is exercised too.
type rfRecorder struct{ *httptest.ResponseRecorder }

func (r rfRecorder) ReadFrom(src io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{r.ResponseRecorder}, src)
}

// FuzzHTTPGuard drives the guard with a scripted handler. Whatever the handler
// does (set headers, write a status, write or copy bytes, flush, panic, return
// without a response), the guard answers with a coherent response:
//
//   - a handler that never started a response, by panicking or returning, gets
//     uvicorn's 500 "Internal Server Error" with Connection: close;
//   - otherwise the first final status is the one that went out, the default
//     Server header is there, and with a declared Content-Length no more bytes
//     than declared reach the client;
//   - nothing but http.ErrAbortHandler escapes.
func FuzzHTTPGuard(f *testing.F) {
	f.Add([]byte{1, 200, 2, 5}, "5", false, false)
	f.Add([]byte{0, 0, 2, 9, 2, 9}, "10", false, true)
	f.Add([]byte{}, "", false, false)
	f.Add([]byte{4}, "", false, false)
	f.Add([]byte{1, 201, 4}, "3", true, false)
	f.Add([]byte{0, 1, 6, 20, 3}, "7", false, true)
	f.Add([]byte{2, 3, 1, 204, 2, 3}, "abc", false, false)
	f.Add([]byte{0, 2, 2, 4}, "-1", true, true)
	f.Fuzz(func(t *testing.T, script []byte, contentLength string, head, useReadFrom bool) {
		if len(script) > 64 || strings.ContainsAny(contentLength, "\r\n\x00") {
			return
		}
		c, _, _, _ := Config{}.prepare(noEnv())
		method := http.MethodGet
		if head {
			method = http.MethodHead
		}
		var (
			firstStatus int
			started     bool // the handler began a response before returning or panicking
			panicked    bool
		)
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for i := 0; i < len(script); i++ {
				switch script[i] % 7 {
				case 0: // set the Content-Length header (or a Transfer-Encoding one)
					if i+1 < len(script) && script[i+1]%4 == 3 {
						w.Header().Set("Transfer-Encoding", "chunked")
					}
					w.Header().Set("Content-Length", contentLength)
					i++
				case 1: // WriteHeader with a final status
					if i+1 >= len(script) {
						continue
					}
					code := 200 + int(script[i+1])%400
					i++
					if !started {
						firstStatus, started = code, true
					}
					w.WriteHeader(code)
				case 2: // Write n bytes
					n := 0
					if i+1 < len(script) {
						n = int(script[i+1]) % 32
						i++
					}
					if !started {
						firstStatus, started = 200, true
					}
					_, _ = w.Write(bytes.Repeat([]byte("x"), n))
				case 3:
					if !started {
						firstStatus, started = 200, true
					}
					http.NewResponseController(w).Flush() //nolint:errcheck // not supported on every writer
				case 4:
					panicked = true
					panic("scripted panic")
				case 5: // io.Copy, which goes through ReadFrom when there is one
					n := 0
					if i+1 < len(script) {
						n = int(script[i+1]) % 32
						i++
					}
					if n == 0 && !useReadFrom {
						// Nothing is written and the writer has no ReadFrom: the response has not
						// started. With one, a zero-byte ReadFrom starts it (net/http does the same).
						continue
					}
					if !started {
						firstStatus, started = 200, true
					}
					_, _ = io.Copy(w, io.LimitReader(bytes.NewReader(bytes.Repeat([]byte("y"), 32)), int64(n)))
				case 6:
					return
				}
			}
		})
		g := newHTTPGuard(c, nil, handler)
		req := httptest.NewRequest(method, "/", nil)
		rec := httptest.NewRecorder()
		var w http.ResponseWriter = rec
		if useReadFrom {
			w = rfRecorder{rec}
		}
		func() {
			defer func() {
				if r := recover(); r != nil && r != http.ErrAbortHandler { //nolint:errorlint // identity, as net/http does
					t.Fatalf("panic escaped the guard: %v", r)
				}
			}()
			g.ServeHTTP(w, req)
		}()
		res := rec.Result()
		defer res.Body.Close()
		body := rec.Body.String()

		if !started {
			// Neither a status nor a byte was sent: the guard's 500.
			if rec.Code != http.StatusInternalServerError || res.Header.Get("Connection") != "close" ||
				(!head && body != internalServerErrorBody) || res.Header.Get("Content-Length") != strconv.Itoa(len(internalServerErrorBody)) {
				t.Fatalf("no response started (panicked=%v): got %d %q %v", panicked, rec.Code, body, res.Header)
			}
			if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
				t.Fatalf("500 Content-Type %q", res.Header.Get("Content-Type"))
			}
			return
		}
		if rec.Code != firstStatus {
			t.Fatalf("status %d, handler's first final status %d", rec.Code, firstStatus)
		}
		if res.Header.Get("Server") != defaultServerHeader {
			t.Fatalf("default Server header missing: %v", res.Header)
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(contentLength), 10, 64); err == nil && n >= 0 &&
			res.Header.Get("Content-Length") == contentLength && res.Header.Get("Transfer-Encoding") == "" &&
			!head && firstStatus != 204 && firstStatus != 304 {
			if int64(rec.Body.Len()) > n {
				t.Fatalf("%d body bytes with Content-Length %d", rec.Body.Len(), n)
			}
		}
	})
}
