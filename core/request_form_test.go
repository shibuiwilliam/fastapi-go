package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// Tests of Request.FormData for multipart/form-data (P5-01). The parser itself is
// tested in internal/multipart; the answers to real requests against FastAPI's are in
// form_golden_test.go.

const rfBoundary = "XfBoundary7MA4YWxk"

type rfPart struct {
	name, filename, ctype, content string
	file                           bool
}

func rfText(name, value string) rfPart { return rfPart{name: name, content: value} }

func rfFile(name, filename, content, ctype string) rfPart {
	return rfPart{name: name, filename: filename, content: content, ctype: ctype, file: true}
}

func rfBody(parts ...rfPart) string {
	var b strings.Builder
	for _, p := range parts {
		fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=%q", rfBoundary, p.name)
		if p.file {
			fmt.Fprintf(&b, "; filename=%q", p.filename)
		}
		b.WriteString("\r\n")
		if p.ctype != "" {
			fmt.Fprintf(&b, "Content-Type: %s\r\n", p.ctype)
		}
		b.WriteString("\r\n" + p.content + "\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", rfBoundary)
	return b.String()
}

func rfRequest(body string) *Request {
	r := newTestRequest("POST", "/", body)
	r.Header.Set("Content-Type", "multipart/form-data; boundary="+rfBoundary)
	return r
}

func rfHTTPError(t *testing.T, err error, status int, detail string) {
	t.Helper()
	var he *exceptions.HTTPException
	if !errors.As(err, &he) || he.StatusCode != status || he.Detail != detail {
		t.Fatalf("err = %#v, want HTTPException %d %q", err, status, detail)
	}
}

func TestRequestFormMultipart(t *testing.T) {
	t.Parallel()
	r := rfRequest(rfBody(
		rfText("a", "1"),
		rfFile("f", "notes.txt", "hello world", "text/plain"),
		rfText("a", "2"),
		rfFile("g", "b.bin", "", "")))
	form, err := r.FormData()
	if err != nil {
		t.Fatal(err)
	}
	if got := form.Values("a"); len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Errorf("a = %q", got)
	}
	f, ok := form.File("f")
	if !ok {
		t.Fatal("no file f")
	}
	if f.Filename != "notes.txt" || f.Size != 11 || f.ContentType() != "text/plain" || !f.InMemory() {
		t.Errorf("file = %q size %d type %q inMemory %v", f.Filename, f.Size, f.ContentType(), f.InMemory())
	}
	if h := f.Header.Get("Content-Disposition"); h != `form-data; name="f"; filename="notes.txt"` {
		t.Errorf("Content-Disposition = %q", h)
	}
	// The file reads from the start and can be read again after Seek.
	if b, _ := io.ReadAll(f); string(b) != "hello world" {
		t.Errorf("content = %q", b)
	}
	if b, err := f.ReadAll(); err != nil || string(b) != "hello world" {
		t.Errorf("ReadAll = %q, %v", b, err)
	}
	g, _ := form.File("g")
	if g.Size != 0 || g.ContentType() != "" {
		t.Errorf("g = size %d type %q", g.Size, g.ContentType())
	}
	if form2, _ := r.FormData(); form2 != form {
		t.Error("FormData must be cached")
	}
	if err := r.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if _, err := f.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Errorf("read after Close = %v, want os.ErrClosed", err)
	}
	if err := r.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

func TestRequestFormMultipartSpillsToDisk(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("0123456789abcdef", 1<<16) + "Z" // 1 MiB + 1
	exact := strings.Repeat("x", 1<<20)
	r := rfRequest(rfBody(rfFile("big", "big.bin", big, ""), rfFile("exact", "exact.bin", exact, "")))
	form, err := r.FormData()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	bigF, _ := form.File("big")
	exactF, _ := form.File("exact")
	if bigF.InMemory() || bigF.Size != int64(len(big)) {
		t.Errorf("big: inMemory=%v size=%d", bigF.InMemory(), bigF.Size)
	}
	if !exactF.InMemory() || exactF.Size != 1<<20 {
		t.Errorf("exactly 1 MiB must stay in memory: inMemory=%v size=%d", exactF.InMemory(), exactF.Size)
	}
	if b, err := bigF.ReadAll(); err != nil || string(b) != big {
		t.Errorf("big content differs (%d bytes, %v)", len(b), err)
	}
	// A write at the position keeps working on an adopted file.
	if _, err := bigF.Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if _, err := bigF.Write([]byte("!")); err != nil || bigF.Size != int64(len(big))+1 {
		t.Errorf("Write on adopted file: size %d, %v", bigF.Size, err)
	}
}

