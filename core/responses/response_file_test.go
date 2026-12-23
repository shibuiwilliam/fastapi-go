package responses

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/afterresp"
)

// Expectations come from Starlette's tests/test_responses.py (the
// test_file_response* tests and the README fixture), from
// tests/test_staticfiles.py (the 304 tests) and from
// starlette/responses.py itself (FileResponse, _parse_range_header).

const readme = "# BáiZé\n\nPowerful and exquisite WSGI/ASGI framework/toolkit.\n\n" +
	"The minimize implementation of methods required in the Web framework. No redundant implementation means that you can freely customize functions without considering the conflict with baize's own implementation.\n\n" +
	"Under the ASGI/WSGI protocol, the interface of the request object and the response object is almost the same, only need to add or delete `await` in the appropriate place. In addition, it should be noted that ASGI supports WebSocket but WSGI does not.\n"

func writeTemp(t testing.TB, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// do writes resp for a request with the given method and headers (name, value
// pairs) into a recorder.
func fileDo(t testing.TB, resp Responder, method string, hdr ...string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequest(method, "/", nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Add(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	err := resp.WriteResponse(rec, req)
	return rec, err
}

func fileDoMust(t testing.TB, resp Responder, method string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	rec, err := fileDo(t, resp, method, hdr...)
	if err != nil {
		t.Fatalf("WriteResponse: %v", err)
	}
	return rec
}

func TestSizeReadme(t *testing.T) {
	if len(readme) != 526 {
		t.Fatalf("len(readme) = %d, the Starlette tests assume 526", len(readme))
	}
}

// test_file_response
func TestFileResponseBasic(t *testing.T) {
	t.Parallel()
	content := strings.Repeat("<file content>", 1000)
	path := writeTemp(t, "xyz", content)
	var order []string
	bg := NewBackgroundTasks()
	bg.AddTask(func(context.Context) error { order = append(order, "6, 7, 8, 9"); return nil })

	rec := fileDoMust(t, &FileResponse{Path: path, Filename: "example.png", Background: bg}, http.MethodGet)
	if rec.Code != 200 || rec.Body.String() != content {
		t.Fatalf("status %d, body %d bytes", rec.Code, rec.Body.Len())
	}
	h := rec.Header()
	if got := h.Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := h.Get("Content-Disposition"); got != `attachment; filename="example.png"` {
		t.Errorf("Content-Disposition = %q", got)
	}
	if got := h.Get("Content-Length"); got != strconv.Itoa(len(content)) {
		t.Errorf("Content-Length = %q", got)
	}
	if got := h.Get("Accept-Ranges"); got != "bytes" {
		t.Errorf("Accept-Ranges = %q", got)
	}
	for _, k := range []string{"Last-Modified", "Etag"} {
		if h.Get(k) == "" {
			t.Errorf("no %s", k)
		}
	}
	if len(order) != 1 {
		t.Errorf("Background did not run: %v", order)
	}
}

// ETag and Last-Modified follow set_stat_headers for the same stat.
func TestFileResponseStatHeaders(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", "hello")
	mt := time.Unix(1700000000, 123456789)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
	rec := fileDoMust(t, NewFileResponse(path), http.MethodGet)
	h := rec.Header()
	if got := h.Get("Last-Modified"); got != "Tue, 14 Nov 2023 22:13:20 GMT" {
		t.Errorf("Last-Modified = %q", got)
	}
	// st_mtime = 1700000000 + 123456789 * 1e-9 as a float64, printed by repr().
	f := float64(1700000000) + float64(123456789)*1e-9
	want := `"` + hex.EncodeToString(md5Sum(pyFloatRepr(f)+"-5")) + `"`
	if got := h.Get("Etag"); got != want {
		t.Errorf("Etag = %q, want %q", got, want)
	}
}

func md5Sum(s string) []byte { sum := md5.Sum([]byte(s)); return sum[:] }

// Headers given by the caller win over the computed ones (setdefault).
func TestFileResponseCallerHeadersWin(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", "hello")
	resp := &FileResponse{Path: path, Filename: "x.txt", Headers: http.Header{
		"etag": {`"mine"`}, "Content-Disposition": {"inline"}, "last-modified": {"yesterday"},
		"Accept-Ranges": {"none"}, "Content-Type": {"application/x-mine"},
	}}
	h := fileDoMust(t, resp, http.MethodGet).Header()
	for k, want := range map[string]string{"Etag": `"mine"`, "Content-Disposition": "inline", "Last-Modified": "yesterday",
		"Accept-Ranges": "none", "Content-Type": "application/x-mine"} {
		if got := h.Values(k); len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if resp.Headers.Get("Content-Length") != "" || len(resp.Headers) != 5 {
		t.Errorf("the receiver's Headers were modified: %v", resp.Headers)
	}
}

// test_file_response_on_head_method
func TestFileResponseHead(t *testing.T) {
	t.Parallel()
	content := strings.Repeat("<file content>", 1000)
	path := writeTemp(t, "xyz", content)
	rec := fileDoMust(t, &FileResponse{Path: path, Filename: "example.png"}, http.MethodHead)
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("status %d, body %d", rec.Code, rec.Body.Len())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("Content-Length") != strconv.Itoa(len(content)) {
		t.Errorf("headers = %v", h)
	}
	for _, k := range []string{"Content-Disposition", "Last-Modified", "Etag"} {
		if h.Get(k) == "" {
			t.Errorf("no %s", k)
		}
	}
}

// test_file_response_set_media_type, test_file_response_default_media_type
func TestFileResponseMediaType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		file      string
		filename  string
		mediaType string
		want      string
	}{
		{"explicit wins", "xyz", "example.png", "image/jpeg", "image/jpeg"},
		{"from filename", "xyz", "example.png", "", "image/png"},
		{"filename wins over path", "a.txt", "example.png", "", "image/png"},
		{"from path", "a.txt", "", "", "text/plain; charset=utf-8"},
		{"unknown", "file.unknownext", "", "", "application/octet-stream"},
		{"explicit text gets charset", "xyz", "", "text/x-foo", "text/x-foo; charset=utf-8"},
		{"explicit charset kept", "xyz", "", "text/plain; Charset=latin-1", "text/plain; Charset=latin-1"},
		{"html", "a.html", "", "", "text/html; charset=utf-8"},
		{"css", "a.css", "", "", "text/css; charset=utf-8"},
		{"js", "a.js", "", "", "text/javascript; charset=utf-8"},
		{"json", "a.json", "", "", "application/json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := writeTemp(t, tc.file, "<file content>")
			h := fileDoMust(t, &FileResponse{Path: path, Filename: tc.filename, MediaType: tc.mediaType}, http.MethodGet).Header()
			if got := h.Get("Content-Type"); got != tc.want {
				t.Errorf("Content-Type = %q, want %q", got, tc.want)
			}
		})
	}
}

// test_file_response_with_directory_raises_error and
// test_file_response_with_missing_file_raises_error: the error is returned
// before anything is written, so the caller can turn it into a 500.
func TestFileResponseErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(dir, "404.txt")
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run("directory "+method, func(t *testing.T) {
			t.Parallel()
			rec, err := fileDo(t, &FileResponse{Path: dir, Filename: "example.png"}, method)
			if err == nil || !strings.Contains(err.Error(), "is not a file") {
				t.Fatalf("err = %v", err)
			}
			if rec.Flushed || len(rec.Header()) != 0 || rec.Body.Len() != 0 {
				t.Errorf("something was written: %v", rec.Header())
			}
		})
		t.Run("missing "+method, func(t *testing.T) {
			t.Parallel()
			rec, err := fileDo(t, &FileResponse{Path: missing, Filename: "404.txt"}, method)
			if err == nil || !strings.Contains(err.Error(), "does not exist") || !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("err = %v", err)
			}
			if len(rec.Header()) != 0 || rec.Body.Len() != 0 {
				t.Errorf("something was written: %v", rec.Header())
			}
		})
	}
}

func TestFileResponseInvalidStatus(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", "x")
	for _, s := range []int{99, 100, 199, 1000, -1} {
		rec, err := fileDo(t, &FileResponse{Path: path, StatusCode: s}, http.MethodGet)
		if err == nil || len(rec.Header()) != 0 {
			t.Errorf("status %d: err = %v, headers %v", s, err, rec.Header())
		}
	}
}

// A caller-supplied stat is used for the headers and the open file is only
// read for as many bytes as it declares (test_file_response_multi_range_unexpected_eof).
func TestFileResponseTruncatedFile(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "file.txt", "0123456789")
	st, _ := os.Stat(path)
	if err := os.WriteFile(path, []byte("012"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, rng := range []string{"bytes=0-2,5-7", "bytes=5-7", ""} {
		var hdr []string
		if rng != "" {
			hdr = []string{"Range", rng}
		}
		_, err := fileDo(t, &FileResponse{Path: path, Stat: st}, http.MethodGet, hdr...)
		if err == nil || !strings.Contains(err.Error(), "shorter than expected") {
			t.Errorf("range %q: err = %v", rng, err)
		}
	}
}

// A file that grew after the stat is cut at the size the headers declare.
func TestFileResponseGrownFile(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "file.txt", "0123456789")
	st, _ := os.Stat(path)
	if err := os.WriteFile(path, []byte("0123456789ABCDEF"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := fileDoMust(t, &FileResponse{Path: path, Stat: st}, http.MethodGet)
	if rec.Body.String() != "0123456789" || rec.Header().Get("Content-Length") != "10" {
		t.Errorf("body %q, headers %v", rec.Body, rec.Header())
	}
}

// test_file_response_with_chinese_filename
func TestFileResponseContentDisposition(t *testing.T) {
	t.Parallel()
	tests := []struct{ filename, typ, want string }{
		{"example.png", "", `attachment; filename="example.png"`},
		{"你好.txt", "", "attachment; filename*=utf-8''%E4%BD%A0%E5%A5%BD.txt"},
		{"hello.txt", "inline", `inline; filename="hello.txt"`},
		{"a b.txt", "", "attachment; filename*=utf-8''a%20b.txt"},
		{`a"b.txt`, "", "attachment; filename*=utf-8''a%22b.txt"},
		{"dir/a.txt", "", `attachment; filename="dir/a.txt"`},
		{"a\r\nX: y", "", "attachment; filename*=utf-8''a%0D%0AX%3A%20y"},
		{"你.txt", "inline", "inline; filename*=utf-8''%E4%BD%A0.txt"},
	}
	for _, tc := range tests {
		path := writeTemp(t, "f", "file content")
		h := fileDoMust(t, &FileResponse{Path: path, Filename: tc.filename, ContentDispositionType: tc.typ}, http.MethodGet).Header()
		if got := h.Get("Content-Disposition"); got != tc.want {
			t.Errorf("filename %q: Content-Disposition = %q, want %q", tc.filename, got, tc.want)
		}
	}
	// No filename, no Content-Disposition.
	if h := fileDoMust(t, NewFileResponse(writeTemp(t, "f", "x")), http.MethodGet).Header(); h.Get("Content-Disposition") != "" {
		t.Errorf("Content-Disposition = %q", h.Get("Content-Disposition"))
	}
}

func TestQuoteGolden(t *testing.T) {
	t.Parallel()
	for _, g := range pyQuoteGolden {
		if got := quoteFilename(g.name); got != g.want {
			t.Errorf("quote(%q) = %q, want %q", g.name, got, g.want)
		}
	}
}

// test_file_response_with_range_header
func TestFileResponseIfRange(t *testing.T) {
	t.Parallel()
	content := "file content"
	path := writeTemp(t, "hello.txt", content)
	etag := `"a_non_autogenerated_etag"`
	resp := &FileResponse{Path: path, Filename: "hello.txt", Headers: http.Header{"Etag": {etag}}}
	rec := fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-4", "If-Range", etag)
	if rec.Code != 206 || rec.Body.String() != content[:5] {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	h := rec.Header()
	if h.Get("Etag") != etag || h.Get("Content-Length") != "5" || h.Get("Content-Range") != "bytes 0-4/12" {
		t.Errorf("headers = %v", h)
	}

	// test_file_response_ignores_weak_if_range
	weak := `W/"a_weak_etag"`
	resp = &FileResponse{Path: path, Headers: http.Header{"Etag": {weak}}}
	rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-4", "If-Range", weak)
	if rec.Code != 200 || rec.Body.String() != content || rec.Header().Get("Content-Range") != "" {
		t.Errorf("weak If-Range: status %d, body %q, headers %v", rec.Code, rec.Body, rec.Header())
	}

	// If-Range with the Last-Modified value, and with a value that matches nothing.
	resp = NewFileResponse(path)
	lm := fileDoMust(t, resp, http.MethodGet).Header().Get("Last-Modified")
	if rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-4", "If-Range", lm); rec.Code != 206 {
		t.Errorf("If-Range = Last-Modified: status %d", rec.Code)
	}
	if rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-4", "If-Range", "Mon, 01 Jan 2001 00:00:00 GMT"); rec.Code != 200 {
		t.Errorf("If-Range stale: status %d", rec.Code)
	}
}

// test_file_response_range_multi_head, second half.
func TestFileResponseIfRangeHead(t *testing.T) {
	t.Parallel()
	resp := NewFileResponse(writeTemp(t, "README.txt", readme))
	etag := fileDoMust(t, resp, http.MethodHead).Header().Get("Etag")
	if rec := fileDoMust(t, resp, http.MethodHead, "Range", "bytes=200-300", "If-Range", etag[:len(etag)-1]); rec.Code != 200 {
		t.Errorf("status %d", rec.Code)
	}
	if rec := fileDoMust(t, resp, http.MethodHead, "Range", "bytes=200-300", "If-Range", etag); rec.Code != 206 {
		t.Errorf("status %d", rec.Code)
	}
}

func readmeResponse(t testing.TB) *FileResponse {
	return NewFileResponse(writeTemp(t, "README.txt", readme))
}

// test_file_response_without_range, test_file_response_head
func TestFileResponseNoRange(t *testing.T) {
	t.Parallel()
	resp := readmeResponse(t)
	rec := fileDoMust(t, resp, http.MethodGet)
	if rec.Code != 200 || rec.Header().Get("Content-Range") != "" || rec.Header().Get("Content-Length") != "526" ||
		rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" || rec.Body.String() != readme {
		t.Errorf("status %d headers %v", rec.Code, rec.Header())
	}
	rec = fileDoMust(t, resp, http.MethodHead)
	if rec.Code != 200 || rec.Header().Get("Content-Length") != "526" || rec.Body.Len() != 0 {
		t.Errorf("HEAD: status %d headers %v", rec.Code, rec.Header())
	}
}