func TestRequestFormMultipartLimits(t *testing.T) {
	t.Parallel()
	mk := func(li, route conninfo.FormLimits, parts ...rfPart) (*Request, error) {
		r := rfRequest(rfBody(parts...)).withConn(&conninfo.Info{FormLimits: li})
		r.routeLimits = route
		_, err := r.FormData()
		return r, err
	}
	none := conninfo.FormLimits{}
	_, err := mk(none, none.WithFields(2), rfText("a", "1"), rfText("b", "2"), rfText("c", "3"))
	rfHTTPError(t, err, 400, "Too many fields. Maximum number of fields is 2.")
	r, err := mk(none, none.WithFields(2), rfText("a", "1"), rfText("b", "2"), rfFile("f", "x", "1", ""))
	if err != nil {
		t.Errorf("files do not count as fields: %v", err)
	}
	r.Close()
	_, err = mk(none, none.WithFiles(1), rfFile("f", "a", "1", ""), rfFile("f", "b", "2", ""))
	rfHTTPError(t, err, 400, "Too many files. Maximum number of files is 1.")
	_, err = mk(none, none.WithFiles(0), rfFile("f", "a", "1", ""))
	rfHTTPError(t, err, 400, "Too many files. Maximum number of files is 0.")
	_, err = mk(none, none.WithPartSize(5), rfText("a", "123456"))
	rfHTTPError(t, err, 400, "Part exceeded maximum size of 0KB.")
	_, err = mk(none, none.WithPartSize(2048), rfText("a", strings.Repeat("x", 4096)))
	rfHTTPError(t, err, 400, "Part exceeded maximum size of 2KB.")
	// The size limit is for text parts: a file may be larger.
	r, err = mk(none, none.WithPartSize(5), rfFile("f", "a", strings.Repeat("x", 100), ""))
	if err != nil {
		t.Errorf("file larger than max_part_size: %v", err)
	}
	r.Close()
	// Each key comes from the innermost level that sets it; the route overrides the App
	// key by key.
	app := none.WithFields(1).WithFiles(5).WithPartSize(100)
	_, err = mk(app, none.WithFields(3), rfText("a", "1"), rfText("b", "2"), rfText("c", "3"), rfText("d", "4"))
	rfHTTPError(t, err, 400, "Too many fields. Maximum number of fields is 3.")
	r, err = mk(app, none.WithFields(3), rfText("a", "1"), rfText("b", "2"), rfText("c", "3"), rfFile("f", "1", "x", ""), rfFile("f", "2", "x", ""))
	if err != nil {
		t.Errorf("the App's file limit (5) is inherited: %v", err)
	}
	r.Close()
	_, err = mk(app, none.WithFields(3), rfText("a", strings.Repeat("x", 101)))
	rfHTTPError(t, err, 400, "Part exceeded maximum size of 0KB.")
}