// test_file_response_ignores_range_for_non_success_status
func TestFileResponseRangeIgnoredForStatus(t *testing.T) {
	t.Parallel()
	resp := &FileResponse{Path: writeTemp(t, "README.txt", readme), StatusCode: 404}
	rec := fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-100")
	if rec.Code != 404 || rec.Header().Get("Content-Range") != "" || rec.Header().Get("Content-Length") != "526" || rec.Body.String() != readme {
		t.Errorf("GET: status %d headers %v", rec.Code, rec.Header())
	}
	rec = fileDoMust(t, resp, http.MethodHead, "Range", "bytes=0-100")
	if rec.Code != 404 || rec.Header().Get("Content-Range") != "" || rec.Header().Get("Content-Length") != "526" || rec.Body.Len() != 0 {
		t.Errorf("HEAD: status %d headers %v", rec.Code, rec.Header())
	}
	// A malformed Range is not even looked at then.
	if rec = fileDoMust(t, resp, http.MethodGet, "Range", "items=0-100"); rec.Code != 404 {
		t.Errorf("status %d", rec.Code)
	}
}

// A body-less status gets no body; the file is not read.
func TestFileResponseNoBodyStatus(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", "content")
	for _, s := range []int{204, 205, 304} {
		rec := fileDoMust(t, &FileResponse{Path: path, StatusCode: s}, http.MethodGet)
		if rec.Code != s || rec.Body.Len() != 0 {
			t.Errorf("status %d: got %d, body %q", s, rec.Code, rec.Body)
		}
	}
}

// test_file_response_ignores_range_for_non_get_methods
func TestFileResponseRangeIgnoredForPost(t *testing.T) {
	t.Parallel()
	for _, m := range []string{http.MethodPost, http.MethodPut, "PROPFIND"} {
		rec := fileDoMust(t, readmeResponse(t), m, "Range", "bytes=0-100")
		if rec.Code != 200 || rec.Header().Get("Content-Range") != "" || rec.Header().Get("Content-Length") != "526" || rec.Body.String() != readme {
			t.Errorf("%s: status %d headers %v", m, rec.Code, rec.Header())
		}
	}
	// The method is compared case-insensitively (ASGI: method.upper()).
	if rec := fileDoMust(t, readmeResponse(t), "get", "Range", "bytes=0-100"); rec.Code != 206 {
		t.Errorf("lower-case get: status %d", rec.Code)
	}
}

// test_file_response_range, _range_head, _range_head_max, _single_byte_range
func TestFileResponseSingleRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		rng, contentRange, length, body string
	}{
		{"bytes=0-100", "bytes 0-100/526", "101", readme[:101]},
		{"bytes=0-527", "bytes 0-525/526", "526", readme},
		{"bytes=5-5", "bytes 5-5/526", "1", readme[5:6]},
		{"bytes=-100", "bytes 426-525/526", "100", readme[426:]},
		{"bytes=-1000", "bytes 0-525/526", "526", readme},
		{"bytes=0-100, 50-200", "bytes 0-200/526", "201", readme[:201]},
		{"bytes=100, 0-50", "bytes 0-50/526", "51", readme[:51]},
		{"bytes= - , 0-50", "bytes 0-50/526", "51", readme[:51]},
		{"bytes=abc-def, 0-50", "bytes 0-50/526", "51", readme[:51]},
		{"bytes=525-", "bytes 525-525/526", "1", readme[525:]},
		{"BYTES=0-1", "bytes 0-1/526", "2", readme[:2]},
		{"bytes=0-1,2-3", "bytes 0-3/526", "4", readme[:4]}, // adjacent ranges merge
	}
	for _, tc := range tests {
		resp := readmeResponse(t)
		rec := fileDoMust(t, resp, http.MethodGet, "Range", tc.rng)
		h := rec.Header()
		if rec.Code != 206 || h.Get("Content-Range") != tc.contentRange || h.Get("Content-Length") != tc.length ||
			h.Get("Content-Type") != "text/plain; charset=utf-8" || rec.Body.String() != tc.body {
			t.Errorf("%q: status %d, headers %v, body %d bytes", tc.rng, rec.Code, h, rec.Body.Len())
		}
		if h.Get("Accept-Ranges") != "bytes" || h.Get("Etag") == "" || h.Get("Last-Modified") == "" {
			t.Errorf("%q: headers %v", tc.rng, h)
		}
		rec = fileDoMust(t, resp, http.MethodHead, "Range", tc.rng)
		if rec.Code != 206 || rec.Header().Get("Content-Range") != tc.contentRange || rec.Header().Get("Content-Length") != tc.length || rec.Body.Len() != 0 {
			t.Errorf("HEAD %q: status %d, headers %v", tc.rng, rec.Code, rec.Header())
		}
	}
}

// test_file_response_range_416, _invalid, _only_support_bytes_range, ...
func TestFileResponseRangeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		rng    string
		status int
		body   string
	}{
		{"bytes: 0-1000", 400, "Malformed range header."},
		{"0-1000", 400, "Malformed range header."},
		{"", 400, "Malformed range header."},
		{"items=0-100", 400, "Only support bytes range"},
		{"bytes=", 400, "Range header: range must be requested"},
		{"bytes=a-b", 400, "Range header: range must be requested"},
		{"bytes=100-0", 400, "Range header: start must be less than end"},
		{"bytes=5-4", 400, "Range header: start must be less than end"},
		{"bytes=0-5,100-0", 400, "Range header: start must be less than end"},
		{"bytes=527-", 416, ""},
		{"bytes=526-", 416, ""},
		{"bytes=-0", 416, ""},
		{"bytes=0-5,600-700", 416, ""},
		{"bytes=100-0,600-700", 416, ""}, // 416 is checked before start < end
	}
	for _, tc := range tests {
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			bg := NewBackgroundTasks()
			ran := false
			bg.AddTask(func(context.Context) error { ran = true; return nil })
			resp := &FileResponse{Path: writeTemp(t, "README.txt", readme), Background: bg}
			rec := fileDoMust(t, resp, m, "Range", tc.rng)
			h := rec.Header()
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Errorf("%s %q: status %d, body %q", m, tc.rng, rec.Code, rec.Body)
			}
			if got := h.Get("Content-Type"); got != "text/plain; charset=utf-8" {
				t.Errorf("%s %q: Content-Type %q", m, tc.rng, got)
			}
			if got, want := h.Get("Content-Length"), strconv.Itoa(len(tc.body)); got != want {
				t.Errorf("%s %q: Content-Length %q, want %q", m, tc.rng, got, want)
			}
			if tc.status == 416 {
				if got := h.Get("Content-Range"); got != "bytes */526" {
					t.Errorf("%s %q: Content-Range %q", m, tc.rng, got)
				}
			}
			// Starlette returns from inside the block that would run Background.
			if ran {
				t.Errorf("%s %q: Background ran", m, tc.rng)
			}
			if h.Get("Etag") != "" || h.Get("Accept-Ranges") != "" {
				t.Errorf("%s %q: the file's headers leaked into the error response: %v", m, tc.rng, h)
			}
		}
	}
}

// An empty file cannot satisfy any range.
func TestFileResponseEmptyFile(t *testing.T) {
	t.Parallel()
	resp := NewFileResponse(writeTemp(t, "empty.txt", ""))
	if rec := fileDoMust(t, resp, http.MethodGet); rec.Code != 200 || rec.Header().Get("Content-Length") != "0" || rec.Body.Len() != 0 {
		t.Errorf("status %d headers %v", rec.Code, rec.Header())
	}
	if rec := fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-"); rec.Code != 416 || rec.Header().Get("Content-Range") != "bytes */0" {
		t.Errorf("status %d headers %v", rec.Code, rec.Header())
	}
}

// test_file_response_range_count_limit(_exceeded)
func TestFileResponseRangeCountLimit(t *testing.T) {
	t.Parallel()
	mk := func(n int) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = fmt.Sprintf("%d-%d", 2*i, 2*i)
		}
		return "bytes=" + strings.Join(parts, ",")
	}
	rec := fileDoMust(t, readmeResponse(t), http.MethodGet, "Range", mk(100))
	if rec.Code != 206 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "multipart/byteranges; boundary=") {
		t.Errorf("100 ranges: status %d, headers %v", rec.Code, rec.Header())
	}
	rec = fileDoMust(t, readmeResponse(t), http.MethodGet, "Range", mk(101))
	if rec.Code != 200 || rec.Header().Get("Content-Range") != "" || rec.Body.String() != readme {
		t.Errorf("101 ranges: status %d, headers %v", rec.Code, rec.Header())
	}
}

var boundaryRe = regexp.MustCompile(`^multipart/byteranges; boundary=([0-9a-f]{26})$`)

// test_file_response_range_multi, _insert_ranges
func TestFileResponseMultipleRanges(t *testing.T) {
	t.Parallel()
	resp := readmeResponse(t)
	rec := fileDoMust(t, resp, http.MethodGet, "Range", "bytes=0-100, 200-300")
	h := rec.Header()
	if rec.Code != 206 || h.Get("Content-Range") != "" || h.Get("Content-Length") != "448" {
		t.Fatalf("status %d headers %v", rec.Code, h)
	}
	if rec.Body.Len() != 448 {
		t.Errorf("body is %d bytes", rec.Body.Len())
	}
	if rec = fileDoMust(t, resp, http.MethodHead, "Range", "bytes=0-100, 200-300"); rec.Code != 206 || rec.Header().Get("Content-Length") != "448" || rec.Body.Len() != 0 ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "multipart/byteranges; boundary=") {
		t.Errorf("HEAD: status %d headers %v", rec.Code, rec.Header())
	}

	rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=100-200, 0-50")
	m := boundaryRe.FindStringSubmatch(rec.Header().Get("Content-Type"))
	if rec.Code != 206 || m == nil {
		t.Fatalf("status %d headers %v", rec.Code, rec.Header())
	}
	b := m[1]
	want := "--" + b + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Range: bytes 0-50/526\r\n\r\n" + readme[0:51] + "\r\n" +
		"--" + b + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Range: bytes 100-200/526\r\n\r\n" + readme[100:201] + "\r\n" +
		"--" + b + "--"
	if rec.Body.String() != want {
		t.Errorf("body = %q\nwant   %q", rec.Body, want)
	}
	if rec.Header().Get("Content-Length") != strconv.Itoa(len(want)) {
		t.Errorf("Content-Length = %q, body %d", rec.Header().Get("Content-Length"), len(want))
	}
	// Other headers survive.
	if rec.Header().Get("Etag") == "" || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Errorf("headers = %v", rec.Header())
	}

	// A standard multipart reader can parse it.
	_, params, err := mime.ParseMediaType(strings.Replace(rec.Header().Get("Content-Type"), "multipart/byteranges", "multipart/mixed", 1))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(rec.Body, params["boundary"])
	var got []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(p)
		got = append(got, p.Header.Get("Content-Range")+"|"+string(data))
	}
	if len(got) != 2 || got[0] != "bytes 0-50/526|"+readme[0:51] || got[1] != "bytes 100-200/526|"+readme[100:201] {
		t.Errorf("parts = %q", got)
	}
}

// Two requests never share a boundary.
func TestFileResponseBoundaryIsRandom(t *testing.T) {
	t.Parallel()
	resp := readmeResponse(t)
	seen := map[string]bool{}
	for range 20 {
		ct := fileDoMust(t, resp, http.MethodHead, "Range", "bytes=0-1,5-6").Header().Get("Content-Type")
		if seen[ct] {
			t.Fatalf("boundary repeated: %s", ct)
		}
		seen[ct] = true
	}
}

// The Content-Length of a multipart body is exact for any range set.
func TestFileResponseMultipartLengthExact(t *testing.T) {
	t.Parallel()
	resp := readmeResponse(t)
	for _, rng := range []string{"bytes=0-0,2-2", "bytes=0-9,20-29,100-525", "bytes=525-,0-0", "bytes=1-1,3-3,5-5,7-7,9-9,11-11", "bytes=0-99,200-299,400-525"} {
		rec := fileDoMust(t, resp, http.MethodGet, "Range", rng)
		if rec.Code != 206 || rec.Header().Get("Content-Length") != strconv.Itoa(rec.Body.Len()) {
			t.Errorf("%q: status %d, Content-Length %q, body %d", rng, rec.Code, rec.Header().Get("Content-Length"), rec.Body.Len())
		}
	}
}

func TestParseRangeHeaderGolden(t *testing.T) {
	t.Parallel()
	for _, g := range pyRangeGolden {
		ranges, res := parseRangeHeader(g.header, g.size)
		kind := map[rangeKind]string{rangeOK: "ok", rangeIgnored: "ignored", rangeMalformed: "malformed", rangeNotSatisfiable: "unsatisfiable"}[res.kind]
		if kind != g.kind || res.msg != g.msg || len(ranges) != len(g.ranges) {
			t.Errorf("parseRangeHeader(%q, %d) = %v %q %v, want %s %q %v", g.header, g.size, kind, res.msg, ranges, g.kind, g.msg, g.ranges)
			continue
		}
		for i, r := range ranges {
			if r.start != g.ranges[i][0] || r.end != g.ranges[i][1] {
				t.Errorf("parseRangeHeader(%q, %d) = %v, want %v", g.header, g.size, ranges, g.ranges)
				break
			}
		}
	}
}

func TestStatGolden(t *testing.T) {
	t.Parallel()
	for _, g := range pyStatGolden {
		mt := time.Unix(g.sec, g.nsec)
		if got := fileETag(mt, g.size); got != g.etag {
			t.Errorf("etag(%d, %d, %d) = %s, want %s", g.sec, g.nsec, g.size, got, g.etag)
		}
		if got := fileLastModified(mt); got != g.lastModified {
			t.Errorf("last-modified(%d) = %s, want %s", g.sec, got, g.lastModified)
		}
	}
}

func TestGuessMediaTypeGolden(t *testing.T) {
	t.Parallel()
	for _, g := range pyMimeGolden {
		got := guessMediaType(g.name)
		if got == g.want {
			continue
		}
		// CPython's built-in table lacks a few current web types that its
		// system mime.types usually has; extraMimeTypes supplies those.
		if g.want == "" && slices.Contains(slices.Collect(maps.Values(extraMimeTypes)), got) {
			continue
		}
		t.Errorf("guess(%q) = %q, want %q", g.name, got, g.want)
	}
}

func TestPyFloatRepr(t *testing.T) {
	t.Parallel()
	for f, want := range map[float64]string{0: "0.0", 1: "1.0", 1.5: "1.5", 1700000000: "1700000000.0", 1e16: "1e+16", 1e15: "1000000000000000.0",
		0.0001: "0.0001", 0.00001: "1e-05", 123456789.123456: "123456789.123456", 1.5e-7: "1.5e-07", -2.5: "-2.5"} {
		if got := pyFloatRepr(f); got != want {
			t.Errorf("pyFloatRepr(%v) = %q, want %q", f, got, want)
		}
	}
}