func TestRequestFormMultipartMalformed(t *testing.T) {
	t.Parallel()
	req := func(ct, body string) *Request {
		r := newTestRequest("POST", "/", body)
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		return r
	}
	for _, tc := range []struct {
		name, ct, body, detail string
	}{
		{"no boundary", "multipart/form-data", "x", "Missing boundary in multipart."},
		{"garbage", "multipart/form-data; boundary=abc", "not multipart", "Invalid multipart data."},
		{"bare LF", "multipart/form-data; boundary=abc", "--abc\nContent-Disposition: form-data; name=\"a\"\n\nv\n--abc--\n", "Invalid multipart data."},
		{"no name", "multipart/form-data; boundary=abc", "--abc\r\nContent-Type: text/plain\r\n\r\nv\r\n--abc--\r\n",
			`The Content-Disposition header field "name" must be provided.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := req(tc.ct, tc.body).FormData()
			rfHTTPError(t, err, 400, tc.detail)
		})
	}
	// A body that only parses to nothing is an empty form, as in Starlette.
	for _, body := range []string{"", "--abc--", "--abc--\r\n"} {
		form, err := req("multipart/form-data; boundary=abc", body).FormData()
		if err != nil || form.Len() != 0 {
			t.Errorf("body %q: form %v, err %v", body, form, err)
		}
	}
}

func TestRequestFormContentTypeIsParsedLikeStarlette(t *testing.T) {
	t.Parallel()
	body := "--abc\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\nv\r\n--abc--\r\n"
	for _, ct := range []string{
		"multipart/form-data; boundary=abc",
		"Multipart/Form-Data; boundary=abc",
		`multipart/form-data; boundary="abc"`,
		"multipart/form-data;boundary=abc",
		"multipart/form-data; charset=utf-8; boundary=abc",
		"multipart/form-data; boundary = abc",
	} {
		r := newTestRequest("POST", "/", body)
		r.Header.Set("Content-Type", ct)
		form, err := r.FormData()
		if err != nil {
			t.Errorf("%q: %v", ct, err)
			continue
		}
		if v, _ := form.Value("a"); v != "v" {
			t.Errorf("%q: a = %q", ct, v)
		}
	}
}

// A form is parsed from the stream, not the cached bytes, but BodyBytes may have run
// before: then the cached body is used. After the stream was delivered it cannot
// be read again.
func TestRequestFormAfterBodyBytesAndStream(t *testing.T) {
	t.Parallel()
	body := rfBody(rfText("a", "1"), rfFile("f", "x.txt", "hello", "text/plain"))

	r := rfRequest(body)
	if _, err := r.BodyBytes(); err != nil {
		t.Fatal(err)
	}
	form, err := r.FormData()
	if err != nil {
		t.Fatalf("FormData after BodyBytes: %v", err)
	}
	if f, ok := form.File("f"); !ok || f.Size != 5 {
		t.Errorf("file = %v, %v", f, ok)
	}
	if b, _ := r.BodyBytes(); string(b) != body {
		t.Error("the body must stay readable after FormData parsed the cache")
	}

	r = rfRequest(body)
	for range r.Stream() {
	}
	if _, err := r.FormData(); !errors.Is(err, ErrStreamConsumed) {
		t.Errorf("FormData after Stream = %v, want ErrStreamConsumed", err)
	}

	// After FormData the stream is consumed: BodyBytes reports it, as in Starlette.
	r = rfRequest(body)
	if _, err := r.FormData(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BodyBytes(); !errors.Is(err, ErrStreamConsumed) {
		t.Errorf("BodyBytes after FormData = %v, want ErrStreamConsumed", err)
	}
	r.Close()
}

func TestRequestFormOtherContentTypeDoesNotReadTheBody(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "")
	r.Body = io.NopCloser(iotest.ErrReader(errors.New("must not be read")))
	r.Header.Set("Content-Type", "application/json")
	form, err := r.FormData()
	if err != nil || form.Len() != 0 {
		t.Errorf("FormData = %v, %v", form, err)
	}
}

func TestRequestFormClientDisconnect(t *testing.T) {
	t.Parallel()
	body := rfBody(rfFile("f", "x.bin", strings.Repeat("x", 1000), ""))
	for _, ct := range []string{"multipart/form-data; boundary=" + rfBoundary, "application/x-www-form-urlencoded"} {
		r := newTestRequest("POST", "/", "")
		r.Header.Set("Content-Type", ct)
		r.Body = io.NopCloser(io.MultiReader(strings.NewReader(body[:200]), iotest.ErrReader(io.ErrUnexpectedEOF)))
		_, err := r.FormData()
		if !errors.Is(err, responses.ErrClientDisconnect) || !r.IsDisconnected() {
			t.Errorf("%s: err = %v, disconnected = %v", ct, err, r.IsDisconnected())
		}
	}
	// The request context being cancelled while the body is read is a disconnect too.
	ctx, cancel := context.WithCancel(context.Background())
	r := rfRequest(body)
	r = NewRequest(r.WithContext(ctx))
	cancel()
	if _, err := r.FormData(); !errors.Is(err, responses.ErrClientDisconnect) {
		t.Errorf("cancelled context: err = %v", err)
	}
}

// A body limit (http.MaxBytesReader) passes through unchanged so that the layer
// that owns it answers 413.
func TestRequestFormMaxBytesPassesThrough(t *testing.T) {
	t.Parallel()
	body := rfBody(rfFile("f", "x.bin", strings.Repeat("x", 5000), ""))
	r := rfRequest(body)
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 1000)
	_, err := r.FormData()
	var mbe *http.MaxBytesError
	if !errors.As(err, &mbe) {
		t.Fatalf("err = %v, want *http.MaxBytesError", err)
	}
}

// A form that fails to parse leaves no file behind: the parser closes the ones it
// made, and none is adopted.
func TestRequestFormErrorClosesFiles(t *testing.T) {
	t.Parallel()
	r := rfRequest(rfBody(rfFile("f", "a", strings.Repeat("x", 2<<20), ""), rfText("a", "1"), rfText("b", "2")))
	r = r.withConn(&conninfo.Info{FormLimits: conninfo.FormLimits{}.WithFields(1)})
	if _, err := r.FormData(); err == nil {
		t.Fatal("no error")
	}
	if r.form != nil {
		t.Error("a failed form must not be cached")
	}
	if err := r.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestRequestFormChunkedReads(t *testing.T) {
	t.Parallel()
	body := rfBody(rfText("a", "1"), rfFile("f", "x.txt", strings.Repeat("abc", 5000), "text/plain"), rfText("b", "2"))
	for name, wrap := range map[string]func(io.Reader) io.Reader{
		"one byte": iotest.OneByteReader,
		"half":     iotest.HalfReader,
		"data err": iotest.DataErrReader,
	} {
		r := newTestRequest("POST", "/", "")
		r.Header.Set("Content-Type", "multipart/form-data; boundary="+rfBoundary)
		r.Body = io.NopCloser(wrap(bytes.NewReader([]byte(body))))
		form, err := r.FormData()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		f, _ := form.File("f")
		if v, _ := form.Value("b"); v != "2" || f == nil || f.Size != 15000 {
			t.Errorf("%s: b = %q, file = %v", name, v, f)
		}
		r.Close()
	}
}

func TestRequestFormNilBody(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "")
	r.Body = nil
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	form, err := r.FormData()
	if err != nil || form.Len() != 0 {
		t.Errorf("FormData = %v, %v", form, err)
	}
	// BodyBytes done on an empty request, then a multipart form: empty.
	r = newTestRequest("POST", "/", "")
	r.Body = nil
	r.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
	if _, err := r.BodyBytes(); err != nil {
		t.Fatal(err)
	}
	form, err = r.FormData()
	if err != nil || form.Len() != 0 {
		t.Errorf("FormData = %v, %v", form, err)
	}
}

func FuzzRequestForm(f *testing.F) {
	f.Add(rfBody(rfText("a", "1"), rfFile("f", "x", "hello", "text/plain")), "multipart/form-data; boundary="+rfBoundary, 7, 3)
	f.Add("a=1&b=%E2%82%AC&&flag", "application/x-www-form-urlencoded", 3, 1)
	f.Add("--B\r\n\r\n--B--\r\n", "multipart/form-data; boundary=B", 4, 2)
	f.Add("", "multipart/form-data", 0, 1)
	f.Add("--B\r\nContent-Disposition: form-data; name=a; filename=\r\n\r\nx\r\n--B--", "multipart/form-data; boundary=B", 5, 2)
	f.Fuzz(func(t *testing.T, body, ct string, cut, maxFields int) {
		if maxFields < 1 || maxFields > 20 {
			maxFields = 1000
		}
		li := conninfo.FormLimits{}.WithFields(maxFields).WithFiles(5).WithPartSize(256)
		parse := func(rd io.Reader) (*datastructures.FormData, func(), error) {
			r := newTestRequest("POST", "/", "")
			r.Header.Set("Content-Type", ct)
			r.Body = io.NopCloser(rd)
			r = r.withConn(&conninfo.Info{FormLimits: li})
			form, err := r.FormData()
			return form, func() { r.Close() }, err
		}
		whole, closeWhole, errWhole := parse(strings.NewReader(body))
		defer closeWhole()
		if cut < 0 {
			cut = -cut
		}
		cut %= len(body) + 1
		split, closeSplit, errSplit := parse(io.MultiReader(strings.NewReader(body[:cut]), strings.NewReader(body[cut:])))
		defer closeSplit()
		var he1, he2 *exceptions.HTTPException
		if (errWhole == nil) != (errSplit == nil) ||
			(errors.As(errWhole, &he1) != errors.As(errSplit, &he2)) || (he1 != nil && he1.Detail != he2.Detail) {
			t.Fatalf("chunking changed the error: %v vs %v", errWhole, errSplit)
		}
		if errWhole != nil {
			return
		}
		if whole.Len() != split.Len() || len(whole.Items()) != len(split.Items()) {
			t.Fatalf("chunking changed the form: %v vs %v", whole.Items(), split.Items())
		}
		for i, a := range whole.Items() {
			b := split.Items()[i]
			if a.Key != b.Key || a.Value != b.Value || (a.File == nil) != (b.File == nil) {
				t.Fatalf("item %d differs: %+v vs %+v", i, a, b)
			}
			if a.File != nil {
				ab, _ := a.File.ReadAll()
				bb, _ := b.File.ReadAll()
				if a.File.Filename != b.File.Filename || !bytes.Equal(ab, bb) || a.File.Size != int64(len(ab)) {
					t.Fatalf("file %d differs", i)
				}
			}
		}
		if len(whole.Items()) > maxFields+5 {
			t.Fatalf("%d items exceed the limits", len(whole.Items()))
		}
	})
}