// FS sources: the same behaviour for embed.FS-like file systems.
func TestFileResponseFS(t *testing.T) {
	t.Parallel()
	mt := time.Unix(1700000000, 0)
	fsys := fstest.MapFS{
		"static/hello.txt": {Data: []byte(readme), ModTime: mt},
		"static/dir/x":     {Data: []byte("x"), ModTime: mt},
	}
	resp := NewFileResponseFS(fsys, "static/hello.txt")
	rec := fileDoMust(t, resp, http.MethodGet)
	if rec.Code != 200 || rec.Body.String() != readme || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" ||
		rec.Header().Get("Last-Modified") != "Tue, 14 Nov 2023 22:13:20 GMT" || rec.Header().Get("Etag") != fileETag(mt, 526) {
		t.Errorf("status %d, headers %v", rec.Code, rec.Header())
	}
	rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=-6, 0-2")
	if rec.Code != 206 || !strings.Contains(rec.Body.String(), "bytes 520-525/526") {
		t.Errorf("multi range: status %d body %q", rec.Code, rec.Body)
	}
	rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=520-")
	if rec.Code != 206 || rec.Body.String() != readme[520:] {
		t.Errorf("range: status %d body %q", rec.Code, rec.Body)
	}
	if rec = fileDoMust(t, resp, http.MethodHead); rec.Code != 200 || rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "526" {
		t.Errorf("HEAD: status %d headers %v", rec.Code, rec.Header())
	}

	for _, name := range []string{"static/dir", "static"} {
		if _, err := fileDo(t, NewFileResponseFS(fsys, name), http.MethodGet); err == nil || !strings.Contains(err.Error(), "is not a file") {
			t.Errorf("%s: err = %v", name, err)
		}
		if _, err := fileDo(t, NewFileResponseFS(fsys, name), http.MethodHead); err == nil || !strings.Contains(err.Error(), "is not a file") {
			t.Errorf("HEAD %s: err = %v", name, err)
		}
	}
	for _, name := range []string{"static/nope", "../x", "/abs", ""} {
		if _, err := fileDo(t, NewFileResponseFS(fsys, name), http.MethodGet); err == nil {
			t.Errorf("%q: no error", name)
		}
	}
	if _, err := fileDo(t, NewFileResponseFS(fsys, "static/nope"), http.MethodGet); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("err = %v", err)
	}
}

// noSeekFS hides the io.Seeker (and io.ReaderAt) of the files of an FS.
type noSeekFS struct{ fs.FS }
type noSeekFile struct{ f fs.File }

func (n noSeekFS) Open(name string) (fs.File, error) {
	f, err := n.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return noSeekFile{f}, nil
}
func (f noSeekFile) Stat() (fs.FileInfo, error) { return f.f.Stat() }
func (f noSeekFile) Read(p []byte) (int, error) { return f.f.Read(p) }
func (f noSeekFile) Close() error               { return f.f.Close() }

func TestFileResponseNonSeekableFS(t *testing.T) {
	t.Parallel()
	fsys := noSeekFS{fstest.MapFS{"a.txt": {Data: []byte(readme)}}}
	resp := NewFileResponseFS(fsys, "a.txt")
	rec := fileDoMust(t, resp, http.MethodGet, "Range", "bytes=100-110")
	if rec.Code != 206 || rec.Body.String() != readme[100:111] {
		t.Errorf("status %d body %q", rec.Code, rec.Body)
	}
	rec = fileDoMust(t, resp, http.MethodGet, "Range", "bytes=300-305,10-12")
	if rec.Code != 206 || !strings.Contains(rec.Body.String(), readme[10:13]) || !strings.Contains(rec.Body.String(), readme[300:306]) {
		t.Errorf("status %d body %q", rec.Code, rec.Body)
	}
	if rec = fileDoMust(t, resp, http.MethodGet); rec.Body.String() != readme {
		t.Errorf("body %q", rec.Body)
	}
}

// Starlette's StaticFiles passes a stat it already has (stat_result=).
func TestFileResponseStatOverride(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", "abcdef")
	st, _ := os.Stat(path)
	rec := fileDoMust(t, &FileResponse{Path: path, Stat: st}, http.MethodHead)
	if rec.Header().Get("Content-Length") != "6" || rec.Header().Get("Etag") != fileETag(st.ModTime(), 6) {
		t.Errorf("headers = %v", rec.Header())
	}
	// With a stat the file is not stat'ed for HEAD, so a missing file is fine.
	rec = fileDoMust(t, &FileResponse{Path: filepath.Join(t.TempDir(), "gone"), Stat: st}, http.MethodHead)
	if rec.Code != 200 {
		t.Errorf("status %d", rec.Code)
	}
}

// With an afterresp sink the tasks are handed over, not run (see runBackground).
func TestFileResponseBackgroundSink(t *testing.T) {
	t.Parallel()
	bg := NewBackgroundTasks()
	var ran atomic.Bool
	bg.AddTask(func(context.Context) error { ran.Store(true); return nil })
	var handed func(context.Context) error
	ctx := afterresp.WithSink(context.Background(), func(run func(context.Context) error) { handed = run })
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	if err := (&FileResponse{Path: writeTemp(t, "a.txt", "x"), Background: bg}).WriteResponse(rec, req); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || ran.Load() || handed == nil {
		t.Fatalf("status %d, ran %v, handed %v", rec.Code, ran.Load(), handed != nil)
	}
	if err := handed(context.Background()); err != nil || !ran.Load() {
		t.Errorf("run: %v, ran %v", err, ran.Load())
	}
	// Without a sink the tasks run in WriteResponse.
	ran.Store(false)
	if rec = fileDoMust(t, &FileResponse{Path: writeTemp(t, "a.txt", "x"), Background: bg}, http.MethodGet); rec.Code != 200 || !ran.Load() {
		t.Errorf("status %d, ran %v", rec.Code, ran.Load())
	}
	// A failing task is returned as *BackgroundError after the complete response.
	bg = NewBackgroundTasks()
	bg.AddTask(func(context.Context) error { return errors.New("boom") })
	rec, err := fileDo(t, &FileResponse{Path: writeTemp(t, "a.txt", "x"), Background: bg}, http.MethodGet)
	var be *BackgroundError
	if !errors.As(err, &be) || rec.Body.String() != "x" {
		t.Errorf("err = %v, body %q", err, rec.Body)
	}
}

func TestFileResponseCookies(t *testing.T) {
	t.Parallel()
	resp := &FileResponse{Path: writeTemp(t, "a.txt", "x")}
	resp.SetCookie(&http.Cookie{Name: "a", Value: "b"})
	resp.DeleteCookie("c", "/", "")
	rec := fileDoMust(t, resp, http.MethodGet)
	got := rec.Header().Values("Set-Cookie")
	if len(got) != 2 || got[0] != "a=b; Path=/; SameSite=lax" || !strings.HasPrefix(got[1], `c=""; expires=`) {
		t.Errorf("Set-Cookie = %q", got)
	}
}

// Over a real connection: full body, ranges, HEAD, and the net/http framing.
func TestFileResponseServer(t *testing.T) {
	t.Parallel()
	content := strings.Repeat("0123456789abcdef", 100000) // 1.6 MB
	path := writeTemp(t, "big.bin", content)
	srv, errc := serveStream(t, func(*http.Request) Responder { return &FileResponse{Path: path, Filename: "big.bin"} })

	res, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || body != content || res.ContentLength != int64(len(content)) || res.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("status %d, %d bytes, headers %v", res.StatusCode, len(body), res.Header)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Range", "bytes=1000000-1000015,5-9")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	_, params, _ := mime.ParseMediaType(strings.Replace(res.Header.Get("Content-Type"), "multipart/byteranges", "multipart/mixed", 1))
	mr := multipart.NewReader(bytes.NewReader(b), params["boundary"])
	var parts []string
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		d, _ := io.ReadAll(p)
		parts = append(parts, textproto.MIMEHeader(p.Header).Get("Content-Range")+"|"+string(d))
	}
	if res.StatusCode != 206 || res.ContentLength != int64(len(b)) || len(parts) != 2 ||
		parts[0] != "bytes 5-9/1600000|"+content[5:10] || parts[1] != "bytes 1000000-1000015/1600000|"+content[1000000:1000016] {
		t.Errorf("status %d, parts %q", res.StatusCode, parts)
	}

	req.Header.Set("Range", "bytes=-16")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 206 || string(b) != content[len(content)-16:] || res.Header.Get("Content-Range") != "bytes 1599984-1599999/1600000" {
		t.Errorf("status %d, body %q, headers %v", res.StatusCode, b, res.Header)
	}

	res, body = get(t, srv.URL, http.MethodHead)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || body != "" || res.ContentLength != int64(len(content)) {
		t.Errorf("HEAD: status %d, headers %v", res.StatusCode, res.Header)
	}
}

// A client that goes away ends the transfer with ErrClientDisconnect; the
// background task still runs (D-044), as in Starlette's disconnect path.
func TestFileResponseClientDisconnect(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "big.bin", strings.Repeat("x", 64<<20))
	for _, rng := range []string{"", "bytes=0-", "bytes=0-10000,20000000-"} {
		t.Run("range="+rng, func(t *testing.T) {
			t.Parallel()
			var bg atomic.Bool
			bt := NewBackgroundTasks()
			bt.AddTask(func(context.Context) error { bg.Store(true); return nil })
			srv, errc := serveStream(t, func(*http.Request) Responder { return &FileResponse{Path: path, Background: bt} })
			req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
			if rng != "" {
				req.Header.Set("Range", rng)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(res.Body, make([]byte, 4096)); err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if err := recvErr(t, errc); !errors.Is(err, ErrClientDisconnect) {
				t.Errorf("err = %v, want ErrClientDisconnect", err)
			}
			if !bg.Load() {
				t.Error("Background did not run after a disconnect")
			}
		})
	}
}

// A request whose context is already cancelled writes nothing past the headers.
func TestFileResponseCancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	err := NewFileResponse(writeTemp(t, "a.txt", "hello")).WriteResponse(rec, req)
	if !errors.Is(err, ErrClientDisconnect) || rec.Body.Len() != 0 {
		t.Errorf("err = %v, body %q", err, rec.Body)
	}
}

// writeRecorder fails the n-th Write.
type failingWriter struct {
	http.ResponseWriter
	after int
	err   error
}

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, f.err
	}
	f.after--
	return f.ResponseWriter.Write(p)
}

func TestFileResponseWriteError(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", readme)
	for _, rng := range []string{"", "bytes=0-10", "bytes=0-10,20-30"} {
		var hdr []string
		if rng != "" {
			hdr = []string{"Range", rng}
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		for i := 0; i < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		w := &failingWriter{ResponseWriter: httptest.NewRecorder(), err: errors.New("broken pipe")}
		err := NewFileResponse(path).WriteResponse(w, req)
		if !errors.Is(err, ErrClientDisconnect) {
			t.Errorf("range %q: err = %v", rng, err)
		}
	}
}

func TestFileResponseContentLengthConflict(t *testing.T) {
	t.Parallel()
	// A caller-declared Content-Length is kept as is.
	h := fileDoMust(t, &FileResponse{Path: writeTemp(t, "a.txt", "abc"), Headers: http.Header{"Content-Length": {"3"}}}, http.MethodGet).Header()
	if got := h.Values("Content-Length"); len(got) != 1 || got[0] != "3" {
		t.Errorf("Content-Length = %q", got)
	}
}

// StaticFiles' is_not_modified (tests/test_staticfiles.py: test_staticfiles_304_*).
func TestIsNotModified(t *testing.T) {
	t.Parallel()
	const etag = `"abc"`
	const lm = "Tue, 14 Nov 2023 22:13:20 GMT"
	resp := http.Header{"Etag": {etag}, "Last-Modified": {lm}}
	tests := []struct {
		name string
		req  http.Header
		want bool
	}{
		{"no conditions", http.Header{}, false},
		{"etag", http.Header{"If-None-Match": {etag}}, true},
		{"weak etag", http.Header{"If-None-Match": {"W/" + etag}}, true},
		{"list with weak", http.Header{"If-None-Match": {`W/` + etag + `, "123"`}}, true},
		{"list with tab", http.Header{"If-None-Match": {"\"123\",\tW/" + etag}}, true},
		{"star", http.Header{"If-None-Match": {"*"}}, true},
		{"star padded", http.Header{"If-None-Match": {" \t* \t"}}, true},
		{"other etag", http.Header{"If-None-Match": {`"123"`}}, false},
		{"quoted star", http.Header{"If-None-Match": {`"*"`}}, false},
		{"star in list", http.Header{"If-None-Match": {`"foo,*,bar"`}}, false},
		{"if-none-match wins over if-modified-since", http.Header{"If-None-Match": {`"123"`}, "If-Modified-Since": {lm}}, false},
		{"modified since equal", http.Header{"If-Modified-Since": {lm}}, true},
		{"modified since later", http.Header{"If-Modified-Since": {"Wed, 15 Nov 2023 00:00:00 GMT"}}, true},
		{"modified since earlier", http.Header{"If-Modified-Since": {"Tue, 14 Nov 2023 22:13:19 GMT"}}, false},
		{"modified since garbage", http.Header{"If-Modified-Since": {"garbage"}}, false},
		{"modified since empty", http.Header{"If-Modified-Since": {""}}, false},
		{"empty if-none-match falls through", http.Header{"If-None-Match": {""}, "If-Modified-Since": {lm}}, true},
	}
	for _, tc := range tests {
		if got := IsNotModified(resp, tc.req); got != tc.want {
			t.Errorf("%s: IsNotModified = %v, want %v", tc.name, got, tc.want)
		}
	}
	if IsNotModified(http.Header{}, http.Header{"If-None-Match": {"*"}}) != true {
		t.Error("star must match without an etag")
	}
	if IsNotModified(http.Header{}, http.Header{"If-None-Match": {`"a"`}}) {
		t.Error("no etag, no match")
	}
}

func TestNewNotModifiedResponse(t *testing.T) {
	t.Parallel()
	h := http.Header{
		"Etag": {`"a"`}, "Cache-Control": {"max-age=1"}, "Last-Modified": {"x"}, "Content-Length": {"5"},
		"Content-Type": {"text/plain"}, "Vary": {"Accept"}, "Expires": {"e"}, "Date": {"d"}, "Content-Location": {"/l"},
	}
	rec := httptest.NewRecorder()
	if err := NewNotModifiedResponse(h).WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 304 || rec.Body.Len() != 0 {
		t.Fatalf("status %d", rec.Code)
	}
	for _, k := range []string{"Etag", "Cache-Control", "Vary", "Expires", "Date", "Content-Location"} {
		if rec.Header().Get(k) == "" {
			t.Errorf("no %s", k)
		}
	}
	for _, k := range []string{"Last-Modified", "Content-Length", "Content-Type"} {
		if rec.Header().Get(k) != "" {
			t.Errorf("unexpected %s", k)
		}
	}
}

func TestFileETagAndLastModifiedHelpers(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.txt", "hello")
	st, _ := os.Stat(path)
	if FileETag(st) != fileETag(st.ModTime(), 5) || FileLastModified(st) != fileLastModified(st.ModTime()) {
		t.Error("exported helpers differ")
	}
}

// Range parsing never panics and always returns a usable plan.
func FuzzParseRangeHeader(f *testing.F) {
	for _, g := range pyRangeGolden {
		f.Add(g.header, g.size)
	}
	f.Add("bytes=9223372036854775807-", int64(10))
	f.Add("bytes=-9223372036854775808", int64(10))
	f.Add("bytes=0-9223372036854775807", int64(math63))
	f.Add("bytes=0-9223372036854775806,1-2", int64(1)<<62)
	f.Fuzz(func(t *testing.T, header string, size int64) {
		if size < 0 {
			size = -size
			if size < 0 {
				size = 0
			}
		}
		size %= 1 << 50
		ranges, res := parseRangeHeader(header, size)
		switch res.kind {
		case rangeOK:
			if len(ranges) == 0 || len(ranges) > 100 {
				t.Fatalf("%d ranges", len(ranges))
			}
			var last int64 = -1
			for _, r := range ranges {
				if r.start < 0 || r.start >= r.end || r.end > size {
					t.Fatalf("bad range %v of size %d", r, size)
				}
				if r.start <= last && last != -1 && len(ranges) > 1 {
					t.Fatalf("ranges not sorted and disjoint: %v", ranges)
				}
				last = r.end
			}
		case rangeMalformed:
			if res.msg == "" || ranges != nil {
				t.Fatalf("malformed: %q %v", res.msg, ranges)
			}
		case rangeIgnored, rangeNotSatisfiable:
			if ranges != nil {
				t.Fatalf("ranges %v for kind %d", ranges, res.kind)
			}
		default:
			t.Fatalf("kind %d", res.kind)
		}
		// Serving it with a real file of that size never panics either.
		if size <= 1<<12 {
			resp := &FileResponse{FS: fstest.MapFS{"f": {Data: make([]byte, size)}}, Path: "f"}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header["Range"] = []string{header}
			rec := httptest.NewRecorder()
			if err := resp.WriteResponse(rec, req); err != nil {
				t.Fatal(err)
			}
			switch rec.Code {
			case 200, 206, 400, 416:
			default:
				t.Fatalf("status %d", rec.Code)
			}
			if cl := rec.Header().Get("Content-Length"); cl != strconv.Itoa(rec.Body.Len()) {
				t.Fatalf("Content-Length %s, body %d, status %d", cl, rec.Body.Len(), rec.Code)
			}
		}
	})
}

const math63 = 1<<63 - 1

func FuzzFileResponseHeaders(f *testing.F) {
	f.Add("example.png", "inline", "bytes=0-1", `"a"`)
	f.Add("你好\r\n", "attachment\r\nX: y", "bytes=,", "W/x")
	f.Fuzz(func(t *testing.T, filename, disp, rng, ifRange string) {
		resp := &FileResponse{FS: fstest.MapFS{"f": {Data: []byte("0123456789")}}, Path: "f", Filename: filename, ContentDispositionType: disp}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header["Range"] = []string{rng}
		req.Header["If-Range"] = []string{ifRange}
		rec := httptest.NewRecorder()
		if err := resp.WriteResponse(rec, req); err != nil {
			t.Fatal(err)
		}
		if v := rec.Header().Get("Content-Disposition"); strings.ContainsAny(v, "\r\n") && !strings.ContainsAny(disp, "\r\n") {
			t.Fatalf("Content-Disposition %q", v)
		}
	})
}

func BenchmarkFileResponseSmall(b *testing.B) {
	path := writeTemp(b, "small.txt", strings.Repeat("x", 4096))
	resp := &FileResponse{Path: path, Filename: "small.txt"}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := &discardRecorder{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(rec.h)
		if err := resp.WriteResponse(rec, req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFileResponseLarge(b *testing.B) {
	path := writeTemp(b, "large.bin", strings.Repeat("x", 32<<20))
	resp := &FileResponse{Path: path}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := &discardRecorder{h: http.Header{}}
	b.ReportAllocs()
	b.SetBytes(32 << 20)
	for b.Loop() {
		clear(rec.h)
		if err := resp.WriteResponse(rec, req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFileResponseRange(b *testing.B) {
	path := writeTemp(b, "large.bin", strings.Repeat("x", 1<<20))
	resp := &FileResponse{Path: path}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Range", "bytes=1000-5000,9000-12000")
	rec := &discardRecorder{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(rec.h)
		if err := resp.WriteResponse(rec, req); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkFileResponseServer measures the whole path through net/http over
// loopback, which is where sendfile applies.
func BenchmarkFileResponseServer(b *testing.B) {
	path := writeTemp(b, "large.bin", strings.Repeat("x", 32<<20))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := NewFileResponse(path).WriteResponse(w, req); err != nil {
			b.Error(err)
		}
	}))
	defer srv.Close()
	b.ReportAllocs()
	b.SetBytes(32 << 20)
	for b.Loop() {
		res, err := http.Get(srv.URL)
		if err != nil {
			b.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
}

// discardRecorder is a ResponseWriter that throws the body away.
type discardRecorder struct {
	h    http.Header
	code int
}

func (d *discardRecorder) Header() http.Header         { return d.h }
func (d *discardRecorder) WriteHeader(c int)           { d.code = c }
func (d *discardRecorder) Write(p []byte) (int, error) { return len(p), nil }

// readerFromWriter is a ResponseWriter with io.ReaderFrom, like net/http's.
type readerFromWriter struct {
	*httptest.ResponseRecorder
	src io.Reader
	n   int64
}

func (w *readerFromWriter) ReadFrom(r io.Reader) (int64, error) {
	w.src = r
	n, err := io.Copy(w.ResponseRecorder, struct{ io.Reader }{r}) // hide ReaderFrom/WriterTo
	w.n += n
	return n, err
}

// The file reaches the ResponseWriter as a *io.LimitedReader around the
// *os.File, the shape net/http recognises for sendfile.
func TestFileResponseSendfileShape(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, "a.bin", readme)
	for _, tc := range []struct{ rng, want string }{{"", readme}, {"bytes=10-19", readme[10:20]}} {
		w := &readerFromWriter{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if tc.rng != "" {
			req.Header.Set("Range", tc.rng)
		}
		if err := NewFileResponse(path).WriteResponse(w, req); err != nil {
			t.Fatal(err)
		}
		lr, ok := w.src.(*io.LimitedReader)
		if !ok {
			t.Fatalf("range %q: source is %T", tc.rng, w.src)
		}
		if _, ok := lr.R.(*os.File); !ok {
			t.Fatalf("range %q: wrapped source is %T", tc.rng, lr.R)
		}
		if w.Body.String() != tc.want {
			t.Errorf("range %q: body %q", tc.rng, w.Body)
		}
	}
}

// countFS counts the files opened from it and how many of them were closed,
// and can make their reads fail.
type countFS struct {
	fs.FS
	opened, closed atomic.Int32
	// failAfter, when >= 0, makes Read return readErr once that many bytes were read.
	failAfter int
	readErr   error
}

type countFile struct {
	fs.File
	fsys *countFS
	read int
}

func (c *countFS) Open(name string) (fs.File, error) {
	f, err := c.FS.Open(name)
	if err != nil {
		return nil, err
	}
	c.opened.Add(1)
	return &countFile{File: f, fsys: c}, nil
}

func (f *countFile) Read(p []byte) (int, error) {
	if f.fsys.failAfter >= 0 && f.read >= f.fsys.failAfter {
		return 0, f.fsys.readErr
	}
	if f.fsys.failAfter >= 0 && len(p) > f.fsys.failAfter-f.read {
		p = p[:f.fsys.failAfter-f.read]
	}
	n, err := f.File.Read(p)
	f.read += n
	return n, err
}

func (f *countFile) Seek(off int64, whence int) (int64, error) {
	return f.File.(io.Seeker).Seek(off, whence)
}

func (f *countFile) Close() error {
	f.fsys.closed.Add(1)
	return f.File.Close()
}

func newCountFS() *countFS {
	return &countFS{FS: fstest.MapFS{"a.txt": {Data: []byte(readme)}, "dir/x": {Data: []byte("x")}}, failAfter: -1}
}

// panicWriter panics in Write.
type panicWriter struct{ http.ResponseWriter }

func (panicWriter) Write([]byte) (int, error) { panic("write panic") }

// Every way out of WriteResponse closes the file it opened (Starlette:
// test_file_response_closes_on_send_error and ..._on_cancellation).
func TestFileResponseClosesFile(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name       string
		path       string
		method     string
		hdr        map[string]string
		ctx        context.Context
		wrap       func(http.ResponseWriter) http.ResponseWriter
		wantOpened int32
	}{
		{"success", "a.txt", "GET", nil, nil, nil, 1},
		{"range", "a.txt", "GET", map[string]string{"Range": "bytes=1-5"}, nil, nil, 1},
		{"multi range", "a.txt", "GET", map[string]string{"Range": "bytes=1-5,9-12"}, nil, nil, 1},
		{"400", "a.txt", "GET", map[string]string{"Range": "items=1-5"}, nil, nil, 1},
		{"416", "a.txt", "GET", map[string]string{"Range": "bytes=9999-"}, nil, nil, 1},
		{"head", "a.txt", "HEAD", nil, nil, nil, -1},
		{"directory", "dir", "GET", nil, nil, nil, 1},
		{"write error", "a.txt", "GET", nil, nil, func(w http.ResponseWriter) http.ResponseWriter {
			return &failingWriter{ResponseWriter: w, err: errors.New("broken pipe")}
		}, 1},
		{"write error multi", "a.txt", "GET", map[string]string{"Range": "bytes=1-5,9-12"}, nil, func(w http.ResponseWriter) http.ResponseWriter {
			return &failingWriter{ResponseWriter: w, after: 1, err: errors.New("broken pipe")}
		}, 1},
		{"context cancelled", "a.txt", "GET", nil, cancelled, nil, 1},
		{"writer panic", "a.txt", "GET", nil, nil, func(w http.ResponseWriter) http.ResponseWriter { return panicWriter{w} }, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := newCountFS()
			req := httptest.NewRequest(tc.method, "/", nil)
			if tc.ctx != nil {
				req = req.WithContext(tc.ctx)
			}
			for k, v := range tc.hdr {
				req.Header.Set(k, v)
			}
			var w http.ResponseWriter = httptest.NewRecorder()
			if tc.wrap != nil {
				w = tc.wrap(w)
			}
			func() {
				defer func() { _ = recover() }()
				_ = NewFileResponseFS(fsys, tc.path).WriteResponse(w, req)
			}()
			if got := fsys.opened.Load(); tc.wantOpened >= 0 && got != tc.wantOpened {
				t.Errorf("opened %d files, want %d", got, tc.wantOpened)
			}
			if o, c := fsys.opened.Load(), fsys.closed.Load(); o != c {
				t.Errorf("opened %d, closed %d", o, c)
			}
		})
	}
}

// A failing read is not a disconnect, with a writer that takes the file
// directly (ReaderFrom) and one that does not; a failing write is.
func TestFileResponseReadErrorIsNotDisconnect(t *testing.T) {
	t.Parallel()
	boom := errors.New("disk on fire")
	for _, rng := range []string{"", "bytes=0-100", "bytes=0-10,300-310"} {
		for _, readerFrom := range []bool{false, true} {
			t.Run(fmt.Sprintf("range=%q readerFrom=%v", rng, readerFrom), func(t *testing.T) {
				t.Parallel()
				fsys := newCountFS()
				fsys.failAfter, fsys.readErr = 5, boom
				req := httptest.NewRequest(http.MethodGet, "/", nil)
				if rng != "" {
					req.Header.Set("Range", rng)
				}
				var w http.ResponseWriter = httptest.NewRecorder()
				if readerFrom {
					w = &readerFromWriter{ResponseRecorder: httptest.NewRecorder()}
				}
				err := NewFileResponseFS(fsys, "a.txt").WriteResponse(w, req)
				if !errors.Is(err, boom) || errors.Is(err, ErrClientDisconnect) {
					t.Errorf("err = %v", err)
				}
				if fsys.opened.Load() != fsys.closed.Load() {
					t.Error("file not closed")
				}
			})
		}
	}
}

type failingReaderFrom struct {
	*httptest.ResponseRecorder
	err error
}

func (w *failingReaderFrom) ReadFrom(r io.Reader) (int64, error) { return 0, w.err }

// A write error of a ReaderFrom writer is a disconnect.
func TestFileResponseReaderFromWriteError(t *testing.T) {
	t.Parallel()
	fsys := newCountFS()
	w := &failingReaderFrom{ResponseRecorder: httptest.NewRecorder(), err: syscall.EPIPE}
	err := NewFileResponseFS(fsys, "a.txt").WriteResponse(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if !errors.Is(err, ErrClientDisconnect) || !errors.Is(err, syscall.EPIPE) {
		t.Errorf("err = %v", err)
	}
	if fsys.opened.Load() != fsys.closed.Load() {
		t.Error("file not closed")
	}
}

// isSourceError tells the read errors of *os.File from the errors of a connection.
func TestIsSourceError(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]bool{
		&fs.PathError{Op: "read", Path: "f", Err: syscall.EIO}: true,
		&fs.PathError{Op: "seek", Path: "f", Err: syscall.EIO}: true,
		fmt.Errorf("sendfile: %w", syscall.EIO):                true,
		syscall.EPIPE:                                          false,
		syscall.ECONNRESET:                                     false,
		net.ErrClosed:                                          false,
		context.Canceled:                                       false,
		&net.OpError{Op: "write", Err: syscall.EPIPE}:          false,
		&fs.PathError{Op: "write", Err: syscall.EPIPE}:         false,
	} {
		if got := isSourceError(err); got != want {
			t.Errorf("isSourceError(%v) = %v, want %v", err, got, want)
		}
	}
}
